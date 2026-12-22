package dev.margbug.mydouyin.tv.player

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.DeviceStatus
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.designsystem.overVideoSheetColor
import dev.margbug.mydouyin.tv.ui.phone.episodeGridSpec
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

/** #882: 红果's player held landscape on a phone. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w915dp-h412dp-land-xhdpi")
class HongguoLandscape882Test {
    @get:Rule val compose = createComposeRule()

    private lateinit var server: MockWebServer
    private val vms = mutableListOf<AppViewModel>()

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = MockResponse().addHeader("Connection", "close").setBody("{}")
        }
        server.start()
    }

    @After fun tearDown() {
        vms.forEach { runCatching { it.playback.close() } }
        server.shutdown()
    }

    @Test fun statusTextShowsTheClockAndBattery() {
        assertEquals("21:05 · 电量 85%", playerStatusText(DeviceStatus("21:05", 85, charging = false)))
        assertEquals("21:05 · 充电中 85%", playerStatusText(DeviceStatus("21:05", 85, charging = true)))
        assertEquals("21:05", playerStatusText(DeviceStatus("21:05", -1, charging = false)))
    }

    @Test fun landscapeEpisodeGridPacksMoreSmallerButtons() {
        val portrait = episodeGridSpec(landscape = false)
        val landscape = episodeGridSpec(landscape = true)
        assertTrue(landscape.columns > portrait.columns)
        assertTrue(landscape.fontSp < portrait.fontSp)
    }

    @Test fun playerSheetsAreTranslucent() {
        var alpha = 1f
        compose.setContent { alpha = overVideoSheetColor().alpha }
        compose.runOnIdle { assertTrue("alpha=$alpha", alpha in 0.8f..0.95f) }
    }

    @Test fun landscapeTapTogglesTheControlsWithClockAndCleanScreenNeedsNoExitButton() {
        val vm = readyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            val hg = hongguo()
            vm.playback.applyOpenedState(hg, PlayRequest(Mode.HONGGUO, hg.id), origin = MediaCard(Mode.HONGGUO, hg.id, isVertical = true))
        }
        compose.waitForIdle()
        val rootHeight = compose.onRoot().getBoundsInRoot().bottom

        // The controls carry the clock and battery, and light 返回 / 竖屏 chips.
        compose.onNodeWithTag(PLAYER_STATUS_TAG).assertExists()
        compose.onNodeWithText("‹ 返回").assertExists()
        compose.onNodeWithText("竖屏").assertExists()
        // The episode sits with the title at the bottom, not over the top of the picture.
        val tag = compose.onNodeWithText("第 1 / 2 集").assertExists()
        assertTrue("episode tag at the bottom", tag.getBoundsInRoot().top > rootHeight / 2)

        // A tap (双击暂停, the default) hides the controls and the clock; the next brings them back.
        tapPicture()
        compose.onNodeWithTag(PLAYER_STATUS_TAG).assertDoesNotExist()
        compose.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        tapPicture()
        compose.onNodeWithTag(PLAYER_STATUS_TAG).assertExists()
        compose.onNodeWithContentDescription("播放进度").assertExists()

        // Clean screen keeps the whole picture: no 退出清屏 button; a tap leaves it.
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.onNodeWithText("清屏").performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        compose.onNodeWithText("退出清屏").assertDoesNotExist()
        tapPicture()
        compose.onNodeWithContentDescription("播放进度").assertExists()

        // The bottom episode tag opens 选集, whose landscape buttons stay small.
        compose.onNodeWithText("第 1 / 2 集").performClick()
        compose.waitForIdle()
        val cell = compose.onNodeWithContentDescription("第1集").assertExists().getBoundsInRoot()
        assertTrue("episode button ${cell.right - cell.left} wide", cell.right - cell.left < 72.dp)
    }

    @Test fun landscapeMoreSheetKeepsItsActionsOnOneRowAndQualityAndSpeedOnScreen() {
        val vm = readyVm()
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            val hg = hongguo().copy(
                cover = "http://127.0.0.1/hg-1.jpg",
                qualities = listOf(QualityOption("720p", "高清", active = true), QualityOption("1080p", "超清")),
            )
            vm.playback.applyOpenedState(hg, PlayRequest(Mode.HONGGUO, hg.id), origin = MediaCard(Mode.HONGGUO, hg.id, isVertical = true))
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.waitForIdle()
        val rootBottom = compose.onRoot().getBoundsInRoot().bottom

        // 分享 · 离线下载 · 下载封面 · 清屏 · 定时关闭 share one row instead of wrapping onto a second.
        val tops = listOf("分享", "离线下载", "下载封面", "清屏", "定时关闭").map { compose.onNodeWithText(it).getBoundsInRoot().top }
        assertTrue("actions on one row: $tops", tops.all { it == tops.first() })
        // 画质 and 倍速 sit fully on screen.
        for (chip in listOf("超清", "1.0×", "3.0×")) {
            val bottom = compose.onNodeWithText(chip).getBoundsInRoot().bottom
            assertTrue("$chip ends at $bottom, past $rootBottom", bottom <= rootBottom)
        }
        // Whatever does not fit scrolls into view instead of being cut off.
        compose.onNodeWithText(VideoScaleMode.entries.last().label).performScrollTo().assertIsDisplayed()
    }

    @Test fun landscapeSwipeDownFromTheTopEdgeKeepsTheEpisodeWhileTheStageStillSteps() {
        val vm = readyVm()
        val cards = List(3) { MediaCard(Mode.DOUYIN, "v$it", "视频 $it", isVertical = true) }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            vm.openCard(cards[1], cards, "douyin/recommend")
            val s = PlaySession("s-v1", Mode.DOUYIN, "v1", isVertical = true, streamUrl = "http://127.0.0.1/v1.mp4", durationSec = 60)
            vm.playback.applyOpenedState(s, PlayRequest(Mode.DOUYIN, "v1"), origin = cards[1])
        }
        compose.waitForIdle()
        assertEquals(1, vm.playbackQueue?.index)

        // Pulling the notification shade down starts on the top edge: the feed stays put.
        compose.onRoot().performTouchInput { swipe(Offset(centerX, 8.dp.toPx()), Offset(centerX, height * 0.7f), durationMillis = 200) }
        compose.waitForIdle()
        assertEquals("a swipe from the top band keeps the page", 1, vm.playbackQueue?.index)

        compose.onRoot().performTouchInput { swipe(Offset(centerX, height * 0.3f), Offset(centerX, height * 0.8f), durationMillis = 200) }
        compose.waitForIdle()
        assertEquals("a swipe down on the stage goes back one", 0, vm.playbackQueue?.index)
    }

    private fun tapPicture() {
        compose.onRoot().performTouchInput { click(Offset(width * 0.4f, height * 0.3f)) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
    }

    private fun hongguo() = PlaySession(
        sessionId = "s-hg", source = Mode.HONGGUO, id = "hg-1", title = "红果短剧测试", author = "红果剧场",
        streamUrl = "http://127.0.0.1/hg-1.m3u8", isVertical = true, durationSec = 300, resumePositionSec = 30,
        episodes = listOf(Episode(index = 0, id = "ep-1", title = "第1集"), Episode(index = 1, id = "ep-2", title = "第2集")),
        currentEpisodeIndex = 0,
        actions = PlayActions(canCollect = true),
    )

    private fun readyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vms += vm
        return vm
    }
}
