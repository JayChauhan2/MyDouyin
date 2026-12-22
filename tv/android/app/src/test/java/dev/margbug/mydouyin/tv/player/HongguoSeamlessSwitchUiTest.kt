package dev.margbug.mydouyin.tv.player

import android.os.Looper
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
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
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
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
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class HongguoSeamlessSwitchUiTest {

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
        createdVms.forEach { vm -> runCatching { vm.playback.close() } }
        createdVms.clear()
        server.shutdown()
    }

    private class FakePlayerState(
        var positionMs: Long,
        var durationMs: Long,
        var playing: Boolean = true,
    ) {
        var stopCalls = 0
        var clearMediaItemsCalls = 0

        fun asExoPlayer(): ExoPlayer = Proxy.newProxyInstance(
            ExoPlayer::class.java.classLoader,
            arrayOf(ExoPlayer::class.java),
        ) { _, method, args ->
            when (method.name) {
                "getCurrentPosition", "getContentPosition", "getBufferedPosition" -> positionMs
                "getDuration", "getContentDuration" -> durationMs
                "stop" -> {
                    stopCalls++
                    Unit
                }
                "clearMediaItems" -> {
                    clearMediaItemsCalls++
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
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        createdVms += vm
        return vm
    }

    private fun attachPlayer(pb: PlaybackController, player: ExoPlayer) {
        val setter = PlaybackController::class.java.declaredMethods.first { it.name == "setPlayer" }
        setter.isAccessible = true
        setter.invoke(pb, player)
    }

    private val dramaEpisodes = listOf(
        Episode(index = 0, id = "ep-1", title = "第1集"),
        Episode(index = 1, id = "ep-2", title = "第2集"),
        Episode(index = 2, id = "ep-3", title = "第3集"),
    )

    private val dramaCard = MediaCard(
        source = Mode.HONGGUO,
        id = "hg-1001",
        title = "红果无缝切集测试剧",
        author = "红果剧场",
        cover = "http://127.0.0.1/poster.jpg",
        aspect = Aspect.VERTICAL,
        isVertical = true,
        totalEpisodes = 3,
    )

    private val otherDramaCard = MediaCard(
        source = Mode.HONGGUO,
        id = "hg-2002",
        title = "另一部短剧",
        cover = "http://127.0.0.1/other-poster.jpg",
        aspect = Aspect.VERTICAL,
        isVertical = true,
        totalEpisodes = 10,
    )

    private fun episodeSession(epIndex: Int, durationSec: Int = 120) = PlaySession(
        sessionId = "hg-1001-ep-$epIndex",
        source = Mode.HONGGUO,
        id = "hg-1001",
        title = "红果无缝切集测试剧",
        author = "红果剧场",
        cover = "http://127.0.0.1/poster.jpg",
        streamUrl = "http://127.0.0.1/hg-1001-$epIndex.m3u8",
        isVertical = true,
        aspectRatio = 9f / 16f,
        durationSec = durationSec,
        episodes = dramaEpisodes,
        currentEpisodeIndex = epIndex,
        actions = PlayActions(canCollect = true),
    )

    @Test
    fun touchShortFeedInSeriesEpisodeSwitchSkipsPosterCoverWhileCardSwitchShowsCover() {
        val vm = createReadyVm()
        val fakePlayer = FakePlayerState(positionMs = 45_000L, durationMs = 120_000L)

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(412.dp, 915.dp)) {
                    AppRoot(vm)
                }
            }
        }

        // Cold open of Episode 1 before first frame: poster cover + loading pill are shown (#265).
        composeRule.runOnIdle {
            attachPlayer(vm.playback, fakePlayer.asExoPlayer())
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(
                episodeSession(epIndex = 0, durationSec = 120),
                PlayRequest(Mode.HONGGUO, dramaCard.id, episodeIndex = 0, episodeId = "ep-1"),
                startAtSec = 45,
                origin = dramaCard,
            )
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertExists()
        composeRule.onNodeWithText("加载中…").assertExists()

        // First frame renders: cover lifts, episode label and progress appear.
        composeRule.runOnIdle { vm.playback.onFirstFrameRendered() }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertDoesNotExist()
        composeRule.onNodeWithText("第 1 / 3 集").assertExists()
        composeRule.onNodeWithText("00:45 / 02:00").assertExists()

        // Pause auto-advance so we can verify immediate (pre-stall) vs stalled seamless loading pill.
        composeRule.mainClock.autoAdvance = false

        // In-series Episode 2 handoff (prefetch-hit path): no cover flash, no immediate loading pill, metadata & progress update immediately.
        composeRule.runOnUiThread {
            fakePlayer.positionMs = 0L
            fakePlayer.durationMs = 150_000L
            vm.playback.applyOpenedState(
                episodeSession(epIndex = 1, durationSec = 150),
                PlayRequest(Mode.HONGGUO, dramaCard.id, episodeIndex = 1, episodeId = "ep-2"),
                startAtSec = 0,
                origin = dramaCard,
            )
        }
        composeRule.waitForIdle()
        composeRule.mainClock.advanceTimeByFrame()
        composeRule.waitForIdle()
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertDoesNotExist()
        composeRule.onNodeWithText("加载中…").assertDoesNotExist()
        composeRule.onNodeWithText("第 2 / 3 集").assertExists()
        composeRule.onNodeWithText("00:00 / 02:30").assertExists()

        // If buffering stalls past grace delay, compact loading pill appears without flashing the poster cover.
        composeRule.mainClock.advanceTimeBy(SEAMLESS_LOADING_PILL_DELAY_MS + 50L)
        composeRule.waitForIdle()
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertDoesNotExist()
        composeRule.onNodeWithText("加载中…").assertExists()

        // Once Ep 2 renders its first frame, the stall pill disappears.
        composeRule.runOnUiThread { vm.playback.onFirstFrameRendered() }
        composeRule.waitForIdle()
        composeRule.mainClock.advanceTimeByFrame()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("加载中…").assertDoesNotExist()

        // In-series Episode 3 miss path (prepareEpisodeSwitch): holds frame without calling stop/clearMediaItems or flashing cover.
        composeRule.runOnUiThread { vm.playback.prepareEpisodeSwitch() }
        composeRule.waitForIdle()
        composeRule.mainClock.advanceTimeByFrame()
        composeRule.waitForIdle()
        assertEquals(0, fakePlayer.stopCalls)
        assertEquals(0, fakePlayer.clearMediaItemsCalls)
        assertFalse(fakePlayer.playing)
        assertTrue(vm.playback.preserveSeriesFrame)
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertDoesNotExist()

        // Switching to a DIFFERENT drama card restores the #265 opaque poster cover and clears ExoPlayer.
        composeRule.runOnUiThread { vm.playback.prepareSwitch(otherDramaCard) }
        composeRule.waitForIdle()
        composeRule.mainClock.advanceTimeByFrame()
        composeRule.waitForIdle()
        assertEquals(1, fakePlayer.stopCalls)
        assertEquals(1, fakePlayer.clearMediaItemsCalls)
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertExists()
        composeRule.onNodeWithText("加载中…").assertExists()
    }

    @Test
    fun tvShortFeedInSeriesEpisodeSwitchSkipsPosterCoverWhileCardSwitchShowsCover() {
        val vm = createReadyVm()
        val fakePlayer = FakePlayerState(positionMs = 15_000L, durationMs = 120_000L)

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }

        // Cold open of Ep 1 on TV shows poster cover until first frame renders.
        composeRule.runOnIdle {
            attachPlayer(vm.playback, fakePlayer.asExoPlayer())
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(
                episodeSession(epIndex = 0, durationSec = 120),
                PlayRequest(Mode.HONGGUO, dramaCard.id, episodeIndex = 0, episodeId = "ep-1"),
                startAtSec = 15,
                origin = dramaCard,
            )
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertExists()

        composeRule.runOnIdle { vm.playback.onFirstFrameRendered() }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertDoesNotExist()
        // Hongguo's info panel, with the episode indicator, waits for ← (#886).
        composeRule.runOnIdle { vm.onKey(KeyInput(RemoteKey.LEFT)) }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("第 1 / 3 集").assertExists()

        // In-series Episode 2 handoff on TV: no cover flash, episode indicator updates immediately.
        composeRule.runOnIdle {
            fakePlayer.positionMs = 0L
            fakePlayer.durationMs = 150_000L
            vm.playback.applyOpenedState(
                episodeSession(epIndex = 1, durationSec = 150),
                PlayRequest(Mode.HONGGUO, dramaCard.id, episodeIndex = 1, episodeId = "ep-2"),
                startAtSec = 0,
                origin = dramaCard,
            )
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertDoesNotExist()
        composeRule.onNodeWithText("第 2 / 3 集").assertExists()

        // Switching to a different video card on TV restores the #265 opaque cover.
        composeRule.runOnIdle { vm.playback.prepareSwitch(otherDramaCard) }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag(SHORT_STAGE_COVER_TAG).assertExists()
    }
}
