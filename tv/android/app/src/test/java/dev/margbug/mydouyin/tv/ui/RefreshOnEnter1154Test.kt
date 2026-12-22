package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.Mode
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #1154: 进入时刷新 has 抖音 load its feed again each time it is switched back to; off, the feed kept is shown. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class RefreshOnEnter1154Test {

    private lateinit var server: MockWebServer
    private val feedLoads = ConcurrentHashMap<String, AtomicInteger>()

    @Before
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                val channels = Regex("/api/v1/modes/(\\w+)/channels").matchEntire(path)
                val feed = Regex("/api/v1/modes/(\\w+)/feed").matchEntire(path)
                return when {
                    channels != null -> MockResponse().addHeader("Connection", "close").setBody("""{"channels":[{"id":"recommend","title":"推荐","kind":"grid"}]}""")
                    feed != null -> {
                        val mode = feed.groupValues[1]
                        val n = feedLoads.getOrPut(mode) { AtomicInteger() }.incrementAndGet()
                        MockResponse().addHeader("Connection", "close").setBody("""{"items":[{"source":"$mode","id":"$mode-$n","title":"第 $n 批"}]}""")
                    }
                    path == "/api/v1/settings" && request.method == "PUT" -> MockResponse().addHeader("Connection", "close").setBody(request.body.readUtf8())
                    path == "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setBody("""{"modes":{}}""")
                    path == "/api/v1/update" -> MockResponse().addHeader("Connection", "close").setBody("""{"current":"0.3.0","latest":"0.3.0","newer":false}""")
                    path == "/api/v1/companion/status" -> MockResponse().addHeader("Connection", "close").setBody("""{"paired":false,"online":false}""")
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun readyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val sleepScope = TestScope(StandardTestDispatcher())
        val vm = AppViewModel(app, sleepScope = sleepScope, sleepClockMs = { sleepScope.testScheduler.currentTime })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t", remoteWebUrl = "http://192.168.1.50:43218/")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        return vm
    }

    private fun await(what: String, cond: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!cond()) {
            check(System.currentTimeMillis() < deadline) { "timed out waiting for $what" }
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
    }

    private fun shownId(vm: AppViewModel, m: Mode): String? =
        vm.feeds[vm.feedKey(m, "recommend")]?.load?.valueOrNull?.items?.firstOrNull()?.id

    /** Into 抖音, out to B 站 and back; the id 抖音's 推荐 shows after coming back. */
    private fun visitDouyinTwice(vm: AppViewModel): String? {
        vm.selectMode(Mode.DOUYIN)
        await("抖音's first feed") { shownId(vm, Mode.DOUYIN) == "douyin-1" }
        vm.selectMode(Mode.BILI)
        await("B 站's feed") { shownId(vm, Mode.BILI) != null }
        vm.selectMode(Mode.DOUYIN)
        await("抖音's channels") { vm.channelId == "recommend" && vm.feeds[vm.feedKey(Mode.DOUYIN, "recommend")]?.load is Load.Ready }
        Thread.sleep(100)
        ShadowLooper.idleMainLooper()
        return shownId(vm, Mode.DOUYIN)
    }

    @Test
    fun offTheFeedKeptFromTheLastVisitShowsAgain() {
        val vm = readyVm()
        assertEquals("douyin-1", visitDouyinTwice(vm))
        assertEquals(1, feedLoads["douyin"]?.get())
    }

    @Test
    fun onEachVisitLoadsTheFeedOnceMore() {
        val vm = readyVm()
        vm.updateSettings { it.copy(refreshOnEnter = true) }
        await("the setting saved") { vm.settings.refreshOnEnter }
        assertEquals("douyin-2", visitDouyinTwice(vm))
        assertEquals("one load per visit", 2, feedLoads["douyin"]?.get())
        // Staying in 抖音 does not load it again.
        vm.selectMode(Mode.DOUYIN)
        Thread.sleep(100)
        ShadowLooper.idleMainLooper()
        assertEquals(2, feedLoads["douyin"]?.get())
    }
}
