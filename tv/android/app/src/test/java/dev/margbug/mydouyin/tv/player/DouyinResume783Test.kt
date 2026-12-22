package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.runMain
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.ProgressReport
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import java.util.concurrent.ConcurrentHashMap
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

/**
 * A Douyin video opened from 观看历史 starts where its progress bar says, and one swiped away from
 * and back to goes on from there too, its saved progress never sent back as zero (#783).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class DouyinResume783Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel

    /** Where core's watch history says each video stopped, as its play sessions hand back. */
    private val saved = ConcurrentHashMap<String, Int>()
    private val reports = CopyOnWriteArrayList<ProgressReport>()

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val response = MockResponse()
                return when (url.encodedPath) {
                    "/api/v1/play" -> {
                        val id = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8()).id
                        val s = PlaySession(
                            "session-$id", Mode.DOUYIN, id, isVertical = true, durationSec = 90,
                            resumePositionSec = saved[id] ?: 0, streamUrl = url.resolve("/video.mp4").toString(),
                        )
                        response.setBody(CoreJson.encodeToString(s))
                    }
                    "/api/v1/play/progress" -> {
                        val r = CoreJson.decodeFromString<ProgressReport>(request.body.readUtf8())
                        reports += r
                        if (r.positionSec > 0) saved[r.id] = r.positionSec
                        response.setBody("{}")
                    }
                    else -> response.setBody("{}")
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

    private fun playing(id: String) = vm.playback.session?.id == id && !vm.playback.switching

    @Test fun historyOpenAndSwipeBackResumeWithoutZeroingProgress() {
        saved["a"] = 40
        val history = listOf(
            MediaCard(Mode.DOUYIN, "a", durationSec = 90, progressSec = 40, isVertical = true),
            MediaCard(Mode.DOUYIN, "b", durationSec = 90, isVertical = true),
        )
        compose.runMain { vm.openCard(history[0], history) }
        await { playing("a") }
        assertEquals("opened from 观看历史", 40_000L, vm.playback.positionMs())

        compose.runMain { vm.onKey(KeyInput(RemoteKey.DOWN)) }
        await { playing("b") && reports.any { it.id == "a" } }
        assertEquals("swiping away reports where it stopped", listOf(40), reports.filter { it.id == "a" }.map { it.positionSec })

        compose.runMain { vm.onKey(KeyInput(RemoteKey.UP)) }
        await { playing("a") }
        assertEquals("swiped back", 40_000L, vm.playback.positionMs())
    }
}
