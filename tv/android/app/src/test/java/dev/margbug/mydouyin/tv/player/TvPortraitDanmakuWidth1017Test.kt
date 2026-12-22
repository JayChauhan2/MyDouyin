package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.runMain
import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import androidx.media3.common.VideoSize
import dev.margbug.mydouyin.tv.core.DanmakuInfo
import dev.margbug.mydouyin.tv.core.DanmakuMode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.LocalIsTv
import dev.margbug.mydouyin.tv.ui.PhoneTestCore
import dev.margbug.mydouyin.tv.ui.theme.TvDims
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowLooper

/**
 * #1017: a 9:16 video plays centred on a 1920×1080 TV with the sides left over, and its danmaku fly
 * across the whole screen, not just the narrow video, in the top area the settings give them.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w1920dp-h1080dp-land-television-mdpi")
class TvPortraitDanmakuWidth1017Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private var vm: AppViewModel? = null

    @Before fun setUp() = core.start()

    @After fun tearDown() {
        vm?.let { compose.runMain { it.playback.close() } }
        core.stop()
    }

    @Test fun portraitVideoDanmakuSpanTheWholeTvScreen() {
        val vm = core.readyVm(Mode.DOUYIN).also { vm = it }
        val portrait = PlaySession(
            "portrait", Mode.DOUYIN, "video", streamUrl = "", isVertical = true, aspectRatio = 9f / 16f,
            danmaku = DanmakuInfo(supported = true, mode = DanmakuMode.VOD),
        )
        compose.runMain {
            vm.intent(UiIntent.PlayShort)
            vm.playback.applyOpenedState(portrait, PlayRequest(portrait.source, portrait.id))
            vm.playback.onVideoSize(VideoSize(1080, 1920))
            vm.playback.onFirstFrameRendered()
        }
        // The danmaku layer draws every frame, so the clock never idles on its own: drive it by hand.
        compose.mainClock.autoAdvance = false
        compose.setContent {
            CompositionLocalProvider(LocalIsTv provides true) {
                (vm.remote as? RemoteState.ShortFeed)?.let { ShortFeedScreen(vm, it) }
            }
        }
        compose.waitUntil(60_000) {
            compose.mainClock.advanceTimeByFrame()
            ShadowLooper.idleMainLooper()
            compose.onAllNodes(hasTestTag(DANMAKU_LAYER_TAG)).fetchSemanticsNodes().isNotEmpty()
        }
        // The video itself is 607.5 wide, centred.
        assertEquals(1080f * 9f / 16f, shortStageLayout(1920.dp, 1080.dp, vm.playback.videoAspect).stageSize.width.value, 0.5f)
        val bounds = compose.onNodeWithTag(DANMAKU_LAYER_TAG).getUnclippedBoundsInRoot()
        assertEquals(1920f, bounds.width.value, 0.5f)
        assertEquals(0f, bounds.left.value, 0.5f)
        assertEquals(TvDims.overscanV.value, bounds.top.value, 0.5f)
        assertEquals((1080f - TvDims.overscanV.value) * vm.settings.danmakuArea, bounds.height.value, 1f)
    }
}
