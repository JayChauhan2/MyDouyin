package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class PhoneFeedGesturesTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val server = MockWebServer()
    private val feedCalls = ConcurrentHashMap<String, AtomicInteger>()

    /** Holds the second 推荐 fetch until the test has seen the refresh spinner over the old page. */
    @Volatile private var refreshGate = CountDownLatch(0)

    @Before
    fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val body = when (url.encodedPath) {
                    "/api/v1/modes/douyin/channels" ->
                        """{"channels":[{"id":"recommend","title":"推荐","kind":"grid"},{"id":"picks","title":"精选","kind":"grid"},{"id":"follow","title":"关注","kind":"grid"}]}"""
                    "/api/v1/modes/douyin/feed" -> {
                        val channel = url.queryParameter("channel").orEmpty()
                        val n = feedCalls.getOrPut(channel) { AtomicInteger() }.incrementAndGet()
                        if (channel == "recommend" && n > 1) refreshGate.await(5, TimeUnit.SECONDS)
                        val items = List(12) { i -> MediaCard(Mode.DOUYIN, "$channel-$n-$i", "$channel 第${n}次 $i", aspect = Aspect.VERTICAL) }
                        CoreJson.encodeToString(FeedPage(items = items))
                    }
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        refreshGate.countDown()
        server.shutdown()
    }

    private fun awaitCondition(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun openDouyin(): AppViewModel {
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
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain { vm.selectMode(Mode.DOUYIN) }
        awaitCondition { vm.channelId == "recommend" && vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready }
        return vm
    }

    @Test
    fun pullDownOnDouyinRecommendRefreshesBehindTheOldPageWithASpinner() {
        val vm = openDouyin()
        compose.onNodeWithText("recommend 第1次 0").assertExists()
        refreshGate = CountDownLatch(1)
        compose.mainClock.autoAdvance = false
        val grid = compose.onNodeWithText("recommend 第1次 0")
        grid.performTouchInput {
            down(center)
            moveBy(androidx.compose.ui.geometry.Offset(0f, viewConfiguration.touchSlop + 1f))
            repeat(10) { moveBy(androidx.compose.ui.geometry.Offset(0f, 20.dp.toPx())) }
        }
        compose.mainClock.advanceTimeByFrame()
        compose.onNodeWithContentDescription("松开刷新").assertExists()
        grid.performTouchInput { up() }
        compose.mainClock.autoAdvance = true
        compose.onNodeWithContentDescription("正在刷新").assertExists()
        assertTrue(vm.browseRefreshing)
        // The old page stays up while the new one loads.
        compose.onNodeWithText("recommend 第1次 0").assertExists()

        refreshGate.countDown()
        awaitCondition { !vm.browseRefreshing }
        assertEquals(2, feedCalls.getValue("recommend").get())
        compose.onNodeWithText("recommend 第2次 0").assertExists()
        compose.waitUntil(60_000) { ShadowLooper.idleMainLooper(); runCatching { compose.onNodeWithContentDescription("正在刷新").assertDoesNotExist() }.isSuccess }
    }

    /** A 200dp sideways swipe starting on [text]'s card, past the 72dp trigger whatever the text's width. */
    private fun swipeFrom(text: String, toLeft: Boolean) {
        compose.onNodeWithText(text).performTouchInput {
            val dx = 200.dp.toPx() * if (toLeft) -1 else 1
            swipe(center, center + androidx.compose.ui.geometry.Offset(dx, 0f), durationMillis = 250)
        }
        compose.idleMain()
    }

    @Test
    fun horizontalSwipeStepsBetweenAdjacentTopTabs() {
        val vm = openDouyin()
        swipeFrom("recommend 第1次 0", toLeft = false)
        assertEquals("recommend", vm.channelId)

        swipeFrom("recommend 第1次 0", toLeft = true)
        awaitCondition { vm.channelId == "picks" }
        awaitCondition { vm.feeds[vm.feedKey(Mode.DOUYIN, "picks")]?.load is Load.Ready }
        swipeFrom("picks 第1次 0", toLeft = true)
        awaitCondition { vm.channelId == "follow" }
        awaitCondition { vm.feeds[vm.feedKey(Mode.DOUYIN, "follow")]?.load is Load.Ready }
        swipeFrom("follow 第1次 0", toLeft = true)
        assertEquals("follow", vm.channelId)

        swipeFrom("follow 第1次 0", toLeft = false)
        awaitCondition { vm.channelId == "picks" }
        assertFalse(vm.browseRefreshing)
    }
}
