package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/companion"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/hub"
	"douyin/internal/tiktok"
	"douyin/internal/tvbox"
	"douyin/internal/yt"
)

const (
	companionModeOff    = "off"
	companionModeServer = "server"
	companionModeClient = "client"
)

// 客厅伴侣服务: the desktop either serves paired MyDouyin TVs on the LAN
// ("server"), connects as a client to an external companion such as a NAS
// headless companion or another desktop ("client"), or stays off ("off").
type companionSvc struct {
	mode       string // "off", "server", or "client"
	on         bool   // mirrors mode == "server" for backward compatibility
	srv        *companion.Server
	err        string
	code       string
	codeExp    time.Time
	fw         companionFirewall
	lanAddrs   []string
	lanAddrsAt time.Time

	cli companionClientState
}

func normalizeCompanionMode(mode string, legacyOn bool) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case companionModeServer:
		return companionModeServer
	case companionModeClient:
		return companionModeClient
	case companionModeOff:
		return companionModeOff
	default:
		if legacyOn {
			return companionModeServer
		}
		return companionModeOff
	}
}

func (c *companionSvc) effectiveMode() string {
	return normalizeCompanionMode(c.mode, c.on)
}

func companionModeLabel(mode string) string {
	switch mode {
	case companionModeServer:
		return "作为伴侣服务端"
	case companionModeClient:
		return "连接外部伴侣"
	default:
		return "关闭"
	}
}

func companionModeFromLabel(label string) string {
	switch label {
	case "作为伴侣服务端":
		return companionModeServer
	case "连接外部伴侣":
		return companionModeClient
	default:
		return companionModeOff
	}
}

// companionFirewall is whether Windows Firewall lets TVs reach the
// service (#336): unknown until checked, and where the check failed.
type companionFirewall int

const (
	fwUnknown companionFirewall = iota
	fwAllowed
	fwBlocked
	fwAsking // the UAC prompt to allow it is up
)

// setCompanion turns the local companion server on or off (backward-compatible
// wrapper over setCompanionMode).
func (a *app) setCompanion(on, byUser bool) {
	a.setCompanionMode(onOff(on, companionModeServer, companionModeOff), byUser)
}

// setCompanionMode switches between "off", "server", and "client", always
// stopping the previous role cleanly before starting the new one.
func (a *app) setCompanionMode(mode string, byUser bool) {
	mode = normalizeCompanionMode(mode, false)
	a.comp.mode = mode
	a.comp.on = mode == companionModeServer

	if mode != companionModeServer {
		a.stopCompanionServer()
	}
	if mode != companionModeClient {
		a.stopCompanionClient()
	}

	switch mode {
	case companionModeServer:
		a.startCompanionServer(byUser)
	case companionModeClient:
		a.startCompanionClient()
	}
	a.tvSyncCompanionEngine()
}

func (a *app) startCompanionServer(byUser bool) {
	if a.comp.srv != nil {
		return
	}
	dir := ""
	if a.settingsFile != "" {
		dir = filepath.Dir(a.settingsFile)
	}
	name, _ := os.Hostname()
	srv := companion.NewServer(companion.ServerConfig{StateDir: dir, Name: name, Port: companionPortOverride()}, a.companionHandlers())
	if err := srv.Start(); err != nil {
		a.comp.err = "客厅伴侣服务没能启动：" + err.Error()
		return
	}
	a.comp.srv, a.comp.err = srv, ""
	a.checkCompanionFirewall(byUser)
}

// checkCompanionFirewall learns whether Windows Firewall lets TVs reach the
// service and, with allow, has it let them, which asks for administrator
// rights.
func (a *app) checkCompanionFirewall(allow bool) {
	if allow {
		a.comp.fw = fwAsking
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		ok, err := companion.FirewallAllowed(ctx)
		var allowErr error
		if err == nil && !ok && allow {
			if allowErr = companion.AllowFirewall(ctx); allowErr == nil {
				ok, err = companion.FirewallAllowed(ctx)
			}
		}
		a.post(func() {
			switch {
			case err != nil:
				log.Printf("companion: firewall: %v", err)
				a.comp.fw = fwUnknown
			case ok:
				a.comp.fw = fwAllowed
			default:
				a.comp.fw = fwBlocked
			}
			if allowErr != nil {
				log.Printf("companion: allow through the firewall: %v", allowErr)
				a.toast = "没有放行 Windows 防火墙：" + allowErr.Error()
			}
		})
	}()
}

func (a *app) stopCompanionServer() {
	if a.comp.srv != nil {
		a.comp.srv.Close()
		a.comp.srv = nil
	}
	a.comp.code = ""
	a.comp.err = ""
}

func (a *app) stopCompanion() {
	a.stopCompanionServer()
	a.stopCompanionClient()
}

func (a *app) companionStatusPill() (string, bool) {
	switch a.comp.effectiveMode() {
	case companionModeServer:
		if a.comp.srv != nil {
			return "服务端运行中", true
		}
		return "启动失败", false
	case companionModeClient:
		if c := a.comp.cli.client; c != nil {
			if _, paired := c.Paired(); paired {
				if c.Online() || a.comp.cli.online {
					return "已连接", true
				}
				return "离线缓存", false
			}
		}
		return "待配对", false
	default:
		return "未开启", false
	}
}

func (a *app) companionHandlers() companion.Handlers {
	return companion.Handlers{
		Export:        a.companionExport,
		History:       a.hub,
		HistorySynced: func() { a.post(a.hgTakeSyncedHistory) },
		YTPrepare:     a.companionYT,
		WebEval:       a.companionWebEval,
		EngineURL:     a.companionEngine,
	}
}

// companionFiles are what an export takes, by part: paths under
// os.UserConfigDir(). Douyin's guard keys stay: they bind its writes to
// this machine, and the TV's go through this machine's page.
var companionFiles = map[string][]string{
	companion.PartConfig: {
		"Douyin/settings.json",
		"Douyin/live-follows.json",
		"Douyin/ximalaya-subs.json",
		"Douyin/dongpian-history.json",
		"Douyin/fanqie/fanqie-shelf.json",
		"Douyin/tvbox/tvbox-state.json",
		"Douyin/tvbox/tvbox-favorites.json",
		"Douyin/tvbox/tvbox-history.json",
	},
	companion.PartSessions: {
		"Douyin/bilibili-session.json",
		"Douyin/bilibili-device.json",
		"Douyin/youtube-session.json",
		"Douyin/renren-session.json",
		"Douyin/hongguo-session.json",
		"Douyin/hongguo-device.json",
		"Douyin/ximalaya-session.json",
		"Douyin/dongpian-session.json",
		"Douyin/huya-cookies.json",
		"Douyin/douyu-cookies.json",
		"Douyin/cookies.json",
	},
}

const (
	companionTVBoxStatePath    = "Douyin/tvbox/tvbox-state.json"
	companionFanqieSessionPath = "Douyin/fanqie/fanqie-session.json"
	companionTikTokCookiesPath = "TikTok/cookies.json"
)

// companionFanqieSessionFn reads the desktop's persisted Fanqie web session
// JSON for companion export. Swapped in tests so unit tests never trigger OS
// keychain prompts.
var companionFanqieSessionFn = readDesktopFanqieSession

func readDesktopFanqieSession() (string, error) {
	if testing.Testing() {
		return "", fq.ErrSecretNotFound
	}
	return fqSystemSecrets.Get(fq.AuthSecretKey)
}

func companionExport(ctx context.Context, parts []string) (companion.Export, error) {
	return companionExportWithPlugins(ctx, parts, nil)
}

func (a *app) companionExport(ctx context.Context, parts []string) (companion.Export, error) {
	return companionExportWithPlugins(ctx, parts, a.pluginIDs())
}

func companionExportWithPlugins(_ context.Context, parts []string, extraPluginIDs []string) (companion.Export, error) {
	root, err := appUserConfigDir()
	if err != nil {
		return companion.Export{}, err
	}
	var out companion.Export
	seenPath := map[string]bool{}
	addFile := func(rel string) {
		if seenPath[rel] {
			return
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return // not signed in there, or never set up
		}
		if rel == companionTVBoxStatePath {
			state, extra, err := tvbox.PortableState(filepath.Join(root, "Douyin", "tvbox"), b)
			if err != nil {
				return
			}
			b = state
			for _, f := range extra {
				out.Files = append(out.Files, companion.File{Path: "Douyin/tvbox/" + f.Path, Data: f.Data})
			}
		}
		if id, ok := companion.PluginSessionIDFromPath(rel); ok && !companion.InspectPluginSession(id, b).LoggedIn {
			return
		}
		if _, ok := companion.PluginSecretsIDFromPath(rel); ok && !companion.HasPluginSecrets(b) {
			return
		}
		seenPath[rel] = true
		out.Files = append(out.Files, companion.File{Path: rel, Data: b})
	}
	for _, part := range parts {
		for _, rel := range companionFiles[part] {
			addFile(rel)
		}
		switch part {
		case companion.PartConfig:
			for _, id := range extraPluginIDs {
				if cleanID := sanitizePluginFileID(id); cleanID != "" {
					addFile("Douyin/" + cleanID + "-history.json")
					addFile("Douyin/" + cleanID + "-origins.json")
					addFile("Douyin/" + cleanID + "-kv.json")
				}
			}
		case companion.PartSessions:
			for _, id := range extraPluginIDs {
				if cleanID := sanitizePluginFileID(id); cleanID != "" {
					addFile("Douyin/" + cleanID + "-session.json")
					addFile("Douyin/" + cleanID + "-secrets.json")
				}
			}
			if companionFanqieSessionFn != nil {
				if raw, err := companionFanqieSessionFn(); err == nil && strings.TrimSpace(raw) != "" {
					if encoded, err := fq.EncodeFileSecret(fq.AuthSecretKey, raw); err == nil {
						out.Files = append(out.Files, companion.File{Path: companionFanqieSessionPath, Data: encoded})
					}
				}
			}
			if raw := douyinLoginsExport(root); raw != nil {
				out.Files = append(out.Files, companion.File{Path: "Douyin/" + dy.LoginsFile, Data: raw})
			}
			if raw, err := tiktok.ExportPersistedCookiesJSON(); err == nil && len(raw) > 0 {
				out.Files = append(out.Files, companion.File{Path: companionTikTokCookiesPath, Data: raw})
			} else if err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("companion: export tiktok cookies: %v", err)
			}
		}
	}
	return out, nil
}

// companionYT signs a TV's YouTube stream with this machine's signer.
func (a *app) companionYT(ctx context.Context, req companion.YTPrepareRequest) (companion.YTPrepareResult, error) {
	var svc yt.Service
	a.call(func() {
		if y := a.ensureYT(); y != nil {
			svc = y.svc
		}
	})
	if svc == nil {
		return companion.YTPrepareResult{}, errors.New("电脑上的 YouTube 没有就绪")
	}
	switch {
	case req.ServerABRURL != "":
		u, tok, err := a.ytWeb.PrepareSABR(ctx, svc, &yt.WatchSession{
			VideoID: req.VideoID, ServerABRURL: req.ServerABRURL, PlayerJSURL: req.PlayerJSURL,
			BgChallenge: (*yt.BotGuardChallenge)(req.BgChallenge), YTCfgRaw: req.YTCfgRaw,
		})
		return companion.YTPrepareResult{SolvedURL: u, PoToken: tok}, err
	case req.OrigN != "":
		n, err := a.ytWeb.SolveN(ctx, svc, req.PlayerJSURL, req.OrigN)
		return companion.YTPrepareResult{SolvedN: n}, err
	case req.VideoID != "":
		tok, err := a.ytWeb.MintPoToken(ctx, svc, req.VideoID)
		return companion.YTPrepareResult{PoToken: tok}, err
	}
	return companion.YTPrepareResult{}, errors.New("缺少要签名的视频")
}

// companionWebEval runs a TV's script on this machine's Douyin or TikTok
// page, signed in as here.
func (a *app) companionWebEval(ctx context.Context, req companion.WebEvalRequest) (companion.WebEvalResult, error) {
	var w dy.Web = &a.web
	if req.Platform == "tiktok" {
		w = &a.ttWeb
	}
	var out companion.WebEvalResult
	switch req.Op {
	case companion.OpEval:
		v, err := w.Eval(ctx, req.JS)
		if err != nil {
			return out, err
		}
		if len(v) == 0 || !json.Valid(v) {
			v = []byte("null")
		}
		out.Value = v
	case companion.OpLoad:
		if err := w.Load(ctx, req.URL, false); err != nil {
			return out, err
		}
		out.Value = []byte("true")
	case companion.OpCookies:
		cs, err := w.Cookies()
		if err != nil {
			return out, err
		}
		for _, k := range cs {
			out.Cookies = append(out.Cookies, companion.WebCookie{Name: k.Name, Value: k.Value, Domain: k.Domain, Path: k.Path,
				Expires: k.Expires, Secure: k.Secure, HTTPOnly: k.HTTPOnly})
		}
		out.Value = []byte("null")
	default:
		return out, fmt.Errorf("未知操作 %q", req.Op)
	}
	return out, nil
}

// companionEngine starts this machine's TVBox T3 engine for a TV.
func (a *app) companionEngine(ctx context.Context) (string, error) {
	var t *tvApp
	a.call(func() { t = a.ensureTV() })
	cs := t.companion()
	if cs == nil {
		return "", errors.New("电脑上没有安卓源引擎")
	}
	st, err := cs.StartCompanion(ctx)
	if err != nil {
		return "", err
	}
	if st.BaseURL == "" {
		return "", errors.New("电脑上的安卓源引擎没有运行")
	}
	return st.BaseURL, nil
}

// tvSendToLivingRoom sends what MyTV plays to the TV, at the point it is at, as
// the player records it on the hub's timeline.
func (a *app) tvSendToLivingRoom(tp *tvPlayer, send func(companion.Handoff) int) {
	if send == nil {
		a.toast = "先在设置里打开「客厅伴侣服务」"
		return
	}
	pos := tp.currentPos()
	it := hub.Item{
		Source:    hub.TVBox,
		ID:        tvHubEncodeID(tp.site.Key, tp.vod.ID),
		Episode:   tp.epIdx + 1,
		Title:     tp.title(),
		Author:    tp.site.Name,
		Cover:     tp.vod.CoverURL,
		Duration:  tp.duration(),
		Progress:  pos,
		WatchedAt: time.Now(),
	}
	h := companion.Handoff{Item: it, PositionSec: int(pos.Seconds()), Episode: max(0, tp.epIdx)}
	if send(h) == 0 {
		a.toast = "没有在线的客厅电视"
		return
	}
	a.toast = "已发送到客厅电视，从 " + fmtClock(pos) + " 继续"
}

func fmtClock(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// companionRows are the settings' rows of 客厅伴侣服务.
func (a *app) companionRows(c *ui.Context, row func(label, note string, control func()), seg func(key, label, cur string, opts []string, onPick func(string))) {
	mode := a.comp.effectiveMode()
	row("伴侣角色", "作为服务端向电视同步本机配置，或作为客户端连接外部伴侣（如 NAS / 另一台电脑）", func() {
		seg("companion-mode", "客厅伴侣角色", companionModeLabel(mode), []string{"关闭", "作为伴侣服务端", "连接外部伴侣"}, func(picked string) {
			a.setCompanionMode(companionModeFromLabel(picked), true)
		})
	})
	if mode == companionModeClient {
		a.companionClientRows(c, row)
		return
	}
	if mode != companionModeServer {
		return
	}
	if a.comp.err != "" {
		row(a.comp.err, "", nil)
	}
	srv := a.comp.srv
	if srv == nil {
		return
	}
	switch a.comp.fw {
	case fwAsking:
		row("正在请求放行 Windows 防火墙", "在弹出的「用户账户控制」窗口里点「是」", nil)
	case fwBlocked:
		row("Windows 防火墙没有放行客厅伴侣", "电视会找不到这台电脑；点「放行」，再在弹出的窗口里点「是」", func() {
			if ui.Button(c.Key("companion-firewall"), tl("放行")).Clicked() {
				a.checkCompanionFirewall(true)
			}
		})
	}
	note := "在电视侧边栏的「桌面伴侣」里输入，5 分钟内有效"
	code := a.comp.code
	if code == "" || time.Now().After(a.comp.codeExp) {
		code, note = "——", "点「生成」得到配对码"
	}
	row("配对码 "+code, note, func() {
		if ui.Button(c.Key("companion-code"), tl("生成")).Clicked() {
			a.comp.code, a.comp.codeExp = srv.NewCode()
		}
	})
	devs := srv.Devices()
	label := fmt.Sprintf("已配对 %d 台电视，在线 %d 台", len(devs), srv.Online())
	row(label, a.companionAddrNote(srv.Port()), nil)
	for _, d := range devs {
		row(d.Name, "配对于 "+d.PairedAt.Format("2006-01-02 15:04"), func() {
			if ui.Button(c.Key("companion-forget:"+d.ID), tl("解除配对")).Clicked() {
				if err := srv.Forget(d.ID); err != nil {
					a.toast = "解除配对失败：" + err.Error()
				} else {
					a.toast = "已解除「" + d.Name + "」的配对"
				}
			}
		})
	}
}

func (a *app) companionAddrNote(port int) string {
	if a.comp.lanAddrsAt.IsZero() || time.Since(a.comp.lanAddrsAt) >= 5*time.Second {
		a.comp.lanAddrs = companion.LocalLANAddrs()
		a.comp.lanAddrsAt = time.Now()
	}
	return companionAddressNote(a.comp.lanAddrs, port)
}

func companionPortOverride() int {
	raw := strings.TrimSpace(os.Getenv("MYDOUYIN_COMPANION_PORT"))
	if raw == "" {
		return 0
	}
	p, err := strconv.Atoi(raw)
	if err != nil || p < 1 || p > 65535 {
		return 0
	}
	return p
}

func companionAddressNote(addrs []string, port int) string {
	const maxShown = 3
	shown := make([]string, 0, maxShown)
	for _, ip := range addrs {
		ip = strings.TrimSpace(ip)
		if ip == "" {
			continue
		}
		shown = append(shown, fmt.Sprintf("%s:%d", ip, port))
		if len(shown) >= maxShown {
			break
		}
	}
	if len(shown) == 0 {
		return fmt.Sprintf("端口 %d", port)
	}
	return tl("地址") + " " + strings.Join(shown, " / ")
}
