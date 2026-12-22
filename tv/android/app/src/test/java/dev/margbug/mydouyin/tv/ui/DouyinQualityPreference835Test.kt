package dev.margbug.mydouyin.tv.ui

import android.content.pm.PackageManager
import android.media.MediaCodecInfo.CodecProfileLevel
import android.media.MediaFormat
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.dp
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.QualityOption
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.RemoteKey
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.test.TestScope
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
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.shadows.MediaCodecInfoBuilder
import org.robolectric.shadows.ShadowLooper
import org.robolectric.shadows.ShadowMediaCodecList

/**
 * #835: Douyin's default video and live quality, as on the desktop: set in 设置 on TV and phone,
 * remembered from the player's 画质 menu, kept across videos, modes and restarts (the core saves
 * them), and never overwritten by an automatic step-down.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], qualifiers = "w960dp-h540dp-land-television-xhdpi")
class DouyinQualityPreference835Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    /** Taken once: MockWebServer.url inside dispatch deadlocks against shutdown. */
    private lateinit var videoUrl: String
    private val plays = CopyOnWriteArrayList<PlayRequest>()
    private val closed = CopyOnWriteArrayList<String>()
    private val saved = CopyOnWriteArrayList<TvSettings>()
    @Volatile private var core = TvSettings()
    private lateinit var vm: AppViewModel

    private val ladder = listOf("智能", "1080P", "720P", "540P")
    private val rooms = listOf("原画", "蓝光", "超清")

    /** The core's pick: the one named, 最高画质 the finest, else the finest at or below it (internal/core vodQuality). */
    private fun pick(names: List<String>, want: String, fallback: String): String = when {
        want.isEmpty() -> fallback
        want == "最高画质" -> names.first { it != "智能" }
        want in names -> want
        else -> {
            val order = listOf("4K", "2K") + names.filter { it != "智能" }
            names.firstOrNull { it != "智能" && order.indexOf(it) >= order.indexOf(want) } ?: fallback
        }
    }

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                if (request.method == "DELETE") {
                    closed += path.substringAfterLast('/')
                    return MockResponse().addHeader("Connection", "close").setBody("{}")
                }
                if (path == "/api/v1/settings") {
                    if (request.method == "PUT") {
                        val body = request.body.readUtf8()
                        core = CoreJson.decodeFromString(TvSettings.serializer(), body)
                        saved += core
                    }
                    return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(TvSettings.serializer(), core))
                }
                if (path != "/api/v1/play") return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                plays += req
                val (names, active) = when {
                    req.source == Mode.BILI -> listOf("80", "64") to req.quality.ifEmpty { "80" }
                    req.id.startsWith("live:") -> rooms to pick(rooms, req.quality.ifEmpty { core.douyinLiveQuality }, "原画")
                    else -> ladder to pick(ladder, req.quality.ifEmpty { core.preferredQuality }, "智能")
                }
                val session = PlaySession(
                    "sid-${req.id}-$active-${plays.size}", req.source, req.id, streamUrl = videoUrl,
                    isLive = req.id.startsWith("live:"), qualities = names.map { QualityOption(it, it, it == active) },
                )
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(session))
            }
        }
        server.start()
        videoUrl = server.url("/video").toString()
        val app = compose.activity.application
        Shadows.shadowOf(app.packageManager).setSystemFeature(PackageManager.FEATURE_LEANBACK, true)
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, sleepScope = TestScope())
        waitFor { vm.core != CoreUi.Starting }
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

    private fun waitFor(condition: () -> Boolean) = compose.awaitMain { condition() }

    private val activeQuality get() = vm.playback.session?.qualities?.firstOrNull { it.active }?.id

    private fun feed(vararg ids: String) {
        val cards = ids.map { MediaCard(Mode.DOUYIN, it) }
        vm.openCard(cards.first(), cards)
        waitFor { vm.playback.session?.id == ids.first() }
    }

    @Test fun defaultsAreSmartAndTheChoicesMatchTheDesktop() {
        assertEquals("", TvSettings().preferredQuality)
        assertEquals("", TvSettings().douyinLiveQuality)
        assertEquals("智能", douyinQualityLabel(""))
        assertEquals("蓝光", douyinQualityLabel("蓝光"))
        assertEquals(listOf("", "最高画质", "4K", "2K", "1080P", "720P", "540P"), PREFERRED_QUALITIES)
        assertEquals(listOf("", "最高画质", "原画", "蓝光", "超清", "高清", "标清", "流畅"), DOUYIN_LIVE_QUALITIES)
    }

    @Test fun aQualityPickedInTheDouyinPlayerIsSavedAndPlaysTheNextVideo() {
        feed("dy-1", "dy-2")
        assertEquals("智能", activeQuality)
        vm.switchQuality("720P")
        waitFor { vm.settings.preferredQuality == "720P" && activeQuality == "720P" }
        assertEquals("720P", saved.last().preferredQuality)
        vm.onKey(KeyInput(RemoteKey.DOWN))
        waitFor { vm.playback.session?.id == "dy-2" }
        // The request names none: the core applies the saved preference, as for a restart.
        assertEquals("", plays.last { it.id == "dy-2" }.quality)
        assertEquals("720P", activeQuality)
        // 智能 picked in the menu goes back to Douyin's pick.
        vm.switchQuality("智能")
        waitFor { vm.settings.preferredQuality == "" }
    }

    @Test fun aChangeInSettingsReachesTheVideoAlreadyPrefetched() {
        feed("dy-1", "dy-2")
        waitFor { plays.any { it.id == "dy-2" } }
        val prefetched = plays.count { it.id == "dy-2" }
        vm.updateSettings { it.copy(preferredQuality = "540P") }
        waitFor { closed.any { it.startsWith("sid-dy-2-") } && plays.count { it.id == "dy-2" } == prefetched + 1 }
        vm.onKey(KeyInput(RemoteKey.DOWN))
        waitFor { vm.playback.session?.id == "dy-2" }
        assertEquals("540P", activeQuality)
    }

    @Test fun aLiveQualityPickIsSavedButAnAutomaticDowngradeIsNot() {
        vm.play(PlayRequest(Mode.DOUYIN, "live:room1"), live = true)
        waitFor { vm.playback.session?.isLive == true }
        assertEquals("原画", activeQuality)
        vm.switchQuality("蓝光")
        waitFor { vm.settings.douyinLiveQuality == "蓝光" && activeQuality == "蓝光" }
        val saves = saved.size
        vm.playback.handlePlayerError(PlaybackException("io", null, PlaybackException.ERROR_CODE_IO_NETWORK_CONNECTION_FAILED))
        waitFor { activeQuality == "超清" }
        ShadowLooper.idleMainLooper()
        assertEquals("蓝光", vm.settings.douyinLiveQuality)
        assertEquals(saves, saved.size)
    }

    @Test fun anotherPlatformsQualityLeavesDouyinsAndDouyinKeepsItOnReturn() {
        vm.updateSettings { it.copy(preferredQuality = "720P") }
        waitFor { core.preferredQuality == "720P" }
        vm.play(PlayRequest(Mode.BILI, "BV1"), live = false)
        waitFor { vm.playback.session?.id == "BV1" }
        vm.switchQuality("64")
        waitFor { activeQuality == "64" }
        assertEquals("720P", vm.settings.preferredQuality)
        feed("dy-3", "dy-4")
        assertEquals("720P", activeQuality)
    }

    /** #1030: the decoder's step-down is kept for the run without overwriting 最高画质 or going back to the split 1080P. */
    @Test fun aDecoderStepDownNeitherOverwritesBestQualityNorLoopsBackTo1080p() {
        val format = MediaFormat.createVideoFormat(MimeTypes.VIDEO_H264, 64, 64).apply {
            setInteger("max-width", 1920)
            setInteger("max-height", 1920)
        }
        ShadowMediaCodecList.addCodec(
            MediaCodecInfoBuilder.newBuilder().setName("OMX.MTK.VIDEO.DECODER.AVC").setCapabilities(
                MediaCodecInfoBuilder.CodecCapabilitiesBuilder.newBuilder().setMediaFormat(format)
                    .setProfileLevels(arrayOf(CodecProfileLevel().apply { profile = CodecProfileLevel.AVCProfileHigh; level = CodecProfileLevel.AVCLevel42 }))
                    .setColorFormats(intArrayOf(android.media.MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible))
                    .build(),
            ).build(),
        )
        vm.updateSettings { it.copy(preferredQuality = "最高画质") }
        waitFor { core.preferredQuality == "最高画质" }
        feed("dy-1", "dy-2", "dy-3")
        assertEquals("1080P", activeQuality)
        fun splitOnMtk() {
            val collector = checkNotNull(vm.playback.player).analyticsCollector
            collector.onVideoDecoderInitialized("OMX.MTK.VIDEO.DECODER.AVC", 0, 0)
            collector.onVideoInputFormatChanged(Format.Builder().setSampleMimeType(MimeTypes.VIDEO_H264).setWidth(1080).setHeight(1920).build(), null)
        }
        // Software decoding keeps 1080P first (#1030); with no software decoder here the MTK one answers again.
        val hardware = vm.playback.player
        splitOnMtk()
        waitFor { vm.playback.player != null && vm.playback.player !== hardware }
        assertEquals("1080P", activeQuality)
        splitOnMtk()
        waitFor { vm.playback.session?.id == "dy-1" && activeQuality == "720P" }
        repeat(2) { step ->
            vm.onKey(KeyInput(RemoteKey.DOWN))
            waitFor { vm.playback.session?.id == "dy-${step + 2}" }
            assertEquals("720P", activeQuality)
        }
        assertEquals("最高画质", vm.settings.preferredQuality)
        assertTrue(saved.none { it.preferredQuality == "720P" })
    }

    @Test fun tvSettingsCycleBothDouyinQualities() {
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                Box(Modifier.size(960.dp, 540.dp)) { SettingsPane(vm) }
            }
        }
        val vertical = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)
        compose.onNodeWithText("平台与账号").performScrollTo().performClick()
        for ((row, check) in listOf<Pair<String, () -> Boolean>>(
            "短视频偏好分辨率" to { core.preferredQuality == "最高画质" },
            "抖音直播清晰度" to { core.douyinLiveQuality == "最高画质" },
        )) {
            compose.onNode(hasScrollToIndexAction() and vertical).performScrollToNode(hasText(row))
            compose.onNodeWithText(row).performClick()
            waitFor(check)
        }
        compose.idleMain()
        compose.onNode(hasScrollToIndexAction() and vertical).performScrollToNode(hasText("抖音直播清晰度"))
        assertTrue(compose.onAllNodes(hasText("最高画质"), useUnmergedTree = true).fetchSemanticsNodes().size >= 2)
    }
}
