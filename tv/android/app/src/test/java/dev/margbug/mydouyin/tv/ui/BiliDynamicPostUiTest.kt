package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.MutableState
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.OpenAction
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.remote.openActionFor
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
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

@OptIn(ExperimentalTestApi::class, ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class BiliDynamicPostUiTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val feedFilters = CopyOnWriteArrayList<String>()
    private val commentIds = CopyOnWriteArrayList<String>()

    @Before
    fun setUp() {
        feedFilters.clear()
        commentIds.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when (url.encodedPath) {
                    "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":{"bili":{"signedIn":true,"account":"测试号"}}}""")
                    "/api/v1/modes" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"modes":[{"id":"bili","name":"MyBili","label":"哔哩哔哩","ready":true,"signedIn":true,"capabilities":["comments"]}]}""",
                    )
                    "/api/v1/modes/bili/channels" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"channels":[{"id":"dynamic","title":"动态","kind":"grid"}]}""",
                    )
                    "/api/v1/modes/bili/detail" -> {
                        if (url.queryParameter("id") != "dyn:401" || url.queryParameter("extra") != """{"opusId":"1278163794697125911","cvid":"42"}""") {
                            return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                        }
                        MockResponse().addHeader("Connection", "close").setBody(
                            """{"postBody":{"title":"专栏全文","images":["http://127.0.0.1/1.jpg","http://127.0.0.1/2.jpg"],"blocks":[
                                {"kind":"heading","runs":[{"text":"第一节"}]},
                                {"kind":"image","ratio":4},
                                {"kind":"quote","runs":[{"text":"引用段落"}]},
                                {"kind":"image","imageIndex":1,"ratio":4},
                                {"kind":"paragraph","runs":[{"text":"最后一段"},{"text":"链接","url":"https://www.bilibili.com/"}]}
                            ]}}""",
                        )
                    }
                    "/api/v1/modes/bili/comments" -> {
                        val id = url.queryParameter("id").orEmpty()
                        commentIds += id
                        if (id != "comment:11:998877665544332211") return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                        MockResponse().addHeader("Connection", "close").setBody("""{"items":[{"id":"c1","author":"动态评论者","text":"动态评论正文"}],"canPost":true,"total":1}""")
                    }
                    "/api/v1/modes/bili/feed" -> {
                        val filter = url.queryParameter("filter").orEmpty()
                        feedFilters += filter
                        val body = if (filter.contains("type=video")) {
                            """
                            {
                              "filters":[{"key":"type","label":"动态","options":[{"value":"all","label":"综合"},{"value":"video","label":"视频"}]}],
                              "items":[
                                {"source":"bili","id":"BV1dyn000001","title":"动态视频卡片","subtitle":"2026-12-11 · 10万播放","author":"影视飓风","aspect":"16:9"}
                              ],
                              "hasMore":false
                            }
                            """.trimIndent()
                        } else {
                            """
                            {
                              "filters":[{"key":"type","label":"动态","options":[{"value":"all","label":"综合"},{"value":"video","label":"视频"}]}],
                              "items":[
                                {
                                  "source":"bili","id":"dyn:200","title":"开箱图文标题","subtitle":"影视飓风 · 2小时前","author":"影视飓风","authorId":"99",
                                  "cover":"http://127.0.0.1/img/p1.jpg","aspect":"16:9","badge":"图文 · 2图",
                                  "extra":{
                                    "kind":"dynamic","dynamicType":"draw","dynamicId":"200","commentTarget":"comment:11:998877665544332211","pubTime":"2小时前","topic":"摄影",
                                    "postTitle":"开箱报告","text":"第一行正文\n第二行详细内容",
                                    "images":["http://127.0.0.1/img/p1.jpg","http://127.0.0.1/img/p2.jpg"]
                                  }
                                },
                                {
                                  "source":"bili","id":"dyn:201","title":"纯文字通知","subtitle":"文字君 · 10分钟前","author":"文字君","authorId":"100",
                                  "cover":"","aspect":"16:9","badge":"动态",
                                  "extra":{
                                    "kind":"dynamic","dynamicType":"word","dynamicId":"201","pubTime":"10分钟前",
                                    "text":"今天晚上八点不见不散，无封面纯文字动态预览"
                                  }
                                },
                                {"source":"bili","id":"BV1dyn000001","title":"动态视频卡片","subtitle":"2026-12-11 · 10万播放","author":"影视飓风","aspect":"16:9"}
                              ],
                              "hasMore":false
                            }
                            """.trimIndent()
                        }
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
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
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = AppViewModel(app, sleepScope = sleepScope, sleepClockMs = { sleepScope.testScheduler.currentTime })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(
            apiBaseUrl = server.url("/").toString(),
            token = "test-token",
            remoteWebUrl = "http://192.168.1.50:43218/",
        )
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
    fun dynamicCardRoutingAndContextMenuUseDynamicViewer() {
        val dynamicCard = MediaCard(
            source = Mode.BILI,
            id = "dyn:200",
            title = "图文动态",
            author = "影视飓风",
            authorId = "99",
            extra = buildJsonObject {
                put("kind", "dynamic")
                put("dynamicType", "draw")
                put("text", "完整正文")
                put("images", JsonArray(listOf(JsonPrimitive("https://i0.hdslb.com/p1.jpg"))))
            },
        )
        val videoCard = MediaCard(source = Mode.BILI, id = "BV1dyn000001", title = "普通视频")

        assertEquals(OpenAction.DYNAMIC_POST, openActionFor(dynamicCard))
        assertEquals(OpenAction.LONG_PLAYER, openActionFor(videoCard))
        assertFalse(cardSupportsDetailMenu(dynamicCard))
        assertFalse(cardSupportsCreatorMenu(dynamicCard))
    }

    @Test
    fun dynamicFeedFiltersAndOpensMultiImageViewerWithRemoteNavigation() {
        val vm = createReadyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runMain {
            AppViewModel::class.java.getDeclaredField("modes\$delegate").apply {
                isAccessible = true
                @Suppress("UNCHECKED_CAST")
                (get(vm) as MutableState<List<ModeInfo>>).value = listOf(ModeInfo(Mode.BILI, capabilities = listOf("comments")))
            }
            vm.selectMode(Mode.BILI)
            vm.intent(UiIntent.EnterContent)
        }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds[vm.feedKey(Mode.BILI, "dynamic")]?.load is Load.Ready
        }
        pumpFrames()

        // Both filter pills and text/image dynamic cards render in default "综合" view.
        composeRule.onNodeWithText("综合").assertIsDisplayed()
        composeRule.onNodeWithText("视频").assertIsDisplayed()
        composeRule.onNodeWithText("开箱图文标题").assertIsDisplayed()
        composeRule.onNodeWithText("今天晚上八点不见不散，无封面纯文字动态预览").assertIsDisplayed()

        // Open the multi-image dynamic card (the badge lives inside the clickable TvSurface).
        composeRule.onNodeWithText("图文 · 2图").performClick()
        pumpFrames()

        assertEquals(ModalKind.DYNAMIC_POST, (vm.remote as? RemoteState.Modal)?.kind)
        composeRule.onNodeWithText("开箱报告").assertIsDisplayed()
        composeRule.onNodeWithText("第一行正文\n第二行详细内容").assertIsDisplayed()
        composeRule.onNodeWithText("#摄影#").assertIsDisplayed()
        composeRule.onNodeWithText("1 / 2").assertIsDisplayed()

        // D-pad Right switches to the second image, D-pad Left switches back.
        composeRule.onRoot().performKeyInput { pressKey(Key.DirectionRight) }
        pumpFrames()
        assertEquals(1, vm.dynamicPost?.selectedImageIndex)
        composeRule.onNodeWithText("2 / 2").assertIsDisplayed()

        composeRule.onRoot().performKeyInput { pressKey(Key.DirectionLeft) }
        pumpFrames()
        assertEquals(0, vm.dynamicPost?.selectedImageIndex)
        composeRule.onNodeWithText("1 / 2").assertIsDisplayed()

        // Open fullscreen preview, step image via remote key, and back out step-by-step.
        composeRule.onNode(hasContentDescription("动态大图预览 1/2")).performClick()
        pumpFrames()
        assertTrue(vm.dynamicPost?.fullscreenImage == true)
        composeRule.onNodeWithText("返回动态").assertIsDisplayed()

        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(1, vm.dynamicPost?.selectedImageIndex)
        composeRule.onNodeWithText("2 / 2").assertIsDisplayed()

        // First Back exits fullscreen preview back to the post dialog.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertFalse(vm.dynamicPost?.fullscreenImage == true)
        assertEquals(ModalKind.DYNAMIC_POST, (vm.remote as? RemoteState.Modal)?.kind)

        // Second Back closes the dynamic post dialog cleanly.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertNull(vm.dynamicPost)
        assertFalse(composeRule.activity.isFinishing)
        composeRule.onNodeWithText("开箱报告").assertDoesNotExist()

        // Switching filter to "视频" requests type=video and shows only video cards.
        composeRule.onNodeWithText("视频").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            feedFilters.any { it.contains("type=video") } &&
                (vm.feeds[vm.feedKey(Mode.BILI, "dynamic")]?.load as? Load.Ready)?.value?.items?.size == 1
        }
        pumpFrames()
        composeRule.onNodeWithText("动态视频卡片").assertIsDisplayed()
        composeRule.onNodeWithText("开箱图文标题").assertDoesNotExist()
    }

    @Test
    fun phoneDynamicPostOpensBiliCommentsFromCardTarget() {
        val vm = createReadyVm()
        val card = MediaCard(
            source = Mode.BILI,
            id = "dyn:200",
            title = "图文动态",
            author = "影视飓风",
            extra = buildJsonObject {
                put("kind", "dynamic")
                put("dynamicType", "draw")
                put("postTitle", "开箱报告")
                put("text", "第一行正文\n第二行详细内容")
                put("commentTarget", "comment:11:998877665544332211")
                put("images", JsonArray(listOf(JsonPrimitive("https://i0.hdslb.com/p1.jpg"))))
            },
        )
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(412.dp, 860.dp)) { AppRoot(vm) }
            }
        }
        composeRule.runMain {
            AppViewModel::class.java.getDeclaredField("modes\$delegate").apply {
                isAccessible = true
                @Suppress("UNCHECKED_CAST")
                (get(vm) as MutableState<List<ModeInfo>>).value = listOf(ModeInfo(Mode.BILI, capabilities = listOf("comments")))
            }
            vm.openDynamicPost(card)
        }
        pumpFrames()

        composeRule.onNodeWithText("开箱报告").assertIsDisplayed()
        composeRule.onNodeWithText("第一行正文\n第二行详细内容").assertIsDisplayed()
        composeRule.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("评论"))
        composeRule.onNodeWithText("评论").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            commentIds.contains("comment:11:998877665544332211")
        }
        composeRule.onNodeWithText("动态评论正文").assertIsDisplayed()
    }

    private fun openArticle(tv: Boolean): AppViewModel {
        val vm = createReadyVm()
        val card = MediaCard(
            source = Mode.BILI, id = "dyn:401", title = "转发标题", author = "转发者",
            extra = buildJsonObject {
                put("kind", "dynamic")
                put("dynamicType", "forward")
                put("forwardText", "推荐这篇文章")
                put("origAuthor", "原作作者")
                put("origText", "短摘要")
                put("opusId", "1278163794697125911")
                put("cvid", "42")
            },
        )
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides tv) {
                Box(Modifier.size(if (tv) 960.dp else 412.dp, 540.dp)) { AppRoot(vm) }
            }
        }
        composeRule.runMain { vm.openDynamicPost(card) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.dynamicPost?.body != null
        }
        pumpFrames()
        composeRule.onNodeWithText("推荐这篇文章").assertIsDisplayed()
        composeRule.onNodeWithText("@原作作者").assertIsDisplayed()
        composeRule.onNodeWithText("专栏全文").assertIsDisplayed()
        composeRule.onNodeWithText("短摘要").assertDoesNotExist()
        return vm
    }

    @Test
    fun touchReadsArticleAndReturnsFromSecondInlineImage() {
        val vm = openArticle(tv = false)
        composeRule.onNodeWithText("保存全部 2 张图片", substring = true).assertIsDisplayed()
        val second = hasContentDescription("正文图片 2/2")
        composeRule.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("最后一段链接"))
        composeRule.onNodeWithText("最后一段链接").assertIsDisplayed()
        composeRule.onNode(second).performClick()
        pumpFrames()
        composeRule.onNodeWithText("2 / 2").assertIsDisplayed()
        composeRule.onNode(hasContentDescription("保存图片")).assertIsDisplayed()
        composeRule.onNode(hasContentDescription("分享图片")).assertIsDisplayed()
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.onNode(second).assertIsDisplayed()
    }

    @Test
    fun remoteNavigatesArticleImagesAndStepsThroughFullGallery() {
        val vm = openArticle(tv = true)
        composeRule.onNodeWithText("第一节").assertIsDisplayed()
        composeRule.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        pumpFrames()
        composeRule.onRoot().performKeyInput { pressKey(Key.DirectionCenter) }
        pumpFrames()
        composeRule.onNodeWithText("返回动态").assertIsDisplayed()
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.onNodeWithText("2 / 2").assertIsDisplayed()
    }

    @Test
    fun forwardedDynamicPostRendersForwardCommentAndOriginalBlock() {
        val vm = createReadyVm()
        val forwardedCard = MediaCard(
            source = Mode.BILI,
            id = "dyn:300",
            title = "强烈推荐",
            subtitle = "转发君 · 刚刚",
            author = "转发君",
            authorId = "7",
            aspect = Aspect.LANDSCAPE,
            badge = "转发动态",
            extra = buildJsonObject {
                put("kind", "dynamic")
                put("dynamicType", "forward")
                put("dynamicId", "300")
                put("opusId", "301") // Detail fails, leaving the preview readable.
                put("pubTime", "刚刚")
                put("forwardText", "强烈推荐大家看这条动态")
                put("origAuthor", "原作者UP")
                put("origTitle", "原动态标题")
                put("origText", "这是原动态的完整正文内容")
            },
        )
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(412.dp, 860.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runMain { vm.openDynamicPost(forwardedCard) }
        pumpFrames()

        composeRule.onNodeWithText("转发君").assertIsDisplayed()
        composeRule.onNodeWithText("强烈推荐大家看这条动态").assertIsDisplayed()
        composeRule.onNodeWithText("@原作者UP").assertIsDisplayed()
        composeRule.onNodeWithText("这是原动态的完整正文内容").assertIsDisplayed()

        composeRule.onNode(hasContentDescription("关闭")).performClick()
        pumpFrames()
        assertNull(vm.dynamicPost)
    }
}
