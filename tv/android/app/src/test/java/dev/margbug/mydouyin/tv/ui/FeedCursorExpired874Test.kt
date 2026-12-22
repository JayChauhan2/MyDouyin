package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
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

/**
 * #874: the core drops its Douyin pagers on a memory trim (the app going to the background), so
 * the next page's cursor comes back 410 cursor_expired. The feed starts over instead of saying
 * 正在加载更多 for good.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class FeedCursorExpired874Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: MockWebServer
    private val cursors = CopyOnWriteArrayList<String>()
    private val firstPages = AtomicInteger()

    private fun cards(prefix: String) = List(3) { MediaCard(Mode.DOUYIN, "$prefix$it", "视频 $prefix$it", aspect = Aspect.VERTICAL, isVertical = true) }

    @Before
    fun setUp() {
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                if (url.encodedPath != "/api/v1/modes/douyin/feed") return MockResponse().addHeader("Connection", "close").setBody("{}")
                val cursor = url.queryParameter("cursor").orEmpty()
                cursors.add(cursor)
                if (cursor == "trimmed") {
                    return MockResponse().addHeader("Connection", "close").setResponseCode(410)
                        .setBody("""{"error":{"code":"cursor_expired","message":"列表已过期，请刷新","action":"retry"}}""")
                }
                // The first page after the trim brings fresh recommendations and one already shown.
                val page = if (firstPages.getAndIncrement() == 0) {
                    FeedPage(items = cards("a"), nextCursor = "trimmed", hasMore = true)
                } else {
                    FeedPage(items = listOf(cards("a").first()) + cards("b"), nextCursor = "fresh", hasMore = true)
                }
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(FeedPage.serializer(), page))
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun awaitCondition(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    @Test
    fun anExpiredCursorStartsTheFeedOverAndKeepsWhatIsShown() {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        awaitCondition { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t")))
        }
        val key = vm.feedKey(Mode.DOUYIN, "recommend")
        compose.runMain {
            AppViewModel::class.java.getDeclaredMethod("loadFeed", Mode::class.java, String::class.java, Map::class.java).apply {
                isAccessible = true
                invoke(vm, Mode.DOUYIN, "recommend", emptyMap<String, String>())
            }
        }
        awaitCondition { vm.feeds[key]?.load?.valueOrNull != null }

        compose.runMain { vm.loadMore(Mode.DOUYIN, "recommend") }
        awaitCondition { vm.feeds[key]?.load?.valueOrNull?.nextCursor == "fresh" }

        val state = vm.feeds.getValue(key)
        val page = state.load.valueOrNull!!
        assertEquals(listOf("a0", "a1", "a2", "b0", "b1", "b2"), page.items.map { it.id })
        assertTrue(page.hasMore)
        assertFalse(state.loadingMore)
        assertEquals(listOf("", "trimmed", ""), cursors.toList())
    }
}
