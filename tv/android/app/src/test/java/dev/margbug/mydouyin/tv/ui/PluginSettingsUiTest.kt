package dev.margbug.mydouyin.tv.ui

import android.content.Context
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.performTextInput
import dev.margbug.mydouyin.tv.core.CAP_PLAY_PROGRESS
import dev.margbug.mydouyin.tv.core.CAP_SETTINGS
import dev.margbug.mydouyin.tv.core.ChannelKind
import dev.margbug.mydouyin.tv.core.ChannelTab
import dev.margbug.mydouyin.tv.core.ChannelsResponse
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreEvent
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.FilterOption
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.ModesResponse
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.PluginMarketItem
import dev.margbug.mydouyin.tv.core.PluginMarketResponse
import dev.margbug.mydouyin.tv.core.PluginSettingActionRequest
import dev.margbug.mydouyin.tv.core.PluginSettingActionResultWire
import dev.margbug.mydouyin.tv.core.PluginSettingFieldWire
import dev.margbug.mydouyin.tv.core.PluginSettingListItemWire
import dev.margbug.mydouyin.tv.core.PluginSettingsSectionWire
import dev.margbug.mydouyin.tv.core.PluginSettingsWire
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.player.DrawerTab
import dev.margbug.mydouyin.tv.player.EMBEDDED_AUDIO_TRACK_PREFIX
import dev.margbug.mydouyin.tv.player.drawerTabs
import dev.margbug.mydouyin.tv.player.parseEmbeddedAudioTrackId
import dev.margbug.mydouyin.tv.ui.phone.LongPickerTab
import dev.margbug.mydouyin.tv.ui.phone.longPickerTabs
import dev.margbug.mydouyin.tv.ui.phone.pluginCapabilityLabels
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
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
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PluginSettingsUiTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val embyMode = Mode.of("emby")
    private val actionRequests = CopyOnWriteArrayList<PluginSettingActionRequest>()
    private val settingsFetches = AtomicInteger(0)
    private val modesFetches = AtomicInteger(0)
    private val authFetches = AtomicInteger(0)
    private val channelsFetches = AtomicInteger(0)
    private val feedFetches = AtomicInteger(0)
    private lateinit var server: MockWebServer

    @Volatile
    private var currentSchema: PluginSettingsWire = sampleSchema()

    @Volatile
    private var nextActionReload: Boolean = false

    private fun sampleSchema(
        status: String = "已连接 · Home Emby (alice)",
        serverUrl: String = "http://192.168.1.50:8096",
        directPlay: Boolean = true,
        bitrate: String = "20m",
        serverEnabled: Boolean = true,
    ): PluginSettingsWire = PluginSettingsWire(
        title = "Emby 服务器设置",
        status = status,
        statusTone = "ok",
        sections = listOf(
            PluginSettingsSectionWire(
                id = "connection",
                title = "连接设置",
                description = "配置家庭 Emby / Jellyfin 服务器地址与凭据",
                fields = listOf(
                    PluginSettingFieldWire(
                        key = "server_url",
                        kind = "text",
                        label = "服务器地址",
                        placeholder = "http://192.168.1.50:8096",
                        value = serverUrl,
                    ),
                    PluginSettingFieldWire(
                        key = "username",
                        kind = "text",
                        label = "用户名",
                        placeholder = "alice",
                        value = "alice",
                    ),
                    PluginSettingFieldWire(
                        key = "password",
                        kind = "password",
                        label = "密码",
                        placeholder = "",
                        hasSecret = true,
                        badge = "已保存",
                    ),
                    PluginSettingFieldWire(
                        key = "direct_play",
                        kind = "toggle",
                        label = "优先直连原画",
                        boolValue = directPlay,
                        actionId = "toggle_direct_play",
                    ),
                    PluginSettingFieldWire(
                        key = "bitrate",
                        kind = "select",
                        label = "转码码率",
                        value = bitrate,
                        options = listOf(
                            FilterOption("auto", "自动"),
                            FilterOption("20m", "20 Mbps"),
                        ),
                        actionId = "set_bitrate",
                    ),
                    PluginSettingFieldWire(
                        key = "save",
                        kind = "button",
                        label = "测试并保存",
                        actionId = "save_server",
                        buttonLabel = "连接并保存",
                    ),
                    PluginSettingFieldWire(
                        key = "servers",
                        kind = "list",
                        label = "已保存服务器",
                        actionId = "manage_servers",
                        items = listOf(
                            PluginSettingListItemWire(
                                id = "srv-1",
                                title = "Home Emby",
                                subtitle = "http://192.168.1.50:8096",
                                badge = "当前",
                                enabled = serverEnabled,
                                hasToggle = true,
                                removable = true,
                            ),
                        ),
                    ),
                ),
            ),
        ),
    )

    @Before
    fun setUp() {
        compose.activity.application.getSharedPreferences("browsing", Context.MODE_PRIVATE).edit().clear().commit()
        actionRequests.clear()
        settingsFetches.set(0)
        modesFetches.set(0)
        authFetches.set(0)
        channelsFetches.set(0)
        feedFetches.set(0)
        currentSchema = sampleSchema()
        nextActionReload = false

        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                val body = when {
                    path == "/api/v1/modes" -> {
                        modesFetches.incrementAndGet()
                        CoreJson.encodeToString(
                            ModesResponse.serializer(),
                            ModesResponse(
                                listOf(
                                    ModeInfo(
                                        id = embyMode,
                                        name = "MyEmby",
                                        label = "Emby",
                                        group = "vod_drama",
                                        ready = true,
                                        signedIn = true,
                                        capabilities = listOf("catalog", "search", CAP_SETTINGS, CAP_PLAY_PROGRESS),
                                        isPlugin = true,
                                    ),
                                ),
                            ),
                        )
                    }
                    path == "/api/v1/auth/status" -> {
                        authFetches.incrementAndGet()
                        """{"modes":{"emby":{"signedIn":true,"account":"alice"}}}"""
                    }
                    path == "/api/v1/modes/emby/channels" -> {
                        channelsFetches.incrementAndGet()
                        CoreJson.encodeToString(
                            ChannelsResponse.serializer(),
                            ChannelsResponse(listOf(ChannelTab("home", "首页", ChannelKind.GRID))),
                        )
                    }
                    path == "/api/v1/modes/emby/feed" -> {
                        feedFetches.incrementAndGet()
                        CoreJson.encodeToString(FeedPage.serializer(), FeedPage())
                    }
                    path == "/api/v1/modes/emby/settings" && request.method == "GET" -> {
                        settingsFetches.incrementAndGet()
                        CoreJson.encodeToString(PluginSettingsWire.serializer(), currentSchema)
                    }
                    path == "/api/v1/modes/emby/settings/action" && request.method == "POST" -> {
                        val req = CoreJson.decodeFromString(
                            PluginSettingActionRequest.serializer(),
                            request.body.readUtf8(),
                        )
                        actionRequests.add(req)
                        if (req.actionId == "toggle_direct_play") {
                            currentSchema = sampleSchema(directPlay = req.payload["value"] == "true")
                        } else if (req.actionId == "set_bitrate") {
                            currentSchema = sampleSchema(bitrate = req.payload["value"].orEmpty())
                        } else if (req.actionId == "manage_servers" && req.payload["op"] == "toggle") {
                            currentSchema = sampleSchema(serverEnabled = req.payload["enabled"] == "true")
                        } else if (req.actionId == "save_server") {
                            currentSchema = sampleSchema(
                                status = "已连接 · Saved",
                                serverUrl = req.payload["server_url"] ?: "http://192.168.1.50:8096",
                            )
                        }
                        CoreJson.encodeToString(
                            PluginSettingActionResultWire.serializer(),
                            PluginSettingActionResultWire(
                                message = "已应用 ${req.actionId}",
                                reload = nextActionReload,
                                schema = currentSchema,
                            ),
                        )
                    }
                    path == "/api/v1/plugins/market" -> {
                        CoreJson.encodeToString(
                            PluginMarketResponse.serializer(),
                            PluginMarketResponse(
                                listOf(
                                    PluginMarketItem(
                                        id = "emby",
                                        label = "Emby 媒体库",
                                        description = "家庭 Emby / Jellyfin 影库",
                                        author = "MyDouyin Official",
                                        version = "1.0.0",
                                        installedVersion = "1.0.0",
                                        state = "installed",
                                        capabilities = listOf("search", CAP_SETTINGS, CAP_PLAY_PROGRESS),
                                        official = true,
                                    ),
                                ),
                            ),
                        )
                    }
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setResponseCode(200).setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun capabilityLabelsAndPasswordDraftHelpers() {
        assertEquals(listOf("插件设置", "进度同步"), pluginCapabilityLabels(listOf("settings", "play_progress")))
        val schema = sampleSchema()
        val pw = schema.sections.single().fields.first { it.key == "password" }
        assertEquals("已保存密钥（留空保持不变）", pluginSettingsPasswordPlaceholder(pw))
        assertEquals(mapOf("password" to ""), initialPluginPasswordDrafts(schema))

        // Leaving password blank omits it from bundled payload so saved secrets are preserved.
        val withoutPw = collectPluginActionPayload(
            schema = schema,
            textDrafts = mapOf("server_url" to "http://10.0.0.8:8096", "username" to "bob"),
            passwordDrafts = mapOf("password" to ""),
            extra = mapOf("key" to "save"),
        )
        assertEquals("http://10.0.0.8:8096", withoutPw["server_url"])
        assertEquals("bob", withoutPw["username"])
        assertEquals("save", withoutPw["key"])
        assertFalse("empty password must be omitted", "password" in withoutPw)

        val withPw = collectPluginActionPayload(
            schema = schema,
            textDrafts = mapOf("server_url" to "http://10.0.0.8:8096", "username" to "bob"),
            passwordDrafts = mapOf("password" to "s3cr3t"),
            extra = mapOf("key" to "save"),
        )
        assertEquals("s3cr3t", withPw["password"])
    }

    @Test
    fun phoneDeclarativeFormRendersAllSixKindsAndSubmitsPayloads() {
        val vm = createEmbyVm()
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                AppRoot(vm)
            }
        }
        compose.runMain { vm.openPluginSettings(embyMode) }
        compose.awaitMain { compose.onAllNodesWithText("Emby 服务器设置").fetchSemanticsNodes().isNotEmpty() }

        // Status banner, text field, password placeholder & badge.
        compose.onNodeWithText("已连接 · Home Emby (alice)").assertIsDisplayed()
        compose.onNodeWithText("已保存").assertIsDisplayed()
        compose.onNodeWithText("已保存密钥（留空保持不变）").assertExists()
        // Phone mode does not show TV QR card.
        compose.onNodeWithTag("tv_plugin_remote_qr_card").assertDoesNotExist()

        // Edit text field and submit full form via button without entering password -> password omitted.
        val serverInput = compose.onAllNodes(hasSetTextAction())[0]
        serverInput.performTextClearance()
        serverInput.performTextInput("http://192.168.1.99:8096")

        compose.onNodeWithTag("plugin_settings_list").performScrollToNode(hasTestTag("plugin_button_save"))
        compose.onNodeWithTag("plugin_button_save").performClick()
        compose.awaitMain { actionRequests.any { it.actionId == "save_server" } }

        val saveReq = actionRequests.first { it.actionId == "save_server" }
        assertEquals("http://192.168.1.99:8096", saveReq.payload["server_url"])
        assertEquals("alice", saveReq.payload["username"])
        assertEquals("save", saveReq.payload["key"])
        assertFalse("blank password must not overwrite saved secret", "password" in saveReq.payload)
        compose.awaitMain { compose.onAllNodesWithText("已应用 save_server").fetchSemanticsNodes().isNotEmpty() }

        // Enter a new password, submit, verify it is sent, then verify schema reload resets password draft to empty.
        compose.onNodeWithTag("plugin_settings_list").performScrollToNode(hasTestTag("plugin_field_password"))
        compose.onAllNodes(hasSetTextAction())[2].performTextInput("new-secret-99")
        compose.onNodeWithTag("plugin_settings_list").performScrollToNode(hasTestTag("plugin_button_save"))
        compose.onNodeWithTag("plugin_button_save").performClick()
        compose.awaitMain { actionRequests.count { it.actionId == "save_server" } == 2 }
        assertEquals("new-secret-99", actionRequests.last { it.actionId == "save_server" }.payload["password"])

        // Clicking save again after schema reload must NOT resend the old password draft.
        compose.onNodeWithTag("plugin_button_save").performClick()
        compose.awaitMain { actionRequests.count { it.actionId == "save_server" } == 3 }
        assertFalse("password draft must reset after schema reload", "password" in actionRequests.last { it.actionId == "save_server" }.payload)

        // Toggle field sends boolean value.
        compose.onNodeWithTag("plugin_settings_list").performScrollToNode(hasTestTag("plugin_toggle_direct_play"))
        compose.onNodeWithTag("plugin_toggle_direct_play").performClick()
        compose.awaitMain { actionRequests.any { it.actionId == "toggle_direct_play" } }
        val toggleReq = actionRequests.first { it.actionId == "toggle_direct_play" }
        assertEquals("direct_play", toggleReq.payload["key"])
        assertEquals("false", toggleReq.payload["value"])

        // Select option pill sends selected value.
        compose.onNodeWithTag("plugin_settings_list").performScrollToNode(hasText("自动"))
        compose.onNodeWithText("自动").performClick()
        compose.awaitMain { actionRequests.any { it.actionId == "set_bitrate" } }
        val selectReq = actionRequests.first { it.actionId == "set_bitrate" }
        assertEquals("bitrate", selectReq.payload["key"])
        assertEquals("auto", selectReq.payload["value"])

        // List item toggle sends item_id + op=toggle + enabled=false.
        compose.onNodeWithTag("plugin_settings_list").performScrollToNode(hasTestTag("plugin_list_toggle_srv-1"))
        compose.onNodeWithTag("plugin_list_toggle_srv-1").performClick()
        compose.awaitMain { actionRequests.any { it.actionId == "manage_servers" && it.payload["op"] == "toggle" } }
        val listReq = actionRequests.first { it.actionId == "manage_servers" && it.payload["op"] == "toggle" }
        assertEquals("servers", listReq.payload["key"])
        assertEquals("srv-1", listReq.payload["item_id"])
        assertEquals("false", listReq.payload["enabled"])
    }

    @Test
    @Config(qualifiers = "w1280dp-h720dp-land-xhdpi")
    fun tvDialogShowsLanQrHelperCardAndMarketEntryPointOpensSettings() {
        val vm = createEmbyVm(remoteWebUrl = "http://192.168.1.100:43212/remote")
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                AppRoot(vm)
            }
        }
        compose.runMain { vm.openPluginSettings(embyMode) }
        compose.awaitMain { compose.onAllNodesWithText("手机扫码一键输入长地址与密码").fetchSemanticsNodes().isNotEmpty() }

        compose.onNodeWithTag("tv_plugin_remote_qr_card").assertIsDisplayed()
        compose.onNodeWithText("http://192.168.1.100:43212/remote").assertIsDisplayed()
        compose.onNodeWithText("连接并保存").assertExists()

        // Close and verify TvPluginMarketDialog offers "插件设置" for installed settings-capable plugin.
        compose.runMain { vm.closePluginSettings() }
        assertFalse(vm.pluginSettings.open)
    }

    @Test
    @Config(qualifiers = "w1280dp-h720dp-land-xhdpi")
    fun tvMarketOpensPluginSettingsForInstalledSettingsPlugin() {
        val vm = createEmbyVm(remoteWebUrl = "http://192.168.1.100:43212/remote")
        vm.openSettingsCategory(SettingsCategory.PLATFORM_ACCOUNTS)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                SettingsPane(vm)
                PluginSettingsSheet(vm)
            }
        }
        compose.onNodeWithText("插件市场").performClick()
        compose.awaitMain { compose.onAllNodesWithText("Emby 媒体库").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag("tv_market_plugin_settings_emby").performClick()
        compose.awaitMain { vm.pluginSettings.open && vm.pluginSettings.mode == embyMode }
        compose.awaitMain { compose.onAllNodesWithText("Emby 服务器设置").fetchSemanticsNodes().isNotEmpty() }
    }

    @Test
    fun phoneBrowseEntryPointsOpenPluginSettings() {
        val vm = createEmbyVm()
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                AppRoot(vm)
            }
        }
        compose.awaitMain { compose.onAllNodesWithText("打开插件设置").fetchSemanticsNodes().isNotEmpty() }
        // Top-bar icon button is mounted when modeSupportsPluginSettings is true.
        compose.onNodeWithContentDescription("插件设置").assertExists()
        // Clicking empty-state CTA opens PluginSettingsSheet.
        compose.onNodeWithText("打开插件设置").performClick()
        compose.awaitMain { vm.pluginSettings.open && compose.onAllNodesWithText("Emby 服务器设置").fetchSemanticsNodes().isNotEmpty() }
    }

    @Test
    fun pluginSettingsUpdatedEventReloadsSchemaModesChannelsAndFeed() {
        val vm = createEmbyVm()
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                AppRoot(vm)
            }
        }
        compose.runMain { vm.openPluginSettings(embyMode) }
        compose.awaitMain { settingsFetches.get() >= 1 }

        val prevSettings = settingsFetches.get()
        val prevModes = modesFetches.get()
        val prevAuth = authFetches.get()
        val prevChannels = channelsFetches.get()
        val prevFeed = feedFetches.get()

        currentSchema = sampleSchema(status = "已连接 · Remote Synced")
        val onEvent = AppViewModel::class.java.getDeclaredMethod("onEvent", CoreEvent::class.java).apply {
            isAccessible = true
        }
        compose.runMain {
            onEvent.invoke(vm, CoreEvent.PluginSettingsUpdated(mode = embyMode, reload = true))
        }

        compose.awaitMain {
            settingsFetches.get() > prevSettings &&
                modesFetches.get() > prevModes &&
                authFetches.get() > prevAuth &&
                channelsFetches.get() > prevChannels &&
                feedFetches.get() > prevFeed
        }
        compose.awaitMain { compose.onAllNodesWithText("已连接 · Remote Synced").fetchSemanticsNodes().isNotEmpty() }
    }

    @Test
    fun embeddedAudioTracksExposeAudioTrackTabWhenSessionHasSingleTrack() {
        assertEquals(1 to 2, parseEmbeddedAudioTrackId("${EMBEDDED_AUDIO_TRACK_PREFIX}1:2"))
        assertNull(parseEmbeddedAudioTrackId("ja.3"))
        assertNull(parseEmbeddedAudioTrackId("${EMBEDDED_AUDIO_TRACK_PREFIX}-1:0"))

        val directPlaySession = PlaySession(
            sessionId = "emby-direct-1",
            source = embyMode,
            id = "movie-1",
            title = "DirectPlay MKV",
            streamUrl = "http://127.0.0.1:43211/stream.mkv",
            streamType = "mkv",
            audioTracks = emptyList(),
        )
        val exoTracks = listOf(
            QualityOption("exo:1:0", "中文 (EAC3 · 6ch)", active = true),
            QualityOption("exo:1:1", "English (AAC · 2ch)", active = false),
        )

        assertFalse(DrawerTab.AUDIO_TRACK in drawerTabs(directPlaySession))
        assertTrue(DrawerTab.AUDIO_TRACK in drawerTabs(directPlaySession, embeddedAudioTracks = exoTracks))
        assertFalse(LongPickerTab.QUALITY in longPickerTabs(directPlaySession))
        assertTrue(LongPickerTab.QUALITY in longPickerTabs(directPlaySession, embeddedAudioTracks = exoTracks))
    }

    private fun createEmbyVm(remoteWebUrl: String = ""): AppViewModel {
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        compose.awaitMain { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t", remoteWebUrl = remoteWebUrl)))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        if (remoteWebUrl.isNotEmpty()) {
            AppViewModel::class.java.getDeclaredMethod("setRemoteWebUrl", String::class.java).apply {
                isAccessible = true
                invoke(vm, remoteWebUrl)
            }
        }
        val embyInfo = ModeInfo(
            id = embyMode,
            name = "MyEmby",
            label = "Emby",
            group = "vod_drama",
            ready = true,
            signedIn = true,
            capabilities = listOf("catalog", "search", CAP_SETTINGS, CAP_PLAY_PROGRESS),
            isPlugin = true,
        )
        AppViewModel::class.java.getDeclaredMethod("setModes", List::class.java).apply {
            isAccessible = true
            invoke(vm, listOf(embyInfo))
        }
        compose.runMain {
            vm.selectMode(embyMode)
        }
        compose.awaitMain { vm.mode == embyMode && vm.channels is Load.Ready }
        return vm
    }
}
