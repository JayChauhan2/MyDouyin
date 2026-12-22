package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DmConversation
import dev.margbug.mydouyin.tv.core.DmInbox
import dev.margbug.mydouyin.tv.core.DmKind
import dev.margbug.mydouyin.tv.core.DmMessage
import dev.margbug.mydouyin.tv.core.DmThread
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.dmTimeLabel
import java.time.ZoneId
import java.util.concurrent.CopyOnWriteArrayList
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
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #703: the phone reads 抖音私信, the inbox and a conversation, and plays what one shares. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class PhoneDmTest {
    @get:Rule
    val composeRule = createComposeRule()

    private val server = MockWebServer()
    private val requests = CopyOnWriteArrayList<String>()
    private val plays = CopyOnWriteArrayList<PlayRequest>()
    @Volatile private var verifyNextPlay = false
    private val conversation = DmConversation("0:1:111:222", "小明", lastText = "看这个", lastAt = 1_765_764_000_000, unread = 2)

    @Before
    fun setUp() {
        verifyNextPlay = false
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                requests += url.encodedPath + (url.query?.let { "?$it" } ?: "")
                if (url.encodedPath == "/api/v1/play" && verifyNextPlay) {
                    val req = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                    plays += req
                    return MockResponse().addHeader("Connection", "close").setResponseCode(503).setBody(
                        """{"error":{"code":"need_verify","message":"抖音要求先完成验证","action":"companion","verify":{"pageUrl":"https://www.douyin.com/user/self","probeUrl":"https://www.douyin.com/aweme/v1/web/aweme/detail/?aweme_id=${req.id}"}}}""",
                    )
                }
                val body = when (url.encodedPath) {
                    "/api/v1/douyin/dms" -> CoreJson.encodeToString(
                        DmInbox(listOf(if (requests.any { it.startsWith("/api/v1/douyin/dms/") }) conversation.copy(unread = 0) else conversation)),
                    )
                    "/api/v1/douyin/dms/0:1:111:222" -> CoreJson.encodeToString(
                        DmThread(
                            conversation,
                            listOf(
                                DmMessage(text = "在吗", at = 1_765_763_900_000),
                                DmMessage(mine = true, text = "在呢", at = 1_765_763_950_000),
                                DmMessage(
                                    kind = DmKind.SHARE, text = "看这个", at = 1_765_764_000_000,
                                    share = MediaCard(Mode.DOUYIN, "v42", "猫猫视频", isVertical = true),
                                ),
                                DmMessage(
                                    kind = DmKind.SHARE, text = "[视频]", at = 1_765_764_010_000,
                                    share = MediaCard(Mode.DOUYIN, "dmvideo:abc123", "私信直发视频", isVertical = true),
                                ),
                            ),
                        ),
                    )
                    "/api/v1/play" -> {
                        val req = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                        plays += req
                        CoreJson.encodeToString(PlaySession("s1", Mode.DOUYIN, req.id, streamUrl = server.url("/v.mp4").toString()))
                    }
                    "/api/v1/auth/douyin/verified" -> "{}"
                    else -> "{}"
                }
                return MockResponse().addHeader("Connection", "close").setBody(body)
            }
        }
        server.start()
    }

    @After
    fun tearDown() = server.shutdown()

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
    fun douyinHeaderOpensTheInboxAConversationAndItsShare() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle { vm.selectMode(Mode.DOUYIN) }
        waitFor { vm.mode == Mode.DOUYIN }

        composeRule.onNodeWithContentDescription("私信").performClick()
        waitFor { vm.dm?.inbox is Load.Ready }
        composeRule.onNode(hasContentDescription("小明，2 条未读")).performClick()
        waitFor { vm.dm?.thread?.load is Load.Ready }
        composeRule.onNodeWithText("在吗").assertExists()
        composeRule.onNodeWithText("在呢").assertExists()
        assertTrue(requests.any { it == "/api/v1/douyin/dms/0:1:111:222" })

        composeRule.onNodeWithText("猫猫视频").performClick()
        waitFor { plays.isNotEmpty() }
        assertEquals("v42", plays.first().id)

        composeRule.runOnIdle {
            vm.intent(dev.margbug.mydouyin.tv.remote.UiIntent.ClosePlayer)
            vm.closeDmThread()
        }
        waitFor { vm.dm?.thread == null && vm.dm?.inbox is Load.Ready }
        composeRule.onNode(hasContentDescription("小明")).assertExists()
    }

    @Test
    fun timeLabelReadsTheHourTodayElseTheDay() {
        val zone = ZoneId.of("Asia/Shanghai")
        val now = 1_765_764_000_000L // 2025-12-15 10:00 +08:00
        assertEquals("09:55", dmTimeLabel(now - 5 * 60_000, now, zone))
        assertEquals("12月14日", dmTimeLabel(now - 24 * 3_600_000, now, zone))
        assertEquals("2024年12月14日", dmTimeLabel(now - 366L * 24 * 3_600_000, now, zone))
        assertEquals("", dmTimeLabel(0, now, zone))
    }

    @Test
    fun dmDirectVideoAttachmentAndThreadQueueHandOffToPlay1324() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle { vm.selectMode(Mode.DOUYIN) }
        waitFor { vm.mode == Mode.DOUYIN }

        composeRule.onNodeWithContentDescription("私信").performClick()
        waitFor { vm.dm?.inbox is Load.Ready }
        composeRule.onNode(hasContentDescription("小明，2 条未读")).performClick()
        waitFor { vm.dm?.thread?.load is Load.Ready }

        composeRule.onNodeWithText("私信直发视频").performClick()
        waitFor { plays.any { it.id == "dmvideo:abc123" } }
        assertEquals(Mode.DOUYIN, plays.last().source)
        assertEquals(listOf("v42", "dmvideo:abc123"), vm.playbackQueue?.cards?.map { it.id })
        assertEquals(1, vm.playbackQueue?.index)
    }

    @Test
    fun dmPlayVerificationChallengeRetriesAndDismissClosesEmptyPlayer1324() {
        val vm = createReadyVm()
        composeRule.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        composeRule.runOnIdle { vm.selectMode(Mode.DOUYIN) }
        waitFor { vm.mode == Mode.DOUYIN }

        verifyNextPlay = true
        composeRule.onNodeWithContentDescription("私信").performClick()
        waitFor { vm.dm?.inbox is Load.Ready }
        composeRule.onNode(hasContentDescription("小明，2 条未读")).performClick()
        waitFor { vm.dm?.thread?.load is Load.Ready }

        composeRule.onNodeWithText("猫猫视频").performClick()
        waitFor { vm.verification != null }
        assertTrue(vm.verification!!.challenge.probeUrl.contains("aweme_id=v42"))

        // Dismissing verification without passing closes the empty player instead of leaving it stuck.
        composeRule.runOnIdle { vm.closeVerification() }
        waitFor { vm.verification == null && vm.remote is dev.margbug.mydouyin.tv.remote.RemoteState.Browse }

        // Passing verification retries play automatically and resolves the DM video.
        composeRule.onNodeWithText("猫猫视频").performClick()
        waitFor { vm.verification != null }
        verifyNextPlay = false
        composeRule.runOnIdle { vm.verificationPassed() }
        waitFor { vm.verification == null && plays.count { it.id == "v42" } == 3 }
        assertTrue(requests.any { it == "/api/v1/auth/douyin/verified" })
    }
}
