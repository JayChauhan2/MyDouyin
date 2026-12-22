package dev.margbug.mydouyin.tv.remote

import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.remote.RemoteKey.BACK
import dev.margbug.mydouyin.tv.remote.RemoteKey.CHANNEL_DOWN
import dev.margbug.mydouyin.tv.remote.RemoteKey.DOWN
import dev.margbug.mydouyin.tv.remote.RemoteKey.LEFT
import dev.margbug.mydouyin.tv.remote.RemoteKey.MENU
import dev.margbug.mydouyin.tv.remote.RemoteKey.OK
import dev.margbug.mydouyin.tv.remote.RemoteKey.RIGHT
import dev.margbug.mydouyin.tv.remote.RemoteKey.UP
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteMachineTest {
    /** Runs a script of inputs and collects every effect, like the activity does. */
    private class Driver(var state: RemoteState) {
        val effects = mutableListOf<Effect>()
        var lastConsumed = true
        fun down(key: RemoteKey, repeat: Int = 0) = apply { apply(RemoteMachine.onKey(state, KeyInput(key, KeyPhase.DOWN, repeat))) }
        fun up(key: RemoteKey) = apply { apply(RemoteMachine.onKey(state, KeyInput(key, KeyPhase.UP))) }
        fun tap(key: RemoteKey) = down(key).up(key)
        fun intent(i: UiIntent) = apply { apply(RemoteMachine.onIntent(state, i)) }
        private fun apply(t: Transition) {
            state = t.state
            effects += t.effects
            lastConsumed = t.consumed
        }
    }

    @Test
    fun browseBackGoesToRailThenAsksToExit() {
        val d = Driver(RemoteState.BrowseContent).down(BACK)
        assertEquals(RemoteState.BrowseRail, d.state)
        d.down(BACK)
        assertEquals(listOf(Effect.FocusRail, Effect.RequestExit), d.effects)
    }

    @Test
    fun dpadInBrowseBelongsToComposeFocus() {
        val d = Driver(RemoteState.BrowseContent)
        listOf(UP, DOWN, LEFT, RIGHT, OK).forEach { d.down(it); assertFalse(it.name, d.lastConsumed) }
        d.intent(UiIntent.FocusedRail)
        assertEquals(RemoteState.BrowseRail, d.state)
        d.intent(UiIntent.FocusedContent)
        assertEquals(RemoteState.BrowseContent, d.state)
    }

    @Test
    fun menuOpensContextMenuAndBackOrMenuRestoresTheZoneAndCanReachModePicker() {
        val d = Driver(RemoteState.BrowseRail).down(MENU)
        assertEquals(RemoteState.Modal(ModalKind.CONTEXT_MENU, RemoteState.BrowseRail), d.state)
        d.down(BACK)
        assertEquals(RemoteState.BrowseRail, d.state)
        d.down(MENU).down(MENU)
        assertEquals(RemoteState.BrowseRail, d.state)
        d.down(MENU).intent(UiIntent.OpenModePicker)
        assertEquals(RemoteState.ModePicker(RemoteState.BrowseRail), d.state)
        d.intent(UiIntent.ModeChosen)
        assertEquals(RemoteState.BrowseContent, d.state)
        assertEquals(listOf(Effect.FocusRail, Effect.FocusRail, Effect.FocusContent), d.effects)
    }

    @Test
    fun openModePickerFromPlayerClosesPlayerAndEntersModePicker() {
        val long = Driver(RemoteState.LongPlayer(false, RemoteState.BrowseContent))
            .intent(UiIntent.OpenModePicker)
        assertEquals(RemoteState.ModePicker(RemoteState.BrowseContent), long.state)
        assertEquals(listOf(Effect.ClosePlayer), long.effects)

        val shorts = Driver(RemoteState.ShortFeed(RemoteState.BrowseContent))
            .intent(UiIntent.OpenModePicker)
        assertEquals(RemoteState.ModePicker(RemoteState.BrowseContent), shorts.state)
        assertEquals(listOf(Effect.ClosePlayer), shorts.effects)
    }

    @Test
    fun detailPlayerBackReturnsToDetailThenBrowse() {
        val d = Driver(RemoteState.BrowseContent).intent(UiIntent.OpenDetail).intent(UiIntent.PlayLong(live = false))
        assertEquals(RemoteState.LongPlayer(false, RemoteState.DetailSheet), d.state)
        d.down(BACK)
        assertEquals(RemoteState.DetailSheet, d.state)
        d.down(BACK)
        assertEquals(RemoteState.BrowseContent, d.state)
        assertEquals(listOf(Effect.ClosePlayer, Effect.FocusContent), d.effects)
    }

    @Test
    fun tapSeeksTenSecondsAndHoldingAccelerates() {
        val d = Driver(RemoteState.LongPlayer(false, RemoteState.BrowseContent)).tap(RIGHT)
        assertEquals(listOf(Effect.SeekBy(10)), d.effects)
        assertEquals(LongPhase.Playing, (d.state as RemoteState.LongPlayer).phase)

        d.effects.clear()
        d.down(LEFT)
        (1..12).forEach { d.down(LEFT, repeat = it) }
        val preview = (d.state as RemoteState.LongPlayer).phase as LongPhase.SeekPreview
        // 10 s for the first DOWN and repeats 1..9, then 30 s for repeats 10..12.
        assertEquals(-(10 * 10 + 3 * 30), preview.offsetSec)
        assertTrue(d.effects.isEmpty())
        d.up(LEFT)
        assertEquals(listOf(Effect.SeekBy(-190)), d.effects)
    }

    @Test
    fun seekPreviewBackCancels() {
        val d = Driver(RemoteState.LongPlayer(false, RemoteState.BrowseContent)).down(RIGHT).down(BACK).up(RIGHT)
        assertEquals(LongPhase.Playing, (d.state as RemoteState.LongPlayer).phase)
        assertTrue(d.effects.isEmpty())
    }

    @Test
    fun longPlayerTapsStepVideoAndTogglePlaybackOnce() {
        val d = Driver(RemoteState.LongPlayer(false, RemoteState.BrowseContent))
        d.down(DOWN).down(DOWN, repeat = 1).up(DOWN).tap(UP).tap(OK).tap(OK)
        assertEquals(LongPhase.Playing, (d.state as RemoteState.LongPlayer).phase)
        assertEquals(listOf(Effect.VideoStep(1), Effect.VideoStep(-1), Effect.TogglePlayPause, Effect.TogglePlayPause), d.effects)
    }

    @Test
    fun clickingVideoTogglesPlaybackAndClickingOutsideControlsDismissesThem() {
        val long = Driver(RemoteState.LongPlayer(false, RemoteState.DetailSheet))
        long.intent(UiIntent.PlayerSurfaceClick).tap(MENU).intent(UiIntent.PlayerSurfaceClick)
        assertEquals(LongPhase.Playing, (long.state as RemoteState.LongPlayer).phase)
        assertEquals(listOf(Effect.TogglePlayPause), long.effects)

        val shorts = Driver(RemoteState.ShortFeed(RemoteState.BrowseContent))
        shorts.intent(UiIntent.PlayerSurfaceClick).tap(MENU).intent(UiIntent.OpenPlaybackOptions)
        shorts.intent(UiIntent.PlayerSurfaceClick)
        assertEquals(ShortPhase.FEED_PLAYING, (shorts.state as RemoteState.ShortFeed).phase)
        assertEquals(listOf(Effect.TogglePlayPause), shorts.effects)
    }

    @Test
    fun clickingLiveVideoOpensChannelListAndClickingOutsideDismissesIt() {
        val live = Driver(RemoteState.LongPlayer(true, RemoteState.BrowseContent))
        live.intent(UiIntent.PlayerSurfaceClick)
        assertEquals(LongPhase.ChannelList, (live.state as RemoteState.LongPlayer).phase)
        live.intent(UiIntent.PlayerSurfaceClick)
        assertEquals(LongPhase.Playing, (live.state as RemoteState.LongPlayer).phase)
        assertTrue(live.effects.isEmpty())
    }

    @Test
    fun heldOkOpensDrawerAndDrawerKeysStayWithCompose() {
        val d = Driver(RemoteState.LongPlayer(false, RemoteState.BrowseContent)).down(OK).down(OK, repeat = 1).up(OK)
        assertEquals(LongPhase.BottomDrawer, (d.state as RemoteState.LongPlayer).phase)
        listOf(UP, DOWN, OK).forEach { d.down(it); assertFalse(it.name, d.lastConsumed) }
        assertTrue(d.effects.isEmpty())
        d.tap(BACK)
        assertEquals(LongPhase.Playing, (d.state as RemoteState.LongPlayer).phase)
    }

    @Test
    fun livePlayerKeepsChannelListAndChannelStep() {
        val live = Driver(RemoteState.LongPlayer(true, RemoteState.BrowseContent)).down(CHANNEL_DOWN).tap(OK)
        assertEquals(LongPhase.ChannelList, (live.state as RemoteState.LongPlayer).phase)
        live.intent(UiIntent.PickedFromList)
        assertEquals(LongPhase.Playing, (live.state as RemoteState.LongPlayer).phase)
        live.down(RIGHT)
        assertEquals("live has no seek", LongPhase.ChannelList, (live.state as RemoteState.LongPlayer).phase)
        assertEquals(listOf(Effect.ChannelStep(1)), live.effects)
    }

    @Test
    fun liveUpDownChangeChannelOncePerPressAndHeldOkOpensSettings() {
        val live = Driver(RemoteState.LongPlayer(true, RemoteState.BrowseContent))
        live.down(DOWN).down(DOWN, repeat = 1).up(DOWN).tap(UP)
        assertEquals(LongPhase.Playing, (live.state as RemoteState.LongPlayer).phase)
        assertEquals(listOf(Effect.ChannelStep(1), Effect.ChannelStep(-1)), live.effects)

        live.down(OK).down(OK, repeat = 1).up(OK)
        assertEquals(LongPhase.BottomDrawer, (live.state as RemoteState.LongPlayer).phase)
        listOf(UP, DOWN).forEach { live.down(it); assertFalse("settings keep ${it.name}", live.lastConsumed) }
        live.tap(BACK).tap(OK)
        assertEquals(LongPhase.ChannelList, (live.state as RemoteState.LongPlayer).phase)
        listOf(UP, DOWN).forEach { live.down(it); assertFalse("channel list keeps ${it.name}", live.lastConsumed) }
        assertEquals("no step while a panel is open", 2, live.effects.size)
    }

    @Test
    fun shortFeedSwitchesItemsAndHoldRightIsDoubleSpeed() {
        val d = Driver(RemoteState.BrowseContent).intent(UiIntent.PlayShort)
        d.down(DOWN).down(DOWN, repeat = 1).down(UP).down(OK).down(OK, repeat = 1).up(OK)
        assertEquals(listOf(Effect.FeedStep(1), Effect.FeedStep(-1), Effect.TogglePlayPause), d.effects)

        d.effects.clear()
        d.down(RIGHT).down(RIGHT, repeat = 1).down(RIGHT, repeat = 2)
        assertEquals(ShortPhase.SPEED_2X, (d.state as RemoteState.ShortFeed).phase)
        d.up(RIGHT)
        assertEquals(ShortPhase.FEED_PLAYING, (d.state as RemoteState.ShortFeed).phase)
        assertEquals(listOf(Effect.Boost(true), Effect.Boost(false)), d.effects)
    }

    @Test
    fun shortFeedPlaybackOptionsHandFocusToThePanelAndCloseOnBackOrPick() {
        val d = Driver(RemoteState.ShortFeed(RemoteState.BrowseContent)).down(LEFT).intent(UiIntent.OpenPlaybackOptions)
        assertEquals(ShortPhase.OPTIONS, (d.state as RemoteState.ShortFeed).phase)
        listOf(UP, DOWN, LEFT, RIGHT, OK).forEach { d.down(it); assertFalse(it.name, d.lastConsumed) }
        d.down(BACK)
        assertEquals(ShortPhase.FEED_PLAYING, (d.state as RemoteState.ShortFeed).phase)
        d.intent(UiIntent.OpenPlaybackOptions).intent(UiIntent.PickedFromList)
        assertEquals(ShortPhase.FEED_PLAYING, (d.state as RemoteState.ShortFeed).phase)
        assertTrue(d.effects.isEmpty())
    }

    @Test
    fun shortFeedTapRightOpensDrawerAndLeftOpensDock() {
        val d = Driver(RemoteState.ShortFeed(RemoteState.BrowseContent)).tap(RIGHT)
        assertEquals(ShortPhase.SIDE_DRAWER, (d.state as RemoteState.ShortFeed).phase)
        d.down(DOWN)
        assertFalse(d.lastConsumed)
        // ← moves focus through the episode grid (#222); the drawer closes once nothing is left of it.
        d.down(LEFT)
        assertFalse(d.lastConsumed)
        assertEquals(ShortPhase.SIDE_DRAWER, (d.state as RemoteState.ShortFeed).phase)
        d.intent(UiIntent.LeftDrawerEdge)
        assertEquals(ShortPhase.FEED_PLAYING, (d.state as RemoteState.ShortFeed).phase)
        d.down(LEFT)
        assertEquals(ShortPhase.ACTION_DOCK, (d.state as RemoteState.ShortFeed).phase)
        // → closes the dock without its release opening the drawer (#267).
        d.tap(RIGHT)
        assertEquals(ShortPhase.FEED_PLAYING, (d.state as RemoteState.ShortFeed).phase)
        d.down(BACK)
        assertEquals(RemoteState.BrowseContent, d.state)
        assertEquals(listOf(Effect.ClosePlayer), d.effects)
    }

    @Test
    fun shortFeedMenuOpensDockOverTheSideDrawer() {
        val d = Driver(RemoteState.ShortFeed(RemoteState.BrowseContent)).tap(RIGHT)
        assertEquals(ShortPhase.SIDE_DRAWER, (d.state as RemoteState.ShortFeed).phase)
        d.down(MENU).up(MENU)
        assertEquals(ShortPhase.ACTION_DOCK, (d.state as RemoteState.ShortFeed).phase)
    }

    @Test
    fun shortFeedMenuTogglesDockOncePerPress() {
        val d = Driver(RemoteState.ShortFeed(RemoteState.BrowseContent))
        d.down(MENU).down(MENU, repeat = 1).up(MENU)
        assertEquals(ShortPhase.ACTION_DOCK, (d.state as RemoteState.ShortFeed).phase)
        d.down(MENU).down(MENU, repeat = 1).up(MENU)
        assertEquals(ShortPhase.FEED_PLAYING, (d.state as RemoteState.ShortFeed).phase)
    }

    @Test
    fun modalBackReturnsToWhereItOpened() {
        val player = RemoteState.LongPlayer(false, RemoteState.BrowseContent)
        val d = Driver(player).intent(UiIntent.OpenModal(ModalKind.PHONE_REMOTE))
        listOf(UP, DOWN, OK).forEach { d.down(it); assertFalse(it.name, d.lastConsumed) }
        assertTrue(d.effects.isEmpty())
        d.down(BACK)
        assertEquals(player, d.state)
    }

    @Test
    fun okOnACardPicksTheRightLayer() {
        fun card(source: Mode, live: Boolean = false, vertical: Boolean = false, episodes: Int = 0, id: String = "x") =
            MediaCard(source = source, id = id, isLive = live, isVertical = vertical, totalEpisodes = episodes)
        assertEquals(OpenAction.CREATOR, openActionFor(card(Mode.DOUYIN, id = "user:sec-1")))
        assertEquals(OpenAction.LIVE_PLAYER, openActionFor(card(Mode.DOUYIN, live = true)))
        assertEquals(OpenAction.LIVE_PLAYER, openActionFor(card(Mode.BILI, live = true)))
        assertEquals(OpenAction.LIVE_PLAYER, openActionFor(card(Mode.LIVE)))
        assertEquals(OpenAction.SHORT_FEED, openActionFor(card(Mode.HONGGUO)))
        assertEquals(OpenAction.SHORT_FEED, openActionFor(card(Mode.YOUTUBE, vertical = true)))
        assertEquals(OpenAction.LONG_PLAYER, openActionFor(card(Mode.BILI)))
        assertEquals(OpenAction.DETAIL, openActionFor(card(Mode.BILI, episodes = 12)))
        assertEquals(OpenAction.DETAIL, openActionFor(card(Mode.TVBOX)))
        assertEquals(OpenAction.DETAIL, openActionFor(card(Mode.RENREN)))
        assertEquals(OpenAction.DETAIL, openActionFor(card(Mode.FANQIE)))
        assertEquals(OpenAction.DETAIL, openActionFor(card(Mode.XIMALAYA)))
        assertEquals(OpenAction.DETAIL, openActionFor(card(Mode.XIMALAYA, episodes = 240)))
    }

    @Test
    fun creatorSheetRoundTripsWithShortFeedAndClosesPlayerWhenOpenedFromPlayback() {
        val fromBrowse = Driver(RemoteState.BrowseContent)
            .intent(UiIntent.OpenCreator)
            .intent(UiIntent.PlayShort)
        assertEquals(RemoteState.ShortFeed(RemoteState.CreatorSheet), fromBrowse.state)
        fromBrowse.down(BACK)
        assertEquals(RemoteState.CreatorSheet, fromBrowse.state)
        fromBrowse.down(BACK)
        assertEquals(RemoteState.BrowseContent, fromBrowse.state)
        assertEquals(listOf(Effect.ClosePlayer, Effect.FocusContent), fromBrowse.effects)

        val fromPlayer = Driver(RemoteState.ShortFeed(RemoteState.BrowseContent))
            .intent(UiIntent.OpenCreator)
        assertEquals(RemoteState.CreatorSheet, fromPlayer.state)
        assertEquals(listOf(Effect.ClosePlayer), fromPlayer.effects)
    }

    @Test
    fun readerTurnsPagesAndOpensItsPanelOnAHeldOk() {
        val d = Driver(RemoteState.DetailSheet).intent(UiIntent.OpenReader)
        assertEquals(RemoteState.Reader(RemoteState.DetailSheet), d.state)
        d.down(RIGHT).down(DOWN).down(CHANNEL_DOWN).down(LEFT).down(UP).tap(OK)
        assertEquals(listOf(+1, +1, +1, -1, -1, +1).map { Effect.PageStep(it) }, d.effects)
        d.effects.clear()

        d.down(OK).down(OK, repeat = 1).up(OK)
        assertTrue("a held OK opens the panel without turning a page", (d.state as RemoteState.Reader).menu)
        assertEquals(emptyList<Effect>(), d.effects)
        d.down(DOWN)
        assertFalse("the panel's buttons take the arrows", d.lastConsumed)
        d.down(BACK)
        assertFalse((d.state as RemoteState.Reader).menu)
        d.down(MENU)
        assertTrue((d.state as RemoteState.Reader).menu)
        d.down(MENU).down(BACK)
        assertEquals(RemoteState.DetailSheet, d.state)
        assertEquals(listOf(Effect.CloseReader), d.effects)
    }

    @Test
    fun longPlayerUpDownRespectsConfigurableBehaviorWithoutAffectingLiveOrShortFeed() {
        // Default mode preserves Up/Down stepping episodes.
        val defaultPlayer = RemoteState.LongPlayer(live = false, returnTo = RemoteState.DetailSheet)
        val defaultDown = RemoteMachine.onKey(defaultPlayer, KeyInput(DOWN), TvUpDownKeyBehavior.SWITCH_EPISODE)
        assertEquals(LongPhase.Playing, (defaultDown.state as RemoteState.LongPlayer).phase)
        assertEquals(listOf(Effect.VideoStep(+1)), defaultDown.effects)
        val defaultUp = RemoteMachine.onKey(defaultPlayer, KeyInput(UP), TvUpDownKeyBehavior.SWITCH_EPISODE)
        assertEquals(listOf(Effect.VideoStep(-1)), defaultUp.effects)

        // Toggle-control-bar mode opens BottomDrawer on Up/Down instead of switching episodes.
        val openOnDown = RemoteMachine.onKey(defaultPlayer, KeyInput(DOWN), TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
        assertEquals(LongPhase.BottomDrawer, (openOnDown.state as RemoteState.LongPlayer).phase)
        assertTrue(openOnDown.effects.isEmpty())
        assertTrue(openOnDown.consumed)

        val openOnUp = RemoteMachine.onKey(defaultPlayer, KeyInput(UP), TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
        assertEquals(LongPhase.BottomDrawer, (openOnUp.state as RemoteState.LongPlayer).phase)
        assertTrue(openOnUp.effects.isEmpty())

        // Auto-repeat while holding Down does not step episodes.
        val repeatDown = RemoteMachine.onKey(defaultPlayer, KeyInput(DOWN, repeat = 1), TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
        assertEquals(LongPhase.Playing, (repeatDown.state as RemoteState.LongPlayer).phase)
        assertTrue(repeatDown.effects.isEmpty())

        // Inside BottomDrawer, Up/Down passes to Compose focus navigation; hitting vertical edge closes it.
        val drawerState = openOnDown.state
        val inDrawerDown = RemoteMachine.onKey(drawerState, KeyInput(DOWN), TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
        assertFalse(inDrawerDown.consumed)
        assertEquals(LongPhase.BottomDrawer, (inDrawerDown.state as RemoteState.LongPlayer).phase)
        val edgeClosed = RemoteMachine.onIntent(drawerState, UiIntent.BottomDrawerEdge)
        assertEquals(LongPhase.Playing, (edgeClosed.state as RemoteState.LongPlayer).phase)

        // Dedicated media/channel keys still switch episodes even in toggle-control-bar mode.
        val nextKey = RemoteMachine.onKey(defaultPlayer, KeyInput(RemoteKey.NEXT), TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
        assertEquals(listOf(Effect.VideoStep(+1)), nextKey.effects)
        val prevKey = RemoteMachine.onKey(defaultPlayer, KeyInput(RemoteKey.PREVIOUS), TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
        assertEquals(listOf(Effect.VideoStep(-1)), prevKey.effects)

        // Live TV still changes channels on Up/Down.
        val livePlayer = RemoteState.LongPlayer(live = true, returnTo = RemoteState.BrowseContent)
        val liveDown = RemoteMachine.onKey(livePlayer, KeyInput(DOWN), TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
        assertEquals(LongPhase.Playing, (liveDown.state as RemoteState.LongPlayer).phase)
        assertEquals(listOf(Effect.ChannelStep(+1)), liveDown.effects)

        // Short-video vertical feed still steps items on Up/Down.
        val shortFeed = RemoteState.ShortFeed(RemoteState.BrowseContent)
        val shortDown = RemoteMachine.onKey(shortFeed, KeyInput(DOWN), TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR)
        assertEquals(ShortPhase.FEED_PLAYING, (shortDown.state as RemoteState.ShortFeed).phase)
        assertEquals(listOf(Effect.FeedStep(+1)), shortDown.effects)
    }
}
