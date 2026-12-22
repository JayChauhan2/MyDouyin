package releasecheck

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

func TestReleaseComparison(t *testing.T) {
	for _, tc := range []struct {
		current, latest string
		newer           bool
	}{
		{"0.3.9", "v0.3.10", true}, {"v1.0.0", "1.0.0", false},
		{"1.0.0", "0.9.9", false}, {"1.0.0-rc.1", "1.0.0", true},
		{"dev", "1.0.0", false}, {"1.0.0", "broken", false},
	} {
		client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			return response(200, `{"version":"`+tc.latest+`","notes":" 修复播放 "}`), nil
		})}
		got := fetch(client, "https://example.org", tc.current)
		if got.Current != tc.current || got.Newer != tc.newer || (got.Notes == "修复播放") != tc.newer {
			t.Errorf("%+v returned %+v", tc, got)
		}
	}
}

func TestMirrorCacheAndRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		original := http.DefaultTransport
		defer func() { http.DefaultTransport = original }()
		offline := false
		calls := 0
		http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Header.Get("Cache-Control") != "no-cache" {
				t.Error("missing cache bypass")
			}
			if offline {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			switch r.URL.String() {
			case "https://github.com/margbug01/MyDouyin/releases/latest/download/companion-latest.json":
				return response(200, `{"version":"1.2.3","packages":{}}`), nil
			default:
				t.Fatalf("unexpected URL %s", r.URL)
				return nil, nil
			}
		})
		h := New("1.0.0", "companion-latest.json")
		check := func(path, latest string, wantMinCalls int) int {
			t.Helper()
			before := calls
			w := httptest.NewRecorder()
			h(w, httptest.NewRequest("GET", path, nil))
			var got result
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Current != "1.0.0" || got.Latest != latest || got.Newer != (latest != "") {
				t.Fatalf("%s: body=%s err=%v", path, w.Body, err)
			}
			delta := calls - before
			if delta < wantMinCalls {
				t.Fatalf("%s: made %d calls, want at least %d", path, delta, wantMinCalls)
			}
			return delta
		}
		if d := check("/", "1.2.3", 1); d != 1 {
			t.Fatalf("initial check made %d calls, want 1 (github 200)", d)
		}
		if d := check("/", "1.2.3", 0); d != 0 {
			t.Fatalf("cached check made %d calls, want 0", d)
		}

		// All mirrors stall offline: must finish within checkTimeout and cache empty result.
		offline = true
		start := time.Now()
		check("/?force=1", "", 1)
		if time.Since(start) > checkTimeout+time.Second {
			t.Fatalf("offline check took %v, exceeded deadline %v", time.Since(start), checkTimeout)
		}
		if d := check("/", "", 0); d != 0 {
			t.Fatalf("cached offline check made %d calls, want 0", d)
		}
		time.Sleep(16 * time.Minute)
		check("/", "", 1)
	})
}

func TestReleaseCheckFallsBackToChinaGitHubMirror(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		original := http.DefaultTransport
		defer func() { http.DefaultTransport = original }()
		var hosts []string
		http.DefaultTransport = transport(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.URL.Host)
			if r.Header.Get("Cache-Control") != "no-cache" {
				t.Errorf("%s missing Cache-Control: no-cache", r.URL)
			}
			switch r.URL.Host {
			case "github.com":
				<-r.Context().Done()
				return nil, r.Context().Err()
			case "gh-proxy.org":
				return response(200, `{"version":"1.3.0","notes":"镜像可用"}`), nil
			default:
				return nil, errors.New("unexpected host " + r.URL.Host)
			}
		})

		h := New("1.0.0", "companion-latest.json")
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("GET", "/", nil))
		var got result
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !got.Newer || got.Latest != "1.3.0" || got.Notes != "镜像可用" {
			t.Fatalf("got = %+v, want latest 1.3.0", got)
		}

		// Forced refresh reuses sticky gh-proxy.org directly without re-stalling on primary/github.
		hosts = nil
		w2 := httptest.NewRecorder()
		h(w2, httptest.NewRequest("GET", "/?force=1", nil))
		if len(hosts) != 1 || hosts[0] != "gh-proxy.org" {
			t.Fatalf("forced refresh hosts = %v, want [gh-proxy.org]", hosts)
		}
	})
}
