package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.hasAnySibling
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.hasStateDescription
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.DanmakuPage
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.player.DANMAKU_LAYER_TAG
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
 * #1019: Hongguo's bottom bar opens 播放设置, which carries quality, speed, the sleep timer and the 弹幕
 * switch with its settings; the comments sheet offers a 弹幕 tab listing the episode's lines by time.
 */
@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class HongguoPlaybackSettings1019Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val vms = mutableListOf<AppViewModel>()
    private val drama = MediaCard(Mode.HONGGUO, "1001", "短剧甲", isVertical = true, totalEpisodes = 2)

    /** The lines Hongguo serves for the episode, out of order as segments can land. */
    @Volatile private var lines = listOf(DanmakuItem(timeSec = 12.0, text = "后面的弹幕"), DanmakuItem(timeSec = 3.0, text = "开头的弹幕"))

    @Before fun start() {
        core.start()
        core.route = { req, body ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/hongguo/channels" -> PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"刷剧","kind":"short_feed"}]}""")
                "/api/v1/modes/hongguo/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = listOf(drama))))
                "/api/v1/play" -> {
                    val r = CoreJson.decodeFromString<PlayRequest>(body)
                    val session = PlaySession(
                        sessionId = "s-${r.episodeIndex}", source = r.source, id = r.id, title = drama.title,
                        streamUrl = core.server.url("/video.mp4").toString(), isVertical = true, durationSec = 60,
                        episodes = List(2) { Episode(index = it, id = "ep$it", title = "第${it + 1}集") },
                        currentEpisodeIndex = r.episodeIndex,
                        qualities = listOf("720p", "1080p").map { QualityOption(it, it, it == "720p") },
                        // As Go's hongguoMode.Play answers an episode.
                        danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD, endpoint = "/api/v1/danmaku?source=hongguo&id=${r.id}&ep=${r.episodeIndex}"),
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(session))
                }
                "/api/v1/danmaku" -> PhoneTestCore.json(CoreJson.encodeToString(DanmakuPage(if (url.queryParameter("seg") == "0") lines else emptyList())))
                "/api/v1/settings" -> if (req.method == "PUT") PhoneTestCore.json(body) else null
                "/video.mp4" -> PhoneTestCore.json("", 404)
                else -> null
            }
        }
    }

    @After fun stop() {
        compose.runMain { vms.forEach { it.playback.close() } }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun await(ready: () -> Boolean) = compose.waitUntil(60_000) {
        compose.mainClock.advanceTimeBy(100)
        ShadowLooper.idleMainLooper()
        ready()
    }

    private fun openFeed(): AppViewModel {
        val vm = core.readyVm(Mode.HONGGUO).also { vms += it }
        // The danmaku layer draws every frame, so the clock never idles on its own: drive it by hand.
        compose.mainClock.autoAdvance = false
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        await { vm.playback.session?.id == drama.id }
        return vm
    }

    /** [matcher]'s node once the hand-driven clock has brought it on screen. */
    private fun shown(matcher: SemanticsMatcher): SemanticsNodeInteraction {
        await { compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty() }
        return compose.onNode(matcher)
    }

    private fun text(label: String) = shown(hasText(label))

    private fun gone(matcher: SemanticsMatcher) = await { compose.onAllNodes(matcher).fetchSemanticsNodes().isEmpty() }

    /** The 弹幕 row's switch, optionally only in [state] (已开启 / 已关闭). */
    private fun danmakuSwitch(state: String? = null): SemanticsNodeInteraction {
        val row = SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Switch) and hasAnySibling(hasText("显示视频弹幕"))
        return shown(if (state == null) row else row and hasStateDescription(state))
    }

    @Test fun playbackSettingsCarriesQualitySpeedTimerAndTheDanmakuSwitch() {
        val vm = openFeed()
        text("播放设置").assertIsDisplayed()
        compose.onNodeWithText("画质倍速").assertDoesNotExist()
        text("播放设置").performClick()
        for (label in listOf("1080p", "720p", "1.5×", "定时关闭")) text(label).assertExists()

        danmakuSwitch("已开启").performScrollTo().performClick()
        await { !vm.settings.danmakuEnabled }
        danmakuSwitch("已关闭")
        gone(hasText("适中"))
        assertTrue("the switch is the core's own danmaku setting", core.requests.any { it.first.method == "PUT" && it.first.requestUrl!!.encodedPath == "/api/v1/settings" })

        danmakuSwitch().performClick()
        await { vm.settings.danmakuEnabled }
        text("大").performScrollTo().performClick()
        await { vm.settings.danmakuFontScale == 1.2f }
    }

    @Test fun turningDanmakuOnInPlaybackSettingsFliesThemOverTheDrama() {
        val vm = openFeed()
        compose.runMain { vm.updateSettings { it.copy(danmakuEnabled = false) } }
        await { !vm.settings.danmakuEnabled }
        compose.onNodeWithTag(DANMAKU_LAYER_TAG).assertDoesNotExist()

        text("播放设置").performClick()
        danmakuSwitch().performScrollTo().performClick()
        await { vm.settings.danmakuEnabled }
        shown(hasTestTag(DANMAKU_LAYER_TAG))
        // The stream is a 404 here, so a seek moves the clock the layer reads.
        await { vm.playback.danmaku.entryCount == 2 }
        compose.runMain { vm.playback.seekTo(3_500) }
        await { compose.runMain { vm.playback.danmaku.tick(0, paused = true).map { it.text } } == listOf("开头的弹幕") }
    }

    @Test fun commentsSheetListsTheEpisodesDanmakuByTimeAndSeeksToOne() {
        val vm = openFeed()
        await { vm.playback.vodDanmaku.items.size == 2 }
        shown(hasContentDescription("评论")).performClick()
        text("弹幕 2").performClick()

        val first = text("开头的弹幕").assertIsDisplayed().fetchSemanticsNode().boundsInRoot
        val second = text("后面的弹幕").assertIsDisplayed().fetchSemanticsNode().boundsInRoot
        assertTrue("lines run in time order", first.top < second.top)
        text("00:03").assertIsDisplayed()
        text("00:12").assertIsDisplayed()
        compose.onNodeWithContentDescription("排序", substring = true).assertDoesNotExist()

        text("后面的弹幕").performClick()
        await { vm.playback.positionMs() == 12_000L }

        // Back on the comments, their sorting returns and the lines leave.
        shown(hasText("剧评", substring = true)).performClick()
        gone(hasText("后面的弹幕"))
        shown(hasContentDescription("排序", substring = true)).assertExists()
    }

    @Test fun anEpisodeWithoutDanmakuSaysSo() {
        lines = emptyList()
        val vm = openFeed()
        await { vm.playback.vodDanmaku.let { it.sessionId == vm.playback.session?.sessionId && it.pending.isEmpty() } }
        shown(hasContentDescription("评论")).performClick()
        text("弹幕").performClick()
        text("本集暂无弹幕").assertIsDisplayed()
        assertEquals(0, vm.playback.vodDanmaku.items.size)
    }
}
