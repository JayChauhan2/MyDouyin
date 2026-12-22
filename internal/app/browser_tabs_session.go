package app

import (
	"errors"
	"strings"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hg"
)

func init() {
	quickOpenModeFn = func(a *app, mode appMode) { a.quickOpenMode(mode) }
}

// browser_tabs_session.go owns multi-instance tab creation, active-tab mounting,
// non-disruptive simultaneous background playback, visual detachment on tab
// switches, explicit suspension (for sleep/close/teardown), duplicate/pin/mute,
// non-disruptive background execution, and closed-tab restoration.

func (a *app) nextBrowserTabID() uint64 {
	a.browser.nextID++
	return a.browser.nextID
}

func (a *app) browserTabByID(id uint64) *browserTab {
	if id == 0 {
		return nil
	}
	for _, t := range a.browser.tabs {
		if t != nil && t.id == id {
			return t
		}
	}
	return nil
}

// setBrowserMode toggles desktop Browser Tab Mode on or off without losing the
// active session.
func (a *app) setBrowserMode(on bool) {
	if a.browser.on == on {
		if on && len(a.browser.tabs) == 0 {
			a.browserBootstrapInitialTab()
		}
		return
	}
	if on {
		a.browser.on = true
		if a.browser.layout == "" {
			a.browser.layout = browserTabsTop
		}
		if len(a.browser.tabs) == 0 {
			a.browserBootstrapInitialTab()
		}
	} else {
		a.browserTeardownToClassic()
		a.browser.on = false
	}
	a.saveSettings()
	a.redraw()
}

func (a *app) toggleBrowserMode() {
	a.setBrowserMode(!a.browser.on)
}

func (a *app) browserTabOpenPosition() browserTabOpenPosition {
	return normalizeBrowserTabOpenPosition(string(a.browser.openPosition))
}

func (a *app) setBrowserTabOpenPosition(position browserTabOpenPosition) {
	a.browser.openPosition = normalizeBrowserTabOpenPosition(string(position))
	a.saveSettings()
	a.redraw()
}

func (a *app) setBrowserTabLayout(layout browserTabLayout) {
	a.browser.layout = normalizeBrowserTabLayout(string(layout))
	a.saveSettings()
	a.redraw()
}

func (a *app) browserBootstrapInitialTab() {
	id := a.nextBrowserTabID()
	tab := &browserTab{
		id:           id,
		kind:         browserTabMode,
		mode:         a.mode,
		pluginID:     a.activePluginID,
		lastActiveAt: a.clockNow(),
	}
	if a.mode.isPlugin() && tab.pluginID == "" {
		tab.pluginID = a.resolvePluginID(a.mode)
	}
	a.browserCaptureCurrentIntoTab(tab)
	a.browser.tabs = []*browserTab{tab}
	a.browser.activeID = id
}

func (a *app) browserTabHasSession(t *browserTab) bool {
	if t == nil || t.kind != browserTabMode {
		return false
	}
	switch t.mode {
	case modeBili:
		return t.bili != nil
	case modeYouTube:
		return t.yt != nil
	case modeHongguo:
		return t.hg != nil
	case modeFanqie:
		return t.fq != nil
	case modeRenren:
		return t.rr != nil
	case modeTVBox:
		return t.tv != nil
	case modeLive:
		return t.ml != nil
	case modeXimalaya:
		return t.xm != nil
	case modeDouyin, modeTikTok:
		return t.short != nil
	default:
		if t.mode.isPlugin() {
			return t.plugin != nil
		}
		return false
	}
}

func (a *app) browserDetachTabSession(t *browserTab) {
	if t == nil {
		return
	}
	t.short = nil
	t.bili = nil
	t.yt = nil
	t.hg = nil
	t.fq = nil
	t.rr = nil
	t.tv = nil
	t.ml = nil
	t.xm = nil
	t.plugin = nil
}

func (a *app) browserCaptureCurrentIntoTab(t *browserTab) {
	if t == nil || t.kind == browserTabNew {
		return
	}
	t.mode = a.mode
	if a.mode.isPlugin() {
		t.pluginID = a.resolvePluginID(a.mode)
	} else {
		t.pluginID = ""
	}
	switch a.mode {
	case modeBili:
		t.bili = a.bili
		if a.bili != nil {
			if a.browser.sharedBili == nil {
				a.browser.sharedBili = a.bili
			}
			a.browserSyncBiliAuthOut(a.bili)
		}
	case modeYouTube:
		t.yt = a.yt
		if a.yt != nil {
			if a.browser.sharedYT == nil {
				a.browser.sharedYT = a.yt
			}
			a.browserSyncYTAuthOut(a.yt)
		}
	case modeHongguo:
		t.hg = a.hg
		if a.hg != nil && a.browser.sharedHG == nil {
			a.browser.sharedHG = a.hg
		}
	case modeFanqie:
		t.fq = a.fq
		if a.fq != nil && a.browser.sharedFQ == nil {
			a.browser.sharedFQ = a.fq
		}
	case modeRenren:
		t.rr = a.rr
		if a.rr != nil && a.browser.sharedRR == nil {
			a.browser.sharedRR = a.rr
		}
	case modeTVBox:
		t.tv = a.tv
		if a.tv != nil && a.browser.sharedTV == nil {
			a.browser.sharedTV = a.tv
		}
	case modeLive:
		t.ml = a.ml
		if a.ml != nil && a.browser.sharedML == nil {
			a.browser.sharedML = a.ml
		}
	case modeXimalaya:
		t.xm = a.xm
		if a.xm != nil && a.browser.sharedXM == nil {
			a.browser.sharedXM = a.xm
		}
	case modeDouyin:
		stacks := a.stacks
		if stacks == nil {
			stacks = map[*page][]*page{}
		}
		tabPages := a.tabPages
		if tabPages == nil {
			tabPages = map[int]*page{}
		}
		t.short = &shortTabSession{
			mode:        modeDouyin,
			pages:       a.pages,
			stacks:      stacks,
			query:       a.query,
			paused:      a.paused,
			held:        a.held,
			sheet:       a.sheet,
			picks:       a.picks,
			feed:        a.feed,
			home:        a.home,
			orbitPicks:  a.orbitPicks,
			follow:      a.follow,
			friends:     a.friends,
			live:        a.live,
			drama:       a.drama,
			mine:        a.mine,
			mineTab:     a.mineTab,
			mineFrom:    a.mineFrom,
			tab:         a.tab,
			tabPages:    tabPages,
			liveChat:    a.liveChat,
			theater:     a.theater,
			theaterPrev: a.theaterPrev,
		}
	case modeTikTok:
		stacks := a.stacks
		if stacks == nil {
			stacks = map[*page][]*page{}
		}
		t.short = &shortTabSession{
			mode:        modeTikTok,
			pages:       a.pages,
			stacks:      stacks,
			query:       a.query,
			paused:      a.paused,
			held:        a.held,
			sheet:       a.sheet,
			feed:        a.ttFeed,
			follow:      a.ttFollow,
			live:        a.ttLive,
			mine:        a.mine,
			mineTab:     a.mineTab,
			mineFrom:    a.mineFrom,
			liveChat:    a.liveChat,
			theater:     a.theater,
			theaterPrev: a.theaterPrev,
		}
	default:
		if a.mode.isPlugin() {
			p := a.activePlugin()
			t.plugin = p
			if p != nil {
				if a.browser.sharedPlugins == nil {
					a.browser.sharedPlugins = map[string]*pluginApp{}
				}
				if a.browser.sharedPlugins[t.pluginID] == nil {
					a.browser.sharedPlugins[t.pluginID] = p
				}
			}
		}
	}
}

func (a *app) browserCaptureStage(t *browserTab) {
	if t == nil || t.kind != browserTabMode || a.split.on {
		return
	}
	var m modeMemory
	switch {
	case a.fullScreen():
		m.stage, m.theaterPrev = modeStageFullScreen, a.theaterPrev
	case a.theater && !a.autoTheater:
		m.stage = modeStageTheater
	}
	if m.stage != modeStageNormal && a.canRestoreModeStage() {
		t.stage = m
	} else {
		t.stage = modeMemory{}
	}
}

func (a *app) browserSyncBiliAuthOut(b *biliApp) {
	s := a.browser.sharedBili
	if s == nil || b == nil || s == b {
		return
	}
	if b.acctGen > s.acctGen || (b.authChecked && !s.authChecked) {
		s.authChecked = b.authChecked
		s.acctGen = b.acctGen
		s.signedIn = b.signedIn
		s.account = b.account
	}
}

func (a *app) browserSyncBiliAuthIn(b *biliApp) {
	s := a.browser.sharedBili
	if s == nil || b == nil || s == b {
		return
	}
	if s.acctGen > b.acctGen || (s.authChecked && !b.authChecked) {
		b.authChecked = s.authChecked
		b.acctGen = s.acctGen
		b.signedIn = s.signedIn
		b.account = s.account
	}
}

func (a *app) browserSyncYTAuthOut(y *ytApp) {
	s := a.browser.sharedYT
	if s == nil || y == nil || s == y {
		return
	}
	if y.accountGen > s.accountGen || (y.authChecked && !s.authChecked) {
		s.authChecked = y.authChecked
		s.accountGen = y.accountGen
		s.signedIn = y.signedIn
		s.account = y.account
	}
}

func (a *app) browserSyncYTAuthIn(y *ytApp) {
	s := a.browser.sharedYT
	if s == nil || y == nil || s == y {
		return
	}
	if s.accountGen > y.accountGen || (s.authChecked && !y.authChecked) {
		y.authChecked = s.authChecked
		y.accountGen = s.accountGen
		y.signedIn = s.signedIn
		y.account = s.account
	}
}

// --- Shared canonical instance accessors (preserve active foreground pointers) ---

func (a *app) browserEnsureSharedBili() *biliApp {
	if a.browser.sharedBili != nil {
		return a.browser.sharedBili
	}
	if a.bili != nil {
		a.browser.sharedBili = a.bili
		return a.bili
	}
	prev := a.bili
	a.bili = nil
	s := a.ensureBili()
	a.browser.sharedBili = s
	a.bili = prev
	return s
}

func (a *app) browserEnsureSharedYT() *ytApp {
	if a.browser.sharedYT != nil {
		return a.browser.sharedYT
	}
	if a.yt != nil {
		a.browser.sharedYT = a.yt
		return a.yt
	}
	prev := a.yt
	a.yt = nil
	s := a.ensureYT()
	a.browser.sharedYT = s
	a.yt = prev
	return s
}

func (a *app) browserEnsureSharedHG() *hgApp {
	if a.browser.sharedHG != nil {
		return a.browser.sharedHG
	}
	if a.hg != nil {
		a.browser.sharedHG = a.hg
		return a.hg
	}
	prev := a.hg
	a.hg = nil
	s := a.ensureHG()
	a.browser.sharedHG = s
	a.hg = prev
	return s
}

func (a *app) browserEnsureSharedFQ() *fqApp {
	if a.browser.sharedFQ != nil {
		return a.browser.sharedFQ
	}
	if a.fq != nil {
		a.browser.sharedFQ = a.fq
		return a.fq
	}
	prev := a.fq
	a.fq = nil
	s := a.ensureFQ()
	a.browser.sharedFQ = s
	a.fq = prev
	return s
}

func (a *app) browserEnsureSharedRR() *rrApp {
	if a.browser.sharedRR != nil {
		return a.browser.sharedRR
	}
	if a.rr != nil {
		a.browser.sharedRR = a.rr
		return a.rr
	}
	prev := a.rr
	a.rr = nil
	s := a.ensureRR()
	a.browser.sharedRR = s
	a.rr = prev
	return s
}

func (a *app) browserEnsureSharedTV() *tvApp {
	if a.browser.sharedTV != nil {
		return a.browser.sharedTV
	}
	if a.tv != nil {
		a.browser.sharedTV = a.tv
		return a.tv
	}
	prev := a.tv
	a.tv = nil
	s := a.ensureTV()
	a.browser.sharedTV = s
	a.tv = prev
	return s
}

func (a *app) browserEnsureSharedML() *liveApp {
	if a.browser.sharedML != nil {
		return a.browser.sharedML
	}
	if a.ml != nil {
		a.browser.sharedML = a.ml
		return a.ml
	}
	// ensureLive calls ensureBili().svc and ensureYT().svc; preserve foreground pointers.
	prevML, prevBili, prevYT := a.ml, a.bili, a.yt
	a.ml = nil
	s := a.ensureLive()
	a.browser.sharedML = s
	if a.browser.sharedBili == nil && a.bili != nil {
		a.browser.sharedBili = a.bili
	}
	if a.browser.sharedYT == nil && a.yt != nil {
		a.browser.sharedYT = a.yt
	}
	a.ml = prevML
	if prevBili != nil {
		a.bili = prevBili
	}
	if prevYT != nil {
		a.yt = prevYT
	}
	return s
}

func (a *app) browserEnsureSharedXM() *xmApp {
	if a.browser.sharedXM != nil {
		return a.browser.sharedXM
	}
	if a.xm != nil {
		a.browser.sharedXM = a.xm
		return a.xm
	}
	prev := a.xm
	a.xm = nil
	s := a.ensureXM()
	a.browser.sharedXM = s
	a.xm = prev
	return s
}

func (a *app) browserEnsureSharedPlugin(id string) *pluginApp {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	if a.browser.sharedPlugins == nil {
		a.browser.sharedPlugins = map[string]*pluginApp{}
	}
	if s := a.browser.sharedPlugins[id]; s != nil {
		return s
	}
	if a.plugins != nil && a.plugins[id] != nil {
		a.browser.sharedPlugins[id] = a.plugins[id]
		return a.plugins[id]
	}
	var prev *pluginApp
	if a.plugins != nil {
		prev = a.plugins[id]
		delete(a.plugins, id)
	}
	s := a.ensurePlugin(id)
	if s != nil {
		a.browser.sharedPlugins[id] = s
	}
	if a.plugins != nil {
		if prev != nil {
			a.plugins[id] = prev
		} else {
			delete(a.plugins, id)
		}
	}
	return s
}

// --- Isolated per-tab instance constructors ---

func (a *app) browserNewBiliInstance() *biliApp {
	shared := a.browserEnsureSharedBili()
	b := newBiliApp(a.biliConfig())
	if a.biliSidebar.hidden["home"] {
		b.root = a.firstBiliRoot()
	}
	if shared != nil {
		b.svc = shared.svc
		b.img = shared.img
		b.sponsor = shared.sponsor
		b.prefsLoaded = shared.prefsLoaded
		b.recSrc = shared.recSrc
		b.filter = shared.filter
		b.authChecked = shared.authChecked
		b.acctGen = shared.acctGen
		b.signedIn = shared.signedIn
		b.account = shared.account
	}
	return b
}

func (a *app) browserNewYTInstance() *ytApp {
	shared := a.browserEnsureSharedYT()
	y := newYTApp(a.ytConfig())
	if shared != nil {
		y.svc = shared.svc
		y.img = shared.img
		y.downloads = shared.downloads
		y.authChecked = shared.authChecked
		y.accountGen = shared.accountGen
		y.signedIn = shared.signedIn
		y.account = shared.account
	}
	return y
}

func (a *app) browserNewHGInstance() *hgApp {
	shared := a.browserEnsureSharedHG()
	h := newHGApp(a.hgConfig())
	if shared != nil {
		h.svc = shared.svc
		h.hist = shared.hist
		h.res = shared.res
		h.img = shared.img
		h.err = shared.err
		h.shareChats = shared.shareChats
		h.auth.api = shared.auth.api
		h.auth.checked = shared.auth.checked
		h.auth.gen = shared.auth.gen
		h.auth.signedIn = shared.auth.signedIn
		h.auth.account = shared.auth.account
	}
	return h
}

func (a *app) browserNewFQInstance() *fqApp {
	shared := a.browserEnsureSharedFQ()
	f := newFQApp(a.fqConfig())
	if shared != nil {
		f.svc = shared.svc
		f.img = shared.img
		f.imgHTTP = shared.imgHTTP
		f.err = shared.err
		if f.svc != nil {
			f.reloadLocal()
		}
	}
	return f
}

func (a *app) browserNewRRInstance() *rrApp {
	shared := a.browserEnsureSharedRR()
	r := newRRApp(a.rrConfig())
	if shared != nil {
		r.svc = shared.svc
		r.img = shared.img
		r.authChecked = shared.authChecked
		r.signedIn = shared.signedIn
		r.account = shared.account
	}
	return r
}

func (a *app) browserNewTVInstance() *tvApp {
	shared := a.browserEnsureSharedTV()
	if shared == nil {
		return newTVApp(a.tvConfig(), nil, nil)
	}
	tv := newTVApp(a.tvConfig(), shared.svc, shared.store)
	tv.img = shared.img
	tv.activeSub = shared.activeSub
	tv.activeSubID = shared.activeSubID
	tv.activeSiteKey = shared.activeSiteKey
	tv.loaded = shared.loaded
	return tv
}

func (a *app) browserNewLiveInstance() *liveApp {
	shared := a.browserEnsureSharedML()
	l := newLiveApp(!a.liveDanmakuOff)
	if shared != nil {
		l.hub = shared.hub
		l.svc = shared.svc
		l.follows = shared.follows
		l.httpClient = shared.httpClient
		l.mediaClient = shared.mediaClient
		l.img = shared.img
		l.err = shared.err
		_ = l.overseasProxy.Set(a.proxyURL)
		l.overseasClient = shared.overseasClient
		l.overseasMedia = shared.overseasMedia
		shared.cookieMu.RLock()
		l.huyaCookieStr = shared.huyaCookieStr
		l.douyuCookieStr = shared.douyuCookieStr
		l.huyaLoggedIn = shared.huyaLoggedIn
		l.douyuLoggedIn = shared.douyuLoggedIn
		shared.cookieMu.RUnlock()
	}
	return l
}

func (a *app) browserNewXMInstance() *xmApp {
	shared := a.browserEnsureSharedXM()
	if shared == nil {
		return newXMApp(a.xmConfig(), nil)
	}
	x := newXMApp(a.xmConfig(), shared.svc)
	x.img = shared.img
	x.signedIn = shared.signedIn
	x.session = shared.session
	return x
}

func (a *app) browserNewPluginInstance(id string) *pluginApp {
	shared := a.browserEnsureSharedPlugin(id)
	if shared == nil {
		return nil
	}
	p := newPluginApp(id, shared.manifest, shared.inst, shared.hist, shared.proxyURL)
	p.img = shared.img
	p.bookSource = shared.bookSource
	p.authChecked = shared.authChecked
	p.authInfo = shared.authInfo
	p.webSession = shared.webSession
	return p
}

func (a *app) browserNewShortSession(m appMode) *shortTabSession {
	if m == modeTikTok {
		c := a.tt
		if c == nil {
			c = a.ensureTikTokClient()
		}
		var feed, follow, live *page
		if c != nil {
			feed = &page{title: "For You", next: c.Feed}
			follow = &page{title: "关注", next: c.FollowFeed(), grid: true, restart: c.FollowFeed}
			live = &page{title: "直播", next: c.LiveRooms(), grid: true, liveOnly: true, restart: c.LiveRooms, covers: liveCovers}
		} else {
			feed = &page{title: "For You"}
			follow = &page{title: "关注", grid: true}
			live = &page{title: "直播", grid: true, liveOnly: true, covers: liveCovers}
		}
		return &shortTabSession{
			mode:   modeTikTok,
			pages:  []*page{feed},
			stacks: map[*page][]*page{},
			feed:   feed,
			follow: follow,
			live:   live,
		}
	}

	var feed, picks, home, orbitPicks, follow, friends, live, drama *page
	if a.c != nil {
		feed = &page{title: "推荐", next: a.c.Feed}
		picks = picksPage(a.c, "精选", 0)
		home = &page{title: "引力场", grid: true}
		orbitPicks = a.orbitPicksPage(a.c)
		follow = a.followPage(a.c.FollowFeed)
		friends = &page{title: "朋友", next: a.c.FriendFeed(), grid: true, restart: a.c.FriendFeed}
		live = &page{title: "直播", next: a.c.LiveRooms(), grid: true, liveOnly: true, restart: a.c.LiveRooms, covers: liveCovers}
		drama = picksPage(a.c, "短剧", 300214)
	} else {
		feed = &page{title: "推荐"}
		picks = &page{title: "精选", grid: true}
		home = &page{title: "引力场", grid: true}
		orbitPicks = &page{title: "精选", grid: true}
		follow = &page{title: "关注", grid: true}
		friends = &page{title: "朋友", grid: true}
		live = &page{title: "直播", grid: true, liveOnly: true, covers: liveCovers}
		drama = &page{title: "短剧", grid: true}
	}
	a.applyFeedGridPref(feed)
	root := home
	switch a.launchPage {
	case "picks":
		root = picks
	case "feed":
		root = feed
	}
	return &shortTabSession{
		mode:       modeDouyin,
		pages:      []*page{root},
		stacks:     map[*page][]*page{},
		picks:      picks,
		feed:       feed,
		home:       home,
		orbitPicks: orbitPicks,
		follow:     follow,
		friends:    friends,
		live:       live,
		drama:      drama,
		tabPages:   map[int]*page{0: picks},
	}
}

func (a *app) browserEnsureTabSession(t *browserTab) {
	if t == nil || t.kind != browserTabMode || a.browserTabHasSession(t) {
		return
	}
	switch t.mode {
	case modeBili:
		t.bili = a.browserNewBiliInstance()
	case modeYouTube:
		t.yt = a.browserNewYTInstance()
	case modeHongguo:
		t.hg = a.browserNewHGInstance()
	case modeFanqie:
		t.fq = a.browserNewFQInstance()
	case modeRenren:
		t.rr = a.browserNewRRInstance()
	case modeTVBox:
		t.tv = a.browserNewTVInstance()
	case modeLive:
		t.ml = a.browserNewLiveInstance()
	case modeXimalaya:
		t.xm = a.browserNewXMInstance()
	case modeDouyin, modeTikTok:
		t.short = a.browserNewShortSession(t.mode)
	default:
		if t.mode.isPlugin() {
			if t.pluginID == "" {
				t.pluginID = a.resolvePluginID(t.mode)
			}
			t.plugin = a.browserNewPluginInstance(t.pluginID)
		}
	}
}

// --- Shared image cache detection & Instant Suspend ---

func (a *app) splitUsesImg(im *images) bool {
	if !a.split.on || im == nil {
		return false
	}
	switch a.split.side {
	case modeBili:
		return a.bili != nil && a.bili.img == im
	case modeYouTube:
		return a.yt != nil && a.yt.img == im
	case modeHongguo:
		return a.hg != nil && a.hg.img == im
	case modeFanqie:
		return a.fq != nil && a.fq.img == im
	case modeRenren:
		return a.rr != nil && a.rr.img == im
	case modeTVBox:
		return a.tv != nil && a.tv.img == im
	case modeLive:
		return a.ml != nil && a.ml.img == im
	case modeXimalaya:
		return a.xm != nil && a.xm.img == im
	default:
		if a.split.side.isPlugin() {
			p := a.plugins[a.resolvePluginID(a.split.side)]
			return p != nil && p.img == im
		}
		return false
	}
}

func (a *app) browserOtherTabSharesImg(excludeID uint64, im *images) bool {
	if im == nil {
		return false
	}
	if a.splitUsesImg(im) {
		return true
	}
	for _, t := range a.browser.tabs {
		if t == nil || t.id == excludeID {
			continue
		}
		if (t.bili != nil && t.bili.img == im) ||
			(t.yt != nil && t.yt.img == im) ||
			(t.hg != nil && t.hg.img == im) ||
			(t.fq != nil && t.fq.img == im) ||
			(t.rr != nil && t.rr.img == im) ||
			(t.tv != nil && t.tv.img == im) ||
			(t.ml != nil && t.ml.img == im) ||
			(t.xm != nil && t.xm.img == im) ||
			(t.plugin != nil && t.plugin.img == im) {
			return true
		}
	}
	return false
}

func (a *app) browserHasOtherShortTab(excludeID uint64) bool {
	if a.split.on && (a.split.side == modeDouyin || a.split.side == modeTikTok) {
		return true
	}
	for _, t := range a.browser.tabs {
		if t != nil && t.id != excludeID && t.kind == browserTabMode && (t.mode == modeDouyin || t.mode == modeTikTok) {
			return true
		}
	}
	return false
}

func (a *app) browserHasModeTabs() bool {
	for _, t := range a.browser.tabs {
		if t != nil && t.kind == browserTabMode {
			return true
		}
	}
	return false
}

func (a *app) browserReleaseBackgroundSlot(s *slot) {
	if s == nil {
		return
	}
	s.gone = s.loading
	if s.cancel != nil {
		s.cancel()
		s.cancel, s.loading = nil, false
		s.loadGen++
	}
	if (s.vp != nil || s.live != nil || s.ap != nil) && s.v.Live == nil {
		s.resume = s.at()
		if s.seeking && s.live != nil && s.live.Seeking() {
			s.resume = s.seekTarget
		}
	}
	s.players.close()
	s.players = players{}
	s.clock.stop(a.clockNow())
	s.rewindAlbum(a.clockNow())
	s.err = nil
	s.clearDanmaku()
	s.dmLoading, s.seeking = false, false
	s.seekAt, s.seekWait, s.seekLanded, s.seekLandedAt = time.Time{}, false, false, 0
	s.dmTo = max(0, s.resume-a.dmVideoFlight()) / (32 * time.Second) * (32 * time.Second)
	s.dmFrom = s.dmTo
	s.dmGen++
}

// browserDetachTabVisuals hides ONLY visual native layers, web views, and
// transient overlays when switching away from an active tab, while keeping all
// video/audio decoders alive and continuously playing in the background.
func (a *app) browserDetachTabVisuals(t *browserTab) {
	a.mainVideo.hide()
	a.mainVideo.player = nil
	a.web.layout = false
	a.ttWeb.layout = false
	if t == nil || t.kind != browserTabMode {
		return
	}
	switch t.mode {
	case modeDouyin, modeTikTok:
		if s := t.short; s != nil && len(s.pages) > 0 && s.pages[len(s.pages)-1] != nil {
			s.pages[len(s.pages)-1].paused = s.paused
		}
	case modeBili:
		if b := t.bili; b != nil {
			b.stopPreview()
			if a.bili == b {
				a.biliCloseLogin()
			}
			b.accountOpen = false
		}
	case modeYouTube:
		if y := t.yt; y != nil {
			if a.yt == y {
				a.ytCloseLogin()
				a.ytCloseVerify()
			}
			y.accountOpen = false
			y.downloadsOpen, y.downloadOptionsOpen = false, false
			y.downloadOptions = nil
		}
	case modeHongguo:
		if h := t.hg; h != nil && a.hg == h {
			a.hgCloseAuthDialogs()
		}
	case modeFanqie:
		if f := t.fq; f != nil && a.fq == f {
			a.fqCloseDialogs()
		}
	case modeRenren:
		if r := t.rr; r != nil {
			if a.rr == r {
				a.rrCloseLogin()
			}
			r.accountOpen = false
		}
	case modeTVBox:
		if tv := t.tv; tv != nil {
			if a.tv == tv {
				a.tvClosePanLogin()
			}
			tv.subDialogOpen = false
			tv.siteMenuOpen = false
		}
	case modeLive:
		if l := t.ml; l != nil {
			if a.ml == l {
				a.liveCloseAuthDialog()
			}
			l.dmSettingsOpen = false
			for _, cell := range l.cells {
				if cell == nil {
					continue
				}
				cell.menuOpen = ""
				cell.surface.hide()
				cell.surface.player = nil
			}
		}
	case modeXimalaya:
		if x := t.xm; x != nil {
			if a.xm == x {
				a.xmCloseLogin()
			}
			x.accountOpen = false
			x.manuscriptOpen = false
			x.commentsOpen = false
		}
	default:
		if t.mode.isPlugin() && t.plugin != nil {
			t.plugin.closeWebLogin()
			t.plugin.stopQR()
			t.plugin.authOpen = false
		}
	}
}

// browserSuspendTabMedia performs Instant Suspend on tab t, releasing any open
// hardware decoders, streams, and audio players while preserving resume
// timestamps and navigation stacks. When backgroundOnly is true, foreground
// window surfaces, PiP, and shared image caches are left untouched.
func (a *app) browserSuspendTabMedia(t *browserTab, backgroundOnly bool) {
	if t == nil || t.kind != browserTabMode {
		return
	}
	switch t.mode {
	case modeDouyin, modeTikTok:
		s := t.short
		if s == nil {
			return
		}
		if len(s.pages) > 0 && s.pages[len(s.pages)-1] != nil {
			s.pages[len(s.pages)-1].paused = s.paused
		}
		if !backgroundOnly {
			a.setPip(false)
			a.preload.close()
			a.clipPreload.close()
			a.closeLiveRoom()
			s.liveChat = nil
		}
		releaseSlot := func(sl *slot) {
			if sl == nil {
				return
			}
			if backgroundOnly {
				a.browserReleaseBackgroundSlot(sl)
			} else {
				a.release(sl)
			}
		}
		if s.held != nil {
			releaseSlot(s.held)
			s.held = nil
		}
		seenPages := map[*page]bool{}
		releasePage := func(p *page) {
			if p == nil || seenPages[p] {
				return
			}
			seenPages[p] = true
			for _, sl := range p.list {
				releaseSlot(sl)
			}
		}
		for _, p := range s.pages {
			releasePage(p)
		}
		for root, stack := range s.stacks {
			releasePage(root)
			for _, p := range stack {
				releasePage(p)
			}
		}
		if !a.browserHasOtherShortTab(t.id) {
			a.img.clear()
			a.photos.clear()
		}
		if !backgroundOnly {
			a.mainVideo.hide()
			a.mainVideo.player = nil
		}
	case modeBili:
		b := t.bili
		if b == nil {
			return
		}
		b.stopPreview()
		if !backgroundOnly && a.bili == b {
			a.setPip(false)
			a.biliCloseLogin()
		}
		b.accountOpen = false
		if bp := b.player; bp != nil {
			if (bp.pl.vp != nil || bp.pl.live != nil || bp.pl.ap != nil) && !bp.finished {
				bp.resume = bp.currentPos()
				if !backgroundOnly && a.bili == b {
					a.biliReportProgress(bp, bp.resume, true)
				}
			}
			bp.releasePlayer()
		}
		if b.live != nil {
			b.live.closeAll()
		}
		if !a.biliHasWindows() && !a.browserOtherTabSharesImg(t.id, b.img) {
			b.img.clear()
		}
		if !backgroundOnly {
			a.dropPicture(modeBili)
		}
	case modeYouTube:
		y := t.yt
		if y == nil {
			return
		}
		y.prefetch.close()
		if !backgroundOnly && a.yt == y {
			a.ytCloseLogin()
			a.ytCloseVerify()
			a.ytCheckpoint()
		}
		y.accountOpen = false
		y.downloadsOpen, y.downloadOptionsOpen = false, false
		y.downloadOptions = nil
		if yp := y.player; yp != nil {
			if (yp.pl.vp != nil || yp.pl.live != nil || yp.pl.ap != nil) && !yp.finished {
				yp.resume = yp.at()
			}
			yp.releasePlayer()
		}
		if !a.browserOtherTabSharesImg(t.id, y.img) {
			y.img.clear()
		}
		if !backgroundOnly {
			a.dropPicture(modeYouTube)
		}
	case modeHongguo:
		h := t.hg
		if h == nil {
			return
		}
		if !backgroundOnly && a.hg == h {
			a.setPip(false)
			a.hgCloseAuthDialogs()
		}
		h.closeStackPrefetch()
		if hp := h.player; hp != nil {
			if !backgroundOnly && a.hg == h {
				a.hgCheckpoint(true)
			}
			if (hp.pl.vp != nil || hp.pl.live != nil || hp.pl.ap != nil) && !hp.finished {
				hp.resume = hp.currentPos()
			}
			hp.releasePlayer()
			hp.closePrefetch()
		}
		if !backgroundOnly && a.hg == h {
			a.hgFlushDeferredUploads(h, h.auth.gen)
		}
		if !a.browserOtherTabSharesImg(t.id, h.img) {
			h.img.clear()
		}
		if !backgroundOnly {
			a.dropPicture(modeHongguo)
		}
	case modeFanqie:
		f := t.fq
		if f == nil {
			return
		}
		if a.fq == f {
			a.fqTTSStop()
			if !backgroundOnly {
				a.fqCloseDialogs()
				a.fqReaderCheckpoint()
			}
		} else if f.tts.engine != nil {
			f.tts.engine.Stop()
		}
		if !a.browserOtherTabSharesImg(t.id, f.img) {
			f.img.clear()
		}
		if !backgroundOnly {
			a.dropPicture(modeFanqie)
		}
	case modeRenren:
		r := t.rr
		if r == nil {
			return
		}
		if !backgroundOnly && a.rr == r {
			a.rrCloseLogin()
			a.rrCheckpoint(true)
		}
		r.accountOpen = false
		if rp := r.player; rp != nil {
			if (rp.pl.vp != nil || rp.pl.live != nil || rp.pl.ap != nil) && !rp.finished {
				rp.resume = rp.currentPos()
			}
			rp.releasePlayer()
		}
		if !a.browserOtherTabSharesImg(t.id, r.img) {
			r.img.clear()
		}
		if !backgroundOnly {
			a.dropPicture(modeRenren)
		}
	case modeTVBox:
		tv := t.tv
		if tv == nil {
			return
		}
		if !backgroundOnly && a.tv == tv {
			a.tvClosePanLogin()
			a.tvCheckpoint(true)
		}
		tv.subDialogOpen = false
		tv.siteMenuOpen = false
		if tp := tv.player; tp != nil {
			if (tp.pl.vp != nil || tp.pl.live != nil || tp.pl.ap != nil) && !tp.finished {
				tp.resume = tp.currentPos()
			}
			tp.releasePlayer()
		}
		if !a.browserOtherTabSharesImg(t.id, tv.img) {
			tv.img.clear()
		}
		if !backgroundOnly {
			a.dropPicture(modeTVBox)
		}
	case modeLive:
		l := t.ml
		if l == nil {
			return
		}
		if !backgroundOnly && a.ml == l {
			a.liveCloseAuthDialog()
			a.liveClosePip()
		}
		l.modeSuspended = true
		l.dmSettingsOpen = false
		for _, cell := range l.cells {
			if cell == nil {
				continue
			}
			cell.menuOpen = ""
			cell.surface.hide()
			cell.surface.player = nil
			if cell.hasRoom() && (cell.pl.vp != nil || cell.loading || cell.wsCancel != nil) {
				cell.suspendForOcclusion()
				cell.stopDanmaku()
			}
		}
		if l.img != nil && len(l.windows) == 0 && !a.browserOtherTabSharesImg(t.id, l.img) {
			l.img.clear()
		}
		if !backgroundOnly {
			a.dropPicture(modeLive)
		}
	case modeXimalaya:
		x := t.xm
		if x == nil {
			return
		}
		if !backgroundOnly && a.xm == x {
			a.xmCloseLogin()
			a.xmCheckpoint(true)
		}
		x.accountOpen = false
		x.manuscriptOpen = false
		x.commentsOpen = false
		pl := &x.player
		if pl.bgStop != nil {
			close(pl.bgStop)
			pl.bgStop = nil
		}
		if pl.cancel != nil {
			pl.cancel()
			pl.cancel = nil
		}
		if pl.audio != nil {
			if !pl.ended {
				pl.resume = pl.position()
			}
			pl.audio.Close()
			pl.audio = nil
		}
		pl.loading = false
		if !a.browserOtherTabSharesImg(t.id, x.img) {
			x.img.clear()
		}
		if !backgroundOnly {
			a.dropPicture(modeXimalaya)
		}
	default:
		if t.mode.isPlugin() && t.plugin != nil {
			p := t.plugin
			p.closeWebLogin()
			a.pluginStopWebSign(p)
			a.pluginComicCloseWebModal(p)
			p.stopQR()
			p.authOpen = false
			if p.ai.cancel != nil {
				p.ai.cancel()
				p.ai.cancel = nil
				p.ai.loading = false
			}
			if !backgroundOnly {
				a.pluginCheckpointFor(p, true)
				if top := p.top(); top != nil && top.kind == pluginPageReader && a.pluginHostsReader(p) {
					top.readerBook = a.fq.reader.bookID
					a.pluginCloseReader(p)
				}
			}
			if pl := p.player; pl != nil {
				if (pl.pl.vp != nil || pl.pl.live != nil || pl.pl.ap != nil) && !pl.finished {
					pl.resume = pl.currentPos()
				}
				pl.releasePlayer()
			}
			if !a.browserOtherTabSharesImg(t.id, p.img) {
				p.img.clear()
			}
			if !backgroundOnly {
				a.dropPicture(pluginMode(p.id))
			}
		}
	}
}

// --- Short-video platform handler swapping & tab mounting ---

func (a *app) browserSwapShortPlatform(toTikTok bool) {
	if toTikTok {
		if a.dySnap == nil {
			a.dySnap = &platformSnapshot{}
		}
		a.dySnap.me = a.me
		a.dySnap.signedIn = a.signedIn
		a.dySnap.mine = a.mine
		a.dySnap.mineTab = a.mineTab

		if tt := a.tt; tt != nil {
			a.setLiked = tt.SetLiked
			a.setSaved = func(v dy.Video, on bool) error { return tt.SetSaved(v.ID, v.AuthorID, on) }
			a.setFollowed = tt.SetFollowed
			a.likeComment = tt.SetCommentLiked
			a.publishComment = tt.PublishComment
			a.uploadCommentImage = nil
			a.replies = tt.Replies
			a.fetchLiveRoom = tt.LiveRoom
			a.sendDanmaku = nil
		}
		if a.ttSnap != nil {
			a.me = a.ttSnap.me
			a.signedIn = a.ttSnap.signedIn
			a.mine = a.ttSnap.mine
			a.mineTab = a.ttSnap.mineTab
		} else {
			a.me = dy.User{}
			a.signedIn = false
			a.mine = nil
			a.mineTab = ""
		}
		return
	}

	if a.ttSnap == nil {
		a.ttSnap = &platformSnapshot{}
	}
	a.ttSnap.me = a.me
	a.ttSnap.signedIn = a.signedIn
	a.ttSnap.mine = a.mine
	a.ttSnap.mineTab = a.mineTab

	if a.c != nil {
		a.setLiked = a.c.SetLiked
		a.setSaved = douyinSave(a.c)
		a.setFollowed = a.c.SetFollowed
		a.likeComment = a.c.SetCommentLiked
		a.publishComment = a.c.PublishComment
		a.uploadCommentImage = a.c.UploadCommentImage
		a.replies = a.c.Replies
		a.fetchLiveRoom = nil
		a.sendDanmaku = func(id string, at time.Duration, text string) error {
			if a.me.UID == "" {
				return errors.New("账号还没载入")
			}
			return a.c.SendDanmaku(id, a.me.UID, at, text)
		}
	}
	if a.dySnap != nil {
		a.me = a.dySnap.me
		a.signedIn = a.dySnap.signedIn
		a.mine = a.dySnap.mine
		a.mineTab = a.dySnap.mineTab
	}
}

func (a *app) browserClearTransientUI() {
	a.brandMenuOpen = false
	a.closeAISubSession()
	a.notes, a.dms = nil, nil
	a.cancelSuggestions()
	a.ttWeb.layout = false
	a.shareOpen, a.moreOpen, a.qualityOpen, a.speedOpen, a.volumeOpen, a.dmSettingsOpen = false, false, false, false, false, false
	a.orbit.hotOpen = false
	a.group.open, a.cmShare = false, nil
	a.picViewer.open = false
	if a.liveChat != nil {
		a.liveChat.gifts.open = false
	}
	a.clearDanmakuCanvases()
}

func (a *app) browserInstallTabPointers(t *browserTab) {
	if t == nil || t.kind != browserTabMode {
		return
	}
	if (a.mode == modeTikTok) != (t.mode == modeTikTok) {
		a.browserSwapShortPlatform(t.mode == modeTikTok)
	}
	a.mode = t.mode
	if t.mode.isPlugin() {
		if t.pluginID == "" {
			t.pluginID = a.resolvePluginID(t.mode)
		}
		a.activePluginID = t.pluginID
	} else {
		a.activePluginID = ""
	}
	switch t.mode {
	case modeBili:
		a.bili = t.bili
		a.browserSyncBiliAuthIn(t.bili)
	case modeYouTube:
		a.yt = t.yt
		a.browserSyncYTAuthIn(t.yt)
	case modeHongguo:
		a.hg = t.hg
	case modeFanqie:
		a.fq = t.fq
	case modeRenren:
		a.rr = t.rr
	case modeTVBox:
		a.tv = t.tv
	case modeLive:
		a.ml = t.ml
	case modeXimalaya:
		a.xm = t.xm
	case modeDouyin:
		if s := t.short; s != nil {
			a.pages = s.pages
			a.stacks = s.stacks
			if a.stacks == nil {
				a.stacks = map[*page][]*page{}
			}
			a.query = s.query
			a.paused = s.paused
			a.held = s.held
			a.sheet = s.sheet
			a.picks = s.picks
			a.feed = s.feed
			a.home = s.home
			a.orbitPicks = s.orbitPicks
			a.follow = s.follow
			a.friends = s.friends
			a.live = s.live
			a.drama = s.drama
			if s.mine != nil {
				a.mine = s.mine
			}
			a.mineTab = s.mineTab
			a.mineFrom = s.mineFrom
			a.tab = s.tab
			a.tabPages = s.tabPages
			if a.tabPages == nil {
				a.tabPages = map[int]*page{}
			}
			a.liveChat = s.liveChat
			a.theater = s.theater
			a.theaterPrev = s.theaterPrev
		}
	case modeTikTok:
		if s := t.short; s != nil {
			a.pages = s.pages
			a.stacks = s.stacks
			if a.stacks == nil {
				a.stacks = map[*page][]*page{}
			}
			a.query = s.query
			a.paused = s.paused
			a.held = s.held
			a.sheet = s.sheet
			a.ttFeed = s.feed
			a.ttFollow = s.follow
			a.ttLive = s.live
			if s.mine != nil {
				a.mine = s.mine
			}
			a.mineTab = s.mineTab
			a.mineFrom = s.mineFrom
			a.liveChat = s.liveChat
			a.theater = s.theater
			a.theaterPrev = s.theaterPrev
		}
	default:
		if t.mode.isPlugin() && t.plugin != nil {
			if a.plugins == nil {
				a.plugins = map[string]*pluginApp{}
			}
			a.plugins[t.pluginID] = t.plugin
		}
	}
}

func (a *app) browserModeSupportsPip(m appMode) bool {
	switch m {
	case modeDouyin, modeTikTok, modeHongguo, modeBili, modeLive:
		return true
	default:
		return false
	}
}

func (a *app) browserMountLiveTab(t *browserTab) {
	if t == nil || t.kind != browserTabMode {
		return
	}
	prevMode := a.mode
	a.browserEnsureTabSession(t)
	a.browserInstallTabPointers(t)
	a.syncThemeSource()
	if t.mode == modeLive && t.ml != nil {
		t.ml.modeSuspended = false
	}
	a.recordGroupMode(prevMode)
	a.split.prev = prevMode
	a.recordGroupMode(t.mode)
	if prevMode == modeYouTube && t.mode != modeYouTube && !(a.split.on && a.split.side == modeYouTube) {
		a.ytWeb.touch()
	}
	if a.modeMemory == nil {
		a.modeMemory = make(map[appMode]modeMemory)
	}
	a.modeMemory[t.mode] = t.stage
	var m modeMemory
	if !a.split.on && a.canRestoreModeStage() {
		m = t.stage
	}
	a.applyModeStage(m)
	a.applyRate()
	a.browserApplyTabVolume(t)
}

func (a *app) browserMountTab(t *browserTab, returning bool) {
	if t == nil || t.kind != browserTabMode {
		return
	}
	prevMode := a.mode
	a.browserEnsureTabSession(t)
	a.browserInstallTabPointers(t)
	a.syncThemeSource()
	if t.mode == modeLive && t.ml != nil {
		t.ml.modeSuspended = false
	}
	a.recordGroupMode(prevMode)
	a.split.prev = prevMode
	a.recordGroupMode(t.mode)
	if prevMode == modeYouTube && t.mode != modeYouTube && !(a.split.on && a.split.side == modeYouTube) {
		a.ytWeb.touch()
	}
	if a.modeMemory == nil {
		a.modeMemory = make(map[appMode]modeMemory)
	}
	a.modeMemory[t.mode] = t.stage
	a.resumeMainMode(t.mode, returning)
	if a.isShortVideo() && len(a.pages) > 0 {
		a.paused = a.cur().paused
		if len(a.pages) == 1 {
			a.refreshStale(a.cur())
		}
		a.fill()
	}
	a.applyRate()
	a.browserApplyTabVolume(t)
}

// --- Teardown to Classic Mode ---

func (a *app) browserTeardownToClassic() {
	if a.browser.autoPipTabID != 0 {
		a.setPip(false)
		a.browser.autoPipTabID = 0
	}
	cur := a.browserActiveTab()
	if cur != nil && cur.kind == browserTabNew {
		for _, t := range a.browser.tabs {
			if t != nil && t.kind == browserTabMode {
				a.activateBrowserTab(t.id)
				cur = t
				break
			}
		}
	}
	for _, t := range a.browser.tabs {
		if t != nil && t != cur {
			a.browserSuspendTabMedia(t, true)
		}
	}
	for _, t := range a.browser.closed {
		if t != nil {
			a.browserSuspendTabMedia(t, true)
		}
	}
	a.browser.tabs = nil
	a.browser.closed = nil
	a.browser.groups = nil
	a.browser.activeID = 0
	a.browser.sharedBili = nil
	a.browser.sharedYT = nil
	a.browser.sharedHG = nil
	a.browser.sharedFQ = nil
	a.browser.sharedRR = nil
	a.browser.sharedTV = nil
	a.browser.sharedML = nil
	a.browser.sharedXM = nil
	a.browser.sharedPlugins = nil
	a.setVolume(a.volume, a.muted)
}

// --- Tab Lifecycle Operations ---

func (a *app) openNewBrowserTab() *browserTab {
	if !a.browser.on {
		a.setBrowserMode(true)
	}
	tab := &browserTab{
		id:        a.nextBrowserTabID(),
		kind:      browserTabNew,
		mode:      a.mode,
		focusOmni: true,
	}
	a.insertBrowserTabAfterActive(tab)
	a.activateBrowserTab(tab.id)
	return tab
}

func (a *app) insertBrowserTabAfterActive(tab *browserTab) {
	if tab == nil {
		return
	}
	idx := a.browserActiveIndex()
	pos := len(a.browser.tabs)
	if a.browserTabOpenPosition() == browserTabsAfterActive && idx >= 0 && idx < len(a.browser.tabs) {
		pos = idx + 1
	}
	if tab.pinned {
		pinEnd := 0
		for pinEnd < len(a.browser.tabs) && a.browser.tabs[pinEnd] != nil && a.browser.tabs[pinEnd].pinned {
			pinEnd++
		}
		if pos > pinEnd {
			pos = pinEnd
		}
	} else {
		for pos < len(a.browser.tabs) && a.browser.tabs[pos] != nil && a.browser.tabs[pos].pinned {
			pos++
		}
	}
	a.browser.tabs = append(a.browser.tabs, nil)
	copy(a.browser.tabs[pos+1:], a.browser.tabs[pos:])
	a.browser.tabs[pos] = tab
}

func (a *app) openModeBrowserTab(m appMode, background bool) *browserTab {
	if !a.browser.on {
		a.setBrowserMode(true)
	}
	tab := &browserTab{
		id:   a.nextBrowserTabID(),
		kind: browserTabMode,
		mode: m,
	}
	if m.isPlugin() {
		tab.pluginID = a.resolvePluginID(m)
	}
	a.browserEnsureTabSession(tab)
	a.insertBrowserTabAfterActive(tab)
	if !background {
		a.activateBrowserTab(tab.id)
	} else {
		a.redraw()
	}
	return tab
}

func (a *app) activateBrowserTab(id uint64) {
	if !a.browser.on || a.browser.activeID == id {
		return
	}
	next := a.browserTabByID(id)
	if next == nil {
		return
	}
	if next.kind == browserTabMode && next.mode == modeTikTok && a.tt == nil {
		if a.ensureTikTokClient() == nil {
			return
		}
	}

	now := a.clockNow()
	cur := a.browserTabByID(a.browser.activeID)
	if cur != nil {
		cur.lastActiveAt = now
		if cur.kind == browserTabMode {
			a.browserCaptureStage(cur)
			a.browserCaptureCurrentIntoTab(cur)
			if a.browser.autoPip && a.browserModeSupportsPip(cur.mode) && a.browserTabPlaying(cur) {
				a.setPip(true)
				a.browser.autoPipTabID = cur.id
			}
			a.browserDetachTabVisuals(cur)
		}
	}

	if a.browser.autoPipTabID != 0 && next.id == a.browser.autoPipTabID {
		a.setPip(false)
		a.browser.autoPipTabID = 0
	}

	a.browserClearTransientUI()
	a.browser.activeID = next.id

	if next.kind == browserTabNew {
		next.lastActiveAt = now
		a.applyModeStage(modeMemory{})
		if !a.browserHasModeTabs() {
			a.sheet = nil
			a.releaseIdleWebViews()
		}
		a.scheduleHeapTrim()
		a.syncNowPlaying()
		a.redraw()
		return
	}

	wasLive := a.browserTabHasSession(next) && !next.sleeping && !next.lastActiveAt.IsZero()
	if next.sleeping {
		next.sleeping = false
	}
	next.lastActiveAt = now

	a.browser.switching = true
	if wasLive {
		a.browserMountLiveTab(next)
	} else {
		a.browserMountTab(next, true)
	}
	a.browser.switching = false

	a.browserApplyTabVolume(next)

	if a.win != nil {
		a.win.SetTitle(tl(a.windowTitle()))
	}
	a.syncSplitWindowTitle()
	a.saveSettings()
	a.scheduleHeapTrim()
	a.syncNowPlaying()
	a.redraw()
}

func (a *app) closeBrowserTab(id uint64) {
	idx := -1
	for i, t := range a.browser.tabs {
		if t != nil && t.id == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	closing := a.browser.tabs[idx]
	if closing.pinned {
		return
	}
	if closing.id == a.browser.autoPipTabID {
		a.setPip(false)
		a.browser.autoPipTabID = 0
	}
	wasActive := closing.id == a.browser.activeID
	if wasActive {
		if closing.kind == browserTabMode {
			a.browserCaptureStage(closing)
			a.browserCaptureCurrentIntoTab(closing)
			a.browserSuspendTabMedia(closing, false)
		}
	} else if closing.kind == browserTabMode {
		a.browserSuspendTabMedia(closing, true)
	}
	closingGroupID := closing.groupID
	if closing.kind == browserTabMode {
		closing.sleeping = false
		closing.lastActiveAt = time.Time{}
		a.browser.closed = append(a.browser.closed, closing)
		if len(a.browser.closed) > browserMaxClosedTabs {
			a.browser.closed = a.browser.closed[len(a.browser.closed)-browserMaxClosedTabs:]
		}
	}
	a.browser.tabs = append(a.browser.tabs[:idx], a.browser.tabs[idx+1:]...)
	if closingGroupID != 0 {
		a.browserPruneEmptyGroup(closingGroupID)
	}
	if len(a.browser.tabs) == 0 {
		nt := &browserTab{
			id:           a.nextBrowserTabID(),
			kind:         browserTabNew,
			mode:         a.mode,
			focusOmni:    true,
			lastActiveAt: a.clockNow(),
		}
		a.browser.tabs = []*browserTab{nt}
		a.browser.activeID = nt.id
		a.sheet = nil
		a.applyModeStage(modeMemory{})
		a.releaseIdleWebViews()
		a.scheduleHeapTrim()
		a.syncNowPlaying()
		a.redraw()
		return
	}
	if wasActive {
		nextIdx := min(idx, len(a.browser.tabs)-1)
		a.browser.activeID = 0
		a.activateBrowserTab(a.browser.tabs[nextIdx].id)
	} else {
		if !a.browserHasModeTabs() {
			a.sheet = nil
			a.releaseIdleWebViews()
		}
		a.scheduleHeapTrim()
		a.redraw()
	}
}

func (a *app) reopenClosedBrowserTab() *browserTab {
	n := len(a.browser.closed)
	if n == 0 {
		return nil
	}
	tab := a.browser.closed[n-1]
	a.browser.closed = a.browser.closed[:n-1]
	tab.pinned = false
	a.insertBrowserTabAfterActive(tab)
	a.activateBrowserTab(tab.id)
	return tab
}

func (a *app) cycleBrowserTab(delta int) {
	n := len(a.browser.tabs)
	if n <= 1 {
		return
	}
	idx := a.browserActiveIndex()
	if idx < 0 {
		idx = 0
	}
	next := ((idx+delta)%n + n) % n
	a.activateBrowserTab(a.browser.tabs[next].id)
}

func (a *app) jumpBrowserTabIndex(i int) {
	n := len(a.browser.tabs)
	if n == 0 || i < 0 {
		return
	}
	if i == 8 { // ⌘9 / Ctrl+9 selects the rightmost tab, matching browsers
		a.activateBrowserTab(a.browser.tabs[n-1].id)
		return
	}
	if i < n {
		a.activateBrowserTab(a.browser.tabs[i].id)
	}
}

// --- Dynamic Titles & Playback Status ---

func browserTabSnippet(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if s == "" || maxRunes <= 0 {
		return s
	}
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return string(rs[:maxRunes]) + "…"
}

func browserFirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func (a *app) browserTabTitle(t *browserTab) string {
	if t == nil || t.kind == browserTabNew {
		return tl("新标签页")
	}
	active := a.browser.activeID == t.id
	searchPrefix := tl("搜索") + ": "

	switch t.mode {
	case modeBili:
		b := t.bili
		if active && a.bili != nil {
			b = a.bili
		}
		if b != nil {
			if top := b.top(); top != nil {
				switch top.kind {
				case biliPagePlayer:
					var bpTitle string
					if b.player != nil {
						var pgcTitle string
						if b.player.pgc != nil {
							pgcTitle = b.player.pgc.Title
						}
						bpTitle = browserFirstNonEmpty(b.player.detail.Title, b.player.video.Title, pgcTitle)
					}
					if title := browserTabSnippet(browserFirstNonEmpty(bpTitle, top.video.Title, top.title), 28); title != "" {
						return title
					}
				case biliPageLive:
					var liveTitle string
					if b.live != nil {
						liveTitle = browserFirstNonEmpty(b.live.room.Title, b.live.room.UName)
					}
					if title := browserTabSnippet(browserFirstNonEmpty(liveTitle, top.live.Title, top.title), 28); title != "" {
						return title
					}
				case biliPageSpace:
					var spaceName string
					if top.space != nil {
						spaceName = browserFirstNonEmpty(top.space.profile.Name, top.space.fallbackName)
					}
					if title := browserTabSnippet(browserFirstNonEmpty(spaceName, top.title), 28); title != "" {
						return title
					}
				case biliPageSearch:
					if q := strings.TrimSpace(top.query); q != "" {
						return searchPrefix + browserTabSnippet(q, 24)
					}
				default:
					if title := browserTabSnippet(top.title, 28); title != "" {
						return title
					}
				}
			} else if b.player != nil {
				if title := browserTabSnippet(browserFirstNonEmpty(b.player.detail.Title, b.player.video.Title), 28); title != "" {
					return title
				}
			} else if b.root != biliRootHome {
				return tl(b.root.title()) + " · " + tl(a.modeAboutOf(modeBili).short)
			}
		}

	case modeYouTube:
		y := t.yt
		if active && a.yt != nil {
			y = a.yt
		}
		if y != nil {
			if top := y.top(); top != nil {
				switch top.kind {
				case ytPagePlayer:
					var ypTitle string
					if y.player != nil {
						ypTitle = browserFirstNonEmpty(y.player.detail.Title, y.player.video.Title)
					}
					if title := browserTabSnippet(browserFirstNonEmpty(ypTitle, top.video.Title, top.title), 28); title != "" {
						return title
					}
				case ytPageChannel:
					var chName string
					if top.channel != nil {
						chName = top.channel.info.Name
					}
					if title := browserTabSnippet(browserFirstNonEmpty(chName, top.title), 28); title != "" {
						return title
					}
				case ytPageSearch:
					if q := strings.TrimSpace(top.query); q != "" {
						return searchPrefix + browserTabSnippet(q, 24)
					}
				}
			} else if y.player != nil {
				if title := browserTabSnippet(browserFirstNonEmpty(y.player.detail.Title, y.player.video.Title), 28); title != "" {
					return title
				}
			} else if y.root != ytRootHome {
				return tl(y.root.title()) + " · " + tl(a.modeAboutOf(modeYouTube).short)
			}
		}

	case modeDouyin, modeTikTok:
		var pages []*page
		if active {
			pages = a.pages
		} else if t.short != nil {
			pages = t.short.pages
		}
		if len(pages) > 0 {
			cur := pages[len(pages)-1]
			if cur != nil {
				if q := strings.TrimSpace(cur.query); q != "" {
					return searchPrefix + browserTabSnippet(q, 24)
				}
				if cur.user != nil && strings.TrimSpace(cur.user.Name) != "" {
					return browserTabSnippet(cur.user.Name, 24)
				}
				if (!cur.grid || cur.playing) && cur.idx >= 0 && cur.idx < len(cur.list) && cur.list[cur.idx] != nil {
					v := cur.list[cur.idx].v
					if desc := browserTabSnippet(v.Desc, 24); desc != "" {
						return desc
					}
					if author := browserTabSnippet(v.Author, 24); author != "" {
						return author
					}
				}
				if len(pages) > 1 && strings.TrimSpace(cur.title) != "" {
					return browserTabSnippet(cur.title, 24)
				}
				if strings.TrimSpace(cur.title) != "" {
					return tl(cur.title) + " · " + tl(a.modeAboutOf(t.mode).short)
				}
			}
		}

	case modeHongguo:
		h := t.hg
		if active && a.hg != nil {
			h = a.hg
		}
		if h != nil {
			if h.player != nil {
				if title := browserTabSnippet(h.player.series.Title, 28); title != "" {
					return title
				}
			}
			if top := h.top(); top != nil {
				switch top.kind {
				case hgPageSearch:
					if top.search != nil && strings.TrimSpace(top.search.query) != "" {
						return searchPrefix + browserTabSnippet(top.search.query, 24)
					}
				case hgPageDetail:
					if title := browserTabSnippet(browserFirstNonEmpty(top.series.Title, top.title), 28); title != "" {
						return title
					}
				case hgPagePerson:
					if title := browserTabSnippet(browserFirstNonEmpty(top.person.Name, top.title), 28); title != "" {
						return title
					}
				default:
					if title := browserTabSnippet(top.title, 28); title != "" {
						return title
					}
				}
			}
		}

	case modeFanqie:
		f := t.fq
		if active && a.fq != nil {
			f = a.fq
		}
		if f != nil {
			if top := f.top(); top != nil {
				switch top.kind {
				case fqPageSearch:
					if top.search != nil && strings.TrimSpace(top.search.query) != "" {
						return searchPrefix + browserTabSnippet(top.search.query, 24)
					}
				case fqPageDetail:
					var detailTitle string
					if top.detail != nil {
						if top.detail.detail != nil {
							detailTitle = top.detail.detail.Title
						}
						detailTitle = browserFirstNonEmpty(detailTitle, top.detail.summary.Title)
					}
					if title := browserTabSnippet(browserFirstNonEmpty(detailTitle, top.title), 28); title != "" {
						return title
					}
				case fqPageReader:
					var chTitle string
					if f.reader.chapter != nil {
						chTitle = f.reader.chapter.Title
					}
					if title := browserTabSnippet(browserFirstNonEmpty(top.title, chTitle), 28); title != "" {
						return title
					}
				}
			}
		}

	case modeRenren:
		r := t.rr
		if active && a.rr != nil {
			r = a.rr
		}
		if r != nil {
			if r.player != nil {
				if title := browserTabSnippet(browserFirstNonEmpty(r.player.detail.Drama.Title, r.player.drama.Title), 28); title != "" {
					return title
				}
			}
			if top := r.top(); top != nil {
				if top.kind == rrPageSearch && strings.TrimSpace(top.query) != "" {
					return searchPrefix + browserTabSnippet(top.query, 24)
				}
				if title := browserTabSnippet(top.title, 28); title != "" {
					return title
				}
			}
		}

	case modeTVBox:
		tv := t.tv
		if active && a.tv != nil {
			tv = a.tv
		}
		if tv != nil {
			if tv.player != nil {
				if title := browserTabSnippet(tv.player.title(), 28); title != "" {
					return title
				}
			}
			if top := tv.top(); top != nil {
				if top.kind == tvPageSearch && top.search != nil && strings.TrimSpace(top.search.query) != "" {
					return searchPrefix + browserTabSnippet(top.search.query, 24)
				}
				if title := browserTabSnippet(top.title, 28); title != "" {
					return title
				}
			}
		}

	case modeLive:
		l := t.ml
		if active && a.ml != nil {
			l = a.ml
		}
		if l != nil {
			if l.focusedSlot >= 0 && l.focusedSlot < len(l.cells) {
				if cell := l.cells[l.focusedSlot]; cell != nil && cell.hasRoom() {
					if title := browserTabSnippet(browserFirstNonEmpty(cell.title, cell.anchor), 28); title != "" {
						return title
					}
				}
			}
			for _, cell := range l.cells {
				if cell != nil && cell.hasRoom() {
					if title := browserTabSnippet(browserFirstNonEmpty(cell.title, cell.anchor), 28); title != "" {
						return title
					}
				}
			}
			if l.discoverOpen && strings.TrimSpace(l.discoverKeyword) != "" {
				return searchPrefix + browserTabSnippet(l.discoverKeyword, 24)
			}
		}

	case modeXimalaya:
		x := t.xm
		if active && a.xm != nil {
			x = a.xm
		}
		if x != nil {
			if x.player.active {
				if title := browserTabSnippet(browserFirstNonEmpty(x.player.track.Title, x.player.album.Title), 28); title != "" {
					return title
				}
			}
			if top := x.top(); top != nil {
				if top.kind == xmPageSearch && top.search != nil && strings.TrimSpace(top.search.keyword) != "" {
					return searchPrefix + browserTabSnippet(top.search.keyword, 24)
				}
				if top.kind == xmPageDetail && top.detail != nil {
					if title := browserTabSnippet(browserFirstNonEmpty(top.detail.album.Title, top.title), 28); title != "" {
						return title
					}
				}
			}
		}

	default:
		if t.mode.isPlugin() {
			p := t.plugin
			if active {
				if ap := a.activePlugin(); ap != nil {
					p = ap
				}
			}
			if p != nil {
				if p.player != nil {
					if title := browserTabSnippet(browserFirstNonEmpty(p.player.detail.Card.Title, p.player.card.Title), 28); title != "" {
						return title
					}
				}
				if top := p.top(); top != nil {
					if top.kind == pluginPageSearch && strings.TrimSpace(top.query) != "" {
						return searchPrefix + browserTabSnippet(top.query, 24)
					}
					if title := browserTabSnippet(browserFirstNonEmpty(top.readerCard.Title, top.title), 28); title != "" {
						return title
					}
				}
			}
		}
	}

	if t.customTitle != "" {
		return t.customTitle
	}
	return tl(a.modeTitle(t.mode))
}

func (a *app) browserTabPlaying(t *browserTab) bool {
	if t == nil || t.kind == browserTabNew || t.sleeping {
		return false
	}
	active := a.browser.activeID == t.id
	switch t.mode {
	case modeDouyin, modeTikTok:
		var (
			pages  []*page
			paused bool
		)
		if active {
			pages, paused = a.pages, a.paused
		} else if t.short != nil {
			pages, paused = t.short.pages, t.short.paused
		}
		if len(pages) == 0 || paused {
			return false
		}
		p := pages[len(pages)-1]
		if p == nil || (p.grid && !p.playing) || p.idx < 0 || p.idx >= len(p.list) {
			return false
		}
		s := p.list[p.idx]
		return s != nil && (s.vp != nil || s.live != nil || s.ap != nil || s.music != nil)
	case modeBili:
		b := t.bili
		if active && a.bili != nil {
			b = a.bili
		}
		if b == nil {
			return false
		}
		if lp := b.live; lp != nil && !lp.paused && (lp.pl.vp != nil || lp.pl.live != nil || lp.pl.ap != nil) {
			return true
		}
		if bp := b.player; bp != nil {
			return !bp.paused && !bp.finished && (bp.pl.vp != nil || bp.pl.live != nil || bp.pl.ap != nil)
		}
		return false
	case modeYouTube:
		y := t.yt
		if active && a.yt != nil {
			y = a.yt
		}
		if y == nil || y.player == nil {
			return false
		}
		yp := y.player
		return !yp.paused && !yp.finished && (yp.pl.vp != nil || yp.pl.live != nil || yp.pl.ap != nil)
	case modeHongguo:
		h := t.hg
		if active && a.hg != nil {
			h = a.hg
		}
		if h == nil || h.player == nil {
			return false
		}
		hp := h.player
		return !hp.paused && !hp.finished && (hp.pl.vp != nil || hp.pl.live != nil || hp.pl.ap != nil)
	case modeRenren:
		r := t.rr
		if active && a.rr != nil {
			r = a.rr
		}
		if r == nil || r.player == nil {
			return false
		}
		rp := r.player
		return !rp.paused && !rp.finished && (rp.pl.vp != nil || rp.pl.live != nil || rp.pl.ap != nil)
	case modeTVBox:
		tv := t.tv
		if active && a.tv != nil {
			tv = a.tv
		}
		if tv == nil || tv.player == nil {
			return false
		}
		tp := tv.player
		return !tp.paused && !tp.finished && (tp.pl.vp != nil || tp.pl.live != nil || tp.pl.ap != nil)
	case modeLive:
		l := t.ml
		if active && a.ml != nil {
			l = a.ml
		}
		if l == nil || l.modeSuspended {
			return false
		}
		for _, cell := range l.cells {
			if cell == nil || cell.paused {
				continue
			}
			if (cell.pl.vp != nil && cell.pl.vp.Playing()) || (cell.pl.vp == nil && cell.pl.live != nil) {
				return true
			}
		}
		return false
	case modeXimalaya:
		x := t.xm
		if active && a.xm != nil {
			x = a.xm
		}
		return x != nil && x.player.active && !x.player.paused && !x.player.ended && x.player.audio != nil
	case modeFanqie:
		f := t.fq
		if active && a.fq != nil {
			f = a.fq
		}
		return f != nil && f.tts.state.Active && !f.tts.state.Paused
	default:
		if t.mode.isPlugin() {
			p := t.plugin
			if active {
				if ap := a.activePlugin(); ap != nil {
					p = ap
				}
			}
			if p == nil || p.player == nil {
				return false
			}
			pl := p.player
			return !pl.paused && !pl.finished && (pl.pl.vp != nil || pl.pl.live != nil || pl.pl.ap != nil)
		}
		return false
	}
}

// --- Duplicate, Pin, Mute, Reorder & Bulk Close ---

func (a *app) duplicateBrowserTab(id uint64) *browserTab {
	src := a.browserTabByID(id)
	if src == nil {
		return nil
	}
	if src.kind == browserTabNew {
		dup := &browserTab{
			id:        a.nextBrowserTabID(),
			kind:      browserTabNew,
			mode:      src.mode,
			omnibox:   src.omnibox,
			focusOmni: true,
		}
		a.insertBrowserTabAfterActive(dup)
		a.activateBrowserTab(dup.id)
		return dup
	}
	if src.id == a.browser.activeID {
		a.browserCaptureCurrentIntoTab(src)
	}
	dup := a.openModeBrowserTab(src.mode, false)
	if dup == nil {
		return nil
	}
	dup.customTitle = src.customTitle
	a.browserCloneTabContext(src, dup)
	a.browserCaptureCurrentIntoTab(dup)
	a.redraw()
	return dup
}

func (a *app) browserCloneTabContext(src, dst *browserTab) {
	if src == nil || dst == nil || src.mode != dst.mode {
		return
	}
	switch src.mode {
	case modeBili:
		sb, db := src.bili, a.bili
		if sb == nil || db == nil {
			return
		}
		db.root = sb.root
		db.partitionID = sb.partitionID
		db.rankRID = sb.rankRID
		db.pgcType = sb.pgcType
		if top := sb.top(); top != nil {
			switch top.kind {
			case biliPageSearch:
				if q := strings.TrimSpace(top.query); q != "" {
					if db.svc != nil {
						a.biliSearch(q)
					} else {
						db.stack = append(db.stack, &biliPage{
							kind:        biliPageSearch,
							title:       top.title,
							query:       q,
							searchTab:   top.searchTab,
							searchOrder: top.searchOrder,
							results:     newBiliVideoList(),
							pgcResults:  newBiliPGCList(),
							liveResults: newBiliLiveList(),
							userResults: newBiliUserList(),
						})
					}
				}
			case biliPagePlayer:
				if sb.player != nil {
					if db.svc != nil {
						a.biliOpenVideo(sb.player.video)
					} else {
						bp := &biliPlayer{
							video:  sb.player.video,
							detail: sb.player.detail,
							resume: sb.player.currentPos(),
						}
						db.player = bp
						db.stack = append(db.stack, &biliPage{
							kind:  biliPagePlayer,
							title: top.title,
							video: sb.player.video,
						})
					}
				}
			case biliPageSpace:
				if top.space != nil && top.space.mid > 0 {
					if db.svc != nil {
						a.biliOpenSpace(top.space.mid, browserFirstNonEmpty(top.space.profile.Name, top.space.fallbackName), top.space.profile.Avatar)
					} else {
						db.stack = append(db.stack, &biliPage{
							kind:  biliPageSpace,
							title: top.title,
							space: &biliSpaceState{
								mid:          top.space.mid,
								fallbackName: top.space.fallbackName,
								profile:      top.space.profile,
							},
						})
					}
				}
			case biliPageLive:
				if sb.live != nil && sb.live.room.RoomID > 0 && db.svc != nil {
					a.biliOpenLive(sb.live.room)
				}
			}
		}

	case modeYouTube:
		sy, dyApp := src.yt, a.yt
		if sy == nil || dyApp == nil {
			return
		}
		dyApp.root = sy.root
		dyApp.exploreIdx = sy.exploreIdx
		dyApp.mineTab = sy.mineTab
		if top := sy.top(); top != nil {
			switch top.kind {
			case ytPageSearch:
				if q := strings.TrimSpace(top.query); q != "" {
					if dyApp.svc != nil {
						a.ytSearch(q)
					} else {
						dyApp.stack = append(dyApp.stack, &ytPage{
							kind:    ytPageSearch,
							title:   top.title,
							query:   q,
							filter:  top.filter,
							results: newYTVideoList(),
						})
					}
				}
			case ytPagePlayer:
				if sy.player != nil {
					if dyApp.svc != nil {
						a.ytOpenVideo(sy.player.video)
					} else {
						dyApp.player = &ytPlayer{
							video:  sy.player.video,
							detail: sy.player.detail,
							resume: sy.player.at(),
						}
						dyApp.stack = append(dyApp.stack, &ytPage{
							kind:  ytPagePlayer,
							title: top.title,
							video: sy.player.video,
						})
					}
				}
			case ytPageChannel:
				if top.channel != nil && top.channel.info.ID != "" && dyApp.svc != nil {
					a.ytOpenChannel(top.channel.info.ID, top.channel.info.Name, top.channel.info.Avatar)
				}
			}
		}

	case modeDouyin, modeTikTok:
		ss, ds := src.short, dst.short
		if ss == nil || ds == nil {
			return
		}
		a.query = ss.query
		ds.query = ss.query
		if len(ss.pages) == 0 {
			return
		}
		srcRoot := ss.pages[0]
		dstRoot := a.browserMatchShortRoot(ss, ds, srcRoot)
		if dstRoot != nil {
			a.pages = []*page{dstRoot}
		}
		srcCur := ss.pages[len(ss.pages)-1]
		if srcCur != nil && srcCur != srcRoot {
			if q := strings.TrimSpace(srcCur.query); q != "" {
				if src.mode == modeDouyin && a.c != nil {
					a.pages = append(a.pages, a.searchPage(q))
				} else {
					a.pages = append(a.pages, &page{title: srcCur.title, grid: true, query: q})
				}
			} else {
				cp := &page{
					title:    srcCur.title,
					grid:     srcCur.grid,
					authorID: srcCur.authorID,
					replays:  srcCur.replays,
				}
				if srcCur.user != nil {
					u := *srcCur.user
					cp.user = &u
				}
				a.pages = append(a.pages, cp)
			}
		}

	case modeHongguo:
		sh, dh := src.hg, a.hg
		if sh == nil || dh == nil {
			return
		}
		dh.root = sh.root
		dh.discChannel = sh.discChannel
		if top := sh.top(); top != nil && top.kind == hgPageSearch && top.search != nil && strings.TrimSpace(top.search.query) != "" {
			q := strings.TrimSpace(top.search.query)
			if dh.svc != nil {
				a.hgSearch(q)
			} else {
				dh.stack = append(dh.stack, &hgPage{
					kind:  hgPageSearch,
					title: top.title,
					search: &hgSearchState{
						query:   q,
						filter:  top.search.filter,
						results: map[hg.SearchFilter]*hgSeriesList{},
					},
				})
			}
		}

	case modeFanqie:
		sf, df := src.fq, a.fq
		if sf == nil || df == nil {
			return
		}
		df.root = sf.root
		df.mallTab = sf.mallTab
		df.shelfTab = sf.shelfTab
		if top := sf.top(); top != nil && top.kind == fqPageSearch && top.search != nil && strings.TrimSpace(top.search.query) != "" {
			q := strings.TrimSpace(top.search.query)
			if df.svc != nil {
				a.fqSearch(q)
			} else {
				df.stack = append(df.stack, &fqPage{
					kind:   fqPageSearch,
					title:  top.title,
					search: &fqSearchState{query: q, list: newFQBookList()},
				})
			}
		}

	case modeRenren:
		sr, dr := src.rr, a.rr
		if sr == nil || dr == nil {
			return
		}
		dr.root = sr.root
		dr.chanIdx = sr.chanIdx
		if top := sr.top(); top != nil && top.kind == rrPageSearch && strings.TrimSpace(top.query) != "" {
			q := strings.TrimSpace(top.query)
			if dr.svc != nil {
				a.rrSearch(q)
			} else {
				dr.stack = append(dr.stack, &rrPage{kind: rrPageSearch, title: top.title, query: q, search: newRRDramaList()})
			}
		}

	case modeTVBox:
		st, dt := src.tv, a.tv
		if st == nil || dt == nil {
			return
		}
		dt.root = st.root
		dt.catID = st.catID
		if top := st.top(); top != nil && top.kind == tvPageSearch && top.search != nil && strings.TrimSpace(top.search.query) != "" {
			q := strings.TrimSpace(top.search.query)
			if dt.svc != nil {
				a.tvSearch(q)
			} else {
				dt.stack = append(dt.stack, &tvPage{kind: tvPageSearch, title: top.title, search: &tvSearchState{query: q}})
			}
		}

	case modeLive:
		sl, dl := src.ml, a.ml
		if sl == nil || dl == nil {
			return
		}
		dl.layout = sl.layout
		dl.platformFilter = sl.platformFilter
		dl.groupFilter = sl.groupFilter
		dl.onlyLive = sl.onlyLive

	case modeXimalaya:
		sx, dx := src.xm, a.xm
		if sx == nil || dx == nil {
			return
		}
		dx.root = sx.root
		if top := sx.top(); top != nil && top.kind == xmPageSearch && top.search != nil && strings.TrimSpace(top.search.keyword) != "" {
			q := strings.TrimSpace(top.search.keyword)
			if dx.svc != nil {
				a.xmSearch(q)
			} else {
				dx.stack = append(dx.stack, &xmPage{kind: xmPageSearch, title: top.title, search: &xmSearchState{keyword: q, albums: newXMAlbumList(), tracks: newXMTrackList()}})
			}
		}
	}
}

func (a *app) browserMatchShortRoot(src, dst *shortTabSession, r *page) *page {
	if src == nil || dst == nil || r == nil {
		return nil
	}
	switch r {
	case src.picks:
		return dst.picks
	case src.feed:
		return dst.feed
	case src.home:
		return dst.home
	case src.follow:
		return dst.follow
	case src.friends:
		return dst.friends
	case src.live:
		return dst.live
	case src.drama:
		return dst.drama
	}
	return nil
}

func (a *app) togglePinBrowserTab(id uint64) {
	idx := -1
	for i, t := range a.browser.tabs {
		if t != nil && t.id == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	t := a.browser.tabs[idx]
	t.pinned = !t.pinned
	if t.pinned && t.groupID != 0 {
		oldGroupID := t.groupID
		t.groupID = 0
		a.browserPruneEmptyGroup(oldGroupID)
	}
	a.browser.tabs = append(a.browser.tabs[:idx], a.browser.tabs[idx+1:]...)
	insertAt := 0
	for insertAt < len(a.browser.tabs) && a.browser.tabs[insertAt] != nil && a.browser.tabs[insertAt].pinned {
		insertAt++
	}
	a.browser.tabs = append(a.browser.tabs, nil)
	copy(a.browser.tabs[insertAt+1:], a.browser.tabs[insertAt:])
	a.browser.tabs[insertAt] = t
	a.redraw()
}

func (a *app) toggleMuteBrowserTab(id uint64) {
	t := a.browserTabByID(id)
	if t == nil {
		return
	}
	t.muted = !t.muted
	a.browserApplyTabVolume(t)
	a.redraw()
}

func (a *app) closeOtherBrowserTabs(keepID uint64) {
	var ids []uint64
	for _, t := range a.browser.tabs {
		if t != nil && t.id != keepID && !t.pinned {
			ids = append(ids, t.id)
		}
	}
	for _, id := range ids {
		a.closeBrowserTab(id)
	}
}

func (a *app) closeBrowserTabsToRight(id uint64) {
	seen := false
	var ids []uint64
	for _, t := range a.browser.tabs {
		if t == nil {
			continue
		}
		if t.id == id {
			seen = true
			continue
		}
		if seen && !t.pinned {
			ids = append(ids, t.id)
		}
	}
	for _, rid := range ids {
		a.closeBrowserTab(rid)
	}
}

func (a *app) moveBrowserTab(fromIdx, toIdx int) {
	n := len(a.browser.tabs)
	if fromIdx < 0 || fromIdx >= n || toIdx < 0 || toIdx >= n || fromIdx == toIdx {
		return
	}
	if a.browser.tabs[fromIdx] == nil || a.browser.tabs[toIdx] == nil {
		return
	}
	if a.browser.tabs[fromIdx].pinned != a.browser.tabs[toIdx].pinned {
		return
	}
	t := a.browser.tabs[fromIdx]
	a.browser.tabs = append(a.browser.tabs[:fromIdx], a.browser.tabs[fromIdx+1:]...)
	a.browser.tabs = append(a.browser.tabs, nil)
	copy(a.browser.tabs[toIdx+1:], a.browser.tabs[toIdx:])
	a.browser.tabs[toIdx] = t
	a.redraw()
}

// --- Non-Disruptive Background Execution ---

// browserRunInTab executes fn against tab t's isolated mode state. When t is a
// background tab, foreground state and active playback are never disrupted:
// only state pointers on app are temporarily swapped, any media decoder opened
// by fn on t is immediately suspended while preserving t's updated page stack
// and target video/book/query, and foreground pointers are restored verbatim.
func (a *app) browserRunInTab(t *browserTab, fn func()) {
	if t == nil || fn == nil {
		return
	}
	if t.id == a.browser.activeID {
		if t.kind == browserTabMode && !a.browserTabHasSession(t) {
			a.browserEnsureTabSession(t)
			a.browserInstallTabPointers(t)
		}
		fn()
		a.browserCaptureCurrentIntoTab(t)
		a.redraw()
		return
	}
	if t.kind != browserTabMode {
		fn()
		a.redraw()
		return
	}

	a.browserEnsureTabSession(t)

	// Shallow snapshot of foreground pointers without suspending foreground playback.
	savedMode := a.mode
	savedPluginID := a.activePluginID
	savedQuery := a.query
	savedSwitching := a.browser.switching
	savedMainVideo := a.mainVideo
	savedBili := a.bili
	savedYT := a.yt
	savedHG := a.hg
	savedFQ := a.fq
	savedRR := a.rr
	savedTV := a.tv
	savedML := a.ml
	savedXM := a.xm

	var (
		savedPluginMapNil bool
		savedPluginHad    bool
		savedPluginPtr    *pluginApp
	)
	if t.mode.isPlugin() {
		if t.pluginID == "" {
			t.pluginID = a.resolvePluginID(t.mode)
		}
		savedPluginMapNil = a.plugins == nil
		if a.plugins != nil {
			savedPluginPtr, savedPluginHad = a.plugins[t.pluginID]
		}
	}

	// Snapshot foreground short-video fields when background tab uses short-video state.
	swappedShort := t.mode == modeDouyin || t.mode == modeTikTok
	savedPages := a.pages
	savedStacks := a.stacks
	savedPaused := a.paused
	savedHeld := a.held
	savedSheet := a.sheet
	savedPicks := a.picks
	savedFeed := a.feed
	savedHome := a.home
	savedOrbitPicks := a.orbitPicks
	savedFollow := a.follow
	savedFriends := a.friends
	savedLive := a.live
	savedDrama := a.drama
	savedTTFeed := a.ttFeed
	savedTTFollow := a.ttFollow
	savedTTLive := a.ttLive
	savedMine := a.mine
	savedMineTab := a.mineTab
	savedMineFrom := a.mineFrom
	savedTab := a.tab
	savedTabPages := a.tabPages
	savedLiveChat := a.liveChat
	savedTheater := a.theater
	savedTheaterPrev := a.theaterPrev
	savedSearchInl := a.searchInline
	savedPreload := a.preload
	savedClipPreload := a.clipPreload
	savedMe := a.me
	savedSignedIn := a.signedIn
	savedDySnap := a.dySnap
	savedTTSnap := a.ttSnap
	savedSetLiked := a.setLiked
	savedSetSaved := a.setSaved
	savedSetFollowed := a.setFollowed
	savedLikeComment := a.likeComment
	savedPublishCmt := a.publishComment
	savedUploadImg := a.uploadCommentImage
	savedReplies := a.replies
	savedFetchLive := a.fetchLiveRoom
	savedSendDanmaku := a.sendDanmaku
	if swappedShort {
		a.searchInline = nil
		a.preload = nextVideo{}
		a.clipPreload = clipPreload{}
	}

	// Isolate native surface so background mutations never hide or retire foreground video.
	a.mainVideo = nativeSurface{}
	a.browser.switching = true

	// Install target tab pointers (without calling swapVideoState on live pages).
	a.mode = t.mode
	if t.mode.isPlugin() {
		a.activePluginID = t.pluginID
		if a.plugins == nil {
			a.plugins = map[string]*pluginApp{}
		}
		a.plugins[t.pluginID] = t.plugin
	} else {
		a.activePluginID = ""
	}
	switch t.mode {
	case modeBili:
		a.bili = t.bili
	case modeYouTube:
		a.yt = t.yt
	case modeHongguo:
		a.hg = t.hg
	case modeFanqie:
		a.fq = t.fq
	case modeRenren:
		a.rr = t.rr
	case modeTVBox:
		a.tv = t.tv
	case modeLive:
		a.ml = t.ml
	case modeXimalaya:
		a.xm = t.xm
	case modeDouyin, modeTikTok:
		if (savedMode == modeTikTok) != (t.mode == modeTikTok) {
			a.browserSwapShortPlatform(t.mode == modeTikTok)
		}
		if s := t.short; s != nil {
			a.pages = s.pages
			a.stacks = s.stacks
			if a.stacks == nil {
				a.stacks = map[*page][]*page{}
			}
			a.query = s.query
			a.paused = s.paused
			a.held = s.held
			a.sheet = s.sheet
			a.liveChat = s.liveChat
			a.theater = s.theater
			a.theaterPrev = s.theaterPrev
			if s.mine != nil {
				a.mine = s.mine
			}
			a.mineTab = s.mineTab
			a.mineFrom = s.mineFrom
			if t.mode == modeTikTok {
				a.ttFeed = s.feed
				a.ttFollow = s.follow
				a.ttLive = s.live
			} else {
				a.picks = s.picks
				a.feed = s.feed
				a.home = s.home
				a.orbitPicks = s.orbitPicks
				a.follow = s.follow
				a.friends = s.friends
				a.live = s.live
				a.drama = s.drama
				a.tab = s.tab
				a.tabPages = s.tabPages
				if a.tabPages == nil {
					a.tabPages = map[int]*page{}
				}
			}
		}
	}

	defer func() {
		a.browserCaptureCurrentIntoTab(t)
		if swappedShort {
			a.preload.close()
			a.clipPreload.close()
		}
		a.browserSuspendTabMedia(t, true)

		a.mode = savedMode
		a.activePluginID = savedPluginID
		a.query = savedQuery
		a.browser.switching = savedSwitching
		a.mainVideo = savedMainVideo
		a.bili = savedBili
		a.yt = savedYT
		a.hg = savedHG
		a.fq = savedFQ
		a.rr = savedRR
		a.tv = savedTV
		a.ml = savedML
		a.xm = savedXM

		if t.mode.isPlugin() {
			if savedPluginMapNil {
				a.plugins = nil
			} else if savedPluginHad {
				a.plugins[t.pluginID] = savedPluginPtr
			} else {
				delete(a.plugins, t.pluginID)
			}
		}
		if swappedShort {
			a.pages = savedPages
			a.stacks = savedStacks
			a.paused = savedPaused
			a.held = savedHeld
			a.sheet = savedSheet
			a.picks = savedPicks
			a.feed = savedFeed
			a.home = savedHome
			a.orbitPicks = savedOrbitPicks
			a.follow = savedFollow
			a.friends = savedFriends
			a.live = savedLive
			a.drama = savedDrama
			a.ttFeed = savedTTFeed
			a.ttFollow = savedTTFollow
			a.ttLive = savedTTLive
			a.mine = savedMine
			a.mineTab = savedMineTab
			a.mineFrom = savedMineFrom
			a.tab = savedTab
			a.tabPages = savedTabPages
			a.liveChat = savedLiveChat
			a.theater = savedTheater
			a.theaterPrev = savedTheaterPrev
			a.searchInline = savedSearchInl
			a.preload = savedPreload
			a.clipPreload = savedClipPreload
			a.me = savedMe
			a.signedIn = savedSignedIn
			a.dySnap = savedDySnap
			a.ttSnap = savedTTSnap
			a.setLiked = savedSetLiked
			a.setSaved = savedSetSaved
			a.setFollowed = savedSetFollowed
			a.likeComment = savedLikeComment
			a.publishComment = savedPublishCmt
			a.uploadCommentImage = savedUploadImg
			a.replies = savedReplies
			a.fetchLiveRoom = savedFetchLive
			a.sendDanmaku = savedSendDanmaku
		}
		a.redraw()
	}()

	fn()
}

// --- Mode Switching Inside Active Tab ---

// browserHandleModeSwitch intercepts changeMainMode while Browser Mode is active
// so switching platforms from brandSwitcher, edgeDock, or New Tab Page converts
// ONLY the active tab into a fresh isolated session of next without clobbering
// sibling tabs' instances.
func (a *app) browserHandleModeSwitch(next appMode, returning bool) bool {
	if !a.browser.on || a.browser.switching {
		return false
	}
	cur := a.browserActiveTab()
	if cur == nil {
		return false
	}
	nextPluginID := ""
	if next.isPlugin() {
		nextPluginID = a.resolvePluginID(next)
	}
	if cur.kind == browserTabMode && cur.mode == next && (!next.isPlugin() || cur.pluginID == nextPluginID) && a.browserTabHasSession(cur) {
		if !returning {
			a.applyModeStage(modeMemory{})
		}
		return true
	}
	if next == modeTikTok && a.tt == nil && a.ensureTikTokClient() == nil {
		return true
	}

	if cur.kind == browserTabMode && a.browserTabHasSession(cur) {
		a.browserCaptureCurrentIntoTab(cur)
		a.browserSuspendTabMedia(cur, false)
		a.browserDetachTabSession(cur)
	}

	a.browserClearTransientUI()
	cur.kind = browserTabMode
	cur.mode = next
	cur.pluginID = nextPluginID
	cur.customTitle = ""
	cur.stage = modeMemory{}
	cur.forward = nil
	cur.sleeping = false
	cur.lastActiveAt = a.clockNow()

	a.browser.switching = true
	a.browserMountTab(cur, returning)
	a.browser.switching = false

	a.browserApplyTabVolume(cur)
	if a.win != nil {
		a.win.SetTitle(tl(a.windowTitle()))
	}
	a.syncSplitWindowTitle()
	a.saveSettings()
	a.scheduleHeapTrim()
	a.syncNowPlaying()
	a.redraw()
	return true
}
