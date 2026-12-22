package dev.margbug.mydouyin.tv.ui

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.test.click
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.TextFieldValue
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentLikeResult
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CommentReply
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.CommentRow
import dev.margbug.mydouyin.tv.ui.phone.CommentScope
import dev.margbug.mydouyin.tv.ui.phone.CommentThread
import dev.margbug.mydouyin.tv.ui.phone.CommentsController
import dev.margbug.mydouyin.tv.ui.phone.PhoneCommentsSheet
import dev.margbug.mydouyin.tv.ui.phone.commentRows
import dev.margbug.mydouyin.tv.ui.phone.commentTargetFor
import dev.margbug.mydouyin.tv.ui.phone.deleteEmoteBackward
import dev.margbug.mydouyin.tv.ui.phone.douyinCommentTime
import dev.margbug.mydouyin.tv.ui.phone.insertEmote
import dev.margbug.mydouyin.tv.ui.phone.orderComments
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

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
class PhoneCommentsTest {
    @get:Rule val compose = createComposeRule()

    private lateinit var server: MockWebServer
    private val posts = CopyOnWriteArrayList<String>()
    @Volatile private var likeFails = false

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val url = request.requestUrl ?: return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                return when (url.encodedPath) {
                    "/api/v1/modes/douyin/comments" -> if (request.method == "POST") {
                        posts += request.body.readUtf8()
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(Comment("mine", author = "我", text = "新评论")))
                    } else {
                        val page = CommentPage(
                            items = listOf(
                                Comment("a", author = "甲", text = "普通评论", likeCount = 3),
                                Comment("b", author = "乙", text = "置顶评论", likeCount = 1, pinned = true, replyCount = 4,
                                    replies = listOf(CommentReply("丙", "楼中楼", id = "b1"))),
                            ),
                            canPost = true,
                            total = 2,
                        )
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(page))
                    }
                    "/api/v1/modes/douyin/comments/like" ->
                        if (likeFails) MockResponse().addHeader("Connection", "close").setResponseCode(500).setBody("""{"code":"upstream","message":"点赞失败"}""")
                        else MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentLikeResult(liked = true)))
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After fun tearDown() = server.shutdown()

    @Test fun pinnedLeadsAndRepliesShowInlineWithExpandLine() {
        val items = listOf(Comment("a", likeCount = 3), Comment("b", likeCount = 9), Comment("p", likeCount = 0, pinned = true))
        assertEquals(listOf("p", "b", "a"), orderComments(items, byTime = false).map { it.id })
        assertEquals(listOf("p", "a", "b"), orderComments(items, byTime = true).map { it.id })

        val root = Comment("r", replyCount = 3, replies = listOf(CommentReply("x", "一", id = "r1")))
        val rows = commentRows(listOf(root), CommentThread())
        assertEquals(listOf("c:r", "r:r:r1", "x:r"), rows.map { it.key })
        assertEquals(CommentRow.Controls("r", "展开更多", canCollapse = true), rows.last())
        val collapsed = commentRows(listOf(root), CommentThread(collapsed = setOf("r")))
        assertEquals(CommentRow.Controls("r", "展开 3 条回复", canCollapse = false), collapsed.last())
    }

    @Test fun emoteKeysTypeAtTheCaretAndDeleteWholeEmotes() {
        val typed = insertEmote(TextFieldValue("好看", TextRange(1)), "[赞]")
        assertEquals("好[赞]看", typed.text)
        assertEquals(TextRange(4), typed.selection)
        assertEquals("好看", deleteEmoteBackward(typed).text)
        assertEquals("好", deleteEmoteBackward(TextFieldValue("好😀", TextRange(3))).text)
    }

    @Test fun hongguoCommentsOpenOnTheEpisodeTab() {
        val session = PlaySession("s", Mode.HONGGUO, "series1", streamUrl = "", episodes = listOf(Episode(0, "ep1"), Episode(1, "ep2")), currentEpisodeIndex = 1)
        val target = commentTargetFor(session)
        assertTrue(target.hasEpisodeTab)
        assertEquals(2, target.episodeNumber)
        assertEquals("series1:ep2", target.idFor(CommentScope.EPISODE))
        assertEquals("series1", target.idFor(CommentScope.SERIES))
        assertEquals(false, commentTargetFor(session.copy(source = Mode.DOUYIN)).hasEpisodeTab)
    }

    @Test fun sheetLikesOptimisticallyRollsBackCopiesAllAndPosts() {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        val messages = CopyOnWriteArrayList<String>()
        lateinit var controller: CommentsController
        compose.setContent {
            val scope = rememberCoroutineScope()
            controller = androidx.compose.runtime.remember {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", Mode.DOUYIN, "v1", streamUrl = "")), onMessage = { messages += it })
            }
            PhoneCommentsSheet(controller, core) {}
        }
        waitFor { compose.onAllNodes(hasText("普通评论")).fetchSemanticsNodes().isNotEmpty() }
        // Pinned first even though it has fewer likes; replies start collapsed like iOS until tapped.
        compose.onNodeWithText("展开 4 条回复").assertExists().performClick()
        compose.onNodeWithText("楼中楼").assertExists()
        compose.onNodeWithText("展开更多").assertExists()
        compose.onNodeWithText("收起").performClick()
        compose.onNodeWithText("展开 4 条回复").assertExists()

        likeFails = true
        compose.runOnIdle {
            controller.toggleLike("a")
            assertEquals(true, controller.thread.items.first { it.id == "a" }.liked)
        }
        waitFor { controller.thread.items.first { it.id == "a" }.liked.not() }
        assertEquals(3L, controller.thread.items.first { it.id == "a" }.likeCount)
        likeFails = false
        compose.runOnIdle { controller.toggleLike("a") }
        waitFor { controller.thread.items.first { it.id == "a" }.liked }
        assertEquals(4L, controller.thread.items.first { it.id == "a" }.likeCount)

        val row = compose.onNodeWithText("普通评论")
        row.performTouchInput { down(center) }
        compose.mainClock.advanceTimeBy(1_000)
        row.performTouchInput { up() }
        compose.onNodeWithText("复制全部评论").performTouchInput { click() }
        val clipboard = RuntimeEnvironment.getApplication().getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val copied = clipboard.primaryClip?.getItemAt(0)?.text?.toString().orEmpty()
        assertTrue(copied, copied.startsWith("乙：置顶评论\n\n甲：普通评论"))

        compose.onNodeWithContentDescription("评论输入框").performTextInput("新评论")
        compose.onNode(hasText("发送") and hasClickAction()).performClick()
        waitFor { posts.isNotEmpty() && compose.onAllNodes(hasText("新评论")).fetchSemanticsNodes().isNotEmpty() }
        assertTrue(posts.single(), posts.single().contains("\"text\":\"新评论\""))
        assertTrue(messages.contains("评论已发布"))
    }

    @Test fun douyinCommentTimeFormatsLikeIos() {
        val cal = java.util.Calendar.getInstance().apply { set(2026, java.util.Calendar.DECEMBER, 16, 12, 0, 0) }
        val now = cal.timeInMillis
        assertEquals("今天 09:30", douyinCommentTime("2026-12-16 09:30", now))
        assertEquals("昨天 21:15", douyinCommentTime("2026-12-15 21:15", now))
        assertEquals("11-05", douyinCommentTime("2026-11-05 03:46", now))
        assertEquals("2025-11-05", douyinCommentTime("2025-11-05 03:46", now))
        assertEquals("3小时前", douyinCommentTime("3小时前", now))
    }

    private fun waitFor(condition: () -> Boolean) {
        compose.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            condition()
        }
    }
}
