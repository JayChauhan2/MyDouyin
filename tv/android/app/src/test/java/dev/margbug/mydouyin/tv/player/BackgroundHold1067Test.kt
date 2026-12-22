package dev.margbug.mydouyin.tv.player

import android.app.ActivityManager
import android.content.ComponentCallbacks2
import android.content.Context
import android.content.pm.PackageManager
import androidx.media3.common.C
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/**
 * #1067: a phone leaving a 红果 episode for a moment (a reply in WeChat) held it paused instead of
 * freeing it, so coming back plays on without `POST /api/v1/play`, a new buffer and a black spinner.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class BackgroundHold1067Test {
    private val server = MockWebServer()
    /** Taken once: MockWebServer.url inside dispatch deadlocks against shutdown. */
    private lateinit var videoUrl: String
    private val plays = CopyOnWriteArrayList<PlayRequest>()
    private val closed = CopyOnWriteArrayList<String>()
    private lateinit var vm: AppViewModel

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                if (request.method == "DELETE") {
                    closed += path.substringAfterLast('/')
                    return MockResponse().addHeader("Connection", "close").setBody("{}")
                }
                if (path != "/api/v1/play") return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                plays += req
                val live = req.id.startsWith("live:")
                val session = PlaySession(
                    "sid-${req.id}-${plays.size}", req.source, req.id, streamUrl = videoUrl,
                    isLive = live, durationSec = if (live) 0 else 120,
                )
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(session))
            }
        }
        server.start()
        videoUrl = server.url("/video").toString()
    }

    /** A phone (touchscreen, no leanback), low on RAM when [lowRam]. */
    private fun phoneVm(lowRam: Boolean = false): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        Shadows.shadowOf(app.packageManager).setSystemFeature(PackageManager.FEATURE_TOUCHSCREEN, true)
        Shadows.shadowOf(app.packageManager).setSystemFeature(PackageManager.FEATURE_LEANBACK, false)
        Shadows.shadowOf(app.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager).setIsLowRamDevice(lowRam)
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        return AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") }).also { model ->
            waitFor { model.core != CoreUi.Starting }
            AppViewModel::class.java.getDeclaredField("client").apply {
                isAccessible = true
                set(model, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
            }
            AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
                isAccessible = true
                invoke(model, CoreUi.Ready)
            }
            vm = model
        }
    }

    private fun waitFor(condition: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!condition() && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        assertTrue("timed out", condition())
    }

    @After fun tearDown() {
        if (::vm.isInitialized) vm.playback.close()
        server.shutdown()
    }

    private fun playEpisode(id: String = "drama-1"): PlaySession {
        vm.play(PlayRequest(Mode.HONGGUO, id), live = false)
        waitFor { vm.playback.session?.id == id && vm.playback.player != null }
        vm.playback.playWhenReady(true)
        return checkNotNull(vm.playback.session)
    }

    @Test fun backFromFifteenSecondsAwayPlaysOnWithoutResolvingAgain() {
        phoneVm()
        val s = playEpisode()
        val player = checkNotNull(vm.playback.player)

        vm.onStop()
        assertSame("the player and its buffer stay", player, vm.playback.player)
        assertFalse("no sound in the background", player.playWhenReady)
        assertTrue(vm.playback.heldInBackground)
        ShadowLooper.idleMainLooper(15, TimeUnit.SECONDS)
        assertSame(player, vm.playback.player)
        assertFalse(player.playWhenReady)

        vm.onStart()
        ShadowLooper.idleMainLooper()
        assertSame(player, vm.playback.player)
        assertTrue("plays on at once", player.playWhenReady)
        assertFalse(vm.playback.heldInBackground)
        assertEquals("no second POST /api/v1/play", 1, plays.size)
        assertFalse("the core session stays open", s.sessionId in closed)
        assertEquals(s.sessionId, vm.playback.session?.sessionId)
    }

    @Test fun pausedBeforeLeavingStaysPausedOnReturn() {
        phoneVm()
        playEpisode()
        vm.playback.playWhenReady(false)
        val player = checkNotNull(vm.playback.player)
        vm.onStop()
        vm.onStart()
        ShadowLooper.idleMainLooper()
        assertSame(player, vm.playback.player)
        assertFalse(player.playWhenReady)
        assertEquals(1, plays.size)
    }

    @Test fun pastTheHoldTheVideoIsFreedAndOpensAgainWhereItStopped() {
        phoneVm()
        val s = playEpisode()
        checkNotNull(vm.playback.player).seekTo(42_000)
        vm.onStop()
        ShadowLooper.idleMainLooper(PlaybackController.BACKGROUND_HOLD_MS, TimeUnit.MILLISECONDS)
        assertNull("freed when the hold ends", vm.playback.player)
        assertFalse(vm.playback.heldInBackground)
        waitFor { s.sessionId in closed }

        vm.onStart()
        waitFor { plays.size == 2 && vm.playback.player != null }
        assertEquals("opens again where it stopped", 42_000L, vm.playback.positionMs())
        assertTrue(vm.playback.diagnostics.report(RuntimeEnvironment.getApplication()).contains("background_hold_expired"))
    }

    @Test fun memoryPressureEndsTheHold() {
        phoneVm()
        playEpisode()
        vm.onStop()
        assertTrue(vm.playback.heldInBackground)
        @Suppress("DEPRECATION")
        vm.trimMemory(ComponentCallbacks2.TRIM_MEMORY_MODERATE)
        assertNull(vm.playback.player)
        assertFalse(vm.playback.heldInBackground)
        vm.onStart()
        waitFor { plays.size == 2 && vm.playback.player != null }
    }

    @Test fun aLowRamPhoneFreesTheVideoAtOnce() {
        phoneVm(lowRam = true)
        val s = playEpisode()
        vm.onStop()
        assertNull(vm.playback.player)
        assertFalse(vm.playback.heldInBackground)
        waitFor { s.sessionId in closed }
        vm.onStart()
        waitFor { plays.size == 2 && vm.playback.player != null }
    }

    @Test fun aLiveRoomIsNotHeldAndOpensFreshOnReturn() {
        phoneVm()
        vm.play(PlayRequest(Mode.DOUYIN, "live:room1"), live = true)
        waitFor { vm.playback.session?.isLive == true && vm.playback.player != null }
        val s = checkNotNull(vm.playback.session)
        vm.onStop()
        assertNull("a live stream is never held", vm.playback.player)
        waitFor { s.sessionId in closed }
        vm.onStart()
        waitFor { plays.size == 2 && vm.playback.session?.sessionId != s.sessionId }
    }

    @Test fun backgroundPlaybackStillKeepsTheSoundGoing() {
        phoneVm()
        playEpisode()
        vm.playback.backgroundVideoAudio = true
        val player = checkNotNull(vm.playback.player)
        vm.onStop()
        assertSame(player, vm.playback.player)
        assertTrue("后台播放 plays on", player.playWhenReady)
        assertFalse(vm.playback.heldInBackground)
        assertTrue(C.TRACK_TYPE_VIDEO in player.trackSelectionParameters.disabledTrackTypes)
    }
}
