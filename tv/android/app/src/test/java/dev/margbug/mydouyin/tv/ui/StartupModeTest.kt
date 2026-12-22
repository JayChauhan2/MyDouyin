package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreStart
import dev.margbug.mydouyin.tv.core.Mode
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.cancel
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class StartupModeTest {
    @get:Rule val compose = createComposeRule()

    @Test
    fun phoneWaitsForSettingsAndIgnoresLastMode() {
        assertBiliStartup(isTv = false, delayedPath = "settings", settings = """{"defaultMode":"bili"}""")
    }

    @Test
    fun tvWaitsForModesAndFallsBackToFirstVisiblePlatform() {
        assertBiliStartup(
            isTv = true,
            delayedPath = "modes",
            settings = """{"defaultMode":"tvbox","hiddenModes":["tvbox"]}""",
        )
    }

    private fun assertBiliStartup(isTv: Boolean, delayedPath: String, settings: String) {
        val app = RuntimeEnvironment.getApplication()
        app.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().putString("lastMode", "youtube").apply()
        val releaseResponse = CountDownLatch(1)
        val paths = CopyOnWriteArrayList<String>()
        MockWebServer().use { server ->
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    val path = request.requestUrl!!.encodedPath.removePrefix("/api/v1/")
                    paths.add(path)
                    if (path == delayedPath) releaseResponse.await(10, TimeUnit.SECONDS)
                    val body = when (path) {
                        "settings" -> settings
                        "modes" -> """{"modes":[{"id":"tvbox"},{"id":"bili"},{"id":"youtube"}]}"""
                        "modes/bili/channels" -> """{"channels":[{"id":"home","title":"首页"}]}"""
                        else -> "{}"
                    }
                    return MockResponse().addHeader("Connection", "close").setBody(body)
                }
            }
            val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString())
            val vm = AppViewModel(app, startRuntime = { _, _ -> CoreStart.Ready(endpoint) })
            try {
                compose.setContent { CompositionLocalProvider(LocalIsTv provides isTv) { AppRoot(vm) } }
                compose.waitUntil(60_000) {
                    ShadowLooper.idleMainLooper()
                    "settings" in paths && "modes" in paths
                }
                assertEquals(CoreUi.Starting, vm.core)
                compose.onNodeWithText("影视").assertDoesNotExist()
                releaseResponse.countDown()
                compose.waitUntil(60_000) {
                    ShadowLooper.idleMainLooper()
                    vm.core == CoreUi.Ready
                }
                assertEquals(Mode.BILI, vm.mode)
                compose.waitUntil(60_000) {
                    ShadowLooper.idleMainLooper()
                    vm.feeds["bili/home"]?.load is Load.Ready
                }
                compose.waitForIdle()
                assertEquals(
                    listOf("modes/bili/channels", "modes/bili/feed"),
                    paths.filter { it.startsWith("modes/") || it.startsWith("tvbox/") },
                )
            } finally {
                releaseResponse.countDown()
                vm.viewModelScope.cancel()
            }
        }
    }
}
