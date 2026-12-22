package dev.margbug.mydouyin.tv.ui.phone

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.LongPlayerScreen
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalFillsScreen
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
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
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class PhoneLiveLayout1247Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    private val fills: MutableState<Boolean> = mutableStateOf(false)

    @Before fun setUp() {
        val app = RuntimeEnvironment.getApplication()
        app.getSharedPreferences(PHONE_LIVE_LAYOUT_PREFS, Context.MODE_PRIVATE).edit().clear().commit()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    path == "/api/v1/settings" -> MockResponse().addHeader("Connection", "close").setBody(request.body.readUtf8())
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        compose.awaitMain { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        AppViewModel::class.java.getDeclaredMethod("setAuth", AuthStatus::class.java).apply {
            isAccessible = true
            invoke(vm, AuthStatus(mapOf("douyin" to AuthModeStatus(signedIn = true))))
        }
        vm.updateSettings { it.copy(danmakuEnabled = false) }
    }

    @After fun tearDown() {
        vm.playback.close()
        server.shutdown()
    }

    private fun openDouyinLive(id: String = "douyin:123456", video: VideoSize = VideoSize(1280, 720)) {
        val session = PlaySession(
            "s-$id", Mode.LIVE, id, title = "抖音直播测试间", author = "主播甲", streamUrl = "",
            isLive = true, danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.LIVE),
        )
        if (vm.remote !is RemoteState.LongPlayer) vm.intent(UiIntent.PlayLong(live = true))
        vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id))
        vm.playback.onVideoSize(video)
        vm.playback.onLiveFrame(session.sessionId, listOf(DanmakuItem(text = "弹幕测试消息", user = "观众乙", badge = "粉丝")))
    }

    private fun render() {
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false, LocalFillsScreen provides fills) {
                MyDouyinTvTheme(Color(0xFFFE2C55)) {
                    (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) }
                }
            }
        }
        compose.waitForIdle()
    }

    @Test fun layoutMathClampsRatiosAndChoosesSideBySideCorrectly() {
        assertEquals(LIVE_PORTRAIT_MIN_RATIO, clampPortraitLiveRatio(0.05f), 0.0001f)
        assertEquals(LIVE_PORTRAIT_MAX_RATIO, clampPortraitLiveRatio(0.95f), 0.0001f)
        assertEquals(0.5f, clampPortraitLiveRatio(Float.NaN), 0.0001f)
        assertEquals(844.dp * 0.60f, livePortraitStageHeight(412.dp, 844.dp, 16f / 9f, grid = false, customRatio = 0.60f))
        assertEquals(
            phoneLongStageHeight(412.dp, 844.dp, 16f / 9f, grid = false),
            livePortraitStageHeight(412.dp, 844.dp, 16f / 9f, grid = false, customRatio = null),
        )
        // Compact height still protects the chat panel below.
        val compactStage = livePortraitStageHeight(360.dp, 400.dp, 16f / 9f, grid = false, customRatio = 0.75f)
        assertTrue(compactStage <= 400.dp - LIVE_PORTRAIT_DIVIDER_HEIGHT - LIVE_PORTRAIT_MIN_PANEL_DP)

        assertTrue(isLiveSideBySide(live = true, station = false, width = 1280.dp, height = 800.dp))
        assertTrue(isLiveSideBySide(live = true, station = false, width = 844.dp, height = 412.dp))
        assertFalse(isLiveSideBySide(live = true, station = false, width = 800.dp, height = 1280.dp))
        assertFalse(isLiveSideBySide(live = true, station = true, width = 1280.dp, height = 800.dp))
        assertFalse(isLiveSideBySide(live = false, station = false, width = 1280.dp, height = 800.dp))
        assertFalse(isLiveSideBySide(live = true, station = false, width = 480.dp, height = 360.dp))

        // Tablet 1280dp defaults to 360dp cap; phone 844dp stays within readable bounds.
        assertEquals(360.dp, liveLandscapeSidebarWidth(1280.dp, customRatio = null))
        assertTrue(liveLandscapeSidebarWidth(844.dp, customRatio = null) in 256.dp..360.dp)
        assertTrue(liveLandscapeSidebarWidth(1280.dp, customRatio = 0.9f) <= LIVE_LANDSCAPE_MAX_SIDEBAR_DP)
    }

    @Test fun portraitLiveRoomDraggingDividerAdjustsRatioPersistsAndDoubleTapResets() {
        openDouyinLive()
        render()

        val initialStage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        val initialDivider = compose.onNodeWithTag(LIVE_PORTRAIT_DIVIDER_TAG).getUnclippedBoundsInRoot()
        val initialPanel = compose.onNodeWithTag(LONG_PANEL_TAG).getUnclippedBoundsInRoot()
        assertTrue("stage sits above divider", initialStage.bottom <= initialDivider.top + 1.dp)
        assertTrue("divider sits above chat/info panel", initialDivider.bottom <= initialPanel.top + 1.dp)

        // Drag the divider downward to enlarge the video area.
        compose.onNodeWithTag(LIVE_PORTRAIT_DIVIDER_TAG).performTouchInput {
            swipe(start = center, end = Offset(centerX, centerY + 360f), durationMillis = 250)
        }
        compose.waitForIdle()

        val grownStage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        val shrunkPanel = compose.onNodeWithTag(LONG_PANEL_TAG).getUnclippedBoundsInRoot()
        assertTrue("dragging down grows stage (${grownStage.height} > ${initialStage.height})", grownStage.height > initialStage.height + 40.dp)
        assertTrue("chat panel stays readable above min height", shrunkPanel.height >= LIVE_PORTRAIT_MIN_PANEL_DP - 4.dp)

        val persistedAfterGrow = PhoneLiveLayoutPrefs.from(RuntimeEnvironment.getApplication()).portraitStageRatio
        assertNotNull("portrait split ratio should persist", persistedAfterGrow)
        assertTrue("ratio stays within clamped bounds", persistedAfterGrow!! in LIVE_PORTRAIT_MIN_RATIO..LIVE_PORTRAIT_MAX_RATIO)

        // Drag far upward past minimum to verify lower-bound clamping.
        compose.onNodeWithTag(LIVE_PORTRAIT_DIVIDER_TAG).performTouchInput {
            swipe(start = center, end = Offset(centerX, centerY - 1200f), durationMillis = 250)
        }
        compose.waitForIdle()

        val minStage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        val clampedRatio = PhoneLiveLayoutPrefs.from(RuntimeEnvironment.getApplication()).portraitStageRatio
        assertNotNull(clampedRatio)
        assertEquals(LIVE_PORTRAIT_MIN_RATIO, clampedRatio!!, 0.01f)
        assertTrue("video stage never collapses", minStage.height >= 844.dp * LIVE_PORTRAIT_MIN_RATIO - 4.dp)

        // Double-tap resets to default and clears the custom persisted ratio.
        compose.onNodeWithTag(LIVE_PORTRAIT_DIVIDER_TAG).performTouchInput { doubleClick() }
        compose.waitForIdle()
        assertNull(PhoneLiveLayoutPrefs.from(RuntimeEnvironment.getApplication()).portraitStageRatio)
        val resetStage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        assertEquals(initialStage.height.value, resetStage.height.value, 2f)
    }

    @Test @Config(qualifiers = "w800dp-h1280dp-port-xhdpi")
    fun portraitTabletRestoresPersistedSplitRatioOnOpen() {
        PhoneLiveLayoutPrefs.from(RuntimeEnvironment.getApplication()).updatePortraitRatio(0.62f)
        openDouyinLive()
        render()

        val stage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        val expected = livePortraitStageHeight(800.dp, 1280.dp, 16f / 9f, grid = false, customRatio = 0.62f)
        assertEquals(expected.value, stage.height.value, 4f)
    }

    @Test @Config(qualifiers = "w1280dp-h800dp-land-xhdpi")
    fun landscapeTabletRendersSideBySideChatSupportsResizeAndSidebarToggle() {
        openDouyinLive()
        render()

        val stage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        val divider = compose.onNodeWithTag(LIVE_LANDSCAPE_DIVIDER_TAG).getUnclippedBoundsInRoot()
        val sidebar = compose.onNodeWithTag(LIVE_SIDEBAR_TAG).getUnclippedBoundsInRoot()

        assertTrue("video sits on the left of the divider", stage.right <= divider.left + 1.dp)
        assertTrue("chat sidebar sits on the right of the divider", divider.right <= sidebar.left + 1.dp)
        assertEquals("side-by-side shares full height", stage.height.value, sidebar.height.value, 2f)

        // Live danmaku and comment input are immediately accessible on the right sidebar.
        compose.onNodeWithText("弹幕测试消息").assertExists()
        compose.onNodeWithContentDescription("直播评论输入框").assertExists()

        // Dragging the landscape divider left widens the right chat sidebar and persists it.
        compose.onNodeWithTag(LIVE_LANDSCAPE_DIVIDER_TAG).performTouchInput {
            swipe(start = center, end = Offset(centerX - 180f, centerY), durationMillis = 250)
        }
        compose.waitForIdle()
        val widerSidebar = compose.onNodeWithTag(LIVE_SIDEBAR_TAG).getUnclippedBoundsInRoot()
        assertTrue("dragging divider left widens sidebar (${widerSidebar.width} > ${sidebar.width})", widerSidebar.width > sidebar.width + 20.dp)
        assertNotNull(PhoneLiveLayoutPrefs.from(RuntimeEnvironment.getApplication()).landscapeSidebarRatio)

        // Collapse the right chat sidebar via its close button; video fills the full width.
        compose.onNodeWithTag(LIVE_SIDEBAR_CLOSE_TAG).performClick()
        compose.waitForIdle()
        compose.onNodeWithTag(LIVE_SIDEBAR_TAG).assertDoesNotExist()
        val fullStage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        assertEquals(1280f, fullStage.width.value, 4f)

        // Re-expand the right chat sidebar via the HUD toggle button.
        compose.onNodeWithTag(LIVE_SIDEBAR_TOGGLE_TAG).performClick()
        compose.waitForIdle()
        compose.onNodeWithTag(LIVE_SIDEBAR_TAG).assertExists()
        compose.onNodeWithText("弹幕测试消息").assertExists()
        compose.onNodeWithContentDescription("直播评论输入框").assertExists()
    }

    @Test @Config(qualifiers = "w844dp-h412dp-land-xhdpi")
    fun landscapePhoneFullscreenLiveRendersSideBySideAndTogglesChatDrawer() {
        openDouyinLive()
        render()

        val stage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        val sidebar = compose.onNodeWithTag(LIVE_SIDEBAR_TAG).getUnclippedBoundsInRoot()
        assertTrue("video stage is left of chat drawer on landscape phone", stage.right <= sidebar.left + 1.dp)
        compose.onNodeWithText("弹幕测试消息").assertExists()
        compose.onNodeWithContentDescription("直播评论输入框").assertExists()

        // Toggle sidebar closed from the HUD button -> full-bleed video.
        compose.onNodeWithTag(LIVE_SIDEBAR_TOGGLE_TAG).performClick()
        compose.waitForIdle()
        compose.onNodeWithTag(LIVE_SIDEBAR_TAG).assertDoesNotExist()
        assertEquals(844f, compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().width.value, 4f)

        // Toggle sidebar open again -> chat drawer returns on the right.
        compose.onNodeWithTag(LIVE_SIDEBAR_TOGGLE_TAG).performClick()
        compose.waitForIdle()
        compose.onNodeWithTag(LIVE_SIDEBAR_TAG).assertExists()
        compose.onNodeWithContentDescription("直播评论输入框").assertExists()
    }
}
