package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.TvDownload
import dev.margbug.mydouyin.tv.core.TvUpdate
import java.util.Locale
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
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
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [23, 26], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class UpdatePaneRobolectricTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val updatePayload = AtomicReference<TvUpdate>()
    private val downloadPayload = AtomicReference(TvDownload())
    private val holdUpdateLatch = AtomicReference<CountDownLatch?>(null)
    private val requestedDownloadAssets = java.util.concurrent.CopyOnWriteArrayList<String>()
    private val createdVms = mutableListOf<AppViewModel>()
    private val failUpdateCheck = java.util.concurrent.atomic.AtomicBoolean(false)

    private val notes031 = """
- 纯 Go `moejs` 插件运行时、「插件市场」按需扩展体系与「懂片帝」插件上线（感谢 @2269347446，#427；感谢 @123456816-spec，#403）：
  - **纯 Go TypeScript 插件引擎与按需安装**：在桌面端、无头伴侣与 Android TV 同步落地纯 Go `moejs` 插件运行时，顶栏/设置新增「插件市场」按需安装、隐藏与卸载第三方站点插件，未安装的插件不在本地运行，首批内置并上线「懂片帝」插件。
- 无头 Linux / Docker 独立客厅伴侣服务端与响应式 WebUI（感谢 @wmdny，#416）：
  - **零 GUI / 零 CGO 无头伴侣与多架构镜像**：新增 `mydouyin-companion` 静态二进制与 `linux/amd64` / `linux/arm64` Docker 镜像（内含 JRE 21 开箱支持 TVBox T3 Spider 引擎），`43220`/`43219` 端口承载与 Android TV 的端到端加密伴侣同步，`43221` 端口提供独立鉴权的零外部依赖暗色 WebUI 管理台，支持配对码、十平台扫码/导 Cookie、订阅源与配置集中管理。
- 同进程双屏独立副窗口与 CLI 唤醒（感谢 @cooece，#431）：
  - **单进程独立副窗口**：分屏栏新增「弹出独立窗口」按钮与 `Ctrl/Cmd+Shift+T` 快捷键，可将右侧视频或 `MyLive` 多路网格无损迁出为独立原生窗口拖至第二块显示器独立缩放与 `F11` 全屏，主窗口立即恢复 `100%` 宽度且不触发多进程 WebView 掉线；关闭副窗口平滑迁回主窗口不中断播放，并支持 `--new-window` / `--secondary [mode]` 单实例唤醒。
- MyBili App 个性化推荐流、卡片不感兴趣/拉黑与纯 Go DASH 批量下载（感谢 @nuomi092，#429 #428；感谢 @HMwancheng，#349）：
  - **首页「个性化 / 网页推荐」双源切换**：接入 B 站移动端 App 推荐接口并持久化推荐源偏好，上游异常自动回退网页推荐；
  - **推荐卡片负反馈与屏蔽管理**：推荐/热门卡片右上角新增 `⋯` 菜单，支持按标签/频道「不感兴趣」、屏蔽 UP 主（已登录联动 B 站官方黑名单）、一键撤销及顶栏「屏蔽管理」弹窗；
  - **零 FFmpeg 纯 Go DASH 音视频无损下载**：播放器底栏与选集抽屉支持单 P、多 P、UGC 合集及无 DRM 番剧正片（自动跳过预告）的勾选批量下载，自动封装标准 `.mp4` 并统一接入顶栏下载进度面板。
- 番茄小说 App 段评/章评/书评同步、双端排版适配与大书架云同步加固（感谢 @nuomi092，#430；感谢 @isKlutz，#433；感谢 @HMwancheng，#432；感谢 @zzx119935-bot，#442）：
  - **段评、章评与书评同步**：阅读器段尾新增段评计数气泡（排版面板可隐藏），顶栏与章末提供「段评 / 本章章评 / 书评」抽屉，书籍详情页新增「书评」弹窗与楼中楼回复翻页；
  - **手机与桌面阅读排版体验优化**：Android 手机端区分触屏字号范围与三档版心宽度并修复遮罩穿透；桌面端 `MyFanqie` 最小窗口宽度放宽至 `500 DIP`、最大版心拓宽至 `1800`，滚动模式章末再次下滚自动翻下一章；
  - **大书架云同步超时与本地时间戳修复**：桌面端云书架同步超时放宽至 `90s`（TV 端 `30s`），仅对缺字段书籍按需补拉 `simple/info` 且单批超时降级保留已获取书单不再清空书架；修复未滚动退出重开章节误覆盖 `LocalReadAt` 的边缘回归。
- 后台/最小化/托盘自动连播修复、短视频体验与播放韧性提升（感谢 @yjtm123，#439；感谢 @fz2027，#440；感谢 @yyyzzzttthhh，#436；感谢 @yefengff0016-dev，#426 #425；感谢 @shutiaoxxx，#424；感谢 @ROVER103，#437）：
  - **红果后台/最小化切集与抖音托盘连播修复**：升级底层 `mygo` 允许后台非静音流显式起播并实时刷新结束状态，扩展桌面后台跟随覆盖失焦/遮挡态并修复 Windows 分离音频休眠误倒回；
  - **浅色全屏去白角、清屏底部细进度条与长简介展开**：消除浅色主题全屏/网页全屏舞台四角圆角露白；短视频清屏态在控制栏淡出时显示 `2.5 DIP` 底边细进度条；抖音/TikTok/本地短视频超两行简介支持「展开 / 收起」可滚动阅读且滚轮不误切视频；
  - **MyTV 摸鱼源兼容、纯音频歌曲免误报与弱网 CDN 韧性**：MyTV 订阅拉取优先协商 `okhttp/3.15` UA 并支持回退；纯音频歌曲不再于 `20s` 后误弹无画面报错；修复弱网抖音 CENC 加密流预检固定超时，新增坏 CDN 重定向节点规避及 macOS 无后缀 VOD 回环代理支持。
    """.trimIndent()

    @Before
    fun setUp() {
        requestedDownloadAssets.clear()
        server = MockWebServer()
        updatePayload.set(
            TvUpdate(
                current = "0.3.0",
                latest = "0.3.1",
                newer = true,
                notes = notes031,
                asset = "mydouyin-tv-0.3.1-armeabi-v7a.apk",
            ),
        )
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                return when (request.requestUrl?.encodedPath) {
                    "/api/v1/update" -> {
                        if (failUpdateCheck.get()) {
                            return MockResponse().setResponseCode(502)
                                .setBody("""{"error":{"code":"upstream","message":"连不上更新服务器：SHA256SUMS：HTTP 502","action":"retry"}}""")
                        }
                        holdUpdateLatch.get()?.await(5, TimeUnit.SECONDS)
                        MockResponse().setResponseCode(200)
                            .setBody(CoreJson.encodeToString(TvUpdate.serializer(), updatePayload.get()))
                    }
                    "/api/v1/update/download" -> {
                        if (request.method == "POST") {
                            val body = request.body.readUtf8()
                            Regex(""""asset"\s*:\s*"([^"]+)"""").find(body)?.groupValues?.get(1)?.let {
                                requestedDownloadAssets.add(it)
                            }
                        }
                        MockResponse().setResponseCode(200)
                            .setBody(CoreJson.encodeToString(TvDownload.serializer(), downloadPayload.get()))
                    }
                    "/api/v1/auth/status" -> MockResponse().setResponseCode(200).setBody("""{"modes":{}}""")
                    else -> MockResponse().setResponseCode(200).setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        holdUpdateLatch.get()?.countDown()
        createdVms.forEach { vm ->
            runCatching { vm.playback.close() }
            runCatching { vm.client?.http?.connectionPool?.evictAll() }
        }
        createdVms.clear()
        server.shutdown()
    }

    private fun createReadyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        createdVms.add(vm)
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
        val setCore = AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }
        setCore.isAccessible = true
        setCore.invoke(vm, CoreUi.Ready)
        return vm
    }

    @Test
    fun installedArmSplitDrivesVersionAndUpdateRequest() {
        val vm = createReadyVm()
        val app = RuntimeEnvironment.getApplication()
        app.applicationInfo.nativeLibraryDir = "/data/app/pkg/lib/arm"
        assertTrue(appVersionLine(app).endsWith(" · armeabi-v7a"))
        composeRule.runOnIdle { vm.checkUpdate() }
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Found
        }
        assertEquals("armeabi-v7a", server.takeRequest(1, TimeUnit.SECONDS)?.requestUrl?.queryParameter("abis"))
    }

    @Test
    fun tvSettingsPaneRendersAndNavigatesUpdateCardWithReal031Notes() {
        Locale.setDefault(Locale.SIMPLIFIED_CHINESE)
        val latch = CountDownLatch(1)
        holdUpdateLatch.set(latch)
        val vm = createReadyVm()
        var viewport by mutableStateOf(DpSize(960.dp, 540.dp))

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(viewport)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.waitForIdle()

        composeRule.onNodeWithText("设置").performClick()
        composeRule.waitForIdle()

        repeat(8) {
            composeRule.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
            composeRule.waitForIdle()
        }

        latch.countDown()
        holdUpdateLatch.set(null)
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Found
        }
        composeRule.waitForIdle()

        composeRule.onAllNodes(hasScrollToIndexAction())[1].performScrollToNode(hasText("新版本 0.3.1（当前 0.3.0）"))
        composeRule.waitForIdle()
        composeRule.onNodeWithText("新版本 0.3.1（当前 0.3.0）").assertExists()
        composeRule.onNodeWithText("下载并安装").assertExists()
        repeat(14) {
            composeRule.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
            composeRule.waitForIdle()
        }

        composeRule.runOnIdle { vm.checkUpdate() }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Found
        }
        composeRule.waitForIdle()

        for (size in listOf(DpSize(640.dp, 360.dp), DpSize(1920.dp, 1080.dp), DpSize(960.dp, 540.dp))) {
            viewport = size
            composeRule.waitForIdle()
            repeat(3) {
                composeRule.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
                composeRule.waitForIdle()
            }
        }
        assertTrue(vm.update is UpdateUi.Found)
    }

    @Test
    fun touchSettingsPaneRendersAndDownloadsUpdate() {
        val prevLocale = Locale.getDefault()
        try {
            Locale.setDefault(Locale.FRANCE)
            downloadPayload.set(TvDownload("downloading", "mydouyin-tv-0.3.1-armeabi-v7a.apk", 4_194_304L, 28_311_552L))
            val vm = createReadyVm()
            composeRule.setContent {
                CompositionLocalProvider(LocalIsTv provides false) {
                    Box(Modifier.size(960.dp, 540.dp)) {
                        AppRoot(vm)
                    }
                }
            }
            composeRule.runOnIdle { vm.showPage(Page.SETTINGS) }
            composeRule.waitUntil(timeoutMillis = 60_000) {
                ShadowLooper.idleMainLooper()
                vm.update is UpdateUi.Found
            }
            composeRule.waitForIdle()
            composeRule.onAllNodes(hasScrollToNodeAction()).onLast()
                .performScrollToNode(hasText("新版本 0.3.1（当前 0.3.0）"))
            composeRule.waitForIdle()
            composeRule.onNodeWithText("新版本 0.3.1（当前 0.3.0）").assertExists()
            composeRule.onNodeWithText("下载并安装").performScrollTo().performClick()
            composeRule.waitUntil(timeoutMillis = 60_000) {
                ShadowLooper.idleMainLooper()
                vm.update is UpdateUi.Downloading
            }
            composeRule.waitForIdle()
            composeRule.onNodeWithText("取消下载").performScrollTo().performClick()
            composeRule.waitUntil(timeoutMillis = 60_000) {
                ShadowLooper.idleMainLooper()
                vm.update is UpdateUi.Found
            }
            assertTrue(vm.update is UpdateUi.Found)
        } finally {
            Locale.setDefault(prevLocale)
        }
    }

    @Test
    @Config(sdk = [26])
    fun xiaomiPermissionBlockOffersDirectInstallAndNeverDeadEnds() {
        val app = RuntimeEnvironment.getApplication()
        org.robolectric.Shadows.shadowOf(app.packageManager).setCanRequestPackageInstalls(false)
        val updateDir = java.io.File(app.cacheDir, "core/update/460").apply { mkdirs() }
        val apk = java.io.File(updateDir, "mydouyin-tv-0.3.1-armeabi-v7a.apk").apply {
            writeBytes(ByteArray(256) { 0x50 })
        }
        downloadPayload.set(TvDownload("ready", "mydouyin-tv-0.3.1-armeabi-v7a.apk", 256L, 256L, apk.absolutePath))

        val vm = createReadyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle { vm.showPage(Page.SETTINGS) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Found
        }
        composeRule.runOnIdle { vm.downloadUpdate() }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            (vm.update as? UpdateUi.Ready)?.needsPermission == true
        }
        composeRule.waitForIdle()

        // Scroll to the update card and confirm both permission setup and direct install are available.
        composeRule.onAllNodes(hasScrollToNodeAction())[1]
            .performScrollToNode(hasText("直接尝试安装"))
        composeRule.waitForIdle()
        composeRule.onNodeWithText("去允许安装").assertExists()
        composeRule.onNodeWithText("直接尝试安装").assertExists()
        composeRule.onNodeWithText("安装包路径：${apk.absolutePath}").assertExists()

        // Clicking "去允许安装" records permissionAttempted even if MIUI TV leaves canRequestPackageInstalls false.
        composeRule.onNodeWithText("去允许安装").performClick()
        composeRule.waitForIdle()
        assertTrue((vm.update as? UpdateUi.Ready)?.permissionAttempted == true)

        // Clicking "直接尝试安装" (or retrying installUpdate after attempting permission setup) proceeds to ApkInstall.start
        // instead of bouncing back to a silent permission block.
        composeRule.onNodeWithText("直接尝试安装").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Failed
        }
        // Dummy bytes fail archive parsing inside ApkInstall.start, proving installUpdate bypassed the false permission block.
        assertTrue("expected ApkInstall.start to run, got ${vm.update}", vm.update is UpdateUi.Failed)
    }

    /** #945: the check failed and succeeded by turns; the re-check before a download turned 发现新版本 into 检查失败. */
    @Test
    @Config(sdk = [23, 26])
    fun aFailedReCheckStillDownloadsTheReleaseAlreadyFound() {
        downloadPayload.set(TvDownload("downloading", "mydouyin-tv-0.3.1-armeabi-v7a.apk", 512L, 4096L))
        val vm = createReadyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle { vm.showPage(Page.SETTINGS) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            (vm.update as? UpdateUi.Found)?.update?.latest == "0.3.1"
        }

        failUpdateCheck.set(true)
        composeRule.runOnIdle { vm.downloadUpdate() }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            (vm.update as? UpdateUi.Downloading)?.done == 512L
        }
        assertEquals(listOf("mydouyin-tv-0.3.1-armeabi-v7a.apk"), requestedDownloadAssets.toList())
    }

    /**
     * #945: 检查更新 sits at the bottom of the phone's settings, the card it finds at the top. The row read
     * 发现新版本 while the notes and 下载并安装 stayed off screen, and tapping the row again only re-checked.
     */
    @Test
    @Config(sdk = [26], qualifiers = "w390dp-h844dp-port-xhdpi")
    fun phoneCheckFromTheBottomShowsTheReleaseThenDownloadsAndInstallsIt() {
        val app = RuntimeEnvironment.getApplication()
        org.robolectric.Shadows.shadowOf(app.packageManager).setCanRequestPackageInstalls(false)
        updatePayload.set(TvUpdate(current = "0.3.0", latest = "0.3.0", newer = false))
        val vm = createReadyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(390.dp, 844.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle { vm.showPage(Page.SETTINGS) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Latest
        }

        // The user scrolls down to 关于与诊断 and taps 检查更新 once a release is out.
        updatePayload.set(
            TvUpdate(current = "0.3.0", latest = "0.3.1", newer = true, notes = notes031, asset = "mydouyin-tv-0.3.1-armeabi-v7a.apk"),
        )
        composeRule.onAllNodes(hasScrollToNodeAction()).onLast().performScrollToNode(hasText("检查更新"))
        composeRule.onNodeWithText("检查更新").assertIsDisplayed().performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Found
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("新版本 0.3.1（当前 0.3.0）").assertIsDisplayed()
        composeRule.onNodeWithText("纯 Go", substring = true).assertIsDisplayed()
        composeRule.onNodeWithText("下载并安装").assertIsDisplayed()

        downloadPayload.set(TvDownload("downloading", "mydouyin-tv-0.3.1-armeabi-v7a.apk", 4_194_304L, 28_311_552L))
        composeRule.onNodeWithText("下载并安装").performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Downloading && (vm.update as UpdateUi.Downloading).total > 0
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("14% ·", substring = true).assertIsDisplayed()
        composeRule.onNodeWithText("取消下载").assertIsDisplayed()

        val apk = java.io.File(app.cacheDir, "core/update/945/mydouyin-tv-0.3.1-armeabi-v7a.apk").apply {
            parentFile!!.mkdirs()
            writeBytes(ByteArray(256) { 0x50 })
        }
        downloadPayload.set(TvDownload("ready", "mydouyin-tv-0.3.1-armeabi-v7a.apk", 28_311_552L, 28_311_552L, apk.absolutePath))
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper(500, TimeUnit.MILLISECONDS)
            vm.update is UpdateUi.Ready
        }
        composeRule.waitForIdle()
        // The download hands straight to the installer, which first asks for Android 8's install permission.
        assertTrue((vm.update as UpdateUi.Ready).needsPermission)
        composeRule.onNodeWithText("去允许安装").assertIsDisplayed()
        composeRule.onNodeWithText("直接尝试安装").assertIsDisplayed()
    }

    @Test
    @Config(sdk = [26])
    fun downloadUpdateReChecksAndJumpsDirectlyToLatestVersion() {
        updatePayload.set(
            TvUpdate(
                current = "0.3.10",
                latest = "0.3.11",
                newer = true,
                notes = "- 0.3.11",
                asset = "mydouyin-tv-0.3.11-armeabi-v7a.apk",
            ),
        )
        downloadPayload.set(TvDownload("downloading", "mydouyin-tv-0.3.12-armeabi-v7a.apk", 1024L, 4096L))
        val vm = createReadyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle { vm.showPage(Page.SETTINGS) }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            (vm.update as? UpdateUi.Found)?.update?.latest == "0.3.11"
        }

        // Server advances to 0.3.12 while UI still displays 0.3.11.
        updatePayload.set(
            TvUpdate(
                current = "0.3.10",
                latest = "0.3.12",
                newer = true,
                notes = "- 0.3.12",
                asset = "mydouyin-tv-0.3.12-armeabi-v7a.apk",
            ),
        )
        composeRule.waitForIdle()
        composeRule.onAllNodes(hasScrollToNodeAction()).onLast()
            .performScrollToNode(hasText("新版本 0.3.11（当前 0.3.10）"))
        composeRule.waitForIdle()
        composeRule.onNodeWithText("下载并安装").performScrollTo().performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            (vm.update as? UpdateUi.Downloading)?.let { it.update.latest == "0.3.12" && it.done == 1024L } == true
        }
        assertTrue("expected direct download of 0.3.12, got $requestedDownloadAssets", requestedDownloadAssets == listOf("mydouyin-tv-0.3.12-armeabi-v7a.apk"))

        // Clicking "检查更新" while a version is already found should re-check instead of being ignored.
        composeRule.runOnIdle { vm.cancelUpdate() }
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            vm.update is UpdateUi.Found
        }
        updatePayload.set(
            TvUpdate(
                current = "0.3.10",
                latest = "0.3.13",
                newer = true,
                notes = "- 0.3.13",
                asset = "mydouyin-tv-0.3.13-armeabi-v7a.apk",
            ),
        )
        composeRule.waitForIdle()
        composeRule.onAllNodes(hasScrollToNodeAction()).onLast()
            .performScrollToNode(hasText("检查更新"))
        composeRule.waitForIdle()
        composeRule.onNodeWithText("检查更新").performScrollTo().performClick()
        composeRule.waitUntil(timeoutMillis = 60_000) {
            ShadowLooper.idleMainLooper()
            (vm.update as? UpdateUi.Found)?.update?.latest == "0.3.13"
        }
    }
}
