package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.runMain
import android.content.pm.ActivityInfo
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalFillsScreen
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.TouchScreenOrientation
import dev.margbug.mydouyin.tv.ui.phone.LongPanelTab
import dev.margbug.mydouyin.tv.ui.phone.OVERVIEW_TAG
import dev.margbug.mydouyin.tv.ui.phone.StageSwipe
import dev.margbug.mydouyin.tv.ui.phone.phoneLongFullscreenRotates
import dev.margbug.mydouyin.tv.ui.phone.phoneLongStageHeight
import dev.margbug.mydouyin.tv.ui.phone.phoneLongTabs
import dev.margbug.mydouyin.tv.ui.phone.stageSwipeFor
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class PhoneLongPlayerTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    private val fills: MutableState<Boolean> = mutableStateOf(false)
    private val liveCommentBodies = java.util.concurrent.CopyOnWriteArrayList<String>()

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl!!
                val path = url.encodedPath
                return when {
                    request.method == "DELETE" -> MockResponse().addHeader("Connection", "close").setBody("{}")
                    path == "/api/v1/settings" -> MockResponse().addHeader("Connection", "close").setBody(request.body.readUtf8())
                    path == "/api/v1/live/comment" -> {
                        liveCommentBodies += request.body.readUtf8()
                        // As Go marshals core.DanmakuItem: mode is a number.
                        MockResponse().addHeader("Connection", "close").setBody("""{"item":{"timeSec":0,"text":"主播好","color":"","mode":1,"size":0,"user":"我"}}""")
                    }
                    path.endsWith("/comments") -> {
                        val mode = path.removePrefix("/api/v1/modes/").substringBefore('/')
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentPage(listOf(Comment("c-$mode", author = "观众", text = "评论-$mode")))))
                    }
                    path.endsWith("/detail") -> MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(detailFor(path.removePrefix("/api/v1/modes/").substringBefore('/'))))
                    else -> MockResponse().addHeader("Connection", "close").setResponseCode(404)
                }
            }
        }
        server.start()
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
        vm.playback.close()
        server.shutdown()
    }

    private fun detailFor(mode: String): Detail = when (mode) {
        "bili" -> Detail(
            card = MediaCard(
                Mode.BILI, "BV1", title = "B站长视频",
                extra = buildJsonObject {
                    put("viewCount", JsonPrimitive("12.3万"))
                    put("coinCount", JsonPrimitive(321))
                    put("authorFans", JsonPrimitive("8万粉丝"))
                },
            ),
            tags = listOf("科技"),
            related = listOf(MediaCard(Mode.BILI, "BVrel", title = "相关视频甲", author = "UP乙")),
        )
        "renren" -> Detail(card = MediaCard(Mode.RENREN, "rr1", title = "美剧"), year = "2024", actors = listOf("主演甲"))
        else -> Detail()
    }

    private fun waitFor(condition: () -> Boolean) = compose.awaitMain { condition() }

    private fun open(session: PlaySession, video: VideoSize? = VideoSize(1280, 720), live: Boolean = false) {
        if (vm.remote !is RemoteState.LongPlayer) vm.intent(UiIntent.PlayLong(live = live))
        vm.playback.applyOpenedState(session, PlayRequest(session.source, session.id))
        video?.let(vm.playback::onVideoSize)
    }

    private fun render() {
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false, LocalFillsScreen provides fills) {
                MyDouyinTvTheme(Color(0xFFFB7299)) {
                    (vm.remote as? RemoteState.LongPlayer)?.let { LongPlayerScreen(vm, it) }
                }
            }
        }
    }

    private fun session(source: Mode, id: String, vararg episodes: Episode, actions: PlayActions = PlayActions()) =
        PlaySession("s-$id", source, id, title = "标题-$id", author = "作者-$id", authorId = "u-$id", streamUrl = "", episodes = episodes.toList(), actions = actions)

    @Test @Config(qualifiers = "w844dp-h412dp-land-xhdpi")
    fun landscapeLockExitsToDetailsAndCanReenterWithoutRotating() {
        vm.chooseTouchOrientation(TouchScreenOrientation.LANDSCAPE)
        open(session(Mode.BILI, "BV1"))
        render()
        repeat(2) {
            compose.onAllNodesWithContentDescription("退出全屏").onLast().performClick()
            compose.onNodeWithTag(OVERVIEW_TAG).assertExists()
            compose.runMain {
                assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation)
            }
            compose.onNodeWithContentDescription("全屏").performClick()
            compose.onNodeWithTag(OVERVIEW_TAG).assertDoesNotExist()
        }
    }

    @Test @Config(qualifiers = "w844dp-h412dp-land-xhdpi")
    fun autoExitsLandscapeFullscreenToPortrait() = exitToPortrait(TouchScreenOrientation.AUTO)

    @Test @Config(qualifiers = "w844dp-h412dp-land-xhdpi")
    fun portraitLockReturnsToPortraitAfterManualFullscreen() = exitToPortrait(TouchScreenOrientation.PORTRAIT)

    private fun exitToPortrait(pref: TouchScreenOrientation) {
        vm.chooseTouchOrientation(pref)
        open(session(Mode.BILI, "BV1"))
        vm.playback.manualLandscape = true
        render()
        compose.runMain { assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation) }
        compose.onAllNodesWithContentDescription("退出全屏").onLast().performClick()
        compose.runMain { assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT, compose.activity.requestedOrientation) }
    }

    @Test fun opensInPortraitAndOnlyTheFullscreenButtonTurnsALandscapeVideo() {
        open(session(Mode.BILI, "BV1"))
        render()
        compose.runMain {
            assertTrue(vm.remote is RemoteState.LongPlayer)
            // No auto-landscape on entry: the activity keeps the orientation it had.
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED, compose.activity.requestedOrientation)
        }
        compose.onNodeWithTag(OVERVIEW_TAG).assertExists()
        compose.onNodeWithContentDescription("全屏").performClick()
        compose.runMain {
            assertEquals(true, vm.playback.manualLandscape)
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation)
            assertFalse("a landscape video turns the phone instead of filling in place", fills.value)
        }
    }

    @Test fun verticalVideoFillsTheScreenInPlaceAndBackLeavesFullscreenFirst() {
        open(session(Mode.BILI, "BVv"), VideoSize(720, 1280))
        render()
        compose.onNodeWithContentDescription("全屏").performClick()
        compose.runMain {
            assertTrue(fills.value)
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED, compose.activity.requestedOrientation)
        }
        compose.onNodeWithTag(OVERVIEW_TAG).assertDoesNotExist()
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.runMain {
            assertFalse(fills.value)
            assertTrue("back leaves fullscreen before it closes the player", vm.remote is RemoteState.LongPlayer)
        }
    }

    @Test fun commentsTabIsOpenForBilibiliYoutubeAndRenrenOnly() {
        fun tabs(source: Mode, live: Boolean = false) = phoneLongTabs(PlaySession("s", source, "x", streamUrl = "", isLive = live))
        assertEquals(listOf(LongPanelTab.OVERVIEW, LongPanelTab.COMMENTS), tabs(Mode.BILI))
        assertEquals(listOf(LongPanelTab.OVERVIEW, LongPanelTab.COMMENTS), tabs(Mode.YOUTUBE))
        assertEquals(listOf(LongPanelTab.OVERVIEW, LongPanelTab.COMMENTS), tabs(Mode.RENREN))
        assertEquals(listOf(LongPanelTab.OVERVIEW), tabs(Mode.TVBOX))
        assertEquals(listOf(LongPanelTab.OVERVIEW, LongPanelTab.CHAT), tabs(Mode.LIVE, live = true))

        open(session(Mode.YOUTUBE, "v-youtube"))
        render()
        for (source in listOf(Mode.YOUTUBE, Mode.RENREN)) {
            if (source != Mode.YOUTUBE) compose.runMain { open(session(source, "v-${source.id}")) }
            compose.onNodeWithText("评论").performClick()
            waitFor { compose.onAllNodes(hasText("评论-${source.id}")).fetchSemanticsNodes().isNotEmpty() }
            compose.onNodeWithText("简介").performClick()
        }
    }

    @Test fun overviewFollowsTheSite() {
        open(session(Mode.BILI, "BV1", actions = PlayActions(canFollow = true, canLike = true)))
        render()
        waitFor { compose.onAllNodes(hasText("321")).fetchSemanticsNodes().isNotEmpty() }
        listOf("+ 关注", "8万粉丝", "三连", "点赞").forEach { compose.onNodeWithText(it, substring = true).assertExists() }
        compose.onNodeWithTag(OVERVIEW_TAG).performScrollToNode(hasText("相关视频甲"))

        compose.runMain { open(session(Mode.YOUTUBE, "yt1", actions = PlayActions(canFollow = true))) }
        listOf("订阅", "双语字幕", "画质").forEach { compose.onNodeWithText(it).assertExists() }

        compose.runMain {
            open(session(Mode.RENREN, "rr1", Episode(0), Episode(1), Episode(2), actions = PlayActions(canCollect = true)), VideoSize(1920, 1080))
        }
        waitFor { compose.onAllNodes(hasText("主演：主演甲")).fetchSemanticsNodes().isNotEmpty() }
        listOf("+ 追剧", "选集 (3)", "全部 ›").forEach { compose.onNodeWithText(it).assertExists() }
        compose.onNodeWithText("全部 ›").performClick()
        compose.onNodeWithText("共 3 集").assertExists()
    }

    @Test @Config(qualifiers = "w844dp-h412dp-land-xhdpi")
    fun liveBackRevealsRoomControlsUnderLandscapeLock() {
        vm.chooseTouchOrientation(TouchScreenOrientation.LANDSCAPE)
        open(session(Mode.LIVE, "douyin:123456").copy(isLive = true), live = true)
        render()
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithTag(OVERVIEW_TAG).performScrollToNode(hasText("刷新重连"))
        compose.onNodeWithText("刷新重连").assertExists()
        compose.runMain {
            assertTrue(vm.remote is RemoteState.LongPlayer)
            assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, compose.activity.requestedOrientation)
        }
    }

    @Test fun liveRoomShowsLayoutSwitcherAndChatFeed() {
        val live = PlaySession(
            "s-live", Mode.LIVE, "room1", title = "直播间", author = "主播", streamUrl = "", isLive = true,
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.LIVE),
        )
        // The danmaku canvas redraws every frame; the chat list is what this checks.
        vm.updateSettings { it.copy(danmakuEnabled = false) }
        open(live, live = true)
        render()
        listOf("单屏", "1+2", "2×2", "刷新重连").forEach { compose.onNodeWithText(it).assertExists() }
        compose.runMain { vm.playback.onLiveFrame("s-live", listOf(DanmakuItem(text = "主播好", user = "路人", badge = "粉丝团"))) }
        compose.onNodeWithText("弹幕").performClick()
        compose.onNodeWithText("主播好").assertExists()
        compose.onNodeWithText("粉丝团").assertExists()
    }

    private fun signInDouyin(on: Boolean) {
        AppViewModel::class.java.getDeclaredMethod("setAuth", AuthStatus::class.java).apply {
            isAccessible = true
            invoke(vm, AuthStatus(mapOf("douyin" to AuthModeStatus(signedIn = on))))
        }
    }

    @Test fun douyinLiveRoomSendsACommentIntoItsChatOnce() {
        val live = PlaySession(
            "s-dy", Mode.LIVE, "douyin:123456", title = "抖音直播", streamUrl = "", isLive = true,
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.LIVE),
        )
        vm.updateSettings { it.copy(danmakuEnabled = false) }
        signInDouyin(true)
        open(live, live = true)
        render()
        compose.onNodeWithText("弹幕").performClick()
        compose.onNodeWithContentDescription("直播评论输入框").performTextInput("  主播好 ")
        compose.onNodeWithText("发送").performClick()
        waitFor { vm.playback.liveChatItems.isNotEmpty() }
        assertEquals(1, liveCommentBodies.size)
        val body = CoreJson.parseToJsonElement(liveCommentBodies.single()).toString()
        assertEquals("""{"source":"live","id":"douyin:123456","text":"主播好"}""", body)
        assertEquals(listOf("我" to "主播好"), vm.playback.liveChatItems.map { it.user to it.text })
        compose.onNodeWithText("我：").assertExists()

        // The room's own echo of the comment is left out once; the next one like it is someone else's.
        compose.runMain { vm.playback.onLiveFrame("s-dy", listOf(DanmakuItem(text = "主播好", user = "我"), DanmakuItem(text = "欢迎", user = "甲"))) }
        assertEquals(listOf("主播好", "欢迎"), vm.playback.liveChatItems.map { it.text })
        compose.runMain { vm.playback.onLiveFrame("s-dy", listOf(DanmakuItem(text = "主播好", user = "乙"))) }
        assertEquals(listOf("主播好", "欢迎", "主播好"), vm.playback.liveChatItems.map { it.text })
    }

    @Test fun commentFieldOnlyForASignedInDouyinRoom() {
        vm.updateSettings { it.copy(danmakuEnabled = false) }
        signInDouyin(true)
        open(PlaySession("s-hy", Mode.LIVE, "huya:660000", streamUrl = "", isLive = true), live = true)
        render()
        compose.onNodeWithText("弹幕").performClick()
        compose.onNodeWithContentDescription("直播评论输入框").assertDoesNotExist()
        compose.runMain {
            signInDouyin(false)
            open(PlaySession("s-dy2", Mode.LIVE, "douyin:123456", streamUrl = "", isLive = true), live = true)
        }
        compose.onNodeWithText("弹幕").performClick()
        compose.onNodeWithContentDescription("直播评论输入框").assertDoesNotExist()
        compose.runMain { signInDouyin(true) }
        compose.onNodeWithContentDescription("直播评论输入框").assertExists()
    }

    @Test fun danmakuBlockWordsReachTheSchedulerWithoutDroppingBullets() {
        vm.updateSettings { it.copy(danmakuBlock = listOf("剧透")) }
        val live = PlaySession(
            "s-block", Mode.LIVE, "room2", streamUrl = server.url("/live").toString(), isLive = true,
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.LIVE),
        )
        vm.intent(UiIntent.PlayLong(live = true))
        vm.playback.open(live, PlayRequest(Mode.LIVE, "room2"))
        val pb = vm.playback
        assertTrue(pb.danmaku.isBlocked("前方剧透预警"))

        pb.onLiveFrame("s-block", listOf(DanmakuItem(text = "前方剧透预警"), DanmakuItem(text = "好看", user = "甲")), nowMs = 10_000)
        assertEquals(listOf("好看"), pb.liveChatItems.map { it.text })
        assertEquals("both lines reach the scheduler; blocking happens when they fly", 2, pb.danmaku.entryCount)
        assertEquals(listOf("好看"), pb.danmaku.tick(10_000).map { it.text })
        pb.onLiveFrame("other-session", listOf(DanmakuItem(text = "旧房间")), nowMs = 10_000)
        assertEquals(1, pb.liveChatItems.size)

        pb.onLiveFrame("s-block", List(100) { DanmakuItem(text = "刷屏$it") }, nowMs = 11_000)
        assertEquals(PlaybackController.MAX_LIVE_CHAT, pb.liveChatItems.size)
        assertEquals("刷屏99", pb.liveChatItems.last().text)

        // Editing the words mid-stream reaches the playing room (no composition runs here, so the
        // test sends the snapshot notifications Compose's global snapshot manager sends in the app).
        vm.updateSettings { it.copy(danmakuBlock = emptyList()) }
        waitFor {
            Snapshot.sendApplyNotifications()
            !pb.danmaku.isBlocked("前方剧透预警")
        }
    }

    @Test fun backgroundVideoAudioKeepsAVideoAliveOnlyWhenAsked() {
        val vod = PlaySession("s-bg", Mode.BILI, "BVbg", streamUrl = server.url("/video.mp4").toString(), streamType = "mp4")
        vm.intent(UiIntent.PlayLong(live = false))
        vm.playback.open(vod, PlayRequest(Mode.BILI, "BVbg"))
        assertFalse(vm.playback.shouldKeepAliveOnSuspend())
        vm.playback.backgroundVideoAudio = true
        assertTrue(vm.playback.shouldKeepAliveOnSuspend())
        vm.playback.suspend()
        assertTrue("the player keeps playing sound in the background", vm.playback.player != null)
        vm.playback.resume()
        vm.playback.backgroundVideoAudio = false
        vm.playback.suspend()
        assertTrue("without it a video frees its decoder as before", vm.playback.player == null)
    }

    @Test fun stageGeometryAndSwipesMatchIos() {
        // 16:9 is an exact 16:9 stage; vertical grows up to 56% of the screen.
        assertEquals(412.dp * (9f / 16f), phoneLongStageHeight(412.dp, 844.dp, 16f / 9f, grid = false))
        assertEquals(844.dp * 0.56f, phoneLongStageHeight(412.dp, 844.dp, 9f / 16f, grid = false))
        assertEquals(412.dp * (9f / 16f) + 96.dp, phoneLongStageHeight(412.dp, 844.dp, 16f / 9f, grid = true))
        assertTrue(phoneLongFullscreenRotates(16f / 9f, 412))
        assertFalse("vertical video fills in place", phoneLongFullscreenRotates(9f / 16f, 412))
        assertFalse("tablets fill in place", phoneLongFullscreenRotates(16f / 9f, 800))
        assertEquals(StageSwipe.ENTER_FULLSCREEN, stageSwipeFor(fullscreen = false, dyDp = -60f))
        assertEquals(StageSwipe.DISMISS, stageSwipeFor(fullscreen = false, dyDp = 80f))
        assertEquals(StageSwipe.EXIT_FULLSCREEN, stageSwipeFor(fullscreen = true, dyDp = 70f))
        assertEquals(StageSwipe.NONE, stageSwipeFor(fullscreen = true, dyDp = -80f))
    }

}
