package app

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type radioCoverPalette struct {
	from   ui.Color
	to     ui.Color
	accent ui.Color
}

var radioCoverPalettes = []radioCoverPalette{
	{from: ui.Hex("#0C3B4E"), to: ui.Hex("#0F766E"), accent: ui.Hex("#5EEAD4")},
	{from: ui.Hex("#451A03"), to: ui.Hex("#B45309"), accent: ui.Hex("#FCD34D")},
	{from: ui.Hex("#1E1B4B"), to: ui.Hex("#4338CA"), accent: ui.Hex("#A5B4FC")},
	{from: ui.Hex("#4C0519"), to: ui.Hex("#BE123C"), accent: ui.Hex("#FDA4AF")},
	{from: ui.Hex("#064E3B"), to: ui.Hex("#047857"), accent: ui.Hex("#6EE7B7")},
	{from: ui.Hex("#3B0764"), to: ui.Hex("#7E22CE"), accent: ui.Hex("#D8B4FE")},
	{from: ui.Hex("#0F172A"), to: ui.Hex("#0369A1"), accent: ui.Hex("#7DD3FC")},
	{from: ui.Hex("#431407"), to: ui.Hex("#C2410C"), accent: ui.Hex("#FDBA74")},
}

// isRadioPlugin: the 阅读听书 group's listening plugins; its reading ones
// (reader/comic capability, like MyWXRead/MyComic) show books/comics, not stations.
func isRadioPlugin(p *pluginApp) bool {
	return p != nil && (p.manifest.EffectiveGroup() == plugin.GroupReadListen && !p.hasCap(plugin.CapReader) && !p.hasCap(plugin.CapComic) || p.id == "radio")
}

func isRadioCard(p *pluginApp, card plugin.CatalogCard) bool {
	return strings.EqualFold(strings.TrimSpace(card.ContentKind), "radio") || isRadioPlugin(p)
}

func radioCoverPaletteFor(id, title string) radioCoverPalette {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(title))
	return radioCoverPalettes[int(h.Sum32())%len(radioCoverPalettes)]
}

func radioCoverMonogram(title string) string {
	s := strings.TrimSpace(title)
	if s == "" {
		return "FM"
	}
	upper := strings.ToUpper(s)
	// Match well-known broadcast call-signs first (e.g. CNR-1, CCTV, NHK, BBC, RTHK, CRI, VOA, NPR).
	if strings.HasPrefix(upper, "CNR") {
		rest := strings.TrimLeft(upper[3:], "-_ ")
		digits := ""
		for _, r := range rest {
			if r >= '0' && r <= '9' && len(digits) < 2 {
				digits += string(r)
			} else {
				break
			}
		}
		if digits != "" {
			return "CNR-" + digits
		}
		return "CNR"
	}
	for _, sign := range []string{"CCTV", "RTHK", "NHK", "BBC", "CRI", "VOA", "NPR"} {
		if strings.HasPrefix(upper, sign) {
			return sign
		}
	}

	// Leading ASCII alphanumeric token (e.g. WKDM, KEXP, 891, AsiaFM -> ASIA).
	runes := []rune(s)
	if len(runes) > 0 && runes[0] < 128 && (unicode.IsLetter(runes[0]) || unicode.IsDigit(runes[0])) {
		var tok []rune
		for _, r := range runes {
			if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
				tok = append(tok, unicode.ToUpper(r))
				if len(tok) == 4 {
					break
				}
			} else {
				break
			}
		}
		if len(tok) >= 2 {
			return string(tok)
		}
	}

	// Prefer the first 2 Han characters for CJK station names (e.g. "怀集", "第一", "清晨").
	var han []rune
	for _, r := range runes {
		if unicode.Is(unicode.Han, r) {
			han = append(han, r)
			if len(han) == 2 {
				return string(han)
			}
		}
	}
	if len(han) > 0 {
		return string(han)
	}

	var fallback []rune
	for _, r := range runes {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			fallback = append(fallback, unicode.ToUpper(r))
			if len(fallback) == 3 {
				break
			}
		}
	}
	if len(fallback) > 0 {
		return string(fallback)
	}
	return "FM"
}

func renderRadioProceduralCover(c *ui.Context, key string, card plugin.CatalogCard, size float32, compact bool) {
	title := pluginFirstNonEmpty(card.Title, card.ID)
	cp := radioCoverPaletteFor(card.ID, title)
	mono := radioCoverMonogram(title)
	ringOuter := max(48, size*0.82)
	ringInner := max(32, size*0.58)
	fontSize := min(float32(30), max(float32(18), size*0.18))
	if len([]rune(mono)) >= 4 {
		fontSize = min(float32(23), max(float32(14), size*0.145))
	}
	if compact {
		fontSize = min(float32(22), max(float32(14), size*0.24))
		if len([]rune(mono)) >= 4 {
			fontSize = min(float32(16), max(float32(11), size*0.18))
		}
	}

	ui.Box(c.Key(key+":radio-art")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().
		Gradient(cp.from, cp.to, 135).PassThrough().Children(func() {
		ui.Box(c).Absolute().Size(ringOuter, ringOuter).Radius(ringOuter/2).
			Border(1, ui.RGBA(255, 255, 255, 0.11)).PassThrough()
		ui.Box(c).Absolute().Size(ringInner, ringInner).Radius(ringInner/2).
			Border(1, cp.accent.Alpha(0.24)).PassThrough()
		ui.Column(c).Center().Gap(onOff(compact, float32(2), 4)).PaddingX(8).PassThrough().Children(func() {
			rawText(c, mono).FontSize(fontSize).FontWeight(800).TextColor(white).SingleLine().PassThrough()
			if !compact {
				sub := strings.TrimSpace(card.Area)
				if sub != "" && len([]rune(sub)) <= 8 {
					rawText(c, sub).FontSize(10.5).FontWeight(600).TextColor(cp.accent.Alpha(0.92)).SingleLine().PassThrough()
				} else {
					ui.Text(c, tl("FM · LIVE")).FontSize(10.5).FontWeight(600).TextColor(cp.accent.Alpha(0.92)).SingleLine().PassThrough()
				}
			}
		})
	})
}

const (
	pluginPosterMinW = 164
	pluginPosterGap  = 18
)

func pluginPageInset(winW float32) float32 {
	return biliPageInset(winW)
}

func (a *app) pluginPosterLayout(c *ui.Context) (inset float32, cols int, cardW float32) {
	w, _ := a.roomSize(c)
	avail := w - a.pageLeft()
	inset = pageMargin(avail)
	inner := max(360, avail-inset*2-barGutter)
	cols = max(3, min(7, int((inner+pluginPosterGap)/(pluginPosterMinW+pluginPosterGap))))
	cardW = max(120, (inner-pluginPosterGap*float32(cols-1))/float32(cols))
	return inset, cols, cardW
}

func (a *app) pluginView(c *ui.Context) {
	p := a.ensureActivePlugin()
	if p == nil {
		return
	}
	a.pluginEnsureLoadedFor(p)
	a.ensurePluginUIPrefsLoaded(p)
	if p.hasCap(plugin.CapComicSources) {
		a.pluginComicDrainNotices(p)
	}

	_, winH := a.roomSize(c)
	prefix := "pl-" + p.id
	root := ui.Box(c.Key(prefix + "-root")).Fill()
	if pl := p.player; pl != nil && a.pluginPlayingFor(p) {
		card := pl.detail.Card
		a.coverMenu(root, p.img, pluginFirstNonEmpty(card.PosterURL, pl.card.PosterURL), p.id, pluginFirstNonEmpty(card.Title, pl.card.Title), pl.card.ID)
	}
	root.Children(func() {
		a.mainVideo.background(c, pal.bg)
		if a.theater && a.pluginPlaying() {
			ui.Row(c.Key(prefix + "-theater-row")).Fill().AlignItems(ui.Stretch).Children(func() {
				a.pluginPlayerView(c, p, p.top())
			})
			a.pluginDock(c, p, winH) // at the left edge (#890)
			return
		}
		if top := p.top(); top != nil && top.kind == pluginPageReader {
			a.pluginReaderView(c, p, top) // full-canvas, as in MyFanqie
			return
		}
		if top := p.top(); top != nil && top.kind == pluginPageComicReader {
			a.pluginComicReaderView(c, p, top) // full-canvas comic reader
			return
		}
		a.pluginDock(c, p, winH)
		a.topRight(c)
		ui.Column(c.Key(prefix + "-shell")).Fill().Children(func() {
			a.pluginTopBar(c, p)
			ui.Column(c.Key(prefix + "-main-body")).Grow(1).MinHeight(0).PaddingStart(a.pageLeft()).Children(func() {
				if top := p.top(); top != nil {
					switch top.kind {
					case pluginPageSearch:
						if pluginIsFeed(p) {
							a.pluginFeedSearchView(c, p, top)
						} else {
							a.pluginSearchView(c, p, top)
						}
					case pluginPageFeedQuestion:
						a.pluginFeedQuestionView(c, p, top)
					case pluginPagePlayer:
						a.pluginPlayerView(c, p, top)
					case pluginPageGallery:
						a.pluginGalleryView(c, p, top)
					case pluginPageComicDetail:
						a.pluginComicDetailView(c, p, top)
					}
					return
				}
				switch p.root {
				case pluginRootWaterfall:
					a.pluginWaterfallView(c, p)
				case pluginRootFeed:
					a.pluginFeedView(c, p)
				case pluginRootTimeline:
					a.pluginTimelineView(c, p)
				case pluginRootCatalog:
					a.pluginCatalogView(c, p)
				case pluginRootShortDrama:
					a.pluginShortDramaView(c, p)
				case pluginRootCalendar:
					a.pluginCalendarView(c, p)
				case pluginRootAISearch:
					a.pluginAISearchView(c, p)
				default:
					a.pluginHomeView(c, p)
				}
			})
		})
		a.renderDockBackToTop(c)
	})
}

func (a *app) pluginDock(c *ui.Context, p *pluginApp, winH float32) {
	type pluginDockItem struct {
		key   string
		icon  *ui.SVG
		label string
		root  pluginRootKind
	}
	var items []pluginDockItem
	for _, root := range p.availableRoots() {
		switch root {
		case pluginRootHome:
			items = append(items, pluginDockItem{key: "home", icon: iconCompass, label: "推荐", root: pluginRootHome})
		case pluginRootCatalog:
			catLbl := onOff(p.hasCap(plugin.CapReader) || p.hasCap(plugin.CapComic), "分类", onOff(isRadioPlugin(p), "电台库", "影视库"))
			items = append(items, pluginDockItem{key: "catalog", icon: iconGrid, label: catLbl, root: pluginRootCatalog})
		case pluginRootShortDrama:
			items = append(items, pluginDockItem{key: "short", icon: iconDrama, label: "短剧", root: pluginRootShortDrama})
		case pluginRootCalendar:
			items = append(items, pluginDockItem{key: "calendar", icon: iconLater, label: "追剧周表", root: pluginRootCalendar})
		case pluginRootAISearch:
			items = append(items, pluginDockItem{key: "ai", icon: iconSpark, label: "AI 找片", root: pluginRootAISearch})
		}
	}

	prefix := "pl-" + p.id + "-dock"
	if pluginIsFeed(p) {
		chans := p.feedChannels()
		cur, _ := p.feedChannel()
		dock, look := a.dockFrame(c, prefix, winH, len(chans)+2, 1)
		dock.Children(func() {
			if dockRow(c, prefix+":hist", iconHistory, "历史", a.hubUI.open && a.hubUI.mode != hubPanelBookmarks, pal.accent, look, "") {
				a.openHubHistory()
			}
			if dockRow(c, prefix+":local-fav", iconStar, "本地收藏", a.hubUI.open && a.hubUI.mode == hubPanelBookmarks, pal.accent, look, "") {
				a.openHubBookmarks()
			}
			ui.Box(c.Key(prefix+"-div-hist")).Height(1).Margin(2, 10).Background(pal.hairline)
			for _, ch := range chans {
				on := len(p.stack) == 0 && ch.ID == cur.ID
				if dockRow(c, prefix+":ch:"+ch.ID, pluginFeedDockIcon(ch.ID), pluginFirstNonEmpty(ch.Title, ch.ID), on, pal.accent, look, "") {
					a.pluginFeedSelect(p, ch.ID)
				}
			}
		})
		return
	}
	if pluginIsSocialFeed(p) {
		chans := p.waterfallChannels()
		cur, _ := p.waterfallChannel()
		dock, look := a.dockFrame(c, prefix, winH, len(chans)+2, 1)
		dock.Children(func() {
			if dockRow(c, prefix+":hist", iconHistory, "历史", a.hubUI.open && a.hubUI.mode != hubPanelBookmarks, pal.accent, look, "") {
				a.openHubHistory()
			}
			if dockRow(c, prefix+":local-fav", iconStar, "本地收藏", a.hubUI.open && a.hubUI.mode == hubPanelBookmarks, pal.accent, look, "") {
				a.openHubBookmarks()
			}
			ui.Box(c.Key(prefix+"-div-hist")).Height(1).Margin(2, 10).Background(pal.hairline)
			for _, ch := range chans {
				on := len(p.stack) == 0 && ch.ID == cur.ID
				icon := pluginWaterfallChannelIcon(p, ch.ID)
				if pluginIsTimeline(p) {
					icon = pluginTimelineDockIcon(ch.ID)
				}
				if dockRow(c, prefix+":ch:"+ch.ID, icon, pluginFirstNonEmpty(ch.Title, ch.ID), on, pal.accent, look, "") {
					a.pluginWaterfallSelect(p, ch.ID)
				}
			}
		})
		return
	}
	dock, look := a.dockFrame(c, prefix, winH, len(items)+2, 1)
	dock.Children(func() {
		if dockRow(c, prefix+":hist", iconHistory, "历史", a.hubUI.open && a.hubUI.mode != hubPanelBookmarks, pal.accent, look, "") {
			a.openHubHistory()
		}
		if dockRow(c, prefix+":local-fav", iconStar, "本地收藏", a.hubUI.open && a.hubUI.mode == hubPanelBookmarks, pal.accent, look, "") {
			a.openHubBookmarks()
		}
		ui.Box(c.Key(prefix+"-div-hist")).Height(1).Margin(2, 10).Background(pal.hairline)
		for _, it := range items {
			on := len(p.stack) == 0 && p.root == it.root
			if dockRow(c, prefix+":"+it.key, it.icon, it.label, on, pal.accent, look, "") {
				a.pluginSelectRootFor(p, it.root)
			}
		}
	})
}

func (a *app) pluginTopBar(c *ui.Context, p *pluginApp) {
	if pluginIsFeed(p) {
		a.pluginFeedTopBar(c, p)
		return
	}
	prefix := "pl-" + p.id
	ui.Row(c.Key(prefix+"-topbar")).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, prefix+"-top-left", func() {
			if top := p.top(); top != nil && !pluginIsTimeline(p) {
				if iconButton(c.Key(prefix+"-back"), iconBack, 18, pal.muted, "返回").Clicked() {
					a.pluginPopFor(p)
				}
				if top.kind != pluginPagePlayer && top.title != "" {
					rawText(c, top.title).FontSize(15).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(220)
				}
			} else {
				a.brandSwitcher(c)
			}
		})

		if !p.hasCap(plugin.CapSearch) && !p.hasCap(plugin.CapAISearch) {
			return
		}
		if pluginReaderHome(p) {
			return // the home's centered search field takes its place
		}
		if pluginIsTimeline(p) {
			winW, _ := a.roomSize(c)
			onSearch := p.top() != nil && p.top().kind == pluginPageSearch && p.top().user == nil
			if onSearch || winW-a.pageLeft() >= timelineWideMin {
				return // right sidebar or search header hosts the x.com search pill
			}
		}

		left, fieldW := a.searchField(c)
		focused := c.Focused(p.searchBox)
		field := ui.Row(c.Key(prefix+"-search-field")).Absolute().Top(10).Left(left).Width(fieldW).Height(36).
			Radius(10).Padding(0, 4, 0, 14).Gap(6).AlignItems(ui.Center).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).
			Shadow(0, 6, 18, -8, pal.searchShadow)
		if pluginIsWaterfall(p) { // the site's long pill, over the notes
			left, fieldW = a.pluginWaterfallSearchField(c, p)
			field.Top((topBarHeight-44)/2).Left(left).Width(fieldW).Height(44).Radius(22).Padding(0, 6, 0, 20)
		} else if pluginIsTimeline(p) {
			field.Height(36).Radius(18).Padding(0, 6, 0, 14)
		}
		p.searchFieldEl = field
		field.Children(func() {
			searchLbl := "搜索 " + p.displayLabel()
			if p.id == "dongpian" {
				searchLbl = "搜索懂片帝"
			}
			in := ui.TextInputBase(c.Key(prefix+"-search"), &p.searchQuery).Bind(&p.searchBox).Grow(1).MinWidth(0).
				Placeholder(tl(p.searchPlaceholder())).FontSize(13.5).Label(tl(searchLbl))
			if in.Submitted() {
				if p.hasCap(plugin.CapSearch) {
					a.pluginSearchFor(p, p.searchQuery)
				} else if p.hasCap(plugin.CapAISearch) {
					a.pluginRunAISearchFor(p, p.searchQuery)
				}
			} else if in.Changed() {
				a.pluginSuggestFor(p)
			}
			if p.searchQuery != "" {
				if iconButton(c.Key(prefix+"-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
					p.searchQuery = ""
					p.suggests, p.sugFor = nil, ""
					p.sugSeq++
					if p.sugTimer != nil {
						p.sugTimer.Stop()
						p.sugTimer = nil
					}
				}
			}
			if p.hasCap(plugin.CapSearch) {
				ui.Box(c).Width(1).Height(16).Background(pal.hairline)
				goBtn := ui.ButtonBase(c.Key(prefix + "-go")).Height(28).PaddingX(10).Gap(4).Radius(7).
					AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮"))
				if goBtn.Hovered() {
					goBtn.Background(pal.hover)
				}
				goBtn.Children(func() {
					ui.Icon(c, iconSearch).Size(13.5, 13.5).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text))
					if fieldW >= searchIconW+40 {
						ui.Text(c, tl("搜索")).FontSize(12.5).FontWeight(600).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text)).SingleLine()
					}
				})
				if goBtn.Clicked() {
					a.pluginSearchFor(p, p.searchQuery)
				}
			}

			if p.hasCap(plugin.CapAISearch) {
				aiBtn := ui.ButtonBase(c.Key(prefix + "-ai-go")).Height(28).PaddingX(9).Gap(4).Radius(7).
					AlignItems(ui.Center).FocusRing(false).Label(tl("AI 智能找片"))
				aiBtn.Background(onOff(aiBtn.Hovered(), pal.accent.Alpha(0.24), pal.accent.Alpha(0.14)))
				aiBtn.Children(func() {
					ui.Icon(c, iconSpark).Size(13, 13).TextColor(pal.accent)
					if fieldW >= searchIconW {
						ui.Text(c, tl("AI 智能找片")).FontSize(12).FontWeight(600).TextColor(pal.accent).SingleLine()
					}
				})
				if aiBtn.Clicked() {
					a.pluginRunAISearchFor(p, p.searchQuery)
				}
			}
		})
	})
}

func (a *app) pluginTopRight(c *ui.Context, nameW float32) {
	p := a.activePlugin()
	if p == nil {
		return
	}
	a.pluginSettingsTopRight(c, p)
	if p.hasCap(plugin.CapComicSources) {
		a.pluginComicTopRight(c, p)
	}
	if pluginIsFeed(p) {
		a.pluginFeedTopRight(c, p)
	}
	if p.webSession == nil && !p.hasCap(plugin.CapCookieAuth) {
		return
	}
	on := p.authOpen || p.webLogin != nil
	signedIn := p.authInfo.SignedIn
	btn := ui.ButtonBase(c.Key("pl-" + p.id + "-auth-btn")).Height(32).PaddingX(12).Gap(6).Radius(16).
		AlignItems(ui.Center).FocusRing(false).Label(tl(p.displayLabel() + "会话")).Disabled(p.webSession != nil && (p.authLoading || p.logoutBusy))
	btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
		Border(1, onOff(on || signedIn, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
		if signedIn && strings.TrimSpace(p.authInfo.Avatar) != "" {
			a.pluginAvatar(c, p, p.authInfo.Avatar, pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID, "我"), 20)
		} else {
			ui.Icon(c, iconUser).Size(14, 14).TextColor(onOff(signedIn, pal.accent, pal.text))
		}
		if p.webSession != nil && p.authLoading {
			ui.Text(c, tl("正在验证登录…")).FontSize(12.5).TextColor(pal.text).SingleLine()
		} else if p.webSession != nil && !p.logoutBusy && webLogoutPending(p.webSession) {
			ui.Text(c, tl("重试退出")).FontSize(12.5).TextColor(pal.accent).SingleLine()
		} else if signedIn && strings.TrimSpace(p.authInfo.Nickname) != "" {
			rawText(c, p.authInfo.Nickname).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine().MaxWidth(nameW)
		} else if p.webSession != nil {
			ui.Text(c, tl(onOff(signedIn, "已登录", "扫码登录"))).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
		} else if signedIn {
			ui.Text(c, tl(onOff(pluginQRCapable(p) || pluginWebSignCapable(p) || pluginSupportsCookieWebLogin(p.manifest), "已登录", "已导入会话"))).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
		} else {
			// Quota is a session-bound plugin's (懂片帝), not a sign-in's.
			ui.Text(c, tl(onOff(p.authInfo.QuotaMax > 0, "会话 / 额度", "登录"))).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
		}
	})
	if btn.Clicked() {
		if p.webSession != nil {
			a.pluginShowLogin(p)
			return
		}
		if p.authOpen {
			p.authOpen = false
			p.closeCookieWebLogin()
			p.cookieWeb.relogin = false
			p.cookieWeb.initialized = false
			a.pluginStopQR(p)
			a.pluginStopWebSign(p)
			return
		}
		if pluginQRCapable(p) || pluginWebSignCapable(p) || pluginSupportsCookieWebLogin(p.manifest) {
			a.pluginOpenAuth(p)
			return
		}
		p.authOpen = true
		p.authErr = ""
		a.pluginRefreshAuthFor(p)
	}
}

func (a *app) pluginDialogs(c *ui.Context) {
	p := a.activePlugin()
	if p != nil && p.settings.open {
		a.pluginSettingsDialog(c, p)
		return
	}
	if p != nil && p.hasCap(plugin.CapComicSources) && a.pluginComicDialogs(c, p) {
		return
	}
	if p != nil && p.webLogin != nil {
		a.pluginWebDialog(c, p)
		return
	}
	if p != nil && !p.authOpen {
		if p.qr.cancel != nil || p.qr.webCancel != nil || p.qr.webView != nil {
			a.pluginStopQR(p) // the QR / web-scan dialog was dismissed
		}
		if p.cookieWeb.view != nil || p.cookieWeb.cancel != nil || p.cookieWeb.initialized {
			p.closeCookieWebLogin()
			p.cookieWeb.relogin = false
			p.cookieWeb.initialized = false
		}
	}
	if p != nil && !p.authOpen && (p.webSign.cancel != nil || p.webSign.view != nil) {
		a.pluginStopWebSign(p)
	}
	if p == nil || !p.authOpen {
		return
	}
	if pluginQRCapable(p) {
		a.pluginQRDialog(c, p)
		return
	}
	if pluginWebSignCapable(p) {
		a.pluginWebSignDialog(c, p)
		return
	}
	if pluginSupportsCookieWebLogin(p.manifest) {
		a.pluginCookieWebDialog(c, p)
		return
	}
	if !p.hasCap(plugin.CapCookieAuth) {
		return
	}
	prefix := "pl-" + p.id
	isAI := p.hasCap(plugin.CapAISearch)
	dlgTitle := p.displayLabel() + "会话"
	if isAI {
		dlgTitle = p.displayLabel() + "会话与 AI 额度"
	}
	panelW, _, topPad := dialogSafeSize(c, 520, 420, 32, 48)
	ui.DialogBase(c.Key(prefix+"-auth-dialog"), &p.authOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		if topPad > 0 {
			back.Padding(topPad, 0, 16, 0)
		}
		panel.Width(panelW).Padding(20, 22).Gap(14).Radius(16).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 24, 64, -12, pal.cardShadow).Label(tl(dlgTitle))
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().Background(ui.Transparent).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl(dlgTitle)).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
					if iconButton(c.Key(prefix+"-auth-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
						p.authOpen = false
					}
				})

				ui.Column(c).Padding(12, 14).Gap(6).Radius(10).Background(pal.hover).Border(1, pal.hairline).Children(func() {
					status := "当前状态：访客模式（未登录，可浏览公开内容；导入 Cookie 解锁完整时间线与互动）"
					if isAI {
						status = "当前状态：匿名直连（免登录即可浏览全库影视、短剧与多线路播放）"
					}
					if p.authInfo.SignedIn {
						status = "当前状态：已导入会话 Cookie"
					}
					ui.Text(c, tl(status)).FontSize(12.5).FontWeight(600).TextColor(pal.text)
					if p.authInfo.SignedIn && strings.TrimSpace(p.authInfo.Nickname) != "" {
						rawText(c, p.authInfo.Nickname).FontSize(12).TextColor(pal.muted)
					}
					if p.authInfo.QuotaMax > 0 {
						ui.Text(c, tl(fmt.Sprintf("今日 AI / 解析额度：%d / %d", p.authInfo.QuotaUsed, p.authInfo.QuotaMax))).
							FontSize(12).TextColor(pal.accent)
					}
				})

				hint := "请在浏览器登录对应站点后，从开发者工具 Network 面板复制任意请求的 Cookie 值（或直接粘贴 Copy as cURL 命令）导入登录态。"
				if isAI {
					hint = "如需更高每日 AI 智能找片与官方高码率解析额度，可在浏览器登录后粘贴会话 Cookie 或 Copy as cURL："
				}
				ui.Text(c, tl(hint)).
					FontSize(12).LineHeight(1.45).TextColor(pal.muted)

				a.pluginCookieFields(c, p, prefix, func() {
					if ui.Button(c.Key(prefix+"-auth-refresh"), tl("刷新状态")).Disabled(p.authLoading).Clicked() {
						a.pluginRefreshAuthFor(p)
					}
					ui.Box(c).Grow(1)
					if p.authInfo.SignedIn {
						if ui.Button(c.Key(prefix+"-auth-logout"), tl("退出会话")).Disabled(p.logoutBusy).Clicked() {
							a.pluginLogoutFor(p)
						}
					}
				})
			})
		})
	})
}

// pluginCookieFields is the paste box of a plugin's session Cookie, its
// clipboard auto-sense banner, error, and 从剪贴板导入 / 从文件导入… / 保存会话,
// with what more adds to their row.
func (a *app) pluginCookieFields(c *ui.Context, p *pluginApp, prefix string, more func()) {
	a.pluginPollClipboardSense(p)
	if p.cookieWeb.clipDetected && p.cookieWeb.clipCookie != "" {
		ui.Row(c.Key(prefix+"-clip-banner")).Padding(10, 12).Gap(10).Radius(10).AlignItems(ui.Center).
			Background(pal.accent.Alpha(0.10)).Border(1, pal.accent.Alpha(0.35)).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, tl("检测到剪贴板中已有可用登录凭证")).FontSize(12.5).FontWeight(600).TextColor(pal.strong)
				if p.cookieWeb.clipSummary != "" {
					ui.Text(c, tl(p.cookieWeb.clipSummary)).FontSize(11.5).TextColor(pal.accent)
				}
			})
			if ui.Button(c.Key(prefix+"-clip-oneclick"), tl("一键导入登录")).Disabled(p.importing).Clicked() {
				a.pluginImportCookieFor(p, p.cookieWeb.clipCookie)
			}
		})
	}

	ui.TextInput(c.Key(prefix+"-cookie-input"), &p.cookieDraft).Bind(&p.cookieBox).Height(34).
		Placeholder(tl("粘贴会话 Cookie 请求头或 Copy as cURL")).Label(tl(p.displayLabel() + " Cookie 输入框"))

	if p.authErr != "" {
		if _, ok := enText[p.authErr]; ok {
			ui.Text(c, tl(p.authErr)).FontSize(12).TextColor(pal.accent).MaxLines(3)
		} else {
			rawText(c, p.authErr).FontSize(12).TextColor(pal.accent).MaxLines(3)
		}
	}

	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if ui.Button(c.Key(prefix+"-cookie-clip"), tl("从剪贴板导入")).Disabled(p.importing).Clicked() {
			clip := pluginClipboardText()
			if strings.TrimSpace(clip) != "" {
				p.cookieDraft = clip
			}
			a.pluginImportCookieFor(p, p.cookieDraft)
		}
		if ui.Button(c.Key(prefix+"-cookie-file"), tl("从文件导入…")).Disabled(p.importing || p.cookieWeb.fileBusy).Clicked() {
			a.pluginImportCookieFileFor(p)
		}
		if ui.Button(c.Key(prefix+"-cookie-save"), tl("保存会话")).Disabled(p.importing).Clicked() {
			a.pluginImportCookieFor(p, p.cookieDraft)
		}
		if more != nil {
			more()
		}
	})
}

func (a *app) pluginSearchList(c *ui.Context) {
	p := a.activePlugin()
	if p == nil {
		return
	}
	prefix := "pl-" + p.id
	q := strings.TrimSpace(p.searchQuery)
	left, width, top := a.searchDropdownPosition(c, p.searchFieldEl)

	if q != "" {
		var sugs []plugin.Suggestion
		if q == p.sugFor {
			sugs = p.suggests[:min(8, len(p.suggests))]
		}
		ui.Column(c.Key(prefix+"-sug-list")).Absolute().Top(top).Left(left).Width(width).Padding(8, 6).Gap(2).Radius(10).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).ZIndex(60).Children(func() {
			for i, sug := range sugs {
				s := sug
				lbl := pluginFirstNonEmpty(s.Label, s.VariantID)
				row := ui.Row(c.Key(fmt.Sprintf("%s-sug:%d:%s", prefix, i, lbl))).Height(34).PaddingX(10).Gap(8).Radius(6).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(rawStr(lbl))
				if row.Hovered() {
					row.Background(pal.hover)
				}
				row.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
						if strings.TrimSpace(s.VariantID) != "" {
							a.pluginOpenCardFor(p, plugin.CatalogCard{
								ID:       s.VariantID,
								Title:    lbl,
								Remarks:  s.Subtitle,
								Playable: s.Playable,
							})
						} else {
							p.searchQuery = lbl
							a.pluginSearchFor(p, lbl)
						}
						return true
					}
					return false
				})
				row.Children(func() {
					ui.Icon(c, iconSearch).Size(13, 13).TextColor(pal.faint)
					rawText(c, lbl).FontSize(13.5).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if strings.TrimSpace(s.Subtitle) != "" {
						rawText(c, s.Subtitle).FontSize(11.5).TextColor(pal.muted).SingleLine().MaxWidth(140)
					}
				})
			}

			if p.hasCap(plugin.CapAISearch) {
				aiRow := ui.Row(c.Key(prefix + "-sug-ai")).Height(34).PaddingX(10).Gap(8).Radius(8).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(tl("用 AI 智能找片搜索"))
				if aiRow.Hovered() {
					aiRow.Background(pal.hover)
				}
				aiRow.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
						a.pluginRunAISearchFor(p, q)
						return true
					}
					return false
				})
				aiRow.Children(func() {
					ui.Icon(c, iconSpark).Size(13, 13).TextColor(pal.accent)
					ui.Text(c, tl("用 AI 智能找片深度检索")).FontSize(13).FontWeight(600).TextColor(pal.accent).SingleLine()
				})
			}

			a.hubEverywhereRow(c, q)
		})
		return
	}

	if pluginIsFeed(p) {
		a.pluginFeedHotSearchPopover(c, p, left, width, top)
		return
	}

	history := a.searchHistory(p.hubSource())
	if len(history.Searches(1)) == 0 {
		return
	}
	ui.Column(c.Key(prefix+"-recent-list")).Absolute().Top(top).Left(left).Width(width).Padding(10, 8).Gap(4).Radius(10).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).ZIndex(60).Children(func() {
		a.hubRecentRows(c, history, func(w string) {
			p.searchQuery = w
			a.pluginSearchFor(p, w)
		})
	})
}

func (a *app) pluginSettingsEmptyState(c *ui.Context, p *pluginApp, key string) {
	if p == nil || !p.hasCap(plugin.CapSettings) {
		return
	}
	if _, ok := p.inst.(plugin.Configurable); !ok {
		return
	}
	ui.Column(c.Key(key)).Padding(32, 24).Gap(12).Radius(14).AlignItems(ui.Center).
		Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
		ui.Box(c).Size(46, 46).Radius(23).Center().Background(pal.accent.Alpha(0.14)).Children(func() {
			ui.Icon(c, iconSettings).Size(22, 22).TextColor(pal.accent)
		})
		ui.Text(c, tl("请先完成插件配置")).FontSize(16).FontWeight(700).TextColor(pal.strong)
		ui.Text(c, tl("当前暂无可浏览内容，打开插件设置填写服务器地址或偏好后即可加载。")).
			FontSize(12.5).LineHeight(1.5).TextColor(pal.muted).TextAlign(ui.Center).MaxWidth(420)
		btn := ui.ButtonBase(c.Key(key + "-open")).Height(36).PaddingX(18).Gap(6).Radius(9).
			AlignItems(ui.Center).FocusRing(false).Label(tl("打开插件设置"))
		btn.Background(onOff(btn.Hovered(), pal.accent.Alpha(0.88), pal.accent))
		btn.Children(func() {
			ui.Icon(c, iconSettings).Size(14, 14).TextColor(white)
			ui.Text(c, tl("打开插件设置")).FontSize(13).FontWeight(600).TextColor(white).SingleLine()
		})
		if btn.Clicked() {
			a.pluginOpenSettings(p)
		}
	})
}

func (a *app) pluginPill(c *ui.Context, key, label string, active bool) bool {
	btn := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(12).Radius(14).Center().FocusRing(false).Label(tl(label))
	bg, tc := pal.pillBg, pal.muted
	switch {
	case active:
		bg, tc = pal.accent.Alpha(0.14), pal.accent
		btn.Border(1, pal.accent.Alpha(0.4))
	case btn.Hovered():
		bg, tc = pal.pillHoverBg, pal.text
		btn.Border(1, pal.pillBorder)
	default:
		btn.Border(1, pal.pillBorder)
	}
	btn.Background(bg).Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(onOff(active, 600, 500)).TextColor(tc).SingleLine()
	})
	return btn.Clicked()
}

func (a *app) pluginRefreshBtn(c *ui.Context, key string, loading bool, onClick func()) {
	rb := ui.ButtonBase(c.Key(key)).Height(30).PaddingX(12).Gap(5).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl("刷新"))
	rb.Background(onOff(rb.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
	rb.Children(func() {
		spinningRefresh(c, rb, iconRefresh, 13).TextColor(onOff(rb.Hovered(), pal.accent, pal.text))
		ui.Text(c, tl(onOff(loading, "刷新中", "刷新"))).FontSize(12.5).FontWeight(500).
			TextColor(onOff(rb.Hovered(), pal.accent, pal.text)).SingleLine()
	})
	if rb.Clicked() && onClick != nil {
		onClick()
	}
}

func (a *app) pluginErrorBanner(c *ui.Context, key, msg string, onRetry func()) {
	if msg == "" {
		return
	}
	ui.Row(c.Key("pl-err:"+key)).Padding(14, 16).Gap(12).Radius(12).AlignItems(ui.Center).
		Background(pal.raised).Border(1, pal.accent.Alpha(0.32)).Children(func() {
		rawText(c, msg).FontSize(13).TextColor(pal.text).MaxLines(3).Grow(1).Shrink(1).MinWidth(0)
		if ui.Button(c.Key("pl-retry:"+key), tl("重试")).Clicked() && onRetry != nil {
			onRetry()
		}
	})
}

// pluginLoadMoreBtn ends a paged list of rows: its next page loads as it
// shows (auto), and its button is there for when that stops. A failed page
// waits for a press here or on the error banner's 重试.
func (a *app) pluginLoadMoreBtn(c *ui.Context, key string, auto *autoPager, rows int, loading, hasMore bool, err string, onMore func()) {
	if !hasMore && !loading {
		return
	}
	foot := ui.Row(c.Key("pl-more-row:"+key)).Justify(ui.Center).Padding(10, 0, 8, 0).Children(func() {
		label := onOff(loading, "正在加载…", "加载更多")
		if ui.Button(c.Key("pl-more:"+key), tl(label)).Disabled(loading).Clicked() && onMore != nil {
			onMore()
		}
	})
	if auto != nil {
		auto.load(c, foot, rows, hasMore && !loading && err == "", onMore)
	}
}

func pluginPosterHeight(p *pluginApp, card plugin.CatalogCard, cardW float32, scopeAspects ...string) float32 {
	var m plugin.Manifest
	if p != nil {
		m = p.manifest
	}
	if aspect, ok := plugin.ResolveCardAspect(card, m, scopeAspects...); ok {
		return cardW / float32(aspect)
	}
	if isRadioCard(p, card) {
		return cardW
	}
	return cardW * 1.42
}

func (a *app) pluginCardGrid(c *ui.Context, p *pluginApp, keyPrefix string, cards []plugin.CatalogCard, cols int, cardW float32) {
	a.pluginCardGridWithAspect(c, p, keyPrefix, cards, cols, cardW)
}

func (a *app) pluginCardGridWithAspect(c *ui.Context, p *pluginApp, keyPrefix string, cards []plugin.CatalogCard, cols int, cardW float32, scopeAspects ...string) {
	if cols <= 0 {
		cols = 4
	}
	for i := 0; i < len(cards); i += cols {
		end := min(len(cards), i+cols)
		rowCards := cards[i:end]
		ui.Row(c.Key(fmt.Sprintf("%s:row:%d", keyPrefix, i))).Gap(pluginPosterGap).AlignItems(ui.Start).Children(func() {
			for j, card := range rowCards {
				pickedCard := card
				a.pluginPosterCardWithAspect(c, p, fmt.Sprintf("%s:%d:%s", keyPrefix, i+j, card.ID), pickedCard, cardW, "", func(picked plugin.CatalogCard) {
					a.pluginOpenCardFor(p, picked)
				}, func(bg bool) {
					if p != nil {
						a.browserOpenPluginCardTab(p.id, pickedCard, bg)
					}
				}, scopeAspects...)
			}
		})
	}
}

func (a *app) pluginPosterCard(
	c *ui.Context,
	p *pluginApp,
	key string,
	card plugin.CatalogCard,
	cardW float32,
	badgeOverride string,
	onPick func(plugin.CatalogCard),
	openInTab func(background bool),
) {
	a.pluginPosterCardWithAspect(c, p, key, card, cardW, badgeOverride, onPick, openInTab)
}

func (a *app) pluginPosterCardWithAspect(
	c *ui.Context,
	p *pluginApp,
	key string,
	card plugin.CatalogCard,
	cardW float32,
	badgeOverride string,
	onPick func(plugin.CatalogCard),
	openInTab func(background bool),
	scopeAspects ...string,
) {
	title := pluginFirstNonEmpty(card.Title, card.ID)
	isRadio := isRadioCard(p, card)
	posterH := pluginPosterHeight(p, card, cardW, scopeAspects...)
	btn := ui.ButtonBase(c.Key(key)).Column().Width(cardW).Gap(7).AlignItems(ui.Stretch).
		FocusRing(false).Label(rawStr(title))
	var tabOpener func(bool)
	if p != nil && strings.TrimSpace(card.ID) != "" {
		if openInTab != nil {
			tabOpener = openInTab
		} else {
			tabOpener = func(bg bool) { a.browserOpenPluginCardTab(p.id, card, bg) }
		}
	}
	if p != nil {
		a.browserCardWithCoverMenu(btn, p.img, card.PosterURL, p.id, title, card.ID, tabOpener)
	} else if tabOpener != nil {
		a.browserCardGesture(btn, tabOpener)
	}
	hovered := btn.Hovered()
	btn.Children(func() {
		poster := ui.Box(c.Key(key+":poster")).Width(cardW).Height(posterH).Radius(11).Clip().
			Background(pal.well).Border(1, onOff(hovered, pal.cardHoverBd, pal.cardBorder))
		if hovered {
			poster.Shadow(0, 10, 24, -8, pal.cardShadow)
		}
		poster.Children(func() {
			var bmp *ui.Bitmap
			if p != nil && p.img != nil && card.PosterURL != "" {
				bmp = p.img.getSized(card.PosterURL, coverEdge)
			}
			if bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
			} else if isRadio {
				renderRadioProceduralCover(c, key, card, cardW, false)
			}
			if kindLbl := pluginKindLabel(card.ContentKind); kindLbl != "" {
				ui.Row(c).Absolute().Top(8).Left(8).Height(20).PaddingX(7).Radius(5).
					AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() {
					ui.Text(c, tl(kindLbl)).FontSize(10.5).FontWeight(600).TextColor(white).SingleLine()
				})
			}
			scoreStr := strings.TrimSpace(card.Score)
			hasScore := scoreStr != "" && scoreStr != "0" && scoreStr != "0.0"
			if hasScore || card.Watched {
				ui.Row(c).Absolute().Top(8).Right(8).Gap(4).AlignItems(ui.Center).Children(func() {
					if card.Watched {
						ui.Row(c.Key(key+":watched")).Height(20).PaddingX(6).Radius(5).
							AlignItems(ui.Center).Background(ui.Hex("#10B981").Alpha(0.88)).Children(func() {
							ui.Text(c, tl("已看")).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
						})
					}
					if hasScore {
						ui.Row(c).Height(20).PaddingX(6).Radius(5).
							AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
							rawText(c, scoreStr).FontSize(11).FontWeight(700).TextColor(ui.Hex("#ffd166")).SingleLine()
						})
					}
				})
			}
			progFrac := float32(0)
			if card.ProgressPercent > 0 {
				progFrac = float32(card.ProgressPercent / 100)
			} else if card.PositionSec > 0 && card.DurationSec > 0 {
				progFrac = float32(card.PositionSec / card.DurationSec)
			}
			if progFrac < 0 {
				progFrac = 0
			} else if progFrac > 1 {
				progFrac = 1
			}
			hasProgress := progFrac > 0 && progFrac < 1
			remark := pluginFirstNonEmpty(badgeOverride, card.Remarks)
			if remark != "" {
				remBottom := onOff(hasProgress, float32(4), 0)
				ui.Row(c).Absolute().Left(0).Right(0).Bottom(remBottom).Padding(16, 8, 7, 8).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.78), 180).AlignItems(ui.End).Children(func() {
					rawText(c, remark).FontSize(11).FontWeight(600).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
				})
			}
			if hasProgress {
				accent := pal.accent
				frac := progFrac
				ui.Box(c.Key(key+":progress")).Absolute().Left(0).Right(0).Bottom(0).Height(4).PassThrough().Draw(func(painter *ui.Painter, rect ui.Rect) {
					painter.Fill(rect, ui.RGBA(0, 0, 0, 0.45), 0)
					fillW := rect.W * frac
					if fillW > 0 {
						painter.Fill(ui.Rect{X: rect.X, Y: rect.Y, W: fillW, H: rect.H}, accent, 0)
					}
				})
			}
			a.pluginCardHoverPreview(c, p, poster, card)
		})

		rawText(c, title).FontSize(13.5).FontWeight(600).
			TextColor(onOff(hovered, pal.accent, pal.strong)).MaxLines(1)

		var subParts []string
		if card.Year > 0 {
			subParts = append(subParts, strconv.Itoa(card.Year))
		}
		if strings.TrimSpace(card.Area) != "" {
			subParts = append(subParts, strings.TrimSpace(card.Area))
		}
		for _, g := range card.Genres {
			if len(subParts) >= 3 {
				break
			}
			if gs := strings.TrimSpace(g); gs != "" {
				subParts = append(subParts, gs)
			}
		}
		if len(subParts) == 0 && len(card.Actors) > 0 {
			subParts = append(subParts, strings.TrimSpace(card.Actors[0]))
		}
		if len(subParts) > 0 {
			rawText(c, strings.Join(subParts, " · ")).FontSize(11.5).TextColor(pal.muted).SingleLine()
		}
	})
	if btn.Clicked() && !a.browserHandleCardClick(btn, tabOpener) && onPick != nil {
		onPick(card)
	}
}

func (a *app) pluginHomeView(c *ui.Context, p *pluginApp) {
	inset, cols, cardW := a.pluginPosterLayout(c)
	prefix := "pl-" + p.id

	p.homeSticky.applyPendingReset(&p.homeScroll)
	a.registerBackToTopScroll(&p.homeScroll)
	reader := p.hasCap(plugin.CapReader)
	innerW := cardW*float32(cols) + pluginPosterGap*float32(cols-1)
	hasComicExploreBar := !reader && p.hasCap(plugin.CapComicSources) && pluginComicHasExploreBar(p)
	showStickyExplore, hideInFlowExplore := false, false
	if hasComicExploreBar {
		showStickyExplore, hideInFlowExplore = p.homeSticky.update(p.homeScroll.Y)
	}
	ui.Scroll(c.Key(prefix+"-home-scroll")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(22).
		TrackScroll(&p.homeScroll).Children(func() {
		if reader {
			a.pluginReaderHero(c, p, innerW)
		} else {
			a.pluginHomeHead(c, p)
			if hasComicExploreBar {
				if hideInFlowExplore {
					ui.Box(c.Key(prefix + "-comic-exp-spacer")).Height(p.homeSticky.headerH)
				} else {
					p.homeSticky.trackHeight(c, a.pluginComicRenderExploreBar(c, p, prefix+"-comic-exp", false))
				}
			}
		}

		if reader {
			if sec := pluginReadingSection(p.hist.List(), p.homeSections, p.readSync.cards); len(sec.Cards) > 0 {
				a.pluginTiles(c, p, prefix+"-home-reading", sec, innerW)
			}
		} else if entries := p.hist.List(); len(entries) > 0 {
			a.pluginContinueWatchingRail(c, p, entries[:min(cols, len(entries))], cardW)
		}

		if !p.manifest.HomePreload {
			a.pluginErrorBanner(c, prefix+":home", p.homeErr, func() { a.pluginLoadHomeFor(p, false) })
			if p.homeErr != "" && len(p.homeSections) == 0 && p.hasCap(plugin.CapSettings) {
				if _, ok := p.inst.(plugin.Configurable); ok {
					a.pluginSettingsEmptyState(c, p, prefix+"-home-err-settings")
				}
			}
		}

		if (p.homeLoading || p.hasCap(plugin.CapWebLogin) && p.authLoading) && len(p.homeSections) == 0 {
			loadMsg := onOff(isRadioPlugin(p), "正在加载推荐电台…", "正在加载推荐片单…")
			if p.hasCap(plugin.CapComic) {
				loadMsg = "正在加载漫画…"
			} else if reader {
				loadMsg = "正在加载…"
			}
			ui.Text(c, tl(loadMsg)).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			return
		}
		if p.homeLoaded && len(p.homeSections) == 0 && p.homeErr == "" {
			if p.hasCap(plugin.CapComicSources) {
				a.pluginComicEmptyState(c, p)
				return
			}
			if p.hasCap(plugin.CapSettings) {
				if _, ok := p.inst.(plugin.Configurable); ok {
					a.pluginSettingsEmptyState(c, p, prefix+"-home-empty-settings")
					return
				}
			}
			ui.Text(c, tl(onOff(reader, "书架还是空的，去搜索框找一本书", "暂无推荐内容"))).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			if !p.manifest.HomePreload || !p.homeHasMore {
				return
			}
		}

		secs := p.homeSections
		for idx := 0; idx < len(secs); idx++ {
			sec := secs[idx]
			key := fmt.Sprintf("%s-home-sec:%d:%s", prefix, idx, sec.ID)
			switch sec.Type {
			case "chips":
				if !reader { // the reader hero shows them under its search field
					a.pluginChipRow(c, p, key, sec)
				}
			case "ranking":
				// The run of rankings, two to a row under one 榜单 heading, as on weread.qq.com.
				end := idx + 1
				for end < len(secs) && secs[end].Type == "ranking" {
					end++
				}
				a.pluginRankRow(c, p, key, secs[idx:end], innerW)
				idx = end - 1
			case "tiles":
				a.pluginTiles(c, p, key, sec, innerW)
			case "batch":
				a.pluginBatch(c, p, key, sec, cols, cardW)
			default:
				ui.Column(c.Key(key)).Gap(12).Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						rawText(c, pluginFirstNonEmpty(sec.Title, sec.ID)).FontSize(16.5).FontWeight(700).TextColor(pal.strong)
						if strings.TrimSpace(sec.Subtitle) != "" {
							rawText(c, sec.Subtitle).FontSize(12).TextColor(pal.muted)
						}
					})
					a.pluginCardGridWithAspect(c, p, key+":grid", sec.Cards, cols, cardW, p.homeScopeAspects(sec)...)
				})
			}
		}

		auto, rows := &p.homeAuto, len(p.homeSections)
		if p.manifest.HomePreload {
			// Keep errors below the loaded cards so a retry doesn't shift the viewport.
			a.pluginErrorBanner(c, prefix+":home", p.homeErr, func() { a.pluginLoadHomeFor(p, p.homeHasMore) })
			rows = len(p.homePreload.seen)
			s := &p.homeScroll
			down := s.Y > p.homePreload.lastY
			p.homePreload.lastY = s.Y
			if p.homePreload.stalled {
				auto = nil // Only a manual request can resume a stalled feed.
			} else if down && p.homeHasMore && !p.homeLoading && p.homeErr == "" && s.MaxY-s.Y <= s.Bounds(c).H {
				a.pluginLoadHomeFor(p, true)
			}
		}
		a.pluginLoadMoreBtn(c, prefix+":home", auto, rows, p.homeLoading, p.homeHasMore, p.homeErr, func() { a.pluginLoadHomeFor(p, true) })
	})
	if showStickyExplore {
		pluginStickyOverlay(c, prefix+"-comic-exp-sticky-wrap", a.pageLeft()+inset, inset+barGutter, &p.homeSticky, func() ui.Element {
			return a.pluginComicRenderExploreBar(c, p, prefix+"-comic-exp-sticky", true)
		})
	}
}

// pluginReaderHome: a reader plugin (MyWXRead) on its home, where the
// centered search field replaces the top bar's.
func pluginReaderHome(p *pluginApp) bool {
	return p != nil && p.hasCap(plugin.CapReader) && !pluginIsFeed(p) && p.root == pluginRootHome && p.top() == nil
}

func (a *app) pluginHomeHead(c *ui.Context, p *pluginApp) {
	prefix := "pl-" + p.id
	ui.Row(c.Key(prefix + "-home-head")).AlignItems(ui.Center).Children(func() {
		title := p.displayLabel() + "推荐"
		sub := "热播影视精选与你的续看片单"
		if p.hasCap(plugin.CapComic) {
			sub = "追更书架与多源漫画发现"
		} else if isRadioPlugin(p) {
			sub = "全球直播电台精选与最近收听"
		} else if p.hasCap(plugin.CapShortDrama) {
			sub = "热播电影、剧集、动漫、短剧与你的续看片单"
		}
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Text(c, tl(title)).FontSize(20).FontWeight(700).TextColor(pal.strong)
			ui.Text(c, tl(sub)).FontSize(12.5).TextColor(pal.muted)
		})
		if p.manifest.HomePreload && p.homePreload.stalled {
			a.pluginRefreshBtn(c, prefix+"-home-refresh", p.homeLoading, func() { a.pluginLoadHomeFor(p, false) })
		}
	})
}

func (a *app) pluginContinueWatchingRail(c *ui.Context, p *pluginApp, entries []plugin.HistoryEntry, cardW float32) {
	prefix := "pl-" + p.id
	railTitle := onOff(isRadioPlugin(p), "最近收听", "继续观看")
	ui.Column(c.Key(prefix + "-continue-rail")).Gap(10).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(railTitle)).FontSize(16.5).FontWeight(700).TextColor(pal.strong).Grow(1)
		})
		ui.Row(c).Gap(pluginPosterGap).AlignItems(ui.Start).Children(func() {
			for i, entry := range entries {
				e := entry
				title := pluginFirstNonEmpty(e.Title, e.VariantID)
				key := fmt.Sprintf("%s-cont:%d:%s", prefix, i, e.VariantID)
				wrap := ui.Box(c.Key(key + ":wrap")).Width(cardW)
				hovered := wrap.Hovered()
				wrap.Children(func() {
					badge := e.EpisodeTitle
					if badge == "" && e.EpisodeNum > 0 {
						badge = fmt.Sprintf("第%d集", e.EpisodeNum)
					}
					if e.PositionSec > 0 {
						badge = strings.TrimSpace(badge + " · " + clock(pluginSecDuration(e.PositionSec)))
					}
					card := plugin.CatalogCard{
						ID:          e.VariantID,
						Title:       title,
						PosterURL:   e.PosterURL,
						ContentKind: e.ContentKind,
						Remarks:     e.Remarks,
					}
					a.pluginPosterCard(c, p, key, card, cardW, badge, func(_ plugin.CatalogCard) {
						a.pluginOpenHistoryEntryFor(p, e)
					}, func(bg bool) {
						if p != nil {
							a.browserOpenPluginHistoryTab(p.id, e, bg)
						}
					})
					rm := ui.ButtonBase(c.Key(key+":rm")).Absolute().Top(6).Right(6).Size(22, 22).Radius(11).Center().
						FocusRing(false).Label(tl("移除记录")).Opacity(onOff(hovered, float32(1), 0)).
						Background(ui.RGBA(0, 0, 0, 0.68))
					rm.Children(func() {
						ui.Icon(c, iconClose).Size(11, 11).TextColor(white)
					})
					if rm.Clicked() {
						p.hist.Remove(e.VariantID)
						_ = p.hist.Flush()
					}
				})
			}
		})
	})
}

func (a *app) pluginCatalogView(c *ui.Context, p *pluginApp) {
	if p.hasCap(plugin.CapComicSources) {
		a.pluginComicCatalogView(c, p)
		return
	}
	inset, cols, cardW := a.pluginPosterLayout(c)
	prefix := "pl-" + p.id
	dynChs := p.dynamicCatalogChannels()
	activeCh, hasDynCh := p.activeCatalogChannel()
	fgs := p.catalogFilterGroups()
	hasFilterBar := len(dynChs) > 0 || len(fgs) > 0

	renderFilters := func(barPrefix string, floating bool) ui.Element {
		bar := pluginStickyBarContainer(c, barPrefix+"-cat-filters", floating, 14, 16, 10, 12)
		bar.Children(func() {
			if len(dynChs) > 0 {
				ui.Row(c.Key(barPrefix+"-cat-channels")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, tl("媒体库")).FontSize(12.5).FontWeight(600).TextColor(pal.faint).Margin(0, 4, 0, 0)
					for _, ch := range dynChs {
						chItem := ch
						lbl := pluginFirstNonEmpty(chItem.Title, chItem.ID)
						selected := hasDynCh && activeCh.ID == chItem.ID
						if a.pluginRawPill(c, fmt.Sprintf("%s-ch:%s", barPrefix, chItem.ID), lbl, selected) && !selected {
							p.activeCatalogCh = chItem.ID
							p.resetCatalogFiltersForChannel(chItem)
							pluginResetScrollAndSticky(&p.catalog.scroll, &p.catalog.sticky)
							a.pluginLoadCatalogFor(p, false)
						}
					}
				})
			}
			for _, fg := range fgs {
				group := fg
				curVal := p.catFilters[group.Key]
				ui.Row(c.Key(fmt.Sprintf("%s-fg:%s", barPrefix, group.Key))).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, tl(pluginFirstNonEmpty(group.Label, group.Key))).FontSize(12.5).FontWeight(600).TextColor(pal.faint).Margin(0, 4, 0, 0)
					for _, opt := range group.Options {
						o := opt
						if a.pluginPill(c, fmt.Sprintf("%s-fopt:%s:%s", barPrefix, group.Key, o.Value), o.Label, curVal == o.Value) && curVal != o.Value {
							p.catFilters[group.Key] = o.Value
							pluginResetScrollAndSticky(&p.catalog.scroll, &p.catalog.sticky)
							a.pluginLoadCatalogFor(p, false)
						}
					}
				})
			}
		})
		return bar
	}

	p.catalog.sticky.applyPendingReset(&p.catalog.scroll)
	a.registerBackToTopScroll(&p.catalog.scroll)
	showSticky, hideInFlow := false, false
	if hasFilterBar {
		showSticky, hideInFlow = p.catalog.sticky.update(p.catalog.scroll.Y)
	}
	ui.Scroll(c.Key(prefix+"-catalog-scroll")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(16).
		TrackScroll(&p.catalog.scroll).Children(func() {
		if hasFilterBar {
			if hideInFlow {
				ui.Box(c.Key(prefix + "-cat-filters-spacer")).Height(p.catalog.sticky.headerH)
			} else {
				p.catalog.sticky.trackHeight(c, renderFilters(prefix, false))
			}
		}

		a.pluginErrorBanner(c, prefix+":catalog", p.catalog.err, func() { a.pluginLoadCatalogFor(p, false) })
		if p.catalog.err != "" && len(p.catalog.items) == 0 && p.hasCap(plugin.CapSettings) {
			if _, ok := p.inst.(plugin.Configurable); ok {
				a.pluginSettingsEmptyState(c, p, prefix+"-cat-err-settings")
			}
		}

		if (p.catalog.loading || p.dynChannelsLoading) && len(p.catalog.items) == 0 {
			loadMsg := onOff(p.hasCap(plugin.CapComic), "正在加载漫画分类…", onOff(p.hasCap(plugin.CapReader), "正在加载分类内容…", onOff(isRadioPlugin(p), "正在检索电台库…", "正在检索影视库…")))
			ui.Text(c, tl(loadMsg)).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			return
		}
		if p.catalog.loaded && len(p.catalog.items) == 0 && p.catalog.err == "" {
			if p.hasCap(plugin.CapComicSources) {
				if mgr := pluginComicManager(p); mgr == nil || len(mgr.EnabledSources()) == 0 {
					a.pluginComicEmptyState(c, p)
					return
				}
			}
			if p.hasCap(plugin.CapSettings) {
				if _, ok := p.inst.(plugin.Configurable); ok {
					a.pluginSettingsEmptyState(c, p, prefix+"-cat-empty-settings")
					return
				}
			}
			emptyMsg := onOff(p.hasCap(plugin.CapComic), "没有符合筛选条件的漫画", onOff(p.hasCap(plugin.CapReader), "没有符合筛选条件的内容", onOff(isRadioPlugin(p), "没有符合筛选条件的电台", "没有符合筛选条件的影视")))
			ui.Text(c, tl(emptyMsg)).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			return
		}

		a.pluginCardGridWithAspect(c, p, prefix+"-cat-grid", p.catalog.items, cols, cardW, p.catalogScopeAspects()...)
		a.pluginLoadMoreBtn(c, prefix+":catalog", &p.catalog.auto, len(p.catalog.items), p.catalog.loading, p.catalog.hasMore, p.catalog.err, func() { a.pluginLoadCatalogFor(p, true) })
	})
	if showSticky {
		pluginStickyOverlay(c, prefix+"-cat-sticky-wrap", a.pageLeft()+inset, inset+barGutter, &p.catalog.sticky, func() ui.Element {
			return renderFilters(prefix+"-sticky", true)
		})
	}
}

func (a *app) pluginShortDramaView(c *ui.Context, p *pluginApp) {
	inset, cols, cardW := a.pluginPosterLayout(c)
	prefix := "pl-" + p.id

	a.registerBackToTopScroll(&p.shortScroll)
	ui.Scroll(c.Key(prefix+"-short-scroll")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(18).
		TrackScroll(&p.shortScroll).Children(func() {
		ui.Row(c.Key(prefix + "-short-head")).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Text(c, tl("竖屏短剧")).FontSize(20).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, tl("点击任意短剧即刻直达第 1 集播放，支持自动连播与选集")).FontSize(12.5).TextColor(pal.muted)
			})
			for _, opt := range p.shortSortOptions() {
				o := opt
				if a.pluginPill(c, prefix+"-short-sort:"+o.Value, o.Label, p.shortSort == o.Value) && p.shortSort != o.Value {
					p.shortSort = o.Value
					a.pluginLoadShortDramaFor(p, false)
				}
			}
		})

		a.pluginErrorBanner(c, prefix+":short", p.shortErr, func() { a.pluginLoadShortDramaFor(p, false) })

		if p.shortLoading && len(p.shortItems) == 0 {
			ui.Text(c, tl("正在加载短剧列表…")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			return
		}
		if p.shortLoaded && len(p.shortItems) == 0 && p.shortErr == "" {
			ui.Text(c, tl("暂无短剧内容")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			return
		}

		for i := 0; i < len(p.shortItems); i += cols {
			end := min(len(p.shortItems), i+cols)
			rowItems := p.shortItems[i:end]
			ui.Row(c.Key(fmt.Sprintf("%s-short-row:%d", prefix, i))).Gap(pluginPosterGap).AlignItems(ui.Start).Children(func() {
				for j, item := range rowItems {
					it := item
					badge := pluginFirstNonEmpty(it.Card.Remarks, it.Entry.DisplayName)
					a.pluginPosterCard(c, p, fmt.Sprintf("%s-short:%d:%s", prefix, i+j, it.Card.ID), it.Card, cardW, badge, func(_ plugin.CatalogCard) {
						a.pluginOpenShortDramaFor(p, it)
					}, func(bg bool) {
						if p != nil {
							a.browserOpenPluginShortDramaTab(p.id, it, bg)
						}
					})
				}
			})
		}

		a.pluginLoadMoreBtn(c, prefix+":short", &p.shortAuto, len(p.shortItems), p.shortLoading, p.shortHasMore, p.shortErr, func() { a.pluginLoadShortDramaFor(p, true) })
	})
}

func (a *app) pluginCalendarView(c *ui.Context, p *pluginApp) {
	inset, cols, cardW := a.pluginPosterLayout(c)
	prefix := "pl-" + p.id

	a.registerBackToTopScroll(&p.calScroll)
	ui.Scroll(c.Key(prefix+"-cal-scroll")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(18).
		TrackScroll(&p.calScroll).Children(func() {
		ui.Column(c.Key(prefix+"-cal-filters")).Padding(14, 16).Gap(10).Radius(12).
			Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, tl("类型")).FontSize(12.5).FontWeight(600).TextColor(pal.faint).Margin(0, 4, 0, 0)
				for _, opt := range p.calendarKindOptions() {
					o := opt
					if a.pluginPill(c, prefix+"-cal-kind:"+o.Value, o.Label, p.calKind == o.Value) && p.calKind != o.Value {
						p.calKind = o.Value
						a.pluginLoadCalendarFor(p, true)
					}
				}
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, tl("星期")).FontSize(12.5).FontWeight(600).TextColor(pal.faint).Margin(0, 4, 0, 0)
				for _, wd := range pluginWeekdayOptions {
					dayOpt := wd
					if a.pluginPill(c, prefix+"-cal-day:"+dayOpt, dayOpt, p.calDay == dayOpt) {
						p.calDay = dayOpt
					}
				}
			})
		})

		a.pluginErrorBanner(c, prefix+":calendar", p.calErr, func() { a.pluginLoadCalendarFor(p, true) })

		if p.calLoading && len(p.calDays) == 0 {
			ui.Text(c, tl("正在加载追剧周表…")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			return
		}

		shownDays := 0
		for idx, day := range p.calDays {
			if len(day.Cards) == 0 {
				continue
			}
			if p.calDay != "" && p.calDay != "全部" {
				if !strings.Contains(day.Day, p.calDay) && !strings.Contains(day.Label, p.calDay) {
					continue
				}
			}
			shownDays++
			heading := pluginFirstNonEmpty(day.Label, day.Day)
			ui.Column(c.Key(fmt.Sprintf("%s-cal-sec:%d:%s", prefix, idx, day.Day))).Gap(12).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if strings.TrimSpace(day.Day) != "" {
						ui.Row(c).Height(24).PaddingX(9).Radius(6).AlignItems(ui.Center).
							Background(pal.accent.Alpha(0.14)).Children(func() {
							rawText(c, day.Day).FontSize(12).FontWeight(700).TextColor(pal.accent).SingleLine()
						})
					}
					if heading != "" && heading != day.Day {
						rawText(c, heading).FontSize(16).FontWeight(700).TextColor(pal.strong)
					}
					ui.Text(c, tl(fmt.Sprintf("共 %d 部", len(day.Cards)))).FontSize(12).TextColor(pal.muted)
				})
				a.pluginCardGrid(c, p, fmt.Sprintf("%s-cal-grid:%d", prefix, idx), day.Cards, cols, cardW)
			})
		}

		if p.calLoaded && shownDays == 0 && p.calErr == "" {
			ui.Text(c, tl("当天暂无排播更新")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
		}
	})
}

func (a *app) pluginAISearchView(c *ui.Context, p *pluginApp) {
	inset, cols, cardW := a.pluginPosterLayout(c)
	prefix := "pl-" + p.id

	a.registerBackToTopScroll(&p.ai.scroll)
	ui.Scroll(c.Key(prefix+"-ai-scroll")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(18).
		TrackScroll(&p.ai.scroll).Children(func() {
		ui.Column(c.Key(prefix+"-ai-composer")).Padding(18, 20).Gap(12).Radius(14).
			Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconSpark).Size(18, 18).TextColor(pal.accent)
				ui.Text(c, tl("AI 智能找片")).FontSize(18.5).FontWeight(700).TextColor(pal.strong)
			})
			ui.Text(c, tl("描述剧情片段、人物设定、经典台词或此刻的观影心情，AI 将实时为你检索并推荐可直接播放的影视与短剧。")).
				FontSize(13).LineHeight(1.45).TextColor(pal.muted)

			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key(prefix+"-ai-input"), &p.ai.promptDraft).Bind(&p.ai.inputBox).Grow(1).Height(38).
					Placeholder(tl("描述你想看的剧情、题材、氛围或台词…")).Label(tl("AI 找片输入框"))
				if in.Submitted() && !p.ai.loading {
					a.pluginRunAISearchFor(p, p.ai.promptDraft)
				}
				if p.ai.loading {
					if ui.Button(c.Key(prefix+"-ai-stop"), tl("停止生成")).Clicked() {
						a.pluginCancelAISearchFor(p)
					}
				} else {
					goBtn := ui.ButtonBase(c.Key(prefix + "-ai-submit")).Height(38).PaddingX(16).Gap(6).Radius(10).
						AlignItems(ui.Center).FocusRing(false).Label(tl("开始 AI 找片")).
						Background(pal.accent)
					goBtn.Children(func() {
						ui.Icon(c, iconSpark).Size(14, 14).TextColor(white)
						ui.Text(c, tl("开始 AI 找片")).FontSize(13.5).FontWeight(600).TextColor(white).SingleLine()
					})
					if goBtn.Clicked() {
						a.pluginRunAISearchFor(p, p.ai.promptDraft)
					}
				}
			})

			examples := p.aiExamplePrompts()
			if len(examples) > 0 {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, tl("试试这样问：")).FontSize(12).TextColor(pal.faint)
					for i, ex := range examples {
						prompt := ex
						if a.pluginPill(c, fmt.Sprintf("%s-ai-ex:%d", prefix, i), prompt, false) {
							p.ai.promptDraft = prompt
							a.pluginRunAISearchFor(p, prompt)
						}
					}
				})
			}
		})

		a.pluginErrorBanner(c, prefix+":ai", p.ai.err, func() {
			if p.ai.activePrompt != "" {
				a.pluginRunAISearchFor(p, p.ai.activePrompt)
			}
		})

		if p.ai.loading || p.ai.answer != "" {
			ui.Column(c.Key(prefix+"-ai-answer-card")).Padding(16, 20).Gap(10).Radius(14).
				Background(pal.raised).Border(1, pal.accent.Alpha(0.28)).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl("AI 推荐解读")).FontSize(14.5).FontWeight(700).TextColor(pal.accent)
					if p.ai.activePrompt != "" {
						rawText(c, p.ai.activePrompt).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(1).MinWidth(0)
					}
					ui.Box(c).Grow(1)
					if p.ai.loading {
						ui.Text(c, tl("AI 正在思考并检索片库…")).FontSize(12).TextColor(pal.accent)
					}
				})
				if p.ai.answer != "" {
					rawText(c, p.ai.answer).FontSize(13.5).LineHeight(1.6).TextColor(pal.text).Selectable()
				}
			})
		}

		if len(p.ai.cards) > 0 {
			ui.Column(c.Key(prefix + "-ai-results")).Gap(12).Children(func() {
				ui.Text(c, tl(fmt.Sprintf("为你匹配 %d 部可播影视", len(p.ai.cards)))).
					FontSize(16).FontWeight(700).TextColor(pal.strong)
				a.pluginCardGrid(c, p, prefix+"-ai-grid", p.ai.cards, cols, cardW)
			})
		} else if p.ai.loaded && !p.ai.loading && p.ai.err == "" && p.ai.answer == "" {
			ui.Text(c, tl("未匹配到相关可播片源，试试换一种剧情描述")).FontSize(13.5).TextColor(pal.muted).Padding(12, 0)
		}
	})
}

func (a *app) pluginSearchView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	if pg == nil || pg.search == nil {
		return
	}
	if pg.user != nil {
		a.pluginUserView(c, p, pg)
		return
	}
	if pluginIsTimeline(p) {
		a.pluginTimelineSearchView(c, p, pg)
		return
	}
	inset, cols, cardW := a.pluginPosterLayout(c)
	l := pg.search
	prefix := "pl-" + p.id
	hasAI := p.hasCap(plugin.CapAISearch)

	a.registerBackToTopScroll(&l.scroll)
	ui.Scroll(c.Key(prefix+"-search-scroll:"+pg.query+pg.list)).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(16).
		TrackScroll(&l.scroll).Children(func() {
		ui.Row(c.Key(prefix + "-search-head")).AlignItems(ui.Center).Gap(10).Children(func() {
			rawText(c, onOff(pg.list != "", pg.title, pg.query)).FontSize(18.5).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
			if pg.browse != nil && pg.browse.Kind == "category" && strings.HasPrefix(pg.list, "category:") {
				ui.Row(c).Height(22).PaddingX(8).Radius(11).AlignItems(ui.Center).
					Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.35)).Children(func() {
					ui.Text(c, tl("标签分类")).FontSize(11.5).FontWeight(600).TextColor(pal.accent).SingleLine()
				})
			}
			if l.loaded && pg.list == "" {
				foundMsg := fmt.Sprintf("共找到 %d 部相关影视", len(l.items))
				if p.hasCap(plugin.CapComic) {
					foundMsg = fmt.Sprintf("共找到 %d 部相关漫画", len(l.items))
				} else if isRadioPlugin(p) {
					foundMsg = fmt.Sprintf("共找到 %d 个相关电台", len(l.items))
				} else if p.hasCap(plugin.CapReader) {
					foundMsg = fmt.Sprintf("共找到 %d 本相关书籍", len(l.items))
				} else if isInsPlugin(p) {
					foundMsg = fmt.Sprintf("共找到 %d 条相关帖子", len(l.items))
				} else if pluginIsWaterfall(p) {
					foundMsg = fmt.Sprintf("共找到 %d 篇相关笔记", len(l.items))
				}
				ui.Text(c, tl(foundMsg)).FontSize(12.5).TextColor(pal.muted)
			}
			ui.Box(c).Grow(1)
			if hasAI {
				aiBtn := ui.ButtonBase(c.Key(prefix+"-search-to-ai")).Height(30).PaddingX(12).Gap(5).Radius(8).
					AlignItems(ui.Center).FocusRing(false).Label(tl("改用 AI 智能找片")).
					Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.35))
				aiBtn.Children(func() {
					ui.Icon(c, iconSpark).Size(13, 13).TextColor(pal.accent)
					ui.Text(c, tl("改用 AI 智能找片")).FontSize(12.5).FontWeight(600).TextColor(pal.accent).SingleLine()
				})
				if aiBtn.Clicked() {
					a.pluginRunAISearchFor(p, pg.query)
				}
			}
		})

		a.pluginErrorBanner(c, prefix+":search", l.err, func() { a.pluginLoadSearchPage(p, pg, false) })

		if l.loading && len(l.items) == 0 {
			searchLoad := onOff(isRadioPlugin(p), "正在搜索电台库…", "正在搜索片库…")
			if p.hasCap(plugin.CapComic) {
				searchLoad = "正在搜索漫画…"
			} else if p.hasCap(plugin.CapReader) {
				searchLoad = "正在搜索书籍…"
			} else if isInsPlugin(p) {
				searchLoad = "正在搜索帖子…"
			} else if pluginIsWaterfall(p) {
				searchLoad = "正在搜索笔记…"
			}
			ui.Text(c, tl(searchLoad)).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			return
		}
		if l.loaded && len(l.items) == 0 && l.err == "" {
			emptyMsg := onOff(hasAI, "没有找到匹配的影视，可点击右上角「改用 AI 智能找片」试试剧情检索", "没有找到匹配的影视")
			if p.hasCap(plugin.CapComic) {
				emptyMsg = "没有找到相关漫画"
			} else if isRadioPlugin(p) {
				emptyMsg = "没有找到匹配的电台"
			} else if p.hasCap(plugin.CapReader) {
				emptyMsg = "没有找到相关书籍"
			} else if isInsPlugin(p) {
				emptyMsg = "没有找到相关帖子"
			} else if pluginIsWaterfall(p) {
				emptyMsg = "没有找到相关笔记"
			}
			ui.Text(c, tl(emptyMsg)).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
			return
		}

		if isInsPlugin(p) {
			a.pluginInsMasonry(c, p, prefix+"-search-grid", l, l.items, cardW*float32(cols)+pluginPosterGap*float32(cols-1), false)
			a.pluginWaterfallFoot(c, p, prefix+":search", l, func() { a.pluginLoadSearchPage(p, pg, true) })
			return
		}
		if pluginIsWaterfall(p) {
			a.pluginWaterfall(c, p, prefix+"-search-grid", l, cardW*float32(cols)+pluginPosterGap*float32(cols-1))
			a.pluginWaterfallFoot(c, p, prefix+":search", l, func() { a.pluginLoadSearchPage(p, pg, true) })
			return
		}
		a.pluginCardGridWithAspect(c, p, prefix+"-search-grid", l.items, cols, cardW, l.cardAspect)
		a.pluginLoadMoreBtn(c, prefix+":search", &l.auto, len(l.items), l.loading, l.hasMore, l.err, func() { a.pluginLoadSearchPage(p, pg, true) })
	})
}
