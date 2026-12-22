package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/plugin"
)

type fakeTimelinePlugin struct {
	emptyPluginInstance
	mu           sync.Mutex
	signedIn     bool
	nickname     string
	userID       string
	avatar       string
	queries      []plugin.BrowseQuery
	cardsByKey   map[string][]plugin.CatalogCard
	details      map[string]plugin.WorkDetail
	comments     map[string]plugin.CommentsPage
	replyPages   map[string]plugin.CommentsPage
	profiles     map[string]plugin.UserProfile
	interacts    []string
	interactErr  error
	posted       []plugin.CommentPostInput
	videoLines   []plugin.LineOption
	translations map[string]plugin.PostTranslation
	transCalls   []string
}

func newFakeTimelineManifest() plugin.Manifest {
	return plugin.Manifest{
		ID:          "twitter",
		Name:        "MyTwitter",
		Label:       "推特",
		Version:     "0.1.0",
		AccentColor: "#1D9BF0",
		Layout:      plugin.LayoutTimeline,
		Capabilities: []string{
			plugin.CapHome,
			plugin.CapCatalog,
			plugin.CapDetail,
			plugin.CapSearch,
			plugin.CapCookieAuth,
			plugin.CapComments,
			plugin.CapCommentPost,
			plugin.CapInteract,
		},
		Channels: []plugin.ChannelSpec{
			{
				ID: "home", Title: "主页", Kind: "grid",
				Filters: []plugin.FilterGroup{{
					Key: "category", Label: "频道",
					Options: []plugin.FilterOption{
						{Value: "home", Label: "为你推荐"},
						{Value: "following", Label: "正在关注"},
					},
				}},
			},
			{
				ID: "explore", Title: "探索", Kind: "grid",
				Filters: []plugin.FilterGroup{{
					Key: "category", Label: "频道",
					Options: []plugin.FilterOption{
						{Value: "trending", Label: "热门"},
						{Value: "AI", Label: "AI"},
						{Value: "Technology", Label: "科技"},
					},
				}},
			},
			{ID: "video", Title: "视频", Kind: "short_feed"},
		},
	}
}

func (f *fakeTimelinePlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.signedIn {
		return plugin.AuthInfo{
			SignedIn: true,
			Nickname: pluginFirstNonEmpty(f.nickname, "Tester"),
			UserID:   pluginFirstNonEmpty(f.userID, "tester"),
			Avatar:   f.avatar,
		}, nil
	}
	return plugin.AuthInfo{IsGuest: true}, nil
}

func (f *fakeTimelinePlugin) Channels(context.Context) ([]plugin.ChannelSpec, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	specs := slicesClone(f.M.Channels)
	if f.signedIn {
		specs = append(specs,
			plugin.ChannelSpec{ID: "bookmarks", Title: "书签", Kind: "grid"},
			plugin.ChannelSpec{
				ID: "me", Title: "个人资料", Kind: "grid",
				Filters: []plugin.FilterGroup{{
					Key: "category", Label: "栏目",
					Options: []plugin.FilterOption{
						{Value: "posts", Label: "帖子"},
						{Value: "replies", Label: "回复"},
						{Value: "media", Label: "媒体"},
						{Value: "likes", Label: "喜欢"},
					},
				}},
			},
		)
	}
	return specs, nil
}

func (f *fakeTimelinePlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, q)
	keys := []string{}
	if list := q.Filters["list"]; list != "" {
		keys = append(keys, "list:"+list)
	}
	if q.Query != "" {
		keys = append(keys, "search:"+q.Query+":"+q.Sort, "search:"+q.Query)
	}
	if cat := q.Filters["category"]; cat != "" {
		keys = append(keys, q.Kind+":"+cat)
	}
	keys = append(keys, q.Kind, "default")
	for _, k := range keys {
		if cards, ok := f.cardsByKey[k]; ok {
			return plugin.BrowsePage{Cards: append([]plugin.CatalogCard(nil), cards...), Page: q.Page}, nil
		}
	}
	return plugin.BrowsePage{Page: q.Page}, nil
}

func (f *fakeTimelinePlugin) Detail(_ context.Context, id string) (plugin.WorkDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d, ok := f.details[id]; ok {
		return d, nil
	}
	return plugin.WorkDetail{}, nil
}

func (f *fakeTimelinePlugin) Episodes(_ context.Context, id string, offset, limit int) (plugin.EpisodePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.videoLines) == 0 {
		return plugin.EpisodePage{}, nil
	}
	return plugin.EpisodePage{
		Episodes:   []plugin.EpisodeItem{{ID: id, Number: 1, Title: "正片", Token: id}},
		Offset:     offset,
		Limit:      limit,
		TotalCount: 1,
	}, nil
}

func (f *fakeTimelinePlugin) ResolveEpisode(_ context.Context, token string) (plugin.EpisodeResolve, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return plugin.EpisodeResolve{
		EpisodeID:    token,
		EpisodeToken: token,
		Lines:        append([]plugin.LineOption(nil), f.videoLines...),
	}, nil
}

func (f *fakeTimelinePlugin) ResolvePlayable(_ context.Context, token, _ string) (plugin.ResolvedStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.videoLines) == 0 {
		return plugin.ResolvedStream{}, nil
	}
	return plugin.ResolvedStream{
		StreamURL:    f.videoLines[0].URL,
		URLKind:      f.videoLines[0].URLKind,
		ProviderID:   f.videoLines[0].ProviderID,
		Label:        f.videoLines[0].Label,
		EpisodeID:    token,
		EpisodeToken: token,
		Lines:        append([]plugin.LineOption(nil), f.videoLines...),
	}, nil
}

func (f *fakeTimelinePlugin) Comments(_ context.Context, workID, _ string, rootCommentID, _ string) (plugin.CommentsPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if rootCommentID != "" {
		if pg, ok := f.replyPages[rootCommentID]; ok {
			return pg, nil
		}
		return plugin.CommentsPage{RootID: rootCommentID}, nil
	}
	if pg, ok := f.comments[workID]; ok {
		return pg, nil
	}
	return plugin.CommentsPage{}, nil
}

func (f *fakeTimelinePlugin) PostComment(_ context.Context, in plugin.CommentPostInput) (plugin.CommentItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posted = append(f.posted, in)
	return plugin.CommentItem{
		ID:       fmt.Sprintf("new-%d", len(f.posted)),
		Author:   pluginFirstNonEmpty(f.nickname, "Tester"),
		AuthorID: pluginFirstNonEmpty(f.userID, "tester"),
		Text:     in.Text,
		TimeText: "刚刚",
	}, nil
}

func (f *fakeTimelinePlugin) Interact(_ context.Context, workID, action string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.interacts = append(f.interacts, fmt.Sprintf("%s/%s/%v", workID, action, on))
	if f.interactErr != nil {
		return f.interactErr
	}
	return nil
}

func (f *fakeTimelinePlugin) UserProfile(_ context.Context, id string) (plugin.UserProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if prof, ok := f.profiles[id]; ok {
		return prof, nil
	}
	return plugin.UserProfile{ID: id, Name: id}, nil
}

func (f *fakeTimelinePlugin) Translate(_ context.Context, targetID, destLang string) (plugin.PostTranslation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transCalls = append(f.transCalls, targetID+"->"+destLang)
	if tr, ok := f.translations[targetID]; ok {
		return tr, nil
	}
	return plugin.PostTranslation{}, fmt.Errorf("no translation for %s", targetID)
}

func registerFakeTimelineTwitter(t *testing.T, a *app, fake *fakeTimelinePlugin) {
	t.Helper()
	m := newFakeTimelineManifest()
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
}

func TestTimelineShellResponsiveTrendsAndPostComposer(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:           "t1",
					Title:        "For You headline",
					Description:  "Welcome to the real x.com timeline layout.",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"OpenAI"},
					AuthorID:     "OpenAI",
					AuthorHandle: "@OpenAI",
					TimeText:     "2小时前",
					Social:       &plugin.NoteSocial{Likes: 1200, Comments: 45, Shares: 300, Views: 54000},
				},
			},
			"explore:AI": {
				{
					ID:          "t-ai",
					Title:       "AI trend post",
					Description: "Latest AI breakthrough on Explore tab.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"DeepMind"},
					AuthorID:    "DeepMind",
				},
			},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)

	// 1. Wide 1280x860 shows 3-column shell: dock + 600px timeline + right sidebar.
	env.tt.SetSize(1280, 860)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.wait(t, "timeline loaded", func() bool {
		return env.tt.HasText("Welcome to the real x.com timeline layout.")
	})
	for _, want := range []string{"主页", "探索", "视频", "为你推荐", "正在关注", "有什么新鲜事", "登录 X", "AI · 科技热门", "@OpenAI"} {
		if !env.tt.HasText(want) {
			t.Fatalf("1280x860 wide shell missing %q: %q", want, env.tt.Texts())
		}
	}

	// 2. Clicking a trend item in right sidebar switches to explore:AI.
	if err := env.tt.Click("AI · 科技热门"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "explore AI loaded", func() bool {
		return env.tt.HasText("Latest AI breakthrough on Explore tab.")
	})

	// 3. Narrower 760x860 hides the right sidebar while keeping the center timeline intact.
	env.tt.SetSize(760, 860)
	env.tt.Frame()
	if env.tt.HasText("有什么新鲜事") {
		t.Fatalf("760x860 medium layout should hide right sidebar, got: %q", env.tt.Texts())
	}
	if !env.tt.HasText("Latest AI breakthrough on Explore tab.") {
		t.Fatalf("760x860 medium layout lost center timeline content: %q", env.tt.Texts())
	}

	// 4. Signed in on wide screen: sign-in card disappears, 书签 joins dock, Home composer posts!
	env.tt.SetSize(1280, 860)
	fake.mu.Lock()
	fake.signedIn = true
	fake.mu.Unlock()
	env.a.pluginRefreshAuthFor(p)
	env.wait(t, "signed in bookmarks channel", func() bool {
		return p.authInfo.SignedIn && env.tt.HasText("书签")
	})
	if env.tt.HasText("登录 X") {
		t.Fatalf("signed-in sidebar should hide sign-in card: %q", env.tt.Texts())
	}
	env.a.pluginWaterfallSelect(p, "home")
	env.tt.Frame()
	p.tl.composerDraft = "Shipping x.com desktop shell today!"
	env.tt.Frame()
	if err := env.tt.Click("发帖"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "posted tweet prepended", func() bool {
		return env.tt.HasText("Shipping x.com desktop shell today!")
	})
	fake.mu.Lock()
	if len(fake.posted) != 1 || fake.posted[0].WorkID != "" || fake.posted[0].Text != "Shipping x.com desktop shell today!" {
		t.Fatalf("posted = %+v", fake.posted)
	}
	fake.mu.Unlock()
}

func TestTimelineTweetRowMediaQuoteAndInteractions(t *testing.T) {
	origCopy := copyText
	var copied string
	copyText = func(s string) error {
		copied = s
		return nil
	}
	t.Cleanup(func() { copyText = origCopy })

	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		signedIn: true,
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:           "1900000000000000001",
					Title:        "Photo & quote post",
					Description:  "Check out #AI updates with @OpenAI right now!",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"Sam Altman"},
					AuthorID:     "sama",
					AuthorHandle: "@sama",
					TimeText:     "1小时前",
					Media: []plugin.GalleryImage{
						{URL: "https://pbs.twimg.com/media/img1?format=jpg&name=large"},
						{URL: "https://pbs.twimg.com/media/img2?format=jpg&name=large"},
						{URL: "https://pbs.twimg.com/media/img3?format=jpg&name=large"},
						{URL: "https://pbs.twimg.com/media/img4?format=jpg&name=large"},
					},
					Quoted: &plugin.QuotedPost{
						ID:           "1900000000000000099",
						AuthorID:     "OpenAI",
						AuthorName:   "OpenAI",
						AuthorHandle: "@OpenAI",
						TimeText:     "3小时前",
						Text:         "Quoted announcement text.",
					},
					Social: &plugin.NoteSocial{
						AuthorID:     "sama",
						AuthorName:   "Sam Altman",
						AuthorHandle: "@sama",
						Likes:        10,
						Shares:       4,
						Comments:     2,
						Collects:     1,
						Views:        9800,
					},
				},
				{
					ID:           "1900000000000000002",
					Title:        "Looping GIF tweet",
					Description:  "Cool animation clip",
					Playable:     true,
					Remarks:      "GIF",
					Actors:       []string{"Demo"},
					AuthorID:     "demo",
					AuthorHandle: "@demo",
				},
			},
		},
		details: map[string]plugin.WorkDetail{
			"1900000000000000099": {
				Card: plugin.CatalogCard{
					ID:          "1900000000000000099",
					Title:       "Quoted announcement text.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"OpenAI"},
				},
				Description: "Quoted announcement text.",
				Social:      &plugin.NoteSocial{AuthorName: "OpenAI", AuthorHandle: "@OpenAI", Views: 12000},
			},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 1200)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.wait(t, "tweets rendered", func() bool {
		return env.tt.HasText("Quoted announcement text.") && env.tt.HasText("GIF")
	})

	// 1. Optimistic Like, Repost, Bookmark toggles sync state and invoke plugin.Interact.
	if err := env.tt.Click("赞"); err != nil {
		t.Fatal(err)
	}
	if err := env.tt.Click("转发"); err != nil {
		t.Fatal(err)
	}
	if err := env.tt.Click("书签"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "interactions recorded", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.interacts) == 3
	})
	st := p.wf.notes["1900000000000000001"]
	if st == nil || !st.social.Liked || st.social.Likes != 11 || !st.social.Reposted || st.social.Shares != 5 || !st.social.Collected || st.social.Collects != 2 {
		t.Fatalf("unexpected optimistic state: %+v", st)
	}

	// 2. Share copies tweet URL and shows toast.
	if err := env.tt.Click("分享"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if copied != "https://x.com/sama/status/1900000000000000001" {
		t.Fatalf("copied URL = %q", copied)
	}

	// 3. Clicking a photo in the 4-photo grid opens lightbox with ?name=orig.
	if err := env.tt.Click("查看图片"); err != nil {
		t.Fatal(err)
	}
	if !env.a.picViewer.open || len(env.a.picViewer.pics) != 4 {
		t.Fatalf("picViewer = open:%v count:%d", env.a.picViewer.open, len(env.a.picViewer.pics))
	}
	if !strings.Contains(env.a.picViewer.pics[0].Origin, "name=orig") {
		t.Fatalf("expected lightbox origin upgraded to name=orig, got %q", env.a.picViewer.pics[0].Origin)
	}
	env.a.picViewer.open = false
	env.tt.Frame()

	// 4. Clicking the Quote-Tweet card opens the quoted tweet detail.
	if err := env.tt.Click("Quoted announcement text."); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "quoted detail opened", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageGallery && top.gallery != nil && top.gallery.card.ID == "1900000000000000099"
	})
	if !env.tt.HasText("帖子") {
		t.Fatalf("detail header missing 帖子: %q", env.tt.Texts())
	}
}

func TestTimelineDetailRepliesAndProfileMediaTab(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		signedIn: true,
		cardsByKey: map[string][]plugin.CatalogCard{
			"list:user:openai:4398626122": {
				{
					ID:          "u-post-1",
					Title:       "All posts tab item",
					Description: "Text announcement on OpenAI profile.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"OpenAI"},
					AuthorID:    "openai",
				},
			},
			"list:user_media:openai:4398626122": {
				{
					ID:          "u-media-1",
					Title:       "Media tab item",
					Description: "Demo video posted on media tab.",
					Playable:    true,
					Remarks:     "00:42",
					Actors:      []string{"OpenAI"},
					AuthorID:    "openai",
				},
			},
			"search:golang:Top": {
				{
					ID:          "s-top",
					Title:       "Top Go result",
					Description: "Top ranked golang post.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Go"},
				},
			},
			"search:golang:Latest": {
				{
					ID:          "s-latest",
					Title:       "Latest Go result",
					Description: "Fresh latest golang post.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Go"},
				},
			},
		},
		details: map[string]plugin.WorkDetail{
			"t-detail": {
				Card: plugin.CatalogCard{
					ID:           "t-detail",
					Title:        "Focal thread tweet",
					Description:  "Full focal tweet body with #GoLang tag.",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"OpenAI"},
					AuthorID:     "openai",
					AuthorToken:  "4398626122",
					AuthorHandle: "@OpenAI",
				},
				Description: "Full focal tweet body with #GoLang tag.",
				Social: &plugin.NoteSocial{
					AuthorID:     "openai",
					AuthorToken:  "4398626122",
					AuthorName:   "OpenAI",
					AuthorHandle: "@OpenAI",
					TimeText:     "2026-12-20",
					Views:        42000,
					Likes:        88,
				},
			},
		},
		comments: map[string]plugin.CommentsPage{
			"t-detail": {
				Comments: []plugin.CommentItem{
					{
						ID:       "r-root",
						Author:   "Alice",
						AuthorID: "alice",
						Text:     "Root thread reply here",
						TimeText: "10分钟前",
						IsAuthor: true,
						Replies: []plugin.CommentReplyItem{
							{
								CommentItem: plugin.CommentItem{
									ID:       "r-sub-1",
									Author:   "Bob",
									AuthorID: "bob",
									Text:     "Chained sub-reply underneath",
									TimeText: "5分钟前",
								},
								ReplyTo: "@alice",
							},
						},
						ReplyCursor:  "cur2",
						ReplyHasMore: true,
					},
				},
			},
		},
		replyPages: map[string]plugin.CommentsPage{
			"r-root": {
				RootID: "r-root",
				Replies: []plugin.CommentReplyItem{
					{
						CommentItem: plugin.CommentItem{
							ID:       "r-sub-2",
							Author:   "Carol",
							AuthorID: "carol",
							Text:     "Expanded second sub-reply",
						},
						ReplyTo: "@alice",
					},
				},
			},
		},
		profiles: map[string]plugin.UserProfile{
			"openai": {
				ID:       "openai",
				Name:     "OpenAI",
				Banner:   "https://pbs.twimg.com/profile_banners/4398626122/1",
				RedID:    "@OpenAI",
				Location: "San Francisco",
				Desc:     "Creating safe AGI.",
				Follows:  4,
				Fans:     5714000,
				Posts:    2332,
			},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 1200)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.tt.Frame()

	// 1. Thread detail shows focal post, inline reply composer, threaded sub-replies, and expand button.
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "t-detail", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "detail and comments loaded", func() bool {
		return env.tt.HasText("Full focal tweet body with #GoLang tag.") &&
			env.tt.HasText("Root thread reply here") &&
			env.tt.HasText("Chained sub-reply underneath")
	})
	for _, want := range []string{"帖子", "查看", "展开更多回复"} {
		if !env.tt.HasText(want) {
			t.Fatalf("detail missing %q: %q", want, env.tt.Texts())
		}
	}

	// Expanding sub-replies loads the next reply page.
	if err := env.tt.Click("展开更多回复"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "expanded sub-reply loaded", func() bool {
		return env.tt.HasText("Expanded second sub-reply")
	})

	// Posting a reply through the inline composer prepends it.
	cm := p.top().gallery.comments
	cm.draft = "Great update!"
	env.tt.Frame()
	if err := env.tt.Click("发送回复"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "inline reply posted", func() bool {
		return env.tt.HasText("Great update!")
	})

	// 2. Profile view shows banner/identity/counts and switches 帖子 -> 媒体 (user: -> user_media:).
	env.a.pluginOpenUser(p, plugin.NoteUser{ID: "openai", Name: "OpenAI", Token: "4398626122"})
	env.wait(t, "profile posts loaded", func() bool {
		return env.tt.HasText("Creating safe AGI.") && env.tt.HasText("Text announcement on OpenAI profile.")
	})
	for _, want := range []string{"@OpenAI", "San Francisco", "正在关注", "关注者", "帖子", "媒体"} {
		if !env.tt.HasText(want) {
			t.Fatalf("profile missing %q: %q", want, env.tt.Texts())
		}
	}
	if err := env.tt.Click("媒体"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "profile media tab loaded", func() bool {
		return env.tt.HasText("Demo video posted on media tab.")
	})
	if !strings.HasPrefix(p.top().list, "user_media:") {
		t.Fatalf("expected user_media: list after clicking 媒体, got %q", p.top().list)
	}

	// 3. Search view switches 热门 -> 最新 (Sort: "Latest").
	env.a.pluginSearchFor(p, "golang")
	env.wait(t, "search Top loaded", func() bool {
		return env.tt.HasText("Top ranked golang post.")
	})
	if err := env.tt.Click("最新"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "search Latest loaded", func() bool {
		return env.tt.HasText("Fresh latest golang post.")
	})
}

func TestTimelineVideoDetailInlineStage(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		signedIn: true,
		details: map[string]plugin.WorkDetail{
			"vid-1": {
				Card: plugin.CatalogCard{
					ID:           "vid-1",
					Title:        "Inline video tweet",
					Description:  "Watch this native inline video inside the x.com thread.",
					Playable:     true,
					PosterAspect: 16.0 / 9.0,
					Actors:       []string{"Demo"},
					AuthorID:     "demo",
					AuthorHandle: "@demo",
				},
				Description: "Watch this native inline video inside the x.com thread.",
				Social: &plugin.NoteSocial{
					AuthorID:     "demo",
					AuthorName:   "Demo",
					AuthorHandle: "@demo",
					TimeText:     "1小时前",
					Views:        12345,
					Likes:        99,
				},
			},
		},
		videoLines: []plugin.LineOption{
			{ID: "mp4-720", ProviderID: "mp4-720", Label: "720p MP4", URL: "http://127.0.0.1:1/v720.mp4", URLKind: "mp4"},
			{ID: "mp4-480", ProviderID: "mp4-480", Label: "480p MP4", URL: "http://127.0.0.1:1/v480.mp4", URLKind: "mp4"},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 1000)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.tt.Frame()

	env.a.pluginOpenCardFor(p, plugin.CatalogCard{
		ID:           "vid-1",
		Title:        "Inline video tweet",
		Playable:     true,
		PosterAspect: 16.0 / 9.0,
	})
	env.wait(t, "video detail rendered", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPagePlayer &&
			env.tt.HasText("Watch this native inline video inside the x.com thread.") &&
			env.tt.HasText("720p MP4")
	})
	for _, want := range []string{"帖子", "@demo", "查看", "720p MP4", "480p MP4"} {
		if !env.tt.HasText(want) {
			t.Fatalf("video thread detail missing %q: %q", want, env.tt.Texts())
		}
	}
}

func TestTimelineCoordinateClickOpensDetailCommentsAndChildrenWin(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		signedIn: true,
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:           "tw-click-1",
					Title:        "Click body opens comments",
					Description:  "点击正文测试内容，点击这里应打开评论区 #Golang",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"Alice"},
					AuthorID:     "alice",
					AuthorHandle: "@alice",
					TimeText:     "5分钟前",
					Social: &plugin.NoteSocial{
						AuthorID:     "alice",
						AuthorName:   "Alice",
						AuthorHandle: "@alice",
						Likes:        12,
						Comments:     2,
					},
				},
			},
			"search:#Golang:Top": {
				{
					ID:          "tw-hash-res",
					Title:       "Hashtag search hit",
					Description: "Golang hashtag search result post.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Gopher"},
				},
			},
		},
		details: map[string]plugin.WorkDetail{
			"tw-click-1": {
				Card: plugin.CatalogCard{
					ID:           "tw-click-1",
					Title:        "Click body opens comments",
					Description:  "点击正文测试内容，点击这里应打开评论区 #Golang",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"Alice"},
					AuthorID:     "alice",
					AuthorHandle: "@alice",
				},
				Description: "点击正文测试内容，点击这里应打开评论区 #Golang",
				Social:      &plugin.NoteSocial{AuthorID: "alice", AuthorName: "Alice", AuthorHandle: "@alice", Likes: 12, Comments: 2},
			},
			"reply-drill-1": {
				Card: plugin.CatalogCard{
					ID:          "reply-drill-1",
					Title:       "First comment reply body",
					Description: "这是一条可以点击进入子评论详情的回复",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Bob"},
					AuthorID:    "bob",
				},
				Description: "这是一条可以点击进入子评论详情的回复",
				Social:      &plugin.NoteSocial{AuthorID: "bob", AuthorName: "Bob", AuthorHandle: "@bob"},
			},
		},
		comments: map[string]plugin.CommentsPage{
			"tw-click-1": {
				Comments: []plugin.CommentItem{
					{
						ID:       "reply-drill-1",
						Author:   "Bob",
						AuthorID: "bob",
						Text:     "这是一条可以点击进入子评论详情的回复",
						TimeText: "2分钟前",
					},
				},
			},
			"reply-drill-1": {
				Comments: []plugin.CommentItem{
					{
						ID:       "sub-comment-9",
						Author:   "Carol",
						AuthorID: "carol",
						Text:     "嵌套回复下的二级评论已加载",
					},
				},
			},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 960)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.wait(t, "timeline post rendered", func() bool {
		return env.tt.HasText("点击正文测试内容")
	})

	// 1. Coordinate-clicking 赞 triggers ONLY like and does NOT open detail.
	likeRect, ok := env.tt.Find("赞")
	if !ok {
		t.Fatalf("could not locate 赞 button: %q", env.tt.Texts())
	}
	env.tt.ClickAt(likeRect.X+likeRect.W/2, likeRect.Y+likeRect.H/2)
	env.tt.Frame()
	if p.top() != nil {
		t.Fatalf("clicking 赞 should not open detail, got stack top kind=%v", p.top().kind)
	}
	env.wait(t, "like interaction recorded", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return len(fake.interacts) == 1 && fake.interacts[0] == "tw-click-1/like/true"
	})

	// 2. Coordinate-clicking #Golang hashtag triggers ONLY search and does NOT open detail.
	hashRect, ok := env.tt.Find("#Golang")
	if !ok {
		t.Fatalf("could not locate #Golang link: %q", env.tt.Texts())
	}
	env.tt.ClickAt(hashRect.X+hashRect.W/2, hashRect.Y+hashRect.H/2)
	env.wait(t, "hashtag search opened", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageSearch && env.tt.HasText("Golang hashtag search result post.")
	})
	env.a.pluginPopFor(p)
	env.tt.Frame()

	// 3. Coordinate-clicking the post's body text opens ← 帖子 detail AND loads its comments!
	bodyRect, ok := env.tt.Find("点击正文测试内容，点击这里应打开评论区 #Golang")
	if !ok {
		t.Fatalf("could not locate post body rect: %q", env.tt.Texts())
	}
	env.tt.ClickAt(bodyRect.X+10, bodyRect.Y+6)
	env.wait(t, "detail and comments opened from body click", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageGallery &&
			top.gallery != nil && top.gallery.card.ID == "tw-click-1" &&
			top.gallery.comments != nil && len(top.gallery.comments.items) == 1 &&
			env.tt.HasText("帖子") &&
			env.tt.HasText("这是一条可以点击进入子评论详情的回复")
	})

	// 4. Coordinate-clicking a reply row's body text drills into that reply's own ← 帖子 detail.
	replyRect, ok := env.tt.Find("这是一条可以点击进入子评论详情的回复")
	if !ok {
		t.Fatalf("could not locate reply body rect: %q", env.tt.Texts())
	}
	env.tt.ClickAt(replyRect.X+10, replyRect.Y+6)
	env.wait(t, "reply detail and nested comments opened", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageGallery &&
			top.gallery != nil && top.gallery.card.ID == "reply-drill-1" &&
			env.tt.HasText("嵌套回复下的二级评论已加载")
	})
}

func TestTimelineNativeAutoTranslationAndOnDemandFallback(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		signedIn: true,
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:           "tr-post-1",
					Title:        "We just shipped native translation on X.",
					Description:  "We just shipped native translation on X.",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"OpenAI"},
					AuthorID:     "openai",
					AuthorHandle: "@OpenAI",
					TimeText:     "1小时前",
					Translation: &plugin.PostTranslation{
						Text:       "我们刚刚在 X 上发布了原生翻译功能。",
						SourceLang: "en",
						Provider:   "Grok",
					},
					Quoted: &plugin.QuotedPost{
						ID:           "tr-quote-1",
						AuthorID:     "xai",
						AuthorName:   "xAI",
						AuthorHandle: "@xai",
						Text:         "Grok translation now runs inline everywhere.",
						Translation: &plugin.PostTranslation{
							Text:       "Grok 翻译现已全面内联运行。",
							SourceLang: "en",
							Provider:   "Grok",
						},
					},
				},
				{
					ID:           "tr-post-ondemand",
					Title:        "Hello world from Mars orbital station!",
					Description:  "Hello world from Mars orbital station!",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"NASA"},
					AuthorID:     "nasa",
					AuthorHandle: "@NASA",
					TimeText:     "3小时前",
					Translatable: true,
				},
			},
			"list:user:openai:": {},
		},
		details: map[string]plugin.WorkDetail{
			"tr-post-1": {
				Card: plugin.CatalogCard{
					ID:           "tr-post-1",
					Title:        "We just shipped native translation on X.",
					Description:  "We just shipped native translation on X.",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"OpenAI"},
					AuthorID:     "openai",
					AuthorHandle: "@OpenAI",
				},
				Description: "We just shipped native translation on X.",
				Translation: &plugin.PostTranslation{
					Text:       "我们刚刚在 X 上发布了原生翻译功能。",
					SourceLang: "en",
					Provider:   "Grok",
				},
				Social: &plugin.NoteSocial{
					AuthorID:     "openai",
					AuthorName:   "OpenAI",
					AuthorHandle: "@OpenAI",
				},
			},
		},
		comments: map[string]plugin.CommentsPage{
			"tr-post-1": {
				Comments: []plugin.CommentItem{
					{
						ID:       "tr-cm-1",
						Author:   "Alice",
						AuthorID: "alice",
						Text:     "This auto translation feels instant!",
						Translation: &plugin.PostTranslation{
							Text:       "这个自动翻译感觉瞬时完成！",
							SourceLang: "en",
							Provider:   "Grok",
						},
					},
				},
			},
		},
		profiles: map[string]plugin.UserProfile{
			"openai": {
				ID:    "openai",
				Name:  "OpenAI",
				RedID: "@OpenAI",
				Desc:  "Creating safe AGI that benefits all of humanity.",
				BioTranslation: &plugin.PostTranslation{
					Text:       "打造造福全人类的安全通用人工智能。",
					SourceLang: "en",
					Provider:   "Grok",
				},
			},
		},
		translations: map[string]plugin.PostTranslation{
			"tr-post-ondemand": {
				Text:       "来自火星轨道站的问候！",
				SourceLang: "en",
				Provider:   "Grok",
			},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 1200)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()

	// 1. Pre-attached Grok translations render automatically by default on post & nested quote.
	env.wait(t, "auto-translated post and quote rendered", func() bool {
		return env.tt.HasText("我们刚刚在 X 上发布了原生翻译功能。") &&
			env.tt.HasText("Grok 翻译现已全面内联运行。")
	})
	for _, want := range []string{"由 Grok 翻译自英语", "显示原文", "自动翻译", "已开启", "翻译帖子"} {
		if !env.tt.HasText(want) {
			t.Fatalf("timeline missing translation UI %q: %q", want, env.tt.Texts())
		}
	}
	if env.tt.HasText("We just shipped native translation on X.") {
		t.Fatalf("original text should be replaced by Grok translation by default: %q", env.tt.Texts())
	}

	// 2. Clicking 显示原文 switches ONLY that post back to English without opening detail; clicking 显示翻译后的帖子 restores Chinese.
	if err := env.tt.Click("显示原文"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if p.top() != nil {
		t.Fatalf("clicking 显示原文 must not open detail, got top=%v", p.top().kind)
	}
	if !env.tt.HasText("We just shipped native translation on X.") || !env.tt.HasText("显示翻译后的帖子") {
		t.Fatalf("expected original English text and 显示翻译后的帖子 button, got: %q", env.tt.Texts())
	}
	if err := env.tt.Click("显示翻译后的帖子"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if !env.tt.HasText("我们刚刚在 X 上发布了原生翻译功能。") {
		t.Fatalf("expected Chinese translation restored, got: %q", env.tt.Texts())
	}

	// 3. Toggling global 自动翻译 flips default display across timeline posts & quotes.
	if err := env.tt.Click("自动翻译"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if !p.tl.autoTranslateOff || !env.tt.HasText("已关闭") {
		t.Fatalf("expected auto-translate off, got autoTranslateOff=%v texts=%q", p.tl.autoTranslateOff, env.tt.Texts())
	}
	if !env.tt.HasText("We just shipped native translation on X.") || !env.tt.HasText("Grok translation now runs inline everywhere.") {
		t.Fatalf("expected original texts when auto-translate disabled, got: %q", env.tt.Texts())
	}
	// Narrow layout (<1000px) still shows 自动翻译 in the sticky header and toggles it back ON.
	env.tt.SetSize(760, 1000)
	env.tt.Frame()
	if err := env.tt.Click("自动翻译"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if p.tl.autoTranslateOff || !env.tt.HasText("我们刚刚在 X 上发布了原生翻译功能。") {
		t.Fatalf("expected narrow header toggle to re-enable auto-translate: %q", env.tt.Texts())
	}
	env.tt.SetSize(1280, 1200)
	env.tt.Frame()

	// 4. Clicking 翻译帖子 on untranslated foreign tweet invokes plugin.Translator.Translate and displays result.
	if err := env.tt.Click("翻译帖子"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "on-demand translation rendered", func() bool {
		return env.tt.HasText("来自火星轨道站的问候！")
	})
	fake.mu.Lock()
	if len(fake.transCalls) != 1 || fake.transCalls[0] != "tr-post-ondemand->zh" {
		t.Fatalf("transCalls = %+v", fake.transCalls)
	}
	fake.mu.Unlock()

	// 5. Opening detail shows auto-translated focal tweet AND auto-translated comment reply.
	bodyRect, ok := env.tt.Find("我们刚刚在 X 上发布了原生翻译功能。")
	if !ok {
		t.Fatalf("could not find translated post body rect")
	}
	env.tt.ClickAt(bodyRect.X+10, bodyRect.Y+6)
	env.wait(t, "detail focal and reply translations rendered", func() bool {
		return p.top() != nil && p.top().kind == pluginPageGallery &&
			env.tt.HasText("我们刚刚在 X 上发布了原生翻译功能。") &&
			env.tt.HasText("这个自动翻译感觉瞬时完成！")
	})

	// 6. Opening user profile shows auto-translated bio with Grok attribution.
	env.a.pluginOpenUser(p, plugin.NoteUser{ID: "openai", Name: "OpenAI"})
	env.wait(t, "profile bio translation rendered", func() bool {
		return env.tt.HasText("打造造福全人类的安全通用人工智能。") &&
			env.tt.HasText("由 Grok 翻译自英语") &&
			env.tt.HasText("显示原文")
	})
}

func TestTimelineScaleSelectorPersistenceAndRetinaPhotoURL(t *testing.T) {
	t.Parallel()

	// 1. timelinePhotoDisplayURL upgrades small/medium/thumb twimg variants to large,
	//    leaving large/orig and non-twimg URLs untouched.
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"https://pbs.twimg.com/media/abc?format=jpg&name=small", "name=large"},
		{"https://pbs.twimg.com/media/abc?format=jpg&name=medium", "name=large"},
		{"https://pbs.twimg.com/media/abc?format=jpg&name=thumb", "name=large"},
		{"https://pbs.twimg.com/media/abc?format=jpg&name=large", "https://pbs.twimg.com/media/abc?format=jpg&name=large"},
		{"https://pbs.twimg.com/media/abc?format=jpg&name=orig", "https://pbs.twimg.com/media/abc?format=jpg&name=orig"},
		{"https://example.com/photo.jpg?name=small", "https://example.com/photo.jpg?name=small"},
	} {
		got := timelinePhotoDisplayURL(tc.in)
		if strings.HasPrefix(tc.want, "http") {
			if got != tc.want {
				t.Fatalf("timelinePhotoDisplayURL(%q) = %q, want %q", tc.in, got, tc.want)
			}
		} else if !strings.Contains(got, tc.want) {
			t.Fatalf("timelinePhotoDisplayURL(%q) = %q, want substring %q", tc.in, got, tc.want)
		}
	}

	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		signedIn: true,
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:           "tw-scale-1",
					Title:        "HD scaled tweet",
					Description:  "Retina 放大清晰度测试正文，点击打开详情评论。",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"Alice"},
					AuthorID:     "alice",
					AuthorHandle: "@alice",
					TimeText:     "10分钟前",
					Social:       &plugin.NoteSocial{AuthorID: "alice", AuthorName: "Alice", AuthorHandle: "@alice", Likes: 42, Comments: 1},
				},
			},
		},
		details: map[string]plugin.WorkDetail{
			"tw-scale-1": {
				Card: plugin.CatalogCard{
					ID:          "tw-scale-1",
					Title:       "HD scaled tweet",
					Description: "Retina 放大清晰度测试正文，点击打开详情评论。",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Alice"},
					AuthorID:    "alice",
				},
				Description: "Retina 放大清晰度测试正文，点击打开详情评论。",
				Social:      &plugin.NoteSocial{AuthorID: "alice", AuthorName: "Alice", AuthorHandle: "@alice", Likes: 42, Comments: 1},
			},
		},
		comments: map[string]plugin.CommentsPage{
			"tw-scale-1": {
				Comments: []plugin.CommentItem{
					{ID: "cm-scale-1", Author: "Bob", AuthorID: "bob", Text: "放大 125% 后点击正文也能正常进入评论区"},
				},
			},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)

	// 2. Default scale is 120% (1.20x), rendering 720px center column on 1680x1050,
	//    fitting 3 columns cleanly on 1280x860, and collapsing right rail at 760x860.
	env.tt.SetSize(1680, 1050)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.wait(t, "scaled timeline loaded", func() bool {
		return env.tt.HasText("Retina 放大清晰度测试正文，点击打开详情评论。")
	})
	if p.uiScalePct() != 120 || p.uiScale() != 1.20 {
		t.Fatalf("default timeline scale = %d%% (%.2f), want 120%% (1.20)", p.uiScalePct(), p.uiScale())
	}
	for _, want := range []string{"显示大小", "100%", "110%", "120%", "125%"} {
		if !env.tt.HasText(want) {
			t.Fatalf("wide sidebar missing scale selector %q: %q", want, env.tt.Texts())
		}
	}

	measureCenterW := func() float32 {
		r1, ok1 := env.tt.Find("为你推荐")
		r2, ok2 := env.tt.Find("正在关注")
		if !ok1 || !ok2 {
			t.Fatalf("missing timeline tabs to measure width: ok1=%v ok2=%v texts=%q", ok1, ok2, env.tt.Texts())
		}
		// Two equal tabs span centerInnerW = centerOuterW - 2.
		return (r2.X + r2.W) - r1.X + 2
	}
	if w120 := measureCenterW(); w120 < 718 || w120 > 722 {
		t.Fatalf("1680x1050 at 120%% centerOuterW = %.1f, want ~720", w120)
	}

	// 1280x860 keeps all 3 columns (tabs + right sidebar) without clipping.
	env.tt.SetSize(1280, 860)
	env.tt.Frame()
	if !env.tt.HasText("有什么新鲜事") || !env.tt.HasText("显示大小") {
		t.Fatalf("1280x860 should keep 3-column layout with sidebar, got: %q", env.tt.Texts())
	}

	// 760x860 collapses right sidebar cleanly.
	env.tt.SetSize(760, 860)
	env.tt.Frame()
	if env.tt.HasText("有什么新鲜事") {
		t.Fatalf("760x860 should collapse right sidebar, got: %q", env.tt.Texts())
	}

	// 3. Clicking 100%, 110%, 125% updates scale live, shrinks/grows column width, and persists.
	env.tt.SetSize(1680, 1050)
	env.tt.Frame()
	if err := env.tt.Click("100%"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if p.uiScalePct() != 100 || p.uiScale() != 1.00 {
		t.Fatalf("after clicking 100%% got %d%% (%.2f)", p.uiScalePct(), p.uiScale())
	}
	if w100 := measureCenterW(); w100 < 598 || w100 > 602 {
		t.Fatalf("1680x1050 at 100%% centerOuterW = %.1f, want ~600", w100)
	}

	if err := env.tt.Click("110%"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if p.uiScalePct() != 110 || p.uiScale() != 1.10 {
		t.Fatalf("after clicking 110%% got %d%% (%.2f)", p.uiScalePct(), p.uiScale())
	}

	if err := env.tt.Click("125%"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if p.uiScalePct() != 125 || p.uiScale() != 1.25 {
		t.Fatalf("after clicking 125%% got %d%% (%.2f)", p.uiScalePct(), p.uiScale())
	}
	if w125 := measureCenterW(); w125 < 748 || w125 > 752 {
		t.Fatalf("1680x1050 at 125%% centerOuterW = %.1f, want ~750", w125)
	}

	// 4. Coordinate-clicking post body at 125% still opens ← 帖子 detail & comments cleanly.
	bodyRect, ok := env.tt.Find("Retina 放大清晰度测试正文，点击打开详情评论。")
	if !ok {
		t.Fatalf("could not locate scaled post body rect")
	}
	env.tt.ClickAt(bodyRect.X+12, bodyRect.Y+8)
	env.wait(t, "scaled post click opens detail and comments", func() bool {
		top := p.top()
		return top != nil && top.kind == pluginPageGallery &&
			top.gallery != nil && top.gallery.card.ID == "tw-scale-1" &&
			env.tt.HasText("放大 125% 后点击正文也能正常进入评论区")
	})

	// 5. Fresh app/pluginApp sharing the same settingsFile profile directory restores 125%.
	a2 := withRoots(&app{
		pages:        []*page{stub("推荐", 1)},
		posted:       make(chan func(), 256),
		settingsFile: env.a.settingsFile,
	})
	stubOfflineServices(a2)
	registerFakeTimelineTwitter(t, a2, fake)
	tt2 := newTester(a2)
	tt2.SetSize(1680, 1050)
	a2.switchMode(pluginMode("twitter"))
	p2 := a2.activePlugin()
	tt2.Frame()
	if p2.uiScalePct() != 125 || p2.uiScale() != 1.25 {
		t.Fatalf("reloaded app timeline scale = %d%% (%.2f), want persisted 125%% (1.25)", p2.uiScalePct(), p2.uiScale())
	}
}

func TestTimelineViewerAvatarAcrossAllSurfaces(t *testing.T) {
	t.Parallel()
	const viewerAvatar = "https://pbs.twimg.com/profile_images/viewer_me_400x400.jpg"
	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		signedIn: true,
		nickname: "Marg",
		userID:   "marg_dev",
		avatar:   viewerAvatar,
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:           "tw-av-1",
					Title:        "Avatar surface check",
					Description:  "Check viewer avatar in top-right pill, home composer, and reply composer.",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"Alice"},
					AuthorID:     "alice",
					AuthorHandle: "@alice",
					Social:       &plugin.NoteSocial{AuthorID: "alice", AuthorName: "Alice", AuthorHandle: "@alice"},
				},
			},
			"list:user:marg_dev:": {},
		},
		details: map[string]plugin.WorkDetail{
			"tw-av-1": {
				Card: plugin.CatalogCard{
					ID:           "tw-av-1",
					Title:        "Avatar surface check",
					Description:  "Check viewer avatar in top-right pill, home composer, and reply composer.",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"Alice"},
					AuthorID:     "alice",
					AuthorHandle: "@alice",
				},
				Description: "Check viewer avatar in top-right pill, home composer, and reply composer.",
				Social:      &plugin.NoteSocial{AuthorID: "alice", AuthorName: "Alice", AuthorHandle: "@alice"},
			},
		},
		comments: map[string]plugin.CommentsPage{
			"tw-av-1": {},
		},
		profiles: map[string]plugin.UserProfile{
			"marg_dev": {ID: "marg_dev", Name: "Marg", RedID: "@marg_dev", Avatar: viewerAvatar},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 960)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.wait(t, "signed-in viewer avatar loaded on home", func() bool {
		return p.authInfo.SignedIn && p.authInfo.Avatar == viewerAvatar &&
			env.tt.HasText("Check viewer avatar in top-right pill, home composer, and reply composer.")
	})

	// 1. Top-right session pill AND Home composer both request "@cmav:"+viewerAvatar via p.img.
	if p.img == nil || p.img.m["@cmav:"+viewerAvatar] == nil {
		t.Fatalf("expected viewer avatar %q to be requested on home (top-right pill + composer)", viewerAvatar)
	}

	// Clear the cache entry and open Detail so we prove pluginTimelineReplyComposer also requests viewerAvatar.
	delete(p.img.m, "@cmav:"+viewerAvatar)
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "tw-av-1", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "detail reply composer rendered", func() bool {
		return p.top() != nil && p.top().kind == pluginPageGallery &&
			env.tt.HasText("Check viewer avatar in top-right pill, home composer, and reply composer.")
	})
	if p.img.m["@cmav:"+viewerAvatar] == nil {
		t.Fatalf("expected reply composer (and top-right pill) to request viewer avatar %q", viewerAvatar)
	}

	// 2. Posting from Home composer propagates viewer avatar to the optimistically prepended card.
	env.a.pluginPopFor(p)
	env.tt.Frame()
	p.tl.composerDraft = "My new post with real avatar"
	env.tt.Frame()
	if err := env.tt.Click("发帖"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "new post prepended with viewer avatar", func() bool {
		ch, ok := p.waterfallChannel()
		if !ok {
			return false
		}
		l := p.waterfallList(ch)
		return len(l.items) > 0 && l.items[0].Title == "My new post with real avatar"
	})
	ch, _ := p.waterfallChannel()
	newCard := p.waterfallList(ch).items[0]
	if newCard.AvatarURL != viewerAvatar || newCard.Social == nil || newCard.Social.AuthorAvatar != viewerAvatar {
		t.Fatalf("optimistic posted card missing viewer avatar: AvatarURL=%q Social=%+v", newCard.AvatarURL, newCard.Social)
	}
}

func TestTimelineVerifiedBadgesRetweetPinnedLinkCardAndCommentLike(t *testing.T) {
	t.Parallel()
	var openedURLs []string
	env := newPluginTestEnv(t)
	env.a.openExternalURL = func(raw string) error {
		openedURLs = append(openedURLs, raw)
		return nil
	}
	fake := &fakeTimelinePlugin{
		signedIn: true,
		nickname: "Tester",
		userID:   "tester",
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:                 "tw-pinned-blue",
					Title:              "Pinned blue verified post",
					Description:        "Pinned announcement with an X Article card.",
					ContentKind:        plugin.ContentKindGallery,
					Actors:             []string{"Blue Author"},
					AuthorID:           "blue_author",
					AuthorHandle:       "@blue_author",
					AuthorVerified:     "blue",
					Pinned:             true,
					TimeText:           "1小时前",
					LinkCard: &plugin.LinkCard{
						Kind:        "article",
						URL:         "https://x.com/i/article/12345",
						Domain:      "x.com",
						Title:       "Deep Dive Into X Articles",
						Description: "Long-form engineering writeup on X.",
						ImageURL:    "https://pbs.twimg.com/media/article_cover.jpg",
						ImageAspect: 1.91,
					},
					Social: &plugin.NoteSocial{
						AuthorID:       "blue_author",
						AuthorName:     "Blue Author",
						AuthorHandle:   "@blue_author",
						AuthorVerified: "blue",
						Likes:          50,
					},
				},
				{
					ID:                 "tw-rt-biz",
					Title:              "Retweeted business post",
					Description:        "Enterprise release notes with a government quote.",
					ContentKind:        plugin.ContentKindGallery,
					Actors:             []string{"OpenAI"},
					AuthorID:           "openai",
					AuthorHandle:       "@OpenAI",
					AuthorVerified:     "business",
					AuthorAvatarSquare: true,
					RepostedBy:         "OpenAI",
					TimeText:           "2小时前",
					Quoted: &plugin.QuotedPost{
						ID:             "tw-gov-quote",
						AuthorID:       "nasa_gov",
						AuthorName:     "NASA Official",
						AuthorHandle:   "@NASA",
						AuthorVerified: "government",
						TimeText:       "3小时前",
						Text:           "Government agency mission briefing.",
					},
					Social: &plugin.NoteSocial{
						AuthorID:           "openai",
						AuthorName:         "OpenAI",
						AuthorHandle:       "@OpenAI",
						AuthorVerified:     "business",
						AuthorAvatarSquare: true,
					},
				},
			},
			"list:user:openai:": {},
		},
		details: map[string]plugin.WorkDetail{
			"tw-rt-biz": {
				Card: plugin.CatalogCard{
					ID:                 "tw-rt-biz",
					Title:              "Retweeted business post",
					Description:        "Enterprise release notes with a government quote.",
					ContentKind:        plugin.ContentKindGallery,
					Actors:             []string{"OpenAI"},
					AuthorID:           "openai",
					AuthorHandle:       "@OpenAI",
					AuthorVerified:     "business",
					AuthorAvatarSquare: true,
					LinkCard: &plugin.LinkCard{
						Kind:        "link",
						URL:         "https://openai.com/blog/release",
						Domain:      "openai.com",
						Title:       "OpenAI Release Blog",
						Description: "Full benchmark results.",
					},
				},
				Description: "Enterprise release notes with a government quote.",
				Social: &plugin.NoteSocial{
					AuthorID:           "openai",
					AuthorName:         "OpenAI",
					AuthorHandle:       "@OpenAI",
					AuthorVerified:     "business",
					AuthorAvatarSquare: true,
					Likes:              100,
				},
			},
		},
		comments: map[string]plugin.CommentsPage{
			"tw-rt-biz": {
				Comments: []plugin.CommentItem{
					{
						ID:             "cm-like-1",
						Author:         "Dev Reviewer",
						AuthorID:       "dev_rev",
						AuthorHandle:   "@dev_rev",
						AuthorVerified: "blue",
						Text:           "Great release notes!",
						TimeText:       "5分钟前",
						LikeCount:      7,
					},
				},
			},
		},
		profiles: map[string]plugin.UserProfile{
			"openai": {
				ID:           "openai",
				Name:         "OpenAI",
				RedID:        "@OpenAI",
				Verified:     "business",
				AvatarSquare: true,
				Desc:         "Building safe AGI.",
				Posts:        120,
			},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 1400)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()

	// 1. Timeline rows show 置顶, OpenAI 已转帖, 蓝V/金V/灰V badges, and X Article card with 文章 pill.
	env.wait(t, "timeline rows rendered", func() bool {
		return env.tt.HasText("Pinned announcement with an X Article card.") &&
			env.tt.HasText("Enterprise release notes with a government quote.")
	})
	for _, want := range []string{"置顶", "OpenAI 已转帖", "文章", "Deep Dive Into X Articles", "x.com"} {
		if !env.tt.HasText(want) {
			t.Fatalf("timeline missing %q: %q", want, env.tt.Texts())
		}
	}
	for _, badge := range []string{"蓝V认证", "企业认证", "政府认证"} {
		if _, ok := env.tt.Find(badge); !ok {
			t.Fatalf("timeline missing verified badge %q", badge)
		}
	}

	// 2. Clicking LinkCard opens external URL via a.openExternalURL and does NOT push detail.
	if err := env.tt.Click("Deep Dive Into X Articles"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if len(openedURLs) != 1 || openedURLs[0] != "https://x.com/i/article/12345" {
		t.Fatalf("openedURLs = %+v, want [https://x.com/i/article/12345]", openedURLs)
	}
	if p.top() != nil {
		t.Fatalf("clicking LinkCard should not open detail, got top=%v", p.top().kind)
	}

	// 3. Detail view renders focal business badge, detail link card, comment @handle + blue badge, and interactive comment Like button.
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "tw-rt-biz", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "detail and comment rendered", func() bool {
		return env.tt.HasText("Great release notes!") && env.tt.HasText("OpenAI Release Blog")
	})
	if !env.tt.HasText("@dev_rev") {
		t.Fatalf("comment row missing separate @handle @dev_rev: %q", env.tt.Texts())
	}
	for _, badge := range []string{"企业认证", "蓝V认证"} {
		if _, ok := env.tt.Find(badge); !ok {
			t.Fatalf("detail view missing verified badge %q", badge)
		}
	}

	// Click comment's Like button (locate the row's 赞 button below the comment text).
	cmRect, ok := env.tt.Find("Great release notes!")
	if !ok {
		t.Fatalf("could not find comment text")
	}
	// Click the 7 count / like button in the comment row using its label/text "7".
	likeNumRect, ok := env.tt.Find("7")
	if !ok || likeNumRect.Y < cmRect.Y {
		t.Fatalf("could not find comment like count '7' below comment: ok=%v rect=%+v cm=%+v", ok, likeNumRect, cmRect)
	}
	env.tt.ClickAt(likeNumRect.X+likeNumRect.W/2, likeNumRect.Y+likeNumRect.H/2)
	env.wait(t, "comment like recorded and incremented", func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		st := p.wf.notes["cm-like-1"]
		return len(fake.interacts) == 1 && fake.interacts[0] == "cm-like-1/like/true" &&
			st != nil && !st.busy[plugin.InteractLike] && st.social.Liked && st.social.Likes == 8 && env.tt.HasText("8")
	})
	if p.top().gallery.card.ID != "tw-rt-biz" {
		t.Fatalf("clicking comment Like button should not drill into reply detail")
	}

	// 4. Interaction failure surfaces via a.toast and rolls back optimistic toggle.
	fake.mu.Lock()
	fake.interactErr = fmt.Errorf("rate limited by X")
	fake.mu.Unlock()
	likeNumRect8, ok := env.tt.Find("8")
	if !ok {
		t.Fatalf("could not find incremented comment like count '8'")
	}
	env.tt.ClickAt(likeNumRect8.X+likeNumRect8.W/2, likeNumRect8.Y+likeNumRect8.H/2)
	env.tt.Frame()
	// Drain posted callback before next Frame() consumes a.toast into c.Toast.
	deadline := time.After(2 * time.Second)
	for env.a.toast == "" {
		select {
		case fn := <-env.a.posted:
			fn()
		case <-deadline:
			t.Fatalf("timed out waiting for error toast")
		}
	}
	st := p.wf.notes["cm-like-1"]
	if env.a.toast != "rate limited by X" || st == nil || st.err != "rate limited by X" || !st.social.Liked || st.social.Likes != 8 {
		t.Fatalf("failed interaction should set toast and roll back: toast=%q st=%+v", env.a.toast, st)
	}
	env.tt.Frame()

	// 5. User profile shows verified badge in header and hero identity block.
	env.a.pluginOpenUser(p, plugin.NoteUser{ID: "openai", Name: "OpenAI"})
	env.wait(t, "business profile loaded", func() bool {
		return env.tt.HasText("Building safe AGI.")
	})
	if _, ok := env.tt.Find("企业认证"); !ok {
		t.Fatalf("user profile missing verified badge 企业认证")
	}
}

func TestTimelineMeDockChannelAndProfileTabs(t *testing.T) {
	t.Parallel()
	const viewerAvatar = "https://pbs.twimg.com/profile_images/me_avatar_400x400.jpg"
	env := newPluginTestEnv(t)
	fake := &fakeTimelinePlugin{
		signedIn: true,
		nickname: "Marg",
		userID:   "marg_dev",
		avatar:   viewerAvatar,
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:          "home-1",
					Title:       "Home feed tweet",
					Description: "Home timeline entry.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Friend"},
					AuthorID:    "friend",
				},
			},
			"me:posts": {
				{
					ID:          "me-p1",
					Title:       "My own post",
					Description: "Viewer own posts tab content.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Marg"},
					AuthorID:    "marg_dev",
				},
			},
			"me:replies": {
				{
					ID:          "me-r1",
					Title:       "My own reply",
					Description: "Viewer own replies tab content.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Marg"},
					AuthorID:    "marg_dev",
				},
			},
			"me:media": {
				{
					ID:          "me-m1",
					Title:       "My own media",
					Description: "Viewer own media tab content.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Marg"},
					AuthorID:    "marg_dev",
				},
			},
			"me:likes": {
				{
					ID:          "me-l1",
					Title:       "My liked post",
					Description: "Viewer own likes tab content.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Someone"},
					AuthorID:    "someone",
				},
			},
			"list:user:alice:tok1": {
				{
					ID:          "alice-p1",
					Title:       "Alice post",
					Description: "Alice posts tab item.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Alice"},
					AuthorID:    "alice",
				},
			},
			"list:user_replies:alice:tok1": {
				{
					ID:          "alice-r1",
					Title:       "Alice reply",
					Description: "Alice replies tab item.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Alice"},
					AuthorID:    "alice",
				},
			},
			"list:user_media:alice:tok1": {
				{
					ID:          "alice-m1",
					Title:       "Alice media",
					Description: "Alice media tab item.",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Alice"},
					AuthorID:    "alice",
				},
			},
		},
		profiles: map[string]plugin.UserProfile{
			"marg_dev": {
				ID:       "marg_dev",
				Name:     "Marg",
				RedID:    "@marg_dev",
				Avatar:   viewerAvatar,
				Verified: "blue",
				Location: "Tokyo",
				Desc:     "Building MyDouyin desktop.",
				Follows:  42,
				Fans:     1280,
				Posts:    88,
			},
			"alice": {
				ID:       "alice",
				Name:     "Alice",
				RedID:    "@alice",
				Verified: "blue",
				Desc:     "Systems engineer.",
				Follows:  10,
				Fans:     500,
				Posts:    25,
			},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 1200)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.wait(t, "dock shows 个人资料", func() bool {
		return p.authInfo.SignedIn && env.tt.HasText("个人资料")
	})

	// 1. Clicking 个人资料 in left dock opens viewer profile hero + 帖子/回复/媒体/喜欢 tabs.
	if err := env.tt.Click("个人资料"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "me profile hero and posts loaded", func() bool {
		return env.tt.HasText("Building MyDouyin desktop.") && env.tt.HasText("Viewer own posts tab content.")
	})
	for _, want := range []string{"@marg_dev", "Tokyo", "帖子", "回复", "媒体", "喜欢", "蓝V认证"} {
		if _, ok := env.tt.Find(want); !ok {
			t.Fatalf("me profile missing %q: %q", want, env.tt.Texts())
		}
	}
	// Self profile must NOT show a Follow ("关注") button (note "正在关注" / "关注者" are stats labels).
	for _, txt := range env.tt.Texts() {
		if txt == "关注" {
			t.Fatalf("me profile should not show 关注 button: %q", env.tt.Texts())
		}
	}

	// Switch tabs: 帖子 -> 回复 -> 媒体 -> 喜欢.
	if err := env.tt.Click("回复"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "me replies tab loaded", func() bool {
		return env.tt.HasText("Viewer own replies tab content.")
	})
	if err := env.tt.Click("媒体"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "me media tab loaded", func() bool {
		return env.tt.HasText("Viewer own media tab content.")
	})
	if err := env.tt.Click("喜欢"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "me likes tab loaded", func() bool {
		return env.tt.HasText("Viewer own likes tab content.")
	})

	// 2. Pushed pluginTimelineUserView for another user shows 帖子 | 回复 | 媒体 (no 喜欢) and switches cleanly.
	env.a.pluginOpenUser(p, plugin.NoteUser{ID: "alice", Name: "Alice", Token: "tok1"})
	env.wait(t, "alice profile loaded", func() bool {
		return env.tt.HasText("Systems engineer.") && env.tt.HasText("Alice posts tab item.")
	})
	if env.tt.HasText("喜欢") {
		t.Fatalf("other user profile should not show 喜欢 tab: %q", env.tt.Texts())
	}
	if err := env.tt.Click("回复"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "alice replies tab loaded", func() bool {
		return env.tt.HasText("Alice replies tab item.") && strings.HasPrefix(p.top().list, "user_replies:")
	})
	if err := env.tt.Click("媒体"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "alice media tab loaded", func() bool {
		return env.tt.HasText("Alice media tab item.") && strings.HasPrefix(p.top().list, "user_media:")
	})
}

func TestTwitterPostURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		card   plugin.CatalogCard
		social *plugin.NoteSocial
		want   string
	}{
		{
			name: "card handle with @",
			card: plugin.CatalogCard{ID: "1900000000000000001", AuthorHandle: "@sama"},
			want: "https://x.com/sama/status/1900000000000000001",
		},
		{
			name:   "social handle overrides empty card handle",
			card:   plugin.CatalogCard{ID: "1900000000000000002"},
			social: &plugin.NoteSocial{AuthorHandle: "OpenAI"},
			want:   "https://x.com/OpenAI/status/1900000000000000002",
		},
		{
			name: "non-numeric author id fallback",
			card: plugin.CatalogCard{ID: "1900000000000000003", AuthorID: "elonmusk"},
			want: "https://x.com/elonmusk/status/1900000000000000003",
		},
		{
			name: "numeric author id without handle uses web status fallback",
			card: plugin.CatalogCard{ID: "1900000000000000004", AuthorID: "44196397"},
			want: "https://x.com/i/web/status/1900000000000000004",
		},
		{
			name: "no author info uses web status fallback",
			card: plugin.CatalogCard{ID: "1900000000000000005"},
			want: "https://x.com/i/web/status/1900000000000000005",
		},
		{
			name: "work_id fallback when id empty",
			card: plugin.CatalogCard{WorkID: "1900000000000000006", AuthorHandle: "@golang"},
			want: "https://x.com/golang/status/1900000000000000006",
		},
		{
			name: "already full url preserved",
			card: plugin.CatalogCard{ID: "https://x.com/sama/status/1900000000000000007"},
			want: "https://x.com/sama/status/1900000000000000007",
		},
		{
			name: "empty id returns empty",
			card: plugin.CatalogCard{AuthorHandle: "@sama"},
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := timelinePostURL(tc.card, tc.social); got != tc.want {
				t.Fatalf("timelinePostURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTwitterDetailCopyLinkAndContextMenu1322(t *testing.T) {
	origCopy := copyText
	var copied []string
	copyText = func(s string) error {
		copied = append(copied, s)
		return nil
	}
	t.Cleanup(func() { copyText = origCopy })

	env := newPluginTestEnv(t)
	var opened []string
	env.a.openExternalURL = func(raw string) error {
		opened = append(opened, raw)
		return nil
	}

	fake := &fakeTimelinePlugin{
		signedIn: true,
		cardsByKey: map[string][]plugin.CatalogCard{
			"home:home": {
				{
					ID:          "1900000000000000101",
					Title:       "No handle numeric author post",
					Description: "Feed post without handle for context menu test",
					ContentKind: plugin.ContentKindGallery,
					Actors:      []string{"Anon"},
					AuthorID:    "44196397",
					TimeText:    "5分钟前",
				},
			},
		},
		details: map[string]plugin.WorkDetail{
			"1900000000000000202": {
				Card: plugin.CatalogCard{
					ID:           "1900000000000000202",
					Title:        "Detail tweet headline",
					Description:  "Detailed Twitter post body for copy link testing",
					ContentKind:  plugin.ContentKindGallery,
					Actors:       []string{"OpenAI"},
					AuthorID:     "OpenAI",
					AuthorHandle: "@OpenAI",
				},
				Description: "Detailed Twitter post body for copy link testing",
				Social: &plugin.NoteSocial{
					AuthorID:     "OpenAI",
					AuthorName:   "OpenAI",
					AuthorHandle: "@OpenAI",
					TimeText:     "2026-12-22",
					Views:        12000,
					Likes:        345,
				},
			},
			"1900000000000000303": {
				Card: plugin.CatalogCard{
					ID:           "1900000000000000303",
					Title:        "Video tweet headline",
					Description:  "Video post body for copy link testing",
					Playable:     true,
					PosterAspect: 16.0 / 9.0,
					Actors:       []string{"Demo"},
					AuthorID:     "demo",
					AuthorHandle: "@demo",
				},
				Description: "Video post body for copy link testing",
				Social: &plugin.NoteSocial{
					AuthorID:     "demo",
					AuthorName:   "Demo",
					AuthorHandle: "@demo",
					TimeText:     "1小时前",
				},
			},
		},
		comments: map[string]plugin.CommentsPage{
			"1900000000000000202": {
				Comments: []plugin.CommentItem{
					{
						ID:           "1900000000000000404",
						Author:       "Alice",
						AuthorID:     "alice_dev",
						AuthorHandle: "@alice_dev",
						Text:         "Reply body for context menu link copy",
						TimeText:     "2分钟前",
					},
				},
			},
		},
		videoLines: []plugin.LineOption{
			{ID: "mp4-720", ProviderID: "mp4-720", Label: "720p MP4", URL: "http://127.0.0.1:1/v720.mp4", URLKind: "mp4"},
		},
	}
	registerFakeTimelineTwitter(t, env.a, fake)
	env.tt.SetSize(1280, 1000)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()
	env.wait(t, "feed rendered", func() bool {
		return env.tt.HasText("Feed post without handle for context menu test")
	})

	// 1. Feed row right-click menu copies fallback /i/web/status/<id> URL and shows toast.
	if err := env.tt.RightClick("Feed post without handle for context menu test"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if err := env.tt.ChooseMenuItem("复制帖子链接"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "feed copy toast", func() bool { return env.tt.HasText("已复制帖子链接") })
	if len(copied) != 1 || copied[0] != "https://x.com/i/web/status/1900000000000000101" {
		t.Fatalf("feed copied = %v", copied)
	}

	// 2. Open photo/text post detail: header shows visible 复制链接 button.
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "1900000000000000202", ContentKind: plugin.ContentKindGallery})
	env.wait(t, "detail and reply rendered", func() bool {
		return env.tt.HasText("Detailed Twitter post body for copy link testing") &&
			env.tt.HasText("Reply body for context menu link copy") &&
			env.tt.HasText("复制链接")
	})
	if err := env.tt.Click("复制链接"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "detail button copy toast", func() bool { return env.tt.HasText("已复制帖子链接") })
	if len(copied) != 2 || copied[1] != "https://x.com/OpenAI/status/1900000000000000202" {
		t.Fatalf("detail header copied = %v", copied)
	}

	// 3. Right-click focal post opens menu with 复制帖子链接 & 在浏览器中打开.
	if err := env.tt.RightClick("2026-12-22"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if err := env.tt.ChooseMenuItem("在浏览器中打开"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if len(opened) != 1 || opened[0] != "https://x.com/OpenAI/status/1900000000000000202" {
		t.Fatalf("opened URLs = %v", opened)
	}

	// 4. Right-click a reply row copies that reply's own post URL.
	if err := env.tt.RightClick("Reply body for context menu link copy"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if err := env.tt.ChooseMenuItem("复制帖子链接"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if len(copied) != 3 || copied[2] != "https://x.com/alice_dev/status/1900000000000000404" {
		t.Fatalf("reply copied = %v", copied)
	}

	// 5. Video post detail also exposes the header 复制链接 button.
	env.a.pluginPopFor(p)
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{
		ID:           "1900000000000000303",
		Title:        "Video tweet headline",
		Playable:     true,
		PosterAspect: 16.0 / 9.0,
	})
	env.wait(t, "video detail rendered", func() bool {
		return env.tt.HasText("Video post body for copy link testing") && env.tt.HasText("复制链接")
	})
	if err := env.tt.Click("复制链接"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if len(copied) != 4 || copied[3] != "https://x.com/demo/status/1900000000000000303" {
		t.Fatalf("video detail copied = %v", copied)
	}
}
