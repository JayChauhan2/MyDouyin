package dev.margbug.mydouyin.tv.ui

import android.os.Looper
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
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
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.RouteOption
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.LONG_STAGE_TAG
import dev.margbug.mydouyin.tv.ui.phone.RADIO_BACKDROP_TAG
import dev.margbug.mydouyin.tv.ui.phone.RADIO_STAGE_TAG
import dev.margbug.mydouyin.tv.ui.phone.RadioStatus
import dev.margbug.mydouyin.tv.ui.phone.isAudioStation
import dev.margbug.mydouyin.tv.ui.phone.radioStageInfo
import java.lang.reflect.Proxy
import kotlinx.coroutines.test.TestScope
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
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

/** #1011: a radio station plays on a lit stage with its card, not on the empty black video surface. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
class RadioStage1011Test {
    @get:Rule val compose = createComposeRule()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel

    private val radio = Mode.of("radio")
    private val station = MediaCard(
        radio, "cnr1", title = "CNR-1 中国之声", subtitle = "中国大陆 · news", isLive = true,
        extra = buildJsonObject { put("contentKind", JsonPrimitive("radio")) },
    )
    private val session = PlaySession(
        sessionId = "s-cnr1", source = radio, id = "cnr1", title = "CNR-1 中国之声", isLive = true,
        streamUrl = "http://127.0.0.1/cnr1.m3u8",
        routes = listOf(RouteOption("main", "主线路 · HLS", active = true), RouteOption("backup", "备用线路 · HLS")),
    )

    /** A player that reports play and pause back to its listeners, as ExoPlayer does. */
    private class FakePlayer {
        var playing = true
        val listeners = mutableListOf<Player.Listener>()
        val exo: ExoPlayer = Proxy.newProxyInstance(ExoPlayer::class.java.classLoader, arrayOf(ExoPlayer::class.java)) { proxy, method, args ->
            when (method.name) {
                "addListener" -> { (args?.firstOrNull() as? Player.Listener)?.let(listeners::add); Unit }
                "removeListener" -> { listeners.remove(args?.firstOrNull()); Unit }
                "isPlaying", "getPlayWhenReady" -> playing
                "setPlayWhenReady" -> {
                    playing = args?.firstOrNull() as? Boolean ?: playing
                    listeners.toList().forEach { it.onIsPlayingChanged(playing) }
                    Unit
                }
                "play" -> { playing = true; listeners.toList().forEach { it.onIsPlayingChanged(true) }; Unit }
                "pause" -> { playing = false; listeners.toList().forEach { it.onIsPlayingChanged(false) }; Unit }
                "getPlaybackState" -> Player.STATE_READY
                "getApplicationLooper" -> Looper.getMainLooper()
                "getAvailableCommands" -> Player.Commands.EMPTY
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
                "equals" -> proxy === args?.firstOrNull()
                "hashCode" -> System.identityHashCode(proxy)
                "toString" -> "FakeRadioPlayer"
                else -> when (method.returnType) {
                    Boolean::class.javaPrimitiveType -> false
                    Int::class.javaPrimitiveType -> 0
                    Long::class.javaPrimitiveType -> 0L
                    Float::class.javaPrimitiveType -> 0f
                    Double::class.javaPrimitiveType -> 0.0
                    else -> null
                }
            }
        } as ExoPlayer
    }

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = MockResponse().addHeader("Connection", "close").setBody("{}")
        }
        server.start()
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, sleepScope = TestScope())
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
    }

    @After fun tearDown() {
        runCatching { vm.playback.close() }
        server.shutdown()
    }

    private fun play(card: MediaCard, s: PlaySession): FakePlayer {
        val player = FakePlayer()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            AppViewModel::class.java.declaredMethods.first { it.name == "setPlayOrigin" }.apply {
                isAccessible = true
                invoke(vm, card)
            }
            PlaybackController::class.java.declaredMethods.first { it.name == "setPlayer" }.apply {
                isAccessible = true
                invoke(vm.playback, player.exo)
            }
            // The controller listens to the players it builds; this one is handed in.
            player.listeners += PlaybackController::class.java.getDeclaredField("listener").run {
                isAccessible = true
                get(vm.playback) as Player.Listener
            }
            vm.intent(UiIntent.PlayLong(live = true))
            vm.playback.applyOpenedState(s, PlayRequest(s.source, s.id))
            player.listeners.toList().forEach { it.onIsPlayingChanged(true) }
        }
        compose.waitForIdle()
        return player
    }

    @Test fun aStationPlaysOnItsLitStageWithItsCardAndEveryControl() {
        val player = play(station, session)
        compose.onNodeWithTag(RADIO_STAGE_TAG).assertIsDisplayed()
        compose.onNodeWithTag(RADIO_BACKDROP_TAG).assertIsDisplayed()
        val stage = compose.onNodeWithTag(LONG_STAGE_TAG)
        stage.assertIsDisplayed()
        onStage("CNR-1 中国之声").assertIsDisplayed()
        onStage("直播中").assertIsDisplayed()
        onStage("主线路 · HLS").assertIsDisplayed()
        onStage("中国大陆").assertIsDisplayed()
        onStage("news").assertIsDisplayed()
        // The overview below keeps its actions.
        compose.onNodeWithText("刷新重连", useUnmergedTree = true).assertExists()
        compose.onNodeWithText("分享", useUnmergedTree = true).assertExists()

        compose.onNodeWithContentDescription("暂停").performClick()
        compose.runOnIdle { assertFalse(player.playing) }
        onStage("已暂停").assertIsDisplayed()
        compose.onNodeWithContentDescription("播放").performClick()
        compose.runOnIdle { assertTrue(player.playing) }
        onStage("直播中").assertIsDisplayed()
    }

    @Test @Config(qualifiers = "w915dp-h412dp-land-xhdpi")
    fun landscapeFullScreenShowsTheStationCard() {
        play(station, session)
        compose.onNodeWithTag(RADIO_STAGE_TAG).assertIsDisplayed()
        onStage("CNR-1 中国之声").assertIsDisplayed()
        onStage("直播中").assertIsDisplayed()
        compose.onNodeWithContentDescription("暂停").assertIsDisplayed()
    }

    private fun onStage(text: String) =
        compose.onNode(hasText(text) and hasAnyAncestor(hasTestTag(RADIO_STAGE_TAG)), useUnmergedTree = true)

    @Test fun aLiveVideoKeepsItsPicture() {
        val room = MediaCard(Mode.DOUYIN, "room", title = "直播间", isLive = true)
        play(room, session.copy(source = Mode.DOUYIN, id = "room", title = "直播间"))
        compose.onNodeWithTag(LONG_STAGE_TAG).assertIsDisplayed()
        compose.onNodeWithTag(RADIO_STAGE_TAG).assertDoesNotExist()
    }

    @Test fun onlySoundCardsAreStationsAndTheCardFollowsPlayback() {
        assertTrue(station.isAudioStation())
        assertTrue(station.copy(extra = buildJsonObject { put("contentKind", JsonPrimitive(" Podcast ")) }).isAudioStation())
        assertFalse(station.copy(extra = buildJsonObject { put("contentKind", JsonPrimitive("tv_live")) }).isAudioStation())
        assertFalse(station.copy(extra = buildJsonObject {}).isAudioStation())
        assertFalse((null as MediaCard?).isAudioStation())

        val info = radioStageInfo(session.copy(subtitle = "新闻和报纸摘要"), station, "", isPlaying = true, buffering = false)
        assertEquals("CNR-1 中国之声", info.title)
        assertEquals("主线路 · HLS · 新闻和报纸摘要", info.meta)
        assertEquals(listOf("中国大陆", "news"), info.tags)
        assertEquals(RadioStatus.LIVE, info.status)
        assertEquals(RadioStatus.CONNECTING, radioStageInfo(null, station, "", isPlaying = false, buffering = false).status)
        assertEquals(RadioStatus.BUFFERING, radioStageInfo(session, station, "", isPlaying = true, buffering = true).status)
        assertEquals(RadioStatus.PAUSED, radioStageInfo(session, station, "", isPlaying = false, buffering = false).status)
        assertEquals("CNR-1 中国之声", radioStageInfo(null, station, "", isPlaying = false, buffering = false).title)
    }
}
