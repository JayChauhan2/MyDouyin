package tvbox

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeCompanion mimics companion-service.jar's HTTP API.
type fakeCompanion struct {
	srv  *httptest.Server
	port int

	mu        sync.Mutex
	calls     []map[string]string
	cancels   []string
	resets    int
	shutdowns int
	cancelled chan string
}

func newFakeCompanion(t *testing.T) *fakeCompanion {
	t.Helper()
	f := &fakeCompanion{cancelled: make(chan string, 4)}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	u, _ := url.Parse(f.srv.URL)
	f.port, _ = strconv.Atoi(u.Port())
	return f
}

func (f *fakeCompanion) serve(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if r.Method == http.MethodPost {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	f.mu.Lock()
	switch r.URL.Path {
	case "/spider/call":
		f.calls = append(f.calls, body)
	case "/spider/cancel":
		f.cancels = append(f.cancels, body["rpcId"])
	case "/spider/reset":
		f.resets++
	case "/shutdown":
		f.shutdowns++
	}
	f.mu.Unlock()

	switch r.URL.Path {
	case "/health":
		fmt.Fprintf(w, `{"status":"ok","version":"1.2.3","javaVersion":"21.0.5","port":%d}`, f.port)
	case "/spider/call":
		if body["siteKey"] == "slow" {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return
		}
		io.WriteString(w, spiderReplyFor(body))
	case "/spider/cancel":
		f.cancelled <- body["rpcId"]
		io.WriteString(w, `{"code":0}`)
	case "/java-proxy":
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	default:
		io.WriteString(w, `{"code":0}`)
	}
}

func (f *fakeCompanion) lastCall(method string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i]["method"] == method {
			return f.calls[i]
		}
	}
	return nil
}

func (f *fakeCompanion) count(get func(*fakeCompanion) int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return get(f)
}

func okData(data string) string { return `{"code":0,"data":` + data + `}` }

func spiderReplyFor(req map[string]string) string {
	switch req["siteKey"] {
	case "broken":
		return `{"code":1,"error":"站点暂不可用","detail":"java.net.ConnectException: refused"}`
	case "shelled":
		return `{"code":-1,"stage":"call","error":"站点暂不可用","detail":"com.github.catvod.spider.Init: java.lang.NoClassDefFoundError: dalvik/system/DexClassLoader"}`
	case "login":
		return `{"code":2,"stage":"interaction","error":"站源需要先在弹出的窗口里完成操作（如扫码登录网盘）后才能继续"}`
	}
	switch req["method"] {
	case "homeContent":
		home := `{"class":[{"type_id":"1","type_name":"电影"},{"type_id":"2","type_name":"剧集"}],` +
			`"filters":{"1":[{"key":"year","name":"年份","value":[{"n":"2024","v":"2024"}]}]},"list":[]}`
		b, _ := json.Marshal(home) // data as a JSON string, as Java spiders return it
		return okData(string(b))
	case "homeVideoContent":
		return okData(`{"list":[{"vod_id":"rec1","vod_name":"推荐片","vod_pic":"http://img.example/r.jpg"}]}`)
	case "categoryContent":
		return okData(`{"page":1,"pagecount":3,"list":[{"vod_id":"c1","vod_name":"分类片"}]}`)
	case "detailContent":
		if req["id"] == "disk" {
			return okData(`{"list":[{"vod_id":"disk","vod_name":"火旺",` +
				`"vod_play_from":"夸克原画#0102$$$夸克原画#0103$$$夸克智#0102$$$夸克智#0103$$$百度原画#0102",` +
				`"vod_play_url":"[1.13GB] E01.iso$q1#[1.71GB] E02.iso$q2#[1.71GB] E03.iso$q3$$$E01.iso$q4$$$E01.iso$t1$$$E01.iso$t4$$$E01.iso$b1"}]}`)
		}
		if req["id"] == "pending" {
			return okData(`{"list":[{"vod_id":"pending","vod_play_from":"夸克原画#0102$$$百度原画#0103","vod_play_url":""}]}`)
		}
		return okData(`{"list":[{"vod_id":"` + req["id"] + `","vod_name":"详情片","vod_play_from":"夸克$$$线路2",` +
			`"vod_play_url":"第1集$ep1#第2集$ep2$$$正片$ep3"}]}`)
	case "searchContent":
		return okData(`{"list":[{"vod_id":"s1","vod_name":"` + req["wd"] + `"}]}`)
	case "playerContent":
		return okData(`{"parse":0,"url":["原画","http://cdn.example/中文 路径/a.m3u8","标清","http://cdn.example/b.m3u8"],` +
			`"header":{"Referer":"http://ref.example/"},"subs":[{"url":"http://cdn.example/a.srt","name":"中字","format":"srt"}]}`)
	}
	return `{"code":1,"error":"unknown method"}`
}

// newCompanionClient isolates detection from the machine: no env engine dir
// and no ProfileDir unless the test sets one.
func newCompanionClient(t *testing.T, cfg Config) *Client {
	t.Helper()
	t.Setenv(companionEnvDir, "")
	c := New(cfg)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

var spiderSite = Site{Key: "wogg", Name: "玩偶", Type: SiteSpider, API: "csp_Wogg", Ext: `{"a":1}`,
	Jar: "http://jar.example/s.jar;md5;abc", Searchable: 1, Headers: map[string]string{"User-Agent": "okhttp"}}

func TestCompanionDetection(t *testing.T) {
	c := newCompanionClient(t, Config{})
	if st := c.CompanionStatus(); st.Installed || st.EngineDir != "" || c.companionReady() {
		t.Fatalf("no engine configured should be isolated: %+v", st)
	}

	profile := t.TempDir()
	c = newCompanionClient(t, Config{ProfileDir: profile})
	engine := filepath.Join(profile, "engine")
	if st := c.CompanionStatus(); st.Installed || st.EngineDir != engine {
		t.Fatalf("empty profile engine: %+v", st)
	}
	java := writeExec(t, filepath.Join(t.TempDir(), "java"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(engine, companionJar), "jar")
	os.MkdirAll(filepath.Join(engine, "lib-unidbg"), 0o755)
	os.MkdirAll(filepath.Join(engine, "pyshell"), 0o755)
	st := c.ConfigureCompanion("", java, "")
	if !st.Installed || st.JarPath != filepath.Join(engine, companionJar) || st.JavaPath != java || !st.HasUnidbg || !st.HasPyShell || !c.companionReady() {
		t.Fatalf("installed engine: %+v", st)
	}

	other := t.TempDir()
	t.Setenv(companionEnvDir, other)
	if st := c.ConfigureCompanion("", java, ""); st.EngineDir != other || st.Installed {
		t.Fatalf("env dir should win over ProfileDir: %+v", st)
	}
	if st := c.ConfigureCompanion(engine, filepath.Join(other, "missing-java"), ""); !st.Installed || st.JavaPath != "" || st.Err == "" || c.companionReady() {
		t.Fatalf("missing java should not be ready: %+v", st)
	}
	if st := c.ConfigureCompanion("", "", "http://127.0.0.1:18080/"); !st.Installed || st.BaseURL != "http://127.0.0.1:18080" || !c.companionReady() {
		t.Fatalf("external url: %+v", st)
	}
}

func TestFindJavaPriority(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses unix executable bits")
	}
	dir := t.TempDir()
	configured := writeExec(t, filepath.Join(dir, "my", "java"), "")
	bundled := writeExec(t, filepath.Join(dir, "engine", "jre", "bin", "java"), "")
	home := writeExec(t, filepath.Join(dir, "home", "bin", "java"), "")
	t.Setenv("JAVA_HOME", filepath.Join(dir, "home"))
	if got := findJava(filepath.Join(dir, "engine"), configured); got != configured {
		t.Fatalf("configured: %q", got)
	}
	if got := findJava(filepath.Join(dir, "engine"), ""); got != bundled {
		t.Fatalf("bundled: %q", got)
	}
	if got := findJava(filepath.Join(dir, "none"), ""); got != home {
		t.Fatalf("JAVA_HOME: %q", got)
	}
	if got := findJava(dir, filepath.Join(dir, "nope")); got != "" {
		t.Fatalf("missing configured java should not fall back: %q", got)
	}
}

func TestCompanionLoadConfigType3(t *testing.T) {
	cfgJSON := `{"spider":"./jar/spider.jar;md5;abc","sites":[
		{"key":"wogg","name":"玩偶","type":3,"api":"csp_Wogg","searchable":1},
		{"key":"js","name":"JS","type":3,"api":"./lib/drpy2.min.js","ext":"./js/site.js","jar":"/own.jar;md5;def"},
		{"key":"py","name":"PY","type":3,"api":"py/x.py"},
		{"key":"hid","name":"隐藏","type":3,"api":"csp_X","hide":1},
		{"key":"cms","name":"CMS","type":1,"api":"https://cms.example/api.php/provide/vod"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, cfgJSON) }))
	defer srv.Close()
	ctx := context.Background()

	off := newCompanionClient(t, Config{})
	cfg, err := off.LoadConfig(ctx, srv.URL+"/cfg/sub.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sites) != 1 || cfg.Diag.SkippedType3 != 4 || cfg.Diag.EnabledType3 != 0 || cfg.Diag.Hint == "" {
		t.Fatalf("not ready: sites %+v diag %+v", cfg.Sites, cfg.Diag)
	}

	on := newCompanionClient(t, Config{})
	on.ConfigureCompanion("", "", newFakeCompanion(t).srv.URL)
	cfg, err = on.LoadConfig(ctx, srv.URL+"/cfg/sub.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Diag.EnabledType3 != 3 || cfg.Diag.SkippedType3 != 0 || len(cfg.Sites) != 4 || cfg.Diag.Hint != "" {
		t.Fatalf("ready: diag %+v sites %d", cfg.Diag, len(cfg.Sites))
	}
	want := map[string][2]string{
		"wogg": {"csp_Wogg", srv.URL + "/cfg/jar/spider.jar;md5;abc"},
		"js":   {srv.URL + "/cfg/lib/drpy2.min.js", srv.URL + "/own.jar;md5;def"},
		"py":   {srv.URL + "/cfg/py/x.py", srv.URL + "/cfg/jar/spider.jar;md5;abc"},
	}
	for _, s := range cfg.Sites[:3] {
		if w := want[s.Key]; s.Type != SiteSpider || s.API != w[0] || s.Jar != w[1] {
			t.Fatalf("%s: api %q jar %q, want %q", s.Key, s.API, s.Jar, w)
		}
	}
	if cfg.Sites[1].Ext != srv.URL+"/cfg/js/site.js" || !cfg.Sites[0].CanSearch() {
		t.Fatalf("js ext %q / wogg searchable %+v", cfg.Sites[1].Ext, cfg.Sites[0])
	}
}

func TestCompanionNetdiskDetail(t *testing.T) {
	fake := newFakeCompanion(t)
	c := newCompanionClient(t, Config{})
	c.ConfigureCompanion("", "", fake.srv.URL)
	ctx := context.Background()
	d, err := c.Detail(ctx, spiderSite, "disk")
	if err != nil || len(d.Routes) != 5 || len(d.Routes[0].Episodes) != 3 || d.Routes[0].Episodes[1].Name != "[1.71GB] E02.iso" {
		t.Fatalf("detail = %+v, %v", d, err)
	}
	if req := fake.lastCall("detailContent"); req["timeoutMs"] != "45000" {
		t.Fatalf("detail timeout too short for QR login: %v", req["timeoutMs"])
	}
	for i, flag := range []string{"夸克原画#0102", "夸克原画#0103", "夸克智#0102", "夸克智#0103", "百度原画#0102"} {
		r := d.Routes[i]
		if r.Flag != flag || len(r.Episodes) == 0 {
			t.Fatalf("route %d = %+v", i, r)
		}
	}
	if _, err := c.Play(ctx, spiderSite, d.Routes[0].Flag, d.Routes[0].Episodes[1].URL); err != nil {
		t.Fatal(err)
	}
	if req := fake.lastCall("playerContent"); req["flag"] != "夸克原画#0102" || req["id"] != "q2" {
		t.Fatalf("wrong player request: %v", req)
	}
	d, err = c.Detail(ctx, spiderSite, "pending")
	if err != nil || len(d.Routes) != 2 || d.Routes[1].Flag != "百度原画#0103" || len(d.Routes[0].Episodes) != 0 {
		t.Fatalf("missing pending routes: %+v, %v", d, err)
	}
}

func TestCompanionSpiderRPC(t *testing.T) {
	fake := newFakeCompanion(t)
	c := newCompanionClient(t, Config{})
	c.ConfigureCompanion("", "", fake.srv.URL)
	ctx := context.Background()

	home, err := c.Home(ctx, spiderSite)
	if err != nil {
		t.Fatal(err)
	}
	if len(home.Categories) != 2 || home.Categories[0].Filters[0].Options[0].Value != "2024" ||
		len(home.Items) != 1 || home.Items[0].Title != "推荐片" || home.Items[0].SiteKey != "wogg" {
		t.Fatalf("home = %+v", home)
	}
	call := fake.lastCall("homeContent")
	if call["siteKey"] != "wogg" || call["api"] != "csp_Wogg" || call["ext"] != `{"a":1}` || call["jar"] != spiderSite.Jar ||
		call["filter"] != "true" || call["rpcId"] == "" || call["timeoutMs"] != "90000" {
		t.Fatalf("homeContent request = %v", call)
	}
	if fake.lastCall("homeVideoContent") == nil {
		t.Fatal("empty homeContent list should fall back to homeVideoContent")
	}

	page, err := c.Category(ctx, spiderSite, "1", 2, map[string]string{"year": "2024"})
	if err != nil || len(page.Items) != 1 || !page.HasMore || page.PageCount != 3 {
		t.Fatalf("category = %+v, %v", page, err)
	}
	if call := fake.lastCall("categoryContent"); call["tid"] != "1" || call["pg"] != "2" || call["filter"] != "true" || call["extend"] != `{"year":"2024"}` || call["timeoutMs"] != "25000" {
		t.Fatalf("categoryContent request = %v", call)
	}

	det, err := c.Detail(ctx, spiderSite, "v/9")
	if err != nil || det.Vod.ID != "v/9" || len(det.Routes) != 2 || det.Routes[0].Flag != "夸克" || len(det.Routes[0].Episodes) != 2 {
		t.Fatalf("detail = %+v, %v", det, err)
	}

	res, err := c.Search(ctx, spiderSite, "繁花", 1)
	if err != nil || len(res.Items) != 1 || res.Items[0].Title != "繁花" {
		t.Fatalf("search = %+v, %v", res, err)
	}
	if call := fake.lastCall("searchContent"); call["wd"] != "繁花" || call["quick"] != "false" || call["pg"] != "1" {
		t.Fatalf("searchContent request = %v", call)
	}

	play, err := c.Play(ctx, spiderSite, "夸克", "ep1")
	if err != nil {
		t.Fatal(err)
	}
	if play.URL != "http://cdn.example/%E4%B8%AD%E6%96%87%20%E8%B7%AF%E5%BE%84/a.m3u8" || len(play.Streams) != 2 ||
		play.Streams[0].URL != play.URL || play.Streams[1].Label != "标清" ||
		play.Headers["Referer"] != "http://ref.example/" || play.Headers["User-Agent"] != "okhttp" ||
		len(play.Subs) != 1 || play.Subs[0].Name != "中字" {
		t.Fatalf("play = %+v", play)
	}
	if call := fake.lastCall("playerContent"); call["flag"] != "夸克" || call["id"] != "ep1" || call["timeoutMs"] != "45000" {
		t.Fatalf("playerContent request = %v", call)
	}

	if err := c.ResetCompanion(ctx); err != nil || fake.count(func(f *fakeCompanion) int { return f.resets }) != 1 {
		t.Fatalf("reset: %v", err)
	}
	st, err := c.StartCompanion(ctx)
	if err != nil || !st.Running || st.Version != "1.2.3" || st.JavaVersion != "21.0.5" || st.Port != fake.port {
		t.Fatalf("external start = %+v, %v", st, err)
	}
	if err := c.StopCompanion(); err != nil || c.CompanionStatus().Running || fake.count(func(f *fakeCompanion) int { return f.shutdowns }) != 0 {
		t.Fatal("stopping an external companion must not shut it down")
	}
}

func TestCompanionSearchAndProbe(t *testing.T) {
	fake := newFakeCompanion(t)
	noSearch := spiderSite
	noSearch.Key, noSearch.Searchable = "nos", 0
	sites := []Site{spiderSite, noSearch}

	off := newCompanionClient(t, Config{})
	if _, err := off.Home(context.Background(), spiderSite); !errors.Is(err, ErrUnsupportedType3) {
		t.Fatalf("not ready Home err = %v", err)
	}
	if hits := off.SearchSites(context.Background(), sites, "x", nil); len(hits) != 0 {
		t.Fatalf("not ready search hits = %+v", hits)
	}
	if probes := off.ProbeSites(context.Background(), sites, nil); len(probes) != 0 {
		t.Fatalf("not ready probes = %+v", probes)
	}

	on := newCompanionClient(t, Config{})
	on.ConfigureCompanion("", "", fake.srv.URL)
	hits := on.SearchSites(context.Background(), sites, "仙逆", nil)
	if len(hits) != 1 || hits[0].SiteKey != "wogg" || hits[0].Err != "" || len(hits[0].Items) != 1 {
		t.Fatalf("search hits = %+v", hits)
	}
	probes := on.ProbeSites(context.Background(), sites, nil)
	if len(probes) != 2 || !probes[0].OK || probes[0].CategoryCount != 2 {
		t.Fatalf("probes = %+v", probes)
	}
}

func TestCompanionErrorsAndCancel(t *testing.T) {
	fake := newFakeCompanion(t)
	c := newCompanionClient(t, Config{})
	c.ConfigureCompanion("", "", fake.srv.URL)
	ctx := context.Background()

	broken := Site{Key: "broken", Name: "坏站", Type: SiteSpider, API: "csp_X"}
	_, err := c.Home(ctx, broken)
	if err == nil || !strings.Contains(err.Error(), "坏站") || !strings.Contains(err.Error(), "站点暂不可用") || !strings.Contains(err.Error(), "ConnectException") {
		t.Fatalf("code!=0 error = %v", err)
	}
	login := Site{Key: "login", Name: "网盘", Type: SiteSpider, API: "csp_Pan"}
	if _, err := c.Detail(ctx, login, "1"); err == nil || !strings.Contains(err.Error(), "交互") || !strings.Contains(err.Error(), "扫码登录") {
		t.Fatalf("interaction error = %v", err)
	}

	slow := Site{Key: "slow", Name: "慢站", Type: SiteSpider, API: "csp_Slow", Searchable: 1}
	sctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	_, err = c.Search(sctx, slow, "x", 1)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled search err = %v", err)
	}
	select {
	case id := <-fake.cancelled:
		if call := fake.lastCall("searchContent"); id == "" || call["rpcId"] != id {
			t.Fatalf("cancel rpcId %q, call %v", id, call)
		}
		if ms, _ := strconv.Atoi(fake.lastCall("searchContent")["timeoutMs"]); ms <= 0 || ms > 1000 {
			t.Fatalf("timeoutMs should follow the caller's deadline: %d", ms)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no /spider/cancel after ctx cancellation")
	}
}

func TestInstallCompanion(t *testing.T) {
	ctx := context.Background()
	profile := t.TempDir()
	c := newCompanionClient(t, Config{ProfileDir: profile})
	engine := filepath.Join(profile, "engine")
	writeFile(t, filepath.Join(engine, "stale.txt"), "old")

	jar1, jar2 := engineTestJar(t, "old class"), engineTestJar(t, "new class")
	src := filepath.Join(t.TempDir(), "本地引擎 安装包.zip")
	if err := os.WriteFile(src, buildZip(t, map[string]string{
		"companion-v1/companion-service.jar":  jar1,
		"companion-v1/lib-unidbg/libx.so":     "so",
		"companion-v1/pyshell/run.py":         "py",
		"companion-v1/bcprov-jdk18on-1.0.jar": "bc",
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := c.InstallCompanion(ctx, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Installed || st.EngineDir != engine || !st.HasUnidbg || !st.HasPyShell {
		t.Fatalf("local install = %+v", st)
	}
	if b, _ := os.ReadFile(filepath.Join(engine, companionJar)); string(b) != jar1 {
		t.Fatal("the imported JAR did not land at the engine root")
	}
	if _, err := os.Stat(filepath.Join(engine, "stale.txt")); !os.IsNotExist(err) {
		t.Fatal("install should replace the old engine dir")
	}

	flat := buildZip(t, map[string]string{companionJar: jar2, "README": "r"})
	dl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(flat)))
		w.Write(flat)
	}))
	defer dl.Close()
	var lastDone, lastTotal int64
	if _, err := c.InstallCompanion(ctx, dl.URL+"/engine.zip", func(done, total int64) { lastDone, lastTotal = done, total }); err != nil {
		t.Fatal(err)
	}
	if lastDone != int64(len(flat)) || lastTotal != int64(len(flat)) {
		t.Fatalf("progress %d/%d, want %d", lastDone, lastTotal, len(flat))
	}
	if b, _ := os.ReadFile(filepath.Join(engine, companionJar)); string(b) != jar2 {
		t.Fatal("the downloaded JAR did not replace the old JAR")
	}

	for _, tc := range []struct {
		name, message string
		files         map[string]string
	}{
		{"traversal", "非法路径", map[string]string{companionJar: jar2, "../outside.txt": "data"}},
		{"absolute", "非法路径", map[string]string{companionJar: jar2, "/abs.txt": "data"}},
		{"no jar", "安装包里没有", map[string]string{"README": "data"}},
		{"invalid jar", "不是有效的 JAR", map[string]string{companionJar: "bad jar"}},
		{"no main class", "缺少启动类", map[string]string{companionJar: string(buildZip(t, map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nMain-Class: Missing\n\n"}))}},
		{"invalid java", "无法在", map[string]string{companionJar: jar2, "jre/bin/java.exe": "bad runtime"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := writeFile(t, filepath.Join(t.TempDir(), "bad.zip"), string(buildZip(t, tc.files)))
			if _, err := c.InstallCompanion(ctx, bad, nil); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("import error = %v, want %q", err, tc.message)
			}
			if _, err := os.Stat(filepath.Join(profile, "outside.txt")); !os.IsNotExist(err) {
				t.Fatal("import wrote outside the engine dir")
			}
			if b, _ := os.ReadFile(filepath.Join(engine, companionJar)); string(b) != jar2 {
				t.Fatal("a rejected import changed the installed engine")
			}
		})
	}
	if _, err := newCompanionClient(t, Config{}).InstallCompanion(ctx, src, nil); err == nil {
		t.Fatal("install without a target dir should fail")
	}
}

func TestImportCompanionUsesDetectedDirectory(t *testing.T) {
	c := newCompanionClient(t, Config{ProfileDir: t.TempDir()})
	root := t.TempDir()
	envDir, customDir := filepath.Join(root, "env-engine"), filepath.Join(root, "custom-engine")
	t.Setenv(companionEnvDir, envDir)
	jar := engineTestJar(t, "local class")
	src := writeFile(t, filepath.Join(t.TempDir(), "local.zip"), string(buildZip(t, map[string]string{companionJar: jar})))
	for _, dir := range []string{envDir, customDir} {
		st := c.CompanionStatus()
		if dir == customDir {
			st = c.ConfigureCompanion(dir, "", "")
		}
		if st.EngineDir != dir {
			t.Fatalf("detected engine dir = %q, want %q", st.EngineDir, dir)
		}
		installed, err := c.InstallCompanion(context.Background(), src, nil)
		if err != nil || !installed.Installed || installed.EngineDir != dir {
			t.Fatalf("import at %q = %+v, %v", dir, installed, err)
		}
		if b, err := os.ReadFile(filepath.Join(dir, companionJar)); err != nil || string(b) != jar {
			t.Fatalf("JAR was not installed at %q: %v", dir, err)
		}
	}
}

func TestParseEnginePackage(t *testing.T) {
	t.Parallel()
	const goodURL = "https://engine.example/客户端下载.zip?mirror=1"
	const winAMD64URL = "https://engine.example/windows.zip"
	const winARM64URL = "https://engine.example/windows-arm64.zip"
	goodSum := strings.Repeat("ab", sha256.Size)
	for _, tc := range []struct {
		name, platform, address, hash, wantURL, message string
	}{
		{"match", "darwin-arm64", goodURL, goodSum, goodURL, ""},
		{"windows arm64 fallback to amd64", "windows-arm64", goodURL, goodSum, winAMD64URL, ""},
		{"other platform", "darwin-amd64", goodURL, goodSum, "", "暂时没有"},
		{"no host", "darwin-arm64", "https:///engine.zip", goodSum, "", "下载地址无效"},
		{"credentials", "darwin-arm64", "https://user@engine.example/file.zip", goodSum, "", "下载地址无效"},
		{"local scheme", "darwin-arm64", "file:///engine.zip", goodSum, "", "下载地址无效"},
		{"non-hex checksum", "darwin-arm64", goodURL, strings.Repeat("zz", sha256.Size), "", "校验值无效"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := fmt.Sprintf(`{"packages":{"darwin-arm64":{"url":%q,"sha256":%q},"windows-amd64":{"url":%q,"sha256":%q}}}`, tc.address, tc.hash, winAMD64URL, goodSum)
			p, err := parseEnginePackage([]byte(manifest), tc.platform)
			if tc.message == "" {
				if err != nil || p.URL != tc.wantURL || p.SHA256 != goodSum {
					t.Fatalf("package = %+v, %v", p, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("error = %v, want %q", err, tc.message)
			}
		})
	}

	t.Run("windows arm64 prefers native package", func(t *testing.T) {
		manifest := fmt.Sprintf(`{"packages":{"windows-amd64":{"url":%q,"sha256":%q},"windows-arm64":{"url":%q,"sha256":%q}}}`, winAMD64URL, goodSum, winARM64URL, goodSum)
		p, err := parseEnginePackage([]byte(manifest), "windows-arm64")
		if err != nil || p.URL != winARM64URL || p.SHA256 != goodSum {
			t.Fatalf("native windows-arm64 package = %+v, %v", p, err)
		}
	})

	t.Run("windows arm64 missing both", func(t *testing.T) {
		manifest := fmt.Sprintf(`{"packages":{"darwin-arm64":{"url":%q,"sha256":%q}}}`, goodURL, goodSum)
		if _, err := parseEnginePackage([]byte(manifest), "windows-arm64"); err == nil || !strings.Contains(err.Error(), "暂时没有") {
			t.Fatalf("missing both err = %v", err)
		}
	})

	const jvmURL = "https://engine.example/tvbox-engine-1.3.3-jvm.zip"
	const linuxAMD64URL = "https://engine.example/tvbox-engine-1.3.3-linux-amd64.zip"
	for _, plat := range []string{"linux-amd64", "linux-arm64"} {
		t.Run(plat+" falls back to jvm", func(t *testing.T) {
			manifest := fmt.Sprintf(`{"packages":{"darwin-arm64":{"url":%q,"sha256":%q},"jvm":{"url":%q,"sha256":%q}}}`, goodURL, goodSum, jvmURL, goodSum)
			p, err := parseEnginePackage([]byte(manifest), plat)
			if err != nil || p.URL != jvmURL || p.SHA256 != goodSum {
				t.Fatalf("%s jvm fallback = %+v, %v", plat, p, err)
			}
		})
	}

	t.Run("linux prefers native package over jvm", func(t *testing.T) {
		manifest := fmt.Sprintf(`{"packages":{"linux-amd64":{"url":%q,"sha256":%q},"jvm":{"url":%q,"sha256":%q}}}`, linuxAMD64URL, goodSum, jvmURL, goodSum)
		p, err := parseEnginePackage([]byte(manifest), "linux-amd64")
		if err != nil || p.URL != linuxAMD64URL || p.SHA256 != goodSum {
			t.Fatalf("native linux-amd64 package = %+v, %v", p, err)
		}
	})

	t.Run("linux missing native and jvm", func(t *testing.T) {
		manifest := fmt.Sprintf(`{"packages":{"darwin-arm64":{"url":%q,"sha256":%q}}}`, goodURL, goodSum)
		if _, err := parseEnginePackage([]byte(manifest), "linux-amd64"); err == nil || !strings.Contains(err.Error(), "暂时没有") {
			t.Fatalf("linux missing both err = %v", err)
		}
	})
}

func TestEngineJavaMatchesLinuxELF(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	amd64ELF := writeMinimalELF(t, filepath.Join(dir, "amd64", "java"), elf.EM_X86_64)
	arm64ELF := writeMinimalELF(t, filepath.Join(dir, "arm64", "java"), elf.EM_AARCH64)
	riscvELF := writeMinimalELF(t, filepath.Join(dir, "riscv", "java"), elf.EM_RISCV)
	badELF := writeExec(t, filepath.Join(dir, "bad", "java"), "not-an-elf")

	for _, tc := range []struct {
		name, bin, exe, goarch string
		want                   bool
	}{
		{"amd64 accepts x86_64 ELF", amd64ELF, "java", "amd64", true},
		{"amd64 rejects aarch64 ELF", arm64ELF, "java", "amd64", false},
		{"amd64 rejects riscv ELF", riscvELF, "java", "amd64", false},
		{"amd64 rejects non-ELF", badELF, "java", "amd64", false},
		{"amd64 rejects windows java.exe", amd64ELF, "java.exe", "amd64", false},
		{"arm64 accepts aarch64 ELF", arm64ELF, "java", "arm64", true},
		{"arm64 rejects x86_64 ELF", amd64ELF, "java", "arm64", false},
		{"arm64 rejects riscv ELF", riscvELF, "java", "arm64", false},
		{"arm64 rejects non-ELF", badELF, "java", "arm64", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := engineJavaMatches(tc.bin, tc.exe, "linux", tc.goarch); got != tc.want {
				t.Fatalf("engineJavaMatches(%s, %s, linux, %s) = %v, want %v", tc.bin, tc.exe, tc.goarch, got, tc.want)
			}
		})
	}
}

func writeMinimalELF(t *testing.T, path string, machine elf.Machine) string {
	t.Helper()
	// Minimal 64-byte ELF64 little-endian header accepted by debug/elf.Open.
	buf := make([]byte, 64)
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[elf.EI_CLASS] = byte(elf.ELFCLASS64)
	buf[elf.EI_DATA] = byte(elf.ELFDATA2LSB)
	buf[elf.EI_VERSION] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(buf[16:18], uint16(elf.ET_EXEC))
	binary.LittleEndian.PutUint16(buf[18:20], uint16(machine))
	binary.LittleEndian.PutUint32(buf[20:24], uint32(elf.EV_CURRENT))
	return writeExec(t, path, string(buf))
}

type mirrorRewriteRT struct {
	rewriteHost string
	status      int
}

func (m mirrorRewriteRT) RoundTrip(req *http.Request) (*http.Response, error) {
	mirrored := req.Clone(req.Context())
	u := *req.URL
	u.Host = m.rewriteHost
	mirrored.URL = &u
	return &http.Response{
		StatusCode: m.status,
		Body:       io.NopCloser(strings.NewReader("not found")),
		Request:    mirrored,
	}, nil
}

func TestStatusErrorReportsMirroredHost(t *testing.T) {
	t.Parallel()
	api := &http.Client{Transport: mirrorRewriteRT{rewriteHost: "github.com", status: http.StatusNotFound}}
	_, _, err := roundTrip(context.Background(), api, http.MethodGet, "https://mydouyin.pages.dev/mydouyin/tvbox-engine.json", nil, "", nil, DefaultUserAgent, 1<<20)
	var se *statusError
	if !errors.As(err, &se) {
		t.Fatalf("expected *statusError, got %v", err)
	}
	if se.Code != http.StatusNotFound || se.Host != "github.com" {
		t.Fatalf("statusError = %+v, want Code=404 Host=github.com", se)
	}
}

func TestEngineJavaMatchesWindowsPE(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	arm64PE := writeMinimalPE(t, filepath.Join(dir, "arm64", "java.exe"), pe.IMAGE_FILE_MACHINE_ARM64)
	amd64PE := writeMinimalPE(t, filepath.Join(dir, "amd64", "java.exe"), pe.IMAGE_FILE_MACHINE_AMD64)
	i386PE := writeMinimalPE(t, filepath.Join(dir, "i386", "java.exe"), pe.IMAGE_FILE_MACHINE_I386)
	badPE := writeFile(t, filepath.Join(dir, "bad", "java.exe"), "not-a-pe")

	for _, tc := range []struct {
		name, bin, exe, goarch string
		want                   bool
	}{
		{"arm64 accepts arm64 PE", arm64PE, "java.exe", "arm64", true},
		{"arm64 accepts amd64 PE via Prism", amd64PE, "java.exe", "arm64", true},
		{"arm64 rejects i386 PE", i386PE, "java.exe", "arm64", false},
		{"arm64 rejects non-PE", badPE, "java.exe", "arm64", false},
		{"arm64 rejects unix java name", arm64PE, "java", "arm64", false},
		{"amd64 accepts amd64 PE", amd64PE, "java.exe", "amd64", true},
		{"amd64 rejects arm64 PE", arm64PE, "java.exe", "amd64", false},
		{"amd64 rejects i386 PE", i386PE, "java.exe", "amd64", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := engineJavaMatches(tc.bin, tc.exe, "windows", tc.goarch); got != tc.want {
				t.Fatalf("engineJavaMatches(%s, %s, windows, %s) = %v, want %v", tc.bin, tc.exe, tc.goarch, got, tc.want)
			}
		})
	}
}

func writeMinimalPE(t *testing.T, path string, machine uint16) string {
	t.Helper()
	// Minimal DOS header (>= 96 bytes for debug/pe.NewFile, e_lfanew=0x80) + PE signature + 20-byte COFF header.
	buf := make([]byte, 0x80+4+20)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[0x3c:0x40], 0x80)
	copy(buf[0x80:0x84], []byte{'P', 'E', 0, 0})
	binary.LittleEndian.PutUint16(buf[0x84:0x86], machine)
	return writeFile(t, path, string(buf))
}

func TestInstallOfficialEngine(t *testing.T) {
	ctx := context.Background()
	profile := t.TempDir()
	c := newCompanionClient(t, Config{ProfileDir: profile})
	engine := filepath.Join(profile, "engine")

	jar := engineTestJar(t, "official class")
	pkg := buildZip(t, map[string]string{companionJar: jar})
	good := sha256.Sum256(pkg)
	sum := hex.EncodeToString(good[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tvbox-engine.json":
			fmt.Fprintf(w, `{"packages":{%q:{"url":"http://%s/engine.zip","sha256":%q}}}`, runtime.GOOS+"-"+runtime.GOARCH, r.Host, sum)
		case "/engine.zip":
			w.Write(pkg)
		}
	}))
	defer srv.Close()
	old := engineManifestURL
	engineManifestURL = srv.URL + "/tvbox-engine.json"
	defer func() { engineManifestURL = old }()

	if u, err := c.CompanionDownloadURL(ctx); err != nil || u != srv.URL+"/engine.zip" {
		t.Fatalf("independent download = %q, %v", u, err)
	}
	if _, err := c.InstallCompanion(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(engine, companionJar)); string(b) != jar {
		t.Fatal("official package JAR was not installed")
	}

	sum = strings.Repeat("0", 64)
	if _, err := c.InstallCompanion(ctx, "", nil); err == nil || !strings.Contains(err.Error(), "不完整") {
		t.Fatalf("checksum mismatch err = %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(engine, companionJar)); string(b) != jar {
		t.Fatal("a bad download changed the installed engine")
	}
}

// fakeJava writes a shell script standing in for java: it logs its args,
// prints the ready line with port, and exits when stdin closes.
func fakeJava(t *testing.T, port int, body string) (javaPath, logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "launches.log")
	if body == "" {
		body = fmt.Sprintf("echo booting\necho '[COMPANION_READY] PORT=%d'\ncat >/dev/null\n", port)
	}
	javaPath = writeExec(t, filepath.Join(dir, "java"), fmt.Sprintf("#!/bin/sh\necho \"$*\" >> '%s'\n%s", logPath, body))
	return javaPath, logPath
}

func launches(t *testing.T, logPath string) []string {
	t.Helper()
	b, _ := os.ReadFile(logPath)
	if s := strings.TrimSpace(string(b)); s != "" {
		return strings.Split(s, "\n")
	}
	return nil
}

func setIdle(c *Client, d time.Duration) {
	m := c.companion()
	m.mu.Lock()
	m.idleTimeout = d
	m.mu.Unlock()
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// #938: a slow NAS gets a minute to start the engine, or what
// MYDOUYIN_TVBOX_READY_TIMEOUT says.
func TestCompanionReadyWait(t *testing.T) {
	for _, tc := range []struct {
		env  string
		want time.Duration
	}{
		{"", 60 * time.Second},
		{"90", 90 * time.Second},
		{" 2m ", 2 * time.Minute},
		{"0", 60 * time.Second},
		{"-5s", 60 * time.Second},
		{"soon", 60 * time.Second},
	} {
		t.Setenv(companionEnvReady, tc.env)
		if got := companionReadyWait(); got != tc.want {
			t.Errorf("%s=%q: %v, want %v", companionEnvReady, tc.env, got, tc.want)
		}
	}
}

// #938: the engine's SecureRandom reads /dev/urandom, never the /dev/random
// that blocks on an idle NAS's 4.4 kernel; the file is written whole.
func TestJavaSecurityOverrides(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path, err := writeJavaSecurity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeJavaSecurity(dir); err != nil { // another launch rewrites it
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != javaSecuritySources {
		t.Fatalf("%s: %q, %v", path, b, err)
	}
	if strings.Contains(string(b), "/dev/random") || strings.Contains(string(b), "NativePRNGBlocking") {
		t.Fatalf("still names a blocking source: %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("left %d files", len(entries))
	}
	if got := javaSecurityOverrides(); (got != "") != (runtime.GOOS == "linux") {
		t.Fatalf("on %s: %q", runtime.GOOS, got)
	}
}

func TestCompanionLocalProcessLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake java is a shell script")
	}
	fake := newFakeCompanion(t)
	engine := t.TempDir()
	writeFile(t, filepath.Join(engine, companionJar), "jar")
	java, logPath := fakeJava(t, fake.port, "")
	t.Setenv("HOME", t.TempDir()) // a usable HOME adds no -Duser.home
	c := newCompanionClient(t, Config{ProxyURL: "http://127.0.0.1:1"})
	c.ConfigureCompanion(engine, java, "")
	ctx := context.Background()

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.StartCompanion(ctx); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	got := launches(t, logPath)
	if len(got) != 1 {
		t.Fatalf("concurrent starts launched %d processes", len(got))
	}
	args := got[0]
	security := ""
	if runtime.GOOS == "linux" {
		security = " -Djava.security.properties=" + javaSecurityOverrides()
	}
	wantArgs := fmt.Sprintf("-Djava.awt.headless=true -Djava.net.useSystemProxies=false -Xverify:all -Xms24m -Xmx768m -XX:MaxMetaspaceSize=128m -XX:+UseSerialGC -XX:MaxHeapFreeRatio=30 -XX:MinHeapFreeRatio=10 -Djava.security.manager=allow%s -jar %s --port=0 --stdin-watch=on --parent-pid=%d --fallback-proxy=http://127.0.0.1:1",
		security, filepath.Join(engine, companionJar), os.Getpid())
	if args != wantArgs {
		t.Fatalf("args = %q\nwant %q", args, wantArgs)
	}
	st := c.CompanionStatus()
	if !st.Running || st.Port != fake.port || st.Version != "1.2.3" || st.BaseURL != fake.srv.URL {
		t.Fatalf("status = %+v", st)
	}

	// A crashed engine is relaunched on the next call.
	c.companion().mu.Lock()
	proc := c.companion().proc
	c.companion().mu.Unlock()
	proc.cmd.Process.Kill()
	waitFor(t, "crash to clear running state", func() bool { return !c.CompanionStatus().Running })
	if st := c.CompanionStatus(); !strings.Contains(st.Err, "意外退出") {
		t.Fatalf("crash err = %q", st.Err)
	}
	if _, err := c.Home(ctx, spiderSite); err != nil {
		t.Fatal(err)
	}
	if n := len(launches(t, logPath)); n != 2 {
		t.Fatalf("after crash launches = %d", n)
	}

	c.companion().mu.Lock()
	proc = c.companion().proc
	c.companion().mu.Unlock()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-proc.done:
	default:
		t.Fatal("Close returned before the process exited")
	}
	if c.CompanionStatus().Running || fake.count(func(f *fakeCompanion) int { return f.shutdowns }) != 1 {
		t.Fatal("Close should POST /shutdown and clear running state")
	}
}

// #954: the Docker image run as a UID without a passwd entry inherits HOME=/,
// and the engine then fails writing /.xiugou_tv_companion/jars. A launch with
// an unusable HOME points the JVM's HOME and user.home at the engine dir.
func TestCompanionEngineHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake java is a shell script")
	}
	readOnly := t.TempDir()
	if err := os.Chmod(readOnly, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(readOnly, 0o755) })
	writable := t.TempDir()
	for _, tc := range []struct {
		name, home string
		keep       bool
	}{
		{"root", "/", false},
		{"empty", "", false},
		{"read-only", readOnly, dirWritable(readOnly)}, // root can write anywhere
		{"writable", writable, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeCompanion(t)
			engine := t.TempDir()
			writeFile(t, filepath.Join(engine, companionJar), "jar")
			homeLog := filepath.Join(t.TempDir(), "home")
			java, logPath := fakeJava(t, fake.port, fmt.Sprintf("echo \"$HOME\" > '%s'\necho '[COMPANION_READY] PORT=%d'\ncat >/dev/null\n", homeLog, fake.port))
			t.Setenv("HOME", tc.home)
			c := newCompanionClient(t, Config{})
			c.ConfigureCompanion(engine, java, "")
			if _, err := c.StartCompanion(context.Background()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Close() })

			wantHome, wantFlag := engine, " -Duser.home="+engine+" -jar "
			if tc.keep {
				wantHome, wantFlag = tc.home, ""
			}
			if b, _ := os.ReadFile(homeLog); strings.TrimSpace(string(b)) != wantHome {
				t.Errorf("engine HOME = %q, want %q", strings.TrimSpace(string(b)), wantHome)
			}
			args := launches(t, logPath)
			if len(args) != 1 {
				t.Fatalf("launches = %q", args)
			}
			if wantFlag == "" && strings.Contains(args[0], "-Duser.home=") || wantFlag != "" && !strings.Contains(args[0], wantFlag) {
				t.Errorf("args = %q, want user.home flag %q", args[0], wantFlag)
			}
			if entries, _ := os.ReadDir(tc.home); tc.keep && len(entries) != 0 {
				t.Errorf("writability probe left %d files in HOME", len(entries))
			}
		})
	}
}

func TestCompanionIdleReclaim(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping slow timeout test in short mode")
	}
	if runtime.GOOS == "windows" {
		t.Skip("fake java is a shell script")
	}
	fake := newFakeCompanion(t)
	engine := t.TempDir()
	writeFile(t, filepath.Join(engine, companionJar), "jar")
	java, _ := fakeJava(t, fake.port, "")
	c := newCompanionClient(t, Config{})
	c.ConfigureCompanion(engine, java, "")
	setIdle(c, 150*time.Millisecond)

	if _, err := c.StartCompanion(context.Background()); err != nil {
		t.Fatal(err)
	}
	// A stream served by the engine's own proxy keeps it alive.
	resp, err := c.MediaClient().Get(fake.srv.URL + "/java-proxy")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	time.Sleep(500 * time.Millisecond)
	if !c.CompanionStatus().Running {
		t.Fatal("engine reclaimed while a proxied stream was open")
	}
	resp.Body.Close()
	waitFor(t, "idle reclaim to POST /shutdown", func() bool {
		return fake.count(func(f *fakeCompanion) int { return f.shutdowns }) == 1
	})
	if c.CompanionStatus().Running {
		t.Fatal("reclaimed engine still reported running")
	}
}

func TestCompanionHoldForEmbeddedProxyPorts(t *testing.T) {
	c := newCompanionClient(t, Config{})
	p := &companionProc{
		baseURL: "http://127.0.0.1:49510",
		port:    49510,
		idle:    time.NewTimer(time.Hour),
	}
	defer p.idle.Stop()
	c.companion().mu.Lock()
	c.companion().proc = p
	c.companion().mu.Unlock()
	defer func() {
		c.companion().mu.Lock()
		c.companion().proc = nil
		c.companion().mu.Unlock()
	}()

	for _, host := range []string{"127.0.0.1:49510", "127.0.0.1:5001", "127.0.0.1:9979", "127.0.0.1:9978", "localhost:6677"} {
		rel := c.companion().holdForMedia(host)
		if rel == nil {
			t.Fatalf("holdForMedia(%q) = nil, want non-nil release", host)
		}
		if p.inflight != 1 {
			t.Fatalf("holdForMedia(%q) inflight = %d, want 1", host, p.inflight)
		}
		rel()
		if p.inflight != 0 {
			t.Fatalf("after release(%q) inflight = %d, want 0", host, p.inflight)
		}
	}
	if rel := c.companion().holdForMedia("127.0.0.1:5244"); rel != nil {
		rel()
		t.Fatal("unrelated local port 5244 should not hold companion")
	}
}

func TestCompanionLaunchFailures(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping slow timeout test in short mode")
	}
	if runtime.GOOS == "windows" {
		t.Skip("fake java is a shell script")
	}
	engine := t.TempDir()
	writeFile(t, filepath.Join(engine, companionJar), "jar")

	crash, _ := fakeJava(t, 0, "echo 'Error: Unable to access jarfile boom'\nexit 1\n")
	c := newCompanionClient(t, Config{})
	c.ConfigureCompanion(engine, crash, "")
	if _, err := c.StartCompanion(context.Background()); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("early exit err = %v", err)
	}

	hang, _ := fakeJava(t, 0, "echo still-loading\ncat >/dev/null\n")
	c.ConfigureCompanion(engine, hang, "")
	c.companion().mu.Lock()
	c.companion().readyTimeout = 2 * time.Second // macOS vets a new script's first exec for up to ~0.7s
	c.companion().mu.Unlock()
	start := time.Now()
	st, err := c.StartCompanion(context.Background())
	if err == nil || !strings.Contains(err.Error(), "未就绪") || !strings.Contains(err.Error(), "still-loading") || st.Running {
		t.Fatalf("ready timeout err = %v status %+v", err, st)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("hung process was not stopped promptly: %v", time.Since(start))
	}
}

func TestCompanionPendingInitRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCompanionClient(t, Config{})
		c.ConfigureCompanion("", "", "http://companion.test")
		site := Site{Key: "Douban", Name: "🍪┃片单┃精选", Type: SiteSpider, API: "csp_PianDan"}
		var calls []map[string]string
		ready := time.Now().Add(9 * time.Second)
		failure := `{"code":-1,"stage":"init","error":"站点暂不可用","detail":"站点组件尚未就绪，请稍后重试"}`
		c.companionHTTP().Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			status, data := http.StatusOK, `{"status":"ok"}`
			if r.URL.Path == "/spider/call" {
				var body map[string]string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					return nil, err
				}
				calls = append(calls, body)
				if time.Now().Before(ready) {
					status, data = http.StatusInternalServerError, failure
				} else {
					data = okData(`{"class":[{"type_id":"db_trend","type_name":"综合热榜"}],"list":[{"vod_id":"1","vod_name":"测试片"}]}`)
				}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(data))}, nil
		})

		// The JVM is healthy but the catalog still returns __host_pending__ after 4s.
		ctx := context.Background()
		home, err := c.Home(ctx, site)
		if err != nil || len(home.Categories) != 1 || home.Categories[0].ID != "db_trend" {
			t.Fatalf("cold catalog: %+v, %v", home, err)
		}
		if len(calls) < 2 || calls[0]["rpcId"] == calls[1]["rpcId"] || calls[0]["timeoutMs"] == calls[1]["timeoutMs"] {
			t.Fatalf("expected fresh RPCs sharing one timeout: %v", calls)
		}

		// Even without a caller deadline, a permanently unavailable catalog is bounded.
		ready = time.Now().Add(time.Hour)
		for _, limit := range []time.Duration{companionCallTimeout, 500 * time.Millisecond} {
			calls = nil
			start := time.Now()
			callCtx := ctx
			if limit < companionCallTimeout {
				var cancel context.CancelFunc
				callCtx, cancel = context.WithTimeout(ctx, limit)
				defer cancel()
			}
			_, err := c.Home(callCtx, site)
			if err == nil || !strings.Contains(err.Error(), "尚未就绪") || time.Since(start) >= limit {
				t.Fatalf("pending after %s (limit %s): %v", time.Since(start), limit, err)
			}
		}

		calls = nil
		cancelCtx, cancel := context.WithCancel(ctx)
		time.AfterFunc(time.Second, cancel)
		if _, err := c.Home(cancelCtx, site); !errors.Is(err, context.Canceled) || len(calls) != 1 {
			t.Fatalf("cancelled pending: %v (%d calls)", err, len(calls))
		}

		// Don't repeat playback or permanent spider errors.
		calls = nil
		if _, err := c.Play(ctx, site, "f", "1"); err == nil || !strings.Contains(err.Error(), "尚未就绪") {
			t.Fatalf("play pending: %v", err)
		}
		failure = `{"code":-1,"stage":"call","error":"站点暂不可用","detail":"V2 error 4612"}`
		if _, err := c.Home(ctx, site); err == nil || !strings.Contains(err.Error(), "V2 error 4612") || len(calls) != 2 {
			t.Fatalf("permanent error: %v (%d calls)", err, len(calls))
		}
		calls = nil
		failure = `{"code":-1,"stage":"runtime_unsupported","error":"站点暂不可用","detail":"Fish 原生库版本尚未验证，无法解密配置"}`
		if _, err := c.Home(ctx, site); err == nil || !strings.Contains(err.Error(), "原生库版本尚未验证") || len(calls) != 1 {
			t.Fatalf("unsupported engine: %v (%d calls)", err, len(calls))
		}
	})
}

func TestCompanionPackageVersionAndOutdatedHint(t *testing.T) {
	profile := t.TempDir()
	engine := filepath.Join(profile, "engine")
	writeFile(t, filepath.Join(engine, companionJar), "jar")
	writeFile(t, filepath.Join(engine, "SOURCE.txt"),
		"MyTV Android source engine, built from margbug01/xiugou-tv v1.3.1 (GPL-3.0).\n")
	java := writeExec(t, filepath.Join(t.TempDir(), "java"), "#!/bin/sh\n")

	c := newCompanionClient(t, Config{ProfileDir: profile})
	st := c.ConfigureCompanion("", java, "")
	if st.PackageVersion != "1.3.1" {
		t.Fatalf("PackageVersion = %q, want 1.3.1", st.PackageVersion)
	}

	if CompareEngineVersion("1.3.3", "1.3.1") <= 0 ||
		CompareEngineVersion("v1.3.3", "1.3.3") != 0 ||
		CompareEngineVersion("1.3.1", "1.3.10") >= 0 {
		t.Fatal("CompareEngineVersion ordering failed")
	}

	// Manifest version is exposed via CompanionLatestVersion.
	pkg := buildZip(t, map[string]string{companionJar: engineTestJar(t, "v133")})
	sum := sha256.Sum256(pkg)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"version":"1.3.3","packages":{%q:{"url":"http://%s/engine.zip","sha256":%q}}}`,
			runtime.GOOS+"-"+runtime.GOARCH, r.Host, hex.EncodeToString(sum[:]))
	}))
	defer srv.Close()
	oldManifest := engineManifestURL
	engineManifestURL = srv.URL
	defer func() { engineManifestURL = oldManifest }()

	latest, err := c.CompanionLatestVersion(context.Background())
	if err != nil || latest != "1.3.3" {
		t.Fatalf("CompanionLatestVersion = %q, %v", latest, err)
	}

	// Stale-engine bytecode/bridge errors guide local-engine users to 更新引擎.
	site := Site{Key: "天堂", Name: "天堂 • APP", Type: SiteSpider, API: "csp_AppDrama"}
	cfe := spiderReply{
		Code:   flexInt{v: -1, set: true},
		Stage:  "instantiate",
		Error:  "站点暂不可用",
		Detail: "com.github.catvod.spider.AppDrama: java.lang.ClassFormatError: Method getDefaultInstanceForType in class com/google/protobuf/MessageOrBuilder has illegal modifiers: 0x1041",
	}
	err = spiderError(site, "homeContent", cfe, t3Desktop, "1.3.1")
	if !strings.Contains(err.Error(), "v1.3.1") || !strings.Contains(err.Error(), "更新引擎") {
		t.Fatalf("ClassFormatError local hint = %v", err)
	}
	if extErr := spiderError(site, "homeContent", cfe, t3Paired, ""); strings.Contains(extErr.Error(), "更新引擎") {
		t.Fatalf("external engine should not suggest local 更新引擎: %v", extErr)
	}
	missingAndroid := spiderReply{
		Code:   flexInt{v: -1, set: true},
		Stage:  "call",
		Error:  "站点暂不可用",
		Detail: "java.lang.NoClassDefFoundError: android/view/ViewTreeObserver$OnDrawListener",
	}
	if err := spiderError(site, "playerContent", missingAndroid, t3Desktop, ""); !strings.Contains(err.Error(), "更新引擎") {
		t.Fatalf("missing android class hint = %v", err)
	}
	netErr := spiderReply{
		Code:   flexInt{v: -1, set: true},
		Stage:  "call",
		Error:  "站点暂不可用",
		Detail: "java.net.ConnectException: Connection refused",
	}
	if err := spiderError(site, "homeContent", netErr, t3Desktop, "1.3.1"); strings.Contains(err.Error(), "更新引擎") {
		t.Fatalf("network error should not suggest 更新引擎: %v", err)
	}
}

// A shelled spider whose Init loads a second dex through Android's class
// loaders says so, keeps the original exception, and points to what can run
// it, instead of a bare 站点暂不可用 (#1058).
func TestSpiderErrorExplainsAndroidDexLoaders(t *testing.T) {
	site := Site{Key: "db", Name: "🔥|豆瓣|推荐", Type: SiteSpider, API: "csp_Douban"}
	for _, detail := range []string{
		"com.github.catvod.spider.Init: java.lang.NoClassDefFoundError: dalvik/system/DexClassLoader",
		"java.lang.NoClassDefFoundError: dalvik/system/PathClassLoader",
		"java.lang.NoClassDefFoundError: dalvik/system/BaseDexClassLoader",
		"java.lang.ClassNotFoundException: dalvik.system.InMemoryDexClassLoader",
	} {
		rep := spiderReply{Code: flexInt{v: -1, set: true}, Stage: "call", Error: "站点暂不可用", Detail: flexString(detail)}
		paired := spiderError(site, "homeContent", rep, t3Paired, "")
		if !errors.Is(paired, ErrNeedsAndroidDexLoader) {
			t.Fatalf("%s: not ErrNeedsAndroidDexLoader: %v", detail, paired)
		}
		for _, want := range []string{"🔥|豆瓣|推荐", "homeContent", "dalvik.system.DexClassLoader", "伴侣", "允许电视本机解析 T3 源（实验）", "常规 TVBox 源", detail} {
			if !strings.Contains(paired.Error(), want) {
				t.Fatalf("paired engine, %s: missing %q in %v", detail, want, paired)
			}
		}
		if strings.Contains(paired.Error(), "更新引擎") {
			t.Fatalf("paired engine sends users to 更新引擎: %v", paired)
		}

		desktop := spiderError(site, "homeContent", rep, t3Desktop, "1.3.3")
		for _, want := range []string{"电脑端的 JVM 安卓源引擎暂不支持", "不必反复「更新引擎」", detail} {
			if !strings.Contains(desktop.Error(), want) {
				t.Fatalf("desktop engine, %s: missing %q in %v", detail, want, desktop)
			}
		}
		if strings.Contains(desktop.Error(), "点击「更新引擎」") || strings.Contains(desktop.Error(), "v1.3.3") {
			t.Fatalf("desktop engine still asks for an update: %v", desktop)
		}
	}

	// Other missing Android classes are the bridge's to add: a newer engine.
	for _, detail := range []string{
		"java.lang.NoClassDefFoundError: android/view/ViewTreeObserver$OnDrawListener",
		"java.lang.NoClassDefFoundError: dalvik/system/DexFile",
	} {
		rep := spiderReply{Code: flexInt{v: -1, set: true}, Stage: "call", Error: "站点暂不可用", Detail: flexString(detail)}
		if err := spiderError(site, "homeContent", rep, t3Desktop, "1.3.1"); errors.Is(err, ErrNeedsAndroidDexLoader) ||
			!strings.Contains(err.Error(), "点击「更新引擎」") || !strings.Contains(err.Error(), "v1.3.1") {
			t.Fatalf("desktop engine, %s: %v", detail, err)
		}
		if err := spiderError(site, "homeContent", rep, t3Paired, ""); !strings.Contains(err.Error(), "伴侣端") ||
			!strings.Contains(err.Error(), "安卓源引擎升级到最新") || !strings.Contains(err.Error(), detail) {
			t.Fatalf("paired engine, %s: %v", detail, err)
		}
	}
}

// The paired JVM engine cannot run a spider that needs Android's class
// loaders; with 本机解析 T3 on, the TV runs it itself (#1058).
func TestPairedDexLoaderFailureFallsBackToTheTV(t *testing.T) {
	ctx := context.Background()
	c := newCompanionClient(t, Config{})
	paired := newFakeCompanion(t)
	c.ConfigureCompanion("", "", paired.srv.URL)
	shelled := spiderSite
	shelled.Key, shelled.Name = "shelled", "🔥|豆瓣|推荐"

	_, err := c.Home(ctx, shelled)
	if !errors.Is(err, ErrNeedsAndroidDexLoader) || !strings.Contains(err.Error(), "允许电视本机解析 T3 源") {
		t.Fatalf("local T3 off: %v", err)
	}

	tvRuns := true
	calls := 0
	c.SetAndroidSpider(func(ctx context.Context, path string, params any) (json.RawMessage, error) {
		if path != "/spider/call" {
			return json.RawMessage(`{"code":0}`), nil
		}
		calls++
		if !tvRuns {
			return json.RawMessage(`{"code":-1,"error":"站点暂不可用","detail":"java.io.IOException: bad payload"}`), nil
		}
		return json.RawMessage(`{"code":0,"data":"{\"class\":[{\"type_id\":\"1\",\"type_name\":\"电影\"}]}"}`), nil
	}, func() bool { return true })
	home, err := c.Home(ctx, shelled)
	if err != nil || len(home.Categories) != 1 || calls == 0 {
		t.Fatalf("local T3 on: %+v %v, TV calls %d", home, err, calls)
	}

	tvRuns = false
	other := shelled
	other.Ext = "other"
	_, err = c.Home(ctx, other)
	if !errors.Is(err, ErrNeedsAndroidDexLoader) || !strings.Contains(err.Error(), "电视本机解析也没能运行它") ||
		strings.Contains(err.Error(), "允许电视本机解析") || !strings.Contains(err.Error(), "dalvik/system/DexClassLoader") {
		t.Fatalf("TV failed too: %v", err)
	}

	// A paired engine's ordinary failures stay on the paired engine.
	broken := Site{Key: "broken", Name: "坏站", Type: SiteSpider, API: "csp_X", Jar: spiderSite.Jar}
	before := calls
	if _, err := c.Home(ctx, broken); err == nil || calls != before {
		t.Fatalf("ordinary failure: %v, TV calls %d", err, calls-before)
	}
}

func engineTestJar(t *testing.T, main string) string {
	t.Helper()
	return string(buildZip(t, map[string]string{
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: example.Main\r\n\r\n",
		"example/Main.class":   main,
	}))
}

func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeFile(t *testing.T, p, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeExec(t *testing.T, p, body string) string {
	t.Helper()
	writeFile(t, p, body)
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}
