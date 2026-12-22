package netproxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// releaseHost and releasePath name MyDouyin's release files. The host itself
// only redirects them to GitHub Releases (docs/_redirects), and a redirect
// target gets no fallback, so GET requests for verified release files skip it
// and walk an ordered mirror chain (#87, #446, #1317):
//
//  1. MYDOUYIN_RELEASE_BASE, when set
//  2. Optional extra mirrors from MYDOUYIN_RELEASE_MIRRORS (comma-separated base URLs)
//  3. Direct GitHub Releases (https://github.com/<repo>/releases/...)
//  4. Mainland-China reachable GitHub release proxy mirrors prefixing the exact
//     GitHub release URL (only for release assets/manifests verified by MyGo
//     Ed25519 signature or SHA-256 checksum).
const (
	releaseHost           = "mydouyin.pages.dev"
	legacyReleaseHost     = "dl.imclawd.tech"
	releasePath           = "/mydouyin/"
	envReleaseBase        = "MYDOUYIN_RELEASE_BASE"
	envReleaseMirrors     = "MYDOUYIN_RELEASE_MIRRORS"
	manifestHeaderTimeout = 4 * time.Second
	assetHeaderTimeout    = 8 * time.Second
	mirrorCooldown        = 2 * time.Minute
	stickyMirrorTTL       = 10 * time.Minute
)

func isReleaseHost(host string) bool {
	return host == releaseHost || host == legacyReleaseHost
}

// defaultGitHubProxyMirrors are mainland-China reachable reverse proxies for
// GitHub Releases. Callers verify every downloaded release file via Ed25519
// signature or SHA-256 checksum, so the transport mirror is untrusted.
// wget.la runs on a non-Cloudflare mainland OpenResty node so a Cloudflare-wide
// outage or ISP block still leaves a working no-proxy upgrade route.
var defaultGitHubProxyMirrors = []string{
	"https://wget.la/",
	"https://gh-proxy.org/",
	"https://gh-proxy.com/",
	"https://hk.gh-proxy.org/",
}

// releaseMirrors maps a file name prefix to the GitHub repository and release
// tag (empty means releases/latest) that carries the same file. Specific
// mobile prefixes must appear before the generic "mydouyin-" desktop prefix so
// mobile releases (--latest=false) never collide with desktop's releases/latest.
var releaseMirrors = []struct {
	prefix, repo, tag string
	exact             bool
}{
	{"mobile-latest.json", "margbug01/MyDouyin", "mobile-latest", true},
	{"mydouyin-tv-", "margbug01/MyDouyin", "mobile-latest", false},
	{"mydouyin-ios-", "margbug01/MyDouyin", "mobile-latest", false},
	{"companion-latest.json", "margbug01/MyDouyin", "", true},
	{"update-", "margbug01/MyDouyin", "", false},
	{"mydouyin-", "margbug01/MyDouyin", "", false},
	{"SHA256SUMS", "margbug01/MyDouyin", "", false}, // the TV's legacy update check (#304)
	{"tvbox-engine", "margbug01/xiugou-tv", "", false},
}

// MirrorAttempt records one failed mirror try during a release fetch.
type MirrorAttempt struct {
	Mirror     string
	StatusCode int
	Err        error
}

// MirrorError is returned when every mirror in the release chain fails.
type MirrorError struct {
	Name     string
	Attempts []MirrorAttempt
}

func (e *MirrorError) Error() string {
	if e == nil || len(e.Attempts) == 0 {
		return "all release mirrors failed"
	}
	parts := make([]string, 0, len(e.Attempts))
	for _, a := range e.Attempts {
		switch {
		case a.Err != nil:
			parts = append(parts, fmt.Sprintf("%s: %v", a.Mirror, a.Err))
		case a.StatusCode > 0:
			parts = append(parts, fmt.Sprintf("%s: HTTP %d", a.Mirror, a.StatusCode))
		default:
			parts = append(parts, a.Mirror+": failed")
		}
	}
	return fmt.Sprintf("all %d release mirrors failed for %s (%s)", len(e.Attempts), e.Name, strings.Join(parts, "; "))
}

func (e *MirrorError) Unwrap() error {
	if e == nil {
		return nil
	}
	for i := len(e.Attempts) - 1; i >= 0; i-- {
		if e.Attempts[i].Err != nil {
			return e.Attempts[i].Err
		}
	}
	return nil
}

// AllNetworkErrors reports whether every attempted mirror failed with a
// transport error or 5xx status (no mirror returned a 4xx HTTP response).
func (e *MirrorError) AllNetworkErrors() bool {
	if e == nil || len(e.Attempts) == 0 {
		return false
	}
	for _, a := range e.Attempts {
		if a.Err == nil && a.StatusCode > 0 && a.StatusCode < http.StatusInternalServerError {
			return false
		}
	}
	return true
}

func (e *MirrorError) shortReason() string {
	var timeouts, netErrs, serverErrs int
	for _, a := range e.Attempts {
		if a.Err != nil {
			if isTimeoutError(a.Err) {
				timeouts++
			} else {
				netErrs++
			}
		} else if a.StatusCode >= http.StatusInternalServerError {
			serverErrs++
		}
	}
	switch {
	case timeouts > 0 && netErrs == 0 && serverErrs == 0:
		return "网络超时"
	case timeouts > 0 && netErrs > 0:
		return "连接超时或被拒"
	case netErrs > 0:
		return "网络连接失败"
	case serverErrs > 0:
		return "镜像服务暂不可用"
	default:
		return ""
	}
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded")
}

// IsAllMirrorsUnreachable reports whether err indicates that every mirror in
// the release chain failed with a transport/5xx error (not a 404).
func IsAllMirrorsUnreachable(err error) bool {
	var me *MirrorError
	return errors.As(err, &me) && me.AllNetworkErrors()
}

// FormatReleaseError turns a release-mirror exhaustion error into a concise,
// user-facing Chinese message while leaving non-mirror errors untouched.
func FormatReleaseError(err error) string {
	if err == nil {
		return ""
	}
	var me *MirrorError
	if !errors.As(err, &me) {
		return err.Error()
	}
	reason := me.shortReason()
	if reason == "" {
		return "所有更新源均不可达，请检查网络或配置代理后重试"
	}
	return "所有更新源均不可达（" + reason + "），请检查网络或配置代理后重试"
}

// ReleaseBaseURLs returns candidate URLs for an arbitrary release-bucket file
// (such as signed hg-playback.json) honoring MYDOUYIN_RELEASE_BASE and
// MYDOUYIN_RELEASE_MIRRORS without falling back to GitHub Releases.
func ReleaseBaseURLs(defaultURL string) []string {
	u, err := url.Parse(strings.TrimSpace(defaultURL))
	if err != nil || !isReleaseHost(u.Host) || !strings.HasPrefix(u.Path, releasePath) {
		if strings.TrimSpace(defaultURL) == "" {
			return nil
		}
		return []string{strings.TrimSpace(defaultURL)}
	}
	name := strings.TrimPrefix(u.Path, releasePath)
	if name == "" {
		return []string{u.String()}
	}
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		if raw == "" || seen[raw] {
			return
		}
		seen[raw] = true
		out = append(out, raw)
	}
	if base, ok := parseReleaseBase(os.Getenv(envReleaseBase)); ok {
		add(joinReleaseBase(base, name, u.RawQuery).String())
	} else {
		pu := *u
		pu.Host = releaseHost
		add(pu.String())
	}
	for _, base := range parseReleaseMirrors(os.Getenv(envReleaseMirrors)) {
		add(joinReleaseBase(base, name, u.RawQuery).String())
	}
	return out
}

// WithReleaseMirror wraps rt so GET requests for known release files walk an
// ordered, sticky, timeout-bounded mirror chain (env base -> env mirrors ->
// direct GitHub Releases -> mainland-China GitHub release proxy mirrors).
func WithReleaseMirror(rt http.RoundTripper) http.RoundTripper {
	return &releaseMirror{
		rt:        rt,
		skipUntil: make(map[string]time.Time),
		now:       time.Now,
	}
}

type mirrorCandidate struct {
	id             string
	label          string
	url            *url.URL
	isDirectGitHub bool
	isGitHubProxy  bool
}

type releaseMirror struct {
	rt          http.RoundTripper
	mu          sync.Mutex
	skipUntil   map[string]time.Time
	stickyID    string
	stickyUntil time.Time
	now         func() time.Time
}

func (m *releaseMirror) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.Context().Err() != nil {
		return m.rt.RoundTrip(req)
	}
	name, all := releaseMirrorCandidates(req.URL)
	if len(all) == 0 {
		return m.rt.RoundTrip(req)
	}
	noCache := isMutableReleaseManifest(req.URL)
	cands := m.orderCandidates(all, m.now())

	var (
		attempts          []MirrorAttempt
		skipGitHubProxies bool
	)
	for i, cand := range cands {
		if skipGitHubProxies && cand.isGitHubProxy {
			continue
		}
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}

		remaining := countRemaining(cands[i:], skipGitHubProxies)
		timeout := attemptTimeout(req.Context(), noCache, remaining)
		if timeout <= 0 {
			if err := req.Context().Err(); err != nil {
				return nil, err
			}
			timeout = time.Millisecond
		}

		attemptCtx, cancelAttempt := context.WithCancel(req.Context())
		var timedOut atomic.Bool
		timer := time.AfterFunc(timeout, func() {
			timedOut.Store(true)
			cancelAttempt()
		})
		attemptReq := req.Clone(attemptCtx)
		attemptReq.URL = cand.url
		attemptReq.Host = ""
		if noCache {
			setNoCacheHeaders(attemptReq)
		}

		resp, err := m.rt.RoundTrip(attemptReq)
		timer.Stop()

		if err == nil && attemptCtx.Err() == nil && resp.StatusCode < http.StatusBadRequest {
			m.markSuccess(cand.id, m.now())
			resp.Body = cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancelAttempt}
			return resp, nil
		}

		// Canonical GitHub release returned 404: GitHub proxy mirrors proxy the
		// exact same URL, so skip them instead of wasting extra round-trips.
		if err == nil && attemptCtx.Err() == nil && cand.isDirectGitHub && resp.StatusCode == http.StatusNotFound {
			skipGitHubProxies = true
			if countRemaining(cands[i+1:], true) == 0 {
				resp.Body = cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancelAttempt}
				return resp, nil
			}
		}

		// On the last mirror, return a genuine 4xx response directly rather than
		// wrapping it as a mirror transport failure.
		if err == nil && attemptCtx.Err() == nil && resp.StatusCode < http.StatusInternalServerError && countRemaining(cands[i+1:], skipGitHubProxies) == 0 {
			resp.Body = cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancelAttempt}
			return resp, nil
		}

		cancelAttempt()

		if req.Context().Err() != nil {
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			if len(attempts) > 0 {
				attempts = append(attempts, MirrorAttempt{Mirror: cand.label, Err: req.Context().Err()})
				return nil, &MirrorError{Name: name, Attempts: attempts}
			}
			return resp, err
		}

		if err != nil {
			if timedOut.Load() && errors.Is(err, context.Canceled) {
				err = context.DeadlineExceeded
			}
			m.markFailed(cand.id, m.now())
			attempts = append(attempts, MirrorAttempt{Mirror: cand.label, Err: err})
		} else {
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			status := 0
			if resp != nil {
				status = resp.StatusCode
			}
			if status >= http.StatusInternalServerError {
				m.markFailed(cand.id, m.now())
			}
			attempts = append(attempts, MirrorAttempt{Mirror: cand.label, StatusCode: status})
		}
	}

	return nil, &MirrorError{Name: name, Attempts: attempts}
}

func countRemaining(cands []mirrorCandidate, skipGitHubProxies bool) int {
	n := 0
	for _, c := range cands {
		if skipGitHubProxies && c.isGitHubProxy {
			continue
		}
		n++
	}
	return n
}

func attemptTimeout(ctx context.Context, noCache bool, remaining int) time.Duration {
	base := assetHeaderTimeout
	if noCache {
		base = manifestHeaderTimeout
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return base
	}
	rem := time.Until(deadline)
	if rem <= 0 {
		return 0
	}
	if remaining <= 1 {
		return rem
	}
	if share := rem / time.Duration(remaining); share < base {
		return share
	}
	return base
}

func (m *releaseMirror) orderCandidates(all []mirrorCandidate, now time.Time) []mirrorCandidate {
	m.mu.Lock()
	defer m.mu.Unlock()

	active := make([]mirrorCandidate, 0, len(all))
	for _, c := range all {
		if until, ok := m.skipUntil[c.id]; !ok || !now.Before(until) {
			active = append(active, c)
		}
	}
	if len(active) == 0 {
		// Every mirror is on cooldown (e.g. device was offline and is retrying).
		// Probe the canonical chain fresh so recovery works immediately.
		active = append(active, all...)
	}
	if m.stickyID != "" && now.Before(m.stickyUntil) {
		for i, c := range active {
			if c.id == m.stickyID {
				if i > 0 {
					copy(active[1:i+1], active[0:i])
					active[0] = c
				}
				break
			}
		}
	}
	return active
}

func (m *releaseMirror) markSuccess(id string, now time.Time) {
	m.mu.Lock()
	delete(m.skipUntil, id)
	m.stickyID = id
	m.stickyUntil = now.Add(stickyMirrorTTL)
	m.mu.Unlock()
}

func (m *releaseMirror) markFailed(id string, now time.Time) {
	m.mu.Lock()
	m.skipUntil[id] = now.Add(mirrorCooldown)
	if m.stickyID == id {
		m.stickyID = ""
		m.stickyUntil = time.Time{}
	}
	m.mu.Unlock()
}

func releaseMirrorCandidates(u *url.URL) (string, []mirrorCandidate) {
	gh := githubMirror(u)
	if gh == nil {
		return "", nil
	}
	name := strings.TrimPrefix(u.Path, releasePath)
	ghCopy := *gh
	ghCopy.RawQuery = u.RawQuery

	var (
		cands []mirrorCandidate
		seen  = map[string]bool{}
	)
	add := func(c mirrorCandidate) {
		key := c.url.String()
		if seen[key] {
			return
		}
		seen[key] = true
		cands = append(cands, c)
	}

	// 1. MYDOUYIN_RELEASE_BASE
	if base, ok := parseReleaseBase(os.Getenv(envReleaseBase)); ok {
		pu := joinReleaseBase(base, name, u.RawQuery)
		add(mirrorCandidate{id: "primary", label: pu.Host, url: pu})
	}

	// 2. Optional extra mirrors via MYDOUYIN_RELEASE_MIRRORS
	for _, base := range parseReleaseMirrors(os.Getenv(envReleaseMirrors)) {
		eu := joinReleaseBase(base, name, u.RawQuery)
		add(mirrorCandidate{id: "env:" + base.String(), label: eu.Host, url: eu})
	}

	// 3. Direct GitHub Releases
	add(mirrorCandidate{
		id:             "github",
		label:          ghCopy.Host,
		url:            &ghCopy,
		isDirectGitHub: true,
	})

	// 4. Mainland-China reachable GitHub release proxy mirrors
	for _, prefix := range defaultGitHubProxyMirrors {
		pu, ok := buildGitHubProxyURL(prefix, &ghCopy)
		if !ok {
			continue
		}
		add(mirrorCandidate{
			id:            "ghproxy:" + prefix,
			label:         pu.Host,
			url:           pu,
			isGitHubProxy: true,
		})
	}

	return name, cands
}

func parseReleaseBase(raw string) (*url.URL, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	u.RawQuery = ""
	u.Fragment = ""
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u, true
}

func parseReleaseMirrors(raw string) []*url.URL {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []*url.URL
	for _, part := range strings.Split(raw, ",") {
		if u, ok := parseReleaseBase(part); ok {
			out = append(out, u)
		}
	}
	return out
}

func joinReleaseBase(base *url.URL, name, rawQuery string) *url.URL {
	u := *base
	u.Path = base.Path + name
	u.RawQuery = rawQuery
	return &u
}

func buildGitHubProxyURL(prefix string, gh *url.URL) (*url.URL, bool) {
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	u, err := url.Parse(prefix + gh.String())
	if err != nil || u.Host == "" {
		return nil, false
	}
	return u, true
}

func setNoCacheHeaders(req *http.Request) {
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
}

func isMutableReleaseManifest(u *url.URL) bool {
	if !isReleaseHost(u.Host) || !strings.HasPrefix(u.Path, releasePath) {
		return false
	}
	name := strings.TrimPrefix(u.Path, releasePath)
	return name == "SHA256SUMS" ||
		name == "mobile-latest.json" || name == "companion-latest.json" ||
		(strings.HasPrefix(name, "update-") && strings.HasSuffix(name, ".json"))
}

type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b cancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

func githubMirror(u *url.URL) *url.URL {
	if !isReleaseHost(u.Host) || !strings.HasPrefix(u.Path, releasePath) {
		return nil
	}
	name := strings.TrimPrefix(u.Path, releasePath)
	if name == "" || strings.Contains(name, "/") {
		return nil
	}
	for _, m := range releaseMirrors {
		if m.exact {
			if name != m.prefix {
				continue
			}
		} else if !strings.HasPrefix(name, m.prefix) {
			continue
		}
		path := "/" + m.repo + "/releases/latest/download/" + name
		if m.tag != "" {
			path = "/" + m.repo + "/releases/download/" + m.tag + "/" + name
		}
		return &url.URL{Scheme: "https", Host: "github.com", Path: path}
	}
	return nil
}
