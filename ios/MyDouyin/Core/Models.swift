import Foundation
import UIKit

// MARK: - Media Domain Models (matching internal/core contract)

enum MediaAspect: String, Hashable, Sendable {
    case landscape = "16:9"
    case poster = "2:3"
    case portrait = "3:4"
    case vertical = "9:16"
    case square = "1:1"

    var widthToHeight: CGFloat {
        switch self {
        case .landscape: return 16.0 / 9.0
        case .poster: return 2.0 / 3.0
        case .portrait: return 3.0 / 4.0
        case .vertical: return 9.0 / 16.0
        case .square: return 1.0
        }
    }
}

enum ChannelKind: String, Hashable, Sendable {
    case shelves
    case grid
    case shortFeed
    case dramaFeed
    case live
    case books
    case audio
    case sources

    var isImmersiveSwipe: Bool {
        self == .shortFeed || self == .dramaFeed
    }
}

enum SwipeFeedKind: Sendable {
    case shortVideo
    case dramaRecommend
    /// Without a `detail` the player opens at once on the card and loads its episodes (#1148);
    /// without a `startEpisode` it starts where the series was left off.
    case dramaBinge(card: MediaCard, detail: MediaDetailData?, startEpisode: Int?)
}

struct ChannelTab: Hashable, Sendable {
    let id: String
    let title: String
    let kind: ChannelKind
}

enum ArtworkMood: String, CaseIterable, Hashable, Sendable {
    case crimsonGold
    case midnightCyan
    case obsidianEmber
    case slateCobalt
    case forestJade
    case violetNoir
    case warmOchre
    case inkPorcelain
    case coralRose
    case indigoMist

    var assetName: String {
        switch self {
        case .crimsonGold: return "art_crimson_gold"
        case .midnightCyan: return "art_midnight_cyan"
        case .obsidianEmber: return "art_obsidian_ember"
        case .slateCobalt: return "art_slate_cobalt"
        case .forestJade: return "art_forest_jade"
        case .violetNoir: return "art_violet_noir"
        case .warmOchre: return "art_warm_ochre"
        case .inkPorcelain: return "art_ink_porcelain"
        case .coralRose: return "art_coral_rose"
        case .indigoMist: return "art_indigo_mist"
        }
    }
}

struct MediaCard: Hashable, Sendable {
    let id: String
    let source: ModeID
    let title: String
    let subtitle: String
    let author: String
    let authorId: String
    let aspect: MediaAspect
    let badge: String
    let categoryTag: String
    let score: String
    let durationSec: Int
    let progressSec: Int
    let episode: Int
    let totalEpisodes: Int
    let isLive: Bool
    let isVertical: Bool
    let viewerCountText: String
    let likeCountText: String
    let commentCountText: String
    let publishedText: String
    let artworkMood: ArtworkMood
    let artworkMonogram: String
    let coverURL: URL?
    /// The core's episode reference (hub history key); 0 when the card has none.
    var ref: Int64 = 0
    /// The core's per-card extras (siteKey, series ids…), sent back on detail and play.
    var extra: [String: JSONValue] = [:]
    var authorAvatarURL: URL? = nil

    var progressFraction: CGFloat {
        guard durationSec > 0, progressSec > 0 else { return 0 }
        return min(max(CGFloat(progressSec) / CGFloat(durationSec), 0), 1)
    }

    var formattedDuration: String {
        guard durationSec > 0 else { return "" }
        let h = durationSec / 3600
        let m = (durationSec % 3600) / 60
        let s = durationSec % 60
        if h > 0 {
            return String(format: "%d:%02d:%02d", h, m, s)
        }
        return String(format: "%02d:%02d", m, s)
    }

    /// Where a tap on the card goes. Anything playable plays at once; the detail page is reached
    /// from its long-press menu, and episodes and seasons are picked inside the player.
    var destination: CardDestination {
        let kind = extra["kind"]?.stringValue
        if kind == "user" || id.hasPrefix("user:") { return .creator }
        if source.isTimelineLayout {
            return .post
        }
        if source.isFeedLayout {
            if extra["contentKind"]?.stringValue == "video" { return .player(.longPlayer) }
            return .post
        }
        // A Bilibili post or a plugin's photo note has no stream; only the detail page shows it.
        if kind == "dynamic" || id.hasPrefix("dyn:") || isGalleryNote { return .post }
        if extra["reservationOnly"]?.boolValue == true { return .upcoming }
        return .player(player)
    }

    /// The player for what the card's mode serves.
    var player: PlayerKind {
        switch source.content {
        case .shortVideo: return .shortFeed
        case .drama: return .dramaBinge
        case .reader, .feed: return extra["contentKind"]?.stringValue == "video" ? .longPlayer : .reader
        case .audio: return .audio
        case .comic: return .comic
        case .video: return .longPlayer
        }
    }

    /// The cover's width over height a waterfall lays the card out at: the plugin's measured
    /// poster shape, else the card's aspect.
    var coverRatio: CGFloat {
        let measured = extra["posterAspect"].flatMap { value -> Double? in
            if case .double(let d) = value { return d }
            return value.intValue.map(Double.init)
        } ?? 0
        return measured > 0 ? CGFloat(min(max(measured, 0.5), 2)) : aspect.widthToHeight
    }

    /// A plugin's photo note (contentKind "gallery"), read through the detail's post body.
    var isGalleryNote: Bool { extra["contentKind"]?.stringValue == "gallery" }

    /// The plugin's token for this card's author, which its author page needs.
    var authorToken: String { extra["authorToken"]?.stringValue ?? "" }

    /// The creator a user card stands for.
    var creatorId: String {
        authorId.isEmpty && id.hasPrefix("user:") ? String(id.dropFirst(5)) : authorId
    }

    /// The episode to open at when nobody picked one: the card's own (history keeps it); nil for a
    /// series the core's detail must name the resume episode of; 0 for a single video.
    var startEpisodeIndex: Int? {
        if episode > 0 { return episode - 1 }
        return totalEpisodes > 1 ? nil : 0
    }
}

/// A post as the detail page reads it: pictures and text blocks in order.
struct MediaPostBody: Hashable, Sendable {
    enum Block: Hashable, Sendable {
        /// `index` is the picture's place in `images`; `ratio` is width over height, 0 when unknown.
        case image(index: Int, ratio: Double)
        /// kind is paragraph, heading or quote.
        case text(kind: String, text: String)
    }

    let title: String
    let images: [URL]
    let blocks: [Block]

    /// A photo note: pictures first, then its text (as plugins send it), not an article with
    /// pictures between paragraphs.
    var isPhotoNote: Bool {
        guard case .image? = blocks.first else { return false }
        let firstText = blocks.firstIndex { if case .text = $0 { return true } else { return false } } ?? blocks.count
        return !blocks[firstText...].contains { if case .image = $0 { return true } else { return false } }
    }

    /// The first picture's width over height; 0 when unknown.
    var leadRatio: Double {
        if case .image(_, let ratio)? = blocks.first { return ratio }
        return 0
    }
}

/// How a list draws a card, from what its mode serves and the card's shape, so a plugin's cards
/// look like the built-in cards of the same kind.
enum CardPresentation: Equatable {
    case shortVideo, poster, landscape, liveRoom, bookRow, audioRow, feedRow

    static func of(_ source: ModeID, aspect: MediaAspect?) -> CardPresentation {
        switch source.content {
        case .shortVideo: return .shortVideo
        case .drama, .comic: return .poster
        case .reader: return .bookRow
        case .feed: return .feedRow
        case .audio: return .audioRow
        case .video:
            // 聚合直播's rooms carry a streamer and viewers; other live cards are plain channels.
            if source == .live { return .liveRoom }
            // A video community's uploads are wide; a note community (waterfall) has portrait covers.
            if aspect == .landscape || (source.group == .videoCommunity && !source.isWaterfallLayout) { return .landscape }
            return .poster
        }
    }
}

extension MediaCard {
    var presentation: CardPresentation { .of(source, aspect: aspect) }
}

enum CardDestination: Equatable {
    case player(PlayerKind)
    case creator
    case post
    /// A drama announced but not out: nothing to play yet.
    case upcoming
}

enum PlayerKind: Equatable {
    case shortFeed, dramaBinge, longPlayer, reader, audio, comic
}

enum ComicReadingMode: String, CaseIterable, Hashable, Sendable {
    case webtoon
    case pagedLTR
    case pagedRTL

    var label: String {
        switch self {
        case .webtoon: return "条漫"
        case .pagedLTR: return "左开"
        case .pagedRTL: return "右开"
        }
    }
}

struct MediaShelf: Hashable, Sendable {
    let id: String
    let title: String
    let subtitle: String
    let aspect: MediaAspect
    let items: [MediaCard]
}

struct FeedSnapshot: Hashable, Sendable {
    let mode: ModeID
    let channelId: String
    let hero: MediaCard?
    let filterChips: [String]
    let shelves: [MediaShelf]
    let gridItems: [MediaCard]
}

struct EpisodeItem: Hashable, Sendable {
    let index: Int
    let id: String
    let title: String
    let durationSec: Int
    let isCurrent: Bool
    let badge: String
}

struct MediaRoute: Hashable, Sendable {
    let id: String
    let name: String
    let qualityHint: String
    let episodes: [EpisodeItem]
}

struct SeasonItem: Hashable, Sendable {
    let seasonNumber: Int
    let label: String
    let title: String
    let episodeCount: Int
    let score: String
    let ratingCountText: String
    let heatValueText: String
    let heatLabel: String
    let collectCountText: String
    let description: String
    let mood: ArtworkMood
    let monogram: String
    let episodes: [EpisodeItem]
    /// Upstream series id when backed by the live Go core; empty for bundled sample data.
    var seriesId: String = ""
    var coverURL: URL? = nil
    var isUpcoming: Bool = false
    var statusText: String = ""
}

struct CastMember: Hashable, Sendable {
    let id: String
    let name: String
    let role: String
    let mood: ArtworkMood
    var followed: Bool
}

struct MediaDetailData: Hashable, Sendable {
    let card: MediaCard
    let seriesTitle: String
    let seriesMeta: String
    let studioName: String
    let description: String
    let year: String
    let area: String
    let tags: [String]
    let actors: [String]
    let castMembers: [CastMember]
    let seasons: [SeasonItem]
    let activeSeasonIndex: Int
    let originalNovelCard: MediaCard?
    let routes: [MediaRoute]
    let resumeRouteId: String
    let resumeEpisodeIndex: Int
    let resumePositionSec: Int
    let collected: Bool
    let followed: Bool
    let related: [MediaCard]
    let comments: [CommentItem]
    /// A post's readable body (a plugin's photo note, a Bilibili article); nil for videos.
    var postBody: MediaPostBody? = nil

    /// The card that plays `season`: this detail's own when the season is the one it describes.
    func card(for season: SeasonItem) -> MediaCard {
        guard !season.seriesId.isEmpty, season.seriesId != card.id else { return card }
        return MediaCard(
            id: season.seriesId,
            source: card.source,
            title: season.title.isEmpty ? card.title : season.title,
            subtitle: season.statusText,
            author: card.author,
            authorId: card.authorId,
            aspect: card.aspect,
            badge: season.label,
            categoryTag: card.categoryTag,
            score: season.score.isEmpty ? card.score : season.score,
            durationSec: card.durationSec,
            progressSec: 0,
            episode: 1,
            totalEpisodes: max(season.episodeCount, 1),
            isLive: false,
            isVertical: card.isVertical,
            viewerCountText: "",
            likeCountText: "",
            commentCountText: "",
            publishedText: "",
            artworkMood: season.mood,
            artworkMonogram: season.monogram,
            coverURL: season.coverURL ?? card.coverURL
        )
    }
}

struct CreatorProfile: Hashable, Sendable {
    let id: String
    let source: ModeID
    let name: String
    let handle: String
    let location: String
    let signature: String
    let followersText: String
    let likesText: String
    let worksCountText: String
    let followed: Bool
    let liveRoomCard: MediaCard?
    let artworkMood: ArtworkMood
    let works: [MediaCard]
    var followingText: String = ""
}

struct CommentReplyItem: Hashable, Sendable {
    let id: String
    let author: String
    let text: String
    let timeText: String
    var avatarURL: URL? = nil
    var avatarMood: ArtworkMood = .slateCobalt
    var replyTo: String = ""
    var location: String = ""
    var likeCount: Int = 0
    var liked: Bool = false
    var imageURLs: [URL] = []
    var segments: [CommentSegment] = []
}

/// A run of a comment's text as the site marks it up; a comment without any keeps `segments` empty
/// and is drawn from its plain `text`.
struct CommentSegment: Hashable, Sendable {
    enum Kind: String, Sendable {
        case text, emote, mention, url, search
    }

    let kind: Kind
    let text: String
    /// An emote's picture or a link's address.
    var url: URL? = nil
    /// Emote display size hint from upstream (`1` = inline face, `2` = large sticker, `0` = auto).
    var size: Int = 0
}

/// A tab of the comment emote panel. In a `isText` tab (kaomoji) the emotes have no picture.
struct EmotePackageItem: Hashable, Sendable {
    let id: String
    let title: String
    var iconURL: URL? = nil
    var isText: Bool = false
    let emotes: [EmoteItem]
}

struct EmoteItem: Hashable, Sendable {
    let text: String
    var url: URL? = nil
}

struct CommentItem: Hashable, Sendable {
    let id: String
    let author: String
    let location: String
    let text: String
    let timeText: String
    var likeCount: Int
    var liked: Bool
    let isPinned: Bool
    var replies: [CommentReplyItem]
    let avatarMood: ArtworkMood
    var avatarURL: URL? = nil
    var imageURLs: [URL] = []
    var replyCount: Int = 0
    var level: Int = 0
    var isVIP: Bool = false
    var isAuthor: Bool = false
    var replyTo: String = ""
    var score: String = ""
    var segments: [CommentSegment] = []
}

struct ReadChapterImage: Hashable, Sendable {
    let index: Int
    let url: URL
    /// Height over width (0 when unknown).
    let ratio: Double
}

struct ReadChapterData: Hashable, Sendable {
    let bookId: String
    let bookTitle: String
    let author: String
    let chapterIndex: Int
    let totalChapters: Int
    let title: String
    let wordCount: Int
    let paragraphs: [String]
    let tocTitles: [String]
    var itemId: String = ""
    var prevItemId: String = ""
    var nextItemId: String = ""
    /// The paragraph to scroll to when the chapter opens.
    var resumeParagraph: Int = 0
    /// A paid chapter the core could not read; `notice` says why.
    var locked: Bool = false
    var notice: String = ""
    var images: [ReadChapterImage] = []
    /// "已完结" or "连载中" when the source reports it; empty when unknown (#1319).
    var bookStatus: String = ""
}

struct AudioTrackState: Hashable, Sendable {
    let card: MediaCard
    let trackTitle: String
    let albumTitle: String
    let anchor: String
    var isPlaying: Bool
    var currentSec: Int
    let durationSec: Int
    var speed: Float
    let transcriptLines: [String]
    let playlist: [EpisodeItem]
    var currentIndex: Int

    var progress: CGFloat {
        guard durationSec > 0 else { return 0 }
        return min(max(CGFloat(currentSec) / CGFloat(durationSec), 0), 1)
    }
}

struct SearchSectionData: Hashable, Sendable {
    let id: String
    let source: ModeID
    let title: String
    let items: [MediaCard]
    /// Why this mode's search failed; empty when it did not.
    var errorMessage: String = ""
    var errorCode: String = ""
    var nextCursor: String = ""
}

struct TvboxSourceItem: Hashable, Sendable {
    let id: String
    let name: String
    let kindLabel: String
    let url: String
    let active: Bool
}

struct CompanionDevice: Hashable, Sendable {
    let id: String
    let name: String
    let host: String
    let port: Int
    let version: String
    let online: Bool
    let active: Bool
    let capabilities: [String]
    let lastSyncText: String
}

// MARK: - Core-backed paging, MyTV, playback and companion

struct FilterOptionItem: Hashable, Sendable {
    let value: String
    let label: String
}

struct FilterGroupItem: Hashable, Sendable {
    let key: String
    let label: String
    let options: [FilterOptionItem]
}

struct PagedFeedResult: Hashable, Sendable {
    let snapshot: FeedSnapshot
    let filters: [FilterGroupItem]
    let nextCursor: String
    let hasMore: Bool
}

struct PagedCommentResult: Hashable, Sendable {
    let items: [CommentItem]
    let nextCursor: String
    let hasMore: Bool
    var canPost: Bool = false
    var totalCount: Int = 0
}

struct LiveChannelItem: Hashable, Sendable {
    let id: String
    let name: String
    let logoURL: URL?
    let streamURLs: [String]
}

struct LiveGroupItem: Hashable, Sendable {
    let name: String
    let channels: [LiveChannelItem]
}

struct DiskEntryItem: Hashable, Sendable {
    /// A playable MyTV id (`remote:<disk>` + path).
    let id: String
    let name: String
    let path: String
    let isDirectory: Bool
    let isVideo: Bool
    let sizeBytes: Int64
    let coverURL: URL?
}

enum PlayStreamKind: String, Hashable, Sendable {
    case hls
    case dash
    case progressive
}

struct PlayOptionItem: Hashable, Sendable {
    let id: String
    let label: String
    let active: Bool
}

struct SubtitleTrackItem: Hashable, Sendable {
    let id: String
    let label: String
    let language: String
    /// Carries the core token, so a player can fetch it without headers.
    let url: URL?
    let isSRT: Bool
    let bilingual: Bool
}

struct ChapterMarkerItem: Hashable, Sendable {
    let title: String
    let startSec: Int
    let endSec: Int
}

struct DanmakuSourceInfo: Hashable, Sendable {
    let supported: Bool
    let isLive: Bool
    /// For `CoreClient.danmaku(endpoint:segment:)`.
    let endpoint: String
    /// For `CoreClient.danmakuWebSocket(wsEndpoint:)`.
    let wsEndpoint: String
}

struct PlayActionState: Hashable, Sendable {
    var canLike: Bool
    var liked: Bool
    var canCollect: Bool
    var collected: Bool
    var canFollow: Bool
    var followed: Bool
    var coined: Bool = false
    var likeCount: Int
    var coinCount: Int = 0
    var favoriteCount: Int = 0
    var shareCount: Int = 0
    var commentCount: Int
}

/// What POST /api/v1/play/interact does to a card; the raw value is the core's `action`.
enum PlayAction: String, Codable, Sendable, CaseIterable {
    case like, collect, follow, coin, triple, dislike

    /// The `on` sent to the core: toggles flip the current state, one-shot actions are always on.
    func on(from state: PlayActionState) -> Bool {
        switch self {
        case .like: !state.liked
        case .collect: !state.collected
        case .follow: !state.followed
        case .coin, .triple, .dislike: true
        }
    }

    /// Whether the core's actions for a card from `source` offer this. B 站 coins and 三连 go
    /// where its likes go: a video, not a season.
    func isOffered(by state: PlayActionState, source: ModeID) -> Bool {
        switch self {
        case .like: state.canLike
        case .collect: state.canCollect
        case .follow: state.canFollow
        case .coin, .triple: source == .bili && state.canLike
        case .dislike: source == .douyin
        }
    }

    func toast(on: Bool) -> String {
        switch self {
        case .like: on ? "已点赞" : "已取消点赞"
        case .collect: on ? "已加入收藏" : "已移出收藏"
        case .follow: on ? "已关注" : "已取消关注"
        case .coin: "已投 1 枚硬币"
        case .triple: "已一键三连"
        case .dislike: "将减少此类推荐"
        }
    }
}

struct PlaySessionData: Hashable, Sendable {
    let sessionId: String
    let card: MediaCard
    let authorAvatarURL: URL?
    let streamURL: URL?
    let streamKind: PlayStreamKind
    let headers: [String: String]
    let audioURL: URL?
    /// Linear gain toward the loudness target; 1 when the core sent none.
    let volumeGain: Float
    let aspectRatio: CGFloat
    let durationSec: Int
    let resumePositionSec: Int
    let skipIntroSec: Int
    let skipOutroSec: Int
    let qualities: [PlayOptionItem]
    let audioQualities: [PlayOptionItem]
    var audioTracks: [PlayOptionItem] = []
    let routes: [PlayOptionItem]
    let episodes: [EpisodeItem]
    let currentEpisodeIndex: Int
    let chapters: [ChapterMarkerItem]
    let subtitles: [SubtitleTrackItem]
    let danmaku: DanmakuSourceInfo
    var actions: PlayActionState
    let nextCard: MediaCard?
}

struct CompanionStatusSnapshot: Hashable, Sendable {
    let paired: Bool
    let online: Bool
    let activePeerId: String
    let activePeerName: String
    let capabilities: [String]
    let devices: [CompanionDevice]
}

// MARK: - Settings & App Appearance

enum AppAppearanceMode: String, CaseIterable, Sendable {
    case system
    case light
    case dark

    var label: String {
        switch self {
        case .system: return "跟随系统"
        case .light: return "极净瓷白"
        case .dark: return "纯黑黑洞"
        }
    }

    var interfaceStyle: UIUserInterfaceStyle {
        switch self {
        case .system: return .unspecified
        case .light: return .light
        case .dark: return .dark
        }
    }

    /// Concrete Light/Dark style for modal sheets presented over always-dark player/detail
    /// stages so `.system` follows the device appearance instead of inheriting `.dark`.
    @MainActor
    var resolvedInterfaceStyle: UIUserInterfaceStyle {
        switch self {
        case .light: return .light
        case .dark: return .dark
        case .system:
            if let windowScene = UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }).first {
                if let winStyle = windowScene.keyWindow?.overrideUserInterfaceStyle, winStyle != .unspecified {
                    return winStyle
                }
                let sceneStyle = windowScene.traitCollection.userInterfaceStyle
                if sceneStyle != .unspecified {
                    return sceneStyle
                }
            }
            return UITraitCollection.current.userInterfaceStyle == .dark ? .dark : .light
        }
    }
}

enum VideoScaleOption: String, CaseIterable, Sendable {
    case fitCenter = "自适应居中"
    case fitTop = "置顶自适应"
    case cropZoom = "铺满裁剪"
    case stretchFill = "拉伸填满"
}

enum ReaderPaperTheme: String, CaseIterable, Sendable {
    case warmPaper = "暖纸"
    case sageEye = "护眼"
    case oledInk = "黑洞"
}

enum LiveGridLayout: String, CaseIterable, Sendable {
    case single = "1×1 单屏"
    case split = "1+2 主辅"
    case quad = "2×2 四宫格"
}

struct AppSettings: Hashable, Sendable {
    var appearance: AppAppearanceMode = .system
    var oledAmbientGlow: Bool = true
    var shortVideoScale: VideoScaleOption = .fitCenter
    var defaultMode: ModeID = .douyin
    var autoplayNext: Bool = true
    var skipIntroOutro: Bool = true
    var loudnessNorm: Bool = true
    var defaultSpeed: Float = 1.0
    var sleepTimerMinutes: Int? = nil

    var danmakuEnabled: Bool = true
    var danmakuDensity: Float = 0.6
    var danmakuFontScale: Float = 1.0
    var danmakuOpacity: Float = 0.85
    var danmakuArea: Float = 0.35

    var subtitlesEnabled: Bool = true
    var subtitlesBilingual: Bool = true
    var subtitleFontScale: Float = 1.0

    var preferredQuality: String = "智能"
    var biliAudioTier: String = "无损（跳过杜比）"
    var skipLiveInShortFeed: Bool = false
    var hideDouyinPicks: Bool = false
    var tiktokRegion: String = "US"
    var overseasProxyURL: String = "http://127.0.0.1:7890"
    var tvboxUseProxy: Bool = false
    /// MyTV's tabs leave out 网盘 (#1152).
    var hideTVBoxDisk: Bool = false
    var hiddenModes: Set<ModeID> = []
    var newModesDisabled: Bool = false

    var readerPaperTheme: ReaderPaperTheme = .warmPaper
    var readerFontSize: CGFloat = 18
    var readerAutoScrollWPM: Int = 0
}

// MARK: - Formatting Helpers

enum MediaFormat {
    static func clock(_ totalSeconds: Int) -> String {
        let clamped = max(0, totalSeconds)
        let h = clamped / 3600
        let m = (clamped % 3600) / 60
        let s = clamped % 60
        if h > 0 {
            return String(format: "%d:%02d:%02d", h, m, s)
        }
        return String(format: "%02d:%02d", m, s)
    }

    static func compactCount(_ value: Int) -> String {
        if value >= 100_000_000 {
            let v = Double(value) / 100_000_000.0
            return String(format: "%.1f亿", v).replacingOccurrences(of: ".0亿", with: "亿")
        }
        if value >= 10_000 {
            let v = Double(value) / 10_000.0
            return String(format: "%.1f万", v).replacingOccurrences(of: ".0万", with: "万")
        }
        return "\(value)"
    }

    /// Formats a Go core timestamp ("2026-12-09 12:41") into Bilibili's compact comment date ("12月9日" or "2025年12月9日").
    static func shortCommentDate(_ raw: String, now: Date = Date()) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.count >= 10 else { return trimmed }
        let parts = trimmed.prefix(10).split(separator: "-")
        guard parts.count == 3,
              let year = Int(parts[0]),
              let month = Int(parts[1]),
              let day = Int(parts[2]) else {
            return trimmed
        }
        let currentYear = Calendar.current.component(.year, from: now)
        if year == currentYear {
            return "\(month)月\(day)日"
        }
        return "\(year)年\(month)月\(day)日"
    }

    /// Formats a Go core timestamp ("2026-12-13 10:52") into Douyin's compact comment time
    /// ("今天 10:52", "昨天 10:52", "12-09", or "2025-12-09"); passes through already-relative text.
    static func douyinCommentTime(_ raw: String, now: Date = Date()) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.count >= 10 else { return trimmed }
        let datePart = String(trimmed.prefix(10))
        let parts = datePart.split(separator: "-")
        guard parts.count == 3,
              let year = Int(parts[0]),
              let month = Int(parts[1]),
              let day = Int(parts[2]) else {
            return trimmed
        }
        let timeSuffix: String
        if trimmed.count >= 16 {
            timeSuffix = String(trimmed.dropFirst(11).prefix(5))
        } else {
            timeSuffix = ""
        }
        let cal = Calendar.current
        var comps = DateComponents()
        comps.year = year
        comps.month = month
        comps.day = day
        if let date = cal.date(from: comps) {
            if cal.isDate(date, inSameDayAs: now) {
                return timeSuffix.isEmpty ? "今天" : "今天 \(timeSuffix)"
            }
            if let yesterday = cal.date(byAdding: .day, value: -1, to: now), cal.isDate(date, inSameDayAs: yesterday) {
                return timeSuffix.isEmpty ? "昨天" : "昨天 \(timeSuffix)"
            }
        }
        let currentYear = cal.component(.year, from: now)
        if year == currentYear {
            return String(format: "%02d-%02d", month, day)
        }
        return String(format: "%04d-%02d-%02d", year, month, day)
    }
}
