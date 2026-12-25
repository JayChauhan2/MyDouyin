package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/tvbox"

	"github.com/egoist/mygo/ui"
)

// splitTVTab selects the active MyTV tab in the secondary split pane (#508).
type splitTVTab uint8

const (
	splitTVVod splitTVTab = iota
	splitTVLive
	splitTVMine
)

// splitPicker is the side pane's own way to choose what it plays: a search of
// the side's mode, what was watched there, and what the mode's home offers.
// A pick plays in the side; the main pane, its mode and its search box
// (a.query) stay as they are.
type splitPicker struct {
	open      bool       // shown over what the side plays; a side playing nothing shows it anyway
	mode      appMode    // the side mode the search below is for
	tvTab     splitTVTab // MyTV secondary-pane tab: 点播 / 直播 / 我的
	query     string
	searchBox ui.Handle
	searched  string // the query results answer, "" before a search
	results   []hub.Item
	searching bool
	searchErr string
	gen       int
	liveList  ui.ListState
	hist      map[hub.Source]*splitHist // the site's own history, by source, as last read
}

// splitHist is one source's site history as the picker last read it.
type splitHist struct {
	items   []hub.Item
	loading bool
	at      time.Time
}

const (
	splitPickRecent    = 10
	splitPickFeed      = 12
	splitPickFeedWide  = 24
	splitWideThreshold = float32(720)

	// A pick is a poster for the portrait sources (红果, 人人, MyTV) and a
	// 16:9 cover for the rest. Wide panes (detached secondary windows or zoomed
	// split panes) align with the main screen's card scale; narrow docked panes
	// stay compact and fall back to list rows when two 16:9 covers do not fit.
	splitPosterMin     = float32(132)
	splitPosterMinWide = float32(172)
	splitWideMin       = float32(210)
	splitWideMinWide   = float32(260)
	splitPosterTall    = float32(4) / 3
	splitWideTall      = float32(9) / 16
)

type splitPickStyle struct {
	wide      bool
	pad       float32
	gap       float32
	rowGap    float32
	radius    float32
	titleSize float32
	subSize   float32
	headSize  float32
	badgeSize float32
	tileGap   float32
	cols      int
	tileW     float32
}

func splitPickLayout(w float32, portrait bool) splitPickStyle {
	wide := w >= splitWideThreshold
	st := splitPickStyle{
		wide:      wide,
		pad:       onOff(wide, float32(24), 16),
		gap:       onOff(wide, onOff(portrait, float32(16), 18), 12),
		rowGap:    onOff(wide, onOff(portrait, float32(22), 24), 14),
		radius:    onOff(wide, float32(10), 9),
		titleSize: onOff(wide, onOff(portrait, float32(13.5), 14), 13),
		subSize:   11.5,
		headSize:  onOff(wide, float32(16), 14),
		badgeSize: onOff(wide, float32(11), 10.5),
		tileGap:   onOff(wide, float32(7), 6),
	}
	room := max(120, w-2*st.pad-barGutter-4)
	minW := onOff(wide,
		onOff(portrait, splitPosterMinWide, splitWideMinWide),
		onOff(portrait, splitPosterMin, splitWideMin),
	)
	st.cols = max(1, int((room+st.gap)/(minW+st.gap)))
	if st.cols >= 2 {
		st.tileW = float32(int((room - st.gap*float32(st.cols-1)) / float32(st.cols)))
	} else {
		st.tileW = onOff(portrait, min(float32(132), max(96, room*0.44)), min(float32(210), max(164, room*0.72)))
	}
	return st
}

// splitPlay starts it in the side pane, from where it stopped: no mode
// switches, and the main pane plays on.
func (a *app) splitPlay(it hub.Item) {
	if !a.split.on || it.ID == "" || modeHubSource(a.split.side) != it.Source {
		return
	}
	a.split.picker.open = false
	a.hubResume(it)
}

// splitPickerSearch searches the side's mode for the picker's query.
func (a *app) splitPickerSearch() {
	p := &a.split.picker
	q := strings.TrimSpace(p.query)
	if q == "" {
		return
	}
	src := modeHubSource(a.split.side)
	if a.hub != nil {
		a.hub.RecordSearch(q, src)
	}
	p.gen++
	gen := p.gen
	p.searched, p.results, p.searching, p.searchErr = q, nil, true, ""
	prov := a.splitProvider(src)
	if prov == nil {
		p.searching, p.searchErr = false, "这个模式还没准备好"
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		items, err := prov.Search(ctx, q)
		cancel()
		a.post(func() {
			if gen != p.gen {
				return
			}
			p.searching, p.results = false, items
			if err != nil {
				p.searchErr = err.Error()
			}
		})
	}()
}

// splitProvider is src's hub provider, its mode set up first.
func (a *app) splitProvider(src hub.Source) hub.Provider {
	a.hubEnsure(src)
	for _, prov := range a.hubProviders() {
		if prov.Source() == src {
			return prov
		}
	}
	return nil
}

// splitRecent is what was watched in src, newest first: the local log at
// once, the site's own history merged in as it comes, read again after a
// minute.
func (a *app) splitRecent(src hub.Source) []hub.Item {
	p := &a.split.picker
	if p.hist == nil {
		p.hist = map[hub.Source]*splitHist{}
	}
	h := p.hist[src]
	if h == nil {
		h = &splitHist{}
		p.hist[src] = h
	}
	if !h.loading && time.Since(h.at) > time.Minute {
		if prov := a.splitProvider(src); prov != nil {
			h.loading = true
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				items, _ := prov.Recent(ctx)
				cancel()
				a.post(func() { h.items, h.loading, h.at = items, false, time.Now() })
			}()
		}
	}
	if a.hub == nil {
		return nil
	}
	var local []hub.Item
	for _, it := range a.hub.Recent(0) {
		if it.Source == src {
			local = append(local, it)
		}
	}
	return a.hub.Visible(hub.Merge(local, h.items))
}

// splitFeed is what m's home offers, loading it the first time: the same
// lists the mode shows in the main pane, whose own loading waits for that.
func (a *app) splitFeed(m appMode) (items []hub.Item, loading bool, errText string) {
	switch m {
	case modeHongguo:
		h := a.ensureHG()
		l := h.discoverList(hgDiscoverChannels[0])
		if !l.loaded && !l.loading && l.err.Kind == hg.ErrKindNone {
			a.hgLoadDiscover(hgDiscoverChannels[0], true)
		}
		for _, s := range l.items {
			author := strings.Join(s.Actors, " ")
			if author == "" {
				author = hgSeriesSubtitle(s)
			}
			items = append(items, hub.Item{Source: hub.Hongguo, ID: s.ID, Title: s.Title, Author: author, Cover: s.CoverURL})
		}
		return items, l.loading, l.err.Message
	case modeBili:
		b := a.ensureBili()
		if b == nil {
			return nil, false, ""
		}
		l := b.homeList(0)
		if !l.loaded && !l.loading && l.err == "" {
			a.biliLoadHome(0, false)
		}
		for _, v := range l.items {
			items = append(items, hub.Item{Source: hub.Bili, ID: v.BVID, Title: v.Title, Author: v.Owner.Name, Cover: v.Cover, Duration: v.Duration})
		}
		return items, l.loading, l.err
	case modeYouTube:
		y := a.ensureYT()
		if y == nil {
			return nil, false, ""
		}
		if !y.home.loaded && !y.home.loading && y.home.err == "" {
			a.ytLoadHome(true)
		}
		return ytHubItems(y.home.items), y.home.loading, y.home.err
	case modeRenren:
		r := a.ensureRR()
		if r == nil {
			return nil, false, ""
		}
		ch, ok := r.activeChannel()
		if !ok {
			if !r.chanLoaded && !r.chanLoading && r.chanErr == "" {
				a.rrLoadChannels() // and the channel's home after
			}
			return nil, r.chanLoading, r.chanErr
		}
		feed := r.homeFeed(rrChannelFeedKey(ch))
		if !feed.loaded && !feed.loading && feed.err == "" {
			a.rrLoadHome(ch, false)
		}
		for _, sec := range feed.sections {
			for _, d := range sec.Items {
				items = append(items, hub.Item{Source: hub.Renren, ID: d.ID, Title: d.Title, Author: strings.Join(rrNonEmpty(d.Area, d.Year), " · "), Cover: d.CoverURL})
			}
		}
		for _, d := range feed.flowItems {
			items = append(items, hub.Item{Source: hub.Renren, ID: d.ID, Title: d.Title, Cover: d.CoverURL})
		}
		return items, feed.loading, feed.err
	case modeTVBox:
		t := a.ensureTV()
		if t.svc == nil {
			return nil, false, ""
		}
		if t.loaded == nil {
			if !t.configLoading && t.configErr == "" {
				sub, ok := t.initialSub()
				if !ok {
					return nil, false, "先在 MyTV 里添加订阅"
				}
				a.tvActivateSub(sub)
			}
			return nil, t.configLoading, t.configErr
		}
		if !t.homeLoaded && !t.homeLoading && t.homeErr == "" {
			a.tvLoadHome()
		}
		vods := t.homeItems
		if len(vods) == 0 && t.vodList != nil {
			vods = t.vodList.items
		}
		for _, v := range vods {
			if tvPlayable(v) {
				items = append(items, hub.Item{Source: hub.TVBox, ID: tvHubEncodeID(v.SiteKey, v.ID), Title: v.Title, Author: tvJoin(v.Remarks), Cover: v.CoverURL})
			}
		}
		return items, t.homeLoading, t.homeErr
	case modeLive:
		return a.liveSplitFeed()
	default:
		if !m.isPlugin() {
			break
		}
		p := a.ensurePlugin(a.resolvePluginID(m))
		if p == nil || p.inst == nil {
			return nil, false, ""
		}
		if !p.homeLoaded && !p.homeLoading && p.homeErr == "" {
			a.pluginLoadHomeFor(p, false)
		}
		seen := map[string]bool{}
		src := p.hubSource()
		for _, sec := range p.homeSections {
			for _, card := range sec.Cards {
				id := strings.TrimSpace(card.ID)
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				items = append(items, hub.Item{
					Source: src,
					ID:     id,
					Title:  card.Title,
					Author: card.Remarks,
					Cover:  card.PosterURL,
				})
			}
		}
		return items, p.homeLoading, p.homeErr
	}
	return nil, false, ""
}

// tvPlayable reports whether v opens a player: not a folder, an action card
// or a wall entry that only searches.
func tvPlayable(v tvbox.Vod) bool {
	return v.SiteKey != "" && !v.SearchOnly() && !v.Folder && v.Action == ""
}

// sidePicker fills the side's stage, w wide, with the picker: the search box,
// and below it the search's results or, before one, the main pane's video to
// take, what was watched in the side's mode and what its home offers.
func (a *app) sidePicker(c *ui.Context, playing bool, w float32) {
	m := a.split.side
	p := &a.split.picker
	if p.mode != m { // another mode beside: its search starts afresh
		p.gen++
		p.mode, p.tvTab, p.query, p.searched, p.results, p.searching, p.searchErr = m, splitTVVod, "", "", nil, false, ""
		p.liveList = ui.ListState{}
	}
	leftPad := float32(0)
	if m == modeTVBox {
		leftPad = contentLeft
		w = max(180, w-leftPad)
	}
	wide := w >= splitWideThreshold
	pad := onOff(wide, float32(24), 16)
	ui.Column(c.Key("split-picker")).Absolute().Top(0).Left(leftPad).Right(0).Bottom(0).Background(pal.bg).Children(func() {
		if m == modeTVBox && p.tvTab == splitTVLive {
			a.sidePickerTVLive(c, playing, w)
			return
		}
		if m == modeTVBox && p.tvTab == splitTVMine {
			a.sidePickerTVMine(c, playing, w)
			return
		}
		placeholder := "在 " + a.modeTitle(m) + " 里搜索"
		if m == modeTVBox {
			placeholder = "搜索影片或直播频道"
		}
		ui.Row(c.Key("split-picker-head")).Padding(onOff(wide, float32(14), 10), pad+barGutter, onOff(wide, float32(6), 6), pad).Gap(10).AlignItems(ui.Center).Children(func() {
			field := ui.Row(c.Key("split-picker-field")).Grow(1).Shrink(1).MinWidth(0).Height(onOff(wide, float32(36), 34)).Radius(onOff(wide, float32(12), 10)).PaddingStart(onOff(wide, float32(14), 12)).
				AlignItems(ui.Center).Background(pal.searchTint).Border(1, onOff(c.Focused(p.searchBox), pal.focusBorder, pal.searchBorder))
			if wide {
				field.MaxWidth(560).Shadow(0, 6, 18, -8, pal.searchShadow)
			}
			field.Children(func() {
				ui.Icon(c, iconSearch).Size(onOff(wide, float32(14), 13), onOff(wide, float32(14), 13)).TextColor(pal.faint)
				in := ui.TextInputBase(c.Key("split-picker-search"), &p.query).Bind(&p.searchBox).Grow(1).Shrink(1).MinWidth(0).Margin(0, 8).
					Placeholder(tl(placeholder)).FontSize(onOff(wide, float32(13.5), 13)).Label(tl("副栏搜索框"))
				if in.Submitted() {
					a.splitPickerSearch()
				}
				if p.query != "" && iconButton(c.Key("split-picker-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
					p.query = ""
				}
				ui.Box(c).Width(1).Height(16).Background(pal.hairline)
				if searchButton(c, "split-picker-go", 0).Clicked() {
					a.splitPickerSearch()
				}
			})
			if playing && ui.Button(c.Key("split-picker-back"), tl("返回播放")).Clicked() {
				p.open = false
			}
		})
		ui.Scroll(c.Key("split-picker-body")).Grow(1).Padding(0, 0, onOff(wide, float32(20), 12), 0).Children(func() {
			if p.searched != "" && strings.TrimSpace(p.query) != "" {
				a.sidePickerResults(c, w)
				return
			}
			a.sidePickerHome(c, m, w)
		})
	})
}

// sideTVDock renders the secondary pane's MyTV left icon menu (点播 / 直播 / 我的),
// styled after the main pane's dockFrame/dockRow. While playing video/live, it
// tucks off the secondary pane's left edge and reveals on left-edge hover (#331, #508).
func (a *app) sideTVDock(c *ui.Context, stageH float32, away bool) {
	items := []struct {
		key   string
		icon  *ui.SVG
		label string
		tab   splitTVTab
	}{
		{"vod", iconGrid, "点播", splitTVVod},
		{"live", iconLive, "直播", splitTVLive},
		{"mine", iconUser, "我的", splitTVMine},
	}
	look := dockLook{stacked: a.dockLabels}
	rows := len(items)
	rowH := onOff(look.stacked, dockStackedH, dockRowH)
	estH := float32(16) + float32(rows)*rowH
	if rows > 1 {
		estH += float32(rows-1) * 5
	}
	const minPad = float32(12)
	maxH := max(rowH+16, stageH-2*minPad)
	overflow := estH > maxH
	dockH := min(estH, maxH)
	top := max(minPad, (stageH-dockH)/2)

	var dock ui.Element
	if overflow {
		dock = ui.Scroll(c.Key("split-tv-dock")).Height(dockH).ScrollbarInsets(14, 2, 14, 0)
	} else {
		dock = ui.Column(c.Key("split-tv-dock"))
	}
	dock.Absolute().Left(dockLeft).Top(top).
		Padding(9, onOff(look.stacked, dockStackedPadX, 8)).Gap(5).Radius(22).Clip().AlignItems(ui.Stretch).
		Material(glassLook()).Shadow(0, 16, 38, -8, pal.dockShadow).ZIndex(35)

	openW := onOff(uiEnglish.Load(), dockExpandedW+36, dockExpandedW)
	if away {
		edge := ui.Box(c.Key("split-tv-dock-edge")).Absolute().Left(0).Top(0).Bottom(0).ZIndex(34)
		out := edge.Hovered() || dock.Hovered()
		edge.Width(onOff(out, dockLeft+openW, dockEdgeW))
		shown := dock.AnimateTo("away", onOff(out, float32(1), 0), ui.Snappy)
		dock.Translate(-(dockLeft+openW+40)*(1-shown), 0)
	}
	if look.stacked {
		dock.Width(dockCollapsedW)
	} else {
		progress := min(max(dock.AnimateTo("expand", onOff(dock.Hovered(), float32(1), 0), ui.Snappy), 0), 1)
		look.labelAlpha = min(max((progress-0.2)/0.8, 0), 1)
		dock.Width(dockCollapsedW + (openW-dockCollapsedW)*progress)
	}

	p := &a.split.picker
	dock.Children(func() {
		for _, it := range items {
			on := !away && p.tvTab == it.tab
			if dockRow(c, "split-tv-dock:"+it.key, it.icon, it.label, on, pal.accent, look, "") {
				a.splitSelectTVTab(it.tab)
			}
		}
	})
}

func (a *app) splitSelectTVTab(tab splitTVTab) {
	p := &a.split.picker
	same := p.tvTab == tab
	p.tvTab = tab
	p.open = true
	if tab == splitTVVod && same && p.searched != "" {
		p.searched = ""
		p.query = ""
	}
	if tab == splitTVLive {
		t := a.ensureTV()
		if a.tvEnsureSubLoaded() && t.loaded != nil && len(t.loaded.Lives) > 0 {
			if t.liveSrc < 0 || t.liveSrc >= len(t.loaded.Lives) {
				t.liveSrc = 0
			}
			if !t.liveLoaded && !t.liveLoading {
				a.tvLoadLive(t.liveSrc)
			}
		}
	}
}

func (a *app) splitPlayTVLive(ch tvbox.LiveChannel) {
	if !a.split.on || a.split.side != modeTVBox {
		return
	}
	a.split.picker.open = false
	a.tvOpenLive(ch)
}

func (a *app) sidePickerTVLive(c *ui.Context, playing bool, w float32) {
	t := a.ensureTV()
	wide := w >= splitWideThreshold
	pad := onOff(wide, float32(20), 14)

	ui.Row(c.Key("split-tv-live-head")).Padding(onOff(wide, float32(14), 10), pad+barGutter, 6, pad).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("直播")).FontSize(onOff(wide, float32(16), 14.5)).FontWeight(700).TextColor(pal.strong).Grow(1).SingleLine()
		if t.loaded != nil && t.liveLoaded && len(t.liveGroups) > 0 {
			filterW := onOff(wide, float32(190), min(160, max(110, w*0.38)))
			tvField(c, "split-tv-live-filter", &t.liveFilter, &a.split.picker.searchBox, "筛选频道").Width(filterW).Shrink(0)
		}
		if playing && ui.Button(c.Key("split-picker-back"), tl("返回播放")).Clicked() {
			a.split.picker.open = false
		}
	})

	if t.svc == nil {
		return
	}
	if t.loaded == nil {
		if !t.configLoading && t.configErr == "" {
			sub, ok := t.initialSub()
			if !ok {
				a.tvEmpty(c, "先在 MyTV 里添加订阅", "添加带 M3U / TXT 直播源的订阅后即可在这里直接看直播")
				return
			}
			a.tvActivateSub(sub)
		}
		if t.configErr != "" {
			ui.Column(c.Key("split-tv-cfg-err")).Padding(12, pad+barGutter, 12, pad).Children(func() {
				a.rrErrorBanner(c, "split-tv-cfg", t.configErr, a.tvRefreshConfig)
			})
			return
		}
		a.tvEmpty(c, "正在载入订阅…", "")
		return
	}
	if len(t.loaded.Lives) == 0 {
		a.tvEmpty(c, "这个订阅没有直播源", "在片源管理里添加一个 M3U / TXT 直播地址即可")
		return
	}
	if t.liveSrc < 0 || t.liveSrc >= len(t.loaded.Lives) {
		t.liveSrc = 0
	}
	if !t.liveLoaded && !t.liveLoading && t.liveErr == "" {
		a.tvLoadLive(t.liveSrc)
	}
	if len(t.loaded.Lives) > 1 {
		ui.ScrollHorizontal(c.Key("split-tv-live-srcs")).Height(34+barGutter).Padding(2, pad+barGutter, barGutter, pad).Gap(14).AlignItems(ui.Center).Children(func() {
			for i, src := range t.loaded.Lives {
				if a.rrUnderlineTab(c, fmt.Sprintf("split-tv-lsrc:%d", i), tvFirst(src.Name, fmt.Sprintf("直播源 %d", i+1)), i == t.liveSrc) && i != t.liveSrc {
					a.split.picker.liveList = ui.ListState{}
					a.tvLoadLive(i)
				}
			}
		})
	}
	switch {
	case t.liveErr != "":
		ui.Column(c.Key("split-tv-live-err")).Padding(12, pad+barGutter, 12, pad).Children(func() {
			a.rrErrorBanner(c, "split-tv-live", t.liveErr, func() { a.tvLoadLive(t.liveSrc) })
		})
		return
	case !t.liveLoaded:
		a.tvEmpty(c, "正在载入频道…", "")
		return
	case len(t.liveGroups) == 0:
		a.tvEmpty(c, "直播源里没有频道", "")
		return
	}

	ui.ScrollHorizontal(c.Key("split-tv-live-groups")).Height(30+barGutter).Padding(4, pad+barGutter, barGutter, pad).Gap(6).AlignItems(ui.Center).Children(func() {
		for i, g := range t.liveGroups {
			if a.rrPill(c, fmt.Sprintf("split-tv-lg:%d", i), fmt.Sprintf("%s %d", g.Name, len(g.Channels)), i == t.liveGroupIdx && t.liveFilter == "") {
				t.liveGroupIdx, t.liveFilter = i, ""
				a.split.picker.liveList = ui.ListState{}
			}
		}
	})

	chs := t.liveChannels()
	if len(chs) == 0 {
		a.tvEmpty(c, "没有匹配的频道", "")
		return
	}
	room := max(160, w-2*pad-barGutter)
	cols := max(1, min(4, int((room+10)/(190+10))))
	nRows := (len(chs) + cols - 1) / cols
	a.split.picker.liveList.KeepOffset = true
	ui.List(c.Key(fmt.Sprintf("split-tv-live-grid:%d:%d", t.liveSrc, t.liveGroupIdx)), &a.split.picker.liveList, nRows, func(row int) {
		ui.Row(c).Padding(0, pad+barGutter, 10, pad).Gap(10).AlignItems(ui.Stretch).Children(func() {
			for j := range cols {
				idx := row*cols + j
				if idx >= len(chs) {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					continue
				}
				ch := chs[idx]
				if a.sideTVLiveChannelCard(c, fmt.Sprintf("split-tv-ch:%d:%s", idx, ch.Name), t, ch, t.liveFilter != "") {
					a.splitPlayTVLive(ch)
				}
			}
		})
	}).Grow(1).Padding(6, 0, 14, 0)
}

func (a *app) sideTVLiveChannelCard(c *ui.Context, key string, t *tvApp, ch tvbox.LiveChannel, showGroup bool) bool {
	active := t != nil && t.player != nil && t.player.live && t.player.channel.Name == ch.Name
	b := ui.ButtonBase(c.Key(key)).Row().Height(52).PaddingX(12).Gap(10).Radius(11).
		Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).FocusRing(false).Label(tl(ch.Name))
	bg := onOff(active, pal.accent.Alpha(0.12), pal.raised)
	bd := onOff(active, pal.accent.Alpha(0.5), pal.cardBorder)
	if b.Hovered() {
		bg, bd = pal.pillHoverBg, pal.cardHoverBd
	}
	b.Background(bg).Border(1, bd)
	b.Children(func() {
		ui.Box(c).Size(30, 30).Radius(8).Clip().Background(pal.accent.Alpha(0.12)).Center().Shrink(0).Children(func() {
			if ch.Logo != "" && t != nil && t.img != nil {
				if bmp := t.img.getSized(ch.Logo, thumbEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain)
					return
				}
			}
			ui.Icon(c, iconLive).Size(14, 14).TextColor(pal.accent)
		})
		ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(ch.Name)).FontSize(13).FontWeight(600).TextColor(onOff(active || b.Hovered(), pal.accent, pal.text)).SingleLine()
			if showGroup && ch.Group != "" {
				ui.Text(c, tl(ch.Group)).FontSize(11).TextColor(pal.faint).SingleLine()
			}
		})
		if len(ch.URLs) > 1 {
			ui.Row(c).Height(18).PaddingX(6).Radius(9).AlignItems(ui.Center).Background(pal.pillBg).Shrink(0).Children(func() {
				ui.Text(c, tl(fmt.Sprintf("%d 线", len(ch.URLs)))).FontSize(10.5).FontWeight(600).TextColor(pal.muted).SingleLine()
			})
		}
	})
	return b.Clicked()
}

func (a *app) sidePickerTVLiveItems(c *ui.Context, items []hub.Item, w float32) {
	t := a.ensureTV()
	st := splitPickLayout(w, true)
	room := max(160, w-2*st.pad-barGutter)
	cols := max(1, min(4, int((room+10)/(190+10))))
	for start := 0; start < len(items); start += cols {
		ui.Row(c.Key(fmt.Sprintf("split-tv-found-live:%d", start))).Padding(0, st.pad+barGutter, 10, st.pad).Gap(10).AlignItems(ui.Stretch).Children(func() {
			for j := range cols {
				idx := start + j
				if idx >= len(items) {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
					continue
				}
				it := items[idx]
				ch, ok := t.lookupLiveChannel(it)
				if !ok {
					ch = tvbox.LiveChannel{Name: hubItemTitle(it), Group: strings.TrimPrefix(strings.TrimPrefix(it.Author, "直播 · "), "直播"), Logo: it.Cover}
				}
				if a.sideTVLiveChannelCard(c, "split-pick:found-live:"+it.Key(), t, ch, true) {
					a.splitPlay(it)
				}
			}
		})
	}
}

func (a *app) sidePickerTVMine(c *ui.Context, playing bool, w float32) {
	t := a.ensureTV()
	wide := w >= splitWideThreshold
	pad := onOff(wide, float32(20), 14)
	ui.Row(c.Key("split-tv-mine-head")).Padding(onOff(wide, float32(14), 10), pad+barGutter, 6, pad).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("我的")).FontSize(onOff(wide, float32(16), 14.5)).FontWeight(700).TextColor(pal.strong).Grow(1).SingleLine()
		if playing && ui.Button(c.Key("split-picker-back"), tl("返回播放")).Clicked() {
			a.split.picker.open = false
		}
	})
	var hist []tvbox.HistoryEntry
	var favs []tvbox.FavoriteEntry
	if t.store != nil {
		hist, favs = t.store.History(), t.store.Favorites()
	}
	if a.incognito {
		hist = nil // hidden with 观看记录, not deleted (#1151)
	}
	st := splitPickLayout(w, true)
	ui.Scroll(c.Key("split-tv-mine-body")).Grow(1).Padding(0, 0, onOff(wide, float32(20), 12), 0).Children(func() {
		sidePickerHead(c, st, "继续观看", onOff(len(hist) > 0, fmt.Sprint(len(hist)), ""))
		if len(hist) == 0 {
			ui.Text(c, tl(a.tvNoHistoryHint())).FontSize(12.5).TextColor(pal.faint).Padding(0, st.pad+barGutter, 8, st.pad)
		} else {
			items := make([]hub.Item, 0, len(hist))
			for _, h := range hist {
				if h.SiteKey == "" || h.VodID == "" {
					continue
				}
				items = append(items, hub.Item{
					Source:    hub.TVBox,
					ID:        tvHubEncodeID(h.SiteKey, h.VodID),
					Episode:   h.EpisodeIdx + 1,
					Title:     h.Title,
					Author:    tvJoin(h.SiteName, h.EpisodeName),
					Cover:     h.CoverURL,
					Duration:  h.Duration,
					Progress:  h.Position,
					WatchedAt: h.UpdatedAt,
				})
			}
			a.sidePickerGrid(c, "tv-hist", items, w)
		}
		sidePickerHead(c, st, "我的收藏", onOff(len(favs) > 0, fmt.Sprint(len(favs)), ""))
		if len(favs) == 0 {
			ui.Text(c, tl("在播放页点「收藏」，影片会留在这里")).FontSize(12.5).TextColor(pal.faint).Padding(0, st.pad+barGutter, 8, st.pad)
		} else {
			items := make([]hub.Item, 0, len(favs))
			for _, f := range favs {
				if f.SiteKey == "" || f.VodID == "" {
					continue
				}
				items = append(items, hub.Item{
					Source: hub.TVBox,
					ID:     tvHubEncodeID(f.SiteKey, f.VodID),
					Title:  f.Title,
					Author: tvJoin(f.SiteName, f.Remarks),
					Cover:  f.CoverURL,
				})
			}
			a.sidePickerGrid(c, "tv-fav", items, w)
		}
	})
}

func (a *app) sidePickerResults(c *ui.Context, w float32) {
	p := &a.split.picker
	st := splitPickLayout(w, a.hubPortrait(modeHubSource(a.split.side)))
	switch {
	case p.searching:
		sidePickerHead(c, st, "搜索「"+p.searched+"」", "搜索中…")
		return
	case p.searchErr != "":
		sidePickerHead(c, st, "搜索「"+p.searched+"」", "没搜到："+p.searchErr)
		return
	case len(p.results) == 0:
		sidePickerHead(c, st, "搜索「"+p.searched+"」", "没有结果")
		return
	}
	if a.split.side == modeTVBox {
		var liveItems, vodItems []hub.Item
		for _, it := range p.results {
			if it.Live {
				liveItems = append(liveItems, it)
			} else {
				vodItems = append(vodItems, it)
			}
		}
		if len(liveItems) > 0 {
			sidePickerHead(c, st, "直播频道", fmt.Sprint(len(liveItems)))
			a.sidePickerTVLiveItems(c, liveItems, w)
			if len(vodItems) > 0 {
				sidePickerHead(c, st, "点播结果", "")
				a.sidePickerGrid(c, "found", vodItems, w)
			}
			return
		}
	}
	sidePickerHead(c, st, "搜索「"+p.searched+"」", "")
	a.sidePickerGrid(c, "found", p.results, w)
}

func (a *app) sidePickerHome(c *ui.Context, m appMode, w float32) {
	st := splitPickLayout(w, a.hubPortrait(modeHubSource(m)))
	if _, mainPlaying := a.playback(a.mode); mainPlaying && sideable(a.mode) {
		mainTitle := a.modeTitle(a.mode)
		b := ui.ButtonBase(c.Key("split-pin-main")).Row().Margin(4, st.pad+barGutter, 4, st.pad).Padding(10, 14).Gap(10).Radius(10).AlignItems(ui.Center).
			FocusRing(false).Background(pal.raised).Border(1, pal.hairline).Label(tl("把主栏的 " + mainTitle + " 放到副栏"))
		if b.Hovered() {
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Image(c, a.modeLogo(a.mode)).Size(20, 20)
			ui.Text(c, tl("把主栏的 "+mainTitle+" 放到副栏")).FontSize(13).FontWeight(600).TextColor(pal.text).Grow(1).Shrink(1).MinWidth(0).SingleLine()
			if k := a.splitKeyName(); k != "" {
				ui.Text(c, tl("分屏快捷键："+k)).FontSize(11.5).TextColor(pal.faint).SingleLine()
			}
		})
		if b.Clicked() {
			a.splitPin()
			return
		}
	}
	if recent := a.splitRecent(modeHubSource(m)); len(recent) > 0 {
		sidePickerHead(c, st, "最近观看", "")
		a.sidePickerShelf(c, recent[:min(splitPickRecent, len(recent))], w)
	}
	feed, loading, errText := a.splitFeed(m)
	switch {
	case len(feed) > 0:
		sidePickerHead(c, st, "推荐", "")
	case loading:
		sidePickerHead(c, st, "推荐", "正在加载…")
	case errText != "":
		sidePickerHead(c, st, "推荐", "没加载出来："+errText)
	}
	feedLimit := onOff(st.wide, splitPickFeedWide, splitPickFeed)
	a.sidePickerGrid(c, "feed", feed[:min(feedLimit, len(feed))], w)
}

// sideModeSwitcher is the side bar's name at its top left, which opens the
// menu of what can play beside: one mode is beside, the main pane's goes
// there while it plays, and the rest take the side's place.
func (a *app) sideModeSwitcher(c *ui.Context) {
	side := a.split.side
	detached := a.split.detached
	b := ui.ButtonBase(c.Key("split-side-mode")).Row().
		Height(onOff(detached, float32(34), 30)).
		Padding(0, onOff(detached, float32(10), 7), 0, onOff(detached, float32(6), 5)).
		Gap(onOff(detached, float32(7), 6)).
		Radius(onOff(detached, float32(10), 8)).
		Margin(0, 4, 0, 0).
		AlignItems(ui.Center).FocusRing(false).Label(tl("副栏模式"))
	openNow := a.split.menu == sideMenuMode
	switch {
	case openNow:
		b.Background(pal.press)
	case b.Hovered():
		b.Background(pal.hover)
	}
	b.Children(func() {
		if side != modeNone {
			logoSize := onOff(detached, float32(22), 20)
			ui.Image(c, a.modeLogo(side)).Size(logoSize, logoSize)
		}
		ui.Text(c, tl(onOff(side == modeNone, "选择模式", a.modeTitle(side)))).FontSize(onOff(detached, float32(15.5), 13)).FontWeight(700).TextColor(pal.strong).SingleLine()
		chevSize := onOff(detached, float32(13), 12)
		ui.Icon(c, iconChevronDown).Size(chevSize, chevSize).TextColor(onOff(openNow || b.Hovered(), pal.text, pal.muted))
	})
	if b.Clicked() {
		a.toggleSideMenu(sideMenuMode)
	}
	open := a.split.menu == sideMenuMode
	sideGroups := a.visibleSideModeGroups()
	menuW := float32(296)
	for _, g := range sideGroups {
		if gw := float32(len(g.modes))*84 + 16; gw > menuW {
			menuW = min(440, gw)
		}
	}
	ui.PopoverBase(c.Key("split-side-mode-menu"), b, &open, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(6, 0, 0, 0).Padding(6).Gap(4).Width(menuW).Radius(12).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 14, 34, -6, pal.cardShadow).Role(ui.RoleMenu).FocusGroup(ui.Vertical).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.97, Y: -4}, Exit: &ui.Motion{Scale: 0.98}})
		panel.Children(func() {
			for _, g := range sideGroups {
				if len(g.modes) == 1 {
					a.sideModeItem(c, g.modes[0])
				} else {
					a.sideModeGroupRow(c, g)
				}
			}
		})
	})
	if !open && a.split.menu == sideMenuMode {
		a.split.menu = sideMenuNone
	}
}

func (a *app) visibleSideModeGroups() []modeGroup {
	filter := func(groups []modeGroup) []modeGroup {
		out := make([]modeGroup, 0, len(groups))
		for _, g := range groups {
			ms := make([]appMode, 0, len(g.modes))
			for _, m := range g.modes {
				if sideable(m) {
					ms = append(ms, m)
				}
			}
			if len(ms) > 0 {
				g.modes = ms
				out = append(out, g)
			}
		}
		return out
	}
	if out := filter(a.visibleModeGroups()); len(out) > 0 {
		return out
	}
	return filter((modeLayout{reg: a.pluginReg}).groups())
}

func (a *app) sideModeState(m appMode) (beside, inMain, idle bool, sub string) {
	beside, inMain = m == a.split.side, m == a.mode
	mainPlaying := inMain && (a.movable(m) || a.split.detached)
	book := m == modeFanqie
	sub = a.modeAboutOf(m).sub
	switch {
	case beside:
		sub = onOff(book, "在副栏阅读", "在副栏播放")
	case inMain && mainPlaying:
		sub = onOff(book, "主栏在读 · 点这里放到副栏", "主栏在播 · 点这里放到副栏")
	case inMain:
		sub = "主栏在用"
	}
	idle = inMain && !mainPlaying
	return beside, inMain, idle, sub
}

func (a *app) pickSideMode(m appMode, inMain bool) {
	a.split.menu = sideMenuNone
	if inMain {
		if a.split.detached {
			a.openSplitWindow(m)
		} else {
			a.splitPin()
		}
		return
	}
	a.splitSetSide(m)
}

// sideModeGroupColumns is how many modes a row of a group in the side's
// mode menu holds: 插件, which holds every plugin, takes more rows.
const sideModeGroupColumns = 3

// sideModeGroupRow renders a multi-mode sideable group (e.g. [B站 | YouTube],
// [人人 | MyTV]) as compact side-by-side segmented pill items,
// sideModeGroupColumns a row.
func (a *app) sideModeGroupRow(c *ui.Context, g modeGroup) {
	ui.Column(c.Key("split-side-group:"+g.id.String())).Padding(3).Gap(4).Radius(9).
		Background(pal.pillBg).Border(1, pal.hairline).Children(func() {
		for start := 0; start < len(g.modes); start += sideModeGroupColumns {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				a.sideModeGroupItems(c, g.modes[start:min(start+sideModeGroupColumns, len(g.modes))])
			})
		}
	})
}

func (a *app) sideModeGroupItems(c *ui.Context, modes []appMode) {
	for _, m := range modes {
		beside, inMain, idle, sub := a.sideModeState(m)
		title := a.modeTitle(m)
		b := ui.ButtonBase(c.Key("split-side:"+m.String())).Role(ui.RoleMenuItemRadio).Checked(beside).Disabled(idle).
			Row().Grow(1).Shrink(1).MinWidth(0).Height(36).Padding(0, 8).Gap(6).Radius(7).
			AlignItems(ui.Center).Justify(ui.Center).FocusRing(false).
			Label(tl("副栏看 " + title)).Tooltip(tl(title + " · " + sub))
		switch {
		case !idle && (b.Hovered() || b.FocusVisible()):
			b.Background(pal.popoverHover)
		case beside:
			b.Background(pal.raised).Border(1, pal.hairline)
		}
		b.Children(func() {
			ui.Image(c, a.modeLogo(m)).Size(20, 20).Opacity(onOff(idle, float32(0.45), 1))
			ui.Text(c, tl(a.modeAboutOf(m).short)).FontSize(12.5).FontWeight(onOff(beside, 700, 600)).
				TextColor(onOff(idle, pal.faint, onOff(beside, pal.strong, pal.text))).SingleLine()
			if beside {
				ui.Icon(c, iconCheck).Size(12, 12).TextColor(pal.accent)
			}
		})
		if b.Clicked() && !idle && !beside {
			a.pickSideMode(m, inMain)
		}
	}
}

// sideModeItem is m in the side's mode menu, ticked while it is beside.
// The main pane's mode goes beside while it plays (固定到分屏), and says
// it is the main pane's while it plays nothing.
func (a *app) sideModeItem(c *ui.Context, m appMode) {
	beside, inMain, idle, sub := a.sideModeState(m)
	title := a.modeTitle(m)
	b := ui.ButtonBase(c.Key("split-side:"+m.String())).Role(ui.RoleMenuItemRadio).Checked(beside).Disabled(idle).
		Row().Padding(7, 9).Gap(10).Radius(9).AlignItems(ui.Center).FocusRing(false).Label(tl("副栏看 " + title))
	if !idle && (b.Hovered() || b.FocusVisible()) {
		b.Background(pal.popoverHover)
	}
	b.Children(func() {
		ui.Image(c, a.modeLogo(m)).Size(26, 26).Opacity(onOff(idle, float32(0.45), 1))
		ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(title)).FontSize(13).FontWeight(onOff(beside, 700, 600)).
				TextColor(onOff(idle, pal.faint, onOff(beside, pal.strong, pal.text))).SingleLine()
			ui.Text(c, tl(sub)).FontSize(11.5).TextColor(onOff(idle, pal.faint, pal.muted)).SingleLine()
		})
		ui.Box(c).Size(14, 14).Center().Children(func() {
			if beside {
				ui.Icon(c, iconCheck).Size(14, 14).TextColor(pal.accent)
			}
		})
	})
	if !b.Clicked() || idle || beside {
		return
	}
	a.pickSideMode(m, inMain)
}

func sidePickerHead(c *ui.Context, st splitPickStyle, title, note string) {
	ui.Row(c.Key("split-picker-sec:"+title)).Padding(onOff(st.wide, float32(18), 12), st.pad+barGutter, onOff(st.wide, float32(10), 6), st.pad).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(title)).FontSize(st.headSize).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
		if note != "" {
			ui.Text(c, tl(note)).FontSize(12.5).TextColor(pal.faint).SingleLine().Shrink(1).MinWidth(0)
		}
	})
}

func splitTileSub(it hub.Item, portrait bool) string {
	title := hubItemTitle(it)
	var sub []string
	author, episode := hubItemEpisode(it)
	if author != "" && author != strings.TrimSpace(title) {
		sub = append(sub, author)
	}
	if !portrait { // a poster has these on it
		if episode != "" {
			sub = append(sub, episode)
		} else if it.Episode > 0 && it.ContentKind != "movie" {
			sub = append(sub, fmt.Sprintf("第 %d 集", it.Episode))
		}
		sub = append(sub, hubProgressText(it))
	}
	return strings.Join(rrNonEmpty(sub...), " · ")
}

// sidePickerShelf is 继续看: what was watched, in one row that scrolls
// sideways using the same tile width, padding, and gap as the grid below so
// cards align cleanly across sections.
func (a *app) sidePickerShelf(c *ui.Context, items []hub.Item, w float32) {
	items = splitPickable(items)
	if len(items) == 0 {
		return
	}
	portrait := a.hubPortrait(items[0].Source)
	st := splitPickLayout(w, portrait)
	tall := onOff(portrait, splitPosterTall, splitWideTall)
	hasSub := false
	for _, it := range items {
		if splitTileSub(it, portrait) != "" {
			hasSub = true
			break
		}
	}
	textH := st.tileGap + st.titleSize*2.7 + 6
	if hasSub {
		textH += st.tileGap + st.subSize*1.45
	}
	ui.ScrollHorizontal(c.Key("split-pick-shelf")).Height(st.tileW*tall+textH+barGutter).
		Padding(0, st.pad+barGutter, barGutter, st.pad).Gap(st.gap).AlignItems(ui.Start).Children(func() {
		for _, it := range items {
			a.sidePickerTile(c, "recent", it, st, portrait)
		}
	})
}

// sidePickerGrid lays picks in rows as wide as the side, w: posters or 16:9
// covers, or a list row each where two covers do not fit.
func (a *app) sidePickerGrid(c *ui.Context, section string, items []hub.Item, w float32) {
	items = splitPickable(items)
	if len(items) == 0 {
		return
	}
	portrait := a.hubPortrait(items[0].Source)
	st := splitPickLayout(w, portrait)
	if st.cols < 2 {
		for _, it := range items {
			a.sidePickerCard(c, section, it)
		}
		return
	}
	for i := 0; i < len(items); i += st.cols {
		ui.Row(c.Key(fmt.Sprintf("split-pick-row:%s:%d", section, i))).Padding(0, st.pad+barGutter, st.rowGap, st.pad).Gap(st.gap).AlignItems(ui.Start).Children(func() {
			for _, it := range items[i:min(i+st.cols, len(items))] {
				a.sidePickerTile(c, section, it, st, portrait)
			}
		})
	}
}

// splitPickable is items without those that cannot be opened.
func splitPickable(items []hub.Item) []hub.Item {
	out := make([]hub.Item, 0, len(items))
	for _, it := range items {
		if it.ID != "" {
			out = append(out, it)
		}
	}
	return out
}

// sidePickerTile is one pick laid out to match the main screen's card scale:
// cover with subtle border, corner badge, progress bar, title, and subtitle.
// A click plays it in the side pane.
func (a *app) sidePickerTile(c *ui.Context, section string, it hub.Item, st splitPickStyle, portrait bool) {
	title := hubItemTitle(it)
	w := st.tileW
	h := w * onOff(portrait, splitPosterTall, splitWideTall)
	b := ui.ButtonBase(c.Key("split-pick:" + section + ":" + it.Key())).Column().Width(w).Shrink(0).Gap(st.tileGap).AlignItems(ui.Stretch).FocusRing(false).Label(tl(title))
	hot := b.Hovered() || b.FocusVisible()
	b.Children(func() {
		ui.Box(c.Key("thumb")).Width(w).Height(h).Radius(st.radius).Clip().Background(pal.well).
			Border(1, onOff(hot, pal.cardHoverBd, pal.cardBorder)).Children(func() {
			if bmp := a.hubCover(it.Source, it.Cover, coverEdge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
			}
			if hot {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(255, 255, 255, 0.06))
			}
			badge := ""
			switch {
			case portrait && it.Episode > 0 && it.ContentKind != "movie":
				_, episode := hubItemEpisode(it)
				badge = pluginFirstNonEmpty(episode, fmt.Sprintf("第 %d 集", it.Episode))
			case !portrait && it.Progress <= 0 && it.Duration > 0:
				badge = clock(it.Duration)
			}
			if badge != "" {
				pill := ui.Row(c).Absolute().Padding(2, 6).Radius(5).Background(ui.RGBA(0, 0, 0, 0.64))
				if portrait {
					pill.Top(6).Left(6)
				} else {
					pill.Bottom(6).Right(6)
				}
				pill.Children(func() { ui.Text(c, tl(badge)).FontSize(st.badgeSize).FontWeight(600).TextColor(white).SingleLine() })
			}
			if it.Progress > 0 && it.Duration > 0 {
				frac := min(1, float32(it.Progress)/float32(it.Duration))
				ui.Box(c).Absolute().Left(0).Bottom(0).Height(3).Width(w * frac).Background(a.hubSourceColor(it.Source))
			}
		})
		ui.Text(c, tl(title)).FontSize(st.titleSize).FontWeight(600).TextColor(onOff(hot, pal.strong, pal.text)).TextAlign(ui.Start).MaxLines(2)
		if s := splitTileSub(it, portrait); s != "" {
			ui.Text(c, tl(s)).FontSize(st.subSize).TextColor(pal.muted).TextAlign(ui.Start).SingleLine()
		}
	})
	if b.Clicked() {
		a.splitPlay(it)
	}
}

// sidePickerCard is one pick as a list row, where the side is too narrow
// for two covers: its cover, title, and who made it or how far it was
// watched. A click plays it in the side pane.
func (a *app) sidePickerCard(c *ui.Context, section string, it hub.Item) {
	const thumbW, thumbH = float32(104), float32(104 * 9 / 16)
	title := hubItemTitle(it)
	b := ui.ButtonBase(c.Key("split-pick:"+section+":"+it.Key())).Row().Margin(0, 6).Padding(6, 8).Gap(10).Radius(10).
		AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(title))
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Box(c.Key("thumb")).Width(thumbW).Height(thumbH).Shrink(0).Radius(7).Clip().Background(pal.well).Children(func() {
			if bmp := a.hubCover(it.Source, it.Cover, coverEdge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(onOff(a.hubPortrait(it.Source), ui.Contain, ui.Cover)).Transition(coverFadeFor(bmp))
			}
			if it.Progress > 0 && it.Duration > 0 {
				frac := min(1, float32(it.Progress)/float32(it.Duration))
				ui.Box(c).Absolute().Left(0).Bottom(0).Height(3).Width(thumbW * frac).Background(a.hubSourceColor(it.Source))
			}
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, tl(title)).FontSize(13).FontWeight(600).TextColor(pal.text).MaxLines(2)
			meta := hubProgressText(it)
			if meta == "" && it.Duration > 0 {
				meta = clock(it.Duration)
			}
			if sub := strings.Join(rrNonEmpty(hubItemSub(it), meta), " · "); sub != "" {
				ui.Text(c, tl(sub)).FontSize(11.5).TextColor(pal.muted).SingleLine()
			}
		})
	})
	if b.Clicked() {
		a.splitPlay(it)
	}
}
