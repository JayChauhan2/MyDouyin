package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentLikeResult
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TapToPause
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.CommentsController
import dev.margbug.mydouyin.tv.ui.phone.HEART_BURST_TAG
import dev.margbug.mydouyin.tv.ui.phone.PhoneCommentsSheet
import dev.margbug.mydouyin.tv.ui.phone.commentTargetFor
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
import org.robolectric.shadows.ShadowLooper
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/**
 * #967: every Douyin interaction on the phone says what it did the moment it is made, and keeps
 * saying it in clean screen, where the rail is hidden.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h915dp-port-xhdpi")
class InteractionFeedback967Test {
    @get:Rule val compose = createComposeRule()

    private val server = MockWebServer()
    private val interacts = CopyOnWriteArrayList<InteractRequest>()
    private val messages = CopyOnWriteArrayList<String>()
    @Volatile private var site = PlayActions(canLike = true, canCollect = true, canFollow = true, likeCount = 10)
    @Volatile private var hold: CountDownLatch? = null
    @Volatile private var fail = false
    private var vm: AppViewModel? = null

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = when (request.requestUrl?.encodedPath) {
                "/api/v1/play/interact" -> {
                    val r = CoreJson.decodeFromString(InteractRequest.serializer(), request.body.readUtf8())
                    interacts += r
                    hold?.await(5, TimeUnit.SECONDS)
                    if (fail) {
                        MockResponse().addHeader("Connection", "close").setResponseCode(500).setBody("""{"code":"upstream","message":"网络开小差"}""")
                    } else {
                        site = when (r.action) {
                            InteractAction.LIKE -> site.copy(liked = r.on, likeCount = site.likeCount + if (r.on) 1 else -1)
                            InteractAction.COLLECT -> site.copy(collected = r.on)
                            InteractAction.FOLLOW -> site.copy(followed = r.on)
                            else -> site
                        }
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(PlayActions.serializer(), site))
                    }
                }
                "/api/v1/settings" -> MockResponse().addHeader("Connection", "close").setBody(request.body.readUtf8())
                "/api/v1/modes/douyin/comments" -> MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentPage(listOf(Comment("a", author = "甲", text = "普通评论", likeCount = 3)))))
                "/api/v1/modes/douyin/comments/like" -> MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentLikeResult(liked = !request.body.readUtf8().contains("\"like\":false"))))
                else -> MockResponse().addHeader("Connection", "close").setBody("{}")
            }
        }
        server.start()
    }

    @After fun tearDown() {
        hold?.countDown()
        vm?.let { runCatching { it.playback.close() } }
        server.shutdown()
    }

    @Test fun railTogglesSayWhatTheyDidBeforeTheSiteAnswers() {
        val vm = openDouyin()
        fun toggle(button: String, toast: String, after: String) {
            val answered = interacts.size + 1
            hold = CountDownLatch(1)
            compose.onNodeWithContentDescription(button).performClick()
            // Shown while the site has not answered yet.
            compose.onNodeWithText(toast).assertIsDisplayed()
            compose.onNodeWithContentDescription(after).assertExists()
            hold?.countDown()
            waitFor { interacts.size == answered && vm.playback.session?.actions == site }
            compose.onNodeWithContentDescription(after).assertExists()
        }
        toggle("点赞", "已点赞", "取消点赞")
        compose.onNodeWithText("11").assertExists()
        toggle("取消点赞", "已取消点赞", "点赞")
        toggle("收藏", "已收藏", "取消收藏")
        toggle("取消收藏", "已取消收藏", "收藏")
        toggle("关注", "已关注", "已关注")
        toggle("已关注", "已取消关注", "关注")

        // A failed write rolls back and says which action failed.
        fail = true
        hold = CountDownLatch(1)
        compose.onNodeWithContentDescription("收藏").performClick()
        compose.onNodeWithText("已收藏").assertIsDisplayed()
        hold?.countDown()
        waitFor { vm.toast?.message?.startsWith("收藏失败：") == true }
        compose.onNodeWithText(vm.toast!!.message).assertIsDisplayed()
        compose.onNodeWithContentDescription("收藏").assertExists()
        assertEquals(false, vm.playback.session?.actions?.collected)
    }

    @Test fun cleanScreenDoubleTapShowsTheHeartAndSaysLiked() {
        val vm = openDouyin()
        doubleTapInCleanScreen(vm)
        compose.onNodeWithText("已点赞").assertIsDisplayed()
        compose.mainClock.autoAdvance = true
        waitFor { vm.playback.session?.actions?.liked == true && interacts.size == 1 }
    }

    @Test fun cleanScreenDoubleTapOnALikedVideoStillShowsTheHeartAndKeepsTheLike() {
        site = site.copy(liked = true)
        val vm = openDouyin()
        doubleTapInCleanScreen(vm)
        compose.mainClock.autoAdvance = true
        compose.runOnIdle {
            assertEquals(0, interacts.size)
            assertEquals(true, vm.playback.session?.actions?.liked)
        }
    }

    /** Clean screen hides the rail; a double tap (under 单击暂停) is the like, and its heart must show. */
    private fun doubleTapInCleanScreen(vm: AppViewModel) {
        compose.runOnIdle { vm.updateSettings { it.copy(tapToPause = TapToPause.SINGLE) } }
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.onNodeWithText("清屏").performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("点赞").assertDoesNotExist()
        compose.onNodeWithText("退出清屏").assertExists()
        compose.mainClock.autoAdvance = false
        compose.onRoot().performTouchInput { doubleClick(Offset(width * 0.4f, height * 0.4f)) }
        compose.mainClock.advanceTimeBy(100)
        assertTrue("heart over clean screen", compose.onAllNodesWithTag(HEART_BURST_TAG).fetchSemanticsNodes().isNotEmpty())
    }

    @Test fun commentLikesSayWhatTheyDid() {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        lateinit var controller: CommentsController
        compose.setContent {
            val scope = rememberCoroutineScope()
            controller = androidx.compose.runtime.remember {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", Mode.DOUYIN, "v1", streamUrl = "")), onMessage = { messages += it })
            }
            PhoneCommentsSheet(controller, core) {}
        }
        waitFor { controller.thread.items.isNotEmpty() }
        compose.runOnIdle { controller.toggleLike("a") }
        compose.runOnIdle { assertEquals(listOf("已赞评论"), messages) }
        compose.runOnIdle { controller.toggleLike("a") }
        compose.runOnIdle { assertEquals(listOf("已赞评论", "已取消评论赞"), messages) }
    }

    private fun openDouyin(): AppViewModel {
        val vm = readyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(douyin("v1"), PlayRequest(Mode.DOUYIN, "v1"))
        }
        compose.waitForIdle()
        return vm
    }

    private fun douyin(id: String) = PlaySession(
        "s-$id", Mode.DOUYIN, id, title = "抖音视频", author = "作者", authorId = "u1", isVertical = true,
        streamUrl = "http://127.0.0.1/$id.mp4", durationSec = 60, actions = site,
    )

    private fun waitFor(condition: () -> Boolean) = compose.waitUntil(60_000) {
        ShadowLooper.idleMainLooper()
        condition()
    }

    private fun readyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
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
        this.vm = vm
        return vm
    }
}
