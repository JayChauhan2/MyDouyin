package plugin

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// xhsSite is a TLS stand-in for every *.xiaohongshu.com host. It hands out
// sessions the way the live site does (2026-12-18): activate answers a
// visitor session in the body and as Set-Cookie on .xiaohongshu.com, and
// user/me goes by the first web_session the request carries.
type xhsSite struct {
	srv        *httptest.Server
	confirm    xhsConfirm   // how a confirmed QR sign-in hands over the account's session
	statusLag  atomic.Int32 // status replies code_status 1 this many times after userinfo says 2
	stall      string       // a host that takes requests and never answers
	verifyPath string       // path that replies HTTP 461 with Verifytype: 124

	mu       sync.Mutex
	sent     []xhsSent
	visitors atomic.Int32
}

type xhsSent struct {
	host, path string
	sessions   []string
	hasA1      bool
}

// xhsConfirm is where the account's session comes from once the phone
// confirms a QR sign-in.
type xhsConfirm int

const (
	confirmInBody         xhsConfirm = iota // status: code_status 2 and login_info.session
	confirmInBodyAndCookie                   // the same, and a Set-Cookie
	confirmCookieOnly                        // status: success, no code_status, a Set-Cookie (#1153)
	confirmUserinfoCookie                    // userinfo's Set-Cookie; status says nothing
	confirmNever                             // nothing anywhere: the account stays a visitor
)

func (c xhsConfirm) String() string {
	return [...]string{"inBody", "inBodyAndCookie", "cookieOnly", "userinfoCookie", "never"}[c]
}

func newXHSSite(t *testing.T, confirm xhsConfirm) *xhsSite {
	t.Helper()
	s := &xhsSite{confirm: confirm}
	s.srv = httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	s.srv.Config.ErrorLog = log.New(io.Discard, "", 0) // closed instances drop idle TLS conns
	s.srv.StartTLS()
	t.Cleanup(s.srv.Close)
	return s
}

func (s *xhsSite) serve(w http.ResponseWriter, r *http.Request) {
	var sessions []string
	var hasA1 bool
	for _, c := range r.Cookies() {
		if c.Name == "web_session" {
			sessions = append(sessions, c.Value)
		}
		if c.Name == "a1" && c.Value != "" {
			hasA1 = true
		}
	}
	s.mu.Lock()
	s.sent = append(s.sent, xhsSent{r.Host, r.URL.Path, sessions, hasA1})
	verifyPath := s.verifyPath
	s.mu.Unlock()
	if r.Host == s.stall {
		<-r.Context().Done()
		return
	}
	if verifyPath != "" && r.URL.Path == verifyPath {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Verifytype", "124")
		w.WriteHeader(461)
		io.WriteString(w, `{"code":-1,"success":false,"msg":"verify required"}`)
		return
	}
	domainCookie := func(name, value string) {
		w.Header().Add("Set-Cookie", name+"="+value+"; Domain=.xiaohongshu.com; Path=/; Max-Age=31536000")
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/":
		// The real chain gets gid from webprofile once activate's ssk is
		// decrypted; the stand-in cannot mint an ssk, so it sets gid here.
		domainCookie("gid", "device")
		io.WriteString(w, "<html></html>")
	case "/api/sns/web/v1/login/activate":
		v := fmt.Sprintf("visitor-%d", s.visitors.Add(1))
		domainCookie("web_session", v)
		fmt.Fprintf(w, `{"success":true,"code":0,"data":{"session":%q}}`, v)
	case "/api/sns/web/v1/login/qrcode/create":
		io.WriteString(w, `{"success":true,"code":0,"data":{"qr_id":"q1","code":"c1","url":"https://xhslink.com/q"}}`)
	case "/api/qrcode/userinfo":
		if s.confirm == confirmUserinfoCookie {
			domainCookie("web_session", "member")
		}
		io.WriteString(w, `{"success":true,"code":0,"data":{"codeStatus":2}}`)
	case "/api/sns/web/v1/login/qrcode/status":
		if s.statusLag.Add(-1) >= 0 {
			io.WriteString(w, `{"success":true,"code":0,"data":{"code_status":1}}`)
			return
		}
		switch s.confirm {
		case confirmInBody, confirmInBodyAndCookie:
			if s.confirm == confirmInBodyAndCookie {
				domainCookie("web_session", "member")
			}
			io.WriteString(w, `{"success":true,"code":0,"data":{"code_status":2,"login_info":{"session":"member","user_id":"u1"}}}`)
		case confirmCookieOnly:
			domainCookie("web_session", "member")
			io.WriteString(w, `{"success":true,"code":0,"msg":"成功","data":{}}`)
		default:
			io.WriteString(w, `{"success":true,"code":0,"msg":"成功","data":{}}`)
		}
	case "/api/sns/web/v2/user/me":
		if len(sessions) > 0 && sessions[0] == "member" {
			io.WriteString(w, `{"success":true,"code":0,"data":{"user_id":"u1","nickname":"CADxwz"}}`)
		} else {
			io.WriteString(w, `{"success":true,"code":0,"data":{"guest":true,"user_id":"g1"}}`)
		}
	default:
		io.WriteString(w, `{"success":true,"code":0,"data":{}}`)
	}
}

// take returns and forgets the requests seen so far.
func (s *xhsSite) take() []xhsSent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.sent
	s.sent = nil
	return out
}

// open starts an xhs instance on the real hostnames, all routed to the site.
func (s *xhsSite) open(t *testing.T, profileDir string) *scriptInstance {
	t.Helper()
	sub, err := fs.Sub(builtinFS, "builtin/xhs")
	if err != nil {
		t.Fatal(err)
	}
	m, err := readManifestFromFS(sub, true, "")
	if err != nil {
		t.Fatal(err)
	}
	cp, err := compilePluginFS(m, sub)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := newScriptInstance(m, RuntimeConfig{BaseURL: m.Network.BaseURL, ProfileDir: profileDir, Direct: true}, nil, cp)
	if err != nil {
		t.Fatal(err)
	}
	addr := s.srv.Listener.Addr().String()
	inst.net.tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	inst.net.tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	t.Cleanup(func() { _ = inst.Close() })
	return inst
}

// wantOnlySession fails unless every request that carried a session carried
// only the given value, and the edith API calls carried it. (Copies imported
// for the other hosts also reach edith, so the value may repeat.)
func wantOnlySession(t *testing.T, step string, sent []xhsSent, session string) {
	t.Helper()
	edith := 0
	for _, r := range sent {
		if r.host == "edith.xiaohongshu.com" {
			edith++
		} else if len(r.sessions) == 0 {
			continue
		}
		if len(r.sessions) == 0 || slices.ContainsFunc(r.sessions, func(s string) bool { return s != session }) {
			t.Errorf("%s: %s%s sent web_session %v, want only %q", step, r.host, r.path, r.sessions, session)
		}
	}
	if edith == 0 {
		t.Errorf("%s: no edith request", step)
	}
}

func xhsSignedIn(t *testing.T, step string, inst *scriptInstance) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a, err := inst.AuthStatus(ctx)
	if err != nil || !a.SignedIn || a.Nickname != "CADxwz" {
		t.Fatalf("%s: auth %+v %v", step, a, err)
	}
}

// A QR sign-in replaces the visitor session everywhere, wherever the site
// hands the account's session over: every worker and every signed-in feature
// then sends it alone, and so does a restart. #1153: the status reply said
// success without a code_status, which failed a sign-in that had worked.
func TestXHSQRLoginKeepsTheAccountSession(t *testing.T) {
	for _, confirm := range []xhsConfirm{confirmInBody, confirmInBodyAndCookie, confirmCookieOnly, confirmUserinfoCookie} {
		t.Run(confirm.String(), func(t *testing.T) {
			site := newXHSSite(t, confirm)
			dir := t.TempDir()
			inst := site.open(t, dir)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			start, err := inst.QRSessionStart(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if site.visitors.Load() != 1 {
				t.Fatalf("visitor activations before sign-in = %d, want 1", site.visitors.Load())
			}
			site.take()
			poll, err := inst.QRSessionPoll(ctx, start.SessionID)
			if err != nil || poll.Status != "confirmed" || poll.Account != "CADxwz" {
				t.Fatalf("poll: %+v %v", poll, err)
			}
			xhsSignedIn(t, "after sign-in", inst)
			site.take()

			// Several workers at once, across the signed-in features.
			var wg sync.WaitGroup
			errs := make(chan error, 8)
			for i := range 8 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					var err error
					switch i % 3 {
					case 0:
						var a AuthInfo
						if a, err = inst.AuthStatus(ctx); err == nil && !a.SignedIn {
							err = fmt.Errorf("signed out: %+v", a)
						}
					case 1:
						_, err = inst.BrowseCatalog(ctx, BrowseQuery{Kind: "me", Page: 1})
					default:
						var chans []ChannelSpec
						if chans, err = inst.Channels(ctx); err == nil && !slices.ContainsFunc(chans, func(c ChannelSpec) bool { return c.ID == "me" }) {
							err = fmt.Errorf("no 我 channel: %+v", chans)
						}
					}
					errs <- err
				}()
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					t.Fatal(err)
				}
			}
			wantOnlySession(t, "signed-in features", site.take(), "member")

			// Restart: a new instance reads the same profile.
			if err := inst.Close(); err != nil {
				t.Fatal(err)
			}
			again := site.open(t, dir)
			xhsSignedIn(t, "after restart", again)
			if _, err := again.HomeFeed(ctx, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := again.BrowseCatalog(ctx, BrowseQuery{Kind: "me", Page: 1}); err != nil {
				t.Fatal(err)
			}
			sent := site.take()
			wantOnlySession(t, "after restart", sent, "member")
			if slices.ContainsFunc(sent, func(r xhsSent) bool { return strings.HasSuffix(r.path, "/login/activate") }) {
				t.Error("restart ran the visitor activation again")
			}
		})
	}
}

// The status endpoint can still say "scanned" right after userinfo says
// confirmed (live, 2026-12-19): the QR stays valid and the next poll signs in.
func TestXHSQRLoginWaitsForALaggingStatus(t *testing.T) {
	site := newXHSSite(t, confirmInBody)
	site.statusLag.Store(1)
	inst := site.open(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start, err := inst.QRSessionStart(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if poll, err := inst.QRSessionPoll(ctx, start.SessionID); err != nil || poll.Status != "scanned" {
		t.Fatalf("first poll: %+v %v", poll, err)
	}
	if poll, err := inst.QRSessionPoll(ctx, start.SessionID); err != nil || poll.Status != "confirmed" || poll.Account != "CADxwz" {
		t.Fatalf("second poll: %+v %v", poll, err)
	}
	xhsSignedIn(t, "after sign-in", inst)
}

// Confirmed on the phone, but the site never hands an account session over:
// the dialog waits a few polls, then says so and offers the Cookie import,
// and the plugin is not left believing it signed in.
func TestXHSQRLoginSaysWhenNoSessionArrives(t *testing.T) {
	site := newXHSSite(t, confirmNever)
	inst := site.open(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start, err := inst.QRSessionStart(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var poll QRSessionPoll
	for range 10 {
		if poll, err = inst.QRSessionPoll(ctx, start.SessionID); err != nil || poll.Status != "scanned" {
			break
		}
	}
	if err != nil || poll.Status != "failed" || !strings.Contains(poll.Message, "没有下发登录态") || !strings.Contains(poll.Message, "导入 Cookie") {
		t.Fatalf("poll: %+v %v", poll, err)
	}
	if a, err := inst.AuthStatus(ctx); err != nil || a.SignedIn {
		t.Fatalf("auth after a failed sign-in: %+v %v", a, err)
	}
}

// The code is the web's: one https link that the 小红书 app and WeChat both
// open, so the dialog offers both.
func TestXHSQRCodeOffersAppAndWeChat(t *testing.T) {
	site := newXHSSite(t, confirmInBody)
	inst := site.open(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start, err := inst.QRSessionStart(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if start.QRURL != "https://xhslink.com/q" || !strings.Contains(start.Hint, "微信") {
		t.Fatalf("start: %+v", start)
	}
}

// A pasted browser cookie replaces the visitor session the site set on
// .xiaohongshu.com instead of being sent after it.
func TestXHSImportedCookieReplacesVisitorSession(t *testing.T) {
	site := newXHSSite(t, confirmInBody)
	inst := site.open(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := inst.HomeFeed(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if site.visitors.Load() != 1 {
		t.Fatalf("visitor activations = %d, want 1", site.visitors.Load())
	}
	site.take()
	if err := inst.ImportCookie("a1=" + strings.Repeat("a", 52) + "; web_session=member"); err != nil {
		t.Fatal(err)
	}
	xhsSignedIn(t, "after import", inst)
	if _, err := inst.HomeFeed(ctx, ""); err != nil {
		t.Fatal(err)
	}
	wantOnlySession(t, "after import", site.take(), "member")
}

// #1153: the cookie can be pasted as the browser gives it: a Copy as cURL
// (bash or cmd), a Cookie header, or an exported JSON list.
func TestXHSImportsCookieAsTheBrowserCopiesIt(t *testing.T) {
	a1 := strings.Repeat("a", 52)
	for name, paste := range map[string]string{
		"curl bash": "curl 'https://edith.xiaohongshu.com/api/sns/web/v2/user/me' \\\n  -H 'accept: application/json' \\\n  -b 'a1=" + a1 + "; web_session=member; xsecappid=xhs-pc-web' \\\n  -H 'origin: https://www.xiaohongshu.com'",
		"curl cmd":  "curl ^\"https://edith.xiaohongshu.com/api/sns/web/v2/user/me^\" ^\n  -H ^\"accept: application/json^\" ^\n  -b ^\"a1=" + a1 + "; web_session=member^\" ^\n  -H ^\"origin: https://www.xiaohongshu.com^\"",
		"header":    "Cookie: a1=" + a1 + "; web_session=member",
		"json":      `[{"name":"a1","value":"` + a1 + `"},{"name":"web_session","value":"member"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			inst := newXHSSite(t, confirmInBody).open(t, t.TempDir())
			if err := inst.ImportCookie(paste); err != nil {
				t.Fatal(err)
			}
			xhsSignedIn(t, "after import", inst)
		})
	}
}

// A cookie that isn't signed in is refused with the reason, and leaves the
// plugin signed out rather than believing it.
func TestXHSRefusesACookieThatIsNotSignedIn(t *testing.T) {
	for paste, want := range map[string]string{
		"a1=" + strings.Repeat("a", 52) + "; web_session=visitor-9": "未登录（访客）",
		"a1=" + strings.Repeat("a", 52) + "; webId=x":               "没有 web_session",
	} {
		inst := newXHSSite(t, confirmInBody).open(t, t.TempDir())
		err := inst.ImportCookie(paste)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("import %q: %v, want %q", paste, err, want)
		}
		t.Logf("shown: %v", err)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if a, err := inst.AuthStatus(ctx); err != nil || a.SignedIn {
			t.Fatalf("auth after a refused cookie: %+v %v", a, err)
		}
		cancel()
	}
}

// #1098: a security host that takes requests and never answers (dropped by a
// filter on the user's network) held the cold-start chain, which waits on it
// six times. The QR code never appeared within the dialog's 20 s and 自检's
// home feed ran past its 12 s, though neither needs that host to answer.
func TestXHSStalledSecurityHostHoldsNeitherQRNorHomeFeed(t *testing.T) {
	site := newXHSSite(t, confirmInBody)
	site.stall = "as.xiaohongshu.com"
	inst := site.open(t, t.TempDir())

	var wg sync.WaitGroup
	wg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second) // pluginStartQR
		defer cancel()
		if _, err := inst.QRSessionStart(ctx); err != nil {
			t.Errorf("QRSessionStart: %v", err)
		}
	})
	wg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second) // verifyPluginAsync
		defer cancel()
		if rep := Verify(ctx, inst, true); !rep.OK {
			t.Errorf("Verify: %+v", rep.Steps)
		}
	})
	wg.Wait()
	if site.visitors.Load() == 0 {
		t.Error("no visitor session was activated")
	}
}

// #1243: Windows Chrome/Edge DevTools copy formats (cmd cURL with ^ escapes
// and escaped interior quotes, bash ANSI-C $'...', PowerShell WebRequestSession
// & Headers, multiline Request Headers, Application->Cookies TSV, and minimal
// web_session-only cookie) must all import and verify cleanly.
func TestXHSImportsCookieWindowsDevToolsFormats1243(t *testing.T) {
	a1 := strings.Repeat("b", 52)
	cases := map[string]string{
		"curl cmd escaped percent and inner quote": "curl ^\"https://edith.xiaohongshu.com/api/sns/web/v2/user/me^\" ^\r\n" +
			"  -H ^\"accept: application/json, text/plain, */*^\" ^\r\n" +
			"  -b ^\"a1=" + a1 + "; unread=^%7B^%22ub^%22^%3A^%22694^%22^%7D; foo=^\\^\"bar^\\^\"; web_session=member^\" ^\r\n" +
			"  -H ^\"origin: https://www.xiaohongshu.com^\"",
		"curl cmd single line": "curl ^\"https://edith.xiaohongshu.com/api/sns/web/v2/user/me^\" -b ^\"a1=" + a1 + "; web_session=member^\"",
		"curl bash ansi-c":     "curl 'https://edith.xiaohongshu.com/api/sns/web/v2/user/me' \\\n  -b $'a1=" + a1 + "; web_session=member'",
		"curl bash posix quote": "curl 'https://edith.xiaohongshu.com/api/sns/web/v2/user/me' \\\n  -H 'cookie: note='\\''hi'\\''; a1=" + a1 + "; web_session=member'",
		"powershell cookies": "$session = New-Object Microsoft.PowerShell.Commands.WebRequestSession\r\n" +
			"$session.Cookies.Add((New-Object System.Net.Cookie(\"a1\", \"" + a1 + "\", \"/\", \".xiaohongshu.com\")))\r\n" +
			"$session.Cookies.Add((New-Object System.Net.Cookie(\"web_session\", \"member\", \"/\", \".xiaohongshu.com\")))\r\n" +
			"Invoke-WebRequest -UseBasicParsing -Uri \"https://edith.xiaohongshu.com/api/sns/web/v2/user/me\" -WebSession $session",
		"powershell headers": "Invoke-WebRequest -Uri \"https://edith.xiaohongshu.com/api/sns/web/v2/user/me\" -Headers @{\r\n" +
			"  \"accept\"=\"application/json\"\r\n" +
			"  \"cookie\"=\"a1=" + a1 + "; web_session=member\"\r\n}",
		"multiline request headers": "GET /api/sns/web/v2/user/me HTTP/2\r\n" +
			"accept: application/json\r\n" +
			"cookie: a1=" + a1 + "; web_session=member\r\n" +
			"origin: https://www.xiaohongshu.com",
		"devtools two-line header": "accept\r\napplication/json\r\ncookie\r\na1=" + a1 + "; web_session=member\r\norigin\r\nhttps://www.xiaohongshu.com",
		"devtools cookies tsv": "a1\t" + a1 + "\t.xiaohongshu.com\t/\t2027-12-22T00:00:00.000Z\t54\t\t\tMedium\r\n" +
			"web_session\tmember\t.xiaohongshu.com\t/\t2027-12-22T00:00:00.000Z\t50\t✓\t✓\tNone\tMedium",
		"quoted raw cookie": `"a1=` + a1 + `; web_session=member"`,
		"web_session only":  "web_session=member",
	}
	for name, paste := range cases {
		t.Run(name, func(t *testing.T) {
			inst := newXHSSite(t, confirmInBody).open(t, t.TempDir())
			if err := inst.ImportCookie(paste); err != nil {
				t.Fatalf("ImportCookie: %v", err)
			}
			xhsSignedIn(t, "after import", inst)
		})
	}
}

// #1243: a failed Cookie import calls logoutSession(), wiping KV and cookies.
// A subsequent QR login must reboot the security chain (instead of skipping
// ensureSession due to a stale in-memory bootedAt), send a1 to as.xiaohongshu.com,
// and complete login cleanly.
func TestXHSQRLoginRebootsAfterFailedCookieImport1243(t *testing.T) {
	site := newXHSSite(t, confirmInBody)
	inst := site.open(t, t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := inst.HomeFeed(ctx, ""); err != nil {
		t.Fatalf("HomeFeed: %v", err)
	}
	if site.visitors.Load() != 1 {
		t.Fatalf("initial activations = %d, want 1", site.visitors.Load())
	}

	// Failed guest cookie import clears KV and cookies via logoutSession().
	if err := inst.ImportCookie("a1=" + strings.Repeat("c", 52) + "; web_session=visitor-99"); err == nil {
		t.Fatal("expected visitor cookie import to fail")
	}
	site.take()

	// Next QR login must re-activate instead of sending bare unbootstrapped QR requests.
	start, err := inst.QRSessionStart(ctx)
	if err != nil {
		t.Fatalf("QRSessionStart after failed import: %v", err)
	}
	if site.visitors.Load() < 2 {
		t.Fatalf("activations after logout+qrStart = %d, want >= 2", site.visitors.Load())
	}
	sent := site.take()
	sawASWithA1 := false
	for _, r := range sent {
		if r.host == "as.xiaohongshu.com" && r.path == "/api/sec/v1/scripting" && r.hasA1 {
			sawASWithA1 = true
		}
	}
	if !sawASWithA1 {
		t.Fatalf("expected as.xiaohongshu.com /api/sec/v1/scripting to carry a1 cookie; sent=%+v", sent)
	}
	poll, err := inst.QRSessionPoll(ctx, start.SessionID)
	if err != nil || poll.Status != "confirmed" || poll.Account != "CADxwz" {
		t.Fatalf("QRSessionPoll: %+v %v", poll, err)
	}
	xhsSignedIn(t, "after rebooted QR sign-in", inst)
}

// #1243: HTTP 461/Verifytype on QR create, userinfo poll, or status finalize
// surfaces a clear security-verification error promptly so Desktop can fall
// back to embedded WebView login instead of looping indefinitely.
func TestXHSQRLoginVerify461SurfacesSecurityError1243(t *testing.T) {
	t.Run("qrcode/create 461", func(t *testing.T) {
		site := newXHSSite(t, confirmInBody)
		site.verifyPath = "/api/sns/web/v1/login/qrcode/create"
		inst := site.open(t, t.TempDir())
		_, err := inst.QRSessionStart(t.Context())
		if err == nil || !strings.Contains(err.Error(), "安全验证") {
			t.Fatalf("QRSessionStart err = %v, want 安全验证", err)
		}
	})

	t.Run("qrcode/userinfo 461 fails after two polls", func(t *testing.T) {
		site := newXHSSite(t, confirmInBody)
		inst := site.open(t, t.TempDir())
		start, err := inst.QRSessionStart(t.Context())
		if err != nil {
			t.Fatalf("QRSessionStart: %v", err)
		}
		site.mu.Lock()
		site.verifyPath = "/api/qrcode/userinfo"
		site.mu.Unlock()
		p1, err := inst.QRSessionPoll(t.Context(), start.SessionID)
		if err != nil || p1.Status != "waiting" {
			t.Fatalf("poll 1 = %+v %v, want waiting", p1, err)
		}
		p2, err := inst.QRSessionPoll(t.Context(), start.SessionID)
		if err != nil || p2.Status != "failed" || !strings.Contains(p2.Message, "安全验证") {
			t.Fatalf("poll 2 = %+v %v, want failed with 安全验证", p2, err)
		}
	})

	t.Run("qrcode/status 461 fails immediately", func(t *testing.T) {
		site := newXHSSite(t, confirmInBody)
		inst := site.open(t, t.TempDir())
		start, err := inst.QRSessionStart(t.Context())
		if err != nil {
			t.Fatalf("QRSessionStart: %v", err)
		}
		site.mu.Lock()
		site.verifyPath = "/api/sns/web/v1/login/qrcode/status"
		site.mu.Unlock()
		p1, err := inst.QRSessionPoll(t.Context(), start.SessionID)
		if err != nil || p1.Status != "failed" || !strings.Contains(p1.Message, "安全验证") {
			t.Fatalf("poll = %+v %v, want failed with 安全验证", p1, err)
		}
	})
}

// #1243: XHS manifest must declare the real web login page for embedded WebQR
// instead of the JSON API endpoint, and clear only auth cookies on logout.
func TestXHSManifestAuthSpec1243(t *testing.T) {
	sub, err := fs.Sub(builtinFS, "builtin/xhs")
	if err != nil {
		t.Fatal(err)
	}
	m, err := readManifestFromFS(sub, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := m.EffectiveLoginURL(); got != "https://www.xiaohongshu.com/login" {
		t.Fatalf("EffectiveLoginURL = %q, want https://www.xiaohongshu.com/login", got)
	}
	if !m.ShouldClearWebQRCookie("xiaohongshu.com", "web_session", ".xiaohongshu.com") {
		t.Fatal("web_session must be cleared on logout")
	}
	if !m.ShouldClearWebQRCookie("xiaohongshu.com", "id_token", ".xiaohongshu.com") {
		t.Fatal("id_token must be cleared on logout")
	}
	if m.ShouldClearWebQRCookie("xiaohongshu.com", "a1", ".xiaohongshu.com") {
		t.Fatal("device cookie a1 should be preserved across WebQR logout")
	}
	if m.ShouldClearWebQRCookie("xiaohongshu.com", "gid", ".xiaohongshu.com") {
		t.Fatal("device cookie gid should be preserved across WebQR logout")
	}
}
