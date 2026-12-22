package dev.margbug.mydouyin.tv.ui

import android.content.pm.PackageManager
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/**
 * #1239: a live room opened from 抖音推荐 on TV is one item of the feed. ↓ went round the feed's live rooms
 * alone, so with the two rooms of a PK in it ↓ only bounced between them; the 直播 channel keeps its ring.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class DouyinRecommendLiveStep1239Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var videoUrl: String
    private lateinit var vm: AppViewModel

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                if (path != "/api/v1/play") return MockResponse().addHeader("Connection", "close").setBody("{}")
                val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                val session = PlaySession("sid-${req.id}", req.source, req.id, streamUrl = videoUrl, isLive = req.id.startsWith("live:"))
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(session))
            }
        }
        server.start()
        videoUrl = server.url("/video").toString()
        val app = compose.activity.application
        Shadows.shadowOf(app.packageManager).setSystemFeature(PackageManager.FEATURE_LEANBACK, true)
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, sleepScope = TestScope())
        compose.awaitMain { vm.core != CoreUi.Starting }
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
        vm.playback.close()
        server.shutdown()
    }

    private fun video(id: String) = MediaCard(Mode.DOUYIN, id)
    private fun live(id: String) = MediaCard(Mode.DOUYIN, "live:$id", isLive = true)

    private fun press(key: RemoteKey, thenPlays: String) {
        compose.runMain { vm.onKey(KeyInput(key)) }
        compose.awaitMain { vm.playback.session?.id == thenPlays }
    }

    @Test fun downFromAPkRoomInRecommendGoesOnToTheFeedsNextVideo() {
        val feed = listOf(video("v1"), live("host"), live("rival"), video("v2"))
        compose.runMain { vm.openCard(feed[1], feed, feedKey = "douyin/recommend") }
        compose.awaitMain { vm.playback.session?.id == "live:host" }

        press(RemoteKey.DOWN, thenPlays = "live:rival")
        press(RemoteKey.DOWN, thenPlays = "v2")
        press(RemoteKey.UP, thenPlays = "live:rival")
        press(RemoteKey.UP, thenPlays = "live:host")
        press(RemoteKey.UP, thenPlays = "v1")
    }

    @Test fun theLiveChannelStillRingsThroughItsRooms() {
        val rooms = listOf(live("a"), live("b"))
        compose.runMain { vm.openCard(rooms[0], rooms, feedKey = "douyin/live") }
        compose.awaitMain { vm.playback.session?.id == "live:a" }

        press(RemoteKey.DOWN, thenPlays = "live:b")
        press(RemoteKey.DOWN, thenPlays = "live:a")
    }
}
