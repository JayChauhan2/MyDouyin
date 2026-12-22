package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelectable
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performScrollToNode
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.HistoryResponse
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import java.util.concurrent.CopyOnWriteArrayList
import okhttp3.HttpUrl
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** The phone's 片库 › 观看记录 against a stub Core that keeps [records] and answers by `mode` and `limit`, as the real one does. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class PhoneHistoryListTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private val asked = CopyOnWriteArrayList<HttpUrl>()
    private lateinit var vm: AppViewModel

    /** The core's records, newest first. */
    @Volatile private var records: List<MediaCard> = emptyList()

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl!!
                if (url.encodedPath != "/api/v1/hub/history") return MockResponse().addHeader("Connection", "close").setBody("{}")
                if (request.method == "DELETE") {
                    records = records.filterNot { it.source.id == url.queryParameter("source") && it.id == url.queryParameter("id") }
                    return MockResponse().addHeader("Connection", "close").setBody("{}")
                }
                asked += url
                val limit = url.queryParameter("limit")?.toIntOrNull()?.takeIf { it > 0 } ?: 500
                val mode = url.queryParameter("mode")
                val items = records.filter { mode == null || it.source.id == mode }.take(limit)
                val modes = records.map { it.source }.distinct()
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(HistoryResponse.serializer(), HistoryResponse(items, modes)))
            }
        }
        server.start()
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        await { vm.core != CoreUi.Starting }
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
        compose.runMain { vm.playback.close() }
        server.shutdown()
    }

    private fun await(ready: () -> Boolean) {
        compose.awaitMain { ready() }
    }

    private fun openHistory() {
        compose.runMain { vm.showPage(Page.HISTORY) }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        await { vm.history is Load.Ready }
    }

    private fun list() = compose.onNode(hasScrollToIndexAction())

    private fun chip(label: String) = compose.onNode(isSelectable() and hasText(label))

    private fun label(mode: Mode) = vm.modeInfo(mode).label

    /** #1116: 150 records all show, not the 60 the page used to ask for, the oldest last. */
    @Test fun showsEveryRecordPastSixty() {
        records = List(150) { MediaCard(Mode.DOUYIN, "d$it", "抖音视频 $it") }
        openHistory()
        compose.onNodeWithText("共 150 条记录").assertExists()
        list().performScrollToNode(hasText("抖音视频 149"))
        compose.onNodeWithText("抖音视频 149").assertExists()
        assertEquals(150, vm.history.valueOrNull?.size)
    }

    /**
     * #1117: a platform's chip lists all its records, those older than the newest 500 of all included, back at
     * the top; 全部 lists every platform again.
     */
    @Test fun platformChipFindsRecordsPastTheNewest500AndAllComesBack() {
        records = List(520) { MediaCard(Mode.DOUYIN, "d$it", "抖音视频 $it") } + List(12) { MediaCard(Mode.BILI, "b$it", "B 站视频 $it") }
        openHistory()
        compose.onNodeWithText("共 500 条记录").assertExists()
        assertEquals("none of B 站's are among the newest 500", 0, vm.history.valueOrNull?.count { it.source == Mode.BILI })
        chip("全部").assertIsSelected()
        list().performScrollToNode(hasText("抖音视频 80"))

        chip(label(Mode.DOUYIN)).performClick()
        await { asked.last().queryParameter("mode") == "douyin" }
        await { vm.filteredHistory.valueOrNull?.all { it.source == Mode.DOUYIN } == true }
        compose.onNodeWithText("共 500 条记录").assertExists()
        compose.onNodeWithText("抖音视频 0").assertExists()

        // The newest 500 have none of B 站's: its chip is there from the core's list, and its records come from
        // the core asked for B 站 alone.
        chip(label(Mode.BILI)).performClick()
        await { vm.filteredHistory.valueOrNull?.size == 12 }
        assertEquals("bili", asked.last().queryParameter("mode"))
        chip(label(Mode.BILI)).assertIsSelected()
        compose.onNodeWithText("共 12 条记录").assertExists()
        compose.onNodeWithText("B 站视频 0").assertExists()
        compose.onNodeWithText("抖音视频 0").assertDoesNotExist()

        chip("全部").performClick()
        compose.onNodeWithText("共 500 条记录").assertExists()
        compose.onNodeWithText("抖音视频 0").assertExists()
    }

    /** #1117: deleting a platform's last record leaves its chip on with a note, and 全部 loses it too. */
    @Test fun deletingTheFilteredPlatformsLastRecordShowsItsEmptyNote() {
        val bili = MediaCard(Mode.BILI, "b0", "B 站视频 0")
        records = listOf(MediaCard(Mode.DOUYIN, "d0", "抖音视频 0"), bili)
        openHistory()
        chip(label(Mode.BILI)).performClick()
        await { vm.filteredHistory.valueOrNull?.map { it.id } == listOf("b0") }
        compose.runMain { vm.deleteHistory(bili) }
        await { vm.filteredHistory.valueOrNull?.isEmpty() == true }
        compose.onNodeWithText("暂无${label(Mode.BILI)}的观看记录").assertExists()
        chip(label(Mode.BILI)).assertIsSelected()
        chip("全部").performClick()
        compose.onNodeWithText("共 1 条记录").assertExists()
        compose.onNodeWithText("B 站视频 0").assertDoesNotExist()
    }
}
