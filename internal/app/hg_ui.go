package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
	"douyin/internal/hg"
	"douyin/internal/hub"
)

// hgView renders the full MyHongguo experience: left floating glass dock,
// top bar with brand switcher / back button + search pill, shared top-right
// controls, and the active root or pushed sub-page.
func (a *app) hgView(c *ui.Context) {
	h := a.ensureHG()
	h.trackWaterfall = a.hgTrackWaterfallValue()
	a.hgEnsureActiveLoaded()
	a.hgAutoSyncTick(c)
	a.hgUpdateTick(c, false)

	_, winH := a.roomSize(c)
	ui.Box(c.Key("hg-root")).Fill().Children(func() {
		a.mainVideo.background(c, pal.bg)
		if a.theater && a.hgPlaying() {
			ui.Row(c.Key("hg-theater-row")).Fill().AlignItems(ui.Stretch).Children(func() {
				a.hgPlayerView(c, h, h.top())
			})
			a.hgDock(c, h, winH) // at the left edge (#890)
			return
		}
		a.hgDock(c, h, winH)
		a.topRight(c)
		if h.root == hgRootOrbit && h.top() == nil && !(h.svc == nil && h.err != "") {
			a.hgOrbitView(c, h)
			return
		}
		ui.Row(c.Key("hg-main-row")).Fill().AlignItems(ui.Stretch).Children(func() {
			ui.Column(c.Key("hg-main")).Grow(1).Children(func() {
				a.hgTopBar(c, h)
				ui.Column(c.Key("hg-main-body")).Grow(1).PaddingStart(a.pageLeft()).Children(func() {
					if h.svc == nil && h.err != "" {
						a.hgInitErrorView(c, h)
						return
					}
					if p := h.top(); p != nil {
						switch p.kind {
						case hgPageSearch:
							a.hgSearchView(c, h, p)
						case hgPageDetail:
							a.hgDetailView(c, h, p)
						case hgPagePerson:
							a.hgPersonView(c, h, p)
						case hgPagePlayer:
							a.hgPlayerView(c, h, p)
						}
						return
					}
					switch h.root {
					case hgRootDiscover:
						a.hgDiscoverView(c, h)
					case hgRootRank:
						a.hgRankView(c, h)
					case hgRootFilter:
						a.hgFilterView(c, h)
					case hgRootNew:
						a.hgNewView(c, h)
					case hgRootTrack:
						a.hgTrackView(c, h)
					case hgRootFeed:
						a.hgFeedView(c, h)
					}
				})
			})
		})
		a.renderDockBackToTop(c)
	})
	if hp := h.player; hp != nil && hp.reservation != nil {
		a.hgReservationDialog(c, hp)
	}
	a.hgShareDialog(c, h)
}

func (a *app) hgInitErrorView(c *ui.Context, h *hgApp) {
	ui.Column(c.Key("hg-init-err")).Grow(1).Center().Padding(24).Children(func() {
		a.hgErrorBanner(c, "hg-init", hg.ErrorInfo{
			Kind:            hg.ErrKindOther,
			Message:         "红果服务初始化失败：" + h.err,
			Retryable:       true,
			CanOpenSettings: true,
		}, func() {
			a.reconfigureHG()
			a.hgEnsureActiveLoaded()
		})
	})
}

// hgDock mirrors MyDouyin's floating glass left dock with 5 Hongguo roots.
func (a *app) hgDock(c *ui.Context, h *hgApp, winH float32) {
	type hgDockItem struct {
		key   string
		icon  *ui.SVG
		label string
		root  hgRootKind
	}
	items := []hgDockItem{
		{key: "orbit", icon: iconOrbit, label: "引力场", root: hgRootOrbit},
		{key: "feed", icon: iconShuffle, label: "刷剧", root: hgRootFeed},
		{key: "discover", icon: iconCompass, label: "发现", root: hgRootDiscover},
		{key: "rank", icon: iconTrend, label: "榜单", root: hgRootRank},
		{key: "filter", icon: iconGrid, label: "分类", root: hgRootFilter},
		{key: "new", icon: iconSpark, label: "上新", root: hgRootNew},
		{key: "track", icon: iconDrama, label: "追剧", root: hgRootTrack},
	}

	dock, look := a.dockFrame(c, "hg-dock", winH, len(items)+3, 1) // 历史, 本地收藏, 下载列表 and their divider
	dock.Children(func() {
		if dockRow(c, "hg-dock:hist", iconHistory, "历史", a.hubUI.open && a.hubUI.mode != hubPanelBookmarks, pal.strong, look, "") {
			a.openHubHistory()
		}
		if dockRow(c, "hg-dock:local-fav", iconStar, "本地收藏", a.hubUI.open && a.hubUI.mode == hubPanelBookmarks, pal.strong, look, "") {
			a.openHubBookmarks()
		}
		if dockRow(c, "hg-dock:downloads", iconDownload, "下载列表", a.dl.open, pal.strong, look, "") { // #315
			a.dl.open = true
		}
		ui.Box(c.Key("hg-div-hist")).Height(1).Margin(2, 10).Background(pal.hairline)
		for _, it := range items {
			dot := ""
			if it.root == hgRootTrack && h.updates.unread > 0 {
				dot = fmt.Sprintf("%d 部追剧有更新", h.updates.unread)
			} else if it.root == hgRootTrack && h.res != nil {
				if n := h.res.UnreadOnlineCount(); n > 0 {
					dot = fmt.Sprintf("%d 部预约已上线", n)
				}
			}
			if dockRow(c, "hg-dock:"+it.key, it.icon, it.label, h.root == it.root, pal.strong, look, dot) {
				a.hgSelectRoot(it.root)
			}
		}
	})
}

// hgTopBar matches MyDouyin's topBar geometry: brand switcher or back+title on
// the left, centered search pill in the middle, DragWindow on empty space.
func (a *app) hgTopBar(c *ui.Context, h *hgApp) {
	ui.Row(c.Key("hg-topbar")).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, "hg-top-left", func() {
			if top := h.top(); top != nil {
				if iconButton(c.Key("hg-back"), iconBack, 18, pal.muted, "返回").Clicked() {
					a.hgPop()
				}
				ui.Text(c, tl(top.title)).FontSize(15).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(220)
			} else {
				a.brandSwitcher(c)
			}
		})

		left, fieldW := a.searchField(c)
		field := ui.Row(c.Key("hg-search-field")).Absolute().Top(10).Left(left).Width(fieldW).Height(36).Radius(12).PaddingStart(14).
			AlignItems(ui.Center).Background(pal.searchTint).Shadow(0, 6, 18, -8, pal.searchShadow)
		if c.Focused(h.searchBox) {
			field.Border(1, pal.focusBorder)
		} else {
			field.Border(1, pal.searchBorder)
		}
		field.Children(func() {
			in := ui.TextInputBase(c.Key("hg-search"), &a.query).Bind(&h.searchBox).Grow(1).
				Placeholder(tl("搜索短剧、漫剧、演员…")).FontSize(13.5).Label(tl("搜索"))
			if in.Submitted() {
				a.hgSearch(a.query)
			} else if in.Changed() {
				a.hgSuggest()
			}
			if a.query != "" {
				if iconButton(c.Key("hg-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
					a.query = ""
					a.cancelSuggestions()
					h.sugs, h.sugFor = nil, ""
				}
			}
			ui.Box(c).Width(1).Height(16).Background(pal.hairline)
			if searchButton(c, "hg-go", fieldW).Clicked() {
				a.hgSearch(a.query)
			}
		})
	})
}

// hgSearchList renders the focused search dropdown: Suggest results while
// typing, or Hongguo HotSearch ("猜你想搜" chips + 短剧热搜榜 rows) when empty.
func (a *app) hgSearchList(c *ui.Context) {
	h := a.hg
	if h == nil {
		return
	}
	q := strings.TrimSpace(a.query)
	left, width, top := a.searchDropdownPosition(c, ui.Element{})

	if q != "" {
		var words []string
		if q == h.sugFor {
			words = h.sugs[:min(10, len(h.sugs))]
		}
		if len(words) == 0 && a.hub == nil {
			return
		}
		ui.Column(c.Key("hg-sug-list")).Absolute().Top(top).Left(left).Width(width).Padding(8, 6).Radius(12).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).ZIndex(60).Children(func() {
			for _, w := range words {
				row := ui.Row(c.Key("sug:" + w)).Height(34).PaddingX(10).Gap(10).Radius(8).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(tl(w))
				row.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
						a.query = w
						a.hgSearch(w)
						return true
					}
					return false
				})
				if row.Hovered() {
					row.Background(pal.hover)
				}
				row.Children(func() {
					ui.Icon(c, iconSearch).Size(13, 13).TextColor(pal.faint)
					ui.Text(c, tl(w)).FontSize(13.5).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
			}
			a.hubEverywhereRow(c, q)
		})
		return
	}

	var board *hg.HotBoard
	for i := range h.hot.Boards {
		if len(h.hot.Boards[i].Items) > 0 {
			board = &h.hot.Boards[i]
			break
		}
	}
	history := a.searchHistory(hub.Hongguo)
	hasRecent := len(history.Searches(1)) > 0
	if len(h.hot.Guesses) == 0 && board == nil && !hasRecent {
		return
	}

	ui.Column(c.Key("hg-hot-list")).Absolute().Top(top).Left(left).Width(width).Padding(10, 8).Gap(6).Radius(12).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).ZIndex(60).Children(func() {
		a.hubRecentRows(c, history, func(w string) {
			a.query = w
			a.hgSearch(w)
		})
		if len(h.hot.Guesses) > 0 {
			ui.Text(c, tl("猜你想搜")).FontSize(12).FontWeight(600).TextColor(pal.faint).Margin(0, 8, 2, 8)
			ui.Row(c.Key("hg-hot-guesses")).Wrap().Gap(6).Padding(0, 8, 4, 8).Children(func() {
				for _, g := range h.hot.Guesses[:min(8, len(h.hot.Guesses))] {
					chip := ui.Row(c.Key("guess:"+g)).Height(28).PaddingX(10).Radius(14).AlignItems(ui.Center).
						Background(pal.pillBg).Border(1, pal.pillBorder).Cursor(ui.CursorPointer).Label(tl(g))
					if chip.Hovered() {
						chip.Background(pal.pillHoverBg)
					}
					chip.HandleInput(func(ev ui.InputEvent) bool {
						if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
							a.query = g
							a.hgSearch(g)
							return true
						}
						return false
					})
					chip.Children(func() {
						ui.Text(c, tl(g)).FontSize(12).TextColor(pal.text).SingleLine()
					})
				}
			})
		}
		if board != nil {
			title := hgFirstNonEmpty(board.Name, "短剧热搜榜")
			ui.Text(c, tl(title)).FontSize(12).FontWeight(600).TextColor(pal.faint).Margin(2, 8, 2, 8)
			items := board.Items[:min(10, len(board.Items))]
			for i, it := range items {
				row := ui.Row(c.Key(fmt.Sprintf("hot:%d:%s", i, it.Word))).Height(32).PaddingX(8).Gap(10).Radius(8).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(tl(it.Word))
				if row.Hovered() {
					row.Background(pal.hover)
				}
				row.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
						a.query = it.Word
						a.hgSearch(it.Word)
						return true
					}
					return false
				})
				row.Children(func() {
					color := pal.faint
					switch i {
					case 0:
						color = pal.accent
					case 1, 2:
						color = ui.Hex("#ff9f43")
					}
					ui.Text(c, tl(fmt.Sprint(i+1))).FontSize(12.5).FontWeight(700).TextColor(color).Width(18)
					ui.Text(c, tl(it.Word)).FontSize(13).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if it.Score != "" {
						ui.Text(c, tl(it.Score)).FontSize(11.5).TextColor(pal.faint).SingleLine()
					}
				})
			}
		}
	})
}

func (a *app) hgUnderlineTab(c *ui.Context, key, label string, active bool) bool {
	b := ui.ButtonBase(c.Key(key)).Column().Gap(5).AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	b.Children(func() {
		color, weight := pal.muted, 500
		switch {
		case active:
			color, weight = pal.strong, 700
		case b.Hovered():
			color = pal.text
		}
		ui.Text(c, tl(label)).FontSize(15).FontWeight(weight).TextColor(color).SingleLine()
		bar := ui.Box(c).Width(18).Height(3).Radius(2)
		if active {
			bar.Background(pal.accent)
		}
	})
	return b.Clicked()
}

func (a *app) hgPill(c *ui.Context, key, label string, active bool) bool {
	b := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(12).Radius(14).Center().FocusRing(false).Label(tl(label))
	bg, tc := ui.Transparent, pal.muted
	switch {
	case active:
		bg, tc = pal.accent.Alpha(0.14), pal.accent
		b.Border(1, pal.accent.Alpha(0.4))
	case b.Hovered():
		bg, tc = pal.tabHoverBg, pal.text
		b.Border(1, pal.hairline)
	default:
		b.Border(1, pal.hairline)
	}
	b.Background(bg).Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(onOff(active, 600, 500)).TextColor(tc).SingleLine()
	})
	return b.Clicked()
}

func hgSeasonBaseLabel(sn hg.Season, idx int) string {
	fallback := "该季"
	if idx >= 0 {
		fallback = fmt.Sprintf("第%d季", idx+1)
	}
	return hgFirstNonEmpty(sn.Label, sn.Title, fallback)
}

func hgSeasonPillLabel(sn hg.Season, idx int) string {
	base := hgSeasonBaseLabel(sn, idx)
	if sn.IsUpcoming() {
		if st := sn.DisplayStatus(); st != "" {
			return base + " · " + st
		}
	}
	return base
}

func hgEmptyEpisodesNotice(s hg.Series, multiSeason bool) string {
	if s.IsUpcoming() {
		subject := "该剧"
		if multiSeason {
			subject = "该季"
		}
		if st := s.DisplayStatus(); st != "" && st != "暂未上线" && st != "待上线" {
			return fmt.Sprintf("%s暂未上线（%s），上线后即可观看", subject, st)
		}
		return subject + "暂未上线，上线后即可观看"
	}
	return "暂无可播放剧集"
}

func (a *app) hgSeasonPill(c *ui.Context, key, label string, active, upcoming bool) bool {
	if !upcoming || active {
		return a.hgPill(c, key, label, active)
	}
	b := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(12).Radius(14).Center().FocusRing(false).Label(tl(label))
	bg, tc := pal.well, pal.faint
	if b.Hovered() {
		bg, tc = pal.tabHoverBg, pal.muted
	}
	b.Background(bg).Border(1, pal.hairline).Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(tc).SingleLine()
	})
	return b.Clicked()
}

func (a *app) hgErrorBanner(c *ui.Context, key string, info hg.ErrorInfo, onRetry func()) {
	if info.Kind == hg.ErrKindNone {
		return
	}
	msg := info.Message
	if info.CanInstallCodec {
		msg = a.hevcFixMessage(info.Message, info.Code)
	}
	ui.Row(c.Key("hg-err:"+key)).Padding(14, 16).Gap(12).Radius(12).AlignItems(ui.Center).
		Background(pal.raised).Border(1, pal.accent.Alpha(0.32)).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(msg)).FontSize(13).TextColor(pal.text).MaxLines(3)
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if info.CanInstallCodec {
				a.hevcFixButtons(c, key, info, onRetry)
			}
			if ui.Button(c.Key("retry:"+key), tl("重试")).Clicked() && onRetry != nil {
				onRetry()
			}
			if info.CanResetDevice {
				b := ui.Button(c.Key("reset:"+key), tl(onOff(a.hgResetBusy, "重置中…", "重置匿名设备")))
				if a.hgResetBusy {
					b.Disabled(true)
				} else if b.Clicked() {
					a.resetHGDevice()
				}
			}
			if info.CanOpenSettings {
				if ui.Button(c.Key("settings:"+key), tl("红果设置")).Clicked() {
					a.settingsOpen = true
				}
			}
		})
	})
}

func (a *app) hgDiscoverView(c *ui.Context, h *hgApp) {
	ui.Row(c.Key("hg-disc-tabs")).Height(42).PaddingX(24).Gap(24).AlignItems(ui.Center).Children(func() {
		for _, ch := range hgDiscoverChannels {
			if a.hgUnderlineTab(c, "disc:"+ch, ch, h.discChannel == ch) {
				a.hgSelectDiscoverChannel(ch)
			}
		}
	})
	l := h.discoverList(h.discChannel)
	a.hgSeriesGrid(c, h, "disc:"+h.discChannel, l, "暂无推荐内容", func() {
		a.hgLoadDiscover(h.discChannel, false)
	}, func() {
		a.hgLoadDiscover(h.discChannel, len(l.items) == 0)
	})
	a.hgPrefetchDiscover(h, h.discChannel)
}

func (a *app) hgRankView(c *ui.Context, h *hgApp) {
	if len(h.rankContents) > 0 {
		ui.ScrollHorizontal(c.Key("hg-rank-contents")).Height(40+barGutter).Padding(0, 24, barGutter, 24).Gap(22).AlignItems(ui.Center).Children(func() {
			for _, rc := range h.rankContents {
				if a.hgUnderlineTab(c, "rc:"+rc.ID, rc.Name, rc.ID == h.rankContent) {
					a.hgSelectRankContent(rc)
				}
			}
		})
	}
	if boards := h.activeRankBoards(); len(boards) > 0 {
		ui.ScrollHorizontal(c.Key("hg-rank-boards")).Height(34+barGutter).Padding(0, 24, barGutter, 24).Gap(8).AlignItems(ui.Center).Children(func() {
			for _, rb := range boards {
				if a.hgPill(c, "rb:"+rb.ID, rb.Name, rb.ID == h.rankBoard) {
					a.hgSelectRankBoard(rb.ID)
				}
			}
		})
	}

	nItems := len(h.rankItems)
	totalRows := nItems + 1
	h.rankList.KeepOffset = true
	h.rankList.Key = func(row int) any {
		if row == nItems {
			return "foot"
		}
		if k := rankItemKey(h.rankItems[row]); k != "" {
			return k
		}
		return row
	}
	a.registerBackToTopList(&h.rankList)
	ui.List(c.Key("hg-rank-list:"+h.rankContent+":"+h.rankBoard), &h.rankList, totalRows, func(row int) {
		if row >= nItems-3 && h.rankHasMore && !h.rankLoading && h.rankErr.Kind == hg.ErrKindNone {
			a.hgLoadRank(false)
		}
		if row == nItems {
			ui.Column(c.Key("rank-foot")).Padding(16, 24, 32, 24).AlignItems(ui.Center).Children(func() {
				if h.rankErr.Kind != hg.ErrKindNone {
					a.hgErrorBanner(c, "rank", h.rankErr, func() {
						a.hgLoadRank(len(h.rankItems) == 0)
					})
					return
				}
				text := ""
				switch {
				case h.rankLoading:
					text = "载入中…"
				case h.rankLoaded && nItems == 0:
					text = "暂无榜单数据"
				case h.rankLoaded && !h.rankHasMore:
					text = "没有更多了"
				}
				if text != "" {
					ui.Text(c, tl(text)).FontSize(12.5).TextColor(pal.faint)
				}
			})
			return
		}
		it := h.rankItems[row]
		a.hgRankRow(c, h, row, it)
	}).Grow(1).Padding(4, 0, 0, 0)
}

func (a *app) hgRankRow(c *ui.Context, h *hgApp, idx int, it hg.RankItem) {
	isActor := it.UserID != "" && it.SeriesID == ""
	pos := it.Position
	if pos <= 0 {
		pos = idx + 1
	}
	title := hgFirstNonEmpty(it.Title, it.Actor)
	ui.Box(c).Padding(4, 24+barGutter, 4, 24).Children(func() {
		b := ui.ButtonBase(c.Key(fmt.Sprintf("rank-row:%d", idx))).Row().FillWidth().Padding(10, 14).Gap(14).Radius(12).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(title))
		if !isActor {
			a.coverMenu(b, h.img, it.CoverURL, platformHongguo, title, it.SeriesID)
		}
		bg := pal.raised
		if b.Hovered() {
			bg = pal.hover
		}
		b.Background(bg).Border(1, onOff(b.Hovered(), pal.cardHoverBd, pal.hairline))
		b.Children(func() {
			rankColor := pal.muted
			switch pos {
			case 1:
				rankColor = pal.accent
			case 2, 3:
				rankColor = ui.Hex("#ff9f43")
			}
			ui.Box(c).Width(32).Center().Children(func() {
				ui.Text(c, fmt.Sprintf("#%d", pos)).FontSize(16).FontWeight(800).TextColor(rankColor).SingleLine()
			})
			if isActor {
				a.hgAvatar(c, h, hgFirstNonEmpty(it.AvatarURL, it.CoverURL), title, 52)
			} else {
				ui.Box(c).Size(54, 72).Radius(8).Clip().Background(pal.well).Children(func() {
					if bmp := h.img.getSized(it.CoverURL, thumbEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
					}
				})
			}
			ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl(title)).FontSize(14.5).FontWeight(600).TextColor(onOff(b.Hovered(), pal.strong, pal.text)).SingleLine().Shrink(1).MinWidth(0)
					if isActor {
						ui.Row(c).Height(20).PaddingX(7).Radius(6).AlignItems(ui.Center).Background(pal.pillBg).Border(1, pal.pillBorder).Children(func() {
							ui.Text(c, tl("演员")).FontSize(11).TextColor(pal.muted).SingleLine()
						})
					} else if it.EpisodeCount > 0 {
						ui.Text(c, tl(fmt.Sprintf("全%d集", it.EpisodeCount))).FontSize(12).TextColor(pal.muted).SingleLine()
					}
				})
				if it.Actor != "" && !isActor {
					ui.Text(c, tl("主演："+it.Actor)).FontSize(12).TextColor(pal.muted).SingleLine()
				}
				if it.Intro != "" {
					ui.Text(c, tl(it.Intro)).FontSize(12).TextColor(pal.faint).MaxLines(2)
				}
			})
			if it.Score != "" {
				ui.Row(c).Height(26).PaddingX(10).Radius(13).AlignItems(ui.Center).Background(pal.accent.Alpha(0.12)).Children(func() {
					ui.Text(c, tl(it.Score)).FontSize(12).FontWeight(600).TextColor(pal.accent).SingleLine()
				})
			}
		})
		if b.Clicked() {
			if isActor {
				a.hgOpenPerson(it.UserID, title, hgFirstNonEmpty(it.AvatarURL, it.CoverURL))
			} else if it.SeriesID != "" {
				a.hgOpenDetail(hg.Series{
					ID:           it.SeriesID,
					Title:        it.Title,
					CoverURL:     it.CoverURL,
					Score:        it.Score,
					Abstract:     it.Intro,
					EpisodeCount: it.EpisodeCount,
				})
			}
		}
	})
}

func (a *app) hgFilterView(c *ui.Context, h *hgApp) {
	if h.filterPanelErr.Kind != hg.ErrKindNone {
		ui.Column(c.Key("hg-filter-panel-err")).Padding(12, 24).Children(func() {
			a.hgErrorBanner(c, "filter-panel", h.filterPanelErr, func() {
				a.hgLoadFilterPanel(h.filterGenre)
			})
		})
	} else if len(h.filterRows) > 0 {
		ui.Column(c.Key("hg-filter-panel")).Padding(4, 24, 6, 24).Gap(6).Children(func() {
			// 收起 folds the rows to one of what is picked, the grid taking
			// their room; 展开, in the same place, or a pick, unfolds them (#155).
			fold := func() {
				b := ui.ButtonBase(c.Key("hg-filter-fold")).Row().Height(28).PaddingX(10).Gap(3).Radius(14).Margin(0, 0, barGutter, 0).
					AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(h.filterFolded, "展开筛选", "收起筛选")))
				color := onOff(b.Hovered(), pal.text, pal.muted)
				b.Children(func() {
					ui.Text(c, tl(onOff(h.filterFolded, "展开", "收起"))).FontSize(12.5).TextColor(color).SingleLine()
					ui.Icon(c, iconChevronDown).Size(14, 14).TextColor(color).AnimatePose(ui.Pose{Rotate: onOff(h.filterFolded, float32(0), 180)}, ui.Snappy)
				})
				if b.Clicked() {
					h.filterFolded = !h.filterFolded
				}
			}
			pills := func(key string, fill func()) {
				ui.ScrollHorizontal(c.Key(key)).Grow(1).Height(30+barGutter).Padding(0, 0, barGutter, 0).Gap(6).AlignItems(ui.Center).Children(fill)
			}
			if h.filterFolded {
				ui.Row(c.Key("frow:folded")).Gap(10).AlignItems(ui.Center).Children(func() {
					pills("fopts:folded", func() {
						for _, name := range hgFilterPicks(h) {
							if a.hgPill(c, "fpick:"+name, name, true) {
								h.filterFolded = false
							}
						}
					})
					fold()
				})
				return
			}
			first := true
			for _, row := range h.filterRows {
				if len(row.Options) == 0 {
					continue
				}
				selectedVal := h.filterSelected[row.Key]
				ui.Row(c.Key("frow:" + row.Key)).Gap(10).AlignItems(ui.Center).Children(func() {
					// No name before the row: its first pill, 全部主题, names it (#55).
					pills("fopts:"+row.Key, func() {
						for _, opt := range row.Options {
							on := opt.Value == selectedVal
							if a.hgPill(c, "fopt:"+row.Key+":"+opt.Value+":"+opt.Name, opt.Name, on) {
								a.hgSelectFilterOption(row.Key, opt.Value)
							}
						}
					})
					if first {
						fold()
					}
				})
				first = false
			}
		})
	}
	l := h.filterResult
	a.hgSeriesGrid(c, h, "filter", l, "当前筛选条件下暂无剧集", func() {
		a.hgLoadFilterResults(false)
	}, func() {
		a.hgLoadFilterResults(len(l.items) == 0)
	})
}

// hgFilterPicks names what the filter rows have picked other than each row's
// first, 全部 option, or 全部短剧 when nothing is.
func hgFilterPicks(h *hgApp) []string {
	var names []string
	for _, row := range h.filterRows {
		sel, ok := h.filterSelected[row.Key]
		if !ok || len(row.Options) == 0 || sel == row.Options[0].Value {
			continue
		}
		for _, opt := range row.Options {
			if opt.Value == sel {
				names = append(names, opt.Name)
				break
			}
		}
	}
	if len(names) == 0 {
		return []string{"全部短剧"}
	}
	return names
}

func (a *app) hgNewView(c *ui.Context, h *hgApp) {
	if len(h.newDays) > 0 {
		ui.ScrollHorizontal(c.Key("hg-new-days")).Height(36+barGutter).Padding(4, 24, barGutter, 24).Gap(8).AlignItems(ui.Center).Children(func() {
			for _, d := range h.newDays {
				label := hgFirstNonEmpty(d.Label, d.Date)
				on := d.Date == h.newDate
				if a.hgPill(c, "day:"+d.Date, label, on) {
					a.hgSelectNewDate(d.Date)
				}
			}
		})
	}
	a.hgNewKindFilterBar(c, h)
	l := a.hgBuildFilteredNewList(h)
	a.hgSeriesGrid(c, h, a.hgNewGridKey(h), l, h.newFilter.kind.emptyText(), func() {
		a.hgLoadNewReleases(false)
	}, func() {
		a.hgLoadNewReleases(len(h.newResult.items) == 0)
	})
}

type hgTrackVersion struct {
	local, cloud   uint64
	account        int
	signedIn       bool
	fqRev          uint64
	fqSourceFilter int
	fqSignedIn     bool
}

// hgTrackCache holds 追剧's merged lists, each split under its pills and folded
// into multi-season series groups (#509).
type hgTrackCache struct {
	initialized         bool
	watch, reservations hgTrackVersion
	favs                [4][]hgTrackEntry
	recent              [3][]hgTrackEntry
	favGroups           [4][]hgSeasonGroup[hgTrackEntry]
	recentGroups        [3][]hgSeasonGroup[hgTrackEntry]
	favHasFanqie        bool
	favSourceCounts     [3]int
	resv                [3][]hgReservation
	upcoming            []hgParsedSeason // reservations still to come, for 已追剧 (#978)
	resvGroups          [3][]hgSeasonGroup[hgReservation]
	unread              int
}

// hgWatchedSummary counts finished dramas/seasons and their total episodes
// from the already-filtered 已看完 slice so the header matches the 已看完 pill (#1238),
// deduplicating by SeriesID so the same season is never counted twice (#1277).
func hgWatchedSummary(done []hgTrackEntry) (dramas, episodes int) {
	seen := make(map[string]struct{}, len(done))
	for _, e := range done {
		if e.SeriesID != "" {
			if _, dup := seen[e.SeriesID]; dup {
				continue
			}
			seen[e.SeriesID] = struct{}{}
		}
		dramas++
		if n := max(e.EpisodeCount, e.EpisodeIndex); n > 0 {
			episodes += n
		}
	}
	return dramas, episodes
}

// hgEnrichRecentEntries fills missing metadata (EpisodeCount when 0, AlbumID,
// Title, CoverURL, ContentType, and update drama info) on 最近观看 rows from
// 我的追剧, update snapshots, and detail cache so a drama whose cloud history
// row omitted episode_cnt or album_id evaluates hgSeriesDone and multi-season
// grouping consistently with 我的追剧 (#1277).
func hgEnrichRecentEntries(seen, allFavs []hgTrackEntry, updates map[string]hgTrackSnapshot, details map[string]*hgDetailCacheEntry) {
	favByID := make(map[string]hgTrackEntry, len(allFavs))
	for _, f := range allFavs {
		if f.SeriesID != "" {
			favByID[f.SeriesID] = f
		}
	}
	for i := range seen {
		e := &seen[i]
		if fav, ok := favByID[e.SeriesID]; ok {
			e.fill(fav.series())
			e.EpisodeCount = max(e.EpisodeCount, fav.EpisodeCount)
		}
		if s, ok := updates[e.SeriesID]; ok {
			e.drama = s.Drama
			e.EpisodeCount = max(e.EpisodeCount, s.LatestEpisodes)
		}
		if d := details[e.SeriesID]; d != nil {
			e.fill(d.series)
			e.EpisodeCount = max(e.EpisodeCount, d.series.EpisodeCount, len(d.episodes))
		}
	}
}

func hgWatchedSummaryText(done []hgTrackEntry) string {
	dramas, episodes := hgWatchedSummary(done)
	return fmt.Sprintf("已看完：%d 部，共 %d 集", dramas, episodes)
}

// hgSplitPills draws the available filters with their counts.
func hgSplitPills[T any](a *app, c *ui.Context, key string, names []string, split [][]T, picked int) int {
	for i, items := range split {
		if a.hgPill(c, fmt.Sprintf("%s:%d", key, i), fmt.Sprintf("%s (%d)", names[i], len(items)), i == picked) {
			picked = i
		}
	}
	return picked
}

func (a *app) hgTrackView(c *ui.Context, h *hgApp) {
	cache, auth := &h.trackCache, &h.auth
	fqFavs := a.hgFanqieVideoFavorites()
	var fqRev uint64
	var fqSignedIn, fqSyncing bool
	if a.fq != nil {
		fqRev = a.fq.videoRev
		fqSignedIn = a.fq.authStatus.Authenticated && !a.fq.authStatus.Expired
		fqSyncing = a.fq.shelfSync.syncing
	}
	watch := hgTrackVersion{
		local:          h.trackRev,
		cloud:          auth.trackRev,
		account:        auth.gen,
		signedIn:       auth.signedIn,
		fqRev:          fqRev,
		fqSourceFilter: h.trackSourceFilter,
		fqSignedIn:     fqSignedIn,
	}
	if !cache.initialized || cache.watch != watch {
		allFavs := hgMergedFavoritesWithFanqie(h, fqFavs)
		for i, e := range allFavs {
			s := h.updates.byID[e.SeriesID]
			allFavs[i].EpisodeCount = max(e.EpisodeCount, s.LatestEpisodes)
			allFavs[i].update = s.badge()
			allFavs[i].drama = s.Drama
			if d := h.detailCache[e.SeriesID]; d != nil {
				allFavs[i].fill(d.series)
				allFavs[i].EpisodeCount = max(allFavs[i].EpisodeCount, d.series.EpisodeCount, len(d.episodes))
			}
		}
		var counts [3]int
		counts[hgFavSourceAll] = len(allFavs)
		for _, e := range allFavs {
			if e.InHongguo() {
				counts[hgFavSourceHongguo]++
			}
			if e.InFanqie {
				counts[hgFavSourceFanqie]++
			}
		}
		cache.favSourceCounts = counts
		cache.favHasFanqie = counts[hgFavSourceFanqie] > 0
		if !cache.favHasFanqie {
			h.trackSourceFilter = hgFavSourceAll
			watch.fqSourceFilter = hgFavSourceAll
		}
		cache.favs, cache.favGroups = hgSplitTrack(hgFilterFavoritesBySource(allFavs, h.trackSourceFilter))
		cache.favGroups[0] = hgOrderTrackUnwatchedFirst(cache.favGroups[0])
		seen := hgMergedHistory(h)
		hgEnrichRecentEntries(seen, allFavs, h.updates.byID, h.detailCache)
		recent, recentGroups := hgSplitTrack(seen)
		copy(cache.recent[:], recent[:])
		copy(cache.recentGroups[:], recentGroups[:])
		cache.watch = watch
	}
	reservations := hgTrackVersion{local: h.resRev, cloud: auth.resRev, account: auth.gen, signedIn: auth.signedIn}
	if !cache.initialized || cache.reservations != reservations {
		cache.resv = hgSplit(hgMergedReservations(h), func(r hgReservation) bool { return r.Online })
		for i := range 3 {
			cache.resvGroups[i] = hgGroupReservations(cache.resv[i])
		}
		cache.unread = 0
		if h.res != nil {
			cache.unread = h.res.UnreadOnlineCount()
		}
		cache.upcoming = hgUpcomingSeasons(cache.resv[0])
		cache.reservations = reservations
	}
	cache.initialized = true
	favTotal := cache.favSourceCounts[hgFavSourceAll]
	recent := cache.recent[0]
	label := func(name string, n int) string {
		if n > 0 {
			return fmt.Sprintf("%s (%d)", name, n)
		}
		return name
	}
	resLabel := label("我的预约", len(cache.resv[0]))
	if cache.unread > 0 {
		resLabel = fmt.Sprintf("我的预约 · %d 部上线", cache.unread)
	}

	tab := h.trackTab
	if !h.trackPicked && favTotal == 0 && len(recent) > 0 {
		tab = 1
	}
	au := &h.auth
	ui.Row(c.Key("hg-track-tabs")).Height(42).Padding(0, 24+barGutter, 0, 24).Gap(24).AlignItems(ui.Center).Children(func() {
		ui.Row(c.Key("hg-fav-tab")).Gap(5).AlignItems(ui.Center).Children(func() {
			if a.hgUnderlineTab(c, "track-fav", label("我的追剧", favTotal), tab == 0) {
				tab, h.trackTab, h.trackPicked = 0, 0, true
				h.trackList = ui.ListState{}
				h.trackWaterfallList = ui.ListState{}
			}
			if n := h.updates.unread; n > 0 {
				ui.Box(c.Key("hg-fav-dot")).Size(8, 8).Radius(4).Background(ui.Hex("#dc3348")).Label(tl(fmt.Sprintf("%d 部追剧有更新", n)))
			}
		})
		if a.hgUnderlineTab(c, "track-recent", label("最近观看", len(recent)), tab == 1) {
			tab, h.trackTab, h.trackPicked = 1, 1, true
			h.trackList = ui.ListState{}
			h.trackWaterfallList = ui.ListState{}
		}
		if a.hgUnderlineTab(c, "track-res", resLabel, tab == 2) {
			tab, h.trackTab, h.trackPicked = 2, 2, true
			h.resWaterfallList = ui.ListState{}
		}
		hgSignedIn := au.api != nil && au.signedIn
		ui.Spacer(c)
		a.hgBackupButtons(c, h)
		if !hgSignedIn && !fqSignedIn {
			return
		}
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			busy := (hgSignedIn && (au.histLoading || au.favLoading || au.resvLoading)) || fqSyncing
			fqErr := ""
			if a.fq != nil {
				fqErr = a.fq.shelfSync.err
			}
			if msg := hgFirstNonEmpty(au.histErr, au.favErr, au.resvErr, fqErr); msg != "" && !busy {
				ui.Text(c, tl("同步失败："+msg)).FontSize(12).TextColor(ui.Hex("#ff9f43")).SingleLine().MaxWidth(260)
			}
			if busy {
				ui.Text(c, tl("同步中…")).FontSize(12).TextColor(pal.muted).SingleLine()
			}
			if ui.Button(c.Key("hg-cloud-refresh"), tl("刷新")).Disabled(busy).Clicked() {
				if hgSignedIn {
					a.hgRefreshCloud()
					if h.res != nil && len(h.res.Upcoming()) > 0 {
						a.hgCheckReleases(false)
					}
				}
				if fqSignedIn {
					a.fqSyncCloudShelf(true)
				}
			}
		})
	})
	if tab == 2 {
		a.hgReservationsView(c, h, cache.resv, cache.resvGroups)
		return
	}

	split := cache.favs[:]
	groupSplit := cache.favGroups[:]
	emptyText := "还没有追剧收藏，在剧集详情页点击「追剧」即可加入"
	if tab == 1 {
		if h.trackFilter == hgTrackUpdated {
			h.trackFilter = 0
		}
		split = cache.recent[:]
		groupSplit = cache.recentGroups[:]
		emptyText = "暂无观看历史"
	}
	showSource := tab == 0 && cache.favHasFanqie
	ui.Row(c.Key("hg-track-filter")).Height(36).Padding(2, 24+barGutter, 2, 24).Gap(8).AlignItems(ui.Center).Children(func() {
		if len(split[0]) > 0 {
			if f := hgSplitPills(a, c, "hg-track-filter", hgWatchPills, split, h.trackFilter); f != h.trackFilter {
				h.trackFilter = f
				h.trackList = ui.ListState{}
				h.trackWaterfallList = ui.ListState{}
			}
			ui.Text(c, tl(hgWatchedSummaryText(split[2]))).FontSize(12.5).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0).PaddingX(4)
		} else {
			ui.Spacer(c)
		}
		if tab == 0 && favTotal > 0 {
			if ui.Button(c.Key("hg-track-check"), tl(onOff(h.updates.busy, "检查中…", "检查更新"))).Disabled(h.updates.busy).Clicked() {
				a.hgUpdateTick(c, true)
			}
		}
		a.hgTrackLayoutToggle(c, h)
	})
	if showSource {
		ui.Row(c.Key("hg-track-source-filter")).Height(34).Padding(0, 24+barGutter, 4, 24).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("来源")).FontSize(12).TextColor(pal.muted).SingleLine()
			for i, name := range hgFavSourcePills {
				pillLabel := fmt.Sprintf("%s (%d)", name, cache.favSourceCounts[i])
				if a.hgPill(c, fmt.Sprintf("hg-track-source:%d", i), pillLabel, i == h.trackSourceFilter) {
					if h.trackSourceFilter != i {
						h.trackSourceFilter = i
						h.trackList = ui.ListState{}
						h.trackWaterfallList = ui.ListState{}
					}
				}
			}
		})
	}
	if h.trackFilter == hgTrackUpdated && len(split[0]) > 0 {
		emptyText = "暂无追剧更新"
	} else if len(split[0]) > 0 {
		emptyText = onOff(h.trackFilter == 1, "没有未看完的剧集", "还没有看完的剧集")
	} else if au.signedIn && (au.favLoading || au.histLoading) {
		emptyText = "正在同步红果账号…"
	} else if tab == 0 && fqSyncing {
		emptyText = "正在同步番茄漫剧收藏…"
	}
	groups := groupSplit[h.trackFilter]
	if len(groups) == 0 {
		ui.Column(c.Key("hg-track-empty")).Grow(1).Center().Padding(24).Gap(8).Children(func() {
			ui.Icon(c, iconDrama).Size(36, 36).TextColor(pal.faint)
			ui.Text(c, tl(emptyText)).FontSize(13.5).TextColor(pal.muted)
		})
		return
	}

	if a.hgTrackWaterfallValue() {
		a.hgTrackWaterfallView(c, h, tab, groups, showSource)
		return
	}

	// A series followed or synced comes in above the cards shown: keep the
	// offset, so it shows, rather than the card at the top (#841).
	h.trackList.KeepOffset = true
	h.trackList.Key = func(row int) any {
		if row < len(groups) {
			g := groups[row]
			return fmt.Sprintf("%d:%s:%t", tab, g.Key, h.isTrackGroupExpanded(tab, g.Key))
		}
		return row
	}
	a.registerBackToTopList(&h.trackList)
	ui.List(c.Key(fmt.Sprintf("hg-track-list:%d:%d:%d", tab, h.trackSourceFilter, h.trackFilter)), &h.trackList, len(groups), func(row int) {
		g := groups[row]
		if g.MultiSeason() {
			a.hgTrackGroupListCard(c, h, tab, g, showSource)
			return
		}
		e := g.Primary.Item
		s := e.series()
		onlyHere := au.signedIn && e.InLocal && !e.InCloud
		meta := func() {
			hgUpdateBadge(c, e)
			if tab == 0 {
				if badge, tone := hgFavSourceBadge(e, showSource); badge != "" {
					hgTag(c, badge, tone)
				}
			}
			hgTag(c, hgTrackProgressText(tab, e), pal.accent)
			if e.EpisodeCount > 0 {
				ui.Text(c, tl(fmt.Sprintf("共%d集", e.EpisodeCount))).FontSize(12).TextColor(pal.muted).SingleLine()
			}
			if onlyHere {
				hgTag(c, "仅本机", pal.muted)
			}
		}
		actions := func() {
			if st := h.trackStatus(g); ui.Button(c.Key("track-watch:"+s.ID), tl(st.label())).Clicked() {
				a.hgTrackOpen(st, g)
			}
			switch {
			case tab == 0:
				if e.FanqieOnly() {
					if ui.Button(c.Key("track-add-hg:"+s.ID), tl("加入红果追剧")).Clicked() {
						a.hgSetFavorite(s, true)
					}
				} else {
					if onlyHere && ui.Button(c.Key("track-sync:"+s.ID), tl("同步到账号")).Clicked() {
						a.hgSyncFavorite(s, true)
					}
					if ui.Button(c.Key("track-unfav:"+s.ID), tl("取消追剧")).Clicked() {
						a.hgSetFavorite(s, false)
					}
				}
			default:
				if onlyHere && e.EpisodeIndex > 0 && ui.Button(c.Key("track-sync-hist:"+s.ID), tl("同步到账号")).Disabled(au.histSyncBusy[s.ID]).Clicked() {
					a.hgSyncLocalHistory(e)
				}
				if ui.Button(c.Key("track-del:"+s.ID), tl("删除记录")).Clicked() {
					a.hgRemoveHistory(s.ID, e.InCloud)
				}
			}
		}
		a.hgListCard(c, h, "track", s, s.Title, func() { a.hgOpenTrackCard(tab, e) }, meta, e.UpdatedAt, actions)
	}).Grow(1).Padding(4, 0, 12, 0)
}

func (a *app) hgOpenTrackCard(tab int, e hgTrackEntry) {
	if tab == 0 {
		e = e.resumeEntry()
	}
	if tab == 0 && e.EpisodeIndex > 0 {
		a.hgOpenPlayer(e.series(), nil, 0)
		return
	}
	a.hgOpenDetail(e.series())
}

func (a *app) hgListCard(c *ui.Context, h *hgApp, key string, s hg.Series, title string, open func(), meta func(), when time.Time, actions func()) {
	openable := open != nil
	ui.Box(c).Padding(5, 24+barGutter, 5, 24).Children(func() {
		ui.Row(c.Key(key+"-item:"+s.ID)).FillWidth().Padding(12, 14).Gap(14).Radius(12).
			AlignItems(ui.Center).Background(pal.raised).Border(1, pal.hairline).Children(func() {
			title = hgFirstNonEmpty(title, "未命名剧集")
			openBtn := ui.ButtonBase(c.Key(key + "-open:" + s.ID)).Row().Grow(1).Shrink(1).MinWidth(0).Gap(14).
				AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(title)).Disabled(!openable)
			var openInTab func(bool)
			if a.browser.on && openable && s.ID != "" {
				openInTab = func(bg bool) { a.browserOpenHGSeriesTab(s, bg) }
			}
			a.browserCardWithCoverMenu(openBtn, h.img, s.CoverURL, platformHongguo, title, s.ID, openInTab)
			openBtn.Children(func() {
				ui.Box(c).Size(56, 76).Radius(8).Clip().Background(pal.well).Children(func() {
					if bmp := h.img.getSized(s.CoverURL, thumbEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
					}
				})
				ui.Column(c).Gap(6).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tl(title)).FontSize(14.5).FontWeight(600).
						TextColor(onOff(openable && openBtn.Hovered(), pal.strong, pal.text)).SingleLine()
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(meta)
					if when := ago(when, time.Now()); when != "" {
						ui.Text(c, tl(when)).FontSize(11.5).TextColor(pal.faint).SingleLine()
					}
				})
			})
			if openable && openBtn.Clicked() && !a.browserHandleCardClick(openBtn, openInTab) {
				open()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(actions)
		})
	})
}

// hgTag is a small rounded label in tone, as wide as its text.
func hgTag(c *ui.Context, text string, tone ui.Color) {
	ui.Row(c).Height(22).PaddingX(8).Radius(11).AlignItems(ui.Center).Background(tone.Alpha(0.12)).Label(tl(text)).Children(func() {
		ui.Text(c, tl(text)).FontSize(11.5).FontWeight(600).TextColor(tone).SingleLine()
	})
}

func (a *app) hgSearchView(c *ui.Context, h *hgApp, p *hgPage) {
	s := p.search
	ui.Row(c.Key("hg-search-filters")).Height(40).PaddingX(24).Gap(8).AlignItems(ui.Center).Children(func() {
		for _, f := range hgSearchFilters {
			if a.hgPill(c, "sf:"+f.label, f.label, s.filter == f.value) {
				a.hgSetSearchFilter(p, f.value)
			}
		}
	})
	load := func() { a.hgLoadSearch(p) }
	a.hgSeriesGrid(c, h, "search:"+s.query+":"+string(s.filter), s.active(), "没有找到相关短剧或漫剧", load, load)
}

// hgSeriesTags is s's category, then its tags, each once.
func hgSeriesTags(s hg.Series) []string {
	var out []string
	for _, tag := range append([]string{s.Category}, s.Tags...) {
		if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}

// hgSoftTag is a tag of the series' detail: a grey pill.
func hgSoftTag(c *ui.Context, tag string) {
	ui.Row(c).Height(24).PaddingX(9).Radius(12).AlignItems(ui.Center).Background(pal.hover).Children(func() {
		ui.Text(c, tl(tag)).FontSize(11.5).TextColor(pal.muted).SingleLine()
	})
}

// hgInfoDrawerBody is the player drawer's 简介 (#356, #423): the 基本信息 of
// Hongguo's detail page (score, 追剧 count, episodes, synopsis, tags, cast)
// followed inline by the source novel, same-novel adaptations, and related
// motion-comic / drama recommendations.
func (a *app) hgInfoDrawerBody(c *ui.Context, h *hgApp, hp *hgPlayer) {
	s := hp.series
	if !hp.relatedLoaded && !hp.relatedLoading {
		a.hgLoadPlayerRelated(hp)
	}
	ui.Scroll(c.Key("hg-drawer-info:"+s.ID)).Grow(1).Padding(14, hgDrawerPadX, 16, hgDrawerPadX).Gap(14).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			stat := func(value, label string) {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(10, 6).Gap(3).Radius(10).AlignItems(ui.Center).Background(pal.well).Children(func() {
					ui.Text(c, tl(value)).FontSize(15).FontWeight(700).TextColor(pal.strong).SingleLine()
					ui.Text(c, tl(label)).FontSize(11.5).TextColor(pal.muted).SingleLine()
				})
			}
			stat(hgFirstNonEmpty(s.Score, "暂无"), "评分")
			stat(onOff(s.FollowCount > 0, biliCount(s.FollowCount), "—"), "追剧")
			stat(hgFirstNonEmpty(s.DisplayStatus(), "—"), "集数")
		})
		ui.Text(c, tl("基本信息")).FontSize(14).FontWeight(700).TextColor(pal.strong)
		ui.Text(c, tl(hgFirstNonEmpty(strings.TrimSpace(s.Abstract), "暂无简介"))).FontSize(13).LineHeight(cmLineHeight).TextColor(onOff(s.Abstract != "", pal.text, pal.faint))
		if tags := hgSeriesTags(s); len(tags) > 0 {
			ui.Row(c).Wrap().Gap(6).Children(func() {
				for _, tag := range tags {
					hgSoftTag(c, tag)
				}
			})
		}
		if len(s.Actors) > 0 {
			ui.Text(c, tl("主演："+strings.Join(s.Actors, "、"))).FontSize(12.5).TextColor(pal.muted)
		}
		a.hgInfoAuthorSection(c, h, hp)
		a.hgInfoRelatedSection(c, h, hp)
	})
}

func (a *app) hgReservationButton(c *ui.Context, key string, s hg.Series, season string) {
	localRes := a.hgLocalReserved(s.ID)
	cloudRes := a.hgCloudReserved(s.ID)
	reserved := localRes || cloudRes
	busy := a.hg.auth.reserveBusy[s.ID]
	label := "预约上线提醒"
	switch {
	case busy:
		label = "预约中…"
	case localRes:
		label = "已预约"
	case cloudRes:
		label = "已预约 · 开启本机提醒"
	}
	rb := ui.ButtonBase(c.Key(key)).Height(38).PaddingX(20).Gap(8).Radius(10).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Disabled(busy)
	if reserved {
		rb.Background(pal.accent.Alpha(0.12)).Border(1, pal.accent.Alpha(0.4))
	} else {
		rb.Background(onOff(rb.Hovered(), pal.accent.Alpha(0.9), pal.accent))
	}
	rb.Children(func() {
		ui.Icon(c, onOff(reserved, iconCheck, iconBell)).Size(14, 14).TextColor(onOff(reserved, pal.accent, white))
		ui.Text(c, tl(label)).FontSize(13.5).FontWeight(700).TextColor(onOff(reserved, pal.accent, white)).SingleLine()
	})
	if rb.Clicked() {
		a.hgToggleReservation(s, season)
	}
}

func (a *app) hgDetailView(c *ui.Context, h *hgApp, p *hgPage) {
	s := p.series
	var (
		histEntry hg.WatchEntry
		hasHist   bool
		fav       bool
	)
	if h.hist != nil && p.seriesID != "" {
		histEntry, hasHist = hgMergedProgress(h, p.seriesID)
	}
	fav = hgIsFavorited(h, p.seriesID)

	ui.Scroll(c.Key("hg-detail-scroll:"+p.seriesID)).TrackScroll(&p.detailScroll.ScrollState).Grow(1).Padding(8, 24+barGutter, 28, 24).Gap(20).Children(func() {
		if p.err.Kind != hg.ErrKindNone {
			a.hgErrorBanner(c, "detail:"+p.seriesID, p.err, func() {
				a.hgLoadDetail(p)
			})
		}

		// Header banner: portrait cover + metadata + actions
		ui.Row(c.Key("hg-detail-header")).FillWidth().Padding(20).Gap(22).Radius(16).AlignItems(ui.Start).
			Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
			ui.Box(c).Size(172, 230).Radius(12).Clip().Background(pal.well).Children(func() {
				if bmp := h.img.getSized(s.CoverURL, coverEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				}
			})

			ui.Column(c).Gap(10).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl(hgFirstNonEmpty(s.Title, "载入中…"))).FontSize(22).FontWeight(700).TextColor(pal.strong).MaxLines(2).Shrink(1).MinWidth(0)
				})

				// Status, score, category & tags
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					if s.Score != "" {
						ui.Row(c).Height(24).PaddingX(9).Radius(12).AlignItems(ui.Center).Background(pal.accent.Alpha(0.14)).Children(func() {
							ui.Text(c, tl(s.Score)).FontSize(12).FontWeight(700).TextColor(pal.accent).SingleLine()
						})
					}
					status := s.DisplayStatus()
					if status != "" {
						pill := ui.Row(c).Height(24).PaddingX(9).Radius(12).AlignItems(ui.Center)
						tc := pal.text
						if s.IsUpcoming() {
							pill.Background(ui.Hex("#ff9f43").Alpha(0.14)).Border(1, ui.Hex("#ff9f43").Alpha(0.35))
							tc = ui.Hex("#e08b36")
						} else {
							pill.Background(pal.pillBg).Border(1, pal.pillBorder)
						}
						pill.Children(func() {
							ui.Text(c, tl(status)).FontSize(12).FontWeight(onOff(s.IsUpcoming(), 600, 500)).TextColor(tc).SingleLine()
						})
					}
					for _, tag := range hgSeriesTags(s) {
						hgSoftTag(c, tag)
					}
				})

				// Clickable author pill -> expandable 同作者其他剧集 (#1268)
				a.hgDetailAuthorPill(c, h, p)

				// Clickable actor pills -> hgPagePerson
				if len(s.Actors) > 0 {
					ui.Row(c.Key("hg-detail-actors")).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tl("主演")).FontSize(12).FontWeight(600).TextColor(pal.faint)
						for _, actor := range s.Actors {
							ab := ui.ButtonBase(c.Key("actor:" + actor)).Height(26).PaddingX(10).Radius(13).Gap(4).
								AlignItems(ui.Center).FocusRing(false).Label(tl("演员 " + actor))
							ab.Background(onOff(ab.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
							ab.Children(func() {
								ui.Icon(c, iconUser).Size(12, 12).TextColor(pal.muted)
								ui.Text(c, tl(actor)).FontSize(12).TextColor(pal.text).SingleLine()
							})
							if ab.Clicked() {
								a.hgOpenPerson("", actor, "")
							}
						}
					})
				}

				if s.Abstract != "" {
					ui.Text(c, tl(s.Abstract)).FontSize(13).TextColor(pal.muted).MaxLines(4)
				}

				// Primary CTA + Favorite toggle
				ui.Row(c.Key("hg-detail-actions")).Wrap().Gap(10).Margin(6, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					if s.IsUpcoming() && len(p.episodes) == 0 {
						a.hgReservationButton(c, "hg-detail-reserve", s, hgCurrentSeason(p.seasons, p.seriesID))
					} else {
						resumeIdx := 0
						playLabel := "开始播放"
						if hasHist && histEntry.EpisodeIndex > 0 {
							resumeIdx = hgResumeEpisodeIndex(p.episodes, histEntry)
							playLabel = fmt.Sprintf("继续观看第 %d 集", histEntry.EpisodeIndex)
						}
						playBtn := ui.ButtonBase(c.Key("hg-detail-play")).Height(38).PaddingX(20).Gap(8).Radius(10).
							AlignItems(ui.Center).FocusRing(false).Label(tl(playLabel)).
							Background(pal.accent)
						if playBtn.Hovered() {
							playBtn.Background(pal.accent.Alpha(0.9))
						}
						playBtn.Children(func() {
							ui.Icon(c, iconPlay).Size(14, 14).TextColor(white)
							ui.Text(c, tl(playLabel)).FontSize(13.5).FontWeight(700).TextColor(white).SingleLine()
						})
						if playBtn.Clicked() {
							a.hgOpenPlayer(p.series, p.episodes, resumeIdx)
						}
					}

					favLabel := onOff(fav, "已追剧", "追剧")
					favBtn := ui.ButtonBase(c.Key("hg-detail-fav")).Height(38).PaddingX(16).Gap(6).Radius(10).
						AlignItems(ui.Center).FocusRing(false).Label(tl(favLabel))
					if fav {
						favBtn.Background(pal.accent.Alpha(0.12)).Border(1, pal.accent.Alpha(0.4))
					} else {
						favBtn.Background(onOff(favBtn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
					}
					favBtn.Children(func() {
						ui.Icon(c, onOff(fav, iconHeartFill, iconHeart)).Size(15, 15).TextColor(onOff(fav, pal.accent, pal.text))
						ui.Text(c, tl(favLabel)).FontSize(13.5).FontWeight(600).TextColor(onOff(fav, pal.accent, pal.text)).SingleLine()
					})
					if favBtn.Clicked() {
						a.hgToggleFavorite(p.series)
					}
					hgFollowCount(c, p.series.FollowCount, 13.5, pal.muted)
					a.hgShareButton(c, "hg-detail-share", s, 0)
					if s.CoverURL != "" && watchQuiet(c, "hg-detail-cover", iconImage, "下载封面").Clicked() {
						a.downloadCover(s.CoverURL, platformHongguo, s.Title, s.ID, h.img.fetch)
					}

					if !(s.IsUpcoming() && len(p.episodes) == 0) {
						a.hgDetailDownloadButtons(c, p)
					}

					if rn := hgEffectiveRelatedNovel(p); rn != nil && strings.TrimSpace(rn.BookID) != "" {
						bookID := strings.TrimSpace(rn.BookID)
						fullTitle := hgFirstNonEmpty(rn.Title, rn.ShortTitle)
						displayTitle := hgFirstNonEmpty(rn.ShortTitle, rn.Title)
						openTitle := hgFirstNonEmpty(fullTitle, s.Title)
						novelBtn := ui.ButtonBase(c.Key("hg-detail-novel")).Height(38).PaddingX(16).Gap(6).Radius(10).
							AlignItems(ui.Center).FocusRing(false).Label(tl("阅读原著"))
						if fullTitle != "" {
							novelBtn.Tooltip(rawStr(fullTitle))
						}
						novelBtn.Background(onOff(novelBtn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
						novelBtn.Children(func() {
							ui.Icon(c, fqIconBookOpen).Size(15, 15).TextColor(fanqieAccent)
							ui.Text(c, tl("阅读原著")).FontSize(13.5).FontWeight(600).TextColor(pal.text).SingleLine()
							if displayTitle != "" {
								ui.Text(c, "·").FontSize(12).TextColor(pal.faint).SingleLine()
								rawText(c, displayTitle).FontSize(12.5).TextColor(pal.muted).SingleLine().MaxWidth(180)
							}
						})
						if novelBtn.Clicked() {
							a.fqOpenBookByID(fq.BuiltinSourceID, bookID, openTitle, rn.CoverURL)
						}
					}
				})
			})
		})

		// Multi-season strip
		if len(p.seasons) > 1 {
			ui.Column(c.Key("hg-seasons")).Gap(10).Children(func() {
				ui.Text(c, tl("系列季数")).FontSize(15).FontWeight(700).TextColor(pal.strong)
				ui.ScrollHorizontal(c.Key("hg-seasons-row")).Height(34+barGutter).Padding(0, 0, barGutter, 0).Gap(8).AlignItems(ui.Center).Children(func() {
					for i, sn := range p.seasons {
						label := a.hgSeasonLabel(sn, i)
						on := sn.SeriesID == p.seriesID
						if a.hgSeasonPill(c, fmt.Sprintf("season:%s:%d", sn.SeriesID, i), label, on, sn.IsUpcoming()) {
							a.hgSwitchSeason(p, sn)
						}
					}
				})
			})
		}

		// Episode list with grouped pagination
		ui.Column(c.Key("hg-episodes")).Gap(12).Children(func() {
			epDownloadMode := false
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("选集")).FontSize(15).FontWeight(700).TextColor(pal.strong)
				if len(p.episodes) > 0 {
					ui.Text(c, tl(fmt.Sprintf("共 %d 集", len(p.episodes)))).FontSize(12.5).TextColor(pal.muted)
					epDownloadMode = a.hgDetailEpisodeDownloadToggle(c, p)
				} else if s.IsUpcoming() {
					ui.Text(c, tl(s.DisplayStatus())).FontSize(12.5).TextColor(pal.faint)
				}
			})
			if epDownloadMode {
				ui.Text(c, tl("点击任意集数立即下载该单集（可在设置中开启自动保存封面与弹幕）")).FontSize(12).TextColor(pal.accent)
			}
			if s.IsUpcoming() && len(p.episodes) == 0 {
				ui.Text(c, tl(hgEmptyEpisodesNotice(s, len(p.seasons) > 1))).FontSize(12.5).TextColor(pal.faint)
			} else if p.epErr.Kind != hg.ErrKindNone {
				a.hgErrorBanner(c, "ep:"+p.seriesID, p.epErr, func() {
					a.hgLoadDetail(p)
				})
			} else if p.epLoading && len(p.episodes) == 0 {
				ui.Text(c, tl("正在加载剧集列表…")).FontSize(12.5).TextColor(pal.faint)
			} else if len(p.episodes) == 0 {
				ui.Text(c, tl("暂无可播放剧集")).FontSize(12.5).TextColor(pal.faint)
			} else {
				groups := (len(p.episodes) + hgEpisodeGroupSize - 1) / hgEpisodeGroupSize
				if p.epGroup < 0 || p.epGroup >= groups {
					p.epGroup = 0
				}
				if groups > 1 {
					ui.ScrollHorizontal(c.Key("hg-ep-groups")).Height(32+barGutter).Padding(0, 0, barGutter, 0).Gap(8).AlignItems(ui.Center).Children(func() {
						for g := range groups {
							start := g * hgEpisodeGroupSize
							end := min(len(p.episodes), start+hgEpisodeGroupSize)
							lo := p.episodes[start].Index
							hi := p.episodes[end-1].Index
							if lo <= 0 {
								lo = start + 1
							}
							if hi <= 0 {
								hi = end
							}
							label := fmt.Sprintf("%d-%d", lo, hi)
							if a.hgPill(c, fmt.Sprintf("epg:%d", g), label, p.epGroup == g) {
								p.epGroup = g
							}
						}
					})
				}

				start := p.epGroup * hgEpisodeGroupSize
				end := min(len(p.episodes), start+hgEpisodeGroupSize)
				ui.Row(c.Key(fmt.Sprintf("hg-ep-grid:%d", p.epGroup))).Wrap().Gap(8).Children(func() {
					for i := start; i < end; i++ {
						ep := p.episodes[i]
						num := ep.Index
						if num <= 0 {
							num = i + 1
						}
						watched := hasHist && histEntry.HasWatched(ep.ID, num)
						epLabel := fmt.Sprintf("第%d集", num)
						btnLabel := epLabel
						epSaving, epSaved := false, false
						if epDownloadMode {
							btnLabel = fmt.Sprintf("下载第%d集", num)
							if j := a.dl.find(platformHongguo, ep.ID); j != nil && (j.cancel != nil || j.queued) {
								epSaving = true
							} else if dst, derr := hgEpisodeDst(p.series.Title, num, len(p.episodes)); derr == nil && onDiskFile(dst) {
								epSaved = true
							}
						}
						eb := ui.ButtonBase(c.Key(fmt.Sprintf("ep:%s:%d", ep.ID, i))).Row().MinWidth(74).Height(38).PaddingX(12).Gap(5).Radius(10).
							Center().FocusRing(false).Label(tl(btnLabel))
						switch {
						case epDownloadMode && epSaving:
							eb.Background(pal.accent.Alpha(0.18)).Border(1, pal.accent.Alpha(0.6))
						case epDownloadMode && epSaved:
							eb.Background(tvOKColor.Alpha(0.12)).Border(1, tvOKColor.Alpha(0.45))
						case watched:
							eb.Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.5))
						case eb.Hovered():
							eb.Background(pal.hover).Border(1, pal.cardHoverBd)
						default:
							eb.Background(pal.raised).Border(1, pal.hairline)
						}
						eb.Children(func() {
							if epDownloadMode {
								ui.Icon(c, onOff(epSaved, iconCheck, iconDownload)).Size(12, 12).
									TextColor(onOff(epSaved, tvOKColor, onOff(epSaving, pal.accent, pal.muted)))
							}
							ui.Text(c, tl(epLabel)).FontSize(13).FontWeight(onOff(watched || epSaving, 700, 500)).
								TextColor(onOff(epDownloadMode && epSaved, tvOKColor, onOff(watched || epSaving, pal.accent, pal.text))).SingleLine()
						})
						if eb.Clicked() {
							if epDownloadMode {
								a.hgDownloadDetailEpisode(p, i)
							} else {
								a.hgOpenPlayer(p.series, p.episodes, i)
							}
						}
					}
				})
			}
		})

		// Same-author dramas (lazily loaded only when expanded, #1268)
		a.hgDetailAuthorSection(c, h, p)

		// Related works: source novel -> adaptations & parallel same-genre comics (#423)
		a.hgDetailRelatedSection(c, h, p)

		// Series reviews section
		a.hgDetailReviewsSection(c, h, p)

		// Related recommendations (excluding cards already shown above)
		if recs := hgDetailRemainingRecommends(p); len(recs) > 0 {
			ui.Column(c.Key("hg-recs")).Gap(12).Children(func() {
				ui.Text(c, tl(hgDetailRecTitle(p))).FontSize(15).FontWeight(700).TextColor(pal.strong)
				ui.ScrollHorizontal(c.Key("hg-recs-row")).Height(268+barGutter).Padding(0, 0, barGutter, 0).Gap(14).AlignItems(ui.Start).Children(func() {
					for i, rec := range recs {
						a.hgSeriesCard(c.Key(fmt.Sprintf("rec:%s:%d", rec.ID, i)), h, rec).Width(154)
					}
				})
			})
		}
	})
}

func (a *app) hgPersonView(c *ui.Context, h *hgApp, p *hgPage) {
	ui.Column(c.Key("hg-person-head")).Padding(6, 24, 12, 24).Gap(10).Children(func() {
		if p.personErr.Kind != hg.ErrKindNone {
			a.hgErrorBanner(c, "person:"+p.userID, p.personErr, func() {
				a.hgLoadPerson(p)
			})
		}
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			a.hgAvatar(c, h, p.person.AvatarURL, p.person.Name, 68)
			ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl(hgFirstNonEmpty(p.person.Name, "演员主页"))).FontSize(20).FontWeight(700).TextColor(pal.strong).SingleLine()
					if p.person.WorksCount > 0 {
						ui.Text(c, tl(fmt.Sprintf("%d 部作品", p.person.WorksCount))).FontSize(12.5).TextColor(pal.muted).SingleLine()
					}
				})
				if p.person.Intro != "" {
					ui.Text(c, tl(p.person.Intro)).FontSize(12.5).TextColor(pal.faint).MaxLines(2)
				}
			})
		})
	})

	a.hgSeriesGrid(c, h, "person:"+p.userID+":"+p.person.Name, p.works, "暂无作品信息", func() {
		a.hgLoadPersonWorks(p, false)
	}, func() {
		a.hgLoadPersonWorks(p, len(p.works.items) == 0)
	})
}

func (a *app) hgSeriesGrid(c *ui.Context, h *hgApp, key string, l *hgSeriesList, emptyText string, onMore, onRetry func()) {
	if l == nil {
		return
	}
	w, _ := a.roomSize(c)
	inner := max(320, w-a.pageLeft()-24-barGutter-16)
	cardW, gap, rowGap := float32(180), float32(16), float32(22)
	if a.hgDenseGrid {
		cardW, gap, rowGap = 120, 10, 14
	}
	cols := max(3, int((inner+gap)/(cardW+gap)))
	nCardRows := 0
	if len(l.items) > 0 {
		nCardRows = (len(l.items) + cols - 1) / cols
	}
	totalRows := nCardRows + 1
	l.list.KeepOffset = true
	l.list.Key = func(row int) any {
		if row == nCardRows {
			return "foot"
		}
		return row
	}
	a.registerBackToTopList(&l.list)
	footBuilt := false
	ui.List(c.Key("hg-grid:"+key), &l.list, totalRows, func(row int) {
		if row == nCardRows {
			footBuilt = true
			// Load by the foot's distance from the window, not by rows: a
			// Discover page is ~6 cards, less than a row, and its pages come
			// one after another, so counting rows chained a dozen (#904).
			foot := ui.Column(c.Key("hg-grid-foot"))
			near := foot.InViewMargin(autoLoadMargin)
			if l.footRows != nCardRows {
				l.footRows = nCardRows
				c.Invalidate() // decide once the new rows are laid out
			} else {
				l.full = !near
				if near && (l.hasMore || len(l.ahead) > 0) && !l.loading && l.err.Kind == hg.ErrKindNone && onMore != nil {
					onMore()
				}
			}
			foot.Padding(16, 24, 32, 24).AlignItems(ui.Center).Children(func() {
				if l.err.Kind != hg.ErrKindNone {
					a.hgErrorBanner(c, key, l.err, onRetry)
					return
				}
				text := ""
				switch {
				case l.loading:
					text = "载入中…"
				case l.loaded && len(l.items) == 0:
					text = emptyText
				case l.loaded && !l.hasMore:
					text = "没有更多了"
				}
				if text != "" {
					ui.Text(c, tl(text)).FontSize(12.5).TextColor(pal.faint)
				}
			})
			return
		}
		start := row * cols
		ui.Row(c).Padding(0, barGutter+16, rowGap, 24).Gap(gap).AlignItems(ui.Start).Children(func() {
			for j := range cols {
				idx := start + j
				if idx < len(l.items) {
					a.hgSeriesCard(c.Key(fmt.Sprintf("%d:%s", idx, l.items[idx].ID)), h, l.items[idx]).Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(4, 0, 0, 0)
	if !footBuilt && nCardRows > 0 {
		l.full = true // the foot lies past the rows the list built
	}
	if l.full && l.screenful == 0 && l.loaded && !l.loading {
		l.screenful = len(l.items)
	}
}

// showsGrid tells whether the page on screen is a poster grid or waterfall,
// which the 紧凑排列 button beside the theme one shrinks.
func (h *hgApp) showsGrid() bool {
	if p := h.top(); p != nil {
		return p.kind == hgPageSearch || p.kind == hgPagePerson
	}
	switch h.root {
	case hgRootDiscover, hgRootFilter, hgRootNew:
		return true
	case hgRootTrack:
		return h.trackWaterfall
	}
	return false
}

func (a *app) hgSeriesCard(c *ui.Context, h *hgApp, s hg.Series) ui.Element {
	dense := a.hgDenseGrid
	b := ui.ButtonBase(c).Column().AlignItems(ui.Stretch).Justify(ui.Start).Gap(onOff(dense, float32(5), 7)).FocusRing(false).Label(tl(s.Title))
	var openInTab func(bool)
	if a.browser.on && s.ID != "" {
		openInTab = func(bg bool) { a.browserOpenHGSeriesTab(s, bg) }
	}
	a.browserCardWithCoverMenu(b, h.img, s.CoverURL, platformHongguo, s.Title, s.ID, openInTab)
	played := false
	b.Children(func() {
		cover := ui.Box(c).AspectRatio(3.0/4.0).Radius(10).Clip().Background(pal.well).
			Border(1, onOff(b.Hovered(), pal.cardHoverBd, pal.cardBorder))
		cover.Children(func() {
			if bmp := h.img.getSized(s.CoverURL, coverEdge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
			}
			if b.Hovered() {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(255, 255, 255, 0.06))
				// Straight into the player, past 详情 (#199): from the first
				// episode, or where the history left off, as 继续观看 does.
				if !s.IsUpcoming() {
					label := "播放第 1 集"
					if e, ok := hgMergedProgress(h, s.ID); ok && e.EpisodeIndex > 0 {
						label = fmt.Sprintf("继续第 %d 集", e.EpisodeIndex)
					}
					play := ui.ButtonBase(c.Key("hg-quick-play")).Absolute().Top(8).Left(8).Row().Height(26).PaddingX(9).Gap(4).Radius(13).
						AlignItems(ui.Center).FocusRing(false).Label(tl(label))
					play.Background(onOff(play.Hovered(), pal.accent, ui.RGBA(0, 0, 0, 0.62)))
					play.Children(func() {
						ui.Icon(c, iconPlay).Size(11, 11).TextColor(white)
						ui.Text(c, tl(label)).FontSize(11.5).FontWeight(600).TextColor(white).SingleLine()
					})
					if play.Clicked() {
						played = true
						a.hgOpenPlayer(s, nil, 0)
					}
				}
			}
			badge := s.DisplayStatus()
			if s.IsUpcoming() && a.hgReserved(s.ID) {
				badge = "已预约 · " + badge
			}
			score := strings.TrimSpace(s.Score)
			if badge != "" || score != "" {
				metaFont := onOff(dense, float32(10), 11)
				ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Padding(22, 8, 7, 8).Gap(6).AlignItems(ui.Center).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.72), 180).Children(func() {
					if badge != "" {
						ui.Text(c, tl(badge)).FontSize(metaFont).FontWeight(600).TextColor(white).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					} else {
						ui.Spacer(c)
					}
					if score != "" {
						ui.Text(c, tl(score)).FontSize(metaFont).FontWeight(600).TextColor(ui.Hex("#ffd166")).SingleLine().Shrink(1).MinWidth(0).MaxWidth(onOff(dense, float32(72), 116))
					}
				})
			}
		})
		title := ui.Text(c, tl(s.Title)).FontSize(onOff(dense, float32(12.5), 13.5)).FontWeight(600).TextColor(pal.text).MaxLines(onOff(dense, 1, 2))
		if b.Hovered() {
			title.TextColor(pal.strong)
		}
		sub := hgSeriesSubtitle(s)
		if sub != "" && !dense {
			ui.Text(c, tl(sub)).FontSize(11.5).TextColor(pal.faint).SingleLine()
		}
	})
	if b.Clicked() && !played && !a.browserHandleCardClick(b, openInTab) {
		a.hgOpenDetail(s)
	}
	return b
}

func hgSeriesSubtitle(s hg.Series) string {
	if s.Category != "" {
		return s.Category
	}
	if len(s.Tags) > 0 {
		return strings.Join(s.Tags[:min(2, len(s.Tags))], " · ")
	}
	if s.Abstract != "" {
		return strings.Join(strings.Fields(s.Abstract), " ")
	}
	return ""
}

func (a *app) hgAvatar(c *ui.Context, h *hgApp, url, name string, size float32) {
	box := ui.Box(c).Size(size, size).Radius(size / 2).Clip().Background(pal.press).Center()
	box.Children(func() {
		if h != nil && h.img != nil {
			if bmp := h.img.getSized(url, avatarEdge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				return
			}
		}
		ch := "?"
		if r := []rune(strings.TrimSpace(name)); len(r) > 0 {
			ch = strings.ToUpper(string(r[0]))
		}
		ui.Text(c, tl(ch)).FontSize(size * 0.42).FontWeight(600).TextColor(pal.muted)
	})
}
