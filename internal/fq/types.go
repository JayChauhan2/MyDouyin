// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

// Package fq implements the pure-Go backend for Fanqie Novel browsing, PUA font
// decoding, HTML sanitization, local bookshelf/cache persistence, web session
// cookie storage, optional external chapter sidecars, and declarative custom
// book sources.
package fq

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/beilunyang/openhongguo/sdk"
)

const (
	// DefaultFontID is the verified Fanqie web PUA font hash mapped by DecodePUA.
	DefaultFontID = "dc027189e0ba4cd"

	// DefaultCacheLimitMB is the default bounded disk cache size in MiB.
	DefaultCacheLimitMB = 100

	// DefaultDirectoryTTL is the cache lifetime for book directory responses.
	DefaultDirectoryTTL = 24 * time.Hour

	// DefaultQPS and DefaultBurst configure the per-host outbound rate limiter.
	DefaultQPS   = 1.5
	DefaultBurst = 2

	// BuiltinSourceID identifies the built-in Fanqie novel source.
	// An empty SourceID is normalized to BuiltinSourceID.
	BuiltinSourceID = "fanqie"

	// Source name tags recorded on responses.
	SourceWeb     = "fanqie-web"
	SourceApp     = "fanqie-app"
	SourceSidecar = "sidecar"
	SourceOHG     = "openhongguo"
	SourceCache   = "cache"

	// Chapter lock reasons.
	LockReasonWebSVIP = "web_svip_required"
	LockReasonPaid    = "paid"

	// Video content types matching ByteDance's VideoContentType.
	VideoContentShortSeries     = 1
	VideoContentShortPlay       = 7
	VideoContentPUGC            = 1001
	VideoContentUnrealShortPlay = 1002
	VideoContentAlbum           = 1003
	VideoContentMotionComic     = 1004
	VideoContentUnrealComic     = 1007

	defaultWebBaseURL    = "https://fanqienovel.com"
	defaultSearchBaseURL = "https://novel.snssdk.com"
	defaultUserAgent     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	maxPageBytes    = 16 << 20
	maxChapterBytes = 2 << 20
	maxFontBytes    = 2 << 20
	maxSourceBytes  = 4 << 20
)

var (
	ErrInvalidID            = errors.New("fq: invalid identifier")
	ErrInvalidURL           = errors.New("fq: invalid url")
	ErrSSRFBlocked          = errors.New("fq: address blocked by safety policy")
	ErrNotFound             = errors.New("fq: not found")
	ErrInvalidCookie        = errors.New("fq: invalid cookie")
	ErrSecretNotFound       = errors.New("fq: secret not found")
	ErrSidecarDisabled      = errors.New("fq: sidecar disabled")
	ErrDecompressionLimit   = errors.New("fq: decompressed font exceeds limit")
	ErrInvalidWOFF          = errors.New("fq: invalid WOFF font data")
	ErrFontUnmapped         = errors.New("fq: PUA font hash is not mapped")
	ErrInvalidSource        = errors.New("fq: invalid book source rule")
	ErrPayloadTooLarge      = errors.New("fq: response body exceeds limit")
	ErrNotShelfBackup       = errors.New("fq: not a shelf backup")
	ErrSessionExpired       = errors.New("fq: web session expired or invalid")
	ErrAuthRequired         = errors.New("fq: authentication required")
	ErrUnavailable          = errors.New("fq: upstream unavailable")
	ErrReportCooling        = errors.New("fq: cloud progress report cooling down")
	ErrToneNotFound         = errors.New("fq: audio tone not available for this book")
	ErrNoChapterAudio       = errors.New("fq: chapter has no prebuilt audio for this tone")
	ErrNoAudioTimePoint     = errors.New("fq: no audio timepoint data")
	ErrNoAudioProduct       = errors.New("fq: book has no official audio product")
	ErrStreamTTSAccountGate = errors.New("fq: stream tts requires signed-in account")
)

// Config configures Service. Call DefaultConfig(dir) to start with defaults
// (100 MiB cache, 1.5 QPS / burst 2, 24h directory TTL).
type Config struct {
	// Dir holds fanqie-shelf.json, fanqie-sources.json, fanqie-ohg-device.json,
	// and cache/. When empty, persistence runs in memory only and disk cache is
	// disabled.
	Dir string

	// CacheLimitMB sets the bounded LRU disk cache size in MiB.
	// Use DefaultConfig(dir) for the 100 MiB default; 0 disables disk cache.
	CacheLimitMB int

	// DirectoryTTL controls cached directory freshness (default 24h when <= 0).
	DirectoryTTL time.Duration

	// QPS and Burst set per-host outbound rate limits (defaults 1.5 and 2 when <= 0).
	QPS   float64
	Burst int

	// ProxyFunc overrides HTTP proxy selection for built-in Fanqie requests.
	// When nil, netproxy.NewTransport uses http.ProxyFromEnvironment.
	ProxyFunc func(*http.Request) (*url.URL, error)

	// Secrets stores the Fanqie web session cookie payload. Defaults to an
	// in-memory store when nil.
	Secrets SecretStore

	// Sidecar configures an optional external HTTP chapter resolver.
	Sidecar SidecarConfig

	// UserAgent overrides the HTTP User-Agent sent to Fanqie web endpoints.
	UserAgent string

	// Optional endpoint and runtime overrides (primarily for testing).
	WebBaseURL            string
	SearchBaseURL         string
	DisableOHG            bool
	OHGTransport          sdk.Transport
	OHGAPIOrigin          string
	OHGRegisterOrigin     string
	OHGDistributionOrigin string
	HTTPClient            *http.Client
	Now                   func() time.Time

	// DisableAppChannel turns off the anonymous fanqie-app chapter channel
	// (chapter reads fall back to the locked-prone web pages).
	DisableAppChannel bool
	// AppAPIOrigin, AppRegisterOrigin, and CommentAPIOrigin override the app API hosts, for tests.
	AppAPIOrigin      string
	AppRegisterOrigin string
	CommentAPIOrigin  string
}

// DefaultConfig returns a Config populated with recommended production defaults.
func DefaultConfig(dir string) Config {
	return Config{
		Dir:          dir,
		CacheLimitMB: DefaultCacheLimitMB,
		DirectoryTTL: DefaultDirectoryTTL,
		QPS:          DefaultQPS,
		Burst:        DefaultBurst,
		UserAgent:    defaultUserAgent,
	}
}

func normalizeSourceID(sourceID string) string {
	s := strings.TrimSpace(sourceID)
	if s == "" {
		return BuiltinSourceID
	}
	return s
}

func isBuiltinSource(sourceID string) bool {
	return normalizeSourceID(sourceID) == BuiltinSourceID
}

// BookSummary describes a novel card across search, discover, ranks, and categories.
type BookSummary struct {
	BookID         string    `json:"book_id"`
	SourceID       string    `json:"source_id,omitempty"`
	Title          string    `json:"title"`
	Author         string    `json:"author,omitempty"`
	Abstract       string    `json:"abstract,omitempty"`
	Category       string    `json:"category,omitempty"`
	CreationStatus string    `json:"creation_status,omitempty"`
	Genre          string    `json:"genre,omitempty"`
	CoverURL       string    `json:"cover_url,omitempty"`
	CoverExpiresAt time.Time `json:"cover_expires_at,omitempty"`
	Score          string    `json:"score,omitempty"`
	WordCount      int64     `json:"word_count,omitempty"`
	ReadCount      string    `json:"read_count,omitempty"`
	ShelfCount     string    `json:"shelf_count,omitempty"`
	ChapterCount   int       `json:"chapter_count,omitempty"`
	PageURL        string    `json:"page_url,omitempty"`
	FontUnmapped   bool      `json:"font_unmapped,omitempty"`
	RawFontURL     string    `json:"raw_font_url,omitempty"`
}

// SearchResult is a paginated list of novel summaries.
type SearchResult struct {
	Items      []BookSummary `json:"items"`
	Offset     int           `json:"offset,omitempty"`
	Cursor     string        `json:"cursor,omitempty"`
	HasMore    bool          `json:"has_more"`
	SourceName string        `json:"source_name,omitempty"`
}

// BookDetail extends BookSummary with SSR book page metadata and chapter list.
type BookDetail struct {
	BookSummary
	ScoreCount       int64         `json:"score_count,omitempty"`
	CategoryV2       string        `json:"category_v2,omitempty"`
	Status           string        `json:"status,omitempty"`
	LastChapterID    string        `json:"last_chapter_id,omitempty"`
	LastChapterTitle string        `json:"last_chapter_title,omitempty"`
	LastPublishTime  string        `json:"last_publish_time,omitempty"`
	VolumeNames      []string      `json:"volume_names,omitempty"`
	Volumes          []Volume      `json:"volumes,omitempty"`
	Chapters         []ChapterMeta `json:"chapters,omitempty"`
	SourceName       string        `json:"source_name,omitempty"`
}

// Volume groups chapters under a named volume.
type Volume struct {
	Name     string        `json:"name"`
	Chapters []ChapterMeta `json:"chapters"`
}

// ChapterMeta describes a single entry in a book's table of contents.
type ChapterMeta struct {
	ItemID          string `json:"item_id"`
	BookID          string `json:"book_id,omitempty"`
	SourceID        string `json:"source_id,omitempty"`
	Title           string `json:"title"`
	VolumeName      string `json:"volume_name,omitempty"`
	Order           int    `json:"order,omitempty"`
	RealOrder       int    `json:"real_order,omitempty"`
	NeedPay         int    `json:"need_pay,omitempty"`
	Locked          bool   `json:"locked,omitempty"`
	LockReason      string `json:"lock_reason,omitempty"`
	PaidPublication bool   `json:"paid_publication,omitempty"`
	PaidStory       bool   `json:"paid_story,omitempty"`
	FirstPassTime   string `json:"first_pass_time,omitempty"`
	URL             string `json:"url,omitempty"`
}

// Directory holds the parsed table of contents for a book.
type Directory struct {
	BookID         string        `json:"book_id"`
	SourceID       string        `json:"source_id,omitempty"`
	CreationStatus string        `json:"creation_status,omitempty"`
	AllItemIDs     []string      `json:"all_item_ids,omitempty"`
	VolumeNames    []string      `json:"volume_names,omitempty"`
	Volumes        []Volume      `json:"volumes,omitempty"`
	Chapters       []ChapterMeta `json:"chapters"`
	FetchedAt      time.Time     `json:"fetched_at,omitempty"`
	Cached         bool          `json:"cached,omitempty"`
	SourceName     string        `json:"source_name,omitempty"`
}

// ChapterContent holds sanitized plain-text paragraphs for a single chapter.
// Raw HTML never leaves internal/fq.
type ChapterContent struct {
	BookID           string   `json:"book_id"`
	ItemID           string   `json:"item_id"`
	SourceID         string   `json:"source_id,omitempty"`
	Title            string   `json:"title"`
	BookName         string   `json:"book_name,omitempty"`
	Author           string   `json:"author,omitempty"`
	Order            int      `json:"order,omitempty"`
	RealOrder        int      `json:"real_order,omitempty"`
	PrevItemID       string   `json:"prev_item_id,omitempty"`
	NextItemID       string   `json:"next_item_id,omitempty"`
	Paragraphs       []string `json:"paragraphs"`
	ParagraphIndices []int    `json:"paragraph_indices,omitempty"`
	// Images are pictures standing in empty paragraphs, by paragraph index.
	// InlineImages are pictures inside a paragraph's text (rare characters a
	// book has no glyph for), one for each U+FFFC in it, in order.
	InlineImages    map[int][]ChapterImage `json:"inline_images,omitempty"`
	Images          map[int]ChapterImage   `json:"images,omitempty"`
	Locked          bool                   `json:"locked,omitempty"`
	NeedPay         int                    `json:"need_pay,omitempty"`
	PaidPublication bool                   `json:"paid_publication,omitempty"`
	PaidStory       bool                   `json:"paid_story,omitempty"`
	LockReason      string                 `json:"lock_reason,omitempty"`
	FontID          string                 `json:"font_id,omitempty"`
	FontUnmapped    bool                   `json:"font_unmapped,omitempty"`
	RawFontURL      string                 `json:"raw_font_url,omitempty"`
	SourceName      string                 `json:"source_name,omitempty"`
	// Format is chapterFormat as the app channel read it; one cached by an
	// older reader is read again.
	Format    int       `json:"format,omitempty"`
	Cached    bool      `json:"cached,omitempty"`
	FetchedAt time.Time `json:"fetched_at,omitempty"`
}

// chapterFormat is what the app channel reads of a chapter: 1 keeps its
// pictures (#1218).
const chapterFormat = 1

// ChapterImage is a picture in a chapter; Ratio is its height over its
// width, 0 when the source does not say.
type ChapterImage struct {
	URL   string  `json:"url"`
	Ratio float64 `json:"ratio,omitempty"`
}

// RankBoard is a single ranked or curated book list.
type RankBoard struct {
	ID           string        `json:"id,omitempty"`
	Name         string        `json:"name"`
	Items        []BookSummary `json:"items"`
	HasMore      bool          `json:"has_more,omitempty"`
	NextOffset   int           `json:"next_offset,omitempty"`
	FontUnmapped bool          `json:"font_unmapped,omitempty"`
	RawFontURL   string        `json:"raw_font_url,omitempty"`
	SourceName   string        `json:"source_name,omitempty"`
}

// RankCategory identifies a ranking tab or channel.
type RankCategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type int    `json:"type,omitempty"`
	Size int    `json:"size,omitempty"`
}

// RanksResult aggregates rank boards and categories.
type RanksResult struct {
	Boards       []RankBoard    `json:"boards"`
	Categories   []RankCategory `json:"categories,omitempty"`
	FontUnmapped bool           `json:"font_unmapped,omitempty"`
	RawFontURL   string         `json:"raw_font_url,omitempty"`
	SourceName   string         `json:"source_name,omitempty"`
}

// FilterOption is a selectable label/value pair on a category landing page.
type FilterOption struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// FilterGroup is a filter dimension on a category landing page.
type FilterGroup struct {
	Key     string         `json:"key"`
	Options []FilterOption `json:"options"`
}

// CategoryPage describes a novel category directory and its book rows.
type CategoryPage struct {
	CategoryID   string         `json:"category_id,omitempty"`
	CategoryName string         `json:"category_name,omitempty"`
	Description  string         `json:"description,omitempty"`
	Tabs         []FilterOption `json:"tabs,omitempty"`
	DefaultTab   int            `json:"default_tab,omitempty"`
	Filters      []FilterGroup  `json:"filters,omitempty"`
	Items        []BookSummary  `json:"items"`
	HasMore      bool           `json:"has_more"`
	NextOffset   int            `json:"next_offset,omitempty"`
	SourceName   string         `json:"source_name,omitempty"`
}

// CloudProgress records the latest reading position fetched from Fanqie's cloud history.
type CloudProgress struct {
	BookID         string    `json:"book_id,omitempty"`
	ItemID         string    `json:"item_id,omitempty"`
	ChapterTitle   string    `json:"chapter_title,omitempty"`
	ChapterOrder   int       `json:"chapter_order,omitempty"`
	ProgressRate   float64   `json:"progress_rate,omitempty"`
	ParagraphIndex int       `json:"paragraph_index,omitempty"`
	UpdatedAt      time.Time `json:"updated_at,omitempty"`
}

// CloudProgressUpload carries one local reading position to report to Fanqie cloud APIs.
type CloudProgressUpload struct {
	SourceID       string
	BookID         string
	BookTitle      string
	CoverURL       string
	ItemID         string
	ChapterTitle   string
	ChapterOrder   int
	ChapterTotal   int
	ProgressRate   float64
	ParagraphIndex int
	ReadAt         time.Time
}

// ShelfItem tracks bookshelf membership and reading progress for one book.
type ShelfItem struct {
	BookID         string         `json:"book_id"`
	SourceID       string         `json:"source_id,omitempty"`
	Title          string         `json:"title"`
	Author         string         `json:"author,omitempty"`
	CoverURL       string         `json:"cover_url,omitempty"`
	Category       string         `json:"category,omitempty"`
	Score          string         `json:"score,omitempty"`
	ChapterTotal   int            `json:"chapter_total,omitempty"`
	LastItemID     string         `json:"last_item_id,omitempty"`
	LastTitle      string         `json:"last_title,omitempty"`
	LastOrder      int            `json:"last_order,omitempty"`
	ParagraphIndex int            `json:"paragraph_index,omitempty"`
	ScrollOffset   float64        `json:"scroll_offset,omitempty"`
	InShelf        bool           `json:"in_shelf"`
	AddedAt        time.Time      `json:"added_at,omitempty"`
	UpdatedAt      time.Time      `json:"updated_at,omitempty"`
	LastReadAt     time.Time      `json:"last_read_at,omitempty"`
	LocalReadAt    time.Time      `json:"local_read_at,omitempty"`
	CloudProgress  *CloudProgress `json:"cloud_progress,omitempty"`
}

// Bookmark marks a saved paragraph inside a chapter.
type Bookmark struct {
	ID             string    `json:"id"`
	BookID         string    `json:"book_id"`
	SourceID       string    `json:"source_id,omitempty"`
	ItemID         string    `json:"item_id"`
	ChapterTitle   string    `json:"chapter_title,omitempty"`
	ParagraphIndex int       `json:"paragraph_index"`
	Snippet        string    `json:"snippet,omitempty"`
	Note           string    `json:"note,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CloudVideoFavorite tracks one video or motion-comic series synced from Fanqie's cloud shelf.
type CloudVideoFavorite struct {
	SeriesID     string    `json:"series_id"`
	Title        string    `json:"title,omitempty"`
	CoverURL     string    `json:"cover_url,omitempty"`
	Abstract     string    `json:"abstract,omitempty"`
	EpisodeCount int       `json:"episode_count,omitempty"`
	ContentType  int       `json:"content_type,omitempty"`
	BookType     int       `json:"book_type,omitempty"`
	CollectedAt  time.Time `json:"collected_at,omitempty"`
	UpdatedAt    time.Time `json:"updated_at,omitempty"`
}

// IsComic reports whether the favorite is a motion comic or unreal comic series.
func (v CloudVideoFavorite) IsComic() bool {
	return v.ContentType == VideoContentMotionComic || v.ContentType == VideoContentUnrealComic
}

// ShelfExport is the versioned JSON envelope for bookshelf backup/restore.
type ShelfExport struct {
	Version        int                  `json:"version"`
	ExportedAt     time.Time            `json:"exported_at"`
	Items          []ShelfItem          `json:"items"`
	Bookmarks      []Bookmark           `json:"bookmarks,omitempty"`
	VideoFavorites []CloudVideoFavorite `json:"video_favorites,omitempty"`
}

// CachedSearchHit represents a single paragraph match inside cached chapters.
type CachedSearchHit struct {
	BookID         string `json:"book_id"`
	ItemID         string `json:"item_id"`
	ChapterTitle   string `json:"chapter_title,omitempty"`
	Order          int    `json:"order,omitempty"`
	ParagraphIndex int    `json:"paragraph_index"`
	Snippet        string `json:"snippet"`
}

// CacheStats reports current disk cache occupancy.
type CacheStats struct {
	Bytes      int64 `json:"bytes"`
	Files      int   `json:"files"`
	LimitBytes int64 `json:"limit_bytes"`
	Enabled    bool  `json:"enabled"`
}

// AuthStatus summarizes stored Fanqie web session cookies without exposing values.
type AuthStatus struct {
	Authenticated bool      `json:"authenticated"`
	Expired       bool      `json:"expired,omitempty"`
	CookieCount   int       `json:"cookie_count"`
	CookieNames   []string  `json:"cookie_names,omitempty"`
	UserID        string    `json:"user_id,omitempty"`
	Nickname      string    `json:"nickname,omitempty"`
	AvatarURL     string    `json:"avatar_url,omitempty"`
	IsVIP         bool      `json:"is_vip,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
	VerifiedAt    time.Time `json:"verified_at,omitempty"`
}

// SidecarConfig configures an optional external HTTP chapter resolver.
type SidecarConfig struct {
	BaseURL     string `json:"base_url,omitempty"`
	Token       string `json:"token,omitempty"`
	AllowRemote bool   `json:"allow_remote,omitempty"`
	ChapterPath string `json:"chapter_path,omitempty"`
	HealthPath  string `json:"health_path,omitempty"`
	TimeoutSec  int    `json:"timeout_sec,omitempty"`
}

// SidecarStatus reports the outcome of a sidecar health probe.
type SidecarStatus struct {
	Enabled    bool   `json:"enabled"`
	Healthy    bool   `json:"healthy"`
	BaseURL    string `json:"base_url,omitempty"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMs  int64  `json:"latency_ms,omitempty"`
	Error      string `json:"error,omitempty"`
}

const (
	// CommentSortHot sorts comments by smart hot ranking (upstream sort=1).
	CommentSortHot = 1
	// CommentSortLatest sorts comments newest-first (mapped to upstream sort=3 time_desc).
	CommentSortLatest = 2

	// BookCommentGroupType and BookCommentType identify book-level reviews (书评).
	BookCommentGroupType = 1
	BookCommentType      = 2

	// ParagraphCommentGroupType and ParagraphCommentType identify paragraph/chapter-title comments (段评 / 章评).
	ParagraphCommentGroupType = 15
	ParagraphCommentType      = 1

	// TitleParaIndex is Fanqie's idx="10000" heading index for chapter-title comments.
	TitleParaIndex = 10000
)

// CommentImage describes an image attached to a Fanqie comment or reply.
type CommentImage struct {
	URL      string `json:"url"`
	ThumbURL string `json:"thumb_url,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

// Comment represents one Fanqie book review, chapter comment, paragraph comment, or floor reply.
type Comment struct {
	ID              string         `json:"id"`
	BookID          string         `json:"book_id,omitempty"`
	GroupID         string         `json:"group_id,omitempty"`
	GroupType       int            `json:"group_type,omitempty"`
	CommentType     int            `json:"comment_type,omitempty"`
	ParaIndex       int            `json:"para_index,omitempty"`
	ParaQuote       string         `json:"para_quote,omitempty"`
	Author          string         `json:"author"`
	UserID          string         `json:"user_id,omitempty"`
	AvatarURL       string         `json:"avatar_url,omitempty"`
	IsAuthor        bool           `json:"is_author,omitempty"`
	IsVIP           bool           `json:"is_vip,omitempty"`
	UserBadge       string         `json:"user_badge,omitempty"`
	AuthorDigg      bool           `json:"author_digg,omitempty"`
	AuthorPin       bool           `json:"author_pin,omitempty"`
	Text            string         `json:"text"`
	Images          []CommentImage `json:"images,omitempty"`
	CreatedAt       time.Time      `json:"created_at,omitempty"`
	Likes           int64          `json:"likes"`
	UserDigg        bool           `json:"user_digg,omitempty"`
	ReplyCount      int64          `json:"reply_count"`
	ReplyTo         string         `json:"reply_to,omitempty"`
	Score           string         `json:"score,omitempty"`
	ScoreSuffixText string         `json:"score_suffix_text,omitempty"`
}

// CommentPage holds one paginated slice of Fanqie comments.
type CommentPage struct {
	Items      []Comment `json:"items"`
	Total      int64     `json:"total"`
	Cursor     string    `json:"cursor,omitempty"`
	HasMore    bool      `json:"has_more"`
	Score      string    `json:"score,omitempty"`
	ScoreCount int64     `json:"score_count,omitempty"`
	ParaQuote  string    `json:"para_quote,omitempty"`
}

// ReplyPage holds one paginated slice of nested floor replies (楼中楼).
type ReplyPage struct {
	Items   []Comment `json:"items"`
	Total   int64     `json:"total"`
	Cursor  string    `json:"cursor,omitempty"`
	HasMore bool      `json:"has_more"`
}

// ParagraphCommentMeta summarizes comment count and author participation on one paragraph.
type ParagraphCommentMeta struct {
	Count           int  `json:"count"`
	IsAuthorComment bool `json:"is_author_comment,omitempty"`
}

// ChapterCommentSummary holds per-paragraph and chapter-title comment counts for one chapter.
type ChapterCommentSummary struct {
	BookID     string                       `json:"book_id"`
	ItemID     string                       `json:"item_id"`
	Counts     map[int]int                  `json:"counts"`
	Paragraphs map[int]ParagraphCommentMeta `json:"paragraphs,omitempty"`
	TitleCount int                          `json:"title_count,omitempty"`
	TotalCount int                          `json:"total_count"`
}
