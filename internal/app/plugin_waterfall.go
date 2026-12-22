package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// plugin_waterfall.go is the desktop for a plugin whose manifest says
// "layout": "waterfall" (MyXHS), laid out as xiaohongshu.com: the plugin's
// channels in the sidebar (发现, 视频, and 我 once signed in), a row of tabs
// over each channel (its first filter's options), and the notes as a
// masonry of covers that keep their shape, each with its title, author and
// likes. A channel's notes come from BrowseCatalog with Kind set to the
// channel's id and the tab as that filter's value.

// A waterfall keeps more pictures than the other modes' default (keepPictures,
// pictureBudget, 48 and 12 MiB): a screen of it is some 20 covers of about
// 480x640, 1.2 MB each, and as many avatars, and an open note adds its
// picture at up to 1600 (some 8 MB), its comments' avatars and emojis. Under
// the default a note's page sent the covers away, to load again one after
// another on the way back, as MyBili's watch page did (#349).
const (
	pluginWaterfallPictureKeep   = 240
	pluginWaterfallPictureBudget = 64 << 20
)

const (
	pluginWaterfallMinW           = 250 // 5 columns at a full-width window, as the site has
	pluginWaterfallMaxCol         = 5
	pluginWaterfallGap            = 20
	pluginWaterfallFooter         = 64 // title and author line under a cover, for balancing the columns
	pluginWaterfallPrefetchMargin = 1400
	pluginWaterfallPrefetchDwell  = 60 * time.Millisecond
	// pluginWaterfallPagesAhead is how many pages of the list are kept below
	// the window. A page of MyIns takes 2-3 s to come and its covers 1.5 s
	// more (measured 2026-12-21), and at a reading pace that is about two
	// pages of scrolling; asked for 1400 DIPs ahead, it came after the end
	// had shown 正在加载.
	pluginWaterfallPagesAhead = 2
)

// notePageHeight keeps how tall a page of l stands in columns that the
// waterfall laid out as heights.
func (l *pluginCardList) notePageHeight(heights []float32) {
	if l == nil || l.page <= 1 || len(heights) == 0 {
		return
	}
	l.pageH = slices.Max(heights) / float32(l.page-1)
}

// pluginWaterfall holds a waterfall plugin's channels and their lists.
type pluginWaterfall struct {
	chans           []plugin.ChannelSpec
	chansAuth       int8 // the sign-in state chans were read for: 1 signed out, 2 signed in
	chansBusy       bool
	chanID          string
	tab             map[string]string
	lists           map[string]*pluginCardList
	scroll          ui.ScrollState
	sticky          pluginStickyBar
	scrollOwner     string
	notes           map[string]*pluginNoteState
	seq             *pluginCardList
	emojis          map[string]string
	emojisAsked     bool
	boards          []plugin.CollectionBoard
	boardsAuth      int8
	boardsBusy      bool
	boardsLoaded    bool
	boardsErr       string
	boardPickWork   string
	wheelAcc        float32
	wheelAt         time.Time
	insMeProf       *pluginUserPage
	insUserMediaTab map[string]string
}

func pluginIsWaterfall(p *pluginApp) bool {
	return p != nil && p.manifest.Layout == plugin.LayoutWaterfall
}

func pluginAuthState(p *pluginApp) int8 {
	return onOff(p.authInfo.SignedIn, int8(2), 1)
}

// waterfallChannels are the channels as last read from the plugin,
// or its manifest's before that.
func (p *pluginApp) waterfallChannels() []plugin.ChannelSpec {
	if len(p.wf.chans) > 0 {
		return p.wf.chans
	}
	return p.manifest.Channels
}

func (p *pluginApp) waterfallHasDeclarativeChannelViews() bool {
	if p == nil {
		return false
	}
	for _, ch := range p.waterfallChannels() {
		if strings.TrimSpace(ch.View) != "" || ch.ViewOptions != nil {
			return true
		}
	}
	return false
}

func (p *pluginApp) waterfallChannel() (plugin.ChannelSpec, bool) {
	chans := p.waterfallChannels()
	for _, ch := range chans {
		if ch.ID == p.wf.chanID {
			return ch, true
		}
	}
	if len(chans) > 0 {
		return chans[0], true
	}
	return plugin.ChannelSpec{}, false
}

// waterfallTabs is the channel's row of tabs: its first filter's key and options.
func waterfallTabs(ch plugin.ChannelSpec) (string, []plugin.FilterOption) {
	if len(ch.Filters) == 0 {
		return "", nil
	}
	return ch.Filters[0].Key, ch.Filters[0].Options
}

func (p *pluginApp) waterfallTab(ch plugin.ChannelSpec) string {
	if v, ok := p.wf.tab[ch.ID]; ok {
		return v
	}
	if _, opts := waterfallTabs(ch); len(opts) > 0 {
		return opts[0].Value
	}
	return ""
}

func (p *pluginApp) waterfallList(ch plugin.ChannelSpec) *pluginCardList {
	key := ch.ID + "\x00" + p.waterfallTab(ch)
	if p.wf.lists == nil {
		p.wf.lists = map[string]*pluginCardList{}
	}
	l := p.wf.lists[key]
	if l == nil {
		l = newPluginCardList()
		p.wf.lists[key] = l
	}
	return l
}

// pluginWaterfallEnsure reads the channels again when signing in or out
// changed them, and loads the shown list's first page.
func (a *app) pluginWaterfallEnsure(p *pluginApp) {
	if p.hasCap(plugin.CapCookieAuth) && !p.authChecked {
		return // the channels depend on it: 我 is there only signed in
	}
	if st := pluginAuthState(p); p.wf.chansAuth != st && !p.wf.chansBusy {
		a.pluginWaterfallLoadChannels(p, st)
	}
	ch, ok := p.waterfallChannel()
	if !ok {
		return
	}
	if l := p.waterfallList(ch); !l.loaded && !l.loading && l.err == "" {
		a.pluginWaterfallLoad(p, ch, false)
	}
}

func (a *app) pluginWaterfallLoadChannels(p *pluginApp, st int8) {
	p.wf.chansBusy = true
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		specs, err := inst.Channels(ctx)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) {
				return
			}
			p.wf.chansBusy = false
			p.wf.chansAuth = st
			if err == nil && len(specs) > 0 {
				p.wf.chans = specs
			}
		})
	}()
}

func (a *app) pluginWaterfallLoad(p *pluginApp, ch plugin.ChannelSpec, more bool) {
	a.pluginWaterfallLoadWith(p, ch, more, false)
}

func (a *app) pluginWaterfallLoadWith(p *pluginApp, ch plugin.ChannelSpec, more, refresh bool) {
	if p == nil || p.inst == nil {
		return
	}
	l := p.waterfallList(ch)
	if !refresh && l.loading {
		return
	}
	reqPage := 1
	if more {
		if !l.hasMore {
			return
		}
		reqPage = max(1, l.page)
	} else {
		l.reset()
	}
	l.loading = true
	l.err = ""
	gen := l.gen
	q := plugin.BrowseQuery{Kind: ch.ID, Page: reqPage, Limit: pluginCatalogPageLimit}
	if key, _ := waterfallTabs(ch); key != "" {
		q.Filters = map[string]string{key: p.waterfallTab(ch)}
	}
	if refresh {
		if q.Filters == nil {
			q.Filters = map[string]string{}
		}
		q.Filters["refresh"] = "1"
	}
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		res, err := inst.BrowseCatalog(ctx, q)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || l.gen != gen {
				return
			}
			l.loading = false
			if err != nil {
				l.err = err.Error()
				return
			}
			l.loaded = true
			if aspect := pluginFirstNonEmpty(res.CardAspect, res.Aspect); aspect != "" {
				l.cardAspect = aspect
			}
			added := l.appendUnique(res.Cards)
			l.page = reqPage + 1
			l.hasMore = res.HasMore && added > 0
		})
	}()
}

func (a *app) pluginWaterfallSelect(p *pluginApp, id string) {
	a.pluginStopHoverPreview(p)
	root := onOff(pluginIsTimeline(p), pluginRootTimeline, pluginRootWaterfall)
	if len(p.stack) == 0 && (p.root == root || pluginIsSocialFeed(p)) {
		if cur, ok := p.waterfallChannel(); ok && cur.ID == id {
			p.root = root
			p.wf.chanID = id
			a.pluginWaterfallRefresh(p, cur)
			return
		}
	}
	for len(p.stack) > 0 {
		a.pluginPopFor(p)
	}
	p.root = root
	p.wf.chanID = id
	a.pluginEnsureLoadedFor(p)
}

func (a *app) pluginWaterfallRefresh(p *pluginApp, ch plugin.ChannelSpec) {
	a.pluginStopHoverPreview(p)
	p.wf.scrollOwner = ""
	pluginResetScrollAndSticky(&p.wf.scroll, &p.wf.sticky)
	if pluginIsTimeline(p) && ch.ID == "me" && p.tl.selfProf != nil {
		a.pluginLoadUserProfile(p, p.tl.selfProf)
	}
	if (ch.EffectiveView(p.manifest) == plugin.ChannelViewProfile || (isInsPlugin(p) && ch.ID == "me")) && p.wf.insMeProf != nil {
		a.pluginLoadUserProfile(p, p.wf.insMeProf)
	}
	a.pluginWaterfallLoadWith(p, ch, false, true)
}

func (a *app) pluginActiveRefreshFunc() func() {
	if !a.mode.isPlugin() {
		return nil
	}
	p := a.activePlugin()
	if p == nil || p.inst == nil {
		return nil
	}
	if p.root == pluginRootHome {
		if fn := a.pluginReadingRefreshKey(); fn != nil {
			return fn
		}
	}
	if top := p.top(); top != nil {
		if top.kind == pluginPageSearch && top.search != nil {
			return func() {
				a.pluginLoadSearchPage(p, top, false)
				if top.user != nil {
					a.pluginLoadUserProfile(p, top.user)
				}
			}
		}
		if top.kind == pluginPageGallery && top.gallery != nil {
			return func() { a.pluginLoadGallery(p, top) }
		}
		return nil
	}
	if pluginIsFeed(p) {
		if p.feed.drill != nil && p.feed.drill.qid != "" {
			drill := p.feed.drill
			return func() {
				qs := a.pluginFeedEnsureQState(p, drill.qid)
				a.pluginFeedLoadPage(p, qs.answers, plugin.BrowseQuery{Filters: map[string]string{"list": drill.qid}}, false)
			}
		}
		if ch, ok := p.feedChannel(); ok {
			return func() {
				p.feed.scrollOwner = ""
				a.pluginFeedLoad(p, ch.ID, false)
			}
		}
		return nil
	}
	if pluginIsSocialFeed(p) {
		if ch, ok := p.waterfallChannel(); ok {
			return func() { a.pluginWaterfallRefresh(p, ch) }
		}
		return nil
	}
	if p.root == pluginRootAISearch {
		return nil
	}
	return func() { a.pluginRefreshRootFor(p) }
}

// pluginWaterfallDockIcon picks a sidebar icon for a channel by its id.
func pluginWaterfallDockIcon(id string) *ui.SVG {
	switch id {
	case "explore", "home":
		return iconCompass
	case "video":
		return iconFilm
	case "me":
		return iconUser
	}
	return iconGrid
}

var (
	pluginChannelSVGMu    sync.Mutex
	pluginChannelSVGCache = map[string]*ui.SVG{}
)

func pluginLookupNamedIcon(name string) *ui.SVG {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "home":
		return iconInsHome
	case "explore", "compass":
		return iconCompass
	case "reels":
		return iconInsReels
	case "video", "film":
		return iconFilm
	case "profile", "user", "me":
		return iconUser
	case "bookmark", "collect":
		return iconInsBookmark
	case "grid":
		return iconGrid
	case "heart", "like":
		return iconHeart
	case "images", "gallery":
		return iconImages
	case "live":
		return iconLive
	case "pin":
		return iconPin
	case "comment":
		return iconCommentLine
	case "repost":
		return iconRepost
	case "play":
		return iconPlay
	}
	return nil
}

func pluginResolveCustomSVG(p *pluginApp, iconRef string) *ui.SVG {
	ref := strings.TrimSpace(iconRef)
	if ref == "" {
		return nil
	}
	if named := pluginLookupNamedIcon(ref); named != nil {
		return named
	}
	var raw []byte
	if strings.HasPrefix(ref, "<svg") {
		raw = []byte(ref)
	} else if p != nil {
		if b := p.manifest.Icons[ref]; len(b) > 0 {
			raw = b
		} else {
			clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(ref, "\\", "/")), "/")
			if clean != "" && clean != "." && !strings.HasPrefix(clean, "..") {
				if b := p.manifest.Icons[clean]; len(b) > 0 {
					raw = b
				} else if dir := strings.TrimSpace(p.manifest.SourceDir); dir != "" {
					full := filepath.Join(dir, filepath.FromSlash(clean))
					if rel, err := filepath.Rel(dir, full); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
						if data, err := os.ReadFile(full); err == nil && len(data) > 0 {
							raw = data
						}
					}
				}
			}
		}
	}
	if len(raw) == 0 {
		return nil
	}
	sum := sha256.Sum256(raw)
	pluginID := ""
	if p != nil {
		pluginID = p.id
	}
	cacheKey := pluginID + "\x00" + ref + "\x00" + hex.EncodeToString(sum[:8])
	pluginChannelSVGMu.Lock()
	if svg, ok := pluginChannelSVGCache[cacheKey]; ok {
		pluginChannelSVGMu.Unlock()
		return svg
	}
	pluginChannelSVGMu.Unlock()

	svg, err := ui.ParseSVG(raw)
	if err != nil || svg == nil {
		return nil
	}
	pluginChannelSVGMu.Lock()
	pluginChannelSVGCache[cacheKey] = svg
	pluginChannelSVGMu.Unlock()
	return svg
}

func pluginWaterfallChannelIcon(p *pluginApp, id string) *ui.SVG {
	if p != nil {
		for _, ch := range p.waterfallChannels() {
			if ch.ID != id {
				continue
			}
			if svg := pluginResolveCustomSVG(p, ch.Icon); svg != nil {
				return svg
			}
			if strings.TrimSpace(ch.View) != "" || ch.ViewOptions != nil {
				switch ch.EffectiveView(p.manifest) {
				case plugin.ChannelViewStream:
					return iconInsHome
				case plugin.ChannelViewProfile:
					return iconUser
				case plugin.ChannelViewShortFeed:
					return iconFilm
				case plugin.ChannelViewMasonry:
					if ch.EffectiveCardStyle() == "reels" {
						return iconInsReels
					}
					if id == "explore" {
						return iconCompass
					}
				}
			}
			break
		}
	}
	if isInsPlugin(p) {
		switch id {
		case "home":
			return iconInsHome
		case "explore":
			return iconCompass
		case "video":
			return iconInsReels
		case "me":
			return iconUser
		}
	}
	return pluginWaterfallDockIcon(id)
}

func (a *app) pluginWaterfallView(c *ui.Context, p *pluginApp) {
	if p.waterfallHasDeclarativeChannelViews() || isInsPlugin(p) {
		a.pluginDeclarativeWaterfallView(c, p)
		return
	}
	ch, ok := p.waterfallChannel()
	if !ok {
		return
	}
	inset, innerW := a.pluginWaterfallInner(c, p)
	a.pluginEnsureEmojis(p) // for the titles
	prefix := "pl-" + p.id + "-wf"
	l := p.waterfallList(ch)
	_, tabs := waterfallTabs(ch)
	cur := p.waterfallTab(ch)
	owner := ch.ID + "\x00" + cur
	if p.wf.scrollOwner != owner {
		p.wf.scrollOwner = owner
		pluginResetScrollAndSticky(&p.wf.scroll, &p.wf.sticky)
	}
	renderTabs := func(barPrefix string, floating bool) ui.Element {
		row := ui.Row(c.Key(barPrefix + "-tabs")).Gap(4).AlignItems(ui.Center).Wrap()
		if floating {
			row.Padding(8, 12).Radius(16).Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow)
		}
		row.Children(func() {
			for _, opt := range tabs {
				on := opt.Value == cur
				label := pluginFirstNonEmpty(opt.Label, opt.Value)
				b := ui.ButtonBase(c.Key(barPrefix + "-tab:" + ch.ID + ":" + opt.Value)).Height(36).PaddingX(16).Radius(18).
					AlignItems(ui.Center).FocusRing(false).Label(rawStr(label))
				hovered := b.Hovered()
				b.Background(onOff(on, pal.well, onOff(hovered, pal.hover, ui.Transparent))).Children(func() {
					rawText(c, label).FontSize(15).FontWeight(onOff(on, 600, 400)).
						TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
				})
				switch {
				case b.Clicked() && on: // the tab showing, pressed again: refreshed
					a.pluginWaterfallRefresh(p, ch)
				case b.Clicked():
					if p.wf.tab == nil {
						p.wf.tab = map[string]string{}
					}
					p.wf.tab[ch.ID] = opt.Value
					pluginResetScrollAndSticky(&p.wf.scroll, &p.wf.sticky)
					a.pluginEnsureLoadedFor(p)
				}
			}
		})
		return row
	}

	p.wf.sticky.applyPendingReset(&p.wf.scroll)
	a.registerBackToTopScroll(&p.wf.scroll)
	showSticky, hideInFlow := false, false
	if len(tabs) > 0 {
		showSticky, hideInFlow = p.wf.sticky.update(p.wf.scroll.Y)
	}
	ui.Scroll(c.Key(prefix+"-scroll:"+owner)).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(18).
		TrackScroll(&p.wf.scroll).Children(func() {
		if len(tabs) > 0 {
			if hideInFlow {
				ui.Box(c.Key(prefix + "-tabs-spacer")).Height(p.wf.sticky.headerH)
			} else {
				p.wf.sticky.trackHeight(c, renderTabs(prefix, false))
			}
		}

		if len(l.items) == 0 {
			if pluginGuestRefused(p, l) {
				a.pluginWaterfallFoot(c, p, prefix+":"+owner, l, nil)
				return
			}
			a.pluginErrorBanner(c, prefix+":"+owner, l.err, func() { a.pluginWaterfallLoad(p, ch, false) })
			switch {
			case l.loading || !l.loaded && l.err == "":
				ui.Text(c, tl("正在加载笔记…")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			case l.loaded:
				ui.Text(c, tl("这里还没有笔记")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			}
			return
		}
		a.pluginWaterfall(c, p, prefix+"-grid:"+owner, l, innerW)
		a.pluginWaterfallFoot(c, p, prefix+":"+owner, l, func() { a.pluginWaterfallLoad(p, ch, true) })
	})
	if showSticky {
		pluginStickyOverlay(c, prefix+"-tabs-sticky-wrap", a.pageLeft()+inset, inset+barGutter, &p.wf.sticky, func() ui.Element {
			return renderTabs(prefix+"-sticky", true)
		})
	}
}

// pluginWaterfallFoot ends a waterfall: the next page loads as it shows. A
// page the site refuses to a guest (its captcha after the first page) asks
// to sign in instead of showing the error.
func (a *app) pluginWaterfallFoot(c *ui.Context, p *pluginApp, key string, l *pluginCardList, onMore func()) {
	if pluginGuestRefused(p, l) {
		ui.Row(c.Key(key+":login")).Justify(ui.Center).Gap(12).AlignItems(ui.Center).Padding(12, 0).Children(func() {
			ui.Text(c, tl(onOff(isInsPlugin(p) || p.waterfallHasDeclarativeChannelViews(), "登录后继续浏览更多内容", "登录后继续浏览更多笔记"))).FontSize(13).TextColor(pal.muted)
			if ui.Button(c.Key(key+":login-btn"), tl("登录")).Clicked() {
				a.pluginOpenAuth(p)
			}
		})
		return
	}
	a.pluginErrorBanner(c, key+":more", l.err, onMore)
	if !l.hasMore && !l.loading {
		return
	}
	foot := ui.Row(c.Key("pl-more-row:"+key)).Justify(ui.Center).Padding(10, 0, 8, 0).Children(func() {
		label := onOff(l.loading, "正在加载…", "加载更多")
		if ui.Button(c.Key("pl-more:"+key), tl(label)).Disabled(l.loading).Clicked() && onMore != nil {
			onMore()
		}
	})
	margin := max(pluginWaterfallPrefetchMargin, pluginWaterfallPagesAhead*l.pageH)
	l.auto.loadWith(c, foot, len(l.items), l.hasMore && !l.loading && l.err == "", margin, pluginWaterfallPrefetchDwell, onMore)
}

// pluginGuestRefused: the list failed for a guest of a plugin one can sign
// in to, which on xiaohongshu.com is its captcha; signing in is the way on.
func pluginGuestRefused(p *pluginApp, l *pluginCardList) bool {
	return l.err != "" && !p.authInfo.SignedIn && (pluginQRCapable(p) || p.hasCap(plugin.CapCookieAuth))
}

// pluginWaterfallAspect is a cover's width over height as the waterfall
// draws it: the card's own shape, no taller than 3:4 nor wider than 4:3
// (as on the site), 3:4 when unknown.
func pluginWaterfallAspect(card plugin.CatalogCard) float32 {
	r := float32(card.PosterAspect)
	if r <= 0 {
		return 0.75
	}
	return max(0.75, min(4.0/3, r))
}

func pluginWaterfallCardAspect(p *pluginApp, pageAspect string, card plugin.CatalogCard) float32 {
	if strings.TrimSpace(card.CoverAspect) != "" || strings.TrimSpace(card.Aspect) != "" || (card.Width > 0 && card.Height > 0) {
		if r, ok := card.EffectiveAspect(); ok {
			return float32(r)
		}
	}
	if card.PosterAspect > 0 {
		return pluginWaterfallAspect(card)
	}
	var m plugin.Manifest
	var chAspect string
	if p != nil {
		m = p.manifest
		if ch, ok := p.waterfallChannel(); ok {
			if a, ok := ch.EffectiveCardAspect(); ok {
				chAspect = fmt.Sprintf("%g", a)
			}
		}
	}
	if r, ok := plugin.ResolveCardAspect(card, m, pageAspect, chAspect); ok {
		return float32(r)
	}
	return 0.75
}

// pluginWaterfall lays cards out in columns, each card going to the column
// that is shortest so far, so the columns end about level.
func (a *app) pluginWaterfall(c *ui.Context, p *pluginApp, key string, l *pluginCardList, innerW float32) {
	cards := l.items
	gap := float32(pluginWaterfallGap)
	cols := max(2, min(pluginWaterfallMaxCol, int((innerW+gap)/(pluginWaterfallMinW+gap))))
	colW := (innerW - gap*float32(cols-1)) / float32(cols)
	columns := make([][]int, cols)
	heights := make([]float32, cols)
	for i, card := range cards {
		shortest := 0
		for j := range heights {
			if heights[j] < heights[shortest] {
				shortest = j
			}
		}
		columns[shortest] = append(columns[shortest], i)
		heights[shortest] += colW/pluginWaterfallCardAspect(p, l.cardAspect, card) + pluginWaterfallFooter + gap
	}
	l.notePageHeight(heights)
	ui.Row(c.Key(key)).Gap(gap).AlignItems(ui.Start).Children(func() {
		for j, idx := range columns {
			ui.Column(c.Key(fmt.Sprintf("%s:col:%d", key, j))).Width(colW).Gap(gap + 4).Children(func() {
				for _, i := range idx {
					a.pluginNoteCard(c, p, fmt.Sprintf("%s:%d:%s", key, i, cards[i].ID), cards[i], colW, l)
				}
			})
		}
	})
}

// pluginNoteCard is one note in the waterfall: its cover (▶ on a video), a
// title of up to two lines, the author's avatar and name, and the likes.
func (a *app) pluginNoteCard(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, w float32, from *pluginCardList) {
	title := pluginFirstNonEmpty(card.Title, card.ID)
	btn := ui.ButtonBase(c.Key(key)).Column().Width(w).Gap(8).AlignItems(ui.Stretch).FocusRing(false).Label(rawStr(title))
	a.coverMenu(btn, p.img, card.PosterURL, p.id, title, card.ID)
	hovered := btn.Hovered()
	btn.Children(func() {
		pageAspect := ""
		if from != nil {
			pageAspect = from.cardAspect
		}
		aspect := pluginWaterfallCardAspect(p, pageAspect, card)
		textOnly := card.PosterURL == "" && card.ContentKind == plugin.ContentKindGallery
		cover := ui.Box(c.Key(key + ":cover")).Width(w).Height(w / aspect).Radius(14).Clip().
			Background(onOff(textOnly, pal.raised, pal.well))
		if textOnly {
			cover.Border(1, pal.cardBorder)
		}
		if hovered {
			cover.Shadow(0, 10, 24, -8, pal.cardShadow)
		}
		cover.Children(func() {
			if p.img != nil && card.PosterURL != "" {
				if bmp := p.img.getSized(card.PosterURL, coverEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				}
			} else if textOnly {
				if excerpt := strings.TrimSpace(pluginFirstNonEmpty(card.Description, card.Title)); excerpt != "" {
					maxLines := onOff(aspect > 1.0, 5, 7)
					ui.Column(c.Key(key+":text-cover")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
						Padding(16, 16).Gap(10).Justify(ui.Start).PassThrough().Children(func() {
						ui.Box(c).Width(22).Height(3).Radius(2).Background(pal.accent.Alpha(0.75)).PassThrough()
						rawText(c, excerpt).FontSize(13.5).LineHeight(1.55).MaxLines(maxLines).TextColor(pal.text).PassThrough()
					})
				}
			}
			if card.ContentKind != plugin.ContentKindGallery {
				ui.Box(c).Absolute().Top(10).Right(10).Size(24, 24).Radius(12).Center().Background(ui.RGBA(0, 0, 0, 0.42)).Children(func() {
					ui.Icon(c, iconPlay).Size(11, 11).TextColor(white)
				})
			}
			a.pluginCardHoverPreview(c, p, cover, card)
		})
		a.pluginNoteText(c, p, key+":title", title, noteText{size: 14, weight: 500}).LineHeight(1.4).MaxLines(2).Padding(0, 4).
			TextColor(onOff(hovered, pal.accent, pal.strong))
		author := ""
		if len(card.Actors) > 0 {
			author = strings.TrimSpace(card.Actors[0])
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 4).Children(func() {
			// The author opens their page, as on the site; the rest of the card the note.
			a.pluginPersonButton(c, p, key+":who", plugin.NoteUser{ID: card.AuthorID, Name: author, Token: card.AuthorToken}, func(over bool) {
				a.pluginNoteCardAuthor(c, p, card, author, over)
			})
			ui.Box(c).Grow(1)
			ui.Icon(c, iconHeart).Size(14, 14).TextColor(pal.muted)
			rawText(c, fqFormatCompactCount(int64(card.HeatValue))).FontSize(12.5).TextColor(pal.muted).SingleLine()
		})
	})
	if btn.Clicked() {
		p.wf.seq = from
		a.pluginOpenCardFor(p, card)
	}
}

// pluginNoteCardAuthor is a card's author: their avatar and name.
func (a *app) pluginNoteCardAuthor(c *ui.Context, p *pluginApp, card plugin.CatalogCard, author string, hovered bool) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
		ui.Box(c).Size(20, 20).Radius(10).Clip().Background(pal.well).Children(func() {
			if p.img != nil && card.AvatarURL != "" {
				// the key and size pluginAvatar loads it at, for one copy across the note's page
				if bmp := p.img.getKeyed("@cmav:"+card.AvatarURL, card.AvatarURL, 96); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
			}
		})
		rawText(c, author).FontSize(12.5).TextColor(onOff(hovered, pal.text, pal.muted)).SingleLine().Shrink(1).MinWidth(0)
	})
}

// pluginWaterfallInner is the width a waterfall's columns share, and the
// side margin around them.
func (a *app) pluginWaterfallInner(c *ui.Context, p *pluginApp) (inset, inner float32) {
	w, _ := a.roomSize(c)
	inset = 24
	return inset, max(360, w-a.pageLeft()-2*inset-barGutter)
}

// pluginWaterfallSearchField centers the site's wider search pill over the
// notes, between the top bar's left and right groups.
func (a *app) pluginWaterfallSearchField(c *ui.Context, p *pluginApp) (left, width float32) {
	w, _ := a.roomSize(c)
	l, r := a.topLeftEnd, a.topRightX
	if l <= 0 {
		l = brandBarLeft() + 150
	}
	if r <= 0 {
		r = w - 330
	}
	l, r = l+topGap, r-topGap
	mid := (w + a.pageLeft()) / 2
	width = min(600, 2*min(mid-l, r-mid))
	if width >= 260 {
		return mid - width/2, width
	}
	width = max(0, min(600, r-l))
	return r - width, width
}
