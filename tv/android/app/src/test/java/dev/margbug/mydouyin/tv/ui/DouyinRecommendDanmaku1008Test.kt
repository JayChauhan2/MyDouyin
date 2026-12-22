package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.DanmakuPage
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.DANMAKU_LAYER_TAG
import dev.margbug.mydouyin.tv.remote.RemoteState
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * #1008: Douyin 推荐 on a phone flies each video's danmaku, in the swipe feed and from its grid; a swipe
 * replaces the old video's lines with the new one's, and the 弹 toggle hides them and brings them back.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DouyinRecommendDanmaku1008Test {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()

    /** While set, d0's danmaku reply waits on it, so it can land after a swipe. */
    @Volatile private var holdFirst: CountDownLatch? = null

    private fun card(i: Int) = MediaCard(Mode.DOUYIN, "d$i", "抖音短片$i", author = "作者$i", aspect = Aspect.VERTICAL, isVertical = true, durationSec = 15)

    private fun line(id: String) = "$id 的弹幕"

    private fun danmakuIds() = core.requests.filter { it.first.requestUrl!!.encodedPath == "/api/v1/danmaku" }
        .map { it.first.requestUrl!!.queryParameter("id") }

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = (0 until 6).map(::card))))
                "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    val s = PlaySession(
                        "s-$id", Mode.DOUYIN, id, streamUrl = core.server.url("/$id.mp4").toString(), isVertical = true, durationSec = 15,
                        // As Go's dyMode.Play answers a Douyin video.
                        danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD, endpoint = "/api/v1/danmaku?source=douyin&id=$id"),
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(s))
                }
                "/api/v1/danmaku" -> {
                    val id = url.queryParameter("id").orEmpty()
                    if (id == "d0") holdFirst?.await(5, TimeUnit.SECONDS)
                    val items = if (url.queryParameter("seg") == "0") listOf(DanmakuItem(timeSec = 0.5, text = line(id))) else emptyList()
                    PhoneTestCore.json(CoreJson.encodeToString(DanmakuPage(items)))
                }
                "/api/v1/settings" -> if (req.method == "PUT") PhoneTestCore.json(body) else null
                else -> if (url.encodedPath.endsWith(".mp4")) PhoneTestCore.json("", code = 404) else null
            }
        }
    }

    @After fun tearDown() {
        holdFirst?.countDown()
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun open(grid: Boolean = false): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        if (grid) compose.runMain { vm.toggleDouyinRecommendGrid() }
        // The danmaku layer draws every frame, so the clock never idles on its own: drive it by hand.
        compose.mainClock.autoAdvance = false
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        await { vm.feeds["douyin/recommend"]?.load is Load.Ready }
        compose.mainClock.advanceTimeByFrame()
        return vm
    }

    private fun await(ready: () -> Boolean) = compose.waitUntil(60_000) {
        compose.mainClock.advanceTimeBy(100)
        ShadowLooper.idleMainLooper()
        ready()
    }

    /** The lines the danmaku layer has put on screen; reading them places nothing. */
    private fun onScreen(vm: AppViewModel): List<String> = compose.runMain { vm.playback.danmaku.tick(0, paused = true).map { it.text } }

    /**
     * [id]'s line at 0.5 s comes in, then the video reaches 1 s and the layer flies it. The stream is a
     * 404 here, so a seek moves the clock the layer reads.
     */
    private fun awaitOnScreen(vm: AppViewModel, id: String) {
        await { vm.playback.session?.id == id && vm.playback.danmaku.entryCount == 1 }
        compose.runMain { vm.playback.seekTo(1_000) }
        await { onScreen(vm) == listOf(line(id)) }
        compose.onNodeWithTag(DANMAKU_LAYER_TAG).assertExists()
    }

    @Test fun swipeFeedFliesEachVideosOwnDanmaku() {
        holdFirst = CountDownLatch(1)
        val vm = open()
        await { vm.embeddedFeedKey == "douyin/recommend" && vm.playback.session?.id == "d0" && "d0" in danmakuIds() }

        // d0's danmaku are still on their way when the feed moves on.
        compose.runMain { vm.stepShortFeed(1) }
        awaitOnScreen(vm, "d1")

        holdFirst?.countDown()
        repeat(10) {
            compose.mainClock.advanceTimeBy(100)
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        assertEquals("the old video's late reply never reaches the new one", listOf(line("d1")), onScreen(vm))

        compose.runMain { vm.stepShortFeed(1) }
        awaitOnScreen(vm, "d2")
        compose.runMain { vm.stepShortFeed(-1) }
        awaitOnScreen(vm, "d1")
    }

    @Test fun aVideoOpenedFromTheGridFliesItsDanmaku() {
        val vm = open(grid = true)
        compose.onNodeWithText("抖音短片3").performClick()
        await { vm.remote is RemoteState.ShortFeed }
        awaitOnScreen(vm, "d3")

        compose.runMain { vm.stepShortFeed(1) }
        awaitOnScreen(vm, "d4")
    }

    @Test fun theDanToggleHidesTheDanmakuAndBringsThemBack() {
        val vm = open()
        awaitOnScreen(vm, "d0")

        compose.onNodeWithContentDescription("弹幕").assertIsOn().performClick()
        await { !vm.settings.danmakuEnabled }
        compose.onNodeWithTag(DANMAKU_LAYER_TAG).assertDoesNotExist()
        compose.onNodeWithContentDescription("弹幕").assertIsOff()

        compose.onNodeWithContentDescription("弹幕").performClick()
        await { vm.settings.danmakuEnabled }
        awaitOnScreen(vm, "d0")
        assertTrue("the toggle is the core's own danmaku setting", core.requests.any { it.first.method == "PUT" && it.first.requestUrl!!.encodedPath == "/api/v1/settings" })
    }
}
