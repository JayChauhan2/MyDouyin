package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.phone.CommentSwipe
import dev.margbug.mydouyin.tv.ui.phone.CommentsController
import dev.margbug.mydouyin.tv.ui.phone.PhoneCommentsSheet
import dev.margbug.mydouyin.tv.ui.phone.commentTargetFor
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** #1212: a sideways swipe over the comments carries the whole sheet away and closes it, without a second slide down. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w412dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class CommentSheetSlide1212Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val server = MockWebServer()
    private var dismissed = 0
    private var authorOpened = 0

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = MockResponse().addHeader("Connection", "close").setBody(
                CoreJson.encodeToString(CommentPage((1..30).map { Comment("c$it", author = "网友$it", text = "评论$it") })),
            )
        }
        server.start()
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))
        compose.setContent {
            val scope = rememberCoroutineScope()
            val controller = androidx.compose.runtime.remember {
                CommentsController(core, scope, commentTargetFor(PlaySession("s", Mode.DOUYIN, "v1", streamUrl = "")), onMessage = {})
            }
            PhoneCommentsSheet(controller, core, swipe = CommentSwipe { authorOpened++ }) { dismissed++ }
        }
        compose.waitUntil(60_000) { runCatching { compose.onNodeWithText("评论2").assertIsDisplayed() }.isSuccess }
        compose.mainClock.autoAdvance = false
        compose.mainClock.advanceTimeBy(1_000)
    }

    @After fun tearDown() = server.shutdown()

    private fun pixel(x: Float, y: Float): Color = compose.onRoot().captureToImage().toPixelMap().let { it[x.toInt(), y.toInt()] }

    @Test fun theDrawerMovesWithTheFingerNotJustItsComments() {
        val root = compose.onRoot().fetchSemanticsNode().size
        val density = compose.activity.resources.displayMetrics.density
        // The grabber row's empty left part: drawer, not comment, until the drawer itself moves.
        val sheet = Offset(40 * density, root.height * 0.32f + 8 * density)
        val above = Offset(sheet.x, root.height * 0.2f)
        val resting = pixel(sheet.x, sheet.y)
        assertNotEquals(pixel(above.x, above.y), resting)
        compose.onRoot().performTouchInput {
            down(Offset(width * 0.2f, height * 0.65f))
            repeat(4) { moveBy(Offset(width * 0.05f, 0f)) }
        }
        compose.mainClock.advanceTimeByFrame()
        // Where the drawer was is now just the scrim over the stage, as above it.
        assertEquals(pixel(above.x, above.y), pixel(sheet.x, sheet.y))
        compose.onRoot().performTouchInput { up() }
    }

    @Test fun rightSwipeClosesAsTheSlideEnds() {
        compose.onRoot().performTouchInput { swipe(Offset(width * 0.2f, height * 0.65f), Offset(width * 0.85f, height * 0.66f), 200) }
        // The 180 ms slide out, not that plus the sheet's 220 ms slide down.
        compose.mainClock.advanceTimeBy(250)
        assertEquals(1, dismissed)
        compose.mainClock.advanceTimeBy(1_000)
        assertEquals(1, dismissed)
        assertEquals(0, authorOpened)
    }

    @Test fun leftSwipeClosesAndOpensTheAuthor() {
        compose.onRoot().performTouchInput { swipe(Offset(width * 0.85f, height * 0.65f), Offset(width * 0.2f, height * 0.66f), 200) }
        compose.mainClock.advanceTimeBy(250)
        assertEquals(1, dismissed)
        assertEquals(1, authorOpened)
    }
}
