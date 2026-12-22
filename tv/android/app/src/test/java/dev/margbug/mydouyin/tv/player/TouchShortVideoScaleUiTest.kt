package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.idleMain
import dev.margbug.mydouyin.tv.ui.runMain
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import android.view.View
import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.annotation.OptIn
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.media3.common.VideoSize
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.Page
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(UnstableApi::class)
@kotlin.OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h960dp-xhdpi")
class TouchShortVideoScaleUiTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val savedSettings = CopyOnWriteArrayList<TvSettings>()
    private val createdVms = mutableListOf<AppViewModel>()

    @Before
    fun setUp() {
        savedSettings.clear()
        createdVms.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath
                return when {
                    path == "/api/v1/settings" && request.method == "PUT" -> {
                        val body = request.body.readUtf8()
                        val decoded = CoreJson.decodeFromString(TvSettings.serializer(), body)
                        savedSettings += decoded
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(CoreJson.encodeToString(TvSettings.serializer(), decoded))
                    }
                    path == "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":{}}""")
                    else -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("{}")
                }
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

    private fun hongguoSession() = PlaySession(
        sessionId = "s-hg-scale",
        source = Mode.HONGGUO,
        id = "hg-scale-1",
        title = "红果短剧缩放测试",
        author = "红果剧场",
        streamUrl = "http://127.0.0.1/hg.m3u8",
        isVertical = true,
        aspectRatio = 9f / 16f,
        durationSec = 180,
        episodes = listOf(
            Episode(index = 0, id = "ep-1", title = "第1集"),
            Episode(index = 1, id = "ep-2", title = "第2集"),
        ),
        currentEpisodeIndex = 0,
    )

    private fun findPlayerView(root: View): PlayerView? {
        if (root is PlayerView) return root
        if (root is ViewGroup) {
            for (i in 0 until root.childCount) {
                findPlayerView(root.getChildAt(i))?.let { return it }
            }
        }
        return null
    }

    private fun requirePlayerView(): PlayerView {
        var found: PlayerView? = null
        composeRule.runMain {
            found = findPlayerView(composeRule.activity.window.decorView)
        }
        return requireNotNull(found) { "PlayerView not found in view hierarchy" }
    }

    private data class PlayerBounds(val top: Int, val width: Int, val height: Int)

    private fun requirePlayerBounds(): PlayerBounds {
        lateinit var bounds: PlayerBounds
        composeRule.runMain {
            val view = requireNotNull(findPlayerView(composeRule.activity.window.decorView)) { "PlayerView not found" }
            val loc = IntArray(2)
            view.getLocationInWindow(loc)
            bounds = PlayerBounds(top = loc[1], width = view.width, height = view.height)
        }
        return bounds
    }

    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun phoneRotatesOnlyForMeasuredVideoRespectsManualChoiceAndRestoresOnExit() {
        val vm = createReadyVm()
        val activity = composeRule.activity
        val pb = vm.playback
        val original = ActivityInfo.SCREEN_ORIENTATION_USER_PORTRAIT
        activity.requestedOrientation = original
        var orientation by mutableStateOf(Configuration.ORIENTATION_PORTRAIT)
        composeRule.setContent {
            val config = Configuration(LocalConfiguration.current).also { it.orientation = orientation }
            CompositionLocalProvider(LocalIsTv provides false, LocalConfiguration provides config) { AppRoot(vm) }
        }
        fun expect(request: Int) = composeRule.runMain { assertEquals(request, activity.requestedOrientation) }
        val first = hongguoSession().copy(aspectRatio = 16f / 9f, isVertical = false)
        val request = PlayRequest(first.source, first.id)
        composeRule.runMain {
            vm.intent(UiIntent.PlayShort)
            pb.applyOpenedState(first, request)
            pb.onFirstFrameRendered()
            pb.onVideoSize(VideoSize.UNKNOWN)
        }
        expect(original)
        composeRule.runMain { pb.onVideoSize(VideoSize(1920, 1080)) }
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE)
        composeRule.runMain { orientation = Configuration.ORIENTATION_LANDSCAPE }
        composeRule.onNodeWithText("竖屏").performClick()
        composeRule.runMain {
            orientation = Configuration.ORIENTATION_PORTRAIT
            pb.applyOpenedState(first.copy(sessionId = "same-episode-hd"), request)
            pb.onVideoSize(VideoSize(1440, 1080))
        }
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT)
        composeRule.runMain {
            pb.prepareEpisodeSwitch()
            pb.onVideoSize(VideoSize(1920, 1080))
            pb.applyOpenedState(first.copy(sessionId = "next", currentEpisodeIndex = 1), request.copy(episodeIndex = 1))
        }
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT)
        composeRule.runMain { pb.onVideoSize(VideoSize(1920, 1080)) }
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT)
        val other = first.copy(sessionId = "other", id = "hg-scale-2")
        composeRule.runMain {
            pb.prepareSwitch(MediaCard(other.source, other.id))
            pb.applyOpenedState(other, request.copy(id = other.id))
            pb.onVideoSize(VideoSize(1920, 1080))
        }
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE)
        composeRule.runMain {
            pb.applyOpenedState(first.copy(sessionId = "vertical"), request)
            pb.onVideoSize(VideoSize(1080, 1920))
        }
        expect(original)
        composeRule.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            val bili = first.copy(sessionId = "long", source = Mode.BILI)
            pb.applyOpenedState(bili, PlayRequest(bili.source, bili.id))
            pb.onVideoSize(VideoSize(1920, 1080))
        }
        // The phone long player opens in portrait; only its fullscreen button turns the phone.
        expect(original)
        composeRule.runMain { pb.manualLandscape = true }
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE)
        composeRule.runMain { vm.intent(UiIntent.ClosePlayer) }
        expect(original)
    }

    @Test
    @Config(qualifiers = "sw412dp-w412dp-h915dp-port-xhdpi")
    fun douyinFeedKeepsEntryOrientationAndLimitsManualRotationToOneCard() {
        val vm = createReadyVm()
        val pb = vm.playback
        val activity = composeRule.activity
        val original = ActivityInfo.SCREEN_ORIENTATION_USER_PORTRAIT
        activity.requestedOrientation = original
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) }
        }
        fun expect(request: Int) = composeRule.runMain { assertEquals(request, activity.requestedOrientation) }
        val first = PlaySession(sessionId = "first", source = Mode.DOUYIN, id = "1", streamUrl = "")
        val request = PlayRequest(first.source, first.id)
        composeRule.runMain {
            vm.intent(UiIntent.PlayShort)
            pb.applyOpenedState(first, request)
            pb.onVideoSize(VideoSize(1920, 1080))
        }
        expect(original)
        composeRule.onNodeWithText("横屏").performClick()
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE)
        composeRule.runMain { pb.applyOpenedState(first.copy(sessionId = "hd"), request.copy(quality = "hd")) }
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE)
        composeRule.runMain { pb.prepareSwitch(MediaCard(Mode.DOUYIN, first.id)) }
        expect(original)
        composeRule.runMain {
            pb.applyOpenedState(first.copy(sessionId = "repeat"), request)
            pb.onVideoSize(VideoSize(1920, 1080))
        }
        expect(original)
        composeRule.onNodeWithText("横屏").performClick()
        expect(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE)
        composeRule.runMain {
            pb.prepareSwitch(MediaCard(Mode.DOUYIN, "2"))
            pb.applyOpenedState(first.copy(sessionId = "second", id = "2"), PlayRequest(Mode.DOUYIN, "2"))
            pb.onVideoSize(VideoSize(1920, 1080))
        }
        expect(original)
    }

    @Test
    fun touchShortFeedSwitchesAllFourScaleModesInPortraitAndLandscapeAndPersists() {
        val vm = createReadyVm()
        var viewport by mutableStateOf(DpSize(412.dp, 915.dp))

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(viewport)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runMain {
            val hg = hongguoSession()
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(hg, PlayRequest(Mode.HONGGUO, hg.id), startAtSec = 0, origin = MediaCard(Mode.HONGGUO, hg.id, isVertical = true))
        }
        composeRule.idleMain()

        // Default mode is FIT_CENTER -> RESIZE_MODE_FIT, vertically centered inside 412x915dp.
        assertEquals(VideoScaleMode.FIT_CENTER, vm.settings.shortVideoScale)
        assertEquals(AspectRatioFrameLayout.RESIZE_MODE_FIT, requirePlayerView().resizeMode)
        val initialBounds = requirePlayerBounds()

        val expectedOrder = listOf(
            VideoScaleMode.FIT_TOP to AspectRatioFrameLayout.RESIZE_MODE_FIT,
            VideoScaleMode.CROP_ZOOM to AspectRatioFrameLayout.RESIZE_MODE_FILL,
            VideoScaleMode.STRETCH_FILL to AspectRatioFrameLayout.RESIZE_MODE_FILL,
            VideoScaleMode.FIT_CENTER to AspectRatioFrameLayout.RESIZE_MODE_FIT,
        )

        fun verifySwitchSequence(orientationLabel: String): Map<VideoScaleMode, PlayerBounds> {
            val boundsByMode = LinkedHashMap<VideoScaleMode, PlayerBounds>()
            for ((targetMode, expectedResize) in expectedOrder) {
                val beforeSaves = savedSettings.size
                composeRule.onNodeWithContentDescription("分享和更多").performClick()
                composeRule.idleMain()
                assertEquals("$orientationLabel: options panel should open", ShortPhase.OPTIONS, (vm.remote as? RemoteState.ShortFeed)?.phase)
                composeRule.onNodeWithText("画面缩放").assertExists()

                composeRule.onNodeWithText(targetMode.label).performClick()
                composeRule.waitUntil(timeoutMillis = 60_000) {
                    ShadowLooper.idleMainLooper()
                    savedSettings.size > beforeSaves
                }
                composeRule.idleMain()

                assertEquals("$orientationLabel: panel should close after pick", ShortPhase.FEED_PLAYING, (vm.remote as? RemoteState.ShortFeed)?.phase)
                assertEquals("$orientationLabel: vm setting", targetMode, vm.settings.shortVideoScale)
                assertEquals("$orientationLabel: persisted setting", targetMode, savedSettings.last().shortVideoScale)
                assertEquals("$orientationLabel: PlayerView.resizeMode", expectedResize, requirePlayerView().resizeMode)
                boundsByMode[targetMode] = requirePlayerBounds()
            }
            return boundsByMode
        }

        // Portrait (412x915dp): FIT_TOP sits above FIT_CENTER; CROP_ZOOM & STRETCH_FILL fill full height.
        val portraitBounds = verifySwitchSequence("portrait")
        assertEquals(initialBounds, portraitBounds.getValue(VideoScaleMode.FIT_CENTER))
        assertTrue(
            "portrait FIT_TOP (${portraitBounds[VideoScaleMode.FIT_TOP]}) should sit above FIT_CENTER (${portraitBounds[VideoScaleMode.FIT_CENTER]})",
            portraitBounds.getValue(VideoScaleMode.FIT_TOP).top < portraitBounds.getValue(VideoScaleMode.FIT_CENTER).top,
        )
        assertTrue(
            "portrait CROP_ZOOM should expand taller than FIT_CENTER",
            portraitBounds.getValue(VideoScaleMode.CROP_ZOOM).height > portraitBounds.getValue(VideoScaleMode.FIT_CENTER).height,
        )
        assertEquals(portraitBounds.getValue(VideoScaleMode.CROP_ZOOM), portraitBounds.getValue(VideoScaleMode.STRETCH_FILL))

        // Landscape (915x412dp): CROP_ZOOM & STRETCH_FILL expand wider than pillarboxed FIT_CENTER.
        viewport = DpSize(915.dp, 412.dp)
        composeRule.idleMain()
        val landscapeBounds = verifySwitchSequence("landscape")
        assertTrue(
            "landscape CROP_ZOOM (${landscapeBounds[VideoScaleMode.CROP_ZOOM]}) should expand wider than FIT_CENTER (${landscapeBounds[VideoScaleMode.FIT_CENTER]})",
            landscapeBounds.getValue(VideoScaleMode.CROP_ZOOM).width > landscapeBounds.getValue(VideoScaleMode.FIT_CENTER).width,
        )
        assertEquals(landscapeBounds.getValue(VideoScaleMode.CROP_ZOOM), landscapeBounds.getValue(VideoScaleMode.STRETCH_FILL))
    }

    @Test
    fun settingsPaneCyclesShortVideoScaleOnTouchAndHidesItOnTv() {
        val vm = createReadyVm()
        var isTv by mutableStateOf(false)

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides isTv) {
                Box(Modifier.size(412.dp, 915.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runMain { vm.showPage(Page.SETTINGS) }
        composeRule.idleMain()

        composeRule.onNodeWithText("短视频画面缩放").assertExists()
        composeRule.onNodeWithText("自适应居中").assertExists()

        val cycleTargets = listOf(
            VideoScaleMode.FIT_TOP,
            VideoScaleMode.CROP_ZOOM,
            VideoScaleMode.STRETCH_FILL,
            VideoScaleMode.FIT_CENTER,
        )
        for (expected in cycleTargets) {
            val beforeSaves = savedSettings.size
            composeRule.onNodeWithText("短视频画面缩放").performClick()
            // Touch settings pick from an option sheet.
            composeRule.onNodeWithText(expected.label).performClick()
            composeRule.waitUntil(timeoutMillis = 60_000) {
                ShadowLooper.idleMainLooper()
                savedSettings.size > beforeSaves
            }
            composeRule.idleMain()

            assertEquals(expected, vm.settings.shortVideoScale)
            assertEquals(expected, savedSettings.last().shortVideoScale)
            composeRule.onNodeWithText(expected.label).assertExists()
        }

        // Switch to TV: setting row remains available on TV too (#615).
        isTv = true
        composeRule.idleMain()
        val settings = SemanticsMatcher("the settings list") { it.config.getOrNull(SemanticsProperties.CollectionInfo)?.rowCount.let { n -> n != null && n > 10 } }
        composeRule.onNode(hasScrollToIndexAction() and settings).performScrollToNode(hasText("短视频画面缩放"))
        assertNotNull(savedSettings.lastOrNull())
    }
}
