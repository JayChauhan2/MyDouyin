package dev.margbug.mydouyin.tv.player

import android.os.Looper
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.click
import androidx.compose.ui.test.swipe
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.media3.common.AudioAttributes
import androidx.media3.common.DeviceInfo
import androidx.media3.common.MediaMetadata
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.Timeline
import androidx.media3.common.TrackSelectionParameters
import androidx.media3.common.Tracks
import androidx.media3.common.VideoSize
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.Size
import androidx.media3.exoplayer.ExoPlayer
import dev.margbug.mydouyin.tv.core.Comment
import dev.margbug.mydouyin.tv.core.CommentPage
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TapToPause
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.ShortPhase
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.CoreUi
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.phone.HEART_BURST_TAG
import dev.margbug.mydouyin.tv.ui.phone.ShortCellMode
import dev.margbug.mydouyin.tv.ui.phone.scrubClockText
import dev.margbug.mydouyin.tv.ui.phone.shortCellMode
import java.lang.reflect.Proxy
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.serialization.encodeToString
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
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
class PhoneShortFeedTest {
    @get:Rule val compose = createComposeRule()

    private lateinit var server: MockWebServer
    private val plays = CopyOnWriteArrayList<String>()
    private val closes = CopyOnWriteArrayList<String>()
    private val interacts = CopyOnWriteArrayList<String>()
    private val commentFetches = CopyOnWriteArrayList<String>()
    private val vms = mutableListOf<AppViewModel>()

    @Before fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl?.encodedPath.orEmpty()
                return when {
                    path == "/api/v1/auth/status" -> MockResponse().addHeader("Connection", "close").setBody("""{"modes":{}}""")
                    path == "/api/v1/play" && request.method == "POST" -> {
                        val req = CoreJson.decodeFromString(PlayRequest.serializer(), request.body.readUtf8())
                        plays += req.id
                        // Only the pool test resolves pages; the UI test drives the controller by hand.
                        if (!req.id.startsWith("p")) MockResponse().addHeader("Connection", "close").setResponseCode(404).setBody("{}")
                        else MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(session(req.id, sessionId = "warm-${req.id}")))
                    }
                    path.startsWith("/api/v1/play/") && request.method == "DELETE" -> {
                        closes += path.substringAfterLast('/')
                        MockResponse().addHeader("Connection", "close").setBody("{}")
                    }
                    path == "/api/v1/play/interact" -> {
                        interacts += request.body.readUtf8()
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(PlayActions(canLike = true, liked = true, likeCount = 8)))
                    }
                    path == "/api/v1/modes/douyin/comments" -> {
                        commentFetches += path
                        MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(CommentPage(listOf(Comment("c1", author = "观众", text = "手机评论")))))
                    }
                    else -> MockResponse().addHeader("Connection", "close").setBody("{}")
                }
            }
        }
        server.start()
    }

    @After fun tearDown() {
        vms.forEach { runCatching { it.playback.close() } }
        server.shutdown()
    }

    private fun session(id: String, sessionId: String = "s-$id", live: Boolean = false) = PlaySession(
        sessionId = sessionId, source = Mode.DOUYIN, id = id, title = "标题 $id", author = "作者",
        streamUrl = server.url("/$id.mp4").toString(), isLive = live, isVertical = true, durationSec = 180,
        actions = PlayActions(canLike = true, canCollect = true, likeCount = 7),
    )

    private fun core() = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString(), token = "t"))

    @Test fun poolKeepsNeighboursAndWarmsOnlyTheNextNonLivePage() {
        val pages = (0..4).map { FeedPoolEntry(PlayRequest(Mode.DOUYIN, "p$it"), isLive = it == 3) }
        assertEquals(PoolPlan(setOf(0, 1, 2), 2), planFeedPool(1, pages, 3))
        assertEquals(PoolPlan(setOf(1, 2), null), planFeedPool(2, pages, 3))
        assertEquals(PoolPlan(setOf(1), 1), planFeedPool(0, pages, 1))
        assertEquals(PoolPlan(emptySet(), null), planFeedPool(0, pages, 0))
        assertEquals(0, feedPoolCapacity(isTv = true, lowRam = false))
        assertEquals(1, feedPoolCapacity(isTv = false, lowRam = true))
        assertEquals(3, feedPoolCapacity(isTv = false, lowRam = false))
    }

    @Test fun poolWarmsTheNextPageMutedOnTheViewModelsSharedSessionAndNeverClosesIt() {
        val created = mutableListOf<FakePlayer>()
        val shared = mutableListOf<String>()
        val scope = MainScope()
        // The view model's prefetch: one session per page, which the pool only borrows.
        val pool = PhoneFeedPlayerPool(
            RuntimeEnvironment.getApplication(), scope, ::core, capacity = 3,
            sharedSession = { req -> shared += req.id; session(req.id, sessionId = "shared-${req.id}") },
        ) { FakePlayer().also { created += it }.proxy }
        val pages = (0..3).map { FeedPoolEntry(PlayRequest(Mode.DOUYIN, "p$it"), isLive = false) }
        try {
            pool.activate(0, pages)
            poll { created.firstOrNull()?.prepared == true }
            assertEquals(listOf("p1"), shared)
            assertTrue("the pool asks the core for nothing itself", plays.isEmpty())
            assertEquals(1, pool.slotFor(1)?.index)
            assertEquals(0f, created.single().volume)
            assertFalse(created.single().playWhenReady)

            pool.activate(1, pages)
            poll { created.size == 2 && created[1].prepared }
            assertEquals(listOf("p1", "p2"), shared)
            assertEquals("the old next page stays as the active page's still frame", 1, pool.slotFor(1)?.index)

            pool.releaseAll()
            ShadowLooper.idleMainLooper()
            assertTrue(created.all { it.released })
            assertNull(pool.slotFor(1))
            assertTrue("shared sessions stay the view model's to close", closes.isEmpty())
        } finally {
            scope.cancel()
        }
    }

    @Test fun poolSkipsAPageTheViewModelHasNoSessionFor() {
        val created = mutableListOf<FakePlayer>()
        val scope = MainScope()
        val pool = PhoneFeedPlayerPool(RuntimeEnvironment.getApplication(), scope, ::core, capacity = 3, sharedSession = { null }) {
            FakePlayer().also { created += it }.proxy
        }
        try {
            pool.activate(0, (0..2).map { FeedPoolEntry(PlayRequest(Mode.DOUYIN, "p$it"), isLive = false) })
            ShadowLooper.idleMainLooper()
            assertTrue(created.isEmpty())
            assertNull(pool.slotFor(1))
            assertTrue(plays.isEmpty())
        } finally {
            scope.cancel()
        }
    }

    @Test fun cellModesAndScrubClock() {
        val dy = session("a")
        assertEquals(ShortCellMode.SHORT_VIDEO, shortCellMode(dy, null, embedded = false))
        assertEquals(ShortCellMode.LIVE, shortCellMode(dy.copy(isLive = true), null, embedded = false))
        val hg = dy.copy(source = Mode.HONGGUO)
        assertEquals(ShortCellMode.DRAMA_BINGE, shortCellMode(hg, null, embedded = false))
        assertEquals(ShortCellMode.DRAMA_RECOMMEND, shortCellMode(hg, null, embedded = true))
        assertEquals("01:00 / 03:00 +15s", scrubClockText(60_000, 180_000, 45_000))
        assertEquals("00:30 / 03:00 -15s", scrubClockText(30_000, 180_000, 45_000))
    }

    @Test fun tapPausesDoubleTapLikesMoreSheetCleansAndRailOpensComments() {
        val vm = readyVm()
        // Tap pauses and double tap likes under 单击暂停; the default 双击暂停 is the test below (#868).
        vm.pinTapToPause(TapToPause.SINGLE)
        val player = FakePlayer(playWhenReady = true)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            attach(vm.playback, player.proxy)
            vm.playback.applyOpenedState(session("dy-1"), PlayRequest(Mode.DOUYIN, "dy-1"))
            vm.playback.onFirstFrameRendered()
        }
        compose.waitForIdle()
        assertTrue(vm.remote is RemoteState.ShortFeed)
        compose.onNodeWithContentDescription("播放进度").assertExists()
        compose.onNodeWithText("@作者").assertExists()

        // Single tap pauses once the double-tap window passes, and shows the play glyph.
        compose.onRoot().performTouchInput { click(center) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        assertFalse(player.playWhenReady)
        compose.onNodeWithContentDescription("已暂停").assertExists()
        compose.onRoot().performTouchInput { click(center) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        assertTrue(player.playWhenReady)
        compose.onNodeWithContentDescription("已暂停").assertDoesNotExist()

        // Double tap likes (and does not pause).
        compose.onRoot().performTouchInput { doubleClick(center) }
        waitFor { interacts.isNotEmpty() }
        assertTrue(interacts.single(), interacts.single().contains("\"action\":\"like\"") && interacts.single().contains("\"id\":\"dy-1\""))
        assertTrue(player.playWhenReady)

        // Share / more → 清屏 hides the chrome; 退出清屏 brings it back.
        compose.onNodeWithContentDescription("分享和更多").performClick()
        compose.waitForIdle()
        assertEquals(ShortPhase.OPTIONS, (vm.remote as RemoteState.ShortFeed).phase)
        compose.onNodeWithText("画面缩放").assertExists()
        compose.onNodeWithText("清屏").performClick()
        compose.waitForIdle()
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as RemoteState.ShortFeed).phase)
        compose.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        compose.onNodeWithContentDescription("分享和更多").assertDoesNotExist()
        compose.onNodeWithText("退出清屏").performClick()
        compose.waitForIdle()
        compose.onNodeWithContentDescription("播放进度").assertExists()

        // The rail's comment button opens the phone comment sheet.
        compose.onNodeWithContentDescription("评论").performClick()
        compose.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            compose.onAllNodes(hasText("手机评论")).fetchSemanticsNodes().isNotEmpty()
        }
        assertEquals(ShortPhase.SIDE_DRAWER, (vm.remote as RemoteState.ShortFeed).phase)
        compose.waitForIdle()
        assertEquals("the sheet's own controller fetches the page; the view model fetches none", 1, commentFetches.size)
        compose.onNodeWithContentDescription("关闭评论").performClick()
        compose.waitForIdle()
        assertEquals(ShortPhase.FEED_PLAYING, (vm.remote as RemoteState.ShortFeed).phase)
    }

    /** 双击暂停 on a video without likes; one with likes taps as Douyin's whatever the setting (#988, below). */
    @Test fun doubleTapPauseTapShowsAndHidesTheControlsAndDoubleTapPauses() {
        val vm = readyVm()
        assertEquals(TapToPause.DOUBLE, vm.settings.tapToPause)
        val player = FakePlayer(playWhenReady = true)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            attach(vm.playback, player.proxy)
            vm.playback.applyOpenedState(session("dy-1").copy(actions = PlayActions()), PlayRequest(Mode.DOUYIN, "dy-1"))
            vm.playback.onFirstFrameRendered()
        }
        compose.waitForIdle()
        compose.onNodeWithText("@作者").assertExists()

        // A single tap hides the caption, rail and scrubber and keeps playing; the next one brings them back.
        compose.onRoot().performTouchInput { click(center) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        assertTrue(player.playWhenReady)
        compose.onNodeWithText("@作者").assertDoesNotExist()
        compose.onNodeWithContentDescription("播放进度").assertDoesNotExist()
        compose.onNodeWithText("退出清屏").assertDoesNotExist()
        compose.onRoot().performTouchInput { click(center) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        assertTrue(player.playWhenReady)
        compose.onNodeWithText("@作者").assertExists()

        // A double tap pauses and plays, and likes nothing.
        compose.onRoot().performTouchInput { doubleClick(center) }
        compose.waitForIdle()
        assertFalse(player.playWhenReady)
        compose.onNodeWithContentDescription("已暂停").assertExists()
        compose.onRoot().performTouchInput { doubleClick(center) }
        compose.waitForIdle()
        assertTrue(player.playWhenReady)
        ShadowLooper.idleMainLooper()
        assertTrue(interacts.toString(), interacts.isEmpty())
    }

    /** A Douyin video with likes playing full screen under the default 双击暂停; its player is returned. */
    private fun playLikeable(vm: AppViewModel, liked: Boolean): FakePlayer {
        assertEquals(TapToPause.DOUBLE, vm.settings.tapToPause)
        val player = FakePlayer(playWhenReady = true)
        val actions = PlayActions(canLike = true, liked = liked, likeCount = if (liked) 8 else 7)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            attach(vm.playback, player.proxy)
            vm.playback.applyOpenedState(session("dy-1").copy(actions = actions), PlayRequest(Mode.DOUYIN, "dy-1"))
            vm.playback.onFirstFrameRendered()
        }
        compose.waitForIdle()
        return player
    }

    private fun heartShown() = compose.onAllNodesWithTag(HEART_BURST_TAG).fetchSemanticsNodes().isNotEmpty()

    /** #988: under the default 双击暂停 a double tap on a Douyin video likes it at once, with a heart, and plays on. */
    @Test fun doubleTapLikesAnUnlikedVideoWithAHeart() {
        val vm = readyVm()
        val player = playLikeable(vm, liked = false)
        compose.onNodeWithContentDescription("点赞").assertExists()
        compose.mainClock.autoAdvance = false
        compose.onRoot().performTouchInput { doubleClick(Offset(width * 0.4f, height * 0.45f)) }
        compose.mainClock.advanceTimeBy(100)
        assertTrue("heart where the finger was", heartShown())
        assertEquals("liked before the site answers", true, vm.playback.session?.actions?.liked)
        assertEquals(8L, vm.playback.session?.actions?.likeCount)
        compose.mainClock.autoAdvance = true
        compose.onNodeWithContentDescription("取消点赞").assertExists()
        waitFor { interacts.isNotEmpty() }
        val sent = interacts.single()
        assertTrue(sent, sent.contains("\"action\":\"like\"") && sent.contains("\"id\":\"dy-1\""))
        assertTrue("a double tap never pauses", player.playWhenReady)
        compose.onNodeWithContentDescription("已暂停").assertDoesNotExist()
    }

    /** #988: a double tap on a liked video shows the heart again and never takes the like back. */
    @Test fun doubleTapOnALikedVideoShowsTheHeartAndKeepsTheLike() {
        val vm = readyVm()
        val player = playLikeable(vm, liked = true)
        repeat(2) {
            compose.mainClock.autoAdvance = false
            compose.onRoot().performTouchInput { doubleClick(Offset(width * 0.4f, height * 0.45f)) }
            compose.mainClock.advanceTimeBy(100)
            assertTrue("heart over a liked video", heartShown())
            compose.mainClock.autoAdvance = true
            compose.waitForIdle()
        }
        ShadowLooper.idleMainLooper()
        assertTrue("nothing sent: $interacts", interacts.isEmpty())
        assertEquals(true, vm.playback.session?.actions?.liked)
        assertEquals(8L, vm.playback.session?.actions?.likeCount)
        assertTrue(player.playWhenReady)
    }

    /** #988: with the double tap the like, the tap pauses and plays, and a hold still plays at 2× (#985). */
    @Test fun tapPausesAndHoldBoostsAlongsideTheDoubleTapLike() {
        val vm = readyVm()
        val player = playLikeable(vm, liked = false)
        compose.onRoot().performTouchInput { click(Offset(width * 0.4f, height * 0.45f)) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        assertFalse(player.playWhenReady)
        compose.onNodeWithContentDescription("已暂停").assertExists()
        compose.onRoot().performTouchInput { click(Offset(width * 0.4f, height * 0.45f)) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        assertTrue(player.playWhenReady)

        compose.onRoot().performTouchInput { down(Offset(width * 0.4f, height * 0.45f)) }
        compose.mainClock.advanceTimeBy(800)
        compose.runOnIdle { assertTrue(vm.playback.boosted) }
        compose.onRoot().performTouchInput { up() }
        compose.runOnIdle { assertFalse(vm.playback.boosted) }
        assertTrue(player.playWhenReady)
        ShadowLooper.idleMainLooper()
        assertTrue("taps and holds like nothing: $interacts", interacts.isEmpty())
    }

    /** #1095: with 双击点赞 off, 双击暂停 holds on a Douyin video too: the double tap pauses and likes nothing. */
    @Test fun doubleTapPausesALikeableVideoWithTheDoubleTapLikeOff() {
        val vm = readyVm()
        vm.pinDoubleTapLike(false)
        val player = playLikeable(vm, liked = false)
        compose.mainClock.autoAdvance = false
        compose.onRoot().performTouchInput { doubleClick(Offset(width * 0.4f, height * 0.45f)) }
        compose.mainClock.advanceTimeBy(100)
        assertFalse("no heart without the like", heartShown())
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
        assertFalse("the double tap pauses", player.playWhenReady)
        compose.onNodeWithContentDescription("已暂停").assertExists()
        assertEquals(false, vm.playback.session?.actions?.liked)
        compose.onRoot().performTouchInput { doubleClick(Offset(width * 0.4f, height * 0.45f)) }
        compose.waitForIdle()
        assertTrue(player.playWhenReady)
        // The tap shows or hides the controls and keeps playing.
        compose.onRoot().performTouchInput { click(Offset(width * 0.4f, height * 0.45f)) }
        compose.mainClock.advanceTimeBy(400)
        compose.waitForIdle()
        assertTrue(player.playWhenReady)
        compose.onNodeWithText("@作者").assertDoesNotExist()
        ShadowLooper.idleMainLooper()
        assertTrue("nothing liked: $interacts", interacts.isEmpty())
    }

    /** A Douyin video by 作者甲 playing full screen, pushed from a page without top tabs; its player is returned. */
    private fun playPushedDouyin(vm: AppViewModel): FakePlayer {
        val player = FakePlayer(playWhenReady = true)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runOnIdle {
            vm.intent(UiIntent.PlayShort)
            attach(vm.playback, player.proxy)
            vm.playback.applyOpenedState(session("dy-1").copy(authorId = "sec-author"), PlayRequest(Mode.DOUYIN, "dy-1"))
            vm.playback.onFirstFrameRendered()
        }
        compose.waitForIdle()
        return player
    }

    /** A sideways swipe across the stage at [y], a fraction of its height. */
    private fun sideways(y: Float, leftward: Boolean) = compose.onRoot().performTouchInput {
        val (from, to) = if (leftward) 0.7f to 0.2f else 0.2f to 0.7f
        swipe(Offset(width * from, height * y), Offset(width * to, height * y), durationMillis = 200)
    }

    @Test fun sidewaysZonesSplitTheStageByQuarters() {
        for (y in listOf(0f, 10f, 24.9f)) assertEquals(SidewaysZone.TOP, sidewaysZone(y, 100f))
        for (y in listOf(25f, 50f, 75f)) assertEquals(SidewaysZone.MIDDLE, sidewaysZone(y, 100f))
        for (y in listOf(75.1f, 90f, 100f)) assertEquals(SidewaysZone.BOTTOM, sidewaysZone(y, 100f))
    }

    @Test fun leftSwipeInTheMiddleOpensTheAuthorAndSeeksNothing() {
        val vm = readyVm()
        val player = playPushedDouyin(vm)
        sideways(0.5f, leftward = true)
        waitFor { vm.creator != null }
        assertEquals("sec-author", vm.creator?.authorId)
        assertTrue("the middle never seeks: ${player.seeks}", player.seeks.isEmpty())
    }

    @Test fun rightSwipeInTheMiddleNeitherSeeksNorOpensTheAuthor() {
        val vm = readyVm()
        val player = playPushedDouyin(vm)
        compose.onRoot().performTouchInput {
            down(Offset(width * 0.2f, height * 0.5f))
            moveBy(Offset(width / 4f, 0f))
        }
        compose.onNodeWithText("01:00 / 03:00 (+15s)").assertDoesNotExist()
        compose.onRoot().performTouchInput { up() }
        compose.waitForIdle()
        ShadowLooper.idleMainLooper()
        assertTrue(player.seeks.toString(), player.seeks.isEmpty())
        assertNull(vm.creator)
        assertTrue(vm.remote is RemoteState.ShortFeed)
    }

    @Test fun leftSwipeInTheTopQuarterWithoutTopTabsOpensTheAuthor() {
        val vm = readyVm()
        val player = playPushedDouyin(vm)
        sideways(0.18f, leftward = true)
        waitFor { vm.creator != null }
        assertEquals("sec-author", vm.creator?.authorId)
        assertTrue(player.seeks.toString(), player.seeks.isEmpty())
    }

    @Test fun sidewaysDragInTheBottomQuarterSeeksWithItsPreviewAndOpensNothing() {
        val vm = readyVm()
        val player = playPushedDouyin(vm)
        val stage = compose.onRoot()
        stage.performTouchInput {
            down(Offset(width * 0.3f, height * 0.8f))
            moveBy(Offset(width / 4f, 0f))
        }
        compose.onNodeWithText("01:00 / 03:00 (+15s)").assertExists()
        stage.performTouchInput { up() }
        compose.waitForIdle()
        assertEquals(listOf(60_000L), player.seeks.toList())
        stage.performTouchInput {
            down(Offset(width * 0.6f, height * 0.8f))
            moveBy(Offset(-width / 4f, 0f))
            up()
        }
        compose.waitForIdle()
        assertEquals(listOf(60_000L, 30_000L), player.seeks.toList())
        assertNull(vm.creator)
    }

    private fun poll(condition: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!condition()) {
            check(System.currentTimeMillis() < deadline) { "timed out; plays=$plays closes=$closes" }
            ShadowLooper.idleMainLooper()
            Thread.sleep(10)
        }
    }

    private fun waitFor(condition: () -> Boolean) {
        compose.waitUntil(60_000) {
            ShadowLooper.idleMainLooper()
            condition()
        }
    }

    private fun readyVm(): AppViewModel {
        val app = RuntimeEnvironment.getApplication()
        if (app.applicationInfo.nativeLibraryDir == null) app.applicationInfo.nativeLibraryDir = app.cacheDir.absolutePath
        val vm = AppViewModel(app, startRuntime = { _, _ -> dev.margbug.mydouyin.tv.core.CoreStart.LibraryMissing("test") })
        val deadline = System.currentTimeMillis() + 60_000
        while (vm.core == CoreUi.Starting && System.currentTimeMillis() < deadline) {
            Thread.sleep(10)
            ShadowLooper.idleMainLooper()
        }
        AppViewModel::class.java.getDeclaredField("client").apply {
            isAccessible = true
            set(vm, core())
        }
        AppViewModel::class.java.declaredMethods.first { it.name == "setCore" }.apply {
            isAccessible = true
            invoke(vm, CoreUi.Ready)
        }
        vms += vm
        return vm
    }

    private fun attach(pb: PlaybackController, player: ExoPlayer) {
        PlaybackController::class.java.declaredMethods.first { it.name == "setPlayer" }.apply {
            isAccessible = true
            invoke(pb, player)
        }
    }

    /** An ExoPlayer stand-in that records what the pool and the stage do with it. */
    private class FakePlayer(var playWhenReady: Boolean = false) {
        var volume = 1f
        var prepared = false
        var released = false
        val seeks = CopyOnWriteArrayList<Long>()

        val proxy: ExoPlayer = Proxy.newProxyInstance(ExoPlayer::class.java.classLoader, arrayOf(ExoPlayer::class.java)) { _, method, args ->
            when (method.name) {
                "setVolume" -> { volume = args!![0] as Float; Unit }
                "seekTo" -> { (args?.lastOrNull() as? Long)?.let(seeks::add); Unit }
                "getVolume" -> volume
                "prepare" -> { prepared = true; Unit }
                "release" -> { released = true; Unit }
                "setPlayWhenReady" -> { playWhenReady = args!![0] as Boolean; Unit }
                "getPlayWhenReady", "isPlaying" -> playWhenReady
                "getCurrentPosition", "getContentPosition", "getBufferedPosition" -> 45_000L
                "getDuration", "getContentDuration" -> 180_000L
                "getPlaybackState" -> Player.STATE_READY
                "getApplicationLooper" -> Looper.getMainLooper()
                "getAvailableCommands" -> Player.Commands.EMPTY
                "getVideoSize" -> VideoSize.UNKNOWN
                "getCurrentTracks" -> Tracks.EMPTY
                "getCurrentCues" -> CueGroup.EMPTY_TIME_ZERO
                "getCurrentTimeline" -> Timeline.EMPTY
                "getPlaybackParameters" -> PlaybackParameters.DEFAULT
                "getTrackSelectionParameters" -> TrackSelectionParameters.DEFAULT
                "getMediaMetadata", "getPlaylistMetadata" -> MediaMetadata.EMPTY
                "getDeviceInfo" -> DeviceInfo.UNKNOWN
                "getAudioAttributes" -> AudioAttributes.DEFAULT
                "getSurfaceSize" -> Size.UNKNOWN
                "equals" -> false
                "hashCode" -> System.identityHashCode(this)
                "toString" -> "FakePlayer"
                else -> when (method.returnType) {
                    Boolean::class.javaPrimitiveType -> false
                    Int::class.javaPrimitiveType -> 0
                    Long::class.javaPrimitiveType -> 0L
                    Float::class.javaPrimitiveType -> 0f
                    Double::class.javaPrimitiveType -> 0.0
                    else -> null
                }
            }
        } as ExoPlayer
    }
}
