package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

class ShortCoverGrid813Test {
    @Test fun phonesShowThreeColumnsOfVerticalCoversUnlessLargeIsPicked() {
        for (width in listOf(360.dp, 390.dp, 412.dp)) {
            assertEquals(3, feedGridColumns(Mode.DOUYIN, width, 0.dp, Aspect.VERTICAL, false, false, false, 16.dp))
            assertEquals(2, feedGridColumns(Mode.DOUYIN, width, 0.dp, Aspect.VERTICAL, false, false, false, 16.dp, shortCoversLarge = true))
            assertEquals(2, feedGridColumns(Mode.BILI, width, 0.dp, Aspect.LANDSCAPE, false, false, false, 16.dp))
        }
        assertEquals(2, feedGridColumns(Mode.DOUYIN, 299.dp, 0.dp, Aspect.VERTICAL, false, false, false, 16.dp))
        assertEquals(6, feedGridColumns(Mode.DOUYIN, 960.dp, 0.dp, Aspect.VERTICAL, true, false, false, 16.dp))
        val tablet = feedGridColumns(Mode.DOUYIN, 800.dp, 0.dp, Aspect.VERTICAL, false, false, false, 16.dp)
        assertEquals(tablet, feedGridColumns(Mode.DOUYIN, 800.dp, 0.dp, Aspect.VERTICAL, false, false, false, 16.dp, shortCoversLarge = true))
    }
}

private val dyCards = List(9) { i ->
    MediaCard(Mode.DOUYIN, "aweme$i", "抖音视频 $i", author = "作者$i", aspect = Aspect.VERTICAL, isVertical = true)
}

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ShortCoverGrid813UiTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val vms = mutableListOf<AppViewModel>()

    private fun await(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun newViewModel(): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val m = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") }).also(vms::add)
        await { m.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(m, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(m, CoreUi.Ready)
        }
        return m
    }

    @After fun close() {
        vms.forEach { it.playback.close() }
        server.shutdown()
    }

    @Test fun douyinFeedIsThreeColumnsAndSettingsSwitchesToTwoRememberedColumns() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = MockResponse().addHeader("Connection", "close").setBody(
                when (requireNotNull(request.requestUrl).encodedPath) {
                    "/api/v1/modes/douyin/channels" -> """{"channels":[{"id":"follow","title":"关注","kind":"grid"}]}"""
                    "/api/v1/modes/douyin/feed" -> CoreJson.encodeToString(FeedPage.serializer(), FeedPage(items = dyCards))
                    else -> "{}"
                },
            )
        }
        server.start()
        val vm = newViewModel()
        assertFalse(vm.shortCoversLarge)
        vm.selectMode(Mode.DOUYIN)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        await { vm.feeds["douyin/${vm.channelId}"]?.load is Load.Ready }
        fun bounds(i: Int) = compose.onNodeWithText(dyCards[i].title).getUnclippedBoundsInRoot()
        assertTrue("three cards in the first row", bounds(2).top < bounds(0).bottom && bounds(2).left > bounds(1).right)
        assertTrue("the fourth starts the second row", bounds(3).top > bounds(0).bottom)

        compose.runMain { vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS) }
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText("紧凑（3 列）"))
        compose.onNodeWithText("紧凑（3 列）").performClick()
        await { vm.shortCoversLarge }
        compose.onNodeWithText("大图（2 列）").assertExists()
        compose.runMain { vm.showPage(Page.FEED) }
        await { runCatching { bounds(2) }.isSuccess }
        assertTrue("two cards in the first row", bounds(1).top < bounds(0).bottom && bounds(1).left > bounds(0).right)
        assertTrue("the third starts the second row", bounds(2).top > bounds(0).bottom)
        assertTrue("the size is remembered", newViewModel().shortCoversLarge)
    }
}
