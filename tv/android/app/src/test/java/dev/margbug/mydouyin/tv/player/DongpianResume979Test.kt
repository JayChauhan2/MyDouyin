package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.runMain
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.ProgressReport
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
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

/**
 * #979: a 懂片帝 series found again by search opens at the episode and second it was left at, and closing
 * the player puts it in 继续观看 at once.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class DongpianResume979Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    // What 懂片帝's search answers: no episode named, none counted.
    private val searched = MediaCard(Mode.DONGPIAN, "av_fanren_s1", title = "凡人修仙传")
    private val episodes = listOf(Episode(0, "av_tok_101|av_ep_101"), Episode(1, "av_tok_102|av_ep_102"))
    private val plays = CopyOnWriteArrayList<PlayRequest>()
    private val calls = CopyOnWriteArrayList<String>()
    private val reports = CopyOnWriteArrayList<ProgressReport>()

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                calls += "${request.method} ${url.encodedPath}"
                val body = when (url.encodedPath) {
                    "/api/v1/modes/dongpian/detail" -> CoreJson.encodeToString(Detail(
                        card = searched.copy(totalEpisodes = 2),
                        routes = listOf(Route("auto", episodes = episodes), Route("bytevod-lv5", episodes = episodes)),
                        resumeRouteId = "bytevod-lv5", resumeEpisodeIndex = 1, resumePositionSec = 315,
                    ))
                    "/api/v1/play" -> {
                        val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                        plays += req
                        CoreJson.encodeToString(PlaySession(
                            "session-${req.episodeIndex}", req.source, req.id, durationSec = 1440,
                            currentEpisodeIndex = req.episodeIndex, episodes = episodes,
                            streamUrl = url.resolve("/video.mp4").toString(),
                        ))
                    }
                    "/api/v1/play/progress" -> {
                        reports += CoreJson.decodeFromString<ProgressReport>(request.body.readUtf8())
                        "{}"
                    }
                    "/api/v1/hub/history" -> {
                        val last = reports.lastOrNull()
                        if (last == null) "{\"items\":[]}" else "{\"items\":[${CoreJson.encodeToString(last.card)}]}"
                    }
                    else -> "{}"
                }
                return MockResponse().setBody(body)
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
    }

    @After fun tearDown() {
        vm.viewModelScope.cancel()
        vm.playback.close()
        vm.client?.http?.connectionPool?.evictAll()
        server.shutdown()
    }

    private fun await(condition: () -> Boolean) = compose.awaitMain { condition() }

    @Test fun aSearchedSeriesOpensWhereItWasLeftAndShowsInContinueWatchingOnClose() {
        compose.runMain { vm.openCardForPhone(searched) }
        await { vm.playback.session?.currentEpisodeIndex == 1 }
        val play = plays.single()
        assertEquals(1, play.episodeIndex)
        assertEquals("bytevod-lv5", play.routeId)
        assertEquals("av_tok_102|av_ep_102", play.episodeId)
        assertEquals(315_000L, vm.playback.positionMs())
        assertTrue(calls.indexOf("GET /api/v1/modes/dongpian/detail") < calls.indexOf("POST /api/v1/play"))

        compose.runMain { vm.intent(UiIntent.ClosePlayer) }
        await { vm.history.valueOrNull?.firstOrNull()?.id == "av_fanren_s1" }
        val shown = vm.history.valueOrNull!!.first()
        assertEquals(Mode.DONGPIAN, shown.source)
        assertEquals(2, shown.episode)
        assertEquals(315, shown.progressSec)
        // The list was asked for only after the closing report landed.
        assertTrue(calls.lastIndexOf("POST /api/v1/play/progress") < calls.lastIndexOf("GET /api/v1/hub/history"))
    }
}
