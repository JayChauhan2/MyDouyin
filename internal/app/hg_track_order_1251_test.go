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

// hgTrackCardBefore reports whether title a appears ahead of title b in the
// rendered 追剧 list (top-to-bottom) or waterfall grid (row-major).
func hgTrackCardBefore(t *testing.T, tt *ui.Tester, waterfall bool, a, b string) bool {
	t.Helper()
	ra, okA := tt.Find(a)
	rb, okB := tt.Find(b)
	shown := func(r ui.Rect) bool { return r.W > 0 && r.H > 0 }
	if !okA || !okB || !shown(ra) || !shown(rb) {
		return false
	}
	if waterfall {
		if ra.Y != rb.Y {
			return ra.Y < rb.Y
		}
		return ra.X < rb.X
	}
	return ra.Y < rb.Y
}

func assertHGTrackOrder(t *testing.T, tt *ui.Tester, waterfall bool, want []string) {
	t.Helper()
	for i := 0; i+1 < len(want); i++ {
		if !hgTrackCardBefore(t, tt, waterfall, want[i], want[i+1]) {
			ra, okA := tt.Find(want[i])
			rb, okB := tt.Find(want[i+1])
			t.Fatalf("waterfall=%v: expected %q before %q (got %+v/%v vs %+v/%v); order=%v texts=%q",
				waterfall, want[i], want[i+1], ra, okA, rb, okB, want, tt.Texts())
		}
	}
}

// #1251: in 我的追剧 → 全部, unwatched / in-progress / newly-updated dramas
// always appear ahead of completed dramas while keeping within-group order,
// updating automatically as dramas finish or receive new episodes / seasons.
// 最近观看 stays chronological and filter counts + #1238 watched summary stay intact.
func TestHGMyFollowingAllOrdersUnwatchedBeforeCompleted1251(t *testing.T) {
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

			now := time.Now()
			doneNew := hg.Series{ID: "ord-dn", Title: "完结新收藏", EpisodeCount: 20}
			wipFirst := hg.Series{ID: "ord-w1", Title: "在追漫剧甲", EpisodeCount: 2}
			doneMid := hg.Series{ID: "ord-dm", Title: "完结中收藏", EpisodeCount: 30}
			unstarted := hg.Series{ID: "ord-u2", Title: "未开看漫剧乙", EpisodeCount: 15}
			doneOld := hg.Series{ID: "ord-do", Title: "完结老收藏", EpisodeCount: 10}
			recentWip := hg.Series{ID: "ord-rw", Title: "最近未看完", EpisodeCount: 10}

			// Seed cloud favorites with collect times so completed dramas are
			// interleaved ahead of unwatched ones in raw shelf order.
			h.auth.signedIn = true
			h.auth.favLoaded = true
			h.auth.favs = []hg.CloudFavorite{
				{Series: doneNew, CollectedAt: now.Add(-1 * time.Hour)},
				{Series: wipFirst, CollectedAt: now.Add(-2 * time.Hour)},
				{Series: doneMid, CollectedAt: now.Add(-3 * time.Hour)},
				{Series: unstarted, CollectedAt: now.Add(-4 * time.Hour)},
				{Series: doneOld, CollectedAt: now.Add(-5 * time.Hour)},
			}
			// Cloud history timestamps make doneNew the most recently watched,
			// followed by wipFirst, recentWip (unwatched, not followed), doneMid, doneOld.
			h.auth.setCloudHistory([]hg.CloudProgress{
				{Series: doneNew, EpisodeID: "dn20", EpisodeIndex: 20, EpisodeCount: 20, Duration: time.Minute, Position: time.Minute, UpdatedAt: now.Add(-5 * time.Minute)},
				{Series: wipFirst, EpisodeID: "w1-1", EpisodeIndex: 1, EpisodeCount: 2, Duration: time.Minute, Position: 15 * time.Second, UpdatedAt: now.Add(-10 * time.Minute)},
				{Series: recentWip, EpisodeID: "rw1", EpisodeIndex: 1, EpisodeCount: 10, Duration: time.Minute, Position: 15 * time.Second, UpdatedAt: now.Add(-15 * time.Minute)},
				{Series: doneMid, EpisodeID: "dm30", EpisodeIndex: 30, EpisodeCount: 30, Duration: time.Minute, Position: time.Minute, UpdatedAt: now.Add(-20 * time.Minute)},
				{Series: doneOld, EpisodeID: "do10", EpisodeIndex: 10, EpisodeCount: 10, Duration: time.Minute, Position: time.Minute, UpdatedAt: now.Add(-30 * time.Minute)},
			})

			a.setHGTrackWaterfall(waterfall)
			a.hgSelectRoot(hgRootTrack)
			tt.Frame()

			// 1. Initial 我的追剧 → 全部: unwatched first (in collect-time order),
			// then completed (in collect-time order). Counts & #1238 summary intact.
			hgShows(t, tt, []string{"全部 (5)", "未看完 (2)", "已看完 (3)", "已看完：3 部，共 60 集"}, nil)
			assertHGTrackOrder(t, tt, waterfall, []string{
				wipFirst.Title, unstarted.Title,
				doneNew.Title, doneMid.Title, doneOld.Title,
			})

			// 2. Finish wipFirst's final episode via the real player: it moves
			// automatically into the completed section below unstarted while
			// preserving collect-time order among completed dramas.
			a.hgOpenPlayer(wipFirst, []hg.Episode{
				{ID: "w1-1", Index: 1, Duration: time.Minute},
				{ID: "w1-2", Index: 2, Duration: time.Minute},
			}, 1)
			tt.Frame()
			waitUntil(t, a, tt, "w1-2 playing", func() bool {
				return h.player != nil && h.player.epIdx == 1 && h.player.pl.vp != nil && !h.player.loading
			})
			mu.Lock()
			vp := (*opened)[len(*opened)-1].player
			mu.Unlock()
			vp.setErr(io.EOF)
			tt.Frame()
			if !h.player.finished {
				t.Fatal("final episode of wipFirst did not finish")
			}
			a.hgStopPlayer()
			a.hgSelectRoot(hgRootTrack)
			tt.Frame()

			hgShows(t, tt, []string{"全部 (5)", "未看完 (1)", "已看完 (4)", "已看完：4 部，共 62 集"}, nil)
			assertHGTrackOrder(t, tt, waterfall, []string{
				unstarted.Title,
				doneNew.Title, wipFirst.Title, doneMid.Title, doneOld.Title,
			})

			// 3. doneOld gets new episodes (10 -> 15): automatically returns to
			// the unwatched section ahead of completed dramas.
			h.updates.byID[doneOld.ID] = hgTrackSnapshot{SeenEpisodes: 10, LatestEpisodes: 10}
			h.applyTrackUpdate(hg.Series{ID: doneOld.ID, EpisodeCount: 15}, nil, nil)
			h.saveTrackUpdates()
			tt.Frame()

			hgShows(t, tt, []string{"全部 (5)", "未看完 (2)", "已看完 (3)", "有更新 (1)", "已看完：3 部，共 52 集"}, nil)
			assertHGTrackOrder(t, tt, waterfall, []string{
				unstarted.Title, doneOld.Title,
				doneNew.Title, wipFirst.Title, doneMid.Title,
			})

			// 4. doneMid gets a new released season (有新季): stays in 已看完
			// per #1146 while lifting ahead of completed dramas in 全部.
			h.updates.byID[doneMid.ID] = hgTrackSnapshot{SeenEpisodes: 30, LatestEpisodes: 30}
			h.applyTrackUpdate(doneMid, []hg.Season{
				{SeriesID: doneMid.ID, Title: doneMid.Title, EpisodeCount: 30},
				{SeriesID: "ord-dm-s2", Title: "完结中收藏第二季", EpisodeCount: 12, ReleaseStatus: hg.ReleaseReleased},
			}, nil)
			h.saveTrackUpdates()
			tt.Frame()

			hgShows(t, tt, []string{"全部 (5)", "未看完 (2)", "已看完 (3)", "有更新 (2)", "已看完：3 部，共 52 集"}, nil)
			assertHGTrackOrder(t, tt, waterfall, []string{
				doneMid.Title, unstarted.Title, doneOld.Title,
				doneNew.Title, wipFirst.Title,
			})

			// 5. 最近观看 stays chronological (finished wipFirst and doneNew remain
			// ahead of older unfinished recentWip) and agrees with 我的追剧 that
			// doneOld (now 10/15 after the update) is unfinished (#1315).
			hgClick(t, tt, "最近观看 (5)")
			hgShows(t, tt, []string{"全部 (5)", "未看完 (2)", "已看完 (3)", "已看完：3 部，共 52 集"}, nil)
			assertHGTrackOrder(t, tt, waterfall, []string{
				wipFirst.Title, doneNew.Title, recentWip.Title, doneMid.Title, doneOld.Title,
			})
		})
	}
}

// #1251: multi-season dramas with any followed season unfinished stay ahead of
// completed dramas in 我的追剧 → 全部, move down once all followed seasons finish,
// and move back up automatically when rewound.
func TestHGMyFollowingAllMultiSeasonAndRewind1251(t *testing.T) {
	t.Parallel()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg

	now := time.Now()
	doneSolo := hg.Series{ID: "ms-solo", Title: "新追完结剧", EpisodeCount: 12}
	s1 := hg.Series{ID: "ms-s1", Title: "星辰录第1季", AlbumID: "xc", EpisodeCount: 20}
	s2 := hg.Series{ID: "ms-s2", Title: "星辰录第2季", AlbumID: "xc", EpisodeCount: 20}
	wipSolo := hg.Series{ID: "ms-wip", Title: "老追未完剧", EpisodeCount: 18}

	h.auth.signedIn = true
	h.auth.favLoaded = true
	h.auth.favs = []hg.CloudFavorite{
		{Series: doneSolo, CollectedAt: now.Add(-1 * time.Hour)},
		{Series: s1, CollectedAt: now.Add(-2 * time.Hour)},
		{Series: s2, CollectedAt: now.Add(-2*time.Hour - time.Minute)},
		{Series: wipSolo, CollectedAt: now.Add(-3 * time.Hour)},
	}
	_ = h.hist.RecordProgress(doneSolo, hg.Episode{ID: "solo12", Index: 12, Duration: time.Minute}, time.Minute)
	_ = h.hist.RecordProgress(s1, hg.Episode{ID: "s1-20", Index: 20, Duration: time.Minute}, time.Minute)
	_ = h.hist.RecordProgress(s2, hg.Episode{ID: "s2-8", Index: 8, Duration: time.Minute}, 20*time.Second)
	_ = h.hist.RecordProgress(wipSolo, hg.Episode{ID: "wip3", Index: 3, Duration: time.Minute}, 10*time.Second)
	h.trackRev++

	a.hgSelectRoot(hgRootTrack)
	tt.Frame()

	// 星辰录 (S2 unfinished) and 老追未完剧 both precede 新追完结剧.
	assertHGTrackOrder(t, tt, false, []string{"星辰录", wipSolo.Title, doneSolo.Title})

	// Finish season 2 of 星辰录: it moves into the completed section after 老追未完剧
	// and after 新追完结剧 (which was collected more recently).
	_ = h.hist.RecordProgress(s2, hg.Episode{ID: "s2-20", Index: 20, Duration: time.Minute}, time.Minute)
	h.trackRev++
	tt.Frame()
	hgShows(t, tt, []string{"未看完 (1)", "已看完 (3)", "已看完：3 部，共 52 集"}, nil)
	assertHGTrackOrder(t, tt, false, []string{wipSolo.Title, doneSolo.Title, "星辰录"})

	// Rewind 新追完结剧 to episode 4: it automatically returns ahead of 星辰录
	// and above 老追未完剧 (preserving collect-time order within unwatched).
	_ = h.hist.Rewind(doneSolo, hg.Episode{ID: "solo4", Index: 4, Duration: time.Minute}, 5*time.Second)
	h.trackRev++
	tt.Frame()
	hgShows(t, tt, []string{"未看完 (2)", "已看完 (2)", "已看完：2 部，共 40 集"}, nil)
	assertHGTrackOrder(t, tt, false, []string{doneSolo.Title, wipSolo.Title, "星辰录"})
}
