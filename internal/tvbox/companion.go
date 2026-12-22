package tvbox

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/netproxy"
)

const (
	companionJar            = "companion-service.jar"
	companionEnvDir         = "MYDOUYIN_TVBOX_ENGINE"
	companionEnvReady       = "MYDOUYIN_TVBOX_READY_TIMEOUT"
	companionReadyTimeout   = 60 * time.Second // a NAS CPU verifying every class (-Xverify:all) is slow (#938)
	companionIdleTimeout    = 15 * time.Minute
	companionCallTimeout    = 25 * time.Second
	companionInitTimeout    = 90 * time.Second // cold JAR download + dex2jar + unidbg init on homeContent
	companionShutdownWait   = 1500 * time.Millisecond
	companionExitWait       = 2500 * time.Millisecond
	companionCancelWait     = 2 * time.Second
	companionHealthWait     = 5 * time.Second
	spiderPendingMaxRetries = 2 // non-home catalog calls
	spiderPendingRetryDelay = 2 * time.Second
	maxCompanionZipBytes    = 1 << 30
	maxCompanionUnpacked    = 2 << 30
	companionLogLines       = 20
)

var (
	companionReadyRe      = regexp.MustCompile(`\[COMPANION_READY\]\s*PORT=(\d+)`)
	engineSourceVersionRe = regexp.MustCompile(`(?i)\bxiugou-tv\s+v([0-9]+(?:\.[0-9]+)*)\b`)
)

// engineManifestURL lists the official engine package of each platform, so
// installing needs no path or URL from the user.
var engineManifestURL = "https://mydouyin.pages.dev/mydouyin/tvbox-engine.json"

// enginePackage is one platform's entry in the engine manifest, keyed by
// GOOS-GOARCH under "packages".
type enginePackage struct {
	Version string `json:"-"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
}

var (
	_ CompanionService        = (*Client)(nil)
	_ CompanionVersionChecker = (*Client)(nil)
)

// companion owns the T3 engine configuration, its detected status, and the
// one local JVM subprocess (or the configured external server) at a time.
type companion struct {
	c *Client

	mu          sync.Mutex
	engineDir   string // configured; empty falls back to env, then ProfileDir/engine
	javaPath    string // configured java executable
	externalURL string // configured external companion server
	status      CompanionStatus
	detected    bool
	proc        *companionProc
	starting    chan struct{}  // closed when the in-flight launch finishes
	installing  chan struct{}  // closed when the engine directory is replaced
	extHealthy  bool           // external server answered /health
	android     *androidSpider // optional fallback over the TV's authenticated native bridge

	idleTimeout  time.Duration
	readyTimeout time.Duration
	httpClient   *http.Client
}

// companionProc is one launched JVM, alive until done is closed.
type companionProc struct {
	cmd     *exec.Cmd
	stdin   io.Closer
	baseURL string
	port    int
	health  companionHealth
	done    chan struct{}

	inflight int
	lastUse  time.Time
	idle     *time.Timer

	logMu sync.Mutex
	log   []string
}

type companionHealth struct {
	Status      string     `json:"status"`
	Version     flexString `json:"version"`
	JavaVersion flexString `json:"javaVersion"`
	Port        flexInt    `json:"port"`
}

func (c *Client) companion() *companion {
	c.compOnce.Do(func() {
		tr := &http.Transport{
			// A switched-off desktop drops the SYN. Without a bound a call
			// waits out the OS connect timeout before the TV's own engine
			// can take it (#812).
			DialContext:         (&net.Dialer{Timeout: companionHealthWait, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConns:        16,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     60 * time.Second,
		}
		c.comp = &companion{
			c:            c,
			idleTimeout:  companionIdleTimeout,
			readyTimeout: companionReadyWait(),
			httpClient:   &http.Client{Transport: tr},
		}
	})
	return c.comp
}

// LoopbackRelaySegment is where an external engine on another machine relays
// its loopback URLs: <engine>/_loopback/<port>/<path>. It matches
// companion.LoopbackSegment, the paired desktop's side.
const LoopbackRelaySegment = "_loopback"

// relayURL is where to send a request for u, a loopback http URL, when the
// configured external engine runs on another machine: there a loopback URL
// the engine handed out names that machine, not this one (#298). It is nil
// for any other URL, or with a local or loopback engine.
func (m *companion) relayURL(u *url.URL) *url.URL {
	port, ok := loopbackPort(u)
	if !ok {
		return nil
	}
	m.mu.Lock()
	base := m.externalURL
	m.mu.Unlock()
	b, err := url.Parse(base)
	if base == "" || err != nil || isLoopbackHost(b.Hostname()) {
		return nil
	}
	rel := LoopbackRelaySegment + "/" + port + u.EscapedPath()
	if u.RawQuery != "" {
		rel += "?" + u.RawQuery
	}
	out, err := url.Parse(strings.TrimRight(base, "/") + "/" + rel)
	if err != nil {
		return nil
	}
	return out
}

// LoopbackPort is the port of raw, a loopback http URL: an address a site or
// engine handed out for a service on the machine the engine runs on. ok is
// false for any other URL.
func LoopbackPort(raw string) (port string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	return loopbackPort(u)
}

func loopbackPort(u *url.URL) (string, bool) {
	if u == nil || u.Scheme != "http" || !isLoopbackHost(u.Hostname()) {
		return "", false
	}
	if p := u.Port(); p != "" {
		return p, true
	}
	return "80", true
}

// companionReady reports whether type-3 sites can run: an engine is installed
// and either an external server or a local Java runtime is available.
func (c *Client) companionReady() bool {
	m := c.companion()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.detected {
		m.detectLocked()
	}
	return m.android != nil || m.status.Installed && (m.externalURL != "" || m.status.JavaPath != "")
}

// CompanionStatus returns the current status of the standalone T3 engine.
func (c *Client) CompanionStatus() CompanionStatus {
	m := c.companion()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.detected {
		m.detectLocked()
	}
	return m.status
}

// ConfigureCompanion updates the local engine dir, Java path, or external URL.
// A running local engine is stopped when the configuration changes.
func (c *Client) ConfigureCompanion(engineDir, javaPath, externalURL string) CompanionStatus {
	m := c.companion()
	engineDir, javaPath = strings.TrimSpace(engineDir), strings.TrimSpace(javaPath)
	externalURL = strings.TrimRight(strings.TrimSpace(externalURL), "/")
	m.mu.Lock()
	changed := m.engineDir != engineDir || m.javaPath != javaPath || m.externalURL != externalURL
	m.mu.Unlock()
	if changed {
		_ = c.StopCompanion()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.engineDir, m.javaPath, m.externalURL = engineDir, javaPath, externalURL
	m.extHealthy = false
	m.detectLocked()
	return m.status
}

// StartCompanion ensures the standalone T3 companion is running and healthy.
func (c *Client) StartCompanion(ctx context.Context) (CompanionStatus, error) {
	m := c.companion()
	_, release, err := m.acquire(ctx)
	if err != nil {
		return c.CompanionStatus(), err
	}
	release()
	return c.CompanionStatus(), nil
}

// StopCompanion stops the managed local companion subprocess. An external
// server is only marked stopped locally; it belongs to the user.
func (c *Client) StopCompanion() error {
	m := c.companion()
	m.mu.Lock()
	for m.starting != nil {
		ch := m.starting
		m.mu.Unlock()
		<-ch
		m.mu.Lock()
	}
	p := m.proc
	m.proc = nil
	m.extHealthy = false
	m.setStoppedLocked("")
	m.mu.Unlock()
	if p == nil {
		return nil
	}
	return m.c.stopProc(p)
}

// ResetCompanion resets loaded spiders inside the running companion.
func (c *Client) ResetCompanion(ctx context.Context) error {
	m := c.companion()
	m.mu.Lock()
	base := ""
	switch {
	case m.proc != nil:
		base = m.proc.baseURL
	case m.externalURL != "" && m.extHealthy:
		base = m.externalURL
	}
	m.mu.Unlock()
	if base == "" {
		return nil // nothing is loaded
	}
	rctx, cancel := context.WithTimeout(ctx, companionHealthWait)
	defer cancel()
	_, err := c.companionPost(rctx, base+"/spider/reset", []byte("{}"))
	return err
}

// Close releases any managed local companion subprocess.
func (c *Client) Close() error { return c.StopCompanion() }

// ---------------------------------------------------------------- detection

func (m *companion) resolvedDirLocked() string {
	if m.engineDir != "" {
		return m.engineDir
	}
	if d := strings.TrimSpace(os.Getenv(companionEnvDir)); d != "" {
		return d
	}
	if m.c.cfg.ProfileDir != "" {
		return filepath.Join(m.c.cfg.ProfileDir, "engine")
	}
	return ""
}

// detectLocked refreshes the on-disk part of status, keeping run state.
func (m *companion) detectLocked() {
	m.detected = true
	st := CompanionStatus{}
	if m.externalURL != "" {
		st.Installed, st.BaseURL = true, m.externalURL
	} else if dir := m.resolvedDirLocked(); dir != "" {
		st.EngineDir, st.JarPath = dir, filepath.Join(dir, companionJar)
		st.HasUnidbg, st.HasPyShell = isDir(filepath.Join(dir, "lib-unidbg")), isDir(filepath.Join(dir, "pyshell"))
		if fi, err := os.Stat(st.JarPath); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
			st.Installed = true
			st.PackageVersion = readEnginePackageVersion(dir)
			if st.JavaPath = findJava(dir, m.javaPath); st.JavaPath == "" {
				st.Err = "未找到 Java 运行时：请安装 JDK 21，或在设置里指定 java 可执行文件"
			}
		}
	}
	if p := m.proc; p != nil {
		st.Running, st.BaseURL, st.Port = true, p.baseURL, p.port
		st.Version, st.JavaVersion = string(p.health.Version), string(p.health.JavaVersion)
	} else if m.externalURL != "" && m.extHealthy {
		st.Running = true
		st.Port, st.Version, st.JavaVersion = m.status.Port, m.status.Version, m.status.JavaVersion
	}
	m.status = st
}

func (m *companion) setStoppedLocked(errMsg string) {
	m.detectLocked()
	if errMsg != "" {
		m.status.Err = errMsg
	}
}

func readEnginePackageVersion(dir string) string {
	f, err := os.Open(filepath.Join(dir, "SOURCE.txt"))
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4<<10))
	if err != nil {
		return ""
	}
	if m := engineSourceVersionRe.FindSubmatch(data); len(m) == 2 {
		return string(m[1])
	}
	return ""
}

// CompareEngineVersion compares dot-separated numeric release versions such as
// "1.3.1" and "1.3.3" (optional leading "v"). Returns -1, 0, or 1.
func CompareEngineVersion(a, b string) int {
	pa, pb := parseVersionParts(a), parseVersionParts(b)
	n := max(len(pa), len(pb))
	for i := range n {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func parseVersionParts(v string) []int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if v == "" {
		return nil
	}
	raw := strings.Split(v, ".")
	out := make([]int, 0, len(raw))
	for _, s := range raw {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || fi.Mode().Perm()&0o111 != 0
}

// findJava locates a java executable: the configured one, a JRE bundled in
// the engine dir, JAVA_HOME, common install locations, then PATH.
func findJava(engineDir, configured string) string {
	exe := "java"
	if runtime.GOOS == "windows" {
		exe = "java.exe"
	}
	if configured != "" {
		if isExecutable(configured) {
			return configured
		}
		return ""
	}
	var cands []string
	if engineDir != "" {
		cands = append(cands, filepath.Join(engineDir, "jre", "bin", exe), filepath.Join(engineDir, "runtime", "bin", exe))
	}
	if home := os.Getenv("JAVA_HOME"); home != "" {
		cands = append(cands, filepath.Join(home, "bin", exe))
	}
	var globs []string
	switch runtime.GOOS {
	case "darwin":
		cands = append(cands,
			"/opt/homebrew/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home/bin/java",
			"/opt/homebrew/opt/openjdk/libexec/openjdk.jdk/Contents/Home/bin/java",
			"/usr/local/opt/openjdk@21/libexec/openjdk.jdk/Contents/Home/bin/java",
			"/usr/local/opt/openjdk/libexec/openjdk.jdk/Contents/Home/bin/java")
		globs = []string{"/Library/Java/JavaVirtualMachines/*/Contents/Home/bin/java"}
	case "windows":
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			for _, vendor := range []string{`Eclipse Adoptium`, `Java`, `Microsoft`} {
				globs = append(globs, filepath.Join(pf, vendor, "jdk*", "bin", "java.exe"))
			}
		}
	}
	for _, g := range globs {
		matches, _ := filepath.Glob(g)
		cands = append(cands, matches...)
	}
	for _, p := range cands {
		if isExecutable(p) {
			return p
		}
	}
	p, err := exec.LookPath("java")
	if err != nil {
		return ""
	}
	if runtime.GOOS == "darwin" && p == "/usr/bin/java" {
		// /usr/bin/java is a stub that fails without an installed JDK.
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/libexec/java_home").Output()
		if err != nil {
			return ""
		}
		if j := filepath.Join(strings.TrimSpace(string(out)), "bin", "java"); isExecutable(j) {
			return j
		}
		return ""
	}
	return p
}

// ---------------------------------------------------------------- lifecycle

// acquire returns the companion base URL, launching the local engine when
// needed (one launch at a time). release must be called after the RPC.
func (m *companion) acquire(ctx context.Context) (string, func(), error) {
	noop := func() {}
	for {
		m.mu.Lock()
		if ch := m.installing; ch != nil {
			m.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				return "", noop, ctx.Err()
			}
		}
		if !m.detected {
			m.detectLocked()
		}
		if m.externalURL != "" {
			base, healthy := m.externalURL, m.extHealthy
			m.mu.Unlock()
			if healthy {
				return base, noop, nil
			}
			h, err := m.c.companionHealth(ctx, base)
			m.mu.Lock()
			if err == nil && m.externalURL == base {
				m.extHealthy = true
				m.detectLocked()
				m.status.Port, m.status.Version, m.status.JavaVersion = h.Port.v, string(h.Version), string(h.JavaVersion)
			} else if err != nil {
				m.status.Err = err.Error()
			}
			m.mu.Unlock()
			return base, noop, err
		}
		if p := m.proc; p != nil {
			p.inflight++
			m.mu.Unlock()
			return p.baseURL, func() { m.release(p) }, nil
		}
		if ch := m.starting; ch != nil {
			m.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				return "", noop, ctx.Err()
			}
		}
		st := m.status
		if !st.Installed {
			m.mu.Unlock()
			return "", noop, ErrUnsupportedType3
		}
		if st.JavaPath == "" {
			m.mu.Unlock()
			return "", noop, errors.New("tvbox: " + st.Err)
		}
		ch := make(chan struct{})
		m.starting = ch
		m.mu.Unlock()

		p, err := m.c.launch(ctx, st.EngineDir, st.JarPath, st.JavaPath, m.readyTimeout)

		m.mu.Lock()
		m.starting = nil
		close(ch)
		if err != nil {
			m.setStoppedLocked(err.Error())
			m.mu.Unlock()
			return "", noop, err
		}
		m.proc = p
		p.lastUse = time.Now()
		p.idle = time.AfterFunc(m.idleTimeout, func() { m.idleCheck(p) })
		m.detectLocked()
		m.mu.Unlock()
		go m.watch(p)
	}
}

func (m *companion) release(p *companionProc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.inflight--
	p.lastUse = time.Now()
	if m.proc == p {
		p.idle.Reset(m.idleTimeout)
	}
}

// holdForMedia counts a media request to the running engine's own RPC or
// embedded spider proxy ports (e.g. spring.jar on 5001, FongMi proxy on
// 9978/9979, auxiliary 6677) as in use until the returned release is called.
// It returns nil for any other host.
func (m *companion) holdForMedia(host string) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.proc
	if p == nil || !isCompanionMediaHost(p, host) {
		return nil
	}
	p.inflight++
	var once sync.Once
	return func() { once.Do(func() { m.release(p) }) }
}

func isCompanionMediaHost(p *companionProc, host string) bool {
	if p.baseURL == "http://"+host {
		return true
	}
	h, port, err := net.SplitHostPort(host)
	if err != nil || !isLoopbackHost(h) {
		return false
	}
	switch port {
	case strconv.Itoa(p.port), "5001", "9978", "9979", "6677":
		return true
	}
	return false
}

type releaseOnClose struct {
	io.ReadCloser
	release func()
}

func (r *releaseOnClose) Close() error {
	err := r.ReadCloser.Close()
	r.release()
	return err
}

// idleCheck stops p once it has served no call for idleTimeout.
func (m *companion) idleCheck(p *companionProc) {
	m.mu.Lock()
	if m.proc != p {
		m.mu.Unlock()
		return
	}
	if wait := m.idleTimeout - time.Since(p.lastUse); p.inflight > 0 || wait > 0 {
		p.idle.Reset(max(wait, m.idleTimeout/4))
		m.mu.Unlock()
		return
	}
	m.proc = nil
	m.setStoppedLocked("")
	m.mu.Unlock()
	_ = m.c.stopProc(p)
}

// watch clears the running state when the process exits on its own.
func (m *companion) watch(p *companionProc) {
	<-p.done
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proc == p {
		m.proc = nil
		p.idle.Stop()
		m.setStoppedLocked("T3 引擎进程意外退出：" + p.tail())
	}
}

func (p *companionProc) appendLog(line string) {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if len(p.log) == companionLogLines {
		p.log = p.log[1:]
	}
	p.log = append(p.log, line)
}

func (p *companionProc) tail() string {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if len(p.log) == 0 {
		return "无输出"
	}
	return strings.Join(p.log, " | ")
}

// launch starts the JVM and waits for its ready line and a healthy /health.
func (c *Client) launch(ctx context.Context, dir, jar, javaPath string, readyTimeout time.Duration) (*companionProc, error) {
	if runtime.GOOS == "windows" {
		// javaw has no console window; a GUI parent would otherwise flash one.
		if w := filepath.Join(filepath.Dir(javaPath), "javaw.exe"); isExecutable(w) {
			javaPath = w
		}
	}
	args := []string{
		// The JVM flags of upstream xiugou-tv's own client: converted dex
		// bytecode is verified on load, as a bad class let through can crash
		// the JVM during GC; dex2jar on a large spider jar (PG's 3.8 MB pg.jar)
		// runs out of heap below 768m; and ExitGuard needs the security manager
		// allowed to stop a spider's System.exit from killing the engine.
		// file.encoding stays the JDK default (UTF-8 since JDK 18): spiders'
		// new String(bytes) relies on it.
		"-Djava.awt.headless=true",
		"-Djava.net.useSystemProxies=false",
		"-Xverify:all",
		"-Xms24m",
		"-Xmx768m",
		"-XX:MaxMetaspaceSize=128m",
		"-XX:+UseSerialGC",
		"-XX:MaxHeapFreeRatio=30",
		"-XX:MinHeapFreeRatio=10",
		"-Djava.security.manager=allow",
	}
	if f := javaSecurityOverrides(); f != "" {
		args = append(args, "-Djava.security.properties="+f)
	}
	home := engineHome(os.Getenv("HOME"), dir)
	if home != "" {
		args = append(args, "-Duser.home="+home)
	}
	args = append(args,
		"-jar", jar,
		"--port=0",
		"--stdin-watch=on",
		"--parent-pid="+strconv.Itoa(os.Getpid()),
	)
	if u := c.fallbackProxyURL(); u != nil {
		args = append(args, "--fallback-proxy="+u.String())
	}
	cmd := exec.Command(javaPath, args...)
	cmd.Dir = dir
	if home != "" {
		cmd.Env = append(os.Environ(), "HOME="+home)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return nil, fmt.Errorf("tvbox: 启动 T3 引擎失败：%w", err)
	}
	pw.Close()
	p := &companionProc{cmd: cmd, stdin: stdin, done: make(chan struct{})}
	portCh := make(chan int, 1)
	go func() {
		defer pr.Close()
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			p.appendLog(line)
			if m := companionReadyRe.FindStringSubmatch(line); m != nil {
				if n, err := strconv.Atoi(m[1]); err == nil {
					select {
					case portCh <- n:
					default:
					}
				}
			}
		}
	}()
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()

	fail := func(err error) (*companionProc, error) {
		_ = c.stopProc(p)
		return nil, err
	}
	timer := time.NewTimer(readyTimeout)
	defer timer.Stop()
	select {
	case p.port = <-portCh:
	case <-p.done:
		return nil, fmt.Errorf("tvbox: T3 引擎启动后立即退出：%s", p.tail())
	case <-timer.C:
		return fail(fmt.Errorf("tvbox: T3 引擎 %s 内未就绪：%s", readyTimeout, p.tail()))
	case <-ctx.Done():
		return fail(ctx.Err())
	}
	p.baseURL = "http://127.0.0.1:" + strconv.Itoa(p.port)
	h, err := c.companionHealth(ctx, p.baseURL)
	if err != nil {
		return fail(err)
	}
	p.health = h
	return p, nil
}

// companionReadyWait is how long a starting engine has to print its port:
// MYDOUYIN_TVBOX_READY_TIMEOUT, as "90s" or seconds, or 60 seconds.
func companionReadyWait() time.Duration {
	v := strings.TrimSpace(os.Getenv(companionEnvReady))
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return companionReadyTimeout
}

// javaSecuritySources keep the engine's random numbers off /dev/random
// (#938). The engine puts BouncyCastle first among providers, whose
// SecureRandom seeds from SecureRandom.getInstanceStrong(): on Linux that is
// NativePRNGBlocking, reading /dev/random. Before kernel 5.6 (Synology DSM
// 7 runs 4.4) /dev/random blocks while the entropy pool is low, as on an
// idle NAS, and the engine stalls short of ready with its CPU idle.
// /dev/urandom is the kernel's own advice for keys.
const javaSecuritySources = "securerandom.source=file:/dev/urandom\n" +
	"securerandom.strongAlgorithms=NativePRNGNonBlocking:SUN,DRBG:SUN\n"

// javaSecurityOverrides is the file of javaSecuritySources for
// -Djava.security.properties on Linux, "" elsewhere or when it cannot be
// written. Each launch writes it, as a temp cleaner may have removed it.
func javaSecurityOverrides() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	path, _ := writeJavaSecurity(os.TempDir()) // unwritten, the engine starts as before
	return path
}

// engineHome returns the home to give the engine JVM when the inherited one
// is unusable, or "" to keep it. The engine caches spider jars under
// ~/.xiugou_tv_companion, and a container run as a UID without a passwd entry
// (compose `user: "1000:1000"`) gets HOME=/, which JDK 21 takes as user.home
// (#954). Windows JVMs ignore HOME.
func engineHome(home, fallback string) string {
	if runtime.GOOS == "windows" || fallback == "" {
		return ""
	}
	if home = strings.TrimSpace(home); home != "" && filepath.Clean(home) != "/" && dirWritable(home) {
		return ""
	}
	return fallback
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".mydouyin-probe-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

// writeJavaSecurity puts javaSecuritySources in dir whole, as a launch may
// read it while another process writes it.
func writeJavaSecurity(dir string) (string, error) {
	path := filepath.Join(dir, "mydouyin-tvbox-java.security")
	f, err := os.CreateTemp(dir, "mydouyin-tvbox-java-*.security")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(javaSecuritySources)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return path, nil
}

// fallbackProxyURL returns an HTTP(S) proxy for the companion's direct-first
// FallbackProxySelector: explicit client config first, then OS system proxy,
// then HTTP(S)_PROXY environment variables. Non-HTTP proxies (e.g. socks5) are
// skipped because FallbackProxySelector constructs an HTTP Proxy.
func (c *Client) fallbackProxyURL() *url.URL {
	if c.proxyModeValue() == ProxyDirect {
		return nil
	}
	isHTTPProxy := func(u *url.URL) bool {
		if u == nil || u.Host == "" {
			return false
		}
		s := strings.ToLower(u.Scheme)
		return s == "http" || s == "https"
	}
	if u := c.proxy.Load(); isHTTPProxy(u) {
		return u
	}
	if u := netproxy.System("https"); isHTTPProxy(u) {
		return u
	}
	if u := netproxy.System("http"); isHTTPProxy(u) {
		return u
	}
	if req, err := http.NewRequest(http.MethodGet, "https://example.com/", nil); err == nil {
		if u, _ := envProxyFor(req); isHTTPProxy(u) {
			return u
		}
	}
	return nil
}

// stopProc asks p to shut down, closes its stdin, and kills it if it has not
// exited within 2.5s.
func (c *Client) stopProc(p *companionProc) error {
	if p.idle != nil {
		p.idle.Stop()
	}
	select {
	case <-p.done:
		return nil
	default:
	}
	if p.baseURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), companionShutdownWait)
		_, _ = c.companionPost(ctx, p.baseURL+"/shutdown", []byte("{}"))
		cancel()
	}
	_ = p.stdin.Close()
	select {
	case <-p.done:
		return nil
	case <-time.After(companionExitWait):
	}
	if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	<-p.done
	return nil
}

// ---------------------------------------------------------------- RPC

func (c *Client) companionHTTP() *http.Client { return c.companion().httpClient }

func (c *Client) companionHealth(ctx context.Context, base string) (companionHealth, error) {
	hctx, cancel := context.WithTimeout(ctx, companionHealthWait)
	defer cancel()
	var h companionHealth
	req, err := http.NewRequestWithContext(hctx, http.MethodGet, base+"/health", nil)
	if err != nil {
		return h, fmt.Errorf("tvbox: T3 引擎地址无效：%w", err)
	}
	resp, err := c.companionHTTP().Do(req)
	if err != nil {
		return h, fmt.Errorf("tvbox: T3 引擎 %s 无法连接：%w", base, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 || json.Unmarshal(data, &h) != nil || h.Status != "ok" {
		return h, fmt.Errorf("tvbox: T3 引擎 %s 健康检查失败（HTTP %d）", base, resp.StatusCode)
	}
	return h, nil
}

func (c *Client) companionPost(ctx context.Context, target string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.companionHTTP().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAPIBytes {
		return nil, fmt.Errorf("tvbox: T3 引擎响应超过 %d 字节", maxAPIBytes)
	}
	if resp.StatusCode >= 400 && !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return nil, newStatusError(resp, req)
	}
	return data, nil
}

type spiderReply struct {
	Code   flexInt         `json:"code"`
	Data   json.RawMessage `json:"data"`
	Error  flexString      `json:"error"`
	Detail flexString      `json:"detail"`
	Stage  flexString      `json:"stage"`
}

// spiderCall runs one spider method in the companion and returns the
// method's JSON payload (TVBox's homeContent/categoryContent/... shape).
func (c *Client) spiderCall(ctx context.Context, site Site, method string, fields map[string]string) ([]byte, error) {
	if !c.companionReady() {
		return nil, ErrUnsupportedType3
	}
	m := c.companion()
	m.mu.Lock()
	android, external := m.android, m.externalURL
	m.mu.Unlock()
	if android != nil && (external == "" || !android.online()) {
		return android.call(ctx, site, method, fields)
	}
	base, release, err := m.acquire(ctx)
	if err != nil {
		if android != nil && ctx.Err() == nil {
			return android.call(ctx, site, method, fields)
		}
		return nil, err
	}
	defer release()

	timeout := companionCallTimeout
	if site.Timeout > 0 {
		timeout = time.Duration(site.Timeout) * time.Second
	}
	if method == "homeContent" && timeout < companionInitTimeout {
		// First-load homeContent can download a multi-MB spider JAR, run
		// dex2jar + verification repair, and boot unidbg native helpers.
		timeout = companionInitTimeout
	}
	if (method == "detailContent" || method == "playerContent") && timeout < 45*time.Second {
		// Netdisk spiders (e.g. Quark/UC/Baidu) may pop a 30s QR login dialog
		// via /ui/events while waiting for the user to scan.
		timeout = 45 * time.Second
	}
	st := c.CompanionStatus()
	engine := t3Paired
	if st.EngineDir != "" {
		engine = t3Desktop
	}

	deadline := time.Now().Add(timeout)
	delay := spiderPendingRetryDelay
	for attempt := 0; ; attempt++ {
		attemptTimeout := timeout
		if dl, ok := ctx.Deadline(); ok {
			rem := time.Until(dl)
			if rem <= 0 {
				return nil, context.DeadlineExceeded
			}
			if rem < attemptTimeout {
				attemptTimeout = max(rem, time.Second)
			}
		}
		rpcID := newRPCID()
		body := spiderParams(site, method, fields, rpcID, attemptTimeout)
		payload, _ := json.Marshal(body)
		cctx, cancel := context.WithTimeout(ctx, attemptTimeout+5*time.Second)
		data, err := c.companionPost(cctx, base+"/spider/call", payload)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				go c.cancelSpider(base, rpcID)
				return nil, ctx.Err()
			}
			if android != nil && base == external {
				// A desktop can disappear after its cached health check. Only
				// retry transport failures, never a spider's own error reply.
				m.mu.Lock()
				if m.externalURL == base {
					m.extHealthy = false
					m.detectLocked()
				}
				m.mu.Unlock()
				return android.call(ctx, site, method, fields)
			}
			return nil, fmt.Errorf("tvbox: %s 的 T3 调用失败：%w", site.Name, err)
		}
		var rep spiderReply
		if err := json.Unmarshal(data, &rep); err != nil {
			return nil, fmt.Errorf("tvbox: %s 的 T3 引擎返回了无效 JSON：%w", site.Name, err)
		}
		if rep.Code.v == 0 {
			return rep.payload(site)
		}
		if engine == t3Paired && android != nil && needsDexLoader(rep) {
			// The TV's own runtime has the class loader the paired JVM lacks (#1058).
			if data, err := android.call(ctx, site, method, fields); err == nil || ctx.Err() != nil {
				return data, err
			}
			return nil, spiderError(site, method, rep, t3PairedThenTV, st.PackageVersion)
		}
		if !isPendingSpiderInit(method, rep) || (method != "homeContent" && attempt >= spiderPendingMaxRetries) {
			return nil, spiderError(site, method, rep, engine, st.PackageVersion)
		}
		if method == "homeContent" && attempt == 0 {
			// The JVM can serve RPCs before the catalog is ready (__host_pending__).
			// Allow one normal call budget for readiness, within the cold-start deadline.
			var stop context.CancelFunc
			ctx, stop = context.WithTimeout(ctx, min(time.Until(deadline), companionCallTimeout))
			defer stop()
		}
		if !waitForSpiderRetry(ctx, delay) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, spiderError(site, method, rep, engine, st.PackageVersion)
		}
		if method == "homeContent" {
			delay = min(delay*2, 8*time.Second)
		}
	}
}

func spiderParams(site Site, method string, fields map[string]string, rpcID string, timeout time.Duration) map[string]string {
	body := map[string]string{
		"siteKey": site.Key, "api": site.API, "ext": site.Ext, "jar": site.Jar,
		"method": method, "rpcId": rpcID, "timeoutMs": strconv.FormatInt(timeout.Milliseconds(), 10),
	}
	for k, v := range fields {
		body[k] = v
	}
	return body
}

func (rep spiderReply) payload(site Site) ([]byte, error) {
	out := bytes.TrimSpace(rep.Data)
	if len(out) > 0 && out[0] == '"' {
		var s string
		if err := json.Unmarshal(out, &s); err != nil {
			return nil, fmt.Errorf("tvbox: %s 的 T3 数据无法解码：%w", site.Name, err)
		}
		out = bytes.TrimSpace([]byte(s))
	}
	if len(out) == 0 || string(out) == "null" {
		out = []byte("{}")
	}
	return out, nil
}

func isPendingSpiderInit(method string, rep spiderReply) bool {
	switch method {
	case "homeContent", "homeVideoContent", "categoryContent", "searchContent":
	default:
		return false
	}
	return strings.EqualFold(strings.TrimSpace(string(rep.Stage)), "init") &&
		strings.Contains(string(rep.Detail), "尚未就绪")
}

// waitForSpiderRetry pauses delay before retrying a pending-init spider call,
// returning false without sleeping when the caller's deadline cannot fit both
// the pause and another call.
func waitForSpiderRetry(ctx context.Context, delay time.Duration) bool {
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) <= delay+time.Second {
		return false
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

// dexLoaders are Android's dex class loaders. A spider that reaches for one
// unpacks a second, often encrypted, dex at run time, and the JVM engines
// have none of them (#1058).
var dexLoaders = []string{"DexClassLoader", "PathClassLoader", "BaseDexClassLoader", "InMemoryDexClassLoader"}

func missingClass(text string) bool {
	return strings.Contains(text, "NoClassDefFoundError") || strings.Contains(text, "ClassNotFoundException")
}

// needsDexLoader reports a spider that failed for want of one of [dexLoaders].
func needsDexLoader(rep spiderReply) bool {
	text := string(rep.Detail) + " " + string(rep.Error)
	return missingClass(text) && slices.ContainsFunc(dexLoaders, func(name string) bool {
		return strings.Contains(text, "dalvik/system/"+name) || strings.Contains(text, "dalvik.system."+name)
	})
}

// needsEngineUpdateHint reports bytecode or an Android API the engine's
// bridge lacks, which a newer engine can bring.
func needsEngineUpdateHint(rep spiderReply) bool {
	text := string(rep.Detail) + " " + string(rep.Error)
	if strings.Contains(text, "ClassFormatError") || strings.Contains(text, "VerifyError") {
		return true
	}
	missing := missingClass(text) ||
		strings.Contains(text, "NoSuchMethodError") ||
		strings.Contains(text, "NoSuchFieldError")
	return missing && !needsDexLoader(rep) && (strings.Contains(text, "android/") || strings.Contains(text, "android.") ||
		strings.Contains(text, "dalvik/") || strings.Contains(text, "dalvik."))
}

// t3Engine is the engine a type-3 spider failed on.
type t3Engine int

const (
	// t3Paired is a paired NAS or computer's engine.
	t3Paired t3Engine = iota
	// t3Desktop is this computer's own engine.
	t3Desktop
	// t3PairedThenTV is a paired engine, and then the TV's own (local T3).
	t3PairedThenTV
)

// ErrNeedsAndroidDexLoader is a spider that loads a second dex through
// Android's dalvik.system class loaders, which no JVM engine has (#1058).
var ErrNeedsAndroidDexLoader = errors.New("tvbox: spider needs Android's dex class loader")

type dexLoaderError struct{ error }

func (dexLoaderError) Is(target error) bool { return target == ErrNeedsAndroidDexLoader }

func spiderError(site Site, method string, rep spiderReply, engine t3Engine, pkgVer string) error {
	msg := firstNonEmpty(string(rep.Error), "未知错误")
	if d := strings.TrimSpace(string(rep.Detail)); d != "" && d != msg {
		msg += "（" + d + "）"
	}
	if rep.Stage == "interaction" {
		return interactionError{fmt.Errorf("tvbox: %s 需要先完成交互操作（如扫码登录或网页验证）：%s", site.Name, msg)}
	}
	if needsDexLoader(rep) {
		var why string
		switch engine {
		case t3Desktop:
			why = "这个源是带壳的安卓源：爬虫要用 Android 的 dalvik.system.DexClassLoader 动态加载第二段（常为加密的）dex，" +
				"电脑端的 JVM 安卓源引擎暂不支持这种加载。这通常不是引擎版本过旧，不必反复「更新引擎」：请在电视或手机上开启本机解析 T3 后观看，或换用常规 TVBox 源"
		case t3PairedThenTV:
			why = "这个源是带壳的安卓源：爬虫要用 Android 的 dalvik.system.DexClassLoader 动态加载第二段（常为加密的）dex，" +
				"伴侣端的 JVM 安卓源引擎运行不了，电视本机解析也没能运行它。请换用常规 TVBox 源"
		default:
			why = "这个源是带壳的安卓源：爬虫要用 Android 的 dalvik.system.DexClassLoader 动态加载第二段（常为加密的）dex，" +
				"已配对伴侣（NAS / 电脑）的 JVM 安卓源引擎暂时运行不了这类源。可以在电视「设置 → 平台与账号」或 MyTV「片源管理」里" +
				"开启「允许电视本机解析 T3 源（实验）」，由电视自己的安卓运行时解析；或换用常规 TVBox 源"
		}
		return dexLoaderError{fmt.Errorf("tvbox: %s 的 T3 爬虫 %s 失败：%s。原始错误：%s", site.Name, method, why, msg)}
	}
	if needsEngineUpdateHint(rep) {
		switch {
		case engine == t3Desktop && pkgVer != "":
			msg += fmt.Sprintf("。当前安卓源引擎为 v%s，请到「设置 → MyTV」点击「更新引擎」升级后重试", pkgVer)
		case engine == t3Desktop:
			msg += "。请到「设置 → MyTV」点击「更新引擎」升级安卓源引擎后重试"
		default:
			msg += "。已配对伴侣（NAS / 电脑）的安卓源引擎缺少这个源要用的安卓接口：请在伴侣端把 MyDouyin 和安卓源引擎升级到最新后重试"
		}
	}
	return fmt.Errorf("tvbox: %s 的 T3 爬虫 %s 失败：%s", site.Name, method, msg)
}

// interactionError is a spider that gave up waiting for the user: a QR code
// to scan or a page to verify, which the engine's /ui/events shows.
type interactionError struct{ error }

func (interactionError) Is(target error) bool { return target == ErrNeedInteraction }

func (c *Client) cancelSpider(base, rpcID string) {
	ctx, cancel := context.WithTimeout(context.Background(), companionCancelWait)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"rpcId": rpcID})
	_, _ = c.companionPost(ctx, base+"/spider/cancel", body)
}

func newRPCID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// spiderResult calls a list-returning spider method and parses it like T4.
func (c *Client) spiderResult(ctx context.Context, site Site, method string, fields map[string]string) (*result, error) {
	data, err := c.spiderCall(ctx, site, method, fields)
	if err != nil {
		return nil, err
	}
	return parseJSONResult(site, data)
}

// ---------------------------------------------------------------- install

// officialEngine reads the manifest entry for this platform.
func (c *Client) officialEngine(ctx context.Context) (enginePackage, error) {
	data, _, err := c.do(ctx, http.MethodGet, engineManifestURL, nil, nil, DefaultUserAgent, 1<<20)
	if err != nil {
		return enginePackage{}, fmt.Errorf("tvbox: 读取安卓源引擎下载信息失败：%w", err)
	}
	return parseEnginePackage(data, runtime.GOOS+"-"+runtime.GOARCH)
}

// CompanionDownloadURL returns the same package URL used by one-click install.
func (c *Client) CompanionDownloadURL(ctx context.Context) (string, error) {
	p, err := c.officialEngine(ctx)
	return p.URL, err
}

// CompanionLatestVersion returns the latest official engine release version
// from the engine manifest (e.g. "1.3.3").
func (c *Client) CompanionLatestVersion(ctx context.Context) (string, error) {
	p, err := c.officialEngine(ctx)
	return p.Version, err
}

func parseEnginePackage(data []byte, platform string) (enginePackage, error) {
	var m struct {
		Version  string                   `json:"version"`
		Packages map[string]enginePackage `json:"packages"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return enginePackage{}, fmt.Errorf("tvbox: 安卓源引擎下载信息有误：%w", err)
	}
	p, ok := m.Packages[platform]
	if !ok && platform == "windows-arm64" {
		// Windows 11 ARM64 runs x64 Java through Prism when no native
		// windows-arm64 engine archive is published yet.
		p, ok = m.Packages["windows-amd64"]
	}
	if !ok && strings.HasPrefix(platform, "linux-") {
		// Linux hosts (including the container image with Eclipse Temurin JRE 21)
		// run the platform-independent JRE-less JVM package when no arch-specific
		// Linux archive is listed.
		p, ok = m.Packages["jvm"]
	}
	if !ok {
		return enginePackage{}, fmt.Errorf("tvbox: 暂时没有适用于 %s 的安卓源引擎安装包", platform)
	}
	u, err := url.Parse(p.URL)
	if err != nil || !isHTTP(p.URL) || u.Hostname() == "" || u.User != nil {
		return enginePackage{}, errors.New("tvbox: 安卓源引擎下载地址无效")
	}
	if sum, err := hex.DecodeString(p.SHA256); err != nil || len(sum) != sha256.Size {
		return enginePackage{}, errors.New("tvbox: 安卓源引擎下载校验值无效")
	}
	p.Version = strings.TrimSpace(m.Version)
	return p, nil
}

// InstallCompanion installs a standalone companion archive from a local zip or
// HTTP(S) URL into the configured engine dir (default ProfileDir/engine). An
// empty source installs the official package for this platform, checked
// against its SHA-256.
func (c *Client) InstallCompanion(ctx context.Context, source string, onProgress func(done, total int64)) (CompanionStatus, error) {
	m := c.companion()
	m.mu.Lock()
	target := m.resolvedDirLocked()
	m.mu.Unlock()
	if target == "" {
		return c.CompanionStatus(), errors.New("tvbox: 没有可用的 T3 引擎安装目录")
	}
	source = strings.TrimSpace(source)
	wantSum := ""
	if source == "" {
		p, err := c.officialEngine(ctx)
		if err != nil {
			return c.CompanionStatus(), err
		}
		source, wantSum = p.URL, strings.ToLower(p.SHA256)
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return c.CompanionStatus(), err
	}

	zipPath := localPath(source)
	if isHTTP(source) {
		f, err := os.CreateTemp(parent, ".engine-download-*.zip")
		if err != nil {
			return c.CompanionStatus(), err
		}
		zipPath = f.Name()
		defer os.Remove(zipPath)
		sum := sha256.New()
		err = c.downloadTo(ctx, source, io.MultiWriter(f, sum), onProgress)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil && wantSum != "" && hex.EncodeToString(sum.Sum(nil)) != wantSum {
			err = errors.New("tvbox: 安卓源引擎安装包下载不完整，请重试")
		}
		if err != nil {
			return c.CompanionStatus(), err
		}
	}

	staging, err := os.MkdirTemp(parent, ".engine-install-")
	if err != nil {
		return c.CompanionStatus(), err
	}
	defer os.RemoveAll(staging)
	if err := unpackEngine(zipPath, staging); err != nil {
		return c.CompanionStatus(), err
	}
	if err := validateEngine(staging); err != nil {
		return c.CompanionStatus(), err
	}
	if err := ctx.Err(); err != nil {
		return c.CompanionStatus(), err
	}

	m.mu.Lock()
	if m.installing != nil || m.resolvedDirLocked() != target {
		m.mu.Unlock()
		return c.CompanionStatus(), errors.New("tvbox: 引擎正在安装或安装目录已更改，请重试")
	}
	m.installing = make(chan struct{})
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		close(m.installing)
		m.installing = nil
		m.mu.Unlock()
	}()

	if err := c.StopCompanion(); err != nil {
		return c.CompanionStatus(), err
	}
	old := ""
	if _, err := os.Stat(target); err == nil {
		old = target + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		var rerr error
		for i := range 6 {
			if rerr = os.Rename(target, old); rerr == nil {
				break
			}
			if i < 5 {
				time.Sleep(150 * time.Millisecond)
			}
		}
		if rerr != nil {
			return c.CompanionStatus(), fmt.Errorf("tvbox: 无法替换旧引擎目录：%w", rerr)
		}
	}
	if err := os.Rename(staging, target); err != nil {
		if old != "" {
			if restoreErr := os.Rename(old, target); restoreErr != nil {
				return c.CompanionStatus(), fmt.Errorf("tvbox: 无法写入引擎目录：%w；旧引擎保留在 %s，恢复失败：%v", err, old, restoreErr)
			}
		}
		return c.CompanionStatus(), fmt.Errorf("tvbox: 无法写入引擎目录：%w", err)
	}
	if old != "" {
		_ = os.RemoveAll(old)
	}

	m.mu.Lock()
	m.detectLocked()
	st := m.status
	m.mu.Unlock()
	if !st.Installed {
		return st, fmt.Errorf("tvbox: 安装后未在 %s 找到 %s", st.EngineDir, companionJar)
	}
	return st, nil
}

func (c *Client) downloadTo(ctx context.Context, src string, w io.Writer, onProgress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return fmt.Errorf("tvbox: 下载地址无效：%w", err)
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	resp, err := (&http.Client{Transport: netproxy.WithReleaseMirror(c.tr)}).Do(req)
	if err != nil {
		return fmt.Errorf("tvbox: 下载 T3 引擎失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("tvbox: 下载 T3 引擎失败：%w", newStatusError(resp, req))
	}
	total := resp.ContentLength
	if total > maxCompanionZipBytes {
		return fmt.Errorf("tvbox: 引擎安装包超过 %d 字节", int64(maxCompanionZipBytes))
	}
	var done int64
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			if done += int64(n); done > maxCompanionZipBytes {
				return fmt.Errorf("tvbox: 引擎安装包超过 %d 字节", int64(maxCompanionZipBytes))
			}
			if onProgress != nil {
				onProgress(done, total)
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return fmt.Errorf("tvbox: 下载 T3 引擎中断：%w", rerr)
		}
	}
}

// unpackEngine extracts zipPath into dst, rejecting entries that escape dst,
// skipping symlinks, and dropping a single shared top-level folder that holds
// companion-service.jar.
func unpackEngine(zipPath, dst string) error {
	fi, err := os.Stat(zipPath)
	if err != nil {
		return fmt.Errorf("tvbox: 无法读取引擎安装包：%w", err)
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxCompanionZipBytes {
		return errors.New("tvbox: 请选择不超过 1 GB 的引擎 ZIP 安装包")
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("tvbox: 无法打开引擎安装包：%w", err)
	}
	defer zr.Close()

	names := make([]string, len(zr.File))
	for i, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		if name == "" || strings.HasPrefix(name, "/") || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
			return fmt.Errorf("tvbox: 安装包包含非法路径 %q", f.Name)
		}
		for _, part := range strings.Split(name, "/") {
			if part == ".." {
				return fmt.Errorf("tvbox: 安装包包含非法路径 %q", f.Name)
			}
		}
		names[i] = path.Clean(name)
	}
	prefix := sharedTopDir(names)

	var written int64
	for i, f := range zr.File {
		name := strings.TrimPrefix(names[i], prefix)
		if name == "" || name == "." || f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		localName, err := filepath.Localize(name)
		if err != nil {
			return fmt.Errorf("tvbox: 安装包包含非法路径 %q", f.Name)
		}
		out := filepath.Join(dst, localName)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		n, err := extractFile(f, out, maxCompanionUnpacked-written)
		if err != nil {
			return err
		}
		written += n
	}
	return nil
}

// validateEngine checks the launcher JAR and any bundled JVM before stopping
// or replacing the existing engine. Archives can also rely on a system JRE.
func validateEngine(dir string) error {
	jar, err := zip.OpenReader(filepath.Join(dir, companionJar))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("tvbox: 安装包里没有 %s", companionJar)
	}
	if err != nil {
		return fmt.Errorf("tvbox: %s 不是有效的 JAR：%w", companionJar, err)
	}
	defer jar.Close()
	manifest, err := jar.Open("META-INF/MANIFEST.MF")
	if err != nil {
		return fmt.Errorf("tvbox: %s 缺少启动清单", companionJar)
	}
	defer manifest.Close()
	var mainClass string
	scan := bufio.NewScanner(io.LimitReader(manifest, 64<<10))
	for scan.Scan() && scan.Text() != "" {
		if value, ok := strings.CutPrefix(scan.Text(), "Main-Class: "); ok {
			mainClass = strings.TrimSpace(value)
			break
		}
	}
	entry, err := jar.Open(strings.ReplaceAll(mainClass, ".", "/") + ".class")
	if mainClass == "" || err != nil {
		return fmt.Errorf("tvbox: %s 缺少启动类", companionJar)
	}
	entry.Close()
	for _, subdir := range []string{"jre", "runtime"} {
		for _, exe := range []string{"java", "java.exe"} {
			bin := filepath.Join(dir, subdir, "bin", exe)
			if _, err := os.Stat(bin); errors.Is(err, os.ErrNotExist) {
				continue
			}
			if !engineJavaMatchesPlatform(bin, exe) {
				return fmt.Errorf("tvbox: 安装包自带的 Java 无法在 %s-%s 上运行，请下载适用于本机的安装包", runtime.GOOS, runtime.GOARCH)
			}
		}
	}
	return nil
}

func engineJavaMatchesPlatform(bin, name string) bool {
	return engineJavaMatches(bin, name, runtime.GOOS, runtime.GOARCH)
}

func engineJavaMatches(bin, name, goos, goarch string) bool {
	if goos == "windows" {
		if fi, err := os.Stat(bin); err != nil || fi.IsDir() {
			return false
		}
	} else if !isExecutable(bin) {
		return false
	}
	switch goos {
	case "darwin":
		if name != "java" {
			return false
		}
		cpu := macho.CpuArm64
		if goarch == "amd64" {
			cpu = macho.CpuAmd64
		}
		if f, err := macho.Open(bin); err == nil {
			defer f.Close()
			return f.Cpu == cpu
		}
		if f, err := macho.OpenFat(bin); err == nil {
			defer f.Close()
			for _, arch := range f.Arches {
				if arch.Cpu == cpu {
					return true
				}
			}
		}
		return false
	case "windows":
		if name != "java.exe" {
			return false
		}
		f, err := pe.Open(bin)
		if err != nil {
			return false
		}
		defer f.Close()
		return (goarch == "amd64" && f.Machine == pe.IMAGE_FILE_MACHINE_AMD64) ||
			(goarch == "arm64" && (f.Machine == pe.IMAGE_FILE_MACHINE_ARM64 || f.Machine == pe.IMAGE_FILE_MACHINE_AMD64))
	case "linux":
		if name != "java" {
			return false
		}
		f, err := elf.Open(bin)
		if err != nil {
			return false
		}
		defer f.Close()
		switch goarch {
		case "amd64":
			return f.Machine == elf.EM_X86_64
		case "arm64":
			return f.Machine == elf.EM_AARCH64
		default:
			return true
		}
	default:
		return name == "java"
	}
}

// sharedTopDir returns "dir/" when every entry lives under one top-level dir
// that directly holds companion-service.jar.
func sharedTopDir(names []string) string {
	top := ""
	for _, n := range names {
		first, _, _ := strings.Cut(n, "/")
		if top == "" {
			top = first
		} else if first != top {
			return ""
		}
	}
	if top == "" {
		return ""
	}
	for _, n := range names {
		if n == top+"/"+companionJar {
			return top + "/"
		}
	}
	return ""
}

func extractFile(f *zip.File, out string, budget int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("tvbox: 解压 %s 失败：%w", f.Name, err)
	}
	defer rc.Close()
	mode := f.Mode().Perm() | 0o600
	w, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(w, io.LimitReader(rc, budget+1))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return n, fmt.Errorf("tvbox: 解压 %s 失败：%w", f.Name, err)
	}
	if n > budget {
		return n, errors.New("tvbox: 引擎安装包解压后过大")
	}
	return n, nil
}

// ---------------------------------------------------------------- UI bridge

// CompanionUIService exposes the companion's Android dialog/toast bridge
// (/ui/events and /ui/input) used by T3 spiders for QR-code login dialogs.
type CompanionUIService interface {
	CompanionUIEvents(ctx context.Context, after int64, waitMs int) (*CompanionUIEventsResp, error)
	SendCompanionUIInput(ctx context.Context, payload map[string]any) error
	SpiderAction(ctx context.Context, site Site, action string) (string, error)
}

type CompanionUIEventsResp struct {
	Cursor int64              `json:"cursor"`
	Reset  bool               `json:"reset"`
	Events []CompanionUIEvent `json:"events"`
}

type CompanionUIEvent struct {
	Type   string             `json:"type"` // "show", "update", "dismiss", "toast", "openUri", "clipboard"
	Seq    int64              `json:"seq"`
	ID     int                `json:"id"`
	Text   string             `json:"text"`
	URI    string             `json:"uri"`
	Dialog *CompanionUIDialog `json:"dialog"`
}

type CompanionUIDialog struct {
	ID         int                 `json:"id"`
	Title      string              `json:"title"`
	Message    string              `json:"message"`
	Cancelable bool                `json:"cancelable"`
	Buttons    []CompanionUIButton `json:"buttons"`
	List       *CompanionUIList    `json:"list"`
	Content    *CompanionUINode    `json:"content"`
}

type CompanionUIButton struct {
	Which   int    `json:"which"`
	Text    string `json:"text"`
	Enabled bool   `json:"enabled"`
}

type CompanionUIList struct {
	Mode         string   `json:"mode"`
	Items        []string `json:"items"`
	Checked      int      `json:"checked"`
	CheckedMulti []bool   `json:"-"`
}

func (l *CompanionUIList) UnmarshalJSON(data []byte) error {
	var raw struct {
		Mode    string          `json:"mode"`
		Items   []string        `json:"items"`
		Checked json.RawMessage `json:"checked"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	l.Mode = raw.Mode
	l.Items = raw.Items
	l.Checked = 0
	l.CheckedMulti = nil
	if len(raw.Checked) > 0 {
		var idx int
		if json.Unmarshal(raw.Checked, &idx) == nil {
			l.Checked = idx
		} else {
			var multi []bool
			if json.Unmarshal(raw.Checked, &multi) == nil {
				l.CheckedMulti = multi
			}
		}
	}
	return nil
}

type CompanionUINode struct {
	ID            int                `json:"id"`
	Kind          string             `json:"kind"` // "group", "grid", "text", "button", "image", "input", "check", "radio", "switch", "select", "progress"
	Axis          string             `json:"axis"` // "h" or "v"
	Scroll        bool               `json:"scroll"`
	Text          string             `json:"text"`
	Hint          string             `json:"hint"`
	Bold          bool               `json:"bold"`
	Password      bool               `json:"password"`
	Multiline     bool               `json:"multiline"`
	PNG           string             `json:"png"`
	Width         int                `json:"width"`
	Height        int                `json:"height"`
	Enabled       bool               `json:"enabled"`
	Clickable     bool               `json:"clickable"`
	Checked       bool               `json:"checked"`
	Options       []string           `json:"options"`
	Selected      int                `json:"selected"`
	Columns       int                `json:"columns"`
	Indeterminate bool               `json:"indeterminate"`
	Max           int                `json:"max"`
	Value         int                `json:"value"`
	Children      []*CompanionUINode `json:"children"`
}

// SpiderActionOption is one selectable menu entry inside a FongMi / OK
// Spider.action() JSON response.
type SpiderActionOption struct {
	Name   string `json:"name"`
	Action string `json:"action"`
}

// SpiderActionInput is one input field inside a FongMi / OK multiInput
// Spider.action() JSON response.
type SpiderActionInput struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Value string `json:"value"`
	Tip   string `json:"tip"`
}

// SpiderActionPayload is the structured JSON payload returned by FongMi / OK /
// CatVod spiders from Spider.action() when they do not use Android UiBridge
// dialogs directly.
type SpiderActionPayload struct {
	ActionID string               `json:"actionId"`
	ID       string               `json:"id"`
	Type     string               `json:"type"` // "input", "edit", "msg", "menu", "multiInput", "help"
	Title    string               `json:"title"`
	Msg      string               `json:"msg"`
	Tip      string               `json:"tip"`
	Value    string               `json:"value"`
	ImageURL string               `json:"imageUrl"`
	QRCode   string               `json:"qrcode"`
	Option   []SpiderActionOption `json:"option"`
	Items    []SpiderActionInput  `json:"item"`
}

// Interactive reports whether the payload requires a dialog instead of a toast.
func (p *SpiderActionPayload) Interactive() bool {
	if p == nil {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(p.Type))
	return len(p.Option) > 0 || len(p.Items) > 0 ||
		t == "input" || t == "edit" || t == "multiinput" || t == "menu" ||
		strings.TrimSpace(p.ImageURL) != "" || strings.TrimSpace(p.QRCode) != ""
}

// ParseSpiderActionPayload decodes a FongMi / OK Spider.action() JSON object.
// It returns (nil, false) for plain text or empty JSON objects.
func ParseSpiderActionPayload(raw string) (*SpiderActionPayload, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '{' {
		return nil, false
	}
	var p SpiderActionPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, false
	}
	if p.ActionID == "" && p.ID == "" && p.Type == "" && p.Title == "" &&
		p.Msg == "" && p.Tip == "" && p.ImageURL == "" && p.QRCode == "" &&
		len(p.Option) == 0 && len(p.Items) == 0 {
		return nil, false
	}
	return &p, true
}

func (c *Client) companionPanProxyBases() []string {
	if base := strings.TrimRight(strings.TrimSpace(c.panProxyBase), "/"); base != "" {
		return []string{base}
	}
	m := c.companion()
	m.mu.Lock()
	ext := m.externalURL
	m.mu.Unlock()
	if ext == "" {
		return []string{"http://127.0.0.1:9978"}
	}
	u, err := url.Parse(ext)
	if err != nil || u.Hostname() == "" || isLoopbackHost(u.Hostname()) {
		return []string{"http://127.0.0.1:9978"}
	}
	var bases []string
	if u9978, err := url.Parse("http://127.0.0.1:9978"); err == nil {
		if rel := m.relayURL(u9978); rel != nil {
			bases = append(bases, strings.TrimRight(rel.String(), "/"))
		}
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "http"
	}
	direct := fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(u.Hostname(), "9978"))
	if len(bases) == 0 || bases[0] != direct {
		bases = append(bases, direct)
	}
	return bases
}

// CompanionPanConfigURL returns the active companion's port-9978 web config
// center URL, resolving external LAN/paired companion hosts instead of blindly
// using 127.0.0.1.
func (c *Client) CompanionPanConfigURL() string {
	bases := c.companionPanProxyBases()
	if len(bases) == 0 {
		return "http://127.0.0.1:9978/proxy?do=pan&action=config"
	}
	// When an external companion has a sub-path (paired desktop relay), prefer
	// its _loopback/9978 relay URL; for a bare LAN/Docker host URL (no path),
	// prefer direct host:9978 so embedded WebViews and browsers reach it directly.
	if len(bases) > 1 {
		m := c.companion()
		m.mu.Lock()
		ext := m.externalURL
		m.mu.Unlock()
		if u, err := url.Parse(ext); err == nil && (u.Path == "" || u.Path == "/") {
			return bases[1] + "/proxy?do=pan&action=config"
		}
	}
	return bases[0] + "/proxy?do=pan&action=config"
}

func (m *companion) runningBase() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.externalURL != "" {
		return m.externalURL
	}
	if m.proc != nil && m.proc.baseURL != "" {
		select {
		case <-m.proc.done:
		default:
			return m.proc.baseURL
		}
	}
	return ""
}

// CompanionUIEvents long-polls /ui/events on an already-running companion.
// If the companion is not running yet, it returns (nil, nil) without starting it.
func (c *Client) CompanionUIEvents(ctx context.Context, after int64, waitMs int) (*CompanionUIEventsResp, error) {
	base := c.companion().runningBase()
	if base == "" {
		return nil, nil
	}
	if waitMs <= 0 {
		waitMs = 10000
	}
	target := fmt.Sprintf("%s/ui/events?after=%d&waitMs=%d", base, after, waitMs)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.companionHTTP().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, newStatusError(resp, req)
	}
	var out CompanionUIEventsResp
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SendCompanionUIInput delivers a user click/selection/cancel event to /ui/input.
func (c *Client) SendCompanionUIInput(ctx context.Context, payload map[string]any) error {
	base := c.companion().runningBase()
	if base == "" {
		return errors.New("tvbox: T3 引擎未运行")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.companionPost(ctx, base+"/ui/input", body)
	return err
}

// SpiderAction invokes a T3 spider's action() method (used by netdisk config
// centers such as MDrive's "LoginShow" / "quarkClean" cards).
func (c *Client) SpiderAction(ctx context.Context, site Site, action string) (string, error) {
	data, err := c.spiderCall(ctx, site, "action", map[string]string{"action": action})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

var _ CompanionUIService = (*Client)(nil)
