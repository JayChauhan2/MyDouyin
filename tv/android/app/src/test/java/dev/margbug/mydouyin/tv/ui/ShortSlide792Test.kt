package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.SHORT_SLIDE_MS
import dev.margbug.mydouyin.tv.player.SHORT_SLIDE_NEIGHBOR_TAG
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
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
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class ShortSlide792Test {
    @get:Rule val composeRule = createComposeRule()
    private lateinit var server: MockWebServer
    private val cards = List(3) { MediaCard(Mode.DOUYIN, "v$it", "视频 $it", aspect = Aspect.VERTICAL, isVertical = true) }

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (request.requestUrl?.encodedPath != "/api/v1/play") return MockResponse().addHeader("Connection", "close").setBody("{}")
                val req = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                val s = PlaySession("s-${req.id}", Mode.DOUYIN, req.id, isVertical = true, streamUrl = server.url("/video.mp4").toString())
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(s))
            }
        }
        server.start()
    }

    @After fun tearDown() {
        server.shutdown()
    }

    private fun openFeed(): AppViewModel {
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
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle { vm.openCard(cards[0], cards, "douyin/recommend") }
        settle { vm.playback.session?.id == "v0" }
        return vm
    }

    private fun settle(ready: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!ready() && System.currentTimeMillis() < deadline) {
            Thread.sleep(15)
            ShadowLooper.idleMainLooper()
            composeRule.waitForIdle()
        }
        assertTrue(ready())
    }

    private fun neighbors() = composeRule.onAllNodesWithTag(SHORT_SLIDE_NEIGHBOR_TAG).fetchSemanticsNodes().size

    @Test fun swipeStepsAtOnceThenSlidesTheNextCardInAndSettles() {
        val vm = openFeed()
        composeRule.mainClock.autoAdvance = false
        composeRule.onRoot().performTouchInput { swipe(Offset(centerX, height * 0.7f), Offset(centerX, height * 0.3f), durationMillis = 200) }
        composeRule.mainClock.advanceTimeByFrame()
        assertEquals("the next video is asked for on release, not after the slide", 1, vm.playbackQueue?.index)
        composeRule.mainClock.advanceTimeBy(SHORT_SLIDE_MS / 3L)
        assertTrue("the card left behind shows in the gap while the new one slides in", neighbors() > 0)
        composeRule.mainClock.advanceTimeBy(SHORT_SLIDE_MS * 2L)
        assertEquals(0, neighbors())
    }

    @Test fun keyStepSlidesTooAndAShortDragSettlesBack() {
        val vm = openFeed()
        composeRule.mainClock.autoAdvance = false
        composeRule.runOnIdle { vm.onKey(KeyInput(RemoteKey.DOWN)) }
        composeRule.mainClock.advanceTimeBy(SHORT_SLIDE_MS / 3L)
        assertEquals(1, vm.playbackQueue?.index)
        assertTrue(neighbors() > 0)
        composeRule.mainClock.advanceTimeBy(SHORT_SLIDE_MS * 2L)
        assertEquals(0, neighbors())

        composeRule.onRoot().performTouchInput {
            swipe(center, center + Offset(0f, -20f * density), durationMillis = 200)
        }
        composeRule.mainClock.advanceTimeByFrame()
        assertEquals("a drag short of the threshold stays on the card", 1, vm.playbackQueue?.index)
        composeRule.mainClock.advanceTimeBy(SHORT_SLIDE_MS * 2L)
        assertEquals(0, neighbors())
    }
}
