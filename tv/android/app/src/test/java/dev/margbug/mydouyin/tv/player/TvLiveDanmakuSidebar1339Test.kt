package dev.margbug.mydouyin.tv.player

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.width
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.runMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/**
 * #1339: Android TV Live rooms offer a toggleable split view with live video on the left and a
 * real-time scrolling danmaku/chat sidebar on the right.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-mdpi")
class TvLiveDanmakuSidebar1339Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private var vm: AppViewModel? = null

    @Before
    fun setUp() {
        core.start()
        compose.activity.applicationContext
            .getSharedPreferences(TV_LIVE_DANMAKU_SIDEBAR_PREFS, Context.MODE_PRIVATE)
            .edit()
            .clear()
            .commit()
    }

    @After
    fun tearDown() {
        vm?.let { compose.runMain { it.playback.close() } }
        core.stop()
    }

    private fun douyinLiveSession(id: String = "live:9527") = PlaySession(
        sessionId = "s-$id",
        source = Mode.DOUYIN,
        id = id,
        title = "抖音测试直播间",
        author = "主播甲",
        streamUrl = "",
        isLive = true,
        aspectRatio = 16f / 9f,
        danmaku = DanmakuInfo(
            supported = true,
            mode = DanmakuMode.LIVE,
            wsEndpoint = "/api/v1/danmaku/ws?source=douyin&roomId=9527",
        ),
    )

    private fun vodSession(id: String = "video:100") = PlaySession(
        sessionId = "s-$id",
        source = Mode.BILI,
        id = id,
        title = "普通点播视频",
        streamUrl = "",
        isLive = false,
        aspectRatio = 16f / 9f,
        danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD, endpoint = "/api/v1/danmaku"),
    )

    private fun advanceFrames(count: Int = 4) {
        repeat(count) {
            compose.mainClock.advanceTimeByFrame()
            ShadowLooper.idleMainLooper()
        }
    }

    private fun waitForTag(tag: String, present: Boolean = true) {
        compose.waitUntil(60_000) {
            compose.mainClock.advanceTimeByFrame()
            ShadowLooper.idleMainLooper()
            val exists = compose.onAllNodes(hasTestTag(tag)).fetchSemanticsNodes().isNotEmpty()
            exists == present
        }
    }

    @Test
    fun sidebarSupportWidthAndBoundedBufferRules() {
        assertTrue(supportsTvLiveDanmakuSidebar(douyinLiveSession()))
        assertFalse(supportsTvLiveDanmakuSidebar(vodSession()))
        assertFalse(
            supportsTvLiveDanmakuSidebar(
                douyinLiveSession().copy(danmaku = DanmakuInfo(supported = false, mode = DanmakuMode.LIVE)),
            ),
        )
        assertFalse(supportsTvLiveDanmakuSidebar(null))

        // Width stays in the 26%-30% right sidebar sweet spot (~28%) across TV resolutions.
        assertEquals(268.8f, tvLiveSidebarWidth(960.dp).value, 0.5f)
        assertEquals(358.4f, tvLiveSidebarWidth(1280.dp).value, 0.5f)
        assertEquals(537.6f, tvLiveSidebarWidth(1920.dp).value, 0.5f)

        // Bounded ring buffer keeps only the newest 200 items.
        val flood = (1..250).map { DanmakuItem(text = "弹幕$it", user = "用户$it") }
        val bounded = boundTvLiveDanmakuItems(flood)
        assertEquals(TV_LIVE_DANMAKU_MAX_ITEMS, bounded.size)
        assertEquals("弹幕51", bounded.first().text)
        assertEquals("弹幕250", bounded.last().text)

        // Floating overlay is hidden while sidebar is open unless opted in.
        assertTrue(shouldShowTvLiveFloatingDanmaku(sidebarOpen = false, floatingOverlayWithSidebar = false))
        assertFalse(shouldShowTvLiveFloatingDanmaku(sidebarOpen = true, floatingOverlayWithSidebar = false))
        assertTrue(shouldShowTvLiveFloatingDanmaku(sidebarOpen = true, floatingOverlayWithSidebar = true))

        // Short-feed dock button appears only for live sessions with danmaku.
        val liveButtons = shortFeedButtons(douyinLiveSession(), clean = false, liveSidebarOpen = false)
        assertTrue(liveButtons.any { it.action == DockAction.ToggleLiveDanmakuSidebar && it.text == "弹幕列表" })
        val vodButtons = shortFeedButtons(vodSession(), clean = false, liveSidebarOpen = false)
        assertFalse(vodButtons.any { it.action == DockAction.ToggleLiveDanmakuSidebar })
    }

    @Test
    fun tvLiveLongPlayerTogglesSidebarAndRendersIncomingDanmaku() {
        val vm = core.readyVm(Mode.DOUYIN).also { vm = it }
        val live = douyinLiveSession()
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = true))
            vm.playback.applyOpenedState(live, PlayRequest(live.source, live.id))
            vm.playback.onVideoSize(VideoSize(1920, 1080))
            vm.playback.onFirstFrameRendered()
        }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) }
            }
        }
        waitForTag(TV_LIVE_VIDEO_PANE_TAG)

        // Starts in full-screen live video without sidebar.
        assertEquals(0, compose.onAllNodes(hasTestTag(TV_LIVE_SIDEBAR_TAG)).fetchSemanticsNodes().size)
        assertEquals(960f, compose.onNodeWithTag(TV_LIVE_VIDEO_PANE_TAG).getUnclippedBoundsInRoot().width.value, 1f)
        waitForTag(DANMAKU_LAYER_TAG, present = true)

        // Open TV live control bar (BottomDrawer) and verify the toggle button is visible.
        compose.runMain { vm.onKey(KeyInput(RemoteKey.MENU)) }
        waitForTag(TV_LIVE_SIDEBAR_TOGGLE_TAG, present = true)
        compose.onNodeWithTag(TV_LIVE_SIDEBAR_TOGGLE_TAG).assertIsDisplayed()
        compose.onNodeWithText("弹幕列表").assertIsDisplayed()

        // Toggle sidebar ON: video shrinks to ~72% on the left, sidebar appears on the right (~28%).
        compose.onNodeWithTag(TV_LIVE_SIDEBAR_TOGGLE_TAG).performClick()
        waitForTag(TV_LIVE_SIDEBAR_TAG, present = true)
        waitForTag(TV_LIVE_SIDEBAR_EMPTY_TAG, present = true)
        compose.onNodeWithText("等待直播弹幕…").assertIsDisplayed()

        val videoBounds = compose.onNodeWithTag(TV_LIVE_VIDEO_PANE_TAG).getUnclippedBoundsInRoot()
        val sidebarBounds = compose.onNodeWithTag(TV_LIVE_SIDEBAR_TAG).getUnclippedBoundsInRoot()
        assertEquals(268.8f, sidebarBounds.width.value, 1f)
        assertEquals(960f - 268.8f, videoBounds.width.value, 1f)
        assertEquals(videoBounds.right.value, sidebarBounds.left.value, 1f)

        // Floating danmaku overlay hides cleanly while the sidebar is open by default.
        assertEquals(0, compose.onAllNodes(hasTestTag(DANMAKU_LAYER_TAG)).fetchSemanticsNodes().size)

        // Push real-time live danmaku items and verify they appear in the sidebar list.
        compose.runMain {
            vm.playback.onLiveFrame(
                live.sessionId,
                listOf(
                    DanmakuItem(text = "主播晚上好", user = "小明", badge = "粉丝"),
                    DanmakuItem(text = "666这波操作太秀了", user = "观众B"),
                ),
            )
        }
        waitForTag(TV_LIVE_SIDEBAR_LIST_TAG, present = true)
        compose.onNode(hasText("小明：主播晚上好", substring = true)).assertIsDisplayed()
        compose.onNode(hasText("观众B：666这波操作太秀了", substring = true)).assertIsDisplayed()

        // Push >200 messages and confirm resolveTvLiveDanmakuItems stays bounded to 200.
        compose.runMain {
            val batch = (1..230).map { DanmakuItem(text = "实时消息$it", user = "水友$it") }
            vm.playback.onLiveFrame(live.sessionId, batch)
        }
        advanceFrames()
        val resolved = resolveTvLiveDanmakuItems(vm.playback)
        assertEquals(TV_LIVE_DANMAKU_MAX_ITEMS, resolved.size)
        assertEquals("实时消息230", resolved.last().text)

        // Reopen control bar and toggle sidebar OFF -> back to full-screen live video.
        compose.runMain { vm.onKey(KeyInput(RemoteKey.MENU)) }
        waitForTag(TV_LIVE_SIDEBAR_TOGGLE_TAG, present = true)
        compose.onNodeWithText("收起弹幕列表").assertIsDisplayed()
        compose.onNodeWithTag(TV_LIVE_SIDEBAR_TOGGLE_TAG).performClick()
        waitForTag(TV_LIVE_SIDEBAR_TAG, present = false)
        assertEquals(960f, compose.onNodeWithTag(TV_LIVE_VIDEO_PANE_TAG).getUnclippedBoundsInRoot().width.value, 1f)
        waitForTag(DANMAKU_LAYER_TAG, present = true)
    }

    @Test
    fun nonLiveVodModeDoesNotShowLiveDanmakuSidebarToggle() {
        val vm = core.readyVm(Mode.BILI).also { vm = it }
        val vod = vodSession()
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(vod, PlayRequest(vod.source, vod.id))
            vm.playback.onVideoSize(VideoSize(1920, 1080))
            vm.playback.onFirstFrameRendered()
        }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) }
            }
        }
        waitForTag(TV_LIVE_VIDEO_PANE_TAG)

        // Even in BottomDrawer, VOD mode must not expose the live danmaku sidebar toggle or sidebar.
        compose.runMain { vm.onKey(KeyInput(RemoteKey.MENU)) }
        advanceFrames(6)
        assertEquals(0, compose.onAllNodes(hasTestTag(TV_LIVE_SIDEBAR_TOGGLE_TAG)).fetchSemanticsNodes().size)
        assertEquals(0, compose.onAllNodes(hasTestTag(TV_LIVE_SIDEBAR_TAG)).fetchSemanticsNodes().size)
        assertEquals(0, compose.onAllNodes(hasText("弹幕列表")).fetchSemanticsNodes().size)
    }

    @Test
    fun tvShortFeedLiveRoomSupportsLiveSidebarToggle() {
        val vm = core.readyVm(Mode.DOUYIN).also { vm = it }
        val live = douyinLiveSession("live:8888").copy(isVertical = true, aspectRatio = 9f / 16f)
        compose.runMain {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(live, PlayRequest(live.source, live.id))
            vm.playback.onVideoSize(VideoSize(1080, 1920))
            vm.playback.onFirstFrameRendered()
        }
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                (vm.remote as? RemoteState.ShortFeed)?.let { ShortFeedScreen(vm, it) }
            }
        }
        advanceFrames(4)
        assertEquals(0, compose.onAllNodes(hasTestTag(TV_LIVE_SIDEBAR_TAG)).fetchSemanticsNodes().size)

        // Open ActionDock in TV short feed -> toggle button is present for live rooms.
        compose.runMain { vm.onKey(KeyInput(RemoteKey.MENU)) }
        waitForTag(TV_LIVE_SIDEBAR_TOGGLE_TAG, present = true)
        compose.onNodeWithTag(TV_LIVE_SIDEBAR_TOGGLE_TAG).performClick()
        waitForTag(TV_LIVE_SIDEBAR_TAG, present = true)

        compose.runMain {
            vm.playback.onLiveFrame(live.sessionId, listOf(DanmakuItem(text = "竖屏直播间来了", user = "老铁")))
        }
        waitForTag(TV_LIVE_SIDEBAR_LIST_TAG, present = true)
        compose.onNode(hasText("老铁：竖屏直播间来了", substring = true)).assertIsDisplayed()
    }
}
