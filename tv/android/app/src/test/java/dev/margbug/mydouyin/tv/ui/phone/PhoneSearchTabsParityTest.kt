package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.idleMain
import dev.margbug.mydouyin.tv.ui.runMain
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneSearchTabsParityTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @Before
    fun setUp() {
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/search/suggest" -> PhoneTestCore.json("""{"suggestions":[],"hot":["美食"],"recent":[]}""")
                "/api/v1/search" -> {
                    val mode = url.queryParameter("mode")
                    val cursor = url.queryParameter("cursor").orEmpty()
                    when {
                        mode == "douyin" && cursor == "search-live:2" -> PhoneTestCore.json(
                            CoreJson.encodeToString(
                                SearchResponse(
                                    sections = listOf(
                                        SearchSection(
                                            source = Mode.DOUYIN,
                                            kind = "live",
                                            label = "直播",
                                            items = listOf(
                                                MediaCard(
                                                    source = Mode.DOUYIN,
                                                    id = "live:room3",
                                                    title = "顺德鱼生深夜直播",
                                                    subtitle = "4200 在看",
                                                    author = "顺德老字号",
                                                    authorId = "sec_live3",
                                                    aspect = Aspect.VERTICAL,
                                                    badge = "直播",
                                                    isLive = true,
                                                    isVertical = true,
                                                ),
                                            ),
                                        ),
                                    ),
                                ),
                            ),
                        )
                        mode == "douyin" && cursor == "search:2" -> PhoneTestCore.json(
                            CoreJson.encodeToString(
                                SearchResponse(
                                    sections = listOf(
                                        SearchSection(
                                            source = Mode.DOUYIN,
                                            kind = "video",
                                            label = "视频",
                                            items = listOf(
                                                MediaCard(
                                                    source = Mode.DOUYIN,
                                                    id = "vid_9",
                                                    title = "柳州螺蛳粉灵魂酸笋",
                                                    author = "广西味道",
                                                    authorId = "a9",
                                                    aspect = Aspect.VERTICAL,
                                                    badge = "01:42",
                                                    isVertical = true,
                                                ),
                                            ),
                                        ),
                                    ),
                                ),
                            ),
                        )
                        mode == "douyin" -> PhoneTestCore.json(CoreJson.encodeToString(douyinMultiSectionResponse()))
                        mode == "bili" -> PhoneTestCore.json(CoreJson.encodeToString(biliMultiKindResponse()))
                        mode.isNullOrEmpty() || mode == "all" -> PhoneTestCore.json(CoreJson.encodeToString(globalMultiPlatformResponse()))
                        else -> PhoneTestCore.json("""{"sections":[]}""")
                    }
                }
                else -> null
            }
        }
        core.start()
    }

    @After
    fun tearDown() = core.stop()

    private fun openDouyinSearchAndSubmit(query: String = "美食"): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN)
        compose.runMain {
            vm.openModeSearch(Mode.DOUYIN)
            vm.setSearchText(query)
        }
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                MyDouyinTvTheme(Color(0xFFFE2C55)) {
                    PhoneSearchScreen(vm)
                }
            }
        }
        compose.runMain { vm.submitSearch(query, allSources = false) }
        core.await { vm.search.submission?.load is Load.Ready }
        compose.idleMain()
        return vm
    }

    private fun searchRequestCount(): Int =
        core.requests.count { it.first.requestUrl?.encodedPath == "/api/v1/search" }

    @Test
    fun douyinSecondaryTabsSwitchCleanlyWithoutRedundantRequests() {
        openDouyinSearchAndSubmit()
        assertEquals("Initial 综合 load should fire only 1 search request (no premature pagination)", 1, searchRequestCount())

        // Secondary tab bar is shown with all 4 tabs, defaulting to 综合.
        compose.onNodeWithTag(PHONE_SEARCH_RESULT_TAB_BAR_TAG).assertIsDisplayed()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.ALL)).assertIsSelected()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.VIDEO)).assertIsNotSelected()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.LIVE)).assertIsNotSelected()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.USER)).assertIsNotSelected()

        // In 综合: top 3 users are previewed with「查看全部 5 位」, users 4-5 are hidden.
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u1")).assertExists()
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u2")).assertExists()
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u3")).assertExists()
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u4")).assertDoesNotExist()
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u5")).assertDoesNotExist()
        compose.onNodeWithText("查看全部 5 位").assertExists()

        // Live rooms stay compact with「查看全部」-> 直播, and videos surface below.
        compose.onNodeWithText("成都夜市现场直播").assertExists()
        compose.onNodeWithText("查看全部").assertExists()

        // Switch to 视频 tab: video-only view with zero user rows or live rooms, no extra request.
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.VIDEO)).performClick()
        compose.idleMain()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.VIDEO)).assertIsSelected()
        compose.onNodeWithText("乐山跷脚牛肉探店").assertIsDisplayed()
        compose.onNodeWithText("十块钱一碗的重庆小面").assertExists()
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u1")).assertDoesNotExist()
        compose.onNodeWithText("成都夜市现场直播").assertDoesNotExist()
        assertEquals(1, searchRequestCount())

        // Switch to 用户 tab: all 5 users appear uncapped, zero videos/lives, no extra request.
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.USER)).performClick()
        compose.idleMain()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.USER)).assertIsSelected()
        for (i in 1..5) {
            compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u$i")).assertExists()
        }
        compose.onNodeWithText("乐山跷脚牛肉探店").assertDoesNotExist()
        compose.onNodeWithText("成都夜市现场直播").assertDoesNotExist()
        assertEquals(1, searchRequestCount())

        // Switch to 直播 tab: full live rooms view directly, no users or videos.
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.LIVE)).performClick()
        compose.idleMain()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.LIVE)).assertIsSelected()
        compose.onNodeWithText("成都夜市现场直播").assertIsDisplayed()
        compose.onNodeWithText("潮汕牛肉火锅现切").assertExists()
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u1")).assertDoesNotExist()
        compose.onNodeWithText("乐山跷脚牛肉探店").assertDoesNotExist()
    }

    @Test
    fun seeAllActionsJumpDirectlyToUserAndLiveTabs() {
        openDouyinSearchAndSubmit()
        assertEquals(1, searchRequestCount())

        // Tapping「查看全部 5 位」from 综合 jumps directly to 用户 tab and shows all 5 users.
        compose.onNodeWithText("查看全部 5 位").performClick()
        compose.idleMain()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.USER)).assertIsSelected()
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u4")).assertExists()
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u5")).assertExists()
        assertEquals(1, searchRequestCount())

        // Return to 综合 and tap「查看全部」on live section -> jumps directly to 直播 tab.
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.ALL)).performClick()
        compose.idleMain()
        compose.onNodeWithText("查看全部").performClick()
        compose.idleMain()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.LIVE)).assertIsSelected()
        compose.onNodeWithText("成都夜市现场直播").assertIsDisplayed()
        compose.onNodeWithText("乐山跷脚牛肉探店").assertDoesNotExist()
        // No redundant base search (cursor="") was fired by tab switching.
        val baseSearches = core.requests.count {
            it.first.requestUrl?.encodedPath == "/api/v1/search" &&
                it.first.requestUrl?.queryParameter("cursor").isNullOrEmpty()
        }
        assertEquals(1, baseSearches)
    }

    @Test
    fun userRowsRenderAsCompactFullWidthVerticalRowsAndOpenCreator() {
        val vm = openDouyinSearchAndSubmit()

        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.USER)).performClick()
        compose.idleMain()

        val bounds = (1..5).map { idx ->
            compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u$idx")).getUnclippedBoundsInRoot()
        }
        // Full-width rows (390dp screen width - 16dp*2 horizontal margins = 358dp) & compact height (< 100dp).
        bounds.forEachIndexed { index, rect ->
            assertEquals("User row $index should span full content width", 358f, rect.width.value, 4f)
            assertTrue("User row $index height (${rect.height}) should stay compact (< 100dp)", rect.height < 100.dp)
        }
        // Single-column vertical stacking: identical left edge, strictly increasing top edge.
        for (i in 1 until bounds.size) {
            assertEquals("Rows must share left edge", bounds[0].left.value, bounds[i].left.value, 1f)
            assertTrue("Row $i must sit vertically below row ${i - 1}", bounds[i].top > bounds[i - 1].bottom)
        }

        // Verify metadata rendering: nickname, live badge, stats subtitle, bio, and extra-based fallback stats.
        compose.onNodeWithText("美食博主1号").assertExists()
        compose.onNodeWithText("直播中").assertExists()
        compose.onNodeWithText("12.3万粉丝 · 48作品").assertExists()
        compose.onNodeWithText("专注川渝街头小吃探店").assertExists()
        // Row 5 has empty subtitle and computes stats from extra.followers/works.
        compose.onNodeWithText("1.8万粉丝 · 10作品").assertExists()

        // Tapping a user row opens the creator profile.
        compose.onNodeWithTag(phoneSearchUserRowTag("user:sec_u1")).performClick()
        compose.idleMain()
        assertNotNull("Tapping user row must open creator profile", vm.creator)
        assertEquals("sec_u1", vm.creator?.authorId)
        assertEquals(Mode.DOUYIN, vm.creator?.source)
    }

    @Test
    fun perTabLoadMorePreservesCursorIndependently() {
        val vm = openDouyinSearchAndSubmit()
        assertEquals(1, searchRequestCount())

        // Switch to 直播 tab and load next page using live's cursor.
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.LIVE)).performClick()
        compose.idleMain()
        core.await {
            val liveSec = vm.search.submission?.load?.let { (it as? Load.Ready)?.value }
                ?.sections?.firstOrNull { it.kind == "live" }
            liveSec?.items?.any { it.id == "live:room3" } == true
        }
        compose.idleMain()
        compose.onNodeWithText("顺德鱼生深夜直播").assertExists()

        // Switch to 视频 tab and trigger its vertical loadMore button cleanly.
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.VIDEO)).performClick()
        compose.idleMain()
        val videoSection = vm.search.submission?.load?.let { (it as? Load.Ready)?.value }
            ?.sections?.first { it.kind == "video" }!!
        compose.runMain { vm.loadMoreSearch(videoSection) }
        core.await {
            val vidSec = vm.search.submission?.load?.let { (it as? Load.Ready)?.value }
                ?.sections?.firstOrNull { it.kind == "video" }
            vidSec?.items?.any { it.id == "vid_9" } == true
        }
        compose.idleMain()

        val cursors = core.requests
            .filter { it.first.requestUrl?.encodedPath == "/api/v1/search" }
            .mapNotNull { it.first.requestUrl?.queryParameter("cursor")?.takeIf(String::isNotEmpty) }
        assertTrue("Expected live cursor in requests: $cursors", "search-live:2" in cursors)
        assertTrue("Expected video cursor in requests: $cursors", "search:2" in cursors)
    }

    @Test
    fun activeTabResetsOnNewQueryOrModeChangeAndHidesInGlobalSearch() {
        val vm = openDouyinSearchAndSubmit("美食")

        // Switch to 用户 tab, then submit a new query -> resets to 综合.
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.USER)).performClick()
        compose.idleMain()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.USER)).assertIsSelected()

        compose.runMain {
            vm.setSearchText("火锅")
            vm.submitSearch("火锅", allSources = false)
        }
        core.await { vm.search.submission?.query == "火锅" && vm.search.submission?.load is Load.Ready }
        compose.idleMain()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.ALL)).assertIsSelected()

        // Switch to 视频 tab, then scroll mode chip strip and tap 全部 (global multi-mode search) -> tab bar hides cleanly.
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.VIDEO)).performClick()
        compose.idleMain()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.VIDEO)).assertIsSelected()

        compose.onNodeWithTag("phone_search_scope_row").performScrollToIndex(0)
        compose.idleMain()
        compose.onNodeWithText("全部").performClick()
        core.await { vm.search.submission?.mode == null && vm.search.submission?.load is Load.Ready }
        compose.idleMain()
        compose.onNodeWithTag(PHONE_SEARCH_RESULT_TAB_BAR_TAG).assertDoesNotExist()
        compose.onNodeWithText("全局视频结果").assertExists()

        // Non-Douyin single mode with multiple section kinds (e.g., Bilibili user + video) shows matching tabs.
        compose.onNodeWithTag("phone_search_scope_row").performScrollToIndex(2)
        compose.idleMain()
        compose.onAllNodesWithText("哔哩哔哩")[0].performClick()
        core.await { vm.search.submission?.mode == Mode.BILI && vm.search.submission?.load is Load.Ready }
        compose.idleMain()
        compose.onNodeWithTag(PHONE_SEARCH_RESULT_TAB_BAR_TAG).assertIsDisplayed()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.ALL)).assertIsSelected()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.VIDEO)).assertExists()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.USER)).assertExists()
        compose.onNodeWithTag(phoneSearchResultTabTag(PhoneSearchResultTab.LIVE)).assertDoesNotExist()
    }

    private fun douyinMultiSectionResponse(): SearchResponse = SearchResponse(
        sections = listOf(
            SearchSection(
                source = Mode.DOUYIN,
                kind = "user",
                label = "用户",
                items = listOf(
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "user:sec_u1",
                        title = "美食博主1号",
                        subtitle = "12.3万粉丝 · 48作品",
                        author = "美食博主1号",
                        authorId = "sec_u1",
                        aspect = Aspect.PORTRAIT,
                        badge = "直播中",
                        extra = buildJsonObject {
                            put("kind", "user")
                            put("signature", "专注川渝街头小吃探店")
                            put("followers", 123000)
                            put("works", 48)
                        },
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "user:sec_u2",
                        title = "美食博主2号",
                        subtitle = "8.4万粉丝 · 22作品",
                        author = "美食博主2号",
                        authorId = "sec_u2",
                        aspect = Aspect.PORTRAIT,
                        extra = buildJsonObject {
                            put("kind", "user")
                            put("signature", "家庭快手菜教程")
                        },
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "user:sec_u3",
                        title = "美食博主3号",
                        subtitle = "5.1万粉丝 · 19作品",
                        author = "美食博主3号",
                        authorId = "sec_u3",
                        aspect = Aspect.PORTRAIT,
                        extra = buildJsonObject { put("kind", "user") },
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "user:sec_u4",
                        title = "美食博主4号",
                        subtitle = "3.2万粉丝 · 15作品",
                        author = "美食博主4号",
                        authorId = "sec_u4",
                        aspect = Aspect.PORTRAIT,
                        extra = buildJsonObject { put("kind", "user") },
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "user:sec_u5",
                        title = "美食博主5号",
                        subtitle = "",
                        author = "美食博主5号",
                        authorId = "sec_u5",
                        aspect = Aspect.PORTRAIT,
                        extra = buildJsonObject {
                            put("kind", "user")
                            put("followers", 18000)
                            put("works", 10)
                        },
                    ),
                ),
            ),
            SearchSection(
                source = Mode.DOUYIN,
                kind = "live",
                label = "直播",
                nextCursor = "search-live:2",
                items = listOf(
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "live:room1",
                        title = "成都夜市现场直播",
                        subtitle = "2.4万 在看",
                        author = "美食博主1号",
                        authorId = "sec_u1",
                        aspect = Aspect.VERTICAL,
                        badge = "直播",
                        isLive = true,
                        isVertical = true,
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "live:room2",
                        title = "潮汕牛肉火锅现切",
                        subtitle = "8900 在看",
                        author = "汕头老店",
                        authorId = "sec_live2",
                        aspect = Aspect.VERTICAL,
                        badge = "直播",
                        isLive = true,
                        isVertical = true,
                    ),
                ),
            ),
            SearchSection(
                source = Mode.DOUYIN,
                kind = "video",
                label = "视频",
                nextCursor = "search:2",
                items = listOf(
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "vid_1",
                        title = "乐山跷脚牛肉探店",
                        author = "川味老饕",
                        authorId = "a1",
                        aspect = Aspect.VERTICAL,
                        badge = "01:28",
                        isVertical = true,
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "vid_2",
                        title = "十块钱一碗的重庆小面",
                        author = "山城食记",
                        authorId = "a2",
                        aspect = Aspect.VERTICAL,
                        badge = "00:56",
                        isVertical = true,
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "vid_3",
                        title = "广州早茶点单攻略",
                        author = "粤菜阿明",
                        authorId = "a3",
                        aspect = Aspect.VERTICAL,
                        badge = "02:14",
                        isVertical = true,
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "vid_4",
                        title = "新疆烤包子刚出炉",
                        author = "西域食味",
                        authorId = "a4",
                        aspect = Aspect.VERTICAL,
                        badge = "01:05",
                        isVertical = true,
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "vid_5",
                        title = "西安肉夹馍酥脆掉渣",
                        author = "关中吃货",
                        authorId = "a5",
                        aspect = Aspect.VERTICAL,
                        badge = "01:12",
                        isVertical = true,
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "vid_6",
                        title = "长沙臭豆腐外酥里嫩",
                        author = "湘江夜市",
                        authorId = "a6",
                        aspect = Aspect.VERTICAL,
                        badge = "00:48",
                        isVertical = true,
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "vid_7",
                        title = "兰州拉面毛细一清二白",
                        author = "西北面馆",
                        authorId = "a7",
                        aspect = Aspect.VERTICAL,
                        badge = "01:35",
                        isVertical = true,
                    ),
                    MediaCard(
                        source = Mode.DOUYIN,
                        id = "vid_8",
                        title = "潮汕生腌螃蟹配白粥",
                        author = "海风大排档",
                        authorId = "a8",
                        aspect = Aspect.VERTICAL,
                        badge = "01:50",
                        isVertical = true,
                    ),
                ),
            ),
        ),
    )

    private fun biliMultiKindResponse(): SearchResponse = SearchResponse(
        sections = listOf(
            SearchSection(
                source = Mode.BILI,
                kind = "user",
                label = "用户",
                items = listOf(
                    MediaCard(
                        source = Mode.BILI,
                        id = "user:bili_u1",
                        title = "B站UP主",
                        subtitle = "50万粉丝",
                        author = "B站UP主",
                        authorId = "bili_u1",
                        extra = buildJsonObject { put("kind", "user") },
                    ),
                ),
            ),
            SearchSection(
                source = Mode.BILI,
                kind = "video",
                label = "视频",
                items = listOf(
                    MediaCard(
                        source = Mode.BILI,
                        id = "BV123",
                        title = "B站美食视频",
                        author = "B站UP主",
                        aspect = Aspect.LANDSCAPE,
                    ),
                ),
            ),
        ),
    )

    private fun globalMultiPlatformResponse(): SearchResponse = SearchResponse(
        sections = listOf(
            SearchSection(
                source = Mode.BILI,
                kind = "",
                label = "哔哩哔哩",
                items = listOf(
                    MediaCard(
                        source = Mode.BILI,
                        id = "BV999",
                        title = "全局视频结果",
                        author = "全局作者",
                        aspect = Aspect.LANDSCAPE,
                    ),
                ),
            ),
        ),
    )
}
