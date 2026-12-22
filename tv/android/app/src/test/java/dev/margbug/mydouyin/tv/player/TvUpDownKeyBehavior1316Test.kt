package dev.margbug.mydouyin.tv.player

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.LongPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.TvUpDownKeyBehavior
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.remote.loadTvUpDownKeyBehavior
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.SettingsPane
import dev.margbug.mydouyin.tv.ui.runMain
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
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
import org.robolectric.shadows.ShadowLooper

/** Verifies #1316 configurable TV D-pad Up/Down behavior and control-bar episode buttons. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class TvUpDownKeyBehavior1316Test {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val recordedPlayRequests = CopyOnWriteArrayList<PlayRequest>()
    private val createdVms = mutableListOf<AppViewModel>()

    private val episodes = listOf(
        Episode(index = 0, id = "ep-1", title = "第1集"),
        Episode(index = 1, id = "ep-2", title = "第2集"),
        Episode(index = 2, id = "ep-3", title = "第3集"),
    )

    @Before
    fun setUp() {
        recordedPlayRequests.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (request.requestUrl?.encodedPath == "/api/v1/play") {
                    val req = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                    recordedPlayRequests.add(req)
                    val session = PlaySession(
                        sessionId = "s-ep-${req.episodeIndex}",
                        source = req.source,
                        id = req.id,
                        title = "懂片帝剧集测试",
                        streamUrl = server.url("/video.mp4").toString(),
                        episodes = episodes,
                        currentEpisodeIndex = req.episodeIndex,
                    )
                    return MockResponse().setResponseCode(200).setBody(CoreJson.encodeToString(session))
                }
                return MockResponse().setResponseCode(200).setBody("{}")
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        createdVms.forEach { vm ->
            runCatching { vm.playback.close() }
            runCatching { vm.client?.http?.connectionPool?.evictAll() }
        }
        createdVms.clear()
        server.shutdown()
    }

    private fun createReadyVm(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        createdVms.add(vm)
        val deadline = System.currentTimeMillis() + 5_000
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

    private fun pumpFrames() {
        repeat(4) {
            ShadowLooper.idleMainLooper()
            compose.waitForIdle()
        }
    }

    private fun waitForCondition(predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 5_000
        while (!predicate() && System.currentTimeMillis() < deadline) {
            Thread.sleep(15)
            ShadowLooper.idleMainLooper()
            compose.waitForIdle()
        }
    }

    private fun openDongpianSession(vm: AppViewModel, episodeIndex: Int = 1, multiEpisode: Boolean = true) {
        val eps = if (multiEpisode) episodes else emptyList()
        val session = PlaySession(
            sessionId = "s-init-$episodeIndex",
            source = Mode.DONGPIAN,
            id = "dp-1316",
            title = "懂片帝测试剧",
            streamUrl = server.url("/video.mp4").toString(),
            episodes = eps,
            currentEpisodeIndex = episodeIndex,
        )
        vm.intent(UiIntent.PlayLong(live = false))
        vm.playback.applyOpenedState(
            session,
            PlayRequest(Mode.DONGPIAN, "dp-1316", episodeIndex = episodeIndex, episodeId = eps.getOrNull(episodeIndex)?.id.orEmpty()),
            startAtSec = 0,
        )
    }

    @Test
    fun preferencePersistsAcrossReloadsAndCyclesInTvSettings() {
        val prefs = compose.activity.getSharedPreferences("browsing", Context.MODE_PRIVATE)
        val vm = createReadyVm()
        assertEquals(TvUpDownKeyBehavior.SWITCH_EPISODE, vm.tvUpDownKeyBehavior)

        var tv by mutableStateOf(true)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides tv) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    SettingsPane(vm)
                }
            }
        }
        val list = compose.onNode(hasScrollToIndexAction() and SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange))
        list.performScrollToNode(hasText("遥控器上下键行为"))
        compose.onNodeWithText("遥控器上下键行为").assertIsDisplayed()
        compose.onNodeWithText("切换上一集 / 下一集").assertIsDisplayed()

        // Toggle to control-bar mode and verify SharedPreferences persistence across a fresh ViewModel reload.
        compose.onNodeWithText("遥控器上下键行为").performClick()
        compose.onNodeWithText("呼出 / 收起功能栏").assertIsDisplayed()
        assertEquals(TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR, loadTvUpDownKeyBehavior(prefs))

        val reloadedVm = createReadyVm()
        assertEquals(TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR, reloadedVm.tvUpDownKeyBehavior)

        // Toggle back to default mode and verify persistence.
        compose.onNodeWithText("遥控器上下键行为").performClick()
        compose.onNodeWithText("切换上一集 / 下一集").assertIsDisplayed()
        assertEquals(TvUpDownKeyBehavior.SWITCH_EPISODE, loadTvUpDownKeyBehavior(prefs))

        // Phone settings do not expose the TV-only remote Up/Down toggle.
        compose.runMain { tv = false }
        compose.onNodeWithText("遥控器上下键行为").assertDoesNotExist()
    }

    @Test
    fun dongpianDefaultUpDownSwitchesEpisodesAndControlBarModeTogglesDrawer() {
        val vm = createReadyVm()
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    val state = vm.remote as? RemoteState.LongPlayer
                    if (state != null) LongPlayerScreen(vm, state)
                }
            }
        }
        compose.runMain { openDongpianSession(vm, episodeIndex = 1) }
        pumpFrames()

        // Default mode: Down switches to episode 3 (index 2) without opening the control bar.
        compose.runMain {
            assertTrue(vm.onKey(KeyInput(RemoteKey.DOWN, KeyPhase.DOWN)))
            vm.onKey(KeyInput(RemoteKey.DOWN, KeyPhase.UP))
        }
        waitForCondition { recordedPlayRequests.size == 1 && vm.playback.session?.currentEpisodeIndex == 2 }
        assertEquals(2, recordedPlayRequests[0].episodeIndex)
        assertEquals(LongPhase.Playing, (vm.remote as RemoteState.LongPlayer).phase)

        // Default mode: Up switches back to episode 2 (index 1).
        compose.runMain {
            assertTrue(vm.onKey(KeyInput(RemoteKey.UP, KeyPhase.DOWN)))
            vm.onKey(KeyInput(RemoteKey.UP, KeyPhase.UP))
        }
        waitForCondition { recordedPlayRequests.size == 2 && vm.playback.session?.currentEpisodeIndex == 1 }
        assertEquals(1, recordedPlayRequests[1].episodeIndex)
        assertEquals(LongPhase.Playing, (vm.remote as RemoteState.LongPlayer).phase)

        // Switch to Xiaomi TV control-bar mode: Down opens BottomDrawer instead of switching episodes.
        compose.runMain {
            vm.chooseTvUpDownKeyBehavior(TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
            assertTrue(vm.onKey(KeyInput(RemoteKey.DOWN, KeyPhase.DOWN)))
            vm.onKey(KeyInput(RemoteKey.DOWN, KeyPhase.UP))
        }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as RemoteState.LongPlayer).phase)
        assertEquals("no episode switch when opening control bar", 2, recordedPlayRequests.size)
        compose.onNode(hasText("上一集") and hasClickAction()).assertIsDisplayed()
        compose.onNode(hasText("下一集") and hasClickAction()).assertIsDisplayed()
        compose.onNode(hasText("上下键：呼出功能栏") and hasClickAction()).assertIsDisplayed()
        compose.onNode(hasText("第2集") and hasClickAction()).assertIsFocused()

        // Pressing Down at the bottom edge of the control bar closes it back to Playing.
        compose.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        pumpFrames()
        assertEquals(LongPhase.Playing, (vm.remote as RemoteState.LongPlayer).phase)
        assertEquals("closing control bar must not switch episode", 2, recordedPlayRequests.size)

        // Pressing Up while Playing also opens the control bar.
        compose.runMain {
            assertTrue(vm.onKey(KeyInput(RemoteKey.UP, KeyPhase.DOWN)))
            vm.onKey(KeyInput(RemoteKey.UP, KeyPhase.UP))
        }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as RemoteState.LongPlayer).phase)
        assertEquals(2, recordedPlayRequests.size)

        // Moving Up from episodes -> tabs -> quick actions -> top edge closes the control bar.
        repeat(3) {
            compose.onRoot().performKeyInput { pressKey(Key.DirectionUp) }
            pumpFrames()
        }
        assertEquals(LongPhase.Playing, (vm.remote as RemoteState.LongPlayer).phase)
    }

    @Test
    fun controlBarPrevNextButtonsSwitchEpisodesCleanlyAndHideForSingleEpisode() {
        val prefs = compose.activity.getSharedPreferences("browsing", Context.MODE_PRIVATE)
        val vm = createReadyVm()
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    val state = vm.remote as? RemoteState.LongPlayer
                    if (state != null) LongPlayerScreen(vm, state)
                }
            }
        }
        compose.runMain {
            openDongpianSession(vm, episodeIndex = 1, multiEpisode = true)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as RemoteState.LongPlayer).phase)

        // Quick-toggle Up/Down behavior directly inside the TV control bar.
        compose.onNode(hasText("上下键：切换集数") and hasClickAction()).assertIsDisplayed().performClick()
        pumpFrames()
        assertEquals(TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR, vm.tvUpDownKeyBehavior)
        assertEquals(TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR, loadTvUpDownKeyBehavior(prefs))
        compose.onNode(hasText("上下键：呼出功能栏") and hasClickAction()).assertIsDisplayed()

        // Clicking 上一集 switches from episode 2 (index 1) to episode 1 (index 0) and closes the drawer.
        compose.onNode(hasText("上一集") and hasClickAction()).assertIsDisplayed().performClick()
        waitForCondition { recordedPlayRequests.size == 1 && vm.playback.session?.currentEpisodeIndex == 0 }
        assertEquals(0, recordedPlayRequests[0].episodeIndex)
        assertEquals("ep-1", recordedPlayRequests[0].episodeId)
        assertEquals(LongPhase.Playing, (vm.remote as RemoteState.LongPlayer).phase)

        // On episode 1, clicking 上一集 shows boundary toast and keeps the control bar open.
        compose.runMain { vm.onKey(KeyInput(RemoteKey.DOWN, KeyPhase.DOWN)) }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as RemoteState.LongPlayer).phase)
        compose.onNode(hasText("上一集") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals("已经是第一集", vm.toast?.message)
        assertEquals(1, recordedPlayRequests.size)
        assertEquals(LongPhase.BottomDrawer, (vm.remote as RemoteState.LongPlayer).phase)

        // Clicking 下一集 switches to episode 2 (index 1) and closes the drawer.
        compose.onNode(hasText("下一集") and hasClickAction()).performClick()
        waitForCondition { recordedPlayRequests.size == 2 && vm.playback.session?.currentEpisodeIndex == 1 }
        assertEquals(1, recordedPlayRequests[1].episodeIndex)
        assertEquals("ep-2", recordedPlayRequests[1].episodeId)
        assertEquals(LongPhase.Playing, (vm.remote as RemoteState.LongPlayer).phase)

        // Single-episode work hides 上一集 / 下一集 buttons while keeping the Up/Down key setting toggle.
        compose.runMain {
            openDongpianSession(vm, episodeIndex = 0, multiEpisode = false)
            vm.onKey(KeyInput(RemoteKey.DOWN, KeyPhase.DOWN))
        }
        pumpFrames()
        assertEquals(LongPhase.BottomDrawer, (vm.remote as RemoteState.LongPlayer).phase)
        compose.onNodeWithText("上一集").assertDoesNotExist()
        compose.onNodeWithText("下一集").assertDoesNotExist()
        compose.onNode(hasText("上下键：呼出功能栏") and hasClickAction()).assertIsDisplayed()
    }
}
