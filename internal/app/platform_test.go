package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/tiktok"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// MyTikTok is the brand menu's third mode: its state is swapped in on entry
// and Douyin's put back on leaving, MyHongguo included.
func TestMyTikTokModeIsolatesState(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // tiktok.New reads TikTok/cookies.json under it

	home := &page{title: "引力场", grid: true}
	a := withRoots(&app{
		home:     home,
		pages:    []*page{home},
		me:       dy.User{Name: "DouyinUser"},
		hgDirect: true,
		newHGService: func(hg.Config) (hg.Service, error) {
			return &fakeHGService{}, nil
		},
	})
	a.signedIn = true
	tt := newTester(a)
	tt.Frame()

	if err := tt.Click("切换模式"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("切换到 MyTikTok"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.mode != modeTikTok || !a.isTikTok() || a.windowTitle() != "MyTikTok" {
		t.Fatalf("brand menu did not enter MyTikTok: mode=%v title=%q", a.mode, a.windowTitle())
	}
	if a.cur() != a.ttFeed {
		t.Fatalf("expected current page to be ttFeed, got %v", a.cur())
	}
	if a.signedIn || a.me.Name != "" {
		t.Fatalf("TikTok session should be isolated from Douyin, got signedIn=%v me=%+v", a.signedIn, a.me)
	}
	if opts := a.videoOptions(dy.Video{ID: "1"}); !strings.Contains(opts.Headers["Referer"], "tiktok.com") || opts.Client != a.tt.MediaClient() {
		t.Fatalf("TikTok's streams should go with its headers through its proxy, got %+v", opts)
	}

	// MyHongguo from MyTikTok puts Douyin's state back live, where Douyin's
	// answers arriving meanwhile are written.
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if a.mode != modeHongguo || a.isTikTok() || !a.signedIn || a.me.Name != "DouyinUser" {
		t.Fatalf("Douyin state not live in MyHongguo: mode=%v signedIn=%v me=%+v", a.mode, a.signedIn, a.me)
	}
	// Cmd+1 returns to the Short Video group's remembered mode (MyTikTok),
	// pressing Cmd+1 again flips to MyDouyin, and once more returns to MyTikTok.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.mode != modeTikTok || a.cur() != a.ttFeed || a.signedIn {
		t.Fatalf("Cmd+1 did not return to remembered TikTok: mode=%v cur=%v signedIn=%v", a.mode, a.cur(), a.signedIn)
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.mode != modeDouyin || a.cur() != home || !a.signedIn || a.me.Name != "DouyinUser" {
		t.Fatalf("Douyin snapshot not restored: mode=%v cur=%v signedIn=%v me=%+v", a.mode, a.cur(), a.signedIn, a.me)
	}
	if opts := a.videoOptions(dy.Video{ID: "1"}); opts.Client != nil || a.liveOptions().Client != nil {
		t.Fatal("Douyin's streams must not take TikTok's proxy")
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if a.mode != modeTikTok || a.cur() != a.ttFeed || a.signedIn {
		t.Fatalf("second Cmd+1 did not flip TikTok's state back: mode=%v cur=%v signedIn=%v", a.mode, a.cur(), a.signedIn)
	}
}

func TestSettingsPersistPlatformProxyAndRegion(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{settingsFile: file, mode: modeTikTok}
	if err := a.applyProxySetting("socks5://127.0.0.1:1080"); err != nil {
		t.Fatalf("applyProxySetting: %v", err)
	}
	a.applyTikTokRegion("JP")
	flushTestSettings(t, a)

	b := &app{}
	b.loadSettings(file)
	if b.mode != modeTikTok {
		t.Fatalf("reloaded mode = %v, want MyTikTok", b.mode)
	}
	if b.proxyURL != "socks5://127.0.0.1:1080" {
		t.Fatalf("reloaded proxyURL = %q", b.proxyURL)
	}
	if b.ttRegion != "JP" {
		t.Fatalf("reloaded ttRegion = %q, want JP", b.ttRegion)
	}
}

func TestTikTokPhase2CapabilitiesAndUI(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // tiktok.New reads TikTok/cookies.json under it

	v := dy.Video{ID: "741234567890", Desc: "hello tiktok", Author: "Alice", AuthorID: "MS4w_alice"}
	p := &page{title: "For You", list: []*slot{{v: v}}, done: true}
	a := withRoots(&app{
		pages:   []*page{p},
		mine:    map[string]*page{"作品": stub("作品", 1), "观看历史": stub("观看历史", 1)},
		mineTab: "作品",
	})
	if got := a.videoURL(v); got != "https://www.douyin.com/video/741234567890" {
		t.Fatalf("Douyin videoURL = %q", got)
	}

	a.switchMode(modeTikTok)
	a.pages = []*page{p}
	if got := a.videoURL(v); got != "https://www.tiktok.com/@/video/741234567890" {
		t.Fatalf("TikTok videoURL = %q", got)
	}

	// Build TikTok "我的" tabs and verify only 作品/喜欢/收藏 are present.
	ttMine := a.buildTikTokMine(dy.User{ID: "MS4w_me", Name: "Me"})
	if len(ttMine) != 3 || ttMine["作品"] == nil || ttMine["喜欢"] == nil || ttMine["收藏"] == nil {
		t.Fatalf("unexpected TikTok mine tabs: %+v", ttMine)
	}
	if ttMine["观看历史"] != nil || ttMine["稍后再看"] != nil {
		t.Fatalf("TikTok mine should not contain Douyin-only tabs: %+v", ttMine)
	}

	// Verify TikTok playback UI trims Douyin-only controls.
	tt := newTester(a)
	tt.Frame()
	if tt.HasText("听抖音") || tt.HasText("输入弹幕") {
		t.Fatalf("TikTok stage should hide Douyin-only labels, got: %q", tt.Texts())
	}
	if !tt.HasText("听音频") || !tt.HasText("登录") {
		t.Fatalf("TikTok stage should show 听音频 and 登录, got: %q", tt.Texts())
	}

	// Verify TikTok comment panel hides 相关推荐 and uses Unicode emoji picker.
	a.signedIn = true
	a.sheet = &sheet{v: v, total: 1, items: []dy.Comment{{ID: "c1", Author: "Bob", Text: "nice 🔥"}}}
	a.sheet.draft.emojiOpen = true
	tt.Frame()
	if tt.HasText("相关推荐") {
		t.Fatalf("TikTok comment panel should hide 相关推荐, got: %q", tt.Texts())
	}
	if !tt.HasText("😂") {
		t.Fatalf("TikTok emoji popover should render Unicode emojis, got: %q", tt.Texts())
	}

	// Switching back to Douyin restores Douyin's mine snapshot.
	a.switchMode(modeDouyin)
	if a.mine == nil || a.mine["观看历史"] == nil || a.mineTab != "作品" {
		t.Fatalf("Douyin mine snapshot not restored: mine=%+v tab=%q", a.mine, a.mineTab)
	}
}

// A foreign TikTok comment has 翻译 under it, which shows the translation in
// its place, and 原文 brings the text back; a Chinese one has none (#51).
func TestTikTokCommentTranslation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	v := dy.Video{ID: "741", Desc: "你好", Author: "Alice"}
	p := &page{title: "For You", list: []*slot{{v: v}}, done: true}
	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 8)})
	a.switchMode(modeTikTok)
	a.pages = []*page{p}
	asked := 0
	a.translateText = func(text, target string) (string, error) {
		asked++
		return "太好看了", nil
	}
	a.sheet = &sheet{v: v, total: 2, done: true, items: []dy.Comment{
		{ID: "c1", Author: "Bob", Text: "so beautiful"},
		{ID: "c2", Author: "小明", Text: "中文评论不用翻译"},
	}}
	tt := newTester(a)
	tt.Frame()
	if n := len(slices.DeleteFunc(tt.Texts(), func(s string) bool { return s != "翻译" })); n != 2 { // one button: its label and its text
		t.Fatalf("want one 翻译, under the English comment only, got: %q", tt.Texts())
	}
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(time.Second)
	for a.sheet.trans["c1"].busy {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			t.Fatal("comment translation did not settle")
		}
	}
	tt.Frame()
	if !tt.HasText("太好看了") || tt.HasText("so beautiful") || !tt.HasText("原文") {
		t.Fatalf("after 翻译: %q", tt.Texts())
	}
	if err := tt.Click("原文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("so beautiful") || tt.HasText("太好看了") {
		t.Fatalf("after 原文: %q", tt.Texts())
	}
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("太好看了") || asked != 1 {
		t.Fatalf("second 翻译 should reuse the translation, asked %d times: %q", asked, tt.Texts())
	}
}

func TestAllowTikTokPopupOAuthHosts(t *testing.T) {
	t.Parallel()
	for _, u := range []string{
		"",
		"about:blank",
		"https://accounts.google.com/gsi/select?client_id=123",
		"https://appleid.apple.com/auth/authorize",
		"https://www.tiktok.com/login",
	} {
		if !allowTikTokPopup(u) {
			t.Fatalf("expected allowTikTokPopup(%q) = true", u)
		}
	}
	for _, u := range []string{
		"http://accounts.google.com/insecure",
		"https://evil-google.com/phish",
		"javascript:alert(1)",
	} {
		if allowTikTokPopup(u) {
			t.Fatalf("expected allowTikTokPopup(%q) = false", u)
		}
	}
}

func TestTikTokPhase3SubtitlesAndLive(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // tiktok.New reads TikTok/cookies.json under it

	v := dy.Video{
		ID:       "741999111222",
		Desc:     "Rules absolute, between you and me. #dubbing",
		Author:   "Carol",
		AuthorID: "MS4w_carol",
		Subtitles: []dy.SubtitleTrack{
			{Lang: "en", Label: "English", URL: "https://v16.tiktokcdn.com/en.vtt", Format: "webvtt"},
		},
	}
	s := &slot{
		v:      v,
		resume: 2 * time.Second,
		subRawCues: []tiktok.SubtitleCue{
			{Start: 1 * time.Second, End: 4 * time.Second, Text: "Hello world"},
		},
		subTransCues: []tiktok.SubtitleCue{
			{Start: 1 * time.Second, End: 4 * time.Second, Text: "你好世界"},
		},
		subLoadedURL: "https://v16.tiktokcdn.com/en.vtt",
		subTrack:     0,
		subPicked:    true,
	}
	p := &page{title: "For You", list: []*slot{s}, done: true}
	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 8)})
	a.switchMode(modeTikTok)
	a.pages = []*page{p}
	a.translateText = func(text, target string) (string, error) {
		return "你我之间的绝对规则。", nil
	}

	if a.ttLive == nil {
		t.Fatal("expected ttLive page to be initialized")
	}

	liveVideo := dy.Video{ID: "live:741", Live: &dy.Live{RoomID: "741", WebRID: "piano_host"}}
	if got := a.videoURL(liveVideo); got != "https://www.tiktok.com/@piano_host/live" {
		t.Fatalf("TikTok live URL = %q", got)
	}

	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("你好世界") {
		t.Fatalf("expected translated Chinese subtitle to render on stage, got: %q", tt.Texts())
	}
	if !tt.HasText("查看翻译") {
		t.Fatalf("expected 查看翻译 button for non-Chinese caption, got: %q", tt.Texts())
	}

	// Clicking 查看翻译 switches caption to translated Chinese and button to 查看原文.
	if err := tt.Click("查看翻译"); err != nil {
		t.Fatalf("click 查看翻译: %v", err)
	}
	deadline := time.After(time.Second)
	for s.descTranslating {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			t.Fatal("caption translation did not settle")
		}
	}
	tt.Frame()
	if !tt.HasText("你我之间的绝对规则。") || !tt.HasText("查看原文") {
		t.Fatalf("expected translated caption and 查看原文, got: %q", tt.Texts())
	}

	// Turning auto-translate off falls back to original English subtitle.
	a.subTranslateOff = true
	tt.Frame()
	if !tt.HasText("Hello world") {
		t.Fatalf("expected original subtitle when subTranslateOff=true, got: %q", tt.Texts())
	}

	// Turning subtitles off hides the caption overlay.
	a.subtitlesOff = true
	tt.Frame()
	if tt.HasText("Hello world") || tt.HasText("你好世界") {
		t.Fatalf("expected subtitle overlay to hide when subtitlesOff=true")
	}
}

func TestTikTokAutoLoginRestoresSession(t *testing.T) {

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/passport/web/account/info/" {
			_, _ = w.Write([]byte(`{"message":"success","data":{"user_id_str":"998877","sec_user_id":"MS4w_me","username":"ikun","screen_name":"测试账号"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	// Use an isolated config dir so SaveCookies/ReloadCookies never touch user
	// cookies: HOME is macOS's, APPDATA Windows', XDG_CONFIG_HOME Linux's.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	ttClient, err := tiktok.New()
	if err != nil {
		t.Fatalf("tiktok.New: %v", err)
	}
	if err := ttClient.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "sess_test_1", Domain: ".tiktok.com", Path: "/"}}); err != nil {
		t.Fatalf("SaveCookies: %v", err)
	}
	ttClient.SetBaseURLForTest(srv.URL)

	p := &page{title: "For You", done: true}
	a := withRoots(&app{pages: []*page{p}, posted: make(chan func(), 8)})
	a.tt = ttClient
	a.mode = modeTikTok

	a.startTikTokLogin()
	if !a.signedIn {
		t.Fatal("expected startTikTokLogin to mark signedIn immediately when session cookie exists")
	}
	deadline := time.After(2 * time.Second)
	for a.me.ID == "" {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			t.Fatal("loadTikTokAccount did not populate a.me")
		}
	}
	if a.me.Name != "测试账号" || a.me.ID != "MS4w_me" || a.mine["作品"] == nil {
		t.Fatalf("unexpected TikTok auto-login account: me=%+v mine=%v", a.me, a.mine)
	}
}

// #19: MyTikTok's 关注 shows the accounts followed along its top, as Douyin's
// does, and one opens that account's page; a failed load says why.
func TestTikTokFollowPageShowsAccountsFollowed(t *testing.T) {
	t.Parallel()
	f := &page{title: "关注", grid: true, done: true}
	var opened string
	a := withRoots(&app{pages: []*page{f}, posted: make(chan func(), 8), signedIn: true})
	a.mode, a.ttFollow = modeTikTok, f
	a.follows = []dy.User{{ID: "dy-sec", Name: "抖音的关注"}}
	a.ttFollows = []dy.User{{ID: "MS4w_bob", Name: "Bob", Handle: "bob"}, {ID: "MS4w_carol", Name: "Carol", Handle: "carol"}}
	a.openAuthorFn = func(_ *page, name, id string) { opened = name + "|" + id }
	tt := newTester(a)
	if dir := os.Getenv("DY_TT_FOLLOW_SHOT"); dir != "" {
		shoot(t, tt, filepath.Join(dir, "tt-follows.png"))
	}
	if !tt.HasText("Bob") || !tt.HasText("Carol") || tt.HasText("抖音的关注") {
		t.Fatal("关注 should show the TikTok accounts followed, not Douyin's")
	}
	if err := tt.Click("Carol"); err != nil {
		t.Fatal(err)
	}
	if opened != "Carol|MS4w_carol" {
		t.Fatalf("opened %q", opened)
	}

	a.ttFollows, a.ttFollowMsg = nil, "关注列表没载入：tiktok: need login"
	tt.Frame()
	if !tt.HasText("关注列表没载入：tiktok: need login") {
		t.Fatal("a failed load should say why")
	}
}

// #25: a follow made on the phone shows in MyTikTok without a restart. The
// account card fetches the counts anew as it opens and 关注 the accounts
// followed as it is entered, each at most once in accountCooldown and with
// 我的's tabs kept; a follow made here fetches 关注's list at once.
func TestTikTokAccountRefreshes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var following, details, lists atomic.Int32
	following.Store(4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/passport/web/account/info/":
			_, _ = w.Write([]byte(`{"message":"success","data":{"user_id_str":"1","sec_user_id":"MS4w_me","username":"ikun","screen_name":"Me"}}`))
		case "/api/user/detail/":
			details.Add(1)
			fmt.Fprintf(w, `{"statusCode":0,"userInfo":{"user":{"id":"1","uniqueId":"ikun","nickname":"Me","secUid":"MS4w_me"},"stats":{"followingCount":%d}}}`, following.Load())
		case "/api/user/list/":
			lists.Add(1)
			users := `{"user":{"id":"6","uniqueId":"bob","nickname":"Bob","secUid":"MS4w_bob"}}`
			if following.Load() == 5 {
				users += `,{"user":{"id":"7","uniqueId":"carol","nickname":"Carol","secUid":"MS4w_carol"}}`
			}
			fmt.Fprintf(w, `{"statusCode":0,"hasMore":false,"userList":[%s]}`, users)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c, err := tiktok.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "s", Domain: ".tiktok.com"}}); err != nil {
		t.Fatal(err)
	}
	c.SetBaseURLForTest(srv.URL)

	feed, follow := &page{title: "For You", done: true}, &page{title: "关注", grid: true, done: true}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.tt, a.mode, a.ttFeed, a.ttFollow = c, modeTikTok, feed, follow
	a.startTikTokLogin()
	drain(t, a, func() bool { return a.me.Following == 4 && len(a.ttFollows) == 1 })
	works := a.mine["作品"]

	// Followed on the phone: the card, opened, shows it.
	following.Store(5)
	tt := newTester(a)
	pic, ok := tt.Find("我的") // the picture's button: the name beside it needs room Linux's window buttons take
	if !ok {
		t.Fatal("no account picture in the top bar")
	}
	hover := func() { tt.Move(pic.X+pic.W/2, pic.Y+pic.H/2); tt.Frame() }
	leave := func() { tt.Move(10, 700); tt.Advance(time.Second); tt.Frame() }
	hover()
	drain(t, a, func() bool { return a.me.Following == 5 })
	if a.mine["作品"] != works {
		t.Fatal("a refresh rebuilt 我的's tabs")
	}
	leave()
	hover()
	leave()
	if n := details.Load(); n != 2 {
		t.Fatalf("profile fetched %d times, want 2: once at login, once as the card opened", n)
	}

	// 关注 entered: the list anew, the counts not again within the cooldown.
	if err := tt.Click("关注"); err != nil {
		t.Fatal(err)
	}
	drain(t, a, func() bool { return len(a.ttFollows) == 2 })
	if details.Load() != 2 {
		t.Fatal("关注 fetched the counts again within the cooldown")
	}

	// Followed here: the list again at once, cooldown or not.
	a.setFollowed = func(string, string, bool) (int, error) { return 1, nil }
	a.signedIn = true
	a.toggleFollow("MS4w_dave", "8", "Dave", 0)
	drain(t, a, func() bool { return lists.Load() == 3 })

	// Past the cooldown the card asks again.
	a.ttSync.me.at = time.Now().Add(-accountCooldown)
	hover()
	drain(t, a, func() bool { return details.Load() == 3 })

	// Signed in again as the same account: 我的's tabs stay as they were.
	n := lists.Load()
	a.loadTikTokAccount()
	drain(t, a, func() bool { return lists.Load() > n && len(a.posted) == 0 })
	if a.mine["作品"] != works {
		t.Fatal("signing in again rebuilt 我的's tabs")
	}
}

// A TikTok author's videos TikTok answers empty, as it does a device it has
// flagged, say so rather than TikTok's raw reply, on the author's page and
// in TA的作品 beside a video (#60, #51's screenshot).
func TestTikTokAuthorVideosHeldBack(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // tiktok.New reads TikTok/cookies.json under it
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/post/item_list/") {
			w.WriteHeader(http.StatusNotFound)
		} // an empty reply: held back
	}))
	defer srv.Close()
	c, err := tiktok.New()
	if err != nil {
		t.Fatal(err)
	}
	c.SetBaseURLForTest(srv.URL)
	feed := &page{title: "For You", done: true}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.tt, a.mode, a.ttFeed = c, modeTikTok, feed
	a.openAuthor(feed, "Bob", "MS4w_bob")
	p := a.cur()
	drain(t, a, func() bool { return p.msg != "" })
	if p.msg != ttPostsHeldBack {
		t.Fatalf("author's page: %q", p.msg)
	}
	sh := &sheet{v: dy.Video{ID: "v", AuthorID: "MS4w_bob"}}
	a.showSheetTab(sh, sheetTabAuthor)
	drain(t, a, func() bool { return sh.author.msg != "" })
	if sh.author.msg != ttPostsHeldBack {
		t.Fatalf("TA的作品: %q", sh.author.msg)
	}
}

// In MyTikTok (#42): 收藏 sends the author's secUid as TikTok's web app does;
// the LIVE list, whose API TikTok took away, says so and stops asking; what
// is watched or put in 稍后再看 is not written to Douyin.
func TestTikTokWritesAndGoneAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var collect string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/item/collect/":
			collect = r.URL.RawQuery
			io.WriteString(w, `{"status_code":0}`)
		default: // as TikTok answers a path it has no API at
			io.WriteString(w, `{"status_code":0,"status_msg":"url doesn't match"}`)
		}
	}))
	defer srv.Close()
	c, err := tiktok.New()
	if err != nil {
		t.Fatal(err)
	}
	c.SetBaseURLForTest(srv.URL)
	feed := &page{title: "For You", done: true}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 16)})
	a.tt = c
	a.swapVideoState(true)
	a.mode, a.signedIn = modeTikTok, true
	var douyin []string
	a.sendWatched = func(id, _ string, _ int) error { douyin = append(douyin, "watched "+id); return nil }
	a.setLater = func(id string, _ bool) error { douyin = append(douyin, "later "+id); return nil }

	s := &slot{v: dy.Video{ID: "71", AuthorID: "MS4w_bob"}}
	a.collect(s)
	drain(t, a, func() bool { return !s.saving })
	if !strings.Contains(collect, "itemId=71") || !strings.Contains(collect, "secUid=MS4w_bob") || !s.v.Saved {
		t.Fatalf("collect sent %q, saved %v, toast %q", collect, s.v.Saved, a.toast)
	}

	// No WebView to go to the LIVE page with: the list stops on the reason,
	// and asking again keeps it up rather than a blank "no more".
	live := &page{title: "直播", next: c.LiveRooms()}
	for range 2 {
		live.done = false
		a.more(live)
		drain(t, a, func() bool { return !live.fetching })
		if !live.done || !strings.Contains(live.msg, "直播列表没拿到") {
			t.Fatalf("live page: done %v, msg %q", live.done, live.msg)
		}
	}

	a.markWatched(s.v)
	a.toggleLater(s.v)
	if len(douyin) != 0 || len(a.watched) != 0 {
		t.Fatalf("written to Douyin from MyTikTok: %v, queued %d", douyin, len(a.watched))
	}
}

type appTestCookieProtector struct {
	key        byte
	protectErr error
}

func (p appTestCookieProtector) Protect(plain []byte) ([]byte, error) {
	if p.protectErr != nil {
		return nil, p.protectErr
	}
	out := append([]byte("APPSEAL:"), make([]byte, len(plain))...)
	for i, b := range plain {
		out[len("APPSEAL:")+i] = b ^ p.key
	}
	return out, nil
}

func (p appTestCookieProtector) Unprotect(sealed []byte) ([]byte, error) {
	if !bytes.HasPrefix(sealed, []byte("APPSEAL:")) {
		return nil, errors.New("bad seal")
	}
	body := sealed[len("APPSEAL:"):]
	out := make([]byte, len(body))
	for i, b := range body {
		out[i] = b ^ p.key
	}
	return out, nil
}

func TestTikTokSaveFailureSurfacesErrorWithoutPlaintextFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	restoreProt := tiktok.SetDefaultCookieProtectorForTest(appTestCookieProtector{
		key:        0x42,
		protectErr: errors.New("dpapi blocked"),
	})
	defer restoreProt()

	// Hook WebView cookie store with an in-memory jar.
	var mu sync.Mutex
	webJar := []mygo.Cookie{{Name: "sessionid", Value: "wv_sess_fail", Domain: ".tiktok.com", Path: "/"}}
	var webSetCalls int
	oldRead, oldSet, oldDel := overseasCookies, setOverseasCookie, deleteOverseasCookie
	overseasCookies = func(*mygo.Session, string) ([]mygo.Cookie, error) {
		mu.Lock()
		defer mu.Unlock()
		return append([]mygo.Cookie(nil), webJar...), nil
	}
	setOverseasCookie = func(_ mygo.CookiesModule, ck mygo.Cookie) error {
		mu.Lock()
		defer mu.Unlock()
		webSetCalls++
		webJar = append(webJar, ck)
		return nil
	}
	deleteOverseasCookie = func(_ mygo.CookiesModule, ck mygo.Cookie) error { return nil }
	t.Cleanup(func() {
		overseasCookies, setOverseasCookie, deleteOverseasCookie = oldRead, oldSet, oldDel
	})

	// 1. startTikTokLogin harvesting WebView cookies surfaces a toast on save failure.
	c, err := tiktok.New()
	if err != nil {
		t.Fatalf("tiktok.New: %v", err)
	}
	feed := &page{title: "For You", done: true}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 8)})
	a.tt, a.mode = c, modeTikTok
	a.ttWeb.a = a
	a.startTikTokLogin()
	drain(t, a, func() bool { return a.toast != "" })
	if !strings.Contains(a.toast, "保存 Cookie 失败：") || a.signedIn || c.HasSession() {
		t.Fatalf("unexpected state after failed restore: toast=%q signedIn=%v hasSession=%v", a.toast, a.signedIn, c.HasSession())
	}

	// 2. importTikTokCookies surfaces error & toast without polluting WebView store or writing plaintext.
	a.toast = ""
	a.importTikTokCookies("Cookie: sessionid=import_fail_sess; ttwid=tw1")
	drain(t, a, func() bool { return !a.ttWeb.importing })
	if a.ttWeb.importErr == "" || !strings.Contains(a.toast, "保存 Cookie 失败：") || a.signedIn {
		t.Fatalf("unexpected state after failed import: importErr=%q toast=%q signedIn=%v", a.ttWeb.importErr, a.toast, a.signedIn)
	}
	if webSetCalls != 0 {
		t.Fatalf("expected 0 WebView cookie writes when SaveCookies fails, got %d", webSetCalls)
	}
	for _, name := range []string{"cookies.json", "cookies.json.tmp", "cookies.dpapi", "cookies.dpapi.tmp"} {
		if _, err := os.Stat(filepath.Join(root, "TikTok", name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected leftover %s after save failure: err=%v", name, err)
		}
	}
}

func TestTikTokLogoutClearsWebCookiesAndPreventsResurrection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	restoreProt := tiktok.SetDefaultCookieProtectorForTest(appTestCookieProtector{key: 0x63})
	defer restoreProt()

	var mu sync.Mutex
	webJar := []mygo.Cookie{
		{Name: "sessionid", Value: "logout_wv_sess", Domain: ".tiktok.com", Path: "/"},
		{Name: "tt_chain_token", Value: "logout_chain", Domain: "www.tiktok.com", Path: "/"},
	}
	var read chan struct{} // closed by the next read of the jar, held by mu
	oldRead, oldDel := overseasCookies, deleteOverseasCookie
	overseasCookies = func(*mygo.Session, string) ([]mygo.Cookie, error) {
		mu.Lock()
		defer mu.Unlock()
		if read != nil {
			close(read)
			read = nil
		}
		return append([]mygo.Cookie(nil), webJar...), nil
	}
	deleteOverseasCookie = func(_ mygo.CookiesModule, target mygo.Cookie) error {
		mu.Lock()
		defer mu.Unlock()
		webJar = slices.DeleteFunc(webJar, func(ck mygo.Cookie) bool {
			return ck.Name == target.Name && ck.Domain == target.Domain
		})
		return nil
	}
	t.Cleanup(func() {
		overseasCookies, deleteOverseasCookie = oldRead, oldDel
	})

	c, err := tiktok.New()
	if err != nil {
		t.Fatalf("tiktok.New: %v", err)
	}
	if err := c.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "logout_wv_sess", Domain: ".tiktok.com", Path: "/"}}); err != nil {
		t.Fatalf("SaveCookies: %v", err)
	}

	// Logout clears both persisted protected file and WebView cookies.
	if err := c.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	clearOverseasCookies(nil, "tiktok.com")
	mu.Lock()
	remaining := len(webJar)
	mu.Unlock()
	if remaining != 0 {
		t.Fatalf("WebView still holds %d TikTok cookies after logout", remaining)
	}
	if _, err := os.Stat(filepath.Join(root, "TikTok", "cookies.dpapi")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cookies.dpapi still present after logout: err=%v", err)
	}

	// Simulate app restart: startTikTokLogin must NOT resurrect the logged-out session.
	c2, err := tiktok.New()
	if err != nil {
		t.Fatalf("restart tiktok.New: %v", err)
	}
	feed := &page{title: "For You", done: true}
	a := withRoots(&app{pages: []*page{feed}, posted: make(chan func(), 8)})
	a.tt, a.mode = c2, modeTikTok
	a.ttWeb.a = a
	// The restore reads the jar in the background: wait for that read, so
	// the cleanup's restoring the hook comes after it.
	restored := make(chan struct{})
	mu.Lock()
	read = restored
	mu.Unlock()
	a.startTikTokLogin()
	select {
	case <-restored:
	case <-time.After(5 * time.Second):
		t.Fatal("startTikTokLogin never read the WebView's cookies")
	}
	time.Sleep(50 * time.Millisecond)
	for len(a.posted) > 0 {
		(<-a.posted)()
	}
	if a.signedIn || c2.HasSession() {
		t.Fatalf("logged-out TikTok session resurrected on restart: signedIn=%v hasSession=%v", a.signedIn, c2.HasSession())
	}
}
