package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"douyin/internal/dy"

	"github.com/egoist/mygo/ui"
)

func fullDouyinDockApp(t *testing.T, signedIn bool) *app {
	t.Helper()
	home := &page{title: "引力场", grid: true}
	picks := stub("精选", 2)
	picks.grid = true
	feed := stub("推荐", 2)
	follow := stub("关注", 2)
	friends := stub("朋友", 2)
	live := stub("直播", 1)
	drama := stub("短剧", 1)
	local := stub("本地", 1)

	a := &app{
		c:       &dy.Client{},
		home:    home,
		picks:   picks,
		feed:    feed,
		follow:  follow,
		friends: friends,
		live:    live,
		drama:   drama,
		lv:      localVideos{page: local},
		pages:   []*page{feed},
	}
	if signedIn {
		a.signedIn = true
		a.me = dy.User{ID: "u_me", Name: "测试用户"}
		a.mine = map[string]*page{
			"作品":   stub("作品", 1),
			"喜欢":   stub("喜欢", 2),
			"收藏":   stub("收藏", 2),
			"观看历史": stub("观看历史", 1),
			"稍后再看": stub("稍后再看", 1),
		}
		for _, p := range a.mine {
			p.grid = true
		}
		a.mineTab = "作品"
	}
	return a
}

func TestDouyinDockDefaultShowsLikesAndSaves(t *testing.T) {
	t.Parallel()
	t.Run("signed in", func(t *testing.T) {
		a := fullDouyinDockApp(t, true)
		tt := newTesterSized(a, 1280, 900)
		tt.Frame()

		wantOrder := []string{"历史", "本地收藏", "下载列表", "引力场", "精选", "推荐", "关注", "朋友", "直播", "短剧", "我的喜欢", "我的收藏", "本地"}
		var prevY float32 = -1
		for _, label := range wantOrder {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("missing dock entry %q in %q", label, tt.Texts())
			}
			if r.Y <= prevY {
				t.Fatalf("dock entry %q at Y=%.1f not below previous Y=%.1f", label, r.Y, prevY)
			}
			prevY = r.Y
		}

		if err := tt.Click("我的喜欢"); err != nil {
			t.Fatalf("click 我的喜欢: %v", err)
		}
		tt.Frame()
		if a.cur() != a.mine["喜欢"] || a.mineTab != "喜欢" {
			t.Fatalf("after clicking 我的喜欢: cur=%q mineTab=%q", a.cur().title, a.mineTab)
		}

		// Pressing 我的喜欢 while watching a liked video returns to its covers grid first.
		a.play(a.mine["喜欢"], 0)
		tt.Frame()
		if !a.cur().playing {
			t.Fatal("expected liked video playing")
		}
		if err := tt.Click("我的喜欢"); err != nil {
			t.Fatalf("click 我的喜欢 while playing: %v", err)
		}
		tt.Frame()
		if a.cur() != a.mine["喜欢"] || a.cur().playing {
			t.Fatalf("expected return to 我的喜欢 covers grid, cur=%q playing=%v", a.cur().title, a.cur().playing)
		}

		if err := tt.Click("我的收藏"); err != nil {
			t.Fatalf("click 我的收藏: %v", err)
		}
		tt.Frame()
		if a.cur() != a.mine["收藏"] || a.mineTab != "收藏" {
			t.Fatalf("after clicking 我的收藏: cur=%q mineTab=%q", a.cur().title, a.mineTab)
		}
	})

	t.Run("signed out", func(t *testing.T) {
		a := fullDouyinDockApp(t, false)
		loginCalls := 0
		a.openLoginFn = func() {
			loginCalls++
			a.loginOpen = true
		}
		tt := newTesterSized(a, 1280, 900)
		tt.Frame()

		for _, tc := range []struct {
			label string
			toast string
		}{
			{"我的喜欢", "登录后可查看我的喜欢"},
			{"我的收藏", "登录后可查看我的收藏"},
		} {
			a.loginOpen = false
			tt.Frame()
			if err := tt.Click(tc.label); err != nil {
				t.Fatalf("click %s while signed out: %v", tc.label, err)
			}
			tt.Frame()
			if !a.loginOpen {
				t.Fatalf("click %s while signed out did not open login", tc.label)
			}
			if !tt.HasText(tc.toast) {
				t.Fatalf("click %s missing toast %q in %q", tc.label, tc.toast, tt.Texts())
			}
		}
		if loginCalls != 2 {
			t.Fatalf("loginCalls = %d, want 2", loginCalls)
		}
	})
}

func TestDouyinDockCustomizationAndPersistence(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := fullDouyinDockApp(t, true)
	// At 本地, the page left shown below, hiding the others moves no page (#753).
	a.pages = []*page{a.lv.page}
	a.loadSettings(file)
	if s := a.current(); s.DockOrder != nil || s.HiddenDock != nil {
		t.Fatalf("first launch saved DockOrder=%v HiddenDock=%v", s.DockOrder, s.HiddenDock)
	}

	// Normalization: ignore unknown IDs, deduplicate, append missing canonical IDs,
	// and never allow every root page to be hidden.
	parsed := parseDyDockLayout(
		[]string{"likes", "bogus", "likes", "saves"},
		[]string{"bogus", dyDockHome, dyDockPicks, dyDockFeed, dyDockApp, dyDockFollow, dyDockFriends, dyDockLive, dyDockDrama, dyDockLikes, dyDockSaves, dyDockLocal},
	)
	wantOrder := []string{dyDockLikes, dyDockSaves, dyDockHist, dyDockLocalFav, dyDockDownloads, dyDockHome, dyDockPicks, dyDockFeed, dyDockApp, dyDockFollow, dyDockFriends, dyDockLive, dyDockDrama, dyDockLocal}
	if got := parsed.ordered(); !slices.Equal(got, wantOrder) {
		t.Fatalf("normalized order = %v, want %v", got, wantOrder)
	}
	if parsed.isHidden(dyDockLikes, nil) {
		t.Fatal("first ordered root page should remain visible when all pages were hidden")
	}

	// Open settings UI in Douyin mode and customize sidebar.
	tt := newTesterSized(a, 1100, 820)
	a.openModeSettings(modeDouyin)
	tt.Frame()

	if !tt.HasText("抖音侧栏") {
		t.Fatalf("missing 抖音侧栏 settings group: %q", tt.Texts())
	}
	if tt.HasText("恢复默认") {
		t.Fatal("恢复默认 should not be visible while layout matches default")
	}

	// Move 我的喜欢 up, and hide 历史, 本地收藏 and 下载列表.
	clickScrolled(t, tt, "我的喜欢 上移")
	tt.Frame()
	if ord := a.dyDock.ordered(); ord[10] != dyDockLikes || ord[11] != dyDockDrama {
		t.Fatalf("expected 我的喜欢 moved above 短剧, got %v", ord)
	}
	if !tt.HasText("恢复默认") {
		t.Fatal("恢复默认 should appear after customizing dock order")
	}

	for _, label := range []string{"显示 历史", "显示 本地收藏", "显示 下载列表"} {
		clickScrolled(t, tt, label)
		tt.Frame()
	}

	// Try hiding every available root page: the last one must stay visible.
	for _, label := range []string{
		"显示 引力场", "显示 精选", "显示 推荐", "显示 App 推荐", "显示 关注", "显示 朋友",
		"显示 直播", "显示 短剧", "显示 我的喜欢", "显示 我的收藏", "显示 本地",
	} {
		if err := tt.Click(label); err == nil {
			tt.Frame()
		} else if strings.Contains(err.Error(), "outside the window") || strings.Contains(err.Error(), "no visible area") {
			clickScrolled(t, tt, label)
			tt.Frame()
		}
		// Disabled switch on the last visible page ignores clicks; that's expected.
	}
	avail := a.dyDockAvailablePages()
	if got := a.dyDock.visiblePageCount(avail); got != 1 {
		t.Fatalf("visible root page count = %d, want 1", got)
	}

	// Persist and reload from JSON file.
	flushTestSettings(t, a)
	reloaded := fullDouyinDockApp(t, true)
	reloaded.loadSettings(file)
	if !reloaded.dyDock.equal(a.dyDock) {
		t.Fatalf("reloaded dyDock mismatch: got (%v, %v), want (%v, %v)",
			reloaded.dyDock.order, reloaded.dyDock.hidden, a.dyDock.order, a.dyDock.hidden)
	}

	// Reloaded dock should render only the single remaining visible page (no leading/trailing/double dividers).
	tt2 := newTesterSized(reloaded, 1100, 820)
	tt2.Frame()
	items, divs := reloaded.dyDockRenderItems()
	if len(items) != 1 || divs != 0 {
		t.Fatalf("single remaining dock item should have 0 dividers, got items=%d divs=%d", len(items), divs)
	}

	// Restore defaults via Settings button.
	a.openModeSettings(modeDouyin)
	tt.Frame()
	clickScrolled(t, tt, "恢复默认")
	tt.Frame()
	if ord, hid := a.dyDock.names(); ord != nil || hid != nil {
		t.Fatalf("after reset: order=%v hidden=%v, want nil/nil", ord, hid)
	}
	if tt.HasText("恢复默认") {
		t.Fatal("恢复默认 should disappear once layout is back to default")
	}
}

func TestDouyinDockShortWindowScrollProtection(t *testing.T) {
	t.Parallel()
	a := fullDouyinDockApp(t, true)
	a.dockLabels = true
	tt := newTesterSized(a, 1100, 640)
	tt.Frame()

	histRect, ok := tt.Find("历史")
	if !ok {
		t.Fatalf("missing 历史 in short-window dock: %q", tt.Texts())
	}
	if histRect.Y < topBarHeight {
		t.Fatalf("dock top item overlapped topBar: hist.Y=%.1f < topBarHeight=%d", histRect.Y, topBarHeight)
	}

	// Before scrolling, the bottom-most item (本地) is clipped inside the capped scroll container
	// rather than overflowing past the bottom of the 640px window.
	if err := tt.Click("本地"); err == nil {
		t.Fatalf("expected 本地 to require scrolling in 640px window with dockLabels=true")
	}

	// Scroll the dock down and verify 本地 becomes reachable and stays within [topBarHeight, 640-dockBottomClear].
	for range 8 {
		tt.Scroll(histRect.X+histRect.W/2, histRect.Y+histRect.H/2, 0, 120)
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	localRect, ok := tt.Find("本地")
	if !ok {
		t.Fatal("missing 本地 after scrolling dock")
	}
	if localRect.Y+localRect.H > 640-dockBottomClear {
		t.Fatalf("scrolled 本地 exceeded bottom clearance: bottom=%.1f > %.1f", localRect.Y+localRect.H, 640-dockBottomClear)
	}
	if err := tt.Click("本地"); err != nil {
		t.Fatalf("click scrolled 本地: %v", err)
	}
	tt.Frame()
	if a.cur() != a.lv.page {
		t.Fatalf("cur after clicking 本地 = %q, want 本地", a.cur().title)
	}
}

func TestDouyinDockTikTokUnchanged(t *testing.T) {
	t.Parallel()
	a := fullDouyinDockApp(t, true)
	a.mode = modeTikTok
	a.ttFeed = stub("For You", 1)
	a.ttFollow = stub("关注", 1)
	a.ttLive = stub("直播", 1)
	a.pages = []*page{a.ttFeed}
	a.dyDock.hide(dyDockHist, true, a.dyDockAvailablePages())

	tt := newTesterSized(a, 1100, 760)
	tt.Frame()
	for _, want := range []string{"历史", "下载列表", "For You", "关注", "直播"} {
		if !tt.HasText(want) {
			t.Fatalf("TikTok dock missing %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("我的喜欢") || tt.HasText("我的收藏") {
		t.Fatalf("TikTok dock should not render Douyin-only items: %q", tt.Texts())
	}
}

func TestDouyinDockEnglishLabels(t *testing.T) {
	prevLang := uiLang()
	setUILang(langEnglish)
	defer setUILang(prevLang)

	dyApp := fullDouyinDockApp(t, true)
	ttDY := newTesterSized(dyApp, 1280, 900)
	ttDY.Frame()
	r, ok := ttDY.Find("My likes")
	if !ok {
		t.Fatalf("English dock missing My likes: %q", ttDY.Texts())
	}
	if _, ok := ttDY.Find("My favorites"); !ok {
		t.Fatalf("English dock missing My favorites: %q", ttDY.Texts())
	}
	ttDY.Move(r.X+r.W/2, r.Y+r.H/2)
	ttDY.Advance(400 * time.Millisecond)
	ttDY.Frame()
	if !ttDY.HasText("My likes") || !ttDY.HasText("My favorites") {
		t.Fatalf("expanded English dock missing translated labels: %q", ttDY.Texts())
	}
}

// #1541: 侧栏显示文字 shows four-character names (本地收藏, 下载列表, 我的喜欢)
// in full under their icons, not cut to an ellipsis, the dock no wider.
func TestDouyinDockLabelsFit(t *testing.T) {
	a := fullDouyinDockApp(t, true)
	a.dockLabels = true
	var cut bool
	tt := ui.NewTester(func(c *ui.Context) {
		unlock := lockTestView(a)
		defer unlock()
		dock := ui.Box(c.Key("dock-labels"))
		dock.Children(func() { a.dock(c, 900) })
		cut = dock.Truncated()
	}, 1100, 900)
	tt.Frame()
	tt.Frame()
	for _, name := range []string{"本地收藏", "下载列表", "我的喜欢", "我的收藏"} {
		if !tt.HasText(name) {
			t.Fatalf("dock missing %s: %q", name, tt.Texts())
		}
	}
	if cut {
		t.Fatalf("侧栏显示文字 cut a name short: %q", tt.Texts())
	}
}
