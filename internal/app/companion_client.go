package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/companion"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/fq/tts"
	"douyin/internal/hub"
	"douyin/internal/tiktok"
	"douyin/internal/tvbox"
)

const (
	companionClientStoreName     = "companion-client.json"
	companionClientDeviceIDName  = "companion-client-id"
	companionClientSnapshotsDir  = "companion-client-snapshots"
	companionClientHistoryDelay  = 10 * time.Second
	companionClientDiscoverWait  = 1800 * time.Millisecond
	companionClientProbeWait     = 1500 * time.Millisecond
	companionClientSyncTimeout   = 45 * time.Second
	companionClientHistTimeout   = 20 * time.Second
	companionClientPairTimeout   = 15 * time.Second
	companionClientSwitchTimeout = 15 * time.Second
)

type companionClientState struct {
	client  *companion.Client
	ctx     context.Context
	cancel  context.CancelFunc
	syncMu  sync.Mutex
	syncSeq uint64

	histMu    sync.Mutex
	histTimer *time.Timer

	// UI and status state (read/written on the UI thread or via a.post).
	online       bool
	syncing      bool
	caps         []string
	lastSyncAt   time.Time
	lastSyncMsg  string
	lastErr      string
	snapshotPeer string

	// LAN auto-discovery state.
	discovering bool
	discoverGen int
	discovered  []companion.Peer
	discoverErr string

	// Manual pairing form state.
	addrDraft string
	codeDraft string
	addrBox   ui.Handle
	codeBox   ui.Handle
	pairing   bool
	focusCode bool

	// Test hooks (nil in production).
	discoverFn func(context.Context, time.Duration) ([]companion.Peer, error)
	probeFn    func(context.Context, string, time.Duration) (companion.Peer, error)
	deviceID   string
	deviceName string
}

type companionClientSyncResult struct {
	Files   int
	History int
}

func (r companionClientSyncResult) summary() string {
	return fmt.Sprintf("已同步 %d 项配置与登录、%d 条观看记录", r.Files, r.History)
}

type companionClientActivateResult struct {
	Peer            companion.Peer
	Online          bool
	AppliedSnapshot bool
	LastSyncAt      time.Time
}

type pcCompanionRemoteTTS struct {
	Provider string `json:"provider,omitempty"`
	APIURL   string `json:"apiUrl,omitempty"`
	APIKey   string `json:"apiKey,omitempty"`
	Model    string `json:"model,omitempty"`
	Voice    string `json:"voice,omitempty"`
}

type pcCompanionSettings struct {
	HasSettings  bool                  `json:"hasSettings,omitempty"`
	ProxyURL     string                `json:"proxyUrl"`
	TikTokRegion string                `json:"tiktokRegion,omitempty"`
	DanmakuBlock []string              `json:"danmakuBlock,omitempty"`
	HasDanmaku   bool                  `json:"hasDanmaku,omitempty"`
	TTS          *pcCompanionRemoteTTS `json:"tts,omitempty"`
	FQTTS        *fqTTSSettingsJSON    `json:"fqTTS,omitempty"`
}

type pcCompanionSnapshot struct {
	PeerID       string              `json:"peerId"`
	PeerName     string              `json:"peerName"`
	SyncedAt     time.Time           `json:"syncedAt"`
	Capabilities []string            `json:"capabilities,omitempty"`
	Files        []companion.File    `json:"files,omitempty"`
	Settings     pcCompanionSettings `json:"settings"`
}

type pcAppliedCompanionManifest struct {
	PeerID       string   `json:"peerId,omitempty"`
	ManagedFiles []string `json:"managedFiles,omitempty"`
	ManagedProxy bool     `json:"managedProxy,omitempty"`
	ManagedTTS   bool     `json:"managedTTS,omitempty"`
}

func (a *app) companionProfileDir() string {
	if a.settingsFile != "" {
		return filepath.Dir(a.settingsFile)
	}
	dir, err := appUserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Douyin")
}

func (a *app) companionClientStorePath() string {
	dir := a.companionProfileDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, companionClientStoreName)
}

func (a *app) companionClientSnapshotDir() string {
	dir := a.companionProfileDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, companionClientSnapshotsDir)
}

func (a *app) companionClientDeviceIdentity() (string, string) {
	id := strings.TrimSpace(a.comp.cli.deviceID)
	if id == "" {
		dir := a.companionProfileDir()
		idPath := ""
		if dir != "" {
			idPath = filepath.Join(dir, companionClientDeviceIDName)
			if raw, err := os.ReadFile(idPath); err == nil {
				id = strings.TrimSpace(string(raw))
			}
		}
		if id == "" {
			var b [6]byte
			_, _ = rand.Read(b[:])
			id = "pc-" + hex.EncodeToString(b[:])
			if idPath != "" {
				_ = writeCompanionFileAtomic(idPath, []byte(id+"\n"))
			}
		}
		a.comp.cli.deviceID = id
	}
	name := strings.TrimSpace(a.comp.cli.deviceName)
	if name == "" {
		if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
			name = strings.TrimSpace(host)
		} else {
			name = "MyDouyin PC"
		}
		a.comp.cli.deviceName = name
	}
	return id, name
}

func (a *app) ensureCompanionClient() *companion.Client {
	if a.comp.cli.client != nil {
		return a.comp.cli.client
	}
	id, name := a.companionClientDeviceIdentity()
	client := companion.NewClient(a.companionClientStorePath(), id, name)
	a.comp.cli.client = client
	a.comp.cli.online = client.Online()
	if peer, paired := client.Paired(); paired {
		if snap, ok := a.loadPCCompanionSnapshot(peer.ID); ok {
			a.comp.cli.lastSyncAt = snap.SyncedAt
			a.comp.cli.caps = append([]string(nil), snap.Capabilities...)
		}
	}
	return client
}

func (a *app) startCompanionClient() {
	client := a.ensureCompanionClient()
	if a.comp.cli.ctx != nil && a.comp.cli.ctx.Err() == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.comp.cli.ctx = ctx
	a.comp.cli.cancel = cancel
	a.comp.cli.lastErr = ""
	a.comp.cli.online = client.Online()
	go client.Run(ctx, a.onCompanionClientEvent, func(online bool) {
		a.onCompanionClientStatus(client, ctx, online)
	})
}

func (a *app) stopCompanionClient() {
	if a.comp.cli.cancel != nil {
		a.comp.cli.cancel()
		a.comp.cli.cancel = nil
	}
	a.comp.cli.ctx = nil
	a.comp.cli.histMu.Lock()
	if a.comp.cli.histTimer != nil {
		a.comp.cli.histTimer.Stop()
		a.comp.cli.histTimer = nil
	}
	a.comp.cli.histMu.Unlock()
	a.comp.cli.client = nil
	a.comp.cli.online = false
	a.comp.cli.syncing = false
	a.comp.cli.discovering = false
	a.comp.cli.pairing = false
	a.comp.cli.caps = nil
}

func (a *app) companionClientEngineURL() string {
	if a.comp.effectiveMode() != companionModeClient || a.comp.cli.client == nil {
		return ""
	}
	return a.comp.cli.client.EngineURL()
}

func (a *app) onCompanionClientEvent(ev companion.Event) {
	if ev.Type == companion.EvHistory {
		a.post(a.companionClientHistoryChanged)
	}
}

func (a *app) onCompanionClientStatus(client *companion.Client, runCtx context.Context, online bool) {
	a.post(func() {
		if a.comp.cli.client != client {
			return
		}
		a.comp.cli.online = online
		if online {
			a.comp.cli.snapshotPeer = ""
		}
		a.tvSyncCompanionEngine()
	})
	if !online {
		return
	}
	peer, paired := client.Paired()
	if !paired {
		return
	}
	targetID := peer.ID
	go func() {
		ctx, cancel := context.WithTimeout(runCtx, companionClientSwitchTimeout)
		defer cancel()
		var caps []string
		if p, err := client.Ping(ctx); err == nil {
			caps = append([]string(nil), p.Capabilities...)
		}
		var merged []hub.Item
		if a.hub != nil {
			if items, err := client.SyncHistory(ctx, a.hub.Recent(0)); err == nil {
				merged = items
			}
		}
		a.post(func() {
			if a.comp.cli.client != client {
				return
			}
			cur, ok := client.Paired()
			if !ok || cur.ID != targetID {
				return
			}
			if len(caps) > 0 {
				a.comp.cli.caps = caps
				a.updatePCCompanionSnapshotCaps(targetID, caps)
			}
			if len(merged) > 0 {
				a.mergeCompanionHubHistory(merged)
			}
			a.tvSyncCompanionEngine()
		})
	}()
}

// companionClientHistoryChanged debounces bidirectional watch history sync
// 10s after the last playback item is recorded.
func (a *app) companionClientHistoryChanged() {
	if a.comp.effectiveMode() != companionModeClient {
		return
	}
	client := a.comp.cli.client
	if client == nil || !client.Online() || a.hub == nil {
		return
	}
	a.comp.cli.histMu.Lock()
	defer a.comp.cli.histMu.Unlock()
	if a.comp.cli.histTimer != nil {
		a.comp.cli.histTimer.Stop()
	}
	a.comp.cli.histTimer = time.AfterFunc(companionClientHistoryDelay, func() {
		ctx, cancel := context.WithTimeout(context.Background(), companionClientHistTimeout)
		defer cancel()
		merged, err := client.SyncHistory(ctx, a.hub.Recent(0))
		if err != nil {
			return
		}
		a.post(func() {
			if a.comp.cli.client != client {
				return
			}
			a.mergeCompanionHubHistory(merged)
		})
	})
}

func (a *app) mergeCompanionHubHistory(merged []hub.Item) int {
	if a.hub == nil {
		return 0
	}
	items := slices.DeleteFunc(append([]hub.Item(nil), merged...), func(it hub.Item) bool {
		return it.WatchedAt.IsZero()
	})
	if len(items) > 0 {
		a.hub.RecordBatch(items)
		a.hubRev++
		a.hgTakeSyncedHistory()
	}
	return len(merged)
}

// parsePCCompanionAddr parses a companion host with an optional ":port".
// A resulting port of 0 means the caller should probe UDP or fall back to
// companion.DefaultPort (43220).
func parsePCCompanionAddr(raw string) (string, int, error) {
	s := strings.NewReplacer("：", ":", "。", ".").Replace(strings.TrimSpace(raw))
	for _, prefix := range []string{"http://", "https://"} {
		if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
			s = s[len(prefix):]
			break
		}
	}
	s = strings.TrimRight(s, "/")
	if s == "" {
		return "", 0, errors.New("请填写伴侣地址（IP 或 IP:端口）")
	}
	host, port := s, 0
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
			return "", 0, errors.New("伴侣地址格式不对，请填写 IP 或 IP:端口")
		}
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, " \t\r\n/?#") {
		return "", 0, errors.New("伴侣地址格式不对，请填写 IP 或 IP:端口")
	}
	return host, port, nil
}

func (a *app) companionClientResolveAddr(ctx context.Context, rawAddr string) (string, int, error) {
	host, port, err := parsePCCompanionAddr(rawAddr)
	if err != nil {
		return "", 0, err
	}
	if port > 0 {
		return host, port, nil
	}
	probe := a.comp.cli.probeFn
	if probe == nil {
		probe = companion.ProbeHost
	}
	if probed, err := probe(ctx, host, companionClientProbeWait); err == nil && probed.Port > 0 {
		return host, probed.Port, nil
	}
	return host, companion.DefaultPort, nil
}

// companionClientPair pairs with an external companion at rawAddr using the
// 6-digit pairing code and immediately syncs its bundle and watch history.
func (a *app) companionClientPair(ctx context.Context, rawAddr, code string) (companion.Peer, companionClientSyncResult, error) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return companion.Peer{}, companionClientSyncResult{}, errors.New("请输入 6 位配对码")
	}
	host, port, err := a.companionClientResolveAddr(ctx, rawAddr)
	if err != nil {
		return companion.Peer{}, companionClientSyncResult{}, err
	}
	client := a.ensureCompanionClient()
	peer, err := client.Pair(ctx, host, port, code)
	if err != nil {
		return companion.Peer{}, companionClientSyncResult{}, err
	}
	a.comp.cli.lastErr = ""
	a.comp.cli.snapshotPeer = ""
	a.tvSyncCompanionEngine()
	res, err := a.companionClientSyncOnce(ctx)
	return peer, res, err
}

func (a *app) companionClientStartPair() {
	if a.comp.cli.pairing {
		return
	}
	rawAddr := strings.TrimSpace(a.comp.cli.addrDraft)
	code := strings.TrimSpace(a.comp.cli.codeDraft)
	if rawAddr == "" {
		a.comp.cli.lastErr = "请填写伴侣地址（IP 或 IP:端口）"
		a.toast = a.comp.cli.lastErr
		return
	}
	if len(code) != 6 {
		a.comp.cli.lastErr = "请输入 6 位配对码"
		a.toast = a.comp.cli.lastErr
		return
	}
	client := a.ensureCompanionClient()
	a.comp.cli.pairing = true
	a.comp.cli.lastErr = ""
	a.comp.cli.syncSeq++
	seq := a.comp.cli.syncSeq
	probe := a.comp.cli.probeFn
	if probe == nil {
		probe = companion.ProbeHost
	}
	var localHist []hub.Item
	if a.hub != nil {
		localHist = a.hub.Recent(0)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), companionClientSyncTimeout)
		defer cancel()
		host, port, err := parsePCCompanionAddr(rawAddr)
		if err == nil && port == 0 {
			if probed, perr := probe(ctx, host, companionClientProbeWait); perr == nil && probed.Port > 0 {
				port = probed.Port
			} else {
				port = companion.DefaultPort
			}
		}
		if err != nil {
			a.post(func() {
				a.comp.cli.pairing = false
				a.comp.cli.lastErr = err.Error()
				a.toast = err.Error()
			})
			return
		}
		pairCtx, pairCancel := context.WithTimeout(ctx, companionClientPairTimeout)
		peer, err := client.Pair(pairCtx, host, port, code)
		pairCancel()
		if err != nil {
			a.post(func() {
				a.comp.cli.pairing = false
				a.comp.cli.lastErr = err.Error()
				a.toast = err.Error()
			})
			return
		}
		fetched, syncErr := fetchCompanionBundle(ctx, client, peer, localHist)
		a.post(func() {
			a.comp.cli.pairing = false
			if a.comp.cli.client != client || a.comp.cli.syncSeq != seq {
				return
			}
			a.comp.cli.codeDraft = ""
			a.tvSyncCompanionEngine()
			if syncErr != nil {
				a.comp.cli.lastErr = "配对成功，但同步失败：" + syncErr.Error()
				a.toast = a.comp.cli.lastErr
				return
			}
			res, applyErr := a.applyFetchedCompanionBundle(fetched)
			if applyErr != nil {
				a.comp.cli.lastErr = "应用伴侣配置失败：" + applyErr.Error()
				a.toast = a.comp.cli.lastErr
				return
			}
			a.comp.cli.lastErr = ""
			a.comp.cli.lastSyncMsg = res.summary()
			a.toast = "已连接「" + peer.Name + "」，" + res.summary()
		})
	}()
}

type fetchedCompanionBundle struct {
	peer    companion.Peer
	exp     companion.Export
	caps    []string
	history []hub.Item
}

func fetchCompanionBundle(ctx context.Context, client *companion.Client, peer companion.Peer, localHist []hub.Item) (fetchedCompanionBundle, error) {
	exp, err := client.Export(ctx, companion.PartConfig, companion.PartSessions)
	if err != nil {
		return fetchedCompanionBundle{}, err
	}
	if cur, ok := client.Paired(); !ok || cur.ID != peer.ID {
		return fetchedCompanionBundle{}, companion.ErrNotPaired
	}
	var caps []string
	if p, perr := client.Ping(ctx); perr == nil {
		caps = append([]string(nil), p.Capabilities...)
	}
	var merged []hub.Item
	if items, herr := client.SyncHistory(ctx, localHist); herr == nil {
		merged = items
	}
	return fetchedCompanionBundle{
		peer:    peer,
		exp:     exp,
		caps:    caps,
		history: merged,
	}, nil
}

// companionClientSyncOnce fetches and applies the active external companion's
// bundle and watch history synchronously.
func (a *app) companionClientSyncOnce(ctx context.Context) (companionClientSyncResult, error) {
	a.comp.cli.syncMu.Lock()
	defer a.comp.cli.syncMu.Unlock()
	client := a.ensureCompanionClient()
	peer, paired := client.Paired()
	if !paired {
		return companionClientSyncResult{}, companion.ErrNotPaired
	}
	var localHist []hub.Item
	if a.hub != nil {
		localHist = a.hub.Recent(0)
	}
	fetched, err := fetchCompanionBundle(ctx, client, peer, localHist)
	if err != nil {
		a.comp.cli.lastErr = err.Error()
		return companionClientSyncResult{}, err
	}
	res, err := a.applyFetchedCompanionBundle(fetched)
	if err != nil {
		a.comp.cli.lastErr = err.Error()
		return companionClientSyncResult{}, err
	}
	a.comp.cli.lastErr = ""
	a.comp.cli.lastSyncMsg = res.summary()
	return res, nil
}

func (a *app) companionClientSyncNow() {
	if a.comp.cli.syncing {
		return
	}
	client := a.ensureCompanionClient()
	peer, paired := client.Paired()
	if !paired {
		a.toast = "还没有配对外部伴侣"
		return
	}
	a.comp.cli.syncing = true
	a.comp.cli.lastErr = ""
	a.comp.cli.syncSeq++
	seq := a.comp.cli.syncSeq
	var localHist []hub.Item
	if a.hub != nil {
		localHist = a.hub.Recent(0)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), companionClientSyncTimeout)
		defer cancel()
		fetched, err := fetchCompanionBundle(ctx, client, peer, localHist)
		a.post(func() {
			a.comp.cli.syncing = false
			if a.comp.cli.client != client || a.comp.cli.syncSeq != seq {
				return
			}
			if err != nil {
				a.comp.cli.lastErr = "同步失败：" + err.Error()
				a.toast = a.comp.cli.lastErr
				return
			}
			res, applyErr := a.applyFetchedCompanionBundle(fetched)
			if applyErr != nil {
				a.comp.cli.lastErr = "应用伴侣配置失败：" + applyErr.Error()
				a.toast = a.comp.cli.lastErr
				return
			}
			a.comp.cli.lastErr = ""
			a.comp.cli.lastSyncMsg = res.summary()
			a.toast = res.summary()
		})
	}()
}

func (a *app) applyFetchedCompanionBundle(fetched fetchedCompanionBundle) (companionClientSyncResult, error) {
	validFiles, ds, err := extractPCCompanionSnapshotData(fetched.exp.Files)
	if err != nil {
		return companionClientSyncResult{}, err
	}
	n, err := a.applyPCCompanionFiles(fetched.peer.ID, validFiles, ds)
	if err != nil {
		return companionClientSyncResult{}, err
	}
	caps := fetched.caps
	if len(caps) == 0 {
		if prev, ok := a.loadPCCompanionSnapshot(fetched.peer.ID); ok && len(prev.Capabilities) > 0 {
			caps = prev.Capabilities
		}
	}
	now := time.Now().UTC()
	_ = a.savePCCompanionSnapshot(pcCompanionSnapshot{
		PeerID:       fetched.peer.ID,
		PeerName:     fetched.peer.Name,
		SyncedAt:     now,
		Capabilities: caps,
		Files:        validFiles,
		Settings:     ds,
	})
	a.comp.cli.caps = append([]string(nil), caps...)
	a.comp.cli.lastSyncAt = now
	a.comp.cli.snapshotPeer = ""
	h := a.mergeCompanionHubHistory(fetched.history)
	a.tvSyncCompanionEngine()
	return companionClientSyncResult{Files: n, History: h}, nil
}

// companionClientActivate switches to a saved companion by peerID, applying its
// cached offline snapshot immediately and then trying a silent live refresh.
func (a *app) companionClientActivate(peerID string) (companionClientActivateResult, error) {
	client := a.ensureCompanionClient()
	peer, err := client.Activate(peerID)
	if err != nil {
		return companionClientActivateResult{}, err
	}
	a.comp.cli.syncSeq++
	seq := a.comp.cli.syncSeq
	res := companionClientActivateResult{
		Peer:   peer,
		Online: client.Online(),
	}
	var seedCaps []string
	if snap, ok := a.loadPCCompanionSnapshot(peer.ID); ok {
		if err := a.applyPCCompanionSnapshot(snap); err != nil {
			return companionClientActivateResult{}, err
		}
		res.AppliedSnapshot = true
		res.LastSyncAt = snap.SyncedAt
		a.comp.cli.lastSyncAt = snap.SyncedAt
		a.comp.cli.snapshotPeer = peer.ID
		seedCaps = append([]string(nil), snap.Capabilities...)
	} else {
		a.comp.cli.lastSyncAt = time.Time{}
		a.comp.cli.snapshotPeer = ""
	}
	a.comp.cli.caps = seedCaps
	a.comp.cli.online = client.Online()
	a.comp.cli.lastErr = ""
	a.tvSyncCompanionEngine()

	// Silent background live refresh: if the target companion is offline,
	// keep the cached snapshot active without raising an error toast.
	runCtx := a.comp.cli.ctx
	if runCtx == nil {
		runCtx = context.Background()
	}
	var localHist []hub.Item
	if a.hub != nil {
		localHist = a.hub.Recent(0)
	}
	go func() {
		ctx, cancel := context.WithTimeout(runCtx, companionClientSwitchTimeout)
		defer cancel()
		if _, err := client.Ping(ctx); err != nil {
			return
		}
		if cur, ok := client.Paired(); !ok || cur.ID != peer.ID {
			return
		}
		fetched, err := fetchCompanionBundle(ctx, client, peer, localHist)
		if err != nil {
			return
		}
		a.post(func() {
			if a.comp.cli.client != client || a.comp.cli.syncSeq != seq {
				return
			}
			if cur, ok := client.Paired(); !ok || cur.ID != peer.ID {
				return
			}
			if sres, applyErr := a.applyFetchedCompanionBundle(fetched); applyErr == nil {
				a.comp.cli.online = true
				a.comp.cli.lastSyncMsg = sres.summary()
			}
		})
	}()
	return res, nil
}

func (a *app) companionClientDisconnect() error {
	client := a.ensureCompanionClient()
	if err := client.Disconnect(); err != nil {
		return err
	}
	a.comp.cli.syncSeq++
	a.comp.cli.online = false
	a.comp.cli.caps = nil
	a.comp.cli.lastSyncAt = time.Time{}
	a.comp.cli.lastSyncMsg = ""
	a.comp.cli.lastErr = ""
	a.comp.cli.snapshotPeer = ""
	a.tvSyncCompanionEngine()
	return nil
}

func (a *app) companionClientRemoveSaved(peerID string) error {
	client := a.ensureCompanionClient()
	wasActive, err := client.RemoveSaved(peerID)
	if err != nil {
		return err
	}
	_ = a.removePCCompanionSnapshot(peerID)
	if wasActive {
		a.comp.cli.syncSeq++
		a.comp.cli.online = false
		a.comp.cli.caps = nil
		a.comp.cli.lastSyncAt = time.Time{}
		a.comp.cli.lastSyncMsg = ""
		a.comp.cli.snapshotPeer = ""
		a.tvSyncCompanionEngine()
	}
	return nil
}

func (a *app) companionSelfPeerID() string {
	dir := a.companionProfileDir()
	if dir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dir, "companion.json"))
	if err != nil {
		return ""
	}
	var st struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &st) == nil {
		return strings.TrimSpace(st.ID)
	}
	return ""
}

func (a *app) companionClientStartDiscover() {
	if a.comp.cli.discovering {
		return
	}
	client := a.ensureCompanionClient()
	a.comp.cli.discovering = true
	a.comp.cli.discoverErr = ""
	a.comp.cli.discoverGen++
	gen := a.comp.cli.discoverGen
	discoverFn := a.comp.cli.discoverFn
	if discoverFn == nil {
		discoverFn = companion.Discover
	}
	selfID := a.companionSelfPeerID()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), companionClientDiscoverWait+500*time.Millisecond)
		defer cancel()
		peers, err := discoverFn(ctx, companionClientDiscoverWait)
		filtered := make([]companion.Peer, 0, len(peers))
		for _, p := range peers {
			if p.ID == "" || (selfID != "" && p.ID == selfID) {
				continue
			}
			client.Rehost(p)
			filtered = append(filtered, p)
		}
		savedMap := map[string]bool{}
		for _, sp := range client.Saved() {
			savedMap[sp.Peer.ID] = true
		}
		sort.Slice(filtered, func(i, j int) bool {
			si, sj := savedMap[filtered[i].ID], savedMap[filtered[j].ID]
			if si != sj {
				return si
			}
			if filtered[i].Name != filtered[j].Name {
				return filtered[i].Name < filtered[j].Name
			}
			return filtered[i].Host < filtered[j].Host
		})
		a.post(func() {
			if a.comp.cli.discoverGen != gen {
				return
			}
			a.comp.cli.discovering = false
			if err != nil {
				a.comp.cli.discoverErr = err.Error()
				return
			}
			a.comp.cli.discovered = filtered
			a.comp.cli.discoverErr = ""
		})
	}()
}

// --- Snapshot & Manifest Persistence ---

func pcSafeSnapshotName(peerID string) string {
	if pcIsCleanSnapshotID(peerID) {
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

func pcIsCleanSnapshotID(id string) bool {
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

func (a *app) pcCompanionSnapshotPath(peerID string) string {
	dir := a.companionClientSnapshotDir()
	if dir == "" || peerID == "" {
		return ""
	}
	return filepath.Join(dir, pcSafeSnapshotName(peerID)+".json")
}

func (a *app) pcAppliedManifestPath() string {
	dir := a.companionClientSnapshotDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "_applied.json")
}

func (a *app) loadPCAppliedManifest() pcAppliedCompanionManifest {
	p := a.pcAppliedManifestPath()
	if p == "" {
		return pcAppliedCompanionManifest{}
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return pcAppliedCompanionManifest{}
	}
	var m pcAppliedCompanionManifest
	if json.Unmarshal(raw, &m) != nil {
		return pcAppliedCompanionManifest{}
	}
	return m
}

func (a *app) savePCAppliedManifest(m pcAppliedCompanionManifest) error {
	p := a.pcAppliedManifestPath()
	if p == "" {
		return nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeCompanionFileAtomic(p, raw)
}

func (a *app) loadPCCompanionSnapshot(peerID string) (pcCompanionSnapshot, bool) {
	p := a.pcCompanionSnapshotPath(peerID)
	if p == "" {
		return pcCompanionSnapshot{}, false
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return pcCompanionSnapshot{}, false
	}
	var snap pcCompanionSnapshot
	if json.Unmarshal(raw, &snap) != nil || snap.PeerID == "" {
		return pcCompanionSnapshot{}, false
	}
	return snap, true
}

func (a *app) savePCCompanionSnapshot(snap pcCompanionSnapshot) error {
	p := a.pcCompanionSnapshotPath(snap.PeerID)
	if p == "" {
		return nil
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return writeCompanionFileAtomic(p, raw)
}

func (a *app) removePCCompanionSnapshot(peerID string) error {
	p := a.pcCompanionSnapshotPath(peerID)
	if p == "" {
		return nil
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (a *app) updatePCCompanionSnapshotCaps(peerID string, caps []string) {
	if peerID == "" || len(caps) == 0 {
		return
	}
	snap, ok := a.loadPCCompanionSnapshot(peerID)
	if !ok || slices.Equal(snap.Capabilities, caps) {
		return
	}
	snap.Capabilities = append([]string(nil), caps...)
	_ = a.savePCCompanionSnapshot(snap)
}

// --- PC-Safe Bundle Import & Live Mode Reload ---

func pcCompanionImportPath(p string) (string, bool) {
	clean := path.Clean(p)
	if clean != p || path.IsAbs(clean) || strings.HasPrefix(clean, "../") || clean == ".." {
		return "", false
	}
	if !strings.HasPrefix(clean, "Douyin/") && !strings.HasPrefix(clean, "TikTok/") {
		return "", false
	}
	switch clean {
	case "Douyin/companion.json",
		"Douyin/" + companionClientStoreName,
		"Douyin/" + companionClientDeviceIDName,
		"Douyin/webdav.json",
		"Douyin/hub.json":
		return "", false
	}
	if strings.HasPrefix(clean, "Douyin/"+companionClientSnapshotsDir+"/") || clean == "Douyin/"+companionClientSnapshotsDir {
		return "", false
	}
	return clean, true
}

func isPCAdditiveOrSettingsPath(rel string) bool {
	switch rel {
	case "Douyin/settings.json",
		"Douyin/live-follows.json",
		"Douyin/fanqie/fanqie-shelf.json",
		"Douyin/fanqie/fanqie-sources.json",
		"Douyin/ximalaya-subs.json",
		companionTVBoxStatePath:
		return true
	}
	return companion.IsPluginAuthOrStatePath(rel)
}

func parsePCRemoteSettings(raw []byte) (pcCompanionSettings, error) {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return pcCompanionSettings{}, errors.New("伴侣设置读不出来")
	}
	var d struct {
		ProxyURL     string                `json:"proxyUrl"`
		TikTokRegion string                `json:"tiktokRegion"`
		DanmakuBlock []string              `json:"danmakuBlock"`
		TTS          *pcCompanionRemoteTTS `json:"tts"`
		FQTTS        *fqTTSSettingsJSON    `json:"fqTTS"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return pcCompanionSettings{}, errors.New("伴侣设置读不出来")
	}
	_, hasDanmaku := rawMap["danmakuBlock"]
	var ttsCfg *pcCompanionRemoteTTS
	if d.TTS != nil && (strings.TrimSpace(d.TTS.APIURL) != "" || strings.TrimSpace(d.TTS.APIKey) != "" ||
		strings.TrimSpace(d.TTS.Model) != "" || strings.TrimSpace(d.TTS.Voice) != "" || strings.TrimSpace(d.TTS.Provider) != "") {
		copyTTS := *d.TTS
		ttsCfg = &copyTTS
	}
	var fqTTSCfg *fqTTSSettingsJSON
	if d.FQTTS != nil {
		copyFQ := *d.FQTTS
		fqTTSCfg = &copyFQ
	}
	return pcCompanionSettings{
		HasSettings:  true,
		ProxyURL:     strings.TrimSpace(d.ProxyURL),
		TikTokRegion: strings.TrimSpace(d.TikTokRegion),
		DanmakuBlock: d.DanmakuBlock,
		HasDanmaku:   hasDanmaku,
		TTS:          ttsCfg,
		FQTTS:        fqTTSCfg,
	}, nil
}

func extractPCCompanionSnapshotData(files []companion.File) ([]companion.File, pcCompanionSettings, error) {
	valid := make([]companion.File, 0, len(files))
	var ds pcCompanionSettings
	for _, f := range files {
		rel, ok := pcCompanionImportPath(f.Path)
		if !ok {
			continue
		}
		if rel == "Douyin/settings.json" {
			parsed, err := parsePCRemoteSettings(f.Data)
			if err != nil {
				return nil, pcCompanionSettings{}, err
			}
			ds = parsed
		}
		valid = append(valid, companion.File{Path: rel, Data: append([]byte(nil), f.Data...)})
	}
	return valid, ds, nil
}

func (a *app) applyPCCompanionSnapshot(snap pcCompanionSnapshot) error {
	_, err := a.applyPCCompanionFiles(snap.PeerID, snap.Files, snap.Settings)
	return err
}

func (a *app) applyPCCompanionFiles(peerID string, files []companion.File, ds pcCompanionSettings) (int, error) {
	prev := a.loadPCAppliedManifest()
	incoming := make(map[string]bool, len(files))
	for _, f := range files {
		if rel, ok := pcCompanionImportPath(f.Path); ok && !isPCAdditiveOrSettingsPath(rel) {
			incoming[rel] = true
		}
	}
	var stale []string
	for _, oldRel := range prev.ManagedFiles {
		if rel, ok := pcCompanionImportPath(oldRel); ok && !isPCAdditiveOrSettingsPath(rel) && !incoming[rel] {
			stale = append(stale, rel)
		}
	}
	n, managed, setProxy, setTTS, err := a.importPCCompanionFilesWithCleanup(files, ds, stale, prev.ManagedProxy, prev.ManagedTTS)
	if err != nil {
		return n, err
	}
	_ = a.savePCAppliedManifest(pcAppliedCompanionManifest{
		PeerID:       peerID,
		ManagedFiles: managed,
		ManagedProxy: setProxy,
		ManagedTTS:   setTTS,
	})
	return n, nil
}

type pcTouchedModes struct {
	bili    bool
	yt      bool
	rr      bool
	hg      bool
	xm      bool
	live    bool
	tv      bool
	plugins bool
}

func classifyPCTouchedPath(rel string, tm *pcTouchedModes) {
	switch {
	case strings.HasPrefix(rel, "Douyin/bilibili"), rel == "Douyin/bilibili-session.json", rel == "Douyin/bilibili-device.json":
		tm.bili = true
	case strings.HasPrefix(rel, "Douyin/youtube"), rel == "Douyin/youtube-session.json":
		tm.yt = true
	case strings.HasPrefix(rel, "Douyin/renren"), rel == "Douyin/renren-session.json":
		tm.rr = true
	case strings.HasPrefix(rel, "Douyin/hongguo"), rel == "Douyin/hongguo-session.json", rel == "Douyin/hongguo-device.json":
		tm.hg = true
	case strings.HasPrefix(rel, "Douyin/ximalaya"), rel == "Douyin/ximalaya-session.json":
		tm.xm = true
	case rel == "Douyin/huya-cookies.json", rel == "Douyin/douyu-cookies.json":
		tm.live = true
	case strings.HasPrefix(rel, "Douyin/tvbox/"):
		tm.tv = true
	case strings.HasPrefix(rel, "Douyin/plugins/"):
		tm.plugins = true
	case companion.IsPluginAuthOrStatePath(rel):
		tm.plugins = true
	}
}

func (a *app) importPCCompanionFilesWithCleanup(files []companion.File, ds pcCompanionSettings, staleManaged []string, clearManagedProxy, clearManagedTTS bool) (int, []string, bool, bool, error) {
	profileDir := a.companionProfileDir()
	if profileDir == "" {
		return 0, nil, false, false, errors.New("找不到设置文件夹")
	}
	valid := make([]companion.File, 0, len(files))
	var touched pcTouchedModes
	for _, f := range files {
		if rel, ok := pcCompanionImportPath(f.Path); ok {
			valid = append(valid, companion.File{Path: rel, Data: f.Data})
			classifyPCTouchedPath(rel, &touched)
		}
	}
	for _, rel := range staleManaged {
		if clean, ok := pcCompanionImportPath(rel); ok {
			classifyPCTouchedPath(clean, &touched)
		}
	}
	if len(valid) == 0 && len(staleManaged) == 0 && !ds.HasSettings && !clearManagedProxy && !clearManagedTTS {
		return 0, nil, false, false, nil
	}

	// Close affected initialized modes BEFORE mutating files on disk so their
	// Flush/Close routines cannot overwrite newly synced files.
	tvWasOpen := a.tv != nil
	if touched.bili && a.bili != nil {
		a.biliClose()
	}
	if touched.yt && a.yt != nil {
		a.ytClose()
	}
	if touched.rr && a.rr != nil {
		a.rrClose()
	}
	if touched.hg && a.hg != nil {
		a.hgClose()
	}
	if touched.xm && a.xm != nil {
		a.xmClose()
	}
	if touched.live && a.ml != nil {
		a.liveClose()
	}
	if touched.tv && a.tv != nil {
		a.tvClose()
	}
	if touched.plugins && a.plugins != nil {
		for id, p := range a.plugins {
			a.pluginSuspend(id)
			if p != nil && p.hist != nil {
				_ = p.hist.Flush()
			}
		}
		a.plugins = nil
	}

	// Clean stale managed files removed when switching companions.
	for _, rel := range staleManaged {
		clean, ok := pcCompanionImportPath(rel)
		if !ok || isPCAdditiveOrSettingsPath(clean) {
			continue
		}
		switch clean {
		case companionTikTokCookiesPath:
			a.clearPCTikTokCookies()
		case companionFanqieSessionPath:
			a.clearPCFanqieSession()
		case "Douyin/cookies.json":
			_ = os.Remove(filepath.Join(profileDir, "cookies.json"))
			if a.c != nil {
				a.c.Logout()
				a.signedIn = a.c.SignedIn()
			}
		default:
			if rest, ok := strings.CutPrefix(clean, "Douyin/"); ok {
				_ = os.Remove(filepath.Join(profileDir, filepath.FromSlash(rest)))
			}
		}
	}

	n := 0
	var managed []string
	sawSettings := false
	setProxy := false
	setTTS := false

	for _, f := range valid {
		rel := f.Path
		switch rel {
		case "Douyin/settings.json":
			parsed, err := parsePCRemoteSettings(f.Data)
			if err != nil {
				return n, managed, setProxy, setTTS, err
			}
			sp, st, err := a.applyPCRemoteSettings(parsed, clearManagedProxy, clearManagedTTS)
			if err != nil {
				return n, managed, setProxy, setTTS, err
			}
			setProxy, setTTS = sp, st
			sawSettings = true
			n++
		case "Douyin/live-follows.json":
			if err := a.restoreLiveBackup(f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
		case "Douyin/fanqie/fanqie-shelf.json":
			if err := a.restoreFQBackup(f.Data, nil); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
		case "Douyin/fanqie/fanqie-sources.json":
			if err := a.restoreFQBackup(nil, f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
		case "Douyin/ximalaya-subs.json":
			if err := a.restoreXMBackup(f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			n++
		case companionFanqieSessionPath:
			if err := a.importPCFanqieSession(f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			managed = append(managed, rel)
			n++
		case companionTikTokCookiesPath:
			if err := a.importPCTikTokCookies(f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			managed = append(managed, rel)
			n++
		case "Douyin/cookies.json":
			dest := filepath.Join(profileDir, "cookies.json")
			if err := writeCompanionFileAtomic(dest, f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			if a.c != nil {
				if err := a.c.ReloadCookies(); err != nil {
					log.Printf("companion-client: reload douyin cookies: %v", err)
				} else {
					a.signedIn = a.c.SignedIn()
				}
			}
			managed = append(managed, rel)
			n++
		case companionTVBoxStatePath:
			dest := filepath.Join(profileDir, "tvbox", "tvbox-state.json")
			if err := writePCSyncedTVBoxState(dest, f.Data); err != nil {
				return n, managed, setProxy, setTTS, err
			}
			managed = append(managed, rel)
			n++
		default:
			if rest, ok := strings.CutPrefix(rel, "Douyin/"); ok {
				dest := filepath.Join(profileDir, filepath.FromSlash(rest))
				if pluginID, ok := companion.PluginSessionIDFromPath(rel); ok {
					if !companion.InspectPluginSession(pluginID, f.Data).LoggedIn {
						continue
					}
					if err := writeCompanionFileAtomic(dest, f.Data); err != nil {
						return n, managed, setProxy, setTTS, err
					}
					n++
					continue
				}
				if _, ok := companion.PluginSecretsIDFromPath(rel); ok {
					if !companion.HasPluginSecrets(f.Data) {
						continue
					}
					if err := writeCompanionFileAtomic(dest, f.Data); err != nil {
						return n, managed, setProxy, setTTS, err
					}
					n++
					continue
				}
				if err := writeCompanionFileAtomic(dest, f.Data); err != nil {
					return n, managed, setProxy, setTTS, err
				}
				if !isPCAdditiveOrSettingsPath(rel) {
					managed = append(managed, rel)
				}
				n++
			}
		}
	}

	if !sawSettings && (ds.HasSettings || clearManagedProxy || clearManagedTTS) {
		sp, st, err := a.applyPCRemoteSettings(ds, clearManagedProxy, clearManagedTTS)
		if err != nil {
			return n, managed, setProxy, setTTS, err
		}
		setProxy, setTTS = sp, st
	}

	if touched.plugins && a.pluginReg != nil {
		_ = a.pluginReg.Reload()
	}
	if touched.tv && (tvWasOpen || a.mode == modeTVBox) {
		a.ensureTV()
	}
	a.tvSyncCompanionEngine()
	return n, managed, setProxy, setTTS, nil
}

func (a *app) applyPCRemoteSettings(ds pcCompanionSettings, clearManagedProxy, clearManagedTTS bool) (bool, bool, error) {
	setProxy := false
	setTTS := false

	if ds.HasSettings {
		if ds.ProxyURL != "" {
			if err := a.applyProxySetting(ds.ProxyURL); err != nil {
				return false, false, err
			}
			setProxy = true
		} else if clearManagedProxy {
			if err := a.applyProxySetting(""); err != nil {
				return false, false, err
			}
		}
		if ds.TikTokRegion != "" {
			a.applyTikTokRegion(ds.TikTokRegion)
		}
		if len(ds.DanmakuBlock) > 0 {
			a.setDanmakuBlock(ds.DanmakuBlock)
		} else if clearManagedProxy && ds.HasDanmaku {
			a.setDanmakuBlock(nil)
		}
	} else if clearManagedProxy {
		if err := a.applyProxySetting(""); err != nil {
			return false, false, err
		}
	}

	hasRemoteTTS := ds.HasSettings && (ds.TTS != nil || ds.FQTTS != nil)
	if hasRemoteTTS {
		if ds.FQTTS != nil {
			if p := strings.TrimSpace(ds.FQTTS.Provider); p != "" {
				a.fqTTS.provider = tts.NormalizeProvider(p)
			}
			if ds.FQTTS.FanqieToneID > 0 {
				a.fqTTS.fanqieToneID = ds.FQTTS.FanqieToneID
			}
			a.fqTTS.fanqieStreamTTS = ds.FQTTS.FanqieStreamTTS
			if u := strings.TrimSpace(ds.FQTTS.OpenAIBaseURL); u != "" {
				a.fqTTS.openAIBaseURL = u
			}
			if m := strings.TrimSpace(ds.FQTTS.OpenAIModel); m != "" {
				a.fqTTS.openAIModel = m
			}
			if v := strings.TrimSpace(ds.FQTTS.OpenAIVoice); v != "" {
				a.fqTTS.openAIVoice = v
			}
			if f := strings.TrimSpace(ds.FQTTS.OpenAIFormat); f != "" {
				a.fqTTS.openAIFormat = tts.NormalizeFormat(f)
			}
			if ds.FQTTS.Speed > 0 {
				a.fqTTS.speed = tts.ClampSpeed(ds.FQTTS.Speed)
			}
		}
		if ds.TTS != nil {
			if p := strings.TrimSpace(ds.TTS.Provider); p != "" {
				a.fqTTS.provider = tts.NormalizeProvider(p)
			}
			if u := strings.TrimSpace(ds.TTS.APIURL); u != "" {
				a.fqTTS.openAIBaseURL = u
			}
			if m := strings.TrimSpace(ds.TTS.Model); m != "" {
				a.fqTTS.openAIModel = m
			}
			if v := strings.TrimSpace(ds.TTS.Voice); v != "" {
				a.fqTTS.openAIVoice = v
			}
			if k := strings.TrimSpace(ds.TTS.APIKey); k != "" {
				store := a.fqTTSSecretStore()
				if err := store.Set(fqTTSOpenAIKeyName, k); err != nil {
					log.Printf("companion-client: save tts api key: %v", err)
				} else {
					a.fqTTS.hasKey = true
					a.fqTTS.keyValue = k
					a.fqTTS.keyLoaded = true
					a.fqTTS.keyErr = ""
				}
			}
		}
		a.fqTTSReconfigureIfReady()
		setTTS = true
	} else if clearManagedTTS {
		a.fqTTS.provider = tts.ProviderSystem
		a.fqTTS.fanqieToneID = fq.DefaultAudioToneID
		a.fqTTS.fanqieStreamTTS = false
		a.fqTTS.openAIBaseURL = ""
		a.fqTTS.openAIModel = ""
		a.fqTTS.openAIVoice = ""
		store := a.fqTTSSecretStore()
		_ = store.Delete(fqTTSOpenAIKeyName)
		a.fqTTS.hasKey = false
		a.fqTTS.keyValue = ""
		a.fqTTS.keyLoaded = true
		a.fqTTSReconfigureIfReady()
	}

	if a.settingsFile != "" {
		a.saveSettings()
		if err := a.flushSettings(); err != nil {
			return setProxy, setTTS, err
		}
	}
	return setProxy, setTTS, nil
}

func decodeCompanionFanqieSession(raw []byte) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", errors.New("empty fanqie session")
	}
	// Primary format: FileSecretStore map[string]string{fq.AuthSecretKey: sessionJSON}.
	var secretMap map[string]string
	if err := json.Unmarshal(trimmed, &secretMap); err == nil {
		if v := strings.TrimSpace(secretMap[fq.AuthSecretKey]); v != "" {
			return v, nil
		}
	}
	// Fallback: raw persistedSession JSON with a "cookies" object.
	var plain struct {
		Cookies map[string]string `json:"cookies"`
	}
	if err := json.Unmarshal(trimmed, &plain); err == nil && len(plain.Cookies) > 0 {
		return string(trimmed), nil
	}
	return "", errors.New("无法解析番茄会话数据")
}

func (a *app) importPCFanqieSession(raw []byte) error {
	sessionJSON, err := decodeCompanionFanqieSession(raw)
	if err != nil {
		return err
	}
	store := a.fqTTSSecretStore()
	if err := store.Set(fq.AuthSecretKey, sessionJSON); err != nil {
		return err
	}
	if a.fq != nil && a.fq.svc != nil {
		var parsed struct {
			Cookies map[string]string `json:"cookies"`
		}
		if json.Unmarshal([]byte(sessionJSON), &parsed) == nil && len(parsed.Cookies) > 0 {
			if _, err := a.fq.svc.SetAuthCookies(parsed.Cookies); err == nil {
				// Re-write the full sessionJSON so metadata like user_id/nickname stays intact.
				_ = store.Set(fq.AuthSecretKey, sessionJSON)
			}
		}
	}
	return nil
}

func (a *app) clearPCFanqieSession() {
	store := a.fqTTSSecretStore()
	_ = store.Delete(fq.AuthSecretKey)
	if a.fq != nil && a.fq.svc != nil {
		_ = a.fq.svc.ClearAuth()
		a.fq.reloadLocal()
		if a.hg != nil {
			a.hg.trackRev++
		}
	}
}

func (a *app) importPCTikTokCookies(raw []byte) error {
	var cs []dy.Cookie
	if err := json.Unmarshal(raw, &cs); err != nil {
		return err
	}
	tt := a.tt
	if tt == nil {
		var err error
		tt, err = tiktok.New()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := tt.SaveCookies(cs); err != nil {
		return err
	}
	if a.isTikTok() && a.tt != nil {
		a.signedIn = a.tt.HasSession()
	}
	return nil
}

func (a *app) clearPCTikTokCookies() {
	tt := a.tt
	if tt == nil {
		tt, _ = tiktok.New()
	}
	if tt != nil {
		_ = tt.Logout()
	}
	if a.isTikTok() && a.tt != nil {
		a.signedIn = a.tt.HasSession()
	}
}

// writePCSyncedTVBoxState writes a companion's TVBox state over dest, keeping
// this PC's engine paths and the network-drive libraries only it has (#872).
func writePCSyncedTVBoxState(dest string, raw []byte) error {
	var incoming tvbox.State
	if err := json.Unmarshal(raw, &incoming); err != nil {
		return writeCompanionFileAtomic(dest, raw)
	}
	if existingRaw, err := os.ReadFile(dest); err == nil {
		var existing tvbox.State
		if json.Unmarshal(existingRaw, &existing) == nil {
			incoming.CompanionDir = existing.CompanionDir
			incoming.CompanionJavaPath = existing.CompanionJavaPath
			incoming.CustomPlayerPath = existing.CustomPlayerPath
			incoming.Libraries = tvbox.MergeLibraries(existing.Libraries, incoming.Libraries)
		}
	}
	out, err := json.MarshalIndent(incoming, "", "  ")
	if err != nil {
		return err
	}
	return writeCompanionFileAtomic(dest, out)
}

func writeCompanionFileAtomic(dest string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// --- Settings UI (Client Mode) ---

func (a *app) companionClientRows(c *ui.Context, row func(label, note string, control func())) {
	client := a.ensureCompanionClient()

	// a) Current connection status row.
	peer, paired := client.Paired()
	online := paired && (client.Online() || a.comp.cli.online)
	if paired {
		addr := net.JoinHostPort(peer.Host, strconv.Itoa(peer.Port))
		name := peer.Name
		if name == "" {
			name = addr
		}
		var title string
		switch {
		case online:
			title = "已连接 · " + name
		case !a.comp.cli.lastSyncAt.IsZero():
			title = "离线缓存 · " + name
		default:
			title = "未连接（离线） · " + name
		}
		note := addr
		if !a.comp.cli.lastSyncAt.IsZero() {
			note = addr + " · 上次同步 " + a.comp.cli.lastSyncAt.Local().Format("01-02 15:04")
		}
		if a.comp.cli.lastSyncMsg != "" {
			note += " · " + a.comp.cli.lastSyncMsg
		}
		row(title, note, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				syncBtn := ui.Button(c.Key("companion-client-sync"), tl(onOff(a.comp.cli.syncing, "同步中…", "立即同步")))
				if a.comp.cli.syncing {
					syncBtn.Disabled(true)
				} else if syncBtn.Clicked() {
					a.companionClientSyncNow()
				}
				if ui.Button(c.Key("companion-client-disconnect"), tl("断开连接")).Clicked() {
					if err := a.companionClientDisconnect(); err != nil {
						a.toast = "断开失败：" + err.Error()
					} else {
						a.toast = "已断开外部伴侣连接"
					}
				}
			})
		})
	} else {
		row("未连接外部伴侣", "从下方局域网发现选择，或手动输入伴侣地址与 6 位配对码", nil)
	}
	if a.comp.cli.lastErr != "" {
		row("同步提示", a.comp.cli.lastErr, nil)
	}

	// b) LAN Auto-Discovery.
	savedList := client.Saved()
	savedByID := make(map[string]companion.SavedPeer, len(savedList))
	for _, sp := range savedList {
		savedByID[sp.Peer.ID] = sp
	}
	discNote := "自动扫描局域网内开启的客厅伴侣或 NAS 无头伴侣"
	if a.comp.cli.discoverErr != "" {
		discNote = "扫描失败：" + a.comp.cli.discoverErr
	} else if !a.comp.cli.discovering && len(a.comp.cli.discovered) > 0 {
		discNote = fmt.Sprintf("发现 %d 台可用伴侣", len(a.comp.cli.discovered))
	}
	row("局域网发现", discNote, func() {
		btn := ui.Button(c.Key("companion-client-discover"), tl(onOff(a.comp.cli.discovering, "扫描中…", "刷新发现")))
		if a.comp.cli.discovering {
			btn.Disabled(true)
		} else if btn.Clicked() {
			a.companionClientStartDiscover()
		}
	})
	for _, dp := range a.comp.cli.discovered {
		p := dp
		addr := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
		title := p.Name
		if title == "" {
			title = addr
		}
		_, isSaved := savedByID[p.ID]
		isActive := paired && peer.ID == p.ID
		note := addr
		if isSaved {
			note = addr + " · 已配对过"
		}
		row(title, note, func() {
			switch {
			case isActive:
				ui.Button(c.Key("companion-disc-active:"+p.ID), tl("当前已连")).Disabled(true)
			case isSaved:
				if ui.Button(c.Key("companion-disc-connect:"+p.ID), tl("直接连接")).Clicked() {
					client.Rehost(p)
					res, err := a.companionClientActivate(p.ID)
					if err != nil {
						a.toast = "切换失败：" + err.Error()
					} else if res.AppliedSnapshot {
						a.toast = "已切换到「" + title + "」（已应用本地缓存并尝试刷新）"
					} else {
						a.toast = "已切换到「" + title + "」"
					}
				}
			default:
				if ui.Button(c.Key("companion-disc-pick:"+p.ID), tl("去配对")).Clicked() {
					a.comp.cli.addrDraft = addr
					a.comp.cli.focusCode = true
				}
			}
		})
	}

	// c) Manual Pairing Form.
	row("伴侣地址", "填写 IP:端口（省略端口默认探测或使用 43220）", func() {
		ui.Row(c.Key("companion-client-addr-wrap")).Width(220).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
			Background(pal.searchTint).Border(1, onOff(c.Focused(a.comp.cli.addrBox), pal.focusBorder, pal.searchBorder)).Children(func() {
			in := ui.TextInputBase(c.Key("companion-client-addr"), &a.comp.cli.addrDraft).Bind(&a.comp.cli.addrBox).Grow(1).
				Placeholder(tl("192.168.1.10:43220")).FontSize(12.5).Label(tl("伴侣地址"))
			if in.Submitted() {
				a.comp.cli.focusCode = true
			}
		})
	})
	row("6 位配对码", "在外部伴侣（电脑设置或 NAS 管理页）生成", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("companion-client-code-wrap")).Width(120).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
				Background(pal.searchTint).Border(1, onOff(c.Focused(a.comp.cli.codeBox), pal.focusBorder, pal.searchBorder)).Children(func() {
				in := ui.TextInputBase(c.Key("companion-client-code"), &a.comp.cli.codeDraft).Bind(&a.comp.cli.codeBox).Grow(1).
					Placeholder(tl("6 位数字")).FontSize(12.5).Label(tl("6 位配对码"))
				if a.comp.cli.focusCode {
					a.comp.cli.focusCode = false
					in.Focus()
				}
				if in.Submitted() {
					a.companionClientStartPair()
				}
			})
			pairBtn := ui.Button(c.Key("companion-client-pair"), tl(onOff(a.comp.cli.pairing, "配对中…", "配对连接")))
			if a.comp.cli.pairing {
				pairBtn.Disabled(true)
			} else if pairBtn.Clicked() {
				a.companionClientStartPair()
			}
		})
	})

	// d) Saved Companion History List.
	if len(savedList) > 0 {
		row(fmt.Sprintf("已保存的外部伴侣（%d）", len(savedList)), "支持离线切换已同步过的伴侣缓存配置，无需重复输入配对码", nil)
		for _, item := range savedList {
			sp := item
			addr := net.JoinHostPort(sp.Peer.Host, strconv.Itoa(sp.Peer.Port))
			title := sp.Peer.Name
			if title == "" {
				title = addr
			}
			snap, hasSnap := a.loadPCCompanionSnapshot(sp.Peer.ID)
			note := addr
			if sp.Active {
				if online {
					note += " · 当前在线"
				} else {
					note += " · 当前已选（离线）"
				}
			}
			if hasSnap && !snap.SyncedAt.IsZero() {
				note += " · 缓存于 " + snap.SyncedAt.Local().Format("01-02 15:04")
			}
			row(title, note, func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if sp.Active {
						sbtn := ui.Button(c.Key("companion-saved-sync:"+sp.Peer.ID), tl(onOff(a.comp.cli.syncing, "同步中…", "立即同步")))
						if a.comp.cli.syncing {
							sbtn.Disabled(true)
						} else if sbtn.Clicked() {
							a.companionClientSyncNow()
						}
					} else {
						if ui.Button(c.Key("companion-saved-activate:"+sp.Peer.ID), tl("切换")).Clicked() {
							res, err := a.companionClientActivate(sp.Peer.ID)
							if err != nil {
								a.toast = "切换失败：" + err.Error()
							} else if res.AppliedSnapshot {
								a.toast = "已切换到「" + title + "」（离线缓存已生效）"
							} else {
								a.toast = "已切换到「" + title + "」"
							}
						}
					}
					if ui.Button(c.Key("companion-saved-remove:"+sp.Peer.ID), tl("移除")).Clicked() {
						if err := a.companionClientRemoveSaved(sp.Peer.ID); err != nil {
							a.toast = "移除失败：" + err.Error()
						} else {
							a.toast = "已移除「" + title + "」"
						}
					}
				})
			})
		}
	}
}
