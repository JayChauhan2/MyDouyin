package core

import (
	"context"
	"net/url"
	"strings"
	"sync"

	"douyin/internal/hub"
	"douyin/internal/plugin"
)

// adapter is one mode's way into the core: what the API asks of a mode,
// answered from its pure-Go client. Every mode embeds base, which answers
// ErrUnsupported to all of it, and overrides what its site has.
type adapter interface {
	// Info is the mode's card: its static fields come from modeMeta, the
	// adapter fills Ready, SignedIn, NeedsLogin and NeedsProxy.
	Info(ctx context.Context) ModeInfo
	Channels(ctx context.Context) ([]ChannelTab, error)
	Feed(ctx context.Context, q FeedQuery) (FeedPage, error)
	Detail(ctx context.Context, q DetailQuery) (Detail, error)
	Comments(ctx context.Context, id, cursor string) (CommentPage, error)
	// PostComment publishes a comment or reply and answers it as posted.
	PostComment(ctx context.Context, req CommentPostRequest) (Comment, error)
	// Search answers one page: its items, and in NextCursor the next.
	Search(ctx context.Context, q, cursor string) (SearchSection, error)
	Suggest(ctx context.Context, q string) ([]string, error)
	// Hot is the site's trending searches, for the empty search page.
	Hot(ctx context.Context) ([]string, error)
	// Play resolves req and registers its streams on scope.
	Play(ctx context.Context, scope *PlayScope, req PlayRequest) (PlaySession, error)
	// Report tells the site how far req got, where it keeps a history; the
	// hub has already recorded it.
	Report(ctx context.Context, r ProgressReport) error
	Interact(ctx context.Context, in Interaction) (PlayActions, error)
	Danmaku(ctx context.Context, id string, ep, seg int) ([]DanmakuItem, error)
	// LiveDanmaku calls connected when profile setup is done, then streams
	// roomID's bullet comments until ctx ends.
	LiveDanmaku(ctx context.Context, roomID string, connected func(), send func(DanmakuItem)) error
	// Image fetches a cover the site guards (Referer, signed HEIC, proxy);
	// ok false leaves it to the plain fetch.
	Image(ctx context.Context, rawURL string) (data []byte, contentType string, ok bool, err error)
	Auth(ctx context.Context) AuthState
	QRStart(ctx context.Context) (QRStart, error)
	QRPoll(ctx context.Context, sessionID string) (QRPoll, error)
	// ImportAuth takes cookies or a session as JSON.
	ImportAuth(ctx context.Context, raw []byte) (AuthState, error)
	Logout(ctx context.Context) error
	// Recent is the site's own watch history, which the hub merges with its
	// log; nil when signed out or the site keeps none.
	Recent(ctx context.Context) ([]hub.Item, error)
	// SetProxy applies the overseas proxy setting ("" follows the system).
	SetProxy(raw string) error
	// Trim drops what the mode keeps in memory and can fetch again.
	Trim()
	Close()
}

// multiSearcher is an optional adapter capability for modes whose single-mode
// search returns categorized sections (e.g. users, live rooms, videos).
type multiSearcher interface {
	SearchMulti(ctx context.Context, q, cursor string) ([]SearchSection, error)
}

// historyRemover is an optional adapter capability for modes that maintain
// their own watch history store in addition to the unified hub log.
type historyRemover interface {
	RemoveHistory(id string) error
}

// commentReplier is an optional adapter capability for modes that page through
// replies under a single comment thread (GET /modes/{mode}/comments?replyId=...).
type commentReplier interface {
	CommentReplies(ctx context.Context, id, replyID, cursor string) (CommentPage, error)
}

// commentLiker likes or unlikes a comment (POST /modes/{mode}/comments/like).
type commentLiker interface {
	LikeComment(ctx context.Context, req CommentLikeRequest) error
}

// accountSwitcher keeps several logins of a mode (/auth/{mode}/accounts);
// a QR login while signed in adds one. Switching or removing the active one
// changes the mode's session, as AuthUpdated tells the clients.
type accountSwitcher interface {
	Accounts(ctx context.Context) []SavedAccount
	SwitchAccount(ctx context.Context, id string) error
	RemoveAccount(ctx context.Context, id string) error
}

// seekPreviewer answers a video's seek preview frames (GET /seek-preview), the
// endpoint its PlaySession names in SeekPreviewEndpoint; nil when it has none.
type seekPreviewer interface {
	SeekPreview(ctx context.Context, id string, ep int) (*SeekPreview, error)
}

// emoteProvider lists the comment emote panel (GET /modes/{mode}/emotes).
type emoteProvider interface {
	Emotes(ctx context.Context) ([]EmotePackage, error)
}

// FeedQuery is GET /modes/{mode}/feed.
type FeedQuery struct {
	Channel string
	Cursor  string
	Filter  url.Values
}

// DetailQuery is GET /modes/{mode}/detail.
type DetailQuery struct {
	ID      string
	SiteKey string
	Extra   map[string]any
	// EpisodesOnly is a player's ask: the episodes and where to resume,
	// without what only a detail page shows. A mode may answer in full.
	EpisodesOnly bool
	// Refresh bypasses cached detail/catalog snapshots to check upstream for updates.
	Refresh bool
}

// authorHero is the creator heading an author:<id> feed, in every mode but
// Douyin, whose dyUserCard (id user:<secUid>, 3:4) predates it.
func authorHero(e *env, m Mode, id, name, avatar, subtitle string, extra map[string]any) *MediaCard {
	return &MediaCard{
		Source: m, ID: "author:" + id, Title: name, Author: name, AuthorID: id, Subtitle: subtitle,
		Cover: e.ImageURL(m, avatar), CoverFormat: "auto", Aspect: Aspect1x1, Extra: extra,
	}
}

// creatorExtra is a creator card's stats. liked and works are what Android's
// CreatorScreen reads, likes and worksCount the iOS app's names for them.
// followers is a count, or YouTube's own text ("1.2M subscribers").
func creatorExtra(followed, canFollow bool, signature string, followers any, likes, works int64) map[string]any {
	return map[string]any{
		"kind": "user", "followed": followed, "canFollow": canFollow, "signature": signature,
		"followers": followers, "liked": likes, "likes": likes, "works": works, "worksCount": works,
	}
}

// base answers ErrUnsupported to everything; modes embed it.
type base struct{}

func (base) Info(context.Context) ModeInfo { return ModeInfo{Ready: true} }
func (base) Channels(context.Context) ([]ChannelTab, error) {
	return nil, ErrUnsupported("该模式没有频道")
}
func (base) Feed(context.Context, FeedQuery) (FeedPage, error) {
	return FeedPage{}, ErrUnsupported("该模式没有内容流")
}
func (base) Detail(context.Context, DetailQuery) (Detail, error) {
	return Detail{}, ErrUnsupported("该模式没有详情页")
}
func (base) Comments(context.Context, string, string) (CommentPage, error) {
	return CommentPage{}, ErrUnsupported("该模式没有评论")
}
func (base) PostComment(context.Context, CommentPostRequest) (Comment, error) {
	return Comment{}, ErrUnsupported("该平台暂不支持发表评论")
}
func (base) Search(context.Context, string, string) (SearchSection, error) {
	return SearchSection{}, ErrUnsupported("该模式不支持搜索")
}
func (base) Suggest(context.Context, string) ([]string, error) { return nil, nil }
func (base) Hot(context.Context) ([]string, error)             { return nil, nil }
func (base) Play(context.Context, *PlayScope, PlayRequest) (PlaySession, error) {
	return PlaySession{}, ErrUnsupported("该模式暂不能播放")
}
func (base) Report(context.Context, ProgressReport) error { return nil }
func (base) Interact(context.Context, Interaction) (PlayActions, error) {
	return PlayActions{}, ErrUnsupported("该模式不支持互动")
}
func (base) Danmaku(context.Context, string, int, int) ([]DanmakuItem, error) {
	return nil, ErrUnsupported("该模式没有弹幕")
}
func (base) LiveDanmaku(context.Context, string, func(), func(DanmakuItem)) error {
	return ErrUnsupported("该模式没有直播弹幕")
}
func (base) Image(context.Context, string) ([]byte, string, bool, error) {
	return nil, "", false, nil
}
func (base) Auth(context.Context) AuthState { return AuthState{} }
func (base) QRStart(context.Context) (QRStart, error) {
	return QRStart{}, ErrUnsupported("该模式不支持扫码登录")
}
func (base) QRPoll(context.Context, string) (QRPoll, error) {
	return QRPoll{}, ErrUnsupported("该模式不支持扫码登录")
}
func (base) ImportAuth(context.Context, []byte) (AuthState, error) {
	return AuthState{}, ErrUnsupported("该模式不支持导入登录")
}
func (base) Logout(context.Context) error               { return nil }
func (base) Recent(context.Context) ([]hub.Item, error) { return nil, nil }
func (base) SetProxy(string) error                      { return nil }
func (base) Trim()                                      {}
func (base) Close()                                     {}

// modeMeta is each built-in mode's static card; plugin modes build theirs from plugin.Manifest.
var modeMeta = map[Mode]ModeInfo{
	ModeTVBox:    {ID: ModeTVBox, Name: "MyTV", Label: "影视", Group: plugin.GroupVODDrama, AccentColor: "#0EA5E9"},
	ModeBili:     {ID: ModeBili, Name: "MyBili", Label: "B站", Group: plugin.GroupVideoCommunity, AccentColor: "#FB7299"},
	ModeHongguo:  {ID: ModeHongguo, Name: "MyHongguo", Label: "红果短剧", Group: plugin.GroupHongguo, AccentColor: "#FF4D4F", IsVertical: true},
	ModeRenren:   {ID: ModeRenren, Name: "MyRenren", Label: "人人视频", Group: plugin.GroupVODDrama, AccentColor: "#00B2FF"},
	ModeYouTube:  {ID: ModeYouTube, Name: "MyYouTube", Label: "YouTube", Group: plugin.GroupVideoCommunity, AccentColor: "#FF0033"},
	ModeDouyin:   {ID: ModeDouyin, Name: "MyDouyin", Label: "抖音", Group: plugin.GroupShortVideo, AccentColor: "#FE2C55", IsVertical: true},
	ModeTikTok:   {ID: ModeTikTok, Name: "MyTikTok", Label: "TikTok", Group: plugin.GroupShortVideo, AccentColor: "#25F4EE", IsVertical: true},
	ModeLive:     {ID: ModeLive, Name: "MyLive", Label: "聚合直播", Group: plugin.GroupLiveHub, AccentColor: "#10B981"},
	ModeFanqie:   {ID: ModeFanqie, Name: "MyFanqie", Label: "番茄小说", Group: plugin.GroupReadListen, AccentColor: "#FA541C"},
	ModeXimalaya: {ID: ModeXimalaya, Name: "MyXimalaya", Label: "喜马拉雅", Group: plugin.GroupReadListen, AccentColor: "#F86442"},
}

func pluginModeInfo(m plugin.Manifest) ModeInfo {
	iconURL := ""
	if len(m.PNGBytes) > 0 || len(m.IconBytes) > 0 {
		iconURL = "/api/v1/modes/" + m.ID + "/icon"
	}
	name := strings.TrimSpace(m.Name)
	if name == "" {
		name = strings.TrimSpace(m.Label)
	}
	label := strings.TrimSpace(m.Label)
	if label == "" {
		label = name
	}
	return ModeInfo{
		ID:           Mode(m.ID),
		Name:         name,
		Label:        label,
		Group:        m.EffectiveGroup(),
		AccentColor:  m.EffectiveAccent(),
		IsVertical:   m.IsVertical,
		Capabilities: m.EffectiveCapabilities(),
		IconURL:      iconURL,
		IsPlugin:     true,
		Layout:       m.Layout,
	}
}

// sessionFiles is where each built-in mode that signs in keeps its login, relative to
// the config dir (os.UserConfigDir()), as on the desktop. Plugin modes store theirs
// at <ProfileDir>/<m.SessionFileName()>.
var sessionFiles = map[Mode]string{
	ModeBili:     "Douyin/bilibili-session.json",
	ModeHongguo:  "Douyin/hongguo-session.json",
	ModeRenren:   "Douyin/renren-session.json",
	ModeYouTube:  "Douyin/youtube-session.json",
	ModeDouyin:   "Douyin/cookies.json",
	ModeTikTok:   "TikTok/cookies.json",
	ModeFanqie:   "Douyin/fanqie/fanqie-session.json",
	ModeXimalaya: "Douyin/ximalaya-session.json",
}

// hubSource maps a mode to the hub's source; they share their ids.
func hubSource(m Mode) hub.Source { return hub.Source(m) }

// constructors builds each built-in mode's adapter. Each mode's file registers its
// own in an init, so a mode is one file.
var constructors = map[Mode]func(*env) (adapter, error){}

// lazyMode builds its adapter on first use (contract: a mode never entered
// costs no memory and no background work).
// A failed build is not kept: the next use tries again.
type lazyMode struct {
	mode  Mode
	newFn func(*env) (adapter, error)
	mu    sync.Mutex
	a     adapter
}

func (l *lazyMode) get(e *env) (adapter, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.a != nil {
		return l.a, nil
	}
	newFn := l.newFn
	if newFn == nil {
		newFn = constructors[l.mode]
	}
	if newFn == nil {
		lbl := modeMeta[l.mode].Label
		if lbl == "" {
			lbl = string(l.mode)
		}
		return nil, ErrUnsupported(lbl + " 尚未接入")
	}
	a, err := newFn(e)
	if err != nil {
		return nil, err
	}
	l.a = a
	if e.built != nil {
		e.built(l.mode, a)
	}
	return a, nil
}

// reset finishes closing the adapter before the next use can rebuild it.
func (l *lazyMode) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.a != nil {
		l.a.Close()
		l.a = nil
	}
}

// loaded is the adapter if built, nil otherwise; it builds nothing.
func (l *lazyMode) loaded() adapter {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.a
}
