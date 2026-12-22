package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.OpenAction
import dev.margbug.mydouyin.tv.remote.openActionFor
import dev.margbug.mydouyin.tv.ui.phone.PhoneCardAction
import dev.margbug.mydouyin.tv.ui.phone.phoneCardActionsFor
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #1100: a 小红书 photo note opens its pictures, text, author and comments; it never asks the core to play. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h900dp-xhdpi")
class XhsPhotoNoteTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val paths = CopyOnWriteArrayList<String>()
    private val xhs = Mode.of("xhs")

    private fun note(kind: String) = MediaCard(
        source = xhs, id = if (kind == "gallery") "n1" else "v1", title = "春日穿搭", cover = "http://127.0.0.1/cover.jpg",
        extra = buildJsonObject { put("contentKind", kind) },
    )

    @Before
    fun setUp() {
        paths.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                paths += url.encodedPath
                return when (url.encodedPath) {
                    "/api/v1/modes" -> MockResponse().addHeader("Connection", "close").setBody(
                        """{"modes":[{"id":"xhs","name":"MyXHS","label":"小红书","ready":true,"isPlugin":true,"layout":"waterfall",
                           "capabilities":["home","catalog","detail","comments","interact"]}]}""",
                    )
                    "/api/v1/modes/xhs/detail" -> if (url.queryParameter("id") != "n1") MockResponse().addHeader("Connection", "close").setResponseCode(404) else MockResponse().addHeader("Connection", "close").setBody(
                        """{"card":{"source":"xhs","id":"n1","title":"春日穿搭","author":"小红","authorId":"u1",
                             "extra":{"contentKind":"gallery","likeCount":10,"collectCount":3,"commentCount":7,"pubTime":"2026-12-01"}},
                           "postBody":{"title":"春日穿搭","images":["http://127.0.0.1/a.jpg","http://127.0.0.1/b.jpg"],
                             "blocks":[{"kind":"image","imageIndex":0,"ratio":0.75},{"kind":"image","imageIndex":1},
                                       {"kind":"paragraph","runs":[{"text":"第一行正文"}]}]}}""",
                    )
                    "/api/v1/modes/xhs/comments" -> MockResponse().addHeader("Connection", "close").setBody(
                        """{"items":[{"id":"c1","author":"甲","text":"好看"}],"total":1,"hasMore":false}""",
                    )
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

    private fun createReadyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = AppViewModel(app, sleepScope = sleepScope, sleepClockMs = { sleepScope.testScheduler.currentTime })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "test-token", remoteWebUrl = "http://192.168.1.50:43218/")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        return vm
    }

    private fun pumpFrames() {
        repeat(4) {
            composeRule.idleMain()
            ShadowLooper.idleMainLooper()
        }
    }

    @Test
    fun photoNoteRoutesToTheNotePageWhileAVideoNoteStillPlays() {
        val photo = note("gallery")
        assertEquals(PhoneCardRoute.DYNAMIC_POST, phoneCardRouteFor(photo))
        assertEquals(OpenAction.DYNAMIC_POST, openActionFor(photo))
        val actions = phoneCardActionsFor(photo, canDislike = false, fromHistory = false)
        assertFalse("长按菜单不再提供会报 502 的「立即播放」", PhoneCardAction.PLAY in actions)
        assertTrue(PhoneCardAction.COLLECT in actions)

        val video = note("video")
        assertNotEquals(PhoneCardRoute.DYNAMIC_POST, phoneCardRouteFor(video))
        assertTrue(PhoneCardAction.PLAY in phoneCardActionsFor(video, canDislike = false, fromHistory = false))
    }

    @Test
    fun tappingAPhotoNoteShowsItsPicturesTextAuthorAndComments() {
        val vm = createReadyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(412.dp, 900.dp)) { AppRoot(vm) }
            }
        }
        composeRule.runMain { vm.reloadModes() }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            "comments" in vm.modeInfo(xhs).capabilities
        }
        composeRule.runMain { vm.openCard(note("gallery")) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.dynamicPost?.body != null
        }
        pumpFrames()

        composeRule.onNodeWithText("图文笔记").assertIsDisplayed()
        composeRule.onNodeWithText("小红").assertIsDisplayed()
        composeRule.onNodeWithText("保存全部 2 张图片").assertIsDisplayed()
        composeRule.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("评论 7"))
        composeRule.onNodeWithText("第一行正文").assertIsDisplayed()
        composeRule.onNodeWithText("赞 10 · 收藏 3").assertIsDisplayed()
        assertFalse("图文笔记不应请求视频流", paths.any { it.startsWith("/api/v1/play") })

        composeRule.onNodeWithText("评论 7").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            "/api/v1/modes/xhs/comments" in paths
        }
        pumpFrames()
        composeRule.onNodeWithText("好看").assertIsDisplayed()
    }
}
