package dev.margbug.mydouyin.tv.player

import androidx.media3.exoplayer.ExoPlayer
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class MultiLivePoolTest {
    private val server = MockWebServer()
    private val plays = CopyOnWriteArrayList<PlayRequest>()
    private val closed = CopyOnWriteArrayList<String>()
    private val scope = MainScope()
    private val app = RuntimeEnvironment.getApplication()
    private lateinit var main: ExoPlayer

    @Before fun setUp() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.requestUrl!!.encodedPath
                if (request.method == "DELETE") {
                    closed += path.substringAfterLast('/')
                    return MockResponse().addHeader("Connection", "close").setBody("{}")
                }
                if (path != "/api/v1/play") return MockResponse().addHeader("Connection", "close").setResponseCode(404)
                val req = CoreJson.decodeFromString<PlayRequest>(request.body.readUtf8())
                plays += req
                val session = PlaySession("sid-${req.id}", req.source, req.id, isLive = true, streamUrl = server.url("/live/${req.id}").toString())
                return MockResponse().addHeader("Connection", "close").setBody(CoreJson.encodeToString(session))
            }
        }
        server.start()
        main = ExoPlayer.Builder(app).build()
    }

    @After fun tearDown() {
        main.release()
        scope.cancel()
        server.shutdown()
        ShadowLooper.idleMainLooper()
    }

    private fun waitFor(condition: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!condition()) {
            check(System.currentTimeMillis() < deadline) { "timed out" }
            ShadowLooper.idleMainLooper()
            Thread.sleep(10)
        }
    }

    private fun pool(): MultiLivePlayerPool {
        val core = CoreClient(CoreEndpoint(apiBaseUrl = server.url("/").toString()))
        return MultiLivePlayerPool(
            scope = scope,
            core = { core },
            requestFor = { PlayRequest(it.source, it.id) },
            // The rooms' players open nothing here: the pool's bookkeeping is what is under test.
            playerFor = { _, _ -> ExoPlayer.Builder(app).build() },
            mainPlayer = { main },
        )
    }

    private fun rooms(vararg ids: String) = ids.map { MediaCard(Mode.LIVE, it, author = "主播$it", isLive = true) }

    @Test fun gridRoomsPlayWithKeepLiveAndOnlyTheFocusedRoomIsHeard() {
        val pool = pool()
        pool.setMode(LiveGridMode.QUAD_2X2, rooms("a", "b", "c", "d"))
        // Room 0 is the main player: a 2×2 grid opens three more, never a fourth.
        assertEquals(listOf("a", "b", "c"), pool.tiles.map { it.card.id })
        waitFor { pool.tiles.all { it.player != null } }
        assertEquals(listOf("a", "b", "c"), plays.map { it.id }.sorted())
        assertTrue("every grid room must keep the others alive", plays.all { it.keepLive == true })
        assertEquals(1f, main.volume)
        assertEquals(listOf(0f, 0f, 0f), pool.tiles.map { it.player!!.volume })

        pool.focus(2)
        assertEquals(0f, main.volume)
        assertEquals(listOf(0f, 1f, 0f), pool.tiles.map { it.player!!.volume })
        assertFalse("a room on screen is not opened twice", pool.addRoom(rooms("b").single()))
        pool.release()
        assertEquals(1f, main.volume)
    }

    @Test fun shrinkingAndSingleReleaseExtraPlayersAndCoreSessions() {
        val pool = pool()
        pool.setMode(LiveGridMode.QUAD_2X2, rooms("a", "b", "c"))
        waitFor { pool.tiles.size == 3 && pool.tiles.all { it.player != null } }
        pool.focus(3)

        pool.setMode(LiveGridMode.ONE_PLUS_TWO, emptyList())
        assertEquals(listOf("a", "b"), pool.tiles.map { it.card.id })
        assertEquals("the dropped room's sound goes back to the main room", 0, pool.activeIndex)
        assertEquals(1f, main.volume)
        waitFor { "sid-c" in closed }

        assertTrue(pool.canAdd.not())
        pool.setMode(LiveGridMode.SINGLE, rooms("x"))
        assertTrue(pool.tiles.isEmpty())
        waitFor { closed.containsAll(listOf("sid-a", "sid-b")) }
        assertEquals(listOf("a", "b", "c"), plays.map { it.id }.sorted())
    }

    @Test fun aRoomWhosePlayerTimesOutReleasingIsNotOpenedAgain() {
        val pool = pool()
        pool.setMode(LiveGridMode.ONE_PLUS_TWO, rooms("a", "b"))
        waitFor { pool.tiles.size == 2 && pool.tiles.all { it.player != null } }
        val p = pool.tiles.first().player as ExoPlayer
        releaseTimingOut(p) { pool.release() }
        assertTrue(p.isReleased)
        waitFor { closed.containsAll(listOf("sid-a", "sid-b")) }
        repeat(20) {
            ShadowLooper.idleMainLooper()
            Thread.sleep(15)
        }
        assertEquals("a release timeout is not the room dropping", listOf("a", "b"), plays.map { it.id }.sorted())
    }

    @Test fun gridIsPhoneOnly() {
        assertFalse(MultiLivePlayerPool.isSupported(app, isTv = true))
        assertTrue(MultiLivePlayerPool.isSupported(app, isTv = false))
    }
}
