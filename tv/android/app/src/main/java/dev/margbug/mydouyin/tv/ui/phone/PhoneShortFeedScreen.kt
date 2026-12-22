package dev.margbug.mydouyin.tv.ui.phone

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.LocalPipController
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.authorAvatarUrl
import dev.margbug.mydouyin.tv.core.episodeIndex
import dev.margbug.mydouyin.tv.core.isDouyinShortVideo
import dev.margbug.mydouyin.tv.core.isDynamicPostCard
import dev.margbug.mydouyin.tv.core.isUserCard
import dev.margbug.mydouyin.tv.image.downloadCover
import dev.margbug.mydouyin.tv.player.AudioLaneKind
import dev.margbug.mydouyin.tv.player.DanmakuLayer
import dev.margbug.mydouyin.tv.player.FeedPoolEntry
import dev.margbug.mydouyin.tv.player.PhoneFeedPlayerPool
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.SHORT_SLIDE_NEIGHBOR_TAG
import dev.margbug.mydouyin.tv.player.ShortSlide
import dev.margbug.mydouyin.tv.player.SidewaysZone
import dev.margbug.mydouyin.tv.player.SpeedBoostBadge
import dev.margbug.mydouyin.tv.player.TouchLock
import dev.margbug.mydouyin.tv.player.TouchPlayerHeader
import dev.margbug.mydouyin.tv.player.TouchPlayerOrientation
import dev.margbug.mydouyin.tv.player.TouchPlayerSurface
import dev.margbug.mydouyin.tv.player.StageTap
import dev.margbug.mydouyin.tv.player.TouchStageGestures
import dev.margbug.mydouyin.tv.player.shortFeedTap
import dev.margbug.mydouyin.tv.player.TouchStageLayout
import dev.margbug.mydouyin.tv.player.VerticalPan
import dev.margbug.mydouyin.tv.player.WarmSlotFrame
import dev.margbug.mydouyin.tv.player.canOpenCreatorPage
import dev.margbug.mydouyin.tv.player.feedPoolCapacity
import dev.margbug.mydouyin.tv.player.isLowRamDevice
import dev.margbug.mydouyin.tv.player.listenTitleFor
import dev.margbug.mydouyin.tv.player.resolveTouchStageLayout
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Cover
import dev.margbug.mydouyin.tv.ui.LocalCoverUrl
import dev.margbug.mydouyin.tv.ui.LocalInMultiWindow
import dev.margbug.mydouyin.tv.ui.LocalTouchLayout
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.ShortDrawerTab
import dev.margbug.mydouyin.tv.ui.TouchLayout
import dev.margbug.mydouyin.tv.ui.designsystem.LocalPhoneSwipeBack
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSwipeBackRulesEffect
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.previousEpisodeInfo
import dev.margbug.mydouyin.tv.ui.reservationOnly
import dev.margbug.mydouyin.tv.ui.sleepTimerButtonLabel
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlin.math.roundToInt
import kotlinx.coroutines.launch
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import kotlin.math.abs

/** The video's own pieces, which stay in PlayerScreens: the stage (surface, cover, danmaku, captions) and the wheel. */
internal class ShortStageSlots(
    val stage: @Composable (coverUrl: String, modifier: Modifier, raisedSubtitles: Boolean, layout: TouchStageLayout) -> Unit,
    val wheel: @Composable (blocked: () -> Boolean) -> Modifier,
)

/**
 * Where the feed's sheets, swipes and back go. The full-screen player reaches them through the
 * remote state machine; the feed embedded in a Discover tab keeps its sheet phase itself and has
 * no back of its own (the tabs are its way out).
 */
internal class ShortFeedHost(
    val embedded: Boolean,
    val phase: ShortPhase,
    val drawerTab: ShortDrawerTab,
    /** True while this layer takes touches: nothing above it, no sheet open. */
    val interactive: Boolean,
    val openDrawer: (ShortDrawerTab) -> Unit,
    val openOptions: () -> Unit,
    val closeSheet: () -> Unit,
    val step: (Int) -> Unit,
    val back: (() -> Unit)?,
    /** Steps the top tabs over the feed, +1 next and -1 previous; null where the feed has none (#987). */
    val swipeTab: ((Int) -> Unit)? = null,
)

/**
 * The phone short feed, as iOS `ShortFeedViewController`: a full-bleed page with the caption and a
 * hairline scrubber at the bottom, the action rail on the right, a tap to pause and a double tap to like where
 * liking exists and 双击点赞 is on (elsewhere the 暂停手势 tap pauses and the other shows or hides the controls), hold for 2×, swipe up/down for the next page, pinch for clean screen, a right-edge swipe to the
 * creator, and sheets for comments, episodes and share/more. A warm pool keeps frame 0 of the next
 * page so a swipe lands on a picture. This is the full-screen player; [EmbeddedPhoneShortFeed] is the
 * same feed inside a Discover tab.
 */
@Composable
internal fun PhoneShortFeedScreen(vm: AppViewModel, state: RemoteState.ShortFeed, slots: ShortStageSlots) {
    val host = ShortFeedHost(
        embedded = false,
        phase = state.phase,
        drawerTab = vm.shortDrawerTab,
        interactive = vm.remote is RemoteState.ShortFeed && state.phase == ShortPhase.FEED_PLAYING,
        openDrawer = vm::openShortDrawer,
        openOptions = { vm.intent(UiIntent.OpenPlaybackOptions) },
        closeSheet = { if ((vm.remote as? RemoteState.ShortFeed)?.phase == state.phase) vm.intent(UiIntent.PickedFromList) },
        step = { step -> vm.onKey(KeyInput(if (step > 0) RemoteKey.DOWN else RemoteKey.UP)) },
        back = { vm.onKey(KeyInput(RemoteKey.BACK)) },
    )
    ShortFeedContent(vm, host, slots)
}

/**
 * The swipe feed of Discover's 推荐 / For You / 刷剧 (iOS embedded `ShortFeedViewController`): it
 * plays [cards] on the shared player while the tabs stay, under the shell's dark floating header,
 * from the video it was left on; a pull down on the first video reloads the channel. Leaving the
 * channel, the tab or the app's tabs for a page stops it.
 */
@Composable
internal fun EmbeddedPhoneShortFeed(vm: AppViewModel, mode: Mode, cards: List<MediaCard>) {
    val channel = vm.channelId ?: return
    val feedKey = vm.feedKey(mode, channel)
    val owner = remember { Any() }
    val first = cards.firstOrNull { !it.reservationOnly() && !it.isUserCard && !it.isDynamicPostCard }
    val onTop = vm.remote is RemoteState.Browse
    LaunchedEffect(feedKey, first, onTop) {
        if (onTop && first != null) vm.startEmbeddedShortFeed(feedKey, cards, owner)
    }
    DisposableEffect(owner) { onDispose { vm.stopEmbeddedShortFeed(owner) } }
    // With the header hidden by 界面显隐与防烧屏, the first back brings it back instead of leaving (#1032).
    val overlay = vm.phoneOverlay
    BackHandler(enabled = onTop && overlay.appearance.topBar != OverlayTopBar.SHOW && !overlay.topPeek) {
        overlay.topPeek = true
        vm.showToast("已临时显示顶部栏，可在设置中恢复默认")
    }
    DisposableEffect(overlay) { onDispose { overlay.topPeek = false } }

    var phase by remember(feedKey) { mutableStateOf(ShortPhase.FEED_PLAYING) }
    var drawerTab by remember(feedKey) { mutableStateOf(ShortDrawerTab.COMMENTS) }
    val playing = vm.embeddedFeedKey == feedKey && vm.playbackQueue?.feedKey == feedKey
    // Douyin 推荐 turns for its 横屏 pill, or with 横屏视频自动横屏播放 for a wide video; never in a shared window (#1021, #969).
    if (mode == Mode.DOUYIN && onTop) {
        val auto = vm.douyinAutoLandscape && playing && vm.playback.session?.isDouyinShortVideo == true
        TouchPlayerOrientation(vm.playback, autoLandscape = auto, orientationPref = vm.touchOrientation)
    }
    val refreshing = vm.feeds[feedKey]?.load is Load.Loading
    Box(Modifier.fillMaxSize().background(Color.Black)) {
        if (!playing) {
            val coverOf = LocalCoverUrl.current
            first?.let { Cover(coverOf(it), Modifier.matchParentSize(), alpha = 0.6f) }
            PhoneText(
                if (first == null && !refreshing) "这个频道还没有视频" else "加载中…",
                Modifier.align(Alignment.Center),
                style = onVideo(PhoneTypography.label),
            )
            return@Box
        }
        val host = ShortFeedHost(
            embedded = true,
            phase = phase,
            drawerTab = drawerTab,
            interactive = vm.remote is RemoteState.Browse && phase == ShortPhase.FEED_PLAYING,
            openDrawer = { tab ->
                drawerTab = tab
                phase = ShortPhase.SIDE_DRAWER
            },
            openOptions = { phase = ShortPhase.OPTIONS },
            closeSheet = { phase = ShortPhase.FEED_PLAYING },
            step = { delta ->
                if (delta < 0 && vm.playbackQueue?.index == 0) vm.refreshEmbeddedShortFeed(feedKey) else vm.stepShortFeed(delta)
            },
            back = null,
            swipeTab = { vm.stepChannel(it) },
        )
        ShortFeedContent(vm, host, embeddedStageSlots(vm))
        if (refreshing) {
            TopPill(
                "正在刷新…",
                Modifier.align(Alignment.TopCenter).windowInsetsPadding(WindowInsets.statusBars).padding(top = EmbeddedHeaderHeight),
            )
        }
    }
}

/** The shell's floating header over the embedded feed, under the status bar. */
private val EmbeddedHeaderHeight = 60.dp

/**
 * The embedded feed's stage: the cover until the first frame, then the shared player's surface, and
 * the video's danmaku below the shell's header (#1008).
 */
@Composable
private fun embeddedStageSlots(vm: AppViewModel): ShortStageSlots = remember(vm) {
    ShortStageSlots(
        stage = { coverUrl, modifier, _, layout ->
            val pb = vm.playback
            Box(modifier, contentAlignment = layout.alignment) {
                val sized = layout.stageSize?.let { Modifier.padding(top = layout.topPadding).size(it) } ?: Modifier.fillMaxSize()
                TouchPlayerSurface(pb, sized, layout.mode)
                if (!pb.renderedFirstFrame && coverUrl.isNotBlank()) Cover(coverUrl, sized, contentScale = layout.coverScale)
                DanmakuLayer(
                    pb, vm.settings, pb.session?.isLive == true,
                    Modifier.align(Alignment.TopCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                        .padding(top = EmbeddedHeaderHeight),
                )
                // The hold for 2× shows its badge here too, under the shell's header (#1070).
                if (pb.boosted) {
                    SpeedBoostBadge(
                        Modifier.align(Alignment.TopCenter)
                            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                            .padding(top = EmbeddedHeaderHeight + 12.dp),
                    )
                }
            }
        },
        wheel = { Modifier },
    )
}

@Composable
private fun ShortFeedContent(vm: AppViewModel, host: ShortFeedHost, slots: ShortStageSlots) {
    val pb = vm.playback
    val session = pb.session
    val queue = vm.playbackQueue
    val card = queue?.current
    val coverOf = LocalCoverUrl.current
    val coverUrl = card?.let(coverOf) ?: session?.cover.orEmpty()
    val drawer = host.phase == ShortPhase.SIDE_DRAWER && session != null
    val options = host.phase == ShortPhase.OPTIONS && session != null
    var douyinShareOpen by remember(session?.sessionId) { mutableStateOf(false) }
    val listening = vm.audio.queue?.kind == AudioLaneKind.FEED
    var clean by rememberSaveable { mutableStateOf(false) }
    // The tap that does not pause hides the controls, and shows them again (#868).
    var hidden by rememberSaveable { mutableStateOf(false) }
    // 锁屏 (#1119): locked, the feed takes no touch but the one that brings up the unlock key.
    val onTop = if (host.embedded) vm.remote is RemoteState.Browse else vm.remote is RemoteState.ShortFeed
    var lock by remember { mutableStateOf(TouchLock.OPEN) }
    LaunchedEffect(onTop) {
        if (!onTop) {
            lock = TouchLock.OPEN
            douyinShareOpen = false
        }
    }
    val douyinShare = douyinShareOpen && session != null && session.source == Mode.DOUYIN
    val locked = lock.locked
    val mode = shortCellMode(session, card, embedded = host.embedded)
    val live = session?.isLive == true
    val canShowProgress = session != null && !live
    var seekRevision by remember(session?.sessionId) { mutableIntStateOf(0) }
    val (positionMs, durationMs) = rememberShortProgress(pb, session?.sessionId, seekRevision)
    val hasProgress = canShowProgress && durationMs > 0L
    var scrubMs by remember(session?.sessionId) { mutableStateOf<Long?>(null) }
    var scrubStartMs by remember(session?.sessionId) { mutableLongStateOf(0L) }
    fun seekTo(targetMs: Long) {
        pb.seekTo(targetMs)
        seekRevision++
    }
    // The tablet's 全屏 button folds the sidebar and channel strip away while keeping the controls (#894).
    var fullScreen by rememberSaveable { mutableStateOf(false) }
    val fullScreenButton = host.embedded && LocalTouchLayout.current == TouchLayout.Tablet
    BackHandler(enabled = fullScreen) { fullScreen = false }
    // A phone turns Douyin with 横屏 / 竖屏: the full-screen feed in its header, 推荐 with its own pill (#1021).
    // Turned, 推荐 fills the screen and back turns it upright again.
    val canTurn = !fullScreenButton && !LocalInMultiWindow.current && LocalActivity.current != null &&
        (session?.source ?: card?.source) == Mode.DOUYIN
    val landscapeNow = LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE
    val turned = host.embedded && canTurn && landscapeNow
    BackHandler(enabled = turned) { pb.turnLandscape(false) }
    val turnedDouyin = canTurn && landscapeNow && LocalTouchLayout.current == TouchLayout.Phone && session?.isDouyinShortVideo == true
    // In the embedded feed, clean screen also hides the shell's header and the tablet sidebar (#866).
    val hideShell = host.embedded && (clean || hidden || fullScreen || turned || locked)
    DisposableEffect(hideShell) {
        vm.cleanScreenChromeHidden = hideShell
        onDispose { vm.cleanScreenChromeHidden = false }
    }
    fun setClean(on: Boolean) {
        if (clean == on) return
        clean = on
        vm.showToast(if (on) "已进入清屏，双指捏合可退出" else "已退出清屏")
    }
    fun toggleControls() {
        if (clean) setClean(false) else hidden = !hidden
    }

    val pool = rememberWarmPool(vm, queue?.cards, queue?.index, stepsEpisodes = vm.swipeStepsEpisodes)
    val haptics = LocalHapticFeedback.current
    // Full-screen landscape on a phone pans brightness and volume at its sides, as the long player did for 红果 (#1081).
    val meters = rememberStageMeters()
    DisposableEffect(meters) { onDispose { meters.restoreBrightness() } }
    val phoneFullWindow = LocalTouchLayout.current == TouchLayout.Phone && !LocalInMultiWindow.current
    // The full-screen feed floats into picture-in-picture as the long player does: the window shows the picture alone.
    val pip = LocalPipController.current.takeUnless { host.embedded }
    val inPip = pip?.inPip == true
    val gestures = host.interactive && !douyinShare && session != null && !listening && !inPip && !locked
    val slideScope = rememberCoroutineScope()
    // A drama opened on its own slides through its episodes as a feed through its cards (#1069).
    val slide = remember(vm) {
        ShortSlide(slideScope, { shortSlidePage(vm) }) { dir ->
            shortSlidePage(vm)?.let { it.keyAt(it.index + dir) } != null
        }
    }
    val page = shortSlidePage(vm)
    // Only a drag slides between episodes: auto-play, a pick, a button or a key land in place on the last frame (#1121).
    LaunchedEffect(page?.index, page?.key) { slide.follow(animate = !vm.swipeStepsEpisodes) }

    // The pushed feed follows a swipe back (iOS: 44pt edge, or anywhere the page leaves the drag),
    // except in clean screen, while scrubbing, under its drawer or options, or from the scrubber zone.
    val swipeBack = !host.embedded && LocalPhoneSwipeBack.current != null
    val bottomGuardPx = with(LocalDensity.current) { SHORT_SWIPE_BACK_BOTTOM_GUARD.toPx() }
    if (swipeBack) {
        val outsideScrubber = { at: Offset -> at.y < slide.height - bottomGuardPx }
        PhoneSwipeBackRulesEffect(
            blocked = clean || scrubMs != null || drawer || options || douyinShare || !gestures,
            shouldBegin = outsideScrubber,
            allowFullWidth = outsideScrubber,
        )
    }

    val overlay = vm.phoneOverlay
    val look = overlay.appearance
    FeedOnScreenEffect(overlay, onTop)
    val stageBounds = remember { PlacedBounds() }
    var touches by remember { mutableIntStateOf(0) }
    BoxWithConstraints(
        Modifier.fillMaxSize().background(Color.Black).onPlaced { stageBounds.coords = it }.onEveryTouch { touches++ }
            .then(slots.wheel { scrubMs != null || locked })
            .then(
                if (!gestures) Modifier else Modifier.feedEdgeGestures(
                    onPinch = { out ->
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        setClean(out)
                    },
                    onCreator = if (canOpenCreatorPage(session, card)) vm::openCurrentPlayerCreator else null,
                    // The swipe-back container moves the page with the finger instead.
                    onBack = if (swipeBack) null else host.back,
                ),
            ),
    ) {
        val portrait = maxHeight >= maxWidth
        // A Douyin video turned to landscape on a phone starts on the picture alone with 横屏进入时自动隐藏作者信息; a tap
        // there shows or hides the author, caption and controls with a play/pause key (#1080). Portrait is unchanged.
        val douyinLandscape = turnedDouyin && !portrait
        var landscapeInfo by rememberSaveable(douyinLandscape) { mutableStateOf(!vm.douyinLandscapeHidesInfo) }
        val controlsHidden = if (douyinLandscape) !landscapeInfo else hidden
        slide.height = constraints.maxHeight.toFloat()
        val topSafeInset = with(LocalDensity.current) {
            WindowInsets.statusBars.union(WindowInsets.displayCutout).getTop(this).toDp()
        }
        // The embedded feed sits under the shell's floating header.
        val topChrome = topSafeInset + if (host.embedded) EmbeddedHeaderHeight else 52.dp
        val layout = resolveTouchStageLayout(vm.settings.shortVideoScale, maxWidth, maxHeight, pb.videoAspect, topSafeInset)
        if (!portrait && !layout.fillsParent && !vm.settings.oledPureBlack && coverUrl.isNotEmpty()) {
            Cover(coverUrl, Modifier.matchParentSize().blur(48.dp), alpha = 0.32f)
            Box(Modifier.matchParentSize().background(Color(0x66000000)))
        }
        if (slide.moving && page != null) {
            val episodes = session?.takeIf { vm.swipeStepsEpisodes }?.episodes
            val q = vm.playbackQueue
            for (side in listOf(-1, 1)) {
                val at = page.index + side
                val neighbor = if (episodes != null) episodes.getOrNull(at) else q?.cards?.getOrNull(at)
                if (neighbor == null) continue
                Box(
                    Modifier.matchParentSize()
                        .offset { IntOffset(0, (slide.offset + side * slide.height).roundToInt()) }
                        .testTag(SHORT_SLIDE_NEIGHBOR_TAG)
                        .background(Color.Black),
                ) {
                    if (neighbor is MediaCard) {
                        Cover(coverOf(neighbor), Modifier.fillMaxSize(), contentScale = layout.coverScale)
                    } else {
                        EpisodeSlideCard(coverUrl, at + 1, loading = false, modifier = Modifier.fillMaxSize())
                    }
                }
            }
        }
        val stageOffset = Modifier.matchParentSize().offset { IntOffset(0, slide.offset.roundToInt()) }
        slots.stage(coverUrl, stageOffset, !clean, layout)
        WarmFrame(pool, vm, stageOffset)
        EpisodeLoadingCover(vm, coverUrl, slid = page?.key != null && page.key == slide.slidIn, stageOffset)

        // Landscape playback hides the status bar, so pulling the shade down from the top edge reaches the
        // stage; a swipe that starts in the top bar band never steps the feed (#882).
        val stepBandPx = with(LocalDensity.current) { if (portrait) 0f else topChrome.toPx() }
        val hearts = remember { mutableStateListOf<HeartBurst>() }
        var userPaused by remember(session?.sessionId) { mutableStateOf(false) }
        LaunchedEffect(pb.isPlaying) { if (pb.isPlaying) userPaused = false }
        // Douyin's sideways swipes (#987): the top quarter steps the top tabs, or opens the author where there are
        // none; the middle opens the author on a leftward swipe, as the avatar does; the bottom quarter seeks.
        val openCreator = if (canOpenCreatorPage(session, card)) vm::openCurrentPlayerCreator else null
        val sideways = if (session?.source != Mode.DOUYIN) null else { zone: SidewaysZone, leftward: Boolean ->
            val swipeTab = host.swipeTab
            when {
                zone == SidewaysZone.TOP && swipeTab != null -> swipeTab(if (leftward) 1 else -1)
                leftward -> openCreator?.invoke()
            }
        }
        fun playPause() {
            val pausing = pb.player?.playWhenReady == true
            pb.togglePlayPause()
            userPaused = pausing
        }
        fun likeAt(at: Offset) {
            hearts += HeartBurst(System.nanoTime(), at, listOf(-14f, -6f, 6f, 14f).random())
            val actions = pb.session?.actions
            if (actions?.canLike == true && !actions.liked) vm.interact(InteractAction.LIKE)
        }
        // 四象限自定义手势 (#1032): what a bound double tap or hold runs.
        val quadrantActions = QuadrantActions(
            like = ::likeAt,
            comments = { host.openDrawer(ShortDrawerTab.COMMENTS) },
            collect = vm::collectFromPlayer,
            share = host.openOptions,
            creator = { openCreator?.invoke() ?: vm.showToast("这条内容没有作者主页") },
            clean = { setClean(!clean) },
            playPause = ::playPause,
            step = host.step,
        )
        var holdingBoost by remember { mutableStateOf(false) }
        LaunchedEffect(session?.sessionId, holdingBoost, live) {
            if (holdingBoost && !live && session != null && !pb.boosted) pb.boost(true)
        }
        DisposableEffect(pb) {
            onDispose {
                if (holdingBoost) {
                    holdingBoost = false
                    pb.boost(false)
                }
            }
        }
        // A hold on the rail is a hold on the quadrant of the picture under it.
        fun railHold(window: Offset) {
            val at = stageBounds.fromWindow(window)
            val action = at?.let { overlay.gestures.resolve(QuadrantGesture.LONG_PRESS, it, stageBounds.size) } ?: GestureAction.DEFAULT
            if (!quadrantActions.run(action, at ?: Offset.Zero)) {
                holdingBoost = true
                pb.boost(true)
            }
        }
        if (gestures) {
            StageGestures(
                vm, live,
                onPause = ::playPause,
                tapTogglesControls = douyinLandscape,
                onToggleControls = { if (douyinLandscape && !clean) landscapeInfo = !landscapeInfo else toggleControls() },
                onLike = ::likeAt,
                quadrant = quadrantActions,
                onSeek = ::seekTo,
                onStep = host.step,
                onHoldBoostChange = { holdingBoost = it },
                stepsFrom = { at -> at.y >= stepBandPx },
                slide = slide,
                onSideways = sideways,
                verticalPan = if (portrait || !phoneFullWindow) null else { at, stage ->
                    feedMeterAt(at.x / stage.width.coerceAtLeast(1))?.let { meters.begin(it, stage.height.toFloat()) }
                },
                modifier = Modifier.matchParentSize(),
            )
        }
        hearts.toList().forEach { burst -> key(burst.id) { HeartBurstView(burst) { hearts.remove(burst) } } }

        val chrome = !clean && !controlsHidden && !drawer && !options && !douyinShare && !listening && !inPip && !locked
        // 自动隐藏控制栏 (#1118): a tap brings them back; pausing, scrubbing or a sheet keeps them.
        val autoHide = !douyinLandscape && autoHidesControls(look.autoHideControls, session)
        AutoHideControlsEffect(
            running = autoHide && chrome && pb.isPlaying && scrubMs == null && !pb.boosted,
            restart = if (autoHide) touches to session?.sessionId else null,
        ) { hidden = true }
        val controlsOpacity = look.effectiveControlsAlpha()
        if (douyinLandscape && chrome) {
            LandscapePlayPauseKey(
                paused = userPaused || !pb.isPlaying && pb.player?.playWhenReady == false,
                onClick = ::playPause,
                modifier = Modifier.align(Alignment.Center).alpha(controlsOpacity),
            )
        } else if (userPaused && !listening && !inPip) {
            PhoneIcon(PhoneIcons.Play, "已暂停", Modifier.align(Alignment.Center).size(64.dp), tint = Color(0xCCFFFFFF))
        }
        scrubMs?.let { target ->
            ScrubClockPill(scrubClockText(target, durationMs, scrubStartMs), Modifier.align(Alignment.Center))
        }
        meters.shown?.let { (kind, value) -> MeterPill(kind, value, Modifier.align(Alignment.Center)) }

        if (douyinLandscape && !landscapeInfo && !clean && !drawer && !options && !douyinShare && !listening && !inPip && !locked) {
            // The picture alone still keeps 竖屏 and 锁定横屏 a tap away (#1021), and the hairline progress under them.
            Column(
                Modifier.align(Alignment.BottomCenter).fillMaxWidth()
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
                    .padding(start = 14.dp, end = 10.dp, bottom = 4.dp)
                    .alpha(controlsOpacity),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TurnPills(TurnState(landscape = true, locked = pb.landscapeLocked, pill = true), pb)
                }
                if (hasProgress) {
                    HairlineScrubber(
                        positionMs, durationMs, scrubMs,
                        onScrub = { target ->
                            if (target != null && scrubMs == null) scrubStartMs = positionMs
                            scrubMs = target
                        },
                        onSeek = ::seekTo,
                        played = look.progressColor.color,
                    )
                }
            }
        }
        if ((controlsHidden || locked) && !douyinLandscape && hasProgress && !clean && !drawer && !options && !douyinShare && !listening && !inPip) {
            FeedPeekProgress(scrubMs ?: positionMs, durationMs, look, Modifier.align(Alignment.BottomCenter))
        }
        if (clean && !listening && !inPip && !locked) {
            // Landscape keeps the whole picture: the controls' tap or a pinch leaves clean screen (#882).
            if (portrait) {
                ExitCleanPill(
                    { setClean(false) },
                    Modifier.align(Alignment.BottomCenter)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
                        .padding(bottom = 24.dp)
                        .alpha(controlsOpacity),
                )
            }
        } else if (chrome && session != null) {
            if (mode == ShortCellMode.LIVE) {
                LiveStreamerPill(
                    name = session.author.ifBlank { card?.author.orEmpty() },
                    avatarUrl = avatarFor(vm, session, card),
                    likes = session.actions.likeCount,
                    canFollow = session.actions.canFollow,
                    followed = session.actions.followed,
                    onFollow = { vm.interact(InteractAction.FOLLOW) },
                    onOpen = if (canOpenCreatorPage(session, card)) vm::openCurrentPlayerCreator else null,
                    modifier = Modifier.align(Alignment.TopStart).padding(start = 12.dp, top = topChrome).alpha(controlsOpacity),
                )
            }
            ShortBottomChrome(
                vm, session, card, mode, host,
                turn = if (canTurn && session.isDouyinShortVideo && (host.embedded || landscapeNow)) {
                    TurnState(landscapeNow, pb.landscapeLocked, pill = host.embedded)
                } else null,
                positionMs = positionMs,
                durationMs = if (hasProgress) durationMs else 0L,
                scrubMs = scrubMs,
                onScrub = { target ->
                    if (target != null && scrubMs == null) scrubStartMs = positionMs
                    scrubMs = target
                },
                onSeek = ::seekTo,
                look = look,
                onRailHold = ::railHold,
                onRailRelease = {
                    holdingBoost = false
                    pb.boost(false)
                },
                onLock = {
                    lock = TouchLock.OPEN.iconTapped()
                    vm.showToast("已锁定屏幕")
                },
                modifier = Modifier.align(Alignment.BottomCenter).padding(
                    bottom = if (host.embedded && session.source == Mode.HONGGUO && !fullScreenButton) PhoneDockBottomClearance else 0.dp,
                ),
            )
            if (fullScreenButton) {
                PhoneIconButton(
                    if (fullScreen) PhoneIcons.Minimize else PhoneIcons.Maximize,
                    if (fullScreen) "退出全屏" else "全屏观看",
                    { fullScreen = !fullScreen },
                    Modifier.align(Alignment.TopEnd)
                        .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.End))
                        .padding(12.dp)
                        .alpha(controlsOpacity),
                    size = 40.dp,
                    containerColor = Color(0x66000000),
                    borderColor = Color(0x47FFFFFF),
                    tint = Color.White,
                )
            }
        }

        if (listening) ListenStage(vm, Modifier.matchParentSize())

        if (!host.embedded) {
            TouchPlayerHeader(
                pb, "", (chrome || session == null || listening) && !inPip && !locked,
                // Its 返回 is the way out, so 界面显隐与防烧屏 fades it but never hides it (#1032).
                Modifier.align(Alignment.TopCenter).alpha(look.topAlpha),
                autoLandscape = session?.isDouyinShortVideo != true || vm.douyinAutoLandscape,
                orientationPref = vm.touchOrientation,
                onFullScreen = { setClean(true) },
                onPip = if (pip?.supported == true && session != null && !listening) ({ if (!pip.enter()) vm.showToast("当前设备暂不支持画中画") }) else null,
            ) { host.back?.invoke() }
        }

        if (!listening && !inPip) {
            EpisodeLandingHint(vm, Modifier.align(Alignment.TopCenter).padding(top = topChrome + 8.dp))
        }

        if (!inPip) {
            PhoneScreenLock(lock, controlsShown = false) { next ->
                if (locked && !next.locked) {
                    hidden = false
                    vm.showToast("已解锁屏幕")
                }
                lock = next
            }
        }

        if (options) {
            val context = LocalContext.current
            FeedSheet(host.embedded) {
                PhoneShortMoreSheet(
                    session = session!!,
                    speed = pb.speed,
                    scale = vm.settings.shortVideoScale,
                    clean = clean,
                    actions = moreActions(
                        vm = vm,
                        session = session,
                        card = card,
                        context = context,
                        toggleClean = { setClean(!clean) },
                        onDouyinShare = { douyinShareOpen = true },
                    ),
                    onDismiss = host.closeSheet,
                )
            }
        } else if (douyinShare) {
            val context = LocalContext.current
            FeedSheet(host.embedded) {
                PhoneDouyinShareSheet(
                    videoId = douyinShareVideoId(session, card),
                    title = session.title.ifBlank { card?.title.orEmpty() },
                    author = session.author.ifBlank { card?.author.orEmpty() },
                    isSignedIn = vm.isSignedIn(Mode.DOUYIN),
                    loadFriends = { vm.client?.douyinShareFriends().orEmpty() },
                    sendShare = { req ->
                        val core = vm.client ?: error("内核尚未就绪")
                        core.shareDouyinVideo(req)
                    },
                    onSystemShare = { share(context, session, card) },
                    onRequestSignIn = { vm.openAccount(Mode.DOUYIN) },
                    onDismiss = { douyinShareOpen = false },
                    onFeedback = { vm.showToast(it) },
                )
            }
        } else if (drawer) {
            FeedSheet(host.embedded) { ShortDrawerSheet(vm, session!!, card, host) }
        }
    }
}

/** The embedded feed's sheets go to the root host, above the shell's floating header. */
@Composable
private fun FeedSheet(embedded: Boolean, content: @Composable () -> Unit) {
    if (embedded) PhoneRootSheet(content) else content()
}

/**
 * Two-finger pinch out enters clean screen and pinch in leaves it (iOS `handlePinch`, 1.15 / 0.88);
 * a leftward swipe from the right edge opens the creator, a rightward one from the left edge goes
 * back. Watched before the stage's own gestures, and claimed only past those thresholds, so taps,
 * seeks and the bottom scrubber keep working.
 */
private fun Modifier.feedEdgeGestures(
    onPinch: (out: Boolean) -> Unit,
    onCreator: (() -> Unit)?,
    onBack: (() -> Unit)?,
): Modifier = pointerInput(onCreator != null, onBack != null) {
    val edge = 28.dp.toPx()
    val bottomGuard = 96.dp.toPx()
    val swipe = 56.dp.toPx()
    awaitEachGesture {
        val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
        val inBand = down.position.y < size.height - bottomGuard
        val fromRight = onCreator != null && inBand && down.position.x > size.width - edge
        val fromLeft = onBack != null && inBand && down.position.x < edge
        var zoom = 1f
        var pinched = false
        var claimed = false
        var dx = 0f
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Initial)
            val pressed = event.changes.filter { it.pressed }
            if (pressed.isEmpty()) break
            if (pressed.size >= 2) {
                zoom *= event.calculateZoom()
                event.changes.forEach { it.consume() }
                if (!pinched && (zoom > CLEAN_ENTER_ZOOM || zoom < CLEAN_EXIT_ZOOM)) {
                    pinched = true
                    onPinch(zoom > CLEAN_ENTER_ZOOM)
                }
                continue
            }
            if (!fromRight && !fromLeft) continue
            val change = event.changes.firstOrNull { it.id == down.id } ?: continue
            dx = change.position.x - down.position.x
            val dy = change.position.y - down.position.y
            if (!claimed && abs(dx) > viewConfiguration.touchSlop && abs(dx) > abs(dy)) claimed = true
            if (claimed) change.consume()
        }
        if (!claimed || pinched) return@awaitEachGesture
        if (fromRight && dx < -swipe) onCreator?.invoke()
        if (fromLeft && dx > swipe) onBack?.invoke()
    }
}

/** iOS `isPointInBottomScrubberZone`: a swipe back never starts over the bottom scrubber. */
private val SHORT_SWIPE_BACK_BOTTOM_GUARD = 96.dp

private const val CLEAN_ENTER_ZOOM = 1.15f
private const val CLEAN_EXIT_ZOOM = 0.88f

@Composable
private fun rememberShortProgress(pb: PlaybackController, sessionId: String?, revision: Int): Pair<Long, Long> {
    var progress by remember(sessionId) { mutableStateOf(pb.positionMs() to pb.durationMs()) }
    LaunchedEffect(sessionId, revision) {
        while (true) {
            progress = pb.positionMs() to pb.durationMs()
            delay(250)
        }
    }
    return progress
}

/**
 * Taps follow [shortFeedTap] (a single tap waits out the double-tap window, as iOS's 280ms debounce); a like
 * puts a heart where the finger was, a hold plays at 2× until release. With 四象限自定义手势 on, a double tap or
 * hold runs what its quadrant is bound to instead (#1032). Vertical swipes step the feed and a horizontal drag seeks,
 * or goes to [onSideways] above the bottom quarter, all in [TouchStageGestures], which claims the first axis past slop.
 */
@Composable
private fun StageGestures(
    vm: AppViewModel,
    live: Boolean,
    onPause: () -> Unit,
    /** Whether a single tap shows or hides the controls rather than pausing: Douyin in landscape (#1080). */
    tapTogglesControls: Boolean,
    onToggleControls: () -> Unit,
    onLike: (Offset) -> Unit,
    quadrant: QuadrantActions,
    onSeek: (Long) -> Unit,
    onStep: (Int) -> Unit,
    onHoldBoostChange: (Boolean) -> Unit,
    stepsFrom: (Offset) -> Boolean,
    slide: ShortSlide,
    onSideways: ((SidewaysZone, Boolean) -> Unit)?,
    verticalPan: ((Offset, IntSize) -> VerticalPan?)?,
    modifier: Modifier,
) {
    val pb = vm.playback
    val haptics = LocalHapticFeedback.current
    val pause by rememberUpdatedState(onPause)
    val toggleControls by rememberUpdatedState(onToggleControls)
    val like by rememberUpdatedState(onLike)
    val bound by rememberUpdatedState(quadrant)
    val holdBoostChange by rememberUpdatedState(onHoldBoostChange)
    val gestures by rememberUpdatedState(vm.phoneOverlay.gestures)
    val tapToPause by rememberUpdatedState(vm.settings.tapToPause)
    val doubleTapLikes by rememberUpdatedState(vm.settings.doubleTapLike)
    val singleTapToggles by rememberUpdatedState(tapTogglesControls)
    val prevEpisode = previousEpisodeInfo(pb.session)
    Box(
        modifier.pointerInput(pb, live) {
            var boosted = false
            fun tapped(double: Boolean, at: Offset) {
                if (double && bound.run(gestures.resolve(QuadrantGesture.DOUBLE_TAP, at, size), at)) return
                val actions = pb.session?.actions
                val action = if (!double && singleTapToggles) StageTap.TOGGLE_CONTROLS else shortFeedTap(double, tapToPause, live, canLike = actions?.canLike == true, likes = doubleTapLikes)
                when (action) {
                    StageTap.PLAY_PAUSE -> pause()
                    StageTap.TOGGLE_CONTROLS -> toggleControls()
                    StageTap.LIKE -> like(at)
                    StageTap.SEEK, StageTap.NONE -> Unit
                }
            }
            detectTapGestures(
                onTap = { at -> tapped(double = false, at) },
                onDoubleTap = { at -> tapped(double = true, at) },
                onLongPress = if (!live) {
                    { at ->
                        if (pb.session != null) {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            if (!bound.run(gestures.resolve(QuadrantGesture.LONG_PRESS, at, size), at)) {
                                boosted = true
                                holdBoostChange(true)
                                pb.boost(true)
                            }
                        }
                    }
                } else null,
                onPress = {
                    try {
                        tryAwaitRelease()
                    } finally {
                        if (boosted) {
                            boosted = false
                            holdBoostChange(false)
                            pb.boost(false)
                        }
                    }
                },
            )
        },
    ) {
        TouchStageGestures(
            pb, shortFeed = true, live = live, tapToPause = vm.settings.tapToPause,
            onStep = onStep, onSeek = onSeek,
            previousEpisodeNumber = prevEpisode?.number ?: 0,
            previousEpisodeDurationMs = prevEpisode?.durationMs ?: 0L,
            onRewindPreviousEpisode = if (prevEpisode != null) vm::rewindToPreviousEpisode else null,
            stepsFrom = stepsFrom, slide = slide, onSideways = onSideways,
            verticalPan = verticalPan,
        )
    }
}

@Composable
private fun ShortBottomChrome(
    vm: AppViewModel,
    session: PlaySession,
    card: MediaCard?,
    mode: ShortCellMode,
    host: ShortFeedHost,
    turn: TurnState?,
    positionMs: Long,
    durationMs: Long,
    scrubMs: Long?,
    onScrub: (Long?) -> Unit,
    onSeek: (Long) -> Unit,
    /** 界面显隐与防烧屏: whether and how strongly the rail, the caption, the pills and the progress show (#1032, #1120). */
    look: OverlayAppearance,
    /** A hold on the rail, with where it is in the window. */
    onRailHold: (Offset) -> Unit,
    onRailRelease: () -> Unit,
    /** 锁屏 (#1119). */
    onLock: () -> Unit,
    modifier: Modifier,
) {
    val drama = mode == ShortCellMode.DRAMA_BINGE || mode == ShortCellMode.DRAMA_RECOMMEND
    val author = session.author.ifBlank { card?.author.orEmpty() }
    val canOpenCreator = canOpenCreatorPage(session, card)
    val verticalLive = mode == ShortCellMode.LIVE && (session.source == Mode.DOUYIN || session.source == Mode.TIKTOK)
    var chatOn by rememberSaveable(session.sessionId) { mutableStateOf(true) }
    val chat = remember(session.sessionId) { ShortLiveChat() }
    val haptics = LocalHapticFeedback.current
    val controlsOpacity = look.effectiveControlsAlpha()
    Column(
        modifier.fillMaxWidth()
            .background(Brush.verticalGradient(listOf(Color.Transparent, Color(0x99000000))))
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(start = 14.dp, end = 10.dp, top = 40.dp, bottom = 4.dp),
    ) {
        Row(verticalAlignment = Alignment.Bottom) {
            Column(Modifier.weight(1f).padding(end = 12.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (verticalLive && chatOn) LiveChatStream(vm, session, chat)
                if (verticalLive) {
                    Row(
                        Modifier.alpha(controlsOpacity),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        LiveChatToggle(chatOn) { chatOn = !chatOn }
                        LiveCommentBar(
                            vm, session, onVideo = true,
                            onSent = { item ->
                                chatOn = true
                                chat.sent(item)
                            },
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
                Row(
                    Modifier.testTag(SHORT_PILLS_TAG).alpha(controlsOpacity),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (session.danmaku.supported && mode != ShortCellMode.LIVE) {
                        DanmakuToggle(vm.settings.danmakuEnabled) { vm.updateSettings { it.copy(danmakuEnabled = !it.danmakuEnabled) } }
                    }
                    if (turn != null) TurnPills(turn, vm.playback)
                    OverVideoPill("锁屏", PhoneIcons.Lock, onClick = onLock)
                }
                if (look.captionShown) {
                    Column(
                        Modifier.testTag(SHORT_CAPTION_TAG).alpha(look.captionAlpha),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (author.isNotBlank() && mode != ShortCellMode.LIVE) {
                            PhoneText(
                                if (drama) author else "@$author",
                                Modifier.then(if (canOpenCreator) Modifier.clickable(onClick = vm::openCurrentPlayerCreator) else Modifier),
                                style = onVideo(PhoneTypography.label.copy(fontSize = 16.sp)),
                                maxLines = 1,
                            )
                        }
                        ExpandableCaption(session.title.ifBlank { card?.title.orEmpty() })
                        if (session.description.isNotBlank()) {
                            ShortDescriptionExpandable(vm, session.sessionId, session.description)
                        }
                    }
                }
                if (drama) {
                    Column(
                        Modifier.testTag(SHORT_DRAMA_BAR_TAG).alpha(controlsOpacity),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (session.source == Mode.HONGGUO) DramaPills(session, vm::collectFromPlayer)
                        DramaBar(
                            session = session,
                            embedded = host.embedded,
                            onEpisodes = { if (host.embedded) vm.openDramaBinge() else host.openDrawer(ShortDrawerTab.EPISODES) },
                            onOptions = host.openOptions,
                            onDetail = vm::openCurrentPlayerDetail,
                        )
                    }
                }
            }
            if (look.railShown) PhoneShortRail(
                mode = mode,
                session = session,
                authorName = author,
                avatarUrl = avatarFor(vm, session, card),
                onAvatar = if (canOpenCreator) vm::openCurrentPlayerCreator else null,
                onFollow = { vm.interact(InteractAction.FOLLOW) },
                onLike = { vm.interact(InteractAction.LIKE) },
                onComments = { host.openDrawer(ShortDrawerTab.COMMENTS) },
                onCollect = vm::collectFromPlayer,
                onEpisodes = { host.openDrawer(ShortDrawerTab.EPISODES) },
                onShare = host.openOptions,
                onListen = if (card != null && listenTitleFor(card) != null) vm::startFeedListening else null,
                // The rail is the side of the picture: a hold on it, on a button or between them, is 2× too (#1070).
                modifier = Modifier.padding(bottom = 8.dp).testTag(SHORT_RAIL_TAG).alpha(look.railAlpha).holdOverButtons(
                    enabled = !session.isLive,
                    onHold = { window ->
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onRailHold(window)
                    },
                    onRelease = onRailRelease,
                ),
            )
        }
        if (durationMs > 0L) FeedProgressRow(positionMs, durationMs, scrubMs, onScrub, onSeek, look)
    }
}

/** Expandable video description under the title for Bili vertical videos (#811). */
@Composable
private fun ShortDescriptionExpandable(vm: AppViewModel, sessionId: String, description: String) {
    val context = LocalContext.current
    var open by rememberSaveable(sessionId) { mutableStateOf(false) }
    if (!open) {
        PhoneText(
            "简介 ▾",
            Modifier
                .clip(CircleShape)
                .background(Color(0x55000000))
                .clickable { open = true }
                .padding(horizontal = 10.dp, vertical = 4.dp),
            style = PhoneTypography.meta.copy(fontSize = 12.sp),
            color = Color.White,
            maxLines = 1,
        )
    } else {
        Column(
            Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(10.dp))
                .background(Color(0xB8000000))
                .padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            PhoneText(description, style = PhoneTypography.caption, color = Color(0xF0FFFFFF), maxLines = 10)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                PhoneText(
                    "全部复制",
                    Modifier
                        .clip(CircleShape)
                        .background(Color(0x33FFFFFF))
                        .clickable {
                            val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                            cm.setPrimaryClip(ClipData.newPlainText("简介", description))
                            vm.showToast("已复制简介")
                        }
                        .padding(horizontal = 10.dp, vertical = 4.dp),
                    style = PhoneTypography.meta.copy(fontSize = 12.sp),
                    color = Color.White,
                    maxLines = 1,
                )
                PhoneText(
                    "收起",
                    Modifier
                        .clip(CircleShape)
                        .background(Color(0x33FFFFFF))
                        .clickable { open = false }
                        .padding(horizontal = 10.dp, vertical = 4.dp),
                    style = PhoneTypography.meta.copy(fontSize = 12.sp),
                    color = Color.White,
                    maxLines = 1,
                )
            }
        }
    }
}

/** One line of a live room's chat: who said it, their fan badge, and what. */
private data class ChatLine(val id: Long, val user: String, val badge: String, val text: String)

/** The vertical live room's newest chat lines, the room's and the user's own (#864), whose echo from the room is left out once. */
private class ShortLiveChat {
    val lines = mutableStateListOf<ChatLine>()
    private var next = 0L
    private val echoes = LiveCommentEchoes()

    fun fromRoom(items: List<DanmakuItem>) = add(items.filterNot { echoes.consume(it.text) })

    fun sent(item: DanmakuItem) {
        echoes.add(item.text)
        add(listOf(item))
    }

    private fun add(items: List<DanmakuItem>) {
        items.forEach { lines += ChatLine(next++, it.user, it.badge, it.text) }
        if (lines.size > LIVE_CHAT_LINES) lines.removeRange(0, lines.size - LIVE_CHAT_LINES)
    }
}

/**
 * The vertical live room's chat (iOS `LiveChatStreamView`): the newest six messages from the room's
 * danmaku socket at the bottom left, older ones fading out above, each with its user and badge pills.
 */
@Composable
private fun LiveChatStream(vm: AppViewModel, session: PlaySession, chat: ShortLiveChat) {
    val endpoint = session.danmaku.wsEndpoint
    val lines = chat.lines
    val scope = rememberCoroutineScope()
    DisposableEffect(session.sessionId, endpoint) {
        val core = vm.client
        val socket: WebSocket? = if (core == null || endpoint.isEmpty()) null else runCatching {
            core.danmakuSocket(endpoint, object : WebSocketListener() {
                override fun onMessage(webSocket: WebSocket, text: String) {
                    val items = PlaybackController.parseLiveFrame(text).filter { it.text.isNotBlank() }
                    if (items.isEmpty()) return
                    scope.launch(Dispatchers.Main) { chat.fromRoom(items) }
                }
            })
        }.getOrNull()
        onDispose { socket?.cancel() }
    }
    if (lines.isEmpty()) return
    val accent = LocalAccent.current
    Column(Modifier.widthIn(max = 280.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        lines.forEachIndexed { i, line ->
            key(line.id) {
                val fade = 0.35f + 0.65f * (i + 1) / lines.size
                Row(
                    Modifier.graphicsLayer { alpha = fade }.clip(RoundedCornerShape(12.dp)).background(Color(0x59000000))
                        .padding(horizontal = 8.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    if (line.badge.isNotBlank()) {
                        PhoneText(
                            line.badge,
                            Modifier.clip(CircleShape).background(accent.copy(alpha = 0.85f)).padding(horizontal = 5.dp, vertical = 1.dp),
                            style = PhoneTypography.meta.copy(fontSize = 9.sp, fontWeight = FontWeight.SemiBold),
                            color = Color.White,
                            maxLines = 1,
                        )
                    }
                    if (line.user.isNotBlank()) {
                        PhoneText(line.user, style = PhoneTypography.meta.copy(fontSize = 12.sp, fontWeight = FontWeight.SemiBold), color = Color(0xFFB4E1FF), maxLines = 1)
                    }
                    PhoneText(line.text, style = PhoneTypography.meta.copy(fontSize = 12.sp), color = Color.White, maxLines = 2)
                }
            }
        }
    }
}

private const val LIVE_CHAT_LINES = 6

/** iOS's round 弹 above the author: the danmaku switch every player shares, lit while danmaku fly (#1008). */
@Composable
private fun DanmakuToggle(on: Boolean, onToggle: () -> Unit) {
    Box(
        Modifier.size(32.dp).clip(CircleShape).background(Color(0x5C000000))
            .then(if (on) Modifier.border(1.dp, Color(0x52FFFFFF), CircleShape) else Modifier)
            .toggleable(value = on, role = Role.Switch, onValueChange = { onToggle() })
            .semantics { contentDescription = "弹幕" },
        contentAlignment = Alignment.Center,
    ) {
        PhoneText("弹", style = PhoneTypography.label.copy(fontSize = 13.5.sp), color = if (on) Color.White else Color(0x73FFFFFF), maxLines = 1)
    }
}

/** Landscape Douyin's play/pause over the middle of the picture while its controls show (#1080). */
@Composable
private fun LandscapePlayPauseKey(paused: Boolean, onClick: () -> Unit, modifier: Modifier) {
    Box(
        modifier.size(72.dp).clip(CircleShape).background(Color(0x66000000)).border(1.dp, Color(0x52FFFFFF), CircleShape)
            .semantics { contentDescription = if (paused) "继续播放" else "暂停" }
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        PhoneIcon(if (paused) PhoneIcons.Play else PhoneIcons.Pause, null, Modifier.size(34.dp), tint = Color.White)
    }
}

/** Whether the feed is turned to landscape, whether that holds across videos, and whether 横屏 / 竖屏 is a pill here. */
private data class TurnState(val landscape: Boolean, val locked: Boolean, val pill: Boolean)

/** 横屏 / 竖屏 beside 弹, and in landscape 锁定横屏, which keeps the next videos in landscape too (#1021). */
@Composable
private fun TurnPills(turn: TurnState, pb: PlaybackController) {
    if (turn.pill) OverVideoPill(if (turn.landscape) "竖屏" else "横屏", PhoneIcons.Maximize) { pb.turnLandscape(!turn.landscape) }
    if (turn.landscape) {
        OverVideoPill(if (turn.locked) "已锁定横屏" else "锁定横屏", PhoneIcons.Lock, selected = turn.locked) { pb.lockLandscape(!turn.locked) }
    }
}

@Composable
private fun OverVideoPill(label: String, icon: androidx.compose.ui.graphics.vector.ImageVector, selected: Boolean = false, onClick: () -> Unit) {
    Row(
        Modifier.height(32.dp).clip(CircleShape).background(Color(0x5C000000))
            .border(1.dp, if (selected) Color.White else Color(0x52FFFFFF), CircleShape)
            .semantics { this.selected = selected }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        PhoneIcon(icon, null, Modifier.size(14.dp), tint = Color.White)
        PhoneText(label, style = PhoneTypography.meta.copy(fontSize = 12.sp, fontWeight = FontWeight.SemiBold), color = Color.White, maxLines = 1)
    }
}

@Composable
private fun LiveChatToggle(on: Boolean, onClick: () -> Unit) {
    Row(
        Modifier.clip(CircleShape).background(Color(0x59000000)).border(0.5.dp, Color(0x33FFFFFF), CircleShape)
            .semantics { contentDescription = if (on) "隐藏聊天" else "显示聊天" }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        PhoneIcon(PhoneIcons.Comment, null, Modifier.size(13.dp), tint = Color.White)
        PhoneText(if (on) "聊天" else "聊天已隐藏", style = PhoneTypography.meta.copy(fontSize = 11.sp), color = Color.White, maxLines = 1)
    }
}

/**
 * 听抖音 / 听音频's stage over the feed: the track's cover blurred into the background, the cover
 * in a ring that pulses while it plays, play/pause and previous/next on the audio lane, and
 * 返回看视频 back to the video at the same spot.
 */
@Composable
private fun ListenStage(vm: AppViewModel, modifier: Modifier) {
    val audio = vm.audio
    val track = audio.queue?.current ?: return
    val coverOf = LocalCoverUrl.current
    val art = track.card?.let(coverOf).orEmpty().ifBlank { track.artworkUrl }
    val accent = LocalAccent.current
    val pulse = rememberInfiniteTransition(label = "listenPulse")
    val ring by pulse.animateFloat(1f, 1.22f, infiniteRepeatable(tween(1_100, easing = FastOutSlowInEasing), RepeatMode.Restart), label = "ring")
    // Swallow the feed's taps and swipes: the lane's buttons steer while it listens.
    Box(modifier.background(Color.Black).pointerInput(Unit) { detectTapGestures { } }) {
        if (art.isNotBlank()) Cover(art, Modifier.matchParentSize().blur(56.dp), alpha = 0.55f)
        Box(Modifier.matchParentSize().background(Brush.verticalGradient(listOf(Color(0x66000000), Color(0xCC000000)))))
        Column(
            Modifier.align(Alignment.Center).fillMaxWidth().padding(horizontal = 32.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                if (audio.isPlaying) {
                    Box(
                        Modifier.size(200.dp).graphicsLayer {
                            scaleX = ring
                            scaleY = ring
                            alpha = (1.22f - ring) / 0.22f * 0.6f
                        }.border(3.dp, accent, CircleShape),
                    )
                }
                Box(Modifier.size(200.dp).clip(CircleShape).border(2.dp, Color(0x40FFFFFF), CircleShape)) {
                    if (art.isNotBlank()) Cover(art, Modifier.matchParentSize())
                }
                PhoneIcon(PhoneIcons.Headphones, null, Modifier.size(36.dp), tint = Color(0xE6FFFFFF))
            }
            PhoneText(track.album.ifBlank { "听抖音" } + if (audio.buffering) " · 缓冲中" else "", style = onVideo(PhoneTypography.meta), maxLines = 1)
            PhoneText(track.title, style = onVideo(PhoneTypography.label.copy(fontSize = 17.sp)), textAlign = TextAlign.Center, maxLines = 2)
            if (track.artist.isNotBlank()) PhoneText("@${track.artist}", style = onVideo(PhoneTypography.meta), maxLines = 1)
            audio.error?.let { message ->
                PhoneText(message, style = PhoneTypography.meta, color = Color(0xFFFF8A80), maxLines = 1)
                ListenPill("重试", audio::retry)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(28.dp), verticalAlignment = Alignment.CenterVertically) {
                ListenButton(PhoneIcons.SkipBack, "上一条", 48.dp, audio.canStepBack) { audio.skip(-1) }
                ListenButton(if (audio.isPlaying) PhoneIcons.Pause else PhoneIcons.Play, if (audio.isPlaying) "暂停" else "播放", 68.dp, true, audio::toggle)
                ListenButton(PhoneIcons.SkipForward, "下一条", 48.dp, audio.canStepForward) { audio.skip(1) }
            }
            Spacer(Modifier.height(6.dp))
            ListenPill("返回看视频", vm::stopFeedListening)
        }
    }
}

@Composable
private fun ListenButton(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, size: androidx.compose.ui.unit.Dp, enabled: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.size(size).clip(CircleShape).background(Color(0x33FFFFFF))
            .semantics { contentDescription = label }
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        PhoneIcon(icon, null, Modifier.size(size * 0.42f), tint = if (enabled) Color.White else Color(0x59FFFFFF))
    }
}

@Composable
private fun ListenPill(label: String, onClick: () -> Unit) {
    PhoneText(
        label,
        Modifier.clip(CircleShape).background(Color(0x33FFFFFF)).border(1.dp, Color(0x4DFFFFFF), CircleShape)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 18.dp, vertical = 9.dp),
        style = PhoneTypography.label.copy(fontWeight = FontWeight.SemiBold),
        color = Color.White,
        maxLines = 1,
    )
}

private fun avatarFor(vm: AppViewModel, session: PlaySession?, card: MediaCard?): String {
    val raw = session?.authorAvatar?.ifEmpty { null } ?: card?.authorAvatarUrl.orEmpty()
    if (raw.isBlank()) return ""
    val source = session?.source ?: card?.source ?: return raw
    return vm.client?.imageUrl(raw, source) ?: raw
}

/** Comments, or for a multi-episode drama on the episodes tab, the episode grid. */
@Composable
private fun ShortDrawerSheet(vm: AppViewModel, session: PlaySession, card: MediaCard?, host: ShortFeedHost) {
    if (host.drawerTab == ShortDrawerTab.EPISODES && session.episodes.size > 1) {
        PhoneDramaEpisodeSheet(
            title = session.title,
            episodes = session.episodes,
            currentIndex = session.currentEpisodeIndex,
            // The recommend feed opens the drama on its own at the episode picked (iOS `openDramaBinge`).
            onPick = { if (host.embedded) vm.openDramaBinge(it) else vm.playEpisode(it) },
            onDismiss = host.closeSheet,
            batch = if (session.isLive || vm.client == null) null else {
                // What is saved already is known before anything is ticked (#1068).
                LaunchedEffect(Unit) { vm.downloads.refresh() }
                EpisodeBatch(episodeSaveStates(vm.downloads.items, session.source, card?.id ?: session.id)) { picked ->
                    vm.downloads.enqueue(picked.map { episodeDownloadRequest(session, card, it) })
                }
            },
        )
        return
    }
    val core = vm.client
    if (core == null) {
        LaunchedEffect(Unit) {
            vm.showToast("评论暂不可用")
            host.closeSheet()
        }
        return
    }
    val scope = rememberCoroutineScope()
    val target = remember(session.sessionId, session.currentEpisodeIndex) { commentTargetFor(session) }
    val controller = remember(target, core) { CommentsController(core, scope, target, onMessage = { vm.showToast(it) }) }
    // #983: sideways swipes over Douyin's comments, the left one to the author's page as the avatar opens it.
    val swipe = if (session.source == Mode.DOUYIN && vm.commentSwipeGestures) {
        CommentSwipe(if (canOpenCreatorPage(session, card)) vm::openCurrentPlayerCreator else null)
    } else null
    PhoneCommentsSheet(controller, core, vm::startVerification, swipe, danmakuTab(vm, session)) { host.closeSheet() }
}

/** The 弹幕 tab beside the comments of a video with VOD danmaku (#1019): the lines fetched for it, blocked words left out. */
@Composable
private fun danmakuTab(vm: AppViewModel, session: PlaySession): DanmakuTab? {
    if (!session.danmaku.supported || session.danmaku.mode != DanmakuMode.VOD) return null
    val pb = vm.playback
    val fetched = pb.vodDanmaku.takeIf { it.sessionId == session.sessionId }
    return DanmakuTab(
        items = fetched?.items.orEmpty().filterNot { pb.danmaku.isBlocked(it.text) },
        loading = fetched == null || fetched.pending.isNotEmpty(),
        emptyText = if (session.episodes.size > 1) "本集暂无弹幕" else "这个视频暂无弹幕",
        onSeek = pb::seekTo,
    )
}

private fun moreActions(
    vm: AppViewModel,
    session: PlaySession,
    card: MediaCard?,
    context: Context,
    toggleClean: () -> Unit,
    onDouyinShare: () -> Unit = {},
) = ShortMoreActions(
    onQuality = { vm.switchQuality(it.id) },
    onSpeed = { vm.playback.setPlaybackSpeed(it) },
    onScale = { mode -> vm.updateSettings { it.copy(shortVideoScale = mode) } },
    onToggleClean = toggleClean,
    autoplayNext = vm.settings.autoplayNext.takeIf { session.source == Mode.HONGGUO && vm.swipeStepsEpisodes },
    onAutoplayNext = { enabled -> vm.updateSettings { it.copy(autoplayNext = enabled) } },
    onDownload = if (session.isLive) null else ({ enqueueDownload(vm, session, card) }),
    onDownloadCover = vm.sessionCoverUrl(session).takeIf { it.isNotBlank() }?.let { url -> { vm.downloadCover(url) } },
    onShare = if (session.source == Mode.DOUYIN) onDouyinShare else ({ share(context, session, card) }),
    onRefresh = if (canDislike(session)) ({ vm.refreshDouyinRecommend() }) else null,
    onDislike = if (canDislike(session)) ({ vm.dislikeDouyinVideo() }) else null,
    onSleepTimer = vm::openSleepTimerModal,
    sleepLabel = sleepTimerButtonLabel(vm.sleepTimer.state),
    danmaku = if (session.danmaku.supported) ({ DanmakuSection(vm) }) else null,
)

/** 下载当前集 goes through the same queue as 多选 (#1068). */
private fun enqueueDownload(vm: AppViewModel, session: PlaySession, card: MediaCard?) {
    val episode = session.episodes.firstOrNull { it.index == session.currentEpisodeIndex }
    vm.downloads.enqueue(listOf(episodeDownloadRequest(session, card, episode)))
}

private fun share(context: Context, session: PlaySession, card: MediaCard?) {
    val title = session.title.ifBlank { card?.title.orEmpty() }
    val link = when (session.source) {
        Mode.DOUYIN -> douyinShareUrl(douyinShareVideoId(session, card)).orEmpty()
        Mode.BILI -> "https://www.bilibili.com/video/${card?.id ?: session.id}"
        else -> ""
    }
    val text = listOf(title, link).filter { it.isNotBlank() }.joinToString("\n")
    val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
    runCatching {
        context.startActivity(Intent.createChooser(send, "分享").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }
}

/** Owns the feed's warm pool for this screen's lifetime and keeps it on the queue's index. */
@Composable
private fun rememberWarmPool(vm: AppViewModel, cards: List<MediaCard>?, index: Int?, stepsEpisodes: Boolean): PhoneFeedPlayerPool {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val coverOf = LocalCoverUrl.current
    val pool = remember(vm) {
        PhoneFeedPlayerPool(
            context.applicationContext, scope, { vm.client },
            feedPoolCapacity(false, context.isLowRamDevice()),
            sharedSession = vm::sharedPrefetch,
        )
    }
    DisposableEffect(pool) { onDispose { pool.releaseAll() } }
    val pages = remember(cards) {
        cards?.map {
            FeedPoolEntry(
                PlayRequest(it.source, it.id, episodeIndex = it.episodeIndex, extra = it.extra),
                isLive = it.isLive,
                coverUrl = coverOf(it),
                avatarUrl = avatarFor(vm, null, it),
            )
        }
    }
    // A drama steps through its episodes, not the queue: the controller's own seamless switch covers it.
    LaunchedEffect(pool, pages, index, stepsEpisodes) {
        if (pages != null && index != null && !stepsEpisodes) pool.activate(index, pages)
    }
    return pool
}

/** Frame 0 of the page now on screen from the warm pool, until the main player draws its own. */
@Composable
private fun WarmFrame(pool: PhoneFeedPlayerPool, vm: AppViewModel, modifier: Modifier) {
    val pb = vm.playback
    val index = vm.playbackQueue?.index ?: return
    val slot = pool.slotFor(index) ?: return
    if (pb.renderedFirstFrame || !slot.ready || pb.error != null) return
    WarmSlotFrame(slot, vm.settings.shortVideoScale, modifier)
}
