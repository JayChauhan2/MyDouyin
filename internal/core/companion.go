package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"douyin/internal/companion"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/hub"
	"douyin/internal/live"
	"douyin/internal/tvbox"
)

// companionState is the TV's side of the desktop companion: the client, its
// event stream, and the offloader the modes reach the desktop through.
type companionState struct {
	c         *Core
	client    *companion.Client
	ctx       context.Context
	cancel    context.CancelFunc
	probeHost func(context.Context, string, time.Duration) (companion.Peer, error)

	mu       sync.Mutex
	caps     []string
	syncTime *time.Timer // a pending history sync

	// syncMu runs one desktop sync or snapshot switch at a time, export through
	// import, so an older snapshot cannot land after a newer one.
	syncMu sync.Mutex
}

// externalEngine is MyTV's hook for the desktop's TVBox T3 engine.
type externalEngine interface {
	SetExternalEngine(engineURL string) error
}

func newCompanionState(c *Core) *companionState {
	id := c.cfg.DeviceID
	if id == "" {
		id = "tv-" + randHex(6)
	}
	name := c.cfg.DeviceName
	if name == "" {
		name = "MyDouyin TV"
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &companionState{
		c:         c,
		client:    companion.NewClient(filepath.Join(c.env.dataDir, "companion.json"), id, name),
		ctx:       ctx,
		cancel:    cancel,
		probeHost: companion.ProbeHost,
	}
	c.env.setOffload(offloadClient{s.client})
	c.env.built = s.built
	c.env.paired = func() bool { _, ok := s.client.Paired(); return ok }
	go s.client.Run(ctx, s.onEvent, s.onStatus)
	return s
}

func (s *companionState) close() {
	s.cancel()
	s.mu.Lock()
	if s.syncTime != nil {
		s.syncTime.Stop()
	}
	s.mu.Unlock()
}

// built points MyTV at the desktop's engine as it is built.
func (s *companionState) built(m Mode, a adapter) {
	if e, ok := a.(externalEngine); ok {
		_ = e.SetExternalEngine(s.client.EngineURL())
	}
}

func (s *companionState) updateEngine() {
	s.c.profileMu.RLock()
	defer s.c.profileMu.RUnlock()
	if l := s.c.lazyModeOf(ModeTVBox); l != nil {
		if a := l.loaded(); a != nil {
			s.built(ModeTVBox, a)
		}
	}
}

func (s *companionState) onStatus(online bool) {
	peer, paired := s.client.Paired()
	if online || s.c.env.settings.Get().TVBoxLocalT3 {
		s.updateEngine()
	}
	s.c.env.events.Emit(EvCompanionStatus, map[string]any{"paired": paired, "online": online, "peerName": peer.Name})
	if !online {
		return
	}
	targetID := peer.ID
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
		defer cancel()
		if p, err := s.client.Ping(ctx); err == nil {
			if cur, ok := s.client.Paired(); ok && cur.ID == targetID {
				s.mu.Lock()
				s.caps = append([]string(nil), p.Capabilities...)
				s.mu.Unlock()
				s.c.updateCompanionSnapshotCaps(targetID, p.Capabilities)
			}
		}
		_, _ = s.syncHistory(ctx)
	}()
}

func (s *companionState) onEvent(ev companion.Event) {
	if ev.Type == companion.EvHistory {
		s.historyChanged()
		return
	}
	if ev.Type != companion.EvHandoff {
		return
	}
	var h companion.Handoff
	if json.Unmarshal(ev.Payload, &h) != nil || h.Item.ID == "" {
		return
	}
	if m, ok := s.c.parseMode(string(h.Item.Source)); !ok || m == ModeLive && isDesktopLiveInput(h.Item.ID) {
		return
	}
	s.c.env.events.Emit(EvHandoff, map[string]any{
		"card": s.c.itemCard(h.Item), "positionSec": h.PositionSec, "episode": h.Episode,
	})
}

// historyChanged syncs the timeline with the desktop 10 s after the last
// change, so a playing video's progress reports make one sync.
func (s *companionState) historyChanged() {
	if !s.client.Online() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.syncTime != nil {
		s.syncTime.Stop()
	}
	s.syncTime = time.AfterFunc(10*time.Second, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = s.syncHistory(ctx)
	})
}

// syncHistory sends the TV's timeline and records the desktop's merged one:
// both sides keep each item's latest play (hub.Log.Record is LWW by
// WatchedAt), so repeating a sync changes nothing.
func (s *companionState) syncHistory(ctx context.Context) (int, error) {
	merged, err := s.client.SyncHistory(ctx, s.c.env.hub.Recent(0))
	if err != nil {
		return 0, err
	}
	items := slices.DeleteFunc(merged, func(it hub.Item) bool { return it.WatchedAt.IsZero() })
	s.c.env.hub.RecordBatch(items)
	s.c.profileMu.RLock()
	if l := s.c.lazyModeOf(ModeHongguo); l != nil {
		if h, ok := l.loaded().(*hongguoMode); ok {
			h.takeSyncedHistory()
		}
	}
	s.c.profileMu.RUnlock()
	return len(merged), nil
}

// offloadClient is the companion client as the modes' offloader.
type offloadClient struct{ c *companion.Client }

func (o offloadClient) Online() bool { return o.c.Online() }

func (o offloadClient) WebEval(ctx context.Context, platform, op, pageURL, js string) (WebResult, error) {
	r, err := o.c.WebEval(ctx, companion.WebEvalRequest{Platform: platform, Op: op, URL: pageURL, JS: js})
	if err != nil {
		return WebResult{}, err
	}
	out := WebResult{Value: r.Value}
	for _, ck := range r.Cookies {
		out.Cookies = append(out.Cookies, webCookie{Name: ck.Name, Value: ck.Value, Domain: ck.Domain, Path: ck.Path,
			Expires: ck.Expires, Secure: ck.Secure, HTTPOnly: ck.HTTPOnly})
	}
	return out, nil
}

func (o offloadClient) YTPrepare(ctx context.Context, req YTPrepare) (YTPrepared, error) {
	r, err := o.c.YTPrepare(ctx, companion.YTPrepareRequest(req))
	if err != nil {
		return YTPrepared{}, err
	}
	return YTPrepared(r), nil
}

func (c *Core) compDiscover(r *http.Request) (any, error) {
	peers, err := companion.Discover(r.Context(), 1500*time.Millisecond)
	if err != nil {
		return nil, ErrUpstream(err)
	}
	for _, f := range peers {
		c.comp.client.Rehost(f) // update DHCP IP/port for any matching saved companion
	}
	if peers == nil {
		peers = []companion.Peer{}
	}
	return map[string]any{"peers": peers}, nil
}

func companionPairMessage(err error) string {
	if err == nil {
		return "电脑未返回有效端口，请填写电脑上显示的完整 IP:端口"
	}
	msg := strings.ToLower(err.Error())
	var reason string
	switch {
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), strings.Contains(msg, "no route to host"), strings.Contains(msg, "ehostunreach"):
		reason = "无路由至主机"
	case errors.Is(err, syscall.ECONNREFUSED), strings.Contains(msg, "connection refused"):
		reason = "电脑拒绝连接，请确认桌面伴侣已开启"
	case errors.Is(err, companion.ErrProbeTimeout):
		reason = "探测电脑超时"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT), strings.Contains(msg, "i/o timeout"):
		reason = "连接电脑超时"
	default:
		return err.Error()
	}
	return reason + "。请确认两端在同一局域网，填写电脑实体网卡的 IP:端口，确认防火墙已放行。可尝试关闭 VPN、代理和路由器的 AP 隔离。"
}

func (c *Core) compPair(r *http.Request) (any, error) {
	var body struct {
		Host string `json:"host"`
		Port int    `json:"port"`
		Code string `json:"code"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	body.Code = strings.TrimSpace(body.Code)
	host, port, err := parseCompanionAddr(body.Host, body.Port)
	if err != nil {
		return nil, errBadRequest(err.Error())
	}
	if len(body.Code) != 6 {
		return nil, errBadRequest("需要电脑的地址和 6 位配对码")
	}
	if port == 0 {
		probe := c.comp.probeHost
		if probe == nil {
			probe = companion.ProbeHost
		}
		probed, err := probe(r.Context(), host, 2*time.Second)
		if err != nil || probed.Port <= 0 {
			return nil, &Error{
				Status:  http.StatusBadGateway,
				Code:    "pair_failed",
				Message: companionPairMessage(err),
				Action:  ActionRetry,
			}
		}
		port = probed.Port
	}
	peer, err := c.comp.client.Pair(r.Context(), host, port, body.Code)
	if err != nil {
		return nil, &Error{Status: http.StatusForbidden, Code: "pair_failed", Message: companionPairMessage(err), Action: ActionRetry}
	}
	c.comp.mu.Lock()
	c.comp.caps = nil
	c.comp.mu.Unlock()
	c.comp.updateEngine()
	go func() { // bring the desktop's setup over at once
		ctx, cancel := context.WithTimeout(c.comp.ctx, time.Minute)
		defer cancel()
		if res, err := c.syncCompanion(ctx); err != nil {
			c.env.events.Emit(EvToast, map[string]string{"message": "同步电脑配置失败：" + err.Error(), "level": "warn"})
		} else {
			c.env.events.Emit(EvToast, map[string]string{"message": res.summary(), "level": "info"})
		}
	}()
	return map[string]any{"paired": true, "peerId": peer.ID, "peerName": peer.Name}, nil
}

// parseCompanionAddr parses a desktop host with an optional inline ":port".
// A resulting port of 0 means the caller should probe DiscoveryPort via UDP.
func parseCompanionAddr(rawHost string, rawPort int) (string, int, error) {
	if rawPort < 0 || rawPort > 65535 {
		return "", 0, errors.New("端口应为 1-65535 之间的数字")
	}
	s := strings.NewReplacer("：", ":", "。", ".").Replace(strings.TrimSpace(rawHost))
	for _, prefix := range []string{"http://", "https://"} {
		if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
			s = s[len(prefix):]
			break
		}
	}
	s = strings.TrimRight(s, "/")
	if s == "" {
		return "", 0, errors.New("需要电脑的地址和 6 位配对码")
	}
	host, port := s, rawPort
	if strings.Contains(s, ":") {
		if h, pStr, err := net.SplitHostPort(s); err == nil {
			p, err := strconv.Atoi(pStr)
			if err != nil || p <= 0 || p > 65535 {
				return "", 0, errors.New("端口应为 1-65535 之间的数字")
			}
			host, port = h, p
		} else if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") && net.ParseIP(s[1:len(s)-1]) != nil {
			host = s[1 : len(s)-1]
		} else if net.ParseIP(s) != nil {
			host = s
		} else {
			return "", 0, errors.New("电脑地址格式不对，请填写 IP 或 IP:端口")
		}
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, " \t\r\n/?#") {
		return "", 0, errors.New("电脑地址格式不对，请填写 IP 或 IP:端口")
	}
	return host, port, nil
}

func (c *Core) compUnpair(*http.Request) (any, error) {
	if err := c.comp.client.Disconnect(); err != nil {
		return nil, err
	}
	c.comp.mu.Lock()
	c.comp.caps = nil
	c.comp.mu.Unlock()
	c.env.events.Emit(EvCompanionStatus, map[string]any{"paired": false, "online": false, "peerName": ""})
	c.comp.updateEngine()
	return map[string]bool{"ok": true}, nil
}

type savedCompanionView struct {
	PeerID        string   `json:"peerId"`
	PeerName      string   `json:"peerName"`
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	Version       string   `json:"version"`
	Active        bool     `json:"active"`
	Online        bool     `json:"online"`
	Capabilities  []string `json:"capabilities"`
	LastSyncAt    string   `json:"lastSyncAt"`
	HasSnapshot   bool     `json:"hasSnapshot"`
	SnapshotFiles int      `json:"snapshotFiles"`
}

func (c *Core) compStatus(*http.Request) (any, error) {
	peer, paired := c.comp.client.Paired()
	online := c.comp.client.Online()
	c.comp.mu.Lock()
	liveCaps := append([]string{}, c.comp.caps...)
	c.comp.mu.Unlock()

	savedPeers := c.comp.client.Saved()
	saved := make([]savedCompanionView, 0, len(savedPeers))
	activeLastSync := ""
	activeCaps := liveCaps
	for _, sp := range savedPeers {
		snap, hasSnap := c.loadCompanionSnapshot(sp.Peer.ID)
		lastSync := ""
		var itemCaps []string
		snapFiles := 0
		if hasSnap {
			if !snap.SyncedAt.IsZero() {
				lastSync = snap.SyncedAt.UTC().Format(time.RFC3339)
			}
			snapFiles = len(snap.Files)
			itemCaps = append([]string{}, snap.Capabilities...)
		}
		itemOnline := sp.Active && online
		if sp.Active {
			if len(liveCaps) > 0 {
				itemCaps = append([]string{}, liveCaps...)
			}
			if len(activeCaps) == 0 && len(itemCaps) > 0 {
				activeCaps = append([]string{}, itemCaps...)
			}
			activeLastSync = lastSync
		}
		if itemCaps == nil {
			itemCaps = []string{}
		}
		saved = append(saved, savedCompanionView{
			PeerID:        sp.Peer.ID,
			PeerName:      sp.Peer.Name,
			Host:          sp.Peer.Host,
			Port:          sp.Peer.Port,
			Version:       sp.Peer.Version,
			Active:        sp.Active,
			Online:        itemOnline,
			Capabilities:  itemCaps,
			LastSyncAt:    lastSync,
			HasSnapshot:   hasSnap,
			SnapshotFiles: snapFiles,
		})
	}
	if !paired {
		activeCaps = []string{}
		activeLastSync = ""
	} else if activeCaps == nil {
		activeCaps = []string{}
	}
	return map[string]any{
		"paired":       paired,
		"online":       online,
		"peerId":       peer.ID,
		"peerName":     peer.Name,
		"host":         peer.Host,
		"port":         peer.Port,
		"capabilities": activeCaps,
		"lastSyncAt":   activeLastSync,
		"saved":        saved,
	}, nil
}

type activateCompanionResult struct {
	OK              bool   `json:"ok"`
	PeerID          string `json:"peerId"`
	PeerName        string `json:"peerName"`
	Online          bool   `json:"online"`
	AppliedSnapshot bool   `json:"appliedSnapshot"`
	LastSyncAt      string `json:"lastSyncAt"`
}

func (c *Core) compActivate(r *http.Request) (any, error) {
	var body struct {
		PeerID string `json:"peerId"`
	}
	if err := decodeBody(r, &body); err != nil {
		return nil, err
	}
	body.PeerID = strings.TrimSpace(body.PeerID)
	if body.PeerID == "" {
		return nil, errBadRequest("缺少 peerId")
	}
	peer, err := c.comp.client.Activate(body.PeerID)
	if err != nil {
		if errors.Is(err, companion.ErrPeerNotFound) {
			return nil, errNotFound("未找到对应的客厅伴侣记录")
		}
		return nil, err
	}
	appliedSnapshot := false
	lastSyncAt := ""
	var seedCaps []string
	if snap, ok := c.loadCompanionSnapshot(peer.ID); ok {
		if err := c.applyCompanionSnapshot(snap); err != nil {
			return nil, err
		}
		appliedSnapshot = true
		if !snap.SyncedAt.IsZero() {
			lastSyncAt = snap.SyncedAt.UTC().Format(time.RFC3339)
		}
		seedCaps = append([]string(nil), snap.Capabilities...)
	}
	c.comp.mu.Lock()
	c.comp.caps = seedCaps
	c.comp.mu.Unlock()
	c.env.events.Emit(EvCompanionStatus, map[string]any{"paired": true, "online": c.comp.client.Online(), "peerName": peer.Name})
	c.comp.updateEngine()

	targetID := peer.ID
	go func() {
		ctx, cancel := context.WithTimeout(c.comp.ctx, 15*time.Second)
		defer cancel()
		p, err := c.comp.client.Ping(ctx)
		if err != nil {
			return // offline: cached snapshot is already active, do not emit error toast
		}
		if cur, ok := c.comp.client.Paired(); !ok || cur.ID != targetID {
			return
		}
		c.comp.mu.Lock()
		c.comp.caps = append([]string(nil), p.Capabilities...)
		c.comp.mu.Unlock()
		_, _ = c.syncCompanion(ctx)
	}()

	return activateCompanionResult{
		OK:              true,
		PeerID:          peer.ID,
		PeerName:        peer.Name,
		Online:          c.comp.client.Online(),
		AppliedSnapshot: appliedSnapshot,
		LastSyncAt:      lastSyncAt,
	}, nil
}

func (c *Core) compRemoveSaved(r *http.Request) (any, error) {
	peerID := strings.TrimSpace(r.PathValue("id"))
	if peerID == "" {
		return nil, errBadRequest("缺少 peerId")
	}
	wasActive, err := c.comp.client.RemoveSaved(peerID)
	if err != nil {
		return nil, err
	}
	_ = c.removeCompanionSnapshot(peerID)
	if wasActive {
		c.comp.mu.Lock()
		c.comp.caps = nil
		c.comp.mu.Unlock()
		c.env.events.Emit(EvCompanionStatus, map[string]any{"paired": false, "online": false, "peerName": ""})
		c.comp.updateEngine()
	}
	return map[string]bool{"ok": true}, nil
}

func (c *Core) compSync(r *http.Request) (any, error) {
	if _, ok := c.comp.client.Paired(); !ok {
		return nil, ErrNeedCompanion("还没有配对电脑")
	}
	res, err := c.syncCompanion(r.Context())
	if err != nil {
		return nil, ErrUpstream(err)
	}
	return res, nil
}

type syncResult struct {
	Files   int `json:"files"`
	History int `json:"history"`
}

func (r syncResult) summary() string {
	return "已从电脑同步 " + strconv.Itoa(r.Files) + " 项配置与登录、" + strconv.Itoa(r.History) + " 条观看记录"
}

type companionDesktopSettings struct {
	HasSettings  bool            `json:"hasSettings,omitempty"`
	ProxyURL     string          `json:"proxyUrl"`
	TikTokRegion string          `json:"tiktokRegion,omitempty"`
	DanmakuBlock []string        `json:"danmakuBlock,omitempty"`
	TTS          json.RawMessage `json:"tts,omitempty"`
	FQTTS        json.RawMessage `json:"fqTTS,omitempty"`
}

type companionSnapshot struct {
	PeerID       string                   `json:"peerId"`
	PeerName     string                   `json:"peerName"`
	SyncedAt     time.Time                `json:"syncedAt"`
	Capabilities []string                 `json:"capabilities,omitempty"`
	Files        []companion.File         `json:"files,omitempty"`
	Settings     companionDesktopSettings `json:"settings"`
}

type appliedCompanionManifest struct {
	PeerID       string   `json:"peerId,omitempty"`
	ManagedFiles []string `json:"managedFiles,omitempty"`
	ManagedProxy bool     `json:"managedProxy,omitempty"`
	ManagedTTS   bool     `json:"managedTTS,omitempty"`
}

func safeSnapshotName(peerID string) string {
	if isCleanSnapshotID(peerID) {
		return peerID
	}
	sum := sha256.Sum256([]byte(peerID))
	suffix := hex.EncodeToString(sum[:6])
	var b strings.Builder
	for _, r := range peerID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		if b.Len() >= 48 {
			break
		}
	}
	prefix := strings.TrimLeft(b.String(), "_")
	if prefix == "" {
		return "p_" + suffix
	}
	return prefix + "_" + suffix
}

func isCleanSnapshotID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		alnum := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
		if i == 0 && !alnum {
			return false
		}
		if !alnum && ch != '-' && ch != '_' {
			return false
		}
	}
	return true
}

func (c *Core) snapshotDir() string {
	if c.env == nil || c.env.dataDir == "" {
		return ""
	}
	return filepath.Join(c.env.dataDir, "companion-snapshots")
}

func (c *Core) companionSnapshotPath(peerID string) string {
	dir := c.snapshotDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, safeSnapshotName(peerID)+".json")
}

func (c *Core) appliedManifestPath() string {
	dir := c.snapshotDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "_applied.json")
}

func (c *Core) loadAppliedManifest() appliedCompanionManifest {
	p := c.appliedManifestPath()
	if p == "" {
		return appliedCompanionManifest{}
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return appliedCompanionManifest{}
	}
	var m appliedCompanionManifest
	if json.Unmarshal(raw, &m) != nil {
		return appliedCompanionManifest{}
	}
	return m
}

func (c *Core) saveAppliedManifest(m appliedCompanionManifest) error {
	p := c.appliedManifestPath()
	if p == "" {
		return nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeFileAtomic(p, raw)
}

func (c *Core) loadCompanionSnapshot(peerID string) (companionSnapshot, bool) {
	p := c.companionSnapshotPath(peerID)
	if p == "" {
		return companionSnapshot{}, false
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return companionSnapshot{}, false
	}
	var snap companionSnapshot
	if json.Unmarshal(raw, &snap) != nil || snap.PeerID == "" {
		return companionSnapshot{}, false
	}
	return snap, true
}

func (c *Core) saveCompanionSnapshot(snap companionSnapshot) error {
	p := c.companionSnapshotPath(snap.PeerID)
	if p == "" {
		return nil
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return writeFileAtomic(p, raw)
}

func (c *Core) removeCompanionSnapshot(peerID string) error {
	p := c.companionSnapshotPath(peerID)
	if p == "" {
		return nil
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (c *Core) updateCompanionSnapshotCaps(peerID string, caps []string) {
	if peerID == "" || len(caps) == 0 || c.comp == nil {
		return
	}
	c.comp.syncMu.Lock()
	defer c.comp.syncMu.Unlock()
	snap, ok := c.loadCompanionSnapshot(peerID)
	if !ok {
		return
	}
	if slices.Equal(snap.Capabilities, caps) {
		return
	}
	snap.Capabilities = append([]string(nil), caps...)
	_ = c.saveCompanionSnapshot(snap)
}

func isAdditiveOrSettingsPath(rel string) bool {
	return rel == "Douyin/settings.json" || rel == "Douyin/live-follows.json" || rel == "Douyin/fanqie/fanqie-shelf.json" ||
		rel == douyinLoginsPath || rel == tvboxStatePath || companion.IsPluginAuthOrStatePath(rel)
}

// tvboxStatePath holds the TVBox sources and the network-drive libraries a
// user may have added on this device alone (#872).
const tvboxStatePath = "Douyin/tvbox/tvbox-state.json"

// douyinLoginsPath is where Douyin's other accounts come in (#787).
const douyinLoginsPath = "Douyin/" + dy.LoginsFile

func extractCompanionSnapshotData(files []companion.File) ([]companion.File, companionDesktopSettings, error) {
	valid := make([]companion.File, 0, len(files))
	var ds companionDesktopSettings
	for _, f := range files {
		rel, ok := importPath(f.Path)
		if !ok {
			continue
		}
		if rel == "Douyin/settings.json" {
			parsed, err := parseDesktopSettings(f.Data)
			if err != nil {
				return nil, companionDesktopSettings{}, err
			}
			ds = parsed
		}
		valid = append(valid, companion.File{Path: rel, Data: append([]byte(nil), f.Data...)})
	}
	return valid, ds, nil
}

// syncCompanion brings the desktop's config, sessions and history over:
// its files land under the TV's config dir as on the desktop, the modes
// using them are rebuilt, and the TV imports the TikTok region and blocked
// words. The desktop proxy only fills an empty device proxy.
func (c *Core) syncCompanion(ctx context.Context) (syncResult, error) {
	c.comp.syncMu.Lock()
	defer c.comp.syncMu.Unlock()
	peer, paired := c.comp.client.Paired()
	if !paired {
		return syncResult{}, companion.ErrNotPaired
	}
	exp, err := c.comp.client.Export(ctx, companion.PartConfig, companion.PartSessions)
	if err != nil {
		return syncResult{}, err
	}
	if cur, ok := c.comp.client.Paired(); !ok || cur.ID != peer.ID {
		return syncResult{}, companion.ErrNotPaired
	}
	validFiles, ds, err := extractCompanionSnapshotData(exp.Files)
	if err != nil {
		return syncResult{}, err
	}
	n, err := c.applyCompanionFilesLocked(peer.ID, validFiles, ds)
	if err != nil {
		return syncResult{}, err
	}
	c.comp.mu.Lock()
	caps := append([]string(nil), c.comp.caps...)
	c.comp.mu.Unlock()
	if len(caps) == 0 {
		if prev, ok := c.loadCompanionSnapshot(peer.ID); ok && len(prev.Capabilities) > 0 {
			caps = prev.Capabilities
		}
	}
	_ = c.saveCompanionSnapshot(companionSnapshot{
		PeerID:       peer.ID,
		PeerName:     peer.Name,
		SyncedAt:     time.Now().UTC(),
		Capabilities: caps,
		Files:        validFiles,
		Settings:     ds,
	})
	h, _ := c.comp.syncHistory(ctx)
	return syncResult{Files: n, History: h}, nil
}

// applyCompanionSnapshot restores a saved companion's last-synced files and
// settings locally so switching works cleanly even while that companion is offline.
func (c *Core) applyCompanionSnapshot(snap companionSnapshot) error {
	c.comp.syncMu.Lock()
	defer c.comp.syncMu.Unlock()
	_, err := c.applyCompanionFilesLocked(snap.PeerID, snap.Files, snap.Settings)
	return err
}

func (c *Core) applyCompanionFilesLocked(peerID string, files []companion.File, ds companionDesktopSettings) (int, error) {
	prev := c.loadAppliedManifest()
	incoming := make(map[string]bool, len(files))
	for _, f := range files {
		if rel, ok := importPath(f.Path); ok && !isAdditiveOrSettingsPath(rel) {
			incoming[rel] = true
		}
	}
	var stale []string
	for _, oldRel := range prev.ManagedFiles {
		if rel, ok := importPath(oldRel); ok && !isAdditiveOrSettingsPath(rel) && !incoming[rel] {
			stale = append(stale, rel)
		}
	}
	n, managed, setProxy, setTTS, err := c.importFilesWithCleanup(files, ds, stale, prev.ManagedProxy, prev.ManagedTTS)
	if err != nil {
		return n, err
	}
	_ = c.saveAppliedManifest(appliedCompanionManifest{
		PeerID:       peerID,
		ManagedFiles: managed,
		ManagedProxy: setProxy,
		ManagedTTS:   setTTS,
	})
	return n, nil
}

func (c *Core) importFiles(files []companion.File) (int, error) {
	n, _, _, _, err := c.importFilesWithCleanup(files, companionDesktopSettings{}, nil, false, false)
	return n, err
}

func (c *Core) importFilesWithCleanup(files []companion.File, ds companionDesktopSettings, staleManaged []string, clearManagedProxy, clearManagedTTS bool) (int, []string, bool, bool, error) {
	root := filepath.Dir(c.env.profileDir) // the TV's os.UserConfigDir()
	valid := make([]companion.File, 0, len(files))
	for _, f := range files {
		if rel, ok := importPath(f.Path); ok {
			valid = append(valid, companion.File{Path: rel, Data: f.Data})
		}
	}
	if len(valid) == 0 && len(staleManaged) == 0 && !ds.HasSettings && !clearManagedProxy && !clearManagedTTS {
		return 0, nil, false, false, nil
	}

	// Close may flush local state. Do it before mutating any profile file.
	c.profileMu.Lock()
	defer func() {
		if c.plugins != nil {
			_ = c.plugins.Close()
			_ = c.plugins.Reload()
			c.syncPluginModes()
			c.env.settings.updateAllModes(c.allModes())
		}
		c.profileMu.Unlock()
	}()
	c.resetModes()

	for _, rel := range staleManaged {
		clean, ok := importPath(rel)
		if !ok || isAdditiveOrSettingsPath(clean) {
			continue
		}
		_ = os.Remove(filepath.Join(root, filepath.FromSlash(clean)))
	}

	n := 0
	var managed []string
	sawSettings := false
	setProxy := false
	setTTS := false
	for _, f := range valid {
		rel := f.Path
		if rel == "Douyin/settings.json" {
			parsed, err := parseDesktopSettings(f.Data)
			if err != nil {
				return n, managed, setProxy, setTTS, err
			}
			sp, st, err := c.applyDesktopSettings(parsed, clearManagedProxy, clearManagedTTS)
			if err != nil {
				return n, managed, setProxy, setTTS, err
			}
			setProxy = sp
			setTTS = st
			sawSettings = true
			n++
			continue
		}
		if rel == "Douyin/live-follows.json" {
			if err := c.importLiveFollows(filepath.Join(root, filepath.FromSlash(rel)), f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
			continue
		}
		if rel == "Douyin/fanqie/fanqie-shelf.json" {
			if err := c.importFanqieShelf(filepath.Join(root, filepath.FromSlash(rel)), f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
			continue
		}
		if rel == tvboxStatePath {
			if err := importTVBoxState(filepath.Join(root, filepath.FromSlash(rel)), f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
			continue
		}
		if rel == douyinLoginsPath {
			if err := mergeDouyinLogins(root, dy.ParseLogins(f.Data)); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
			continue
		}
		if rel == "Douyin/cookies.json" {
			// The login in use here stays one tap away once another replaces it.
			if err := keepDouyinLogin(root, f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
		}
		dest := filepath.Join(root, filepath.FromSlash(rel))
		if pluginID, ok := companion.PluginSessionIDFromPath(rel); ok {
			if !companion.InspectPluginSession(pluginID, f.Data).LoggedIn {
				continue
			}
			if err := writeFileAtomic(dest, f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
			continue
		}
		if _, ok := companion.PluginSecretsIDFromPath(rel); ok {
			if !companion.HasPluginSecrets(f.Data) {
				continue
			}
			if err := writeFileAtomic(dest, f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
			continue
		}
		if err := writeFileAtomic(dest, f.Data); err != nil {
			return n, managed, setProxy, setTTS, err
		}
		if !isAdditiveOrSettingsPath(rel) {
			managed = append(managed, rel)
		}
		n++
	}
	if !sawSettings && (ds.HasSettings || clearManagedProxy || clearManagedTTS) {
		sp, st, err := c.applyDesktopSettings(ds, clearManagedProxy, clearManagedTTS)
		if err != nil {
			return n, managed, setProxy, setTTS, err
		}
		setProxy = sp
		setTTS = st
	}
	return n, managed, setProxy, setTTS, nil
}

// mergeDouyinLogins merges the accounts another device keeps into this
// one's: its logins are the newer, and accounts only here stay (#787).
func mergeDouyinLogins(root string, incoming []dy.SavedLogin) error {
	file := filepath.Join(root, filepath.FromSlash(douyinLoginsPath))
	var kept []dy.SavedLogin
	if b, err := os.ReadFile(file); err == nil {
		kept = dy.ParseLogins(b)
	}
	merged := dy.MergeLogins(kept, incoming)
	if len(merged) == 0 {
		return nil
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	return writeFileAtomic(file, b)
}

// importTVBoxState writes the synced TVBox state over file, keeping the
// network-drive libraries only this device has (#872). The synced bytes land
// unchanged when there are none.
func importTVBoxState(file string, synced []byte) error {
	var cur, in tvbox.State
	if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, &cur) == nil && len(cur.Libraries) > 0 &&
		json.Unmarshal(synced, &in) == nil {
		if libs := tvbox.MergeLibraries(cur.Libraries, in.Libraries); !slices.Equal(libs, in.Libraries) {
			in.Libraries = libs
			merged, err := json.MarshalIndent(in, "", "  ")
			if err != nil {
				return err
			}
			synced = merged
		}
	}
	return writeFileAtomic(file, synced)
}

// keepDouyinLogin keeps the login cookies.json holds among the accounts
// before next, another login's cookies.json, replaces it.
func keepDouyinLogin(root string, next []byte) error {
	b, err := os.ReadFile(filepath.Join(root, "Douyin", "cookies.json"))
	if err != nil {
		return nil
	}
	var cur, incoming []dy.Cookie
	if json.Unmarshal(b, &cur) != nil || !dy.LoggedIn(cur) {
		return nil
	}
	_ = json.Unmarshal(next, &incoming)
	if dy.SessionOf(cur) == dy.SessionOf(incoming) {
		return nil
	}
	return mergeDouyinLogins(root, []dy.SavedLogin{{Cookies: cur}})
}

// importPath allows only the desktop's own data: a clean relative path in
// its Douyin or TikTok directory.
func importPath(p string) (string, bool) {
	clean := path.Clean(p)
	if clean != p || path.IsAbs(clean) || strings.HasPrefix(clean, "../") || clean == ".." {
		return "", false
	}
	if !strings.HasPrefix(clean, "Douyin/") && !strings.HasPrefix(clean, "TikTok/") {
		return "", false
	}
	return clean, true
}

func nonNullRawJSON(raw json.RawMessage) json.RawMessage {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	return append(json.RawMessage(nil), []byte(trimmed)...)
}

func parseDesktopSettings(raw []byte) (companionDesktopSettings, error) {
	var d struct {
		ProxyURL     string          `json:"proxyUrl"`
		TikTokRegion string          `json:"tiktokRegion"`
		DanmakuBlock []string        `json:"danmakuBlock"`
		TTS          json.RawMessage `json:"tts"`
		FQTTS        json.RawMessage `json:"fqTTS"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return companionDesktopSettings{}, errors.New("电脑设置读不出来")
	}
	return companionDesktopSettings{
		HasSettings:  true,
		ProxyURL:     d.ProxyURL,
		TikTokRegion: d.TikTokRegion,
		DanmakuBlock: d.DanmakuBlock,
		TTS:          nonNullRawJSON(d.TTS),
		FQTTS:        nonNullRawJSON(d.FQTTS),
	}, nil
}

// applyDesktopSettings runs under profileMu. Even if an older manifest marks
// the proxy as managed, sync never replaces or clears a device proxy.
func (c *Core) applyDesktopSettings(ds companionDesktopSettings, clearManagedProxy, clearManagedTTS bool) (bool, bool, error) {
	patch := map[string]any{}
	setProxy := false
	if ds.HasSettings {
		// Keep the manifest flag for the existing empty blocklist behavior.
		setProxy = ds.ProxyURL != ""
		if proxy := strings.TrimSpace(ds.ProxyURL); proxy != "" && strings.TrimSpace(c.env.settings.Get().ProxyURL) == "" {
			patch["proxyUrl"] = proxy
		}
		if ds.TikTokRegion != "" {
			patch["tiktokRegion"] = ds.TikTokRegion
		}
		if len(ds.DanmakuBlock) > 0 {
			patch["danmakuBlock"] = ds.DanmakuBlock
		} else if clearManagedProxy && ds.DanmakuBlock != nil {
			patch["danmakuBlock"] = ds.DanmakuBlock
		}
	}
	if len(patch) > 0 {
		b, _ := json.Marshal(patch)
		if _, err := c.applySettings(b); err != nil {
			return setProxy, false, err
		}
	}
	setTTS, err := c.applyDesktopTTSSettings(ds, clearManagedTTS)
	return setProxy, setTTS, err
}

// applyDesktopTTSSettings persists companion-provided tts/fqTTS sections into
// <profileDir>/settings.json so core readers (e.g. Fanqie TTS) see them on disk
// while keeping any unrelated keys intact.
func (c *Core) applyDesktopTTSSettings(ds companionDesktopSettings, clearManagedTTS bool) (bool, error) {
	ttsRaw := nonNullRawJSON(ds.TTS)
	fqTTSRaw := nonNullRawJSON(ds.FQTTS)
	hasTTS := len(ttsRaw) > 0 || len(fqTTSRaw) > 0
	if !hasTTS && !clearManagedTTS {
		return false, nil
	}
	if c.env == nil || c.env.profileDir == "" {
		return hasTTS, nil
	}
	settingsPath := filepath.Join(c.env.profileDir, "settings.json")
	doc := map[string]json.RawMessage{}
	if existing, err := os.ReadFile(settingsPath); err == nil {
		_ = json.Unmarshal(existing, &doc)
	}
	if len(ttsRaw) > 0 {
		doc["tts"] = ttsRaw
	} else if clearManagedTTS {
		delete(doc, "tts")
	}
	if len(fqTTSRaw) > 0 {
		doc["fqTTS"] = fqTTSRaw
	} else if clearManagedTTS {
		delete(doc, "fqTTS")
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return hasTTS, err
	}
	if err := writeFileAtomic(settingsPath, raw); err != nil {
		return hasTTS, err
	}
	return hasTTS, nil
}

// importFanqieShelf merges desktop Fanqie shelf and reading progress into the
// TV's fanqie-shelf.json without discarding newer TV-local reading progress.
func (c *Core) importFanqieShelf(shelfPath string, raw []byte) error {
	st, err := fq.NewStore(filepath.Dir(shelfPath), nil)
	if err != nil {
		return err
	}
	_, _, err = st.ImportJSON(raw)
	return err
}

// importLiveFollows merges desktop live subscriptions additively into the TV's
// live-follows.json so TV-local follows, remarks and custom groups are kept.
func (c *Core) importLiveFollows(followsPath string, raw []byte) error {
	if l := c.lazyModeOf(ModeLive); l != nil {
		if a := l.loaded(); a != nil {
			if lm, ok := a.(*liveMode); ok && lm.hub != nil && lm.hub.Follows() != nil {
				_, err := lm.hub.Follows().ImportBackup(raw)
				return err
			}
		}
	}
	st, err := live.NewFollowStore(followsPath)
	if err != nil {
		return err
	}
	if _, err := st.ImportBackup(raw); err != nil {
		return err
	}
	if _, statErr := os.Stat(followsPath); errors.Is(statErr, os.ErrNotExist) {
		return st.Save()
	}
	return nil
}
