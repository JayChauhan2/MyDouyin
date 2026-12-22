package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"douyin/internal/plugin"
)

// plugin_qr.go is the desktop's 扫码登录 for plugins that declare qr_login
// (MyWXRead, MyXHS, MyZhihu): a native QR code in the sign-in dialog, polled
// in the background through the plugin's qrStart/qrPoll. One that also
// declares cookie_auth offers 导入 Cookie beside it, and one with a LoginURL
// additionally offers 网页扫码 (an embedded WebView loading the official
// sign-in page so sites gated by JS WAF like Zhihu 40352 work natively).

// The qrPoll statuses of the plugin contract (plugin.QRSessionPoll).
const (
	qrWaiting   = "waiting"
	qrConfirmed = "confirmed"
	qrExpired   = "expired"
	qrFailed    = "failed"
)

const (
	pluginAuthModeQR     = "扫码登录"
	pluginAuthModeWeb    = "网页扫码"
	pluginAuthModeCookie = "导入 Cookie"

	pluginWebPollInterval = 1200 * time.Millisecond
)

var (
	pluginWebViewAvailableFn = mygo.WebViewAvailable
	pluginReadWebCookiesFn   = readPluginWebCookies
	pluginHasWindowFn        = func(a *app) bool { return a != nil && a.win != nil }
)

// pluginQRLogin is one QR or embedded-web sign-in attempt on a plugin's dialog.
type pluginQRLogin struct {
	gen     int
	cancel  context.CancelFunc
	loading bool
	bmp     *ui.Bitmap
	hint    string
	status  string // a qrPoll status; "" while the code loads
	msg     string

	webGen     int
	webCancel  context.CancelFunc
	webView    *mygo.WebView
	webSession *mygo.Session
	webZoom    float64
	webBusy    bool
	webStatus  string
	webErr     string
}

// pluginQRCapable: the plugin signs in by QR, so its dialog shows one.
func pluginQRCapable(p *pluginApp) bool {
	if p == nil || p.inst == nil || !p.hasCap(plugin.CapQRLogin) {
		return false
	}
	_, ok := p.inst.(plugin.QRAuthenticator)
	return ok
}

// pluginCanWebQR reports whether the plugin can use the embedded 网页扫码 tab.
func (a *app) pluginCanWebQR(p *pluginApp) bool {
	return p != nil &&
		p.hasCap(plugin.CapCookieAuth) &&
		p.manifest.EffectiveLoginURL() != "" &&
		pluginHasWindowFn(a) &&
		pluginWebViewAvailableFn()
}

// pluginWebQRPreferredOnly reports whether a plugin should present only
// 网页扫码 and 导入 Cookie (omitting raw-HTTP 扫码登录) when WebView is available.
func pluginWebQRPreferredOnly(p *pluginApp, canWeb bool) bool {
	return canWeb && p != nil && p.manifest.PreferWebQROnly()
}

func pluginWebQRWarmupURL(pluginID, domain, loginURL string) string {
	return (plugin.Manifest{
		ID:      pluginID,
		Network: plugin.NetworkPolicy{LoginURL: loginURL},
	}).WebQRWarmupURL(domain)
}

func (a *app) pluginWebQRSession(p *pluginApp) *mygo.Session {
	if a == nil || p == nil {
		return mygo.NewEphemeralSession()
	}
	profile := a.pluginProfileDir()
	origin := pluginFirstNonEmpty(plugin.LoginOrigin(p.manifest), pluginWebCookieDomain(p.manifest))
	if profile == "" || origin == "" {
		return mygo.NewEphemeralSession()
	}
	return mygo.NewSession(fmt.Sprintf("plugin-webqr-%x", sha256.Sum256([]byte(profile+"\x00"+p.id+"\x00"+origin))))
}

func pluginShouldClearWebQRCookie(pluginID, domain string, ck mygo.Cookie) bool {
	return (plugin.Manifest{ID: pluginID}).ShouldClearWebQRCookie(domain, ck.Name, ck.Domain)
}

func (a *app) pluginClearWebQRAuthCookies(p *pluginApp) {
	if a == nil || p == nil || a.win == nil || !pluginWebViewAvailableFn() || a.pluginProfileDir() == "" {
		return
	}
	webSess := a.pluginWebQRSession(p)
	if webSess == nil || webSess.IsEphemeral() {
		return
	}
	domain := pluginWebCookieDomain(p.manifest)
	urls := pluginWebCookieURLs(p.manifest, domain)
	list, err := pluginReadWebCookiesFn(webSess, urls, domain)
	if err != nil || len(list) == 0 {
		return
	}
	seen := make(map[string]bool, len(list))
	for _, ck := range list {
		if !p.manifest.ShouldClearWebQRCookie(domain, ck.Name, ck.Domain) {
			continue
		}
		key := ck.Name + "\x00" + ck.Domain + "\x00" + ck.Path
		if seen[key] {
			continue
		}
		seen[key] = true
		_ = webSess.Cookies.Delete(ck)
	}
}

func pluginAuthMode(p *pluginApp) string {
	if p == nil {
		return pluginAuthModeQR
	}
	if p.authByCookie {
		return pluginAuthModeCookie
	}
	if p.authByWeb {
		return pluginAuthModeWeb
	}
	return pluginAuthModeQR
}

func (p *pluginApp) stopQRPoll() {
	if p == nil {
		return
	}
	if p.qr.cancel != nil {
		p.qr.cancel()
		p.qr.cancel = nil
	}
	p.qr.gen++
	p.qr.loading = false
	p.qr.bmp = nil
	p.qr.hint = ""
	p.qr.status = ""
	p.qr.msg = ""
}

func (p *pluginApp) stopWebQR() {
	if p == nil {
		return
	}
	if p.qr.webCancel != nil {
		p.qr.webCancel()
		p.qr.webCancel = nil
	}
	if p.qr.webView != nil {
		p.qr.webView.Destroy()
		p.qr.webView = nil
	}
	p.qr.webGen++
	p.qr.webSession = nil
	p.qr.webZoom = 0
	p.qr.webBusy = false
	p.qr.webStatus = ""
	p.qr.webErr = ""
}

func (p *pluginApp) stopQR() {
	if p == nil {
		return
	}
	p.stopQRPoll()
	p.stopWebQR()
}

func (a *app) pluginStopQR(p *pluginApp) {
	p.stopQR()
}

func pluginWebCookieDomain(m plugin.Manifest) string {
	for _, raw := range []string{m.EffectiveLoginURL(), m.Network.BaseURL} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		host := strings.ToLower(strings.TrimSpace(u.Hostname()))
		if host == "" {
			continue
		}
		parts := strings.Split(host, ".")
		if len(parts) >= 3 {
			last2 := parts[len(parts)-2] + "." + parts[len(parts)-1]
			if last2 == "com.cn" || last2 == "org.cn" || last2 == "net.cn" || last2 == "co.uk" {
				return strings.Join(parts[len(parts)-3:], ".")
			}
			return last2
		}
		return host
	}
	return ""
}

func pluginWebCookieURLs(m plugin.Manifest, domain string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	add(m.EffectiveLoginURL())
	add(m.Network.LoginURL)
	add(m.Network.BaseURL)
	if domain != "" {
		add("https://" + domain)
		add("https://www." + domain)
	}
	return out
}

func readPluginWebCookies(sess *mygo.Session, urls []string, domain string) ([]mygo.Cookie, error) {
	if sess == nil {
		return nil, nil
	}
	var merged []mygo.Cookie
	var lastErr error
	if domain != "" {
		if list, err := sessionCookies(sess, domain); err == nil {
			merged = append(merged, list...)
		} else {
			lastErr = err
		}
	}
	for _, rawURL := range urls {
		if more, err := sess.Cookies.List(mygo.CookieFilter{URL: rawURL}); err == nil {
			merged = append(merged, more...)
		} else {
			lastErr = err
		}
	}
	if len(merged) > 0 {
		return merged, nil
	}
	return nil, lastErr
}

func pluginExtractWebCookies(list []mygo.Cookie, domain string, now time.Time) (string, map[string]string) {
	type entry struct {
		val    string
		isRoot bool
	}
	domain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), ".")
	picked := make(map[string]entry, len(list))
	for _, ck := range list {
		host := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ck.Domain)), ".")
		if domain != "" && host != "" && host != domain && !strings.HasSuffix(host, "."+domain) {
			continue
		}
		if !ck.Expires.IsZero() && !ck.Expires.After(now) {
			continue
		}
		name := strings.TrimSpace(ck.Name)
		val := strings.TrimSpace(ck.Value)
		if name == "" || val == "" {
			continue
		}
		isRoot := domain != "" && host == domain
		if prev, exists := picked[name]; !exists || (isRoot && !prev.isRoot) {
			picked[name] = entry{val: val, isRoot: isRoot}
		}
	}
	if len(picked) == 0 {
		return "", nil
	}
	names := make([]string, 0, len(picked))
	vals := make(map[string]string, len(picked))
	for name, e := range picked {
		names = append(names, name)
		vals[name] = e.val
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+"="+picked[name].val)
	}
	return strings.Join(parts, "; "), vals
}

func pluginWebCookiesReady(pluginID, domain, cookieStr, initialCookieStr string, initialSeen bool, vals map[string]string) (sig string, ready bool) {
	if cookieStr == "" {
		return "", false
	}
	if domain == "zhihu.com" || strings.EqualFold(strings.TrimSpace(pluginID), "zhihu") {
		zc0 := strings.TrimSpace(vals["z_c0"])
		if zc0 == "" {
			return "", false
		}
		return zc0, true
	}
	if domain == "xiaohongshu.com" || strings.EqualFold(strings.TrimSpace(pluginID), "xhs") {
		ws := strings.TrimSpace(vals["web_session"])
		if ws == "" {
			return "", false
		}
		return ws + "|" + strings.TrimSpace(vals["web_session_sec"]) + "|" + strings.TrimSpace(vals["id_token"]), true
	}
	if !initialSeen || cookieStr == initialCookieStr {
		return "", false
	}
	return cookieStr, true
}

func pluginQRFallbackToWeb(msg string) bool {
	return strings.Contains(msg, "40352") ||
		strings.Contains(msg, "风控") ||
		strings.Contains(msg, "安全验证") ||
		strings.Contains(msg, "人机验证")
}

func (a *app) pluginStartWebQR(p *pluginApp) {
	if p == nil || p.inst == nil {
		return
	}
	p.stopQRPoll()
	p.stopWebQR()
	loginURL := p.manifest.EffectiveLoginURL()
	if loginURL == "" || !pluginWebViewAvailableFn() {
		p.qr.webStatus = "当前环境不支持内置网页扫码，请切换至导入 Cookie"
		return
	}
	if a.win == nil {
		p.qr.webStatus = "网页扫码需要桌面窗口，请切换至导入 Cookie"
		return
	}

	domain := pluginWebCookieDomain(p.manifest)
	warmupURL := p.manifest.WebQRWarmupURL(domain)
	initialURL := pluginFirstNonEmpty(warmupURL, loginURL)
	if warmupURL != "" {
		p.qr.webStatus = onOff(domain == "zhihu.com" || strings.EqualFold(strings.TrimSpace(p.id), "zhihu"), "正在准备知乎安全登录环境…", "正在准备网页登录…")
	} else {
		p.qr.webStatus = "正在加载网页登录…"
	}
	webSess := a.pluginWebQRSession(p)
	v, err := a.win.NewWebView(mygo.WebViewOptions{
		URL: initialURL,
		Page: mygo.PageOptions{
			Session:         webSess,
			UserAgentSuffix: safariUA,
		},
		BackgroundColor: onOff(pal.dark, "#1b1c23", "#ffffff"),
	})
	if err != nil {
		p.qr.webStatus = "打开内置网页扫码失败，请切换至导入 Cookie"
		p.qr.webErr = err.Error()
		return
	}
	p.qr.webView = v
	p.qr.webSession = webSess
	if warmupURL == "" {
		p.qr.webStatus = "请使用手机扫码或完成登录，成功后将自动导入"
	}

	page := v.Page()
	page.SetAudioMuted(true)

	ctx, cancel := context.WithCancel(context.Background())
	p.qr.webCancel = cancel
	gen := p.qr.webGen
	live := func() bool {
		return ctx.Err() == nil && a.pluginAlive(p) && p.qr.webGen == gen && p.authOpen && p.authByWeb
	}
	post := func(fn func()) {
		a.post(func() {
			if live() {
				fn()
			}
		})
	}
	if warmupURL != "" {
		var (
			navOnce   sync.Once
			loadOnce  sync.Once
			timerMu   sync.Mutex
			loadTimer *time.Timer
		)
		var fallbackTimer *time.Timer
		navigateToLogin := func() {
			navOnce.Do(func() {
				timerMu.Lock()
				if fallbackTimer != nil {
					fallbackTimer.Stop()
				}
				if loadTimer != nil {
					loadTimer.Stop()
				}
				timerMu.Unlock()
				post(func() {
					p.qr.webStatus = "请使用手机扫码或完成登录，成功后将自动导入"
					_ = page.LoadURL(loginURL)
				})
			})
		}
		timerMu.Lock()
		fallbackTimer = time.AfterFunc(2200*time.Millisecond, func() {
			if ctx.Err() == nil {
				navigateToLogin()
			}
		})
		timerMu.Unlock()
		context.AfterFunc(ctx, func() {
			timerMu.Lock()
			if fallbackTimer != nil {
				fallbackTimer.Stop()
			}
			if loadTimer != nil {
				loadTimer.Stop()
			}
			timerMu.Unlock()
		})
		page.OnDidFinishLoad(func() {
			loadOnce.Do(func() {
				timerMu.Lock()
				if ctx.Err() == nil {
					loadTimer = time.AfterFunc(900*time.Millisecond, func() {
						if ctx.Err() == nil {
							navigateToLogin()
						}
					})
				}
				timerMu.Unlock()
			})
		})
	}
	page.OnDidFailLoad(func(e *mygo.LoadError) {
		if e == nil || e.URL == "about:blank" || e.Code == -999 {
			return
		}
		desc := e.Description
		post(func() {
			if !p.qr.webBusy {
				p.qr.webStatus = "网页登录加载失败，可稍后重试或切换至导入 Cookie"
				p.qr.webErr = desc
			}
		})
	})

	a.pluginStartWebCookieWatcher(ctx, p, webSess, gen, live, post)
}

func (a *app) pluginStartWebCookieWatcher(
	ctx context.Context,
	p *pluginApp,
	webSess *mygo.Session,
	gen int,
	live func() bool,
	post func(func()),
) {
	inst := p.inst
	pluginID := p.id
	domain := pluginWebCookieDomain(p.manifest)
	urls := pluginWebCookieURLs(p.manifest, domain)
	readCookies := pluginReadWebCookiesFn

	go func() {
		tk := time.NewTicker(pluginWebPollInterval)
		defer tk.Stop()
		var (
			initialSeen      bool
			initialCookieStr string
			lastFailedSig    string
		)
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
			list, err := readCookies(webSess, urls, domain)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				continue
			}
			cookieStr, vals := pluginExtractWebCookies(list, domain, time.Now())
			if !initialSeen {
				initialSeen = true
				initialCookieStr = cookieStr
			}
			sig, ready := pluginWebCookiesReady(pluginID, domain, cookieStr, initialCookieStr, initialSeen, vals)
			if !ready || sig == lastFailedSig {
				continue
			}
			post(func() {
				p.qr.webBusy = true
				p.qr.webStatus = "检测到登录凭证，正在验证账号…"
				p.qr.webErr = ""
			})
			if ierr := inst.ImportCookie(cookieStr); ierr != nil {
				lastFailedSig = sig
				errStr := ierr.Error()
				// XHS sets a guest web_session immediately on page load; ignore guest-state
				// rejections quietly so the user isn't shown a red error before scanning.
				if strings.Contains(errStr, "访客") {
					post(func() {
						p.qr.webBusy = false
						p.qr.webStatus = "请使用手机扫码或完成登录，成功后将自动导入"
						p.qr.webErr = ""
					})
					continue
				}
				post(func() {
					p.qr.webBusy = false
					p.qr.webStatus = "登录凭证验证未通过，请重新扫码登录"
					p.qr.webErr = errStr
				})
				continue
			}
			actx, acancel := context.WithTimeout(ctx, 15*time.Second)
			info, aerr := inst.AuthStatus(actx)
			acancel()
			if ctx.Err() != nil {
				return
			}
			if aerr == nil && info.SignedIn {
				acct := pluginFirstNonEmpty(info.Nickname, info.UserID)
				post(func() {
					p.qr.webBusy = false
					a.pluginSignedIn(p, acct)
				})
				return
			}
			lastFailedSig = sig
			post(func() {
				p.qr.webBusy = false
				p.qr.webStatus = "登录凭证验证未通过，请重新扫码登录"
				if aerr != nil {
					p.qr.webErr = aerr.Error()
				}
			})
		}
	}()
}

// pluginStartQR fetches a fresh code and polls it until it is confirmed,
// expires or fails, or the dialog closes.
func (a *app) pluginStartQR(p *pluginApp) {
	qa, ok := p.inst.(plugin.QRAuthenticator)
	if !ok {
		return
	}
	p.stopWebQR()
	p.stopQRPoll()
	ctx, cancel := context.WithCancel(context.Background())
	p.qr.cancel = cancel
	p.qr.loading = true
	p.qr.msg = "正在生成登录二维码…"
	gen := p.qr.gen
	live := func() bool {
		return a.pluginAlive(p) && p.qr.gen == gen && p.authOpen && !p.authByCookie && !p.authByWeb
	}

	go func() {
		sctx, scancel := context.WithTimeout(ctx, 20*time.Second)
		start, err := qa.QRSessionStart(sctx)
		scancel()
		var bmp *ui.Bitmap
		if err == nil {
			png, perr := qrcode.Encode(start.QRURL, qrcode.Medium, 256)
			bmp = decodeQRBitmap(png, perr)
		}
		a.post(func() {
			if !live() {
				return
			}
			p.qr.loading = false
			if err != nil || bmp == nil {
				if err != nil && a.pluginCanWebQR(p) && pluginQRFallbackToWeb(err.Error()) {
					a.pluginSetAuthMode(p, pluginAuthModeWeb)
					return
				}
				p.qr.status = qrFailed
				p.qr.msg = "获取二维码失败，请刷新重试"
				if err != nil {
					p.qr.msg = fmt.Sprintf("获取二维码失败（%s），请刷新重试", err)
				}
				return
			}
			p.qr.bmp = bmp
			p.qr.hint = start.Hint
			p.qr.status = qrWaiting
			p.qr.msg = "等待扫码…"
		})
		if err != nil || bmp == nil {
			return
		}

		var deadline time.Time
		if start.ExpiresInSec > 0 {
			deadline = time.Now().Add(time.Duration(start.ExpiresInSec) * time.Second)
		}
		// A long-polling plugin (MyWXRead) holds each call itself; a quick one
		// (MyXHS) is paced here.
		interval := time.Duration(max(1, start.PollIntervalSec)) * time.Second
		if start.PollIntervalSec <= 0 {
			interval = 2 * time.Second
		}
		failures := 0
		for {
			if !deadline.IsZero() && time.Now().After(deadline) {
				a.post(func() {
					if live() {
						p.qr.status, p.qr.msg = qrExpired, "二维码已失效，请刷新"
					}
				})
				return
			}
			pctx, pcancel := context.WithTimeout(ctx, 30*time.Second)
			began := time.Now()
			res, perr := qa.QRSessionPoll(pctx, start.SessionID)
			pcancel()
			if ctx.Err() != nil {
				return
			}
			if perr != nil {
				if failures++; failures < 3 {
					time.Sleep(interval)
					continue
				}
				res = plugin.QRSessionPoll{Status: qrFailed, Message: "扫码登录失败：" + perr.Error()}
			}
			failures = 0
			done := res.Status == qrConfirmed || res.Status == qrExpired || res.Status == qrFailed
			a.post(func() {
				if !live() {
					return
				}
				if res.Status == qrFailed && a.pluginCanWebQR(p) && pluginQRFallbackToWeb(res.Message) {
					a.pluginSetAuthMode(p, pluginAuthModeWeb)
					return
				}
				p.qr.status = res.Status
				if res.Message != "" {
					p.qr.msg = res.Message
				}
				if res.Status == qrConfirmed {
					a.pluginSignedIn(p, res.Account)
				}
			})
			if done {
				return
			}
			if wait := interval - time.Since(began); wait > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		}
	}()
}

// pluginSignedIn closes the sign-in dialog of a QR plugin on its account,
// scanned in or imported, and reloads what the account changes.
func (a *app) pluginSignedIn(p *pluginApp, account string) {
	a.pluginStopQR(p)
	a.pluginStopWebSign(p)
	p.authOpen = false
	p.authInfo.SignedIn = true
	p.authChecked = true
	if p.authInfo.Nickname == "" && account != "" {
		p.authInfo.Nickname = account
	}
	label := p.displayLabel()
	if account != "" {
		a.toast = "已登录" + label + "：" + account
	} else {
		a.toast = "已登录" + label
	}
	p.authLoading = false
	a.pluginRefreshAuthFor(p)
	a.pluginReloadAfterAuth(p)
}

func (a *app) pluginSetAuthMode(p *pluginApp, mode string) {
	if p == nil {
		return
	}
	p.authErr = ""
	switch mode {
	case pluginAuthModeCookie:
		p.authByCookie = true
		p.authByWeb = false
		a.pluginStopQR(p)
	case pluginAuthModeWeb:
		p.authByCookie = false
		p.authByWeb = true
		a.pluginStartWebQR(p)
	default:
		p.authByCookie = false
		p.authByWeb = false
		a.pluginStartQR(p)
	}
}

// pluginSetAuthByCookie switches the sign-in dialog between its QR code
// and 导入 Cookie: the code stops polling while the paste shows, and a
// fresh one comes with the QR tab again.
func (a *app) pluginSetAuthByCookie(p *pluginApp, byCookie bool) {
	a.pluginSetAuthMode(p, onOff(byCookie, pluginAuthModeCookie, pluginAuthModeQR))
}

// pluginQRDialog is the sign-in dialog of a QR plugin: the code, or the
// signed-in account with 退出登录. A plugin that takes a Cookie too has
// 扫码登录 and 导入 Cookie tabs (plus 网页扫码 when LoginURL & WebView are available).
func (a *app) pluginQRDialog(c *ui.Context, p *pluginApp) {
	prefix := "pl-" + p.id
	canCookie := p.hasCap(plugin.CapCookieAuth)
	canWeb := a.pluginCanWebQR(p)
	if !canWeb && p.authByWeb {
		p.authByWeb = false
	}
	webPreferredOnly := pluginWebQRPreferredOnly(p, canWeb)
	if webPreferredOnly && !p.authInfo.SignedIn && !p.authByCookie && !p.authByWeb {
		a.pluginSetAuthMode(p, pluginAuthModeWeb)
	}
	title := "扫码登录" + p.displayLabel()
	if canCookie {
		title = "登录" + p.displayLabel()
	}
	wantW, wantH, marginX, vPad := float32(380), float32(460), float32(32), float32(48)
	if !p.authInfo.SignedIn && canWeb && p.authByWeb {
		wantW, wantH, marginX, vPad = 920, 790, 28, 24
	} else if !p.authInfo.SignedIn && canCookie && p.authByCookie {
		wantW, wantH, marginX, vPad = 520, 460, 32, 48
	}
	panelW, panelH, topPad := dialogSafeSize(c, wantW, wantH, marginX, vPad)
	ui.DialogBase(c.Key(prefix+"-qr-dialog"), &p.authOpen, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		if topPad > 0 {
			back.Padding(topPad, 0, 16, 0)
		}
		panel.Width(panelW).Padding(20, 22, 24, 22).Gap(14).Radius(16).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 24, 64, -12, pal.cardShadow).Label(tl(title))
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(title)).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
			if iconButton(c.Key(prefix+"-qr-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
				p.authOpen = false
				a.pluginStopQR(p)
			}
		})
		if p.authInfo.SignedIn {
			ui.Column(c).Gap(12).AlignItems(ui.Center).Padding(12, 0).Children(func() {
				name := pluginFirstNonEmpty(p.authInfo.Nickname, p.authInfo.UserID)
				ui.Text(c, tl("已登录")).FontSize(13).TextColor(pal.muted)
				rawText(c, name).FontSize(16).FontWeight(700).TextColor(pal.strong)
				if ui.Button(c.Key(prefix+"-qr-logout"), tl("退出登录")).Disabled(p.logoutBusy).Clicked() {
					a.pluginLogoutFor(p)
				}
			})
			return
		}
		if canCookie {
			ui.Row(c).Justify(ui.Center).Children(func() {
				if canWeb {
					modes := []string{pluginAuthModeQR, pluginAuthModeWeb, pluginAuthModeCookie}
					curMode := pluginAuthMode(p)
					if webPreferredOnly {
						modes = []string{pluginAuthModeWeb, pluginAuthModeCookie}
						if curMode == pluginAuthModeQR {
							curMode = pluginAuthModeWeb
						}
					}
					segmented(c, prefix+"-auth-way", "登录方式", curMode, modes, func(v string) {
						a.pluginSetAuthMode(p, v)
					})
				} else {
					segmented(c, prefix+"-auth-way", "登录方式", onOff(p.authByCookie, pluginAuthModeCookie, pluginAuthModeQR), []string{pluginAuthModeQR, pluginAuthModeCookie}, func(v string) {
						a.pluginSetAuthByCookie(p, v == pluginAuthModeCookie)
					})
				}
			})
		}
		if canCookie && p.authByCookie {
			dlgTheme := *c.Theme()
			dlgTheme.Background = pal.popover
			ui.Themed(c, &dlgTheme).FillWidth().Background(ui.Transparent).Children(func() {
				ui.Column(c).Gap(12).Children(func() {
					ui.Text(c, tl("在电脑浏览器登录"+p.displayLabel()+"网页版，按 F12 打开开发者工具「网络」，右键任一请求选「复制为 cURL」，或复制请求头里的 Cookie，粘贴到下面：")).
						FontSize(12).LineHeight(1.45).TextColor(pal.muted)
					a.pluginCookieFields(c, p, prefix, nil)
				})
			})
			return
		}
		if canWeb && p.authByWeb {
			boxW := max(float32(320), panelW-44)
			boxH := min(float32(620), max(float32(360), panelH-164))
			if p.qr.webView != nil {
				wantZoom := min(1.0, max(0.60, min(float64(boxW)/840.0, float64(boxH)/610.0)))
				wantZoom = math.Round(wantZoom*100) / 100
				if math.Abs(p.qr.webZoom-wantZoom) > 0.01 {
					p.qr.webZoom = wantZoom
					p.qr.webView.Page().SetZoomFactor(wantZoom)
				}
			}
			ui.Column(c).Gap(10).AlignItems(ui.Center).FillWidth().Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					status := pluginFirstNonEmpty(p.qr.webStatus, "请使用手机扫码或完成登录，成功后将自动导入")
					ui.Text(c, tl(status)).FontSize(12).TextColor(pal.muted).Grow(1).Shrink(1).MinWidth(0).MaxLines(2)
					if ui.Button(c.Key(prefix+"-web-qr-reload"), tl("刷新页面")).Disabled(p.qr.webBusy).Clicked() {
						a.pluginStartWebQR(p)
					}
				})
				if p.qr.webErr != "" {
					rawText(c, p.qr.webErr).FontSize(11.5).TextColor(pal.accent).MaxLines(2)
				}
				ui.Box(c.Key(prefix+"-web-qr-box")).Width(boxW).Height(boxH).Radius(12).Clip().
					Background(onOff(pal.dark, ui.Hex("#1b1c23"), white)).Border(1, pal.cardBorder).Children(func() {
					if p.qr.webView != nil {
						ui.WebView(c.Key(prefix+"-web-qr-view"), p.qr.webView).FillWidth().Grow(1)
					} else {
						ui.Column(c).FillWidth().Grow(1).Center().Padding(20).Gap(8).Children(func() {
							ui.Text(c, tl(pluginFirstNonEmpty(p.qr.webStatus, "正在加载网页登录…"))).
								FontSize(13).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(3)
						})
					}
				})
			})
			return
		}
		ui.Column(c).Gap(12).AlignItems(ui.Center).Children(func() {
			dead := p.qr.status == qrExpired || p.qr.status == qrFailed
			ui.Box(c.Key(prefix + "-qr-code")).Width(220).Height(220).Radius(12).Clip().Background(white).
				Padding(10).Center().Children(func() {
				if p.qr.bmp != nil {
					ui.Image(c, p.qr.bmp).Width(200).Height(200).Fit(ui.Contain)
				}
				if dead || p.qr.loading {
					ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).
						Background(ui.RGBA(255, 255, 255, onOff(p.qr.bmp != nil, float32(0.9), 1))).Children(func() {
						if p.qr.loading {
							ui.Text(c, tl("正在生成…")).FontSize(13).TextColor(ui.Hex("#555555"))
							return
						}
						ui.Text(c, tl(onOff(p.qr.status == qrExpired, "二维码已失效", "获取失败"))).
							FontSize(13.5).FontWeight(600).TextColor(ui.Hex("#333333"))
						if ui.Button(c.Key(prefix+"-qr-refresh"), tl("刷新")).Clicked() {
							a.pluginStartQR(p)
						}
					})
				}
			})
			hint := pluginFirstNonEmpty(p.qr.hint, "打开"+p.displayLabel()+" App 扫码登录")
			ui.Text(c, tl(hint)).FontSize(13).FontWeight(600).TextColor(pal.text).MaxLines(2)
			if p.qr.msg != "" && !dead {
				ui.Text(c, tl(p.qr.msg)).FontSize(12).TextColor(pal.muted).MaxLines(2)
			} else if dead && p.qr.msg != "" && p.qr.status == qrFailed {
				ui.Text(c, tl(p.qr.msg)).FontSize(12).TextColor(pal.accent).MaxLines(3)
			}
		})
	})
	if !p.authOpen && (p.qr.cancel != nil || p.qr.webCancel != nil || p.qr.webView != nil) {
		a.pluginStopQR(p)
	}
}
