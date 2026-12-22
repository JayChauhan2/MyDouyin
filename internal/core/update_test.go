package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"douyin/internal/netproxy"
)

// The names v0.2.91 published, as SHA256SUMS lists them.
var releasedAPKs = []string{
	"mydouyin-tv-0.2.91-arm64-v8a.apk", "mydouyin-tv-0.2.91-armeabi-v7a.apk", "mydouyin-tv-0.2.91-universal.apk",
	"mydouyin-tv-api22-0.2.91-arm64-v8a.apk", "mydouyin-tv-api22-0.2.91-armeabi-v7a.apk", "mydouyin-tv-api22-0.2.91-universal.apk",
}

func sumsOf(names ...string) map[string]string {
	m := map[string]string{"mydouyin-0.2.91-linux-amd64.tar.gz": strings.Repeat("0", 64)}
	for _, n := range names {
		m[n] = strings.Repeat("a", 64)
	}
	return m
}

func TestVersionsCompareByNumber(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"0.2.91", "0.2.91-tv", 0},
		{"v0.2.91", "0.2.91-tv-api22", 0},
		{"0.2.100", "0.2.99", 1},
		{"0.2.9", "0.2.10", -1},
		{"1.0.0", "0.9.99", 1},
	} {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if _, ok := parseVersion("1.0.61"); !ok {
		t.Error("1.0.61 did not parse")
	}
	for _, bad := range []string{"", "0.2", "0.2.x", "latest"} {
		if _, ok := parseVersion(bad); ok {
			t.Errorf("parseVersion(%q) parsed", bad)
		}
	}
}

func TestLatestTVVersionReadsTheVariantsAPKNames(t *testing.T) {
	sums := sumsOf(append(releasedAPKs, "mydouyin-tv-0.2.100-universal.apk", "mydouyin-tv-api22-0.2.95-universal.apk")...)
	if got := latestTVVersion(sums, false); got != "0.2.100" {
		t.Errorf("standard latest = %s", got)
	}
	if got := latestTVVersion(sums, true); got != "0.2.95" {
		t.Errorf("api22 latest = %s", got)
	}
	if got := latestTVVersion(sumsOf(), false); got != "" {
		t.Errorf("no APK: %s", got)
	}
}

func TestPickTVAssetFollowsTheDevicesABIsAndTheInstalledVariant(t *testing.T) {
	all := sumsOf(releasedAPKs...)
	for _, tc := range []struct {
		name   string
		sums   map[string]string
		legacy bool
		abis   []string
		want   string
	}{
		{"64-bit box, API 34", all, false, []string{"arm64-v8a", "armeabi-v7a", "armeabi"}, "mydouyin-tv-0.2.91-arm64-v8a.apk"},
		{"64-bit chip on a 32-bit system, API 28", all, false, []string{"armeabi-v7a", "armeabi"}, "mydouyin-tv-0.2.91-armeabi-v7a.apk"},
		{"Android 5.1 box, API 22", all, true, []string{"armeabi-v7a", "armeabi"}, "mydouyin-tv-api22-0.2.91-armeabi-v7a.apk"},
		{"api22 package on a newer system keeps its variant", all, true, []string{"arm64-v8a", "armeabi-v7a"}, "mydouyin-tv-api22-0.2.91-arm64-v8a.apk"},
		{"x86 box", all, false, []string{"x86_64", "x86"}, "mydouyin-tv-0.2.91-universal.apk"},
		{"no ABIs reported", all, false, nil, "mydouyin-tv-0.2.91-universal.apk"},
		{"missing split falls to the next ABI", sumsOf("mydouyin-tv-0.2.91-armeabi-v7a.apk"), false, []string{"arm64-v8a", "armeabi-v7a"}, "mydouyin-tv-0.2.91-armeabi-v7a.apk"},
		{"nothing this box runs", sumsOf("mydouyin-tv-0.2.91-arm64-v8a.apk"), false, []string{"armeabi-v7a"}, ""},
	} {
		if got := pickTVAsset(tc.sums, "0.2.91", tc.legacy, tc.abis); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// fakeRelease serves SHA256SUMS, the notes manifest and the APKs; a name in
// corrupt is served with other bytes than its sum, one in stall never ends.
func fakeRelease(t *testing.T, version string, corrupt, stall string) {
	t.Helper()
	apk := map[string][]byte{}
	var sums strings.Builder
	for _, name := range releasedAPKs {
		name = strings.Replace(name, "0.2.91", version, 1)
		apk[name] = []byte(strings.Repeat(name, 2000))
		h := sha256.Sum256(apk[name])
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(h[:]), name)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		switch {
		case name == "SHA256SUMS":
			fmt.Fprint(w, sums.String())
		case name == "update-linux-amd64.json":
			fmt.Fprintf(w, `{"version":%q,"notes":"- 电视版可以在设置里更新\n"}`, version)
		case name == stall:
			w.Header().Set("Content-Length", "1000000")
			w.Write(apk[name][:100])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case apk[name] != nil && name == corrupt:
			w.Write([]byte("not the apk"))
		case apk[name] != nil:
			w.Write(apk[name])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := releaseBase
	releaseBase = srv.URL + "/"
	t.Cleanup(func() { releaseBase = old })
}

func waitDownload(t *testing.T, c *Core, want string) TVDownload {
	t.Helper()
	var d TVDownload
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		call(t, c, "GET", "/api/v1/update/download", nil, &d)
		if d.State == want {
			return d
		}
	}
	t.Fatalf("download state = %+v, want %s", d, want)
	return d
}

func TestUpdateCheckDownloadsTheBoxsAPKAndChecksIt(t *testing.T) {
	fakeRelease(t, "0.2.92", "", "")
	c := startCore(t, Config{AppVersion: "0.2.91-tv"})
	var u TVUpdate
	if st := call(t, c, "GET", "/api/v1/update?abis=armeabi-v7a,armeabi", nil, &u); st != 200 {
		t.Fatalf("check = %d", st)
	}
	if !u.Newer || u.Current != "0.2.91" || u.Latest != "0.2.92" || u.Asset != "mydouyin-tv-0.2.92-armeabi-v7a.apk" || !strings.Contains(u.Notes, "设置里更新") {
		t.Fatalf("update = %+v", u)
	}
	// An APK of an earlier update is cleared.
	stale := c.updateDir() + "/0/old.apk"
	os.MkdirAll(c.updateDir()+"/0", 0o755)
	os.WriteFile(stale, []byte("x"), 0o644)

	call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": u.Asset}, nil)
	d := waitDownload(t, c, dlReady)
	data, err := os.ReadFile(d.Path)
	if err != nil || !strings.HasPrefix(string(data), u.Asset) || d.Done != int64(len(data)) || d.Total != d.Done {
		t.Fatalf("ready = %+v, %d bytes, %v", d, len(data), err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale APK kept: %v", err)
	}
	if _, err := os.Stat(d.Path + ".part"); !os.IsNotExist(err) {
		t.Errorf(".part left behind: %v", err)
	}
	if st := call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": "mydouyin-tv-9.9.9-universal.apk"}, nil); st != 400 {
		t.Errorf("unchecked asset = %d", st)
	}
}

func TestUpdateRejectsACorruptAPKAndCancelLeavesNothing(t *testing.T) {
	fakeRelease(t, "0.2.92", "mydouyin-tv-api22-0.2.92-universal.apk", "mydouyin-tv-api22-0.2.92-arm64-v8a.apk")
	c := startCore(t, Config{AppVersion: "0.2.91-tv-api22"})
	var u TVUpdate
	call(t, c, "GET", "/api/v1/update?abis=x86", nil, &u)
	if u.Asset != "mydouyin-tv-api22-0.2.92-universal.apk" {
		t.Fatalf("api22 x86 asset = %q", u.Asset)
	}
	call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": u.Asset}, nil)
	if d := waitDownload(t, c, dlFailed); !strings.Contains(d.Error, "SHA-256") || d.Path != "" {
		t.Fatalf("corrupt = %+v", d)
	}

	call(t, c, "GET", "/api/v1/update?abis=arm64-v8a", nil, &u)
	call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": u.Asset}, nil)
	for d := waitDownload(t, c, dlDownloading); d.Done == 0; time.Sleep(20 * time.Millisecond) {
		call(t, c, "GET", "/api/v1/update/download", nil, &d)
	}
	var d TVDownload
	call(t, c, "DELETE", "/api/v1/update/download", nil, &d)
	time.Sleep(100 * time.Millisecond)
	call(t, c, "GET", "/api/v1/update/download", nil, &d)
	if d.State != "" {
		t.Fatalf("after cancel = %+v", d)
	}
	if left, _ := filepath.Glob(c.updateDir() + "/*/*"); len(left) != 0 {
		t.Errorf("cancel left %v", left)
	}
}

func TestUpdateSaysWhenTheBoxIsCurrent(t *testing.T) {
	fakeRelease(t, "0.2.91", "", "")
	c := startCore(t, Config{AppVersion: "0.2.91-tv-api22"})
	var u TVUpdate
	call(t, c, "GET", "/api/v1/update?abis=armeabi-v7a", nil, &u)
	if u.Newer || u.Latest != "0.2.91" || u.Asset != "" {
		t.Fatalf("current box = %+v", u)
	}
}

func TestUpdateCheckFallsBackToGitHubWhenPrimaryR2Stalls(t *testing.T) {
	var sums strings.Builder
	for _, name := range releasedAPKs {
		name = strings.Replace(name, "0.2.91", "0.3.1", 1)
		fmt.Fprintf(&sums, "%s  %s\n", strings.Repeat("a", 64), name)
	}
	oldClient := updateClient
	updateClient = &http.Client{
		Transport: netproxy.WithReleaseMirror(roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch strings.TrimPrefix(req.URL.Path, "/margbug01/MyDouyin/releases/latest/download/") {
			case "SHA256SUMS":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sums.String())), Request: req}, nil
			case "update-linux-amd64.json":
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"version":"0.3.1","notes":"- 修复更新\n"}`)), Request: req}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
			}
		})),
	}
	t.Cleanup(func() { updateClient = oldClient })

	c := startCore(t, Config{AppVersion: "0.3.0-tv"})
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.Info().APIBaseURL+"/api/v1/update?abis=armeabi-v7a,armeabi", nil)
	req.Header.Set("Authorization", "Bearer "+c.Info().Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("checkUpdate request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("checkUpdate with stalled R2 primary = %d: %s", resp.StatusCode, b)
	}
	var u TVUpdate
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil || !u.Newer || u.Latest != "0.3.1" || u.Asset != "mydouyin-tv-0.3.1-armeabi-v7a.apk" {
		t.Fatalf("decoded update = %+v, err=%v", u, err)
	}
}

func TestUpdateUsesMobileLatestManifestIndependentlyOfDesktop(t *testing.T) {
	apkName := "mydouyin-tv-0.4.0-arm64-v8a.apk"
	apkBytes := []byte(strings.Repeat(apkName, 2048))
	apkSum := sha256.Sum256(apkBytes)
	apkHexUpper := strings.ToUpper(hex.EncodeToString(apkSum[:]))
	ipaName := "mydouyin-ios-0.4.0-unsigned.ipa"
	manifestJSON := fmt.Sprintf(`{
		"version": "0.4.0",
		"notes": "  - 移动端独立发版 0.4.0\n",
		"assets": {
			%q: { "sha256": %q },
			%q: { "sha256": %q }
		}
	}`, apkName, apkHexUpper, ipaName, strings.Repeat("b", 64))

	for _, tc := range []struct {
		name           string
		desktopHandler func(http.ResponseWriter, *http.Request)
	}{
		{
			name: "desktop manifest 404",
			desktopHandler: func(w http.ResponseWriter, r *http.Request) {
				http.NotFound(w, r)
			},
		},
		{
			name: "desktop at different version 0.3.19",
			desktopHandler: func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"version":"0.3.19","notes":"- Desktop only notes\n"}`)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var seen []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name := strings.TrimPrefix(r.URL.Path, "/")
				mu.Lock()
				seen = append(seen, name)
				mu.Unlock()
				switch name {
				case "mobile-latest.json":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, manifestJSON)
				case "update-linux-amd64.json":
					tc.desktopHandler(w, r)
				case apkName:
					w.Write(apkBytes)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			oldBase := releaseBase
			releaseBase = srv.URL + "/"
			t.Cleanup(func() { releaseBase = oldBase })

			c := startCore(t, Config{AppVersion: "0.3.19-tv"})
			var u TVUpdate
			if st := call(t, c, "GET", "/api/v1/update?abis=arm64-v8a,armeabi-v7a", nil, &u); st != 200 {
				t.Fatalf("check = %d", st)
			}
			if !u.Newer || u.Current != "0.3.19" || u.Latest != "0.4.0" || u.Asset != apkName || u.Notes != "- 移动端独立发版 0.4.0" {
				t.Fatalf("update = %+v", u)
			}

			mu.Lock()
			for _, name := range seen {
				if name == "SHA256SUMS" || name == "update-linux-amd64.json" {
					t.Errorf("unexpected legacy desktop fetch %q when mobile-latest.json succeeded", name)
				}
			}
			mu.Unlock()

			call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": u.Asset}, nil)
			d := waitDownload(t, c, dlReady)
			data, err := os.ReadFile(d.Path)
			if err != nil || string(data) != string(apkBytes) || d.Done != int64(len(apkBytes)) || d.Total != d.Done {
				t.Fatalf("ready = %+v, len=%d err=%v", d, len(data), err)
			}
			if st := call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": ipaName}, nil); st != 400 {
				t.Errorf("non-TV iOS asset download = %d, want 400", st)
			}
		})
	}
}

func TestUpdateFallsBackToSHA256SUMSWhenMobileLatestUnavailable(t *testing.T) {
	apkName := "mydouyin-tv-0.3.20-arm64-v8a.apk"
	apkBytes := []byte(strings.Repeat(apkName, 1024))
	apkSum := sha256.Sum256(apkBytes)
	sumsBody := fmt.Sprintf("%s  %s\n", hex.EncodeToString(apkSum[:]), apkName)

	for _, tc := range []struct {
		name          string
		mobileHandler func(http.ResponseWriter, *http.Request)
	}{
		{
			name: "mobile-latest.json returns 404",
			mobileHandler: func(w http.ResponseWriter, r *http.Request) {
				http.NotFound(w, r)
			},
		},
		{
			name: "mobile-latest.json returns invalid JSON",
			mobileHandler: func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, "{invalid-json")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var seen []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name := strings.TrimPrefix(r.URL.Path, "/")
				mu.Lock()
				seen = append(seen, name)
				mu.Unlock()
				switch name {
				case "mobile-latest.json":
					tc.mobileHandler(w, r)
				case "SHA256SUMS":
					fmt.Fprint(w, sumsBody)
				case "update-linux-amd64.json":
					fmt.Fprint(w, `{"version":"0.3.20","notes":"- 过渡期兼容更新\n"}`)
				case apkName:
					w.Write(apkBytes)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			oldBase := releaseBase
			releaseBase = srv.URL + "/"
			t.Cleanup(func() { releaseBase = oldBase })

			c := startCore(t, Config{AppVersion: "0.3.19-tv"})
			var u TVUpdate
			if st := call(t, c, "GET", "/api/v1/update?abis=arm64-v8a", nil, &u); st != 200 {
				t.Fatalf("check = %d", st)
			}
			if !u.Newer || u.Latest != "0.3.20" || u.Asset != apkName || u.Notes != "- 过渡期兼容更新" {
				t.Fatalf("fallback update = %+v", u)
			}

			mu.Lock()
			gotOrder := append([]string(nil), seen...)
			mu.Unlock()
			if len(gotOrder) < 3 || gotOrder[0] != "mobile-latest.json" || gotOrder[1] != "SHA256SUMS" || gotOrder[2] != "update-linux-amd64.json" {
				t.Fatalf("fetch order = %v, want mobile-latest.json -> SHA256SUMS -> update-linux-amd64.json", gotOrder)
			}

			call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": u.Asset}, nil)
			d := waitDownload(t, c, dlReady)
			data, err := os.ReadFile(d.Path)
			if err != nil || string(data) != string(apkBytes) {
				t.Fatalf("fallback download = %+v, len=%d err=%v", d, len(data), err)
			}
		})
	}
}

func TestUpdateMobileMirrorFallbackUsesMobileLatestReleaseTag(t *testing.T) {
	apkName := "mydouyin-tv-0.4.0-arm64-v8a.apk"
	apkBytes := []byte(strings.Repeat(apkName, 1024))
	apkSum := sha256.Sum256(apkBytes)
	manifestJSON := fmt.Sprintf(`{
		"version": "0.4.0",
		"notes": "- 镜像回退更新\n",
		"assets": {
			%q: { "sha256": %q }
		}
	}`, apkName, hex.EncodeToString(apkSum[:]))

	var mu sync.Mutex
	var githubPaths []string
	oldClient := updateClient
	updateClient = &http.Client{
		Transport: netproxy.WithReleaseMirror(roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			githubPaths = append(githubPaths, req.URL.Path)
			mu.Unlock()
			switch req.URL.Path {
			case "/margbug01/MyDouyin/releases/download/mobile-latest/mobile-latest.json":
				return &http.Response{
					StatusCode:    200,
					Header:        http.Header{"Content-Type": {"application/json"}},
					Body:          io.NopCloser(strings.NewReader(manifestJSON)),
					ContentLength: int64(len(manifestJSON)),
					Request:       req,
				}, nil
			case "/margbug01/MyDouyin/releases/download/mobile-latest/" + apkName:
				return &http.Response{
					StatusCode:    200,
					Body:          io.NopCloser(strings.NewReader(string(apkBytes))),
					ContentLength: int64(len(apkBytes)),
					Request:       req,
				}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
			}
		})),
	}
	t.Cleanup(func() { updateClient = oldClient })

	c := startCore(t, Config{AppVersion: "0.3.19-tv"})
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.Info().APIBaseURL+"/api/v1/update?abis=arm64-v8a,armeabi-v7a", nil)
	req.Header.Set("Authorization", "Bearer "+c.Info().Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("checkUpdate request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("checkUpdate with stalled R2 primary = %d: %s", resp.StatusCode, b)
	}
	var u TVUpdate
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil || !u.Newer || u.Latest != "0.4.0" || u.Asset != apkName || u.Notes != "- 镜像回退更新" {
		t.Fatalf("decoded update = %+v, err=%v", u, err)
	}

	call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": u.Asset}, nil)
	d := waitDownload(t, c, dlReady)
	data, err := os.ReadFile(d.Path)
	if err != nil || string(data) != string(apkBytes) {
		t.Fatalf("mirror APK download = %+v, len=%d err=%v", d, len(data), err)
	}

	mu.Lock()
	paths := append([]string(nil), githubPaths...)
	mu.Unlock()
	wantManifest := "/margbug01/MyDouyin/releases/download/mobile-latest/mobile-latest.json"
	wantAPK := "/margbug01/MyDouyin/releases/download/mobile-latest/" + apkName
	if len(paths) != 2 || paths[0] != wantManifest || paths[1] != wantAPK {
		t.Fatalf("github mirror paths = %v, want [%s %s]", paths, wantManifest, wantAPK)
	}
}

func TestUpdateFallsBackToSumsWhenMobileManifestHasOnlyIOS(t *testing.T) {
	apkName := "mydouyin-tv-0.4.0-arm64-v8a.apk"
	apkHash := strings.Repeat("b", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.URL.Path, "/") {
		case "mobile-latest.json":
			fmt.Fprintf(w, `{"version":"0.4.1","notes":"- iOS only","assets":{"mydouyin-ios-0.4.1-unsigned.ipa":{"sha256":%q}}}`, strings.Repeat("c", 64))
		case "SHA256SUMS":
			fmt.Fprintf(w, "%s  %s\n", apkHash, apkName)
		case "update-linux-amd64.json":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := releaseBase
	releaseBase = srv.URL + "/"
	t.Cleanup(func() { releaseBase = old })

	c := startCore(t, Config{AppVersion: "0.3.19-tv"})
	var u TVUpdate
	if st := call(t, c, "GET", "/api/v1/update?abis=arm64-v8a", nil, &u); st != 200 {
		t.Fatalf("check = %d", st)
	}
	if !u.Newer || u.Latest != "0.4.0" || u.Asset != apkName {
		t.Fatalf("update = %+v, want fallback to %s", u, apkName)
	}
}

func TestUpdateFallsBackToChinaGitHubMirrorWhenR2AndDirectGitHubFail(t *testing.T) {
	apkName := "mydouyin-tv-0.4.12-arm64-v8a.apk"
	apkBytes := []byte(strings.Repeat(apkName, 1024))
	apkSum := sha256.Sum256(apkBytes)
	manifestJSON := fmt.Sprintf(`{
		"version": "0.4.12",
		"notes": "- 镜像加速更新\n",
		"assets": {
			%q: { "sha256": %q }
		}
	}`, apkName, hex.EncodeToString(apkSum[:]))

	var mu sync.Mutex
	var hosts []string
	oldClient := updateClient
	updateClient = &http.Client{
		Transport: netproxy.WithReleaseMirror(roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			hosts = append(hosts, req.URL.Host)
			mu.Unlock()
			switch req.URL.Host {
			case "github.com":
				<-req.Context().Done()
				return nil, req.Context().Err()
			case "wget.la":
				switch {
				case strings.HasSuffix(req.URL.Path, "/mobile-latest.json"):
					return &http.Response{
						StatusCode:    200,
						Header:        http.Header{"Content-Type": {"application/json"}},
						Body:          io.NopCloser(strings.NewReader(manifestJSON)),
						ContentLength: int64(len(manifestJSON)),
						Request:       req,
					}, nil
				case strings.HasSuffix(req.URL.Path, "/"+apkName):
					return &http.Response{
						StatusCode:    200,
						Body:          io.NopCloser(strings.NewReader(string(apkBytes))),
						ContentLength: int64(len(apkBytes)),
						Request:       req,
					}, nil
				}
			}
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
		})),
	}
	t.Cleanup(func() { updateClient = oldClient })

	c := startCore(t, Config{AppVersion: "0.4.11-tv"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.Info().APIBaseURL+"/api/v1/update?abis=arm64-v8a", nil)
	req.Header.Set("Authorization", "Bearer "+c.Info().Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("checkUpdate request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("checkUpdate = %d: %s", resp.StatusCode, b)
	}
	var u TVUpdate
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil || !u.Newer || u.Latest != "0.4.12" || u.Asset != apkName {
		t.Fatalf("decoded update = %+v, err=%v", u, err)
	}

	call(t, c, "POST", "/api/v1/update/download", map[string]string{"asset": u.Asset}, nil)
	d := waitDownload(t, c, dlReady)
	data, err := os.ReadFile(d.Path)
	if err != nil || string(data) != string(apkBytes) {
		t.Fatalf("mirror APK download = %+v, len=%d err=%v", d, len(data), err)
	}

	// Follow-up APK download should reuse sticky wget.la directly (3 total HTTP calls).
	mu.Lock()
	gotHosts := append([]string(nil), hosts...)
	mu.Unlock()
	if len(gotHosts) != 3 || gotHosts[0] != "github.com" || gotHosts[1] != "wget.la" || gotHosts[2] != "wget.la" {
		t.Fatalf("mirror host sequence = %v, want [github.com wget.la wget.la]", gotHosts)
	}
}

func TestUpdateSkipsLegacySumsWhenAllMirrorsUnreachable(t *testing.T) {
	var mu sync.Mutex
	var requested []string
	oldClient := updateClient
	updateClient = &http.Client{
		Transport: netproxy.WithReleaseMirror(roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			requested = append(requested, req.URL.String())
			mu.Unlock()
			return nil, fmt.Errorf("dial tcp [::1]:443: connect: connection refused")
		})),
	}
	t.Cleanup(func() { updateClient = oldClient })

	c := startCore(t, Config{AppVersion: "0.4.11-tv"})
	req, _ := http.NewRequest(http.MethodGet, c.Info().APIBaseURL+"/api/v1/update?abis=arm64-v8a", nil)
	req.Header.Set("Authorization", "Bearer "+c.Info().Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("checkUpdate request failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == 200 {
		t.Fatalf("expected error when all mirrors unreachable, got 200: %s", body)
	}
	if !strings.Contains(string(body), "所有更新源均不可达") || strings.Contains(string(body), "[::1]:443") {
		t.Fatalf("error body = %q, want concise unreachable message without raw [::1]:443", string(body))
	}
	mu.Lock()
	defer mu.Unlock()
	for _, u := range requested {
		if strings.Contains(u, "SHA256SUMS") {
			t.Fatalf("should not waste another round-trip on SHA256SUMS after mobile-latest.json exhausted all mirrors: %v", requested)
		}
	}
}
