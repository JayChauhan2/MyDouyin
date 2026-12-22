package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/hg"
)

// #1277: When cloud watch history omits episode_cnt (EpisodeCount == 0) while
// 我的追剧 / update snapshots / detailCache know EpisodeCount, 最近观看 must
// still recognize those completed dramas so both views report matching watched
// drama and episode totals.
func TestHGWatchedSummaryReconcilesMissingEpisodeCount1277(t *testing.T) {
	t.Parallel()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg
	h.auth.signedIn = true

	now := time.Now()
	// 1. Followed drama whose CloudFavorites has EpisodeCount=80, but CloudHistory
	//    returned EpisodeCount=0 (episode_cnt omitted by full_field=false).
	sFav := hg.Series{ID: "7701", Title: "逆袭归来", EpisodeCount: 80}
	// 2. Unfollowed drama whose CloudHistory returned EpisodeCount=0, while
	//    updates.byID has LatestEpisodes=60.
	sUpd := hg.Series{ID: "7702", Title: "医圣下山", EpisodeCount: 0}
	// 3. Unfollowed drama whose CloudHistory returned EpisodeCount=0, while
	//    detailCache has EpisodeCount=45.
	sDet := hg.Series{ID: "7703", Title: "盛世长歌", EpisodeCount: 0}

	h.auth.favs = []hg.CloudFavorite{
		{Series: sFav, CollectedAt: now.Add(-2 * time.Hour)},
	}
	h.auth.setCloudHistory([]hg.CloudProgress{
		{Series: hg.Series{ID: sFav.ID, Title: sFav.Title}, EpisodeID: "e80", EpisodeIndex: 80, EpisodeCount: 0, UpdatedAt: now.Add(-1 * time.Hour)},
		{Series: sUpd, EpisodeID: "e60", EpisodeIndex: 60, EpisodeCount: 0, UpdatedAt: now.Add(-3 * time.Hour)},
		{Series: sDet, EpisodeID: "e45", EpisodeIndex: 45, EpisodeCount: 0, UpdatedAt: now.Add(-4 * time.Hour)},
	})
	h.updates.byID = map[string]hgTrackSnapshot{
		sUpd.ID: {LatestEpisodes: 60},
	}
	h.detailCache[sDet.ID] = &hgDetailCacheEntry{
		series: hg.Series{ID: sDet.ID, Title: sDet.Title, EpisodeCount: 45},
	}
	h.trackRev++

	a.hgSelectRoot(hgRootTrack)
	tt.Frame()

	// 我的追剧 has sFav completed: 1 drama, 80 episodes.
	hgShows(t, tt, []string{"我的追剧 (1)", "已看完 (1)", "已看完：1 部，共 80 集"}, nil)

	// 最近观看 has all 3 completed (80 + 60 + 45 = 185 episodes) instead of dropping
	// them into 未看完 due to EpisodeCount == 0.
	hgClick(t, tt, "最近观看 (3)")
	hgShows(t, tt, []string{"已看完 (3)", "已看完：3 部，共 185 集"}, nil)
}

// #1277: Multi-season dramas where CloudHistory omits AlbumID while 我的追剧
// supplies AlbumID must group and count consistently across both views.
func TestHGWatchedSummaryMultiSeasonAlbumParity1277(t *testing.T) {
	t.Parallel()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg
	h.auth.signedIn = true

	now := time.Now()
	// Two seasons with distinct titles linked only by AlbumID from CloudFavorites.
	s1 := hg.Series{ID: "8801", Title: "苍穹纪·启程", AlbumID: "alb-cq", EpisodeCount: 30}
	s2 := hg.Series{ID: "8802", Title: "苍穹纪·破晓", AlbumID: "alb-cq", EpisodeCount: 40}

	h.auth.favs = []hg.CloudFavorite{
		{Series: s1, CollectedAt: now.Add(-2 * time.Hour)},
		{Series: s2, CollectedAt: now.Add(-1 * time.Hour)},
	}
	// CloudHistory omits AlbumID and EpisodeCount on s1, and has s2 still in progress.
	h.auth.setCloudHistory([]hg.CloudProgress{
		{Series: hg.Series{ID: s1.ID, Title: s1.Title}, EpisodeID: "s1-30", EpisodeIndex: 30, EpisodeCount: 0, UpdatedAt: now.Add(-2 * time.Hour)},
		{Series: hg.Series{ID: s2.ID, Title: s2.Title}, EpisodeID: "s2-10", EpisodeIndex: 10, EpisodeCount: 40, Position: 15 * time.Second, UpdatedAt: now.Add(-1 * time.Hour)},
	})
	h.trackRev++

	a.hgSelectRoot(hgRootTrack)
	tt.Frame()

	// While s2 is unfinished, BOTH 我的追剧 and 最近观看 fold s1+s2 by AlbumID
	// and still count finished s1 (1 season, 30 episodes) consistently (#1315).
	hgShows(t, tt, []string{"已看完 (1)", "已看完：1 部，共 30 集"}, nil)
	hgClick(t, tt, "最近观看 (2)")
	hgShows(t, tt, []string{"已看完 (1)", "已看完：1 部，共 30 集"}, nil)

	// Once s2 finishes, both tabs agree on 2 completed seasons and 70 total episodes.
	h.auth.setCloudHistory([]hg.CloudProgress{
		{Series: hg.Series{ID: s1.ID, Title: s1.Title}, EpisodeID: "s1-30", EpisodeIndex: 30, EpisodeCount: 0, UpdatedAt: now.Add(-2 * time.Hour)},
		{Series: hg.Series{ID: s2.ID, Title: s2.Title}, EpisodeID: "s2-40", EpisodeIndex: 40, EpisodeCount: 40, Position: time.Minute, Duration: time.Minute, UpdatedAt: now},
	})
	h.trackRev++
	tt.Frame()
	hgShows(t, tt, []string{"已看完 (2)", "已看完：2 部，共 70 集"}, nil)
	hgClick(t, tt, "我的追剧 (2)")
	hgShows(t, tt, []string{"已看完 (2)", "已看完：2 部，共 70 集"}, nil)
}

// #1277: Single-episode completion parity between hgMergedProgress (我的追剧)
// and hgMergeHistory (最近观看) when local record lacks Duration while cloud
// has PlayedThrough duration at the same episode index.
func TestHGWatchedSummarySingleEpisodeDurationParity1277(t *testing.T) {
	t.Parallel()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg
	h.auth.signedIn = true

	now := time.Now()
	single := hg.Series{ID: "9901", Title: "单集精选", EpisodeCount: 1}
	if _, err := h.hist.ToggleFavorite(single); err != nil {
		t.Fatal(err)
	}
	// Local record saved ep 1 at 58s with Duration=0 (unknown duration locally).
	_ = h.hist.RecordProgress(single, hg.Episode{ID: "ep1", Index: 1, Duration: 0}, 58*time.Second)
	// Cloud record is at the exact same position (58s) with Duration=60s (PlayedThrough=true).
	h.auth.setCloudHistory([]hg.CloudProgress{
		{Series: single, EpisodeID: "ep1", EpisodeIndex: 1, EpisodeCount: 1, Position: 58 * time.Second, Duration: 60 * time.Second, UpdatedAt: now.Add(-time.Minute)},
	})
	h.trackRev++

	a.hgSelectRoot(hgRootTrack)
	tt.Frame()

	hgShows(t, tt, []string{"已看完 (1)", "已看完：1 部，共 1 集"}, nil)
	hgClick(t, tt, "最近观看 (1)")
	hgShows(t, tt, []string{"已看完 (1)", "已看完：1 部，共 1 集"}, nil)
}

// #1277: Followed completed dramas survive local non-favorite history pruning
// and stay counted identically across 我的追剧 and 最近观看, while hgWatchedSummary
// deduplicates any repeated SeriesID entries.
func TestHGWatchedSummaryDedupeAndFollowedRetention1277(t *testing.T) {
	t.Parallel()
	dramas, eps := hgWatchedSummary([]hgTrackEntry{
		{WatchEntry: hg.WatchEntry{SeriesID: "dup-1", EpisodeCount: 50, EpisodeIndex: 50}},
		{WatchEntry: hg.WatchEntry{SeriesID: "dup-1", EpisodeCount: 50, EpisodeIndex: 50}},
		{WatchEntry: hg.WatchEntry{SeriesID: "u-2", EpisodeCount: 30, EpisodeIndex: 30}},
	})
	if dramas != 2 || eps != 80 {
		t.Fatalf("hgWatchedSummary dedupe = (%d, %d), want (2, 80)", dramas, eps)
	}

	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg

	// Follow and finish 3 dramas first, then watch >205 unfollowed unfinished dramas
	// to trigger local non-favorite pruning. Followed completed dramas must remain
	// in both 我的追剧 and 最近观看 with identical completed counts.
	for i := 1; i <= 3; i++ {
		s := hg.Series{ID: fmt.Sprintf("fav-%d", i), Title: fmt.Sprintf("追完剧%d", i), EpisodeCount: 20}
		if _, err := h.hist.ToggleFavorite(s); err != nil {
			t.Fatal(err)
		}
		_ = h.hist.RecordProgress(s, hg.Episode{ID: fmt.Sprintf("f%d-20", i), Index: 20, Duration: time.Minute}, time.Minute)
	}
	for i := 1; i <= 205; i++ {
		s := hg.Series{ID: fmt.Sprintf("unfav-%03d", i), Title: fmt.Sprintf("路过剧%d", i), EpisodeCount: 40}
		_ = h.hist.RecordProgressAsync(s, hg.Episode{ID: fmt.Sprintf("u%d-1", i), Index: 1, Duration: time.Minute}, 10*time.Second)
	}
	h.trackRev++

	a.hgSelectRoot(hgRootTrack)
	tt.Frame()
	hgShows(t, tt, []string{"已看完 (3)", "已看完：3 部，共 60 集"}, nil)

	hgClick(t, tt, "最近观看 (203)")
	hgShows(t, tt, []string{"已看完 (3)", "已看完：3 部，共 60 集"}, nil)
}
