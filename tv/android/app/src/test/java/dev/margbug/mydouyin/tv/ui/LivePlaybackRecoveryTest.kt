package dev.margbug.mydouyin.tv.ui

import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.player.LiveStallTracker
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class LivePlaybackRecoveryTest {

    private lateinit var server: MockWebServer
    private val playRequests = CopyOnWriteArrayList<PlayRequest>()
    private var nextSessionSeq = 0

    private val room1Card = MediaCard(source = Mode.DOUYIN, id = "live:room1", title = "LOL 排位", author = "主播1", isLive = true)
    private val room2Card = MediaCard(source = Mode.DOUYIN, id = "live:room2", title = "绝地求生", author = "主播2", isLive = true)

    private fun liveSessionFor(req: PlayRequest): PlaySession {
        val tiers = listOf("原画", "蓝光", "超清", "高清")
        val active = req.quality.takeIf { it in tiers } ?: tiers.first()
        val seq = ++nextSessionSeq
        return PlaySession(
            sessionId = "live-sess-$seq",
            source = req.source,
            id = req.id,
            title = if (req.id == room1Card.id) room1Card.title else room2Card.title,
            author = if (req.id == room1Card.id) room1Card.author else room2Card.author,
            isLive = true,
            streamUrl = server.url("/stream/${req.id}/${active}/$seq.m3u8").toString(),
            streamType = "hls",
            qualities = tiers.map { QualityOption(id = it, label = it, active = it == active) },
        )
    }

    @Before
    fun setUp() {
        playRequests.clear()
        nextSessionSeq = 0
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    path == "/api/v1/play" && request.method == "POST" -> {
                        val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                        playRequests.add(req)
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(CoreJson.encodeToString(liveSessionFor(req)))
                    }
                    path.endsWith(".m3u8") -> {
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2,\nseg.ts\n")
                    }
                    else -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
        ShadowLooper.idleMainLooper()
    }

    private fun createReadyVm(sleepScope: TestScope = TestScope(StandardTestDispatcher())): AppViewModel {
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
        return vm
    }

    private fun waitUntil(timeoutMs: Long = 60_000, predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (!predicate() && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        assertTrue("timed out waiting for expected state", predicate())
    }

    @Test
    fun targetBufferBytesGives32MiBToNormalDevicesAnd16MiBToLowRamDevices() {
        assertEquals(32 * 1024 * 1024, PlaybackController.targetBufferBytes(isLowRamDevice = false))
        assertEquals(16 * 1024 * 1024, PlaybackController.targetBufferBytes(isLowRamDevice = true))
    }

    @Test
    fun playLiveChannelRemembersSelectedLiveQualityAcrossRoomSwitches() {
        val vm = createReadyVm()
        try {
            vm.openCard(room1Card, listOf(room1Card, room2Card))
            waitUntil { vm.playback.session?.id == room1Card.id }
            assertEquals("", playRequests.last().quality)

            vm.switchQuality("蓝光")
            waitUntil { vm.playback.session?.qualities?.any { it.id == "蓝光" && it.active } == true }
            assertEquals("蓝光", playRequests.last().quality)

            vm.playLiveChannel(1)
            waitUntil { vm.playback.session?.id == room2Card.id }
            assertEquals(room2Card.id, playRequests.last().id)
            assertEquals("蓝光", playRequests.last().quality)
        } finally {
            vm.playback.close()
        }
    }

    @Test
    fun liveErrorAutoDowngradesWithToastThenReconnectsOnceBeforeShowingFatalError() {
        val vm = createReadyVm()
        try {
            vm.openCard(room1Card, listOf(room1Card))
            waitUntil { vm.playback.session?.id == room1Card.id }

            // Error at 原画 -> auto-downgrade to 蓝光 + toast
            val ioErr = PlaybackException("io", null, PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED)
            vm.playback.handlePlayerError(ioErr)
            assertEquals("直播流中断，已自动切换至蓝光", vm.toast?.message)
            waitUntil { vm.playback.session?.qualities?.any { it.id == "蓝光" && it.active } == true }
            assertEquals("蓝光", playRequests.last().quality)
            assertNull(vm.playback.error)

            // Move to lowest tier 高清 so no lower tier remains
            vm.switchQuality("高清")
            waitUntil { vm.playback.session?.qualities?.any { it.id == "高清" && it.active } == true }
            val countBeforeReconnect = playRequests.size

            // First error at lowest tier -> fresh room reconnect once
            vm.playback.handlePlayerError(ioErr)
            assertEquals("直播连接中断，正在自动重连…", vm.toast?.message)
            waitUntil { playRequests.size == countBeforeReconnect + 1 && !vm.playback.switching }
            assertNull(vm.playback.error)

            // Second error at lowest tier -> exhausts recovery and surfaces error banner
            vm.playback.handlePlayerError(ioErr)
            assertNotNull(vm.playback.error)

            // Pressing OK while error banner is shown triggers reconnectLive()
            val countBeforeOk = playRequests.size
            assertTrue(vm.onKey(KeyInput(RemoteKey.OK, KeyPhase.DOWN)))
            assertEquals("正在刷新重连直播…", vm.toast?.message)
            waitUntil { playRequests.size == countBeforeOk + 1 && !vm.playback.switching }
            assertNull(vm.playback.error)
        } finally {
            vm.playback.close()
        }
    }

    @Test
    fun liveStallTrackerAndControllerTriggerDowngradeWithToastAndCooldown() {
        val tracker = LiveStallTracker()

        // Does not trigger before initial first frame is rendered
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = false, nowMs = 0L))
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = false, nowMs = 15_000L))

        // Continuous buffering >= 12 s after first frame triggers once
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 20_000L))
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 31_000L))
        assertTrue(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 32_000L))

        // Cooldown prevents immediate second trigger within 20 s
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 35_000L))
        assertFalse(tracker.observe(Player.STATE_READY, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 36_000L))
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 37_000L))
        assertFalse(tracker.observe(Player.STATE_READY, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 38_000L))
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 39_000L))

        // After cooldown (>= 20 s after 32_000 -> >= 52_000), 3 separate stalls within 25 s triggers
        tracker.reset(clearCooldown = false)
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 55_000L))
        assertFalse(tracker.observe(Player.STATE_READY, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 56_000L))
        assertFalse(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 60_000L))
        assertFalse(tracker.observe(Player.STATE_READY, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 61_000L))
        assertTrue(tracker.observe(Player.STATE_BUFFERING, isLive = true, playWhenReady = true, switching = false, hasRenderedFirstFrame = true, nowMs = 65_000L))

        // End-to-end ViewModel stall downgrade shows toast and requests next lower tier
        val vm = createReadyVm()
        try {
            vm.openCard(room1Card, listOf(room1Card))
            waitUntil { vm.playback.session?.id == room1Card.id }
            vm.playback.onFirstFrameRendered()

            assertFalse(vm.playback.checkLiveStall(Player.STATE_BUFFERING, playWhenReady = true, nowMs = 1_000L))
            assertTrue(vm.playback.checkLiveStall(Player.STATE_BUFFERING, playWhenReady = true, nowMs = 13_500L))
            assertEquals("网络卡顿，已自动降低画质至蓝光", vm.toast?.message)
            waitUntil { vm.playback.session?.qualities?.any { it.id == "蓝光" && it.active } == true }
            assertEquals("蓝光", playRequests.last().quality)
        } finally {
            vm.playback.close()
        }
    }

    @Test
    fun behindLiveWindowRecoversInPlaceUpToThreeTimesBeforeEscalating() {
        val app = RuntimeEnvironment.getApplication()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        var now = 1_000L
        var escalated = 0
        val controller = PlaybackController(
            context = app,
            scope = scope,
            client = { null },
            settings = { TvSettings() },
            onEnded = {},
            onLiveError = { escalated++; false },
            clockMs = { now },
        )
        try {
            val sess = PlaySession(
                sessionId = "blw-1",
                source = Mode.DOUYIN,
                id = "live:r1",
                isLive = true,
                streamUrl = "http://127.0.0.1/live.m3u8",
                streamType = "hls",
            )
            controller.applyOpenedState(sess, PlayRequest(Mode.DOUYIN, "live:r1"))

            val blw = PlaybackException("behind", null, PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW)
            repeat(3) {
                now += 1_000L
                controller.handlePlayerError(blw)
                assertNull("should recover BEHIND_LIVE_WINDOW without fatal error", controller.error)
                assertEquals(0, escalated)
            }

            // 4th rapid occurrence escalates to onLiveError / fatal error
            now += 1_000L
            controller.handlePlayerError(blw)
            assertEquals(1, escalated)
            assertNotNull(controller.error)
        } finally {
            controller.close()
            scope.cancel()
        }
    }

    @Test
    fun reconnectLiveReloadsCurrentRoomAndResetsRecoveryBudget() {
        val vm = createReadyVm()
        try {
            vm.openCard(room1Card, listOf(room1Card))
            waitUntil { vm.playback.session?.id == room1Card.id }
            val before = playRequests.size

            vm.reconnectLive()
            assertEquals("正在刷新重连直播…", vm.toast?.message)
            waitUntil { playRequests.size == before + 1 && !vm.playback.switching }
            assertEquals(room1Card.id, playRequests.last().id)
            assertNull(vm.playback.error)
        } finally {
            vm.playback.close()
        }
    }
}
