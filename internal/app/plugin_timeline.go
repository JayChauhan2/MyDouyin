package app

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/plugin"
)

// plugin_timeline.go is the desktop for a plugin whose manifest says
// "layout": "timeline" (MyTwitter), aligned with x.com: a 3-column desktop
// shell (floating channel dock on the left, 600px hairline-bordered stream in
// the center with pinned 53px sticky headers, and a 340px right sidebar with
// search, sign-in card, and trend shortcuts), single-column tweet rows with
// 1/2/3/4 photo grids, video/GIF cards, structured quote-tweet cards, and a
// 5-group engagement bar, plus single-column thread detail (with inline
// native video stage, reply composer, and vertical thread connector rails),
// search, and x.com user profiles (3:1 banner, overlapping avatar, 帖子/媒体 tabs).

const (
	timelineColW       = 600 // 598px inner + 2x1px hairline borders at 100%
	timelineRailW      = 340
	timelineColGap     = 28
	timelineWideMin    = 1000
	timelineMediumMin  = 620
	timelineHeaderH    = 53
	timelineAvatarSize = 40
	timelineAvatarGap  = 12
	timelineGridEdge   = 1080 // >2x Retina pixel density for 2/3/4-photo grid & quote previews
)

var (
	timelineLikeColor    = ui.Hex("#F91880")
	timelineRepostColor  = ui.Hex("#00BA7C")
	timelineBlue         = ui.Hex("#1D9BF0")
	timelineGoldVerified = ui.Hex("#E2B719")
	timelineGovVerified  = ui.Hex("#829AAB")

	iconHomeTimeline  = strokeIcon(`<path d="M3 10.5L12 3l9 7.5"/><path d="M5.5 9.5V20a1 1 0 0 0 1 1h4v-6h3v6h4a1 1 0 0 0 1-1V9.5"/>`)
	iconRepost        = strokeIcon(`<path d="M17 2l4 4-4 4"/><path d="M3 11V9a4 4 0 0 1 4-4h14"/><path d="M7 22l-4-4 4-4"/><path d="M21 13v2a4 4 0 0 1-4 4H3"/>`)
	iconBookmark      = strokeIcon(`<path d="M6 3h12a1 1 0 0 1 1 1v17l-7-4-7 4V4a1 1 0 0 1 1-1z"/>`)
	iconBookmarkFill  = fillIcon(`<path d="M6 3h12a1 1 0 0 1 1 1v17l-7-4-7 4V4a1 1 0 0 1 1-1z"/>`)
	iconViews         = strokeIcon(`<path d="M5 20v-7"/><path d="M10 20V4"/><path d="M15 20v-11"/><path d="M20 20v-4"/>`)
	iconLocationPin   = strokeIcon(`<path d="M12 21s-6-5.2-6-10a6 6 0 1 1 12 0c0 4.8-6 10-6 10z"/><circle cx="12" cy="11" r="2.2"/>`)
	iconVerifiedBadge = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 22 22" fill="currentColor"><path fill-rule="evenodd" clip-rule="evenodd" d="M20.396 11c-.018-.646-.215-1.275-.57-1.816-.354-.54-.852-.972-1.438-1.246.223-.607.27-1.264.14-1.897-.131-.634-.437-1.218-.882-1.687-.47-.445-1.053-.75-1.687-.882-.633-.13-1.29-.083-1.897.14-.273-.587-.704-1.086-1.245-1.44S11.647 1.62 11 1.604c-.646.017-1.273.213-1.813.568s-.969.854-1.24 1.44c-.608-.223-1.267-.272-1.902-.14-.635.13-1.22.436-1.69.882-.445.47-.749 1.055-.878 1.688-.13.633-.08 1.29.144 1.896-.587.274-1.087.705-1.443 1.245-.356.54-.555 1.17-.574 1.817.02.647.218 1.276.574 1.817.356.54.856.972 1.443 1.245-.224.606-.274 1.263-.144 1.896.13.634.433 1.218.877 1.688.47.443 1.054.747 1.687.878.633.132 1.29.084 1.897-.136.274.586.705 1.084 1.246 1.439.54.354 1.17.551 1.816.569.647-.016 1.276-.213 1.817-.567s.972-.854 1.245-1.44c.604.239 1.266.296 1.903.164.636-.132 1.22-.447 1.68-.907.46-.46.776-1.044.908-1.681s.075-1.299-.165-1.903c.586-.274 1.084-.705 1.439-1.246.354-.54.551-1.17.569-1.816zM9.662 14.85l-3.429-3.428 1.293-1.302 2.072 2.072 4.4-4.794 1.347 1.246z"/></svg>`))

	timelineTokenRe = regexp.MustCompile(`(^|[\s(（\[【,;，。！？:：])(#[\p{L}\p{N}_]+|@[A-Za-z0-9_]{1,30})`)
)

// pluginTimeline holds desktop state specific to a timeline plugin.
type pluginTimeline struct {
	composerDraft    string
	composerBox      ui.Handle
	composerBusy     bool
	composerErr      string
	replyFocusID     string
	detailScroll     ui.ScrollState
	detailOwner      string
	autoTranslateOff bool
	transOverride    map[string]int8
	transFetched     map[string]*plugin.PostTranslation
	transBusy        map[string]bool
	transErr         map[string]string
	selfProf         *pluginUserPage
	selfProfUser     string
}

func timelineShellDims(avail, s float32) (wide, medium bool, centerOuterW, railW, gap float32) {
	wide = avail >= timelineWideMin
	medium = !wide && avail >= timelineMediumMin
	wantCenter := tlPx(timelineColW, s)
	if wide {
		wantRail := tlPx(timelineRailW, 1+(s-1)*0.75)
		gap = tlPx(timelineColGap, 1+(s-1)*0.5)
		usable := avail - 24
		if usable >= wantCenter+gap+wantRail {
			centerOuterW = wantCenter
			railW = wantRail
		} else {
			railW = min(wantRail, max(float32(320), usable-gap-min(wantCenter, float32(680))))
			centerOuterW = min(wantCenter, max(float32(520), usable-gap-railW))
		}
		return true, false, centerOuterW, railW, gap
	}
	if medium {
		centerOuterW = min(wantCenter, max(float32(320), avail-16))
		return false, true, centerOuterW, 0, 0
	}
	centerOuterW = max(float32(320), avail)
	return false, false, centerOuterW, 0, 0
}

var timelineLangNames = map[string]string{
	"en": "英语",
	"ja": "日语",
	"ko": "韩语",
	"es": "西班牙语",
	"fr": "法语",
	"de": "德语",
	"ru": "俄语",
	"pt": "葡萄牙语",
	"it": "意大利语",
	"ar": "阿拉伯语",
	"tr": "土耳其语",
	"vi": "越南语",
	"th": "泰语",
	"id": "印尼语",
	"nl": "荷兰语",
	"pl": "波兰语",
	"uk": "乌克兰语",
	"hi": "印地语",
}

func (p *pluginApp) translator() (plugin.Translator, bool) {
	if p == nil || p.inst == nil {
		return nil, false
	}
	tr, ok := p.inst.(plugin.Translator)
	return tr, ok
}

func (p *pluginApp) supportsTranslate() bool {
	_, ok := p.translator()
	return ok
}

func timelineTransLangName(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if i := strings.IndexAny(code, "-_"); i > 0 {
		code = code[:i]
	}
	return timelineLangNames[code]
}

func timelineTransAttribution(tr *plugin.PostTranslation) string {
	provider := "Grok"
	langName := ""
	if tr != nil {
		provider = pluginFirstNonEmpty(tr.Provider, "Grok")
		langName = timelineTransLangName(tr.SourceLang)
	}
	if langName != "" {
		if uiEnglish.Load() {
			return fmt.Sprintf("Translated from %s by %s", tl(langName), provider)
		}
		return fmt.Sprintf("由 %s 翻译自%s", provider, langName)
	}
	if uiEnglish.Load() {
		return fmt.Sprintf("Translated by %s", provider)
	}
	return fmt.Sprintf("由 %s 翻译", provider)
}

func timelineLooksForeignText(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	if uiEnglish.Load() {
		foreign := 0
		for _, r := range s {
			if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Cyrillic, unicode.Arabic) {
				foreign++
				if foreign >= 2 {
					return true
				}
			}
		}
		return false
	}
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return false
		}
	}
	foreign := 0
	for _, tok := range strings.Fields(s) {
		if strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://") {
			continue
		}
		for _, r := range tok {
			if unicode.In(r, unicode.Latin, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Cyrillic, unicode.Arabic) {
				foreign++
				if foreign >= 4 {
					return true
				}
			}
		}
	}
	return false
}

type timelineTransView struct {
	text      string
	tr        *plugin.PostTranslation
	showTrans bool
}

func pluginTimelineResolveTrans(p *pluginApp, cacheKey, origText string, inlineTr *plugin.PostTranslation) timelineTransView {
	origTrim := strings.TrimSpace(origText)
	tr := inlineTr
	if p != nil && p.tl.transFetched != nil {
		if fetched := p.tl.transFetched[cacheKey]; fetched != nil {
			tr = fetched
		}
	}
	if tr != nil {
		t := strings.TrimSpace(tr.Text)
		if t == "" || t == origTrim {
			tr = nil
		}
	}
	var ov int8
	if p != nil && p.tl.transOverride != nil {
		ov = p.tl.transOverride[cacheKey]
	}
	showTrans := false
	if tr != nil {
		switch {
		case ov > 0:
			showTrans = true
		case ov < 0:
			showTrans = false
		default:
			showTrans = p == nil || !p.tl.autoTranslateOff
			if showTrans && uiEnglish.Load() && strings.EqualFold(strings.TrimSpace(tr.SourceLang), "en") {
				showTrans = false
			}
		}
	}
	shown := origText
	if showTrans && tr != nil {
		shown = strings.TrimSpace(tr.Text)
	}
	return timelineTransView{text: shown, tr: tr, showTrans: showTrans}
}

func (a *app) pluginTimelineFetchTranslation(p *pluginApp, cacheKey, targetID string) {
	tr, ok := p.translator()
	if !ok || strings.TrimSpace(targetID) == "" {
		return
	}
	if p.tl.transBusy == nil {
		p.tl.transBusy = map[string]bool{}
	}
	if p.tl.transBusy[cacheKey] {
		return
	}
	p.tl.transBusy[cacheKey] = true
	if p.tl.transErr != nil {
		delete(p.tl.transErr, cacheKey)
	}
	destLang := onOff(uiEnglish.Load(), "en", "zh")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		res, err := tr.Translate(ctx, targetID, destLang)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) {
				return
			}
			delete(p.tl.transBusy, cacheKey)
			if err != nil {
				if p.tl.transErr == nil {
					p.tl.transErr = map[string]string{}
				}
				p.tl.transErr[cacheKey] = err.Error()
				return
			}
			if strings.TrimSpace(res.Text) == "" {
				if p.tl.transErr == nil {
					p.tl.transErr = map[string]string{}
				}
				p.tl.transErr[cacheKey] = tl("翻译失败")
				return
			}
			if p.tl.transFetched == nil {
				p.tl.transFetched = map[string]*plugin.PostTranslation{}
			}
			cp := res
			p.tl.transFetched[cacheKey] = &cp
			if p.tl.transOverride == nil {
				p.tl.transOverride = map[string]int8{}
			}
			p.tl.transOverride[cacheKey] = 1
		})
	}()
}

func (a *app) pluginTimelineTransBar(
	c *ui.Context,
	p *pluginApp,
	key, cacheKey, origText string,
	tv timelineTransView,
	translatable bool,
	targetID string,
	isBio, shortShowLabel bool,
) {
	if strings.TrimSpace(origText) == "" {
		return
	}
	s := p.uiScale()
	accent := pluginTimelineAccent(p)
	barFont := tlFont(12.5, s)
	switch {
	case tv.tr != nil && tv.showTrans:
		ui.Row(c.Key(key)).Gap(tlPx(5, s)).Margin(tlPx(3, s), 0, 0, 0).AlignItems(ui.Center).Wrap().Children(func() {
			rawText(c, timelineTransAttribution(tv.tr)).FontSize(barFont).TextColor(pal.muted)
			rawText(c, "·").FontSize(barFont).TextColor(pal.muted)
			btn := ui.ButtonBase(c.Key(key + "-orig")).FocusRing(false).Label(tl("显示原文"))
			btn.Children(func() {
				ui.Text(c, tl("显示原文")).FontSize(barFont).FontWeight(500).
					TextColor(hoverLinkInk(accent, btn.Hovered())).SingleLine()
			})
			if btn.Clicked() {
				if p.tl.transOverride == nil {
					p.tl.transOverride = map[string]int8{}
				}
				p.tl.transOverride[cacheKey] = -1
			}
		})
	case tv.tr != nil && !tv.showTrans:
		lbl := onOff(shortShowLabel, "显示翻译", "显示翻译后的帖子")
		ui.Row(c.Key(key)).Margin(tlPx(3, s), 0, 0, 0).AlignItems(ui.Center).Children(func() {
			btn := ui.ButtonBase(c.Key(key + "-show")).FocusRing(false).Label(tl(lbl))
			btn.Children(func() {
				ui.Text(c, tl(lbl)).FontSize(barFont).FontWeight(500).
					TextColor(hoverLinkInk(accent, btn.Hovered())).SingleLine()
			})
			if btn.Clicked() {
				if p.tl.transOverride == nil {
					p.tl.transOverride = map[string]int8{}
				}
				p.tl.transOverride[cacheKey] = 1
			}
		})
	case strings.TrimSpace(targetID) != "" && (translatable || timelineLooksForeignText(origText)) && p.supportsTranslate():
		busy := p.tl.transBusy != nil && p.tl.transBusy[cacheKey]
		errMsg := ""
		if p.tl.transErr != nil {
			errMsg = p.tl.transErr[cacheKey]
		}
		ui.Row(c.Key(key)).Gap(tlPx(8, s)).Margin(tlPx(3, s), 0, 0, 0).AlignItems(ui.Center).Wrap().Children(func() {
			if busy {
				ui.Text(c, tl("正在翻译…")).FontSize(barFont).TextColor(pal.muted)
				return
			}
			lbl := onOff(isBio, "翻译简介", "翻译帖子")
			btn := ui.ButtonBase(c.Key(key + "-fetch")).FocusRing(false).Label(tl(lbl))
			btn.Children(func() {
				ui.Text(c, tl(lbl)).FontSize(barFont).FontWeight(500).
					TextColor(hoverLinkInk(accent, btn.Hovered())).SingleLine()
			})
			if btn.Clicked() {
				a.pluginTimelineFetchTranslation(p, cacheKey, targetID)
			}
			if errMsg != "" {
				rawText(c, errMsg).FontSize(tlFont(12, s)).TextColor(pal.danger).SingleLine()
			}
		})
	}
}

func (a *app) pluginTimelineAutoTranslateToggle(c *ui.Context, p *pluginApp, key string) {
	s := p.uiScale()
	accent := pluginTimelineAccent(p)
	on := !p.tl.autoTranslateOff
	statusLbl := onOff(on, "已开启", "已关闭")
	h := tlPx(28, s)
	b := ui.ButtonBase(c.Key(key)).Row().Height(h).PaddingX(tlPx(10, s)).Gap(tlPx(5, s)).Radius(h / 2).
		AlignItems(ui.Center).FocusRing(false).Label(tl("自动翻译"))
	if on {
		b.Background(onOff(b.Hovered(), accent.Alpha(0.20), accent.Alpha(0.12))).
			Border(1, accent.Alpha(0.35))
	} else {
		b.Background(onOff(b.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
	}
	b.Children(func() {
		ui.Text(c, tl("自动翻译")).FontSize(tlFont(12, s)).FontWeight(600).
			TextColor(onOff(on, accent, pal.muted)).SingleLine()
		ui.Text(c, tl(statusLbl)).FontSize(tlFont(11.5, s)).FontWeight(600).
			TextColor(onOff(on, accent, pal.faint)).SingleLine()
	})
	if b.Clicked() {
		p.tl.autoTranslateOff = !p.tl.autoTranslateOff
		p.tl.transOverride = nil
	}
}

func (a *app) pluginTimelinePrefsCard(c *ui.Context, p *pluginApp, key string) {
	s := p.uiScale()
	accent := pluginTimelineAccent(p)
	on := !p.tl.autoTranslateOff
	statusLbl := onOff(on, "已开启", "已关闭")

	ui.Column(c.Key(key)).FillWidth().Radius(16).Border(1, pal.hairline).Background(pal.raised).Clip().Children(func() {
		b := ui.ButtonBase(c.Key(key+"-autotrans")).Row().FillWidth().
			Padding(tlPx(12, s), tlPx(16, s)).Gap(tlPx(10, s)).AlignItems(ui.Center).Justify(ui.SpaceBetween).
			FocusRing(false).Label(tl("自动翻译"))
		b.Background(onOff(b.Hovered(), pal.hover, ui.Transparent)).Children(func() {
			ui.Text(c, tl("自动翻译")).FontSize(tlFont(15, s)).FontWeight(700).TextColor(pal.strong).SingleLine()
			badgeH := tlPx(24, s)
			ui.Box(c).Height(badgeH).PaddingX(tlPx(10, s)).Radius(badgeH/2).Center().
				Background(onOff(on, accent.Alpha(0.16), pal.pillBg)).
				Border(1, onOff(on, accent.Alpha(0.4), pal.hairline)).Children(func() {
				ui.Text(c, tl(statusLbl)).FontSize(tlFont(12, s)).FontWeight(700).
					TextColor(onOff(on, accent, pal.muted)).SingleLine()
			})
		})
		if b.Clicked() {
			p.tl.autoTranslateOff = !p.tl.autoTranslateOff
			p.tl.transOverride = nil
		}

		ui.Box(c).Height(1).Background(pal.hairline)

		ui.Column(c.Key(key+"-scale")).FillWidth().Padding(tlPx(12, s), tlPx(16, s)).Gap(tlPx(8, s)).Children(func() {
			ui.Text(c, tl("显示大小")).FontSize(tlFont(14.5, s)).FontWeight(700).TextColor(pal.strong).SingleLine()
			a.pluginScalePills(c, p, key+"-sc", accent)
		})
	})
}

func (a *app) pluginTimelineIsWide(c *ui.Context) bool {
	winW, _ := a.roomSize(c)
	return winW-a.pageLeft() >= timelineWideMin
}

type timelineTrendItem struct {
	tab   string
	title string
	meta  string
}

var timelineTrends = []timelineTrendItem{
	{tab: "trending", title: "热门趋势", meta: "趋势 · 全球"},
	{tab: "AI", title: "AI · 科技热门", meta: "科技 · 热门"},
	{tab: "Technology", title: "Technology · 科技", meta: "科技"},
	{tab: "News", title: "News · 全球资讯", meta: "资讯"},
	{tab: "Gaming", title: "Gaming · 游戏", meta: "游戏"},
	{tab: "Sports", title: "Sports · 体育", meta: "体育"},
	{tab: "Music", title: "Music · 音乐", meta: "音乐"},
}

func pluginIsTimeline(p *pluginApp) bool {
	return p != nil && p.manifest.Layout == plugin.LayoutTimeline
}

func pluginIsSocialFeed(p *pluginApp) bool {
	return pluginIsWaterfall(p) || pluginIsTimeline(p)
}

func pluginTimelineDockIcon(id string) *ui.SVG {
	switch id {
	case "home":
		return iconHomeTimeline
	case "explore":
		return iconSearch
	case "video":
		return iconFilm
	case "bookmarks":
		return iconBookmark
	case "me":
		return iconUser
	default:
		return iconGrid
	}
}

func pluginTimelineAccent(p *pluginApp) ui.Color {
	if p != nil && strings.EqualFold(strings.TrimSpace(p.manifest.AccentColor), "#1D9BF0") {
		return pal.accent
	}
	return timelineBlue
}

func (a *app) pluginTimelineSelectExploreTab(p *pluginApp, tabVal string) {
	if p == nil {
		return
	}
	for len(p.stack) > 0 {
		a.pluginPopFor(p)
	}
	p.root = pluginRootTimeline
	p.wf.chanID = "explore"
	if p.wf.tab == nil {
		p.wf.tab = map[string]string{}
	}
	p.wf.tab["explore"] = tabVal
	p.wf.scrollOwner = ""
	a.pluginEnsureLoadedFor(p)
}

// pluginTimelineNoteState returns or creates shared optimistic engagement state
// for card.ID, enriching read-only metadata when detail arrives without
// overwriting local optimistic toggles.
func (p *pluginApp) timelineNoteState(card plugin.CatalogCard, detail *plugin.WorkDetail) *pluginNoteState {
	var initSocial *plugin.NoteSocial
	switch {
	case detail != nil && detail.Social != nil:
		cp := *detail.Social
		cp.AuthorVerified = pluginFirstNonEmpty(cp.AuthorVerified, detail.Card.AuthorVerified, card.AuthorVerified)
		cp.AuthorAvatarSquare = cp.AuthorAvatarSquare || detail.Card.AuthorAvatarSquare || card.AuthorAvatarSquare
		initSocial = &cp
	case card.Social != nil:
		cp := *card.Social
		cp.AuthorVerified = pluginFirstNonEmpty(cp.AuthorVerified, card.AuthorVerified)
		cp.AuthorAvatarSquare = cp.AuthorAvatarSquare || card.AuthorAvatarSquare
		initSocial = &cp
	default:
		initSocial = &plugin.NoteSocial{
			AuthorID:           card.AuthorID,
			AuthorToken:        card.AuthorToken,
			AuthorHandle:       card.AuthorHandle,
			AuthorAvatar:       card.AvatarURL,
			AuthorVerified:     card.AuthorVerified,
			AuthorAvatarSquare: card.AuthorAvatarSquare,
			TimeText:           card.TimeText,
			Likes:              int64(card.HeatValue),
		}
		if len(card.Actors) > 0 {
			initSocial.AuthorName = card.Actors[0]
		}
	}
	st := p.noteState(card.ID, initSocial)
	if st == nil {
		return nil
	}
	if detail != nil {
		s := &st.social
		if ds := detail.Social; ds != nil {
			s.AuthorID = pluginFirstNonEmpty(ds.AuthorID, s.AuthorID)
			s.AuthorToken = pluginFirstNonEmpty(ds.AuthorToken, s.AuthorToken)
			s.AuthorName = pluginFirstNonEmpty(ds.AuthorName, s.AuthorName)
			s.AuthorHandle = pluginFirstNonEmpty(ds.AuthorHandle, s.AuthorHandle)
			s.AuthorAvatar = pluginFirstNonEmpty(ds.AuthorAvatar, s.AuthorAvatar)
			s.AuthorVerified = pluginFirstNonEmpty(ds.AuthorVerified, s.AuthorVerified)
			s.AuthorAvatarSquare = s.AuthorAvatarSquare || ds.AuthorAvatarSquare
			s.TimeText = pluginFirstNonEmpty(ds.TimeText, s.TimeText)
			if len(s.AtUsers) == 0 && len(ds.AtUsers) > 0 {
				s.AtUsers = ds.AtUsers
			}
			if s.Views == 0 && ds.Views > 0 {
				s.Views = ds.Views
			}
			if s.Comments == 0 && ds.Comments > 0 {
				s.Comments = ds.Comments
			}
			if s.Shares == 0 && ds.Shares > 0 {
				s.Shares = ds.Shares
			}
			if s.Collects == 0 && ds.Collects > 0 {
				s.Collects = ds.Collects
			}
			if s.Likes == 0 && ds.Likes > 0 {
				s.Likes = ds.Likes
			}
		}
		s.AuthorID = pluginFirstNonEmpty(s.AuthorID, detail.Card.AuthorID)
		s.AuthorHandle = pluginFirstNonEmpty(s.AuthorHandle, detail.Card.AuthorHandle)
		s.AuthorVerified = pluginFirstNonEmpty(s.AuthorVerified, detail.Card.AuthorVerified)
		s.AuthorAvatarSquare = s.AuthorAvatarSquare || detail.Card.AuthorAvatarSquare
	}
	return st
}

func timelineAuthorBadge(card plugin.CatalogCard, social *plugin.NoteSocial) (verified string, square bool) {
	if social != nil {
		verified = strings.TrimSpace(social.AuthorVerified)
	}
	verified = pluginFirstNonEmpty(verified, card.AuthorVerified)
	square = (social != nil && social.AuthorAvatarSquare) || card.AuthorAvatarSquare || strings.EqualFold(verified, "business")
	return verified, square
}

func pluginTimelineVerifiedBadge(c *ui.Context, key, verified string, size float32) {
	var col ui.Color
	var lbl string
	switch strings.ToLower(strings.TrimSpace(verified)) {
	case "blue":
		col = timelineBlue
		lbl = "蓝V认证"
	case "business":
		col = timelineGoldVerified
		lbl = "企业认证"
	case "government":
		col = timelineGovVerified
		lbl = "政府认证"
	default:
		return
	}
	ui.Box(c.Key(key)).Size(size, size).Shrink(0).Center().Label(tl(lbl)).Children(func() {
		ui.Icon(c, iconVerifiedBadge).Size(size, size).TextColor(col)
	})
}

func (a *app) pluginTimelineAvatar(c *ui.Context, p *pluginApp, avatarURL, author string, size float32, square bool) {
	key := "@cmav:" + avatarURL
	edge := avatarEdge
	if size > 56 {
		key = "@cmav320:" + avatarURL
		edge = thumbEdge
	}
	radius := size / 2
	if square {
		radius = max(float32(4), float32(math.Round(float64(size*0.22))))
	}
	box := ui.Box(c.Key("tlav:"+avatarURL+":"+author)).Size(size, size).Radius(radius).Clip().Background(pal.pillBg).Center()
	box.Children(func() {
		if avatarURL != "" && p.img != nil {
			if bmp := p.img.getKeyed(key, avatarURL, edge); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Bottom(0).Left(0).Right(0).Fit(ui.Cover).PassThrough()
				return
			}
		}
		r := []rune(author)
		initial := "?"
		if len(r) > 0 {
			initial = string(r[0])
		}
		rawText(c, initial).FontSize(size * 0.44).FontWeight(700).TextColor(pal.muted)
	})
}

func (a *app) ensureTimelineSelfProfile(p *pluginApp) {
	if p == nil || !p.authInfo.SignedIn {
		return
	}
	uid := strings.TrimSpace(p.authInfo.UserID)
	if p.tl.selfProf == nil || p.tl.selfProfUser != uid {
		p.tl.selfProf = &pluginUserPage{
			who: plugin.NoteUser{
				ID:   pluginFirstNonEmpty(uid, "me"),
				Name: p.authInfo.Nickname,
			},
		}
		p.tl.selfProfUser = uid
		a.pluginLoadUserProfile(p, p.tl.selfProf)
	}
}

func timelineAuthorInfo(card plugin.CatalogCard, social *plugin.NoteSocial) (name, handle, avatar, timeText string, who plugin.NoteUser) {
	if len(card.Actors) > 0 {
		name = strings.TrimSpace(card.Actors[0])
	}
	handle = strings.TrimSpace(card.AuthorHandle)
	avatar = strings.TrimSpace(card.AvatarURL)
	timeText = strings.TrimSpace(card.TimeText)
	who = plugin.NoteUser{ID: strings.TrimSpace(card.AuthorID), Name: name, Token: strings.TrimSpace(card.AuthorToken)}
	if social != nil {
		name = pluginFirstNonEmpty(social.AuthorName, name)
		handle = pluginFirstNonEmpty(social.AuthorHandle, handle)
		avatar = pluginFirstNonEmpty(social.AuthorAvatar, avatar)
		timeText = pluginFirstNonEmpty(social.TimeText, timeText)
		if id := strings.TrimSpace(social.AuthorID); id != "" {
			who.ID = id
		}
		if tok := strings.TrimSpace(social.AuthorToken); tok != "" {
			who.Token = tok
		}
	}
	if handle == "" && who.ID != "" && !timelineAllDigits(who.ID) {
		handle = "@" + strings.TrimPrefix(who.ID, "@")
	}
	if handle != "" && !strings.HasPrefix(handle, "@") {
		handle = "@" + handle
	}
	if name == "" {
		name = pluginFirstNonEmpty(handle, "X")
	}
	who.Name = name
	return name, handle, avatar, timeText, who
}

func timelineAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func timelinePhotoDisplayURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), "twimg.com") {
		return raw
	}
	q := u.Query()
	switch strings.ToLower(q.Get("name")) {
	case "small", "medium", "thumb":
		q.Set("name", "large")
		u.RawQuery = q.Encode()
		return u.String()
	default:
		return raw
	}
}

func timelinePhotoFullURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), "twimg.com") {
		return raw
	}
	q := u.Query()
	if name := q.Get("name"); name != "" && name != "orig" {
		q.Set("name", "orig")
		u.RawQuery = q.Encode()
		return u.String()
	}
	return raw
}

func timelinePostURL(card plugin.CatalogCard, social *plugin.NoteSocial) string {
	id := strings.TrimSpace(pluginFirstNonEmpty(card.ID, card.WorkID))
	if id == "" {
		return ""
	}
	if strings.HasPrefix(id, "http://") || strings.HasPrefix(id, "https://") {
		return id
	}
	_, handle, _, _, _ := timelineAuthorInfo(card, social)
	clean := strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if clean != "" {
		return fmt.Sprintf("https://x.com/%s/status/%s", url.PathEscape(clean), url.PathEscape(id))
	}
	return fmt.Sprintf("https://x.com/i/web/status/%s", url.PathEscape(id))
}

func (a *app) pluginTimelineCopyTweetURL(card plugin.CatalogCard, social *plugin.NoteSocial) {
	link := timelinePostURL(card, social)
	if link == "" {
		return
	}
	if err := copyText(link); err != nil {
		a.toast = "复制失败：" + err.Error()
		return
	}
	a.toast = "已复制帖子链接"
}

func (a *app) pluginTimelinePostMenu(el ui.Element, card plugin.CatalogCard, social *plugin.NoteSocial) {
	link := timelinePostURL(card, social)
	if link == "" {
		return
	}
	el.ContextMenu(func(m *ui.Menu) {
		if m.Item(tl("复制帖子链接")).Chosen() {
			a.pluginTimelineCopyTweetURL(card, social)
		}
		if m.Item(tl("在浏览器中打开")).Chosen() {
			a.openInBrowser(link)
		}
	})
}

// timelineSegs splits microblog text into plain words, #hashtags, and @mentions.
func timelineSegs(text string, at []plugin.NoteUser) []noteSeg {
	if text == "" {
		return nil
	}
	byHandle := map[string]plugin.NoteUser{}
	for _, u := range at {
		if id := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(u.ID), "@")); id != "" {
			byHandle[id] = u
		}
		if nm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(u.Name), "@")); nm != "" {
			if _, ok := byHandle[nm]; !ok {
				byHandle[nm] = u
			}
		}
	}

	var out []noteSeg
	appendText := func(s string) {
		if s == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].kind == noteSegText {
			out[n-1].text += s
			return
		}
		out = append(out, noteSeg{kind: noteSegText, text: s})
	}

	last := 0
	for _, m := range timelineTokenRe.FindAllStringSubmatchIndex(text, -1) {
		// m[0]:m[1] is full match; m[2]:m[3] is leading boundary; m[4]:m[5] is #tag or @user.
		appendText(text[last:m[4]])
		tok := text[m[4]:m[5]]
		if strings.HasPrefix(tok, "#") {
			out = append(out, noteSeg{kind: noteSegTopic, text: tok})
		} else {
			handle := strings.TrimPrefix(tok, "@")
			u, ok := byHandle[strings.ToLower(handle)]
			if !ok {
				u = plugin.NoteUser{ID: handle, Name: tok}
			} else if strings.TrimSpace(u.ID) == "" {
				u.ID = handle
			}
			out = append(out, noteSeg{kind: noteSegAt, text: tok, user: u})
		}
		last = m[5]
	}
	appendText(text[last:])
	return out
}

type timelineTextOpts struct {
	size       float32
	weight     int
	lineHeight float32
	maxLines   int
	color      ui.Color
	at         []plugin.NoteUser
	links      bool
	selectable bool
}

// pluginTimelineText renders microblog prose with clickable #hashtags (search)
// and @mentions (open profile) in #1D9BF0.
func (a *app) pluginTimelineText(c *ui.Context, p *pluginApp, key, text string, o timelineTextOpts) ui.Element {
	segs := timelineSegs(text, o.at)
	if len(segs) == 0 {
		return rawText(c, "").FontSize(o.size)
	}
	accent := pluginTimelineAccent(p)
	isLink := func(s noteSeg) bool { return o.links && (s.kind == noteSegTopic || s.kind == noteSegAt) }
	spans := func(run []noteSeg) []ui.Span {
		out := make([]ui.Span, 0, len(run))
		for _, s := range run {
			sp := ui.Span{Text: s.text, Size: o.size, Weight: o.weight}
			if s.kind == noteSegTopic || s.kind == noteSegAt {
				sp.Color = accent
			}
			out = append(out, sp)
		}
		return out
	}

	head := 0
	for head < len(segs) && !isLink(segs[head]) {
		head++
	}
	el := ui.RichText(c, spans(segs[:head])...).FontSize(o.size).TextColor(o.color).Label(rawStr(text))
	if o.lineHeight > 0 {
		el.LineHeight(o.lineHeight)
	}
	if o.maxLines > 0 {
		el.MaxLines(o.maxLines)
	}
	if o.selectable {
		el.Selectable()
	}
	if head == len(segs) {
		return el
	}
	el.Children(func() {
		for i := head; i < len(segs); {
			if s := segs[i]; isLink(s) {
				link := ui.Link(c.Key(fmt.Sprintf("%s-lk:%d", key, i)), rawStr(s.text), "").
					FontSize(o.size).DecorationColor(ui.Color{})
				if o.weight > 0 {
					link.FontWeight(o.weight)
				}
				link.TextColor(hoverLinkInk(accent, link.Hovered()))
				if link.Clicked() {
					if s.kind == noteSegAt {
						a.pluginOpenUser(p, s.user)
					} else {
						a.pluginSearchFor(p, s.text)
					}
				}
				i++
				continue
			}
			j := i
			for j < len(segs) && !isLink(segs[j]) {
				j++
			}
			ui.RichText(c, spans(segs[i:j])...).TextColor(o.color)
			i = j
		}
	})
	return el
}

// ---------- 3-Column x.com Desktop Shell ----------

// pluginTimelineShell renders the responsive 3-column x.com layout.
// IMPORTANT (macOS nativeSurface): Never paint an opaque background on the
// outer shell, center column wrapper, or ui.Scroll so a.mainVideo.background's
// punch-through hole stays transparent for hardware AVSampleBufferDisplayLayer.
func (a *app) pluginTimelineShell(
	c *ui.Context,
	p *pluginApp,
	key string,
	scroll *ui.ScrollState,
	hideRailSearch bool,
	centerHeader func(centerW float32),
	centerBody func(centerW float32),
) {
	s := p.uiScale()
	winW, _ := a.roomSize(c)
	avail := winW - a.pageLeft()
	wide, medium, centerOuterW, railW, gap := timelineShellDims(avail, s)
	centerInnerW := max(float32(318), centerOuterW-2)

	if scroll != nil {
		a.registerBackToTopScroll(scroll)
	}

	outer := ui.Row(c.Key(key + "-shell")).Grow(1).MinHeight(0).Justify(ui.Center).AlignItems(ui.Stretch)
	if wide {
		outer.Padding(0, 12, 0, 12)
	}
	outer.Children(func() {
		inner := ui.Row(c.Key(key + "-cols")).MinHeight(0).AlignItems(ui.Stretch)
		if wide {
			inner.MaxWidth(centerOuterW + gap + railW).Gap(gap)
		} else if !medium {
			inner.Grow(1).MinWidth(0)
		}
		inner.Children(func() {
			// Center hairline-bordered column (NO opaque background!).
			colRow := ui.Row(c.Key(key + "-center-frame")).MinHeight(0).AlignItems(ui.Stretch)
			if wide || medium {
				colRow.Width(centerOuterW).Shrink(0)
			} else {
				colRow.Grow(1).MinWidth(0)
			}
			colRow.Children(func() {
				ui.Box(c.Key(key + "-hl-l")).Width(1).Background(pal.hairline)
				col := ui.Column(c.Key(key + "-center")).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch)
				if wide || medium {
					col.Width(centerInnerW).Shrink(0)
				} else {
					col.Grow(1)
				}
				col.Children(func() {
					if centerHeader != nil {
						ui.Column(c.Key(key + "-sticky-head")).Shrink(0).Background(pal.raised).Children(func() {
							centerHeader(centerInnerW)
							ui.Box(c).Height(1).Background(pal.hairline)
						})
					}
					sc := ui.Scroll(c.Key(key+"-scroll")).Grow(1).MinHeight(0).Padding(0, 0, tlPx(32, s), 0)
					if scroll != nil {
						sc.TrackScroll(scroll)
					}
					sc.Children(func() {
						if centerBody != nil {
							centerBody(centerInnerW)
						}
					})
				})
				ui.Box(c.Key(key + "-hl-r")).Width(1).Background(pal.hairline)
			})

			if wide {
				a.pluginTimelineRightRail(c, p, key+"-rail", railW, hideRailSearch)
			}
		})
	})
}

func (a *app) pluginTimelineSearchPill(c *ui.Context, p *pluginApp, key string, h float32) {
	s := p.uiScale()
	focused := c.Focused(p.searchBox)
	borderCol := onOff(pal.dark, pal.searchBorder, ui.Hex("#CFD9DE"))
	if focused {
		borderCol = pluginTimelineAccent(p)
	}
	field := ui.Row(c.Key(key)).FillWidth().Height(h).Radius(h/2).Padding(0, tlPx(10, s), 0, tlPx(14, s)).
		Gap(tlPx(8, s)).AlignItems(ui.Center).
		Background(onOff(focused, pal.searchFocus, pal.searchTint)).
		Border(1, borderCol)
	p.searchFieldEl = field
	field.Children(func() {
		iconSz := tlPx(15, s)
		ui.Icon(c, iconSearch).Size(iconSz, iconSz).TextColor(onOff(focused, pluginTimelineAccent(p), pal.muted)).Shrink(0)
		in := ui.TextInputBase(c.Key(key+"-in"), &p.searchQuery).Bind(&p.searchBox).Grow(1).MinWidth(0).
			Placeholder(tl("搜索 X")).FontSize(tlFont(14, s)).Label(tl("搜索 X"))
		if in.Submitted() {
			a.pluginSearchFor(p, p.searchQuery)
		} else if in.Changed() {
			a.pluginSuggestFor(p)
		}
		if p.searchQuery != "" {
			if iconButton(c.Key(key+"-clear"), iconClose, tlPx(12, s), pal.muted, "清空搜索").Clicked() {
				p.searchQuery = ""
				p.suggests, p.sugFor = nil, ""
			}
		}
	})
}

func (a *app) pluginTimelineRightRail(c *ui.Context, p *pluginApp, key string, railW float32, hideSearch bool) {
	s := p.uiScale()
	accent := pluginTimelineAccent(p)
	ui.Scroll(c.Key(key)).Width(railW).Shrink(0).MinHeight(0).Padding(tlPx(8, s), 0, tlPx(20, s), 0).Gap(tlPx(16, s)).Children(func() {
		if !hideSearch && p.hasCap(plugin.CapSearch) {
			a.pluginTimelineSearchPill(c, p, key+"-search", tlPx(42, s))
		}

		if !p.authInfo.SignedIn && p.hasCap(plugin.CapCookieAuth) {
			ui.Column(c.Key(key+"-signin")).Radius(16).Border(1, pal.hairline).Background(pal.raised).
				Padding(tlPx(14, s), tlPx(16, s)).Gap(tlPx(10, s)).Children(func() {
				ui.Text(c, tl("登录 X")).FontSize(tlFont(18, s)).FontWeight(800).TextColor(pal.strong)
				ui.Text(c, tl("登录账号以发帖、回复、点赞并查看正在关注与书签。")).
					FontSize(tlFont(13.5, s)).LineHeight(1.48).TextColor(pal.muted)
				btnH := tlPx(36, s)
				btn := ui.ButtonBase(c.Key(key + "-signin-btn")).FillWidth().Height(btnH).Radius(btnH / 2).Center().
					FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), accent.Alpha(0.88), accent)).Children(func() {
					ui.Text(c, tl("登录")).FontSize(tlFont(14, s)).FontWeight(700).TextColor(white).SingleLine()
				})
				if btn.Clicked() {
					a.pluginOpenAuth(p)
				}
			})
		}

		a.pluginTimelinePrefsCard(c, p, key+"-prefs")

		ui.Column(c.Key(key+"-trends")).Radius(16).Border(1, pal.hairline).Background(pal.raised).
			Padding(tlPx(12, s), 0, tlPx(8, s), 0).Children(func() {
			ui.Text(c, tl("有什么新鲜事")).FontSize(tlFont(18, s)).FontWeight(800).TextColor(pal.strong).
				Padding(0, tlPx(16, s), tlPx(8, s), tlPx(16, s))
			for _, tr := range timelineTrends {
				item := tr
				row := ui.ButtonBase(c.Key(key+"-tr:"+item.tab)).Column().FillWidth().
					Padding(tlPx(10, s), tlPx(16, s)).Gap(tlPx(2, s)).AlignItems(ui.Start).FocusRing(false).Label(tl(item.title))
				row.Background(onOff(row.Hovered(), pal.hover, ui.Transparent)).Children(func() {
					ui.Text(c, tl(item.meta)).FontSize(tlFont(12, s)).TextColor(pal.muted).SingleLine()
					ui.Text(c, tl(item.title)).FontSize(tlFont(14.5, s)).FontWeight(700).TextColor(pal.strong).SingleLine()
				})
				if row.Clicked() {
					a.pluginTimelineSelectExploreTab(p, item.tab)
				}
			}
		})
	})
}

// ---------- Sticky Headers & Shared Chrome ----------

func (a *app) pluginTimelineBackHeader(c *ui.Context, p *pluginApp, key, title, subtitle, verified string, rawTitle bool, trailing func()) {
	s := p.uiScale()
	hdrH := tlPx(timelineHeaderH, s)
	backSz := tlPx(36, s)
	iconSz := tlPx(18, s)
	ui.Row(c.Key(key)).Height(hdrH).Padding(0, tlPx(12, s)).Gap(tlPx(16, s)).AlignItems(ui.Center).Children(func() {
		back := ui.ButtonBase(c.Key(key+"-back")).Size(backSz, backSz).Radius(backSz / 2).Center().FocusRing(false).Label(tl("返回"))
		back.Background(onOff(back.Hovered(), pal.hover, ui.Transparent)).Children(func() {
			ui.Icon(c, iconBack).Size(iconSz, iconSz).TextColor(pal.strong)
		})
		if back.Clicked() {
			a.pluginPopFor(p)
		}
		ui.Column(c).Gap(tlPx(1, s)).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(tlPx(5, s)).AlignItems(ui.Center).Children(func() {
				if rawTitle {
					rawText(c, title).FontSize(tlFont(19, s)).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
				} else {
					ui.Text(c, tl(title)).FontSize(tlFont(19, s)).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
				}
				pluginTimelineVerifiedBadge(c, key+"-v", verified, tlPx(18, s))
			})
			if subtitle != "" {
				rawText(c, subtitle).FontSize(tlFont(12.5, s)).TextColor(pal.muted).SingleLine()
			}
		})
		if trailing != nil {
			trailing()
		}
	})
}

func (a *app) pluginTimelineTabRow(c *ui.Context, p *pluginApp, key string, tabs []plugin.FilterOption, activeVal string, h float32, onPick func(opt plugin.FilterOption, alreadyActive bool)) {
	s := p.uiScale()
	accent := pluginTimelineAccent(p)
	tabFont := tlFont(15, s)
	indH := tlPx(4, s)
	ui.Row(c.Key(key)).Height(h).AlignItems(ui.Stretch).Children(func() {
		for _, opt := range tabs {
			o := opt
			on := o.Value == activeVal
			rawLabel := pluginFirstNonEmpty(o.Label, o.Value)
			_, known := enText[rawLabel]
			shown := rawLabel
			if known {
				shown = tl(rawLabel)
			}
			b := ui.ButtonBase(c.Key(key + ":" + o.Value)).Column().Grow(1).MinWidth(0).Height(h).
				AlignItems(ui.Center).Justify(ui.Center).FocusRing(false)
			if known {
				b.Label(tl(rawLabel))
			} else {
				b.Label(rawStr(rawLabel))
			}
			b.Background(onOff(b.Hovered(), pal.hover, ui.Transparent)).Children(func() {
				if known {
					ui.Text(c, tl(rawLabel)).FontSize(tabFont).FontWeight(onOff(on, 700, 500)).
						TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
				} else {
					rawText(c, rawLabel).FontSize(tabFont).FontWeight(onOff(on, 700, 500)).
						TextColor(onOff(on, pal.strong, pal.muted)).SingleLine()
				}
				if on {
					indW := max(tlPx(52, s), min(tlPx(96, s), tlPx(float32(utf8.RuneCountInString(shown))*13, s)))
					ui.Box(c).Absolute().Bottom(0).Width(indW).Height(indH).Radius(indH / 2).Background(accent)
				}
			})
			if b.Clicked() && onPick != nil {
				onPick(o, on)
			}
		}
	})
}

func (a *app) pluginTimelineFollowPill(c *ui.Context, p *pluginApp, key string, st *pluginNoteState, target string, h, px float32) {
	if st == nil || !p.hasCap(plugin.CapInteract) {
		return
	}
	s := p.uiScale()
	following := st.social.Following
	label := onOff(following, "正在关注", "关注")
	b := ui.ButtonBase(c.Key(key)).Height(h).PaddingX(px).Radius(h / 2).Center().FocusRing(false).Label(tl(label))
	if following {
		b.Background(onOff(b.Hovered(), pal.hover, ui.Transparent)).Border(1, onOff(pal.dark, pal.cardBorder, ui.Hex("#CFD9DE")))
	} else {
		bg := onOff(pal.dark, ui.Hex("#EFF3F4"), ui.Hex("#0F1419"))
		b.Background(onOff(b.Hovered(), bg.Alpha(0.86), bg))
	}
	b.Children(func() {
		tc := pal.strong
		if !following {
			tc = onOff(pal.dark, ui.Hex("#0F1419"), white)
		}
		ui.Text(c, tl(label)).FontSize(tlFont(14, s)).FontWeight(700).TextColor(tc).SingleLine()
	})
	if b.Clicked() {
		a.pluginInteract(p, st, target, plugin.InteractFollow)
	}
}

// ---------- Root Timeline Channel View ----------

func (a *app) pluginTimelineView(c *ui.Context, p *pluginApp) {
	ch, ok := p.waterfallChannel()
	if !ok {
		return
	}
	prefix := "pl-" + p.id + "-tl"
	l := p.waterfallList(ch)
	_, tabs := waterfallTabs(ch)
	cur := p.waterfallTab(ch)
	owner := ch.ID + "\x00" + cur
	if p.wf.scrollOwner != owner {
		p.wf.scrollOwner = owner
		p.wf.scroll = ui.ScrollState{}
	}

	wide := a.pluginTimelineIsWide(c)
	isMe := ch.ID == "me" && p.authInfo.SignedIn
	if isMe {
		a.ensureTimelineSelfProfile(p)
	}
	onTabPick := func(opt plugin.FilterOption, on bool) {
		if on {
			a.pluginWaterfallRefresh(p, ch)
			return
		}
		if p.wf.tab == nil {
			p.wf.tab = map[string]string{}
		}
		p.wf.tab[ch.ID] = opt.Value
		a.pluginEnsureLoadedFor(p)
	}

	a.pluginTimelineShell(c, p, prefix+":"+owner, &p.wf.scroll, false,
		func(_ float32) {
			s := p.uiScale()
			hdrH := tlPx(timelineHeaderH, s)
			if isMe {
				var selfProf *plugin.UserProfile
				if p.tl.selfProf != nil {
					selfProf = p.tl.selfProf.prof
				}
				hdrName := pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID, tl("个人资料"))
				hdrVerified := ""
				hdrSub := ""
				if selfProf != nil {
					hdrName = pluginFirstNonEmpty(selfProf.Name, hdrName)
					hdrVerified = strings.TrimSpace(selfProf.Verified)
					if selfProf.Posts > 0 {
						hdrSub = fqFormatCompactCount(selfProf.Posts) + " " + tl("帖子")
					}
				}
				ui.Row(c.Key(prefix+"-ch-head:me")).Height(hdrH).Padding(0, tlPx(18, s)).Gap(tlPx(8, s)).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Gap(tlPx(1, s)).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(tlPx(5, s)).AlignItems(ui.Center).Children(func() {
							rawText(c, hdrName).FontSize(tlFont(19, s)).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
							pluginTimelineVerifiedBadge(c, prefix+"-me-v", hdrVerified, tlPx(18, s))
						})
						if hdrSub != "" {
							rawText(c, hdrSub).FontSize(tlFont(12.5, s)).TextColor(pal.muted).SingleLine()
						}
					})
					if !wide {
						a.pluginTimelineAutoTranslateToggle(c, p, prefix+"-autotrans")
						a.pluginScaleToggle(c, p, prefix+"-scale")
					}
				})
				return
			}
			if len(tabs) > 0 {
				if wide {
					a.pluginTimelineTabRow(c, p, prefix+"-tabs:"+ch.ID, tabs, cur, hdrH, onTabPick)
				} else {
					ui.Row(c.Key(prefix + "-head-row:" + ch.ID)).Height(hdrH).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Grow(1).MinWidth(0).Children(func() {
							a.pluginTimelineTabRow(c, p, prefix+"-tabs:"+ch.ID, tabs, cur, hdrH, onTabPick)
						})
						ui.Row(c).Padding(0, tlPx(10, s), 0, tlPx(4, s)).Gap(tlPx(6, s)).AlignItems(ui.Center).Shrink(0).Children(func() {
							a.pluginTimelineAutoTranslateToggle(c, p, prefix+"-autotrans")
							a.pluginScaleToggle(c, p, prefix+"-scale")
						})
					})
				}
				return
			}
			ui.Row(c.Key(prefix+"-ch-head:"+ch.ID)).Height(hdrH).Padding(0, tlPx(18, s)).Gap(tlPx(8, s)).AlignItems(ui.Center).Children(func() {
				chTitle := pluginFirstNonEmpty(ch.Title, ch.ID)
				if _, ok := enText[chTitle]; ok {
					ui.Text(c, tl(chTitle)).FontSize(tlFont(20, s)).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1)
				} else {
					rawText(c, chTitle).FontSize(tlFont(20, s)).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1)
				}
				if !wide {
					a.pluginTimelineAutoTranslateToggle(c, p, prefix+"-autotrans")
					a.pluginScaleToggle(c, p, prefix+"-scale")
				}
			})
		},
		func(centerW float32) {
			s := p.uiScale()
			if isMe {
				fallbackWho := plugin.NoteUser{
					ID:   pluginFirstNonEmpty(p.authInfo.UserID, "me"),
					Name: pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID, tl("个人资料")),
				}
				a.pluginTimelineProfileHero(c, p, prefix+"-me", p.tl.selfProf, fallbackWho, true)
				if len(tabs) > 0 {
					a.pluginTimelineTabRow(c, p, prefix+"-tabs:"+ch.ID, tabs, cur, tlPx(48, s), onTabPick)
					ui.Box(c).Height(1).Background(pal.hairline)
				}
			} else if ch.ID == "home" && p.authInfo.SignedIn && p.hasCap(plugin.CapCommentPost) {
				a.pluginTimelinePostComposer(c, p, ch, prefix+"-composer")
			}

			if len(l.items) == 0 {
				if pluginGuestRefused(p, l) {
					a.pluginTimelineFoot(c, p, prefix+":"+owner, l, nil)
					return
				}
				if l.err != "" {
					ui.Box(c).Padding(tlPx(16, s), tlPx(18, s)).Children(func() {
						a.pluginErrorBanner(c, prefix+":"+owner, l.err, func() { a.pluginWaterfallLoad(p, ch, false) })
					})
					return
				}
				switch {
				case l.loading || !l.loaded:
					ui.Row(c).Justify(ui.Center).Padding(tlPx(32, s), tlPx(18, s)).Children(func() {
						ui.Text(c, tl("正在加载帖子…")).FontSize(tlFont(14, s)).TextColor(pal.muted)
					})
				case l.loaded:
					ui.Row(c).Justify(ui.Center).Padding(tlPx(32, s), tlPx(18, s)).Children(func() {
						ui.Text(c, tl("这里还没有帖子")).FontSize(tlFont(14, s)).TextColor(pal.muted)
					})
				}
				return
			}

			for i, card := range l.items {
				a.pluginTimelineTweetRow(c, p, fmt.Sprintf("%s:%s:%d:%s", prefix, owner, i, card.ID), card, centerW, l)
			}
			a.pluginTimelineFoot(c, p, prefix+":"+owner, l, func() { a.pluginWaterfallLoad(p, ch, true) })
		},
	)
}

func (a *app) pluginTimelinePostComposer(c *ui.Context, p *pluginApp, ch plugin.ChannelSpec, key string) {
	s := p.uiScale()
	accent := pluginTimelineAccent(p)
	viewer := pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID, "我")
	avSz := tlPx(timelineAvatarSize, s)
	avGap := tlPx(timelineAvatarGap, s)
	ui.Column(c.Key(key)).Children(func() {
		ui.Row(c).Padding(tlPx(14, s), tlPx(18, s)).Gap(avGap).AlignItems(ui.Start).Children(func() {
			if uid := strings.TrimSpace(p.authInfo.UserID); uid != "" {
				a.pluginPersonButton(c, p, key+"-av", plugin.NoteUser{ID: uid, Name: viewer}, func(bool) {
					a.pluginTimelineAvatar(c, p, p.authInfo.Avatar, viewer, avSz, false)
				})
			} else {
				a.pluginTimelineAvatar(c, p, p.authInfo.Avatar, viewer, avSz, false)
			}
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(tlPx(10, s)).Children(func() {
				in := ui.TextInputBase(c.Key(key+"-in"), &p.tl.composerDraft).Bind(&p.tl.composerBox).
					FillWidth().MinHeight(tlPx(38, s)).Placeholder(tl("有什么新鲜事？")).FontSize(tlFont(17, s)).Label(tl("发布推文输入框"))
				if in.Submitted() && strings.TrimSpace(p.tl.composerDraft) != "" && !p.tl.composerBusy {
					a.pluginTimelinePostTweet(p, ch)
				}
				if p.tl.composerErr != "" {
					rawText(c, p.tl.composerErr).FontSize(tlFont(12.5, s)).TextColor(pal.danger).MaxLines(2)
				}
				ui.Row(c).Justify(ui.End).AlignItems(ui.Center).Children(func() {
					empty := strings.TrimSpace(p.tl.composerDraft) == ""
					btnH := tlPx(34, s)
					btn := ui.ButtonBase(c.Key(key + "-post")).Height(btnH).PaddingX(tlPx(18, s)).Radius(btnH / 2).Center().
						FocusRing(false).Label(tl("发帖")).Disabled(empty || p.tl.composerBusy)
					btn.Background(onOff(empty || p.tl.composerBusy, accent.Alpha(0.45), onOff(btn.Hovered(), accent.Alpha(0.88), accent))).Children(func() {
						ui.Text(c, tl(onOff(p.tl.composerBusy, "发布中…", "发帖"))).FontSize(tlFont(14, s)).FontWeight(700).TextColor(white).SingleLine()
					})
					if btn.Clicked() {
						a.pluginTimelinePostTweet(p, ch)
					}
				})
			})
		})
		ui.Box(c).Height(1).Background(pal.hairline)
	})
}

func (a *app) pluginTimelinePostTweet(p *pluginApp, ch plugin.ChannelSpec) {
	poster, ok := p.commentsPoster()
	if !ok || p.tl.composerBusy {
		return
	}
	text := strings.TrimSpace(p.tl.composerDraft)
	if text == "" {
		return
	}
	p.tl.composerBusy = true
	p.tl.composerErr = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		item, err := poster.PostComment(ctx, plugin.CommentPostInput{WorkID: "", Text: text})
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) {
				return
			}
			p.tl.composerBusy = false
			if err != nil {
				p.tl.composerErr = err.Error()
				return
			}
			p.tl.composerDraft = ""
			a.toast = "推文已发布"
			if strings.TrimSpace(item.ID) != "" {
				l := p.waterfallList(ch)
				authorName := pluginFirstNonEmpty(item.Author, p.authInfo.Nickname, p.authInfo.UserID)
				avatarURL := pluginFirstNonEmpty(item.Avatar, p.authInfo.Avatar)
				card := plugin.CatalogCard{
					ID:                 item.ID,
					WorkID:             item.ID,
					Title:              item.Text,
					Description:        item.Text,
					ContentKind:        plugin.ContentKindGallery,
					Actors:             []string{authorName},
					AvatarURL:          avatarURL,
					AuthorID:           pluginFirstNonEmpty(item.AuthorID, p.authInfo.UserID),
					AuthorToken:        item.AuthorToken,
					AuthorHandle:       item.AuthorHandle,
					AuthorVerified:     item.AuthorVerified,
					AuthorAvatarSquare: item.AuthorAvatarSquare,
					TimeText:           pluginFirstNonEmpty(item.TimeText, "刚刚"),
					Social: &plugin.NoteSocial{
						AuthorID:           pluginFirstNonEmpty(item.AuthorID, p.authInfo.UserID),
						AuthorName:         authorName,
						AuthorHandle:       item.AuthorHandle,
						AuthorAvatar:       avatarURL,
						AuthorVerified:     item.AuthorVerified,
						AuthorAvatarSquare: item.AuthorAvatarSquare,
						TimeText:           pluginFirstNonEmpty(item.TimeText, "刚刚"),
					},
				}
				if l.seen == nil {
					l.seen = map[string]bool{}
				}
				if !l.seen[card.ID] {
					l.seen[card.ID] = true
					l.items = append([]plugin.CatalogCard{card}, l.items...)
				}
			} else {
				a.pluginWaterfallLoad(p, ch, false)
			}
		})
	}()
}

func (a *app) pluginTimelineFoot(c *ui.Context, p *pluginApp, key string, l *pluginCardList, onMore func()) {
	s := p.uiScale()
	if pluginGuestRefused(p, l) {
		ui.Row(c.Key(key+":login")).Justify(ui.Center).Gap(tlPx(12, s)).AlignItems(ui.Center).Padding(tlPx(20, s), tlPx(18, s)).Children(func() {
			ui.Text(c, tl("登录后继续浏览更多帖子")).FontSize(tlFont(13.5, s)).TextColor(pal.muted)
			accent := pluginTimelineAccent(p)
			btnH := tlPx(34, s)
			btn := ui.ButtonBase(c.Key(key + ":login-btn")).Height(btnH).PaddingX(tlPx(18, s)).Radius(btnH / 2).Center().FocusRing(false).Label(tl("登录"))
			btn.Background(onOff(btn.Hovered(), accent.Alpha(0.88), accent)).Children(func() {
				ui.Text(c, tl("登录")).FontSize(tlFont(13.5, s)).FontWeight(700).TextColor(white).SingleLine()
			})
			if btn.Clicked() {
				a.pluginOpenAuth(p)
			}
		})
		return
	}
	if l.err != "" {
		ui.Box(c).Padding(tlPx(12, s), tlPx(18, s)).Children(func() {
			a.pluginErrorBanner(c, key+":more", l.err, onMore)
		})
	}
	a.pluginLoadMoreBtn(c, key, &l.auto, len(l.items), l.loading, l.hasMore, l.err, onMore)
}

// ---------- Single-Column Tweet Row ----------

func (a *app) pluginTimelineTweetRow(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, centerW float32, from *pluginCardList) {
	s := p.uiScale()
	st := p.timelineNoteState(card, nil)
	var social *plugin.NoteSocial
	if st != nil {
		social = &st.social
	}
	name, handle, avatar, timeText, who := timelineAuthorInfo(card, social)
	verified, square := timelineAuthorBadge(card, social)
	body := strings.TrimSpace(pluginFirstNonEmpty(card.Description, card.Title))
	repostedBy := strings.TrimSpace(card.RepostedBy)
	pinned := card.Pinned && repostedBy == ""
	hasCtx := repostedBy != "" || pinned
	padY := tlPx(14, s)
	padX := tlPx(18, s)
	avSz := tlPx(timelineAvatarSize, s)
	avGap := tlPx(timelineAvatarGap, s)
	mediaW := max(tlPx(200, s), centerW-2*padX-avSz-avGap)

	openDetail := func() {
		p.wf.seq = from
		a.pluginOpenCardFor(p, card)
	}

	drawMainRow := func(topPad float32) {
		ui.Row(c.Key(key+":fg")).Padding(topPad, padX, padY, padX).Gap(avGap).AlignItems(ui.Start).Children(func() {
			// Left scaled avatar column.
			a.pluginPersonButton(c, p, key+":av", who, func(bool) {
				a.pluginTimelineAvatar(c, p, avatar, name, avSz, square)
			})

			// Right content column.
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(tlPx(5, s)).Children(func() {
				// 1. Author header row: Name + verified badge + @handle + · + time.
				nameFont := tlFont(15, s)
				metaFont := tlFont(14.5, s)
				ui.Row(c).Gap(tlPx(5, s)).AlignItems(ui.Center).Children(func() {
					a.pluginPersonButton(c, p, key+":who", who, func(over bool) {
						ui.Row(c).Gap(tlPx(4, s)).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
							rawText(c, name).FontSize(nameFont).FontWeight(700).
								TextColor(onOff(over, pluginTimelineAccent(p), pal.strong)).SingleLine().Shrink(1).MinWidth(0)
							pluginTimelineVerifiedBadge(c, key+":v", verified, tlPx(16.5, s))
							if handle != "" && handle != name {
								rawText(c, handle).FontSize(metaFont).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
							}
						})
					})
					if timeText != "" {
						rawText(c, "·").FontSize(metaFont).TextColor(pal.muted).Shrink(0)
						rawText(c, timeText).FontSize(metaFont).TextColor(pal.muted).SingleLine().Shrink(0)
					}
				})

				// 2. Full readable body text (auto-translated by default when available) + translation control line.
				if body != "" {
					var at []plugin.NoteUser
					if social != nil {
						at = social.AtUsers
					}
					cacheKey := "tw:" + card.ID
					tv := pluginTimelineResolveTrans(p, cacheKey, body, card.Translation)
					a.pluginTimelineText(c, p, key+":body", tv.text, timelineTextOpts{
						size:       tlFont(15, s),
						lineHeight: 1.52,
						maxLines:   14,
						color:      pal.strong,
						at:         at,
						links:      true,
					})
					a.pluginTimelineTransBar(c, p, key+":tr", cacheKey, body, tv, card.Translatable, card.ID, false, false)
				}

				// 3. Inline Media (video/GIF card or 1/2/3/4 photo grid) + X Article / Link Preview card.
				a.pluginTimelineMediaBlock(c, p, key+":media", card, nil, mediaW, openDetail)
				if card.LinkCard != nil {
					a.pluginTimelineLinkCard(c, p, key+":link", card.LinkCard, mediaW)
				}

				// 4. Nested Quote-Tweet card.
				if card.Quoted != nil {
					a.pluginTimelineQuotedCard(c, p, key+":quote", card.Quoted, mediaW)
				}

				// 5. 5-group bottom engagement bar.
				ui.Box(c).Margin(tlPx(6, s), 0, 0, 0).Children(func() {
					a.pluginTimelineActionBar(c, p, key+":act", card, st, false, nil, func() {
						p.tl.replyFocusID = card.ID
						openDetail()
					})
				})
			})
		})
	}

	ui.Column(c.Key(key)).Children(func() {
		row := ui.Box(c.Key(key + ":row")).Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(pal.hover)
		}
		a.pluginTimelinePostMenu(row, card, social)
		row.Children(func() {
			if hasCtx {
				ui.Column(c.Key(key + ":wrap")).Children(func() {
					ui.Row(c.Key(key+":ctx")).Padding(tlPx(8, s), padX, 0, padX).Gap(avGap).AlignItems(ui.Center).Children(func() {
						ui.Row(c).Width(avSz).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, onOff(repostedBy != "", iconRepost, iconPin)).Size(tlPx(14, s), tlPx(14, s)).TextColor(pal.muted)
						})
						if repostedBy != "" {
							rawText(c, repostedBy+" "+tl("已转帖")).FontSize(tlFont(13, s)).FontWeight(700).TextColor(pal.muted).SingleLine()
						} else {
							ui.Text(c, tl("置顶")).FontSize(tlFont(13, s)).FontWeight(700).TextColor(pal.muted).SingleLine()
						}
					})
					drawMainRow(tlPx(6, s))
				})
			} else {
				drawMainRow(padY)
			}
		})
		if row.Clicked() {
			openDetail()
		}
		ui.Box(c).Height(1).Background(pal.hairline)
	})
}

// ---------- Inline Media (Video/GIF Card & 1/2/3/4 Photo Grid) ----------

func (a *app) pluginTimelineMediaBlock(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, overrideImages []plugin.GalleryImage, mediaW float32, onOpenVideo func()) {
	s := p.uiScale()
	if card.Playable && onOpenVideo != nil {
		aspect := float32(card.PosterAspect)
		if aspect <= 0 {
			aspect = 16.0 / 9.0
		}
		aspect = max(0.75, min(1.78, aspect))
		h := float32(math.Round(float64(min(tlPx(380, s), max(tlPx(200, s), mediaW/aspect)))))
		btn := ui.ButtonBase(c.Key(key+"-vid")).FillWidth().Height(h).Radius(16).Clip().Margin(tlPx(6, s), 0, 0, 0).
			Background(pal.well).Border(1, pal.hairline).FocusRing(false).Label(tl("播放视频"))
		hovered := btn.Hovered()
		btn.Children(func() {
			if p.img != nil && card.PosterURL != "" {
				if bmp := p.img.getKeyed("@tlfull:"+card.PosterURL, timelinePhotoDisplayURL(card.PosterURL), commentFullEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp)).PassThrough()
				}
			}
			// Centered #1D9BF0 play circle with white ring.
			playSz := tlPx(52, s)
			playIconSz := tlPx(22, s)
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
				ui.Box(c).Size(playSz, playSz).Radius(playSz/2).Center().
					Background(onOff(hovered, timelineBlue.Alpha(0.95), timelineBlue.Alpha(0.88))).
					Border(3, white).PassThrough().Children(func() {
					ui.Icon(c, iconPlay).Size(playIconSz, playIconSz).TextColor(white).PassThrough()
				})
			})
			if badge := strings.TrimSpace(card.Remarks); badge != "" {
				inset := tlPx(10, s)
				ui.Box(c).Absolute().Bottom(inset).Left(inset).Radius(4).Padding(tlPx(2, s), tlPx(6, s)).
					Background(ui.RGBA(0, 0, 0, 0.75)).PassThrough().Children(func() {
					rawText(c, badge).FontSize(tlFont(12, s)).FontWeight(700).TextColor(white).SingleLine().PassThrough()
				})
			}
		})
		if btn.Clicked() {
			onOpenVideo()
		}
		return
	}

	images := overrideImages
	if len(images) == 0 {
		images = card.Media
	}
	if len(images) == 0 && !card.Playable && strings.TrimSpace(card.PosterURL) != "" {
		images = []plugin.GalleryImage{{URL: card.PosterURL}}
	}
	if len(images) == 0 {
		return
	}
	if len(images) > 4 {
		images = images[:4]
	}

	pics := make([]dy.CommentPic, len(images))
	for i, img := range images {
		pics[i] = dy.CommentPic{Thumb: timelinePhotoDisplayURL(img.URL), Origin: timelinePhotoFullURL(img.URL)}
	}

	photoCell := func(idx int, w, h float32, full bool) {
		u := images[idx].URL
		b := ui.ButtonBase(c.Key(fmt.Sprintf("%s-ph:%d", key, idx))).Size(w, h).Clip().
			Background(pal.well).FocusRing(false).Label(tl("查看图片"))
		b.Children(func() {
			if p.img != nil && u != "" {
				cacheKey := "@tlgrid:" + u
				edge := timelineGridEdge
				if full {
					cacheKey = "@tlfull:" + u
					edge = commentFullEdge
				}
				if bmp := p.img.getKeyed(cacheKey, timelinePhotoDisplayURL(u), edge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp)).PassThrough()
				}
			}
		})
		if b.Clicked() {
			a.openPicViewer(p.img, pics, idx)
		}
	}

	frame := ui.Box(c.Key(key+"-grid")).FillWidth().Radius(16).Clip().Margin(tlPx(6, s), 0, 0, 0).Border(1, pal.hairline)
	gridH := tlPx(280, s)
	switch len(images) {
	case 1:
		aspect := float32(card.PosterAspect)
		if images[0].Width > 0 && images[0].Height > 0 {
			aspect = float32(images[0].Width) / float32(images[0].Height)
		}
		if aspect <= 0 {
			aspect = 1.5
		}
		aspect = max(0.75, min(1.78, aspect))
		h := float32(math.Round(float64(min(tlPx(420, s), max(tlPx(180, s), mediaW/aspect)))))
		frame.Height(h).Children(func() {
			photoCell(0, mediaW, h, true)
		})
	case 2:
		const gap = float32(2)
		colW := float32(math.Round(float64((mediaW - gap) / 2)))
		frame.Height(gridH).Children(func() {
			ui.Row(c).Gap(gap).Children(func() {
				photoCell(0, colW, gridH, false)
				photoCell(1, colW, gridH, false)
			})
		})
	case 3:
		const gap = float32(2)
		halfH := float32(math.Round(float64((gridH - gap) / 2)))
		colW := float32(math.Round(float64((mediaW - gap) / 2)))
		frame.Height(gridH).Children(func() {
			ui.Row(c).Gap(gap).Children(func() {
				photoCell(0, colW, gridH, false)
				ui.Column(c).Gap(gap).Children(func() {
					photoCell(1, colW, halfH, false)
					photoCell(2, colW, gridH-gap-halfH, false)
				})
			})
		})
	default: // 4 photos: 2x2 grid
		const gap = float32(2)
		halfH := float32(math.Round(float64((gridH - gap) / 2)))
		colW := float32(math.Round(float64((mediaW - gap) / 2)))
		frame.Height(gridH).Children(func() {
			ui.Column(c).Gap(gap).Children(func() {
				ui.Row(c).Gap(gap).Children(func() {
					photoCell(0, colW, halfH, false)
					photoCell(1, colW, halfH, false)
				})
				ui.Row(c).Gap(gap).Children(func() {
					photoCell(2, colW, gridH-gap-halfH, false)
					photoCell(3, colW, gridH-gap-halfH, false)
				})
			})
		})
	}
}

// ---------- X Articles & External Link Preview Card ----------

func (a *app) pluginTimelineLinkCard(c *ui.Context, p *pluginApp, key string, lc *plugin.LinkCard, mediaW float32) {
	if lc == nil || (strings.TrimSpace(lc.Title) == "" && strings.TrimSpace(lc.ImageURL) == "") {
		return
	}
	s := p.uiScale()
	b := ui.ButtonBase(c.Key(key)).Column().FillWidth().Margin(tlPx(6, s), 0, 0, 0).Radius(16).Clip().
		Border(1, pal.cardBorder).AlignItems(ui.Stretch).FocusRing(false).
		Label(rawStr(pluginFirstNonEmpty(lc.Title, lc.Domain, lc.URL)))
	b.Background(onOff(b.Hovered(), pal.hover, ui.Transparent)).Children(func() {
		if imgURL := strings.TrimSpace(lc.ImageURL); imgURL != "" {
			aspect := float32(lc.ImageAspect)
			if aspect <= 0 {
				aspect = 1.91
			}
			aspect = max(1.2, min(2.2, aspect))
			imgH := float32(math.Round(float64(min(tlPx(260, s), max(tlPx(130, s), mediaW/aspect)))))
			ui.Box(c).FillWidth().Height(imgH).Clip().Background(pal.well).Children(func() {
				if p.img != nil {
					if bmp := p.img.getKeyed("@tlgrid:"+imgURL, timelinePhotoDisplayURL(imgURL), timelineGridEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).PassThrough()
					}
				}
				if strings.EqualFold(strings.TrimSpace(lc.Kind), "article") {
					inset := tlPx(10, s)
					ui.Box(c).Absolute().Bottom(inset).Left(inset).Radius(4).Padding(tlPx(2, s), tlPx(7, s)).
						Background(ui.RGBA(0, 0, 0, 0.75)).PassThrough().Children(func() {
						ui.Text(c, tl("文章")).FontSize(tlFont(11.5, s)).FontWeight(700).TextColor(white).SingleLine().PassThrough()
					})
				}
			})
			ui.Box(c).Height(1).Background(pal.hairline)
		}
		dom := strings.TrimSpace(lc.Domain)
		tit := strings.TrimSpace(lc.Title)
		desc := strings.TrimSpace(lc.Description)
		if dom != "" || tit != "" || desc != "" {
			ui.Column(c).Padding(tlPx(10, s), tlPx(14, s)).Gap(tlPx(3, s)).Children(func() {
				if dom != "" {
					rawText(c, dom).FontSize(tlFont(12.5, s)).TextColor(pal.muted).SingleLine()
				}
				if tit != "" {
					rawText(c, tit).FontSize(tlFont(14.5, s)).FontWeight(700).TextColor(pal.strong).MaxLines(2)
				}
				if desc != "" {
					rawText(c, desc).FontSize(tlFont(13.5, s)).LineHeight(1.42).TextColor(pal.muted).MaxLines(2)
				}
			})
		}
	})
	if b.Clicked() {
		if u := strings.TrimSpace(lc.URL); u != "" {
			openFn := a.openExternalURL
			if openFn == nil {
				openFn = openExternalURL
			}
			if openFn != nil {
				_ = openFn(u)
			}
		}
	}
}

// ---------- Nested Quote-Tweet Card ----------

func (a *app) pluginTimelineQuotedCard(c *ui.Context, p *pluginApp, key string, q *plugin.QuotedPost, mediaW float32) {
	if q == nil {
		return
	}
	s := p.uiScale()
	qName := pluginFirstNonEmpty(q.AuthorName, q.AuthorHandle, q.AuthorID, "X")
	qHandle := strings.TrimSpace(q.AuthorHandle)
	if qHandle == "" && q.AuthorID != "" && !timelineAllDigits(q.AuthorID) {
		qHandle = "@" + strings.TrimPrefix(q.AuthorID, "@")
	}
	if qHandle != "" && !strings.HasPrefix(qHandle, "@") {
		qHandle = "@" + qHandle
	}
	qSquare := q.AuthorAvatarSquare || strings.EqualFold(strings.TrimSpace(q.AuthorVerified), "business")

	qOrig := strings.TrimSpace(q.Text)
	qCacheKey := "qt:" + q.ID
	if strings.TrimSpace(q.ID) == "" {
		qCacheKey = key
	}
	qtv := pluginTimelineResolveTrans(p, qCacheKey, qOrig, q.Translation)

	padY := tlPx(11, s)
	padX := tlPx(14, s)
	hdrFont := tlFont(13.5, s)
	b := ui.ButtonBase(c.Key(key)).Column().FillWidth().Margin(tlPx(6, s), 0, 0, 0).Radius(16).Clip().
		Border(1, pal.cardBorder).Padding(padY, padX).Gap(tlPx(6, s)).AlignItems(ui.Stretch).FocusRing(false).
		Label(rawStr(pluginFirstNonEmpty(qtv.text, q.Text, qName)))
	b.Background(onOff(b.Hovered(), pal.hover, ui.Transparent)).Children(func() {
		ui.Row(c).Gap(tlPx(5, s)).AlignItems(ui.Center).Children(func() {
			a.pluginTimelineAvatar(c, p, q.AuthorAvatar, qName, tlPx(20, s), qSquare)
			rawText(c, qName).FontSize(hdrFont).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
			pluginTimelineVerifiedBadge(c, key+":qv", q.AuthorVerified, tlPx(15, s))
			if qHandle != "" && qHandle != qName {
				rawText(c, qHandle).FontSize(hdrFont).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
			}
			if strings.TrimSpace(q.TimeText) != "" {
				rawText(c, "·").FontSize(hdrFont).TextColor(pal.muted).Shrink(0)
				rawText(c, q.TimeText).FontSize(hdrFont).TextColor(pal.muted).SingleLine().Shrink(0)
			}
		})
		if qOrig != "" {
			a.pluginTimelineText(c, p, key+":qtxt", qtv.text, timelineTextOpts{
				size:       tlFont(14, s),
				lineHeight: 1.48,
				maxLines:   5,
				color:      pal.strong,
				links:      true,
			})
			a.pluginTimelineTransBar(c, p, key+":tr", qCacheKey, qOrig, qtv, q.Translatable, q.ID, false, true)
		}
		if strings.TrimSpace(q.PosterURL) != "" {
			aspect := float32(q.PosterAspect)
			if aspect <= 0 {
				aspect = 16.0 / 9.0
			}
			aspect = max(1.0, min(2.0, aspect))
			qh := float32(math.Round(float64(min(tlPx(200, s), max(tlPx(120, s), (mediaW-2*padX)/aspect)))))
			ui.Box(c).FillWidth().Height(qh).Radius(12).Clip().Background(pal.well).Children(func() {
				if p.img != nil {
					if bmp := p.img.getKeyed("@tlgrid:"+q.PosterURL, timelinePhotoDisplayURL(q.PosterURL), timelineGridEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).PassThrough()
					}
				}
				if q.Playable {
					playSz := tlPx(36, s)
					playIconSz := tlPx(14, s)
					ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
						ui.Box(c).Size(playSz, playSz).Radius(playSz/2).Center().Background(timelineBlue.Alpha(0.9)).Border(2, white).Children(func() {
							ui.Icon(c, iconPlay).Size(playIconSz, playIconSz).TextColor(white)
						})
					})
				}
			})
		}
	})
	if b.Clicked() && strings.TrimSpace(q.ID) != "" {
		qTr := q.Translation
		if qtv.tr != nil {
			qTr = qtv.tr
		}
		a.pluginOpenCardFor(p, plugin.CatalogCard{
			ID:                 q.ID,
			WorkID:             q.ID,
			Title:              q.Text,
			Description:        q.Text,
			ContentKind:        onOff(q.Playable, "", plugin.ContentKindGallery),
			Playable:           q.Playable,
			PosterURL:          q.PosterURL,
			PosterAspect:       q.PosterAspect,
			Actors:             []string{qName},
			AuthorID:           q.AuthorID,
			AuthorToken:        q.AuthorToken,
			AuthorHandle:       q.AuthorHandle,
			AuthorVerified:     q.AuthorVerified,
			AuthorAvatarSquare: q.AuthorAvatarSquare,
			AvatarURL:          q.AuthorAvatar,
			TimeText:           q.TimeText,
			Translation:        qTr,
			Translatable:       q.Translatable,
		})
	}
}

// ---------- 5-Group Engagement Bar ----------

func (a *app) pluginTimelineActionBar(
	c *ui.Context,
	p *pluginApp,
	key string,
	card plugin.CatalogCard,
	st *pluginNoteState,
	detailMode bool,
	cm *pluginComments,
	onReply func(),
) {
	s := p.uiScale()
	var social plugin.NoteSocial
	if st != nil {
		social = st.social
	}
	accent := pluginTimelineAccent(p)
	canInteract := st != nil && p.hasCap(plugin.CapInteract)
	barH := onOff(detailMode, tlPx(48, s), tlPx(30, s))
	iconSz := onOff(detailMode, tlPx(20, s), tlPx(17.5, s))
	countFont := tlFont(13, s)
	btnPadX := tlPx(6, s)
	btnGap := tlPx(5, s)

	actionBtn := func(k string, icon *ui.SVG, count int64, active bool, activeCol ui.Color, label, tooltip string, onClick func()) {
		b := ui.ButtonBase(c.Key(key + "-" + k)).Row().Height(barH).PaddingX(btnPadX).Gap(btnGap).Radius(barH / 2).
			AlignItems(ui.Center).FocusRing(false).Label(tl(label))
		if tooltip != "" {
			b.Tooltip(tl(tooltip))
		}
		hovered := b.Hovered()
		col := pal.muted
		if active || hovered {
			col = activeCol
		}
		if hovered {
			b.Background(activeCol.Alpha(0.10))
		}
		b.Children(func() {
			ui.Icon(c, icon).Size(iconSz, iconSz).TextColor(col).
				AnimatePose(ui.Pose{Scale: onOff(b.Pressed(), float32(0.86), 1)}, ui.Snappy)
			if count > 0 {
				rawText(c, fqFormatCompactCount(count)).FontSize(countFont).TextColor(col).SingleLine()
			}
		})
		if b.Clicked() && onClick != nil {
			onClick()
		}
	}

	ui.Row(c.Key(key)).Height(barH).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		// 1. Reply
		actionBtn("reply", iconCommentLine, social.Comments, false, accent, "回复", "", func() {
			if onReply != nil {
				onReply()
			} else if cm != nil {
				cm.wantFocus = true
			}
		})

		// 2. Repost
		actionBtn("repost", iconRepost, social.Shares, social.Reposted, timelineRepostColor, "转发", "", func() {
			if canInteract {
				a.pluginInteract(p, st, card.ID, plugin.InteractRepost)
			}
		})

		// 3. Like
		actionBtn("like", onOff(social.Liked, iconHeartFill, iconHeart), social.Likes, social.Liked, timelineLikeColor, "赞", "", func() {
			if canInteract {
				a.pluginInteract(p, st, card.ID, plugin.InteractLike)
			}
		})

		// 4. Views (feed bar only; detail shows views in metadata strip)
		if !detailMode {
			ui.Row(c.Key(key + "-views")).Height(barH).PaddingX(btnPadX).Gap(btnGap).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconViews).Size(iconSz, iconSz).TextColor(pal.muted)
				if social.Views > 0 {
					rawText(c, fqFormatCompactCount(social.Views)).FontSize(countFont).TextColor(pal.muted).SingleLine()
				}
			})
		}

		// 5. Bookmark & Share
		if detailMode {
			actionBtn("bookmark", onOff(social.Collected, iconBookmarkFill, iconBookmark), social.Collects, social.Collected, accent, "书签", "", func() {
				if canInteract {
					a.pluginInteract(p, st, card.ID, plugin.InteractCollect)
				}
			})
			actionBtn("share", iconShare, 0, false, accent, "分享", "复制帖子链接", func() {
				a.pluginTimelineCopyTweetURL(card, &social)
			})
		} else {
			ui.Row(c.Key(key + "-right")).Gap(tlPx(4, s)).AlignItems(ui.Center).Children(func() {
				actionBtn("bookmark", onOff(social.Collected, iconBookmarkFill, iconBookmark), 0, social.Collected, accent, "书签", "", func() {
					if canInteract {
						a.pluginInteract(p, st, card.ID, plugin.InteractCollect)
					}
				})
				actionBtn("share", iconShare, 0, false, accent, "分享", "复制帖子链接", func() {
					a.pluginTimelineCopyTweetURL(card, &social)
				})
			})
		}
	})
}

// ---------- ← 帖子 Thread Detail View (Photo/Text & Inline Video) ----------

func (a *app) pluginTimelineGalleryView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	g := pg.gallery
	var cm *pluginComments
	if _, ok := p.commentsCapable(); ok {
		if g.comments == nil {
			g.comments = newPluginComments(g.card.ID)
		}
		cm = g.comments
	}
	a.pluginTimelineDetailView(c, p, "pl-"+p.id+"-tl-gal:"+g.card.ID, g.card, g.detail, g.images, g.err,
		func() { a.pluginLoadGallery(p, pg) }, cm, nil, nil)
}

func (a *app) pluginTimelinePlayerView(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	var cm *pluginComments
	if _, ok := p.commentsCapable(); ok {
		if pl.comments == nil {
			pl.comments = newPluginComments(pl.card.ID)
		}
		cm = pl.comments
	}
	var detail *plugin.WorkDetail
	if !pl.detailLoading && (pl.detailLoaded || pl.detail.Card.ID != "") {
		detail = &pl.detail
	}
	a.pluginTimelineDetailView(c, p, "pl-"+p.id+"-tl-vid:"+pl.card.ID, pl.card, detail, nil, pl.detailErr,
		nil, cm, func() { a.pluginStage(c, p, pl, false) }, pl)
}

func (a *app) pluginTimelineDetailView(
	c *ui.Context,
	p *pluginApp,
	key string,
	card plugin.CatalogCard,
	detail *plugin.WorkDetail,
	images []plugin.GalleryImage,
	errMsg string,
	onRetry func(),
	cm *pluginComments,
	videoStage func(),
	pl *pluginPlayer,
) {
	if p.tl.detailOwner != card.ID {
		p.tl.detailOwner = card.ID
		p.tl.detailScroll = ui.ScrollState{}
	}
	if cm != nil && p.tl.replyFocusID == card.ID {
		cm.wantFocus = true
		p.tl.replyFocusID = ""
	}
	st := p.timelineNoteState(card, detail)
	var social *plugin.NoteSocial
	if st != nil {
		social = &st.social
	}
	name, handle, avatar, timeText, who := timelineAuthorInfo(card, social)
	verified, square := timelineAuthorBadge(card, social)

	body := strings.TrimSpace(card.Description)
	if detail != nil {
		body = strings.TrimSpace(pluginFirstNonEmpty(detail.Description, detail.Card.Description, detail.Card.Title, body))
	}
	if body == "" {
		body = strings.TrimSpace(card.Title)
	}
	quoted := card.Quoted
	if quoted == nil && detail != nil {
		quoted = detail.Card.Quoted
	}
	lc := card.LinkCard
	if lc == nil && detail != nil {
		lc = detail.Card.LinkCard
	}
	if len(images) == 0 && detail != nil && len(detail.Images) > 0 {
		images = detail.Images
	}

	// Follow target shared across author's tweets and profile page.
	followTarget := card.ID
	if who.ID != "" {
		followTarget = plugin.UserList(who)
	}
	followInit := false
	if social != nil {
		followInit = social.Following
	}
	followSt := p.noteState(followTarget, &plugin.NoteSocial{Following: followInit})
	if st != nil && followSt != nil {
		st.social.Following = followSt.social.Following
	}

	a.pluginTimelineShell(c, p, key, &p.tl.detailScroll, false,
		func(_ float32) {
			a.pluginTimelineBackHeader(c, p, key+"-head", "帖子", "", "", false, func() {
				if timelinePostURL(card, social) == "" {
					return
				}
				s := p.uiScale()
				accent := pluginTimelineAccent(p)
				btnH := tlPx(30, s)
				b := ui.ButtonBase(c.Key(key+"-copy-link")).Row().Height(btnH).PaddingX(tlPx(12, s)).Gap(tlPx(5, s)).Radius(btnH/2).
					AlignItems(ui.Center).Shrink(0).FocusRing(false).Label(tl("复制帖子链接")).Tooltip(tl("复制帖子链接"))
				hovered := b.Hovered()
				b.Background(onOff(hovered, accent.Alpha(0.14), pal.pillBg)).
					Border(1, onOff(hovered, accent.Alpha(0.45), pal.hairline))
				b.Children(func() {
					col := onOff(hovered, accent, pal.text)
					ui.Icon(c, iconLink).Size(tlPx(14, s), tlPx(14, s)).TextColor(col)
					ui.Text(c, tl("复制链接")).FontSize(tlFont(12.5, s)).FontWeight(600).TextColor(col).SingleLine()
				})
				if b.Clicked() {
					a.pluginTimelineCopyTweetURL(card, social)
				}
				a.pluginTimelinePostMenu(b, card, social)
			})
		},
		func(centerW float32) {
			s := p.uiScale()
			padY := tlPx(14, s)
			padX := tlPx(18, s)
			avSz := tlPx(timelineAvatarSize, s)
			avGap := tlPx(timelineAvatarGap, s)
			mediaW := max(tlPx(260, s), centerW-2*padX)

			// Focal Post block — NO opaque background so videoStage's nativeSurface punches through!
			focal := ui.Column(c.Key(key+"-focal")).Padding(padY, padX, 0, padX).Gap(tlPx(11, s))
			a.pluginTimelinePostMenu(focal, card, social)
			focal.Children(func() {
				// Author header + high-contrast Follow pill.
				ui.Row(c).Gap(avGap).AlignItems(ui.Center).Children(func() {
					a.pluginPersonButton(c, p, key+"-author", who, func(over bool) {
						ui.Row(c).Gap(avGap).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
							a.pluginTimelineAvatar(c, p, avatar, name, avSz, square)
							ui.Column(c).Gap(tlPx(1, s)).Shrink(1).MinWidth(0).Children(func() {
								ui.Row(c).Gap(tlPx(4, s)).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
									rawText(c, name).FontSize(tlFont(15.5, s)).FontWeight(700).
										TextColor(onOff(over, pluginTimelineAccent(p), pal.strong)).SingleLine().Shrink(1).MinWidth(0)
									pluginTimelineVerifiedBadge(c, key+"-v", verified, tlPx(17.5, s))
								})
								if handle != "" {
									rawText(c, handle).FontSize(tlFont(14, s)).TextColor(pal.muted).SingleLine()
								}
							})
						})
					})
					ui.Box(c).Grow(1)
					if who.ID == "" || who.ID != p.authInfo.UserID {
						a.pluginTimelineFollowPill(c, p, key+"-follow", followSt, followTarget, tlPx(34, s), tlPx(16, s))
					}
				})

				if errMsg != "" {
					a.pluginErrorBanner(c, key+":err", errMsg, onRetry)
				}

				// Scaled selectable focal body text (auto-translated by default when available).
				if body != "" {
					var at []plugin.NoteUser
					if social != nil {
						at = social.AtUsers
					}
					var inlineTr *plugin.PostTranslation
					switch {
					case detail != nil && detail.Translation != nil:
						inlineTr = detail.Translation
					case detail != nil && detail.Card.Translation != nil:
						inlineTr = detail.Card.Translation
					default:
						inlineTr = card.Translation
					}
					translatable := card.Translatable || (detail != nil && detail.Card.Translatable)
					cacheKey := "tw:" + card.ID
					tv := pluginTimelineResolveTrans(p, cacheKey, body, inlineTr)
					a.pluginTimelineText(c, p, key+"-body", tv.text, timelineTextOpts{
						size:       tlFont(17, s),
						lineHeight: 1.55,
						color:      pal.strong,
						at:         at,
						links:      true,
						selectable: true,
					})
					a.pluginTimelineTransBar(c, p, key+"-tr", cacheKey, body, tv, translatable, card.ID, false, false)
				} else if detail == nil && errMsg == "" && videoStage == nil {
					ui.Text(c, tl("载入中…")).FontSize(tlFont(14, s)).TextColor(pal.muted)
				}

				// Media block: inline native video stage OR 1/2/3/4 photo grid.
				if videoStage != nil {
					aspect := float32(card.PosterAspect)
					if aspect <= 0 {
						aspect = 16.0 / 9.0
					}
					aspect = max(0.75, min(1.78, aspect))
					stageH := float32(math.Round(float64(max(tlPx(320, s), min(tlPx(460, s), mediaW/aspect)))))
					// CRITICAL: NO Background() here so AVSampleBufferDisplayLayer shows through!
					ui.Column(c.Key(key + "-vstage")).FillWidth().Height(stageH).Radius(16).Clip().
						AlignItems(ui.Stretch).Children(func() {
						videoStage()
					})
					if pl != nil && len(pl.lines) > 1 {
						a.pluginTimelineQualityPills(c, p, pl, key+"-ql")
					}
				} else {
					a.pluginTimelineMediaBlock(c, p, key+"-media", card, images, mediaW, nil)
				}

				// X Article / External Link Preview card.
				if lc != nil {
					a.pluginTimelineLinkCard(c, p, key+"-link", lc, mediaW)
				}

				// Nested Quote-Tweet card.
				if quoted != nil {
					a.pluginTimelineQuotedCard(c, p, key+"-quote", quoted, mediaW)
				}

				// Metadata strip: timestamp · N 查看.
				var views int64
				if social != nil {
					views = social.Views
				}
				if timeText != "" || views > 0 {
					metaFont := tlFont(14.5, s)
					ui.Row(c.Key(key+"-meta")).Padding(tlPx(10, s), 0, tlPx(12, s), 0).Gap(tlPx(6, s)).AlignItems(ui.Center).Children(func() {
						if timeText != "" {
							rawText(c, timeText).FontSize(metaFont).TextColor(pal.muted)
						}
						if timeText != "" && views > 0 {
							rawText(c, "·").FontSize(metaFont).TextColor(pal.muted)
						}
						if views > 0 {
							rawText(c, fqFormatCompactCount(views)).FontSize(metaFont).FontWeight(700).TextColor(pal.strong)
							ui.Text(c, tl("查看")).FontSize(metaFont).TextColor(pal.muted)
						}
					})
				}

				ui.Box(c).Height(1).Background(pal.hairline)
				a.pluginTimelineActionBar(c, p, key+"-act", card, st, true, cm, nil)
				if st != nil && st.err != "" {
					rawText(c, st.err).FontSize(tlFont(12.5, s)).TextColor(pal.danger).MaxLines(2)
				}
				ui.Box(c).Height(1).Background(pal.hairline)
			})

			// Inline Reply Composer.
			if cm != nil {
				if _, ok := p.commentsPoster(); ok {
					a.pluginTimelineReplyComposer(c, p, key+"-reply", cm)
				}
				a.pluginTimelineRepliesStream(c, p, key+"-cm", cm)
			}
		},
	)
}

func (a *app) pluginTimelineQualityPills(c *ui.Context, p *pluginApp, pl *pluginPlayer, key string) {
	s := p.uiScale()
	pillH := tlPx(26, s)
	ui.Row(c.Key(key)).Gap(tlPx(6, s)).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Text(c, tl("清晰度")).FontSize(tlFont(12, s)).FontWeight(600).TextColor(pal.muted)
		for i, l := range pl.lines {
			line := l
			selected := pluginIsLineSelected(pl, line)
			lbl := pluginLineOptionLabel(line)
			btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s:%d:%s", key, i, line.ID))).Height(pillH).PaddingX(tlPx(10, s)).Radius(pillH / 2).
				Center().FocusRing(false).Label(rawStr(lbl))
			if selected {
				btn.Background(pluginTimelineAccent(p).Alpha(0.16)).Border(1, pluginTimelineAccent(p).Alpha(0.45))
			} else {
				btn.Background(onOff(btn.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
			}
			btn.Children(func() {
				rawText(c, lbl).FontSize(tlFont(11.5, s)).FontWeight(onOff(selected, 600, 500)).
					TextColor(onOff(selected, pluginTimelineAccent(p), pal.text)).SingleLine()
			})
			if btn.Clicked() {
				a.pluginSelectLine(p, pl, line)
			}
		}
	})
}

func (a *app) pluginTimelineReplyComposer(c *ui.Context, p *pluginApp, key string, cm *pluginComments) {
	s := p.uiScale()
	accent := pluginTimelineAccent(p)
	viewer := pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID, "我")
	ui.Column(c.Key(key)).Children(func() {
		ui.Column(c).Padding(tlPx(14, s), tlPx(18, s)).Gap(tlPx(8, s)).Children(func() {
			if cm.replyTo != "" {
				ui.Row(c).Gap(tlPx(6, s)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl("回复")).FontSize(tlFont(13, s)).TextColor(pal.muted)
					rawText(c, "@"+strings.TrimPrefix(cm.replyName, "@")).FontSize(tlFont(13, s)).FontWeight(600).TextColor(accent)
					ui.Box(c).Grow(1)
					if iconButton(c.Key(key+"-cancel-reply"), iconClose, tlPx(12, s), pal.muted, "取消回复").Clicked() {
						cm.replyTo = ""
						cm.replyName = ""
					}
				})
			}
			ui.Row(c).Gap(tlPx(12, s)).AlignItems(ui.Center).Children(func() {
				if uid := strings.TrimSpace(p.authInfo.UserID); uid != "" {
					a.pluginPersonButton(c, p, key+"-av", plugin.NoteUser{ID: uid, Name: viewer}, func(bool) {
						a.pluginTimelineAvatar(c, p, p.authInfo.Avatar, viewer, tlPx(36, s), false)
					})
				} else {
					a.pluginTimelineAvatar(c, p, p.authInfo.Avatar, viewer, tlPx(36, s), false)
				}
				in := ui.TextInputBase(c.Key(key+"-input"), &cm.draft).Bind(&cm.inputBox).Grow(1).MinWidth(0).Height(tlPx(40, s)).
					Placeholder(tl("发布你的回复")).FontSize(tlFont(16, s)).Label(tl("评论输入框"))
				if cm.wantFocus {
					in.Focus()
					cm.wantFocus = false
				}
				if in.Submitted() {
					a.pluginPostComment(p, cm)
				}
				empty := strings.TrimSpace(cm.draft) == ""
				sendH := tlPx(34, s)
				send := ui.ButtonBase(c.Key(key + "-send")).Height(sendH).PaddingX(tlPx(16, s)).Radius(sendH / 2).Center().
					FocusRing(false).Label(tl("发送回复")).Disabled(cm.sending || empty)
				send.Background(onOff(cm.sending || empty, accent.Alpha(0.45), onOff(send.Hovered(), accent.Alpha(0.88), accent))).Children(func() {
					ui.Text(c, tl(onOff(cm.sending, "…", "回复"))).FontSize(tlFont(14, s)).FontWeight(700).TextColor(white).SingleLine()
				})
				if send.Clicked() {
					a.pluginPostComment(p, cm)
				}
			})
			if cm.postErr != "" {
				ui.Text(c, tl("发布失败："+cm.postErr)).FontSize(tlFont(12.5, s)).TextColor(pal.danger).MaxLines(2)
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)
	})
}

func (a *app) pluginTimelineRepliesStream(c *ui.Context, p *pluginApp, key string, cm *pluginComments) {
	s := p.uiScale()
	if !cm.loaded && !cm.loading && cm.err == "" {
		a.pluginLoadComments(p, cm, true)
	}
	ui.Column(c.Key(key)).Children(func() {
		if cm.loading && len(cm.items) == 0 {
			ui.Row(c).Justify(ui.Center).Padding(tlPx(24, s), tlPx(18, s)).Children(func() {
				ui.Text(c, tl("载入中…")).FontSize(tlFont(14, s)).TextColor(pal.muted)
			})
			return
		}
		if cm.err != "" && len(cm.items) == 0 {
			ui.Box(c).Padding(tlPx(16, s), tlPx(18, s)).Children(func() {
				a.pluginErrorBanner(c, key, cm.err, func() { a.pluginLoadComments(p, cm, true) })
			})
			return
		}
		if cm.loaded && len(cm.items) == 0 {
			ui.Row(c).Justify(ui.Center).Padding(tlPx(24, s), tlPx(18, s)).Children(func() {
				ui.Text(c, tl("还没有回复")).FontSize(tlFont(14, s)).TextColor(pal.muted)
			})
			return
		}
		for _, it := range cm.items {
			a.pluginTimelineCommentThread(c, p, key, cm, it)
		}
		if cm.hasMore {
			ui.Row(c).Justify(ui.Center).Padding(tlPx(16, s), tlPx(18, s)).Children(func() {
				btnH := tlPx(34, s)
				b := ui.ButtonBase(c.Key(key + "-more")).Height(btnH).PaddingX(tlPx(16, s)).Radius(btnH / 2).Center().
					FocusRing(false).Label(tl("展开更多回复")).Disabled(cm.loading)
				b.Background(onOff(b.Hovered(), pal.hover, ui.Transparent)).Children(func() {
					ui.Text(c, tl(onOff(cm.loading, "载入中…", "展开更多回复"))).FontSize(tlFont(14, s)).FontWeight(600).
						TextColor(pluginTimelineAccent(p))
				})
				if b.Clicked() {
					a.pluginLoadComments(p, cm, false)
				}
				cm.auto.load(c, b, len(cm.items), !cm.loading && cm.err == "", func() { a.pluginLoadComments(p, cm, false) })
			})
		}
	})
}

// pluginTimelineCommentThread renders one root reply and its sub-replies
// connected by a 2px vertical thread rail down the center of the avatar axis.
func (a *app) pluginTimelineCommentThread(c *ui.Context, p *pluginApp, key string, cm *pluginComments, root plugin.CommentItem) {
	s := p.uiScale()
	avSz := tlPx(timelineAvatarSize, s)
	avGap := tlPx(timelineAvatarGap, s)
	rs := cm.expanded[root.ID]
	if rs == nil && len(root.Replies) > 0 {
		rs = &pluginReplyState{items: root.Replies, cursor: root.ReplyCursor, hasMore: root.ReplyHasMore}
		cm.expanded[root.ID] = rs
	}
	hasThread := (rs != nil && (len(rs.items) > 0 || rs.hasMore || rs.loading)) || root.ReplyHasMore || len(root.Replies) > 0
	connectorCol := onOff(pal.dark, pal.cardBorder, ui.Hex("#CFD9DE"))

	ui.Column(c.Key(key + ":" + root.ID)).Children(func() {
		// Root reply row.
		a.pluginTimelineReplyItemRow(c, p, key+":"+root.ID, cm, root, "", hasThread, connectorCol)

		// Sub-replies chained underneath on the same avatar axis.
		if rs != nil && len(rs.items) > 0 {
			for i, r := range rs.items {
				moreBelow := i < len(rs.items)-1 || rs.hasMore
				a.pluginTimelineReplyItemRow(c, p, key+":sub:"+r.ID, cm, r.CommentItem, r.ReplyTo, moreBelow, connectorCol)
			}
		}

		// Expand / load more sub-replies row.
		showExpand := (rs != nil && (rs.hasMore || rs.loading || rs.err != "")) || (rs == nil && root.ReplyHasMore)
		if showExpand {
			ui.Row(c.Key(key+"-exp-row:"+root.ID)).Padding(tlPx(4, s), tlPx(18, s), tlPx(12, s), tlPx(18, s)).Gap(avGap).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(avSz).Center().Children(func() {
					ui.Box(c).Width(2).Height(tlPx(18, s)).Background(connectorCol)
				})
				switch {
				case rs != nil && rs.loading:
					ui.Text(c, tl("载入回复中…")).FontSize(tlFont(13.5, s)).TextColor(pal.muted)
				case rs != nil && rs.err != "":
					if ui.Button(c.Key(key+"-repretry:"+root.ID), tl("回复加载失败，重试")).Clicked() {
						a.pluginLoadReplies(p, cm, root)
					}
				default:
					b := ui.ButtonBase(c.Key(key + "-exp:" + root.ID)).FocusRing(false).Label(tl("展开更多回复"))
					b.Children(func() {
						ui.Text(c, tl("展开更多回复")).FontSize(tlFont(13.5, s)).FontWeight(600).TextColor(pluginTimelineAccent(p))
					})
					if b.Clicked() {
						a.pluginLoadReplies(p, cm, root)
					}
				}
			})
		}

		ui.Box(c).Height(1).Background(pal.hairline)
	})
}

func (a *app) pluginTimelineReplyItemRow(
	c *ui.Context,
	p *pluginApp,
	key string,
	cm *pluginComments,
	it plugin.CommentItem,
	replyTo string,
	drawConnectorDown bool,
	connectorCol ui.Color,
) {
	s := p.uiScale()
	avSz := tlPx(timelineAvatarSize, s)
	avGap := tlPx(timelineAvatarGap, s)
	padTop := tlPx(14, s)
	padX := tlPx(18, s)
	who := plugin.NoteUser{ID: it.AuthorID, Name: it.Author, Token: it.AuthorToken}
	padBottom := onOff(drawConnectorDown, tlPx(6, s), padTop)
	clickable := strings.TrimSpace(it.ID) != ""
	cacheKey := "cm:" + it.ID
	if !clickable {
		cacheKey = key
	}
	tv := pluginTimelineResolveTrans(p, cacheKey, it.Text, it.Translation)
	row := ui.Row(c.Key(key)).Padding(padTop, padX, padBottom, padX).Gap(avGap).AlignItems(ui.Stretch)
	if clickable {
		row.Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(pal.hover)
		}
		a.pluginTimelinePostMenu(row, plugin.CatalogCard{
			ID:           it.ID,
			WorkID:       it.ID,
			AuthorID:     it.AuthorID,
			AuthorHandle: it.AuthorHandle,
		}, nil)
	}
	row.Children(func() {
		itSquare := it.AuthorAvatarSquare || strings.EqualFold(strings.TrimSpace(it.AuthorVerified), "business")
		itHandle := strings.TrimSpace(it.AuthorHandle)
		if itHandle != "" && !strings.HasPrefix(itHandle, "@") {
			itHandle = "@" + itHandle
		}
		// Left scaled gutter: avatar + vertical 2px thread connector line if chained.
		ui.Column(c).Width(avSz).AlignItems(ui.Center).Children(func() {
			a.pluginPersonButton(c, p, key+"-av", who, func(bool) {
				a.pluginTimelineAvatar(c, p, it.Avatar, it.Author, avSz, itSquare)
			})
			if drawConnectorDown {
				ui.Box(c).Width(2).Grow(1).MinHeight(tlPx(12, s)).Margin(tlPx(4, s), 0, 0, 0).Background(connectorCol)
			}
		})

		// Right content column.
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(tlPx(5, s)).Children(func() {
			ui.Row(c).Gap(tlPx(6, s)).AlignItems(ui.Center).Children(func() {
				a.pluginPersonButton(c, p, key+"-who", who, func(over bool) {
					ui.Row(c).Gap(tlPx(4, s)).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
						rawText(c, it.Author).FontSize(tlFont(14.5, s)).FontWeight(700).
							TextColor(onOff(over, pluginTimelineAccent(p), pal.strong)).SingleLine().Shrink(1).MinWidth(0)
						pluginTimelineVerifiedBadge(c, key+"-v", it.AuthorVerified, tlPx(15.5, s))
						if itHandle != "" && itHandle != it.Author {
							rawText(c, itHandle).FontSize(tlFont(13.5, s)).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
						}
					})
				})
				if it.IsAuthor {
					badgeH := tlPx(18, s)
					ui.Box(c).Radius(6).PaddingX(tlPx(6, s)).Height(badgeH).Center().Background(pluginTimelineAccent(p).Alpha(0.14)).Children(func() {
						ui.Text(c, tl("作者")).FontSize(tlFont(11, s)).FontWeight(700).TextColor(pluginTimelineAccent(p))
					})
				}
				if strings.TrimSpace(it.TimeText) != "" {
					timeFont := tlFont(13.5, s)
					rawText(c, "·").FontSize(timeFont).TextColor(pal.muted).Shrink(0)
					rawText(c, it.TimeText).FontSize(timeFont).TextColor(pal.muted).SingleLine().Shrink(0)
				}
			})
			if replyTo != "" {
				repFont := tlFont(13, s)
				ui.Row(c).Gap(tlPx(4, s)).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl("回复")).FontSize(repFont).TextColor(pal.muted)
					rawText(c, replyTo).FontSize(repFont).TextColor(pluginTimelineAccent(p))
				})
			}
			a.pluginTimelineText(c, p, key+"-txt", tv.text, timelineTextOpts{
				size:       tlFont(15, s),
				lineHeight: 1.52,
				color:      pal.strong,
				at:         it.AtUsers,
				links:      true,
				selectable: !clickable,
			})
			a.pluginTimelineTransBar(c, p, key+"-tr", cacheKey, it.Text, tv, it.Translatable, it.ID, false, false)
			a.pluginNoteCommentPics(c, p, key, it)

			// Mini reply action row.
			miniIcon := tlPx(15.5, s)
			miniFont := tlFont(12.5, s)
			ui.Row(c).Gap(tlPx(20, s)).Margin(tlPx(4, s), 0, 0, 0).AlignItems(ui.Center).Children(func() {
				if _, ok := p.commentsPoster(); ok {
					rep := ui.ButtonBase(c.Key(key + "-rep")).Row().Gap(tlPx(4, s)).AlignItems(ui.Center).FocusRing(false).Label(tl("回复"))
					col := onOff(rep.Hovered(), pluginTimelineAccent(p), pal.muted)
					rep.Children(func() {
						ui.Icon(c, iconCommentLine).Size(miniIcon, miniIcon).TextColor(col)
						if it.ReplyCount > 0 {
							rawText(c, fqFormatCompactCount(it.ReplyCount)).FontSize(miniFont).TextColor(col)
						}
					})
					if rep.Clicked() {
						cm.replyTo = it.ID
						cm.replyName = it.Author
						cm.wantFocus = true
					}
				}
				if strings.TrimSpace(it.ID) != "" && p.hasCap(plugin.CapInteract) {
					likeSt := p.noteState(it.ID, &plugin.NoteSocial{Likes: it.LikeCount, Liked: it.Liked})
					liked := likeSt.social.Liked
					likes := likeSt.social.Likes
					lb := ui.ButtonBase(c.Key(key + "-like")).Row().Gap(tlPx(4, s)).AlignItems(ui.Center).FocusRing(false).Label(tl("赞"))
					col := onOff(liked || lb.Hovered(), timelineLikeColor, pal.muted)
					lb.Children(func() {
						ui.Icon(c, onOff(liked, iconHeartFill, iconHeart)).Size(miniIcon, miniIcon).TextColor(col)
						if likes > 0 {
							rawText(c, fqFormatCompactCount(likes)).FontSize(miniFont).TextColor(col)
						}
					})
					if lb.Clicked() {
						a.pluginInteract(p, likeSt, it.ID, plugin.InteractLike)
					}
				} else {
					ui.Row(c).Gap(tlPx(4, s)).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, onOff(it.Liked, iconHeartFill, iconHeart)).Size(miniIcon, miniIcon).
							TextColor(onOff(it.Liked, timelineLikeColor, pal.muted))
						if it.LikeCount > 0 {
							rawText(c, fqFormatCompactCount(it.LikeCount)).FontSize(miniFont).TextColor(pal.muted)
						}
					})
				}
			})
		})
	})
	if clickable && row.Clicked() {
		rTr := it.Translation
		if tv.tr != nil {
			rTr = tv.tr
		}
		replyCard := plugin.CatalogCard{
			ID:                 it.ID,
			WorkID:             it.ID,
			Title:              it.Text,
			Description:        it.Text,
			ContentKind:        plugin.ContentKindGallery,
			Actors:             []string{it.Author},
			AvatarURL:          it.Avatar,
			AuthorID:           it.AuthorID,
			AuthorToken:        it.AuthorToken,
			AuthorHandle:       it.AuthorHandle,
			AuthorVerified:     it.AuthorVerified,
			AuthorAvatarSquare: it.AuthorAvatarSquare,
			TimeText:           it.TimeText,
			Translation:        rTr,
			Translatable:       it.Translatable,
			Social: &plugin.NoteSocial{
				AuthorID:           it.AuthorID,
				AuthorToken:        it.AuthorToken,
				AuthorName:         it.Author,
				AuthorHandle:       it.AuthorHandle,
				AuthorAvatar:       it.Avatar,
				AuthorVerified:     it.AuthorVerified,
				AuthorAvatarSquare: it.AuthorAvatarSquare,
				TimeText:           it.TimeText,
				Likes:              it.LikeCount,
				Liked:              it.Liked,
				Comments:           it.ReplyCount,
				AtUsers:            it.AtUsers,
			},
		}
		if len(it.Images) > 0 {
			replyCard.Media = make([]plugin.GalleryImage, len(it.Images))
			for i, u := range it.Images {
				replyCard.Media[i] = plugin.GalleryImage{URL: u}
			}
			replyCard.PosterURL = it.Images[0]
		}
		a.pluginOpenCardFor(p, replyCard)
	}
}

// ---------- x.com User Profile View ----------

func (a *app) pluginTimelineProfileHero(c *ui.Context, p *pluginApp, prefix string, up *pluginUserPage, fallbackWho plugin.NoteUser, isSelf bool) {
	s := p.uiScale()
	var prof *plugin.UserProfile
	who := fallbackWho
	if up != nil {
		prof = up.prof
		if strings.TrimSpace(up.who.ID) != "" {
			who = up.who
		}
	}

	name := pluginFirstNonEmpty(who.Name, who.ID)
	avatar := ""
	banner := ""
	handle := ""
	profVerified := ""
	profSquare := false
	if prof != nil {
		name = pluginFirstNonEmpty(prof.Name, name)
		avatar = prof.Avatar
		banner = prof.Banner
		handle = strings.TrimSpace(prof.RedID)
		profVerified = strings.TrimSpace(prof.Verified)
		profSquare = prof.AvatarSquare || strings.EqualFold(profVerified, "business")
	}
	if isSelf && strings.TrimSpace(avatar) == "" {
		avatar = strings.TrimSpace(p.authInfo.Avatar)
	}
	if handle == "" && who.ID != "" && !timelineAllDigits(who.ID) {
		handle = "@" + strings.TrimPrefix(who.ID, "@")
	}
	if handle != "" && !strings.HasPrefix(handle, "@") {
		handle = "@" + handle
	}

	padX := tlPx(18, s)
	bannerH := tlPx(196, s)
	actBarH := tlPx(52, s)
	heroH := bannerH + actBarH
	ringSz := tlPx(96, s)
	innerAvSz := tlPx(88, s)
	ringTop := bannerH - tlPx(46, s)
	ringRadius := ringSz / 2
	if profSquare {
		ringRadius = max(float32(6), float32(math.Round(float64(ringSz*0.22))))
	}

	// Scaled hero container: 3:1 banner + action bar + absolute overlapping avatar.
	bannerFallback := onOff(pal.dark, ui.Hex("#333639"), ui.Hex("#CFD9DE"))
	ui.Box(c.Key(prefix + "-hero")).FillWidth().Height(heroH).Children(func() {
		// 3:1 Banner strip.
		ui.Box(c.Key(prefix + "-banner")).Absolute().Top(0).Left(0).Right(0).Height(bannerH).Clip().
			Background(bannerFallback).Children(func() {
			if p.img != nil && strings.TrimSpace(banner) != "" {
				if bmp := p.img.getKeyed("@tlfull:"+banner, timelinePhotoDisplayURL(banner), commentFullEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
				}
			}
		})

		// Action bar strip right below the banner with right-aligned Follow pill.
		ui.Row(c.Key(prefix+"-actbar")).Absolute().Top(bannerH).Left(0).Right(0).Height(actBarH).
			Padding(0, padX).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if !isSelf && prof != nil && p.hasCap(plugin.CapInteract) && !strings.EqualFold(prof.ID, p.authInfo.UserID) {
				target := plugin.UserList(who)
				st := p.noteState(target, &plugin.NoteSocial{Following: prof.Following})
				a.pluginTimelineFollowPill(c, p, prefix+"-follow", st, target, tlPx(36, s), tlPx(18, s))
			}
		})

		// Outer ring + inner avatar overlapping banner.
		ui.Box(c.Key(prefix+"-avring")).Absolute().Top(ringTop).Left(padX).Size(ringSz, ringSz).Radius(ringRadius).Center().
			Background(pal.bg).Children(func() {
			a.pluginTimelineAvatar(c, p, avatar, name, innerAvSz, profSquare)
		})
	})

	// Identity, Bio, Location & Counts.
	ui.Column(c.Key(prefix+"-id")).Padding(tlPx(4, s), padX, tlPx(12, s), padX).Gap(tlPx(6, s)).Children(func() {
		ui.Row(c).Gap(tlPx(5, s)).AlignItems(ui.Center).Children(func() {
			rawText(c, name).FontSize(tlFont(20, s)).FontWeight(800).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
			pluginTimelineVerifiedBadge(c, prefix+"-id-v", profVerified, tlPx(20, s))
		})
		if handle != "" {
			rawText(c, handle).FontSize(tlFont(15, s)).TextColor(pal.muted).SingleLine()
		}
		switch {
		case prof == nil && up != nil && up.err != "":
			a.pluginErrorBanner(c, prefix+":prof", up.err, func() { a.pluginLoadUserProfile(p, up) })
		case prof == nil:
			ui.Text(c, tl("载入中…")).FontSize(tlFont(13.5, s)).TextColor(pal.muted)
		default:
			if strings.TrimSpace(prof.Desc) != "" {
				profID := pluginFirstNonEmpty(prof.ID, who.ID)
				bioCacheKey := "bio:" + profID
				bioTarget := ""
				if profID != "" {
					bioTarget = "profile:" + profID
				}
				bioTV := pluginTimelineResolveTrans(p, bioCacheKey, prof.Desc, prof.BioTranslation)
				a.pluginTimelineText(c, p, prefix+"-bio", bioTV.text, timelineTextOpts{
					size:       tlFont(15, s),
					lineHeight: 1.52,
					color:      pal.strong,
					links:      true,
					selectable: true,
				})
				a.pluginTimelineTransBar(c, p, prefix+"-bio-tr", bioCacheKey, prof.Desc, bioTV, prof.BioTranslatable, bioTarget, true, true)
			}
			if loc := strings.TrimSpace(prof.Location); loc != "" {
				locIcon := tlPx(14, s)
				ui.Row(c).Gap(tlPx(5, s)).AlignItems(ui.Center).Margin(tlPx(2, s), 0, 0, 0).Children(func() {
					ui.Icon(c, iconLocationPin).Size(locIcon, locIcon).TextColor(pal.muted)
					rawText(c, loc).FontSize(tlFont(14, s)).TextColor(pal.muted).SingleLine()
				})
			}
			statFont := tlFont(14, s)
			ui.Row(c).Gap(tlPx(20, s)).Margin(tlPx(4, s), 0, 0, 0).AlignItems(ui.Center).Wrap().Children(func() {
				stat := func(n int64, label string) {
					ui.Row(c).Gap(tlPx(4, s)).AlignItems(ui.Center).Children(func() {
						rawText(c, fqFormatCompactCount(n)).FontSize(statFont).FontWeight(700).TextColor(pal.strong)
						ui.Text(c, tl(label)).FontSize(statFont).TextColor(pal.muted)
					})
				}
				stat(prof.Follows, "正在关注")
				stat(prof.Fans, "关注者")
				if prof.Posts > 0 {
					stat(prof.Posts, "帖子")
				}
			})
		}
	})
}

func (a *app) pluginTimelineUserView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	up, l := pg.user, pg.search
	prof := up.prof
	prefix := "pl-" + p.id + "-tl-user:" + up.who.ID

	name := pluginFirstNonEmpty(up.who.Name, up.who.ID)
	profVerified := ""
	var postsCount int64
	if prof != nil {
		name = pluginFirstNonEmpty(prof.Name, name)
		profVerified = strings.TrimSpace(prof.Verified)
		postsCount = prof.Posts
	}
	sub := ""
	if postsCount > 0 {
		sub = fqFormatCompactCount(postsCount) + " " + tl("帖子")
	}

	isSelf := p.authInfo.SignedIn && strings.TrimSpace(p.authInfo.UserID) != "" &&
		(strings.EqualFold(strings.TrimSpace(up.who.ID), strings.TrimSpace(p.authInfo.UserID)) ||
			(prof != nil && strings.EqualFold(strings.TrimSpace(prof.ID), strings.TrimSpace(p.authInfo.UserID))))

	profileTabs := []plugin.FilterOption{
		{Value: "posts", Label: "帖子"},
		{Value: "replies", Label: "回复"},
		{Value: "media", Label: "媒体"},
	}
	if isSelf {
		profileTabs = append(profileTabs, plugin.FilterOption{Value: "likes", Label: "喜欢"})
	}
	activeTab := "posts"
	switch {
	case strings.HasPrefix(pg.list, "user_replies:"):
		activeTab = "replies"
	case strings.HasPrefix(pg.list, "user_media:"):
		activeTab = "media"
	case strings.HasPrefix(pg.list, "user_likes:"):
		activeTab = "likes"
	}

	a.pluginTimelineShell(c, p, prefix, &l.scroll, false,
		func(_ float32) {
			a.pluginTimelineBackHeader(c, p, prefix+"-head", name, sub, profVerified, true, nil)
		},
		func(centerW float32) {
			s := p.uiScale()
			padX := tlPx(18, s)
			a.pluginTimelineProfileHero(c, p, prefix, up, up.who, isSelf)

			// 帖子 | 回复 | 媒体 (+ 喜欢) underline tabs.
			a.pluginTimelineTabRow(c, p, prefix+"-tabs", profileTabs, activeTab, tlPx(48, s), func(opt plugin.FilterOption, on bool) {
				if on {
					return
				}
				switch opt.Value {
				case "replies":
					pg.list = "user_replies:" + up.who.ID + ":" + up.who.Token
				case "media":
					pg.list = "user_media:" + up.who.ID + ":" + up.who.Token
				case "likes":
					pg.list = "user_likes:" + up.who.ID + ":" + up.who.Token
				default:
					pg.list = plugin.UserList(up.who)
				}
				pg.search.reset()
				a.pluginLoadSearchPage(p, pg, false)
			})
			ui.Box(c).Height(1).Background(pal.hairline)

			// User tweet stream.
			if l.err != "" && !pluginGuestRefused(p, l) {
				ui.Box(c).Padding(tlPx(16, s), padX).Children(func() {
					a.pluginErrorBanner(c, prefix+":posts", l.err, func() { a.pluginLoadSearchPage(p, pg, false) })
				})
			}
			switch {
			case len(l.items) == 0 && (l.loading || !l.loaded && l.err == ""):
				ui.Row(c).Justify(ui.Center).Padding(tlPx(32, s), padX).Children(func() {
					ui.Text(c, tl("正在加载帖子…")).FontSize(tlFont(14, s)).TextColor(pal.muted)
				})
			case len(l.items) == 0 && l.loaded && l.err == "":
				ui.Row(c).Justify(ui.Center).Padding(tlPx(32, s), padX).Children(func() {
					ui.Text(c, tl("这里还没有帖子")).FontSize(tlFont(14, s)).TextColor(pal.muted)
				})
			case len(l.items) > 0:
				for i, card := range l.items {
					a.pluginTimelineTweetRow(c, p, fmt.Sprintf("%s:%s:%d:%s", prefix, activeTab, i, card.ID), card, centerW, l)
				}
			}
			a.pluginTimelineFoot(c, p, prefix+":foot", l, func() { a.pluginLoadSearchPage(p, pg, true) })
		},
	)
}

// ---------- x.com Search View ----------

func (a *app) pluginTimelineSearchView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	l := pg.search
	prefix := "pl-" + p.id + "-tl-search:" + pg.query + ":" + pg.sort
	curSort := pluginFirstNonEmpty(pg.sort, "Top")
	sortTabs := []plugin.FilterOption{
		{Value: "Top", Label: "热门"},
		{Value: "Latest", Label: "最新"},
		{Value: "Media", Label: "媒体"},
	}

	a.pluginTimelineShell(c, p, prefix, &l.scroll, true,
		func(_ float32) {
			s := p.uiScale()
			hdrH := tlPx(timelineHeaderH, s)
			backSz := tlPx(36, s)
			iconSz := tlPx(18, s)
			ui.Row(c.Key(prefix+"-bar")).Height(hdrH).Padding(0, tlPx(12, s)).Gap(tlPx(12, s)).AlignItems(ui.Center).Children(func() {
				back := ui.ButtonBase(c.Key(prefix+"-back")).Size(backSz, backSz).Radius(backSz / 2).Center().FocusRing(false).Label(tl("返回"))
				back.Background(onOff(back.Hovered(), pal.hover, ui.Transparent)).Children(func() {
					ui.Icon(c, iconBack).Size(iconSz, iconSz).TextColor(pal.strong)
				})
				if back.Clicked() {
					a.pluginPopFor(p)
				}
				ui.Box(c).Grow(1).MinWidth(0).Children(func() {
					a.pluginTimelineSearchPill(c, p, prefix+"-pill", tlPx(38, s))
				})
			})
			if pg.list == "" {
				a.pluginTimelineTabRow(c, p, prefix+"-tabs", sortTabs, curSort, tlPx(46, s), func(opt plugin.FilterOption, on bool) {
					if on {
						return
					}
					pg.sort = opt.Value
					pg.search.reset()
					a.pluginLoadSearchPage(p, pg, false)
				})
			}
		},
		func(centerW float32) {
			s := p.uiScale()
			padX := tlPx(18, s)
			if l.err != "" && !pluginGuestRefused(p, l) {
				ui.Box(c).Padding(tlPx(16, s), padX).Children(func() {
					a.pluginErrorBanner(c, prefix+":err", l.err, func() { a.pluginLoadSearchPage(p, pg, false) })
				})
			}
			switch {
			case len(l.items) == 0 && (l.loading || !l.loaded && l.err == ""):
				ui.Row(c).Justify(ui.Center).Padding(tlPx(32, s), padX).Children(func() {
					ui.Text(c, tl("正在搜索帖子…")).FontSize(tlFont(14, s)).TextColor(pal.muted)
				})
				return
			case len(l.items) == 0 && l.loaded && l.err == "":
				ui.Row(c).Justify(ui.Center).Padding(tlPx(32, s), padX).Children(func() {
					ui.Text(c, tl("没有找到相关帖子")).FontSize(tlFont(14, s)).TextColor(pal.muted)
				})
				return
			}

			for i, card := range l.items {
				a.pluginTimelineTweetRow(c, p, fmt.Sprintf("%s:%d:%s", prefix, i, card.ID), card, centerW, l)
			}
			a.pluginTimelineFoot(c, p, prefix+":foot", l, func() { a.pluginLoadSearchPage(p, pg, true) })
		},
	)
}
