package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Detail
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ReadChapter
import dev.margbug.mydouyin.tv.core.Route
import dev.margbug.mydouyin.tv.remote.RemoteState
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.encodeToString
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
 * #1319: Fanqie subscribed novels pick up newly published chapters instead of
 * staying stuck on cached chapters or showing "全书完" on ongoing works.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h840dp-port-xhdpi")
class FanqieUpdateRefresh1319Test {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val core = PhoneTestCore(compose)
    private val book = MediaCard(Mode.FANQIE, "book-1319", title = "追更小说")
    private val publishedCh3 = AtomicBoolean(false)
    private val chapterRefreshQueries = CopyOnWriteArrayList<String>()
    private val detailRefreshQueries = CopyOnWriteArrayList<String>()

    private fun chapterResponse(item: String): ReadChapter {
        val hasCh3 = publishedCh3.get()
        val ids = if (hasCh3) listOf("c1", "c2", "c3") else listOf("c1", "c2")
        val target = item.ifEmpty { "c2" }
        val idx = ids.indexOf(target).coerceAtLeast(0)
        return ReadChapter(
            bookId = book.id,
            bookTitle = book.title,
            itemId = ids[idx],
            title = "第${idx + 1}章",
            index = idx,
            total = ids.size,
            prevId = ids.getOrElse(idx - 1) { "" },
            nextId = ids.getOrElse(idx + 1) { "" },
            paragraphs = listOf("第${idx + 1}章正文内容。"),
            bookStatus = "连载中",
        )
    }

    @Before
    fun setUp() {
        publishedCh3.set(false)
        chapterRefreshQueries.clear()
        detailRefreshQueries.clear()
        core.start()
        core.route = { req, _ ->
            val url = req.requestUrl!!
            when (url.encodedPath) {
                "/api/v1/modes/fanqie/chapter", "/api/v1/fanqie/chapter" -> {
                    chapterRefreshQueries += "${url.queryParameter("item").orEmpty()}:${url.queryParameter("refresh").orEmpty()}"
                    PhoneTestCore.json(CoreJson.encodeToString(chapterResponse(url.queryParameter("item").orEmpty())))
                }
                "/api/v1/modes/fanqie/detail" -> {
                    detailRefreshQueries += url.queryParameter("refresh").orEmpty()
                    val eps = buildList {
                        add(Episode(0, "c1", "第1章"))
                        add(Episode(1, "c2", "第2章"))
                        if (publishedCh3.get()) add(Episode(2, "c3", "第3章 新更新"))
                    }
                    val det = Detail(
                        card = book.copy(totalEpisodes = eps.size),
                        tags = listOf("玄幻", "连载中"),
                        routes = listOf(Route("toc", "目录", eps)),
                        canCollect = true,
                        collected = true,
                    )
                    PhoneTestCore.json(CoreJson.encodeToString(det))
                }
                "/api/v1/modes/fanqie/progress", "/api/v1/fanqie/progress" -> PhoneTestCore.json("""{"ok":true}""")
                else -> null
            }
        }
    }

    @After
    fun tearDown() {
        core.stop()
    }

    private fun pump() {
        repeat(4) {
            compose.idleMain()
            ShadowLooper.idleMainLooper()
        }
    }

    @Test
    fun endFooterDistinguishesOngoingFromCompletedBooks() {
        val ongoingLast = ReadChapter(bookId = "b1", itemId = "c2", nextId = "", bookStatus = "连载中")
        val unknownLast = ReadChapter(bookId = "b1", itemId = "c2", nextId = "", bookStatus = "")
        val completedLast = ReadChapter(bookId = "b1", itemId = "c2", nextId = "", bookStatus = "已完结")
        val middle = ReadChapter(bookId = "b1", itemId = "c1", nextId = "c2", bookStatus = "连载中")

        assertEquals("已读到最新章节 · 再翻一页检查更新", readerEndFooterText(ongoingLast, isPaged = true))
        assertEquals("已读到最新章节", readerEndFooterText(ongoingLast, isPaged = false))
        assertEquals("已读到最新章节 · 再翻一页检查更新", readerEndFooterText(unknownLast, isPaged = true))
        assertEquals("全书完", readerEndFooterText(completedLast, isPaged = true))
        assertEquals("全书完", readerEndFooterText(completedLast, isPaged = false))
        assertEquals("本章完 · 再翻一页进入下一章", readerEndFooterText(middle, isPaged = true))
    }

    @Test
    fun ongoingBookRefreshesOnOpenAndAdvancesWhenNewChapterPublished() {
        val vm = core.readyVm(Mode.FANQIE)
        vm.selectReaderMode(ReaderMode.PAGED)
        vm.selectReaderPageTransition(ReaderPageTransition.NONE)
        vm.selectReaderAutoScrollSpeed(ReaderAutoScrollSpeed.OFF)

        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides false) {
                (vm.remote as? RemoteState.Reader)?.let { ReaderScreen(vm, it) }
            }
        }

        // 1. Open subscribed book: requests refresh=1 and lands on old last chapter c2 (ongoing).
        compose.runMain { vm.openReader(book) }
        core.await { vm.reader?.chapter?.valueOrNull?.itemId == "c2" }
        pump()

        assertTrue("openReader must request refresh=1 for Fanqie, got $chapterRefreshQueries", chapterRefreshQueries.contains(":1"))
        // Ongoing book must NOT show "全书完".
        assertTrue(compose.onAllNodesWithText("全书完").fetchSemanticsNodes().isEmpty())
        compose.onNodeWithText("已读到最新章节 · 再翻一页检查更新").assertIsDisplayed()

        // 2. Upstream publishes chapter 3; turning forward past c2 checks upstream and opens c3.
        publishedCh3.set(true)
        compose.runMain { vm.turnPage(1) }
        core.await { vm.reader?.chapter?.valueOrNull?.itemId == "c3" }
        pump()

        assertTrue("end-of-book turn must request refresh=1 on c2, got $chapterRefreshQueries", chapterRefreshQueries.contains("c2:1"))
        assertEquals(3, vm.reader?.chapter?.valueOrNull?.total)
        assertEquals("c3", vm.reader?.chapter?.valueOrNull?.itemId)
    }

    @Test
    fun reloadReaderTocRefreshesCatalogAndSyncsOpenChapterNextId() {
        val vm = core.readyVm(Mode.FANQIE)
        vm.selectReaderMode(ReaderMode.PAGED)

        compose.runMain { vm.openReader(book) }
        core.await { vm.reader?.chapter?.valueOrNull?.itemId == "c2" }
        assertEquals("", vm.reader?.chapter?.valueOrNull?.nextId)

        // Upstream publishes chapter 3; refreshing reader TOC loads 3 episodes and updates open chapter's nextId.
        publishedCh3.set(true)
        compose.runMain { vm.reloadReaderToc() }
        core.await { (vm.readerToc?.load as? Load.Ready)?.value?.size == 3 }

        assertTrue("reloadReaderToc must pass refresh=1, got $detailRefreshQueries", detailRefreshQueries.contains("1"))
        assertEquals("c3", vm.reader?.chapter?.valueOrNull?.nextId)
        assertEquals(3, vm.reader?.chapter?.valueOrNull?.total)
    }
}
