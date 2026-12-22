package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/plugin"
)

type qrStartFails struct{ plugin.Instance }

func (qrStartFails) QRSessionStart(context.Context) (plugin.QRSessionStart, error) {
	return plugin.QRSessionStart{}, errors.New("edith.xiaohongshu.com 没有响应")
}

func (qrStartFails) QRSessionPoll(context.Context, string) (plugin.QRSessionPoll, error) {
	return plugin.QRSessionPoll{}, nil
}

// #1098: the sign-in dialog said only 获取二维码失败, so neither the user nor
// the issue said why the code never came.
func TestPluginQRDialogSaysWhyTheCodeFailed(t *testing.T) {
	a := newPluginTestEnv(t).a
	p := newPluginApp("xhs", plugin.Manifest{ID: "xhs", Label: "小红书"}, qrStartFails{}, nil, "")
	a.plugins = map[string]*pluginApp{"xhs": p}
	p.authOpen = true
	a.pluginStartQR(p)
	drainPostedUntil(t, a, 5*time.Second, func() bool { return !p.qr.loading })
	if p.qr.status != qrFailed || !strings.Contains(p.qr.msg, "edith.xiaohongshu.com 没有响应") {
		t.Fatalf("status=%q msg=%q", p.qr.status, p.qr.msg)
	}
}

// qrCookiePlugin signs in by QR code or by a pasted cookie, as MyXHS does.
type qrCookiePlugin struct {
	plugin.BaseInstance
	mu     sync.Mutex
	polls  int
	cookie string
}

func (f *qrCookiePlugin) QRSessionStart(context.Context) (plugin.QRSessionStart, error) {
	return plugin.QRSessionStart{SessionID: "s1", QRURL: "https://www.xiaohongshu.com/mobile/login?qrId=1", ExpiresInSec: 180, Hint: "可用 小红书 App 或 微信 扫码登录"}, nil
}

func (f *qrCookiePlugin) QRSessionPoll(context.Context, string) (plugin.QRSessionPoll, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls++
	return plugin.QRSessionPoll{Status: qrWaiting}, nil
}

func (f *qrCookiePlugin) pollCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.polls
}

func (f *qrCookiePlugin) ImportCookie(raw string) error {
	if !strings.Contains(raw, "web_session=") {
		return errors.New("Error: 这段内容里没有 web_session，请在已登录的小红书网页上复制 Cookie 或 cURL")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cookie = raw
	return nil
}

func (f *qrCookiePlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return plugin.AuthInfo{SignedIn: f.cookie != "", Nickname: onOff(f.cookie != "", "Alice", "")}, nil
}

// #1153: a plugin that signs in by QR code or by cookie offers both in its
// dialog, the code first. 导入 Cookie stops the code's polling, takes a Copy
// as cURL, says why a paste is refused, and signs in as a scan would.
func TestPluginSignInDialogOffersCookieBesideQR(t *testing.T) {
	env := newPluginTestEnv(t)
	a, tt := env.a, env.tt
	fake := &qrCookiePlugin{}
	m := plugin.Manifest{ID: "xhs", Label: "小红书", Capabilities: []string{plugin.CapHome, plugin.CapQRLogin, plugin.CapCookieAuth}}
	fake.BaseInstance = plugin.BaseInstance{M: m}
	p := newPluginApp("xhs", m, fake, nil, "")
	a.plugins = map[string]*pluginApp{"xhs": p}
	a.mode = p.mode()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v; texts %q", label, err, tt.Texts())
		}
		tt.Frame()
	}

	a.pluginOpenAuth(p)
	env.wait(t, "the code", func() bool { return p.qr.bmp != nil && fake.pollCount() > 0 })
	if _, ok := tt.Find("可用 小红书 App 或 微信 扫码登录"); !ok {
		t.Fatalf("no hint; texts %q", tt.Texts())
	}
	shot(t, tt, "xhs-signin-qr.png")

	click("导入 Cookie")
	if p.qr.cancel != nil || !p.authByCookie {
		t.Fatal("the code still polls under 导入 Cookie")
	}
	polls := fake.pollCount()
	p.cookieDraft = "a1=x; webId=y"
	click("保存会话")
	env.wait(t, "the refusal", func() bool { return !p.importing && p.authErr != "" })
	if !strings.HasPrefix(p.authErr, "这段内容里没有 web_session") || !p.authOpen {
		t.Fatalf("authErr=%q open=%v", p.authErr, p.authOpen)
	}
	shot(t, tt, "xhs-signin-cookie.png")

	p.cookieDraft = "curl 'https://edith.xiaohongshu.com/api/sns/web/v2/user/me' \\\n  -b 'a1=x; web_session=member'"
	click("保存会话")
	env.wait(t, "the sign-in", func() bool { return !p.authOpen })
	if _, ok := tt.Find("已登录小红书：Alice"); fake.cookie != "a1=x; web_session=member" || !p.authInfo.SignedIn || !ok {
		t.Fatalf("cookie=%q auth=%+v texts=%q", fake.cookie, p.authInfo, tt.Texts())
	}
	if fake.pollCount() != polls {
		t.Fatalf("the code polled %d more times behind 导入 Cookie", fake.pollCount()-polls)
	}

	// Opened again, the dialog starts on the code.
	p.authInfo = plugin.AuthInfo{}
	a.pluginOpenAuth(p)
	if p.authByCookie || p.qr.cancel == nil {
		t.Fatal("the dialog didn't open on the code")
	}
}

type xhsWebQRPlugin struct {
	plugin.BaseInstance
	mu         sync.Mutex
	lastCookie string
	signedIn   bool
}

func (f *xhsWebQRPlugin) ImportCookie(raw string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Contains(raw, "web_session=visitor") {
		return errors.New("Error: 这段 Cookie 是未登录（访客）状态，请先在小红书网页上登录，再复制")
	}
	if !strings.Contains(raw, "web_session=member") {
		return errors.New("Error: 这段内容里没有 web_session")
	}
	f.lastCookie = raw
	f.signedIn = true
	return nil
}

func (f *xhsWebQRPlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.signedIn {
		return plugin.AuthInfo{SignedIn: true, UserID: "u9", Nickname: "小红薯"}, nil
	}
	return plugin.AuthInfo{SignedIn: false, IsGuest: true}, nil
}

// #1243: XHS WebQR readiness keys on auth cookies (ignoring volatile guest
// updates), ignores guest web_session quietly while waiting for scan, captures
// all XHS cookies once signed in, and falls back to WebQR on 安全验证 / 人机验证.
func TestPluginXHSWebQRCookieWatcherAndFallback1243(t *testing.T) {
	if _, ready := pluginWebCookiesReady("xhs", "xiaohongshu.com", "a1=abc; webId=def", "", true, map[string]string{"a1": "abc", "webId": "def"}); ready {
		t.Fatal("XHS WebQR must not be ready without web_session")
	}
	sig1, ready1 := pluginWebCookiesReady("xhs", "xiaohongshu.com", "a1=abc; ets=1; web_session=visitor1", "", true, map[string]string{"a1": "abc", "ets": "1", "web_session": "visitor1"})
	sig2, ready2 := pluginWebCookiesReady("xhs", "xiaohongshu.com", "a1=abc; ets=2; web_session=visitor1", "", true, map[string]string{"a1": "abc", "ets": "2", "web_session": "visitor1"})
	if !ready1 || !ready2 || sig1 != sig2 {
		t.Fatalf("volatile cookies should not alter XHS WebQR sig: (%q,%v) vs (%q,%v)", sig1, ready1, sig2, ready2)
	}
	sig3, ready3 := pluginWebCookiesReady("xhs", "xiaohongshu.com", "a1=abc; web_session=member1; id_token=tok1", "", true, map[string]string{"a1": "abc", "web_session": "member1", "id_token": "tok1"})
	if !ready3 || sig3 == sig1 {
		t.Fatalf("member web_session should produce a new sig: %q vs %q", sig3, sig1)
	}
	for _, msg := range []string{"小红书要求先完成安全验证", "触发人机验证", "触发了风控", "40352"} {
		if !pluginQRFallbackToWeb(msg) {
			t.Fatalf("pluginQRFallbackToWeb(%q) = false, want true", msg)
		}
	}

	env := newPluginTestEnv(t)
	a := env.a
	fake := &xhsWebQRPlugin{}
	m := plugin.Manifest{
		ID:           "xhs",
		Label:        "小红书",
		Capabilities: []string{plugin.CapHome, plugin.CapQRLogin, plugin.CapCookieAuth},
		Network:      plugin.NetworkPolicy{BaseURL: "https://edith.xiaohongshu.com"},
		Auth:         &plugin.AuthSpec{LoginURL: "https://www.xiaohongshu.com/login"},
	}
	fake.BaseInstance = plugin.BaseInstance{M: m}
	p := newPluginApp("xhs", m, fake, nil, "")
	a.plugins = map[string]*pluginApp{"xhs": p}
	p.authOpen = true
	p.authByWeb = true

	var (
		mu    sync.Mutex
		phase int
	)
	origRead := pluginReadWebCookiesFn
	t.Cleanup(func() { pluginReadWebCookiesFn = origRead })
	pluginReadWebCookiesFn = func(_ *mygo.Session, _ []string, _ string) ([]mygo.Cookie, error) {
		mu.Lock()
		ph := phase
		mu.Unlock()
		if ph == 0 {
			return []mygo.Cookie{
				{Name: "a1", Value: "a1dev", Domain: ".xiaohongshu.com"},
				{Name: "web_session", Value: "visitor1", Domain: ".xiaohongshu.com", HTTPOnly: true},
			}, nil
		}
		return []mygo.Cookie{
			{Name: "a1", Value: "a1dev", Domain: ".xiaohongshu.com"},
			{Name: "webId", Value: "wid1", Domain: ".xiaohongshu.com"},
			{Name: "id_token", Value: "idtok1", Domain: ".xiaohongshu.com", HTTPOnly: true},
			{Name: "web_session", Value: "member1", Domain: ".xiaohongshu.com", HTTPOnly: true},
		}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	gen := p.qr.webGen
	live := func() bool { return ctx.Err() == nil && a.pluginAlive(p) && p.qr.webGen == gen && p.authOpen && p.authByWeb }
	post := func(fn func()) { a.post(func() { if live() { fn() } }) }
	a.pluginStartWebCookieWatcher(ctx, p, mygo.NewEphemeralSession(), gen, live, post)

	// Phase 0 (guest web_session): watcher rejects quietly without showing a red error.
	drainPostedUntil(t, a, 3*time.Second, func() bool {
		return p.qr.webStatus == "请使用手机扫码或完成登录，成功后将自动导入" && !p.qr.webBusy
	})
	if p.qr.webErr != "" {
		t.Fatalf("guest web_session must not set webErr, got %q", p.qr.webErr)
	}

	// Phase 1 (member web_session + a1 + webId + id_token): watcher signs in automatically.
	mu.Lock()
	phase = 1
	mu.Unlock()
	drainPostedUntil(t, a, 5*time.Second, func() bool { return !p.authOpen && p.authInfo.SignedIn })
	fake.mu.Lock()
	gotCookie := fake.lastCookie
	fake.mu.Unlock()
	for _, want := range []string{"a1=a1dev", "webId=wid1", "id_token=idtok1", "web_session=member1"} {
		if !strings.Contains(gotCookie, want) {
			t.Fatalf("imported WebQR cookie %q missing %q", gotCookie, want)
		}
	}
}
