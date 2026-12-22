package dev.margbug.mydouyin.tv.player

import androidx.compose.ui.test.junit4.createComposeRule
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.SleepTimerPreset
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** 红果's auto-play to the next episode on a TV (#1028). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HongguoAutoAdvance1028Test {
    @get:Rule val compose = createComposeRule()
    private val server = MockWebServer()
    private val plays = CopyOnWriteArrayList<Int>()
    private val closed = CopyOnWriteArrayList<String>()
    private val streams = CountDownLatch(1)
    private lateinit var base: String
    private lateinit var vm: AppViewModel

    private val drama = MediaCard(Mode.HONGGUO, "hg-1", title = "测试短剧", isVertical = true, totalEpisodes = 3)

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                if (request.method == "DELETE") {
                    closed += path.substringAfterLast('/')
                    return MockResponse().addHeader("Connection", "close").setBody("{}")
                }
                // The episodes' streams answer only once the test is over: the player stays buffering.
                if (path.startsWith("/hg-ep-")) {
                    streams.await(10, TimeUnit.SECONDS)
                    return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                }
                if (path != "/api/v1/play") return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                plays += req.episodeIndex
                val ep = req.episodeIndex
                val session = PlaySession(
                    "hg-ep-$ep", Mode.HONGGUO, drama.id, title = drama.title,
                    streamUrl = "$base/hg-ep-$ep.mp4", streamType = "mp4",
                    isVertical = true, aspectRatio = 9f / 16f, durationSec = 90,
                    episodes = (0 until 3).map { Episode(it, id = "ep-$it", title = "第${it + 1}集") },
                    currentEpisodeIndex = ep,
                )
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(session))
            }
        }
        server.start()
        // MockWebServer.url waits on the server's lock, which shutdown holds: a late request would hang it.
        base = server.url("/").toString().trimEnd('/')
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        waitFor { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
    }

    @After fun tearDown() {
        if (::vm.isInitialized) vm.playback.close()
        streams.countDown()
        server.shutdown()
    }

    private fun waitFor(condition: () -> Boolean) = compose.waitUntil(60_000) {
        ShadowLooper.idleMainLooper()
        condition()
    }

    private val PlaybackController.queuedUris: List<String>
        get() = checkNotNull(player).let { p -> (0 until p.mediaItemCount).map { p.getMediaItemAt(it).localConfiguration!!.uri.path!! } }

    /** Episode 1 plays to its first frame with episode 2 resolved and loaded behind it. */
    private fun playFirstEpisodeWithSecondQueued(): Player {
        vm.openCard(drama)
        waitFor { vm.playback.session?.sessionId == "hg-ep-0" && vm.playback.queuedUris.size == 2 }
        assertEquals(listOf("/hg-ep-0.mp4", "/hg-ep-1.mp4"), vm.playback.queuedUris)
        vm.playback.onFirstFrameRendered()
        return checkNotNull(vm.playback.player)
    }

    /** What Media3 tells the player's listener when it pauses at the end of episode 1. */
    private fun reachEndOfEpisode() {
        val listener = PlaybackController::class.java.getDeclaredField("listener").run {
            isAccessible = true
            get(vm.playback) as Player.Listener
        }
        listener.onPlayWhenReadyChanged(false, Player.PLAY_WHEN_READY_CHANGE_REASON_END_OF_MEDIA_ITEM)
    }

    @Test fun autoPlayGoesOnFromTheQueuedEpisodeWithoutTheCoverOrANewStream() {
        val player = playFirstEpisodeWithSecondQueued()
        reachEndOfEpisode()
        val pb = vm.playback
        assertEquals("hg-ep-1", pb.session?.sessionId)
        // The same player plays on into what it buffered of episode 2; episode 1 is gone from it.
        assertSame(player, pb.player)
        assertEquals("/hg-ep-1.mp4", player.currentMediaItem!!.localConfiguration!!.uri.path)
        assertEquals(0, player.currentMediaItemIndex)
        assertTrue(player.playWhenReady)
        // Episode 2 was resolved once, ahead of time.
        assertEquals(1, plays.count { it == 1 })
        // Episode 1's frame stays up until episode 2's first: no series poster in between.
        val overlay = shortStageOverlay(pb.session, vm.playbackQueue?.current?.id, pb.switching, pb.renderedFirstFrame, pb.error != null, pb.preserveSeriesFrame)
        assertEquals(ShortStageOverlay.SEAMLESS_LOADING, overlay)
        waitFor { "hg-ep-0" in closed }
    }

    @Test fun anEndThatDoesNotGoOnTakesTheQueuedEpisodeOutOfThePlayer() {
        playFirstEpisodeWithSecondQueued()
        vm.selectSleepTimer(SleepTimerPreset.END_OF_EPISODE)
        reachEndOfEpisode()
        assertEquals("hg-ep-0", vm.playback.session?.sessionId)
        // Play after the sleep timer must not run into episode 2 under episode 1's session.
        assertEquals(listOf("/hg-ep-0.mp4"), vm.playback.queuedUris)
    }

    @Test fun aRebuildWhileTheNextEpisodeLoadsKeepsTheSeriesFrameState() {
        playFirstEpisodeWithSecondQueued()
        val pb = vm.playback
        pb.prepareEpisodeSwitch()
        pb.open(checkNotNull(pb.session).copy(sessionId = "hg-ep-2", currentEpisodeIndex = 2, streamUrl = "$base/hg-ep-2.mp4"), PlayRequest(Mode.HONGGUO, drama.id, episodeIndex = 2))
        val before = pb.player
        val failure = PlaybackException("decoder", null, PlaybackException.ERROR_CODE_DECODING_FAILED)
        pb.handlePlayerError(failure)
        ShadowLooper.idleMainLooper()
        assertNotEquals(before, pb.player)
        assertTrue(pb.preserveSeriesFrame)
        val overlay = shortStageOverlay(pb.session, vm.playbackQueue?.current?.id, pb.switching, pb.renderedFirstFrame, pb.error != null, pb.preserveSeriesFrame)
        assertEquals(ShortStageOverlay.SEAMLESS_LOADING, overlay)
    }
}
