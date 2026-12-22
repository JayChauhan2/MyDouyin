package netproxy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type fakeRT struct{ got []string }

func (f *fakeRT) RoundTrip(req *http.Request) (*http.Response, error) {
	f.got = append(f.got, req.URL.String())
	if req.URL.Host == releaseHost {
		return nil, errors.New("connection reset by peer")
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
}

type funcRT func(*http.Request) (*http.Response, error)

func (f funcRT) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestReleaseMirrorFetchesFromGitHub(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"https://mydouyin.pages.dev/mydouyin/update-windows-amd64.json", "https://github.com/margbug01/MyDouyin/releases/latest/download/update-windows-amd64.json"},
		{"https://mydouyin.pages.dev/mydouyin/mydouyin-0.2.76-to-0.2.77-windows-amd64.delta", "https://github.com/margbug01/MyDouyin/releases/latest/download/mydouyin-0.2.76-to-0.2.77-windows-amd64.delta"},
		{"https://mydouyin.pages.dev/mydouyin/mydouyin-0.3.19-windows-amd64.tar.gz", "https://github.com/margbug01/MyDouyin/releases/latest/download/mydouyin-0.3.19-windows-amd64.tar.gz"},
		{"https://mydouyin.pages.dev/mydouyin/tvbox-engine.json", "https://github.com/margbug01/xiugou-tv/releases/latest/download/tvbox-engine.json"},
		{"https://mydouyin.pages.dev/mydouyin/SHA256SUMS", "https://github.com/margbug01/MyDouyin/releases/latest/download/SHA256SUMS"},
		{"https://mydouyin.pages.dev/mydouyin/mobile-latest.json", "https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mobile-latest.json"},
		{"https://mydouyin.pages.dev/mydouyin/mydouyin-tv-0.4.0-arm64-v8a.apk", "https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mydouyin-tv-0.4.0-arm64-v8a.apk"},
		{"https://mydouyin.pages.dev/mydouyin/mydouyin-tv-api22-0.4.0-armeabi-v7a.apk", "https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mydouyin-tv-api22-0.4.0-armeabi-v7a.apk"},
		{"https://mydouyin.pages.dev/mydouyin/mydouyin-ios-0.4.0-unsigned.ipa", "https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mydouyin-ios-0.4.0-unsigned.ipa"},
		{"https://mydouyin.pages.dev/mydouyin/hg-playback.json", ""},
	} {
		f := &fakeRT{}
		req, _ := http.NewRequest(http.MethodGet, tc.url, nil)
		resp, err := WithReleaseMirror(f).RoundTrip(req)
		if tc.want == "" {
			if err == nil || len(f.got) != 1 {
				t.Errorf("%s: want the original error and no retry, got err=%v requests=%v", tc.url, err, f.got)
			}
			continue
		}
		if err != nil || resp.StatusCode != 200 || len(f.got) != 1 || f.got[0] != tc.want {
			t.Errorf("%s: err=%v requests=%v, want only %s", tc.url, err, f.got, tc.want)
		}
	}
}

func TestReleaseMirrorFallsBackWhenPrimaryStallsOrReturnsHTTPError(t *testing.T) {
	t.Setenv(envReleaseBase, "https://"+releaseHost+releasePath)
	const target = "https://mydouyin.pages.dev/mydouyin/SHA256SUMS"
	const mirror = "https://github.com/margbug01/MyDouyin/releases/latest/download/SHA256SUMS"

	t.Run("blackholed primary does not starve GitHub mirror under caller deadline", func(t *testing.T) {
		var got []string
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.String())
			if req.URL.Host == releaseHost {
				<-req.Context().Done()
				return nil, req.Context().Err()
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("sums")), Request: req}, nil
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp.StatusCode != 200 || len(got) != 2 || got[1] != mirror {
			t.Fatalf("stalled primary: resp=%v err=%v requests=%v, want 200 via %s", resp, err, got, mirror)
		}
		resp.Body.Close()
	})

	t.Run("HTTP 522 from primary falls back to GitHub mirror", func(t *testing.T) {
		var got []string
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.String())
			if req.URL.Host == releaseHost {
				return &http.Response{StatusCode: 522, Body: io.NopCloser(strings.NewReader("edge timeout")), Request: req}, nil
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("sums")), Request: req}, nil
		}))
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp.StatusCode != 200 || len(got) != 2 || got[1] != mirror {
			t.Fatalf("HTTP 522 primary: resp=%v err=%v requests=%v, want 200 via %s", resp, err, got, mirror)
		}
		resp.Body.Close()
	})

	t.Run("primary header timeout does not cancel streaming response body after 200 OK", func(t *testing.T) {
		const apk = "https://mydouyin.pages.dev/mydouyin/mydouyin-tv-0.3.1-armeabi-v7a.apk"
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			pr, pw := io.Pipe()
			go func() {
				time.Sleep(150 * time.Millisecond)
				if err := req.Context().Err(); err != nil {
					_ = pw.CloseWithError(err)
					return
				}
				_, _ = pw.Write([]byte("apk-bytes"))
				_ = pw.Close()
			}()
			return &http.Response{StatusCode: 200, Body: pr, Request: req}, nil
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, apk, nil)
		resp, err := rt.RoundTrip(req)
		if err != nil {
			t.Fatalf("RoundTrip error: %v", err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || string(body) != "apk-bytes" {
			t.Fatalf("body read after header timeout: body=%q err=%v, want %q", body, err, "apk-bytes")
		}
	})

	t.Run("subsequent release fetches skip dead primary during cooldown", func(t *testing.T) {
		var got []string
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.String())
			if req.URL.Host == releaseHost {
				return nil, errors.New("connection timed out")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
		}))
		for _, u := range []string{
			"https://mydouyin.pages.dev/mydouyin/SHA256SUMS",
			"https://mydouyin.pages.dev/mydouyin/update-linux-amd64.json",
		} {
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			resp, err := rt.RoundTrip(req)
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("%s: resp=%v err=%v", u, resp, err)
			}
			resp.Body.Close()
		}
		if len(got) != 3 {
			t.Fatalf("expected cooldown to skip dead primary on follow-up fetch, got %d requests: %v", len(got), got)
		}
	})

	t.Run("mutable release manifests bypass intermediary caches on primary and mirror", func(t *testing.T) {
		var sawHeaders []struct{ url, cc, pragma string }
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			sawHeaders = append(sawHeaders, struct{ url, cc, pragma string }{
				url:    req.URL.String(),
				cc:     req.Header.Get("Cache-Control"),
				pragma: req.Header.Get("Pragma"),
			})
			if req.URL.Host == releaseHost && strings.HasSuffix(req.URL.Path, "SHA256SUMS") {
				return nil, errors.New("primary failed")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
		}))
		for _, u := range []string{
			"https://mydouyin.pages.dev/mydouyin/update-windows-amd64.json",
			"https://mydouyin.pages.dev/mydouyin/mobile-latest.json",
			"https://mydouyin.pages.dev/mydouyin/SHA256SUMS",
			"https://mydouyin.pages.dev/mydouyin/mobile-latest.json",
			"https://mydouyin.pages.dev/mydouyin/mydouyin-0.3.12-windows-amd64.tar.gz",
			"https://mydouyin.pages.dev/mydouyin/mydouyin-tv-0.4.0-arm64-v8a.apk",
			"https://mydouyin.pages.dev/mydouyin/mydouyin-ios-0.4.0-unsigned.ipa",
		} {
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			resp, err := rt.RoundTrip(req)
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("%s: resp=%v err=%v", u, resp, err)
			}
			resp.Body.Close()
		}
		if len(sawHeaders) != 8 {
			t.Fatalf("expected 8 requests (desktop manifest + primary mobile-latest + primary/mirror sums + mirror mobile-latest + 3 immutable archives), got %+v", sawHeaders)
		}
		for i := range 5 {
			if sawHeaders[i].cc != "no-cache" || sawHeaders[i].pragma != "no-cache" {
				t.Fatalf("manifest request %d missing no-cache headers: %+v", i, sawHeaders[i])
			}
		}
		if sawHeaders[1].url != "https://mydouyin.pages.dev/mydouyin/mobile-latest.json" {
			t.Fatalf("mobile-latest.json primary url = %s", sawHeaders[1].url)
		}
		if sawHeaders[4].url != "https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mobile-latest.json" {
			t.Fatalf("mobile-latest.json mirror url = %s", sawHeaders[4].url)
		}
		for i := 5; i < 8; i++ {
			if sawHeaders[i].cc != "" || sawHeaders[i].pragma != "" {
				t.Fatalf("immutable archive request %d should not force no-cache: %+v", i, sawHeaders[i])
			}
		}
	})
}

func TestReleaseMirrorMultiMirrorChainAndChinaFallback(t *testing.T) {
	t.Setenv(envReleaseBase, "https://"+releaseHost+releasePath)
	const target = "https://mydouyin.pages.dev/mydouyin/mobile-latest.json"
	const wantGH = "https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mobile-latest.json"
	const wantProxy1 = "https://wget.la/" + wantGH
	const wantProxy2 = "https://gh-proxy.org/" + wantGH

	t.Run("primary refused and direct GitHub blackholed fall back to China mirror within bounded time", func(t *testing.T) {
		var got []string
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.String())
			switch req.URL.Host {
			case releaseHost:
				return nil, errors.New("dial tcp [::1]:443: connect: connection refused")
			case "github.com":
				<-req.Context().Done()
				return nil, req.Context().Err()
			case "wget.la":
				if req.Header.Get("Cache-Control") != "no-cache" || req.Header.Get("Pragma") != "no-cache" {
					t.Errorf("China mirror missing no-cache headers: cc=%q pragma=%q", req.Header.Get("Cache-Control"), req.Header.Get("Pragma"))
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"version":"0.4.11"}`)), Request: req}, nil
			default:
				return nil, errors.New("unexpected mirror " + req.URL.String())
			}
		}))

		ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		defer cancel()
		start := time.Now()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		resp, err := rt.RoundTrip(req)
		elapsed := time.Since(start)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("RoundTrip failed: resp=%v err=%v got=%v", resp, err, got)
		}
		resp.Body.Close()
		if elapsed > 350*time.Millisecond {
			t.Fatalf("fallback took %v, expected bounded failover well within 400ms deadline", elapsed)
		}
		if len(got) != 3 || got[0] != target || got[1] != wantGH || got[2] != wantProxy1 {
			t.Fatalf("attempt order = %v, want [%s %s %s]", got, target, wantGH, wantProxy1)
		}
	})

	t.Run("sticky healthy mirror serves follow-up APK directly without re-hitting dead primary or GitHub", func(t *testing.T) {
		var got []string
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.String())
			switch req.URL.Host {
			case releaseHost, "github.com", "wget.la":
				return nil, errors.New("connection refused")
			case "gh-proxy.org":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
			default:
				return nil, errors.New("unexpected host " + req.URL.Host)
			}
		}))

		req1, _ := http.NewRequest(http.MethodGet, target, nil)
		resp1, err := rt.RoundTrip(req1)
		if err != nil || resp1.StatusCode != 200 {
			t.Fatalf("manifest fetch failed: resp=%v err=%v got=%v", resp1, err, got)
		}
		resp1.Body.Close()
		if len(got) != 4 || got[3] != wantProxy2 {
			t.Fatalf("manifest attempts = %v, want 4th attempt %s", got, wantProxy2)
		}

		// Follow-up APK download should go straight to sticky gh-proxy.org.
		const apk = "https://mydouyin.pages.dev/mydouyin/mydouyin-tv-0.4.11-arm64-v8a.apk"
		const wantAPKProxy = "https://gh-proxy.org/https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mydouyin-tv-0.4.11-arm64-v8a.apk"
		req2, _ := http.NewRequest(http.MethodGet, apk, nil)
		resp2, err := rt.RoundTrip(req2)
		if err != nil || resp2.StatusCode != 200 {
			t.Fatalf("APK fetch failed: resp=%v err=%v got=%v", resp2, err, got)
		}
		resp2.Body.Close()
		if len(got) != 5 || got[4] != wantAPKProxy {
			t.Fatalf("follow-up APK did not use sticky mirror: got=%v, want 5th=%s", got, wantAPKProxy)
		}
	})

	t.Run("sticky mirror remains preferred after dead primary cooldown expires until sticky TTL expires", func(t *testing.T) {
		now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
		var got []string
		m := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			got = append(got, req.URL.Host)
			if req.URL.Host == "wget.la" {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
			}
			return nil, errors.New("unreachable")
		})).(*releaseMirror)
		m.now = func() time.Time { return now }

		req1, _ := http.NewRequest(http.MethodGet, target, nil)
		resp1, err := m.RoundTrip(req1)
		if err != nil {
			t.Fatalf("first fetch: %v", err)
		}
		resp1.Body.Close()
		if len(got) != 3 {
			t.Fatalf("first fetch hosts = %v, want 3", got)
		}

		// Advance past mirrorCooldown (2m) but within stickyMirrorTTL (10m).
		now = now.Add(3 * time.Minute)
		got = nil
		req2, _ := http.NewRequest(http.MethodGet, target, nil)
		resp2, err := m.RoundTrip(req2)
		if err != nil {
			t.Fatalf("sticky fetch: %v", err)
		}
		resp2.Body.Close()
		if len(got) != 1 || got[0] != "wget.la" {
			t.Fatalf("sticky fetch hosts = %v, want [wget.la]", got)
		}

		// Advance past stickyMirrorTTL: primary is probed again.
		now = now.Add(11 * time.Minute)
		got = nil
		req3, _ := http.NewRequest(http.MethodGet, target, nil)
		resp3, err := m.RoundTrip(req3)
		if err != nil {
			t.Fatalf("post-TTL fetch: %v", err)
		}
		resp3.Body.Close()
		if len(got) != 3 || got[0] != releaseHost || got[2] != "wget.la" {
			t.Fatalf("post-TTL fetch hosts = %v, want [%s github.com wget.la]", got, releaseHost)
		}
	})

	t.Run("all mirrors dead returns MirrorError with helpful formatted error and allows retry recovery", func(t *testing.T) {
		online := false
		var attempts int
		rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
			attempts++
			if !online {
				return nil, errors.New("dial tcp [::1]:443: connect: connection refused")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
		}))

		req, _ := http.NewRequest(http.MethodGet, target, nil)
		_, err := rt.RoundTrip(req)
		if err == nil {
			t.Fatal("expected error when all mirrors fail")
		}
		if !IsAllMirrorsUnreachable(err) {
			t.Fatalf("IsAllMirrorsUnreachable(%v) = false, want true", err)
		}
		formatted := FormatReleaseError(err)
		if !strings.Contains(formatted, "所有更新源均不可达") || strings.Contains(formatted, "[::1]:443") {
			t.Fatalf("FormatReleaseError = %q, want concise user-friendly message without raw socket addr", formatted)
		}
		if got := FormatReleaseError(errors.New("boom")); got != "boom" {
			t.Fatalf("FormatReleaseError(non-mirror) = %q, want boom", got)
		}

		// Once network returns, a retry probes fresh even though all mirrors entered cooldown.
		online = true
		attempts = 0
		req2, _ := http.NewRequest(http.MethodGet, target, nil)
		resp, err := rt.RoundTrip(req2)
		if err != nil || resp.StatusCode != 200 || attempts != 1 {
			t.Fatalf("retry after reconnect: resp=%v err=%v attempts=%d", resp, err, attempts)
		}
		resp.Body.Close()
	})
}

func TestReleaseMirrorEnvBaseAndCustomMirrors(t *testing.T) {
	t.Setenv(envReleaseBase, "https://r2-alt.example.com/mydouyin")
	t.Setenv(envReleaseMirrors, "https://m1.example.com/files/, https://m2.example.com/rel , invalid-url")

	const orig = "https://mydouyin.pages.dev/mydouyin/update-darwin-arm64.json"
	var saw []struct{ url, cc, pragma string }
	rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
		saw = append(saw, struct{ url, cc, pragma string }{
			url:    req.URL.String(),
			cc:     req.Header.Get("Cache-Control"),
			pragma: req.Header.Get("Pragma"),
		})
		if req.URL.Host == "m2.example.com" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"version":"0.3.33"}`)), Request: req}, nil
		}
		return nil, errors.New("connection refused")
	}))

	req, _ := http.NewRequest(http.MethodGet, orig, nil)
	resp, err := rt.RoundTrip(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("custom mirror RoundTrip failed: resp=%v err=%v saw=%+v", resp, err, saw)
	}
	resp.Body.Close()

	wantOrder := []string{
		"https://r2-alt.example.com/mydouyin/update-darwin-arm64.json",
		"https://m1.example.com/files/update-darwin-arm64.json",
		"https://m2.example.com/rel/update-darwin-arm64.json",
	}
	if len(saw) != len(wantOrder) {
		t.Fatalf("got %d attempts (%+v), want %v", len(saw), saw, wantOrder)
	}
	for i, w := range wantOrder {
		if saw[i].url != w {
			t.Errorf("attempt %d url = %s, want %s", i, saw[i].url, w)
		}
		if saw[i].cc != "no-cache" || saw[i].pragma != "no-cache" {
			t.Errorf("attempt %d missing no-cache headers: %+v", i, saw[i])
		}
	}

	gotBaseURLs := ReleaseBaseURLs("https://mydouyin.pages.dev/mydouyin/hg-playback.json")
	wantBaseURLs := []string{
		"https://r2-alt.example.com/mydouyin/hg-playback.json",
		"https://m1.example.com/files/hg-playback.json",
		"https://m2.example.com/rel/hg-playback.json",
	}
	if strings.Join(gotBaseURLs, ",") != strings.Join(wantBaseURLs, ",") {
		t.Fatalf("ReleaseBaseURLs = %v, want %v", gotBaseURLs, wantBaseURLs)
	}
}

func TestReleaseMirrorRewritesLegacyImclawdHost(t *testing.T) {
	var got []string
	rt := WithReleaseMirror(funcRT(func(req *http.Request) (*http.Response, error) {
		got = append(got, req.URL.String())
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Request: req}, nil
	}))
	req, _ := http.NewRequest(http.MethodGet, "https://dl.imclawd.tech/mydouyin/mobile-latest.json", nil)
	resp, err := rt.RoundTrip(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("legacy host RoundTrip failed: resp=%v err=%v got=%v", resp, err, got)
	}
	resp.Body.Close()
	if len(got) != 1 || got[0] != "https://github.com/margbug01/MyDouyin/releases/download/mobile-latest/mobile-latest.json" {
		t.Fatalf("legacy host requests = %v, want GitHub", got)
	}
	baseURLs := ReleaseBaseURLs("https://dl.imclawd.tech/mydouyin/hg-playback.json")
	if len(baseURLs) != 1 || baseURLs[0] != "https://mydouyin.pages.dev/mydouyin/hg-playback.json" {
		t.Fatalf("legacy ReleaseBaseURLs = %v, want rewrite to mydouyin.pages.dev", baseURLs)
	}
}

// The website redirects https://mydouyin.pages.dev/mydouyin/<file> for install
// scripts and badges; it must send each file where the client fetches it.
func TestSiteRedirectsMatchReleaseMirrors(t *testing.T) {
	raw, err := os.ReadFile("../../docs/_redirects")
	if err != nil {
		t.Fatal(err)
	}
	site := func(path string) string {
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) != 3 || f[0] == "#" {
				continue
			}
			if prefix, ok := strings.CutSuffix(f[0], "*"); ok {
				if splat, ok := strings.CutPrefix(path, prefix); ok {
					return strings.Replace(f[1], ":splat", splat, 1)
				}
			} else if path == f[0] {
				return f[1]
			}
		}
		return ""
	}
	for _, name := range []string{
		"mobile-latest.json", "mydouyin-tv-0.4.11-universal.apk", "mydouyin-tv-api22-0.4.11-universal.apk",
		"mydouyin-ios-0.4.11-unsigned.ipa", "companion-latest.json", "update-windows-amd64.json",
		"mydouyin-setup-0.3.32-amd64.exe", "SHA256SUMS", "tvbox-engine.json", "hg-playback.json",
	} {
		want := ""
		if gh := githubMirror(&url.URL{Host: releaseHost, Path: releasePath + name}); gh != nil {
			want = gh.String()
		}
		if got := site(releasePath + name); got != want {
			t.Errorf("%s: site redirects to %q, client fetches %q", name, got, want)
		}
	}
}
