package dev.margbug.mydouyin.tv.player

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.res.Configuration
import android.os.Build
import android.os.SystemClock
import android.widget.Toast
import androidx.annotation.RequiresApi
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.hoverable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsHoveredAsState
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentReply
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.VerifyChallenge
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.creatorAuthorId
import dev.margbug.mydouyin.tv.core.isDouyinShortVideo
import dev.margbug.mydouyin.tv.image.downloadCover
import dev.margbug.mydouyin.tv.image.downloadImages
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.TvUpDownKeyBehavior
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.BottomScrim
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.cardMeta
import dev.margbug.mydouyin.tv.ui.FullscreenImageOverlay
import dev.margbug.mydouyin.tv.ui.KeyHint
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.LocalImageLoader
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.PillButton
import dev.margbug.mydouyin.tv.ui.ReplyThread
import dev.margbug.mydouyin.tv.ui.VideoDownload
import dev.margbug.mydouyin.tv.ui.WATCHED_LABEL
import dev.margbug.mydouyin.tv.ui.replyThreadKey
import dev.margbug.mydouyin.tv.ui.ShortDrawerTab
import dev.margbug.mydouyin.tv.ui.SleepTimerPreset
import dev.margbug.mydouyin.tv.ui.SleepTimerState
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.TvPlayerClockMode
import dev.margbug.mydouyin.tv.ui.TvSurface
import dev.margbug.mydouyin.tv.ui.commentSessionKey
import dev.margbug.mydouyin.tv.ui.formatTime
import dev.margbug.mydouyin.tv.ui.hasTouchscreen
import dev.margbug.mydouyin.tv.ui.sleepTimerButtonLabel
import dev.margbug.mydouyin.tv.ui.theme.Glyph
import dev.margbug.mydouyin.tv.ui.theme.GlyphIcon
import dev.margbug.mydouyin.tv.ui.tvPointerClick
import dev.margbug.mydouyin.tv.ui.valueOrNull
import dev.margbug.mydouyin.tv.ui.CompactTouchWidth
import dev.margbug.mydouyin.tv.ui.phone.PhoneAudioPlayerScreen
import dev.margbug.mydouyin.tv.ui.phone.PhoneLongPlayerScreen
import dev.margbug.mydouyin.tv.ui.phone.PhoneShortFeedScreen
import dev.margbug.mydouyin.tv.ui.phone.ShortStageSlots
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import dev.margbug.mydouyin.tv.ui.theme.TvDims
import java.text.SimpleDateFormat
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Date
import java.util.Locale
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlin.math.abs
import kotlin.math.roundToInt

private val SIDE_PANEL = 320.dp
private val DOCK_PREFERRED_MAX = 280.dp
private val DOCK_MIN_WIDTH = 160.dp
private val RIGHT_PANEL_MIN_CONTENT = 240.dp
private val SIDE_GAP = 24.dp
private val OVERLAY_SCRIM_FADE = 48.dp

internal fun fittedVideoSize(maxWidth: Dp, maxHeight: Dp, videoAspect: Float): DpSize {
    val aspect = videoAspect.takeIf { it.isFinite() && it > 0f } ?: (16f / 9f)
    val width = minOf(maxWidth, maxHeight * aspect)
    return DpSize(width, minOf(maxHeight, width / aspect))
}

internal fun shortOverscanH(maxWidth: Dp): Dp = minOf(TvDims.overscanH, maxWidth * 0.05f)
internal fun shortOverscanV(maxHeight: Dp): Dp = minOf(TvDims.overscanV, maxHeight * 0.05f)

internal data class ShortStageLayout(
    val stageSize: DpSize,
    val surfaceSize: DpSize,
    val alignment: Alignment,
    val edgeH: Dp,
    val edgeV: Dp,
    val dockMaxWidth: Dp,
    val rightPanelWidth: Dp,
    val rightPanelStartPadding: Dp,
    val rightPanelOverlapsStage: Boolean,
)

/**
 * Unified stage & side-panel geometry for [ShortFeedScreen] across all TV/projector resolutions
 * (including 640x360dp, 853x480dp, 960x540dp) and video aspects (9:16, 3:4, 1:1, 16:9) (#267, #265).
 * The panels use the visible stage bounds, even when the video extends beyond them for center crop.
 */
internal fun shortStageLayout(
    maxWidth: Dp,
    maxHeight: Dp,
    videoAspect: Float,
    mode: VideoScaleMode = VideoScaleMode.FIT_CENTER,
): ShortStageLayout {
    val safeW = maxWidth.coerceAtLeast(1.dp)
    val safeH = maxHeight.coerceAtLeast(1.dp)
    val aspect = videoAspect.takeIf { it.isFinite() && it > 0f } ?: (16f / 9f)
    val surfaceSize = tvVideoSurfaceSize(safeW, safeH, aspect, mode)
    val stageSize = DpSize(minOf(safeW, surfaceSize.width), minOf(safeH, surfaceSize.height))
    val edgeH = shortOverscanH(safeW)
    val edgeV = shortOverscanV(safeH)
    val sideWidth = ((safeW - stageSize.width) / 2f).coerceAtLeast(0.dp)

    val dockMaxWidth = minOf(DOCK_PREFERRED_MAX, (safeW - edgeH * 2).coerceAtLeast(DOCK_MIN_WIDTH))

    val nonOverlapContent = sideWidth - edgeH - SIDE_GAP
    val rightPanelOverlapsStage = nonOverlapContent < RIGHT_PANEL_MIN_CONTENT
    val rightPanelStartPadding = if (rightPanelOverlapsStage) OVERLAY_SCRIM_FADE else SIDE_GAP
    val rightPanelWidth = if (rightPanelOverlapsStage) {
        val contentW = minOf(SIDE_PANEL, (safeW * 0.45f).coerceAtLeast(RIGHT_PANEL_MIN_CONTENT))
        minOf(safeW, contentW + edgeH + rightPanelStartPadding)
    } else {
        sideWidth
    }

    return ShortStageLayout(
        stageSize = stageSize,
        surfaceSize = surfaceSize,
        alignment = if (mode == VideoScaleMode.FIT_TOP) Alignment.TopCenter else Alignment.Center,
        edgeH = edgeH,
        edgeV = edgeV,
        dockMaxWidth = dockMaxWidth,
        rightPanelWidth = rightPanelWidth,
        rightPanelStartPadding = rightPanelStartPadding,
        rightPanelOverlapsStage = rightPanelOverlapsStage,
    )
}

internal const val SHORT_STAGE_COVER_TAG = "short_stage_cover"
internal const val SHORT_SLIDE_NEIGHBOR_TAG = "short_slide_neighbor"
internal const val DANMAKU_LAYER_TAG = "danmaku_layer"
internal const val SEAMLESS_LOADING_PILL_DELAY_MS = 350L

internal enum class ShortStageOverlay {
    /** Active video has rendered its first frame: expose the live surface. */
    NONE,
    /** In-series episode handoff holding the previous frame: never flash the series poster cover (#492). */
    SEAMLESS_LOADING,
    /** In-series episode handoff failed before first frame: dim held frame for error text without poster cover (#492). */
    SEAMLESS_ERROR,
    /** Switching to a different video or cold start before first frame: show opaque cover + loading hint. */
    LOADING,
    /** Switch/playback failed before first frame: show opaque cover + error message. */
    ERROR,
}

internal fun shortStageOverlay(
    session: PlaySession?,
    currentCardId: String?,
    switching: Boolean,
    renderedFirstFrame: Boolean,
    hasError: Boolean,
    preserveSeriesFrame: Boolean = false,
): ShortStageOverlay {
    val cardMismatch = session != null && currentCardId != null &&
        session.id != currentCardId && session.episodes.size <= 1
    val waitingForVideo = switching || session == null || cardMismatch || !renderedFirstFrame
    if (!waitingForVideo) return ShortStageOverlay.NONE
    val seamless = preserveSeriesFrame && session != null && session.episodes.size > 1 && !cardMismatch
    return when {
        hasError && seamless -> ShortStageOverlay.SEAMLESS_ERROR
        hasError -> ShortStageOverlay.ERROR
        seamless -> ShortStageOverlay.SEAMLESS_LOADING
        else -> ShortStageOverlay.LOADING
    }
}

/** The choices for [TvSettings.danmakuLines]: 0 fills the area, the rest hold a big screen to a few rows (#748). */
internal val DANMAKU_LINES = listOf(0, 2, 3, 4, 5, 6)

internal fun danmakuLinesLabel(lines: Int) = if (lines == 0) "自动" else "$lines 行"

/** The rows that fit in [heightPx], at most [maxLines] when it is set. */
internal fun danmakuLanes(heightPx: Float, lineHeightPx: Float, maxLines: Int): Int {
    val fit = (heightPx / lineHeightPx).toInt().coerceAtLeast(1)
    return if (maxLines > 0) minOf(fit, maxLines) else fit
}

/**
 * Canvas danmaku in the top [TvSettings.danmakuArea] of the video; only draw invalidates per frame.
 * [baseSp] is the TV's 22 sp unless a phone passes its compact size; [paused] holds the bullets still.
 */
@Composable
fun DanmakuLayer(
    pb: PlaybackController,
    settings: TvSettings,
    live: Boolean,
    modifier: Modifier = Modifier,
    baseSp: Float = 22f,
    paused: Boolean = false,
) {
    if (!settings.danmakuEnabled) return
    val session = pb.session ?: return
    if (!session.danmaku.supported) return
    var bullets by remember { mutableStateOf(emptyList<Bullet>()) }
    var now by remember { mutableLongStateOf(0L) }
    val measurer = rememberTextMeasurer(cacheSize = 256)
    val held by rememberUpdatedState(paused && !live)
    LaunchedEffect(session.sessionId, live) {
        // Every display frame (120 Hz where the screen runs it) on a smoothed clock, as iOS's engine.
        val smoother = DanmakuClockSmoother()
        while (true) {
            val frameNanos = withFrameNanos { it }
            val pos = when {
                live -> SystemClock.uptimeMillis()
                held -> pb.positionMs().also { smoother.reset() }
                else -> {
                    val rate = if (pb.isPlaying) pb.player?.playbackParameters?.speed ?: 1f else 0f
                    smoother.sample(pb.positionMs(), rate, frameNanos)
                }
            }
            if (!held) now = pos
            bullets = pb.danmaku.tick(pos, held)
        }
    }
    val baseSp = baseSp * settings.danmakuFontScale
    val opacity = settings.danmakuOpacity
    // Each bullet is laid out once while it is on screen; frames only move it.
    val layouts = remember(baseSp, opacity, LocalDensity.current) { HashMap<Bullet, TextLayoutResult>() }
    Canvas(modifier.fillMaxWidth().fillMaxHeight(settings.danmakuArea).clipToBounds().testTag(DANMAKU_LAYER_TAG)) {
        val lineH = baseSp.sp.toPx() * 1.45f
        pb.danmaku.laneCount = danmakuLanes(size.height, lineH, settings.danmakuLines)
        if (layouts.size > bullets.size) layouts.keys.retainAll(bullets.toHashSet())
        bullets.forEach { b ->
            val layout: TextLayoutResult = layouts.getOrPut(b) {
                measurer.measure(
                    b.text,
                    TextStyle(
                        color = Color(b.color).copy(alpha = opacity),
                        fontSize = (baseSp * (b.size / 25f).coerceIn(0.7f, 1.6f)).sp,
                        fontWeight = FontWeight.Medium,
                        shadow = Shadow(Color.Black.copy(alpha = 0.85f), Offset(1.5f, 1.5f), 3f),
                    ),
                )
            }
            val w = layout.size.width.toFloat()
            val x = when (b.kind) {
                BulletKind.SCROLL -> size.width - (now - b.startMs).toFloat() / pb.danmaku.scrollMs * (size.width + w)
                else -> (size.width - w) / 2f
            }
            drawText(layout, topLeft = Offset(x, b.lane * lineH))
        }
    }
}

/**
 * The current caption, its translation under it when the setting allows. TV draws shadowed text at
 * 24/18 sp; a phone passes compact sizes and [pillBackdrop] for a dark pill behind each line.
 */
@Composable
fun SubtitleLayer(
    pb: PlaybackController,
    settings: TvSettings,
    modifier: Modifier = Modifier,
    primarySp: Float = 24f,
    secondarySp: Float = 18f,
    pillBackdrop: Boolean = false,
) {
    val cues = pb.cues ?: return
    if (!settings.subtitlesEnabled) return
    var cue by remember { mutableStateOf<SubtitleDisplayCue?>(null) }
    LaunchedEffect(cues, settings.subtitlesBilingual) {
        while (true) {
            cue = cues.displayAt(pb.positionMs(), settings.subtitlesBilingual)
            delay(100)
        }
    }
    val shown = cue ?: return
    val backdrop = if (pillBackdrop) {
        Modifier.background(Color(0x99000000), RoundedCornerShape(6.dp)).padding(horizontal = 8.dp, vertical = 2.dp)
    } else Modifier
    Column(modifier, horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(if (pillBackdrop) 3.dp else 0.dp)) {
        listOfNotNull(shown.primary to true, shown.secondary?.let { it to false }).forEach { (line, primary) ->
            Text(
                line,
                modifier = backdrop,
                textAlign = TextAlign.Center,
                style = TextStyle(
                    fontSize = (if (primary) primarySp else secondarySp).times(settings.subtitleFontScale).sp,
                    color = if (primary) Color.White else Color(0xFFE5E5EA),
                    fontWeight = FontWeight.Medium,
                    shadow = if (pillBackdrop) null else Shadow(Color.Black, Offset(2f, 2f), 4f),
                ),
            )
        }
    }
}

internal fun shouldShowTvPlayerClock(
    mode: TvPlayerClockMode,
    chromeVisible: Boolean,
    cleanScreen: Boolean = false,
    rightDrawerOpen: Boolean = false,
): Boolean = !cleanScreen && !rightDrawerOpen && when (mode) {
    TvPlayerClockMode.OFF -> false
    TvPlayerClockMode.WITH_CONTROLS -> chromeVisible
    TvPlayerClockMode.ALWAYS -> true
}

@RequiresApi(26)
internal fun formatWallClockHm(epochMillis: Long, zoneId: ZoneId = ZoneId.systemDefault()): String =
    Instant.ofEpochMilli(epochMillis).atZone(zoneId).format(DateTimeFormatter.ofPattern("HH:mm", Locale.ROOT))

private fun localClockTime(now: Long): String = if (Build.VERSION.SDK_INT >= 26) {
    formatWallClockHm(now)
} else {
    SimpleDateFormat("HH:mm", Locale.ROOT).format(Date(now))
}

@Composable
private fun TvPlayerClockBadge(visible: Boolean, modifier: Modifier = Modifier) {
    AnimatedVisibility(visible, modifier, enter = fadeIn(), exit = fadeOut()) {
        var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
        LaunchedEffect(visible) {
            while (visible) {
                now = System.currentTimeMillis()
                delay(60_000L - now % 60_000L + 50L)
            }
        }
        Text(
            remember(now) { localClockTime(now) },
            modifier = Modifier.background(Color(0x88000000), RoundedCornerShape(10.dp))
                .padding(horizontal = 12.dp, vertical = 5.dp),
            style = MaterialTheme.typography.titleMedium.copy(fontFeatureSettings = "tnum"),
            color = Color.White,
            maxLines = 1,
        )
    }
}

/** Chrome is shown on key or pointer input and hides 4 s later while playing. */
@Composable
private fun rememberChromeVisible(vm: AppViewModel, pinned: Boolean): Boolean {
    var visible by remember { mutableStateOf(true) }
    LaunchedEffect(vm.playerInputTick, vm.playback.session?.sessionId, pinned, vm.playback.isPlaying) {
        visible = true
        if (!pinned && vm.playback.isPlaying) {
            delay(4_000)
            visible = false
        }
    }
    return visible
}

@Composable
internal fun Modifier.playerWheel(vm: AppViewModel, blocked: () -> Boolean): Modifier {
    val isBlocked by rememberUpdatedState(blocked)
    // Keep the cooldown across session changes caused by the wheel itself.
    return pointerInput(vm) {
        var lastKey: RemoteKey? = null
        var lastTime = 0L
        awaitPointerEventScope {
            while (true) {
                val event = awaitPointerEvent()
                if (event.type != PointerEventType.Scroll || isBlocked() || vm.sleepTimer.state.isExpired) continue
                val playing = when (val state = vm.remote) {
                    is RemoteState.ShortFeed -> state.phase == ShortPhase.FEED_PLAYING
                    is RemoteState.LongPlayer -> state.phase == LongPhase.Playing
                    else -> false
                }
                if (!playing) continue
                val change = event.changes.firstOrNull { it.type == PointerType.Mouse && !it.isConsumed } ?: continue
                val (x, y) = change.scrollDelta
                if (abs(y) < 0.05f || abs(x) > abs(y)) continue
                // Compose negates Android's AXIS_VSCROLL, so positive Y means next.
                val key = if (y > 0f) RemoteKey.DOWN else RemoteKey.UP
                if (key == lastKey && change.uptimeMillis - lastTime < 200L) continue
                if (vm.onKey(KeyInput(key))) {
                    change.consume()
                    lastKey = key
                    lastTime = change.uptimeMillis
                }
            }
        }
    }
}

@Composable
private fun Modifier.playerPointerInput(vm: AppViewModel): Modifier = pointerInput(vm) {
    awaitPointerEventScope {
        while (true) {
            val event = awaitPointerEvent()
            if ((event.type == PointerEventType.Enter || event.type == PointerEventType.Move) &&
                event.changes.any { it.type == PointerType.Mouse }
            ) vm.showPlayerChrome()
        }
    }
}.tvPointerClick(
    onClick = {
        vm.showPlayerChrome()
        vm.intent(UiIntent.PlayerSurfaceClick)
    },
    onLongClick = {
        if ((vm.remote as? RemoteState.ShortFeed)?.phase == ShortPhase.FEED_PLAYING && vm.playback.session?.isDouyinShortVideo == true) {
            vm.intent(UiIntent.OpenModal(ModalKind.CONTEXT_MENU))
        } else {
            vm.onKey(KeyInput(RemoteKey.MENU))
        }
    },
)

// ------------------------------------------------------------------ long video

@Composable
fun LongPlayerScreen(vm: AppViewModel, state: RemoteState.LongPlayer) {
    if (!LocalIsTv.current) {
        TouchLongPlayer(vm, state)
        return
    }
    val pb = vm.playback
    val session = pb.session
    val audio = audioStageInfo(session, vm.playOrigin, vm.sessionCoverUrl(session), pb.isPlaying, pb.buffering)
    val root = remember { FocusRequester() }
    val phase = state.phase
    val overlayBlocking = vm.remote is RemoteState.Modal || vm.sleepTimer.state.isExpired
    val context = LocalContext.current
    val sidebarPrefs = rememberTvLiveDanmakuSidebarPrefs(context)
    val sidebarSupported = state.live && audio == null && supportsTvLiveDanmakuSidebar(session)
    val sidebarOpen = sidebarSupported && sidebarPrefs.sidebarOpen
    val showFloatingDanmaku = shouldShowTvLiveFloatingDanmaku(sidebarOpen, sidebarPrefs.floatingOverlayWithSidebar)
    val toggleLiveSidebar: () -> Unit = {
        val opened = sidebarPrefs.toggleSidebar()
        if (opened && !vm.settings.danmakuEnabled) {
            vm.updateSettings { it.copy(danmakuEnabled = true) }
        }
    }
    // Where a pointer holds the seek bar, which keeps the chrome up until it lets go (#365).
    var pointerSeekMs by remember { mutableStateOf<Long?>(null) }
    BoxWithConstraints(
        Modifier.fillMaxSize().background(Color.Black)
            .focusRequester(root)
            .focusProperties {
                canFocus = !overlayBlocking
                onEnter = { if (overlayBlocking) cancelFocusChange() }
            }
            .focusable()
            .playerPointerInput(vm)
            .playerWheel(vm) { pointerSeekMs != null },
    ) {
        val sidebarWidth = tvLiveSidebarWidth(maxWidth)
        val chrome = rememberChromeVisible(vm, pinned = phase != LongPhase.Playing || !pb.isPlaying || pointerSeekMs != null)
        val panelOpen = phase == LongPhase.ChannelList || phase == LongPhase.BottomDrawer
        val showClock = shouldShowTvPlayerClock(vm.tvPlayerClockMode, chromeVisible = chrome || panelOpen)
        Row(Modifier.fillMaxSize()) {
            BoxWithConstraints(Modifier.weight(1f).fillMaxHeight().testTag(TV_LIVE_VIDEO_PANE_TAG)) {
                if (audio == null) {
                    PlayerSurface(pb, Modifier.align(Alignment.Center).size(fittedVideoSize(maxWidth, maxHeight, pb.videoAspect)))
                } else {
                    AudioPlayerStage(audio, vm.settings.oledPureBlack, Modifier.fillMaxSize())
                }
                if (showFloatingDanmaku) {
                    DanmakuLayer(pb, vm.settings, state.live, Modifier.align(Alignment.TopCenter).padding(top = TvDims.overscanV))
                }
                SubtitleLayer(pb, vm.settings, Modifier.align(Alignment.BottomCenter).padding(bottom = if (phase == LongPhase.BottomDrawer) 230.dp else 64.dp, start = 96.dp, end = 96.dp))
                if (session == null) {
                    if (audio == null) StatusMessage("正在解析播放地址…", Modifier.align(Alignment.Center))
                } else {
                    if (pb.buffering && audio == null) Text("缓冲中…", color = TvColors.textDim, modifier = Modifier.align(Alignment.Center))
                    pb.error?.let {
                        if (state.live && audio == null) {
                            LiveErrorOverlay(
                                message = it,
                                isTv = true,
                                onRetry = vm::reconnectLive,
                                modifier = Modifier.align(Alignment.Center),
                            )
                        } else {
                            val errMod = if (audio != null) {
                                Modifier.align(Alignment.BottomCenter)
                                    .padding(bottom = if (phase == LongPhase.BottomDrawer) 210.dp else 148.dp)
                                    .background(Color(0xD91A1210), RoundedCornerShape(12.dp))
                                    .padding(horizontal = 18.dp, vertical = 8.dp)
                            } else {
                                Modifier.align(Alignment.Center).padding(top = 60.dp)
                            }
                            Text(it, color = TvColors.danger, modifier = errMod)
                        }
                    }
                    FadingPanel(chrome && !panelOpen, Modifier.fillMaxSize()) {
                        PlayerChrome(
                            vm, session, state, pointerSeekMs,
                            liveSidebarOpen = sidebarOpen,
                            onToggleLiveSidebar = if (sidebarSupported) toggleLiveSidebar else null,
                        ) { pointerSeekMs = it }
                    }
                    TvPlayerClockBadge(showClock, Modifier.align(Alignment.TopEnd).padding(top = TvDims.overscanV, end = TvDims.overscanH))
                }
            }
            if (sidebarOpen) {
                TvLiveDanmakuSidebar(
                    items = resolveTvLiveDanmakuItems(pb),
                    danmakuEnabled = vm.settings.danmakuEnabled,
                    modifier = Modifier.width(sidebarWidth),
                )
            }
        }
        if (session == null) {
            if (phase == LongPhase.BottomDrawer) {
                LoadingPlayerDrawer(vm, Modifier.align(Alignment.BottomCenter))
            }
        } else {
            pb.sponsorSkip?.let { skip ->
                // 空降助手's skip just made (#758); OK takes it back (AppViewModel.sponsorUndoKey).
                Text(
                    "已跳过「${skip.label}」· 按 OK 撤销",
                    style = MaterialTheme.typography.labelLarge,
                    color = Color.White,
                    modifier = Modifier.align(Alignment.BottomEnd)
                        .padding(end = TvDims.overscanH, bottom = if (chrome) 132.dp else TvDims.overscanV)
                        .background(Color(0xB3000000), RoundedCornerShape(8.dp))
                        .padding(horizontal = 14.dp, vertical = 8.dp),
                )
            }
            when (phase) {
                LongPhase.BottomDrawer -> BottomDrawer(
                    vm, session, Modifier.align(Alignment.BottomCenter),
                    liveSidebarOpen = sidebarOpen,
                    onToggleLiveSidebar = if (sidebarSupported) toggleLiveSidebar else null,
                    floatingOverlayWithSidebar = sidebarPrefs.floatingOverlayWithSidebar,
                    onToggleFloatingOverlayWithSidebar = if (sidebarSupported) {
                        { sidebarPrefs.toggleFloatingOverlayWithSidebar() }
                    } else null,
                )
                LongPhase.ChannelList -> ChannelList(vm, Modifier.align(Alignment.CenterStart))
                else -> Unit
            }
        }
    }
    LaunchedEffect(phase == LongPhase.Playing || phase is LongPhase.SeekPreview, overlayBlocking) {
        if (!overlayBlocking && (phase == LongPhase.Playing || phase is LongPhase.SeekPreview)) {
            withFrameNanos { }
            runCatching { root.requestFocus() }
        }
    }
}

@Composable
private fun rememberPlaybackPosition(pb: PlaybackController, sessionId: String): Long {
    var pos by remember { mutableLongStateOf(0L) }
    LaunchedEffect(sessionId) {
        while (true) {
            pos = pb.positionMs()
            delay(250)
        }
    }
    return pos
}

private data class PlaybackProgress(val positionMs: Long, val durationMs: Long)

@Composable
private fun rememberPlaybackProgress(pb: PlaybackController, sessionId: String, seekRevision: Int = 0): PlaybackProgress {
    var progress by remember(sessionId) { mutableStateOf(PlaybackProgress(pb.positionMs(), pb.durationMs())) }
    LaunchedEffect(sessionId, seekRevision) {
        while (true) {
            progress = PlaybackProgress(pb.positionMs(), pb.durationMs())
            delay(250)
        }
    }
    return progress
}

@Composable
private fun TouchLongPlayer(vm: AppViewModel, state: RemoteState.LongPlayer) {
    val pb = vm.playback
    val session = pb.session
    if (session != null && session.source == Mode.XIMALAYA) {
        PhoneAudioPlayerScreen(vm, session)
        return
    }
    // A Ximalaya album still resolving keeps its audio stage rather than flashing the video player.
    val audio = audioStageInfo(session, vm.playOrigin, vm.sessionCoverUrl(session), pb.isPlaying, pb.buffering)
    if (session == null && audio != null) {
        Box(Modifier.fillMaxSize().background(Color.Black)) {
            AudioPlayerStage(audio, vm.settings.oledPureBlack, Modifier.matchParentSize())
        }
        return
    }
    PhoneLongPlayerScreen(vm, state)
}

internal data class AudioStageInfo(
    val albumTitle: String,
    val episodeTitle: String,
    val authorLine: String,
    val statusText: String,
    val episodeProgress: String,
    val coverUrl: String,
    val active: Boolean,
)

internal fun audioStageInfo(
    session: PlaySession?,
    origin: MediaCard?,
    coverUrl: String,
    isPlaying: Boolean,
    buffering: Boolean,
): AudioStageInfo? {
    val source = session?.source ?: origin?.source
    if (source != Mode.XIMALAYA) return null
    val album = session?.title?.takeIf { it.isNotBlank() }
        ?: origin?.title?.takeIf { it.isNotBlank() }
        ?: "喜马拉雅"
    val epFromList = session?.episodes?.firstOrNull { it.index == session.currentEpisodeIndex }?.title.orEmpty()
    val rawEp = session?.subtitle?.takeIf { it.isNotBlank() }
        ?: epFromList.takeIf { it.isNotBlank() }
        ?: origin?.subtitle?.takeIf { it.isNotBlank() }
            .orEmpty()
    val episode = if (rawEp == album) "" else rawEp
    val author = (session?.author?.takeIf { it.isNotBlank() } ?: origin?.author.orEmpty())
        .let { if (it.isNotBlank()) "主播 · $it" else "" }
    val status = when {
        session == null -> "正在解析音频…"
        buffering -> "缓冲中…"
        isPlaying -> "正在收听"
        else -> "已暂停"
    }
    val epProgress = if (session != null && session.episodes.size > 1) {
        val pos = session.episodes.indexOfFirst { it.index == session.currentEpisodeIndex }.takeIf { it >= 0 } ?: session.currentEpisodeIndex
        "第 ${pos + 1} / ${session.episodes.size} 集"
    } else {
        ""
    }
    return AudioStageInfo(
        albumTitle = album,
        episodeTitle = episode,
        authorLine = author,
        statusText = status,
        episodeProgress = epProgress,
        coverUrl = coverUrl,
        active = session != null && isPlaying && !buffering,
    )
}

@Composable
private fun AudioPlayerStage(info: AudioStageInfo, oledPureBlack: Boolean, modifier: Modifier = Modifier) {
    val coral = Color(0xFFF86442)
    BoxWithConstraints(modifier.background(Color(0xFF0A0706))) {
        if (!oledPureBlack && info.coverUrl.isNotEmpty()) {
            Cover(info.coverUrl, Modifier.fillMaxSize().blur(56.dp), alpha = 0.28f)
        }
        val glowPeak = if (oledPureBlack) Color(0x2BF86442) else Color(0x47F86442)
        val glowMid = if (oledPureBlack) Color(0x12F86442) else Color(0x1FF86442)
        Canvas(Modifier.fillMaxSize()) {
            val radius = maxOf(size.width, size.height) * 0.62f
            drawRect(
                Brush.radialGradient(
                    colors = listOf(glowPeak, glowMid, Color.Transparent),
                    center = Offset(size.width * 0.36f, size.height * 0.48f),
                    radius = radius.coerceAtLeast(1f),
                ),
            )
            drawRect(
                Brush.verticalGradient(
                    0f to Color(0xB8050404),
                    0.45f to Color(0x30050404),
                    1f to Color(0xD9050404),
                ),
            )
        }
        val wide = maxWidth >= 540.dp && maxHeight >= 300.dp
        if (wide) {
            val artSize = minOf(188.dp, maxHeight * 0.36f).coerceAtLeast(112.dp)
            Row(
                Modifier.align(Alignment.Center)
                    .then(if (LocalIsTv.current) Modifier else Modifier.safeDrawingPadding())
                    .padding(horizontal = if (LocalIsTv.current) TvDims.overscanH + 24.dp else 32.dp)
                    .widthIn(max = 760.dp),
                horizontalArrangement = Arrangement.spacedBy(28.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                AudioArtworkCard(info.coverUrl, artSize, showVinyl = true)
                Column(Modifier.weight(1f, fill = false), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    AudioStatusRow(info, coral)
                    Text(
                        info.albumTitle,
                        style = MaterialTheme.typography.headlineMedium,
                        color = Color.White,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (info.episodeTitle.isNotEmpty()) {
                        Text(
                            info.episodeTitle,
                            style = MaterialTheme.typography.titleLarge,
                            color = Color(0xFFFFD8C9),
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    if (info.authorLine.isNotEmpty()) {
                        Text(
                            info.authorLine,
                            style = MaterialTheme.typography.bodyLarge,
                            color = TvColors.textDim,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        } else {
            val artSize = minOf(212.dp, maxWidth * 0.54f, maxHeight * 0.34f).coerceAtLeast(108.dp)
            Column(
                Modifier.align(Alignment.Center).safeDrawingPadding().padding(horizontal = 28.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                AudioArtworkCard(info.coverUrl, artSize, showVinyl = false)
                AudioStatusRow(info, coral)
                Text(
                    info.albumTitle,
                    style = MaterialTheme.typography.titleLarge,
                    color = Color.White,
                    textAlign = TextAlign.Center,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                if (info.episodeTitle.isNotEmpty()) {
                    Text(
                        info.episodeTitle,
                        style = MaterialTheme.typography.titleMedium,
                        color = Color(0xFFFFD8C9),
                        textAlign = TextAlign.Center,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (info.authorLine.isNotEmpty()) {
                    Text(
                        info.authorLine,
                        style = MaterialTheme.typography.bodyMedium,
                        color = TvColors.textDim,
                        textAlign = TextAlign.Center,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

@Composable
private fun AudioStatusRow(info: AudioStageInfo, coral: Color) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(
            Modifier
                .background(if (info.active) Color(0x2EF86442) else Color(0x22FFFFFF), RoundedCornerShape(50))
                .border(1.dp, if (info.active) Color(0x73F86442) else Color(0x2EFFFFFF), RoundedCornerShape(50))
                .padding(horizontal = 12.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            GlyphIcon(if (info.active) Glyph.Play else Glyph.Pause, if (info.active) coral else TvColors.textDim, size = 12.dp)
            Text(
                info.statusText,
                style = MaterialTheme.typography.labelMedium,
                color = if (info.active) Color.White else TvColors.textDim,
            )
        }
        if (info.episodeProgress.isNotEmpty()) {
            Text(info.episodeProgress, style = MaterialTheme.typography.labelLarge, color = TvColors.textDim)
        }
    }
}

@Composable
private fun AudioArtworkCard(coverUrl: String, artSize: Dp, showVinyl: Boolean) {
    val shape = RoundedCornerShape(20.dp)
    Box(Modifier.width(if (showVinyl) artSize * 1.2f else artSize).height(artSize)) {
        if (showVinyl) {
            Canvas(Modifier.size(artSize * 0.92f).align(Alignment.CenterEnd)) {
                val r = size.minDimension / 2f
                drawCircle(Color(0xFF151212), r)
                drawCircle(Color(0x24FFFFFF), r, style = Stroke(1.dp.toPx()))
                listOf(0.82f, 0.68f, 0.54f).forEach { ring ->
                    drawCircle(Color(0x16FFFFFF), r * ring, style = Stroke(1.dp.toPx()))
                }
                drawCircle(Color(0xFFF86442), r * 0.30f)
                drawCircle(Color(0xFF0C0908), r * 0.09f)
            }
        }
        Box(
            Modifier.size(artSize)
                .align(Alignment.CenterStart)
                .clip(shape)
                .background(Brush.linearGradient(listOf(Color(0xFF38160E), Color(0xFF170B09))))
                .border(1.dp, Color(0x33FFFFFF), shape),
        ) {
            XimalayaArtworkFallback(Modifier.fillMaxSize())
            if (coverUrl.isNotBlank() && LocalImageLoader.current != null) {
                Cover(coverUrl, Modifier.fillMaxSize())
            }
        }
    }
}

@Composable
private fun XimalayaArtworkFallback(modifier: Modifier = Modifier) {
    Canvas(modifier) {
        val unit = size.minDimension
        val cx = size.width / 2f
        val cy = size.height / 2f
        drawCircle(Color(0x2EF86442), radius = unit * 0.36f, center = Offset(cx, cy))
        val archR = unit * 0.22f
        val archTopY = cy - archR * 0.92f
        drawArc(
            color = Color(0xFFF86442),
            startAngle = 180f,
            sweepAngle = 180f,
            useCenter = false,
            topLeft = Offset(cx - archR, archTopY),
            size = Size(archR * 2f, archR * 2f),
            style = Stroke(width = unit * 0.055f, cap = StrokeCap.Round),
        )
        val cupW = unit * 0.095f
        val cupH = unit * 0.21f
        val cupY = cy - unit * 0.01f
        val cupCorner = CornerRadius(cupW / 2f)
        drawRoundRect(Color(0xFFF86442), Offset(cx - archR - cupW / 2f, cupY), Size(cupW, cupH), cupCorner)
        drawRoundRect(Color(0xFFF86442), Offset(cx + archR - cupW / 2f, cupY), Size(cupW, cupH), cupCorner)
        val barStroke = unit * 0.048f
        val barGap = unit * 0.085f
        drawLine(Color(0xEBFFFFFF), Offset(cx - barGap, cy + unit * 0.03f), Offset(cx - barGap, cy + unit * 0.14f), barStroke, StrokeCap.Round)
        drawLine(Color.White, Offset(cx, cy - unit * 0.03f), Offset(cx, cy + unit * 0.20f), barStroke, StrokeCap.Round)
        drawLine(Color(0xEBFFFFFF), Offset(cx + barGap, cy + unit * 0.03f), Offset(cx + barGap, cy + unit * 0.14f), barStroke, StrokeCap.Round)
    }
}

@Composable
private fun PlayerChrome(
    vm: AppViewModel,
    s: PlaySession,
    state: RemoteState.LongPlayer,
    pointerSeekMs: Long?,
    liveSidebarOpen: Boolean = false,
    onToggleLiveSidebar: (() -> Unit)? = null,
    onPointerSeek: (Long?) -> Unit,
) {
    val pb = vm.playback
    val pos = rememberPlaybackPosition(pb, s.sessionId)
    val dur = pb.durationMs()
    val preview = (state.phase as? LongPhase.SeekPreview)?.offsetSec
    val seekPreview by rememberSeekPreview(vm.client, s.seekPreviewEndpoint)
    Box(Modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxWidth().background(Brush.verticalGradient(listOf(Color(0xCC000000), Color.Transparent)))
                .padding(horizontal = TvDims.overscanH, vertical = TvDims.overscanV)
                .padding(end = if (vm.tvPlayerClockMode == TvPlayerClockMode.OFF) 0.dp else 96.dp),
        ) {
            Text(s.title, style = MaterialTheme.typography.headlineSmall, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val sub = listOf(s.subtitle, s.author).filter { it.isNotEmpty() }.joinToString(" · ")
            if (sub.isNotEmpty()) Text(sub, style = MaterialTheme.typography.bodyMedium, color = TvColors.textDim)
        }
        Column(
            Modifier.align(Alignment.BottomCenter).fillMaxWidth().background(BottomScrim)
                .padding(start = TvDims.overscanH, end = TvDims.overscanH, bottom = TvDims.overscanV, top = 40.dp),
        ) {
            if (s.isLive) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("直播中", color = TvColors.danger, style = MaterialTheme.typography.titleSmall)
                    if (vm.sleepTimer.state.isActive) {
                        Text("  ${sleepTimerButtonLabel(vm.sleepTimer.state)}", style = MaterialTheme.typography.labelLarge, color = LocalAccent.current)
                    }
                }
            } else {
                val shown = pointerSeekMs ?: if (preview != null) (pos + preview * 1000L).coerceIn(0, dur.coerceAtLeast(0)) else pos
                if ((preview != null || pointerSeekMs != null) && seekPreview != null) {
                    // The frame rides above the bar where the seek would land (#758: YouTube's storyboards too).
                    BoxWithConstraints(Modifier.fillMaxWidth()) {
                        val frameWidth = 240.dp
                        val at = (shown.toFloat() / dur.coerceAtLeast(1)).coerceIn(0f, 1f)
                        SeekPreviewThumb(seekPreview, shown, Modifier.padding(bottom = 8.dp).offset(x = (maxWidth - frameWidth) * at), frameWidth)
                    }
                }
                if (preview != null) {
                    Text(
                        "${if (preview >= 0) "+" else ""}${preview}s › ${formatTime(shown / 1000)}",
                        style = MaterialTheme.typography.headlineSmall,
                        color = LocalAccent.current,
                    )
                }
                // An air mouse can press or drag anywhere on the bar, its 32 dp a wide target for a
                // shaky pointer; it thickens and shows its thumb while the pointer is on it (#365).
                val hover = remember { MutableInteractionSource() }
                val lit = hover.collectIsHoveredAsState().value || pointerSeekMs != null
                val accent = LocalAccent.current
                val fraction = (shown.toFloat() / dur.coerceAtLeast(1)).coerceIn(0f, 1f)
                Canvas(Modifier.fillMaxWidth().height(32.dp).hoverable(hover).seekBarInput(dur, 0.dp, onPointerSeek, pb::seekTo)) {
                    val thick = (if (lit) 6.dp else 4.dp).toPx()
                    val top = center.y - thick / 2
                    val corner = CornerRadius(thick / 2)
                    drawRoundRect(Color(0x44FFFFFF), Offset(0f, top), Size(size.width, thick), corner)
                    drawRoundRect(accent, Offset(0f, top), Size(size.width * fraction, thick), corner)
                    if (vm.skipsSponsors(s)) drawSkipSegments(s.skipSegments, dur, thick)
                    drawChapterMarks(s.chapters, dur)
                    if (lit) drawCircle(accent, 8.dp.toPx(), Offset(size.width * fraction, center.y))
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("${formatTime(shown / 1000)} / ${formatTime(dur / 1000)}", style = MaterialTheme.typography.labelLarge, color = Color.White)
                    s.chapters.getOrNull(s.chapters.activeChapterIndex(shown))?.let {
                        Text(" · ${it.title}", Modifier.weight(1f, fill = false), style = MaterialTheme.typography.labelLarge, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    if (pb.speed != 1f) Text("  ${pb.speed}×", style = MaterialTheme.typography.labelLarge, color = LocalAccent.current)
                    if (!pb.isPlaying) Text("  已暂停", style = MaterialTheme.typography.labelLarge, color = TvColors.textDim)
                    if (vm.sleepTimer.state.isActive) {
                        Text("  ${sleepTimerButtonLabel(vm.sleepTimer.state)}", style = MaterialTheme.typography.labelLarge, color = LocalAccent.current)
                    }
                }
            }
            Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(18.dp)) {
                if (s.isLive) {
                    if ((vm.liveList?.flat?.size ?: 0) > 1) KeyHint("上/下", "换台")
                    KeyHint("OK / 左右", "频道列表") { vm.onKey(KeyInput(RemoteKey.LEFT)) }
                    KeyHint("长按 OK / 菜单", "播放设置") { vm.onKey(KeyInput(RemoteKey.MENU)) }
                    if (supportsTvLiveDanmakuSidebar(s) && onToggleLiveSidebar != null) {
                        Box(Modifier.testTag(TV_LIVE_SIDEBAR_CHROME_TOGGLE_TAG)) {
                            KeyHint("弹", tvLiveSidebarToggleLabel(liveSidebarOpen)) { onToggleLiveSidebar() }
                        }
                    }
                } else {
                    KeyHint("左/右", "快退快进 · 按住加速")
                    KeyHint("OK", if (pb.isPlaying) "暂停" else "继续播放") { vm.onKey(KeyInput(RemoteKey.PLAY_PAUSE)) }
                    if (vm.tvUpDownKeyBehavior == TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR) {
                        KeyHint("上/下 / 菜单", "功能栏") { vm.onKey(KeyInput(RemoteKey.MENU)) }
                    } else {
                        if (s.episodes.size > 1) KeyHint("上/下", "上下集")
                        else if ((vm.playbackQueue?.cards?.size ?: 0) > 1) KeyHint("上/下", "切换视频")
                        KeyHint("长按 OK / 菜单", "播放设置") { vm.onKey(KeyInput(RemoteKey.MENU)) }
                    }
                }
            }
        }
    }
}

internal enum class DrawerTab(val label: String) {
    EPISODES("选集"), COLLECTION("合集"), ROUTES("线路"), CHAPTERS("章节"), QUALITY("画质"), AUDIO_QUALITY("音质"), AUDIO_TRACK("音轨"), SPEED("倍速"), SUBTITLES("字幕"), DANMAKU("弹幕"), SKIP("片头片尾"), INTRO("简介"), COMMENTS("评论"), INTERACT("互动"), SLEEP("定时");

    fun labelFor(source: Mode): String = when {
        source == Mode.XIMALAYA && this == ROUTES -> "选集区间"
        source == Mode.XIMALAYA && this == QUALITY -> "音质"
        else -> label
    }
}

internal fun canShowLongComments(session: PlaySession): Boolean =
    session.source == Mode.BILI && !session.isLive

internal fun commentTabLabel(commentCount: Long): String =
    if (commentCount > 0) "评论 $commentCount" else "评论"

internal fun shouldLoadMoreComments(
    lastVisibleIndex: Int,
    itemCount: Int,
    hasMore: Boolean,
    loadingMore: Boolean,
): Boolean = hasMore && !loadingMore && itemCount > 0 && lastVisibleIndex >= itemCount - 3

internal fun canOpenPlayerDetail(session: PlaySession?, card: MediaCard?): Boolean {
    val source = session?.source ?: card?.source ?: return false
    if (session?.isLive == true || card?.isLive == true || source == Mode.LIVE) return false
    return (session?.episodes?.size ?: 0) > 1 ||
        (card?.totalEpisodes ?: 0) > 1 ||
        source == Mode.HONGGUO ||
        source == Mode.TVBOX ||
        source == Mode.RENREN ||
        source == Mode.FANQIE ||
        source == Mode.XIMALAYA ||
        source == Mode.DONGPIAN
}

private const val BILI_SEASON_ROUTE = "season"

/** A Bili video in a 合集 the core listed: 合集 gets a tab of its own rather than a place behind 线路 (#699). */
internal fun hasBiliCollectionTab(s: PlaySession): Boolean =
    s.source == Mode.BILI && s.routes.size == 2 &&
        s.routes.any { it.id == BILI_SEASON_ROUTE && (it.active || it.episodes.isNotEmpty()) }

/** The list behind 选集 or 合集: [current] is the playing position (-1 for none), [routeId] set when it is not the playing route. */
internal data class DrawerEpisodes(val episodes: List<Episode>, val current: Int, val routeId: String? = null)

/** With a Bili 合集, 选集 always lists the 分P and 合集 the collection, whichever of the two plays. */
internal fun drawerEpisodes(s: PlaySession, tab: DrawerTab): DrawerEpisodes {
    val playing = DrawerEpisodes(s.episodes, currentEpisodeListIndex(s.episodes, s.currentEpisodeIndex))
    if (!hasBiliCollectionTab(s)) return playing
    val collection = tab == DrawerTab.COLLECTION
    val route = s.routes.first { (it.id == BILI_SEASON_ROUTE) == collection }
    if (route.active) return playing
    val now = s.episodes.firstOrNull { it.index == s.currentEpisodeIndex }
    // The 合集 knows the playing video by BVID, the 分P list the playing part by CID.
    val current = route.episodes.indexOfFirst { if (collection) it.id == s.id else it.ref != 0L && it.ref == now?.ref }
    return DrawerEpisodes(route.episodes, current, route.id)
}

/** [touch] adds the phone-only tabs: 简介 is read and copied by hand, not with a remote. */
internal fun drawerTabs(
    s: PlaySession,
    touch: Boolean = false,
    embeddedAudioTracks: List<dev.margbug.mydouyin.tv.core.QualityOption> = emptyList(),
) = buildList {
    if (hasBiliCollectionTab(s)) {
        if (drawerEpisodes(s, DrawerTab.EPISODES).episodes.size > 1) add(DrawerTab.EPISODES)
        add(DrawerTab.COLLECTION)
    } else {
        if (s.episodes.size > 1) add(DrawerTab.EPISODES)
        if (s.routes.size > 1) add(DrawerTab.ROUTES)
    }
    if (!s.isLive && s.chapters.isNotEmpty()) add(DrawerTab.CHAPTERS)
    if (s.qualities.isNotEmpty()) add(DrawerTab.QUALITY)
    if (s.audioQualities.isNotEmpty()) add(DrawerTab.AUDIO_QUALITY)
    if (s.audioTracks.size > 1 || embeddedAudioTracks.size > 1) add(DrawerTab.AUDIO_TRACK)
    if (!s.isLive) add(DrawerTab.SPEED)
    if (s.subtitles.isNotEmpty()) add(DrawerTab.SUBTITLES)
    if (s.danmaku.supported) add(DrawerTab.DANMAKU)
    if (s.skipIntroSec > 0 || s.skipOutroSec > 0) add(DrawerTab.SKIP)
    if ((touch || s.isLive) && s.description.isNotBlank()) add(DrawerTab.INTRO)
    if (canShowLongComments(s)) add(DrawerTab.COMMENTS)
    if (s.cover.isNotBlank() || s.actions.canLike || s.actions.canCollect || s.actions.canFollow ||
        (s.source == Mode.DOUYIN && s.authorId.isNotEmpty()) ||
        canOpenPlayerDetail(s, null)
    ) add(DrawerTab.INTERACT)
    add(DrawerTab.SLEEP)
}

/** Closes the TV bottom drawer when ↑/↓ hits its vertical edge in toggle-control-bar mode (#1316). */
private fun Modifier.bottomDrawerVerticalEdgeDismiss(
    enabled: Boolean,
    focusManager: androidx.compose.ui.focus.FocusManager,
    onEdge: () -> Unit,
): Modifier = if (!enabled) {
    this
} else {
    onKeyEvent { e ->
        if (e.type != KeyEventType.KeyDown) return@onKeyEvent false
        val direction = when (e.key) {
            Key.DirectionUp -> FocusDirection.Up
            Key.DirectionDown -> FocusDirection.Down
            else -> return@onKeyEvent false
        }
        if (!focusManager.moveFocus(direction) && e.nativeKeyEvent.repeatCount == 0) {
            onEdge()
        }
        true
    }
}

@Composable
private fun LoadingPlayerDrawer(vm: AppViewModel, modifier: Modifier) {
    val isTv = LocalIsTv.current
    val first = remember { FocusRequester() }
    val focusManager = LocalFocusManager.current
    val canToggleByUpDown = isTv &&
        (vm.remote as? RemoteState.LongPlayer)?.live == false &&
        vm.tvUpDownKeyBehavior == TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR
    BackHandler { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
    val focusTrap = if (isTv) {
        Modifier.focusProperties { onExit = { cancelFocusChange() } }.focusGroup()
    } else Modifier
    Row(
        modifier
            .fillMaxWidth()
            .background(Brush.verticalGradient(listOf(Color.Transparent, Color(0xF2000000), Color.Black)))
            .padding(
                start = if (isTv) TvDims.overscanH else 16.dp,
                end = if (isTv) TvDims.overscanH else 16.dp,
                bottom = if (isTv) TvDims.overscanV else 16.dp,
                top = 36.dp,
            )
            .bottomDrawerVerticalEdgeDismiss(canToggleByUpDown, focusManager) { vm.intent(UiIntent.BottomDrawerEdge) }
            .then(focusTrap),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        PillButton(
            sleepTimerButtonLabel(vm.sleepTimer.state),
            vm::openSleepTimerModal,
            if (isTv) Modifier.focusRequester(first) else Modifier,
            selected = vm.sleepTimer.state.isActive,
        )
        PillButton("切换平台", vm::openModePickerFromContextMenu)
    }
    if (isTv) LaunchedEffect(Unit) {
        withFrameNanos { }
        runCatching { first.requestFocus() }
    }
}

@Composable
private fun LiveErrorOverlay(
    message: String,
    isTv: Boolean,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(
        modifier
            .background(Color(0xD9141414), RoundedCornerShape(16.dp))
            .padding(horizontal = 24.dp, vertical = 18.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(message, color = TvColors.danger, fontSize = 16.sp)
        if (isTv) {
            Text("按确认键重新连接", color = TvColors.textDim, fontSize = 13.sp)
        }
        PillButton("重试", onRetry)
    }
}

/** Resolves the list position in [episodes] matching [currentEpisodeIndex], defaulting to 0. */
internal fun currentEpisodeListIndex(episodes: List<Episode>, currentEpisodeIndex: Int): Int {
    if (episodes.isEmpty()) return 0
    return episodes.indexOfFirst { it.index == currentEpisodeIndex }.coerceAtLeast(0)
}

@Composable
private fun BottomDrawer(
    vm: AppViewModel,
    s: PlaySession,
    modifier: Modifier,
    initialTab: DrawerTab? = null,
    liveSidebarOpen: Boolean = false,
    onToggleLiveSidebar: (() -> Unit)? = null,
    floatingOverlayWithSidebar: Boolean = false,
    onToggleFloatingOverlayWithSidebar: (() -> Unit)? = null,
) {
    val isTv = LocalIsTv.current
    val pb = vm.playback
    val focusManager = LocalFocusManager.current
    val canToggleByUpDown = isTv && !s.isLive && vm.tvUpDownKeyBehavior == TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR
    val effectiveAudioTracks = if (s.audioTracks.size > 1) s.audioTracks else pb.embeddedAudioTracks
    val tabs = drawerTabs(s, touch = !isTv, embeddedAudioTracks = pb.embeddedAudioTracks)
    var tab by rememberSaveable { mutableStateOf(initialTab ?: tabs.firstOrNull() ?: DrawerTab.SPEED) }
    val activeTab = tab.takeIf { it in tabs } ?: tabs.firstOrNull() ?: DrawerTab.SPEED
    val first = remember { FocusRequester() }
    val currentEpisodeFocus = remember { FocusRequester() }
    val commentsFocus = remember { FocusRequester() }
    var episodeFocusTick by remember { mutableIntStateOf(0) }
    var focusChapter by remember { mutableStateOf(false) }
    var commentsFocusTick by remember { mutableIntStateOf(0) }
    fun picked() = vm.intent(UiIntent.PickedFromList)
    BackHandler { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
    val padding = if (isTv) {
        Modifier.padding(start = TvDims.overscanH, end = TvDims.overscanH, bottom = TvDims.overscanV, top = 36.dp)
    } else {
        Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(start = 16.dp, end = 16.dp, bottom = 16.dp, top = 36.dp)
    }
    val focusTrap = if (isTv) {
        Modifier.focusProperties { onExit = { cancelFocusChange() } }.focusGroup()
    } else Modifier
    val touchTapAbsorb = if (!isTv) Modifier.pointerInput(Unit) { detectTapGestures {} } else Modifier
    Column(
        modifier
            .fillMaxWidth()
            .background(Brush.verticalGradient(listOf(Color.Transparent, Color(0xF2000000), Color.Black)))
            .then(touchTapAbsorb)
            .then(padding)
            .bottomDrawerVerticalEdgeDismiss(canToggleByUpDown, focusManager) { vm.intent(UiIntent.BottomDrawerEdge) }
            .then(focusTrap),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (isTv && !s.isLive) {
            LazyRow(
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                contentPadding = PaddingValues(4.dp),
                modifier = Modifier.focusRestorer(),
            ) {
                if (s.episodes.size > 1) {
                    item(key = "prev-episode") {
                        PillButton("上一集", { if (vm.stepEpisode(-1)) picked() }, leading = Glyph.Rewind)
                    }
                    item(key = "next-episode") {
                        PillButton("下一集", { if (vm.stepEpisode(+1)) picked() }, leading = Glyph.FastForward)
                    }
                }
                item(key = "up-down-key-behavior") {
                    PillButton(
                        "上下键：${vm.tvUpDownKeyBehavior.shortLabel}",
                        vm::cycleTvUpDownKeyBehavior,
                        selected = vm.tvUpDownKeyBehavior == TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR,
                    )
                }
            }
        }
        LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp), contentPadding = PaddingValues(4.dp), modifier = if (isTv) Modifier.focusRestorer(first) else Modifier) {
            items(tabs) { t ->
                val text = when (t) {
                    DrawerTab.COMMENTS -> commentTabLabel(s.actions.commentCount)
                    DrawerTab.SLEEP -> sleepTimerButtonLabel(vm.sleepTimer.state)
                    else -> t.labelFor(s.source)
                }
                PillButton(
                    text,
                    {
                        tab = t
                        if (t == DrawerTab.EPISODES || t == DrawerTab.COLLECTION) episodeFocusTick++
                        focusChapter = isTv && t == DrawerTab.CHAPTERS
                        if (t == DrawerTab.COMMENTS) commentsFocusTick++
                    },
                    if (isTv && t == tabs.first()) Modifier.focusRequester(first) else Modifier,
                    selected = t == activeTab,
                    onFocus = { if (it) tab = t },
                )
            }
            if (s.isLive && supportsTvLiveDanmakuSidebar(s) && onToggleLiveSidebar != null) {
                item(key = "live-danmaku-sidebar") {
                    PillButton(
                        text = tvLiveSidebarToggleLabel(liveSidebarOpen),
                        onClick = { onToggleLiveSidebar(); picked() },
                        modifier = Modifier.testTag(TV_LIVE_SIDEBAR_TOGGLE_TAG),
                        selected = liveSidebarOpen,
                    )
                }
            }
            if (s.isLive) {
                item(key = "reconnect-live") {
                    PillButton("刷新重连", { vm.reconnectLive(); picked() })
                }
            }
            item(key = "switch-mode") {
                PillButton("切换平台", vm::openModePickerFromContextMenu)
            }
        }
        if (activeTab == DrawerTab.EPISODES || activeTab == DrawerTab.COLLECTION) {
            val list = drawerEpisodes(s, activeTab)
            val currentEpPos = list.current.coerceAtLeast(0)
            val episodeListState = rememberLazyListState(initialFirstVisibleItemIndex = currentEpPos)
            LaunchedEffect(s.sessionId, activeTab, currentEpPos, episodeFocusTick) {
                if (list.episodes.isEmpty()) return@LaunchedEffect
                episodeListState.scrollToItem(currentEpPos)
                if (isTv) {
                    repeat(3) {
                        withFrameNanos { }
                        if (runCatching { currentEpisodeFocus.requestFocus() }.getOrDefault(false)) {
                            return@LaunchedEffect
                        }
                    }
                }
            }
            LazyRow(
                state = episodeListState,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                contentPadding = PaddingValues(4.dp),
                modifier = if (isTv) Modifier.focusRestorer(currentEpisodeFocus) else Modifier,
            ) {
                itemsIndexed(list.episodes, key = { i, ep -> "${activeTab.name}:${ep.index}:$i" }) { pos, ep ->
                    PillButton(
                        ep.title.ifEmpty { "第${ep.index + 1}集" },
                        {
                            val route = list.routeId
                            if (route == null) vm.playEpisode(ep.index) else vm.playRouteEpisode(route, ep)
                            picked()
                        },
                        modifier = if (isTv && pos == currentEpPos) Modifier.focusRequester(currentEpisodeFocus) else Modifier,
                        selected = pos == list.current,
                        watched = ep.watched,
                    )
                }
            }
        } else if (activeTab == DrawerTab.CHAPTERS) {
            val active = s.chapters.activeChapterIndex(rememberPlaybackPosition(pb, s.sessionId))
            val target = active.coerceAtLeast(0)
            val list = rememberLazyListState(initialFirstVisibleItemIndex = target)
            val focus = remember { FocusRequester() }
            if (focusChapter) LaunchedEffect(target) {
                list.scrollToItem(target)
                withFrameNanos { }
                focus.requestFocus()
                focusChapter = false
            }
            LazyColumn(
                state = list, modifier = Modifier.fillMaxWidth().fillMaxHeight(0.42f),
                verticalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(4.dp),
            ) {
                itemsIndexed(s.chapters) { i, chapter ->
                    val focusTarget = if (isTv && i == target) Modifier.focusRequester(focus) else Modifier
                    PillButton(
                        "${formatTime(chapter.startSec.toLong())}  ${chapter.title}",
                        { pb.seekTo(chapter.startSec * 1000L); picked() },
                        modifier = focusTarget.fillMaxWidth().semantics { selected = i == active },
                        selected = i == active,
                    )
                }
            }
        } else if (activeTab == DrawerTab.COMMENTS) {
            val portrait = LocalConfiguration.current.orientation == Configuration.ORIENTATION_PORTRAIT
            CommentsListContent(
                vm = vm,
                session = s,
                isTv = isTv,
                modifier = Modifier
                    .fillMaxWidth()
                    .fillMaxHeight(if (!isTv && portrait) 0.52f else 0.46f),
                firstFocus = if (isTv) commentsFocus else null,
                focusFirstTick = commentsFocusTick,
            )
        } else if (activeTab == DrawerTab.INTRO) {
            VideoDescription(
                s.description,
                Modifier.fillMaxWidth().heightIn(max = (LocalConfiguration.current.screenHeightDp * 0.46f).dp),
            )
        } else {
            LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp), contentPadding = PaddingValues(4.dp), modifier = if (isTv) Modifier.focusRestorer() else Modifier) {
                when (activeTab) {
                    DrawerTab.EPISODES, DrawerTab.COLLECTION, DrawerTab.CHAPTERS, DrawerTab.COMMENTS, DrawerTab.INTRO -> Unit
                    DrawerTab.ROUTES -> itemsIndexed(s.routes, key = { i, r -> "${r.id}:$i" }) { _, r -> PillButton(r.name, { vm.switchRoute(r.id); picked() }, selected = r.active) }
                    DrawerTab.QUALITY -> itemsIndexed(s.qualities, key = { i, q -> "${q.id}:$i" }) { _, q -> PillButton(q.label, { vm.switchQuality(q.id); picked() }, selected = q.active) }
                    DrawerTab.AUDIO_QUALITY -> itemsIndexed(s.audioQualities, key = { i, q -> "${q.id}:$i" }) { _, q -> PillButton(q.label, { if (!q.active) vm.switchAudioQuality(q.id); picked() }, selected = q.active) }
                    DrawerTab.AUDIO_TRACK -> itemsIndexed(effectiveAudioTracks, key = { i, t -> "${t.id}:$i" }) { _, t -> PillButton(t.label, { if (!t.active) vm.switchAudioTrack(t.id); picked() }, selected = t.active) }
                    DrawerTab.SPEED -> items(PlaybackController.SPEEDS) { sp ->
                        PillButton(speedText(sp), { pb.setPlaybackSpeed(sp); picked() }, selected = pb.speed == sp)
                    }
                    DrawerTab.SUBTITLES -> {
                        item { PillButton("关闭", { vm.updateSettings { it.copy(subtitlesEnabled = false) }; pb.selectSubtitle(null) }, selected = pb.subtitleId == null) }
                        itemsIndexed(s.subtitles, key = { i, t -> "${t.id}:$i" }) { _, t ->
                            PillButton(t.label, { vm.updateSettings { it.copy(subtitlesEnabled = true) }; pb.selectSubtitle(t) }, selected = pb.subtitleId == t.id)
                        }
                        item { PillButton(if (vm.settings.subtitlesBilingual) "双语：开" else "双语：关", { vm.updateSettings { it.copy(subtitlesBilingual = !it.subtitlesBilingual) } }) }
                    }
                    DrawerTab.DANMAKU -> {
                        item { PillButton(if (vm.settings.danmakuEnabled) "弹幕：开" else "弹幕：关", { vm.updateSettings { it.copy(danmakuEnabled = !it.danmakuEnabled) } }, selected = vm.settings.danmakuEnabled) }
                        if (supportsTvLiveDanmakuSidebar(s) && liveSidebarOpen && onToggleFloatingOverlayWithSidebar != null) {
                            item {
                                PillButton(
                                    if (floatingOverlayWithSidebar) "浮层弹幕：开" else "浮层弹幕：关",
                                    onToggleFloatingOverlayWithSidebar,
                                    Modifier.testTag(TV_LIVE_SIDEBAR_FLOATING_TOGGLE_TAG),
                                    selected = floatingOverlayWithSidebar,
                                )
                            }
                        }
                        items(listOf(0.3f to "稀疏", 0.6f to "适中", 1f to "密集")) { (d, label) ->
                            PillButton(label, { vm.updateSettings { it.copy(danmakuDensity = d) }; pb.danmaku.density = d }, selected = vm.settings.danmakuDensity == d)
                        }
                        items(listOf(0.25f, 0.35f, 0.5f, 1f)) { a ->
                            PillButton("区域 ${(a * 100).toInt()}%", { vm.updateSettings { it.copy(danmakuArea = a) } }, selected = vm.settings.danmakuArea == a)
                        }
                        items(DANMAKU_LINES) { n ->
                            PillButton("行数 ${danmakuLinesLabel(n)}", { vm.updateSettings { it.copy(danmakuLines = n) } }, selected = vm.settings.danmakuLines == n)
                        }
                    }
                    DrawerTab.SKIP -> item {
                        PillButton(
                            "跳过片头 ${s.skipIntroSec}s / 片尾 ${s.skipOutroSec}s：" + if (vm.settings.skipIntroOutro) "开" else "关",
                            { vm.updateSettings { it.copy(skipIntroOutro = !it.skipIntroOutro) } },
                            selected = vm.settings.skipIntroOutro,
                        )
                    }
                    DrawerTab.INTERACT -> {
                        if (s.actions.canLike) {
                            val likeText = when {
                                s.actions.liked -> "取消点赞"
                                s.actions.likeCount > 0 -> "点赞 ${s.actions.likeCount}"
                                else -> "点赞"
                            }
                            item { PillButton(likeText, { vm.interact(InteractAction.LIKE) }, selected = s.actions.liked, leading = Glyph.Heart) }
                        }
                        if (s.source == Mode.BILI) {
                            item { PillButton("投币", { vm.interact(InteractAction.COIN) }) }
                            item { PillButton("一键三连", { vm.interact(InteractAction.TRIPLE) }) }
                        }
                        if (s.actions.canCollect) {
                            val collectLabel = if (s.source == Mode.XIMALAYA) {
                                if (s.actions.collected) "已订阅" else "订阅"
                            } else {
                                if (s.actions.collected) "已收藏" else "收藏"
                            }
                            item { PillButton(collectLabel, vm::collectFromPlayer, selected = s.actions.collected, leading = Glyph.Star) }
                        }
                        if (s.actions.canFollow) {
                            val followLabel = listOf(if (s.actions.followed) "已关注" else "关注", s.author).filter { it.isNotEmpty() }.joinToString(" ")
                            item { PillButton(followLabel, { vm.interact(InteractAction.FOLLOW) }, selected = s.actions.followed) }
                        }
                        if (s.source == Mode.DOUYIN && vm.authorIdOf(s).isNotEmpty()) {
                            item { PillButton("进入作者主页", { vm.openCurrentPlayerCreator() }, leading = Glyph.User) }
                        }
                        if (s.cover.isNotBlank()) {
                            item { PillButton("下载封面", { vm.downloadCover(vm.sessionCoverUrl(s)) }, leading = Glyph.Download) }
                        }
                        if (!isTv && sessionShareUrl(s) != null) {
                            item { PillButton("分享", vm::shareCurrentVideo, leading = Glyph.Share) }
                        }
                        if (!isTv && !s.isLive) {
                            item { PillButton(videoDownloadLabel(vm.videoDownload), vm::toggleVideoDownload, selected = vm.videoDownload != null, leading = Glyph.Download) }
                        }
                        if (canOpenPlayerDetail(s, vm.playbackQueue?.current ?: vm.playOrigin)) {
                            item { PillButton("查看剧集详情", { vm.openCurrentPlayerDetail() }) }
                        }
                    }
                    DrawerTab.SLEEP -> items(SleepTimerPreset.entries) { preset ->
                        PillButton(
                            preset.label,
                            { vm.selectSleepTimer(preset); picked() },
                            selected = vm.sleepTimer.state.activePreset == preset,
                        )
                    }
                }
            }
        }
    }
    if (isTv) LaunchedEffect(Unit) {
        if ((activeTab != DrawerTab.EPISODES && activeTab != DrawerTab.COLLECTION) || drawerEpisodes(s, activeTab).episodes.isEmpty()) {
            withFrameNanos { }
            runCatching { first.requestFocus() }
        }
    }
}

@Composable
private fun ChannelList(vm: AppViewModel, modifier: Modifier) {
    val live = vm.liveList ?: return
    val isTv = LocalIsTv.current
    val first = remember { FocusRequester() }
    var group by rememberSaveable { mutableStateOf(live.groups.indexOfFirst { g -> g.second.any { it == live.flat.getOrNull(live.index) } }.coerceAtLeast(0)) }
    val padding = if (isTv) {
        Modifier.padding(start = TvDims.overscanH, top = TvDims.overscanV, bottom = TvDims.overscanV, end = 64.dp)
    } else {
        Modifier.safeDrawingPadding().padding(start = 16.dp, top = 60.dp, bottom = 16.dp, end = 16.dp)
    }
    Row(
        modifier.fillMaxHeight().background(Brush.horizontalGradient(listOf(Color(0xF5000000), Color(0xE0000000), Color.Transparent))).then(padding),
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (live.groups.size > 1) {
            LazyColumn(Modifier.width(if (isTv) 140.dp else 108.dp).then(if (isTv) Modifier.focusRestorer() else Modifier), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                itemsIndexed(live.groups) { i, g ->
                    PillButton(g.first.ifEmpty { "全部" }, { group = i }, Modifier.fillMaxWidth(), selected = i == group, onFocus = { if (it) group = i })
                }
            }
        }
        val offset = live.groups.take(group).sumOf { it.second.size }
        val channels = live.groups.getOrNull(group)?.second.orEmpty()
        // Opens at the channel playing, which takes focus: one scrolled out of view could not (#222).
        val list = rememberLazyListState(initialFirstVisibleItemIndex = (live.index - offset).coerceIn(0, (channels.size - 1).coerceAtLeast(0)))
        LazyColumn(Modifier.width(240.dp).then(if (isTv) Modifier.focusRestorer() else Modifier), state = list, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            itemsIndexed(channels) { i, ch ->
                val flat = offset + i
                val label = if (ch.source == Mode.LIVE && ch.author.isNotEmpty() && ch.author != ch.title) "${ch.author} · ${ch.title}" else ch.title
                PillButton(
                    "${flat + 1}  $label",
                    { vm.playLiveChannel(flat); vm.intent(UiIntent.PickedFromList) },
                    Modifier.fillMaxWidth().let { if (isTv && flat == live.index) it.focusRequester(first) else it },
                    selected = flat == live.index,
                )
            }
        }
    }
    if (isTv) LaunchedEffect(Unit) {
        withFrameNanos { }
        runCatching { first.requestFocus() }
    }
}

// ------------------------------------------------------------------ vertical stage

@Composable
fun ShortFeedScreen(vm: AppViewModel, state: RemoteState.ShortFeed) {
    val tv = LocalIsTv.current
    val context = LocalContext.current
    val touchscreen = remember(context) { context.hasTouchscreen() }
    // The first down after a remote key hits the TV layout. Keep its drag alive while the layout changes.
    TouchStageGestures(
        vm.playback, shortFeed = true, live = vm.playback.session?.isLive == true, tapToPause = vm.settings.tapToPause,
        onStep = { step -> vm.onKey(KeyInput(if (step > 0) RemoteKey.DOWN else RemoteKey.UP)) },
        acceptsDown = { type ->
            tv && touchscreen && (type == PointerType.Touch || type == PointerType.Stylus) &&
                (vm.remote as? RemoteState.ShortFeed)?.phase == ShortPhase.FEED_PLAYING
        },
    ) {
        if (tv) {
            TvShortFeed(vm, state)
        } else {
            PhoneShortFeedScreen(
                vm, state,
                ShortStageSlots(
                    stage = { coverUrl, modifier, raised, layout ->
                        ShortVideoStage(vm, coverUrl, modifier, raisedSubtitles = raised, touchLayout = layout)
                    },
                    wheel = { blocked -> Modifier.playerWheel(vm, blocked) },
                ),
            )
        }
    }
}

/**
 * The golden 3-part stage for 9:16 video on a 16:9 screen: video centred at full height, a dim
 * ambient glow of its cover on both sides (or OLED black), and a context panel on the right that
 * expands into comments, the drama's episode list or bilingual captions.
 */
@Composable
private fun TvShortFeed(vm: AppViewModel, state: RemoteState.ShortFeed) {
    val pb = vm.playback
    val session = pb.session
    val card = vm.playbackQueue?.current
    val root = remember { FocusRequester() }
    var cleanScreen by remember { mutableStateOf(false) }
    var pointerSeekMs by remember(session?.sessionId) { mutableStateOf<Long?>(null) }
    val coverUrl = card?.let { LocalCoverUrl.current(it) } ?: session?.cover.orEmpty()
    val docked = state.phase == ShortPhase.ACTION_DOCK
    val drawer = state.phase == ShortPhase.SIDE_DRAWER && session != null
    val options = state.phase == ShortPhase.OPTIONS && session != null
    val overlayBlocking = vm.remote is RemoteState.Modal || vm.sleepTimer.state.isExpired
    val context = LocalContext.current
    val sidebarPrefs = rememberTvLiveDanmakuSidebarPrefs(context)
    val sidebarSupported = supportsTvLiveDanmakuSidebar(session)
    val sidebarOpen = sidebarSupported && sidebarPrefs.sidebarOpen && !drawer && !options
    val showFloatingDanmaku = shouldShowTvLiveFloatingDanmaku(sidebarOpen, sidebarPrefs.floatingOverlayWithSidebar)
    val toggleLiveSidebar: () -> Unit = {
        val opened = sidebarPrefs.toggleSidebar()
        if (opened && !vm.settings.danmakuEnabled) {
            vm.updateSettings { it.copy(danmakuEnabled = true) }
        }
    }
    Box(
        Modifier.fillMaxSize().background(Color.Black)
            .focusRequester(root)
            .focusProperties {
                canFocus = !docked && !drawer && !options && !overlayBlocking
                onEnter = { if (overlayBlocking) cancelFocusChange() }
            }
            .focusable()
            .playerPointerInput(vm)
            .playerWheel(vm) { pointerSeekMs != null },
    ) {
        if (!vm.settings.oledPureBlack && coverUrl.isNotEmpty()) {
            Cover(coverUrl, Modifier.fillMaxSize().blur(48.dp), alpha = 0.32f)
            Box(Modifier.fillMaxSize().background(Color(0x66000000)))
        }
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val sidebarWidth = tvLiveSidebarWidth(maxWidth)
            Row(Modifier.fillMaxSize()) {
                BoxWithConstraints(Modifier.weight(1f).fillMaxHeight()) {
                    // Keep ShortVideoStage in one fixed Box slot for the whole feed session so portrait/landscape
                    // switches never tear down and recreate SurfaceView (#265), and ActionDock / PlaybackOptionsPanel
                    // always composite above the video with guaranteed width on every TV/projector resolution (#267).
                    val scale = vm.settings.shortVideoScale
                    val layout = shortStageLayout(maxWidth, maxHeight, pb.videoAspect, scale)
                    val relatedCount = vm.relatedWorks?.valueOrNull?.size ?: 0
                    val sleepState = vm.sleepTimer.state
                    val canOpenCreator = canOpenCreatorPage(session, card)
                    val canOpenDetail = canOpenPlayerDetail(session, card)
                    val danmakuEnabled = vm.settings.danmakuEnabled
                    val liveSidebarToggleState = if (sidebarSupported) sidebarPrefs.sidebarOpen else null
                    val buttons = remember(
                        session, cleanScreen, pb.speed, relatedCount, sleepState, canOpenCreator, canOpenDetail,
                        danmakuEnabled, liveSidebarToggleState, scale,
                    ) {
                        shortFeedButtons(
                            session = session,
                            clean = cleanScreen,
                            speed = pb.speed,
                            relatedCount = relatedCount,
                            sleepState = sleepState,
                            canOpenCreator = canOpenCreator,
                            canOpenDetail = canOpenDetail,
                            danmakuEnabled = danmakuEnabled,
                            liveSidebarOpen = liveSidebarToggleState,
                            includeSwitchMode = true,
                            videoScale = scale,
                        )
                    }
                    // The info panel shows on a key, an episode change or a pause, and leaves after 4s of play.
                    // Hongguo's frame carries its own captions and cast cards, so there it waits for ← / 菜单 (#886).
                    val canShowProgress = session != null && !session.isLive
                    var seekRevision by remember(session?.sessionId) { mutableIntStateOf(0) }
                    val progress = if (canShowProgress) rememberPlaybackProgress(pb, session.sessionId, seekRevision) else PlaybackProgress(0L, 0L)
                    val durationMs = progress.durationMs
                    val hasProgress = canShowProgress && durationMs > 0L
                    val displayPositionMs = pointerSeekMs ?: progress.positionMs
                    fun seekToPosition(targetMs: Long) {
                        pb.seekTo(targetMs)
                        seekRevision++
                    }
                    val autoChrome = rememberChromeVisible(vm, pinned = docked || drawer || options || pointerSeekMs != null)
                    val chrome = if (session?.source == Mode.HONGGUO) docked else autoChrome
                    val infoShown = !drawer && !options && chrome && !cleanScreen

                    ShortVideoStage(
                        vm = vm,
                        coverUrl = coverUrl,
                        modifier = Modifier.align(layout.alignment).size(layout.stageSize).clipToBounds(),
                        // requiredSize centers an oversized video inside the clipped stage without moving the controls.
                        tvSurfaceModifier = Modifier.requiredSize(layout.surfaceSize),
                        tvProgress = if (hasProgress && !cleanScreen && !vm.tvShortProgressHidden) {
                            TvStageProgress(
                                positionMs = displayPositionMs,
                                durationMs = durationMs,
                                expanded = infoShown || docked || !pb.isPlaying || pointerSeekMs != null,
                                dragging = pointerSeekMs != null,
                                onPointerSeek = { pointerSeekMs = it },
                                onSeek = ::seekToPosition,
                            )
                        } else null,
                    )
                    // Over the whole screen, not the narrow stage of a 9:16 video (#1017).
                    if (showFloatingDanmaku) {
                        DanmakuLayer(pb, vm.settings, session?.isLive == true, Modifier.align(Alignment.TopCenter).padding(top = TvDims.overscanV))
                    }

                    FadingPanel(infoShown, Modifier.align(Alignment.CenterEnd).fillMaxHeight()) {
                        ShortRightPanelBox(layout, scrim = layout.rightPanelOverlapsStage) {
                            InfoPanel(vm, session, buttons, positionMs = displayPositionMs, durationMs = if (hasProgress) durationMs else 0L)
                        }
                    }

                    if (docked) {
                        Box(
                            Modifier.align(Alignment.CenterStart).fillMaxHeight()
                                .background(Brush.horizontalGradient(listOf(Color(0xE6000000), Color(0xA6000000), Color.Transparent)))
                                .padding(start = layout.edgeH, end = OVERLAY_SCRIM_FADE, top = layout.edgeV, bottom = layout.edgeV),
                            contentAlignment = Alignment.CenterStart,
                        ) {
                            ActionDock(
                                vm = vm,
                                buttons = buttons,
                                maxWidth = layout.dockMaxWidth,
                                positionMs = displayPositionMs,
                                durationMs = if (hasProgress) durationMs else 0L,
                                onSeek = if (hasProgress) ::seekToPosition else null,
                                onToggleLiveSidebar = if (sidebarSupported) toggleLiveSidebar else null,
                            ) { cleanScreen = !cleanScreen }
                        }
                    }

                    val showClock = shouldShowTvPlayerClock(
                        vm.tvPlayerClockMode, chromeVisible = chrome || docked,
                        cleanScreen = cleanScreen, rightDrawerOpen = drawer || options,
                    )
                    TvPlayerClockBadge(showClock, Modifier.align(Alignment.TopEnd).padding(top = TvDims.overscanV, end = TvDims.overscanH))
                    when {
                        drawer -> ShortRightPanelBox(layout, scrim = true, modifier = Modifier.align(Alignment.CenterEnd)) {
                            SideDrawer(vm, session)
                        }
                        options -> ShortRightPanelBox(layout, scrim = true, modifier = Modifier.align(Alignment.CenterEnd)) {
                            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.CenterStart) {
                                PlaybackOptionsPanel(vm, session, Modifier.fillMaxWidth())
                            }
                        }
                    }
                }
                if (sidebarOpen) {
                    TvLiveDanmakuSidebar(
                        items = resolveTvLiveDanmakuItems(pb),
                        danmakuEnabled = vm.settings.danmakuEnabled,
                        modifier = Modifier.width(sidebarWidth),
                    )
                }
            }
        }
    }
    LaunchedEffect(state.phase == ShortPhase.FEED_PLAYING || state.phase == ShortPhase.SPEED_2X, overlayBlocking) {
        if (!overlayBlocking && (state.phase == ShortPhase.FEED_PLAYING || state.phase == ShortPhase.SPEED_2X)) {
            withFrameNanos { }
            runCatching { root.requestFocus() }
        }
    }
}

@Composable
private fun ShortRightPanelBox(
    layout: ShortStageLayout,
    scrim: Boolean,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val bg = if (scrim) {
        Modifier.background(Brush.horizontalGradient(listOf(Color.Transparent, Color(0xCC000000), Color(0xE6000000))))
    } else {
        Modifier
    }
    Box(
        modifier.fillMaxHeight().width(layout.rightPanelWidth).then(bg)
            .padding(start = layout.rightPanelStartPadding, end = layout.edgeH, top = layout.edgeV, bottom = layout.edgeV),
    ) {
        content()
    }
}

private data class TvStageProgress(
    val positionMs: Long,
    val durationMs: Long,
    val expanded: Boolean,
    val dragging: Boolean,
    val onPointerSeek: (Long?) -> Unit,
    val onSeek: (Long) -> Unit,
)

@Composable
private fun TvShortProgressBar(progress: TvStageProgress, modifier: Modifier = Modifier) {
    val hover = remember { MutableInteractionSource() }
    val hovered by hover.collectIsHoveredAsState()
    val accent = LocalAccent.current
    val fraction = (progress.positionMs.toFloat() / progress.durationMs.coerceAtLeast(1)).coerceIn(0f, 1f)
    val lit = hovered || progress.dragging
    val active = progress.expanded || lit
    Canvas(
        modifier.fillMaxWidth().height(28.dp)
            .hoverable(hover)
            .semantics {
                contentDescription = "播放进度"
                progressBarRangeInfo = ProgressBarRangeInfo(fraction, 0f..1f)
                setProgress {
                    progress.onSeek(touchSeekPosition(it, progress.durationMs))
                    true
                }
            }
            .seekBarInput(progress.durationMs, 0.dp, progress.onPointerSeek, progress.onSeek),
    ) {
        val thick = when {
            lit -> 6.dp.toPx()
            progress.expanded -> 4.dp.toPx()
            else -> 2.5.dp.toPx()
        }
        val centerY = size.height - 6.dp.toPx()
        val top = centerY - thick / 2f
        val corner = CornerRadius(thick / 2f)
        val track = if (active) Color(0x44FFFFFF) else Color(0x33FFFFFF)
        drawRoundRect(track, Offset(0f, top), Size(size.width, thick), corner)
        drawRoundRect(accent, Offset(0f, top), Size(size.width * fraction, thick), corner)
        if (active) {
            val thumbR = (if (lit) 7.dp else 5.dp).toPx()
            val cx = (size.width * fraction).coerceIn(thumbR, (size.width - thumbR).coerceAtLeast(thumbR))
            drawCircle(accent, thumbR, Offset(cx, centerY))
        }
    }
}

@Composable
private fun ShortVideoStage(
    vm: AppViewModel,
    coverUrl: String,
    modifier: Modifier,
    raisedSubtitles: Boolean = false,
    touchLayout: TouchStageLayout? = null,
    tvSurfaceModifier: Modifier = Modifier.fillMaxSize(),
    tvProgress: TvStageProgress? = null,
) {
    val isTv = LocalIsTv.current
    val pb = vm.playback
    val session = pb.session
    val card = vm.playbackQueue?.current
    val overlay = shortStageOverlay(
        session = session,
        currentCardId = card?.id,
        switching = pb.switching,
        renderedFirstFrame = pb.renderedFirstFrame,
        hasError = pb.error != null,
        preserveSeriesFrame = pb.preserveSeriesFrame,
    )
    Box(modifier) {
        val layout = if (isTv) null else (touchLayout ?: resolveTouchStageLayout(VideoScaleMode.FIT_CENTER, 0.dp, 0.dp, pb.videoAspect))
        fun BoxScope.mediaModifier(l: TouchStageLayout): Modifier =
            if (l.stageSize != null) Modifier.align(l.alignment).padding(top = l.topPadding).size(l.stageSize)
            else Modifier.matchParentSize()
        if (layout == null) {
            PlayerSurface(pb, tvSurfaceModifier)
        } else {
            TouchPlayerSurface(pb, mediaModifier(layout), layout.mode, keepContentOnReset = true)
        }
        // A TV's feed lays its danmaku over the whole screen instead.
        if (!isTv) {
            DanmakuLayer(
                pb, vm.settings, session?.isLive == true,
                Modifier.align(Alignment.TopCenter)
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal)),
            )
        }
        val subtitleInset = if (isTv) 56.dp else if (raisedSubtitles) 172.dp else 24.dp
        SubtitleLayer(
            pb, vm.settings,
            Modifier.align(Alignment.BottomCenter)
                .then(
                    if (isTv) Modifier
                    else Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal)),
                )
                .padding(bottom = subtitleInset, start = 12.dp, end = 12.dp),
        )
        when (overlay) {
            ShortStageOverlay.NONE -> Unit
            ShortStageOverlay.SEAMLESS_LOADING -> {
                // Keep the previous episode's frame visible on the surface without flashing the series poster cover (#492).
                var showPill by remember { mutableStateOf(false) }
                LaunchedEffect(Unit) {
                    delay(SEAMLESS_LOADING_PILL_DELAY_MS)
                    showPill = true
                }
                if (showPill) {
                    Text(
                        "加载中…",
                        color = Color.White,
                        modifier = Modifier.align(Alignment.Center)
                            .background(Color(0x88000000), RoundedCornerShape(16.dp))
                            .padding(horizontal = 16.dp, vertical = 6.dp),
                    )
                }
            }
            ShortStageOverlay.SEAMLESS_ERROR -> {
                Box(Modifier.fillMaxSize().background(Color(0x88000000)))
            }
            ShortStageOverlay.LOADING, ShortStageOverlay.ERROR -> {
                // Solid black + full-opacity cover blocks stale frames from the previous video until the new
                // video renders its first frame; removing it forces a redraw even in clean-screen mode (#265).
                Box(Modifier.fillMaxSize().testTag(SHORT_STAGE_COVER_TAG).background(Color.Black)) {
                    val coverModifier = if (layout == null) Modifier.fillMaxSize() else mediaModifier(layout)
                    val coverScale = layout?.coverScale ?: vm.settings.shortVideoScale.coverContentScale()
                    if (coverUrl.isNotEmpty()) Cover(coverUrl, coverModifier, contentScale = coverScale, alpha = 1f)
                    if (overlay == ShortStageOverlay.ERROR) {
                        Box(Modifier.fillMaxSize().background(Color(0x88000000)))
                    } else {
                        Text(
                            "加载中…",
                            color = Color.White,
                            modifier = Modifier.align(Alignment.Center)
                                .background(Color(0x88000000), RoundedCornerShape(16.dp))
                                .padding(horizontal = 16.dp, vertical = 6.dp),
                        )
                    }
                }
            }
        }
        if (pb.boosted) {
            SpeedBoostBadge(
                Modifier.align(Alignment.TopCenter)
                    .then(
                        if (isTv) Modifier
                        else Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal)),
                    )
                    .padding(top = if (isTv) 40.dp else 64.dp),
            )
        }
        pb.error?.let { Text(it, color = TvColors.danger, modifier = Modifier.align(Alignment.Center)) }
        if (isTv && tvProgress != null) {
            TvShortProgressBar(tvProgress, Modifier.align(Alignment.BottomCenter))
        }
    }
}

/** The one hold-for-2× badge every player shows, short feed and long player alike (#985). */
@Composable
internal fun SpeedBoostBadge(modifier: Modifier = Modifier) {
    Row(
        modifier.background(Color(0x99000000), RoundedCornerShape(20.dp)).padding(horizontal = 16.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        GlyphIcon(Glyph.FastForward, Color.White, Modifier.padding(end = 6.dp), size = 16.dp)
        Text("2× 倍速中", style = MaterialTheme.typography.labelLarge, color = Color.White)
    }
}

/** Outside any Row or Column, so it takes the plain AnimatedVisibility, not a scoped one. */
@Composable
private fun FadingPanel(shown: Boolean, modifier: Modifier, content: @Composable () -> Unit) {
    AnimatedVisibility(shown, modifier, enter = fadeIn(), exit = fadeOut()) { content() }
}

@Composable
private fun InfoPanel(
    vm: AppViewModel,
    s: PlaySession?,
    buttons: List<DockButton>,
    positionMs: Long = 0L,
    durationMs: Long = 0L,
) {
    val card = vm.playbackQueue?.current
    val canOpenCreator = canOpenCreatorPage(s, card)
    val avatarUrl = authorAvatarForPlayer(vm, s, card)
    val hasProgress = s != null && !s.isLive && durationMs > 0L
    Column(Modifier.fillMaxHeight(), verticalArrangement = Arrangement.Bottom) {
        ShortInfo(
            s,
            card?.author.orEmpty(),
            card?.title.orEmpty(),
            avatarUrl = avatarUrl,
            onOpenCreator = if (canOpenCreator) vm::openCurrentPlayerCreator else null,
        )
        if (hasProgress) {
            Row(
                Modifier.padding(top = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    "${formatTime(positionMs / 1000)} / ${formatTime(durationMs / 1000)}",
                    style = MaterialTheme.typography.labelLarge,
                    color = Color.White,
                )
                if (vm.playback.speed != 1f) {
                    Text(speedText(vm.playback.speed), style = MaterialTheme.typography.labelLarge, color = LocalAccent.current)
                }
                if (!vm.playback.isPlaying) {
                    Text("已暂停", style = MaterialTheme.typography.labelLarge, color = TvColors.textDim)
                }
            }
        }
        if (vm.sleepTimer.state.isActive) {
            Text(
                sleepTimerButtonLabel(vm.sleepTimer.state),
                style = MaterialTheme.typography.labelLarge,
                color = LocalAccent.current,
                modifier = Modifier.padding(top = 8.dp),
            )
        }
        Spacer(Modifier.height(28.dp))
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            KeyHint("上/下", if (s != null && s.episodes.size > 1) "上下集" else "上下条")
            KeyHint("按住右", "2 倍速")
            KeyHint("右", when {
                s?.source == Mode.HONGGUO && s.episodes.size > 1 -> "选集 / 相关作品"
                s?.source == Mode.HONGGUO -> "相关作品 / 评论"
                s != null && s.episodes.size > 1 -> "选集"
                s?.douyinMix() != null -> "合集 / 评论"
                s?.source == Mode.TIKTOK -> "双语文案"
                else -> "评论"
            }) { vm.onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.UP)) }
            val (shortcuts, otherButtons) = buttons.partition {
                it.action == DockAction.RefreshDouyin || it.action == DockAction.DislikeDouyin
            }
            shortcuts.forEach { button ->
                KeyHint("", button.label, glyph = button.icon) { vm.pressDock(button.action) {} }
            }
            val dockLabels = buildList {
                if (hasProgress) add("进度")
                addAll(otherButtons.map { it.label })
            }.joinToString(" ")
            KeyHint("左 / 菜单", dockLabels) { vm.onKey(KeyInput(RemoteKey.MENU)) }
        }
    }
}

internal fun canOpenCreatorPage(session: PlaySession?, card: MediaCard?): Boolean {
    val source = session?.source ?: card?.source ?: return false
    if (source != Mode.DOUYIN) return false
    val authorId = session?.authorId?.ifEmpty { null } ?: card?.creatorAuthorId.orEmpty()
    return authorId.isNotEmpty()
}

private fun authorAvatarForPlayer(vm: AppViewModel, session: PlaySession?, card: MediaCard?): String {
    val raw = session?.authorAvatar?.ifEmpty { null } ?: card?.authorAvatarUrl.orEmpty()
    if (raw.isBlank()) return ""
    val src = session?.source ?: card?.source ?: return raw
    return vm.client?.imageUrl(raw, src) ?: raw
}

@Composable
private fun ShortInfo(
    s: PlaySession?,
    fallbackAuthor: String,
    fallbackTitle: String,
    avatarUrl: String = "",
    onOpenCreator: (() -> Unit)? = null,
    onFollowToggle: (() -> Unit)? = null,
) {
    val author = s?.author?.ifEmpty { null } ?: fallbackAuthor
    if (author.isNotEmpty()) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            val authorModifier = Modifier.weight(1f, fill = false)
            if (onOpenCreator != null) {
                Row(
                    modifier = authorModifier.clip(CircleShape).background(Color(0x44000000))
                        .clickable(onClick = onOpenCreator).padding(horizontal = 10.dp, vertical = 6.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (avatarUrl.isNotEmpty()) Cover(avatarUrl, Modifier.size(24.dp).clip(CircleShape))
                    Text("@$author", modifier = Modifier.weight(1f, fill = false), style = MaterialTheme.typography.titleMedium,
                        color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text("›", style = MaterialTheme.typography.titleMedium, color = Color.White)
                }
            } else {
                Text("@$author", modifier = authorModifier, style = MaterialTheme.typography.titleMedium, color = Color.White,
                    maxLines = if (onFollowToggle == null) Int.MAX_VALUE else 1, overflow = TextOverflow.Ellipsis)
            }
            if (onFollowToggle != null && s?.actions?.canFollow == true) {
                val followed = s.actions.followed
                Text(
                    if (followed) "已关注" else "+ 关注",
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.Bold,
                    color = if (followed) Color(0xE6FFFFFF) else Color.White,
                    maxLines = 1,
                    modifier = Modifier.clip(CircleShape)
                        .background(if (followed) Color(0x99000000) else LocalAccent.current)
                        .then(if (followed) Modifier.border(1.dp, Color(0x55FFFFFF), CircleShape) else Modifier)
                        .clickable(onClick = onFollowToggle).padding(horizontal = 14.dp, vertical = 9.dp),
                )
            }
        }
    }
    Text(s?.title ?: fallbackTitle, style = MaterialTheme.typography.bodyLarge, color = TvColors.text,
        maxLines = if (LocalIsTv.current) 5 else 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 8.dp))
    if (s != null && s.episodes.size > 1) {
        Text("第 ${s.currentEpisodeIndex + 1} / ${s.episodes.size} 集", style = MaterialTheme.typography.titleSmall, color = LocalAccent.current, modifier = Modifier.padding(top = 8.dp))
    }
    if (s != null && (s.actions.likeCount > 0 || s.actions.commentCount > 0)) {
        Text("赞 ${s.actions.likeCount}   评论 ${s.actions.commentCount}", style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, modifier = Modifier.padding(top = 8.dp))
    }
}

private fun PlaySession.douyinMix() = routes.firstOrNull { source == Mode.DOUYIN && it.id.startsWith("mix:") }

internal fun shortDrawerTabs(session: PlaySession, hasCues: Boolean, hasRelated: Boolean): List<ShortDrawerTab> = when {
    session.source == Mode.DOUYIN && session.episodes.size > 1 -> listOf(ShortDrawerTab.EPISODES, ShortDrawerTab.COMMENTS)
    session.source == Mode.HONGGUO -> buildList {
        if (session.episodes.size > 1) add(ShortDrawerTab.EPISODES)
        add(ShortDrawerTab.RELATED)
        add(ShortDrawerTab.COMMENTS)
    }
    hasRelated && !(session.source == Mode.TIKTOK && hasCues) -> buildList {
        if (session.episodes.size > 1) add(ShortDrawerTab.EPISODES) else add(ShortDrawerTab.COMMENTS)
        add(ShortDrawerTab.RELATED)
    }
    else -> emptyList()
}

@Composable
private fun SideDrawer(vm: AppViewModel, s: PlaySession) {
    val isTv = LocalIsTv.current
    val first = remember { FocusRequester() }
    val panel = remember { FocusRequester() }
    val listModifier = if (isTv) Modifier.focusRestorer(first) else Modifier
    val focusManager = LocalFocusManager.current
    var drawerHasFocus by remember { mutableStateOf(false) }
    var panelFocused by remember { mutableStateOf(false) }
    val relatedCount = vm.relatedWorks?.valueOrNull?.size ?: 0
    val tabs = remember(s.source, s.episodes.size, vm.playback.cues != null, relatedCount > 0) {
        shortDrawerTabs(s, vm.playback.cues != null, s.source == Mode.HONGGUO || relatedCount > 0)
    }
    val activeTab = if (tabs.isNotEmpty()) {
        vm.shortDrawerTab.takeIf { it in tabs } ?: tabs.first()
    } else {
        null
    }
    // ← walks left through the episode grid or tab row; only with nothing left of the focus does it close the drawer (#222).
    // A held ← stops at the edge instead of closing.
    // While comments or related works load, fail or are empty there is nothing to focus: the panel takes focus itself, else every
    // key but Back went nowhere (#267).
    val leftEdgeCloses = if (isTv) {
        Modifier.onKeyEvent { e ->
            if (e.key != Key.DirectionLeft || e.type != KeyEventType.KeyDown) return@onKeyEvent false
            if (!focusManager.moveFocus(FocusDirection.Left) && e.nativeKeyEvent.repeatCount == 0) vm.intent(UiIntent.LeftDrawerEdge)
            true
        }.onFocusChanged {
            drawerHasFocus = it.hasFocus
            panelFocused = it.isFocused
        }.focusRequester(panel).focusable()
    } else {
        Modifier
    }
    Column(Modifier.fillMaxSize().background(Color(0xE6101014), RoundedCornerShape(16.dp)).padding(16.dp).then(leftEdgeCloses)) {
        val mix = s.douyinMix()
        if (mix != null) {
            PillButton("从本集连播 · ${mix.name}", {
                vm.switchRoute(mix.id)
                vm.intent(UiIntent.PickedFromList)
            }, if (isTv) Modifier.focusRequester(first) else Modifier)
        }
        if (tabs.size > 1) {
            LazyRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                contentPadding = PaddingValues(bottom = 12.dp),
                modifier = if (isTv) Modifier.focusRestorer() else Modifier,
            ) {
                items(tabs) { tab ->
                    val label = when {
                        tab == ShortDrawerTab.RELATED && relatedCount > 0 -> "${tab.label} ($relatedCount)"
                        else -> tab.label
                    }
                    PillButton(
                        label,
                        { vm.selectShortDrawerTab(tab) },
                        selected = tab == activeTab,
                        onFocus = { if (it && tab != activeTab) vm.selectShortDrawerTab(tab) },
                    )
                }
            }
        }
        when {
            activeTab == ShortDrawerTab.RELATED -> {
                LaunchedEffect(s.id) { vm.loadRelatedWorks() }
                if (tabs.size <= 1) {
                    Text("相关作品", style = MaterialTheme.typography.titleMedium, color = TvColors.text, modifier = Modifier.padding(bottom = 10.dp))
                }
                when (val rel = vm.relatedWorks) {
                    null, Load.Loading -> Text("加载相关作品…", color = TvColors.textDim)
                    is Load.Failed -> Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Text(rel.error.message, color = TvColors.textDim)
                        PillButton("重试", { vm.loadRelatedWorks(force = true) }, if (isTv) Modifier.focusRequester(first) else Modifier)
                    }
                    is Load.Ready -> if (rel.value.isEmpty()) {
                        Text("暂无相关作品", color = TvColors.textDim)
                    } else {
                        LazyColumn(listModifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            itemsIndexed(rel.value, key = { i, it -> "${it.source.id}:${it.id}:$i" }) { i, card ->
                                RelatedWorkRow(
                                    card,
                                    if (isTv && i == 0) Modifier.focusRequester(first) else Modifier,
                                ) { vm.playRelatedCard(card) }
                            }
                        }
                    }
                }
            }
            activeTab == ShortDrawerTab.EPISODES || (activeTab == null && s.episodes.size > 1) -> {
                Text("选集 · 共 ${s.episodes.size} 集", style = MaterialTheme.typography.titleMedium, color = TvColors.text, modifier = Modifier.padding(bottom = 10.dp))
                // The grid opens at the episode playing and focuses it: a cell scrolled out of view has no
                // node to focus, which left the remote nowhere to go (#222).
                val focused = s.episodes.firstOrNull { it.index == s.currentEpisodeIndex } ?: s.episodes.first()
                val grid = rememberLazyGridState(initialFirstVisibleItemIndex = s.episodes.indexOf(focused))
                // The panel is 250–330dp wide depending on the video's shape: let the cell count follow.
                LazyVerticalGrid(GridCells.Adaptive(52.dp), state = grid, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(4.dp), modifier = listModifier) {
                    itemsIndexed(s.episodes, key = { i, ep -> "${ep.index}:$i" }) { _, ep ->
                        EpisodeCell(
                            ep.index + 1,
                            ep.index == s.currentEpisodeIndex,
                            ep.watched,
                            if (isTv && ep == focused) Modifier.focusRequester(first) else Modifier,
                        ) { vm.playEpisode(ep.index); vm.intent(UiIntent.PickedFromList) }
                    }
                }
            }
            activeTab == null && s.source == Mode.TIKTOK && vm.playback.cues != null -> {
                Text("双语文案", style = MaterialTheme.typography.titleMedium, color = TvColors.text, modifier = Modifier.padding(bottom = 10.dp))
                val cues = vm.playback.cues?.all.orEmpty()
                LazyColumn(listModifier, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    itemsIndexed(cues) { i, cue ->
                        PillButton(cue.lines.joinToString("\n"), { vm.playback.seekBy(((cue.startMs - vm.playback.positionMs()) / 1000).toInt()) }, if (isTv && i == 0) Modifier.focusRequester(first) else Modifier)
                    }
                }
            }
            else -> {
                Text(commentTabLabel(s.actions.commentCount), style = MaterialTheme.typography.titleMedium, color = TvColors.text, modifier = Modifier.padding(bottom = 10.dp))
                CommentsListContent(
                    vm = vm,
                    session = s,
                    isTv = isTv,
                    modifier = Modifier.weight(1f).fillMaxWidth(),
                    firstFocus = if (isTv && mix == null) first else null,
                )
            }
        }
    }
    if (isTv) LaunchedEffect(s.sessionId, vm.comments?.load is Load.Ready, vm.relatedWorks is Load.Ready) {
        if (!drawerHasFocus || panelFocused) {
            withFrameNanos { }
            if (!runCatching { first.requestFocus(FocusDirection.Enter) }.getOrDefault(false)) {
                runCatching { panel.requestFocus() }
            }
        }
    }
}

@Composable
private fun RelatedWorkRow(card: MediaCard, modifier: Modifier, onClick: () -> Unit) {
    val accent = LocalAccent.current
    dev.margbug.mydouyin.tv.ui.TvSurface(onClick = onClick, modifier = modifier.fillMaxWidth(), shape = RoundedCornerShape(10.dp)) {
        Row(
            Modifier.fillMaxWidth().padding(8.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Cover(
                LocalCoverUrl.current(card),
                Modifier.size(width = 48.dp, height = 64.dp).clip(RoundedCornerShape(6.dp)),
            )
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                if (card.badge.isNotEmpty() || card.score.isNotEmpty()) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        if (card.badge.isNotEmpty()) {
                            Text(
                                card.badge,
                                style = MaterialTheme.typography.labelSmall,
                                color = Color.White,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier
                                    .background(accent.copy(alpha = 0.28f), RoundedCornerShape(4.dp))
                                    .padding(horizontal = 5.dp, vertical = 1.dp),
                            )
                        }
                        if (card.score.isNotEmpty()) {
                            Text(
                                card.score,
                                style = MaterialTheme.typography.labelSmall,
                                color = Color(0xFFFFC53D),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
                Text(card.title, style = MaterialTheme.typography.labelLarge, color = TvColors.text, maxLines = 2, overflow = TextOverflow.Ellipsis)
                val meta = cardMeta(card)
                if (meta.isNotEmpty()) {
                    Text(meta, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

@Composable
private fun EpisodeCell(number: Int, current: Boolean, watched: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val accent = LocalAccent.current
    dev.margbug.mydouyin.tv.ui.TvSurface(
        onClick = onClick,
        modifier = (if (watched) modifier.semantics { stateDescription = WATCHED_LABEL } else modifier).height(44.dp),
        shape = RoundedCornerShape(10.dp),
        container = when {
            current -> accent.copy(alpha = 0.3f)
            watched -> accent.copy(alpha = 0.12f)
            else -> TvColors.surfaceHigh
        },
    ) {
        Text(
            "$number",
            style = MaterialTheme.typography.labelLarge,
            color = if (watched && !current) accent else TvColors.text,
            modifier = Modifier.align(Alignment.Center),
        )
    }
}

@Composable
private fun CommentsListContent(
    vm: AppViewModel,
    session: PlaySession,
    isTv: Boolean,
    modifier: Modifier = Modifier,
    firstFocus: FocusRequester? = null,
    focusFirstTick: Int = 0,
) {
    val sessionKey = commentSessionKey(session)
    LaunchedEffect(sessionKey) { vm.loadComments() }
    val state = vm.comments?.takeIf { it.sessionKey == sessionKey }
    val hasFocusableChild = when (val load = state?.load) {
        is Load.Ready -> load.value.items.isNotEmpty()
        is Load.Failed -> true
        else -> false
    }
    if (isTv && firstFocus != null && focusFirstTick > 0 && hasFocusableChild) {
        LaunchedEffect(focusFirstTick, hasFocusableChild) {
            repeat(3) {
                withFrameNanos { }
                if (runCatching { firstFocus.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
            }
        }
    }
    Column(modifier) {
        when (val load = state?.load) {
            null, Load.Loading -> Text("加载评论…", color = TvColors.textDim)
            is Load.Failed -> Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(load.error.message, color = TvColors.textDim)
                val verify = load.error.verify
                val source = vm.playback.session?.source
                if (!isTv && verify != null && source != null) {
                    PillButton("去验证", { vm.startVerification(source, verify) { vm.loadComments(force = true) } })
                }
                PillButton(
                    "重试",
                    { vm.loadComments(force = true) },
                    if (isTv && firstFocus != null) Modifier.focusRequester(firstFocus) else Modifier,
                )
            }
            is Load.Ready -> {
                val page = load.value
                if (page.items.isEmpty()) {
                    Text("还没有评论", color = TvColors.textDim)
                } else {
                    val listState = rememberLazyListState()
                    val threads = vm.replyThreads.takeIf { it.sessionKey == sessionKey }?.threads.orEmpty()
                    if (!isTv) {
                        val context = LocalContext.current
                        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                            Text("长按正文选取文字", style = MaterialTheme.typography.labelMedium, color = TvColors.textDim, modifier = Modifier.weight(1f))
                            PillButton("复制全部评论", {
                                val text = formatLoadedComments(page.items, threads)
                                val replies = if (threads.values.none { it.expanded }) "" else "及展开的回复"
                                copyComment(context, text, "已复制已加载的 ${page.items.size} 条评论$replies")
                            })
                        }
                    }
                    LaunchedEffect(listState, sessionKey, page.items.size, page.hasMore, page.nextCursor, state.loadingMore) {
                        if (!page.hasMore || state.loadingMore) return@LaunchedEffect
                        snapshotFlow {
                            val lastVisible = listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1
                            shouldLoadMoreComments(lastVisible, page.items.size, page.hasMore, state.loadingMore)
                        }.distinctUntilChanged().collect { shouldLoad ->
                            if (shouldLoad) vm.loadMoreComments()
                        }
                    }
                    val listMod = if (isTv && firstFocus != null) {
                        Modifier.fillMaxSize().focusRestorer(firstFocus)
                    } else {
                        Modifier.fillMaxSize()
                    }
                    LazyColumn(
                        state = listState,
                        modifier = listMod,
                        contentPadding = PaddingValues(vertical = 2.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        itemsIndexed(page.items, key = { i, it -> "${it.id}:$i" }) { i, comment ->
                            if (!isTv) {
                                TouchCommentRow(
                                    comment, threads[replyThreadKey(i, comment)],
                                    toggleReplies = { vm.toggleCommentReplies(i, comment) },
                                    loadMoreReplies = { vm.loadCommentReplies(i, comment) },
                                    saveImages = vm::downloadImages,
                                    verifyReplies = { challenge ->
                                        vm.playback.session?.source?.let { source ->
                                            vm.startVerification(source, challenge) { vm.loadCommentReplies(i, comment) }
                                        }
                                    },
                                )
                                return@itemsIndexed
                            }
                            CommentRow(
                                c = comment,
                                modifier = if (i == 0 && firstFocus != null) Modifier.focusRequester(firstFocus) else Modifier,
                                onFocus = { focused ->
                                    if (focused && shouldLoadMoreComments(i, page.items.size, page.hasMore, state.loadingMore)) {
                                        vm.loadMoreComments()
                                    }
                                },
                            )
                        }
                        when {
                            state.loadingMore -> item(key = "comments-loading-more") {
                                Text(
                                    "正在加载更多评论…",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TvColors.textDim,
                                    modifier = Modifier.padding(vertical = 6.dp),
                                )
                            }
                            state.loadMoreError != null -> item(key = "comments-load-more-error") {
                                Row(
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    modifier = Modifier.padding(vertical = 4.dp),
                                ) {
                                    Text(state.loadMoreError, style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
                                    PillButton("重试", { vm.loadMoreComments() })
                                }
                            }
                            !page.hasMore -> item(key = "comments-end") {
                                Text(
                                    "没有更多评论了",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = TvColors.textFaint,
                                    modifier = Modifier.padding(vertical = 6.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

/** Fetched replies replace the inline previews once a page is in; previews stay up while it loads or fails. */
private fun shownReplies(comment: Comment, thread: ReplyThread?): List<CommentReply> =
    thread?.page?.items?.takeIf { it.isNotEmpty() }?.map {
        CommentReply(it.author, it.text, it.images, it.id, it.avatar, it.replyTo, it.timeText)
    } ?: comment.replies

private fun formatLoadedComments(items: List<Comment>, threads: Map<String, ReplyThread>) = buildString {
    fun line(author: String, text: String) {
        if (author.isNotBlank()) append("$author：")
        append(text)
    }
    items.forEachIndexed { index, comment ->
        if (index > 0) append("\n\n")
        line(comment.author, comment.text)
        val thread = threads[replyThreadKey(index, comment)]
        if (thread?.expanded == true) {
            for (reply in shownReplies(comment, thread)) {
                append("\n  › ")
                line(reply.author, reply.text)
            }
        }
    }
}

private fun copyComment(context: Context, text: String, success: String) {
    val copied = runCatching {
        val clipboard = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        clipboard.setPrimaryClip(ClipData.newPlainText("评论", text))
    }.isSuccess
    Toast.makeText(context, if (copied) success else "无法访问剪贴板", Toast.LENGTH_SHORT).show()
}

@Composable
private fun TouchCommentRow(
    comment: Comment,
    thread: ReplyThread?,
    toggleReplies: () -> Unit,
    loadMoreReplies: () -> Unit,
    saveImages: (List<String>) -> Unit,
    verifyReplies: (VerifyChallenge) -> Unit,
) {
    val accent = LocalAccent.current
    val expanded = thread?.expanded == true
    Row(Modifier.fillMaxWidth().background(TvColors.surface, RoundedCornerShape(10.dp)).padding(horizontal = 12.dp, vertical = 6.dp)) {
        CommentAvatar(comment.avatar, comment.author, 36.dp, Modifier.padding(top = 8.dp, end = 10.dp))
        Column(Modifier.weight(1f)) {
            val label = listOf(comment.author, comment.timeText).filter { it.isNotBlank() }.joinToString("  ·  ")
            SelectableComment(label, comment.text)
            CommentImages(comment.images, saveImages)
            val replyTotal = maxOf(comment.replyCount, comment.replies.size.toLong())
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (comment.likeCount > 0 || comment.replyCount > 0) {
                    Text("赞 ${comment.likeCount}   回复 ${comment.replyCount}", style = MaterialTheme.typography.labelSmall, color = TvColors.textFaint)
                }
                if (replyTotal > 0) {
                    Text(
                        if (expanded) "收起回复" else "展开 $replyTotal 条回复",
                        style = MaterialTheme.typography.labelMedium, color = accent,
                        modifier = Modifier.clickable(onClick = toggleReplies).padding(10.dp),
                    )
                }
            }
            if (expanded) Column(Modifier.fillMaxWidth()) {
                shownReplies(comment, thread).forEach { TouchReplyRow(it, saveImages) }
                val page = thread?.page
                val error = thread?.error
                when {
                    thread?.loading == true -> Text(
                        "正在加载回复…", style = MaterialTheme.typography.labelSmall, color = TvColors.textDim,
                        modifier = Modifier.padding(vertical = 6.dp),
                    )
                    error != null -> Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(error, style = MaterialTheme.typography.labelSmall, color = TvColors.textDim, modifier = Modifier.weight(1f, fill = false))
                        thread?.verify?.let { challenge ->
                            Text(
                                "去验证", style = MaterialTheme.typography.labelMedium, color = accent,
                                modifier = Modifier.clickable { verifyReplies(challenge) }.padding(10.dp),
                            )
                        }
                        Text(
                            "重试", style = MaterialTheme.typography.labelMedium, color = accent,
                            modifier = Modifier.clickable(onClick = loadMoreReplies).padding(10.dp),
                        )
                    }
                    page != null && page.hasMore && page.nextCursor.isNotEmpty() -> Text(
                        "加载更多回复", style = MaterialTheme.typography.labelMedium, color = accent,
                        modifier = Modifier.clickable(onClick = loadMoreReplies).padding(10.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun TouchReplyRow(reply: CommentReply, saveImages: (List<String>) -> Unit) {
    Row(Modifier.fillMaxWidth().padding(top = 4.dp)) {
        CommentAvatar(reply.avatar, reply.author, 24.dp, Modifier.padding(top = 10.dp, end = 8.dp))
        Column(Modifier.weight(1f)) {
            val who = if (reply.replyTo.isBlank()) reply.author else "${reply.author} 回复 ${reply.replyTo}"
            SelectableComment(listOf(who, reply.timeText).filter { it.isNotBlank() }.joinToString("  ·  "), reply.text)
            CommentImages(reply.images, saveImages)
        }
    }
}

/** The commenter's avatar through the core image proxy, or their initial on a plain disc when there is none. */
@Composable
private fun CommentAvatar(url: String, name: String, size: Dp, modifier: Modifier = Modifier) {
    Box(
        modifier.size(size).clip(CircleShape).background(TvColors.surfaceHigh).semantics { contentDescription = "$name 的头像" },
        contentAlignment = Alignment.Center,
    ) {
        if (url.isBlank()) {
            Text(name.trim().take(1).ifEmpty { "?" }, style = MaterialTheme.typography.labelMedium, color = TvColors.textDim)
        } else {
            Cover(url, Modifier.fillMaxSize())
        }
    }
}

/** The uploader's description: drag to select any part, or copy it whole (#811). */
@Composable
private fun VideoDescription(text: String, modifier: Modifier = Modifier, onCollapse: (() -> Unit)? = null) {
    val context = LocalContext.current
    Column(modifier) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text("简介", style = MaterialTheme.typography.titleSmall, color = TvColors.text, modifier = Modifier.weight(1f))
            Text(
                "全部复制", style = MaterialTheme.typography.labelMedium, color = LocalAccent.current,
                modifier = Modifier.clickable { copyComment(context, text, "已复制简介") }.padding(10.dp),
            )
            if (onCollapse != null) Text(
                "收起", style = MaterialTheme.typography.labelMedium, color = TvColors.textDim,
                modifier = Modifier.clickable(onClick = onCollapse).padding(10.dp),
            )
        }
        SelectionContainer(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState())) {
            Text(text, style = MaterialTheme.typography.bodyMedium, color = TvColors.text, modifier = Modifier.padding(end = 10.dp))
        }
    }
}

@Composable
private fun SelectableComment(label: String, text: String) {
    val context = LocalContext.current
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(
            label, style = MaterialTheme.typography.labelMedium, color = TvColors.textDim,
            maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
        )
        if (text.isNotBlank()) {
            Text(
                "复制", style = MaterialTheme.typography.labelMedium, color = LocalAccent.current,
                modifier = Modifier.clickable { copyComment(context, text, "已复制评论") }.padding(10.dp),
            )
        }
    }
    if (text.isNotBlank()) SelectionContainer {
        Text(text, style = MaterialTheme.typography.bodyMedium, color = TvColors.text)
    }
}

@Composable
private fun CommentImages(images: List<String>, onSave: ((List<String>) -> Unit)?) {
    if (images.isEmpty()) return
    var selected by remember(images) { mutableIntStateOf(-1) }
    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(6.dp)) {
        itemsIndexed(images) { index, url ->
            TvSurface(
                onClick = { selected = index },
                modifier = Modifier.size(84.dp).semantics { contentDescription = "评论图片 ${index + 1} / ${images.size}" },
            ) {
                Cover(url, Modifier.fillMaxSize())
            }
        }
    }
    if (selected in images.indices) {
        val close = { selected = -1 }
        Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            FullscreenImageOverlay(
                images = images, selectedIndex = selected, closeLabel = "返回评论",
                onSelect = { selected = it },
                onStep = { selected = (selected + it).coerceIn(images.indices) },
                onClose = close,
                onSave = onSave,
            )
        }
    }
}

@Composable
private fun CommentRow(c: Comment, modifier: Modifier, onFocus: ((Boolean) -> Unit)? = null) {
    Column(Modifier.fillMaxWidth().background(TvColors.surface, RoundedCornerShape(10.dp))) {
        TvSurface(onClick = {}, modifier = modifier.fillMaxWidth(), onFocus = onFocus) {
            Column(Modifier.padding(12.dp)) {
                Text("${c.author}  ·  ${c.timeText}", style = MaterialTheme.typography.labelMedium, color = TvColors.textDim)
                if (c.text.isNotBlank()) Text(c.text, style = MaterialTheme.typography.bodyMedium, color = TvColors.text, modifier = Modifier.padding(top = 4.dp))
                if (c.likeCount > 0 || c.replyCount > 0) Text("赞 ${c.likeCount}   回复 ${c.replyCount}", style = MaterialTheme.typography.labelSmall, color = TvColors.textFaint, modifier = Modifier.padding(top = 4.dp))
            }
        }
        CommentImages(c.images, onSave = null)
        for (reply in c.replies) {
            if (reply.images.isEmpty()) continue
            Text("${reply.author}：${reply.text}", style = MaterialTheme.typography.bodySmall, color = TvColors.textDim, modifier = Modifier.padding(horizontal = 12.dp))
            CommentImages(reply.images, onSave = null)
        }
    }
}

internal sealed interface DockAction {
    data class Interact(val action: InteractAction) : DockAction
    data object DownloadCover : DockAction
    data object ShareVideo : DockAction
    data object DownloadVideo : DockAction
    data object RefreshDouyin : DockAction
    data object DislikeDouyin : DockAction
    data object OpenCreator : DockAction
    data object OpenDetail : DockAction
    data object RelatedWorks : DockAction
    data object ToggleDanmaku : DockAction
    data object ToggleLiveDanmakuSidebar : DockAction
    data object PlaybackOptions : DockAction
    data object SleepTimer : DockAction
    data object ToggleClean : DockAction
    data object SwitchMode : DockAction
}

internal data class DockButton(
    val label: String,
    val action: DockAction,
    val icon: Glyph? = null,
    val selected: Boolean = false,
    val text: String = label,
)

private fun speedText(speed: Float) = "${speed}×"

/** The picker button's text: active quality, picked speed, and video scale, or null when nothing to pick. */
internal fun playbackOptionsText(s: PlaySession, speed: Float, videoScale: VideoScaleMode? = null): String? {
    val base = listOfNotNull(
        if (s.qualities.isEmpty()) null else s.qualities.firstOrNull { it.active }?.let { "画质 ${it.label}" } ?: "画质",
        if (s.audioQualities.isEmpty()) null else s.audioQualities.firstOrNull { it.active }?.let { "音质 ${it.label}" } ?: "音质",
        if (s.isLive) null else "倍速 ${speedText(speed)}",
    )
    val scalePart = videoScale?.let { if (base.isEmpty()) "画面 ${it.label}" else it.label }
    return (base + listOfNotNull(scalePart)).joinToString(" · ").ifEmpty { null }
}

internal fun shortFeedButtons(
    session: PlaySession?,
    clean: Boolean,
    speed: Float = 1f,
    relatedCount: Int = 0,
    sleepState: SleepTimerState = SleepTimerState.Off,
    canOpenCreator: Boolean = canOpenCreatorPage(session, null),
    canOpenDetail: Boolean = false,
    danmakuEnabled: Boolean? = null,
    liveSidebarOpen: Boolean? = null,
    includeSwitchMode: Boolean = false,
    videoScale: VideoScaleMode? = null,
    /** Touch screens also share and download the video (#742). */
    touch: Boolean = false,
    download: VideoDownload? = null,
) = buildList {
    val actions = session?.actions
    if (actions?.canFollow == true) {
        val isDrama = session.source == Mode.HONGGUO
        val text = when {
            isDrama && actions.followed -> "已追剧"
            isDrama -> "追剧"
            actions.followed -> "已关注"
            else -> "关注"
        }
        add(DockButton("关注", DockAction.Interact(InteractAction.FOLLOW), if (actions.followed) null else Glyph.Plus, actions.followed, text))
    }
    if (actions?.canLike == true) {
        val text = when {
            includeSwitchMode && actions.liked -> "取消点赞"
            actions.likeCount > 0 -> "点赞 ${actions.likeCount}"
            else -> "点赞"
        }
        add(DockButton("点赞", DockAction.Interact(InteractAction.LIKE), Glyph.Heart, actions.liked, text))
    }
    if (actions?.canCollect == true) {
        val text = if (actions.collected) "取消收藏" else "收藏"
        add(DockButton("收藏", DockAction.Interact(InteractAction.COLLECT), Glyph.Star, actions.collected, text))
    }
    if (session?.isDouyinShortVideo == true) {
        add(DockButton("刷新推荐", DockAction.RefreshDouyin, Glyph.Refresh))
        add(DockButton("不感兴趣", DockAction.DislikeDouyin, Glyph.Close))
    }
    if (!session?.cover.isNullOrBlank()) add(DockButton("下载封面", DockAction.DownloadCover, Glyph.Download))
    if (touch && session != null) {
        if (sessionShareUrl(session) != null) add(DockButton("分享", DockAction.ShareVideo, Glyph.Share))
        if (!session.isLive) {
            add(DockButton("下载视频", DockAction.DownloadVideo, Glyph.Download, selected = download != null, text = videoDownloadLabel(download)))
        }
    }
    if (canOpenCreator) add(DockButton("主页", DockAction.OpenCreator, Glyph.User, text = "作者主页"))
    if (canOpenDetail) add(DockButton("剧集详情", DockAction.OpenDetail, text = "查看剧集详情"))
    if (session?.source == Mode.HONGGUO || relatedCount > 0) {
        val text = if (relatedCount > 0) "相关作品 ($relatedCount)" else "相关作品"
        add(DockButton("相关作品", DockAction.RelatedWorks, text = text))
    }
    if (danmakuEnabled != null && session?.danmaku?.supported == true) {
        add(DockButton("弹幕", DockAction.ToggleDanmaku, selected = danmakuEnabled, text = if (danmakuEnabled) "弹幕：开" else "弹幕：关"))
    }
    if (liveSidebarOpen != null && supportsTvLiveDanmakuSidebar(session)) {
        add(DockButton("弹幕列表", DockAction.ToggleLiveDanmakuSidebar, selected = liveSidebarOpen, text = tvLiveSidebarToggleLabel(liveSidebarOpen)))
    }
    session?.let { playbackOptionsText(it, speed, videoScale) }?.let { add(DockButton("画质倍速", DockAction.PlaybackOptions, text = it)) }
    add(
        DockButton(
            label = "定时",
            action = DockAction.SleepTimer,
            selected = sleepState.isActive,
            text = sleepTimerButtonLabel(sleepState),
        ),
    )
    add(DockButton(if (clean) "显示信息" else "清屏", DockAction.ToggleClean))
    if (includeSwitchMode) add(DockButton("切换平台", DockAction.SwitchMode, text = "切换平台"))
}

private fun AppViewModel.pressDock(
    action: DockAction,
    toggleLiveSidebar: (() -> Unit)? = null,
    toggleClean: () -> Unit,
) = when (action) {
    is DockAction.Interact -> if (action.action == InteractAction.COLLECT) collectFromPlayer() else interact(action.action)
    DockAction.DownloadCover -> downloadCover(sessionCoverUrl(playback.session))
    DockAction.ShareVideo -> shareCurrentVideo()
    DockAction.DownloadVideo -> toggleVideoDownload()
    DockAction.RefreshDouyin, DockAction.DislikeDouyin -> {
        if ((remote as? RemoteState.ShortFeed)?.phase == ShortPhase.ACTION_DOCK) intent(UiIntent.PickedFromList)
        if (action == DockAction.RefreshDouyin) refreshDouyinRecommend() else dislikeDouyinVideo()
    }
    DockAction.OpenCreator -> openCurrentPlayerCreator()
    DockAction.OpenDetail -> openCurrentPlayerDetail()
    DockAction.RelatedWorks -> openRelatedWorksDrawer()
    DockAction.ToggleDanmaku -> updateSettings { it.copy(danmakuEnabled = !it.danmakuEnabled) }
    DockAction.ToggleLiveDanmakuSidebar -> {
        toggleLiveSidebar?.invoke()
        if ((remote as? RemoteState.ShortFeed)?.phase == ShortPhase.ACTION_DOCK) intent(UiIntent.PickedFromList)
        Unit
    }
    DockAction.PlaybackOptions -> intent(UiIntent.OpenPlaybackOptions)
    DockAction.SleepTimer -> openSleepTimerModal()
    DockAction.ToggleClean -> toggleClean()
    DockAction.SwitchMode -> openModePickerFromContextMenu()
}

/** The vertical feed's quality, speed, and video scale picker: a pick applies at once and closes it. */
@Composable
private fun PlaybackOptionsPanel(vm: AppViewModel, s: PlaySession, modifier: Modifier) {
    val isTv = LocalIsTv.current
    val pb = vm.playback
    val first = remember { FocusRequester() }
    fun picked() = vm.intent(UiIntent.PickedFromList)
    val qualityFocused = s.qualities.indexOfFirst { it.active }.coerceAtLeast(0)
    val speedFocused = PlaybackController.SPEEDS.indexOfFirst { it == pb.speed }.coerceAtLeast(0)
    fun focusFirst(on: Boolean) = if (isTv && on) Modifier.focusRequester(first) else Modifier
    Column(
        modifier
            .background(Color(0xE6101014), RoundedCornerShape(16.dp))
            .padding(16.dp)
            .verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        if (s.qualities.isNotEmpty()) {
            Text("画质", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                s.qualities.forEachIndexed { i, q ->
                    PillButton(q.label, { if (!q.active) vm.switchQuality(q.id); picked() }, focusFirst(i == qualityFocused), selected = q.active)
                }
            }
        }
        if (s.audioQualities.isNotEmpty()) {
            val audioFocused = s.audioQualities.indexOfFirst { it.active }.coerceAtLeast(0)
            Text("音质", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                s.audioQualities.forEachIndexed { i, q ->
                    PillButton(q.label, { if (!q.active) vm.switchAudioQuality(q.id); picked() }, focusFirst(s.qualities.isEmpty() && i == audioFocused), selected = q.active)
                }
            }
        }
        val quickAudioTracks = if (s.audioTracks.size > 1) s.audioTracks else pb.embeddedAudioTracks
        if (quickAudioTracks.size > 1) {
            Text("音轨", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                quickAudioTracks.forEach { t ->
                    PillButton(t.label, { if (!t.active) vm.switchAudioTrack(t.id); picked() }, selected = t.active)
                }
            }
        }
        if (!s.isLive) {
            Text("倍速", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                PlaybackController.SPEEDS.forEachIndexed { i, sp ->
                    PillButton(speedText(sp), { pb.setPlaybackSpeed(sp); picked() }, focusFirst(s.qualities.isEmpty() && s.audioQualities.isEmpty() && i == speedFocused), selected = sp == pb.speed)
                }
            }
        }
        Text("画面缩放", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            VideoScaleMode.entries.forEach { mode ->
                val selected = vm.settings.shortVideoScale == mode
                PillButton(
                    mode.label,
                    {
                        vm.updateSettings { it.copy(shortVideoScale = mode) }
                        picked()
                    },
                    focusFirst(s.qualities.isEmpty() && s.audioQualities.isEmpty() && s.isLive && selected),
                    selected = selected,
                )
            }
        }
    }
    if (isTv) LaunchedEffect(s.sessionId) {
        repeat(3) {
            withFrameNanos { }
            if (runCatching { first.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
        }
    }
}

@Composable
private fun ActionDock(
    vm: AppViewModel,
    buttons: List<DockButton>,
    maxWidth: Dp,
    positionMs: Long = 0L,
    durationMs: Long = 0L,
    onSeek: ((Long) -> Unit)? = null,
    onToggleLiveSidebar: (() -> Unit)? = null,
    toggleClean: () -> Unit,
) {
    val first = remember { FocusRequester() }
    var hasFocus by remember { mutableStateOf(false) }
    val canSeek = durationMs > 0L && onSeek != null
    val accent = LocalAccent.current
    BackHandler { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
    // As wide as its widest button, capped to the available width so 「画质 1080P · 倍速 1.25×」 is never cut.
    Column(
        Modifier
            .width(IntrinsicSize.Max)
            .widthIn(min = DOCK_MIN_WIDTH, max = maxWidth)
            .verticalScroll(rememberScrollState())
            .onFocusChanged { hasFocus = it.hasFocus }
            .focusProperties { onExit = { cancelFocusChange() } }
            .focusRestorer(first)
            .focusGroup(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (canSeek) {
            val fraction = (positionMs.toFloat() / durationMs.coerceAtLeast(1)).coerceIn(0f, 1f)
            Column(
                Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 2.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    "进度 ${formatTime(positionMs / 1000)} / ${formatTime(durationMs / 1000)}",
                    style = MaterialTheme.typography.labelMedium,
                    color = TvColors.textDim,
                    maxLines = 1,
                )
                Canvas(Modifier.fillMaxWidth().height(4.dp)) {
                    val corner = CornerRadius(size.height / 2f)
                    drawRoundRect(Color(0x44FFFFFF), Offset.Zero, size, corner)
                    drawRoundRect(accent, Offset.Zero, Size(size.width * fraction, size.height), corner)
                }
            }
            PillButton(
                "快退 ${SHORT_SEEK_STEP_SEC}s",
                { onSeek(shortSeekTarget(positionMs, durationMs, -SHORT_SEEK_STEP_SEC)) },
                Modifier.fillMaxWidth().focusRequester(first),
                leading = Glyph.Rewind,
            )
            PillButton(
                "快进 ${SHORT_SEEK_STEP_SEC}s",
                { onSeek(shortSeekTarget(positionMs, durationMs, SHORT_SEEK_STEP_SEC)) },
                Modifier.fillMaxWidth(),
                leading = Glyph.FastForward,
            )
        }
        buttons.forEachIndexed { index, button ->
            val baseMod = if (!canSeek && index == 0) Modifier.fillMaxWidth().focusRequester(first) else Modifier.fillMaxWidth()
            val mod = if (button.action == DockAction.ToggleLiveDanmakuSidebar) baseMod.testTag(TV_LIVE_SIDEBAR_TOGGLE_TAG) else baseMod
            PillButton(
                button.text,
                { vm.pressDock(button.action, onToggleLiveSidebar, toggleClean) },
                mod,
                leading = button.icon,
                selected = button.selected,
            )
        }
    }
    LaunchedEffect(buttons.size, canSeek) {
        if ((buttons.isEmpty() && !canSeek) || hasFocus) return@LaunchedEffect
        repeat(3) {
            withFrameNanos { }
            if (runCatching { first.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
        }
    }
}
