package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.CountingWebView
import dev.margbug.mydouyin.tv.core.NativeReverseBridge
import dev.margbug.mydouyin.tv.core.VerifyChallenge
import dev.margbug.mydouyin.tv.core.loadedPage
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.verifyProbePassed
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.runBlocking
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

private const val PROBE = "https://www.douyin.com/aweme/v1/web/comment/list/reply/?device_platform=webapp&item_id=v1&comment_id=c1"

/** #761: a phone on its own can pass the verification Douyin wants before it gives a comment's replies. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], qualifiers = "w412dp-h844dp-port-xhdpi")
class DouyinReplyVerifyTest {
    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val replyRequests = CopyOnWriteArrayList<String>()
    private val verifiedPosts = CopyOnWriteArrayList<String>()
    private val passed = AtomicBoolean(false)

    @Before
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when {
                    request.method == "POST" && url.encodedPath == "/api/v1/auth/douyin/verified" -> {
                        verifiedPosts.add(url.encodedPath)
                        passed.set(true)
                        MockResponse().addHeader("Connection", "close").setBody("""{"ok":true}""")
                    }
                    url.encodedPath == "/api/v1/modes/douyin/comments" && url.queryParameter("replyId") != null -> {
                        replyRequests.add(url.queryParameter("replyId").orEmpty())
                        if (passed.get()) {
                            MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentPage(listOf(Comment("r1", author = "二楼", text = "楼中楼")))))
                        } else {
                            MockResponse().addHeader("Connection", "close").setResponseCode(503).setBody(
                                """{"error":{"code":"need_verify","message":"抖音要求先完成验证","action":"companion",""" +
                                    """"verify":{"pageUrl":"https://www.douyin.com/user/self","probeUrl":"$PROBE"}}}""",
                            )
                        }
                    }
                    url.encodedPath == "/api/v1/modes/douyin/comments" ->
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentPage(listOf(Comment("c1", author = "一楼", text = "一级评论", replyCount = 3)))))
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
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
            composeRule.waitForIdle()
        }
    }

    @Test
    fun heldBackRepliesOfferVerificationAndLoadOncePassed() {
        val vm = readyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        val session = PlaySession(sessionId = "v1", source = Mode.DOUYIN, id = "v1", streamUrl = server.url("/video.mp4").toString())
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(session, PlayRequest(Mode.DOUYIN, "v1"), startAtSec = 0)
            vm.openShortDrawer(ShortDrawerTab.COMMENTS)
        }
        waitFor { vm.comments?.load is Load.Ready }

        waitFor { runCatching { composeRule.onNodeWithText("展开 3 条回复").assertIsDisplayed() }.isSuccess }
        composeRule.onNodeWithText("展开 3 条回复").performTouchInput { click() }
        waitFor { replyRequests.size == 1 && runCatching { composeRule.onNodeWithText("去验证").assertIsDisplayed() }.isSuccess }
        composeRule.onNodeWithText("去验证").assertIsDisplayed().performTouchInput { click() }
        composeRule.runOnIdle {
            assertEquals(Mode.DOUYIN, vm.verification?.mode)
            assertEquals(PROBE, vm.verification?.challenge?.probeUrl)
        }
        composeRule.onNodeWithText("完成抖音验证").assertIsDisplayed()

        // The dialog's page answered the held read: what the probe loop reports.
        composeRule.runOnIdle { vm.verificationPassed() }
        waitFor { replyRequests.size == 2 && runCatching { composeRule.onNodeWithText("楼中楼").assertIsDisplayed() }.isSuccess }
        assertEquals(1, verifiedPosts.size)
        assertNull(vm.verification)
        composeRule.onNodeWithText("楼中楼").assertIsDisplayed()
        composeRule.onNodeWithText("去验证").assertDoesNotExist()
    }

    /**
     * The read Douyin refused left its captcha in the hidden page the core reads through, and every later read
     * there was refused again: passed in the dialog, the replies still asked for 去验证. The retry gets a fresh page.
     */
    @Test
    @Config(sdk = [28], shadows = [CountingWebView::class])
    fun passingTheVerificationRetriesThroughAFreshDouyinPage() = runBlocking {
        CountingWebView.loads.clear()
        val vm = readyVm()
        val bridge = NativeReverseBridge(RuntimeEnvironment.getApplication(), vm.client!!, this)
        AppViewModel::class.java.getDeclaredField("bridge").apply {
            isAccessible = true
            set(vm, bridge)
        }
        val feed = "https://www.douyin.com/?recommend=1"
        bridge.loadedPage(feed) // where the reply read was refused

        var retried = false
        vm.startVerification(Mode.DOUYIN, VerifyChallenge("https://www.douyin.com/user/self", PROBE)) { retried = true }
        vm.verificationPassed()
        val deadline = System.currentTimeMillis() + 60_000
        while (!retried && System.currentTimeMillis() < deadline) {
            Thread.sleep(15)
            ShadowLooper.idleMainLooper()
        }
        assertTrue(retried)
        assertEquals(1, verifiedPosts.size)

        bridge.loadedPage(feed) // the retry's read
        assertEquals(listOf(feed, feed), CountingWebView.loads.toList())
        bridge.stop()
        ShadowLooper.idleMainLooper()
    }

    @Test
    fun probeJudgesHeldBackAnswersAsTheDesktopDoes() {
        val ok = """{"status_code":0,"comments":[{"cid":"1"}]}"""
        assertTrue(verifyProbePassed(200, "", ok))
        assertFalse(verifyProbePassed(200, "eyJ0eXBlIjoidmVyaWZ5In0=", ok))
        assertFalse(verifyProbePassed(200, "", ""))
        assertFalse(verifyProbePassed(403, "", ok))
        assertFalse(verifyProbePassed(200, "", """{"status_code":2154}"""))
        assertFalse(verifyProbePassed(200, "", """{"status_code":0,"verify_data":{"type":"verify"}}"""))
        assertTrue(verifyProbePassed(200, "", """{"status_code":0,"verify_data":{}}"""))
        assertFalse(verifyProbePassed(200, "", """{"status_code":0,"search_nil_info":{"search_nil_type":"verify_check"}}"""))
    }

    @Test
    fun probeStateReadsWhatThePageLeft() {
        assertNull(readProbe("null"))
        assertEquals(Probe.Pending, readProbe("\"{\\\"pending\\\":true}\""))
        assertEquals(Probe.Done(200, "", "{}"), readProbe("\"{\\\"status\\\":200,\\\"verifyHeader\\\":\\\"\\\",\\\"text\\\":\\\"{}\\\"}\""))
        assertTrue(startProbeScript(PROBE).contains("fetch(\"$PROBE\""))
    }
}
