package app

import (
	"math/rand/v2"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// 刷剧 (#47) plays one drama after another, picked at random from 发现's
// channels, as 抖音's feed plays videos: the wheel and ↑/↓ move to another
// drama instead of another episode. h.feed is the dramas shown in order, so
// that ↑ goes back to the one before; h.feed[h.feedIdx] is the one playing.

// hgFeedMinFresh is how many unseen dramas the pool keeps ahead before it
// loads the next page of a channel.
const hgFeedMinFresh = 6

// hgFeedScopes are what 刷剧 can be set to play (#62); a.hgFeedScope is the
// value chosen, "" for all of 发现, else the one channel it picks from.
var hgFeedScopes = []struct{ label, value string }{{"全部", ""}, {"真人剧", "真人剧"}, {"漫剧", "漫剧"}}

// hgFeedChannels are the channels of 发现 刷剧 picks from.
func (a *app) hgFeedChannels() []string {
	if a.hgFeedScope != "" {
		return []string{a.hgFeedScope}
	}
	return hgDiscoverChannels
}

// hgFeedNoun is what 刷剧 plays, as its messages name it.
func (a *app) hgFeedNoun() string {
	return onOff(a.hgFeedScope == "", "短剧", a.hgFeedScope)
}

// hgSetFeedScope makes 刷剧 play only scope from the next drama on, and moves
// on to one at once while a drama of 刷剧 plays.
func (a *app) hgSetFeedScope(scope string) {
	if a.hgFeedScope == scope {
		return
	}
	a.hgFeedScope = scope
	h := a.hg
	if h == nil {
		return
	}
	if h.feedIdx < len(h.feed) {
		h.feed = h.feed[:h.feedIdx+1] // those after were picked from the scope before
	}
	if hp := h.player; hp != nil && hp.feed {
		h.feedNav = time.Time{}
		a.hgFeedStep(1)
	}
}

// hgFeedEnsure starts 刷剧 on the drama it was on, or on a random one once
// 发现 has some; it loads them first.
func (a *app) hgFeedEnsure() {
	h := a.hg
	if h.top() != nil {
		return
	}
	if h.feedIdx < len(h.feed) {
		a.hgFeedOpen(h.feed[h.feedIdx])
		return
	}
	if s, ok := a.hgFeedPick(); ok {
		h.feed = append(h.feed, s)
		h.feedIdx = len(h.feed) - 1
		a.hgFeedOpen(s)
	}
}

// hgFreshEntry closes the drama 红果 was left on as it is switched to again
// with 进入时刷新 on (#1154): 刷剧 goes on to another drama, a list loads anew.
func (a *app) hgFreshEntry() {
	h := a.hg
	if h == nil || h.svc == nil {
		return
	}
	a.hgReleasePlayer() // the stage is resumeMainMode's to set (#905)
	h.discardStack()
	if h.root == hgRootFeed {
		h.feedIdx = len(h.feed)
		return // enterMode's hgFeedEnsure picks it
	}
	a.hgRefreshRoot()
}

// hgFeedPick takes a random drama 刷剧 has not shown, preferring those never
// watched, and loads more of 发现 when few are left. Once 发现 has no more,
// dramas shown before come round again.
func (a *app) hgFeedPick() (hg.Series, bool) {
	h := a.hg
	var fresh, watched []hg.Series
	for _, ch := range a.hgFeedChannels() {
		for _, s := range h.discoverList(ch).items {
			if h.feedSeen[s.ID] || s.ID == "" || s.IsUpcoming() {
				continue
			}
			if _, ok := hgMergedProgress(h, s.ID); ok {
				watched = append(watched, s)
			} else {
				fresh = append(fresh, s)
			}
		}
	}
	if len(fresh) < hgFeedMinFresh {
		a.hgFeedLoadMore()
	}
	pool := fresh
	if len(pool) == 0 {
		pool = watched
	}
	if len(pool) == 0 {
		if !a.hgFeedLoading() && len(h.feedSeen) > 1 {
			cur := ""
			if h.feedIdx < len(h.feed) {
				cur = h.feed[h.feedIdx].ID
			}
			h.feedSeen = map[string]bool{cur: true}
			return a.hgFeedPick()
		}
		return hg.Series{}, false
	}
	s := pool[rand.IntN(len(pool))]
	h.feedSeen[s.ID] = true
	return s, true
}

// hgFeedLoadMore loads the next page of the first channel that has one.
func (a *app) hgFeedLoadMore() {
	h := a.hg
	for _, ch := range a.hgFeedChannels() {
		l := h.discoverList(ch)
		switch {
		case l.loading:
			return
		case l.err.Kind != hg.ErrKindNone:
			continue
		case !l.loaded:
			a.hgLoadDiscover(ch, len(l.items) == 0)
			return
		case l.hasMore:
			a.hgLoadDiscover(ch, false)
			return
		}
	}
}

func (a *app) hgFeedLoading() bool {
	for _, ch := range a.hgFeedChannels() {
		if a.hg.discoverList(ch).loading {
			return true
		}
	}
	return false
}

// hgFeedOpen plays s in place of the drama playing, 网页全屏 or 全屏 kept,
// and its panel as the drama before left it: 刷剧 does not open 选集 by
// itself on each drama, as a drama opened from a list does (#62).
func (a *app) hgFeedOpen(s hg.Series) {
	h := a.hg
	drawer, tab, commentTab, full := false, hgDrawerTabEpisodes, 0, theaterDrawer{}
	if old := h.player; old != nil && old.feed {
		drawer, tab, commentTab, full = old.drawerOpen, old.drawerTab, old.commentTab, old.drawerFull
	}
	a.hgReleasePlayer()
	h.discardStack()
	a.hgOpenPlayer(s, nil, 0)
	hp := h.player
	hp.feed = true
	hp.drawerOpen, hp.drawerInit, hp.drawerTab, hp.commentTab, hp.drawerFull = drawer, true, tab, commentTab, full
}

// hgFeedStep moves 刷剧 to the drama after (delta 1) or before (-1).
func (a *app) hgFeedStep(delta int) {
	h := a.hg
	hp := h.player
	now := time.Now()
	if now.Sub(h.feedNav) < 400*time.Millisecond { // each drama gets a player of its own
		return
	}
	next := h.feedIdx + delta
	if next < 0 {
		a.indicate("已经是第一部了", "")
		return
	}
	if next >= len(h.feed) {
		s, ok := a.hgFeedPick()
		if !ok {
			a.indicate("正在找更多"+a.hgFeedNoun()+"…", "")
			return
		}
		h.feed = append(h.feed, s)
	}
	h.feedNav = now
	to := h.feed[next]
	a.slides++
	a.slide = &slide{n: a.slides, from: hp.coverOf(hp.epIdx), to: to.ID + ":0", dir: delta}
	h.feedIdx = next
	a.hgFeedOpen(to)
}

// hgSwipe is what the wheel and ↑/↓ do over the episode player: another
// episode, or in 刷剧 another drama; 刷剧 set to 换一集 (#62) goes on to
// another episode, and past the drama's first or last to another drama.
func (a *app) hgSwipe(delta int) {
	if hp := a.hg.player; hp != nil && hp.feed {
		if next := hp.epIdx + delta; a.hgFeedEpisodes && next >= 0 && next < len(hp.episodes) {
			a.hgStepEpisode(delta)
			return
		}
		a.hgFeedStep(delta)
		return
	}
	a.hgStepEpisode(delta)
}

// hgSegmented is a switch of labels over the video, sel the one on, as 刷剧's
// bar has them; it gives the one clicked, -1 for none, and whether the
// pointer is over it, which keeps the bar shown.
func hgSegmented(c *ui.Context, key, name string, labels []string, sel int, compact bool) (clicked int, hovered bool) {
	clicked = -1
	ui.Row(c.Key(key)).Height(28).Padding(0, 2, 0, 2).Radius(14).Shrink(0).AlignItems(ui.Center).
		Background(ui.RGBA(255, 255, 255, 0.12)).Children(func() {
		for i, label := range labels {
			on := i == sel
			b := ui.ButtonBase(c.Key(key + ":" + label)).Height(24).PaddingX(onOff(compact, float32(3), 10)).Radius(12).Center().
				FocusRing(false).Label(tl(name + "：" + label))
			switch {
			case on:
				b.Background(ui.RGBA(255, 255, 255, 0.92))
			case b.Hovered():
				b.Background(ui.RGBA(255, 255, 255, 0.14))
			}
			b.Children(func() {
				ui.Text(c, tl(hgSegmentText(label, compact))).FontSize(12).FontWeight(600).TextColor(onOff(on, ui.RGB(20, 20, 20), ui.RGBA(255, 255, 255, 0.78))).SingleLine()
			})
			hovered = hovered || b.Hovered()
			if b.Clicked() {
				clicked = i
			}
		}
	})
	return clicked, hovered
}

// hgSegmentText is what a choice of hgSegmented shows: compact in English, a shorter word.
func hgSegmentText(label string, compact bool) string {
	if compact && uiEnglish.Load() {
		switch label {
		case "换一部":
			return "整剧"
		case "换一集":
			return "单集"
		case "真人剧":
			return "真人"
		case "漫剧":
			return "动画"
		}
	}
	return label
}

// hgFeedBarW is how wide the compact hgFeedBar is, 追剧's icon after it: the
// texts in the UI font, which on Linux may be far wider than macOS's.
func hgFeedBarW(c *ui.Context) float32 {
	text := func(s string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: tl(s), Size: 12, Weight: 600})
		return w
	}
	w := float32(4 + 4 + 20 + 25 + 3*5) // both segmented's ends, 看完整's padding, 追剧's icon, the gaps
	for _, label := range []string{"换一部", "换一集"} {
		w += text(hgSegmentText(label, true)) + 6
	}
	for _, sc := range hgFeedScopes {
		w += text(hgSegmentText(sc.label, true)) + 6
	}
	return w + text("看完整")
}

// hgFeedBar is 刷剧's part of the bar over the video (#62): what the wheel
// and ↑/↓ move to, and what it plays. It tells whether the pointer is over it.
func (a *app) hgFeedBar(c *ui.Context, compact bool) bool {
	if !compact {
		ui.Text(c, tl("滚动或 ↑↓")).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.7)).SingleLine().Shrink(1).MinWidth(0)
	}
	step, overStep := hgSegmented(c, "hg-feed-swipe", "刷剧下滑", []string{"换一部", "换一集"}, onOff(a.hgFeedEpisodes, 1, 0), compact)
	if step >= 0 {
		a.hgFeedEpisodes = step == 1
	}
	labels := make([]string, len(hgFeedScopes))
	sel := 0
	for i, sc := range hgFeedScopes {
		labels[i] = sc.label
		if sc.value == a.hgFeedScope {
			sel = i
		}
	}
	scope, overScope := hgSegmented(c, "hg-feed-scope", "刷剧范围", labels, sel, compact)
	if scope >= 0 {
		a.hgSetFeedScope(hgFeedScopes[scope].value)
	}
	whole := ui.ButtonBase(c.Key("hg-feed-whole")).Height(28).PaddingX(10).Radius(14).Shrink(0).Center().
		FocusRing(false).Label(tl("看完整"))
	whole.Background(onOff(whole.Hovered(), ui.RGBA(255, 255, 255, 0.22), ui.RGBA(255, 255, 255, 0.12)))
	whole.Children(func() {
		ui.Text(c, tl("看完整")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
	})
	if whole.Clicked() {
		a.hgFeedWatchWhole()
	}
	return overStep || overScope || whole.Hovered()
}

// hgFeedWatchWhole is 看完整 (#251): 刷剧 stops on the drama playing and opens
// its 详情 in its place, to watch from any episode; Back from there comes
// back to 刷剧 on the same drama (hgPop).
func (a *app) hgFeedWatchWhole() {
	h := a.hg
	s := h.player.series
	a.hgStopPlayer()
	h.discardStack()
	a.hgOpenDetail(s)
}

// hgFeedView is 刷剧 before a drama plays: 发现 loading, or failing.
func (a *app) hgFeedView(c *ui.Context, h *hgApp) {
	ui.Column(c.Key("hg-feed-wait")).Grow(1).Center().Padding(24).Children(func() {
		for _, ch := range a.hgFeedChannels() {
			if l := h.discoverList(ch); l.err.Kind != hg.ErrKindNone && !a.hgFeedLoading() {
				a.hgErrorBanner(c, "hg-feed", l.err, func() { a.hgLoadDiscover(ch, len(l.items) == 0) })
				return
			}
		}
		ui.Text(c, tl("正在挑"+a.hgFeedNoun()+"…")).FontSize(13).TextColor(pal.faint)
	})
}
