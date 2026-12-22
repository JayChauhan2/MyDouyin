package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"douyin/internal/companion"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/tiktok"
	"douyin/internal/tvbox"
	"douyin/internal/yt"
)

// Turning on 客厅伴侣服务 serves a TV that pairs by the code shown: it gets
// this machine's sign-ins, and the setting is saved.
func TestCompanionServiceServesAPairedTV(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	sess := filepath.Join(root, "Douyin", "bilibili-session.json")
	if err := os.MkdirAll(filepath.Dir(sess), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(sess, []byte(`{"SESSDATA":"desk"}`), 0o600)

	a := &app{settingsFile: filepath.Join(root, "Douyin", "settings.json")}
	a.setCompanion(true, false)
	defer a.setCompanion(false, false)
	if a.comp.srv == nil || !a.current().Companion {
		t.Fatalf("service not on: %q", a.comp.err)
	}
	code, _ := a.comp.srv.NewCode()
	tv := companion.NewClient(filepath.Join(t.TempDir(), "pair.json"), "tv-1", "客厅电视")
	ctx := context.Background()
	if _, err := tv.Pair(ctx, "127.0.0.1", a.comp.srv.Port(), code); err != nil {
		t.Fatal(err)
	}
	exp, err := tv.Export(ctx, companion.PartSessions)
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.Files) != 1 || exp.Files[0].Path != "Douyin/bilibili-session.json" || string(exp.Files[0].Data) != `{"SESSDATA":"desk"}` {
		t.Fatalf("export = %+v", exp.Files)
	}
	a.setCompanion(false, false)
	if a.comp.srv != nil || a.current().Companion {
		t.Fatal("service still on")
	}
}

type companionYTService struct {
	stubYTService
	home []string
}

func (s *companionYTService) HomeSigning(context.Context) (yt.PageSigning, error) {
	if len(s.home) == 0 {
		return yt.PageSigning{}, nil
	}
	name := s.home[0]
	s.home = s.home[1:]
	if name == "" {
		return yt.PageSigning{}, errors.New("home unavailable")
	}
	return yt.PageSigning{
		BgChallenge: &yt.BotGuardChallenge{Program: name, GlobalName: "vm", InterpreterJS: "script"},
		YTCfgRaw:    `{"page":"` + name + `"}`,
	}, nil
}

func (*companionYTService) WaaCreate(context.Context) (*yt.BotGuardChallenge, error) {
	return &yt.BotGuardChallenge{Program: "waa", GlobalName: "vm", InterpreterJS: "script"}, nil
}

type companionYTPage struct{ program string }

func (p *companionYTPage) EvalContext(_ context.Context, js string) (any, error) {
	if strings.Contains(js, "document.readyState") {
		return "ready", nil
	}
	if _, args, ok := strings.Cut(js, "const args = "); ok {
		var snap struct{ Program, GlobalName, InterpJS, YTCfg string }
		if err := json.NewDecoder(strings.NewReader(args)).Decode(&snap); err != nil {
			return nil, err
		}
		if snap.GlobalName != "vm" || snap.InterpJS != "script" || (snap.Program != "waa" && snap.YTCfg != `{"page":"`+snap.Program+`"}`) {
			return nil, errors.New("mismatched BotGuard challenge and ytcfg")
		}
		p.program = snap.Program
		return `{"ok":true,"bgResp":"snapshot"}`, nil
	}
	out, _ := json.Marshal(map[string]any{"ok": true, "tok": []byte(p.program)})
	return string(out), nil
}

func TestCompanionYTPageSigning(t *testing.T) {
	watch := companion.YTPrepareRequest{VideoID: "v", ServerABRURL: "https://example.org/play",
		BgChallenge: &companion.YTBgChallenge{Program: "watch", GlobalName: "vm", InterpreterJS: "script"},
		YTCfgRaw:    `{"page":"watch"}`}
	legacy := companion.YTPrepareRequest{VideoID: watch.VideoID, ServerABRURL: watch.ServerABRURL}
	mint := companion.YTPrepareRequest{VideoID: watch.VideoID}
	for _, tc := range []struct {
		name string
		home []string
		reqs []companion.YTPrepareRequest
		want []string
	}{
		{"watch", []string{"fresh"}, []companion.YTPrepareRequest{watch, mint, mint}, []string{"watch", "fresh", "fresh"}},
		{"legacy", []string{"home", "fresh"}, []companion.YTPrepareRequest{legacy, mint, legacy}, []string{"home", "fresh", "fresh"}},
		{"outage", []string{"", "home"}, []companion.YTPrepareRequest{legacy, legacy}, []string{"waa", "home"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{posted: make(chan func()), yt: &ytApp{svc: &companionYTService{home: tc.home}}}
			p := &companionYTPage{}
			a.ytWeb.a = a
			a.ytWeb.v = &ytSigningView{Page: func() ytSigningPage { return p }, Destroy: func() {}}
			go func() {
				for fn := range a.posted {
					fn()
				}
			}()
			defer close(a.posted)
			defer a.call(a.ytWeb.destroy)
			srv := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir()}, a.companionHandlers())
			if err := srv.Start(); err != nil {
				t.Fatal(err)
			}
			defer srv.Close()
			code, _ := srv.NewCode()
			tv := companion.NewClient(filepath.Join(t.TempDir(), "pair.json"), "tv", "TV")
			if _, err := tv.Pair(t.Context(), "127.0.0.1", srv.Port(), code); err != nil {
				t.Fatal(err)
			}
			for i, req := range tc.reqs {
				got, err := tv.YTPrepare(t.Context(), req)
				if err != nil || string(got.PoToken) != tc.want[i] {
					t.Fatalf("request %d signed with %q, want %q, err=%v", i, got.PoToken, tc.want[i], err)
				}
			}
		})
	}
}

func TestTVSendToLivingRoomEpisode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                                string
		count, epIdx, wantNumber, wantIndex int
	}{
		{"movie", 1, 0, 1, 0},
		{"series first", 3, 0, 1, 0},
		{"series last", 3, 2, 3, 2},
		{"unknown episode", 1, -1, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tp := &tvPlayer{
				site:   tvbox.Site{Key: "cms"},
				vod:    tvbox.Vod{ID: "42"},
				detail: tvbox.VodDetail{Routes: []tvbox.PlayRoute{{Episodes: make([]tvbox.Episode, tc.count)}}},
				epIdx:  tc.epIdx,
				resume: 42 * time.Second,
			}
			var a app
			var h companion.Handoff
			a.tvSendToLivingRoom(tp, func(sent companion.Handoff) int {
				h = sent
				return 1
			})
			if h.Item.Episode != tc.wantNumber || h.Episode != tc.wantIndex || h.Item.Progress != 42*time.Second || h.PositionSec != 42 {
				t.Fatalf("handoff = %+v, want item episode %d and playback index %d at 42s", h, tc.wantNumber, tc.wantIndex)
			}
		})
	}
}

func TestCompanionAddressNote(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		addrs []string
		port  int
		want  string
	}{
		{"single LAN IP", []string{"192.168.31.88"}, 54321, "地址 192.168.31.88:54321"},
		{"multiple capped at 3", []string{"192.168.31.88", "10.0.0.5", "172.16.1.9", "172.16.2.9"}, 54321, "地址 192.168.31.88:54321 / 10.0.0.5:54321 / 172.16.1.9:54321"},
		{"fallback to port when no LAN IP", nil, 54321, "端口 54321"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := companionAddressNote(tc.addrs, tc.port); got != tc.want {
				t.Fatalf("companionAddressNote(%v, %d) = %q, want %q", tc.addrs, tc.port, got, tc.want)
			}
		})
	}
}

func TestCompanionExportIncludesFanqieSessionAndShelf(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	shelfPath := filepath.Join(root, "Douyin", "fanqie", "fanqie-shelf.json")
	if err := os.MkdirAll(filepath.Dir(shelfPath), 0o700); err != nil {
		t.Fatal(err)
	}
	wantShelf := `{"version":1,"items":[{"book_id":"7100000001","source_id":"fanqie","title":"桌面书架书","in_shelf":true}]}`
	if err := os.WriteFile(shelfPath, []byte(wantShelf), 0o600); err != nil {
		t.Fatal(err)
	}

	wantSession := `{"cookies":{"sessionid":"desk-fq-sess"},"user_id":"42","nickname":"桌面番茄"}`
	oldFn := companionFanqieSessionFn
	companionFanqieSessionFn = func() (string, error) { return wantSession, nil }
	t.Cleanup(func() { companionFanqieSessionFn = oldFn })

	exp, err := companionExport(context.Background(), []string{companion.PartConfig, companion.PartSessions})
	if err != nil {
		t.Fatalf("companionExport: %v", err)
	}
	files := make(map[string][]byte, len(exp.Files))
	for _, f := range exp.Files {
		files[f.Path] = f.Data
	}
	if string(files["Douyin/fanqie/fanqie-shelf.json"]) != wantShelf {
		t.Fatalf("exported shelf = %q, want %q", string(files["Douyin/fanqie/fanqie-shelf.json"]), wantShelf)
	}
	sessData, ok := files[companionFanqieSessionPath]
	if !ok {
		t.Fatalf("missing %s in export: %v", companionFanqieSessionPath, exp.Files)
	}
	// Verify exported session bytes are directly readable by TV's fq.FileSecretStore & AuthManager.
	tvSessPath := filepath.Join(t.TempDir(), "fanqie-session.json")
	if err := os.WriteFile(tvSessPath, sessData, 0o600); err != nil {
		t.Fatal(err)
	}
	am, err := fq.NewAuthManager(fq.NewFileSecretStore(tvSessPath), nil, nil, "", "", nil)
	if err != nil {
		t.Fatalf("NewAuthManager from exported session: %v", err)
	}
	st := am.Status()
	if !st.Authenticated || st.Nickname != "桌面番茄" || st.UserID != "42" {
		t.Fatalf("restored auth status = %+v", st)
	}
}

func TestCompanionServiceRebindsStablePortAcrossToggle(t *testing.T) {
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	wantPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	dir := t.TempDir()
	a := &app{settingsFile: filepath.Join(dir, "settings.json")}
	t.Setenv("MYDOUYIN_COMPANION_PORT", strconv.Itoa(wantPort))
	a.setCompanion(true, false)
	if a.comp.srv == nil {
		t.Fatalf("first start failed: %q", a.comp.err)
	}
	if got := a.comp.srv.Port(); got != wantPort {
		a.setCompanion(false, false)
		t.Fatalf("first start port = %d, want %d", got, wantPort)
	}
	a.setCompanion(false, false)

	// Without env override, toggling back on must rebind the persisted port from companion.json.
	t.Setenv("MYDOUYIN_COMPANION_PORT", "")
	a.setCompanion(true, false)
	defer a.setCompanion(false, false)
	if a.comp.srv == nil {
		t.Fatalf("second start failed: %q", a.comp.err)
	}
	if got := a.comp.srv.Port(); got != wantPort {
		t.Fatalf("restarted port = %d, want persisted %d", got, wantPort)
	}
}

func TestCompanionExportIncludesProtectedTikTokCookies(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	restoreProt := tiktok.SetDefaultCookieProtectorForTest(appTestCookieProtector{key: 0x55})
	defer restoreProt()

	ttClient, err := tiktok.New()
	if err != nil {
		t.Fatalf("tiktok.New: %v", err)
	}
	wantCookies := []dy.Cookie{
		{Name: "sessionid", Value: "desk_tt_sess_secret", Domain: ".tiktok.com", Path: "/", HTTPOnly: true, Secure: true},
		{Name: "tt_chain_token", Value: "desk_tt_chain", Domain: ".tiktok.com", Path: "/", HTTPOnly: true, Secure: true},
	}
	if err := ttClient.SaveCookies(wantCookies); err != nil {
		t.Fatalf("SaveCookies: %v", err)
	}

	// Verify desktop disk has ONLY encrypted cookies.dpapi, never plaintext cookies.json.
	dpapiPath := filepath.Join(root, "TikTok", "cookies.dpapi")
	sealed, err := os.ReadFile(dpapiPath)
	if err != nil {
		t.Fatalf("missing cookies.dpapi: %v", err)
	}
	if bytes.Contains(sealed, []byte("desk_tt_sess_secret")) {
		t.Fatal("cookies.dpapi contains plaintext sessionid")
	}
	plainPath := filepath.Join(root, "TikTok", "cookies.json")
	if _, err := os.Stat(plainPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected no plaintext TikTok/cookies.json on disk, stat err = %v", err)
	}

	// Pair a TV client with the desktop Companion server and request PartSessions.
	a := &app{settingsFile: filepath.Join(root, "Douyin", "settings.json")}
	a.setCompanion(true, false)
	defer a.setCompanion(false, false)
	if a.comp.srv == nil {
		t.Fatalf("companion service failed to start: %q", a.comp.err)
	}
	code, _ := a.comp.srv.NewCode()
	tv := companion.NewClient(filepath.Join(t.TempDir(), "pair.json"), "tv-tt", "客厅电视")
	ctx := context.Background()
	if _, err := tv.Pair(ctx, "127.0.0.1", a.comp.srv.Port(), code); err != nil {
		t.Fatalf("tv.Pair: %v", err)
	}
	exp, err := tv.Export(ctx, companion.PartSessions)
	if err != nil {
		t.Fatalf("tv.Export: %v", err)
	}

	var ttData []byte
	for _, f := range exp.Files {
		if f.Path == companionTikTokCookiesPath {
			ttData = f.Data
			break
		}
	}
	if len(ttData) == 0 {
		t.Fatalf("paired TV export missing %s: %+v", companionTikTokCookiesPath, exp.Files)
	}
	var gotCookies []dy.Cookie
	if err := json.Unmarshal(ttData, &gotCookies); err != nil {
		t.Fatalf("unmarshal exported TikTok cookies: %v", err)
	}
	if !tiktok.LoggedIn(gotCookies) || len(gotCookies) != 2 || gotCookies[0].Value != "desk_tt_sess_secret" || gotCookies[1].Value != "desk_tt_chain" {
		t.Fatalf("exported TikTok cookies = %+v", gotCookies)
	}

	// Exporting to TV must never write plaintext cookies.json to desktop disk.
	if _, err := os.Stat(plainPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("companion export created plaintext TikTok/cookies.json on disk: stat err = %v", err)
	}
}

// Every Douyin account kept on the desktop goes with its export, each with
// its own session's login, so a phone synced from it can switch between
// them (#787). An account whose login ended stays behind.
func TestCompanionExportIncludesEveryDouyinAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	accounts := dy.Accounts{Current: "", List: []dy.Account{
		{Session: "", SecUID: "sec-a", Name: "Alice"},
		{Session: "acc-2", SecUID: "sec-b", Name: "Bob", Avatar: "https://p.example/b.jpg"},
		{Session: "acc-3", SecUID: "sec-c", Name: "Gone"},
	}}
	raw, _ := json.Marshal(accounts)
	if err := os.MkdirAll(filepath.Join(root, "Douyin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Douyin", "accounts.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	old := douyinAccountCookies
	douyinAccountCookies = func(session string) ([]dy.Cookie, error) {
		if session == "acc-3" {
			return []dy.Cookie{{Name: "ttwid", Value: "x"}}, nil
		}
		return []dy.Cookie{{Name: "sessionid", Value: "sess-" + session}}, nil
	}
	t.Cleanup(func() { douyinAccountCookies = old })

	exp, err := companionExport(context.Background(), []string{companion.PartSessions})
	if err != nil {
		t.Fatal(err)
	}
	var logins []dy.SavedLogin
	for _, f := range exp.Files {
		if f.Path == "Douyin/"+dy.LoginsFile {
			logins = dy.ParseLogins(f.Data)
		}
	}
	if len(logins) != 2 || logins[0].SecUID != "sec-a" || dy.SessionOf(logins[0].Cookies) != "sess-" ||
		logins[1].Name != "Bob" || logins[1].Avatar != "https://p.example/b.jpg" || dy.SessionOf(logins[1].Cookies) != "sess-acc-2" {
		t.Fatalf("exported logins %+v", logins)
	}
}

func TestCompanionExportPluginAuthAndEmbyState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	douyinDir := filepath.Join(root, "Douyin")
	if err := os.MkdirAll(douyinDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Guest-only twitter session must NOT be exported; authenticated ins + emby files MUST be exported.
	if err := os.WriteFile(filepath.Join(douyinDir, "twitter-session.json"), []byte(`{"is_authenticated":false,"cookies":[{"name":"guest_id","value":"g1","domain":"x.com"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(douyinDir, "ins-session.json"), []byte(`{"is_authenticated":true,"cookies":[{"name":"sessionid","value":"ig_desk_1","domain":"instagram.com"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(douyinDir, "emby-secrets.json"), []byte(`{"emby_active_token":"emby_desk_1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(douyinDir, "emby-origins.json"), []byte(`["http://10.0.0.5:8096"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(douyinDir, "emby-kv.json"), []byte(`{"emby_active_conn":"{}"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	exp, err := companionExportWithPlugins(context.Background(), []string{companion.PartConfig, companion.PartSessions}, []string{"twitter", "ins", "emby"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range exp.Files {
		got[f.Path] = string(f.Data)
	}
	if _, leaked := got["Douyin/twitter-session.json"]; leaked {
		t.Fatalf("guest-only twitter-session.json should not be exported: %s", got["Douyin/twitter-session.json"])
	}
	for _, want := range []string{"Douyin/ins-session.json", "Douyin/emby-secrets.json", "Douyin/emby-origins.json", "Douyin/emby-kv.json"} {
		if got[want] == "" {
			t.Fatalf("desktop export missing %q (got keys: %v)", want, got)
		}
	}
}
