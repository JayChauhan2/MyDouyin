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
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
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
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class HongguoResumeTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    private val card = MediaCard(Mode.HONGGUO, "843", episode = 1, progressSec = 12, durationSec = 90, totalEpisodes = 2)
    private val episodes = listOf(Episode(0, "one"), Episode(1, "two"))
    private val reports = CopyOnWriteArrayList<ProgressReport>()

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val latest = reports.lastOrNull()?.card ?: card
                val body = when (url.encodedPath) {
                    "/api/v1/play" -> {
                        val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                        val saved = reports.lastOrNull { it.episodeIndex == req.episodeIndex }?.positionSec
                        CoreJson.encodeToString(PlaySession(
                            "session-${req.episodeIndex}", req.source, req.id, isVertical = true, durationSec = 90,
                            currentEpisodeIndex = req.episodeIndex, episodes = episodes,
                            resumePositionSec = saved ?: if (req.episodeIndex == 0) 12 else 28,
                            streamUrl = url.resolve("/video.mp4").toString(),
                        ))
                    }
                    "/api/v1/play/progress" -> {
                        reports += CoreJson.decodeFromString<ProgressReport>(request.body.readUtf8())
                        "{}"
                    }
                    "/api/v1/hub/history" -> "{\"items\":[${CoreJson.encodeToString(latest)}]}"
                    "/api/v1/modes/hongguo/detail" -> CoreJson.encodeToString(Detail(
                        card = latest, routes = listOf(Route("route-0", episodes = episodes)),
                        resumeEpisodeIndex = latest.episode - 1, resumePositionSec = latest.progressSec,
                    ))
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

    @Test fun swipeResumesEachEpisodeAndReportsTheOutgoingOne() {
        compose.runMain { vm.openCard(card) }
        await { vm.playback.session?.currentEpisodeIndex == 0 }
        assertEquals(12_000L, vm.playback.positionMs())
        compose.runMain { vm.onKey(KeyInput(RemoteKey.DOWN)) }
        await { vm.playback.session?.currentEpisodeIndex == 1 && reports.isNotEmpty() }
        assertEquals(12, reports.first().positionSec)
        assertEquals(28_000L, vm.playback.positionMs())
        compose.runMain { vm.onKey(KeyInput(RemoteKey.UP)) }
        await { vm.playback.session?.currentEpisodeIndex == 0 }
        assertEquals(12_000L, vm.playback.positionMs())
    }

    @Test fun closingAfterEpisodeChangeRefreshesContinueWatchingAndDetail() {
        compose.runMain { vm.refreshHistory(); vm.openDetail(card) }
        await { vm.history.valueOrNull?.firstOrNull() == card && vm.detail?.load?.valueOrNull != null }
        compose.runMain { vm.playFromDetail(0, resume = true) }
        await { vm.playback.session?.currentEpisodeIndex == 0 }
        compose.runMain { vm.playEpisode(1) }
        await { vm.playback.session?.currentEpisodeIndex == 1 }
        compose.runMain { vm.playback.seekTo(43_000) }
        await { reports.any { it.episodeIndex == 1 && it.positionSec == 43 && it.flush } }
        val second = reports.last()
        assertEquals("two", second.episodeId)
        assertEquals(90, second.durationSec)
        assertEquals(2, second.card.episode)
        compose.runMain { vm.intent(UiIntent.ClosePlayer) }
        await { vm.history.valueOrNull?.firstOrNull()?.progressSec == 43 && vm.detail?.load?.valueOrNull?.resumePositionSec == 43 }
        val latest = vm.history.valueOrNull!!.first()
        assertEquals(2, latest.episode)
        assertEquals(1, vm.detail!!.load.valueOrNull!!.resumeEpisodeIndex)
        compose.runMain { vm.openCard(latest) }
        await { vm.playback.session?.currentEpisodeIndex == 1 }
        assertEquals(43_000L, vm.playback.positionMs())
    }
}
