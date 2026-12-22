package dev.margbug.mydouyin.tv.core

import androidx.annotation.DrawableRes
import dev.margbug.mydouyin.tv.R
import java.util.concurrent.ConcurrentHashMap
import kotlinx.serialization.EncodeDefault
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonEncoder
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive

/** One JSON configuration for every boundary with the Go core (verified by ContractJsonTest). */
val CoreJson = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    coerceInputValues = true
    isLenient = true
    encodeDefaults = true
}

private val EmptyExtra = JsonObject(emptyMap())

/**
 * Open, interned platform/plugin identifier shared with Go `core.Mode`.
 * Built-in modes carry compiled-in drawable icons; runtime-installed `moejs` plugins
 * have `icon == 0` and fetch metadata/icons dynamically from `/api/v1/modes`.
 */
@Serializable(with = Mode.Serializer::class)
class Mode private constructor(
    val id: String,
    val fallbackName: String,
    val fallbackLabel: String,
    val fallbackAccent: Long,
    val vertical: Boolean,
    /** The desktop's mode icon, copied from internal/app (0 for runtime-installed plugins). */
    @DrawableRes val icon: Int,
) {
    val name: String = id.uppercase()

    override fun equals(other: Any?): Boolean = (other is Mode) && id == other.id
    override fun hashCode(): Int = id.hashCode()
    override fun toString(): String = name

    object Serializer : KSerializer<Mode> {
        override val descriptor: SerialDescriptor =
            PrimitiveSerialDescriptor("dev.margbug.mydouyin.tv.core.Mode", PrimitiveKind.STRING)

        override fun serialize(encoder: Encoder, value: Mode) {
            encoder.encodeString(value.id)
        }

        override fun deserialize(decoder: Decoder): Mode {
            val raw = decoder.decodeString().trim().lowercase()
            if (raw.isEmpty()) throw SerializationException("Mode id cannot be blank")
            return of(raw)
        }
    }

    companion object {
        private val interned = ConcurrentHashMap<String, Mode>()
        private val validIdRegex = Regex("^[a-z0-9][a-z0-9_-]*$")

        private fun builtin(
            id: String,
            fallbackName: String,
            fallbackLabel: String,
            fallbackAccent: Long,
            vertical: Boolean,
            @DrawableRes icon: Int,
        ): Mode {
            val m = Mode(id, fallbackName, fallbackLabel, fallbackAccent, vertical, icon)
            interned[id] = m
            return m
        }

        val TVBOX: Mode = builtin("tvbox", "MyTV", "影视", 0xFF7C5CFF, false, R.drawable.mode_tvbox)
        val BILI: Mode = builtin("bili", "MyBili", "哔哩哔哩", 0xFFFB7299, false, R.drawable.mode_bili)
        val HONGGUO: Mode = builtin("hongguo", "MyHongguo", "红果短剧", 0xFFFF4D3D, true, R.drawable.mode_hongguo)
        val RENREN: Mode = builtin("renren", "MyRenren", "人人视频", 0xFF0A84FF, false, R.drawable.mode_renren)
        val YOUTUBE: Mode = builtin("youtube", "MyYouTube", "YouTube", 0xFFFF0033, false, R.drawable.mode_youtube)
        val DOUYIN: Mode = builtin("douyin", "MyDouyin", "抖音", 0xFFFE2C55, true, R.drawable.mode_douyin)
        val TIKTOK: Mode = builtin("tiktok", "MyTikTok", "TikTok", 0xFF25F4EE, true, R.drawable.mode_tiktok)
        val LIVE: Mode = builtin("live", "MyLive", "聚合直播", 0xFF10B981, false, R.drawable.mode_live)
        val FANQIE: Mode = builtin("fanqie", "MyFanqie", "番茄小说", 0xFFFA541C, false, R.drawable.mode_fanqie)
        val XIMALAYA: Mode = builtin("ximalaya", "MyXimalaya", "喜马拉雅", 0xFFF86442, false, R.drawable.mode_ximalaya)
        // Keep the legacy icon and reader identity. The market now controls membership via /modes.
        val WEREAD: Mode = builtin("weread", "MyWXRead", "微信读书", 0xFF1E88E5, false, R.drawable.mode_weread)
        val DONGPIAN: Mode = builtin("dongpian", "MyDongpian", "懂片帝", 0xFF6366F1, false, R.drawable.mode_dongpian)

        /** Canonical built-in mode list in default order. */
        val entries: List<Mode> = listOf(
            TVBOX, BILI, HONGGUO, RENREN, YOUTUBE, DOUYIN, TIKTOK, LIVE, FANQIE, XIMALAYA, DONGPIAN,
        )

        /** Preinstalled plugins among [entries]: they can be uninstalled, and are then not among the core's modes (#879). */
        val removable: Set<Mode> = setOf(DONGPIAN)

        /** Interns and returns a [Mode] for any built-in or runtime plugin [id]. */
        fun of(id: String): Mode {
            val key = id.trim().lowercase()
            require(key.isNotEmpty()) { "Mode id cannot be blank" }
            interned[key]?.let { return it }
            val defaultName = key.replaceFirstChar { it.uppercase() }
            val created = Mode(
                id = key,
                fallbackName = defaultName,
                fallbackLabel = key,
                fallbackAccent = 0xFF6366F1,
                vertical = false,
                icon = 0,
            )
            return interned.putIfAbsent(key, created) ?: created
        }

        /** Parses a non-blank mode ID (built-in or runtime plugin), returning null for empty, "all", or malformed input. */
        fun fromId(id: String): Mode? {
            val key = id.trim().lowercase()
            if (key.isEmpty() || key == "all" || !validIdRegex.matches(key)) return null
            return of(key)
        }
    }
}

const val LAYOUT_FEED = "feed"

@Serializable
data class ModeInfo(
    val id: Mode,
    val name: String = id.fallbackName,
    val label: String = id.fallbackLabel,
    val group: String = "",
    val accentColor: String = "",
    val isVertical: Boolean = id.vertical,
    val ready: Boolean = true,
    val signedIn: Boolean = false,
    val needsLogin: Boolean = false,
    val needsProxy: Boolean = false,
    val capabilities: List<String> = emptyList(),
    val iconUrl: String = "",
    val isPlugin: Boolean = false,
    val layout: String = "",
) {
    val isFeedLayout: Boolean get() = layout.equals(LAYOUT_FEED, ignoreCase = true)
}

@Serializable
data class ModesResponse(val modes: List<ModeInfo> = emptyList())

@Serializable
enum class Aspect(val ratio: Float) {
    @SerialName("16:9") LANDSCAPE(16f / 9f),
    @SerialName("2:3") POSTER(2f / 3f),
    @SerialName("3:4") PORTRAIT(3f / 4f),
    @SerialName("9:16") VERTICAL(9f / 16f),
}

@Serializable
enum class CoverFormat { @SerialName("auto") AUTO, @SerialName("heic") HEIC }

@Serializable
data class MediaCard(
    val source: Mode,
    val id: String,
    val title: String = "",
    val subtitle: String = "",
    val author: String = "",
    val authorId: String = "",
    val cover: String = "",
    val coverFormat: CoverFormat = CoverFormat.AUTO,
    val aspect: Aspect = Aspect.LANDSCAPE,
    val badge: String = "",
    val score: String = "",
    val durationSec: Int = 0,
    val progressSec: Int = 0,
    val episode: Int = 0,
    val totalEpisodes: Int = 0,
    val ref: Long = 0,
    val isLive: Boolean = false,
    val isVertical: Boolean = false,
    /** RFC 3339 or absent: the core reads it as Go `*time.Time`, which rejects "". */
    val watchedAt: String? = null,
    val extra: JsonObject = EmptyExtra,
) {
    val isCollection: Boolean get() =
        (source == Mode.DOUYIN && id.startsWith("mix:")) ||
            (source == Mode.BILI && (id.startsWith("ugc_season:") || id.startsWith("fav_folder:")))
}

@Serializable
enum class ChannelKind {
    @SerialName("shelves") SHELVES,
    @SerialName("grid") GRID,
    @SerialName("short_feed") SHORT_FEED,
    @SerialName("live") LIVE,
    @SerialName("mine") MINE,
    @SerialName("sources") SOURCES,
    @SerialName("disk") DISK,
}

/** A 抖音私信 conversation as its list shows it (#703); [lastAt] is Unix ms. */
@Serializable
data class DmConversation(
    val id: String,
    val name: String = "",
    val avatar: String = "",
    val group: Boolean = false,
    val lastText: String = "",
    val lastAt: Long = 0,
    val unread: Int = 0,
)

@Serializable
enum class DmKind {
    @SerialName("text") TEXT,
    @SerialName("tip") TIP,
    @SerialName("sticker") STICKER,
    @SerialName("share") SHARE,
    @SerialName("picture") PICTURE,
}

/** One 私信: [image] a sticker's, [share] the work a share opens (#703). */
@Serializable
data class DmMessage(
    val kind: DmKind = DmKind.TEXT,
    val mine: Boolean = false,
    val sender: String = "",
    val senderAvatar: String = "",
    val text: String = "",
    val image: String = "",
    val share: MediaCard? = null,
    val at: Long = 0,
)

@Serializable
data class DmInbox(val conversations: List<DmConversation> = emptyList())

/** A conversation's messages, oldest first. */
@Serializable
data class DmThread(val conversation: DmConversation, val messages: List<DmMessage> = emptyList())

/** A friend or group chat offered by Douyin's share panel (#1340). */
@Serializable
data class DouyinShareFriend(
    val id: String,
    val uid: String = "",
    val name: String = "",
    val nickname: String = "",
    val avatar: String = "",
    val group: Boolean = false,
) {
    /** Stable key separating a user ID from a group short ID. */
    val cacheKey: String get() = if (group) "g|$id" else "u|$id"
}

/** `GET /api/v1/douyin/share/friends`. */
@Serializable
data class DouyinShareFriends(val friends: List<DouyinShareFriend> = emptyList())

/** `POST /api/v1/douyin/share`. */
@Serializable
data class DouyinShareRequest(
    val videoId: String,
    val targetId: String,
    val name: String,
    val avatar: String = "",
    val group: Boolean = false,
    val note: String = "",
)

/** Returned by `POST /api/v1/douyin/share`. */
@Serializable
data class DouyinShareResult(
    val ok: Boolean = false,
    val unconfirmed: Boolean = false,
    val noteError: String = "",
    val message: String = "",
)

@Serializable
data class ChannelTab(val id: String, val title: String, val kind: ChannelKind = ChannelKind.SHELVES)

@Serializable
data class ChannelsResponse(
    val channels: List<ChannelTab> = emptyList(),
    /** Every tab, hidden ones too, for 设置 to offer; only 抖音 sends it (#753). */
    val all: List<ChannelTab> = emptyList(),
)

@Serializable
data class FilterOption(val value: String, val label: String)

/** The Picks feed represents 全部 with an empty filter value, settings with ID 0. */
val FilterOption.pickId: Int get() = value.ifEmpty { "0" }.toInt()

@Serializable
data class FilterGroup(val key: String, val label: String, val options: List<FilterOption> = emptyList())

@Serializable
data class Shelf(
    val id: String,
    val title: String,
    val aspect: Aspect = Aspect.LANDSCAPE,
    val items: List<MediaCard> = emptyList(),
    val hasMore: Boolean = false,
    val cursor: String = "",
)

@Serializable
data class FeedPage(
    val hero: MediaCard? = null,
    val shelves: List<Shelf> = emptyList(),
    val items: List<MediaCard> = emptyList(),
    val filters: List<FilterGroup> = emptyList(),
    val nextCursor: String = "",
    val hasMore: Boolean = false,
)

@Serializable
data class Episode(
    val index: Int,
    val id: String = "",
    val title: String = "",
    val ref: Long = 0,
    val durationSec: Int = 0,
    val url: String = "",
    val extra: JsonObject = EmptyExtra,
    /** Played through (红果 only, #773). */
    val watched: Boolean = false,
)

@Serializable
data class Route(val id: String, val name: String = "", val episodes: List<Episode> = emptyList())

/** Reads a card that may be a placeholder `{}` (contract §5 `Detail.card`) as null. */
object OptionalCardSerializer : KSerializer<MediaCard?> {
    override val descriptor = JsonObject.serializer().descriptor
    override fun deserialize(decoder: Decoder): MediaCard? {
        val obj = (decoder as JsonDecoder).decodeJsonElement() as? JsonObject ?: return null
        if ("source" !in obj || "id" !in obj) return null
        return runCatching { decoder.json.decodeFromJsonElement(MediaCard.serializer(), obj) }.getOrNull()
    }
    override fun serialize(encoder: Encoder, value: MediaCard?) {
        val json = (encoder as JsonEncoder).json
        encoder.encodeJsonElement(value?.let { json.encodeToJsonElement(MediaCard.serializer(), it) } ?: JsonObject(emptyMap()))
    }
}

@Serializable
data class PostRun(val text: String, val url: String = "")

@Serializable
data class PostBlock(
    val kind: String,
    val runs: List<PostRun> = emptyList(),
    val imageIndex: Int = 0,
    val ratio: Float = 0f,
)

@Serializable
data class PostBody(val title: String = "", val blocks: List<PostBlock>, val images: List<String> = emptyList())

@Serializable
data class Detail(
    @Serializable(with = OptionalCardSerializer::class)
    val card: MediaCard? = null,
    val description: String = "",
    val tags: List<String> = emptyList(),
    val year: String = "",
    val area: String = "",
    val actors: List<String> = emptyList(),
    val routes: List<Route> = emptyList(),
    val resumeRouteId: String = "",
    val resumeEpisodeIndex: Int = 0,
    val resumePositionSec: Int = 0,
    val related: List<MediaCard> = emptyList(),
    val canCollect: Boolean = false,
    val collected: Boolean = false,
    val canFollow: Boolean = false,
    val followed: Boolean = false,
    val postBody: PostBody? = null,
)

@Serializable
data class PlayRequest(
    val source: Mode,
    val id: String,
    val routeId: String = "",
    val episodeIndex: Int = 0,
    val episodeId: String = "",
    val quality: String = "",
    val extra: JsonObject = EmptyExtra,
    val audioQuality: String = "",
    /** The language track of a dubbed YouTube video (an [PlaySession.audioTracks] id); "" is the original. */
    val audioTrack: String = "",
    /** Keeps the older live sessions playing beside this live one (a live grid); null is omitted. */
    val keepLive: Boolean? = null,
    /** On mobile data, the most lines a video may start in when [quality] names none (#875); null is omitted. */
    val maxHeight: Int? = null,
)

enum class StreamType { HLS, DASH, PROGRESSIVE }

@Serializable
data class QualityOption(val id: String, val label: String = id, val active: Boolean = false)

@Serializable
data class RouteOption(
    val id: String,
    val name: String = id,
    val active: Boolean = false,
    /** An inactive route's list when the core sends it along, as Bili's 合集 beside 选集 (#699). */
    val episodes: List<Episode> = emptyList(),
)

@Serializable
enum class SubtitleFormat { @SerialName("vtt") VTT, @SerialName("srt") SRT }

@Serializable
data class SubtitleTrack(
    val id: String,
    val label: String = id,
    val lang: String = "",
    val url: String = "",
    val format: SubtitleFormat = SubtitleFormat.VTT,
    val bilingual: Boolean = false,
)

@Serializable
enum class DanmakuMode { @SerialName("vod") VOD, @SerialName("live") LIVE, @SerialName("none") NONE }

@Serializable
data class DanmakuInfo(
    val supported: Boolean = false,
    val mode: DanmakuMode = DanmakuMode.NONE,
    val endpoint: String = "",
    val wsEndpoint: String = "",
)

@Serializable
data class PlayActions(
    val canLike: Boolean = false,
    val liked: Boolean = false,
    val canCollect: Boolean = false,
    val collected: Boolean = false,
    val canFollow: Boolean = false,
    val followed: Boolean = false,
    val likeCount: Long = 0,
    val commentCount: Long = 0,
    val coined: Boolean = false,
    val coinCount: Long = 0,
    val favoriteCount: Long = 0,
    val shareCount: Long = 0,
)

/**
 * A stretch of a video SponsorBlock marked (#758): [action] skip or mute over [startSec]..[endSec], poi a
 * highlight at [startSec], full the whole video. [category] is SponsorBlock's (sponsor, intro, outro, ...).
 */
@Serializable
data class SkipSegment(
    val id: String,
    val category: String,
    val action: String,
    val startSec: Double,
    val endSec: Double,
)

@Serializable
data class Chapter(val title: String, val startSec: Int, val endSec: Int = 0, val cover: String = "")

@Serializable
data class PlaySession(
    val sessionId: String,
    val source: Mode,
    val id: String,
    val title: String = "",
    val subtitle: String = "",
    val author: String = "",
    val authorId: String = "",
    val authorAvatar: String = "",
    val cover: String = "",
    /** The uploader's description (Bili videos, #811). */
    val description: String = "",
    val isLive: Boolean = false,
    val isVertical: Boolean = false,
    val aspectRatio: Float = 16f / 9f,
    val streamUrl: String,
    /** "hls" in the contract example; anything else falls back to the URL's extension. */
    val streamType: String = "",
    val headers: Map<String, String> = emptyMap(),
    val audioUrl: String = "",
    val volumeGain: Float = 1f,
    val durationSec: Int = 0,
    val resumePositionSec: Int = 0,
    val skipIntroSec: Int = 0,
    val skipOutroSec: Int = 0,
    val qualities: List<QualityOption> = emptyList(),
    val audioQualities: List<QualityOption> = emptyList(),
    /** A dubbed video's languages (YouTube), shown as 音轨 when there is more than one. */
    val audioTracks: List<QualityOption> = emptyList(),
    val routes: List<RouteOption> = emptyList(),
    val episodes: List<Episode> = emptyList(),
    val currentEpisodeIndex: Int = 0,
    val chapters: List<Chapter> = emptyList(),
    val subtitles: List<SubtitleTrack> = emptyList(),
    val danmaku: DanmakuInfo = DanmakuInfo(),
    val actions: PlayActions = PlayActions(),
    val nextCard: MediaCard? = null,
    val videoCodec: String = "",
    /** Where the seek preview frames come from ([SeekPreview]), "" when there are none (#861). */
    val seekPreviewEndpoint: String = "",
    /** The stretches the SponsorBlock community marked (YouTube, #758), to skip or color on the bar. */
    val skipSegments: List<SkipSegment> = emptyList(),
    /** 红果: which season of how many and the score, beside the title (#1122); 追剧 is [actions]. */
    val drama: DramaInfo? = null,
) {
    val streamKind: StreamType
        get() = when (streamType.lowercase()) {
            "hls", "m3u8" -> StreamType.HLS
            "dash", "mpd" -> StreamType.DASH
            "mp4", "progressive", "flv", "mkv", "ts", "m4a", "mp3", "aac" -> StreamType.PROGRESSIVE
            else -> {
                val path = streamUrl.substringBefore('?').lowercase()
                when {
                    path.endsWith(".m3u8") -> StreamType.HLS
                    path.endsWith(".mpd") -> StreamType.DASH
                    else -> StreamType.PROGRESSIVE
                }
            }
        }
}

/** A drama's place among its seasons, [seasonCount] 0 for a single season, and its score (internal/core DramaInfo). */
@Serializable
data class DramaInfo(val seasonNumber: Int = 0, val seasonCount: Int = 0, val score: String = "")

/**
 * Body of `POST /api/v1/play/progress` (internal/core ProgressReport). [card] is what the hub
 * stores for "继续观看": without its title and cover the history row is blank.
 */
@Serializable
data class ProgressReport(
    val sessionId: String,
    val source: Mode,
    val id: String,
    val episodeIndex: Int = 0,
    val ref: Long = 0,
    val positionSec: Int,
    val durationSec: Int,
    val finished: Boolean = false,
    val flush: Boolean = false,
    val card: MediaCard,
    val episodeId: String = "",
)

internal val PlaySession.isDouyinShortVideo: Boolean
    get() = source == Mode.DOUYIN && !isLive && episodes.size <= 1 && !id.startsWith("mix:")

@Serializable
enum class InteractAction {
    @SerialName("like") LIKE,
    @SerialName("dislike") DISLIKE,
    @SerialName("collect") COLLECT,
    @SerialName("follow") FOLLOW,
    @SerialName("coin") COIN,
    @SerialName("triple") TRIPLE,
    /** 不看此频道 (YouTube, #758): the channel named by [InteractRequest.authorId] leaves the recommendations. */
    @SerialName("block") BLOCK,
}

@Serializable
data class InteractRequest(
    val source: Mode,
    val id: String,
    val action: InteractAction,
    val on: Boolean = true,
    val authorId: String = "",
    /** The [CollectFolder] a collect goes to; null is the mode's default (YouTube: 稍后观看). */
    val folderId: String? = null,
)

/** YouTube's 稍后观看 playlist ID (yt.WatchLaterID), the folder a collect without one goes to. */
const val WATCH_LATER_FOLDER = "WL"

/**
 * A folder a video can be collected into, such as one of YouTube's playlists (#758): GET
 * /modes/{mode}/folders?id= lists them for a video, [contains] saying whether each holds it.
 */
@Serializable
data class CollectFolder(
    val id: String,
    val title: String = "",
    val private: Boolean = false,
    val contains: Boolean = false,
)

@Serializable
data class CollectFoldersResponse(val folders: List<CollectFolder> = emptyList())

/** POST /modes/{mode}/folders: a new folder named [title], holding video [id] when one is given. */
@Serializable
data class CollectFolderCreate(val title: String, val private: Boolean = false, val id: String = "")

@Serializable
data class Comment(
    val id: String,
    val author: String = "",
    val avatar: String = "",
    val text: String = "",
    val timeText: String = "",
    val likeCount: Long = 0,
    val replyCount: Long = 0,
    val replies: List<CommentReply> = emptyList(),
    val images: List<String> = emptyList(),
    val location: String = "",
    val replyTo: String = "",
    val score: String = "",
    val liked: Boolean = false,
    val pinned: Boolean = false,
    val level: Int = 0,
    val vip: Boolean = false,
    val isAuthor: Boolean = false,
    /** [text] split into runs drawn differently; empty when the text is plain. */
    val segments: List<CommentSegment> = emptyList(),
)

/** A run of a comment's text: kind is "text", "emote" (drawn from [url]), "mention", "url" or "search". */
@Serializable
data class CommentSegment(val kind: String = "text", val text: String = "", val url: String = "", val size: Int = 0)

@Serializable
data class CommentReply(
    val author: String = "",
    val text: String = "",
    val images: List<String> = emptyList(),
    val id: String = "",
    val avatar: String = "",
    val replyTo: String = "",
    val timeText: String = "",
    val location: String = "",
    val likeCount: Long = 0,
    val liked: Boolean = false,
    val segments: List<CommentSegment> = emptyList(),
)

@Serializable
data class CommentPage(
    val items: List<Comment> = emptyList(),
    val nextCursor: String = "",
    val hasMore: Boolean = false,
    /** Whether `POST /modes/{mode}/comments` takes a comment here. */
    val canPost: Boolean = false,
    val total: Long = 0,
)

/** `POST /api/v1/modes/{mode}/comments`: a comment on [id], or with [replyId] a reply in that thread. */
@Serializable
data class CommentPostRequest(
    val id: String,
    val text: String,
    val replyId: String? = null,
    val replyToReplyId: String? = null,
)

/** `POST /api/v1/modes/{mode}/comments/like`: comment [commentId] under item [id]. */
@Serializable
data class CommentLikeRequest(val id: String, val commentId: String, val like: Boolean)

@Serializable
data class CommentLikeResult(val liked: Boolean = false)

/** `GET /api/v1/modes/{mode}/emotes`: the comment emote panel's tabs. */
@Serializable
data class EmotePanel(val packages: List<EmotePackage> = emptyList())

/** One tab; in a [text] tab (kaomoji) the emotes have no picture and go in as they read. */
@Serializable
data class EmotePackage(
    val id: String = "",
    val title: String = "",
    val icon: String = "",
    val text: Boolean = false,
    val emotes: List<Emote> = emptyList(),
)

@Serializable
data class Emote(val text: String = "", val url: String = "")

/** `POST /api/v1/modes/{mode}/ai_search` for a plugin declaring `ai_search`. */
@Serializable
data class AISearchRequest(val prompt: String)

@Serializable
data class AISearchResponse(val answer: String = "", val items: List<MediaCard> = emptyList())

/** One card of `GET /api/v1/plugins/market`; [state] is not_installed, installed or update_available. */
@Serializable
data class PluginMarketItem(
    val id: String,
    val label: String = id,
    val description: String = "",
    val author: String = "",
    val version: String = "",
    val installedVersion: String = "",
    val state: String = "not_installed",
    val group: String = "",
    val accentColor: String = "",
    val capabilities: List<String> = emptyList(),
    val tags: List<String> = emptyList(),
    val official: Boolean = false,
    val iconUrl: String = "",
)

@Serializable
data class PluginMarketResponse(val plugins: List<PluginMarketItem> = emptyList())

/** `POST /api/v1/downloads`: one episode of a card at a quality, and the card shown while it saves. */
@Serializable
data class DownloadRequest(
    val source: Mode,
    val id: String,
    val title: String = "",
    val subtitle: String = "",
    val author: String = "",
    val cover: String = "",
    val aspect: String = "",
    val routeId: String = "",
    val episodeIndex: Int = 0,
    val episodeId: String = "",
    val quality: String = "",
    val audioQuality: String = "",
)

/**
 * One offline download; the `download.updated` event carries the same shape. [status] is queued,
 * downloading, completed, failed or canceled; [streamType] "progressive" is one file at [filePath],
 * "hls" a local playlist the core serves at [fileUrl].
 */
@Serializable
data class DownloadItem(
    val jobId: String,
    val source: Mode,
    val id: String = "",
    val title: String = "",
    val subtitle: String = "",
    val author: String = "",
    val cover: String = "",
    val aspect: String = "",
    val episodeIndex: Int = 0,
    val episodeId: String = "",
    val quality: String = "",
    val mediaType: String = "",
    val streamType: String = "",
    val status: String = "",
    /** 0..1. */
    val progress: Double = 0.0,
    val bytesDone: Long = 0,
    val bytesTotal: Long = 0,
    val filePath: String = "",
    val fileUrl: String = "",
    val error: String = "",
    val createdAt: String = "",
    val updatedAt: String = "",
)

@Serializable
data class DownloadsResponse(val items: List<DownloadItem> = emptyList())

@Serializable
data class SearchSection(
    val source: Mode,
    val kind: String = "",
    val label: String = source.fallbackLabel,
    val items: List<MediaCard> = emptyList(),
    val error: String = "",
    val nextCursor: String = "",
    val errorCode: String = "",
    val localType3: List<String> = emptyList(),
    val skippedType3: List<String> = emptyList(),
    /**
     * What a single-mode search can be narrowed by (YouTube's 上传时间/排序/类型, #758): the search's
     * filter parameter picks an option of each group, as a feed's does.
     */
    val filters: List<FilterGroup> = emptyList(),
) {
    /** Stable key within a SearchResponse when a mode returns multiple categorized sections. */
    val sectionKey: String get() = if (kind.isEmpty()) source.id else "${source.id}:$kind"
}

@Serializable
data class SearchResponse(val sections: List<SearchSection> = emptyList())

@Serializable
data class SuggestResponse(
    val suggestions: List<String> = emptyList(),
    val hot: List<String> = emptyList(),
    val recent: List<String> = emptyList(),
)

/**
 * One danmaku. `mode` and `color` arrive as Bilibili-style numbers (1/4/5, 16777215)
 * or as words/hex strings; the lenient decoder keeps both as text and [DanmakuItem] reads either.
 */
@Serializable
data class DanmakuItem(
    val timeSec: Double = 0.0,
    val text: String,
    val color: String = "",
    val mode: String = "",
    val size: Int = 25,
    val user: String = "",
    val badge: String = "",
)

/** The 1-based episode number a card carries (0 = none) as the 0-based index [PlayRequest] wants. */
val MediaCard.episodeIndex: Int get() = (episode - 1).coerceAtLeast(0)

/** True when this card represents a creator/user profile (e.g. Douyin user search). */
val MediaCard.isUserCard: Boolean
    get() = extra["kind"]?.jsonPrimitive?.contentOrNull == "user" || id.startsWith("user:")

/** True when this card represents a non-video dynamic post (picture, text, or forwarded post), a photo note included. */
val MediaCard.isDynamicPostCard: Boolean
    get() {
        val kind = extra["kind"]?.jsonPrimitive?.contentOrNull
        val contentKind = extra["contentKind"]?.jsonPrimitive?.contentOrNull
        return kind.equals("dynamic", ignoreCase = true) ||
            contentKind.equals("dynamic", ignoreCase = true) ||
            contentKind.equals("post", ignoreCase = true) ||
            id.startsWith("dyn:") ||
            id.startsWith("opus:") ||
            isPhotoNote
    }

/** A note community plugin's photo note (小红书图文): its pictures come from the detail, it has no stream (#1100). */
val MediaCard.isPhotoNote: Boolean
    get() = extra["contentKind"]?.jsonPrimitive?.contentOrNull.equals("gallery", ignoreCase = true)

/** Creator identifier (`sec_uid` for Douyin) carried by a video, live, or user card. */
val MediaCard.creatorAuthorId: String
    get() = authorId.ifEmpty { if (id.startsWith("user:")) id.removePrefix("user:") else "" }

/** Proxied avatar URL carried by a user card or a video card's extra metadata. */
val MediaCard.authorAvatarUrl: String
    get() = if (isUserCard) cover else extra["authorAvatar"]?.jsonPrimitive?.contentOrNull.orEmpty()

/** True when this card came from Hongguo's 我的预约 tab (已上线 or 待上线). */
val MediaCard.isHongguoReservation: Boolean
    get() = source == Mode.HONGGUO && extra["isReservation"]?.jsonPrimitive?.booleanOrNull == true

/** True when a Hongguo reservation card belongs to the 已上线 list. */
val MediaCard.hongguoReservationOnline: Boolean
    get() = extra["reservationOnline"]?.jsonPrimitive?.booleanOrNull == true

/** Hongguo UserSubscribeItem.item_id used for deleting a reservation, falling back to card id. */
val MediaCard.hongguoSubscribeItemId: String
    get() = extra["subscribeItemId"]?.jsonPrimitive?.contentOrNull?.takeIf { it.isNotEmpty() }
        ?: id.removePrefix("reservation:")

@Serializable
data class DanmakuPage(val items: List<DanmakuItem> = emptyList())

/**
 * A video's seek preview (#861): [count] frames of [width]×[height] laid out [cols]×[rows] to a
 * sprite sheet, the sheets at [sheets] in order. A moment's frame is the last of [timesMs] at or
 * before it, or with [timesMs] empty the one every [intervalMs].
 */
@Serializable
data class SeekPreview(
    val sheets: List<String> = emptyList(),
    val count: Int = 0,
    val cols: Int = 0,
    val rows: Int = 0,
    val width: Int = 0,
    val height: Int = 0,
    val intervalMs: Long = 0,
    val timesMs: List<Long> = emptyList(),
) {
    /** The frame for [positionMs]: its sheet and its box in the sheet's pixels; null where there is none. */
    fun frameAt(positionMs: Long): SeekFrame? {
        if (count <= 0 || cols <= 0 || rows <= 0 || width <= 0 || height <= 0) return null
        val i = when {
            timesMs.isNotEmpty() -> {
                var lo = 0
                var hi = timesMs.size // first index whose time is past positionMs
                while (lo < hi) {
                    val mid = (lo + hi) ushr 1
                    if (timesMs[mid] > positionMs) hi = mid else lo = mid + 1
                }
                lo - 1
            }
            intervalMs > 0 -> (positionMs / intervalMs).toInt()
            else -> return null
        }.coerceIn(0, count - 1)
        val perSheet = cols * rows
        val sheet = sheets.getOrNull(i / perSheet)?.takeIf { it.isNotEmpty() } ?: return null
        val k = i % perSheet
        return SeekFrame(sheet, k % cols * width, k / cols * height, width, height, cols * width)
    }
}

/** One seek preview frame: [x], [y], [width], [height] in pixels of a [sheetWidth]-wide sheet at [url]. */
data class SeekFrame(val url: String, val x: Int, val y: Int, val width: Int, val height: Int, val sheetWidth: Int)

/** `POST /api/v1/live/comment`: a plain-text comment for the Douyin live room [id] of [source] (#864). */
@Serializable
data class LiveCommentRequest(val source: Mode, val id: String, val text: String)

/** The comment as Douyin took it, for the room's chat. */
@Serializable
data class LiveCommentResult(val item: DanmakuItem)

@Serializable
data class HistoryResponse(
    val items: List<MediaCard> = emptyList(),
    /** Every platform with a record, those past the limit included, for 观看记录's filter (#1117). */
    val modes: List<Mode> = emptyList(),
)

@Serializable
data class SourceEntry(
    val id: String,
    val name: String = "",
    val url: String = "",
    val kind: String = "",
    val userAgent: String = "",
    val active: Boolean = false,
    val fromSub: Boolean = false,
    /** Disks only. */
    val username: String = "",
    val rootPath: String = "",
)

/** `POST /api/v1/tvbox/sources`; [type] picks a disk's protocol (openlist or webdav). */
@Serializable
data class AddSourceRequest(
    val kind: String,
    val name: String = "",
    val url: String,
    val userAgent: String = "",
    val type: String = "",
    val username: String = "",
    val password: String = "",
    val token: String = "",
)

@Serializable
data class AddSourceResult(
    val id: String = "",
    val kind: String = "",
    val name: String = "",
)

@Serializable
data class TvboxSources(
    val subscriptions: List<SourceEntry> = emptyList(),
    val disks: List<SourceEntry> = emptyList(),
    val lives: List<SourceEntry> = emptyList(),
    val activeSubId: String = "",
    val tmdbKey: String = "",
    val skippedType3: List<String> = emptyList(),
    val localType3: List<String> = emptyList(),
    /** The active subscription's sites once it is loaded. */
    val sites: List<TvboxSiteSummary> = emptyList(),
    val engineUrl: String = "",
    val filterAds: Boolean = false,
)

@Serializable
data class TvboxSiteSummary(
    val key: String,
    val name: String = key,
    val type: String = "",
    val searchable: Boolean = false,
    val active: Boolean = false,
)

/** [id] is a playable MyTV id (`remote:<disk>` + path): play it as `PlayRequest(tvbox, id)`. */
@Serializable
data class DiskEntry(
    val id: String = "",
    val cover: String = "",
    val name: String,
    val path: String,
    val isDir: Boolean = false,
    val size: Long = 0,
    val isVideo: Boolean = false,
    val url: String = "",
)

@Serializable
data class DiskListing(val entries: List<DiskEntry> = emptyList())

@Serializable
data class LiveChannel(
    val id: String,
    val name: String,
    val logo: String = "",
    val urls: List<String> = emptyList(),
    val group: String = "",
)

@Serializable
data class LiveGroup(val name: String, val channels: List<LiveChannel> = emptyList())

@Serializable
data class LiveGroups(val groups: List<LiveGroup> = emptyList())

/** GET /api/v1/fanqie/chapter: one chapter as paragraphs; [paragraph] is where to resume in it. */
@Serializable
data class ReadChapter(
    val bookId: String,
    val bookTitle: String = "",
    val itemId: String,
    val title: String = "",
    val index: Int = 0,
    val total: Int = 0,
    val prevId: String = "",
    val nextId: String = "",
    val paragraphs: List<String> = emptyList(),
    val paragraph: Int = 0,
    val locked: Boolean = false,
    val notice: String = "",
    /** The chapter's pictures, each in the empty paragraph at its index (微信读书插图、漫画, #1104). */
    val images: List<ReadImage> = emptyList(),
    /** "已完结" or "连载中" when the source reports it; empty when unknown (#1319). */
    val bookStatus: String = "",
)

/** A chapter picture behind the core's image proxy; [ratio] is its height over its width (0 = unknown). */
@Serializable
data class ReadImage(val index: Int = 0, val url: String = "", val ratio: Double = 0.0)

@Serializable
data class ReadProgress(val bookId: String, val itemId: String, val paragraph: Int)

@Serializable
data class FanqieAudioTone(
    val id: Long = 0L,
    val title: String = "",
    val displayName: String = "",
    val description: String = "",
    val badge: String = "",
    val multiTone: Boolean = false,
    val gender: Int = 0,
) {
    val label: String get() = displayName.ifBlank { title }.ifBlank { "音色 $id" }
}

@Serializable
data class FanqieAudioTones(
    val bookId: String = "",
    val defaultToneId: Long = 0L,
    val ttsStatus: String = "",
    val tones: List<FanqieAudioTone> = emptyList(),
)

@Serializable
data class FanqieAudioPlay(
    val sessionId: String = "",
    val bookId: String = "",
    val itemId: String = "",
    val toneId: Long = 0L,
    val toneTitle: String = "",
    val streamUrl: String = "",
    val durationMs: Long = 0L,
    val codec: String = "",
    val bitrate: Int = 0,
    val size: Long = 0L,
    val expiresAt: String? = null,
)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class FanqieAudioStreamRequest(
    @EncodeDefault(EncodeDefault.Mode.NEVER) val sessionId: String = "",
    val bookId: String = "",
    val itemId: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER) val toneId: Long = 0L,
    @EncodeDefault(EncodeDefault.Mode.NEVER) val taskId: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER) val isLocalBook: Boolean = false,
    @EncodeDefault(EncodeDefault.Mode.NEVER) val blockReaderSentencePart: Boolean = false,
)

@Serializable
data class FanqieAudioStreamSegment(
    val partNo: Int = 0,
    val sentenceIndex: Int = 0,
    val durationMs: Long = 0L,
    val predictDurationMs: Long = 0L,
    val streamUrl: String = "",
    val paraIndex: Int = 0,
    val hasParaIndex: Boolean = false,
    val startOffset: Int = 0,
    val endOffset: Int = 0,
    val text: String = "",
)

@Serializable
data class FanqieAudioStream(
    val sessionId: String = "",
    val bookId: String = "",
    val itemId: String = "",
    val toneId: Long = 0L,
    val toneTitle: String = "",
    val offAudio: FanqieAudioPlay? = null,
    val taskId: String = "",
    val segments: List<FanqieAudioStreamSegment> = emptyList(),
    val isEnd: Boolean = false,
    val status: Int = 0,
    val reqGapMs: Int = 0,
    val predictDurationMs: Long = 0L,
    val startSentenceIndex: Int = 0,
    val notSupportAudioSync: Boolean = false,
)

@Serializable
data class AuthModeStatus(
    val signedIn: Boolean = false,
    val account: String = "",
    val needsLogin: Boolean = false,
    /** The mode keeps several logins (`/auth/{mode}/accounts`); a QR login while signed in adds one. */
    val multiAccount: Boolean = false,
    val canQr: Boolean = false,
    /** Whether `POST /auth/{mode}/import` takes cookies. */
    val canImport: Boolean = false,
)

/** One login a mode keeps (`GET /auth/{mode}/accounts`). */
@Serializable
data class SavedAccount(
    val id: String,
    val name: String = "",
    val handle: String = "",
    val avatar: String = "",
    val active: Boolean = false,
)

@Serializable
data class AccountsResponse(val accounts: List<SavedAccount> = emptyList())

@Serializable
data class AuthStatus(val modes: Map<String, AuthModeStatus> = emptyMap())

@Serializable
data class QrStart(
    val sessionId: String,
    val qrUrl: String = "",
    val userCode: String = "",
    val verificationUrl: String = "",
    val expiresInSec: Int = 180,
    val pollIntervalSec: Int = 2,
    val hint: String = "",
)

@Serializable
data class QrPoll(
    val status: String = "waiting",
    val account: String = "",
    val message: String = "",
    val qrUrl: String = "",
    val slowDown: Boolean = false,
) {
    val done: Boolean get() = status == "confirmed" || status == "success" || status == "ok"
    val dead: Boolean get() = status == "expired" || status == "failed" || status == "canceled"
}

@Serializable
enum class VideoScaleMode(val id: String, val label: String) {
    @SerialName("fit_center") FIT_CENTER("fit_center", "自适应居中"),
    @SerialName("fit_top") FIT_TOP("fit_top", "置顶自适应"),
    @SerialName("crop_zoom") CROP_ZOOM("crop_zoom", "铺满裁剪"),
    @SerialName("stretch_fill") STRETCH_FILL("stretch_fill", "拉伸填满"),
    ;

    companion object {
        val DEFAULT: VideoScaleMode = FIT_CENTER
    }
}

/** Which tap pauses phone playback (internal/core TapToPause); the other tap shows or hides the controls. */
@Serializable
enum class TapToPause(val label: String) {
    @SerialName("double") DOUBLE("双击暂停"),
    @SerialName("single") SINGLE("单击暂停"),
}

/**
 * TV settings (internal/core Settings). `PUT /api/v1/settings` replaces the whole object, so every
 * field the core has must round-trip here, including ones the TV never edits ([theme], [danmakuBlock]).
 */
@Serializable
data class TvSettings(
    val theme: String = "dark",
    @SerialName("oledBlack") val oledPureBlack: Boolean = false,
    val shortVideoScale: VideoScaleMode = VideoScaleMode.FIT_CENTER,
    val proxyUrl: String = "",
    val tvboxUseProxy: Boolean = false,
    val tvboxLocalT3: Boolean = false,
    val skipLive: Boolean = false,
    /** 抖音 tabs, by channel id, left out of its top bar; one always stays (#753). */
    val hiddenDouyinChannels: List<String> = emptyList(),
    val hiddenDouyinPickTabs: List<Int> = emptyList(),
    val douyinPickTabs: List<FilterOption> = emptyList(),
    /** 抖音's search shows no 热搜 (#753). */
    val hideDouyinHot: Boolean = false,
    /** MyTV's tabs leave out 网盘; its drives stay in 片源 (#1152). */
    val hideTvboxDisk: Boolean = false,
    @SerialName("autoNext") val autoplayNext: Boolean = true,
    @SerialName("danmaku") val danmakuEnabled: Boolean = true,
    val danmakuDensity: Float = 0.6f,
    @SerialName("danmakuSize") val danmakuFontScale: Float = 1.0f,
    val danmakuOpacity: Float = 0.85f,
    val danmakuArea: Float = 0.35f,
    /** Most rows danmaku use inside [danmakuArea]; 0 fills the area (#748). */
    val danmakuLines: Int = 0,
    val danmakuBlock: List<String> = emptyList(),
    @SerialName("subtitles") val subtitlesEnabled: Boolean = true,
    @SerialName("subtitleBilingual") val subtitlesBilingual: Boolean = true,
    @SerialName("subtitleSize") val subtitleFontScale: Float = 1.0f,
    val skipIntroOutro: Boolean = true,
    val loudnessNorm: Boolean = true,
    val defaultSpeed: Float = 1f,
    val tiktokRegion: String = "US",
    val defaultMode: Mode = Mode.TVBOX,
    /** The definition Douyin and TikTok videos play in unless picked in the player; "" is 智能. */
    val preferredQuality: String = "",
    /** The stream Douyin live rooms play unless picked in the player; "" is 智能 (#835). */
    val douyinLiveQuality: String = "",
    val hongguoResolution: Int = 0,
    /** The height YouTube videos start at, or the highest below it; 0 is 自动. */
    val youtubeQuality: Int = 0,
    val biliAudioQuality: String = "",
    /** Platforms hidden by the user; always leaves at least one platform visible. */
    val hiddenModes: List<Mode> = emptyList(),
    /** When true, future platforms not yet in [knownModes] default to hidden. */
    val newModesDisabled: Boolean = false,
    /** Platforms this installation has already seen, paired with [newModesDisabled]. */
    val knownModes: List<Mode> = emptyList(),
    val tapToPause: TapToPause = TapToPause.DOUBLE,
    /** A double tap likes a short video that has likes, whatever [tapToPause] is (#988); off, it follows [tapToPause] (#1095). */
    val doubleTapLike: Boolean = true,
    /** A double tap at either side of a phone long video seeks 10 s; off, the sides tap as the middle does (#1231). */
    val doubleTapSeek: Boolean = true,
    /** A phone video keeps playing its sound after the app leaves the screen, with a media notification. */
    val backgroundPlayback: Boolean = false,
    /** 无痕模式 (#1151): plays leave no record and 继续观看 / 观看记录 hide what is there until it is off again. */
    val incognito: Boolean = false,
    /** 抖音, 红果短剧 and TikTok load anew each time one is switched to, not where they were left (#1154). */
    val refreshOnEnter: Boolean = false,
    /** B站空降助手 (#1140): Core asks [biliSponsorServer], a SponsorBlock-compatible server, for the segments to skip. */
    val biliSponsor: Boolean = false,
    /** Empty until the user sets one: bsbsb.top stopped in 2026-12 (#1108). */
    val biliSponsorServer: String = "",
)

/** What 继续观看 / 观看记录 say while [TvSettings.incognito] hides them (#1151). */
const val INCOGNITO_HISTORY_NOTE = "无痕模式已开启：不再记录观看进度，已有记录暂时隐藏，在设置里关闭后恢复显示"

@Serializable
data class Health(
    val ok: Boolean = false,
    val version: String = "",
    val remoteWebUrl: String = "",
    val companionOnline: Boolean = false,
)

/** `GET /api/v1/update`: the newest release and the APK that upgrades this install in place (#304). */
@Serializable
data class TvUpdate(
    val current: String = "",
    val latest: String = "",
    val newer: Boolean = false,
    val notes: String = "",
    /** Empty when the release has no APK this box runs. */
    val asset: String = "",
)

/** `/api/v1/update/download`: [state] is "", "downloading", "ready" (the APK at [path] matched its SHA-256) or "failed". */
@Serializable
data class TvDownload(
    val state: String = "",
    val asset: String = "",
    val done: Long = 0,
    val total: Long = 0,
    val path: String = "",
    val error: String = "",
)

@Serializable
data class CompanionPeer(
    val id: String = "",
    val name: String = "",
    val host: String,
    val port: Int,
    @SerialName("ver") val version: String = "",
)

@Serializable
data class CompanionPeers(val peers: List<CompanionPeer> = emptyList())

@Serializable
data class PairRequest(val host: String, val port: Int, val code: String)

@Serializable
data class PairResult(val paired: Boolean = false, val peerId: String = "", val peerName: String = "")

@Serializable
data class SavedCompanion(
    val peerId: String = "",
    val peerName: String = "",
    val host: String = "",
    val port: Int = 0,
    val version: String = "",
    val active: Boolean = false,
    val online: Boolean = false,
    val capabilities: List<String> = emptyList(),
    val lastSyncAt: String = "",
    val hasSnapshot: Boolean = false,
    val snapshotFiles: Int = 0,
)

@Serializable
data class CompanionStatus(
    val paired: Boolean = false,
    val online: Boolean = false,
    val peerId: String = "",
    val peerName: String = "",
    val host: String = "",
    val port: Int = 0,
    val capabilities: List<String> = emptyList(),
    val lastSyncAt: String = "",
    val saved: List<SavedCompanion> = emptyList(),
)

/** `POST /api/v1/companion/sync`: how many config files and history rows came over. */
@Serializable
data class CompanionSyncResult(val files: Int = 0, val history: Int = 0)

@Serializable
data class ActivateCompanionRequest(val peerId: String)

@Serializable
data class ActivateCompanionResult(
    val ok: Boolean = false,
    val peerId: String = "",
    val peerName: String = "",
    val online: Boolean = false,
    val appliedSnapshot: Boolean = false,
    val lastSyncAt: String = "",
)

/** `GET/PUT /api/v1/webdav`: the WebDAV folder logins trade through (#779), secrets told only as set. */
@Serializable
data class WebDavView(
    val url: String = "",
    val dir: String = "",
    val user: String = "",
    val passwordSet: Boolean = false,
    val passphraseSet: Boolean = false,
)

/** `PUT /api/v1/webdav`: the fields to change; null leaves one as it is. */
@Serializable
data class WebDavPatch(
    val url: String? = null,
    val dir: String? = null,
    val user: String? = null,
    val password: String? = null,
    val passphrase: String? = null,
)

/**
 * `POST /api/v1/webdav/upload` and `/restore`: the login files and MyTV subscriptions (#1143) the folder holds, or this
 * device took in.
 */
@Serializable
data class WebDavResult(val logins: Int = 0, val tvboxSubscriptions: Int = 0)

@Serializable
data class ProxyUpdate(val proxyUrl: String)

@Serializable
data class ErrorDetail(
    val code: String = "",
    val message: String = "",
    val action: ErrorAction = ErrorAction.NONE,
    /** With code `need_verify`: a verification this device can show itself (#761). */
    val verify: VerifyChallenge? = null,
)

/**
 * A read the platform held back for its verification (internal/core/errors.go VerifyChallenge): show [pageUrl],
 * fetch [probeUrl] from it until the answer is no longer held back, then `POST /auth/{mode}/verified` and retry.
 */
@Serializable
data class VerifyChallenge(val pageUrl: String = "", val probeUrl: String = "")

@Serializable
data class ErrorBody(val error: ErrorDetail = ErrorDetail())

@Serializable
enum class ErrorAction {
    @SerialName("none") NONE,
    @SerialName("login") LOGIN,
    @SerialName("proxy") PROXY,
    @SerialName("companion") COMPANION,
    @SerialName("retry") RETRY,
}

/** `startCore` input (contract §3). */
@Serializable
data class CoreStartConfig(
    val deviceId: String,
    val deviceName: String,
    val appVersion: String,
    val systemProxy: String = "",
    val enableRemoteWeb: Boolean = true,
    val apiPort: Int = 0,
    val remotePort: Int = 0,
)

/** `startCore` output (contract §3). */
@Serializable
data class CoreEndpoint(
    val apiBaseUrl: String = "",
    val mediaBaseUrl: String = "",
    val remoteWebUrl: String = "",
    val token: String = "",
    val error: String = "",
)

/** Latest Android/TV diagnostic text shared over the LAN QR export page. */
@Serializable
data class DiagnosticsSnapshot(
    val report: String = "",
    val version: String = "",
    val platform: String = "",
    val osDetail: String = "",
    val mode: String = "",
    val updatedAt: Long = 0,
)

// ------------------------------------------------------------------ comic (Plan C / Venera)

/** Mode capability flags declared by comic & configurable plugins (`internal/plugin/types.go`). */
const val CAP_COMIC = "comic"
const val CAP_COMIC_SOURCES = "comic_sources"
const val CAP_SETTINGS = "settings"
const val CAP_PLAY_PROGRESS = "play_progress"

/** One page image in a comic chapter (`ComicPageWire`). */
@Serializable
data class ComicPage(
    val index: Int = 0,
    val url: String = "",
    val width: Int = 0,
    val height: Int = 0,
)

/** Response of `GET /api/v1/modes/{mode}/comic/chapter` (`ComicChapterWire`). */
@Serializable
data class ComicChapter(
    val bookId: String = "",
    val bookTitle: String = "",
    val chapterId: String = "",
    val title: String = "",
    val index: Int = 0,
    val total: Int = 0,
    val prevId: String = "",
    val nextId: String = "",
    val pageIndex: Int = 0,
    val pages: List<ComicPage> = emptyList(),
)

/** Body of `POST /api/v1/modes/{mode}/comic/progress` (`ComicProgressWire`). */
@Serializable
data class ComicProgress(
    val bookId: String,
    val chapterId: String,
    val chapterTitle: String = "",
    val chapterIndex: Int = 0,
    val pageIndex: Int = 0,
    val totalPages: Int = 0,
    val scrollFraction: Double = 0.0,
)

/** Value/label option for a comic source `select` setting (`comic.SettingOption`). */
@Serializable
data class ComicSettingOption(
    val value: String = "",
    val text: String = "",
)

/** Schema item for a comic source configurable setting (`comic.SettingField`). */
@Serializable
data class ComicSettingField(
    val key: String = "",
    val title: String = "",
    val type: String = "",
    val options: List<ComicSettingOption> = emptyList(),
    val default: JsonElement? = null,
)

/** Explore tab metadata exposed by a comic source (`comic.ExploreTabMeta`). */
@Serializable
data class ComicExploreTabMeta(
    val index: Int = 0,
    val title: String = "",
    val type: String = "",
)

/** One source listed in a subscribed Venera repository index (`comic.RepoSourceEntry`). */
@Serializable
data class ComicRepoSource(
    val key: String = "",
    val name: String = "",
    val fileName: String = "",
    val version: String = "",
    val description: String = "",
    val url: String = "",
)

/** A subscribed Venera `index.json` repository (`comic.RepoSubscription`). */
@Serializable
data class ComicRepoSubscription(
    val url: String = "",
    val name: String = "",
    val updatedAt: String = "",
    val sources: List<ComicRepoSource> = emptyList(),
)

/** Metadata and capabilities of an installed comic source (`comic.SourceMeta`). */
@Serializable
data class ComicSourceMeta(
    val key: String = "",
    val name: String = "",
    val version: String = "",
    val minAppVersion: String = "",
    val url: String = "",
    val siteUrl: String = "",
    val description: String = "",
    val enabled: Boolean = true,
    val allowLocal: Boolean = false,
    val networkMode: String = "",
    val proxyUrl: String = "",
    val repoUrl: String = "",
    val settingsSchema: List<ComicSettingField> = emptyList(),
    val settings: Map<String, JsonElement> = emptyMap(),
    val hasAccount: Boolean = false,
    val hasAccountLogin: Boolean = false,
    val hasCookieLogin: Boolean = false,
    val hasWebLogin: Boolean = false,
    val webLoginUrl: String = "",
    val signedIn: Boolean = false,
    val hasFavorites: Boolean = false,
    val hasExplore: Boolean = false,
    val hasCategory: Boolean = false,
    val hasSearch: Boolean = false,
    val exploreTabs: List<ComicExploreTabMeta> = emptyList(),
)

/** Response of `GET /api/v1/modes/{mode}/comic/sources` (`ComicSourcesWire`). */
@Serializable
data class ComicSourcesPayload(
    val repos: List<ComicRepoSubscription> = emptyList(),
    val sources: List<ComicSourceMeta> = emptyList(),
)

/** One bookshelf entry (`comic.ShelfEntry`). */
@Serializable
data class ComicShelfItem(
    val sourceKey: String = "",
    val comicId: String = "",
    val title: String = "",
    val cover: String = "",
    val author: String = "",
    val tags: List<String> = emptyList(),
    val lastChapterId: String = "",
    val lastChapterTitle: String = "",
    val lastChapterIndex: Int = 0,
    val lastPageIndex: Int = 0,
    val totalChapters: Int = 0,
    val latestUpdateTime: String = "",
    val hasUpdate: Boolean = false,
    val updatedAt: String = "",
    val addedAt: String = "",
)

/** Response of `GET /api/v1/modes/{mode}/comic/shelf` and `POST .../check-updates` (`ComicShelfWire`). */
@Serializable
data class ComicShelfPayload(
    val items: List<ComicShelfItem> = emptyList(),
)

@Serializable
data class ComicRepoUrlRequest(val url: String)

@Serializable
data class ComicInstallSourceRequest(
    val url: String = "",
    val script: String = "",
    val repoUrl: String = "",
    val allowLocal: Boolean = false,
)

@Serializable
data class ComicUpdateSourceRequest(
    val enabled: Boolean? = null,
    val allowLocal: Boolean? = null,
    val networkMode: String? = null,
    val proxyUrl: String? = null,
    val settings: Map<String, JsonElement>? = null,
    val callbackKey: String? = null,
)

@Serializable
data class ComicSourceAuthRequest(
    val action: String,
    val username: String = "",
    val password: String = "",
    val cookie: String = "",
    val url: String = "",
    val userAgent: String = "",
)

@Serializable
data class ComicSourceAuthResult(
    val ok: Boolean = false,
    val signedIn: Boolean = false,
    val message: String = "",
)

/** Interactive UI prompt requested by a comic source (`comic.PromptRequest`). */
@Serializable
data class ComicPromptRequest(
    val id: String = "",
    val sourceKey: String = "",
    val sourceName: String = "",
    val kind: String = "",
    val title: String = "",
    val message: String = "",
    val imageDataUrl: String = "",
    val options: List<String> = emptyList(),
    val initialIndex: Int = 0,
    val createdAt: String = "",
)

/** Non-blocking notice emitted by a comic source (`comic.PromptNotice`). */
@Serializable
data class ComicPromptNotice(
    val id: String = "",
    val sourceKey: String = "",
    val title: String = "",
    val message: String = "",
    val createdAt: String = "",
)

/** Response of `GET /api/v1/modes/{mode}/comic/prompts` (`ComicPromptsWire`). */
@Serializable
data class ComicPromptsPayload(
    val prompts: List<ComicPromptRequest> = emptyList(),
    val notices: List<ComicPromptNotice> = emptyList(),
)

/** Body of `POST /api/v1/modes/{mode}/comic/prompts/{id}` (`comic.PromptReply`). */
@Serializable
data class ComicPromptReply(
    val cancelled: Boolean = false,
    val value: String = "",
    val index: Int = 0,
)

// ------------------------------------------------------------------ plugin settings (declarative schema)

@Serializable
data class PluginSettingListItemWire(
    val id: String,
    val title: String = "",
    val subtitle: String = "",
    val badge: String = "",
    val enabled: Boolean = false,
    val hasToggle: Boolean = false,
    val removable: Boolean = false,
)

@Serializable
data class PluginSettingFieldWire(
    val key: String,
    val kind: String,
    val label: String = "",
    val description: String = "",
    val placeholder: String = "",
    val value: String = "",
    val hasSecret: Boolean = false,
    val badge: String = "",
    val boolValue: Boolean = false,
    val options: List<FilterOption> = emptyList(),
    val actionId: String = "",
    val buttonLabel: String = "",
    val items: List<PluginSettingListItemWire> = emptyList(),
)

@Serializable
data class PluginSettingsSectionWire(
    val id: String = "",
    val title: String = "",
    val description: String = "",
    val fields: List<PluginSettingFieldWire> = emptyList(),
)

@Serializable
data class PluginSettingsWire(
    val title: String = "",
    val status: String = "",
    val statusTone: String = "",
    val sections: List<PluginSettingsSectionWire> = emptyList(),
)

@Serializable
data class PluginSettingActionRequest(
    val actionId: String,
    val payload: Map<String, String> = emptyMap(),
)

@Serializable
data class PluginSettingActionResultWire(
    val message: String = "",
    val reload: Boolean = false,
    val schema: PluginSettingsWire? = null,
)
