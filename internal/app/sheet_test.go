package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/tiktok"
	"github.com/egoist/mygo/ui"
)

// fakeDouyin is a dy.Client whose requests reach h rather than Douyin, its
// login a ttwid from an empty config dir. It returns what h was asked for.
func fakeDouyin(t *testing.T, h http.HandlerFunc) (*dy.Client, func() []*url.URL) {
	var mu sync.Mutex
	var asked []*url.URL
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "ttwid") {
			http.SetCookie(w, &http.Cookie{Name: "ttwid", Value: "t"})
			return
		}
		mu.Lock()
		asked = append(asked, r.URL)
		mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	c, err := dy.NewAt(t.TempDir(), tr)
	if err != nil {
		t.Fatal(err)
	}
	return c, func() []*url.URL {
		mu.Lock()
		defer mu.Unlock()
		return append([]*url.URL(nil), asked...)
	}
}

// awemes is a reply of videos with ids, each playable.
func awemes(ids ...string) string {
	var list []string
	for _, id := range ids {
		list = append(list, fmt.Sprintf(`{"aweme_id":%q,"desc":%q,"video":{"play_addr":{"url_list":["https://x/aweme/v1/play/?id=%s"]}}}`, id, "视频"+id, id))
	}
	return `{"status_code":0,"has_more":0,"aweme_list":[` + strings.Join(list, ",") + `]}`
}

// drain runs what a's goroutines posted until want is true.
func drain(t *testing.T, a *app, want func() bool) {
	t.Helper()
	for deadline := time.After(5 * time.Second); !want(); {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline:
			t.Fatal("timed out")
		}
	}
}

// Stepping with the panel open keeps its tab where the next video has it,
// and the series' or the author's list loaded once for all their videos; a
// video without a series falls back to the comments, a live room closes it.
// TA的作品 steps the feed here as with 打开「TA的作品」时优先切换作者作品 off.
func TestStepKeepsSheetTabAndFeeds(t *testing.T) {
	t.Parallel()
	mix := dy.Mix{ID: "m", Name: "某剧", Episode: 1}
	p := &page{title: "推荐", done: true, list: []*slot{
		{v: dy.Video{ID: "e1", AuthorID: "au", Mix: mix}, loading: true},
		{v: dy.Video{ID: "e2", AuthorID: "au", Mix: mix}, loading: true},
		{v: dy.Video{ID: "x", AuthorID: "au"}, loading: true},
		{v: dy.Video{ID: "y", AuthorID: "other"}, loading: true},
		{v: dy.Video{ID: "live", Live: &dy.Live{RoomID: "r"}}, loading: true},
	}}
	a := withRoots(&app{pages: []*page{p}, worksStepOff: true})
	a.comments(p.list[0])
	episodes := &sheetFeed{done: true, items: []dy.Video{p.list[0].v, p.list[1].v}}
	works := &sheetFeed{done: true, items: []dy.Video{{ID: "w"}}}
	a.sheet.mix, a.sheet.author, a.sheet.tab = episodes, works, sheetTabMix

	step := func(want string) {
		t.Helper()
		a.lastNav = time.Time{}
		a.step(1)
		if a.sheet == nil || a.sheet.v.ID != want {
			t.Fatalf("after a step: sheet %+v, want %s", a.sheet, want)
		}
	}
	step("e2")
	if a.sheet.tab != sheetTabMix || a.sheet.mix != episodes || a.sheet.author != works {
		t.Fatalf("same series: tab %d, mix kept %v, works kept %v", a.sheet.tab, a.sheet.mix == episodes, a.sheet.author == works)
	}
	step("x")
	if a.sheet.tab != sheetTabComments || a.sheet.mix == episodes || a.sheet.author != works {
		t.Fatalf("no series: tab %d, mix kept %v, works kept %v", a.sheet.tab, a.sheet.mix == episodes, a.sheet.author == works)
	}
	a.sheet.tab = sheetTabAuthor
	step("y")
	if a.sheet.tab != sheetTabAuthor || a.sheet.author == works {
		t.Fatalf("another author: tab %d, their works reused %v", a.sheet.tab, a.sheet.author == works)
	}
	a.lastNav = time.Time{}
	a.step(1)
	if a.sheet != nil {
		t.Fatal("a live room kept the panel")
	}
}

// A video pressed in 合集 or TA的作品 plays at once, the panel staying open
// on that tab with the list and the one playing tinted; another pressed
// plays in the same page.
func TestSheetVideoClickKeepsPanel(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		tab   sheetTab
		title string
	}{{sheetTabMix, "合集：某剧"}, {sheetTabAuthor, "@作者"}} {
		t.Run(tc.title, func(t *testing.T) {
			mix := dy.Mix{ID: "m", Name: "某剧"}
			ep := func(n int) dy.Video {
				m := mix
				m.Episode = n
				return dy.Video{ID: fmt.Sprint("e", n), Desc: fmt.Sprintf("第%d集正片", n), Author: "作者", AuthorID: "au", Mix: m}
			}
			p := stub("推荐", 1)
			p.list[0].v = ep(1)
			ready(t, p.list[0])
			a := withRoots(&app{pages: []*page{p}})
			a.comments(p.list[0])
			f := a.sheet.feed(tc.tab)
			f.items, f.done = []dy.Video{ep(1), ep(2), ep(3)}, true
			a.sheet.tab = tc.tab
			tt := newTester(a)

			if err := tt.Click("第2集正片"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			q := a.cur()
			if len(a.pages) != 2 || q.title != tc.title || q.idx != 1 || len(q.list) != 3 {
				t.Fatalf("after a click: %d pages, %q idx %d of %d", len(a.pages), q.title, q.idx, len(q.list))
			}
			if a.sheet == nil || a.sheet.tab != tc.tab || a.sheet.v.ID != "e2" || !tt.HasText("第3集正片") {
				t.Fatalf("panel after a click: %+v, texts %q", a.sheet, tt.Texts())
			}

			if err := tt.Click("第3集正片"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(a.pages) != 2 || a.cur() != q || q.idx != 2 || a.sheet == nil || a.sheet.tab != tc.tab || a.sheet.v.ID != "e3" {
				t.Fatalf("after another: %d pages, idx %d, sheet %+v", len(a.pages), q.idx, a.sheet)
			}
		})
	}
}

// TA的作品 asks for the logged-in user's own works as theirs (MyPosts), which
// Douyin gives none of asked for as another's; a series late in its run
// starts near the episode playing, 查看更早剧集 from its first.
func TestSheetFeedRequests(t *testing.T) {
	t.Parallel()
	c, asked := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, awemes("a1", "a2"))
	})
	a := withRoots(&app{c: c, me: dy.User{ID: "me"}, pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64)})
	last := func(path string) url.Values {
		t.Helper()
		var q url.Values
		for _, u := range asked() {
			if u.Path == path {
				q = u.Query()
			}
		}
		if q == nil {
			t.Fatalf("%s not asked for", path)
		}
		return q
	}

	for _, tc := range []struct {
		author  string
		ownList bool
	}{{"me", true}, {"someone", false}} {
		sh := &sheet{v: dy.Video{ID: "v", AuthorID: tc.author}}
		a.showSheetTab(sh, sheetTabAuthor)
		drain(t, a, func() bool { return len(sh.author.items) == 2 })
		q := last("/aweme/v1/web/aweme/post/")
		if q.Get("sec_user_id") != tc.author || q.Has("publish_video_strategy_type") == tc.ownList {
			t.Fatalf("works of %s asked as %v", tc.author, q)
		}
	}

	sh := &sheet{v: dy.Video{ID: "v", Mix: dy.Mix{ID: "m", Name: "某剧", Episode: 30, Updated: 40}}}
	a.showSheetTab(sh, sheetTabMix)
	drain(t, a, func() bool { return len(sh.mix.items) == 2 })
	if got := last("/aweme/v1/web/mix/aweme/").Get("cursor"); got != "26" {
		t.Fatalf("episode 30 asked from cursor %s", got)
	}
	a.earlierEpisodes(sh)
	drain(t, a, func() bool { return len(sh.mix.items) == 2 })
	if got := last("/aweme/v1/web/mix/aweme/").Get("cursor"); got != "0" || sh.mix.startCursor != 0 {
		t.Fatalf("earlier episodes asked from cursor %s", got)
	}
}

// 大家都在搜 atop the comments searches its word, which the search box then
// shows; so does a search word linked in a comment. TikTok's client stands
// in: Douyin's signs a search and its accounts on two goroutines sharing one
// random source, which the race detector flags (internal/sign).
func TestSearchPromptBarAndLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) }))
	defer srv.Close()
	t.Setenv("HOME", t.TempDir())
	client, err := tiktok.New()
	if err != nil {
		t.Fatal(err)
	}
	client.SetBaseURLForTest(srv.URL)
	for _, tc := range []struct{ name, click, word string }{
		{"bar", "大家都在搜：猫咪", "猫咪"},
		{"link", "小狗", "小狗"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := stub("推荐", 1)
			ready(t, p.list[0])
			a := withRoots(&app{mode: modeTikTok, tt: client, pages: []*page{p}, posted: make(chan func(), 64)})
			text := "去搜小狗吧"
			start := strings.Index(text, "小狗")
			a.sheet = &sheet{done: true, v: dy.Video{ID: "v"}, searchPrompt: dy.SearchPrompt{Hint: "大家都在搜", Word: "猫咪"},
				items: []dy.Comment{{ID: "c", Author: "甲", Text: text, Links: []dy.CommentLink{{Start: start, End: start + len("小狗"), Kind: dy.CommentSearch, Target: "小狗"}}}}}
			tt := newTester(a)
			if err := tt.Click(tc.click); err != nil {
				t.Fatalf("%v; texts %q", err, tt.Texts())
			}
			if a.query != tc.word || a.cur().title != "搜索："+tc.word {
				t.Fatalf("query %q, page %q", a.query, a.cur().title)
			}
		})
	}
}

// The search word asked for when the video carried none is asked for once,
// when the comments show, and shows atop them.
func TestSearchPromptAskedOnce(t *testing.T) {
	c, asked := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"words":[{"word":"热词"}]}]}`)
	})
	p := stub("推荐", 1)
	a := withRoots(&app{c: c, pages: []*page{p}, posted: make(chan func(), 64)})
	sh := &sheet{done: true, v: dy.Video{ID: "v"}}
	tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(1100)) }, 1100, 760)
	drain(t, a, func() bool { return sh.searchPrompt.Word != "" })
	tt.Frame()
	tt.Frame()
	n := 0
	for _, u := range asked() {
		if strings.HasSuffix(u.Path, "/suggest_words/") {
			n++
		}
	}
	if n != 1 || !tt.HasText("热词") {
		t.Fatalf("asked %d times, texts %q", n, tt.Texts())
	}
}

// In the narrowest panel, 340 wide, the four tabs and the close button sit
// on one line, each label whole, none past the panel's edge; 评论 drops its
// count where the UI font is too wide for it.
func TestSheetTabsFitNarrowPanel(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	sh := &sheet{total: 123456, done: true, v: dy.Video{ID: "v", AuthorID: "au", Mix: dy.Mix{ID: "m", Name: "某剧"}}}
	labels := []string{"TA的作品", "评论 " + count(sh.total), "合集", "相关推荐", "关闭评论"}
	uncounted := false
	widths := func(winW int) []ui.Rect {
		tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(float32(winW))) }, winW, 760)
		var rs []ui.Rect
		for _, l := range labels {
			r, ok := tt.Find(l)
			if !ok && winW == 1100 && l == labels[1] {
				r, ok = tt.Find("评论")
				uncounted = true
			}
			if !ok {
				t.Fatalf("%q not shown at %d: %q", l, winW, tt.Texts())
			}
			rs = append(rs, r)
		}
		return rs
	}
	if w := sideW(1100); w != 340 {
		t.Fatalf("narrow panel %v", w)
	}
	narrow, wide := widths(1100), widths(1600)
	for i, r := range narrow {
		if r.X+r.W > 340 || r.W < wide[i].W-0.5 && !(uncounted && i == 1) {
			t.Errorf("%q at %+v in 340, %+v in 420", labels[i], r, wide[i])
		}
		if i > 0 && (r.X < narrow[i-1].X+narrow[i-1].W || r.Y > narrow[0].Y+narrow[0].H) {
			t.Errorf("%q at %+v after %+v: not on one line", labels[i], r, narrow[i-1])
		}
	}
	if r := narrow[len(narrow)-1]; r.W < 28 {
		t.Errorf("close button squeezed to %+v", r)
	}
	a.mode = modeTikTok
	tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(1100)) }, 1100, 760)
	if tt.HasText("合集") || tt.HasText("相关推荐") || !tt.HasText("TA的作品") {
		t.Fatalf("TikTok tabs: %q", tt.Texts())
	}
}

// idle runs tt's frames until it asks for none, as an idle panel must.
func idle(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for i := 0; tt.FramePending(); i++ {
		if i > 200 {
			t.Fatal("frames still asked for")
		}
		tt.Advance(16 * time.Millisecond)
	}
}

func TestVideoSheetShortcuts(t *testing.T) {
	t.Parallel()
	for _, theater := range []bool{false, true} {
		t.Run(fmt.Sprintf("theater=%t", theater), func(t *testing.T) {
			p := stub("推荐", 1)
			s := p.list[0]
			s.v = dy.Video{ID: "video", Author: "作者", AuthorID: "author", Comments: 1}
			s.comments = &sheet{v: s.v, total: 1, done: true, items: []dy.Comment{{Text: "这一条视频的评论"}}}
			ready(t, s)
			player := s.vp
			a := withRoots(&app{pages: []*page{p}, theater: theater})
			tt := newTester(a)

			press := func(key ui.Key, text string) {
				t.Helper()
				tt.Key(0, key)
				tt.Advance(500 * time.Millisecond)
				_, panel := tt.Find("关闭评论")
				if panel != (text != "") || text != "" && !tt.HasText(text) {
					t.Fatalf("key %v: want panel with %q, got %q", key, text, tt.Texts())
				}
				if a.cur() != p || a.paused || p.list[p.idx].vp != player {
					t.Fatalf("key %v changed the video or paused playback", key)
				}
			}

			tt.Key(0, ui.KeyF)
			tt.Advance(videoSheetMotion.Duration / 2)
			moving, ok := tt.Find("关闭评论")
			if !ok {
				t.Fatal("F did not open the side panel")
			}
			tt.Advance(videoSheetMotion.Duration)
			settled, ok := tt.Find("关闭评论")
			if !ok || moving.X <= settled.X || !tt.HasText("还没有作品") {
				t.Fatalf("works did not slide in: from %+v to %+v, texts %q", moving, settled, tt.Texts())
			}
			press(ui.KeyX, "这一条视频的评论")
			press(ui.KeyF, "还没有作品")
			press(ui.KeyF, "")
			press(ui.KeyX, "这一条视频的评论")
			press(ui.KeyX, "")
		})
	}
}

// A tab pressed dissolves in under the bar. A second press before the first
// has faded lands on its own tab, the one still on screen included, with
// the bar under it and no frame asked for after. Only the comments have the
// composer.
func TestSheetTabsDissolve(t *testing.T) {
	const composer = "登录后发表评论、表情和图片" // the composer, signed out
	labels := map[sheetTab]string{sheetTabComments: "评论", sheetTabMix: "合集", sheetTabAuthor: "TA的作品", sheetTabRelated: "相关推荐"}
	for _, tc := range []struct {
		name   string
		clicks []string
		want   sheetTab
		text   string
	}{
		{"one", []string{"TA的作品"}, sheetTabAuthor, "还没有作品"},
		{"another", []string{"合集", "相关推荐"}, sheetTabRelated, "没有相关推荐"},
		{"back", []string{"合集", "评论"}, sheetTabComments, composer},
		{"mix", []string{"相关推荐", "合集"}, sheetTabMix, "合集里还没有视频"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
			sh := &sheet{done: true, v: dy.Video{ID: "v", AuthorID: "au", Mix: dy.Mix{ID: "m", Name: "某剧"}}}
			tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(1100)) }, 1100, 760)
			idle(t, tt)
			for i, l := range tc.clicks {
				if i > 0 {
					tt.Advance(20 * time.Millisecond)
				}
				if err := tt.Click(l); err != nil {
					t.Fatal(err)
				}
			}
			idle(t, tt)
			if sh.tab != tc.want || sh.fading || !tt.HasText(tc.text) {
				t.Fatalf("tab %d fading %v, want %d; texts %q", sh.tab, sh.fading, tc.want, tt.Texts())
			}
			if tt.HasText(composer) != (tc.want == sheetTabComments) {
				t.Fatalf("composer on tab %d: %v", tc.want, tt.HasText(composer))
			}
			img := tt.Image()
			sx := float32(img.Bounds().Dx()) / 1100
			for tab, l := range labels {
				r, _ := tt.Find(l)
				bar := false
				for y := int((r.Y + r.H) * sx); y < int((r.Y+r.H+8)*sx); y++ {
					for x := int(r.X * sx); x < int((r.X+r.W)*sx); x++ {
						bar = bar || near(img.RGBAAt(x, y), color.RGBA{0xfe, 0x2c, 0x55, 255})
					}
				}
				if bar != (tab == tc.want) {
					t.Errorf("bar under %q: %v", l, bar)
				}
			}
		})
	}
}

// TA的作品 heads its grid with the author: their counts, asked for once for
// all their videos, and the follow press, which one's own works lack. A
// cover pressed plays it, the panel staying on the grid, three to a row.
func TestWorksTab(t *testing.T) {
	const profilePath = "/aweme/v1/web/user/profile/other/"
	c, asked := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == profilePath {
			fmt.Fprint(w, `{"status_code":0,"user":{"sec_uid":"au","nickname":"作者","follower_count":12345,"total_favorited":67890}}`)
			return
		}
		var list []string
		for i := 1; i <= 4; i++ {
			list = append(list, fmt.Sprintf(`{"aweme_id":"w%d","desc":"作品%d","author":{"sec_uid":"au","nickname":"作者"},"video":{"play_addr":{"url_list":["https://x/aweme/v1/play/?id=w%d"]}}}`, i, i, i))
		}
		fmt.Fprint(w, `{"status_code":0,"has_more":0,"aweme_list":[`+strings.Join(list, ",")+`]}`)
	})
	p := stub("推荐", 1)
	p.list[0].v = dy.Video{ID: "v", Author: "作者", AuthorID: "au"}
	a := withRoots(&app{c: c, me: dy.User{ID: "me"}, pages: []*page{p}, posted: make(chan func(), 64)})
	// One request at a time: Douyin's signer shares one random source
	// between goroutines, which the race detector flags (internal/sign).
	a.sheet = &sheet{done: true, v: p.list[0].v}
	a.showSheetTab(a.sheet, sheetTabAuthor)
	f := a.sheet.author
	drain(t, a, func() bool { return len(f.items) == 4 })
	tt := ui.NewTester(func(c *ui.Context) {
		if a.sheet != nil {
			a.commentPanel(c, a.sheet, sideW(1100))
		}
	}, 1100, 760)
	drain(t, a, func() bool { return f.profile.Followers > 0 })
	tt.Frame()
	if !tt.HasText(count(12345)+" 粉丝 · "+count(67890)+" 获赞") || !tt.HasText("关注") {
		t.Fatalf("head: %q", tt.Texts())
	}
	var cells []ui.Rect
	for i := 1; i <= 4; i++ {
		r, ok := tt.Find(fmt.Sprint("作品", i))
		if !ok {
			t.Fatalf("cell %d not shown: %q", i, tt.Texts())
		}
		cells = append(cells, r)
	}
	if cells[0].Y != cells[2].Y || cells[3].Y <= cells[0].Y || cells[2].X+cells[2].W > 340 || cells[0].W < 90 {
		t.Fatalf("grid %+v", cells)
	}

	if err := tt.Click("作品2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if q := a.cur(); q.title != "@作者" || q.idx != 1 || a.sheet == nil || a.sheet.v.ID != "w2" || a.sheet.tab != sheetTabAuthor || a.sheet.author != f || !tt.HasText("播放中") {
		t.Fatalf("after a press: page %q idx %d, sheet %+v", q.title, q.idx, a.sheet)
	}
	sh := a.sheet
	drain(t, a, func() bool { return !sh.fetching })
	a.lastNav = time.Time{}
	a.step(1)
	tt.Frame()
	sh = a.sheet
	drain(t, a, func() bool { return sh == nil || !sh.fetching })
	if a.sheet == nil || a.sheet.v.ID != "w3" || a.sheet.tab != sheetTabAuthor || a.sheet.author != f {
		t.Fatalf("after a step: %+v", a.sheet)
	}
	a.lastNav = time.Time{}
	a.step(-1)
	if a.cur().idx != 1 || a.sheet == nil || a.sheet.v.ID != "w2" {
		t.Fatalf("stepping back after a cover click: %+v", a.sheet)
	}
	n := 0
	for _, u := range asked() {
		if u.Path == profilePath {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("profile asked for %d times", n)
	}

	a.me.ID = "au"
	tt.Frame()
	if tt.HasText("关注") || tt.HasText("已关注") {
		t.Fatalf("follow press on one's own works: %q", tt.Texts())
	}
}

// The panel's heads read in either theme: each text stands out from the
// panel it is drawn on.
func TestSheetHeadsReadInBothThemes(t *testing.T) {
	old := pal
	t.Cleanup(func() { pal = old })
	lum := func(c color.RGBA) int { return (299*int(c.R) + 587*int(c.G) + 114*int(c.B)) / 1000 }
	for _, dark := range []bool{false, true} {
		pal = paletteFor(dark, modeDouyin)
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
		sh := &sheet{done: true, v: dy.Video{ID: "v", Author: "作者", AuthorID: "au", Mix: dy.Mix{ID: "m", Name: "某剧", Episode: 30, Updated: 40}}}
		sh.feed(sheetTabAuthor).profile = &dy.User{Followers: 12345, Liked: 67890}
		for _, tc := range []struct {
			tab   sheetTab
			texts []string
		}{
			{sheetTabAuthor, []string{"@作者", count(12345) + " 粉丝 · " + count(67890) + " 获赞", "TA的作品"}},
			{sheetTabMix, []string{"合集 · 某剧", "更新至第 40 集", "查看更早剧集（从第 1 集）"}},
		} {
			sh.tab = tc.tab
			f := sh.feed(tc.tab)
			f.done = true
			tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(1100)) }, 1100, 760)
			idle(t, tt)
			img := tt.Image()
			sx := float32(img.Bounds().Dx()) / 1100
			for _, s := range tc.texts {
				r, ok := tt.Find(s)
				if !ok {
					t.Fatalf("dark %v: %q not shown: %q", dark, s, tt.Texts())
				}
				ground := lum(img.RGBAAt(int((r.X+r.W)*sx)+2, int((r.Y+r.H/2)*sx)))
				far := 0
				for y := int(r.Y * sx); y < int((r.Y+r.H)*sx); y++ {
					for x := int(r.X * sx); x < int((r.X+r.W)*sx); x++ {
						far = max(far, max(lum(img.RGBAAt(x, y))-ground, ground-lum(img.RGBAAt(x, y))))
					}
				}
				if far < 70 {
					t.Errorf("dark %v: %q stands out by %d from its ground %d", dark, s, far, ground)
				}
			}
		}
	}
}

// In the narrowest panel a long name under a related video ends in an
// ellipsis, its likes beside it on the same line, whole.
func TestSubLineKeepsLikes(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	long := "@" + strings.Repeat("很长的作者名字", 8)
	sh := &sheet{done: true, tab: sheetTabRelated, v: dy.Video{ID: "v"}}
	sh.rel = &sheetFeed{done: true, items: []dy.Video{{ID: "r", Desc: "相关", Author: long[1:], Likes: 123456}}}
	tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(1100)) }, 1100, 760)
	name, ok1 := tt.Find(long)
	likes, ok2 := tt.Find("♥ " + count(123456))
	if !ok1 || !ok2 || likes.X+likes.W > 340 || likes.X < name.X+name.W || likes.Y > name.Y+name.H/2 || name.H > likes.H*1.5 {
		t.Fatalf("name %+v, likes %+v; texts %q", name, likes, tt.Texts())
	}
}

func TestCommentPagesKeepFirstOccurrence(t *testing.T) {
	c, asked := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("cursor") {
		case "0":
			fmt.Fprint(w, `{"comments":[{"cid":"a"},{"cid":"a"}],"cursor":2,"has_more":1}`)
		case "2":
			fmt.Fprint(w, `{"comments":[{"cid":"a"}],"cursor":3,"has_more":1}`)
		case "3":
			fmt.Fprint(w, `{"comments":[{"cid":"a"},{"cid":"b"}],"cursor":3,"has_more":1}`)
		default:
			t.Errorf("unexpected cursor %q", r.URL.Query().Get("cursor"))
		}
	})
	a := &app{c: c, posted: make(chan func(), 8)}
	s := &slot{v: dy.Video{ID: "123"}}
	a.prefetchComments(s)
	sh := a.videoSheet(s)
	a.moreComments(sh) // Opening during prefetch must not ask twice.
	drain(t, a, func() bool { return !sh.fetching })
	if len(sh.items) != 1 {
		t.Fatalf("first page: %d rows, want one", len(sh.items))
	}
	sh.items[0].Liked = true
	a.moreComments(sh)
	drain(t, a, func() bool { return !sh.fetching })
	a.moreComments(sh)
	drain(t, a, func() bool { return !sh.fetching })
	if !sh.done || len(asked()) != 3 || len(sh.items) != 2 || !sh.items[0].Liked || sh.items[1].ID != "b" {
		t.Fatalf("after overlap and stalled cursor: done=%v requests=%d rows=%+v", sh.done, len(asked()), sh.items)
	}
}

func TestReplyPageOverlapsPublishedReply(t *testing.T) {
	a := &app{sheet: &sheet{}, posted: make(chan func(), 8)}
	th := &thread{open: true, items: []dy.Comment{{ID: "mine", Text: "local"}}, next: func() ([]dy.Comment, error) {
		return []dy.Comment{{ID: "mine"}, {ID: "b"}, {ID: "b"}, {Text: "one"}, {Text: "two"}}, nil
	}}
	a.moreReplies(th)
	a.moreReplies(th)
	drain(t, a, func() bool { return !th.fetching })
	if len(th.items) != 4 || th.items[0].Text != "local" || th.items[1].ID != "b" || th.items[3].Text != "two" {
		t.Fatalf("replies after publishing: %+v", th.items)
	}
}

func TestCommentListLoadsMoreOnScroll(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	sh := &sheet{
		next: func() ([]dy.Comment, error) {
			return []dy.Comment{{ID: "next", Text: "第二页评论"}}, nil
		},
	}
	for i := range 24 {
		sh.items = append(sh.items, dy.Comment{ID: fmt.Sprint(i), Text: fmt.Sprintf("评论第 %d 条", i)})
	}
	a.sheet = sh
	tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(1100)) }, 1100, 760)
	idle(t, tt)
	if sh.fetching {
		t.Fatal("opening the list loaded another page without scrolling")
	}

	tt.Scroll(150, 300, 0, 3000)
	if !sh.fetching {
		t.Fatalf("scroll to bottom did not load the next page: %q", tt.Texts())
	}
	before, ok := tt.Find("评论第 23 条")
	if !ok {
		t.Fatal("last comment on the first page is not visible")
	}
	tt.Scroll(150, 300, 0, 3000)
	drain(t, a, func() bool { return !sh.fetching })
	tt.Frame()
	if len(sh.items) != 25 || sh.items[24].ID != "next" {
		t.Fatalf("next page was not appended: %v", sh.items)
	}
	if after, ok := tt.Find("评论第 23 条"); !ok || before.Y != after.Y {
		t.Fatalf("last comment moved when the next page arrived: before %+v, after %+v", before, after)
	}
	select {
	case <-a.posted:
		t.Fatal("scrolling while the page was in flight started another request")
	default:
	}
}

// A first page of 相关推荐 too short to scroll never brings the list near
// its end by scrolling: 更多 is there, and pressing it loads the next page
// (#165 loads on scroll otherwise).
func TestShortSheetListOffersMore(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 8)})
	sh := &sheet{done: true, tab: sheetTabRelated, v: dy.Video{ID: "v"}}
	sh.rel = &sheetFeed{
		items: []dy.Video{{ID: "r1", Desc: "相关一"}, {ID: "r2", Desc: "相关二"}},
		next:  func() ([]dy.Video, error) { return []dy.Video{{ID: "r3", Desc: "相关三"}}, nil },
	}
	tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(1100)) }, 1100, 760)
	if err := tt.Click("更多"); err != nil {
		t.Fatalf("no 更多 under a short list: %v; texts %q", err, tt.Texts())
	}
	(<-a.posted)()
	if len(sh.rel.items) != 3 {
		t.Fatalf("更多 loaded %d videos, want 3", len(sh.rel.items))
	}
}

// A search link in a comment ends in a magnifier, its own inline object;
// the emoji on both sides of it still draw at theirs.
func TestCommentSearchLinkIcon(t *testing.T) {
	var buf bytes.Buffer
	blue := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for i := range blue.Pix {
		blue.Pix[i] = []byte{0, 0, 255, 255}[i%4]
	}
	if err := png.Encode(&buf, blue); err != nil {
		t.Fatal(err)
	}
	// The columns of a band through the text that show the emoji's blue,
	// and the link's color, in runs from the left.
	columns := func(kind dy.CommentLinkKind) (blues, yellows [][2]int) {
		a := &app{emoji: map[string]string{"[赞]": "e"}, posted: make(chan func(), 64)}
		a.img = newImages(func(string) ([]byte, error) { return buf.Bytes(), nil }, func(fn func()) { a.posted <- fn })
		text := "[赞]搜索词[赞]"
		start := strings.Index(text, "搜索词")
		cm := dy.Comment{Text: text, Links: []dy.CommentLink{{Start: start, End: start + len("搜索词"), Kind: kind, Target: "搜索词"}}}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Padding(20).Children(func() { a.commentRichText(c, &sheet{}, cm, 20) })
		}, 400, 100)
		tt.Frame()
		drain(t, a, func() bool { return a.img.get("e") != nil || a.img.getSized("e", emojiEdge) != nil })
		tt.Frame()
		img := tt.Image()
		sx := float32(img.Bounds().Dx()) / 400
		r, ok := tt.Find("搜索词")
		if !ok {
			t.Fatalf("no text: %q", tt.Texts())
		}
		run := func(runs [][2]int, x int, on bool) [][2]int {
			if !on {
				return runs
			}
			if n := len(runs); n > 0 && runs[n-1][1] >= x-1 {
				runs[n-1][1] = x
				return runs
			}
			return append(runs, [2]int{x, x})
		}
		wantLink := color.RGBA{0xf9, 0xcc, 0x66, 255}
		if !pal.dark {
			wantLink = color.RGBA{0xa6, 0x5a, 0x00, 255}
		}
		for x := 0; x < img.Bounds().Dx(); x++ {
			var isBlue, isYellow bool
			for y := int((r.Y + 2) * sx); y < int((r.Y+r.H-2)*sx); y++ {
				c := img.RGBAAt(x, y)
				isBlue = isBlue || (c.B > 200 && c.R < 60 && c.G < 60)
				isYellow = isYellow || near(c, wantLink)
			}
			blues, yellows = run(blues, x, isBlue), run(yellows, x, isYellow)
		}
		return blues, yellows
	}
	sb, sy := columns(dy.CommentSearch)
	ub, uy := columns(dy.CommentURL)
	if len(sb) != 2 || len(ub) != 2 {
		t.Fatalf("emoji drawn in %v with the search link, %v with a plain one", sb, ub)
	}
	extent := func(runs [][2]int) int { return runs[len(runs)-1][1] - runs[0][0] }
	if len(sy) == 0 || len(uy) == 0 || sy[0][0] < sb[0][1] || sy[len(sy)-1][1] > sb[1][0] || extent(sy) < extent(uy)+10 {
		t.Fatalf("link colored in %v between emoji %v; a plain link in %v", sy, sb, uy)
	}
}

func near(c, want color.RGBA) bool {
	d := func(a, b uint8) int { return max(int(a), int(b)) - min(int(a), int(b)) }
	return d(c.R, want.R) < 24 && d(c.G, want.G) < 24 && d(c.B, want.B) < 24
}

// BenchmarkCommentPanel lays out the panel of 200 comments, and of a
// series of 40 episodes.
func BenchmarkCommentPanel(b *testing.B) {
	sh := makePerfComments(200, 0)
	sh.v.Mix = dy.Mix{ID: "m", Name: "某剧", Episode: 3, Updated: 40}
	sh.v.AuthorID = "au"
	sh.searchPrompt = dy.SearchPrompt{Hint: "大家都在搜", Word: "热词"}
	f := sh.feed(sheetTabMix)
	f.done = true
	for i := range 40 {
		f.items = append(f.items, dy.Video{ID: fmt.Sprint("e", i), Desc: fmt.Sprintf("第%d集", i+1), Mix: dy.Mix{ID: "m", Episode: i + 1}, Likes: 1000 * i})
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	for _, tab := range []sheetTab{sheetTabComments, sheetTabMix} {
		b.Run(sheetTabs[tab].label, func(b *testing.B) {
			sh.tab = tab
			tt := ui.NewTester(func(c *ui.Context) { a.commentPanel(c, sh, sideW(1100)) }, 1100, 760)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				tt.Frame()
			}
		})
	}
}
