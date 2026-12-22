package dev.margbug.mydouyin.tv.ui

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.DrawerTab
import dev.margbug.mydouyin.tv.player.drawerTabs
import dev.margbug.mydouyin.tv.remote.UiIntent
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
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

private const val DESC = "第一行简介\n链接 https://b23.tv/abc"

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class BiliDescription811Test {
    @get:Rule val composeRule = createComposeRule()
    private lateinit var server: MockWebServer

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : okhttp3.mockwebserver.Dispatcher() {
            override fun dispatch(request: okhttp3.mockwebserver.RecordedRequest) = MockResponse().addHeader("Connection", "close").setBody("{}")
        }
        server.start()
    }

    @After fun tearDown() {
        server.shutdown()
    }

    private fun createReadyVm(): AppViewModel {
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
        return vm
    }

    private fun session(vertical: Boolean, description: String = DESC) = PlaySession(
        sessionId = "s-$vertical", source = Mode.BILI, id = "BV1", title = "B 站视频", description = description,
        isVertical = vertical, streamUrl = server.url("/video.mp4").toString(),
    )

    private fun copied(): String? {
        val clipboard = RuntimeEnvironment.getApplication().getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        return clipboard.primaryClip?.getItemAt(0)?.text?.toString()
    }

    @Test fun introTabIsOnTouchPlayersWithADescriptionOnly() {
        assertTrue(DrawerTab.INTRO in drawerTabs(session(false), touch = true))
        assertFalse(DrawerTab.INTRO in drawerTabs(session(false)))
        assertFalse(DrawerTab.INTRO in drawerTabs(session(false, description = " "), touch = true))
    }

    @Test fun longPlayerShowsTheDescriptionAndCopiesItWhole() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session(false), PlayRequest(Mode.BILI, "BV1"), startAtSec = 0)
        }
        composeRule.onNode(hasText("简介") and hasClickAction()).performClick()
        composeRule.onNodeWithText(DESC).assertIsDisplayed()
        composeRule.onNodeWithText("全部复制").performTouchInput { click() }
        assertEquals(DESC, copied())
    }

    @Test fun selectedDescriptionKeepsTheOverviewExpanded() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(session(true), PlayRequest(Mode.BILI, "BV1"), startAtSec = 0)
        }
        composeRule.onNodeWithText("简介 ▾").performTouchInput { click() }
        composeRule.onNodeWithText(DESC).performTouchInput { longClick() }
        composeRule.onNodeWithText(DESC).assertIsDisplayed()
        composeRule.onNodeWithText("全部复制").assertIsDisplayed()
    }

    @Test fun verticalVideoOpensTheDescriptionUnderItsTitle() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(session(true), PlayRequest(Mode.BILI, "BV1"), startAtSec = 0)
        }
        composeRule.onNodeWithText(DESC).assertDoesNotExist()
        composeRule.onNodeWithText("简介 ▾").performTouchInput { click() }
        composeRule.onNodeWithText(DESC).assertIsDisplayed()
        composeRule.onNodeWithText("全部复制").performTouchInput { click() }
        assertEquals(DESC, copied())
        composeRule.onNodeWithText("收起").performTouchInput { click() }
        composeRule.onNodeWithText(DESC).assertDoesNotExist()
    }
}
