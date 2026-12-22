package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.idleMain
import dev.margbug.mydouyin.tv.ui.runMain
import android.content.Intent
import android.os.Looper
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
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
import androidx.media3.exoplayer.source.MediaSource
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.CoreEndpoint
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayActions
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppRoot
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.PlaybackQueue
import dev.margbug.mydouyin.tv.ui.loopsOnPhone
import java.lang.reflect.Proxy
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/**
 * The phone's audio lane: it takes over from the video and steps its queue, its MediaSession names
 * the track and routes the lock screen's transport, 听抖音 hands the feed over and back, a short
 * loops while a listened feed advances, and Discover's embedded feed plays in place and stops when
 * the tab changes.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class PhoneAudioSessionTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private val resolved = CopyOnWriteArrayList<PlayRequest>()
    private val scope = MainScope()

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            val path = req.requestUrl!!.encodedPath
            when {
                path == "/api/v1/play" && req.method == "POST" -> {
                    val r = CoreJson.decodeFromString(PlayRequest.serializer(), body)
                    PhoneTestCore.json(CoreJson.encodeToString(douyin(r.id)))
                }
                path == "/api/v1/modes/douyin/channels" ->
                    PhoneTestCore.json("""{"channels":[{"id":"recommend","title":"推荐","kind":"short_feed"},{"id":"hot","title":"热门","kind":"grid"}]}""")
                path == "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(
                    CoreJson.encodeToString(FeedPage(items = cards.take(4))),
                )
                // No media here: players fail fast instead of holding a stream open.
                path.endsWith(".mp4") || path.endsWith(".m4a") -> PhoneTestCore.json("", code = 404)
                else -> null
            }
        }
    }

    private val vms = mutableListOf<AppViewModel>()

    @After fun tearDown() {
        compose.runMain {
            vms.forEach {
                it.audio.stop()
                it.playback.close()
            }
        }
        AudioPlaybackService.sessionPlayer = null
        scope.cancel()
        // Let released players drop their connections before the server goes.
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private val cards = List(6) { MediaCard(Mode.DOUYIN, "d$it", "抖音$it", author = "作者$it", aspect = Aspect.VERTICAL, isVertical = true) }

    private fun douyin(id: String) = PlaySession(
        sessionId = "s-$id", source = Mode.DOUYIN, id = id, title = "标题 $id", author = "作者",
        streamUrl = core.server.url("/$id.mp4").toString(), isVertical = true, durationSec = 30,
        actions = PlayActions(canLike = true, commentCount = 3),
    )

    private val album = PlaySession(
        sessionId = "xm-1", source = Mode.XIMALAYA, id = "album-9", title = "三体广播剧", author = "喜马拉雅出品",
        streamUrl = "", episodes = List(3) { Episode(index = it, id = "ep-$it", title = "第${it + 1}集") },
    )

    private fun client() = CoreClient(CoreEndpoint(apiBaseUrl = core.server.url("/").toString(), token = "t"))

    private suspend fun resolveTrack(req: PlayRequest): PlaySession {
        resolved += req
        return PlaySession(sessionId = "lane-${req.id}-${req.episodeIndex}", source = req.source, id = req.id, streamUrl = core.server.url("/a.m4a").toString())
    }

    /** A lane on [player], or on the production audio player when none is given. */
    private fun lane(onStarted: () -> Unit = {}, autoplay: Boolean = true, player: (() -> ExoPlayer)? = null): PhoneAudioManager {
        val app = compose.activity.application
        if (player == null) return PhoneAudioManager(app, scope, ::client, ::resolveTrack, { autoplay }, onStartedPlaying = onStarted)
        return PhoneAudioManager(app, scope, ::client, ::resolveTrack, { autoplay }, onStartedPlaying = onStarted, newPlayer = { player() })
    }

    private fun poll(condition: () -> Boolean) {
        val deadline = System.currentTimeMillis() + 60_000
        while (!condition()) {
            check(System.currentTimeMillis() < deadline) { "timed out; resolved=$resolved paths=${core.paths()}" }
            ShadowLooper.idleMainLooper()
            Thread.sleep(10)
        }
    }

    @Test fun laneTakesOverFromTheVideoAndAListenedFeedMovesOnAtEachEnd() {
        val fake = FakePlayer()
        var videoPaused = 0
        val lane = lane(onStarted = { videoPaused++ }) { fake.proxy }
        val queue = feedQueue(cards, 1, "douyin/recommend", { PlayRequest(it.source, it.id) }, { "" })!!
        lane.start(queue, positionMs = 7_000)
        poll { fake.prepared }
        assertEquals(listOf("d1"), resolved.map { it.id })
        assertEquals(7_000L, fake.startPositionMs)
        assertTrue(fake.playWhenReady)
        assertEquals("抖音1", fake.metadata.title.toString())
        assertEquals("听抖音", fake.metadata.albumTitle.toString())

        // The lane playing makes the video step aside.
        fake.emitPlaying(true)
        assertEquals(1, videoPaused)
        assertTrue(lane.isPlaying)

        // A listened feed goes on to the next video at the end, and closes the one it left.
        fake.emitState(Player.STATE_ENDED)
        poll { resolved.size == 2 }
        assertEquals("d2", resolved.last().id)
        assertEquals(2, lane.queue?.index)
        poll { core.paths().contains("/api/v1/play/lane-d1-0") }

        val back = lane.stop()!!
        assertEquals(2, back.queue.index)
        assertNull(lane.queue)
        assertTrue(fake.released)
    }

    @Test fun aParkedAlbumResolvesWhereItStoppedAndHaltsAfterItsLastEpisode() {
        val fake = FakePlayer()
        val lane = lane(autoplay = true) { fake.proxy }
        val queue = albumQueue(album.copy(currentEpisodeIndex = 1), PlayRequest(Mode.XIMALAYA, "album-9", routeId = "main"), null, "")
        lane.park(queue, positionMs = 42_000, display = album)
        assertEquals("parked: nothing is asked of the core", 0, resolved.size)
        assertEquals("三体广播剧", lane.nowPlaying?.title)
        assertFalse(lane.isPlaying)

        lane.play()
        poll { fake.prepared }
        assertEquals(PlayRequest(Mode.XIMALAYA, "album-9", routeId = "main", episodeIndex = 1, episodeId = "ep-1"), resolved.single())
        assertEquals(42_000L, fake.startPositionMs)
        assertEquals("第2集", fake.metadata.title.toString())

        lane.skip(1)
        poll { resolved.size == 2 }
        assertEquals("ep-2", resolved.last().episodeId)
        assertFalse("no episode after the last", lane.skip(1))

        fake.emitState(Player.STATE_ENDED)
        ShadowLooper.idleMainLooper()
        assertEquals(2, resolved.size)
        assertFalse(fake.playWhenReady)
        lane.stop()
    }

    @Test fun mediaSessionNamesTheTrackAndRoutesTheLockScreenTransportToTheLane() {
        val lane = lane()
        AudioPlaybackService.sessionPlayer = { lane.sessionPlayer }
        val queue = albumQueue(album, PlayRequest(Mode.XIMALAYA, "album-9"), null, "https://img.example/cover.jpg")
        lane.start(queue.copy(index = 1))
        poll { lane.session != null }
        val controller = Robolectric.buildService(
            AudioPlaybackService::class.java,
            Intent().setAction(AudioPlaybackService.ACTION_UPDATE).putExtra(AudioPlaybackService.EXTRA_TITLE, "第2集"),
        ).create().startCommand(0, 1)
        val service = controller.get()
        try {
            val session = checkNotNull(service.mediaSession) { "a phone player hosts a MediaSession" }
            ShadowLooper.idleMainLooper()
            val meta = session.player.mediaMetadata
            assertEquals("第2集", meta.title.toString())
            assertEquals("喜马拉雅出品", meta.artist.toString())
            assertEquals("三体广播剧", meta.albumTitle.toString())
            assertEquals("https://img.example/cover.jpg", meta.artworkUri.toString())
            assertTrue(session.player.isCommandAvailable(Player.COMMAND_SEEK_TO_NEXT))
            assertTrue(session.player.isCommandAvailable(Player.COMMAND_SEEK_BACK))
            assertEquals(PhoneAudioManager.SEEK_BACK_MS, session.player.seekBackIncrement)
            assertEquals(PhoneAudioManager.SEEK_FORWARD_MS, session.player.seekForwardIncrement)

            val notification = Shadows.shadowOf(service).lastForegroundNotification
            assertEquals(listOf("上一个", "后退15秒", "暂停", "前进30秒", "下一个"), notification.actions.map { it.title.toString() })

            // The notification's next (a headset's next lands on the same player) moves the lane on.
            service.onStartCommand(Intent(service, AudioPlaybackService::class.java).setAction(AudioPlaybackService.ACTION_NEXT), 0, 2)
            poll { resolved.size == 2 }
            assertEquals(2, lane.queue?.index)
            assertEquals("ep-2", resolved.last().episodeId)
            session.player.seekToPrevious()
            poll { resolved.size == 3 }
            assertEquals(1, lane.queue?.index)
        } finally {
            lane.stop()
            controller.destroy()
        }
    }

    @Test fun withAutoplayOffASingleShortLoopsOnThePhoneWhileADramaMovesOn() {
        assertTrue(loopsOnPhone(douyin("d0")))
        assertFalse(loopsOnPhone(douyin("d0").copy(isLive = true)))
        assertFalse(loopsOnPhone(douyin("d0").copy(source = Mode.HONGGUO)))
        assertFalse(loopsOnPhone(douyin("d0").copy(episodes = List(2) { Episode(it) })))

        val vm = feedVm()
        // 自动连播下一集 off (#1144); on, the feed moves on (DouyinAutoplayNext1144Test).
        core.setState(vm, "settings", vm.settings.copy(autoplayNext = false))
        val fake = FakePlayer(playWhenReady = true)
        compose.runMain {
            attach(vm.playback, fake.proxy)
            vm.playback.applyOpenedState(douyin("d0"), PlayRequest(Mode.DOUYIN, "d0"))
            vm.onPlaybackEnded()
        }
        assertEquals(Player.REPEAT_MODE_ONE, fake.repeatMode)
        assertEquals(0L, fake.seeks.last())
        assertEquals("the feed stays on the looping video", 0, vm.playbackQueue?.index)

        core.setState(vm, "settings", vm.settings.copy(autoplayNext = true))
        compose.runMain {
            vm.playback.applyOpenedState(douyin("d0").copy(source = Mode.HONGGUO), PlayRequest(Mode.HONGGUO, "d0"))
            vm.onPlaybackEnded()
        }
        assertEquals(1, vm.playbackQueue?.index)
    }

    @Test fun listeningHandsTheFeedToTheLaneAndBackToTheVideoAtTheTrackItReached() {
        val vm = feedVm()
        val fake = FakePlayer(playWhenReady = true)
        compose.runMain {
            attach(vm.playback, fake.proxy)
            vm.playback.applyOpenedState(douyin("d0"), PlayRequest(Mode.DOUYIN, "d0"))
            vm.startFeedListening()
        }
        assertEquals(AudioLaneKind.FEED, vm.audio.queue?.kind)
        assertEquals(0, vm.audio.queue?.index)
        assertFalse("the video pauses while the feed is listened to", fake.playWhenReady)
        assertEquals("听抖音：锁屏或切到后台也会继续播放，播完接着下一条", vm.toast?.message)

        compose.runMain { vm.audio.skip(1) }
        compose.runMain { vm.stopFeedListening() }
        assertNull(vm.audio.queue)
        assertEquals("返回看视频 lands on the video the lane reached", 1, vm.playbackQueue?.index)
        core.await { core.requests.any { it.first.method == "POST" && it.second.contains("\"id\":\"d1\"") } }
    }

    @Test fun discoverPlaysItsSwipeFeedInPlaceAndStopsWhenTheTabChanges() {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.playback.session?.id == "d0" }
        assertEquals("douyin/recommend", vm.embeddedFeedKey)
        assertTrue(vm.immersiveBrowseChrome)
        assertTrue(vm.remote is dev.margbug.mydouyin.tv.remote.RemoteState.Browse)

        // The rail's 听抖音 badge opens the listen stage over the embedded feed; 返回看视频 leaves it.
        compose.onNodeWithContentDescription("听抖音").performClick()
        core.await { vm.audio.queue?.kind == AudioLaneKind.FEED }
        compose.onNodeWithText("返回看视频").performClick()
        core.await { vm.audio.queue == null }

        // The comment sheet fetches its own page: the view model asks for none.
        compose.onNodeWithContentDescription("评论").performClick()
        core.await { core.paths().any { it.endsWith("/comments") } }
        compose.idleMain()
        assertEquals(1, core.paths().count { it.endsWith("/comments") })
        compose.onNodeWithContentDescription("关闭评论").performClick()
        compose.idleMain()

        compose.runMain { vm.stepShortFeed(1) }
        core.await { vm.playback.session?.id == "d1" }
        val d1Plays = core.requests.count { it.first.requestUrl!!.encodedPath == "/api/v1/play" && it.second.contains("\"id\":\"d1\"") }
        assertEquals("the warm pool and the next-page prefetch share one /play", 1, d1Plays)

        compose.runMain { vm.showPage(Page.SEARCH) }
        core.await { vm.playback.session == null }
        assertNull(vm.embeddedFeedKey)
        assertNull(vm.playbackQueue)

        // Back on the channel it picks up the video it was left on.
        compose.runMain { vm.showPage(Page.FEED) }
        core.await { vm.playback.session?.id == "d1" }
        assertEquals(1, vm.playbackQueue?.index)
    }

    @Test fun aMinimizedAlbumMovesToTheLaneWhenAVideoTakesThePlayerAndComesBackFromTheOrb() {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        val fake = FakePlayer(playWhenReady = true)
        compose.runMain {
            vm.setTouchRouting(true)
            vm.intent(UiIntent.PlayLong(live = false))
            attach(vm.playback, fake.proxy)
            vm.playback.applyOpenedState(album.copy(currentEpisodeIndex = 1), PlayRequest(Mode.XIMALAYA, "album-9", episodeIndex = 1, episodeId = "ep-1"))
            vm.minimizeAudioPlayer()
            // A short video tapped while the album plays behind the tabs.
            vm.openCardForPhone(cards[0], cards.take(3), "douyin/recommend")
        }
        assertEquals(AudioLaneKind.ALBUM, vm.audio.queue?.kind)
        assertEquals(1, vm.audio.queue?.index)
        assertTrue("the orb stays", vm.hasMinimizedAudio)
        assertEquals("三体广播剧", vm.backgroundAudio.session?.title)
        assertFalse("a video pauses the album, it does not end it", vm.backgroundAudio.isPlaying)
        assertEquals(12_000L, vm.backgroundAudio.positionMs())

        // Tapping the orb hands the album back to the full player where it was.
        compose.runMain { vm.reopenAudioPlayer() }
        assertNull(vm.audio.queue)
        assertTrue(vm.remote is dev.margbug.mydouyin.tv.remote.RemoteState.LongPlayer)
        core.await { core.requests.any { it.second.contains("\"id\":\"album-9\"") && it.second.contains("\"episodeId\":\"ep-1\"") } }
    }

    @Test fun audioPlayerSwitchesBetweenNowPlayingTranscriptAndASearchableEpisodeList() {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/sub.vtt" -> PhoneTestCore.json("WEBVTT\n\n00:00:01.000 --> 00:00:04.000\n汪淼看到了倒计时\n\n00:00:09.000 --> 00:00:12.000\n宇宙在闪烁\n")
                else -> null
            }
        }
        val fake = FakePlayer(playWhenReady = true)
        val session = album.copy(
            streamUrl = core.server.url("/a.m4a").toString(),
            subtitles = listOf(dev.margbug.mydouyin.tv.core.SubtitleTrack("zh", url = core.server.url("/sub.vtt").toString())),
        )
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        compose.runMain {
            vm.intent(UiIntent.PlayLong(live = false))
            attach(vm.playback, fake.proxy)
            vm.playback.applyOpenedState(session, PlayRequest(Mode.XIMALAYA, "album-9"))
        }
        compose.onNodeWithText("1.0x").assertExists()

        compose.onNodeWithText("逐字文稿").performClick()
        core.await { compose.onAllNodesWithText("宇宙在闪烁").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText("宇宙在闪烁").performClick()
        compose.idleMain()
        assertEquals("a transcript card jumps playback to its start", 9_000L, fake.seeks.last())

        compose.onNodeWithText("选集列表").performClick()
        compose.onNodeWithText("第3集").assertExists()
        compose.onNodeWithContentDescription("搜索选集").performTextInput("2")
        compose.idleMain()
        compose.onNodeWithText("第2集").assertExists()
        compose.onNodeWithText("第3集").assertDoesNotExist()
    }

    /** A view model on a phone, in the short feed over [cards]. */
    private fun feedVm(): AppViewModel {
        val vm = core.readyVm(Mode.DOUYIN).also { vms += it }
        compose.runMain {
            vm.setTouchRouting(true)
            vm.intent(UiIntent.PlayShort)
        }
        core.setState(vm, "playbackQueue", PlaybackQueue(cards.take(3), 0, "douyin/recommend"))
        return vm
    }

    private fun attach(pb: PlaybackController, player: ExoPlayer) {
        PlaybackController::class.java.declaredMethods.first { it.name == "setPlayer" }.apply {
            isAccessible = true
            invoke(pb, player)
        }
    }

    /** An ExoPlayer stand-in that records what it is told and lets a test fire its listener events. */
    private class FakePlayer(var playWhenReady: Boolean = false) {
        var prepared = false
        var released = false
        var repeatMode = Player.REPEAT_MODE_OFF
        var startPositionMs = -1L
        var metadata: MediaMetadata = MediaMetadata.EMPTY
        val seeks = mutableListOf<Long>()
        private val listeners = mutableListOf<Player.Listener>()

        fun emitPlaying(playing: Boolean) = listeners.toList().forEach { it.onIsPlayingChanged(playing) }
        fun emitState(state: Int) = listeners.toList().forEach { it.onPlaybackStateChanged(state) }

        val proxy: ExoPlayer = Proxy.newProxyInstance(ExoPlayer::class.java.classLoader, arrayOf(ExoPlayer::class.java)) { _, method, args ->
            when (method.name) {
                "addListener" -> { (args!![0] as? Player.Listener)?.let { listeners += it }; Unit }
                "removeListener" -> { listeners.remove(args!![0]); Unit }
                "setMediaSource" -> {
                    metadata = (args!![0] as MediaSource).mediaItem.mediaMetadata
                    if (args.size > 1 && args[1] is Long) startPositionMs = args[1] as Long
                    Unit
                }
                "prepare" -> { prepared = true; Unit }
                "release" -> { released = true; Unit }
                "setPlayWhenReady" -> { playWhenReady = args!![0] as Boolean; Unit }
                "getPlayWhenReady", "isPlaying" -> playWhenReady
                "setRepeatMode" -> { repeatMode = args!![0] as Int; Unit }
                "getRepeatMode" -> repeatMode
                "seekTo" -> { seeks += args!!.last() as Long; Unit }
                "getCurrentPosition", "getContentPosition", "getBufferedPosition" -> 12_000L
                "getDuration", "getContentDuration" -> 30_000L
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
