package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.ExperimentalTestApi
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.Shelf
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.player.DrawerTab
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.drawerTabs
import java.util.concurrent.CopyOnWriteArrayList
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

private val ytCards = List(6) { i ->
    MediaCard(
        Mode.YOUTUBE, "vid$i", "第 $i 个关于硬件流水线的很长的 YouTube 视频标题，在两列里会被截断",
        subtitle = "94万次观看 · 2天前", author = "TechLab", aspect = Aspect.LANDSCAPE,
    )
}

class YouTube758Test {
    @Test fun cardMetaShowsTheChannelBesideViewsAndTimeOnce() {
        assertEquals("TechLab · 94万次观看 · 2天前", cardMeta(ytCards[0]))
        val biliNamedInSubtitle = MediaCard(Mode.BILI, "bv", "标题", subtitle = "UP主 · 3万播放", author = "UP主")
        assertEquals("UP主 · 3万播放", cardMeta(biliNamedInSubtitle))
        val user = MediaCard(Mode.DOUYIN, "user:1", "某用户", subtitle = "12万粉丝", author = "某用户")
        assertEquals("12万粉丝", cardMeta(user))
        assertEquals("TechLab", cardMeta(ytCards[0].copy(subtitle = "")))
        assertEquals("2024 · 美国", cardMeta(MediaCard(Mode.TVBOX, "m", "电影", subtitle = "2024 · 美国")))
    }

    @Test fun youtubeListIsOneColumnAtEveryWidthAndGridIsNot() {
        for (width in listOf(390.dp, 600.dp, 1200.dp)) {
            assertEquals(1, feedGridColumns(Mode.YOUTUBE, width, 0.dp, Aspect.LANDSCAPE, false, false, youtubeList = true, 16.dp))
            assertTrue(feedGridColumns(Mode.YOUTUBE, width, 0.dp, Aspect.LANDSCAPE, false, false, youtubeList = false, 16.dp) >= 2)
        }
        assertEquals(4, feedGridColumns(Mode.BILI, 1200.dp, 0.dp, Aspect.LANDSCAPE, true, false, youtubeList = true, 16.dp))
    }

    @Test fun speedsGoUpTo3xAndSurviveNormalizing() {
        assertEquals(listOf(0.5f, 0.75f, 1f, 1.25f, 1.5f, 2f, 2.5f, 3f), PlaybackController.SPEEDS)
        assertEquals(2.5f, PlaybackController.normalizeDefaultSpeed(2.5f))
        assertEquals(3f, PlaybackController.normalizeDefaultSpeed(3f))
        assertEquals(1f, PlaybackController.normalizeDefaultSpeed(4f))
    }

    @Test fun youtubeDefaultQualityCyclesTheDesktopHeights() {
        val seen = generateSequence(0) { nextYouTubeQuality(it) }.take(YOUTUBE_QUALITIES.size + 1).toList()
        assertEquals(YOUTUBE_QUALITIES + 0, seen)
        assertEquals(listOf("自动", "4K（2160p）", "2K（1440p）", "1080p"), YOUTUBE_QUALITIES.take(4).map(::youtubeQualityLabel))
    }

    @Test fun audioTrackTabOnlyForDubbedVideos() {
        val dubbed = PlaySession(
            sessionId = "s", source = Mode.YOUTUBE, id = "v", streamUrl = "http://127.0.0.1/v.m3u8",
            audioTracks = listOf(QualityOption("ja.3", "日本語（原声）", true), QualityOption("en.4", "English")),
        )
        assertTrue(DrawerTab.AUDIO_TRACK in drawerTabs(dubbed))
        assertFalse(DrawerTab.AUDIO_TRACK in drawerTabs(dubbed.copy(audioTracks = dubbed.audioTracks.take(1))))
        assertEquals("音轨", DrawerTab.AUDIO_TRACK.labelFor(Mode.YOUTUBE))
    }
}

@OptIn(ExperimentalTestApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class YouTube758UiTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val requests = CopyOnWriteArrayList<Pair<String, String>>()
    private val vms = mutableListOf<AppViewModel>()
    private lateinit var vm: AppViewModel

    private val alice = """{"id":"dev-a","name":"Alice","handle":"@alice","active":ACTIVE_A}"""
    private val bob = """{"id":"dev-b","name":"Bob","active":ACTIVE_B}"""
    private fun accounts(activeA: Boolean, withAlice: Boolean = true): String {
        val list = listOfNotNull(
            alice.replace("ACTIVE_A", "$activeA").takeIf { withAlice },
            bob.replace("ACTIVE_B", "${!activeA || !withAlice}"),
        )
        return """{"accounts":[${list.joinToString(",")}]}"""
    }

    private fun await(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun sent(method: String, path: String) = requests.filter { it.first == "$method $path" }.map { it.second }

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

    private fun openYouTube() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val body = request.body.readUtf8()
                requests += "${request.method} ${url.encodedPath}" to body
                val reply = when ("${request.method} ${url.encodedPath}") {
                    "GET /api/v1/modes/youtube/channels" -> """{"channels":[{"id":"home","title":"首页","kind":"grid"}]}"""
                    "GET /api/v1/modes/youtube/feed" -> CoreJson.encodeToString(FeedPage.serializer(), FeedPage(items = ytCards))
                    "GET /api/v1/auth/youtube/accounts" -> accounts(activeA = true)
                    "POST /api/v1/auth/youtube/accounts/dev-b/switch" -> accounts(activeA = false)
                    "DELETE /api/v1/auth/youtube/accounts/dev-a" -> accounts(activeA = false, withAlice = false)
                    "POST /api/v1/play/interact" -> {
                        val r = CoreJson.decodeFromString(InteractRequest.serializer(), body)
                        """{"canCollect":true,"collected":${r.on}}"""
                    }
                    "PUT /api/v1/settings" -> body
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setBody(reply)
            }
        }
        server.start()
        vm = newViewModel()
        vm.selectMode(Mode.YOUTUBE)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        await { vm.feeds["youtube/${vm.channelId}"]?.load is Load.Ready }
    }

    @After fun close() {
        vms.forEach { it.playback.close() }
        server.shutdown()
    }

    @Test fun gridCardsNameTheChannelAndTheListToggleGivesOneRemememberedColumn() {
        openYouTube()
        val meta = "TechLab · 94万次观看 · 2天前"
        compose.onAllNodesWithText(meta)[0].assertIsDisplayed()
        val title0 = ytCards[0].title
        val title1 = ytCards[1].title
        fun top(title: String) = compose.onNodeWithText(title).getUnclippedBoundsInRoot()
        assertEquals("two columns side by side", top(title0).top, top(title1).top)

        compose.onNodeWithText("列表").performClick()
        await { vm.youtubeList }
        compose.onNodeWithText("网格").assertIsDisplayed()
        val first = top(title0)
        val second = top(title1)
        assertEquals("one column", first.left, second.left)
        assertTrue("the second row is below the first", second.top > first.bottom)
        compose.onAllNodesWithText(meta)[0].assertIsDisplayed()

        assertTrue("the layout is remembered", newViewModel().youtubeList)
    }

    @Test fun accountsSwitchWithOneTapAndRemove() {
        openYouTube()
        AppViewModel::class.java.getDeclaredMethod("setAuth", AuthStatus::class.java).apply {
            isAccessible = true
            invoke(vm, AuthStatus(mapOf("youtube" to AuthModeStatus(signedIn = true, account = "Alice", multiAccount = true))))
        }
        compose.runMain { vm.openAccount(Mode.YOUTUBE) }
        await { vm.savedAccounts.size == 2 }
        compose.onNodeWithText("✓ Alice · @alice").assertIsDisplayed()
        compose.onNodeWithText("Bob").performClick()
        await { vm.savedAccounts.singleOrNull { it.active }?.name == "Bob" }
        assertEquals(1, sent("POST", "/api/v1/auth/youtube/accounts/dev-b/switch").size)
        compose.onNodeWithText("✓ Bob").assertIsDisplayed()

        compose.onAllNodesWithText("移除")[0].performClick()
        await { vm.savedAccounts.map { it.name } == listOf("Bob") }
        assertEquals(1, sent("DELETE", "/api/v1/auth/youtube/accounts/dev-a").size)
        compose.onNodeWithText("+ 添加账号").assertIsDisplayed()
    }

    @Test fun watchLaterCardsCanBeRemovedFromTheirShelf() {
        openYouTube()
        val shelf = Shelf("VLWL", "稍后观看", Aspect.LANDSCAPE, ytCards.take(2))
        compose.runMain {
            vm.feeds[vm.feedKey(Mode.YOUTUBE, "library")] = FeedState(Load.Ready(FeedPage(shelves = listOf(shelf))))
        }
        assertTrue(vm.isYouTubeWatchLater(shelf.items))
        assertFalse(vm.isYouTubeWatchLater(ytCards))
        compose.runMain { vm.removeFromWatchLater(ytCards[0]) }
        await { vm.feeds[vm.feedKey(Mode.YOUTUBE, "library")]?.load?.valueOrNull?.shelves?.single()?.items?.size == 1 }
        val sentReq = CoreJson.decodeFromString(InteractRequest.serializer(), sent("POST", "/api/v1/play/interact").single())
        assertEquals(InteractRequest(Mode.YOUTUBE, "vid0", InteractAction.COLLECT, false, ""), sentReq)
        assertEquals("已从稍后观看移除「${ytCards[0].title}」", vm.toast?.message)

        val session = PlaySession(sessionId = "p", source = Mode.YOUTUBE, id = "vid1", streamUrl = server.url("/v.mp4").toString(), actions = PlayActions(canCollect = true))
        compose.runMain {
            vm.playback.applyOpenedState(session, PlayRequest(Mode.YOUTUBE, "vid1"), startAtSec = 0)
            vm.interact(InteractAction.COLLECT)
        }
        await { vm.playback.session?.actions?.collected == true }
        assertEquals("已加入稍后观看", vm.toast?.message)
    }

    @Test fun audioTrackSwitchReplaysTheVideoWithThatTrack() {
        openYouTube()
        val session = PlaySession(
            sessionId = "p", source = Mode.YOUTUBE, id = "vid0", streamUrl = server.url("/v.mp4").toString(),
            audioTracks = listOf(QualityOption("ja.3", "日本語（原声）", true), QualityOption("en.4", "English")),
        )
        compose.runMain {
            vm.playback.applyOpenedState(session, PlayRequest(Mode.YOUTUBE, "vid0", quality = "1080"), startAtSec = 0)
            vm.switchAudioTrack("en.4")
        }
        await { sent("POST", "/api/v1/play").isNotEmpty() }
        val req = CoreJson.decodeFromString(PlayRequest.serializer(), sent("POST", "/api/v1/play").single())
        assertEquals("en.4", req.audioTrack)
        assertEquals("1080", req.quality)
    }

    @Test fun youtubeQualityAnd3xDefaultSpeedAreSaved() {
        openYouTube()
        compose.runMain { vm.updateSettings { it.copy(youtubeQuality = 1440, defaultSpeed = 3f) } }
        await { sent("PUT", "/api/v1/settings").isNotEmpty() }
        val saved = CoreJson.decodeFromString(TvSettings.serializer(), sent("PUT", "/api/v1/settings").single())
        assertEquals(1440, saved.youtubeQuality)
        assertEquals(3f, saved.defaultSpeed)
        await { vm.settings.youtubeQuality == 1440 }
    }
}
