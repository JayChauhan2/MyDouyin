package app

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/fq"
	"douyin/internal/hg"
	"douyin/internal/plugin"
	"douyin/internal/rr"
	"douyin/internal/tvbox"
	"douyin/internal/xm"
	"douyin/internal/yt"
)

// appMode selects which top-level product surface is active in the window.
type appMode uint16

// modeTikTok shows TikTok on MyDouyin's short-video surface: the same pages
// and player, with TikTok's state swapped in (swapVideoState).
// modePlugin is the base index for dynamic plugins registered in plugin.Registry
// ("dongpian" is interned at modePlugin, with external plugins assigned modePlugin+1…).
const (
	modeDouyin appMode = iota
	modeHongguo
	modeTikTok
	modeBili
	modeYouTube
	modeRenren
	modeTVBox
	modeFanqie
	modeLive
	modeXimalaya
	modePlugin
)

var builtinModes = []appMode{
	modeDouyin,
	modeHongguo,
	modeTikTok,
	modeBili,
	modeYouTube,
	modeRenren,
	modeTVBox,
	modeFanqie,
	modeLive,
	modeXimalaya,
}

func (m appMode) String() string {
	if m.isPlugin() {
		if id := m.pluginID(); id != "" {
			return id
		}
		return "dongpian"
	}
	switch m {
	case modeHongguo:
		return "hongguo"
	case modeTikTok:
		return "tiktok"
	case modeBili:
		return "bilibili"
	case modeYouTube:
		return "youtube"
	case modeRenren:
		return "renren"
	case modeTVBox:
		return "tvbox"
	case modeFanqie:
		return "fanqie"
	case modeLive:
		return "live"
	case modeXimalaya:
		return "ximalaya"
	}
	return "douyin"
}

func parseBuiltinAppMode(s string) (appMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "douyin", "dy", "mydouyin":
		return modeDouyin, true
	case "hongguo":
		return modeHongguo, true
	case "tiktok":
		return modeTikTok, true
	case "bilibili", "bili":
		return modeBili, true
	case "youtube", "yt":
		return modeYouTube, true
	case "renren", "rrtv", "rrsp":
		return modeRenren, true
	case "tvbox", "tv", "mytv":
		return modeTVBox, true
	case "fanqie", "fq", "novel", "myfanqie":
		return modeFanqie, true
	case "live", "mylive", "livehub":
		return modeLive, true
	case "ximalaya", "xmly", "xm", "myximalaya":
		return modeXimalaya, true
	}
	return modeDouyin, false
}

// legacyModeNames maps names that settings saved for former built-in modes
// to the plugin that replaced them.
var legacyModeNames = map[string]string{
	"myweread": "weread", // MyWXRead's desktop face, now only the weread plugin
}

func parseModeWith(s string, reg *plugin.Registry) appMode {
	if m, ok := parseBuiltinAppMode(s); ok {
		return m
	}
	s = legacyModeName(s)
	if reg != nil {
		if pm, ok := reg.FindByAlias(s); ok {
			internPluginManifest(pm)
			return pluginMode(pm.ID)
		}
		return modeDouyin
	}
	if defaultPluginReg != nil {
		if pm, ok := defaultPluginReg.FindByAlias(s); ok {
			internPluginManifest(pm)
			return pluginMode(pm.ID)
		}
	}
	pluginModesMu.RLock()
	for _, pm := range pluginKnownManifests {
		if pm.MatchesAlias(s) {
			id := pm.ID
			pluginModesMu.RUnlock()
			return pluginMode(id)
		}
	}
	pluginModesMu.RUnlock()
	return modeDouyin
}

func parseAppMode(s string) appMode {
	return parseModeWith(s, defaultPluginReg)
}

func (a *app) parseMode(s string) appMode {
	return parseModeWith(s, a.ensurePluginRegistry())
}

// isShortVideo reports whether the shared Douyin/TikTok short-video surface
// owns the active window state.
func (a *app) isShortVideo() bool {
	return a.mode == modeDouyin || a.mode == modeTikTok
}

func (a *app) windowTitle() string { return a.modeTitle(a.mode) }

func (a *app) brandLogo() *ui.Bitmap { return a.modeLogo(a.mode) }

// modeTitle is m's name, as the window's title and the brand say it.
func modeTitle(m appMode) string {
	if m.isPlugin() {
		id := m.pluginID()
		if pm, ok := knownPluginManifest(id); ok {
			return pluginDisplayTitle(pm)
		}
		if id != "" {
			return id
		}
		return "MyDongpian"
	}
	switch m {
	case modeHongguo:
		return "MyHongguo"
	case modeTikTok:
		return "MyTikTok"
	case modeBili:
		return "MyBili"
	case modeYouTube:
		return "MyYouTube"
	case modeRenren:
		return "MyRenren"
	case modeTVBox:
		return "MyTV"
	case modeFanqie:
		return "MyFanqie"
	case modeLive:
		return "MyLive"
	case modeXimalaya:
		return "MyXimalaya"
	}
	return "MyDouyin"
}

func (a *app) modeTitle(m appMode) string {
	if m.isPlugin() {
		id := a.resolvePluginID(m)
		if pm, ok := a.lookupPluginManifest(id); ok {
			return pluginDisplayTitle(pm)
		}
	}
	return modeTitle(m)
}

func modeLogo(m appMode) *ui.Bitmap {
	if m.isPlugin() {
		return defaultPluginLogo(m.pluginID())
	}
	switch m {
	case modeHongguo:
		return hongguoLogo
	case modeTikTok:
		return tiktokLogo
	case modeBili:
		return biliLogo
	case modeYouTube:
		return youtubeLogo
	case modeRenren:
		return renrenLogo
	case modeTVBox:
		return tvboxLogo
	case modeFanqie:
		return fanqieLogo
	case modeLive:
		return liveLogo
	case modeXimalaya:
		return ximalayaLogo
	}
	return logo
}

func (a *app) modeLogo(m appMode) *ui.Bitmap {
	if m.isPlugin() {
		return a.pluginLogo(a.resolvePluginID(m))
	}
	return modeLogo(m)
}

// hgDir returns the persistent directory for Hongguo profile and history files,
// or "" when running without a settings file (such as in tests).
func (a *app) hgDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) hgConfig() hg.Config {
	return hg.Config{
		ProfileDir:  a.hgDir(),
		SignerURL:   strings.TrimSpace(a.hgSignerURL),
		SignerToken: strings.TrimSpace(a.hgSignerToken),
		Direct:      a.hgDirect,
	}
}

// ensureHG lazily creates the MyHongguo service and its stores on first entry
// into MyHongguo mode, or for a timed check of reservations still to come
// (hgReleaseTick). Staying in MyDouyin mode without them never calls this.
func (a *app) ensureHG() *hgApp {
	if a.hg != nil {
		return a.hg
	}
	cfg := a.hgConfig()
	h := newHGApp(cfg)
	newSvc := a.newHGService
	if newSvc == nil {
		newSvc = func(c hg.Config) (hg.Service, error) {
			return hg.New(c)
		}
	}
	svc, err := newSvc(cfg)
	if err != nil {
		h.err = err.Error()
	} else {
		h.svc = svc
		h.initImages(a)
	}
	histPath := ""
	if dir := a.hgDir(); dir != "" {
		histPath = filepath.Join(dir, "hongguo-history.json")
	}
	hist, herr := hg.NewHistoryStore(histPath)
	if herr != nil {
		if h.err == "" {
			h.err = herr.Error()
		}
		hist, _ = hg.NewHistoryStore("")
	}
	h.hist = hist
	resPath := ""
	if dir := a.hgDir(); dir != "" {
		resPath = filepath.Join(dir, hgReservationsFile)
	}
	res, rerr := hg.NewReservationStore(resPath)
	if rerr != nil {
		if h.err == "" {
			h.err = rerr.Error()
		}
		res, _ = hg.NewReservationStore("")
	}
	h.res = res
	a.hg = h
	a.hgTakeSyncedHistory() // what a paired device synced before MyHongguo opened
	// Split view can load Discover before the main window checks cloud data.
	if api := a.hgAccount(); api == nil || !api.LoggedIn() {
		for _, ch := range hgDiscoverChannels {
			a.loadHGDiscoverCache(h, ch)
		}
		a.hgPrefetchOrbitCovers(h)
		a.hgPrefetchDiscoverCovers(h, hgDiscoverChannels[0])
	}
	return h
}

// reconfigureHG applies updated Hongguo settings when the service is already
// initialized, leaving pure Douyin sessions untouched.
func (a *app) reconfigureHG() {
	if a.hg == nil {
		return
	}
	cfg := a.hgConfig()
	if a.hg.svc != nil {
		if err := a.hg.svc.Reconfigure(cfg); err != nil {
			a.hg.err = err.Error()
			a.toast = "红果配置应用失败：" + err.Error()
			return
		}
		a.hg.cfg = cfg
		a.hg.err = ""
		if api := a.hg.auth.api; api != nil {
			api.Reconfigure(cfg)
		}
		a.hg.initImages(a)
		a.hgRetryIfErrored()
		return
	}
	newSvc := a.newHGService
	if newSvc == nil {
		newSvc = func(c hg.Config) (hg.Service, error) {
			return hg.New(c)
		}
	}
	svc, err := newSvc(cfg)
	if err != nil {
		a.hg.err = err.Error()
		a.toast = "红果配置应用失败：" + err.Error()
		return
	}
	a.hg.svc, a.hg.cfg, a.hg.err = svc, cfg, ""
	a.hgAccount()
	a.hg.initImages(a)
	a.hgRetryIfErrored()
}

// resetHGDevice resets the anonymous Hongguo device identity asynchronously.
func (a *app) resetHGDevice() {
	if a.hgResetBusy {
		return
	}
	h := a.ensureHG()
	if h.svc == nil {
		a.toast = "红果服务未就绪：" + h.err
		return
	}
	a.hgResetBusy = true
	svc := h.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := svc.ResetDevice(ctx)
		cancel()
		a.post(func() {
			a.hgResetBusy = false
			if err != nil {
				a.toast = "重置匿名设备失败：" + err.Error()
				return
			}
			a.toast = "已重置红果匿名设备"
			a.hgRetryIfErrored()
		})
	}()
}

// hgSuspend checkpoints active Hongguo episode progress and releases media
// playback when leaving MyHongguo mode, while keeping hgPagePlayer on the stack
// so returning to MyHongguo resumes at the saved position.
func (a *app) hgSuspend() {
	if a.hg != nil {
		a.hgCloseAuthDialogs()
		a.hg.closeStackPrefetch()
		if a.hg.player != nil {
			hp := a.hg.player
			a.hgCheckpoint(true)
			if hp.pl.vp != nil && !hp.finished {
				hp.resume = hp.currentPos()
			}
			hp.releasePlayer()
			hp.closePrefetch()
		}
		a.hgFlushDeferredUploads(a.hg, a.hg.auth.gen)
		a.hg.img.clear()
	}
	a.dropPicture(modeHongguo)
}

// hgClose cleans up Hongguo resources on window close.
func (a *app) hgClose() {
	a.hgSuspend()
	if a.hg != nil {
		a.hgFlushSyncUploads(hgCloseFlushTimeout)
		a.hg.discardStack()
		if a.hg.hist != nil {
			_ = a.hg.hist.Flush()
		}
	}
	a.hg = nil
}

func (a *app) biliDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) biliConfig() bili.Config {
	return bili.Config{
		ProfileDir: a.biliDir(),
		Direct:     true,
		// mygo draws Windows video into 8-bit BGRA (mf_windows.go), so an HDR
		// tier only tone-maps to a darker SDR picture than 4K; the web player
		// hides it on SDR screens too.
		SDROnly: runtime.GOOS == "windows",
	}
}

// ensureBili lazily creates the MyBili state and pure-Go Bilibili client on
// first entry into MyBili mode.
func (a *app) ensureBili() *biliApp {
	if a.bili != nil {
		return a.bili
	}
	cfg := a.biliConfig()
	b := newBiliApp(cfg)
	if a.biliSidebar.hidden["home"] {
		b.root = a.firstBiliRoot()
	}
	newSvc := a.newBiliService
	if newSvc == nil {
		newSvc = func(c bili.Config) bili.Service {
			return bili.New(c)
		}
	}
	b.svc = newSvc(cfg)
	b.initImages(a)
	a.bili = b
	return b
}

// biliSuspend releases active Bilibili media playback when leaving MyBili mode,
// keeping the player page on the stack so returning resumes cleanly.
func (a *app) biliSuspend() {
	if a.bili != nil {
		a.bili.stopPreview()
		a.biliCloseLogin()
		a.bili.accountOpen = false
		if a.bili.player != nil {
			bp := a.bili.player
			if bp.pl.vp != nil && !bp.finished {
				bp.resume = bp.currentPos()
				a.biliReportProgress(bp, bp.resume, true)
			}
			bp.releasePlayer()
		}
		if a.bili.live != nil {
			a.bili.live.closeAll()
		}
		if !a.biliHasWindows() {
			a.bili.img.clear()
		}
	}
	a.dropPicture(modeBili)
}

// biliClose cleans up Bilibili resources on window close.
func (a *app) biliClose() {
	if a.biliCDN.cancel != nil {
		a.biliCDN.cancel()
	}
	a.biliCloseAllWindows()
	a.biliSuspend()
	a.bili = nil
}

func (a *app) ytDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) ytConfig() yt.Config {
	return yt.Config{
		ProfileDir: a.ytDir(),
		ProxyURL:   strings.TrimSpace(a.proxyURL),
		AllowAV1:   ytSupportsAV1Hardware(),
		PreferH264: !ytSupportsAV1Hardware(),
		WebCookies: a.ytWebSignIn,
	}
}

// ensureYT lazily creates the MyYouTube state and pure-Go YouTube client on
// first entry into MyYouTube mode.
func (a *app) ensureYT() *ytApp {
	if a.yt != nil {
		return a.yt
	}
	cfg := a.ytConfig()
	y := newYTApp(cfg)
	cfg.OnSessionExpired = func() {
		a.post(func() {
			if a.yt == y && !y.logoutBusy && !y.svc.HasSession() {
				a.ytSyncSession()
			}
		})
	}
	newSvc := a.newYTService
	if newSvc == nil {
		newSvc = func(c yt.Config) yt.Service {
			return yt.New(c)
		}
	}
	y.svc = newSvc(cfg)
	if a.ytWeb.a == nil {
		a.ytWeb.a = a
	}
	a.ytWeb.seedSigning(y.svc)
	y.initImages(a)
	y.loadDownloads()
	a.yt = y
	return y
}

// ytSuspend releases active YouTube media playback when leaving MyYouTube mode,
// keeping the player page on the stack so returning resumes cleanly.
func (a *app) ytSuspend() {
	if a.yt != nil {
		a.yt.prefetch.close()
		a.ytCloseLogin()
		a.ytCloseVerify()
		a.yt.accountOpen = false
		a.yt.downloadsOpen, a.yt.downloadOptionsOpen = false, false
		a.yt.downloadOptions = nil
		a.ytCheckpoint()
		if a.yt.player != nil {
			yp := a.yt.player
			if yp.pl.vp != nil && !yp.finished {
				yp.resume = yp.at()
			}
			yp.releasePlayer()
		}
		a.yt.img.clear()
	}
	a.dropPicture(modeYouTube)
}

// ytClose cleans up YouTube resources on window close.
func (a *app) ytClose() {
	a.ytSuspend()
	if a.yt != nil {
		for _, job := range a.yt.downloads {
			if job.cancel != nil {
				job.cancel()
			}
		}
	}
	a.yt = nil
}

func (a *app) rrDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

func (a *app) rrConfig() rr.Config {
	return rr.Config{
		ProfileDir:   a.rrDir(),
		Direct:       true,
		AllowHEVC:    false,
		PreferAliCDN: true,
	}
}

// ensureRR lazily creates the MyRenren state and pure-Go Renren Video client on
// first entry into MyRenren mode.
func (a *app) ensureRR() *rrApp {
	if a.rr != nil {
		return a.rr
	}
	cfg := a.rrConfig()
	r := newRRApp(cfg)
	newSvc := a.newRRService
	if newSvc == nil {
		newSvc = func(c rr.Config) rr.Service {
			return rr.New(c)
		}
	}
	r.svc = newSvc(cfg)
	r.initImages(a)
	a.rr = r
	return r
}

// rrSuspend checkpoints active Renren Video episode progress and releases media
// playback when leaving MyRenren mode, keeping the player page on the stack so
// returning resumes cleanly.
func (a *app) rrSuspend() {
	if a.rr != nil {
		a.rrCloseLogin()
		a.rr.accountOpen = false
		a.rrCheckpoint(true)
		if a.rr.player != nil {
			rp := a.rr.player
			if rp.pl.vp != nil && !rp.finished {
				rp.resume = rp.currentPos()
			}
			rp.releasePlayer()
		}
		a.rr.img.clear()
	}
	a.dropPicture(modeRenren)
}

// rrClose cleans up Renren Video resources on window close.
func (a *app) rrClose() {
	a.rrSuspend()
	a.rr = nil
}

func (a *app) tvDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsFile), "tvbox")
}

func (a *app) tvConfig() tvbox.Config {
	return tvbox.Config{
		ProfileDir: a.tvDir(),
		ProxyURL:   strings.TrimSpace(a.proxyURL),
	}
}

// ensureTV lazily creates the MyTV state, pure-Go TVBox client and local
// subscription/history store on first entry into MyTV mode.
func (a *app) ensureTV() *tvApp {
	if a.tv != nil {
		return a.tv
	}
	cfg := a.tvConfig()
	newSvc := a.newTVService
	if newSvc == nil {
		newSvc = func(c tvbox.Config) tvbox.Service { return tvbox.New(c) }
	}
	t := newTVApp(cfg, newSvc(cfg), tvbox.NewStore(cfg.ProfileDir))
	t.initImages(a)
	a.tv = t
	return t
}

// tvSuspend checkpoints VOD progress and releases media playback when leaving
// MyTV mode, keeping the player page on the stack so returning resumes.
func (a *app) tvSuspend() {
	if a.tv != nil {
		a.tvClosePanLogin()
		a.tv.subDialogOpen = false
		a.tv.siteMenuOpen = false
		a.tvCheckpoint(true)
		if tp := a.tv.player; tp != nil {
			if tp.pl.vp != nil && !tp.finished {
				tp.resume = tp.currentPos()
			}
			tp.releasePlayer()
		}
		a.tv.img.clear()
	}
	a.dropPicture(modeTVBox)
}

// tvClose cleans up MyTV resources on window close.
func (a *app) tvClose() {
	a.tvSuspend()
	if a.tv != nil {
		if a.tv.compUICancel != nil {
			a.tv.compUICancel() // the dialog poller, which would outlive this MyTV
		}
		a.tv.releaseExtProxy()
		if a.tv.store != nil {
			_ = a.tv.store.Flush()
		}
		if cs := a.tv.companion(); cs != nil {
			_ = cs.Close() // reaps the local Java T3 engine
		}
	}
	a.tv = nil
}

func (a *app) fqDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsFile), "fanqie")
}

func (a *app) fqConfig() fq.Config {
	cfg := fq.DefaultConfig(a.fqDir())
	cfg.CacheLimitMB = a.fqCacheLimitMBValue()
	cfg.Secrets = a.fqNewSecretStore()
	cfg.Sidecar = fq.SidecarConfig{
		BaseURL:     strings.TrimSpace(a.fqSidecarURL),
		AllowRemote: a.fqSidecarAllowRemote,
		ChapterPath: strings.TrimSpace(a.fqSidecarChapterPath),
	}
	return cfg
}

// ensureFQ lazily creates the MyFanqie state and pure-Go Fanqie novel service
// on first entry into MyFanqie mode.
func (a *app) ensureFQ() *fqApp {
	if a.fq != nil {
		return a.fq
	}
	cfg := a.fqConfig()
	f := newFQApp(cfg)
	// Publish a.fq before newSvc(cfg) because reading OS secrets via
	// mygo.Secrets pumps the native event loop on the main thread and may
	// trigger a reentrant fqView() frame before newSvc returns.
	a.fq = f
	newSvc := a.newFQService
	if newSvc == nil {
		newSvc = fq.NewService
	}
	svc, err := newSvc(cfg)
	if err != nil {
		f.err = err.Error()
	} else {
		f.svc = svc
		f.initImages(a)
		f.reloadLocal()
		if moved := svc.RecoveredFiles(); len(moved) > 0 {
			a.toast = fmt.Sprintf("番茄本地数据已损坏，已重置并备份为 %s", filepath.Base(moved[0]))
		}
	}
	return f
}

// fqSuspend checkpoints reading progress and releases decoded cover bitmaps
// when leaving MyFanqie mode, keeping the page stack intact to resume cleanly.
func (a *app) fqSuspend() {
	if a.fq != nil {
		a.fqTTSStop()
		a.fqCloseDialogs()
		a.fqReaderCheckpoint()
		a.fq.img.clear()
	}
	a.dropPicture(modeFanqie)
}

// fqClose cleans up MyFanqie resources on window close.
func (a *app) fqClose() {
	a.fqSuspend()
	if a.fq != nil {
		a.fqCancelBatchCache()
		if a.fq.imgHTTP != nil {
			a.fq.imgHTTP.CloseIdleConnections()
		}
		if a.fq.svc != nil {
			_ = a.fq.svc.Close()
		}
	}
	a.fq = nil
}

func (a *app) xmConfig() xm.Config {
	return xm.Config{
		ProfileDir: a.hgDir(),
	}
}

func (a *app) ensureXM() *xmApp {
	if a.xm != nil {
		return a.xm
	}
	cfg := a.xmConfig()
	newSvc := a.newXMService
	if newSvc == nil {
		newSvc = func(c xm.Config) xm.Service { return xm.New(c) }
	}
	x := newXMApp(cfg, newSvc(cfg))
	x.initImages(a)
	a.xm = x
	return x
}

// modeAutoPlaysOnEnter reports whether entering m immediately starts playing
// feed video/audio without the user picking a card first.
func modeAutoPlaysOnEnter(m appMode) bool {
	return m == modeDouyin || m == modeTikTok
}

func (a *app) xmSuspend() {
	a.xmSuspendKeepAudio(a.xmBgActive())
}

func (a *app) xmSuspendKeepAudio(keepAudio bool) {
	if a.xm != nil {
		a.xmCloseLogin()
		a.xm.accountOpen = false
		a.xm.manuscriptOpen = false
		a.xm.commentsOpen = false
		a.xmCheckpoint(true)
		if !keepAudio {
			a.xmSuspendAudio()
			a.syncNowPlaying()
		}
		if a.xm.img != nil {
			a.xm.img.clear()
		}
		if a.xm.svc != nil {
			a.xm.svc.Trim()
		}
	}
	a.dropPicture(modeXimalaya)
}

func (a *app) xmClose() {
	a.xmSuspendKeepAudio(false)
	if a.xm != nil && a.xm.svc != nil {
		_ = a.xm.svc.Close()
	}
	a.xm = nil
}

// refreshesOnEnter is whether 进入时刷新 has m load anew as it is switched to
// (#1154): the root's videos for 抖音 and TikTok, another drama for 红果.
func refreshesOnEnter(m appMode) bool {
	return m == modeDouyin || m == modeTikTok || m == modeHongguo
}

// switchMode transitions cleanly between built-in modes and registered plugins,
// releasing active media from the outgoing mode and lazily initializing the target mode.
func (a *app) switchMode(next appMode) {
	returningToBili := next == modeBili && a.mode != modeBili
	a.changeMainMode(next, true)
	if returningToBili && a.biliMultiWindow() && !a.settingsSave.biliFocusMainOnReturn {
		if bw := a.bili.recentWindow(); bw != nil {
			focusBiliOSWindow(bw)
		}
	}
}

// Explicit navigation (browse, search, downloads) keeps the main window in front.
func (a *app) switchMainMode(next appMode) {
	a.changeMainMode(next, false)
}

func (a *app) changeMainMode(next appMode, returning bool) {
	a.brandMenuOpen = false
	if a.browserHandleModeSwitch(next, returning) {
		return
	}
	if next == a.mode && (!next.isPlugin() || a.resolvePluginID(next) == a.activePluginID) {
		if !returning {
			a.applyModeStage(modeMemory{})
		}
		return
	}
	if next == modeTikTok && a.ensureTikTokClient() == nil {
		return
	}
	a.closeAISubSession()
	a.sheet, a.notes, a.dms = nil, nil, nil
	a.cancelSuggestions()
	a.ttWeb.layout = false
	a.shareOpen, a.moreOpen, a.qualityOpen, a.speedOpen, a.volumeOpen, a.dmSettingsOpen = false, false, false, false, false, false
	a.orbit.hotOpen = false
	a.group.open, a.cmShare = false, nil
	a.picViewer.open = false
	if a.liveChat != nil {
		a.liveChat.gifts.open = false
	}
	a.rememberModeStage()

	out := a.mode
	if a.split.on && next == a.split.side { // 分屏: the side's mode comes here, this one goes beside it
		a.split.setSide(onOff(sideable(out), out, modeNone))
		a.muted, a.split.sideMuted = a.split.sideMuted, a.muted // each pane's sound goes with what it plays
		a.volume, a.split.sideVolume, a.split.sideVolumeSet = a.sideVolume(), a.volume, true
	}
	if !a.split.on || out != a.split.side {
		a.suspendMode(out)
	} else if out == modeLive {
		a.liveDetachCellSurfaces()
	}
	if a.split.on { // the players changed panes: each surface places its own afresh
		if a.split.detached {
			a.mainVideo.hide()
			a.splitVideo.hide()
		}
		a.mainVideo.player, a.splitVideo.player = nil, nil
	}
	a.clearDanmakuCanvases()

	if (a.mode == modeTikTok) != (next == modeTikTok) {
		a.swapVideoState(next == modeTikTok)
	}
	leftYouTube := a.mode == modeYouTube && next != modeYouTube && !(a.split.on && a.split.side == modeYouTube)
	a.recordGroupMode(out)
	a.split.prev = a.mode
	a.mode = next
	if next.isPlugin() {
		a.activePluginID = a.resolvePluginID(next)
	} else {
		a.activePluginID = ""
	}
	a.syncThemeSource()
	a.recordGroupMode(next)
	if leftYouTube {
		a.ytWeb.touch() // shorten idle timeout after leaving YouTube
	}
	if a.win != nil {
		a.win.SetTitle(tl(a.windowTitle()))
	}
	a.syncSplitWindowTitle()
	fresh := a.refreshOnEnter && refreshesOnEnter(next)
	if fresh && next == modeHongguo {
		a.hgFreshEntry()
	}
	a.resumeMainMode(next, returning)
	if a.isShortVideo() && len(a.pages) > 0 {
		a.paused = a.cur().paused
		switch {
		case len(a.pages) > 1: // an author's or a search's page goes on where it was left
		case fresh:
			a.refreshKey()
		default: // back on a root's covers kept from long ago (#1010)
			a.refreshStale(a.cur())
		}
		a.fill()
	}
	if a.mode != modeXimalaya && a.xmBgActive() {
		if modeAutoPlaysOnEnter(a.mode) || a.otherModeAudioPlaying() {
			a.xmSetPaused(true)
		} else {
			a.xmSyncBgLoop()
		}
	} else if a.mode == modeXimalaya {
		a.xmSyncBgLoop()
	}
	a.applyRate() // a.pages may now be the other short mode's, at its own speed (#217)
	if a.split.on {
		a.setVolume(a.volume, a.muted) // each player to the mute of the pane it is in now
		a.redrawerMode(next)
	}
	a.saveSettings()
	a.scheduleHeapTrim()
	a.syncNowPlaying() // the media keys go to what the new mode plays (#786)
	a.redraw()
}

// releaseIdleWebViews destroys background WebViews that have no active eval,
// login modal, or pinned layout so hidden windows do not keep WebContent alive.
func (a *app) releaseIdleWebViews() {
	if a.web.warmIdle() && (a.sheet == nil || !a.signedIn) {
		a.web.destroy()
	}
	if a.ttWeb.warmIdle() {
		a.ttWeb.destroy()
	}
	if a.ytWeb.warmIdle() {
		a.ytWeb.destroy()
	}
	a.destroyGuestLiveSignerIfIdle()
	cctvH5E.destroyIfIdle()
}

// scheduleHeapTrim coalesces an asynchronous FreeOSMemory pass after dropping
// an outgoing mode's bitmaps or hiding the window to the tray. Headless unit
// tests skip OS scavenging unless heapTrimFn is explicitly set.
func (a *app) scheduleHeapTrim() {
	fn := a.heapTrimFn
	if fn == nil {
		if a.win == nil {
			return
		}
		fn = debug.FreeOSMemory
	}
	if !a.heapTrimBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.heapTrimBusy.Store(false)
		fn()
	}()
}

const modeCount = int(modePlugin) + 1

// modeGroupID identifies one of the top-level mode groups: the 6 of the
// built-in modes, and 插件, which holds every plugin whatever its kind, so that
// plugins added one after another never crowd a built-in group.
type modeGroupID uint8

const (
	modeGroupShort modeGroupID = iota
	modeGroupHongguo
	modeGroupVideo
	modeGroupVOD
	modeGroupLive
	modeGroupRead
	modeGroupPlugin
	modeGroupCount
)

func (id modeGroupID) String() string {
	switch id {
	case modeGroupHongguo:
		return "hongguo"
	case modeGroupVideo:
		return "video"
	case modeGroupVOD:
		return "vod"
	case modeGroupLive:
		return "live"
	case modeGroupRead:
		return "read"
	case modeGroupPlugin:
		return "plugin"
	}
	return "short"
}

type modeGroupDef struct {
	id    modeGroupID
	name  string
	short string
	modes []appMode
}

var modeGroupDefs = [modeGroupCount]modeGroupDef{
	modeGroupShort:   {modeGroupShort, "短视频", "短视频", []appMode{modeDouyin, modeTikTok}},
	modeGroupHongguo: {modeGroupHongguo, "红果短剧", "红果", []appMode{modeHongguo}},
	modeGroupVideo:   {modeGroupVideo, "视频社区", "长视频", []appMode{modeBili, modeYouTube}},
	modeGroupVOD:     {modeGroupVOD, "影视剧集", "影视", []appMode{modeRenren, modeTVBox}},
	modeGroupLive:    {modeGroupLive, "聚合直播", "聚合直播", []appMode{modeLive}},
	modeGroupRead:    {modeGroupRead, "阅读听书", "读听", []appMode{modeFanqie, modeXimalaya}},
	modeGroupPlugin:  {modeGroupPlugin, "插件", "插件", nil},
}

// modeGroup is one visible group derived from modeLayout.shown().
type modeGroup struct {
	id    modeGroupID
	name  string
	short string
	modes []appMode
}

func modeGroupOf(m appMode) modeGroupID {
	if m.isPlugin() {
		return modeGroupPlugin
	}
	for _, def := range modeGroupDefs {
		if slices.Contains(def.modes, m) {
			return def.id
		}
	}
	return modeGroupShort
}

func (l modeLayout) manifests() []plugin.Manifest {
	if l.reg != nil {
		ms := l.reg.Manifests()
		for _, m := range ms {
			internPluginManifest(m)
		}
		return ms
	}
	if defaultPluginReg != nil {
		return defaultPluginReg.Manifests()
	}
	return nil
}

func (l modeLayout) availableModes() []appMode {
	pms := l.manifests()
	out := make([]appMode, 0, len(builtinModes)+len(pms))
	out = append(out, builtinModes...)
	for _, pm := range pms {
		id := strings.TrimSpace(pm.ID)
		if id == "" {
			continue
		}
		m := pluginMode(id)
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

func (l modeLayout) groupModes(gid modeGroupID) []appMode {
	out := slices.Clone(modeGroupDefs[gid].modes)
	if gid != modeGroupPlugin {
		return out
	}
	for _, pm := range l.manifests() {
		if id := strings.TrimSpace(pm.ID); id != "" {
			m := pluginMode(id)
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
	}
	return out
}

func (a *app) groupModes(gid modeGroupID) []appMode {
	a.ensurePluginRegistry()
	return a.modes.groupModes(gid)
}

// groups derives the visible mode groups from l.shown(), filtering each
// group's members to visible modes (preserving their relative order in
// l.shown()), dropping empty groups, and ordering groups by the earliest
// visible member position (with default tail Live/Read preserving Live=5, Read=6).
func (l modeLayout) groups() []modeGroup {
	ordered := l.ordered()
	sortKey := make(map[appMode]int, len(ordered))
	for i, m := range ordered {
		sortKey[m] = i
	}
	if len(ordered) > int(modeLive) && ordered[7] == modeFanqie && ordered[8] == modeLive {
		sortKey[modeLive], sortKey[modeFanqie] = 7, 8
	}

	shown := l.shown()
	pos := make(map[appMode]int, len(shown))
	for i, m := range shown {
		pos[m] = i
	}

	type rankedGroup struct {
		group modeGroup
		first int
	}
	ranked := make([]rankedGroup, 0, modeGroupCount)
	for _, def := range modeGroupDefs {
		candidates := l.groupModes(def.id)
		ms := make([]appMode, 0, len(candidates))
		for _, m := range candidates {
			if _, ok := pos[m]; ok {
				ms = append(ms, m)
			}
		}
		if len(ms) == 0 {
			continue
		}
		slices.SortFunc(ms, func(x, y appMode) int { return cmp.Compare(pos[x], pos[y]) })
		earliest := sortKey[ms[0]]
		for _, m := range ms[1:] {
			if sortKey[m] < earliest {
				earliest = sortKey[m]
			}
		}
		ranked = append(ranked, rankedGroup{
			group: modeGroup{id: def.id, name: def.name, short: def.short, modes: ms},
			first: earliest,
		})
	}
	slices.SortStableFunc(ranked, func(x, y rankedGroup) int { return cmp.Compare(x.first, y.first) })
	out := make([]modeGroup, len(ranked))
	for i, r := range ranked {
		out[i] = r.group
	}
	return out
}

func (a *app) visibleModeGroups() []modeGroup {
	a.ensurePluginRegistry()
	return a.modes.groups()
}

func (a *app) visibleModeGroupOf(m appMode) (modeGroup, bool) {
	for _, g := range a.visibleModeGroups() {
		if slices.Contains(g.modes, m) {
			return g, true
		}
	}
	return modeGroup{}, false
}

func (a *app) recordGroupMode(m appMode) {
	if m == modeNone {
		return
	}
	gid := modeGroupOf(m)
	a.groupLast[gid] = m
	a.groupLastSet[gid] = true
}

func (a *app) groupPrimary(g modeGroup) appMode {
	if len(g.modes) == 0 {
		return a.mode
	}
	if slices.Contains(g.modes, a.mode) {
		a.recordGroupMode(a.mode)
		return a.mode
	}
	if a.groupLastSet[g.id] && slices.Contains(g.modes, a.groupLast[g.id]) {
		return a.groupLast[g.id]
	}
	return g.modes[0]
}

// triggerModeGroupKey handles ⌘1..⌘9: when already inside group idx and the
// group has siblings, flip to the next visible mode in the group; otherwise
// enter the group's remembered primary mode.
func (a *app) triggerModeGroupKey(idx int) {
	groups := a.visibleModeGroups()
	if idx < 0 || idx >= len(groups) {
		return
	}
	g := groups[idx]
	if len(g.modes) == 0 {
		return
	}
	if cur := slices.Index(g.modes, a.mode); cur >= 0 {
		if len(g.modes) > 1 {
			a.switchMode(g.modes[(cur+1)%len(g.modes)])
		}
		return
	}
	a.switchMode(a.groupPrimary(g))
}

// modeLayout is the order the modes are listed in and the ones the lists
// leave out (#197), which the brand menu, the edge dock and 循环切换模式 go
// by alike. Modes and plugins are stored by string ID so any built-in or
// external plugin can be reordered and hidden/unhidden.
type modeLayout struct {
	reg    *plugin.Registry
	order  []string
	hidden map[string]bool
}

// ordered is every mode in the order the lists have them.
func (l modeLayout) ordered() []appMode {
	avail := l.availableModes()
	if len(l.order) == 0 {
		return avail
	}
	byID := make(map[string]appMode, len(avail))
	for _, m := range avail {
		byID[m.String()] = m
	}
	out := make([]appMode, 0, len(avail))
	seen := make(map[appMode]bool, len(avail))
	for _, id := range l.order {
		if m, ok := byID[id]; ok && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	for _, m := range avail {
		if !seen[m] {
			out = append(out, m)
		}
	}
	return out
}

func (l modeLayout) isHidden(m appMode) bool {
	if len(l.hidden) == 0 || !l.hidden[m.String()] {
		return false
	}
	ord := l.ordered()
	for _, x := range ord {
		if !l.hidden[x.String()] {
			return true
		}
	}
	// When every available mode was marked hidden, the first ordered mode stays visible.
	return len(ord) > 0 && ord[0] != m
}

// shown is the modes the lists show, in their order.
func (l modeLayout) shown() []appMode {
	ord := l.ordered()
	return slices.DeleteFunc(ord, func(m appMode) bool { return l.isHidden(m) })
}

// move swaps m with the mode d places from it, if there is one.
func (l *modeLayout) move(m appMode, d int) {
	ms := l.ordered()
	i := slices.Index(ms, m)
	if j := i + d; i >= 0 && j >= 0 && j < len(ms) {
		ms[i], ms[j] = ms[j], ms[i]
	}
	if slices.Equal(ms, l.availableModes()) {
		l.order = nil
		return
	}
	l.order = make([]string, len(ms))
	for idx, x := range ms {
		l.order[idx] = x.String()
	}
}

// hide leaves m out of the lists, or puts it back; the last mode shown
// stays, so that the lists always offer one.
func (l *modeLayout) hide(m appMode, hidden bool) {
	ord := l.ordered()
	if l.hidden == nil {
		if !hidden {
			return
		}
		l.hidden = map[string]bool{}
	}
	// Materialize effective visibility before mutating so an auto-unhidden first mode stays accurate.
	allRawHidden := len(ord) > 0
	for _, x := range ord {
		if !l.hidden[x.String()] {
			allRawHidden = false
			break
		}
	}
	if allRawHidden {
		delete(l.hidden, ord[0].String())
	}
	if hidden && !l.isHidden(m) && len(l.shown()) <= 1 {
		return
	}
	if hidden {
		l.hidden[m.String()] = true
	} else {
		delete(l.hidden, m.String())
	}
}

func (l *modeLayout) reset() {
	l.order = nil
	l.hidden = nil
}

func (l modeLayout) equal(other modeLayout) bool {
	o1, h1 := l.names()
	o2, h2 := other.names()
	return slices.Equal(o1, o2) && slices.Equal(h1, h2)
}

// names is l as the settings keep it, by appMode.String: nil for the
// order and the hidden of the zero layout.
func (l modeLayout) names() (order, hidden []string) {
	avail := l.availableModes()
	ms := l.ordered()
	if !slices.Equal(ms, avail) {
		order = make([]string, len(ms))
		for i, m := range ms {
			order[i] = m.String()
		}
	}
	for _, m := range ms {
		if l.isHidden(m) {
			hidden = append(hidden, m.String())
		}
	}
	return order, hidden
}

// parseModeLayout reads a layout as names writes it. Modes it does not
// list come after those it does, as one added in an update; a name it
// does not know is left out; and with every mode hidden, the first shows.
func parseModeLayout(order, hidden []string) modeLayout {
	return parseModeLayoutWithRegistry(order, hidden, nil)
}

// legacyModeName trims a saved mode name and renames a former built-in mode
// to its plugin, so saved order and hiding carry over.
func legacyModeName(raw string) string {
	s := strings.TrimSpace(raw)
	if id, ok := legacyModeNames[strings.ToLower(s)]; ok {
		return id
	}
	return s
}

func parseModeLayoutWithRegistry(order, hidden []string, reg *plugin.Registry) modeLayout {
	l := modeLayout{reg: reg}
	seenOrder := map[string]bool{}
	for _, raw := range order {
		s := legacyModeName(raw)
		if s != "" && !seenOrder[s] {
			seenOrder[s] = true
			l.order = append(l.order, s)
		}
	}
	for _, raw := range hidden {
		s := legacyModeName(raw)
		if s != "" {
			if l.hidden == nil {
				l.hidden = map[string]bool{}
			}
			l.hidden[s] = true
		}
	}
	return l
}

// cycleMode switches to the mode after this one in the lists (#194), past
// the one 分屏 plays beside it and any that cannot open now, as TikTok
// without its client; from a mode they leave out, to their first.
func (a *app) cycleMode() {
	a.ensurePluginRegistry()
	ms := a.modes.shown()
	i := slices.Index(ms, a.mode)
	for n := 1; n <= len(ms); n++ {
		next := ms[(i+n)%len(ms)]
		if a.split.on && next == a.split.side {
			continue
		}
		if a.switchMode(next); a.mode == next {
			return
		}
	}
}

// suspendMode lets m's players and streams go as it leaves the window,
// keeping where each got to for when it comes back.
func (a *app) suspendMode(m appMode) {
	switch m {
	case modeDouyin, modeTikTok:
		if len(a.pages) > 0 {
			a.cur().paused = a.paused
		}
		a.setPip(false)
		a.preload.close()
		a.clipPreload.close()
		a.closeLiveRoom()
		if a.held != nil {
			a.release(a.held)
		}
		for _, p := range a.pages {
			for _, s := range p.list {
				a.release(s)
			}
		}
		a.img.clear()
		a.photos.clear()
		a.mainVideo.hide()
		a.mainVideo.player = nil
	case modeHongguo:
		if m == a.mode { // 小窗 shows the main pane's episode, not the side's
			a.setPip(false)
		}
		a.hgSuspend()
	case modeBili:
		if m == a.mode { // as 红果's: 小窗 shows the main pane's video (#297)
			a.setPip(false)
		}
		a.biliSuspend()
	case modeYouTube:
		a.ytSuspend()
	case modeRenren:
		a.rrSuspend()
	case modeTVBox:
		a.tvSuspend()
	case modeFanqie:
		a.fqSuspend()
	case modeLive:
		a.liveSuspend()
	case modeXimalaya:
		a.xmSuspend()
	default:
		if m.isPlugin() {
			a.pluginSuspend(a.resolvePluginID(m))
		}
	}
}

// enterMode makes m ready to show: its service made once, what it shows
// loaded, its player opened again where it was left.
func (a *app) enterMode(m appMode) {
	switch m {
	case modeHongguo:
		a.ensureHG()
		a.hgEnsureActiveLoaded()
	case modeBili:
		a.ensureBili()
		a.biliEnsureActiveLoaded()
		if lp := a.bili.live; a.biliLivePlaying() && lp != nil && lp.pl.vp == nil && !lp.loading {
			a.biliLoadLiveStream(lp)
			a.biliConnectLiveWS(lp)
		}
	case modeYouTube:
		a.ensureYT()
		a.ytRefreshStale()
		a.ytEnsureActiveLoaded()
		a.ytPrewarm()
	case modeRenren:
		a.ensureRR()
		a.rrEnsureActiveLoaded()
	case modeTVBox:
		a.ensureTV()
		a.tvEnsureActiveLoaded()
	case modeFanqie:
		a.ensureFQ()
		a.fqEnsureActiveLoaded()
	case modeLive:
		a.ensureLive()
		a.liveEnsureActiveLoaded()
	case modeXimalaya:
		a.ensureXM()
		a.xmEnsureActiveLoaded()
	case modeTikTok:
		if a.win != nil && (!a.signedIn || a.me.ID == "") {
			a.startTikTokLogin()
		}
	default:
		if m.isPlugin() {
			id := a.resolvePluginID(m)
			a.activePluginID = id
			a.ensurePlugin(id)
			a.pluginEnsureActiveLoaded()
		} else {
			a.startDouyinServices()
		}
	}
}

func brandBarLeftFor(goos string) float32 {
	if goos == "windows" || goos == "linux" {
		return 20
	}
	return contentLeft + 8
}

func brandBarLeft() float32 {
	return brandBarLeftFor(runtime.GOOS)
}

// windowButtonsInset is how far in from the left and right edges a strip
// along a player's top edge keeps, pad clear of the window's own buttons:
// macOS's traffic lights on the left, Windows' on the right. Only 网页全屏
// puts the player under them; full screen hides them, and TitleBar is zero.
func (a *app) windowButtonsInset(c *ui.Context, pad float32) (left, right float32) {
	if !a.theater {
		return pad, pad
	}
	bar := c.TitleBar()
	rightInset := bar.Right
	if a.splitHorizontal() {
		rightInset = 0
	}
	return bar.Left + pad, rightInset + pad
}

func (a *app) brandMenuLeft() float32 {
	return brandBarLeft()
}

const brandHoverLinger = 220 * time.Millisecond

// brandSwitcher renders direct actions for one visible mode, or the top-left
// mode switcher with sibling tabs on hover for multiple visible modes.
func (a *app) brandSwitcher(c *ui.Context) {
	groups := a.visibleModeGroups()
	cluster := ui.Row(c.Key("brand-cluster")).Height(34).Gap(4).AlignItems(ui.Center)
	if len(groups) == 1 && len(groups[0].modes) == 1 {
		a.brandHoverAt = time.Time{}
		cluster.Children(func() {
			a.brandActions(c, true)
			if a.split.on && a.split.detached {
				a.brandSplitWindowBadge(c)
			}
		})
		return
	}

	var sibs []appMode
	for _, g := range groups {
		if !slices.Contains(g.modes, a.mode) {
			continue
		}
		for _, m := range g.modes {
			if m != a.mode {
				sibs = append(sibs, m)
			}
		}
		break
	}

	now := c.Now()
	_, _, clusterOver := cluster.PointerPosition()
	showSibs := false
	if !a.brandMenuOpen && len(sibs) > 0 {
		if cluster.Hovered() || clusterOver {
			a.brandHoverAt = now
			showSibs = true
		} else if !a.brandHoverAt.IsZero() {
			if left := brandHoverLinger - now.Sub(a.brandHoverAt); left > 0 {
				c.After(left)
				showSibs = true
			} else {
				a.brandHoverAt = time.Time{}
			}
		}
	} else {
		a.brandHoverAt = time.Time{}
	}

	cluster.Children(func() {
		b := ui.ButtonBase(c.Key("brand-switcher")).Row().Height(34).Padding(0, 10, 0, 6).Gap(7).Radius(10).
			AlignItems(ui.Center).FocusRing(false).Label(tl("切换模式"))
		switch {
		case a.brandMenuOpen:
			b.Background(pal.press).Border(1, pal.hairline)
		case b.Hovered():
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Image(c, a.brandLogo()).Size(22, 22)
			ui.Text(c, tl(a.windowTitle())).FontSize(16).FontWeight(700).TextColor(pal.text).SingleLine()
			ui.Icon(c, iconChevronDown).Size(13, 13).TextColor(onOff(a.brandMenuOpen || b.Hovered(), pal.text, pal.muted))
		})
		if a.keyHint.shown {
			keyBadgeText(c, b, "modes", modeKeysName)
		}
		if b.Hovered() && !a.brandMenuOpen && len(sibs) > 0 {
			a.brandHoverAt = now
			showSibs = true
		}
		if b.Clicked() {
			a.brandMenuOpen = !a.brandMenuOpen
			if a.brandMenuOpen {
				a.brandHoverAt = time.Time{}
				showSibs = false
			}
		}

		if a.mode == modeLive && !(a.split.on && a.split.detached && a.split.side == modeLive) {
			pb := ui.ButtonBase(c.Key("brand-live-popout")).Row().Height(30).Padding(0, 9).Gap(5).Radius(8).Shrink(1).MinWidth(31).
				AlignItems(ui.Center).FocusRing(false).Label(tl("弹出副窗")).
				Tooltip(tl("弹出到副屏独立窗口（主窗口可全屏刷抖音 / B站）")).Border(1, pal.hairline)
			pb.Background(onOff(pb.Hovered(), pal.press, pal.hover))
			pb.Children(func() {
				ui.Icon(c, iconExternalWindow).Size(13, 13).TextColor(pal.accent)
				ui.Text(c, tl("弹出副窗")).FontSize(12).FontWeight(600).
					TextColor(onOff(pb.Hovered(), pal.strong, pal.text)).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			})
			if pb.Clicked() {
				a.openSplitWindow(modeLive)
			}
		}

		if a.split.on && a.split.detached {
			a.brandSplitWindowBadge(c)
		}

		if showSibs {
			for _, sib := range sibs {
				sb := ui.ButtonBase(c.Key("brand-sib:"+sib.String())).Row().Height(30).Padding(0, 8).Gap(5).Radius(8).
					AlignItems(ui.Center).FocusRing(false).Label(tl("切换到 "+a.modeTitle(sib))).Border(1, pal.hairline)
				sb.Background(onOff(sb.Hovered(), pal.press, pal.hover))
				sb.Children(func() {
					ui.Image(c, a.modeLogo(sib)).Size(16, 16)
					ui.Text(c, tl(a.modeAboutOf(sib).short)).FontSize(12.5).FontWeight(600).
						TextColor(onOff(sb.Hovered(), pal.strong, pal.text)).SingleLine()
				})
				if sb.Hovered() {
					a.brandHoverAt = now
				}
				if sb.Clicked() {
					a.brandHoverAt = time.Time{}
					a.switchMode(sib)
				}
			}
		}
	})
}

func (a *app) brandSplitWindowBadge(c *ui.Context) {
	side := a.split.side
	badge := ui.ButtonBase(c.Key("brand-split-win")).Row().Height(30).Padding(0, 8, 0, 6).Gap(5).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl("副屏窗口")).
		Tooltip(tl("副屏独立窗口运行中 · 点击管理（聚焦 / 收回分屏 / 关闭副窗）")).
		Border(1, pal.accent.Alpha(0.45))
	badge.Background(pal.accent.Alpha(onOff(badge.Hovered() || a.split.badgeMenu, float32(0.2), 0.12)))
	badge.Children(func() {
		if side != modeNone {
			ui.Image(c, a.modeLogo(side)).Size(15, 15)
		} else {
			ui.Icon(c, iconExternalWindow).Size(13, 13).TextColor(pal.accent)
		}
		ui.Text(c, tl("副窗")).FontSize(12).FontWeight(700).TextColor(pal.accent).SingleLine()
	})
	if badge.Clicked() {
		a.focusSplitWindow()
		a.split.badgeMenu = !a.split.badgeMenu
	}
	ui.PopoverBase(c.Key("brand-split-win-menu"), badge, &a.split.badgeMenu, func(panel ui.Element) {
		panel.AttachTo(badge, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(6, 0, 0, 0).Padding(5).Gap(2).Width(176).Radius(11).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 12, 28, -6, pal.cardShadow).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label(tl("副屏窗口"))
		item := func(key string, icon *ui.SVG, text string) bool {
			b := ui.ButtonBase(c.Key(key)).Role(ui.RoleMenuItem).Row().Height(32).PaddingX(9).Gap(8).Radius(7).
				AlignItems(ui.Center).FocusRing(false).Label(tl(text))
			if b.Hovered() || b.FocusVisible() {
				b.Background(pal.popoverHover)
			}
			b.Children(func() {
				ui.Icon(c, icon).Size(14, 14).TextColor(pal.text)
				ui.Text(c, tl(text)).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
			})
			return b.Clicked()
		}
		if item("badge-split-focus", iconExternalWindow, "聚焦副屏窗口") {
			a.split.badgeMenu = false
			a.focusSplitWindow()
		}
		if side != modeNone && item("badge-split-swap", iconSwap, "与主屏互换") {
			a.split.badgeMenu = false
			a.splitSwap()
		}
		if item("badge-split-dock", iconPipBack, "收回分屏") {
			a.split.badgeMenu = false
			a.dockSplitWindow()
		}
		if item("badge-split-close", iconClose, "关闭副窗") {
			a.split.badgeMenu = false
			a.splitClose()
		}
	})
}

type modeAboutInfo struct {
	short, sub string
}

// builtinModeAbout is what the brand menu says under each built-in mode's name,
// and the short name the edge dock gives it.
var builtinModeAbout = [int(modePlugin)]modeAboutInfo{
	modeDouyin:   {"抖音", "刷抖音 · 直播 · 精选"},
	modeHongguo:  {"红果", "免费短剧 · 漫剧 · 榜单"},
	modeTikTok:   {"TikTok", "For You · 字幕翻译 · 直播"},
	modeBili:     {"B站", "B站首页 · 热门 · 弹幕"},
	modeYouTube:  {"YouTube", "YouTube · 双语字幕 · 订阅"},
	modeRenren:   {"人人", "人人视频 · 美剧韩剧 · 弹幕"},
	modeTVBox:    {"MyTV", "TVBox 订阅 · T4 / CMS · 直播"},
	modeFanqie:   {"番茄", "番茄小说 · 书架 · 阅读"},
	modeLive:     {"聚合直播", "聚合直播 · 虎牙 · 斗鱼 · B站 · 抖音 · Twitch"},
	modeXimalaya: {"喜马拉雅", "喜马拉雅 · 有声书 · 播客 · 榜单"},
}

func modeAboutOf(m appMode) modeAboutInfo {
	if m.isPlugin() {
		if pm, ok := knownPluginManifest(m.pluginID()); ok {
			return modeAboutInfo{short: pluginDisplayLabel(pm), sub: pluginSubtitle(pm)}
		}
		return modeAboutInfo{short: "懂片帝", sub: "懂片帝 · AI 找片 · 影视 · 短剧"}
	}
	if int(m) >= 0 && int(m) < len(builtinModeAbout) {
		return builtinModeAbout[m]
	}
	return builtinModeAbout[modeDouyin]
}

func (a *app) modeAboutOf(m appMode) modeAboutInfo {
	if m.isPlugin() {
		if pm, ok := a.lookupPluginManifest(a.resolvePluginID(m)); ok {
			return modeAboutInfo{short: pluginDisplayLabel(pm), sub: pluginSubtitle(pm)}
		}
	}
	return modeAboutOf(m)
}

func modeGroupKeyName(idx int) string {
	if idx < 0 || idx >= 9 {
		return ""
	}
	return onOff(runtime.GOOS == "darwin", "⌘", "Ctrl+") + strconv.Itoa(idx+1)
}

func (l modeLayout) modeKeyName(m appMode) string {
	for i, g := range l.groups() {
		if slices.Contains(g.modes, m) {
			return modeGroupKeyName(i)
		}
	}
	return ""
}

func (a *app) modeKeyName(m appMode) string {
	a.ensurePluginRegistry()
	for i, g := range a.modes.groups() {
		if slices.Contains(g.modes, m) {
			if i < len(modeGroupActionIDs) {
				if combos := a.bound(modeGroupActionIDs[i]).combos; !slices.Equal(combos, keyActions[modeGroupActionIDs[i]].keys) {
					if len(combos) == 0 {
						return ""
					}
					return combos[0].label()
				}
			}
			return modeGroupKeyName(i)
		}
	}
	return ""
}

func modeKeyName(m appMode) string {
	return (modeLayout{}).modeKeyName(m)
}

// modeLogoWithBadge renders primary's logo with a small circular sibling badge
// tucked into its bottom-right corner so dual-source entries are recognizable.
func (a *app) modeLogoWithBadge(c *ui.Context, primary, sibling appMode, size, badgeSize float32) {
	ui.Box(c).Size(size, size).Shrink(0).Children(func() {
		ui.Image(c, a.modeLogo(primary)).Size(size, size)
		ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(badgeSize+2, badgeSize+2).Radius((badgeSize + 2) / 2).
			Background(pal.popover).Center().Children(func() {
			ui.Image(c, a.modeLogo(sibling)).Size(badgeSize, badgeSize)
		})
	})
}

// brandMenu renders the floating glass mode-switcher popover and an outside
// click-catcher backdrop while a.brandMenuOpen is true.
func (a *app) brandMenu(c *ui.Context, x float32) {
	var groups []modeGroup
	if a.brandMenuOpen {
		groups = a.visibleModeGroups()
	}
	if !a.brandMenuOpen || len(groups) == 1 && len(groups[0].modes) == 1 {
		a.brandMenuOpen = false
		a.brandMenuDown = false
		a.brandMenuHover = [modeGroupCount]bool{}
		return
	}
	ui.Box(c.Key("brand-menu-backdrop")).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(70).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerDown {
				a.brandMenuOpen = false
				return true
			}
			return false
		})

	menu := ui.Column(c.Key("brand-menu")).Absolute().Top(50).Left(x).Width(296).Padding(6).Gap(4).Radius(14).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 14, 34, -6, pal.cardShadow).ZIndex(75)
	menu.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			a.brandMenuDown = true
		case ui.InputPointerUp:
			a.brandMenuDown = false
		}
	})
	menu.Children(func() {
		for idx, g := range groups {
			a.brandMenuGroupRow(c, g, idx)
		}
		ui.Box(c).Height(1).Margin(2, 6).Background(pal.hairline)
		a.brandActions(c, false)
	})
}

func (a *app) brandActions(c *ui.Context, compact bool) {
	action := func(key string, icon *ui.SVG, title, sub, keys string) bool {
		if compact {
			button := iconButton(c.Key(key), icon, 16, pal.muted, title)
			if width, _ := a.roomSize(c); width < 1100 {
				button.Size(32, 32)
			}
			return button.Shrink(0).Tooltip(tl(title)).Clicked()
		}
		button := ui.ButtonBase(c.Key(key)).Row().Padding(8, 10).Gap(10).Radius(10).
			AlignItems(ui.Center).FocusRing(false).Label(tl(title))
		if button.Hovered() {
			button.Background(pal.hover)
		}
		button.Children(func() {
			ui.Box(c).Size(28, 28).Center().Children(func() { ui.Icon(c, icon).Size(18, 18).TextColor(pal.text) })
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(title)).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine()
				ui.Text(c, tl(sub)).FontSize(11.5).TextColor(pal.muted).SingleLine()
			})
			if keys != "" {
				ui.Text(c, tl(keys)).FontSize(11).TextColor(pal.faint).SingleLine()
			}
		})
		if button.Clicked() {
			a.brandMenuOpen = false
			return true
		}
		return false
	}
	_, playing := a.playback(a.mode)
	splitKey, pinKey, closeKey := a.splitKeyName(), "", ""
	if sideable(a.mode) && playing {
		pinKey = splitKey
	} else {
		closeKey = splitKey
	}
	if !a.split.on {
		sub := "副栏接着播上次的长视频，主栏照常用"
		if playing {
			sub = "这里在播的挪到副栏，主栏回到上一个模式"
		}
		if action("split-open", iconLayers, "分屏", sub, splitKey) {
			a.splitOpen()
		}
		winSub := "在独立副窗看直播、长视频或小说，主屏保持 100% 宽度"
		if sideable(a.mode) {
			winSub = "把当前频道弹出到副屏独立窗口，主屏切换看其他内容"
		}
		if action("split-window-open", iconExternalWindow, "副屏独立窗口", winSub, "") {
			a.openSplitWindow(onOff(sideable(a.mode), a.mode, modeNone))
		}
	} else if !a.split.detached {
		if action("split-close", iconClose, "退出分屏", "副栏停止播放，只留主栏", closeKey) {
			a.splitClose()
		}
		if action("split-window-detach", iconExternalWindow, "弹出独立窗口", "把副栏弹出到独立副窗，主屏恢复 100% 宽度", "") {
			a.detachSplitWindow()
		}
		if sideable(a.mode) && action("split-pin", iconPin, "固定到分屏", "把这里在播的挪到副栏", pinKey) {
			a.splitPin()
		}
	} else {
		if action("split-close", iconClose, "关闭副窗", "关闭副屏独立窗口并停止副屏播放", closeKey) {
			a.splitClose()
		}
		if sideable(a.mode) && action("split-window-send", iconExternalWindow, "发送到副屏窗口", "把当前频道移入副屏独立窗口，主屏回到上一频道", pinKey) {
			a.openSplitWindow(a.mode)
		}
		if action("split-window-dock", iconPipBack, "收回分屏", "把副屏独立窗口收回主窗口并排显示", "") {
			a.dockSplitWindow()
		}
	}
	if action("quit", iconLogout, "退出 MyDouyin", "关闭窗口并退出程序", "") {
		if compact {
			a.quitConfirmOpen = true
		} else {
			a.quit()
		}
	}
}

func (a *app) quitConfirmDialog(c *ui.Context) {
	width, _ := c.Size()
	ui.DialogBase(c.Key("quit-confirm"), &a.quitConfirmOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Width(min(360, width-32)).Radius(16).Padding(20).Gap(12).Background(pal.popover).Label(tl("确定退出 MyDouyin？"))
		ui.Text(c, tl("确定退出 MyDouyin？")).FontSize(17).FontWeight(700).TextColor(pal.strong)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c.Key("cancel"), tl("取消")).Clicked() {
				a.quitConfirmOpen = false
			}
			if ui.Button(c.Key("confirm"), tl("退出")).Clicked() && a.quitConfirmOpen {
				a.quitConfirmOpen = false
				a.quit()
			}
		})
	})
}

func (a *app) brandMenuGroupRow(c *ui.Context, g modeGroup, groupIdx int) {
	keyText := modeGroupKeyName(groupIdx)
	if len(g.modes) == 1 {
		m := g.modes[0]
		active := a.mode == m
		subtitle := a.modeAboutOf(m).sub
		if a.split.on && m == a.split.side {
			subtitle = onOff(a.split.detached, "在副屏窗口播放 · 点这里换到主屏", "在副栏播放 · 点这里换到主栏")
		}
		row := ui.Row(c.Key("mode-row:"+m.String())).MinHeight(50).Padding(0, 8, 0, 0).Gap(4).Radius(10).AlignItems(ui.Center)
		_, _, rowOver := row.PointerPosition()
		switch {
		case row.Hovered() || rowOver:
			row.Background(pal.hover)
		case active:
			row.Background(pal.press)
		}
		row.Children(func() {
			b := ui.ButtonBase(c.Key("mode:"+m.String())).Row().Grow(1).Shrink(1).MinWidth(0).MinHeight(50).Padding(9, 4, 9, 10).Gap(10).Radius(10).
				AlignItems(ui.Center).FocusRing(false).Label(tl("切换到 " + a.modeTitle(m))).Drag(modeDrag{mode: m})
			b.Children(func() {
				ui.Image(c, a.modeLogo(m)).Size(28, 28)
				ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tl(a.modeTitle(m))).FontSize(13.5).FontWeight(onOff(active, 700, 600)).
						TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
					ui.Text(c, tl(subtitle)).FontSize(11.5).TextColor(pal.muted).SingleLine()
				})
			})
			if b.Clicked() {
				a.switchMode(m)
			}
			if b.Dragging() { // the menu and its backdrop go, for the drop targets under them
				a.brandMenuOpen = false
			}
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
				if keyText != "" {
					ui.Text(c, tl(keyText)).FontSize(11).TextColor(pal.faint).SingleLine()
				}
				ui.Box(c).Size(14, 14).Center().Children(func() {
					if active {
						ui.Icon(c, iconCheck).Size(14, 14).TextColor(pal.accent)
					}
				})
			})
		})
		return
	}

	if g.id == modeGroupPlugin {
		a.brandMenuPluginGrid(c, g, keyText)
		return
	}

	primary := a.groupPrimary(g)
	groupActive := slices.Contains(g.modes, a.mode)
	var siblings []appMode
	for _, m := range g.modes {
		if m != primary {
			siblings = append(siblings, m)
		}
	}

	row := ui.Row(c.Key("mode-group:"+g.id.String())).Height(50).Padding(0, 10, 0, 6).Gap(6).Radius(10).AlignItems(ui.Center)
	_, _, rowOver := row.PointerPosition()
	wantHover := row.Hovered() || rowOver
	// Do not morph a row's layout while a pointer button is held down; keeping
	// the pre-press layout prevents a draggable button's X from shifting
	// mid-click and being mistaken for a drag.
	hovered := a.brandMenuHover[g.id]
	if !a.brandMenuDown {
		hovered = wantHover
		a.brandMenuHover[g.id] = hovered
	}
	switch {
	case hovered:
		row.Background(pal.hover)
	case groupActive:
		row.Background(pal.press)
	}
	row.Children(func() {
		// Keep mode buttons under one stable strip container in both unhovered
		// and hovered states so pointer press/click/drag state survives the
		// transition without unmounting or resetting widget identity.
		strip := ui.Row(c.Key("mode-strip:" + g.id.String())).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center)
		if !hovered {
			strip.Height(44).Gap(6)
			strip.Children(func() {
				subtitle := a.modeAboutOf(primary).sub
				if a.split.on && primary == a.split.side {
					subtitle = onOff(a.split.detached, "在副屏窗口播放 · 点这里换到主屏", "在副栏播放 · 点这里换到主栏")
				}
				pb := ui.ButtonBase(c.Key("mode:"+primary.String())).Row().Grow(1).Shrink(1).MinWidth(0).Height(44).
					Padding(0, 4).Gap(9).Radius(8).AlignItems(ui.Center).FocusRing(false).
					Label(tl("切换到 " + a.modeTitle(primary))).Drag(modeDrag{mode: primary})
				pb.Children(func() {
					a.modeLogoWithBadge(c, primary, siblings[0], 28, 14)
					ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tl(a.modeTitle(primary))).FontSize(13.5).FontWeight(onOff(groupActive, 700, 600)).
								TextColor(onOff(groupActive, pal.strong, pal.text)).SingleLine()
							ui.Box(c).Padding(1, 5).Radius(4).Background(pal.pillBg).Shrink(0).Children(func() {
								ui.Text(c, tl(g.name)).FontSize(10).TextColor(pal.muted).SingleLine()
							})
						})
						ui.Text(c, tl(subtitle)).FontSize(11.5).TextColor(pal.muted).SingleLine()
					})
				})
				if pb.Clicked() {
					a.switchMode(primary)
				}
				if pb.Dragging() {
					a.brandMenuOpen = false
				}
				for _, sib := range siblings {
					sb := ui.ButtonBase(c.Key("mode:"+sib.String())).Size(22, 22).Radius(6).Center().FocusRing(false).
						Label(tl("切换到 "+a.modeTitle(sib))).Tooltip(tl("切换到 "+a.modeTitle(sib))).Drag(modeDrag{mode: sib}).
						Background(pal.pillBg).Border(1, onOff(a.split.on && sib == a.split.side, pal.accent, pal.hairline))
					if sb.Hovered() {
						sb.Background(pal.press)
					}
					sb.Children(func() {
						ui.Image(c, a.modeLogo(sib)).Size(15, 15)
					})
					if sb.Clicked() {
						a.switchMode(sib)
					}
					if sb.Dragging() {
						a.brandMenuOpen = false
					}
				}
			})
		} else {
			strip.Height(38).Padding(3).Gap(3).Radius(9).Background(pal.pillBg).Border(1, pal.hairline)
			strip.Children(func() {
				for _, m := range g.modes {
					selected := m == a.mode || (!groupActive && m == primary)
					name := a.modeAboutOf(m).short
					if a.split.on && m == a.split.side {
						name = name + "·副"
					}
					tb := ui.ButtonBase(c.Key("mode:"+m.String())).Row().Grow(1).Shrink(1).MinWidth(0).Height(32).
						Padding(0, 6).Gap(5).Radius(7).AlignItems(ui.Center).Justify(ui.Center).FocusRing(false).
						Label(tl("切换到 " + a.modeTitle(m))).Drag(modeDrag{mode: m})
					switch {
					case tb.Hovered():
						tb.Background(pal.press)
					case selected:
						tb.Background(pal.raised).Border(1, pal.hairline)
					}
					tb.Children(func() {
						ui.Image(c, a.modeLogo(m)).Size(16, 16)
						ui.Text(c, tl(name)).FontSize(12.5).FontWeight(onOff(selected, 700, 500)).
							TextColor(onOff(selected || tb.Hovered(), pal.strong, pal.text)).SingleLine()
					})
					if tb.Clicked() {
						a.switchMode(m)
					}
					if tb.Dragging() {
						a.brandMenuOpen = false
					}
				}
			})
		}

		ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			if keyText != "" {
				ui.Text(c, tl(keyText)).FontSize(11).TextColor(pal.faint).SingleLine()
			}
			ui.Box(c).Size(14, 14).Center().Children(func() {
				if groupActive {
					ui.Icon(c, iconCheck).Size(14, 14).TextColor(pal.accent)
				}
			})
		})
	})
}

// pluginGridColumns is how many plugins a row of the brand menu's 插件 holds.
const pluginGridColumns = 4

// brandMenuPluginGrid is the brand menu's 插件: every plugin a tile of its
// logo and short name, pluginGridColumns a row, as many rows as it takes,
// under a line naming the group with its ⌘ key.
func (a *app) brandMenuPluginGrid(c *ui.Context, g modeGroup, keyText string) {
	groupActive := slices.Contains(g.modes, a.mode)
	ui.Column(c.Key("mode-group:"+g.id.String())).Padding(6, 6, 6, 6).Gap(4).Radius(10).
		Background(onOff(groupActive, pal.press, ui.RGBA(0, 0, 0, 0))).Children(func() {
		ui.Row(c).Height(20).Padding(0, 4, 0, 4).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(g.name)).FontSize(11.5).FontWeight(600).TextColor(pal.muted).SingleLine()
			ui.Box(c).Grow(1)
			if keyText != "" {
				ui.Text(c, tl(keyText)).FontSize(11).TextColor(pal.faint).SingleLine()
			}
			ui.Box(c).Size(14, 14)
		})
		for start := 0; start < len(g.modes); start += pluginGridColumns {
			row := g.modes[start:min(start+pluginGridColumns, len(g.modes))]
			ui.Row(c).Gap(4).Children(func() {
				for _, m := range row {
					a.brandMenuPluginTile(c, m)
				}
				for range pluginGridColumns - len(row) { // keep the columns where full rows have them
					ui.Box(c).Grow(1).Shrink(1).MinWidth(0)
				}
			})
		}
	})
}

func (a *app) brandMenuPluginTile(c *ui.Context, m appMode) {
	active := a.mode == m
	name := a.modeAboutOf(m).short
	title := a.modeTitle(m)
	b := ui.ButtonBase(c.Key("mode:"+m.String())).Column().Grow(1).Shrink(1).MinWidth(0).Height(62).
		Padding(8, 4, 6, 4).Gap(5).Radius(9).AlignItems(ui.Center).FocusRing(false).
		Label(tl("切换到 " + title)).Tooltip(tl(title)).Drag(modeDrag{mode: m})
	switch {
	case b.Hovered() || b.FocusVisible():
		b.Background(pal.hover).Border(1, pal.hairline)
	case active:
		b.Background(pal.raised).Border(1, pal.accent)
	case a.split.on && m == a.split.side: // playing in the side pane
		b.Border(1, pal.accent.Alpha(0.5))
	}
	b.Children(func() {
		ui.Image(c, a.modeLogo(m)).Size(28, 28)
		ui.Text(c, tl(name)).FontSize(11.5).FontWeight(onOff(active, 700, 500)).
			TextColor(onOff(active, pal.strong, pal.text)).SingleLine().MaxWidth(60)
	})
	if b.Clicked() {
		a.switchMode(m)
	}
	if b.Dragging() { // the menu and its backdrop go, for the drop targets under them
		a.brandMenuOpen = false
	}
}

// modeDock slides out after dockDwell at the window's left edge and
// retracts after dockLinger away from it.
type modeDock struct {
	edgeAt      time.Time // when the pointer came to the edge; zero away from it
	awayAt      time.Time // when the pointer left the dock out; zero near it
	open        bool
	hoverOn     bool        // whether a multi-mode group's sibling flyout pill is showing
	hoverGroup  modeGroupID // active flyout group id
	hoverY      float32     // vertical center of the hovered multi-mode tile
	flyoutRect  ui.Rect     // last laid-out bounds of the flyout pill
	hoverAwayAt time.Time   // grace period before hiding flyout after pointer leaves corridor
}

const (
	dockEdge         = 6   // how near the left edge the pointer brings the dock out
	dockReach        = 96  // how near it the pointer keeps the dock out: its width and a margin
	dockFlyoutReach  = 360 // widened reach while a sibling flyout pill is open
	dockDwell        = 150 * time.Millisecond
	dockLinger       = 400 * time.Millisecond
	dockFlyoutLinger = 180 * time.Millisecond
)

var dockMotion = ui.ElementTransition{
	Duration: 160 * time.Millisecond,
	Ease:     smoothstep,
	Enter:    &ui.Motion{X: -12},
	Exit:     &ui.Motion{X: -12},
}

// edgeDock brings the dock out, or puts it away, by where the pointer is
// in the window (px, py, over), and draws it while it is out. offered is true
// when leftEdge grants the window's left edge to the cross-mode switcher.
func (a *app) edgeDock(c *ui.Context, px, py float32, over, offered bool) {
	d := &a.edge
	if !offered || a.dockOff {
		*d = modeDock{}
		return
	}
	now := c.Now()
	wait := func(since *time.Time, dur time.Duration) bool {
		if since.IsZero() {
			*since = now
		}
		left := dur - now.Sub(*since)
		if left > 0 {
			c.After(left)
		}
		return left > 0
	}
	reach := float32(dockReach)
	if d.hoverOn {
		reach = max(float32(dockFlyoutReach), d.flyoutRect.X+d.flyoutRect.W+24)
	}
	switch {
	case !d.open && over && px <= dockEdge:
		if !wait(&d.edgeAt, dockDwell) {
			*d = modeDock{open: true}
		}
	case !d.open:
		d.edgeAt = time.Time{}
	case over && px <= reach:
		d.awayAt = time.Time{}
	case !wait(&d.awayAt, dockLinger):
		*d = modeDock{}
	}
	_, h := c.Size()
	groups := a.visibleModeGroups()
	var hoveredAny, hoveredMulti bool
	var hoveredGroup modeGroupID
	var hoveredY float32
	ui.Column(c.Key("mode-dock-rail")).Absolute().Top(0).Bottom(0).Left(8).Justify(ui.Center).ZIndex(65).
		HitTest(func(float32, float32, ui.Rect) bool { return false }).Children(func() {
		if !d.open {
			return
		}
		ui.Scroll(c.Key("mode-dock")).MaxHeight(h-16).Padding(6).Gap(4).Radius(14).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow).
			Transition(dockMotion).Label(tl("切换模式")).Children(func() {
			for idx, g := range groups {
				if y, ok := a.dockItem(c, g, idx); ok {
					hoveredAny = true
					if len(g.modes) > 1 {
						hoveredMulti = true
						hoveredGroup = g.id
						hoveredY = y
					}
				}
			}
		})
	})
	if !d.open {
		return
	}

	switch {
	case hoveredMulti:
		d.hoverOn = true
		d.hoverGroup = hoveredGroup
		d.hoverAwayAt = time.Time{}
		if hoveredY > 0 {
			d.hoverY = hoveredY
		} else if py > 0 {
			d.hoverY = py
		}
	case hoveredAny:
		d.hoverOn = false
		d.flyoutRect = ui.Rect{}
		d.hoverAwayAt = time.Time{}
	case d.hoverOn:
		dy := py - d.hoverY
		if dy < 0 {
			dy = -dy
		}
		inFlyout := over && ((d.flyoutRect.W > 0 && nearby(d.flyoutRect, px, py, 14)) || (px <= max(350, d.flyoutRect.X+d.flyoutRect.W+14) && d.hoverY > 0 && dy <= 36))
		if inFlyout {
			d.hoverAwayAt = time.Time{}
		} else if !wait(&d.hoverAwayAt, dockFlyoutLinger) {
			d.hoverOn = false
			d.flyoutRect = ui.Rect{}
			d.hoverAwayAt = time.Time{}
		}
	}
	if !d.hoverOn {
		return
	}

	var flyGroup modeGroup
	for _, g := range groups {
		if g.id == d.hoverGroup && len(g.modes) > 1 {
			flyGroup = g
			break
		}
	}
	if len(flyGroup.modes) < 2 {
		d.hoverOn = false
		d.flyoutRect = ui.Rect{}
		return
	}

	top := d.hoverY - 22
	if maxTop := max(float32(8), h-52); top > maxTop {
		top = maxTop
	}
	if top < 8 {
		top = 8
	}
	flyout := ui.Row(c.Key("mode-dock-flyout")).Absolute().Left(76).Top(top).ZIndex(66).
		Padding(5).Gap(4).Radius(12).AlignItems(ui.Center).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow)
	if r := flyout.Bounds(); r.W > 0 {
		d.flyoutRect = r
	}
	flyout.Children(func() {
		for _, m := range flyGroup.modes {
			active := m == a.mode
			info := a.modeAboutOf(m)
			name := info.short
			about := info.sub
			if a.split.on && m == a.split.side {
				name, about = name+"·副", "在副栏播放 · 点这里换到主栏"
			}
			tb := ui.ButtonBase(c.Key("dock-tab:"+m.String())).Row().Height(34).Padding(0, 10).Gap(6).Radius(8).
				AlignItems(ui.Center).FocusRing(false).Label(tl("切换到 " + a.modeTitle(m))).
				Tooltip(tl(a.modeTitle(m) + " · " + about + "（" + a.modeKeyName(m) + "）")).
				Drag(modeDrag{mode: m})
			switch {
			case tb.Hovered():
				tb.Background(pal.hover)
			case active:
				tb.Background(pal.press)
			}
			tb.Children(func() {
				ui.Image(c, a.modeLogo(m)).Size(20, 20)
				ui.Text(c, tl(name)).FontSize(12.5).FontWeight(onOff(active, 600, 500)).
					TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
			})
			if tb.Clicked() {
				a.edge = modeDock{}
				a.switchMode(m)
			}
			if tb.Dragging() {
				a.edge = modeDock{}
			}
		}
	})
}

// dockItem is g in the edge dock: its primary logo (with a corner sibling badge
// for multi-mode groups) and short name, returning its vertical center and
// whether the pointer is over it.
func (a *app) dockItem(c *ui.Context, g modeGroup, groupIdx int) (centerY float32, hovered bool) {
	primary := a.groupPrimary(g)
	active := slices.Contains(g.modes, a.mode)
	multi := len(g.modes) > 1
	pInfo := a.modeAboutOf(primary)
	name := pInfo.short
	if multi {
		name = g.short
	}
	about := pInfo.sub
	if a.split.on && primary == a.split.side {
		name, about = pInfo.short+"·副", "在副栏播放 · 点这里换到主栏"
	} else if a.split.on && slices.Contains(g.modes, a.split.side) {
		name = g.short + "·副"
	}
	b := ui.ButtonBase(c.Key("dock:" + primary.String())).Column().Width(60).PaddingY(7).Gap(4).Radius(10).
		AlignItems(ui.Center).Label(tl("切换到 " + a.modeTitle(primary))).Tooltip(tl(a.modeTitle(primary) + " · " + about + "（" + modeGroupKeyName(groupIdx) + "）")).
		Drag(modeDrag{mode: primary})
	_, _, tileOver := b.PointerPosition()
	hovered = b.Hovered() || tileOver
	if r := b.Bounds(); r.H > 0 {
		centerY = r.Y + r.H/2
	}
	switch {
	case hovered || (multi && a.edge.hoverOn && a.edge.hoverGroup == g.id):
		b.Background(pal.hover)
	case active:
		b.Background(pal.press)
	}
	b.Children(func() {
		if multi {
			sib := g.modes[0]
			if sib == primary {
				sib = g.modes[1]
			}
			a.modeLogoWithBadge(c, primary, sib, 26, 13)
		} else {
			ui.Image(c, a.modeLogo(primary)).Size(26, 26)
		}
		ui.Text(c, tl(name)).FontSize(11).FontWeight(onOff(active, 600, 400)).TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
	})
	if b.Clicked() {
		a.edge = modeDock{}
		a.switchMode(primary)
	}
	if b.Dragging() {
		a.edge = modeDock{}
	}
	return centerY, hovered
}

// modeSettings is 设置 → 频道与账号's mode ordering, visibility, launch page
// and edge dock controls (#197).
func (a *app) modeSettings(c *ui.Context, group func(string, func()), row func(string, string, func()), seg func(string, string, string, []string, func(string))) {
	a.ensurePluginRegistry()
	group("频道顺序与显示", func() {
		ms := a.modes.ordered()
		lastShown := len(a.modes.shown()) == 1
		moveBtn := func(key string, icon *ui.SVG, label string, disabled bool) bool {
			b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(6).Center().FocusRing(false).
				Disabled(disabled).Label(tl(label)).Border(1, pal.hairline)
			if disabled {
				b.Opacity(0.32)
			} else if b.Hovered() || b.FocusVisible() {
				b.Background(pal.press)
			} else {
				b.Background(pal.pillBg)
			}
			b.Children(func() {
				ui.Icon(c, icon).Size(13, 13).TextColor(onOff(b.Hovered() && !disabled, pal.strong, pal.muted))
			})
			return !disabled && b.Clicked()
		}
		for i, m := range ms {
			title := a.modeTitle(m)
			row(title, a.modeAboutOf(m).sub, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if moveBtn("mode-up:"+m.String(), iconChevronUp, title+" 上移", i == 0) {
						a.modes.move(m, -1)
					}
					if moveBtn("mode-down:"+m.String(), iconChevronDown, title+" 下移", i == len(ms)-1) {
						a.modes.move(m, 1)
					}
					shown := !a.modes.isHidden(m)
					sw := ui.Switch(c.Key("mode-shown:"+m.String()), &shown).Label(tl("显示 " + title)).Disabled(shown && lastShown)
					if sw.Changed() {
						a.modes.hide(m, !shown)
					}
				})
			})
		}
		row("恢复默认", "顺序和显示同时用于左上角的模式菜单、左边缘浮窗和「循环切换模式」快捷键，至少留一个", func() {
			order, hidden := a.modes.names()
			if ui.Button(c.Key("modes-reset"), tl("恢复默认")).Disabled(order == nil && hidden == nil).Clicked() {
				a.modes.reset()
			}
		})
	})
	group("启动与快捷切换", func() {
		row("左边缘呼出频道浮窗", "播放时把鼠标停在窗口最左边，弹出频道列表", func() {
			on := !a.dockOff
			if ui.Switch(c.Key("edgeDock"), &on).Label(tl("左边缘模式浮窗开关")).Changed() {
				a.dockOff = !on
			}
		})
	})
}
