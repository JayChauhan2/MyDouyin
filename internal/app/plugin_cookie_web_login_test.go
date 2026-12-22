package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"douyin/internal/plugin"
)

type fakeCookieWebPlugin struct {
	emptyPluginInstance
	mu              sync.Mutex
	signedIn        bool
	nickname        string
	userID          string
	lastCookie      string
	importCalls     int
	authStatusCalls int
	authFailLeft    int
	authFailErr     error
	channelCalls    int
	browseCalls     int
	guestCards      []plugin.CatalogCard
	signedInCards   []plugin.CatalogCard
	guestChannels   []plugin.ChannelSpec
	signedInChans   []plugin.ChannelSpec
	requireTwitterK bool
}

func newTwitterCookieWebManifest() plugin.Manifest {
	return plugin.Manifest{
		ID:      "twitter",
		Name:    "MyTwitter",
		Label:   "推特",
		Version: "0.1.0",
		Layout:  plugin.LayoutWaterfall,
		Network: plugin.NetworkPolicy{
			BaseURL:  "https://x.com",
			LoginURL: "https://x.com/i/flow/login?redirect_after_login=%2F",
		},
		Capabilities: []string{
			plugin.CapHome,
			plugin.CapCatalog,
			plugin.CapSearch,
			plugin.CapDetail,
			plugin.CapCookieAuth,
			plugin.CapComments,
			plugin.CapInteract,
		},
		Channels: []plugin.ChannelSpec{
			{ID: "explore", Title: "发现", Kind: "grid"},
		},
		Open: plugin.OpenMatcher{
			URLHosts: []string{"x.com", "twitter.com"},
		},
	}
}

func (f *fakeCookieWebPlugin) AuthStatus(context.Context) (plugin.AuthInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authStatusCalls++
	if f.authFailLeft > 0 {
		f.authFailLeft--
		if f.authFailErr != nil {
			return plugin.AuthInfo{}, f.authFailErr
		}
		return plugin.AuthInfo{SignedIn: false, IsGuest: true}, nil
	}
	if f.signedIn {
		return plugin.AuthInfo{
			SignedIn: true,
			Nickname: pluginFirstNonEmpty(f.nickname, "@jack"),
			UserID:   pluginFirstNonEmpty(f.userID, "u12"),
		}, nil
	}
	return plugin.AuthInfo{SignedIn: false, IsGuest: true}, nil
}

func (f *fakeCookieWebPlugin) ImportCookie(raw string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.importCalls++
	if f.requireTwitterK && (!strings.Contains(raw, "auth_token=") || !strings.Contains(raw, "ct0=")) {
		return errors.New("Error: missing auth_token or ct0")
	}
	f.lastCookie = raw
	f.signedIn = true
	return nil
}

func (f *fakeCookieWebPlugin) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signedIn = false
	f.lastCookie = ""
	return nil
}

func (f *fakeCookieWebPlugin) Channels(context.Context) ([]plugin.ChannelSpec, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.channelCalls++
	if f.signedIn && len(f.signedInChans) > 0 {
		return slicesClone(f.signedInChans), nil
	}
	if len(f.guestChannels) > 0 {
		return slicesClone(f.guestChannels), nil
	}
	return slicesClone(f.M.Channels), nil
}

func (f *fakeCookieWebPlugin) BrowseCatalog(_ context.Context, q plugin.BrowseQuery) (plugin.BrowsePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.browseCalls++
	if f.signedIn {
		return plugin.BrowsePage{Cards: append([]plugin.CatalogCard(nil), f.signedInCards...), Page: q.Page}, nil
	}
	return plugin.BrowsePage{Cards: append([]plugin.CatalogCard(nil), f.guestCards...), Page: q.Page}, nil
}

func registerFakeCookieWebTwitter(t *testing.T, a *app, fake *fakeCookieWebPlugin) plugin.Manifest {
	t.Helper()
	m := newTwitterCookieWebManifest()
	reg := a.ensurePluginRegistry()
	reg.RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(m)
	return m
}

func TestPluginCookieFromInputAllFiveFormats(t *testing.T) {
	futureExp := time.Now().Add(24 * time.Hour).Unix()
	pastExp := time.Now().Add(-24 * time.Hour).Unix()

	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "raw Cookie header prefix",
			raw:  "Cookie: auth_token=tok123; ct0=csrf456",
			want: "auth_token=tok123; ct0=csrf456",
		},
		{
			name: "raw pairs without prefix",
			raw:  "auth_token=tok123; ct0=csrf456",
			want: "auth_token=tok123; ct0=csrf456",
		},
		{
			name: "DevTools Copy as cURL bash",
			raw: "curl 'https://x.com/i/api/graphql/HomeTimeline' \\\n" +
				"  -H 'accept: */*' \\\n" +
				"  -b 'auth_token=bash_tok; ct0=bash_ct0' \\\n" +
				"  -H 'x-csrf-token: bash_ct0'",
			want: "auth_token=bash_tok; ct0=bash_ct0",
		},
		{
			name: "DevTools Copy as cURL Windows cmd",
			raw: "curl.exe ^\"https://x.com/i/api/graphql/HomeTimeline^\" ^\r\n" +
				"  -H ^\"accept: */*^\" ^\r\n" +
				"  -H ^\"cookie: auth_token=win_tok; ct0=win_ct0^\"",
			want: "auth_token=win_tok; ct0=win_ct0",
		},
		{
			name: "DevTools Copy as fetch with escaped quotes",
			raw: `fetch("https://x.com/i/api/graphql/HomeTimeline", {
  "headers": {
    "accept": "*/*",
    "cookie": "auth_token=fetch_tok; ct0=fetch_ct0; twid=\"u=42\""
  },
  "method": "GET"
});`,
			want: `auth_token=fetch_tok; ct0=fetch_ct0; twid="u=42"`,
		},
		{
			name: "DevTools Copy as Node.js fetch without cookie returns empty",
			raw: `await fetch("https://x.com/i/api/graphql/HomeTimeline", {
  "headers": {
    "accept": "*/*"
  }
});`,
			want: "",
		},
		{
			name: "Cookie-Editor JSON array",
			raw:  `[{"name":"auth_token","value":"json_tok","domain":".x.com"},{"name":"ct0","value":"json_ct0","domain":".x.com"}]`,
			want: "auth_token=json_tok; ct0=json_ct0",
		},
		{
			name: "Cookie-Editor JSON wrapper object",
			raw:  `{"cookies":[{"name":"auth_token","value":"wrap_tok"},{"name":"ct0","value":"wrap_ct0"}]}`,
			want: "auth_token=wrap_tok; ct0=wrap_ct0",
		},
		{
			name: "Netscape cookies.txt keeps #HttpOnly_ and filters expired rows",
			raw: "# Netscape HTTP Cookie File\n" +
				"# https://curl.se/docs/http-cookies.html\n" +
				"#HttpOnly_.x.com\tTRUE\t/\tTRUE\t" + strconv.FormatInt(futureExp, 10) + "\tauth_token\tnetscape_tok\n" +
				".x.com\tTRUE\t/\tTRUE\t0\tct0\tnetscape_ct0\n" +
				".x.com\tTRUE\t/\tTRUE\t" + strconv.FormatInt(pastExp, 10) + "\texpired_sess\tstale_val\n",
			want: "auth_token=netscape_tok; ct0=netscape_ct0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pluginCookieFromInput(tc.raw); got != tc.want {
				t.Fatalf("pluginCookieFromInput() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPluginCookieFromInputWindowsDevTools1243(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "Windows cmd cURL with ^% escapes and escaped inner quotes before web_session",
			raw: "curl ^\"https://edith.xiaohongshu.com/api/sns/web/v2/user/me^\" ^\r\n" +
				"  -H ^\"accept: application/json, text/plain, */*^\" ^\r\n" +
				"  -b ^\"a1=a1tok; unread=^%7B^%22ub^%22^%3A^%22694^%22^%7D; foo=^\\^\"bar^\\^\"; web_session=040069member^\" ^\r\n" +
				"  -H ^\"origin: https://www.xiaohongshu.com^\"",
			want: `a1=a1tok; unread=%7B%22ub%22%3A%22694%22%7D; foo="bar"; web_session=040069member`,
		},
		{
			name: "Windows cmd cURL single line",
			raw:  `curl ^"https://edith.xiaohongshu.com/api/sns/web/v2/user/me^" -b ^"a1=a1tok; web_session=040069member^"`,
			want: "a1=a1tok; web_session=040069member",
		},
		{
			name: "Bash cURL with ANSI-C $'...' quoting",
			raw:  "curl 'https://edith.xiaohongshu.com/api/sns/web/v2/user/me' \\\n  -b $'a1=a1tok; web_session=040069member'",
			want: "a1=a1tok; web_session=040069member",
		},
		{
			name: "Bash cURL with POSIX escaped single quote",
			raw:  "curl 'https://edith.xiaohongshu.com/api/sns/web/v2/user/me' \\\n  -H 'cookie: note='\\''hi'\\''; web_session=040069member'",
			want: "note='hi'; web_session=040069member",
		},
		{
			name: "Windows Copy as PowerShell WebRequestSession cookies",
			raw: "$session = New-Object Microsoft.PowerShell.Commands.WebRequestSession\r\n" +
				"$session.Cookies.Add((New-Object System.Net.Cookie(\"a1\", \"a1tok\", \"/\", \".xiaohongshu.com\")))\r\n" +
				"$session.Cookies.Add((New-Object System.Net.Cookie(\"web_session\", \"040069member\", \"/\", \".xiaohongshu.com\")))\r\n" +
				"Invoke-WebRequest -UseBasicParsing -Uri \"https://edith.xiaohongshu.com/api/sns/web/v2/user/me\" -WebSession $session",
			want: "a1=a1tok; web_session=040069member",
		},
		{
			name: "Windows Copy as PowerShell Headers cookie",
			raw: "Invoke-WebRequest -Uri \"https://edith.xiaohongshu.com/api/sns/web/v2/user/me\" -Headers @{\r\n" +
				"  \"accept\"=\"application/json\"\r\n" +
				"  \"cookie\"=\"a1=a1tok; web_session=040069member\"\r\n}",
			want: "a1=a1tok; web_session=040069member",
		},
		{
			name: "Multiline HTTP Request Headers block",
			raw: "GET /api/sns/web/v2/user/me HTTP/2\r\n" +
				"accept: application/json\r\n" +
				"cookie: a1=a1tok; web_session=040069member\r\n" +
				"origin: https://www.xiaohongshu.com",
			want: "a1=a1tok; web_session=040069member",
		},
		{
			name: "Chrome DevTools two-line Headers copy",
			raw:  "accept\r\napplication/json\r\ncookie\r\na1=a1tok; web_session=040069member\r\norigin\r\nhttps://www.xiaohongshu.com",
			want: "a1=a1tok; web_session=040069member",
		},
		{
			name: "Chrome DevTools Application Cookies TSV (must not be misparsed as Netscape)",
			raw: "a1\ta1tok\t.xiaohongshu.com\t/\t2027-12-22T00:00:00.000Z\t54\t\t\tMedium\r\n" +
				"web_session\t040069member\t.xiaohongshu.com\t/\t2027-12-22T00:00:00.000Z\t50\t✓\t✓\tNone\tMedium",
			want: "a1=a1tok; web_session=040069member",
		},
		{
			name: "Quoted raw cookie string",
			raw:  `"a1=a1tok; web_session=040069member"`,
			want: "a1=a1tok; web_session=040069member",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pluginCookieFromInput(tc.raw); got != tc.want {
				t.Fatalf("pluginCookieFromInput() = %q, want %q", got, tc.want)
			}
		})
	}

	xhsM := plugin.Manifest{ID: "xhs"}
	if _, _, ok := pluginDetectClipboardCookie(xhsM, "a1=a1tok; webId=wid123"); ok {
		t.Fatal("XHS clipboard auto-sense should ignore cookies without web_session")
	}
	ps := "$session.Cookies.Add((New-Object System.Net.Cookie(\"a1\", \"a1tok\", \"/\", \".xiaohongshu.com\")))\n" +
		"$session.Cookies.Add((New-Object System.Net.Cookie(\"web_session\", \"040069member\", \"/\", \".xiaohongshu.com\")))"
	if got, _, ok := pluginDetectClipboardCookie(xhsM, ps); !ok || got != "a1=a1tok; web_session=040069member" {
		t.Fatalf("pluginDetectClipboardCookie(xhs PowerShell) = (%q, %v)", got, ok)
	}
}

func TestPluginSupportsCookieWebLogin(t *testing.T) {
	twitter := newTwitterCookieWebManifest()
	if !pluginSupportsCookieWebLogin(twitter) {
		t.Fatal("expected twitter manifest with https loginUrl to support cookie web login")
	}

	dongpian := plugin.Manifest{
		ID:           "dongpian",
		Capabilities: []string{plugin.CapCookieAuth, plugin.CapAISearch},
		Network:      plugin.NetworkPolicy{BaseURL: "https://www.dongpian.ai"},
	}
	if pluginSupportsCookieWebLogin(dongpian) {
		t.Fatal("expected dongpian without loginUrl not to use cookie web login")
	}

	xhs := plugin.Manifest{
		ID:           "xhs",
		Capabilities: []string{plugin.CapCookieAuth, plugin.CapQRLogin},
		Network:      plugin.NetworkPolicy{LoginURL: "https://www.xiaohongshu.com/login"},
	}
	if pluginSupportsCookieWebLogin(xhs) {
		t.Fatal("expected QR-login plugin not to use cookie web login")
	}

	httpOnly := twitter
	httpOnly.Network.LoginURL = "http://x.com/i/flow/login"
	if pluginSupportsCookieWebLogin(httpOnly) {
		t.Fatal("expected non-https loginUrl to be rejected")
	}
}

func TestPluginCookieWebPageOptions(t *testing.T) {
	sess := &mygo.Session{}
	dirty := mygo.PageOptions{
		Session:          sess,
		UserAgent:        pluginWebUserAgent,
		PreloadScript:    "window.SchemaDataExtractor = {};",
		PreloadAllFrames: true,
	}

	mac := pluginCookieWebPageOptions(dirty, "darwin")
	if mac.UserAgent != "" {
		t.Fatalf("darwin UserAgent = %q, want empty (native WKWebView Safari UA)", mac.UserAgent)
	}
	if mac.UserAgentSuffix != safariUA {
		t.Fatalf("darwin UserAgentSuffix = %q, want %q", mac.UserAgentSuffix, safariUA)
	}
	if mac.PreloadScript != "" || mac.PreloadAllFrames {
		t.Fatalf("darwin must not inject preload scripts into OAuth frames: script=%q allFrames=%v", mac.PreloadScript, mac.PreloadAllFrames)
	}
	if mac.Session != sess {
		t.Fatal("darwin lost Session")
	}

	win := pluginCookieWebPageOptions(dirty, "windows")
	if win.UserAgent != ytVerifyFirefoxUA {
		t.Fatalf("windows UserAgent = %q, want %q", win.UserAgent, ytVerifyFirefoxUA)
	}
	if win.PreloadScript != "" || win.PreloadAllFrames {
		t.Fatalf("windows must not inject preload scripts: script=%q allFrames=%v", win.PreloadScript, win.PreloadAllFrames)
	}
	if win.Session != sess {
		t.Fatal("windows lost Session")
	}
}

func TestPluginRewriteBlockedLoginRedirectAndPopupAllowlist(t *testing.T) {
	cases := []struct {
		raw     string
		wantURL string
		wantBlk bool
	}{
		{
			raw:     "x-safari-https://redirect.x.com/i/flow/login",
			wantURL: "https://x.com/i/flow/login?redirect_after_login=%2F",
			wantBlk: true,
		},
		{
			raw:     "x-safari-https://redirect.x.com/i/flow/login?lang=en",
			wantURL: "https://x.com/i/flow/login?lang=en&redirect_after_login=%2F",
			wantBlk: true,
		},
		{
			raw:     "x-safari-https://redirect.x.com/i/flow/login?redirect_after_login=%2Fhome",
			wantURL: "https://x.com/i/flow/login?redirect_after_login=%2Fhome",
			wantBlk: true,
		},
		{
			raw:     "X-SAFARI-HTTPS://redirect.x.com/home",
			wantURL: "https://x.com/home?redirect_after_login=%2F",
			wantBlk: true,
		},
		{
			raw:     "x-safari-https://other.example.com/foo",
			wantURL: "",
			wantBlk: true,
		},
		{
			raw:     "twitter://login",
			wantURL: "",
			wantBlk: true,
		},
		{
			raw:     "https://x.com/i/flow/login?redirect_after_login=%2F",
			wantURL: "",
			wantBlk: false,
		},
		{
			raw:     "about:blank",
			wantURL: "",
			wantBlk: false,
		},
	}
	for _, tc := range cases {
		gotURL, gotBlk := pluginRewriteBlockedLoginRedirect(tc.raw)
		if gotURL != tc.wantURL || gotBlk != tc.wantBlk {
			t.Errorf("pluginRewriteBlockedLoginRedirect(%q) = (%q, %v), want (%q, %v)",
				tc.raw, gotURL, gotBlk, tc.wantURL, tc.wantBlk)
		}
	}

	tw := newTwitterCookieWebManifest()
	for _, allowed := range []string{
		"about:blank",
		"https://x.com/i/oauth2/authorize",
		"https://twitter.com/i/flow/login",
		"https://accounts.google.com/o/oauth2/v2/auth",
		"https://lh3.googleusercontent.com/a/test",
		"https://ssl.gstatic.com/accounts/static/test.js",
		"https://appleid.apple.com/auth/authorize",
		"https://www.icloud.com/auth",
	} {
		if !pluginAllowCookieLoginPopup(tw, allowed) {
			t.Errorf("expected popup URL %q to be allowed", allowed)
		}
	}
	for _, denied := range []string{
		"http://x.com/login",
		"x-safari-https://redirect.x.com/i/flow/login",
		"https://evil.example.com/phish",
	} {
		if pluginAllowCookieLoginPopup(tw, denied) {
			t.Errorf("expected popup URL %q to be denied", denied)
		}
	}
}

func TestPluginDetectClipboardCookie(t *testing.T) {
	tw := newTwitterCookieWebManifest()
	dp := plugin.Manifest{ID: "dongpian", Capabilities: []string{plugin.CapCookieAuth}}

	if _, _, ok := pluginDetectClipboardCookie(tw, "https://x.com/elonmusk/status/1869987654321098765"); ok {
		t.Fatal("plain URL must not trigger clipboard cookie detection")
	}
	if _, _, ok := pluginDetectClipboardCookie(tw, "short"); ok {
		t.Fatal("short text must not trigger clipboard cookie detection")
	}
	if _, _, ok := pluginDetectClipboardCookie(tw, "ct0=only_csrf_token_here"); ok {
		t.Fatal("twitter cookie without auth_token must not trigger detection")
	}
	cs, sum, ok := pluginDetectClipboardCookie(tw, "Cookie: auth_token=t123456; ct0=c654321")
	if !ok || cs != "auth_token=t123456; ct0=c654321" || sum != "已识别 auth_token + ct0" {
		t.Fatalf("twitter clipboard detect = (%q, %q, %v)", cs, sum, ok)
	}

	if _, _, ok := pluginDetectClipboardCookie(dp, "hello world no cookies here"); ok {
		t.Fatal("plain text without cookies must not trigger detection")
	}
	cs, sum, ok = pluginDetectClipboardCookie(dp, `[{"name":"sid","value":"abc123"},{"name":"uid","value":"42"}]`)
	if !ok || cs != "sid=abc123; uid=42" || sum != "已识别 2 项 Cookie" {
		t.Fatalf("generic JSON clipboard detect = (%q, %q, %v)", cs, sum, ok)
	}
}

func TestPluginCookieWebPollStatePreLoadSnapshotAndTransientAuthRetries(t *testing.T) {
	now := time.Now()
	fake := &fakeCookieWebPlugin{requireTwitterK: true}
	fake.M = newTwitterCookieWebManifest()
	domains := pluginCookieWebDomains(fake.M)
	if len(domains) != 2 || domains[0] != "x.com" || domains[1] != "twitter.com" {
		t.Fatalf("expected [x.com twitter.com], got %v", domains)
	}

	var curCookies []mygo.Cookie
	listFn := func(domain string) ([]mygo.Cookie, error) {
		if domain == "x.com" {
			return curCookies, nil
		}
		return nil, nil
	}

	var poll pluginCookieWebPollState

	// 1. Pre-LoadURL snapshot on empty store lets a fast sign-in succeed on the very first tick.
	poll.snapshot(listFn, domains, now)

	// 2. Partial guest ct0 arrives: ImportCookie fails once, then caches lastRejectedCookieFP so it won't spam.
	curCookies = []mygo.Cookie{
		{Name: "guest_id", Value: "v1", Expires: now.Add(time.Hour)},
		{Name: "ct0", Value: "guest_csrf", Expires: now.Add(time.Hour)},
		{Name: "expired", Value: "old", Expires: now.Add(-time.Hour)},
	}
	_, signedIn, _, _ := poll.step(context.Background(), fake, listFn, domains, false, now, nil)
	if signedIn || fake.importCalls != 1 {
		t.Fatalf("partial cookie should attempt once and fail: signedIn=%v calls=%d", signedIn, fake.importCalls)
	}
	_, signedIn, _, _ = poll.step(context.Background(), fake, listFn, domains, false, now, nil)
	if signedIn || fake.importCalls != 1 {
		t.Fatalf("unchanged rejected cookie fingerprint must not spam retries: signedIn=%v calls=%d", signedIn, fake.importCalls)
	}

	// 3. auth_token arrives after OAuth redirect, but AuthStatus hits 2 transient proxy errors before succeeding on attempt 3!
	fake.authFailLeft = 2
	fake.authFailErr = errors.New("transient proxy timeout")
	curCookies = append(curCookies, mygo.Cookie{Name: "auth_token", Value: "live_auth_token", Expires: now.Add(time.Hour)})

	_, signedIn, _, err := poll.step(context.Background(), fake, listFn, domains, false, now, nil)
	if signedIn || err == nil {
		t.Fatalf("attempt 1 should fail transiently: signedIn=%v err=%v", signedIn, err)
	}
	_, signedIn, _, err = poll.step(context.Background(), fake, listFn, domains, false, now, nil)
	if signedIn || err == nil {
		t.Fatalf("attempt 2 should fail transiently: signedIn=%v err=%v", signedIn, err)
	}
	info, signedIn, _, err := poll.step(context.Background(), fake, listFn, domains, false, now, nil)
	if err != nil || !signedIn || !info.SignedIn || info.Nickname != "@jack" {
		t.Fatalf("attempt 3 should recover and sign in, got info=%+v signedIn=%v err=%v", info, signedIn, err)
	}
	if strings.Contains(fake.lastCookie, "expired=") {
		t.Fatalf("expired cookie leaked into imported string: %q", fake.lastCookie)
	}

	// 4. After 3 consecutive AuthStatus failures on a new fingerprint, automatic retries pause while manual check still runs.
	fake.authFailLeft = 5
	fake.authFailErr = errors.New("still failing")
	curCookies = []mygo.Cookie{
		{Name: "ct0", Value: "csrf_2", Expires: now.Add(time.Hour)},
		{Name: "auth_token", Value: "auth_2", Expires: now.Add(time.Hour)},
	}
	for i := 0; i < pluginCookieWebMaxAutoAuthRetries; i++ {
		_, signedIn, _, _ = poll.step(context.Background(), fake, listFn, domains, false, now, nil)
		if signedIn {
			t.Fatalf("attempt %d unexpectedly signed in", i+1)
		}
	}
	callsAfterCap := fake.authStatusCalls
	_, signedIn, _, _ = poll.step(context.Background(), fake, listFn, domains, false, now, nil)
	if signedIn || fake.authStatusCalls != callsAfterCap {
		t.Fatalf("expected auto retry pause after %d failures: calls=%d want=%d", pluginCookieWebMaxAutoAuthRetries, fake.authStatusCalls, callsAfterCap)
	}
	// Manual check ("检测登录") bypasses the auto cap.
	fake.authFailLeft = 0
	info, signedIn, _, err = poll.step(context.Background(), fake, listFn, domains, true, now, nil)
	if err != nil || !signedIn || !info.SignedIn {
		t.Fatalf("manual check should bypass auto retry cap: info=%+v signedIn=%v err=%v", info, signedIn, err)
	}
}

func TestPluginCookieWebDialogDefaultsAndNoExternalBrowserButton(t *testing.T) {
	origAvail := pluginCookieWebViewAvailableFn
	origHasWin := pluginCookieHasWindowFn
	t.Cleanup(func() {
		pluginCookieWebViewAvailableFn = origAvail
		pluginCookieHasWindowFn = origHasWin
	})
	pluginCookieWebViewAvailableFn = func() bool { return true }
	pluginCookieHasWindowFn = func(*app) bool { return true }

	env := newPluginTestEnv(t)
	fake := &fakeCookieWebPlugin{
		guestCards: []plugin.CatalogCard{{ID: "1", Title: "Guest tweet", ContentKind: plugin.ContentKindGallery}},
	}
	registerFakeCookieWebTwitter(t, env.a, fake)
	env.tt.SetSize(1400, 960)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()

	// 1. Open auth dialog: defaults directly to "内置网页" with ONLY 2 tabs (NO "账号登录" and NO "浏览器打开").
	env.a.pluginOpenAuth(p)
	env.tt.Frame()
	if p.cookieWeb.tab != pluginCookieTabWeb {
		t.Fatalf("default tab = %v, want pluginCookieTabWeb", p.cookieWeb.tab)
	}
	for _, want := range []string{"内置网页", "导入凭证", "刷新", "检测登录"} {
		if !env.tt.HasText(want) {
			t.Fatalf("missing %q in web tab, got %q", want, env.tt.Texts())
		}
	}
	for _, forbidden := range []string{"账号登录", "账号 / 邮箱 / 手机号", "浏览器打开"} {
		if env.tt.HasText(forbidden) {
			t.Fatalf("unexpected %q in web tab: %q", forbidden, env.tt.Texts())
		}
	}

	// 2. Switch to "导入凭证": still NO "账号登录" and NO "浏览器打开".
	if err := env.tt.Click("导入凭证"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if p.cookieWeb.tab != pluginCookieTabImport {
		t.Fatalf("tab = %v, want pluginCookieTabImport", p.cookieWeb.tab)
	}
	if env.tt.HasText("账号登录") || env.tt.HasText("浏览器打开") {
		t.Fatalf("unexpected removed UI in import tab: %q", env.tt.Texts())
	}

	// 3. Switch back to "内置网页".
	if err := env.tt.Click("内置网页"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	if p.cookieWeb.tab != pluginCookieTabWeb {
		t.Fatalf("tab = %v, want pluginCookieTabWeb", p.cookieWeb.tab)
	}

	// 4. Close dialog and verify dongpian keeps its classic dialog without 2-tab web auth UI.
	env.a.pluginEscape()
	env.tt.Frame()
	dm, ok := env.a.ensurePluginRegistry().Manifest("dongpian")
	if !ok {
		t.Fatal("dongpian manifest missing")
	}
	registerEmptyPlugin(env.a, dm)
	env.a.switchMode(pluginMode("dongpian"))
	dp := env.a.activePlugin()
	env.a.pluginOpenAuth(dp)
	env.tt.Frame()
	if env.tt.HasText("账号登录") || env.tt.HasText("内置网页") || env.tt.HasText("导入凭证") {
		t.Fatalf("dongpian should keep classic cookie dialog, got %q", env.tt.Texts())
	}
	if !env.tt.HasText("当前状态：匿名直连（免登录即可浏览全库影视、短剧与多线路播放）") {
		t.Fatalf("dongpian classic dialog text missing: %q", env.tt.Texts())
	}
}

func TestPluginClipboardAutoSenseAndWaterfallReloadOnSignInAndSignOut(t *testing.T) {
	origAvail := pluginCookieWebViewAvailableFn
	origClip := pluginAuthClipboardReadFn
	t.Cleanup(func() {
		pluginCookieWebViewAvailableFn = origAvail
		pluginAuthClipboardReadFn = origClip
	})
	pluginCookieWebViewAvailableFn = func() bool { return false }
	pluginAuthClipboardReadFn = func() string {
		return "curl 'https://x.com/i/api/graphql/HomeTimeline' -H 'cookie: auth_token=clip_tok; ct0=clip_ct0'"
	}

	env := newPluginTestEnv(t)
	fake := &fakeCookieWebPlugin{
		requireTwitterK: true,
		nickname:        "@elonmusk",
		guestCards: []plugin.CatalogCard{
			{ID: "g1", Title: "Guest public post", Description: "Guest public post", ContentKind: plugin.ContentKindGallery},
		},
		signedInCards: []plugin.CatalogCard{
			{ID: "s1", Title: "Signed-in For You post", Description: "Signed-in For You post", ContentKind: plugin.ContentKindGallery},
		},
		guestChannels: []plugin.ChannelSpec{
			{ID: "explore", Title: "发现", Kind: "grid"},
		},
		signedInChans: []plugin.ChannelSpec{
			{ID: "explore", Title: "发现", Kind: "grid"},
			{ID: "me", Title: "我", Kind: "grid"},
		},
	}
	registerFakeCookieWebTwitter(t, env.a, fake)
	env.tt.SetSize(1400, 960)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()

	// Guest waterfall loads first.
	env.wait(t, "guest waterfall loaded", func() bool {
		return env.tt.HasText("Guest public post")
	})

	// Open auth dialog -> WebView unavailable defaults directly to "导入凭证" with clipboard banner!
	env.a.pluginOpenAuth(p)
	env.tt.Frame()
	if p.cookieWeb.tab != pluginCookieTabImport {
		t.Fatalf("expected 导入凭证 default when WebView unavailable, got %v", p.cookieWeb.tab)
	}
	if !env.tt.HasText("检测到剪贴板中已有可用登录凭证") || !env.tt.HasText("已识别 auth_token + ct0") {
		t.Fatalf("clipboard auto-sense banner missing: %q", env.tt.Texts())
	}

	// 1-click sign-in imports cookies and immediately reloads the waterfall feed & channels!
	if err := env.tt.Click("一键导入登录"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "signed in and waterfall reloaded", func() bool {
		return !p.authOpen && p.authInfo.SignedIn && env.tt.HasText("Signed-in For You post")
	})
	if fake.lastCookie != "auth_token=clip_tok; ct0=clip_ct0" {
		t.Fatalf("imported cookie = %q", fake.lastCookie)
	}

	// Open signed-in account card and click "退出登录" -> waterfall immediately reloads back to guest posts!
	env.a.pluginOpenAuth(p)
	env.tt.Frame()
	if !env.tt.HasText("重新登录") || !env.tt.HasText("退出登录") || !env.tt.HasText("@elonmusk") {
		t.Fatalf("signed-in compact card missing expected controls: %q", env.tt.Texts())
	}
	if err := env.tt.Click("退出登录"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "logged out and guest waterfall reloaded", func() bool {
		return !p.authInfo.SignedIn && !p.logoutBusy && env.tt.HasText("Guest public post")
	})
}

func TestPluginCookieFileImportNetscape(t *testing.T) {
	origAvail := pluginCookieWebViewAvailableFn
	origOpen := pluginOpenCookieFileDialogFn
	t.Cleanup(func() {
		pluginCookieWebViewAvailableFn = origAvail
		pluginOpenCookieFileDialogFn = origOpen
	})
	pluginCookieWebViewAvailableFn = func() bool { return false }

	futureExp := time.Now().Add(48 * time.Hour).Unix()
	pastExp := time.Now().Add(-48 * time.Hour).Unix()
	cookiePath := filepath.Join(t.TempDir(), "cookies.txt")
	content := "# Netscape HTTP Cookie File\n" +
		"#HttpOnly_.x.com\tTRUE\t/\tTRUE\t" + strconv.FormatInt(futureExp, 10) + "\tauth_token\tfile_auth_tok\n" +
		".x.com\tTRUE\t/\tTRUE\t0\tct0\tfile_ct0_val\n" +
		".x.com\tTRUE\t/\tTRUE\t" + strconv.FormatInt(pastExp, 10) + "\told_cookie\texpired\n"
	if err := os.WriteFile(cookiePath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	pluginOpenCookieFileDialogFn = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{cookiePath}, nil
	}

	env := newPluginTestEnv(t)
	fake := &fakeCookieWebPlugin{
		requireTwitterK: true,
		nickname:        "@fileuser",
		guestCards:      []plugin.CatalogCard{{ID: "g1", Title: "Before file import", ContentKind: plugin.ContentKindGallery}},
		signedInCards:   []plugin.CatalogCard{{ID: "s1", Title: "After file import", ContentKind: plugin.ContentKindGallery}},
	}
	registerFakeCookieWebTwitter(t, env.a, fake)
	env.tt.SetSize(1400, 960)
	env.a.switchMode(pluginMode("twitter"))
	p := env.a.activePlugin()

	env.wait(t, "initial guest feed", func() bool { return env.tt.HasText("Before file import") })
	env.a.pluginOpenAuth(p)
	env.tt.Frame()
	if err := env.tt.Click("从文件导入…"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "signed in via cookies.txt and reloaded", func() bool {
		return !p.authOpen && p.authInfo.SignedIn && env.tt.HasText("After file import")
	})
	if fake.lastCookie != "auth_token=file_auth_tok; ct0=file_ct0_val" {
		t.Fatalf("imported cookie from file = %q", fake.lastCookie)
	}
}
