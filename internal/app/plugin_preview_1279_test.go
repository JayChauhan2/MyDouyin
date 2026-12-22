package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

type fakePreviewPlugin struct {
	emptyPluginInstance
	mu         sync.Mutex
	cards      []plugin.CatalogCard
	resolved   map[string]plugin.ResolvedStream
	playCalls  int
	imageSrv   string
	wfLayout   bool
	customHdrs map[string]string
}

func (f *fakePreviewPlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	return plugin.AuthInfo{SignedIn: true}, nil
}

func (f *fakePreviewPlugin) HomeFeed(context.Context, string) (plugin.HomeFeed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return plugin.HomeFeed{
		Sections: []plugin.FeedSection{{
			ID:         "featured",
			Title:      "精选视频",
			CardAspect: "16:9",
			Cards:      append([]plugin.CatalogCard(nil), f.cards...),
		}},
	}, nil
}

func (f *fakePreviewPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return plugin.BrowsePage{
		Cards:   append([]plugin.CatalogCard(nil), f.cards...),
		Page:    max(1, q.Page),
		HasMore: false,
	}, nil
}

func (f *fakePreviewPlugin) Detail(_ context.Context, id string) (plugin.WorkDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cards {
		if c.ID == id {
			return plugin.WorkDetail{Card: c}, nil
		}
	}
	return plugin.WorkDetail{Card: plugin.CatalogCard{ID: id, Title: id}}, nil
}

func (f *fakePreviewPlugin) AllEpisodes(_ context.Context, id string) ([]plugin.EpisodeItem, error) {
	return []plugin.EpisodeItem{
		{ID: id + "-ep1", Number: 1, Title: "第1集", Token: id + "-tok1", DurationSec: 120},
		{ID: id + "-ep2", Number: 2, Title: "第2集", Token: id + "-tok2", DurationSec: 120},
	}, nil
}

func (f *fakePreviewPlugin) ResolvePlayable(_ context.Context, tok, _ string) (plugin.ResolvedStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.playCalls++
	if st, ok := f.resolved[tok]; ok {
		return st, nil
	}
	return plugin.ResolvedStream{
		StreamURL:   "https://cdn.example/full-" + tok + ".mp4",
		URLKind:     "mp4",
		DurationSec: 120,
	}, nil
}

func hoverPluginCard(t *testing.T, tt *ui.Tester, title string, d time.Duration) {
	t.Helper()
	r, ok := tt.Find(title)
	if !ok {
		t.Fatalf("missing card %s: %q", title, tt.Texts())
	}
	// Point into the upper half of the card so the cursor lands directly on the cover.
	tt.Move(r.X+r.W/2, r.Y+r.H*0.35)
	tt.Frame()
	if d > 0 {
		tt.Advance(d)
		tt.Frame()
	}
}

type recordedPluginStream struct {
	url  string
	opts media.StreamOptions
	vp   *fakeHGVideoPlayer
}

func newPreviewTestPluginEnv(t *testing.T, id string, m plugin.Manifest, fake *fakePreviewPlugin) (*pluginTestEnv, *sync.Mutex, *[]recordedPluginStream) {
	t.Helper()
	env := newPluginTestEnv(t)
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)

	var mu sync.Mutex
	var opened []recordedPluginStream
	env.a.openPluginStream = func(_ context.Context, rawURL string, opts media.StreamOptions, _ bool) (players, error) {
		fp := &fakeHGVideoPlayer{dur: 2 * time.Minute, playing: false}
		mu.Lock()
		opened = append(opened, recordedPluginStream{url: rawURL, opts: opts, vp: fp})
		mu.Unlock()
		return players{vp: fp}, nil
	}
	env.tt.SetSize(1360, 960)
	env.a.switchMode(pluginMode(id))
	return env, &mu, &opened
}

func TestPluginWaterfallHoverVideoPreviewDebounceControlsLoopAndCleanup1279(t *testing.T) {
	t.Parallel()
	m := plugin.Manifest{
		ID:           "wfprev",
		Name:         "WFPreview",
		Label:        "瀑布预览",
		Layout:       plugin.LayoutWaterfall,
		Capabilities: []string{plugin.CapCatalog, plugin.CapDetail},
		Channels: []plugin.ChannelSpec{
			{ID: "explore", Title: "发现", Kind: "grid"},
			{ID: "video", Title: "视频", Kind: "grid"},
		},
	}
	fake := &fakePreviewPlugin{
		cards: []plugin.CatalogCard{
			{
				ID:             "v1",
				Title:          "预览视频一",
				ContentKind:    "video",
				PosterAspect:   1.333,
				PreviewURL:     "https://cdn.example/preview1.mp4",
				PreviewHeaders: map[string]string{"Referer": "https://origin.example/"},
			},
			{
				ID:           "v2",
				Title:        "预览视频二",
				ContentKind:  "video",
				PosterAspect: 1.333,
				PreviewVideo: &plugin.PreviewVideo{
					URL:         "https://cdn.example/preview2.mp4",
					DurationSec: 8,
				},
			},
			{
				ID:           "v3",
				Title:        "无预览视频",
				ContentKind:  "video",
				PosterAspect: 1.333,
			},
		},
	}
	env, mu, opened := newPreviewTestPluginEnv(t, "wfprev", m, fake)
	env.wait(t, "waterfall loaded", func() bool { return env.tt.HasText("预览视频一") })

	// 1. Passing quickly across cards (< pickHoverDelay) must NOT start any preview stream.
	hoverPluginCard(t, env.tt, "预览视频一", pickHoverDelay-time.Millisecond)
	hoverPluginCard(t, env.tt, "预览视频二", 150*time.Millisecond)
	hoverPluginCard(t, env.tt, "预览视频一", pickHoverDelay-time.Millisecond)
	mu.Lock()
	n0 := len(*opened)
	mu.Unlock()
	if n0 != 0 || env.tt.HasText("暂停预览") {
		t.Fatalf("passing over covers opened %d streams", n0)
	}

	// 2. Resting past pickHoverDelay opens muted preview with custom headers.
	env.tt.Advance(2 * time.Millisecond)
	env.wait(t, "muted preview started", func() bool { return env.tt.HasText("预览打开声音") })

	mu.Lock()
	if len(*opened) != 1 {
		mu.Unlock()
		t.Fatalf("opened %d streams, want 1", len(*opened))
	}
	first := (*opened)[0]
	mu.Unlock()

	if first.url != "https://cdn.example/preview1.mp4" {
		t.Fatalf("preview url = %q", first.url)
	}
	if first.opts.Headers["Referer"] != "https://origin.example/" {
		t.Fatalf("preview referer header missing: %+v", first.opts.Headers)
	}
	if !first.vp.Playing() || !first.vp.muted {
		t.Fatalf("preview did not start playing muted: playing=%v muted=%v", first.vp.Playing(), first.vp.muted)
	}

	// 3. Preview controls pause/unmute/play/mute without opening the full player.
	click(t, env.tt, "暂停预览")
	if first.vp.Playing() {
		t.Fatal("preview still playing after pause")
	}
	click(t, env.tt, "预览打开声音")
	click(t, env.tt, "播放预览")
	p := env.a.activePlugin()
	if !first.vp.Playing() || first.vp.muted || env.a.pluginPlayingFor(p) {
		t.Fatalf("preview controls failed: playing=%v muted=%v fullPlayer=%v", first.vp.Playing(), first.vp.muted, env.a.pluginPlayingFor(p))
	}
	click(t, env.tt, "预览静音")
	if !first.vp.muted {
		t.Fatal("mute button did not silence preview")
	}

	// 4. Preview loops at pluginHoverPreviewDefaultLoop (15s).
	first.vp.setPos(16 * time.Second)
	env.tt.Frame()
	if first.vp.Position() != 0 {
		t.Fatalf("preview did not loop back to 0: pos=%v", first.vp.Position())
	}

	// 5. Moving pointer off the card immediately stops & closes the preview player.
	env.tt.Move(2, 2)
	env.tt.Frame()
	if !first.vp.closed || env.tt.HasText("暂停预览") {
		t.Fatalf("preview survived pointer exit: closed=%v", first.vp.closed)
	}

	// 6. Card without preview URL starts zero streams even after long hover.
	hoverPluginCard(t, env.tt, "无预览视频", time.Second)
	mu.Lock()
	nPlain := len(*opened)
	mu.Unlock()
	if nPlain != 1 {
		t.Fatalf("card without preview opened stream: count=%d", nPlain)
	}

	// 7. Second card with custom DurationSec=8 loops at 8s, and mode switch closes it cleanly.
	hoverPluginCard(t, env.tt, "预览视频二", pickHoverDelay)
	env.wait(t, "second preview started", func() bool { return env.tt.HasText("暂停预览") })
	mu.Lock()
	second := (*opened)[1]
	mu.Unlock()
	second.vp.setPos(9 * time.Second)
	env.tt.Frame()
	if second.vp.Position() != 0 {
		t.Fatalf("preview2 with duration_sec=8 did not loop at 9s: pos=%v", second.vp.Position())
	}

	// Switching mode must synchronously release the hover preview player.
	env.a.switchMode(modeDouyin)
	if !second.vp.closed {
		t.Fatal("mode switch did not close active plugin hover preview")
	}
}

func TestPluginHoverPreviewCancelOnSwitchAndClick1279(t *testing.T) {
	t.Parallel()
	m := plugin.Manifest{
		ID:           "posterprev",
		Name:         "PosterPreview",
		Label:        "片单预览",
		Capabilities: []string{plugin.CapHome, plugin.CapDetail},
	}
	fake := &fakePreviewPlugin{
		cards: []plugin.CatalogCard{
			{ID: "m1", Title: "电影甲", ContentKind: "movie", PreviewURL: "https://cdn.example/m1-prev.mp4"},
			{ID: "m2", Title: "电影乙", ContentKind: "movie", PreviewURL: "https://cdn.example/m2-prev.mp4"},
		},
	}
	env := newPluginTestEnv(t)
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)

	firstCtxCh := make(chan context.Context, 1)
	var mu sync.Mutex
	var playersOpened []*fakeHGVideoPlayer
	env.a.openPluginStream = func(ctx context.Context, rawURL string, _ media.StreamOptions, _ bool) (players, error) {
		if rawURL == "https://cdn.example/m1-prev.mp4" {
			firstCtxCh <- ctx
			<-ctx.Done()
			return players{}, ctx.Err()
		}
		fp := &fakeHGVideoPlayer{dur: 2 * time.Minute}
		mu.Lock()
		playersOpened = append(playersOpened, fp)
		mu.Unlock()
		return players{vp: fp}, nil
	}

	env.tt.SetSize(1360, 960)
	env.a.switchMode(pluginMode("posterprev"))
	env.wait(t, "home cards", func() bool { return env.tt.HasText("电影乙") })

	// Hover card 1 past debounce -> in-flight open starts.
	hoverPluginCard(t, env.tt, "电影甲", pickHoverDelay)
	env.wait(t, "first preview request started", func() bool { return len(firstCtxCh) > 0 })
	firstCtx := <-firstCtxCh

	// Moving to card 2 immediately cancels card 1's in-flight request.
	hoverPluginCard(t, env.tt, "电影乙", 0)
	if firstCtx.Err() != context.Canceled {
		t.Fatalf("moving to card 2 did not cancel card 1 open: err=%v", firstCtx.Err())
	}

	// Waiting debounce on card 2 starts card 2's preview; clicking card 2 closes preview and opens full player.
	env.tt.Advance(pickHoverDelay)
	env.wait(t, "card 2 preview", func() bool { return env.tt.HasText("暂停预览") })
	mu.Lock()
	card2Preview := playersOpened[0]
	mu.Unlock()

	click(t, env.tt, "电影乙")
	p := env.a.activePlugin()
	env.wait(t, "full player opened", func() bool { return env.a.pluginPlayingFor(p) })
	if !card2Preview.closed {
		t.Fatal("clicking card did not stop and close hover preview player")
	}
}

func TestPluginHoverFramePreviewImagesAndSprites1279(t *testing.T) {
	t.Parallel()
	framePNG := pngBytes(320, 180)
	var reqCount atomic.Int32
	var gotHeader atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		gotHeader.Store(r.Header.Get("X-Preview-Auth"))
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(framePNG)
	}))
	defer srv.Close()

	m := plugin.Manifest{
		ID:           "frameprev",
		Name:         "FramePreview",
		Label:        "帧图预览",
		Layout:       plugin.LayoutWaterfall,
		Capabilities: []string{plugin.CapCatalog, plugin.CapDetail},
		Channels:     []plugin.ChannelSpec{{ID: "explore", Title: "发现", Kind: "grid"}},
	}
	fake := &fakePreviewPlugin{
		cards: []plugin.CatalogCard{
			{
				ID:             "f1",
				Title:          "首帧预览卡",
				ContentKind:    "video",
				PosterAspect:   1.333,
				PreviewImages:  []string{srv.URL + "/f0.png", srv.URL + "/f1.png"},
				PreviewHeaders: map[string]string{"X-Preview-Auth": "secret-tok"},
			},
		},
	}
	env, _, _ := newPreviewTestPluginEnv(t, "frameprev", m, fake)
	env.wait(t, "card rendered", func() bool { return env.tt.HasText("首帧预览卡") })

	hoverPluginCard(t, env.tt, "首帧预览卡", pickHoverDelay)
	env.wait(t, "hover frame image drawn", func() bool {
		_, ok := env.tt.Find("预览画面")
		return ok
	})
	if reqCount.Load() == 0 {
		t.Fatal("expected HTTP fetch for hover preview frame image")
	}
	if got, _ := gotHeader.Load().(string); got != "secret-tok" {
		t.Fatalf("custom preview header = %q, want secret-tok", got)
	}
}

func TestPluginPlayerSeekbarStoryboardAndFramesPreview1279(t *testing.T) {
	t.Parallel()
	// 2x2 sprite sheet of 160x90 tiles = 320x180 PNG, plus standalone 240x135 frame PNG.
	sheetPNG := pngBytes(320, 180)
	framePNG := pngBytes(240, 135)
	var sheetHits atomic.Int32
	var frameHits atomic.Int32
	var gotReferer atomic.Value

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if r.URL.Path == "/sheet.png" {
			sheetHits.Add(1)
			gotReferer.Store(r.Header.Get("Referer"))
			_, _ = w.Write(sheetPNG)
			return
		}
		frameHits.Add(1)
		_, _ = w.Write(framePNG)
	}))
	defer srv.Close()

	m := plugin.Manifest{
		ID:           "seekprev",
		Name:         "SeekPreview",
		Label:        "轨道预览",
		Capabilities: []string{plugin.CapHome, plugin.CapDetail},
	}
	fake := &fakePreviewPlugin{
		cards: []plugin.CatalogCard{
			{ID: "w1", Title: "雪碧图测试视频", ContentKind: "movie"},
			{ID: "w2", Title: "单帧图测试视频", ContentKind: "movie"},
			{ID: "w3", Title: "无预览图测试视频", ContentKind: "movie"},
		},
		resolved: map[string]plugin.ResolvedStream{
			"w1-tok1": {
				StreamURL:   "https://cdn.example/w1.mp4",
				URLKind:     "mp4",
				DurationSec: 120,
				Storyboard: &plugin.PreviewSprites{
					URLs:        []string{srv.URL + "/sheet.png"},
					Cols:        2,
					Rows:        2,
					Width:       160,
					Height:      90,
					IntervalSec: 30,
					Headers:     map[string]string{"Referer": "https://sb-ref.example/"},
				},
			},
			"w2-tok1": {
				StreamURL:   "https://cdn.example/w2.mp4",
				URLKind:     "mp4",
				DurationSec: 120,
				Thumbnails: &plugin.PreviewSprites{
					Frames: []plugin.PreviewFrame{
						{URL: srv.URL + "/t0.png", TimeSec: 0},
						{URL: srv.URL + "/t60.png", TimeSec: 60},
					},
				},
			},
			"w3-tok1": {
				StreamURL:   "https://cdn.example/w3.mp4",
				URLKind:     "mp4",
				DurationSec: 120,
			},
		},
	}
	env, _, _ := newPreviewTestPluginEnv(t, "seekprev", m, fake)
	env.wait(t, "home cards", func() bool { return env.tt.HasText("雪碧图测试视频") })

	// 1. Sprite sheet storyboard on seekbar
	click(t, env.tt, "雪碧图测试视频")
	p := env.a.activePlugin()
	env.wait(t, "player opened", func() bool { return p.player != nil && p.player.pl.vp != nil })

	env.tt.Move(400, 300) // wake controls
	env.tt.Frame()
	bar, ok := env.tt.Find("进度")
	if !ok {
		t.Fatalf("missing progress bar: %q", env.tt.Texts())
	}
	env.tt.Move(bar.X+bar.W*0.5, bar.Y+bar.H/2)
	env.wait(t, "sprite seek preview popup", func() bool {
		_, ok := env.tt.Find("预览画面")
		return ok
	})
	// Scrub across progress bar without panic or losing popup.
	env.tt.Move(bar.X+bar.W*0.85, bar.Y+bar.H/2)
	env.tt.Frame()
	if _, ok := env.tt.Find("预览画面"); !ok {
		t.Fatal("sprite preview disappeared while scrubbing progress bar")
	}
	if sheetHits.Load() == 0 {
		t.Fatal("sprite sheet was not fetched")
	}
	if got, _ := gotReferer.Load().(string); got != "https://sb-ref.example/" {
		t.Fatalf("storyboard Referer header = %q, want https://sb-ref.example/", got)
	}

	// Verify coordinate mapping at 0s, 30s, 60s, 90s on the 2x2 sheet.
	for _, tc := range []struct {
		at   time.Duration
		x, y int
	}{
		{0, 0, 0},
		{35 * time.Second, 160, 0},
		{65 * time.Second, 0, 90},
		{100 * time.Second, 160, 90},
	} {
		_, fr := env.a.pluginSeekPreviewFor(p, p.player, tc.at, 2*time.Minute)
		_, fx, fy, fw, fh, ok := fr.At(tc.at)
		if !ok || fx != tc.x || fy != tc.y || fw != 160 || fh != 90 {
			t.Fatalf("At(%v) = (%d,%d,%d,%d,%v), want (%d,%d,160,90,true)", tc.at, fx, fy, fw, fh, ok, tc.x, tc.y)
		}
	}

	// Stopping the player cleans up previewImg cleanly.
	env.a.pluginStopPlayerFor(p)
	env.a.pluginPopFor(p)
	env.tt.Frame()

	// 2. Unsized standalone timestamped frame URLs on seekbar
	click(t, env.tt, "单帧图测试视频")
	env.wait(t, "w2 player opened", func() bool { return p.player != nil && p.player.pl.vp != nil })
	env.tt.Move(400, 300)
	env.tt.Frame()
	bar2, ok := env.tt.Find("进度")
	if !ok {
		t.Fatal("missing progress bar on w2")
	}
	env.tt.Move(bar2.X+bar2.W*0.75, bar2.Y+bar2.H/2)
	env.wait(t, "standalone frame seek preview popup", func() bool {
		_, ok := env.tt.Find("预览画面")
		return ok
	})
	if frameHits.Load() == 0 {
		t.Fatal("standalone thumbnail frame was not fetched")
	}
	env.a.pluginStopPlayerFor(p)
	env.a.pluginPopFor(p)
	env.tt.Frame()

	// 3. Video without preview metadata shows timestamp pill only and never panics.
	click(t, env.tt, "无预览图测试视频")
	env.wait(t, "w3 player opened", func() bool { return p.player != nil && p.player.pl.vp != nil })
	env.tt.Move(400, 300)
	env.tt.Frame()
	bar3, ok := env.tt.Find("进度")
	if !ok {
		t.Fatal("missing progress bar on w3")
	}
	env.tt.Move(bar3.X+bar3.W*0.5, bar3.Y+bar3.H/2)
	env.tt.Frame()
	if _, ok := env.tt.Find("预览画面"); ok {
		t.Fatal("unexpected preview frame popup when plugin returned no storyboard metadata")
	}
	if !env.tt.HasText("01:00") {
		t.Fatalf("missing seek timestamp pill 01:00: %q", env.tt.Texts())
	}
}

func TestPluginHoverPreviewCleanupOnScrollChannelAndClose1279(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"scroll", "channel", "mode", "close"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			cards := make([]plugin.CatalogCard, 24)
			for i := range cards {
				cards[i] = plugin.CatalogCard{
					ID:           fmt.Sprintf("sc-%d", i),
					Title:        fmt.Sprintf("滚动预览 %d", i+1),
					ContentKind:  "video",
					PosterAspect: 0.75,
					PreviewURL:   fmt.Sprintf("https://cdn.example/sc-%d.mp4", i+1),
				}
			}
			m := plugin.Manifest{
				ID:           "cleanprev_" + action,
				Name:         "CleanPreview",
				Label:        "清理测试",
				Layout:       plugin.LayoutWaterfall,
				Capabilities: []string{plugin.CapCatalog, plugin.CapDetail},
				Channels: []plugin.ChannelSpec{
					{ID: "explore", Title: "发现", Kind: "grid"},
					{ID: "video", Title: "视频", Kind: "grid"},
				},
			}
			env, mu, opened := newPreviewTestPluginEnv(t, m.ID, m, &fakePreviewPlugin{cards: cards})
			env.wait(t, "cards loaded", func() bool { return env.tt.HasText("滚动预览 1") })

			hoverPluginCard(t, env.tt, "滚动预览 1", pickHoverDelay)
			env.wait(t, "preview started", func() bool { return env.tt.HasText("暂停预览") })
			mu.Lock()
			vp := (*opened)[0].vp
			mu.Unlock()

			p := env.a.activePlugin()
			switch action {
			case "scroll":
				r, _ := env.tt.Find("滚动预览 1")
				env.tt.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 1400)
				env.tt.Advance(200 * time.Millisecond)
				env.tt.Frame()
			case "channel":
				env.a.pluginWaterfallSelect(p, "video")
				env.tt.Frame()
			case "mode":
				env.a.switchMode(modeDouyin)
			case "close":
				env.a.pluginsClose()
			}
			if !vp.closed {
				t.Fatalf("action %s left hover preview player open", action)
			}
		})
	}
}

func TestPluginJSBundleEndToEndPreviewOnDesktop1279(t *testing.T) {
	t.Parallel()
	sheetPNG := pngBytes(320, 180)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(sheetPNG)
	}))
	defer srv.Close()

	m := plugin.Manifest{
		ID:           "jsprev1279",
		Name:         "JSPreview",
		Label:        "JS预览插件",
		Capabilities: []string{plugin.CapHome, plugin.CapDetail},
		Entry:        "plugin.ts",
	}
	manifestJSON, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`
export function homeFeed() {
  return {
    sections: [{
      id: "main",
      title: "精选",
      cards: [{
        id: "js-v1",
        title: "脚本预览卡片",
        content_kind: "movie",
        previewUrl: "https://cdn.example/js-preview.mp4",
        previewHeaders: { Referer: "https://js.example/" }
      }]
    }]
  };
}
export function detail(id: string) {
  return { card: { id, title: "脚本预览卡片", content_kind: "movie" } };
}
export function allEpisodes(id: string) {
  return [{ id: "ep1", number: 1, title: "正片", token: "tok-js-1", duration_sec: 120 }];
}
export function resolvePlayable() {
  return {
    stream_url: "https://cdn.example/js-full.mp4",
    url_kind: "mp4",
    duration_sec: 120,
    storyboard: {
      urls: [%q],
      cols: 2,
      rows: 2,
      width: 160,
      height: 90,
      intervalSec: 30
    }
  };
}
`, srv.URL+"/js-sheet.png")

	env := newPluginTestEnv(t)
	reg, err := plugin.NewRegistry(plugin.RegistryOptions{
		PluginsDir:     filepath.Join(t.TempDir(), "plugins"),
		ProfileDir:     filepath.Join(t.TempDir(), "profile"),
		DisableBuiltin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reg.Close() })
	if _, err := reg.Install(plugin.Bundle{
		ID:           m.ID,
		ManifestJSON: manifestJSON,
		Files:        map[string][]byte{"plugin.ts": []byte(script)},
	}); err != nil {
		t.Fatal(err)
	}
	env.a.pluginReg = reg
	internPluginManifest(m)

	var mu sync.Mutex
	var opened []recordedPluginStream
	env.a.openPluginStream = func(_ context.Context, rawURL string, opts media.StreamOptions, _ bool) (players, error) {
		fp := &fakeHGVideoPlayer{dur: 2 * time.Minute}
		mu.Lock()
		opened = append(opened, recordedPluginStream{url: rawURL, opts: opts, vp: fp})
		mu.Unlock()
		return players{vp: fp}, nil
	}

	env.tt.SetSize(1360, 960)
	env.a.switchMode(pluginMode(m.ID))
	env.wait(t, "js home card", func() bool { return env.tt.HasText("脚本预览卡片") })

	// Hover plays JS previewUrl with previewHeaders.
	hoverPluginCard(t, env.tt, "脚本预览卡片", pickHoverDelay)
	env.wait(t, "js hover preview", func() bool { return env.tt.HasText("暂停预览") })
	mu.Lock()
	if len(opened) != 1 || opened[0].url != "https://cdn.example/js-preview.mp4" || opened[0].opts.Headers["Referer"] != "https://js.example/" {
		t.Fatalf("unexpected js hover preview stream: %+v", opened)
	}
	hoverVP := opened[0].vp
	mu.Unlock()

	// Click opens full player (stopping hover preview) and hovering seekbar shows JS storyboard frame.
	click(t, env.tt, "脚本预览卡片")
	p := env.a.activePlugin()
	env.wait(t, "js full player", func() bool { return p.player != nil && p.player.pl.vp != nil })
	if !hoverVP.closed {
		t.Fatal("hover preview not closed when opening JS video")
	}
	env.tt.Move(400, 300)
	env.tt.Frame()
	bar, ok := env.tt.Find("进度")
	if !ok {
		t.Fatal("missing progress bar in JS player")
	}
	env.tt.Move(bar.X+bar.W*0.5, bar.Y+bar.H/2)
	env.wait(t, "js storyboard frame", func() bool {
		_, ok := env.tt.Find("预览画面")
		return ok
	})
}
