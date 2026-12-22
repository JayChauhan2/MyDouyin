package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTextInput
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.ui.phone.formatCacheSize
import dev.margbug.mydouyin.tv.ui.phone.proxyUrlError
import java.io.File
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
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

/** Phone 设置: every multi-choice row opens an option sheet, subpages push and pop, and the image cache clears. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneSettingsPickersTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer

    @Before
    fun setUp() {
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = when (request.requestUrl?.encodedPath) {
                    // The core saves and echoes the settings it was sent.
                    "/api/v1/settings" -> if (request.method == "PUT") request.body.readUtf8() else "{}"
                    "/api/v1/health" -> """{"ok":true,"version":"9.9.9"}"""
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

    /** Scrolls [text] into the list and runs its click action (a row at the very bottom edge can sit under the dock). */
    private fun tapRow(text: String) {
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(text))
        compose.onNodeWithText(text).performSemanticsAction(SemanticsActions.OnClick)
        compose.idleMain()
    }

    /** Taps [row], checks the sheet lists every [options] label, picks [pick] and waits for [applied]. */
    private fun pickOption(row: String, options: List<String>, pick: String, applied: () -> Boolean) {
        tapRow(row)
        options.forEach { assertTrue("$row lists $it", exists(it)) }
        compose.onNodeWithText(pick, useUnmergedTree = true).performClick()
        awaitCondition(applied)
        // The sheet closes after picking.
        awaitCondition { !exists(options.first { it != pick && !mainShows(it) }) }
    }

    private fun mainShows(text: String) = text == "1.0x" || text == "自动"

    private fun exists(text: String) = compose.onAllNodes(hasText(text), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    @Test
    fun everyMultiChoiceRowOpensAnOptionSheet() {
        val vm = openSettings()

        pickOption("默认启动平台", listOf("纯原生硬解 · 双语字幕与章节", "App / 网页双推荐 · 分段弹幕"), "纯原生硬解 · 双语字幕与章节") {
            vm.settings.defaultMode == Mode.YOUTUBE
        }
        pickOption("屏幕方向", listOf("跟随系统自动旋转", "浏览时保持竖屏", "浏览时保持横屏，适合平板与支架"), "浏览时保持横屏，适合平板与支架") {
            vm.touchOrientation == TouchScreenOrientation.LANDSCAPE
        }
        pickOption("短视频画面缩放", VideoScaleMode.entries.map { it.label }, VideoScaleMode.CROP_ZOOM.label) {
            vm.settings.shortVideoScale == VideoScaleMode.CROP_ZOOM
        }
        pickOption("默认播放倍速", listOf("0.5x", "0.75x", "1.25x", "1.5x", "2.0x"), "1.5x") { vm.settings.defaultSpeed == 1.5f }

        tapRow("平台账号与代理")
        compose.onNodeWithText("海外代理（YouTube / TikTok）").assertExists()

        pickOption("短视频偏好分辨率", listOf("4K", "2K", "1080P", "720P", "540P"), "1080P") { vm.settings.preferredQuality == "1080P" }
        pickOption("TikTok 地区", listOf("US · 美国", "JP · 日本", "GB · 英国", "SG · 新加坡", "TW · 中国台湾", "KR · 韩国", "DE · 德国"), "JP · 日本") {
            vm.settings.tiktokRegion == "JP"
        }
        pickOption("红果偏好分辨率", listOf("1080p", "720p", "540p", "480p", "360p"), "720p") { vm.settings.hongguoResolution == 720 }
        pickOption("B 站默认最高音质", listOf("最高（含杜比）", "无损（跳过杜比）", "高音质 192K", "标准 132K", "流畅 64K"), "无损（跳过杜比）") {
            vm.settings.biliAudioQuality == "flac"
        }
    }

    /** #835: Douyin's default video and live quality, named as the player's 画质 menu names them. */
    @Test
    fun douyinVideoAndLiveQualityPickersOfferTheDesktopsChoices() {
        val vm = openSettings()
        tapRow("平台账号与代理")
        pickOption("短视频偏好分辨率", listOf("4K", "最高画质", "2K", "1080P", "720P", "540P"), "最高画质") {
            vm.settings.preferredQuality == "最高画质"
        }
        pickOption("抖音直播清晰度", listOf("原画", "蓝光", "超清", "高清", "标清", "流畅"), "蓝光") {
            vm.settings.douyinLiveQuality == "蓝光"
        }
        assertTrue(exists("最高画质") && exists("蓝光"))
    }

    @Test
    fun subpagesPushAndPopAndEditTheirSettings() {
        val vm = openSettings()
        tapRow("弹幕与双语字幕")
        compose.onNodeWithText("实时预览", substring = true).assertExists()

        pickOption("显示区域", listOf("顶部 25%", "顶部 50%", "顶部 75%", "全屏"), "顶部 75%") { vm.settings.danmakuArea == 0.75f }

        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("弹幕屏蔽词"))
        compose.onNode(hasSetTextAction()).performTextInput("剧透")
        compose.onNodeWithText("添加").performSemanticsAction(SemanticsActions.OnClick)
        awaitCondition { vm.settings.danmakuBlock == listOf("剧透") }
        compose.onNodeWithContentDescription("移除屏蔽词 剧透").performSemanticsAction(SemanticsActions.OnClick)
        awaitCondition { vm.settings.danmakuBlock.isEmpty() }

        // Back pops to the main list where it was, not out of 设置.
        compose.runMain { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithText("弹幕与双语字幕").assertExists()
        compose.onNodeWithText("开启弹幕").assertDoesNotExist()
        assertEquals(Page.SETTINGS, vm.page)

        tapRow("平台显隐与分组")
        compose.onNodeWithText("后续新增平台默认隐藏").assertExists()
        tapRow("有声书与播客 · 后台常驻续播")
        awaitCondition { Mode.XIMALAYA in vm.hiddenModes }
        compose.onNodeWithContentDescription("返回").performClick()
        compose.onNodeWithText("平台显隐与分组").assertExists()
        compose.onNodeWithText("后续新增平台默认隐藏").assertDoesNotExist()
    }

    @Test
    fun clearImageCacheShowsTheRealSizeAndEmptiesIt() {
        val dir = File(compose.activity.cacheDir, "covers-v2").apply { mkdirs() }
        File(dir, "a.bin").writeBytes(ByteArray(3 * 1024 * 1024))
        val vm = openSettings()
        val list = compose.onNode(hasScrollToIndexAction())
        list.performScrollToNode(hasText("清理图片缓存"))
        awaitCondition { exists("3.0 MB") }

        tapRow("清理图片缓存")
        awaitCondition { exists("0 KB") && vm.toast?.message == "已清理图片缓存" }
        assertFalse(File(dir, "a.bin").exists())

        // The health probe fills the core bridge row.
        list.performScrollToNode(hasText("内核桥接状态"))
        awaitCondition { exists("正常") }
    }

    @Test
    fun proxyAndCacheFormatting() {
        assertNull(proxyUrlError(""))
        assertNull(proxyUrlError("http://127.0.0.1:7890"))
        assertNull(proxyUrlError("socks5://192.168.1.2:1080"))
        assertNull(proxyUrlError("https://proxy.example.com"))
        assertNotNull(proxyUrlError("127.0.0.1:7890"))
        assertNotNull(proxyUrlError("ftp://127.0.0.1:21"))
        assertNotNull(proxyUrlError("http://:7890"))
        assertNotNull(proxyUrlError("http://127.0.0.1:99999"))
        assertEquals("0 KB", formatCacheSize(0))
        assertEquals("1 KB", formatCacheSize(10))
        assertEquals("512 KB", formatCacheSize(512 * 1024))
        assertEquals("3.0 MB", formatCacheSize(3L * 1024 * 1024))
    }

    private fun openSettings(): AppViewModel {
        val vm = createReadyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain { vm.showPage(Page.SETTINGS) }
        compose.idleMain()
        assertTrue(exists("外观与体验"))
        return vm
    }

    private fun awaitCondition(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun createReadyVm(): AppViewModel {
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
        return vm
    }
}
