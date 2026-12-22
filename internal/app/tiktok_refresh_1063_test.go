package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"douyin/internal/dy"
	"douyin/internal/media"
	"douyin/internal/tiktok"
)

// ttDetailWeb is TikTok's WebView: it answers /api/item/detail/ with
// detail, and holds the cookies jar.
type ttDetailWeb struct {
	mu      sync.Mutex
	detail  string
	jar     []dy.Cookie
	details int
}

func (w *ttDetailWeb) Eval(_ context.Context, js string) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !strings.Contains(js, "/api/item/detail/") {
		return nil, errors.New("unexpected call")
	}
	w.details++
	return json.Marshal(map[string]any{"status": 200, "contentType": "application/json", "text": w.detail})
}

func (w *ttDetailWeb) Load(context.Context, string, bool) error { return nil }

func (w *ttDetailWeb) Cookies() ([]dy.Cookie, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]dy.Cookie(nil), w.jar...), nil
}

// #1063: a TikTok video whose signed address answers 403 is fetched again
// from TikTok, not Douyin, with the WebView's cookies taken first, and plays
// from the new address with the new tt_chain_token; one that still answers
// 403 is not fetched again.
func TestTikTokRefreshesForbiddenVideoOnce(t *testing.T) {
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	var stale, fresh atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/expired" {
			stale.Add(1)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fresh.Add(1)
		if !strings.Contains(r.Header.Get("Cookie"), "tt_chain_token=fresh") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, path)
	}))
	defer cdn.Close()
	freshURL := cdn.URL + "/fresh.mp4"

	for _, tc := range []struct {
		name  string
		chain string // the WebView's tt_chain_token
		plays bool
	}{
		{"new cookie", "fresh", true},
		{"still refused", "stale", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			stale.Store(0)
			fresh.Store(0)
			tt, err := tiktok.New()
			if err != nil {
				t.Fatal(err)
			}
			if err := tt.SaveCookies([]dy.Cookie{{Name: "sessionid", Value: "s", Domain: ".tiktok.com"}, {Name: "tt_chain_token", Value: "stale", Domain: ".tiktok.com"}}); err != nil {
				t.Fatal(err)
			}
			web := &ttDetailWeb{
				detail: fmt.Sprintf(`{"statusCode":0,"itemInfo":{"itemStruct":{"id":"7","video":{"playAddr":%q}}}}`, freshURL),
				jar:    []dy.Cookie{{Name: "sessionid", Value: "s", Domain: ".tiktok.com"}, {Name: "tt_chain_token", Value: tc.chain, Domain: ".tiktok.com"}},
			}
			tt.SetWeb(web)
			douyin, douyinAsked := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			})

			s := &slot{v: dy.Video{ID: "7", PlayURL: cdn.URL + "/expired"}}
			p := &page{list: []*slot{s}, done: true}
			a := withRoots(&app{mode: modeTikTok, tt: tt, c: douyin, pages: []*page{p}, posted: make(chan func(), 16)})
			defer a.release(s)
			a.prepare(s)
			drain(t, a, func() bool { return !s.loading })

			if web.details != 1 || len(douyinAsked()) != 0 || stale.Load() != 1 || fresh.Load() == 0 {
				t.Fatalf("TikTok details %d, Douyin asked %d, expired requests %d, fresh %d", web.details, len(douyinAsked()), stale.Load(), fresh.Load())
			}
			if tc.plays {
				if runtime.GOOS == "linux" && testing.Short() {
					t.Skip("fetched from the new address; GStreamer runtime is skipped in short Linux CI")
				}
				if s.err != nil || s.vp == nil || s.v.PlayURL != freshURL {
					t.Fatalf("not played from the new address: err=%v vp=%v url=%q", s.err, s.vp, s.v.PlayURL)
				}
				return
			}
			if !errors.Is(s.err, media.ErrSourceForbidden) || s.vp != nil {
				t.Fatalf("still refused: err=%v vp=%v", s.err, s.vp)
			}
			// It stays failed: nothing is fetched again until the user retries.
			a.prepare(s)
			if s.loading || web.details != 1 {
				t.Fatalf("fetched again: loading=%v details=%d", s.loading, web.details)
			}
		})
	}
}
