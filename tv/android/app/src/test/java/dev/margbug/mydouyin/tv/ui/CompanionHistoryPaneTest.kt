package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.ActivateCompanionRequest
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicReference
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-xhdpi")
class CompanionHistoryPaneTest {

    @get:Rule
    val composeRule = createComposeRule()

    private lateinit var server: MockWebServer
    private val activatedIds = CopyOnWriteArrayList<String>()
    private val removedIds = CopyOnWriteArrayList<String>()
    private val statusJson = AtomicReference(INITIAL_STATUS)

    @Before
    fun setUp() {
        activatedIds.clear()
        removedIds.clear()
        statusJson.set(INITIAL_STATUS)
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    request.method == "GET" && path == "/api/v1/companion/status" ->
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(statusJson.get())
                    request.method == "POST" && path == "/api/v1/companion/activate" -> {
                        val req = CoreJson.decodeFromString(ActivateCompanionRequest.serializer(), request.body.readUtf8())
                        activatedIds.add(req.peerId)
                        statusJson.set(AFTER_SWITCH_STATUS)
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                            """{"ok":true,"peerId":"${req.peerId}","peerName":"书房电脑","online":false,"appliedSnapshot":true,"lastSyncAt":"2026-12-02T10:00:00Z"}""",
                        )
                    }
                    request.method == "DELETE" && path.startsWith("/api/v1/companion/saved/") -> {
                        val id = path.removePrefix("/api/v1/companion/saved/")
                        removedIds.add(id)
                        statusJson.set(AFTER_REMOVE_STATUS)
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"ok":true}""")
                    }
                    request.method == "GET" && path == "/api/v1/companion/discover" ->
                        MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(
                            """{"peers":[{"id":"peer-pc","name":"书房电脑","host":"192.168.1.10","port":43220,"ver":"1"}]}""",
                        )
                    path == "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":{}}""")
                    path == "/api/v1/modes" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"modes":[]}""")
                    path == "/api/v1/tvbox/sources" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"subscriptions":[],"disks":[],"lives":[],"activeSubId":"","tmdbKey":""}""")
                    path == "/api/v1/settings" -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("""{"theme":"dark","defaultMode":"tvbox"}""")
                    else -> MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody("{}")
                }
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    private fun createViewModel(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) {
            app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        }
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        val initDeadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < initDeadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        val endpoint = CoreEndpoint(server.url("/").toString().trimEnd('/'), "tok")
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(endpoint))
        }
        vm.showPage(Page.COMPANION)
        val loadDeadline = System.currentTimeMillis() + 60_000
        while (vm.companion.saved.isEmpty() && System.currentTimeMillis() < loadDeadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        return vm
    }

    @Test
    fun companionPaneRendersHistorySwitchesOfflineAndRemovesSavedEntry() {
        val vm = createViewModel()

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    CompanionPane(vm)
                }
            }
        }

        // Verify saved history section and online/offline snapshot badges (tablets use the touch companion page).
        composeRule.onNodeWithText("已保存设备").assertIsDisplayed()
        composeRule.onNodeWithText("2 台").assertIsDisplayed()
        composeRule.onNodeWithText("当前使用 · 在线").assertIsDisplayed()
        composeRule.onNodeWithText("离线可用缓存").performScrollTo().assertIsDisplayed()
        composeRule.onNodeWithText("192.168.1.10:43220 · 上次同步 2026-12-02T10:00:00Z · 已缓存 3 项配置").assertIsDisplayed()

        // Click 切换 on the offline saved companion.
        composeRule.onNodeWithText("切换").performScrollTo().performClick()
        val actDeadline = System.currentTimeMillis() + 60_000
        while ((activatedIds.isEmpty() || vm.companion.peerId != "peer-pc") && System.currentTimeMillis() < actDeadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        assertEquals(listOf("peer-pc"), activatedIds)
        assertEquals("已切换至 书房电脑（离线配置已生效）", vm.toast?.message)
        composeRule.waitForIdle()
        composeRule.onNodeWithText("当前使用 · 离线缓存").performScrollTo().assertIsDisplayed()

        // Click 移除 on the second entry (peer-nas).
        composeRule.onAllNodesWithText("移除")[1].performScrollTo().performClick()
        val delDeadline = System.currentTimeMillis() + 60_000
        while ((removedIds.isEmpty() || vm.companion.saved.size != 1) && System.currentTimeMillis() < delDeadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        assertEquals(listOf("peer-nas"), removedIds)
    }

    @Test
    fun clickingAlreadySavedDiscoveredPeerActivatesWithoutOpeningKeypad() {
        val vm = createViewModel()
        vm.discoverCompanions()
        val discoverDeadline = System.currentTimeMillis() + 60_000
        while (vm.peers !is Load.Ready && System.currentTimeMillis() < discoverDeadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }

        composeRule.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                Box(Modifier.size(960.dp, 540.dp)) {
                    CompanionPane(vm)
                }
            }
        }

        composeRule.onNodeWithText("点击切换").performScrollTo().assertIsDisplayed()
        composeRule.onNodeWithText("点击切换").performClick()

        val actDeadline = System.currentTimeMillis() + 60_000
        while (activatedIds.isEmpty() && System.currentTimeMillis() < actDeadline) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(20)
        }
        assertEquals(listOf("peer-pc"), activatedIds)
        assertNull("should activate directly without opening 6-digit PairingPad", vm.pairing)
    }

    companion object {
        private const val INITIAL_STATUS =
            """{"paired":true,"online":true,"peerId":"peer-nas","peerName":"MyDouyin NAS","host":"192.168.1.20","port":43220,"capabilities":["export"],"lastSyncAt":"2026-12-03T18:00:00Z","saved":[{"peerId":"peer-nas","peerName":"MyDouyin NAS","host":"192.168.1.20","port":43220,"version":"1","active":true,"online":true,"capabilities":["export"],"lastSyncAt":"2026-12-03T18:00:00Z","hasSnapshot":true,"snapshotFiles":2},{"peerId":"peer-pc","peerName":"书房电脑","host":"192.168.1.10","port":43220,"version":"1","active":false,"online":false,"capabilities":["handoff"],"lastSyncAt":"2026-12-02T10:00:00Z","hasSnapshot":true,"snapshotFiles":3}]}"""

        private const val AFTER_SWITCH_STATUS =
            """{"paired":true,"online":false,"peerId":"peer-pc","peerName":"书房电脑","host":"192.168.1.10","port":43220,"capabilities":["handoff"],"lastSyncAt":"2026-12-02T10:00:00Z","saved":[{"peerId":"peer-pc","peerName":"书房电脑","host":"192.168.1.10","port":43220,"version":"1","active":true,"online":false,"capabilities":["handoff"],"lastSyncAt":"2026-12-02T10:00:00Z","hasSnapshot":true,"snapshotFiles":3},{"peerId":"peer-nas","peerName":"MyDouyin NAS","host":"192.168.1.20","port":43220,"version":"1","active":false,"online":false,"capabilities":["export"],"lastSyncAt":"2026-12-03T18:00:00Z","hasSnapshot":true,"snapshotFiles":2}]}"""

        private const val AFTER_REMOVE_STATUS =
            """{"paired":true,"online":false,"peerId":"peer-pc","peerName":"书房电脑","host":"192.168.1.10","port":43220,"capabilities":["handoff"],"lastSyncAt":"2026-12-02T10:00:00Z","saved":[{"peerId":"peer-pc","peerName":"书房电脑","host":"192.168.1.10","port":43220,"version":"1","active":true,"online":false,"capabilities":["handoff"],"lastSyncAt":"2026-12-02T10:00:00Z","hasSnapshot":true,"snapshotFiles":3}]}"""
    }
}
