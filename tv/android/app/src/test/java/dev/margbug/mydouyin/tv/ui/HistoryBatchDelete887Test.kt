package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.test.requestFocus
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #887: TV 继续观看 deletes several records at once with the remote: pick with OK, confirm twice, Back leaves. */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28, 35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class HistoryBatchDelete887Test {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val deleted = CopyOnWriteArrayList<String>()

    @Before
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when {
                    url.encodedPath == "/api/v1/hub/history" && request.method == "GET" -> MockResponse().addHeader("Connection", "close").setBody(
                        """{"items":[""" +
                            """{"source":"douyin","id":"h1","title":"历史一","progressSec":5,"durationSec":100},""" +
                            """{"source":"bili","id":"h2","title":"历史二","progressSec":5,"durationSec":100},""" +
                            """{"source":"hongguo","id":"h3","title":"历史三","progressSec":5,"durationSec":100}""" +
                            """]}""",
                    )
                    url.encodedPath == "/api/v1/hub/history" && request.method == "DELETE" -> {
                        deleted += "${url.queryParameter("source")}:${url.queryParameter("id")}"
                        MockResponse().addHeader("Connection", "close").setResponseCode(204)
                    }
                    url.encodedPath == "/api/v1/modes/douyin/channels" ->
                        MockResponse().addHeader("Connection", "close").setBody("""{"channels":[{"id":"recommend","title":"推荐","kind":"grid"}]}""")
                    url.encodedPath == "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setBody("""{"modes":{}}""")
                    url.encodedPath == "/api/v1/update" -> MockResponse().addHeader("Connection", "close").setBody("""{"current":"0.3.0","latest":"0.3.0","newer":false}""")
                    url.encodedPath == "/api/v1/companion/status" -> MockResponse().addHeader("Connection", "close").setBody("""{"paired":false,"online":false}""")
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun readyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = AppViewModel(app, sleepScope = sleepScope, sleepClockMs = { sleepScope.testScheduler.currentTime })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t", remoteWebUrl = "http://192.168.1.50:43218/")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vm.selectMode(Mode.DOUYIN)
        return vm
    }

    private fun pumpFrames() {
        repeat(5) {
            composeRule.idleMain()
            ShadowLooper.idleMainLooper()
        }
    }

    private fun showHistory(): AppViewModel {
        val vm = readyVm()
        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { AppRoot(vm) }
            }
        }
        composeRule.runMain {
            vm.showPage(Page.HISTORY)
            vm.intent(UiIntent.EnterContent)
        }
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            vm.history.valueOrNull?.size == 3
        }
        pumpFrames()
        return vm
    }

    @Test
    fun remotePicksSeveralRecordsAndDeletesThemOnlyAfterConfirming() {
        val vm = showHistory()

        composeRule.onNode(hasText("批量删除") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals(emptySet<String>(), vm.historyPicks)

        // The same button now reads 完成; D-pad down reaches the cards, OK picks instead of playing.
        composeRule.onNodeWithText("完成").requestFocus().assertIsFocused()
        composeRule.onRoot().performKeyInput { pressKey(Key.DirectionDown) }
        pumpFrames()
        composeRule.onRoot().performKeyInput { pressKey(Key.DirectionCenter) }
        pumpFrames()
        composeRule.onRoot().performKeyInput { pressKey(Key.DirectionRight) }
        pumpFrames()
        composeRule.onRoot().performKeyInput { pressKey(Key.DirectionCenter) }
        pumpFrames()
        assertEquals(setOf("douyin:h1", "bili:h2"), vm.historyPicks)
        assertNull("OK in 批量删除 must not open the card", vm.playback.session)
        composeRule.onAllNodes(SemanticsMatcher.expectValue(SemanticsProperties.StateDescription, PICKED_LABEL)).assertCountEquals(2)

        // The first press only arms the delete.
        composeRule.onNode(hasText("删除所选（2）") and hasClickAction()).performClick()
        pumpFrames()
        assertTrue(deleted.isEmpty())
        composeRule.onNode(hasText("确认删除 2 条") and hasClickAction()).performClick()
        composeRule.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            vm.history.valueOrNull?.size == 1
        }
        pumpFrames()
        assertEquals(listOf("douyin:h1", "bili:h2"), deleted.toList())
        assertEquals("hongguo:h3", vm.history.valueOrNull?.single()?.let { "${it.source.id}:${it.id}" })
        assertNull("批量删除 ends once the picked are deleted", vm.historyPicks)
        assertEquals("focus stays in the page, not the rail", RemoteState.BrowseContent, vm.remote)
        composeRule.onNodeWithText("历史三").assertExists()
    }

    @Test
    fun menuEntersWithTheCardPickedSelectAllTogglesAndBackLeavesWithoutDeleting() {
        val vm = showHistory()
        val cards = vm.history.valueOrNull!!
        composeRule.runMain {
            vm.intent(UiIntent.FocusedContent)
            vm.onCardFocused(cards[2], "history/hongguo/h3/2", cards, null)
            vm.onKey(KeyInput(RemoteKey.MENU, KeyPhase.DOWN))
        }
        pumpFrames()
        composeRule.onNode(hasText("批量删除记录") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals(setOf("hongguo:h3"), vm.historyPicks)
        assertEquals(RemoteState.BrowseContent, vm.remote)

        composeRule.onNode(hasText("全选") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals(setOf("douyin:h1", "bili:h2", "hongguo:h3"), vm.historyPicks)
        composeRule.onNode(hasText("全不选") and hasClickAction()).performClick()
        pumpFrames()
        assertEquals(emptySet<String>(), vm.historyPicks)

        composeRule.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        pumpFrames()
        assertNull(vm.historyPicks)
        assertEquals(Page.HISTORY, vm.page)
        assertEquals(RemoteState.BrowseContent, vm.remote)
        assertTrue(deleted.isEmpty())
        composeRule.onNode(hasText("批量删除") and hasClickAction()).assertExists()
    }
}
