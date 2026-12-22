package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"douyin/internal/companion"
	"douyin/internal/hub"
	"douyin/internal/tvbox"
)

func newTVBoxImportCore(t *testing.T) *Core {
	t.Helper()
	return &Core{
		env:   &env{profileDir: filepath.Join(t.TempDir(), "Douyin"), cacheDir: t.TempDir(), settings: openSettings("")},
		modes: map[Mode]*lazyMode{ModeTVBox: {mode: ModeTVBox}},
	}
}

func tvboxImportFiles(id string) []companion.File {
	return []companion.File{
		{
			Path: "Douyin/tvbox/tvbox-state.json",
			Data: fmt.Appendf(nil, `{"activeSubId":%q,"subscriptions":[{"id":%q,"url":%q}]}`, id, id, "https://"+id+".example/config"),
		},
		{Path: "Douyin/tvbox/tvbox-favorites.json", Data: fmt.Appendf(nil, `[{"siteKey":%q,"vodId":"favorite"}]`, id)},
		{Path: "Douyin/tvbox/tvbox-history.json", Data: fmt.Appendf(nil, `[{"siteKey":%q,"vodId":"series","episodeIdx":4,"position":90000000000}]`, id)},
	}
}

func TestImportFilesTVBox(t *testing.T) {
	c := newTVBoxImportCore(t)
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	old := a.(*tvboxMode).store
	if _, _, err := old.AddSubscription("TV", "https://tv.example/config"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.ToggleFavorite(tvbox.FavoriteEntry{SiteKey: "tv", VodID: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := old.SaveHistory(tvbox.HistoryEntry{SiteKey: "tv", VodID: "old", EpisodeIdx: 1}); err != nil {
		t.Fatal(err)
	}

	files := tvboxImportFiles("pc")
	if n, err := c.importFiles(files); err != nil || n != len(files) {
		t.Fatalf("imported %d files: %v", n, err)
	}
	for _, f := range files {
		got, err := os.ReadFile(filepath.Join(filepath.Dir(c.env.profileDir), filepath.FromSlash(f.Path)))
		if err != nil || !bytes.Equal(got, f.Data) {
			t.Errorf("%s after import = %s, %v; want %s", f.Path, got, err, f.Data)
		}
	}
	a, err = c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	s := a.(*tvboxMode).store
	if st := s.LoadState(); st.ActiveSubID != "pc" || len(st.Subscriptions) != 1 ||
		st.Subscriptions[0].ID != "pc" || st.Subscriptions[0].URL != "https://pc.example/config" {
		t.Errorf("reopened subscriptions = %+v", st)
	}
	if f := s.Favorites(); len(f) != 1 || f[0].SiteKey != "pc" || f[0].VodID != "favorite" {
		t.Errorf("reopened favorites = %+v", f)
	}
	if h := s.History(); len(h) != 1 || h[0].SiteKey != "pc" || h[0].VodID != "series" ||
		h[0].EpisodeIdx != 4 || h[0].Position != 90*time.Second {
		t.Errorf("reopened history = %+v", h)
	}
}

func TestImportFilesTVBoxConcurrent(t *testing.T) {
	c := newTVBoxImportCore(t)
	first, second := tvboxImportFiles("first"), tvboxImportFiles("second")
	if _, err := c.importFiles(first); err != nil {
		t.Fatal(err)
	}

	check := func() {
		t.Helper()
		a, err := c.mode(ModeTVBox)
		if err != nil {
			t.Error(err)
			return
		}
		s := a.(*tvboxMode).store
		st, f, h := s.LoadState(), s.Favorites(), s.History()
		id := st.ActiveSubID
		if (id != "first" && id != "second") || len(st.Subscriptions) != 1 || st.Subscriptions[0].ID != id ||
			len(f) != 1 || f[0].SiteKey != id || len(h) != 1 || h[0].SiteKey != id {
			t.Errorf("mixed import: state %+v, favorites %+v, history %+v", st, f, h)
		}
	}
	// Pairing can start a sync while the user requests another and opens MyTV.
	for range 10 {
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, files := range [][]companion.File{first, second} {
			wg.Go(func() {
				<-start
				if n, err := c.importFiles(files); err != nil || n != len(files) {
					t.Errorf("imported %d files: %v", n, err)
				}
			})
		}
		close(start)
		check()
		wg.Wait()
		check()
	}
}

func TestSlowUploadDoesNotHoldProfiles(t *testing.T) {
	c := newTVBoxImportCore(t)
	pr, pw := io.Pipe()
	var got map[string]string
	done := make(chan error, 1)
	go func() {
		_, err := c.usingModes(func(r *http.Request) (any, error) {
			return nil, decodeBody(r, &got)
		})(httptest.NewRequest("POST", "/api/v1/tvbox/sources", pr))
		done <- err
	}()
	io.WriteString(pw, `{"url":`)
	if !c.profileMu.TryLock() {
		t.Fatal("a request still uploading its body blocks companion import")
	}
	c.profileMu.Unlock()
	io.WriteString(pw, `"https://tv.example/config"}`)
	pw.Close()
	if err := <-done; err != nil || got["url"] != "https://tv.example/config" {
		t.Fatalf("body = %v, %v", got, err)
	}
}

func TestOverlappingSyncsKeepNewestSnapshot(t *testing.T) {
	var mu sync.Mutex
	exports := 0
	firstHeld := make(chan struct{})
	release := make(chan struct{})
	srv := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "PC"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			mu.Lock()
			exports++
			n := exports
			mu.Unlock()
			if n == 1 {
				close(firstHeld)
				<-release
			}
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/bilibili-session.json", Data: fmt.Appendf(nil, `{"SESSDATA":"snapshot-%d"}`, n)},
			}}, nil
		},
	})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c := startCore(t, Config{DeviceID: "tv", DeviceName: "TV"})
	events := dialWS(t, c, "/api/v1/events")
	code, _ := srv.NewCode()
	if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srv.Port(), "code": code}, nil); st != 200 {
		t.Fatalf("pair: %d", st)
	}
	<-firstHeld // the core's own sync after pairing has the older snapshot
	synced := make(chan int, 1)
	go func() { synced <- call(t, c, "POST", "/api/v1/companion/sync", nil, nil) }() // the TV app's sync
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := exports
		mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	if st := <-synced; st != 200 {
		t.Fatalf("sync: %d", st)
	}
	readEvent(t, events, EvToast) // the pairing's own sync has finished
	mu.Lock()
	want := fmt.Sprintf(`{"SESSDATA":"snapshot-%d"}`, exports)
	mu.Unlock()
	if got, err := os.ReadFile(filepath.Join(c.env.profileDir, "bilibili-session.json")); err != nil || string(got) != want {
		t.Fatalf("session after overlapping syncs = %s, %v; want %s", got, err, want)
	}
}

func TestImportFilesTVBoxPendingProgress(t *testing.T) {
	c := newTVBoxImportCore(t)
	log, err := hub.OpenLog("")
	if err != nil {
		t.Fatal(err)
	}
	c.env.hub = log
	c.comp = &companionState{client: &companion.Client{}}
	a, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	tv := a.(*tvboxMode)
	tv.mu.Lock() // Hold Report before it saves the old episode history.
	req := httptest.NewRequest("POST", "/api/v1/play/progress", strings.NewReader(`{"source":"tvbox","id":"tv::old","episodeIndex":1}`))
	_, err = c.progress(req)
	if c.profileMu.TryLock() {
		c.profileMu.Unlock()
		t.Error("an import could close MyTV with a progress report still pending")
	}
	tv.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	f := companion.File{Path: "Douyin/tvbox/tvbox-history.json", Data: []byte(`[]`)}
	if _, err := c.importFiles([]companion.File{f}); err != nil {
		t.Fatal(err)
	}
	if h := tv.store.History(); len(h) != 1 || h[0].VodID != "old" {
		t.Fatalf("pending progress did not finish: %+v", h)
	}
	path := filepath.Join(tv.dir, "tvbox-history.json")
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, f.Data) {
		t.Errorf("history after pending progress and import = %s, %v", b, err)
	}
}

func TestCompanionPairMessage(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("dial tcp: %w", syscall.EHOSTUNREACH), "无路由"},
		{errors.New("connect: no route to host"), "无路由"},
		{errors.New("connect: EHOSTUNREACH"), "无路由"},
		{errors.New("connect: connection refused"), "拒绝连接"},
		{errors.New("read tcp: i/o timeout"), "超时"},
	} {
		got := companionPairMessage(tc.err)
		for _, part := range []string{tc.want, "同一局域网", "VPN", "AP 隔离", "实体网卡"} {
			if !strings.Contains(got, part) {
				t.Errorf("%v: missing %q in %q", tc.err, part, got)
			}
		}
	}
	if got := companionPairMessage(errors.New("配对码已过期")); got != "配对码已过期" {
		t.Errorf("non-network failure changed: %q", got)
	}
}

func TestCompPairHostPortAndAutoProbe(t *testing.T) {
	srv := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "书房电脑"}, companion.Handlers{})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	t.Run("inline host:port splits port", func(t *testing.T) {
		c := startCore(t, Config{DeviceID: "tv-inline", DeviceName: "TV"})
		code, _ := srv.NewCode()
		var out struct {
			Paired   bool   `json:"paired"`
			PeerName string `json:"peerName"`
		}
		st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{
			"host": fmt.Sprintf("127.0.0.1:%d", srv.Port()),
			"port": 0,
			"code": code,
		}, &out)
		if st != http.StatusOK || !out.Paired || out.PeerName != "书房电脑" {
			t.Fatalf("pair with host:port = %d %+v", st, out)
		}
	})

	t.Run("port=0 probes host for live port", func(t *testing.T) {
		c := startCore(t, Config{DeviceID: "tv-probe", DeviceName: "TV"})
		probedHost := ""
		c.comp.probeHost = func(_ context.Context, host string, _ time.Duration) (companion.Peer, error) {
			probedHost = host
			return companion.Peer{ID: "p1", Name: "书房电脑", Host: host, Port: srv.Port()}, nil
		}
		code, _ := srv.NewCode()
		var out struct {
			Paired bool `json:"paired"`
		}
		st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{
			"host": "127.0.0.1",
			"port": 0,
			"code": code,
		}, &out)
		if st != http.StatusOK || !out.Paired || probedHost != "127.0.0.1" {
			t.Fatalf("pair with port=0 = %d %+v probed=%q", st, out, probedHost)
		}
	})

	t.Run("port=0 probe failure returns guidance", func(t *testing.T) {
		c := startCore(t, Config{DeviceID: "tv-probe-fail", DeviceName: "TV"})
		c.comp.probeHost = func(_ context.Context, _ string, _ time.Duration) (companion.Peer, error) {
			return companion.Peer{}, companion.ErrProbeTimeout
		}
		var out struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{
			"host": "192.168.31.88",
			"port": 0,
			"code": "123456",
		}, &out)
		if st != http.StatusBadGateway || out.Error.Code != "pair_failed" || !strings.Contains(out.Error.Message, "IP:端口") ||
			!strings.Contains(out.Error.Message, "超时") || !strings.Contains(out.Error.Message, "AP 隔离") {
			t.Fatalf("probe fail = %d %+v", st, out)
		}
	})

	t.Run("invalid port returns 400", func(t *testing.T) {
		c := startCore(t, Config{DeviceID: "tv-bad-port", DeviceName: "TV"})
		st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{
			"host": "192.168.31.88:99999",
			"port": 0,
			"code": "123456",
		}, nil)
		if st != http.StatusBadRequest {
			t.Fatalf("bad port status = %d, want 400", st)
		}
	})
}

func TestCompanionProxyOnlyFillsEmptyDevice(t *testing.T) {
	c := startCore(t, Config{DeviceID: "phone-proxy"})
	const desktop = "http://192.168.1.2:7890"
	snap := companionSnapshot{PeerID: "A", Settings: companionDesktopSettings{
		HasSettings: true, ProxyURL: desktop, TikTokRegion: "JP",
	}}
	apply := func(s companionSnapshot, proxy, region string) {
		t.Helper()
		if err := c.applyCompanionSnapshot(s); err != nil {
			t.Fatal(err)
		}
		if got := c.env.settings.Get(); got.ProxyURL != proxy || got.TikTokRegion != region {
			t.Fatalf("unexpected proxy or region after applying %s", s.PeerID)
		}
	}
	apply(snap, desktop, "JP")
	apply(companionSnapshot{PeerID: "B"}, desktop, "JP")
	files := []companion.File{{Path: "Douyin/settings.json", Data: []byte(`{"proxyUrl":"http://192.168.1.3:8080","tiktokRegion":"US"}`)}}
	if _, err := c.importFiles(files); err != nil {
		t.Fatal(err)
	}
	if got := c.env.settings.Get(); got.ProxyURL != desktop || got.TikTokRegion != "US" {
		t.Fatal("direct import should keep the existing proxy and sync the region")
	}
	if st := call(t, c, "PUT", "/api/v1/settings", map[string]string{"proxyUrl": ""}, nil); st != http.StatusOK {
		t.Fatalf("clear proxy: %d", st)
	}
	apply(companionSnapshot{PeerID: "C", Settings: companionDesktopSettings{HasSettings: true, TikTokRegion: "SG"}}, "", "SG")
	apply(snap, desktop, "JP")
}

func TestCompanionMultiHistoryOfflineSnapshotSwitchAndRemove(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	srvA := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "书房电脑"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/settings.json", Data: []byte(`{"proxyUrl":"http://127.0.0.1:7891","tiktokRegion":"US"}`)},
				{Path: "Douyin/bilibili-session.json", Data: []byte(`{"SESSDATA":"sess-A"}`)},
				{Path: "Douyin/tvbox/tvbox-state.json", Data: []byte(`{"activeSubId":"sub-a","subscriptions":[{"id":"sub-a","name":"源A","url":"https://a.example/sub.json"}]}`)},
			}}, nil
		},
	})
	if err := srvA.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvA.Close()

	srvB := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "MyDouyin NAS"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/settings.json", Data: []byte(`{"proxyUrl":"http://127.0.0.1:7892","tiktokRegion":"JP"}`)},
				{Path: "Douyin/youtube-session.json", Data: []byte(`{"yt":"sess-B"}`)},
				{Path: "Douyin/tvbox/tvbox-state.json", Data: []byte(`{"activeSubId":"sub-b","subscriptions":[{"id":"sub-b","name":"源B","url":"https://b.example/sub.json"}]}`)},
			}}, nil
		},
	})
	if err := srvB.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvB.Close()

	srvC := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "无代理设备"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/settings.json", Data: []byte(`{"proxyUrl":"","tiktokRegion":"SG"}`)},
				{Path: "Douyin/tvbox/tvbox-state.json", Data: []byte(`{"activeSubId":"sub-c","subscriptions":[{"id":"sub-c","name":"源C","url":"https://c.example/sub.json"}]}`)},
			}}, nil
		},
	})
	if err := srvC.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvC.Close()

	c := startCore(t, Config{DeviceID: "tv-history", DeviceName: "客厅电视"})
	events := dialWS(t, c, "/api/v1/events")

	// Seed local additive stores (hub history + live follows) to ensure switching never deletes them.
	c.env.hub.Record(hub.Item{Source: hub.Bili, ID: "BVLOCAL", Title: "本地记录", WatchedAt: time.Now()})
	localFollowsPath := filepath.Join(c.env.profileDir, "live-follows.json")
	if err := writeFileAtomic(localFollowsPath, []byte(`{"follows":[{"platform":"huya","roomId":"100","name":"本地主播"}]}`)); err != nil {
		t.Fatal(err)
	}

	// 1. Pair and sync Companion A.
	codeA, _ := srvA.NewCode()
	var pairA struct {
		PeerID string `json:"peerId"`
	}
	if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srvA.Port(), "code": codeA}, &pairA); st != http.StatusOK {
		t.Fatalf("pair A: %d", st)
	}
	_ = readEvent(t, events, EvToast)

	if s := c.env.settings.Get(); s.ProxyURL != "http://127.0.0.1:7891" || s.TikTokRegion != "US" {
		t.Fatal("A did not populate the empty device proxy and region")
	}
	const localProxy = "http://192.168.1.10:8080"
	if st := call(t, c, "PUT", "/api/v1/settings", map[string]string{"proxyUrl": localProxy}, nil); st != http.StatusOK {
		t.Fatalf("change device proxy: %d", st)
	}
	if _, err := c.syncCompanion(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.env.settings.Get().ProxyURL != localProxy {
		t.Fatal("syncing A again overwrote the device proxy")
	}

	// 2. Pair and sync Companion C (empty proxyUrl) then Companion B (proxyUrl B + youtube session).
	codeC, _ := srvC.NewCode()
	var pairC struct {
		PeerID string `json:"peerId"`
	}
	if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srvC.Port(), "code": codeC}, &pairC); st != http.StatusOK {
		t.Fatalf("pair C: %d", st)
	}
	_ = readEvent(t, events, EvToast)
	if s := c.env.settings.Get(); s.ProxyURL != localProxy || s.TikTokRegion != "SG" {
		t.Fatal("C should preserve the device proxy and update the region")
	}

	codeB, _ := srvB.NewCode()
	var pairB struct {
		PeerID string `json:"peerId"`
	}
	if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srvB.Port(), "code": codeB}, &pairB); st != http.StatusOK {
		t.Fatalf("pair B: %d", st)
	}
	_ = readEvent(t, events, EvToast)

	if s := c.env.settings.Get(); s.ProxyURL != localProxy || s.TikTokRegion != "JP" {
		t.Fatalf("settings after B = %+v", s)
	}
	if _, err := os.Stat(filepath.Join(c.env.profileDir, "bilibili-session.json")); !os.IsNotExist(err) {
		t.Fatalf("stale bilibili-session.json from A was not cleaned when syncing B: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(c.env.profileDir, "youtube-session.json")); err != nil || string(got) != `{"yt":"sess-B"}` {
		t.Fatalf("youtube-session.json after B = %s, %v", got, err)
	}

	// Verify GET /api/v1/companion/status returns all 3 saved peers with snapshot counts.
	var status struct {
		Paired     bool                 `json:"paired"`
		PeerID     string               `json:"peerId"`
		LastSyncAt string               `json:"lastSyncAt"`
		Saved      []savedCompanionView `json:"saved"`
	}
	if st := call(t, c, "GET", "/api/v1/companion/status", nil, &status); st != http.StatusOK {
		t.Fatalf("status: %d", st)
	}
	if !status.Paired || status.PeerID != pairB.PeerID || status.LastSyncAt == "" || len(status.Saved) != 3 {
		t.Fatalf("status = %+v", status)
	}

	// 3. Stop Companion A and C completely (OFFLINE!), then activate Companion A.
	srvA.Close()
	srvC.Close()

	var actA activateCompanionResult
	if st := call(t, c, "POST", "/api/v1/companion/activate", map[string]any{"peerId": pairA.PeerID}, &actA); st != http.StatusOK {
		t.Fatalf("activate A: %d", st)
	}
	if !actA.OK || actA.PeerID != pairA.PeerID || actA.PeerName != "书房电脑" || actA.Online || !actA.AppliedSnapshot || actA.LastSyncAt == "" {
		t.Fatalf("activate A result = %+v", actA)
	}

	// Companion A's cached settings, session, and TVBox subscription must be restored while A is offline.
	if s := c.env.settings.Get(); s.ProxyURL != localProxy || s.TikTokRegion != "US" {
		t.Fatalf("settings after offline switch to A = %+v", s)
	}
	if got, err := os.ReadFile(filepath.Join(c.env.profileDir, "bilibili-session.json")); err != nil || string(got) != `{"SESSDATA":"sess-A"}` {
		t.Fatalf("bilibili-session.json after offline switch to A = %s, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(c.env.profileDir, "youtube-session.json")); !os.IsNotExist(err) {
		t.Fatalf("stale youtube-session.json from B remained after switching to A: %v", err)
	}
	aMode, err := c.mode(ModeTVBox)
	if err != nil {
		t.Fatal(err)
	}
	if tvSt := aMode.(*tvboxMode).store.LoadState(); tvSt.ActiveSubID != "sub-a" {
		t.Fatalf("TVBox activeSubId after offline switch to A = %q, want sub-a", tvSt.ActiveSubID)
	}

	// Additive user stores (hub history & live-follows.json) must remain untouched.
	if _, err := os.Stat(localFollowsPath); err != nil {
		t.Fatalf("local live-follows.json was deleted on switch: %v", err)
	}
	if len(c.env.hub.Recent(0)) == 0 {
		t.Fatal("local hub watch history was cleared on switch")
	}

	// 4. Switch offline to Companion C (no proxy) without clearing the device proxy.
	var actC activateCompanionResult
	if st := call(t, c, "POST", "/api/v1/companion/activate", map[string]any{"peerId": pairC.PeerID}, &actC); st != http.StatusOK {
		t.Fatalf("activate C: %d", st)
	}
	if !actC.AppliedSnapshot || c.env.settings.Get().ProxyURL != localProxy || c.env.settings.Get().TikTokRegion != "SG" {
		t.Fatalf("offline switch to no-proxy C failed: res=%+v settings=%+v", actC, c.env.settings.Get())
	}

	// 5. Disconnect active companion (DELETE /api/v1/companion/pair) keeps saved history intact.
	if st := call(t, c, "DELETE", "/api/v1/companion/pair", nil, nil); st != http.StatusOK {
		t.Fatalf("disconnect: %d", st)
	}
	status = struct {
		Paired     bool                 `json:"paired"`
		PeerID     string               `json:"peerId"`
		LastSyncAt string               `json:"lastSyncAt"`
		Saved      []savedCompanionView `json:"saved"`
	}{}
	if st := call(t, c, "GET", "/api/v1/companion/status", nil, &status); st != http.StatusOK {
		t.Fatalf("status after disconnect: %d", st)
	}
	if status.Paired || len(status.Saved) != 3 {
		t.Fatalf("status after disconnect = %+v, want paired=false and 3 saved entries", status)
	}

	// 6. Permanently delete Companion A (DELETE /api/v1/companion/saved/{id}) removes record & snapshot file.
	snapAPath := c.companionSnapshotPath(pairA.PeerID)
	if _, err := os.Stat(snapAPath); err != nil {
		t.Fatalf("expected snapshot A at %s: %v", snapAPath, err)
	}
	if st := call(t, c, "DELETE", "/api/v1/companion/saved/"+pairA.PeerID, nil, nil); st != http.StatusOK {
		t.Fatalf("delete saved A: %d", st)
	}
	if _, err := os.Stat(snapAPath); !os.IsNotExist(err) {
		t.Fatalf("snapshot A file still exists after DELETE /saved: %v", err)
	}
	if st := call(t, c, "GET", "/api/v1/companion/status", nil, &status); st != http.StatusOK {
		t.Fatalf("status after remove A: %d", st)
	}
	if len(status.Saved) != 2 {
		t.Fatalf("saved count after remove A = %d, want 2", len(status.Saved))
	}
}

func TestCompanionSyncPreservesTTSConfigOnDisk(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	srvTTS := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "NAS-TTS"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{
					Path: "Douyin/settings.json",
					Data: []byte(`{
						"tiktokRegion": "JP",
						"tts": {"provider":"openai","apiUrl":"https://tts.nas.local/v1","apiKey":"sk-nas-tts","model":"tts-1","voice":"nova"},
						"fqTTS": {"provider":"openai","openAIBaseURL":"https://tts.nas.local/v1","openAIModel":"tts-1","openAIVoice":"nova"}
					}`),
				},
			}}, nil
		},
	})
	if err := srvTTS.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvTTS.Close()

	srvNoTTS := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "PC-NoTTS"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/settings.json", Data: []byte(`{"tiktokRegion":"US"}`)},
			}}, nil
		},
	})
	if err := srvNoTTS.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvNoTTS.Close()

	c := startCore(t, Config{DeviceID: "tv-tts", DeviceName: "客厅电视"})
	events := dialWS(t, c, "/api/v1/events")

	// Seed an unrelated key in <profileDir>/settings.json to prove companion sync preserves it.
	settingsPath := filepath.Join(c.env.profileDir, "settings.json")
	if err := writeFileAtomic(settingsPath, []byte(`{"customLocal":"keep-me"}`)); err != nil {
		t.Fatal(err)
	}

	codeA, _ := srvTTS.NewCode()
	var pairA struct {
		PeerID string `json:"peerId"`
	}
	if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srvTTS.Port(), "code": codeA}, &pairA); st != http.StatusOK {
		t.Fatalf("pair A: %d", st)
	}
	_ = readEvent(t, events, EvToast)

	readSettingsDoc := func() map[string]any {
		t.Helper()
		raw, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatalf("read %s: %v", settingsPath, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("unmarshal %s: %v (%s)", settingsPath, err, raw)
		}
		return doc
	}

	doc := readSettingsDoc()
	if doc["customLocal"] != "keep-me" {
		t.Fatalf("unrelated key lost: %+v", doc)
	}
	ttsObj, _ := doc["tts"].(map[string]any)
	fqTTSObj, _ := doc["fqTTS"].(map[string]any)
	if ttsObj["apiUrl"] != "https://tts.nas.local/v1" || ttsObj["apiKey"] != "sk-nas-tts" || ttsObj["voice"] != "nova" {
		t.Fatalf("synced tts = %+v", ttsObj)
	}
	if fqTTSObj["openAIBaseURL"] != "https://tts.nas.local/v1" || fqTTSObj["openAIModel"] != "tts-1" || fqTTSObj["openAIVoice"] != "nova" {
		t.Fatalf("synced fqTTS = %+v", fqTTSObj)
	}

	// Switch to companion without TTS -> clears companion-managed tts/fqTTS while keeping customLocal.
	codeB, _ := srvNoTTS.NewCode()
	if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srvNoTTS.Port(), "code": codeB}, nil); st != http.StatusOK {
		t.Fatalf("pair B: %d", st)
	}
	_ = readEvent(t, events, EvToast)

	doc = readSettingsDoc()
	if doc["customLocal"] != "keep-me" {
		t.Fatalf("unrelated key lost after switch to B: %+v", doc)
	}
	if _, hasTTS := doc["tts"]; hasTTS {
		t.Fatalf("stale tts remained after switching to no-TTS companion: %+v", doc)
	}
	if _, hasFQTTS := doc["fqTTS"]; hasFQTTS {
		t.Fatalf("stale fqTTS remained after switching to no-TTS companion: %+v", doc)
	}

	// Shut down srvTTS and switch back offline via cached snapshot -> TTS restored!
	srvTTS.Close()
	if st := call(t, c, "POST", "/api/v1/companion/activate", map[string]any{"peerId": pairA.PeerID}, nil); st != http.StatusOK {
		t.Fatalf("offline activate A: %d", st)
	}
	doc = readSettingsDoc()
	ttsObj, _ = doc["tts"].(map[string]any)
	if ttsObj["apiUrl"] != "https://tts.nas.local/v1" || ttsObj["voice"] != "nova" {
		t.Fatalf("tts not restored on offline snapshot switch: %+v", doc)
	}
}

func TestCompanionTwitterSyncAndNonDestructivePluginAuthMerge(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	twSessA := `{"is_authenticated":true,"cookies":[{"name":"auth_token","value":"tw-tok-A","domain":"x.com","path":"/","from_import":true},{"name":"ct0","value":"tw-ct0-A","domain":"x.com","path":"/","from_import":true}]}`
	insSessA := `{"is_authenticated":true,"cookies":[{"name":"sessionid","value":"ig-sess-A","domain":"instagram.com","path":"/","from_import":true}]}`
	embySecA := `{"emby_active_token":"emby-tok-A"}`
	twSessD := `{"is_authenticated":true,"cookies":[{"name":"auth_token","value":"tw-tok-D","domain":"x.com","path":"/","from_import":true},{"name":"ct0","value":"tw-ct0-D","domain":"x.com","path":"/","from_import":true}]}`

	srvA := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "Desktop-A"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/bilibili-session.json", Data: []byte(`{"SESSDATA":"bili-A"}`)},
				{Path: "Douyin/twitter-session.json", Data: []byte(twSessA)},
				{Path: "Douyin/ins-session.json", Data: []byte(insSessA)},
				{Path: "Douyin/emby-secrets.json", Data: []byte(embySecA)},
			}}, nil
		},
	})
	if err := srvA.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvA.Close()

	// Companion B has NO plugin auth files (simulates Docker companion before Twitter is configured).
	srvB := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "Docker-NoTwitter"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/settings.json", Data: []byte(`{"tiktokRegion":"JP"}`)},
			}}, nil
		},
	})
	if err := srvB.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvB.Close()

	// Companion C exports unauthenticated guest-only Twitter cookies and empty Emby secrets.
	srvC := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "Desktop-GuestOnly"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/twitter-session.json", Data: []byte(`{"is_authenticated":false,"cookies":[{"name":"guest_id","value":"guest-123","domain":"x.com"}]}`)},
				{Path: "Douyin/emby-secrets.json", Data: []byte(`{}`)},
			}}, nil
		},
	})
	if err := srvC.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvC.Close()

	// Companion D exports fresh authenticated Twitter cookies.
	srvD := companion.NewServer(companion.ServerConfig{StateDir: t.TempDir(), Name: "Docker-WithTwitter"}, companion.Handlers{
		Export: func(context.Context, []string) (companion.Export, error) {
			return companion.Export{Files: []companion.File{
				{Path: "Douyin/twitter-session.json", Data: []byte(twSessD)},
			}}, nil
		},
	})
	if err := srvD.Start(); err != nil {
		t.Fatal(err)
	}
	defer srvD.Close()

	c := startCore(t, Config{DeviceID: "phone-tw-1323", DeviceName: "Phone"})
	events := dialWS(t, c, "/api/v1/events")

	pairAndWait := func(srv *companion.Server) {
		t.Helper()
		code, _ := srv.NewCode()
		if st := call(t, c, "POST", "/api/v1/companion/pair", map[string]any{"host": "127.0.0.1", "port": srv.Port(), "code": code}, nil); st != http.StatusOK {
			t.Fatalf("pair: %d", st)
		}
		_ = readEvent(t, events, EvToast)
	}

	// 1. Pair with Desktop-A -> Twitter, Ins, and Emby credentials land on phone.
	pairAndWait(srvA)
	for rel, want := range map[string]string{
		"twitter-session.json": "tw-tok-A",
		"ins-session.json":     "ig-sess-A",
		"emby-secrets.json":    "emby-tok-A",
	} {
		got, err := os.ReadFile(filepath.Join(c.env.profileDir, rel))
		if err != nil || !strings.Contains(string(got), want) {
			t.Fatalf("after A: %s = (%q, %v), want %q", rel, got, err, want)
		}
	}

	// Simulate an older client _applied.json manifest that listed plugin sessions in ManagedFiles.
	if err := c.saveAppliedManifest(appliedCompanionManifest{
		PeerID:       "legacy-a",
		ManagedFiles: []string{"Douyin/bilibili-session.json", "Douyin/twitter-session.json", "Douyin/ins-session.json", "Douyin/emby-secrets.json"},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. Pair with Docker-NoTwitter -> existing local plugin auth must NOT be wiped,
	// while non-plugin bilibili-session.json still follows stale cleanup.
	pairAndWait(srvB)
	for rel, want := range map[string]string{
		"twitter-session.json": "tw-tok-A",
		"ins-session.json":     "ig-sess-A",
		"emby-secrets.json":    "emby-tok-A",
	} {
		got, err := os.ReadFile(filepath.Join(c.env.profileDir, rel))
		if err != nil || !strings.Contains(string(got), want) {
			t.Fatalf("after B (no twitter): %s = (%q, %v), want preserved %q", rel, got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(c.env.profileDir, "bilibili-session.json")); !os.IsNotExist(err) {
		t.Fatalf("expected core bilibili-session.json to still be cleaned as stale: %v", err)
	}

	// 3. Pair with Desktop-GuestOnly -> guest-only twitter session and empty emby secrets must NOT clobber local auth.
	pairAndWait(srvC)
	if got, err := os.ReadFile(filepath.Join(c.env.profileDir, "twitter-session.json")); err != nil || !strings.Contains(string(got), "tw-tok-A") {
		t.Fatalf("guest-only companion overwrote local twitter login: %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(c.env.profileDir, "emby-secrets.json")); err != nil || !strings.Contains(string(got), "emby-tok-A") {
		t.Fatalf("empty emby secrets overwrote local emby secrets: %q, %v", got, err)
	}

	// 4. Pair with Docker-WithTwitter -> fresh authenticated Twitter cookies update local session cleanly.
	pairAndWait(srvD)
	if got, err := os.ReadFile(filepath.Join(c.env.profileDir, "twitter-session.json")); err != nil || !strings.Contains(string(got), "tw-tok-D") || !strings.Contains(string(got), "tw-ct0-D") {
		t.Fatalf("authenticated Docker companion did not update twitter session: %q, %v", got, err)
	}
}
