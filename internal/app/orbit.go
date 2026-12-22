package app

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"douyin/internal/dy"
	"github.com/egoist/mygo/ui"
)

// orbitSource names which video list orbits the centered search hub.
// orbitPicks is the zero value and the fixed first landing source.
type orbitSource int

const (
	orbitPicks orbitSource = iota
	orbitFollow
	orbitLater
	orbitHistory
)

type orbitSourceSpec struct {
	id         orbitSource
	label      string
	needSignIn bool
}

var orbitSources = []orbitSourceSpec{
	{id: orbitPicks, label: "精选"},
	{id: orbitFollow, label: "关注", needSignIn: true},
	{id: orbitLater, label: "稍后", needSignIn: true},
	{id: orbitHistory, label: "历史", needSignIn: true},
}

// orbitState holds all UI state for the Orbital Home (引力场).
type orbitState struct {
	source         orbitSource
	userPicked     bool      // true once the user explicitly chooses a source pill
	hidden         bool      // 「收起周围画面」 pure-search mode
	hotOpen        bool      // 「热搜潜望」 opt-in hot-search popover
	offset         int       // starting index for 「换一批」 cycling
	pendingAdvance bool      // waiting for a freshly fetched ring before advancing
	theme          string    // "", "light", or "dark"; "" follows system appearance
	swipeAt        time.Time // last precise trackpad scroll event time
	scrollAt       time.Time // last committed scroll refresh time
}

// orbitCardRect is one card's placed rectangle on the orbital canvas.
type orbitCardRect struct {
	x, y, w, h float32
}

// orbitRing is how many covers ring the search hub at once.
const orbitRing = 8

var (
	iconOrbit   = strokeIcon(`<circle cx="12" cy="12" r="3"/><circle cx="12" cy="12" r="9" stroke-dasharray="3 3"/>`)
	iconRefresh = strokeIcon(`<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>`)
	iconEye     = strokeIcon(`<path d="M2 12s3.5-6.5 10-6.5S22 12 22 12s-3.5 6.5-10 6.5S2 12 2 12z"/><circle cx="12" cy="12" r="2.8"/>`)
	iconEyeOff  = strokeIcon(`<path d="M10.6 5.6A10.4 10.4 0 0 1 12 5.5c6.5 0 10 6.5 10 6.5a17 17 0 0 1-3.3 4.2"/><path d="M6.6 6.6A17.6 17.6 0 0 0 2 12s3.5 6.5 10 6.5c1.5 0 2.9-.3 4.1-.9"/><path d="m3 3 18 18"/>`)
	iconShuffle = strokeIcon(`<path d="m18 14 4 4-4 4"/><path d="m18 2 4 4-4 4"/><path d="M2 18h2a4 4 0 0 0 3.3-1.7l5.4-8.6A4 4 0 0 1 16 6h6"/><path d="M2 6h2a4 4 0 0 1 3.6 2.2"/><path d="M22 18h-6a4 4 0 0 1-3.3-1.8l-.4-.5"/>`)
	iconTrend   = strokeIcon(`<path d="m21 7-7.5 7.5-4.5-4.5L3 16"/><path d="M16 7h5v5"/>`)
	iconSun     = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/>`)
	iconMoon    = strokeIcon(`<path d="M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401"/>`)
)

func (a *app) isHome(p *page) bool {
	return a.home != nil && p == a.home && !p.plays()
}

func (a *app) orbitSpec(src orbitSource) orbitSourceSpec {
	for _, s := range orbitSources {
		if s.id == src {
			return s
		}
	}
	return orbitSources[len(orbitSources)-1]
}

// orbitSourcePage returns the underlying page supplying videos for src, or nil
// when the source requires login and is not yet available.
func (a *app) orbitSourcePage(src orbitSource) *page {
	switch src {
	case orbitFollow:
		if a.signedIn || (a.follow != nil && len(a.follow.list) > 0) {
			return a.follow
		}
		return nil
	case orbitLater:
		if a.mine != nil {
			return a.mine["稍后再看"]
		}
		return nil
	case orbitHistory:
		if a.mine != nil {
			return a.mine["观看历史"]
		}
		return nil
	default:
		if a.orbitPicks != nil {
			return a.orbitPicks
		}
		return a.picks
	}
}

// orbitPicksPage builds an independent, deduplicated, infinitely refreshable
// 精选 page for 引力场 so refreshing never duplicates videos or mirrors the
// sidebar 精选 list.
func (a *app) orbitPicksPage(c *dy.Client) *page {
	next := func() dy.Pager[dy.Video] {
		var tabs []int
		for _, tab := range dy.Tabs {
			if tab.ID != 0 {
				tabs = append(tabs, tab.ID)
			}
		}
		rand.Shuffle(len(tabs), func(i, j int) { tabs[i], tabs[j] = tabs[j], tabs[i] })
		streams := make([]dy.Pager[dy.Video], 0, len(tabs)+1)
		for _, id := range tabs {
			streams = append(streams, c.Picks(id))
		}
		streams = append(streams, c.Picks(0))
		return newOrbitStreamPager(streams, c.Feed, func(id string) bool {
			return a.picksHasID(id)
		})
	}
	return &page{title: "精选", grid: true, next: next(), restart: next}
}

func (a *app) picksHasID(id string) bool {
	if id == "" {
		return false
	}
	_, ok := a.picksIDs.Load(id)
	return ok
}

// newOrbitStreamPager merges multiple finite category pagers and an infinite
// fallback feed into one deduplicated stream that delivers at least orbitRing
// unseen videos per call and never loops back to already-seen video IDs.
func newOrbitStreamPager(streams []dy.Pager[dy.Video], infinite dy.Pager[dy.Video], skip func(id string) bool) dy.Pager[dy.Video] {
	var mu sync.Mutex
	seen := map[string]bool{}
	idx := 0
	staleInTab := 0

	return func() ([]dy.Video, error) {
		mu.Lock()
		defer mu.Unlock()
		var out []dy.Video
		var lastErr error
		const maxPulls = 6

		for pulls := 0; pulls < maxPulls && len(out) < orbitRing; pulls++ {
			var batch []dy.Video
			var err error
			if idx < len(streams) {
				batch, err = streams[idx]()
				if err != nil {
					lastErr = err
					idx++
					staleInTab = 0
					continue
				}
				if len(batch) == 0 {
					idx++
					staleInTab = 0
					continue
				}
			} else if infinite != nil {
				batch, err = infinite()
				if err != nil {
					lastErr = err
					break
				}
				if len(batch) == 0 {
					break
				}
			} else {
				break
			}

			added := 0
			for _, v := range batch {
				if v.ID != "" {
					if seen[v.ID] || (skip != nil && skip(v.ID)) {
						continue
					}
					seen[v.ID] = true
				}
				out = append(out, v)
				added++
			}
			if idx < len(streams) {
				if added == 0 {
					staleInTab++
					if staleInTab >= 1 {
						idx++
						staleInTab = 0
					}
				} else {
					staleInTab = 0
					// Rotate across categories after a full batch so consecutive rings stay varied.
					if len(out) >= orbitRing {
						idx++
					}
				}
			}
		}
		if len(out) == 0 && lastErr != nil {
			return nil, lastErr
		}
		return out, nil
	}
}

// ensureOrbitLoaded kicks off fetching the active orbit source when empty or
// running low on upcoming rings so 「换一批」 stays instant and non-repeating.
func (a *app) ensureOrbitLoaded() {
	src := a.orbitSourcePage(a.orbit.source)
	if src == nil || src.fetching || src.done || src.next == nil {
		return
	}
	if len(src.list) == 0 || len(src.list)-a.orbit.offset < 2*orbitRing {
		a.more(src)
	}
}

func (a *app) setOrbitSource(src orbitSource) {
	a.orbit.source = src
	a.orbit.userPicked = true
	a.orbit.offset = 0
	a.orbit.pendingAdvance = false
	if src == orbitHistory && a.mine != nil {
		a.freshHistory()
	}
	a.ensureOrbitLoaded()
}

// cycleOrbit advances to the next ring of unseen videos in the active source.
// When an infinite or still-loading source does not have a full next ring yet,
// it waits for the fresh fetch instead of looping back to already-seen videos.
func (a *app) cycleOrbit() {
	src := a.orbitSourcePage(a.orbit.source)
	if src == nil {
		return
	}
	if len(src.list) == 0 {
		a.ensureOrbitLoaded()
		return
	}
	nextOff := a.orbit.offset + orbitRing
	if nextOff+2*orbitRing > len(src.list) && !src.done && src.next != nil {
		a.more(src)
	}
	if nextOff+orbitRing <= len(src.list) {
		a.orbit.offset = nextOff
		a.orbit.pendingAdvance = false
		a.prefetchOrbitCovers()
		if src == a.orbitPicks {
			a.saveOrbitCache()
		}
		return
	}
	if !src.done && src.next != nil {
		a.orbit.pendingAdvance = true
		a.more(src)
		return
	}
	if nextOff < len(src.list) {
		a.orbit.offset = nextOff
	} else {
		a.orbit.offset = 0
	}
	a.orbit.pendingAdvance = false
}

func (a *app) prevOrbit() {
	if a.orbit.offset <= 0 {
		return
	}
	a.orbit.offset = max(0, a.orbit.offset-orbitRing)
	a.orbit.pendingAdvance = false
}

func (a *app) handleOrbitScroll(ev ui.InputEvent) bool {
	if a.windowWheel(ev) {
		return true
	}
	if ev.Kind != ui.InputScroll || ev.Momentum || ev.DY == 0 || a.orbit.hidden {
		return false
	}
	if ev.Precise {
		same := !a.orbit.swipeAt.IsZero() && ev.Time.Sub(a.orbit.swipeAt) < 200*time.Millisecond
		a.orbit.swipeAt = ev.Time
		if same {
			return true
		}
	}
	if !a.orbit.scrollAt.IsZero() && ev.Time.Sub(a.orbit.scrollAt) < 400*time.Millisecond {
		return true
	}
	if ev.DY > 0 {
		a.orbit.scrollAt = ev.Time
		a.cycleOrbit()
	} else if a.orbit.offset > 0 {
		a.orbit.scrollAt = ev.Time
		a.prevOrbit()
	}
	return true
}

// prefetchOrbitCovers warms visible (and upcoming) orbital covers as soon as
// videos arrive so covers render without waiting for an extra frame cycle.
func (a *app) prefetchOrbitCovers() {
	if a.img == nil || a.mode != modeDouyin {
		return
	}
	src := a.orbitSourcePage(a.orbit.source)
	if src == nil || len(src.list) == 0 {
		return
	}
	n := len(src.list)
	start := a.orbit.offset % n
	count := min(n, orbitRing)
	for i := range count {
		a.img.getSized(src.list[(start+i)%n].v.Cover, coverEdge)
	}
}

// onOrbitSourceLoaded completes a pending 「换一批」 advance once fresh videos arrive.
func (a *app) onOrbitSourceLoaded(p *page, added int) {
	if p == nil {
		return
	}
	if p == a.orbitPicks && added > 0 {
		a.saveOrbitCache()
	}
	if p != a.orbitSourcePage(a.orbit.source) {
		return
	}
	if a.orbit.pendingAdvance {
		nextOff := a.orbit.offset + orbitRing
		switch {
		case nextOff+orbitRing <= len(p.list):
			a.orbit.offset = nextOff
			a.orbit.pendingAdvance = false
			if p == a.orbitPicks {
				a.saveOrbitCache()
			}
		case p.done || added == 0:
			if nextOff < len(p.list) {
				a.orbit.offset = nextOff
			} else {
				a.orbit.offset = 0
			}
			a.orbit.pendingAdvance = false
		default:
			a.more(p)
		}
	}
	if added > 0 {
		a.prefetchOrbitCovers()
	}
	if a.isHome(a.cur()) && added > 0 && len(p.list)-a.orbit.offset < 2*orbitRing && !p.done && !p.fetching && p.next != nil {
		a.more(p)
	}
}

// playFromOrbit plays src's video idx on top of the Orbital Home so Escape
// or Back returns straight to the orbital canvas. src fetches what comes
// next, for both.
func (a *app) playFromOrbit(src *page, idx int) {
	if src == nil || idx < 0 || idx >= len(src.list) {
		return
	}
	a.open(&page{title: src.title, list: slices.Clone(src.list), idx: idx, from: src, fromGen: src.gen})
	a.pickLiveRoom(src.list[idx])
}

const (
	dockLeft       = float32(16)
	dockCollapsedW = float32(58)
	dockExpandedW  = float32(124)
	dockRowH       = float32(42) // a dock entry, its name beside the icon
	dockStackedH   = float32(52) // a dock entry with its name under the icon (#151)
	// contentLeft is where a page's content starts, right of the dock at rest;
	// the dock, opened, goes over it.
	contentLeft = dockLeft + dockCollapsedW + 14
	// dockAwayLeft is where it starts while the dock is away (pageLeft), and
	// dockEdgeW the strip along the window's left edge that brings it back.
	dockAwayLeft = float32(16)
	dockEdgeW    = float32(10)
)

type dockAwayMode string

const (
	dockAwayOff     = ""
	dockAwayPlaying = "playing"
	dockAwayAlways  = "always"
)

func normalizeDockAwayMode(mode string, legacyBool bool) string {
	switch mode {
	case dockAwayAlways, dockAwayPlaying:
		return mode
	case "":
		if legacyBool {
			return dockAwayPlaying
		}
	}
	return dockAwayOff
}

func (a *app) dockAway() bool {
	if a.mode == modeLive || a.split.on && !a.split.detached && a.split.zoomed {
		return false
	}
	if a.mode == modeFanqie && (a.fqBeside() || a.fq != nil && a.fq.top() != nil && a.fq.top().kind == fqPageReader) {
		return false
	}
	return a.dockAwayMode == dockAwayAlways || a.dockAwayMode == dockAwayPlaying && a.showsPlayer()
}

// pageLeft is where a page's content starts: right of the dock at rest, or
// near the window's edge while the dock is away.
func (a *app) pageLeft() float32 { return onOff(a.dockAway(), dockAwayLeft, contentLeft) }

// orbitFrame is the area 引力场's covers are drawn for: the window's at its
// usual size, less the dock at rest on the left and as much on the right. A
// larger or smaller area scales it.
const orbitFrameW, orbitFrameH = 1080, 820

// orbitScatter is the covers around the search field, in orbitFrame: of
// different sizes, some upright, set off from each other, so they read as
// thrown around it rather than laid out in a grid. Clockwise from the top left.
var orbitScatter = [orbitRing]orbitCardRect{
	{36, 92, 288, 162},   // top left
	{356, 70, 168, 224},  // top, upright
	{556, 120, 252, 142}, // top right
	{842, 210, 200, 266}, // right, upright
	{668, 508, 300, 169}, // bottom right
	{446, 496, 176, 234}, // bottom, upright
	{152, 522, 262, 147}, // bottom left
	{52, 286, 168, 210},  // left, upright
}

// orbitScale is how much orbitFrame grows or shrinks to fit a window w by h.
func orbitScale(w, h float32) float32 {
	return min(max(min((w-2*contentLeft)/orbitFrameW, h/orbitFrameH), 0.6), 1.3)
}

// orbitHubRect returns the centered search hub rectangle that surrounding cards
// must never overlap.
func orbitHubRect(w, h float32) (x, y, rw, rh float32) {
	rw = min(480, max(340, 480*orbitScale(w, h)))
	rh = 96
	return (w - rw) / 2, (h - rh) / 2, rw, rh
}

// orbitLayout is orbitScatter scaled to a window w by h and centered there.
func orbitLayout(w, h float32) []orbitCardRect {
	if w < 780 || h < 480 {
		return nil
	}
	s := orbitScale(w, h)
	ox, oy := (w-orbitFrameW*s)/2, (h-orbitFrameH*s)/2
	rects := make([]orbitCardRect, 0, orbitRing)
	for _, r := range orbitScatter {
		rects = append(rects, orbitCardRect{ox + r.x*s, oy + r.y*s, r.w * s, r.h * s})
	}
	return rects
}

// orbitView renders the full-canvas Orbital Home (引力场). The dock and the
// buttons at the top right are chrome's, over it as over every page.
func (a *app) orbitView(c *ui.Context) {
	w, h := a.roomSize(c)
	ui.Box(c.Key("orbit-root")).Fill().Children(func() {
		canvas := ui.Box(c.Key("orbit-canvas")).Fill().DragWindow().HandleInput(a.handleOrbitScroll)
		switch {
		case a.web.v != nil && a.web.layout, pal.dark:
			canvas.Background(pal.bg)
		default:
			canvas.RadialGradient(ui.RadialGradient{Center: ui.Point{X: 0.5, Y: 0.46}, Oklab: true, Stops: pal.veil})
		}
		canvas.Children(func() {
			if pal.dark && !(a.web.v != nil && a.web.layout) {
				// A faint sheen ringing the black center.
				ui.Box(c.Key("orbit-singularity")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
					RadialGradient(ui.RadialGradient{Center: ui.Point{X: 0.5, Y: 0.5}, Radius: min(w, h) * 0.62, Oklab: true, Stops: pal.veil}).
					HitTest(func(float32, float32, ui.Rect) bool { return false })
			}
			if !a.orbit.hidden {
				a.orbitCards(c, w, h)
			}
			ui.Box(c.Key("orbit-brand")).Absolute().Top(11).Left(brandBarLeft()).ZIndex(30).Children(func() {
				a.brandSwitcher(c)
			})
			a.orbitCenterHub(c, w, h)
		})
		if a.notes != nil || a.dms != nil {
			ui.Box(c.Key("orbit-side-panel")).Absolute().Top(60).Right(18).Bottom(18).ZIndex(40).Children(func() {
				if a.notes != nil {
					a.notePanel(c, a.notes)
				} else if a.dms != nil {
					a.dmPanel(c, a.dms)
				}
			})
		}
	})
}

// chrome is what every page shares, over it: the dock down the left and the
// buttons at the top right (including the update pill when a release is found).
func (a *app) chrome(c *ui.Context, p *page) {
	_, h := a.roomSize(c)
	a.dock(c, h)
	a.topRight(c)
}

func (a *app) pinButton(c *ui.Context) ui.Element {
	pinned := a.alwaysOnTop
	label := onOff(pinned, "取消置顶", "窗口置顶")
	icon := onOff(pinned, iconPinFilled, iconPin)
	color := onOff(pinned, pal.accent, pal.muted)
	b := ui.ButtonBase(c.Key("pin")).Size(32, 32).Center().Radius(999).
		Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if pinned {
		bg = onOff(b.Hovered(), pal.accent.Alpha(0.22), pal.accent.Alpha(0.14))
	} else if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	b.ContextMenu(func(m *ui.Menu) { // 透明度 at a click, the keys' steps (#15)
		for _, v := range seeThroughSteps {
			if m.Item(seeThroughLabel(v)).Radio(a.seeThrough == v).Chosen() {
				if a.pip == nil && v > 0.05 {
					a.alwaysOnTop = true
				}
				a.pickSeeThrough(v)
			}
		}
	})
	return b.Children(func() { pressedIcon(c, b, icon, 16) }).Tooltip(tl(label + " (" + pinKeyName + ")，右键调透明度"))
}

// accountCardW is the card's width, and accountCardPad its own padding: the
// covers inside it are sized from the two, so that three of them close the
// row exactly.
const (
	accountCardW   = 296
	accountCardPad = 12
)

// accountCard is the card that fades in under the account's picture in the
// top bar, as Douyin's own does: who is signed in, their signature and
// counts, what they keep, and the way out. It fades in as the pointer comes
// over the picture and back out as it leaves the card, with a moment's
// grace to cross the gap between the two.
func (a *app) accountCard(c *ui.Context, anchor ui.Element) {
	// The pointer's place, read from the picture, whose box is always there.
	// The card counts as the picture's own: the pointer crosses into it from
	// the picture, and the gap between the two is bridged by nearby's pad.
	hover := anchor.Hovered()
	if bb := anchor.Bounds(); bb.W > 0 {
		if px, py, _ := anchor.PointerPosition(); a.accountRect.W > 0 {
			hover = hover || nearby(a.accountRect, bb.X+px, bb.Y+py, 8)
		}
	}
	if !hover {
		a.accountMute = false // left it: over the picture again opens it
	}
	hover = hover && !a.accountMute
	if hover {
		a.refreshMe() // its counts as they are now, at most once in accountCooldown
		a.warmLikes()
	}

	// Leaving it is not closing it at once: a pointer on its way somewhere
	// else crosses the gap first, which the fade's own delay covers, and is
	// back before it starts. A press inside closes it straight away.
	fade := ui.Animation{Duration: 180 * time.Millisecond, Ease: func(x float32) float32 { return x * x * (3 - 2*x) }}
	if !hover && !a.accountMute {
		fade.Delay = 200 * time.Millisecond
	}
	target := float32(0)
	if hover {
		target = 1
	}
	card := ui.Column(c.Key("account-card")).Absolute().Top(42).Right(0).Width(accountCardW).Padding(accountCardPad).Gap(9).Radius(14).
		Clip().Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 18, 44, -10, pal.cardShadow).ZIndex(80)
	o := card.AnimateTo("card-fade", target, fade)
	if !hover && o <= 0.01 { // gone: no box left to cross into, no clicks taken
		a.accountRect = ui.Rect{}
		card.Opacity(0).HitTest(func(float32, float32, ui.Rect) bool { return false })
		return
	}
	card.Opacity(o).Translate(0, (1-o)*8)
	if r := card.Bounds(); r.W > 0 {
		a.accountRect = r
	}
	card.Children(func() {
		a.accountCardBody(c)
	})
}

// closeAccountCard shuts the card under the picture, and keeps it shut until
// the pointer has left the picture again: a press inside it goes where it
// says rather than leaving the card over the page it opened.
func (a *app) closeAccountCard() {
	a.accountMute = true
}

// nearby reports whether x, y is within pad of r.
func nearby(r ui.Rect, x, y, pad float32) bool {
	return x >= r.X-pad && x < r.X+r.W+pad && y >= r.Y-pad && y < r.Y+r.H+pad
}

// accountCardBody is the card's content: the account, its 喜欢 in covers,
// the lists it keeps, and 退出登录.
func (a *app) accountCardBody(c *ui.Context) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		a.avatar(c, pal, a.me.Avatar, a.me.Name, 44)
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(a.me.Name)).FontSize(15.5).FontWeight(700).TextColor(pal.strong).SingleLine()
			ui.Row(c).Gap(12).AlignItems(ui.Baseline).Children(func() {
				a.accountCounts(c, a.me, true, 11, 12)
			})
		})
	})
	if sig := strings.Join(strings.Fields(a.me.Signature), " "); sig != "" {
		ui.Text(c, tl(sig)).FontSize(11.5).TextColor(pal.faint).MaxLines(2)
	}
	var ids []string
	if h := a.me.Handle; h != "" {
		ids = append(ids, onOff(a.isTikTok(), "@"+h, "抖音号 "+h))
	}
	if a.me.Place != "" {
		ids = append(ids, "IP属地 "+a.me.Place)
	}
	if len(ids) > 0 {
		ui.Text(c, tl(strings.Join(ids, "   "))).FontSize(10.5).TextColor(pal.faint).SingleLine()
	}

	// 我的喜欢, in its first covers, as Douyin's card has it.
	if p := a.mine["喜欢"]; p != nil {
		a.accountLikeBlock(c, p)
	}
	a.accountRow(c, "收藏", "我的收藏", iconStar, count(a.me.Saves))
	a.accountRow(c, "观看历史", "观看历史", iconHistory, "30天内")
	a.accountRow(c, "稍后再看", "稍后再看", iconLater, "")
	a.accountRow(c, "作品", "我的作品", iconGrid, count(a.me.Works))
	a.accountSwitcher(c)

	ui.Box(c).Height(1).Background(pal.hairline).Margin(2, 0, 2, 0)
	lb := ui.ButtonBase(c.Key("acc:out")).Row().Height(32).PaddingX(8).Gap(8).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl("退出登录")).Cursor(ui.CursorPointer)
	if lb.Hovered() {
		lb.Background(pal.hover)
	}
	lb.Children(func() {
		ui.Icon(c, iconLogout).Size(15, 15).TextColor(pal.faint)
		ui.Text(c, tl("退出登录")).FontSize(13).TextColor(pal.muted).Grow(1)
	})
	if lb.Clicked() {
		a.closeAccountCard()
		a.logout()
	}
}

// relationTab is a list of the 关注 / 粉丝 dialog, in its order.
type relationTab int

const (
	relFollowing relationTab = iota
	relFollowers
)

var relationNames = [...]string{relFollowing: "关注", relFollowers: "粉丝"}

// relationList is one tab's accounts, a page at a time as it scrolls to its end.
type relationList struct {
	next          dy.Pager[dy.User]
	users         []dy.User
	loading, done bool
	err           string
	list          ui.ListState
}

// relationDialog lists the accounts the signed-in one follows and those
// following it, as the web's does from the counts, on the platform it was
// opened for.
type relationDialog struct {
	open   bool
	tiktok bool
	tab    relationTab
	lists  [len(relationNames)]*relationList
}

// openRelations opens the 关注 / 粉丝 dialog at tab, over the account card,
// which it closes.
func (a *app) openRelations(tab relationTab) {
	var following, followers dy.Pager[dy.User]
	switch {
	case a.isTikTok() && a.tt != nil:
		following, followers = a.tt.Following(), a.tt.Followers()
	case !a.isTikTok() && a.c != nil && a.me.ID != "":
		following, followers = a.c.Following(a.me.ID), a.c.Followers(a.me.ID)
	default:
		return
	}
	a.closeAccountCard()
	a.relations = relationDialog{open: true, tiktok: a.isTikTok(), tab: tab,
		lists: [...]*relationList{relFollowing: {next: following}, relFollowers: {next: followers}}}
}

// moreRelations loads l's next page, unless one is on its way or there is none.
func (a *app) moreRelations(l *relationList) {
	if l.loading || l.done {
		return
	}
	l.loading, l.err = true, ""
	next := l.next
	go func() {
		us, err := next()
		a.post(func() {
			l.loading = false
			switch {
			case err != nil:
				l.err = "没载入：" + err.Error()
			case len(us) == 0:
				l.done = true
			default:
				l.users = append(l.users, us...)
			}
		})
	}()
}

// relationsDialog is the 关注 / 粉丝 dialog: a tab for each list, each
// account in it a press away from its videos, with its follow button.
func (a *app) relationsDialog(c *ui.Context) {
	d := &a.relations
	if !d.open {
		return
	}
	if a.isTikTok() != d.tiktok { // its lists are the other platform's
		d.open = false
		return
	}
	ui.DialogBase(c.Key("relations"), &d.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.45))
		panel.Width(400).Height(560).Padding(14, 0, 0, 0).Gap(4).Radius(14).Background(pal.raised).Label(tl("关注和粉丝"))
		ui.Row(c).Height(40).PaddingX(22).Gap(26).AlignItems(ui.Center).Children(func() {
			for tab, name := range relationNames {
				tab := relationTab(tab)
				on := tab == d.tab
				b := ui.ButtonBase(c.Key("rel-tab:" + name)).Column().Gap(5).AlignItems(ui.Center).FocusRing(false).Label(tl(name + "列表"))
				b.Children(func() {
					color := onOff(on || b.Hovered(), pal.strong, pal.muted)
					ui.Text(c, tl(name)).FontSize(15).FontWeight(onOff(on, 700, 500)).TextColor(color).SingleLine()
					bar := ui.Box(c).Width(16).Height(3).Radius(2)
					if on {
						bar.Background(pal.accent)
					}
				})
				if b.Clicked() {
					d.tab = tab
				}
			}
			ui.Box(c).Grow(1)
			if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭关注和粉丝").Clicked() {
				d.open = false
			}
		})
		l := d.lists[d.tab]
		ui.List(c.Key("rel-list:"+relationNames[d.tab]), &l.list, len(l.users)+1, func(i int) {
			if i == len(l.users) {
				a.relationsFoot(c, l)
				return
			}
			u := l.users[i]
			fallback := u.FollowStatus
			if d.tab == relFollowing {
				fallback = max(fallback, 1) // followed, whatever the list says
			}
			ui.Row(c.Key("rel:"+u.ID)).Padding(6, 18, 6, 14).Gap(10).AlignItems(ui.Center).Children(func() {
				b := ui.ButtonBase(c.Key("open")).Row().Gap(12).Padding(6, 8).Radius(10).Grow(1).Shrink(1).MinWidth(0).
					AlignItems(ui.Center).FocusRing(false).Label(tl(u.Name)).Cursor(ui.CursorPointer)
				if b.Hovered() {
					b.Background(pal.hover)
				}
				b.Children(func() {
					a.avatar(c, pal, u.Avatar, u.Name, 40)
					ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Text(c, tl(u.Name)).FontSize(14).FontWeight(600).TextColor(pal.text).SingleLine()
						if sig := strings.Join(strings.Fields(u.Signature), " "); sig != "" {
							ui.Text(c, tl(sig)).FontSize(12).TextColor(pal.faint).SingleLine()
						}
					})
				})
				if b.Clicked() {
					d.open = false
					a.openAuthorHandle(a.cur(), u.Name, u.ID, u.Handle)
				}
				a.followPill(c, u.ID, u.UID, u.Name, fallback)
			})
		}).Grow(1)
	})
}

// relationsFoot ends a list of the 关注 / 粉丝 dialog: loading, why it did
// not load, or that there is no one. The list builds it only as it scrolls
// into view, which is when the next page loads; the pager knows without
// asking that there is none after the last.
func (a *app) relationsFoot(c *ui.Context, l *relationList) {
	if l.err == "" {
		a.moreRelations(l)
	}
	ui.Row(c.Key("foot")).Padding(12, 16, 16, 16).Justify(ui.Center).Children(func() {
		switch {
		case l.loading:
			ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
		case l.err != "":
			ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(l.err)).FontSize(12).TextColor(pal.faint)
				if ui.Button(c.Key("retry"), tl("重试")).Clicked() {
					a.moreRelations(l)
				}
			})
		case l.done && len(l.users) == 0:
			ui.Text(c, tl("还没有人")).FontSize(12).TextColor(pal.faint)
		}
	})
}

// warmLikes asks for 我的喜欢's first page as the account card opens, so its
// three covers are there before 主页-喜欢 has been entered. It asks only for a
// page that has nothing yet, nothing in flight and no error: a failed fetch
// would otherwise be retried every frame the card is open.
func (a *app) warmLikes() {
	p := a.mine["喜欢"]
	if p == nil || p.next == nil || len(p.list) > 0 || p.fetching || p.done || p.msg != "" {
		return
	}
	a.more(p)
}

// accountLikeBlock is 我的喜欢 in the card: its first covers, a press away
// from the list itself. The covers come from the page's first fetch, which
// accountCard asks for as the card opens (warmLikes), not only once 主页-喜欢
// has been entered.
func (a *app) accountLikeBlock(c *ui.Context, p *page) {
	b := ui.ButtonBase(c.Key("acc:喜欢")).Column().Gap(8).Padding(8).Radius(10).
		AlignItems(ui.Stretch).FocusRing(false).Label(tl("我的喜欢")).Cursor(ui.CursorPointer)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconHeartFill).Size(15, 15).TextColor(pal.accent)
			ui.Text(c, tl("我的喜欢")).FontSize(13).FontWeight(600).TextColor(pal.text).Grow(1)
			ui.Icon(c, iconNext).Size(13, 13).TextColor(pal.faint)
		})
		if len(p.list) == 0 {
			return
		}
		ui.Row(c).Gap(6).Children(func() {
			// Widths by hand, so that the three of them close the row
			// exactly however the gaps are counted.
			w := float32(accountCardW-2*accountCardPad-2*8-2*6) / 3
			for i := 0; i < 3 && i < len(p.list); i++ {
				v := p.list[i].v
				cov := ui.Box(c).Width(w).AspectRatio(3.0 / 4).Radius(6).Clip().Background(pal.well)
				cov.Children(func() {
					if bmp := a.img.getSized(v.Cover, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					}
				})
			}
		})
	})
	if b.Clicked() {
		a.closeAccountCard()
		a.showMine("喜欢")
	}
}

// accountRow is one of the card's lists: its mark, its name and its count,
// a press away from the list itself. A list the platform does not keep has
// no row.
func (a *app) accountRow(c *ui.Context, tab, label string, icon *ui.SVG, value string) {
	if a.mine[tab] == nil {
		return
	}
	if a.isTikTok() { // its account says nothing of its saves or works
		value = ""
	}
	b := ui.ButtonBase(c.Key("acc:" + tab)).Row().Height(32).PaddingX(8).Gap(9).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Cursor(ui.CursorPointer)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(pal.muted)
		ui.Text(c, tl(label)).FontSize(13).TextColor(pal.text).Grow(1)
		if value != "" {
			ui.Text(c, tl(value)).FontSize(12).TextColor(pal.faint)
		}
		ui.Icon(c, iconNext).Size(13, 13).TextColor(pal.faint)
	})
	if b.Clicked() {
		a.closeAccountCard()
		a.showMine(tab)
	}
}

// windowTopControls renders the window-scoped controls (update pill, theme,
// always-on-top, settings). In a horizontal split they stay at the window's
// true top-right (inside the side pane's top bar, next to the OS caption
// buttons) instead of crowding the main pane.
func (a *app) windowTopControls(c *ui.Context, compact bool) {
	if !compact {
		a.updatePill(c)
	}
	dark := a.effectiveIsDark()
	themeIcon := onOff(dark, iconSun, iconMoon)
	themeLabel := onOff(dark, "切换浅色主题", "切换深色主题")
	if iconButton(c.Key("theme"), themeIcon, 16, pal.muted, themeLabel).Clicked() {
		a.toggleEffectiveTheme()
	}
	if a.pinButton(c).Clicked() {
		a.toggleAlwaysOnTop()
	}
	ui.Box(c.Key("settings-wrap")).Children(func() {
		if iconButton(c.Key("settings"), iconSettings, 16, onOff(a.settingsOpen, pal.strong, pal.muted), "设置").Clicked() {
			a.settingsOpen = true
		}
		if (a.upd.found != nil && (a.upd.dismissed || compact) && !a.upd.busy) || a.pluginUpdateCount() > 0 {
			ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
				HitTest(func(float32, float32, ui.Rect) bool { return false })
		}
	})
}

func (a *app) topRight(c *ui.Context) {
	horizSplit := a.splitHorizontal()
	right := float32(18)
	if !horizSplit && !a.browserAbsorbsWindowCaption(c) {
		right += windowTitleBarRight(c)
	} else if horizSplit {
		right = 14
	}
	row := ui.Row(c.Key("top-right")).Absolute().Top(11).Right(right).Gap(6).AlignItems(ui.Center).ZIndex(30)
	w, _ := a.roomSize(c)
	if b := row.Bounds(); b.W > 0 {
		measured(c, &a.topRightX, b.X)
	} else if a.topRightX <= 0 {
		measured(c, &a.topRightX, w-right)
	}
	sv := c.Services()
	row.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W > 0 {
			measuredServices(sv, &a.topRightX, r.X)
		}
	})
	availW := w - right
	var nameW float32
	switch {
	case availW >= 1120:
		nameW = 100
	case availW >= 960:
		nameW = 56
	}
	row.Children(func() {
		if !horizSplit {
			a.updatePill(c)
			a.browserTopRightButton(c)
			ui.Box(c.Key("top-dl-wrap")).Children(func() {
				active := a.hasActiveDownloads()
				if iconButton(c.Key("top-downloads"), iconDownload, 16, onOff(active, pal.accent, pal.muted), "下载列表").Clicked() {
					a.openDownloadsList()
				}
				if active {
					ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).
						Background(pal.accent).
						HitTest(func(float32, float32, ui.Rect) bool { return false })
				}
			})
			dark := a.effectiveIsDark()
			themeIcon := onOff(dark, iconSun, iconMoon)
			themeLabel := onOff(dark, "切换浅色主题", "切换深色主题")
			if iconButton(c.Key("theme"), themeIcon, 16, pal.muted, themeLabel).Clicked() {
				a.toggleEffectiveTheme()
			}
			if a.pinButton(c).Clicked() {
				a.toggleAlwaysOnTop()
			}
		}
		if a.mode == modeHongguo && a.hg != nil && a.hg.showsGrid() {
			// Smaller cards, about twice the dramas to a screen (#199).
			if iconButton(c.Key("hg-dense"), iconGridDense, 16, onOff(a.hgDenseGrid, pal.strong, pal.muted), onOff(a.hgDenseGrid, "标准排列", "紧凑排列")).Clicked() {
				a.hgDenseGrid = !a.hgDenseGrid
			}
		}
		if a.isShortVideo() {
			if !a.isTikTok() {
				ui.Box(c.Key("dm-wrap")).Children(func() {
					if iconButton(c.Key("dm"), iconChat, 16, onOff(a.dms != nil, pal.strong, pal.muted), onOff(a.dms != nil, "收起私信", "私信")).Clicked() {
						if a.dms != nil {
							a.dms = nil
						} else {
							a.openDMs()
						}
					}
					countBadge(c, a.dmUnread())
				})
				ui.Box(c.Key("bell-wrap")).Children(func() {
					if iconButton(c.Key("bell"), iconBell, 16, onOff(a.notes != nil, pal.strong, pal.muted), onOff(a.notes != nil, "收起通知", "通知")).Clicked() {
						if a.notes != nil {
							a.notes = nil
						} else {
							a.openNotes()
						}
					}
					countBadge(c, a.unread)
				})
			}
			switch {
			case a.signedIn || a.me.Name != "":
				mine := a.mine[a.mineTab]
				on := a.isMine(a.pages[0])
				b := ui.ButtonBase(c.Key("account")).Height(32).Padding(0, onOff(nameW > 0, float32(11), 5), 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(mine != nil, "我的", a.me.Name))) // 我的 once it can open
				b.Background(onOff(on || b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, onOff(on, pal.tabActiveBd, pal.pillBorder)).Children(func() {
					a.avatar(c, pal, a.me.Avatar, a.me.Name, 22)
					if nameW > 0 {
						ui.Text(c, tl(a.me.Name)).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
					}
				})
				if b.Clicked() && mine != nil {
					a.closeAccountCard()
					a.showMine(a.mineTab)
				}
				// Until 我的 is known the card would have nothing to open.
				if a.mine != nil {
					a.accountCard(c, b)
				}
			case a.c != nil || a.isTikTok():
				b := ui.ButtonBase(c.Key("login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if b.Clicked() {
					a.openActiveLogin()
				}
			}
		} else if a.mode == modeHongguo && a.hg != nil {
			a.hgAccountCapsule(c, nameW)
		} else if a.mode == modeBili && a.bili != nil {
			b := a.bili
			if b.signedIn {
				btn := ui.ButtonBase(c.Key("bili-account")).Height(32).Padding(0, onOff(nameW > 0, float32(11), 5), 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(biliFirstNonEmpty(b.account.Name, "B站账号")))
				on := b.accountOpen
				btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
					Border(1, onOff(on || b.account.IsVIP(), pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
					a.biliAvatar(c, b, b.account.Avatar, b.account.Name, 22)
					if nameW > 0 {
						ui.Text(c, tl(biliFirstNonEmpty(b.account.Name, "已登录"))).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
					}
				})
				if btn.Clicked() {
					b.accountOpen = !b.accountOpen
				}
			} else if b.svc != nil {
				btn := ui.ButtonBase(c.Key("bili-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if btn.Clicked() {
					a.biliOpenLogin()
				}
			}
		} else if a.mode == modeYouTube && a.yt != nil {
			y := a.yt
			if y.signedIn {
				btn := ui.ButtonBase(c.Key("yt-account")).Height(32).Padding(0, onOff(nameW > 0, float32(11), 5), 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(ytFirstNonEmpty(y.account.Name, "YouTube 账号")))
				on := y.accountOpen
				btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
					Border(1, onOff(on, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
					a.ytAvatar(c, y, y.account.Avatar, y.account.Name, 22)
					if nameW > 0 {
						ui.Text(c, tl(ytFirstNonEmpty(y.account.Name, "已登录"))).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
					}
				})
				if btn.Clicked() {
					y.accountOpen = !y.accountOpen
				}
			} else if y.svc != nil {
				btn := ui.ButtonBase(c.Key("yt-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if btn.Clicked() {
					a.ytOpenLogin()
				}
			}
		} else if a.mode == modeRenren && a.rr != nil {
			r := a.rr
			if r.signedIn {
				btn := ui.ButtonBase(c.Key("rr-account")).Height(32).Padding(0, onOff(nameW > 0, float32(11), 5), 0, 5).Gap(7).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl(rrFirstNonEmpty(r.account.Nickname, "人人视频账号")))
				on := r.accountOpen
				btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
					Border(1, onOff(on || r.account.IsVIP, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
					a.rrAvatar(c, r, r.account.Avatar, r.account.Nickname, 22)
					if nameW > 0 {
						ui.Text(c, tl(rrFirstNonEmpty(r.account.Nickname, "已登录"))).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(pal.text).SingleLine().MaxWidth(nameW)
					}
				})
				if btn.Clicked() {
					r.accountOpen = !r.accountOpen
				}
			} else if r.svc != nil {
				btn := ui.ButtonBase(c.Key("rr-login")).Height(32).PaddingX(12).Gap(6).Radius(16).
					AlignItems(ui.Center).FocusRing(false).Label(tl("登录"))
				btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
					ui.Icon(c, iconUser).Size(14, 14).TextColor(pal.text)
					ui.Text(c, tl("登录")).FontSize(12.5).FontWeight(500).TextColor(pal.text)
				})
				if btn.Clicked() {
					a.rrOpenLogin()
				}
			}
		} else if a.mode == modeTVBox && a.tv != nil {
			t := a.tv
			btn := ui.ButtonBase(c.Key("tv-subs")).Height(32).PaddingX(12).Gap(6).Radius(16).
				AlignItems(ui.Center).FocusRing(false).Label(tl("片源"))
			on := t.subDialogOpen
			btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
				Border(1, onOff(on, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
				ui.Icon(c, iconLayers).Size(14, 14).TextColor(onOff(on, pal.accent, pal.text))
				ui.Text(c, tl("片源")).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
			})
			if btn.Clicked() {
				a.tvOpenSubDialog()
			}
		} else if a.mode == modeFanqie && a.fq != nil {
			a.fqTopRight(c)
		} else if a.mode == modeLive && a.ml != nil {
			a.liveTopRight(c)
		} else if a.mode == modeXimalaya && a.xm != nil {
			a.xmTopRight(c, nameW)
		} else if a.mode.isPlugin() && a.activePlugin() != nil {
			a.pluginTopRight(c, nameW)
		}
		if !horizSplit {
			ui.Box(c.Key("settings-wrap")).Children(func() {
				if iconButton(c.Key("settings"), iconSettings, 16, onOff(a.settingsOpen, pal.strong, pal.muted), "设置").Clicked() {
					a.settingsOpen = true
				}
				if (a.upd.found != nil && a.upd.dismissed && !a.upd.busy) || a.pluginUpdateCount() > 0 {
					ui.Box(c).Absolute().Top(5).Right(5).Size(7, 7).Radius(4).Background(pal.accent).
						HitTest(func(float32, float32, ui.Rect) bool { return false })
				}
			})
		}
	})
}

// dockLook is how a dock's entries show their names: beside the icons as the
// pointer opens the dock, or always under them (设置 › 侧栏显示文字, #151),
// the dock then as narrow as at rest.
type dockLook struct {
	stacked    bool
	labelAlpha float32
}

type dockFrameMetrics struct {
	key    string
	top    float32
	bottom float32
	winH   float32
	atEdge bool
	shown  bool
}

type backToTopTarget struct {
	list   *ui.ListState
	scroll *ui.ScrollState
}

func (t backToTopTarget) scrolled() bool {
	switch {
	case t.list != nil:
		first, last := t.list.Visible()
		return last >= first && first > 0
	case t.scroll != nil:
		return t.scroll.Y > 180
	default:
		return false
	}
}

func (t backToTopTarget) scrollToTop() {
	switch {
	case t.list != nil:
		t.list.ScrollTo(0, ui.Start)
	case t.scroll != nil:
		t.scroll.ScrollTo(0, 0, ui.Smooth)
	}
}

func (a *app) beginDockBackToTop() {
	a.dockFrameRect = dockFrameMetrics{}
	a.backToTop = backToTopTarget{}
}

func (a *app) finishDockBackToTop(c *ui.Context) {
	if !a.dockBackToTopVisible {
		return
	}
	shown := a.dockFrameRect.shown && !a.dockFrameRect.atEdge && a.backToTop.scrolled()
	if !shown {
		a.dockBackToTopKey = a.dockFrameRect.key
		a.dockBackToTopVisible = false
		c.Invalidate()
	}
}

// registerBackToTopList and registerBackToTopScroll name the page's grid,
// for 回到顶部 and the middle button's autoscroll.
func (a *app) registerBackToTopList(l *ui.ListState) {
	if l != nil {
		a.backToTop = backToTopTarget{list: l}
		a.scrollables.addList(l)
	}
}

func (a *app) registerBackToTopScroll(s *ui.ScrollState) {
	if s != nil {
		a.backToTop = backToTopTarget{scroll: s}
		a.scrollables.addScroll(s)
	}
}

const (
	dockMinTop        = float32(topBarHeight + 10)
	dockBottomClear   = float32(16)
	dockBackToTopSize = float32(44)
	dockBackToTopGap  = float32(10)
)

// dockFrame starts a mode's left dock of rows entries and divs dividers,
// centred down a window winH high, and tells its entries how to look.
// When the dock is taller than the safe vertical band in shorter windows,
// its height is capped and its container becomes vertically scrollable.
func (a *app) dockFrame(c *ui.Context, key string, winH float32, rows, divs int) (ui.Element, dockLook) {
	look := dockLook{stacked: a.dockLabels}
	rowH := onOff(look.stacked, dockStackedH, dockRowH)
	estH := float32(16) + float32(rows)*rowH + float32(divs)*5
	if children := rows + divs; children > 1 {
		estH += float32(children-1) * 5
	}
	bottomReserve := dockBottomClear
	if a.dockBackToTopKey == key && a.dockBackToTopVisible {
		bottomReserve += dockBackToTopGap + dockBackToTopSize
	}
	if a.edgeModesOffered() {
		bottomReserve += dockBackToTopGap + edgeModesH
	}
	maxH := max(rowH+16, winH-dockMinTop-bottomReserve)
	overflow := estH > maxH
	dockH := min(estH, maxH)
	top := max(dockMinTop, min((winH-dockH)/2, winH-bottomReserve-dockH))
	a.dockFrameRect = dockFrameMetrics{
		key:    key,
		top:    top,
		bottom: top + dockH,
		winH:   winH,
		atEdge: a.pageDockAtEdge(),
		shown:  true,
	}
	var dock ui.Element
	if overflow {
		dock = ui.Scroll(c.Key(key)).Height(dockH).ScrollbarInsets(14, 2, 14, 0)
	} else {
		dock = ui.Column(c.Key(key))
	}
	dock.Absolute().Left(dockLeft).Top(top).
		Padding(8, 7).Gap(5).Radius(22).Clip().AlignItems(ui.Stretch).
		Background(pal.dockTint).Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).Shadow(0, 16, 38, -8, pal.dockShadow).ZIndex(35)
	if a.dockFrameRect.atEdge {
		// Away, it waits past the window's left edge: the pointer at that edge
		// brings it out over the page, until it leaves the dock.
		edge := ui.Box(c.Key(key + "-edge")).Absolute().Left(0).Top(topBarHeight).Bottom(0).ZIndex(34)
		modesHovered, drawModes := a.edgeModes(c, key, top+dockH, winH)
		out := edge.Hovered() || dock.Hovered() || modesHovered
		edge.Width(onOff(out, dockLeft+dockExpandedW, dockEdgeW))
		shown := dock.AnimateTo("away", onOff(out, float32(1), 0), ui.Snappy)
		dx := -(dockLeft + dockExpandedW + 40) * (1 - shown)
		dock.Translate(dx, 0)
		away := !out && shown < 0.01
		if away && a.theater && !a.isShortVideo() {
			// Put away over a video, the docks #890 brought to 全屏 take neither
			// focus nor the pointer, as 全屏 had no dock before (#285).
			dock.Invisible()
		}
		drawModes(dx, away, out, dock.Hovered())
	}
	if look.stacked {
		return dock.Width(dockCollapsedW), look
	}
	progress := min(max(dock.AnimateTo("expand", onOff(dock.Hovered(), float32(1), 0), ui.Snappy), 0), 1)
	look.labelAlpha = min(max((progress-0.2)/0.8, 0), 1)
	open := onOff(uiEnglish.Load(), dockExpandedW+36, dockExpandedW) // room for New releases, Watch history
	return dock.Width(dockCollapsedW + (open-dockCollapsedW)*progress), look
}

// edgeModesH is 其他模式's height: one stacked dock entry and its frame.
const edgeModesH = dockStackedH + 16

// edgeModesOffered tells whether a dock at the left edge comes with 其他模式.
func (a *app) edgeModesOffered() bool {
	return a.pageDockAtEdge() && a.theater && a.showsPlayer() && !a.dockOff
}

// edgeModes is 其他模式, under a mode's dock come out of the left edge over
// a video in 网页全屏 or 全屏 (#890): resting on it lists the other modes
// beside it, so one edge gives the page's navigation and the switch to
// another mode without leaving the video first. 边缘浮窗 off leaves it out.
// hovered is whether the pointer is on the entry or its list; draw lays
// them out dx along with the dock, given whether the dock is put away, out,
// and under the pointer.
func (a *app) edgeModes(c *ui.Context, key string, dockBottom, winH float32) (hovered bool, draw func(dx float32, away, out, onDock bool)) {
	if !a.edgeModesOffered() {
		a.edgeModesOpen = false
		return false, func(float32, bool, bool, bool) {}
	}
	entryTop := max(dockMinTop, min(dockBottom+dockBackToTopGap, winH-dockBottomClear-edgeModesH))
	entry := ui.Column(c.Key(key+"-modes")).Absolute().Left(dockLeft).Top(entryTop).Width(dockCollapsedW).
		Padding(8, 3).Radius(22).Clip().AlignItems(ui.Stretch).
		Background(pal.dockTint).Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).Shadow(0, 16, 38, -8, pal.dockShadow).ZIndex(35)
	var modes []appMode
	for _, g := range a.visibleModeGroups() {
		modes = append(modes, g.modes...)
	}
	var list ui.Element
	listed, onList := a.edgeModesOpen, false
	if listed {
		listH := float32(len(modes))*38 + 10
		listTop := max(dockMinTop, min(entryTop+edgeModesH-listH, winH-dockBottomClear-listH))
		list = ui.Scroll(c.Key(key+"-mode-list")).Absolute().Left(dockLeft+dockCollapsedW+6).Top(listTop).
			MaxHeight(winH-listTop-dockBottomClear).Padding(5).Gap(4).Radius(14).
			Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 28, -8, pal.cardShadow).
			ZIndex(66).Transition(dockMotion).Label(tl("切换到其他模式"))
		onList = list.Hovered()
	}
	onEntry := entry.Hovered()
	return onEntry || onList, func(dx float32, away, out, onDock bool) {
		was := a.edgeModesOpen
		switch {
		case !out || onDock: // put away, or back on the page's navigation
			a.edgeModesOpen = false
		case onEntry:
			a.edgeModesOpen = true
		}
		if a.edgeModesOpen != was {
			c.Invalidate() // the list comes or goes next frame
		}
		if away {
			entry.Invisible()
		}
		entry.Translate(dx, 0).Children(func() {
			if dockRow(c, key+"-modes-open", iconGrid, "其他模式", a.edgeModesOpen, pal.strong, dockLook{stacked: true}, "") {
				a.edgeModesOpen = true
			}
		})
		if !listed {
			return
		}
		list.Children(func() {
			for _, m := range modes {
				active := m == a.mode
				name := a.modeAboutOf(m).short
				if a.split.on && m == a.split.side {
					name = name + "·副" // as edgeDock marks the side pane's
				}
				b := ui.ButtonBase(c.Key(key+"-mode:"+m.String())).Row().Height(34).Padding(0, 12, 0, 8).Gap(8).Radius(8).
					AlignItems(ui.Center).FocusRing(false).Label(tl("切换到 " + a.modeTitle(m))).
					Tooltip(tl(a.modeTitle(m) + "（" + a.modeKeyName(m) + "）"))
				switch {
				case b.Hovered():
					b.Background(pal.hover)
				case active:
					b.Background(pal.press)
				}
				b.Children(func() {
					ui.Image(c, a.modeLogo(m)).Size(22, 22)
					ui.Text(c, tl(name)).FontSize(12.5).FontWeight(onOff(active, 600, 500)).
						TextColor(onOff(active, pal.strong, pal.text)).SingleLine()
				})
				if b.Clicked() {
					a.edgeModesOpen = false
					if !active {
						a.switchMode(m)
					}
				}
			}
		})
	}
}

// renderDockBackToTop renders the standalone circular "回到顶部" button below
// the left navigation dock once the active video grid/list has scrolled past
// the top (#578).
func (a *app) renderDockBackToTop(c *ui.Context) {
	shown := a.dockFrameRect.shown && !a.dockFrameRect.atEdge && a.backToTop.scrolled()
	prevVisible := a.dockBackToTopVisible
	if a.dockBackToTopKey != a.dockFrameRect.key || prevVisible != shown {
		a.dockBackToTopKey = a.dockFrameRect.key
		a.dockBackToTopVisible = shown
		if shown || prevVisible {
			c.Invalidate()
		}
	}
	if !shown {
		return
	}
	left := dockLeft + (dockCollapsedW-dockBackToTopSize)/2
	top := min(a.dockFrameRect.bottom+dockBackToTopGap, a.dockFrameRect.winH-dockBottomClear-dockBackToTopSize)
	b := ui.ButtonBase(c.Key("dock-back-to-top")).Absolute().Left(left).Top(top).
		Size(dockBackToTopSize, dockBackToTopSize).Radius(dockBackToTopSize/2).
		Center().FocusRing(false).Label(tl("回到顶部")).Tooltip(tl("回到顶部")).
		Border(1, pal.dockBorder).
		InsetShadow(0, 1, 0, 0, pal.dockInset).
		Shadow(0, 10, 26, -6, pal.dockShadow).
		ZIndex(35)
	hoverBg := pal.dockHoverBg.Over(pal.dockTint).Alpha(float32(pal.dockTint.A) / 255)
	bg := onOff(b.Hovered(), hoverBg, pal.dockTint)
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond, Oklab: true}))
	color := onOff(b.Hovered(), pal.strong, pal.muted)
	iconScale := float32(1)
	switch {
	case b.Pressed():
		iconScale = 0.9
	case b.Hovered():
		iconScale = 1.1
	}
	b.Children(func() {
		ui.Icon(c, iconBackToTop).Size(18, 18).TextColor(color).AnimatePose(ui.Pose{Scale: iconScale}, ui.Snappy)
	})
	if b.Clicked() {
		a.backToTop.scrollToTop()
	}
}

// dockRow draws one entry of a mode's left dock and reports whether it was
// clicked. A dot, when named, marks something new behind the entry.
func dockRow(c *ui.Context, key string, icon *ui.SVG, label string, on bool, activeText ui.Color, look dockLook, dot string) bool {
	b := ui.ButtonBase(c.Key(key)).Radius(14).AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	if look.stacked {
		b.Column().Height(dockStackedH).Gap(3).Justify(ui.Center)
	} else {
		b.Row().Height(dockRowH).Padding(0, 6, 0, 11).Gap(10).Justify(ui.Start)
	}
	bg, color := ui.Transparent, pal.muted
	switch {
	case on:
		bg, color = pal.dockActiveBg, activeText
	case b.Hovered():
		bg, color = pal.dockHoverBg, pal.text
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 140 * time.Millisecond, Oklab: true}))
	iconScale := float32(1)
	switch {
	case b.Pressed():
		iconScale = 0.9
	case b.Hovered():
		iconScale = 1.1
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(22, 22).TextColor(color).AnimatePose(ui.Pose{Scale: iconScale}, ui.Snappy)
		if dot != "" {
			ui.Box(c.Key(key+"-dot")).Absolute().Top(onOff(look.stacked, float32(6), 8)).Left(27).Size(8, 8).Radius(4).
				Background(pal.accent).Label(tl(dot))
		}
		switch {
		case look.stacked && uiEnglish.Load(): // two short lines under the icon, the dock no wider
			size := float32(9.5)
			for _, w := range strings.Fields(tl(label)) { // a long word smaller, not broken: Downloads
				size = min(size, onOff(len(w) > 10, float32(7.5), onOff(len(w) > 8, float32(8.5), size)))
			}
			ui.Text(c, tl(label)).FontSize(size).LineHeight(1.05).FontWeight(onOff(on, 600, 500)).TextColor(color).
				MaxLines(2).TextAlign(ui.Center).MaxWidth(dockCollapsedW - 12)
		case look.stacked:
			ui.Text(c, tl(label)).FontSize(11).FontWeight(onOff(on, 600, 500)).TextColor(color).SingleLine()
		case look.labelAlpha > 0.01:
			ui.Text(c, tl(label)).FontSize(13.5).FontWeight(onOff(on, 600, 500)).
				TextColor(color).SingleLine().Opacity(look.labelAlpha).
				AnimatePose(ui.Pose{X: (1 - look.labelAlpha) * -6}, ui.Snappy)
		}
	})
	return b.Clicked()
}

// dock is the navigation down the left of every page: icons at rest, their
// names as the pointer comes over it, or always under them (#151). The root
// shown is marked; pressed again it is refreshed, 引力场 bringing the next
// ring of covers.
func (a *app) dock(c *ui.Context, h float32) {
	if !a.isTikTok() {
		a.renderDouyinDock(c, h)
		return
	}
	type dockItem struct {
		key   string
		icon  *ui.SVG
		label string
		page  *page
	}
	var items []dockItem
	if a.ttFeed != nil {
		items = append(items, dockItem{key: "tt-feed", icon: iconSpark, label: "For You", page: a.ttFeed})
	}
	if a.ttFollow != nil {
		items = append(items, dockItem{key: "tt-follow", icon: iconFollow, label: "关注", page: a.ttFollow})
	}
	if a.ttLive != nil {
		items = append(items, dockItem{key: "tt-live", icon: iconLive, label: "直播", page: a.ttLive})
	}

	rows, divs := 2+len(items), 1 // 历史, 下载列表 and their divider
	root := a.pages[0]
	dock, look := a.dockFrame(c, "dock", h, rows, divs)
	dock.Children(func() {
		if dockRow(c, "dock:hist", iconHistory, "历史", a.hubUI.open, pal.strong, look, "") {
			a.openHubHistory()
		}
		if dockRow(c, "dock:downloads", iconDownload, "下载列表", a.dl.open, pal.strong, look, "") {
			a.dl.open = true
		}
		ui.Box(c.Key("div-hist")).Height(1).Margin(2, 10).Background(pal.hairline)
		for _, it := range items {
			if dockRow(c, "dock:"+it.key, it.icon, it.label, it.page == root, pal.strong, look, "") && it.page != nil {
				a.root(it.page)
			}
		}
	})
}

func (a *app) orbitCenterHub(c *ui.Context, w, h float32) {
	hx, hy, hw, _ := orbitHubRect(w, h)
	q := strings.TrimSpace(a.query)
	srcPage := a.orbitSourcePage(a.orbit.source)
	spec := a.orbitSpec(a.orbit.source)

	ui.Column(c.Key("orbit-hub")).Absolute().Left(hx).Top(hy).Width(hw).AlignItems(ui.Center).ZIndex(25).Children(func() {
		focused := c.Focused(a.searchBox)
		field := ui.Row(c.Key("orbit-search-bar")).Width(hw).Height(52).Radius(20).Padding(0, 10, 0, 18).Gap(8).
			AlignItems(ui.Center).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).
			InsetShadow(0, 1, 0, 0, pal.searchInset)
		if pal.dark {
			field.Shadow(0, 0, 64, 4, pal.searchShadow)
		} else {
			field.Shadow(0, 14, 38, -6, pal.searchShadow)
		}
		field.Children(func() {
			ui.Icon(c, iconSearch).Size(16, 16).TextColor(onOff(focused, pal.text, pal.muted))
			in := ui.TextInputBase(c.Key("orbit-search"), &a.query).Bind(&a.searchBox).Grow(1).
				Placeholder(tl("搜索…")).FontSize(15).Label(tl("搜索"))
			if in.Submitted() {
				a.orbit.hotOpen = false
				a.search(a.query)
			} else if in.Changed() {
				a.suggest()
			}
			if a.query != "" {
				if iconButton(c.Key("orbit-clear"), iconClose, 13, pal.muted, "清空搜索").Clicked() {
					a.cancelSuggestions()
					a.query, a.sugFor, a.sugs = "", "", nil
				}
				return
			}
			if srcPage != nil && len(srcPage.list) > 0 && !a.orbit.hidden {
				btn := refreshIconButton(c.Key("orbit-cycle"), 14, onOff(a.orbit.pendingAdvance, pal.accent, pal.faint), "换一批")
				if a.orbit.pendingAdvance {
					btn.Opacity(0.6)
				} else if btn.Clicked() {
					a.cycleOrbit()
				}
			}
			eyeIcon := onOff(a.orbit.hidden, iconEye, iconEyeOff)
			eyeLabel := onOff(a.orbit.hidden, "显示周围画面", "收起周围画面")
			if iconButton(c.Key("orbit-hide"), eyeIcon, 15, onOff(a.orbit.hidden, pal.text, pal.faint), eyeLabel).Clicked() {
				a.orbit.hidden = !a.orbit.hidden
			}
			if len(a.hot) > 0 {
				if iconButton(c.Key("orbit-hot-btn"), iconTrend, 15, onOff(a.orbit.hotOpen, pal.text, pal.faint), "热搜潜望").Clicked() {
					a.orbit.hotOpen = !a.orbit.hotOpen
				}
			}
		})

		ui.Row(c.Key("orbit-sources")).Gap(6).Margin(14, 0, 0, 0).Justify(ui.Center).Children(func() {
			for _, s := range orbitSources {
				on := a.orbit.source == s.id
				b := ui.ButtonBase(c.Key("src:" + s.label)).Height(27).PaddingX(12).Radius(14).
					Center().FocusRing(false).Label(tl(s.label))
				bg, tc := ui.Transparent, pal.muted
				switch {
				case on:
					bg, tc = pal.tabActiveBg, pal.text
					b.Border(1, pal.tabActiveBd)
				case b.Hovered():
					bg, tc = pal.tabHoverBg, pal.text
				}
				b.Background(bg).Children(func() {
					ui.Text(c, tl(s.label)).FontSize(12.5).FontWeight(onOff(on, 600, 500)).TextColor(tc).SingleLine()
				})
				if b.Clicked() {
					a.setOrbitSource(s.id)
				}
			}
		})

		if srcPage == nil && spec.needSignIn && a.c != nil {
			b := ui.ButtonBase(c.Key("orbit-signin-cta")).Margin(12, 0, 0, 0).Height(30).PaddingX(14).Radius(15).
				Center().Background(pal.pillBg).Border(1, pal.pillBorder).
				FocusRing(false).Label(tl("扫码登录查看"))
			b.Children(func() {
				ui.Text(c, tl("登录查看"+spec.label)).FontSize(12).FontWeight(500).TextColor(pal.text)
			})
			if b.Clicked() {
				a.openLogin()
			}
		}

		a.orbitPopover(c, hw, q, focused)
	})
}

func (a *app) orbitPopover(c *ui.Context, hw float32, q string, focused bool) {
	var words []string
	isHot := false
	switch {
	case focused && q != "" && q == a.sugFor && len(a.sugs) > 0:
		words = a.sugs[:min(6, len(a.sugs))]
	case a.orbit.hotOpen && len(a.hot) > 0:
		isHot = true
		for _, h := range a.hot[:min(6, len(a.hot))] {
			words = append(words, h.Word)
		}
	}
	// The hub's rows (every source, the recent searches) are for a box being
	// typed in, as in every mode's dropdown; with neither them nor words,
	// nothing shows under the tabs.
	history := a.searchHistory(a.shortVideoSource())
	showHub := focused && a.hub != nil && (q != "" || len(history.Searches(1)) > 0)
	if len(words) == 0 && !showHub {
		return
	}

	ui.Column(c.Key("orbit-popover")).Width(min(hw, 400)).Margin(12, 0, 0, 0).Padding(8, 6).Radius(14).
		Background(pal.popover).Border(1, pal.popoverBd).Label(tl("搜索建议")).
		Shadow(0, 20, 48, -8, pal.searchShadow).Children(func() {
		if showHub && q == "" {
			a.hubRecentRows(c, history, func(w string) {
				a.query = w
				a.orbit.hotOpen = false
				a.search(w)
			})
		}
		if isHot {
			ui.Row(c).Padding(2, 10, 6, 10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl("抖音热搜")).FontSize(11).FontWeight(600).TextColor(pal.faint).Grow(1)
				closeBtn := ui.ButtonBase(c.Key("hot-close")).FocusRing(false).Label(tl("收起热搜"))
				closeBtn.Children(func() {
					ui.Text(c, tl("收起")).FontSize(11).TextColor(onOff(closeBtn.Hovered(), pal.text, pal.muted))
				})
				if closeBtn.Clicked() {
					a.orbit.hotOpen = false
				}
			})
		}
		for i, word := range words {
			row := ui.Row(c.Key(fmt.Sprintf("pop:%d:%s", i, word))).Height(32).PaddingX(10).Gap(10).Radius(8).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(tl(word))
			row.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					a.query = word
					a.orbit.hotOpen = false
					a.search(word)
					return true
				}
				return false
			})
			if row.Hovered() {
				row.Background(pal.popoverHover)
			}
			row.Children(func() {
				if !isHot {
					ui.Icon(c, iconSearch).Size(12, 12).TextColor(pal.faint)
					ui.Text(c, tl(word)).FontSize(13).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					return
				}
				rank, col := fmt.Sprint(i+1), pal.faint
				if i == 0 {
					col = pal.accent
				} else if i < 3 {
					col = ui.Hex("#ff9f43")
				}
				ui.Text(c, tl(rank)).FontSize(12).FontWeight(700).TextColor(col).Width(16)
				ui.Text(c, tl(word)).FontSize(13).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if v := a.hot[i].Value; v > 0 {
					ui.Text(c, tl(count(v))).FontSize(11).TextColor(pal.faint)
				}
			})
		}
		if showHub {
			a.hubEverywhereRow(c, q)
		}
	})
}

// orbitCardMotion brings a ring's covers in one after another, clockwise, as
// the ring before fades: a card is a video's, so 换一批 replaces them.
func orbitCardMotion(i int) ui.ElementTransition {
	return ui.ElementTransition{
		Position:     true,
		Animation:    &ui.Animation{Spring: ui.Smooth.Spring, Delay: time.Duration(i) * 20 * time.Millisecond},
		Enter:        &ui.Motion{Opacity: 0, Scale: 0.94, Y: 10},
		Exit:         &ui.Motion{Opacity: 0, Scale: 0.97},
		ExitDuration: 160 * time.Millisecond,
	}
}

// coverFade fades a cover in once loaded, rather than popping over its card.
var coverFade = ui.ElementTransition{Duration: 120 * time.Millisecond, Enter: &ui.Motion{Opacity: 0}}

func (a *app) orbitCards(c *ui.Context, w, h float32) {
	src := a.orbitSourcePage(a.orbit.source)
	if src == nil || len(src.list) == 0 {
		return
	}
	rects := orbitLayout(w, h)
	if len(rects) == 0 {
		return
	}
	q := strings.ToLower(strings.TrimSpace(a.query))
	n := len(src.list)
	start := a.orbit.offset % n

	for i, r := range rects {
		if i >= n {
			break
		}
		slotIdx := (start + i) % n
		v := src.list[slotIdx].v
		matched := q == "" ||
			strings.Contains(strings.ToLower(v.Desc), q) ||
			strings.Contains(strings.ToLower(v.Author), q)

		b := ui.ButtonBase(c.Key(fmt.Sprintf("orbit-card:%d:%s", slotIdx, v.ID))).Absolute().Left(r.x).Top(r.y).Size(r.w, r.h).
			Radius(18).Clip().Background(pal.well).FocusRing(false).Label(tl(v.Desc)).Transition(orbitCardMotion(i))
		hovered := b.Hovered()
		if hovered {
			a.img.get(v.Poster) // what the stage shows until the video does, there as it is clicked
		}
		bd, z, pose := pal.cardBorder, 10, ui.Pose{}
		switch {
		case q != "" && !matched:
			pose = ui.Pose{Scale: 0.97, Fade: 0.8}
		case hovered:
			bd, z, pose = pal.cardHoverBd, 24, ui.Pose{Scale: 1.03, Y: -3}
		case q != "":
			bd, z = pal.accent.Alpha(0.55), 18
		}
		b.Border(1, bd).ZIndex(z).Shadow(0, 18, 40, -12, pal.cardShadow).AnimatePose(pose, ui.Smooth)

		small := r.w < 200 // a little card, its text smaller
		b.Children(func() {
			if bmp := a.img.getSized(v.Cover, coverEdge); bmp != nil {
				ui.Image(c.Key("cover"), bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
			}
			if v.Live != nil {
				liveBadge(c)
			} else if v.Duration > 0 || v.IsAlbum() {
				ui.Row(c).Absolute().Top(10).Left(10).Height(20).PaddingX(7).Radius(6).
					AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.52)).Children(func() {
					ui.Text(c, tl(lengthLabel(v))).FontSize(11).FontWeight(600).TextColor(ui.RGBA(255, 255, 255, 0.92))
				})
			}
			ui.Box(c.Key("play")).Absolute().Top(10).Right(10).Size(28, 28).Radius(14).
				Background(pal.accent).Center().
				AnimatePose(ui.Pose{Scale: onOff(hovered, float32(1), 0.6), Fade: onOff(hovered, float32(0), 1)}, ui.Snappy).
				Children(func() { ui.Icon(c, iconPlay).Size(11, 11).TextColor(white) })
			ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).
				Padding(onOff(small, float32(28), 40), onOff(small, float32(10), 14), onOff(small, float32(9), 12), onOff(small, float32(10), 14)).Gap(3).
				Gradient(ui.RGBA(8, 10, 16, 0), ui.RGBA(8, 10, 16, 0.86), 180).
				Children(func() {
					title := strings.TrimSpace(v.Desc)
					if title == "" {
						title = "@" + v.Author
					}
					ui.Text(c, tl(title)).FontSize(onOff(small, float32(12), 13.5)).FontWeight(600).TextColor(ui.RGBA(255, 255, 255, 0.96)).MaxLines(2)
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tl("@"+v.Author)).FontSize(onOff(small, float32(10.5), 11.5)).TextColor(ui.RGBA(255, 255, 255, 0.74)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
						if when := ago(v.Created, time.Now()); when != "" {
							ui.Text(c, tl(when)).FontSize(onOff(small, float32(10.5), 11.5)).TextColor(ui.RGBA(255, 255, 255, 0.56)).SingleLine()
						}
					})
				})
		})
		if b.Clicked() {
			a.playFromOrbit(src, slotIdx)
		}
	}
	// The next ring's covers load now, so 换一批 shows them at once.
	if n > orbitRing {
		for i := range orbitRing {
			a.img.getSized(src.list[(start+orbitRing+i)%n].v.Cover, coverEdge)
		}
	}
}
