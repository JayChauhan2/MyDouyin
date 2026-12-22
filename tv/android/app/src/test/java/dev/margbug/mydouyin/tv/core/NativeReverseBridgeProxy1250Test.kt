package dev.margbug.mydouyin.tv.core

import android.os.Looper
import java.time.Duration
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], shadows = [CountingWebView::class])
class NativeReverseBridgeProxy1250Test {

    private class RecordingProxy(
        private val supported: Boolean = true,
        private val onEvent: (String) -> Unit = {},
    ) : WebViewProxyController {
        val events = mutableListOf<String>()
        override fun isSupported() = supported
        override suspend fun setProxy(proxyUrl: String) { events.add("set:$proxyUrl"); onEvent("set:$proxyUrl") }
        override suspend fun clearProxy() { events.add("clear"); onEvent("clear") }
        override fun clearProxyAsync() { events.add("clearAsync"); onEvent("clearAsync") }
    }

    private fun <T> awaitMain(d: Deferred<T>): T {
        val deadline = System.currentTimeMillis() + 60_000
        while (!d.isCompleted && System.currentTimeMillis() < deadline) {
            shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(50))
            if (!d.isCompleted) Thread.sleep(5)
        }
        assertTrue("timed out awaiting main-looper coroutine", d.isCompleted)
        return d.getCompleted()
    }

    @Test
    fun webviewProxyLifecycleResetsOnlyOverseasAndAppliesBeforeEvalLoad() {
        CountingWebView.loads.clear()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined)
        val timeline = mutableListOf<String>()
        val proxy = RecordingProxy { timeline.add("$it|loads=${CountingWebView.loads.size}") }
        val bridge = NativeReverseBridge(RuntimeEnvironment.getApplication(), CoreClient(CoreEndpoint("http://127.0.0.1:1", "")), scope, proxy)
        fun send(f: String) = CoreJson.decodeFromString(BridgeResponse.serializer(), awaitMain(scope.async { bridge.handle(f) }))
        fun load(u: String) = awaitMain(scope.async { bridge.page(u, blank = false, localLogin = false) })

        assertTrue(send("""{"id":"e1","method":"webview.eval","params":{"url":"https://www.tiktok.com/explore","js":"1","timeoutMs":20,"proxyUrl":"http://127.0.0.1:41234"}}""").error.isNotEmpty())
        assertEquals(listOf("set:http://127.0.0.1:41234|loads=0"), timeline)
        assertEquals(listOf("https://www.tiktok.com/explore"), CountingWebView.loads.toList())
        assertEquals("", send("""{"id":"p1","method":"webview.proxy","params":{"proxyUrl":"http://127.0.0.1:41234","reset":false}}""").error)
        assertEquals(listOf("set:http://127.0.0.1:41234"), proxy.events)
        assertEquals("", send("""{"id":"p2","method":"webview.proxy","params":{"proxyUrl":"http://127.0.0.1:41234","reset":true}}""").error)
        load("https://www.tiktok.com/explore")
        assertEquals(2, CountingWebView.loads.size)

        CountingWebView.loads.clear()
        val douyin = "https://www.douyin.com/?recommend=1"
        load(douyin)
        assertEquals("", send("""{"id":"p3","method":"webview.proxy","params":{"proxyUrl":"","reset":true}}""").error)
        load(douyin)
        assertEquals(listOf(douyin), CountingWebView.loads.toList())
        assertEquals("", send("""{"id":"p4","method":"webview.proxy","params":{"proxyUrl":"http://127.0.0.1:45555","reset":false}}""").error)
        bridge.stop()
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(listOf("set:http://127.0.0.1:41234", "clear", "set:http://127.0.0.1:45555", "clearAsync"), proxy.events)

        val unsupported = RecordingProxy(supported = false)
        val oldBridge = NativeReverseBridge(RuntimeEnvironment.getApplication(), CoreClient(CoreEndpoint("http://127.0.0.1:1", "")), scope, unsupported)
        val uResp = CoreJson.decodeFromString(BridgeResponse.serializer(), awaitMain(scope.async {
            oldBridge.handle("""{"id":"u1","method":"webview.proxy","params":{"proxyUrl":"http://127.0.0.1:45555","reset":true}}""")
        }))
        assertEquals("", uResp.error)
        assertTrue(unsupported.events.isEmpty())
        oldBridge.stop()
        shadowOf(Looper.getMainLooper()).idle()
        scope.cancel()
    }
}
