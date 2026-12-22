package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.RemoteState
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class HongguoCloudSyncTest {

    private lateinit var server: MockWebServer
    private val signedIn = AtomicBoolean(true)
    private val syncCalls = AtomicInteger(0)
    private val historyCalls = AtomicInteger(0)
    private val deletedReservations = CopyOnWriteArrayList<Triple<String, String, String>>()

    private val cloudCard = MediaCard(
        source = Mode.HONGGUO,
        id = "7300001",
        title = "跨设备短剧",
        subtitle = "看到第30集",
        episode = 30,
        progressSec = 47,
        isVertical = true,
    )

    @Before
    fun setUp() {
        signedIn.set(true)
        syncCalls.set(0)
        historyCalls.set(0)
        deletedReservations.clear()
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when (url.encodedPath) {
                    "/api/v1/auth/status" -> jsonResponse(
                        CoreJson.encodeToString(
                            AuthStatus(
                                modes = mapOf(
                                    Mode.HONGGUO.id to AuthModeStatus(
                                        signedIn = signedIn.get(),
                                        account = "测试号",
                                    ),
                                ),
                            ),
                        ),
                    )
                    "/api/v1/hongguo/sync" -> {
                        syncCalls.incrementAndGet()
                        jsonResponse("""{"ok":true}""")
                    }
                    "/api/v1/hongguo/reservations" -> {
                        if (request.method == "DELETE") {
                            deletedReservations.add(
                                Triple(
                                    url.queryParameter("itemId").orEmpty(),
                                    url.queryParameter("seriesId").orEmpty(),
                                    url.queryParameter("online").orEmpty(),
                                ),
                            )
                            jsonResponse("""{"ok":true}""")
                        } else {
                            MockResponse().addHeader("Connection", "close").setResponseCode(405)
                        }
                    }
                    "/api/v1/modes/hongguo/feed" -> {
                        jsonResponse(CoreJson.encodeToString(FeedPage(items = listOf(cloudCard))))
                    }
                    "/api/v1/hub/history" -> {
                        historyCalls.incrementAndGet()
                        jsonResponse(
                            buildJsonObject {
                                put("items", CoreJson.parseToJsonElement(CoreJson.encodeToString(listOf(cloudCard))))
                            }.toString(),
                        )
                    }
                    else -> MockResponse().addHeader("Connection", "close").setResponseCode(404)
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
        ShadowLooper.idleMainLooper()
    }

    private fun jsonResponse(body: String): MockResponse =
        MockResponse().addHeader("Connection", "close").setResponseCode(200).addHeader("Content-Type", "application/json").setBody(body)

    private fun createReadyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "test-token")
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

    private fun waitUntil(timeoutMs: Long = 60_000, predicate: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (!predicate() && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        assertTrue("timed out waiting for expected state", predicate())
    }

    @Test
    fun onResumedSyncsHongguoCloudWithDebounceAndUpdatesHistory() {
        var nowMs = 100_000L
        val vm = createReadyVm()
        vm.cloudSyncClockMs = { nowMs }

        // First onResumed syncs Hongguo cloud and refreshes unified history.
        vm.onResumed()
        waitUntil { syncCalls.get() == 1 && vm.history.valueOrNull?.any { it.id == "7300001" } == true }
        assertEquals(1, historyCalls.get())

        // Another onResumed 10s later is debounced.
        nowMs += 10_000L
        vm.onResumed()
        Thread.sleep(100)
        ShadowLooper.idleMainLooper()
        assertEquals(1, syncCalls.get())

        // After the 45s debounce window, onResumed triggers a fresh cloud sync.
        nowMs += AppViewModel.HONGGUO_CLOUD_SYNC_DEBOUNCE_MS
        vm.onResumed()
        waitUntil { syncCalls.get() == 2 && historyCalls.get() == 2 }
    }

    @Test
    fun onResumedSkipsCloudPullWhenHongguoSignedOut() {
        signedIn.set(false)
        val vm = createReadyVm()
        vm.cloudSyncClockMs = { 10_000L }

        vm.onResumed()
        Thread.sleep(150)
        ShadowLooper.idleMainLooper()
        assertEquals(0, syncCalls.get())
        assertEquals(0, historyCalls.get())
    }

    @Test
    fun deleteHongguoReservationRemovesCardAndContextMenuOffersAction() {
        val vm = createReadyVm()
        val onlineCard = MediaCard(
            source = Mode.HONGGUO,
            id = "7300010",
            title = "看完的新季",
            badge = "已上线",
            subtitle = "已看完",
            extra = buildJsonObject {
                put("isReservation", true)
                put("reservationOnline", true)
                put("subscribeItemId", "990010")
            },
        )
        val upcomingCard = MediaCard(
            source = Mode.HONGGUO,
            id = "reservation:990011",
            title = "待播新季",
            badge = "已预约",
            extra = buildJsonObject {
                put("isReservation", true)
                put("reservationOnline", false)
                put("subscribeItemId", "990011")
                put("reservationOnly", true)
            },
        )
        val key = vm.feedKey(Mode.HONGGUO, "track")
        vm.feeds[key] = FeedState(
            load = Load.Ready(FeedPage(items = listOf(onlineCard, upcomingCard))),
            filter = mapOf("track" to "reservations"),
        )

        // Context menu on upcoming reservation omits unplayable Play/Detail and offers 取消预约.
        vm.onCardFocused(upcomingCard, "$key/grid/1", listOf(onlineCard, upcomingCard), key)
        val upcomingMenu = buildContextMenu(vm, RemoteState.BrowseContent)
        assertFalse(upcomingMenu.actions.any { it.id == "play" || it.id == "detail" })
        assertTrue(upcomingMenu.actions.any { it.id == "delete_hongguo_reservation" && it.label == "取消预约" })

        // Context menu on online reservation offers Play/Detail plus 从「已上线」移除.
        vm.onCardFocused(onlineCard, "$key/grid/0", listOf(onlineCard, upcomingCard), key)
        val onlineMenu = buildContextMenu(vm, RemoteState.BrowseContent)
        assertTrue(onlineMenu.actions.any { it.id == "play" })
        val removeAction = onlineMenu.actions.first { it.id == "delete_hongguo_reservation" }
        assertEquals("从「已上线」移除", removeAction.label)

        // Triggering delete sends DELETE /api/v1/hongguo/reservations and drops the card from the feed.
        vm.deleteHongguoReservation(onlineCard)
        waitUntil { deletedReservations.size == 1 && vm.feeds[key]?.load?.valueOrNull?.items?.none { it.id == onlineCard.id } == true }
        assertEquals(Triple("990010", "7300010", "true"), deletedReservations[0])
    }
}
