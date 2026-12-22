// Package plugin defines the cross-platform plugin manifest, typed media
// domain contract, watch-history store, and pure-Go moejs plugin host shared
// by internal/core, internal/app, and internal/companiond.
package plugin

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	GroupShortVideo     = "short_video"
	GroupHongguo        = "hongguo"
	GroupVideoCommunity = "video_community"
	GroupVODDrama       = "vod_drama"
	GroupLiveHub        = "live_hub"
	GroupReadListen     = "read_listen"
)

const (
	CapHome       = "home"
	CapCatalog    = "catalog"
	CapShortDrama = "short_drama"
	CapCalendar   = "calendar"
	CapDetail     = "detail"
	CapSearch     = "search"
	CapSuggest    = "suggest"
	CapDanmaku    = "danmaku"
	CapAISearch   = "ai_search"
	CapCookieAuth = "cookie_auth"
	CapWebLogin   = "web_login"
	// CapQRLogin declares the plugin can drive a native QR-code login flow
	// (qrStart/qrPoll hooks) surfaced through the mode's QR auth endpoints.
	CapQRLogin = "qr_login"
	// CapComments declares the plugin serves a comment list (comments hook).
	CapComments = "comments"
	// CapCommentPost declares the plugin can publish comments (postComment hook).
	CapCommentPost = "comment_post"
	// CapInteract declares the plugin can like and collect a work and follow
	// its author for the signed-in account (interact hook).
	CapInteract = "interact"
	// CapReader declares the plugin serves long-form text chapters
	// (readChapter/saveChapterProgress hooks) surfaced through the mode's
	// chapter endpoints.
	CapReader = "reader"
	// CapAudio declares the plugin's works are listened to (radio, podcasts,
	// music): the desktop shows its library and history as audio.
	CapAudio = "audio"
	// CapComic declares the plugin serves image-page manga/comic chapters
	// (comicChapter/saveComicProgress hooks or ComicReader).
	CapComic = "comic"
	// CapComicSources declares the plugin hosts user-managed third-party comic
	// source subscriptions such as Venera JS sources.
	CapComicSources = "comic_sources"
	// CapSettings declares the plugin exposes a declarative settings schema
	// and action handler (settingsSchema / callAction hooks).
	CapSettings = "settings"
	// CapPlayProgress declares the plugin receives playback lifecycle and
	// position updates (reportPlayProgress hook).
	CapPlayProgress = "play_progress"
)

// RuntimeConfig configures network and persistence paths for one plugin instance.
type RuntimeConfig struct {
	BaseURL    string // optional override of Manifest.Network.BaseURL (e.g. httptest server)
	ProfileDir string // directory holding <id>-session.json and <id>-history.json ("" for in-memory)
	ProxyURL   string // optional outbound HTTP/SOCKS5 proxy URL
	Direct     bool   // true bypasses ProxyURL and uses direct/system proxy
}

type NetworkPolicy struct {
	LoginURL               string   `json:"loginUrl,omitempty"`
	BaseURL                string   `json:"baseUrl,omitempty"`
	ProxyPolicy            string   `json:"proxyPolicy,omitempty"` // "direct", "proxy", "system"
	AllowedHosts           []string `json:"allowedHosts,omitempty"`
	AllowConfiguredOrigins bool     `json:"allowConfiguredOrigins,omitempty"`
	ImageReferer           string   `json:"imageReferer,omitempty"`
}

type RouteSpec struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ProviderID string `json:"providerId,omitempty"`
}

type FilterOption struct {
	Value      string `json:"value"`
	Label      string `json:"label"`
	CardAspect string `json:"cardAspect,omitempty"`
}

type FilterGroup struct {
	Key     string         `json:"key"`
	Label   string         `json:"label"`
	Options []FilterOption `json:"options"`
}

type ChannelSpec struct {
	ID          string              `json:"id"`
	Title       string              `json:"title"`
	Kind        string              `json:"kind"` // "shelves", "grid", "short_feed"
	Icon        string              `json:"icon,omitempty"`
	ActiveIcon  string              `json:"activeIcon,omitempty"`
	View        string              `json:"view,omitempty"`
	CardAspect  string              `json:"cardAspect,omitempty"`
	ViewOptions *ChannelViewOptions `json:"viewOptions,omitempty"`
	Filters     []FilterGroup       `json:"filters,omitempty"`
}

type OpenMatcher struct {
	URLHosts          []string `json:"urlHosts,omitempty"`
	IDPattern         string   `json:"idPattern,omitempty"`
	IDQueryParams     []string `json:"idQueryParams,omitempty"`
	SearchQueryParams []string `json:"searchQueryParams,omitempty"`
}

type Manifest struct {
	ID          string   `json:"id"`
	Version     string   `json:"version,omitempty"`
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Aliases     []string `json:"aliases,omitempty"`
	Group       string   `json:"group,omitempty"`
	AccentColor string   `json:"accentColor,omitempty"`
	IsVertical  bool     `json:"isVertical,omitempty"`
	HomePreload bool     `json:"homePreload,omitempty"`
	// Layout "waterfall" (LayoutWaterfall): the desktop shows the plugin's
	// channels in its sidebar and their notes as a masonry of covers, as
	// xiaohongshu.com does. Layout "timeline" (LayoutTimeline): 3-column
	// microblog stream, as x.com does.
	Layout           string         `json:"layout,omitempty"`
	CardAspect       string         `json:"cardAspect,omitempty"`
	Entry            string         `json:"entry,omitempty"`
	Icon             string         `json:"icon,omitempty"`
	IconPNG          string         `json:"iconPng,omitempty"`
	Network          NetworkPolicy  `json:"network,omitempty"`
	Capabilities     []string       `json:"capabilities,omitempty"`
	Channels         []ChannelSpec  `json:"channels,omitempty"`
	Routes           []RouteSpec    `json:"routes,omitempty"`
	CatalogFilters   []FilterGroup  `json:"catalogFilters,omitempty"`
	ShortSortOptions []FilterOption `json:"shortSortOptions,omitempty"`
	CalendarKinds    []FilterOption `json:"calendarKinds,omitempty"`
	AIExamplePrompts []string       `json:"aiExamplePrompts,omitempty"`
	SearchHint       string         `json:"searchHint,omitempty"`
	Open             OpenMatcher    `json:"open,omitempty"`
	Auth             *AuthSpec      `json:"auth,omitempty"`

	Builtin   bool              `json:"builtin,omitempty"`
	SourceDir string            `json:"-"`
	IconBytes []byte            `json:"-"`
	PNGBytes  []byte            `json:"-"`
	Icons     map[string][]byte `json:"-"`
}

func (m Manifest) EffectiveGroup() string {
	if g := strings.TrimSpace(m.Group); g != "" {
		return g
	}
	return GroupVODDrama
}

func (m Manifest) EffectiveAccent() string {
	if c := strings.TrimSpace(m.AccentColor); c != "" {
		return c
	}
	return "#6366F1"
}

func (m Manifest) SessionFileName() string {
	return strings.TrimSpace(m.ID) + "-session.json"
}

func (m Manifest) HistoryFileName() string {
	return strings.TrimSpace(m.ID) + "-history.json"
}

// DefaultDirect reports whether outbound requests should bypass system and
// environment proxies when explicit proxyURL is configured or empty.
// ProxyPolicy "proxy" and "system" always allow explicit/system/env proxies,
// "direct" always bypasses proxies, and an empty policy bypasses proxies only
// when no explicit proxyURL is configured.
func (m Manifest) DefaultDirect(proxyURL string) bool {
	switch strings.ToLower(strings.TrimSpace(m.Network.ProxyPolicy)) {
	case "direct":
		return true
	case "system", "proxy":
		return false
	default:
		return strings.TrimSpace(proxyURL) == ""
	}
}

func (m Manifest) HasCapability(capName string) bool {
	capName = strings.TrimSpace(capName)
	return slices.ContainsFunc(m.Capabilities, func(c string) bool {
		return strings.EqualFold(strings.TrimSpace(c), capName)
	})
}

// IsAudio reports whether the plugin serves audio. Plugins that predate
// CapAudio count as audio when they sit in the read/listen group without
// serving text or comic chapters.
func (m Manifest) IsAudio() bool {
	switch {
	case m.HasCapability(CapAudio):
		return true
	case m.HasCapability(CapReader):
		return false
	case m.HasCapability(CapComic):
		return false
	}
	return m.EffectiveGroup() == GroupReadListen
}

// EffectiveCapabilities is Capabilities plus CapAudio when IsAudio counts a
// manifest that predates CapAudio as audio, so clients route by capability alone.
func (m Manifest) EffectiveCapabilities() []string {
	caps := slices.Clone(m.Capabilities)
	if m.IsAudio() && !m.HasCapability(CapAudio) {
		caps = append(caps, CapAudio)
	}
	return caps
}

func (m Manifest) MatchesAlias(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	if strings.ToLower(m.ID) == s || strings.ToLower(m.Name) == s || strings.ToLower(m.Label) == s {
		return true
	}
	return slices.ContainsFunc(m.Aliases, func(a string) bool {
		return strings.ToLower(strings.TrimSpace(a)) == s
	})
}

func (m Manifest) MatchesHost(rawHost string) bool {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")
	if host == "" {
		return false
	}
	for _, h := range m.Open.URLHosts {
		want := strings.ToLower(strings.TrimSpace(h))
		want = strings.TrimPrefix(want, "www.")
		if want == "" {
			continue
		}
		if host == want || strings.HasSuffix(host, "."+want) {
			return true
		}
	}
	return false
}

var reAnyHTTPURL = regexp.MustCompile(`https?://[^\s<>"']+`)

// MatchOpen matches raw user paste text (an ID or a share link) against m.Open.
// When ok is true and itemID != "", the caller can open that item directly;
// when ok is true and searchQuery != "", the link belongs to this plugin's host
// without a direct item ID so the caller can run a search in this plugin.
func (m Manifest) MatchOpen(text string) (itemID, rawURL, searchQuery string, ok bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", "", "", false
	}
	var idRe *regexp.Regexp
	if pat := strings.TrimSpace(m.Open.IDPattern); pat != "" {
		idRe, _ = regexp.Compile(pat)
	}
	foundURL := reAnyHTTPURL.FindString(trimmed)
	if foundURL == "" {
		if idRe != nil {
			if sub := idRe.FindStringSubmatch(trimmed); len(sub) > 0 {
				id := sub[0]
				if len(sub) > 1 && sub[1] != "" {
					id = sub[1]
				}
				return id, "", "", true
			}
		}
		return "", "", "", false
	}

	u, err := url.Parse(foundURL)
	if err != nil || !m.MatchesHost(u.Hostname()) {
		return "", "", "", false
	}
	var segs []string
	for _, seg := range strings.Split(u.Path, "/") {
		if seg = strings.TrimSpace(seg); seg != "" {
			segs = append(segs, seg)
		}
	}
	if idRe != nil {
		if strings.Contains(m.Open.IDPattern, "/") {
			if sub := idRe.FindStringSubmatch(u.Path); len(sub) > 0 {
				id := sub[0]
				if len(sub) > 1 && sub[1] != "" {
					id = sub[1]
				}
				return id, foundURL, "", true
			}
		}
		for _, seg := range segs {
			if sub := idRe.FindStringSubmatch(seg); len(sub) > 0 {
				id := sub[0]
				if len(sub) > 1 && sub[1] != "" {
					id = sub[1]
				}
				return id, foundURL, "", true
			}
		}
	}
	q := u.Query()
	idParams := m.Open.IDQueryParams
	if len(idParams) == 0 {
		idParams = []string{"id", "variant_id", "variantId"}
	}
	for _, key := range idParams {
		v := strings.TrimSpace(q.Get(key))
		if v == "" {
			continue
		}
		if idRe == nil || idRe.MatchString(v) {
			return v, foundURL, "", true
		}
	}

	searchParams := m.Open.SearchQueryParams
	if len(searchParams) == 0 {
		searchParams = []string{"q", "query", "prompt"}
	}
	for _, key := range searchParams {
		if v := strings.TrimSpace(q.Get(key)); v != "" {
			return "", foundURL, v, true
		}
	}
	if around := strings.TrimSpace(strings.Replace(trimmed, foundURL, "", 1)); around != "" {
		return "", foundURL, around, true
	}
	return "", foundURL, "", false
}

// LayoutWaterfall is Manifest.Layout for a note-community site (MyXHS).
const LayoutWaterfall = "waterfall"

// LayoutFeed is Manifest.Layout for a two-column Q&A and article timeline site (MyZhihu).
const LayoutFeed = "feed"

// LayoutTimeline is Manifest.Layout for a microblog timeline site (MyTwitter).
const LayoutTimeline = "timeline"

// ContentKindGallery opens a photo post through detail, without episode or stream requests.
const ContentKindGallery = "gallery"

// PostTranslation carries a platform's native translation of a post,
// quote, comment, or user bio (such as X's inline Grok auto-translation
// or strato on-demand translation).
type PostTranslation struct {
	Text       string `json:"text,omitempty"`
	SourceLang string `json:"source_lang,omitempty"`
	Provider   string `json:"provider,omitempty"`
}

// LinkCard is an external link preview or native X Article card attached to a post.
type LinkCard struct {
	Kind        string  `json:"kind,omitempty"` // "article" or "link"
	URL         string  `json:"url,omitempty"`
	Domain      string  `json:"domain,omitempty"`
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
	ImageURL    string  `json:"image_url,omitempty"`
	ImageAspect float64 `json:"image_aspect,omitempty"`
}

// QuotedPost is an embedded post quoted inside another timeline card.
type QuotedPost struct {
	ID                 string           `json:"id"`
	AuthorID           string           `json:"author_id,omitempty"`
	AuthorToken        string           `json:"author_token,omitempty"`
	AuthorName         string           `json:"author_name,omitempty"`
	AuthorHandle       string           `json:"author_handle,omitempty"`
	AuthorAvatar       string           `json:"author_avatar,omitempty"`
	AuthorVerified     string           `json:"author_verified,omitempty"`
	AuthorAvatarSquare bool             `json:"author_avatar_square,omitempty"`
	TimeText           string           `json:"time_text,omitempty"`
	Text               string           `json:"text,omitempty"`
	PosterURL          string           `json:"poster_url,omitempty"`
	PosterAspect       float64          `json:"poster_aspect,omitempty"`
	Playable           bool             `json:"playable,omitempty"`
	Translation        *PostTranslation `json:"translation,omitempty"`
	Translatable       bool             `json:"translatable,omitempty"`
}

type CatalogCard struct {
	ID          string   `json:"id"`
	WorkID      string   `json:"work_id,omitempty"`
	Title       string   `json:"title"`
	ContentKind string   `json:"content_kind,omitempty"`
	Year        int      `json:"year,omitempty"`
	Area        string   `json:"area,omitempty"`
	Language    string   `json:"language,omitempty"`
	Genres      []string `json:"genres,omitempty"`
	Actors      []string `json:"actors,omitempty"`
	Directors   []string `json:"directors,omitempty"`
	PosterURL   string   `json:"poster_url,omitempty"`
	BackdropURL string   `json:"backdrop_url,omitempty"`
	Remarks     string   `json:"remarks,omitempty"`
	Description string   `json:"description,omitempty"`
	HeatValue   float64  `json:"heat_value,omitempty"`
	Score       string   `json:"score,omitempty"`
	Playable    bool     `json:"playable,omitempty"`
	// PosterAspect is the poster's width over its height, for a waterfall
	// that keeps each cover's shape; CoverAspect / Aspect accept ratio strings
	// such as "4:3", "16:9", "portrait", "landscape"; Width / Height provide
	// pixel dimensions when known. AvatarURL is the author's picture.
	PosterAspect float64 `json:"poster_aspect,omitempty"`
	CoverAspect  string  `json:"cover_aspect,omitempty"`
	Aspect       string  `json:"aspect,omitempty"`
	Width        int     `json:"width,omitempty"`
	Height       int     `json:"height,omitempty"`
	AvatarURL    string  `json:"avatar_url,omitempty"`
	// AuthorID and AuthorToken open the author's page (Profiler, and the
	// list UserList).
	AuthorID           string           `json:"author_id,omitempty"`
	AuthorToken        string           `json:"author_token,omitempty"`
	AuthorHandle       string           `json:"author_handle,omitempty"`
	AuthorVerified     string           `json:"author_verified,omitempty"`
	AuthorAvatarSquare bool             `json:"author_avatar_square,omitempty"`
	RepostedBy         string           `json:"reposted_by,omitempty"`
	Pinned             bool             `json:"pinned,omitempty"`
	LinkCard           *LinkCard        `json:"link_card,omitempty"`
	TimeText           string           `json:"time_text,omitempty"`
	Media              []GalleryImage   `json:"media,omitempty"`
	Social             *NoteSocial      `json:"social,omitempty"`
	Quoted             *QuotedPost      `json:"quoted,omitempty"`
	Translation        *PostTranslation `json:"translation,omitempty"`
	Translatable       bool             `json:"translatable,omitempty"`
	// ReadAt is when the signed-in user last read it, on any device (Unix
	// milliseconds; 0 when unread or unknown): a reader plugin's 继续阅读.
	ReadAt          int64           `json:"read_at,omitempty"`
	ProgressPercent float64         `json:"progress_percent,omitempty"`
	PositionSec     float64         `json:"position_sec,omitempty"`
	DurationSec     float64         `json:"duration_sec,omitempty"`
	Watched         bool            `json:"watched,omitempty"`
	Badges          []CardBadge     `json:"badges,omitempty"`
	AuthorView      *CardAuthorView `json:"author_view,omitempty"`
	MetaItems       []string        `json:"meta_items,omitempty"`
	Actions         []CardAction    `json:"actions,omitempty"`
	// Hover preview metadata (#1279): optional short preview video URL /
	// headers, optional keyframe image URLs, and/or sprite-sheet preview frames.
	PreviewURL     string            `json:"preview_url,omitempty"`
	PreviewURLKind string            `json:"preview_url_kind,omitempty"`
	PreviewHeaders map[string]string `json:"preview_headers,omitempty"`
	PreviewImages  []string          `json:"preview_images,omitempty"`
	PreviewVideo   *PreviewVideo     `json:"preview_video,omitempty"`
	PreviewSprites *PreviewSprites   `json:"preview_sprites,omitempty"`
}

type FeedSection struct {
	ID       string `json:"id"`
	Type     string `json:"type,omitempty"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	// More names the full list behind the section's 查看全部, opened through
	// BrowseCatalog with Filters["list"]; cards of ContentKind "list" open the
	// list named by their ID the same way.
	More       string        `json:"more,omitempty"`
	CardAspect string        `json:"card_aspect,omitempty"`
	Aspect     string        `json:"aspect,omitempty"`
	Cards      []CatalogCard `json:"cards"`
}

// ContentKindList marks a card that opens a list of works (a category), not a work.
const ContentKindList = "list"

type HomeFeed struct {
	Sections   []FeedSection `json:"sections"`
	NextCursor string        `json:"next_cursor,omitempty"`
	HasMore    bool          `json:"has_more,omitempty"`
}

type BrowseQuery struct {
	Query   string            `json:"query,omitempty"`
	Kind    string            `json:"kind,omitempty"`
	Genre   string            `json:"genre,omitempty"`
	Area    string            `json:"area,omitempty"`
	Year    string            `json:"year,omitempty"`
	Sort    string            `json:"sort,omitempty"`
	Page    int               `json:"page,omitempty"`
	Limit   int               `json:"limit,omitempty"`
	Filters map[string]string `json:"filters,omitempty"`
}

type BrowsePage struct {
	Cards      []CatalogCard `json:"cards"`
	Page       int           `json:"page"`
	HasMore    bool          `json:"has_more"`
	CardAspect string        `json:"card_aspect,omitempty"`
	Aspect     string        `json:"aspect,omitempty"`
}

type Suggestion struct {
	Label     string `json:"label"`
	Subtitle  string `json:"subtitle,omitempty"`
	VariantID string `json:"variant_id,omitempty"`
	Playable  bool   `json:"playable,omitempty"`
}

type PlaybackEntry struct {
	EpisodeID       string `json:"episode_id"`
	Token           string `json:"token"`
	DisplayName     string `json:"display_name,omitempty"`
	EpisodeNumber   int    `json:"episode_number,omitempty"`
	ProviderID      string `json:"provider_id,omitempty"`
	PlayFrom        string `json:"play_from,omitempty"`
	ResolveRequired bool   `json:"resolve_required,omitempty"`
}

type ShortDramaItem struct {
	Card  CatalogCard   `json:"card"`
	Entry PlaybackEntry `json:"playback_entry"`
}

type ShortDramaFeed struct {
	Items      []ShortDramaItem `json:"items"`
	NextCursor string           `json:"next_cursor,omitempty"`
	HasMore    bool             `json:"has_more,omitempty"`
}

type CalendarDay struct {
	Day   string        `json:"day"`
	Label string        `json:"label"`
	Cards []CatalogCard `json:"cards"`
}

type SeasonVariant struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Season    string `json:"season,omitempty"`
	Remarks   string `json:"remarks,omitempty"`
	PosterURL string `json:"poster_url,omitempty"`
}

type GalleryImage struct {
	URL    string `json:"url"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// TagLink describes an interactive tag on a work/comic detail page.
// Action selects how clicking navigates: "search" (default), "category", or "list".
type TagLink struct {
	Label     string `json:"label"`
	Namespace string `json:"namespace,omitempty"`
	Action    string `json:"action,omitempty"`
	Query     string `json:"query,omitempty"`
	Category  string `json:"category,omitempty"`
	Param     string `json:"param,omitempty"`
	SourceKey string `json:"source_key,omitempty"`
	List      string `json:"list,omitempty"`
	URL       string `json:"url,omitempty"`
}

type WorkDetail struct {
	Card                CatalogCard      `json:"card"`
	Images              []GalleryImage   `json:"images,omitempty"` // reading order, for content_kind "gallery"
	Description         string           `json:"description,omitempty"`
	QuestionDesc        string           `json:"question_desc,omitempty"`
	QuestionImages      []GalleryImage   `json:"question_images,omitempty"`
	FollowerCount       int64            `json:"follower_count,omitempty"`
	Translation         *PostTranslation `json:"translation,omitempty"`
	CurrentEpisodeCount int              `json:"current_episode_count,omitempty"`
	TotalEpisodeCount   int              `json:"total_episode_count,omitempty"`
	EpisodeProgressText string           `json:"episode_progress_text,omitempty"`
	Variants            []SeasonVariant  `json:"variants,omitempty"`
	Tags                []TagLink        `json:"tags,omitempty"`
	// Social is a social note's author, counts and the viewer's own likes,
	// for a detail laid out as the site's note page (MyXHS).
	Social *NoteSocial `json:"social,omitempty"`
}

type NoteSocial struct {
	AuthorID           string   `json:"author_id,omitempty"`
	AuthorName         string   `json:"author_name,omitempty"`
	AuthorHandle       string   `json:"author_handle,omitempty"`
	AuthorAvatar       string   `json:"author_avatar,omitempty"`
	AuthorVerified     string   `json:"author_verified,omitempty"`
	AuthorAvatarSquare bool     `json:"author_avatar_square,omitempty"`
	TimeText           string   `json:"time_text,omitempty"`
	Location           string   `json:"location,omitempty"`
	Tags               []string `json:"tags,omitempty"`
	Likes              int64    `json:"likes,omitempty"`
	Collects           int64    `json:"collects,omitempty"`
	Comments           int64    `json:"comments,omitempty"`
	Shares             int64    `json:"shares,omitempty"`
	Views              int64    `json:"views,omitempty"`
	Liked              bool     `json:"liked,omitempty"`
	Collected          bool     `json:"collected,omitempty"`
	Reposted           bool     `json:"reposted,omitempty"`
	Following          bool     `json:"following,omitempty"`
	AuthorToken        string   `json:"author_token,omitempty"`
	// AtUsers are the people the text mentions as "@name".
	AtUsers []NoteUser `json:"at_users,omitempty"`
}

// NoteUser is someone a note or comment names: its author or an @mention;
// Token is what opening their page asks for on the site.
type NoteUser struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Token string `json:"token,omitempty"`
}

// UserList is the BrowseQuery list filter of u's notes, their page.
func UserList(u NoteUser) string { return "user:" + u.ID + ":" + u.Token }

// UserProfile heads someone's page: who they are and their counts.
type UserProfile struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Avatar          string           `json:"avatar,omitempty"`
	Banner          string           `json:"banner,omitempty"`
	RedID           string           `json:"red_id,omitempty"`
	Verified        string           `json:"verified,omitempty"`
	AvatarSquare    bool             `json:"avatar_square,omitempty"`
	Location        string           `json:"location,omitempty"`
	Desc            string           `json:"desc,omitempty"`
	BioTranslation  *PostTranslation `json:"bio_translation,omitempty"`
	BioTranslatable bool             `json:"bio_translatable,omitempty"`
	Follows         int64            `json:"follows,omitempty"`
	Fans            int64            `json:"fans,omitempty"`
	Liked           int64            `json:"liked,omitempty"`
	Posts           int64            `json:"posts,omitempty"`
	Following       bool             `json:"following,omitempty"`
}

// Profiler is optionally implemented by plugin runtimes with people's pages
// (plugin hook userProfile); their notes are BrowseCatalog's UserList.
type Profiler interface {
	UserProfile(ctx context.Context, userID string) (UserProfile, error)
}

// Translator is optionally implemented by plugin runtimes that can fetch
// an on-demand native translation for a post, comment, or user profile
// ("profile:<id>") when an inline auto-translation was not pre-attached.
type Translator interface {
	Translate(ctx context.Context, targetID, destLang string) (PostTranslation, error)
}

// Interaction actions for Interactor.Interact.
const (
	InteractLike    = "like"
	InteractCollect = "collect"
	InteractFollow  = "follow"
	InteractRepost  = "repost"
	InteractWatched = "watched"
)

// Emojier is optionally implemented by plugin runtimes whose texts carry
// the site's emoji names, as "[微笑R]" on xiaohongshu.com: Emojis maps each
// name to its picture (plugin hook emojis).
type Emojier interface {
	Emojis(ctx context.Context) (map[string]string, error)
}

// Interactor is optionally implemented by plugin runtimes that like and
// collect a work and follow its author (manifest capability "interact");
// on false undoes it.
type Interactor interface {
	Interact(ctx context.Context, workID, action string, on bool) error
}

// CollectionBoard is a user's named collection folder (e.g. a Xiaohongshu
// 收藏夹) that a work can be saved into when collecting (#1270).
type CollectionBoard struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Count   int    `json:"count,omitempty"`
	Private bool   `json:"private,omitempty"`
}

// CollectionBoarder is optionally implemented by plugin runtimes whose
// signed-in account has custom collection boards (plugin hooks
// collectionBoards and collectToBoard).
type CollectionBoarder interface {
	CollectionBoards(ctx context.Context) ([]CollectionBoard, error)
	CollectToBoard(ctx context.Context, workID, boardID string) error
}

type EpisodeItem struct {
	ID              string  `json:"id"`
	Number          int     `json:"number"`
	Track           string  `json:"track,omitempty"`
	Key             string  `json:"key,omitempty"`
	Title           string  `json:"title"`
	Token           string  `json:"token"`
	PlaybackCount   int     `json:"playback_count,omitempty"`
	DurationSec     float64 `json:"duration_sec,omitempty"`
	PositionSec     float64 `json:"position_sec,omitempty"`
	ProgressPercent float64 `json:"progress_percent,omitempty"`
	Watched         bool    `json:"watched,omitempty"`
}

type EpisodePage struct {
	Episodes   []EpisodeItem `json:"episodes"`
	Offset     int           `json:"offset"`
	Limit      int           `json:"limit"`
	TotalCount int           `json:"total_count"`
	HasMore    bool          `json:"has_more"`
}

type SubtitleTrack struct {
	ID      string            `json:"id"`
	Label   string            `json:"label"`
	Lang    string            `json:"lang,omitempty"`
	Format  string            `json:"format,omitempty"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Default bool              `json:"default,omitempty"`
	Forced  bool              `json:"forced,omitempty"`
}

type AudioTrack struct {
	ID        string `json:"id"`
	Index     int    `json:"index,omitempty"`
	Label     string `json:"label"`
	Lang      string `json:"lang,omitempty"`
	Codec     string `json:"codec,omitempty"`
	Channels  int    `json:"channels,omitempty"`
	StreamURL string `json:"stream_url,omitempty"`
	Default   bool   `json:"default,omitempty"`
}

type LineOption struct {
	ID               string          `json:"id"`
	ProviderID       string          `json:"provider_id"`
	Label            string          `json:"label"`
	URL              string          `json:"url"`
	URLKind          string          `json:"url_kind"`
	BackupURLs       []string        `json:"backup_urls,omitempty"`
	ResolveRequired  bool            `json:"resolve_required,omitempty"`
	PreferenceWeight int             `json:"preference_weight,omitempty"`
	Quality          string          `json:"quality,omitempty"`
	MediaSourceID    string          `json:"media_source_id,omitempty"`
	PlaySessionID    string          `json:"play_session_id,omitempty"`
	Subtitles        []SubtitleTrack `json:"subtitles,omitempty"`
	AudioTracks      []AudioTrack    `json:"audio_tracks,omitempty"`
	PreviewSprites   *PreviewSprites `json:"preview_sprites,omitempty"`
	Storyboard       *PreviewSprites `json:"storyboard,omitempty"`
	Thumbnails       *PreviewSprites `json:"thumbnails,omitempty"`
}

type EpisodeResolve struct {
	EpisodeID        string       `json:"episode_id"`
	EpisodeToken     string       `json:"episode_token"`
	DisplayName      string       `json:"display_name,omitempty"`
	EpisodeNumber    int          `json:"episode_number,omitempty"`
	PrevEpisodeToken string       `json:"prev_episode_token,omitempty"`
	NextEpisodeToken string       `json:"next_episode_token,omitempty"`
	Lines            []LineOption `json:"lines"`
}

type ResolvedStream struct {
	StreamURL           string            `json:"stream_url"`
	URLKind             string            `json:"url_kind"`
	IsLive              bool              `json:"is_live,omitempty"`
	ProviderID          string            `json:"provider_id,omitempty"`
	Label               string            `json:"label,omitempty"`
	Headers             map[string]string `json:"headers,omitempty"`
	SniffContainerMagic bool              `json:"sniff_container_magic,omitempty"`
	EpisodeID           string            `json:"episode_id,omitempty"`
	EpisodeToken        string            `json:"episode_token,omitempty"`
	DisplayName         string            `json:"display_name,omitempty"`
	NextEpisodeToken    string            `json:"next_episode_token,omitempty"`
	Lines               []LineOption      `json:"lines,omitempty"`
	Subtitles           []SubtitleTrack   `json:"subtitles,omitempty"`
	AudioTracks         []AudioTrack      `json:"audio_tracks,omitempty"`
	ResumePositionSec   float64           `json:"resume_position_sec,omitempty"`
	DurationSec         float64           `json:"duration_sec,omitempty"`
	PlaySessionID       string            `json:"play_session_id,omitempty"`
	MediaSourceID       string            `json:"media_source_id,omitempty"`
	PreviewSprites      *PreviewSprites   `json:"preview_sprites,omitempty"`
	Storyboard          *PreviewSprites   `json:"storyboard,omitempty"`
	Thumbnails          *PreviewSprites   `json:"thumbnails,omitempty"`
}

const (
	PlayEventStart    = "start"
	PlayEventProgress = "progress"
	PlayEventPause    = "pause"
	PlayEventStop     = "stop"
)

// PlayProgressEvent reports a playback lifecycle or position update to a
// plugin runtime that syncs watch progress with a remote media server.
type PlayProgressEvent struct {
	Event         string  `json:"event"`
	WorkID        string  `json:"work_id,omitempty"`
	EpisodeID     string  `json:"episode_id,omitempty"`
	EpisodeToken  string  `json:"episode_token,omitempty"`
	PositionSec   float64 `json:"position_sec,omitempty"`
	DurationSec   float64 `json:"duration_sec,omitempty"`
	Paused        bool    `json:"paused,omitempty"`
	PlaySessionID string  `json:"play_session_id,omitempty"`
	MediaSourceID string  `json:"media_source_id,omitempty"`
}

// PlayProgressReporter is optionally implemented by plugin runtimes that
// receive playback lifecycle and position updates (plugin hook
// reportPlayProgress, manifest capability "play_progress").
type PlayProgressReporter interface {
	ReportPlayProgress(ctx context.Context, ev PlayProgressEvent) error
}

// IsLiveURLKind reports whether urlKind identifies a continuous live stream.
func IsLiveURLKind(urlKind string) bool {
	switch strings.ToLower(strings.TrimSpace(urlKind)) {
	case "live", "live_audio", "live_hls", "audio_live":
		return true
	default:
		return false
	}
}

// IsAudioURLKind reports whether urlKind identifies a pure-audio stream.
func IsAudioURLKind(urlKind string) bool {
	switch strings.ToLower(strings.TrimSpace(urlKind)) {
	case "live_audio", "audio_live", "audio", "mp3", "aac", "m4a", "ogg", "flac":
		return true
	default:
		return false
	}
}

func (r ResolvedStream) IsLiveStream() bool {
	return r.IsLive || IsLiveURLKind(r.URLKind)
}

func (r ResolvedStream) IsAudioOnly() bool {
	return IsAudioURLKind(r.URLKind)
}

func (l LineOption) IsLiveStream() bool {
	return IsLiveURLKind(l.URLKind)
}

func (l LineOption) IsAudioOnly() bool {
	return IsAudioURLKind(l.URLKind)
}

type DanmakuItem struct {
	TimeMs float64 `json:"time_ms"`
	Text   string  `json:"text"`
	Color  uint32  `json:"color"`
	Mode   int     `json:"mode"`
}

type AISearchResult struct {
	Answer string        `json:"answer"`
	Cards  []CatalogCard `json:"cards"`
}

type AuthInfo struct {
	SignedIn  bool   `json:"signed_in"`
	IsGuest   bool   `json:"is_guest,omitempty"`
	UserID    string `json:"user_id,omitempty"`
	Nickname  string `json:"nickname,omitempty"`
	Avatar    string `json:"avatar,omitempty"`
	QuotaUsed int64  `json:"quota_used,omitempty"`
	QuotaMax  int64  `json:"quota_max,omitempty"`
}

type HistoryEntry struct {
	VariantID    string    `json:"variant_id"`
	Title        string    `json:"title"`
	PosterURL    string    `json:"poster_url,omitempty"`
	ContentKind  string    `json:"content_kind,omitempty"`
	Remarks      string    `json:"remarks,omitempty"`
	EpisodeID    string    `json:"episode_id,omitempty"`
	EpisodeToken string    `json:"episode_token,omitempty"`
	EpisodeNum   int       `json:"episode_num,omitempty"`
	EpisodeTitle string    `json:"episode_title,omitempty"`
	ProviderID   string    `json:"provider_id,omitempty"`
	PositionSec  float64   `json:"position_sec"`
	DurationSec  float64   `json:"duration_sec"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Instance is one loaded plugin runtime ready to answer platform requests.
type Instance interface {
	ID() string
	Manifest() Manifest
	History() *HistoryStore
	Reconfigure(cfg RuntimeConfig) error
	Channels(ctx context.Context) ([]ChannelSpec, error)
	HomeFeed(ctx context.Context, cursor string) (HomeFeed, error)
	BrowseCatalog(ctx context.Context, q BrowseQuery) (BrowsePage, error)
	Suggest(ctx context.Context, prefix string) ([]Suggestion, error)
	ShortDramaFeed(ctx context.Context, sort, cursor string, limit int) (ShortDramaFeed, error)
	WatchCalendar(ctx context.Context, kind string) ([]CalendarDay, error)
	Detail(ctx context.Context, variantID string) (WorkDetail, error)
	Episodes(ctx context.Context, variantID string, offset, limit int) (EpisodePage, error)
	AllEpisodes(ctx context.Context, variantID string) ([]EpisodeItem, error)
	ResolveEpisode(ctx context.Context, episodeToken string) (EpisodeResolve, error)
	ResolveLine(ctx context.Context, ticket string) (LineOption, error)
	ResolvePlayable(ctx context.Context, episodeToken, preferredProviderID string) (ResolvedStream, error)
	Danmaku(ctx context.Context, episodeID string) ([]DanmakuItem, error)
	AISearch(ctx context.Context, prompt string, onDelta func(text string)) (AISearchResult, error)
	AuthStatus(ctx context.Context) (AuthInfo, error)
	ImportCookie(raw string) error
	Logout(ctx context.Context) error
	MediaClient() *http.Client
	Close() error
}

// DanmakuStreamer is optionally implemented by Instance runtimes that emit
// progressive danmaku batches (such as window 0 before remaining windows).
type DanmakuStreamer interface {
	DanmakuStream(ctx context.Context, episodeID string, onBatch func([]DanmakuItem)) ([]DanmakuItem, error)
}

// CommentItem is one comment row as returned by the plugin's comments hook.
type CommentItem struct {
	ID                 string   `json:"id"`
	Author             string   `json:"author"`
	AuthorHandle       string   `json:"author_handle,omitempty"`
	AuthorVerified     string   `json:"author_verified,omitempty"`
	AuthorAvatarSquare bool     `json:"author_avatar_square,omitempty"`
	Avatar             string   `json:"avatar,omitempty"`
	Text               string   `json:"text"`
	TimeText           string   `json:"time_text,omitempty"`
	Location           string   `json:"location,omitempty"`
	LikeCount          int64    `json:"like_count,omitempty"`
	Liked              bool     `json:"liked,omitempty"`
	ReplyCount         int64    `json:"reply_count,omitempty"`
	Pinned             bool     `json:"pinned,omitempty"`
	IsAuthor           bool     `json:"is_author,omitempty"`
	Images             []string `json:"images,omitempty"`
	// AuthorID and AuthorToken open the author's page; AtUsers are the
	// people the text mentions.
	AuthorID     string           `json:"author_id,omitempty"`
	AuthorToken  string           `json:"author_token,omitempty"`
	AtUsers      []NoteUser       `json:"at_users,omitempty"`
	Translation  *PostTranslation `json:"translation,omitempty"`
	Translatable bool             `json:"translatable,omitempty"`
	// Replies are the first replies the site lists under the comment, as
	// xiaohongshu.com shows them without a press; ReplyCursor and
	// ReplyHasMore go on from there (Commenter with this comment's id).
	Replies      []CommentReplyItem `json:"replies,omitempty"`
	ReplyCursor  string             `json:"reply_cursor,omitempty"`
	ReplyHasMore bool               `json:"reply_has_more,omitempty"`
}

// CommentReplyItem is one expanded sub-comment of a root comment.
type CommentReplyItem struct {
	CommentItem
	ReplyTo string `json:"reply_to,omitempty"`
}

// CommentsPage is one page of root comments plus already-expanded reply
// previews. ReplyCursor/ReplyHasMore continue expansion of the root comment
// named by RootID.
type CommentsPage struct {
	Comments     []CommentItem      `json:"comments"`
	Cursor       string             `json:"cursor,omitempty"`
	HasMore      bool               `json:"has_more,omitempty"`
	RootID       string             `json:"root_id,omitempty"`
	Replies      []CommentReplyItem `json:"replies,omitempty"`
	ReplyCursor  string             `json:"reply_cursor,omitempty"`
	ReplyHasMore bool               `json:"reply_has_more,omitempty"`
}

// CommentPostInput is one comment or reply submitted to the plugin.
type CommentPostInput struct {
	WorkID          string `json:"work_id"`
	Text            string `json:"text"`
	TargetCommentID string `json:"target_comment_id,omitempty"`
}

// Commenter is optionally implemented by plugin runtimes that serve comments
// (manifest capability "comments").
type Commenter interface {
	Comments(ctx context.Context, workID, cursor, rootCommentID, replyCursor string) (CommentsPage, error)
}

// CommentPoster is optionally implemented by plugin runtimes that can publish
// comments (manifest capability "comment_post").
type CommentPoster interface {
	PostComment(ctx context.Context, in CommentPostInput) (CommentItem, error)
}

// QRSessionStart is one QR login ticket created by the plugin.
type QRSessionStart struct {
	SessionID       string `json:"session_id"`
	QRURL           string `json:"qr_url"`
	ExpiresInSec    int    `json:"expires_in_sec"`
	PollIntervalSec int    `json:"poll_interval_sec,omitempty"`
	Hint            string `json:"hint,omitempty"`
}

// QRSessionPoll is the poll result; Status is waiting/scanned/confirmed/
// expired/failed (same vocabulary as the desktop QR auth endpoints).
type QRSessionPoll struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	Account string `json:"account,omitempty"`
}

// QRAuthenticator is optionally implemented by plugin runtimes that can drive
// a native QR-code login (manifest capability "qr_login").
type QRAuthenticator interface {
	QRSessionStart(ctx context.Context) (QRSessionStart, error)
	QRSessionPoll(ctx context.Context, sessionID string) (QRSessionPoll, error)
}

// ChapterContent is one text chapter as plain paragraphs (manifest capability
// "reader"). ItemID/PrevID/NextID are the plugin's opaque episode identifiers.
type ChapterContent struct {
	BookID     string   `json:"book_id"`
	ItemID     string   `json:"item_id"`
	Title      string   `json:"title"`
	Paragraphs []string `json:"paragraphs,omitempty"`
	Locked     bool     `json:"locked,omitempty"`
	Notice     string   `json:"notice,omitempty"`
	Index      int      `json:"index"`
	Total      int      `json:"total"`
	PrevID     string   `json:"prev_id,omitempty"`
	NextID     string   `json:"next_id,omitempty"`
	// Paragraph is the plugin's resume position for this chapter (0 for none),
	// mirroring core.ReadChapter.Paragraph so the desktop reader can restore it.
	Paragraph int `json:"paragraph,omitempty"`
	// ProgressAt is when that record was last written, from any device
	// (Unix milliseconds; 0 when the plugin keeps no record or does not say).
	ProgressAt int64 `json:"progress_at,omitempty"`
	// Images are the chapter's pictures, each standing in an empty paragraph
	// or, Inline, at a U+FFFC in a paragraph's text.
	Images []ChapterImage `json:"images,omitempty"`
}

// ChapterImage is a picture in a chapter: Paragraphs[Index] is the empty
// paragraph it takes, Ratio its height over its width (0 when unknown).
type ChapterImage struct {
	Index int     `json:"index"`
	URL   string  `json:"url"`
	Ratio float64 `json:"ratio,omitempty"`
	// Inline: a picture inside the paragraph's text (a rare character the
	// book has no glyph for), at its next U+FFFC rather than a paragraph of
	// its own, shown at the text's size.
	Inline bool `json:"inline,omitempty"`
}

// ChapterProgress is a reading position upload for one chapter.
type ChapterProgress struct {
	BookID    string `json:"book_id"`
	ItemID    string `json:"item_id"`
	Paragraph int    `json:"paragraph,omitempty"`
	Offset    int    `json:"offset,omitempty"`
}

// ChapterReader is optionally implemented by plugin runtimes that serve
// long-form text (manifest capability "reader").
type ChapterReader interface {
	ReadChapter(ctx context.Context, bookID, itemID string) (ChapterContent, error)
	SaveChapterProgress(ctx context.Context, p ChapterProgress) error
}

// ComicPage is one image page in a comic chapter (manifest capability "comic").
type ComicPage struct {
	Index    int    `json:"index"`
	URL      string `json:"url"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	ImageKey string `json:"image_key,omitempty"`
}

// ComicChapter is one image-page comic chapter returned by ComicReader.
type ComicChapter struct {
	BookID    string      `json:"book_id"`
	BookTitle string      `json:"book_title,omitempty"`
	ChapterID string      `json:"chapter_id"`
	Title     string      `json:"title"`
	Index     int         `json:"index"`
	Total     int         `json:"total"`
	PrevID    string      `json:"prev_id,omitempty"`
	NextID    string      `json:"next_id,omitempty"`
	PageIndex int         `json:"page_index,omitempty"`
	Pages     []ComicPage `json:"pages,omitempty"`
}

// ComicProgress is a reading position upload for one comic chapter.
type ComicProgress struct {
	BookID         string  `json:"book_id"`
	ChapterID      string  `json:"chapter_id"`
	ChapterTitle   string  `json:"chapter_title,omitempty"`
	ChapterIndex   int     `json:"chapter_index,omitempty"`
	PageIndex      int     `json:"page_index,omitempty"`
	TotalPages     int     `json:"total_pages,omitempty"`
	ScrollFraction float64 `json:"scroll_fraction,omitempty"`
}

// ComicReader is optionally implemented by plugin runtimes that serve
// image-page comic chapters (manifest capability "comic").
type ComicReader interface {
	ComicChapter(ctx context.Context, bookID, chapterID string) (ComicChapter, error)
	SaveComicProgress(ctx context.Context, p ComicProgress) error
}

// ImageFetcher is optionally implemented by plugin runtimes that fetch,
// authenticate, or descramble images directly in Go. Returning ok=false
// instructs the caller to fall back to standard HTTP image fetching.
type ImageFetcher interface {
	FetchImage(ctx context.Context, rawURL string) (data []byte, contentType string, ok bool, err error)
}

// Factory builds an Instance for a custom/mock registered plugin (used in tests
// or compiled-in Go adapters).
type Factory func(manifest Manifest, cfg RuntimeConfig, hist *HistoryStore) (Instance, error)

// Bundle packages a plugin directory for installation or Companion sync.
type Bundle struct {
	ID           string            `json:"id"`
	ManifestJSON []byte            `json:"manifestJson"`
	Files        map[string][]byte `json:"files"`
}

type VerifyStep struct {
	Name       string `json:"name"`
	OK         bool   `json:"ok"`
	DurationMs int64  `json:"durationMs"`
	Detail     string `json:"detail,omitempty"`
	Error      string `json:"error,omitempty"`
}

type VerifyReport struct {
	PluginID string       `json:"pluginId"`
	OK       bool         `json:"ok"`
	Steps    []VerifyStep `json:"steps"`
}

type RegistryOptions struct {
	PluginsDir     string
	ProfileDir     string
	ProxyURL       string
	DisableBuiltin bool
	DevDirs        []string
}
