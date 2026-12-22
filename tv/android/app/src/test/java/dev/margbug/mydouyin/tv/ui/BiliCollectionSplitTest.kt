package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.core.RouteOption
import dev.margbug.mydouyin.tv.player.DrawerTab
import dev.margbug.mydouyin.tv.player.drawerEpisodes
import dev.margbug.mydouyin.tv.player.drawerTabs
import dev.margbug.mydouyin.tv.ui.phone.LongPickerTab
import dev.margbug.mydouyin.tv.ui.phone.biliPartsPicker
import dev.margbug.mydouyin.tv.ui.phone.longPickerTabs
import dev.margbug.mydouyin.tv.remote.UiIntent
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #699: a Bili video's 合集 shows on its own on the phone, beside 选集, never behind 线路. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class BiliCollectionSplitTest {
    @get:Rule
    val composeRule = createComposeRule()

    private val server = MockWebServer()
    private val plays = CopyOnWriteArrayList<PlayRequest>()
    private val collection = listOf(Episode(0, "BVa", "合集第一个"), Episode(1, "BVme", "本视频"), Episode(2, "BVc", "合集第三个"))
    private val parts = listOf(Episode(0, "11", "P1 上", ref = 11), Episode(1, "12", "P2 下", ref = 12))

    @Before
    fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = when (request.requestUrl?.encodedPath) {
                    "/api/v1/modes/bili/detail" -> CoreJson.encodeToString(
                        Detail(
                            card = MediaCard(Mode.BILI, "BVme", "本视频"),
                            routes = listOf(Route("route-0", "选集", parts.take(1)), Route("season", "合集·周更系列", collection)),
                        ),
                    )
                    "/api/v1/play" -> {
                        val req = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                        plays += req
                        CoreJson.encodeToString(PlaySession("s-${plays.size}", Mode.BILI, req.id, streamUrl = server.url("/v.mp4").toString()))
                    }
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() = server.shutdown()

    private fun session(partsPlaying: List<Episode>, collectionActive: Boolean = false) = PlaySession(
        sessionId = "bili", source = Mode.BILI, id = "BVme", streamUrl = server.url("/v.mp4").toString(),
        episodes = if (collectionActive) collection else partsPlaying,
        currentEpisodeIndex = if (collectionActive) 1 else 0,
        routes = listOf(
            RouteOption("route-0", "选集", active = !collectionActive, episodes = parts),
            RouteOption("season", "合集", active = collectionActive, episodes = if (collectionActive) emptyList() else collection),
        ),
    )

    @Test
    fun activeCollectionStillUsesTheInactivePartsRouteForThePhonePicker() {
        val inSeason = session(parts, collectionActive = true).let {
            it.copy(episodes = it.episodes.map { e -> if (e.id == "BVme") e.copy(ref = 12) else e })
        }
        val picker = biliPartsPicker(inSeason)
        assertEquals("route-0", picker.routeId)
        assertEquals(parts, picker.episodes)
        assertEquals(1, picker.currentIndex)
        assertTrue(LongPickerTab.EPISODES in longPickerTabs(inSeason))
    }

    @Test
    fun collectionGetsItsOwnTabBesidePartsWhicheverPlays() {
        val single = session(parts.take(1))
        assertEquals(listOf(DrawerTab.COLLECTION), drawerTabs(single).filter { it in setOf(DrawerTab.EPISODES, DrawerTab.COLLECTION, DrawerTab.ROUTES) })
        val list = drawerEpisodes(single, DrawerTab.COLLECTION)
        assertEquals(listOf(collection, 1, "season"), listOf(list.episodes, list.current, list.routeId))

        val both = session(parts)
        assertTrue(DrawerTab.EPISODES in drawerTabs(both) && DrawerTab.COLLECTION in drawerTabs(both) && DrawerTab.ROUTES !in drawerTabs(both))
        assertNull(drawerEpisodes(both, DrawerTab.EPISODES).routeId)

        // While the 合集 plays, 选集 still lists the 分P, the playing part found by CID.
        val inSeason = session(parts, collectionActive = true).let { it.copy(episodes = it.episodes.map { e -> if (e.id == "BVme") e.copy(ref = 12) else e }) }
        val partList = drawerEpisodes(inSeason, DrawerTab.EPISODES)
        assertEquals(listOf(parts, 1, "route-0"), listOf(partList.episodes, partList.current, partList.routeId))
        assertNull(drawerEpisodes(inSeason, DrawerTab.COLLECTION).routeId)

        // Other modes keep 线路.
        val tvbox = PlaySession("t", Mode.TVBOX, "x", streamUrl = "", routes = listOf(RouteOption("a", active = true), RouteOption("b", episodes = parts)))
        assertTrue(DrawerTab.ROUTES in drawerTabs(tvbox))
        assertFalse(DrawerTab.COLLECTION in drawerTabs(tvbox))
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

    private fun waitFor(predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!predicate() && System.currentTimeMillis() < deadline) {
            Thread.sleep(15)
            ShadowLooper.idleMainLooper()
            composeRule.waitForIdle()
        }
        assertTrue(predicate())
    }

    @Test
    fun touchPlayerOpensTheCollectionFromItsOwnPill() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle {
            vm.intent(UiIntent.PlayLong(live = false))
            vm.playback.applyOpenedState(session(parts.take(1)), PlayRequest(Mode.BILI, "BVme"), startAtSec = 0)
        }
        composeRule.onNode(hasText("线路", substring = true) and hasClickAction()).assertDoesNotExist()
        composeRule.onNode(hasText("合集 2/3") and hasClickAction()).performClick()
        composeRule.onNodeWithText("合集第三个").performClick()
        waitFor { plays.isNotEmpty() }
        val req = plays.single()
        assertEquals(listOf("BVme", "season", "BVc", "2"), listOf(req.id, req.routeId, req.episodeId, req.episodeIndex.toString()))
    }

    @Test
    fun detailPageShowsTheCollectionAsItsOwnSection() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle { vm.openDetail(MediaCard(Mode.BILI, "BVme", "本视频")) }
        waitFor { vm.detail?.load is Load.Ready }
        composeRule.onNodeWithText("合集 · 周更系列 · 共 3 个").assertExists()
        composeRule.onNodeWithText("播放线路").assertDoesNotExist()
        composeRule.onNodeWithText("2 · 正在看").assertExists()
        composeRule.onNodeWithText("合集第三个").performClick()
        waitFor { plays.isNotEmpty() }
        val req = plays.single()
        assertEquals(listOf("BVme", "season", "BVc", "2"), listOf(req.id, req.routeId, req.episodeId, req.episodeIndex.toString()))
    }
}
