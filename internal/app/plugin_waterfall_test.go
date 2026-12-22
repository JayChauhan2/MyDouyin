package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// fakeNotesPlugin is MyXHS's manifest over canned notes: 发现 and 视频, and 我
// once signed in; a guest's second page is refused, as the site's captcha does.
type fakeNotesPlugin struct {
	emptyPluginInstance
	mu       sync.Mutex
	signedIn bool
	queries  []string
}

func (f *fakeNotesPlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return plugin.AuthInfo{SignedIn: f.signedIn}, nil
}

func (f *fakeNotesPlugin) Channels(context.Context) ([]plugin.ChannelSpec, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	specs := slicesClone(f.M.Channels)
	if f.signedIn {
		specs = append(specs, plugin.ChannelSpec{ID: "me", Title: "我", Kind: "grid", Filters: []plugin.FilterGroup{{Key: "tab", Options: []plugin.FilterOption{{Value: "notes", Label: "笔记"}, {Value: "collect", Label: "收藏"}}}}})
	}
	return specs, nil
}

func slicesClone(in []plugin.ChannelSpec) []plugin.ChannelSpec {
	return append([]plugin.ChannelSpec(nil), in...)
}

func (f *fakeNotesPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tab := q.Filters["category"] + q.Filters["tab"]
	f.queries = append(f.queries, fmt.Sprintf("%s/%s/%d", q.Kind, tab, q.Page))
	if (q.Page > 1 || q.Filters["category"] == "gaming") && !f.signedIn {
		return plugin.BrowsePage{}, errors.New("xhs: 触发人机验证，请在浏览器或手机 App 完成验证后重试")
	}
	var cards []plugin.CatalogCard
	for i := range 6 {
		cards = append(cards, plugin.CatalogCard{
			ID: fmt.Sprintf("%s-%s-%d-%d", q.Kind, tab, q.Page, i), Title: fmt.Sprintf("%s笔记%d", tab, i),
			Actors: []string{"博主"}, HeatValue: 12000, ContentKind: plugin.ContentKindGallery,
			PosterAspect: []float64{0.75, 1.333}[i%2],
		})
	}
	return plugin.BrowsePage{Cards: cards, Page: q.Page, HasMore: true}, nil
}

func TestWaterfallPluginSidebarTabsAndNotes(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	b, ok := plugin.BuiltinBundle("xhs")
	if !ok {
		t.Fatal("xhs bundle missing")
	}
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeNotesPlugin{}
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1400, 1600)
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	env.wait(t, "发现/推荐", func() bool { return env.tt.HasText("home笔记0") })

	// The sidebar is the plugin's channels, not 推荐/影视库; 发现 has the web's tabs.
	for _, s := range []string{"发现", "视频", "推荐", "穿搭", "彩妆", "情感", "健身", "博主", "1.2万"} {
		if !env.tt.HasText(s) {
			t.Fatalf("missing %q: %q", s, env.tt.Texts())
		}
	}
	if env.tt.HasText("影视库") || env.tt.HasText("热播影视精选与你的续看片单") || env.tt.HasText("我") {
		t.Fatalf("generic or signed-in chrome on a guest's waterfall: %q", env.tt.Texts())
	}
	// Covers keep their shape: a 3:4 note's card is taller than a 4:3 one's.
	tall, _ := env.tt.Find("home笔记0")
	wide, _ := env.tt.Find("home笔记1")
	if tall.W != wide.W || tall.H-wide.H < tall.W*0.5 {
		t.Fatalf("cards %v and %v: covers do not keep their shape", tall, wide)
	}

	// A guest's refused second page asks to sign in instead of showing the error.
	env.a.pluginWaterfallLoad(p, mustChannel(t, p, "explore"), true)
	env.wait(t, "page 2 refused", func() bool { return env.tt.HasText("登录后继续浏览更多笔记") })
	if env.tt.HasText("xhs: 触发人机验证，请在浏览器或手机 App 完成验证后重试") {
		t.Fatalf("guest sees the captcha error: %q", env.tt.Texts())
	}

	// So does a first page refused.
	if err := env.tt.Click("游戏"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "游戏 refused", func() bool { return env.tt.HasText("登录后继续浏览更多笔记") })
	if env.tt.HasText("xhs: 触发人机验证，请在浏览器或手机 App 完成验证后重试") {
		t.Fatalf("guest sees the captcha error on a first page: %q", env.tt.Texts())
	}

	if err := env.tt.Click("美食"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "美食", func() bool { return env.tt.HasText("food笔记0") })
	if err := env.tt.Click("视频"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "视频", func() bool { return env.tt.HasText("笔记0") && !env.tt.HasText("food笔记0") })

	// Signed in, 我 joins the sidebar with its own tabs.
	fake.mu.Lock()
	fake.signedIn = true
	fake.mu.Unlock()
	env.a.pluginRefreshAuthFor(p)
	env.wait(t, "我 in the sidebar", func() bool { return env.tt.HasText("我") })
	if err := env.tt.Click("我"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "我的笔记", func() bool { return env.tt.HasText("notes笔记0") && env.tt.HasText("收藏") })

	fake.mu.Lock()
	defer fake.mu.Unlock()
	want := map[string]bool{"explore/home/1": true, "explore/home/2": true, "explore/food/1": true, "video//1": true, "me/notes/1": true}
	for _, q := range fake.queries {
		delete(want, q)
	}
	if len(want) > 0 {
		t.Fatalf("queries %q miss %v", fake.queries, want)
	}
}

func mustChannel(t *testing.T, p *pluginApp, id string) plugin.ChannelSpec {
	t.Helper()
	for _, ch := range p.waterfallChannels() {
		if ch.ID == id {
			return ch
		}
	}
	t.Fatalf("no channel %q", id)
	return plugin.ChannelSpec{}
}

// fakeNotePlugin adds one image note with its social side and comments, and
// records the likes, collects and follows pressed.
type fakeNotePlugin struct {
	fakeNotesPlugin
	acts []string
}

func (f *fakeNotePlugin) Detail(context.Context, string) (plugin.WorkDetail, error) {
	return plugin.WorkDetail{
		Card:        plugin.CatalogCard{ID: "n1", Title: "不敢细想", ContentKind: plugin.ContentKindGallery},
		Description: "正文 #旅行[话题]#",
		Images:      []plugin.GalleryImage{{URL: "https://sns-webpic-qc.xhscdn.com/1.jpg"}},
		Social: &plugin.NoteSocial{AuthorName: "作者小红", TimeText: "11-19", Location: "黑龙江",
			Likes: 4801, Collects: 332, Comments: 328},
	}, nil
}

func (f *fakeNotePlugin) Comments(context.Context, string, string, string, string) (plugin.CommentsPage, error) {
	return plugin.CommentsPage{Comments: []plugin.CommentItem{{ID: "c1", Author: "路人", Text: "好看", TimeText: "11-20", Location: "安徽", LikeCount: 12, ReplyCount: 3,
		Images:      []string{"https://ci.xiaohongshu.com/comment1.jpg"},
		Replies:     []plugin.CommentReplyItem{{CommentItem: plugin.CommentItem{ID: "r1", Author: "甲", Text: "同意"}, ReplyTo: "路人"}},
		ReplyCursor: "r1", ReplyHasMore: true}}}, nil
}

func (f *fakeNotePlugin) Emojis(context.Context) (map[string]string, error) {
	return map[string]string{"[微笑R]": "https://picasso-static.xiaohongshu.com/fe-platform/smile.png"}, nil
}

func (f *fakeNotePlugin) PostComment(_ context.Context, in plugin.CommentPostInput) (plugin.CommentItem, error) {
	return plugin.CommentItem{ID: "c2", Author: "我", Text: in.Text}, nil
}

func (f *fakeNotePlugin) Interact(_ context.Context, workID, action string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acts = append(f.acts, fmt.Sprintf("%s/%s/%v", workID, action, on))
	return nil
}

// A note opens as the site's note page: the author with 关注, the text with
// its topic, date and place, 共 N 条评论 and the comments, and the counts at
// the foot; signed in, 关注, 赞 and 收藏 reach the account, a guest is asked
// to sign in instead.
func TestWaterfallNotePageAndInteract(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	b, _ := plugin.BuiltinBundle("xhs")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeNotePlugin{}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	env.wait(t, "notes", func() bool { return env.tt.HasText("home笔记0") })

	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "n1", Title: "不敢细想", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "note page", func() bool { return env.tt.HasText("好看") && env.tt.HasText("作者小红") })
	// The first reply shows under its comment unasked, the rest behind 展开.
	for _, s := range []string{"作者小红", "关注", "#旅行 ", "11-19 黑龙江", "共 328 条评论", "11-20 安徽", "回复 路人：同意", "展开 2 条回复", "说点什么…", "4801", "332"} {
		if !env.tt.HasText(s) {
			t.Fatalf("note page misses %q: %q", s, env.tt.Texts())
		}
	}
	if env.tt.HasText("[话题]") {
		t.Fatal("topic markup shown raw")
	}
	env.wait(t, "emojis", func() bool { return p.wf.emojis["[微笑R]"] != "" })
	// A comment's picture opens in the app's picture viewer.
	if err := env.tt.Click("查看评论图片"); err != nil {
		t.Fatal(err)
	}
	if v := env.a.picViewer; !v.open || len(v.pics) != 1 || v.pics[0].Full() != "https://ci.xiaohongshu.com/comment1.jpg" {
		t.Fatalf("picture viewer = open %v pics %+v", v.open, v.pics)
	}
	env.a.picViewer.open = false
	env.tt.Frame()
	env.tt.Frame()

	// A guest's 赞 asks to sign in and reaches nothing.
	if err := env.tt.Click("4801"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if !p.authOpen || len(fake.acts) != 0 {
		t.Fatalf("guest 赞: authOpen %v acts %q", p.authOpen, fake.acts)
	}
	p.authOpen = false
	env.wait(t, "guest auth check done", func() bool { return !p.authLoading })

	fake.mu.Lock()
	fake.signedIn = true
	fake.mu.Unlock()
	env.a.pluginRefreshAuthFor(p)
	env.wait(t, "signed in", func() bool { return p.authInfo.SignedIn })
	for _, s := range []string{"关注", "4801", "332"} {
		if err := env.tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	env.wait(t, "pressed", func() bool {
		return env.tt.HasText("已关注") && env.tt.HasText("4802") && env.tt.HasText("333")
	})
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if got := fmt.Sprint(fake.acts); got != "[n1/follow/true n1/like/true n1/collect/true]" {
		t.Fatalf("interactions = %s", got)
	}
}

// From the waterfall, ↓ and ︿ step through the notes of the list a note was
// opened from, each in place of the last, and ✕ goes back to the notes.
func TestWaterfallNoteStepsThroughItsList(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	b, _ := plugin.BuiltinBundle("xhs")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeNotePlugin{}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	env.wait(t, "notes", func() bool { return env.tt.HasText("home笔记0") })
	shown := func() string {
		if top := p.top(); top != nil && top.gallery != nil {
			return top.gallery.card.Title
		}
		return ""
	}
	if err := env.tt.Click("home笔记0"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "first note", func() bool { return env.tt.HasText("好看") })
	if env.tt.HasText("上一篇") || !env.tt.HasText("下一篇") {
		t.Fatalf("first note's steps: %q", env.tt.Texts())
	}
	env.tt.Key(0, ui.KeyDown)
	env.wait(t, "↓", func() bool { return shown() == "home笔记1" || shown() == "不敢细想" && len(p.stack) == 1 })
	if top := p.top(); len(p.stack) != 1 || top.gallery.card.ID != p.wf.seq.items[1].ID {
		t.Fatalf("after ↓: stack %d, top %+v", len(p.stack), top.gallery.card)
	}
	if err := env.tt.Click("上一篇"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if top := p.top(); len(p.stack) != 1 || top.gallery.card.ID != p.wf.seq.items[0].ID {
		t.Fatalf("after 上一篇: stack %d", len(p.stack))
	}
	// A mouse's back button goes back too.
	env.tt.Key(0, ui.KeyBack)
	env.tt.Frame()
	if len(p.stack) != 0 {
		t.Fatalf("mouse back left the note open: stack %d", len(p.stack))
	}
	if err := env.tt.Click("home笔记0"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "reopened", func() bool { return len(p.stack) == 1 && env.tt.HasText("关闭") })
	if err := env.tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if len(p.stack) != 0 || !env.tt.HasText("home笔记0") {
		t.Fatalf("✕ did not go back to the notes: stack %d", len(p.stack))
	}
}

// fakeVideoNotesPlugin serves the same notes as videos.
type fakeVideoNotesPlugin struct{ fakeNotePlugin }

func (f *fakeVideoNotesPlugin) BrowseCatalog(ctx context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	pg, err := f.fakeNotePlugin.BrowseCatalog(ctx, q)
	for i := range pg.Cards {
		pg.Cards[i].ContentKind = ""
	}
	return pg, err
}

func (f *fakeVideoNotesPlugin) Detail(_ context.Context, id string) (plugin.WorkDetail, error) {
	return plugin.WorkDetail{Card: plugin.CatalogCard{ID: id, Title: "视频笔记"}, Social: &plugin.NoteSocial{AuthorName: "作者小红"}}, nil
}

func (f *fakeVideoNotesPlugin) AllEpisodes(_ context.Context, id string) ([]plugin.EpisodeItem, error) {
	return []plugin.EpisodeItem{{ID: id, Number: 1, Title: "视频", Token: id}}, nil
}

func (f *fakeVideoNotesPlugin) ResolvePlayable(_ context.Context, token, _ string) (plugin.ResolvedStream, error) {
	return plugin.ResolvedStream{StreamURL: "https://cdn.example.com/" + token + ".mp4", URLKind: "mp4", EpisodeID: token, EpisodeToken: token}, nil
}

// Over a video note the wheel steps notes, as over an image note, and
// Alt+wheel turns the sound; the mouse's back button goes back to the notes.
func TestWaterfallVideoNoteWheelAndMouseBack(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	b, _ := plugin.BuiltinBundle("xhs")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeVideoNotesPlugin{}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	env.wait(t, "notes", func() bool { return env.tt.HasText("home笔记0") })
	if err := env.tt.Click("home笔记0"); err != nil {
		t.Fatal(err)
	}
	playing := func(i int) func() bool {
		return func() bool {
			return p.player != nil && len(p.stack) == 1 && p.player.card.ID == p.wf.seq.items[i].ID && env.tt.HasText("作者小红")
		}
	}
	env.wait(t, "video note", playing(0))

	vol := env.a.volume
	env.tt.Scroll(500, 500, 0, 120)
	env.wait(t, "wheel to the next note", playing(1))
	if env.a.volume != vol {
		t.Fatalf("the wheel changed the volume %v → %v", vol, env.a.volume)
	}

	env.tt.HoldModifiers(ui.Alt)
	env.tt.Scroll(500, 500, 0, -120)
	env.tt.HoldModifiers(0)
	env.tt.Frame()
	if !playing(1)() || env.a.volume == vol {
		t.Fatalf("Alt+wheel: note %s, volume %v → %v", p.player.card.ID, vol, env.a.volume)
	}

	env.tt.Key(0, ui.KeyBack)
	env.tt.Frame()
	if len(p.stack) != 0 || !env.tt.HasText("home笔记0") {
		t.Fatalf("mouse back left the video note open: stack %d", len(p.stack))
	}
}

// fakeCoverNotesPlugin is a screen of notes with real covers and avatars.
type fakeCoverNotesPlugin struct{ fakeNotePlugin }

func (f *fakeCoverNotesPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	var cards []plugin.CatalogCard
	for i := range 24 {
		cards = append(cards, plugin.CatalogCard{
			ID: fmt.Sprintf("n%d", i), Title: fmt.Sprintf("封面笔记%d", i), Actors: []string{"博主"}, ContentKind: plugin.ContentKindGallery,
			PosterURL: fmt.Sprintf("https://sns-webpic-qc.xhscdn.com/cover%d.jpg", i), AvatarURL: fmt.Sprintf("https://sns-avatar-qc.xhscdn.com/a%d.jpg", i),
			PosterAspect: 0.75,
		})
	}
	return plugin.BrowsePage{Cards: cards, Page: q.Page}, nil
}

// The covers of the notes shown stay loaded while a note is open, so going
// back shows them at once rather than loading each again.
func TestWaterfallKeepsCoversAcrossANote(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	b, _ := plugin.BuiltinBundle("xhs")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeCoverNotesPlugin{}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	cover, avatar, big := makeJPEG(480, 640), makeJPEG(96, 96), makeJPEG(1200, 1600)
	var mu sync.Mutex
	fetches := map[string]int{}
	p.img.fetch = func(u string) ([]byte, error) {
		mu.Lock()
		fetches[u]++
		mu.Unlock()
		switch {
		case strings.Contains(u, "/cover"):
			return cover, nil
		case strings.Contains(u, "avatar"):
			return avatar, nil
		}
		return big, nil
	}
	p.img.cacheDir = ""
	env.wait(t, "notes", func() bool { return env.tt.HasText("封面笔记0") })
	shown := func() (n int) {
		for k, pic := range p.img.m {
			if strings.Contains(k, "/cover") && pic.bmp != nil {
				n++
			}
		}
		return n
	}
	env.wait(t, "covers", func() bool { return shown() >= 12 })
	before := shown()

	if err := env.tt.Click("封面笔记0"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "note with its picture", func() bool {
		pic := p.img.m["@gallery:https://sns-webpic-qc.xhscdn.com/1.jpg"]
		return env.tt.HasText("好看") && pic != nil && pic.bmp != nil
	})
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()
	if got := shown(); got < before {
		t.Fatalf("covers loaded %d before the note, %d after", before, got)
	}
	mu.Lock()
	defer mu.Unlock()
	for u, n := range fetches {
		if n > 1 {
			t.Fatalf("%s fetched %d times", u, n)
		}
	}
}

// fakePeoplePlugin is a note whose title has an emoji and a topic, whose
// text mentions someone, by an author with a page.
type fakePeoplePlugin struct {
	fakeNotePlugin
	lists []string
}

func (f *fakePeoplePlugin) Detail(context.Context, string) (plugin.WorkDetail, error) {
	return plugin.WorkDetail{
		Card:        plugin.CatalogCard{ID: "n1", Title: "只想转行[微笑R]#医学生[话题]#", ContentKind: plugin.ContentKindGallery},
		Description: "@小威 送礼物 #露营[话题]#",
		Images:      []plugin.GalleryImage{{URL: "https://sns-webpic-qc.xhscdn.com/1.jpg"}},
		Social: &plugin.NoteSocial{AuthorID: "a1", AuthorToken: "TA=", AuthorName: "作者小红",
			AtUsers: []plugin.NoteUser{{ID: "w1", Name: "小威", Token: "TW="}}},
	}, nil
}

func (f *fakePeoplePlugin) BrowseCatalog(ctx context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	if l := q.Filters["list"]; l != "" {
		f.mu.Lock()
		f.lists = append(f.lists, l)
		f.mu.Unlock()
		return plugin.BrowsePage{Cards: []plugin.CatalogCard{{ID: "u-" + l, Title: "主页笔记[微笑R]", Actors: []string{"作者" + l[5:7]}, AuthorID: "z" + l[5:7], ContentKind: plugin.ContentKindGallery}}, Page: q.Page}, nil
	}
	return f.fakeNotePlugin.BrowseCatalog(ctx, q)
}

func (f *fakePeoplePlugin) UserProfile(_ context.Context, id string) (plugin.UserProfile, error) {
	return plugin.UserProfile{ID: id, Name: "主页" + id, RedID: "R" + id, Location: "广东", Desc: "简介", Follows: 1590, Fans: 166, Liked: 1396}, nil
}

// A title shows its emoji and topic as the site does; a mention, the
// author's name and a topic are pressed: the first two open those people's
// pages, with their head and notes, and 返回 comes back to the note; the
// topic searches.
func TestWaterfallPeopleAndLinks(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	b, _ := plugin.BuiltinBundle("xhs")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakePeoplePlugin{}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	env.wait(t, "notes", func() bool { return env.tt.HasText("home笔记0") })
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "n1", Title: "只想转行", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "note", func() bool { return env.tt.HasText("作者小红") && env.tt.HasText("@小威") && p.wf.emojis != nil })
	env.tt.Frame()
	if !env.tt.HasText("#医学生") || !env.tt.HasText("#露营") {
		t.Fatalf("topics not shown as links: %q", env.tt.Texts())
	}
	if p.img.m["https://picasso-static.xiaohongshu.com/fe-platform/smile.png"] == nil {
		t.Fatal("the title's emoji was not drawn as its picture")
	}
	for _, s := range env.tt.Texts() {
		if strings.Contains(s, "[话题]") && !strings.Contains(s, "[微笑R]") {
			t.Fatalf("topic markup shown raw: %q", s)
		}
	}

	open := func(what, who, want string) {
		t.Helper()
		if err := env.tt.Click(what); err != nil {
			t.Fatal(err)
		}
		env.wait(t, who+"'s page", func() bool {
			top := p.top()
			return top != nil && top.user != nil && top.user.who.ID == who && len(top.search.items) > 0 && env.tt.HasText("主页"+who) && env.tt.HasText("R"+who)
		})
		for _, s := range []string{"简介", "1590", "166", "1396", "获赞与收藏", "笔记"} {
			if !env.tt.HasText(s) {
				t.Fatalf("%s's page misses %q: %q", who, s, env.tt.Texts())
			}
		}
		if p.top().search.items[0].ID != "u-"+want {
			t.Fatalf("%s's notes = %+v", who, p.top().search.items)
		}
		env.tt.Key(0, ui.KeyEscape)
		env.tt.Frame()
		if top := p.top(); top == nil || top.gallery == nil {
			t.Fatalf("返回 from %s's page did not come back to the note", who)
		}
	}
	open("@小威", "w1", "user:w1:TW=")
	open("作者小红", "a1", "user:a1:TA=")

	// A card's author opens their page, not the note.
	if err := env.tt.Click("@小威"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "w1's notes", func() bool { return env.tt.HasText("作者w1") })
	if err := env.tt.Click("作者w1"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "the card author's page", func() bool {
		top := p.top()
		return top != nil && top.user != nil && top.user.who.ID == "zw1"
	})
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()

	if err := env.tt.Click("#露营"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if top := p.top(); top == nil || top.kind != pluginPageSearch || top.query != "露营" {
		t.Fatalf("topic did not search: %+v", top)
	}
}

// 发现 in the dock and the 推荐 tab, pressed again while they show, load the
// feed afresh from its first page, back at the top.
func TestWaterfallPressedAgainRefreshes(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	b, _ := plugin.BuiltinBundle("xhs")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeNotesPlugin{}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(minWinW, minWinH) // small enough for the feed to scroll
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	env.wait(t, "notes", func() bool { return env.tt.HasText("home笔记0") })
	firstPages := func() int {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		n := 0
		for _, q := range fake.queries {
			if q == "explore/home/1" {
				n++
			}
		}
		return n
	}
	ch, _ := p.waterfallChannel()
	for i, press := range []func(){
		func() { env.a.pluginWaterfallSelect(p, ch.ID) }, // the dock's 发现
		func() {
			if p.wf.scroll.Y < 200 {
				t.Fatalf("the feed does not scroll: at %v", p.wf.scroll.Y)
			}
			p.wf.scroll.Y -= 60 // scrolled up a little, the tabs come back (#1302)
			env.tt.Frame()
			env.tt.Frame()
			if err := env.tt.Click("推荐"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		p.wf.scroll.Y = 500
		env.tt.Frame()
		env.tt.Frame()
		press()
		env.wait(t, "refreshed", func() bool { return firstPages() == i+2 && env.tt.HasText("home笔记0") })
		if p.wf.scroll.Y != 0 {
			t.Fatalf("press %d left the feed scrolled to %v", i, p.wf.scroll.Y)
		}
	}
}

// fakeManyCommentsPlugin's note has three pages of comments.
type fakeManyCommentsPlugin struct {
	fakeNotePlugin
	cursors []string
}

func (f *fakeManyCommentsPlugin) Comments(_ context.Context, _, cursor, _, _ string) (plugin.CommentsPage, error) {
	f.mu.Lock()
	f.cursors = append(f.cursors, cursor)
	f.mu.Unlock()
	page := len(cursor) // "", "p", "pp"
	var items []plugin.CommentItem
	for i := range 12 {
		items = append(items, plugin.CommentItem{ID: fmt.Sprintf("c%d-%d", page, i), Author: "路人", Text: fmt.Sprintf("第%d页评论%d", page+1, i)})
	}
	return plugin.CommentsPage{Comments: items, Cursor: cursor + "p", HasMore: page < 2}, nil
}

// Scrolled to the end of a note's comments, the next page comes without a
// press, as on the site.
func TestWaterfallNoteCommentsLoadAsTheyScroll(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	b, _ := plugin.BuiltinBundle("xhs")
	var m plugin.Manifest
	if err := json.Unmarshal(b.ManifestJSON, &m); err != nil {
		t.Fatal(err)
	}
	fake := &fakeManyCommentsPlugin{}
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	env.tt.SetSize(1600, 1000)
	env.a.switchMode(pluginMode("xhs"))
	p := env.a.activePlugin()
	env.wait(t, "notes", func() bool { return env.tt.HasText("home笔记0") })
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "n1", Title: "不敢细想", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "first page", func() bool { return env.tt.HasText("第1页评论0") })
	at, _ := env.tt.Find("第1页评论0")
	env.wait(t, "all pages as it scrolls", func() bool {
		env.tt.Scroll(at.X+20, at.Y, 0, 400)
		env.tt.Advance(400 * time.Millisecond) // the end shown long enough to ask
		return env.tt.HasText("第3页评论11")
	})
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if got := fmt.Sprint(fake.cursors); got != "[ p pp]" {
		t.Fatalf("comment pages asked = %s", got)
	}
}
