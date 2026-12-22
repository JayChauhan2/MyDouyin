package dev.margbug.mydouyin.tv

import android.content.pm.ActivityInfo
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.LongPlayerScreen
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalFillsScreen
import dev.margbug.mydouyin.tv.ui.LocalInMultiWindow
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.TouchScreenOrientation
import dev.margbug.mydouyin.tv.ui.phone.OVERVIEW_TAG
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/**
 * #969: in a floating 小窗 (multi-window) with 默认竖屏, the player's 横屏 button flipped the window between
 * portrait and landscape forever. A shared window keeps the user's base orientation; full screen fills it.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], qualifiers = "w400dp-h720dp-port-xhdpi")
class MultiWindowOrientation969Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val vms = mutableListOf<AppViewModel>()

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = MockResponse().setBody("{}")
        }
        server.start()
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
    }

    @After fun tearDown() {
        vms.forEach { runCatching { it.playback.close() } }
        server.shutdown()
    }

    @Test fun hongguoFullScreenInAFloatingWindowFillsItWithoutTurningAndTurnsAgainOutsideIt() {
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        val activity = controller.get()
        val vm = ready(MainActivity::class.java.getDeclaredMethod("getVm").apply { isAccessible = true }.invoke(activity) as AppViewModel)
        fun requested() = compose.runOnIdle { activity.requestedOrientation }
        fun setMultiWindow(on: Boolean) = compose.runOnIdle {
            Shadows.shadowOf(activity).setInMultiWindowMode(on)
            activity.onMultiWindowModeChanged(on, activity.resources.configuration)
        }
        try {
            compose.runOnIdle { vm.chooseTouchOrientation(TouchScreenOrientation.PORTRAIT) }
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, requested())
            setMultiWindow(true)
            compose.runOnIdle {
                vm.intent(UiIntent.PlayShort)
                val hg = hongguo()
                vm.playback.applyOpenedState(hg, PlayRequest(Mode.HONGGUO, hg.id), origin = MediaCard(Mode.HONGGUO, hg.id, isVertical = true))
            }
            compose.waitForIdle()

            // The floating window offers 全屏 instead of a rotation it cannot honour.
            compose.onNodeWithText("横屏").assertDoesNotExist()
            compose.onNodeWithText("全屏").performClick()
            compose.onNodeWithContentDescription("播放进度").assertDoesNotExist()
            compose.onNodeWithText("退出清屏").assertExists()
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, requested())
            assertNull("no rotation is pending for later", vm.playback.manualLandscape)

            // The picture stays full while the window is re-laid out, and 退出清屏 brings the controls back.
            compose.runOnIdle { activity.onConfigurationChanged(activity.resources.configuration) }
            compose.onNodeWithContentDescription("播放进度").assertDoesNotExist()
            compose.onNodeWithText("退出清屏").performClick()
            compose.onNodeWithContentDescription("播放进度").assertExists()
            compose.onNodeWithText("全屏").assertExists()
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, requested())

            // Back on the full screen the button turns the phone again, and closing returns to portrait.
            setMultiWindow(false)
            compose.onNodeWithText("横屏").performClick()
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, requested())
            compose.runOnIdle { vm.intent(UiIntent.ClosePlayer) }
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, requested())
        } finally {
            controller.pause().stop().destroy()
        }
    }

    @Test fun longPlayerFullScreenInASplitWindowFillsItInPlace() {
        val app = RuntimeEnvironment.getApplication()
        val vm = ready(AppViewModel(app))
        val fills = mutableStateOf(false)
        var multiWindow by mutableStateOf(true)
        compose.runOnIdle {
            vm.chooseTouchOrientation(TouchScreenOrientation.PORTRAIT)
            compose.activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT
            vm.intent(UiIntent.PlayLong(live = false))
            val s = PlaySession("s-BV1", Mode.BILI, "BV1", title = "B站长视频", streamUrl = "")
            vm.playback.applyOpenedState(s, PlayRequest(s.source, s.id))
            vm.playback.onVideoSize(VideoSize(1920, 1080))
        }
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false, LocalFillsScreen provides fills, LocalInMultiWindow provides multiWindow) {
                MyDouyinTvTheme(Color(0xFFFB7299)) {
                    (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) }
                }
            }
        }

        // A landscape video fills the split window in place instead of asking to turn it.
        compose.onNodeWithContentDescription("全屏").performClick()
        compose.onNodeWithTag(OVERVIEW_TAG).assertDoesNotExist()
        compose.runOnIdle {
            assertTrue(fills.value)
            assertNull(vm.playback.manualLandscape)
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, compose.activity.requestedOrientation)
        }
        compose.onAllNodesWithContentDescription("退出全屏").onLast().performClick()
        compose.onNodeWithTag(OVERVIEW_TAG).assertExists()
        compose.runOnIdle {
            assertFalse(fills.value)
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, compose.activity.requestedOrientation)
        }

        // On the full screen the same button turns the phone.
        compose.runOnIdle { multiWindow = false }
        compose.onNodeWithContentDescription("全屏").performClick()
        compose.runOnIdle { assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation) }
    }

    private fun hongguo() = PlaySession(
        sessionId = "s-hg", source = Mode.HONGGUO, id = "hg-1", title = "红果短剧测试", author = "红果剧场",
        streamUrl = "http://127.0.0.1/hg-1.m3u8", isVertical = true, durationSec = 300, resumePositionSec = 30,
        episodes = listOf(Episode(index = 0, id = "ep-1", title = "第1集"), Episode(index = 1, id = "ep-2", title = "第2集")),
        currentEpisodeIndex = 0,
        actions = PlayActions(canCollect = true),
    )

    private fun ready(vm: AppViewModel): AppViewModel {
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vms += vm
        return vm
    }
}
