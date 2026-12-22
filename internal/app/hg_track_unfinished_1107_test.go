package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/hg"
)

// #1107: under 未看完 a drama part watched still files whole, but its count
// and its expanded seasons are only those left to watch: a season watched to
// its last episode stays out, and 全部 still lists every season.
func TestHGTrackUnfinishedListsSeasonsLeft1107(t *testing.T) {
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
			a.switchMode(modeHongguo)
			tt.Frame()
			h := a.hg
			ep := func(i int) hg.Episode { return hg.Episode{ID: fmt.Sprintf("e%d", i), Index: i, Duration: time.Minute} }
			for _, p := range []struct {
				s   hg.Series
				ep  hg.Episode
				pos time.Duration
			}{
				{hg.Series{ID: "single", Title: "单季看完", EpisodeCount: 2}, ep(2), time.Minute},
				{hg.Series{ID: "s1", Title: "三季剧第1季", EpisodeCount: 2}, ep(2), time.Minute},
				{hg.Series{ID: "s2", Title: "三季剧第2季", EpisodeCount: 2}, ep(2), 20 * time.Second},
				{hg.Series{ID: "s3", Title: "三季剧第3季", EpisodeCount: 2}, ep(1), 20 * time.Second},
			} {
				if err := h.hist.RecordProgress(p.s, p.ep, p.pos); err != nil {
					t.Fatal(err)
				}
			}
			h.trackRev++
			a.setHGTrackWaterfall(waterfall)
			a.hgSelectRoot(hgRootTrack)
			tt.Frame()
			click := func(s string) {
				t.Helper()
				if err := tt.Click(s); err != nil {
					t.Fatalf("%v: %q", err, tt.Texts())
				}
				tt.Frame()
			}
			shows := func(want, not []string) {
				t.Helper()
				for _, s := range want {
					if !tt.HasText(s) {
						t.Fatalf("lacks %q: %q", s, tt.Texts())
					}
				}
				for _, s := range not {
					if tt.HasText(s) {
						t.Fatalf("shows %q: %q", s, tt.Texts())
					}
				}
			}

			click("最近观看 (4)")
			shows([]string{"全部 (4)", "未看完 (1)", "已看完 (3)"}, nil)
			click("未看完 (1)")
			click("展开 1 季")
			shows([]string{"三季剧第3季"}, []string{"三季剧第1季", "三季剧第2季", "单季看完"})
			click("全部 (4)")
			shows([]string{"三季剧第1季", "三季剧第2季", "三季剧第3季", "单季看完"}, nil)
		})
	}
}
