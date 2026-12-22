package app

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	mygonetproxy "github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	livepkg "douyin/internal/live"
	"douyin/internal/live/livehub"
	"douyin/internal/live/youtube"
	"douyin/internal/netproxy"
	"douyin/internal/tiktok"
)

const (
	liveFollowsFile      = "live-follows.json"
	liveHuyaCookiesFile  = "huya-cookies.json"
	liveDouyuCookiesFile = "douyu-cookies.json"

	liveAutoGroupValue    = "__auto__"
	liveStatusPollEvery   = 90 * time.Second
	livePauseSuspendAfter = 10 * time.Second
	livePauseRefreshAfter = 60 * time.Second
	liveOccludeGrace      = 8 * time.Second
	liveMaxCellMessages   = 300
)

type liveGridLayout string

const (
	liveLayout1x1    liveGridLayout = "1x1"
	liveLayout1x2    liveGridLayout = "1x2"
	liveLayout2x1    liveGridLayout = "2x1"
	liveLayout1Plus2 liveGridLayout = "1+2"
	liveLayout2x2    liveGridLayout = "2x2"
)

var allLiveLayouts = []liveGridLayout{
	liveLayout1x1,
	liveLayout1x2,
	liveLayout2x1,
	liveLayout1Plus2,
	liveLayout2x2,
}

func (ly liveGridLayout) visibleCount() int {
	switch ly {
	case liveLayout1x2, liveLayout2x1:
		return 2
	case liveLayout1Plus2:
		return 3
	case liveLayout2x2:
		return 4
	default:
		return 1
	}
}

func (ly liveGridLayout) description() string {
	switch ly {
	case liveLayout1x2:
		return "左右双屏 (1x2)"
	case liveLayout2x1:
		return "上下双屏 (2x1)"
	case liveLayout1Plus2:
		return "主副三屏 (1+2)"
	case liveLayout2x2:
		return "四宫格同看 (2x2)"
	default:
		return "单屏专注 (1x1)"
	}
}

// livePlatforms are MyLive's platforms, as its filter and pickers list them.
var livePlatforms = []livepkg.Platform{
	livepkg.PlatformHuya,
	livepkg.PlatformDouyu,
	livepkg.PlatformBili,
	livepkg.PlatformDouyin,
	livepkg.PlatformTwitch,
}

// Twitch plays and shows its chat without an account. YouTube shares its
// sign-in session with the YouTube mode.
var liveAccountPlatforms = append(slices.Clone(livePlatforms[:4]), livepkg.PlatformYouTube)

func liveHasAccount(p livepkg.Platform) bool {
	return slices.Contains(liveAccountPlatforms, p)
}

var liveFilterPlatforms = append(slices.Clone(livePlatforms), livepkg.PlatformYouTube)

func livePlatformLabel(p livepkg.Platform) string {
	switch p {
	case livepkg.PlatformHuya:
		return "虎牙"
	case livepkg.PlatformDouyu:
		return "斗鱼"
	case livepkg.PlatformBili:
		return "B站"
	case livepkg.PlatformDouyin:
		return "抖音"
	case livepkg.PlatformYouTube:
		return "YouTube"
	case livepkg.PlatformTwitch:
		return "Twitch"
	default:
		return "网页"
	}
}

var (
	iconLiveEdit  = strokeIcon(`<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>`)
	iconLiveTrash = strokeIcon(`<path d="M3 6h18"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/>`)
	iconLiveCheck = strokeIcon(`<path d="m5 12 5 5L20 7"/>`)
)

func livePlatformLogo(p livepkg.Platform) *ui.Bitmap {
	switch p {
	case livepkg.PlatformHuya:
		return platHuyaLogo
	case livepkg.PlatformDouyu:
		return platDouyuLogo
	case livepkg.PlatformBili:
		return platBiliLogo
	case livepkg.PlatformDouyin:
		return platDouyinLogo
	case livepkg.PlatformTwitch:
		return platTwitchLogo
	case livepkg.PlatformYouTube:
		return youtubeLogo
	default:
		return liveLogo
	}
}

func livePlatformBadge(c *ui.Context, p livepkg.Platform, size float32) ui.Element {
	r := size * 0.225
	box := ui.Box(c).Size(size, size).Radius(r).Shrink(0)
	box.Children(func() {
		ui.Image(c, livePlatformLogo(p)).Size(size, size).Fit(ui.Contain)
		// Crisp hairline rim so dark-ground icons (Douyin) separate cleanly from dark cards.
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(r).
			Border(1, ui.RGBA(255, 255, 255, 0.12)).PassThrough()
	})
	return box
}

// liveChanDrag carries a channel dragged from the left shelf or search results
// onto a spatial drop partition over the video stage.
type liveChanDrag struct {
	Platform livepkg.Platform
	RoomID   string
	VideoID  string
	Name     string
	Title    string
	Cover    string
	ChanID   string
}

type liveChanDragTrack struct {
	on   bool
	cur  liveChanDrag
	seen bool
	next liveChanDrag
}

func (t *liveChanDragTrack) see(v liveChanDrag, over bool) {
	if over {
		t.seen, t.next = true, v
	}
}

func (t *liveChanDragTrack) watch(el ui.Element) {
	t.see(ui.DragOver[liveChanDrag](el))
	ui.Drop[liveChanDrag](el)
}

func (t *liveChanDragTrack) settle() bool {
	changed := t.on != t.seen || t.cur != t.next
	t.on, t.cur, t.seen, t.next = t.seen, t.next, false, liveChanDrag{}
	return changed
}

func livePlatformColor(p livepkg.Platform) ui.Color {
	switch p {
	case livepkg.PlatformHuya:
		return ui.Hex("#ff8800")
	case livepkg.PlatformDouyu:
		return ui.Hex("#ff5d23")
	case livepkg.PlatformBili:
		return biliAccent
	case livepkg.PlatformDouyin:
		return douyinAccent
	case livepkg.PlatformYouTube:
		return youtubeAccent
	case livepkg.PlatformTwitch:
		return ui.Hex("#9146ff")
	default:
		return liveAccent
	}
}

func liveEncodeHubID(p livepkg.Platform, roomID, videoID string) string {
	pStr := strings.TrimSpace(string(p))
	rStr := strings.TrimSpace(roomID)
	if pStr == "" || rStr == "" {
		return ""
	}
	if p == livepkg.PlatformYouTube && livepkg.IsYouTubeVideoID(videoID) {
		rStr += ":" + videoID
	}
	return pStr + ":" + rStr
}

func liveDecodeHubID(id string) (liveChanDrag, bool) {
	rawP, rawR, ok := strings.Cut(strings.TrimSpace(id), ":")
	room := liveChanDrag{Platform: livepkg.Platform(strings.ToLower(strings.TrimSpace(rawP))), RoomID: strings.TrimSpace(rawR)}
	if room.Platform == livepkg.PlatformYouTube {
		var pinned bool
		room.RoomID, room.VideoID, pinned = strings.Cut(room.RoomID, ":")
		if pinned && !livepkg.IsYouTubeVideoID(room.VideoID) {
			return liveChanDrag{}, false
		}
	}
	return room, ok && livepkg.IsLivePlatform(room.Platform) && room.RoomID != ""
}

// liveService is satisfied directly by *livehub.Hub; tests may wrap or stub it
// for deterministic offline multi-platform stream and danmaku verification.
type liveService interface {
	ResolveInput(ctx context.Context, raw string, fallback livepkg.Platform) (livepkg.ParsedInput, error)
	CheckStatus(ctx context.Context, platform livepkg.Platform, roomID string) (livepkg.RoomStatus, error)
	CheckStatuses(ctx context.Context, channels []livepkg.Channel) map[string]livepkg.RoomStatus
	ResolveStream(ctx context.Context, req livepkg.StreamRequest) (livepkg.StreamPlan, error)
	Search(ctx context.Context, keyword string, platform livepkg.Platform) ([]livepkg.SearchRoom, error)
	ConnectDanmaku(ctx context.Context, platform livepkg.Platform, roomID string, onMsg func(livepkg.DanmakuMsg)) error
	CanSendDanmaku(platform livepkg.Platform) bool
	SendDanmaku(ctx context.Context, platform livepkg.Platform, roomID, text string) (livepkg.DanmakuMsg, error)
	AccountFollows(ctx context.Context) []livepkg.AccountFollows
}

// liveApp holds all runtime state for MyLive (modeLive).
type liveApp struct {
	hub         *livehub.Hub
	svc         liveService
	follows     *livepkg.FollowStore
	httpClient  *http.Client
	mediaClient *http.Client
	img         *images
	err         string

	// The overseas platforms' clients (livepkg.Overseas), through overseasProxy.
	overseasProxy  netproxy.Resolver
	overseasClient *http.Client
	overseasMedia  *http.Client

	cookieMu             sync.RWMutex
	douyuPersistMu       sync.Mutex
	huyaCookieStr        string
	douyuCookieStr       string
	huyaLoggedIn         bool
	douyuLoggedIn        bool
	douyuCookieUpdatedAt time.Time

	windows   []*liveWindow
	nextWinID uint64

	// Multi-pane stage state
	layout                 liveGridLayout
	colPct                 float32 // 20..80 (percent for SplitPercent; 50 = 0.5 ratio)
	rowPct                 float32 // 20..80 (percent for SplitVerticalPercent; 50 = 0.5 ratio)
	focusedSlot            int     // 0..3
	maximizedSlot          int     // -1 = none, 0..3 = temporarily maximized cell
	fullscreenRestoresGrid bool    // entering fullscreen from multi-cell grid temporarily set maximizedSlot
	soloSlot               int     // -1 = off, 0..3 = solo audio slot
	globalMuted            bool
	autoHighest            bool
	danmakuOn              bool
	dmSettingsOpen         bool
	chatOpen               bool
	dyChat                 *liveWebPage // the signed-in Douyin room page the last send opened
	pipSlot                int          // the cell 小窗 plays, -1 for none
	cells                  [4]*liveCell // Moving a room keeps its player and in-flight callbacks together.

	// A delete asked once: its button's key and when (liveConfirmBtn).
	confirmKey string
	confirmAt  time.Time

	// Sidebar state
	sidebarCollapsed bool
	rawInput         string
	inputBox         ui.Handle
	customName       string
	nameBox          ui.Handle
	inputPlatform    livepkg.Platform // "" = auto
	inputGroup       string           // liveAutoGroupValue = auto
	pendingRoomID    string
	resolving        bool
	resolveGen       int
	resolveCancel    context.CancelFunc
	ytEnrichCtx      context.Context
	ytEnrichCancel   context.CancelFunc
	inputHint        string
	inputBrowserURL  string

	searchQuery    string
	searchBox      ui.Handle
	platformFilter livepkg.Platform // "" = all
	groupFilter    string           // "全部" = all
	onlyLive       bool
	sortCustom     bool
	channelList    ui.ListState

	addingGroup      bool
	newGroupName     string
	newGroupBox      ui.Handle
	renamingGroup    string
	renameGroupValue string
	renameGroupBox   ui.Handle

	editingChanID    string
	editingChanName  string
	editingChanBox   ui.Handle
	editingChanGroup string

	// Cross-platform live search results (Huya + Douyu + Bilibili + Douyin)
	discoverOpen       bool
	discoverBusy       bool
	discoverGen        int
	discoverKeyword    string
	discoverErr        string
	discoverNeedVerify bool
	discoverNeedLogin  bool
	discoverVerifiedKw string
	discoverResults    []livepkg.SearchRoom
	discoverList       ui.ListState

	// Drag-to-partition state
	drag liveChanDragTrack

	drawer liveDrawer // 快速换台 in 全屏 (live_hub_drawer.go)

	// Live status polling
	statuses      map[string]livepkg.RoomStatus
	account       liveAccountFollows // live_account_follows.go
	checking      bool
	checkGen      int
	checkCancel   context.CancelFunc
	lastCheckAt   time.Time
	initialLoaded bool
	modeSuspended bool

	// Auth modal state (live_hub_auth.go)
	auth liveAuthUI
}

// newLiveApp starts MyLive with 全部弹幕 as the user last left it (#1193).
func newLiveApp(danmakuOn bool) *liveApp {
	l := &liveApp{
		layout:        liveLayout1x1,
		colPct:        50,
		rowPct:        50,
		focusedSlot:   0,
		maximizedSlot: -1,
		soloSlot:      -1,
		pipSlot:       -1,
		autoHighest:   true,
		danmakuOn:     danmakuOn,
		inputGroup:    liveAutoGroupValue,
		groupFilter:   "全部",
		statuses:      map[string]livepkg.RoomStatus{},
	}
	for i := range l.cells {
		l.cells[i] = newLiveCell(i)
	}
	return l
}

func (a *app) liveDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) liveFollowsPath() string {
	dir := a.liveDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, liveFollowsFile)
}

func (a *app) liveCookiePath(p livepkg.Platform) string {
	dir := a.liveDir()
	if dir == "" {
		return ""
	}
	switch p {
	case livepkg.PlatformHuya:
		return filepath.Join(dir, liveHuyaCookiesFile)
	case livepkg.PlatformDouyu:
		return filepath.Join(dir, liveDouyuCookiesFile)
	default:
		return ""
	}
}

func parseCookieHeaderFromBytes(raw []byte) (header string, loggedIn bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "", false
	}
	var list []dy.Cookie
	if json.Unmarshal([]byte(trimmed), &list) == nil && len(list) > 0 {
		return formatCookiePairs(list)
	}
	var env struct {
		Cookie  string      `json:"cookie"`
		Cookies []dy.Cookie `json:"cookies"`
	}
	if json.Unmarshal([]byte(trimmed), &env) == nil {
		if len(env.Cookies) > 0 {
			return formatCookiePairs(env.Cookies)
		}
		if s := strings.TrimSpace(env.Cookie); s != "" {
			return s, true
		}
	}
	if parsed, err := tiktok.ParseImportedCookies(trimmed); err == nil && len(parsed) > 0 {
		return formatCookiePairs(parsed)
	}
	if strings.Contains(trimmed, "=") && !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return trimmed, true
	}
	return "", false
}

func formatCookiePairs(list []dy.Cookie) (string, bool) {
	seen := make(map[string]bool, len(list))
	parts := make([]string, 0, len(list))
	for _, ck := range list {
		name := strings.TrimSpace(ck.Name)
		val := strings.TrimSpace(ck.Value)
		if name == "" || val == "" || seen[name] {
			continue
		}
		seen[name] = true
		parts = append(parts, name+"="+val)
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "; "), true
}

func (l *liveApp) reloadDiskCookies(a *app) {
	var hyStr, dyuStr string
	var hyIn, dyuIn bool
	var dyuAt time.Time
	if p := a.liveCookiePath(livepkg.PlatformHuya); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			hyStr, hyIn = parseCookieHeaderFromBytes(b)
		}
	}
	if p := a.liveCookiePath(livepkg.PlatformDouyu); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			dyuStr, dyuIn = parseCookieHeaderFromBytes(b)
			if dyuIn {
				if st, serr := os.Stat(p); serr == nil {
					dyuAt = st.ModTime()
				}
			}
		}
	}
	l.cookieMu.Lock()
	l.huyaCookieStr, l.huyaLoggedIn = hyStr, hyIn
	l.douyuCookieStr, l.douyuLoggedIn = dyuStr, dyuIn
	l.douyuCookieUpdatedAt = dyuAt
	l.cookieMu.Unlock()
}

func (l *liveApp) huyaCookies() string {
	l.cookieMu.RLock()
	defer l.cookieMu.RUnlock()
	return l.huyaCookieStr
}

func (l *liveApp) douyuCookies() string {
	l.cookieMu.RLock()
	defer l.cookieMu.RUnlock()
	return l.douyuCookieStr
}

func (l *liveApp) douyuCookiesUpdatedAt() time.Time {
	l.cookieMu.RLock()
	defer l.cookieMu.RUnlock()
	return l.douyuCookieUpdatedAt
}

func (a *app) livePlatformLoggedIn(l *liveApp, p livepkg.Platform) bool {
	if l == nil {
		return false
	}
	switch p {
	case livepkg.PlatformHuya:
		l.cookieMu.RLock()
		defer l.cookieMu.RUnlock()
		return l.huyaLoggedIn
	case livepkg.PlatformDouyu:
		l.cookieMu.RLock()
		defer l.cookieMu.RUnlock()
		return l.douyuLoggedIn
	case livepkg.PlatformBili:
		return a.bili != nil && a.bili.svc != nil && a.bili.svc.LoggedIn()
	case livepkg.PlatformDouyin:
		return a.signedIn || (a.c != nil && a.c.SignedIn())
	case livepkg.PlatformYouTube:
		return a.yt != nil && a.yt.svc != nil && a.yt.svc.HasSession()
	default:
		return false
	}
}

func (a *app) liveLoggedInCount(l *liveApp) int {
	n := 0
	for _, p := range liveAccountPlatforms {
		if a.livePlatformLoggedIn(l, p) {
			n++
		}
	}
	return n
}

// ensureLive lazily constructs the MyLive singleton backed by *livehub.Hub.
func (a *app) ensureLive() *liveApp {
	if a.ml != nil {
		return a.ml
	}
	l := newLiveApp(!a.liveDanmakuOff)
	l.reloadDiskCookies(a)

	tr := mygonetproxy.Transport().Clone()
	tr.TLSClientConfig = &tls.Config{CipherSuites: livepkg.LegacyCipherSuites()}
	hc := &http.Client{Transport: tr, Timeout: 12 * time.Second}
	mediaTr := tr.Clone()
	mediaTr.ResponseHeaderTimeout = 20 * time.Second
	l.httpClient = hc
	l.mediaClient = &http.Client{Transport: mediaTr}

	// The overseas platforms go through the overseas proxy, as TikTok and
	// YouTube do; applyProxySetting keeps it current.
	_ = l.overseasProxy.Set(a.proxyURL)
	overseasTr := netproxy.NewTransport(l.overseasProxy.Proxy)
	l.overseasClient = &http.Client{Transport: overseasTr, Timeout: 12 * time.Second}
	l.overseasMedia = &http.Client{Transport: overseasTr.Clone()}

	biliSvc := a.ensureBili().svc
	ytSvc := a.ensureYT().svc
	cfg := livehub.Config{
		DesktopProviders:      []livepkg.Provider{youtube.New(ytSvc)},
		HTTPClient:            hc,
		OverseasHTTPClient:    l.overseasClient,
		FollowsPath:           a.liveFollowsPath(),
		HuyaCookies:           l.huyaCookies,
		DouyuCookies:          l.douyuCookies,
		DouyuCookiesUpdated:   a.liveMergeDouyuCookies,
		DouyuCookiesUpdatedAt: l.douyuCookiesUpdatedAt,
		Bili:                  biliSvc,
		Douyin:                a.c,
		DouyinWSSign: func(ctx context.Context, _, _, stub string) (string, error) {
			return a.signGuestLiveStub(ctx, stub)
		},
		DouyinChat: func(ctx context.Context, webRID, text string) (dy.LiveMessage, error) {
			return a.liveSendDouyinChat(ctx, l, webRID, text)
		},
	}
	newHub := a.newLiveHub
	if newHub == nil {
		newHub = livehub.New
	}
	h, err := newHub(cfg)
	if err != nil {
		l.err = err.Error()
	} else {
		l.hub = h
		l.svc = h
	}
	if a.newLiveService != nil {
		l.svc = a.newLiveService(cfg, l.hub)
	}
	if h != nil && h.Follows() != nil {
		l.follows = h.Follows()
	} else {
		st, _ := livepkg.NewFollowStore(a.liveFollowsPath())
		l.follows = st
	}
	l.initImages(a)
	if a.c != nil && a.c.SignedIn() {
		a.signedIn = true
		if a.win != nil {
			a.web.warm()
		}
	}
	a.ml = l
	return l
}

func (l *liveApp) initImages(a *app) {
	hc := l.httpClient
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	im := newImages(func(rawURL string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", livepkg.DesktopUA)
		client := hc
		if u, perr := url.Parse(rawURL); perr == nil {
			host := strings.ToLower(u.Hostname())
			switch {
			case livepkg.OverseasImageHost(host) || liveOverseasImage(host):
				client = l.overseasClient
			case strings.Contains(host, "hdslb.com") || strings.Contains(host, "bilibili.com"):
				req.Header.Set("Referer", "https://livepkg.bilibili.com/")
			case strings.Contains(host, "huya.com") || strings.Contains(host, "msstatic.com"):
				req.Header.Set("Referer", "https://www.huya.com/")
			case strings.Contains(host, "douyu"):
				req.Header.Set("Referer", "https://www.douyu.com/")
			case strings.Contains(host, "douyin") || strings.Contains(host, "byteimg"):
				req.Header.Set("Referer", "https://livepkg.douyin.com/")
			}
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("image http %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	}, a.post)
	if a.cacheDir != "" {
		im.cacheDir = filepath.Join(a.cacheDir, "live-covers")
	}
	im.releasePixels = a.win != nil
	l.img = im
}

// streamClient is the client a room on p streams its media through.
func (l *liveApp) streamClient(p livepkg.Platform) *http.Client {
	if p == livepkg.PlatformYouTube || livepkg.Overseas(p) {
		return l.overseasMedia
	}
	return l.mediaClient
}

func (a *app) liveEnsureActiveLoaded() {
	l := a.ensureLive()
	wasSuspended := l.modeSuspended
	l.modeSuspended = false
	if !l.initialLoaded {
		l.initialLoaded = true
		if a.liveWantsStatusPoll(l) {
			a.liveRefreshStatuses()
		}
	}
	if wasSuspended {
		for i, cell := range l.cells {
			if cell.hasRoom() && cell.occludedSuspended && !a.liveCellIsOccluded(l, i) {
				a.liveResumeOccludedCell(cell)
			}
		}
	}
}

func (a *app) liveDetachCellSurfaces() {
	if a.ml == nil {
		return
	}
	for _, cell := range a.ml.cells {
		cell.menuOpen = ""
		cell.surface.hide()
		cell.surface.player = nil
	}
}

func (a *app) liveSuspend() {
	if a.yt != nil {
		a.ytCloseLogin()
		a.yt.accountOpen = false
	}
	if a.ml != nil {
		l := a.ml
		a.liveCloseAuthDialog()
		a.liveClosePip()
		l.modeSuspended = true
		l.dmSettingsOpen = false
		for _, cell := range l.cells {
			cell.menuOpen = ""
			cell.surface.hide()
			cell.surface.player = nil
			if cell.hasRoom() && (cell.pl.vp != nil || cell.loading || cell.wsCancel != nil) {
				cell.suspendForOcclusion()
				cell.stopDanmaku()
			}
		}
		if l.img != nil && len(l.windows) == 0 {
			l.img.clear()
		}
	}
	a.dropPicture(modeLive)
}

func (a *app) liveClose() {
	a.liveCloseAllWindows()
	a.liveSuspend()
	if a.ml != nil {
		a.ml.cancelResolve()
		a.ml.cancelYTEnrichment()
		if a.ml.checkCancel != nil {
			a.ml.checkCancel()
		}
		for i := range a.ml.cells {
			a.ml.cells[i].clearRoom()
		}
		if a.ml.follows != nil {
			_ = a.ml.follows.Save()
		}
		if a.ml.dyChat != nil {
			a.ml.dyChat.closeWeb()
		}
	}
	a.ml = nil
}

func (a *app) liveModalOpen() bool {
	return a.mode == modeLive && (a.ml != nil && a.ml.auth.open || a.yt != nil && (a.yt.loginOpen || a.yt.accountOpen))
}

func (l *liveApp) inputFocused(c *ui.Context) bool {
	if l == nil {
		return false
	}
	if c.Focused(l.inputBox) || c.Focused(l.nameBox) || c.Focused(l.searchBox) ||
		c.Focused(l.newGroupBox) || c.Focused(l.renameGroupBox) || c.Focused(l.editingChanBox) ||
		c.Focused(l.auth.cookieBox) {
		return true
	}
	for i := range l.cells {
		if c.Focused(l.cells[i].chatBox) {
			return true
		}
	}
	return false
}

func (a *app) liveEscape() bool {
	l := a.ml
	if l == nil {
		return false
	}
	if l.auth.open {
		a.liveCloseAuthDialog()
		return true
	}
	if focused := l.cells[l.focusedPlaySlot()]; focused != nil && focused.scOpen {
		focused.scOpen = false
		return true
	}
	if l.maximizedSlot >= 0 && l.maximizedSlot < len(l.cells) {
		if l.cells[l.maximizedSlot].scOpen {
			l.cells[l.maximizedSlot].scOpen = false
			return true
		}
	} else {
		for i := range min(l.layout.visibleCount(), len(l.cells)) {
			if l.cells[i].scOpen {
				l.cells[i].scOpen = false
				return true
			}
		}
	}
	if l.addingGroup || l.renamingGroup != "" || l.editingChanID != "" || l.confirmKey != "" && a.clockNow().Sub(l.confirmAt) < liveConfirmFor {
		l.addingGroup = false
		l.renamingGroup = ""
		l.editingChanID = ""
		l.confirmKey = ""
		return true
	}
	if l.discoverOpen {
		l.leaveDiscover()
		return true
	}
	if a.theater || a.fullScreen() {
		a.liveExitFullScreen()
		return true
	}
	if l.maximizedSlot >= 0 {
		l.maximizedSlot = -1
		l.fullscreenRestoresGrid = false
		return true
	}
	return false
}

func (a *app) liveKeys(c *ui.Context) {
	l := a.ml
	if l == nil || l.inputFocused(c) || c.FocusTakesText() {
		return
	}
	soloKeys := [4]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4}
	for idx, k := range soloKeys {
		slotIdx := idx
		c.OnShortcut(0, k, func() {
			if !c.ShortcutRepeated() {
				a.liveToggleSolo(slotIdx)
			}
		})
	}
	c.OnShortcut(0, ui.KeyM, func() {
		if !c.ShortcutRepeated() && a.livePlaying() {
			a.liveToggleFocusedMute()
		}
	})
	c.OnShortcut(0, ui.KeyR, func() {
		if !c.ShortcutRepeated() {
			a.liveReloadCell(l.focusedSlot)
		}
	})
	c.OnShortcut(0, ui.KeyTab, func() {
		if !c.ShortcutRepeated() {
			vis := l.layout.visibleCount()
			if vis > 1 && l.maximizedSlot < 0 {
				l.focusedSlot = (l.focusedSlot + 1) % vis
			}
		}
	})
	c.OnShortcut(0, ui.KeyF5, func() {
		if !c.ShortcutRepeated() {
			a.liveRefreshStatuses()
		}
	})
	if !a.livePlaying() {
		return
	}
	// X opens or closes 互动 as MyBili's and 红果's side panels do; Enter
	// opens it on the focused cell with the cursor in its 弹幕 box.
	c.OnShortcut(0, ui.KeyX, func() {
		if !c.ShortcutRepeated() {
			l.chatOpen = !l.chatOpen
		}
	})
	c.OnShortcut(0, ui.KeyEnter, func() {
		if c.ShortcutRepeated() {
			return
		}
		l.chatOpen = true
		l.cells[l.focusedPlaySlot()].chatBox.RequestFocus(c)
	})
	c.OnShortcut(0, ui.KeyB, func() {
		if !c.ShortcutRepeated() {
			a.liveToggleCellDanmaku(l.focusedPlaySlot())
		}
	})
	c.OnShortcut(0, ui.KeyD, func() {
		if !c.ShortcutRepeated() {
			a.liveToggleDelayMenu(l.cells[l.focusedPlaySlot()])
		}
	})
	c.OnShortcut(0, ui.KeyP, func() {
		if !c.ShortcutRepeated() {
			a.liveTogglePip(l.focusedPlaySlot())
		}
	})
	c.OnShortcut(0, ui.KeyF, func() {
		if !c.ShortcutRepeated() {
			a.liveToggleFullScreen(l.focusedPlaySlot())
		}
	})
	for _, k := range a.bound(actFullscreen).combos {
		c.OnShortcut(k.mods, k.key, func() {
			if !c.ShortcutRepeated() {
				a.liveToggleFullScreen(l.focusedPlaySlot())
			}
		})
	}
	a.volumeKeys(c, false, func(d float64) { a.liveNudgeCellVolume(l.focusedPlaySlot(), d) })
}

// leaveDiscover goes from 全网搜索's results back to the subscriptions, the
// words typed for it gone, as they would filter the subscriptions to none.
func (l *liveApp) leaveDiscover() {
	l.discoverOpen = false
	l.rawInput = ""
	l.searchQuery = ""
	l.pendingRoomID = ""
	l.inputHint = ""
	l.inputBrowserURL = ""
}

// --- Smart Input & Subscription Store Actions ---

func (l *liveApp) statusKey(ch livepkg.Channel) string {
	if ch.ID != "" {
		return ch.ID
	}
	return string(ch.Platform) + ":" + strings.TrimSpace(ch.RoomID)
}

func (l *liveApp) roomStatus(ch livepkg.Channel) (livepkg.RoomStatus, bool) {
	if l == nil || l.statuses == nil {
		return livepkg.RoomStatus{}, false
	}
	if st, ok := l.statuses[ch.ID]; ok && ch.ID != "" {
		return st, true
	}
	st, ok := l.statuses[string(ch.Platform)+":"+strings.TrimSpace(ch.RoomID)]
	return st, ok
}

func (l *liveApp) service() liveService {
	if l == nil {
		return nil
	}
	if l.svc != nil {
		return l.svc
	}
	if l.hub != nil {
		return l.hub
	}
	return nil
}

// liveWantsStatusPoll: there are subscriptions to check, or a signed-in
// account whose followed rooms on air the list shows.
func (a *app) liveWantsStatusPoll(l *liveApp) bool {
	return l.follows != nil && len(l.follows.List()) > 0 || a.liveLoggedInCount(l) > 0
}

// liveRefreshStatuses checks the subscriptions' rooms and asks each
// signed-in account which rooms it follows are on air (#767).
func (a *app) liveRefreshStatuses() {
	l := a.ensureLive()
	svc := l.service()
	if svc == nil || l.follows == nil || l.checking {
		return
	}
	channels := l.follows.List()
	l.checking = true
	l.checkGen++
	gen := l.checkGen
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	l.checkCancel = cancel

	go func() {
		var res map[string]livepkg.RoomStatus
		var wg sync.WaitGroup
		if len(channels) > 0 {
			wg.Go(func() { res = svc.CheckStatuses(ctx, channels) })
		}
		followed := svc.AccountFollows(ctx)
		wg.Wait()
		cancel()
		a.post(func() {
			if a.ml != l || l.checkGen != gen {
				return
			}
			l.checking = false
			l.checkCancel = nil
			l.lastCheckAt = a.clockNow()
			if l.statuses == nil {
				l.statuses = make(map[string]livepkg.RoomStatus, len(res))
			}
			groups := l.follows.Groups()
			for k, st := range res {
				l.statuses[k] = st
			}
			l.account.update(followed, groups, l.statuses)
			// Enrich unlocked channel remarks and auto-matched groups when fresh metadata arrives.
			for _, ch := range l.follows.List() {
				st, ok := l.roomStatus(ch)
				if !ok {
					continue
				}
				wantName := ""
				if !ch.RemarkLocked && strings.TrimSpace(st.Anchor) != "" {
					defPrefix := livePlatformLabel(ch.Platform) + " " + ch.RoomID
					rawPrefix := string(ch.Platform) + " " + ch.RoomID
					if ch.Name == "" || ch.Name == defPrefix || ch.Name == rawPrefix {
						wantName = strings.TrimSpace(st.Anchor)
					}
				}
				wantGroup := ""
				if !ch.GroupLocked && (st.Category != "" || st.Title != "") {
					if matched := livepkg.MatchGroup(st.Category, st.Title, st.Anchor, groups); matched != "" && matched != ch.Group {
						wantGroup = matched
					}
				}
				if wantName != "" || wantGroup != "" {
					_, _, _ = l.follows.Update(ch.ID, func(c *livepkg.Channel) {
						if wantName != "" {
							c.Name = wantName
						}
						if wantGroup != "" {
							c.Group = wantGroup
						}
					})
				}
			}
		})
	}()
}

func (a *app) liveRunSearch(keyword string) {
	l := a.ensureLive()
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		l.discoverOpen = false
		return
	}
	svc := l.service()
	if svc == nil {
		l.inputHint = "直播服务未就绪"
		return
	}
	l.discoverOpen = true
	l.discoverBusy = true
	l.discoverErr = ""
	l.discoverNeedVerify = false
	l.discoverNeedLogin = false
	if l.discoverKeyword != kw {
		l.discoverVerifiedKw = ""
	}
	l.discoverKeyword = kw
	l.discoverGen++
	gen := l.discoverGen
	plat := l.platformFilter

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
		rooms, err := svc.Search(ctx, kw, plat)
		cancel()
		a.post(func() {
			if a.ml != l || l.discoverGen != gen {
				return
			}
			l.discoverBusy = false
			l.discoverResults = rooms
			l.discoverList = ui.ListState{}

			switch {
			case errors.Is(err, dy.ErrVerify):
				l.discoverNeedVerify = true
				if a.win != nil && l.discoverVerifiedKw != kw {
					l.discoverVerifiedKw = kw
					a.verify(dy.SearchLiveVerifyPath(kw), func() {
						a.liveRunSearch(kw)
					})
				}
			case errors.Is(err, dy.ErrNeedLogin):
				l.discoverNeedLogin = true
			case err != nil && len(rooms) == 0:
				l.discoverErr = tl(err.Error())
			}
		})
	}()
}

func (a *app) liveSubscribeSearchRoom(rm livepkg.SearchRoom) {
	l := a.ensureLive()
	if l.follows == nil || !livepkg.IsLivePlatform(rm.Platform) || strings.TrimSpace(rm.RoomID) == "" {
		return
	}
	groups := l.follows.Groups()
	var selectable []string
	for _, g := range groups {
		if g != "全部" {
			selectable = append(selectable, g)
		}
	}
	grp := livepkg.MatchGroup(rm.Category, rm.Title, rm.Anchor, groups)
	if grp == "" {
		grp = livepkg.FallbackGroup(selectable)
	}
	name := firstNonEmptyStr(rm.Anchor, rm.Title, livePlatformLabel(rm.Platform)+" "+rm.RoomID)
	saved, added, err := l.follows.Add(livepkg.Channel{
		Platform: rm.Platform,
		RoomID:   strings.TrimSpace(rm.RoomID),
		Name:     name,
		Group:    grp,
		URL:      livepkg.CanonicalURL(rm.Platform, rm.RoomID),
	})
	if err != nil {
		a.toast = "订阅失败：" + err.Error()
		return
	}
	if l.statuses == nil {
		l.statuses = map[string]livepkg.RoomStatus{}
	}
	l.statuses[l.statusKey(saved)] = livepkg.RoomStatus{
		RealRoomID: rm.VideoID,
		Platform:   rm.Platform,
		RoomID:     rm.RoomID,
		Title:      rm.Title,
		Anchor:     rm.Anchor,
		Category:   rm.Category,
		Cover:      rm.Cover,
		Avatar:     rm.Avatar,
		State:      rm.State,
		CheckedAt:  a.clockNow(),
	}
	if added {
		a.toast = "已订阅 " + name
	} else {
		a.toast = "已在订阅列表中"
	}
}

func formatLiveViewerCount(online int64, text string) string {
	if s := strings.TrimSpace(text); s != "" {
		return s
	}
	if online <= 0 {
		return ""
	}
	if online >= 10000 {
		return fmt.Sprintf("%.1f万", float64(online)/10000.0)
	}
	return fmt.Sprintf("%d", online)
}

func (a *app) liveSubmitInput() {
	l := a.ensureLive()
	if l.resolving {
		return
	}
	l.inputBrowserURL = ""
	raw := strings.TrimSpace(l.rawInput)
	if raw == "" {
		l.inputHint = "请输入主播/游戏名搜索，或粘贴链接 / 口令"
		return
	}
	fallback := l.inputPlatform
	if fallback == "" {
		fallback = l.platformFilter
	}
	parsed := livepkg.ParseInput(raw, fallback)
	if parsed.OK && livepkg.IsLivePlatform(parsed.Platform) && parsed.Platform != livepkg.PlatformDouyu && parsed.Platform != livepkg.PlatformYouTube {
		a.liveCommitParsedInput(parsed, true)
		return
	}
	if parsed.NeedsPlatform && parsed.RoomID != "" && fallback == "" {
		l.pendingRoomID = parsed.RoomID
		l.inputHint = "点击平台直达房号，或查看下方搜索结果"
		a.liveRunSearch(raw)
		return
	}
	// Plain keywords (not URLs, share short-links, or prefixed room IDs) trigger cross-platform live search!
	if !parsed.OK && !parsed.NeedsShortResolve && !livepkg.IsDirectLinkOrCommand(raw) {
		l.inputHint = ""
		l.pendingRoomID = ""
		a.liveRunSearch(raw)
		return
	}

	svc := l.service()
	if svc == nil {
		if parsed.OK && livepkg.IsLivePlatform(parsed.Platform) {
			a.liveCommitParsedInput(parsed, true)
			return
		}
		l.inputHint = firstNonEmptyStr(parsed.Reason, "直播服务未就绪")
		return
	}

	l.cancelResolve()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	l.resolveCancel = cancel
	l.resolving = true
	gen := l.resolveGen
	l.inputHint = "正在解析直播间链接…"

	go func() {
		resolved, err := svc.ResolveInput(ctx, raw, fallback)
		cancel()
		a.post(func() {
			if a.ml != l || l.resolveGen != gen {
				return
			}
			l.resolving = false
			l.resolveCancel = nil
			if parsed.Platform == livepkg.PlatformYouTube && err != nil {
				l.inputHint = liveYouTubeError(err)
				if errors.Is(err, livepkg.ErrExternalPlayback) {
					l.inputBrowserURL = livepkg.CanonicalURL(parsed.Platform, parsed.RoomID)
				}
				return
			}
			if resolved.OK && livepkg.IsLivePlatform(resolved.Platform) && resolved.RoomID != "" {
				a.liveCommitParsedInput(resolved, true)
				return
			}
			if resolved.NeedsPlatform && resolved.RoomID != "" {
				l.pendingRoomID = resolved.RoomID
				l.inputHint = "纯房号请选择所属直播平台"
				return
			}
			// Fallback to cross-platform keyword search when link parsing finds no room URL.
			l.inputHint = ""
			a.liveRunSearch(raw)
		})
	}()
}

func (a *app) livePickPendingPlatform(p livepkg.Platform) {
	l := a.ensureLive()
	rid := strings.TrimSpace(l.pendingRoomID)
	if rid == "" || !livepkg.IsLivePlatform(p) {
		return
	}
	l.pendingRoomID = ""
	if p == livepkg.PlatformDouyu && l.service() != nil {
		l.rawInput = "douyu:" + rid
		a.liveSubmitInput()
		return
	}
	parsed := livepkg.ParseInput(rid, p)
	if parsed.OK {
		a.liveCommitParsedInput(parsed, true)
	}
}

func (a *app) liveCommitParsedInput(parsed livepkg.ParsedInput, subscribe bool) {
	l := a.ensureLive()
	if !livepkg.IsLivePlatform(parsed.Platform) || strings.TrimSpace(parsed.RoomID) == "" {
		l.inputHint = "暂不支持该链接作为原生直播间打开"
		return
	}
	roomURL := strings.TrimSpace(parsed.URL)
	if roomURL == "" || livepkg.IsDesktopOnly(parsed.Platform) {
		roomURL = livepkg.CanonicalURL(parsed.Platform, parsed.RoomID)
	}

	custom := strings.TrimSpace(l.customName)
	displayName := firstNonEmptyStr(custom, strings.TrimSpace(parsed.SuggestedName), livePlatformLabel(parsed.Platform)+" "+parsed.RoomID)

	groups := l.follows.Groups()
	var selectable []string
	for _, g := range groups {
		if g != "全部" {
			selectable = append(selectable, g)
		}
	}
	fallbackGrp := livepkg.FallbackGroup(selectable)
	isAutoGrp := l.inputGroup == "" || l.inputGroup == liveAutoGroupValue
	chosenGrp := l.inputGroup
	if isAutoGrp {
		chosenGrp = livepkg.MatchGroup(parsed.SuggestedCategory, l.rawInput, displayName, groups)
		if chosenGrp == "" {
			chosenGrp = fallbackGrp
		}
	}

	ch := livepkg.Channel{
		Platform:     parsed.Platform,
		RoomID:       strings.TrimSpace(parsed.RoomID),
		Name:         displayName,
		Group:        chosenGrp,
		URL:          roomURL,
		RemarkLocked: custom != "",
		GroupLocked:  !isAutoGrp,
	}

	if subscribe && l.follows != nil {
		saved, added, err := l.follows.Add(ch)
		if err == nil {
			ch = saved
			if !added {
				l.inputHint = ""
				a.toast = "已在关注列表，已为你切入直播间"
			} else {
				l.inputHint = ""
			}
		}
	}

	l.rawInput = ""
	l.customName = ""
	l.pendingRoomID = ""

	slotIdx := l.targetPlaySlot()
	if parsed.VideoID != "" {
		a.liveOpenVideoInSlot(slotIdx, liveChanDrag{Platform: ch.Platform, RoomID: ch.RoomID, Name: ch.Name, ChanID: ch.ID, VideoID: parsed.VideoID})
	} else {
		a.livePlayChannelInSlot(slotIdx, ch)
	}
	a.liveEnrichSingleChannel(ch)
}

func (l *liveApp) cancelResolve() {
	l.resolveGen++
	l.resolving = false
	if l.resolveCancel != nil {
		l.resolveCancel()
		l.resolveCancel = nil
	}
}

func (l *liveApp) cancelYTEnrichment() {
	if l.ytEnrichCancel != nil {
		l.ytEnrichCancel()
		l.ytEnrichCtx, l.ytEnrichCancel = nil, nil
	}
}

func (a *app) liveEnrichSingleChannel(ch livepkg.Channel) {
	l := a.ml
	svc := l.service()
	if l == nil || svc == nil || !livepkg.IsLivePlatform(ch.Platform) {
		return
	}
	parent := context.Background()
	if ch.Platform == livepkg.PlatformYouTube {
		if l.ytEnrichCtx == nil {
			l.ytEnrichCtx, l.ytEnrichCancel = context.WithCancel(parent)
		}
		parent = l.ytEnrichCtx
	}
	go func() {
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		st, err := svc.CheckStatus(ctx, ch.Platform, ch.RoomID)
		cancel()
		if err != nil {
			return
		}
		a.post(func() {
			if a.ml != l || parent.Err() != nil {
				return
			}
			if l.statuses == nil {
				l.statuses = map[string]livepkg.RoomStatus{}
			}
			l.statuses[l.statusKey(ch)] = st
			if ch.ID == "" || l.follows == nil {
				return
			}
			groups := l.follows.Groups()
			_, _, _ = l.follows.Update(ch.ID, func(c *livepkg.Channel) {
				if !c.RemarkLocked && strings.TrimSpace(st.Anchor) != "" {
					c.Name = strings.TrimSpace(st.Anchor)
				}
				if !c.GroupLocked {
					if matched := livepkg.MatchGroup(st.Category, st.Title, st.Anchor, groups); matched != "" {
						c.Group = matched
					}
				}
			})
		})
	}()
}

// targetPlaySlot is the cell a room picked in the list or the search opens
// in: the focused one, unless it plays and another on the stage is empty,
// which takes it rather than the stream watched being replaced.
func (l *liveApp) targetPlaySlot() int {
	vis := l.layout.visibleCount()
	if l.focusedSlot < 0 || l.focusedSlot >= vis {
		return 0
	}
	if l.cells[l.focusedSlot].hasRoom() {
		for i := range vis {
			if !l.cells[i].hasRoom() {
				return i
			}
		}
	}
	return l.focusedSlot
}

func (a *app) liveSubscribeCell(slotIdx int) {
	l := a.ensureLive()
	if slotIdx < 0 || slotIdx >= len(l.cells) || l.follows == nil {
		return
	}
	cell := l.cells[slotIdx]
	if !cell.hasRoom() {
		return
	}
	groups := l.follows.Groups()
	var selectable []string
	for _, g := range groups {
		if g != "全部" {
			selectable = append(selectable, g)
		}
	}
	grp := livepkg.MatchGroup(cell.category, cell.title, cell.anchor, groups)
	if grp == "" {
		grp = livepkg.FallbackGroup(selectable)
	}
	name := firstNonEmptyStr(cell.anchor, cell.title, livePlatformLabel(cell.platform)+" "+cell.roomID)
	saved, added, err := l.follows.Add(livepkg.Channel{
		Platform: cell.platform,
		RoomID:   cell.roomID,
		Name:     name,
		Group:    grp,
		URL:      livepkg.CanonicalURL(cell.platform, cell.roomID),
	})
	if err != nil {
		a.toast = "订阅失败：" + err.Error()
		return
	}
	cell.channelID = saved.ID
	if added {
		a.toast = "已加入直播订阅"
	} else {
		a.toast = "该主播已在订阅列表中"
	}
}

func (l *liveApp) isChannelSubscribed(p livepkg.Platform, roomID string) (livepkg.Channel, bool) {
	if l == nil || l.follows == nil {
		return livepkg.Channel{}, false
	}
	key := livepkg.ChannelDedupKey(livepkg.Channel{Platform: p, RoomID: roomID})
	for _, ch := range l.follows.List() {
		if livepkg.ChannelDedupKey(ch) == key {
			return ch, true
		}
	}
	return livepkg.Channel{}, false
}

// --- Group Management & Backup Import/Export ---

func (a *app) liveAddCustomGroup(name string) {
	l := a.ensureLive()
	name = strings.TrimSpace(name)
	if name == "" || name == "全部" || l.follows == nil {
		return
	}
	if utf8.RuneCountInString(name) > 12 {
		r := []rune(name)
		name = string(r[:12])
	}
	_ = l.follows.AddGroup(name)
	l.groupFilter = name
}

func (a *app) liveRenameGroup(oldName, newName string) {
	l := a.ensureLive()
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || oldName == "全部" || newName == "" || newName == "全部" || oldName == newName || l.follows == nil {
		return
	}
	_ = l.follows.RenameGroup(oldName, newName)
	if l.groupFilter == oldName {
		l.groupFilter = newName
	}
	if l.inputGroup == oldName {
		l.inputGroup = newName
	}
}

func (a *app) liveDeleteGroup(groupName string) {
	l := a.ensureLive()
	groupName = strings.TrimSpace(groupName)
	if groupName == "" || groupName == "全部" || l.follows == nil {
		return
	}
	_ = l.follows.DeleteGroup(groupName)
	if l.groupFilter == groupName {
		l.groupFilter = "全部"
	}
	if l.inputGroup == groupName {
		l.inputGroup = liveAutoGroupValue
	}
	if l.renamingGroup == groupName {
		l.renamingGroup = ""
	}
}

func (a *app) liveRestoreDefaultGroups() {
	l := a.ensureLive()
	if l.follows == nil {
		return
	}
	if err := l.follows.RestoreDefaultGroups(); err != nil {
		return
	}
	a.toast = "已恢复默认分组"
}

var liveBackupFilters = []mygo.FileFilter{{Name: "MyLive 直播订阅备份", Extensions: []string{"json"}}}

func (a *app) liveExportFollowsDialog() {
	l := a.ensureLive()
	if l.follows == nil {
		return
	}
	data, err := l.follows.ExportBackup()
	if err != nil {
		a.toast = "导出失败：" + err.Error()
		return
	}
	win := a.win
	now := a.clockNow()
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       tl("导出直播订阅"),
			DefaultPath: "MyLive-follows-" + now.Format("20060102-1504") + ".json",
			Filters:     liveBackupFilters,
		})
		if err == nil && dest != "" {
			err = os.WriteFile(dest, data, 0o644)
		}
		a.post(func() {
			switch {
			case err != nil:
				a.toast = "导出失败：" + err.Error()
			case dest != "":
				a.toast = "已导出直播订阅备份"
			}
		})
	}()
}

func (a *app) liveImportFollowsDialog() {
	l := a.ensureLive()
	if l.follows == nil {
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   tl("导入直播订阅"),
			Filters: liveBackupFilters,
		})
		var data []byte
		if err == nil && len(paths) > 0 {
			data, err = os.ReadFile(paths[0])
		}
		a.post(func() {
			if err != nil {
				a.toast = "导入失败：" + err.Error()
				return
			}
			if len(data) == 0 {
				return
			}
			res, ierr := l.follows.ImportBackup(data)
			if ierr != nil {
				a.toast = "导入失败：" + ierr.Error()
				return
			}
			a.toast = fmt.Sprintf("已导入 %d 个直播间（跳过重复 %d 个）", res.Added, res.Skipped)
			a.liveRefreshStatuses()
		})
	}()
}

// --- Subscription Sidebar UI ---

func liveStateRank(st livepkg.LiveState) int {
	switch st {
	case livepkg.StateLive:
		return 0
	case livepkg.StateReplay:
		return 1
	case livepkg.StateUnknown, "":
		return 2
	default:
		return 3
	}
}

func (l *liveApp) filteredChannels() []livepkg.Channel {
	if l == nil || l.follows == nil {
		return nil
	}
	all := append(l.follows.List(), l.accountChannels()...)
	origIdx := make(map[string]int, len(all))
	for i, ch := range all {
		origIdx[ch.ID] = i
	}

	if !l.sortCustom {
		slices.SortStableFunc(all, func(a, b livepkg.Channel) int {
			if a.Pinned != b.Pinned {
				if a.Pinned {
					return -1
				}
				return 1
			}
			stA, _ := l.roomStatus(a)
			stB, _ := l.roomStatus(b)
			rA, rB := liveStateRank(stA.State), liveStateRank(stB.State)
			if rA != rB {
				return rA - rB
			}
			return origIdx[a.ID] - origIdx[b.ID]
		})
	}

	q := strings.ToLower(strings.TrimSpace(l.searchQuery))
	if q == "" && !l.discoverOpen && !livepkg.IsDirectLinkOrCommand(l.rawInput) {
		q = strings.ToLower(strings.TrimSpace(l.rawInput))
	}
	out := make([]livepkg.Channel, 0, len(all))
	for _, ch := range all {
		if !livepkg.IsLivePlatform(ch.Platform) {
			continue
		}
		if l.platformFilter != "" && ch.Platform != l.platformFilter {
			continue
		}
		if l.groupFilter != "" && l.groupFilter != "全部" && ch.Group != l.groupFilter {
			continue
		}
		st, _ := l.roomStatus(ch)
		if l.onlyLive && st.State != livepkg.StateLive && st.State != livepkg.StateReplay {
			continue
		}
		if q != "" {
			match := strings.Contains(strings.ToLower(ch.Name), q) ||
				strings.Contains(strings.ToLower(ch.RoomID), q) ||
				strings.Contains(strings.ToLower(livePlatformLabel(ch.Platform)), q) ||
				strings.Contains(strings.ToLower(st.Title), q) ||
				strings.Contains(strings.ToLower(st.Anchor), q)
			if !match {
				continue
			}
		}
		out = append(out, ch)
	}
	return out
}

func (l *liveApp) liveCounts() (liveNow, total int) {
	if l == nil || l.follows == nil {
		return 0, 0
	}
	for _, ch := range append(l.follows.List(), l.accountChannels()...) {
		if !livepkg.IsLivePlatform(ch.Platform) {
			continue
		}
		total++
		if st, ok := l.roomStatus(ch); ok && (st.State == livepkg.StateLive || st.State == livepkg.StateReplay) {
			liveNow++
		}
	}
	return liveNow, total
}

func (l *liveApp) isChannelPlaying(ch livepkg.Channel) bool {
	if l.findRoomWindow(ch.Platform, ch.RoomID) != nil {
		return true
	}
	vis := l.layout.visibleCount()
	for i := range vis {
		c := l.cells[i]
		if c.hasRoom() && c.platform == ch.Platform && livepkg.SameRoomID(ch.Platform, c.roomID, ch.RoomID) {
			return true
		}
	}
	return false
}

func (a *app) liveSidebar(c *ui.Context, l *liveApp) {
	ui.Column(c.Key("live-sidebar")).Width(288).Shrink(0).Background(pal.raised).Children(func() {
		// 1. Single Unified Live Search / Subscription Filter / Paste Link Bar
		ui.Column(c.Key("live-add-sec")).Padding(10, 10, 8, 10).Gap(6).Children(func() {
			focused := c.Focused(l.inputBox)
			isLink := livepkg.IsDirectLinkOrCommand(l.rawInput)
			ui.Row(c.Key("live-smart-bar")).Height(34).Padding(0, 4, 0, 10).Gap(6).Radius(8).AlignItems(ui.Center).
				Background(onOff(focused, pal.searchFocus, pal.searchTint)).
				Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
				ui.Icon(c, onOff(isLink, iconLink, iconSearch)).Size(13, 13).TextColor(pal.faint)
				in := ui.TextInputBase(c.Key("live-smart-input"), &l.rawInput).Bind(&l.inputBox).Grow(1).MinWidth(0).
					Placeholder(tl("搜全网直播 / 筛订阅 / 粘贴链接")).FontSize(12).Label(tl("智能直播间输入框"))
				if in.Changed() {
					l.cancelResolve()
					l.pendingRoomID = ""
					l.inputHint = ""
					l.inputBrowserURL = ""
					if strings.TrimSpace(l.rawInput) == "" {
						l.discoverOpen = false
					}
				}
				if in.Submitted() {
					a.liveSubmitInput()
				}
				if l.rawInput != "" {
					if iconButton(c.Key("live-smart-clear"), iconClose, 11, pal.muted, "清空输入").Clicked() {
						l.cancelResolve()
						l.rawInput = ""
						l.searchQuery = ""
						l.discoverOpen = false
						l.pendingRoomID = ""
						l.inputHint = ""
						l.inputBrowserURL = ""
					}
				}

				busy := l.resolving || l.discoverBusy
				goBtn := ui.ButtonBase(c.Key("live-smart-submit")).Height(26).PaddingX(8).Radius(6).Center().
					FocusRing(false).Disabled(busy).Label(tl("添加并观看")).
					Tooltip(tl(onOff(isLink, "解析并打开直播间", "搜索全平台直播或打开链接"))).
					Background(onOff(busy, pal.accent.Alpha(0.5), pal.accent))
				goBtn.Children(func() {
					ui.Icon(c, onOff(busy, iconRefresh, onOff(isLink, iconPlus, iconSearch))).Size(13, 13).TextColor(white)
				})
				if goBtn.Clicked() {
					a.liveSubmitInput()
				}
			})

			if l.pendingRoomID != "" {
				ui.Row(c.Key("live-pending-plat")).Gap(4).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, tl("选择平台：")).FontSize(11.5).TextColor(pal.muted)
					for _, p := range livePlatforms {
						plat := p
						liveFilterChip(c, "pick-plat:"+string(plat), livePlatformLogo(plat), livePlatformLabel(plat), false, livePlatformColor(plat), func() {
							a.livePickPendingPlatform(plat)
						})
					}
				})
			}

			if l.inputHint != "" {
				ui.Text(c, tl(l.inputHint)).FontSize(11.5).TextColor(pal.accent).MaxLines(2)
			}
			if l.inputBrowserURL != "" {
				ui.Row(c).Gap(6).Wrap().Children(func() {
					if ui.Button(c.Key("live-input-retry"), tl("重新解析")).Clicked() {
						a.liveSubmitInput()
					}
					if ui.Button(c.Key("live-input-browser"), tl("在浏览器中观看")).Clicked() {
						if err := openExternalBrowser(l.inputBrowserURL); err != nil {
							a.toast = "无法打开浏览器"
						}
					}
				})
			}
		})

		ui.Box(c).Height(1).Background(pal.hairline)

		// 2. Single Filter Bar: Official Platform Pills + Group Pills
		ui.Column(c.Key("live-filter-sec")).Padding(8, 10).Gap(7).Children(func() {
			ui.Row(c.Key("live-plat-pills")).Gap(3.5).Wrap().Children(func() {
				liveFilterChip(c, "pf:all", nil, "全部", l.platformFilter == "", pal.accent, func() {
					l.platformFilter = ""
					if l.discoverOpen && l.discoverKeyword != "" {
						a.liveRunSearch(l.discoverKeyword)
					}
				})
				for _, p := range liveFilterPlatforms {
					plat := p
					liveFilterChip(c, "pf:"+string(plat), livePlatformLogo(plat), livePlatformLabel(plat), l.platformFilter == plat, livePlatformColor(plat), func() {
						l.platformFilter = plat
						if l.discoverOpen && l.discoverKeyword != "" {
							a.liveRunSearch(l.discoverKeyword)
						}
					})
				}
			})

			if l.discoverOpen {
				ui.Row(c.Key("live-discover-bar")).Height(26).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Icon(c, iconSearch).Size(12, 12).TextColor(pal.accent)
					rawText(c, l.discoverKeyword).FontSize(12).FontWeight(600).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					backBtn := ui.ButtonBase(c.Key("live-discover-close")).Row().Height(24).PaddingX(8).Gap(4).Radius(6).
						AlignItems(ui.Center).FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).
						Label(tl("返回订阅"))
					if backBtn.Hovered() {
						backBtn.Background(pal.pillHoverBg)
					}
					backBtn.Children(func() {
						ui.Text(c, tl("返回订阅")).FontSize(11.5).TextColor(pal.text).SingleLine()
					})
					if backBtn.Clicked() {
						l.leaveDiscover()
					}
				})
				return
			}

			// Compact single-row Group pills + group add/rename/delete/restore
			groups := l.follows.Groups()
			hasHiddenDefaults := len(l.follows.HiddenDefaultGroups()) > 0
			ui.Row(c.Key("live-group-pills")).Gap(3.5).Wrap().AlignItems(ui.Center).Children(func() {
				for _, g := range groups {
					grp := g
					if l.renamingGroup == grp && grp != "全部" {
						ui.Row(c.Key("grp-ren:"+grp)).Width(88).Height(22).PaddingX(6).Radius(5).AlignItems(ui.Center).
							Background(pal.searchFocus).Border(1, pal.focusBorder).Children(func() {
							in := ui.TextInputBase(c.Key("grp-ren-in:"+grp), &l.renameGroupValue).Bind(&l.renameGroupBox).
								Grow(1).MinWidth(0).FontSize(11).Label(tl("重命名分组"))
							if in.Submitted() {
								a.liveRenameGroup(grp, l.renameGroupValue)
								l.renamingGroup = ""
							}
						})
						continue
					}
					active := l.groupFilter == grp || (l.groupFilter == "" && grp == "全部")
					editable := grp != "全部"
					ui.Row(c.Key("grp-pill:"+grp)).Height(22).Padding(0, onOff(editable && active, float32(4), 6.5), 0, 6.5).Gap(2.5).
						Radius(11).AlignItems(ui.Center).
						Background(onOff(active, pal.accent.Alpha(0.16), pal.pillBg)).
						Border(1, onOff(active, pal.accent.Alpha(0.55), pal.pillBorder)).Children(func() {
						btn := ui.ButtonBase(c.Key("grp-sel:" + grp)).Height(20).Center().FocusRing(false).Label(tl(grp))
						if editable || hasHiddenDefaults {
							btn.ContextMenu(func(m *ui.Menu) {
								if editable {
									if m.Item(tl("重命名分组")).Chosen() {
										l.renamingGroup = grp
										l.renameGroupValue = grp
									}
									if m.Item(tl("删除分组")).Chosen() {
										a.liveDeleteGroup(grp)
									}
								}
								if hasHiddenDefaults {
									if editable {
										m.Separator()
									}
									if m.Item(tl("恢复默认分组")).Chosen() {
										a.liveRestoreDefaultGroups()
									}
								}
							})
						}
						btn.Children(func() {
							ui.Text(c, tl(grp)).FontSize(11).FontWeight(onOff(active, 600, 500)).
								TextColor(onOff(active, pal.accent, pal.text)).SingleLine()
						})
						if btn.Clicked() {
							l.groupFilter = grp
						}
						if editable && active {
							renBtn := ui.ButtonBase(c.Key("grp-edit:"+grp)).Size(14, 14).Radius(7).Center().FocusRing(false).Label(tl("重命名分组"))
							renBtn.Children(func() {
								ui.Icon(c, iconLiveEdit).Size(9.5, 9.5).TextColor(pal.muted)
							})
							if renBtn.Clicked() {
								l.renamingGroup = grp
								l.renameGroupValue = grp
							}
							a.liveConfirmBtn(c, l, "grp-del:"+grp, iconClose, 14, "删除分组", func() { a.liveDeleteGroup(grp) })
						}
					})
				}

				if l.addingGroup {
					ui.Row(c.Key("grp-add-box")).Width(90).Height(22).PaddingX(6).Radius(5).AlignItems(ui.Center).
						Background(pal.searchFocus).Border(1, pal.accent).Children(func() {
						in := ui.TextInputBase(c.Key("grp-add-in"), &l.newGroupName).Bind(&l.newGroupBox).
							Grow(1).MinWidth(0).Placeholder(tl("新分组")).FontSize(11.5).Label(tl("新建分组名称"))
						if in.Submitted() {
							a.liveAddCustomGroup(l.newGroupName)
							l.newGroupName = ""
							l.addingGroup = false
						}
					})
				} else {
					addGrpBtn := ui.ButtonBase(c.Key("grp-add-btn")).Size(22, 22).Radius(11).Center().FocusRing(false).
						Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("新建分组")).Tooltip(tl("新建自定义分组"))
					addGrpBtn.Children(func() {
						ui.Icon(c, iconPlus).Size(10, 10).TextColor(pal.muted)
					})
					if addGrpBtn.Clicked() {
						l.addingGroup = true
						l.newGroupName = ""
					}
					if hasHiddenDefaults {
						rstBtn := ui.ButtonBase(c.Key("grp-restore-btn")).Height(22).PaddingX(7).Radius(11).Center().FocusRing(false).
							Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("恢复默认分组")).Tooltip(tl("恢复已删除的默认分组"))
						rstBtn.Children(func() {
							ui.Text(c, tl("恢复默认分组")).FontSize(10.5).TextColor(pal.muted).SingleLine()
						})
						if rstBtn.Clicked() {
							a.liveRestoreDefaultGroups()
						}
					}
				}
			})

			// Live status count + Only-Live toggle + Sort toggle + Refresh button
			liveNow, total := l.liveCounts()
			ui.Row(c.Key("live-status-toolbar")).Gap(6).AlignItems(ui.Center).Children(func() {
				onlyBtn := ui.ButtonBase(c.Key("live-only-toggle")).Row().Height(24).PaddingX(8).Gap(5).Radius(12).
					AlignItems(ui.Center).FocusRing(false).
					Background(onOff(l.onlyLive, ui.Hex("#10b981").Alpha(0.16), pal.pillBg)).
					Border(1, onOff(l.onlyLive, ui.Hex("#10b981").Alpha(0.55), pal.pillBorder)).
					Label(tl("仅看开播"))
				onlyBtn.Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(onOff(liveNow > 0, ui.Hex("#10b981"), pal.faint))
					ui.Text(c, tl(fmt.Sprintf("开播 %d/%d", liveNow, total))).FontSize(11.5).FontWeight(600).
						TextColor(onOff(l.onlyLive, ui.Hex("#10b981"), pal.text)).SingleLine()
					if l.onlyLive {
						ui.Text(c, tl("仅看开播")).FontSize(10.5).FontWeight(600).TextColor(ui.Hex("#10b981")).SingleLine()
					}
				})
				if onlyBtn.Clicked() {
					l.onlyLive = !l.onlyLive
				}

				ui.Spacer(c)

				sortLabel := onOff(l.sortCustom, "自定义", "开播序")
				sortBtn := ui.ButtonBase(c.Key("live-sort-toggle")).Height(24).PaddingX(8).Radius(6).Center().
					FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).
					Label(tl(sortLabel)).Tooltip(tl("切换开播优先排序或自定义固定排序"))
				sortBtn.Children(func() {
					ui.Text(c, tl(sortLabel)).FontSize(11.5).FontWeight(500).TextColor(pal.text).SingleLine()
				})
				if sortBtn.Clicked() {
					l.sortCustom = !l.sortCustom
				}

				refBtn := ui.ButtonBase(c.Key("live-refresh-btn")).Size(24, 24).Radius(6).Center().
					FocusRing(false).Disabled(l.checking).Background(pal.pillBg).Border(1, pal.pillBorder).
					Label(tl("刷新开播状态")).Tooltip(tl("刷新订阅的开播状态，并读取已登录账号关注的开播主播 (F5)"))
				refBtn.Children(func() {
					ui.Icon(c, iconRefresh).Size(12, 12).TextColor(onOff(l.checking, pal.accent, pal.muted))
				})
				if refBtn.Clicked() {
					a.liveRefreshStatuses()
				}

				popBtn := ui.ButtonBase(c.Key("live-popout-win")).Row().Height(24).PaddingX(7).Gap(4).Radius(6).Shrink(1).MinWidth(26).
					AlignItems(ui.Center).FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).
					Label(tl("弹出副窗")).Tooltip(tl("弹出到副屏独立窗口（主窗口可全屏刷抖音 / B站）"))
				if popBtn.Hovered() {
					popBtn.Background(pal.pillHoverBg)
				}
				popBtn.Children(func() {
					ui.Icon(c, iconExternalWindow).Size(11.5, 11.5).TextColor(pal.accent)
					ui.Text(c, tl("弹出副窗")).FontSize(11).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
				})
				if popBtn.Clicked() {
					a.openSplitWindow(modeLive)
				}
			})
		})

		ui.Box(c).Height(1).Background(pal.hairline)

		// 3. Scrollable Shelf: Live Cross-Platform Search Results OR Followed Channels
		if l.discoverOpen {
			a.liveDiscoverShelf(c, l)
		} else {
			a.liveAccountNotices(c, l)
			channels := l.filteredChannels()
			if len(channels) == 0 {
				ui.Column(c.Key("live-chan-empty")).Grow(1).Center().Padding(20).Gap(8).Children(func() {
					activeFilterKw := strings.TrimSpace(l.searchQuery)
					if activeFilterKw == "" && !livepkg.IsDirectLinkOrCommand(l.rawInput) {
						activeFilterKw = strings.TrimSpace(l.rawInput)
					}
					emptyTitle, emptySub := a.liveEmptyFollowsText(l)
					if title, sub, ok := a.liveYouTubeEmptyFollowsText(l, activeFilterKw); ok {
						emptyTitle, emptySub = title, sub
					} else if l.onlyLive {
						emptyTitle = "暂无正在开播的主播"
						emptySub = "点击上方「仅看开播」可查看全部已关注主播"
					} else if activeFilterKw != "" || l.platformFilter != "" || (l.groupFilter != "" && l.groupFilter != "全部") {
						emptyTitle = "没有匹配的订阅直播间"
						emptySub = "按回车搜索直播，或粘贴频道链接"
					}
					ui.Text(c, tl(emptyTitle)).FontSize(13.5).FontWeight(600).TextColor(pal.muted).TextAlign(ui.Center)
					ui.Text(c, tl(emptySub)).FontSize(12).TextColor(pal.faint).TextAlign(ui.Center).MaxLines(3)
					if activeFilterKw != "" {
						if ui.Button(c.Key("live-empty-search-all"), tl("搜索全网直播")).Clicked() {
							a.liveRunSearch(activeFilterKw)
						}
					}
				})
			} else {
				l.channelList.KeepOffset = true
				l.channelList.Key = func(row int) any {
					if row >= 0 && row < len(channels) {
						return channels[row].ID
					}
					return row
				}
				ui.List(c.Key("live-chan-list"), &l.channelList, len(channels), func(row int) {
					a.liveChannelRow(c, l, channels[row])
				}).Grow(1).Padding(6, 8)
			}
		}

		ui.Box(c).Height(1).Background(pal.hairline)

		// 4. Sidebar Footer: JSON Import/Export & Account Login Shortcut
		ui.Row(c.Key("live-sidebar-foot")).Height(38).PaddingX(12).Gap(6).AlignItems(ui.Center).Children(func() {
			impBtn := ui.ButtonBase(c.Key("live-import-btn")).Height(26).PaddingX(9).Radius(6).Center().
				FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("导入订阅"))
			impBtn.Children(func() {
				ui.Text(c, tl("导入订阅")).FontSize(11.5).TextColor(pal.text).SingleLine()
			})
			if impBtn.Clicked() {
				a.liveImportFollowsDialog()
			}

			expBtn := ui.ButtonBase(c.Key("live-export-btn")).Height(26).PaddingX(9).Radius(6).Center().
				FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("导出订阅"))
			expBtn.Children(func() {
				ui.Text(c, tl("导出订阅")).FontSize(11.5).TextColor(pal.text).SingleLine()
			})
			if expBtn.Clicked() {
				a.liveExportFollowsDialog()
			}

			ui.Spacer(c)

			loggedCnt := a.liveLoggedInCount(l)
			accBtn := ui.ButtonBase(c.Key("live-foot-auth")).Height(26).PaddingX(9).Gap(4).Radius(6).
				AlignItems(ui.Center).FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).
				Label(tl("平台账号"))
			accBtn.Children(func() {
				ui.Icon(c, iconUser).Size(12, 12).TextColor(onOff(loggedCnt > 0, pal.accent, pal.muted))
				ui.Text(c, tl(fmt.Sprintf("账号 %d/%d", loggedCnt, len(liveAccountPlatforms)))).FontSize(11.5).FontWeight(500).TextColor(pal.text).SingleLine()
			})
			if accBtn.Clicked() {
				a.liveOpenAuthDialog(a.liveAuthTarget(l))
			}
		})
	})
}

func livePlatformIconTile(c *ui.Context, p livepkg.Platform, isLive bool) {
	ui.Box(c).Size(28, 28).Shrink(0).Tooltip(tl(livePlatformLabel(p))).Children(func() {
		ui.Image(c, livePlatformLogo(p)).Size(28, 28).Fit(ui.Contain).Opacity(onOff(isLive, float32(1), 0.72))
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(6.3).
			Border(1, ui.RGBA(255, 255, 255, 0.14)).PassThrough()
		if isLive {
			ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(8, 8).Radius(4).
				Background(ui.Hex("#10b981")).Border(1.5, pal.raised)
		}
	})
}

func (a *app) liveDiscoverDouyinNotice(c *ui.Context, l *liveApp) {
	if !l.discoverNeedVerify && !l.discoverNeedLogin {
		return
	}
	ui.Row(c.Key("live-disc-dy-notice")).Margin(6, 8, 0, 8).Padding(7, 9).Gap(7).Radius(8).
		AlignItems(ui.Center).Background(pal.bg.Alpha(0.55)).Border(1, pal.cardBorder).Children(func() {
		livePlatformBadge(c, livepkg.PlatformDouyin, 18)
		msg := onOff(l.discoverNeedVerify, "抖音搜索需完成安全验证", "登录抖音账号后可搜索抖音直播间")
		ui.Text(c, tl(msg)).FontSize(11.5).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0)
		actLbl := onOff(l.discoverNeedVerify, "立即验证", "扫码登录")
		actBtn := ui.ButtonBase(c.Key("live-disc-dy-act")).Height(24).PaddingX(8).Radius(6).Center().
			Shrink(0).FocusRing(false).Background(pal.accent.Alpha(0.18)).Border(1, pal.accent.Alpha(0.5)).
			Label(tl(actLbl))
		actBtn.Children(func() {
			ui.Text(c, tl(actLbl)).FontSize(11).FontWeight(600).TextColor(pal.accent).SingleLine()
		})
		if actBtn.Clicked() {
			kw := l.discoverKeyword
			if l.discoverNeedVerify {
				a.verify(dy.SearchLiveVerifyPath(kw), func() {
					a.liveRunSearch(kw)
				})
			} else {
				a.liveOpenAuthDialog(livepkg.PlatformDouyin)
			}
		}
	})
}

func (a *app) liveDiscoverShelf(c *ui.Context, l *liveApp) {
	if l.discoverBusy {
		ui.Column(c.Key("live-disc-loading")).Grow(1).Center().Padding(20).Gap(8).Children(func() {
			ui.Spinner(c).Size(22, 22).TextColor(pal.accent).Label(tl("正在搜索直播间"))
			ui.Text(c, tl("正在搜索直播…")).FontSize(12).TextColor(pal.muted)
		})
		return
	}
	a.liveDiscoverDouyinNotice(c, l)
	if len(l.discoverResults) == 0 {
		ui.Column(c.Key("live-disc-empty")).Grow(1).Center().Padding(20).Gap(6).Children(func() {
			ui.Text(c, tl("未找到相关直播间")).FontSize(13.5).FontWeight(600).TextColor(pal.muted)
			msg := "尝试换个关键词，或切换上方平台筛选"
			if l.discoverErr != "" {
				msg = l.discoverErr
			}
			rawText(c, msg).FontSize(12).TextColor(pal.faint).TextAlign(ui.Center).MaxLines(3)
		})
		return
	}

	items := l.discoverResults
	l.discoverList.KeepOffset = true
	l.discoverList.Key = func(row int) any {
		if row >= 0 && row < len(items) {
			return liveSearchKey(items[row])
		}
		return row
	}
	ui.List(c.Key("live-disc-list"), &l.discoverList, len(items), func(row int) {
		a.liveDiscoverRow(c, l, items[row])
	}).Grow(1).Padding(6, 8)
}

func (a *app) liveRoomMenu(room liveChanDrag) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if a.browser.on && livepkg.IsLivePlatform(room.Platform) && strings.TrimSpace(room.RoomID) != "" {
			a.browserAddTabMenuItems(m, func(bg bool) {
				a.browserOpenLiveRoomTab(room, bg)
			})
			m.Separator()
		}
		if m.Item(tl("独立窗口打开")).Chosen() {
			a.liveOpenVideoInWindow(room)
		}
	}
}

func (a *app) liveDiscoverRow(c *ui.Context, l *liveApp, rm livepkg.SearchRoom) {
	isLive := rm.State == livepkg.StateLive || rm.State == livepkg.StateReplay
	playing := l.isChannelPlaying(livepkg.Channel{Platform: rm.Platform, RoomID: rm.RoomID})
	if rm.Platform == livepkg.PlatformYouTube && rm.VideoID != "" {
		playing = false
		target := liveChanDrag{Platform: rm.Platform, RoomID: rm.RoomID, VideoID: rm.VideoID}
		for _, cell := range l.cells {
			playing = playing || cell.matchesBroadcast(target)
		}
		for _, win := range l.windows {
			playing = playing || win.cell.matchesBroadcast(target)
		}
	}
	subChan, subbed := l.isChannelSubscribed(rm.Platform, rm.RoomID)
	key := "disc:" + liveSearchKey(rm)

	dragPayload := liveChanDrag{
		Platform: rm.Platform,
		RoomID:   rm.RoomID,
		VideoID:  rm.VideoID,
		Name:     firstNonEmptyStr(rm.Anchor, rm.Title),
		Title:    rm.Title,
		Cover:    rm.Cover,
		ChanID:   subChan.ID,
	}

	row := ui.Row(c.Key(key)).Height(54).Margin(2, 0).Padding(0, 8).Gap(8).Radius(9).AlignItems(ui.Center).
		Border(1, onOff(playing, pal.cardBorder, pal.hairline))
	hovered := row.Hovered()
	switch {
	case hovered:
		row.Background(pal.hover)
	case playing:
		row.Background(onOff(pal.dark, ui.RGBA(255, 255, 255, 0.055), ui.RGBA(15, 23, 42, 0.045)))
	default:
		row.Background(pal.bg.Alpha(0.32))
	}

	row.Children(func() {
		openInTab := func(bg bool) { a.browserOpenLiveRoomTab(dragPayload, bg) }
		openBtn := ui.ButtonBase(c.Key(key + ":open")).Row().Grow(1).MinWidth(0).Height(46).Gap(9).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
			Label(rawStr(firstNonEmptyStr(rm.Anchor, rm.Title))).
			Tooltip(tl("点击观看，或直接拖入右侧画面分区")).
			Drag(dragPayload).ContextMenu(a.liveRoomMenu(dragPayload))
		a.browserCardInput(openBtn, openInTab)
		openBtn.Children(func() {
			livePlatformIconTile(c, rm.Platform, isLive)

			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					rawText(c, firstNonEmptyStr(rm.Anchor, rm.Title)).FontSize(12.5).FontWeight(600).
						TextColor(onOff(isLive || playing, pal.strong, pal.muted)).
						SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if heat := formatLiveViewerCount(rm.Online, rm.OnlineText); heat != "" && isLive {
						rawText(c, heat).FontSize(10.5).TextColor(pal.faint).SingleLine()
					} else if !isLive {
						ui.Text(c, tl("未开播")).FontSize(10.5).TextColor(pal.faint).SingleLine()
					}
				})
				meta := strings.TrimSpace(rm.Title)
				if rm.Category != "" && meta != "" && meta != rm.Category {
					meta = rm.Category + " · " + meta
				} else if meta == "" {
					meta = firstNonEmptyStr(rm.Category, "#"+rm.RoomID)
				}
				rawText(c, meta).FontSize(11).TextColor(pal.muted).SingleLine()
			})
		})
		if openBtn.Clicked() && !a.browserHandleCardClick(openBtn, openInTab) {
			a.liveOpenVideoInSlot(l.targetPlaySlot(), dragPayload)
		}

		subBtn := ui.ButtonBase(c.Key(key+":sub")).Size(26, 26).Radius(7).Center().Shrink(0).
			FocusRing(false).
			Background(onOff(subbed, pal.accent.Alpha(0.16), pal.pillBg)).
			Border(1, onOff(subbed, pal.accent.Alpha(0.45), pal.pillBorder)).
			Label(tl(onOff(subbed, "已订阅", "订阅主播"))).
			Tooltip(tl(onOff(subbed, "已在订阅列表", "加入订阅列表")))
		if !subbed && subBtn.Hovered() {
			subBtn.Background(pal.pillHoverBg)
		}
		subBtn.Children(func() {
			ui.Icon(c, onOff(subbed, iconLiveCheck, iconPlus)).Size(12, 12).
				TextColor(onOff(subbed, pal.accent, pal.text))
		})
		if subBtn.Clicked() && !subbed {
			a.liveSubscribeSearchRoom(rm)
		}
	})
}

func (a *app) liveChannelRow(c *ui.Context, l *liveApp, ch livepkg.Channel) {
	st, _ := l.roomStatus(ch)
	playing := l.isChannelPlaying(ch)
	isLive := st.State == livepkg.StateLive
	isReplay := st.State == livepkg.StateReplay

	if l.editingChanID == ch.ID {
		ui.Column(c.Key("chan-edit:"+ch.ID)).Margin(2, 0).Padding(8, 10).Gap(7).Radius(9).
			Background(pal.popover).Border(1, pal.cardBorder).Children(func() {
			ui.Row(c).Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
				livePlatformBadge(c, ch.Platform, 22)
				inFocused := c.Focused(l.editingChanBox)
				ui.Row(c).Grow(1).MinWidth(0).Height(28).PaddingX(8).Radius(6).AlignItems(ui.Center).
					Background(onOff(inFocused, pal.searchFocus, pal.searchTint)).
					Border(1, onOff(inFocused, pal.focusBorder, pal.searchBorder)).Children(func() {
					in := ui.TextInputBase(c.Key("chan-edit-in:"+ch.ID), &l.editingChanName).Bind(&l.editingChanBox).
						Grow(1).MinWidth(0).Placeholder(tl("主播备注名")).FontSize(12).Label(tl("编辑主播备注"))
					if in.Submitted() {
						a.liveSaveChannelEdit(l, ch.ID)
					}
				})
			})
			ui.Row(c).Height(26).Gap(5).AlignItems(ui.Center).Children(func() {
				var grps []string
				for _, g := range l.follows.Groups() {
					if g != "全部" {
						grps = append(grps, g)
					}
				}
				if len(grps) == 0 {
					grps = []string{"综合"}
				}
				trSelect(c.Key("chan-edit-grp:"+ch.ID), &l.editingChanGroup, grps).Width(104).Shrink(1).MinWidth(0).Height(26).FontSize(11.5)
				ui.Spacer(c)

				cancelBtn := ui.ButtonBase(c.Key("chan-edit-cancel:"+ch.ID)).Height(26).PaddingX(10).Radius(6).Center().
					Shrink(0).FocusRing(false).Background(pal.pillBg).Border(1, pal.pillBorder).Label(tl("取消"))
				if cancelBtn.Hovered() {
					cancelBtn.Background(pal.pillHoverBg)
				}
				cancelBtn.Children(func() {
					ui.Text(c, tl("取消")).FontSize(11.5).TextColor(pal.text).SingleLine()
				})
				if cancelBtn.Clicked() {
					l.editingChanID = ""
				}

				saveBtn := ui.ButtonBase(c.Key("chan-edit-save:" + ch.ID)).Height(26).PaddingX(11).Radius(6).Center().
					Shrink(0).FocusRing(false).Background(pal.accent).Label(tl("保存"))
				saveBtn.Children(func() {
					ui.Text(c, tl("保存")).FontSize(11.5).FontWeight(600).TextColor(white).SingleLine()
				})
				if saveBtn.Clicked() {
					a.liveSaveChannelEdit(l, ch.ID)
				}
			})
		})
		return
	}

	dragPayload := l.channelDrag(ch)

	// Strictly fixed 52px single-row geometry: zero height change on hover eliminates vertical list jitter.
	wrap := ui.Row(c.Key("chan-card:"+ch.ID)).Height(52).Margin(2, 0).Padding(0, 8).Gap(6).Radius(9).
		AlignItems(ui.Center).Border(1, onOff(playing, pal.cardBorder, pal.hairline))
	hovered := wrap.Hovered()
	switch {
	case hovered:
		wrap.Background(pal.hover)
	case playing:
		wrap.Background(onOff(pal.dark, ui.RGBA(255, 255, 255, 0.055), ui.RGBA(15, 23, 42, 0.045)))
	default:
		wrap.Background(pal.bg.Alpha(0.32))
	}

	wrap.Children(func() {
		openInTab := func(bg bool) { a.browserOpenLiveRoomTab(dragPayload, bg) }
		mainBtn := ui.ButtonBase(c.Key("chan-open:" + ch.ID)).Row().Grow(1).MinWidth(0).Height(46).Gap(9).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).
			Label(rawStr(ch.Name)).
			Tooltip(tl("点击切换，或拖动到右侧画面自动分屏")).
			Drag(dragPayload).ContextMenu(a.liveRoomMenu(dragPayload))
		a.browserCardInput(mainBtn, openInTab)
		mainBtn.Children(func() {
			livePlatformIconTile(c, ch.Platform, isLive)

			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					if ch.Pinned {
						ui.Icon(c, iconPinFilled).Size(10, 10).TextColor(pal.accent)
					}
					rawText(c, ch.Name).FontSize(12.5).FontWeight(600).
						TextColor(onOff(st.State == livepkg.StateOffline && !playing, pal.muted, pal.strong)).
						SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
				sub := strings.TrimSpace(st.Title)
				if sub == "" {
					sub = "#" + ch.RoomID
				}
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					if ch.FromAccount {
						ui.Text(c, tl("账号关注")).FontSize(10.5).FontWeight(600).TextColor(pal.accent).SingleLine().Shrink(0)
						ui.Text(c, "·").FontSize(10.5).TextColor(pal.faint)
					} else if ch.Group != "" && ch.Group != "全部" {
						ui.Text(c, tl(ch.Group)).FontSize(10.5).TextColor(pal.faint).SingleLine()
						ui.Text(c, "·").FontSize(10.5).TextColor(pal.faint)
					}
					rawText(c, sub).FontSize(11).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
			})
		})
		if mainBtn.Clicked() && !a.browserHandleCardClick(mainBtn, openInTab) {
			a.livePlayChannelInSlot(l.targetPlaySlot(), ch)
		}

		if hovered && ch.FromAccount {
			liveIconActionBtn(c, "chan-sub:"+ch.ID, iconPlus, "订阅到本地列表", false, func() {
				a.liveSubscribeSearchRoom(livepkg.SearchRoom{Platform: ch.Platform, RoomID: ch.RoomID,
					Title: st.Title, Anchor: st.Anchor, Category: st.Category, Cover: st.Cover, Avatar: st.Avatar, State: st.State})
			})
		} else if hovered {
			ui.Row(c.Key("chan-acts:" + ch.ID)).Gap(2).Shrink(0).AlignItems(ui.Center).Children(func() {
				pinLbl := onOff(ch.Pinned, "取消置顶", "置顶")
				if liveIconActionBtn(c, "chan-pin:"+ch.ID, onOff(ch.Pinned, iconPinFilled, iconPin), pinLbl, ch.Pinned, func() {
					_, _, _ = l.follows.Update(ch.ID, func(x *livepkg.Channel) { x.Pinned = !x.Pinned })
				}) {
					return
				}
				if liveIconActionBtn(c, "chan-ren:"+ch.ID, iconLiveEdit, "编辑", false, func() {
					l.editingChanID = ch.ID
					l.editingChanName = ch.Name
					l.editingChanGroup = firstNonEmptyStr(ch.Group, "综合")
				}) {
					return
				}
				a.liveConfirmBtn(c, l, "chan-del:"+ch.ID, iconLiveTrash, 24, "删除", func() {
					_, _ = l.follows.Remove(ch.ID)
				})
			})
		} else {
			switch {
			case playing:
				ui.Text(c, tl("播放中")).FontSize(10.5).FontWeight(600).TextColor(pal.accent).SingleLine().Shrink(0)
			case isLive:
				ui.Text(c, tl("直播中")).FontSize(10.5).FontWeight(500).TextColor(ui.Hex("#10b981")).SingleLine().Shrink(0)
			case isReplay:
				ui.Text(c, tl("轮播")).FontSize(10.5).FontWeight(500).TextColor(ui.Hex("#f59e0b")).SingleLine().Shrink(0)
			case st.State == livepkg.StateOffline:
				ui.Text(c, tl("未开播")).FontSize(10.5).TextColor(pal.faint).SingleLine().Shrink(0)
			}
		}
	})
}

func (a *app) liveSaveChannelEdit(l *liveApp, id string) {
	name := strings.TrimSpace(l.editingChanName)
	grp := strings.TrimSpace(l.editingChanGroup)
	if name != "" && l.follows != nil {
		_, _, _ = l.follows.Update(id, func(c *livepkg.Channel) {
			c.Name = name
			c.RemarkLocked = true
			if grp != "" {
				c.Group = grp
				c.GroupLocked = true
			}
		})
	}
	l.editingChanID = ""
}

func liveFilterChip(c *ui.Context, key string, logo *ui.Bitmap, label string, active bool, accent ui.Color, onClick func()) {
	b := ui.ButtonBase(c.Key(key)).Row().Height(22).PaddingX(5.5).Gap(3.5).Radius(11).AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	switch {
	case active:
		b.Background(accent.Alpha(0.18)).Border(1, accent.Alpha(0.55))
	case b.Hovered():
		b.Background(pal.pillHoverBg).Border(1, pal.pillBorder)
	default:
		b.Background(pal.pillBg).Border(1, pal.pillBorder)
	}
	b.Children(func() {
		if logo != nil {
			ui.Image(c, logo).Size(13, 13).Fit(ui.Contain)
		}
		ui.Text(c, tl(label)).FontSize(11).FontWeight(onOff(active, 600, 500)).
			TextColor(onOff(active, accent, pal.text)).SingleLine()
	})
	if b.Clicked() {
		onClick()
	}
}

// liveConfirmFor is how long a delete asked once waits for its second click.
const liveConfirmFor = 3 * time.Second

// liveConfirmBtn is a delete that asks once, against a slip: the first click
// turns it into 确认, red, and a second one within liveConfirmFor deletes.
func (a *app) liveConfirmBtn(c *ui.Context, l *liveApp, key string, icon *ui.SVG, size float32, label string, onConfirm func()) {
	left := liveConfirmFor - a.clockNow().Sub(l.confirmAt)
	armed := l.confirmKey == key && left > 0
	b := ui.ButtonBase(c.Key(key)).Height(size).Radius(size / 2).Center().FocusRing(false)
	if armed {
		c.After(left)
		b.PaddingX(7).Background(douyinAccent).Label(tl("确认删除")).Tooltip(tl("再点一次确认删除"))
		b.Children(func() {
			ui.Text(c, tl("确认")).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
		})
	} else {
		b.Width(size).Label(tl(label)).Tooltip(tl(label))
		if b.Hovered() {
			b.Background(pal.pillHoverBg)
		}
		b.Children(func() {
			ui.Icon(c, icon).Size(size*0.52, size*0.52).TextColor(pal.muted)
		})
	}
	if !b.Clicked() {
		return
	}
	if armed {
		l.confirmKey = ""
		onConfirm()
		return
	}
	l.confirmKey, l.confirmAt = key, a.clockNow()
}

func liveIconActionBtn(c *ui.Context, key string, icon *ui.SVG, label string, active bool, onClick func()) bool {
	b := ui.ButtonBase(c.Key(key)).Size(24, 24).Radius(6).Center().FocusRing(false).
		Label(tl(label)).Tooltip(tl(label))
	if b.Hovered() {
		b.Background(pal.pillHoverBg)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(12.5, 12.5).TextColor(onOff(active, pal.accent, pal.muted))
	})
	if b.Clicked() {
		onClick()
		return true
	}
	return false
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
