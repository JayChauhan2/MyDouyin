package app

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"douyin/internal/hg"
	"github.com/egoist/mygo/ui"
)

// #1238: 追剧's header bar shows the live watched drama/season count and total
// episodes matching the 已看完 filter pill, updating automatically as dramas or
// seasons finish or rewind across 我的追剧 and 最近观看, list and waterfall.
func TestHGTrackWatchedSummaryLiveUpdate1238(t *testing.T) {
	t.Parallel()
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			svc := &playerStubHGService{
				resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
					return hg.Playback{
						EpisodeID: epID,
						Duration:  time.Minute,
						ExpiresAt: time.Now().Add(10 * time.Minute),
						Streams:   []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 720}},
					}, nil
				},
			}
			a, tt, opened, mu := newHGPlayerTestEnv(t, svc, time.Minute)
			a.switchMode(modeHongguo)
			tt.Frame()
			h := a.hg

			// Seed: one finished drama (60 eps), one in-progress drama (2 eps),
			// and one two-season drama (S1 20 eps finished, S2 30 eps in progress).
			doneA := hg.Series{ID: "w-a", Title: "逆袭完结篇", EpisodeCount: 60}
			wipB := hg.Series{ID: "w-b", Title: "新漫剧", EpisodeCount: 2}
			s1 := hg.Series{ID: "w-s1", Title: "苍穹传第1季", AlbumID: "cq", EpisodeCount: 20}
			s2 := hg.Series{ID: "w-s2", Title: "苍穹传第2季", AlbumID: "cq", EpisodeCount: 30}
			recentOnly := hg.Series{ID: "w-r", Title: "顺手看完", EpisodeCount: 15}
			for _, s := range []hg.Series{doneA, wipB, s1, s2} {
				if _, err := h.hist.ToggleFavorite(s); err != nil {
					t.Fatal(err)
				}
			}
			_ = h.hist.RecordProgress(doneA, hg.Episode{ID: "a60", Index: 60, Duration: time.Minute}, time.Minute)
			_ = h.hist.RecordProgress(wipB, hg.Episode{ID: "b1", Index: 1, Duration: time.Minute}, 15*time.Second)
			_ = h.hist.RecordProgress(s1, hg.Episode{ID: "s1-20", Index: 20, Duration: time.Minute}, time.Minute)
			_ = h.hist.RecordProgress(s2, hg.Episode{ID: "s2-10", Index: 10, Duration: time.Minute}, 20*time.Second)
			_ = h.hist.RecordProgress(recentOnly, hg.Episode{ID: "r15", Index: 15, Duration: time.Minute}, time.Minute)
			h.trackRev++

			a.setHGTrackWaterfall(waterfall)
			a.hgSelectRoot(hgRootTrack)
			tt.Frame()

			// Initially doneA (60) and s1 (20) are watched in 我的追剧 (#1315 keeps
			// finished seasons of a partially-watched multi-season drama in 已看完).
			hgShows(t, tt, []string{"已看完 (2)", "已看完：2 部，共 80 集"}, nil)

			// Summary stays visible under 未看完 and 已看完 filters too.
			hgClick(t, tt, "未看完 (2)")
			hgShows(t, tt, []string{"已看完：2 部，共 80 集"}, nil)
			hgClick(t, tt, "全部 (4)")

			// Finish wipB's final episode through the real player: summary updates automatically.
			a.hgOpenPlayer(wipB, []hg.Episode{
				{ID: "b1", Index: 1, Duration: time.Minute},
				{ID: "b2", Index: 2, Duration: time.Minute},
			}, 1)
			tt.Frame()
			waitUntil(t, a, tt, "b2 playing", func() bool {
				return h.player != nil && h.player.epIdx == 1 && h.player.pl.vp != nil && !h.player.loading
			})
			mu.Lock()
			vp := (*opened)[len(*opened)-1].player
			mu.Unlock()
			vp.setErr(io.EOF)
			tt.Frame()
			if !h.player.finished {
				t.Fatal("final episode of wipB did not finish")
			}
			a.hgStopPlayer()
			a.hgSelectRoot(hgRootTrack)
			tt.Frame()
			hgShows(t, tt, []string{"已看完 (3)", "已看完：3 部，共 82 集"}, nil)

			// Finish season 2 of 苍穹传: s2 enters 已看完 (+1 season, +30 eps).
			_ = h.hist.RecordProgress(s2, hg.Episode{ID: "s2-30", Index: 30, Duration: time.Minute}, 25*time.Second)
			h.trackRev++
			tt.Frame()
			hgShows(t, tt, []string{"已看完 (4)", "已看完：4 部，共 112 集"}, nil)

			// 最近观看 includes recentOnly as well (+1 drama, +15 eps).
			hgClick(t, tt, "最近观看 (5)")
			hgShows(t, tt, []string{"已看完 (5)", "已看完：5 部，共 127 集"}, nil)

			// Rewinding doneA removes it from 已看完 and decrements both counters live.
			_ = h.hist.Rewind(doneA, hg.Episode{ID: "a10", Index: 10, Duration: time.Minute}, 5*time.Second)
			h.trackRev++
			tt.Frame()
			hgShows(t, tt, []string{"已看完 (4)", "已看完：4 部，共 67 集"}, nil)
		})
	}
}

// #1238: narrow windows keep the layout toggle inside the viewport while
// displaying the watched summary, and episode fallback + English translation work.
func TestHGTrackWatchedSummaryNarrowAndFallback1238(t *testing.T) {
	t.Parallel()
	dramas, eps := hgWatchedSummary([]hgTrackEntry{
		{WatchEntry: hg.WatchEntry{SeriesID: "a", EpisodeCount: 40, EpisodeIndex: 40}},
		{WatchEntry: hg.WatchEntry{SeriesID: "b", EpisodeCount: 0, EpisodeIndex: 18}},
	})
	if dramas != 2 || eps != 58 {
		t.Fatalf("hgWatchedSummary = (%d, %d), want (2, 58)", dramas, eps)
	}
	if got := english("已看完：5 部，共 100 集"); got != "Watched: 5 dramas, 100 episodes" {
		t.Fatalf("English = %q", got)
	}

	store, err := hg.NewHistoryStore("")
	if err != nil {
		t.Fatal(err)
	}
	s := hg.Series{ID: "n1", Title: "窄屏剧", EpisodeCount: 24}
	_, _ = store.ToggleFavorite(s)
	_ = store.RecordProgress(s, hg.Episode{ID: "e24", Index: 24, Duration: time.Minute}, time.Minute)
	h := &hgApp{hist: store}
	a := &app{hg: h}
	const narrowW = 680
	tt := ui.NewTester(func(c *ui.Context) { a.hgTrackView(c, h) }, narrowW, 600)
	tt.Frame()

	if !tt.HasText("已看完：1 部，共 24 集") {
		t.Fatalf("missing watched summary on narrow window: %q", tt.Texts())
	}
	r, ok := tt.Find("瀑布流视图")
	if !ok || r.X+r.W > narrowW {
		t.Fatalf("layout toggle pushed out of narrow window: rect=%+v ok=%v", r, ok)
	}
}
