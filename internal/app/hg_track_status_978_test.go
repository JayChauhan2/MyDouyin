package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/hg"
)

func trackEntry(id, title, album string) hgTrackEntry {
	return hgTrackEntry{WatchEntry: hg.WatchEntry{SeriesID: id, Title: title}, AlbumID: album}
}

// groupTitles is each group of entries as its members' titles.
func groupTitles(entries []hgTrackEntry) [][]string {
	var out [][]string
	for _, g := range hgGroupTrackEntries(entries) {
		var titles []string
		for _, m := range g.Members {
			titles = append(titles, m.Item.Title)
		}
		out = append(out, titles)
	}
	return out
}

// #978: the seasons of one drama fold into one card, however the titles
// number them, and Hongguo's album id "0", which is no album, neither folds
// two dramas together nor keeps a season from its drama.
func TestHGSeasonsFoldTogether978(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []hgTrackEntry
		groups  int
	}{
		{"第1季/第2季", []hgTrackEntry{trackEntry("1", "闪婚老公第1季", ""), trackEntry("2", "闪婚老公第2季", "")}, 1},
		{"第一部/第二部", []hgTrackEntry{trackEntry("1", "闪婚老公第一部", ""), trackEntry("2", "闪婚老公第二部", "")}, 1},
		{"：第二季", []hgTrackEntry{trackEntry("1", "闪婚老公", ""), trackEntry("2", "闪婚老公：第二季", "")}, 1},
		{"空格 第二季", []hgTrackEntry{trackEntry("1", "闪婚老公 第一季", ""), trackEntry("2", "闪婚老公 第二季", "")}, 1},
		{"album 0 beside an album", []hgTrackEntry{trackEntry("1", "闪婚老公 第1季", "0"), trackEntry("2", "闪婚老公 第2季", "77")}, 1},
		{"untitled season of album 0", []hgTrackEntry{trackEntry("1", "闪婚老公", "0"), trackEntry("2", "闪婚老公第二季", "77")}, 1},
		{"two dramas of album 0", []hgTrackEntry{trackEntry("1", "甲剧", "0"), trackEntry("2", "乙剧", "0")}, 2},
		{"two albums", []hgTrackEntry{trackEntry("1", "甲剧", "71"), trackEntry("2", "乙剧", "72")}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := groupTitles(tc.entries); len(got) != tc.groups {
				t.Fatalf("groups %q, want %d", got, tc.groups)
			}
		})
	}
}

// #978, #1107, #1315: a drama stays folded under 全部, lists only its
// unfinished seasons under 未看完, and keeps its finished seasons under 已看完
// so len(未看完)+len(已看完) == len(全部) and finished seasons are never lost.
func TestHGTrackSplitKeepsSeasonsTogether978(t *testing.T) {
	s1 := trackEntry("1", "双季剧第1季", "")
	s1.EpisodeIndex, s1.EpisodeCount, s1.Finished = 2, 2, true
	s2 := trackEntry("2", "双季剧第2季", "")
	s2.EpisodeIndex, s2.EpisodeCount, s2.Position = 1, 2, 30*time.Second
	done := trackEntry("3", "看完了", "")
	done.EpisodeIndex, done.EpisodeCount, done.Finished = 2, 2, true
	split, groups := hgSplitTrack([]hgTrackEntry{s2, done, s1})
	counts := [3]int{len(split[0]), len(split[1]), len(split[2])}
	if counts != [3]int{3, 1, 2} { // 未看完 counts s2, 已看完 counts done + s1 (#1107, #1315)
		t.Fatalf("entries under 全部 / 未看完 / 已看完: %v", counts)
	}
	if len(groups[1]) != 1 || len(groups[1][0].All) != 2 || len(groups[1][0].Members) != 1 {
		t.Fatalf("未看完 %+v", groups[1])
	}
	if len(groups[2]) != 2 || len(groups[2][0].All) != 2 || len(groups[2][0].Members) != 1 || groups[2][0].Primary.Item.SeriesID != "1" || groups[2][1].Primary.Item.Title != "看完了" {
		t.Fatalf("已看完 %+v", groups[2])
	}
	if len(groups[0]) != 2 {
		t.Fatalf("全部: %d groups", len(groups[0]))
	}
}

// #978: 我的追剧's four statuses, the same on a card as in the list: 查看剧集
// for a drama not started, 继续观看 for one under way, 已看完 for one watched
// with no new season reserved, 已追剧 for one watched whose new season is
// reserved and still to come. Expanded, each season says its own.
func TestHGTrackStatusesCardAndList978(t *testing.T) {
	ep := func(i int) hg.Episode { return hg.Episode{ID: fmt.Sprintf("e%d", i), Index: i, Duration: time.Minute} }
	type progress struct {
		series hg.Series
		ep     hg.Episode
		pos    time.Duration
	}
	for _, tc := range []struct {
		name     string
		follow   []hg.Series
		watch    []progress
		reserve  string // the title of a season to come
		out      bool   // that season out already
		want     string
		seasons  []string // expanded, each season's button
		resumeID string   // what 继续观看 plays
	}{
		{name: "not started", follow: []hg.Series{{ID: "n", Title: "新追的剧", EpisodeCount: 2}}, want: "查看剧集"},
		{name: "part way", follow: []hg.Series{{ID: "w", Title: "看一半", EpisodeCount: 2}},
			watch: []progress{{hg.Series{ID: "w", EpisodeCount: 2}, ep(1), 20 * time.Second}}, want: "继续观看", resumeID: "w"},
		{name: "watched", follow: []hg.Series{{ID: "d", Title: "全看完", EpisodeCount: 2}},
			watch: []progress{{hg.Series{ID: "d", EpisodeCount: 2}, ep(2), time.Minute}}, want: "已看完"},
		{name: "watched, new season out", follow: []hg.Series{{ID: "o", Title: "新季已上线", EpisodeCount: 2}},
			watch:   []progress{{hg.Series{ID: "o", EpisodeCount: 2}, ep(2), time.Minute}},
			reserve: "新季已上线第二季", out: true, want: "已看完"},
		{name: "watched, new season reserved", follow: []hg.Series{{ID: "f", Title: "等新季", EpisodeCount: 2}},
			watch:   []progress{{hg.Series{ID: "f", EpisodeCount: 2}, ep(2), time.Minute}},
			reserve: "等新季第二季", want: "已追剧"},
		{name: "seasons", follow: []hg.Series{{ID: "s1", Title: "双季剧第1季", EpisodeCount: 2}, {ID: "s2", Title: "双季剧第2季", EpisodeCount: 2}},
			watch: []progress{
				{hg.Series{ID: "s1", EpisodeCount: 2}, ep(2), time.Minute},
				{hg.Series{ID: "s2", EpisodeCount: 2}, ep(1), 20 * time.Second},
			}, want: "继续观看", seasons: []string{"第1季 已看完", "第2季 继续观看"}, resumeID: "s2"},
		{name: "seasons all watched, next reserved", follow: []hg.Series{{ID: "t1", Title: "三季剧第1季", EpisodeCount: 2}, {ID: "t2", Title: "三季剧第2季", EpisodeCount: 2}},
			watch: []progress{
				{hg.Series{ID: "t1", EpisodeCount: 2}, ep(2), time.Minute},
				{hg.Series{ID: "t2", EpisodeCount: 2}, ep(2), time.Minute},
			}, reserve: "三季剧第3季", want: "已追剧", seasons: []string{"第1季 已看完", "第2季 已看完"}},
	} {
		for _, waterfall := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/waterfall=%v", tc.name, waterfall), func(t *testing.T) {
				a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
				a.switchMode(modeHongguo)
				tt.Frame()
				h := a.hg
				for _, s := range tc.follow {
					if _, err := h.hist.ToggleFavorite(s); err != nil {
						t.Fatal(err)
					}
				}
				for _, p := range tc.watch {
					if err := h.hist.RecordProgress(p.series, p.ep, p.pos); err != nil {
						t.Fatal(err)
					}
				}
				if tc.reserve != "" {
					now := time.Now()
					if err := h.res.Reserve(hg.ReservationEntry{SeriesID: "r-" + tc.reserve, Title: tc.reserve, ExpectedText: "12月20日上线"}, now); err != nil {
						t.Fatal(err)
					}
					if tc.out {
						if _, _, err := h.res.MarkOnline("r-"+tc.reserve, 2, now); err != nil {
							t.Fatal(err)
						}
					}
				}
				h.trackRev++
				h.resRev++
				a.setHGTrackWaterfall(waterfall)
				a.hgSelectRoot(hgRootTrack)
				tt.Frame()

				if !tt.HasText(tc.want) {
					t.Fatalf("lacks %q: %q", tc.want, tt.Texts())
				}
				for _, other := range []string{"查看剧集", "继续观看", "已追剧"} {
					if other != tc.want && tt.HasText(other) {
						t.Fatalf("shows %q beside %q: %q", other, tc.want, tt.Texts())
					}
				}
				if len(tc.seasons) > 0 {
					if err := tt.Click(fmt.Sprintf("展开 %d 季", len(tc.seasons))); err != nil {
						t.Fatalf("%v: %q", err, tt.Texts())
					}
					tt.Frame()
					for _, s := range tc.seasons {
						if !tt.HasText(s) {
							t.Fatalf("expanded lacks %q: %q", s, tt.Texts())
						}
					}
					if err := tt.Click("收起"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
				}
				if tc.resumeID != "" {
					if err := tt.Click("继续观看"); err != nil {
						t.Fatalf("%v: %q", err, tt.Texts())
					}
					tt.Frame()
					if top := h.top(); top == nil || top.kind != hgPagePlayer || top.seriesID != tc.resumeID {
						t.Fatalf("继续观看 opened %+v, want the player of %s", top, tc.resumeID)
					}
					a.hgStopPlayer()
				}
			})
		}
	}
}
