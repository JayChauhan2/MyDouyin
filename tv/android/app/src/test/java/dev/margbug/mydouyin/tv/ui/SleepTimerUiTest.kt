package dev.margbug.mydouyin.tv.ui

import android.app.TimePickerDialog
import android.content.DialogInterface
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.Calendar
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.launch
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
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowDialog
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class SleepTimerUiTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val playRequests = AtomicInteger(0)

    @Before
    fun setUp() {
        playRequests.set(0)
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (request.requestUrl?.encodedPath == "/api/v1/play") {
                    playRequests.incrementAndGet()
                }
                return when (request.requestUrl?.encodedPath) {
                    "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":{}}""")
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

    private fun createReadyVm(sleepScope: TestScope): AppViewModel {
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
        val setCore = AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }
        setCore.isAccessible = true
        setCore.invoke(vm, CoreUi.Ready)
        return vm
    }

    private fun hongguoSession(): PlaySession = PlaySession(
        sessionId = "hg-ep1",
        source = Mode.HONGGUO,
        id = "7701",
        title = "好一个乖乖女",
        streamUrl = "http://127.0.0.1/ep1.m3u8",
        episodes = listOf(
            Episode(index = 0, id = "ep-1", title = "第1集"),
            Episode(index = 1, id = "ep-2", title = "第2集"),
        ),
        currentEpisodeIndex = 0,
        actions = PlayActions(canCollect = true),
    )

    private fun vodSession(): PlaySession = PlaySession(
        sessionId = "vod-1",
        source = Mode.TVBOX,
        id = "movie-1",
        title = "测试剧集",
        streamUrl = "http://127.0.0.1/vod.m3u8",
        episodes = listOf(
            Episode(index = 0, id = "v-1", title = "第1集"),
            Episode(index = 1, id = "v-2", title = "第2集"),
        ),
        currentEpisodeIndex = 0,
    )

    @Test
    fun phoneCancelStopsExitAndTheNextCountdownClosesPlayback() {
        val scope = TestScope(StandardTestDispatcher())
        val vm = createReadyVm(scope)
        val exits = mutableListOf<AppViewModel.ExitReason>()
        scope.backgroundScope.launch { vm.exitRequests.collect { exits.add(it) } }
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) }
        }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(vodSession(), PlayRequest(Mode.TVBOX, "movie-1"), startAtSec = 0)
            vm.openSleepTimerModal()
        }
        composeRule.onNodeWithText("到点自动退出应用 · 关").performScrollTo().performClick()
        composeRule.onNodeWithText("15 分钟").performClick()
        fun advance(ms: Long) = composeRule.runOnIdle {
            scope.testScheduler.advanceTimeBy(ms)
            scope.testScheduler.runCurrent()
        }
        advance(900_000)
        assertFalse(vm.playback.isPlaying)
        composeRule.onNodeWithText("将在 15 秒后自动退出应用").assertExists()
        composeRule.onNodeWithText("立即退出").assertExists()
        advance(14_000)
        composeRule.onNodeWithText("将在 1 秒后自动退出应用").assertExists()
        composeRule.onNodeWithText("取消本次退出").performClick()
        advance(2000)
        assertTrue(exits.isEmpty())
        assertEquals(SleepTimerState.Off, vm.sleepTimer.state)
        assertEquals("vod-1", vm.playback.session?.sessionId)
        composeRule.runOnIdle { vm.selectSleepTimer(SleepTimerPreset.MIN_15) }
        advance(914_999)
        assertTrue(exits.isEmpty())
        advance(1)
        assertEquals(listOf(AppViewModel.ExitReason.SLEEP), exits)
        assertNull(vm.playback.session)
    }

    @Test
    fun tvDailySettingsSurviveRestartAndCancelOnlySkipsToday() {
        val scope = TestScope(StandardTestDispatcher())
        val vm = createReadyVm(scope)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) }
        }
        composeRule.runOnIdle { vm.openSleepTimerModal() }
        composeRule.onNodeWithText("到点自动退出应用 · 关").performClick()
        composeRule.onNodeWithText("每日固定时间 · 关").performClick()
        composeRule.onNodeWithText("00:30").performClick()
        composeRule.runOnIdle {
            val picker = ShadowDialog.getLatestDialog() as TimePickerDialog
            picker.updateTime(0, 31)
            picker.getButton(DialogInterface.BUTTON_POSITIVE).performClick()
        }
        composeRule.onNodeWithText("00:31").assertExists()

        val now = Calendar.getInstance().apply {
            clear()
            set(2026, Calendar.DECEMBER, 16, 0, 30, 59)
        }
        fun reopen() = AppViewModel(
            app = RuntimeEnvironment.getApplication(), sleepScope = scope,
            sleepClockMs = { scope.testScheduler.currentTime }, localTime = { now },
        ).also { it.onStart() }
        composeRule.runOnIdle {
            val restored = reopen()
            assertEquals(SleepSettings(autoExit = true, daily = true, minuteOfDay = 31), restored.sleepSettings)
            scope.testScheduler.runCurrent()
            assertEquals(SleepTimerState.Off, restored.sleepTimer.state)
            now.add(Calendar.SECOND, 1)
            scope.testScheduler.advanceTimeBy(1000)
            scope.testScheduler.runCurrent()
            assertEquals(SleepTimerState.Exiting(15), restored.sleepTimer.state)
            restored.onKey(KeyInput(RemoteKey.BACK))
            restored.onStop()
            val next = reopen()
            scope.testScheduler.runCurrent()
            assertEquals(SleepTimerState.Off, next.sleepTimer.state)
            now.add(Calendar.DAY_OF_MONTH, 1)
            scope.testScheduler.advanceTimeBy(60_000)
            scope.testScheduler.runCurrent()
            assertEquals(SleepTimerState.Exiting(15), next.sleepTimer.state)
        }
    }

    @Test
    fun tabletSettingsCanConfigureObserveAndCancelSleepTimer() {
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = createReadyVm(sleepScope)
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle { vm.showPage(Page.SETTINGS) }
        composeRule.waitForIdle()
        composeRule.onAllNodes(hasScrollToIndexAction()).onLast().performScrollToNode(hasText("定时关闭"))

        composeRule.onNodeWithText("定时关闭").assertExists()
        composeRule.onNodeWithText("已关闭").assertExists()
        composeRule.onNodeWithText("定时关闭").performClick()
        composeRule.waitForIdle()

        assertEquals(ModalKind.SLEEP_TIMER, (vm.remote as? RemoteState.Modal)?.kind)
        composeRule.onNodeWithText("30 分钟").performClick()
        composeRule.runOnIdle { sleepScope.testScheduler.runCurrent() }
        composeRule.waitForIdle()

        assertEquals(SleepTimerPreset.MIN_30, vm.sleepTimer.state.activePreset)
        composeRule.onNodeWithText("剩余 30:00").assertExists()

        composeRule.runOnIdle {
            sleepScope.testScheduler.advanceTimeBy(65_000L)
            sleepScope.testScheduler.runCurrent()
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("剩余 28:55").assertExists()

        composeRule.onNodeWithText("定时关闭").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("关闭").performClick()
        composeRule.runOnIdle { sleepScope.testScheduler.runCurrent() }
        composeRule.waitForIdle()

        assertEquals(SleepTimerState.Off, vm.sleepTimer.state)
        composeRule.onNodeWithText("已关闭").assertExists()
    }

    @Test
    fun tabletHongguoShortDramaEndOfEpisodePausesWithoutAdvancingAndShowsOverlay() {
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = createReadyVm(sleepScope)
        val session = hongguoSession()
        val card = MediaCard(source = Mode.HONGGUO, id = "7701", title = "好一个乖乖女", isVertical = true)

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(800.dp, 1280.dp)) {
                    AppRoot(vm)
                }
            }
        }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(session, PlayRequest(Mode.HONGGUO, "7701"), startAtSec = 0, origin = card)
        }
        composeRule.waitForIdle()

        // The share / more sheet carries the sleep timer.
        composeRule.onNodeWithContentDescription("分享和更多").performClick()
        composeRule.onNodeWithText("定时关闭").performClick()
        composeRule.waitForIdle()
        assertEquals(ModalKind.SLEEP_TIMER, (vm.remote as? RemoteState.Modal)?.kind)

        composeRule.onNodeWithText("播完本集").performClick()
        composeRule.waitForIdle()
        assertEquals(SleepTimerState.EndOfEpisode, vm.sleepTimer.state)
        composeRule.onNodeWithContentDescription("分享和更多").performClick()
        composeRule.onNodeWithText("定时 · 播完本集").assertExists()
        composeRule.runOnIdle { vm.intent(UiIntent.PickedFromList) }
        composeRule.waitForIdle()

        // Episode ends: sleep timer intercepts auto-next (zero /api/v1/play calls for ep2) and pauses.
        val beforeCalls = playRequests.get()
        composeRule.runOnIdle { vm.onPlaybackEnded() }
        composeRule.waitForIdle()

        assertEquals("must not auto-advance to next episode", beforeCalls, playRequests.get())
        assertEquals(0, vm.playback.session?.currentEpisodeIndex)
        assertFalse(vm.playback.isPlaying)
        assertEquals(SleepTimerState.Expired, vm.sleepTimer.state)
        assertFalse(vm.sleepTimer.state.isActive)
        assertFalse(shouldKeepScreenOn(vm.sleepTimer.state))

        composeRule.onNodeWithText("定时关闭时间已到，已暂停播放").assertExists()
        composeRule.onNodeWithText("继续观看").assertExists()
        composeRule.onNodeWithText("退出应用").assertExists()

        // Continue watching dismisses the dark overlay and restores keep-screen-on.
        composeRule.onNodeWithText("继续观看").performClick()
        composeRule.waitForIdle()
        assertEquals(SleepTimerState.Off, vm.sleepTimer.state)
        assertTrue(shouldKeepScreenOn(vm.sleepTimer.state))
        composeRule.onNodeWithText("定时关闭时间已到，已暂停播放").assertDoesNotExist()
    }

    @Test
    fun tabletVodCountdownExpirationPausesBlocksAutoNextAndSupportsExitAction() {
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = createReadyVm(sleepScope)
        val session = vodSession()
        var exited = false

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(960.dp, 600.dp)) {
                    AppRoot(vm, onExit = {
                        exited = true
                        vm.exitForSleep()
                    })
                }
            }
        }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session, PlayRequest(Mode.TVBOX, "movie-1"), startAtSec = 0)
        }
        composeRule.waitForIdle()

        // The phone long player keeps the sleep timer in its ⋯ sheet.
        composeRule.onNodeWithContentDescription("更多").performClick()
        composeRule.waitForIdle()

        composeRule.onNodeWithText("15 分钟").performScrollTo().performClick()
        composeRule.runOnIdle { sleepScope.testScheduler.runCurrent() }
        composeRule.waitForIdle()
        assertEquals(SleepTimerPreset.MIN_15, vm.sleepTimer.state.activePreset)
        composeRule.onNodeWithText("定时 · 15:00").assertExists()

        // Advance virtual clock 15 minutes -> expires cleanly and blocks subsequent episode end auto-next.
        val beforeCalls = playRequests.get()
        composeRule.runOnIdle {
            sleepScope.testScheduler.advanceTimeBy(15 * 60_000L)
            sleepScope.testScheduler.runCurrent()
            vm.onPlaybackEnded()
        }
        composeRule.waitForIdle()

        assertEquals("expired state must block auto-next", beforeCalls, playRequests.get())
        assertEquals(SleepTimerState.Expired, vm.sleepTimer.state)
        assertFalse(vm.playback.isPlaying)
        assertFalse(shouldKeepScreenOn(vm.sleepTimer.state))
        composeRule.onNodeWithText("定时关闭时间已到，已暂停播放").assertExists()

        composeRule.onNodeWithText("退出应用").performClick()
        composeRule.waitForIdle()
        assertTrue(exited)
        assertNull(vm.playback.session)
        assertEquals(SleepTimerState.Off, vm.sleepTimer.state)
    }

    @Test
    fun tvSettingsAndPlayersExposeSleepTimerAndBackDismissesExpiredOverlay() {
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = createReadyVm(sleepScope)
        val hgSession = hongguoSession()
        val vod = vodSession()

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    AppRoot(vm)
                }
            }
        }

        // 1. TV Settings entry point.
        composeRule.runOnIdle { vm.showPage(Page.SETTINGS) }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("定时关闭").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("45 分钟").performClick()
        composeRule.runOnIdle { sleepScope.testScheduler.runCurrent() }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("剩余 45:00").assertExists()

        // 2. TV ShortFeed ActionDock entry point.
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(hgSession, PlayRequest(Mode.HONGGUO, "7701"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.LEFT))
        }
        composeRule.waitForIdle()
        assertEquals(ShortPhase.ACTION_DOCK, (vm.remote as? RemoteState.ShortFeed)?.phase)
        composeRule.onNode(hasText("定时 · 45:00") and hasClickAction()).performClick()
        composeRule.waitForIdle()
        assertEquals(ModalKind.SLEEP_TIMER, (vm.remote as? RemoteState.Modal)?.kind)
        composeRule.onNodeWithText("播完本集").performClick()
        composeRule.waitForIdle()
        assertEquals(SleepTimerState.EndOfEpisode, vm.sleepTimer.state)
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as? RemoteState.ShortFeed)?.phase)

        // Expire via episode end; TV BACK key dismisses overlay without leaving player.
        composeRule.runOnIdle { vm.onPlaybackEnded() }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("定时关闭时间已到，已暂停播放").assertExists()
        composeRule.runOnIdle { vm.onKey(KeyInput(RemoteKey.BACK)) }
        composeRule.waitForIdle()
        assertEquals(SleepTimerState.Off, vm.sleepTimer.state)
        assertTrue(vm.remote is RemoteState.ShortFeed)

        // 3. TV LongPlayer BottomDrawer entry point.
        composeRule.runOnIdle {
            vm.intent(UiIntent.ClosePlayer)
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(vod, PlayRequest(Mode.TVBOX, "movie-1"), startAtSec = 0)
            vm.onKey(KeyInput(RemoteKey.MENU))
        }
        composeRule.waitForIdle()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as? RemoteState.LongPlayer)?.phase)
        composeRule.onNodeWithText("定时").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("60 分钟").performClick()
        composeRule.runOnIdle { sleepScope.testScheduler.runCurrent() }
        composeRule.waitForIdle()
        assertEquals(SleepTimerPreset.MIN_60, vm.sleepTimer.state.activePreset)
        assertEquals(LongPhase.Playing, (vm.remote as? RemoteState.LongPlayer)?.phase)
    }
}
