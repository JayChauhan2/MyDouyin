package dy

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/atomicfile"
)

// Writes (likes, saves, 稍后再看, bullet comments, shares) go through Web,
// a Douyin page of the app's own, logged in there by the user's scan: its
// scripts add what a write needs, the signature, the ticket guard's headers
// and x-tt-session-dtrait, which binds the session to the device it was
// made on. Never send a write from Go with the session's cookies: Douyin
// answers 用户未登录 and logs the session out everywhere (2026-11-16, a
// login was lost so). Nor touch the page's natives before a write: with
// Headers.prototype and XMLHttpRequest.prototype hooked to read what the
// SDK adds, the page's own fetch got 403 and the session died with it
// (2026-11-16 20:54, a second login lost).
type Web interface {
	// Eval runs js, the body of an async function, in the page once its
	// scripts are up, and returns the JSON of what it returns.
	Eval(ctx context.Context, js string) ([]byte, error)
	// Load goes to url, and lays the page out, hidden under the app, while
	// layout: what a script finds by its place needs it.
	Load(ctx context.Context, url string, layout bool) error
	// Cookies are the page's douyin.com cookies.
	Cookies() ([]Cookie, error)
}

// Cookie is a cookie as cookies.json keeps it.
type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Expires  int64  `json:"expires"`
	Secure   bool   `json:"secure"`
	HTTPOnly bool   `json:"httpOnly"`
	LocalWeb bool   `json:"localWeb,omitempty"` // session issued in Android's WebView
}

// LoggedIn tells whether cookies hold a login.
func LoggedIn(cs []Cookie) bool {
	for _, ck := range cs {
		if ck.Name == "sessionid" && ck.Value != "" {
			return true
		}
	}
	return false
}

// SetWeb gives the client the page its writes go through.
func (c *Client) SetWeb(w Web) { c.web = w }

// SaveCookies keeps cs as the client's login, in cookies.json too.
func (c *Client) SaveCookies(cs []Cookie) error {
	b, _ := json.Marshal(cs)
	c.cookieSaveMu.Lock()
	defer c.cookieSaveMu.Unlock()
	if bytes.Equal(b, c.savedCookies) && c.login.Load() != nil {
		return nil
	}
	file, err := c.cookieFilePath()
	if err != nil {
		return err
	}
	if err := writePrivate(file, b); err != nil {
		return err
	}
	c.savedCookies = b
	l := loginFromCookies(cs)
	c.login.Store(&l)
	c.needAnon.Store(false)
	c.generalVerifyUntil.Store(0)
	return nil
}

// Logout forgets the login, its cookies and ticket guard material; the
// client goes on anonymous.
func (c *Client) Logout() error {
	c.cookieSaveMu.Lock()
	c.savedCookies = nil
	c.cookieSaveMu.Unlock()
	for _, f := range []func() (string, error){c.cookieFilePath, c.guardFilePath} {
		if p, err := f(); err == nil {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	c.login.Store(nil)
	c.generalVerifyUntil.Store(0)
	if !c.loadCachedDevice() {
		c.needAnon.Store(true)
	}
	return nil
}

// writePrivate writes a file only the user reads, whole or not at all.
func writePrivate(path string, b []byte) error {
	return atomicfile.Write(path, b, 0o600)
}

// writeGate serializes page-backed requests while giving interactive user actions
// (like, collect, comment like, reply expansion) priority over background
// watch-history flushes so a batch never blocks a click.
var writeGate = func() *pageGate {
	g := &pageGate{}
	g.cond = sync.NewCond(&g.mu)
	return g
}()

type pageGate struct {
	mu          sync.Mutex
	cond        *sync.Cond
	busy        bool
	interactive int
}

func (g *pageGate) lock(interactive bool) {
	g.mu.Lock()
	if interactive {
		g.interactive++
		for g.busy {
			g.cond.Wait()
		}
		g.interactive--
	} else {
		for g.busy || g.interactive > 0 {
			g.cond.Wait()
		}
	}
	g.busy = true
	g.mu.Unlock()
}

func (g *pageGate) unlock() {
	g.mu.Lock()
	g.busy = false
	g.cond.Broadcast()
	g.mu.Unlock()
}

var (
	errNoWeb = errors.New("要先扫码登录抖音")
	// ErrNeedLogin is a write Douyin refused for want of a login.
	ErrNeedLogin = errors.New("抖音说没登录，请重新扫码登录")
	// ErrVerifyPassport is a write Douyin's gateway held for the account's
	// identity verification (短信 or 扫码): HTTP 200, an empty body, and
	// x-tt-verify-passport-decision with account_flow "verify" (#260).
	// Retrying from the hidden page only meets it again: the user has to
	// pass it in a page they see.
	ErrVerifyPassport = errors.New("抖音要求先完成身份验证（短信或扫码）")
)

// PassportError is ErrVerifyPassport with the write it held and Douyin's raw
// x-tt-verify-passport-decision header, which drives the passport verification
// UI on a visible Douyin page before Resend sends the write again.
type PassportError struct {
	Scene    string // the endpoint Douyin verifies for, as its decision names it
	Decision string // raw x-tt-verify-passport-decision JSON header
	c        *Client
	js       string
}

func (e *PassportError) Error() string        { return ErrVerifyPassport.Error() }
func (e *PassportError) Is(target error) bool { return target == ErrVerifyPassport }

// CanResend is false for IM. Its protobuf send must stay under user control.
func (e *PassportError) CanResend() bool { return e.c != nil && e.js != "" }

// Resend sends the held write once more from the page, as it is now, and
// returns Douyin's answer when it took it. It does not wait for writeGate:
// it runs while the verification panel holds the page, and Douyin's SDK
// may keep the fetch pending until the user is through, as long as ctx.
func (e *PassportError) Resend(ctx context.Context) ([]byte, error) {
	if !e.CanResend() || e.c.web == nil {
		return nil, errNoWeb
	}
	b, err := e.c.web.Eval(ctx, e.js)
	if err != nil {
		return nil, err
	}
	r, err := parseWriteReply(b)
	if err != nil {
		return nil, err
	}
	text, err := r.outcome()
	switch pe, _ := err.(*PassportError); {
	case err == nil:
		e.c.syncCookies()
	case pe != nil:
		pe.c, pe.js = e.c, e.js
	case err == errRetry:
		err = fmt.Errorf("抖音没接受（HTTP %d）：%.200s", r.HTTP, r.Text)
	}
	return text, err
}

// writeReply is what the page reports of a write's answer: only the
// reply's own status_code counts, it may nest others, as
// user_collect_count's.
type writeReply struct {
	HTTP     int
	Code     *int
	Text     string
	Passport string // x-tt-verify-passport-decision, when Douyin sent one
}

func parseWriteReply(b []byte) (writeReply, error) {
	var r writeReply
	err := json.Unmarshal(b, &r)
	return r, err
}

// outcome is the reply's text when Douyin took the write, or why not;
// errRetry for an answer worth trying again.
func (r writeReply) outcome() ([]byte, error) {
	switch {
	case r.HTTP == 200 && r.Code != nil && *r.Code == 0:
		return []byte(r.Text), nil
	case r.Code != nil && *r.Code == 8:
		return nil, ErrNeedLogin
	}
	if pe := passportDecision(r.Passport); pe != nil {
		return nil, pe
	}
	return nil, errRetry
}

func passportDecision(raw string) *PassportError {
	var d struct {
		Flow  string `json:"account_flow"`
		Event struct {
			Scene string `json:"verify_scene"`
		} `json:"event_params"`
	}
	if raw != "" && json.Unmarshal([]byte(raw), &d) == nil && d.Flow == "verify" {
		return &PassportError{Scene: d.Event.Scene, Decision: raw}
	}
	return nil
}

var errRetry = errors.New("retry")

const (
	form           = "application/x-www-form-urlencoded; charset=UTF-8"
	writeHost      = "https://www-hj.douyin.com"
	followEndpoint = "https://www.douyin.com/aweme/v1/web/commit/follow/user/"
)

// write sends a form to a write endpoint.
func (c *Client) write(path, body string) error {
	return c.post(path, "", body, form)
}

// post sends a POST to a write endpoint, with query and a body of type,
// from the page, and saves the cookies it leaves renewed.
func (c *Client) post(path, query, body, typ string) error {
	return c.send(path, query, body, typ, 3)
}

// send is post, tried up to tries times, with interactive priority and cookie sync.
func (c *Client) send(path, query, body, typ string, tries int) error {
	return c.sendOpt(path, query, body, typ, tries, true, true)
}

func (c *Client) sendOpt(path, query, body, typ string, tries int, interactive, syncCookie bool) error {
	_, err := c.sendResult(writeHost+path, query, body, typ, tries, interactive, syncCookie)
	return err
}

// Page load can precede signing readiness. Full pages may not expose getStatus.
const waitForSigningJS = `
const signingReady = await (async () => {
  for (let i = 0; ; i++) {
    const sdk = window.ucSecureConsumerSDK;
    const status = sdk && typeof sdk.getStatus === "function" && sdk.getStatus();
    if (document.readyState === "complete" && window.bdms && (!status || status.state === "ready")) return true;
    if (i === 20) return false;
    await new Promise(resolve => setTimeout(resolve, 100));
  }
})();
`

func (c *Client) sendResult(endpoint, query, body, typ string, tries int, interactive, syncCookie bool) ([]byte, error) {
	writeGate.lock(interactive)
	defer writeGate.unlock()
	if c.web == nil {
		return nil, errNoWeb
	}
	params, err := url.ParseQuery(query)
	if err != nil {
		return nil, err
	}
	base := "aid=6383&channel=channel_pc_web&pc_client_type=1&version_code=170400&version_name=17.4.0"
	if endpoint == collectStickerEndpoint {
		base = "aid=1128&channel=channel_pc_web&pc_client_type=1&version_code=290100&version_name=29.1.0"
	}
	if !params.Has("device_platform") {
		base = "device_platform=webapp&" + base
	}
	u := endpoint + "?" + base
	if query != "" {
		u += "&" + query
	}
	args, _ := json.Marshal([]string{u, typ, body})
	// Douyin exposes x-tt-verify-passport-decision to the page across
	// origins (#260's log read it so).
	js := "const [u, type, body] = " + string(args) + ";\n"
	if interactive {
		js += waitForSigningJS + `if (!signingReady) throw new Error("抖音网页签名尚未就绪，请稍后重试");
`
	}
	js += `const r = await fetch(u, { method: "POST", credentials: "include", headers: { "content-type": type }, body });
const t = await r.text();
let code = null;
try { code = JSON.parse(t).status_code; } catch {}
return { http: r.status, code, text: code === 0 ? t : t.slice(0, 300), passport: r.headers.get("x-tt-verify-passport-decision") || "" };`
	var r writeReply
	for try := range tries {
		if try > 0 {
			time.Sleep(time.Second) // a page just loaded may sign only once its scripts settle
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var b []byte
		b, err = c.web.Eval(ctx, js)
		cancel()
		if err == nil {
			r, err = parseWriteReply(b)
		}
		if err != nil {
			continue
		}
		text, out := r.outcome()
		switch pe, _ := out.(*PassportError); {
		case out == nil:
			if syncCookie {
				c.syncCookies()
			}
			return text, nil
		case pe != nil:
			pe.c, pe.js = c, js
			return nil, pe
		case out != errRetry:
			return nil, out
		}
	}
	if err != nil {
		return nil, err
	}
	if endpoint == followEndpoint && r.HTTP == 403 && r.Text == "" {
		return nil, errors.New("抖音拒绝了关注操作（HTTP 403），请在抖音网页确认登录和验证状态后重试")
	}
	return nil, fmt.Errorf("抖音没接受（HTTP %d）：%.200s", r.HTTP, r.Text)
}

// pageGet reads path with query from the page, whose scripts sign it as
// theirs: a read Douyin holds back from the client for its verification
// (ErrVerify) it gives the page once the page has passed it (2026-11-19,
// replies: passed in the page, the client's next ask was held back again).
// Because pageGet runs in the hidden WebView, verifyCenter can intercept fetch
// and mount an invisible captcha modal that holds fetch pending; polling for
// captcha DOM changes and bounding the wait returns ErrVerify promptly instead
// of stalling writeGate for 30s. Douyin's pages always hold a hidden
// iframe#nocaptcha-container (src …/rc-verifycenter/rmc-nocaptcha/…), which is
// no captcha: only the captcha's own iframe (…/verifycenter/captcha/v2) or its
// frameless wrapper counts (2026-11-24, measured on www.douyin.com and signPage).
func (c *Client) pageGet(path, query string) ([]byte, error) {
	writeGate.lock(true)
	defer writeGate.unlock()
	if c.web == nil {
		return nil, ErrVerify
	}
	args, _ := json.Marshal("https://www.douyin.com" + pagePath(path, query))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := c.web.Eval(ctx, "const url = "+string(args)+`;
const capEl = document.getElementById("captcha_container");
const capBefore = capEl ? capEl.childElementCount : 0;
const bodyBefore = document.body ? document.body.childElementCount : 0;
const hasCaptcha = () => {
  if (capEl && capEl.childElementCount > capBefore) return true;
  if (window.__mdSignPage && document.body && document.body.childElementCount > bodyBefore) {
    for (let i = bodyBefore; i < document.body.children.length; i++) {
      const tag = document.body.children[i].tagName;
      if (tag !== "SCRIPT" && tag !== "STYLE" && tag !== "LINK") return true;
    }
  }
  if (document.querySelector(".captcha_verify_container, .vc-captcha-verify-container, #secsdk-captcha-drag-wrapper, iframe[src*='/verifycenter/captcha/'], #vc_captcha_wrapper")) return true;
  return [...document.querySelectorAll("#uc-second-verify *, .second-verify-mask, [class*='second_verify_mask'], [class*='face_auth_mask'], .vc-second-valid-container, .vc-second-valid-mask")].some(el => {
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility === "visible";
  });
};
return await new Promise((resolve, reject) => {
  let done = false;
  const finish = (v) => {
    if (done) return;
    done = true;
    clearInterval(iv);
    clearTimeout(to);
    resolve(v);
  };
  const iv = setInterval(() => {
    if (hasCaptcha()) finish({ http: 200, text: "", verify: true });
  }, 200);
  const to = setTimeout(() => finish({ http: 200, text: "", verify: true }), 10000);
  fetch(url, { credentials: "include" }).then(async (r) => {
    const text = await r.text();
    finish({ http: r.status, text, verifyHeader: r.headers.get("x-vc-bdturing-parameters") || "" });
  }).catch((e) => {
    if (!done) {
      done = true;
      clearInterval(iv);
      clearTimeout(to);
      reject(e);
    }
  });
});`)
	if err != nil {
		return nil, err
	}
	var r struct {
		HTTP         int
		Text         string
		Verify       bool
		VerifyHeader string `json:"verifyHeader"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	switch {
	case r.Verify || strings.TrimSpace(r.VerifyHeader) != "":
		return nil, ErrVerify // hidden page mounted, stalled on, or received verification challenge
	case r.HTTP == 403 && path == videoDetailPath:
		return nil, &VideoForbiddenError{SignedIn: hasLoggedInOrTicketGuardCookie(c.cookies().cookie)}
	case r.HTTP != 200:
		return nil, fmt.Errorf("dy: %s HTTP %d", path, r.HTTP)
	case r.Text == "":
		return nil, ErrVerify // the page is held back too: it has to pass first
	}
	c.syncCookies()
	return []byte(r.Text), nil
}

// pagePath is path with query as the page asks it.
func pagePath(path, query string) string {
	return path + "?device_platform=webapp&aid=6383&channel=channel_pc_web&" + query
}

// SyncCookies saves the page's current douyin.com cookies when they hold a login.
func (c *Client) SyncCookies() {
	if c.web != nil {
		c.syncCookies()
	}
}

// syncCookies saves the page's cookies, which it renews as it goes, while
// they hold the login.
func (c *Client) syncCookies() {
	if cs, err := c.web.Cookies(); err == nil && LoggedIn(cs) {
		c.SaveCookies(cs)
	}
}

// RefreshGuard saves the ticket guard's material (guard.go), which the page
// keeps in its localStorage.
func (c *Client) RefreshGuard() error {
	writeGate.lock(true)
	defer writeGate.unlock()
	if c.web == nil {
		return errNoWeb
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := c.web.Eval(ctx, `const j = (k) => JSON.parse(localStorage.getItem(k) || "null");
const cr = j("security-sdk/s_sdk_crypt_sdk"), s = j("security-sdk/s_sdk_sign_data_key/web_protect"), v = j("security-sdk/s_sdk_server_cert_key");
if (!cr || !s || !v) return null;
const cd = JSON.parse(cr.data), sd = JSON.parse(s.data);
return { ticket: sd.ticket, ts_sign: sd.ts_sign, private_key: cd.ec_privateKey, server_cert: v.cert };`)
	if err != nil {
		return err
	}
	var g guard
	if err := json.Unmarshal(b, &g); err != nil || g.Ticket == "" || g.PrivateKey == "" || g.ServerCert == "" {
		return errors.New("抖音页面里没有签名素材，可能没登录")
	}
	file, err := c.guardFilePath()
	if err != nil {
		return err
	}
	return writePrivate(file, b)
}

// SetLiked likes the video with the given ID, or takes the like back.
func (c *Client) SetLiked(id string, on bool) error {
	return c.write("/aweme/v1/web/commit/item/digg/", fmt.Sprintf("aweme_id=%s&item_type=0&type=%d", id, b2i(on)))
}

func (c *Client) MarkNotInterested(id string) error {
	item := url.Values{"aweme_id": {id}}.Encode()
	return c.sendOpt("/aweme/v1/web/commit/dislike/item/", item, item, form, 1, true, true)
}

func (c *Client) SetRecommended(id string, on bool) error {
	path := "/aweme/v1/web/familiar/recommend/cancel"
	body := url.Values{"item_id": {id}, "type": {"2"}, "source": {"0"}}
	if on {
		path = "/aweme/v1/web/familiar/recommend/submit"
		body.Set("is_friend_recommend", "0")
	}
	return c.post(path, "app_name=douyin_web&device_platform=", body.Encode(), form)
}

// SetSaved saves the item with the given ID (收藏), or takes it out;
// awemeType is its Video.AwemeType, 68 for a 图文 post.
func (c *Client) SetSaved(id string, awemeType int, on bool) error {
	return c.write("/aweme/v1/web/aweme/collect/", fmt.Sprintf("action=%d&aweme_id=%s&aweme_type=%d", b2i(on), id, awemeType))
}

// SetFollowed follows or unfollows a user (type 1 follows, 0 unfollows) through
// the logged-in WebView page and returns the resulting follow_status (0, 1, or 2).
func (c *Client) SetFollowed(uid, _ string, on bool) (int, error) {
	if uid == "" {
		return 0, errors.New("缺少作者 UID")
	}
	body := url.Values{"user_id": {uid}, "type": {strconv.Itoa(b2i(on))}}
	b, err := c.sendResult(followEndpoint, "", body.Encode(), form, 3, true, true)
	if err != nil {
		return 0, err
	}
	return FollowStatus(b, on)
}

// FollowStatus is the follow_status Douyin's answer to commit/follow/user
// gives, checked against on, what was asked.
func FollowStatus(b []byte, on bool) (int, error) {
	var r struct {
		Follow *int `json:"follow_status"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return 0, err
	}
	if r.Follow == nil || *r.Follow < 0 || *r.Follow > 2 {
		return 0, errors.New("抖音未返回有效的关注状态")
	}
	if (*r.Follow != 0) != on {
		return 0, errors.New("抖音未更新关注状态")
	}
	return *r.Follow, nil
}

// SetCommentLiked likes a comment (cid) of the video with the given ID, or
// takes the like back, as the page's heart does: digg_type 1 likes, 2 takes
// back; level 1 is a comment, 3 a reply (read from Douyin's page, 2026-11-16).
func (c *Client) SetCommentLiked(videoID, cid string, reply, on bool) error {
	digg, level := "2", "1"
	if on {
		digg = "1"
	}
	if reply {
		level = "3"
	}
	q := url.Values{"cid": {cid}, "aweme_id": {videoID}, "digg_type": {digg}, "channel_id": {"0"}, "app_name": {"aweme"},
		"item_type": {"0"}, "level": {level}, "enter_from": {"video_detail"}, "previous_page": {"video_detail"}}
	return c.post("/aweme/v1/web/comment/digg", q.Encode(), "", form)
}

// Watched tells Douyin the user watched the video with the given ID, as its
// page does as one plays: into 观看历史, and a play counted. Without it the
// recommend feed brings back what was watched here (2026-11-19).
// authorUID is the author's numeric ID (Video.AuthorUID), awemeType its
// Video.AwemeType.
func (c *Client) Watched(id, authorUID string, awemeType int) error {
	q := url.Values{"author_id": {authorUID}, "aweme_id": {id}}
	if err := c.sendOpt("/aweme/v1/web/history/write/", "", q.Encode(), form, 3, false, false); err != nil {
		return err
	}
	// Best effort, once: Douyin answers most videos' play with nothing, its
	// own page's too (2026-11-19, 3 of 4 from www.douyin.com, fetch and XHR).
	q = url.Values{"aweme_type": {strconv.Itoa(awemeType)}, "item_id": {id}, "play_delta": {"1"}, "source": {"0"}}
	c.sendOpt("/aweme/v2/web/aweme/stats/", "", q.Encode(), form, 1, false, false)
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetWatchLater puts the video with the given ID in 稍后再看, or takes it out.
func (c *Client) SetWatchLater(id string, on bool) error {
	if on {
		body, _ := json.Marshal(map[string]any{"item_to_playinfo": map[string]any{id: map[string]int{"play_duration": 0, "loop_status": 0}}, "action_type": 1})
		return c.post("/aweme/v1/web/watchlater/upsert/", "", string(body), "application/json")
	}
	body, _ := json.Marshal(map[string]any{"remove_item_ids": []string{id}, "remove_type": 0})
	return c.post("/aweme/v1/web/watchlater/remove/", "", string(body), "application/json")
}

// SendDanmaku posts a bullet comment on the video with the given ID, at
// where it plays; everyone watching it sees it. uid is the user's own
// numeric ID (User.UID).
func (c *Client) SendDanmaku(id, uid string, at time.Duration, text string) error {
	q := url.Values{"item_id": {id}, "offset_time": {fmt.Sprint(at.Milliseconds())}, "text": {text}, "user_id": {uid},
		"enter_from": {"video_detail"}, "previous_page": {"video_detail"}}
	return c.post("/aweme/v1/web/danmaku/post_v2/", q.Encode(), "", form)
}

// Sharee is one the share panel offers: an account, or a group chat the
// user is in.
type Sharee struct {
	ID           string // the account's sec_uid, or the group's conversation short ID
	UID          string // the account's numeric user_id, empty for groups
	Name, Avatar string // Name is the user's remark for the account, else its nickname
	Nickname     string // the account's own name, which @mentions use; empty for groups
	Group        bool
}

// ShareFriends lists the accounts and group chats the web page's share panel
// offers, in its order, for the panel shares to no one it does not list
// (#53). The page asks im/spotlight/relation as below and lists, leaving out
// whom remove_share_panel_info names, those shared to lately, then
// sorted_info's, then the followings, mutual ones first (its ShareContent
// chunk, 2026-12-04). Without source=coldup and the time now the recent ones
// never came, and the list was only whom the user follows (#134).
func (c *Client) ShareFriends() ([]Sharee, error) {
	type entry struct {
		SecUID  string `json:"sec_uid"`
		ConvID  string `json:"conv_id"`
		ShortID string `json:"conv_short_id_str"`
	}
	var r struct {
		status
		Recent     []entry  `json:"mix_recent_share_users"`
		Sorted     []entry  `json:"sorted_info"`
		Removed    []entry  `json:"remove_share_panel_info"`
		Followings []imUser `json:"followings"`
	}
	q := fmt.Sprintf("count=50&source=coldup&max_time=%d&min_time=0&need_remove_share_panel=true&need_sorted_info=true&with_fstatus=1", time.Now().UnixMilli())
	if err := c.getJSON("/aweme/v1/web/im/spotlight/relation/", q, &r); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, e := range r.Removed {
		seen[cmp.Or(e.ConvID, e.SecUID)] = true
	}
	var chatted []entry
	var userIDs, groupIDs []string
	take := func(key string, e entry) {
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		chatted = append(chatted, e)
		if e.SecUID != "" {
			userIDs = append(userIDs, e.SecUID)
		} else {
			groupIDs = append(groupIDs, e.ShortID)
		}
	}
	for _, e := range r.Recent {
		take(cmp.Or(e.SecUID, e.ConvID), entry{SecUID: e.SecUID, ShortID: e.ConvID})
	}
	for _, e := range r.Sorted {
		short := cmp.Or(e.ShortID, e.ConvID)
		take(cmp.Or(e.SecUID, short), entry{SecUID: e.SecUID, ShortID: short})
	}
	followingUID := make(map[string]string, len(r.Followings))
	var byStatus [3][]Sharee
	for _, u := range r.Followings {
		if u.SecUID != "" && u.UID != "" {
			followingUID[u.SecUID] = string(u.UID)
		}
		if u.SecUID == "" || seen[u.SecUID] || u.Blocked || u.FollowStatus < 0 || u.FollowStatus > 2 {
			continue
		}
		seen[u.SecUID] = true
		byStatus[u.FollowStatus] = append(byStatus[u.FollowStatus], u.sharee())
	}
	users, err := c.imUsers(userIDs)
	if err != nil {
		return nil, err
	}
	groups, err := c.imGroups(groupIDs)
	if err != nil {
		return nil, err
	}
	var out []Sharee
	for _, e := range chatted {
		if u, ok := users[e.SecUID]; ok && !u.Blocked {
			sh := u.sharee()
			if sh.UID == "" {
				sh.UID = followingUID[e.SecUID]
			}
			out = append(out, sh)
		} else if g, ok := groups[e.ShortID]; ok && e.SecUID == "" {
			out = append(out, g)
		}
	}
	return slices.Concat(out, byStatus[2], byStatus[1], byStatus[0]), nil
}

// PrepareShare loads v's page, where ShareTo shares it from, as its share
// panel opens: by the time a friend is picked the page is there, as on the
// web, rather than loaded then (#134).
func (c *Client) PrepareShare(v Video) error {
	writeGate.lock(true)
	defer writeGate.unlock()
	if c.web == nil {
		return errNoWeb
	}
	pageURL := v.PageURL()
	if pageURL == "" {
		return errors.New("直播间信息还没准备好")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return c.web.Load(ctx, pageURL, false)
}

// ErrShareUnconfirmed is a share whose friend's 分享 may have been pressed in
// the page without Douyin's receipt coming back in time: it may have gone,
// so it is no failure to send again (#993).
var ErrShareUnconfirmed = errors.New("分享结果没确认，可能已经发出，请先到私信里看看再决定是否重发")

// A share loads the video's page, then its script looks for the friend's row
// until shareReceiptWait before its deadline, and presses 分享 only with that
// long left to read Douyin's receipt. The script reads the wall clock: a page
// WebView2 does not show runs its timers late, which stretched waits counted
// in 50 ms steps past the Go deadline, and one deadline shared with the load
// then cut the script after its click, reporting a delivered share as failed
// (#993).
const (
	shareLoadTimeout   = 40 * time.Second
	shareScriptTimeout = 45 * time.Second
	shareReceiptWait   = 20 * time.Second
	shareEvalMargin    = 3 * time.Second // for the script's own answer to come back
)

// ShareTo sends the video or live room to one of ShareFriends in a direct
// message, as the web page's share panel does. With dry it goes as far as
// the message leaving and stops it there, which tests the way without
// sending anything. A 图文 post shares from /note/, a live room from
// live.douyin.com/{webRID}.
func (c *Client) ShareTo(v Video, to Sharee, dry bool) error {
	writeGate.lock(true)
	defer writeGate.unlock()
	if c.web == nil {
		return errNoWeb
	}
	pageURL := v.PageURL()
	if pageURL == "" {
		return errors.New("直播间信息还没准备好")
	}
	loadCtx, cancelLoad := context.WithTimeout(context.Background(), shareLoadTimeout)
	err := c.web.Load(loadCtx, pageURL, true)
	cancelLoad()
	if err != nil {
		return err
	}
	defer c.web.Load(context.Background(), "", false) // hidden again, where it is
	var groupID string
	if to.Group {
		groupID = to.ID
	}
	deadline := time.Now().Add(shareScriptTimeout)
	ctx, cancel := context.WithDeadline(context.Background(), deadline.Add(shareEvalMargin))
	defer cancel()
	args, _ := json.Marshal([]any{to.Name, to.Avatar, dry, v.Live != nil, groupID})
	clock := fmt.Sprintf("const deadline = %d, receiptWait = %d;\n", deadline.UnixMilli(), shareReceiptWait.Milliseconds())
	b, err := c.web.Eval(ctx, "const [name, avatar, dry, live, groupID] = "+string(args)+";\n"+clock+shareJS)
	switch {
	case errors.Is(err, context.DeadlineExceeded) && !dry:
		return ErrShareUnconfirmed // the script ran out of time, maybe past its click
	case err != nil:
		return err
	}
	var r struct {
		Dry     bool
		Clicked bool
		Reply   string
		Receipt *imSendReply
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	switch {
	case r.Receipt != nil && dry:
		return errors.New("演练没拦住发送")
	case r.Receipt != nil:
		if err := r.Receipt.outcome(); err != nil {
			return err
		}
	case r.Clicked && !dry:
		return ErrShareUnconfirmed
	case !dry || !r.Dry:
		return fmt.Errorf("没分享出去：%.200s", r.Reply)
	}
	c.syncCookies()
	return nil
}

// shareJS, in the video's page, opens its share panel as hovering the share
// button does, finds the friend's row, scrolling the list on for rows it has
// not drawn yet, clicks its 分享 and reads what the message's sending (imapi
// /v1/message/send) answered for the same decoder as chat replies.
// Names compare NFKC-folded, without spaces or zero-width marks: the page
// shows "斑斓Lab｜AIGC" for the API's "斑斓Lab | AIGC". A name whose emoji
// the page draws as pictures matches on its text, below an exact one. A row
// whose name the page keeps from before a rename ("李守洲（11.27广州线下" for
// "李守洲（1.15杭州线下") is found by its avatar's file instead. A long list
// scrolled for all its time and never searched (#1061), so the name is
// searched once the first screens miss; the search has missed even the first
// listed (#53), so scrolling the whole list is the fallback.
// A group's row keeps its name in an element of its own beside its member
// count or tag, so every element of a row is compared, not only its children
// (#850), and a name sharing a line only with group badges or counts still
// matches below an unadorned exact label (#1264). A miss says how many
// shareable rows the panel showed, whether the search ran, and whether the
// name was there without a 分享 button.
const shareJS = `
const sleep = (ms) => new Promise(r => setTimeout(r, ms));
const receipt = (http, buffer) => {
  let binary = "";
  for (const byte of new Uint8Array(buffer)) binary += String.fromCharCode(byte);
  return {receipt: {http, body: btoa(binary)}};
};
const norm = (s) => String(s).normalize("NFKC").replace(/[\s\u200b-\u200d\u2060\ufe0e\ufe0f]+/g, "");
const bare = (s) => s.replace(/\p{Extended_Pictographic}|[\u{1F1E6}-\u{1F1FF}\u{1F3FB}-\u{1F3FF}]/gu, "");
const leaves = (root, text) => [...root.querySelectorAll("*")].filter(e => norm(e.textContent) === norm(text) && [...e.children].every(c => !norm(c.textContent)) && e.getBoundingClientRect().width > 0);
const panelOf = () => { let p = leaves(document, "分享给朋友")[0]; while (p && !p.querySelector("input")) p = p.parentElement; return p; };
const avatarFile = (src) => {
  if (!groupID) return (String(src).match(/aweme-avatar\/([^~.\/?]+)/) || [])[1];
  // Group icons use other CDN paths. Keep the bucket and object key.
  const path = String(src).replace(/^(https?:)?\/\/[^/]+\//, '').replace(/^img\//, '').split(/[~?#]/)[0];
  return path.includes('/') && !/default|placeholder/i.test(path) ? path : '';
};
const file = avatarFile(avatar), target = norm(name), looseTarget = bare(target) !== target ? bare(target) : "";
const groupCountRe = /(?:[（(\[【](?:共|等)?\d+(?:人|位(?:成员)?|成员)?[）)\]】]|(?:[·•/]|共|等)?\d+(?:人|位(?:成员)?|成员))/g;
const groupSuffixRe = /(?:[（(\[【](?:共|等)?\d+(?:人|位(?:成员)?|成员)?[）)\]】]|(?:[·•/]|共|等)?\d+(?:人|位(?:成员)?|成员)|[（(\[【](?:群|群聊|粉丝群|互关群|兴趣群|好友群|朋友群|聊天群|官方群|铁粉群|挚友群|密友群|同城群|直播群|主播群|多人群|私密群|公开群|内部群)[）)\]】]|[·•/|](?:群聊|粉丝群|互关群|兴趣群|好友群|朋友群|聊天群|官方群|铁粉群|挚友群|密友群|同城群|直播群|主播群|多人群|私密群|公开群|内部群))$/;
const groupTagRe = /^(?:[（(\[【])?(?:群|群聊|粉丝群|互关群|兴趣群|好友群|朋友群|聊天群|官方群|铁粉群|挚友群|密友群|同城群|直播群|主播群|多人群|私密群|公开群|内部群)(?:[）)\]】])?$/;
const stripGroupSuffix = (s) => {
  if (!groupID) return s;
  let cur = s, prev;
  do { prev = cur; cur = cur.replace(groupSuffixRe, ''); } while (cur !== prev);
  return cur;
};
const isGroupMeta = (s) => {
  if (!s) return true;
  const rest = s.replace(groupCountRe, '').replace(/[·•/|]+/g, '');
  return !rest || groupTagRe.test(rest);
};
const named = (s, t) => s === t || groupID && stripGroupSuffix(s) === t;
const sameName = (s) => named(s, target);
const nearName = (s) => !!looseTarget && named(bare(s), looseTarget);
// A nested element is a label of its own when no visible sibling with text
// shares its line: a search highlight's pieces do, a group's name above its
// count does not. For groups, inline siblings that are purely badges or member
// counts still let the name stand alone without accepting partial highlights.
const sameLineSiblings = (e) => {
  if (!e.parentElement) return [];
  const r = e.getBoundingClientRect(), top = r.top || 0, h = r.height || 0, bot = top + h;
  return [...e.parentElement.children].filter(s => {
    if (s === e || !norm(s.textContent)) return false;
    const sr = s.getBoundingClientRect();
    if (sr.width <= 0) return false;
    const stop = sr.top || 0, sh = sr.height || 0, sbot = stop + sh;
    if (h > 0 && sh > 0 && Math.min(bot, sbot) - Math.max(top, stop) <= 0) return false;
    return Math.abs(stop - top) < (h && sh ? Math.min(h, sh) : h) / 2;
  });
};
const ownLine = (e) => sameLineSiblings(e).length === 0;
const isHighlightTag = (e) => /^(B|EM|MARK|STRONG)$/.test(e.tagName);
const isTouchingSingleGroupChar = (e, s) => {
  const r = e.getBoundingClientRect(), sr = s.getBoundingClientRect();
  if ((r.right > 0 && sr.left > 0 && Math.abs(sr.left - r.right) < 1) || (sr.right > 0 && r.left > 0 && Math.abs(r.left - sr.right) < 1)) return true;
  if (s.querySelector("img") || s.querySelector("svg") || sr.left >= r.right + 2 || r.left >= sr.right + 2) return false;
  return e.parentElement && e.parentElement.tagName === "SPAN" && s.tagName === "SPAN";
};
const ownGroupLine = (e) => {
  if (!groupID || isHighlightTag(e)) return false;
  const sibs = sameLineSiblings(e);
  return sibs.length > 0 && sibs.every(s => {
    const st = norm(s.textContent);
    return isGroupMeta(st) && (st !== "群" || !isTouchingSingleGroupChar(e, s));
  });
};
const emojiAltText = (e) => {
  const imgs = [...e.querySelectorAll("img")];
  if (!imgs.some(img => { const a = img.getAttribute('alt'); return a && (/^\[.+\]$/.test(a) || bare(a) !== a); })) return '';
  const walk = (n) => {
    if (n.nodeType === 3) return n.nodeValue || '';
    if (n.tagName === 'IMG') {
      const a = n.getAttribute('alt') || '';
      return /^\[.+\]$/.test(a) || bare(a) !== a ? a : '';
    }
    if (n.childNodes && n.childNodes.length) return [...n.childNodes].map(walk).join('');
    return (n.text || '') + [...(n.children || [])].map(walk).join('');
  };
  return norm(walk(e));
};
const elTexts = (e) => {
  const out = [];
  const title = e.getAttribute('title');
  if (title) out.push(norm(title));
  const txt = norm(e.textContent);
  if (txt) out.push(txt);
  const altTxt = emojiAltText(e);
  if (altTxt && altTxt !== txt) out.push(altTxt);
  if (typeof e.innerText === 'string' && e.innerText.includes('\n')) {
    for (const line of e.innerText.split(/\r?\n/)) {
      const lt = norm(line);
      if (lt) out.push(lt);
    }
  }
  return out;
};
const stripMetaText = (e) => {
  if (!groupID || !e.children.length) return '';
  const kids = [...e.children];
  if (!kids.some(c => norm(c.textContent) && isGroupMeta(norm(c.textContent)))) return '';
  const drop = (c, prevEl) => {
    const ct = norm(c.textContent);
    if (!ct || !isGroupMeta(ct)) return false;
    if (ct === "群") {
      if (e.tagName === "SPAN" && c.tagName === "SPAN") return false;
      if (prevEl) {
        const pr = prevEl.getBoundingClientRect(), cr = c.getBoundingClientRect();
        if (pr.right > 0 && cr.left > 0 && Math.abs(cr.left - pr.right) < 1) return false;
      }
    }
    return true;
  };
  let parts, prevEl = null;
  if (e.childNodes && e.childNodes.length) {
    parts = [...e.childNodes].map(n => {
      if (n.nodeType === 3) return n.nodeValue || '';
      if (n.nodeType === 1) {
        const skip = drop(n, prevEl);
        prevEl = n;
        return skip ? '' : n.textContent;
      }
      return '';
    });
  } else {
    parts = [e.text || '', ...kids.map(c => {
      const skip = drop(c, prevEl);
      prevEl = c;
      return skip ? '' : c.textContent;
    })];
  }
  return norm(parts.join(''));
};
const isName = (e) => {
  if (!ownLine(e) && !ownGroupLine(e)) return false;
  const ts = elTexts(e);
  if (groupID) { const m = stripMetaText(e); if (m) ts.push(m); }
  return ts.some(sameName) && ![...e.children].some(k => elTexts(k).some(sameName));
};
const isTruncated = (s) => {
  const base = stripGroupSuffix(s);
  const prefix = base.replace(/(?:…|\.\.\.)+$/, '');
  return prefix && prefix !== base && target.startsWith(prefix);
};
let rowsSeen = 0, namesSeen = 0;
const rowButton = () => {
  const panel = panelOf();
  if (!panel) return "no panel";
  const matches = new Map();
  const buttons = [...leaves(panel, "分享"), ...leaves(panel, "发送")];
  const rowBtns = [...buttons, ...leaves(panel, "已分享"), ...leaves(panel, "已发送")];
  rowsSeen = Math.max(rowsSeen, buttons.length);
  namesSeen = Math.max(namesSeen, [...panel.querySelectorAll("*")].filter(isName).length);
  for (const btn of buttons) {
    // The ID may be on the outer list item, above the name and button.
    const item = groupID && btn.closest('[data-conversation-short-id]');
    const id = item && panel.contains(item) && item.getAttribute('data-conversation-short-id');
    if (id && id !== groupID) continue;
    let bestScore = 0;
    for (let row = btn.parentElement; row && row !== panel; row = row.parentElement) {
      if (rowBtns.some(other => other !== btn && row.contains(other))) break;
      // Search highlights split a name into spans. Compare the complete label,
      // plus any visible descendant with a title or a line of its own.
      const labels = [...row.children].filter(e => !e.contains(btn) && e.getBoundingClientRect().width > 0);
      const visible = [...row.querySelectorAll("*")].filter(e => !e.contains(btn) && !btn.contains(e) && e.getBoundingClientRect().width > 0);
      const strictEls = [...labels, ...visible.filter(e => e.getAttribute('title') || ownLine(e))];
      const strictTexts = strictEls.flatMap(elTexts);
      const metaTexts = groupID ? [
        ...visible.filter(ownGroupLine).flatMap(elTexts),
        ...strictEls.map(stripMetaText).filter(Boolean),
      ] : [];
      const strictExact = strictTexts.some(sameName);
      const metaExact = !strictExact && metaTexts.some(sameName);
      const allTexts = [...strictTexts, ...metaTexts];
      const near = !strictExact && !metaExact && allTexts.some(nearName);
      const pic = file && [...row.querySelectorAll("img")].some(img => avatarFile(img.currentSrc || img.src) === file);
      const truncated = allTexts.some(isTruncated);
      const score = id ? 7
        : strictExact && pic ? 6
        : strictExact ? 5
        : metaExact && pic ? 4
        : metaExact ? 3
        : near ? 2
        : pic && (!groupID || truncated) ? 1
        : 0;
      if (score > bestScore) bestScore = score;
      if (bestScore > 0 && (bestScore >= 6 || !file || row.querySelector("img"))) break;
    }
    if (bestScore > 0) matches.set(btn, bestScore);
  }
  if (!matches.size) return "not listed";
  const best = Math.max(...matches.values());
  const winners = [...matches.keys()].filter(btn => matches.get(btn) === best);
  return winners.length === 1 ? winners[0] : "ambiguous";
};
const searchInput = (panel) => panel && [...panel.querySelectorAll("input")].find(i => ['text', 'search'].includes(i.type) && !i.disabled && !i.readOnly && i.getBoundingClientRect().width > 0);
const filterPanel = (value) => {
  const input = searchInput(panelOf());
  if (!input) return false;
  if (typeof input.focus === 'function') input.focus();
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(input, value);
  input.dispatchEvent(new Event('input', {bubbles:true}));
  return true;
};
const scrollOn = () => {
  const panel = panelOf();
  const list = panel && [...panel.querySelectorAll("*")].find(e => e.scrollHeight > e.clientHeight + 10 && /auto|scroll/.test(getComputedStyle(e).overflowY));
  if (!list) return false;
  const top = list.scrollTop;
  list.scrollTop += list.clientHeight;
  return list.scrollTop !== top;
};
// The message leaves by fetch or XMLHttpRequest, which the page's own
// scripts wrapped as it loaded: these wrap theirs, to see it, or stop it.
const isSend = (u) => /imapi\.douyin\.com\/v1\/message\/send/.test(String(u));
window.__mdShare = undefined;
window.__mdDry = dry;
if (!window.__mdHooked) {
  window.__mdHooked = true;
  const of = window.fetch;
  window.fetch = function (input, init) {
    if (!isSend(typeof input === "string" ? input : input && input.url)) return of.apply(this, arguments);
    if (window.__mdDry) { window.__mdShare = { ok: true, dry: true, reply: "演练：发送已拦下" }; return Promise.reject(new TypeError("blocked")); }
    return of.apply(this, arguments).then(r => { r.clone().arrayBuffer().then(b => { window.__mdShare = receipt(r.status, b); }); return r; });
  };
  const open = XMLHttpRequest.prototype.open, send = XMLHttpRequest.prototype.send;
  XMLHttpRequest.prototype.open = function (m, u) { this.__mdSend = isSend(u); return open.apply(this, arguments); };
  XMLHttpRequest.prototype.send = function () {
    if (!this.__mdSend) return send.apply(this, arguments);
    if (window.__mdDry) { window.__mdShare = { ok: true, dry: true, reply: "演练：发送已拦下" }; return; }
    this.addEventListener("loadend", () => {
      const r = this.response;
      window.__mdShare = receipt(this.status, r instanceof ArrayBuffer ? r : new TextEncoder().encode(typeof r === "string" ? r : ""));
    });
    return send.apply(this, arguments);
  };
}
// Looked for at once and then every 100 ms: the page is often up already (#134).
// On live.douyin.com, the share popover opens by hovering the circular icon in
// RoomInfoBar's .__leftContainer beside [data-e2e="rooom-info-bar-anchor"] (#497).
const findShareIcon = () => {
  if (!live) return document.querySelector('[data-e2e="video-share-icon-container"]');
  const explicit = document.querySelector('[data-e2e="video-share-icon-container"], [data-e2e="live-room-share"], [data-e2e="room-share"]');
  if (explicit) return explicit;
  const anchor = document.querySelector('[data-e2e="rooom-info-bar-anchor"]');
  const bar = document.querySelector(".__leftContainer") || (anchor && anchor.parentElement && anchor.parentElement.parentElement);
  if (bar) {
    const spans = [...bar.children].filter(e => e.tagName === "SPAN" && e.querySelector("svg"));
    const last = spans[spans.length - 1];
    if (last) return last.querySelector("svg") || last;
  }
  return document.querySelector('[data-e2e*="share"]');
};
// Looking stops receiptWait before the deadline, by the clock: timers run
// late in a page not shown, and a share pressed then had no time left (#993).
const lookBy = deadline - receiptWait;
let icon = findShareIcon();
for (let i = 0; i < 200 && !icon && Date.now() < lookBy; i++) { await sleep(100); icon = findShareIcon(); }
if (!icon) return { reply: live ? "直播间页没载入分享按钮" : "视频页没载入分享按钮" };
document.querySelectorAll("video").forEach(v => { v.muted = true; v.pause(); });
const hover = (e) => { for (const t of ["pointerover", "pointerenter", "mouseover", "mouseenter", "mousemove"]) e.dispatchEvent(new MouseEvent(t, { bubbles: t !== "mouseenter" && t !== "pointerenter", cancelable: true, view: window })); };
const trigger = (e) => {
  hover(e);
  if (live && e.parentElement && e.parentElement.tagName === "SPAN") hover(e.parentElement);
};
trigger(icon);
// Douyin's panel comes 0.35–0.5 s after the hover, often only after a second
// one; a row past the first screen after a scroll. Hovering again every
// 200 ms, scrolling every 150 ms and looking every 50 ms found the 1st and
// the 13th of 13 in 334–445 ms, where every 500 ms took 420–537 ms (#282,
// 2026-12-07, logged in, a tab one sees).
// The name is searched once two screens, searchAfter ms or the list's end
// went by without it, and by searchWait before lookBy at the latest; each
// query has searchWait ms to show its rows. Then a second query, the name's
// first word, for a name the page writes otherwise; then the whole list again.
const searchAfter = 1500, searchWait = 2500;
const queries = [...new Set([String(name).trim(), norm(String(name).split(/[\s|｜()（）\[\]【】《》<>"'“”‘’·•,，、:：;；!！?？\p{Extended_Pictographic}]+/u).find(s => norm(s).length >= 2) || "")])].filter(Boolean);
let btn = "", seen = false, clicked = false, searched = false, noSearch = false, filtering = false, hovered = 0, scrolled = 0, screens = 0, stuckAt = 0, listedAt = -1, searchedAt = 0, asked = 0, atEnd = false;
const search = (now) => {
  if (asked >= queries.length || !filterPanel(queries[asked])) return false;
  asked++;
  searched = filtering = true;
  searchedAt = now;
  return true;
};
const t0 = performance.now();
for (let i = 0; i < 2000 && !(btn instanceof Element); i++) {
  if (i > 0) await sleep(50);
  if (Date.now() >= lookBy) break;
  btn = rowButton();
  if (btn === "ambiguous") break;
  seen = seen || btn !== "no panel";
  const now = performance.now() - t0;
  if (btn === "no panel" && now - hovered >= 200) { // open it, or again where it closed; clicked once at 2 s, as a press would
    if (now >= 2000 && !clicked) {
      clicked = true;
      if (typeof icon.click === "function") icon.click();
      else icon.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, view: window }));
    } else trigger(icon);
    hovered = now;
  }
  if (btn !== "not listed") continue;
  if (listedAt < 0) listedAt = now;
  if (filtering) {
    if (now - searchedAt < searchWait) {
      if (now - scrolled >= 150) { scrolled = now; scrollOn(); }
      continue;
    }
    if (search(now)) continue;
    filtering = false;
    filterPanel('');
    stuckAt = 0;
    scrolled = now;
    continue;
  }
  if (!searched && !noSearch && (screens >= 2 || stuckAt || now - listedAt >= searchAfter || Date.now() >= lookBy - searchWait)) {
    if (search(now)) continue;
    noSearch = true;
  }
  if (now - scrolled >= 150) {
    scrolled = now;
    if (scrollOn()) { stuckAt = 0; screens++; }
    else if (!stuckAt) stuckAt = now;
    else if (now - stuckAt > 2000) { atEnd = true; break; }
  }
}
if (!(btn instanceof Element)) {
  if (filtering) filterPanel('');
  if (!seen) return {reply: "分享面板没打开"};
  if (btn === "ambiguous") return {reply: "抖音分享面板中有多个同名对象，无法确认收件人"};
  const how = ["面板列出 " + rowsSeen + " 行可分享", searched ? "已按名字搜索（" + queries.slice(0, asked).map(q => "「" + q + "」").join("、") + "）" : noSearch ? "没有可用的搜索框" : "没来得及搜索"];
  if (atEnd) how.push("已滚到列表底");
  if (namesSeen) how.push(namesSeen + " 处同名但没对上可分享的行");
  if (Date.now() >= lookBy) how.push("网页太慢，到时间没找到，没有发出");
  return {reply: "抖音网页分享面板未找到可分享的" + (groupID ? "群聊" : "好友") + "「" + name + "」（" + how.join("，") + "）"};
}
btn.click();
for (let i = 0; i < 200 && window.__mdShare === undefined && Date.now() < deadline; i++) await sleep(100);
if (filtering) filterPanel('');
return window.__mdShare || { clicked: true, reply: "点了分享，没等到发送的回执" };
`

// DeleteDanmaku takes back a bullet comment of the user's own, by its ID,
// as the web page's menu on it does (user_type 1: its sender).
func (c *Client) DeleteDanmaku(danmakuID string) error {
	q := url.Values{"app_name": {"aweme"}, "format": {"json"}, "user_type": {"1"}, "danmaku_id": {danmakuID}}
	return c.post("/aweme/v1/web/danmaku/delete_v2/", q.Encode(), "", form)
}

// DanmakuRef is a bullet comment as its sender may take it back.
type DanmakuRef struct {
	ID, Text string
	At       time.Duration
}

// MyDanmaku finds the bullet comments the user (uid, User.UID) left on the
// video with the given ID, of length dur, reading it 32 seconds at a time.
func (c *Client) MyDanmaku(id, uid string, dur time.Duration) ([]DanmakuRef, error) {
	var out []DanmakuRef
	for from := time.Duration(0); from < dur; from += 32 * time.Second {
		var r struct {
			status
			List []struct {
				ID     string `json:"danmaku_id"`
				User   string `json:"user_id"`
				Text   string
				Offset int64 `json:"offset_time"`
			} `json:"danmaku_list"`
		}
		q := fmt.Sprintf("format=json&group_id=%s&item_id=%s&start_time=%d&end_time=%d", id, id, from.Milliseconds(), (from + 32*time.Second).Milliseconds())
		if err := c.getJSON("/aweme/v1/web/danmaku/get_v2/", q, &r); err != nil {
			return out, err
		}
		for _, d := range r.List {
			if d.User == uid {
				out = append(out, DanmakuRef{d.ID, d.Text, time.Duration(d.Offset) * time.Millisecond})
			}
		}
	}
	return out, nil
}
