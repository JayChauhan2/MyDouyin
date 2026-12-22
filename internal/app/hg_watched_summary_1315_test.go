package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/hg"
)

// #1315: When a user follows and finishes seasons 1..k of multi-season dramas
// (6 seasons, 625 episodes) and also opens/starts unfollowed next seasons in
// 最近观看, 最近观看 must NOT drop those 6 finished seasons from 已看完.
// Both 我的追剧 and 最近观看 must report the exact same watched drama count
// and episode sum, and clicking 继续观看 from 已看完 still resumes the unfinished
// season.
func TestHGWatchedSummaryUnfollowedNextSeasonParity1315(t *testing.T) {
	t.Parallel()
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
			a.switchMode(modeHongguo)
			tt.Frame()
			h := a.hg
			h.auth.signedIn = true

			now := time.Now()
			// Standalone finished drama (100 eps).
			solo := hg.Series{ID: "1315-solo", Title: "独角戏", EpisodeCount: 100}
			// Multi-season drama A: S1..S4 followed & finished (4 seasons, 405 eps),
			// S5 NOT followed and only watched to ep 3 in 最近观看.
			aSeasons := []hg.Series{
				{ID: "1315-a1", Title: "长青录第一季", AlbumID: "alb-a", EpisodeCount: 100},
				{ID: "1315-a2", Title: "长青录第二季", AlbumID: "alb-a", EpisodeCount: 100},
				{ID: "1315-a3", Title: "长青录第三季", AlbumID: "alb-a", EpisodeCount: 105},
				{ID: "1315-a4", Title: "长青录第四季", AlbumID: "alb-a", EpisodeCount: 100},
				{ID: "1315-a5", Title: "长青录第五季", AlbumID: "alb-a", EpisodeCount: 100},
			}
			// Multi-season drama B: S1..S2 followed & finished (2 seasons, 220 eps),
			// S3 NOT followed and glanced at ep 1 in 最近观看.
			bSeasons := []hg.Series{
				{ID: "1315-b1", Title: "苍澜传第一季", AlbumID: "alb-b", EpisodeCount: 110},
				{ID: "1315-b2", Title: "苍澜传第二季", AlbumID: "alb-b", EpisodeCount: 110},
				{ID: "1315-b3", Title: "苍澜传第三季", AlbumID: "alb-b", EpisodeCount: 100},
			}

			favs := []hg.CloudFavorite{{Series: solo, CollectedAt: now.Add(-10 * time.Hour)}}
			hist := []hg.CloudProgress{{
				Series: solo, EpisodeID: "solo-100", EpisodeIndex: 100, EpisodeCount: 100,
				Duration: time.Minute, Position: time.Minute, UpdatedAt: now.Add(-9 * time.Hour),
			}}
			for i, s := range aSeasons {
				if i < 4 {
					favs = append(favs, hg.CloudFavorite{Series: s, CollectedAt: now.Add(-time.Duration(8-i) * time.Hour)})
					hist = append(hist, hg.CloudProgress{
						Series: s, EpisodeID: fmt.Sprintf("a%d-end", i+1), EpisodeIndex: s.EpisodeCount, EpisodeCount: s.EpisodeCount,
						Duration: time.Minute, Position: time.Minute, UpdatedAt: now.Add(-time.Duration(8-i) * time.Hour),
					})
				} else {
					hist = append(hist, hg.CloudProgress{
						Series: s, EpisodeID: "a5-3", EpisodeIndex: 3, EpisodeCount: s.EpisodeCount,
						Duration: time.Minute, Position: 15 * time.Second, UpdatedAt: now.Add(-10 * time.Minute),
					})
				}
			}
			for i, s := range bSeasons {
				if i < 2 {
					favs = append(favs, hg.CloudFavorite{Series: s, CollectedAt: now.Add(-time.Duration(3-i) * time.Hour)})
					hist = append(hist, hg.CloudProgress{
						Series: s, EpisodeID: fmt.Sprintf("b%d-end", i+1), EpisodeIndex: s.EpisodeCount, EpisodeCount: s.EpisodeCount,
						Duration: time.Minute, Position: time.Minute, UpdatedAt: now.Add(-time.Duration(3-i) * time.Hour),
					})
				} else {
					hist = append(hist, hg.CloudProgress{
						Series: s, EpisodeID: "b3-1", EpisodeIndex: 1, EpisodeCount: s.EpisodeCount,
						Duration: time.Minute, Position: 5 * time.Second, UpdatedAt: now.Add(-5 * time.Minute),
					})
				}
			}

			h.auth.favs = favs
			h.auth.favLoaded = true
			h.auth.setCloudHistory(hist)
			a.setHGTrackWaterfall(waterfall)
			a.hgSelectRoot(hgRootTrack)
			tt.Frame()

			// Total followed & finished: 1 + 4 + 2 = 7 dramas/seasons, 100 + 405 + 220 = 725 episodes.
			hgShows(t, tt, []string{"我的追剧 (7)", "全部 (7)", "未看完 (0)", "已看完 (7)", "已看完：7 部，共 725 集"}, nil)

			// 最近观看 has all 9 watched seasons (7 finished + 2 unfollowed unfinished).
			// Previously the 6 multi-season finished entries vanished, reporting 已看完 (1) / 100 集.
			hgClick(t, tt, "最近观看 (9)")
			hgShows(t, tt, []string{"全部 (9)", "未看完 (2)", "已看完 (7)", "已看完：7 部，共 725 集"}, nil)

			// Expanding under 已看完 lists only the finished seasons, never the unfinished S5.
			hgClick(t, tt, "已看完 (7)")
			hgShows(t, tt, []string{"长青录", "第4季 · 已看完", "苍澜传", "第2季 · 已看完", "独角戏"}, []string{"看到第 3 集", "看到第 1 集"})
			hgClick(t, tt, "展开 4 季")
			hgShows(t, tt, []string{"长青录第一季", "长青录第四季"}, []string{"长青录第五季"})

			// Clicking 继续观看 on the multi-season card under 已看完 resumes the unfinished season.
			hgClick(t, tt, "继续观看")
			if hp := h.player; hp == nil || (hp.series.ID != "1315-a5" && hp.series.ID != "1315-b3") {
				t.Fatalf("继续观看 from 已看完 opened %+v, want unfinished next season (1315-a5 or 1315-b3)", hp)
			}
			a.hgStopPlayer()
		})
	}
}

// #1315: Reverse multi-season asymmetry — S1 is followed and finished while S2
// is followed but never started (so S2 is in 我的追剧 only, absent from 最近观看).
// Both tabs must still agree on S1 as finished.
func TestHGWatchedSummaryFollowedUnstartedSeasonParity1315(t *testing.T) {
	t.Parallel()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg

	s1 := hg.Series{ID: "1315-u1", Title: "青云志第1季", AlbumID: "qy", EpisodeCount: 80}
	s2 := hg.Series{ID: "1315-u2", Title: "青云志第2季", AlbumID: "qy", EpisodeCount: 60}
	for _, s := range []hg.Series{s1, s2} {
		if _, err := h.hist.ToggleFavorite(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.hist.RecordProgress(s1, hg.Episode{ID: "u1-80", Index: 80, Duration: time.Minute}, time.Minute); err != nil {
		t.Fatal(err)
	}
	h.trackRev++

	a.hgSelectRoot(hgRootTrack)
	tt.Frame()

	hgShows(t, tt, []string{"我的追剧 (2)", "全部 (2)", "未看完 (1)", "已看完 (1)", "已看完：1 部，共 80 集"}, nil)
	hgClick(t, tt, "最近观看 (1)")
	hgShows(t, tt, []string{"全部 (1)", "未看完 (0)", "已看完 (1)", "已看完：1 部，共 80 集"}, nil)
}

// #1315: EpisodeCount parity across 我的追剧 and 最近观看 when:
//  1. updates.byID discovers newly released episodes (80 -> 90) on a previously finished drama;
//  2. local progress is ahead of cloud with local EpisodeCount == 0 while cloud reports a
//     higher EpisodeCount (85) than the stale favorite row (80).
func TestHGWatchedSummaryUpdatedEpisodeCountAndLocalAheadParity1315(t *testing.T) {
	t.Parallel()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg
	h.auth.signedIn = true

	now := time.Now()
	updated := hg.Series{ID: "1315-upd", Title: "连载更新剧", EpisodeCount: 80}
	localAhead := hg.Series{ID: "1315-ahead", Title: "本地领先剧", EpisodeCount: 0}
	done := hg.Series{ID: "1315-done", Title: "稳妥完结剧", EpisodeCount: 50}

	h.auth.favs = []hg.CloudFavorite{
		{Series: updated, CollectedAt: now.Add(-3 * time.Hour)},
		{Series: hg.Series{ID: localAhead.ID, Title: localAhead.Title, EpisodeCount: 80}, CollectedAt: now.Add(-2 * time.Hour)},
		{Series: done, CollectedAt: now.Add(-1 * time.Hour)},
	}
	// localAhead is watched to ep 80 locally with EpisodeCount=0 (ahead of cloud ep 70),
	// while cloud knows the full series now has 85 episodes.
	if err := h.hist.RecordProgress(localAhead, hg.Episode{ID: "la-80", Index: 80, Duration: time.Minute}, time.Minute); err != nil {
		t.Fatal(err)
	}
	h.auth.setCloudHistory([]hg.CloudProgress{
		{Series: updated, EpisodeID: "u-80", EpisodeIndex: 80, EpisodeCount: 80, Duration: time.Minute, Position: time.Minute, UpdatedAt: now.Add(-3 * time.Hour)},
		{Series: hg.Series{ID: localAhead.ID, Title: localAhead.Title, EpisodeCount: 85}, EpisodeID: "la-70", EpisodeIndex: 70, EpisodeCount: 85, Duration: time.Minute, Position: 10 * time.Second, UpdatedAt: now.Add(-2 * time.Hour)},
		{Series: done, EpisodeID: "d-50", EpisodeIndex: 50, EpisodeCount: 50, Duration: time.Minute, Position: time.Minute, UpdatedAt: now.Add(-1 * time.Hour)},
	})
	h.updates.byID[updated.ID] = hgTrackSnapshot{SeenEpisodes: 80, LatestEpisodes: 90}
	h.trackRev++

	a.hgSelectRoot(hgRootTrack)
	tt.Frame()

	// Only "稳妥完结剧" (50 eps) is genuinely finished; both tabs must agree on 1 drama, 50 episodes.
	hgShows(t, tt, []string{"我的追剧 (3)", "未看完 (2)", "已看完 (1)", "已看完：1 部，共 50 集"}, nil)
	hgClick(t, tt, "最近观看 (3)")
	hgShows(t, tt, []string{"未看完 (2)", "已看完 (1)", "已看完：1 部，共 50 集"}, nil)
}
