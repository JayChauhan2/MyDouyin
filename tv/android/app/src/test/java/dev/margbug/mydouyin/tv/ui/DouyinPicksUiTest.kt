package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.ChannelsResponse
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterGroup
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.TvSettings
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicReference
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
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class DouyinPicksUiTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val serverSettings = AtomicReference(TvSettings())
    private val pickTabs = listOf(
        FilterOption("", "全部"),
        FilterOption("100000", "公开课"),
        FilterOption("300213", "知识"),
    )
    private val feedRequests = CopyOnWriteArrayList<String>()
    private val createdVms = mutableListOf<AppViewModel>()

    @Before
    fun setUp() {
        serverSettings.set(TvSettings())
        feedRequests.clear()
        createdVms.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when (url.encodedPath) {
                    "/api/v1/settings" -> {
                        if (request.method == "PUT") {
                            val decoded = CoreJson.decodeFromString(TvSettings.serializer(), request.body.readUtf8())
                            serverSettings.set(decoded)
                        }
                        val body = CoreJson.encodeToString(TvSettings.serializer(), serverSettings.get())
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
                    }
                    "/api/v1/modes/douyin/channels" -> {
                        val all = listOf(
                            ChannelTab("recommend", "推荐", ChannelKind.SHORT_FEED),
                            ChannelTab("picks", "精选", ChannelKind.GRID),
                            ChannelTab("follow", "关注", ChannelKind.GRID),
                        )
                        val hidden = serverSettings.get().hiddenDouyinChannels
                        val body = CoreJson.encodeToString(ChannelsResponse.serializer(), ChannelsResponse(all.filter { it.id !in hidden }, all))
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
                    }
                    "/api/v1/modes/douyin/feed" -> {
                        val ch = url.queryParameter("channel").orEmpty()
                        val filter = url.queryParameter("filter").orEmpty()
                        feedRequests += "$ch|$filter"
                        val page = if (ch == "picks") {
                            val itemTitle = if (filter.contains("300213")) "量子力学公开课" else "三十分钟讲透计算机网络"
                            FeedPage(
                                items = listOf(
                                    MediaCard(
                                        source = Mode.DOUYIN,
                                        id = if (filter.contains("300213")) "kn-1" else "jx-1",
                                        title = itemTitle,
                                        author = "硬核科普",
                                        aspect = Aspect.LANDSCAPE,
                                        badge = "30:00",
                                        isVertical = false,
                                    ),
                                ),
                                filters = listOf(
                                    FilterGroup(
                                        key = "tab",
                                        label = "分类",
                                        options = pickTabs.filterNot {
                                            (it.value.toIntOrNull() ?: 0) in serverSettings.get().hiddenDouyinPickTabs
                                        },
                                    ),
                                ),
                            )
                        } else {
                            FeedPage(
                                items = listOf(
                                    MediaCard(
                                        source = Mode.DOUYIN,
                                        id = "rec-1",
                                        title = "推荐短视频",
                                        aspect = Aspect.VERTICAL,
                                        isVertical = true,
                                    ),
                                ),
                            )
                        }
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(CoreJson.encodeToString(FeedPage.serializer(), page))
                    }
                    "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":{}}""")
                    else -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        createdVms.forEach { vm -> runCatching { vm.playback.close() } }
        createdVms.clear()
        server.shutdown()
    }

    private fun createReadyVm(): AppViewModel {
        val sleepScope = TestScope(StandardTestDispatcher())
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(
            app = app,
            sleepScope = sleepScope,
            sleepClockMs = { sleepScope.testScheduler.currentTime },
        )
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "test-token")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        createdVms += vm
        return vm
    }

    @Test
    @Config(qualifiers = "zh-rCN-w960dp-h540dp-land-xhdpi")
    fun managePicksCategoriesOnTv() = managePicksCategories(phone = false)

    @Test
    @Config(qualifiers = "zh-rCN-w390dp-h840dp-port-xhdpi")
    fun managePicksCategoriesOnPhone() = managePicksCategories(phone = true)

    private fun managePicksCategories(phone: Boolean) {
        val vm = createReadyVm()
        vm.updateSettings { it.copy(douyinPickTabs = pickTabs) }
        vm.selectMode(Mode.DOUYIN)
        vm.loadDouyinChannelCatalog()
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            vm.channels is Load.Ready && vm.douyinChannelCatalog.isNotEmpty() && serverSettings.get().douyinPickTabs == pickTabs
        }
        vm.selectChannel(vm.channels.valueOrNull!!.first { it.id == "picks" })
        vm.setFilter("tab", "300213")
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds["douyin/picks"]?.load?.valueOrNull?.items?.single()?.id == "kn-1"
        }
        vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides !phone, LocalCompactTouch provides phone) { SettingsPane(vm) }
        }
        fun click(label: String) {
            // On phones all rows in this card share a single LazyColumn item.
            if (!phone || label == "精选分类管理") {
                composeRule.onAllNodes(hasScrollToIndexAction())[if (phone) 0 else 1].performScrollToNode(hasText(label))
            }
            composeRule.onNodeWithText(label).performScrollTo().performClick()
        }
        fun expectOptions(vararg labels: String) {
            composeRule.waitUntil(60_000) {
                ShadowLooper.idleMainLooper()
                val options = vm.feeds["douyin/picks"]?.load?.valueOrNull?.filters?.single()?.options
                options?.map { it.label } == labels.toList()
            }
        }
        click("精选分类管理")
        click("知识")
        expectOptions("全部", "公开课")
        assertEquals("picks", vm.channelId)
        assertEquals("", vm.feeds["douyin/picks"]?.filter?.get("tab").orEmpty())
        click("全部")
        expectOptions("公开课")
        assertEquals("100000", vm.feeds["douyin/picks"]?.filter?.get("tab"))
        click("公开课")
        assertEquals(listOf(300213, 0), vm.settings.hiddenDouyinPickTabs)
        click("恢复默认")
        expectOptions("全部", "公开课", "知识")
        assertTrue(serverSettings.get().hiddenDouyinPickTabs.isEmpty())
        assertEquals("100000", vm.feeds["douyin/picks"]?.filter?.get("tab"))
    }

    @Test
    fun douyinPicksLoadsOnDemandFiltersCategoriesAndTogglesOffAndOnFromSettings() {
        val vm = createReadyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }

        composeRule.runOnIdle { vm.selectMode(Mode.DOUYIN) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.channels.valueOrNull?.any { it.id == "picks" } == true && feedRequests.any { it.startsWith("recommend|") }
        }
        composeRule.waitForIdle()
        assertEquals("recommend", vm.channelId)
        assertFalse("picks feed must not be fetched until selected", feedRequests.any { it.startsWith("picks|") })

        composeRule.runOnIdle {
            val picks = vm.channels.valueOrNull!!.first { it.id == "picks" }
            vm.selectChannel(picks)
        }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.feeds["douyin/picks"]?.load is Load.Ready
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("三十分钟讲透计算机网络").assertExists()
        composeRule.onNodeWithText("知识").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            feedRequests.contains("picks|tab=300213") &&
                vm.feeds["douyin/picks"]?.load?.valueOrNull?.items?.firstOrNull()?.id == "kn-1"
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("量子力学公开课").assertExists()

        composeRule.runOnIdle { vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS) }
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            vm.douyinChannelCatalog.any { it.id == "picks" }
        }
        composeRule.waitForIdle()
        // Hiding the tab on screen moves to the first one shown (#753).
        composeRule.onNodeWithText("抖音「精选」栏目").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.settings.hiddenDouyinChannels == listOf("picks") &&
                vm.channels.valueOrNull?.none { it.id == "picks" } == true
        }
        composeRule.waitForIdle()
        assertEquals("recommend", vm.channelId)
        assertFalse(vm.feeds.containsKey("douyin/picks"))

        val requestsBeforeReenable = feedRequests.count { it.startsWith("picks|") }
        composeRule.onNodeWithText("抖音「精选」栏目").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.settings.hiddenDouyinChannels.isEmpty() &&
                vm.channels.valueOrNull?.any { it.id == "picks" } == true
        }
        composeRule.waitForIdle()
        assertEquals("recommend", vm.channelId)
        assertEquals(requestsBeforeReenable, feedRequests.count { it.startsWith("picks|") })

        // The last tab shown stays.
        composeRule.onNodeWithText("抖音「推荐」栏目").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.settings.hiddenDouyinChannels == listOf("recommend") && vm.channelId == "picks"
        }
        composeRule.onNodeWithText("抖音「精选」栏目").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.settings.hiddenDouyinChannels == listOf("recommend", "picks") && vm.channelId == "follow"
        }
        composeRule.onNodeWithText("抖音「关注」栏目").performClick()
        composeRule.waitForIdle()
        ShadowLooper.idleMainLooper()
        assertEquals(listOf("recommend", "picks"), vm.settings.hiddenDouyinChannels)

        // 热搜 hides from the same page.
        composeRule.onNodeWithText("抖音热搜榜").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            serverSettings.get().hideDouyinHot
        }
    }
}
