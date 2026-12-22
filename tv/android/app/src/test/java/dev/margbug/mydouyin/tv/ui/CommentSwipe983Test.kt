package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.swipe
import androidx.compose.ui.test.swipeUp
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.phone.commentSwipeClaims
import dev.margbug.mydouyin.tv.ui.phone.commentSwipeCommits
import kotlinx.serialization.encodeToString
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
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #983: over Douyin's comments a right swipe closes them and a left swipe opens the author, unless switched off. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class CommentSwipe983Test {
    @get:Rule val compose = createComposeRule()
    private lateinit var server: MockWebServer
    private lateinit var vm: AppViewModel

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when (url.encodedPath) {
                    "/api/v1/modes/douyin/comments" -> MockResponse().addHeader("Connection", "close").setBody(
                        CoreJson.encodeToString(CommentPage((1..30).map { Comment("c$it", author = "网友$it", text = "评论$it") })),
                    )
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After fun tearDown() {
        if (::vm.isInitialized) {
            vm.updateCommentSwipeGestures(true)
            vm.playback.close()
        }
        server.shutdown()
    }

    private fun newVm(): AppViewModel {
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
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        return vm
    }

    private fun waitFor(predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 5_000
        while (!predicate() && System.currentTimeMillis() < deadline) {
            Thread.sleep(15)
            ShadowLooper.idleMainLooper()
            compose.waitForIdle()
        }
    }

    /** A sideways swipe across the comment list, from [from] to [to] of the window's width. */
    private fun swipe(from: Float, to: Float) = compose.onRoot().performTouchInput {
        swipe(Offset(width * from, height * 0.65f), Offset(width * to, height * 0.66f), durationMillis = 200)
    }

    private val phase get() = (vm.remote as? RemoteState.ShortFeed)?.phase

    /** A Douyin video by 作者甲 playing, its comments open. */
    private fun openComments() {
        vm = newVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val session = PlaySession(
            sessionId = "v1", source = Mode.DOUYIN, id = "v1", streamUrl = server.url("/video.mp4").toString(),
            author = "作者甲", authorId = "sec-author",
        )
        compose.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(session, PlayRequest(Mode.DOUYIN, "v1"), startAtSec = 0)
            vm.openShortDrawer(ShortDrawerTab.COMMENTS)
        }
        waitFor { runCatching { compose.onNodeWithText("评论2").assertIsDisplayed() }.isSuccess }
        assertEquals(ShortPhase.SIDE_DRAWER, phase)
    }

    @Test fun rightSwipeClosesTheComments() {
        openComments()
        assertTrue(vm.commentSwipeGestures)
        swipe(0.2f, 0.85f)
        waitFor { phase == ShortPhase.FEED_PLAYING }
        assertEquals(ShortPhase.FEED_PLAYING, phase)
        assertNull(vm.creator)
    }

    @Test fun leftSwipeOpensTheAuthor() {
        openComments()
        swipe(0.85f, 0.2f)
        waitFor { vm.creator != null }
        assertEquals("sec-author", vm.creator?.authorId)
        assertEquals(Mode.DOUYIN, vm.creator?.source)
    }

    @Test fun scrollingTheCommentsTriggersNeither() {
        openComments()
        compose.onNodeWithText("评论3").performTouchInput { swipeUp(durationMillis = 300) }
        compose.onNodeWithText("评论3").performTouchInput { swipeDown(startY = centerY, endY = centerY + 60f, durationMillis = 300) }
        waitFor { false }
        assertEquals(ShortPhase.SIDE_DRAWER, phase)
        assertNull(vm.creator)
    }

    @Test fun switchedOffSwipesDoNothingAndTheChoiceIsKept() {
        newVm().updateCommentSwipeGestures(false)
        openComments()
        assertFalse(vm.commentSwipeGestures)
        swipe(0.2f, 0.85f)
        swipe(0.85f, 0.2f)
        waitFor { false }
        assertEquals(ShortPhase.SIDE_DRAWER, phase)
        assertNull(vm.creator)
    }

    @Test fun onlyAMostlySidewaysDragPastTheSlopIsASwipe() {
        assertTrue(commentSwipeClaims(dx = 30f, dy = 10f, slop = 8f))
        assertTrue(commentSwipeClaims(dx = -30f, dy = -10f, slop = 8f))
        assertFalse(commentSwipeClaims(dx = 30f, dy = 25f, slop = 8f))
        assertFalse(commentSwipeClaims(dx = 6f, dy = 0f, slop = 8f))
        assertTrue(commentSwipeCommits(offset = 120f, width = 400f, velocity = 0f, flingVelocity = 1000f))
        assertFalse(commentSwipeCommits(offset = 60f, width = 400f, velocity = 0f, flingVelocity = 1000f))
        assertTrue(commentSwipeCommits(offset = -40f, width = 400f, velocity = -1500f, flingVelocity = 1000f))
        assertFalse(commentSwipeCommits(offset = 150f, width = 400f, velocity = -800f, flingVelocity = 1000f))
    }
}
