package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.ViewRootForTest
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isToggleable
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.dp
import androidx.core.view.drawToBitmap
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CollectFolderCreate
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.InteractRequest
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.designsystem.YouTubeProgressRed
import dev.margbug.mydouyin.tv.ui.phone.LandscapeVideoCard
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.math.abs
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
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

private val TvAccent = Color(0xFF00C2FF)

/** How many pixels inside [this] node are within a small distance of [color]. */
private fun SemanticsNodeInteraction.pixelsLike(color: Color): Int {
    val node = fetchSemanticsNode()
    val bitmap = (node.root as ViewRootForTest).view.drawToBitmap()
    val b = node.boundsInRoot
    var n = 0
    for (y in b.top.toInt() until b.bottom.toInt().coerceAtMost(bitmap.height)) {
        for (x in b.left.toInt() until b.right.toInt().coerceAtMost(bitmap.width)) {
            val p = Color(bitmap.getPixel(x, y))
            if (abs(p.red - color.red) < 0.06f && abs(p.green - color.green) < 0.06f && abs(p.blue - color.blue) < 0.06f) n++
        }
    }
    return n
}

/** #758: a YouTube card's watch progress is YouTube red; every other card keeps its colour. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class YouTubeProgressRed758Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    /** Half watched, so the bar's fill and its track both show. */
    private fun card(source: Mode) = MediaCard(source, "v-${source.id}", "看到一半的视频", author = "频道", durationSec = 600, progressSec = 300)

    private fun idle() = repeat(5) {
        ShadowLooper.idleMainLooper()
        compose.idleMain()
    }

    @Test fun phoneCardsDrawYouTubeProgressRedAndBilibiliDoesNot() {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                MyDouyinTvTheme(TvAccent) {
                    Column {
                        Box(Modifier.width(180.dp).testTag("yt")) { LandscapeVideoCard(vm, card(Mode.YOUTUBE), "", "") }
                        Box(Modifier.width(180.dp).testTag("bili")) { LandscapeVideoCard(vm, card(Mode.BILI), "", "") }
                    }
                }
            }
        }
        idle()
        assertTrue("a red bar on the YouTube card", compose.onNodeWithTag("yt").pixelsLike(YouTubeProgressRed) > 200)
        assertEquals("no red on the Bilibili card", 0, compose.onNodeWithTag("bili").pixelsLike(YouTubeProgressRed))
        vm.playback.close()
    }

    @Test fun tvCardsDrawYouTubeProgressRedAndOthersKeepTheAccent() {
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                MyDouyinTvTheme(TvAccent) {
                    Column {
                        MediaCardView(card(Mode.YOUTUBE), Aspect.LANDSCAPE, onClick = {}, modifier = Modifier.testTag("yt"))
                        MediaCardView(card(Mode.BILI), Aspect.LANDSCAPE, onClick = {}, modifier = Modifier.testTag("bili"))
                    }
                }
            }
        }
        idle()
        assertTrue(compose.onNodeWithTag("yt").pixelsLike(YouTubeProgressRed) > 200)
        assertEquals(0, compose.onNodeWithTag("yt").pixelsLike(TvAccent))
        assertTrue(compose.onNodeWithTag("bili").pixelsLike(TvAccent) > 200)
        assertEquals(0, compose.onNodeWithTag("bili").pixelsLike(YouTubeProgressRed))
    }
}

/**
 * #758: 收藏 on a YouTube video opens 加入播放列表: 稍后观看 and the account's playlists, the ones holding
 * the video checked. A tap puts it in or takes it out of that playlist (folderId to the core), and a new
 * playlist is made holding it. Signed out, the sheet says so and 稍后观看 still works.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class YouTubePlaylists758Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val requests = CopyOnWriteArrayList<Triple<String, String, String>>()
    private lateinit var vm: AppViewModel

    /** GET /modes/youtube/folders answers this; null answers 401 need-login. */
    private var folders: String? = """{"folders":[
        {"id":"WL","title":"稍后观看","private":true,"contains":true},
        {"id":"PL1","title":"学习","private":false,"contains":false}
    ]}"""

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl!!
                val body = request.body.readUtf8()
                requests += Triple("${request.method} ${url.encodedPath}", url.query.orEmpty(), body)
                return when ("${request.method} ${url.encodedPath}") {
                    "GET /api/v1/modes/youtube/folders" -> folders?.let { MockResponse().addHeader("Connection", "close").setBody(it) }
                        ?: MockResponse().addHeader("Connection", "close").setResponseCode(401).setBody("""{"error":{"code":"need_login","message":"登录 YouTube 后选择播放列表","action":"login"}}""")
                    "POST /api/v1/modes/youtube/folders" -> {
                        val req = CoreJson.decodeFromString(CollectFolderCreate.serializer(), body)
                        MockResponse().addHeader("Connection", "close").setBody("""{"id":"PL9","title":"${req.title}","private":false,"contains":true}""")
                    }
                    "POST /api/v1/play/interact" -> {
                        val r = CoreJson.decodeFromString(InteractRequest.serializer(), body)
                        MockResponse().addHeader("Connection", "close").setBody("""{"canCollect":true,"collected":${r.on}}""")
                    }
                    "PUT /api/v1/settings" -> MockResponse().addHeader("Connection", "close").setBody(body)
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        await { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        server.shutdown()
    }

    private fun await(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun sent(call: String) = requests.filter { it.first == call }
    private fun interactions() = sent("POST /api/v1/play/interact").map { CoreJson.decodeFromString(InteractRequest.serializer(), it.third) }

    /** The YouTube video "vid0" playing in the long player, 稍后观看 already holding it. */
    private fun play(tv: Boolean) {
        compose.runMain {
            vm.selectMode(Mode.YOUTUBE)
            vm.intent(UiIntent.PlayLong(live = false))
            val s = PlaySession("p", Mode.YOUTUBE, "vid0", title = "硬件流水线", streamUrl = server.url("/v.mp4").toString(), actions = PlayActions(canCollect = true, collected = folders != null))
            vm.playback.applyOpenedState(s, PlayRequest(Mode.YOUTUBE, "vid0"), startAtSec = 0)
        }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides tv) { AppRoot(vm) } }
        compose.idleMain()
    }

    private fun row(title: String) = compose.onNode(isToggleable() and hasText(title))

    @Test fun phonePicksPlaylistsAndMakesANewOneHoldingTheVideo() {
        play(tv = false)
        compose.onNodeWithText("已收藏").performClick()
        await { vm.collectFolderPicker?.folders is Load.Ready }
        assertEquals(ModalKind.COLLECT_FOLDERS, (vm.remote as RemoteState.Modal).kind)
        assertEquals("id=vid0", sent("GET /api/v1/modes/youtube/folders").single().second)
        compose.onNodeWithText("加入播放列表").assertExists()
        row("稍后观看").assertIsOn()
        row("学习").assertIsOff()

        row("学习").performClick()
        await { interactions().size == 1 && vm.collectFolderPicker?.pending.isNullOrEmpty() }
        assertEquals(InteractRequest(Mode.YOUTUBE, "vid0", InteractAction.COLLECT, true, folderId = "PL1"), interactions().single())
        row("学习").assertIsOn()
        assertEquals("已加入「学习」", vm.toast?.message)
        assertEquals("a playlist leaves the player's 稍后观看 alone", true, vm.playback.session?.actions?.collected)

        row("稍后观看").performClick()
        await { interactions().size == 2 && vm.playback.session?.actions?.collected == false }
        assertEquals(InteractRequest(Mode.YOUTUBE, "vid0", InteractAction.COLLECT, false, folderId = "WL"), interactions().last())
        row("稍后观看").assertIsOff()
        assertEquals("已从「稍后观看」移除", vm.toast?.message)

        compose.onNodeWithText("新建播放列表").performClick()
        compose.onNode(hasSetTextAction()).performTextInput("周末看")
        compose.onNodeWithText("新建").performClick()
        await { sent("POST /api/v1/modes/youtube/folders").isNotEmpty() && !vm.collectFolderPicker!!.creating }
        val made = CoreJson.decodeFromString(CollectFolderCreate.serializer(), sent("POST /api/v1/modes/youtube/folders").single().third)
        assertEquals(CollectFolderCreate("周末看", id = "vid0"), made)
        row("周末看").assertIsOn()
        assertEquals("已新建「周末看」并加入", vm.toast?.message)

        compose.runMain { vm.closeModal() }
        await { vm.remote is RemoteState.LongPlayer }
        assertNull(vm.collectFolderPicker)
    }

    @Test fun signedOutTheSheetSaysSoAndWatchLaterStillWorks() {
        folders = null
        play(tv = false)
        compose.onNodeWithText("收藏").performClick()
        await { vm.collectFolderPicker?.folders is Load.Failed }
        compose.onNodeWithText("登录 YouTube 后选择播放列表", substring = true).assertExists()
        compose.onNodeWithText("新建播放列表").assertDoesNotExist()
        row("稍后观看").assertIsOff()

        row("稍后观看").performClick()
        await { vm.playback.session?.actions?.collected == true && interactions().isNotEmpty() }
        assertEquals(InteractRequest(Mode.YOUTUBE, "vid0", InteractAction.COLLECT, true), interactions().single())
        assertNull("a plain collect names no playlist", interactions().single().folderId)
        row("稍后观看").assertIsOn()
    }

    @Test fun aFailedChangePutsTheCheckBackAndSaysWhy() {
        play(tv = false)
        server.dispatcher = object : Dispatcher() {
            val inner = server.dispatcher
            override fun dispatch(request: RecordedRequest): MockResponse =
                if (request.requestUrl!!.encodedPath == "/api/v1/play/interact") {
                    MockResponse().addHeader("Connection", "close").setResponseCode(500).setBody("""{"error":{"code":"upstream","message":"YouTube 拒绝了请求"}}""")
                } else inner.dispatch(request)
        }
        compose.runMain { vm.collectFromPlayer() }
        await { vm.collectFolderPicker?.folders is Load.Ready }
        row("学习").performClick()
        await { vm.collectFolderPicker?.pending.isNullOrEmpty() && vm.toast?.message?.startsWith("加入「学习」失败") == true }
        row("学习").assertIsOff()
        assertEquals("加入「学习」失败：YouTube 拒绝了请求", vm.toast?.message)
    }

    @Test fun tvPicksAPlaylistFromItsDialog() {
        play(tv = true)
        compose.runMain { vm.collectFromPlayer() }
        await { vm.collectFolderPicker?.folders is Load.Ready }
        compose.onNodeWithText("加入播放列表").assertExists()
        // A pill leads with a drawn + when the playlist does not hold the video, a drawn ✓ when it does.
        compose.onNodeWithText("稍后观看 · 私享").assertExists()
        compose.onNodeWithText("学习").performClick()
        await { interactions().isNotEmpty() && vm.collectFolderPicker?.pending.isNullOrEmpty() }
        assertEquals(InteractRequest(Mode.YOUTUBE, "vid0", InteractAction.COLLECT, true, folderId = "PL1"), interactions().single())
        val folders = (vm.collectFolderPicker?.folders as Load.Ready).value
        assertTrue(folders.single { it.title == "学习" }.contains)
        compose.onNodeWithText("学习").assertExists()
    }

    @Test fun otherModesKeepTheirOneTapCollect() {
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            val s = PlaySession("p", Mode.BILI, "BV1", streamUrl = server.url("/v.mp4").toString(), actions = PlayActions(canCollect = true))
            vm.playback.applyOpenedState(s, PlayRequest(Mode.BILI, "BV1"), startAtSec = 0)
            vm.collectFromPlayer()
        }
        await { vm.playback.session?.actions?.collected == true && interactions().isNotEmpty() }
        assertNull(vm.collectFolderPicker)
        assertTrue(sent("GET /api/v1/modes/bili/folders").isEmpty())
        assertEquals(InteractRequest(Mode.BILI, "BV1", InteractAction.COLLECT, true), interactions().single())
    }
}
