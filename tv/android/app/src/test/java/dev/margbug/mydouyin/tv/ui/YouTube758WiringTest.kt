package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasAnyChild
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.hasParent
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.SearchResponse
import dev.margbug.mydouyin.tv.core.SearchSection
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.Shelf
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SeekPreview
import dev.margbug.mydouyin.tv.image.CoverImages
import dev.margbug.mydouyin.tv.player.SEEK_PREVIEW_TAG
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.ViewRootForTest
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.performScrollToNode
import androidx.core.view.drawToBitmap
import dev.margbug.mydouyin.tv.core.SkipSegment
import dev.margbug.mydouyin.tv.player.SPONSOR_UNDO_MS
import dev.margbug.mydouyin.tv.player.SponsorCategory
import dev.margbug.mydouyin.tv.ui.phone.PhoneAccountsProxyPage
import java.time.Duration
import kotlin.math.abs
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.robolectric.shadows.ShadowSystemClock
import androidx.compose.ui.test.longClick
import dev.margbug.mydouyin.tv.core.HistoryResponse
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import coil3.ImageLoader
import java.util.concurrent.CopyOnWriteArrayList
import okhttp3.HttpUrl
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
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

private fun ytCard(id: String, title: String, author: String = "TechLab", authorId: String = "UC1") =
    MediaCard(Mode.YOUTUBE, id, title, subtitle = "1万次观看 · 2天前", author = author, authorId = authorId, aspect = Aspect.LANDSCAPE, durationSec = 600)

/** How many pixels inside [this] node are within a small distance of [color]. */
private fun SemanticsNodeInteraction.pixelsLike(color: Color): Int {
    val node = fetchSemanticsNode()
    val bitmap = (node.root as ViewRootForTest).view.drawToBitmap()
    val b = node.boundsInRoot
    var n = 0
    for (y in b.top.toInt().coerceAtLeast(0) until b.bottom.toInt().coerceAtMost(bitmap.height)) {
        for (x in b.left.toInt().coerceAtLeast(0) until b.right.toInt().coerceAtMost(bitmap.width)) {
            val p = Color(bitmap.getPixel(x, y))
            if (abs(p.red - color.red) < 0.06f && abs(p.green - color.green) < 0.06f && abs(p.blue - color.blue) < 0.06f) n++
        }
    }
    return n
}

/** A 1080p television, for the TV tests. */
private const val TV = "w960dp-h540dp-land-television-xhdpi"

/** The Android ends of Core's #758 YouTube features, phone and TV, against a stub Core. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class YouTube758WiringTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private data class Sent(val call: String, val url: HttpUrl, val body: String)
    private val requests = CopyOnWriteArrayList<Sent>()
    private lateinit var vm: AppViewModel

    /** Answers by "METHOD /path"; what is not here answers {}, and what throws a 502. */
    private val routes = mutableMapOf<String, (HttpUrl, String) -> String>()

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl!!
                val body = request.body.readUtf8()
                val call = "${request.method} ${url.encodedPath}"
                requests += Sent(call, url, body)
                // A route that throws is Core refusing.
                return runCatching { MockResponse().addHeader("Connection", "close").setBody(routes[call]?.invoke(url, body) ?: "{}") }
                    .getOrElse { MockResponse().addHeader("Connection", "close").setResponseCode(502).setBody("""{"error":{"code":"upstream","message":"YouTube 拒绝了请求"}}""") }
            }
        }
        server.start()
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = newViewModel()
    }

    /** An app start against the stub Core; preferences carry over from the one before. */
    private fun newViewModel(): AppViewModel {
        val m = AppViewModel(compose.activity.application, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        await { m.core != CoreUi.Starting }
        val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(m, client)
        }
        // As the app does once its Core is up: covers and seek frames load through it.
        AppViewModel::class.java.getDeclaredMethod("setImageLoader", ImageLoader::class.java).apply {
            isAccessible = true
            invoke(m, CoverImages.loader(compose.activity.application, client))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(m, CoreUi.Ready)
        }
        return m
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        server.shutdown()
    }

    private fun await(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun sent(call: String) = requests.filter { it.call == call }
    /** A tap on a phone; on TV, where a card takes OK and not touch, the click action of the cover above the title. */
    private fun clickCard(title: String, tv: Boolean) {
        if (tv) compose.onAllNodes(hasClickAction() and hasParent(hasAnyChild(hasText(title))))[0].performSemanticsAction(SemanticsActions.OnClick)
        else compose.onNodeWithText(title).performClick()
    }

    private fun page(p: FeedPage) = CoreJson.encodeToString(FeedPage.serializer(), p)

    /** YouTube on [channel], its feed answered by [feed] from the request's cursor and filter. */
    private fun openYouTube(channel: ChannelTab, tv: Boolean, feed: (cursor: String, filter: String) -> FeedPage) {
        routes["GET /api/v1/modes/youtube/channels"] = { _, _ ->
            """{"channels":[${CoreJson.encodeToString(ChannelTab.serializer(), channel)}]}"""
        }
        routes["GET /api/v1/modes/youtube/feed"] = { url, _ ->
            page(feed(url.queryParameter("cursor").orEmpty(), url.queryParameter("filter").orEmpty()))
        }
        compose.runMain { vm.selectMode(Mode.YOUTUBE) }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        await { vm.feeds[vm.feedKey(Mode.YOUTUBE, channel.id)]?.load is Load.Ready }
    }

    // --- 媒体库: the account's own playlists, each a shelf its cursor pages (8651d116)

    private val library = ChannelTab("library", "媒体库", ChannelKind.MINE)
    private val firstPage = ytCard("pl-a", "歌单里的第一个视频")
    private val secondPage = ytCard("pl-b", "歌单翻页后的视频")

    private fun libraryFeed(cursor: String, @Suppress("UNUSED_PARAMETER") filter: String): FeedPage = when (cursor) {
        "" -> FeedPage(
            shelves = listOf(
                Shelf("FEhistory", "观看记录", Aspect.LANDSCAPE, listOf(ytCard("h1", "看过的视频"))),
                Shelf("VLPL1", "通勤歌单", Aspect.LANDSCAPE, listOf(firstPage), hasMore = true, cursor = "VLPL1|c2"),
            ),
        )
        "VLPL1|c2" -> FeedPage(items = listOf(secondPage))
        else -> error("unexpected cursor $cursor")
    }

    private fun playlistShelf() = vm.feeds[vm.feedKey(Mode.YOUTUBE, "library")]?.load?.valueOrNull?.shelves?.single { it.id == "VLPL1" }

    private fun assertPlaylistPagedAndPlays(tv: Boolean) {
        openYouTube(library, tv, ::libraryFeed)
        compose.onNodeWithText("通勤歌单").assertIsDisplayed()
        // A shelf whose end is in view asks for its next page by its own cursor, once.
        await { playlistShelf()?.items?.map { it.id } == listOf("pl-a", "pl-b") }
        assertEquals(listOf("VLPL1|c2"), sent("GET /api/v1/modes/youtube/feed").mapNotNull { it.url.queryParameter("cursor")?.ifEmpty { null } })
        assertEquals(false, playlistShelf()?.hasMore)
        assertEquals("library", sent("GET /api/v1/modes/youtube/feed").last().url.queryParameter("channel"))

        routes["POST /api/v1/play"] = { _, _ -> """{"sessionId":"p","source":"youtube","id":"pl-a","streamUrl":"${server.url("/v.mp4")}"}""" }
        clickCard(firstPage.title, tv)
        await { sent("POST /api/v1/play").isNotEmpty() }
        assertEquals("pl-a", CoreJson.decodeFromString(PlayRequest.serializer(), sent("POST /api/v1/play").first().body).id)
        assertEquals("the playlist is the queue", listOf("pl-a", "pl-b"), vm.playbackQueue?.cards?.map { it.id })
    }

    @Test fun phoneLibraryPagesAPlaylistShelfAndPlaysFromIt() = assertPlaylistPagedAndPlays(tv = false)

    @Config(qualifiers = TV)
    @Test fun tvLibraryPagesAPlaylistShelfAndPlaysFromIt() = assertPlaylistPagedAndPlays(tv = true)

    // --- 搜索: YouTube's 筛选 offered in SearchSection.filters, picked by the filter parameter (f6c3e3d4)

    private val searchGroups = listOf(
        FilterGroup("upload", "上传时间", listOf(FilterOption("", "不限时间"), FilterOption("today", "今天"), FilterOption("week", "本周"))),
        FilterGroup("sort", "排序", listOf(FilterOption("", "相关性"), FilterOption("date", "最新发布"), FilterOption("views", "播放量"))),
        FilterGroup("type", "类型", listOf(FilterOption("", "全部"), FilterOption("video", "视频"), FilterOption("shorts", "Shorts"), FilterOption("live", "直播"))),
    )

    /** The searches sent anew, not for a next page. */
    private fun searches() = sent("GET /api/v1/search").map { it.url }.filter { it.queryParameter("cursor").isNullOrEmpty() }
    private fun pages() = sent("GET /api/v1/search").map { it.url }.filter { !it.queryParameter("cursor").isNullOrEmpty() }

    private fun assertSearchFilters(tv: Boolean) {
        routes["GET /api/v1/search"] = { url, _ ->
            val shorts = url.queryParameter("filter") == "type=shorts"
            val items = if (shorts) listOf(ytCard("s1", "只有 Shorts 的结果")) else listOf(ytCard("v1", "不筛选的结果"))
            val section = SearchSection(Mode.YOUTUBE, label = "YouTube", items = items, nextCursor = "c2", filters = searchGroups)
            CoreJson.encodeToString(SearchResponse.serializer(), SearchResponse(listOf(section)))
        }
        compose.runMain {
            vm.selectMode(Mode.YOUTUBE)
            vm.openModeSearch(Mode.YOUTUBE)
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        compose.runMain { vm.submitSearch("硬件") }
        await { vm.search.submission?.load is Load.Ready }
        await { compose.onAllNodesWithText("不筛选的结果").fetchSemanticsNodes().isNotEmpty() }
        assertEquals(null, searches().single().queryParameter("filter"))
        // Every group has its row at once, with no 筛选 toggle to open first.
        listOf("今天", "最新发布", "Shorts").forEach { compose.onNodeWithText(it).assertExists() }

        clickPill("Shorts", tv)
        await { compose.onAllNodesWithText("只有 Shorts 的结果").fetchSemanticsNodes().isNotEmpty() }
        assertEquals("youtube" to "type=shorts", searches().last().run { queryParameter("mode") to queryParameter("filter") })
        assertEquals(mapOf("type" to "shorts"), vm.search.submission?.filter)
        if (!tv) compose.onNode(hasText("Shorts") and hasClickAction()).assertIsSelected()
        compose.onNodeWithText("不筛选的结果").assertDoesNotExist()

        // The next page keeps the filter; going back to 全部 drops it.
        val section = vm.search.submission!!.load.valueOrNull!!.sections.single()
        compose.runMain { vm.loadMoreSearch(section) }
        await { pages().any { it.queryParameter("filter") == "type=shorts" } }
        assertEquals("c2", pages().last().queryParameter("cursor"))
        clickPill("全部", tv)
        await { searches().size == 3 && vm.search.submission?.load is Load.Ready }
        assertEquals(null, searches().last().queryParameter("filter"))

        // A new search starts unfiltered, as the desktop's does.
        clickPill("本周", tv)
        await { searches().last().queryParameter("filter") == "upload=week" }
        compose.runMain { vm.submitSearch("流水线") }
        await { searches().last().queryParameter("q") == "流水线" }
        assertEquals(null, searches().last().queryParameter("filter"))
    }

    private fun clickPill(label: String, tv: Boolean) {
        if (tv) compose.onNode(hasClickAction() and (hasText(label) or hasAnyDescendant(hasText(label)))).performSemanticsAction(SemanticsActions.OnClick)
        else compose.onNode(hasText(label) and hasClickAction()).performClick()
    }

    @Test fun phoneSearchNarrowsByYouTubesFilters() = assertSearchFilters(tv = false)

    @Config(qualifiers = TV)
    @Test fun tvSearchNarrowsByYouTubesFilters() = assertSearchFilters(tv = true)

    // --- 订阅: 隐藏 Shorts and a channel, as Core offers them in the first page's filters (8986ed20, 918365b6)

    private val subs = ChannelTab(YOUTUBE_SUBS, "订阅", ChannelKind.GRID)
    private val subsFilters = listOf(
        FilterGroup("shorts", "Shorts", listOf(FilterOption("", "显示 Shorts"), FilterOption("hide", "隐藏 Shorts"))),
        FilterGroup("channel", "频道", listOf(FilterOption("", "全部频道"), FilterOption("UC1", "TechLab"), FilterOption("UC2", "慢读书房"))),
    )

    private fun subsFeed(@Suppress("UNUSED_PARAMETER") cursor: String, filter: String): FeedPage {
        val f = filter.split('&').filter { it.isNotEmpty() }.associate { it.substringBefore('=') to it.substringAfter('=') }
        val items = buildList {
            if (f["channel"] != "UC2") add(ytCard("long1", "TechLab 的长视频"))
            if (f["channel"] != "UC1") add(ytCard("long2", "慢读书房的长视频", "慢读书房", "UC2"))
            if (f["shorts"] != "hide" && f["channel"] != "UC2") add(ytCard("short1", "TechLab 的 Shorts").copy(aspect = Aspect.VERTICAL))
        }
        return FeedPage(items = items, filters = subsFilters)
    }

    private fun subsFilterSent() = sent("GET /api/v1/modes/youtube/feed").last().url.queryParameter("filter").orEmpty()

    private fun assertSubsFilters(tv: Boolean) {
        openYouTube(subs, tv, ::subsFeed)
        compose.onNodeWithText("TechLab 的 Shorts").assertExists()
        // Both rows show at once: 隐藏 Shorts and the channels.
        compose.onNodeWithText("隐藏 Shorts").assertIsDisplayed()
        compose.onNodeWithText("慢读书房").assertIsDisplayed()

        clickPill("隐藏 Shorts", tv)
        await { subsFilterSent() == "shorts=hide" && vm.feeds[vm.feedKey(Mode.YOUTUBE, YOUTUBE_SUBS)]?.load is Load.Ready }
        compose.onNodeWithText("TechLab 的 Shorts").assertDoesNotExist()
        if (!tv) compose.onNode(hasText("隐藏 Shorts") and hasClickAction()).assertIsSelected()

        clickPill("慢读书房", tv)
        await { subsFilterSent() == "shorts=hide&channel=UC2" && vm.feeds[vm.feedKey(Mode.YOUTUBE, YOUTUBE_SUBS)]?.load is Load.Ready }
        compose.onNodeWithText("TechLab 的长视频").assertDoesNotExist()
        compose.onNodeWithText("慢读书房的长视频").assertExists()
        if (!tv) compose.onNode(hasText("慢读书房") and hasClickAction()).assertIsSelected()
    }

    @Test fun phoneSubsHideShortsAndPickAChannel() = assertSubsFilters(tv = false)

    @Config(qualifiers = TV)
    @Test fun tvSubsHideShortsAndPickAChannel() = assertSubsFilters(tv = true)

    @Test fun hiddenShortsLastFromRunToRunAndShowingThemAgainToo() {
        openYouTube(subs, tv = false, ::subsFeed)
        assertEquals("", subsFilterSent())
        clickPill("隐藏 Shorts", tv = false)
        await { subsFilterSent() == "shorts=hide" }

        fun nextRun(): String {
            requests.clear()
            compose.runMain { vm.playback.close() }
            vm = newViewModel()
            compose.runMain { vm.selectMode(Mode.YOUTUBE) }
            await { sent("GET /api/v1/modes/youtube/feed").isNotEmpty() }
            return subsFilterSent()
        }
        assertEquals("the next run opens 订阅 with Shorts hidden", "shorts=hide", nextRun())
        compose.runMain { vm.setFilter("shorts", "") }
        await { subsFilterSent() == "" }
        assertEquals("", nextRun())
    }

    // --- 雪碧图预览: YouTube's storyboards through PlaySession.seekPreviewEndpoint (8986ed20)

    private val ytPreview = SeekPreview(sheets = listOf("https://img.example/sb/M0.jpg"), count = 50, cols = 10, rows = 5, width = 160, height = 90, intervalMs = 12_000)

    /** "vid0" playing in the long player, its storyboards at Core's seek-preview endpoint. */
    private fun playLong(tv: Boolean, session: PlaySession = longSession()) {
        routes["GET /api/v1/seek-preview"] = { _, _ -> CoreJson.encodeToString(SeekPreview.serializer(), ytPreview) }
        compose.runMain {
            vm.selectMode(Mode.YOUTUBE)
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(Mode.YOUTUBE, session.id), startAtSec = 0)
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        compose.idleMain()
    }

    private fun longSession() = PlaySession(
        "p", Mode.YOUTUBE, "vid0", title = "硬件流水线", durationSec = 600, streamUrl = server.url("/v.mp4").toString(),
        seekPreviewEndpoint = "/api/v1/seek-preview?source=youtube&id=vid0",
    )

    private fun assertPreviewAsked() {
        await { sent("GET /api/v1/seek-preview").isNotEmpty() }
        val url = sent("GET /api/v1/seek-preview").single().url
        assertEquals("youtube" to "vid0", url.queryParameter("source") to url.queryParameter("id"))
    }

    @Test fun phoneDraggingTheBarShowsAYouTubeStoryboardFrame() {
        playLong(tv = false)
        assertPreviewAsked()
        compose.onNodeWithTag(SEEK_PREVIEW_TAG).assertDoesNotExist()
        val bar = compose.onNodeWithContentDescription("播放进度")
        bar.performTouchInput {
            down(centerLeft + Offset(width * 0.3f, 0f))
            moveBy(Offset(width * 0.2f, 0f))
        }
        compose.idleMain()
        compose.onNodeWithTag(SEEK_PREVIEW_TAG).assertExists()
        bar.performTouchInput { up() }
        compose.idleMain()
        compose.onNodeWithTag(SEEK_PREVIEW_TAG).assertDoesNotExist()
    }

    @Config(qualifiers = TV)
    @Test fun tvRemoteSeekShowsAYouTubeStoryboardFrame() {
        playLong(tv = true)
        assertPreviewAsked()
        compose.onNodeWithTag(SEEK_PREVIEW_TAG).assertDoesNotExist()
        // → held: the remote previews a seek before letting go commits it.
        compose.runMain { vm.onKey(KeyInput(RemoteKey.RIGHT)) }
        compose.idleMain()
        assertTrue((vm.remote as RemoteState.LongPlayer).phase is LongPhase.SeekPreview)
        compose.onNodeWithTag(SEEK_PREVIEW_TAG).assertExists()
        compose.runMain { vm.onKey(KeyInput(RemoteKey.RIGHT, KeyPhase.UP)) }
        compose.idleMain()
        compose.onNodeWithTag(SEEK_PREVIEW_TAG).assertDoesNotExist()
    }

    // --- 空降助手: PlaySession.skipSegments skipped, undone and colored on the bar (071aafe9)

    private val segments = listOf(
        SkipSegment("a", "intro", "skip", 0.0, 30.0),
        SkipSegment("b", "sponsor", "skip", 60.0, 90.0),
        SkipSegment("c", "selfpromo", "skip", 120.0, 150.0),
    )

    @Test fun phoneSettingsSwitchTurnsSponsorBlockOnForGood() {
        assertFalse("off by default, as on the desktop", vm.youtubeSponsorBlock)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { PhoneAccountsProxyPage(vm, {}, {}) } }
        val row = "YouTube 空降助手（SponsorBlock）"
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(row))
        compose.onNodeWithText(row).performClick()
        await { vm.youtubeSponsorBlock }
        assertTrue("kept on this device", newViewModel().youtubeSponsorBlock)
        compose.onNodeWithText(row).performClick()
        await { !vm.youtubeSponsorBlock }
        assertFalse(newViewModel().youtubeSponsorBlock)
    }

    @Config(qualifiers = TV)
    @Test fun tvSettingsRowTurnsSponsorBlockOn() {
        vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { SettingsPane(vm) } }
        val row = "YouTube 空降助手（SponsorBlock）"
        compose.onNode(hasScrollToIndexAction() and SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)).performScrollToNode(hasText(row))
        compose.onNodeWithText(row).performClick()
        await { vm.youtubeSponsorBlock }
        compose.onNode(hasText("开 · 跳过赞助、片头与片尾", substring = true), useUnmergedTree = true).assertExists()
    }

    @Test fun phonePlayerSkipsSponsorsOffersUndoAndColorsTheBar() {
        playLong(tv = false, longSession().copy(skipSegments = segments))
        val pb = vm.playback
        val bar = compose.onNodeWithContentDescription("播放进度")
        val green = SponsorCategory.SPONSOR.color
        assertNull("off, nothing skips", compose.runMain { pb.sponsorTick(65_000) })
        assertEquals("off, the bar is plain", 0, bar.pixelsLike(green))

        compose.runMain { vm.setYouTubeSponsorBlock(true) }
        compose.idleMain()
        assertTrue("the sponsor's stretch is green on the bar", bar.pixelsLike(green) > 20)
        assertEquals("playing into the sponsor jumps past it", 90_000L, compose.runMain { pb.sponsorTick(65_000) })
        compose.onNodeWithText("已跳过「赞助广告」").assertIsDisplayed()

        compose.onNodeWithText("撤销").performClick()
        compose.idleMain()
        assertNull(pb.sponsorSkip)
        compose.onNodeWithText("已跳过「赞助广告」").assertDoesNotExist()
        assertNull("taken back, it plays through", compose.runMain { pb.sponsorTick(66_000) })
        assertNull("自我推广 is only colored", compose.runMain { pb.sponsorTick(125_000) })

        assertEquals(30_000L, compose.runMain { pb.sponsorTick(2_000) })
        compose.onNodeWithText("已跳过「片头」").assertIsDisplayed()
        ShadowSystemClock.advanceBy(Duration.ofMillis(SPONSOR_UNDO_MS + 1))
        compose.runMain { pb.sponsorTick(31_000) }
        compose.idleMain()
        compose.onNodeWithText("已跳过「片头」").assertDoesNotExist()
    }

    @Config(qualifiers = TV)
    @Test fun tvOkTakesBackASkipInsteadOfPausing() {
        playLong(tv = true, longSession().copy(skipSegments = segments))
        val pb = vm.playback
        compose.runMain { vm.setYouTubeSponsorBlock(true) }
        assertEquals(90_000L, compose.runMain { pb.sponsorTick(61_000) })
        compose.onNodeWithText("已跳过「赞助广告」· 按 OK 撤销").assertIsDisplayed()
        val pausesBefore = (vm.remote as RemoteState.LongPlayer).pendingOk
        assertTrue(compose.runMain { vm.onKey(KeyInput(RemoteKey.OK)) })
        assertTrue("its release is swallowed too", compose.runMain { vm.onKey(KeyInput(RemoteKey.OK, KeyPhase.UP)) })
        compose.idleMain()
        assertNull(pb.sponsorSkip)
        assertEquals("OK went to 撤销, not to pausing", pausesBefore, (vm.remote as RemoteState.LongPlayer).pendingOk)
        compose.onNodeWithText("已跳过「赞助广告」· 按 OK 撤销").assertDoesNotExist()
    }

    // --- 不感兴趣 / 不看此频道 / 观看记录 (fc785853)

    private val home = ChannelTab("home", "首页", ChannelKind.GRID)
    private val recs = listOf(
        ytCard("r1", "推荐一：硬件流水线"),
        ytCard("r2", "推荐二：慢读书房的长视频", "慢读书房", "UC2"),
        ytCard("r3", "推荐三：慢读书房的另一期", "慢读书房", "UC2"),
        ytCard("r4", "推荐四：编译器入门"),
    )

    private fun interactions() = sent("POST /api/v1/play/interact").map { CoreJson.decodeFromString(InteractRequest.serializer(), it.body) }
    private fun homeIds() = vm.feeds[vm.feedKey(Mode.YOUTUBE, "home")]?.load?.valueOrNull?.items?.map { it.id }

    @Test fun onlyRecommendationsOfferToHide() {
        val card = recs[0]
        assertTrue(vm.canHideYouTube(card, "youtube/home"))
        assertTrue(vm.canHideYouTube(card, "youtube/music"))
        assertFalse("订阅 is the channels chosen", vm.canHideYouTube(card, "youtube/subs"))
        assertFalse(vm.canHideYouTube(card, "youtube/library"))
        assertFalse("search is not filtered by Core", vm.canHideYouTube(card, null))
        assertFalse(vm.canHideYouTube(card.copy(source = Mode.BILI), "bili/home"))
    }

    @Test fun phoneLongPressHidesAVideoAndAChannelAtOnce() {
        routes["POST /api/v1/play/interact"] = { _, _ -> "{}" }
        openYouTube(home, tv = false) { _, _ -> FeedPage(items = recs) }
        compose.onNodeWithText(recs[0].title).performTouchInput { longClick() }
        compose.onNodeWithText("不感兴趣").performClick()
        await { homeIds() == listOf("r2", "r3", "r4") }
        assertEquals("已减少此类推荐", vm.toast?.message)
        await { interactions().isNotEmpty() }
        assertEquals(InteractRequest(Mode.YOUTUBE, "r1", InteractAction.DISLIKE, true, "UC1"), interactions().single())

        compose.onNodeWithText(recs[1].title).performTouchInput { longClick() }
        compose.onNodeWithText("不看此频道 · 慢读书房").performClick()
        await { homeIds() == listOf("r4") }
        assertEquals("将不再推荐「慢读书房」的视频", vm.toast?.message)
        await { interactions().size == 2 }
        assertEquals(InteractRequest(Mode.YOUTUBE, "r2", InteractAction.BLOCK, true, "UC2"), interactions().last())
        compose.onNodeWithText(recs[2].title).assertDoesNotExist()
    }

    @Test fun aRefusedHideBringsTheCardBack() {
        routes["POST /api/v1/play/interact"] = { _, _ -> error("refused") }
        openYouTube(home, tv = false) { _, _ -> FeedPage(items = recs) }
        compose.runMain { vm.hideYouTube(recs[0], channel = false) }
        await { interactions().isNotEmpty() && homeIds()?.first() == "r1" }
        assertTrue(vm.toast?.message.orEmpty().startsWith("不感兴趣失败"))
    }

    @Test fun subsAndLibraryCardsDoNotOfferToHide() {
        openYouTube(subs, tv = false, ::subsFeed)
        compose.onNodeWithText("TechLab 的长视频").performTouchInput { longClick() }
        compose.onNodeWithText("立即播放").assertExists()
        compose.onNodeWithText("不感兴趣").assertDoesNotExist()
    }

    @Config(qualifiers = TV)
    @Test fun tvMenuHidesARecommendationAndItsChannel() {
        routes["POST /api/v1/play/interact"] = { _, _ -> "{}" }
        openYouTube(home, tv = true) { _, _ -> FeedPage(items = recs) }
        val key = vm.feedKey(Mode.YOUTUBE, "home")
        fun menuFor(card: MediaCard): ContextMenuUi {
            compose.runMain { vm.onCardFocused(card, "$key/${card.id}", recs, key) }
            return compose.runMain { buildContextMenu(vm, RemoteState.BrowseContent) }
        }
        val menu = menuFor(recs[1])
        assertTrue(menu.actions.map { it.id }.containsAll(listOf("youtube_not_interested", "youtube_block_channel")))
        compose.runMain { menu.actions.single { it.id == "youtube_block_channel" }.onSelect() }
        await { homeIds() == listOf("r1", "r4") }
        await { interactions().isNotEmpty() }
        assertEquals(InteractRequest(Mode.YOUTUBE, "r2", InteractAction.BLOCK, true, "UC2"), interactions().single())
    }

    @Test fun phoneHistoryShelfDeletesOneRecord() {
        openYouTube(library, tv = false, ::libraryFeed)
        compose.onNodeWithText("看过的视频").performTouchInput { longClick() }
        compose.onNodeWithText("删除这条记录").performClick()
        await { vm.feeds[vm.feedKey(Mode.YOUTUBE, "library")]?.load?.valueOrNull?.shelves?.first()?.items?.isEmpty() == true }
        val del = sent("DELETE /api/v1/hub/history").single().url
        assertEquals("youtube" to "h1", del.queryParameter("source") to del.queryParameter("id"))
        assertEquals("已从观看记录中删除「看过的视频」", vm.toast?.message)

        // A playlist's card is no record to delete.
        compose.onNodeWithText(firstPage.title).performTouchInput { longClick() }
        compose.onNodeWithText("立即播放").assertExists()
        compose.onNodeWithText("删除这条记录").assertDoesNotExist()
    }

    @Config(qualifiers = TV)
    @Test fun tvHistoryShelfMenuDeletesOneRecord() {
        openYouTube(library, tv = true, ::libraryFeed)
        val shelf = vm.feeds[vm.feedKey(Mode.YOUTUBE, "library")]!!.load.valueOrNull!!.shelves.first()
        compose.runMain { vm.onCardFocused(shelf.items[0], "lib/h1", shelf.items, null) }
        val menu = compose.runMain { buildContextMenu(vm, RemoteState.BrowseContent) }
        compose.runMain { menu.actions.single { it.id == "remove_youtube_history" }.onSelect() }
        await { sent("DELETE /api/v1/hub/history").isNotEmpty() }
        assertEquals("h1", sent("DELETE /api/v1/hub/history").single().url.queryParameter("id"))
    }

    private val localHistory = listOf(
        ytCard("yh1", "本机看过的 YouTube 视频"),
        MediaCard(Mode.BILI, "BV1", "本机看过的 B 站视频", author = "UP主", aspect = Aspect.LANDSCAPE, durationSec = 600),
    )

    private fun assertClearYouTubeHistory(tv: Boolean) {
        routes["GET /api/v1/hub/history"] = { _, _ -> CoreJson.encodeToString(HistoryResponse.serializer(), HistoryResponse(localHistory)) }
        compose.runMain { vm.showPage(Page.HISTORY) }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        await { vm.history.valueOrNull?.size == 2 }
        compose.onNodeWithText("清空 YouTube 观看记录").performClick()
        compose.idleMain()
        assertTrue("the first tap only asks again", sent("DELETE /api/v1/hub/history").isEmpty())
        compose.onNodeWithText(if (tv) "再按一次确认清空" else "再点一次，清空本机的 YouTube 记录").performClick()
        await { vm.history.valueOrNull?.map { it.id } == listOf("BV1") }
        val del = sent("DELETE /api/v1/hub/history").single().url
        assertEquals("youtube" to null, del.queryParameter("source") to del.queryParameter("id"))
        assertEquals("已清空本机的 YouTube 观看记录", vm.toast?.message)
        compose.onNodeWithText("清空 YouTube 观看记录").assertDoesNotExist()
    }

    @Test fun phoneHistoryClearsYouTubesRecordsOnAskingTwice() = assertClearYouTubeHistory(tv = false)

    @Config(qualifiers = TV)
    @Test fun tvHistoryClearsYouTubesRecordsOnAskingTwice() = assertClearYouTubeHistory(tv = true)
}
