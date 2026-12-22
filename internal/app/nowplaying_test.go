package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/bili"
	"douyin/internal/hg"
)

// fakeNowPlaying stands for the system's media controls (mygo.NowPlaying).
type fakeNowPlaying struct {
	sets      []mygo.NowPlayingInfo
	playbacks []mygo.PlaybackState
	clears    int
	handlers  map[int]func(mygo.MediaCommand, time.Duration)
	nextID    int
}

func newFakeNowPlaying() *fakeNowPlaying {
	return &fakeNowPlaying{handlers: map[int]func(mygo.MediaCommand, time.Duration){}}
}

func (f *fakeNowPlaying) Set(info mygo.NowPlayingInfo) { f.sets = append(f.sets, info) }
func (f *fakeNowPlaying) SetPlayback(s mygo.PlaybackState, _ time.Duration) {
	f.playbacks = append(f.playbacks, s)
}
func (f *fakeNowPlaying) Clear() { f.clears++ }
func (f *fakeNowPlaying) OnCommand(fn func(mygo.MediaCommand, time.Duration)) func() {
	id := f.nextID
	f.nextID++
	f.handlers[id] = fn
	return func() { delete(f.handlers, id) }
}

// press sends a media key, as the system does to each handler.
func (f *fakeNowPlaying) press(t *testing.T, cmd mygo.MediaCommand, pos time.Duration) {
	t.Helper()
	if len(f.handlers) != 1 {
		t.Fatalf("media key %v with %d command handlers, want 1", cmd, len(f.handlers))
	}
	for _, fn := range f.handlers {
		fn(cmd, pos)
	}
}

func (f *fakeNowPlaying) last(t *testing.T) mygo.NowPlayingInfo {
	t.Helper()
	if len(f.sets) == 0 {
		t.Fatal("nothing shown in the system's media controls")
	}
	return f.sets[len(f.sets)-1]
}

func hasCommands(c, want mygo.MediaCommand) bool { return c&want == want }

func TestNowPlayingDouyinFeed(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 2)
	p.list[0].v.Desc, p.list[0].v.Duration = "第一条 #话题\n换行", time.Minute
	p.list[1].v.Desc, p.list[1].v.Author = "第二条", "另一位"
	ready(t, p.list[0])
	ready(t, p.list[1])
	host := newFakeNowPlaying()
	a := withRoots(&app{pages: []*page{p}})
	a.nowPlaying.host = host
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	tt.Frame()

	info := host.last(t)
	if len(host.sets) != 1 || len(host.playbacks) != 0 {
		t.Fatalf("frames with nothing changed told the system again: sets=%d playbacks=%d", len(host.sets), len(host.playbacks))
	}
	if info.Title != "第一条 #话题 换行" || info.Artist != "作者" || info.Album != a.modeTitle(modeDouyin) || info.State != mygo.PlaybackPlaying || info.Duration != time.Minute {
		t.Fatalf("shown %+v", info)
	}
	if !hasCommands(info.Commands, mygo.MediaPlay|mygo.MediaPause|mygo.MediaNext|mygo.MediaPrevious|mygo.MediaSeek) || info.Commands&mygo.MediaStop != 0 {
		t.Fatalf("commands = %b", info.Commands)
	}

	host.press(t, mygo.MediaPause, 0)
	if !a.paused || host.playbacks[len(host.playbacks)-1] != mygo.PlaybackPaused {
		t.Fatalf("pause key: paused=%v playbacks=%v", a.paused, host.playbacks)
	}
	host.press(t, mygo.MediaPause, 0) // paused already: nothing to do
	if !a.paused || len(host.playbacks) != 1 {
		t.Fatalf("second pause key: paused=%v playbacks=%v", a.paused, host.playbacks)
	}
	host.press(t, mygo.MediaPlay, 0)
	if a.paused || host.playbacks[len(host.playbacks)-1] != mygo.PlaybackPlaying {
		t.Fatalf("play key: paused=%v playbacks=%v", a.paused, host.playbacks)
	}

	host.press(t, mygo.MediaNext, 0)
	if a.cur().idx != 1 {
		t.Fatalf("next key: idx = %d, want 1", a.cur().idx)
	}
	if info := host.last(t); info.Title != "第二条" || info.Artist != "另一位" {
		t.Fatalf("after next: %+v", info)
	}

	// 老板键 hides the app from the system's controls, and gives the keys back.
	a.bossHidden = true
	a.syncNowPlaying()
	if host.clears != 1 || len(host.handlers) != 0 {
		t.Fatalf("boss key: clears=%d handlers=%d", host.clears, len(host.handlers))
	}
	a.bossHidden = false
	tt.Frame()
	if len(host.handlers) != 1 || host.last(t).Title != "第二条" {
		t.Fatalf("back from boss key: handlers=%d shown=%+v", len(host.handlers), host.last(t))
	}
}

func TestNowPlayingHongguoEpisodes(t *testing.T) {
	const duration = 2 * time.Minute
	svc := &playerStubHGService{
		resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
			return hg.Playback{
				EpisodeID: epID, Duration: duration,
				Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4"}},
			}, nil
		},
	}
	a, tt, opened, mu := newHGPlayerTestEnv(t, svc, duration)
	host := newFakeNowPlaying()
	a.nowPlaying.host = host
	a.switchMode(modeHongguo)
	a.hgOpenPlayer(hg.Series{ID: "np-series", Title: "总裁的短剧", EpisodeCount: 2}, []hg.Episode{
		{ID: "np-1", Index: 1, Duration: duration},
		{ID: "np-2", Index: 2, Duration: duration},
	}, 0)
	hp := a.hg.player
	waitUntil(t, a, tt, "episode 1 playing", func() bool { return hp.pl.vp != nil && !hp.loading && hp.epIdx == 0 })
	tt.Frame()

	info := host.last(t)
	if info.Title != "总裁的短剧 · 第1集" || info.Album != a.modeTitle(modeHongguo) || info.Duration != duration || info.State != mygo.PlaybackPlaying {
		t.Fatalf("shown %+v", info)
	}
	if !hasCommands(info.Commands, mygo.MediaNext|mygo.MediaSeek) || info.Commands&mygo.MediaPrevious != 0 {
		t.Fatalf("first episode commands = %b", info.Commands)
	}

	host.press(t, mygo.MediaPrevious, 0) // no episode before the first
	if hp.epIdx != 0 || hp.loading {
		t.Fatalf("previous at the first episode moved: epIdx=%d loading=%v", hp.epIdx, hp.loading)
	}
	host.press(t, mygo.MediaSeek, 30*time.Second)
	mu.Lock()
	seeks := slices.Clone((*opened)[0].player.seeks)
	mu.Unlock()
	if !slices.Contains(seeks, 30*time.Second) {
		t.Fatalf("seek from the system's scrubber: seeks=%v", seeks)
	}
	host.press(t, mygo.MediaPause, 0)
	if !hp.paused {
		t.Fatal("pause key did not pause the episode")
	}

	host.press(t, mygo.MediaNext, 0)
	waitUntil(t, a, tt, "episode 2 open", func() bool { return hp.pl.vp != nil && !hp.loading && hp.epIdx == 1 })
	tt.Frame()
	info = host.last(t)
	if info.Title != "总裁的短剧 · 第2集" || !hasCommands(info.Commands, mygo.MediaPrevious) || info.Commands&mygo.MediaNext != 0 {
		t.Fatalf("after next: %+v", info)
	}
	host.press(t, mygo.MediaNext, 0) // no episode after the last
	if hp.epIdx != 1 {
		t.Fatalf("next at the last episode moved to %d", hp.epIdx)
	}
}

// A Bili live room takes the media keys from Ximalaya playing on beside it,
// gives them back once paused, and leaving it gives them to nobody: one
// command handler throughout, none once nothing shows.
func TestNowPlayingBiliLiveHandsOffWithXimalaya(t *testing.T) {
	a, tt, svc, tracker := newXMTestApp(t, nil)
	host := newFakeNowPlaying()
	a.nowPlaying.host = host

	a.switchMode(modeXimalaya)
	waitXM(t, a, tt, "recommend feed", func() bool { return a.xm != nil && a.xm.feedLoaded })
	a.xmOpenAlbum(svc.albums["1001"])
	waitXM(t, a, tt, "album detail & tracks", func() bool {
		top := a.xm.top()
		return top != nil && top.detail != nil && top.detail.detailLoaded && top.detail.tracksLoaded
	})
	a.xmPlayFromDetail(a.xm.top().detail, 199, 0)
	waitXM(t, a, tt, "track 90200 playing", func() bool {
		return a.xm.player.audio != nil && !a.xm.player.loading && a.xm.player.track.ID == "90200"
	})
	if info := host.last(t); info.Title != "第200集 宇宙闪烁" || !hasCommands(info.Commands, mygo.MediaStop|mygo.MediaSeek) {
		t.Fatalf("Ximalaya shown %+v", info)
	}
	clears := host.clears // the feed the test app opened on went as Ximalaya came

	a.switchMode(modeBili)
	if !a.xmActivelyPlaying() || host.last(t).Title != "第200集 宇宙闪烁" {
		t.Fatalf("browsing Bili: xm playing=%v shown=%+v", a.xmActivelyPlaying(), host.last(t))
	}
	vp, err := ui.NewVideoPlayer(still{})
	if err != nil {
		t.Fatal(err)
	}
	a.bili.stack = []*biliPage{{kind: biliPageLive}}
	a.bili.live = &biliLivePlayer{room: bili.LiveRoom{Title: "深夜电台", UName: "主播小王"}, pl: players{vp: vp}}
	a.syncNowPlaying()
	info := host.last(t)
	if info.Title != "深夜电台" || info.Artist != "主播小王" || info.Duration != 0 || info.State != mygo.PlaybackPlaying {
		t.Fatalf("live room shown %+v", info)
	}
	if info.Commands&(mygo.MediaSeek|mygo.MediaNext|mygo.MediaPrevious|mygo.MediaStop) != 0 {
		t.Fatalf("live room commands = %b", info.Commands)
	}

	host.press(t, mygo.MediaPause, 0)
	if !a.bili.live.paused {
		t.Fatal("pause key did not pause the live room")
	}
	if host.last(t).Title != "第200集 宇宙闪烁" {
		t.Fatalf("paused room kept the keys from Ximalaya: %+v", host.last(t))
	}

	host.press(t, mygo.MediaStop, 0)
	if a.xm.player.active || tracker.last().Playing() {
		t.Fatal("stop key did not stop Ximalaya")
	}
	if info := host.last(t); info.Title != "深夜电台" || info.State != mygo.PlaybackPaused {
		t.Fatalf("after Ximalaya stopped: %+v", info)
	}

	a.bili.stack, a.bili.live = nil, nil
	tt.Frame()
	if host.clears != clears+1 || len(host.handlers) != 0 { // handing over never cleared in between
		t.Fatalf("leaving the room: clears=%d (from %d) handlers=%d", host.clears, clears, len(host.handlers))
	}
}

func TestNowPlayingSystemMediaControlsCanBeDisabledAndRestored(t *testing.T) {
	t.Parallel()
	p := stub("推荐", 2)
	p.list[0].v.Desc, p.list[1].v.Desc = "第一条", "第二条"
	ready(t, p.list[0])
	ready(t, p.list[1])
	host := newFakeNowPlaying()
	a := withRoots(&app{pages: []*page{p}})
	a.nowPlaying.host = host
	tt := newTester(a)
	tt.Frame()
	if len(host.handlers) != 1 || len(host.sets) != 1 {
		t.Fatalf("default media controls: handlers=%d sets=%d, want one each", len(host.handlers), len(host.sets))
	}

	a.setSystemMediaControls(false)
	if len(host.handlers) != 0 || host.clears != 1 {
		t.Fatalf("disabling media controls: handlers=%d clears=%d, want 0 and 1", len(host.handlers), host.clears)
	}
	sets := len(host.sets)
	a.step(1)
	tt.Frame()
	if len(host.sets) != sets || len(host.handlers) != 0 || host.clears != 1 {
		t.Fatalf("media controls while disabled: handlers=%d clears=%d sets=%d", len(host.handlers), host.clears, len(host.sets))
	}

	a.setSystemMediaControls(true)
	if len(host.handlers) != 1 || len(host.sets) != sets+1 || host.last(t).Title != "第二条" {
		t.Fatalf("restoring media controls: handlers=%d sets=%d last=%+v", len(host.handlers), len(host.sets), host.last(t))
	}
}

// noCommands is the system's media controls less their commands: a handler
// registered there would stay for good, and keep every test's app in memory.
type noCommands struct{ *mygo.NowPlayingModule }

func (noCommands) OnCommand(func(mygo.MediaCommand, time.Duration)) (off func()) { return func() {} }

func init() { nowPlayingSystem = noCommands{mygo.NowPlaying} }
