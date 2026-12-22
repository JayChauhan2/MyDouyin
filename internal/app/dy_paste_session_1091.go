package app

import (
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

// Manual browser Cookie paste login for Douyin desktop (#1091).
// Supports raw Cookie headers, multiline headers, Copy as cURL, and Cookie-Editor JSON exports.
// Validates via dy.Client.CheckLogin before persisting and never logs raw cookie values.

var (
	dyPasteCheckLoginFn      = func(c *dy.Client, cs []dy.Cookie) (bool, error) { return c.CheckLogin(cs) }
	dyPasteReadClipboardFn   = func() string { return mygo.Clipboard.ReadText() }
	dyPasteWriteWebCookiesFn = func(a *app, session string, cs []mygo.Cookie) error {
		if a == nil || a.win == nil || !mygo.WebViewAvailable() {
			return nil
		}
		return writeWebCookies(douyinSession(session), cs)
	}
)

type dyPasteSessionState struct {
	open, inLogin, newAccount, busy bool
	draft, errText                  string
	box                             ui.Handle
}

func (st *dyPasteSessionState) wipe() { *st = dyPasteSessionState{} }

func (a *app) dyPasteState() *dyPasteSessionState { return &a.dyPaste }

func (a *app) dyPasteInLoginActive() bool { return a.dyPaste.inLogin }

func (a *app) clearDyPasteInLogin() {
	if a.dyPasteInLoginActive() {
		a.dyPasteState().wipe()
	}
}

func (a *app) enterDyPasteInLogin() {
	st := a.dyPasteState()
	st.inLogin, st.open, st.newAccount, st.busy, st.errText = true, false, false, false, ""
	a.loginGen++
	a.web.layout, a.login.verify = false, false
}

func (a *app) leaveDyPasteInLogin() {
	a.dyPasteState().wipe()
	if a.loginOpen {
		a.reloadLogin()
	}
}

func (a *app) openDyPasteDialog() {
	if a.accountBusy() {
		return
	}
	st := a.dyPasteState()
	st.wipe()
	st.open = true
	st.newAccount = a.signedIn || a.me.ID != "" || len(a.accounts.List) > 0
}

type dyPasteJSONCookie struct {
	Name           string  `json:"name"`
	Value          string  `json:"value"`
	Domain         string  `json:"domain"`
	Path           string  `json:"path"`
	ExpirationDate float64 `json:"expirationDate"`
	Expires        float64 `json:"expires"`
	Secure         bool    `json:"secure"`
	HTTPOnly       bool    `json:"httpOnly"`
}

func isDouyinCookieDomain(domain string) bool {
	d := strings.TrimPrefix(strings.TrimSpace(strings.ToLower(domain)), ".")
	return d == "" || d == "douyin.com" || strings.HasSuffix(d, ".douyin.com")
}

func validCookieTokenName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if ch := name[i]; ch <= 0x20 || ch >= 0x7f || ch == ';' || ch == '=' || ch == ',' {
			return false
		}
	}
	return true
}

func parseDouyinJSONCookies(items []dyPasteJSONCookie) []dy.Cookie {
	var out []dy.Cookie
	seen := map[string]int{}
	for _, it := range items {
		name := strings.TrimSpace(it.Name)
		if !validCookieTokenName(name) || !isDouyinCookieDomain(it.Domain) {
			continue
		}
		domain := firstNonEmptyStr(strings.TrimSpace(it.Domain), ".douyin.com")
		path := firstNonEmptyStr(strings.TrimSpace(it.Path), "/")
		var exp int64
		if it.ExpirationDate > 0 {
			exp = int64(it.ExpirationDate)
		} else if it.Expires > 0 {
			exp = int64(it.Expires)
		}
		ck := dy.Cookie{Name: name, Value: strings.TrimSpace(it.Value), Domain: domain, Path: path, Expires: exp, Secure: it.Secure, HTTPOnly: it.HTTPOnly}
		key := name + "\x00" + strings.ToLower(domain) + "\x00" + path
		if idx, ok := seen[key]; ok {
			out[idx] = ck
		} else {
			seen[key] = len(out)
			out = append(out, ck)
		}
	}
	return out
}

func looksLikeHTTPHeaderLine(line string) bool {
	for _, p := range []string{"GET ", "POST ", "PUT ", "HEAD ", "OPTIONS ", "DELETE "} {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	colon := strings.IndexByte(line, ':')
	if colon <= 0 {
		return false
	}
	if eq := strings.IndexByte(line, '='); eq >= 0 && eq < colon {
		return false
	}
	for i := 0; i < colon; i++ {
		ch := line[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func extractDouyinRawHeader(s string) string {
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "curl ") || strings.HasPrefix(low, "curl.exe ") || strings.HasPrefix(low, "fetch(") || strings.HasPrefix(low, "await fetch(") {
		return pluginCookieFromInput(s)
	}
	if strings.ContainsAny(s, "\r\n") {
		var found []string
		inCookie := false
		for _, line := range strings.Split(s, "\n") {
			l := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			if l == "" {
				inCookie = false
				continue
			}
			if len(l) >= 7 && strings.EqualFold(l[:7], "cookie:") {
				inCookie = true
				if v := strings.TrimSpace(l[7:]); v != "" {
					found = append(found, v)
				}
				continue
			}
			if inCookie {
				if looksLikeHTTPHeaderLine(l) {
					inCookie = false
					continue
				}
				found = append(found, l)
			}
		}
		if len(found) > 0 {
			return strings.Join(found, "; ")
		}
	}
	flat := strings.TrimSpace(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s))
	if len(flat) >= 7 && strings.EqualFold(flat[:7], "cookie:") {
		flat = strings.TrimSpace(flat[7:])
	}
	return flat
}

func parseDouyinHeaderCookies(header string) []dy.Cookie {
	var out []dy.Cookie
	seen := map[string]int{}
	for _, seg := range strings.Split(header, ";") {
		name, val, ok := strings.Cut(strings.TrimSpace(seg), "=")
		name, val = strings.TrimSpace(name), strings.TrimSpace(val)
		if !ok || !validCookieTokenName(name) || strings.ContainsAny(val, "\r\n") {
			continue
		}
		ck := dy.Cookie{Name: name, Value: val, Domain: ".douyin.com", Path: "/"}
		if idx, exists := seen[name]; exists {
			out[idx] = ck
		} else {
			seen[name] = len(out)
			out = append(out, ck)
		}
	}
	return out
}

// parseDouyinPastedCookies parses a raw Cookie header string or JSON cookie export array into dy.Cookie entries.
func parseDouyinPastedCookies(raw string) ([]dy.Cookie, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("请先粘贴抖音 Cookie 内容")
	}
	var cs []dy.Cookie
	switch {
	case strings.HasPrefix(s, "["):
		var items []dyPasteJSONCookie
		if json.Unmarshal([]byte(s), &items) != nil {
			return nil, errors.New("JSON Cookie 格式无效，请检查后重新粘贴")
		}
		cs = parseDouyinJSONCookies(items)
	case strings.HasPrefix(s, "{"):
		var wrap struct {
			Cookies []dyPasteJSONCookie `json:"cookies"`
		}
		if json.Unmarshal([]byte(s), &wrap) != nil || wrap.Cookies == nil {
			return nil, errors.New("JSON Cookie 格式无效，请检查后重新粘贴")
		}
		cs = parseDouyinJSONCookies(wrap.Cookies)
	default:
		cs = parseDouyinHeaderCookies(extractDouyinRawHeader(s))
	}
	if len(cs) == 0 {
		return nil, errors.New("未能解析出有效的抖音 Cookie，请粘贴浏览器 Cookie 请求头或 JSON 数组")
	}
	if !dy.LoggedIn(cs) {
		return nil, errors.New("Cookie 中缺少 sessionid，请复制已登录抖音网页版的完整 Cookie")
	}
	return cs, nil
}

func dyToMygoCookies(cs []dy.Cookie) []mygo.Cookie {
	out := make([]mygo.Cookie, 0, len(cs))
	for _, ck := range cs {
		if !isDouyinCookieDomain(ck.Domain) {
			continue
		}
		var exp time.Time
		if ck.Expires > 0 {
			exp = time.Unix(ck.Expires, 0)
		}
		out = append(out, mygo.Cookie{
			Name: ck.Name, Value: ck.Value, Domain: firstNonEmptyStr(strings.TrimSpace(ck.Domain), ".douyin.com"),
			Path: firstNonEmptyStr(strings.TrimSpace(ck.Path), "/"), Expires: exp, Secure: ck.Secure, HTTPOnly: ck.HTTPOnly,
		})
	}
	return out
}

func (a *app) submitDyPasteSession(raw string) {
	st := a.dyPasteState()
	if st.busy {
		return
	}
	cs, err := parseDouyinPastedCookies(raw)
	if err != nil {
		st.errText = err.Error()
		return
	}
	if a.c == nil {
		st.errText = "抖音客户端未就绪"
		return
	}
	st.busy, st.errText = true, ""
	inLogin, newAccount, gen, client := st.inLogin, st.newAccount, a.acctGen, a.c
	targetSession := a.accounts.Current
	if newAccount {
		targetSession = a.accounts.NewSession()
	}
	webCookies := dyToMygoCookies(cs)

	go func() {
		fail := func(msg string) {
			a.post(func() {
				cur := a.dyPasteState()
				cur.busy, cur.errText = false, msg
			})
		}
		ok, checkErr := dyPasteCheckLoginFn(client, cs)
		if checkErr != nil {
			log.Printf("dy: manual cookie check failed (%s)", authFailure(checkErr))
			if errors.Is(checkErr, dy.ErrVerify) {
				fail("抖音要求先完成安全验证，请先在浏览器刷新抖音页面后再复制 Cookie")
			} else {
				fail("验证 Cookie 失败，请检查网络后重试")
			}
			return
		}
		if !ok {
			fail("Cookie 无效或已过期，请确认已在浏览器登录抖音后重新复制")
			return
		}
		if err := client.UseLogin(cs); err != nil {
			log.Printf("dy: manual cookie save failed (%T)", err)
			fail("保存 Cookie 失败，请稍后重试")
			return
		}
		if err := dyPasteWriteWebCookiesFn(a, targetSession, webCookies); err != nil {
			log.Printf("dy: manual cookie web sync failed (%T)", err)
		}
		a.post(func() {
			cur := a.dyPasteState()
			if a.acctGen != gen {
				cur.busy = false
				return
			}
			if newAccount {
				a.enterSession(targetSession)
			}
			cur.wipe()
			if inLogin || a.loginOpen {
				a.loginOpen, a.web.layout, a.login = false, false, login{}
			}
			a.acctBack, a.signedIn, a.toast = nil, true, "已通过 Cookie 登录"
			dmLoginChanged(a)
			a.loadAccount()
			a.liveReloadPlatformCells("douyin")
			go a.c.RefreshGuard()
		})
	}()
}

func (a *app) dyPasteForm(c *ui.Context, st *dyPasteSessionState, inLogin bool) {
	closeForm := func() {
		if inLogin {
			a.loginOpen = false
		} else {
			st.wipe()
		}
	}
	ui.Column(c.Key("dy-paste-form")).FillWidth().Gap(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tl("Cookie 登录抖音")).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
			if iconButton(c.Key("dy-paste-close"), iconClose, 15, pal.muted, "关闭").Clicked() {
				closeForm()
			}
		})
		ui.Text(c, tl("在浏览器登录 douyin.com 后，粘贴请求头中的 Cookie（key=val; ...）或 Cookie-Editor 导出的 JSON 数组。")).
			FontSize(12).LineHeight(1.45).TextColor(pal.muted)
		focused := c.Focused(st.box)
		ui.Row(c.Key("dy-paste-box")).FillWidth().MinHeight(96).Padding(9, 11).Radius(10).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
			ui.TextAreaBase(c.Key("dy-paste-input"), &st.draft).Bind(&st.box).
				Grow(1).MinWidth(0).MaxHeight(150).FontSize(12).
				Placeholder(tl("粘贴 Cookie 请求头（sessionid=...）或 JSON Cookie 数组")).Label(tl("抖音 Cookie 输入框"))
		})
		ui.Text(c, tl("验证登录前不会覆盖当前账号，登录成功后自动清除输入内容")).FontSize(11.5).TextColor(pal.faint)
		if st.errText != "" {
			ui.Box(c).FillWidth().Padding(8, 10).Radius(8).Background(pal.hover).Border(1, pal.hairline).Children(func() {
				ui.Text(c, tl(st.errText)).FontSize(12).TextColor(pal.accent).MaxLines(3)
			})
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			if ui.Button(c.Key("dy-paste-clip"), tl("从剪贴板粘贴")).Disabled(st.busy).Clicked() {
				if clip := strings.TrimSpace(dyPasteReadClipboardFn()); clip == "" {
					st.errText = "剪贴板里没有内容"
				} else {
					st.draft, st.errText = clip, ""
				}
			}
			if inLogin && ui.Button(c.Key("dy-paste-back-qr"), tl("返回扫码")).Disabled(st.busy).Clicked() {
				a.leaveDyPasteInLogin()
			}
			ui.Box(c).Grow(1)
			if ui.Button(c.Key("dy-paste-cancel"), tl("取消")).Disabled(st.busy).Clicked() {
				closeForm()
			}
			if ui.Button(c.Key("dy-paste-submit"), tl(onOff(st.busy, "验证中…", "验证并登录"))).Disabled(st.busy).Clicked() {
				a.submitDyPasteSession(st.draft)
			}
		})
	})
}

func (a *app) dyPasteDialog(c *ui.Context) {
	st := a.dyPasteState()
	if !st.open {
		return
	}
	w, _ := c.Size()
	wasOpen := st.open
	ui.DialogBase(c.Key("dy-paste-dialog"), &st.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.55))
		panel.Width(min(480, max(340, w-48))).Padding(20, 22, 20, 22).Radius(16).
			Background(pal.popover).Border(1, pal.popoverBd).
			Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("Cookie 登录抖音"))
		a.dyPasteForm(c, st, false)
	})
	if wasOpen && !st.open {
		st.wipe()
	}
}
