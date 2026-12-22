package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// #979: 懂片帝 remembers where an episode stopped across restarts, lists it in the shared history,
// and opening the series again (from 继续观看 or a new search) goes on from that episode and second,
// from the start when it was barely begun or played through.
func TestDongpianProgressResumesAcrossRestart(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:5.0,\n/ok/seg0.ts\n#EXT-X-ENDLIST\n")
	}))
	t.Cleanup(cdn.Close)
	data := t.TempDir()
	open := func() *Core {
		t.Helper()
		c, err := Start(data, t.TempDir(), Config{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Stop)
		registerFakeDongpian(t, c, cdn.URL)
		return c
	}
	detail := func(c *Core) Detail {
		t.Helper()
		var det Detail
		if st := call(t, c, "GET", "/api/v1/modes/dongpian/detail?id=av_fanren_s1", nil, &det); st != http.StatusOK {
			t.Fatalf("detail status = %d", st)
		}
		return det
	}
	// What the app reports: the card names the episode playing (PlaybackController.reportProgress).
	report := func(c *Core, card MediaCard, ep, pos, dur int) {
		t.Helper()
		card.Episode, card.ProgressSec, card.DurationSec = ep+1, pos, dur
		if st := call(t, c, "POST", "/api/v1/play/progress", ProgressReport{
			Source: ModeDongpian, ID: "av_fanren_s1", EpisodeIndex: ep, PositionSec: pos, DurationSec: dur, Card: card,
		}, nil); st != http.StatusOK {
			t.Fatalf("progress status = %d", st)
		}
	}
	// The plugin's own history is written after the answer; wait until the detail reads it.
	awaitDetail := func(c *Core, ok func(Detail) bool) Detail {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			det := detail(c)
			if ok(det) || time.Now().After(deadline) {
				return det
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	// Episode 2 plays on the line it was watched on; the fake's bytevod-lv5 line answers every
	// episode as episode 2, so episode 1 plays on the first line.
	playResume := func(c *Core, det Detail, ep int) int {
		t.Helper()
		route := map[int]int{0: 0, 1: 3}[ep]
		s, _ := playAndFetch(t, c, PlayRequest{
			Source: ModeDongpian, ID: "av_fanren_s1", RouteID: det.Routes[route].ID,
			EpisodeIndex: ep, EpisodeID: det.Routes[route].Episodes[ep].ID,
		})
		return s.ResumePositionSec
	}

	c := open()
	first := detail(c)
	card := first.Card
	playAndFetch(t, c, PlayRequest{
		Source: ModeDongpian, ID: "av_fanren_s1", RouteID: "bytevod-lv5", EpisodeIndex: 1, EpisodeID: first.Routes[3].Episodes[1].ID,
	})
	report(c, card, 1, 315, 1440)
	awaitDetail(c, func(d Detail) bool { return d.ResumePositionSec == 315 })
	c.Stop()

	c = open()
	det := detail(c)
	if det.ResumeEpisodeIndex != 1 || det.ResumePositionSec != 315 || det.ResumeRouteID != "bytevod-lv5" {
		t.Fatalf("detail after restart = route:%q ep:%d pos:%d", det.ResumeRouteID, det.ResumeEpisodeIndex, det.ResumePositionSec)
	}
	var hist struct {
		Items []MediaCard `json:"items"`
	}
	if st := call(t, c, "GET", "/api/v1/hub/history?limit=5", nil, &hist); st != http.StatusOK || len(hist.Items) == 0 {
		t.Fatalf("hub history: st=%d items=%+v", st, hist.Items)
	}
	if got := hist.Items[0]; got.Source != ModeDongpian || got.ID != "av_fanren_s1" || got.Episode != 2 || got.ProgressSec != 315 {
		t.Fatalf("继续观看 card = %+v", got)
	}
	if got := playResume(c, det, 1); got != 315 {
		t.Fatalf("play ep 2 resumes at %d, want 315", got)
	}
	if got := playResume(c, det, 0); got != 0 {
		t.Fatalf("play ep 1 resumes at %d, want 0", got)
	}

	for _, tc := range []struct {
		name     string
		pos, dur int
	}{
		{"last 5%", 1400, 1440},
		{"last 5s of a short one", 56, 60},
		{"barely begun", 4, 1440},
	} {
		report(c, card, 1, tc.pos, tc.dur)
		det = awaitDetail(c, func(d Detail) bool { return d.ResumePositionSec == 0 })
		if det.ResumeEpisodeIndex != 1 || det.ResumePositionSec != 0 {
			t.Fatalf("%s: detail resume = ep:%d pos:%d, want ep 2 from the start", tc.name, det.ResumeEpisodeIndex, det.ResumePositionSec)
		}
		if got := playResume(c, det, 1); got != 0 {
			t.Fatalf("%s: play resumes at %d, want 0", tc.name, got)
		}
		report(c, card, 1, 315, 1440)
		awaitDetail(c, func(d Detail) bool { return d.ResumePositionSec == 315 })
	}
}

type slowReporter struct {
	adapter
	got chan int
}

func (s slowReporter) Report(_ context.Context, r ProgressReport) error {
	if r.PositionSec == 315 {
		time.Sleep(50 * time.Millisecond)
	}
	s.got <- r.PositionSec
	return nil
}

// The site still busy with an older position hears of the newer one after it,
// so playing over from the start does not come back to where it was.
func TestPlayReportsReachTheModeInOrder(t *testing.T) {
	c := &Core{}
	s := slowReporter{got: make(chan int, 3)}
	want := []int{315, 4, 9}
	for _, pos := range want {
		c.profileMu.RLock()
		c.reportInOrder(s, ProgressReport{Source: ModeDongpian, PositionSec: pos})
	}
	c.profileMu.Lock() // every report has let go of it
	defer c.profileMu.Unlock()
	for _, pos := range want {
		if got := <-s.got; got != pos {
			t.Fatalf("reported %d, want %d of %v", got, pos, want)
		}
	}
}

func TestResumeSecStartsOverWhenBarelyBegunOrPlayedThrough(t *testing.T) {
	for _, tc := range []struct{ pos, dur, want int }{
		{0, 0, 0}, {5, 100, 0}, {6, 100, 6}, {94, 100, 94}, {95, 100, 0},
		{1367, 1440, 1367}, {1368, 1440, 0}, {54, 60, 54}, {55, 60, 0}, {300, 0, 300},
	} {
		if got := resumeSec(tc.pos, tc.dur); got != tc.want {
			t.Errorf("resumeSec(%d, %d) = %d, want %d", tc.pos, tc.dur, got, tc.want)
		}
	}
}
