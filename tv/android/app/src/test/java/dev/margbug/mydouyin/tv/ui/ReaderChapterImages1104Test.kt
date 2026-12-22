package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.ReadImage
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.coroutines.cancel
import kotlinx.coroutines.test.TestScope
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
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/** #1104: a 微信读书 chapter's pictures show in the reader, scrolled or paged, each where its paragraph stands. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h840dp-port-xhdpi")
class ReaderChapterImages1104Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    private val book = MediaCard(Mode.of("weread"), "b1", title = "插图本")

    private val chapter = ReadChapter(
        bookId = "b1", itemId = "101", title = "第一章 插图", index = 0, total = 1,
        paragraphs = listOf("", "画面下面的正文。", ""),
        images = listOf(
            ReadImage(0, "http://127.0.0.1:9/api/v1/image?url=a.jpg", ratio = 0.75),
            ReadImage(2, "http://127.0.0.1:9/api/v1/image?url=b.jpg"),
        ),
    )

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = requireNotNull(request.requestUrl).encodedPath
                return MockResponse().setBody(if (path == "/api/v1/modes/weread/chapter") CoreJson.encodeToString(chapter) else "{}")
            }
        }
        server.start()
        val app = compose.activity.application
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        vm = AppViewModel(app, sleepScope = TestScope())
        await { vm.core != CoreUi.Starting }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString())))
        }
        AppViewModel::class.java.getDeclaredMethod("setCore", CoreUi::class.java).apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vm.selectReaderAntiMistouch(false)
        vm.selectReaderAutoScrollSpeed(ReaderAutoScrollSpeed.OFF)
    }

    @After fun tearDown() {
        vm.viewModelScope.cancel()
        vm.playback.close()
        vm.client?.http?.connectionPool?.evictAll()
        server.shutdown()
    }

    private fun await(condition: () -> Boolean) = compose.awaitMain { condition() }

    private fun openIn(mode: ReaderMode): Int {
        vm.selectReaderMode(mode)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                (vm.remote as? RemoteState.Reader)?.let { ReaderScreen(vm, it) }
            }
        }
        compose.runMain { vm.openReader(book, "101") }
        await { compose.onAllNodes(hasText("画面下面的正文。", substring = true)).fetchSemanticsNodes().isNotEmpty() }
        compose.idleMain()
        return compose.onAllNodes(hasContentDescription("插图")).fetchSemanticsNodes().size
    }

    @Test fun scrollModeDrawsEveryPicture() {
        assertEquals(2, openIn(ReaderMode.SCROLL))
    }

    @Test fun pagedModeDrawsThePictureOnItsPage() {
        assertTrue("the first page shows the opening picture", openIn(ReaderMode.PAGED) >= 1)
    }

    @Test fun aPictureThatDoesNotFitStartsTheNextPage() {
        val line = { text: String -> listOf(MeasuredLine(0, text.length, 50f)) }
        fun paginate(imageH: Float) = paginateChapter(
            paragraphs = listOf("短文", "", "尾段"), viewportHeightPx = 1000f, headerHeightPx = 100f, paraGapPx = 10f,
            endFooterHeightPx = 0f, imageHeightPx = { if (it == 1) imageH else null }, measureLines = line,
        )

        val fits = paginate(600f)
        assertEquals(1, fits.size)
        assertEquals(listOf(0, 1, 2), fits[0].slices.map { it.paragraphIndex })

        val moves = paginate(900f)
        assertEquals(2, moves.size)
        assertEquals(listOf(0), moves[0].slices.map { it.paragraphIndex })
        assertEquals(listOf(1, 2), moves[1].slices.map { it.paragraphIndex })
        assertEquals(1, findPageForAnchor(moves, ReaderAnchor(1, 0)))

        val tall = paginate(5000f)
        assertEquals("a picture taller than the page is held to one page", listOf(1), tall[1].slices.map { it.paragraphIndex })
        assertEquals(listOf(2), tall[2].slices.map { it.paragraphIndex })
    }

    @Test fun longIllustratedChapterPreservesEveryImageThroughLastPage() {
        val line = { text: String -> listOf(MeasuredLine(0, text.length, 48f)) }
        val totalImages = 45
        val paragraphs = mutableListOf<String>()
        val ratios = mutableMapOf<Int, Double>()
        for (i in 0 until totalImages) {
            paragraphs += "第 ${i + 1} 步操作说明文字。"
            val imgIdx = paragraphs.size
            paragraphs += ""
            ratios[imgIdx] = when (i % 4) {
                0 -> 0.0   // unknown aspect ratio
                1 -> 0.65  // landscape tutorial screenshot
                2 -> 1.5   // portrait illustration
                else -> 12.0 // tall comic strip
            }
        }
        paragraphs += "本章收尾段落。"

        val pages = paginateChapter(
            paragraphs = paragraphs,
            viewportHeightPx = 1000f,
            headerHeightPx = 100f,
            paraGapPx = 12f,
            endFooterHeightPx = 40f,
            imageHeightPx = { idx -> ratios[idx]?.let { readerImageHeightPx(it, 400f) } },
            measureLines = line,
        )

        val seenImages = pages.flatMap { page ->
            page.slices.map { it.paragraphIndex }.filter { it in ratios }
        }
        assertEquals("every image from first to last must appear exactly once", ratios.keys.sorted(), seenImages)
        for (imgIdx in ratios.keys) {
            val pageIdx = findPageForAnchor(pages, ReaderAnchor(imgIdx, 0))
            assertTrue("anchor for image $imgIdx must map to its page", pages[pageIdx].slices.any { it.paragraphIndex == imgIdx })
        }
        assertEquals(1f, normalizedReaderImageRatio(0.0))
        assertEquals(1f, normalizedReaderImageRatio(Double.NaN))
        assertEquals(1f, normalizedReaderImageRatio(Double.POSITIVE_INFINITY))
        assertEquals(20f, normalizedReaderImageRatio(50.0))
    }

    @Test fun pagedModeTurningForwardDrawsLaterChapterPictures() {
        val manyChapter = ReadChapter(
            bookId = "b1",
            itemId = "102",
            title = "第二章 教程长图",
            index = 1,
            total = 2,
            paragraphs = listOf(
                "步骤一：打开新建对话框。",
                "",
                "步骤二：设置图层参数。",
                "",
                "步骤三：导出成品图像。",
                "",
            ),
            images = listOf(
                ReadImage(1, "http://127.0.0.1:9/api/v1/image?url=step1.jpg&format=jpeg", ratio = 1.6),
                ReadImage(3, "http://127.0.0.1:9/api/v1/image?url=step2.jpg&format=jpeg", ratio = 0.0),
                ReadImage(5, "http://127.0.0.1:9/api/v1/image?url=step3.jpg&format=jpeg", ratio = 1.8),
            ),
        )
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = requireNotNull(request.requestUrl).encodedPath
                return MockResponse().setBody(if (path == "/api/v1/modes/weread/chapter") CoreJson.encodeToString(manyChapter) else "{}")
            }
        }
        vm.selectReaderMode(ReaderMode.PAGED)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                (vm.remote as? RemoteState.Reader)?.let { ReaderScreen(vm, it) }
            }
        }
        compose.runMain { vm.openReader(book, "102") }
        await { compose.onAllNodes(hasText("步骤一：打开新建对话框。", substring = true)).fetchSemanticsNodes().isNotEmpty() }

        // Turn forward across pages until the final step text is visible, counting pictures drawn along the way.
        var sawFinalStep = false
        var sawPictureOnFinalPage = false
        for (step in 0..10) {
            compose.idleMain()
            val hasFinal = compose.onAllNodes(hasText("步骤三：导出成品图像。", substring = true)).fetchSemanticsNodes().isNotEmpty()
            val picCount = compose.onAllNodes(hasContentDescription("插图")).fetchSemanticsNodes().size
            if (hasFinal) {
                sawFinalStep = true
                if (picCount > 0) sawPictureOnFinalPage = true
                // Final picture may sit on the very next page right after "步骤三".
                if (!sawPictureOnFinalPage) {
                    compose.runMain { vm.turnPage(1) }
                    compose.idleMain()
                    if (compose.onAllNodes(hasContentDescription("插图")).fetchSemanticsNodes().isNotEmpty()) {
                        sawPictureOnFinalPage = true
                    }
                }
                break
            }
            compose.runMain { vm.turnPage(1) }
        }
        assertTrue("paging must reach the final step text", sawFinalStep)
        assertTrue("later tutorial pictures must still render after paging forward", sawPictureOnFinalPage)
    }
}
