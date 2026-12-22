package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/hg"
	"github.com/egoist/mygo/ui"
)

// hgFanrenEnv signs in a drama of five seasons watched on the account, each
// at the hour after the one before unless at says otherwise: seasons whose
// episode is 20 of 20 are watched through, the others part way.
func hgFanrenEnv(t *testing.T, waterfall bool, eps [5]int, at [5]int) (*app, *ui.Tester, []hg.Series) {
	t.Helper()
	a, tt, _, _ := newHGPlayerTestEnv(t, &playerStubHGService{}, time.Minute)
	a.switchMode(modeHongguo)
	tt.Frame()
	h := a.hg
	h.auth.signedIn = true
	titles := []string{"凡人百世书", "凡人百世书第二季", "凡人百世书第三季", "凡人百世书第四季", "凡人百世书第五季"}
	seasons := make([]hg.Series, len(titles))
	var watched []hg.CloudProgress
	base := time.Unix(1_700_000_000, 0)
	for i, title := range titles {
		seasons[i] = hg.Series{ID: fmt.Sprintf("fr%d", i+1), Title: title, AlbumID: "fanren", EpisodeCount: 20}
		if eps[i] == 0 {
			continue
		}
		p := hg.CloudProgress{Series: seasons[i], EpisodeIndex: eps[i], EpisodeCount: 20, UpdatedAt: base.Add(time.Duration(at[i]) * time.Hour)}
		if eps[i] < 20 {
			p.Position = 30 * time.Second
		}
		watched = append(watched, p)
	}
	h.auth.setCloudHistory(watched)
	a.setHGTrackWaterfall(waterfall)
	a.hgSelectRoot(hgRootTrack)
	tt.Frame()
	return a, tt, seasons
}

func hgClick(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	if err := tt.Click(s); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
}

func hgShows(t *testing.T, tt *ui.Tester, want, not []string) {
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

// #1142: under 最近观看 → 未看完 a drama's card speaks for a season left to
// watch, not for a finished one it showed under 全部, and 继续观看 plays it.
func TestHGTrackUnfinishedCardSpeaksForSeasonLeft1142(t *testing.T) {
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			// Season 1 watched last, through; season 5 part way before it.
			a, tt, _ := hgFanrenEnv(t, waterfall, [5]int{20, 20, 20, 20, 3}, [5]int{9, 1, 2, 3, 4})
			hgClick(t, tt, "最近观看 (5)")
			hgShows(t, tt, []string{"全部 (5)", "未看完 (1)", "已看完 (4)", "第1季 · 已看完"}, nil)

			hgClick(t, tt, "未看完 (1)")
			hgShows(t, tt, []string{"第5季 · 看到第 3 集", "共 5 季"}, []string{"已看完 ·", "第1季 · 已看完"})
			hgClick(t, tt, "展开 1 季")
			hgShows(t, tt, []string{"凡人百世书第五季"}, []string{"凡人百世书第二季", "凡人百世书第四季"})

			hgClick(t, tt, "继续观看")
			if hp := a.hg.player; hp == nil || hp.series.ID != "fr5" {
				t.Fatalf("继续观看 under 未看完 opened %+v, want season 5", hp)
			}
		})
	}
}

// #1146: a drama whose seasons followed are all watched through files under
// 我的追剧 → 已看完 and 有更新, never 未看完, even with a later season begun
// but not followed and flagged 有新季; its 继续观看 still plays that season.
func TestHGTrackFollowedSeasonsDoneStayOutOfUnfinished1146(t *testing.T) {
	for _, waterfall := range []bool{false, true} {
		t.Run(fmt.Sprintf("waterfall=%v", waterfall), func(t *testing.T) {
			a, tt, seasons := hgFanrenEnv(t, waterfall, [5]int{20, 20, 20, 20, 3}, [5]int{0, 1, 2, 3, 4})
			h := a.hg
			for _, s := range seasons[:4] {
				a.hgSetFavorite(s, true)
			}
			h.updates.byID["fr4"] = hgTrackSnapshot{NewSeasonID: "fr5", NewSeasonTitle: "凡人百世书第五季"}
			h.trackRev++
			tt.Frame()
			hgClick(t, tt, "我的追剧 (4)")
			hgShows(t, tt, []string{"全部 (4)", "未看完 (0)", "已看完 (4)", "有更新 (1)"}, nil)

			hgClick(t, tt, "未看完 (0)")
			hgShows(t, tt, []string{"没有未看完的剧集"}, []string{"凡人百世书", "· 已看完"})

			hgClick(t, tt, "已看完 (4)")
			hgShows(t, tt, []string{"凡人百世书", "共 4 季", "第4季 · 已看完"}, nil)
			hgClick(t, tt, "继续观看")
			if hp := h.player; hp == nil || hp.series.ID != "fr5" {
				t.Fatalf("继续观看 opened %+v, want season 5, begun but not followed", hp)
			}
		})
	}
}

// #1146: a drama with one followed season left to watch lists only that one
// under 未看完, counted alone.
func TestHGTrackUnfinishedListsOnlyFollowedSeasonsLeft1146(t *testing.T) {
	a, tt, seasons := hgFanrenEnv(t, false, [5]int{20, 20, 5, 0, 0}, [5]int{0, 1, 2, 0, 0})
	for _, s := range seasons[:4] {
		a.hgSetFavorite(s, true)
	}
	a.hg.trackRev++
	tt.Frame()
	hgClick(t, tt, "我的追剧 (4)")
	hgShows(t, tt, []string{"全部 (4)", "未看完 (2)", "已看完 (2)"}, nil)
	hgClick(t, tt, "未看完 (2)")
	hgShows(t, tt, []string{"共 4 季", "第3季 · 看到第 5 集"}, []string{"· 已看完"})
	hgClick(t, tt, "展开 2 季")
	hgShows(t, tt, []string{"凡人百世书第三季", "凡人百世书第四季", "第4季 查看剧集"}, []string{"凡人百世书第二季", "第1季", "第2季"})
}
