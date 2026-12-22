package dev.margbug.mydouyin.tv.ui.phone

import android.content.Intent
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import dev.margbug.mydouyin.tv.core.AuthModeStatus
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreException
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.CoreStart
import dev.margbug.mydouyin.tv.core.DouyinShareFriend
import dev.margbug.mydouyin.tv.core.DouyinShareRequest
import dev.margbug.mydouyin.tv.core.DouyinShareResult
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.ErrorAction
import dev.margbug.mydouyin.tv.core.ErrorDetail
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.theme.MyDouyinTvTheme
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class PhoneDouyinShareSheetTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private fun sampleFriends(count: Int = 5): List<DouyinShareFriend> = listOf(
        DouyinShareFriend(id = "sec-alice", uid = "1001", name = "阿明", nickname = "小明同学", avatar = "https://example.com/a1.jpg", group = false),
        DouyinShareFriend(id = "sec-bob", uid = "1002", name = "林知夏", nickname = "知夏", avatar = "https://example.com/a2.jpg", group = false),
        DouyinShareFriend(id = "558899", uid = "", name = "周末约饭群", nickname = "", avatar = "https://example.com/g1.jpg", group = true),
        DouyinShareFriend(id = "sec-carol", uid = "1003", name = "周远山", nickname = "远山摄影", avatar = "", group = false),
        DouyinShareFriend(id = "sec-dave", uid = "1004", name = "小橘子", nickname = "橘子汽水", avatar = "", group = false),
    ).take(count)

    private fun waitUntil(timeoutMs: Long = 5_000, predicate: () -> Boolean) {
        compose.waitUntil(timeoutMs) {
            ShadowLooper.idleMainLooper()
            predicate()
        }
    }

    @Test
    fun coreClientDecodesFriendsAndPostsShareRequestWireContract() {
        val server = MockWebServer()
        var capturedAuth: String? = null
        var capturedShareBody: String? = null
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                capturedAuth = request.getHeader("Authorization")
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    request.method == "GET" && path == "/api/v1/douyin/share/friends" -> MockResponse()
                        .addHeader("Connection", "close")
                        .setBody(
                            """{"friends":[
                                {"id":"sec-alice","uid":"1001","name":"阿明","nickname":"小明同学","avatar":"http://127.0.0.1:43210/api/v1/image?source=douyin&url=a"},
                                {"id":"558899","name":"家人群","avatar":"http://127.0.0.1:43210/api/v1/image?source=douyin&url=g","group":true}
                            ]}""",
                        )
                    request.method == "POST" && path == "/api/v1/douyin/share" -> {
                        capturedShareBody = request.body.readUtf8()
                        MockResponse()
                            .addHeader("Connection", "close")
                            .setBody("""{"ok":true,"unconfirmed":false,"noteError":"","message":""}""")
                    }
                    else -> MockResponse().setResponseCode(404)
                }
            }
        }
        server.start()
        try {
            val client = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "share-token"))
            val friends = runBlocking { client.douyinShareFriends() }
            assertEquals("Bearer share-token", capturedAuth)
            assertEquals(2, friends.size)
            assertEquals("sec-alice", friends[0].id)
            assertEquals("阿明", friends[0].name)
            assertEquals("小明同学", friends[0].nickname)
            assertFalse(friends[0].group)
            assertEquals("558899", friends[1].id)
            assertTrue(friends[1].group)

            val result = runBlocking {
                client.shareDouyinVideo(
                    DouyinShareRequest(
                        videoId = "7345678901234567890",
                        targetId = "558899",
                        name = "家人群",
                        avatar = "https://example.com/g.jpg",
                        group = true,
                        note = "晚上一起看",
                    ),
                )
            }
            assertTrue(result.ok)
            assertFalse(result.unconfirmed)
            val body = CoreJson.parseToJsonElement(capturedShareBody!!).jsonObject
            assertEquals("7345678901234567890", body["videoId"]!!.jsonPrimitive.content)
            assertEquals("558899", body["targetId"]!!.jsonPrimitive.content)
            assertEquals("家人群", body["name"]!!.jsonPrimitive.content)
            assertEquals("https://example.com/g.jpg", body["avatar"]!!.jsonPrimitive.content)
            assertEquals("true", body["group"]!!.jsonPrimitive.content)
            assertEquals("晚上一起看", body["note"]!!.jsonPrimitive.content)
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun shareUrlAndVideoIdFormattingMatchDouyinVariants() {
        assertEquals("https://www.douyin.com/video/7345678901234567890", douyinShareUrl("7345678901234567890"))
        assertEquals("https://live.douyin.com/80017709309", douyinShareUrl("live:80017709309"))
        assertEquals("https://www.douyin.com/vsdetail/102", douyinShareUrl("replay:102"))
        assertNull(douyinShareUrl("dy-non-numeric"))
        assertNull(douyinShareUrl("   "))

        assertEquals(
            "贵阳夏日漂流 — @Yolo (抖音)\nhttps://www.douyin.com/video/7345678901234567890",
            douyinSystemShareText("贵阳夏日漂流", "Yolo", "7345678901234567890"),
        )

        val mixSession = PlaySession(
            sessionId = "s1",
            source = Mode.DOUYIN,
            id = "mix:99",
            streamUrl = "",
            episodes = listOf(Episode(0, "111"), Episode(1, "222")),
            currentEpisodeIndex = 1,
        )
        assertEquals("222", douyinShareVideoId(mixSession, MediaCard(Mode.DOUYIN, "mix:99")))
    }

    @Test
    fun rendersFriendsGroupBadgeSearchFilterAndSendsWithNote() {
        val friends = sampleFriends(5)
        var capturedRequest: DouyinShareRequest? = null
        val feedbacks = mutableListOf<String>()

        compose.setContent {
            MyDouyinTvTheme(Color(0xFFFE2C55)) {
                PhoneDouyinShareSheet(
                    videoId = "7345678901234567890",
                    title = "贵阳夏日漂流vlog",
                    author = "与我同行Yolo",
                    isSignedIn = true,
                    loadFriends = { friends },
                    sendShare = { req ->
                        capturedRequest = req
                        DouyinShareResult(ok = true)
                    },
                    onSystemShare = {},
                    onRequestSignIn = {},
                    onDismiss = {},
                    onFeedback = { feedbacks += it },
                )
            }
        }

        waitUntil { compose.onAllNodesWithText("阿明").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("阿明").assertIsDisplayed()
        compose.onNodeWithText("周末约饭群").assertIsDisplayed()
        compose.onNodeWithText("群").assertIsDisplayed()
        compose.onNodeWithTag(DOUYIN_SHARE_SEARCH_TAG).assertIsDisplayed()
        compose.onNodeWithTag(DOUYIN_SHARE_NOTE_TAG).assertIsDisplayed()
        compose.onNodeWithText("复制链接").assertIsDisplayed()
        compose.onNodeWithText("系统分享").assertIsDisplayed()

        // Search matches original nickname ("橘子汽水" -> "小橘子").
        compose.onNodeWithContentDescription("搜索好友或群聊").performTextInput("汽水")
        compose.waitForIdle()
        compose.onNodeWithText("小橘子").assertIsDisplayed()
        compose.onAllNodesWithText("阿明").assertCountEquals(0)

        // Clear search and verify group match & full restore.
        compose.onNodeWithContentDescription("清空").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("阿明").assertIsDisplayed()

        // Enter note and tap first friend.
        compose.onNodeWithContentDescription("附言（可选）：点击上方好友头像即可直接分享").performTextInput("这段漂流太好玩了")
        compose.waitForIdle()
        compose.onNodeWithTag(douyinShareFriendTag(friends[0])).performClick()

        waitUntil { capturedRequest != null && compose.onAllNodesWithText("已分享").fetchSemanticsNodes().isNotEmpty() }
        assertEquals("7345678901234567890", capturedRequest?.videoId)
        assertEquals("sec-alice", capturedRequest?.targetId)
        assertEquals("阿明", capturedRequest?.name)
        assertEquals("这段漂流太好玩了", capturedRequest?.note)
        assertTrue(feedbacks.contains("已分享给 阿明"))
        compose.onNodeWithText("已分享").assertIsDisplayed()
        compose.onNodeWithText("已分享给 阿明").assertIsDisplayed()
    }

    @Test
    fun hidesSearchBarWhenFourOrFewerFriendsAndShowsSendingState() {
        val friends = sampleFriends(4)
        val pending = CompletableDeferred<DouyinShareResult>()

        compose.setContent {
            MyDouyinTvTheme(Color(0xFFFE2C55)) {
                PhoneDouyinShareSheet(
                    videoId = "7345678901234567890",
                    title = "测试视频",
                    author = "作者",
                    isSignedIn = true,
                    loadFriends = { friends },
                    sendShare = { pending.await() },
                    onSystemShare = {},
                    onRequestSignIn = {},
                    onDismiss = {},
                )
            }
        }

        waitUntil { compose.onAllNodesWithText("阿明").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag(DOUYIN_SHARE_SEARCH_TAG).assertDoesNotExist()
        compose.onNodeWithTag(DOUYIN_SHARE_NOTE_TAG).assertIsDisplayed()

        compose.onNodeWithTag(douyinShareFriendTag(friends[0])).performClick()
        waitUntil { compose.onAllNodesWithText("发送中…").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("发送中…").assertIsDisplayed()

        pending.complete(DouyinShareResult(ok = true, unconfirmed = true, message = "请到私信确认"))
        waitUntil { compose.onAllNodesWithText("待确认").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("待确认").assertIsDisplayed()
    }

    @Test
    fun showsRetryOnSendFailureAndSucceedsOnSecondTap() {
        val friend = sampleFriends(1).single()
        var attempts = 0
        val feedbacks = mutableListOf<String>()

        compose.setContent {
            MyDouyinTvTheme(Color(0xFFFE2C55)) {
                PhoneDouyinShareSheet(
                    videoId = "7345678901234567890",
                    title = "漂流视频",
                    author = "Yolo",
                    isSignedIn = true,
                    loadFriends = { listOf(friend) },
                    sendShare = {
                        attempts += 1
                        if (attempts == 1) {
                            throw CoreException(502, ErrorDetail(code = "upstream", message = "私信发送受限", action = ErrorAction.RETRY))
                        }
                        DouyinShareResult(ok = true)
                    },
                    onSystemShare = {},
                    onRequestSignIn = {},
                    onDismiss = {},
                    onFeedback = { feedbacks += it },
                )
            }
        }

        waitUntil { compose.onAllNodesWithText("阿明").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag(douyinShareFriendTag(friend)).performClick()

        waitUntil { compose.onAllNodesWithText("重试").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("重试").assertIsDisplayed()
        assertTrue(feedbacks.any { it.contains("私信发送受限") })

        // Tapping the failed friend retries and succeeds.
        compose.onNodeWithTag(douyinShareFriendTag(friend)).performClick()
        waitUntil { compose.onAllNodesWithText("已分享").fetchSemanticsNodes().isNotEmpty() }
        assertEquals(2, attempts)
        compose.onNodeWithText("已分享").assertIsDisplayed()
        assertTrue(feedbacks.contains("已分享给 阿明"))
    }

    @Test
    fun signedOutFallbackShowsSignInPromptAndKeepsCopyLinkAndSignInActive() {
        var loadCalled = false
        var copiedPayload: String? = null
        var signInTriggered = false
        val feedbacks = mutableListOf<String>()

        compose.setContent {
            MyDouyinTvTheme(Color(0xFFFE2C55)) {
                PhoneDouyinShareSheet(
                    videoId = "7345678901234567890",
                    title = "漂流视频",
                    author = "Yolo",
                    isSignedIn = false,
                    loadFriends = {
                        loadCalled = true
                        emptyList()
                    },
                    sendShare = { error("should not send when signed out") },
                    onSystemShare = {},
                    onRequestSignIn = { signInTriggered = true },
                    onDismiss = {},
                    onFeedback = { feedbacks += it },
                    onCopyLink = { copiedPayload = it },
                )
            }
        }

        compose.waitForIdle()
        assertFalse(loadCalled)
        compose.onNodeWithTag(DOUYIN_SHARE_SIGN_IN_TAG).assertIsDisplayed()
        compose.onNodeWithText("登录抖音后可直接分享给好友和群聊").assertIsDisplayed()
        compose.onNodeWithTag(DOUYIN_SHARE_SEARCH_TAG).assertDoesNotExist()
        compose.onNodeWithTag(DOUYIN_SHARE_NOTE_TAG).assertDoesNotExist()

        compose.onNodeWithTag(DOUYIN_SHARE_COPY_LINK_TAG).performClick()
        compose.waitForIdle()
        assertEquals("https://www.douyin.com/video/7345678901234567890", copiedPayload)
        assertTrue(feedbacks.contains("已复制链接"))

        compose.onNodeWithText("去登录").performClick()
        waitUntil { signInTriggered }
        assertTrue(signInTriggered)
    }

    @Test
    fun systemShareUtilityButtonDismissesAndInvokesSystemShare() {
        var systemShareTriggered = false
        var dismissed = false

        compose.setContent {
            MyDouyinTvTheme(Color(0xFFFE2C55)) {
                PhoneDouyinShareSheet(
                    videoId = "7345678901234567890",
                    title = "漂流视频",
                    author = "Yolo",
                    isSignedIn = false,
                    loadFriends = { emptyList() },
                    sendShare = { error("unused") },
                    onSystemShare = { systemShareTriggered = true },
                    onRequestSignIn = {},
                    onDismiss = { dismissed = true },
                )
            }
        }

        compose.waitForIdle()
        compose.onNodeWithTag(DOUYIN_SHARE_SYSTEM_TAG).performClick()
        waitUntil { systemShareTriggered && dismissed }
        assertTrue(systemShareTriggered)
        assertTrue(dismissed)
    }

    @Test
    fun needLoginErrorFromFriendsEndpointTransitionsToSignInPrompt() {
        compose.setContent {
            MyDouyinTvTheme(Color(0xFFFE2C55)) {
                PhoneDouyinShareSheet(
                    videoId = "7345678901234567890",
                    title = "漂流视频",
                    author = "Yolo",
                    isSignedIn = true,
                    loadFriends = {
                        throw CoreException(401, ErrorDetail(code = "need_login", message = "登录抖音后才能分享给好友", action = ErrorAction.LOGIN))
                    },
                    sendShare = { error("unused") },
                    onSystemShare = {},
                    onRequestSignIn = {},
                    onDismiss = {},
                )
            }
        }

        waitUntil { compose.onAllNodes(hasText("登录抖音后可直接分享给好友和群聊")).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag(DOUYIN_SHARE_SIGN_IN_TAG).assertIsDisplayed()
        compose.onNodeWithTag(DOUYIN_SHARE_COPY_LINK_TAG).assertIsDisplayed()
        compose.onNodeWithTag(DOUYIN_SHARE_SYSTEM_TAG).assertIsDisplayed()
    }

    @Test
    fun shortFeedOpensInAppShareSheetForDouyinAndKeepsSystemShareForNonDouyin() {
        val server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    request.method == "GET" && path == "/api/v1/douyin/share/friends" -> MockResponse()
                        .addHeader("Connection", "close")
                        .setBody("""{"friends":[{"id":"sec-alice","name":"阿明","avatar":""}]}""")
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> CoreStart.LibraryMissing("test") })
        try {
            compose.awaitMain(5_000) { vm.core != CoreUi.Starting }
            AppViewModel::class.java.getDeclaredField("client").apply {
                isAccessible = true
                set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
            }
            AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
                isAccessible = true
                invoke(vm, CoreUi.Ready)
            }
            AppViewModel::class.java.getDeclaredMethod("setAuth", AuthStatus::class.java).apply {
                isAccessible = true
                invoke(vm, AuthStatus(mapOf("douyin" to AuthModeStatus(signedIn = true))))
            }
            vm.intent(UiIntent.PlayShort)
            val douyinSession = PlaySession(
                sessionId = "dy-s1",
                source = Mode.DOUYIN,
                id = "7345678901234567890",
                title = "抖音测试视频",
                author = "作者A",
                streamUrl = "",
            )
            vm.playback.applyOpenedState(douyinSession, PlayRequest(Mode.DOUYIN, douyinSession.id))

            val slots = ShortStageSlots(stage = { _, _, _, _ -> }, wheel = { Modifier })
            compose.setContent {
                CompositionLocalProvider(LocalIsTv provides false) {
                    MyDouyinTvTheme(Color(0xFFFE2C55)) {
                        (vm.remote as? RemoteState.ShortFeed)?.let { PhoneShortFeedScreen(vm, it, slots) }
                    }
                }
            }
            compose.waitForIdle()

            // Douyin: rail Share -> More sheet -> 分享 opens in-app PhoneDouyinShareSheet.
            compose.onNodeWithContentDescription("分享和更多").performClick()
            compose.waitForIdle()
            compose.onNodeWithText("分享").performClick()
            waitUntil { compose.onAllNodesWithText("分享给朋友").fetchSemanticsNodes().isNotEmpty() }
            compose.onNodeWithTag(DOUYIN_SHARE_SHEET_TAG).assertIsDisplayed()
            waitUntil { compose.onAllNodesWithText("阿明").fetchSemanticsNodes().isNotEmpty() }
            compose.onNodeWithText("阿明").assertIsDisplayed()
            compose.onNodeWithContentDescription("关闭分享弹窗").performClick()
            waitUntil { compose.onAllNodesWithText("分享给朋友").fetchSemanticsNodes().isEmpty() }

            // Non-Douyin (TikTok): rail Share -> More sheet -> 分享 keeps system Intent.ACTION_SEND.
            val tiktokSession = PlaySession(
                sessionId = "tt-s1",
                source = Mode.TIKTOK,
                id = "999888",
                title = "TikTok clip",
                author = "CreatorB",
                streamUrl = "",
            )
            compose.runOnUiThread {
                vm.playback.applyOpenedState(tiktokSession, PlayRequest(Mode.TIKTOK, tiktokSession.id))
            }
            compose.waitForIdle()
            shadowOf(compose.activity).clearNextStartedActivities()
            compose.onNodeWithContentDescription("分享和更多").performClick()
            compose.waitForIdle()
            compose.onNodeWithText("分享").performClick()
            waitUntil { shadowOf(compose.activity).peekNextStartedActivity() != null }

            val started = shadowOf(compose.activity).nextStartedActivity
            assertEquals(Intent.ACTION_CHOOSER, started.action)
            @Suppress("DEPRECATION")
            val send = started.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)
            assertEquals(Intent.ACTION_SEND, send?.action)
            assertEquals("TikTok clip", send?.getStringExtra(Intent.EXTRA_TEXT))
            compose.onNodeWithTag(DOUYIN_SHARE_SHEET_TAG).assertDoesNotExist()
        } finally {
            vm.playback.close()
            server.shutdown()
        }
    }
}
