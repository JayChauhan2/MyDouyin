package companiond

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"douyin/internal/bili"
	"douyin/internal/companion"
	"douyin/internal/dy"
	"douyin/internal/fq"
	"douyin/internal/hg"
	"douyin/internal/live"
	"douyin/internal/live/huya"
	"douyin/internal/plugin"
	"douyin/internal/rr"
	"douyin/internal/tiktok"
	"douyin/internal/xm"
	"douyin/internal/yt"
)

const (
	qrSessionTTL  = 10 * time.Minute
	maxQRSessions = 32
	qrPNGSize     = 256

	defaultDouyuPassportURL = "https://passport.douyu.com"
	douyuLoginReferer       = "https://passport.douyu.com/index/login?client_id=1"
	douyuDesktopUA          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36"
)

var (
	reCurlCookieHdr  = regexp.MustCompile(`(?i)(?:-H|--header)\s+\$?['"]cookie:\s*([^'"]+)['"]`)
	reCurlCookieFlag = regexp.MustCompile(`(?i)(?:-b|--cookie)\s+\$?['"]([^'"]+)['"]`)
)

// AccountView is one platform card in GET /admin/api/accounts.
type AccountView struct {
	Platform       string `json:"platform"`
	Label          string `json:"label"`
	LoggedIn       bool   `json:"loggedIn"`
	Username       string `json:"username"`
	VIP            bool   `json:"vip"`
	SupportsQR     bool   `json:"supportsQr"`
	SupportsCookie bool   `json:"supportsCookie"`
	CookieHint     string `json:"cookieHint,omitempty"`
	UpdatedAt      string `json:"updatedAt"`
}

// QRStartView is returned by POST /admin/api/accounts/{platform}/qr/start.
type QRStartView struct {
	QRID           string `json:"qrId"`
	QRURL          string `json:"qrUrl"`
	QRImageDataURL string `json:"qrImageDataUrl"`
	ExpiresIn      int    `json:"expiresIn"`
}

// QRPollView is returned by GET /admin/api/accounts/{platform}/qr/poll.
type QRPollView struct {
	State   string      `json:"state"`
	Message string      `json:"message"`
	Account AccountView `json:"account"`
}

type platformSpec struct {
	id             string
	label          string
	supportsQR     bool
	supportsCookie bool
	cookieHint     string
	relSessionPath string
	isPlugin       bool
}

type pluginCookieRule struct {
	matchDomains   []string
	persistDomains []string
	requiredKeys   []string
	missingHint    string
	cookieHint     string
}

var builtinPluginCookieRules = map[string]pluginCookieRule{
	"twitter": {
		matchDomains:   []string{"x.com", "twitter.com"},
		persistDomains: []string{"x.com", "twitter.com"},
		requiredKeys:   []string{"auth_token", "ct0"},
		missingHint:    "未检测到推特登录凭据（需包含 auth_token 和 ct0，请在已登录的 x.com 页面复制完整 Cookie）",
		cookieHint:     "请在已登录的 x.com 页面复制完整 Cookie（需包含 auth_token 与 ct0），支持请求头 Cookie、Copy as cURL、Cookie-Editor JSON、Netscape cookies.txt 或 twitter-session.json。",
	},
	"ins": {
		matchDomains:   []string{"instagram.com"},
		persistDomains: []string{"instagram.com"},
		requiredKeys:   []string{"sessionid"},
		missingHint:    "未检测到 Instagram 登录凭据（缺少 sessionid，请在已登录的 instagram.com 页面复制完整 Cookie）",
		cookieHint:     "请在已登录的 instagram.com 页面复制完整 Cookie（需包含 sessionid），支持请求头 Cookie、Copy as cURL、Cookie-Editor JSON 或 Netscape cookies.txt。",
	},
	"xhs": {
		matchDomains:   []string{"xiaohongshu.com"},
		persistDomains: []string{"xiaohongshu.com"},
		requiredKeys:   []string{"web_session"},
		missingHint:    "未检测到小红书登录凭据（缺少 web_session，请在已登录的小红书网页复制 Cookie 或 cURL）",
		cookieHint:     "请在已登录的小红书网页复制完整 Cookie 或 Copy as cURL（需包含 web_session）。",
	},
	"zhihu": {
		matchDomains:   []string{"zhihu.com"},
		persistDomains: []string{"zhihu.com"},
		requiredKeys:   []string{"z_c0"},
		missingHint:    "未检测到知乎登录凭据（缺少 z_c0，请在已登录的 zhihu.com 页面复制完整 Cookie）",
		cookieHint:     "请在已登录的 zhihu.com 页面复制完整 Cookie（需包含 z_c0）。",
	},
	"weread": {
		matchDomains:   []string{"weread.qq.com", "qq.com"},
		persistDomains: []string{"weread.qq.com"},
		requiredKeys:   []string{"wr_skey", "wr_vid"},
		missingHint:    "未检测到微信读书登录凭据（需包含 wr_skey 和 wr_vid，请在已登录的 weread.qq.com 页面复制完整 Cookie）",
		cookieHint:     "请在已登录的 weread.qq.com 页面复制完整 Cookie（需包含 wr_skey 与 wr_vid）。",
	},
	"dongpian": {
		matchDomains:   []string{"dongpian.ai"},
		persistDomains: []string{"www.dongpian.ai"},
	},
}

func pluginAccountDisplayLabel(id, label, name string) string {
	l := firstNonEmpty(label, name, id)
	if strings.EqualFold(strings.TrimSpace(id), "twitter") && l == "推特" {
		return "推特 (X)"
	}
	return l
}

func marketItemHasCapability(caps []string, want string) bool {
	for _, c := range caps {
		if strings.EqualFold(strings.TrimSpace(c), want) {
			return true
		}
	}
	return false
}

var allPlatforms = []platformSpec{
	{id: "bili", label: "哔哩哔哩", supportsQR: true, supportsCookie: true, relSessionPath: "Douyin/bilibili-session.json"},
	{id: "ximalaya", label: "喜马拉雅", supportsQR: true, supportsCookie: true, relSessionPath: "Douyin/ximalaya-session.json"},
	{id: "huya", label: "虎牙直播", supportsQR: true, supportsCookie: true, relSessionPath: "Douyin/huya-cookies.json"},
	{id: "douyu", label: "斗鱼直播", supportsQR: true, supportsCookie: true, relSessionPath: "Douyin/douyu-cookies.json"},
	{id: "douyin", label: "抖音", supportsQR: false, supportsCookie: true, relSessionPath: "Douyin/cookies.json"},
	{id: "tiktok", label: "TikTok", supportsQR: false, supportsCookie: true, relSessionPath: "TikTok/cookies.json"},
	{id: "fanqie", label: "番茄小说", supportsQR: false, supportsCookie: true, relSessionPath: "Douyin/fanqie/fanqie-session.json"},
	{id: "youtube", label: "YouTube", supportsQR: true, supportsCookie: true, relSessionPath: "Douyin/youtube-session.json"},
	{id: "hongguo", label: "红果短剧", supportsQR: true, supportsCookie: true, relSessionPath: "Douyin/hongguo-session.json"},
	{id: "renren", label: "人人视频", supportsQR: true, supportsCookie: true, relSessionPath: "Douyin/renren-session.json"},
}

func lookupPlatform(id string) (platformSpec, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, p := range allPlatforms {
		if p.id == id {
			return p, true
		}
	}
	return platformSpec{}, false
}

type activeQR struct {
	id        string
	platform  string
	createdAt time.Time
	expiresAt time.Time

	biliKey    string
	xmID       string
	huyaLogin  *huya.QRLogin
	douyuLogin *douyuQRSession
	ytDevCode  string
	hgAttempt  string
	rrMark     string
}

type accountEndpoints struct {
	biliBaseURL     string
	biliPassportURL string
	biliWebURL      string
	xmBaseURLs      map[string]string
	huyaUDBURL      string
	douyuPassport   string
	ytBaseURL       string
	rrAPIBase       string
}

type accountManager struct {
	dataDir    string
	httpClient *http.Client
	endpoints  accountEndpoints
	plugins    *plugin.Registry

	mu     sync.Mutex
	bili   *bili.Client
	xm     *xm.Client
	yt     *yt.Client
	hgCli  *hg.Client
	hgAcct *hg.AccountService
	rr     *rr.Client
	qrs    map[string]*activeQR
}

func newAccountManager(dataDir string, hc *http.Client, ep accountEndpoints) *accountManager {
	return newAccountManagerWithPlugins(dataDir, hc, ep, nil)
}

func newAccountManagerWithPlugins(dataDir string, hc *http.Client, ep accountEndpoints, reg *plugin.Registry) *accountManager {
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	return &accountManager{
		dataDir:    dataDir,
		httpClient: hc,
		endpoints:  ep,
		plugins:    reg,
		qrs:        map[string]*activeQR{},
	}
}

func (m *accountManager) allPlatformSpecs() []platformSpec {
	out := make([]platformSpec, 0, len(allPlatforms)+8)
	seen := make(map[string]bool, len(allPlatforms)+8)
	for _, p := range allPlatforms {
		out = append(out, p)
		seen[p.id] = true
	}
	if m.plugins != nil {
		for _, pm := range m.plugins.Manifests() {
			id := strings.ToLower(strings.TrimSpace(pm.ID))
			if id == "" || seen[id] || !pm.HasCapability(plugin.CapCookieAuth) {
				continue
			}
			seen[id] = true
			out = append(out, platformSpec{
				id:             pm.ID,
				label:          pluginAccountDisplayLabel(pm.ID, pm.Label, pm.Name),
				supportsQR:     false,
				supportsCookie: true,
				cookieHint:     builtinPluginCookieRules[id].cookieHint,
				relSessionPath: "Douyin/" + pm.SessionFileName(),
				isPlugin:       true,
			})
		}
	}
	for _, item := range plugin.SeedMarketItems() {
		id := strings.ToLower(strings.TrimSpace(item.ID))
		if id == "" || seen[id] || !marketItemHasCapability(item.Capabilities, plugin.CapCookieAuth) {
			continue
		}
		seen[id] = true
		out = append(out, platformSpec{
			id:             strings.TrimSpace(item.ID),
			label:          pluginAccountDisplayLabel(item.ID, item.Label, item.Name),
			supportsQR:     false,
			supportsCookie: true,
			cookieHint:     builtinPluginCookieRules[id].cookieHint,
			relSessionPath: "Douyin/" + strings.TrimSpace(item.ID) + "-session.json",
			isPlugin:       true,
		})
	}
	return out
}

func (m *accountManager) lookupPlatformSpec(id string) (platformSpec, bool) {
	want := strings.ToLower(strings.TrimSpace(id))
	if want == "" {
		return platformSpec{}, false
	}
	for _, p := range m.allPlatformSpecs() {
		if strings.ToLower(p.id) == want {
			return p, true
		}
	}
	return platformSpec{}, false
}

func (m *accountManager) douyinDir() string {
	return filepath.Join(m.dataDir, "Douyin")
}

func (m *accountManager) sessionAbsPath(p platformSpec) string {
	return filepath.Join(m.dataDir, filepath.FromSlash(p.relSessionPath))
}

func (m *accountManager) ensureBiliLocked() *bili.Client {
	if m.bili == nil {
		_ = os.MkdirAll(m.douyinDir(), 0o700)
		m.bili = bili.New(bili.Config{
			ProfileDir:  m.douyinDir(),
			Direct:      true,
			HTTPClient:  m.httpClient,
			BaseURL:     m.endpoints.biliBaseURL,
			PassportURL: m.endpoints.biliPassportURL,
			WebURL:      m.endpoints.biliWebURL,
		})
	}
	return m.bili
}

func (m *accountManager) ensureXMLocked() *xm.Client {
	if m.xm == nil {
		_ = os.MkdirAll(m.douyinDir(), 0o700)
		m.xm = xm.New(xm.Config{
			ProfileDir: m.douyinDir(),
			Client:     m.httpClient,
			BaseURLs:   m.endpoints.xmBaseURLs,
			Direct:     true,
		})
	}
	return m.xm
}

func (m *accountManager) ensureYTLocked() *yt.Client {
	if m.yt == nil {
		_ = os.MkdirAll(m.douyinDir(), 0o700)
		m.yt = yt.New(yt.Config{
			ProfileDir: m.douyinDir(),
			HTTPClient: m.httpClient,
			BaseURL:    m.endpoints.ytBaseURL,
		})
	}
	return m.yt
}

func (m *accountManager) ensureHGLocked() (*hg.AccountService, error) {
	if m.hgAcct == nil {
		_ = os.MkdirAll(m.douyinDir(), 0o700)
		cli, err := hg.New(hg.Config{ProfileDir: m.douyinDir(), Direct: true})
		if err != nil {
			return nil, err
		}
		m.hgCli = cli
		m.hgAcct = hg.NewAccountService(cli)
	}
	return m.hgAcct, nil
}

func (m *accountManager) ensureRRLocked() *rr.Client {
	if m.rr == nil {
		_ = os.MkdirAll(m.douyinDir(), 0o700)
		m.rr = rr.New(rr.Config{
			ProfileDir:   m.douyinDir(),
			Direct:       true,
			APIBase:      m.endpoints.rrAPIBase,
			FallbackBase: m.endpoints.rrAPIBase,
		})
	}
	return m.rr
}

// List returns all built-in and CapCookieAuth plugin account cards in canonical UI order.
func (m *accountManager) List() []AccountView {
	specs := m.allPlatformSpecs()
	out := make([]AccountView, 0, len(specs))
	for _, p := range specs {
		out = append(out, m.inspectAccount(p))
	}
	return out
}

func (m *accountManager) Account(platform string) (AccountView, error) {
	spec, ok := m.lookupPlatformSpec(platform)
	if !ok {
		return AccountView{}, errNotFoundInput("未知平台：" + platform)
	}
	return m.inspectAccount(spec), nil
}

func (m *accountManager) inspectAccount(spec platformSpec) AccountView {
	view := AccountView{
		Platform:       spec.id,
		Label:          spec.label,
		SupportsQR:     spec.supportsQR,
		SupportsCookie: spec.supportsCookie,
		CookieHint:     spec.cookieHint,
	}
	path := m.sessionAbsPath(spec)
	raw, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return view
	}
	modTime := ""
	if fi, serr := os.Stat(path); serr == nil {
		modTime = fi.ModTime().UTC().Format(time.RFC3339)
	}

	switch spec.id {
	case "bili":
		var s bili.Session
		if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s.SESSDATA) != "" {
			view.LoggedIn = true
			view.Username = firstNonEmpty(s.Account.Name, s.DedeUserID)
			view.VIP = s.Account.IsVIP()
			view.UpdatedAt = modTime
		}
	case "ximalaya":
		var s xm.Session
		if json.Unmarshal(raw, &s) == nil {
			if uid, tok, ok := xm.NormalizeToken(s.Token); ok {
				view.LoggedIn = true
				view.Username = firstNonEmpty(s.Nickname, "用户"+uid, tok[:min(len(tok), 8)])
				view.VIP = s.IsVIP
				view.UpdatedAt = modTime
			}
		}
	case "huya":
		var cs []dy.Cookie
		if json.Unmarshal(raw, &cs) == nil && hasLivePlatformAuth("huya", cs) {
			view.LoggedIn = true
			nick := cookieVal(cs, "udb_n")
			if u, uerr := url.QueryUnescape(nick); uerr == nil && u != "" {
				nick = u
			}
			view.Username = firstNonEmpty(nick, cookieVal(cs, "yyuid"), "已导入 Cookie")
			view.UpdatedAt = modTime
		}
	case "douyu":
		var cs []dy.Cookie
		if json.Unmarshal(raw, &cs) == nil && hasLivePlatformAuth("douyu", cs) {
			view.LoggedIn = true
			nick := cookieVal(cs, "acf_nickname")
			if u, uerr := url.QueryUnescape(nick); uerr == nil && u != "" {
				nick = u
			}
			view.Username = firstNonEmpty(nick, cookieVal(cs, "acf_uid"), "已导入 Cookie")
			view.UpdatedAt = modTime
		}
	case "douyin":
		var cs []dy.Cookie
		if json.Unmarshal(raw, &cs) == nil && dy.LoggedIn(cs) {
			view.LoggedIn = true
			view.Username = firstNonEmpty(cookieVal(cs, "uid_tt"), "已导入 Cookie")
			view.UpdatedAt = modTime
		}
	case "tiktok":
		var cs []dy.Cookie
		if json.Unmarshal(raw, &cs) == nil && tiktok.LoggedIn(cs) {
			view.LoggedIn = true
			view.Username = firstNonEmpty(cookieVal(cs, "uid_tt"), "已导入 Cookie")
			view.UpdatedAt = modTime
		}
	case "fanqie":
		var outer map[string]string
		if json.Unmarshal(raw, &outer) == nil {
			if inner, ok := outer[fq.AuthSecretKey]; ok && strings.TrimSpace(inner) != "" {
				var sess struct {
					Cookies   map[string]string `json:"cookies"`
					Expired   bool              `json:"expired"`
					UserID    string            `json:"user_id"`
					Nickname  string            `json:"nickname"`
					IsVIP     bool              `json:"is_vip"`
					UpdatedAt time.Time         `json:"updated_at"`
				}
				if json.Unmarshal([]byte(inner), &sess) == nil && !sess.Expired && len(sess.Cookies) > 0 {
					view.LoggedIn = true
					view.Username = firstNonEmpty(sess.Nickname, sess.UserID, "已导入 Cookie")
					view.VIP = sess.IsVIP
					if !sess.UpdatedAt.IsZero() {
						view.UpdatedAt = sess.UpdatedAt.UTC().Format(time.RFC3339)
					} else {
						view.UpdatedAt = modTime
					}
				}
			}
		}
	case "youtube":
		var sess struct {
			OAuth *struct {
				AccessToken  string `json:"accessToken"`
				RefreshToken string `json:"refreshToken"`
			} `json:"oauth"`
			Account struct {
				Name   string `json:"name"`
				Handle string `json:"handle"`
			} `json:"account"`
		}
		if json.Unmarshal(raw, &sess) == nil && sess.OAuth != nil &&
			(strings.TrimSpace(sess.OAuth.RefreshToken) != "" || strings.TrimSpace(sess.OAuth.AccessToken) != "") {
			view.LoggedIn = true
			view.Username = firstNonEmpty(sess.Account.Name, sess.Account.Handle, "YouTube OAuth")
			view.UpdatedAt = modTime
		}
	case "hongguo":
		var sess struct {
			Cookie  string `json:"cookie"`
			Account struct {
				UserID string `json:"user_id"`
				Name   string `json:"name"`
			} `json:"account"`
			SavedAt int64 `json:"saved_at"`
		}
		if json.Unmarshal(raw, &sess) == nil && strings.TrimSpace(sess.Cookie) != "" {
			view.LoggedIn = true
			view.Username = firstNonEmpty(sess.Account.Name, sess.Account.UserID, "已登录")
			if sess.SavedAt > 0 {
				view.UpdatedAt = time.Unix(sess.SavedAt, 0).UTC().Format(time.RFC3339)
			} else {
				view.UpdatedAt = modTime
			}
		}
	case "renren":
		var sess struct {
			Token   string     `json:"token"`
			Account rr.Account `json:"account"`
		}
		if json.Unmarshal(raw, &sess) == nil && strings.TrimSpace(sess.Token) != "" {
			view.LoggedIn = true
			view.Username = firstNonEmpty(sess.Account.Nickname, sess.Account.Mobile, sess.Account.ID, "已登录")
			view.VIP = sess.Account.IsVIP
			view.UpdatedAt = modTime
		}
	default:
		if spec.isPlugin {
			m.populatePluginAccountView(&view, spec.id, raw, modTime)
		}
	}
	return view
}

func (m *accountManager) populatePluginAccountView(view *AccountView, pluginID string, raw []byte, modTime string) {
	info := companion.InspectPluginSession(pluginID, raw)
	if info.LoggedIn {
		view.LoggedIn = true
		view.Username = firstNonEmpty(info.Username, "已导入 Cookie")
		view.UpdatedAt = modTime
	}
	if m.plugins != nil {
		if inst := m.plugins.Loaded(pluginID); inst != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			st, err := inst.AuthStatus(ctx)
			cancel()
			if err == nil && st.SignedIn {
				view.LoggedIn = true
				view.Username = firstNonEmpty(st.Nickname, st.UserID, view.Username, "已导入 Cookie")
				if view.UpdatedAt == "" {
					view.UpdatedAt = modTime
				}
			}
		}
	}
}

// IsSessionExportable checks whether a relative session path under dataDir holds
// an active login session (avoiding exporting blank deviceId-only or guest-only files).
func (m *accountManager) IsSessionExportable(relPath string) bool {
	for _, spec := range m.allPlatformSpecs() {
		if spec.relSessionPath == relPath {
			return m.inspectAccount(spec).LoggedIn
		}
	}
	if id, ok := companion.PluginSessionIDFromPath(relPath); ok {
		raw, err := os.ReadFile(filepath.Join(m.dataDir, filepath.FromSlash(relPath)))
		return err == nil && companion.InspectPluginSession(id, raw).LoggedIn
	}
	if _, ok := companion.PluginSecretsIDFromPath(relPath); ok {
		raw, err := os.ReadFile(filepath.Join(m.dataDir, filepath.FromSlash(relPath)))
		return err == nil && companion.HasPluginSecrets(raw)
	}
	return true
}

func (m *accountManager) putQR(q *activeQR) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, old := range m.qrs {
		if now.After(old.expiresAt) || now.Sub(old.createdAt) > qrSessionTTL {
			delete(m.qrs, id)
		}
	}
	if len(m.qrs) >= maxQRSessions {
		var oldestID string
		var oldestAt time.Time
		for id, cur := range m.qrs {
			if oldestID == "" || cur.createdAt.Before(oldestAt) {
				oldestID, oldestAt = id, cur.createdAt
			}
		}
		if oldestID != "" {
			delete(m.qrs, oldestID)
		}
	}
	m.qrs[q.id] = q
}

func (m *accountManager) getQR(platform, qrID string) (*activeQR, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.qrs[qrID]
	if !ok || q.platform != platform {
		return nil, false
	}
	if time.Now().After(q.expiresAt) {
		delete(m.qrs, qrID)
		return nil, false
	}
	return q, true
}

func (m *accountManager) deleteQR(qrID string) {
	m.mu.Lock()
	delete(m.qrs, qrID)
	m.mu.Unlock()
}

// StartQR initiates a pure-Go QR login flow for platforms with supportsQr=true.
func (m *accountManager) StartQR(ctx context.Context, platform string) (QRStartView, error) {
	spec, ok := m.lookupPlatformSpec(platform)
	if !ok {
		return QRStartView{}, errNotFoundInput("未知平台：" + platform)
	}
	if !spec.supportsQR {
		return QRStartView{}, errBadInput(spec.label + " 不支持无浏览器直接扫码，请使用「导入 Cookie」")
	}

	now := time.Now()
	qrID := spec.id + "-" + cryptoRandHex(12)

	switch spec.id {
	case "bili":
		m.mu.Lock()
		cli := m.ensureBiliLocked()
		m.mu.Unlock()
		qr, err := cli.QRGenerate(ctx)
		if err != nil {
			return QRStartView{}, err
		}
		dataURL, err := encodeQRDataURL(qr.URL)
		if err != nil {
			return QRStartView{}, err
		}
		exp := 180
		m.putQR(&activeQR{
			id: qrID, platform: spec.id, createdAt: now,
			expiresAt: now.Add(time.Duration(exp) * time.Second),
			biliKey:   qr.Key,
		})
		return QRStartView{QRID: qrID, QRURL: qr.URL, QRImageDataURL: dataURL, ExpiresIn: exp}, nil

	case "ximalaya":
		m.mu.Lock()
		cli := m.ensureXMLocked()
		m.mu.Unlock()
		qr, err := cli.QRStart(ctx)
		if err != nil {
			return QRStartView{}, err
		}
		exp := qr.ExpiresIn
		if exp <= 0 {
			exp = 120
		}
		dataURL := qr.DataURL
		if !strings.HasPrefix(dataURL, "data:image/") && len(qr.ImagePNG) > 0 {
			dataURL = pngBytesToDataURL(qr.ImagePNG)
		}
		m.putQR(&activeQR{
			id: qrID, platform: spec.id, createdAt: now,
			expiresAt: now.Add(time.Duration(exp) * time.Second),
			xmID:      qr.ID,
		})
		return QRStartView{QRID: qrID, QRURL: "", QRImageDataURL: dataURL, ExpiresIn: exp}, nil

	case "huya":
		login := huya.NewQRLogin(m.endpoints.huyaUDBURL)
		pngBytes, err := login.Start(ctx)
		if err != nil {
			return QRStartView{}, err
		}
		exp := 180
		m.putQR(&activeQR{
			id: qrID, platform: spec.id, createdAt: now,
			expiresAt: now.Add(time.Duration(exp) * time.Second),
			huyaLogin: login,
		})
		return QRStartView{QRID: qrID, QRURL: "", QRImageDataURL: pngBytesToDataURL(pngBytes), ExpiresIn: exp}, nil

	case "douyu":
		login := newDouyuQRSession(m.endpoints.douyuPassport, m.httpClient.Transport)
		code, qrURL, exp, err := login.Start(ctx)
		if err != nil {
			return QRStartView{}, err
		}
		_ = code
		dataURL, err := encodeQRDataURL(qrURL)
		if err != nil {
			return QRStartView{}, err
		}
		if exp <= 0 {
			exp = 300
		}
		m.putQR(&activeQR{
			id: qrID, platform: spec.id, createdAt: now,
			expiresAt:  now.Add(time.Duration(exp) * time.Second),
			douyuLogin: login,
		})
		return QRStartView{QRID: qrID, QRURL: qrURL, QRImageDataURL: dataURL, ExpiresIn: exp}, nil

	case "youtube":
		m.mu.Lock()
		cli := m.ensureYTLocked()
		m.mu.Unlock()
		dc, err := cli.StartDeviceLogin(ctx)
		if err != nil {
			return QRStartView{}, err
		}
		targetURL := firstNonEmpty(dc.ActivateURL, dc.VerificationURL)
		dataURL, err := encodeQRDataURL(targetURL)
		if err != nil {
			return QRStartView{}, err
		}
		exp := dc.ExpiresIn
		if exp <= 0 {
			exp = 600
		}
		m.putQR(&activeQR{
			id: qrID, platform: spec.id, createdAt: now,
			expiresAt: now.Add(time.Duration(exp) * time.Second),
			ytDevCode: dc.DeviceCode,
		})
		return QRStartView{QRID: qrID, QRURL: targetURL, QRImageDataURL: dataURL, ExpiresIn: exp}, nil

	case "hongguo":
		m.mu.Lock()
		acct, err := m.ensureHGLocked()
		m.mu.Unlock()
		if err != nil {
			return QRStartView{}, err
		}
		qr, err := acct.QRGenerate(ctx)
		if err != nil {
			return QRStartView{}, err
		}
		exp := 120
		if !qr.ExpiresAt.IsZero() {
			exp = max(int(time.Until(qr.ExpiresAt).Seconds()), 30)
		}
		m.putQR(&activeQR{
			id: qrID, platform: spec.id, createdAt: now,
			expiresAt: now.Add(time.Duration(exp) * time.Second),
			hgAttempt: qr.AttemptID,
		})
		return QRStartView{QRID: qrID, QRURL: "", QRImageDataURL: pngBytesToDataURL(qr.ImageBytes), ExpiresIn: exp}, nil

	case "renren":
		m.mu.Lock()
		cli := m.ensureRRLocked()
		m.mu.Unlock()
		qr, err := cli.QRStart(ctx)
		if err != nil {
			return QRStartView{}, err
		}
		content := firstNonEmpty(qr.Content, qr.Mark)
		dataURL, err := encodeQRDataURL(content)
		if err != nil {
			return QRStartView{}, err
		}
		exp := 120
		m.putQR(&activeQR{
			id: qrID, platform: spec.id, createdAt: now,
			expiresAt: now.Add(time.Duration(exp) * time.Second),
			rrMark:    qr.Mark,
		})
		return QRStartView{QRID: qrID, QRURL: content, QRImageDataURL: dataURL, ExpiresIn: exp}, nil
	}

	return QRStartView{}, errBadInput("不支持扫码登录：" + spec.label)
}

// PollQR checks scan progress and persists the session file immediately on confirmation.
func (m *accountManager) PollQR(ctx context.Context, platform, qrID string) (QRPollView, error) {
	spec, ok := m.lookupPlatformSpec(platform)
	if !ok {
		return QRPollView{}, errNotFoundInput("未知平台：" + platform)
	}
	qrID = strings.TrimSpace(qrID)
	if qrID == "" {
		return QRPollView{}, errBadInput("缺少 qrId")
	}
	att, found := m.getQR(spec.id, qrID)
	if !found {
		return QRPollView{
			State:   "expired",
			Message: "二维码已过期，请点击刷新",
			Account: m.inspectAccount(spec),
		}, nil
	}

	switch spec.id {
	case "bili":
		m.mu.Lock()
		cli := m.ensureBiliLocked()
		m.mu.Unlock()
		res, err := cli.QRPoll(ctx, att.biliKey)
		if err != nil {
			return QRPollView{}, err
		}
		switch res.Status {
		case bili.QRScanned:
			return QRPollView{State: "scanned", Message: firstNonEmpty(res.Message, "已扫码，请在手机确认"), Account: m.inspectAccount(spec)}, nil
		case bili.QRExpired:
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: firstNonEmpty(res.Message, "二维码已过期"), Account: m.inspectAccount(spec)}, nil
		case bili.QRSuccess:
			m.deleteQR(qrID)
			return QRPollView{State: "confirmed", Message: "登录成功", Account: m.inspectAccount(spec)}, nil
		default:
			return QRPollView{State: "waiting", Message: firstNonEmpty(res.Message, "请打开哔哩哔哩 App 扫码"), Account: m.inspectAccount(spec)}, nil
		}

	case "ximalaya":
		m.mu.Lock()
		cli := m.ensureXMLocked()
		m.mu.Unlock()
		res, err := cli.QRPoll(ctx, att.xmID)
		if errors.Is(err, xm.ErrQRExpired) {
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: "二维码已过期", Account: m.inspectAccount(spec)}, nil
		}
		if err != nil {
			return QRPollView{}, err
		}
		switch res.Status {
		case xm.QROK:
			m.deleteQR(qrID)
			return QRPollView{State: "confirmed", Message: "登录成功", Account: m.inspectAccount(spec)}, nil
		case xm.QRExpired:
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: firstNonEmpty(res.Message, "二维码已过期"), Account: m.inspectAccount(spec)}, nil
		default:
			return QRPollView{State: "waiting", Message: firstNonEmpty(res.Message, "请打开喜马拉雅 App 扫码"), Account: m.inspectAccount(spec)}, nil
		}

	case "huya":
		stage, cookies, err := att.huyaLogin.Poll(ctx)
		if errors.Is(err, huya.ErrQRExpired) {
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: "虎牙二维码已过期", Account: m.inspectAccount(spec)}, nil
		}
		if err != nil {
			return QRPollView{}, err
		}
		switch stage {
		case huya.QRScanned:
			return QRPollView{State: "scanned", Message: "已扫码，请在手机确认", Account: m.inspectAccount(spec)}, nil
		case huya.QRConfirmed:
			m.deleteQR(qrID)
			list := httpCookiesToDY(cookies, ".huya.com")
			if !hasLivePlatformAuth("huya", list) {
				return QRPollView{}, errors.New("虎牙已确认扫码，但未返回有效登录 Cookie")
			}
			raw, err := json.MarshalIndent(list, "", "  ")
			if err != nil {
				return QRPollView{}, err
			}
			if err := writeAtomic0600(m.sessionAbsPath(spec), raw); err != nil {
				return QRPollView{}, err
			}
			return QRPollView{State: "confirmed", Message: "登录成功", Account: m.inspectAccount(spec)}, nil
		default:
			return QRPollView{State: "waiting", Message: "请打开虎牙直播 App 扫码", Account: m.inspectAccount(spec)}, nil
		}

	case "douyu":
		state, cookies, msg, err := att.douyuLogin.Poll(ctx)
		if err != nil {
			return QRPollView{}, err
		}
		switch state {
		case "scanned":
			return QRPollView{State: "scanned", Message: firstNonEmpty(msg, "已扫码，请在手机确认"), Account: m.inspectAccount(spec)}, nil
		case "expired":
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: firstNonEmpty(msg, "斗鱼二维码已过期"), Account: m.inspectAccount(spec)}, nil
		case "confirmed":
			m.deleteQR(qrID)
			list := httpCookiesToDY(cookies, ".douyu.com")
			if !hasLivePlatformAuth("douyu", list) {
				return QRPollView{}, errors.New("斗鱼已确认扫码，但未返回有效登录 Cookie")
			}
			raw, err := json.MarshalIndent(list, "", "  ")
			if err != nil {
				return QRPollView{}, err
			}
			if err := writeAtomic0600(m.sessionAbsPath(spec), raw); err != nil {
				return QRPollView{}, err
			}
			return QRPollView{State: "confirmed", Message: "登录成功", Account: m.inspectAccount(spec)}, nil
		default:
			return QRPollView{State: "waiting", Message: firstNonEmpty(msg, "请打开斗鱼 App 扫码"), Account: m.inspectAccount(spec)}, nil
		}

	case "youtube":
		m.mu.Lock()
		cli := m.ensureYTLocked()
		m.mu.Unlock()
		res, err := cli.PollDeviceLogin(ctx, att.ytDevCode)
		if err != nil {
			return QRPollView{}, err
		}
		switch res.Status {
		case yt.DeviceAuthSuccess:
			m.deleteQR(qrID)
			return QRPollView{State: "confirmed", Message: "登录成功", Account: m.inspectAccount(spec)}, nil
		case yt.DeviceAuthExpired, yt.DeviceAuthDenied:
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: firstNonEmpty(res.Message, "授权码已失效"), Account: m.inspectAccount(spec)}, nil
		default:
			return QRPollView{State: "waiting", Message: firstNonEmpty(res.Message, "请在手机浏览器确认授权"), Account: m.inspectAccount(spec)}, nil
		}

	case "hongguo":
		m.mu.Lock()
		acct, err := m.ensureHGLocked()
		m.mu.Unlock()
		if err != nil {
			return QRPollView{}, err
		}
		res, err := acct.QRPoll(ctx, att.hgAttempt)
		if errors.Is(err, hg.ErrQRAttemptGone) {
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: "二维码已过期", Account: m.inspectAccount(spec)}, nil
		}
		if err != nil {
			return QRPollView{}, err
		}
		switch res.Status {
		case hg.QRScanned:
			return QRPollView{State: "scanned", Message: "已扫码，请在手机确认", Account: m.inspectAccount(spec)}, nil
		case hg.QRExpired, hg.QRCancelled, hg.QRRefreshed:
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: "二维码已失效，请刷新", Account: m.inspectAccount(spec)}, nil
		case hg.QRConfirmed:
			m.deleteQR(qrID)
			if _, err := acct.QRComplete(ctx, att.hgAttempt); err != nil {
				return QRPollView{}, err
			}
			return QRPollView{State: "confirmed", Message: "登录成功", Account: m.inspectAccount(spec)}, nil
		default:
			return QRPollView{State: "waiting", Message: "请打开红果短剧 App 扫码", Account: m.inspectAccount(spec)}, nil
		}

	case "renren":
		m.mu.Lock()
		cli := m.ensureRRLocked()
		m.mu.Unlock()
		res, err := cli.QRPoll(ctx, att.rrMark)
		if errors.Is(err, rr.ErrQRExpired) {
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: "二维码已过期", Account: m.inspectAccount(spec)}, nil
		}
		if err != nil {
			return QRPollView{}, err
		}
		switch res.Status {
		case rr.QRSuccess:
			m.deleteQR(qrID)
			return QRPollView{State: "confirmed", Message: "登录成功", Account: m.inspectAccount(spec)}, nil
		case rr.QRExpired:
			m.deleteQR(qrID)
			return QRPollView{State: "expired", Message: firstNonEmpty(res.Message, "二维码已过期"), Account: m.inspectAccount(spec)}, nil
		default:
			return QRPollView{State: "waiting", Message: firstNonEmpty(res.Message, "请打开人人视频 App 扫码"), Account: m.inspectAccount(spec)}, nil
		}
	}

	return QRPollView{}, errBadInput("不支持扫码登录：" + spec.label)
}

// ImportCookie imports a Cookie header, Cookie-Editor JSON array, Netscape
// cookies.txt, or platform session JSON and persists it atomically (0600).
func (m *accountManager) ImportCookie(ctx context.Context, platform, rawInput string) (AccountView, error) {
	spec, ok := m.lookupPlatformSpec(platform)
	if !ok {
		return AccountView{}, errNotFoundInput("未知平台：" + platform)
	}
	trimmed := strings.TrimSpace(rawInput)
	if trimmed == "" {
		return AccountView{}, errBadInput("请粘贴有效的 Cookie 或会话内容")
	}

	switch spec.id {
	case "bili":
		m.mu.Lock()
		cli := m.ensureBiliLocked()
		m.mu.Unlock()
		cookieArg, directSess, hasDirectSess := normalizeBiliImportInput(trimmed)
		if _, err := cli.ImportCookie(ctx, cookieArg); err != nil {
			var urlErr *url.Error
			if hasDirectSess && errors.As(err, &urlErr) {
				cli.SetSession(directSess)
			} else {
				return AccountView{}, errBadInput(err.Error())
			}
		}
		return m.inspectAccount(spec), nil

	case "ximalaya":
		m.mu.Lock()
		cli := m.ensureXMLocked()
		m.mu.Unlock()
		if _, err := cli.ImportCookie(ctx, trimmed); err != nil {
			return AccountView{}, errBadInput("喜马拉雅 Cookie 导入失败（需包含 1&_token）：" + err.Error())
		}
		return m.inspectAccount(spec), nil

	case "huya":
		cs, err := parseDomainCookies(trimmed, "huya.com", ".huya.com")
		if err != nil {
			return AccountView{}, errBadInput("虎牙 Cookie 格式错误：" + err.Error())
		}
		if !hasLivePlatformAuth("huya", cs) {
			return AccountView{}, errBadInput("未检测到虎牙登录凭据（需包含 yyuid / udb_biztoken / udb_l）")
		}
		data, err := json.MarshalIndent(cs, "", "  ")
		if err != nil {
			return AccountView{}, err
		}
		if err := writeAtomic0600(m.sessionAbsPath(spec), data); err != nil {
			return AccountView{}, err
		}
		return m.inspectAccount(spec), nil

	case "douyu":
		cs, err := parseDomainCookies(trimmed, "douyu.com", ".douyu.com")
		if err != nil {
			return AccountView{}, errBadInput("斗鱼 Cookie 格式错误：" + err.Error())
		}
		if !hasLivePlatformAuth("douyu", cs) {
			return AccountView{}, errBadInput("未检测到斗鱼登录凭据（需包含 acf_auth / acf_uid / wan_auth37wan）")
		}
		data, err := json.MarshalIndent(cs, "", "  ")
		if err != nil {
			return AccountView{}, err
		}
		if err := writeAtomic0600(m.sessionAbsPath(spec), data); err != nil {
			return AccountView{}, err
		}
		return m.inspectAccount(spec), nil

	case "douyin":
		cs, err := parseDomainCookies(trimmed, "douyin.com", ".douyin.com")
		if err != nil {
			return AccountView{}, errBadInput("抖音 Cookie 格式错误：" + err.Error())
		}
		cs = ensureSessionIDAlias(cs)
		if !dy.LoggedIn(cs) {
			return AccountView{}, errBadInput("未检测到抖音登录凭据（缺少 sessionid）")
		}
		data, err := json.MarshalIndent(cs, "", "  ")
		if err != nil {
			return AccountView{}, err
		}
		if err := writeAtomic0600(m.sessionAbsPath(spec), data); err != nil {
			return AccountView{}, err
		}
		return m.inspectAccount(spec), nil

	case "tiktok":
		cs, err := tiktok.ParseImportedCookies(trimmed)
		if err != nil {
			return AccountView{}, errBadInput(err.Error())
		}
		if !tiktok.LoggedIn(cs) {
			return AccountView{}, errBadInput("未检测到 TikTok 登录凭据（缺少 sessionid / sid_tt）")
		}
		data, err := json.MarshalIndent(cs, "", "  ")
		if err != nil {
			return AccountView{}, err
		}
		if err := writeAtomic0600(m.sessionAbsPath(spec), data); err != nil {
			return AccountView{}, err
		}
		return m.inspectAccount(spec), nil

	case "fanqie":
		if err := m.importFanqieCookie(trimmed, m.sessionAbsPath(spec)); err != nil {
			return AccountView{}, err
		}
		return m.inspectAccount(spec), nil

	case "youtube":
		if err := m.importYouTubeSession(trimmed, m.sessionAbsPath(spec)); err != nil {
			return AccountView{}, err
		}
		return m.inspectAccount(spec), nil

	case "hongguo":
		if err := m.importHongguoSession(trimmed, m.sessionAbsPath(spec)); err != nil {
			return AccountView{}, err
		}
		return m.inspectAccount(spec), nil

	case "renren":
		if err := m.importRenrenSession(ctx, trimmed, m.sessionAbsPath(spec)); err != nil {
			return AccountView{}, err
		}
		return m.inspectAccount(spec), nil
	default:
		if spec.isPlugin {
			if err := m.importPluginCookie(spec, trimmed); err != nil {
				return AccountView{}, err
			}
			return m.inspectAccount(spec), nil
		}
	}

	return AccountView{}, errBadInput("不支持导入：" + spec.label)
}

type persistedPluginCookie struct {
	Name       string     `json:"name"`
	Value      string     `json:"value"`
	Domain     string     `json:"domain,omitempty"`
	HostOnly   bool       `json:"host_only,omitempty"`
	Path       string     `json:"path,omitempty"`
	Expires    *time.Time `json:"expires,omitempty"`
	HttpOnly   bool       `json:"http_only,omitempty"`
	Secure     bool       `json:"secure,omitempty"`
	FromImport bool       `json:"from_import,omitempty"`
}

type persistedPluginSession struct {
	Cookie          string                  `json:"cookie,omitempty"`
	AnonymousID     string                  `json:"anonymous_id,omitempty"`
	IsAuthenticated bool                    `json:"is_authenticated,omitempty"`
	UserID          string                  `json:"user_id,omitempty"`
	Nickname        string                  `json:"nickname,omitempty"`
	Cookies         []persistedPluginCookie `json:"cookies,omitempty"`
}

func (m *accountManager) importPluginCookie(spec platformSpec, trimmed string) error {
	id := strings.ToLower(strings.TrimSpace(spec.id))
	rule, hasRule := builtinPluginCookieRules[id]

	cs, err := parseDomainCookiesFor(trimmed, rule.matchDomains, "")
	if err != nil {
		return errBadInput(spec.label + " Cookie 格式错误：" + err.Error())
	}
	pairs := make([]string, 0, len(cs))
	for _, ck := range cs {
		if ck.Name != "" && ck.Value != "" {
			pairs = append(pairs, ck.Name+"="+ck.Value)
		}
	}
	cookieHeader := strings.Join(pairs, "; ")
	if cookieHeader == "" {
		return errBadInput("未解析到有效的 Cookie 键值对")
	}

	for _, reqKey := range rule.requiredKeys {
		if cookieVal(cs, reqKey) == "" {
			msg := rule.missingHint
			if msg == "" {
				msg = spec.label + " 缺少必需的登录 Cookie：" + reqKey
			}
			return errBadInput(msg)
		}
	}

	// Preserve user_id/nickname if the user pasted an exported <plugin>-session.json.
	var pastedMeta struct {
		UserID   string `json:"user_id"`
		Nickname string `json:"nickname"`
	}
	if strings.HasPrefix(trimmed, "{") {
		_ = json.Unmarshal([]byte(trimmed), &pastedMeta)
	}

	if hasRule {
		domains := rule.persistDomains
		if len(domains) == 0 {
			domains = []string{""}
		}
		persisted := make([]persistedPluginCookie, 0, len(cs)*len(domains))
		for _, dom := range domains {
			for _, ck := range cs {
				if ck.Name == "" || ck.Value == "" {
					continue
				}
				persisted = append(persisted, persistedPluginCookie{
					Name:       ck.Name,
					Value:      ck.Value,
					Domain:     dom,
					HostOnly:   false,
					Path:       firstNonEmpty(ck.Path, "/"),
					HttpOnly:   ck.HTTPOnly,
					Secure:     ck.Secure,
					FromImport: true,
				})
			}
		}
		doc := persistedPluginSession{
			IsAuthenticated: true,
			UserID:          strings.TrimSpace(pastedMeta.UserID),
			Nickname:        strings.TrimSpace(pastedMeta.Nickname),
			Cookies:         persisted,
		}
		if id == "dongpian" {
			doc.Cookie = firstNonEmpty(cookieVal(cs, "ai_movie_session"), cookieHeader)
		}
		raw, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		if err := writeAtomic0600(m.sessionAbsPath(spec), raw); err != nil {
			return err
		}
		return nil
	}

	if m.plugins != nil {
		if inst, err := m.plugins.Open(spec.id); err == nil && inst != nil {
			if ierr := inst.ImportCookie(cookieHeader); ierr != nil && !errors.Is(ierr, plugin.ErrUnsupported) {
				return errBadInput(spec.label + " Cookie 导入失败：" + ierr.Error())
			}
		}
	}
	if !m.inspectAccount(spec).LoggedIn {
		persisted := make([]persistedPluginCookie, 0, len(cs))
		for _, ck := range cs {
			if ck.Name == "" || ck.Value == "" {
				continue
			}
			persisted = append(persisted, persistedPluginCookie{
				Name:       ck.Name,
				Value:      ck.Value,
				Domain:     strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ck.Domain)), "."),
				Path:       firstNonEmpty(ck.Path, "/"),
				HttpOnly:   ck.HTTPOnly,
				Secure:     ck.Secure,
				FromImport: true,
			})
		}
		doc := persistedPluginSession{
			Cookie:          cookieHeader,
			IsAuthenticated: true,
			UserID:          strings.TrimSpace(pastedMeta.UserID),
			Nickname:        strings.TrimSpace(pastedMeta.Nickname),
			Cookies:         persisted,
		}
		raw, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return err
		}
		if err := writeAtomic0600(m.sessionAbsPath(spec), raw); err != nil {
			return err
		}
	}
	return nil
}

// Logout clears in-memory state and deletes the persisted session file on disk.
func (m *accountManager) Logout(ctx context.Context, platform string) error {
	spec, ok := m.lookupPlatformSpec(platform)
	if !ok {
		return errNotFoundInput("未知平台：" + platform)
	}

	m.mu.Lock()
	for id, q := range m.qrs {
		if q.platform == spec.id {
			delete(m.qrs, id)
		}
	}
	var (
		biliCli = m.bili
		xmCli   = m.xm
		ytCli   = m.yt
		hgAcct  = m.hgAcct
		rrCli   = m.rr
	)
	switch spec.id {
	case "bili":
		m.bili = nil
	case "ximalaya":
		m.xm = nil
	case "youtube":
		m.yt = nil
	case "hongguo":
		m.hgAcct = nil
		m.hgCli = nil
	case "renren":
		m.rr = nil
	}
	m.mu.Unlock()

	switch spec.id {
	case "bili":
		if biliCli != nil {
			_ = biliCli.Logout(ctx)
		}
		_ = os.Remove(filepath.Join(m.douyinDir(), "bilibili-accounts.json"))
	case "ximalaya":
		if xmCli != nil {
			_ = xmCli.Logout(ctx)
		}
	case "youtube":
		if ytCli != nil {
			_ = ytCli.Logout()
		}
	case "hongguo":
		if hgAcct != nil {
			_ = hgAcct.Logout()
		}
	case "renren":
		if rrCli != nil {
			_ = rrCli.Logout(ctx)
		}
	default:
		if spec.isPlugin && m.plugins != nil {
			if inst := m.plugins.Loaded(spec.id); inst != nil {
				_ = inst.Logout(ctx)
			}
		}
	}

	if err := os.Remove(m.sessionAbsPath(spec)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (m *accountManager) importFanqieCookie(trimmed, sessionPath string) error {
	if strings.HasPrefix(trimmed, "{") {
		var encoded map[string]string
		if json.Unmarshal([]byte(trimmed), &encoded) == nil {
			if inner, ok := encoded[fq.AuthSecretKey]; ok && strings.TrimSpace(inner) != "" {
				out, err := fq.EncodeFileSecret(fq.AuthSecretKey, inner)
				if err != nil {
					return err
				}
				return writeAtomic0600(sessionPath, out)
			}
		}
	}
	cookies, err := parseFanqieCookies(trimmed)
	if err != nil {
		return errBadInput(err.Error())
	}
	dir := filepath.Dir(sessionPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	cfg := fq.DefaultConfig(dir)
	cfg.Secrets = fq.NewFileSecretStore(sessionPath)
	svc, err := fq.NewService(cfg)
	if err != nil {
		return err
	}
	defer svc.Close()
	st, err := svc.SetAuthCookies(cookies)
	if err != nil {
		return errBadInput("番茄小说 Cookie 格式错误：" + err.Error())
	}
	if !st.Authenticated {
		_ = svc.ClearAuth()
		_ = os.Remove(sessionPath)
		return errBadInput("未检测到有效的番茄小说登录 Cookie（需包含 sessionid / sid_tt / uid_tt）")
	}
	return nil
}

func (m *accountManager) importYouTubeSession(trimmed, sessionPath string) error {
	type ytOAuth struct {
		AccessToken  string    `json:"accessToken"`
		RefreshToken string    `json:"refreshToken"`
		ExpiresAt    time.Time `json:"expiresAt,omitempty"`
		ClientID     string    `json:"clientId,omitempty"`
		ClientSecret string    `json:"clientSecret,omitempty"`
		DeviceID     string    `json:"deviceId,omitempty"`
	}
	type ytPersisted struct {
		OAuth   *ytOAuth   `json:"oauth"`
		Account yt.Account `json:"account,omitempty"`
	}

	var doc ytPersisted
	if json.Unmarshal([]byte(trimmed), &doc) != nil || doc.OAuth == nil ||
		(strings.TrimSpace(doc.OAuth.RefreshToken) == "" && strings.TrimSpace(doc.OAuth.AccessToken) == "") {
		var flat struct {
			AccessToken   string `json:"accessToken"`
			AccessToken2  string `json:"access_token"`
			RefreshToken  string `json:"refreshToken"`
			RefreshToken2 string `json:"refresh_token"`
			ClientID      string `json:"clientId"`
			ClientSecret  string `json:"clientSecret"`
			Name          string `json:"name"`
		}
		if json.Unmarshal([]byte(trimmed), &flat) == nil {
			at := firstNonEmpty(flat.AccessToken, flat.AccessToken2)
			rt := firstNonEmpty(flat.RefreshToken, flat.RefreshToken2)
			if at != "" || rt != "" {
				doc = ytPersisted{
					OAuth: &ytOAuth{
						AccessToken:  at,
						RefreshToken: rt,
						ClientID:     flat.ClientID,
						ClientSecret: flat.ClientSecret,
					},
					Account: yt.Account{Name: flat.Name},
				}
			}
		}
	}
	if doc.OAuth == nil || (strings.TrimSpace(doc.OAuth.RefreshToken) == "" && strings.TrimSpace(doc.OAuth.AccessToken) == "") {
		return errBadInput("YouTube 同步使用设备扫码授权或 youtube-session.json OAuth JSON（含 refreshToken / accessToken）")
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic0600(sessionPath, raw); err != nil {
		return err
	}
	m.mu.Lock()
	m.yt = nil
	m.mu.Unlock()
	return nil
}

func (m *accountManager) importHongguoSession(trimmed, sessionPath string) error {
	type hgPersisted struct {
		Cookie  string     `json:"cookie"`
		Token   string     `json:"token,omitempty"`
		Account hg.Account `json:"account"`
		SavedAt int64      `json:"saved_at"`
	}
	var direct hgPersisted
	if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &direct) == nil && strings.TrimSpace(direct.Cookie) != "" {
		hasSess := false
		for _, part := range strings.Split(direct.Cookie, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			if ok && hg.IsSessionCookie(strings.TrimSpace(k)) && strings.TrimSpace(v) != "" {
				hasSess = true
				break
			}
		}
		if hasSess {
			if direct.SavedAt <= 0 {
				direct.SavedAt = time.Now().Unix()
			}
			raw, err := json.MarshalIndent(direct, "", "  ")
			if err != nil {
				return err
			}
			if err := writeAtomic0600(sessionPath, raw); err != nil {
				return err
			}
			m.mu.Lock()
			m.hgAcct = nil
			m.hgCli = nil
			m.mu.Unlock()
			return nil
		}
	}

	cs, err := parseDomainCookies(trimmed, "", "")
	if err != nil {
		return errBadInput("红果短剧 Cookie 格式错误：" + err.Error())
	}
	var pairs []string
	hasSess := false
	uid := ""
	for _, ck := range cs {
		if hg.IsSessionCookie(ck.Name) && ck.Value != "" {
			hasSess = true
		}
		if (ck.Name == "uid_tt" || ck.Name == "uid_tt_ss") && uid == "" {
			uid = ck.Value
		}
		pairs = append(pairs, ck.Name+"="+ck.Value)
	}
	if !hasSess {
		return errBadInput("未检测到红果短剧登录 Cookie（需包含 sessionid / sid_tt / sid_guard）")
	}
	doc := hgPersisted{
		Cookie:  strings.Join(pairs, "; "),
		Account: hg.Account{UserID: uid},
		SavedAt: time.Now().Unix(),
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic0600(sessionPath, raw); err != nil {
		return err
	}
	m.mu.Lock()
	m.hgAcct = nil
	m.hgCli = nil
	m.mu.Unlock()
	return nil
}

func (m *accountManager) importRenrenSession(ctx context.Context, trimmed, sessionPath string) error {
	type rrStored struct {
		DeviceID string     `json:"deviceId"`
		Token    string     `json:"token"`
		Account  rr.Account `json:"account,omitempty"`
	}
	var tok string
	var direct rrStored
	switch {
	case strings.HasPrefix(trimmed, "{"):
		if json.Unmarshal([]byte(trimmed), &direct) == nil && strings.TrimSpace(direct.Token) != "" {
			tok = strings.TrimSpace(direct.Token)
		}
	case strings.HasPrefix(trimmed, `"`):
		_ = json.Unmarshal([]byte(trimmed), &tok)
		tok = strings.TrimSpace(tok)
	default:
		if cs, err := parseDomainCookies(trimmed, "", ""); err == nil {
			tok = firstNonEmpty(cookieVal(cs, "token"), cookieVal(cs, "rr_token"))
		}
		if tok == "" && !strings.ContainsAny(trimmed, ";\n\r\t ") {
			tok = trimmed
		}
	}
	if tok == "" {
		return errBadInput("未识别到人人视频 token（可粘贴 token 字符串、{\"token\":\"...\"} 或 renren-session.json）")
	}

	m.mu.Lock()
	cli := m.ensureRRLocked()
	m.mu.Unlock()
	if _, err := cli.SaveToken(ctx, tok); err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			if direct.DeviceID == "" {
				direct.DeviceID = cryptoRandHex(16)
			}
			direct.Token = tok
			raw, merr := json.MarshalIndent(direct, "", "  ")
			if merr != nil {
				return merr
			}
			if werr := writeAtomic0600(sessionPath, raw); werr != nil {
				return werr
			}
			m.mu.Lock()
			m.rr = nil
			m.mu.Unlock()
			return nil
		}
		return errBadInput("人人视频 token 验证失败：" + err.Error())
	}
	return nil
}

func normalizeBiliImportInput(trimmed string) (string, bili.Session, bool) {
	var s bili.Session
	if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &s) == nil && strings.TrimSpace(s.SESSDATA) != "" {
		parts := []string{"SESSDATA=" + strings.TrimSpace(s.SESSDATA)}
		if s.BiliJCT != "" {
			parts = append(parts, "bili_jct="+strings.TrimSpace(s.BiliJCT))
		}
		if s.DedeUserID != "" {
			parts = append(parts, "DedeUserID="+strings.TrimSpace(s.DedeUserID))
		}
		if s.DedeUserIDMd5 != "" {
			parts = append(parts, "DedeUserID__ckMd5="+strings.TrimSpace(s.DedeUserIDMd5))
		}
		if s.SID != "" {
			parts = append(parts, "sid="+strings.TrimSpace(s.SID))
		}
		if s.BNut != "" {
			parts = append(parts, "b_nut="+strings.TrimSpace(s.BNut))
		}
		if s.RefreshToken != "" {
			parts = append(parts, "ac_time_value="+strings.TrimSpace(s.RefreshToken))
		}
		return strings.Join(parts, "; "), s, s.BiliJCT != ""
	}
	cs, err := parseDomainCookies(trimmed, "bilibili.com", ".bilibili.com")
	if err == nil {
		cand := bili.Session{
			SESSDATA:      cookieVal(cs, "SESSDATA"),
			BiliJCT:       cookieVal(cs, "bili_jct"),
			DedeUserID:    cookieVal(cs, "DedeUserID"),
			DedeUserIDMd5: cookieVal(cs, "DedeUserID__ckMd5"),
			SID:           cookieVal(cs, "sid"),
			BNut:          cookieVal(cs, "b_nut"),
			RefreshToken:  firstNonEmpty(cookieVal(cs, "ac_time_value"), cookieVal(cs, "refresh_token")),
		}
		if cand.SESSDATA != "" && cand.BiliJCT != "" {
			return trimmed, cand, true
		}
	}
	return trimmed, bili.Session{}, false
}

func parseFanqieCookies(trimmed string) (map[string]string, error) {
	cs, err := parseDomainCookies(trimmed, "", "")
	if err == nil && len(cs) > 0 {
		out := make(map[string]string, len(cs))
		for _, ck := range cs {
			if ck.Name != "" && ck.Value != "" {
				out[ck.Name] = ck.Value
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	if strings.HasPrefix(trimmed, "{") {
		var flat map[string]string
		if json.Unmarshal([]byte(trimmed), &flat) == nil && len(flat) > 0 {
			out := make(map[string]string, len(flat))
			for k, v := range flat {
				k, v = strings.TrimSpace(k), strings.TrimSpace(v)
				if k != "" && v != "" {
					out[k] = v
				}
			}
			if len(out) > 0 {
				return out, nil
			}
		}
	}
	return fq.ParseCookieString(trimmed)
}

// parseDomainCookies parses Cookie-Editor JSON arrays, {"cookies":[...]} or
// {"cookie":"..."} wrappers, Netscape cookies.txt, Copy-as-cURL commands, or
// raw Cookie header strings into []dy.Cookie.
func parseDomainCookies(raw, matchDomain, defaultDomain string) ([]dy.Cookie, error) {
	var matchDomains []string
	if strings.TrimSpace(matchDomain) != "" {
		matchDomains = []string{matchDomain}
	}
	return parseDomainCookiesFor(raw, matchDomains, defaultDomain)
}

func parseFlexibleCookieExpiryUnix(raw json.RawMessage) int64 {
	s := bytes.TrimSpace(raw)
	if len(s) == 0 || bytes.Equal(s, []byte("null")) {
		return 0
	}
	if s[0] == '"' {
		var str string
		if json.Unmarshal(s, &str) != nil {
			return 0
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return 0
		}
		if t, err := time.Parse(time.RFC3339Nano, str); err == nil && t.Year() > 1 {
			return t.Unix()
		}
		if t, err := time.Parse(time.RFC3339, str); err == nil && t.Year() > 1 {
			return t.Unix()
		}
		return 0
	}
	var num float64
	if json.Unmarshal(s, &num) == nil && !math.IsNaN(num) && !math.IsInf(num, 0) && num > 0 {
		return int64(math.Trunc(num))
	}
	return 0
}

func parseDomainCookiesFor(raw string, matchDomains []string, defaultDomain string) ([]dy.Cookie, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("空 Cookie")
	}

	type rawJSONCookie struct {
		Name           string          `json:"name"`
		Value          string          `json:"value"`
		Domain         string          `json:"domain"`
		Path           string          `json:"path"`
		Expires        json.RawMessage `json:"expires"`
		ExpirationDate json.RawMessage `json:"expirationDate"`
		Secure         bool            `json:"secure"`
		HTTPOnly       bool            `json:"httpOnly"`
		HTTPOnlySnake  bool            `json:"http_only"`
	}

	domainMatches := func(dom string) bool {
		if len(matchDomains) == 0 || strings.TrimSpace(dom) == "" {
			return true
		}
		d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(dom)), ".")
		for _, md := range matchDomains {
			m := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(md)), ".")
			if m == "" {
				continue
			}
			if d == m || strings.HasSuffix(d, "."+m) {
				return true
			}
		}
		return false
	}

	nowUnix := time.Now().Unix()
	var parsed []dy.Cookie
	switch {
	case strings.HasPrefix(s, "["):
		var arr []rawJSONCookie
		if err := json.Unmarshal([]byte(s), &arr); err != nil {
			return nil, err
		}
		for _, r := range arr {
			if !domainMatches(r.Domain) {
				continue
			}
			exp := parseFlexibleCookieExpiryUnix(r.Expires)
			if exp == 0 {
				exp = parseFlexibleCookieExpiryUnix(r.ExpirationDate)
			}
			if exp > 0 && exp <= nowUnix {
				continue
			}
			parsed = append(parsed, dy.Cookie{
				Name:     strings.TrimSpace(r.Name),
				Value:    strings.TrimSpace(r.Value),
				Domain:   strings.TrimSpace(r.Domain),
				Path:     strings.TrimSpace(r.Path),
				Expires:  exp,
				Secure:   r.Secure,
				HTTPOnly: r.HTTPOnly || r.HTTPOnlySnake,
			})
		}

	case strings.HasPrefix(s, "{"):
		var env struct {
			Cookie  string          `json:"cookie"`
			Cookies json.RawMessage `json:"cookies"`
		}
		if json.Unmarshal([]byte(s), &env) == nil && (env.Cookie != "" || len(bytes.TrimSpace(env.Cookies)) > 0) {
			if len(bytes.TrimSpace(env.Cookies)) > 0 && !bytes.Equal(bytes.TrimSpace(env.Cookies), []byte("null")) {
				var innerStr string
				if json.Unmarshal(env.Cookies, &innerStr) == nil {
					return parseDomainCookiesFor(innerStr, matchDomains, defaultDomain)
				}
				return parseDomainCookiesFor(string(env.Cookies), matchDomains, defaultDomain)
			}
			return parseDomainCookiesFor(env.Cookie, matchDomains, defaultDomain)
		}
		var flat map[string]string
		if err := json.Unmarshal([]byte(s), &flat); err != nil {
			return nil, err
		}
		for k, v := range flat {
			parsed = append(parsed, dy.Cookie{Name: strings.TrimSpace(k), Value: strings.TrimSpace(v)})
		}

	case strings.HasPrefix(strings.ToLower(s), "curl ") || strings.HasPrefix(strings.ToLower(s), "curl.exe "):
		flat := strings.NewReplacer("\\\r\n", " ", "\\\n", " ", "^\r\n", " ", "^\n", " ").Replace(s)
		hdr := ""
		if sub := reCurlCookieFlag.FindStringSubmatch(flat); len(sub) > 1 {
			hdr = sub[1]
		} else if sub := reCurlCookieHdr.FindStringSubmatch(flat); len(sub) > 1 {
			hdr = sub[1]
		}
		if strings.TrimSpace(hdr) == "" {
			return nil, errors.New("未在 cURL 命令中找到 Cookie")
		}
		return parseDomainCookiesFor(hdr, matchDomains, defaultDomain)

	default:
		for line := range strings.SplitSeq(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			httpOnly := false
			if strings.HasPrefix(strings.ToLower(line), "#httponly_") {
				httpOnly = true
				line = line[len("#httponly_"):]
			} else if strings.HasPrefix(line, "#") {
				continue
			}
			if cols := strings.Split(line, "\t"); len(cols) >= 7 {
				if !domainMatches(cols[0]) {
					continue
				}
				exp, _ := strconv.ParseInt(strings.TrimSpace(cols[4]), 10, 64)
				parsed = append(parsed, dy.Cookie{
					Domain:   strings.TrimSpace(cols[0]),
					Path:     strings.TrimSpace(cols[2]),
					Secure:   strings.EqualFold(strings.TrimSpace(cols[3]), "true"),
					Expires:  exp,
					HTTPOnly: httpOnly,
					Name:     strings.TrimSpace(cols[5]),
					Value:    strings.TrimSpace(cols[6]),
				})
				continue
			}
			if strings.HasPrefix(strings.ToLower(line), "cookie:") {
				line = strings.TrimSpace(line[len("cookie:"):])
			}
			line = strings.Trim(line, `"'`)
			for part := range strings.SplitSeq(line, ";") {
				k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
				if !ok {
					continue
				}
				parsed = append(parsed, dy.Cookie{
					Name:  strings.TrimSpace(k),
					Value: strings.Trim(strings.TrimSpace(v), `"`),
				})
			}
		}
	}

	defaultExp := time.Now().Add(90 * 24 * time.Hour).Unix()
	seen := make(map[string]int, len(parsed))
	out := make([]dy.Cookie, 0, len(parsed))
	for _, ck := range parsed {
		ck.Name = strings.TrimSpace(ck.Name)
		ck.Value = strings.TrimSpace(ck.Value)
		if ck.Name == "" || ck.Value == "" || strings.ContainsAny(ck.Name, " \t\r\n") {
			continue
		}
		if ck.Domain == "" && defaultDomain != "" {
			ck.Domain = defaultDomain
		}
		if ck.Path == "" {
			ck.Path = "/"
		}
		if ck.Expires <= 0 {
			ck.Expires = defaultExp
		}
		if idx, exists := seen[ck.Name]; exists {
			out[idx] = ck
		} else {
			seen[ck.Name] = len(out)
			out = append(out, ck)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("未解析到任何有效 Cookie 键值对")
	}
	return out, nil
}

func ensureSessionIDAlias(cs []dy.Cookie) []dy.Cookie {
	if dy.LoggedIn(cs) {
		return cs
	}
	for _, ck := range cs {
		if (ck.Name == "sessionid_ss" || ck.Name == "sid_tt") && ck.Value != "" {
			alias := ck
			alias.Name = "sessionid"
			return append(cs, alias)
		}
	}
	return cs
}

func hasLivePlatformAuth(platform string, cs []dy.Cookie) bool {
	for _, ck := range cs {
		name := strings.ToLower(strings.TrimSpace(ck.Name))
		val := strings.TrimSpace(ck.Value)
		if val == "" {
			continue
		}
		switch platform {
		case "huya":
			if (name == "yyuid" && val != "0") || name == "udb_biztoken" || name == "udb_l" || name == "udb_n" {
				return true
			}
		case "douyu":
			if name == "acf_auth" || (name == "acf_uid" && val != "0") || name == "wan_auth37wan" {
				return true
			}
		}
	}
	return false
}

func httpCookiesToDY(cookies []*http.Cookie, defaultDomain string) []dy.Cookie {
	defaultExp := time.Now().Add(90 * 24 * time.Hour).Unix()
	seen := make(map[string]int, len(cookies))
	out := make([]dy.Cookie, 0, len(cookies))
	for _, ck := range cookies {
		if ck == nil || ck.MaxAge < 0 {
			continue
		}
		name := strings.TrimSpace(ck.Name)
		val := strings.TrimSpace(ck.Value)
		if name == "" || val == "" {
			continue
		}
		exp := defaultExp
		if !ck.Expires.IsZero() {
			exp = ck.Expires.Unix()
		}
		d := dy.Cookie{
			Name:     name,
			Value:    val,
			Domain:   firstNonEmpty(ck.Domain, defaultDomain),
			Path:     firstNonEmpty(ck.Path, "/"),
			Expires:  exp,
			Secure:   ck.Secure,
			HTTPOnly: ck.HttpOnly,
		}
		if idx, exists := seen[name]; exists {
			out[idx] = d
		} else {
			seen[name] = len(out)
			out = append(out, d)
		}
	}
	return out
}

func cookieVal(cs []dy.Cookie, name string) string {
	for _, ck := range cs {
		if strings.EqualFold(ck.Name, name) && strings.TrimSpace(ck.Value) != "" {
			return strings.TrimSpace(ck.Value)
		}
	}
	return ""
}

func encodeQRDataURL(content string) (string, error) {
	pngBytes, err := qrcode.Encode(content, qrcode.Medium, qrPNGSize)
	if err != nil {
		return "", fmt.Errorf("encode qr png: %w", err)
	}
	return pngBytesToDataURL(pngBytes), nil
}

func pngBytesToDataURL(pngBytes []byte) string {
	mimeType := "image/png"
	if len(pngBytes) > 0 && !bytes.HasPrefix(pngBytes, []byte("\x89PNG")) {
		if detected := http.DetectContentType(pngBytes); strings.HasPrefix(detected, "image/") {
			mimeType = detected
		}
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(pngBytes)
}

func cryptoRandHex(byteLen int) string {
	b := make([]byte, byteLen)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// douyuQRSession implements pure-Go QR login against Douyu Passport
// (/scan/generateCode -> /japi/scan/auth -> JSONP callback Set-Cookie).
type douyuQRSession struct {
	base   string
	client *http.Client
	code   string

	mu      sync.Mutex
	cookies map[string]*http.Cookie
}

func newDouyuQRSession(base string, baseTransport http.RoundTripper) *douyuQRSession {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = defaultDouyuPassportURL
	}
	jar, _ := cookiejar.New(nil)
	var rt http.RoundTripper
	if baseTransport != nil {
		if tr, ok := baseTransport.(*http.Transport); ok {
			cloned := tr.Clone()
			if cloned.TLSClientConfig == nil {
				cloned.TLSClientConfig = &tls.Config{}
			} else {
				cloned.TLSClientConfig = cloned.TLSClientConfig.Clone()
			}
			if len(cloned.TLSClientConfig.CipherSuites) == 0 {
				cloned.TLSClientConfig.CipherSuites = live.LegacyCipherSuites()
			}
			rt = cloned
		} else {
			rt = baseTransport
		}
	} else {
		cloned := http.DefaultTransport.(*http.Transport).Clone()
		cloned.TLSClientConfig = &tls.Config{CipherSuites: live.LegacyCipherSuites()}
		rt = cloned
	}
	return &douyuQRSession{
		base:    base,
		client:  &http.Client{Transport: rt, Jar: jar, Timeout: 15 * time.Second},
		cookies: map[string]*http.Cookie{},
	}
}

func (d *douyuQRSession) keep(cs []*http.Cookie) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, ck := range cs {
		if ck.MaxAge < 0 || strings.TrimSpace(ck.Value) == "" {
			delete(d.cookies, ck.Name)
			continue
		}
		d.cookies[ck.Name] = ck
	}
}

func (d *douyuQRSession) do(req *http.Request) ([]byte, error) {
	req.Header.Set("User-Agent", douyuDesktopUA)
	req.Header.Set("Referer", douyuLoginReferer)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	d.keep(resp.Cookies())
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("斗鱼登录接口 HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

func (d *douyuQRSession) Start(ctx context.Context) (code, qrURL string, expiresIn int, err error) {
	form := url.Values{"client_id": {"1"}, "isMultiAccount": {"0"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base+"/scan/generateCode", strings.NewReader(form))
	if err != nil {
		return "", "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	raw, err := d.do(req)
	if err != nil {
		return "", "", 0, err
	}
	var env struct {
		Error int    `json:"error"`
		Msg   string `json:"msg"`
		Data  struct {
			Code   string `json:"code"`
			URL    string `json:"url"`
			Expire int    `json:"expire"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", "", 0, fmt.Errorf("解析斗鱼二维码响应失败：%w", err)
	}
	if env.Error != 0 || strings.TrimSpace(env.Data.Code) == "" || strings.TrimSpace(env.Data.URL) == "" {
		return "", "", 0, fmt.Errorf("获取斗鱼二维码失败（%d）：%s", env.Error, env.Msg)
	}
	d.code = strings.TrimSpace(env.Data.Code)
	exp := env.Data.Expire
	if exp <= 0 {
		exp = 300
	}
	return d.code, strings.TrimSpace(env.Data.URL), exp, nil
}

func (d *douyuQRSession) Poll(ctx context.Context) (state string, cookies []*http.Cookie, msg string, err error) {
	if d.code == "" {
		return "expired", nil, "斗鱼二维码未初始化", nil
	}
	q := url.Values{
		"time": {strconv.FormatInt(time.Now().UnixMilli(), 10)},
		"code": {d.code},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.base+"/japi/scan/auth?"+q.Encode(), nil)
	if err != nil {
		return "", nil, "", err
	}
	raw, err := d.do(req)
	if err != nil {
		return "", nil, "", err
	}
	var env struct {
		Error int    `json:"error"`
		Msg   string `json:"msg"`
		Data  struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", nil, "", fmt.Errorf("解析斗鱼扫码状态失败：%w", err)
	}
	switch env.Error {
	case -2:
		return "waiting", nil, firstNonEmpty(env.Msg, "请打开斗鱼 App 扫码"), nil
	case 1:
		return "scanned", nil, firstNonEmpty(env.Msg, "已扫码，请在手机确认登录"), nil
	case -1:
		return "expired", nil, firstNonEmpty(env.Msg, "二维码已过期"), nil
	case 0:
		cbURL := strings.TrimSpace(env.Data.URL)
		if strings.HasPrefix(cbURL, "//") {
			cbURL = "https:" + cbURL
		} else if strings.HasPrefix(cbURL, "/") {
			cbURL = d.base + cbURL
		}
		if cbURL != "" {
			sep := "?"
			if strings.Contains(cbURL, "?") {
				sep = "&"
			}
			cbReq, rerr := http.NewRequestWithContext(ctx, http.MethodGet, cbURL+sep+"callback=appClient_json_callback", nil)
			if rerr == nil {
				_, _ = d.do(cbReq)
			}
		}
		d.mu.Lock()
		out := make([]*http.Cookie, 0, len(d.cookies))
		for _, ck := range d.cookies {
			out = append(out, ck)
		}
		d.mu.Unlock()
		return "confirmed", out, "登录成功", nil
	default:
		return "waiting", nil, env.Msg, nil
	}
}
