package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/tiktok"
)

func init() { constructors[ModeDouyin] = newDYMode }

// Douyin's CDNs want its page's Referer (internal/app/preload.go).
var (
	dyVideoHeaders = map[string]string{"Referer": "https://www.douyin.com/", "User-Agent": "Mozilla/5.0"}
	dyLiveHeaders  = map[string]string{"Referer": "https://live.douyin.com/", "User-Agent": "Mozilla/5.0"}
)

// dyAPI is the subset of *dy.Client used by feeds, personal center, search, live rooms, and follow writes.
type dyAPI interface {
	Feed() ([]dy.Video, error)
	Picks(tab int) dy.Pager[dy.Video]
	FollowFeed() dy.Pager[dy.Video]
	FollowLive() ([]dy.Video, error)
	History() dy.Pager[dy.Video]
	Self() (dy.User, error)
	Following(secUID string) dy.Pager[dy.User]
	Liked(secUID string) dy.Pager[dy.Video]
	Collected() dy.Pager[dy.Video]
	CollectedMixes() dy.Pager[dy.CollectedMix]
	MixVideos(string) dy.Pager[dy.Video]
	WatchLater() dy.Pager[dy.Video]
	MyPosts(secUID string) dy.Pager[dy.Video]
	LiveRoom(ctx context.Context, webRID string) (dy.Video, error)
	SearchGeneralElseVideos(keyword string) dy.Pager[dy.Video]
	SearchLive(keyword string) dy.Pager[dy.Video]
	SearchUsers(keyword string) ([]dy.User, error)
	Profile(secUID string) (dy.User, error)
	Posts(secUID string) dy.Pager[dy.Video]
	SetFollowed(uid, secUID string, on bool) (int, error)
	PublishComment(req dy.PublishCommentReq) (dy.Comment, error)
	Chats() ([]dy.Chat, error)
	ShareFriends() ([]dy.Sharee, error)
	ShareTo(v dy.Video, to dy.Sharee, dry bool) error
	SendDirectMessage(ch dy.Chat, text string) (dy.Message, error)
}

type dyQRStage int

const (
	dyQRStageCreator dyQRStage = iota
	dyQRStageSSO
	dyQRStageWeb
)

type dyQRSession struct {
	id              string
	startedAt       time.Time
	expiresAt       time.Time
	stage           dyQRStage
	stageStartedAt  time.Time
	stageEmptyPolls int
	gotQR           bool
	ssoToken        string
	ssoQRURL        string
	failure         string // why the last stage that failed gave no code, for the final message
}

// label names the page a stage reads its code from, as the failure message says it.
func (s dyQRStage) label() string {
	switch s {
	case dyQRStageCreator:
		return "创作者中心"
	case dyQRStageSSO:
		return "SSO 二维码接口"
	default:
		return "网页登录页"
	}
}

const (
	dyQRCreatorFallbackPolls = 2
	dyQRCreatorFallbackWait  = 5 * time.Second
	dyQRSSOFallbackPolls     = 2
	dyQRSSOFallbackWait      = 6 * time.Second
	dyQRStageEvalTimeout     = 12 * time.Second
	dyQREmptyTimeout         = 20 * time.Second
	dyFollowLiveTimeout      = 4 * time.Second
	dyLiveFreshTTL           = 2 * time.Minute
	dyVODStaleTTL            = 10 * time.Minute
	dyDislikesFile           = "douyin-disliked.json"
	maxDouyinDislikes        = 500
)

// dyMode is MyDouyin: dy's client, its writes through the broker's page
// (companion, else the TV's WebView, else ErrNeedCompanion).
type dyMode struct {
	base
	e         *env
	c         *dy.Client
	testAPI   dyAPI
	qrEval    func(ctx context.Context, pageURL, js string) (WebResult, error)
	pages     *cursorPages[dy.Video]
	userPages *cursorPages[dy.User]
	mixPages  *cursorPages[dy.CollectedMix]
	mixes     *adaptCache[Detail]
	notes     *cursorPages[dy.Comment]
	videos    *videoCache
	users     *userCache

	mu             sync.Mutex
	account        string
	selfSecUID     string
	selfAvatar     string
	cookieFileInfo os.FileInfo
	cookieSignedIn bool
	qr             dyQRSession
	disliked       []string // newest first, replaced only after a successful write
	dm             dyDMState

	emojiMu        sync.Mutex
	emojiList      []dy.Emoji
	emojiMap       map[string]string
	emojiFetchedAt time.Time

	usersVerifyUntil atomic.Int64
	liveVerifyUntil  atomic.Int64
	nowFunc          func() time.Time
	generalBlockedFn func() bool
	fetchVideo       func(id string) (dy.Video, error) // optional override for tests; defaults to m.c.Video
}

func newDYMode(e *env) (adapter, error) {
	c, err := dy.New() // cookies under os.UserConfigDir()/Douyin, the TV's data dir
	if err != nil {
		return nil, ErrUpstream(fmt.Errorf("抖音初始化失败：%w", err))
	}
	c.SetWeb(e.Web("douyin"))
	var disliked []string
	if raw, err := os.ReadFile(filepath.Join(e.dataDir, dyDislikesFile)); err == nil && json.Unmarshal(raw, &disliked) != nil {
		disliked = nil
	}
	return &dyMode{
		disliked:  disliked[:min(len(disliked), maxDouyinDislikes)],
		e:         e,
		c:         c,
		pages:     newCursorPages[dy.Video](),
		userPages: newCursorPages[dy.User](),
		mixPages:  newCursorPages[dy.CollectedMix](),
		mixes:     newAdaptCache[Detail](8),
		notes:     newCursorPages[dy.Comment](),
		videos:    newVideoCache(),
		users:     newUserCache(),
	}, nil
}

func (m *dyMode) ensureUserPages() *cursorPages[dy.User] {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.userPages == nil {
		m.userPages = newCursorPages[dy.User]()
	}
	return m.userPages
}

func (m *dyMode) generalVerifyBlocked() bool {
	if m.generalBlockedFn != nil {
		return m.generalBlockedFn()
	}
	return m.c != nil && m.c.GeneralBlocked()
}

func (m *dyMode) api() dyAPI {
	if m.testAPI != nil {
		return m.testAPI
	}
	return m.c
}

// signedIn reuses the parsed login state while the cookie file is unchanged.
func (m *dyMode) signedIn() bool {
	path := filepath.Join(m.e.profileDir, "cookies.json")
	m.mu.Lock()
	defer m.mu.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		m.cookieFileInfo = nil
		return false
	}
	sameFile := func(a, b os.FileInfo) bool {
		return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
	}
	if sameFile(info, m.cookieFileInfo) {
		return m.cookieSignedIn
	}
	m.cookieFileInfo = nil
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var cookies []dy.Cookie
	if json.Unmarshal(raw, &cookies) != nil {
		return false
	}
	signedIn := dy.LoggedIn(cookies)
	if after, err := os.Stat(path); err == nil && sameFile(info, after) {
		m.cookieFileInfo, m.cookieSignedIn = after, signedIn
	}
	return signedIn
}

func (m *dyMode) Info(context.Context) ModeInfo {
	return ModeInfo{Ready: true, SignedIn: m.signedIn()}
}

func dyErr(err error) error {
	var ce *Error
	var forbidden *dy.VideoForbiddenError
	switch {
	case err == nil || errors.As(err, &ce):
		return err
	case errors.As(err, &forbidden):
		if forbidden.SignedIn {
			return ErrNeedLogin("抖音拒绝了视频详情请求（403），登录可能已失效。请在设置中重新扫码登录或连接客厅伴侣")
		}
		return ErrUpstream(errors.New("抖音拒绝了视频详情请求（403）。请返回刷新推荐列表重试，或在设置中扫码登录抖音"))
	case errors.Is(err, dy.ErrNeedLogin):
		return ErrNeedLogin("抖音说没登录：请重新导入 Cookie，或用电脑端「客厅伴侣」同步登录")
	case errors.Is(err, dy.ErrVerify):
		return ErrNeedCompanion("抖音要求先完成验证：请在配对的电脑上打开 MyDouyin 刷一下抖音，过了验证再试")
	}
	return err
}

var dyChannels = []ChannelTab{
	{ID: "recommend", Title: "推荐", Kind: "short_feed"},
	{ID: "picks", Title: "精选", Kind: "grid"},
	{ID: "follow", Title: "关注", Kind: "grid"},
	{ID: "follow_live", Title: "关注直播", Kind: "live"},
	{ID: "live", Title: "直播", Kind: "live"},
	{ID: "history", Title: "历史", Kind: "grid"},
	{ID: "mine", Title: "我的", Kind: "mine"},
}

// dyHiddenChannels is hidden as dyChannels IDs, once each, in their order. It
// fails on an ID dyChannels lacks or on hiding them all (#753).
func dyHiddenChannels(hidden []string) ([]string, error) {
	var out []string
	for _, ch := range dyChannels {
		if slices.Contains(hidden, ch.ID) {
			out = append(out, ch.ID)
		}
	}
	var err error
	for _, id := range hidden {
		if !slices.ContainsFunc(dyChannels, func(ch ChannelTab) bool { return ch.ID == id }) {
			err = errBadRequest("未知抖音栏目：" + id)
			break
		}
	}
	if len(out) == len(dyChannels) {
		out = out[1:]
		if err == nil {
			err = errBadRequest("至少保留一个抖音栏目")
		}
	}
	return out, err
}

func (m *dyMode) settings() Settings {
	if m.e == nil || m.e.settings == nil {
		return defaultSettings
	}
	return m.e.settings.Get()
}

func (m *dyMode) Channels(context.Context) ([]ChannelTab, error) {
	hidden := m.settings().HiddenDouyinChannels
	return slices.DeleteFunc(slices.Clone(dyChannels), func(ch ChannelTab) bool { return slices.Contains(hidden, ch.ID) }), nil
}

func dyPicksFilter(tabs []dy.Tab) FilterGroup {
	opts := make([]FilterOption, 0, len(tabs))
	for _, t := range tabs {
		v := ""
		if t.ID != 0 {
			v = strconv.Itoa(t.ID)
		}
		opts = append(opts, FilterOption{Value: v, Label: t.Name})
	}
	return FilterGroup{Key: "tab", Label: "分类", Options: opts}
}

func dyPicksTab(tabs []dy.Tab, raw string) int {
	id, err := strconv.Atoi(strings.TrimSpace(raw))
	if err == nil && slices.ContainsFunc(tabs, func(tab dy.Tab) bool { return tab.ID == id }) {
		return id
	}
	return tabs[0].ID
}

func (m *dyMode) Feed(ctx context.Context, q FeedQuery) (FeedPage, error) {
	if secUID, ok := strings.CutPrefix(q.Channel, "author:"); ok {
		return m.authorFeed(ctx, strings.TrimSpace(secUID), q.Cursor)
	}
	if q.Channel == "mine" {
		return m.mineFeed(ctx, q)
	}
	if q.Channel == "follow_live" {
		if !m.signedIn() {
			return FeedPage{}, ErrNeedLogin("登录抖音后查看关注直播")
		}
		rooms, err := m.fetchFollowLive(ctx)
		if err != nil {
			return FeedPage{}, dyErr(err)
		}
		return FeedPage{Items: m.followLiveCards(rooms)}, nil
	}
	var (
		pageKey = q.Channel
		filters []FilterGroup
		start   func() dy.Pager[dy.Video]
	)
	switch q.Channel {
	case "", "recommend":
		start = func() dy.Pager[dy.Video] { return m.api().Feed }
	case "picks":
		tabs := dy.VisibleTabs(m.settings().HiddenDouyinPickTabs)
		tabID := dyPicksTab(tabs, q.Filter.Get("tab"))
		pageKey = fmt.Sprintf("picks:%d", tabID)
		if strings.HasPrefix(q.Cursor, "picks:") && !strings.HasPrefix(q.Cursor, pageKey+"#") {
			q.Cursor = "" // A hidden category's pager cannot supply the fallback category.
		}
		filters = []FilterGroup{dyPicksFilter(tabs)}
		start = func() dy.Pager[dy.Video] { return m.api().Picks(tabID) }
	case "follow":
		if !m.signedIn() {
			return FeedPage{}, ErrNeedLogin("登录抖音后查看关注")
		}
		start = m.api().FollowFeed
	case "history":
		if !m.signedIn() {
			return FeedPage{}, ErrNeedLogin("登录抖音后查看观看历史")
		}
		start = m.api().History
	case "live":
		start = m.c.LiveRooms
	default:
		return FeedPage{}, errNotFound("抖音没有这个频道：" + q.Channel)
	}
	vs, next, err := m.pages.page(ctx, pageKey, q.Cursor, start)
	if err != nil {
		return FeedPage{}, dyErr(err)
	}
	if q.Channel == "follow" {
		// Everyone in 关注 is followed, but Douyin's follow feed leaves follow_status out,
		// which showed 关注 unset on every video played from it (#267).
		for i := range vs {
			vs[i].AuthorFollow = max(vs[i].AuthorFollow, 1)
		}
	}
	recommended := q.Channel == "" || q.Channel == "recommend" || q.Channel == "picks"
	items := shortCards(m.e, ModeDouyin, m.videos, vs, recommended && m.e.settings.Get().SkipLive)
	if recommended {
		m.mu.Lock()
		disliked := m.disliked
		m.mu.Unlock()
		items = slices.DeleteFunc(items, func(card MediaCard) bool { return slices.Contains(disliked, card.ID) })
	}
	if q.Channel == "picks" {
		for i := range items {
			items[i].Aspect = Aspect16x9
			if v, ok := m.videos.get(items[i].ID); ok && v.WideCover != "" {
				items[i].Cover = m.e.ImageURL(ModeDouyin, v.WideCover)
			}
		}
	}
	if q.Channel == "follow" && q.Cursor == "" {
		liveCtx, cancel := context.WithTimeout(ctx, dyFollowLiveTimeout)
		rooms, liveErr := m.fetchFollowLive(liveCtx)
		cancel()
		if liveErr == nil && len(rooms) > 0 {
			liveCards := m.followLiveCards(rooms)
			items = prependUniqueCards(liveCards, items)
		}
	}
	if q.Channel == "history" && q.Cursor == "" {
		if liveCards := m.localLiveHistoryCards(); len(liveCards) > 0 {
			items = prependUniqueCards(liveCards, items)
		}
	}
	return FeedPage{Items: items, Filters: filters, NextCursor: next, HasMore: next != ""}, nil
}

func dyMineFilter() FilterGroup {
	return FilterGroup{
		Key:   "tab",
		Label: "个人中心",
		Options: []FilterOption{
			{Value: "", Label: "关注的人"},
			{Value: "likes", Label: "喜欢"},
			{Value: "collect", Label: "收藏"},
			{Value: "mix", Label: "合集"},
			{Value: "watch_later", Label: "稍后再看"},
			{Value: "public_posts", Label: "公开作品"},
			{Value: "posts", Label: "我的作品"},
		},
	}
}

func (m *dyMode) selfSecUIDForFeed(ctx context.Context) (string, error) {
	m.mu.Lock()
	sec := m.selfSecUID
	m.mu.Unlock()
	if sec != "" {
		return sec, nil
	}
	type answer struct {
		user dy.User
		err  error
	}
	got := make(chan answer, 1)
	m.pages.pending.Go(func() {
		u, err := m.api().Self()
		got <- answer{u, err}
	})
	select {
	case a := <-got:
		if a.err != nil {
			return "", a.err
		}
		if a.user.ID == "" {
			return "", dy.ErrNeedLogin
		}
		m.mu.Lock()
		m.selfSecUID = a.user.ID
		if m.account == "" && a.user.Name != "" {
			m.account = a.user.Name
		}
		if m.selfAvatar == "" {
			m.selfAvatar = a.user.Avatar
		}
		m.mu.Unlock()
		if m.c != nil {
			_ = m.keepCurrentLogin() // known now: whose it is, for the account list (#787)
		}
		return a.user.ID, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (m *dyMode) clearSelfSecUID() {
	m.mu.Lock()
	m.selfSecUID = ""
	m.mu.Unlock()
}

// mineFeed serves the TV 抖音个人中心 ("我的") channel: following creators list,
// likes, favorites, watch later, and own posts (#575).
func (m *dyMode) mineFeed(ctx context.Context, q FeedQuery) (FeedPage, error) {
	if !m.signedIn() {
		return FeedPage{}, ErrNeedLogin("登录抖音后查看个人中心")
	}
	filters := []FilterGroup{dyMineFilter()}
	tab := strings.TrimSpace(q.Filter.Get("tab"))
	switch tab {
	case "", "following":
		secUID, err := m.selfSecUIDForFeed(ctx)
		if err != nil {
			return FeedPage{}, dyErr(err)
		}
		us, next, err := m.ensureUserPages().page(ctx, "mine:following", q.Cursor, func() dy.Pager[dy.User] {
			return m.api().Following(secUID)
		})
		if err != nil {
			if errors.Is(err, dy.ErrNeedLogin) {
				m.clearSelfSecUID()
			}
			return FeedPage{}, dyErr(err)
		}
		for i := range us {
			us[i].FollowStatus = max(us[i].FollowStatus, 1)
		}
		items := dyUserCards(m.e, m.videos, m.users, us, true)
		return FeedPage{Items: items, Filters: filters, NextCursor: next, HasMore: next != ""}, nil
	case "mix":
		ms, next, err := m.mixPages.page(ctx, "mine:mix", q.Cursor, m.api().CollectedMixes)
		if err != nil {
			return FeedPage{}, dyErr(err)
		}
		items := make([]MediaCard, 0, len(ms))
		for _, mix := range ms {
			items = append(items, m.mixCard(mix))
		}
		return FeedPage{Items: items, Filters: filters, NextCursor: next, HasMore: next != ""}, nil
	case "likes", "collect", "watch_later", "posts", "public_posts":
		var start func() dy.Pager[dy.Video]
		switch tab {
		case "likes":
			secUID, err := m.selfSecUIDForFeed(ctx)
			if err != nil {
				return FeedPage{}, dyErr(err)
			}
			start = func() dy.Pager[dy.Video] { return m.api().Liked(secUID) }
		case "collect":
			start = m.api().Collected
		case "watch_later":
			start = m.api().WatchLater
		case "posts", "public_posts":
			secUID, err := m.selfSecUIDForFeed(ctx)
			if err != nil {
				return FeedPage{}, dyErr(err)
			}
			start = func() dy.Pager[dy.Video] { return m.api().MyPosts(secUID) }
		}
		vs, next, err := m.pages.page(ctx, "mine:"+tab, q.Cursor, start)
		if tab == "public_posts" {
			for err == nil {
				vs = slices.DeleteFunc(slices.Clone(vs), func(v dy.Video) bool { return !v.Public })
				if len(vs) > 0 || next == "" {
					break
				}
				vs, next, err = m.pages.page(ctx, "mine:"+tab, next, nil)
			}
		}
		if err != nil {
			if errors.Is(err, dy.ErrNeedLogin) {
				m.clearSelfSecUID()
			}
			return FeedPage{}, dyErr(err)
		}
		items := shortCards(m.e, ModeDouyin, m.videos, vs, false)
		return FeedPage{Items: items, Filters: filters, NextCursor: next, HasMore: next != ""}, nil
	default:
		return FeedPage{}, errNotFound("个人中心没有这个分组：" + tab)
	}
}

func (m *dyMode) fetchFollowLive(ctx context.Context) ([]dy.Video, error) {
	type answer struct {
		rooms []dy.Video
		err   error
	}
	got := make(chan answer, 1)
	m.pages.pending.Go(func() {
		rooms, err := m.api().FollowLive()
		got <- answer{rooms, err}
	})
	select {
	case a := <-got:
		return a.rooms, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *dyMode) followLiveCards(rooms []dy.Video) []MediaCard {
	out := make([]MediaCard, 0, len(rooms))
	seen := make(map[string]bool, len(rooms))
	for _, r := range rooms {
		if r.Live == nil {
			continue
		}
		r.AuthorFollow = max(r.AuthorFollow, 1)
		if strings.TrimSpace(r.Desc) == "" && r.Author != "" {
			r.Desc = r.Author + "的直播"
		}
		if r.Cover == "" {
			r.Cover = firstNonEmptyString(r.Poster, r.Avatar)
		}
		id := cardID(r)
		if id == "" || id == "live:" || seen[id] {
			continue
		}
		seen[id] = true
		m.videos.put(id, r)
		card := shortCard(m.e, ModeDouyin, r)
		card.Badge = "直播中"
		if card.Subtitle == "" {
			card.Subtitle = "直播中"
		}
		out = append(out, card)
	}
	return out
}

func (m *dyMode) localLiveHistoryCards() []MediaCard {
	if m.e == nil || m.e.hub == nil {
		return nil
	}
	recent := m.e.hub.Recent(0)
	var out []MediaCard
	seen := map[string]bool{}
	for _, it := range recent {
		if it.Source != hub.Douyin || (!it.Live && !strings.HasPrefix(it.ID, "live:")) {
			continue
		}
		rid := strings.TrimPrefix(it.ID, "live:")
		if rid == "" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		v := dy.Video{
			ID:       it.ID,
			Desc:     firstNonEmptyString(it.Title, it.Author+"的直播"),
			Author:   it.Author,
			AuthorID: it.UID,
			Cover:    it.Cover,
			Poster:   it.Cover,
			Live:     &dy.Live{RoomID: rid, WebRID: rid},
		}
		m.videos.put(it.ID, v)
		card := shortCard(m.e, ModeDouyin, v)
		card.IsLive = true
		card.Badge = "直播"
		if card.Subtitle == "" {
			card.Subtitle = "直播"
		}
		out = append(out, card)
	}
	return out
}

func prependUniqueCards(head, tail []MediaCard) []MediaCard {
	if len(head) == 0 {
		return tail
	}
	out := make([]MediaCard, 0, len(head)+len(tail))
	seen := make(map[string]bool, len(head)+len(tail))
	for _, c := range head {
		if c.ID != "" && seen[c.ID] {
			continue
		}
		if c.ID != "" {
			seen[c.ID] = true
		}
		out = append(out, c)
	}
	for _, c := range tail {
		if c.ID != "" && seen[c.ID] {
			continue
		}
		if c.ID != "" {
			seen[c.ID] = true
		}
		out = append(out, c)
	}
	return out
}

const (
	dySearchInitialMinVideos = 12
	dySearchAuxTimeout       = 6 * time.Second
	dySearchAuxCooldown      = 10 * time.Minute
)

func (m *dyMode) now() time.Time {
	if m.nowFunc != nil {
		return m.nowFunc()
	}
	return time.Now()
}

func (m *dyMode) auxBlocked(until *atomic.Int64) bool {
	return m.now().UnixNano() < until.Load()
}

func (m *dyMode) markAuxVerify(until *atomic.Int64) {
	until.Store(m.now().Add(dySearchAuxCooldown).UnixNano())
}

func (m *dyMode) resetAuxVerify() {
	m.usersVerifyUntil.Store(0)
	m.liveVerifyUntil.Store(0)
}

func (m *dyMode) Search(ctx context.Context, q, cursor string) (SearchSection, error) {
	cards, next, err := m.searchVideos(ctx, q, cursor, 1, 2)
	if err != nil {
		return SearchSection{}, dyErr(err)
	}
	return SearchSection{Kind: "video", Items: cards, NextCursor: next}, nil
}

func (m *dyMode) SearchMulti(ctx context.Context, q, cursor string) ([]SearchSection, error) {
	if cursor != "" {
		if strings.HasPrefix(cursor, "search-live:") {
			vs, next, err := m.pages.page(ctx, "search-live:"+q, cursor, nil)
			if err != nil {
				if errors.Is(err, dy.ErrVerify) {
					m.markAuxVerify(&m.liveVerifyUntil)
				}
				return nil, dyErr(err)
			}
			return []SearchSection{{
				Source: ModeDouyin, Kind: "live", Label: "直播",
				Items: shortCards(m.e, ModeDouyin, m.videos, vs, false), NextCursor: next,
			}}, nil
		}
		cards, next, err := m.searchVideos(ctx, q, cursor, 1, 2)
		if err != nil {
			return nil, dyErr(err)
		}
		return []SearchSection{{
			Source: ModeDouyin, Kind: "video", Label: "视频",
			Items: cards, NextCursor: next,
		}}, nil
	}

	// Run primary video search first instead of fanning out 3 signed Douyin
	// search endpoints simultaneously, which trips Douyin's per-cookie anti-bot
	// verification on consecutive searches (#459, #575).
	wasGeneralBlocked := m.generalVerifyBlocked()
	videoCards, videoNext, videoErr := m.searchVideos(ctx, q, "", dySearchInitialMinVideos, 2)
	if errors.Is(videoErr, dy.ErrVerify) || errors.Is(videoErr, dy.ErrNeedLogin) {
		if len(videoCards) == 0 {
			return nil, dyErr(videoErr)
		}
		failure := asError(dyErr(videoErr))
		return []SearchSection{{
			Source: ModeDouyin, Kind: "video", Label: "视频", Items: videoCards, NextCursor: videoNext,
			Error: failure.Message, ErrorCode: failure.Code,
		}}, nil
	}
	trippedGeneralVerify := !wasGeneralBlocked && m.generalVerifyBlocked()

	auxCtx, auxCancel := context.WithTimeout(ctx, dySearchAuxTimeout)
	defer auxCancel()

	var (
		userCards   []MediaCard
		usersErr    error
		liveCards   []MediaCard
		liveNext    string
		liveErr     error
		seenLiveIDs = map[string]bool{}
	)
	appendLive := func(cards []MediaCard) {
		for _, c := range cards {
			if c.ID != "" && !seenLiveIDs[c.ID] {
				seenLiveIDs[c.ID] = true
				liveCards = append(liveCards, c)
			}
		}
	}

	// If SearchGeneral just tripped ErrVerify on this search and fell back to
	// Search, skip auxiliary endpoints for this search so we don't trigger a
	// second verification immediately; also skip SearchLive when signed out on
	// the real client since SearchLive requires login (#575).
	skipLiveThisSearch := trippedGeneralVerify || (m.testAPI == nil && !m.signedIn())
	if !trippedGeneralVerify && !m.auxBlocked(&m.usersVerifyUntil) && auxCtx.Err() == nil {
		us, err := m.fetchUsers(auxCtx, q)
		if err != nil {
			usersErr = err
			if errors.Is(err, dy.ErrVerify) {
				m.markAuxVerify(&m.usersVerifyUntil)
				skipLiveThisSearch = true
			} else if errors.Is(err, dy.ErrNeedLogin) {
				skipLiveThisSearch = true
			}
		} else {
			userCards = dyUserCards(m.e, m.videos, m.users, us, m.signedIn())
			var userLives []dy.Video
			for _, u := range us {
				if u.Live != nil {
					userLives = append(userLives, *u.Live)
				}
			}
			if len(userLives) > 0 {
				appendLive(shortCards(m.e, ModeDouyin, m.videos, userLives, false))
			}
		}
	}

	if !skipLiveThisSearch && !m.auxBlocked(&m.liveVerifyUntil) && auxCtx.Err() == nil {
		vs, next, err := m.pages.page(auxCtx, "search-live:"+q, "", func() dy.Pager[dy.Video] { return m.api().SearchLive(q) })
		if err != nil {
			liveErr = err
			if errors.Is(err, dy.ErrVerify) {
				m.markAuxVerify(&m.liveVerifyUntil)
			}
		} else {
			appendLive(shortCards(m.e, ModeDouyin, m.videos, vs, false))
			liveNext = next
		}
	}

	var sections []SearchSection
	if len(userCards) > 0 {
		sections = append(sections, SearchSection{Source: ModeDouyin, Kind: "user", Label: "用户", Items: userCards})
	}
	if len(liveCards) > 0 {
		sections = append(sections, SearchSection{Source: ModeDouyin, Kind: "live", Label: "直播", Items: liveCards, NextCursor: liveNext})
	}
	if videoErr == nil && (len(videoCards) > 0 || len(sections) == 0) {
		sections = append(sections, SearchSection{Source: ModeDouyin, Kind: "video", Label: "视频", Items: videoCards, NextCursor: videoNext})
	}
	if len(sections) == 0 {
		for _, err := range []error{videoErr, liveErr, usersErr} {
			if err != nil {
				return nil, dyErr(err)
			}
		}
		sections = append(sections, SearchSection{Source: ModeDouyin, Kind: "video", Label: "视频", Items: []MediaCard{}})
	}
	return sections, nil
}

func (m *dyMode) fetchUsers(ctx context.Context, q string) ([]dy.User, error) {
	type answer struct {
		users []dy.User
		err   error
	}
	got := make(chan answer, 1)
	m.pages.pending.Go(func() {
		us, err := m.api().SearchUsers(q)
		got <- answer{us, err}
	})
	select {
	case a := <-got:
		return a.users, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *dyMode) fetchProfile(ctx context.Context, secUID string) (dy.User, error) {
	type answer struct {
		user dy.User
		err  error
	}
	got := make(chan answer, 1)
	m.pages.pending.Go(func() {
		u, err := m.api().Profile(secUID)
		got <- answer{u, err}
	})
	select {
	case a := <-got:
		return a.user, a.err
	case <-ctx.Done():
		return dy.User{}, ctx.Err()
	}
}

func (m *dyMode) searchVideos(ctx context.Context, q, cursor string, minItems, maxFetches int) ([]MediaCard, string, error) {
	return m.collectVideoPages(ctx, "search:"+q, cursor, func() dy.Pager[dy.Video] { return m.api().SearchGeneralElseVideos(q) }, minItems, maxFetches)
}

func (m *dyMode) collectVideoPages(ctx context.Context, key, cursor string, start func() dy.Pager[dy.Video], minItems, maxFetches int) ([]MediaCard, string, error) {
	var out []MediaCard
	seen := map[string]bool{}
	cur := cursor
	for range max(maxFetches, 1) {
		vs, next, err := m.pages.page(ctx, key, cur, start)
		if err != nil {
			if len(out) > 0 {
				if errors.Is(err, dy.ErrVerify) || errors.Is(err, dy.ErrNeedLogin) {
					return out, cur, err
				}
				return out, cur, nil
			}
			return nil, "", err
		}
		for _, c := range shortCards(m.e, ModeDouyin, m.videos, vs, false) {
			if !seen[c.ID] {
				seen[c.ID] = true
				out = append(out, c)
			}
		}
		cur = next
		if cur == "" || len(out) >= minItems {
			break
		}
	}
	return out, cur, nil
}

func (m *dyMode) authorFeed(ctx context.Context, secUID, cursor string) (FeedPage, error) {
	if secUID == "" {
		return FeedPage{}, errBadRequest("缺少作者 ID")
	}
	key := "author:" + secUID
	start := func() dy.Pager[dy.Video] { return m.api().Posts(secUID) }
	if cursor != "" {
		cards, next, err := m.collectVideoPages(ctx, key, cursor, start, 1, 2)
		if err != nil {
			return FeedPage{}, dyErr(err)
		}
		return FeedPage{Items: cards, NextCursor: next, HasMore: next != ""}, nil
	}

	var (
		prof    dy.User
		profErr error
		cards   []MediaCard
		next    string
		postErr error
		wg      sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		prof, profErr = m.fetchProfile(ctx, secUID)
	}()
	go func() {
		defer wg.Done()
		cards, next, postErr = m.collectVideoPages(ctx, key, "", start, 1, 2)
	}()
	wg.Wait()

	var hero *MediaCard
	var shelves []Shelf
	if profErr == nil && prof.ID != "" {
		h := dyUserCard(m.e, m.videos, m.users, prof, m.signedIn())
		hero = &h
		if prof.Live != nil && cardID(*prof.Live) != "" && cardID(*prof.Live) != "live:" {
			shelves = append(shelves, Shelf{
				ID:     "live",
				Title:  "正在直播",
				Aspect: Aspect9x16,
				Items:  []MediaCard{shortCard(m.e, ModeDouyin, *prof.Live)},
			})
		}
	} else if cached, ok := m.users.get(secUID); ok {
		h := dyUserCard(m.e, m.videos, m.users, cached, m.signedIn())
		hero = &h
	} else if len(cards) > 0 {
		v, _ := m.videos.get(cards[0].ID)
		u := dy.User{ID: secUID, Name: firstNonEmptyString(v.Author, cards[0].Author), UID: v.AuthorUID, Avatar: v.Avatar, FollowStatus: v.AuthorFollow}
		h := dyUserCard(m.e, m.videos, m.users, u, m.signedIn())
		hero = &h
	}
	if postErr != nil && hero == nil {
		return FeedPage{}, dyErr(postErr)
	}
	if cards == nil {
		cards = []MediaCard{}
	}
	return FeedPage{Hero: hero, Shelves: shelves, Items: cards, NextCursor: next, HasMore: next != ""}, nil
}

func (m *dyMode) Suggest(_ context.Context, q string) ([]string, error) { return m.c.Suggest(q) }

func (m *dyMode) Hot(context.Context) ([]string, error) {
	if m.settings().HideDouyinHot {
		return nil, nil
	}
	hs, err := m.c.HotSearch()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, min(len(hs), 20))
	for _, h := range hs[:min(len(hs), 20)] {
		out = append(out, h.Word)
	}
	return out, nil
}

func (m *dyMode) canFetchVideo() bool {
	return m.fetchVideo != nil || m.c != nil
}

func (m *dyMode) fetchVideoByID(id string) (dy.Video, error) {
	if m.fetchVideo != nil {
		return m.fetchVideo(id)
	}
	return m.c.Video(id)
}

// video is id's video: the one a list brought, else read again.
func (m *dyMode) video(ctx context.Context, id string) (dy.Video, error) {
	v, _, _, err := m.lookupVideo(ctx, id)
	return v, err
}

func (m *dyMode) lookupVideo(ctx context.Context, id string) (dy.Video, time.Time, bool, error) {
	if v, cachedAt, ok := m.videos.getWithTime(id); ok {
		return v, cachedAt, false, nil
	}
	if rid, ok := strings.CutPrefix(id, "live:"); ok {
		v, err := m.api().LiveRoom(ctx, rid)
		if errors.Is(err, dy.ErrLiveEnded) {
			return dy.Video{}, time.Time{}, true, errNotFound("主播已下播")
		}
		if err == nil {
			if v.Live != nil && v.Live.FetchedAt.IsZero() {
				v.Live.FetchedAt = m.now()
			}
			m.videos.put(cardID(v), v)
			if id != cardID(v) {
				m.videos.put(id, v)
			}
		}
		return v, time.Time{}, true, err
	}
	v, err := m.fetchVideoByID(id)
	if err == nil {
		m.videos.put(cardID(v), v)
	}
	return v, time.Time{}, true, err
}

func (m *dyMode) refreshLiveRoom(ctx context.Context, prev dy.Video, rid, reqID string) (dy.Video, error) {
	fresh, ferr := m.api().LiveRoom(ctx, rid)
	if errors.Is(ferr, dy.ErrLiveEnded) {
		return dy.Video{}, errNotFound("主播已下播")
	}
	if ferr != nil {
		return dy.Video{}, ferr
	}
	if fresh.Author == "" {
		fresh.Author = prev.Author
	}
	if fresh.AuthorID == "" {
		fresh.AuthorID = prev.AuthorID
	}
	if fresh.AuthorUID == "" {
		fresh.AuthorUID = prev.AuthorUID
	}
	fresh.AuthorFollow = max(fresh.AuthorFollow, prev.AuthorFollow)
	if fresh.Avatar == "" {
		fresh.Avatar = prev.Avatar
	}
	if fresh.Cover == "" {
		fresh.Cover = firstNonEmptyString(prev.Cover, prev.Poster)
	}
	if fresh.Desc == "" {
		fresh.Desc = prev.Desc
	}
	if fresh.Live != nil && fresh.Live.FetchedAt.IsZero() {
		fresh.Live.FetchedAt = m.now()
	}
	m.videos.put(cardID(fresh), fresh)
	if reqID != "" && reqID != cardID(fresh) {
		m.videos.put(reqID, fresh)
	}
	return fresh, nil
}

func (m *dyMode) mixCard(mix dy.CollectedMix) MediaCard {
	badge := "合集"
	if mix.Updated > 0 && mix.Updated != mix.Total {
		badge += fmt.Sprintf(" · 更新至%d集", mix.Updated)
	} else if mix.Total > 0 {
		badge += fmt.Sprintf(" · 共%d集", mix.Total)
	}
	return MediaCard{Source: ModeDouyin, ID: "mix:" + mix.ID, Title: mix.Name, Author: mix.Author, AuthorID: mix.AuthorID,
		Cover: m.e.ImageURL(ModeDouyin, mix.Cover), CoverFormat: "auto", Aspect: Aspect9x16, Badge: badge,
		TotalEpisodes: max(mix.Total, mix.Updated), Extra: map[string]any{}}
}

func (m *dyMode) mixDetail(ctx context.Context, id string) (Detail, error) {
	if id == "" {
		return Detail{}, errBadRequest("缺少合集 ID")
	}
	if d, ok := m.mixes.get(id); ok {
		return d, nil
	}
	next := m.api().MixVideos(id)
	var card MediaCard
	var eps []Episode
	seen := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return Detail{}, err
		}
		vs, err := next()
		if err != nil {
			return Detail{}, dyErr(err)
		}
		if len(vs) == 0 {
			break
		}
		for _, v := range vs {
			if v.ID == "" || seen[v.ID] {
				continue
			}
			seen[v.ID] = true
			if len(eps) == 0 {
				card = m.mixCard(dy.CollectedMix{
					Mix:    dy.Mix{ID: id, Name: adaptFirst(v.Mix.Name, v.Desc), Updated: v.Mix.Updated},
					Author: v.Author, AuthorID: v.AuthorID, Cover: v.Cover,
				})
			}
			m.videos.put(v.ID, v)
			ref, _ := strconv.ParseInt(v.ID, 10, 64)
			number := cmp.Or(v.Mix.Episode, len(eps)+1)
			eps = append(eps, Episode{
				Index: number, ID: v.ID, Ref: ref, Title: fmt.Sprintf("第%d集", number),
				DurationSec: int(v.Duration.Seconds()), Extra: map[string]any{},
			})
		}
	}
	if len(eps) == 0 {
		return Detail{}, errNotFound("合集内没有可播放的视频")
	}
	// The player indexes the available episodes from zero, even when a number is missing.
	slices.SortStableFunc(eps, func(a, b Episode) int { return cmp.Compare(a.Index, b.Index) })
	for i := range eps {
		eps[i].Index = i
	}
	d := collectionDetail(card, eps)
	m.mixes.put(id, d)
	return d, nil
}

func (m *dyMode) Detail(ctx context.Context, q DetailQuery) (Detail, error) {
	if id, ok := strings.CutPrefix(q.ID, "mix:"); ok {
		return m.mixDetail(ctx, id)
	}
	v, err := m.video(ctx, q.ID)
	if err != nil {
		return Detail{}, dyErr(err)
	}
	if v.Mix.ID != "" {
		if d, err := m.mixDetail(ctx, v.Mix.ID); err == nil {
			for _, ep := range d.Routes[0].Episodes {
				if ep.ID == v.ID {
					d.ResumeEpisodeIndex = ep.Index
					return d, nil
				}
			}
		}
	}
	return shortDetail(m.e, ModeDouyin, v, m.signedIn()), nil
}

func (m *dyMode) loadEmojis() ([]dy.Emoji, map[string]string) {
	m.emojiMu.Lock()
	if len(m.emojiList) > 0 && time.Since(m.emojiFetchedAt) < 30*time.Minute {
		list, mp := m.emojiList, m.emojiMap
		m.emojiMu.Unlock()
		return list, mp
	}
	m.emojiMu.Unlock()

	if m.c == nil {
		return nil, nil
	}
	list, err := m.c.EmojiList()
	if err != nil || len(list) == 0 {
		m.emojiMu.Lock()
		cachedList, cachedMap := m.emojiList, m.emojiMap
		m.emojiMu.Unlock()
		return cachedList, cachedMap
	}
	mp := make(map[string]string, len(list))
	for _, em := range list {
		if em.Name != "" && em.URL != "" {
			mp[em.Name] = em.URL
		}
	}
	m.emojiMu.Lock()
	m.emojiList = list
	m.emojiMap = mp
	m.emojiFetchedAt = time.Now()
	m.emojiMu.Unlock()
	return list, mp
}

func (m *dyMode) Emotes(_ context.Context) ([]EmotePackage, error) {
	list, _ := m.loadEmojis()
	if len(list) == 0 {
		return []EmotePackage{}, nil
	}
	emotes := make([]Emote, 0, len(list))
	for _, em := range list {
		if em.Name == "" || em.URL == "" {
			continue
		}
		emotes = append(emotes, Emote{
			Text: em.Name,
			URL:  m.e.ImageURL(ModeDouyin, em.URL),
		})
	}
	if len(emotes) == 0 {
		return []EmotePackage{}, nil
	}
	return []EmotePackage{{
		ID:     "douyin-emoji",
		Title:  "抖音表情",
		Icon:   emotes[0].URL,
		Emotes: emotes,
	}}, nil
}

// readErr is dyErr, except that a read Douyin held back for its
// verification, asked by this device's own page, can be passed here: the
// app shows the verification and retries (#761). Pointing the user at a
// desktop or the official app left them nowhere to pass it.
func (m *dyMode) readErr(err error) error {
	if ve, ok := errors.AsType[*dy.VerifyError](err); ok && m.e != nil && m.e.dyPageHere() {
		return &Error{
			Status:  http.StatusServiceUnavailable,
			Code:    "need_verify",
			Message: "抖音要求先完成验证：在本机打开抖音页面完成验证后会自动重试，也可以在配对的电脑上打开 MyDouyin 刷一下抖音再试",
			Action:  ActionCompanion,
			Verify:  &VerifyChallenge{PageURL: dy.LoginURL, ProbeURL: ve.URL},
		}
	}
	return dyErr(err)
}

// Verified is told the user passed Douyin's verification in the app's
// page: its cookies are kept, and reads go through the page for a while,
// as Douyin keeps holding back the client's own right after (#761).
func (m *dyMode) Verified(context.Context) error {
	if m.c != nil {
		m.c.SyncCookies()
		m.c.KeepReplyPage()
	}
	return nil
}

func (m *dyMode) Comments(ctx context.Context, id, cursor string) (CommentPage, error) {
	cs, next, err := m.notes.page(ctx, "comments:"+id, cursor, func() dy.Pager[dy.Comment] { return m.c.Comments(id) })
	if err != nil {
		return CommentPage{}, m.readErr(err)
	}
	out := shortComments(m.e, ModeDouyin, cs, next)
	_, emojiMap := m.loadEmojis()
	attachDouyinCommentSegments(m.e, ModeDouyin, out.Items, emojiMap)
	out.CanPost = true
	if v, ok := m.videos.get(id); ok && v.Comments > 0 {
		out.Total = int64(v.Comments)
	}
	return out, nil
}

func (m *dyMode) CommentReplies(ctx context.Context, id, replyID, cursor string) (CommentPage, error) {
	cs, next, err := m.notes.page(ctx, "replies:"+id+":"+replyID, cursor, func() dy.Pager[dy.Comment] { return m.c.Replies(id, replyID) })
	if err != nil {
		return CommentPage{}, m.readErr(err)
	}
	out := shortComments(m.e, ModeDouyin, cs, next)
	_, emojiMap := m.loadEmojis()
	attachDouyinCommentSegments(m.e, ModeDouyin, out.Items, emojiMap)
	return out, nil
}

func (m *dyMode) PostComment(_ context.Context, req CommentPostRequest) (Comment, error) {
	if !m.signedIn() {
		return Comment{}, ErrNeedLogin("登录抖音后才能发表评论")
	}
	c, err := m.api().PublishComment(dy.PublishCommentReq{VideoID: req.ID, Text: req.Text, ReplyID: req.ReplyID, ReplyToReplyID: req.ReplyToReplyID})
	if err != nil {
		if errors.Is(err, dy.ErrVerifyPassport) {
			return Comment{}, &Error{Status: http.StatusForbidden, Code: "need_verify", Message: err.Error(), Action: ActionNone}
		}
		if errors.Is(err, dy.ErrVerify) && m.e != nil && m.e.dyPageHere() {
			return Comment{}, &Error{
				Status:  http.StatusServiceUnavailable,
				Code:    "need_verify",
				Message: "抖音要求先完成验证：请在本机打开抖音页面完成验证后重试",
				Action:  ActionCompanion,
				Verify:  &VerifyChallenge{PageURL: dy.LoginURL},
			}
		}
		return Comment{}, dyErr(err)
	}
	cm := shortComment(m.e, ModeDouyin, c)
	_, emojiMap := m.loadEmojis()
	cm.Segments = parseDouyinEmojiSegments(m.e, ModeDouyin, cm.Text, emojiMap)
	return cm, nil
}

func (m *dyMode) Play(ctx context.Context, scope *PlayScope, req PlayRequest) (PlaySession, error) {
	videoID := req.ID
	if vidID, ok := strings.CutPrefix(videoID, dmVideoPrefix); ok {
		return m.playDMVideo(ctx, scope, vidID)
	}
	var collection Detail
	var ep Episode
	mixID, mix := strings.CutPrefix(req.ID, "mix:")
	if !mix {
		mixID, mix = strings.CutPrefix(req.RouteID, "mix:")
		if mix && req.EpisodeID == "" {
			req.EpisodeID = req.ID
		}
	}
	if mix {
		var err error
		collection, err = m.mixDetail(ctx, mixID)
		if err != nil {
			return PlaySession{}, err
		}
		ep = collectionEpisode(collection, req)
		videoID = ep.ID
	}
	v, cachedAt, refreshed, err := m.lookupVideo(ctx, videoID)
	if err != nil {
		return PlaySession{}, m.readErr(err)
	}
	if v.IsAlbum() {
		return PlaySession{}, ErrUnsupported("这个作品是图文，暂不支持直接播放")
	}
	if v.Live != nil {
		rid := firstNonEmptyString(v.Live.WebRID, strings.TrimPrefix(cardID(v), "live:"), v.Live.RoomID)
		canRefresh := (m.testAPI != nil || m.c != nil) && rid != ""
		noStreams := v.Live.HLS == "" && v.Live.H264HLS == "" && len(v.Live.Streams) == 0
		stale := !v.Live.FetchedAt.IsZero() && m.now().Sub(v.Live.FetchedAt) > dyLiveFreshTTL
		if !refreshed && canRefresh && (noStreams || stale) {
			fresh, ferr := m.refreshLiveRoom(ctx, v, rid, req.ID)
			if ferr != nil {
				if noStreams {
					return PlaySession{}, dyErr(ferr)
				}
				var ce *Error
				if errors.As(ferr, &ce) && ce.Status == http.StatusNotFound {
					return PlaySession{}, ferr
				}
			} else {
				v = fresh
				refreshed = true
			}
		}
		s := shortSession(m.e, ModeDouyin, v, m.signedIn())
		// Settings.DouyinLiveQuality picks the stream unless the player names one (#835).
		liveQuality := req.Quality
		if liveQuality == "" && m.e.settings != nil {
			liveQuality = m.e.settings.Get().DouyinLiveQuality
		}
		playErr := playLive(ctx, scope, &s, v, liveQuality, media.StreamOptions{Headers: dyLiveHeaders})
		if playErr != nil && !refreshed && canRefresh && ctx.Err() == nil {
			fresh, ferr := m.refreshLiveRoom(ctx, v, rid, req.ID)
			if ferr != nil {
				var ce *Error
				if errors.As(ferr, &ce) && ce.Status == http.StatusNotFound {
					return PlaySession{}, ferr
				}
				if errors.Is(ferr, dy.ErrVerify) {
					return PlaySession{}, dyErr(ferr)
				}
				return PlaySession{}, dyErr(playErr)
			}
			v = fresh
			s = shortSession(m.e, ModeDouyin, v, m.signedIn())
			playErr = playLive(ctx, scope, &s, v, liveQuality, media.StreamOptions{Headers: dyLiveHeaders})
		}
		if playErr != nil {
			return PlaySession{}, dyErr(playErr)
		}
		if m.e != nil && m.e.hub != nil {
			m.e.hub.Record(hub.Item{
				Source:    hubSource(ModeDouyin),
				ID:        cardID(v),
				Title:     firstNonEmptyString(v.Desc, v.Author+"的直播"),
				Author:    v.Author,
				UID:       v.AuthorID,
				Cover:     firstNonEmptyString(v.Cover, v.Poster, v.Avatar),
				Live:      true,
				WatchedAt: m.now(),
			})
		}
		s.Danmaku = DanmakuInfo{Supported: true, Mode: "live", WSEndpoint: "/api/v1/danmaku/ws?source=douyin&roomId=" + strings.TrimPrefix(cardID(v), "live:")}
		return s, nil
	}
	s := shortSession(m.e, ModeDouyin, v, m.signedIn())
	playOpts := media.StreamOptions{Headers: dyVideoHeaders}
	pref := m.e.settings.Get().PreferredQuality
	playErr := playVOD(ctx, scope, &s, v, req.Quality, pref, playOpts)
	if playErr != nil && !refreshed && m.canFetchVideo() && ctx.Err() == nil {
		var cachedAge time.Duration
		if !cachedAt.IsZero() {
			cachedAge = time.Since(cachedAt)
		}
		if errors.Is(playErr, media.ErrSourceForbidden) || cachedAge > dyVODStaleTTL {
			if fresh, ferr := m.fetchVideoByID(videoID); ferr == nil {
				m.videos.put(cardID(fresh), fresh)
				if videoID != "" && videoID != cardID(fresh) {
					m.videos.put(videoID, fresh)
				}
				v = fresh
				s = shortSession(m.e, ModeDouyin, v, m.signedIn())
				playErr = playVOD(ctx, scope, &s, v, req.Quality, pref, playOpts)
			}
		}
	}
	if playErr != nil {
		return PlaySession{}, dyErr(playErr)
	}
	if mix {
		setCollection(&s, collection, ep)
	} else if v.Mix.ID != "" {
		// Let short-feed viewers opt in without fetching an entire series on every swipe.
		s.Routes = []RouteRef{{ID: "mix:" + v.Mix.ID, Name: adaptFirst(v.Mix.Name, "合集")}}
	}
	resumeShort(m.e, ModeDouyin, &s)
	s.Danmaku = DanmakuInfo{Supported: true, Mode: "vod", Endpoint: "/api/v1/danmaku?source=douyin&id=" + v.ID}
	return s, nil
}

// dyDanmakuSeg is a danmaku segment's length (as Bilibili's), fetched in
// the 32-second windows Douyin's page asks.
const (
	dyDanmakuSeg    = 6 * time.Minute
	dyDanmakuWindow = 32 * time.Second
)

func (m *dyMode) Danmaku(ctx context.Context, id string, _, seg int) ([]DanmakuItem, error) {
	v, err := m.video(ctx, id)
	if err != nil {
		return nil, dyErr(err)
	}
	from := time.Duration(seg) * dyDanmakuSeg
	length := v.Duration
	if length <= 0 {
		length = from + dyDanmakuSeg
	}
	to := min(from+dyDanmakuSeg, length)
	var windows []time.Duration
	for t := from; t < to; t += dyDanmakuWindow {
		windows = append(windows, t)
	}
	got := make([][]dy.Danmaku, len(windows))
	errs := make([]error, len(windows))
	var wg sync.WaitGroup
	for i, t := range windows {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = m.c.Danmaku(v.ID, length, t, min(t+dyDanmakuWindow, to))
		}()
	}
	wg.Wait()
	var out []DanmakuItem
	failed := 0
	for i := range windows {
		if errs[i] != nil {
			if failed++; failed == len(windows) {
				return nil, dyErr(errs[0])
			}
		}
		for _, d := range got[i] {
			out = append(out, DanmakuItem{TimeSec: d.At.Seconds(), Text: d.Text, Color: "#FFFFFF", Mode: 1, Size: 25})
		}
	}
	return out, nil
}

func (m *dyMode) LiveDanmaku(ctx context.Context, roomID string, connected func(), send func(DanmakuItem)) error {
	v, err := m.c.LiveRoom(ctx, roomID)
	if err != nil {
		if errors.Is(err, dy.ErrLiveEnded) {
			return errNotFound("主播已下播")
		}
		return dyErr(err)
	}
	poll := m.c.LivePoll(*v.Live)
	connected()
	fails := 0
	for ctx.Err() == nil {
		msgs, wait, err := poll(ctx)
		if err != nil {
			if fails++; fails >= 5 {
				return err
			}
			wait = 2 * time.Second
		} else {
			fails = 0
		}
		for _, msg := range msgs {
			if msg.GiftCount == 0 && strings.TrimSpace(msg.Text) != "" {
				badge := ""
				if len(msg.Badges) > 0 {
					badge = msg.Badges[0].Label
				}
				send(DanmakuItem{Text: msg.Text, Color: "#FFFFFF", Mode: 1, Size: 25, User: msg.User, Badge: badge})
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(max(wait, time.Second)):
		}
	}
	return nil
}

func (m *dyMode) dislike(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := append([]string{id}, m.disliked...)
	if i := slices.Index(m.disliked, id); i >= 0 {
		ids = slices.Delete(ids, i+1, i+2)
	}
	ids = ids[:min(len(ids), maxDouyinDislikes)]
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(m.e.dataDir, dyDislikesFile), raw); err != nil {
		return err
	}
	m.disliked = ids
	return nil
}

func (m *dyMode) Interact(_ context.Context, in Interaction) (PlayActions, error) {
	if in.Action == "dislike" {
		if in.ID == "" {
			return PlayActions{}, errBadRequest("缺少视频 ID")
		}
		if err := m.dislike(in.ID); err != nil {
			return PlayActions{}, ErrUpstream(fmt.Errorf("保存不感兴趣失败：%w", err))
		}
		v, _ := m.videos.get(in.ID)
		return shortActions(v, m.signedIn()), nil
	}
	if !m.signedIn() {
		return PlayActions{}, ErrNeedLogin("登录抖音后才能点赞、收藏、关注")
	}
	v, _ := m.videos.get(in.ID)
	var err error
	switch in.Action {
	case "like":
		if err = m.c.SetLiked(in.ID, in.On); err == nil {
			v.Liked = in.On
		}
	case "collect":
		if err = m.c.SetSaved(in.ID, v.AwemeType, in.On); err == nil {
			v.Saved = in.On
		}
	case "follow":
		userIDFromCard, _ := strings.CutPrefix(in.ID, "user:")
		sec := firstNonEmptyString(in.AuthorID, v.AuthorID, userIDFromCard)
		uid := v.AuthorUID
		if uid == "" && sec != "" {
			if u, ok := m.users.get(sec); ok {
				uid = u.UID
			}
		}
		if uid == "" && sec != "" {
			if u, perr := m.api().Profile(sec); perr == nil && u.UID != "" {
				m.users.put(u)
				uid = u.UID
			}
		}
		var st int
		if st, err = m.api().SetFollowed(uid, sec, in.On); err == nil {
			v.AuthorID, v.AuthorUID, v.AuthorFollow = sec, uid, st
			if sec != "" {
				m.users.setFollow(sec, st)
			}
		}
	default:
		return PlayActions{}, ErrUnsupported("抖音没有这个操作：" + in.Action)
	}
	if err != nil {
		return PlayActions{}, dyErr(err)
	}
	if v.ID != "" {
		m.videos.put(cardID(v), v)
	}
	return shortActions(v, true), nil
}

// Report tells Douyin the video was watched, which its 观看历史 keeps.
func (m *dyMode) Report(_ context.Context, r ProgressReport) error {
	if !m.signedIn() || strings.HasPrefix(r.ID, "live:") {
		return nil
	}
	id := r.ID
	if strings.HasPrefix(id, "mix:") {
		id = adaptID(r.Ref)
	}
	v, ok := m.videos.get(id)
	if !ok {
		return nil
	}
	return m.c.Watched(v.ID, v.AuthorUID, v.AwemeType)
}

func (m *dyMode) Auth(context.Context) AuthState {
	m.mu.Lock()
	acc := m.account
	m.mu.Unlock()
	return AuthState{SignedIn: m.signedIn(), Account: acc, CanQR: m.e.bridge != nil && m.e.bridge.Connected(), CanImport: true, MultiAccount: true}
}

func (m *dyMode) evalQR(ctx context.Context, pageURL, js string) (WebResult, error) {
	if m.qrEval != nil {
		return m.qrEval(ctx, pageURL, js)
	}
	return bridgeEval(ctx, m.e.bridge, pageURL, js, false)
}

func (m *dyMode) QRStart(context.Context) (QRStart, error) {
	if m.qrEval == nil && (m.e.bridge == nil || !m.e.bridge.Connected()) {
		return QRStart{}, ErrUnsupported("抖音扫码需要本机 WebView，请稍后重试，或改用网页登录、手机助手导入 Cookie")
	}
	const lifetime = 180
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.qr = dyQRSession{
		id:             randHex(12),
		startedAt:      now,
		expiresAt:      now.Add(lifetime * time.Second),
		stage:          dyQRStageCreator,
		stageStartedAt: now,
	}
	return QRStart{SessionID: m.qr.id, ExpiresInSec: lifetime, Hint: "打开抖音 App，点左上角的扫一扫"}, nil
}

// dyQRFailMessage says why no code came, on the TV and the phone alike (#970): the
// last stage's failure, else the stage that showed none.
func dyQRFailMessage(sess dyQRSession) string {
	reason := sess.failure
	if reason == "" {
		reason = sess.stage.label() + "未显示二维码"
	}
	return "本机 WebView 未能获取抖音二维码（" + reason + "），请改用「网页登录」、「手机遥控 / 扫码导入」或「桌面伴侣」同步登录"
}

func (m *dyMode) QRPoll(ctx context.Context, id string) (QRPoll, error) {
	expired := QRPoll{Status: QRExpired, Message: "二维码已过期，请刷新"}
	now := m.now()
	m.mu.Lock()
	sess := m.qr
	active := id != "" && id == sess.id && now.Before(sess.expiresAt)
	m.mu.Unlock()
	if !active {
		return expired, nil
	}

	// Try up to 3 stages in one poll when falling through from a broken/empty stage
	// (e.g. creator.douyin.com React bundle failing on Android 9/10 WebViews ->
	// sso.douyin.com direct QR API -> www.douyin.com/user/self). Each stage gets
	// its own bounded eval deadline so a slow/hung earlier stage does not exhaust
	// the context before fallback stages run (#574).
	for range 3 {
		if ctx.Err() != nil {
			return QRPoll{Status: QRFailed, Message: "抖音登录页打不开：" + ctx.Err().Error()}, nil
		}
		m.mu.Lock()
		sess = m.qr
		active = id != "" && id == sess.id && m.now().Before(sess.expiresAt)
		m.mu.Unlock()
		if !active {
			return expired, nil
		}

		stageCtx, stageCancel := context.WithTimeout(ctx, dyQRStageEvalTimeout)
		var (
			res   QRPoll
			empty bool
			err   error
		)
		switch sess.stage {
		case dyQRStageCreator:
			res, empty, err = m.pollWebQRStage(stageCtx, id, "https://creator.douyin.com/?tv_login="+id)
		case dyQRStageSSO:
			res, empty, err = m.pollSSOQRStage(stageCtx, id, sess)
		default:
			res, empty, err = m.pollWebQRStage(stageCtx, id, dy.LoginURL)
		}
		stageTimedOut := ctx.Err() == nil && (stageCtx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded))
		stageCancel()
		if err != nil {
			log.Printf("dy: qr stage %d failed (timeout=%v): %v", sess.stage, stageTimedOut, err)
			failure := sess.stage.label() + "：" + err.Error()
			if stageTimedOut {
				failure = sess.stage.label() + "加载超时"
			}
			m.e.recordDiag("qr_fetch", http.StatusBadGateway, "stage_failed", failure)
			m.mu.Lock()
			if m.qr.id == id {
				m.qr.failure = failure
			}
			m.mu.Unlock()
			// A broken/unreachable page on an earlier stage falls through to the next stage
			// instead of immediately aborting QR login.
			if sess.stage < dyQRStageWeb && !sess.gotQR {
				if m.advanceQRStage(id, sess.stage, true) {
					continue
				}
			}
			// The last page still loading on a slow phone keeps loading in the WebView, and
			// the next poll awaits it: its time running out is an empty poll, not a failure (#864).
			if !stageTimedOut || sess.gotQR {
				return QRPoll{Status: QRFailed, Message: "抖音登录页打不开：" + err.Error()}, nil
			}
			empty = true
		}
		if !empty {
			return res, nil
		}

		now = m.now()
		m.mu.Lock()
		if m.qr.id != id {
			m.mu.Unlock()
			return expired, nil
		}
		// Each stage gets the whole budget: earlier stages' timeouts must not spend the last one's.
		if !m.qr.gotQR && now.Sub(m.qr.stageStartedAt) >= dyQREmptyTimeout {
			msg := dyQRFailMessage(m.qr)
			m.qr = dyQRSession{}
			m.mu.Unlock()
			return QRPoll{Status: QRFailed, Message: msg}, nil
		}
		m.qr.stageEmptyPolls++
		emptyPolls := m.qr.stageEmptyPolls
		stageElapsed := now.Sub(m.qr.stageStartedAt)
		stage := m.qr.stage
		gotQR := m.qr.gotQR
		m.mu.Unlock()

		if !gotQR {
			switch stage {
			case dyQRStageCreator:
				if emptyPolls >= dyQRCreatorFallbackPolls || stageElapsed >= dyQRCreatorFallbackWait {
					if m.advanceQRStage(id, dyQRStageCreator, false) {
						continue
					}
				}
			case dyQRStageSSO:
				if emptyPolls >= dyQRSSOFallbackPolls || stageElapsed >= dyQRSSOFallbackWait {
					if m.advanceQRStage(id, dyQRStageSSO, false) {
						continue
					}
				}
			case dyQRStageWeb:
				if emptyPolls >= 3 && stageElapsed >= dyQRCreatorFallbackWait {
					m.mu.Lock()
					msg := dyQRFailMessage(m.qr)
					if m.qr.id == id {
						m.qr = dyQRSession{}
					}
					m.mu.Unlock()
					return QRPoll{Status: QRFailed, Message: msg}, nil
				}
			}
		}
		return QRPoll{Status: QRWaiting, Message: "正在获取抖音二维码…"}, nil
	}
	return QRPoll{Status: QRWaiting, Message: "正在获取抖音二维码…"}, nil
}

func (m *dyMode) advanceQRStage(id string, from dyQRStage, clearSSO bool) bool {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.qr.id != id || m.qr.stage != from || from >= dyQRStageWeb {
		return false
	}
	m.qr.stage = from + 1
	m.qr.stageStartedAt = now
	m.qr.stageEmptyPolls = 0
	m.qr.failure = ""
	if clearSSO {
		m.qr.ssoToken, m.qr.ssoQRURL = "", ""
	}
	return true
}

func (m *dyMode) pollWebQRStage(ctx context.Context, id, page string) (QRPoll, bool, error) {
	r, err := m.evalQR(ctx, page, dy.LoginStateJS)
	if err != nil {
		return QRPoll{}, false, err
	}
	var st struct {
		Src                      string
		Scanned, Expired, Verify bool
	}
	if err := json.Unmarshal(r.Value, &st); err != nil {
		return QRPoll{}, true, nil
	}
	if st.Verify {
		return QRPoll{Status: QRFailed, Message: "抖音要求额外验证。请在手机或电脑完成验证后重试，或通过手机助手导入登录态。"}, false, nil
	}
	if st.Src == "" && slices.ContainsFunc(r.Cookies, func(c webCookie) bool { return c.Name == "sessionid" && c.Value != "" }) {
		if res, ok := m.confirmWebCookies(ctx, id); ok {
			return res, false, nil
		}
	}
	if st.Scanned {
		return QRPoll{Status: QRScanned, Message: "已扫码，请在手机上确认登录"}, false, nil
	}
	if st.Expired {
		return QRPoll{Status: QRWaiting, Message: "二维码已过期，正在刷新"}, false, nil
	}
	if st.Src == "" {
		return QRPoll{}, true, nil
	}
	m.mu.Lock()
	if m.qr.id == id {
		m.qr.gotQR = true
	}
	m.mu.Unlock()
	return QRPoll{Status: QRWaiting, QRURL: st.Src}, false, nil
}

func (m *dyMode) pollSSOQRStage(ctx context.Context, id string, sess dyQRSession) (QRPoll, bool, error) {
	ssoPage := "https://sso.douyin.com/?tv_login=" + id
	if sess.ssoToken == "" {
		r, err := m.evalQR(ctx, ssoPage, dy.SSOGetQRCodeJS)
		if err != nil {
			return QRPoll{}, false, err
		}
		var got struct {
			OK          bool   `json:"ok"`
			Token       string `json:"token"`
			QRCode      string `json:"qrcode"`
			QRCodeURL   string `json:"qrcodeUrl"`
			ErrorCode   int    `json:"errorCode"`
			Description string `json:"description"`
		}
		if json.Unmarshal(r.Value, &got) != nil {
			return QRPoll{}, true, nil
		}
		if !got.OK {
			// sso.douyin.com now sends its pages to www.douyin.com, whose HTML the call cannot read (#970):
			// the stage has failed, so the next one starts now rather than after more empty polls.
			return QRPoll{}, false, errors.New(cmp.Or(got.Description, "没有给出二维码"))
		}
		if got.Token == "" {
			return QRPoll{}, true, nil
		}
		qrURL := strings.TrimSpace(got.QRCode)
		if qrURL != "" && !strings.HasPrefix(qrURL, "data:image/") {
			qrURL = "data:image/png;base64," + qrURL
		}
		if qrURL == "" {
			qrURL = strings.TrimSpace(got.QRCodeURL)
		}
		if qrURL == "" {
			return QRPoll{}, true, nil
		}
		m.mu.Lock()
		if m.qr.id == id {
			m.qr.ssoToken = got.Token
			m.qr.ssoQRURL = qrURL
			m.qr.gotQR = true
		}
		m.mu.Unlock()
		return QRPoll{Status: QRWaiting, QRURL: qrURL}, false, nil
	}

	r, err := m.evalQR(ctx, ssoPage, dy.SSOCheckQRCodeJS(sess.ssoToken))
	if err != nil {
		return QRPoll{Status: QRWaiting, QRURL: sess.ssoQRURL}, false, nil
	}
	var chk struct {
		OK          bool   `json:"ok"`
		Status      string `json:"status"`
		RedirectURL string `json:"redirectUrl"`
		ErrorCode   int    `json:"errorCode"`
		Description string `json:"description"`
	}
	if json.Unmarshal(r.Value, &chk) != nil {
		return QRPoll{Status: QRWaiting, QRURL: sess.ssoQRURL}, false, nil
	}
	switch chk.Status {
	case "2":
		return QRPoll{Status: QRScanned, Message: "已扫码，请在手机上确认登录"}, false, nil
	case "3":
		if isAllowedDouyinRedirect(chk.RedirectURL) {
			_, _ = m.evalQR(ctx, chk.RedirectURL, "return true")
		}
		if res, ok := m.confirmWebCookies(ctx, id); ok {
			return res, false, nil
		}
		return QRPoll{Status: QRWaiting, Message: "正在同步抖音主站登录态…"}, false, nil
	case "4":
		m.mu.Lock()
		if m.qr.id == id {
			m.qr.ssoToken, m.qr.ssoQRURL = "", ""
		}
		m.mu.Unlock()
		return QRPoll{Status: QRFailed, Message: "手机端已取消登录，请刷新二维码重试"}, false, nil
	case "5":
		m.mu.Lock()
		if m.qr.id == id {
			m.qr.ssoToken, m.qr.ssoQRURL = "", ""
		}
		m.mu.Unlock()
		return QRPoll{Status: QRWaiting, Message: "二维码已过期，正在刷新"}, false, nil
	default:
		if strings.Contains(chk.Description, "验证") {
			return QRPoll{Status: QRFailed, Message: "抖音要求额外验证。请在手机或电脑完成验证后重试，或通过手机助手导入登录态。"}, false, nil
		}
		return QRPoll{Status: QRWaiting, QRURL: sess.ssoQRURL}, false, nil
	}
}

func (m *dyMode) confirmWebCookies(ctx context.Context, id string) (QRPoll, bool) {
	expired := QRPoll{Status: QRExpired, Message: "二维码已过期，请刷新"}
	confirmed, err := m.evalQR(ctx, dy.LoginURL, dy.LoginCheckJS)
	if err != nil || string(confirmed.Value) != `"valid"` {
		return QRPoll{}, false
	}
	cs := make([]dy.Cookie, 0, len(confirmed.Cookies))
	for _, c := range confirmed.Cookies {
		c.LocalWeb = c.Name == "sessionid"
		cs = append(cs, c)
	}
	if !dy.LoggedIn(cs) {
		return QRPoll{Status: QRWaiting, Message: "正在同步抖音主站登录态…"}, true
	}
	if m.c != nil {
		_ = m.keepCurrentLogin() // a second login adds an account (#787)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if id != m.qr.id || m.now().After(m.qr.expiresAt) {
		return expired, true
	}
	if m.c != nil {
		if err := m.c.SaveCookies(cs); err != nil {
			return QRPoll{Status: QRFailed, Message: "无法保存抖音登录态：" + err.Error()}, true
		}
	}
	m.qr, m.account, m.selfSecUID, m.selfAvatar = dyQRSession{}, "", "", ""
	m.resetAuxVerify()
	return QRPoll{Status: QRConfirmed, Message: "抖音登录成功"}, true
}

func isAllowedDouyinRedirect(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "douyin.com" || strings.HasSuffix(host, ".douyin.com") ||
		host == "bytedance.com" || strings.HasSuffix(host, ".bytedance.com")
}

// The shared text parser assigns its own default domain to every pasted
// pair. Older Douyin profiles also contain this exact header export shape.
func fixDouyinHeaderDomain(cs []dy.Cookie) {
	for _, ck := range cs {
		if ck.Domain != ".tiktok.com" || !ck.Secure || ck.Expires <= 0 {
			return
		}
	}
	for i := range cs {
		cs[i].Domain = ".douyin.com"
	}
}

// ImportAuth takes cookies.json as the desktop keeps it (a JSON array of
// cookies), or what a browser exports.
func (m *dyMode) ImportAuth(_ context.Context, raw []byte) (AuthState, error) {
	var cs []dy.Cookie
	if json.Unmarshal(raw, &cs) != nil || len(cs) == 0 {
		var err error
		if cs, err = tiktok.ParseImportedCookies(string(raw)); err != nil {
			return AuthState{}, errBadRequest("Cookie 格式不对：" + err.Error())
		}
		fixDouyinHeaderDomain(cs)
	}
	if !dy.LoggedIn(cs) {
		return AuthState{}, errBadRequest("这份 Cookie 里没有 sessionid，不是登录后的抖音 Cookie")
	}
	if ok, err := m.c.CheckLogin(cs); err == nil && !ok {
		return AuthState{}, ErrNeedLogin("这份抖音 Cookie 已失效，请重新登录后再导出")
	}
	if dy.SessionOf(cs) != dy.SessionOf(m.c.CurrentCookies()) {
		if err := m.keepCurrentLogin(); err != nil { // a second login adds an account (#787)
			return AuthState{}, err
		}
	}
	if err := m.c.SaveCookies(cs); err != nil {
		return AuthState{}, err
	}
	var self dy.User
	if u, err := m.c.Self(); err == nil {
		self = u
	}
	m.mu.Lock()
	m.account, m.selfSecUID, m.selfAvatar = self.Name, self.ID, self.Avatar
	m.mu.Unlock()
	if self.ID != "" {
		_ = m.keepCurrentLogin() // a login made here is an account to switch back to (#787)
	}
	m.resetAuxVerify()
	return AuthState{SignedIn: true, Account: self.Name, CanImport: true}, nil
}

// Logout signs the account in use out and forgets it; the first other
// account kept, if any, takes its place, as on the desktop (#787).
func (m *dyMode) Logout(context.Context) error {
	list, active := m.logins()
	if active >= 0 {
		list = slices.Delete(list, active, active+1)
		if err := m.c.SaveLogins(list); err != nil {
			return err
		}
	}
	if len(list) > 0 {
		return m.useLogin(list[0])
	}
	m.mu.Lock()
	m.account, m.selfSecUID, m.selfAvatar, m.qr = "", "", "", dyQRSession{}
	m.mu.Unlock()
	m.resetAuxVerify()
	return m.c.Logout()
}

func (m *dyMode) Recent(context.Context) ([]hub.Item, error) {
	if !m.signedIn() {
		return nil, nil
	}
	vs, err := m.c.History()()
	if err != nil {
		return nil, err
	}
	return shortHubItems(ModeDouyin, vs), nil
}

func (m *dyMode) Trim() {
	m.pages.clear()
	if m.mixPages != nil {
		m.mixPages.clear()
		m.mixes.clear()
	}
	if m.userPages != nil {
		m.userPages.clear()
	}
	m.notes.clear()
	// Visible cards still need their stream URLs after the TV drops idle pages.
	m.videos.trim(128)
	m.users.clear()
}

func (m *dyMode) Close() {
	m.pages.pending.Wait()
	if m.mixPages != nil {
		m.mixPages.pending.Wait()
	}
	if m.userPages != nil {
		m.userPages.pending.Wait()
	}
	m.notes.pending.Wait()
}

// --- what Douyin and TikTok share: dy.Video lists and their play ---

// cursorPages keeps the pagers of the lists the TV pages through: a page's
// nextCursor names the pager that gives the next, as dy's lists page by
// state, not by a cursor the API could pass back.
type cursorPages[T any] struct {
	pending sync.WaitGroup // a canceled request's pager can still save refreshed cookies
	mu      sync.Mutex
	m       map[string]*pagerSlot[T]
	order   []string
}

type pagerSlot[T any] struct {
	mu   sync.Mutex
	next dy.Pager[T]
}

const keepPagers = 48

func newCursorPages[T any]() *cursorPages[T] { return &cursorPages[T]{m: map[string]*pagerSlot[T]{}} }

// page is the next page of key's list: from cursor's pager, or with ""
// from a pager start makes. next is "" after the last page.
func (p *cursorPages[T]) page(ctx context.Context, key, cursor string, start func() dy.Pager[T]) (items []T, next string, err error) {
	var slot *pagerSlot[T]
	if cursor == "" {
		slot = &pagerSlot[T]{next: start()}
	} else {
		p.mu.Lock()
		slot = p.m[cursor]
		delete(p.m, cursor)
		p.mu.Unlock()
		if slot == nil {
			return nil, "", &Error{Status: http.StatusGone, Code: "cursor_expired", Message: "列表已过期，请刷新", Action: ActionRetry}
		}
	}
	type answer struct {
		items []T
		err   error
	}
	got := make(chan answer, 1)
	p.pending.Go(func() { // dy's calls take no context
		slot.mu.Lock()
		defer slot.mu.Unlock()
		items, err := slot.next()
		got <- answer{items, err}
	})
	// A pager stays where it was when a fetch fails, so its cursor goes back for the
	// next try: dropping it answered every retry 列表已过期 and the list never grew (#267).
	keep := func() {
		if cursor != "" {
			p.mu.Lock()
			p.m[cursor] = slot
			p.mu.Unlock()
		}
	}
	var a answer
	select {
	case a = <-got:
	case <-ctx.Done():
		keep()
		return nil, "", ctx.Err()
	}
	if a.err != nil {
		keep()
		return nil, "", a.err
	}
	if len(a.items) == 0 {
		return a.items, "", nil
	}
	next = key + "#" + randHex(6)
	p.mu.Lock()
	p.m[next] = slot
	p.order = append(p.order, next)
	for len(p.order) > keepPagers {
		delete(p.m, p.order[0])
		p.order = p.order[1:]
	}
	p.mu.Unlock()
	return a.items, next, nil
}

func (p *cursorPages[T]) clear() {
	p.mu.Lock()
	clear(p.m)
	p.order = nil
	p.mu.Unlock()
}

type videoCacheEntry struct {
	video    dy.Video
	cachedAt time.Time
}

// videoCache keeps the videos lists brought, by card id, so playing one
// needs no second read.
type videoCache struct {
	mu     sync.Mutex
	m      map[string]videoCacheEntry
	recent []string // oldest first
}

const keepVideos = 400

func newVideoCache() *videoCache { return &videoCache{m: map[string]videoCacheEntry{}} }

func (c *videoCache) get(id string) (dy.Video, bool) {
	v, _, ok := c.getWithTime(id)
	return v, ok
}

func (c *videoCache) getWithTime(id string) (dy.Video, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[id]
	if ok {
		c.touch(id)
	}
	return e.video, e.cachedAt, ok
}

func (c *videoCache) touch(id string) {
	if i := slices.Index(c.recent, id); i >= 0 {
		c.recent = slices.Delete(c.recent, i, i+1)
	}
	c.recent = append(c.recent, id)
}

func (c *videoCache) put(id string, v dy.Video) {
	c.putAt(id, v, time.Now())
}

func (c *videoCache) putAt(id string, v dy.Video, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[id] = videoCacheEntry{video: v, cachedAt: at}
	c.touch(id)
	c.trimLocked(keepVideos)
}

func (c *videoCache) trimLocked(keep int) {
	if n := len(c.recent) - keep; n > 0 {
		for _, id := range c.recent[:n] {
			delete(c.m, id)
		}
		c.recent = slices.Delete(c.recent, 0, n)
	}
}

func (c *videoCache) trim(keep int) {
	c.mu.Lock()
	c.trimLocked(keep)
	c.mu.Unlock()
}

func (c *videoCache) clear() { c.trim(0) }

type userCache struct {
	mu sync.Mutex
	m  map[string]dy.User
}

const keepUsers = 200

func newUserCache() *userCache { return &userCache{m: map[string]dy.User{}} }

func (c *userCache) get(secUID string) (dy.User, bool) {
	if c == nil || secUID == "" {
		return dy.User{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	u, ok := c.m[secUID]
	return u, ok
}

func (c *userCache) put(u dy.User) {
	if c == nil || u.ID == "" {
		return
	}
	c.mu.Lock()
	if len(c.m) >= keepUsers {
		clear(c.m)
	}
	c.m[u.ID] = u
	c.mu.Unlock()
}

func (c *userCache) setFollow(secUID string, status int) {
	if c == nil || secUID == "" {
		return
	}
	c.mu.Lock()
	if u, ok := c.m[secUID]; ok {
		u.FollowStatus = status
		c.m[secUID] = u
	}
	c.mu.Unlock()
}

func (c *userCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.m)
	c.mu.Unlock()
}

func dyUserCards(e *env, videos *videoCache, users *userCache, us []dy.User, signedIn bool) []MediaCard {
	out := make([]MediaCard, 0, len(us))
	seen := map[string]bool{}
	for _, u := range us {
		if u.ID == "" || seen[u.ID] {
			continue
		}
		seen[u.ID] = true
		out = append(out, dyUserCard(e, videos, users, u, signedIn))
	}
	return out
}

func dyUserCard(e *env, videos *videoCache, users *userCache, u dy.User, signedIn bool) MediaCard {
	users.put(u)
	extra := creatorExtra(u.FollowStatus > 0, signedIn && (u.UID != "" || u.ID != ""), u.Signature, u.Followers, int64(u.Liked), int64(u.Works))
	extra["uid"], extra["handle"], extra["place"], extra["following"] = u.UID, u.Handle, u.Place, u.Following
	badge := ""
	if u.Live != nil {
		if rid := cardID(*u.Live); rid != "" && rid != "live:" {
			if videos != nil {
				videos.put(rid, *u.Live)
			}
			badge = "直播中"
			extra["liveId"] = rid
		}
	}
	return MediaCard{
		Source:      ModeDouyin,
		ID:          "user:" + u.ID,
		Title:       u.Name,
		Subtitle:    dyUserSummary(u),
		Author:      u.Name,
		AuthorID:    u.ID,
		Cover:       e.ImageURL(ModeDouyin, u.Avatar),
		CoverFormat: "auto",
		Aspect:      Aspect3x4,
		Badge:       badge,
		Extra:       extra,
	}
}

func dyUserSummary(u dy.User) string {
	var parts []string
	if u.Followers > 0 {
		parts = append(parts, formatCNCount(u.Followers)+"粉丝")
	}
	if u.Works > 0 {
		parts = append(parts, fmt.Sprintf("%d作品", u.Works))
	}
	if len(parts) > 0 {
		return strings.Join(parts, " · ")
	}
	if u.Handle != "" {
		return "抖音号 " + u.Handle
	}
	return strings.TrimSpace(u.Signature)
}

func formatCNCount(n int) string {
	switch {
	case n >= 100_000_000:
		return fmt.Sprintf("%.1f亿", float64(n)/100_000_000)
	case n >= 10_000:
		return fmt.Sprintf("%.1f万", float64(n)/10_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// cardID is v's id on the TV: a live room's by the address it reopens at
// (Douyin's web_rid, TikTok's room id), so the hub's history can replay it.
func cardID(v dy.Video) string {
	if v.Live != nil {
		return "live:" + firstNonEmptyString(v.Live.WebRID, v.Live.RoomID)
	}
	return v.ID
}

func firstNonEmptyString(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// shortCards turns a list into cards, keeping each video for its play; a
// 图文 post, which the TV cannot play, is left out.
func shortCards(e *env, mode Mode, cache *videoCache, vs []dy.Video, skipLive bool) []MediaCard {
	out := make([]MediaCard, 0, len(vs))
	for _, v := range vs {
		if v.IsAlbum() || (skipLive && v.Live != nil) || cardID(v) == "" || cardID(v) == "live:" {
			continue
		}
		cache.put(cardID(v), v)
		out = append(out, shortCard(e, mode, v))
	}
	return out
}

func shortCard(e *env, mode Mode, v dy.Video) MediaCard {
	extra := map[string]any{"likes": v.Likes, "comments": v.Comments}
	if v.Collects > 0 {
		extra["collects"] = v.Collects
	}
	if v.Shares > 0 {
		extra["shares"] = v.Shares
	}
	if v.Pinned {
		extra["pinned"] = true
	}
	if !v.Created.IsZero() {
		extra["pubTime"] = v.Created.Format("2006-01-02")
	}
	if v.CommentSearch.Word != "" {
		extra["commentSearch"] = v.CommentSearch.Word
	}
	if v.Avatar != "" {
		extra["authorAvatar"] = e.ImageURL(mode, v.Avatar)
	}
	// Its own size, for a client's 推荐画幅 filter (#1101): isVertical also
	// counts a video of no known size and a square one as vertical.
	if v.W > 0 && v.H > 0 {
		extra["videoWidth"], extra["videoHeight"] = v.W, v.H
	}
	c := MediaCard{
		Source: mode, ID: cardID(v), Title: v.Desc, Author: v.Author, AuthorID: v.AuthorID,
		Cover: e.ImageURL(mode, firstNonEmptyString(v.Cover, v.Poster)), CoverFormat: "auto",
		Aspect: Aspect9x16, IsVertical: v.W == 0 || v.H >= v.W, DurationSec: int(v.Duration.Seconds()),
		Extra: extra,
	}
	if !c.IsVertical {
		c.Aspect = Aspect16x9
	}
	if v.Live != nil {
		c.IsLive, c.Badge, c.Subtitle = true, "直播", joinNonEmpty(" ", v.Live.Viewers, "在看")
		if v.Live.Viewers == "" {
			c.Subtitle = ""
		} else {
			extra["viewCount"] = v.Live.Viewers
		}
	} else if v.Duration > 0 {
		c.Badge = fmt.Sprintf("%d:%02d", int(v.Duration.Minutes()), int(v.Duration.Seconds())%60)
	}
	return c
}

func shortActions(v dy.Video, signed bool) PlayActions {
	live := v.Live != nil
	return PlayActions{
		CanLike: signed && !live, Liked: v.Liked, CanCollect: signed && !live, Collected: v.Saved,
		CanFollow: signed && (v.AuthorID != "" || v.AuthorUID != ""), Followed: v.AuthorFollow > 0,
		LikeCount: int64(v.Likes), FavoriteCount: int64(v.Collects), ShareCount: int64(v.Shares), CommentCount: int64(v.Comments),
	}
}

func shortDetail(e *env, mode Mode, v dy.Video, signed bool) Detail {
	act := shortActions(v, signed)
	return Detail{
		Card: shortCard(e, mode, v), Description: v.Desc,
		Routes: []Route{{ID: "route-0", Name: modeMeta[mode].Label, Episodes: []Episode{{
			ID: cardID(v), Title: v.Desc, DurationSec: int(v.Duration.Seconds()), Extra: map[string]any{},
		}}}},
		CanCollect: act.CanCollect, Collected: act.Collected, CanFollow: act.CanFollow, Followed: act.Followed,
	}
}

func shortComments(e *env, mode Mode, cs []dy.Comment, next string) CommentPage {
	out := CommentPage{Items: make([]Comment, 0, len(cs)), NextCursor: next, HasMore: next != ""}
	for _, c := range cs {
		out.Items = append(out.Items, shortComment(e, mode, c))
	}
	return out
}

func shortComment(e *env, mode Mode, c dy.Comment) Comment {
	when := ""
	if !c.Time.IsZero() {
		when = c.Time.Format("2006-01-02 15:04")
	}
	var images []string
	for _, pic := range c.Pics {
		if raw := pic.Full(); raw != "" {
			images = append(images, e.ImageURL(mode, raw))
		}
	}
	return Comment{
		ID: c.ID, Author: c.Author, Avatar: e.ImageURL(mode, c.Avatar), Text: c.Text, Images: images,
		TimeText: when, Location: c.Place, ReplyTo: c.ReplyTo, LikeCount: int64(c.Likes), Liked: c.Liked, ReplyCount: int64(c.Replies),
	}
}

func attachDouyinCommentSegments(e *env, mode Mode, items []Comment, emojiMap map[string]string) {
	if len(emojiMap) == 0 {
		return
	}
	for i := range items {
		if len(items[i].Segments) == 0 {
			items[i].Segments = parseDouyinEmojiSegments(e, mode, items[i].Text, emojiMap)
		}
		for j := range items[i].Replies {
			if len(items[i].Replies[j].Segments) == 0 {
				items[i].Replies[j].Segments = parseDouyinEmojiSegments(e, mode, items[i].Replies[j].Text, emojiMap)
			}
		}
	}
}

func parseDouyinEmojiSegments(e *env, mode Mode, text string, emojiMap map[string]string) []CommentSegment {
	if text == "" || len(emojiMap) == 0 || !strings.ContainsRune(text, '[') {
		return nil
	}
	var segs []CommentSegment
	plainStart := 0
	for i := 0; i < len(text); {
		if text[i] == '[' {
			if closeRel := strings.IndexByte(text[i:], ']'); closeRel > 1 {
				token := text[i : i+closeRel+1]
				if rawURL := emojiMap[token]; rawURL != "" {
					if plainStart < i {
						segs = append(segs, CommentSegment{Kind: "text", Text: text[plainStart:i]})
					}
					imgURL := rawURL
					if e != nil {
						imgURL = e.ImageURL(mode, rawURL)
					}
					segs = append(segs, CommentSegment{Kind: "emote", Text: token, URL: imgURL, Size: 1})
					i += closeRel + 1
					plainStart = i
					continue
				}
			}
		}
		i++
	}
	if len(segs) == 0 {
		return nil
	}
	if plainStart < len(text) {
		segs = append(segs, CommentSegment{Kind: "text", Text: text[plainStart:]})
	}
	return segs
}

// resumeShort has a short video go on where the hub says it stopped: the
// sites keep no position, so one swiped back to or opened again from 观看历史
// would start over (#783). A 合集 resumes only the episode it stopped in.
func resumeShort(e *env, mode Mode, s *PlaySession) {
	it, ok := e.hub.Get(hubSource(mode), s.ID)
	if !ok || len(s.Episodes) > 0 && it.Episode != s.CurrentEpisodeIndex+1 {
		return
	}
	s.ResumePositionSec = int(it.ResumeAt().Seconds())
}

func shortSession(e *env, mode Mode, v dy.Video, signed bool) PlaySession {
	subtitle := ""
	if v.Live != nil && v.Live.Viewers != "" {
		subtitle = joinNonEmpty(" ", v.Live.Viewers, "在看")
	}
	s := PlaySession{
		ID: cardID(v), Title: v.Desc, Subtitle: subtitle, Author: v.Author, AuthorID: v.AuthorID, AuthorAvatar: e.ImageURL(mode, v.Avatar),
		Cover:  e.ImageURL(mode, firstNonEmptyString(v.Poster, v.Cover)),
		IsLive: v.Live != nil, IsVertical: v.W == 0 || v.H >= v.W, DurationSec: int(v.Duration.Seconds()),
		Actions: shortActions(v, signed), Qualities: []Quality{}, Routes: []RouteRef{}, Episodes: []Episode{},
		Subtitles: []Subtitle{},
	}
	if v.W > 0 && v.H > 0 {
		s.AspectRatio = float64(v.W) / float64(v.H)
	}
	return s
}

// streamType names what the loopback URL serves.
func streamType(u string) string {
	switch {
	case strings.Contains(u, ".m3u8"):
		return "hls"
	case strings.Contains(u, ".mpd"):
		return "dash"
	}
	return "progressive"
}

// smartQuality is the ID of Douyin's own pick, which has no name. A request
// names it to play that pick over Settings.PreferredQuality.
const smartQuality = "智能"

// bestQuality plays a video's finest definition and a live room's finest
// stream, as the desktop's 最高画质 does (#835).
const bestQuality = "最高画质"

// qualityRank orders the definitions internal/dy and internal/tiktok name a
// video's qualities in; the names are also Settings.PreferredQuality's values.
var qualityRank = map[string]int{"4K": 5, "2K": 4, "1080P": 3, "720P": 2, "540P": 1}

// vodQuality is the definition v plays in for want: the one named, else the
// finest below it (1080P for 4K where v has none), else ok is false and v
// plays in Douyin's pick. The desktop picks the same way (internal/app
// videoQuality).
func vodQuality(v dy.Video, want string) (q dy.Quality, ok bool) {
	for _, c := range v.Qualities {
		// Douyin lists a video's definitions finest first.
		if (c.Name == want || want == bestQuality) && c.URL != "" {
			return c, true
		}
	}
	limit := qualityRank[want]
	for _, c := range v.Qualities {
		if r := qualityRank[c.Name]; c.URL != "" && r > 0 && r <= limit && r > qualityRank[q.Name] {
			q, ok = c, true
		}
	}
	return q, ok
}

// playVOD exposes v's file in the definition quality names, or preferred
// (Settings.PreferredQuality) when the request names none; Douyin's 智能
// pick otherwise. A live room never comes here: it keeps its own qualities.
func playVOD(ctx context.Context, scope *PlayScope, s *PlaySession, v dy.Video, quality, preferred string, opts media.StreamOptions) error {
	if quality == "" {
		quality = preferred
	}
	pick, ok := vodQuality(v, quality)
	u := v.PlayURL
	backups := v.PlayBackupURLs
	if ok {
		u = pick.URL
		backups = pick.BackupURLs
	}
	s.Qualities = append(s.Qualities, Quality{ID: smartQuality, Label: smartQuality, Active: !ok})
	for _, q := range v.Qualities {
		s.Qualities = append(s.Qualities, Quality{ID: q.Name, Label: q.Name, Active: ok && q.Name == pick.Name})
	}
	if u == "" {
		return ErrUnsupported("这个作品没有可播放的视频")
	}
	opts.Loudness = v.Loudness
	s.setVolumeGain(v.Loudness)
	if len(backups) > 0 {
		opts.FallbackSources = backups
	}
	lu, err := scope.Stream(ctx, u, opts, true)
	if err != nil {
		return err
	}
	s.StreamURL, s.StreamType = lu, streamType(lu)
	return nil
}

// livePreferH264 reports whether live stream selection should prioritize H.264
// variants over HEVC/ByteVC1. Swapped in tests to exercise both device classes.
var livePreferH264 = func() bool { return !media.SupportsHEVCHardware() }

var liveQualityRanks = map[string]int{
	"原画": 6,
	"蓝光": 5,
	"超清": 4,
	"高清": 3,
	"标清": 2,
	"流畅": 1,
}

func liveStreamRank(st dy.LiveStream) int {
	if r := liveQualityRanks[st.Name]; r > 0 {
		return r
	}
	return st.Level
}

// matchLiveStreamIndex finds the stream index matching want: exact name first,
// else the finest available tier at or below want's rank, else 0 (highest).
func matchLiveStreamIndex(streams []dy.LiveStream, want string) int {
	if want == "" || len(streams) == 0 {
		return -1
	}
	for i, st := range streams {
		if st.Name == want {
			return i
		}
	}
	wantRank := liveQualityRanks[want]
	if wantRank > 0 {
		bestIdx := -1
		bestRank := -1
		for i, st := range streams {
			r := liveStreamRank(st)
			if r > 0 && r <= wantRank && r > bestRank {
				bestIdx, bestRank = i, r
			}
		}
		if bestIdx >= 0 {
			return bestIdx
		}
	}
	return 0
}

// playLive exposes the room's stream through the loopback proxy. On HEVC-capable
// devices (Android TV, etc.), it selects the requested quality (or finest-first
// stream, e.g. 原画) trying FLV (auto-reconnecting fMP4-HLS) and HLS variants
// before falling down to lower tiers. H.264-only devices prioritize H.264 first.
func playLive(ctx context.Context, scope *PlayScope, s *PlaySession, v dy.Video, quality string, opts media.StreamOptions) error {
	l := v.Live
	var cands []string
	seen := map[string]bool{}
	add := func(us ...string) {
		for _, u := range us {
			if u != "" && !seen[u] {
				seen[u] = true
				cands = append(cands, u)
			}
		}
	}
	addStream := func(st dy.LiveStream) {
		add(st.FLV, st.URL, st.BackupFLV, st.BackupURL)
	}

	idx := matchLiveStreamIndex(l.Streams, quality)
	if livePreferH264() {
		if idx >= 0 {
			addStream(l.Streams[idx])
		}
		add(l.H264HLS)
		for _, st := range l.Streams {
			if st.H264 {
				addStream(st)
			}
		}
		add(l.HLS)
		for _, st := range l.Streams {
			addStream(st)
		}
	} else {
		if idx >= 0 {
			addStream(l.Streams[idx])
			for _, st := range l.Streams[idx+1:] {
				addStream(st)
			}
			for _, st := range l.Streams[:idx] {
				addStream(st)
			}
		} else {
			for _, st := range l.Streams {
				addStream(st)
			}
		}
		add(l.HLS, l.H264HLS)
	}
	if len(cands) == 0 {
		return ErrUnsupported("这个直播间没有可播放的流")
	}
	var err error
	for _, u := range cands[:min(len(cands), 8)] {
		if ctx.Err() != nil {
			break
		}
		var lu string
		if lu, err = scope.Stream(ctx, u, opts, false); err == nil {
			s.StreamURL, s.StreamType = lu, streamType(lu)
			for _, st := range l.Streams {
				s.Qualities = append(s.Qualities, Quality{
					ID:     st.Name,
					Label:  st.Name,
					Active: u == st.URL || u == st.BackupURL || u == st.FLV || u == st.BackupFLV,
				})
			}
			return nil
		}
	}
	return err
}

func shortHubItems(mode Mode, vs []dy.Video) []hub.Item {
	out := make([]hub.Item, 0, len(vs))
	for _, v := range vs {
		if v.ID == "" || v.IsAlbum() {
			continue
		}
		out = append(out, hub.Item{
			Source: hubSource(mode), ID: cardID(v), Title: v.Desc, Author: v.Author, UID: v.AuthorID,
			Cover: v.Cover, Live: v.Live != nil, Duration: v.Duration,
		})
	}
	return out
}
