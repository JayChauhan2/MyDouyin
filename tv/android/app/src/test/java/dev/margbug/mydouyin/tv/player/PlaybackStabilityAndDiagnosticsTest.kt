package dev.margbug.mydouyin.tv.player

import android.content.ClipboardManager
import android.content.Context
import android.graphics.SurfaceTexture
import android.media.MediaCodecInfo.CodecProfileLevel
import android.media.MediaFormat
import android.os.Build
import android.view.Surface
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.pressKey
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.Timeline
import androidx.media3.common.VideoSize
import androidx.media3.common.util.Size
import androidx.media3.exoplayer.ExoPlaybackException
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.analytics.AnalyticsListener
import dev.margbug.mydouyin.tv.BuildConfig
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DiagnosticsSnapshot
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.androidBugModeLabel
import dev.margbug.mydouyin.tv.ui.androidBugVersion
import dev.margbug.mydouyin.tv.ui.buildAndroidFeedbackIssueUrl
import dev.margbug.mydouyin.tv.ui.diagnosticsRemoteUrl
import dev.margbug.mydouyin.tv.ui.lowerResolutionQuality
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import okhttp3.Call
import okhttp3.EventListener
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.MediaCodecInfoBuilder
import org.robolectric.shadows.ShadowLooper
import org.robolectric.shadows.ShadowMediaCodecList
import org.robolectric.shadows.ShadowSystemClock
import org.robolectric.shadows.ShadowToast

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class PlaybackStabilityAndDiagnosticsTest {
    @get:Rule val compose = createComposeRule()
    private val server = MockWebServer()
    private val plays = CopyOnWriteArrayList<String>()
    private val closed = CopyOnWriteArrayList<String>()
    private val requestedQualities = CopyOnWriteArrayList<String>()
    private val uploadedDiagnostics = CopyOnWriteArrayList<DiagnosticsSnapshot>()
    private var mockRemoteWebUrl: String = ""
    private val releaseB = CountDownLatch(1)
    private val receivedB = CountDownLatch(1)
    private lateinit var vm: AppViewModel

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                if (request.method == "DELETE") {
                    closed += path.substringAfterLast('/')
                    return MockResponse().addHeader("Connection", "close").setBody("{}")
                }
                if (path == "/api/v1/health") {
                    return MockResponse().addHeader("Connection", "close").setBody("""{"ok":true,"remoteWebUrl":"$mockRemoteWebUrl"}""")
                }
                if (path == "/api/v1/diagnostics/snapshot" && request.method == "POST") {
                    uploadedDiagnostics += CoreJson.decodeFromString<DiagnosticsSnapshot>(request.body.readUtf8())
                    return MockResponse().addHeader("Connection", "close").setBody("""{"ok":true}""")
                }
                if (path != "/api/v1/play") return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                plays += req.id
                requestedQualities += req.quality
                if (req.id == "B") releaseB.await(5, TimeUnit.SECONDS)
                // Douyin plays its unnamed 智能 pick unless a definition is asked for.
                val douyinLadder = req.source == Mode.DOUYIN && req.id.startsWith("dy-")
                // A video Douyin serves in 1080P only, next to its 智能 pick.
                val douyinOnly1080 = req.source == Mode.DOUYIN && req.id.startsWith("dy1080-")
                val active = req.quality.ifEmpty { if (douyinLadder || douyinOnly1080) "智能" else "80" }
                val qualities = when {
                    req.source == Mode.BILI ->
                        listOf("80" to "高清 1080P", "64" to "高清 720P", "32" to "清晰 480P").map { (id, label) -> QualityOption(id, label, id == active) }
                    douyinLadder -> listOf("智能", "1080P", "720P", "540P").map { QualityOption(it, it, it == active) }
                    douyinOnly1080 -> listOf("智能", "1080P").map { QualityOption(it, it, it == active) }
                    else -> emptyList()
                }
                val sid = if (req.source == Mode.BILI || douyinLadder || douyinOnly1080) "sid-${req.id}-$active" else "sid-${req.id}"
                val session = PlaySession(sid, req.source, req.id, streamUrl = server.url("/video").toString(), qualities = qualities)
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(session))
            }
        }
        server.start()
        val http = CoreClient.defaultHttp().newBuilder().eventListener(object : EventListener() {
            override fun responseBodyEnd(call: Call, byteCount: Long) {
                if (call.request().url.encodedPath == "/api/v1/play" && plays.last() == "B") receivedB.countDown()
            }
        }).build()
        val app = RuntimeEnvironment.getApplication()
        // A TV as the qualifiers say; Robolectric's UiModeManager does not follow them (#1030 needs isTv).
        org.robolectric.Shadows.shadowOf(app.packageManager).setSystemFeature(android.content.pm.PackageManager.FEATURE_LEANBACK, true)
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        waitFor { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()), http))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
    }

    private fun waitFor(condition: () -> Boolean) = compose.waitUntil(60_000) {
        ShadowLooper.idleMainLooper()
        condition()
    }

    @After fun tearDown() {
        releaseB.countDown()
        if (::vm.isInitialized) vm.playback.close()
        server.shutdown()
    }

    @Test fun downDuringPrefetchUsesOnePlayAndKeepsTheSessionOpen() {
        val cards = listOf("A", "B").map { MediaCard(Mode.DOUYIN, it) }
        vm.openCard(cards.first(), cards)
        waitFor { "B" in plays }
        vm.onKey(KeyInput(RemoteKey.DOWN))
        releaseB.countDown()
        waitFor { vm.playback.session?.id == "B" }
        assertEquals(listOf("A", "B"), plays.toList())
        assertTrue("sid-B" !in closed)
    }

    @Test fun skippingPrefetchWhileWaitingClosesOnlyTheSkippedSession() {
        val cards = listOf("A", "B", "C").map { MediaCard(Mode.DOUYIN, it) }
        vm.openCard(cards.first(), cards)
        waitFor { "B" in plays }
        repeat(2) { vm.onKey(KeyInput(RemoteKey.DOWN)) }
        waitFor { vm.playback.session?.id == "C" }
        releaseB.countDown()
        waitFor { "sid-A" in closed && "sid-B" in closed }
        assertEquals(listOf("A", "B", "C"), plays.toList())
        assertEquals(listOf("sid-A", "sid-B"), closed.sorted())
        assertEquals("C", vm.playback.session?.id)
    }

    @Test fun leavingFeedReleasesUnclaimedPrefetchWhenItArrives() {
        val cards = listOf("A", "B").map { MediaCard(Mode.DOUYIN, it) }
        vm.openCard(cards.first(), cards)
        waitFor { "B" in plays }
        vm.onKey(KeyInput(RemoteKey.BACK))
        releaseB.countDown()
        waitFor { "sid-A" in closed && "sid-B" in closed }
        assertNull(vm.playback.session)
    }

    @Test fun switchingWhenPlayResponseArrivesClosesTheSkippedSession() {
        vm.play(PlayRequest(Mode.DOUYIN, "B"), live = false)
        releaseB.countDown()
        // Hold the main thread until B's response arrives, then switch before its continuation runs.
        assertTrue(receivedB.await(5, TimeUnit.SECONDS))
        vm.play(PlayRequest(Mode.DOUYIN, "C"), live = false)
        waitFor { vm.playback.session?.id == "C" }
        waitFor { "sid-B" in closed }
        assertEquals(listOf("sid-B"), closed.toList())
    }

    private fun openVod() {
        val session = PlaySession(
            "private-session", Mode.DOUYIN, "item-42", streamUrl = server.url("/video").toString(),
            streamType = "mp4", qualities = listOf(QualityOption("hd", "1080P", active = true)),
            episodes = listOf(Episode(0), Episode(1)),
        )
        vm.playback.open(session, PlayRequest(session.source, session.id), startAtSec = 31)
    }

    @Test fun episodeSwitchStopsTheSourceAndKeepsTheMediaItem() {
        openVod()
        val p = checkNotNull(vm.playback.player)
        val item = p.currentMediaItem
        assertEquals(Player.STATE_BUFFERING, p.playbackState)
        vm.playback.onFirstFrameRendered()
        vm.playback.prepareEpisodeSwitch()
        assertEquals(Player.STATE_IDLE, p.playbackState)
        assertEquals(item, p.currentMediaItem)
        assertTrue(vm.playback.preserveSeriesFrame)
    }

    @Test fun decoderFailureRebuildsOnceAtCurrentPositionAndRecordsRecovery() {
        openVod()
        val pb = vm.playback
        val original = checkNotNull(pb.player)
        original.seekTo(31_234L)
        val failure = PlaybackException("decoder", null, PlaybackException.ERROR_CODE_DECODING_FAILED)
        pb.handlePlayerError(failure)
        ShadowLooper.idleMainLooper()
        val replacement = checkNotNull(pb.player)
        assertNotSame(original, replacement)
        assertEquals(31_234L, replacement.currentPosition)
        assertNull(pb.error)
        pb.handlePlayerError(failure)
        ShadowLooper.idleMainLooper()
        assertSame(replacement, pb.player)
        assertTrue(pb.error.orEmpty().contains("ERROR_CODE_DECODING_FAILED"))
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertEquals(1, report.lines().count { "codec_recovery" in it })
        assertTrue(report.contains("codec_recovery ERROR_CODE_DECODING_FAILED @31234ms"))
    }

    /** #1204: a player rebuilt under 铺满裁切 crops from its first frame instead of fitting until the stage recomposes. */
    @Test fun aRebuiltPlayerStartsInTheStagesScaling() {
        openVod()
        val pb = vm.playback
        val crop = C.VIDEO_SCALING_MODE_SCALE_TO_FIT_WITH_CROPPING
        pb.videoScaling = crop
        val original = checkNotNull(pb.player)
        assertEquals(crop, original.videoScalingMode)
        pb.handlePlayerError(PlaybackException("release timed out", null, PlaybackException.ERROR_CODE_TIMEOUT))
        ShadowLooper.idleMainLooper()
        val replacement = checkNotNull(pb.player)
        assertNotSame(original, replacement)
        assertEquals(crop, replacement.videoScalingMode)
    }

    @Test fun tvboxExpiredStreamReparsesOnceAndKeepsPlaybackPosition() {
        val request = PlayRequest(Mode.TVBOX, "quark-video", routeId = "line-1", episodeIndex = 2, episodeId = "ep-2")
        vm.play(request, live = false)
        waitFor { !vm.playback.switching && vm.playback.session?.id == "quark-video" }
        // A broken initial URL that fails before playback starts does not auto-reparse in a loop.
        val initialPlays = plays.size
        vm.playback.handlePlayerError(
            PlaybackException("initial bad container", null, PlaybackException.ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED),
        )
        ShadowLooper.idleMainLooper()
        assertEquals(initialPlays, plays.size)
        assertTrue(vm.playback.error.orEmpty().contains("ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED"))

        // Manual retry on TVBox re-resolves a fresh direct URL at the current position.
        val player = checkNotNull(vm.playback.player)
        player.seekTo(42_500L)
        vm.playback.togglePlayPause()
        waitFor { plays.size == initialPlays + 1 && !vm.playback.switching && vm.playback.session?.id == "quark-video" }
        assertNull(vm.playback.error)

        // Once the stream has actually started playing, a mid-playback 502 auto-reparses once.
        vm.playback.onFirstFrameRendered()
        checkNotNull(vm.playback.player).seekTo(42_500L)
        val beforeAuto = plays.size
        vm.playback.handlePlayerError(
            PlaybackException("bad upstream", null, PlaybackException.ERROR_CODE_IO_BAD_HTTP_STATUS),
        )
        waitFor { plays.size == beforeAuto + 1 || vm.playback.error != null }
        waitFor { !vm.playback.switching && vm.playback.session?.id == "quark-video" }
        assertTrue("plays=$plays error=${vm.playback.error} diagnostics=${vm.playback.diagnostics.report(RuntimeEnvironment.getApplication())}", plays.size == beforeAuto + 1)
        assertEquals(request, vm.playback.request)
        assertTrue(vm.playback.diagnostics.report(RuntimeEnvironment.getApplication()).contains("stream_recovery ERROR_CODE_IO_BAD_HTTP_STATUS @42500ms"))

        // If the refreshed stream also fails before starting, auto-recovery stops and surfaces the error.
        vm.playback.handlePlayerError(
            PlaybackException("empty container", null, PlaybackException.ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED),
        )
        ShadowLooper.idleMainLooper()
        assertEquals(beforeAuto + 1, plays.size)
        assertTrue("error=${vm.playback.error} switching=${vm.playback.switching} plays=$plays diagnostics=${vm.playback.diagnostics.report(RuntimeEnvironment.getApplication())}", vm.playback.error.orEmpty().contains("ERROR_CODE_PARSING_CONTAINER_UNSUPPORTED"))
    }

    @Test fun tvboxStreamCutOffAfterSeekReparsesAtThePositionAndStopsAfterTheBudget() {
        val request = PlayRequest(Mode.TVBOX, "quark-video", routeId = "line-1", episodeIndex = 2, episodeId = "ep-2")
        vm.play(request, live = false)
        waitFor { !vm.playback.switching && vm.playback.session?.id == "quark-video" }
        fun cutOff() = PlaybackException(
            "Source error",
            java.io.IOException(java.net.ProtocolException("unexpected end of stream")),
            PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED,
        )
        fun report() = vm.playback.diagnostics.report(RuntimeEnvironment.getApplication())

        // A connection failure with no cut-off stream under it is not a stream to resolve again.
        vm.playback.onFirstFrameRendered()
        val beforeDns = plays.size
        vm.playback.handlePlayerError(
            PlaybackException("dns", java.net.UnknownHostException("core"), PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED),
        )
        ShadowLooper.idleMainLooper()
        assertEquals(beforeDns, plays.size)
        assertEquals("播放失败：ERROR_CODE_IO_NETWORK_CONNECTION_FAILED", vm.playback.error)

        // Each cut-off after the stream played resolves the direct URL again where it stopped.
        repeat(PlaybackController.MAX_VOD_STREAM_RECOVERIES) { i ->
            vm.playback.onFirstFrameRendered()
            checkNotNull(vm.playback.player).seekTo(362_000L + i)
            val before = plays.size
            vm.playback.handlePlayerError(cutOff())
            waitFor { plays.size == before + 1 && !vm.playback.switching && vm.playback.session?.id == "quark-video" }
            assertNull(vm.playback.error)
            assertTrue(report().contains("stream_recovery ERROR_CODE_IO_NETWORK_CONNECTION_FAILED @${362_000L + i}ms"))
        }

        // Past the budget it stops and says how to retry, instead of resolving in a loop.
        vm.playback.onFirstFrameRendered()
        val exhausted = plays.size
        vm.playback.handlePlayerError(cutOff())
        ShadowLooper.idleMainLooper()
        assertEquals(exhausted, plays.size)
        assertEquals("播放中断：网络连接断开（ERROR_CODE_IO_NETWORK_CONNECTION_FAILED），按确认键重试", vm.playback.error)

        // The budget comes back once the window has passed.
        ShadowSystemClock.advanceBy(java.time.Duration.ofMillis(PlaybackController.VOD_STREAM_RECOVERY_WINDOW_MS))
        vm.playback.handlePlayerError(cutOff())
        waitFor { plays.size == exhausted + 1 && !vm.playback.switching }
        assertEquals(request, vm.playback.request)
    }

    @Test fun decoderFailureAfterRebuildStepsDownAndKeepsTheQualityForTheSource() {
        vm.play(PlayRequest(Mode.BILI, "BV1"), live = false)
        waitFor { vm.playback.session?.sessionId == "sid-BV1-80" }
        val pb = vm.playback
        val failure = PlaybackException("decoder", null, PlaybackException.ERROR_CODE_DECODER_INIT_FAILED)
        pb.handlePlayerError(failure)
        ShadowLooper.idleMainLooper()
        pb.handlePlayerError(failure)
        waitFor { pb.session?.sessionId == "sid-BV1-64" }
        assertNull(pb.error)
        assertEquals("当前画质无法解码，已切换至高清 720P", vm.toast?.message)
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue("quality_fallback ERROR_CODE_DECODER_INIT_FAILED" in report)
        vm.play(PlayRequest(Mode.BILI, "BV2"), live = false)
        waitFor { pb.session?.id == "BV2" }
        vm.play(PlayRequest(Mode.DOUYIN, "dy"), live = false)
        waitFor { pb.session?.id == "dy" }
        assertEquals(listOf("", "64", "64", ""), requestedQualities.toList())
    }

    @Test fun stepDownPicksTheFinestLowerResolutionInAnySourceOrder() {
        fun q(vararg labels: String, active: String) = labels.map { QualityOption(it, it, it == active) }
        val bili = q("超清 4K", "高清 1080P60", "高清 1080P", "高清 720P", "清晰 480P", active = "高清 1080P")
        assertEquals("高清 720P", lowerResolutionQuality(bili)?.id)
        assertEquals("高清 1080P60", lowerResolutionQuality(q("超清 4K", "高清 1080P60", active = "超清 4K"))?.id)
        assertEquals("normal_720_0", lowerResolutionQuality(q("智能", "normal_540_0", "normal_720_0", "adapt_1080_1", active = "adapt_1080_1"))?.id)
        assertNull(lowerResolutionQuality(q("智能", "normal_540_0", active = "智能")))
        assertNull(lowerResolutionQuality(q("高清 720P", "清晰 480P", active = "清晰 480P")))
        // Douyin's 智能 pick names no lines: the stream that failed tells them (#930).
        val douyin = q("智能", "1080P", "720P", "540P", active = "智能")
        assertEquals("720P", lowerResolutionQuality(douyin, playingLines = 1080)?.id)
        assertEquals("540P", lowerResolutionQuality(douyin, playingLines = 720)?.id)
        assertEquals("720P", lowerResolutionQuality(q("智能", "1080P", "720P", active = "1080P"), playingLines = 2160)?.id)
    }

    @Test fun douyinFeedBeyondEveryDecoderStepsDownAtOnceAndLaterCardsKeepTheQuality() {
        val cards = listOf("dy-1", "dy-2").map { MediaCard(Mode.DOUYIN, it) }
        vm.openCard(cards.first(), cards)
        waitFor { vm.playback.session?.sessionId == "sid-dy-1-智能" }
        val pb = vm.playback
        val player = checkNotNull(pb.player)
        // M8 tablet (MTK, API 24): no AVC decoder declares High@5.2 (#930).
        val format = Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).setCodecs("avc1.640032")
            .setWidth(1922).setHeight(1080).build()
        val failure = ExoPlaybackException.createForRenderer(
            IllegalStateException("configure 0x80001001"), "MediaCodecVideoRenderer", 0, format,
            C.FORMAT_EXCEEDS_CAPABILITIES, false, PlaybackException.ERROR_CODE_DECODER_INIT_FAILED,
        )
        pb.handlePlayerError(failure)
        waitFor { pb.session?.sessionId == "sid-dy-1-720P" }
        assertSame(player, pb.player)
        assertNull(pb.error)
        assertEquals("当前画质无法解码，已切换至720P", vm.toast?.message)
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue("quality_fallback ERROR_CODE_DECODER_INIT_FAILED" in report)
        assertFalse("codec_recovery" in report)
        vm.onKey(KeyInput(RemoteKey.DOWN))
        waitFor { pb.session?.id == "dy-2" }
        assertEquals("sid-dy-2-720P", pb.session?.sessionId)
    }

    /**
     * The Sony BRAVIA's (MT5891, Android 9) AVC decoder as #1030 reports it: 1920×1080 and 720×1280 play,
     * 1080×1920 does not. Its declared limits are not in the report; a 1280-line height cap models them.
     */
    private fun addSonyMtkAvcDecoder() {
        val format = MediaFormat.createVideoFormat(MimeTypes.VIDEO_H264, 64, 64).apply {
            setInteger("max-width", 1920)
            setInteger("max-height", 1280)
        }
        ShadowMediaCodecList.addCodec(
            MediaCodecInfoBuilder.newBuilder().setName("OMX.MTK.VIDEO.DECODER.AVC").setCapabilities(
                MediaCodecInfoBuilder.CodecCapabilitiesBuilder.newBuilder().setMediaFormat(format)
                    .setProfileLevels(arrayOf(CodecProfileLevel().apply { profile = CodecProfileLevel.AVCProfileHigh; level = CodecProfileLevel.AVCLevel42 }))
                    .setColorFormats(intArrayOf(android.media.MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible))
                    .build(),
            ).build(),
        )
    }

    private fun avc(width: Int, height: Int) =
        Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).setWidth(width).setHeight(height).build()

    /** What Media3's video renderer reports as it starts the MTK AVC decoder on [format]. */
    private fun decodeOnSonyAvc(format: Format) {
        val collector = checkNotNull(vm.playback.player).analyticsCollector
        collector.onVideoDecoderInitialized("OMX.MTK.VIDEO.DECODER.AVC", 0, 0)
        collector.onVideoInputFormatChanged(format, null)
        ShadowLooper.idleMainLooper()
    }

    @Test fun decoderSizeIsCheckedAsGivenNotTurnedOnItsSide() {
        addSonyMtkAvcDecoder()
        assertEquals(true, decoderTakesSize("OMX.MTK.VIDEO.DECODER.AVC", MimeTypes.VIDEO_H264, 1920, 1080))
        assertEquals(false, decoderTakesSize("OMX.MTK.VIDEO.DECODER.AVC", MimeTypes.VIDEO_H264, 1080, 1920))
        assertEquals(true, decoderTakesSize("OMX.MTK.VIDEO.DECODER.AVC", MimeTypes.VIDEO_H264, 720, 1280))
        assertNull(decoderTakesSize("OMX.unknown.decoder", MimeTypes.VIDEO_H264, 1080, 1920))
    }

    /** The player is rebuilt software-first on the same stream; Robolectric has no software decoder, so the MTK one answers again. */
    private fun awaitSoftwarePlayer(hardware: ExoPlayer?): ExoPlayer {
        waitFor { vm.playback.player != null && vm.playback.player !== hardware }
        return checkNotNull(vm.playback.player)
    }

    @Test fun douyinPortrait1080pBeyondTheDecodersHeightDecodesInSoftwareThenStepsDownTo720p() {
        addSonyMtkAvcDecoder()
        val cards = listOf("dy-1", "dy-2").map { MediaCard(Mode.DOUYIN, it) }
        vm.openCard(cards.first(), cards)
        waitFor { vm.playback.session?.sessionId == "sid-dy-1-智能" }
        val pb = vm.playback
        // 智能's HEVC fails on the MTK HEVC decoder; the step down lands on 1080P, served as AVC.
        val hevc = Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H265).setWidth(1440).setHeight(2560).build()
        pb.handlePlayerError(
            ExoPlaybackException.createForRenderer(
                IllegalStateException(), "MediaCodecVideoRenderer", 0, hevc,
                C.FORMAT_EXCEEDS_CAPABILITIES, false, PlaybackException.ERROR_CODE_DECODING_FAILED,
            ),
        )
        waitFor { pb.session?.sessionId == "sid-dy-1-1080P" }
        // Landscape 1080P is within the decoder: it plays on.
        decodeOnSonyAvc(avc(1920, 1080))
        assertEquals("sid-dy-1-1080P", pb.session?.sessionId)
        // Portrait 1080×1920 is not, though Media3 accepts it turned on its side: software decoding keeps 1080P.
        val hardware = pb.player
        decodeOnSonyAvc(avc(1080, 1920))
        awaitSoftwarePlayer(hardware)
        assertEquals("sid-dy-1-1080P", pb.session?.sessionId)
        // No software decoder takes it either: only then 720P.
        decodeOnSonyAvc(avc(1080, 1920))
        waitFor { pb.session?.sessionId == "sid-dy-1-720P" }
        assertEquals("当前画质无法解码，已切换至720P", vm.toast?.message)
        decodeOnSonyAvc(avc(720, 1280))
        assertEquals("sid-dy-1-720P", pb.session?.sessionId)
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue("decoder_size_unsupported OMX.MTK.VIDEO.DECODER.AVC 1080×1920" in report)
        assertTrue(report, "decoder_software_fallback OMX.MTK.VIDEO.DECODER.AVC 1080×1920" in report)
        assertTrue(report, "quality_fallback SOFTWARE_DECODER_UNAVAILABLE" in report)
        // Later videos start at the quality the decoder takes.
        vm.onKey(KeyInput(RemoteKey.DOWN))
        waitFor { pb.session?.id == "dy-2" }
        assertEquals("sid-dy-2-720P", pb.session?.sessionId)
    }

    @Test fun douyinSmartPickBeyondTheDecodersHeightDecodesInSoftwareThenStepsDownTo720p() {
        addSonyMtkAvcDecoder()
        vm.play(PlayRequest(Mode.DOUYIN, "dy-1"), live = false)
        waitFor { vm.playback.session?.sessionId == "sid-dy-1-智能" }
        val hardware = vm.playback.player
        decodeOnSonyAvc(avc(1080, 1920))
        awaitSoftwarePlayer(hardware)
        assertEquals("sid-dy-1-智能", vm.playback.session?.sessionId)
        decodeOnSonyAvc(avc(1080, 1920))
        waitFor { vm.playback.session?.sessionId == "sid-dy-1-720P" }
    }

    /**
     * An old MediaTek TV decoder as the 0.4.4 reports show it: media_codecs.xml declares 1920×1920,
     * so isSizeSupported(1080, 1920) says yes, and the picture still splits in two (#1030).
     */
    private fun addVideoDecoder(
        name: String,
        mime: String = MimeTypes.VIDEO_H264,
        maxWidth: Int = 1920,
        maxHeight: Int = 1920,
        profileLevel: CodecProfileLevel = CodecProfileLevel().apply { profile = CodecProfileLevel.AVCProfileHigh; level = CodecProfileLevel.AVCLevel42 },
    ) {
        val format = MediaFormat.createVideoFormat(mime, 64, 64).apply {
            setInteger("max-width", maxWidth)
            setInteger("max-height", maxHeight)
        }
        ShadowMediaCodecList.addCodec(
            MediaCodecInfoBuilder.newBuilder().setName(name).setCapabilities(
                MediaCodecInfoBuilder.CodecCapabilitiesBuilder.newBuilder().setMediaFormat(format)
                    .setProfileLevels(arrayOf(profileLevel))
                    .setColorFormats(intArrayOf(android.media.MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible))
                    .build(),
            ).build(),
        )
    }

    private fun decodeOn(decoder: String, format: Format) {
        val collector = checkNotNull(vm.playback.player).analyticsCollector
        collector.onVideoDecoderInitialized(decoder, 0, 0)
        collector.onVideoInputFormatChanged(format, null)
        ShadowLooper.idleMainLooper()
    }

    @Test fun mtkTvDecoderSayingYesToPortrait1080pStillCountsAsSplitting() {
        addVideoDecoder("OMX.MTK.VIDEO.DECODER.AVC")
        assertEquals(true, decoderTakesSize("OMX.MTK.VIDEO.DECODER.AVC", MimeTypes.VIDEO_H264, 1080, 1920))
        val mtk = "OMX.MTK.VIDEO.DECODER.AVC"
        assertTrue(mtkTvPortraitStrideDefect(mtk, 1080, 1920, isTv = true))
        assertTrue(mtkTvPortraitStrideDefect(mtk, 1080, 1440, isTv = true))
        // The HEVC decoder plays portrait 4K whole on the reporter's set: only AVC splits.
        assertFalse("MTK HEVC", mtkTvPortraitStrideDefect("OMX.MTK.VIDEO.DECODER.HEVC", 1440, 2560, isTv = true))
        assertFalse("MTK HEVC 4K", mtkTvPortraitStrideDefect("OMX.MTK.VIDEO.DECODER.HEVC", 2160, 3840, isTv = true))
        assertFalse("landscape 1080P", mtkTvPortraitStrideDefect(mtk, 1920, 1080, isTv = true))
        assertFalse("portrait 720P", mtkTvPortraitStrideDefect(mtk, 720, 1280, isTv = true))
        assertFalse("a phone", mtkTvPortraitStrideDefect(mtk, 1080, 1920, isTv = false))
        assertFalse("Codec2 MTK", mtkTvPortraitStrideDefect("c2.mtk.avc.decoder", 1080, 1920, isTv = true))
        assertFalse("another vendor", mtkTvPortraitStrideDefect("OMX.amlogic.avc.decoder.awesome", 1080, 1920, isTv = true))
    }

    @Test fun portrait1080pOnALyingMtkTvDecoderStepsDownTo720pOnlyWhenSoftwareCannotAndSaysWhy() {
        addVideoDecoder("OMX.MTK.VIDEO.DECODER.AVC")
        val cards = listOf("dy-1", "dy-2").map { MediaCard(Mode.DOUYIN, it) }
        vm.openCard(cards.first(), cards)
        val pb = vm.playback
        waitFor { pb.session?.sessionId == "sid-dy-1-智能" }
        val hardware = pb.player
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1080, 1920))
        awaitSoftwarePlayer(hardware)
        assertEquals("sid-dy-1-智能", pb.session?.sessionId)
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1080, 1920))
        waitFor { pb.session?.sessionId == "sid-dy-1-720P" }
        assertEquals("当前画质无法解码，已切换至720P", vm.toast?.message)
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue(report, "decoder_size_unsupported OMX.MTK.VIDEO.DECODER.AVC 1080×1920 (mtk_tv_portrait_stride isSizeSupported=true)" in report)
        assertTrue(report, "decoder_software_fallback OMX.MTK.VIDEO.DECODER.AVC 1080×1920" in report)
        assertTrue(report, "software_decode_failed SOFTWARE_DECODER_UNAVAILABLE" in report)
        assertTrue(report, "quality_fallback SOFTWARE_DECODER_UNAVAILABLE" in report)
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(720, 1280))
        assertEquals("sid-dy-1-720P", pb.session?.sessionId)
        // The TV short feed's next video starts at 720P too.
        vm.onKey(KeyInput(RemoteKey.DOWN))
        waitFor { pb.session?.id == "dy-2" }
        assertEquals("sid-dy-2-720P", pb.session?.sessionId)
    }

    @Test fun portrait3by4AtFull1080WidthOnAMtkTvDecoderDecodesInSoftwareThenStepsDown() {
        addVideoDecoder("OMX.MTK.VIDEO.DECODER.AVC")
        vm.play(PlayRequest(Mode.DOUYIN, "dy-1", quality = "1080P"), live = false)
        waitFor { vm.playback.session?.sessionId == "sid-dy-1-1080P" }
        val hardware = vm.playback.player
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1080, 1440))
        awaitSoftwarePlayer(hardware)
        assertEquals("sid-dy-1-1080P", vm.playback.session?.sessionId)
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1080, 1440))
        waitFor { vm.playback.session?.sessionId == "sid-dy-1-720P" }
    }

    @Test fun mtkHevcPortrait4kPlaysOnWithoutSteppingDownOrSoftware() {
        val hevcMain51 = CodecProfileLevel().apply { profile = CodecProfileLevel.HEVCProfileMain; level = CodecProfileLevel.HEVCMainTierLevel51 }
        addVideoDecoder("OMX.MTK.VIDEO.DECODER.HEVC", MimeTypes.VIDEO_H265, maxWidth = 4096, maxHeight = 4096, profileLevel = hevcMain51)
        assertEquals(true, decoderTakesSize("OMX.MTK.VIDEO.DECODER.HEVC", MimeTypes.VIDEO_H265, 2160, 3840))
        vm.play(PlayRequest(Mode.DOUYIN, "dy-1"), live = false)
        val pb = vm.playback
        waitFor { pb.session?.sessionId == "sid-dy-1-智能" }
        val player = pb.player
        decodeOn("OMX.MTK.VIDEO.DECODER.HEVC", Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H265).setWidth(2160).setHeight(3840).build())
        ShadowLooper.idleMainLooper()
        assertEquals("sid-dy-1-智能", pb.session?.sessionId)
        assertSame("no software rebuild", player, pb.player)
        assertFalse(with(pb) { pb.session.decodesInSoftware })
        assertEquals(listOf(""), requestedQualities.toList())
        assertFalse("decoder_size_unsupported" in pb.diagnostics.report(RuntimeEnvironment.getApplication()))
    }

    @Test fun mtkAvcPortrait1080pKeeps1080pAndDecodesInSoftware() {
        addVideoDecoder("OMX.MTK.VIDEO.DECODER.AVC")
        vm.play(PlayRequest(Mode.DOUYIN, "dy-1", quality = "1080P"), live = false)
        val pb = vm.playback
        waitFor { pb.session?.sessionId == "sid-dy-1-1080P" }
        val hardware = pb.player
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1080, 1920))
        awaitSoftwarePlayer(hardware)
        assertEquals("no step down", "sid-dy-1-1080P", pb.session?.sessionId)
        assertTrue(with(pb) { pb.session.decodesInSoftware })
        assertNull("no 720P toast", vm.toast)
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue(report, "decoder_software_fallback OMX.MTK.VIDEO.DECODER.AVC 1080×1920" in report)
        assertFalse(report, "quality_fallback" in report)
        // The software decoder takes the frames whole: nothing more happens.
        decodeOn("OMX.google.h264.decoder", avc(1080, 1920))
        assertEquals("sid-dy-1-1080P", pb.session?.sessionId)
        assertEquals("1080P is never left", listOf("1080P"), requestedQualities.toList())
    }

    @Test fun softwareDecodingThatFailsStepsDownTo720pBackOnHardware() {
        addVideoDecoder("OMX.MTK.VIDEO.DECODER.AVC")
        vm.play(PlayRequest(Mode.DOUYIN, "dy-1", quality = "1080P"), live = false)
        val pb = vm.playback
        waitFor { pb.session?.sessionId == "sid-dy-1-1080P" }
        val hardware = pb.player
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1080, 1920))
        val software = awaitSoftwarePlayer(hardware)
        pb.handlePlayerError(
            ExoPlaybackException.createForRenderer(
                IllegalStateException(), "MediaCodecVideoRenderer", 0, avc(1080, 1920),
                C.FORMAT_HANDLED, false, PlaybackException.ERROR_CODE_DECODING_FAILED,
            ),
        )
        waitFor { pb.session?.sessionId == "sid-dy-1-720P" }
        assertEquals("当前画质无法解码，已切换至720P", vm.toast?.message)
        // 720P goes back to the hardware decoder, which draws it whole.
        waitFor { pb.player != null && pb.player !== software }
        assertFalse(with(pb) { pb.session.decodesInSoftware })
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue(report, "software_decode_failed ERROR_CODE_DECODING_FAILED" in report)
        assertTrue(report, "quality_fallback ERROR_CODE_DECODING_FAILED" in report)
        assertFalse("no rebuild on software first", "codec_recovery" in report)
    }

    @Test fun softwareDecodeLagNeedsMostFramesDroppedOverAWindowAndSaysSoOnce() {
        val lag = SoftwareDecodeLag()
        val w = SoftwareDecodeLag.WINDOW_MS
        assertNull(lag.observe(0, 0, 0))
        // A busy window: 40 dropped against 140 shown.
        assertNull(lag.observe(w, 140, 40))
        assertNull("not before the window ends", lag.observe(w + 1_000, 160, 80))
        // A slide show: 100 dropped against 40 shown.
        assertEquals(100 to 40, lag.observe(2 * w, 180, 140))
        assertNull("once", lag.observe(3 * w, 200, 300))
        // A new player starts over.
        lag.reset()
        assertNull(lag.observe(0, 0, 0))
        assertNull("too few to count", lag.observe(w, 5, 20))
    }

    @Test fun landscape1080pOnMtkAndPortrait1080pOnOtherDecodersPlayOn() {
        addVideoDecoder("OMX.MTK.VIDEO.DECODER.AVC")
        addVideoDecoder("OMX.qcom.video.decoder.avc")
        vm.play(PlayRequest(Mode.DOUYIN, "dy-1", quality = "1080P"), live = false)
        val pb = vm.playback
        waitFor { pb.session?.sessionId == "sid-dy-1-1080P" }
        val player = pb.player
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1920, 1080))
        decodeOn("OMX.qcom.video.decoder.avc", avc(1080, 1920))
        ShadowLooper.idleMainLooper()
        assertEquals("sid-dy-1-1080P", pb.session?.sessionId)
        assertSame(player, pb.player)
        assertEquals(listOf("1080P"), requestedQualities.toList())
        assertFalse("decoder_size_unsupported" in pb.diagnostics.report(RuntimeEnvironment.getApplication()))
    }

    /**
     * The rk3128 box's `OMX.rk.video_decoder.avc` (#1150) declares only landscape sizes, so
     * isSizeSupported(720, 1280) says no, yet it decodes portrait 720P and 1080P whole, as 0.4.3 did.
     */
    @Test fun portraitOnADecoderDeclaringOnlyLandscapeSizesPlaysOnInHardware() {
        val rk = "OMX.rk.video_decoder.avc"
        addVideoDecoder(rk, maxWidth = 1920, maxHeight = 1080)
        assertEquals(false, decoderTakesSize(rk, MimeTypes.VIDEO_H264, 720, 1280))
        assertEquals(false, decoderTakesSize(rk, MimeTypes.VIDEO_H264, 1080, 1920))
        vm.play(PlayRequest(Mode.DOUYIN, "dy-1", quality = "1080P"), live = false)
        val pb = vm.playback
        waitFor { pb.session?.sessionId == "sid-dy-1-1080P" }
        val player = pb.player
        for (format in listOf(avc(1080, 1920), avc(720, 1280), avc(480, 852))) decodeOn(rk, format)
        ShadowLooper.idleMainLooper()
        assertEquals("sid-dy-1-1080P", pb.session?.sessionId)
        assertSame("no software rebuild", player, pb.player)
        assertEquals(listOf("1080P"), requestedQualities.toList())
        assertFalse("decoder_size_unsupported" in pb.diagnostics.report(RuntimeEnvironment.getApplication()))
    }

    @Test fun portraitBeyondADecoderOnEitherSideStillDecodesInSoftware() {
        val rk = "OMX.rk.video_decoder.avc"
        addVideoDecoder(rk, maxWidth = 1280, maxHeight = 720)
        vm.play(PlayRequest(Mode.DOUYIN, "dy1080-1"), live = false)
        val pb = vm.playback
        waitFor { pb.session?.sessionId == "sid-dy1080-1-智能" }
        val hardware = checkNotNull(pb.player)
        decodeOn(rk, avc(1080, 1920))
        waitFor { pb.player != null && pb.player !== hardware }
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue(report, "decoder_size_unsupported $rk 1080×1920 (isSizeSupported=false)" in report)
    }

    @Test fun portrait1080pWithNoLowerQualityFallsBackToSoftwareDecodingOnce() {
        addVideoDecoder("OMX.MTK.VIDEO.DECODER.AVC")
        vm.play(PlayRequest(Mode.DOUYIN, "dy1080-1"), live = false)
        val pb = vm.playback
        waitFor { pb.session?.sessionId == "sid-dy1080-1-智能" }
        val hardware = checkNotNull(pb.player)
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1080, 1920))
        waitFor { pb.player != null && pb.player !== hardware }
        val software = pb.player
        val report = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue(report, "decoder_software_fallback OMX.MTK.VIDEO.DECODER.AVC 1080×1920" in report)
        // The same stream plays on: no step down, no second /api/v1/play.
        assertEquals("sid-dy1080-1-智能", pb.session?.sessionId)
        assertEquals(listOf("dy1080-1"), plays.toList())
        // A device without a software decoder for it reports the MTK decoder again: nothing loops.
        decodeOn("OMX.MTK.VIDEO.DECODER.AVC", avc(1080, 1920))
        ShadowLooper.idleMainLooper()
        assertSame(software, pb.player)
        assertEquals(listOf("dy1080-1"), plays.toList())
    }

    @Test fun softwareFirstSelectorPutsSoftwareVideoDecodersAheadOfHardware() {
        val caps = android.media.MediaCodecInfo.CodecCapabilities()
        fun codec(name: String, mime: String, software: Boolean) =
            androidx.media3.exoplayer.mediacodec.MediaCodecInfo.newInstance(name, mime, mime, caps, !software, software, !software, false, false)
        val video = listOf(codec("OMX.MTK.VIDEO.DECODER.AVC", MimeTypes.VIDEO_H264, false), codec("OMX.google.h264.decoder", MimeTypes.VIDEO_H264, true))
        val audio = listOf(codec("OMX.MTK.AUDIO.DECODER.AAC", MimeTypes.AUDIO_AAC, false), codec("OMX.google.aac.decoder", MimeTypes.AUDIO_AAC, true))
        val selector = softwareFirstVideoCodecSelector { mime, _, _ -> if (MimeTypes.isVideo(mime)) video else audio }
        assertEquals(listOf("OMX.google.h264.decoder", "OMX.MTK.VIDEO.DECODER.AVC"), selector.getDecoderInfos(MimeTypes.VIDEO_H264, false, false).map { it.name })
        assertEquals(listOf("OMX.MTK.AUDIO.DECODER.AAC", "OMX.google.aac.decoder"), selector.getDecoderInfos(MimeTypes.AUDIO_AAC, false, false).map { it.name })
    }

    @Test fun rebuildTakesTheSurfaceOffTheOldPlayerBeforeReleasingIt() {
        openVod()
        val pb = vm.playback
        val original = checkNotNull(pb.player)
        original.setVideoSurface(Surface(SurfaceTexture(0)))
        assertEquals(Size.UNKNOWN, original.surfaceSize)
        pb.handlePlayerError(PlaybackException("decoder", null, PlaybackException.ERROR_CODE_DECODING_FAILED))
        ShadowLooper.idleMainLooper()
        assertNotSame(original, pb.player)
        assertEquals(Size.ZERO, original.surfaceSize)
    }

    @Test fun playOnAFailedStreamRebuildsAndPlaysFromWhereItStopped() {
        openVod()
        val pb = vm.playback
        val failure = PlaybackException("decoder", null, PlaybackException.ERROR_CODE_DECODING_FAILED)
        pb.handlePlayerError(failure)
        ShadowLooper.idleMainLooper()
        val failed = checkNotNull(pb.player)
        failed.seekTo(45_000L)
        failed.pause()
        pb.handlePlayerError(failure)
        assertTrue(pb.error != null)
        pb.togglePlayPause()
        ShadowLooper.idleMainLooper()
        val retried = checkNotNull(pb.player)
        assertNotSame(failed, retried)
        assertNull(pb.error)
        assertTrue(retried.playWhenReady)
        assertEquals(45_000L, retried.currentPosition)
        assertTrue("manual_retry @45000ms" in pb.diagnostics.report(RuntimeEnvironment.getApplication()))
        // A next episode that failed to resolve is not replayed from the stopped player.
        pb.prepareSwitch()
        pb.failSwitch("播放失败：没有可用的视频流")
        pb.togglePlayPause()
        ShadowLooper.idleMainLooper()
        assertSame(retried, pb.player)
        assertEquals("播放失败：没有可用的视频流", pb.error)
    }

    @Test fun bufferingStallNeedsDataAheadWhilePlayingForEightSeconds() {
        val network = VodStallTracker()
        repeat(30) { assertFalse(network.observe(it * 1000L, true, 4_000L)) }
        val decoder = VodStallTracker()
        repeat(8) { assertFalse(decoder.observe(it * 1000L, true, 33_576L)) }
        assertFalse(decoder.observe(8_000L, false, 33_576L))
        repeat(8) { assertFalse(decoder.observe(9_000L + it * 1000L, true, 33_576L)) }
        assertTrue(decoder.observe(17_000L, true, 33_576L))
    }

    @Test fun decoderNamesSurviveTheNextItemAndResetWithANewPlayer() {
        openVod()
        val pb = vm.playback
        val event = AnalyticsListener.EventTime(0, Timeline.EMPTY, 0, null, 0, Timeline.EMPTY, 0, null, 0, 0)
        pb.diagnostics.onVideoDecoderInitialized(event, "OMX.hisi.video.decoder.hevc", 0, 0)
        val next = checkNotNull(pb.session).copy(sessionId = "next-episode", id = "item-43")
        pb.prepareSwitch()
        pb.open(next, PlayRequest(next.source, next.id))
        ShadowLooper.idleMainLooper()
        fun report() = pb.diagnostics.report(RuntimeEnvironment.getApplication())
        assertTrue("item-43" in report() && "OMX.hisi.video.decoder.hevc" in report())
        pb.suspend()
        pb.resume()
        assertFalse("OMX.hisi.video.decoder.hevc" in report())
    }

    @Test fun playerErrorsKeepTheCodeAndReportNestedCausesOnOneLine() {
        val pb = vm.playback
        val code = PlaybackException.ERROR_CODE_FAILED_RUNTIME_CHECK
        val prefix = "ERROR_CODE_FAILED_RUNTIME_CHECK (1004)"
        pb.handlePlayerError(PlaybackException("runtime", null, code))
        val cause = IllegalStateException("audio\r\n  sink", IllegalArgumentException("src == this"))
        pb.handlePlayerError(PlaybackException("runtime", cause, code))
        val records = pb.diagnostics.report(RuntimeEnvironment.getApplication()).lines().takeLast(2)
        assertEquals(listOf(prefix, "$prefix: IllegalStateException: audio sink <- IllegalArgumentException: src == this"),
            records.map { it.substringAfter("  ") })
    }

    @Test fun causeSummaryStopsAtCyclesAndThreeLevelsAndRedactsLongMessages() {
        val a = IllegalStateException("https://example.org/video Cookie: hidden")
        val b = IllegalArgumentException()
        a.initCause(b)
        b.initCause(a)
        val pb = vm.playback
        val code = PlaybackException.ERROR_CODE_FAILED_RUNTIME_CHECK
        pb.handlePlayerError(PlaybackException(null, a, code))
        val deep = RuntimeException("x".repeat(500), RuntimeException("second", RuntimeException("third", RuntimeException("fourth"))))
        pb.handlePlayerError(PlaybackException(null, deep, code))
        val (cycle, chain) = pb.diagnostics.report(RuntimeEnvironment.getApplication()).lines().takeLast(2)
        assertTrue(cycle.endsWith("(1004): IllegalStateException: [链接已隐藏] [已隐藏] <- IllegalArgumentException"))
        assertTrue(chain.length < 400)
        assertTrue(chain.endsWith(" <- RuntimeException: second <- RuntimeException: third"))
    }

    @Test fun freezeNeedsContinuousPlaybackWithNoRenderedFrames() {
        val tracker = VodFreezeTracker()
        repeat(12) { assertFalse(tracker.observe(it * 1000L, it * 1000L, it)) }
        repeat(12) { assertFalse(tracker.observe(12_000L + it * 1000L, 12_000L, null)) }
        repeat(8) { assertFalse(tracker.observe(24_000L + it * 1000L, 12_000L + it * 1000L, 12)) }
        assertTrue(tracker.observe(32_000L, 20_000L, 12))
    }

    @Test fun diagnosticsRetainLastPlaybackAndOnlyTenEvents() {
        openVod()
        val diagnostics = vm.playback.diagnostics
        val event = AnalyticsListener.EventTime(0, Timeline.EMPTY, 0, null, 0, Timeline.EMPTY, 0, null, 0, 0)
        diagnostics.onVideoDecoderInitialized(event, "video-codec", 0, 0)
        diagnostics.onAudioDecoderInitialized(event, "audio-codec", 0, 0)
        diagnostics.onVideoSizeChanged(event, VideoSize(1920, 1080, 1.25f))
        diagnostics.onDroppedVideoFrames(event, 3, 100)
        diagnostics.onDroppedVideoFrames(event, 4, 200)
        diagnostics.sample(checkNotNull(vm.playback.player))
        repeat(11) { diagnostics.record("error-$it") }
        vm.playback.close()
        val text = diagnostics.report(RuntimeEnvironment.getApplication())
        listOf(BuildConfig.VERSION_NAME, Build.MODEL, "SDK=${Build.VERSION.SDK_INT}", "item-42", "1080P", "mp4",
            "video-codec", "audio-codec", "1920×1080", "pixelWidthHeightRatio=1.25", "累计掉帧  7", " ms", "error-10",
        ).forEach { assertTrue(it, it in text) }
        assertEquals(10, text.lines().count { "error-" in it })
        assertFalse("error-0" in text || "private-session" in text || "/video" in text)
    }

    private fun openDiagnosticsRow() {
        // Scrolling the lazy list removes the header used to identify it.
        val list = compose.onNode(
            hasScrollToNodeAction() and (hasAnyDescendant(hasText("启动与播放")) or hasAnyDescendant(hasText("外观与体验"))),
        )
        val id = list.fetchSemanticsNode().id
        compose.onNode(SemanticsMatcher("通用设置列表") { it.id == id }).performScrollToNode(hasText("诊断信息"))
        compose.onNodeWithText("诊断信息").performClick()
    }

    @Config(qualifiers = "w360dp-h720dp-port-xhdpi")
    @Test fun touchSettingsDiagnostics() {
        openVod()
        vm.playback.close()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle { vm.showPage(Page.SETTINGS) }
        openDiagnosticsRow()
        compose.onNodeWithText("item-42", substring = true).assertExists()
        compose.onNodeWithText("复制诊断信息").performClick()
        assertEquals("已复制诊断信息", ShadowToast.getTextOfLatestToast())
        compose.onNodeWithText("一键反馈").assertExists()
        compose.onNodeWithText("关闭").performClick()
    }

    @Test fun tvDiagnosticsUploadsSnapshotAndShowsLanQrExport() {
        mockRemoteWebUrl = "http://192.168.1.42:43210/remote?k=secret-key"
        vm.playback.diagnostics.record("codec_error_test")
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        compose.onNodeWithText("设置").performClick()
        openDiagnosticsRow()
        waitFor { uploadedDiagnostics.isNotEmpty() && vm.remoteWebUrl == mockRemoteWebUrl }
        compose.onNodeWithText("手机扫码导出").assertExists()
        compose.onNodeWithText("http://192.168.1.42:43210/remote/diagnostics?k=secret-key").assertExists()
        val snap = uploadedDiagnostics.last()
        assertEquals("Android TV", snap.platform)
        assertEquals(androidBugVersion(BuildConfig.VERSION_NAME), snap.version)
        assertTrue("codec_error_test" in snap.report)
        compose.onNodeWithText("关闭").performClick()
    }

    @Test fun androidDiagnosticsQrUrlAndFeedbackIssueUrlHelpers() {
        assertEquals(
            "http://192.168.1.20:38888/remote/diagnostics?k=abc123",
            diagnosticsRemoteUrl("http://192.168.1.20:38888/remote?k=abc123"),
        )
        assertEquals("", diagnosticsRemoteUrl("http://127.0.0.1:38888/remote?k=abc123"))
        assertEquals("", diagnosticsRemoteUrl(""))
        assertEquals("0.3.12", androidBugVersion("0.3.12-tv-api22"))
        assertEquals("红果短剧（MyHongguo）", androidBugModeLabel(Mode.HONGGUO))

        val longReport = "MyDouyin 0.3.12-tv\nAndroid 9 SDK=28\n" +
            "line-padding-content\n".repeat(300) +
            "FINAL_EXO_ERROR_1004"
        val issueUrl = buildAndroidFeedbackIssueUrl(
            versionName = "0.3.12-tv",
            isTv = false,
            osDetail = "Xiaomi 14，Android 15",
            mode = Mode.BILI,
            report = longReport,
        )
        assertTrue(issueUrl.startsWith("https://github.com/margbug01/MyDouyin/issues/new?"))
        assertTrue(issueUrl.length < 5000)
        val parsed = android.net.Uri.parse(issueUrl)
        assertEquals("bug.yml", parsed.getQueryParameter("template"))
        assertEquals("0.3.12", parsed.getQueryParameter("version"))
        assertEquals("Android（手机 / 平板）", parsed.getQueryParameter("platform"))
        assertEquals("哔哩哔哩（MyBili）", parsed.getQueryParameter("mode"))
        val diagParam = parsed.getQueryParameter("diagnostics").orEmpty()
        assertTrue("MyDouyin 0.3.12-tv" in diagParam)
        assertTrue("FINAL_EXO_ERROR_1004" in diagParam)
    }

    @Test fun tvSettingsOpenScrollRefreshCopyAndCloseDiagnostics() {
        repeat(10) { vm.playback.diagnostics.record("error-$it") }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        compose.onNodeWithText("设置").performClick()
        openDiagnosticsRow()
        val copy = compose.onNodeWithText("复制诊断信息")
        copy.performKeyInput { pressKey(Key.DirectionUp) }
        val body = compose.onNodeWithText("SDK=", substring = true)
        body.performKeyInput { pressKey(Key.DirectionDown) }
        compose.waitForIdle()
        assertTrue(body.fetchSemanticsNode().config[SemanticsProperties.VerticalScrollAxisRange].value() > 0f)
        vm.playback.diagnostics.record("fresh-error")
        compose.onNodeWithText("刷新").performClick()
        copy.performClick()
        val clipboard = RuntimeEnvironment.getApplication().getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val copied = clipboard.primaryClip!!.getItemAt(0).text.toString()
        assertTrue("fresh-error" in copied)
        assertEquals(body.fetchSemanticsNode().config[SemanticsProperties.Text].single().text, copied)
        assertEquals("已复制诊断信息", ShadowToast.getTextOfLatestToast())
        compose.onNodeWithText("关闭").performClick()
        copy.assertDoesNotExist()
    }
}
