package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.awaitMain
import dev.margbug.mydouyin.tv.ui.runMain
import android.graphics.Bitmap
import android.graphics.Canvas
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuItem
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.SettingsPane
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.test.TestScope
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** A big TV screen can hold danmaku to a few rows, like other TV players (#748). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w960dp-h540dp-land-television-mdpi")
class DanmakuLinesTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun twoLinesHoldEveryKindOfDanmakuToTheTopTwoRows() {
        val pb = PlaybackController(compose.activity, TestScope(), { null }, { TvSettings() }, {})
        val session = PlaySession(
            "s", Mode.BILI, "v", streamUrl = "",
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD),
        )
        pb.applyOpenedState(session, PlayRequest(session.source, session.id))
        var settings by mutableStateOf(TvSettings(danmakuArea = 1f, danmakuLines = 2))
        // The overlay redraws every frame: drive frames by hand so the test can go idle.
        compose.mainClock.autoAdvance = false
        compose.setContent { Box(Modifier.size(960.dp, 540.dp)) { DanmakuLayer(pb, settings, live = false) } }
        // Robolectric lays out but never draws: draw once, which sizes the lanes.
        fun lanes(): Int = compose.runMain {
            compose.mainClock.advanceTimeByFrame()
            val root = compose.activity.window.decorView
            root.draw(Canvas(Bitmap.createBitmap(root.width, root.height, Bitmap.Config.ARGB_8888)))
            pb.danmaku.laneCount
        }
        assertEquals(2, lanes())

        val s = pb.danmaku
        s.density = 1f
        s.add((0 until 12).flatMap { i ->
            listOf("", "5", "4").map { mode -> DanmakuItem(timeSec = 1.0, text = "第${i}条$mode", mode = mode) }
        })
        val on = s.tick(1_000)
        assertTrue(on.isNotEmpty() && on.all { it.lane in 0..1 })
        assertEquals(setOf(0, 1), on.filter { it.kind == BulletKind.SCROLL }.map { it.lane }.toSet())
        assertEquals(setOf(1), on.filter { it.kind == BulletKind.BOTTOM }.map { it.lane }.toSet())

        settings = settings.copy(danmakuLines = 0)
        assertTrue("自动 fills the whole area", lanes() > 6)
    }

    @Test
    fun tvSettingsCycleTheLineLimitAndSaveIt() {
        val saved = CopyOnWriteArrayList<TvSettings>()
        MockWebServer().use { server ->
            server.dispatcher = object : Dispatcher() {
                override fun dispatch(request: RecordedRequest): MockResponse {
                    if (request.method != "PUT" || request.path != "/api/v1/settings") return MockResponse().addHeader("Connection", "close").setBody("{}")
                    val body = request.body.readUtf8()
                    saved += CoreJson.decodeFromString(TvSettings.serializer(), body)
                    return MockResponse().addHeader("Connection", "close").setBody(body)
                }
            }
            server.start()
            val app = compose.activity.application
            if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
            val vm = AppViewModel(app, sleepScope = TestScope())
            compose.awaitMain { vm.core != CoreUi.Starting }
            AppViewModel::class.java.getDeclaredField("client").apply {
                isAccessible = true
                set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
            }
            compose.setContent {
                CompositionLocalProvider(LocalIsTv provides true) { Box(Modifier.size(720.dp, 405.dp)) { SettingsPane(vm) } }
            }
            val vertical = SemanticsMatcher.keyIsDefined(SemanticsProperties.VerticalScrollAxisRange)
            compose.onNodeWithText("弹幕与字幕").performScrollTo().performClick()
            compose.onNode(hasScrollToIndexAction() and vertical).performScrollToNode(hasText("最多行数"))
            compose.onNodeWithText("自动").assertIsDisplayed()
            compose.onNodeWithText("最多行数").performClick()
            compose.awaitMain { saved.lastOrNull()?.danmakuLines == 2 }
            compose.onNodeWithText("2 行").assertIsDisplayed()
        }
    }
}
