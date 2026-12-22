package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.ChannelsResponse
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.LAYOUT_FEED
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.ModesResponse
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.ReadImage
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.ui.phone.PhoneCardStyle
import dev.margbug.mydouyin.tv.ui.phone.ZHIHU_DETAIL_BODY_TAG
import dev.margbug.mydouyin.tv.ui.phone.ZHIHU_DETAIL_META_TAG
import dev.margbug.mydouyin.tv.ui.phone.ZHIHU_DETAIL_QDESC_TOGGLE_TAG
import dev.margbug.mydouyin.tv.ui.phone.ZHIHU_DETAIL_SCREEN_TAG
import dev.margbug.mydouyin.tv.ui.phone.ZHIHU_FEED_LIST_TAG
import dev.margbug.mydouyin.tv.ui.phone.ZhihuArticleBlock
import dev.margbug.mydouyin.tv.ui.phone.ZhihuArticleFormatter
import dev.margbug.mydouyin.tv.ui.phone.ZhihuFeedCardModel
import dev.margbug.mydouyin.tv.ui.phone.phoneCardStyleFor
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * Tests for #1318: Android phone MyZhihu feed & Q&A detail redesign.
 * - Zhihu routing never opens the novel horizontal page-turning ReaderScreen.
 * - ModeInfo deserializes `layout: "feed"` and maps Zhihu feed cards cleanly.
 * - PhoneZhihuScreen renders vertical 推荐 / 热榜 feeds with hot rank badges.
 * - PhoneZhihuDetailScreen renders parent question title, answer count, collapsible description,
 *   author header, rich paragraphs + inline images, answer switching, and upvote/collect/comments bar.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneZhihu1318Test {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val recordedInteracts = CopyOnWriteArrayList<String>()
    private val zhihuMode = Mode.of("zhihu")

    private val longQuestionDesc =
        "这是一个非常长的问题补充描述，用来验证在 Android 手机端打开知乎问题详情时，超过一定长度的问题描述会默认折叠为三行，并展示「展开问题描述」按钮供用户展开查看完整背景。"

    @Before
    fun setUp() {
        recordedInteracts.clear()
        val app = compose.activity.application
        app.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        app.getSharedPreferences("reader", Context.MODE_PRIVATE).edit().clear().commit()

        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val body = when (url.encodedPath) {
                    "/api/v1/modes" -> CoreJson.encodeToString(
                        ModesResponse(
                            modes = listOf(
                                ModeInfo(
                                    id = zhihuMode,
                                    name = "MyZhihu",
                                    label = "知乎",
                                    group = "read_listen",
                                    accentColor = "#1772F6",
                                    capabilities = listOf("home", "catalog", "detail", "search", "reader", "comments", "interact"),
                                    isPlugin = true,
                                    layout = LAYOUT_FEED,
                                ),
                            ),
                        ),
                    )
                    "/api/v1/modes/zhihu/channels" -> CoreJson.encodeToString(
                        ChannelsResponse(
                            channels = listOf(
                                ChannelTab("recommend", "推荐"),
                                ChannelTab("hot", "热榜"),
                            ),
                        ),
                    )
                    "/api/v1/modes/zhihu/feed" -> when (url.queryParameter("channel")) {
                        "hot" -> CoreJson.encodeToString(
                            FeedPage(
                                items = listOf(
                                    MediaCard(
                                        source = zhihuMode,
                                        id = "question:1001",
                                        title = "如何评价 2026 年移动端 Compose 性能演进？",
                                        subtitle = "1280 万热度 · 288 回答",
                                        badge = "1280 万热度 · 288 回答",
                                        aspect = Aspect.LANDSCAPE,
                                        extra = JsonObject(
                                            mapOf(
                                                "contentKind" to JsonPrimitive("question"),
                                                "workId" to JsonPrimitive("question:1001"),
                                                "excerpt" to JsonPrimitive("原生渲染与跨端方案的取舍引发热议。"),
                                                "answerCount" to JsonPrimitive(288),
                                            ),
                                        ),
                                    ),
                                    MediaCard(
                                        source = zhihuMode,
                                        id = "question:1002",
                                        title = "为什么越来越多人开始关注本地 AI 推理？",
                                        subtitle = "860 万热度 · 142 回答",
                                        badge = "860 万热度 · 142 回答",
                                        aspect = Aspect.LANDSCAPE,
                                        extra = JsonObject(
                                            mapOf(
                                                "contentKind" to JsonPrimitive("question"),
                                                "workId" to JsonPrimitive("question:1002"),
                                                "excerpt" to JsonPrimitive("端侧算力与隐私保护成为关键因素。"),
                                                "answerCount" to JsonPrimitive(142),
                                            ),
                                        ),
                                    ),
                                ),
                            ),
                        )
                        else -> CoreJson.encodeToString(
                            FeedPage(
                                items = listOf(
                                    MediaCard(
                                        source = zhihuMode,
                                        id = "question:1001",
                                        title = "如何评价 2026 年移动端 Compose 性能演进？",
                                        author = "林知微",
                                        authorId = "linzhiwei",
                                        aspect = Aspect.LANDSCAPE,
                                        extra = JsonObject(
                                            mapOf(
                                                "contentKind" to JsonPrimitive("answer"),
                                                "workId" to JsonPrimitive("question:1001"),
                                                "authorHeadline" to JsonPrimitive("Android 系统架构师"),
                                                "excerpt" to JsonPrimitive("从布局测量到合成管线，今年的变化非常扎实。"),
                                                "upvoteCount" to JsonPrimitive(12500),
                                                "collectCount" to JsonPrimitive(340),
                                                "commentCount" to JsonPrimitive(89),
                                            ),
                                        ),
                                    ),
                                ),
                            ),
                        )
                    }
                    "/api/v1/modes/zhihu/detail" -> when (url.queryParameter("id")) {
                        "answer:2001" -> CoreJson.encodeToString(
                            Detail(
                                card = MediaCard(
                                    source = zhihuMode,
                                    id = "answer:2001",
                                    title = "如何评价 2026 年移动端 Compose 性能演进？",
                                    author = "林知微",
                                    authorId = "linzhiwei",
                                    totalEpisodes = 288,
                                    extra = JsonObject(
                                        mapOf(
                                            "contentKind" to JsonPrimitive("answer"),
                                            "workId" to JsonPrimitive("question:1001"),
                                            "authorHeadline" to JsonPrimitive("Android 系统架构师"),
                                            "upvoteCount" to JsonPrimitive(12500),
                                            "collectCount" to JsonPrimitive(340),
                                            "commentCount" to JsonPrimitive(89),
                                            "answerCount" to JsonPrimitive(288),
                                            "followerCount" to JsonPrimitive(4520),
                                            "questionDesc" to JsonPrimitive(longQuestionDesc),
                                        ),
                                    ),
                                ),
                                canCollect = true,
                                canFollow = true,
                            ),
                        )
                        "answer:2002" -> CoreJson.encodeToString(
                            Detail(
                                card = MediaCard(
                                    source = zhihuMode,
                                    id = "answer:2002",
                                    title = "如何评价 2026 年移动端 Compose 性能演进？",
                                    author = "陈远舟",
                                    authorId = "chenyuanzhou",
                                    totalEpisodes = 288,
                                    extra = JsonObject(
                                        mapOf(
                                            "contentKind" to JsonPrimitive("answer"),
                                            "workId" to JsonPrimitive("question:1001"),
                                            "authorHeadline" to JsonPrimitive("客户端图形工程师"),
                                            "upvoteCount" to JsonPrimitive(680),
                                            "collectCount" to JsonPrimitive(42),
                                            "commentCount" to JsonPrimitive(15),
                                            "answerCount" to JsonPrimitive(288),
                                            "followerCount" to JsonPrimitive(4520),
                                            "questionDesc" to JsonPrimitive(longQuestionDesc),
                                        ),
                                    ),
                                ),
                                canCollect = true,
                                canFollow = true,
                            ),
                        )
                        else -> CoreJson.encodeToString(
                            Detail(
                                card = MediaCard(
                                    source = zhihuMode,
                                    id = "question:1001",
                                    title = "如何评价 2026 年移动端 Compose 性能演进？",
                                    totalEpisodes = 288,
                                    extra = JsonObject(
                                        mapOf(
                                            "contentKind" to JsonPrimitive("question"),
                                            "workId" to JsonPrimitive("question:1001"),
                                            "answerCount" to JsonPrimitive(288),
                                            "followerCount" to JsonPrimitive(4520),
                                            "questionDesc" to JsonPrimitive(longQuestionDesc),
                                        ),
                                    ),
                                ),
                                description = longQuestionDesc,
                                routes = listOf(
                                    Route(
                                        id = "auto",
                                        name = "默认排序",
                                        episodes = listOf(
                                            Episode(index = 0, id = "answer:2001|answer:2001", title = "林知微 · 1.2万 赞同"),
                                            Episode(index = 1, id = "answer:2002|answer:2002", title = "陈远舟 · 680 赞同"),
                                        ),
                                    ),
                                ),
                                canCollect = true,
                            ),
                        )
                    }
                    "/api/v1/modes/zhihu/chapter" -> when {
                        url.queryParameter("item").orEmpty().contains("2002") -> CoreJson.encodeToString(
                            ReadChapter(
                                bookId = "question:1001",
                                itemId = "answer:2002",
                                title = "陈远舟 · 680 赞同",
                                index = 1,
                                total = 2,
                                prevId = "answer:2001",
                                paragraphs = listOf(
                                    "第二条回答：从渲染管线角度补充一个关键数据。",
                                    "发布于 2026-12-21 19:20",
                                ),
                            ),
                        )
                        else -> CoreJson.encodeToString(
                            ReadChapter(
                                bookId = "question:1001",
                                itemId = "answer:2001",
                                title = "林知微 · 1.2万 赞同",
                                index = 0,
                                total = 2,
                                nextId = "answer:2002",
                                paragraphs = listOf(
                                    "第一条回答：强跳过模式和增量重组大幅降低了帧耗时。",
                                    "",
                                    "实际在信息流长列表里滑动掉帧率下降超过一半。",
                                    "发布于 2026-12-21 18:00",
                                ),
                                images = listOf(
                                    ReadImage(index = 1, url = "https://picx.zhimg.com/v2-demo-chart.jpg", ratio = 0.6),
                                ),
                            ),
                        )
                    }
                    "/api/v1/play/interact" -> {
                        recordedInteracts.add(request.body.readUtf8())
                        CoreJson.encodeToString(PlayActions(canLike = true, liked = true, likeCount = 12501))
                    }
                    "/api/v1/modes/zhihu/comments" -> """{"items":[],"hasMore":false,"canPost":true,"total":0}"""
                    "/api/v1/auth/status" -> """{"modes":{}}"""
                    "/api/v1/settings" -> """{}"""
                    "/api/v1/hub/history" -> """{"items":[]}"""
                    else -> "{}"
                }
                return MockResponse().setResponseCode(200).setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        runCatching { server.shutdown() }
        ShadowLooper.idleMainLooper()
    }

    private fun newViewModel(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val baseUrl = server.url("/").toString().trimEnd('/')
        val ep = CoreEndpoint(apiBaseUrl = baseUrl, mediaBaseUrl = baseUrl, token = "tok")
        return AppViewModel(
            app = app,
            startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.Ready(ep) },
        )
    }

    @Test
    fun zhihuRoutingNeverOpensNovelReaderAndSupportsDynamicFeedLayout() {
        val zhihuInfo = ModeInfo(id = zhihuMode, label = "知乎", isPlugin = true, layout = LAYOUT_FEED)
        val customFeedPlugin = Mode.of("custom_qa")
        val customInfo = ModeInfo(id = customFeedPlugin, label = "问答", isPlugin = true, layout = LAYOUT_FEED)

        assertFalse("zhihu must not be routed to novel ReaderScreen", isReadableSource(zhihuMode))
        assertTrue(isFeedLayoutMode(zhihuMode, zhihuInfo))
        assertTrue(isFeedLayoutMode(customFeedPlugin, customInfo))
        assertEquals(PhoneCardStyle.ZHIHU_FEED, phoneCardStyleFor(zhihuMode, hongguoList = false))

        val questionCard = MediaCard(zhihuMode, "question:1001", "问题", extra = JsonObject(mapOf("contentKind" to JsonPrimitive("question"))))
        val answerCard = MediaCard(zhihuMode, "answer:2001", "回答", extra = JsonObject(mapOf("contentKind" to JsonPrimitive("answer"))))
        val articleCard = MediaCard(zhihuMode, "article:3001", "专栏", extra = JsonObject(mapOf("contentKind" to JsonPrimitive("article"))))
        val pinGalleryCard = MediaCard(zhihuMode, "pin:4001", "想法", extra = JsonObject(mapOf("contentKind" to JsonPrimitive("gallery"))))
        val videoCard = MediaCard(zhihuMode, "zvideo:5001", "视频", extra = JsonObject(mapOf("contentKind" to JsonPrimitive("video"))))
        val userCard = MediaCard(zhihuMode, "user:linzhiwei", "林知微")
        val dynamicFeedCard = MediaCard(customFeedPlugin, "q:1", "自定义问答")

        assertEquals(PhoneCardRoute.DETAIL, phoneCardRouteFor(questionCard, zhihuInfo))
        assertEquals(PhoneCardRoute.DETAIL, phoneCardRouteFor(answerCard, zhihuInfo))
        assertEquals(PhoneCardRoute.DETAIL, phoneCardRouteFor(articleCard, zhihuInfo))
        assertEquals(PhoneCardRoute.DETAIL, phoneCardRouteFor(pinGalleryCard, zhihuInfo))
        assertEquals(PhoneCardRoute.LONG_PLAYER, phoneCardRouteFor(videoCard, zhihuInfo))
        assertEquals(PhoneCardRoute.CREATOR, phoneCardRouteFor(userCard, zhihuInfo))
        assertEquals(PhoneCardRoute.DETAIL, phoneCardRouteFor(dynamicFeedCard, customInfo))
        assertNotEquals(PhoneCardRoute.READER, phoneCardRouteFor(questionCard, zhihuInfo))
        // Novel modes still open the novel reader.
        assertEquals(PhoneCardRoute.READER, phoneCardRouteFor(MediaCard(Mode.FANQIE, "book-1")))
    }

    @Test
    fun feedCardModelAndArticleFormatterMatchOfficialZhihuMetadata() {
        val answerCard = MediaCard(
            source = zhihuMode,
            id = "answer:2001",
            title = "如何评价移动端性能演进？",
            author = "林知微",
            cover = "https://picx.zhimg.com/cover.jpg",
            extra = JsonObject(
                mapOf(
                    "contentKind" to JsonPrimitive("answer"),
                    "workId" to JsonPrimitive("question:1001"),
                    "authorHeadline" to JsonPrimitive("Android 架构师"),
                    "excerpt" to JsonPrimitive("核心在于减少无效测量。"),
                    "upvoteCount" to JsonPrimitive(12500),
                    "collectCount" to JsonPrimitive(340),
                    "commentCount" to JsonPrimitive(89),
                    "answerCount" to JsonPrimitive(288),
                    "followerCount" to JsonPrimitive(4520),
                    "questionDesc" to JsonPrimitive(longQuestionDesc),
                    "questionImages" to JsonArray(listOf(JsonPrimitive("https://picx.zhimg.com/q1.jpg"))),
                ),
            ),
        )
        val model = ZhihuFeedCardModel.from(answerCard, hotRank = 1)
        assertEquals(1, model.hotRank)
        assertEquals("1.3万", ZhihuFeedCardModel.formatCount(13000))
        assertEquals("1.2万", ZhihuFeedCardModel.formatCount(12000))
        assertEquals("1万", ZhihuFeedCardModel.formatCount(10000))
        assertEquals("340", model.collectText)
        assertEquals("89", model.commentText)
        assertEquals("Android 架构师", model.authorHeadline)
        assertTrue(model.isPortraitMedia)
        assertFalse(model.showQuestionSummary)

        val chapter = ReadChapter(
            bookId = "question:1001",
            itemId = "answer:2001",
            paragraphs = listOf("第一段正文", "", "第二段正文", "发布于 2026-12-21 18:00"),
            images = listOf(ReadImage(index = 1, url = "https://picx.zhimg.com/img1.jpg", ratio = 0.75)),
        )
        val (blocks, gallery) = ZhihuArticleFormatter.buildBlocks(chapter, detail = null, fallbackExcerpt = "")
        assertEquals(4, blocks.size)
        assertEquals(ZhihuArticleBlock.Paragraph("第一段正文", isTimestamp = false), blocks[0])
        assertEquals(ZhihuArticleBlock.Image("https://picx.zhimg.com/img1.jpg", 0.75, 0), blocks[1])
        assertEquals(ZhihuArticleBlock.Paragraph("第二段正文", isTimestamp = false), blocks[2])
        assertEquals(ZhihuArticleBlock.Paragraph("发布于 2026-12-21 18:00", isTimestamp = true), blocks[3])
        assertEquals(listOf("https://picx.zhimg.com/img1.jpg"), gallery)

        val meta = ZhihuArticleFormatter.questionMetaText(answerCard, rootDetail = null, episodes = emptyList())
        assertEquals("全部回答 · 288 · 4,520 个关注 ›", meta)
        assertTrue(ZhihuArticleFormatter.shouldCollapseQuestionDescription(longQuestionDesc, emptyList()))
        assertEquals("https://www.zhihu.com/answer/2001", ZhihuArticleFormatter.shareUrl(answerCard))
    }

    @Test
    fun phoneZhihuFeedRendersRecommendAndHotAndOpensVerticalDetailNotNovelReader() {
        val vm = newViewModel()
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                AppRoot(vm)
            }
        }
        compose.awaitMain { vm.core == CoreUi.Ready && vm.modes.any { it.id == zhihuMode } }
        compose.runMain {
            vm.chooseMode(zhihuMode)
        }
        compose.awaitMain {
            vm.mode == zhihuMode &&
                vm.channelId == "recommend" &&
                vm.feeds[vm.feedKey(zhihuMode, "recommend")]?.load is Load.Ready
        }

        // 1. Recommend tab renders official Zhihu vertical feed list
        compose.onNodeWithTag(ZHIHU_FEED_LIST_TAG).assertIsDisplayed()
        compose.onNodeWithText("如何评价 2026 年移动端 Compose 性能演进？").assertIsDisplayed()
        compose.onNodeWithText("林知微").assertIsDisplayed()
        compose.onNodeWithText("Android 系统架构师").assertIsDisplayed()
        compose.onNodeWithText("从布局测量到合成管线，今年的变化非常扎实。").assertIsDisplayed()

        // 2. Switching to 热榜 renders Hot list rank badges and heat stats
        compose.onNodeWithText("热榜").performClick()
        compose.awaitMain {
            vm.channelId == "hot" && vm.feeds[vm.feedKey(zhihuMode, "hot")]?.load is Load.Ready
        }
        compose.onNodeWithContentDescription("热榜第 1 名").assertIsDisplayed()
        compose.onNodeWithText("1280 万热度 · 288 回答").assertIsDisplayed()
        compose.onNodeWithContentDescription("热榜第 2 名").assertIsDisplayed()

        // 3. Tapping a question opens PhoneZhihuDetailScreen (NEVER ReaderScreen)
        compose.onNodeWithText("如何评价 2026 年移动端 Compose 性能演进？").performClick()
        compose.awaitMain { vm.remote == RemoteState.DetailSheet }
        assertNull("Zhihu must not open novel ReaderScreen", vm.reader)
        compose.onNodeWithTag(ZHIHU_DETAIL_SCREEN_TAG).assertIsDisplayed()

        // Wait for question detail + first answer chapter + answer author detail
        compose.awaitMain {
            compose.onAllNodes(hasText("第一条回答：强跳过模式和增量重组大幅降低了帧耗时。")).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag(ZHIHU_DETAIL_META_TAG).assertIsDisplayed()
        compose.onNodeWithText("全部回答 · 288 · 4,520 个关注 ›").assertIsDisplayed()
        compose.onNodeWithText("展开问题描述").assertIsDisplayed()

        // 4. Collapsible question description expands & collapses
        compose.onNodeWithTag(ZHIHU_DETAIL_QDESC_TOGGLE_TAG).performClick()
        compose.idleMain()
        compose.onNodeWithText("收起").assertIsDisplayed()

        // 5. Upvote action in bottom bar sends like interaction for active answer
        compose.onNodeWithContentDescription("赞同").performClick()
        compose.awaitMain { recordedInteracts.isNotEmpty() }
        assertTrue(
            "expected upvote on active answer:2001, got ${recordedInteracts.first()}",
            recordedInteracts.first().contains("answer:2001") && recordedInteracts.first().contains("\"like\""),
        )

        // 6. Switch to next answer under the same question
        compose.onNodeWithTag(ZHIHU_DETAIL_BODY_TAG).performScrollToNode(hasText("下一回答 ›"))
        compose.onNodeWithText("下一回答 ›").performClick()
        compose.awaitMain {
            compose.onAllNodes(hasText("第二条回答：从渲染管线角度补充一个关键数据。")).fetchSemanticsNodes().isNotEmpty()
        }
        compose.awaitMain {
            compose.onAllNodesWithText("陈远舟").fetchSemanticsNodes().size >= 2
        }
        compose.onAllNodesWithText("陈远舟").onFirst().assertIsDisplayed()
        compose.onNodeWithTag(ZHIHU_DETAIL_BODY_TAG).performScrollToNode(hasText("第 2 / 2 个回答"))
        compose.onNodeWithText("第 2 / 2 个回答").assertIsDisplayed()

        // 7. Answer picker sheet lets users jump back to answer 1
        compose.onNodeWithText("第 2 / 2 个回答").performClick()
        compose.idleMain()
        compose.onNodeWithText("切换回答（共 2 条已加载）").assertIsDisplayed()
        compose.onNodeWithText("林知微 · 1.2万 赞同").performClick()
        compose.awaitMain {
            compose.onAllNodes(hasText("第一条回答：强跳过模式和增量重组大幅降低了帧耗时。")).fetchSemanticsNodes().isNotEmpty()
        }
    }
}
