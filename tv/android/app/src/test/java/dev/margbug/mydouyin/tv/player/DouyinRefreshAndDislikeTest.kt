package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.runMain
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnySibling
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.FeedState
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.valueOrNull
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.cancel
import kotlinx.coroutines.test.TestScope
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

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-mdpi")
class DouyinRefreshAndDislikeTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    private val interactions = CopyOnWriteArrayList<String>()
    private val feeds = CopyOnWriteArrayList<String>()
    private val closed = CopyOnWriteArrayList<String>()
    private val old = listOf("a", "b", "c").map { MediaCard(Mode.DOUYIN, it, authorId = "creator") }
    private val fresh = listOf("d", "e").map { MediaCard(Mode.DOUYIN, it) }
    @Volatile private var failPlayback = false

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val response = MockResponse()
                return when (url.encodedPath) {
                    "/api/v1/play/interact" -> {
                        interactions += request.body.readUtf8()
                        response.setBody("{}")
                    }
                    "/api/v1/modes/douyin/feed" -> {
                        feeds += listOf("channel", "cursor", "filter").joinToString("|") { url.queryParameter(it).orEmpty() }
                        response.setBody(CoreJson.encodeToString(FeedPage(items = fresh)))
                    }
                    "/api/v1/play" -> {
                        val id = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8()).id
                        if (failPlayback && id == "d") return response.setResponseCode(503)
                        val s = PlaySession("session-$id", Mode.DOUYIN, id, streamUrl = url.resolve("/video.mp4").toString())
                        response.setBody(CoreJson.encodeToString(s))
                    }
                    else -> {
                        if (request.method == "DELETE") closed += url.pathSegments.last()
                        response.setBody("{}")
                    }
                }
            }
        }
        server.start()
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, sleepScope = TestScope())
        await { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        val initial = Load.Ready(FeedPage(items = old))
        vm.feeds["douyin/recommend"] = FeedState(initial)
        vm.feeds["douyin/picks"] = FeedState(initial, mapOf("tab" to "300213"))
        vm.feeds["douyin/mine"] = FeedState(initial)
    }

    @After fun tearDown() {
        if (::vm.isInitialized) {
            vm.viewModelScope.cancel()
            vm.playback.close()
            vm.client?.http?.connectionPool?.evictAll()
        }
        server.shutdown()
    }

    private fun await(condition: () -> Boolean) = compose.awaitMain { condition() }

    private fun open(tv: Boolean, channel: String = "recommend", cards: List<MediaCard> = old) {
        vm.openCard(cards.first(), cards, "douyin/$channel")
        await { vm.playback.session?.id == "a" }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
    }

    private fun ids(channel: String) = vm.feeds["douyin/$channel"]?.load?.valueOrNull?.items?.map { it.id }

    private fun exerciseButtons(tv: Boolean) {
        open(tv)
        fun press(text: String) {
            if (tv) {
                compose.runMain { vm.onKey(KeyInput(RemoteKey.MENU)) }
                compose.onNodeWithText(text).assertIsDisplayed().performClick()
            } else {
                // The phone feed keeps both in the share / more sheet, as on iOS.
                compose.onNodeWithContentDescription("分享和更多").performClick()
                compose.onNodeWithText(text).assertIsDisplayed().performClick()
            }
        }
        press("不感兴趣")
        await { vm.playback.session?.id == "b" }
        compose.onNodeWithText("已标记不感兴趣").assertIsDisplayed()
        assertEquals(
            CoreJson.parseToJsonElement("""{"source":"douyin","id":"a","action":"dislike","on":true,"authorId":"creator"}"""),
            CoreJson.parseToJsonElement(interactions.single()),
        )
        assertEquals(listOf("b", "c"), vm.playbackQueue?.cards?.map { it.id })
        assertEquals(listOf("b", "c"), ids("recommend"))
        assertEquals(listOf("b", "c"), ids("picks"))
        assertEquals(listOf("a", "b", "c"), ids("mine"))
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as RemoteState.ShortFeed).phase)

        press("刷新推荐")
        await { vm.playback.session?.id == "d" && "session-c" in closed }
        compose.onNodeWithText("已刷新推荐").assertIsDisplayed()
        assertEquals(listOf("recommend||"), feeds)
        assertEquals(listOf("d", "e"), ids("recommend"))
        assertEquals(fresh, vm.playbackQueue?.cards)
        assertEquals(0, vm.playbackQueue?.index)
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as RemoteState.ShortFeed).phase)
    }

    @Test fun touchButtons() = exerciseButtons(tv = false)
    @Test fun tvButtons() = exerciseButtons(tv = true)

    @Test fun dislikeOnLastPickReloadsItsCategory() {
        open(tv = false, channel = "picks", cards = old.take(1))
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.onNodeWithText("不感兴趣").assertIsDisplayed().performClick()
        await { vm.playback.session?.id == "d" }
        assertEquals(listOf("picks||tab=300213"), feeds)
        assertEquals("douyin/picks", vm.playbackQueue?.feedKey)
        assertEquals(listOf("d", "e"), ids("picks"))
        assertEquals(listOf("b", "c"), ids("recommend"))
    }

    @Test fun dislikeAtEndGoesBackAndLoadsMore() {
        vm.feeds["douyin/recommend"] = FeedState(Load.Ready(FeedPage(items = old, hasMore = true, nextCursor = "next")))
        vm.openCard(old.last(), old, "douyin/recommend")
        await { vm.playback.session?.id == "c" }
        vm.dislikeDouyinVideo()
        await { vm.playback.session?.id == "b" && vm.playbackQueue?.cards?.size == 4 }
        assertEquals(listOf("a", "b", "d", "e"), vm.playbackQueue?.cards?.map { it.id })
        assertEquals(listOf("recommend|next|"), feeds)
    }

    @Test fun failedFirstStreamKeepsPlayingTheOldQueue() {
        open(tv = false)
        failPlayback = true
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.onNodeWithText("刷新推荐").performClick()
        await { vm.toast?.level == ToastLevel.ERROR }
        assertEquals("a", vm.playback.session?.id)
        assertEquals(old, vm.playbackQueue?.cards)
        assertEquals(listOf("a", "b", "c"), ids("recommend"))
        assertTrue("session-a" !in closed)
    }

    @Test fun cardMenuRemovesRecommendationsOnly() {
        vm.intent(UiIntent.EnterContent)
        vm.onCardFocused(old.first(), "a", old, "douyin/recommend")
        vm.onKey(KeyInput(RemoteKey.MENU))
        compose.setContent { CompositionLocalProvider(LocalIsTv provides true) { AppRoot(vm) } }
        compose.onNodeWithText("不感兴趣").performClick()
        await { vm.toast?.message == "已标记不感兴趣" }
        assertEquals(listOf("b", "c"), ids("recommend"))
        assertEquals(listOf("a", "b", "c"), ids("mine"))
    }
}
