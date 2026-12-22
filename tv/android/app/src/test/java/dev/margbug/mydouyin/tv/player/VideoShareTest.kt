package dev.margbug.mydouyin.tv.player

import android.content.ContentUris
import android.content.Intent
import android.provider.MediaStore.Video.Media
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.VideoDownload
import java.io.ByteArrayOutputStream
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class VideoShareTest {
    private val server = MockWebServer()
    private val plays = CopyOnWriteArrayList<PlayRequest>()
    private val closed = CopyOnWriteArrayList<String>()
    private val video = ByteArray(300_000) { (it % 251).toByte() }
    @Volatile private var slowStream = false

    @Before
    fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                return when {
                    request.method == "DELETE" && path.startsWith("/api/v1/play/") -> {
                        closed += path.removePrefix("/api/v1/play/")
                        MockResponse().addHeader("Connection", "close").setBody("{}")
                    }
                    path == "/api/v1/play" -> {
                        val req = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                        plays += req
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(session(sessionId = "dl-${plays.size}")))
                    }
                    path == "/media/v.mp4" -> MockResponse().addHeader("Connection", "close").setHeader("Content-Type", "video/mp4").setBody(Buffer().write(video)).apply {
                        if (slowStream) throttleBody(4_096, 50, TimeUnit.MILLISECONDS)
                    }
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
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

    private fun session(sessionId: String = "playing", live: Boolean = false, streamType: String = "mp4") = PlaySession(
        sessionId = sessionId, source = Mode.DOUYIN, id = "7300000000000000001", title = "街头/夜景: 合集?",
        streamUrl = server.url("/media/v.mp4").toString(), streamType = streamType, isLive = live,
    )

    @Test
    fun shareLinksPerPlatformAndTheChooserText() {
        assertEquals("https://www.douyin.com/video/7300000000000000001", shareUrl(Mode.DOUYIN, "7300000000000000001"))
        assertEquals("https://live.douyin.com/123456", shareUrl(Mode.DOUYIN, "live:123456"))
        assertNull(shareUrl(Mode.DOUYIN, "mix:7300"))
        assertEquals("https://www.bilibili.com/video/BV1xx411c7mD", shareUrl(Mode.BILI, "BV1xx411c7mD"))
        assertEquals("https://www.bilibili.com/bangumi/play/ss28747", shareUrl(Mode.BILI, "ss28747"))
        assertEquals("https://www.bilibili.com/bangumi/play/ep331", shareUrl(Mode.BILI, "ep331"))
        assertEquals("https://live.bilibili.com/21452505", shareUrl(Mode.BILI, "live:21452505"))
        assertEquals("https://youtu.be/dQw4w9WgXcQ", shareUrl(Mode.YOUTUBE, "dQw4w9WgXcQ"))
        assertEquals("https://www.tiktok.com/@/video/7300", shareUrl(Mode.TIKTOK, "7300"))
        assertNull(shareUrl(Mode.TVBOX, "anything"))

        // A Douyin mix shares the video on screen, not the mix.
        val mix = PlaySession("m", Mode.DOUYIN, "mix:99", streamUrl = "", episodes = listOf(Episode(0, "111"), Episode(1, "222")), currentEpisodeIndex = 1)
        assertEquals("https://www.douyin.com/video/222", sessionShareUrl(mix))

        val chooser = shareIntent("标题", "https://youtu.be/dQw4w9WgXcQ")
        assertEquals(Intent.ACTION_CHOOSER, chooser.action)
        @Suppress("DEPRECATION")
        val send = chooser.getParcelableExtra<Intent>(Intent.EXTRA_INTENT)!!
        assertEquals(Intent.ACTION_SEND, send.action)
        assertEquals("标题\nhttps://youtu.be/dQw4w9WgXcQ", send.getStringExtra(Intent.EXTRA_TEXT))
    }

    @Test
    fun onlyOneProgressiveStreamWithSoundDownloadsAndTheButtonsAreTouchOnly() {
        assertNull(videoDownloadRefusal(session()))
        assertEquals("直播不能下载", videoDownloadRefusal(session(live = true)))
        assertTrue(videoDownloadRefusal(session(streamType = "hls"))!!.contains("暂不支持"))
        assertTrue(videoDownloadRefusal(session(streamType = "dash"))!!.contains("暂不支持"))
        assertTrue(videoDownloadRefusal(session().copy(audioUrl = "http://x/a.m4a"))!!.contains("音画分离"))
        assertEquals("街头 夜景 合集", videoFileName("街头/夜景: 合集?", "fallback"))
        assertEquals("fallback", videoFileName("///", "fallback"))
        assertEquals("下载中 45% · 取消", videoDownloadLabel(VideoDownload("s", "t", 0.45f)))

        fun labels(s: PlaySession, touch: Boolean) = shortFeedButtons(s, clean = false, touch = touch).map { it.label }
        assertTrue(labels(session(), touch = true).containsAll(listOf("分享", "下载视频")))
        assertFalse(labels(session(), touch = false).any { it == "分享" || it == "下载视频" })
        assertFalse("下载视频" in labels(session(live = true), touch = true))
    }

    private fun readyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        waitFor { vm.core != CoreUi.Starting }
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
        }
        assertTrue(predicate())
    }

    @Test
    fun downloadPlaysItsOwnSessionStreamsToMoviesAndClosesIt() {
        val vm = readyVm()
        val resolver = shadowOf(RuntimeEnvironment.getApplication().contentResolver)
        resolver.setNextDatabaseIdForInserts(0)
        val output = ByteArrayOutputStream()
        resolver.registerOutputStream(ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, 1), output)
        val request = PlayRequest(Mode.DOUYIN, "7300000000000000001")
        vm.playback.applyOpenedState(session(), request, startAtSec = 0)

        vm.toggleVideoDownload()
        waitFor { vm.toast?.message?.startsWith("已保存视频") == true }
        assertEquals("已保存视频：Movies/MyDouyin/街头 夜景 合集.mp4", vm.toast!!.message)
        assertArrayEquals(video, output.toByteArray())
        val values = resolver.insertStatements.single().contentValues
        assertEquals("video/mp4", values.getAsString(Media.MIME_TYPE))
        assertEquals(0, resolver.updateStatements.last().contentValues.getAsInteger(Media.IS_PENDING))
        assertEquals(listOf(request), plays.toList())
        waitFor { closed.contains("dl-1") }
        assertNull(vm.videoDownload)

        vm.playback.applyOpenedState(session(live = true), request, startAtSec = 0)
        vm.toggleVideoDownload()
        assertEquals("直播不能下载", vm.toast!!.message)
        assertEquals(1, plays.size)
    }

    @Test
    fun aSecondTapCancelsAndLeavesNoPartialFile() {
        slowStream = true
        val vm = readyVm()
        val resolver = shadowOf(RuntimeEnvironment.getApplication().contentResolver)
        resolver.setNextDatabaseIdForInserts(0)
        resolver.registerOutputStream(ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, 1), ByteArrayOutputStream())
        vm.playback.applyOpenedState(session(), PlayRequest(Mode.DOUYIN, "7300000000000000001"), startAtSec = 0)

        vm.toggleVideoDownload()
        waitFor { (vm.videoDownload?.progress ?: -1f) > 0f }
        vm.toggleVideoDownload()
        waitFor { vm.videoDownload == null }
        assertEquals("已取消下载", vm.toast!!.message)
        assertEquals(1, resolver.deleteStatements.size)
        waitFor { closed.contains("dl-1") }
    }
}
