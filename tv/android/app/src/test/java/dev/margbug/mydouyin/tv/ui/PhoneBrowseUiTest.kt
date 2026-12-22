package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.rules.ActivityScenarioRule
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.phone.PhoneBrowseScreen
import dev.margbug.mydouyin.tv.ui.phone.PhoneBrowseSection
import dev.margbug.mydouyin.tv.ui.phone.PhoneCardStyle
import dev.margbug.mydouyin.tv.ui.phone.phoneBrowseSections
import dev.margbug.mydouyin.tv.ui.phone.phoneGridColumns
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.encodeToString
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

/** A mock core on MockWebServer and a view model wired to it, shared by the phone screen tests. */
internal class PhoneTestCore(private val compose: AndroidComposeTestRule<ActivityScenarioRule<ComponentActivity>, ComponentActivity>) {
    val server = MockWebServer()
    val requests = CopyOnWriteArrayList<Pair<RecordedRequest, String>>()
    private val clients = CopyOnWriteArrayList<CoreClient>()

    /** Answers by path; null falls back to `{}`. */
    var route: (RecordedRequest, String) -> MockResponse? = { _, _ -> null }

    fun start() {
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = request.body.readUtf8()
                requests += request to body
                return (route(request, body) ?: json("{}"))
                    .apply { if (headers["Connection"] == null) addHeader("Connection", "close") }
            }
        }
        server.start()
    }

    fun stop() {
        clients.forEach { c ->
            runCatching { c.http.dispatcher.cancelAll() }
            runCatching { c.http.connectionPool.evictAll() }
            runCatching { c.http.dispatcher.executorService.shutdown() }
        }
        clients.clear()
        // Give cancelled loopback calls a moment to close their sockets before MockWebServer shuts down.
        runCatching { server.shutdown() }.onFailure {
            Thread.sleep(30)
            runCatching { server.shutdown() }
        }
    }

    fun await(ready: () -> Boolean) = compose.awaitMain(ready = ready)

    fun paths(): List<String> = requests.map { it.first.requestUrl!!.encodedPath }

    /** Sets a view-model state property whose setter is private (`auth`, `modes`), as a core reply would. */
    @Suppress("UNCHECKED_CAST")
    fun <T> setState(vm: AppViewModel, property: String, value: T) {
        val field = AppViewModel::class.java.getDeclaredField("$property\$delegate").apply { isAccessible = true }
        compose.runMain { (field.get(vm) as androidx.compose.runtime.MutableState<T>).value = value }
    }

    fun readyVm(mode: Mode): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        compose.awaitMain { vm.core != CoreUi.Starting }
        val c = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")).also { clients += it }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, c)
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        compose.runMain { vm.selectMode(mode) }
        return vm
    }

    companion object {
        fun json(body: String, code: Int = 200): MockResponse = MockResponse().setResponseCode(code).setBody(body)
    }
}

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneBrowseUiTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)

    @Before fun setUp() = core.start()

    @After fun tearDown() = core.stop()

    private fun cards(mode: Mode, n: Int, aspect: Aspect = Aspect.PORTRAIT, score: (Int) -> String = { "" }) =
        List(n) { MediaCard(mode, "${mode.id}$it", "${mode.fallbackLabel}作品$it", aspect = aspect, score = score(it)) }

    private fun ids(section: PhoneBrowseSection): List<String> = when (section) {
        is PhoneBrowseSection.Hero -> section.items.map { it.id }
        is PhoneBrowseSection.Top10 -> section.items.map { it.id }
        is PhoneBrowseSection.Grid -> section.items.map { it.id }
        is PhoneBrowseSection.MultiLive -> emptyList()
        is PhoneBrowseSection.Rail -> section.shelf.items.map { it.id }
        PhoneBrowseSection.Resume -> emptyList()
    }

    @Test
    fun hongguoPrimaryTabStacksBannerResumeTop10AndGridWithoutRepeats() {
        val channels = listOf(ChannelTab("recommend", "推荐", ChannelKind.GRID), ChannelTab("live", "真人剧", ChannelKind.GRID), ChannelTab("rank", "榜单", ChannelKind.GRID))
        val page = FeedPage(items = cards(Mode.HONGGUO, 20))
        // 推荐 is Hongguo's swipe channel (刷剧), so 真人剧 is the primary editorial tab.
        val sections = phoneBrowseSections(Mode.HONGGUO, channels[1], channels, page, firstPageCount = 20, hongguoList = false)

        assertTrue(sections[0] is PhoneBrowseSection.Hero)
        assertEquals(PhoneBrowseSection.Resume, sections[1])
        assertEquals("Top 10 热播榜", (sections[2] as PhoneBrowseSection.Top10).title)
        val grid = sections.last() as PhoneBrowseSection.Grid
        assertEquals(PhoneCardStyle.DRAMA_POSTER, grid.style)
        val all = sections.flatMap(::ids)
        assertEquals(20, all.size)
        assertEquals(all.size, all.toSet().size)

        val rank = phoneBrowseSections(Mode.HONGGUO, channels[2], channels, page, firstPageCount = 20, hongguoList = true)
        assertFalse(rank.any { it is PhoneBrowseSection.Hero || it is PhoneBrowseSection.Resume })
        assertEquals("Top 10 飙升热榜", rank.filterIsInstance<PhoneBrowseSection.Top10>().single().title)
        assertEquals(PhoneCardStyle.HONGGUO_ROW, rank.filterIsInstance<PhoneBrowseSection.Grid>().single().style)
    }

    @Test
    fun top10RanksRenrenByScoreAndNeedsMoreThanTenCards() {
        val tab = ChannelTab("hot", "热播", ChannelKind.GRID)
        val page = FeedPage(items = cards(Mode.RENREN, 16, Aspect.POSTER) { "${it % 10}.${it}" })
        val top = phoneBrowseSections(Mode.RENREN, tab, listOf(ChannelTab("home", "首页"), tab), page, 16, false)
            .filterIsInstance<PhoneBrowseSection.Top10>().single()
        val scores = top.items.map { it.score.toDouble() }
        assertEquals(scores.sortedDescending(), scores)

        val short = FeedPage(items = cards(Mode.RENREN, 8, Aspect.POSTER))
        assertTrue(phoneBrowseSections(Mode.RENREN, tab, listOf(tab), short, 8, false).none { it is PhoneBrowseSection.Top10 })
    }

    @Test
    fun liveChannelsLeadWithTheMultiLiveCalloutAndUseLiveRooms() {
        val tab = ChannelTab("live", "直播", ChannelKind.LIVE)
        val page = FeedPage(items = List(6) { MediaCard(Mode.BILI, "l$it", "直播间$it", isLive = true) })
        val sections = phoneBrowseSections(Mode.BILI, tab, listOf(ChannelTab("home", "推荐"), tab), page, 6, false)
        assertTrue(sections.first() is PhoneBrowseSection.MultiLive)
        assertEquals(PhoneCardStyle.LIVE_ROOM, sections.filterIsInstance<PhoneBrowseSection.Grid>().single().style)
    }

    @Test
    fun phoneGridsKeepIosColumnsAndWideWindowsAdapt() {
        assertEquals(2, phoneGridColumns(PhoneCardStyle.LANDSCAPE, 358.dp))
        assertEquals(3, phoneGridColumns(PhoneCardStyle.DRAMA_POSTER, 358.dp))
        assertEquals(1, phoneGridColumns(PhoneCardStyle.BOOK_ROW, 358.dp))
        assertTrue(phoneGridColumns(PhoneCardStyle.DRAMA_POSTER, 900.dp) > 3)
    }

    @Test
    fun touchBrowseRendersEditorialCardsAndLongPressCollectsRemotely() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                "/api/v1/modes/bili/feed" -> PhoneTestCore.json(
                    CoreJson.encodeToString(FeedPage(items = List(8) { MediaCard(Mode.BILI, "BV$it", "B站视频$it", author = "UP$it", aspect = Aspect.LANDSCAPE) })),
                )
                "/api/v1/play/interact" -> PhoneTestCore.json("""{"canCollect":true,"collected":true}""")
                else -> null
            }
        }
        val vm = core.readyVm(Mode.BILI)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.feeds[vm.feedKey(Mode.BILI, "home")]?.load is Load.Ready }

        // The primary tab opens on the banner; the next cards fill the 2-column grid.
        compose.onAllNodesWithText("B站视频0").onFirst().assertIsDisplayed()
        compose.onNodeWithText("B站视频5").assertIsDisplayed()

        compose.onNodeWithText("B站视频5").performTouchInput { longClick() }
        compose.onNodeWithText("加入收藏").performClick()
        core.await { vm.isCardCollected(MediaCard(Mode.BILI, "BV5")) }
        val interact = core.requests.single { it.first.requestUrl!!.encodedPath == "/api/v1/play/interact" }.second
        assertTrue(interact, interact.contains("\"action\":\"collect\"") && interact.contains("\"id\":\"BV5\""))
        assertEquals("已加入收藏「B站视频5」", vm.toast?.message)
    }

    @Test
    fun biliHomeRefreshHeaderAndDiscoverTapReturnEditorialFeedToTop() {
        val feedCalls = AtomicInteger()
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/bili/channels" -> PhoneTestCore.json("""{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}""")
                "/api/v1/modes/bili/feed" -> {
                    feedCalls.incrementAndGet()
                    PhoneTestCore.json(
                        CoreJson.encodeToString(
                            FeedPage(items = List(20) { MediaCard(Mode.BILI, "BV$it", "B站视频$it", aspect = Aspect.LANDSCAPE) }),
                        ),
                    )
                }
                else -> null
            }
        }
        val vm = core.readyVm(Mode.BILI)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { feedCalls.get() >= 1 && vm.feeds[vm.feedKey(Mode.BILI, "home")]?.load is Load.Ready }

        val verticalScroll = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)
        compose.onNode(hasScrollToIndexAction() and verticalScroll).performScrollToNode(hasText("B站视频10"))
        compose.onNodeWithContentDescription("刷新").performClick()
        core.await { feedCalls.get() >= 2 && !vm.browseRefreshing }
        compose.onNodeWithText("B站视频0").assertIsDisplayed()

        compose.onNode(hasScrollToIndexAction() and verticalScroll).performScrollToNode(hasText("B站视频10"))
        compose.onNodeWithText("发现").performClick()
        core.await { feedCalls.get() >= 3 && !vm.browseRefreshing }
        compose.onNodeWithText("B站视频0").assertIsDisplayed()
    }

    @Test
    fun swipeChannelsUseTheEmbeddedFeedUnderImmersiveChromeAndFallBackToTheGrid() {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(
                    CoreJson.encodeToString(FeedPage(items = List(4) { MediaCard(Mode.DOUYIN, "d$it", "抖音短片$it", aspect = Aspect.VERTICAL) })),
                )
                else -> null
            }
        }
        val vm = core.readyVm(Mode.DOUYIN)
        var embedded by mutableStateOf(true)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                PhoneBrowseScreen(
                    vm,
                    embeddedShortFeed = if (embedded) { { _, items -> androidx.tv.material3.Text("嵌入刷视频 ${items.size}") } } else null,
                )
            }
        }
        core.await { vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready }
        compose.onNodeWithText("嵌入刷视频 4").assertIsDisplayed()
        assertTrue(vm.immersiveBrowseChrome)

        embedded = false
        compose.idleMain()
        assertFalse(vm.immersiveBrowseChrome)
        compose.onNodeWithText("抖音短片3").assertIsDisplayed()
    }
}
