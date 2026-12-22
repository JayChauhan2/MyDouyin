package dev.margbug.mydouyin.tv.ui

import android.view.inputmethod.InputMethodManager
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isFocusable
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performImeAction
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.typesIntoSearch
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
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
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** Behavioral TV tests for #469 (single-mode right-pane search) and #466 (context-sensitive MENU key). */
@OptIn(ExperimentalTestApi::class, ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28, 35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class TvSingleModeSearchAndContextMenuTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val searchRequests = CopyOnWriteArrayList<String>()
    private val suggestRequests = CopyOnWriteArrayList<String>()
    private val deletedHistoryQueries = CopyOnWriteArrayList<String>()

    @Before
    fun setUp() {
        searchRequests.clear()
        suggestRequests.clear()
        deletedHistoryQueries.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                val path = url.encodedPath
                return when {
                    path == "/api/v1/search" -> {
                        val mode = url.queryParameter("mode").orEmpty()
                        val q = url.queryParameter("q").orEmpty()
                        searchRequests += "$mode:$q"
                        if (q == "分页") {
                            val page = searchRequests.count { it == "$mode:$q" }
                            val section = when (page) {
                                1 -> """{"source":"douyin","kind":"video","items":[{"source":"douyin","id":"one","title":"第一条"}],"nextCursor":"page2"}"""
                                2 -> """{"source":"douyin","errorCode":"need_companion","error":"抖音要求先完成验证"}"""
                                else -> """{"source":"douyin","kind":"video","items":[{"source":"douyin","id":"two","title":"第二条"}]}"""
                            }
                            if (page > 1 && url.queryParameter("cursor") != "page2") return MockResponse().addHeader("Connection", "close").setResponseCode(400)
                            return MockResponse().addHeader("Connection", "close").setBody("""{"sections":[$section]}""")
                        }
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                            """{"sections":[{"source":"${if (mode == "all") "douyin" else mode}","kind":"video","label":"视频","items":[{"source":"${if (mode == "all") "douyin" else mode}","id":"sr-1","title":"搜索结果-$q","author":"作者甲","authorId":"sec-author-1"}]}]}""",
                        )
                    }
                    path == "/api/v1/search/suggest" -> {
                        val mode = url.queryParameter("mode").orEmpty()
                        val q = url.queryParameter("q").orEmpty()
                        suggestRequests += "$mode:$q"
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"hot":["猫咪","科技"],"recent":[],"suggestions":[]}""")
                    }
                    path == "/api/v1/modes/douyin/channels" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"channels":[{"id":"recommend","title":"推荐","kind":"grid"}]}""",
                    )
                    path == "/api/v1/modes/douyin/feed" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"items":[{"source":"douyin","id":"dy-1","title":"抖音视频一","author":"姜姜","authorId":"sec-dy-1","aspect":"9:16","isVertical":true},{"source":"douyin","id":"dy-2","title":"抖音视频二","author":"小李","authorId":"sec-dy-2","aspect":"9:16","isVertical":true}]}""",
                    )
                    path == "/api/v1/modes/bili/channels" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"channels":[{"id":"popular","title":"热门","kind":"grid"}]}""",
                    )
                    path == "/api/v1/modes/bili/feed" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"items":[{"source":"bili","id":"BV1xx","title":"B站视频一","author":"UP主","authorId":"10086","aspect":"16:9"}]}""",
                    )
                    path == "/api/v1/hub/history" && request.method == "GET" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"items":[{"source":"douyin","id":"hist-1","title":"历史抖音视频","author":"姜姜","authorId":"sec-hist-1","progressSec":25,"durationSec":100}]}""",
                    )
                    path == "/api/v1/hub/history" && request.method == "DELETE" -> {
                        deletedHistoryQueries += "${url.queryParameter("source")}:${url.queryParameter("id")}"
                        MockResponse().addHeader("Connection", "close").setResponseCode(204)
                    }
                    path == "/api/v1/settings" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(request.body.readUtf8().ifBlank { "{}" })
                    path == "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":{}}""")
                    path == "/api/v1/update" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"current":"0.3.0","latest":"0.3.0","newer":false}""")
                    path == "/api/v1/companion/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"paired":false,"online":false}""")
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

    private fun createReadyVm(initialMode: Mode = Mode.DOUYIN): AppViewModel {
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
        AppViewModel::class.java.declaredMethods.first { it.name == "setRemoteWebUrl" }.apply {
            isAccessible = true
            invoke(vm, endpoint.remoteWebUrl)
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vm.selectMode(initialMode)
        return vm
    }

    private fun pumpFrames() {
        repeat(5) {
            composeRule.idleMain()
            ShadowLooper.idleMainLooper()
        }
    }

    @Test
    @Config(sdk = [23, 26, 28, 35], qualifiers = "w360dp-h740dp-port-xhdpi")
    fun touchSearchRetainsCursorAndCardsAcrossVerification() {
        val vm = createReadyVm()
        vm.openModeSearch(Mode.DOUYIN)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(760.dp, 540.dp)) { SearchPane(vm) }
            }
        }
        composeRule.runMain {
            vm.setSearchText("分页")
            vm.submitSearch("分页")
            vm.submitSearch("分页")
        }
        composeRule.awaitMain { searchRequests.size >= 2 && vm.search.submission?.loadingMoreKeys?.isEmpty() == true && vm.search.submission?.load is Load.Ready }
        pumpFrames()
        val section = vm.search.submission?.load?.valueOrNull?.sections?.first()
        assertEquals("page2", section?.nextCursor)
        assertEquals("one", section?.items?.single()?.id)
        composeRule.onNodeWithText("去抖音验证").performClick()
        composeRule.runMain {
            assertEquals(Mode.DOUYIN, vm.webLogin?.site?.mode)
            val target = android.net.Uri.parse(requireNotNull(vm.webLogin).startUrl)
            assertEquals("www.douyin.com", target.host)
            assertEquals(listOf("search", "分页"), target.pathSegments)
            vm.closeWebLogin()
        }
        composeRule.onNodeWithText("重试加载").performClick()
        composeRule.awaitMain { vm.search.submission?.load?.valueOrNull?.sections?.first()?.items?.size == 2 }
        assertEquals(3, searchRequests.size)
        composeRule.runMain {
            vm.clearInput()
            assertNull(vm.search.submission)
        }
    }

    @Test
    fun modeSupportsSearchHonorsBuiltinAndPluginCapabilities() {
        assertTrue(modeSupportsSearch(Mode.DOUYIN))
        assertTrue(modeSupportsSearch(Mode.HONGGUO))
        assertTrue(modeSupportsSearch(Mode.BILI))
        val searchablePlugin = Mode.of("custom_vod")
        assertTrue(
            modeSupportsSearch(
                searchablePlugin,
                ModeInfo(searchablePlugin, label = "自定义片源", capabilities = listOf("home", "search"), isPlugin = true),
            ),
        )
        val nonSearchPlugin = Mode.of("home_only")
        assertFalse(
            modeSupportsSearch(
                nonSearchPlugin,
                ModeInfo(nonSearchPlugin, label = "仅推荐", capabilities = listOf("home"), isPlugin = true),
            ),
        )
    }

    /** #1203: the search box takes Chinese from the TV's own input method, beside the remote keyboards. */
    @Test
    @Config(sdk = [28])
    fun searchBoxTakesChineseFromTheSystemInputMethod() {
        val vm = createReadyVm(Mode.DOUYIN)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { AppRoot(vm) }
            }
        }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready
        }
        pumpFrames()
        composeRule.onNode(hasText("搜索抖音") and hasClickAction()).performClick()
        pumpFrames()
        val imm = Shadows.shadowOf(composeRule.activity.getSystemService(InputMethodManager::class.java))
        val field = composeRule.onNodeWithContentDescription(SEARCH_BOX_LABEL)
        composeRule.onNodeWithText(SEARCH_IME_HINT).assertIsDisplayed()

        // Browsing onto the box does not raise the input method over the page; OK does.
        field.performSemanticsAction(SemanticsActions.RequestFocus)
        pumpFrames()
        field.assertIsFocused()
        assertTrue(vm.searchFieldFocused)
        assertFalse("focus alone must not raise the input method", imm.isSoftInputVisible)
        composeRule.onNodeWithText(SEARCH_IME_FOCUSED_HINT).assertIsDisplayed()
        field.performKeyInput { pressKey(Key.DirectionCenter) }
        pumpFrames()
        assertTrue("OK on the box opens the input method", imm.isSoftInputVisible)

        // What the input method commits is the query, and suggestions follow it.
        field.performTextInput("周杰伦")
        pumpFrames()
        assertEquals("周杰伦", vm.search.text)
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper(300, TimeUnit.MILLISECONDS) // past the suggest debounce
            suggestRequests.contains("douyin:周杰伦")
        }

        // The remote keyboards edit the same text the box shows.
        composeRule.onNode(hasText("删除") and hasClickAction()).performClick()
        composeRule.runMain { vm.pickLetter("Y") }
        pumpFrames()
        field.assertTextEquals("周杰Y")
        assertFalse("leaving the box puts the input method away", imm.isSoftInputVisible)

        // Back on the box, OK raises the input method again, and its search key searches and puts it away.
        field.performSemanticsAction(SemanticsActions.RequestFocus)
        field.performKeyInput { pressKey(Key.DirectionCenter) }
        pumpFrames()
        assertTrue(imm.isSoftInputVisible)
        field.performImeAction()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            searchRequests.contains("douyin:周杰Y")
        }
        pumpFrames() // the request may reach the server before the box redraws
        assertFalse(imm.isSoftInputVisible)

        // 清空 empties the box back to its placeholder.
        composeRule.onNode(hasText("清空") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals("", vm.search.text)
        field.assertTextEquals("搜索 抖音（按数字键选首字母）", includeEditableText = false)

        // Clicking with an air-mouse / pointer on the box also opens the input method.
        field.performClick()
        pumpFrames()
        assertTrue("pointer click on the box opens the input method", imm.isSoftInputVisible)
    }

    @Test
    fun keyboardKeysTypeIntoTheSearchBoxOnlyWhileItHasFocus() {
        // On TV a number key picks T9 letters, until the box has focus: then it is typed (#1203).
        assertFalse(typesIntoSearch(isTv = true, onSearchPage = true, searchFieldFocused = false, printing = true))
        assertTrue(typesIntoSearch(isTv = true, onSearchPage = true, searchFieldFocused = true, printing = true))
        assertFalse(typesIntoSearch(isTv = true, onSearchPage = true, searchFieldFocused = true, printing = false))
        assertFalse(typesIntoSearch(isTv = true, onSearchPage = false, searchFieldFocused = true, printing = true))
        assertTrue(typesIntoSearch(isTv = false, onSearchPage = true, searchFieldFocused = false, printing = true))
    }

    @Test
    fun rightPaneSingleModeSearchLocksToCurrentModeNeverCallsAllAndBackReturnsToBrowse() {
        val vm = createReadyVm(Mode.DOUYIN)
        var exitCount = 0
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm, onExit = { exitCount++ })
                }
            }
        }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready
        }
        pumpFrames()

        // Right-side content header exposes dedicated single-mode search pill "搜索抖音". Its magnifier is
        // drawn, so the label is the words alone, never a ⌕ that old TV fonts lack (#1200).
        composeRule.onNode(hasText("搜索抖音") and hasClickAction() and isFocusable()).assertIsDisplayed().performClick()
        pumpFrames()

        assertEquals(Page.SEARCH, vm.page)
        assertEquals(Mode.DOUYIN, vm.search.lockedMode)
        assertEquals(RemoteState.BrowseContent, vm.remote)
        // Keypad receives focus immediately and "在所有来源中搜索" toggle is hidden in single-mode search.
        composeRule.onNode(hasText("1") and hasClickAction()).assertIsFocused()
        composeRule.onNodeWithText("仅当前平台").assertExists()
        composeRule.onNodeWithText("在所有来源中搜索").assertDoesNotExist()

        // Wait for immediate single-mode suggest call.
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            suggestRequests.any { it.startsWith("douyin:") }
        }
        assertTrue("suggest must only query douyin", suggestRequests.all { it.startsWith("douyin:") })

        // Even if submitSearch(..., allSources = true) is invoked, locked single-mode search MUST stay on douyin (never all).
        composeRule.runMain { vm.submitSearch("猫咪", allSources = true) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            searchRequests.contains("douyin:猫咪")
        }
        assertFalse("single-mode search must NEVER call mode=all", searchRequests.any { it.startsWith("all:") })
        assertEquals(Mode.DOUYIN, vm.search.submission?.mode)

        // Pressing Back from single-mode search returns cleanly to the browse pane (not Rail, not exiting).
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()

        assertEquals(Page.FEED, vm.page)
        assertNull(vm.search.lockedMode)
        assertEquals(RemoteState.BrowseContent, vm.remote)
        assertEquals(0, exitCount)
        composeRule.onNodeWithText("抖音视频一").assertExists()

        // Top-left Rail global search icon still opens unlocked search for cross-platform aggregation.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(RemoteState.BrowseRail, vm.remote)
        composeRule.onNode(hasText("搜索") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals(Page.SEARCH, vm.page)
        assertNull(vm.search.lockedMode)
        composeRule.runMain { vm.submitSearch("测试", allSources = true) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            searchRequests.contains("all:测试")
        }
    }

    @Test
    fun menuOnLeftRailOpensContextualMenuTrapsFocusClosesOnBackAndReachesSettingsAndModePicker() {
        val vm = createReadyVm(Mode.DOUYIN)
        var exitCount = 0
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm, onExit = { exitCount++ })
                }
            }
        }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready
        }
        pumpFrames()
        assertEquals(RemoteState.BrowseRail, vm.remote)

        // Pressing MENU on left rail opens ContextMenuModal wrapped in OverlayFrame.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(ModalKind.CONTEXT_MENU, (vm.remote as? RemoteState.Modal)?.kind)
        composeRule.onNode(hasText("刷新当前内容", substring = true) and hasClickAction()).assertIsFocused()
        // Both the right-pane search bar beneath and the context menu modal expose "搜索抖音".
        composeRule.onAllNodes(hasText("搜索抖音", substring = true) and hasClickAction()).assertCountEquals(2)
        composeRule.onNode(hasText("切换同组平台：TikTok") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("平台显隐管理") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("切换平台（全部模式）") and hasClickAction()).assertExists()

        // D-pad presses must stay trapped inside OverlayFrame.
        for (dir in listOf(Key.DirectionLeft, Key.DirectionUp, Key.DirectionRight, Key.DirectionDown)) {
            repeat(5) {
                composeRule.onRoot().performKeyInput { pressKey(dir) }
                composeRule.idleMain()
            }
            assertEquals(ModalKind.CONTEXT_MENU, (vm.remote as? RemoteState.Modal)?.kind)
        }

        // System Back dismisses ContextMenuModal cleanly without exiting and restores BrowseRail.
        composeRule.runOnUiThread {
            composeRule.activity.onBackPressedDispatcher.onBackPressed()
        }
        pumpFrames()
        assertEquals(RemoteState.BrowseRail, vm.remote)
        assertFalse(composeRule.activity.isFinishing)
        assertEquals(0, exitCount)

        // Pressing MENU again and picking "平台显隐管理" opens Settings on the PLATFORMS tab.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.onNode(hasText("平台显隐管理") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals(Page.SETTINGS, vm.page)
        assertEquals(SettingsCategory.PLATFORMS, vm.settingsCategory)
        assertEquals(RemoteState.BrowseContent, vm.remote)

        // Return to Rail, open MENU, and reach ModePickerOverlay via "切换平台（全部模式）".
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.onNode(hasText("切换平台（全部模式）") and hasClickAction()).performClick()
        pumpFrames()
        assertTrue("切换平台 must open ModePickerOverlay", vm.remote is RemoteState.ModePicker)
        composeRule.onNodeWithText("切换模式").assertExists()
    }

    @Test
    fun menuOnFocusedCardShowsCardActionsAndHistoryRemoveAndRestoresFocusOnBack() {
        val vm = createReadyVm(Mode.DOUYIN)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready
        }
        pumpFrames()

        // Focus a Douyin card in the right-pane browse grid.
        val cards = vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]!!.load.valueOrNull!!.items
        composeRule.runMain {
            vm.intent(UiIntent.FocusedContent)
            vm.onCardFocused(cards[1], "${vm.feedKey(Mode.DOUYIN, "recommend")}/grid/${cards[1].id}/1", cards, vm.feedKey(Mode.DOUYIN, "recommend"))
        }
        pumpFrames()

        // Press MENU while focused on card -> opens card-specific ContextMenuModal.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(ModalKind.CONTEXT_MENU, (vm.remote as? RemoteState.Modal)?.kind)
        // Card title appears on both the card beneath and the ContextMenuModal header above.
        composeRule.onAllNodes(hasText("抖音视频二")).assertCountEquals(2)
        composeRule.onNode(hasText("立即播放", substring = true) and hasClickAction()).assertIsFocused()
        composeRule.onNode(hasText("进入作者主页", substring = true) and hasClickAction()).assertExists()
        composeRule.onAllNodes(hasText("搜索抖音", substring = true) and hasClickAction()).assertCountEquals(2)
        composeRule.onNode(hasText("刷新当前列表", substring = true) and hasClickAction()).assertExists()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).assertExists()

        // Pressing MENU again dismisses ContextMenuModal cleanly back to BrowseContent.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(RemoteState.BrowseContent, vm.remote)
        assertFalse(composeRule.activity.isFinishing)

        // On History page, focused card context menu offers "从历史记录移除".
        composeRule.runMain {
            vm.showPage(Page.HISTORY)
            vm.intent(UiIntent.EnterContent)
        }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.history is Load.Ready
        }
        pumpFrames()
        val histCard = vm.history.valueOrNull!!.first()
        composeRule.runMain {
            vm.intent(UiIntent.FocusedContent)
            vm.onCardFocused(histCard, "history/${histCard.source.id}/${histCard.id}/0", vm.history.valueOrNull!!, null)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        composeRule.onNode(hasText("从历史记录移除") and hasClickAction()).assertExists().performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            "douyin:hist-1" in deletedHistoryQueries
        }
        assertEquals(RemoteState.BrowseContent, vm.remote)
    }

    @Test
    fun menuInShortFeedAndLongPlayerShowsContextActionsDismissesOnBackAndReachesModePicker() {
        val vm = createReadyVm(Mode.DOUYIN)
        // Start with danmaku disabled so DanmakuLayer's per-frame Canvas loop does not spin Robolectric waitForIdle().
        vm.updateSettings { it.copy(danmakuEnabled = false) }
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        pumpFrames()

        // 1. ShortFeed player MENU opens ActionDock with like/collect/creator/danmaku/sleep/switch-mode.
        val shortSession = PlaySession(
            sessionId = "s-short-466",
            source = Mode.DOUYIN,
            id = "dy-play-1",
            title = "测试短视频",
            author = "姜姜",
            authorId = "sec-dy-1",
            streamUrl = server.url("/video.mp4").toString(),
            isVertical = true,
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD),
            actions = PlayActions(canLike = true, liked = true, canCollect = true, canFollow = true),
        )
        composeRule.runMain {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(shortSession, PlayRequest(Mode.DOUYIN, "dy-play-1"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        assertEquals(ShortPhase.ACTION_DOCK, (vm.remote as? RemoteState.ShortFeed)?.phase)
        composeRule.onNode(hasText("取消点赞") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("收藏") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("作者主页") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("弹幕：关") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("定时") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).assertExists()

        // Pressing Back dismisses ActionDock without exiting player.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as? RemoteState.ShortFeed)?.phase)

        // Pressing MENU and clicking "切换平台" opens ModePickerOverlay cleanly.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).performClick()
        pumpFrames()
        assertTrue(vm.remote is RemoteState.ModePicker)
        composeRule.onNodeWithText("切换模式").assertExists()

        // 2. LongPlayer MENU opens BottomDrawer with danmaku/interact/sleep/switch-mode.
        val longSession = PlaySession(
            sessionId = "s-long-466",
            source = Mode.BILI,
            id = "BV1long",
            title = "测试长视频",
            author = "UP主",
            streamUrl = server.url("/long.mp4").toString(),
            episodes = listOf(Episode(0, "ep1", "第1集"), Episode(1, "ep2", "第2集")),
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD),
            actions = PlayActions(canLike = true, canCollect = true),
        )
        composeRule.runMain {
            vm.intent(UiIntent.ModeChosen)
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(longSession, PlayRequest(Mode.BILI, "BV1long"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as? RemoteState.LongPlayer)?.phase)
        composeRule.onNode(hasText("弹幕") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("互动") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("定时") and hasClickAction()).assertExists()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).assertExists()

        // Back dismisses BottomDrawer without leaving player.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(LongPhase.Playing, (vm.remote as? RemoteState.LongPlayer)?.phase)

        // MENU -> 切换平台 reaches ModePickerOverlay from LongPlayer as well.
        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN)) }
        pumpFrames()
        composeRule.onNode(hasText("切换平台") and hasClickAction()).performClick()
        pumpFrames()
        assertTrue(vm.remote is RemoteState.ModePicker)
    }
}
