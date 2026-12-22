package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.test.swipeRight
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ReadChapter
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

/**
 * #1012: paging forward from chapter 1's last page lands on chapter 2's first page, and every following
 * turn walks chapter 2 page by page before chapter 3; paging back walks the same pages in reverse.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h840dp-port-xhdpi")
class ReaderChapterTurn1012Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private lateinit var vm: AppViewModel
    private val book = MediaCard(Mode.FANQIE, "book-1012", title = "跨章小说")
    private val ids = listOf("c1", "c2", "c3")

    private fun chapter(i: Int) = ReadChapter(
        bookId = book.id, bookTitle = book.title, itemId = ids[i], title = "第${i + 1}章", index = i, total = ids.size,
        prevId = ids.getOrElse(i - 1) { "" }, nextId = ids.getOrElse(i + 1) { "" },
        paragraphs = List(80) { p -> "第${i + 1}章第${p + 1}段，" + "山风穿过长街，灯火在青石板上拉出细长的影子。".repeat(3) },
    )

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = requireNotNull(request.requestUrl)
                val body = when (url.encodedPath) {
                    "/api/v1/modes/fanqie/chapter" ->
                        CoreJson.encodeToString(chapter(ids.indexOf(url.queryParameter("item")).coerceAtLeast(0)))
                    else -> "{}"
                }
                return MockResponse().setBody(body)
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
        vm.selectReaderMode(ReaderMode.PAGED)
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

    private val prefetched: ReadChapter?
        get() = AppViewModel::class.java.getDeclaredField("readerNext").run {
            isAccessible = true
            get(vm) as ReadChapter?
        }

    /** Where the reader rests, as its footer reads: chapter number and `page/total`. */
    private data class At(val chapter: Int, val page: Int, val pages: Int)

    private fun at(): At {
        await {
            val ch = vm.reader?.chapter?.valueOrNull
            ch != null && (ch.nextId.isEmpty() || prefetched?.itemId == ch.nextId) &&
                compose.onAllNodes(hasText("页", substring = true)).fetchSemanticsNodes().isNotEmpty()
        }
        compose.idleMain()
        val meta = compose.onAllNodes(hasText("章 · ", substring = true)).fetchSemanticsNodes().single()
            .config[SemanticsProperties.Text].joinToString("") { it.text }
        val m = Regex("""(\d+)/\d+章 · (\d+)/(\d+)页""").find(meta) ?: error("footer without a page: $meta")
        val (c, p, n) = m.destructured
        return At(c.toInt(), p.toInt(), n.toInt())
    }

    private fun open(transition: ReaderPageTransition) {
        vm.selectReaderPageTransition(transition)
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                (vm.remote as? RemoteState.Reader)?.let { ReaderScreen(vm, it) }
            }
        }
        compose.runMain { vm.openReader(book, ids[0]) }
    }

    /** Pages forward from chapter 1's top to chapter 3, then back to chapter 1, recording every stop. */
    private fun walk(next: () -> Unit, prev: () -> Unit): List<At> {
        val trail = mutableListOf(at())
        while (trail.last().chapter < 3) {
            next()
            trail += at()
            check(trail.size < 60) { "never reached chapter 3: $trail" }
        }
        while (trail.last().chapter > 1) {
            prev()
            trail += at()
            check(trail.size < 120) { "never returned to chapter 1: $trail" }
        }
        return trail
    }

    /** Each stop is one page after (or before) the last: the next page, or the first page of the next chapter. */
    private fun assertWalkedEveryPage(trail: List<At>) {
        val turnAround = trail.indexOfFirst { it.chapter == 3 }
        val forward = trail.subList(0, turnAround + 1)
        val back = trail.subList(turnAround, trail.size)
        val pages = forward.groupBy { it.chapter }.mapValues { (_, stops) -> stops.first().pages }
        val expectedForward = (1..3).flatMap { c -> (1..if (c == 3) 1 else pages.getValue(c)).map { At(c, it, pages.getValue(c)) } }
        val expectedBack = expectedForward.reversed().dropLast(pages.getValue(1) - 1)
        assertTrue("chapter 2 spans several pages: $trail", pages.getValue(2) > 2)
        assertEquals("forward through chapters 1→2→3", expectedForward, forward)
        assertEquals("back through chapters 3→2→1", expectedBack, back)
    }

    private fun tap(fraction: Float) = compose.onRoot().performTouchInput { click(Offset(width * fraction, height / 2f)) }

    @Test fun tapsWalkEveryPageAcrossThreeChaptersWithTheSlide() {
        open(ReaderPageTransition.SLIDE)
        assertWalkedEveryPage(walk(next = { tap(0.9f) }, prev = { tap(0.1f) }))
    }

    @Test fun tapsWalkEveryPageAcrossThreeChaptersWithoutAnimation() {
        open(ReaderPageTransition.NONE)
        assertWalkedEveryPage(walk(next = { tap(0.9f) }, prev = { tap(0.1f) }))
    }

    @Test fun swipesWalkEveryPageAcrossThreeChapters() {
        open(ReaderPageTransition.SLIDE)
        assertWalkedEveryPage(walk(
            next = { compose.onRoot().performTouchInput { swipeLeft() } },
            prev = { compose.onRoot().performTouchInput { swipeRight() } },
        ))
    }

    @Test fun volumeKeysWalkEveryPageAcrossThreeChapters() {
        open(ReaderPageTransition.SLIDE)
        assertWalkedEveryPage(walk(next = { compose.runMain { vm.turnPage(1) } }, prev = { compose.runMain { vm.turnPage(-1) } }))
    }
}
