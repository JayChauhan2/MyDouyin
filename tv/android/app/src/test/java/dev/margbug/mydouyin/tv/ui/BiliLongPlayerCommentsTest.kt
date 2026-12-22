package dev.margbug.mydouyin.tv.ui

import android.content.ClipboardManager
import android.content.Context
import android.graphics.Bitmap
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.test.swipeUp
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CommentReply
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.image.CoverImages
import dev.margbug.mydouyin.tv.player.DrawerTab
import dev.margbug.mydouyin.tv.player.drawerTabs
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [26], qualifiers = "w960dp-h540dp-land-xhdpi")
class BiliLongPlayerCommentsTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val commentRequests = CopyOnWriteArrayList<Pair<String, String>>()
    private val replyRequests = CopyOnWriteArrayList<Pair<String, String>>()

    @Before
    fun setUp() {
        commentRequests.clear()
        replyRequests.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                if (url.encodedPath.endsWith("/comments") && url.queryParameter("id") == "BVphotos") {
                    val photos = listOf("one", "two").map { server.url("/api/v1/image?url=$it").toString() }
                    val reply = CommentReply("作者", images = photos.take(1))
                    val comment = Comment("1", author = "观众", images = photos, replies = listOf(reply))
                    return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentPage(listOf(comment))))
                }
                return when (url.encodedPath) {
                    "/api/v1/image" -> {
                        val png = Buffer()
                        Bitmap.createBitmap(16, 16, Bitmap.Config.ARGB_8888).apply {
                            eraseColor(if (url.queryParameter("url") == "one") android.graphics.Color.RED else android.graphics.Color.GREEN)
                            compress(Bitmap.CompressFormat.PNG, 100, png.outputStream())
                        }
                        MockResponse().addHeader("Connection", "close").setHeader("Content-Type", "image/png").setBody(png)
                    }
                    "/api/v1/modes/douyin/comments" -> {
                        val page = if (url.queryParameter("id") == "empty") CommentPage() else
                            CommentPage(listOf(Comment("short", text = "短视频评论")))
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(page))
                    }
                    "/api/v1/modes/bili/comments" -> {
                        val id = url.queryParameter("id").orEmpty()
                        val cursor = url.queryParameter("cursor").orEmpty()
                        val replyId = url.queryParameter("replyId").orEmpty()
                        if (replyId.isNotEmpty()) {
                            replyRequests.add(replyId to cursor)
                            val page = if (cursor.isEmpty()) CommentPage(
                                listOf(Comment("r1", author = "观众", text = "说得对"), Comment("r2", author = "二楼", text = "楼中楼", replyTo = "观众")),
                                nextCursor = "r-next", hasMore = true,
                            ) else CommentPage(listOf(Comment("r3", author = "三楼", text = "第二页回复")))
                            return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(page))
                        }
                        commentRequests.add(id to cursor)
                        val page = if (cursor.isEmpty()) {
                            CommentPage(
                                items = listOf(
                                    Comment(
                                        id = "$id-1", author = "热评一号", text = "热评内容-$id-1", timeText = "2026-12-11 10:00",
                                        avatar = server.url("/api/v1/image?url=one").toString(),
                                        likeCount = 120, replyCount = 5, replies = listOf(CommentReply("观众", "说得对")),
                                    ),
                                    Comment(id = "$id-2", author = "热评二号", text = "热评内容-$id-2", timeText = "2026-12-11 10:05", likeCount = 88, replyCount = 2),
                                ),
                                nextCursor = "next-$id-2",
                                hasMore = true,
                            )
                        } else {
                            CommentPage(
                                items = listOf(
                                    Comment(id = "$id-2", author = "热评二号", text = "重复评论应去重", timeText = "2026-12-11 10:05", likeCount = 88, replyCount = 2),
                                    Comment(id = "$id-3", author = "翻页评论", text = "第二页评论-$id", timeText = "2026-12-11 10:10", likeCount = 19, replyCount = 1),
                                ),
                                nextCursor = "",
                                hasMore = false,
                            )
                        }
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(CoreJson.encodeToString(page))
                    }
                    "/api/v1/play" -> {
                        val req = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                        if (req.routeId == "season") {
                            val season = PlaySession(
                                "season", Mode.BILI, req.id, streamUrl = server.url("/video.mp4").toString(),
                                episodes = listOf(Episode(0, "BVfirst"), Episode(1, req.id, ref = 11)),
                                currentEpisodeIndex = if (req.episodeId == "11") 1 else 0,
                            )
                            return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(season))
                        }
                        val nextSession = PlaySession(
                            sessionId = "s-bili-${req.id}-${req.episodeIndex}",
                            source = Mode.BILI,
                            id = req.id,
                            title = "番剧测试",
                            streamUrl = server.url("/video.mp4").toString(),
                            episodes = listOf(
                                Episode(index = 0, id = "ep101", title = "第1话"),
                                Episode(index = 1, id = "ep102", title = "第2话"),
                            ),
                            currentEpisodeIndex = req.episodeIndex,
                            qualities = listOf(QualityOption("80", "1080P", active = true)),
                        )
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(CoreJson.encodeToString(nextSession))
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
    }

    private fun createReadyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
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
        val setCore = AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }
        setCore.isAccessible = true
        setCore.invoke(vm, CoreUi.Ready)
        return vm
    }

    private fun pumpFrames() {
        repeat(4) {
            ShadowLooper.idleMainLooper()
            composeRule.waitForIdle()
        }
    }

    private fun waitForCondition(predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!predicate() && System.currentTimeMillis() < deadline) {
            Thread.sleep(15)
            ShadowLooper.idleMainLooper()
            composeRule.waitForIdle()
        }
    }

    @Test
    fun switchingFromPartsToSeasonKeepsVideoAndPosition() {
        val vm = createReadyVm()
        val session = PlaySession(
            "parts", Mode.BILI, "BVsecond", streamUrl = server.url("/video.mp4").toString(),
            episodes = listOf(Episode(0, "11", ref = 11)),
        )
        vm.intent(UiIntent.PlayLong(live = false))
        vm.playback.applyOpenedState(session, PlayRequest(Mode.BILI, session.id), startAtSec = 48)
        vm.switchRoute("season")
        waitForCondition { vm.playback.session?.sessionId == "season" }
        assertEquals(1, vm.playback.session?.currentEpisodeIndex)
        assertEquals(48_000L, vm.playback.positionMs())
    }

    @Test
    fun drawerTabsAndCommentTargetIdCoverBiliVodPgcAndExcludeLive() {
        val biliVod = PlaySession(
            sessionId = "s-vod",
            source = Mode.BILI,
            id = "BV1xx411c7mD",
            streamUrl = "http://127.0.0.1/v.mp4",
            episodes = listOf(Episode(0, "11", "P1")),
        )
        assertTrue(DrawerTab.COMMENTS in drawerTabs(biliVod))
        assertEquals("BV1xx411c7mD", commentTargetId(biliVod))

        val biliPgc = PlaySession(
            sessionId = "s-pgc",
            source = Mode.BILI,
            id = "ss33",
            streamUrl = "http://127.0.0.1/pgc.mp4",
            episodes = listOf(Episode(0, "ep101", "第1话"), Episode(1, "ep102", "第2话")),
            currentEpisodeIndex = 1,
        )
        assertTrue(DrawerTab.COMMENTS in drawerTabs(biliPgc))
        assertEquals("ep102", commentTargetId(biliPgc))

        val biliLive = PlaySession(
            sessionId = "s-live",
            source = Mode.BILI,
            id = "live:123",
            isLive = true,
            streamUrl = "http://127.0.0.1/live.flv",
        )
        assertFalse(DrawerTab.COMMENTS in drawerTabs(biliLive))

        val tvboxVod = PlaySession(
            sessionId = "s-tvbox",
            source = Mode.TVBOX,
            id = "movie-1",
            streamUrl = "http://127.0.0.1/m.mp4",
        )
        assertFalse(DrawerTab.COMMENTS in drawerTabs(tvboxVod))

        val merged = mergeCommentPage(
            CommentPage(items = listOf(Comment(id = "c1", text = "a")), nextCursor = "cur2", hasMore = true),
            CommentPage(items = listOf(Comment(id = "c1", text = "dup"), Comment(id = "c2", text = "b")), nextCursor = "cur2", hasMore = true),
        )
        assertEquals(listOf("c1", "c2"), merged.items.map { it.id })
        assertFalse("identical nextCursor must stop pagination", merged.hasMore)
    }

    @Test
    fun tvBiliLongPlayerLoadsPaginatedCommentsAndResetsOnSessionSwitch() {
        val vm = createReadyVm()
        val pgcEp1 = PlaySession(
            sessionId = "s-bili-ss33-0",
            source = Mode.BILI,
            id = "ss33",
            title = "番剧测试",
            streamUrl = server.url("/video.mp4").toString(),
            episodes = listOf(
                Episode(index = 0, id = "ep101", title = "第1话"),
                Episode(index = 1, id = "ep102", title = "第2话"),
            ),
            currentEpisodeIndex = 0,
            qualities = listOf(QualityOption("80", "1080P", active = true)),
            actions = PlayActions(canLike = true, commentCount = 56),
        )

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(pgcEp1, PlayRequest(Mode.BILI, "ss33", episodeIndex = 0, episodeId = "ep101"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()

        assertEquals(LongPhase.BottomDrawer, (vm.remote as? RemoteState.LongPlayer)?.phase)
        composeRule.onNode(hasText("评论 56") and hasClickAction()).performClick()

        // First page loads immediately; because only 2 items fit in viewport, scroll-bottom auto-loads page 2 as well.
        waitForCondition {
            val items = vm.comments?.load?.valueOrNull?.items.orEmpty()
            items.size >= 3
        }
        pumpFrames()

        assertEquals(listOf("ep101" to "", "ep101" to "next-ep101-2"), commentRequests.toList())
        composeRule.onNodeWithText("复制全部评论").assertDoesNotExist()
        composeRule.onNodeWithText("复制").assertDoesNotExist()
        composeRule.onNodeWithText("热评内容-ep101-1").assertExists()
        composeRule.onNode(hasScrollToIndexAction() and hasAnyDescendant(hasText("热评内容-ep101-1")))
            .performScrollToNode(hasText("第二页评论-ep101")) // the 上下键 row above leaves room for two
        composeRule.onNodeWithText("第二页评论-ep101").assertExists()

        // Close drawer and switch episode to ep102 -> onSessionResolved must reset comments state to null.
        composeRule.runOnIdle {
            vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN))
            vm.playEpisode(1)
        }
        waitForCondition { vm.playback.session?.currentEpisodeIndex == 1 }
        pumpFrames()
        assertNull("switching session must reset comments state", vm.comments)

        // Reopen drawer on comments tab -> must load ep102 comments without stale ep101 items.
        composeRule.runOnIdle { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.onNode(hasText("评论", substring = true) and hasClickAction()).performClick()
        waitForCondition {
            vm.comments?.load?.valueOrNull?.items?.any { it.id == "ep102-1" } == true
        }
        pumpFrames()
        composeRule.onNodeWithText("热评内容-ep102-1").assertExists()
        assertFalse(vm.comments?.load?.valueOrNull?.items.orEmpty().any { it.id.startsWith("ep101-") })
    }

    @Test
    @Config(qualifiers = "w412dp-h844dp-port-xhdpi")
    fun touchCopiesSingleCommentAndLoadedPagesWithOnlyExpandedReplies() {
        val vm = createReadyVm()
        val session = PlaySession(
            sessionId = "copy", source = Mode.BILI, id = "BV123", streamUrl = server.url("/video.mp4").toString(),
            actions = PlayActions(commentCount = 12),
        )
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(Mode.BILI, session.id), startAtSec = 0)
        }
        // The phone long player shows comments inline in its 评论 tab; a long press offers the comments
        // sheet's 复制 / 复制全部评论, as the old touch drawer did.
        composeRule.onNode(hasText("评论 12") and hasClickAction()).performClick()
        waitForCondition { composeRule.onAllNodes(hasText("第二页评论-BV123", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        val clipboard = RuntimeEnvironment.getApplication().getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        fun copied() = clipboard.primaryClip?.getItemAt(0)?.text?.toString()
        val hot = composeRule.onNodeWithText("热评内容-BV123-1", substring = true)
        hot.performTouchInput { down(center) }
        composeRule.mainClock.advanceTimeBy(1_000)
        hot.performTouchInput { up() }
        composeRule.onNodeWithText("复制").performTouchInput { click() }
        assertEquals("热评内容-BV123-1", copied())
        val first = "热评一号：热评内容-BV123-1"
        val rest = "\n\n热评二号：热评内容-BV123-2\n\n翻页评论：第二页评论-BV123"
        // Replies start collapsed like iOS, so initial copy omits collapsed replies.
        hot.performTouchInput { down(center) }
        composeRule.mainClock.advanceTimeBy(1_000)
        hot.performTouchInput { up() }
        composeRule.onNodeWithText("复制全部评论").performTouchInput { click() }
        assertEquals(first + rest, copied())
        // Expanding the thread includes its reply in copy; collapsing hides it again.
        composeRule.onNodeWithText("展开 5 条回复").performClick()
        hot.performTouchInput { down(center) }
        composeRule.mainClock.advanceTimeBy(1_000)
        hot.performTouchInput { up() }
        composeRule.onNodeWithText("复制全部评论").performTouchInput { click() }
        assertEquals("$first\n  观众：说得对$rest", copied())
        composeRule.onNodeWithText("收起").performClick()
        hot.performTouchInput { down(center) }
        composeRule.mainClock.advanceTimeBy(1_000)
        hot.performTouchInput { up() }
        composeRule.onNodeWithText("复制全部评论").performTouchInput { click() }
        assertEquals(first + rest, copied())
    }

    @Test
    @Config(qualifiers = "w412dp-h844dp-port-xhdpi")
    fun shortVideoCopiesLoadedTextAndHidesCopyForEmptyList() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        fun open(id: String) {
            val session = PlaySession(sessionId = id, source = Mode.DOUYIN, id = id, streamUrl = server.url("/video.mp4").toString())
            composeRule.runOnIdle {
                vm.intent(UiIntent.PlayShort)
                vm.playback.applyOpenedState(session, PlayRequest(Mode.DOUYIN, id), startAtSec = 0)
                vm.openShortDrawer(ShortDrawerTab.COMMENTS)
            }
            // The phone sheet loads its own thread; wait for what it shows.
            waitForCondition {
                composeRule.onAllNodes(hasText(if (id == "empty") "还没有评论" else "短视频评论")).fetchSemanticsNodes().isNotEmpty()
            }
        }
        open("short")
        composeRule.onNodeWithText("短视频评论").performTouchInput { longClick() }
        composeRule.onNodeWithText("复制全部评论").assertIsDisplayed().performTouchInput { click() }
        val clipboard = RuntimeEnvironment.getApplication().getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        assertEquals("短视频评论", clipboard.primaryClip?.getItemAt(0)?.text?.toString())
        open("empty")
        composeRule.onNodeWithText("还没有评论").assertIsDisplayed()
        composeRule.onNodeWithText("复制全部评论").assertDoesNotExist()
    }

    private fun openPhotoComments(tv: Boolean): AppViewModel {
        val vm = createReadyVm()
        val source = if (tv) Mode.BILI else Mode.DOUYIN
        val session = PlaySession("photos", source, "BVphotos", streamUrl = server.url("/video.mp4").toString())
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        composeRule.runOnIdle {
            vm.intent(if (tv) UiIntent.PlayLong(live = false) else UiIntent.PlayShort)
            vm.playback.applyOpenedState(session, PlayRequest(source, session.id))
            if (tv) vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) else vm.openShortDrawer(ShortDrawerTab.COMMENTS)
        }
        if (tv) composeRule.onNodeWithText("评论").performClick()
        if (tv) waitForCondition { vm.comments?.load is Load.Ready }
        else waitForCondition { composeRule.onAllNodes(hasText("观众", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        return vm
    }

    @Test
    @Config(sdk = [28], qualifiers = "w412dp-h844dp-port-xhdpi")
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun commentImagesRenderAndPageOnPhone() {
        val vm = openPhotoComments(tv = false)
        val loader = CoverImages.loader(RuntimeEnvironment.getApplication(), checkNotNull(vm.client))
        try {
            composeRule.runOnIdle {
                AppViewModel::class.java.declaredMethods.first { it.name == "setImageLoader" }.apply {
                    isAccessible = true
                    invoke(vm, loader)
                }
            }
            val second = composeRule.onNodeWithContentDescription("评论图片 2 / 2")
            composeRule.waitUntil(60_000) {
                ShadowLooper.idleMainLooper()
                val pixel = second.renderedPixel(30, 30)
                pixel.green > 0.95f && pixel.red < 0.05f
            }
            second.performTouchInput { click() }
            composeRule.onNodeWithText("2 / 2").assertIsDisplayed()
            composeRule.onNodeWithText("上一张").performClick()
            composeRule.onNodeWithText("1 / 2").assertIsDisplayed()
            composeRule.onNodeWithText("返回评论").performClick()
            // Replies start collapsed like iOS; expanding shows the reply photo inline.
            composeRule.onNodeWithText("展开 1 条回复").performClick()
            composeRule.onNodeWithContentDescription("评论图片 1 / 1").performClick()
            composeRule.onNodeWithText("返回评论").assertIsDisplayed().performClick()
            assertTrue(vm.remote is RemoteState.ShortFeed)
        } finally {
            loader.shutdown()
        }
    }

    @Test
    fun commentImagesPageAndBackReturnsToDrawerOnTv() {
        val vm = openPhotoComments(tv = true)
        val first = composeRule.onNodeWithContentDescription("评论图片 1 / 2")
        composeRule.onNodeWithText("观众", substring = true).assertIsFocused().performKeyInput {
            pressKey(Key.DirectionDown)
            pressKey(Key.DirectionLeft)
        }
        first.assertIsDisplayed().assertIsFocused().performKeyInput { pressKey(Key.DirectionCenter) }
        val close = composeRule.onNodeWithText("返回评论").assertIsFocused()
        close.performKeyInput { pressKey(Key.DirectionRight) }
        composeRule.onNodeWithText("2 / 2").assertIsDisplayed()
        close.performKeyInput { pressKey(Key.Back) }
        close.assertDoesNotExist()
        first.assertIsDisplayed().assertIsFocused()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as? RemoteState.LongPlayer)?.phase)
    }

    @Test
    @Config(qualifiers = "w412dp-h844dp-port-xhdpi")
    fun touchBiliLongPlayerOpensCommentsFromControlsAndPaginates() {
        val vm = createReadyVm()
        val biliVod = PlaySession(
            sessionId = "s-touch-bv1",
            source = Mode.BILI,
            id = "BV1xx411c7mD",
            title = "B站长视频",
            streamUrl = server.url("/video.mp4").toString(),
            qualities = listOf(QualityOption("80", "1080P", active = true)),
            actions = PlayActions(canLike = true, commentCount = 12),
        )

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(412.dp, 844.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(biliVod, PlayRequest(Mode.BILI, "BV1xx411c7mD"), startAtSec = 0)
        }
        pumpFrames()

        // The phone long player's 评论 tab pages comments in place under the video.
        composeRule.onNode(hasText("评论 12") and hasClickAction()).performClick()
        waitForCondition { "next-BV1xx411c7mD-2" in commentRequests.map { it.second } }
        pumpFrames()

        assertEquals(LongPhase.Playing, (vm.remote as? RemoteState.LongPlayer)?.phase)
        composeRule.onNodeWithText("热评内容-BV1xx411c7mD-1", substring = true).assertExists()
        val verticalList = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)
        composeRule.onNode(hasScrollToIndexAction() and verticalList and hasAnyDescendant(hasText("热评内容-BV1xx411c7mD-1", substring = true)))
            .performScrollToNode(hasText("第二页评论-BV1xx411c7mD", substring = true))
        composeRule.onNodeWithText("第二页评论-BV1xx411c7mD", substring = true).assertIsDisplayed()
        composeRule.onNodeWithText("重复评论应去重", substring = true).assertDoesNotExist()
    }
}
