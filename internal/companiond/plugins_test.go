package companiond

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"douyin/internal/companion"
	"douyin/internal/hub"
	"douyin/internal/plugin"
)

func TestAdminPluginsCRUDVerifyAccountsAndCompanionSync(t *testing.T) {
	t.Cleanup(func() { hub.UnregisterSource("novavod") })

	dataDir := t.TempDir()
	srv, err := New(Config{
		DataDir:       dataDir,
		ServerName:    "测试伴侣插件主机",
		EphemeralPort: true,
		AdminAddr:     "127.0.0.1:0",
		AdminToken:    "plugin-admin-token",
		Logger:        log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	authHdr := map[string]string{
		"Authorization": "Bearer plugin-admin-token",
		"Content-Type":  "application/json",
	}

	// 1. GET /admin/api/plugins lists built-in dongpian.
	resp, raw := doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/plugins", authHdr, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /admin/api/plugins status=%d body=%s", resp.StatusCode, raw)
	}
	var listResp struct {
		Plugins []PluginView `json:"plugins"`
	}
	if err := json.Unmarshal(raw, &listResp); err != nil || len(listResp.Plugins) != 2 {
		t.Fatalf("initial plugins = %+v, err=%v", listResp.Plugins, err)
	}
	if got := listResp.Plugins[0]; got.ID != "dongpian" || !got.Builtin || got.Group != plugin.GroupVODDrama || got.AccentColor != "#6366F1" {
		t.Fatalf("unexpected builtin dongpian view: %+v", got)
	}
	if got := listResp.Plugins[1]; got.ID != "weread" || !got.Builtin || !slices.Contains(got.Capabilities, "reader") {
		t.Fatalf("unexpected builtin weread view: %+v", got)
	}

	// 2. POST /admin/api/plugins installs an external CapCookieAuth plugin (novavod).
	novaManifest := plugin.Manifest{
		ID:          "novavod",
		Version:     "1.2.0",
		Name:        "NovaVOD",
		Label:       "新影视",
		Group:       plugin.GroupVODDrama,
		AccentColor: "#8B5CF6",
		Entry:       "index.js",
		Icon:        "icon.svg",
		Capabilities: []string{
			plugin.CapHome,
			plugin.CapDetail,
			plugin.CapSearch,
			plugin.CapCookieAuth,
		},
		Channels: []plugin.ChannelSpec{
			{ID: "home", Title: "首页", Kind: "shelves"},
		},
	}
	manifestBytes, err := json.Marshal(novaManifest)
	if err != nil {
		t.Fatal(err)
	}
	bundle := plugin.Bundle{
		ID:           "novavod",
		ManifestJSON: manifestBytes,
		Files: map[string][]byte{
			"index.js": []byte(`module.exports = {};`),
			"icon.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"/>`),
		},
	}
	var installResp struct {
		OK     bool       `json:"ok"`
		Plugin PluginView `json:"plugin"`
	}
	resp, raw = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/plugins", authHdr, bundle)
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &installResp) != nil || !installResp.OK {
		t.Fatalf("POST /admin/api/plugins status=%d body=%s", resp.StatusCode, raw)
	}
	if installResp.Plugin.ID != "novavod" || installResp.Plugin.Builtin || installResp.Plugin.Label != "新影视" || installResp.Plugin.Version != "1.2.0" {
		t.Fatalf("installed plugin view = %+v", installResp.Plugin)
	}

	// 3. POST /admin/api/plugins/{id}/verify returns VerifyReport.
	var verifyRep plugin.VerifyReport
	resp, raw = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/plugins/novavod/verify", authHdr, map[string]bool{"probeNetwork": false})
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &verifyRep) != nil || !verifyRep.OK || verifyRep.PluginID != "novavod" {
		t.Fatalf("verify novavod status=%d body=%s rep=%+v", resp.StatusCode, raw, verifyRep)
	}

	// 4. CapCookieAuth plugins (dongpian + novavod) appear in GET /admin/api/accounts,
	// accept Cookie import, export <id>-session.json in companion sync, and support logout.
	var acctList struct {
		Accounts []AccountView `json:"accounts"`
	}
	resp, raw = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/accounts", authHdr, nil)
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &acctList) != nil {
		t.Fatalf("GET accounts status=%d body=%s", resp.StatusCode, raw)
	}
	findAcct := func(id string) (AccountView, bool) {
		for _, a := range acctList.Accounts {
			if a.Platform == id {
				return a, true
			}
		}
		return AccountView{}, false
	}
	if dp, ok := findAcct("dongpian"); !ok || !dp.SupportsCookie || dp.SupportsQR || dp.LoggedIn {
		t.Fatalf("dongpian account card = %+v (ok=%v)", dp, ok)
	}
	if nv, ok := findAcct("novavod"); !ok || !nv.SupportsCookie || nv.SupportsQR || nv.LoggedIn || nv.Label != "新影视" {
		t.Fatalf("novavod account card = %+v (ok=%v)", nv, ok)
	}

	// Import cookies for both dongpian and novavod.
	for _, tc := range []struct {
		platform string
		cookie   string
		file     string
	}{
		{platform: "dongpian", cookie: `[{"name":"ai_movie_session","value":"dp_sess_abc"}]`, file: "dongpian-session.json"},
		{platform: "novavod", cookie: "nova_token=nv_sess_xyz; nova_uid=10086", file: "novavod-session.json"},
	} {
		var impResp struct {
			OK      bool        `json:"ok"`
			Account AccountView `json:"account"`
		}
		resp, raw = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/accounts/"+tc.platform+"/cookie", authHdr, map[string]string{"cookie": tc.cookie})
		if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &impResp) != nil || !impResp.OK || !impResp.Account.LoggedIn {
			t.Fatalf("import %s cookie status=%d body=%s", tc.platform, resp.StatusCode, raw)
		}
		if _, err := os.Stat(filepath.Join(dataDir, "Douyin", tc.file)); err != nil {
			t.Fatalf("expected persisted %s: %v", tc.file, err)
		}
	}

	// Verify companion credential + config export includes both <id>-session.json files and external plugin files.
	exp, err := srv.exportCompanionFiles(context.Background(), []string{companion.PartConfig, companion.PartSessions})
	if err != nil {
		t.Fatalf("exportCompanionFiles: %v", err)
	}
	exportedPaths := make([]string, 0, len(exp.Files))
	for _, f := range exp.Files {
		exportedPaths = append(exportedPaths, f.Path)
	}
	for _, wantPath := range []string{
		"Douyin/dongpian-session.json",
		"Douyin/novavod-session.json",
		"Douyin/plugins/novavod/manifest.json",
		"Douyin/plugins/novavod/index.js",
	} {
		if !slices.Contains(exportedPaths, wantPath) {
			t.Fatalf("companion export missing %q; got %v", wantPath, exportedPaths)
		}
	}

	// Logout novavod account and verify session file is removed and no longer exported.
	resp, raw = doAdminReq(t, nil, http.MethodDelete, srv.AdminURL()+"/admin/api/accounts/novavod", authHdr, "{}")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /admin/api/accounts/novavod status=%d body=%s", resp.StatusCode, raw)
	}
	expAfterLogout, err := srv.exportCompanionFiles(context.Background(), []string{companion.PartSessions})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range expAfterLogout.Files {
		if strings.Contains(f.Path, "novavod-session.json") {
			t.Fatalf("logged-out novavod session still exported: %+v", f)
		}
	}

	// 5. Builtin dongpian cannot be deleted; external novavod deletes cleanly.
	resp, _ = doAdminReq(t, nil, http.MethodDelete, srv.AdminURL()+"/admin/api/plugins/dongpian", authHdr, "{}")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("DELETE builtin dongpian status=%d, want 400", resp.StatusCode)
	}
	resp, raw = doAdminReq(t, nil, http.MethodDelete, srv.AdminURL()+"/admin/api/plugins/novavod", authHdr, "{}")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE novavod status=%d body=%s", resp.StatusCode, raw)
	}

	resp, raw = doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/plugins", authHdr, nil)
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &listResp) != nil || len(listResp.Plugins) != 2 {
		t.Fatalf("plugins after delete = %+v", listResp.Plugins)
	}
}

func TestTwitterAndOfficialPluginCookieSyncParity(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := New(Config{
		DataDir:       dataDir,
		ServerName:    "Docker 推特伴侣测试",
		EphemeralPort: true,
		AdminAddr:     "127.0.0.1:0",
		AdminToken:    "twitter-admin-token",
		Logger:        log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	authHdr := map[string]string{
		"Authorization": "Bearer twitter-admin-token",
		"Content-Type":  "application/json",
	}

	// 1. Missing required Twitter cookies (auth_token or ct0) must fail with 400.
	resp, raw := doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/accounts/twitter/cookie", authHdr, map[string]string{
		"cookie": "guest_id=v1%3A999; auth_token=only_auth_without_ct0",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("twitter missing ct0 status=%d body=%s, want 400", resp.StatusCode, raw)
	}

	// 2. Guest-only twitter-session.json on disk must NOT report loggedIn and must NOT be exported.
	twSessPath := filepath.Join(dataDir, "Douyin", "twitter-session.json")
	if err := writeAtomic0600(twSessPath, []byte(`{"is_authenticated":false,"cookies":[{"name":"guest_id","value":"v1%3A123","domain":"x.com"}]}`)); err != nil {
		t.Fatal(err)
	}
	expGuest, err := srv.exportCompanionFiles(context.Background(), []string{companion.PartSessions})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range expGuest.Files {
		if f.Path == "Douyin/twitter-session.json" {
			t.Fatalf("guest-only twitter-session.json must not be exported: %s", f.Data)
		}
	}

	// 3. Import Twitter cookies in multiple formats: Cookie-Editor JSON (with unrelated domain filtered),
	// Copy as cURL ($'...' bash syntax), and desktop persisted twitter-session.json (RFC3339 expires).
	for _, tc := range []struct {
		name     string
		payload  string
		wantTok  string
		wantCT0  string
		wantUser string
	}{
		{
			name:     "cookie-editor-json",
			payload:  `[{"name":"auth_token","value":"tw_json_tok","domain":".x.com","path":"/","httpOnly":true,"secure":true},{"name":"ct0","value":"tw_json_ct0","domain":".twitter.com","path":"/"},{"name":"twid","value":"u%3D778899","domain":".x.com"},{"name":"other","value":"ignored","domain":".google.com"}]`,
			wantTok:  "tw_json_tok",
			wantCT0:  "tw_json_ct0",
			wantUser: "778899",
		},
		{
			name:    "copy-as-curl",
			payload: `curl 'https://x.com/home' -H $'cookie: auth_token=tw_curl_tok; ct0=tw_curl_ct0; twid=u%3D112233'`,
			wantTok: "tw_curl_tok",
			wantCT0: "tw_curl_ct0",
		},
		{
			name:     "desktop-session-json",
			payload:  `{"is_authenticated":true,"nickname":"@alice","cookies":[{"name":"auth_token","value":"tw_desk_tok","domain":"x.com","path":"/","expires":"2099-01-01T00:00:00Z"},{"name":"ct0","value":"tw_desk_ct0","domain":"x.com","path":"/","expires":"2099-01-01T00:00:00Z"}]}`,
			wantTok:  "tw_desk_tok",
			wantCT0:  "tw_desk_ct0",
			wantUser: "@alice",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var imp struct {
				OK      bool        `json:"ok"`
				Account AccountView `json:"account"`
			}
			resp, raw := doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/accounts/twitter/cookie", authHdr, map[string]string{"cookie": tc.payload})
			if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &imp) != nil || !imp.OK || !imp.Account.LoggedIn {
				t.Fatalf("import %s status=%d body=%s", tc.name, resp.StatusCode, raw)
			}
			if tc.wantUser != "" && imp.Account.Username != tc.wantUser {
				t.Fatalf("import %s username=%q, want %q", tc.name, imp.Account.Username, tc.wantUser)
			}
			rawDisk, err := os.ReadFile(twSessPath)
			if err != nil {
				t.Fatal(err)
			}
			var disk persistedPluginSession
			if err := json.Unmarshal(rawDisk, &disk); err != nil {
				t.Fatalf("decode twitter-session.json: %v", err)
			}
			hasDomainTok := map[string]bool{}
			for _, ck := range disk.Cookies {
				if ck.Name == "auth_token" && ck.Value == tc.wantTok {
					hasDomainTok[ck.Domain] = true
				}
				if ck.Name == "other" {
					t.Fatalf("unrelated domain cookie leaked into twitter-session.json: %+v", ck)
				}
			}
			if !hasDomainTok["x.com"] || !hasDomainTok["twitter.com"] {
				t.Fatalf("twitter-session.json missing x.com/twitter.com domains: %+v", disk.Cookies)
			}
		})
	}

	// 4. Import other official CapCookieAuth plugins + seed Emby secrets/origins/kv.
	for platform, cookie := range map[string]string{
		"ins":    "sessionid=ig_tok_1; ds_user_id=501",
		"xhs":    "web_session=xhs_tok_1",
		"zhihu":  "z_c0=zh_tok_1",
		"weread": "wr_skey=wr_tok_1; wr_vid=9001",
	} {
		resp, raw = doAdminReq(t, nil, http.MethodPost, srv.AdminURL()+"/admin/api/accounts/"+platform+"/cookie", authHdr, map[string]string{"cookie": cookie})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("import %s status=%d body=%s", platform, resp.StatusCode, raw)
		}
	}
	if err := writeAtomic0600(filepath.Join(dataDir, "Douyin", "emby-secrets.json"), []byte(`{"emby_active_token":"emby_tok_1"}`)); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic0600(filepath.Join(dataDir, "Douyin", "emby-origins.json"), []byte(`["http://192.168.1.50:8096"]`)); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic0600(filepath.Join(dataDir, "Douyin", "emby-kv.json"), []byte(`{"emby_active_conn":"{\"url\":\"http://192.168.1.50:8096\"}"}`)); err != nil {
		t.Fatal(err)
	}

	// 5. Companion export must include ALL official plugin sessions + Emby state.
	exp, err := srv.exportCompanionFiles(context.Background(), []string{companion.PartConfig, companion.PartSessions})
	if err != nil {
		t.Fatalf("exportCompanionFiles: %v", err)
	}
	exported := map[string][]byte{}
	for _, f := range exp.Files {
		exported[f.Path] = f.Data
	}
	for _, want := range []string{
		"Douyin/twitter-session.json",
		"Douyin/ins-session.json",
		"Douyin/xhs-session.json",
		"Douyin/zhihu-session.json",
		"Douyin/weread-session.json",
		"Douyin/emby-secrets.json",
		"Douyin/emby-origins.json",
		"Douyin/emby-kv.json",
	} {
		if len(exported[want]) == 0 {
			t.Fatalf("companion export missing %q", want)
		}
	}

	// 6. Backup export -> restore into a fresh daemon preserves twitter + emby state.
	resp, backupRaw := doAdminReq(t, nil, http.MethodGet, srv.AdminURL()+"/admin/api/backup/export", authHdr, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("backup export status=%d body=%s", resp.StatusCode, backupRaw)
	}
	srv2, err := New(Config{
		DataDir:       t.TempDir(),
		ServerName:    "Restored",
		EphemeralPort: true,
		AdminAddr:     "127.0.0.1:0",
		AdminToken:    "restore-tok",
		Logger:        log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv2.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv2.Close()
	authHdr2 := map[string]string{
		"Authorization": "Bearer restore-tok",
		"Content-Type":  "application/json",
	}
	resp, raw = doAdminReq(t, nil, http.MethodPost, srv2.AdminURL()+"/admin/api/backup/import", authHdr2, json.RawMessage(backupRaw))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("backup import status=%d body=%s", resp.StatusCode, raw)
	}
	exp2, err := srv2.exportCompanionFiles(context.Background(), []string{companion.PartConfig, companion.PartSessions})
	if err != nil {
		t.Fatal(err)
	}
	exported2 := map[string][]byte{}
	for _, f := range exp2.Files {
		exported2[f.Path] = f.Data
	}
	if !strings.Contains(string(exported2["Douyin/twitter-session.json"]), "tw_desk_tok") {
		t.Fatalf("restored daemon missing twitter session: %s", exported2["Douyin/twitter-session.json"])
	}
	if !strings.Contains(string(exported2["Douyin/emby-secrets.json"]), "emby_tok_1") {
		t.Fatalf("restored daemon missing emby secrets: %s", exported2["Douyin/emby-secrets.json"])
	}

	// 7. Logout twitter removes session file and stops exporting it.
	resp, raw = doAdminReq(t, nil, http.MethodDelete, srv.AdminURL()+"/admin/api/accounts/twitter", authHdr, "{}")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE twitter status=%d body=%s", resp.StatusCode, raw)
	}
	expAfterLogout, err := srv.exportCompanionFiles(context.Background(), []string{companion.PartSessions})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range expAfterLogout.Files {
		if f.Path == "Douyin/twitter-session.json" {
			t.Fatalf("logged-out twitter session still exported: %s", f.Data)
		}
	}
}
