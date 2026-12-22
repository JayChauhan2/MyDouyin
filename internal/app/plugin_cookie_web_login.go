package app

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

const (
	pluginCookieWebPollInterval       = 1200 * time.Millisecond
	pluginCookieWebMaxAutoAuthRetries = 3
	pluginClipboardSenseDelay         = 1200 * time.Millisecond
	pluginMaxCookieFileBytes          = 2 << 20 // 2 MiB
)

// Injectable test seams for built-in cookie WebView login, file import, and
// clipboard auto-sense.
var (
	pluginCookieWebViewAvailableFn = mygo.WebViewAvailable
	pluginCookieHasWindowFn        = func(a *app) bool { return a != nil && a.win != nil }
	pluginOpenCookieFileDialogFn   = func(opts mygo.OpenDialogOptions) ([]string, error) { return mygo.Dialog.Open(opts) }
	pluginAuthClipboardReadFn      = func() string {
		if testing.Testing() {
			return ""
		}
		return mygo.Clipboard.ReadText()
	}
)

type pluginCookieAuthTab uint8

const (
	pluginCookieTabWeb pluginCookieAuthTab = iota
	pluginCookieTabImport
)

func pluginCookieAuthTabLabel(tab pluginCookieAuthTab) string {
	switch tab {
	case pluginCookieTabWeb:
		return "内置网页"
	default:
		return "导入凭证"
	}
}

func pluginCookieAuthTabFromLabel(label string) pluginCookieAuthTab {
	switch label {
	case "内置网页":
		return pluginCookieTabWeb
	default:
		return pluginCookieTabImport
	}
}

type pluginCookieWebLogin struct {
	initialized bool
	tab         pluginCookieAuthTab
	relogin     bool
	gen         int
	cancel      context.CancelFunc
	view        *mygo.WebView
	session     *mygo.Session
	popups      []*mygo.Window
	busy        bool
	fileBusy    bool
	status      string
	errText     string
	scanNow     chan struct{}
	wakeNow     chan struct{}

	clipCheckedAt time.Time
	clipRaw       string
	clipCookie    string
	clipSummary   string
	clipDetected  bool
}

// pluginSupportsCookieWebLogin reports whether m is a cookie_auth plugin that
// provides an https loginUrl for built-in in-app login (and is neither a
// QR-login nor a persistent-web-session plugin).
func pluginSupportsCookieWebLogin(m plugin.Manifest) bool {
	if !m.HasCapability(plugin.CapCookieAuth) || m.HasCapability(plugin.CapQRLogin) || m.HasCapability(plugin.CapWebLogin) {
		return false
	}
	raw := strings.TrimSpace(m.Network.LoginURL)
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && strings.EqualFold(u.Scheme, "https") && strings.TrimSpace(u.Host) != ""
}

func (a *app) pluginCanUseCookieWebView() bool {
	return pluginCookieWebViewAvailableFn() && pluginCookieHasWindowFn(a)
}

func (a *app) pluginDefaultCookieAuthTab() pluginCookieAuthTab {
	if a.pluginCanUseCookieWebView() {
		return pluginCookieTabWeb
	}
	return pluginCookieTabImport
}

// pluginCookieWebPageOptions returns the PageOptions used for built-in login
// WebViews and their OAuth popups: genuine Safari UA on macOS (safariUA, no
// Chrome UA override), Firefox ESR on Windows WebView2 (ytVerifyPageOptions),
// and no injected preload scripts so Google/Apple OAuth run in a pristine
// browser context.
func pluginCookieWebPageOptions(opts mygo.PageOptions, goos string) mygo.PageOptions {
	opts.UserAgent = ""
	opts.PreloadScript = ""
	opts.PreloadAllFrames = false
	if goos == "darwin" {
		opts.UserAgentSuffix = safariUA
	}
	return ytVerifyPageOptions(opts, goos)
}

func (p *pluginApp) closeCookieWebLogin() {
	if p == nil {
		return
	}
	st := &p.cookieWeb
	st.gen++
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	for _, w := range st.popups {
		if w != nil && !w.IsDestroyed() {
			w.Close()
		}
	}
	st.popups = nil
	if st.view != nil {
		st.view.Destroy()
		st.view = nil
	}
	st.session = nil
	st.busy = false
	st.status = ""
	st.errText = ""
	st.scanNow = nil
	st.wakeNow = nil
}

func (a *app) pluginOpenCookieWebAuth(p *pluginApp) {
	if p == nil {
		return
	}
	p.authOpen = true
	p.authErr = ""
	p.cookieWeb.relogin = false
	p.cookieWeb.clipCheckedAt = time.Time{}
	p.cookieWeb.clipRaw = ""
	p.cookieWeb.clipCookie = ""
	p.cookieWeb.clipSummary = ""
	p.cookieWeb.clipDetected = false
	p.closeCookieWebLogin()
	p.cookieWeb.tab = a.pluginDefaultCookieAuthTab()
	p.cookieWeb.initialized = true
	a.pluginRefreshAuthFor(p)
}

func (a *app) pluginSwitchCookieAuthTab(p *pluginApp, tab pluginCookieAuthTab) {
	if p == nil {
		return
	}
	if p.cookieWeb.tab == tab {
		if tab == pluginCookieTabWeb && p.cookieWeb.view == nil && p.cookieWeb.status == "" && a.win != nil {
			a.pluginOpenCookieWebLogin(p)
		}
		return
	}
	p.cookieWeb.tab = tab
	p.authErr = ""

	if tab == pluginCookieTabWeb {
		p.cookieWeb.errText = ""
		if p.cookieWeb.view == nil {
			a.pluginOpenCookieWebLogin(p)
		} else if p.cookieWeb.status == "" {
			p.cookieWeb.status = "请在下方页面登录，成功后将自动识别并导入账号"
		}
		return
	}
	p.closeCookieWebLogin()
	p.cookieWeb.clipCheckedAt = time.Time{}
}

func pluginHostMatchesAllowed(host string, allowed []string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, pat := range allowed {
		pat = strings.ToLower(strings.TrimSpace(pat))
		if pat == "" {
			continue
		}
		if strings.HasPrefix(pat, "*.") {
			base := strings.TrimPrefix(pat, "*.")
			if host == base || strings.HasSuffix(host, "."+base) {
				return true
			}
			continue
		}
		if host == pat {
			return true
		}
	}
	return false
}

// pluginCookieWebDomains returns deduplicated root domains whose cookies should
// be cleared before login and read via sessionCookies during login polling.
func pluginCookieWebDomains(m plugin.Manifest) []string {
	var raw []string
	addHost := func(h string) {
		h = strings.ToLower(strings.TrimSpace(h))
		h = strings.TrimPrefix(h, "*.")
		h = strings.TrimPrefix(h, ".")
		if h == "" || strings.ContainsAny(h, " */:\\") {
			return
		}
		if !slices.Contains(raw, h) {
			raw = append(raw, h)
		}
	}
	addURLHost := func(uStr string) {
		u, err := url.Parse(strings.TrimSpace(uStr))
		if err != nil || !strings.EqualFold(u.Scheme, "https") {
			return
		}
		addHost(u.Hostname())
	}

	addURLHost(m.Network.LoginURL)
	addURLHost(m.Network.BaseURL)
	if strings.EqualFold(strings.TrimSpace(m.ID), "twitter") || slices.Contains(raw, "x.com") || slices.Contains(raw, "twitter.com") {
		addHost("x.com")
		addHost("twitter.com")
	}
	for _, h := range m.Open.URLHosts {
		norm := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(h), "*."), "."))
		if norm == "" {
			continue
		}
		if len(m.Network.AllowedHosts) > 0 && !pluginHostMatchesAllowed(norm, m.Network.AllowedHosts) {
			continue
		}
		addHost(norm)
	}

	// Drop subdomains already covered by a parent domain in raw (e.g. mobile.x.com under x.com).
	out := make([]string, 0, len(raw))
	for _, h := range raw {
		covered := false
		for _, other := range raw {
			if other != h && strings.HasSuffix(h, "."+other) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, h)
		}
	}
	return out
}

// pluginRewriteBlockedLoginRedirect blocks non-http(s) navigations inside the
// cookie login WebView so x-web cannot launch external Safari via
// x-safari-https://redirect.x.com/... . When it matches that redirect, it
// returns the equivalent https://x.com/... URL with redirect_after_login=%2F.
func pluginRewriteBlockedLoginRedirect(rawURL string) (rewriteURL string, block bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || strings.EqualFold(trimmed, "about:blank") {
		return "", false
	}
	low := strings.ToLower(trimmed)
	for _, prefix := range []string{"x-safari-https://redirect.x.com", "x-safari-https://x.com"} {
		if low == prefix || strings.HasPrefix(low, prefix+"/") || strings.HasPrefix(low, prefix+"?") {
			rest := trimmed[len(prefix):]
			if rest == "" || strings.HasPrefix(rest, "?") {
				rest = "/" + rest
			}
			u, err := url.Parse("https://x.com" + rest)
			if err != nil {
				return "https://x.com/i/flow/login?redirect_after_login=%2F", true
			}
			q := u.Query()
			if !q.Has("redirect_after_login") {
				q.Set("redirect_after_login", "/")
				u.RawQuery = q.Encode()
			}
			return u.String(), true
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil || (!strings.EqualFold(u.Scheme, "https") && !strings.EqualFold(u.Scheme, "http")) {
		return "", true
	}
	return "", false
}

// pluginAllowCookieLoginPopup permits OAuth / sign-in popups (Google, Apple,
// X/Twitter, and the plugin's own domains) to open in an in-app child window
// sharing the WebView's Session instead of escaping to an external browser.
func pluginAllowCookieLoginPopup(m plugin.Manifest, rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || strings.EqualFold(trimmed, "about:blank") {
		return true
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	allowed := []string{
		"x.com",
		"twitter.com",
		"google.com",
		"googleusercontent.com",
		"gstatic.com",
		"apple.com",
		"icloud.com",
	}
	allowed = append(allowed, pluginCookieWebDomains(m)...)
	for _, dom := range allowed {
		if host == dom || strings.HasSuffix(host, "."+dom) {
			return true
		}
	}
	return false
}

// pluginReadLoginSessionCookies reads cookies for domains from webSess on the
// UI thread via sessionCookies (which uses wholeRead + readMark to flush
// WebKit 26's network process cookie store on macOS 27.2+).
func pluginReadLoginSessionCookies(a *app, webSess *mygo.Session, domains []string) ([]mygo.Cookie, error) {
	if webSess == nil || len(domains) == 0 {
		return nil, nil
	}
	var out []mygo.Cookie
	var firstErr error
	read := func() {
		for _, dom := range domains {
			dom = strings.TrimSpace(dom)
			if dom == "" {
				continue
			}
			list, err := sessionCookies(webSess, dom)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			out = append(out, list...)
		}
	}
	if a != nil && a.win != nil {
		a.call(read)
	} else {
		read()
	}
	return out, firstErr
}

// pluginClearCookieWebSessions removes plugin domain cookies from the dedicated
// cookie-login WebView session (and overseas proxy session if active) on logout.
func (a *app) pluginClearCookieWebSessions(p *pluginApp) {
	if a == nil || p == nil || a.win == nil || !pluginSupportsCookieWebLogin(p.manifest) {
		return
	}
	domains := pluginCookieWebDomains(p.manifest)
	if len(domains) == 0 {
		return
	}
	sessions := []*mygo.Session{mygo.NewSession("plugin-cookie-login-" + p.id)}
	if a.overseas.session != nil {
		sessions = append(sessions, a.overseas.session)
	}
	for _, s := range sessions {
		for _, dom := range domains {
			_ = clearWebCookies(s, dom)
		}
	}
}

// pluginCollectSessionCookies reads cookies across domains, skips expired rows,
// deduplicates by cookie name (earlier domains win), and returns a
// deterministic Cookie header value and fingerprint.
func pluginCollectSessionCookies(listFn func(domain string) ([]mygo.Cookie, error), domains []string, now time.Time) (cookieStr, fingerprint string) {
	if listFn == nil || len(domains) == 0 {
		return "", ""
	}
	byName := map[string]string{}
	for _, dom := range domains {
		items, err := listFn(dom)
		if err != nil {
			continue
		}
		for _, item := range items {
			name := strings.TrimSpace(item.Name)
			val := strings.TrimSpace(item.Value)
			if name == "" || val == "" {
				continue
			}
			if !item.Expires.IsZero() && !now.Before(item.Expires) {
				continue
			}
			if _, exists := byName[name]; !exists {
				byName[name] = val
			}
		}
	}
	if len(byName) == 0 {
		return "", ""
	}
	names := make([]string, 0, len(byName))
	for k := range byName {
		names = append(names, k)
	}
	slices.Sort(names)
	parts := make([]string, 0, len(names))
	for _, k := range names {
		parts = append(parts, k+"="+byName[k])
	}
	joined := strings.Join(parts, "; ")
	return joined, joined
}

type pluginCookieWebPollState struct {
	initialSet           bool
	initialFP            string
	lastRejectedCookieFP string
	lastAuthFailFP       string
	authFailCount        int
}

// snapshot records whatever cookies already exist before a login attempt starts
// so guest cookies (e.g. guest ct0) do not trigger false imports while newly
// arrived session cookies (auth_token + ct0) are caught on the first tick.
func (s *pluginCookieWebPollState) snapshot(listFn func(domain string) ([]mygo.Cookie, error), domains []string, now time.Time) {
	_, fp := pluginCollectSessionCookies(listFn, domains, now)
	s.initialSet = true
	s.initialFP = fp
	s.lastRejectedCookieFP = ""
	s.lastAuthFailFP = ""
	s.authFailCount = 0
}

// step checks the current WebView cookies once. On automatic ticks it skips
// the initial snapshot and any unchanged rejected cookie fingerprint (e.g.
// guest ct0 without auth_token). Once ImportCookie succeeds, transient
// AuthStatus errors are retried up to pluginCookieWebMaxAutoAuthRetries times
// per fingerprint before pausing automatic retries.
func (s *pluginCookieWebPollState) step(
	ctx context.Context,
	inst plugin.Instance,
	listFn func(domain string) ([]mygo.Cookie, error),
	domains []string,
	manual bool,
	now time.Time,
	onVerifying func(),
) (info plugin.AuthInfo, signedIn bool, empty bool, err error) {
	cookieStr, fp := pluginCollectSessionCookies(listFn, domains, now)
	if cookieStr == "" || fp == "" {
		if !s.initialSet {
			s.initialSet = true
			s.initialFP = ""
		}
		return plugin.AuthInfo{}, false, true, nil
	}
	if !s.initialSet {
		s.initialSet = true
		s.initialFP = fp
		if !manual {
			return plugin.AuthInfo{}, false, false, nil
		}
	}
	if !manual {
		if fp == s.initialFP || fp == s.lastRejectedCookieFP {
			return plugin.AuthInfo{}, false, false, nil
		}
		if fp == s.lastAuthFailFP && s.authFailCount >= pluginCookieWebMaxAutoAuthRetries {
			return plugin.AuthInfo{}, false, false, nil
		}
	}
	if onVerifying != nil {
		onVerifying()
	}
	if err := inst.ImportCookie(cookieStr); err != nil {
		s.lastRejectedCookieFP = fp
		return plugin.AuthInfo{}, false, false, err
	}
	s.lastRejectedCookieFP = ""
	sctx, scancel := context.WithTimeout(ctx, 10*time.Second)
	authInfo, statusErr := inst.AuthStatus(sctx)
	scancel()
	if ctx.Err() != nil {
		return plugin.AuthInfo{}, false, false, ctx.Err()
	}
	if statusErr == nil && authInfo.SignedIn && !authInfo.IsGuest {
		s.lastAuthFailFP = ""
		s.authFailCount = 0
		return authInfo, true, false, nil
	}
	if !manual {
		if s.lastAuthFailFP == fp {
			s.authFailCount++
		} else {
			s.lastAuthFailFP = fp
			s.authFailCount = 1
		}
	}
	return authInfo, false, false, statusErr
}

func (a *app) pluginCompleteCookieWebSignIn(p *pluginApp, info plugin.AuthInfo) {
	if p == nil || !p.authOpen {
		return
	}
	label := p.displayLabel()
	p.closeCookieWebLogin()
	p.cookieWeb.relogin = false
	p.cookieWeb.initialized = false
	p.authInfo = info
	p.authChecked = true
	p.authOpen = false
	acct := pluginFirstNonEmpty(info.Nickname, info.UserID)
	if acct != "" {
		a.toast = "已登录" + label + "：" + acct
	} else {
		a.toast = "已登录" + label
	}
	a.pluginReloadAfterAuth(p)
}

func (a *app) pluginOpenCookieWebLogin(p *pluginApp) {
	if p == nil || p.inst == nil {
		return
	}
	p.closeCookieWebLogin()
	st := &p.cookieWeb

	if !pluginCookieWebViewAvailableFn() {
		st.status = "当前环境不支持内置网页登录，请切换至「导入凭证」"
		return
	}
	if a.win == nil {
		st.status = "需要桌面窗口才能打开内置网页登录，请切换至「导入凭证」"
		return
	}

	loginURL := strings.TrimSpace(p.manifest.Network.LoginURL)
	domains := pluginCookieWebDomains(p.manifest)

	var pageOpts mygo.PageOptions
	var webSess *mygo.Session
	if a.overseas.upstream != nil && !p.manifest.DefaultDirect(a.proxyURL) {
		if opts, oerr := a.overseas.pageOptions(); oerr == nil && opts.Session != nil {
			pageOpts = opts
			webSess = opts.Session
		}
	}
	if webSess == nil {
		webSess = mygo.NewSession("plugin-cookie-login-" + p.id)
		pageOpts.Session = webSess
	}
	pageOpts = pluginCookieWebPageOptions(pageOpts, runtime.GOOS)
	bgColor := onOff(pal.dark, "#16181c", "#ffffff")

	// Create at about:blank first so WebKit attaches webSess's WKWebsiteDataStore
	// before any cookie clearing or snapshotting runs.
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		URL:             "about:blank",
		Page:            pageOpts,
		BackgroundColor: bgColor,
	})
	if err != nil {
		st.status = "打开内置网页登录失败，请切换至「导入凭证」"
		st.errText = err.Error()
		return
	}

	st.view = v
	st.session = webSess
	st.status = "请在下方页面登录，成功后将自动识别并导入账号"
	st.errText = ""
	scanCh := make(chan struct{}, 1)
	wakeCh := make(chan struct{}, 1)
	st.scanNow = scanCh
	st.wakeNow = wakeCh
	shouldClear := !p.authInfo.SignedIn || st.relogin

	page := v.Page()
	page.SetAudioMuted(true)

	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	gen := st.gen
	live := func() bool {
		return ctx.Err() == nil && a.pluginAlive(p) && p.cookieWeb.gen == gen && p.authOpen && p.cookieWeb.tab == pluginCookieTabWeb
	}
	post := func(fn func()) {
		a.post(func() {
			if live() {
				fn()
			}
		})
	}

	manifest := p.manifest
	label := p.displayLabel()
	attachNavGuard := func(target *mygo.Page, loadFn func(string)) {
		if target == nil {
			return
		}
		target.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if e == nil || e.URL == "" || e.URL == "about:blank" {
				return
			}
			rewrite, block := pluginRewriteBlockedLoginRedirect(e.URL)
			if !block {
				return
			}
			e.PreventDefault()
			if rewrite != "" && loadFn != nil {
				post(func() { loadFn(rewrite) })
			}
		})
		target.OnDidNavigate(func(string) {
			a.pluginTriggerCookieWebWake(p)
		})
	}

	attachNavGuard(page, func(rewrite string) {
		if p.cookieWeb.view != nil {
			_ = p.cookieWeb.view.Page().LoadURL(rewrite)
		}
	})
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if !pluginAllowCookieLoginPopup(manifest, req.URL) {
			return nil
		}
		pw, ph := req.Width, req.Height
		if pw < 360 || pw > 1200 {
			pw = 520
		}
		if ph < 420 || ph > 1000 {
			ph = 680
		}
		existingWins := mygo.Windows()
		existing := make(map[*mygo.Window]bool, len(existingWins))
		for _, w := range existingWins {
			existing[w] = true
		}
		a.post(func() {
			for _, w := range mygo.Windows() {
				if w == nil || w == a.win || existing[w] {
					continue
				}
				if !live() {
					if !w.IsDestroyed() {
						w.Close()
					}
					continue
				}
				if slices.Contains(p.cookieWeb.popups, w) {
					continue
				}
				p.cookieWeb.popups = append(p.cookieWeb.popups, w)
				child := w
				attachNavGuard(child.Page(), func(rewrite string) {
					if !child.IsDestroyed() && child.Page() != nil {
						_ = child.Page().LoadURL(rewrite)
					}
				})
			}
		})
		return &mygo.WindowOptions{
			Title:           tl("登录" + label),
			Width:           pw,
			Height:          ph,
			Page:            pageOpts,
			BackgroundColor: bgColor,
		}
	})
	page.OnDidFailLoad(func(e *mygo.LoadError) {
		if e == nil || e.URL == "about:blank" || e.Code == -999 {
			return
		}
		desc := e.Description
		post(func() {
			if !p.cookieWeb.busy {
				p.cookieWeb.status = "网页加载失败，请确认网络或代理后重试，或切至「导入凭证」"
				p.cookieWeb.errText = desc
			}
		})
	})

	inst := p.inst
	listFn := func(domain string) ([]mygo.Cookie, error) {
		return pluginReadLoginSessionCookies(a, webSess, []string{domain})
	}

	go func() {
		// Clear only the plugin's own domains (never google.com / apple.com)
		// before LoadURL so initial login cookies never race with cleanup.
		if shouldClear {
			clear := func() {
				for _, dom := range domains {
					_ = clearWebCookies(webSess, dom)
				}
			}
			if a.win != nil {
				a.call(clear)
			} else {
				clear()
			}
		}
		if ctx.Err() != nil {
			return
		}

		// Snapshot baseline cookies before navigating so fast sign-ins are
		// never swallowed as initialFP.
		var poll pluginCookieWebPollState
		poll.snapshot(listFn, domains, time.Now())

		ready := make(chan struct{})
		post(func() {
			p.cookieWeb.status = "请在下方页面登录，成功后将自动识别并导入账号"
			_ = page.LoadURL(loginURL)
			v.Focus()
			close(ready)
		})
		select {
		case <-ctx.Done():
			return
		case <-ready:
		}

		tk := time.NewTicker(pluginCookieWebPollInterval)
		defer tk.Stop()
		for {
			manual := false
			select {
			case <-ctx.Done():
				return
			case <-scanCh:
				manual = true
			case <-wakeCh:
			case <-tk.C:
			}
			info, signedIn, empty, perr := poll.step(ctx, inst, listFn, domains, manual, time.Now(), func() {
				post(func() {
					p.cookieWeb.busy = true
					p.cookieWeb.status = "检测到登录凭证，正在验证账号…"
					p.cookieWeb.errText = ""
				})
			})
			if ctx.Err() != nil {
				return
			}
			if signedIn {
				post(func() {
					a.pluginCompleteCookieWebSignIn(p, info)
				})
				return
			}
			if manual {
				errMsg := ""
				if perr != nil {
					errMsg = strings.TrimPrefix(perr.Error(), "Error: ")
				}
				post(func() {
					p.cookieWeb.busy = false
					if empty {
						p.cookieWeb.status = "尚未检测到登录凭证，请先在下方网页完成登录"
						p.cookieWeb.errText = ""
					} else {
						p.cookieWeb.status = "尚未检测到有效登录状态，请先在下方页面完成登录"
						p.cookieWeb.errText = errMsg
					}
				})
			} else {
				post(func() {
					if p.cookieWeb.busy {
						p.cookieWeb.busy = false
						if p.cookieWeb.tab == pluginCookieTabWeb {
							p.cookieWeb.status = "请在下方页面登录，成功后将自动识别并导入账号"
						}
					}
				})
			}
		}
	}()
}

func (a *app) pluginTriggerCookieWebScan(p *pluginApp) {
	if p == nil || p.cookieWeb.busy || p.cookieWeb.scanNow == nil {
		return
	}
	select {
	case p.cookieWeb.scanNow <- struct{}{}:
	default:
	}
}

func (a *app) pluginTriggerCookieWebWake(p *pluginApp) {
	if p == nil || p.cookieWeb.wakeNow == nil {
		return
	}
	select {
	case p.cookieWeb.wakeNow <- struct{}{}:
	default:
	}
}

func (a *app) pluginCookieWebDialog(c *ui.Context, p *pluginApp) {
	if p == nil {
		return
	}
	if !p.cookieWeb.initialized {
		p.cookieWeb.tab = a.pluginDefaultCookieAuthTab()
		p.cookieWeb.relogin = false
		p.cookieWeb.initialized = true
		p.cookieWeb.clipCheckedAt = time.Time{}
	}

	prefix := "pl-" + p.id
	title := "登录" + p.displayLabel()
	signedCard := p.authInfo.SignedIn && !p.cookieWeb.relogin
	isWeb := !signedCard && p.cookieWeb.tab == pluginCookieTabWeb

	var panelW, panelH, topPad float32
	switch {
	case signedCard:
		panelW, _, topPad = dialogSafeSize(c, 440, 240, 32, 48)
	case isWeb:
		panelW, panelH, topPad = dialogSafeSize(c, 960, 680, 20, 24)
	default:
		panelW, _, topPad = dialogSafeSize(c, 540, 480, 32, 48)
	}

	ui.DialogBase(c.Key(prefix+"-cookie-web-dialog"), &p.authOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.52))
		if topPad > 0 {
			back.Padding(topPad, 0, 16, 0)
		}
		panel.Width(panelW).Padding(18, 20).Gap(12).Radius(16).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 24, 64, -12, pal.cardShadow).Label(tl(title))
		if isWeb {
			panel.Height(panelH)
		}

		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().Grow(onOff(isWeb, float32(1), 0)).MinHeight(0).Background(ui.Transparent).Children(func() {
			ui.Column(c).FillWidth().Grow(onOff(isWeb, float32(1), 0)).MinHeight(0).Gap(12).Children(func() {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tl(title)).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
					if !signedCard {
						segmented(c, prefix+"-cookie-auth-tab", "登录方式",
							pluginCookieAuthTabLabel(p.cookieWeb.tab),
							[]string{"内置网页", "导入凭证"},
							func(v string) {
								a.pluginSwitchCookieAuthTab(p, pluginCookieAuthTabFromLabel(v))
							})
					}
					if iconButton(c.Key(prefix+"-cookie-web-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
						p.authOpen = false
					}
				})

				if signedCard {
					ui.Column(c).FillWidth().Padding(16, 18).Gap(12).Radius(12).
						Background(pal.hover).Border(1, pal.hairline).AlignItems(ui.Center).Children(func() {
						name := pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID, p.displayLabel())
						ui.Text(c, tl("已登录")).FontSize(12.5).TextColor(pal.muted)
						rawText(c, name).FontSize(16).FontWeight(700).TextColor(pal.strong).SingleLine()
						if uid := strings.TrimSpace(p.authInfo.UserID); uid != "" && uid != strings.TrimSpace(p.authInfo.Nickname) {
							rawText(c, uid).FontSize(12).TextColor(pal.muted).SingleLine()
						}
						ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
							if ui.Button(c.Key(prefix+"-cookie-relogin"), tl("重新登录")).Clicked() {
								p.cookieWeb.relogin = true
								p.authErr = ""
								p.cookieWeb.clipCheckedAt = time.Time{}
								p.closeCookieWebLogin()
								p.cookieWeb.tab = a.pluginDefaultCookieAuthTab()
							}
							if ui.Button(c.Key(prefix+"-cookie-logout"), tl("退出登录")).Disabled(p.logoutBusy).Clicked() {
								a.pluginLogoutFor(p)
							}
						})
					})
					return
				}

				if isWeb {
					if p.cookieWeb.view == nil && p.cookieWeb.status == "" {
						a.pluginOpenCookieWebLogin(p)
					}
					a.pluginCookieWebBody(c, p, prefix)
					return
				}

				ui.Column(c).FillWidth().Gap(12).Children(func() {
					ui.Text(c, tl("支持粘贴 Cookie、Copy as cURL / fetch、Cookie-Editor JSON，或导入 Netscape cookies.txt 文件：")).
						FontSize(12).LineHeight(1.45).TextColor(pal.muted)
					a.pluginCookieFields(c, p, prefix, nil)
				})
			})
		})
	})

	if !p.authOpen {
		p.closeCookieWebLogin()
		p.cookieWeb.relogin = false
		p.cookieWeb.initialized = false
	}
}

func (a *app) pluginCookieWebBody(c *ui.Context, p *pluginApp, prefix string) {
	st := &p.cookieWeb
	ui.Column(c.Key(prefix + "-web-body")).FillWidth().Grow(1).MinHeight(0).Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if st.status != "" {
				ui.Text(c, tl(st.status)).FontSize(12).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0).MaxLines(2)
			} else {
				ui.Spacer(c)
			}
			if ui.Button(c.Key(prefix+"-web-refresh"), tl("刷新")).Clicked() {
				if st.view != nil {
					st.errText = ""
					st.status = "请在下方页面登录，成功后将自动识别并导入账号"
					_ = st.view.Page().LoadURL(strings.TrimSpace(p.manifest.Network.LoginURL))
					st.view.Focus()
				} else {
					a.pluginOpenCookieWebLogin(p)
				}
			}
			if ui.Button(c.Key(prefix+"-web-scan"), tl(onOff(st.busy, "验证中…", "检测登录"))).
				Disabled(st.busy || st.view == nil).Clicked() {
				a.pluginTriggerCookieWebScan(p)
			}
		})
		if st.errText != "" {
			rawText(c, st.errText).FontSize(11.5).TextColor(pal.accent).MaxLines(2)
		}
		if st.view != nil {
			ui.WebView(c.Key(prefix+"-web-view"), st.view).FillWidth().Grow(1).MinHeight(0)
		} else {
			ui.Column(c.Key(prefix+"-web-fallback")).FillWidth().Grow(1).Center().Gap(12).Padding(24).
				Radius(12).Background(pal.hover).Border(1, pal.hairline).Children(func() {
				msg := pluginFirstNonEmpty(st.status, "当前环境不支持内置网页登录，请切换至「导入凭证」")
				ui.Text(c, tl(msg)).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(3)
				if ui.Button(c.Key(prefix+"-web-to-import"), tl("切至导入凭证")).Clicked() {
					a.pluginSwitchCookieAuthTab(p, pluginCookieTabImport)
				}
			})
		}
	})
}

func isValidCookieToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			continue
		}
		switch ch {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		default:
			return false
		}
	}
	return true
}

func parseCookieHeaderPairs(cookieHeader string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(cookieHeader, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eq := strings.IndexByte(part, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(part[:eq])
		v := strings.TrimSpace(part[eq+1:])
		if !isValidCookieToken(k) || v == "" || strings.ContainsAny(v, "\r\n") {
			continue
		}
		if _, exists := out[k]; !exists {
			out[k] = v
		}
	}
	return out
}

var (
	curlCookieFlagStartRe = regexp.MustCompile(`(?i)(?:^|[\s])(-b|--cookie|-H|--header)(?:=|\s+)`)
	psSystemNetCookieRe   = regexp.MustCompile(`(?i)New-Object\s+System\.Net\.Cookie\s*\(\s*`)
	psHeaderCookieKeyRe   = regexp.MustCompile(`(?i)(?:["']cookie["']|\bcookie)\s*=\s*`)
)

// unescapeWindowsCmdCurl flattens ^ line continuations and restores Windows
// cmd caret escapes (^", ^%, ^!, ^&, ^;, ^=, ^|, ^<, ^>, ^(, ^), ^^) in a
// single left-to-right pass while keeping ^\^" / \^" as \" so the quote
// scanner recognizes escaped interior quotes instead of truncating early.
func unescapeWindowsCmdCurl(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '^' {
			// Line continuation: ^ [spaces/tabs] (\r\n | \n)
			j := i + 1
			for j < len(raw) && (raw[j] == ' ' || raw[j] == '\t') {
				j++
			}
			if j < len(raw) && raw[j] == '\r' && j+1 < len(raw) && raw[j+1] == '\n' {
				b.WriteByte(' ')
				i = j + 1
				continue
			}
			if j < len(raw) && raw[j] == '\n' {
				b.WriteByte(' ')
				i = j
				continue
			}
			if i+3 < len(raw) && raw[i+1] == '\\' && raw[i+2] == '^' && raw[i+3] == '"' {
				b.WriteString(`\"`)
				i += 3
				continue
			}
			if i+1 < len(raw) {
				switch raw[i+1] {
				case '"', '%', '!', '&', ';', '=', '|', '<', '>', '(', ')', '^':
					b.WriteByte(raw[i+1])
					i++
					continue
				}
			}
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

// readShellArg reads one shell argument starting at start, handling POSIX
// single quotes ('...'), ANSI-C quotes ($'...'), double quotes ("..." with
// backslash escapes), concatenated adjacent segments ('foo'\''bar'), and
// unquoted tokens.
func readShellArg(s string, start int) (val string, next int) {
	i := start
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= len(s) {
		return "", i
	}
	var b strings.Builder
	matched := false
	for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' && s[i] != '\n' {
		if s[i] == '$' && i+1 < len(s) && s[i+1] == '\'' {
			matched = true
			i += 2
			for i < len(s) {
				ch := s[i]
				i++
				if ch == '\\' && i < len(s) {
					esc := s[i]
					i++
					switch esc {
					case 'n':
						b.WriteByte('\n')
					case 'r':
						b.WriteByte('\r')
					case 't':
						b.WriteByte('\t')
					default:
						b.WriteByte(esc)
					}
					continue
				}
				if ch == '\'' {
					break
				}
				b.WriteByte(ch)
			}
			continue
		}
		if s[i] == '\'' {
			matched = true
			i++
			for i < len(s) && s[i] != '\'' {
				b.WriteByte(s[i])
				i++
			}
			if i < len(s) && s[i] == '\'' {
				i++
			}
			continue
		}
		if s[i] == '"' {
			matched = true
			i++
			for i < len(s) {
				ch := s[i]
				i++
				if ch == '\\' && i < len(s) {
					esc := s[i]
					i++
					if esc == '"' || esc == '\\' || esc == '$' || esc == '`' {
						b.WriteByte(esc)
					} else {
						b.WriteByte('\\')
						b.WriteByte(esc)
					}
					continue
				}
				if ch == '"' {
					break
				}
				b.WriteByte(ch)
			}
			continue
		}
		if s[i] == '\\' && i+1 < len(s) {
			matched = true
			b.WriteByte(s[i+1])
			i += 2
			continue
		}
		if matched {
			break
		}
		for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' && s[i] != '\n' && s[i] != '\'' && s[i] != '"' && s[i] != '\\' {
			b.WriteByte(s[i])
			i++
		}
		matched = true
	}
	return b.String(), i
}

// extractCurlCookie parses bash and Windows cmd Copy as cURL commands,
// including ^-escaped cmd syntax, $'...' ANSI-C strings, escaped interior
// quotes, and both -b/--cookie and -H/--header "cookie: ..." flags.
func extractCurlCookie(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	isCmd := strings.Contains(raw, `^"`) ||
		strings.Contains(raw, "^\r\n") ||
		strings.Contains(raw, "^\n") ||
		strings.HasPrefix(low, "curl.exe ")
	flat := raw
	if isCmd {
		flat = unescapeWindowsCmdCurl(flat)
	}
	flat = strings.ReplaceAll(flat, "\\\r\n", " ")
	flat = strings.ReplaceAll(flat, "\\\n", " ")

	var parts []string
	pos := 0
	for pos < len(flat) {
		loc := curlCookieFlagStartRe.FindStringSubmatchIndex(flat[pos:])
		if loc == nil {
			break
		}
		flag := strings.ToLower(flat[pos+loc[2] : pos+loc[3]])
		argStart := pos + loc[1]
		arg, next := readShellArg(flat, argStart)
		if next <= pos {
			pos = argStart
		} else {
			pos = next
		}
		v := strings.TrimSpace(arg)
		if v == "" {
			continue
		}
		if flag == "-b" || flag == "--cookie" {
			parts = append(parts, v)
		} else if len(v) >= len("cookie:") && strings.EqualFold(v[:len("cookie:")], "cookie:") {
			if cv := strings.TrimSpace(v[len("cookie:"):]); cv != "" {
				parts = append(parts, cv)
			}
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "; ")
	}
	for _, line := range strings.Split(flat, "\n") {
		l := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if idx := strings.Index(strings.ToLower(l), "cookie:"); idx >= 0 {
			val := strings.TrimSpace(l[idx+len("cookie:"):])
			val = strings.TrimRight(val, `\"'^ `)
			val = strings.TrimLeft(val, `"' `)
			if val != "" {
				return val
			}
		}
	}
	return ""
}

func readPowerShellQuoted(s string, start int) (val string, next int, ok bool) {
	i := start
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= len(s) || (s[i] != '"' && s[i] != '\'') {
		return "", start, false
	}
	quote := s[i]
	i++
	var b strings.Builder
	for i < len(s) {
		ch := s[i]
		i++
		if quote == '"' && ch == '`' && i < len(s) {
			b.WriteByte(s[i])
			i++
			continue
		}
		if quote == '\'' && ch == '\'' && i < len(s) && s[i] == '\'' {
			b.WriteByte('\'')
			i++
			continue
		}
		if ch == quote {
			return strings.TrimSpace(b.String()), i, true
		}
		b.WriteByte(ch)
	}
	return "", start, false
}

// extractPowerShellCookie parses Chrome/Edge Windows "Copy as PowerShell"
// scripts, reading either System.Net.Cookie(...) additions or a "cookie"="..."
// header inside -Headers @{ ... }.
func extractPowerShellCookie(s string) string {
	var items []pluginCookieJSONItem
	pos := 0
	for pos < len(s) {
		loc := psSystemNetCookieRe.FindStringIndex(s[pos:])
		if loc == nil {
			break
		}
		i := pos + loc[1]
		name, next, ok := readPowerShellQuoted(s, i)
		if !ok {
			pos = i
			continue
		}
		j := next
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		if j >= len(s) || s[j] != ',' {
			pos = next
			continue
		}
		val, next2, ok2 := readPowerShellQuoted(s, j+1)
		if !ok2 {
			pos = j + 1
			continue
		}
		pos = next2
		if isValidCookieToken(name) && val != "" {
			items = append(items, pluginCookieJSONItem{Name: name, Value: val})
		}
	}
	if len(items) > 0 {
		return joinOrderedCookiePairs(items)
	}
	if loc := psHeaderCookieKeyRe.FindStringIndex(s); loc != nil {
		if val, _, ok := readPowerShellQuoted(s, loc[1]); ok && val != "" {
			return val
		}
	}
	return ""
}

// extractMultilineHeaderCookie finds a Cookie header inside a pasted multi-line
// HTTP request header block (either "cookie: k=v; ..." or Chrome DevTools
// two-line copy "cookie\nk=v; ...").
func extractMultilineHeaderCookie(s string) string {
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(strings.TrimRight(lines[i], "\r"))
		if len(line) >= len("cookie:") && strings.EqualFold(line[:len("cookie:")], "cookie:") {
			rest := strings.TrimSpace(line[len("cookie:"):])
			if rest != "" {
				return rest
			}
			if i+1 < len(lines) {
				next := strings.TrimSpace(strings.TrimRight(lines[i+1], "\r"))
				if strings.Contains(next, "=") {
					return next
				}
			}
		}
		if strings.EqualFold(line, "cookie") && i+1 < len(lines) {
			next := strings.TrimSpace(strings.TrimRight(lines[i+1], "\r"))
			if strings.Contains(next, "=") {
				return next
			}
		}
	}
	return ""
}

// parseDevToolsCookiesTSV parses rows copied directly from Chrome/Edge
// DevTools Application -> Cookies (Name\tValue\tDomain\tPath...).
func parseDevToolsCookiesTSV(s string) (string, bool) {
	if !strings.Contains(s, "\t") {
		return "", false
	}
	var items []pluginCookieJSONItem
	for _, rawLine := range strings.Split(s, "\n") {
		line := strings.TrimSpace(strings.TrimRight(rawLine, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		// Netscape cookies.txt has TRUE/FALSE flags in columns 1 and 3.
		if len(fields) >= 7 &&
			(strings.EqualFold(strings.TrimSpace(fields[1]), "true") || strings.EqualFold(strings.TrimSpace(fields[1]), "false")) &&
			(strings.EqualFold(strings.TrimSpace(fields[3]), "true") || strings.EqualFold(strings.TrimSpace(fields[3]), "false")) &&
			strings.HasPrefix(strings.TrimSpace(fields[2]), "/") {
			return "", false
		}
		name := strings.TrimSpace(fields[0])
		val := strings.TrimSpace(fields[1])
		if !isValidCookieToken(name) || val == "" {
			continue
		}
		if strings.EqualFold(name, "name") && strings.EqualFold(val, "value") {
			continue
		}
		if len(fields) >= 4 {
			dom := strings.TrimSpace(fields[2])
			path := strings.TrimSpace(fields[3])
			if !strings.HasPrefix(path, "/") || (!strings.Contains(dom, ".") && !strings.EqualFold(dom, "localhost")) {
				continue
			}
		} else if len(fields) != 2 || strings.HasPrefix(strings.ToLower(val), "http://") || strings.HasPrefix(strings.ToLower(val), "https://") {
			continue
		}
		items = append(items, pluginCookieJSONItem{Name: name, Value: val})
	}
	if len(items) == 0 {
		return "", false
	}
	return joinOrderedCookiePairs(items), true
}

func isStructuredCookieExport(raw string) bool {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "curl ") || strings.HasPrefix(low, "curl.exe ") ||
		strings.HasPrefix(low, "fetch(") || strings.HasPrefix(low, "await fetch(") ||
		strings.HasPrefix(low, "cookie:") ||
		strings.Contains(low, "invoke-webrequest") ||
		strings.Contains(low, "system.net.cookie") ||
		strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") {
		return true
	}
	if strings.Contains(low, "netscape http cookie") || strings.Contains(low, "#httponly_") {
		return true
	}
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if strings.Count(line, "\t") >= 3 {
			return true
		}
		if len(line) >= len("cookie:") && strings.EqualFold(line[:len("cookie:")], "cookie:") {
			return true
		}
	}
	return false
}

// pluginDetectClipboardCookie inspects clipboard text and returns a normalized
// Cookie header string and short summary when usable sign-in credentials are
// present. Plain URLs and short/unrelated text are rejected.
func pluginDetectClipboardCookie(m plugin.Manifest, raw string) (cookieStr, summary string, ok bool) {
	s := strings.TrimSpace(raw)
	if len(s) < 10 {
		return "", "", false
	}
	low := strings.ToLower(s)
	if (strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://")) && !strings.ContainsAny(s, "\r\n\t") {
		return "", "", false
	}
	structured := isStructuredCookieExport(s)
	cookieStr = pluginCookieFromInput(s)
	if cookieStr == "" {
		return "", "", false
	}
	clow := strings.ToLower(cookieStr)
	if strings.HasPrefix(clow, "http://") || strings.HasPrefix(clow, "https://") {
		return "", "", false
	}
	pairs := parseCookieHeaderPairs(cookieStr)
	if len(pairs) == 0 {
		return "", "", false
	}
	if strings.EqualFold(strings.TrimSpace(m.ID), "twitter") {
		if pairs["auth_token"] != "" && pairs["ct0"] != "" {
			return cookieStr, "已识别 auth_token + ct0", true
		}
		return "", "", false
	}
	if strings.EqualFold(strings.TrimSpace(m.ID), "xhs") {
		if pairs["web_session"] == "" {
			return "", "", false
		}
		return cookieStr, fmt.Sprintf("已识别 %d 项 Cookie", len(pairs)), true
	}
	if !structured && len(pairs) < 2 {
		return "", "", false
	}
	return cookieStr, fmt.Sprintf("已识别 %d 项 Cookie", len(pairs)), true
}

func (a *app) pluginPollClipboardSense(p *pluginApp) {
	if p == nil {
		return
	}
	st := &p.cookieWeb
	now := time.Now()
	if !st.clipCheckedAt.IsZero() && now.Sub(st.clipCheckedAt) < pluginClipboardSenseDelay {
		return
	}
	st.clipCheckedAt = now
	raw := pluginAuthClipboardReadFn()
	if raw == st.clipRaw {
		return
	}
	st.clipRaw = raw
	cs, sum, ok := pluginDetectClipboardCookie(p.manifest, raw)
	st.clipCookie = cs
	st.clipSummary = sum
	st.clipDetected = ok
}

func pluginReadCookieFileBounded(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("Cookie 文件超过 2 MB 上限")
	}
	return data, nil
}

func (a *app) pluginImportCookieFileFor(p *pluginApp) {
	if p == nil || p.inst == nil || p.importing || p.cookieWeb.fileBusy || !p.hasCap(plugin.CapCookieAuth) {
		return
	}
	p.cookieWeb.fileBusy = true
	p.authErr = ""
	win := a.win
	openFn := pluginOpenCookieFileDialogFn
	go func() {
		paths, err := openFn(mygo.OpenDialogOptions{
			Parent: win,
			Title:  tl("选择 Cookie 文件（cookies.txt / JSON）"),
			Filters: []mygo.FileFilter{
				{Name: "Cookie Files", Extensions: []string{"txt", "json"}},
			},
		})
		var data []byte
		if err == nil && len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
			data, err = pluginReadCookieFileBounded(paths[0], pluginMaxCookieFileBytes)
		}
		a.post(func() {
			if !a.pluginAlive(p) {
				return
			}
			p.cookieWeb.fileBusy = false
			if err != nil {
				p.authErr = err.Error()
				return
			}
			if len(data) == 0 {
				return
			}
			a.pluginImportCookieFor(p, string(data))
		})
	}()
}
