package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.idleMain
import dev.margbug.mydouyin.tv.ui.runMain
import android.os.Build
import android.view.SurfaceView
import android.view.TextureView
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocused
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.core.view.allViews
import androidx.media3.common.MimeTypes
import androidx.media3.common.VideoSize
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.mediacodec.MediaCodecInfo
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.SettingsPane
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowBuild
import org.robolectric.shadows.ShadowLooper
import org.robolectric.shadows.ShadowSurfaceView

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [26], qualifiers = "w960dp-h540dp-land-mdpi")
class TvVideoScaleAndApi23SurfaceTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private val portrait = PlaySession(
        sessionId = "portrait", source = Mode.DOUYIN, id = "video", streamUrl = "",
        isVertical = true, aspectRatio = 9f / 16f,
    )

    private fun controller() = PlaybackController(compose.activity, TestScope(), { null }, { TvSettings() }, {})

    @Test
    fun changingQualityKeepsPortraitAspectEvenWithBogusDecoderSar() {
        val pb = controller()
        pb.applyOpenedState(portrait, PlayRequest(portrait.source, portrait.id))
        val sizes = listOf(
            VideoSize(720, 1280), VideoSize(1080, 1920), VideoSize(1440, 2560),
            VideoSize(2160, 3840), VideoSize(1080, 1920, 1.7778f),
        )
        for (size in sizes) {
            pb.onVideoSize(size)
            assertEquals(0.5625f, pb.videoAspect, 0.0001f)
        }
    }

    @Test
    fun textureIsOnlyNeededBeforeNougat() {
        assertTrue(shouldUseTextureViewForTv(22))
        assertTrue(shouldUseTextureViewForTv(23))
        assertFalse(shouldUseTextureViewForTv(24))
    }

    @Test
    @Config(sdk = [Config.OLDEST_SDK, 26])
    fun amlogicSwitchesOutputOnlyForLegacyHongguoHevc() {
        ShadowBuild.setHardware("amlogic")
        val pb = controller()
        val drama = MockWebServer().use { server ->
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody("""
                {"sessionId":"ep1","source":"hongguo","id":"series","streamUrl":"","videoCodec":"bytevc1"}
            """))
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
            val session = runBlocking { client.play(PlayRequest(Mode.HONGGUO, "series")) }
            val sent = CoreJson.decodeFromString(PlayRequest.serializer(), server.takeRequest().body.readUtf8())
            assertEquals(Build.VERSION.SDK_INT <= 23, sent.extra["legacyHevc"].toString() == "true")
            session
        }
        compose.setContent { PlayerSurface(pb, Modifier.size(320.dp, 180.dp)) }
        fun show(s: PlaySession) = compose.runMain {
            pb.applyOpenedState(s, PlayRequest(s.source, s.id))
        }
        fun output() = compose.runMain {
            compose.activity.window.decorView.allViews.single { it is SurfaceView || it is TextureView }
        }
        show(portrait)
        val previous = output()
        show(drama)
        assertTrue(output() is SurfaceView)
        show(drama.copy(videoCodec = "avc1"))
        if (Build.VERSION.SDK_INT <= 23) {
            assertFalse(previous.isAttachedToWindow)
            assertTrue(output() is TextureView)
        } else {
            assertTrue(output() === previous)
        }
    }

    @Test
    @Config(sdk = [Config.OLDEST_SDK, 26])
    fun hisiliconAsksForLegacyHevcAndKeepsItsTextureOutput() {
        ShadowBuild.setHardware("hi3751")
        val drama = MockWebServer().use { server ->
            server.enqueue(MockResponse().addHeader("Connection", "close").setBody("""
                {"sessionId":"ep1","source":"hongguo","id":"series","streamUrl":"","videoCodec":"bytevc1"}
            """))
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
            val session = runBlocking { client.play(PlayRequest(Mode.HONGGUO, "series")) }
            val sent = CoreJson.decodeFromString(PlayRequest.serializer(), server.takeRequest().body.readUtf8())
            assertEquals(Build.VERSION.SDK_INT <= 23, sent.extra["legacyHevc"].toString() == "true")
            session
        }
        val pb = controller()
        compose.setContent { PlayerSurface(pb, Modifier.size(320.dp, 180.dp)) }
        compose.runMain { pb.applyOpenedState(drama, PlayRequest(drama.source, drama.id)) }
        val output = compose.runMain {
            compose.activity.window.decorView.allViews.single { it is SurfaceView || it is TextureView }
        }
        assertEquals(Build.VERSION.SDK_INT <= 23, output is TextureView)
    }

    @Test
    fun alternativeHevcDecoderComesFirstAndSoleDecoderRemainsAvailable() {
        val mime = MimeTypes.VIDEO_H265
        fun decoder(name: String) = MediaCodecInfo.newInstance(name, mime, mime, null, false, false, false, false, false)
        val amlogic = decoder("OMX.amlogic.hevc.decoder.awesome")
        val software = decoder("OMX.google.hevc.decoder")
        val available = mutableListOf(amlogic)
        val selector = amlogicCodecSelector { _, _, _ -> available }
        assertEquals(listOf(amlogic), selector.getDecoderInfos(mime, false, false))
        available += software
        assertEquals(listOf(software, amlogic), selector.getDecoderInfos(mime, false, false))
    }

    @Test
    fun pixelAspectNeedsBothPortraitSignalsBeforeRejectingWidePixels() {
        assertNull(resolveMeasuredVideoAspect(VideoSize(0, 1080), portrait))
        assertNull(resolveMeasuredVideoAspect(VideoSize(720, 0), portrait))
        for (sar in listOf(0f, -1f, Float.NaN, Float.POSITIVE_INFINITY)) {
            assertEquals(0.5625f, resolveMeasuredVideoAspect(VideoSize(1080, 1920, sar), portrait))
        }
        val widePixels = VideoSize(1080, 1920, 1.2f)
        assertEquals(0.5625f, resolveMeasuredVideoAspect(widePixels, portrait.copy(aspectRatio = 0f)))
        assertEquals(0.675f, resolveMeasuredVideoAspect(widePixels, portrait.copy(isVertical = false)))
        assertEquals(0.675f, resolveMeasuredVideoAspect(widePixels, portrait.copy(aspectRatio = 1f)))
        assertEquals(0.675f, resolveMeasuredVideoAspect(widePixels, null))
        assertEquals(0.5625f * 1.05f, resolveMeasuredVideoAspect(VideoSize(1080, 1920, 1.05f), portrait))
        assertEquals(16f / 9f, resolveMeasuredVideoAspect(VideoSize(1920, 1080), null))
        assertEquals(16f / 9f, resolveMeasuredVideoAspect(VideoSize(720, 576, 64f / 45f), portrait)!!, 0.0001f)
    }

    @Test
    fun stageClipsOnlyTheOversizedVideoAndKeepsControlsOnScreen() {
        val center = shortStageLayout(720.dp, 405.dp, 9f / 16f)
        assertEquals(Alignment.Center, center.alignment)
        assertEquals(DpSize(227.8125.dp, 405.dp), center.surfaceSize)
        assertEquals(center.surfaceSize, center.stageSize)
        val top = shortStageLayout(720.dp, 405.dp, 2f, VideoScaleMode.FIT_TOP)
        assertEquals(Alignment.TopCenter, top.alignment)
        assertEquals(DpSize(720.dp, 360.dp), top.stageSize)
        val crop = shortStageLayout(720.dp, 405.dp, 9f / 16f, VideoScaleMode.CROP_ZOOM)
        assertEquals(DpSize(720.dp, 405.dp), crop.stageSize)
        assertEquals(DpSize(720.dp, 1280.dp), crop.surfaceSize)
        assertTrue(crop.rightPanelOverlapsStage)
        val wideCrop = shortStageLayout(720.dp, 405.dp, 2f, VideoScaleMode.CROP_ZOOM)
        assertEquals(DpSize(810.dp, 405.dp), wideCrop.surfaceSize)
        val fill = shortStageLayout(720.dp, 405.dp, 9f / 16f, VideoScaleMode.STRETCH_FILL)
        assertEquals(crop.stageSize, fill.surfaceSize)
        assertEquals(fill.surfaceSize, fill.stageSize)
    }

    @Test
    @Config(sdk = [23, 26])
    fun playerSurfaceBindsReplacesAndDetachesVideoOutput() {
        val pb = controller()
        var shown by mutableStateOf(true)
        compose.setContent { if (shown) PlayerSurface(pb, Modifier.size(180.dp, 320.dp)) }
        val view = compose.runMain {
            compose.activity.window.decorView.allViews.single { it is TextureView || it is SurfaceView }
        }
        assertTrue(view.javaClass.name, if (Build.VERSION.SDK_INT == 23) view is TextureView else view is SurfaceView)
        val holder = (view as? SurfaceView)?.holder as? ShadowSurfaceView.FakeSurfaceHolder
        val initialCallbacks = holder?.callbacks.orEmpty().toSet()
        val first = ExoPlayer.Builder(compose.activity).build()
        val next = ExoPlayer.Builder(compose.activity).build()
        fun bind(player: ExoPlayer) = compose.runMain {
            PlaybackController::class.java.getDeclaredMethod("setPlayer", ExoPlayer::class.java).apply {
                isAccessible = true
                invoke(pb, player)
            }
        }
        try {
            bind(first)
            compose.idleMain()
            val oldListener = (view as? TextureView)?.surfaceTextureListener
            val oldCallbacks = holder?.callbacks.orEmpty() - initialCallbacks
            if (view is TextureView) assertNotNull(oldListener) else assertEquals(1, oldCallbacks.size)
            bind(next)
            compose.idleMain()
            if (view is TextureView) {
                assertNotNull(view.surfaceTextureListener)
                assertTrue(oldListener !== view.surfaceTextureListener)
            } else {
                val current = requireNotNull(holder).callbacks - initialCallbacks
                assertEquals(1, current.size)
                assertTrue(current.intersect(oldCallbacks).isEmpty())
            }
            shown = false
            compose.idleMain()
            if (view is TextureView) assertNull(view.surfaceTextureListener) else assertEquals(initialCallbacks, holder?.callbacks)
        } finally {
            first.release()
            next.release()
        }
    }

    @Test
    @Config(sdk = [23, 26])
    fun tvSettingsAndPlaybackOptionsSaveTheModeAndResizeTheSameView() {
        val saved = CopyOnWriteArrayList<TvSettings>()
        MockWebServer().use { server ->
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    if (request.method != "PUT" || request.path != "/api/v1/settings") return MockResponse().addHeader("Connection", "close").setBody("{}")
                    val body = request.body.readUtf8()
                    saved += CoreJson.decodeFromString(TvSettings.serializer(), body)
                    return MockResponse().addHeader("Connection", "close").setBody(body)
                }
            }
            server.start()
            val app = compose.activity.application
            if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
            val vm = AppViewModel(app, sleepScope = TestScope())
            compose.awaitMain { vm.core != CoreUi.Starting }
            AppViewModel::class.java.getDeclaredField("client").apply {
                isAccessible = true
                set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
            }
            var stageTop = 0f
            compose.setContent {
                CompositionLocalProvider(LocalIsTv provides true) {
                    val state = vm.remote
                    if (state is RemoteState.ShortFeed) {
                        Box(Modifier.size(720.dp, 405.dp).onGloballyPositioned { stageTop = it.positionInWindow().y }) {
                            ShortFeedScreen(vm, state)
                        }
                    } else {
                        Box(Modifier.size(720.dp, 405.dp)) { SettingsPane(vm) }
                    }
                }
            }
            fun checkSaved(mode: VideoScaleMode) {
                compose.awaitMain { saved.lastOrNull()?.shortVideoScale == mode }
                compose.runMain { assertEquals(mode, vm.settings.shortVideoScale) }
            }
            val label = "短视频画面缩放"
            val vertical = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)
            compose.onNodeWithText("平台与账号").performScrollTo().performClick()
            compose.onNode(hasScrollToIndexAction() and vertical).performScrollToNode(hasText("红果偏好分辨率"))
            compose.onNodeWithText("红果偏好分辨率").assertIsDisplayed().performClick()
            compose.waitUntil(60_000) { saved.lastOrNull()?.hongguoResolution == 1080 }
            assertEquals("", saved.last().preferredQuality)
            compose.onNodeWithText("通用与播放").performScrollTo().performClick()
            compose.onNode(hasScrollToIndexAction() and vertical).performScrollToNode(hasText(label))
            compose.onNodeWithText(label).assertIsDisplayed().performClick()
            checkSaved(VideoScaleMode.FIT_TOP)
            compose.onNodeWithText(label).assertIsDisplayed().performClick()
            checkSaved(VideoScaleMode.CROP_ZOOM)
            compose.runMain {
                vm.intent(UiIntent.PlayShort)
                vm.playback.applyOpenedState(portrait, PlayRequest(portrait.source, portrait.id))
                vm.playback.onVideoSize(VideoSize(1080, 1920, 1.7778f))
                vm.playback.onFirstFrameRendered()
            }
            val view = compose.runMain {
                compose.activity.window.decorView.allViews.single { it is TextureView || it is SurfaceView }
            }
            fun checkBounds(width: Int, height: Int, top: Float) = compose.runMain {
                assertTrue(view.isAttachedToWindow)
                assertEquals(width, view.width)
                assertEquals(height, view.height)
                val location = IntArray(2)
                view.getLocationInWindow(location)
                // The centered offset can be half a pixel. API 23 also rounds negative window coordinates towards zero.
                assertEquals(top, location[1] - stageTop, 2f)
            }
            fun openOptions() {
                compose.runMain { vm.onKey(KeyInput(RemoteKey.MENU)) }
                val button = hasClickAction() and hasText("倍速 1.0× · ${vm.settings.shortVideoScale.label}")
                compose.onNode(button).performClick()
                compose.onNodeWithText("画面缩放").assertExists()
            }
            fun pick(mode: VideoScaleMode) {
                openOptions()
                compose.onNodeWithText(mode.label).performScrollTo().assertIsDisplayed().performClick()
                checkSaved(mode)
                assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as RemoteState.ShortFeed).phase)
            }
            checkBounds(720, 1280, -437.5f)
            pick(VideoScaleMode.STRETCH_FILL)
            checkBounds(720, 405, 0f)
            openOptions()
            compose.onNodeWithText("1.0×").assertIsFocused()
            val scaleButton = VideoScaleMode.entries.map { hasText(it.label) }.reduce { a, b -> a or b }
            for (row in PlaybackController.SPEEDS.indices) {
                if (compose.onAllNodes(scaleButton and isFocused()).fetchSemanticsNodes().isNotEmpty()) break
                compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
            }
            compose.onNode(scaleButton and isFocused()).assertIsDisplayed()
            compose.onRoot().performKeyInput { repeat(3) { pressKey(Key.DirectionLeft) } }
            compose.onNodeWithText("自适应居中").assertIsFocused().performKeyInput { pressKey(Key.DirectionCenter) }
            checkSaved(VideoScaleMode.FIT_CENTER)
            checkBounds(228, 405, 0f)
            compose.runMain { vm.playback.onVideoSize(VideoSize(1920, 960)) }
            checkBounds(720, 360, 22.5f)
            pick(VideoScaleMode.FIT_TOP)
            checkBounds(720, 360, 0f)
            pick(VideoScaleMode.CROP_ZOOM)
            checkBounds(810, 405, 0f)
            compose.runMain { vm.playback.close() }
        }
    }
}
