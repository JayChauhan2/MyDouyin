package dev.margbug.mydouyin.tv.ui

import android.app.Application
import android.content.Context
import android.content.ComponentCallbacks2
import android.content.SharedPreferences
import android.content.pm.ActivityInfo
import android.net.wifi.WifiManager
import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import coil3.ImageLoader
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.AISearchResponse
import dev.margbug.mydouyin.tv.core.AddSourceRequest
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.CAP_COMIC
import dev.margbug.mydouyin.tv.core.CAP_COMIC_SOURCES
import dev.margbug.mydouyin.tv.core.CAP_SETTINGS
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.CollectFolder
import dev.margbug.mydouyin.tv.core.CollectFolderCreate
import dev.margbug.mydouyin.tv.core.ComicChapter
import dev.margbug.mydouyin.tv.core.ComicProgress
import dev.margbug.mydouyin.tv.core.ComicPromptNotice
import dev.margbug.mydouyin.tv.core.ComicPromptReply
import dev.margbug.mydouyin.tv.core.ComicPromptsPayload
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CompanionPeer
import dev.margbug.mydouyin.tv.core.CompanionStatus
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.runningAbi
import dev.margbug.mydouyin.tv.core.CoreEvent
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.CoreRuntime
import dev.margbug.mydouyin.tv.core.CoreStart
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.DmConversation
import dev.margbug.mydouyin.tv.core.DmThread
import dev.margbug.mydouyin.tv.core.DiagnosticsSnapshot
import dev.margbug.mydouyin.tv.core.DiskEntry
import dev.margbug.mydouyin.tv.core.DownloadItem
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.ErrorAction
import dev.margbug.mydouyin.tv.core.ErrorDetail
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.LiveGroup
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.NativeCrash
import dev.margbug.mydouyin.tv.core.NativeReverseBridge
import dev.margbug.mydouyin.tv.core.PairRequest
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.PluginSettingsWire
import dev.margbug.mydouyin.tv.core.PostBody
import dev.margbug.mydouyin.tv.core.QrStart
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.ReadProgress
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.core.SavedAccount
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.core.SuggestResponse
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.TvboxSources
import dev.margbug.mydouyin.tv.core.VerifyChallenge
import dev.margbug.mydouyin.tv.core.WATCH_LATER_FOLDER
import dev.margbug.mydouyin.tv.core.WebDavPatch
import dev.margbug.mydouyin.tv.core.WebDavView
import dev.margbug.mydouyin.tv.core.WebLoginSite
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.creatorAuthorId
import dev.margbug.mydouyin.tv.core.episodeIndex
import dev.margbug.mydouyin.tv.core.hongguoReservationOnline
import dev.margbug.mydouyin.tv.core.hongguoSubscribeItemId
import dev.margbug.mydouyin.tv.core.isDouyinShortVideo
import dev.margbug.mydouyin.tv.core.isDynamicPostCard
import dev.margbug.mydouyin.tv.core.isPhotoNote
import dev.margbug.mydouyin.tv.core.isHongguoReservation
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.core.pickId
import dev.margbug.mydouyin.tv.image.CoverImages
import dev.margbug.mydouyin.tv.player.AudioLaneKind
import dev.margbug.mydouyin.tv.player.PREF_MOBILE_DATA_MAX_HEIGHT
import dev.margbug.mydouyin.tv.player.mobileDataCap
import dev.margbug.mydouyin.tv.player.onMobileData
import dev.margbug.mydouyin.tv.player.AudioPlaybackService
import dev.margbug.mydouyin.tv.player.AudioTrack
import dev.margbug.mydouyin.tv.player.PhoneAudioManager
import dev.margbug.mydouyin.tv.player.EMBEDDED_AUDIO_TRACK_PREFIX
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.READER_AUDIO_DEFAULT_TONE_ID
import dev.margbug.mydouyin.tv.player.READER_AUDIO_SPEEDS
import dev.margbug.mydouyin.tv.player.ReaderAudioController
import dev.margbug.mydouyin.tv.player.StepSessionPlayer
import dev.margbug.mydouyin.tv.player.albumQueue
import dev.margbug.mydouyin.tv.player.feedQueue
import dev.margbug.mydouyin.tv.player.isLowRamDevice
import dev.margbug.mydouyin.tv.player.skipsSponsors
import dev.margbug.mydouyin.tv.player.listenTitleFor
import dev.margbug.mydouyin.tv.player.metadata
import dev.margbug.mydouyin.tv.player.normalizeReaderAudioSpeed
import dev.margbug.mydouyin.tv.player.saveVideo
import dev.margbug.mydouyin.tv.player.sessionShareUrl
import dev.margbug.mydouyin.tv.player.shareIntent
import dev.margbug.mydouyin.tv.player.videoDownloadRefusal
import dev.margbug.mydouyin.tv.player.videoFileName
import dev.margbug.mydouyin.tv.player.watchedEpisodeIds
import dev.margbug.mydouyin.tv.player.withWatched
import dev.margbug.mydouyin.tv.remote.Effect
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.OpenAction
import dev.margbug.mydouyin.tv.remote.RemoteMachine
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.Transition
import dev.margbug.mydouyin.tv.remote.TvUpDownKeyBehavior
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.remote.loadTvUpDownKeyBehavior
import dev.margbug.mydouyin.tv.remote.openActionFor
import dev.margbug.mydouyin.tv.remote.saveTvUpDownKeyBehavior
import dev.margbug.mydouyin.tv.DeepLink
import dev.margbug.mydouyin.tv.ui.phone.DouyinGridAspect
import dev.margbug.mydouyin.tv.ui.phone.DownloadsStore
import dev.margbug.mydouyin.tv.ui.phone.EpisodeSwitchCue
import dev.margbug.mydouyin.tv.ui.phone.PhoneOverlayPrefs
import dev.margbug.mydouyin.tv.ui.phone.offlineEpisodes
import dev.margbug.mydouyin.tv.ui.phone.pendingEpisode
import dev.margbug.mydouyin.tv.ui.phone.PhoneNavStack
import dev.margbug.mydouyin.tv.ui.phone.PhoneRoute
import dev.margbug.mydouyin.tv.ui.theme.AppThemeMode
import java.io.File
import java.util.Calendar
import kotlin.math.abs
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** A value fetched from the core. */
sealed interface Load<out T> {
    data object Loading : Load<Nothing>
    data class Ready<T>(val value: T) : Load<T>
    data class Failed(val error: ErrorDetail) : Load<Nothing>
}

val <T> Load<T>.valueOrNull: T? get() = (this as? Load.Ready)?.value

sealed interface CoreUi {
    data object Starting : CoreUi
    data object Ready : CoreUi
    data class Missing(val reason: String) : CoreUi
    data class Failed(val message: String) : CoreUi
    /** The last start killed the process (#224); [report] is CoreRuntime.previousCrash's. */
    data class Crashed(val report: String) : CoreUi
}

/** Content panes reachable from the rail; a channel's own kind decides how [FEED] renders. */
enum class Page { FEED, SEARCH, HISTORY, SETTINGS, COMPANION }

data class FeedState(
    val load: Load<FeedPage> = Load.Loading,
    val filter: Map<String, String> = emptyMap(),
    val loadingMore: Boolean = false,
    /** A first page is being re-fetched behind the one on screen. */
    val refreshing: Boolean = false,
    val hongguoThemes: FilterGroup? = null,
    /** The page a new filter replaces: its filter rows stay up, focus and all, while the next loads (#1162). */
    val previous: FeedPage? = null,
)

data class CommentsState(
    val sessionKey: String = "",
    val load: Load<CommentPage> = Load.Loading,
    val loadingMore: Boolean = false,
    val loadMoreError: String? = null,
)

/** 抖音私信 (#703): the inbox, and the conversation open over it. */
data class DmUi(
    val inbox: Load<List<DmConversation>> = Load.Loading,
    val refreshing: Boolean = false,
    val thread: DmThreadUi? = null,
)

data class DmThreadUi(
    val conversation: DmConversation,
    val load: Load<DmThread> = Load.Loading,
    val refreshing: Boolean = false,
)

/** The one video download running (#742): the session it came from, and how far, 0..1 or -1 while the size is unknown. */
data class VideoDownload(val sessionId: String, val title: String, val progress: Float = -1f)

/** Second-level replies under one loaded comment; [page] is what the core paged in, null until first fetched. */
data class ReplyThread(
    val expanded: Boolean = false,
    val page: CommentPage? = null,
    val loading: Boolean = false,
    val error: String? = null,
    /** Douyin's verification of the failed page, which this device can pass itself (#761). */
    val verify: VerifyChallenge? = null,
)

/** A [VerifyChallenge] being shown, and what to run once it is passed. */
internal data class VerificationUi(
    val mode: Mode,
    val challenge: VerifyChallenge,
    val retry: () -> Unit,
    val passing: Boolean = false,
    val onDismiss: () -> Unit = {},
)

/** Reply threads of one comment list, keyed by [replyThreadKey]; a new [sessionKey] starts empty. */
data class ReplyThreads(val sessionKey: String = "", val threads: Map<String, ReplyThread> = emptyMap())

/** Matches the comment list's item key, so a thread stays with its row as later pages append. */
internal fun replyThreadKey(index: Int, comment: Comment) = "${comment.id}:$index"

/** Inline previews are the whole thread only when the core sent every reply along with the comment. */
internal fun needsReplyFetch(comment: Comment) = comment.id.isNotBlank() && comment.replyCount > comment.replies.size

/** Collection history uses the series ID, but comments and actions target the playing video. */
internal fun commentTargetId(session: PlaySession): String {
    val epId = session.episodes.firstOrNull { it.index == session.currentEpisodeIndex }?.id?.trim().orEmpty()
    if (epId.isEmpty()) return session.id
    return when (session.source) {
        Mode.HONGGUO -> if (session.id.isEmpty()) session.id else "${session.id}:$epId"
        Mode.DOUYIN -> epId
        Mode.BILI -> if (epId.startsWith("ep") || epId.startsWith("BV", ignoreCase = true)) epId else session.id
        else -> session.id
    }
}

internal fun commentSessionKey(session: PlaySession): String =
    "${session.sessionId}|${session.source.id}|${commentTargetId(session)}"

internal fun mergeCommentPage(base: CommentPage, next: CommentPage): CommentPage {
    val seen = base.items.mapTo(HashSet(base.items.size + next.items.size)) { it.id }
    val fresh = next.items.filter { it.id.isEmpty() || seen.add(it.id) }
    val items = if (fresh.isEmpty()) base.items else base.items + fresh
    val nextCursor = next.nextCursor
    val hasMore = next.hasMore && nextCursor.isNotEmpty() && nextCursor != base.nextCursor
    return CommentPage(items = items, nextCursor = nextCursor, hasMore = hasMore)
}

enum class ShortDrawerTab(val label: String) { EPISODES("选集"), RELATED("相关作品"), COMMENTS("评论") }

data class DetailUi(val card: MediaCard, val load: Load<Detail> = Load.Loading, val routeId: String = "", val group: Int = 0)

data class DynamicPostUi(
    val card: MediaCard,
    val selectedImageIndex: Int = 0,
    val fullscreenImage: Boolean = false,
    val body: PostBody? = null,
)

/** Computes the initial episode/chapter group so DetailScreen opens on the resumed chapter's range. */
internal fun initialDetailGroup(det: Detail, routeId: String = det.resumeRouteId): Int {
    val resolvedRouteId = routeId.ifEmpty { det.routes.firstOrNull()?.id.orEmpty() }
    val episodes = (det.routes.firstOrNull { it.id == resolvedRouteId } ?: det.routes.firstOrNull())?.episodes.orEmpty()
    if (episodes.isEmpty()) return 0
    val pos = episodes.indexOfFirst { it.index == det.resumeEpisodeIndex }
    val targetIndex = if (pos >= 0) pos else det.resumeEpisodeIndex.coerceAtLeast(0)
    val maxGroup = ((episodes.size - 1) / EPISODES_PER_GROUP).coerceAtLeast(0)
    return (targetIndex / EPISODES_PER_GROUP).coerceIn(0, maxGroup)
}

data class CreatorUi(
    val source: Mode,
    val authorId: String,
    val initialName: String = "",
    val initialAvatar: String = "",
    val initialSubtitle: String = "",
    val followedOverride: Boolean? = null,
    val followBusy: Boolean = false,
) {
    val channel: String get() = "author:$authorId"
}

/** Reading position anchor within a chapter: paragraph index + character offset in normalized paragraph text. */
data class ReaderAnchor(val paragraphIndex: Int = 0, val charOffset: Int = 0)

/** The book open in the reader; [top] is the paragraph to resume at once [chapter] shows ([READER_AT_END]: its last page). */
data class ReaderUi(
    val book: MediaCard,
    val chapter: Load<ReadChapter>,
    val top: Int = 0,
    val topCharOffset: Int = 0,
    val gen: Int = 0,
)

/** In-reader chapter TOC state, preserving manual scroll offset and sort order within the same book session. */
data class ReaderTocUi(
    val bookId: String,
    val load: Load<List<Episode>> = Load.Loading,
    val reversed: Boolean = false,
    val firstVisibleIndex: Int = 0,
    val firstVisibleOffset: Int = 0,
    val hasManualScroll: Boolean = false,
)

const val READER_AT_END = -1
const val READER_FONT_MIN = 20
const val READER_FONT_MAX = 44
const val READER_FONT_DEFAULT = 28
const val READER_TOUCH_FONT_MIN = 14
const val READER_TOUCH_FONT_MAX = 36
const val READER_TOUCH_FONT_DEFAULT = 18

internal enum class HongguoStart(val channel: String, val label: String) {
    SWIPE("recommend", "刷剧"), DISCOVER("discover", "推荐"), RANK("rank", "榜单"), RECENT("track", "最近观看"),
}

private const val PREF_HONGGUO_START = "hongguoStart"
private const val PREF_HONGGUO_LIST = "hongguoList"
private const val PREF_YOUTUBE_LIST = "youtubeList"
private const val PREF_YOUTUBE_HIDE_SHORTS = "youtubeHideShorts"
private const val PREF_YOUTUBE_SPONSOR_BLOCK = "youtubeSponsorBlock"
private const val PREF_SHORT_COVERS_LARGE = "shortCoversLarge"
private const val PREF_DOUYIN_RECOMMEND_GRID = "douyinRecommendGrid"
private const val PREF_DOUYIN_GRID_ASPECT = "douyinGridAspect"
private const val PREF_COMMENT_SWIPE_GESTURES = "commentSwipeGestures"
private const val PREF_DOUYIN_RECOMMEND_HIDES_LIVE = "douyinRecommendHidesLive"
private const val PREF_DOUYIN_RECOMMEND_ORIENT = "douyinRecommendOrient"

/** 推荐 fetches past pages its filters leave empty until this many cards in a row are left out (the desktop's 连续过滤暂停上限, #1101). */
internal const val DOUYIN_FILTERED_RUN_CAP = 30

/** 推荐画幅 (#1101, the phone's #1037): which shape of video Douyin 推荐 keeps. */
internal enum class DouyinRecommendOrient(val key: String, val label: String) {
    ALL("all", "不限"),
    PORTRAIT("portrait", "仅竖屏"),
    LANDSCAPE("landscape", "仅横屏"),
    ;

    /** A video's shape is its own width and height; a live room, a video of no known size and a square one always stay. */
    fun rejects(card: MediaCard): Boolean {
        if (this == ALL || card.isLive) return false
        val w = card.extra["videoWidth"]?.jsonPrimitive?.intOrNull ?: return false
        val h = card.extra["videoHeight"]?.jsonPrimitive?.intOrNull ?: return false
        return if (this == PORTRAIT) w > h else h > w
    }

    companion object {
        fun of(key: String?): DouyinRecommendOrient = entries.firstOrNull { it.key == key } ?: ALL
    }
}
private const val PREF_DOUYIN_AUTO_LANDSCAPE = "douyinAutoLandscape"
private const val PREF_DOUYIN_LANDSCAPE_HIDES_INFO = "douyinLandscapeHidesInfo"
private const val PREF_TABLET_SIDEBAR_COLLAPSED = "tabletSidebarCollapsed"

/** The id of 媒体库's 稍后观看 shelf (yt.BrowseWatchLater). */
internal const val YOUTUBE_WATCH_LATER = "VLWL"

/** The id of 媒体库's 观看记录 shelf (yt.BrowseHistory). */
internal const val YOUTUBE_HISTORY = "FEhistory"

/** The modes [TvSettings.refreshOnEnter] loads anew each time one is switched to (#1154). */
internal val REFRESH_ON_ENTER = setOf(Mode.DOUYIN, Mode.HONGGUO, Mode.TIKTOK)

/** YouTube's 订阅 tab, whose filters are shorts=hide and channel=<ID> (#758). */
internal const val YOUTUBE_SUBS = "subs"
internal const val PREF_THEME_MODE = "themeMode"
internal const val PREF_TOUCH_ORIENTATION = "touchOrientation"
internal const val PREF_TV_PLAYER_CLOCK = "tvPlayerClock"
internal const val PREF_TV_SHORT_PROGRESS_HIDDEN = "tvShortProgressHidden"
internal const val PREF_INTERFACE_MODE = "interfaceMode"

/** Which interface shows: the detected one, or the one 设置 › 界面模式 forces (#898). */
enum class InterfaceMode(val id: String, val label: String, val hint: String) {
    AUTO("auto", "自动适配", "按设备自动选择触屏或 TV 界面"),
    TOUCH("touch", "触屏模式", "手机与平板的触屏界面"),
    TV("tv", "TV 遥控模式", "大屏遥控界面，也支持触屏点按");

    fun isTv(detected: Boolean): Boolean = when (this) {
        AUTO -> detected
        TOUCH -> false
        TV -> true
    }

    companion object {
        fun fromId(id: String?): InterfaceMode = entries.firstOrNull { it.id == id } ?: AUTO
        fun next(cur: InterfaceMode): InterfaceMode = entries[(cur.ordinal + 1) % entries.size]
    }
}

enum class TouchScreenOrientation(val id: String, val label: String) {
    AUTO("auto", "自动"),
    PORTRAIT("portrait", "默认竖屏"),
    LANDSCAPE("landscape", "默认横屏");

    fun baseActivityOrientation(): Int = when (this) {
        AUTO -> ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        PORTRAIT -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT
        LANDSCAPE -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
    }

    companion object {
        fun fromId(id: String?): TouchScreenOrientation = entries.firstOrNull { it.id == id } ?: AUTO
        fun next(cur: TouchScreenOrientation): TouchScreenOrientation = entries[(cur.ordinal + 1) % entries.size]
    }
}

enum class TvPlayerClockMode(val id: String, val label: String) {
    OFF("off", "不显示"),
    WITH_CONTROLS("controls", "按确认键显示"),
    ALWAYS("always", "始终显示");

    companion object {
        fun fromId(id: String?): TvPlayerClockMode = entries.firstOrNull { it.id == id } ?: WITH_CONTROLS
        fun next(cur: TvPlayerClockMode): TvPlayerClockMode = entries[(cur.ordinal + 1) % entries.size]
    }
}

internal fun loadTouchOrientation(prefs: SharedPreferences): TouchScreenOrientation =
    TouchScreenOrientation.fromId(prefs.getString(PREF_TOUCH_ORIENTATION, null))

internal fun loadTvPlayerClockMode(prefs: SharedPreferences): TvPlayerClockMode =
    TvPlayerClockMode.fromId(prefs.getString(PREF_TV_PLAYER_CLOCK, null))

internal fun loadThemeMode(prefs: SharedPreferences): AppThemeMode =
    AppThemeMode.fromId(prefs.getString(PREF_THEME_MODE, null))

/** Phones default to SYSTEM (跟随系统) while TV boxes keep DARK default for dark-room viewing. */
internal fun loadThemeMode(prefs: SharedPreferences, isTv: Boolean): AppThemeMode {
    val saved = prefs.getString(PREF_THEME_MODE, null)
    return if (saved != null) AppThemeMode.fromId(saved)
    else if (isTv) AppThemeMode.DARK else AppThemeMode.SYSTEM
}

internal fun saveThemeMode(prefs: SharedPreferences, mode: AppThemeMode): AppThemeMode {
    prefs.edit().putString(PREF_THEME_MODE, mode.id).apply()
    return mode
}

internal const val READER_PREF_PAPER_THEME = "paperTheme"

internal fun loadReaderPaperTheme(prefs: SharedPreferences): dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme? =
    dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme.fromId(prefs.getString(READER_PREF_PAPER_THEME, null))

internal fun saveReaderPaperTheme(
    prefs: SharedPreferences,
    theme: dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme,
): dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme {
    prefs.edit().putString(READER_PREF_PAPER_THEME, theme.id).apply()
    return theme
}

internal const val READER_PREF_FONT_SP = "fontSp"
internal const val READER_PREF_WIDTH_PRESET = "widthPreset"
internal const val READER_PREF_MODE = "readerMode"
internal const val READER_PREF_LINE_HEIGHT = "lineHeight"
internal const val READER_PREF_PAGE_TRANSITION = "pageTransition"
internal const val READER_PREF_ANTI_MISTOUCH = "antiMistouch"
internal const val READER_PREF_AUTO_SCROLL = "autoScrollSpeed"
internal const val READER_PREF_AUDIO_TONE_ID = "audioToneId"
internal const val READER_PREF_AUDIO_SPEED = "audioSpeed"
internal const val READER_PREF_AUDIO_STREAM_TTS = "audioStreamTts"
internal const val READER_PREF_ANCHOR_PREFIX = "anchor_"

enum class ReaderMode(val id: String, val label: String) {
    PAGED("paged", "分页"),
    SCROLL("scroll", "滚动");

    companion object {
        val DEFAULT = PAGED
        fun fromId(id: String?): ReaderMode = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

enum class ReaderPageTransition(val id: String, val label: String) {
    NONE("none", "无"),
    SLIDE("slide", "平移");

    companion object {
        val DEFAULT = SLIDE
        fun fromId(id: String?): ReaderPageTransition = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

enum class ReaderLineHeight(val id: String, val label: String, val multiplier: Float) {
    COMPACT("1.4", "1.4×", 1.4f),
    COMFY("1.6", "1.6×", 1.6f),
    STANDARD("1.8", "1.8×", 1.8f),
    LOOSE("2.0", "2.0×", 2.0f);

    companion object {
        val DEFAULT = STANDARD
        fun fromId(id: String?): ReaderLineHeight = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

enum class ReaderAutoScrollSpeed(val id: String, val label: String, val dpPerSec: Float) {
    OFF("off", "关闭", 0f),
    SLOW("slow", "慢", 32f),
    MEDIUM("medium", "中", 58f),
    FAST("fast", "快", 96f);

    companion object {
        val DEFAULT = OFF
        fun fromId(id: String?): ReaderAutoScrollSpeed = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

data class ReaderFontBounds(val minSp: Int, val maxSp: Int, val defaultSp: Int) {
    fun load(savedSp: Int?): Int = (savedSp ?: defaultSp).coerceIn(minSp, maxSp)
    fun step(currentSp: Int, delta: Int): Int = (currentSp + delta).coerceIn(minSp, maxSp)
}

fun readerFontBounds(isTv: Boolean): ReaderFontBounds =
    if (isTv) ReaderFontBounds(READER_FONT_MIN, READER_FONT_MAX, READER_FONT_DEFAULT)
    else ReaderFontBounds(READER_TOUCH_FONT_MIN, READER_TOUCH_FONT_MAX, READER_TOUCH_FONT_DEFAULT)

/** Single-side horizontal margin presets for the reader on phones/tablets and 10-foot TVs. */
enum class ReaderWidth(
    val id: String,
    val label: String,
    private val touchListPaddingDp: Int,
    private val tvListPaddingDp: Int,
) {
    WIDE("wide", "宽", touchListPaddingDp = 0, tvListPaddingDp = 8),
    MEDIUM("medium", "适中", touchListPaddingDp = 8, tvListPaddingDp = 72),
    NARROW("narrow", "窄", touchListPaddingDp = 28, tvListPaddingDp = 144);

    fun outerHorizontalPaddingDp(isTv: Boolean): Int = if (isTv) 48 else 16

    fun listHorizontalPaddingDp(isTv: Boolean): Int = if (isTv) tvListPaddingDp else touchListPaddingDp

    fun totalHorizontalPaddingDp(isTv: Boolean): Int = outerHorizontalPaddingDp(isTv) + listHorizontalPaddingDp(isTv)

    companion object {
        val DEFAULT = MEDIUM

        fun fromId(id: String?): ReaderWidth = entries.firstOrNull { it.id == id } ?: DEFAULT
    }
}

internal fun isTvDevice(context: Context): Boolean = detectIsTvDevice(context)

internal fun loadReaderFontSp(prefs: SharedPreferences, isTv: Boolean): Int {
    val bounds = readerFontBounds(isTv)
    val saved = if (prefs.contains(READER_PREF_FONT_SP)) prefs.getInt(READER_PREF_FONT_SP, bounds.defaultSp) else null
    return bounds.load(saved)
}

internal fun saveReaderFontSp(prefs: SharedPreferences, currentSp: Int, delta: Int, isTv: Boolean): Int {
    val next = readerFontBounds(isTv).step(currentSp, delta)
    prefs.edit().putInt(READER_PREF_FONT_SP, next).apply()
    return next
}

internal fun loadReaderWidth(prefs: SharedPreferences): ReaderWidth =
    ReaderWidth.fromId(prefs.getString(READER_PREF_WIDTH_PRESET, null))

internal fun saveReaderWidth(prefs: SharedPreferences, width: ReaderWidth): ReaderWidth {
    prefs.edit().putString(READER_PREF_WIDTH_PRESET, width.id).apply()
    return width
}

internal fun loadReaderMode(prefs: SharedPreferences): ReaderMode =
    ReaderMode.fromId(prefs.getString(READER_PREF_MODE, null))

internal fun saveReaderMode(prefs: SharedPreferences, mode: ReaderMode): ReaderMode {
    prefs.edit().putString(READER_PREF_MODE, mode.id).apply()
    return mode
}

internal fun loadReaderLineHeight(prefs: SharedPreferences): ReaderLineHeight =
    ReaderLineHeight.fromId(prefs.getString(READER_PREF_LINE_HEIGHT, null))

internal fun saveReaderLineHeight(prefs: SharedPreferences, lineHeight: ReaderLineHeight): ReaderLineHeight {
    prefs.edit().putString(READER_PREF_LINE_HEIGHT, lineHeight.id).apply()
    return lineHeight
}

internal fun loadReaderPageTransition(prefs: SharedPreferences): ReaderPageTransition =
    ReaderPageTransition.fromId(prefs.getString(READER_PREF_PAGE_TRANSITION, null))

internal fun saveReaderPageTransition(prefs: SharedPreferences, transition: ReaderPageTransition): ReaderPageTransition {
    prefs.edit().putString(READER_PREF_PAGE_TRANSITION, transition.id).apply()
    return transition
}

internal fun loadReaderAntiMistouch(prefs: SharedPreferences): Boolean =
    prefs.getBoolean(READER_PREF_ANTI_MISTOUCH, true)

internal fun saveReaderAntiMistouch(prefs: SharedPreferences, enabled: Boolean): Boolean {
    prefs.edit().putBoolean(READER_PREF_ANTI_MISTOUCH, enabled).apply()
    return enabled
}

internal fun loadReaderAutoScrollSpeed(prefs: SharedPreferences): ReaderAutoScrollSpeed =
    ReaderAutoScrollSpeed.fromId(prefs.getString(READER_PREF_AUTO_SCROLL, null))

internal fun saveReaderAutoScrollSpeed(prefs: SharedPreferences, speed: ReaderAutoScrollSpeed): ReaderAutoScrollSpeed {
    prefs.edit().putString(READER_PREF_AUTO_SCROLL, speed.id).apply()
    return speed
}

internal fun loadReaderAudioToneId(prefs: SharedPreferences): Long =
    prefs.getLong(READER_PREF_AUDIO_TONE_ID, READER_AUDIO_DEFAULT_TONE_ID)
        .takeIf { it > 0L } ?: READER_AUDIO_DEFAULT_TONE_ID

internal fun saveReaderAudioToneId(prefs: SharedPreferences, toneId: Long): Long {
    val safe = if (toneId > 0L) toneId else READER_AUDIO_DEFAULT_TONE_ID
    prefs.edit().putLong(READER_PREF_AUDIO_TONE_ID, safe).apply()
    return safe
}

internal fun loadReaderAudioSpeed(prefs: SharedPreferences): Float =
    normalizeReaderAudioSpeed(prefs.getFloat(READER_PREF_AUDIO_SPEED, 1.0f))

internal fun saveReaderAudioSpeed(prefs: SharedPreferences, speed: Float): Float {
    val safe = normalizeReaderAudioSpeed(speed)
    prefs.edit().putFloat(READER_PREF_AUDIO_SPEED, safe).apply()
    return safe
}

internal fun loadReaderAudioStreamTts(prefs: SharedPreferences): Boolean =
    prefs.getBoolean(READER_PREF_AUDIO_STREAM_TTS, false)

internal fun saveReaderAudioStreamTts(prefs: SharedPreferences, enabled: Boolean): Boolean {
    prefs.edit().putBoolean(READER_PREF_AUDIO_STREAM_TTS, enabled).apply()
    return enabled
}

internal fun saveReaderAnchor(prefs: SharedPreferences, bookId: String, itemId: String, anchor: ReaderAnchor) {
    if (bookId.isEmpty() || itemId.isEmpty()) return
    prefs.edit()
        .putString("$READER_PREF_ANCHOR_PREFIX$bookId", "$itemId|${anchor.paragraphIndex.coerceAtLeast(0)}|${anchor.charOffset.coerceAtLeast(0)}")
        .apply()
}

internal fun loadReaderCharOffset(prefs: SharedPreferences, bookId: String, itemId: String, paragraphIndex: Int): Int {
    if (bookId.isEmpty() || itemId.isEmpty()) return 0
    val raw = prefs.getString("$READER_PREF_ANCHOR_PREFIX$bookId", null) ?: return 0
    val parts = raw.split('|')
    if (parts.size != 3) return 0
    val savedItemId = parts[0]
    val savedParagraph = parts[1].toIntOrNull() ?: return 0
    val savedChar = parts[2].toIntOrNull() ?: return 0
    return if (savedItemId == itemId && savedParagraph == paragraphIndex) savedChar.coerceAtLeast(0) else 0
}

internal fun MediaCard.reservationOnly() = extra["reservationOnly"] == JsonPrimitive(true)

/** Where a touch tap on a card goes (iOS `MediaCard.destination` and `player`). */
internal enum class PhoneCardRoute { DYNAMIC_POST, CREATOR, LIVE_PLAYER, DETAIL, SHORT_FEED, READER, LONG_PLAYER }

/**
 * Text-readable novel sources: the built-in novel modes plus book-reader plugins.
 * Q&A / article feed plugins (`layout == "feed"`, e.g. MyZhihu) are NOT novel readers
 * and route through [isFeedLayoutMode] to the vertical Zhihu Q&A detail screen instead.
 */
internal fun isReadableSource(source: Mode): Boolean =
    source == Mode.FANQIE || source == Mode.WEREAD || source.id == "weread" || source.id == "mywxread"

/** Single-column Q&A / article feed plugins (`layout: "feed"`, e.g. MyZhihu). */
internal fun isFeedLayoutMode(source: Mode, info: ModeInfo? = null): Boolean =
    info?.isFeedLayout == true || source.id == "zhihu" || source.id == "myzhihu"

internal fun MediaCard.isVideoContentKind(): Boolean =
    extra["contentKind"]?.jsonPrimitive?.contentOrNull.equals("video", ignoreCase = true)

internal fun phoneCardRouteFor(card: MediaCard, modeInfo: ModeInfo? = null): PhoneCardRoute = when {
    card.isUserCard -> PhoneCardRoute.CREATOR
    card.isLive || card.source == Mode.LIVE -> PhoneCardRoute.LIVE_PLAYER
    isFeedLayoutMode(card.source, modeInfo) ->
        if (card.isVideoContentKind()) PhoneCardRoute.LONG_PLAYER else PhoneCardRoute.DETAIL
    card.isDynamicPostCard -> PhoneCardRoute.DYNAMIC_POST
    card.isCollection -> PhoneCardRoute.DETAIL
    card.source == Mode.DOUYIN || card.source == Mode.TIKTOK || card.source == Mode.HONGGUO -> PhoneCardRoute.SHORT_FEED
    isReadableSource(card.source) && card.isVideoContentKind() -> PhoneCardRoute.LONG_PLAYER
    isReadableSource(card.source) -> PhoneCardRoute.READER
    card.source == Mode.XIMALAYA || card.source == Mode.BILI || card.source == Mode.YOUTUBE ||
        card.source == Mode.RENREN || card.source == Mode.TVBOX || card.source == Mode.DONGPIAN -> PhoneCardRoute.LONG_PLAYER
    // Plugin modes keep the shared rules.
    else -> when (openActionFor(card)) {
        OpenAction.DYNAMIC_POST -> PhoneCardRoute.DYNAMIC_POST
        OpenAction.CREATOR -> PhoneCardRoute.CREATOR
        OpenAction.LIVE_PLAYER -> PhoneCardRoute.LIVE_PLAYER
        OpenAction.SHORT_FEED -> PhoneCardRoute.SHORT_FEED
        OpenAction.LONG_PLAYER -> PhoneCardRoute.LONG_PLAYER
        OpenAction.DETAIL -> PhoneCardRoute.DETAIL
    }
}

/** The layer a touch page chain starts from: players, readers and modals return to it. */
private tailrec fun phoneChainRoot(state: RemoteState): RemoteState = when (state) {
    is RemoteState.Modal -> phoneChainRoot(state.returnTo)
    is RemoteState.LongPlayer -> phoneChainRoot(state.returnTo)
    is RemoteState.ShortFeed -> phoneChainRoot(state.returnTo)
    is RemoteState.Reader -> phoneChainRoot(state.returnTo)
    else -> state
}

internal sealed interface EndOfPlaybackAction {
    data object None : EndOfPlaybackAction
    data class Episode(val index: Int) : EndOfPlaybackAction
    data class NextCard(val card: MediaCard, val seasonTransition: Boolean) : EndOfPlaybackAction
    data object ShortQueueNext : EndOfPlaybackAction
    data object ShowLastEpisodeToast : EndOfPlaybackAction
}

private fun PlaySession.nextEpisode(): Episode? {
    val pos = episodes.indexOfFirst { it.index == currentEpisodeIndex }
    return if (pos >= 0) {
        episodes.getOrNull(pos + 1)
    } else {
        episodes.firstOrNull { it.index > currentEpisodeIndex }
    }
}

private fun PlaySession.playableNextCard(): MediaCard? = nextCard?.takeIf { next ->
    !next.reservationOnly() &&
        !(next.source == source && next.id == id && next.episodeIndex == currentEpisodeIndex)
}

internal fun prefetchKey(r: PlayRequest): String =
    "${r.source.id}|${r.id}|${r.routeId}|${r.episodeIndex}|${r.episodeId}|${r.quality}|${r.audioQuality}|${r.audioTrack}"

internal fun nextPrefetchRequest(
    session: PlaySession?,
    request: PlayRequest?,
    queue: PlaybackQueue?,
    queuedRequest: (MediaCard) -> PlayRequest,
    embeddedFeed: Boolean,
): PlayRequest? {
    // The embedded feed's next page is always its next card (iOS `.dramaRecommend`).
    if (session != null && !embeddedFeed) {
        if (session.episodes.size > 1) {
            val nextEp = session.nextEpisode()
            if (nextEp != null && request != null) {
                return request.copy(episodeIndex = nextEp.index, episodeId = nextEp.id)
            }
        }
        session.playableNextCard()?.let { return queuedRequest(it) }
    }
    val next = queue?.cards?.getOrNull(queue.index + 1) ?: return null
    return queuedRequest(next)
}

internal fun nextPlaybackAfterEnd(
    session: PlaySession,
    isShortFeed: Boolean,
    autoplayNext: Boolean,
): EndOfPlaybackAction {
    val nextEp = session.nextEpisode()
    val playableNextCard = session.playableNextCard()
    if (isShortFeed) {
        if (nextEp != null) return EndOfPlaybackAction.Episode(nextEp.index)
        if (autoplayNext && playableNextCard != null) {
            return EndOfPlaybackAction.NextCard(
                card = playableNextCard,
                seasonTransition = playableNextCard.source == session.source && playableNextCard.id != session.id,
            )
        }
        return if (session.episodes.size > 1) EndOfPlaybackAction.ShowLastEpisodeToast else EndOfPlaybackAction.ShortQueueNext
    }
    if (!autoplayNext && session.routes.none { it.id == "collection" && it.active }) return EndOfPlaybackAction.None
    if (nextEp != null) return EndOfPlaybackAction.Episode(nextEp.index)
    if (playableNextCard != null) {
        return EndOfPlaybackAction.NextCard(
            card = playableNextCard,
            seasonTransition = playableNextCard.source == session.source && playableNextCard.id != session.id,
        )
    }
    return EndOfPlaybackAction.None
}

/**
 * With 自动连播 off, a single short video on a phone starts over at its end instead of moving on (iOS: shorts
 * loop like the apps they come from); dramas, series with a next card and live rooms keep advancing.
 */
internal fun loopsOnPhone(session: PlaySession): Boolean =
    !session.isLive && session.episodes.size <= 1 && session.source != Mode.HONGGUO && session.playableNextCard() == null

/** Previous episode metadata for cross-episode horizontal rewind in 红果 dramas (#1258). */
internal data class PreviousEpisodeInfo(val episode: Episode, val number: Int) {
    val durationMs: Long get() = episode.durationSec.coerceAtLeast(0) * 1000L
}

internal fun previousEpisodeInfo(session: PlaySession?): PreviousEpisodeInfo? {
    if (session == null || session.source != Mode.HONGGUO || session.episodes.size <= 1) return null
    val pos = session.episodes.indexOfFirst { it.index == session.currentEpisodeIndex }
    if (pos <= 0) return null
    return PreviousEpisodeInfo(episode = session.episodes[pos - 1], number = pos)
}

/** The background audio the dock orb and the tablet mini bar show and control. */
internal interface BackgroundAudio {
    val session: PlaySession?
    val isPlaying: Boolean
    fun toggle()
    fun positionMs(): Long
    fun durationMs(): Long
}

/** The feed being watched. Its queue grows as more cards load. */
data class PlaybackQueue(val cards: List<MediaCard>, val index: Int, val feedKey: String?) {
    val current: MediaCard get() = cards[index]

    fun step(delta: Int): PlaybackQueue? = (index + delta).takeIf { it in cards.indices }?.let { copy(index = it) }

    fun append(items: List<MediaCard>): PlaybackQueue {
        val action = openActionFor(current)
        val seen = cards.mapTo(HashSet(cards.size)) { "${it.source.id}:${it.id}" }
        val playable = items.filter {
            !it.reservationOnly() && !it.isUserCard && !it.isDynamicPostCard &&
                (action != OpenAction.LONG_PLAYER || openActionFor(it) == action) &&
                seen.add("${it.source.id}:${it.id}")
        }
        return copy(cards = cards + playable)
    }
}

/** Live channels the player can step through with ↑↓, CH± or the channel list. */
data class LiveList(val groups: List<Pair<String, List<MediaCard>>>, val index: Int) {
    val flat: List<MediaCard> get() = groups.flatMap { it.second }

    /** The channel [delta] away, round past either end as a TV's channels go; null with no other channel. */
    fun step(delta: Int): Int? {
        val n = flat.size
        return if (n < 2) null else ((index + delta) % n + n) % n
    }
}

enum class KeyboardLayout { T9, LETTERS }

/**
 * The search box and its remote keyboard. Both layouts type real characters into [text]; on T9 a
 * lettered key first opens [picking], its letters and digit to choose from (#305).
 */
data class SearchUi(
    val text: String = "",
    val layout: KeyboardLayout = KeyboardLayout.T9,
    val picking: String? = null,
    val suggest: SuggestResponse = SuggestResponse(),
    val submission: SearchSubmission? = null,
    /** When non-null, search is locked strictly to this single platform (#469). */
    val lockedMode: Mode? = null,
) {
    fun press(key: String): SearchUi =
        if (layout == KeyboardLayout.T9 && T9.options(key).isNotEmpty()) copy(picking = key) else copy(text = text + key, picking = null)

    fun pick(char: String) = copy(text = text + char, picking = null)
    fun cancelPick() = copy(picking = null)
    fun backspace() = copy(text = text.dropLast(1), picking = null)
    fun withText(value: String) = copy(text = value, picking = null)

    /** Switching layouts keeps what was typed: both type the same characters. */
    fun toggleLayout() = copy(layout = if (layout == KeyboardLayout.T9) KeyboardLayout.LETTERS else KeyboardLayout.T9, picking = null)

    /** The core answers a typed query without hot words; keep the last ones for [candidates]. */
    fun withSuggest(r: SuggestResponse) = copy(suggest = if (r.hot.isEmpty()) r.copy(hot = suggest.hot) else r)

    /** Words offered next to the keyboard: the source's suggestions, then recent and hot words matching [text]. */
    fun candidates(): List<String> =
        (suggest.suggestions + (suggest.recent + suggest.hot).filter { T9.matches(text, it) }).distinct()
}

data class SearchSubmission(
    val query: String,
    val mode: Mode?,
    val load: Load<SearchResponse> = Load.Loading,
    val loadingMoreKeys: Set<String> = emptySet(),
    /** The options picked of a single-mode search's [SearchSection.filters] (YouTube's 筛选, #758). */
    val filter: Map<String, String> = emptyMap(),
    /** The groups last offered, kept while a pick searches again so the bar stays put. */
    val offered: List<FilterGroup> = emptyList(),
) {
    /** The filter groups to show: this answer's, or while it loads the last ones offered. */
    val filterGroups: List<FilterGroup>
        get() = load.valueOrNull?.sections?.firstNotNullOfOrNull { it.filters.ifEmpty { null } } ?: offered
}

/** The core's answer for a list's cursor whose pager it no longer keeps. */
internal fun Throwable?.isCursorExpired(): Boolean = (this as? CoreException)?.detail?.code == "cursor_expired"

internal fun dedupCards(base: List<MediaCard>, extra: List<MediaCard>): List<MediaCard> {
    if (extra.isEmpty()) return base
    val seen = base.mapTo(HashSet(base.size + extra.size)) { "${it.source.id}:${it.id}" }
    val fresh = extra.filter { seen.add("${it.source.id}:${it.id}") }
    return if (fresh.isEmpty()) base else base + fresh
}

internal const val BILI_HOME_REFRESH_CAP = 700

/** Puts a freshly fetched B站首页推荐 batch above the cards already loaded in this session. */
internal fun mergeBiliHomeRefresh(previous: FeedPage, fresh: FeedPage, cap: Int = BILI_HOME_REFRESH_CAP): FeedPage {
    val head = dedupCards(emptyList(), fresh.items)
    val merged = dedupCards(head, previous.items).take(cap.coerceAtLeast(0))
    return fresh.copy(items = merged)
}

internal fun SearchSection.mergePage(next: SearchSection): SearchSection =
    copy(
        items = dedupCards(items, next.items),
        nextCursor = if (next.error.isNotEmpty() && next.nextCursor.isEmpty()) nextCursor else next.nextCursor,
        error = next.error,
        errorCode = next.errorCode,
    )

internal fun SearchResponse.mergeSectionPage(sectionKey: String, next: SearchSection): SearchResponse =
    copy(
        sections = sections.map { sec ->
            if (sec.sectionKey == sectionKey) sec.mergePage(next) else sec
        },
    )

internal fun searchQueueFeedKey(query: String, sectionKey: String): String = "search:$sectionKey|$query"

data class LoginUi(val mode: Mode, val start: Load<QrStart> = Load.Loading, val message: String = "", val retry: Boolean = false)

internal data class AiSearchUi(val mode: Mode, val prompt: String, val load: Load<AISearchResponse> = Load.Loading)

internal fun collectKey(card: MediaCard): String = "${card.source.id}:${card.id}"

/** iOS `toggleCollection` wording: dramas are 追剧, Fanqie is 书架, the rest 收藏. */
internal fun collectToastFor(source: Mode, collected: Boolean, title: String): String {
    val verb = when (source) {
        Mode.HONGGUO, Mode.RENREN, Mode.TVBOX, Mode.DONGPIAN -> if (collected) "已加入追剧" else "已取消追剧"
        Mode.FANQIE -> if (collected) "已加入书架" else "已移出书架"
        else -> if (collected) "已加入收藏" else "已移出收藏"
    }
    return if (title.isBlank()) verb else "$verb「$title」"
}

internal data class WebLoginUi(
    val site: WebLoginSite,
    val importing: Boolean = false,
    val error: String = "",
    val searchQuery: String? = null,
) {
    val startUrl: String
        get() = if (site == WebLoginSite.DOUYIN && !searchQuery.isNullOrBlank()) {
            "https://www.douyin.com/search/" + android.net.Uri.encode(searchQuery)
        } else site.loginUrl
}

data class PairUi(val peer: CompanionPeer, val code: String = "", val busy: Boolean = false, val error: String = "")

data class ToastUi(val message: String, val level: ToastLevel, val id: Long)

/** 3 s, longer for a message with steps to follow (#221's WebView guide), up to 10 s. */
internal fun toastDurationMs(message: String): Long = (message.length * 100L).coerceIn(3_000L, 10_000L)

data class DiskUi(val sourceId: String, val sourceName: String, val path: List<String> = listOf("/"), val entries: Load<List<DiskEntry>> = Load.Loading)

/** A phone can open the remote's QR code only when it names the TV's LAN address, not loopback (#306). */
internal fun phoneCanReach(remoteWebUrl: String): Boolean {
    val host = remoteWebUrl.substringAfter("://", "").substringBefore('/').substringBeforeLast(':')
    return host.isNotEmpty() && host != "127.0.0.1" && host != "localhost"
}

/** Error code of MyTV calls made before any subscription is added (HTTP 409). */
const val NEED_SOURCE = "need_source"

/** need_companion for type-3 JAR sites this device could run once 本机解析 T3 is on (#747). */
const val NEED_LOCAL_T3 = "need_local_t3"

/** What turning 本机解析 T3 on costs, said wherever the app offers it. */
const val LOCAL_T3_OFFER = "也可以让这台设备自己解析其中含 classes.dex 的 JAR 源（实验）：会下载并运行订阅里的代码，请只对可信订阅开启。Python / JS 源仍要桌面伴侣。"

/** [AppViewModel.restoreFocusKey] value asking the page's first card to take focus once it exists. */
const val FOCUS_FIRST = "\u0000first"

internal fun startupMode(
    defaultMode: Mode,
    modes: List<ModeInfo>,
    hiddenModes: Set<Mode> = emptySet(),
): Mode {
    val available = modes.map { it.id }.filter { it !in hiddenModes }.ifEmpty { modes.map { it.id } }
    return defaultMode.takeIf { it in available }
        ?: available.firstOrNull()
        ?: Mode.TVBOX
}

internal data class ModeVisibilityUpdate(
    val settings: TvSettings,
    val fallbackActiveMode: Mode? = null,
    val blockedLastVisible: Boolean = false,
)

/**
 * Toggles [target] in [settings.hiddenModes], keeping at least one platform visible and moving
 * `defaultMode` / [activeMode] to the first remaining visible platform when hidden.
 */
internal fun toggleModeVisibility(
    settings: TvSettings,
    activeMode: Mode,
    target: Mode,
    modeInfos: List<ModeInfo> = emptyList(),
): ModeVisibilityUpdate {
    val hidden = settings.hiddenModes.toMutableList()
    if (target in hidden) {
        hidden.removeAll { it == target }
        return ModeVisibilityUpdate(settings = settings.copy(hiddenModes = hidden))
    }
    val nextHidden = (hidden + target).distinct()
    val visible = ModeGroup.visibleModes(nextHidden.toSet(), modeInfos)
    if (visible.isEmpty()) {
        return ModeVisibilityUpdate(settings = settings, blockedLastVisible = true)
    }
    val nextDefault = if (settings.defaultMode in nextHidden) visible.first() else settings.defaultMode
    val nextActive = if (activeMode in nextHidden) visible.first() else null
    return ModeVisibilityUpdate(
        settings = settings.copy(hiddenModes = nextHidden, defaultMode = nextDefault),
        fallbackActiveMode = nextActive,
    )
}

/**
 * [hidden] with tab [id] shown again, or hidden; null when [id] is the last of [all] still shown,
 * which stays (#753).
 */
internal fun <T> toggleHiddenChannel(hidden: List<T>, all: List<T>, id: T): List<T>? = when {
    id in hidden -> hidden - id
    all.count { it !in hidden && it != id } == 0 -> null
    else -> hidden + id
}

/**
 * A live room met in a feed of short videos (抖音推荐) is one item of that feed: it plays in the short feed,
 * where ↑↓ go on to the feed's next video. Ringing through the feed's live rooms alone left ↓ bouncing
 * between two rooms of a PK (#1239); only a list of nothing but live rooms is a channel ring.
 */
internal fun liveJoinsShortFeed(card: MediaCard, list: List<MediaCard>): Boolean =
    card.isLive && list.any { !it.isLive && openActionFor(it) == OpenAction.SHORT_FEED }

/** Builds a D-pad channel switcher list, grouping Mode.LIVE rooms by their subscription group when >1 group exists. */
internal fun liveListFor(card: MediaCard, list: List<MediaCard>): LiveList {
    val lives = list.filter { it.isLive || it.source == Mode.LIVE }
        .let { if (it.any { c -> c.source == card.source && c.id == card.id }) it else listOf(card) + it }
        .distinctBy { "${it.source.id}:${it.id}" }
    val groupNames = lives.map { it.extra["group"]?.jsonPrimitive?.contentOrNull.orEmpty() }
    val distinctNonEmpty = groupNames.filter { it.isNotEmpty() }.distinct()
    val groups = if (distinctNonEmpty.size > 1) {
        val grouped = LinkedHashMap<String, MutableList<MediaCard>>()
        lives.forEachIndexed { i, c ->
            val g = groupNames[i].ifEmpty { "其他" }
            grouped.getOrPut(g) { mutableListOf() }.add(c)
        }
        grouped.entries.map { it.key to it.value.toList() }
    } else {
        listOf("" to lives)
    }
    val flatIndex = groups.flatMap { it.second }.indexOfFirst { it.source == card.source && it.id == card.id }.coerceAtLeast(0)
    return LiveList(groups, flatIndex)
}

internal const val MAX_LIVE_AUTO_DOWNGRADES = 4
internal const val MAX_PREFETCHED = 2

/** Picks the next lower quality tier from a finest-first live quality list, or null at the lowest tier. */
internal fun nextLowerLiveQuality(qualities: List<QualityOption>): QualityOption? {
    if (qualities.size < 2) return null
    val activeIdx = qualities.indexOfFirst { it.active }
    return if (activeIdx >= 0) qualities.getOrNull(activeIdx + 1) else qualities.getOrNull(1)
}

private val qualityLines = Regex("""(?<!\d)(\d{3,4})(?!\d)""")

/** The lines a quality label names ("高清 1080P", "720p60", "normal_540_0", "4K 超清"), or null. */
private fun qualityLinesOf(label: String): Int? {
    qualityLines.find(label)?.let { return it.groupValues[1].toInt() }
    val upper = label.uppercase()
    return when {
        "8K" in upper -> 4320
        "4K" in upper -> 2160
        else -> null
    }
}

private val HONGGUO_QUALITY_RESOLUTIONS = setOf(0, 1080, 720, 540, 480, 360)

/** Maps a Hongguo player quality option id ("智能", "1080p", "720P", etc.) to [TvSettings.hongguoResolution]. */
internal fun hongguoResolutionForQuality(id: String): Int? {
    val trimmed = id.trim()
    if (trimmed.isEmpty() || trimmed == "智能" || trimmed.equals("auto", ignoreCase = true)) return 0
    val lines = qualityLinesOf(trimmed) ?: return null
    return lines.takeIf { it in HONGGUO_QUALITY_RESOLUTIONS }
}

/**
 * The finest of an on-demand title's [qualities] with fewer lines than the active one, or null when
 * none is known to be lower. VOD lists come in each source's own order (Douyin puts 智能 first).
 * An active label naming no lines (Douyin's 智能 pick) takes [playingLines], the decoded stream's (#930).
 */
internal fun lowerResolutionQuality(qualities: List<QualityOption>, playingLines: Int? = null): QualityOption? {
    val active = qualities.firstOrNull { it.active }?.let { qualityLinesOf(it.label) ?: playingLines } ?: return null
    return qualities
        .mapNotNull { q -> qualityLinesOf(q.label)?.takeIf { it < active }?.let { q to it } }
        .maxByOrNull { it.second }?.first
}

class AppViewModel internal constructor(
    app: Application,
    sleepScope: CoroutineScope? = null,
    sleepClockMs: () -> Long = SystemClock::elapsedRealtime,
    private val localTime: () -> Calendar = { Calendar.getInstance() },
    private val startRuntime: suspend (Context, String) -> CoreStart = CoreRuntime::start,
) : AndroidViewModel(app) {
    constructor(app: Application) : this(app, null, SystemClock::elapsedRealtime)

    var core by mutableStateOf<CoreUi>(CoreUi.Starting)
        private set
    var client: CoreClient? = null
        private set
    var imageLoader by mutableStateOf<ImageLoader?>(null)
        private set
    var remoteWebUrl by mutableStateOf("")
        private set
    private var bridge: NativeReverseBridge? = null

    // --- remote control ---
    var remote by mutableStateOf<RemoteState>(RemoteState.BrowseRail)
        private set
    private val _focus = MutableSharedFlow<Effect>(extraBufferCapacity = 8)
    /** [Effect.FocusRail] / [Effect.FocusContent] for the composition to act on. */
    val focusEffects: SharedFlow<Effect> = _focus
    private val _injectKeys = MutableSharedFlow<String>(extraBufferCapacity = 8)
    /** Phone-remote keys (`remote.key`) the activity replays as real key events. */
    val injectKeys: SharedFlow<String> = _injectKeys
    enum class ExitReason { BACK, SLEEP }
    private val _exit = Channel<ExitReason>(Channel.BUFFERED)
    val exitRequests = _exit.receiveAsFlow()
    private var lastBackAt = 0L

    // --- browsing ---
    private val isTv: Boolean = isTvDevice(app)
    private val modePreferences = app.getSharedPreferences("browsing", Context.MODE_PRIVATE)
    private var channelsJob: Job? = null

    var hongguoList by mutableStateOf(modePreferences.getBoolean(PREF_HONGGUO_LIST, false))
        private set

    // Until a page is chosen, follow the core's first channel (刷剧 on current cores).
    private var preferredHongguoStart by mutableStateOf(
        modePreferences.getString(PREF_HONGGUO_START, null)?.let { id -> HongguoStart.entries.find { it.channel == id } },
    )
    internal val hongguoStart: HongguoStart get() = preferredHongguoStart ?: HongguoStart.SWIPE

    internal fun chooseHongguoStart(start: HongguoStart) {
        preferredHongguoStart = start
        modePreferences.edit().putString(PREF_HONGGUO_START, start.channel).apply()
    }

    fun toggleHongguoLayout() {
        hongguoList = !hongguoList
        modePreferences.edit().putBoolean(PREF_HONGGUO_LIST, hongguoList).apply()
    }

    /** The tablet sidebar folded away by its 收起 button, so the content takes the whole width (#894). */
    var tabletSidebarCollapsed by mutableStateOf(modePreferences.getBoolean(PREF_TABLET_SIDEBAR_COLLAPSED, false))
        private set

    fun toggleTabletSidebar() {
        tabletSidebarCollapsed = !tabletSidebarCollapsed
        modePreferences.edit().putBoolean(PREF_TABLET_SIDEBAR_COLLAPSED, tabletSidebarCollapsed).apply()
    }

    /** YouTube's browse grid as one column of full-width rows (#758), switched in its header or in settings. */
    var youtubeList by mutableStateOf(modePreferences.getBoolean(PREF_YOUTUBE_LIST, false))
        private set

    fun toggleYouTubeLayout() {
        youtubeList = !youtubeList
        modePreferences.edit().putBoolean(PREF_YOUTUBE_LIST, youtubeList).apply()
    }

    /**
     * YouTube 空降助手 (#758): skip the sponsors, intros and outros SponsorBlock marks, and color its
     * segments on the bar. Off by default and kept on this device, as the desktop keeps it beside its
     * session; Core sends the segments either way.
     */
    var youtubeSponsorBlock by mutableStateOf(modePreferences.getBoolean(PREF_YOUTUBE_SPONSOR_BLOCK, false))
        private set

    fun setYouTubeSponsorBlock(on: Boolean) {
        youtubeSponsorBlock = on
        modePreferences.edit().putBoolean(PREF_YOUTUBE_SPONSOR_BLOCK, on).apply()
    }

    /** Saves B站空降助手's server; Core says what is wrong with an address it cannot ask (#1140). */
    fun saveBiliSponsorServer(raw: String) = saveSettings({ it.copy(biliSponsorServer = raw.trim()) }) {
        showToast(if (raw.isBlank()) "已清除空降助手服务器" else "空降助手服务器已保存")
    }

    /** Whether 空降助手 skips and colors [s]'s segments: YouTube's switch here, B站's in the core settings (#1140). */
    internal fun skipsSponsors(s: PlaySession): Boolean = skipsSponsors(s, youtubeSponsorBlock, settings)

    /** A phone's 9:16 browse grid in two big columns instead of three compact ones (#813), switched in its top bar. */
    var shortCoversLarge by mutableStateOf(modePreferences.getBoolean(PREF_SHORT_COVERS_LARGE, false))
        private set

    fun toggleShortCoversSize() {
        shortCoversLarge = !shortCoversLarge
        modePreferences.edit().putBoolean(PREF_SHORT_COVERS_LARGE, shortCoversLarge).apply()
    }

    /**
     * Douyin 推荐 on a phone or tablet as a grid of videos instead of the single-video swipe feed
     * (#936, the desktop's #907), switched in its top bar or in settings.
     */
    var douyinRecommendGrid by mutableStateOf(modePreferences.getBoolean(PREF_DOUYIN_RECOMMEND_GRID, false))
        private set

    fun toggleDouyinRecommendGrid() {
        douyinRecommendGrid = !douyinRecommendGrid
        modePreferences.edit().putBoolean(PREF_DOUYIN_RECOMMEND_GRID, douyinRecommendGrid).apply()
    }

    /** The card shape of Douyin 推荐's grid (#990): upright 3:4 by default, or wide 16:9 / 4:3. */
    internal var douyinGridAspect by mutableStateOf(DouyinGridAspect.of(modePreferences.getString(PREF_DOUYIN_GRID_ASPECT, null)))
        private set

    internal fun updateDouyinGridAspect(aspect: DouyinGridAspect) {
        douyinGridAspect = aspect
        modePreferences.edit().putString(PREF_DOUYIN_GRID_ASPECT, aspect.key).apply()
    }

    /** Sideways swipes over Douyin's comments: right closes them, left opens the author (#983). On by default. */
    var commentSwipeGestures by mutableStateOf(modePreferences.getBoolean(PREF_COMMENT_SWIPE_GESTURES, true))
        private set

    fun updateCommentSwipeGestures(on: Boolean) {
        commentSwipeGestures = on
        modePreferences.edit().putBoolean(PREF_COMMENT_SWIPE_GESTURES, on).apply()
    }

    /** 推荐过滤直播 (#989): Douyin 推荐 leaves its live rooms out, swipe feed and grid alike. Off by default. */
    var douyinRecommendHidesLive by mutableStateOf(modePreferences.getBoolean(PREF_DOUYIN_RECOMMEND_HIDES_LIVE, false))
        private set

    fun updateDouyinRecommendHidesLive(on: Boolean) {
        douyinRecommendHidesLive = on
        modePreferences.edit().putBoolean(PREF_DOUYIN_RECOMMEND_HIDES_LIVE, on).apply()
        val key = feedKey(Mode.DOUYIN, "recommend")
        filteredRun.remove(key)
        feeds[key]?.load?.valueOrNull?.let { fetchPastFilteredPage(key, it.items) }
    }

    /**
     * 横屏视频自动横屏播放 (#1021): a Douyin video wider than tall turns the phone, a tall one turns it back.
     * Off by default, so the feed keeps its orientation as #633 left it.
     */
    var douyinAutoLandscape by mutableStateOf(modePreferences.getBoolean(PREF_DOUYIN_AUTO_LANDSCAPE, false))
        private set

    fun updateDouyinAutoLandscape(on: Boolean) {
        douyinAutoLandscape = on
        modePreferences.edit().putBoolean(PREF_DOUYIN_AUTO_LANDSCAPE, on).apply()
    }

    /**
     * 横屏进入时自动隐藏作者信息 (#1080): Douyin turned to landscape on a phone starts with the picture alone,
     * and a tap brings the author, caption and controls. On by default.
     */
    var douyinLandscapeHidesInfo by mutableStateOf(modePreferences.getBoolean(PREF_DOUYIN_LANDSCAPE_HIDES_INFO, true))
        private set

    fun updateDouyinLandscapeHidesInfo(on: Boolean) {
        douyinLandscapeHidesInfo = on
        modePreferences.edit().putBoolean(PREF_DOUYIN_LANDSCAPE_HIDES_INFO, on).apply()
    }

    /** 推荐画幅 (#1101): Douyin 推荐 keeps every video, the portrait ones or the landscape ones. Kept across launches. */
    internal var douyinRecommendOrient by mutableStateOf(DouyinRecommendOrient.of(modePreferences.getString(PREF_DOUYIN_RECOMMEND_ORIENT, null)))
        private set

    internal fun updateDouyinRecommendOrient(orient: DouyinRecommendOrient) {
        douyinRecommendOrient = orient
        modePreferences.edit().putString(PREF_DOUYIN_RECOMMEND_ORIENT, orient.key).apply()
        val key = feedKey(Mode.DOUYIN, "recommend")
        filteredRun.remove(key)
        feeds[key]?.load?.valueOrNull?.let { fetchPastFilteredPage(key, it.items) }
    }

    /**
     * What feed [key] shows of [cards]: Douyin 推荐 without its live rooms while 推荐过滤直播 is on (#989),
     * and without the videos of the shape 推荐画幅 leaves out (#1101).
     */
    internal fun shownCards(key: String?, cards: List<MediaCard>): List<MediaCard> {
        if (key != feedKey(Mode.DOUYIN, "recommend")) return cards
        val orient = douyinRecommendOrient
        if (!douyinRecommendHidesLive && orient == DouyinRecommendOrient.ALL) return cards
        return cards.filterNot { (douyinRecommendHidesLive && it.isLive) || orient.rejects(it) }
    }

    /** Cards in a row the filters of feed key left out, toward [DOUYIN_FILTERED_RUN_CAP]. */
    private val filteredRun = HashMap<String, Int>()

    /**
     * After [page] of 推荐 lands: a page the filters leave empty brings nothing to show or swipe to, so the
     * next one is fetched (#989, #1101), until [DOUYIN_FILTERED_RUN_CAP] cards in a row were left out.
     */
    private fun fetchPastFilteredPage(key: String, page: List<MediaCard>) {
        if (page.isEmpty()) return
        if (shownCards(key, page).isNotEmpty()) {
            filteredRun.remove(key)
            return
        }
        val run = (filteredRun[key] ?: 0) + page.size
        filteredRun[key] = run
        if (run >= DOUYIN_FILTERED_RUN_CAP) return showToast("连续 $run 条都被过滤，已暂停自动加载")
        val (m, ch) = key.split('/', limit = 2)
        Mode.fromId(m)?.let { loadMore(it, ch) }
    }

    /** True when [channelId] of the current mode is Douyin 推荐 shown as a grid (#936). */
    internal fun showsDouyinRecommendGrid(channelId: String?): Boolean =
        douyinRecommendGrid && mode == Mode.DOUYIN && channelId == "recommend"

    var themeMode by mutableStateOf(loadThemeMode(modePreferences, isTv))
        private set

    fun chooseThemeMode(mode: AppThemeMode) {
        themeMode = saveThemeMode(modePreferences, mode)
    }

    fun cycleThemeMode() {
        chooseThemeMode(AppThemeMode.next(themeMode))
    }

    var touchOrientation by mutableStateOf(loadTouchOrientation(modePreferences))
        private set

    fun chooseTouchOrientation(orientation: TouchScreenOrientation) {
        modePreferences.edit().putString(PREF_TOUCH_ORIENTATION, orientation.id).apply()
        touchOrientation = orientation
    }

    fun cycleTouchOrientation() = chooseTouchOrientation(TouchScreenOrientation.next(touchOrientation))

    /** The most lines a video starts in on mobile data, 0 for no cap (#875); this phone's own choice. */
    var mobileDataMaxHeight by mutableStateOf(modePreferences.getInt(PREF_MOBILE_DATA_MAX_HEIGHT, 0))
        private set

    fun chooseMobileDataMaxHeight(height: Int) {
        modePreferences.edit().putInt(PREF_MOBILE_DATA_MAX_HEIGHT, height).apply()
        mobileDataMaxHeight = height
    }

    var tvPlayerClockMode by mutableStateOf(loadTvPlayerClockMode(modePreferences))
        private set

    fun chooseTvPlayerClockMode(mode: TvPlayerClockMode) {
        modePreferences.edit().putString(PREF_TV_PLAYER_CLOCK, mode.id).apply()
        tvPlayerClockMode = mode
    }

    fun cycleTvPlayerClockMode() = chooseTvPlayerClockMode(TvPlayerClockMode.next(tvPlayerClockMode))

    /** The TV short feed's bottom progress line stays off while playing, as 清屏 leaves it (#1157). */
    var tvShortProgressHidden by mutableStateOf(modePreferences.getBoolean(PREF_TV_SHORT_PROGRESS_HIDDEN, false))
        private set

    fun toggleTvShortProgressHidden() {
        tvShortProgressHidden = !tvShortProgressHidden
        modePreferences.edit().putBoolean(PREF_TV_SHORT_PROGRESS_HIDDEN, tvShortProgressHidden).apply()
    }

    /** Configurable D-pad Up/Down behavior during TV VOD/plugin playback (#1316). */
    var tvUpDownKeyBehavior by mutableStateOf(loadTvUpDownKeyBehavior(modePreferences))
        private set

    fun chooseTvUpDownKeyBehavior(behavior: TvUpDownKeyBehavior) {
        tvUpDownKeyBehavior = saveTvUpDownKeyBehavior(modePreferences, behavior)
    }

    fun cycleTvUpDownKeyBehavior() = chooseTvUpDownKeyBehavior(TvUpDownKeyBehavior.next(tvUpDownKeyBehavior))

    var interfaceMode by mutableStateOf(InterfaceMode.fromId(modePreferences.getString(PREF_INTERFACE_MODE, null)))
        private set

    fun chooseInterfaceMode(mode: InterfaceMode) {
        // One press of the TV settings' 界面模式 goes from 自动适配 to 触屏模式: say where the remote turns it back (#1029).
        if (mode == InterfaceMode.TOUCH && interfaceMode != mode && detectIsTvDevice(getApplication<Application>())) {
            showToast("已切换为触屏模式，可在「设置 › 界面模式」用遥控器选回 TV 遥控模式")
        }
        modePreferences.edit().putString(PREF_INTERFACE_MODE, mode.id).apply()
        interfaceMode = mode
    }

    fun cycleInterfaceMode() = chooseInterfaceMode(InterfaceMode.next(interfaceMode))

    var modes by mutableStateOf(Mode.entries.map { ModeInfo(it) })
        private set
    var mode by mutableStateOf(Mode.TVBOX)
        private set
    private var groupMemory by mutableStateOf(
        ModeGroupMemory.decode(modePreferences.all["groupModes"] as? String),
    )
    var channels by mutableStateOf<Load<List<ChannelTab>>>(Load.Loading)
        private set
    var channelId by mutableStateOf<String?>(null)
        private set
    var page by mutableStateOf(Page.FEED)
        private set
    val feeds = mutableStateMapOf<String, FeedState>()
    /** Feeds kept from before their mode was switched to again with [TvSettings.refreshOnEnter] on (#1154). */
    private val staleOnEntry = HashSet<String>()
    var hero by mutableStateOf<MediaCard?>(null)
        private set
    private var heroJob: Job? = null
    /**
     * Key of the card to refocus when it is composed again ([FOCUS_FIRST]: the first card of the
     * page, for a page that is still loading). Cleared by the card that takes focus or by any key.
     */
    var restoreFocusKey by mutableStateOf<String?>(null)
    var detail by mutableStateOf<DetailUi?>(null)
        private set
    private var postJob: Job? = null
    var dynamicPost by mutableStateOf<DynamicPostUi?>(null)
        private set
    var creator by mutableStateOf<CreatorUi?>(null)
        private set

    // --- playback ---
    var settings by mutableStateOf(TvSettings())
        private set
    val playback = PlaybackController(
        app,
        viewModelScope,
        { client },
        { settings },
        ::onPlaybackEnded,
        ::onLivePlayerError,
        ::onLivePlayerStall,
        onSkip = ::skipFromNotification,
        onVodDecodeFailure = ::onVodDecodeFailure,
        onVodStreamError = ::onVodStreamError,
        youtubeSponsorBlock = { youtubeSponsorBlock },
        isTv = isTv,
    )
    private val sleepPrefs = app.getSharedPreferences("sleep", Context.MODE_PRIVATE)
    internal var sleepSettings by mutableStateOf(SleepSettings.load(sleepPrefs))
        private set
    private val timerScope = sleepScope ?: viewModelScope
    private var dailyJob: Job? = null
    private var started = false
    val sleepTimer = SleepTimerController(
        timerScope, sleepClockMs, ::onSleepTimerExpired,
        autoExit = { sleepSettings.autoExit }, onExit = ::exitForSleep,
    )
    private val readerPrefs = app.getSharedPreferences("reader", Context.MODE_PRIVATE)
    var readerAudioToneId by mutableLongStateOf(loadReaderAudioToneId(readerPrefs))
        private set
    var readerAudioSpeed by mutableFloatStateOf(loadReaderAudioSpeed(readerPrefs))
        private set
    var readerAudioStreamTts by mutableStateOf(loadReaderAudioStreamTts(readerPrefs))
        private set
    private var continueReaderAudioAfterLoad = false
    val readerAudio: ReaderAudioController = ReaderAudioController(
        context = app,
        scope = viewModelScope,
        client = { client },
        onChapterFinished = ::onReaderAudioChapterFinished,
        onNotice = { msg -> if (msg.isNotBlank()) showToast(msg) },
        onError = { msg -> if (msg.isNotBlank()) showToast(msg, ToastLevel.ERROR) },
    ).also {
        it.initPreferences(readerAudioToneId, readerAudioSpeed)
    }
    var playbackQueue by mutableStateOf<PlaybackQueue?>(null)
        private set

    /**
     * The phone's audio lane, beside [playback]: a Ximalaya album that a video pushed out of the
     * player, or a short feed listened to (听抖音). Whenever a video plays the lane pauses, and
     * whenever the lane plays the video pauses. TV never uses it.
     */
    internal val audio = PhoneAudioManager(
        app,
        viewModelScope,
        { client },
        ::resolveForAudio,
        autoplayNext = { settings.autoplayNext },
        stopAtTrackEnd = { sleepTimer.state.isExpired || sleepTimer.onMediaEnded() },
        onStartedPlaying = { if (playback.player?.playWhenReady == true) playback.playWhenReady(false) },
    )

    /** What the dock orb and the tablet mini bar show: the album on the audio lane, else Ximalaya on [playback]. */
    internal val backgroundAudio: BackgroundAudio
        get() = if (audio.queue?.kind == AudioLaneKind.ALBUM) laneAudio else playerAudio

    private val laneAudio = object : BackgroundAudio {
        override val session get() = audio.nowPlaying
        override val isPlaying get() = audio.isPlaying
        override fun toggle() = audio.toggle()
        override fun positionMs() = audio.positionMs()
        override fun durationMs() = audio.durationMs()
    }

    private val playerAudio = object : BackgroundAudio {
        override val session get() = playback.session
        override val isPlaying get() = playback.isPlaying
        override fun toggle() = playback.togglePlayPause()
        override fun positionMs() = playback.positionMs()
        override fun durationMs() = playback.durationMs()
    }

    /** The player [AudioPlaybackService]'s MediaSession follows on a phone: the lane, else Ximalaya on [playback]. */
    private val mediaSessionPlayer: () -> Player? = provider@{
        if (!touchRouting) return@provider null
        audio.sessionPlayer ?: ximalayaSessionPlayer()
    }
    private var ximalayaWrapper: Pair<Player, Player>? = null

    private fun ximalayaSessionPlayer(): Player? {
        val p = playback.player ?: return null
        if (playback.session?.source != Mode.XIMALAYA) return null
        ximalayaWrapper?.let { (inner, wrapper) -> if (inner === p) return wrapper }
        fun canStep(delta: Int): Boolean {
            val s = playback.session ?: return false
            val at = s.episodes.indexOfFirst { it.index == s.currentEpisodeIndex }
            return at >= 0 && s.episodes.getOrNull(at + delta) != null
        }
        val wrapper = StepSessionPlayer(p, ::canStep, ::episodeStep) {
            val s = playback.session
            val r = playback.request
            if (s == null || r == null) MediaMetadata.EMPTY
            else AudioTrack(r, s.subtitle, s.author, s.title, sessionCoverUrl(s)).metadata(s)
        }
        ximalayaWrapper = p to wrapper
        return wrapper
    }

    /** The Ximalaya card whose session [playback] last opened, for handing the album to the lane. */
    private var audioOrigin: MediaCard? = null

    init {
        viewModelScope.launch {
            snapshotFlow { playback.isPlaying }.collect { if (it && audio.isPlaying) audio.pause() }
        }
        AudioPlaybackService.sessionPlayer = mediaSessionPlayer
    }
    var liveList by mutableStateOf<LiveList?>(null)
        private set
    private val livePreferredQualityBySource = HashMap<Mode, String>()
    /** The on-demand quality a source plays at, this run, after a finer one failed to decode (#763). */
    private val decodableQualityBySource = HashMap<Mode, String>()
    private var liveRecoveryRoomKey = ""
    private var liveAutoDowngradeCount = 0
    private var liveFreshReconnectAttempted = false
    private var resolveJob: Job? = null
    private val douyinRecommendations = listOf("recommend", "picks").associateBy { feedKey(Mode.DOUYIN, it) }
    private val pendingDislikes = mutableSetOf<String>()
    private val prefetched = LinkedHashMap<String, PlaySession>()
    private val prefetchInFlight = mutableMapOf<String, Deferred<PlaySession>>()
    var comments by mutableStateOf<CommentsState?>(null)
        private set
    private var commentsJob: Job? = null
    var replyThreads by mutableStateOf(ReplyThreads())
        private set
    var videoDownload by mutableStateOf<VideoDownload?>(null)
        private set
    private var videoDownloadJob: Job? = null
    var shortDrawerTab by mutableStateOf(ShortDrawerTab.EPISODES)
        private set
    var relatedWorks by mutableStateOf<Load<List<MediaCard>>?>(null)
        private set
    private var relatedWorksForId: String? = null
    private var relatedWorksJob: Job? = null

    // --- other panes ---
    var search by mutableStateOf(SearchUi())
        private set
    private var searchReturnPage: Page? = null
    private var searchReturnFocusKey: String? = null
    internal var diagnosticsOpen by mutableStateOf(false)
        private set

    fun openDiagnostics() {
        diagnosticsOpen = true
        refreshRemoteUrl()
    }
    fun closeDiagnostics() { diagnosticsOpen = false }

    fun publishDiagnosticsSnapshot(snapshot: DiagnosticsSnapshot) {
        val c = client ?: return
        viewModelScope.launch { runCatching { c.uploadDiagnosticsSnapshot(snapshot) } }
    }

    internal var settingsCategory by mutableStateOf(SettingsCategory.GENERAL)
    internal var pendingSettingsCategoryFocus by mutableStateOf<SettingsCategory?>(null)
    internal var focusedTarget by mutableStateOf<FocusedTarget>(FocusedTarget.Rail())
        private set
    var history by mutableStateOf<Load<List<MediaCard>>>(Load.Loading)
        private set

    /** Every platform with a record, those older than [history]'s cut included (#1117). */
    var historyModes by mutableStateOf<List<Mode>>(emptyList())
        private set

    /** 片库 › 观看记录's platform filter (#1117); null is 全部. */
    var historyFilter by mutableStateOf<Mode?>(null)
        private set

    /** [historyFilter]'s records as the core answers for that platform alone, older ones past [history]'s cut included. */
    var filteredHistory by mutableStateOf<Load<List<MediaCard>>>(Load.Loading)
        private set
    var auth by mutableStateOf(AuthStatus())
        private set
    var login by mutableStateOf<LoginUi?>(null)
        private set
    private var loginJob: Job? = null
    internal var webLogin by mutableStateOf<WebLoginUi?>(null)
        private set
    var companion by mutableStateOf(CompanionStatus())
        private set
    var peers by mutableStateOf<Load<List<CompanionPeer>>?>(null)
        private set
    var pairing by mutableStateOf<PairUi?>(null)
        private set
    var companionManualOpen by mutableStateOf(false)
        private set
    var sources by mutableStateOf<Load<TvboxSources>>(Load.Loading)
        private set
    var disk by mutableStateOf<DiskUi?>(null)
        private set
    var liveGroups by mutableStateOf<Load<List<LiveGroup>>>(Load.Loading)
        private set
    var toast by mutableStateOf<ToastUi?>(null)
        private set
    internal var cloudSyncClockMs: () -> Long = { SystemClock.elapsedRealtime() }
    private var lastHongguoCloudSyncMs: Long = Long.MIN_VALUE
    private var hongguoCloudSyncJob: Job? = null

    init {
        viewModelScope.launch { ApkInstall.events.collect(::onInstallEvent) }
        val app = getApplication<Application>()
        // Starting again would only crash again: show why, and start on 重试.
        val dataDir = CoreRuntime.dataDir(app)
        val device = CoreRuntime.deviceLine(app)
        val crash = CoreRuntime.previousCrash(dataDir, device, nativeLines = null)
        if (crash == null) {
            startCore()
        } else {
            core = CoreUi.Crashed(crash)
            viewModelScope.launch {
                val native = NativeCrash.readCrashBuffer()
                if (core is CoreUi.Crashed) CoreRuntime.previousCrash(dataDir, device, native)?.let { core = CoreUi.Crashed(it) }
            }
        }
    }

    fun startCore() {
        core = CoreUi.Starting
        viewModelScope.launch {
            val app = getApplication<Application>()
            when (val r = startRuntime(app, NativeReverseBridge.currentProxy(app))) {
                is CoreStart.LibraryMissing -> core = CoreUi.Missing(r.reason)
                is CoreStart.Failed -> core = CoreUi.Failed(r.message)
                is CoreStart.Ready -> {
                    val c = CoreClient(r.endpoint)
                    c.playMaxHeight = { mobileDataCap(mobileDataMaxHeight, onMobileData(app)) }
                    client = c
                    imageLoader = CoverImages.loader(app, c)
                    remoteWebUrl = r.endpoint.remoteWebUrl
                    bridge = NativeReverseBridge(app, c, viewModelScope).also { it.start() }
                    val modesJob = launch { loadModes() }
                    settings = runCatching { c.settings() }.getOrDefault(TvSettings())
                    bridge?.setLocalT3(settings.tvboxLocalT3)
                    modesJob.join()
                    selectMode(startupMode(settings.defaultMode, modes, hiddenModes))
                    core = CoreUi.Ready
                    launch { c.events(onConnected = { viewModelScope.launch { refreshCompanion() } }).collect(::onEvent) }
                    refreshHistory()
                    syncHongguoCloud(force = true)
                    launch { refreshCompanion() }
                    refreshRemoteUrl()
                }
            }
        }
    }

    fun coverUrl(card: MediaCard): String {
        val c = client ?: return card.cover
        return if (card.cover.isBlank()) "" else c.imageUrl(card.cover, card.source)
    }

    fun imageUrl(raw: String, source: Mode = mode): String {
        val c = client ?: return raw
        return if (raw.isBlank()) "" else c.imageUrl(raw, source)
    }

    fun sessionCoverUrl(session: PlaySession?): String {
        val raw = session?.cover?.takeIf { it.isNotBlank() }
            ?: playOrigin?.takeIf { session == null || (it.source == session.source && it.id == session.id) }?.cover.orEmpty()
                .ifBlank {
                    val detCard = detail?.load?.valueOrNull?.card ?: detail?.card
                    detCard?.takeIf { session == null || (it.source == session.source && it.id == session.id) }?.cover.orEmpty()
                }
        if (raw.isBlank()) return ""
        val src = session?.source ?: playOrigin?.source ?: mode
        return client?.imageUrl(raw, src) ?: raw
    }

    // ---------------------------------------------------------------- remote control

    var playerInputTick by mutableIntStateOf(0)
        private set

    fun showPlayerChrome() {
        playerInputTick++
    }

    /** Feeds one key into the state machine; false hands it to Compose focus. */
    /** True from an OK that took back a 空降助手 skip until its release, which the player must not see. */
    private var sponsorOkHeld = false

    /**
     * YouTube 空降助手's 撤销 on a remote (#758): OK while a skip's notice shows goes back over it instead
     * of pausing. True when [input] was that press, or its repeats and release.
     */
    private fun sponsorUndoKey(input: KeyInput): Boolean {
        if (input.key != RemoteKey.OK) return false
        if (sponsorOkHeld) {
            if (input.phase == KeyPhase.UP) sponsorOkHeld = false
            return true
        }
        val r = remote as? RemoteState.LongPlayer ?: return false
        if (r.phase != LongPhase.Playing || input.phase != KeyPhase.DOWN || input.repeat > 0 || playback.sponsorSkip == null) return false
        sponsorOkHeld = true
        playback.undoSponsorSkip()
        return true
    }

    fun onKey(input: KeyInput): Boolean {
        if (restoreFocusKey == FOCUS_FIRST) restoreFocusKey = null
        if (sleepTimer.state.isExpired) {
            if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN) {
                dismissSleepExpired()
                return true
            }
            return false
        }
        if (diagnosticsOpen) {
            if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN) {
                closeDiagnostics()
                return true
            }
            return false
        }
        if (webLogin != null) {
            if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN) {
                closeWebLogin()
                return true
            }
            return false
        }
        if (sponsorUndoKey(input)) return true
        val activeDynamic = dynamicPost
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.DYNAMIC_POST && activeDynamic != null && activeDynamic.fullscreenImage) {
            if (input.phase == KeyPhase.DOWN) {
                val total = activeDynamic.body?.images?.size ?: parseDynamicPost(activeDynamic.card).allImages.size
                when (input.key) {
                    RemoteKey.BACK, RemoteKey.OK -> {
                        setDynamicPostFullscreen(false)
                        return true
                    }
                    RemoteKey.LEFT, RemoteKey.PREVIOUS -> {
                        if (total > 1) stepDynamicPostImage(-1, total)
                        return true
                    }
                    RemoteKey.RIGHT, RemoteKey.NEXT -> {
                        if (total > 1) stepDynamicPostImage(+1, total)
                        return true
                    }
                    else -> Unit
                }
            }
            return false
        }
        if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN && pluginSettings.open) {
            closePluginSettings()
            return true
        }
        if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN && comicSources.open) {
            val active = comicSources.activePrompt
            if (active != null) {
                respondComicPrompt(active.id, ComicPromptReply(cancelled = true))
            } else {
                closeComicSources()
            }
            return true
        }
        if (comicReader != null) {
            if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN) {
                val cr = comicReader
                when {
                    cr?.tocVisible == true -> setComicTocVisible(false)
                    cr?.hudVisible == true -> setComicHudVisible(false)
                    else -> closeComicReader()
                }
                return true
            }
            return false
        }
        if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN && popPhoneRoute()) return true
        if (input.key == RemoteKey.BACK && input.phase == KeyPhase.DOWN && remote == RemoteState.BrowseContent && backInsidePage()) return true
        val longLive = remote as? RemoteState.LongPlayer
        if (longLive != null && longLive.live && longLive.phase == LongPhase.Playing && playback.error != null && input.key == RemoteKey.OK) {
            if (input.phase == KeyPhase.DOWN && input.repeat == 0) reconnectLive()
            return true
        }
        if (remote is RemoteState.LongPlayer || remote is RemoteState.ShortFeed) showPlayerChrome()
        return apply(RemoteMachine.onKey(remote, input, tvUpDownKeyBehavior))
    }

    /** Back inside a pane with its own depth (disk folders, the pairing pad, the T9 letter picker, single-mode search, 批量删除) steps back there first. */
    private fun backInsidePage(): Boolean = when {
        page == Page.HISTORY && historyPicks != null -> { endHistoryPicks(); true }
        page == Page.COMPANION && pairing != null -> { cancelPairing(); true }
        page == Page.COMPANION && companionManualOpen -> { closeCompanionManual(); true }
        page == Page.SEARCH && search.picking != null -> { cancelPick(); true }
        page == Page.SEARCH && search.lockedMode != null -> exitModeSearch()
        page == Page.FEED && currentChannel()?.kind == ChannelKind.DISK && disk != null -> diskUp()
        else -> false
    }

    /** Number keys on remotes that have them: the pairing code, else the T9 keyboard. */
    fun onDigit(digit: String): Boolean = when {
        page == Page.COMPANION && pairing != null -> { pairDigit(digit); true }
        page == Page.SEARCH && remote == RemoteState.BrowseContent -> { pressKey(digit); true }
        else -> false
    }

    fun intent(intent: UiIntent) {
        if (intent == UiIntent.FocusedRail && focusedTarget !is FocusedTarget.Rail) {
            focusedTarget = FocusedTarget.Rail()
        }
        apply(RemoteMachine.onIntent(remote, intent))
    }

    private fun apply(t: Transition): Boolean {
        val prev = remote
        remote = t.state
        if (prev is RemoteState.Modal && prev.kind == ModalKind.DYNAMIC_POST &&
            (t.state as? RemoteState.Modal)?.kind != ModalKind.DYNAMIC_POST
        ) {
            postJob?.cancel()
            dynamicPost = null
        }
        if (prev is RemoteState.Modal &&
            (prev.kind == ModalKind.CONTEXT_MENU || prev.kind == ModalKind.DYNAMIC_POST) &&
            t.state == RemoteState.BrowseContent && restoreFocusKey == null
        ) {
            val card = focusedTarget as? FocusedTarget.Card
            if (card != null && card.fromPage == page) {
                restoreFocusKey = card.focusKey
            }
        }
        t.effects.forEach(::run)
        return t.consumed
    }

    private fun run(effect: Effect) {
        when (effect) {
            Effect.FocusRail -> _focus.tryEmit(effect)
            Effect.FocusContent -> {
                if (restoreFocusKey == null) restoreFocusKey = FOCUS_FIRST
                _focus.tryEmit(effect)
            }
            Effect.RequestExit -> {
                val now = SystemClock.uptimeMillis()
                if (now - lastBackAt < 2_000) _exit.trySend(ExitReason.BACK) else showToast("再按一次返回键退出")
                lastBackAt = now
            }
            Effect.ClosePlayer -> {
                audioPlayerMinimized = false
                // Leaving the feed ends 听抖音 with it (iOS releases the feed's sessions on dismiss).
                if (audio.queue?.kind == AudioLaneKind.FEED) audio.stop()
                resolveJob?.cancel()
                relatedWorksJob?.cancel()
                val closing = playback.session
                closing?.let(::syncDetailWatched)
                playback.close()
                // 继续观看 shows what was just watched once its last report has landed (#979).
                if (closing != null && !closing.isLive) viewModelScope.launch {
                    playback.lastReport?.join()
                    if (closing.source == Mode.HONGGUO) {
                        refreshHongguoHistory()
                        detail?.card?.takeIf { it.source == Mode.HONGGUO && it.id == closing.id }?.let(::fetchDetail)
                    } else {
                        refreshHistory()
                    }
                }
                playbackQueue = null
                liveList = null
                livePreferredQualityBySource.clear()
                resetLiveRecoveryState()
                resetComments()
                relatedWorks = null
                relatedWorksForId = null
                shortDrawerTab = ShortDrawerTab.EPISODES
                playOrigin = null
                clearPrefetched()
            }
            Effect.TogglePlayPause -> playback.togglePlayPause()
            is Effect.SetPlaying -> playback.playWhenReady(effect.playing)
            is Effect.SeekBy -> playback.seekBy(effect.seconds)
            is Effect.Boost -> playback.boost(effect.on)
            is Effect.FeedStep -> shortStep(effect.delta)
            is Effect.VideoStep -> videoStep(effect.delta)
            is Effect.ChannelStep -> liveStep(effect.delta)
            is Effect.PageStep -> turnPage(effect.delta)
            Effect.CloseReader -> closeReader()
        }
    }

    // ---------------------------------------------------------------- events

    private fun onEvent(event: CoreEvent) {
        when (event) {
            is CoreEvent.RemoteSearch -> {
                leaveOverlays()
                val targetMode = Mode.fromId(event.mode)?.takeIf { it !in hiddenModes }
                if (targetMode != null && targetMode != mode) chooseMode(targetMode)
                searchReturnPage = null
                searchReturnFocusKey = null
                search = search.copy(lockedMode = null)
                setSearchText(event.query.trim())
                showPage(Page.SEARCH)
                submitSearch(event.query, allSources = event.mode == "all")
                _focus.tryEmit(Effect.FocusContent)
            }
            is CoreEvent.RemoteOpen -> {
                leaveOverlays()
                openCard(MediaCard(source = event.source, id = event.id, isLive = event.source == Mode.LIVE, extra = buildJsonObject { if (event.url.isNotEmpty()) put("url", event.url) }))
            }
            is CoreEvent.SourceAdded -> {
                showToast("手机已添加片源：${event.name.ifEmpty { event.kind }}")
                refreshSources()
                feeds.keys.filter { it.startsWith("${Mode.TVBOX.id}/") }.forEach(feeds::remove)
                if (mode == Mode.TVBOX) loadChannels(Mode.TVBOX)
            }
            is CoreEvent.ProxyUpdated -> showToast(if (event.proxyUrl.isEmpty()) "已关闭代理" else "代理已更新：${event.proxyUrl}")
            is CoreEvent.RemoteKeyPressed -> _injectKeys.tryEmit(event.key)
            is CoreEvent.Handoff -> {
                leaveOverlays()
                val label = if (event.card.source == Mode.LIVE) "正在播放直播：${event.card.title}" else "已从电脑接力：${event.card.title}"
                showToast(label)
                if (event.card.isLive || event.card.source == Mode.LIVE) {
                    val candidates = feeds.values.flatMap { it.load.valueOrNull?.items.orEmpty() }.filter { it.source == event.card.source }
                    liveList = liveListFor(event.card, candidates)
                }
                // `episode` here is the 0-based index (internal/companion Handoff); the card's is 1-based.
                val req = PlayRequest(event.card.source, event.card.id, episodeIndex = event.episode, extra = event.card.extra)
                playOrigin = event.card
                if (event.card.isLive || event.card.source == Mode.LIVE) play(req, live = true, startAtSec = event.positionSec)
                else playCardEpisode(event.card, req, event.positionSec)
            }
            is CoreEvent.CompanionChanged -> {
                companion = companion.copy(paired = event.paired, online = event.online, peerName = event.peerName)
                if (settings.tvboxLocalT3) {
                    invalidateMode(Mode.TVBOX)
                    if (mode == Mode.TVBOX && channelId == "sources") refreshSources()
                }
                if (page == Page.COMPANION) viewModelScope.launch { refreshCompanion() }
            }
            is CoreEvent.AuthUpdated -> {
                modes = modes.map { if (it.id == event.mode) it.copy(signedIn = event.signedIn, needsLogin = !event.signedIn && it.needsLogin) else it }
                if (event.signedIn) showToast("${event.mode.fallbackLabel} 已登录 ${event.account}")
                if (login?.mode == event.mode && event.signedIn) closeLogin()
                if (phoneRemoteLoginMode == event.mode && event.signedIn) closeModal()
                viewModelScope.launch { refreshAuth() }
                invalidateMode(event.mode)
            }
            is CoreEvent.PluginSettingsUpdated -> {
                if (pluginSettings.open && pluginSettings.mode == event.mode) {
                    reloadPluginSettings()
                }
                if (event.reload) {
                    onPluginSettingsReloaded(event.mode)
                } else {
                    viewModelScope.launch {
                        loadModes()
                        refreshAuth()
                    }
                }
            }
            is CoreEvent.Toast -> showToast(event.message, event.level)
            is CoreEvent.DownloadUpdated -> downloads.onUpdated(event.download)
            is CoreEvent.Unknown -> Unit
        }
    }

    /** A phone action takes over the screen: drop players, details and modals first. */
    /** MyTV has no subscription yet (`need_source`): go to its source manager, or the phone remote. */
    fun openSources() {
        leaveOverlays()
        val tab = channels.valueOrNull?.firstOrNull { it.kind == ChannelKind.SOURCES }
        if (mode == Mode.TVBOX && tab != null) {
            selectChannel(tab)
            run(Effect.FocusContent)
        } else {
            openPhoneRemote()
        }
    }

    private fun leaveOverlays() {
        sleepTimer.dismissExpired()
        if (comicReader != null) closeComicReader()
        if (comicSources.open) closeComicSources()
        if (pluginSettings.open) closePluginSettings()
        when (remote) {
            is RemoteState.LongPlayer, is RemoteState.ShortFeed -> intent(UiIntent.ClosePlayer)
            is RemoteState.Reader -> intent(UiIntent.CloseReader)
            else -> Unit
        }
        if (remote is RemoteState.Modal) intent(UiIntent.CloseModal)
        closeWebLogin()
        closeCompanionManual()
        if (remote == RemoteState.DetailSheet || remote == RemoteState.CreatorSheet || remote is RemoteState.ModePicker || remote is RemoteState.Browse) remote = RemoteState.BrowseContent
    }

    fun showToast(message: String, level: ToastLevel = ToastLevel.INFO) {
        val t = ToastUi(message, level, SystemClock.uptimeMillis())
        toast = t
        viewModelScope.launch {
            delay(toastDurationMs(message))
            if (toast?.id == t.id) toast = null
        }
    }

    private fun showError(e: Throwable, prefix: String = "") {
        val detail = (e as? CoreException)?.detail
        val hint = when (detail?.action) {
            ErrorAction.LOGIN -> "（到 设置 › 平台与账号 扫码登录）"
            ErrorAction.PROXY -> if (detail.code == "youtube_verification") "" else "（需要代理：手机扫码助手里填写）"
            ErrorAction.COMPANION -> if (detail.code == NEED_LOCAL_T3) "（需要桌面伴侣，或在设置开启本机解析 T3）" else "（需要桌面伴侣在线）"
            else -> if (detail?.code == NEED_SOURCE) "（MyTV › 片源，或用手机扫码助手粘贴订阅）" else ""
        }
        showToast(prefix + (detail?.message ?: e.message ?: "出错了") + hint, ToastLevel.ERROR)
    }

    private fun errorOf(e: Throwable): ErrorDetail =
        (e as? CoreException)?.detail ?: ErrorDetail(code = "io", message = e.message ?: "网络错误", action = ErrorAction.RETRY)

    // ---------------------------------------------------------------- modes & feeds

    private suspend fun loadModes() {
        val c = client ?: return
        runCatching { c.modes() }.onSuccess { list -> if (list.isNotEmpty()) modes = list }
    }

    /**
     * After a plugin is installed, updated or removed: the core has already dropped a removed
     * mode from its settings, so take its settings too, or the next save would send the removed
     * mode back and be refused with 未知模式 (#879). A mode that is gone is left for the default.
     */
    internal fun reloadModes() {
        val c = client ?: return
        viewModelScope.launch {
            loadModes()
            val prevSettings = settings
            runCatching { c.settings() }.onSuccess { applySavedSettings(prevSettings, it) }
            if (modes.none { it.id == mode }) switchActiveModeInBackground(settings.defaultMode)
        }
    }

    val hiddenModes: Set<Mode> get() = settings.hiddenModes.toSet()

    fun modeInfo(m: Mode = mode): ModeInfo = modes.firstOrNull { it.id == m } ?: ModeInfo(m)

    fun primaryMode(group: ModeGroup): Mode = groupMemory.primaryMode(group, mode, hiddenModes, modes)

    fun chooseMode(m: Mode) {
        if (modes.none { it.id == m } || m in hiddenModes) return
        groupMemory = groupMemory.remember(m, modes)
        modePreferences.edit()
            .putString("groupModes", groupMemory.encode())
            .apply()
        selectMode(m)
    }

    /** Switches active mode without leaving the current pane (e.g. when hiding the active mode in Settings). */
    private fun switchActiveModeInBackground(m: Mode) {
        if (modes.none { it.id == m }) return
        groupMemory = groupMemory.remember(m, modes)
        modePreferences.edit()
            .putString("groupModes", groupMemory.encode())
            .apply()
        if (m != mode) {
            searchJob?.cancel()
            suggestJob?.cancel()
            searchReturnPage = null
            searchReturnFocusKey = null
            search = search.copy(suggest = SuggestResponse(), submission = null, lockedMode = null)
            mode = m
            hero = null
            channelId = null
            loadChannels(m)
        }
    }

    fun selectMode(m: Mode) {
        groupMemory = groupMemory.remember(m)
        if (m != mode && settings.refreshOnEnter && m in REFRESH_ON_ENTER) {
            // 进入时刷新 (#1154): each feed kept from the last visit loads once more as it shows, its swipe feed from the top.
            val prefix = "${m.id}/"
            feeds.keys.filterTo(staleOnEntry) { it.startsWith(prefix) }
            embeddedIndex.keys.removeAll { it.startsWith(prefix) }
        }
        if (m != mode) {
            searchJob?.cancel()
            suggestJob?.cancel()
            searchReturnPage = null
            searchReturnFocusKey = null
            search = search.copy(suggest = SuggestResponse(), submission = null, lockedMode = null)
        }
        if (m != mode || channels !is Load.Ready) {
            mode = m
            hero = null
            channelId = null
            loadChannels(m)
        }
        if (focusedTarget is FocusedTarget.Card) focusedTarget = FocusedTarget.ContentOther
        page = Page.FEED
    }

    private fun loadChannels(m: Mode) {
        val c = client ?: return
        channelsJob?.cancel()
        channels = Load.Loading
        channelsJob = viewModelScope.launch {
            val result = runCatching { c.channels(m) }
            ensureActive()
            channels = result.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) })
            val list = channels.valueOrNull.orEmpty()
            if (list.none { it.id == channelId }) {
                val start = preferredHongguoStart.takeIf { m == Mode.HONGGUO }
                val tab = list.find { it.id == start?.channel } ?: list.firstOrNull() ?: return@launch
                if (start == HongguoStart.RECENT && tab.id == start.channel) {
                    channelId = tab.id
                    loadFeed(m, tab.id, mapOf("track" to "recent"))
                } else {
                    selectChannel(tab, showFeed = false)
                }
            }
        }
    }

    fun currentChannel(): ChannelTab? = channels.valueOrNull?.firstOrNull { it.id == channelId }

    fun selectChannel(tab: ChannelTab, showFeed: Boolean = true) {
        channelId = tab.id
        if (showFeed) {
            searchReturnPage = null
            searchReturnFocusKey = null
            if (search.lockedMode != null) search = search.copy(lockedMode = null)
            page = Page.FEED
        }
        if (focusedTarget is FocusedTarget.Card) focusedTarget = FocusedTarget.ContentOther
        hero = null
        when (tab.kind) {
            ChannelKind.SOURCES -> refreshSources()
            ChannelKind.DISK -> refreshSources()
            ChannelKind.LIVE -> if (mode == Mode.TVBOX) refreshLiveGroups() else ensureFeed(mode, tab.id)
            else -> ensureFeed(mode, tab.id)
        }
    }

    private var companionReturnPage: Page = Page.SETTINGS

    internal fun leaveCompanion() {
        showPage(companionReturnPage)
    }

    fun showPage(p: Page) {
        if (p == Page.COMPANION && page != Page.COMPANION) {
            companionReturnPage = page
        }
        if (p != Page.SEARCH) {
            searchReturnPage = null
            searchReturnFocusKey = null
            if (search.lockedMode != null) search = search.copy(lockedMode = null)
        }
        if (focusedTarget is FocusedTarget.Card && (focusedTarget as FocusedTarget.Card).fromPage != p) {
            focusedTarget = FocusedTarget.ContentOther
        }
        page = p
        historyPicks = null
        when (p) {
            Page.HISTORY -> refreshHistory()
            Page.SETTINGS -> {
                viewModelScope.launch { refreshAuth() }
                val readyInstalling = (update as? UpdateUi.Ready)?.installing == true
                val stale = updateCheckedAtMs > 0L && System.currentTimeMillis() - updateCheckedAtMs >= UPDATE_STALE_MS
                if (update == UpdateUi.Idle || (stale && update !is UpdateUi.Checking && update !is UpdateUi.Downloading && !readyInstalling)) {
                    checkUpdate()
                }
            }
            Page.COMPANION -> viewModelScope.launch { refreshCompanion() }
            Page.SEARCH -> if (search.suggest.hot.isEmpty()) loadSuggest()
            Page.FEED -> Unit
        }
    }

    internal fun openSettingsCategory(category: SettingsCategory) {
        settingsCategory = category
        pendingSettingsCategoryFocus = category
        restoreFocusKey = null
        showPage(Page.SETTINGS)
        if (remote !is RemoteState.Browse) {
            leaveOverlays()
        }
        remote = RemoteState.BrowseContent
    }

    fun feedKey(m: Mode, channel: String) = "${m.id}/$channel"

    private fun ensureFeed(m: Mode, channel: String) {
        val key = feedKey(m, channel)
        val st = feeds[key]
        val stale = staleOnEntry.remove(key)
        if (st == null || st.load is Load.Failed || stale || (m == Mode.HONGGUO && channel == "track") || (m == Mode.FANQIE && channel == "shelf")) {
            loadFeed(m, channel, st?.filter ?: initialFilter(m, channel))
        }
    }

    private fun initialFilter(m: Mode, channel: String): Map<String, String> = when {
        m == Mode.HONGGUO && channel == "discover" && !touchRouting -> mapOf("theme" to "all")
        m == Mode.YOUTUBE && channel == YOUTUBE_SUBS && modePreferences.getBoolean(PREF_YOUTUBE_HIDE_SHORTS, false) -> mapOf("shorts" to "hide")
        else -> emptyMap()
    }

    fun reloadFeed() {
        val ch = channelId ?: return
        val st = feeds[feedKey(mode, ch)]
        if (st?.load is Load.Ready) refreshFeed(mode, ch) else loadFeed(mode, ch, st?.filter ?: initialFilter(mode, ch))
    }

    /** Re-fetches the first page while the current one stays up, so a refresh never blanks the list. */
    private fun refreshFeed(m: Mode, channel: String) {
        val c = client ?: return
        val key = feedKey(m, channel)
        val st = feeds[key] ?: return
        if (st.refreshing) return
        val previous = st.load.valueOrNull
        // Dropping loadingMore makes an append still in flight stand down instead of landing on the new page.
        feeds[key] = st.copy(refreshing = true, loadingMore = false)
        viewModelScope.launch {
            val r = runCatching { c.feed(m, channel, "", st.filter) }
            val now = feeds[key]?.takeIf { it.refreshing } ?: return@launch
            feeds[key] = r.fold(
                {
                    val page = if (m == Mode.BILI && channel == "home" && st.filter.isEmpty() && previous != null) {
                        mergeBiliHomeRefresh(previous, it)
                    } else {
                        it
                    }
                    now.ready(key, page)
                },
                {
                    showError(it)
                    now.copy(refreshing = false)
                },
            )
            r.getOrNull()?.let {
                filteredRun.remove(key)
                fetchPastFilteredPage(key, it.items)
            }
        }
    }

    /** Whether the current top tab is re-fetching behind the page on screen. */
    val browseRefreshing: Boolean
        get() = currentChannel()?.let { feeds[feedKey(mode, it.id)] }?.refreshing == true

    /** Increments when a browse refresh starts so the visible editorial list can return to item zero. */
    var browseRefreshGeneration by mutableIntStateOf(0)
        private set

    /** Steps to the neighbouring top tab, [step] -1 for the previous and +1 for the next; false at either end. */
    fun stepChannel(step: Int): Boolean {
        val tabs = channels.valueOrNull.orEmpty()
        val at = tabs.indexOfFirst { it.id == channelId }
        val next = tabs.getOrNull(at + step)?.takeIf { at >= 0 } ?: return false
        selectChannel(next)
        return true
    }

    fun setFilter(key: String, value: String) {
        val ch = channelId ?: return
        val old = feeds[feedKey(mode, ch)]?.filter ?: emptyMap()
        val next = when {
            isComicMode(mode) -> nextComicFilter(old, key, value)
            mode == Mode.BILI && ch == "pgc" && key == "type" && value != (old[key] ?: "1") -> {
                // Each category advertises different years, regions, styles and sort IDs.
                mapOf(key to value)
            }
            mode == Mode.FANQIE && ch == "discover" && key == "gender" && value != (old[key] ?: "") -> {
                // Switching 男频 / 女频 / 全部 swaps the category list; keep status/score if chosen.
                buildMap {
                    if (value.isNotEmpty()) put("gender", value)
                    old["status"]?.takeIf { it.isNotEmpty() }?.let { put("status", it) }
                    old["score"]?.takeIf { it.isNotEmpty() }?.let { put("score", it) }
                }
            }
            mode == Mode.FANQIE && ch == "discover" && key == "category" && value != (old[key] ?: "") -> {
                // Switching category resets category-specific upstream filter keys while keeping gender/status/score.
                buildMap {
                    old["gender"]?.takeIf { it.isNotEmpty() }?.let { put("gender", it) }
                    if (value.isNotEmpty()) put("category", value)
                    old["status"]?.takeIf { it.isNotEmpty() }?.let { put("status", it) }
                    old["score"]?.takeIf { it.isNotEmpty() }?.let { put("score", it) }
                }
            }
            else -> old + (key to value)
        }
        if (mode == Mode.YOUTUBE && ch == YOUTUBE_SUBS && key == "shorts") {
            modePreferences.edit().putBoolean(PREF_YOUTUBE_HIDE_SHORTS, value == "hide").apply()
        }
        loadFeed(mode, ch, next)
    }

    /** Switches a filter on the active creator profile (e.g. B站 UP主 投稿视频 / 动态, #1134). */
    fun setCreatorFilter(key: String, value: String) {
        val ui = creator ?: return
        val feedKey = feedKey(ui.source, ui.channel)
        val old = feeds[feedKey]?.filter ?: emptyMap()
        val next = (old + (key to value)).filterValues { it.isNotEmpty() }
        if (next == old) return
        loadFeed(ui.source, ui.channel, next)
    }

    private fun FeedState.ready(key: String, page: FeedPage): FeedState {
        val themes = if (key == feedKey(Mode.HONGGUO, "discover") && "theme" in filter) {
            page.filters.firstOrNull { it.key == "theme" }
        } else null
        return FeedState(Load.Ready(page), filter, hongguoThemes = themes ?: hongguoThemes)
    }

    private fun loadFeed(m: Mode, channel: String, requested: Map<String, String>) {
        val c = client ?: return
        val key = feedKey(m, channel)
        val filter = if (m == Mode.DOUYIN && channel == "picks" &&
            (requested["tab"]?.toIntOrNull() ?: 0) in settings.hiddenDouyinPickTabs
        ) {
            val first = settings.douyinPickTabs.firstOrNull { it.pickId !in settings.hiddenDouyinPickTabs }
            if (first == null || first.value.isEmpty()) requested - "tab" else requested + ("tab" to first.value)
        } else requested
        val shown = feeds[key]
        val pending = FeedState(
            Load.Loading, filter, hongguoThemes = shown?.hongguoThemes,
            previous = shown?.load?.valueOrNull ?: shown?.previous,
        )
        if (feeds[key] == pending) return
        feeds[key] = pending
        viewModelScope.launch {
            val r = runCatching { c.feed(m, channel, "", filter) }
            if (feeds[key] === pending) {
                feeds[key] = r.fold({ pending.ready(key, it) }, { pending.copy(load = Load.Failed(errorOf(it))) })
                r.getOrNull()?.let {
                    filteredRun.remove(key)
                    fetchPastFilteredPage(key, it.items)
                }
            }
        }
    }

    private val loadingShelves = mutableSetOf<String>()

    /**
     * Appends the next page of the shelf [shelfId] in [m]'s [channel]: its cursor pages it as a feed's
     * does, such as each of YouTube 媒体库's playlists (#758) or a MyTV 发现 category.
     */
    fun loadMoreShelf(m: Mode, channel: String, shelfId: String) {
        val c = client ?: return
        val key = feedKey(m, channel)
        val st = feeds[key] ?: return
        val shelf = st.load.valueOrNull?.shelves?.firstOrNull { it.id == shelfId } ?: return
        if (!shelf.hasMore || shelf.cursor.isEmpty() || !loadingShelves.add("$key|$shelfId")) return
        val cursor = shelf.cursor
        viewModelScope.launch {
            val next = runCatching { c.feed(m, channel, cursor, st.filter) }
            loadingShelves.remove("$key|$shelfId")
            val current = feeds[key] ?: return@launch
            val page = current.load.valueOrNull ?: return@launch
            val p = next.getOrElse { return@launch showError(it) }
            val shelves = page.shelves.map {
                if (it.id != shelfId || it.cursor != cursor) it
                else it.copy(items = dedupCards(it.items, p.items), hasMore = p.hasMore && p.nextCursor.isNotEmpty(), cursor = p.nextCursor)
            }
            feeds[key] = current.copy(load = Load.Ready(page.copy(shelves = shelves)))
        }
    }

    /** Appends the next page for a grid or short feed, if its current request still owns the feed. */
    fun loadMore(m: Mode, channel: String) {
        val c = client ?: return
        val key = feedKey(m, channel)
        val st = feeds[key] ?: return
        val pageNow = st.load.valueOrNull ?: return
        if (!pageNow.hasMore || st.loadingMore || st.refreshing) return
        val pending = st.copy(loadingMore = true)
        feeds[key] = pending
        viewModelScope.launch {
            var fetched = runCatching { c.feed(m, channel, pageNow.nextCursor, st.filter) }
            if (fetched.exceptionOrNull().isCursorExpired()) {
                // The core dropped this list's pager (its memory trim when the app went to the
                // background, or a restart): start the list over, as the merge leaves out what is
                // shown already. Without this, 正在加载更多 stayed for good (#874).
                fetched = runCatching { c.feed(m, channel, "", st.filter) }
            }
            val next = fetched.getOrNull()
            // A failure was silent, so the feed being played just stopped at its end.
            if (next == null && key == playbackQueue?.feedKey) fetched.exceptionOrNull()?.let(::showError)
            val current = feeds[key] ?: return@launch
            val base = current.load.valueOrNull ?: return@launch
            // A dislike can remove cards while this one-use cursor is in flight.
            val additions = if (current === pending) {
                next?.items.orEmpty()
            } else {
                if (key !in douyinRecommendations || !current.loadingMore || base.nextCursor != pageNow.nextCursor) return@launch
                // Exclude repeats of the removed cards even if this page predates the write.
                dedupCards(pageNow.items, next?.items.orEmpty()).drop(pageNow.items.size)
            }
            val merged = if (next == null) base else {
                val items = dedupCards(base.items, additions)
                val boundedItems = if (m == Mode.BILI && channel == "home" && st.filter.isEmpty()) {
                    items.take(BILI_HOME_REFRESH_CAP)
                } else {
                    items
                }
                base.copy(
                    items = boundedItems,
                    nextCursor = next.nextCursor,
                    hasMore = next.hasMore,
                )
            }
            feeds[key] = st.copy(load = Load.Ready(merged))
            val shown = shownCards(key, additions)
            playbackQueue?.let { q -> if (q.feedKey == key && shown.isNotEmpty()) playbackQueue = q.append(shown) }
            if (next != null) fetchPastFilteredPage(key, additions)
        }
    }

    private fun invalidateMode(m: Mode) {
        feeds.keys.filter { it.startsWith("${m.id}/") }.forEach(feeds::remove)
        if (m == Mode.FANQIE) {
            feeds.remove(feedKey(Mode.HONGGUO, "track"))
            if (mode == Mode.HONGGUO && page == Page.FEED && channelId == "track") {
                ensureFeed(Mode.HONGGUO, "track")
            }
        }
        if (m == mode && page == Page.FEED) channelId?.let { ensureFeed(m, it) }
    }

    /**
     * Invalidates only Fanqie's personal shelf/recent channels (and Hongguo's synced track shelf),
     * leaving 推荐 (discover) and 排行 (rank) intact so returning from a book never auto-refreshes (#1308).
     */
    private fun invalidateFanqieShelves() {
        feeds.remove(feedKey(Mode.FANQIE, "shelf"))
        feeds.remove(feedKey(Mode.FANQIE, "recent"))
        feeds.remove(feedKey(Mode.HONGGUO, "track"))
        if (mode == Mode.HONGGUO && page == Page.FEED && channelId == "track") {
            ensureFeed(Mode.HONGGUO, "track")
        } else if (mode == Mode.FANQIE && page == Page.FEED && (channelId == "shelf" || channelId == "recent")) {
            channelId?.let { ensureFeed(Mode.FANQIE, it) }
        }
    }

    private fun invalidateAllModes() {
        feeds.clear()
        if (page == Page.FEED) channelId?.let { ensureFeed(mode, it) }
    }

    /** Card focus drives the hero header after 400 ms and tracks the active card for MENU actions (#466). */
    fun onCardFocused(
        card: MediaCard,
        focusKey: String,
        list: List<MediaCard> = listOf(card),
        feedKey: String? = null,
    ) {
        restoreFocusKey = null
        lastFocusKey = focusKey
        focusedTarget = FocusedTarget.Card(
            card = card,
            list = list,
            feedKey = feedKey,
            focusKey = focusKey,
            fromPage = page,
        )
        heroJob?.cancel()
        heroJob = viewModelScope.launch {
            delay(dev.margbug.mydouyin.tv.ui.theme.TvDims.HERO_DEBOUNCE_MS)
            hero = card
        }
    }

    internal fun onRailItemFocused(item: RailFocusItem) {
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.CONTEXT_MENU) return
        focusedTarget = FocusedTarget.Rail(item)
    }

    internal fun onNonCardContentFocused() {
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.CONTEXT_MENU) return
        focusedTarget = FocusedTarget.ContentOther
    }

    /** Focuses [card] and opens its context menu (used by touch long-press on reservation/history cards). */
    fun openCardMenu(card: MediaCard, focusKey: String, list: List<MediaCard>, feedKey: String?) {
        intent(UiIntent.FocusedContent)
        onCardFocused(card, focusKey, list, feedKey)
        onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
    }

    private var lastFocusKey: String? = null

    // ---------------------------------------------------------------- opening things

    /** OK on a card. [list] is its row or grid, used for adjacent videos or live channels. */
    fun openCard(card: MediaCard, list: List<MediaCard> = listOf(card), feedKey: String? = null) {
        if (touchRouting) return openCardForPhone(card, list, feedKey)
        if (card.reservationOnly()) {
            showToast("这部短剧还未上线")
            return
        }
        restoreFocusKey = lastFocusKey
        when (if (liveJoinsShortFeed(card, list)) OpenAction.SHORT_FEED else openActionFor(card)) {
            OpenAction.DYNAMIC_POST -> openDynamicPost(card)
            OpenAction.CREATOR -> openCreator(card)
            OpenAction.DETAIL -> openDetail(card)
            OpenAction.LONG_PLAYER -> {
                val cards = list.filter { openActionFor(it) == OpenAction.LONG_PLAYER }.ifEmpty { listOf(card) }
                playbackQueue = PlaybackQueue(cards, cards.indexOf(card).coerceAtLeast(0), feedKey)
                playOrigin = card
                play(requestFor(card), live = false)
            }
            OpenAction.LIVE_PLAYER -> {
                liveList = liveListFor(card, list)
                playOrigin = card
                play(requestFor(card), live = true)
            }
            OpenAction.SHORT_FEED -> {
                val cards = list.filterNot { it.reservationOnly() || it.isUserCard || it.isDynamicPostCard }.ifEmpty { listOf(card) }
                playbackQueue = PlaybackQueue(cards, cards.indexOf(card).coerceAtLeast(0), feedKey)
                intent(UiIntent.PlayShort)
                playQueuedCard()
            }
        }
    }

    private fun requestFor(card: MediaCard) = PlayRequest(card.source, card.id, episodeIndex = card.episodeIndex, extra = card.extra)

    // ---------------------------------------------------------------- touch navigation

    /**
     * True while [AppRoot] composes a touch layout: card taps follow iOS tap-to-play
     * ([openCardForPhone]) and detail/creator pages stack in [phoneNav]. TV keeps [openActionFor].
     */
    internal var touchRouting by mutableStateOf(false)
        private set

    internal val phoneNav = PhoneNavStack()

    internal fun setTouchRouting(on: Boolean) {
        if (touchRouting == on) return
        touchRouting = on
        if (!on) phoneNav.clear()
        if (feeds.remove(feedKey(Mode.HONGGUO, "discover")) != null && mode == Mode.HONGGUO && channelId == "discover") {
            ensureFeed(mode, "discover")
        }
    }

    /** Set by an embedded swipe-feed tab (推荐 / For You / 刷剧): the phone shell hides its dock and floats a dark header. */
    var immersiveBrowseChrome by mutableStateOf(false)

    /**
     * Set while the embedded swipe feed is in clean screen (iOS `setCleanScreenChromeHidden`): the
     * shell hides its header, and the tablet its sidebar, so the video goes full screen (#866).
     */
    var cleanScreenChromeHidden by mutableStateOf(false)

    /** The Discover channel (its feed key) whose swipe feed plays on [playback] inside the tabs. */
    internal var embeddedFeedKey by mutableStateOf<String?>(null)
        private set
    private var embeddedOwner: Any? = null
    private val embeddedIndex = HashMap<String, Int>()

    /** The vertical feed owns [playback]: the short-feed player, or a Discover channel's embedded feed. */
    private val inShortFeed: Boolean
        get() = remote is RemoteState.ShortFeed || (embeddedFeedKey != null && remote !is RemoteState.LongPlayer)

    /**
     * The Discover channel's embedded feed is the one playing (iOS `.shortVideo` / `.dramaRecommend`): a
     * swipe steps to the next card, a multi-episode drama included, and a page loops at its end (#896).
     */
    private val inEmbeddedFeed: Boolean
        get() = embeddedFeedKey != null && playbackQueue?.feedKey == embeddedFeedKey

    /**
     * TV's 红果 → 刷剧 (#935): a drama opened from the swipe channel's posters plays in `TvShortFeed`
     * where ↑/↓ step dramas, as the phone's embedded feed does; → still opens its episodes.
     */
    private val inTvDramaFeed: Boolean
        get() {
            val key = playbackQueue?.feedKey ?: return false
            return !touchRouting && mode == Mode.HONGGUO &&
                channels.valueOrNull.orEmpty().any { it.kind == ChannelKind.SHORT_FEED && feedKey(Mode.HONGGUO, it.id) == key }
        }

    /** A multi-episode title opened on its own (iOS `.dramaBinge`): swipes step its episodes, not the queue. */
    internal val swipeStepsEpisodes: Boolean
        get() = !inEmbeddedFeed && !inTvDramaFeed && (playback.session?.episodes?.size ?: 0) > 1

    /** The episode switch under way, which the phone binge slides to at once, and 切集触感反馈 (#1069). */
    internal val episodeSwitch = EpisodeSwitchCue(modePreferences)

    /** 界面显隐与防烧屏 and 四象限自定义手势 of the phone swipe feed (#1032). */
    internal val phoneOverlay = PhoneOverlayPrefs(modePreferences)

    internal fun isFeedLayoutMode(source: Mode = mode): Boolean = isFeedLayoutMode(source, modeInfo(source))

    /** A touch tap (iOS `AppRouter.openCard`): anything playable plays at once; the detail page comes from collections or the long-press 「查看详情」. */
    internal fun openCardForPhone(card: MediaCard, list: List<MediaCard> = listOf(card), feedKey: String? = null) {
        if (card.reservationOnly()) {
            showToast("这部短剧还未上线")
            return
        }
        restoreFocusKey = lastFocusKey
        if (isComicMode(card.source) && !card.isUserCard && !card.isDynamicPostCard) {
            return openDetail(card)
        }
        val route = if (liveJoinsShortFeed(card, list)) PhoneCardRoute.SHORT_FEED else phoneCardRouteFor(card, modeInfo(card.source))
        if (route == PhoneCardRoute.SHORT_FEED || route == PhoneCardRoute.LONG_PLAYER || route == PhoneCardRoute.LIVE_PLAYER) {
            parkBackgroundAudio(card.source)
        }
        when (route) {
            PhoneCardRoute.DYNAMIC_POST -> openDynamicPost(card)
            PhoneCardRoute.CREATOR -> openCreator(card)
            PhoneCardRoute.DETAIL -> openDetail(card)
            PhoneCardRoute.READER -> openReader(card)
            PhoneCardRoute.LIVE_PLAYER -> {
                liveList = liveListFor(card, list)
                playOrigin = card
                play(requestFor(card), live = true)
            }
            PhoneCardRoute.SHORT_FEED -> {
                val cards = list.filterNot { it.reservationOnly() || it.isUserCard || it.isDynamicPostCard }.ifEmpty { listOf(card) }
                playbackQueue = PlaybackQueue(cards, cards.indexOf(card).coerceAtLeast(0), feedKey)
                intent(UiIntent.PlayShort)
                playQueuedCard()
            }
            PhoneCardRoute.LONG_PLAYER -> {
                val cards = list.filter { phoneCardRouteFor(it, modeInfo(it.source)) == PhoneCardRoute.LONG_PLAYER }.ifEmpty { listOf(card) }
                playbackQueue = PlaybackQueue(cards, cards.indexOf(card).coerceAtLeast(0), feedKey)
                playOrigin = card
                if (opensAtSeriesResume(card)) playSeriesAtResume(card) else play(requestFor(card), live = false)
            }
        }
    }

    /**
     * Whether [card] opens where the core's detail says its series was left: it names no episode, and it
     * says it has several or is a plugin's (懂片帝), whose search and feed cards do not count episodes (#979).
     */
    private fun opensAtSeriesResume(card: MediaCard): Boolean = card.episode == 0 &&
        (card.totalEpisodes > 1 || (card.totalEpisodes == 0 && (card.source == Mode.DONGPIAN || modeInfo(card.source).isPlugin)))

    /** A series card that names no episode resumes where the core's detail says it was left (iOS `startEpisodeIndex == nil`). */
    private fun playSeriesAtResume(card: MediaCard) {
        audioPlayerMinimized = false
        if (remote !is RemoteState.LongPlayer) intent(UiIntent.PlayLong(live = false))
        val c = client ?: return
        viewModelScope.launch {
            val det = runCatching { c.detail(card) }.getOrNull()
            if (remote !is RemoteState.LongPlayer || playOrigin != card) return@launch
            if (det == null) return@launch play(requestFor(card), live = false)
            val route = det.routes.firstOrNull { it.id == det.resumeRouteId } ?: det.routes.firstOrNull()
            val ep = route?.episodes?.firstOrNull { it.index == det.resumeEpisodeIndex }
            val req = PlayRequest(card.source, card.id, routeId = route?.id.orEmpty(), episodeIndex = det.resumeEpisodeIndex, episodeId = ep?.id.orEmpty(), extra = card.extra)
            play(req, live = false, startAtSec = det.resumePositionSec.takeIf { it > 0 })
        }
    }

    /** Collect marks the phone UI knows of, by [collectKey]: seeded from the library's shelves, flipped by [toggleCollectCard]. */
    internal val collectedCards = mutableStateMapOf<String, Boolean>()

    internal fun isCardCollected(card: MediaCard): Boolean = collectedCards[collectKey(card)] == true

    /**
     * Collects (追剧, 书架, 收藏) or un-collects [card] in its platform account (iOS `setCollectedRemotely`):
     * the mark flips at once and flips back when the core refuses.
     */
    internal fun toggleCollectCard(card: MediaCard) {
        val c = client ?: return
        val key = collectKey(card)
        val wanted = collectedCards[key] != true
        collectedCards[key] = wanted
        viewModelScope.launch {
            runCatching { c.interact(InteractRequest(card.source, card.id, InteractAction.COLLECT, wanted, card.creatorAuthorId)) }
                .onSuccess { a ->
                    collectedCards[key] = a.collected
                    showToast(collectToastFor(card.source, a.collected, card.title))
                }
                .onFailure {
                    if (it is CancellationException) throw it
                    collectedCards[key] = !wanted
                    showError(it)
                }
        }
    }

    /** Offline downloads, kept current by `download.updated`. */
    internal val downloads = DownloadsStore(viewModelScope, { client }, { showToast(it) })

    /** A drama's finished downloads while one of them plays, so its next episode plays from disk too (#1068). */
    private var offlineDrama: List<DownloadItem>? = null

    /**
     * Plays a finished download from the core's loopback file server, without asking the platform again. A drama's
     * other finished episodes come along as its episodes, so auto-play and the picker go on offline (#1068).
     */
    internal fun openDownload(item: DownloadItem, seekFromEndMs: Long? = null) {
        val c = client ?: return
        val drama = offlineEpisodes(downloads.items, item).takeIf { eps -> eps.size > 1 && eps.any { it.jobId == item.jobId } }
        val card = MediaCard(
            source = item.source,
            id = item.id,
            title = item.title,
            subtitle = item.subtitle,
            author = item.author,
            cover = item.cover,
            isVertical = item.aspect == "9:16",
            episode = item.episodeIndex + 1,
        )
        val session = PlaySession(
            sessionId = "",
            source = item.source,
            id = item.id,
            title = item.title,
            subtitle = item.subtitle,
            author = item.author,
            cover = item.cover,
            isVertical = card.isVertical,
            streamUrl = item.fileUrl.ifEmpty { c.downloadFileUrl(item.jobId) },
            streamType = item.streamType,
            episodes = drama?.map { Episode(index = it.episodeIndex, id = it.episodeId, title = "第 ${it.episodeIndex + 1} 集") }.orEmpty(),
            currentEpisodeIndex = item.episodeIndex,
        )
        resolveJob?.cancel()
        offlineDrama = drama
        playbackQueue = null
        liveList = null
        playOrigin = card
        audioPlayerMinimized = false
        if (remote !is RemoteState.LongPlayer) intent(UiIntent.PlayLong(live = false))
        playback.open(
            session,
            PlayRequest(item.source, item.id, episodeIndex = item.episodeIndex, episodeId = item.episodeId),
            origin = card,
            seekFromEndMs = seekFromEndMs,
        )
    }

    /** The latest 「AI 找片」 question on the phone search page and the plugin's answer. */
    internal var aiSearchUi by mutableStateOf<AiSearchUi?>(null)
        private set
    private var aiSearchJob: Job? = null

    /** Asks [mode]'s plugin (`ai_search`) in plain words; a newer question replaces the one in flight. */
    internal fun aiSearch(mode: Mode, prompt: String) {
        val c = client ?: return
        val asked = AiSearchUi(mode, prompt.trim())
        if (asked.prompt.isEmpty()) return
        aiSearchJob?.cancel()
        aiSearchUi = asked
        aiSearchJob = viewModelScope.launch {
            val r = runCatching { c.aiSearch(mode, asked.prompt) }
            if (r.exceptionOrNull() is CancellationException) return@launch
            aiSearchUi = asked.copy(load = r.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }))
        }
    }

    internal fun clearAiSearch() {
        aiSearchJob?.cancel()
        aiSearchUi = null
    }

    /** Before a touch page is pushed: a chain rooted at the tabs starts a new stack, otherwise the covered page's state is saved. */
    private fun beginPhoneRoute() {
        if (!touchRouting) return
        val root = phoneChainRoot(remote)
        val top = phoneNav.top
        val ui = detail
        val profile = creator
        when {
            root == RemoteState.DetailSheet && top is PhoneRoute.Detail && ui != null -> phoneNav.replaceTop(PhoneRoute.Detail(ui))
            root == RemoteState.CreatorSheet && top is PhoneRoute.Creator && profile != null -> phoneNav.replaceTop(PhoneRoute.Creator(profile))
            else -> {
                phoneNav.clear()
                return
            }
        }
        val post = dynamicPost
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.DYNAMIC_POST && post != null) phoneNav.push(PhoneRoute.DynamicPost(post.card))
    }

    /** Back on a stacked touch page shows the page under it; false leaves it to the state machine (back to the tabs). */
    private fun popPhoneRoute(): Boolean {
        if (!touchRouting || (remote != RemoteState.DetailSheet && remote != RemoteState.CreatorSheet)) return false
        if (phoneNav.depth < 2) {
            phoneNav.clear()
            return false
        }
        phoneNav.pop()
        showPhoneRoute()
        return true
    }

    private fun showPhoneRoute() {
        when (val top = phoneNav.top) {
            is PhoneRoute.Detail -> {
                detail = top.ui
                intent(UiIntent.OpenDetail)
                if (top.ui.load !is Load.Ready) fetchDetail(top.ui.card)
            }
            is PhoneRoute.Creator -> {
                creator = top.ui
                intent(UiIntent.OpenCreator)
                ensureFeed(top.ui.source, top.ui.channel)
            }
            is PhoneRoute.DynamicPost -> {
                phoneNav.pop()
                showPhoneRoute()
                openDynamicPost(top.card)
            }
            null -> Unit
        }
    }

    /** `mydouyin://mode/<id>`, `search`, `library` and `settings` (parsed by MainActivity): leaves any overlay for that tab. */
    fun openDeepLink(link: DeepLink) {
        leaveOverlays()
        when (link) {
            is DeepLink.ModeTab -> {
                chooseMode(link.mode)
                showPage(Page.FEED)
            }
            DeepLink.Search -> openSearchTab()
            DeepLink.Library -> showPage(Page.HISTORY)
            DeepLink.Settings -> showPage(Page.SETTINGS)
        }
    }

    internal var playOrigin by mutableStateOf<MediaCard?>(null)
        private set

    fun openDetail(card: MediaCard) {
        // Dynamic posts and photo notes have no episodes to play: open the post sheet directly (#1100, #1134).
        // Feed-layout plugins (MyZhihu) render pins/answers/articles inside the Zhihu detail screen instead.
        if (card.isDynamicPostCard && !isFeedLayoutMode(card.source)) return openDynamicPost(card)
        beginPhoneRoute()
        val ui = DetailUi(card)
        detail = ui
        if (touchRouting) phoneNav.push(PhoneRoute.Detail(ui))
        intent(UiIntent.OpenDetail)
        fetchDetail(card, refresh = card.source == Mode.FANQIE)
    }

    /** Forces a live upstream reload of the open detail page's metadata and catalog (#1319). */
    fun refreshDetail() {
        val d = detail ?: return
        detail = d.copy(load = Load.Loading)
        fetchDetail(d.card, refresh = true)
    }

    fun openDynamicPost(card: MediaCard) {
        postJob?.cancel()
        dynamicPost = DynamicPostUi(card)
        intent(UiIntent.OpenModal(ModalKind.DYNAMIC_POST))
        val c = client ?: return
        if (card.isPhotoNote) return loadPhotoNote(c, card)
        val opusId = card.extra["opusId"] ?: return
        val ref = buildJsonObject {
            put("opusId", opusId)
            card.extra["cvid"]?.let { put("cvid", it) }
        }
        postJob = viewModelScope.launch {
            val body = runCatching {
                withContext(Dispatchers.Default) { c.detail(card.copy(extra = ref)).postBody }
            }.getOrNull() ?: return@launch
            val current = dynamicPost ?: return@launch
            if (body.blocks.isEmpty()) return@launch
            dynamicPost = current.copy(
                body = body,
                selectedImageIndex = current.selectedImageIndex.coerceIn(0, body.images.lastIndex.coerceAtLeast(0)),
                fullscreenImage = current.fullscreenImage && body.images.isNotEmpty(),
            )
        }
    }

    /**
     * A photo note's pictures, text, author and counts are its detail's (#1100): the post body, and
     * the detail card over the tapped one, so the author row and counts fill in.
     */
    private fun loadPhotoNote(c: CoreClient, card: MediaCard) {
        postJob = viewModelScope.launch {
            val det = runCatching { withContext(Dispatchers.Default) { c.detail(card) } }
                .onFailure { if (it is CancellationException) throw it }
                .getOrElse { e ->
                    if (dynamicPost?.card == card) showToast("加载笔记失败：${e.message.orEmpty()}", ToastLevel.ERROR)
                    return@launch
                }
            val current = dynamicPost?.takeIf { it.card == card } ?: return@launch
            val body = det.postBody?.takeIf { it.blocks.isNotEmpty() }
            val shown = det.card?.let { it.copy(source = card.source, id = card.id, extra = JsonObject(card.extra + it.extra)) } ?: card
            dynamicPost = current.copy(
                card = shown,
                body = body ?: current.body,
                selectedImageIndex = current.selectedImageIndex.coerceIn(0, (body?.images?.lastIndex ?: 0).coerceAtLeast(0)),
            )
        }
    }

    fun selectDynamicPostImage(index: Int, total: Int) {
        val cur = dynamicPost ?: return
        if (total <= 0) return
        dynamicPost = cur.copy(selectedImageIndex = index.coerceIn(0, total - 1))
    }

    fun stepDynamicPostImage(delta: Int, total: Int) {
        val cur = dynamicPost ?: return
        if (total <= 1) return
        val next = (cur.selectedImageIndex + delta).coerceIn(0, total - 1)
        if (next != cur.selectedImageIndex) {
            dynamicPost = cur.copy(selectedImageIndex = next)
        }
    }

    fun setDynamicPostFullscreen(fullscreen: Boolean) {
        val cur = dynamicPost ?: return
        if (cur.fullscreenImage != fullscreen) {
            dynamicPost = cur.copy(fullscreenImage = fullscreen)
        }
    }

    fun closeDynamicPost() {
        dynamicPost = null
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.DYNAMIC_POST) {
            intent(UiIntent.CloseModal)
        }
    }

    fun openDynamicLinkedVideo(bvid: String, title: String = "", cover: String = "") {
        val id = bvid.trim()
        if (id.isEmpty()) return
        closeDynamicPost()
        openCard(MediaCard(source = Mode.BILI, id = id, title = title, cover = cover))
    }

    fun openCreator(
        source: Mode,
        authorId: String,
        name: String = "",
        avatar: String = "",
        subtitle: String = "",
        followed: Boolean? = null,
    ) {
        val id = authorId.trim()
        if (id.isEmpty()) {
            showToast("暂无法打开该作者主页")
            return
        }
        val ui = CreatorUi(
            source = source,
            authorId = id,
            initialName = name,
            initialAvatar = avatar,
            initialSubtitle = subtitle,
            followedOverride = followed,
        )
        beginPhoneRoute()
        creator = ui
        if (touchRouting) phoneNav.push(PhoneRoute.Creator(ui))
        intent(UiIntent.OpenCreator)
        ensureFeed(source, ui.channel)
    }

    /** Plays [card] immediately from a context menu action, bypassing the detail sheet when possible. */
    fun playCardImmediately(card: MediaCard, list: List<MediaCard> = listOf(card), feedKey: String? = null) {
        if (card.reservationOnly()) {
            showToast("这部短剧还未上线")
            return
        }
        restoreFocusKey = lastFocusKey
        when {
            card.isUserCard -> openCreator(card)
            isComicMode(card.source) -> openComicReader(card)
            isFeedLayoutMode(card.source) && !card.isVideoContentKind() -> openDetail(card)
            isReadableSource(card.source) && !card.isVideoContentKind() -> openReader(card)
            openActionFor(card) == OpenAction.DETAIL -> {
                playOrigin = card
                play(requestFor(card), live = card.isLive)
            }
            else -> openCard(card, list, feedKey)
        }
    }

    /** Opens the detail sheet for the item currently playing in ShortFeed or LongPlayer (#466). */
    fun openCurrentPlayerDetail() {
        val card = currentPlayerCard() ?: return
        // A player opened from this title's detail page goes back to it rather than stacking a second copy (#1009).
        val shown = detail?.card
        val fromDetail = (remote as? RemoteState.ShortFeed)?.returnTo ?: (remote as? RemoteState.LongPlayer)?.returnTo
        if (touchRouting && fromDetail == RemoteState.DetailSheet && shown?.source == card.source && shown.id == card.id) {
            return intent(UiIntent.ClosePlayer)
        }
        openDetail(card)
    }

    internal fun currentPlayerCard(): MediaCard? {
        val origin = playbackQueue?.current ?: playOrigin
        val s = playback.session
        return when {
            origin != null && (s == null || (origin.source == s.source && origin.id == s.id)) -> origin
            s != null -> MediaCard(
                source = s.source,
                id = s.id,
                title = s.title,
                subtitle = s.subtitle,
                author = s.author,
                authorId = s.authorId,
                cover = s.cover,
                isLive = s.isLive,
                isVertical = s.isVertical,
                totalEpisodes = s.episodes.size,
            )
            else -> origin
        }
    }

    /** Closes any active context menu/player and opens ModePickerOverlay (#466). */
    fun openModePickerFromContextMenu() {
        intent(UiIntent.OpenModePicker)
    }

    /** Dismisses ContextMenuModal without emitting a conflicting focus restore before navigating away. */
    internal fun dismissContextMenuForAction() {
        val m = remote as? RemoteState.Modal ?: return
        if (m.kind == ModalKind.CONTEXT_MENU) {
            remote = m.returnTo
        }
    }

    /** Refreshes the active browse/history/search/creator list (#466). */
    fun refreshCurrentBrowseList() {
        if (page == Page.FEED) {
            currentChannel()?.takeUnless { it.kind == ChannelKind.SOURCES || it.kind == ChannelKind.DISK }?.let {
                browseRefreshGeneration++
            }
        }
        when {
            remote == RemoteState.DetailSheet -> detail?.card?.let(::fetchDetail)
            remote == RemoteState.CreatorSheet -> reloadCreator()
            page == Page.HISTORY -> refreshHistory()
            page == Page.SEARCH -> if (search.submission != null) retrySearch() else loadSuggest(immediate = true)
            page == Page.COMPANION -> viewModelScope.launch { refreshCompanion() }
            page == Page.FEED -> when (val tab = currentChannel()) {
                null -> loadChannels(mode)
                else -> when (tab.kind) {
                    ChannelKind.SOURCES -> refreshSources()
                    ChannelKind.DISK -> if (disk != null) listDisk() else refreshSources()
                    ChannelKind.LIVE -> if (mode == Mode.TVBOX) refreshLiveGroups() else reloadFeed()
                    else -> reloadFeed()
                }
            }
            else -> Unit
        }
    }

    fun openCreator(card: MediaCard) {
        openCreator(
            source = card.source,
            authorId = card.creatorAuthorId,
            name = if (card.isUserCard) card.title.ifEmpty { card.author } else card.author.ifEmpty { card.title },
            avatar = card.authorAvatarUrl,
            subtitle = if (card.isUserCard) card.subtitle else "",
            followed = card.extra["followed"]?.jsonPrimitive?.booleanOrNull,
        )
    }

    fun openCurrentPlayerCreator() {
        val s = playback.session
        val card = playbackQueue?.current ?: playOrigin
        val source = s?.source ?: card?.source ?: return
        val authorId = s?.let(::authorIdOf).orEmpty().ifEmpty { card?.creatorAuthorId.orEmpty() }
        val name = s?.author?.ifEmpty { null } ?: card?.author.orEmpty()
        val avatar = s?.authorAvatar?.ifEmpty { null } ?: card?.authorAvatarUrl.orEmpty()
        openCreator(source, authorId, name, avatar, followed = s?.actions?.followed)
    }

    fun reloadCreator() {
        val ui = creator ?: return
        loadFeed(ui.source, ui.channel, emptyMap())
    }

    fun toggleCreatorFollow() {
        val ui = creator ?: return
        if (ui.followBusy) return
        val c = client ?: return
        val key = feedKey(ui.source, ui.channel)
        val heroFollowed = feeds[key]?.load?.valueOrNull?.hero?.extra?.get("followed")?.jsonPrimitive?.booleanOrNull
        val currentlyFollowed = ui.followedOverride ?: heroFollowed ?: false
        val target = !currentlyFollowed
        creator = ui.copy(followBusy = true)
        viewModelScope.launch {
            runCatching { c.interact(InteractRequest(ui.source, "user:${ui.authorId}", InteractAction.FOLLOW, target, ui.authorId)) }
                .onSuccess { a ->
                    if (creator?.authorId == ui.authorId && creator?.source == ui.source) {
                        creator = creator?.copy(followedOverride = a.followed, followBusy = false)
                    }
                    feeds[key]?.let { st ->
                        val page = st.load.valueOrNull
                        val hero = page?.hero
                        if (hero != null) {
                            val nextExtra = buildJsonObject {
                                hero.extra.forEach { (k, v) -> put(k, v) }
                                put("followed", a.followed)
                            }
                            feeds[key] = st.copy(load = Load.Ready(page.copy(hero = hero.copy(extra = nextExtra))))
                        }
                    }
                    if (ui.source == Mode.DOUYIN) {
                        feeds.remove(feedKey(Mode.DOUYIN, "mine"))
                    }
                    showToast(actionToast(ui.source, InteractAction.FOLLOW, a))
                }
                .onFailure { e ->
                    if (creator?.authorId == ui.authorId && creator?.source == ui.source) {
                        creator = creator?.copy(followBusy = false)
                    }
                    showError(e)
                }
        }
    }

    private fun fetchDetail(card: MediaCard, refresh: Boolean = false) {
        val c = client ?: return
        viewModelScope.launch {
            val r = runCatching { c.detail(card, refresh = refresh) }
            val d = detail ?: return@launch
            if (d.card != card) return@launch
            detail = r.fold(
                { det ->
                    val routeId = det.resumeRouteId.ifEmpty { det.routes.firstOrNull()?.id.orEmpty() }
                    d.copy(load = Load.Ready(det), routeId = routeId, group = initialDetailGroup(det, routeId))
                },
                { d.copy(load = Load.Failed(errorOf(it))) },
            )
        }
    }

    /** Marks in the detail page's 选集 the episodes [s] saw played through (#773). */
    private fun syncDetailWatched(s: PlaySession) {
        val d = detail ?: return
        val det = d.load.valueOrNull ?: return
        val card = det.card ?: d.card
        if (card.source != s.source || card.id != s.id) return
        val ids = s.watchedEpisodeIds
        if (ids.isEmpty()) return
        detail = d.copy(load = Load.Ready(det.copy(routes = det.routes.map { it.copy(episodes = it.episodes.withWatched(ids)) })))
    }

    fun selectRoute(routeId: String) { detail = detail?.copy(routeId = routeId, group = 0) }
    fun selectEpisodeGroup(group: Int) { detail = detail?.copy(group = group) }

    /** [routeId] picks a list shown outside the 线路 chips, as Bili's 合集 section (#699). */
    fun playFromDetail(episodeIndex: Int, resume: Boolean, routeId: String = detail?.routeId.orEmpty()) {
        val d = detail ?: return
        val det = d.load.valueOrNull ?: return
        val route = det.routes.firstOrNull { it.id == routeId } ?: det.routes.firstOrNull()
        val ep = route?.episodes?.firstOrNull { it.index == episodeIndex }
        val card = det.card ?: d.card
        if (isComicMode(card.source)) {
            return openComicReader(
                book = card,
                chapterId = if (resume) "" else ep?.id.orEmpty(),
                routeId = route?.id.orEmpty(),
                routes = det.routes,
            )
        }
        if (isFeedLayoutMode(card.source) && !card.isVideoContentKind()) return
        if (isReadableSource(card.source) && !card.isVideoContentKind()) return openReader(card, if (resume) "" else ep?.id.orEmpty())
        playOrigin = card
        val req = PlayRequest(card.source, card.id, routeId = route?.id.orEmpty(), episodeIndex = episodeIndex, episodeId = ep?.id.orEmpty(), extra = card.extra)
        val start = when {
            !resume -> 0
            card.source == Mode.HONGGUO -> null
            else -> det.resumePositionSec
        }
        playCardEpisode(card, req, start)
    }

    /**
     * Plays [request], an episode of [card] named by a detail page or a handoff. A touch Hongguo drama plays in
     * the vertical player it opens in from the tabs, its episodes a swipe apart (#1009); anything else in the long player.
     */
    internal fun playCardEpisode(card: MediaCard, request: PlayRequest, startAtSec: Int?) {
        if (touchRouting && card.source == Mode.HONGGUO) {
            parkBackgroundAudio(card.source)
            playbackQueue = PlaybackQueue(listOf(card), 0, null)
            intent(UiIntent.PlayShort)
            return playQueuedCard(startAtSec, request.withDecodableQuality())
        }
        play(request, live = card.isLive, startAtSec = startAtSec)
    }

    fun toggleDetailAction(action: InteractAction) {
        val d = detail ?: return
        val det = d.load.valueOrNull ?: return
        val card = det.card ?: d.card
        val target = when (action) {
            InteractAction.COLLECT -> !det.collected
            InteractAction.FOLLOW -> !det.followed
            else -> true
        }
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.interact(InteractRequest(card.source, card.id, action, target, card.authorId)) }
                .onSuccess { a ->
                    detail = detail?.copy(load = Load.Ready(det.copy(collected = a.collected, followed = a.followed)))
                    if (card.source == Mode.FANQIE) {
                        invalidateFanqieShelves()
                    } else if (card.source == Mode.XIMALAYA || card.source == Mode.WEREAD || isComicMode(card.source)) {
                        invalidateMode(card.source)
                    }
                    if (card.source == Mode.YOUTUBE && action == InteractAction.COLLECT) {
                        feeds.remove(feedKey(Mode.YOUTUBE, "library"))
                        showToast(actionToast(card.source, action, a))
                    }
                }
                .onFailure(::showError)
        }
    }

    /** Phone audio player minimize: returns to browse while keeping background audio alive. */
    var audioPlayerMinimized by mutableStateOf(false)
        private set

    val hasMinimizedAudio: Boolean
        get() = (audioPlayerMinimized && playback.session?.source == Mode.XIMALAYA) || audio.queue?.kind == AudioLaneKind.ALBUM

    fun minimizeAudioPlayer() {
        if (playback.session?.source != Mode.XIMALAYA) {
            onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN))
            return
        }
        audioPlayerMinimized = true
        remote = RemoteState.BrowseContent
    }

    fun reopenAudioPlayer() {
        // The album on the lane goes back to the full player, where it left off.
        if (audio.queue?.kind == AudioLaneKind.ALBUM) {
            val back = audio.stop() ?: return
            val track = back.queue.current
            playOrigin = track.card
            play(track.request, live = false, startAtSec = (back.positionMs / 1000).toInt())
            return
        }
        val s = playback.session ?: return
        if (s.source != Mode.XIMALAYA) return
        audioPlayerMinimized = false
        if (remote !is RemoteState.LongPlayer) intent(UiIntent.PlayLong(live = false))
    }

    fun stopBackgroundAudio() {
        audioPlayerMinimized = false
        if (audio.queue?.kind == AudioLaneKind.ALBUM) audio.stop()
        // Only Ximalaya: a video playing beside the lane's album stays.
        if (playback.session?.source == Mode.XIMALAYA || playback.session == null) {
            resolveJob?.cancel()
            playback.close()
        }
    }

    /**
     * Something other than Ximalaya ([next]) is about to take [playback]: on a phone, an album left
     * playing behind the tabs moves to the audio lane, paused where it was, and stays in the orb
     * (iOS: a video pauses the background audio, it does not end it).
     */
    private fun parkBackgroundAudio(next: Mode?) {
        if (!touchRouting || !audioPlayerMinimized || next == Mode.XIMALAYA) return
        val s = playback.session ?: return
        val r = playback.request ?: return
        if (s.source != Mode.XIMALAYA) return
        audio.park(albumQueue(s, r, audioOrigin, sessionCoverUrl(s)), playback.positionMs(), display = s)
    }

    /** Resolves a lane track, taking the session [prefetchNext] already holds for it. */
    private suspend fun resolveForAudio(request: PlayRequest): PlaySession {
        val key = prefetchKey(request)
        prefetched.remove(key)?.let { return it }
        prefetchInFlight.remove(key)?.let { flight -> return withContext(NonCancellable) { flight.await() } }
        val c = checkNotNull(client) { "core stopped" }
        return withContext(Dispatchers.IO) { c.play(request) }
    }

    /** Resolves [request] and opens it; the player layer shows right away with a spinner. */
    fun play(request: PlayRequest, live: Boolean, startAtSec: Int? = null) {
        parkBackgroundAudio(request.source)
        if (audio.queue?.kind == AudioLaneKind.FEED) audio.stop()
        audioPlayerMinimized = false
        if (remote !is RemoteState.LongPlayer) intent(UiIntent.PlayLong(live))
        resolve(if (live) request else request.withDecodableQuality(), startAtSec)
    }

    private fun PlayRequest.withDecodableQuality(): PlayRequest =
        if (quality.isNotEmpty()) this else copy(quality = decodableQualityBySource[source].orEmpty())

    /**
     * Plays the title on at a lower resolution after its stream failed to decode twice (#763), or
     * once when it is beyond every decoder (#930). Later titles from the source start at that quality.
     */
    internal fun onVodDecodeFailure(failedLines: Int? = null): Boolean {
        val s = playback.session ?: return false
        val r = playback.request ?: return false
        val next = lowerResolutionQuality(s.qualities, failedLines) ?: return false
        decodableQualityBySource[s.source] = next.id
        val resumeSec = (playback.positionMs() / 1000).toInt()
        showToast("当前画质无法解码，已切换至${next.label}")
        playback.prepareSwitch(playOrigin)
        resolve(r.copy(quality = next.id), resumeSec)
        return true
    }

    /** Refreshes a TVBox direct URL once after a transient HTTP or container failure (#1127). */
    internal fun onVodStreamError(error: PlaybackException, positionMs: Long): Boolean {
        val s = playback.session ?: return false
        val r = playback.request ?: return false
        if (s.source != Mode.TVBOX) return false
        playback.prepareSwitch(playOrigin)
        resolve(r, (positionMs.coerceAtLeast(0L) / 1000L).toInt())
        return true
    }

    private fun resolve(
        request: PlayRequest,
        startAtSec: Int? = null,
        seekFromEndMs: Long? = null,
        beforeOpen: (() -> Unit)? = null,
    ) {
        val c = client ?: return
        episodeSwitch.resolving(request)
        offlineDrama = null
        stopReaderAudio()
        resolveJob?.cancel()
        resolveJob = viewModelScope.launch {
            if (request.source == Mode.HONGGUO) playback.lastReport?.join()
            val key = prefetchKey(request)
            var pending = prefetched.remove(key)
            try {
                if (pending == null) {
                    // Removing a flight transfers its sole close/open responsibility to this job.
                    val flight = prefetchInFlight.remove(key)
                    if (flight != null) {
                        pending = withContext(NonCancellable) { flight.await() }
                    } else {
                        // Capture the result before dispatching back to a possibly cancelled UI job.
                        withContext(Dispatchers.IO) { pending = c.play(request) }
                    }
                }
                ensureActive()
            } catch (e: CancellationException) {
                pending?.let { closeCorePlayAsync(it.sessionId) }
                throw e
            } catch (e: Exception) {
                ensureActive()
                val code = if (e is CoreException) "HTTP_${e.status}" else e.javaClass.simpleName
                playback.diagnostics.record("play_resolve $code")
                val detail = errorOf(e)
                if (detail.code == "need_verify" && detail.verify != null) {
                    startVerificationWithDismiss(
                        request.source,
                        detail.verify,
                        onDismiss = {
                            playback.failSwitch(detail.message)
                            if (playback.session == null) intent(UiIntent.ClosePlayer)
                        },
                    ) {
                        resolve(request, startAtSec, seekFromEndMs, beforeOpen)
                    }
                    return@launch
                }
                showError(e)
                playback.failSwitch(detail.message)
                if (playback.session == null) intent(UiIntent.ClosePlayer)
                return@launch
            }
            if (inShortFeed) beforeOpen?.invoke()
            onSessionResolved(checkNotNull(pending), request, startAtSec, seekFromEndMs)
        }
    }

    private fun onSessionResolved(
        s: PlaySession,
        request: PlayRequest,
        startAtSec: Int?,
        seekFromEndMs: Long? = null,
    ) {
        if (remote is RemoteState.LongPlayer || inShortFeed) {
            playback.open(s, request, startAtSec, playOrigin, seekFromEndMs)
            // A short that looped ([onPlaybackEnded]) left its player repeating; each item starts plain.
            playback.player?.repeatMode = Player.REPEAT_MODE_OFF
            if (s.source == Mode.XIMALAYA) audioOrigin = playOrigin
            resetComments()
            if (inShortFeed) {
                if (relatedWorksForId != s.id) {
                    relatedWorksJob?.cancel()
                    relatedWorks = null
                    relatedWorksForId = null
                    shortDrawerTab = if (s.episodes.size > 1) ShortDrawerTab.EPISODES else ShortDrawerTab.COMMENTS
                }
                if (s.source == Mode.HONGGUO && relatedWorksForId != s.id) {
                    loadRelatedWorks()
                }
                prefetchNext()
                queueAutoplayEpisode()
            }
        } else {
            closeCorePlayAsync(s.sessionId)
        }
    }

    fun switchQuality(id: String) {
        val r = playback.request ?: return
        val isLive = playback.session?.isLive == true
        if (isLive) {
            livePreferredQualityBySource[r.source] = id
            resetLiveRecoveryState()
        }
        if (r.source == Mode.DOUYIN) rememberDouyinQuality(id, isLive)
        if (r.source == Mode.HONGGUO && !isLive) rememberHongguoQuality(id)
        val resumeSec = if (isLive) null else (playback.positionMs() / 1000).toInt()
        resolve(r.copy(quality = id), resumeSec)
    }

    /**
     * A quality picked in a Hongguo player persists to [TvSettings.hongguoResolution] ("智能" / ""
     * maps to 0), matching Douyin's preference persistence (#1273). Automatic decoder step-downs do
     * not come here, so they never overwrite the preference.
     */
    private fun rememberHongguoQuality(id: String) {
        val target = hongguoResolutionForQuality(id) ?: return
        if (target != settings.hongguoResolution) {
            updateSettings { it.copy(hongguoResolution = target) }
        }
    }

    /**
     * A quality picked in a Douyin player becomes the default for later videos or live rooms, as on
     * the desktop (#835). Automatic step-downs (#763, #930, #1030, live recovery) do not come here,
     * so they never overwrite the preference.
     */
    private fun rememberDouyinQuality(id: String, live: Boolean) {
        val pref = if (id == "智能") "" else id
        when {
            live && pref in DOUYIN_LIVE_QUALITIES && pref != settings.douyinLiveQuality ->
                updateSettings { it.copy(douyinLiveQuality = pref) }
            !live && pref in PREFERRED_QUALITIES && pref != settings.preferredQuality ->
                updateSettings { it.copy(preferredQuality = pref) }
        }
    }

    /** 重试 on the phone audio player's error: asks the core again for the same episode, where it stopped. */
    internal fun retryPlayback() {
        val r = playback.request ?: return
        val resumeSec = (playback.positionMs() / 1000).toInt()
        playback.prepareSwitch(playOrigin)
        resolve(r, resumeSec)
    }

    fun switchAudioQuality(id: String) {
        val r = playback.request ?: return
        val resumeSec = if (playback.session?.isLive == true) null else (playback.positionMs() / 1000).toInt()
        resolve(r.copy(audioQuality = id), resumeSec)
    }

    /** Plays a dubbed video's other language from where it is (#758), or switches an embedded ExoPlayer audio track. */
    fun switchAudioTrack(id: String) {
        if (id.startsWith(EMBEDDED_AUDIO_TRACK_PREFIX)) {
            playback.selectEmbeddedAudioTrack(id)
            return
        }
        val r = playback.request ?: return
        resolve(r.copy(audioTrack = id), (playback.positionMs() / 1000).toInt())
    }

    fun switchRoute(id: String) {
        val r = playback.request ?: return
        val s = playback.session ?: return
        val resumeSec = if (s.isLive) null else (playback.positionMs() / 1000).toInt()
        val current = s.episodes.firstOrNull { it.index == s.currentEpisodeIndex }
        val request = when {
            s.source == Mode.BILI && current != null && id == "season" && r.routeId != id ->
                r.copy(routeId = id, episodeId = current.id)
            s.source == Mode.BILI && current != null && r.routeId == "season" && id != r.routeId ->
                r.copy(id = current.id, routeId = id, episodeIndex = 0, episodeId = current.ref.toString())
            else -> r.copy(routeId = id)
        }
        resolve(request, resumeSec)
    }

    /**
     * Plays [ep] from the route that is not playing, as the 合集 or 分P list beside the other (#699). Leaving
     * 合集 for 分P stays on the video now playing, whose BVID the 合集 list holds.
     */
    fun playRouteEpisode(routeId: String, ep: Episode) {
        val r = playback.request ?: return
        val s = playback.session ?: return
        val current = s.episodes.firstOrNull { it.index == s.currentEpisodeIndex }
        val id = if (r.routeId == "season" && current != null) current.id else r.id
        resolve(r.copy(id = id, routeId = routeId, episodeIndex = ep.index, episodeId = ep.id), startAtSec = 0)
    }

    fun playEpisode(index: Int, seekFromEndMs: Long? = null) {
        val s = playback.session ?: return
        offlineDrama?.takeIf { s.sessionId.isEmpty() && it.first().id == s.id }?.let { drama ->
            drama.firstOrNull { it.episodeIndex == index }?.let { openDownload(it, seekFromEndMs = seekFromEndMs) }
            return
        }
        val r = playback.request ?: return
        val ep = s.episodes.firstOrNull { it.index == index } ?: return
        episodeSwitch.begin(s.id, ep.index)
        val req = r.copy(episodeIndex = ep.index, episodeId = ep.id)
        val start = if (seekFromEndMs != null || s.source == Mode.HONGGUO) null else 0
        val cached = prefetched.remove(prefetchKey(req))
        if (cached != null) {
            resolveJob?.cancel()
            onSessionResolved(cached, req, startAtSec = start, seekFromEndMs = seekFromEndMs)
            return
        }
        if (playback.canSeamlessEpisodeSwitch()) {
            playback.prepareEpisodeSwitch()
        } else {
            playback.prepareSwitch()
        }
        resolve(req, start, seekFromEndMs = seekFromEndMs)
    }

    /** Rewinds past 00:00 of the current 红果 episode into the tail of the previous episode (#1258). */
    internal fun rewindToPreviousEpisode(overflowMs: Long) {
        val prev = previousEpisodeInfo(playback.session) ?: return
        playEpisode(prev.episode.index, seekFromEndMs = overflowMs.coerceAtLeast(0L))
    }

    internal fun stepEpisode(delta: Int): Boolean {
        val s = playback.session ?: return false
        // A swipe while an episode still loads steps on from that one, the page on screen.
        val from = pendingEpisode(s, episodeSwitch.hop, playback.switching)?.index ?: s.currentEpisodeIndex
        val pos = s.episodes.indexOfFirst { it.index == from }
        val next = s.episodes.getOrNull(pos + delta)
        if (next == null) {
            showToast(if (delta > 0) "已经是最后一集" else "已经是第一集")
            return false
        }
        playEpisode(next.index)
        return true
    }

    private fun episodeStep(delta: Int) {
        stepEpisode(delta)
    }

    internal fun updateSleepSettings(settings: SleepSettings) {
        sleepSettings = settings
        settings.save(sleepPrefs)
        scheduleDailySleep()
    }

    private fun scheduleDailySleep() {
        dailyJob?.cancel()
        if (!sleepSettings.daily) return
        dailyJob = timerScope.launch {
            while (true) {
                val now = localTime()
                val wait = dailySleepDelayMs(now, sleepSettings.minuteOfDay, sleepPrefs.getInt("lastDate", 0))
                if (wait == 0L && (started || playback.isPlaying || audio.isPlaying || readerAudio.playing)) {
                    sleepPrefs.edit().putInt("lastDate", now.sleepDate).apply()
                    sleepTimer.expire()
                }
                // Recheck the local clock after timezone and system time changes.
                delay(if (wait > 0) minOf(wait, 60_000L) else 60_000L)
            }
        }
    }

    /** Whether the running timer was set from the reader's menu, so leaving the reader takes it away (#1217). */
    private var sleepTimerFromReader = false

    fun selectSleepTimer(preset: SleepTimerPreset) {
        val wasActive = sleepTimer.state.isActive
        sleepTimer.select(preset)
        sleepTimerFromReader = false
        if (preset != SleepTimerPreset.OFF || wasActive) {
            showToast(when {
                preset == SleepTimerPreset.OFF && sleepSettings.daily -> "已关闭单次定时，每天 ${sleepSettings.timeLabel} 仍生效"
                preset != SleepTimerPreset.OFF && sleepSettings.autoExit -> "已设置：${preset.label}后倒计时退出"
                else -> sleepTimerSelectedToast(preset)
            })
        }
    }

    /**
     * The reader's 定时停止 (#1217): the one sleep timer, worded for 听书. A countdown pauses the reading voice
     * when it runs out; 读完本章 stops it at the chapter's end instead of turning on to the next.
     */
    fun selectReaderSleepTimer(preset: SleepTimerPreset) {
        val wasActive = sleepTimer.state.isActive
        sleepTimer.select(preset)
        sleepTimerFromReader = preset != SleepTimerPreset.OFF
        if (preset == SleepTimerPreset.OFF && !wasActive) return
        showToast(when {
            preset == SleepTimerPreset.OFF -> "已关闭定时停止"
            sleepSettings.autoExit -> "已设置：${preset.readerLabel}后停止朗读并倒计时退出"
            else -> "已设置：${preset.readerLabel}后停止朗读"
        })
    }

    fun openSleepTimerModal() {
        val st = remote
        if (st is RemoteState.ShortFeed && st.phase != ShortPhase.FEED_PLAYING) {
            intent(UiIntent.PickedFromList)
        }
        if ((remote as? RemoteState.Modal)?.kind != ModalKind.SLEEP_TIMER) {
            intent(UiIntent.OpenModal(ModalKind.SLEEP_TIMER))
        }
    }

    fun dismissSleepExpired() {
        if (!sleepTimer.state.isExpired) return
        sleepTimer.dismissExpired()
        when (remote) {
            is RemoteState.LongPlayer, is RemoteState.ShortFeed -> {
                val reopen = playback.reopenRequestAfterSuspend()
                if (reopen != null) resolve(reopen.first, reopen.second) else playback.resumeFromSleep()
            }
            RemoteState.BrowseRail -> run(Effect.FocusRail)
            RemoteState.BrowseContent -> run(Effect.FocusContent)
            else -> Unit
        }
    }

    fun exitForSleep() {
        sleepTimer.clear()
        resolveJob?.cancel()
        clearPrefetched()
        stopReaderAudio()
        dailyJob?.cancel()
        audio.stop()
        playback.close()
        CoreRuntime.stop()
        _exit.trySend(ExitReason.SLEEP)
    }

    private fun onSleepTimerExpired() {
        resolveJob?.cancel()
        readerAudio.pause()
        audio.pause()
        playback.pauseForSleep()
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.SLEEP_TIMER) {
            intent(UiIntent.CloseModal)
        }
    }

    internal fun onPlaybackEnded() {
        if (sleepTimer.state.isExpired) {
            playback.pauseForSleep()
            return
        }
        if (sleepTimer.onMediaEnded()) return
        val s = playback.session ?: return
        val inShortFeed = inShortFeed
        // With 自动连播 off, a phone short loops, as the apps it comes from (iOS), and so does every page of the
        // embedded feed, the next drama a swipe away (iOS `playbackEnded`). With it on, the feed moves on (#1144).
        if (touchRouting && inShortFeed && !settings.autoplayNext && (loopsOnPhone(s) || (inEmbeddedFeed && !s.isLive))) {
            playback.player?.let {
                it.repeatMode = Player.REPEAT_MODE_ONE
                it.seekTo(0)
                it.playWhenReady = true
            }
            return
        }
        if (touchRouting && inShortFeed && s.source == Mode.HONGGUO && !settings.autoplayNext) return
        val action = nextPlaybackAfterEnd(s, isShortFeed = inShortFeed, autoplayNext = settings.autoplayNext)
        // The embedded feed plays a drama's episodes on, then goes on to its next card as a swipe would.
        if (inShortFeed && inEmbeddedFeed && settings.autoplayNext && action !is EndOfPlaybackAction.Episode) {
            stepQueue(+1)
            return
        }
        when (action) {
            EndOfPlaybackAction.None -> Unit
            is EndOfPlaybackAction.Episode -> playEpisode(action.index)
            is EndOfPlaybackAction.NextCard -> advanceToNextCard(s, action.card, inShortFeed, action.seasonTransition)
            EndOfPlaybackAction.ShortQueueNext -> stepQueue(+1)
            EndOfPlaybackAction.ShowLastEpisodeToast -> showToast("已经是最后一集")
        }
    }

    private fun advanceToNextCard(previous: PlaySession, next: MediaCard, inShortFeed: Boolean, seasonTransition: Boolean) {
        syncDetailForSeriesSwitch(previous, next)
        if (seasonTransition && next.source == Mode.HONGGUO) {
            val label = next.badge.ifBlank { next.title }.ifBlank { "下一季" }
            showToast("已自动连播下一季：$label")
        }
        if (inShortFeed) {
            val existing = playbackQueue?.cards.orEmpty()
            val idx = existing.indexOfFirst { it.source == next.source && it.id == next.id }
            playbackQueue = if (idx >= 0) playbackQueue?.copy(index = idx) else PlaybackQueue(listOf(next), 0, null)
            playOrigin = next
            if (next.id != previous.id) {
                shortDrawerTab = ShortDrawerTab.EPISODES
                relatedWorksJob?.cancel()
                relatedWorks = null
                relatedWorksForId = null
                resetComments()
            }
            playback.prepareSwitch(next)
            resolve(queuedRequestFor(next), startAtSec = 0)
            return
        }
        playOrigin = next
        playback.prepareSwitch(next)
        play(queuedRequestFor(next), live = next.isLive, startAtSec = 0)
    }

    private fun syncDetailForSeriesSwitch(previous: PlaySession?, next: MediaCard) {
        val currentDetail = detail ?: return
        val detailCard = currentDetail.load.valueOrNull?.card ?: currentDetail.card
        val matchesPrevious = previous != null && detailCard.source == previous.source && detailCard.id == previous.id
        if (matchesPrevious && (detailCard.source != next.source || detailCard.id != next.id)) {
            detail = DetailUi(next)
            fetchDetail(next)
        }
    }

    // --- vertical feed ---

    /** [request] names an episode the queue's card does not, as a detail page's 选集 does. */
    private fun playQueuedCard(startAtSec: Int? = null, request: PlayRequest? = null) {
        val q = playbackQueue ?: return
        playOrigin = q.current
        if (q.feedKey != null && q.feedKey == embeddedFeedKey) embeddedIndex[q.feedKey] = q.index
        playback.prepareSwitch(q.current)
        resolve(request ?: queuedRequestFor(q.current), startAtSec)
    }

    /** A swipe on the phone feed, modal or embedded: the embedded feed steps cards, a drama opened alone its episodes. */
    internal fun stepShortFeed(delta: Int) = shortStep(delta)

    /**
     * 选集 in the embedded drama feed (iOS `openDramaBinge`): the drama on screen goes full screen on its own,
     * where swipes step its episodes. [episodeIndex] is the episode picked, null keeps the one playing where
     * it is. Back returns to the feed at this drama.
     */
    internal fun openDramaBinge(episodeIndex: Int? = null) {
        val card = playbackQueue?.current ?: return
        playbackQueue = PlaybackQueue(listOf(card), 0, null)
        // A drama that looped in the embedded feed left REPEAT_MODE_ONE on the reused player; clear it so binge auto-advances.
        playback.player?.repeatMode = Player.REPEAT_MODE_OFF
        intent(UiIntent.PlayShort)
        // The feed's next card was warming; the binge's next page is the next episode.
        clearPrefetched()
        if (episodeIndex != null && episodeIndex != playback.session?.currentEpisodeIndex) playEpisode(episodeIndex) else prefetchNext()
    }

    /**
     * Plays the Discover channel [feedKey]'s swipe feed in place (iOS embedded `ShortFeedViewController`),
     * from where it was last left; the tabs stay. [owner] is the composable showing it: the feed
     * already playing these cards only changes hands, and only its owner's [stopEmbeddedShortFeed] ends it.
     */
    internal fun startEmbeddedShortFeed(feedKey: String, cards: List<MediaCard>, owner: Any) {
        val list = cards.filterNot { it.reservationOnly() || it.isUserCard || it.isDynamicPostCard }
        if (list.isEmpty() || remote !is RemoteState.Browse) return
        val q = playbackQueue
        if (embeddedFeedKey == feedKey && q?.feedKey == feedKey && q.cards.firstOrNull() == list.first()) {
            embeddedOwner = owner
            return
        }
        parkBackgroundAudio(list.first().source)
        if (audio.queue?.kind == AudioLaneKind.FEED) audio.stop()
        val at = (embeddedIndex[feedKey] ?: 0).coerceIn(list.indices)
        embeddedFeedKey = feedKey
        embeddedOwner = owner
        playbackQueue = PlaybackQueue(list, at, feedKey)
        playQueuedCard()
    }

    /** Leaving the channel: the embedded feed's playback ends, unless a full player already took it over. */
    internal fun stopEmbeddedShortFeed(owner: Any) {
        if (embeddedOwner !== owner) return
        embeddedOwner = null
        embeddedFeedKey = null
        if (remote is RemoteState.LongPlayer || remote is RemoteState.ShortFeed) return
        if (audio.queue?.kind == AudioLaneKind.FEED) audio.stop()
        resolveJob?.cancel()
        clearPrefetched()
        playback.close()
        playbackQueue = null
        playOrigin = null
        resetComments()
    }

    /** Pulled down on the embedded feed's first video: reload the channel and start it over from the top. */
    internal fun refreshEmbeddedShortFeed(feedKey: String) {
        embeddedIndex.remove(feedKey)
        refreshCurrentBrowseList()
    }

    /**
     * 听抖音 / 听音频 (iOS `toggleListening`): the feed from the video on screen goes to the audio lane,
     * sound only, on through screen-off and the background, moving to the next video at each end.
     */
    internal fun startFeedListening() {
        val q = playbackQueue ?: return
        val title = listenTitleFor(q.current) ?: return
        val lane = feedQueue(q.cards, q.index, q.feedKey, ::queuedRequestFor, ::coverUrl) ?: return
        val position = playback.positionMs()
        playback.playWhenReady(false)
        audio.start(lane, position)
        showToast("$title：锁屏或切到后台也会继续播放，播完接着下一条")
    }

    /** 返回看视频: the video feed picks up at the track the lane reached, where it reached it. */
    internal fun stopFeedListening() {
        if (audio.queue?.kind != AudioLaneKind.FEED) return
        val back = audio.stop() ?: return
        val q = playbackQueue ?: return
        val card = back.queue.current.card
        val at = q.cards.indexOf(card).takeIf { it >= 0 } ?: q.index
        if (at == q.index && playback.player != null) {
            playback.seekTo(back.positionMs)
            playback.playWhenReady(true)
            return
        }
        playbackQueue = q.copy(index = at)
        playQueuedCard(startAtSec = (back.positionMs / 1000).toInt())
    }

    /**
     * A quality picked while playing a queue carries to the next card from the same source. Douyin's
     * picks are its saved preferences, which the core applies to a request naming none (#835), so a
     * change in 设置 reaches the next video too.
     */
    private fun queuedRequestFor(card: MediaCard): PlayRequest {
        val now = playback.request
        val carried = now?.quality?.takeIf { now.source == card.source && card.source != Mode.DOUYIN }.orEmpty()
        val request = requestFor(card).copy(quality = carried)
        return if (card.isLive) request else request.withDecodableQuality()
    }

    /** ↑/↓ in the vertical stage: a drama opened alone steps episodes, a feed steps videos. */
    private fun shortStep(delta: Int) {
        if (swipeStepsEpisodes) episodeStep(delta) else stepQueue(delta)
    }

    private fun videoStep(delta: Int) {
        val session = playback.session ?: return
        if (session.episodes.size > 1) episodeStep(delta) else stepQueue(delta)
    }

    private fun stepQueue(delta: Int) {
        val now = playbackQueue ?: return
        val q = now.step(delta)
        if (q != null) {
            playbackQueue = q
            playQueuedCard()
        }
        // Near the end, and at it too: a page that brought nothing playable (图文 are left out) or had not come
        // yet left ↓ only saying 没有更多了, with the list stuck at a card or two (#267).
        if (q != null || delta > 0) loadMoreNearEnd(q ?: now)
        if (q == null) {
            val key = now.feedKey
            val more = delta > 0 && key != null && if (key.startsWith("search:")) {
                hasMoreSearchForFeedKey(key)
            } else {
                feeds[key]?.load?.valueOrNull?.hasMore == true
            }
            showToast(if (delta < 0) "已经是第一个" else if (more) "正在加载更多…" else "没有更多了")
        }
    }

    private fun loadMoreNearEnd(queue: PlaybackQueue) {
        val key = queue.feedKey ?: return
        if (queue.index < queue.cards.size - 3) return
        if (key.startsWith("search:")) {
            loadMoreSearchByFeedKey(key)
        } else {
            val (m, ch) = key.split('/', limit = 2)
            Mode.fromId(m)?.let { loadMore(it, ch) }
        }
    }

    private fun nextPrefetchRequest(): PlayRequest? =
        nextPrefetchRequest(playback.session, playback.request, playbackQueue, ::queuedRequestFor, inEmbeddedFeed)

    /**
     * The session [prefetchNext] holds or is fetching for [request], started now if the feed's next
     * page asks first: the warm pool shows its frame 0 and the main player takes it on the swipe, so
     * a swipe costs one `/api/v1/play`. The view model keeps owning it; null when it is not the next page.
     */
    internal suspend fun sharedPrefetch(request: PlayRequest): PlaySession? {
        val key = prefetchKey(request)
        prefetched[key]?.let { return it }
        if (nextPrefetchRequest()?.let(::prefetchKey) != key) return null
        prefetchNext()
        val flight = prefetchInFlight[key] ?: return prefetched[key]
        runCatching { flight.await() }
        return prefetched[key]
    }

    /** Resolves the next episode, season, or feed card in the background so advance starts at once. */
    private fun prefetchNext() {
        val req = nextPrefetchRequest() ?: return
        val key = prefetchKey(req)
        if (key in prefetched || key in prefetchInFlight) return
        val c = client ?: return
        val flight = viewModelScope.async(start = CoroutineStart.LAZY) {
            if (req.source == Mode.HONGGUO) playback.lastReport?.join()
            val result = runCatching { c.play(req) }
            if (prefetchInFlight[key] === coroutineContext[Job]) {
                prefetchInFlight.remove(key)
                result.onSuccess { s ->
                    if (inShortFeed && nextPrefetchRequest()?.let(::prefetchKey) == key) {
                        storePrefetched(key, s)
                        queueAutoplayEpisode()
                    } else {
                        closeCorePlayAsync(s.sessionId)
                    }
                }
            }
            result.getOrThrow()
        }
        prefetchInFlight[key] = flight
        flight.start()
    }

    /**
     * Loads the 红果 episode auto-play goes on to, once resolved, behind the one playing, so the
     * handoff plays from the player's buffer instead of starting its stream at the end (#1028).
     */
    private fun queueAutoplayEpisode() {
        val s = playback.session ?: return
        if (s.source != Mode.HONGGUO || !inShortFeed || inEmbeddedFeed || (touchRouting && !settings.autoplayNext)) return
        val next = nextPlaybackAfterEnd(s, isShortFeed = true, autoplayNext = settings.autoplayNext) as? EndOfPlaybackAction.Episode ?: return
        val req = nextPrefetchRequest()?.takeIf { it.episodeIndex == next.index } ?: return
        prefetched[prefetchKey(req)]?.let(playback::queueNext)
    }

    private fun storePrefetched(key: String, session: PlaySession) {
        prefetched.remove(key)?.let { previous ->
            if (previous.sessionId != session.sessionId) closeCorePlayAsync(previous.sessionId)
        }
        prefetched[key] = session
        while (prefetched.size > MAX_PREFETCHED) {
            val iterator = prefetched.entries.iterator()
            if (!iterator.hasNext()) break
            val evicted = iterator.next().value
            iterator.remove()
            closeCorePlayAsync(evicted.sessionId)
        }
    }

    private fun closeCorePlayAsync(sessionId: String) {
        if (sessionId.isBlank()) return
        // Its stream ends with the session: the player must not go on to it.
        playback.dropQueued(sessionId)
        val c = client ?: return
        viewModelScope.launch { runCatching { c.closePlay(sessionId) } }
    }

    private fun clearPrefetched() {
        val flights = prefetchInFlight.values.toList()
        prefetchInFlight.clear()
        flights.forEach { flight ->
            viewModelScope.launch { runCatching { flight.await() }.onSuccess { closeCorePlayAsync(it.sessionId) } }
        }
        val unused = prefetched.values.map { it.sessionId }
        prefetched.clear()
        unused.forEach(::closeCorePlayAsync)
    }

    private fun resetComments() {
        commentsJob?.cancel()
        commentsJob = null
        comments = null
        replyThreads = ReplyThreads()
    }

    fun loadComments(force: Boolean = false) {
        val s = playback.session ?: return
        val c = client ?: return
        val targetId = commentTargetId(s)
        val key = commentSessionKey(s)
        val cur = comments
        if (!force && cur != null && cur.sessionKey == key && (cur.load is Load.Ready || cur.load == Load.Loading)) {
            return
        }
        commentsJob?.cancel()
        val pending = CommentsState(sessionKey = key, load = Load.Loading)
        comments = pending
        replyThreads = ReplyThreads(sessionKey = key)
        commentsJob = viewModelScope.launch {
            val result = runCatching { c.comments(s.source, targetId, "") }
            ensureActive()
            if (comments !== pending) return@launch
            comments = pending.copy(load = result.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }))
        }
    }

    fun loadMoreComments() {
        val s = playback.session ?: return
        val c = client ?: return
        val cur = comments ?: return
        val targetId = commentTargetId(s)
        val key = commentSessionKey(s)
        if (cur.sessionKey != key) return
        val pageNow = cur.load.valueOrNull ?: return
        if (!pageNow.hasMore || pageNow.nextCursor.isEmpty() || cur.loadingMore) return
        val pending = cur.copy(loadingMore = true, loadMoreError = null)
        comments = pending
        commentsJob = viewModelScope.launch {
            val result = runCatching { c.comments(s.source, targetId, pageNow.nextCursor) }
            ensureActive()
            if (comments !== pending) return@launch
            comments = result.fold(
                onSuccess = { next ->
                    pending.copy(load = Load.Ready(mergeCommentPage(pageNow, next)), loadingMore = false, loadMoreError = null)
                },
                onFailure = { err ->
                    pending.copy(loadingMore = false, loadMoreError = errorOf(err).message)
                },
            )
        }
    }

    fun shareCurrentVideo() {
        val s = playback.session ?: return
        val url = sessionShareUrl(s) ?: return showToast("这个视频没有可分享的网页链接", ToastLevel.WARN)
        runCatching { getApplication<Application>().startActivity(shareIntent(s.title, url)) }
            .onFailure { showToast("没有可以分享的应用", ToastLevel.ERROR) }
    }

    /**
     * Starts saving the playing video, or cancels the download already running. It plays the same request in a
     * core session of its own, so swiping on or closing the player does not cut it off.
     */
    fun toggleVideoDownload() {
        videoDownloadJob?.let {
            it.cancel()
            return
        }
        val s = playback.session ?: return
        val r = playback.request ?: return
        val c = client ?: return
        videoDownloadRefusal(s)?.let { return showToast(it, ToastLevel.WARN) }
        val title = s.title.ifBlank { s.author }
        videoDownload = VideoDownload(s.sessionId, title)
        showToast("开始下载：${title.ifBlank { "视频" }}")
        videoDownloadJob = viewModelScope.launch {
            var own: PlaySession? = null
            try {
                val fresh = c.play(r).also { own = it }
                val name = videoFileName(title, "MyDouyin_${System.currentTimeMillis()}")
                val path = withContext(Dispatchers.IO) {
                    saveVideo(getApplication(), c, fresh, name) { p ->
                        withContext(Dispatchers.Main) { videoDownload = videoDownload?.copy(progress = p) }
                    }
                }
                showToast("已保存视频：$path")
            } catch (e: CancellationException) {
                showToast("已取消下载")
                throw e
            } catch (e: Exception) {
                showToast("下载视频失败：${errorOf(e).message}", ToastLevel.ERROR)
            } finally {
                own?.let { closeCorePlayAsync(it.sessionId) }
                videoDownload = null
                videoDownloadJob = null
            }
        }
    }

    fun toggleCommentReplies(index: Int, comment: Comment) {
        val s = playback.session ?: return
        val key = replyThreadKey(index, comment)
        val sessionKey = commentSessionKey(s)
        val cur = replyThreads.takeIf { it.sessionKey == sessionKey } ?: ReplyThreads(sessionKey)
        val thread = cur.threads[key] ?: ReplyThread()
        replyThreads = cur.copy(threads = cur.threads + (key to thread.copy(expanded = !thread.expanded)))
        if (!thread.expanded && thread.page == null && needsReplyFetch(comment)) loadCommentReplies(index, comment)
    }

    /** Fetches the first page of a thread, or the next one once a page is in; a no-op while one is in flight. */
    fun loadCommentReplies(index: Int, comment: Comment) {
        val s = playback.session ?: return
        val c = client ?: return
        val key = replyThreadKey(index, comment)
        val sessionKey = commentSessionKey(s)
        val cur = replyThreads.takeIf { it.sessionKey == sessionKey } ?: return
        val thread = cur.threads[key] ?: return
        val base = thread.page
        if (thread.loading || (base != null && (!base.hasMore || base.nextCursor.isEmpty()))) return
        replyThreads = cur.copy(threads = cur.threads + (key to thread.copy(loading = true, error = null)))
        viewModelScope.launch {
            val result = runCatching { c.commentReplies(s.source, commentTargetId(s), comment.id, base?.nextCursor.orEmpty()) }
            val now = replyThreads.takeIf { it.sessionKey == sessionKey } ?: return@launch
            val t = now.threads[key] ?: return@launch
            val next = result.fold(
                { page -> t.copy(page = base?.let { mergeCommentPage(it, page) } ?: page, loading = false) },
                { err -> errorOf(err).let { t.copy(loading = false, error = it.message, verify = it.verify) } },
            )
            replyThreads = now.copy(threads = now.threads + (key to next))
        }
    }

    fun selectShortDrawerTab(tab: ShortDrawerTab) {
        shortDrawerTab = tab
        when (tab) {
            ShortDrawerTab.RELATED -> loadRelatedWorks()
            // The phone's comment sheet runs its own CommentsController: no second fetch here.
            ShortDrawerTab.COMMENTS -> if (!(touchRouting && inShortFeed) && (comments == null || comments?.load is Load.Failed)) loadComments()
            ShortDrawerTab.EPISODES -> Unit
        }
    }

    fun openShortDrawer(tab: ShortDrawerTab) {
        val st = remote as? RemoteState.ShortFeed ?: return
        selectShortDrawerTab(tab)
        if (st.phase == ShortPhase.SIDE_DRAWER) return
        if (st.phase != ShortPhase.FEED_PLAYING) intent(UiIntent.PickedFromList)
        onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.UP))
    }

    fun openRelatedWorksDrawer() = openShortDrawer(ShortDrawerTab.RELATED)

    fun loadRelatedWorks(force: Boolean = false) {
        val s = playback.session ?: return
        if (!force && relatedWorksForId == s.id && (relatedWorks is Load.Ready || relatedWorks == Load.Loading)) return
        val cachedDetail = detail?.load?.valueOrNull
        val cachedCard = cachedDetail?.card ?: detail?.card
        if (!force && cachedDetail != null && cachedCard?.source == s.source && cachedCard.id == s.id) {
            relatedWorksForId = s.id
            relatedWorks = Load.Ready(cachedDetail.related)
            return
        }
        val c = client ?: return
        relatedWorksJob?.cancel()
        relatedWorksForId = s.id
        relatedWorks = Load.Loading
        relatedWorksJob = viewModelScope.launch {
            val res = runCatching { c.detail(MediaCard(source = s.source, id = s.id)) }
            ensureActive()
            if (relatedWorksForId != s.id) return@launch
            relatedWorks = res.fold({ Load.Ready(it.related) }, { Load.Failed(errorOf(it)) })
        }
    }

    /** Switches the active vertical drama player straight to a related version/season card (#399). */
    fun playRelatedCard(card: MediaCard) {
        if (card.reservationOnly()) {
            showToast("这部短剧还未上线")
            return
        }
        syncDetailForSeriesSwitch(playback.session, card)
        val existing = playbackQueue?.cards.orEmpty()
        val idx = existing.indexOfFirst { it.source == card.source && it.id == card.id }
        playbackQueue = if (idx >= 0) playbackQueue?.copy(index = idx) else PlaybackQueue(listOf(card), 0, null)
        playOrigin = card
        shortDrawerTab = ShortDrawerTab.EPISODES
        relatedWorksJob?.cancel()
        relatedWorks = null
        relatedWorksForId = null
        resetComments()
        intent(UiIntent.PickedFromList)
        playback.prepareSwitch(card)
        resolve(queuedRequestFor(card))
    }

    fun refreshDouyinRecommend(showConfirmation: Boolean = true) {
        val c = client ?: return
        if (!inShortFeed || playback.switching) return
        val channel = douyinRecommendations[playbackQueue?.feedKey]
            ?: if (playback.session?.source == Mode.DOUYIN) "recommend" else return
        val key = feedKey(Mode.DOUYIN, channel)
        val filter = feeds[key]?.filter.orEmpty()
        clearPrefetched()
        resolveJob?.cancel()
        resolveJob = viewModelScope.launch {
            val page = runCatching { c.feed(Mode.DOUYIN, channel, filter = filter) }.getOrElse {
                ensureActive()
                showError(it)
                return@launch
            }
            ensureActive()
            if (remote !is RemoteState.ShortFeed) return@launch
            val visible = if (pendingDislikes.isEmpty()) page else page.copy(items = page.items.filterNot { it.id in pendingDislikes })
            val cards = shownCards(key, visible.items).filter { openActionFor(it) == OpenAction.SHORT_FEED }
            val first = cards.firstOrNull() ?: return@launch showToast("暂无新推荐")
            // Keep the current player and queue until both the page and its first stream are ready.
            resolve(queuedRequestFor(first)) {
                feeds[key] = FeedState(Load.Ready(visible), filter)
                playbackQueue = PlaybackQueue(cards, 0, key)
                playOrigin = first
                playback.prepareSwitch(first)
                if (showConfirmation) showToast("已刷新推荐")
            }
        }
    }

    fun dislikeDouyinVideo(target: MediaCard? = null) {
        val c = client ?: return
        val session = playback.session
        val card = target ?: run {
            if (remote !is RemoteState.ShortFeed || session?.isDouyinShortVideo != true || playback.switching) return
            playbackQueue?.current?.takeIf { it.id == session.id }
                ?: MediaCard(session.source, session.id, authorId = authorIdOf(session))
        }
        if (card.source != Mode.DOUYIN || openActionFor(card) != OpenAction.SHORT_FEED || !pendingDislikes.add(card.id)) return
        if (remote is RemoteState.ShortFeed && session?.id == card.id && !playback.switching) resolveJob?.cancel()
        val removed = mutableMapOf<String, Pair<FeedState, FeedState>>()
        for (key in douyinRecommendations.keys) {
            val state = feeds[key] ?: continue
            val page = state.load.valueOrNull ?: continue
            val items = page.items.filterNot { it.id == card.id }
            if (items.size == page.items.size) continue
            val updated = state.copy(load = Load.Ready(page.copy(items = items)))
            removed[key] = state to updated
            feeds[key] = updated
        }
        val done = actionToast(card.source, InteractAction.DISLIKE, PlayActions())
        showToast(done)
        viewModelScope.launch {
            val request = InteractRequest(Mode.DOUYIN, card.id, InteractAction.DISLIKE, true, card.authorId)
            val result = runCatching { c.interact(request) }
            pendingDislikes.remove(card.id)
            result.getOrElse { error ->
                removed.forEach { (key, states) ->
                    val (original, updated) = states
                    if (feeds[key] === updated) feeds[key] = original
                }
                showError(error, prefix = done.removePrefix("已") + "失败：")
                return@launch
            }
            if (remote !is RemoteState.ShortFeed || playback.session?.source != Mode.DOUYIN) return@launch
            val queue = playbackQueue
            val remaining = queue?.cards.orEmpty().filterNot { it.id == card.id }
            if (queue != null && queue.current.id != card.id) {
                // The viewer swiped to another video while the local write was pending.
                if (queue.feedKey in douyinRecommendations && remaining.size != queue.cards.size) {
                    playbackQueue = queue.copy(cards = remaining, index = remaining.indexOf(queue.current))
                }
                return@launch
            }
            if (playback.session?.id != card.id || playback.switching) return@launch
            if (queue == null || remaining.isEmpty()) {
                refreshDouyinRecommend(showConfirmation = false)
                playbackQueue = null
                return@launch
            }
            val next = queue.copy(cards = remaining, index = queue.index.coerceAtMost(remaining.lastIndex))
            playbackQueue = next
            playQueuedCard()
            loadMoreNearEnd(next)
        }
    }

    fun interact(action: InteractAction) {
        val s = playback.session ?: return
        val c = client ?: return
        val current = s.actions
        val target = current.stateOf(action)?.not() ?: true
        // A toggle shows its new state and says so at once, clean screen included; the site's answer then
        // confirms it, corrects it or rolls it back (#967).
        val shown = current.toggled(action, target)
        if (shown != null) {
            playback.updateActions(shown)
            showToast(actionToast(s.source, action, shown))
        }
        // A later tap on the same video owns what shows; its own answer settles it.
        fun stillShown() = playback.session?.sessionId == s.sessionId && (shown == null || playback.session?.actions == shown)
        viewModelScope.launch {
            val videoId = if (s.routes.any { it.id == "collection" && it.active }) commentTargetId(s) else s.id
            runCatching { c.interact(InteractRequest(s.source, videoId, action, target, authorIdOf(s))) }
                .onSuccess { a ->
                    val settles = stillShown()
                    if (settles) playback.updateActions(a)
                    detail?.load?.valueOrNull?.let { det ->
                        val detCard = det.card ?: detail?.card
                        if (detCard?.source == s.source && detCard.id == s.id) {
                            detail = detail?.copy(load = Load.Ready(det.copy(collected = a.collected, followed = a.followed)))
                        }
                    }
                    if (s.source == Mode.LIVE && action == InteractAction.FOLLOW) {
                        invalidateMode(Mode.LIVE)
                        if (mode == Mode.LIVE) loadChannels(Mode.LIVE)
                    }
                    if (s.source == Mode.XIMALAYA && action == InteractAction.COLLECT) {
                        invalidateMode(Mode.XIMALAYA)
                    }
                    if (s.source == Mode.DOUYIN && (action == InteractAction.FOLLOW || action == InteractAction.LIKE || action == InteractAction.COLLECT)) {
                        feeds.remove(feedKey(Mode.DOUYIN, "mine"))
                    }
                    if (s.source == Mode.YOUTUBE && action == InteractAction.COLLECT) {
                        feeds.remove(feedKey(Mode.YOUTUBE, "library"))
                    }
                    if (shown == null || settles && a.stateOf(action) != target) showToast(actionToast(s.source, action, a))
                }
                .onFailure { e ->
                    if (shown != null && stillShown()) playback.updateActions(current)
                    // 已点赞 → 点赞失败：, 已取消收藏 → 取消收藏失败：
                    showError(e, prefix = shown?.let { actionToast(s.source, action, it).removePrefix("已") + "失败：" }.orEmpty())
                }
        }
    }

    /** Whether [action] is on; null for an action that is not a toggle. */
    private fun PlayActions.stateOf(action: InteractAction): Boolean? = when (action) {
        InteractAction.LIKE -> liked
        InteractAction.COLLECT -> collected
        InteractAction.FOLLOW -> followed
        else -> null
    }

    /** These actions with [action] turned [on] and its count moved along; null for an action that is not a toggle. */
    private fun PlayActions.toggled(action: InteractAction, on: Boolean): PlayActions? {
        fun Long.moved(was: Boolean) = when {
            on == was -> this
            on -> this + 1
            else -> (this - 1).coerceAtLeast(0)
        }
        return when (action) {
            InteractAction.LIKE -> copy(liked = on, likeCount = likeCount.moved(liked))
            InteractAction.COLLECT -> copy(collected = on, favoriteCount = favoriteCount.moved(collected))
            InteractAction.FOLLOW -> copy(followed = on)
            else -> null
        }
    }

    internal fun authorIdOf(s: PlaySession): String =
        s.authorId.ifEmpty {
            playbackQueue?.current?.takeIf { it.id == s.id }?.creatorAuthorId
                ?: playOrigin?.takeIf { it.source == s.source && it.id == s.id }?.creatorAuthorId
                ?: ""
        }

    /** 收藏 on a player: YouTube picks 稍后观看 or a playlist (#758), every other mode toggles its collect. */
    fun collectFromPlayer() {
        if (playback.session?.source == Mode.YOUTUBE) openCollectFolders() else interact(InteractAction.COLLECT)
    }

    /** The 加入播放列表 picker for the playing YouTube video (#758); null while it is closed. */
    internal var collectFolderPicker by mutableStateOf<CollectFolderPicker?>(null)
        private set

    /** 收藏 on a YouTube video: a picker of 稍后观看 and the account's playlists, each saying whether it holds the video. */
    fun openCollectFolders() {
        val s = playback.session ?: return
        val c = client ?: return
        collectFolderPicker = CollectFolderPicker(s.source, s.id)
        if ((remote as? RemoteState.Modal)?.kind != ModalKind.COLLECT_FOLDERS) intent(UiIntent.OpenModal(ModalKind.COLLECT_FOLDERS))
        viewModelScope.launch {
            val loaded = runCatching { c.collectFolders(s.source, s.id) }.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) })
            updateCollectFolderPicker(s.id) { it.copy(folders = loaded) }
        }
    }

    /** Puts the video in [folder] or takes it out, at once on screen; a failure puts it back and says why. */
    fun toggleCollectFolder(folder: CollectFolder) {
        val p = collectFolderPicker ?: return
        val c = client ?: return
        if (folder.id in p.pending) return
        val on = !folder.contains
        updateCollectFolderPicker(p.videoId) { it.withFolder(folder.id, on).copy(pending = it.pending + folder.id) }
        viewModelScope.launch {
            runCatching { c.interact(InteractRequest(p.source, p.videoId, InteractAction.COLLECT, on, folderId = folder.id)) }
                .onSuccess { a ->
                    updateCollectFolderPicker(p.videoId) { it.copy(pending = it.pending - folder.id) }
                    // The player's 收藏 shows 稍后观看, as a plain collect does.
                    val s = playback.session
                    if (folder.id == WATCH_LATER_FOLDER && s?.source == p.source && s.id == p.videoId) playback.updateActions(s.actions.copy(collected = a.collected))
                    feeds.remove(feedKey(p.source, "library"))
                    showToast(if (on) "已加入「${folder.title}」" else "已从「${folder.title}」移除")
                }
                .onFailure { e ->
                    updateCollectFolderPicker(p.videoId) { it.withFolder(folder.id, !on).copy(pending = it.pending - folder.id) }
                    showError(e, prefix = if (on) "加入「${folder.title}」失败：" else "移出「${folder.title}」失败：")
                }
        }
    }

    /** Makes a playlist named [title] holding the video, and lists it checked. */
    fun createCollectFolder(title: String) {
        val p = collectFolderPicker ?: return
        val c = client ?: return
        val name = title.trim()
        if (name.isEmpty() || p.creating) return
        updateCollectFolderPicker(p.videoId) { it.copy(creating = true) }
        viewModelScope.launch {
            runCatching { c.createCollectFolder(p.source, CollectFolderCreate(name, id = p.videoId)) }
                .onSuccess { f ->
                    val made = f.copy(title = f.title.ifEmpty { name }, contains = true)
                    updateCollectFolderPicker(p.videoId) { picker ->
                        picker.copy(creating = false, folders = picker.folders.valueOrNull?.let { Load.Ready(it + made) } ?: picker.folders)
                    }
                    feeds.remove(feedKey(p.source, "library"))
                    showToast("已新建「${made.title}」并加入")
                }
                .onFailure { e ->
                    updateCollectFolderPicker(p.videoId) { it.copy(creating = false) }
                    showError(e, prefix = "新建播放列表失败：")
                }
        }
    }

    /** Applies [change] to the picker while it is still open on [videoId]. */
    private fun updateCollectFolderPicker(videoId: String, change: (CollectFolderPicker) -> CollectFolderPicker) {
        collectFolderPicker?.takeIf { it.videoId == videoId }?.let { collectFolderPicker = change(it) }
    }

    private fun actionToast(source: Mode, action: InteractAction, a: PlayActions) = when (action) {
        InteractAction.LIKE -> if (a.liked) "已点赞" else "已取消点赞"
        InteractAction.COLLECT -> if (source == Mode.XIMALAYA) {
            if (a.collected) "已订阅" else "已取消订阅"
        } else if (source == Mode.YOUTUBE) {
            if (a.collected) "已加入稍后观看" else "已从稍后观看移除"
        } else {
            if (a.collected) "已收藏" else "已取消收藏"
        }
        InteractAction.FOLLOW -> if (a.followed) "已关注" else "已取消关注"
        InteractAction.COIN -> "已投币"
        InteractAction.TRIPLE -> "三连成功"
        InteractAction.DISLIKE -> "已标记不感兴趣"
        InteractAction.BLOCK -> "将不再推荐这个频道"
    }

    // --- live ---

    internal fun liveRequestFor(card: MediaCard): PlayRequest {
        val preferred = livePreferredQualityBySource[card.source]
            ?: playback.request?.takeIf { playback.session?.isLive == true && it.source == card.source }?.quality
        return requestFor(card).copy(quality = preferred.orEmpty())
    }

    private fun resetLiveRecoveryState() {
        liveRecoveryRoomKey = ""
        liveAutoDowngradeCount = 0
        liveFreshReconnectAttempted = false
    }

    private fun ensureLiveRecoveryRoom(session: PlaySession) {
        val key = "${session.source.id}|${session.id}"
        if (liveRecoveryRoomKey != key) {
            liveRecoveryRoomKey = key
            liveAutoDowngradeCount = 0
            liveFreshReconnectAttempted = false
        }
    }

    internal fun onLivePlayerError(e: PlaybackException): Boolean {
        val s = playback.session ?: return false
        val r = playback.request ?: return false
        if (!s.isLive) return false
        ensureLiveRecoveryRoom(s)
        val next = nextLowerLiveQuality(s.qualities)
        if (next != null && liveAutoDowngradeCount < MAX_LIVE_AUTO_DOWNGRADES) {
            liveAutoDowngradeCount++
            showToast("直播流中断，已自动切换至${next.label}")
            playback.prepareSwitch(playOrigin)
            resolve(r.copy(quality = next.id), startAtSec = null)
            return true
        }
        if (!liveFreshReconnectAttempted) {
            liveFreshReconnectAttempted = true
            showToast("直播连接中断，正在自动重连…")
            playback.prepareSwitch(playOrigin)
            resolve(r, startAtSec = null)
            return true
        }
        return false
    }

    internal fun onLivePlayerStall(): Boolean {
        val s = playback.session ?: return false
        val r = playback.request ?: return false
        if (!s.isLive) return false
        ensureLiveRecoveryRoom(s)
        val next = nextLowerLiveQuality(s.qualities) ?: return false
        if (liveAutoDowngradeCount >= MAX_LIVE_AUTO_DOWNGRADES) return false
        liveAutoDowngradeCount++
        showToast("网络卡顿，已自动降低画质至${next.label}")
        resolve(r.copy(quality = next.id), startAtSec = null)
        return true
    }

    fun reconnectLive() {
        val r = playback.request ?: return
        resetLiveRecoveryState()
        playback.prepareSwitch(playOrigin)
        showToast("正在刷新重连直播…")
        resolve(r, startAtSec = null)
    }

    fun playLiveChannel(index: Int) {
        val l = liveList ?: return
        val card = l.flat.getOrNull(index) ?: return
        liveList = l.copy(index = index)
        playOrigin = card
        resetLiveRecoveryState()
        playback.resetLiveRecovery()
        resolve(liveRequestFor(card))
    }

    /** ↑↓, CH± or a swipe on live (#352): the channel's name shows at once, before its stream resolves. */
    private fun liveStep(delta: Int) {
        val l = liveList ?: return
        val i = l.step(delta) ?: return showToast("没有别的直播可以切换")
        val card = l.flat[i]
        showToast("${i + 1}/${l.flat.size}  " + listOf(card.author, card.title).filter { it.isNotEmpty() }.joinToString(" · "))
        playLiveChannel(i)
    }

    /** MyTV live channels become cards so every live source shares one player path. */
    fun playTvboxLive(groups: List<LiveGroup>, groupIndex: Int, channelIndex: Int) {
        val asCards = groups.map { g ->
            g.name to g.channels.map { ch ->
                // The channel id is a full MyTV id (`live:` prefix); the core resolves its URLs.
                MediaCard(source = Mode.TVBOX, id = ch.id, title = ch.name, cover = ch.logo, isLive = true)
            }
        }
        val flatIndex = asCards.take(groupIndex).sumOf { it.second.size } + channelIndex
        liveList = LiveList(asCards, flatIndex)
        restoreFocusKey = lastFocusKey
        playOrigin = asCards[groupIndex].second[channelIndex]
        play(requestFor(asCards[groupIndex].second[channelIndex]), live = true)
    }

    // ---------------------------------------------------------------- search

    /** Opens the top-left global search pane (unlocked, supports all-sources aggregation). */
    fun openGlobalSearch() {
        searchReturnPage = null
        searchReturnFocusKey = null
        if (search.lockedMode != null) {
            searchJob?.cancel()
            suggestJob?.cancel()
            search = search.copy(lockedMode = null, submission = null, suggest = SuggestResponse())
        }
        showPage(Page.SEARCH)
    }

    /** The touch dock's 搜索 tab: search as it was left (query and results kept), never locked to a mode. */
    fun openSearchTab() {
        searchReturnPage = null
        searchReturnFocusKey = null
        if (search.lockedMode != null) search = search.copy(lockedMode = null)
        showPage(Page.SEARCH)
    }

    /**
     * Opens search strictly locked to [targetMode] from the right-pane header or context menu (#469).
     * Pressing Back returns cleanly to [returnPage] instead of jumping to the left rail.
     */
    fun openModeSearch(
        targetMode: Mode = mode,
        returnPage: Page = if (page == Page.SEARCH) (searchReturnPage ?: Page.FEED) else page,
    ) {
        if (!modeSupportsSearch(targetMode, modeInfo(targetMode))) return
        if (remote !is RemoteState.Browse) {
            leaveOverlays()
        }
        searchJob?.cancel()
        suggestJob?.cancel()
        val restoreKey = if (returnPage == Page.FEED || returnPage == Page.HISTORY) {
            (focusedTarget as? FocusedTarget.Card)?.takeIf { it.fromPage == returnPage }?.focusKey ?: lastFocusKey
        } else {
            null
        }
        searchReturnPage = returnPage
        searchReturnFocusKey = restoreKey
        search = SearchUi(layout = search.layout, lockedMode = targetMode)
        focusedTarget = FocusedTarget.ContentOther
        restoreFocusKey = null
        page = Page.SEARCH
        if (remote != RemoteState.BrowseContent) {
            remote = RemoteState.BrowseContent
        }
        loadSuggest(immediate = true)
    }

    /** Exits locked single-mode search and returns focus to the browse pane it came from (#469). */
    fun exitModeSearch(): Boolean {
        if (page != Page.SEARCH || search.lockedMode == null) return false
        searchJob?.cancel()
        suggestJob?.cancel()
        val dest = searchReturnPage ?: Page.FEED
        val restore = searchReturnFocusKey
        searchReturnPage = null
        searchReturnFocusKey = null
        search = search.copy(lockedMode = null)
        page = dest
        restoreFocusKey = restore ?: FOCUS_FIRST
        _focus.tryEmit(Effect.FocusContent)
        return true
    }

    /** An on-screen key or a remote's number key: types it, or opens its T9 letter picker. */
    fun pressKey(key: String) = edit(search.press(key))
    fun pickLetter(char: String) = edit(search.pick(char))
    fun cancelPick() = edit(search.cancelPick())
    fun backspace() = edit(search.backspace())
    fun setSearchText(text: String) = edit(search.withText(text))
    fun clearInput() = setSearchText("")
    fun toggleKeyboard() = edit(search.toggleLayout())

    /** The search box has focus, so the keys a keyboard types go into it, not to T9 (#1203). */
    var searchFieldFocused = false

    private fun edit(next: SearchUi) {
        val typed = next.text != search.text
        if (!typed) {
            search = next
            return
        }
        searchJob?.cancel()
        search = next.copy(submission = null)
        loadSuggest()
    }

    private var suggestJob: Job? = null
    private var searchJob: Job? = null

    private fun loadSuggest(immediate: Boolean = false) {
        val c = client ?: return
        val q = search.text
        val targetMode = search.lockedMode ?: mode
        suggestJob?.cancel()
        suggestJob = viewModelScope.launch {
            if (!immediate) delay(250)
            runCatching { c.suggest(q, targetMode) }.onSuccess {
                ensureActive()
                if ((search.lockedMode ?: mode) == targetMode) {
                    search = search.withSuggest(it)
                }
            }
        }
    }

    fun submitSearch(query: String, allSources: Boolean = false) {
        val q = query.trim()
        if (q.isEmpty()) return
        val targetMode = search.lockedMode ?: if (allSources) null else mode
        runSearch(SearchSubmission(q, targetMode))
    }

    fun retrySearch() {
        search.submission?.let { runSearch(SearchSubmission(it.query, it.mode, filter = it.filter, offered = it.filterGroups)) }
    }

    /** Searches the same words again with [key]'s option [value] picked; "" is the group's default. */
    fun setSearchFilter(key: String, value: String) {
        val sub = search.submission ?: return
        if (sub.mode == null || (sub.filter[key] ?: "") == value) return
        runSearch(SearchSubmission(sub.query, sub.mode, filter = (sub.filter + (key to value)).filterValues { it.isNotEmpty() }, offered = sub.filterGroups))
    }

    private fun runSearch(submission: SearchSubmission) {
        val c = client ?: return
        val current = search.submission
        if (current?.load == Load.Loading && current.query == submission.query && current.mode == submission.mode && current.filter == submission.filter) return
        suggestJob?.cancel()
        searchJob?.cancel()
        search = search.copy(submission = submission)
        searchJob = viewModelScope.launch {
            val result = runCatching { c.search(submission.query, submission.mode, filter = submission.filter) }
            ensureActive()
            val load = result.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) })
            val recent = (listOf(submission.query) + search.suggest.recent).distinct().take(20)
            search = search.copy(submission = submission.copy(load = load), suggest = search.suggest.copy(recent = recent))
        }
    }

    /** Appends the next page for a search section using its [SearchSection.nextCursor]. */
    fun loadMoreSearch(section: SearchSection, retry: Boolean = false) {
        val c = client ?: return
        val sub = search.submission ?: return
        val ready = sub.load.valueOrNull ?: return
        val key = section.sectionKey
        val latest = ready.sections.firstOrNull { it.sectionKey == key } ?: return
        if (latest.nextCursor.isEmpty() || latest.nextCursor != section.nextCursor || key in sub.loadingMoreKeys) return
        if (latest.error.isNotEmpty() && !retry) return
        val owner = searchJob
        search = search.copy(submission = sub.copy(loadingMoreKeys = sub.loadingMoreKeys + key))
        val query = sub.query
        val mode = sub.mode
        val cursor = latest.nextCursor
        val filter = if (mode != null) sub.filter else emptyMap()
        viewModelScope.launch {
            val result = runCatching { c.search(query, latest.source, cursor, filter) }
            val curSub = search.submission ?: return@launch
            if (owner !== searchJob || curSub.query != query || curSub.mode != mode) return@launch
            val curReady = curSub.load.valueOrNull
            val nextKeys = curSub.loadingMoreKeys - key
            if (curReady == null) {
                search = search.copy(submission = curSub.copy(loadingMoreKeys = nextKeys))
                return@launch
            }
            val sections = result.getOrNull()?.sections.orEmpty()
            val nextSection = sections.firstOrNull { it.sectionKey == key }
                ?: sections.singleOrNull()?.takeIf { it.source == latest.source && (it.error.isNotEmpty() || latest.kind.isEmpty()) }
                ?: latest.copy(items = emptyList(), error = result.exceptionOrNull()?.let { errorOf(it).message } ?: "未收到下一页，请重试", errorCode = "")
            val merged = curReady.mergeSectionPage(key, nextSection)
            search = search.copy(submission = curSub.copy(load = Load.Ready(merged), loadingMoreKeys = nextKeys))
            val qKey = searchQueueFeedKey(query, key)
            playbackQueue?.let { q -> if (q.feedKey == qKey) playbackQueue = q.append(nextSection.items) }
        }
    }

    private fun loadMoreSearchByFeedKey(feedKey: String) {
        val sub = search.submission ?: return
        val ready = sub.load.valueOrNull ?: return
        val section = ready.sections.firstOrNull { searchQueueFeedKey(sub.query, it.sectionKey) == feedKey } ?: return
        loadMoreSearch(section)
    }

    private fun hasMoreSearchForFeedKey(feedKey: String): Boolean {
        val sub = search.submission ?: return false
        val ready = sub.load.valueOrNull ?: return false
        return ready.sections.firstOrNull { searchQueueFeedKey(sub.query, it.sectionKey) == feedKey }?.nextCursor?.isNotEmpty() == true
    }

    fun deleteRecent(query: String) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.deleteRecent(query) }.onSuccess { loadSuggest() }.onFailure(::showError)
        }
    }

    // ---------------------------------------------------------------- history

    private var historyJob: Job? = null

    fun refreshHistory() {
        val c = client ?: return
        historyJob?.cancel()
        historyJob = viewModelScope.launch {
            val result = runCatching { c.history() }
            ensureActive()
            result.onSuccess { historyModes = it.modes }
            history = result.fold({ Load.Ready(it.items) }, { Load.Failed(errorOf(it)) })
        }
        historyFilter?.let(::loadFilteredHistory)
    }

    private var filteredHistoryJob: Job? = null

    /** Shows [mode]'s records at once from [history], then all of them from the core; null shows every platform. */
    fun filterHistory(mode: Mode?) {
        historyFilter = mode
        filteredHistoryJob?.cancel()
        if (mode == null) return
        filteredHistory = history.valueOrNull?.let { all -> Load.Ready(all.filter { it.source == mode }) } ?: Load.Loading
        loadFilteredHistory(mode)
    }

    private fun loadFilteredHistory(mode: Mode) {
        val c = client ?: return
        filteredHistoryJob?.cancel()
        filteredHistoryJob = viewModelScope.launch {
            val result = runCatching { c.history(mode = mode) }
            ensureActive()
            filteredHistory = result.fold({ Load.Ready(it.items) }, { e -> filteredHistory.takeIf { it is Load.Ready } ?: Load.Failed(errorOf(e)) })
        }
    }

    /** Takes the records [gone] picks out of [history] and [filteredHistory] once the core has deleted them. */
    private fun dropHistory(gone: (MediaCard) -> Boolean) {
        history = history.valueOrNull?.let { list -> Load.Ready(list.filterNot(gone)) } ?: history
        filteredHistory = filteredHistory.valueOrNull?.let { list -> Load.Ready(list.filterNot(gone)) } ?: filteredHistory
    }

    private fun refreshHongguoHistory() {
        refreshHistory()
        if (page == Page.FEED && mode == Mode.HONGGUO && channelId == "track") {
            val key = feedKey(Mode.HONGGUO, "track")
            loadFeed(Mode.HONGGUO, "track", feeds[key]?.filter ?: emptyMap())
        }
    }

    /**
     * Pulls Hongguo cloud history into the local core store when signed in,
     * then refreshes unified history and the active 追剧 tab (#505 D-3 / D-4).
     */
    internal fun syncHongguoCloud(force: Boolean = false) {
        val c = client ?: return
        if (hongguoCloudSyncJob?.isActive == true) return
        val now = cloudSyncClockMs()
        if (!force && lastHongguoCloudSyncMs != Long.MIN_VALUE && now - lastHongguoCloudSyncMs < HONGGUO_CLOUD_SYNC_DEBOUNCE_MS) return
        lastHongguoCloudSyncMs = now
        hongguoCloudSyncJob = viewModelScope.launch {
            val status = runCatching { c.authStatus() }.getOrNull() ?: return@launch
            if (status.modes[Mode.HONGGUO.id]?.signedIn != true) return@launch
            val synced = runCatching { c.syncHongguo() }.isSuccess
            if (!synced) return@launch
            refreshHongguoHistory()
        }
    }

    fun deleteHongguoReservation(card: MediaCard) {
        if (!card.isHongguoReservation) return
        val c = client ?: return
        val online = card.hongguoReservationOnline
        val itemId = card.hongguoSubscribeItemId
        viewModelScope.launch {
            runCatching { c.deleteHongguoReservation(itemId = itemId, seriesId = card.id, online = online) }
                .onSuccess {
                    val key = feedKey(Mode.HONGGUO, "track")
                    feeds[key]?.let { st ->
                        val ready = st.load.valueOrNull
                        if (ready != null && st.filter["track"] == "reservations") {
                            feeds[key] = st.copy(
                                load = Load.Ready(
                                    ready.copy(
                                        items = ready.items.filterNot {
                                            it.id == card.id || it.hongguoSubscribeItemId == itemId
                                        },
                                    ),
                                ),
                            )
                        }
                    }
                    showToast(if (online) "已从「已上线」移除「${card.title}」" else "已取消预约「${card.title}」")
                }
                .onFailure(::showError)
        }
    }

    /** Whether [list] is the 稍后观看 shelf of YouTube's 媒体库. */
    internal fun isYouTubeWatchLater(list: List<MediaCard>): Boolean =
        feeds[feedKey(Mode.YOUTUBE, "library")]?.load?.valueOrNull?.shelves
            ?.any { it.id == YOUTUBE_WATCH_LATER && it.items === list } == true

    fun removeFromWatchLater(card: MediaCard) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.interact(InteractRequest(Mode.YOUTUBE, card.id, InteractAction.COLLECT, false, card.authorId)) }
                .onSuccess {
                    dropFromLibraryShelf(YOUTUBE_WATCH_LATER, card.id)
                    showToast("已从稍后观看移除「${card.title}」")
                }
                .onFailure(::showError)
        }
    }

    /** Takes [cardId] out of the YouTube 媒体库 shelf [shelfId] as shown. */
    private fun dropFromLibraryShelf(shelfId: String, cardId: String) {
        val key = feedKey(Mode.YOUTUBE, "library")
        val st = feeds[key] ?: return
        val page = st.load.valueOrNull ?: return
        val shelves = page.shelves.map { sh -> if (sh.id == shelfId) sh.copy(items = sh.items.filterNot { it.id == cardId }) else sh }
        feeds[key] = st.copy(load = Load.Ready(page.copy(shelves = shelves)))
    }

    /** Whether [list] is the 观看记录 shelf of YouTube's 媒体库. */
    internal fun isYouTubeHistory(list: List<MediaCard>): Boolean =
        feeds[feedKey(Mode.YOUTUBE, "library")]?.load?.valueOrNull?.shelves
            ?.any { it.id == YOUTUBE_HISTORY && it.items === list } == true

    /**
     * 删除这条记录 in YouTube's 观看记录 (#758): Core takes it out of the account's history by its card's
     * token, and out of this device's records.
     */
    fun removeYouTubeHistory(card: MediaCard) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.deleteHistory(Mode.YOUTUBE, card.id) }
                .onSuccess {
                    dropFromLibraryShelf(YOUTUBE_HISTORY, card.id)
                    dropHistory { it.source == Mode.YOUTUBE && it.id == card.id }
                    showToast("已从观看记录中删除「${card.title}」")
                }
                .onFailure(::showError)
        }
    }

    /** 清空观看记录 (#758): every YouTube record on this device; the account's own history is YouTube's to keep. */
    fun clearYouTubeHistory() {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.clearHistory(Mode.YOUTUBE) }
                .onSuccess {
                    dropHistory { it.source == Mode.YOUTUBE }
                    showToast("已清空本机的 YouTube 观看记录")
                }
                .onFailure(::showError)
        }
    }

    /**
     * Whether a YouTube card in [feedKey] is a recommendation, which 不感兴趣 and 不看此频道 apply to: Core
     * leaves them out of 首页 and the topic tabs, not 订阅 or 媒体库 (#758).
     */
    internal fun canHideYouTube(card: MediaCard, feedKey: String?): Boolean =
        card.source == Mode.YOUTUBE && !card.isLive && feedKey != null && feedKey.startsWith("${Mode.YOUTUBE.id}/") &&
            feedKey.substringAfter('/') !in setOf("library", YOUTUBE_SUBS)

    /**
     * 不感兴趣 ([channel] false) or 不看此频道 on a YouTube recommendation (#758): the video, or every video of
     * its channel, leaves the recommendations shown at once, and comes back if Core refuses.
     */
    fun hideYouTube(card: MediaCard, channel: Boolean) {
        val c = client ?: return
        if (channel && card.authorId.isEmpty()) return
        val gone: (MediaCard) -> Boolean = if (channel) { it -> it.authorId == card.authorId } else { it -> it.id == card.id }
        val removed = mutableMapOf<String, Pair<FeedState, FeedState>>()
        for ((key, state) in feeds.toList()) {
            if (!canHideYouTube(card, key)) continue
            val page = state.load.valueOrNull ?: continue
            val items = page.items.filterNot { it.source == Mode.YOUTUBE && gone(it) }
            if (items.size == page.items.size) continue
            val updated = state.copy(load = Load.Ready(page.copy(items = items)))
            removed[key] = state to updated
            feeds[key] = updated
        }
        val what = if (channel) "不看此频道" else "不感兴趣"
        showToast(if (channel) "将不再推荐「${card.author.ifBlank { "这个频道" }}」的视频" else "已减少此类推荐")
        viewModelScope.launch {
            val action = if (channel) InteractAction.BLOCK else InteractAction.DISLIKE
            runCatching { c.interact(InteractRequest(Mode.YOUTUBE, card.id, action, true, card.authorId)) }.onFailure { e ->
                removed.forEach { (key, states) -> if (feeds[key] === states.second) feeds[key] = states.first }
                showError(e, prefix = "${what}失败：")
            }
        }
    }

    fun deleteHistory(card: MediaCard) = deleteHistory(listOf(card))

    /**
     * Deletes [cards]' records one by one, stopping at the first failure; those deleted leave 继续观看
     * either way, and [done] runs when all are.
     */
    private fun deleteHistory(cards: List<MediaCard>, done: () -> Unit = {}) {
        val c = client ?: return
        viewModelScope.launch {
            val deleted = mutableListOf<MediaCard>()
            val failure = cards.firstNotNullOfOrNull { card ->
                runCatching { c.deleteHistory(card.source, card.id) }
                    .onSuccess { deleted += card }
                    .exceptionOrNull()
            }
            val gone = deleted.mapTo(HashSet(), ::historyPickKey)
            dropHistory { historyPickKey(it) in gone }
            historyPicks = historyPicks?.minus(gone)
            val hongguo = deleted.filter { it.source == Mode.HONGGUO }.mapTo(HashSet()) { it.id }
            if (hongguo.isNotEmpty()) {
                val key = feedKey(Mode.HONGGUO, "track")
                feeds[key]?.let { st ->
                    val ready = st.load.valueOrNull
                    if (ready != null && st.filter["track"] == "recent") {
                        feeds[key] = st.copy(
                            load = Load.Ready(ready.copy(items = ready.items.filterNot { it.id in hongguo })),
                        )
                    }
                }
            }
            if (failure != null) return@launch showError(failure)
            showToast(if (deleted.size == 1) "已删除「${deleted[0].title}」的观看记录" else "已删除 ${deleted.size} 条观看记录")
            done()
        }
    }

    /**
     * 继续观看's 批量删除 (#887): the records picked, by [historyPickKey], or null outside it.
     * OK on a card picks or unpicks it there; Back leaves it.
     */
    var historyPicks by mutableStateOf<Set<String>?>(null)
        private set

    internal fun historyPickKey(card: MediaCard) = "${card.source.id}:${card.id}"

    fun startHistoryPicks(first: MediaCard? = null) {
        historyPicks = setOfNotNull(first?.let(::historyPickKey))
    }

    /**
     * Leaves 批量删除 with focus on the card last focused, the first after a delete moved them:
     * the pick buttons that may hold it leave with the mode, and the rail would take it.
     */
    fun endHistoryPicks(afterDelete: Boolean = false) {
        if (historyPicks == null) return
        historyPicks = null
        val last = (focusedTarget as? FocusedTarget.Card)?.takeIf { it.fromPage == Page.HISTORY && !afterDelete }
        restoreFocusKey = last?.focusKey ?: FOCUS_FIRST
    }

    fun toggleHistoryPick(card: MediaCard) {
        val picks = historyPicks ?: return
        val key = historyPickKey(card)
        historyPicks = if (key in picks) picks - key else picks + key
    }

    /** Picks every record shown, or none when all are picked already. */
    fun toggleAllHistoryPicks() {
        val picks = historyPicks ?: return
        val all = history.valueOrNull.orEmpty().mapTo(LinkedHashSet(), ::historyPickKey)
        historyPicks = if (picks.containsAll(all)) emptySet() else all
    }

    fun deletePickedHistory() {
        val picks = historyPicks ?: return
        val cards = history.valueOrNull.orEmpty().filter { historyPickKey(it) in picks }.distinctBy(::historyPickKey)
        if (cards.isEmpty()) return showToast("请先选择要删除的记录")
        deleteHistory(cards) { endHistoryPicks(afterDelete = true) }
    }

    // ---------------------------------------------------------------- app update (#304)

    var update by mutableStateOf<UpdateUi>(UpdateUi.Idle)
        private set
    private var updateJob: Job? = null
    private var updateCheckedAtMs: Long = 0L

    fun checkUpdate() {
        val c = client ?: return
        if (update is UpdateUi.Checking || update is UpdateUi.Downloading || (update as? UpdateUi.Ready)?.installing == true) return
        update = UpdateUi.Checking
        updateJob?.cancel()
        updateJob = viewModelScope.launch {
            val res = runCatching { c.checkUpdate(listOfNotNull(runningAbi(getApplication()))) }
                .onFailure { if (it is CancellationException) throw it }
            ensureActive()
            if (res.isSuccess) updateCheckedAtMs = System.currentTimeMillis()
            update = res.fold(::checked) { UpdateUi.Failed("检查失败：" + errorOf(it).message) }
        }
    }

    /** Re-checks for the newest release before downloading so updates jump straight to latest. */
    fun downloadUpdate() {
        val c = client ?: return
        val prev = update.release ?: return
        if (update is UpdateUi.Downloading) return
        update = UpdateUi.Downloading(prev, 0, 0)
        updateJob?.cancel()
        updateJob = viewModelScope.launch {
            // A re-check that fails leaves the release already found: the core still holds its
            // SHA-256, and a flaky check no longer turns 发现新版本 into 检查失败 (#945).
            val latest = runCatching { c.checkUpdate(listOfNotNull(runningAbi(getApplication()))) }
                .onFailure { if (it is CancellationException) throw it }
                .getOrNull()
            ensureActive()
            val u = if (latest == null) {
                prev
            } else {
                updateCheckedAtMs = System.currentTimeMillis()
                val refreshed = checked(latest)
                if (refreshed !is UpdateUi.Found) {
                    update = refreshed
                    return@launch
                }
                refreshed.update
            }
            update = UpdateUi.Downloading(u, 0, 0)
            var d = runCatching { c.startUpdateDownload(u.asset) }
                .getOrElse {
                    if (it is CancellationException) throw it
                    ensureActive()
                    update = UpdateUi.Failed("下载失败：" + errorOf(it).message, u)
                    return@launch
                }
            while (true) {
                ensureActive()
                update = downloadStep(u, d)
                if (d.state != "downloading") break
                delay(500)
                d = runCatching { c.updateDownload() }
                    .getOrElse {
                        if (it is CancellationException) throw it
                        ensureActive()
                        update = UpdateUi.Failed("下载失败：" + errorOf(it).message, u)
                        return@launch
                    }
            }
            ensureActive()
            installUpdate()
        }
    }

    fun cancelUpdate() {
        val c = client ?: return
        val u = update.release ?: return
        updateJob?.cancel()
        update = UpdateUi.Found(u)
        viewModelScope.launch { runCatching { c.cancelUpdateDownload() } }
    }

    /** Opens the system installer on the checked APK, or asks for the permission Android 8 wants first. */
    fun installUpdate(force: Boolean = false) {
        val r = update as? UpdateUi.Ready ?: return
        if (r.installing) return
        val app = getApplication<Application>()
        val allowed = ApkInstall.allowed(app)
        if (!force && !allowed && !r.permissionAttempted) {
            update = r.copy(needsPermission = true, installing = false)
            return
        }
        update = r.copy(needsPermission = !allowed, installing = true)
        updateJob?.cancel()
        updateJob = viewModelScope.launch {
            val result = runCatching { withContext(Dispatchers.IO) { ApkInstall.start(app, File(r.path)) } }
                .getOrElse { t ->
                    if (t is CancellationException) throw t
                    ApkInstallResult.Failed(t.message ?: "启动安装失败")
                }
            val cur = update as? UpdateUi.Ready ?: return@launch
            update = when (result) {
                ApkInstallResult.SessionCommitted -> cur
                ApkInstallResult.StartedFallback -> cur.copy(installing = false)
                is ApkInstallResult.Failed -> UpdateUi.Failed(result.message, cur.update)
            }
        }
    }

    private fun onInstallEvent(event: ApkInstallEvent) {
        val (next, notice) = applyInstallEvent(update, event)
        update = next
        if (notice != null) showToast(notice)
    }

    fun allowInstalls() {
        val ready = update as? UpdateUi.Ready
        if (ApkInstall.openPermissionSettings(getApplication())) {
            if (ready != null) update = ready.copy(permissionAttempted = true)
            return
        }
        if (ready != null) {
            update = ready.copy(permissionAttempted = true)
            showToast("打不开系统权限页，正在尝试直接调用安装器…")
            installUpdate(force = true)
        } else {
            showToast("请在系统设置 › 安全里允许 MyDouyin 安装未知应用")
        }
    }

    /** Back from background or system install-permission page (#505 D-3). */
    fun onResumed() {
        (update as? UpdateUi.Ready)?.let { r ->
            when {
                r.needsPermission && ApkInstall.allowed(getApplication()) -> installUpdate()
                r.installing && updateJob?.isActive != true -> update = r.copy(installing = false)
            }
        }
        syncHongguoCloud(force = false)
    }

    // ---------------------------------------------------------------- settings & accounts

    fun saveProxyUrl(raw: String) {
        val trimmed = raw.trim()
        val c = client ?: return
        updateSettings { it.copy(proxyUrl = trimmed) }
        viewModelScope.launch {
            runCatching { c.reportProxy(trimmed) }
                .onSuccess {
                    showToast(if (trimmed.isEmpty()) "已清除代理，恢复跟随系统" else "代理已保存：$trimmed")
                }
                .onFailure(::showError)
        }
    }

    fun updateSettings(transform: (TvSettings) -> TvSettings) = saveSettings(transform) {}

    /** [then] runs once the core has the new settings. */
    private fun saveSettings(transform: (TvSettings) -> TvSettings, then: () -> Unit) {
        val c = client ?: return
        val prev = settings
        val next = transform(prev)
        settings = next
        viewModelScope.launch {
            runCatching { c.saveSettings(next) }
                .onSuccess { applySavedSettings(prev, it); then() }
                .onFailure {
                    if (settings == next) settings = prev
                    showError(it)
                }
        }
    }

    /** One tap from a type-3 error to the device's own DEX engine, then [retry] what failed (#747). */
    fun enableLocalT3(retry: () -> Unit) = saveSettings({ it.copy(tvboxLocalT3 = true) }, retry)

    private fun applySavedSettings(prev: TvSettings, saved: TvSettings) {
        settings = saved
        if (prev.incognito != saved.incognito) refreshHongguoHistory()
        // The next video was resolved at the quality the core preferred then (#835).
        if (prev.preferredQuality != saved.preferredQuality || prev.douyinLiveQuality != saved.douyinLiveQuality) {
            clearPrefetched()
            if (inShortFeed && !playback.switching) prefetchNext()
        }
        if (prev.tvboxLocalT3 != saved.tvboxLocalT3) {
            bridge?.setLocalT3(saved.tvboxLocalT3)
            invalidateMode(Mode.TVBOX)
            refreshSources()
        }
        if (prev.hiddenDouyinPickTabs != saved.hiddenDouyinPickTabs) {
            val old = feeds.remove(feedKey(Mode.DOUYIN, "picks"))
            if (mode == Mode.DOUYIN && channelId == "picks" && "picks" !in saved.hiddenDouyinChannels) {
                loadFeed(Mode.DOUYIN, "picks", old?.filter.orEmpty())
            }
        }
        // The core's tabs follow 显示网盘页; reloading moves off 网盘 just hidden, to 发现 (#1152).
        if (prev.hideTvboxDisk != saved.hideTvboxDisk && mode == Mode.TVBOX) loadChannels(Mode.TVBOX)
        if (prev.hiddenDouyinChannels != saved.hiddenDouyinChannels) {
            saved.hiddenDouyinChannels.forEach { feeds.remove(feedKey(Mode.DOUYIN, it)) }
            // Reloading moves off a tab just hidden, to the first one shown.
            if (mode == Mode.DOUYIN) loadChannels(Mode.DOUYIN)
        }
    }

    /** 抖音私信, null while closed (#703). */
    var dm by mutableStateOf<DmUi?>(null)
        private set
    private var dmInboxJob: Job? = null
    private var dmThreadJob: Job? = null

    fun openDms() {
        dm = DmUi()
        loadDmInbox(refresh = false)
    }

    fun refreshDms() = loadDmInbox(refresh = true)

    fun closeDms() {
        dmInboxJob?.cancel()
        dmThreadJob?.cancel()
        dm = null
    }

    /** Reads the inbox; a failed refresh keeps the list on screen and says why. */
    private fun loadDmInbox(refresh: Boolean) {
        val c = client ?: return
        dm = dm?.copy(refreshing = refresh) ?: return
        dmInboxJob?.cancel()
        dmInboxJob = viewModelScope.launch {
            val r = runCatching { c.dmInbox(refresh) }
            val cur = dm ?: return@launch
            val shown = cur.inbox as? Load.Ready
            dm = cur.copy(
                inbox = r.fold({ Load.Ready(it.conversations) }, { shown ?: Load.Failed(errorOf(it)) }),
                refreshing = false,
            )
            if (shown != null) r.exceptionOrNull()?.let(::showError)
        }
    }

    fun openDmThread(conversation: DmConversation) {
        val cur = dm ?: return
        val inbox = (cur.inbox as? Load.Ready)?.let { ready ->
            Load.Ready(ready.value.map { if (it.id == conversation.id) it.copy(unread = 0) else it })
        } ?: cur.inbox
        dm = cur.copy(inbox = inbox, thread = DmThreadUi(conversation))
        loadDmThread(refresh = false)
    }

    /** Opens a video shared or sent inside Douyin 私信 (#1324), detaching any background embedded feed first. */
    fun openDmVideo(card: MediaCard, list: List<MediaCard> = listOf(card)) {
        val normalized = if (card.source.id.isBlank()) card.copy(source = Mode.DOUYIN) else card
        val queue = list.map { if (it.source.id.isBlank()) it.copy(source = Mode.DOUYIN) else it }.ifEmpty { listOf(normalized) }
        if (embeddedFeedKey != null && remote is RemoteState.Browse) {
            resolveJob?.cancel()
            clearPrefetched()
            playback.close()
        }
        openCard(normalized, queue)
    }

    fun refreshDmThread() = loadDmThread(refresh = true)

    /** Back to the inbox, which reads what the conversation left (core keeps the last read for a while). */
    fun closeDmThread() {
        dmThreadJob?.cancel()
        dm = dm?.copy(thread = null) ?: return
        loadDmInbox(refresh = false)
    }

    private fun loadDmThread(refresh: Boolean) {
        val c = client ?: return
        val t = dm?.thread ?: return
        dm = dm?.copy(thread = t.copy(refreshing = refresh))
        dmThreadJob?.cancel()
        dmThreadJob = viewModelScope.launch {
            val r = runCatching { c.dmThread(t.conversation.id, refresh) }
            val cur = dm ?: return@launch
            val th = cur.thread?.takeIf { it.conversation.id == t.conversation.id } ?: return@launch
            val shown = th.load as? Load.Ready
            dm = cur.copy(
                thread = th.copy(
                    load = r.fold({ Load.Ready(it) }, { shown ?: Load.Failed(errorOf(it)) }),
                    refreshing = false,
                ),
            )
            if (shown != null) r.exceptionOrNull()?.let(::showError)
        }
    }

    /** 抖音's tabs, hidden ones too, for 设置 to show or hide (#753). */
    var douyinChannelCatalog by mutableStateOf<List<ChannelTab>>(emptyList())
        private set

    fun loadDouyinChannelCatalog() {
        val c = client ?: return
        if (douyinChannelCatalog.isNotEmpty()) return
        viewModelScope.launch {
            runCatching { c.allChannels(Mode.DOUYIN) }.onSuccess { douyinChannelCatalog = it }
        }
    }

    fun toggleDouyinChannel(id: String) {
        val next = toggleHiddenChannel(settings.hiddenDouyinChannels, douyinChannelCatalog.map { it.id }, id)
        if (next == null) {
            showToast("至少保留一个抖音栏目", ToastLevel.WARN)
            return
        }
        updateSettings { it.copy(hiddenDouyinChannels = next) }
    }

    fun toggleDouyinPickTab(id: Int) {
        val next = toggleHiddenChannel(settings.hiddenDouyinPickTabs, settings.douyinPickTabs.map { it.pickId }, id)
        if (next == null) {
            showToast(getApplication<Application>().getString(R.string.pick_tabs_last), ToastLevel.WARN)
            return
        }
        updateSettings { it.copy(hiddenDouyinPickTabs = next) }
    }

    fun toggleModeVisibility(target: Mode) {
        val update = toggleModeVisibility(settings, mode, target, modes)
        if (update.blockedLastVisible) {
            showToast("至少保留一个启用的平台", ToastLevel.WARN)
            return
        }
        updateSettings { update.settings }
        update.fallbackActiveMode?.let(::switchActiveModeInBackground)
    }

    private suspend fun refreshAuth() {
        val c = client ?: return
        runCatching { c.authStatus() }.onSuccess { auth = it }
    }

    fun isSignedIn(m: Mode = mode): Boolean = auth.modes[m.id]?.signedIn ?: modeInfo(m).signedIn

    fun accountName(m: Mode = mode): String = auth.modes[m.id]?.account.orEmpty()

    fun startLogin(m: Mode = mode, preferWeb: Boolean = false, searchQuery: String? = null) {
        val c = client ?: return
        if (webLogin?.importing == true) return
        val site = if (preferWeb) WebLoginSite.forMode(m) else null
        if (site != null) {
            closeLogin()
            webLogin = WebLoginUi(site, searchQuery = searchQuery)
            return
        }
        if (!modeSupportsQrLogin(m, modeInfo(m))) {
            closeWebLogin()
            closeLogin()
            openPhoneRemote(m)
            return
        }

        val adding = addingAccount.takeIf { it == m } // a retried QR code still adds an account
        closeWebLogin()
        closeLogin()
        addingAccount = adding
        login = LoginUi(m)
        intent(UiIntent.OpenModal(ModalKind.LOGIN))
        loginJob = viewModelScope.launch {
            val start = runCatching { c.qrStart(m) }.getOrElse {
                if (it is CancellationException) throw it
                login = login?.copy(start = Load.Failed(errorOf(it)))
                return@launch
            }
            var code = start
            val hasCode = code.qrUrl.isNotEmpty() || code.verificationUrl.isNotEmpty()
            login = login?.copy(
                start = Load.Ready(code),
                message = if (hasCode) "等待扫码…" else "正在获取二维码…",
            )
            val deadline = SystemClock.uptimeMillis() + start.expiresInSec * 1000L
            var interval = start.pollIntervalSec.coerceAtLeast(2) * 1_000L
            var consecutiveErrors = 0
            while (SystemClock.uptimeMillis() < deadline) {
                delay(interval)
                if (SystemClock.uptimeMillis() >= deadline) break
                val poll = runCatching { c.qrPoll(m, start.sessionId) }.getOrElse {
                    if (it is CancellationException) throw it
                    consecutiveErrors++
                    val errMsg = errorOf(it).message
                    if (consecutiveErrors >= 3) {
                        login = login?.copy(message = "二维码获取失败：$errMsg", retry = true)
                        return@launch
                    }
                    login = login?.copy(message = "获取二维码重试中（$consecutiveErrors/3）：$errMsg")
                    continue
                }
                consecutiveErrors = 0
                if (poll.slowDown) interval += 5_000
                if (poll.qrUrl.isNotEmpty()) code = code.copy(qrUrl = poll.qrUrl)
                val readyCode = code.qrUrl.isNotEmpty() || code.verificationUrl.isNotEmpty()
                val label = poll.message.ifEmpty {
                    if (!readyCode && poll.status == "waiting") "正在获取二维码…" else pollLabel(poll.status)
                }
                login = login?.copy(start = Load.Ready(code), message = label, retry = poll.dead)
                if (poll.done) {
                    showToast("${modeInfo(m).label} 登录成功 ${poll.account}")
                    refreshAuth()
                    loadModes()
                    invalidateMode(m)
                    val backToAccounts = addingAccount == m
                    closeLogin()
                    if (backToAccounts) openAccount(m)
                    return@launch
                }
                if (poll.dead) return@launch
            }
            login = login?.copy(message = "二维码已过期", retry = true)
        }
    }

    private fun pollLabel(status: String) = when (status) {
        "scanned" -> "已扫码，请在手机上确认"
        "waiting" -> "等待扫码…"
        else -> status
    }

    fun closeLogin() {
        loginJob?.cancel()
        login = null
        addingAccount = null
        if ((remote as? RemoteState.Modal)?.kind == ModalKind.LOGIN) intent(UiIntent.CloseModal)
    }

    internal fun closeWebLogin() {
        if (webLogin?.importing != true) webLogin = null
    }

    internal fun prepareDouyinLogin(view: android.webkit.WebView) = bridge?.prepareDouyinLogin(view)

    /** The verification shown over the app, or null. */
    internal var verification by mutableStateOf<VerificationUi?>(null)
        private set

    /** Shows [challenge] for the user to pass on this device, then runs [retry] (#761). */
    fun startVerification(m: Mode, challenge: VerifyChallenge, retry: () -> Unit) {
        verification = VerificationUi(m, challenge, retry)
    }

    private fun startVerificationWithDismiss(
        m: Mode,
        challenge: VerifyChallenge,
        onDismiss: () -> Unit,
        retry: () -> Unit,
    ) {
        verification = VerificationUi(m, challenge, retry, onDismiss = onDismiss)
    }

    fun closeVerification() {
        val v = verification
        verification = null
        v?.onDismiss?.invoke()
    }

    /** The page answered the held-back read: the core keeps the page's cookies and reads through it, then [VerificationUi.retry]. */
    internal fun verificationPassed() {
        val v = verification?.takeIf { !it.passing } ?: return
        val c = client ?: return
        verification = v.copy(passing = true)
        // The hidden page still holds the captcha of the read it was refused: the retry reads through a fresh one.
        if (v.mode == Mode.DOUYIN) bridge?.reloadDouyinPage()
        viewModelScope.launch {
            runCatching { c.verified(v.mode) }.onFailure {
                if (it is CancellationException) throw it
                showError(it)
            }
            if (verification?.challenge == v.challenge) verification = null
            v.retry()
        }
    }

    internal fun finishWebLogin(cookieHeader: String?, onImported: () -> Unit = {}) {
        val current = webLogin ?: return
        val c = client ?: return
        if (current.importing) return
        val cookies = current.site.cookiesForImport(cookieHeader)
        if (cookies == null) {
            webLogin = current.copy(error = "尚未检测到登录。请先在网页中完成登录和验证。")
            return
        }

        val m = current.site.mode
        webLogin = current.copy(importing = true, error = "")
        viewModelScope.launch {
            val result = runCatching { c.importAuth(m, cookies) }.getOrElse {
                if (it is CancellationException) throw it
                webLogin = current.copy(error = "无法导入登录状态，请确认已在网页中登录后重试。")
                return@launch
            }
            if (!result.signedIn) {
                webLogin = current.copy(error = "登录状态未生效，请在网页中重新登录。")
                return@launch
            }

            onImported()
            webLogin = null
            auth = auth.copy(modes = auth.modes + (m.id to result))
            modes = modes.map { if (it.id == m) it.copy(signedIn = true, needsLogin = false) else it }
            refreshAuth()
            loadModes()
            invalidateMode(m)
            if (current.searchQuery != null) retrySearch()
        }
    }

    var accountMode by mutableStateOf(Mode.YOUTUBE)
        private set

    /** The logins [accountMode] keeps, when it keeps several (`AuthModeStatus.multiAccount`). */
    var savedAccounts by mutableStateOf<List<SavedAccount>>(emptyList())
        private set

    fun openAccount(m: Mode) {
        accountMode = m
        savedAccounts = emptyList()
        intent(UiIntent.OpenModal(ModalKind.LOGOUT))
        val c = client ?: return
        if (auth.modes[m.id]?.multiAccount != true) return
        viewModelScope.launch {
            runCatching { c.accounts(m) }.onSuccess { if (accountMode == m) savedAccounts = it }.onFailure(::showError)
        }
    }

    /** Makes a saved login the mode's session; the AuthUpdated event that follows reloads its feeds. */
    fun switchAccount(m: Mode, account: SavedAccount) {
        changeAccount(m, "已切换至账号「${account.name}」") { it.switchAccount(m, account.id) }
    }

    /** The mode whose QR login [addAccount] started: its accounts show again once it signs in, the new one among them. */
    private var addingAccount: Mode? = null

    /**
     * Signs another account in beside those kept. Douyin's WebViews forget the login in use first, or its web
     * login would just show that account again; the core keeps it in the list, one tap away (#787).
     */
    fun addAccount(m: Mode, preferWeb: Boolean) {
        if (m == Mode.DOUYIN) bridge?.forgetDouyinWebLogin()
        startLogin(m, preferWeb = preferWeb)
        if (login?.mode == m) addingAccount = m
    }

    fun removeAccount(m: Mode, account: SavedAccount) {
        changeAccount(m, "已移除账号「${account.name}」") { it.removeAccount(m, account.id) }
    }

    private fun changeAccount(m: Mode, done: String, change: suspend (CoreClient) -> List<SavedAccount>) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { change(c) }.onSuccess { left ->
                savedAccounts = left
                if (left.isEmpty() && (remote as? RemoteState.Modal)?.kind == ModalKind.LOGOUT) closeModal()
                showToast(done)
                refreshAuth()
                loadModes()
                invalidateMode(m)
            }.onFailure(::showError)
        }
    }

    fun logout(m: Mode) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.logout(m) }.onSuccess {
                if (m == Mode.DOUYIN) bridge?.discardDouyinLogin()
                if ((remote as? RemoteState.Modal)?.kind == ModalKind.LOGOUT) closeModal()
                showToast("已退出 ${m.fallbackLabel}")
                refreshAuth()
                loadModes()
                invalidateMode(m)
            }.onFailure(::showError)
        }
    }

    var phoneRemoteLoginMode by mutableStateOf<Mode?>(null)
        private set

    fun openPhoneRemote(loginMode: Mode? = null) {
        phoneRemoteLoginMode = loginMode
        intent(UiIntent.OpenModal(ModalKind.PHONE_REMOTE))
        refreshRemoteUrl()
    }

    /** The core finds the TV's LAN address again: Wi-Fi may have come up or changed since it started (#306). */
    fun refreshRemoteUrl() {
        val c = client ?: return
        viewModelScope.launch { runCatching { c.health() }.onSuccess { if (it.remoteWebUrl.isNotEmpty()) remoteWebUrl = it.remoteWebUrl } }
    }
    fun closeModal() {
        phoneRemoteLoginMode = null
        dynamicPost = null
        collectFolderPicker = null
        intent(UiIntent.CloseModal)
    }

    // ---------------------------------------------------------------- companion

    internal suspend fun refreshCompanion() {
        val c = client ?: return
        runCatching { c.companionStatus() }.onSuccess { companion = it }
    }

    /** mDNS needs a multicast lock on Android, held only while the core searches. */
    fun discoverCompanions() {
        val c = client ?: return
        peers = Load.Loading
        viewModelScope.launch {
            val appContext = getApplication<Application>().applicationContext
            val wifi = appContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
            val lock = runCatching { wifi?.createMulticastLock("mydouyin-companion")?.apply { setReferenceCounted(false); acquire() } }.getOrNull()
            try {
                peers = runCatching { c.discoverCompanions() }.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) })
            } finally {
                runCatching { lock?.release() }
            }
        }
    }

    fun beginPairing(peer: CompanionPeer) {
        companionManualOpen = false
        pairing = PairUi(peer)
    }
    fun cancelPairing() { pairing = null }
    fun toggleCompanionManual() { companionManualOpen = !companionManualOpen }
    fun closeCompanionManual() { companionManualOpen = false }

    fun pairDigit(d: String) {
        val p = pairing ?: return
        if (p.busy) return
        val code = when (d) {
            "删除" -> p.code.dropLast(1)
            else -> (p.code + d).take(6)
        }
        pairing = p.copy(code = code, error = "")
        if (code.length == 6) submitPairing()
    }

    private fun submitPairing() {
        val p = pairing ?: return
        val c = client ?: return
        pairing = p.copy(busy = true)
        viewModelScope.launch {
            runCatching { c.pair(PairRequest(p.peer.host, p.peer.port, p.code)) }
                .onSuccess { r ->
                    if (r.paired) {
                        pairing = null
                        showToast("已与「${r.peerName}」配对，正在同步…")
                        runCatching { c.companionSync() }
                        refreshCompanion()
                        refreshAuth()
                        loadModes()
                        invalidateAllModes()
                        refreshSources()
                        val prevSettings = settings
                        runCatching { c.settings() }.onSuccess { applySavedSettings(prevSettings, it) }
                    } else {
                        pairing = p.copy(code = "", busy = false, error = "配对码不对，请看电脑上的 6 位数字")
                    }
                }
                .onFailure { pairing = p.copy(code = "", busy = false, error = errorOf(it).message) }
        }
    }

    fun syncCompanion() {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.companionSync() }.onSuccess {
                showToast("已同步桌面配置、登录与观看记录")
                refreshCompanion()
                refreshAuth()
                loadModes()
                invalidateAllModes()
                refreshSources()
                val prevSettings = settings
                runCatching { c.settings() }.onSuccess { applySavedSettings(prevSettings, it) }
            }.onFailure(::showError)
        }
    }

    var webdav by mutableStateOf(WebDavView())
        private set

    /** The WebDAV action running: "test", "upload" or "restore"; "" for none. */
    var webdavBusy by mutableStateOf("")
        private set

    fun loadWebDav() {
        val c = client ?: return
        viewModelScope.launch { runCatching { c.webdav() }.onSuccess { webdav = it } }
    }

    /** Saves [patch], then runs [action] on the WebDAV folder (#779). */
    fun runWebDav(action: String, patch: WebDavPatch) {
        val c = client ?: return
        if (webdavBusy.isNotEmpty()) return
        webdavBusy = action
        viewModelScope.launch {
            runCatching {
                webdav = c.saveWebDav(patch)
                when (action) {
                    "test" -> c.webdavTest().let { "WebDAV 连接正常" }
                    "upload" -> webdavUploadedMessage(c.webdavUpload())
                    else -> {
                        val res = c.webdavRestore()
                        refreshAuth()
                        loadModes()
                        invalidateAllModes()
                        if (res.tvboxSubscriptions > 0) refreshSources()
                        webdavRestoredMessage(res)
                    }
                }
            }.onSuccess { showToast(it) }.onFailure(::showError)
            webdavBusy = ""
        }
    }

    fun activateCompanion(peerId: String, fallbackName: String = "") {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.activateCompanion(peerId) }.onSuccess { res ->
                val name = res.peerName.ifEmpty { fallbackName.ifEmpty { res.peerId } }
                val msg = if (res.appliedSnapshot && !res.online) {
                    "已切换至 ${name}（离线配置已生效）"
                } else {
                    "已切换至 $name"
                }
                showToast(msg)
                refreshCompanion()
                refreshAuth()
                loadModes()
                invalidateAllModes()
                refreshSources()
                val prevSettings = settings
                runCatching { c.settings() }.onSuccess { applySavedSettings(prevSettings, it) }
            }.onFailure(::showError)
        }
    }

    fun removeSavedCompanion(peerId: String) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.removeSavedCompanion(peerId) }.onSuccess {
                showToast("已移除该客厅伴侣记录")
                refreshCompanion()
            }.onFailure(::showError)
        }
    }

    fun unpairCompanion() {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.unpair() }.onSuccess { showToast("已断开当前客厅伴侣连接"); refreshCompanion() }.onFailure(::showError)
        }
    }

    // ---------------------------------------------------------------- MyFanqie reader

    var reader by mutableStateOf<ReaderUi?>(null)
        private set
    var readerToc by mutableStateOf<ReaderTocUi?>(null)
        private set
    var readerPaperTheme by mutableStateOf(loadReaderPaperTheme(readerPrefs))
        private set

    fun selectReaderPaperTheme(theme: dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme) {
        readerPaperTheme = saveReaderPaperTheme(readerPrefs, theme)
    }
    var readerFontSp by mutableIntStateOf(loadReaderFontSp(readerPrefs, isTv))
        private set
    var readerWidth by mutableStateOf(loadReaderWidth(readerPrefs))
        private set
    var readerMode by mutableStateOf(loadReaderMode(readerPrefs))
        private set
    var readerLineHeight by mutableStateOf(loadReaderLineHeight(readerPrefs))
        private set
    var readerPageTransition by mutableStateOf(loadReaderPageTransition(readerPrefs))
        private set
    var readerAntiMistouch by mutableStateOf(loadReaderAntiMistouch(readerPrefs))
        private set
    var readerAutoScrollSpeed by mutableStateOf(loadReaderAutoScrollSpeed(readerPrefs))
        private set
    private val _readerPages = MutableSharedFlow<Int>(extraBufferCapacity = 8)
    /** Page turns for the reader to step; at a chapter's end it calls [turnChapter]. */
    val readerPages: SharedFlow<Int> = _readerPages
    /** Live reading anchor `(paragraphIndex, charOffset)` preserved across typography/mode changes. */
    var readerAnchor by mutableStateOf(ReaderAnchor())
        private set
    private var readerSaveJob: Job? = null
    private var readerUpdateCheckJob: Job? = null
    private var readerNext: ReadChapter? = null

    /** Opens [book] at [itemId], or where it was left when empty. */
    fun openReader(book: MediaCard, itemId: String = "") {
        continueReaderAudioAfterLoad = false
        readerUpdateCheckJob?.cancel()
        readerAudio.stop()
        if (readerToc?.bookId != book.id) readerToc = null
        intent(UiIntent.OpenReader)
        loadChapter(book, itemId, atEnd = false, refresh = book.source == Mode.FANQIE)
    }

    private fun loadChapter(book: MediaCard, itemId: String, atEnd: Boolean, refresh: Boolean = false) {
        val c = client ?: return
        readerUpdateCheckJob?.cancel()
        val gen = (reader?.gen ?: 0) + 1
        val ready = if (refresh) null else readerNext?.takeIf { itemId.isNotEmpty() && it.itemId == itemId }
        readerNext = null
        if (ready != null) return showChapter(book, ready, atEnd, gen)
        reader = ReaderUi(book, Load.Loading, gen = gen)
        viewModelScope.launch {
            val r = runCatching { c.readChapter(book.id, itemId, book.source, refresh = refresh) }
            if (reader?.gen != gen) return@launch
            r.fold(
                { showChapter(book, it, atEnd, gen) },
                {
                    continueReaderAudioAfterLoad = false
                    reader = ReaderUi(book, Load.Failed(errorOf(it)), gen = gen)
                },
            )
        }
    }

    private fun showChapter(book: MediaCard, ch: ReadChapter, atEnd: Boolean, gen: Int) {
        val startParagraph = if (atEnd) ch.paragraphs.lastIndex.coerceAtLeast(0) else ch.paragraph
        val startChar = if (atEnd) 0 else loadReaderCharOffset(readerPrefs, book.id, ch.itemId, startParagraph)
        readerAnchor = ReaderAnchor(startParagraph, startChar)
        reader = ReaderUi(
            book = book,
            chapter = Load.Ready(ch),
            top = if (atEnd) READER_AT_END else startParagraph,
            topCharOffset = startChar,
            gen = gen,
        )
        saveReading()
        readerAudio.loadTones(book.id)
        if (continueReaderAudioAfterLoad) {
            continueReaderAudioAfterLoad = false
            if (!ch.locked && ch.paragraphs.isNotEmpty()) {
                startReaderAudioFor(ch, startParagraph = 0)
            } else if (ch.locked) {
                showToast(ch.notice.ifBlank { "该章节需要登录后解锁" })
            }
        }
        if (ch.nextId.isEmpty()) return
        val c = client ?: return
        viewModelScope.launch {
            val next = runCatching { c.readChapter(book.id, ch.nextId, book.source) }.getOrNull()
            if (reader?.gen == gen) readerNext = next
        }
    }

    /** A page turn from the remote or a tap; a chapter that failed to load loads again. */
    fun turnPage(delta: Int) {
        val r = reader ?: return
        when (r.chapter) {
            is Load.Ready -> _readerPages.tryEmit(delta)
            is Load.Failed -> loadChapter(r.book, "", atEnd = false)
            Load.Loading -> Unit
        }
    }

    /** Past either end of a chapter: the next one from its top, the previous from its last page. */
    fun turnChapter(delta: Int, atEnd: Boolean = delta < 0) {
        turnChapterInternal(delta, atEnd, stopAudio = true)
    }

    private fun turnChapterInternal(delta: Int, atEnd: Boolean, stopAudio: Boolean) {
        val r = reader ?: return
        val ch = r.chapter.valueOrNull ?: return
        val id = if (delta > 0) ch.nextId else ch.prevId
        if (id.isEmpty()) {
            if (delta > 0 && ch.bookStatus != "已完结" && r.book.source == Mode.FANQIE) {
                checkReaderUpdates(advanceToNext = true, stopAudio = stopAudio)
            } else {
                showToast(
                    when {
                        delta <= 0 -> "已经是第一章了"
                        ch.bookStatus == "已完结" -> "已读完全书"
                        else -> "已经是最新章节了"
                    },
                )
            }
            return
        }
        if (stopAudio) {
            continueReaderAudioAfterLoad = false
            readerAudio.stop()
        }
        loadChapter(r.book, id, atEnd)
    }

    /** Refreshes the open book's catalog from upstream to pick up newly published chapters (#1319). */
    fun checkReaderUpdates(advanceToNext: Boolean = false, stopAudio: Boolean = true) {
        val c = client ?: return
        val r = reader ?: return
        val ch = r.chapter.valueOrNull ?: return
        if (readerUpdateCheckJob?.isActive == true) return
        val gen = r.gen
        readerUpdateCheckJob = viewModelScope.launch {
            val result = runCatching { c.readChapter(r.book.id, ch.itemId, r.book.source, refresh = true) }
            val cur = reader ?: return@launch
            if (cur.gen != gen || cur.chapter.valueOrNull?.itemId != ch.itemId) return@launch
            result.fold(
                onSuccess = { fresh ->
                    readerNext = null
                    if (fresh.nextId.isNotEmpty()) {
                        if (readerToc?.bookId == r.book.id) readerToc = null
                        reader = cur.copy(chapter = Load.Ready(fresh))
                        if (advanceToNext) {
                            if (stopAudio) {
                                continueReaderAudioAfterLoad = false
                                readerAudio.stop()
                            }
                            showToast("发现新章节，正在加载下一章")
                            loadChapter(r.book, fresh.nextId, atEnd = false)
                        } else {
                            showToast("发现新章节，共 ${fresh.total} 章")
                        }
                    } else {
                        if (fresh.bookStatus != ch.bookStatus || fresh.total != ch.total) {
                            reader = cur.copy(chapter = Load.Ready(fresh))
                        }
                        showToast(if (fresh.bookStatus == "已完结") "已读完全书" else "暂无更新，已是最新章节")
                    }
                },
                onFailure = {
                    showToast("检查更新失败：${errorOf(it).message}")
                },
            )
        }
    }

    /** Opens the in-reader vertical TOC drawer without closing the reader (#481). */
    fun openReaderToc() {
        val book = reader?.book ?: return
        intent(UiIntent.OpenReaderToc)
        val ch = reader?.chapter?.valueOrNull
        val needFresh = book.source == Mode.FANQIE && (ch == null || ch.nextId.isEmpty())
        val existing = readerToc
        if (!needFresh && existing != null && existing.bookId == book.id && existing.load is Load.Ready) {
            if (ch == null || existing.load.value.size >= ch.total) return
        }
        val cachedEpisodes = detail?.takeIf { it.card.id == book.id }
            ?.load?.valueOrNull
            ?.routes?.firstOrNull()?.episodes
        if (!needFresh && !cachedEpisodes.isNullOrEmpty() && (ch == null || cachedEpisodes.size >= ch.total)) {
            readerToc = ReaderTocUi(bookId = book.id, load = Load.Ready(cachedEpisodes))
            return
        }
        fetchReaderToc(book, refresh = book.source == Mode.FANQIE)
    }

    fun reloadReaderToc() {
        val book = reader?.book ?: return
        fetchReaderToc(book, refresh = book.source == Mode.FANQIE)
    }

    private fun fetchReaderToc(book: MediaCard, refresh: Boolean = false) {
        val c = client ?: return
        val prev = readerToc?.takeIf { it.bookId == book.id }
        readerToc = (prev ?: ReaderTocUi(bookId = book.id)).copy(load = Load.Loading)
        viewModelScope.launch {
            val r = runCatching { c.detail(book, refresh = refresh) }
            if (reader?.book?.id != book.id) return@launch
            val cur = readerToc?.takeIf { it.bookId == book.id } ?: ReaderTocUi(bookId = book.id)
            readerToc = r.fold(
                { det ->
                    val eps = det.routes.firstOrNull()?.episodes.orEmpty()
                    syncReaderChapterFromToc(book.id, eps, det.tags)
                    cur.copy(load = Load.Ready(eps))
                },
                { cur.copy(load = Load.Failed(errorOf(it))) },
            )
        }
    }

    private fun syncReaderChapterFromToc(bookId: String, episodes: List<Episode>, tags: List<String>) {
        val r = reader?.takeIf { it.book.id == bookId } ?: return
        val ch = r.chapter.valueOrNull ?: return
        if (episodes.isEmpty()) return
        val idx = episodes.indexOfFirst { it.id == ch.itemId }
        if (idx < 0) return
        val nextId = episodes.getOrNull(idx + 1)?.id.orEmpty()
        val prevId = episodes.getOrNull(idx - 1)?.id.orEmpty()
        val status = when {
            "已完结" in tags -> "已完结"
            "连载中" in tags -> "连载中"
            else -> ch.bookStatus
        }
        if (nextId != ch.nextId || prevId != ch.prevId || episodes.size != ch.total || status != ch.bookStatus) {
            readerNext = null
            reader = r.copy(
                chapter = Load.Ready(
                    ch.copy(
                        index = idx,
                        total = episodes.size,
                        prevId = prevId,
                        nextId = nextId,
                        bookStatus = status,
                    ),
                ),
            )
        }
    }

    fun toggleReaderTocOrder() {
        val cur = readerToc ?: return
        readerToc = cur.copy(reversed = !cur.reversed, hasManualScroll = false, firstVisibleIndex = 0, firstVisibleOffset = 0)
    }

    fun onReaderTocScrolled(firstVisibleIndex: Int, firstVisibleOffset: Int) {
        val cur = readerToc ?: return
        if (cur.hasManualScroll && cur.firstVisibleIndex == firstVisibleIndex && cur.firstVisibleOffset == firstVisibleOffset) return
        readerToc = cur.copy(
            firstVisibleIndex = firstVisibleIndex.coerceAtLeast(0),
            firstVisibleOffset = firstVisibleOffset.coerceAtLeast(0),
            hasManualScroll = true,
        )
    }

    fun resetReaderTocScroll() {
        val cur = readerToc ?: return
        readerToc = cur.copy(hasManualScroll = false)
    }

    fun openReaderChapter(itemId: String) {
        val r = reader ?: return
        intent(UiIntent.CloseReaderToc)
        if (itemId.isEmpty() || itemId == r.chapter.valueOrNull?.itemId) return
        continueReaderAudioAfterLoad = false
        readerAudio.stop()
        loadChapter(r.book, itemId, atEnd = false)
    }

    /** 目录 in the reader's panel: opens the in-reader vertical TOC drawer. */
    fun readerContents() = openReaderToc()

    /** The reader settled on [paragraph] + [charOffset]; saved once it rests 1.5 s. */
    fun onReaderAt(paragraph: Int, charOffset: Int = 0) {
        val next = ReaderAnchor(paragraph.coerceAtLeast(0), charOffset.coerceAtLeast(0))
        if (next == readerAnchor) return
        readerAnchor = next
        readerSaveJob?.cancel()
        readerSaveJob = viewModelScope.launch {
            delay(1_500)
            saveReading()
        }
    }

    private fun saveReading(): Job? {
        readerSaveJob?.cancel()
        val ch = reader?.chapter?.valueOrNull ?: return null
        val anchor = readerAnchor
        saveReaderAnchor(readerPrefs, ch.bookId, ch.itemId, anchor)
        val c = client ?: return null
        val p = ReadProgress(ch.bookId, ch.itemId, anchor.paragraphIndex)
        return viewModelScope.launch { runCatching { c.saveReadProgress(p, reader?.book?.source ?: dev.margbug.mydouyin.tv.core.Mode.FANQIE) } }
    }

    fun setReaderFont(delta: Int) {
        readerFontSp = saveReaderFontSp(readerPrefs, readerFontSp, delta, isTv)
    }

    fun selectReaderWidth(width: ReaderWidth) {
        readerWidth = saveReaderWidth(readerPrefs, width)
    }

    fun selectReaderMode(mode: ReaderMode) {
        readerMode = saveReaderMode(readerPrefs, mode)
    }

    fun selectReaderLineHeight(lineHeight: ReaderLineHeight) {
        readerLineHeight = saveReaderLineHeight(readerPrefs, lineHeight)
    }

    fun selectReaderPageTransition(transition: ReaderPageTransition) {
        readerPageTransition = saveReaderPageTransition(readerPrefs, transition)
    }

    fun selectReaderAntiMistouch(enabled: Boolean) {
        readerAntiMistouch = saveReaderAntiMistouch(readerPrefs, enabled)
    }

    fun selectReaderAutoScrollSpeed(speed: ReaderAutoScrollSpeed) {
        readerAutoScrollSpeed = saveReaderAutoScrollSpeed(readerPrefs, speed)
    }

    // --- Fanqie official AI reading ---

    fun toggleReaderAudio() {
        if (readerAudio.active) {
            stopReaderAudio()
            return
        }
        val ch = reader?.chapter?.valueOrNull ?: return
        if (ch.locked) {
            showToast(ch.notice.ifBlank { "当前章节暂不可朗读" })
            return
        }
        if (ch.paragraphs.isEmpty()) {
            showToast("当前章节暂无可朗读正文")
            return
        }
        val startPara = readerAnchor.paragraphIndex.coerceIn(0, ch.paragraphs.lastIndex)
        startReaderAudioFor(ch, startPara)
    }

    fun toggleReaderAudioPlayPause() {
        if (!readerAudio.active) {
            toggleReaderAudio()
        } else {
            readerAudio.togglePlayPause()
        }
    }

    fun stopReaderAudio() {
        continueReaderAudioAfterLoad = false
        readerAudio.stop()
    }

    fun stepReaderAudioParagraph(delta: Int) {
        readerAudio.stepParagraph(delta)
    }

    fun cycleReaderAudioSpeed() {
        val idx = READER_AUDIO_SPEEDS.indexOfFirst { abs(it - readerAudioSpeed) < 0.01f }
        val next = READER_AUDIO_SPEEDS[(idx + 1) % READER_AUDIO_SPEEDS.size]
        selectReaderAudioSpeed(next)
    }

    fun selectReaderAudioSpeed(speed: Float) {
        readerAudioSpeed = saveReaderAudioSpeed(readerPrefs, speed)
        readerAudio.updateSpeed(readerAudioSpeed)
    }

    fun selectReaderAudioTone(toneId: Long) {
        val next = saveReaderAudioToneId(readerPrefs, toneId)
        val changed = next != readerAudioToneId || (readerAudio.active && next != readerAudio.toneId)
        readerAudioToneId = next
        readerAudio.updateToneId(next)
        if (readerAudio.active && changed) {
            val ch = reader?.chapter?.valueOrNull ?: return
            val startPara = (readerAudio.spokenParagraph ?: readerAnchor.paragraphIndex)
                .coerceIn(0, ch.paragraphs.lastIndex.coerceAtLeast(0))
            startReaderAudioFor(ch, startPara)
        }
    }

    fun toggleReaderAudioStreamTts() {
        readerAudioStreamTts = saveReaderAudioStreamTts(readerPrefs, !readerAudioStreamTts)
        if (readerAudio.active) {
            val ch = reader?.chapter?.valueOrNull ?: return
            val startPara = (readerAudio.spokenParagraph ?: readerAnchor.paragraphIndex)
                .coerceIn(0, ch.paragraphs.lastIndex.coerceAtLeast(0))
            startReaderAudioFor(ch, startPara)
        }
    }

    private fun startReaderAudioFor(ch: ReadChapter, startParagraph: Int) {
        resolveJob?.cancel()
        playback.close()
        val bookId = ch.bookId.ifEmpty { reader?.book?.id.orEmpty() }
        if (bookId.isEmpty() || ch.itemId.isEmpty()) return
        readerAudio.start(
            bookId = bookId,
            itemId = ch.itemId,
            paragraphs = ch.paragraphs,
            startParagraph = startParagraph,
            toneId = readerAudioToneId,
            speed = readerAudioSpeed,
            preferStreamTts = readerAudioStreamTts,
        )
    }

    private fun onReaderAudioChapterFinished() {
        // 读完本章 (#1217): the voice stops with this chapter, and the timer's prompt says so.
        if (sleepTimer.onMediaEnded()) return
        val ch = reader?.chapter?.valueOrNull ?: return
        if (ch.nextId.isEmpty()) {
            readerAudio.stop()
            showToast("已读完最新章节")
            return
        }
        continueReaderAudioAfterLoad = true
        turnChapterInternal(+1, atEnd = false, stopAudio = false)
    }

    /** Leaving the reader: once the place is saved, the detail page and the shelves show it. */
    private fun closeReader() {
        continueReaderAudioAfterLoad = false
        readerUpdateCheckJob?.cancel()
        readerAudio.stop()
        if (sleepTimerFromReader) {
            sleepTimerFromReader = false
            sleepTimer.clear()
        }
        val book = reader?.book
        val saved = saveReading()
        reader = null
        readerToc = null
        readerNext = null
        viewModelScope.launch {
            saved?.join()
            if (book == null || book.source == Mode.FANQIE) {
                invalidateFanqieShelves()
            } else {
                invalidateMode(book.source)
            }
            refreshHistory()
            val d = detail
            if (book != null && d != null && d.card.id == book.id) fetchDetail(d.card)
        }
    }

    // ---------------------------------------------------------------- declarative plugin settings (Emby / configurable plugins)

    fun modeSupportsPluginSettings(m: Mode = mode): Boolean = supportsPluginSettingsInfo(modeInfo(m))

    var pluginSettings by mutableStateOf(PluginSettingsState())
        private set

    fun openPluginSettings(target: Mode = mode) {
        pluginSettings = PluginSettingsState(
            open = true,
            mode = target,
            load = Load.Loading,
            schemaGen = pluginSettings.schemaGen + 1,
        )
        reloadPluginSettings()
    }

    fun closePluginSettings() {
        pluginSettings = pluginSettings.copy(open = false, busy = false)
    }

    fun reloadPluginSettings() {
        val target = pluginSettings.mode ?: mode
        val c = client ?: return
        val keepReady = pluginSettings.load is Load.Ready
        if (!keepReady) pluginSettings = pluginSettings.copy(load = Load.Loading, error = "")
        viewModelScope.launch {
            val res = runCatching { c.pluginSettings(target) }
            if (pluginSettings.mode != target) return@launch
            res.fold(
                onSuccess = { schema ->
                    pluginSettings = pluginSettings.copy(
                        load = Load.Ready(schema),
                        error = "",
                        schemaGen = pluginSettings.schemaGen + 1,
                    )
                },
                onFailure = { e ->
                    if (e is CancellationException) throw e
                    val err = errorOf(e)
                    pluginSettings = if (pluginSettings.load is Load.Ready) {
                        pluginSettings.copy(error = err.message)
                    } else {
                        pluginSettings.copy(load = Load.Failed(err), error = err.message)
                    }
                },
            )
        }
    }

    fun callPluginSettingAction(actionId: String, payload: Map<String, String>) {
        val trimmed = actionId.trim()
        if (trimmed.isEmpty() || pluginSettings.busy) return
        val target = pluginSettings.mode ?: mode
        val c = client ?: return
        pluginSettings = pluginSettings.copy(busy = true, error = "")
        viewModelScope.launch {
            val res = runCatching { c.pluginSettingAction(target, trimmed, payload) }
            if (pluginSettings.mode != target) return@launch
            res.fold(
                onSuccess = { out ->
                    val nextNotice = out.message.trim().ifEmpty { pluginSettings.notice }
                    if (out.schema != null) {
                        pluginSettings = pluginSettings.copy(
                            load = Load.Ready(out.schema),
                            busy = false,
                            notice = nextNotice,
                            error = "",
                            schemaGen = pluginSettings.schemaGen + 1,
                        )
                    } else {
                        pluginSettings = pluginSettings.copy(
                            busy = false,
                            notice = nextNotice,
                            error = "",
                        )
                        reloadPluginSettings()
                    }
                    if (out.reload) {
                        onPluginSettingsReloaded(target)
                    }
                },
                onFailure = { e ->
                    if (e is CancellationException) throw e
                    pluginSettings = pluginSettings.copy(
                        busy = false,
                        error = errorOf(e).message,
                    )
                },
            )
        }
    }

    private fun onPluginSettingsReloaded(target: Mode) {
        viewModelScope.launch {
            loadModes()
            refreshAuth()
            invalidateAllModes()
            if (target == mode) {
                loadChannels(target)
                if (page == Page.FEED) channelId?.let { ensureFeed(target, it) }
            }
        }
    }

    // ---------------------------------------------------------------- Plan C / Venera comic reader & sources

    fun isComicMode(mode: Mode): Boolean = isComicModeInfo(modeInfo(mode))

    fun supportsComicSources(mode: Mode): Boolean = supportsComicSourcesInfo(modeInfo(mode))

    var comicReader by mutableStateOf<ComicReaderState?>(null)
        private set

    var comicSources by mutableStateOf(ComicSourcesState())
        private set

    internal var comicPageJumpSeq by mutableIntStateOf(0)
        private set
    internal var comicPageJumpTarget by mutableStateOf<Int?>(null)
        private set

    private var comicSaveJob: Job? = null
    private var comicLastChapterId: String = ""
    private var comicPromptPollJob: Job? = null
    private val seenComicNoticeIds = LinkedHashSet<String>()

    fun openComicReader(
        book: MediaCard,
        chapterId: String = "",
        routeId: String = "",
        routes: List<Route> = emptyList(),
    ) {
        val initialRoutes = routes.ifEmpty {
            detail?.takeIf { it.card.source == book.source && it.card.id == book.id }
                ?.load?.valueOrNull?.routes.orEmpty()
        }
        val activeRouteId = routeId.ifEmpty { initialRoutes.firstOrNull()?.id.orEmpty() }
        val readingMode = loadComicReadingMode(readerPrefs, isTv)
        val dimmer = loadComicNightDimmer(readerPrefs)
        val gen = (comicReader?.gen ?: 0) + 1
        comicReader = ComicReaderState(
            book = book,
            chapter = Load.Loading,
            readingMode = readingMode,
            nightDimmer = dimmer,
            routes = initialRoutes,
            activeRouteId = activeRouteId,
            gen = gen,
        )
        loadComicChapter(book, chapterId, atEnd = false)
    }

    fun retryComicChapter() {
        val cur = comicReader ?: return
        loadComicChapter(cur.book, comicLastChapterId, atEnd = false)
    }

    private fun loadComicChapter(book: MediaCard, chapterId: String, atEnd: Boolean) {
        val c = client ?: return
        val prev = comicReader ?: return
        val gen = prev.gen + 1
        comicLastChapterId = chapterId
        comicReader = prev.copy(chapter = Load.Loading, hudVisible = false, tocVisible = false, gen = gen)
        viewModelScope.launch {
            val res = runCatching { c.comicChapter(book.source, book.id, chapterId) }
            val current = comicReader ?: return@launch
            if (current.gen != gen) return@launch
            res.fold(
                onSuccess = { ch ->
                    val maxIdx = (ch.pages.size - 1).coerceAtLeast(0)
                    val startPage = when {
                        ch.pages.isEmpty() -> 0
                        atEnd -> maxIdx
                        else -> ch.pageIndex.coerceIn(0, maxIdx)
                    }
                    val startFrac = if (ch.pages.size <= 1) 0.0 else startPage.toDouble() / (ch.pages.size - 1).toDouble()
                    comicReader = current.copy(
                        chapter = Load.Ready(ch),
                        currentPageIndex = startPage,
                        scrollFraction = startFrac,
                    )
                    saveComicProgressNow()
                },
                onFailure = { e ->
                    if (e is CancellationException) throw e
                    comicReader = current.copy(chapter = Load.Failed(errorOf(e)))
                },
            )
        }
    }

    fun turnComicChapter(delta: Int, atEnd: Boolean = delta < 0) {
        val cur = comicReader ?: return
        val ch = cur.chapter.valueOrNull ?: return
        val targetId = if (delta > 0) ch.nextId else ch.prevId
        if (targetId.isEmpty()) {
            showToast(if (delta > 0) "已经是最后一话了" else "已经是第一话了")
            return
        }
        saveComicProgressNow()
        loadComicChapter(cur.book, targetId, atEnd = atEnd)
    }

    fun openComicChapterById(chapterId: String) {
        val cur = comicReader ?: return
        comicReader = cur.copy(tocVisible = false, hudVisible = false)
        if (chapterId.isBlank() || chapterId == cur.chapter.valueOrNull?.chapterId) return
        saveComicProgressNow()
        loadComicChapter(cur.book, chapterId, atEnd = false)
    }

    fun onComicPageChanged(pageIndex: Int, scrollFraction: Double = 0.0) {
        val cur = comicReader ?: return
        val total = cur.chapter.valueOrNull?.pages?.size ?: 0
        val clamped = if (total > 0) pageIndex.coerceIn(0, total - 1) else 0
        if (cur.currentPageIndex == clamped && abs(cur.scrollFraction - scrollFraction) < 0.005) return
        comicReader = cur.copy(currentPageIndex = clamped, scrollFraction = scrollFraction.coerceIn(0.0, 1.0))
        comicSaveJob?.cancel()
        comicSaveJob = viewModelScope.launch {
            delay(1_500)
            saveComicProgressNow()
        }
    }

    fun jumpComicPage(pageIndex: Int) {
        val cur = comicReader ?: return
        val total = cur.chapter.valueOrNull?.pages?.size ?: 0
        if (total <= 0) return
        val target = pageIndex.coerceIn(0, total - 1)
        val frac = if (total <= 1) 0.0 else target.toDouble() / (total - 1).toDouble()
        onComicPageChanged(target, frac)
        comicPageJumpTarget = target
        comicPageJumpSeq++
    }

    fun setComicReadingMode(mode: ComicReadingMode) {
        saveComicReadingMode(readerPrefs, mode)
        comicReader = comicReader?.copy(readingMode = mode)
    }

    fun setComicNightDimmer(alpha: Float) {
        val saved = saveComicNightDimmer(readerPrefs, alpha)
        comicReader = comicReader?.copy(nightDimmer = saved)
    }

    fun setComicHudVisible(visible: Boolean) {
        comicReader = comicReader?.copy(hudVisible = visible)
    }

    fun toggleComicHud() {
        val cur = comicReader ?: return
        comicReader = cur.copy(hudVisible = !cur.hudVisible)
    }

    fun setComicTocVisible(visible: Boolean) {
        val cur = comicReader ?: return
        if (!visible) {
            comicReader = cur.copy(tocVisible = false)
            return
        }
        val needsLoad = cur.routes.isEmpty() && !cur.tocLoading
        comicReader = cur.copy(tocVisible = true, hudVisible = false, tocLoading = needsLoad)
        if (needsLoad) {
            val c = client ?: return
            val book = cur.book
            viewModelScope.launch {
                val det = runCatching { c.detail(book) }.getOrNull()
                val latest = comicReader ?: return@launch
                if (latest.book.id != book.id) return@launch
                val routes = det?.routes.orEmpty()
                val activeId = latest.activeRouteId.ifEmpty { det?.resumeRouteId.orEmpty().ifEmpty { routes.firstOrNull()?.id.orEmpty() } }
                comicReader = latest.copy(routes = routes, activeRouteId = activeId, tocLoading = false)
            }
        }
    }

    fun selectComicTocRoute(routeId: String) {
        comicReader = comicReader?.copy(activeRouteId = routeId)
    }

    private fun saveComicProgressNow(): Job? {
        comicSaveJob?.cancel()
        val cur = comicReader ?: return null
        val ch = cur.chapter.valueOrNull ?: return null
        val c = client ?: return null
        val progress = ComicProgress(
            bookId = ch.bookId.ifBlank { cur.book.id },
            chapterId = ch.chapterId,
            chapterTitle = ch.title,
            chapterIndex = ch.index,
            pageIndex = cur.currentPageIndex,
            totalPages = ch.pages.size,
            scrollFraction = cur.scrollFraction,
        )
        return viewModelScope.launch {
            runCatching { c.saveComicProgress(cur.book.source, progress) }
        }
    }

    fun closeComicReader() {
        val closing = comicReader ?: return
        val saved = saveComicProgressNow()
        comicReader = null
        comicPageJumpTarget = null
        viewModelScope.launch {
            saved?.join()
            invalidateMode(closing.book.source)
            refreshHistory()
            val d = detail
            if (d != null && d.card.source == closing.book.source && d.card.id == closing.book.id) {
                fetchDetail(d.card)
            }
        }
    }

    // --- Comic sources & repos management ---

    fun openComicSources(targetMode: Mode = mode) {
        stopComicPromptPolling(clearPrompt = true)
        comicSources = ComicSourcesState(open = true, mode = targetMode, load = Load.Loading)
        refreshComicSources()
    }

    fun closeComicSources() {
        val pending = comicSources.activePrompt
        val targetMode = comicSources.mode ?: mode
        stopComicPromptPolling(clearPrompt = true)
        comicSources = comicSources.copy(open = false, activePrompt = null, promptSubmitting = false)
        if (pending != null && pending.id.isNotBlank()) {
            val c = client ?: return
            viewModelScope.launch {
                runCatching { c.respondComicPrompt(targetMode, pending.id, ComicPromptReply(cancelled = true)) }
            }
        }
    }

    fun refreshComicSources() {
        val targetMode = comicSources.mode ?: mode
        val c = client ?: return
        val keepReady = comicSources.load is Load.Ready
        if (!keepReady) comicSources = comicSources.copy(load = Load.Loading)
        viewModelScope.launch {
            val res = runCatching { c.comicSources(targetMode) }
            if (comicSources.mode != targetMode) return@launch
            comicSources = comicSources.copy(
                load = res.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }),
            )
        }
    }

    private fun startComicPromptPolling(c: CoreClient, targetMode: Mode, onNoticeEmitted: () -> Unit) {
        comicPromptPollJob?.cancel()
        comicPromptPollJob = viewModelScope.launch {
            while (true) {
                if (pollComicPromptsOnce(c, targetMode, drain = true)) onNoticeEmitted()
                delay(COMIC_PROMPT_POLL_MS)
            }
        }
    }

    private fun stopComicPromptPolling(clearPrompt: Boolean = true) {
        comicPromptPollJob?.cancel()
        comicPromptPollJob = null
        if (clearPrompt && (comicSources.activePrompt != null || comicSources.promptSubmitting)) {
            comicSources = comicSources.copy(activePrompt = null, promptSubmitting = false)
        }
    }

    private suspend fun pollComicPromptsOnce(c: CoreClient, targetMode: Mode, drain: Boolean): Boolean {
        val payload = runCatching { c.comicPrompts(targetMode, drain = drain) }.getOrNull() ?: return false
        return applyComicPromptsPayload(payload)
    }

    internal fun applyComicPromptsPayload(payload: ComicPromptsPayload): Boolean {
        val update = reduceComicPromptsPayload(comicSources, payload, seenComicNoticeIds)
        if (update.state != comicSources) comicSources = update.state
        update.toasts.forEach { showToast(it) }
        return update.toasts.isNotEmpty()
    }

    fun respondComicPrompt(id: String, reply: ComicPromptReply) {
        val c = client ?: return
        val targetMode = comicSources.mode ?: mode
        if (id.isBlank()) return
        comicSources = comicSources.copy(promptSubmitting = true)
        viewModelScope.launch {
            runCatching { c.respondComicPrompt(targetMode, id, reply) }
                .onSuccess {
                    comicSources = comicSources.copy(
                        activePrompt = if (comicSources.activePrompt?.id == id) null else comicSources.activePrompt,
                        promptSubmitting = false,
                    )
                    pollComicPromptsOnce(c, targetMode, drain = true)
                }
                .onFailure { e ->
                    if (e is CancellationException) throw e
                    comicSources = comicSources.copy(
                        activePrompt = if (e is CoreException && e.status == 404 && comicSources.activePrompt?.id == id) null else comicSources.activePrompt,
                        promptSubmitting = false,
                    )
                    showError(e)
                }
        }
    }

    private fun runComicSourceAction(
        successToast: String,
        reloadFeedAfter: Boolean = true,
        pollPrompts: Boolean = false,
        block: suspend (CoreClient, Mode) -> String?,
    ) {
        val c = client ?: return
        val targetMode = comicSources.mode ?: mode
        comicSources = comicSources.copy(busy = true)
        viewModelScope.launch {
            var emittedNotice = false
            if (pollPrompts) startComicPromptPolling(c, targetMode) { emittedNotice = true }
            val result = runCatching { block(c, targetMode) }
            if (pollPrompts) {
                stopComicPromptPolling(clearPrompt = true)
                if (pollComicPromptsOnce(c, targetMode, drain = true)) emittedNotice = true
            }
            result
                .onSuccess { customToast ->
                    val custom = customToast?.trim().orEmpty()
                    val toast = when {
                        custom.isNotEmpty() -> custom
                        emittedNotice -> ""
                        else -> successToast
                    }
                    if (toast.isNotBlank()) showToast(toast)
                    runCatching { c.comicSources(targetMode) }.onSuccess { payload ->
                        comicSources = comicSources.copy(load = Load.Ready(payload), busy = false)
                    }.onFailure {
                        comicSources = comicSources.copy(busy = false)
                    }
                    if (reloadFeedAfter) {
                        invalidateMode(targetMode)
                        if (mode == targetMode && page == Page.FEED) reloadFeed()
                    }
                }
                .onFailure { e ->
                    if (e is CancellationException) throw e
                    comicSources = comicSources.copy(busy = false)
                    showError(e)
                }
        }
    }

    fun addComicRepo(url: String) = runComicSourceAction("已添加漫源仓库", reloadFeedAfter = false) { c, m ->
        c.addComicRepo(m, url)
        null
    }

    fun refreshComicRepo(url: String) = runComicSourceAction("已刷新漫源仓库", reloadFeedAfter = false) { c, m ->
        c.refreshComicRepo(m, url)
        null
    }

    fun removeComicRepo(url: String) = runComicSourceAction("已移除漫源仓库", reloadFeedAfter = false) { c, m ->
        c.removeComicRepo(m, url)
        null
    }

    fun installComicSource(url: String = "", script: String = "", repoUrl: String = "", allowLocal: Boolean = false) =
        runComicSourceAction("已安装漫源") { c, m ->
            c.installComicSource(m, url = url, script = script, repoUrl = repoUrl, allowLocal = allowLocal)
            null
        }

    fun updateComicSource(
        key: String,
        enabled: Boolean? = null,
        allowLocal: Boolean? = null,
        networkMode: String? = null,
        proxyUrl: String? = null,
        settings: Map<String, JsonElement>? = null,
        callbackKey: String? = null,
    ) = runComicSourceAction(
        successToast = if (!callbackKey.isNullOrBlank()) "已执行漫源操作" else "已更新漫源设置",
        pollPrompts = !callbackKey.isNullOrBlank(),
    ) { c, m ->
        c.updateComicSource(
            mode = m,
            key = key,
            enabled = enabled,
            allowLocal = allowLocal,
            networkMode = networkMode,
            proxyUrl = proxyUrl,
            settings = settings,
            callbackKey = callbackKey,
        )
        null
    }

    fun removeComicSource(key: String) = runComicSourceAction("已删除漫源") { c, m ->
        c.removeComicSource(m, key)
        null
    }

    fun authComicSource(
        key: String,
        action: String,
        username: String = "",
        password: String = "",
        cookie: String = "",
        url: String = "",
        userAgent: String = "",
    ) = runComicSourceAction(
        successToast = when (action.lowercase()) {
            "logout" -> "已退出漫源账号"
            "cookie" -> "已导入漫源 Cookie"
            "webview" -> "已导入网页 Cookie 并完成验证"
            else -> "漫源登录成功"
        },
        pollPrompts = action.equals("login", ignoreCase = true),
    ) { c, m ->
        c.authComicSource(
            mode = m,
            key = key,
            action = action,
            username = username,
            password = password,
            cookie = cookie,
            url = url,
            userAgent = userAgent,
        ).message
    }

    fun checkComicShelfUpdates() {
        val c = client ?: return
        val targetMode = comicSources.mode ?: mode
        if (comicSources.checkingShelf) return
        comicSources = comicSources.copy(checkingShelf = true)
        viewModelScope.launch {
            runCatching { c.checkComicShelfUpdates(targetMode) }
                .onSuccess { items ->
                    val updatedCount = items.count { it.hasUpdate }
                    comicSources = comicSources.copy(
                        checkingShelf = false,
                        shelfUpdates = items,
                        shelfChecked = true,
                    )
                    showToast(if (updatedCount > 0) "发现 $updatedCount 部漫画有更新" else "书架已是最新")
                    invalidateMode(targetMode)
                }
                .onFailure { e ->
                    if (e is CancellationException) throw e
                    comicSources = comicSources.copy(checkingShelf = false)
                    showError(e)
                }
        }
    }

    // ---------------------------------------------------------------- MyTV sources, disks, live

    fun refreshSources() {
        val c = client ?: return
        viewModelScope.launch { sources = runCatching { c.tvboxSources() }.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }) }
    }

    fun addSource(
        kind: String,
        name: String,
        url: String,
        userAgent: String = "",
        type: String = "",
        username: String = "",
        password: String = "",
        token: String = "",
        onError: (String) -> Unit = ::showErrorMessage,
        onDone: () -> Unit = {},
    ) {
        val c = client ?: return
        val cleanUrl = url.trim()
        if (cleanUrl.isEmpty()) {
            onError("请填写片源地址")
            return
        }
        viewModelScope.launch {
            runCatching {
                c.addSource(
                    AddSourceRequest(
                        kind = kind,
                        name = name.trim(),
                        url = cleanUrl,
                        userAgent = userAgent.trim(),
                        type = type,
                        username = username.trim(),
                        password = password,
                        token = token.trim(),
                    ),
                )
            }.onSuccess { res ->
                showToast(res.name.takeIf { it.isNotBlank() && !it.contains("://") }?.let { "已添加 $it" } ?: "已添加片源")
                refreshSources()
                invalidateMode(Mode.TVBOX)
                if (kind == "sub") loadChannels(Mode.TVBOX)
                if (kind == "live") refreshLiveGroups()
                onDone()
            }.onFailure { err ->
                val message = errorOf(err).message
                // Older cores may include the entire subscription URL in a network error.
                onError(when {
                    message.contains("x509:") -> "订阅站点的 HTTPS 证书异常。请检查地址或更换可信的镜像。"
                    message.contains("://") || message.contains("token=", ignoreCase = true) -> "无法添加片源。请检查地址和网络设置后重试。"
                    else -> message
                })
            }
        }
    }

    private fun showErrorMessage(message: String) {
        if (message.isNotEmpty()) showToast(message, ToastLevel.ERROR)
    }

    fun activateSource(id: String) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.activateSource(id) }.onSuccess {
                showToast("已切换片源")
                refreshSources()
                invalidateMode(Mode.TVBOX)
                loadChannels(Mode.TVBOX)
            }.onFailure(::showError)
        }
    }

    fun deleteSource(id: String, kind: String) {
        val c = client ?: return
        viewModelScope.launch {
            runCatching { c.deleteSource(id, kind) }.onSuccess { showToast("已删除"); refreshSources() }.onFailure(::showError)
        }
    }

    fun openDisk(sourceId: String, name: String) {
        disk = DiskUi(sourceId, name)
        listDisk()
    }

    fun diskEnter(entry: DiskEntry) {
        val d = disk ?: return
        if (entry.isDir) {
            disk = d.copy(path = d.path + entry.path, entries = Load.Loading)
            listDisk()
        } else if (entry.isVideo && entry.id.isNotEmpty()) {
            restoreFocusKey = lastFocusKey
            playOrigin = MediaCard(source = Mode.TVBOX, id = entry.id, title = entry.name, cover = entry.cover)
            play(PlayRequest(Mode.TVBOX, entry.id), live = false)
        }
    }

    /** Back inside the disk browser goes up one folder; false at the root. */
    fun diskUp(): Boolean {
        val d = disk ?: return false
        if (d.path.size <= 1) {
            disk = null
            return true
        }
        disk = d.copy(path = d.path.dropLast(1), entries = Load.Loading)
        listDisk()
        return true
    }

    private fun listDisk() {
        val d = disk ?: return
        val c = client ?: return
        viewModelScope.launch {
            val r = runCatching { c.diskList(d.sourceId, d.path.last()) }
            if (disk?.path == d.path) disk = disk?.copy(entries = r.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }))
        }
    }

    fun refreshLiveGroups() {
        val c = client ?: return
        viewModelScope.launch { liveGroups = runCatching { c.liveGroups() }.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }) }
    }

    // ---------------------------------------------------------------- lifecycle

    fun onStart() {
        started = true
        scheduleDailySleep()
        val reopen = playback.reopenRequestAfterSuspend()
        if (reopen != null) {
            if (!sleepTimer.state.isExpired) resolve(reopen.first, reopen.second)
        } else {
            playback.resume()
        }
    }
    fun onStop() {
        started = false
        playback.suspend(backgroundHoldMs = if (holdsVideoInBackground) PlaybackController.BACKGROUND_HOLD_MS else 0L)
    }

    /**
     * A phone holds an on-demand video paused for a moment after leaving the screen, so coming back
     * plays on without resolving it again (#1067). A TV frees its hardware decoders at once, and a
     * low-RAM phone its memory.
     */
    private val holdsVideoInBackground: Boolean = !isTv && !app.isLowRamDevice()

    /** 上一个 / 下一个 in the background-playback notification act as the media keys would in the player. */
    private fun skipFromNotification(step: Int) {
        val key = if (step > 0) RemoteKey.NEXT else RemoteKey.PREVIOUS
        onKey(KeyInput(key, KeyPhase.DOWN))
        onKey(KeyInput(key, KeyPhase.UP))
    }

    fun trimMemory(level: Int) {
        CoreRuntime.trimMemory(level)
        val plan = planMemoryTrim(level)
        if (plan.clearPrefetched) clearPrefetched()
        // A video held in the background (#1067) gives its player back once memory runs short.
        @Suppress("DEPRECATION")
        if (level >= ComponentCallbacks2.TRIM_MEMORY_MODERATE) playback.releaseBackgroundHold()
        when (plan.imageCache) {
            ImageTrimAction.NONE -> Unit
            ImageTrimAction.HALF -> imageLoader?.memoryCache?.let { mc -> mc.trimToSize(mc.size / 2) }
            ImageTrimAction.CLEAR -> imageLoader?.memoryCache?.clear()
        }
        if (plan.evictInactiveModes || plan.evictInactiveChannels) {
            val activeKey = channelId?.let { feedKey(mode, it) }
            val evict = feedKeysToEvict(
                keys = feeds.keys,
                activeMode = mode,
                activeFeedKey = activeKey,
                playingFeedKey = playbackQueue?.feedKey,
                evictInactiveChannels = plan.evictInactiveChannels,
            )
            evict.forEach(feeds::remove)
        }
    }

    override fun onCleared() {
        comicPromptPollJob?.cancel()
        hongguoCloudSyncJob?.cancel()
        dailyJob?.cancel()
        sleepTimer.clear()
        readerAudio.release()
        audio.stop()
        if (AudioPlaybackService.sessionPlayer === mediaSessionPlayer) AudioPlaybackService.sessionPlayer = null
        playback.close()
        bridge?.stop()
        CoreRuntime.stop()
    }

    companion object {
        internal const val HONGGUO_CLOUD_SYNC_DEBOUNCE_MS = 45_000L
        internal const val COMIC_PROMPT_POLL_MS = 600L
    }
}

/** Modes that support platform search (built-ins plus plugins declaring search / ai_search or open capabilities). */
internal fun modeSupportsSearch(mode: Mode, info: ModeInfo? = null): Boolean {
    if (info?.isPlugin == true || mode !in Mode.entries) {
        val caps = info?.capabilities.orEmpty()
        return caps.isEmpty() || caps.any { it.equals("search", ignoreCase = true) || it.equals("ai_search", ignoreCase = true) }
    }
    return true
}

internal fun modeSearchButtonLabel(info: ModeInfo): String = "搜索${info.label}"

/** Plugin manifest capabilities behind the core's login endpoints (`internal/plugin/types.go`). */
internal const val CAP_QR_LOGIN = "qr_login"
internal const val CAP_COOKIE_AUTH = "cookie_auth"

private fun ModeInfo?.declares(capability: String) = this?.capabilities?.any { it.equals(capability, ignoreCase = true) } == true

/** True when [info] declares the Plan C comic capability (`"comic"`). */
internal fun isComicModeInfo(info: ModeInfo?): Boolean = info.declares(CAP_COMIC)

/** True when [info] declares comic source/repo management (`"comic_sources"`). */
internal fun supportsComicSourcesInfo(info: ModeInfo?): Boolean = info.declares(CAP_COMIC_SOURCES)

/** True when [info] declares declarative plugin settings (`"settings"`). */
internal fun supportsPluginSettingsInfo(info: ModeInfo?): Boolean = info.declares(CAP_SETTINGS)

data class PluginSettingsState(
    val open: Boolean = false,
    val mode: Mode? = null,
    val load: Load<PluginSettingsWire> = Load.Loading,
    val busy: Boolean = false,
    val notice: String = "",
    val error: String = "",
    val schemaGen: Int = 0,
)

/**
 * Computes the next feed filter map for comic modes (`explore` multi-tab & `category` dynamic options):
 * - Changing `source` clears stale `tab`, `category`, `param`, and `opt*` keys belonging to the previous source.
 * - Changing `category` clears stale `param` and `opt*` keys belonging to the previous category.
 */
internal fun nextComicFilter(
    old: Map<String, String>,
    key: String,
    value: String,
): Map<String, String> {
    val base = when (key) {
        "source" -> old.filterKeys { k ->
            k != "tab" && k != "category" && k != "param" && !k.startsWith("opt")
        }
        "category" -> old.filterKeys { k ->
            k != "param" && !k.startsWith("opt")
        }
        else -> old
    }
    return base + (key to value)
}

internal data class ComicPromptPollUpdate(
    val state: ComicSourcesState,
    val toasts: List<String>,
)

internal fun reduceComicPromptsPayload(
    current: ComicSourcesState,
    payload: ComicPromptsPayload,
    seenNoticeIds: MutableSet<String>,
): ComicPromptPollUpdate {
    val toasts = mutableListOf<String>()
    for (notice in payload.notices) {
        if (notice.id.isNotEmpty() && !seenNoticeIds.add(notice.id)) continue
        if (seenNoticeIds.size > 128) {
            val it = seenNoticeIds.iterator()
            if (it.hasNext()) {
                it.next()
                it.remove()
            }
        }
        val text = formatComicNoticeToast(notice)
        if (text.isNotEmpty()) toasts += text
    }
    val nextPrompt = payload.prompts.firstOrNull()
    val nextState = if (current.activePrompt != nextPrompt) {
        current.copy(
            activePrompt = nextPrompt,
            promptSubmitting = if (current.activePrompt?.id == nextPrompt?.id) current.promptSubmitting else false,
        )
    } else {
        current
    }
    return ComicPromptPollUpdate(nextState, toasts)
}

internal fun formatComicNoticeToast(notice: ComicPromptNotice): String {
    val title = notice.title.trim()
    val msg = notice.message.trim()
    return when {
        title.isNotEmpty() && msg.isNotEmpty() && title != msg -> "$title：$msg"
        msg.isNotEmpty() -> msg
        else -> title
    }
}

/** Modes with a direct QR / device-code login flow on TV; others use phone cookie import or companion sync. */
internal fun modeSupportsQrLogin(mode: Mode, info: ModeInfo? = null): Boolean {
    if (mode == Mode.TVBOX || mode == Mode.LIVE || mode == Mode.TIKTOK || mode == Mode.FANQIE || mode == Mode.DONGPIAN) {
        return false
    }
    if (info?.isPlugin == true || mode !in Mode.entries) return info.declares(CAP_QR_LOGIN)
    return true
}

/**
 * A plugin takes a pasted cookie when its manifest says so, or declares nothing (the core's rule in
 * `pluginMode.Auth`). The manifest is in /modes from the start, before the core builds the plugin (#994).
 */
internal fun pluginSupportsCookieImport(mode: Mode, info: ModeInfo?): Boolean =
    (info?.isPlugin == true || mode !in Mode.entries) && (info?.capabilities.isNullOrEmpty() || info.declares(CAP_COOKIE_AUTH))

private const val UPDATE_STALE_MS = 2 * 60 * 1000L

internal enum class ImageTrimAction { NONE, HALF, CLEAR }

internal data class MemoryTrimPlan(
    val imageCache: ImageTrimAction,
    val clearPrefetched: Boolean,
    val evictInactiveModes: Boolean,
    val evictInactiveChannels: Boolean,
)

/**
 * Maps Android `ComponentCallbacks2` levels to concrete cache drops. Note that foreground pressure
 * constants (`TRIM_MEMORY_RUNNING_LOW = 10`, `TRIM_MEMORY_RUNNING_CRITICAL = 15`) sit numerically
 * below `TRIM_MEMORY_UI_HIDDEN = 20`, so a plain `>= UI_HIDDEN` check misses foreground OOM pressure.
 */
@Suppress("DEPRECATION")
internal fun planMemoryTrim(level: Int): MemoryTrimPlan = when {
    level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_CRITICAL -> MemoryTrimPlan(
        imageCache = ImageTrimAction.CLEAR,
        clearPrefetched = true,
        evictInactiveModes = true,
        evictInactiveChannels = true,
    )
    level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW -> MemoryTrimPlan(
        imageCache = ImageTrimAction.HALF,
        clearPrefetched = true,
        evictInactiveModes = true,
        evictInactiveChannels = false,
    )
    else -> MemoryTrimPlan(
        imageCache = ImageTrimAction.NONE,
        clearPrefetched = false,
        evictInactiveModes = false,
        evictInactiveChannels = false,
    )
}

internal fun feedKeysToEvict(
    keys: Set<String>,
    activeMode: Mode,
    activeFeedKey: String?,
    playingFeedKey: String?,
    evictInactiveChannels: Boolean,
): List<String> {
    val activePrefix = "${activeMode.id}/"
    return keys.filter { key ->
        if (key == activeFeedKey || key == playingFeedKey) {
            false
        } else if (evictInactiveChannels) {
            true
        } else {
            !key.startsWith(activePrefix)
        }
    }
}
