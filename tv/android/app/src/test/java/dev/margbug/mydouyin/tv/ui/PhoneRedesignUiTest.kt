package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onLast
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CompanionStatus
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.HistoryResponse
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SavedCompanion
import dev.margbug.mydouyin.tv.core.SourceEntry
import dev.margbug.mydouyin.tv.core.TvboxSources
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.designsystem.BlackHoleDarkTokens
import dev.margbug.mydouyin.tv.ui.designsystem.PorcelainLightTokens
import dev.margbug.mydouyin.tv.ui.designsystem.ReaderPaperTheme
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor
import dev.margbug.mydouyin.tv.ui.designsystem.onModeAccentInkFor
import dev.margbug.mydouyin.tv.ui.theme.AppThemeMode
import dev.margbug.mydouyin.tv.ui.theme.accentOf
import dev.margbug.mydouyin.tv.ui.theme.onAccentInkOf
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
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
 * End-to-end unit and Robolectric Compose tests for the iOS-aligned Android phone redesign:
 * - Unified Porcelain Light / Black Hole Dark tokens, contrast-safe mode accents, 3 reader paper themes
 * - Option A floating capsule bottom dock + Ximalaya background audio minimize-to-orb continuity
 * - Phone Library cross-search filtering and embedded T3 sources
 * - Phone Settings theme segmented control, pushed Danmaku preview subpage, and the proxy URL editor
 * - Phone Companion 2-row peer card width fit at 390dp without overflow
 * - Phone Creator adaptive 2-col (landscape) / 3-col (vertical) grid columns
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneRedesignUiTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val recordedSettingsBodies = CopyOnWriteArrayList<String>()
    private val recordedProxyBodies = CopyOnWriteArrayList<String>()

    @Before
    fun setUp() {
        recordedSettingsBodies.clear()
        recordedProxyBodies.clear()
        val app = compose.activity.application
        app.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        app.getSharedPreferences("reader", Context.MODE_PRIVATE).edit().clear().commit()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val body = when (url.encodedPath) {
                    "/api/v1/modes/bili/channels" ->
                        """{"channels":[{"id":"home","title":"推荐","kind":"grid"}]}"""
                    "/api/v1/modes/bili/feed" -> {
                        val channel = url.queryParameter("channel").orEmpty()
                        if (channel.startsWith("author:")) {
                            val items = List(4) { i ->
                                MediaCard(Mode.BILI, "b$i", "B站作品 $i", aspect = Aspect.LANDSCAPE)
                            }
                            CoreJson.encodeToString(
                                FeedPage(
                                    hero = MediaCard(Mode.BILI, "u1", "极客实验室"),
                                    items = items,
                                ),
                            )
                        } else {
                            CoreJson.encodeToString(
                                FeedPage(
                                    items = listOf(
                                        MediaCard(Mode.BILI, "v1", "原生播放器架构实战", aspect = Aspect.LANDSCAPE),
                                    ),
                                ),
                            )
                        }
                    }
                    "/api/v1/modes/douyin/feed" -> {
                        val items = List(6) { i ->
                            MediaCard(Mode.DOUYIN, "d$i", "抖音作品 $i", aspect = Aspect.VERTICAL, isVertical = true)
                        }
                        CoreJson.encodeToString(
                            FeedPage(
                                hero = MediaCard(Mode.DOUYIN, "u2", "短片创作者"),
                                items = items,
                            ),
                        )
                    }
                    "/api/v1/hub/history" -> CoreJson.encodeToString(
                        HistoryResponse(
                            items = listOf(
                                MediaCard(
                                    source = Mode.BILI,
                                    id = "BV1a",
                                    title = "三体动画全集解析",
                                    author = "科幻频道",
                                    progressSec = 300,
                                    durationSec = 1200,
                                ),
                                MediaCard(
                                    source = Mode.RENREN,
                                    id = "rr2",
                                    title = "权力的游戏第八季",
                                    author = "美剧控",
                                    progressSec = 600,
                                    durationSec = 3600,
                                ),
                            ),
                        ),
                    )
                    "/api/v1/tvbox/sources" -> CoreJson.encodeToString(
                        TvboxSources(
                            activeSubId = "site-1",
                            subscriptions = listOf(
                                SourceEntry(id = "site-1", name = "极速高清影视源", url = "https://example.com/1.json", kind = "subscription", active = true),
                                SourceEntry(id = "site-2", name = "备用蓝光线路", url = "https://example.com/2.json", kind = "subscription", active = false),
                            ),
                        ),
                    )
                    "/api/v1/settings" -> {
                        if (request.method == "PUT") {
                            val reqBody = request.body.readUtf8()
                            recordedSettingsBodies.add(reqBody)
                            reqBody
                        } else {
                            """{"proxyUrl":"","danmakuEnabled":true}"""
                        }
                    }
                    "/api/v1/native/proxy" -> {
                        recordedProxyBodies.add(request.body.readUtf8())
                        """{"ok":true}"""
                    }
                    "/api/v1/companion/status" -> CoreJson.encodeToString(
                        CompanionStatus(
                            paired = true,
                            online = true,
                            peerId = "peer-mac",
                            peerName = "MacBook Pro 客厅工作站",
                            host = "192.168.1.18",
                            port = 43220,
                            capabilities = listOf("t3", "cookies"),
                            lastSyncAt = "刚刚",
                            saved = listOf(
                                SavedCompanion(
                                    peerId = "peer-mac",
                                    peerName = "MacBook Pro 客厅工作站",
                                    host = "192.168.1.18",
                                    port = 43220,
                                    active = true,
                                    online = true,
                                    lastSyncAt = "刚刚",
                                ),
                            ),
                        ),
                    )
                    "/api/v1/companion/discover" -> """{"peers":[]}"""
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

    private fun createReadyVm(mode: Mode = Mode.BILI): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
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
        compose.runMain { vm.selectMode(mode) }
        return vm
    }

    @Test
    fun designTokensContrastSafetyAndIndependentReaderPaperThemes() {
        assertEquals(Color(0xFFF5F7FB), PorcelainLightTokens.canvas)
        assertEquals(Color(0xFFFFFFFF), PorcelainLightTokens.surface)
        assertEquals(Color(0xFF000000), BlackHoleDarkTokens.canvas)
        assertEquals(Color(0xFF15161C), BlackHoleDarkTokens.surface)

        // TikTok cyan adapts between light (#008A82) and dark (#25F4EE) with dark ink on cyan fills.
        assertEquals(Color(0xFF008A82), modeAccentFor(Mode.TIKTOK, null, darkTheme = false))
        assertEquals(Color(0xFF25F4EE), modeAccentFor(Mode.TIKTOK, null, darkTheme = true))
        assertEquals(Color(0xFF071414), onModeAccentInkFor(Mode.TIKTOK, darkTheme = true))
        assertEquals(Color(0xFF071414), onAccentInkOf(Mode.TIKTOK, darkTheme = true))
        // Dark Bili bright pink uses deep dark ink for contrast.
        assertEquals(Color(0xFFFB7299), accentOf(Mode.BILI, null, darkTheme = true))
        assertEquals(Color(0xFF1A0810), onAccentInkOf(Mode.BILI, darkTheme = true))
        assertEquals(Color.White, onAccentInkOf(Mode.YOUTUBE, darkTheme = false))

        // Reader paper themes default to app appearance until explicitly selected, then persist independently.
        assertEquals(ReaderPaperTheme.WARM_PAPER, ReaderPaperTheme.defaultForAppDark(appDark = false))
        assertEquals(ReaderPaperTheme.OLED_INK, ReaderPaperTheme.defaultForAppDark(appDark = true))
        val vm = createReadyVm()
        assertEquals(AppThemeMode.SYSTEM, vm.themeMode)
        assertEquals(null, vm.readerPaperTheme)
        vm.selectReaderPaperTheme(ReaderPaperTheme.SAGE_EYE)
        assertEquals(ReaderPaperTheme.SAGE_EYE, vm.readerPaperTheme)
        assertEquals(AppThemeMode.SYSTEM, vm.themeMode)

        vm.selectReaderPaperTheme(ReaderPaperTheme.OLED_INK)
        val reloaded = createReadyVm()
        assertEquals(ReaderPaperTheme.OLED_INK, reloaded.readerPaperTheme)
        assertEquals(AppThemeMode.SYSTEM, reloaded.themeMode)
    }

    @Test
    fun floatingDockAndBackgroundAudioOrbContinuity() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }

        // Option A floating dock exposes all 4 primary tabs on phones.
        compose.onNodeWithText("发现").assertIsDisplayed()
        compose.onNodeWithText("搜索").assertIsDisplayed()
        compose.onNodeWithText("片库").assertIsDisplayed()
        compose.onNodeWithText("设置").assertIsDisplayed()
        assertFalse(vm.hasMinimizedAudio)

        // Open a Ximalaya audio session -> PhoneAudioPlayerScreen renders.
        val audioSession = PlaySession(
            sessionId = "xm-1",
            source = Mode.XIMALAYA,
            id = "album-42",
            title = "三体广播剧",
            subtitle = "第 1 集 · 科学边界",
            author = "喜马拉雅出品",
            streamUrl = server.url("/audio.m4a").toString(),
            episodes = listOf(
                Episode(index = 0, title = "第 1 集 · 科学边界", id = "ep-1"),
                Episode(index = 1, title = "第 2 集 · 台球", id = "ep-2"),
            ),
        )
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(audioSession, PlayRequest(Mode.XIMALAYA, "album-42"), startAtSec = 0)
        }
        compose.onNodeWithText("喜马拉雅 · 后台播放中").assertIsDisplayed()

        // Tapping minimize ("收起播放") returns to Browse while preserving session and showing Audio Orb in dock.
        compose.onNodeWithContentDescription("收起播放").assertIsDisplayed().performClick()
        compose.idleMain()
        assertTrue(vm.remote is RemoteState.Browse)
        assertTrue(vm.hasMinimizedAudio)
        assertNotNull(vm.playback.session)

        val orb = compose.onNodeWithContentDescription("展开播放器：三体广播剧，长按更多").assertIsDisplayed()
        // Tapping the embedded Audio Orb reopens PhoneAudioPlayerScreen.
        orb.performClick()
        compose.idleMain()
        assertTrue(vm.remote is RemoteState.LongPlayer)
        assertFalse(vm.audioPlayerMinimized)
        compose.onNodeWithText("喜马拉雅 · 后台播放中").assertIsDisplayed()

        // Stopping background audio clears the orb cleanly.
        compose.onNodeWithContentDescription("关闭播放").performClick()
        compose.idleMain()
        assertFalse(vm.hasMinimizedAudio)
    }

    @Test
    fun audioOrbLongPressOpensAMenuInsteadOfStoppingAudio() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }
        val session = PlaySession(
            sessionId = "xm-2",
            source = Mode.XIMALAYA,
            id = "album-7",
            title = "明朝那些事儿",
            streamUrl = server.url("/audio.m4a").toString(),
        )
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(Mode.XIMALAYA, "album-7"), startAtSec = 0)
        }
        compose.onNodeWithContentDescription("收起播放").performClick()
        compose.idleMain()

        compose.onNodeWithContentDescription("展开播放器：明朝那些事儿，长按更多").performTouchInput { longClick() }
        compose.idleMain()
        assertTrue("a long press must not stop the audio", vm.hasMinimizedAudio)
        compose.onNodeWithText("打开播放器").assertIsDisplayed()
        compose.onNodeWithText("关闭音频").assertIsDisplayed().performClick()
        compose.idleMain()
        assertFalse(vm.hasMinimizedAudio)
        compose.onNodeWithText("打开播放器").assertDoesNotExist()
    }

    @Test
    fun dockSearchTabKeepsTheQueryAndHasNoBackArrow() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }

        // The header search is mode-locked (with a back arrow) and the query is typed there.
        compose.onNodeWithContentDescription("搜索").performClick()
        compose.onNode(hasSetTextAction()).performTextInput("三体")
        compose.idleMain()
        assertEquals(Mode.BILI, vm.search.lockedMode)
        compose.onNodeWithText("发现").performClick()
        compose.idleMain()

        compose.onNodeWithText("搜索").performClick()
        compose.idleMain()
        assertEquals(Page.SEARCH, vm.page)
        assertEquals(null, vm.search.lockedMode)
        assertEquals("三体", vm.search.text)
        compose.onNode(hasSetTextAction() and hasText("三体")).assertExists()
        compose.onNodeWithContentDescription("返回").assertDoesNotExist()
    }

    @Test
    fun modeDeckLabelsTvboxAndItsQuickNavOpensUnlockedSearch() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }
        compose.onNodeWithText("哔哩哔哩").performClick()
        compose.onNodeWithText("切换平台").assertIsDisplayed()
        assertTrue(compose.onAllNodesWithText("TVBox").fetchSemanticsNodes().isNotEmpty())

        // The deck's quick-nav capsule is the last 搜索 in the tree (the dock's sits under the scrim).
        compose.onAllNodesWithText("搜索").onLast().performClick()
        compose.idleMain()
        compose.onNodeWithText("切换平台").assertDoesNotExist()
        assertEquals(Page.SEARCH, vm.page)
        assertEquals(null, vm.search.lockedMode)
    }

    @Test
    fun phoneLibraryCrossSearchFiltersHistoryAndSwitchesToSources() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }

        compose.onNodeWithText("片库").performClick()
        awaitCondition { vm.history is Load.Ready }

        compose.onNodeWithText("三体动画全集解析").assertIsDisplayed()
        compose.onNodeWithText("权力的游戏第八季").assertIsDisplayed()

        // Live cross-search filters visible history cards.
        compose.onNode(hasSetTextAction()).performTextInput("三体")
        compose.idleMain()
        compose.onNodeWithText("三体动画全集解析").assertIsDisplayed()
        compose.onNodeWithText("权力的游戏第八季").assertDoesNotExist()

        // Clearing the query brings the tabs back; 影视源 lists the sources as native rows.
        compose.onNode(hasSetTextAction()).performTextClearance()
        compose.onNodeWithText("影视源").performClick()
        awaitCondition { vm.sources is Load.Ready }
        compose.onNodeWithText("极速高清影视源").assertIsDisplayed()
        compose.onNodeWithText("使用中").assertIsDisplayed()
    }

    @Test
    fun phoneSettingsThemeSegmentedControlDanmakuPreviewAndInlineProxy() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }

        compose.onNodeWithText("设置").performClick()
        compose.idleMain()

        // Segmented theme control defaults to SYSTEM on phones and switches cleanly.
        assertEquals(AppThemeMode.SYSTEM, vm.themeMode)
        compose.onNodeWithText("浅色").assertIsDisplayed().performClick()
        compose.idleMain()
        assertEquals(AppThemeMode.LIGHT, vm.themeMode)

        // Scroll to Danmaku row and push its subpage with the live preview.
        val list = compose.onNode(androidx.compose.ui.test.hasScrollToNodeAction())
        list.performScrollToNode(hasText("弹幕与双语字幕"))
        compose.onNodeWithText("弹幕与双语字幕").performClick()
        compose.idleMain()
        list.performScrollToNode(hasText("播放时默认叠加滚动弹幕"))
        compose.onNodeWithText("播放时默认叠加滚动弹幕").assertIsDisplayed()

        // The proxy editor lives in the 平台账号与代理 subpage.
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        list.performScrollToNode(hasText("平台账号与代理"))
        compose.onNodeWithText("平台账号与代理").performClick()
        compose.idleMain()

        // Scroll to inline Proxy URL editor, enter a proxy, and tap "保存".
        list.performScrollToNode(hasText("海外代理（YouTube / TikTok）"))
        list.performScrollToNode(hasText("保存"))
        compose.onNode(hasSetTextAction()).performTextInput("http://127.0.0.1:7890")
        compose.onNodeWithText("保存").performClick()
        awaitCondition {
            recordedSettingsBodies.any { it.contains("127.0.0.1:7890") } &&
                recordedProxyBodies.any { it.contains("127.0.0.1:7890") }
        }
        assertEquals("http://127.0.0.1:7890", vm.settings.proxyUrl)
    }

    @Test
    fun phoneCompanionTwoRowPeerCardFits390dpWithoutOverflow() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }

        compose.runMain { vm.showPage(Page.COMPANION) }
        awaitCondition { vm.companion.saved.isNotEmpty() }

        // Phone-native manual address entry is visible and saved peer 2-row action buttons fit within 390dp.
        compose.onNodeWithText("MacBook Pro 客厅工作站").assertIsDisplayed()
        val syncBtn = compose.onAllNodesWithText("立即同步")[0].assertIsDisplayed()
        val disconnectBtn = compose.onAllNodesWithText("断开")[0].assertIsDisplayed()
        val removeBtn = compose.onAllNodesWithText("移除")[0].assertIsDisplayed()

        val syncBounds = syncBtn.getUnclippedBoundsInRoot()
        val disconnectBounds = disconnectBtn.getUnclippedBoundsInRoot()
        val removeBounds = removeBtn.getUnclippedBoundsInRoot()
        assertTrue("立即同步 should stay inside 390dp: $syncBounds", syncBounds.left >= 0.dp && syncBounds.right <= 390.dp)
        assertTrue("断开 should stay inside 390dp: $disconnectBounds", disconnectBounds.left >= syncBounds.right && disconnectBounds.right <= 390.dp)
        assertTrue("移除 should stay inside 390dp: $removeBounds", removeBounds.left >= disconnectBounds.right && removeBounds.right <= 390.dp)
    }

    @Test
    fun phoneCreatorUsesTwoColumnsForBiliAndThreeColumnsForDouyin() {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        awaitCondition { vm.channels is Load.Ready }

        // Bili creator -> 2 columns (item 0 & 1 on same row, item 2 on next row).
        compose.runMain {
            vm.openCreator(Mode.BILI, "u1", "极客实验室")
        }
        awaitCondition {
            val ui = vm.creator
            ui != null && vm.feeds[vm.feedKey(ui.source, ui.channel)]?.load is Load.Ready
        }
        val b0 = compose.onNodeWithText("B站作品 0").assertIsDisplayed().getUnclippedBoundsInRoot()
        val b1 = compose.onNodeWithText("B站作品 1").assertIsDisplayed().getUnclippedBoundsInRoot()
        val b2 = compose.onNodeWithText("B站作品 2").assertIsDisplayed().getUnclippedBoundsInRoot()
        assertTrue("Bili items 0 and 1 should sit on the same row: $b0 vs $b1", kotlin.math.abs((b0.top - b1.top).value) < 6f)
        assertTrue("Bili item 2 should wrap to row 2 (2-col grid): $b0 vs $b2", b2.top > b0.bottom)

        // Douyin creator -> 3 columns (items 0, 1, 2 on same row; item 3 on row 2).
        compose.runMain {
            vm.openCreator(Mode.DOUYIN, "u2", "短片创作者")
        }
        awaitCondition {
            val ui = vm.creator
            ui != null && vm.feeds[vm.feedKey(ui.source, ui.channel)]?.load is Load.Ready
        }
        val d0 = compose.onNodeWithText("抖音作品 0").assertIsDisplayed().getUnclippedBoundsInRoot()
        val d1 = compose.onNodeWithText("抖音作品 1").assertIsDisplayed().getUnclippedBoundsInRoot()
        val d2 = compose.onNodeWithText("抖音作品 2").assertIsDisplayed().getUnclippedBoundsInRoot()
        val d3 = compose.onNodeWithText("抖音作品 3").assertIsDisplayed().getUnclippedBoundsInRoot()
        assertTrue("Douyin items 0, 1, 2 should share row 1 (3-col grid): $d0 $d1 $d2",
            kotlin.math.abs((d0.top - d1.top).value) < 6f && kotlin.math.abs((d1.top - d2.top).value) < 6f)
        assertTrue("Douyin item 3 should wrap to row 2: $d0 vs $d3", d3.top > d0.bottom)
    }
}
