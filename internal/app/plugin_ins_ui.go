package app

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

const insGridCoverEdge = 480

var (
	iconInsHome         = strokeIcon(`<path d="M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5.5v-6.5h-5V21H4a1 1 0 0 1-1-1z"/>`)
	iconInsBookmark     = strokeIcon(`<path d="M6 3h12a1 1 0 0 1 1 1v17l-7-4.5L5 21V4a1 1 0 0 1 1-1z"/>`)
	iconInsBookmarkFill = fillIcon(`<path d="M6 3h12a1 1 0 0 1 1 1v17l-7-4.5L5 21V4a1 1 0 0 1 1-1z"/>`)
	iconInsReels        = strokeIcon(`<rect x="3" y="3" width="18" height="18" rx="4"/><path d="M3 8.5h18"/><path d="m8.5 3 2.5 5.5"/><path d="m14.5 3 2.5 5.5"/><path d="m10 11.5 5 3-5 3z"/>`)

	insBlue     = ui.Hex("#0095F6")
	insLikeRed  = ui.Hex("#FF3040")
	insRingFrom = ui.Hex("#FEDA75")
	insRingTo   = ui.Hex("#D62976")
)

func isInsPlugin(p *pluginApp) bool {
	return p != nil && p.id == "ins"
}

func insCoverCacheKey(raw string) string {
	if !strings.Contains(raw, "cdninstagram.com/") && !strings.Contains(raw, "fbcdn.net/") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Path == "" {
		return raw
	}
	return "@inscover:" + u.Path + ":" + u.Query().Get("stp")
}

func insCardIsMulti(card plugin.CatalogCard) bool {
	return strings.Contains(card.Remarks, "图") || strings.Contains(card.Remarks, "合集")
}

func insCardIsVideo(card plugin.CatalogCard) bool {
	return card.Playable || card.ContentKind != plugin.ContentKindGallery
}

func insCardHandle(card plugin.CatalogCard) string {
	if card.AuthorView != nil {
		if h := strings.TrimPrefix(strings.TrimSpace(card.AuthorView.Handle), "@"); h != "" {
			return h
		}
	}
	var actor string
	if len(card.Actors) > 0 {
		actor = strings.TrimSpace(card.Actors[0])
	}
	return strings.TrimPrefix(pluginFirstNonEmpty(card.AuthorHandle, actor, card.AuthorID), "@")
}

func parseOptionalHexColor(raw string) (ui.Color, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	switch len(s) {
	case 3, 4, 6, 8:
	default:
		return ui.Transparent, false
	}
	for i := range len(s) {
		ch := s[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return ui.Transparent, false
		}
	}
	return ui.Hex("#" + s), true
}

func pluginCardRingColors(p *pluginApp, card plugin.CatalogCard) (ui.Color, ui.Color, bool) {
	if card.AuthorView != nil && len(card.AuthorView.RingColors) > 0 {
		if len(card.AuthorView.RingColors) >= 2 {
			c1, ok1 := parseOptionalHexColor(card.AuthorView.RingColors[0])
			c2, ok2 := parseOptionalHexColor(card.AuthorView.RingColors[1])
			if ok1 && ok2 {
				return c1, c2, true
			}
		}
		if c1, ok1 := parseOptionalHexColor(card.AuthorView.RingColors[0]); ok1 {
			return c1, c1, true
		}
		return ui.Transparent, ui.Transparent, false
	}
	if isInsPlugin(p) {
		return insRingFrom, insRingTo, true
	}
	return ui.Transparent, ui.Transparent, false
}

func pluginCardVerifiedKind(card plugin.CatalogCard) string {
	if card.AuthorView != nil && strings.TrimSpace(card.AuthorView.VerifiedKind) != "" {
		return strings.TrimSpace(card.AuthorView.VerifiedKind)
	}
	return strings.TrimSpace(card.AuthorVerified)
}

func pluginRenderCardVerifiedBadge(c *ui.Context, key, kind string, size float32) {
	var col ui.Color
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "blue":
		col = timelineBlue
	case "gold", "business":
		col = timelineGoldVerified
	case "gov", "government":
		col = timelineGovVerified
	default:
		return
	}
	ui.Box(c.Key(key)).Size(size, size).Shrink(0).Center().Children(func() {
		ui.Icon(c, iconVerifiedBadge).Size(size, size).TextColor(col)
	})
}

func insParseCount(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func insRelativeTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	d := time.Since(time.UnixMilli(ms))
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return tl("刚刚")
	case d < time.Hour:
		return tl(fmt.Sprintf("%d分钟", int(d.Minutes())))
	case d < 24*time.Hour:
		return tl(fmt.Sprintf("%d小时", int(d.Hours())))
	case d < 7*24*time.Hour:
		return tl(fmt.Sprintf("%d天", int(d.Hours()/24)))
	case d < 52*7*24*time.Hour:
		return tl(fmt.Sprintf("%d周", int(d.Hours()/(24*7))))
	default:
		return tl(fmt.Sprintf("%d年", max(1, int(d.Hours()/(24*365)))))
	}
}

func (a *app) pluginInsStoryAvatar(c *ui.Context, p *pluginApp, avatarURL, name string, size float32, showRing bool) {
	a.pluginStoryAvatarWithColors(c, p, avatarURL, name, size, insRingFrom, insRingTo, showRing)
}

func (a *app) pluginStoryAvatarWithColors(c *ui.Context, p *pluginApp, avatarURL, name string, size float32, from, to ui.Color, showRing bool) {
	if !showRing {
		a.pluginAvatar(c, p, avatarURL, name, size)
		return
	}
	ringGap := onOff(size >= 80, float32(4), 2)
	ringBorder := onOff(size >= 80, float32(4), 3)
	innerSize := size + ringGap
	outerSize := innerSize + ringBorder
	ui.Box(c).Size(outerSize, outerSize).Radius(outerSize/2).Center().
		Gradient(from, to, 45).Children(func() {
		ui.Box(c).Size(innerSize, innerSize).Radius(innerSize / 2).Center().
			Background(pal.bg).Children(func() {
			a.pluginAvatar(c, p, avatarURL, name, size)
		})
	})
}

func insMeTabIcon(val string) *ui.SVG {
	switch val {
	case "saved":
		return iconInsBookmark
	case "liked":
		return iconHeart
	default:
		return iconGridDense
	}
}

func (a *app) pluginInsWaterfallView(c *ui.Context, p *pluginApp) {
	a.pluginDeclarativeWaterfallView(c, p)
}

func (a *app) pluginDeclarativeWaterfallView(c *ui.Context, p *pluginApp) {
	ch, ok := p.waterfallChannel()
	if !ok {
		return
	}
	inset, innerW := a.pluginWaterfallInner(c, p)
	a.pluginEnsureEmojis(p)
	prefix := "pl-" + p.id + "-wf"
	l := p.waterfallList(ch)
	_, tabs := waterfallTabs(ch)
	cur := p.waterfallTab(ch)
	owner := ch.ID + "\x00" + cur
	if p.wf.scrollOwner != owner {
		p.wf.scrollOwner = owner
		p.wf.scroll = ui.ScrollState{}
	}

	a.registerBackToTopScroll(&p.wf.scroll)
	ui.Scroll(c.Key(prefix+"-scroll:"+owner)).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(18).
		TrackScroll(&p.wf.scroll).Children(func() {
		if strings.TrimSpace(ch.View) != "" || ch.ViewOptions != nil {
			switch ch.EffectiveView(p.manifest) {
			case plugin.ChannelViewStream:
				a.pluginSocialStreamView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
			case plugin.ChannelViewProfile:
				a.pluginInsMeView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
			case plugin.ChannelViewShortFeed:
				a.pluginInsReelsView(c, p, ch, l, prefix, owner, innerW)
			case plugin.ChannelViewMasonry:
				switch ch.EffectiveCardStyle() {
				case "reels":
					a.pluginInsReelsView(c, p, ch, l, prefix, owner, innerW)
				case "note":
					a.pluginNoteChannelView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
				case "social_home":
					a.pluginInsHomeView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
				default:
					a.pluginInsExploreView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
				}
			default:
				a.pluginInsExploreView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
			}
			return
		}
		// Legacy fallback for manifests/tests that do not declare ch.View or ch.ViewOptions.
		switch ch.ID {
		case "home":
			a.pluginInsHomeView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
		case "video":
			a.pluginInsReelsView(c, p, ch, l, prefix, owner, innerW)
		case "me":
			a.pluginInsMeView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
		default:
			a.pluginInsExploreView(c, p, ch, l, tabs, cur, prefix, owner, innerW)
		}
	})
}

func (a *app) pluginNoteChannelView(c *ui.Context, p *pluginApp, ch plugin.ChannelSpec, l *pluginCardList, tabs []plugin.FilterOption, cur, prefix, owner string, innerW float32) {
	if len(tabs) > 0 {
		ui.Row(c.Key(prefix + "-tabs")).Gap(4).AlignItems(ui.Center).Wrap().Children(func() {
			for _, opt := range tabs {
				on := opt.Value == cur
				label := pluginFirstNonEmpty(opt.Label, opt.Value)
				b := ui.ButtonBase(c.Key(prefix + "-tab:" + ch.ID + ":" + opt.Value)).Height(36).PaddingX(16).Radius(18).
					AlignItems(ui.Center).FocusRing(false).Label(rawStr(label))
				hovered := b.Hovered()
				b.Background(onOff(on, pal.well, onOff(hovered, pal.hover, ui.Transparent))).Children(func() {
					rawText(c, label).FontSize(15).FontWeight(onOff(on, 600, 400)).
						TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
				})
				switch {
				case b.Clicked() && on:
					a.pluginWaterfallRefresh(p, ch)
				case b.Clicked():
					if p.wf.tab == nil {
						p.wf.tab = map[string]string{}
					}
					p.wf.tab[ch.ID] = opt.Value
					a.pluginEnsureLoadedFor(p)
				}
			}
		})
	}
	if a.pluginInsEmptyState(c, p, ch, l, prefix+":"+owner) {
		return
	}
	a.pluginWaterfall(c, p, prefix+"-grid:"+owner, l, innerW)
	a.pluginWaterfallFoot(c, p, prefix+":"+owner, l, func() { a.pluginWaterfallLoad(p, ch, true) })
}

func (a *app) pluginInsEmptyState(c *ui.Context, p *pluginApp, ch plugin.ChannelSpec, l *pluginCardList, key string) bool {
	if len(l.items) > 0 {
		return false
	}
	if pluginGuestRefused(p, l) {
		a.pluginWaterfallFoot(c, p, key, l, nil)
		return true
	}
	a.pluginErrorBanner(c, key, l.err, func() { a.pluginWaterfallLoad(p, ch, false) })
	switch {
	case l.loading || !l.loaded && l.err == "":
		ui.Text(c, tl("正在加载帖子…")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
	case l.loaded && p.waterfallTab(ch) == "following":
		ui.Text(c, tl("关注账户后，这里会显示他们的最新动态")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
	case l.loaded:
		ui.Text(c, tl("暂无帖子")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
	}
	return true
}

func insCardMetaSubline(card plugin.CatalogCard) string {
	rel := insRelativeTime(card.ReadAt)
	loc := strings.TrimSpace(card.Area)
	switch {
	case rel != "" && loc != "":
		return rel + " · " + loc
	case rel != "":
		return rel
	default:
		return loc
	}
}

func pluginCardMetaSubline(p *pluginApp, card plugin.CatalogCard) string {
	if len(card.MetaItems) > 0 {
		parts := make([]string, 0, len(card.MetaItems))
		for _, item := range card.MetaItems {
			if s := strings.TrimSpace(item); s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, " · ")
		}
	}
	if isInsPlugin(p) {
		return insCardMetaSubline(card)
	}
	var parts []string
	if t := strings.TrimSpace(card.TimeText); t != "" {
		parts = append(parts, t)
	}
	if loc := strings.TrimSpace(card.Area); loc != "" {
		parts = append(parts, loc)
	}
	return strings.Join(parts, " · ")
}

func (a *app) pluginInsMasonry(c *ui.Context, p *pluginApp, key string, seq *pluginCardList, cards []plugin.CatalogCard, innerW float32, reelsMode bool) {
	ch := plugin.ChannelSpec{
		View: plugin.ChannelViewMasonry,
		ViewOptions: &plugin.ChannelViewOptions{
			CardStyle: onOff(reelsMode, "reels", "social"),
		},
	}
	a.pluginDeclarativeMasonry(c, p, key, seq, cards, innerW, ch)
}

func (a *app) pluginDeclarativeMasonry(c *ui.Context, p *pluginApp, key string, seq *pluginCardList, cards []plugin.CatalogCard, innerW float32, ch plugin.ChannelSpec) {
	gap := float32(16)
	minW := float32(252)
	maxCols := 5
	if ch.ViewOptions != nil {
		if ch.ViewOptions.MinColWidth > 0 {
			minW = float32(ch.ViewOptions.MinColWidth)
		}
		if ch.ViewOptions.MaxCols > 0 {
			maxCols = ch.ViewOptions.MaxCols
		}
	}
	minCols := min(2, maxCols)
	cols := max(minCols, min(maxCols, int((innerW+gap)/(minW+gap))))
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
		estFooterH := float32(84)
		if strings.TrimSpace(pluginFirstNonEmpty(card.Description, card.Title)) != "" {
			estFooterH += 36
		}
		if pluginCardMetaSubline(p, card) != "" {
			estFooterH += 14
		}
		pageAspect := ""
		if seq != nil {
			pageAspect = seq.cardAspect
		}
		heights[shortest] += colW/ch.ClampCardAspect(card, p.manifest, pageAspect) + estFooterH + gap
	}
	seq.notePageHeight(heights)
	ui.Row(c.Key(key)).Width(innerW).Gap(gap).AlignItems(ui.Start).Children(func() {
		for j, idx := range columns {
			ui.Column(c.Key(fmt.Sprintf("%s:col:%d", key, j))).Width(colW).Gap(gap).Children(func() {
				for _, i := range idx {
					a.pluginDeclarativeSocialCard(c, p, fmt.Sprintf("%s:%d:%s", key, i, cards[i].ID), cards[i], colW, seq, ch)
				}
			})
		}
	})
}

func (a *app) pluginRenderCardBadges(c *ui.Context, p *pluginApp, card plugin.CatalogCard, hovered bool) {
	if len(card.Badges) > 0 {
		for _, badge := range card.Badges {
			bg := ui.RGBA(0, 0, 0, 0.58)
			if col, ok := parseOptionalHexColor(badge.Color); ok {
				bg = col
			}
			row := ui.Row(c).Absolute().Height(22).PaddingX(8).Gap(4).Radius(11).
				AlignItems(ui.Center).Background(bg).PassThrough()
			switch strings.ToLower(strings.TrimSpace(badge.Position)) {
			case "top_left":
				row.Top(8).Left(8)
			case "bottom_right":
				row.Bottom(8).Right(8)
			case "bottom_left":
				row.Bottom(8).Left(8)
			default:
				row.Top(8).Right(8)
			}
			ic := pluginResolveCustomSVG(p, badge.Icon)
			txt := strings.TrimSpace(badge.Text)
			row.Children(func() {
				if ic != nil {
					ui.Icon(c, ic).Size(12, 12).TextColor(white)
				}
				if txt != "" {
					rawText(c, txt).FontSize(11).FontWeight(600).TextColor(white).SingleLine()
				}
			})
		}
		if insCardIsVideo(card) && hovered {
			ui.Box(c).Absolute().Size(40, 40).Radius(20).Center().
				Background(ui.RGBA(0, 0, 0, 0.48)).PassThrough().Children(func() {
				ui.Icon(c, iconPlay).Size(18, 18).TextColor(white)
			})
		}
		return
	}
	if isInsPlugin(p) {
		if insCardIsMulti(card) {
			ui.Row(c).Absolute().Top(8).Right(8).Height(22).PaddingX(8).Gap(4).Radius(11).
				AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.58)).PassThrough().Children(func() {
				ui.Icon(c, iconImages).Size(12, 12).TextColor(white)
				rawText(c, strings.TrimSpace(card.Remarks)).FontSize(11).FontWeight(600).TextColor(white).SingleLine()
			})
			return
		}
		if insCardIsVideo(card) {
			ui.Row(c).Absolute().Top(8).Right(8).Height(22).PaddingX(8).Gap(4).Radius(11).
				AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.58)).PassThrough().Children(func() {
				ui.Icon(c, iconInsReels).Size(12, 12).TextColor(white)
				rawText(c, "Reels").FontSize(11).FontWeight(600).TextColor(white).SingleLine()
			})
			if hovered {
				ui.Box(c).Absolute().Size(40, 40).Radius(20).Center().
					Background(ui.RGBA(0, 0, 0, 0.48)).PassThrough().Children(func() {
					ui.Icon(c, iconPlay).Size(18, 18).TextColor(white)
				})
			}
		}
		return
	}
	if insCardIsVideo(card) {
		ui.Box(c).Absolute().Top(8).Right(8).Size(24, 24).Radius(12).Center().
			Background(ui.RGBA(0, 0, 0, 0.48)).PassThrough().Children(func() {
			ui.Icon(c, iconPlay).Size(11, 11).TextColor(white)
		})
	}
}

func (a *app) pluginRenderCardActions(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, st *pluginNoteState, seq *pluginCardList) {
	if len(card.Actions) > 0 {
		ui.Row(c.Key(key + "-foot")).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			for i, act := range card.Actions {
				actID := strings.ToLower(strings.TrimSpace(act.ID))
				active := act.Active
				count := act.Count
				switch actID {
				case plugin.InteractLike:
					if st.touched[plugin.InteractLike] {
						active = st.social.Liked
						count = st.social.Likes
					}
				case plugin.InteractCollect:
					if st.touched[plugin.InteractCollect] {
						active = st.social.Collected
						count = st.social.Collects
					}
				case plugin.InteractRepost:
					if st.touched[plugin.InteractRepost] {
						active = st.social.Reposted
						count = st.social.Shares
					}
				case plugin.InteractFollow:
					if st.touched[plugin.InteractFollow] {
						active = st.social.Following
					}
				}
				activeCol := pal.accent
				if actID == plugin.InteractLike {
					activeCol = insLikeRed
				}
				if parsed, ok := parseOptionalHexColor(act.ActiveColor); ok {
					activeCol = parsed
				}
				ic := pluginResolveCustomSVG(p, act.Icon)
				if ic == nil {
					switch actID {
					case plugin.InteractLike:
						ic = onOff(active, iconHeartFill, iconHeart)
					case plugin.InteractCollect:
						ic = onOff(active, iconInsBookmarkFill, iconInsBookmark)
					case "comment":
						ic = iconCommentLine
					case plugin.InteractRepost:
						ic = iconRepost
					case plugin.InteractFollow:
						ic = iconUser
					}
				} else if actID == plugin.InteractLike && active {
					ic = iconHeartFill
				} else if actID == plugin.InteractCollect && active {
					ic = iconInsBookmarkFill
				}
				lbl := strings.TrimSpace(act.Label)
				if lbl == "" {
					lbl = act.ID
				}
				btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s:act:%d:%s", key, i, act.ID))).Row().Gap(4).
					AlignItems(ui.Center).FocusRing(false).Label(rawStr(lbl))
				col := onOff(active, activeCol, onOff(btn.Hovered(), pal.text, pal.muted))
				btn.Children(func() {
					if ic != nil {
						ui.Icon(c, ic).Size(15, 15).TextColor(col)
					}
					text := ""
					if count > 0 {
						text = fqFormatCompactCount(count)
					} else if act.Label != "" {
						text = strings.TrimSpace(act.Label)
					}
					if text != "" {
						rawText(c, text).FontSize(12).FontWeight(600).TextColor(col).SingleLine()
					}
				})
				if btn.Clicked() {
					switch actID {
					case plugin.InteractLike, plugin.InteractCollect, plugin.InteractRepost, plugin.InteractFollow:
						if p.hasCap(plugin.CapInteract) {
							a.pluginInteract(p, st, card.ID, actID)
						}
					default:
						p.wf.seq = seq
						a.pluginOpenCardFor(p, card)
					}
				}
			}
			ui.Box(c).Grow(1)
		})
		return
	}

	ui.Row(c.Key(key + "-foot")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		likeBtn := ui.ButtonBase(c.Key(key + ":like")).Row().Gap(4).AlignItems(ui.Center).FocusRing(false).Label(tl("赞"))
		likeBtn.Children(func() {
			ui.Icon(c, onOff(st.social.Liked, iconHeartFill, iconHeart)).Size(16, 16).
				TextColor(onOff(st.social.Liked, insLikeRed, pal.muted)).
				AnimatePose(ui.Pose{Scale: onOff(likeBtn.Pressed(), float32(0.88), 1)}, ui.Snappy)
			rawText(c, onOff(st.social.Likes > 0, fqFormatCompactCount(st.social.Likes), tl("赞"))).
				FontSize(12).FontWeight(600).TextColor(onOff(st.social.Liked, insLikeRed, pal.muted)).SingleLine()
		})
		if likeBtn.Clicked() && p.hasCap(plugin.CapInteract) {
			a.pluginInteract(p, st, card.ID, plugin.InteractLike)
		}

		cmBtn := ui.ButtonBase(c.Key(key + ":comment")).Row().Gap(4).AlignItems(ui.Center).FocusRing(false).Label(tl("评论"))
		cmBtn.Children(func() {
			col := onOff(cmBtn.Hovered(), pal.text, pal.muted)
			ui.Icon(c, iconCommentLine).Size(15, 15).TextColor(col)
			if st.social.Comments > 0 {
				rawText(c, fqFormatCompactCount(st.social.Comments)).FontSize(12).FontWeight(600).TextColor(col).SingleLine()
			}
		})
		if cmBtn.Clicked() {
			p.wf.seq = seq
			a.pluginOpenCardFor(p, card)
		}

		ui.Box(c).Grow(1)

		if st.social.Comments > 0 {
			cmLbl := fmt.Sprintf("查看全部 %s 条评论", fqFormatCompactCount(st.social.Comments))
			viewCm := ui.ButtonBase(c.Key(key + ":viewcm")).Shrink(1).MinWidth(0).FocusRing(false).Label(tl(cmLbl))
			viewCm.Children(func() {
				ui.Text(c, tl(cmLbl)).FontSize(12).TextColor(onOff(viewCm.Hovered(), pal.text, pal.muted)).SingleLine().Shrink(1).MinWidth(0)
			})
			if viewCm.Clicked() {
				p.wf.seq = seq
				a.pluginOpenCardFor(p, card)
			}
		}
	})
}

func (a *app) pluginDeclarativeSocialCard(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, colW float32, seq *pluginCardList, ch plugin.ChannelSpec) {
	handle := insCardHandle(card)
	who := plugin.NoteUser{
		ID:    pluginFirstNonEmpty(card.AuthorID, handle),
		Name:  handle,
		Token: pluginFirstNonEmpty(card.AuthorToken, handle),
	}
	st := p.noteState(card.ID, &plugin.NoteSocial{
		AuthorID:     card.AuthorID,
		AuthorName:   handle,
		AuthorAvatar: card.AvatarURL,
		AuthorToken:  card.AuthorToken,
		Location:     card.Area,
		Likes:        int64(card.HeatValue),
		Comments:     insParseCount(card.Score),
	})
	pageAspect := ""
	if seq != nil {
		pageAspect = seq.cardAspect
	}
	aspect := ch.ClampCardAspect(card, p.manifest, pageAspect)
	title := pluginFirstNonEmpty(card.Title, card.Description, card.ID)
	caption := strings.TrimSpace(pluginFirstNonEmpty(card.Description, card.Title))
	ringFrom, ringTo, showRing := pluginCardRingColors(p, card)
	verified := pluginCardVerifiedKind(card)

	cardBox := ui.Column(c.Key(key)).Width(colW).Radius(12).Clip().Background(pal.raised).Border(1, pal.hairline)
	if cardBox.Hovered() {
		cardBox.Shadow(0, 8, 22, -8, pal.cardShadow)
	}
	cardBox.Children(func() {
		coverH := colW / aspect
		if ch.EffectiveView(p.manifest) == plugin.ChannelViewStream {
			coverH = min(coverH, float32(520))
		}
		mediaBtn := ui.ButtonBase(c.Key(key + ":media")).Width(colW).Height(coverH).Background(pal.well).Clip().
			Center().FocusRing(false).Label(rawStr(title))
		a.coverMenu(mediaBtn, p.img, card.PosterURL, p.id, title, card.ID)
		hovered := mediaBtn.Hovered()
		mediaBtn.Children(func() {
			if p.img != nil && card.PosterURL != "" {
				if bmp := p.img.getKeyed(insCoverCacheKey(card.PosterURL), card.PosterURL, insGridCoverEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp)).PassThrough()
				}
			}
			a.pluginRenderCardBadges(c, p, card, hovered)
			a.pluginCardHoverPreview(c, p, mediaBtn, card)
		})
		if mediaBtn.Clicked() {
			p.wf.seq = seq
			a.pluginOpenCardFor(p, card)
		}

		ui.Column(c.Key(key+"-body")).FillWidth().Padding(10, 12, 12, 12).Gap(8).Children(func() {
			ui.Row(c.Key(key + "-head")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				a.pluginPersonButton(c, p, key+":who", who, func(over bool) {
					a.pluginStoryAvatarWithColors(c, p, card.AvatarURL, handle, 22, ringFrom, ringTo, showRing)
					ui.Column(c).Gap(2).Shrink(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
							rawText(c, handle).FontSize(12.5).FontWeight(600).
								TextColor(onOff(over, pal.text, pal.strong)).SingleLine().Shrink(1).MinWidth(0)
							if verified != "" {
								pluginRenderCardVerifiedBadge(c, key+":verified", verified, 13)
							}
						})
						if sub := pluginCardMetaSubline(p, card); sub != "" {
							rawText(c, sub).FontSize(11).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
						}
					})
				})
				ui.Box(c).Grow(1)
				saveBtn := ui.ButtonBase(c.Key(key + ":save")).Shrink(0).Padding(4).Radius(6).
					Center().FocusRing(false).Label(tl("收藏"))
				if saveBtn.Hovered() {
					saveBtn.Background(pal.hover)
				}
				saveBtn.Children(func() {
					ui.Icon(c, onOff(st.social.Collected, iconInsBookmarkFill, iconInsBookmark)).Size(17, 17).
						TextColor(onOff(st.social.Collected, pal.strong, pal.muted)).
						AnimatePose(ui.Pose{Scale: onOff(saveBtn.Pressed(), float32(0.88), 1)}, ui.Snappy)
				})
				if saveBtn.Clicked() && p.hasCap(plugin.CapInteract) {
					a.pluginInteract(p, st, card.ID, plugin.InteractCollect)
				}
			})

			if caption != "" {
				capBtn := ui.ButtonBase(c.Key(key + ":cap")).Column().AlignItems(ui.Start).FillWidth().FocusRing(false).Label(rawStr(caption))
				capBtn.Children(func() {
					a.pluginNoteText(c, p, key+":cap-txt", caption, noteText{size: 13, weight: 400}).
						LineHeight(1.42).MaxLines(2).TextColor(onOff(capBtn.Hovered(), pal.strong, pal.text))
				})
				if capBtn.Clicked() {
					p.wf.seq = seq
					a.pluginOpenCardFor(p, card)
				}
			}

			a.pluginRenderCardActions(c, p, key, card, st, seq)
		})
	})
}

func (a *app) pluginSocialStreamView(c *ui.Context, p *pluginApp, ch plugin.ChannelSpec, l *pluginCardList, tabs []plugin.FilterOption, cur, prefix, owner string, innerW float32) {
	streamW := min(float32(470), innerW)
	ui.Column(c.Key(prefix + "-stream-col")).Width(innerW).Gap(16).Children(func() {
		ui.Column(c.Key(prefix + "-stream-tabs")).FillWidth().Children(func() {
			ui.Row(c).FillWidth().Height(40).Gap(24).AlignItems(ui.Center).Children(func() {
				if len(tabs) > 0 {
					for _, opt := range tabs {
						on := opt.Value == cur
						label := pluginFirstNonEmpty(opt.Label, opt.Value)
						b := ui.ButtonBase(c.Key(prefix + "-tab:" + ch.ID + ":" + opt.Value)).Column().Height(40).
							Justify(ui.SpaceBetween).AlignItems(ui.Center).FocusRing(false).Label(rawStr(label))
						hovered := b.Hovered()
						b.Children(func() {
							ui.Box(c).Height(2)
							rawText(c, label).FontSize(14.5).FontWeight(onOff(on, 700, 500)).
								TextColor(onOff(on, pal.strong, onOff(hovered, pal.text, pal.muted))).SingleLine()
							ui.Box(c).FillWidth().Height(2).Radius(1).Background(onOff(on, pal.strong, ui.Transparent))
						})
						switch {
						case b.Clicked() && on:
							a.pluginWaterfallRefresh(p, ch)
						case b.Clicked():
							if p.wf.tab == nil {
								p.wf.tab = map[string]string{}
							}
							p.wf.tab[ch.ID] = opt.Value
							a.pluginEnsureLoadedFor(p)
						}
					}
				} else if title := strings.TrimSpace(ch.Title); title != "" {
					rawText(c, title).FontSize(17).FontWeight(700).TextColor(pal.strong).SingleLine()
				}
				ui.Box(c).Grow(1)
			})
			ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
		})

		if a.pluginInsEmptyState(c, p, ch, l, prefix+":"+owner) {
			return
		}
		ui.Column(c.Key(prefix + "-stream-wrap")).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c.Key(prefix + "-stream-list:" + owner)).Width(streamW).Gap(20).Children(func() {
				for i, card := range l.items {
					a.pluginDeclarativeSocialCard(c, p, fmt.Sprintf("%s-stream:%s:%d:%s", prefix, owner, i, card.ID), card, streamW, l, ch)
				}
			})
		})
		a.pluginWaterfallFoot(c, p, prefix+":"+owner, l, func() { a.pluginWaterfallLoad(p, ch, true) })
	})
}

func (a *app) pluginInsHomeView(c *ui.Context, p *pluginApp, ch plugin.ChannelSpec, l *pluginCardList, tabs []plugin.FilterOption, cur, prefix, owner string, innerW float32) {
	ui.Column(c.Key(prefix + "-home-col")).Width(innerW).Gap(16).Children(func() {
		ui.Column(c.Key(prefix + "-home-tabs")).FillWidth().Children(func() {
			ui.Row(c).FillWidth().Height(40).Gap(24).AlignItems(ui.Center).Children(func() {
				for _, opt := range tabs {
					on := opt.Value == cur
					label := pluginFirstNonEmpty(opt.Label, opt.Value)
					b := ui.ButtonBase(c.Key(prefix + "-tab:" + ch.ID + ":" + opt.Value)).Column().Height(40).
						Justify(ui.SpaceBetween).AlignItems(ui.Center).FocusRing(false).Label(rawStr(label))
					hovered := b.Hovered()
					b.Children(func() {
						ui.Box(c).Height(2)
						rawText(c, label).FontSize(14.5).FontWeight(onOff(on, 700, 500)).
							TextColor(onOff(on, pal.strong, onOff(hovered, pal.text, pal.muted))).SingleLine()
						ui.Box(c).FillWidth().Height(2).Radius(1).Background(onOff(on, pal.strong, ui.Transparent))
					})
					switch {
					case b.Clicked() && on:
						a.pluginWaterfallRefresh(p, ch)
					case b.Clicked():
						if p.wf.tab == nil {
							p.wf.tab = map[string]string{}
						}
						p.wf.tab[ch.ID] = opt.Value
						a.pluginEnsureLoadedFor(p)
					}
				}
				ui.Box(c).Grow(1)
			})
			ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
		})

		if a.pluginInsEmptyState(c, p, ch, l, prefix+":"+owner) {
			return
		}
		a.pluginDeclarativeMasonry(c, p, prefix+"-home-grid:"+owner, l, l.items, innerW, ch)
		a.pluginWaterfallFoot(c, p, prefix+":"+owner, l, func() { a.pluginWaterfallLoad(p, ch, true) })
	})
}

func (a *app) pluginInsExploreView(c *ui.Context, p *pluginApp, ch plugin.ChannelSpec, l *pluginCardList, tabs []plugin.FilterOption, cur, prefix, owner string, innerW float32) {
	ui.Column(c.Key(prefix + "-explore-col")).Width(innerW).Gap(16).Children(func() {
		ui.Row(c.Key(prefix + "-tabs-bar")).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			if len(tabs) > 0 {
				ui.Row(c.Key(prefix + "-tabs")).Grow(1).Shrink(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					for _, opt := range tabs {
						on := opt.Value == cur
						label := pluginFirstNonEmpty(opt.Label, opt.Value)
						b := ui.ButtonBase(c.Key(prefix + "-tab:" + ch.ID + ":" + opt.Value)).Height(32).PaddingX(14).Radius(16).
							AlignItems(ui.Center).FocusRing(false).Label(rawStr(label))
						hovered := b.Hovered()
						b.Background(onOff(on, pal.well, onOff(hovered, pal.hover, ui.Transparent))).Children(func() {
							rawText(c, label).FontSize(13.5).FontWeight(onOff(on, 600, 400)).
								TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
						})
						switch {
						case b.Clicked() && on:
							a.pluginWaterfallRefresh(p, ch)
						case b.Clicked():
							if p.wf.tab == nil {
								p.wf.tab = map[string]string{}
							}
							p.wf.tab[ch.ID] = opt.Value
							a.pluginEnsureLoadedFor(p)
						}
					}
				})
			} else {
				ui.Box(c).Grow(1)
			}
		})
		if a.pluginInsEmptyState(c, p, ch, l, prefix+":"+owner) {
			return
		}
		a.pluginDeclarativeMasonry(c, p, prefix+"-explore-grid:"+owner, l, l.items, innerW, ch)
		a.pluginWaterfallFoot(c, p, prefix+":"+owner, l, func() { a.pluginWaterfallLoad(p, ch, true) })
	})
}

func (a *app) pluginInsReelsView(c *ui.Context, p *pluginApp, ch plugin.ChannelSpec, l *pluginCardList, prefix, owner string, innerW float32) {
	ui.Column(c.Key(prefix + "-reels-col")).Width(innerW).Gap(16).Children(func() {
		ui.Row(c.Key(prefix + "-reels-head")).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			rawText(c, pluginFirstNonEmpty(ch.Title, "Reels")).FontSize(18).FontWeight(700).TextColor(pal.strong)
			ui.Box(c).Grow(1)
			hasItems := len(l.items) > 0
			playBtn := ui.ButtonBase(c.Key(prefix + "-reels-playall")).Height(32).PaddingX(14).Gap(6).Radius(16).
				Row().AlignItems(ui.Center).FocusRing(false).Label(tl("连续播放")).Disabled(!hasItems)
			playBtn.Background(onOff(!hasItems, insBlue.Alpha(0.4), onOff(playBtn.Hovered(), insBlue.Alpha(0.88), insBlue)))
			playBtn.Children(func() {
				ui.Icon(c, iconPlay).Size(12, 12).TextColor(white)
				ui.Text(c, tl("连续播放")).FontSize(13).FontWeight(600).TextColor(white).SingleLine()
			})
			if playBtn.Clicked() && hasItems {
				p.wf.seq = l
				a.pluginOpenCardFor(p, l.items[0])
			}
		})

		if a.pluginInsEmptyState(c, p, ch, l, prefix+":"+owner) {
			return
		}
		reelsCh := ch
		if reelsCh.ViewOptions == nil {
			reelsCh.ViewOptions = &plugin.ChannelViewOptions{CardStyle: "reels"}
		} else if reelsCh.EffectiveCardStyle() == "" {
			cp := *reelsCh.ViewOptions
			cp.CardStyle = "reels"
			reelsCh.ViewOptions = &cp
		}
		a.pluginDeclarativeMasonry(c, p, prefix+"-reels-grid:"+owner, l, l.items, innerW, reelsCh)
		a.pluginWaterfallFoot(c, p, prefix+":"+owner, l, func() { a.pluginWaterfallLoad(p, ch, true) })
	})
}

func (a *app) pluginInsMeView(c *ui.Context, p *pluginApp, ch plugin.ChannelSpec, l *pluginCardList, tabs []plugin.FilterOption, cur, prefix, owner string, innerW float32) {
	gridW := min(float32(1180), innerW)
	if p.wf.insMeProf == nil {
		if p.authInfo.SignedIn {
			meName := pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID)
			p.wf.insMeProf = &pluginUserPage{
				who: plugin.NoteUser{
					ID:   pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID, "me"),
					Name: meName,
				},
			}
			a.pluginLoadUserProfile(p, p.wf.insMeProf)
		} else if !p.hasCap(plugin.CapCookieAuth) {
			if _, ok := p.inst.(plugin.Profiler); ok {
				p.wf.insMeProf = &pluginUserPage{
					who: plugin.NoteUser{
						ID:   "me",
						Name: pluginFirstNonEmpty(ch.Title, "me"),
					},
				}
				a.pluginLoadUserProfile(p, p.wf.insMeProf)
			}
		}
	}

	ui.Column(c.Key(prefix + "-me-wrap")).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Column(c.Key(prefix + "-me-col")).Width(gridW).Gap(18).Children(func() {
			a.pluginInsProfileHead(c, p, prefix+":me", p.wf.insMeProf, len(l.items), true)

			ui.Column(c.Key(prefix + "-me-tabs")).FillWidth().Children(func() {
				ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Row(c).Gap(32).AlignItems(ui.Stretch).Children(func() {
						for _, opt := range tabs {
							on := opt.Value == cur
							label := pluginFirstNonEmpty(opt.Label, opt.Value)
							b := ui.ButtonBase(c.Key(prefix + "-tab:" + ch.ID + ":" + opt.Value)).Column().Height(46).
								PaddingX(10).Justify(ui.SpaceBetween).AlignItems(ui.Center).FocusRing(false).Label(rawStr(label))
							hovered := b.Hovered()
							col := onOff(on, pal.strong, onOff(hovered, pal.text, pal.muted))
							b.Children(func() {
								ui.Box(c).FillWidth().Height(2).Background(onOff(on, pal.strong, ui.Transparent))
								ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
									ui.Icon(c, insMeTabIcon(opt.Value)).Size(14, 14).TextColor(col)
									rawText(c, label).FontSize(13).FontWeight(onOff(on, 600, 500)).TextColor(col).SingleLine()
								})
								ui.Box(c).Height(2)
							})
							switch {
							case b.Clicked() && on:
								a.pluginWaterfallRefresh(p, ch)
							case b.Clicked():
								if p.wf.tab == nil {
									p.wf.tab = map[string]string{}
								}
								p.wf.tab[ch.ID] = opt.Value
								a.pluginEnsureLoadedFor(p)
							}
						}
					})
					ui.Box(c).Grow(1)
				})
			})

			if a.pluginInsEmptyState(c, p, ch, l, prefix+":"+owner) {
				return
			}
			a.pluginDeclarativeMasonry(c, p, prefix+"-me-grid:"+owner, l, l.items, gridW, ch)
			a.pluginWaterfallFoot(c, p, prefix+":"+owner, l, func() { a.pluginWaterfallLoad(p, ch, true) })
		})
	})
}

func (a *app) pluginInsProfileHead(c *ui.Context, p *pluginApp, key string, up *pluginUserPage, fallbackPosts int, own bool) {
	var prof *plugin.UserProfile
	var name, avatar, handle string
	if up != nil {
		prof = up.prof
		name = up.who.Name
		handle = up.who.ID
	}
	if prof != nil {
		name = pluginFirstNonEmpty(prof.Name, name)
		avatar = prof.Avatar
		handle = pluginFirstNonEmpty(prof.RedID, handle, name)
	}
	if own && handle == "" {
		handle = pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID)
	}
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")

	ui.Row(c.Key(key+"-head")).Gap(44).Padding(16, 20, 8, 20).AlignItems(ui.Center).Children(func() {
		a.pluginInsStoryAvatar(c, p, avatar, pluginFirstNonEmpty(handle, name), 112, true)
		ui.Column(c).Gap(14).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				rawText(c, pluginFirstNonEmpty(handle, name)).FontSize(20).FontWeight(600).
					TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
				if own {
					sb := ui.ButtonBase(c.Key(key + "-settings")).Height(32).PaddingX(16).Radius(8).
						Center().FocusRing(false).Label(tl("账号设置"))
					sb.Background(onOff(sb.Hovered(), pal.hover, pal.well))
					sb.Children(func() {
						ui.Text(c, tl("账号设置")).FontSize(13.5).FontWeight(600).TextColor(pal.strong).SingleLine()
					})
					if sb.Clicked() {
						a.pluginOpenAuth(p)
					}
				} else if prof != nil && up != nil && p.hasCap(plugin.CapInteract) && prof.ID != p.authInfo.UserID {
					target := plugin.UserList(up.who)
					st := p.noteState(target, &plugin.NoteSocial{Following: prof.Following})
					following := st.social.Following
					label := onOff(following, "已关注", "关注")
					fb := ui.ButtonBase(c.Key(key + "-follow")).Height(32).PaddingX(18).Radius(8).
						Center().FocusRing(false).Label(tl(label))
					fb.Background(onOff(following,
						onOff(fb.Hovered(), pal.hover, pal.well),
						onOff(fb.Hovered(), insBlue.Alpha(0.88), insBlue)))
					fb.Children(func() {
						ui.Text(c, tl(label)).FontSize(14).FontWeight(600).
							TextColor(onOff(following, pal.strong, white)).SingleLine()
					})
					if fb.Clicked() {
						a.pluginInteract(p, st, target, plugin.InteractFollow)
					}
				}
			})

			switch {
			case up != nil && prof == nil && up.err != "":
				a.pluginErrorBanner(c, key+":prof", up.err, func() { a.pluginLoadUserProfile(p, up) })
			case up != nil && prof == nil:
				ui.Text(c, tl("载入中…")).FontSize(13).TextColor(pal.muted)
			case prof != nil:
				postsCount := prof.Posts
				if postsCount == 0 {
					postsCount = int64(fallbackPosts)
				}
				ui.Row(c).Gap(28).AlignItems(ui.Center).Children(func() {
					for _, stat := range []struct {
						n     int64
						label string
					}{{postsCount, "帖子"}, {prof.Fans, "粉丝"}, {prof.Follows, "关注"}} {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							rawText(c, fqFormatCompactCount(stat.n)).FontSize(15).FontWeight(600).TextColor(pal.strong)
							ui.Text(c, tl(stat.label)).FontSize(14).TextColor(pal.text)
						})
					}
				})
				ui.Column(c).Gap(4).Children(func() {
					if prof.Name != "" {
						rawText(c, prof.Name).FontSize(14.5).FontWeight(600).TextColor(pal.strong)
					}
					if prof.Desc != "" {
						rawText(c, prof.Desc).FontSize(14).LineHeight(1.5).TextColor(pal.text).Selectable()
					}
				})
			}
		})
	})
}

func (a *app) pluginInsUserView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	up, l := pg.user, pg.search
	inset, innerW := a.pluginWaterfallInner(c, p)
	gridW := min(float32(1180), innerW)
	prefix := "pl-" + p.id + "-user:" + up.who.ID
	a.pluginEnsureEmojis(p)
	a.registerBackToTopScroll(&l.scroll)

	mediaTab := "posts"
	if v := p.wf.insUserMediaTab[up.who.ID]; v != "" {
		mediaTab = v
	}

	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Padding(8, inset+barGutter, 28, inset).Gap(18).
		TrackScroll(&l.scroll).Children(func() {
		ui.Column(c.Key(prefix + "-wrap")).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c.Key(prefix + "-col")).Width(gridW).Gap(18).Children(func() {
				a.pluginInsProfileHead(c, p, prefix, up, len(l.items), false)

				ui.Column(c.Key(prefix + "-tabs")).FillWidth().Children(func() {
					ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Row(c).Gap(32).AlignItems(ui.Stretch).Children(func() {
							for _, tab := range []struct {
								id    string
								label string
								icon  *ui.SVG
							}{{"posts", "帖子", iconGridDense}, {"reels", "Reels", iconInsReels}} {
								on := mediaTab == tab.id
								b := ui.ButtonBase(c.Key(prefix + "-tab:" + tab.id)).Column().Height(46).
									PaddingX(12).Justify(ui.SpaceBetween).AlignItems(ui.Center).FocusRing(false).Label(tl(tab.label))
								hovered := b.Hovered()
								col := onOff(on, pal.strong, onOff(hovered, pal.text, pal.muted))
								b.Children(func() {
									ui.Box(c).FillWidth().Height(2).Background(onOff(on, pal.strong, ui.Transparent))
									ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
										ui.Icon(c, tab.icon).Size(14, 14).TextColor(col)
										ui.Text(c, tl(tab.label)).FontSize(13).FontWeight(onOff(on, 600, 500)).TextColor(col).SingleLine()
									})
									ui.Box(c).Height(2)
								})
								if b.Clicked() {
									if p.wf.insUserMediaTab == nil {
										p.wf.insUserMediaTab = map[string]string{}
									}
									p.wf.insUserMediaTab[up.who.ID] = tab.id
								}
							}
						})
						ui.Box(c).Grow(1)
					})
				})

				a.pluginErrorBanner(c, prefix+":notes", onOff(pluginGuestRefused(p, l), "", l.err), func() { a.pluginLoadSearchPage(p, pg, false) })

				shown := l.items
				if mediaTab == "reels" {
					var filtered []plugin.CatalogCard
					for _, card := range l.items {
						if insCardIsVideo(card) {
							filtered = append(filtered, card)
						}
					}
					shown = filtered
				}

				switch {
				case len(l.items) == 0 && (l.loading || !l.loaded && l.err == ""):
					ui.Text(c, tl("正在加载帖子…")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
				case len(shown) == 0 && l.loaded && l.err == "":
					ui.Text(c, tl("暂无帖子")).FontSize(13.5).TextColor(pal.muted).Padding(20, 0)
				case len(shown) > 0:
					a.pluginInsMasonry(c, p, prefix+"-grid:"+mediaTab, l, shown, gridW, mediaTab == "reels")
				}
				a.pluginWaterfallFoot(c, p, prefix+":foot", l, func() { a.pluginLoadSearchPage(p, pg, true) })
			})
		})
	})
}

func mergeInsNoteSocial(st *pluginNoteState, social *plugin.NoteSocial) {
	if st == nil || social == nil || st.detailMerged {
		return
	}
	st.detailMerged = true
	if social.AuthorID != "" {
		st.social.AuthorID = social.AuthorID
	}
	if social.AuthorName != "" {
		st.social.AuthorName = social.AuthorName
	}
	if social.AuthorAvatar != "" {
		st.social.AuthorAvatar = social.AuthorAvatar
	}
	if social.AuthorToken != "" {
		st.social.AuthorToken = social.AuthorToken
	}
	if social.TimeText != "" {
		st.social.TimeText = social.TimeText
	}
	if social.Location != "" {
		st.social.Location = social.Location
	}
	if len(social.Tags) > 0 {
		st.social.Tags = social.Tags
	}
	if len(social.AtUsers) > 0 {
		st.social.AtUsers = social.AtUsers
	}
	if !st.touched[plugin.InteractLike] {
		st.social.Liked = social.Liked
		st.social.Likes = social.Likes
	}
	if !st.touched[plugin.InteractCollect] {
		st.social.Collected = social.Collected
		st.social.Collects = social.Collects
	}
	if !st.touched[plugin.InteractFollow] {
		st.social.Following = social.Following
	}
	if social.Comments > st.social.Comments {
		st.social.Comments = social.Comments
	}
}

func (a *app) pluginInsNotePanel(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, detail *plugin.WorkDetail, cm *pluginComments, w float32) {
	var social *plugin.NoteSocial
	if detail != nil {
		social = detail.Social
	}
	st := p.noteState(card.ID, social)
	mergeInsNoteSocial(st, social)

	authorName, avatar := "", card.AvatarURL
	if len(card.Actors) > 0 {
		authorName = card.Actors[0]
	}
	var authorID, authorToken, loc, timeText string
	var at []plugin.NoteUser
	if st != nil {
		authorID = st.social.AuthorID
		authorName = pluginFirstNonEmpty(st.social.AuthorName, authorName)
		avatar = pluginFirstNonEmpty(st.social.AuthorAvatar, avatar)
		authorToken = st.social.AuthorToken
		loc = st.social.Location
		timeText = st.social.TimeText
		at = st.social.AtUsers
	}
	handle := strings.TrimPrefix(pluginFirstNonEmpty(authorID, card.AuthorID, authorName), "@")
	loc = pluginFirstNonEmpty(loc, card.Area)
	timeText = pluginFirstNonEmpty(timeText, card.TimeText)
	who := plugin.NoteUser{
		ID:    pluginFirstNonEmpty(authorID, card.AuthorID, handle),
		Name:  pluginFirstNonEmpty(handle, authorName),
		Token: pluginFirstNonEmpty(authorToken, card.AuthorToken, handle),
	}

	ui.Box(c.Key(key + "-rule")).Width(1).Background(pal.hairline)
	ui.Column(c.Key(key)).Width(w).Shrink(0).MinHeight(0).Background(pal.raised).Children(func() {
		ui.Row(c.Key(key+"-author")).Padding(14, 16).Gap(10).AlignItems(ui.Center).Children(func() {
			a.pluginPersonButton(c, p, key+"-who", who, func(hovered bool) {
				a.pluginInsStoryAvatar(c, p, avatar, handle, 34, true)
				ui.Column(c).Gap(1).Shrink(1).MinWidth(0).Children(func() {
					rawText(c, handle).FontSize(14).FontWeight(600).
						TextColor(onOff(hovered, pal.text, pal.strong)).SingleLine().Shrink(1).MinWidth(0)
					if loc != "" {
						rawText(c, loc).FontSize(12).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
					}
				})
			})
			ui.Box(c).Grow(1)
			if st != nil && p.hasCap(plugin.CapInteract) {
				following := st.social.Following
				label := onOff(following, "已关注", "关注")
				b := ui.ButtonBase(c.Key(key + "-follow")).Height(30).PaddingX(14).Radius(8).
					Center().FocusRing(false).Label(tl(label))
				b.Background(onOff(following,
					onOff(b.Hovered(), pal.hover, pal.well),
					onOff(b.Hovered(), insBlue.Alpha(0.88), insBlue)))
				b.Children(func() {
					ui.Text(c, tl(label)).FontSize(13.5).FontWeight(600).
						TextColor(onOff(following, pal.strong, white)).SingleLine()
				})
				if b.Clicked() {
					a.pluginInteract(p, st, card.ID, plugin.InteractFollow)
				}
			}
		})
		ui.Box(c).FillWidth().Height(1).Background(pal.hairline)

		ui.Scroll(c.Key(key+"-scroll")).Grow(1).MinHeight(0).Padding(14, 16, 16, 16).Gap(12).Children(func() {
			desc := pluginFirstNonEmpty(card.Description, card.Title)
			if detail != nil {
				desc = pluginFirstNonEmpty(detail.Description, detail.Card.Description, card.Description, detail.Card.Title, card.Title)
			}
			if desc != "" {
				ui.Column(c.Key(key + "-caption")).Gap(6).Children(func() {
					a.pluginNoteText(c, p, key+"-desc", desc, noteText{size: 14, at: at, links: true}).
						LineHeight(1.5).TextColor(pal.text).Selectable()
					if timeText != "" {
						rawText(c, timeText).FontSize(12).TextColor(pal.faint)
					}
				})
				ui.Box(c).FillWidth().Height(1).Background(pal.hairline)
			} else if timeText != "" {
				rawText(c, timeText).FontSize(12).TextColor(pal.faint)
			}
			if cm != nil {
				a.pluginNoteComments(c, p, cm, st)
			} else if detail == nil {
				ui.Text(c, tl("载入中…")).FontSize(13).TextColor(pal.muted)
			}
		})

		a.pluginInsNoteFooter(c, p, key+"-foot", card, cm, st)
	})
}

func (a *app) pluginInsNoteFooter(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, cm *pluginComments, st *pluginNoteState) {
	_, canPost := p.commentsPoster()
	interact := p.hasCap(plugin.CapInteract)
	s := plugin.NoteSocial{Likes: int64(card.HeatValue), Comments: insParseCount(card.Score)}
	if st != nil {
		s = st.social
	}
	needAuth := !p.authInfo.SignedIn && p.hasCap(plugin.CapCookieAuth)
	composing := cm != nil && canPost && !needAuth &&
		(c.Focused(cm.inputBox) || cm.wantFocus || cm.replyTo != "" || strings.TrimSpace(cm.draft) != "")

	ui.Box(c.Key(key + "-rule")).FillWidth().Height(1).Background(pal.hairline)
	ui.Column(c.Key(key)).Padding(10, 14, 10, 14).Gap(6).Children(func() {
		if st != nil && st.err != "" {
			rawText(c, st.err).FontSize(12).TextColor(pal.danger).MaxLines(2)
		}
		if cm != nil && cm.postErr != "" {
			ui.Text(c, tl("发布失败："+cm.postErr)).FontSize(12).TextColor(pal.danger).MaxLines(2)
		}
		if composing && cm.replyTo != "" {
			ui.Row(c.Key(key + "-reply")).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("回复 @"+cm.replyName)).FontSize(12).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0).SingleLine()
				if iconButton(c.Key(key+"-rep-cancel"), iconClose, 12, pal.muted, "取消").Clicked() {
					cm.replyTo, cm.replyName = "", ""
				}
			})
		}

		ui.Row(c.Key(key + "-row")).Gap(onOff(composing, float32(8), float32(12))).AlignItems(ui.Center).Children(func() {
			switch {
			case needAuth:
				authBtn := ui.ButtonBase(c.Key(key+"-signin-cm")).Row().Grow(1).MinWidth(0).Height(36).Radius(18).
					Padding(0, 12).Gap(6).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl("登录后参与评论…"))
				authBtn.Background(onOff(authBtn.Hovered(), pal.hover, pal.well)).Border(1, pal.hairline).Children(func() {
					ui.Icon(c, iconSmile).Size(16, 16).TextColor(pal.muted)
					ui.Text(c, tl("登录后参与评论…")).FontSize(13.5).
						TextColor(onOff(authBtn.Hovered(), pal.strong, pal.muted)).SingleLine()
				})
				if authBtn.Clicked() {
					a.pluginOpenAuth(p)
				}
			case cm != nil && canPost:
				ui.Row(c.Key(key+"-composer")).Grow(1).MinWidth(0).Height(36).Radius(18).Padding(0, 12).Gap(6).
					AlignItems(ui.Center).Background(pal.well).
					Border(1, onOff(composing, insBlue.Alpha(0.65), pal.hairline)).Children(func() {
					ui.Icon(c, iconSmile).Size(16, 16).TextColor(pal.muted)
					in := ui.TextInputBase(c.Key(key+"-input"), &cm.draft).Bind(&cm.inputBox).Grow(1).MinWidth(0).
						Placeholder(tl("添加评论…")).FontSize(13.5).Label(tl("评论输入框"))
					if cm.wantFocus {
						in.Focus()
						cm.wantFocus = false
					}
					if in.Submitted() {
						a.pluginPostComment(p, cm)
					}
				})
			default:
				ui.Box(c).Grow(1)
			}

			if composing {
				empty := strings.TrimSpace(cm.draft) == ""
				postBtn := ui.ButtonBase(c.Key(key + "-post")).Height(34).PaddingX(14).Radius(17).Shrink(0).
					Center().FocusRing(false).Label(tl("发布")).Disabled(cm.sending || empty)
				postBtn.Background(onOff(empty, pal.well, onOff(postBtn.Hovered(), insBlue.Alpha(0.88), insBlue)))
				if empty {
					postBtn.Border(1, pal.hairline)
				}
				postBtn.Children(func() {
					ui.Text(c, tl(onOff(cm.sending, "…", "发布"))).FontSize(13.5).FontWeight(600).
						TextColor(onOff(empty, pal.muted, white)).SingleLine()
				})
				if postBtn.Clicked() {
					a.pluginPostComment(p, cm)
				}
				return
			}

			ui.Row(c.Key(key + "-actions")).Gap(12).Shrink(0).AlignItems(ui.Center).Children(func() {
				likeBtn := ui.ButtonBase(c.Key(key + "-like")).Row().Gap(4).AlignItems(ui.Center).FocusRing(false).Label(tl("赞"))
				likeBtn.Children(func() {
					ui.Icon(c, onOff(s.Liked, iconHeartFill, iconHeart)).Size(20, 20).
						TextColor(onOff(s.Liked, insLikeRed, pal.text)).
						AnimatePose(ui.Pose{Scale: onOff(likeBtn.Pressed(), float32(0.88), 1)}, ui.Snappy)
					if s.Likes > 0 {
						rawText(c, fqFormatCompactCount(s.Likes)).FontSize(13).FontWeight(500).TextColor(pal.text).SingleLine()
					}
				})
				if likeBtn.Clicked() && interact && st != nil {
					a.pluginInteract(p, st, card.ID, plugin.InteractLike)
				}

				cmBtn := ui.ButtonBase(c.Key(key + "-comment")).Row().Gap(4).AlignItems(ui.Center).FocusRing(false).Label(tl("评论"))
				cmBtn.Children(func() {
					ui.Icon(c, iconCommentLine).Size(20, 20).TextColor(pal.text).
						AnimatePose(ui.Pose{Scale: onOff(cmBtn.Pressed(), float32(0.88), 1)}, ui.Snappy)
					if s.Comments > 0 {
						rawText(c, fqFormatCompactCount(s.Comments)).FontSize(13).FontWeight(500).TextColor(pal.text).SingleLine()
					}
				})
				if cmBtn.Clicked() {
					if needAuth {
						a.pluginOpenAuth(p)
					} else if cm != nil && canPost {
						cm.wantFocus = true
					}
				}

				saveBtn := ui.ButtonBase(c.Key(key + "-collect")).Center().FocusRing(false).Label(tl("收藏"))
				saveBtn.Children(func() {
					ui.Icon(c, onOff(s.Collected, iconInsBookmarkFill, iconInsBookmark)).Size(20, 20).
						TextColor(onOff(s.Collected, pal.strong, pal.text)).
						AnimatePose(ui.Pose{Scale: onOff(saveBtn.Pressed(), float32(0.88), 1)}, ui.Snappy)
				})
				if saveBtn.Clicked() && interact && st != nil {
					a.pluginInteract(p, st, card.ID, plugin.InteractCollect)
				}
			})
		})
	})
}
