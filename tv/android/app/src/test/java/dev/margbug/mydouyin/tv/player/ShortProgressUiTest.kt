package dev.margbug.mydouyin.tv.player

import android.content.pm.PackageManager
import android.os.Looper
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.TouchInjectionScope
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.click
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import androidx.media3.common.AudioAttributes
import androidx.media3.common.DeviceInfo
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.Timeline
import androidx.media3.common.TrackSelectionParameters
import androidx.media3.common.Tracks
import androidx.media3.common.VideoSize
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.Size
import androidx.media3.exoplayer.ExoPlayer
import dev.margbug.mydouyin.tv.core.Chapter
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.TapToPause
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.detectIsTvDevice
import dev.margbug.mydouyin.tv.ui.phone.LONG_STAGE_TAG
import java.lang.reflect.Proxy
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class ShortProgressUiTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val createdVms = mutableListOf<AppViewModel>()

    @Before
    fun setUp() {
        createdVms.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when (request.requestUrl?.encodedPath) {
                "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":{}}""")
                else -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("{}")
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        createdVms.forEach { vm ->
            runCatching { vm.playback.close() }
        }
        createdVms.clear()
        server.shutdown()
    }

    private class FakePlayerState(
        var positionMs: Long,
        var durationMs: Long,
        var playing: Boolean = false,
    ) {
        val seeks = mutableListOf<Long>()

        fun asExoPlayer(): ExoPlayer = Proxy.newProxyInstance(
            ExoPlayer::class.java.classLoader,
            arrayOf(ExoPlayer::class.java),
        ) { _, method, args ->
            when (method.name) {
                "getCurrentPosition", "getContentPosition", "getBufferedPosition" -> positionMs
                "getDuration", "getContentDuration" -> durationMs
                "seekTo" -> {
                    val target = when (args?.size) {
                        1 -> args[0] as Long
                        2 -> args[1] as Long
                        else -> positionMs
                    }
                    seeks += target
                    positionMs = target.coerceIn(0L, durationMs.coerceAtLeast(0L))
                    Unit
                }
                "isPlaying" -> playing
                "getPlayWhenReady" -> playing
                "setPlayWhenReady" -> {
                    playing = args?.firstOrNull() as? Boolean ?: playing
                    Unit
                }
                "getPlaybackState" -> Player.STATE_READY
                "getApplicationLooper" -> Looper.getMainLooper()
                "getAvailableCommands" -> Player.Commands.EMPTY
                "isCommandAvailable" -> false
                "getVideoSize" -> VideoSize.UNKNOWN
                "getCurrentTracks" -> Tracks.EMPTY
                "getCurrentCues" -> CueGroup.EMPTY_TIME_ZERO
                "getCurrentTimeline" -> Timeline.EMPTY
                "getPlaybackParameters" -> PlaybackParameters.DEFAULT
                "getTrackSelectionParameters" -> TrackSelectionParameters.DEFAULT
                "getMediaMetadata", "getPlaylistMetadata" -> MediaMetadata.EMPTY
                "getDeviceInfo" -> DeviceInfo.UNKNOWN
                "getAudioAttributes" -> AudioAttributes.DEFAULT
                "getSurfaceSize" -> Size.UNKNOWN
                "getVolume" -> 1f
                "equals" -> false
                "hashCode" -> System.identityHashCode(this)
                "toString" -> "FakeExoPlayer(pos=$positionMs, dur=$durationMs)"
                else -> defaultReturn(method.returnType)
            }
        } as ExoPlayer

        private fun defaultReturn(type: Class<*>): Any? = when (type) {
            Boolean::class.javaPrimitiveType -> false
            Int::class.javaPrimitiveType -> 0
            Long::class.javaPrimitiveType -> 0L
            Float::class.javaPrimitiveType -> 0f
            Double::class.javaPrimitiveType -> 0.0
            Byte::class.javaPrimitiveType -> 0.toByte()
            Short::class.javaPrimitiveType -> 0.toShort()
            Char::class.javaPrimitiveType -> '\u0000'
            else -> null
        }
    }

    private fun createReadyVm(): AppViewModel {
        val sleepScope = TestScope(StandardTestDispatcher())
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(
            app = app,
            sleepScope = sleepScope,
            sleepClockMs = { sleepScope.testScheduler.currentTime },
        )
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "test-token")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        val setCore = AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }
        setCore.isAccessible = true
        setCore.invoke(vm, CoreUi.Ready)
        createdVms += vm
        return vm
    }

    private fun attachPlayer(pb: PlaybackController, player: ExoPlayer) {
        val setter = PlaybackController::class.java.declaredMethods.first { it.name == "setPlayer" }
        setter.isAccessible = true
        setter.invoke(pb, player)
    }

    private fun douyinSession(
        id: String = "dy-1",
        durationSec: Int = 180,
        resumeSec: Int = 45,
        live: Boolean = false,
    ) = PlaySession(
        sessionId = "s-$id-$live",
        source = Mode.DOUYIN,
        id = id,
        title = "抖音长视频测试",
        author = "作者甲",
        streamUrl = "http://127.0.0.1/$id.mp4",
        isLive = live,
        isVertical = true,
        durationSec = durationSec,
        resumePositionSec = resumeSec,
        actions = PlayActions(canLike = true, canCollect = true),
    )

    private fun hongguoSession(
        id: String = "hg-1",
        durationSec: Int = 600,
        resumeSec: Int = 120,
    ) = PlaySession(
        sessionId = "s-$id",
        source = Mode.HONGGUO,
        id = id,
        title = "红果短剧测试",
        author = "红果剧场",
        streamUrl = "http://127.0.0.1/$id.m3u8",
        isVertical = true,
        durationSec = durationSec,
        resumePositionSec = resumeSec,
        episodes = listOf(
            Episode(index = 0, id = "ep-1", title = "第1集"),
            Episode(index = 1, id = "ep-2", title = "第2集"),
        ),
        currentEpisodeIndex = 0,
        actions = PlayActions(canCollect = true),
    )

    private fun progressApprox(expected: Float, tolerance: Float = 0.05f): SemanticsMatcher =
        SemanticsMatcher("ProgressBarRangeInfo.current ~= $expected") { node ->
            val info: ProgressBarRangeInfo = node.config.getOrElseNullable(SemanticsProperties.ProgressBarRangeInfo) { null }
                ?: return@SemanticsMatcher false
            kotlin.math.abs(info.current - expected) <= tolerance
        }

    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun shortStagePreviewsUntilReleaseAndCancelsWithoutSeeking() = exerciseStageSeek(short = true)

    @Test
    fun longStagePreviewsUntilReleaseAndCancelsWithoutSeeking() = exerciseStageSeek(short = false)

    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun chapterSwitchOnPhone() = exerciseChapterSwitch(tv = false)

    @Test
    fun chapterSwitchOnTv() = exerciseChapterSwitch(tv = true)

    private fun exerciseChapterSwitch(tv: Boolean) {
        val vm = createReadyVm()
        val player = FakePlayerState(45_000L, 180_000L)
        val session = PlaySession(
            "chapters", Mode.BILI, "BV123", streamUrl = "", durationSec = 180,
            chapters = listOf(Chapter("开场", 0, 45), Chapter("正文", 45, 120), Chapter("尾声", 120)),
        )
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        composeRule.runOnIdle {
            attachPlayer(vm.playback, player.asExoPlayer())
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id))
            if (tv) vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        if (!tv) {
            // The phone long player keeps its chapters in the 简介 tab, the playing one marked.
            composeRule.onNodeWithText("00:45/03:00").assertIsDisplayed()
            composeRule.onNode(hasText("正文") and hasClickAction()).assertIsDisplayed().assertIsSelected()
            composeRule.onNode(hasText("尾声") and hasClickAction()).performClick()
            assertEquals(listOf(120_000L), player.seeks)
            return
        }
        composeRule.onNodeWithText("章节").performClick()
        val current = composeRule.onNodeWithText("00:45  正文").assertIsDisplayed().assertIsSelected()
        if (tv) current.assertIsFocused()
        composeRule.onNodeWithText("02:00  尾声").performClick()
        assertEquals(listOf(120_000L), player.seeks)
        composeRule.onNodeWithText("00:45  正文").assertDoesNotExist()
    }

    /** #1232: full screen has a 章节 button over the picture, its list marking the playing one; none without chapters. */
    @Test
    @Config(qualifiers = "sw412dp-w915dp-h412dp-land-xhdpi")
    fun phoneFullScreenPicksAChapterWithoutLeavingFullScreen() {
        val vm = createReadyVm()
        val player = FakePlayerState(45_000L, 180_000L, playing = true)
        val chapters = listOf(Chapter("开场", 0, 45), Chapter("正文", 45, 120), Chapter("尾声", 120))
        val session = PlaySession("chapters", Mode.BILI, "BV123", streamUrl = "", durationSec = 180, chapters = chapters)
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            attachPlayer(vm.playback, player.asExoPlayer())
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session.copy(chapters = emptyList()), PlayRequest(session.source, session.id))
        }
        composeRule.onAllNodesWithContentDescription("退出全屏")[0].assertIsDisplayed()
        composeRule.onNodeWithText("章节").assertDoesNotExist()

        composeRule.runOnIdle { vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id)) }
        composeRule.onNodeWithText("章节").performClick()
        composeRule.onNode(hasText("正文") and hasClickAction()).assertIsDisplayed().assertIsSelected()
        composeRule.onNode(hasText("尾声") and hasClickAction()).performClick()
        assertEquals(listOf(120_000L), player.seeks)
        composeRule.waitForIdle()
        composeRule.onNode(hasText("尾声") and hasClickAction()).assertDoesNotExist()
        composeRule.onAllNodesWithContentDescription("退出全屏")[0].assertIsDisplayed()
    }

    private fun exerciseStageSeek(short: Boolean) {
        val vm = createReadyVm()
        // The middle tap plays or pauses at once under 单击暂停 (#868).
        vm.pinTapToPause(TapToPause.SINGLE)
        val player = FakePlayerState(45_000L, 180_000L)
        val session = if (short) douyinSession() else douyinSession().copy(source = Mode.BILI, isVertical = false)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) }
        }
        composeRule.runOnIdle {
            attachPlayer(vm.playback, player.asExoPlayer())
            vm.intent(if (short) UiIntent.PlayShort else UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id))
        }
        val stage = composeRule.onRoot()
        // Douyin's feed seeks from the bottom quarter of the stage; above it a sideways swipe is the author's (#987).
        val from: TouchInjectionScope.() -> Offset = { if (short) Offset(centerX, height * 0.8f) else center }
        stage.performTouchInput {
            down(from())
            moveBy(Offset(width / 4f, 0f))
        }
        // The long player scrubs the whole of a video of 3 minutes or less across the screen (iOS).
        val preview = composeRule.onNodeWithText(if (short) "01:00 / 03:00 (+15s)" else "01:30 / 03:00")
        preview.assertExists()
        if (!short) composeRule.onNodeWithText("+00:45").assertExists()
        assertTrue(player.seeks.isEmpty())
        stage.performTouchInput { cancel() }
        preview.assertDoesNotExist()
        assertTrue(player.seeks.isEmpty())
        stage.performTouchInput {
            down(from())
            moveBy(Offset(-width / 8f, 0f))
            moveBy(Offset(-width / 8f, -height / 3f))
            up()
        }
        composeRule.waitForIdle()
        assertEquals(listOf(if (short) 30_000L else 0L), player.seeks)
        composeRule.onNodeWithContentDescription("播放进度").assertExists()
        if (short) {
            stage.performTouchInput { down(center) }
            composeRule.mainClock.advanceTimeBy(800L)
            composeRule.runOnIdle { assertTrue(vm.playback.boosted) }
            stage.performTouchInput { up() }
            composeRule.runOnIdle { assertFalse(vm.playback.boosted) }
        } else {
            // A tap in the middle plays or pauses at once (iOS); double taps are for the sides' 10 s seeks.
            stage.performTouchInput { click(center) }
            composeRule.runOnIdle { assertTrue(player.playing) }
        }
    }

    /** #1231: 双击快进/后退 off, a double tap at the long player's side seeks nothing; on, it seeks back 10 s. */
    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun longPlayerSideDoubleTapSeeksOnlyWhileTheSwitchIsOn() {
        val vm = createReadyVm()
        vm.pinTapToPause(TapToPause.SINGLE)
        val player = FakePlayerState(45_000L, 180_000L, playing = true)
        val session = douyinSession().copy(source = Mode.BILI, isVertical = false)
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            attachPlayer(vm.playback, player.asExoPlayer())
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id))
        }
        val stage = composeRule.onNodeWithTag(LONG_STAGE_TAG)

        stage.performTouchInput { doubleClick(Offset(width * 0.1f, height * 0.5f)) }
        composeRule.waitForIdle()
        assertEquals(listOf(35_000L), player.seeks)

        player.seeks.clear()
        composeRule.runOnIdle { vm.pinSettings { it.copy(doubleTapSeek = false) } }
        stage.performTouchInput { doubleClick(Offset(width * 0.1f, height * 0.5f)) }
        composeRule.waitForIdle()
        assertTrue(player.seeks.isEmpty())
    }

    /** #985: holding for 2× in the phone 红果 feed showed 「2.0x 倍速播放中」 over 「▶▶ 2× 倍速中」. */
    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun phoneHongguoFeedShowsOneSpeedBadgeWhileHeld() = assertOneSpeedBadge(tv = false, short = true, hongguoSession())

    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun phoneDouyinFeedShowsOneSpeedBadgeWhileHeld() = assertOneSpeedBadge(tv = false, short = true, douyinSession())

    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun phoneLongPlayerShowsOneSpeedBadgeWhileHeld() =
        assertOneSpeedBadge(tv = false, short = false, douyinSession().copy(source = Mode.BILI, isVertical = false))

    @Test
    fun tvShortFeedShowsOneSpeedBadgeWhileHeld() = assertOneSpeedBadge(tv = true, short = true, hongguoSession())

    private fun assertOneSpeedBadge(tv: Boolean, short: Boolean, session: PlaySession) {
        val vm = createReadyVm()
        val player = FakePlayerState(45_000L, 180_000L)
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        composeRule.runOnIdle {
            attachPlayer(vm.playback, player.asExoPlayer())
            vm.intent(if (short) UiIntent.PlayShort else UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id))
        }
        val speedBadge = hasText("倍速中", substring = true) or hasText("倍速播放", substring = true)
        composeRule.onAllNodes(speedBadge).assertCountEquals(0)

        composeRule.runOnIdle { vm.playback.boost(true) }
        composeRule.onAllNodes(speedBadge).assertCountEquals(1)
        composeRule.onNodeWithText("2× 倍速中").assertIsDisplayed()

        composeRule.runOnIdle { vm.playback.boost(false) }
        composeRule.onAllNodes(speedBadge).assertCountEquals(0)
    }

    @Test
    @Config(qualifiers = "sw1136dp-w1704dp-h1136dp-land-xhdpi")
    fun landscapeTabletSeeksHorizontallyAndSwipesBetweenDouyinVideos() {
        val app = RuntimeEnvironment.getApplication()
        Shadows.shadowOf(app.packageManager).setSystemFeature(PackageManager.FEATURE_TOUCHSCREEN, true)
        val vm = createReadyVm()
        val player = FakePlayerState(45_000L, 180_000L)
        val cards = listOf("dy-1", "dy-2").map { MediaCard(Mode.DOUYIN, it, isVertical = true) }
        composeRule.runOnIdle {
            vm.openCard(cards.first(), cards)
            attachPlayer(vm.playback, player.asExoPlayer())
            vm.playback.applyOpenedState(douyinSession(), PlayRequest(Mode.DOUYIN, "dy-1"))
        }
        val tv = mutableStateOf(detectIsTvDevice(app))
        assertFalse("Both APKs start in touch mode on tablets", tv.value)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides tv.value) { AppRoot(vm) }
        }
        val stage = composeRule.onRoot()
        // The phone layout's Douyin feed seeks from the bottom quarter (#987); the TV tree below seeks anywhere.
        stage.performTouchInput {
            down(Offset(centerX, height * 0.8f))
            moveBy(Offset(width / 4f, 0f))
            up()
        }
        composeRule.runOnIdle { assertEquals(listOf(60_000L), player.seeks) }

        // The first down after remote use hits the TV tree before Compose switches layouts.
        fun startSwipeAfterRemote() {
            composeRule.runOnIdle { tv.value = true }
            stage.performTouchInput { down(center) }
            composeRule.runOnIdle { tv.value = false }
        }
        startSwipeAfterRemote()
        stage.performTouchInput {
            moveBy(Offset(-width / 4f, 0f))
            up()
        }
        composeRule.runOnIdle { assertEquals(listOf(60_000L, 45_000L), player.seeks) }
        startSwipeAfterRemote()
        stage.performTouchInput {
            moveBy(Offset(0f, -height / 4f))
            up()
        }
        composeRule.runOnIdle { assertEquals("dy-2", vm.playbackQueue?.current?.id) }
        stage.performTouchInput {
            down(center)
            moveBy(Offset(0f, height / 4f))
            up()
        }
        composeRule.runOnIdle { assertEquals("dy-1", vm.playbackQueue?.current?.id) }
    }

    @Test
    fun tapToPauseSettingPicksWhichTapPausesAndWhichTogglesControls() {
        val vm = createReadyVm()
        val player = FakePlayerState(0L, 180_000L, playing = true)
        val pb = vm.playback
        val mode = mutableStateOf(TapToPause.DOUBLE)
        var controlTaps = 0
        composeRule.runOnIdle {
            attachPlayer(pb, player.asExoPlayer())
            pb.applyOpenedState(douyinSession(), PlayRequest(Mode.DOUYIN, "dy-1"))
        }
        composeRule.setContent {
            Box(Modifier.fillMaxSize()) {
                TouchStageGestures(pb, shortFeed = true, live = false, tapToPause = mode.value, onTap = { controlTaps++ }, onStep = {})
            }
        }
        val stage = composeRule.onRoot()
        fun tap() {
            stage.performTouchInput { click(center) }
            composeRule.mainClock.advanceTimeBy(500L)
        }

        tap()
        composeRule.runOnIdle { assertEquals(1, controlTaps); assertTrue(player.playing) }
        stage.performTouchInput { doubleClick(center) }
        composeRule.runOnIdle { assertEquals(1, controlTaps); assertFalse(player.playing) }

        composeRule.runOnIdle { mode.value = TapToPause.SINGLE }
        tap()
        composeRule.runOnIdle { assertEquals(1, controlTaps); assertTrue(player.playing) }
        stage.performTouchInput { doubleClick(center) }
        composeRule.runOnIdle { assertEquals(2, controlTaps); assertTrue(player.playing) }
    }

    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun longPlayerTapToPauseSettingPicksTheTapThatPauses() {
        val vm = createReadyVm()
        assertEquals(TapToPause.DOUBLE, vm.settings.tapToPause)
        val player = FakePlayerState(45_000L, 180_000L, playing = true)
        val session = douyinSession().copy(source = Mode.BILI, isVertical = false)
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            attachPlayer(vm.playback, player.asExoPlayer())
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id))
        }
        composeRule.waitForIdle()
        val stage = composeRule.onNodeWithTag(LONG_STAGE_TAG)
        val progress = composeRule.onNodeWithContentDescription("播放进度")
        progress.assertExists()

        // 双击暂停: a tap in the middle hides the controls and shows them again, never pausing.
        stage.performTouchInput { click(center) }
        composeRule.mainClock.advanceTimeBy(500L)
        composeRule.waitForIdle()
        assertTrue(player.playing)
        progress.assertDoesNotExist()
        stage.performTouchInput { click(center) }
        composeRule.mainClock.advanceTimeBy(500L)
        composeRule.waitForIdle()
        assertTrue(player.playing)
        progress.assertExists()
        // A double tap in the middle pauses; one at the right side still seeks 10 s.
        stage.performTouchInput { doubleClick(center) }
        composeRule.waitForIdle()
        assertFalse(player.playing)
        stage.performTouchInput { doubleClick(Offset(width * 0.9f, centerY)) }
        composeRule.waitForIdle()
        assertEquals(listOf(55_000L), player.seeks)
        assertFalse(player.playing)

        // 单击暂停: the middle tap plays at once.
        composeRule.runOnIdle { vm.pinTapToPause(TapToPause.SINGLE) }
        stage.performTouchInput { click(center) }
        composeRule.runOnIdle { assertTrue(player.playing) }
    }

    @Test
    fun firstAxisWinsEvenWhenTheFingerTurnsAndLiveCannotSeek() {
        val vm = createReadyVm()
        val steps = mutableListOf<Int>()
        val seeks = mutableListOf<Long>()
        val pb = vm.playback
        composeRule.runOnIdle { pb.applyOpenedState(douyinSession(), PlayRequest(Mode.DOUYIN, "dy-1")) }
        composeRule.setContent {
            Box(Modifier.fillMaxSize()) {
                TouchStageGestures(pb, shortFeed = true, live = pb.session!!.isLive, tapToPause = TapToPause.DOUBLE,
                    onTap = { error("drag must not tap") }, onStep = steps::add, onSeek = seeks::add)
            }
        }
        val stage = composeRule.onRoot()
        stage.performTouchInput {
            down(center)
            moveBy(Offset(0f, -height / 5f))
            moveBy(Offset(width / 3f, 0f))
            up()
            down(center)
            moveBy(Offset(width / 8f, 0f))
            moveBy(Offset(0f, height / 3f))
            up()
        }
        composeRule.runOnIdle {
            assertEquals(listOf(1), steps)
            assertEquals(listOf(52_500L), seeks)
            pb.applyOpenedState(douyinSession(live = true), PlayRequest(Mode.DOUYIN, "dy-1"))
        }
        stage.performTouchInput {
            down(center)
            moveBy(Offset(width / 4f, 0f))
            up()
        }
        composeRule.runOnIdle { assertEquals(listOf(52_500L), seeks) }
    }

    @Test
    fun touchShortFeedShowsSeekBarForDouyinAndHongguoHidesForLiveAndSeeksOnDrag() {
        val vm = createReadyVm()
        val fakePlayer = FakePlayerState(positionMs = 45_000L, durationMs = 180_000L)
        val dy = douyinSession(durationSec = 180, resumeSec = 45)
        val hg = hongguoSession(durationSec = 600, resumeSec = 120)
        val live = douyinSession(id = "dy-live", durationSec = 180, resumeSec = 0, live = true)

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(412.dp, 915.dp)) {
                    AppRoot(vm)
                }
            }
        }

        // 1. Non-live Douyin video shows interactive seek bar and mm:ss / mm:ss readout.
        composeRule.runOnIdle {
            attachPlayer(vm.playback, fakePlayer.asExoPlayer())
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(dy, PlayRequest(Mode.DOUYIN, dy.id), startAtSec = 45, origin = MediaCard(Mode.DOUYIN, dy.id, isVertical = true))
        }
        composeRule.waitForIdle()

        composeRule.onNodeWithContentDescription("播放进度").assertExists().assert(progressApprox(0.25f))
        composeRule.onNodeWithText("00:45 / 03:00").assertExists()

        // Drag across the seek bar from 25% to 75%: seeks without hiding controls.
        composeRule.onNodeWithContentDescription("播放进度").performTouchInput {
            down(Offset(width * 0.25f, centerY))
            moveTo(Offset(width * 0.75f, centerY))
            up()
        }
        composeRule.waitForIdle()

        assertTrue("dragging seek bar must invoke seekTo", fakePlayer.seeks.isNotEmpty())
        val seeked = fakePlayer.seeks.last()
        assertTrue("expected seek near 135s, got ${seeked}ms", seeked in 125_000L..145_000L)
        composeRule.onNodeWithContentDescription("播放进度").assertExists()

        // 2. Non-live Hongguo short drama shows seek bar and duration readout.
        composeRule.runOnIdle {
            fakePlayer.positionMs = 120_000L
            fakePlayer.durationMs = 600_000L
            vm.playback.applyOpenedState(hg, PlayRequest(Mode.HONGGUO, hg.id), startAtSec = 120, origin = MediaCard(Mode.HONGGUO, hg.id, isVertical = true))
        }
        composeRule.waitForIdle()

        composeRule.onNodeWithContentDescription("播放进度").assertExists().assert(progressApprox(0.20f))
        composeRule.onNodeWithText("02:00 / 10:00").assertExists()

        // 3. Live session hides both interactive seek bar and ambient hairline.
        composeRule.runOnIdle {
            fakePlayer.positionMs = 0L
            fakePlayer.durationMs = 180_000L
            vm.playback.applyOpenedState(live, PlayRequest(Mode.DOUYIN, live.id), startAtSec = 0)
        }
        composeRule.waitForIdle()

        composeRule.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        composeRule.onNodeWithContentDescription("播放进度条").assertDoesNotExist()
    }

    @Test
    fun touchShortFeedKeepsTheScrubberWhenPausedAndHidesItInCleanMode() {
        val vm = createReadyVm()
        // The tap below pauses under 单击暂停; under 双击暂停 it hides the controls (#868).
        vm.pinTapToPause(TapToPause.SINGLE)
        val hg = hongguoSession(id = "hg-ambient", durationSec = 300, resumeSec = 75)

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(412.dp, 915.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(hg, PlayRequest(Mode.HONGGUO, hg.id), startAtSec = 75, origin = MediaCard(Mode.HONGGUO, hg.id, isVertical = true))
        }
        composeRule.waitForIdle()

        // The hairline scrubber and its readout are always on (iOS has no hidden-chrome state).
        composeRule.onNodeWithContentDescription("播放进度").assertExists().assert(progressApprox(0.25f))
        composeRule.onNodeWithText("01:15 / 05:00").assertExists()

        // A tap on the stage no longer hides the chrome: the scrubber stays.
        composeRule.onNodeWithText("加载中…").performTouchInput { click(center) }
        composeRule.mainClock.advanceTimeBy(400)
        composeRule.waitForIdle()
        composeRule.onNodeWithContentDescription("播放进度").assertExists()

        // Clean screen from the share / more sheet hides it; 退出清屏 brings it back.
        composeRule.onNodeWithContentDescription("分享和更多").performClick()
        composeRule.onNodeWithText("清屏").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        composeRule.onNodeWithText("01:15 / 05:00").assertDoesNotExist()
        composeRule.onNodeWithText("退出清屏").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithContentDescription("播放进度").assertExists()
    }

    @Test
    fun tvShortFeedShowsProgressAndSeeksFromActionDockWithoutBreakingFeedKeys() {
        val vm = createReadyVm()
        val fakePlayer = FakePlayerState(positionMs = 60_000L, durationMs = 300_000L)
        val dy = douyinSession(id = "dy-tv", durationSec = 300, resumeSec = 60)
        val hg = hongguoSession(id = "hg-tv", durationSec = 600, resumeSec = 150)
        val live = douyinSession(id = "dy-tv-live", durationSec = 300, resumeSec = 0, live = true)

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }

        // 1. Douyin VOD on TV: stage progress bar + InfoPanel timestamp.
        composeRule.runOnIdle {
            attachPlayer(vm.playback, fakePlayer.asExoPlayer())
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(dy, PlayRequest(Mode.DOUYIN, dy.id), startAtSec = 60)
        }
        composeRule.waitForIdle()

        composeRule.onNodeWithContentDescription("播放进度").assertExists().assert(progressApprox(0.20f))
        composeRule.onNodeWithText("01:00 / 05:00").assertExists()

        // Pointer/air-mouse click on stage progress bar seeks directly to that position.
        composeRule.onNodeWithContentDescription("播放进度").performTouchInput {
            click(Offset(width * 0.50f, centerY))
        }
        composeRule.waitForIdle()
        assertTrue("pointer click on TV stage bar must seek", fakePlayer.seeks.isNotEmpty())
        assertTrue("expected seek near 150s, got ${fakePlayer.seeks.last()}ms", fakePlayer.seeks.last() in 140_000L..160_000L)
        composeRule.runOnIdle {
            fakePlayer.positionMs = 60_000L
            vm.playback.applyOpenedState(dy.copy(sessionId = "s-dy-tv-reset"), PlayRequest(Mode.DOUYIN, dy.id), startAtSec = 60)
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("01:00 / 05:00").assertExists()

        // FEED_PLAYING RIGHT tap still opens SIDE_DRAWER cleanly; BACK returns to FEED_PLAYING.
        composeRule.runOnIdle {
            vm.onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.DOWN))
            vm.onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.UP))
        }
        composeRule.waitForIdle()
        assertEquals(ShortPhase.SIDE_DRAWER, (vm.remote as? RemoteState.ShortFeed)?.phase)

        composeRule.runOnIdle { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        composeRule.waitForIdle()
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as? RemoteState.ShortFeed)?.phase)

        // LEFT opens ActionDock with focusable seek controls; seeking keeps dock open for repeated jumps.
        composeRule.runOnIdle { vm.onKey(KeyInput(RemoteKey.LEFT, KeyPhase.DOWN)) }
        composeRule.waitForIdle()
        assertEquals(ShortPhase.ACTION_DOCK, (vm.remote as? RemoteState.ShortFeed)?.phase)
        composeRule.onNodeWithText("进度 01:00 / 05:00").assertExists()
        composeRule.onNode(hasText("快进 10s") and hasClickAction()).performClick()
        composeRule.waitForIdle()

        assertEquals(ShortPhase.ACTION_DOCK, (vm.remote as? RemoteState.ShortFeed)?.phase)
        assertEquals(70_000L, fakePlayer.seeks.last())
        composeRule.onNodeWithText("01:10 / 05:00").assertExists()
        composeRule.onNodeWithText("进度 01:10 / 05:00").assertExists()

        composeRule.onNode(hasText("快退 10s") and hasClickAction()).performClick()
        composeRule.waitForIdle()

        assertEquals(60_000L, fakePlayer.seeks.last())
        composeRule.onNodeWithText("01:00 / 05:00").assertExists()

        // RIGHT release still closes ActionDock back to FEED_PLAYING.
        composeRule.runOnIdle {
            vm.onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.DOWN))
            vm.onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.UP))
        }
        composeRule.waitForIdle()
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as? RemoteState.ShortFeed)?.phase)

        // 2. Hongguo short drama on TV shows progress and supports dock seeking.
        composeRule.runOnIdle {
            fakePlayer.positionMs = 150_000L
            fakePlayer.durationMs = 600_000L
            vm.playback.applyOpenedState(hg, PlayRequest(Mode.HONGGUO, hg.id), startAtSec = 150)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        composeRule.waitForIdle()

        composeRule.onNodeWithText("02:30 / 10:00").assertExists()
        composeRule.onNode(hasText("快进 10s") and hasClickAction()).performClick()
        composeRule.waitForIdle()
        assertEquals(160_000L, fakePlayer.seeks.last())
        composeRule.onNodeWithText("02:40 / 10:00").assertExists()

        // 3. Live session hides stage progress bar and dock seek controls.
        composeRule.runOnIdle {
            fakePlayer.positionMs = 0L
            fakePlayer.durationMs = 300_000L
            vm.playback.applyOpenedState(live, PlayRequest(Mode.DOUYIN, live.id), startAtSec = 0)
        }
        composeRule.waitForIdle()

        composeRule.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        composeRule.onNode(hasText("快进 10s") and hasClickAction()).assertDoesNotExist()
        composeRule.onNode(hasText("快退 10s") and hasClickAction()).assertDoesNotExist()
    }

    /** #1157: 清屏 on the TV short feed hides the bottom progress line with the rest; 显示信息 brings it back. */
    @Test
    fun tvCleanScreenHidesTheBottomProgressLine() {
        val vm = createReadyVm()
        val fakePlayer = FakePlayerState(positionMs = 60_000L, durationMs = 596_000L)
        val dy = douyinSession(id = "dy-1157", durationSec = 596, resumeSec = 60)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { AppRoot(vm) }
            }
        }
        fun key(key: RemoteKey) = composeRule.runOnIdle {
            vm.onKey(KeyInput(key, KeyPhase.DOWN))
            vm.onKey(KeyInput(key, KeyPhase.UP))
        }
        composeRule.runOnIdle {
            attachPlayer(vm.playback, fakePlayer.asExoPlayer())
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(dy, PlayRequest(Mode.DOUYIN, dy.id), startAtSec = 60)
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithContentDescription("播放进度").assertExists()

        key(RemoteKey.MENU)
        composeRule.onNode(hasText("清屏") and hasClickAction()).performScrollTo().performClick()
        key(RemoteKey.BACK)
        composeRule.waitForIdle()
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as? RemoteState.ShortFeed)?.phase)
        composeRule.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        key(RemoteKey.OK)
        composeRule.onNodeWithContentDescription("播放进度").assertDoesNotExist()

        key(RemoteKey.MENU)
        composeRule.onNode(hasText("显示信息") and hasClickAction()).performScrollTo().performClick()
        key(RemoteKey.BACK)
        composeRule.onNodeWithContentDescription("播放进度").assertExists()

        // 设置 › 外观 › 短视频底部进度条: 隐藏 keeps it off through pauses and plays, and next launch too.
        composeRule.runOnIdle { vm.toggleTvShortProgressHidden() }
        composeRule.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        key(RemoteKey.OK)
        composeRule.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        assertTrue(createReadyVm().tvShortProgressHidden)
        composeRule.runOnIdle { vm.toggleTvShortProgressHidden() }
        composeRule.onNodeWithContentDescription("播放进度").assertExists()
    }

    /** #886: the right-edge info panel and its scrim hid the drama's captions on every pause and episode change. */
    @Test
    fun tvHongguoShowsTheInfoPanelOnlyForLeftOrMenu() {
        val vm = createReadyVm()
        val fakePlayer = FakePlayerState(positionMs = 150_000L, durationMs = 600_000L)
        val hg = hongguoSession(id = "hg-886", durationSec = 600, resumeSec = 150)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { AppRoot(vm) }
            }
        }
        fun key(key: RemoteKey) = composeRule.runOnIdle {
            vm.onKey(KeyInput(key, KeyPhase.DOWN))
            vm.onKey(KeyInput(key, KeyPhase.UP))
        }
        fun assertPanel(shown: Boolean) {
            composeRule.waitForIdle()
            for (text in listOf("上下集", "2 倍速")) {
                val node = composeRule.onNodeWithText(text, substring = true)
                if (shown) node.assertExists() else node.assertDoesNotExist()
            }
        }
        composeRule.runOnIdle {
            attachPlayer(vm.playback, fakePlayer.asExoPlayer())
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(hg, PlayRequest(Mode.HONGGUO, hg.id), startAtSec = 150)
        }
        // The fake player is paused: neither opening nor pausing shows the panel.
        assertPanel(shown = false)
        composeRule.onNodeWithContentDescription("播放进度").assertExists()
        key(RemoteKey.OK)
        assertPanel(shown = false)

        // ↓ to the next episode keeps the picture clear.
        composeRule.runOnIdle {
            vm.playback.applyOpenedState(hg.copy(sessionId = "s-hg-886-2", currentEpisodeIndex = 1), PlayRequest(Mode.HONGGUO, hg.id), startAtSec = 0)
        }
        assertPanel(shown = false)

        key(RemoteKey.LEFT)
        assertEquals(ShortPhase.ACTION_DOCK, (vm.remote as? RemoteState.ShortFeed)?.phase)
        assertPanel(shown = true)
        key(RemoteKey.BACK)
        assertPanel(shown = false)
        key(RemoteKey.MENU)
        assertPanel(shown = true)

        // → still opens the episode drawer.
        key(RemoteKey.MENU)
        key(RemoteKey.RIGHT)
        assertEquals(ShortPhase.SIDE_DRAWER, (vm.remote as? RemoteState.ShortFeed)?.phase)
    }
}
