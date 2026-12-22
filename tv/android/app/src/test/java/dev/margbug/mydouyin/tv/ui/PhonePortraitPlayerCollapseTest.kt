package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.LongPlayerScreen
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.LONG_PANEL_TAB_BAR_TAG
import dev.margbug.mydouyin.tv.ui.phone.LONG_PANEL_TAG
import dev.margbug.mydouyin.tv.ui.phone.LONG_PORTRAIT_GRABBER_TAG
import dev.margbug.mydouyin.tv.ui.phone.LONG_STAGE_TAG
import dev.margbug.mydouyin.tv.ui.phone.PHONE_LIVE_LAYOUT_PREFS
import dev.margbug.mydouyin.tv.ui.phone.phoneLongCollapsedStageHeight
import dev.margbug.mydouyin.tv.ui.phone.phoneLongStageHeight
import dev.margbug.mydouyin.tv.ui.phone.resolvePortraitCollapseTarget
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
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
class PhonePortraitPlayerCollapseTest {

    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    private val fills: MutableState<Boolean> = mutableStateOf(false)

    @Before
    fun setUp() {
        val app = RuntimeEnvironment.getApplication()
        app.getSharedPreferences(PHONE_LIVE_LAYOUT_PREFS, Context.MODE_PRIVATE).edit().clear().commit()
        val comments = (1..25).map { idx ->
            Comment(id = "c-$idx", author = "观众$idx", text = "竖屏测试评论内容第 $idx 条，用来撑起足够长的列表高度", timeText = "刚刚")
        }
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    path == "/api/v1/settings" -> MockResponse()
                        .addHeader("Connection", "close")
                        .setBody(request.body.readUtf8())
                    path.endsWith("/comments") -> MockResponse()
                        .addHeader("Connection", "close")
                        .setBody(CoreJson.encodeToString(CommentPage(items = comments, total = comments.size.toLong())))
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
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
        vm.updateSettings { it.copy(danmakuEnabled = false) }
    }

    @After
    fun tearDown() {
        vm.playback.close()
        server.shutdown()
    }

    private fun openSession(
        id: String,
        source: Mode = Mode.BILI,
        live: Boolean = false,
        videoSize: VideoSize = VideoSize(1080, 1920),
    ) {
        val session = PlaySession(
            sessionId = "s-$id",
            source = source,
            id = id,
            title = "测试视频 $id",
            author = "测试作者",
            streamUrl = "",
            isLive = live,
            isVertical = videoSize.height > videoSize.width,
            danmaku = DanmakuInfo(supported = true, mode = if (live) DanmakuMode.LIVE else DanmakuMode.VOD),
        )
        if (vm.remote !is RemoteState.LongPlayer) vm.intent(UiIntent.PlayLong(live = live))
        vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id))
        vm.playback.onVideoSize(videoSize)
        if (live) {
            vm.playback.onLiveFrame(
                session.sessionId,
                (1..20).map { DanmakuItem(text = "竖屏直播弹幕 #$it", user = "水友$it") },
            )
        }
    }

    private fun render() {
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false, LocalFillsScreen provides fills) {
                MyDouyinTvTheme(Color(0xFFFB7299)) {
                    (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) }
                }
            }
        }
        compose.waitForIdle()
    }

    @Test
    fun resolveCollapseTargetRespectsVelocityAndMidpoint() {
        assertEquals(1f, resolvePortraitCollapseTarget(0.2f, -600f), 0.001f)
        assertEquals(0f, resolvePortraitCollapseTarget(0.8f, 600f), 0.001f)
        assertEquals(1f, resolvePortraitCollapseTarget(0.55f, 0f), 0.001f)
        assertEquals(0f, resolvePortraitCollapseTarget(0.45f, 0f), 0.001f)
    }

    @Test
    fun portraitVideoCollapsesViaTabBarDragPreservesAcrossTabsAndResetsOnVideoSwitch() {
        openSession(id = "BVportrait1", source = Mode.BILI, videoSize = VideoSize(1080, 1920))
        render()

        val expandedExpected = phoneLongStageHeight(412.dp, 844.dp, 1080f / 1920f, grid = false)
        val collapsedExpected = phoneLongCollapsedStageHeight(412.dp)
        assertTrue(expandedExpected > collapsedExpected + 8.dp)

        compose.onNodeWithTag(LONG_PORTRAIT_GRABBER_TAG).assertExists()
        val initialStage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        assertEquals(expandedExpected.value, initialStage.height.value, 4f)

        // Drag tab bar upward to collapse portrait stage down to 16:9
        compose.onNodeWithTag(LONG_PANEL_TAB_BAR_TAG).performTouchInput {
            swipe(start = center, end = Offset(centerX, centerY - 600f), durationMillis = 200)
        }
        compose.waitForIdle()

        val collapsedStage = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        assertEquals(collapsedExpected.value, collapsedStage.height.value, 4f)

        // Switch to 评论 tab -> collapsed height must be preserved
        compose.onNodeWithText("评论", substring = true).performClick()
        compose.waitForIdle()
        val stageAfterTabSwitch = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        assertEquals(collapsedExpected.value, stageAfterTabSwitch.height.value, 4f)

        // Switch to a different video -> collapse progress resets back to expanded
        openSession(id = "BVportrait2", source = Mode.BILI, videoSize = VideoSize(1080, 1920))
        compose.waitForIdle()
        val stageAfterVideoSwitch = compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot()
        assertEquals(expandedExpected.value, stageAfterVideoSwitch.height.value, 4f)
    }

    @Test
    fun nestedScrollOnCommentsPanelCollapsesAndExpandsPortraitStage() {
        openSession(id = "BVnested1", source = Mode.BILI, videoSize = VideoSize(1080, 1920))
        render()

        compose.onNodeWithText("评论", substring = true).performClick()
        compose.awaitMain {
            runCatching { compose.onNodeWithText("观众1", substring = true).fetchSemanticsNode() }.isSuccess
        }

        val expandedExpected = phoneLongStageHeight(412.dp, 844.dp, 1080f / 1920f, grid = false)
        val collapsedExpected = phoneLongCollapsedStageHeight(412.dp)
        assertEquals(expandedExpected.value, compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().height.value, 4f)

        // Swipe up on the comments LazyColumn inside LONG_PANEL_TAG -> PreScroll collapses stage
        compose.onNodeWithTag(LONG_PANEL_TAG).performTouchInput {
            swipe(start = Offset(centerX, centerY), end = Offset(centerX, top + 20f), durationMillis = 220)
        }
        compose.waitForIdle()
        assertEquals(collapsedExpected.value, compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().height.value, 4f)

        // Scroll back to the top of comments, then pull down at the top -> PostScroll expands stage back to full portrait height
        compose.onNodeWithTag(LONG_PANEL_TAG).performTouchInput {
            swipe(start = Offset(centerX, top + 240f), end = Offset(centerX, bottom - 40f), durationMillis = 220)
        }
        compose.waitForIdle()
        if (compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().height < expandedExpected - 4.dp) {
            compose.onNodeWithTag(LONG_PANEL_TAG).performTouchInput {
                swipe(start = Offset(centerX, top + 240f), end = Offset(centerX, bottom - 40f), durationMillis = 220)
            }
            compose.waitForIdle()
        }
        assertEquals(expandedExpected.value, compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().height.value, 4f)
    }

    @Test
    fun verticalLiveRoomSupportsPortraitCollapse() {
        openSession(id = "live-vertical-1", source = Mode.LIVE, live = true, videoSize = VideoSize(1080, 1920))
        render()

        val expandedExpected = phoneLongStageHeight(412.dp, 844.dp, 1080f / 1920f, grid = false)
        val collapsedExpected = phoneLongCollapsedStageHeight(412.dp)

        compose.onNodeWithTag(LONG_PORTRAIT_GRABBER_TAG).assertExists()
        assertEquals(expandedExpected.value, compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().height.value, 4f)

        compose.onNodeWithTag(LONG_PANEL_TAB_BAR_TAG).performTouchInput {
            swipe(start = center, end = Offset(centerX, centerY - 600f), durationMillis = 200)
        }
        compose.waitForIdle()
        assertEquals(collapsedExpected.value, compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().height.value, 4f)
    }

    @Test
    fun landscapeVideoHidesGrabberAndDoesNotCollapse() {
        openSession(id = "BVlandscape1", source = Mode.BILI, videoSize = VideoSize(1920, 1080))
        render()

        val expected = phoneLongCollapsedStageHeight(412.dp)
        compose.onNodeWithTag(LONG_PORTRAIT_GRABBER_TAG).assertDoesNotExist()
        assertEquals(expected.value, compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().height.value, 4f)

        compose.onNodeWithTag(LONG_PANEL_TAB_BAR_TAG).performTouchInput {
            swipe(start = center, end = Offset(centerX, centerY - 400f), durationMillis = 200)
        }
        compose.waitForIdle()
        assertEquals(expected.value, compose.onNodeWithTag(LONG_STAGE_TAG).getUnclippedBoundsInRoot().height.value, 4f)
    }
}
