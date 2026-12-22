package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.requiredSize
import androidx.tv.material3.Text
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import dev.margbug.mydouyin.tv.core.AddSourceRequest
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.ErrorAction
import dev.margbug.mydouyin.tv.core.ErrorDetail
import dev.margbug.mydouyin.tv.core.TvSettings
import java.util.concurrent.CopyOnWriteArrayList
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
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class SourcesPaneUaTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val postedSources = CopyOnWriteArrayList<AddSourceRequest>()
    private val savedSettings = CopyOnWriteArrayList<TvSettings>()

    @Before
    fun setUp() {
        postedSources.clear()
        savedSettings.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    request.method == "PUT" && path == "/api/v1/settings" -> {
                        val body = request.body.readUtf8()
                        savedSettings.add(CoreJson.decodeFromString(TvSettings.serializer(), body))
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
                    }
                    request.method == "POST" && path == "/api/v1/tvbox/sources" -> {
                        val req = CoreJson.decodeFromString(AddSourceRequest.serializer(), request.body.readUtf8())
                        postedSources.add(req)
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"id":"live-new","kind":"${req.kind}","name":"${req.name}"}""")
                    }
                    path == "/api/v1/tvbox/sources" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                        """{"subscriptions":[],"disks":[],"lives":[{"id":"live-1","name":"客厅直播","url":"https://iptv.example/existing.m3u","userAgent":"ExistingUA/1.0"}],"activeSubId":"","tmdbKey":"","localType3":${if (savedSettings.lastOrNull()?.tvboxLocalT3 == true) "[\"DEX\"]" else "[]"},"skippedType3":["JVM"]}""",
                    )
                    path == "/api/v1/tvbox/live/groups" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"groups":[]}""")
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

    private fun showSources(content: @Composable (AppViewModel) -> Unit = { SourcesPane(it) }): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        val initDeadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < initDeadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(server.url("/").toString().trimEnd('/'), "tok")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        vm.refreshSources()
        val loadDeadline = System.currentTimeMillis() + 60_000
        while (vm.sources !is Load.Ready && System.currentTimeMillis() < loadDeadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    content(vm)
                }
            }
        }

        return vm
    }

    @Test
    fun enablingLocalT3SeparatesLocalAndCompanionSites() {
        val vm = showSources()
        val label = "允许电视本机解析 T3 源（实验）"
        composeRule.onNodeWithText(label).performScrollTo().performClick()
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            vm.sources.valueOrNull?.localType3 == listOf("DEX")
        }
        assertTrue(savedSettings.single().tvboxLocalT3)
        composeRule.onNodeWithText("本机可解析 · DEX").performScrollTo().assertIsDisplayed()
        composeRule.onNode(hasScrollToIndexAction() and hasAnyDescendant(hasText(label)))
            .performScrollToNode(hasText("本机已跳过 · JVM"))
        composeRule.onNodeWithText("本机已跳过 · JVM").assertIsDisplayed()
        composeRule.onNodeWithText(label).performScrollTo().performClick()
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            savedSettings.size == 2 && vm.sources.valueOrNull?.localType3?.isEmpty() == true
        }
        composeRule.onNodeWithText("已跳过 1 个安卓源", substring = true).performScrollTo().assertIsDisplayed()
    }

    @Test
    fun typeThreeErrorTurnsOnLocalT3AndRetries() {
        var retried = 0
        val error = ErrorDetail(code = NEED_LOCAL_T3, message = "该片源需要电脑端伴侣的安卓源引擎", action = ErrorAction.COMPANION)
        val vm = showSources { ErrorPane(it, error) { retried++ } }
        composeRule.onNodeWithText(LOCAL_T3_OFFER, substring = true).assertIsDisplayed()
        composeRule.onNodeWithText("连接桌面伴侣").assertIsDisplayed()
        composeRule.onNodeWithText("本机解析 T3").performClick()
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            retried == 1
        }
        assertTrue(savedSettings.single().tvboxLocalT3)
        assertTrue(vm.settings.tvboxLocalT3)
    }

    @Test
    @GraphicsMode(GraphicsMode.Mode.NATIVE)
    fun aPairedEngineDexLoaderErrorShowsInFullWithTheLocalT3Button() {
        // The core's message for a shelled spider the paired NAS cannot run (#1058).
        val exception = "com.github.catvod.spider.Init: java.lang.NoClassDefFoundError: dalvik/system/DexClassLoader"
        val message = "tvbox: 🔥|豆瓣|推荐 的 T3 爬虫 homeContent 失败：这个源是带壳的安卓源：爬虫要用 Android 的 dalvik.system.DexClassLoader " +
            "动态加载第二段（常为加密的）dex，已配对伴侣（NAS / 电脑）的 JVM 安卓源引擎暂时运行不了这类源。可以在电视「设置 → 平台与账号」" +
            "或 MyTV「片源管理」里开启「允许电视本机解析 T3 源（实验）」，由电视自己的安卓运行时解析；或换用常规 TVBox 源。" +
            "原始错误：站点暂不可用（$exception）"
        var retried = 0
        val error = ErrorDetail(code = NEED_LOCAL_T3, message = message, action = ErrorAction.COMPANION)
        // A phone-wide pane: the message wraps over many lines and pushes what follows down.
        showSources {
            Column(Modifier.requiredSize(360.dp, 800.dp)) {
                ErrorPane(it, error) { retried++ }
                Text("下方内容")
            }
        }
        composeRule.onNodeWithText(message, substring = true).assertIsDisplayed()
        composeRule.onNodeWithText(exception, substring = true).assertIsDisplayed()
        val layouts = mutableListOf<TextLayoutResult>()
        composeRule.onNodeWithText(message, substring = true).fetchSemanticsNode()
            .config[SemanticsActions.GetTextLayoutResult].action?.invoke(layouts)
        assertFalse("the message is cut off", layouts.single().didOverflowHeight)
        val button = composeRule.onNodeWithText("本机解析 T3").getUnclippedBoundsInRoot()
        val below = composeRule.onNodeWithText("下方内容").getUnclippedBoundsInRoot()
        assertTrue("the button is squeezed to ${button.height}", button.height >= 24.dp)
        assertTrue("the pane's button ends at ${button.bottom}, under what follows at ${below.top}", button.bottom <= below.top)
        composeRule.onNodeWithText("本机解析 T3").assertIsDisplayed().performClick()
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            retried == 1
        }
        assertTrue(savedSettings.single().tvboxLocalT3)
    }

    @Test
    fun sourcesPaneShowsCustomUaTagAndSubmitsCustomUserAgent() {
        showSources()
        // Existing source with custom UA displays the tag.
        composeRule.onNodeWithText("自定义 UA").assertIsDisplayed()

        // Open inline add form and submit a live source with custom User-Agent.
        composeRule.onNodeWithText("添加直播 / 订阅").performClick()
        composeRule.onNodeWithText("User-Agent（选填）").assertIsDisplayed()
        composeRule.onNodeWithText("https://...").performTextInput("https://iptv.example/new.m3u")
        composeRule.onNodeWithText("例如：AptvPlayer/1.4.10（留空使用默认）").performTextInput("AptvPlayer/1.4.10")
        composeRule.onNodeWithText("添加直播源").performClick()

        val deadline = System.currentTimeMillis() + 60_000
        while (postedSources.isEmpty() && System.currentTimeMillis() < deadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        assertEquals(1, postedSources.size)
        assertEquals("live", postedSources[0].kind)
        assertEquals("https://iptv.example/new.m3u", postedSources[0].url)
        assertEquals("AptvPlayer/1.4.10", postedSources[0].userAgent)

        // MyTV proxy toggle defaults off (direct) and persists tvboxUseProxy=true on click.
        composeRule.onNodeWithText("MyTV 使用代理").assertIsDisplayed()
        composeRule.onNodeWithText("关（默认直连）").assertIsDisplayed()
        composeRule.onNodeWithText("MyTV 使用代理").performClick()

        val settingsDeadline = System.currentTimeMillis() + 60_000
        while (savedSettings.isEmpty() && System.currentTimeMillis() < settingsDeadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        assertEquals(1, savedSettings.size)
        assertTrue(savedSettings[0].tvboxUseProxy)
        composeRule.onNodeWithText("开 · 跟随系统代理").assertIsDisplayed()
    }
}
