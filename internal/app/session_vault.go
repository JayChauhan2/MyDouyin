package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/companion"
	"douyin/internal/davsync"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/tiktok"
	"douyin/internal/tvbox"
)

const (
	sessionVaultFormat     = "mydouyin-encrypted-sessions"
	sessionVaultVersion    = 1
	sessionVaultKDF        = "pbkdf2-sha256"
	sessionVaultIterations = 210_000
	sessionVaultMaxIter    = 10_000_000
	sessionVaultMinPass    = 8
	sessionVaultMaxBytes   = 32 << 20
	sessionVaultTVPanPath  = "Douyin/tvbox/pan-cookies.json"
)

var (
	sessionVaultFilters = []mygo.FileFilter{{Name: "MyDouyin 加密登录会话", Extensions: []string{"mydouyin-sessions", "json"}}}
)

type sessionVaultEnvelope struct {
	Format     string    `json:"format"`
	Version    int       `json:"version"`
	KDF        string    `json:"kdf"`
	Iterations int       `json:"iterations"`
	Salt       []byte    `json:"salt"`
	Nonce      []byte    `json:"nonce"`
	Ciphertext []byte    `json:"ciphertext"`
	ExportedAt time.Time `json:"exportedAt"`
	AppVersion string    `json:"appVersion"`
}

func (e sessionVaultEnvelope) aad() []byte {
	return fmt.Appendf(nil, "%s/%d/%s/%d", e.Format, e.Version, e.KDF, e.Iterations)
}

type sessionVaultPlatform struct {
	ID    string           `json:"id"`
	Name  string           `json:"name"`
	Files []companion.File `json:"files"`
}

type sessionVaultPayload struct {
	ExportedAt time.Time              `json:"exportedAt"`
	Platform   string                 `json:"platform"`
	AppVersion string                 `json:"appVersion"`
	Items      []sessionVaultPlatform `json:"items"`
}

type sessionVaultUIState struct {
	open, isImport, busy bool
	errText, fileName    string
	password, confirm    string
	passBox, confirmBox  ui.Handle
	rawFile              []byte
	decrypted            *sessionVaultPayload
	items                []sessionVaultPlatform
	selected             map[string]bool
}

func (a *app) sessionVaultState() *sessionVaultUIState {
	return &a.sessionVault
}

func (st *sessionVaultUIState) wipe() { *st = sessionVaultUIState{} }
func (st *sessionVaultUIState) selectAll(on bool) {
	st.selected = make(map[string]bool, len(st.items))
	for _, it := range st.items {
		st.selected[it.ID] = on
	}
}
func isSessionVaultAllowedPath(rel string) bool {
	return davsync.IsAccountPath(rel) || rel == "Douyin/"+dy.LoginsFile || rel == sessionVaultTVPanPath
}

func filterSessionVaultItems(items []sessionVaultPlatform) []sessionVaultPlatform {
	out := make([]sessionVaultPlatform, 0, len(items))
	for _, it := range items {
		var files []companion.File
		for _, f := range it.Files {
			if isSessionVaultAllowedPath(f.Path) && len(bytes.TrimSpace(f.Data)) > 0 {
				files = append(files, companion.File{Path: f.Path, Data: append([]byte(nil), f.Data...)})
			}
		}
		if len(files) > 0 {
			out = append(out, sessionVaultPlatform{ID: it.ID, Name: it.Name, Files: files})
		}
	}
	return out
}

func sessionVaultAEAD(password string, salt []byte, iterations int) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if err != nil {
		return nil, err
	}
	block, _ := aes.NewCipher(key)
	return cipher.NewGCM(block)
}

func sealSessionVault(items []sessionVaultPlatform, password string, now time.Time) ([]byte, error) {
	if len([]rune(password)) < sessionVaultMinPass {
		return nil, fmt.Errorf("加密密码至少需要 %d 位字符", sessionVaultMinPass)
	}
	clean := filterSessionVaultItems(items)
	if len(clean) == 0 {
		return nil, errors.New("请至少选择一个平台")
	}
	nowUTC := now.UTC()
	plain, _ := json.Marshal(sessionVaultPayload{
		ExportedAt: nowUTC, Platform: runtime.GOOS + "/" + runtime.GOARCH, AppVersion: appVersion(), Items: clean,
	})
	env := sessionVaultEnvelope{
		Format: sessionVaultFormat, Version: sessionVaultVersion, KDF: sessionVaultKDF,
		Iterations: sessionVaultIterations, Salt: make([]byte, 32), ExportedAt: nowUTC, AppVersion: appVersion(),
	}
	rand.Read(env.Salt)
	aead, err := sessionVaultAEAD(password, env.Salt, env.Iterations)
	if err != nil {
		return nil, err
	}
	env.Nonce = make([]byte, aead.NonceSize())
	rand.Read(env.Nonce)
	env.Ciphertext = aead.Seal(nil, env.Nonce, plain, env.aad())
	return json.MarshalIndent(env, "", "  ")
}
func openSessionVault(raw []byte, password string) (sessionVaultPayload, error) {
	var env sessionVaultEnvelope
	if len(raw) == 0 || len(raw) > sessionVaultMaxBytes || json.Unmarshal(raw, &env) != nil || env.Format != sessionVaultFormat || env.Version < 1 {
		return sessionVaultPayload{}, errors.New("这不是有效的 MyDouyin 加密登录会话文件")
	}
	if env.Version > sessionVaultVersion || env.KDF != sessionVaultKDF {
		return sessionVaultPayload{}, errors.New("该加密会话来自更新版本的 MyDouyin，请先更新再导入")
	}
	if password == "" {
		return sessionVaultPayload{}, errors.New("请输入解密密码")
	}
	corruptErr := errors.New("加密会话文件已损坏，未修改本地登录状态")
	if env.Iterations < 1 || env.Iterations > sessionVaultMaxIter || len(env.Salt) < 16 || len(env.Ciphertext) == 0 {
		return sessionVaultPayload{}, corruptErr
	}
	aead, err := sessionVaultAEAD(password, env.Salt, env.Iterations)
	if err != nil || len(env.Nonce) != aead.NonceSize() {
		return sessionVaultPayload{}, corruptErr
	}
	plain, err := aead.Open(nil, env.Nonce, env.Ciphertext, env.aad())
	if err != nil {
		return sessionVaultPayload{}, errors.New("密码错误或备份文件已损坏，未修改本地登录状态")
	}
	var payload sessionVaultPayload
	if json.Unmarshal(plain, &payload) != nil {
		return sessionVaultPayload{}, corruptErr
	}
	if payload.Items = filterSessionVaultItems(payload.Items); len(payload.Items) == 0 {
		return sessionVaultPayload{}, errors.New("该加密会话文件中不包含有效的登录会话")
	}
	return payload, nil
}

func (a *app) sessionVaultTVStore(mustExist bool) *tvbox.Store {
	if a.tv != nil && a.tv.store != nil {
		return a.tv.store
	}
	if dir := a.tvDir(); dir != "" && (!mustExist || localFileExists(filepath.Join(dir, "tvbox-state.json"))) {
		return tvbox.NewStore(dir)
	}
	return nil
}

func (a *app) collectSessionVaultPlatforms() []sessionVaultPlatform {
	profileDir := a.companionProfileDir()
	if profileDir == "" {
		return nil
	}
	configRoot := filepath.Dir(profileDir)
	readNonEmpty := func(p string) []byte {
		b, _ := os.ReadFile(p)
		if s := string(bytes.TrimSpace(b)); s != "" && s != "{}" && s != "[]" && s != "null" {
			return b
		}
		return nil
	}
	collectLocal := func(csv string) (fs []companion.File) {
		for _, rel := range strings.Split(csv, ",") {
			if b := readNonEmpty(filepath.Join(profileDir, filepath.FromSlash(rel))); rel != "" && len(b) > 0 {
				fs = append(fs, companion.File{Path: "Douyin/" + rel, Data: b})
			}
		}
		return fs
	}
	var out []sessionVaultPlatform
	push := func(id, name string, files ...companion.File) {
		if len(files) > 0 {
			out = append(out, sessionVaultPlatform{ID: id, Name: name, Files: files})
		}
	}
	for _, sp := range []struct{ id, name, req, opt string }{
		{"douyin", "抖音", "cookies.json", ""}, {"bilibili", "B 站", "bilibili-session.json", "bilibili-device.json"},
		{"youtube", "YouTube", "youtube-session.json", ""}, {"hongguo", "红果短剧", "hongguo-session.json", "hongguo-device.json"},
		{"ximalaya", "喜马拉雅", "ximalaya-session.json", ""}, {"renren", "人人影视", "renren-session.json", ""},
		{"live", "聚合直播（虎牙 / 斗鱼）", "huya-cookies.json,douyu-cookies.json", ""},
	} {
		files := collectLocal(sp.req)
		if sp.id == "douyin" {
			if raw := douyinLoginsExport(configRoot); len(raw) > 0 {
				files = append(files, companion.File{Path: "Douyin/" + dy.LoginsFile, Data: raw})
			}
		}
		if len(files) > 0 {
			push(sp.id, sp.name, append(files, collectLocal(sp.opt)...)...)
		}
	}
	if b := readNonEmpty(filepath.Join(configRoot, "TikTok", "cookies.json")); len(b) > 0 {
		push("tiktok", "TikTok", companion.File{Path: companionTikTokCookiesPath, Data: b})
	} else if sysRoot, err := appUserConfigDir(); err == nil && filepath.Clean(sysRoot) == filepath.Clean(configRoot) {
		if raw, err := tiktok.ExportPersistedCookiesJSON(); err == nil && len(bytes.TrimSpace(raw)) > 0 {
			push("tiktok", "TikTok", companion.File{Path: companionTikTokCookiesPath, Data: raw})
		}
	}
	fqData := readNonEmpty(filepath.Join(profileDir, "fanqie", "fanqie-session.json"))
	if companionFanqieSessionFn != nil {
		if raw, err := companionFanqieSessionFn(); err == nil && strings.TrimSpace(raw) != "" {
			fqData, _ = fq.EncodeFileSecret(fq.AuthSecretKey, raw)
		}
	}
	if len(fqData) > 0 {
		push("fanqie", "番茄小说", companion.File{Path: companionFanqieSessionPath, Data: fqData})
	}
	if store := a.sessionVaultTVStore(true); store != nil {
		if raw, err := json.Marshal(store.LoadState().PanCookies); err == nil && len(raw) > 2 && string(raw) != "null" {
			push("tvbox", "影视网盘（TVBox）", companion.File{Path: sessionVaultTVPanPath, Data: raw})
		}
	}
	if entries, err := os.ReadDir(profileDir); err == nil {
		for _, ent := range entries {
			fn := ent.Name()
			if ent.IsDir() || !strings.HasSuffix(fn, "-session.json") || strings.Contains(" bilibili-session.json youtube-session.json renren-session.json hongguo-session.json ximalaya-session.json ", " "+fn+" ") {
				continue
			}
			if id := sanitizePluginFileID(strings.TrimSuffix(fn, "-session.json")); id != "" {
				name := id
				if m, ok := a.lookupPluginManifest(id); ok {
					name = firstNonEmptyStr(m.Label, m.Name, id)
				}
				push("plugin:"+id, name, collectLocal(fn)...)
			}
		}
	}
	return out
}

func (a *app) restoreSessionVaultPlatforms(items []sessionVaultPlatform, selected map[string]bool) (int, error) {
	var regular []companion.File
	var panCookies map[string]string
	chosen := 0
	for _, it := range items {
		if !selected[it.ID] || len(it.Files) == 0 {
			continue
		}
		for _, f := range it.Files {
			_, importOK := pcCompanionImportPath(f.Path)
			if !isSessionVaultAllowedPath(f.Path) || len(bytes.TrimSpace(f.Data)) == 0 || (f.Path != sessionVaultTVPanPath && !importOK) {
				return 0, errors.New("加密会话文件包含无效路径，已取消导入")
			}
			if f.Path == sessionVaultTVPanPath {
				if json.Unmarshal(f.Data, &panCookies) != nil {
					return 0, errors.New("加密会话文件已损坏，未修改本地登录状态")
				}
			} else {
				regular = append(regular, f)
			}
		}
		chosen++
	}
	if chosen == 0 {
		return 0, errors.New("请至少选择一个平台")
	}
	if len(regular) > 0 {
		if _, _, _, _, err := a.importPCCompanionFilesWithCleanup(regular, pcCompanionSettings{}, nil, false, false); err != nil {
			return 0, err
		}
	}
	if len(panCookies) > 0 {
		store := a.sessionVaultTVStore(false)
		if store == nil {
			return 0, errors.New("找不到设置文件夹")
		}
		for provider, cookie := range panCookies {
			if strings.TrimSpace(provider) != "" && strings.TrimSpace(cookie) != "" {
				st, err := store.SetPanCookie(provider, cookie)
				if err != nil {
					return 0, err
				}
				if a.tv != nil {
					a.tv.state = st
				}
			}
		}
		if a.tv != nil {
			a.tvSyncSavedPanCookies()
		}
	}
	return chosen, nil
}
func (a *app) openSessionVaultExport() {
	st := a.sessionVaultState()
	st.wipe()
	st.open, st.items = true, a.collectSessionVaultPlatforms()
	st.selectAll(true)
}
func (a *app) openSessionVaultImportPicker() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: tl("选择加密登录会话文件"), Filters: sessionVaultFilters})
		if err == nil && len(paths) == 0 {
			return
		}
		var raw []byte
		var name string
		if err == nil {
			name = filepath.Base(paths[0])
			if info, statErr := os.Stat(paths[0]); statErr == nil && info.Size() > sessionVaultMaxBytes {
				err = errors.New("这不是有效的 MyDouyin 加密登录会话文件")
			} else {
				raw, err = os.ReadFile(paths[0])
			}
		}
		a.post(func() {
			if err != nil {
				a.toast = "导入失败：" + err.Error()
			} else {
				st := a.sessionVaultState()
				st.wipe()
				st.open, st.isImport, st.fileName, st.rawFile = true, true, name, raw
			}
		})
	}()
}

func (a *app) runSessionVaultExport() {
	st := a.sessionVaultState()
	var picked []sessionVaultPlatform
	for _, it := range st.items {
		if st.selected[it.ID] {
			picked = append(picked, it)
		}
	}
	switch {
	case len(picked) == 0:
		st.errText = "请至少选择一个平台"
		return
	case len([]rune(st.password)) < sessionVaultMinPass:
		st.errText = fmt.Sprintf("加密密码至少需要 %d 位字符", sessionVaultMinPass)
		return
	case st.password != st.confirm:
		st.errText = "两次输入的密码不一致"
		return
	}
	st.busy, st.errText = true, ""
	pass, count, win, now := st.password, len(picked), a.win, time.Now()
	go func() {
		sealed, err := sealSessionVault(picked, pass, now)
		var dest string
		if err == nil {
			dest, err = mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent: win, Title: tl("导出加密登录会话"), Filters: sessionVaultFilters,
				DefaultPath: "MyDouyin-加密会话-" + now.Format("20060102-1504") + ".mydouyin-sessions",
			})
			if err == nil && dest != "" {
				err = os.WriteFile(dest, sealed, 0o600)
			}
		}
		a.post(func() {
			cur := a.sessionVaultState()
			cur.busy = false
			if err != nil {
				cur.errText = "导出失败：" + err.Error()
			} else if dest != "" {
				cur.wipe()
				a.toast = fmt.Sprintf("已加密导出 %d 个平台的登录会话", count)
			}
		})
	}()
}

func (a *app) sessionVaultSettingsRow(c *ui.Context, row func(string, string, func())) {
	row("加密登录会话", "独立于普通设置备份，强制密码加密导出或导入已选平台的登录会话（Cookies / Token），用于换机或重装迁移", func() {
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c.Key("session-vault-export"), tl("导出加密登录会话")).Clicked() {
				a.openSessionVaultExport()
			}
			if ui.Button(c.Key("session-vault-import"), tl("导入加密登录会话")).Clicked() {
				a.openSessionVaultImportPicker()
			}
		})
	})
}

func (a *app) sessionVaultDialog(c *ui.Context) {
	st := a.sessionVaultState()
	if !st.open {
		return
	}
	width, _ := c.Size()
	title := onOff(st.isImport, "导入加密登录会话", "导出加密登录会话")
	ui.DialogBase(c.Key("session-vault-dialog"), &st.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Width(min(440, width-32)).Padding(18, 20, 20, 20).Gap(10).Radius(14).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl(title))
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(title)).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
			if iconButton(c.Key("close-session-vault"), iconClose, 16, pal.muted, "关闭加密会话窗口").Clicked() {
				st.wipe()
			}
		})
		notice := func(msg string) {
			ui.Box(c).Padding(10, 12).Radius(10).Background(pal.hover).Border(1, pal.hairline).Children(func() { ui.Text(c, tl(msg)).FontSize(12).TextColor(pal.accent) })
		}
		passInput := func(key string, box *ui.Handle, val *string, placeholder, label string) {
			ui.Text(c, tl(label)).FontSize(12).FontWeight(600).TextColor(pal.text)
			ui.Row(c.Key(key+"-wrap")).Height(34).PaddingX(10).Radius(8).AlignItems(ui.Center).Background(pal.searchTint).
				Border(1, onOff(c.Focused(*box), pal.focusBorder, pal.searchBorder)).Children(func() {
				ui.TextInputBase(c.Key(key), val).Bind(box).Grow(1).Password().Placeholder(tl(placeholder)).FontSize(12.5).Label(tl(label))
			})
		}
		checklist := func(header string) {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, tl(header)).FontSize(12.5).FontWeight(600).TextColor(pal.text).Grow(1)
				if len(st.items) > 1 {
					if ui.Button(c.Key("sv-all"), tl("全选")).Clicked() {
						st.selectAll(true)
					}
					if ui.Button(c.Key("sv-none"), tl("取消全选")).Clicked() {
						st.selectAll(false)
					}
				}
			})
			if len(st.items) == 0 {
				ui.Text(c, tl("当前未检测到已登录的平台会话")).FontSize(12.5).TextColor(pal.muted)
			} else {
				ui.Scroll(c.Key("sv-platforms")).MaxHeight(170).Gap(6).Children(func() {
					for _, it := range st.items {
						checked := st.selected[it.ID]
						ui.Checkbox(c.Key("sv-item-"+it.ID), &checked, tl(it.Name))
						st.selected[it.ID] = checked
					}
				})
			}
		}
		footer := func(key, label string, disabled bool, onClick func()) {
			if st.errText != "" {
				ui.Text(c, tl(st.errText)).FontSize(12).TextColor(pal.accent).MaxLines(3)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("sv-cancel"), tl("取消")).Clicked() {
					st.wipe()
				}
				if btn := ui.Button(c.Key(key), tl(label)); disabled {
					btn.Disabled(true)
				} else if btn.Clicked() {
					onClick()
				}
			})
		}
		if !st.isImport {
			notice("安全提示：登录会话等同于账号完整访问权限，请设置高强度密码并妥善保管导出文件，切勿分享给他人。")
			checklist("选择要导出的平台")
			passInput("sv-pass", &st.passBox, &st.password, "至少 8 位字符，用于加密会话包", "加密密码")
			passInput("sv-confirm", &st.confirmBox, &st.confirm, "再次输入密码确认", "确认密码")
			footer("sv-do-export", onOff(st.busy, "加密中…", "导出加密文件"), st.busy || len(st.items) == 0, a.runSessionVaultExport)
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, rawStr(st.fileName)).FontSize(12.5).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if !st.busy && ui.Button(c.Key("sv-repick"), tl("重新选择")).Clicked() {
				a.openSessionVaultImportPicker()
			}
		})
		notice("安全提示：仅导入你本人创建的加密会话文件；导入将替换所选平台当前的本地登录状态。")
		if st.decrypted == nil {
			passInput("sv-dec-pass", &st.passBox, &st.password, "输入导出时设置的密码", "解密密码")
			footer("sv-do-decrypt", onOff(st.busy, "解密中…", "解密查看"), st.busy, func() {
				if st.password == "" {
					st.errText = "请输入解密密码"
					return
				}
				st.busy, st.errText = true, ""
				raw, pass := st.rawFile, st.password
				go func() {
					payload, err := openSessionVault(raw, pass)
					a.post(func() {
						cur := a.sessionVaultState()
						cur.busy = false
						if err != nil {
							cur.errText = err.Error()
						} else {
							cur.password, cur.decrypted, cur.items = "", &payload, payload.Items
							cur.selectAll(true)
						}
					})
				}()
			})
			return
		}
		ui.Text(c, tl(fmt.Sprintf("导出于 %s（%s）", st.decrypted.ExportedAt.Local().Format("2006-01-02 15:04"), st.decrypted.Platform))).FontSize(12).TextColor(pal.muted)
		checklist("选择要导入的平台")
		footer("sv-do-import", "导入所选平台", false, func() {
			if n, err := a.restoreSessionVaultPlatforms(st.items, st.selected); err != nil {
				st.errText = err.Error()
			} else {
				st.wipe()
				a.toast = fmt.Sprintf("已导入 %d 个平台的登录会话", n)
			}
		})
	})
	if !st.open {
		st.wipe()
	}
}
