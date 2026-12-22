package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.ui.phone.castCreatorAuthorId
import dev.margbug.mydouyin.tv.ui.phone.castMembersOf
import dev.margbug.mydouyin.tv.ui.phone.detailCommentTargetId
import dev.margbug.mydouyin.tv.ui.phone.detailPrimaryLabel
import dev.margbug.mydouyin.tv.ui.phone.parseDetailSeasons
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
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
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneDetailParityTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val detailIds = CopyOnWriteArrayList<String>()
    private val commentIds = CopyOnWriteArrayList<String>()

    private val season1 = MediaCard(
        source = Mode.RENREN,
        id = "rr1",
        title = "权力的游戏",
        totalEpisodes = 3,
        extra = buildJsonObject {
            put("commentCount", 1234)
            put("seasons", JsonArray(listOf(
                buildJsonObject { put("id", "rr1"); put("title", "权力的游戏"); put("label", "第1季"); put("seasonNumber", 1); put("current", true) },
                buildJsonObject { put("id", "rr2"); put("title", "权力的游戏 第二季"); put("label", "第2季"); put("seasonNumber", 2) },
            )))
        },
    )

    private fun episodes(prefix: String, badgeAt: Int = -1) = List(3) { i ->
        Episode(
            index = i,
            id = "$prefix-ep$i",
            title = "第${i + 1}集",
            extra = if (i == badgeAt) buildJsonObject { put("badge", "VIP") } else buildJsonObject {},
        )
    }

    private val season1Detail = Detail(
        card = season1,
        description = "第一季简介",
        year = "2011",
        actors = listOf("张三", "李四"),
        routes = listOf(Route("r", "选集", episodes("s1"))),
        resumeRouteId = "r",
        canCollect = true,
    )

    private val season2Detail = Detail(
        card = MediaCard(Mode.RENREN, "rr2", "权力的游戏 第二季", totalEpisodes = 3),
        description = "第二季简介",
        routes = listOf(Route("r", "选集", episodes("s2", badgeAt = 1))),
        resumeRouteId = "r",
    )

    @Before
    fun setUp() {
        val app = compose.activity.application
        app.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val body = when (url.encodedPath) {
                    "/api/v1/modes/bili/channels" -> """{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}"""
                    "/api/v1/modes/bili/feed" -> CoreJson.encodeToString(FeedPage.serializer(), FeedPage())
                    "/api/v1/modes/renren/detail" -> {
                        val id = url.queryParameter("id").orEmpty()
                        detailIds.add(id)
                        CoreJson.encodeToString(Detail.serializer(), if (id == "rr2") season2Detail else season1Detail)
                    }
                    "/api/v1/modes/renren/comments" -> {
                        commentIds.add(url.queryParameter("id").orEmpty())
                        CoreJson.encodeToString(
                            CommentPage.serializer(),
                            CommentPage(items = listOf(Comment(id = "c1", author = "观众甲", text = "龙妈太好看了")), total = 1),
                        )
                    }
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun awaitCondition(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun openSeason1(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        awaitCondition { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        compose.runMain { vm.selectMode(Mode.BILI) }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }
        compose.runMain { vm.openDetail(season1) }
        awaitCondition { vm.detail?.load is Load.Ready }
        return vm
    }

    /** The page's own LazyColumn: the season, cast and related rows scroll sideways. */
    private fun detailList() =
        compose.onNode(hasScrollToNodeAction() and SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange))

    @Test
    fun seasonsComeFromExtraOrFromRelatedSeasonAdaptations() {
        val fromExtra = parseDetailSeasons(season1, emptyList(), currentEpisodes = 3)
        assertEquals(listOf("rr1", "rr2"), fromExtra.map { it.id })
        assertTrue(fromExtra[0].current)
        assertEquals(3, fromExtra[0].episodeCount)
        assertEquals("第2季", fromExtra[1].label)

        // Hongguo and Renren also (or only) list sibling seasons in `related` with adaptationKind == "season".
        val current = MediaCard(Mode.HONGGUO, "1001", "好一个乖乖女 第一季", totalEpisodes = 80)
        val related = listOf(
            MediaCard(Mode.HONGGUO, "1003", "好一个乖乖女 第三季", badge = "待上线", extra = buildJsonObject {
                put("adaptationKind", "season"); put("seasonLabel", "第三季"); put("reservationOnly", true)
            }),
            MediaCard(Mode.HONGGUO, "9", "别的短剧"),
            MediaCard(Mode.HONGGUO, "1002", "好一个乖乖女 第二季", totalEpisodes = 60, extra = buildJsonObject {
                put("adaptationKind", "season"); put("seasonLabel", "第二季")
            }),
        )
        val fallback = parseDetailSeasons(current, related, currentEpisodes = 80)
        assertEquals(listOf("1001", "1002", "1003"), fallback.map { it.id })
        assertEquals(listOf(1, 2, 3), fallback.map { it.number })
        assertTrue(fallback[0].current)
        assertFalse(fallback[1].upcoming)
        assertTrue(fallback[2].upcoming)
        assertEquals(60, fallback[1].episodeCount)

        assertTrue(parseDetailSeasons(MediaCard(Mode.BILI, "x"), listOf(MediaCard(Mode.BILI, "y"))).isEmpty())
    }

    @Test
    fun primaryActionTitlesFollowIos() {
        val eps = List(5) { Episode(it, "e$it") }
        val video = Detail(resumeEpisodeIndex = 2, resumePositionSec = 30)
        assertEquals("续播 第3集", detailPrimaryLabel(Mode.RENREN, video, eps, upcoming = false))
        assertEquals("续播 02:05", detailPrimaryLabel(Mode.BILI, Detail(resumePositionSec = 125), eps.take(1), upcoming = false))
        assertEquals("开始观看", detailPrimaryLabel(Mode.BILI, Detail(), eps, upcoming = false))
        assertEquals("暂未上线", detailPrimaryLabel(Mode.HONGGUO, video, eps, upcoming = true))
        assertEquals("续读 第5章", detailPrimaryLabel(Mode.FANQIE, Detail(resumeRouteId = "r", resumeEpisodeIndex = 4), eps, upcoming = false))
        assertEquals("立即阅读", detailPrimaryLabel(Mode.FANQIE, Detail(), eps, upcoming = false))
        assertEquals("续听 第2期", detailPrimaryLabel(Mode.XIMALAYA, Detail(resumeEpisodeIndex = 1), eps, upcoming = false))
        assertEquals("立即收听", detailPrimaryLabel(Mode.XIMALAYA, Detail(), eps, upcoming = false))
        // Collections keep Android's play-all wording.
        assertEquals("继续播放 第3集 00:30", detailPrimaryLabel(Mode.BILI, video, eps, upcoming = false, collection = true))
        assertEquals("▶ 全部播放", detailPrimaryLabel(Mode.DOUYIN, Detail(), eps, upcoming = false, collection = true))
    }

    @Test
    fun castTilesOpenTheUploaderFeedOrANameSearchProfile() {
        val members = castMembersOf(listOf("龙妈 · 艾米莉亚", "雪诺", " "), Mode.RENREN)
        assertEquals(listOf("艾米莉亚", "雪诺"), members.map { it.name })
        assertEquals(listOf("龙妈", "主演"), members.map { it.role })
        assertEquals("作者", castMembersOf(listOf("天蚕土豆"), Mode.FANQIE).single().role)

        val upload = MediaCard(Mode.BILI, "BV1", author = "老番茄", authorId = "546195")
        assertEquals("546195", castCreatorAuthorId(upload, "老番茄"))
        assertEquals("cast:声优甲", castCreatorAuthorId(upload, "声优甲"))

        // Hongguo comments are per episode; other modes take the title id.
        assertEquals("1001:ep7", detailCommentTargetId(MediaCard(Mode.HONGGUO, "1001"), "ep7"))
        assertEquals("rr1", detailCommentTargetId(season1, "ep7"))
    }

    @Test
    fun seasonTabSwitchesInPlaceAndCommentsFollowTheActiveSeason() {
        val vm = openSeason1()
        compose.onNodeWithText("第 1 季").assertIsDisplayed()
        compose.onNodeWithText("第 2 季").assertIsDisplayed().performClick()
        awaitCondition { "rr2" in detailIds }

        // The same page (no new detail pushed) now shows season 2's synopsis and its VIP-badged tile.
        assertEquals("rr1", vm.detail?.card?.id)
        assertEquals(1, vm.phoneNav.depth)
        detailList().performScrollToNode(hasText("第二季简介"))
        compose.onNodeWithText("第二季简介").assertIsDisplayed()
        detailList().performScrollToNode(hasContentDescription("第2集，VIP"))
        compose.onNodeWithContentDescription("第2集，VIP").assertIsDisplayed()

        // Top nav comment button: the comments open for the season on screen.
        compose.onNodeWithContentDescription("剧评").performClick()
        awaitCondition { "rr2" in commentIds }
        compose.onNodeWithText("龙妈太好看了").assertIsDisplayed()
    }

    @Test
    fun bottomCommentsRowAndCastShelfAreWired() {
        val vm = openSeason1()
        detailList().performScrollToNode(hasText("查看全部剧评"))
        compose.onNodeWithText("1234 条").assertIsDisplayed()
        compose.onNodeWithText("查看全部剧评").performClick()
        awaitCondition { "rr1" in commentIds }
        compose.onNodeWithText("龙妈太好看了").assertIsDisplayed()
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.idleMain()

        detailList().performScrollToNode(hasContentDescription("张三，主演"))
        compose.onNodeWithContentDescription("张三，主演").performClick()
        awaitCondition { vm.creator != null }
        assertEquals(Mode.RENREN, vm.creator?.source)
        assertEquals("cast:张三", vm.creator?.authorId)
    }
}
