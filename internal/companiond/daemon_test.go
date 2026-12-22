package companiond

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"go/parser"
	"go/token"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/companion"
	"douyin/internal/fq"
	"douyin/internal/hub"
	"douyin/internal/netproxy"
	"douyin/internal/tvbox"
)

func startTestDaemon(t *testing.T, modify func(*Config)) *Server {
	t.Helper()
	t.Cleanup(func() { _ = netproxy.SetRuntimeSystemProxy("") })

	cfg := Config{
		DataDir:       t.TempDir(),
		ServerName:    "NAS-Companion",
		Version:       "0.1.0-test",
		EphemeralPort: true,
		AdminAddr:     "127.0.0.1:0",
		Logger:        log.New(io.Discard, "", 0),
	}
	if modify != nil {
		modify(&cfg)
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func doAdminReq(t *testing.T, client *http.Client, method, targetURL string, headers map[string]string, body any) (*http.Response, []byte) {
	t.Helper()
	var bodyReader io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			bodyReader = strings.NewReader(v)
		case []byte:
			bodyReader = bytes.NewReader(v)
		default:
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}
			bodyReader = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequest(method, targetURL, bodyReader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, targetURL, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, data
}

func TestNoMygoOrCGOImports(t *testing.T) {
	dirs := []string{
		".",
		filepath.Join("..", "..", "cmd", "mydouyin-companion"),
	}
	fset := token.NewFileSet()
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir %s: %v", dir, err)
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".go") {
				continue
			}
			full := filepath.Join(dir, ent.Name())
			f, err := parser.ParseFile(fset, full, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", full, err)
			}
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if p == "C" {
					t.Errorf("%s imports CGO (\"C\")", full)
				}
				if p == "github.com/egoist/mygo" || strings.HasPrefix(p, "github.com/egoist/mygo/") {
					t.Errorf("%s imports forbidden GUI package %q", full, p)
				}
			}
		}
	}
}

func TestAdminTokenGenerationPersistenceAndOverride(t *testing.T) {
	dataDir := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	s1, err := New(Config{DataDir: dataDir, Logger: logger})
	if err != nil {
		t.Fatalf("New s1: %v", err)
	}
	tok1 := s1.AdminToken()
	if len(tok1) != 32 {
		t.Fatalf("generated token length = %d (%q), want 32 hex chars", len(tok1), tok1)
	}
	tokPath := filepath.Join(dataDir, "admin-token")
	fi, err := os.Stat(tokPath)
	if err != nil {
		t.Fatalf("stat admin-token: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("admin-token mode = %04o, want 0600", perm)
	}
	_ = s1.Close()

	// Restarting on the same DataDir reuses the saved admin-token.
	s2, err := New(Config{DataDir: dataDir, Logger: logger})
	if err != nil {
		t.Fatalf("New s2: %v", err)
	}
	if s2.AdminToken() != tok1 {
		t.Fatalf("reloaded token = %q, want %q", s2.AdminToken(), tok1)
	}
	_ = s2.Close()

	// Explicit Config.AdminToken overrides the file on disk.
	s3, err := New(Config{DataDir: dataDir, AdminToken: "custom-secret-token", Logger: logger})
	if err != nil {
		t.Fatalf("New s3: %v", err)
	}
	if s3.AdminToken() != "custom-secret-token" {
		t.Fatalf("override token = %q, want custom-secret-token", s3.AdminToken())
	}
	_ = s3.Close()
}

func TestHealthzWebUIDelegationAndPortSeparation(t *testing.T) {
	srv := startTestDaemon(t, func(c *Config) {
		c.WebUI = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte("<html>custom-webui</html>"))
				return
			}
			http.NotFound(w, r)
		})
	})

	if srv.CompanionPort() <= 0 {
		t.Fatalf("CompanionPort = %d", srv.CompanionPort())
	}
	if strings.HasSuffix(srv.AdminAddr(), ":"+strings.TrimSpace(strings.Split(srv.AdminAddr(), ":")[0])) {
		t.Fatalf("invalid AdminAddr %q", srv.AdminAddr())
	}

	// Unauthenticated /healthz works on Admin listener.
	resp, raw := doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/healthz", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, body = %s", resp.StatusCode, raw)
	}
	var hz struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &hz); err != nil || !hz.OK || hz.Version != "0.1.0-test" {
		t.Fatalf("healthz = %+v, err=%v", hz, err)
	}

	// Custom WebUI serves GET / without requiring admin token.
	resp, raw = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "custom-webui") {
		t.Fatalf("GET / status=%d body=%q", resp.StatusCode, raw)
	}

	// Unknown /admin/api/* route returns JSON 404 instead of falling through to WebUI.
	resp, _ = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/nonexistent", map[string]string{
		"Authorization": "Bearer " + srv.AdminToken(),
	}, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown /admin/api route status = %d, want 404", resp.StatusCode)
	}

	// Fallback HTML works when WebUI is nil.
	fallbackSrv := startTestDaemon(t, nil)
	resp, raw = doAdminReq(t, nil, http.MethodGet, fallbackSrv.AdminURL()+"/", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "MyDouyin") {
		t.Fatalf("fallback GET / status=%d body=%q", resp.StatusCode, raw)
	}
	if resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("X-Frame-Options = %q, want DENY", resp.Header.Get("X-Frame-Options"))
	}

	// Port conflict check rejects binding companion and admin on the same port.
	conflictSrv, err := New(Config{
		DataDir:       t.TempDir(),
		CompanionPort: 43221,
		AdminAddr:     "0.0.0.0:43221",
		Logger:        log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New conflictSrv: %v", err)
	}
	if !conflictSrv.AdminPortConflict(43221) {
		t.Fatal("expected AdminPortConflict(43221) to be true")
	}
}

func TestAdminAuthSessionLoginLogoutAndCSRF(t *testing.T) {
	srv := startTestDaemon(t, func(c *Config) {
		c.AdminToken = "nas-admin-secret-token"
	})

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}

	// 1. GET /admin/api/session is always 200 even when unauthenticated.
	resp, raw := doAdminReq(t, browser, http.MethodGet, srv.AdminURL()+"/admin/api/session", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /admin/api/session status = %d", resp.StatusCode)
	}
	var sess struct {
		Authenticated bool   `json:"authenticated"`
		Version       string `json:"version"`
		ServerName    string `json:"serverName"`
	}
	if err := json.Unmarshal(raw, &sess); err != nil || sess.Authenticated || sess.ServerName != "NAS-Companion" {
		t.Fatalf("initial session = %+v, err=%v", sess, err)
	}

	resp, _ = doAdminReq(t, browser, http.MethodGet, srv.AdminURL()+"/admin/api/update?force=1", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated update check returned %d", resp.StatusCode)
	}

	// 2. Unauthenticated GET /admin/api/status returns 401.
	resp, _ = doAdminReq(t, browser, http.MethodGet, srv.AdminURL()+"/admin/api/status", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthed status = %d, want 401", resp.StatusCode)
	}

	// 3. POST /admin/api/login without application/json is rejected by CSRF guard (403).
	resp, _ = doAdminReq(t, browser, http.MethodPost, srv.AdminURL()+"/admin/api/login", map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
	}, "token=nas-admin-secret-token")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("form-encoded login status = %d, want 403", resp.StatusCode)
	}

	// 4. POST /admin/api/login with wrong token returns 401 {"error":"管理口令错误"}.
	resp, raw = doAdminReq(t, browser, http.MethodPost, srv.AdminURL()+"/admin/api/login", map[string]string{
		"Content-Type": "application/json",
	}, map[string]string{"token": "wrong-token"})
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(raw), "管理口令错误") {
		t.Fatalf("wrong login status=%d body=%s", resp.StatusCode, raw)
	}

	// 5. POST /admin/api/login with valid token sets HttpOnly SameSite=Strict cookie.
	resp, _ = doAdminReq(t, browser, http.MethodPost, srv.AdminURL()+"/admin/api/login", map[string]string{
		"Content-Type": "application/json; charset=utf-8",
	}, map[string]string{"token": "nas-admin-secret-token"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid login status = %d", resp.StatusCode)
	}
	var adminCookie *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == AdminCookieName {
			adminCookie = ck
		}
	}
	if adminCookie == nil || !adminCookie.HttpOnly || adminCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie = %+v, want HttpOnly SameSite=Strict", adminCookie)
	}

	// 6. Session is now authenticated via cookie.
	resp, raw = doAdminReq(t, browser, http.MethodGet, srv.AdminURL()+"/admin/api/session", nil, nil)
	_ = json.Unmarshal(raw, &sess)
	if resp.StatusCode != http.StatusOK || !sess.Authenticated {
		t.Fatalf("logged-in session = %+v", sess)
	}

	// 7. Cookie-authenticated state-changing POST without Content-Type: application/json is blocked (403 CSRF).
	resp, _ = doAdminReq(t, browser, http.MethodPost, srv.AdminURL()+"/admin/api/pair/code", map[string]string{
		"Content-Type": "text/plain",
	}, "{}")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie POST with text/plain status = %d, want 403 CSRF rejection", resp.StatusCode)
	}
	resp, _ = doAdminReq(t, browser, http.MethodPost, srv.AdminURL()+"/admin/api/pair/code", nil, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie POST without Content-Type status = %d, want 403 CSRF rejection", resp.StatusCode)
	}

	// 8. Cookie-authenticated POST WITH Content-Type: application/json succeeds!
	resp, _ = doAdminReq(t, browser, http.MethodPost, srv.AdminURL()+"/admin/api/pair/code", map[string]string{
		"Content-Type": "application/json",
	}, "{}")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cookie POST with application/json status = %d, want 200", resp.StatusCode)
	}

	// 9. Header auth (Bearer and X-Admin-Token) works without cookies or JSON Content-Type.
	resp, _ = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/pair/code", map[string]string{
		"Authorization": "Bearer " + srv.AdminToken(),
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Bearer POST status = %d, want 200", resp.StatusCode)
	}
	resp, _ = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/status", map[string]string{
		"X-Admin-Token": srv.AdminToken(),
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("X-Admin-Token GET status = %d, want 200", resp.StatusCode)
	}

	// 10. POST /admin/api/logout clears session cookie.
	resp, _ = doAdminReq(t, browser, http.MethodPost, srv.AdminURL()+"/admin/api/logout", map[string]string{
		"Content-Type": "application/json",
	}, "{}")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout status = %d", resp.StatusCode)
	}
	resp, _ = doAdminReq(t, browser, http.MethodGet, srv.AdminURL()+"/admin/api/status", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("post-logout GET /admin/api/status = %d, want 401", resp.StatusCode)
	}
}

func TestSettingsPersistenceAndTTSKeyLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	srv := startTestDaemon(t, func(c *Config) {
		c.DataDir = dataDir
		c.ServerName = "InitialNAS"
	})
	authHdr := map[string]string{
		"Authorization": "Bearer " + srv.AdminToken(),
		"Content-Type":  "application/json",
	}

	// Invalid proxy URL returns 400.
	resp, _ := doAdminReq(t, nil, http.MethodPut, srv.AdminURL()+"/admin/api/settings", authHdr, map[string]any{
		"proxyUrl": "ftp://bad-proxy:1234",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad proxy status = %d, want 400", resp.StatusCode)
	}

	// Save full settings + TTS API key.
	resp, raw := doAdminReq(t, nil, http.MethodPut, srv.AdminURL()+"/admin/api/settings", authHdr, map[string]any{
		"serverName":   "LivingRoomNAS",
		"proxyUrl":     "http://127.0.0.1:7890",
		"tiktokRegion": "jp",
		"danmakuBlock": []string{"剧透", " 广告 ", "剧透", ""},
		"tts": map[string]any{
			"provider": "openai",
			"apiUrl":   "https://tts.example.com/v1",
			"apiKey":   "sk-secret-tts-key",
			"model":    "tts-1-hd",
			"voice":    "nova",
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT settings status=%d body=%s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "sk-secret-tts-key") {
		t.Fatal("PUT /admin/api/settings response leaked raw TTS apiKey")
	}
	var got SettingsView
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if got.ServerName != "LivingRoomNAS" || got.ProxyURL != "http://127.0.0.1:7890" || got.TikTokRegion != "JP" {
		t.Fatalf("unexpected settings view: %+v", got)
	}
	if !slices.Equal(got.DanmakuBlock, []string{"剧透", "广告"}) {
		t.Fatalf("danmakuBlock = %v", got.DanmakuBlock)
	}
	if !got.TTS.APIKeySet || got.TTS.APIURL != "https://tts.example.com/v1" || got.TTS.Voice != "nova" {
		t.Fatalf("TTS view = %+v", got.TTS)
	}
	if sysProxy := netproxy.System("https"); sysProxy == nil || sysProxy.String() != "http://127.0.0.1:7890" {
		t.Fatalf("netproxy.System = %v, want http://127.0.0.1:7890", sysProxy)
	}

	// Empty apiKey keeps existing secret.
	resp, raw = doAdminReq(t, nil, http.MethodPut, srv.AdminURL()+"/admin/api/settings", authHdr, map[string]any{
		"tts": map[string]any{"apiKey": "", "voice": "alloy"},
	})
	_ = json.Unmarshal(raw, &got)
	if resp.StatusCode != http.StatusOK || !got.TTS.APIKeySet || got.TTS.Voice != "alloy" {
		t.Fatalf("empty apiKey should preserve secret: %+v", got)
	}

	// Verify Douyin/settings.json on disk is 0600 and reloadable across restarts.
	settingsFile := filepath.Join(dataDir, "Douyin", "settings.json")
	fi, err := os.Stat(settingsFile)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("settings.json stat=%v err=%v", fi, err)
	}
	reloaded, err := openSettingsStore(settingsFile, "Fallback")
	if err != nil {
		t.Fatalf("reload settings: %v", err)
	}
	if rv := reloaded.View(); rv.ServerName != "LivingRoomNAS" || !rv.TTS.APIKeySet || rv.TTS.Voice != "alloy" {
		t.Fatalf("reloaded view = %+v", rv)
	}

	// "__clear__" clears the persisted TTS API key.
	resp, raw = doAdminReq(t, nil, http.MethodPut, srv.AdminURL()+"/admin/api/settings", authHdr, map[string]any{
		"tts": map[string]any{"apiKey": "__clear__"},
	})
	_ = json.Unmarshal(raw, &got)
	if resp.StatusCode != http.StatusOK || got.TTS.APIKeySet {
		t.Fatalf("__clear__ did not clear TTS key: %+v", got)
	}
}

func TestTVBoxSourcesTMDBAndEngineEndpoints(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/sub1.json":
			_, _ = w.Write([]byte(`{
				"sites": [
					{"key":"s1","name":"Site One","type":1,"api":"https://cms1.example/api.php/provide/vod/","searchable":1},
					{"key":"s2","name":"Site Two","type":1,"api":"https://cms2.example/api.php/provide/vod/","searchable":1}
				],
				"lives": [{"name":"央视直播","url":"https://live.example/cctv.m3u"}]
			}`))
		case "/sub2.json":
			_, _ = w.Write([]byte(`{
				"sites": [
					{"key":"only","name":"Only Site","type":1,"api":"https://cms3.example/api.php/provide/vod/","searchable":1}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	srv := startTestDaemon(t, nil)
	authHdr := map[string]string{
		"Authorization": "Bearer " + srv.AdminToken(),
		"Content-Type":  "application/json",
	}

	sub1URL := upstream.URL + "/sub1.json"
	sub2URL := upstream.URL + "/sub2.json"

	// Add sub1 as active.
	resp, raw := doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/tvbox/sources", authHdr, map[string]any{
		"name":     "主力线路",
		"url":      sub1URL,
		"activate": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add sub1 status=%d body=%s", resp.StatusCode, raw)
	}
	var tv TVBoxView
	if err := json.Unmarshal(raw, &tv); err != nil {
		t.Fatalf("decode tvbox view: %v", err)
	}
	if tv.ActiveSourceURL != sub1URL || len(tv.Sources) != 1 || tv.Sources[0].SiteCount != 2 || !tv.Sources[0].Active {
		t.Fatalf("after sub1: %+v", tv)
	}
	if len(tv.Lives) != 1 || tv.Lives[0].Name != "央视直播" {
		t.Fatalf("lives = %+v", tv.Lives)
	}

	// Add sub2 without activating.
	resp, raw = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/tvbox/sources", authHdr, map[string]any{
		"name":     "备用线路",
		"url":      sub2URL,
		"activate": false,
	})
	_ = json.Unmarshal(raw, &tv)
	if resp.StatusCode != http.StatusOK || tv.ActiveSourceURL != sub1URL || len(tv.Sources) != 2 {
		t.Fatalf("after sub2 inactive: %+v", tv)
	}

	// Activate sub2.
	resp, raw = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/tvbox/sources/activate", authHdr, map[string]any{
		"url": sub2URL,
	})
	_ = json.Unmarshal(raw, &tv)
	if resp.StatusCode != http.StatusOK || tv.ActiveSourceURL != sub2URL {
		t.Fatalf("after activate sub2: %+v", tv)
	}

	// Save TMDB API key and verify tmdbApiKeySet.
	resp, _ = doAdminReq(t, nil, http.MethodPut, srv.AdminURL()+"/admin/api/tvbox/tmdb", authHdr, map[string]any{
		"apiKey": "tmdb-v3-test-key",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT tmdb status = %d", resp.StatusCode)
	}
	resp, raw = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/tvbox", authHdr, nil)
	_ = json.Unmarshal(raw, &tv)
	if resp.StatusCode != http.StatusOK || !tv.TMDBAPIKeySet {
		t.Fatalf("GET tvbox after tmdb = %+v", tv)
	}

	// Delete sub2 via JSON body -> sub1 becomes active again.
	resp, raw = doAdminReq(t, nil, http.MethodDelete, srv.AdminURL()+"/admin/api/tvbox/sources", authHdr, map[string]any{
		"url": sub2URL,
	})
	_ = json.Unmarshal(raw, &tv)
	if resp.StatusCode != http.StatusOK || len(tv.Sources) != 1 || tv.ActiveSourceURL != sub1URL {
		t.Fatalf("after JSON body delete sub2: %+v", tv)
	}

	// Delete sub1 via ?url= query string -> 0 sources left.
	resp, raw = doAdminReq(t, nil, http.MethodDelete, srv.AdminURL()+"/admin/api/tvbox/sources?url="+url.QueryEscape(sub1URL), authHdr, nil)
	_ = json.Unmarshal(raw, &tv)
	if resp.StatusCode != http.StatusOK || len(tv.Sources) != 0 || tv.ActiveSourceURL != "" {
		t.Fatalf("after query delete sub1: %+v", tv)
	}

	// Engine stop succeeds (idempotent); unknown engine action returns 400.
	resp, _ = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/tvbox/engine", authHdr, map[string]string{"action": "stop"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("engine stop status = %d, want 200", resp.StatusCode)
	}
	resp, _ = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/tvbox/engine", authHdr, map[string]string{"action": "reboot"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("engine invalid action status = %d, want 400", resp.StatusCode)
	}
}

func TestAccountsCookieImportsLogoutAndQRFlows(t *testing.T) {
	var (
		biliStep  atomic.Int32
		xmStep    atomic.Int32
		huyaStep  atomic.Int32
		douyuStep atomic.Int32
	)
	onePixelPNG := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
		0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
		0x54, 0x08, 0xd7, 0x63, 0xf8, 0xff, 0xff, 0x3f,
		0x00, 0x05, 0xfe, 0x02, 0xfe, 0xdc, 0xcc, 0x59,
		0xe7, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
		0x44, 0xae, 0x42, 0x60, 0x82,
	}

	var mockUpstream *httptest.Server
	mockUpstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		// Bilibili device + nav + QR endpoints
		case r.URL.Path == "/x/frontend/finger/spi":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"b_3":"B3TEST","b_4":"B4TEST"}}`))
		case r.URL.Path == "/x/web-interface/nav":
			w.Header().Set("Content-Type", "application/json")
			if strings.Contains(r.Header.Get("Cookie"), "SESSDATA=") {
				_, _ = w.Write([]byte(`{"code":0,"data":{"isLogin":true,"mid":8899,"uname":"B站大会员","vipType":2,"vipStatus":1}}`))
			} else {
				_, _ = w.Write([]byte(`{"code":-101,"data":{"isLogin":false}}`))
			}
		case r.URL.Path == "/x/passport-login/web/qrcode/generate":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"url":"https://passport.bilibili.com/h5-app/passport/login/scan?qrcode_key=BILI_QR_1","qrcode_key":"BILI_QR_1"}}`))
		case r.URL.Path == "/x/passport-login/web/qrcode/poll":
			w.Header().Set("Content-Type", "application/json")
			switch biliStep.Add(1) {
			case 1:
				_, _ = w.Write([]byte(`{"code":0,"data":{"code":86101,"message":"未扫码"}}`))
			case 2:
				_, _ = w.Write([]byte(`{"code":0,"data":{"code":86090,"message":"已扫码未确认"}}`))
			default:
				http.SetCookie(w, &http.Cookie{Name: "SESSDATA", Value: "bili_qr_sess", Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "bili_jct", Value: "bili_qr_csrf", Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "DedeUserID", Value: "8899", Path: "/"})
				_, _ = w.Write([]byte(`{"code":0,"data":{"code":0,"refresh_token":"rt_bili_qr","url":"https://www.bilibili.com"}}`))
			}

		// Ximalaya QR + profile endpoints
		case r.URL.Path == "/web/qrCode/gen":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ret":0,"data":{"qrId":"XM_QR_1","img":"` + base64.StdEncoding.EncodeToString(onePixelPNG) + `"}}`))
		case strings.HasPrefix(r.URL.Path, "/web/qrCode/check/XM_QR_1/"):
			w.Header().Set("Content-Type", "application/json")
			if xmStep.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"ret":32000,"msg":"等待扫码"}`))
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "1&_token", Value: "776655&xm_qr_secret", Path: "/"})
			_, _ = w.Write([]byte(`{"ret":0,"uid":776655,"token":"776655&xm_qr_secret","nickname":"喜马听友","isVip":true}`))
		case strings.Contains(r.URL.Path, "ximalaya") || strings.HasPrefix(r.URL.Path, "/mobile/"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ret":0,"data":{"uid":776655,"nickname":"喜马听友","isVip":true}}`))

		// Huya UDB QR endpoints
		case r.URL.Path == "/qrLgn/getQrId":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"returnCode":"0","data":{"qrId":"HUYA_QR_1"}}`))
		case r.URL.Path == "/qrLgn/getQrImg":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(onePixelPNG)
		case r.URL.Path == "/qrLgn/tryQrLogin":
			w.Header().Set("Content-Type", "application/json")
			switch huyaStep.Add(1) {
			case 1:
				_, _ = w.Write([]byte(`{"returnCode":"0","data":{"stage":1}}`))
			default:
				http.SetCookie(w, &http.Cookie{Name: "yyuid", Value: "991122", Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "udb_biztoken", Value: "hy_tok_1", Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "udb_n", Value: url.QueryEscape("虎牙房管"), Path: "/"})
				_, _ = w.Write([]byte(`{"returnCode":"0","data":{"stage":2,"domainUrlList":[]}}`))
			}

		// Douyu Passport QR endpoints
		case r.URL.Path == "/scan/generateCode":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"error":0,"data":{"code":"DOUYU_QR_1","url":"https://m.douyu.com/scan?scan_code=DOUYU_QR_1","expire":300}}`))
		case r.URL.Path == "/japi/scan/auth":
			w.Header().Set("Content-Type", "application/json")
			switch douyuStep.Add(1) {
			case 1:
				_, _ = w.Write([]byte(`{"error":-2,"msg":"客户端还未扫码"}`))
			case 2:
				_, _ = w.Write([]byte(`{"error":1,"msg":"已扫码"}`))
			default:
				_, _ = w.Write([]byte(`{"error":0,"data":{"url":"` + mockUpstream.URL + `/lapi/passport/iframe/safeAuth?code=DOUYU_QR_1"}}`))
			}
		case r.URL.Path == "/lapi/passport/iframe/safeAuth":
			http.SetCookie(w, &http.Cookie{Name: "acf_uid", Value: "334455", Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "acf_auth", Value: "dy_auth_secret", Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "acf_nickname", Value: url.QueryEscape("斗鱼水友"), Path: "/"})
			_, _ = w.Write([]byte(`appClient_json_callback({"error":0})`))

		// Renren profile check
		case r.URL.Path == "/m-station/user/profile":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":"0000","data":{"user":{"id":"501","nickName":"人人剧迷","vipMedal":{"isExpired":false}}}}`))

		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer mockUpstream.Close()

	srv := startTestDaemon(t, func(c *Config) {
		c.endpoints = accountEndpoints{
			biliBaseURL:     mockUpstream.URL,
			biliPassportURL: mockUpstream.URL,
			biliWebURL:      mockUpstream.URL,
			xmBaseURLs: map[string]string{
				"passport.ximalaya.com": mockUpstream.URL,
				"mobile.ximalaya.com":   mockUpstream.URL,
				"mobwsa.ximalaya.com":   mockUpstream.URL,
				"www.ximalaya.com":      mockUpstream.URL,
			},
			huyaUDBURL:    mockUpstream.URL,
			douyuPassport: mockUpstream.URL,
			rrAPIBase:     mockUpstream.URL,
		}
	})
	authHdr := map[string]string{
		"Authorization": "Bearer " + srv.AdminToken(),
		"Content-Type":  "application/json",
	}

	// Verify GET /admin/api/accounts lists all 10 built-in platforms + all 6 official CapCookieAuth plugins
	// (dongpian, weread, xhs, zhihu, twitter, ins) initially logged out.
	resp, raw := doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/accounts", authHdr, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET accounts status=%d body=%s", resp.StatusCode, raw)
	}
	var listResp struct {
		Accounts []AccountView `json:"accounts"`
	}
	if err := json.Unmarshal(raw, &listResp); err != nil || len(listResp.Accounts) != 16 {
		t.Fatalf("accounts count = %d, err=%v", len(listResp.Accounts), err)
	}
	havePlatforms := map[string]AccountView{}
	for _, a := range listResp.Accounts {
		havePlatforms[a.Platform] = a
	}
	for _, wantID := range []string{"dongpian", "weread", "xhs", "zhihu", "twitter", "ins"} {
		a, ok := havePlatforms[wantID]
		if !ok || !a.SupportsCookie || a.LoggedIn {
			t.Fatalf("expected logged-out cookie-auth plugin account %q, got %+v (ok=%v)", wantID, a, ok)
		}
	}
	if havePlatforms["twitter"].CookieHint == "" {
		t.Fatal("expected twitter account card to include cookieHint")
	}

	// Test pure-Go QR flows (bili, ximalaya, huya, douyu): PNG data URL + poll lifecycle.
	for _, platform := range []string{"bili", "ximalaya", "huya", "douyu"} {
		resp, raw = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/accounts/"+platform+"/qr/start", authHdr, "{}")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s qr/start status=%d body=%s", platform, resp.StatusCode, raw)
		}
		var start QRStartView
		if err := json.Unmarshal(raw, &start); err != nil {
			t.Fatalf("%s qr/start unmarshal: %v", platform, err)
		}
		if start.QRID == "" || !strings.HasPrefix(start.QRImageDataURL, "data:image/png;base64,") || start.ExpiresIn <= 0 {
			t.Fatalf("%s invalid QRStartView: %+v", platform, start)
		}
		pngRaw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(start.QRImageDataURL, "data:image/png;base64,"))
		if err != nil || !bytes.HasPrefix(pngRaw, []byte("\x89PNG\r\n\x1a\n")) {
			t.Fatalf("%s qrImageDataUrl did not decode to valid PNG", platform)
		}

		var confirmed bool
		for range 4 {
			resp, raw = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/accounts/"+platform+"/qr/poll?qrId="+url.QueryEscape(start.QRID), authHdr, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s qr/poll status=%d body=%s", platform, resp.StatusCode, raw)
			}
			var poll QRPollView
			if err := json.Unmarshal(raw, &poll); err != nil {
				t.Fatalf("%s qr/poll decode: %v", platform, err)
			}
			if poll.State == "confirmed" {
				if !poll.Account.LoggedIn {
					t.Fatalf("%s confirmed poll returned loggedIn=false: %+v", platform, poll.Account)
				}
				confirmed = true
				break
			}
		}
		if !confirmed {
			t.Fatalf("%s QR flow did not reach confirmed state", platform)
		}

		// Logout via DELETE /admin/api/accounts/{platform}.
		resp, _ = doAdminReq(t, nil, http.MethodDelete, srv.AdminURL()+"/admin/api/accounts/"+platform, authHdr, "{}")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s DELETE logout status = %d", platform, resp.StatusCode)
		}
	}

	// Test Cookie / session imports across all 10 platforms in multi-format inputs.
	cookieCases := []struct {
		platform string
		payload  string
		relFile  string
	}{
		{
			platform: "bili",
			payload:  "SESSDATA=bili_cookie_sess; bili_jct=bili_csrf_1; DedeUserID=8899",
			relFile:  "Douyin/bilibili-session.json",
		},
		{
			platform: "ximalaya",
			payload:  "1&_token=123456&xm_secret_abc; 1&_device=android&dev-uuid-1&3.4.10",
			relFile:  "Douyin/ximalaya-session.json",
		},
		{
			platform: "huya",
			payload:  `[{"name":"yyuid","value":"800100","domain":".huya.com","path":"/"},{"name":"udb_biztoken","value":"hy_biz","domain":".huya.com","path":"/"}]`,
			relFile:  "Douyin/huya-cookies.json",
		},
		{
			platform: "douyu",
			payload:  "# Netscape HTTP Cookie File\n.douyu.com\tTRUE\t/\tFALSE\t1893456000\tacf_uid\t600200\n#HttpOnly_.douyu.com\tTRUE\t/\tTRUE\t1893456000\tacf_auth\tdy_secret_tok\n",
			relFile:  "Douyin/douyu-cookies.json",
		},
		{
			platform: "douyin",
			payload:  "Cookie: sessionid=dy_sess_12345; uid_tt=dy_user_99; ttwid=tw_1",
			relFile:  "Douyin/cookies.json",
		},
		{
			platform: "tiktok",
			payload:  "curl 'https://www.tiktok.com/' -H 'cookie: sessionid=tt_sess_67890; uid_tt=tt_user_88'",
			relFile:  "TikTok/cookies.json",
		},
		{
			platform: "fanqie",
			payload:  "sessionid=fq_sess_abc123; uid_tt=fq_uid_777; passport_csrf_token=fq_csrf_1",
			relFile:  "Douyin/fanqie/fanqie-session.json",
		},
		{
			platform: "youtube",
			payload:  `{"oauth":{"accessToken":"ya29.test","refreshToken":"1//0gtest_refresh","clientId":"cid","clientSecret":"csec"},"account":{"name":"YT Channel"}}`,
			relFile:  "Douyin/youtube-session.json",
		},
		{
			platform: "hongguo",
			payload:  "sessionid=hg_sess_xyz; sid_tt=hg_sid_xyz; uid_tt=hg_uid_55",
			relFile:  "Douyin/hongguo-session.json",
		},
		{
			platform: "renren",
			payload:  `{"token":"rr_jwt_token_123"}`,
			relFile:  "Douyin/renren-session.json",
		},
		{
			platform: "twitter",
			payload:  "auth_token=tw_auth_token_abc; ct0=tw_csrf_token_xyz; twid=u%3D123456",
			relFile:  "Douyin/twitter-session.json",
		},
		{
			platform: "ins",
			payload:  "sessionid=ig_sess_123; ds_user_id=98765",
			relFile:  "Douyin/ins-session.json",
		},
		{
			platform: "xhs",
			payload:  "web_session=xhs_web_sess_123; a1=xhs_a1",
			relFile:  "Douyin/xhs-session.json",
		},
		{
			platform: "zhihu",
			payload:  "z_c0=zh_token_123; d_c0=zh_dc0",
			relFile:  "Douyin/zhihu-session.json",
		},
		{
			platform: "weread",
			payload:  "wr_skey=wr_secret_123; wr_vid=556677",
			relFile:  "Douyin/weread-session.json",
		},
	}

	for _, tc := range cookieCases {
		resp, raw = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/accounts/"+tc.platform+"/cookie", authHdr, map[string]string{
			"cookie": tc.payload,
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s cookie import status=%d body=%s", tc.platform, resp.StatusCode, raw)
		}
		var imp struct {
			OK      bool        `json:"ok"`
			Account AccountView `json:"account"`
		}
		if err := json.Unmarshal(raw, &imp); err != nil || !imp.OK || !imp.Account.LoggedIn {
			t.Fatalf("%s cookie import result = %+v, err=%v", tc.platform, imp, err)
		}
		absFile := filepath.Join(srv.dataDir, filepath.FromSlash(tc.relFile))
		fi, err := os.Stat(absFile)
		if err != nil {
			t.Fatalf("%s session file missing at %s: %v", tc.platform, absFile, err)
		}
		if perm := fi.Mode().Perm(); perm != 0o600 {
			t.Errorf("%s session file mode = %04o, want 0600", tc.platform, perm)
		}
	}
}

func TestEndToEndCompanionPairingExportHistoryAndForget(t *testing.T) {
	tvboxUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sites":[{"key":"vod1","name":"NAS VOD","type":1,"api":"https://vod.example/api","searchable":1}]}`))
	}))
	defer tvboxUpstream.Close()

	dataDir := t.TempDir()
	srv := startTestDaemon(t, func(c *Config) {
		c.DataDir = dataDir
		c.ServerName = "客厅NAS伴侣"
	})
	authHdr := map[string]string{
		"Authorization": "Bearer " + srv.AdminToken(),
		"Content-Type":  "application/json",
	}

	// 1. Populate settings, TVBox subscription, accounts, and watch history via Admin API.
	resp, _ := doAdminReq(t, nil, http.MethodPut, srv.AdminURL()+"/admin/api/settings", authHdr, map[string]any{
		"proxyUrl":     "http://127.0.0.1:1",
		"tiktokRegion": "KR",
		"danmakuBlock": []string{"测试屏蔽"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT settings status = %d", resp.StatusCode)
	}
	resp, _ = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/tvbox/sources", authHdr, map[string]any{
		"name":     "家庭源",
		"url":      tvboxUpstream.URL + "/config.json",
		"activate": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST tvbox source status = %d", resp.StatusCode)
	}
	for platform, ck := range map[string]string{
		"ximalaya": "1&_token=998877&secret_xm",
		"douyin":   "sessionid=dy_e2e_sess; uid_tt=101",
		"tiktok":   "sessionid=tt_e2e_sess; uid_tt=202",
		"fanqie":   "sessionid=fq_e2e_sess; uid_tt=303",
	} {
		resp, raw := doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/accounts/"+platform+"/cookie", authHdr, map[string]string{"cookie": ck})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("import %s failed (%d): %s", platform, resp.StatusCode, raw)
		}
	}

	nasWatchedAt := time.Now().Add(-5 * time.Minute).UTC().Truncate(time.Second)
	srv.Hub().Record(hub.Item{
		Source:    hub.Bili,
		ID:        "BV1xx411c7mD",
		Title:     "NAS 上的纪录片",
		Progress:  90 * time.Second,
		Duration:  600 * time.Second,
		WatchedAt: nasWatchedAt,
	})

	// 2. Request a 6-digit pairing code via Admin API and verify /admin/api/status.
	resp, raw := doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/pair/code", authHdr, "{}")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST pair/code status=%d body=%s", resp.StatusCode, raw)
	}
	var pairResp struct {
		Code      string `json:"code"`
		ExpiresAt string `json:"expiresAt"`
	}
	if err := json.Unmarshal(raw, &pairResp); err != nil || len(pairResp.Code) != 6 || pairResp.ExpiresAt == "" {
		t.Fatalf("pair/code = %+v, err=%v", pairResp, err)
	}

	resp, raw = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/status", authHdr, nil)
	var stBefore StatusView
	if err := json.Unmarshal(raw, &stBefore); err != nil || stBefore.PairCode != pairResp.Code || stBefore.CompanionPort != srv.CompanionPort() {
		t.Fatalf("status before pair = %+v, err=%v", stBefore, err)
	}

	// 3. Pair an Android TV companion.Client over the real encrypted protocol!
	ctx := context.Background()
	tvClient := companion.NewClient(filepath.Join(t.TempDir(), "tv-companion.json"), "android-tv-livingroom", "索尼客厅电视")
	peer, err := tvClient.Pair(ctx, "127.0.0.1", srv.CompanionPort(), pairResp.Code)
	if err != nil {
		t.Fatalf("tvClient.Pair: %v", err)
	}
	if peer.Name != "客厅NAS伴侣" {
		t.Fatalf("peer.Name = %q, want 客厅NAS伴侣", peer.Name)
	}

	ping, err := tvClient.Ping(ctx)
	if err != nil {
		t.Fatalf("tvClient.Ping: %v", err)
	}
	for _, wantCap := range []string{companion.CapExport, companion.CapHistory, companion.CapTVEngine} {
		if !slices.Contains(ping.Capabilities, wantCap) {
			t.Errorf("ping capabilities %v missing %q", ping.Capabilities, wantCap)
		}
	}
	for _, unwanted := range []string{companion.CapYTSign, companion.CapWebEval} {
		if slices.Contains(ping.Capabilities, unwanted) {
			t.Errorf("headless capabilities %v must not advertise browser capability %q", ping.Capabilities, unwanted)
		}
	}

	// 4. Verify Export(PartConfig, PartSessions) delivers exact TV-compatible files!
	exp, err := tvClient.Export(ctx, companion.PartConfig, companion.PartSessions)
	if err != nil {
		t.Fatalf("tvClient.Export: %v", err)
	}
	exported := map[string][]byte{}
	for _, f := range exp.Files {
		exported[f.Path] = f.Data
	}
	for _, wantPath := range []string{
		"Douyin/settings.json",
		"Douyin/tvbox/tvbox-state.json",
		"Douyin/ximalaya-session.json",
		"Douyin/cookies.json",
		"TikTok/cookies.json",
		"Douyin/fanqie/fanqie-session.json",
	} {
		if len(exported[wantPath]) == 0 {
			t.Fatalf("Export missing %s (got keys: %v)", wantPath, slices.Collect(func(yield func(string) bool) {
				for k := range exported {
					if !yield(k) {
						return
					}
				}
			}))
		}
	}

	// Prove TV's tvbox.NewStore and fq.NewFileSecretStore read the exported bytes directly.
	tvSideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tvSideDir, "tvbox-state.json"), exported["Douyin/tvbox/tvbox-state.json"], 0o600); err != nil {
		t.Fatal(err)
	}
	tvStore := tvbox.NewStore(tvSideDir)
	if subs := tvStore.LoadState().Subscriptions; len(subs) != 1 || subs[0].Name != "家庭源" {
		t.Fatalf("TV decoded tvbox subscriptions = %+v", subs)
	}

	fqPath := filepath.Join(tvSideDir, "fanqie-session.json")
	if err := os.WriteFile(fqPath, exported["Douyin/fanqie/fanqie-session.json"], 0o600); err != nil {
		t.Fatal(err)
	}
	fqCfg := fq.DefaultConfig(tvSideDir)
	fqCfg.Secrets = fq.NewFileSecretStore(fqPath)
	fqSvc, err := fq.NewService(fqCfg)
	if err != nil {
		t.Fatalf("TV fq.NewService: %v", err)
	}
	defer fqSvc.Close()
	if !fqSvc.AuthStatus().Authenticated {
		t.Fatalf("TV fq.Service did not recognize exported fanqie-session.json: %+v", fqSvc.AuthStatus())
	}

	// 5. Verify bidirectional SyncHistory merges TV and NAS items!
	tvWatchedAt := time.Now().UTC().Truncate(time.Second)
	merged, err := tvClient.SyncHistory(ctx, []hub.Item{{
		Source:    hub.Hongguo,
		ID:        "hg-series-42",
		Episode:   8,
		Title:     "电视端短剧",
		Progress:  45 * time.Second,
		WatchedAt: tvWatchedAt,
	}})
	if err != nil {
		t.Fatalf("tvClient.SyncHistory: %v", err)
	}
	if len(merged) != 2 {
		t.Fatalf("merged history count = %d, want 2 (%+v)", len(merged), merged)
	}

	// 6. Verify /admin/api/status lists the paired TV, clears spent pairCode, and updates historyCount.
	resp, raw = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/status", authHdr, nil)
	var stAfter StatusView
	if err := json.Unmarshal(raw, &stAfter); err != nil {
		t.Fatalf("decode status after pair: %v", err)
	}
	if stAfter.PairCode != "" {
		t.Errorf("spent pairCode still shown: %q", stAfter.PairCode)
	}
	if stAfter.HistoryCount != 2 {
		t.Errorf("historyCount = %d, want 2", stAfter.HistoryCount)
	}
	if len(stAfter.Devices) != 1 || stAfter.Devices[0].ID != "android-tv-livingroom" || stAfter.Devices[0].Name != "索尼客厅电视" {
		t.Fatalf("devices = %+v", stAfter.Devices)
	}

	// 7. Forget device via DELETE /admin/api/devices/{id} and verify TV is unpaired.
	resp, _ = doAdminReq(t, nil, http.MethodDelete, srv.AdminURL()+"/admin/api/devices/android-tv-livingroom", authHdr, "{}")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE device status = %d", resp.StatusCode)
	}
	if _, err := tvClient.Ping(ctx); err == nil {
		t.Fatal("expected Ping after DELETE /admin/api/devices/{id} to fail with 401")
	}
}
