package dev.margbug.mydouyin.tv.remote

import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.isDynamicPostCard
import dev.margbug.mydouyin.tv.core.isUserCard

/** The keys a 5-key remote has, plus the media/channel keys richer remotes add. */
enum class RemoteKey { UP, DOWN, LEFT, RIGHT, OK, BACK, MENU, PLAY_PAUSE, PLAY, PAUSE, CHANNEL_UP, CHANNEL_DOWN, FAST_FORWARD, REWIND, NEXT, PREVIOUS }

enum class KeyPhase { DOWN, UP }

/** One key event. [repeat] counts auto-repeats of a held key (0 for the first DOWN). */
data class KeyInput(val key: RemoteKey, val phase: KeyPhase = KeyPhase.DOWN, val repeat: Int = 0)

enum class ModalKind { PHONE_REMOTE, LOGIN, LOGOUT, SLEEP_TIMER, CONTEXT_MENU, DYNAMIC_POST, COLLECT_FOLDERS }

/** Where remote input goes. Focus *inside* a layer (rows, drawers, lists) stays with Compose. */
sealed interface RemoteState {
    sealed interface Browse : RemoteState
    data object BrowseRail : Browse
    data object BrowseContent : Browse
    data class ModePicker(val returnTo: Browse) : RemoteState
    data object DetailSheet : RemoteState
    data object CreatorSheet : RemoteState
    data class Modal(val kind: ModalKind, val returnTo: RemoteState) : RemoteState
    data class LongPlayer(
        val live: Boolean,
        val returnTo: RemoteState,
        val phase: LongPhase = LongPhase.Playing,
        val pendingOk: Boolean = false,
    ) : RemoteState
    data class ShortFeed(val returnTo: RemoteState, val phase: ShortPhase = ShortPhase.FEED_PLAYING) : RemoteState
    /** MyFanqie's reader. [overlay] is the settings menu or in-reader TOC; [pendingOk] a pressed OK not yet a tap or a hold. */
    data class Reader(
        val returnTo: RemoteState,
        val overlay: ReaderOverlay = ReaderOverlay.NONE,
        val pendingOk: Boolean = false,
    ) : RemoteState {
        val menu: Boolean get() = overlay == ReaderOverlay.MENU
        val toc: Boolean get() = overlay == ReaderOverlay.TOC
    }
}

sealed interface LongPhase {
    data object Playing : LongPhase
    /** ←/→ held: [offsetSec] is the pending seek, committed when [held] is released or OK is pressed. */
    data class SeekPreview(val offsetSec: Int, val held: RemoteKey) : LongPhase
    data object BottomDrawer : LongPhase
    data object ChannelList : LongPhase
}

/** [OPTIONS] is the quality and speed picker, opened from the action dock. */
enum class ShortPhase { FEED_PLAYING, SPEED_2X, SIDE_DRAWER, ACTION_DOCK, OPTIONS }

/** Mutually exclusive overlays on top of the MyFanqie reader. */
enum class ReaderOverlay { NONE, MENU, TOC }

/** Things the UI tells the machine that are not keys. */
sealed interface UiIntent {
    data object FocusedRail : UiIntent
    data object FocusedContent : UiIntent
    /** A destination was confirmed on the left rail and focus should move into the right-hand content pane. */
    data object EnterContent : UiIntent
    data object OpenModePicker : UiIntent
    data object ModeChosen : UiIntent
    data object OpenDetail : UiIntent
    data object OpenCreator : UiIntent
    data class PlayLong(val live: Boolean) : UiIntent
    data object PlayShort : UiIntent
    data object PlayerSurfaceClick : UiIntent
    /** An item in the bottom drawer or channel list was chosen. */
    data object PickedFromList : UiIntent
    /** ← in the short feed's side drawer found nothing left of the focus to move to. */
    data object LeftDrawerEdge : UiIntent
    /** ↑/↓ in the long player's bottom drawer hit the top/bottom edge in toggle-control-bar mode (#1316). */
    data object BottomDrawerEdge : UiIntent
    /** The vertical feed's 「画质 · 倍速」 button. */
    data object OpenPlaybackOptions : UiIntent
    data class OpenModal(val kind: ModalKind) : UiIntent
    data object CloseModal : UiIntent
    data object ClosePlayer : UiIntent
    data object OpenReader : UiIntent
    /** Opens the reader settings menu. */
    data object OpenReaderMenu : UiIntent
    data object CloseReaderMenu : UiIntent
    /** Opens the in-reader chapter table of contents drawer without closing the reader. */
    data object OpenReaderToc : UiIntent
    data object CloseReaderToc : UiIntent
    data object CloseReader : UiIntent
}

/** Work the UI performs after a transition. */
sealed interface Effect {
    data object FocusRail : Effect
    data object FocusContent : Effect
    data object RequestExit : Effect
    data object ClosePlayer : Effect
    data object TogglePlayPause : Effect
    data class SetPlaying(val playing: Boolean) : Effect
    data class SeekBy(val seconds: Int) : Effect
    /** A held 2× starts ([on]) or ends; the picked speed comes back after it. */
    data class Boost(val on: Boolean) : Effect
    data class FeedStep(val delta: Int) : Effect
    data class VideoStep(val delta: Int) : Effect
    data class ChannelStep(val delta: Int) : Effect
    /** A page down (+1) or up (-1) in the reader; past either end of a chapter it turns to the next or previous one. */
    data class PageStep(val delta: Int) : Effect
    data object CloseReader : Effect
}

/** [consumed] false means the key belongs to Compose focus navigation. */
data class Transition(val state: RemoteState, val effects: List<Effect> = emptyList(), val consumed: Boolean = true)

object RemoteMachine {
    const val SEEK_STEP_SEC = 10
    const val SKIP_STEP_SEC = 30

    fun onKey(
        state: RemoteState,
        input: KeyInput,
        tvUpDownKeyBehavior: TvUpDownKeyBehavior = TvUpDownKeyBehavior.SWITCH_EPISODE,
    ): Transition = when (state) {
        is RemoteState.Browse -> browse(state, input)
        is RemoteState.ModePicker -> onDown(state, input) {
            when (it) {
                RemoteKey.BACK, RemoteKey.MENU -> Transition(state.returnTo, listOf(focusOf(state.returnTo)))
                else -> pass(state)
            }
        }
        RemoteState.DetailSheet -> onDown(state, input) {
            when (it) {
                RemoteKey.BACK -> Transition(RemoteState.BrowseContent, listOf(Effect.FocusContent))
                RemoteKey.MENU -> Transition(RemoteState.Modal(ModalKind.CONTEXT_MENU, state))
                else -> pass(state)
            }
        }
        RemoteState.CreatorSheet -> onDown(state, input) {
            when (it) {
                RemoteKey.BACK -> Transition(RemoteState.BrowseContent, listOf(Effect.FocusContent))
                RemoteKey.MENU -> Transition(RemoteState.Modal(ModalKind.CONTEXT_MENU, state))
                else -> pass(state)
            }
        }
        is RemoteState.Modal -> onDown(state, input) {
            when {
                it == RemoteKey.BACK -> closeModal(state)
                it == RemoteKey.MENU && state.kind == ModalKind.CONTEXT_MENU -> closeModal(state)
                else -> pass(state)
            }
        }
        is RemoteState.LongPlayer -> longPlayer(state, input, tvUpDownKeyBehavior)
        is RemoteState.ShortFeed -> shortFeed(state, input)
        is RemoteState.Reader -> reader(state, input)
    }

    fun onIntent(state: RemoteState, intent: UiIntent): Transition = when (intent) {
        UiIntent.FocusedRail -> if (state is RemoteState.BrowseContent) Transition(RemoteState.BrowseRail) else Transition(state)
        UiIntent.FocusedContent -> if (state is RemoteState.BrowseRail) Transition(RemoteState.BrowseContent) else Transition(state)
        UiIntent.EnterContent -> if (state is RemoteState.Browse) Transition(RemoteState.BrowseContent, listOf(Effect.FocusContent)) else Transition(state)
        UiIntent.OpenModePicker -> openModePicker(state)
        UiIntent.ModeChosen -> Transition(RemoteState.BrowseContent, listOf(Effect.FocusContent))
        UiIntent.OpenDetail -> when (baseOf(state)) {
            is RemoteState.LongPlayer, is RemoteState.ShortFeed -> Transition(RemoteState.DetailSheet, listOf(Effect.ClosePlayer))
            is RemoteState.Reader -> Transition(RemoteState.DetailSheet, listOf(Effect.CloseReader))
            else -> Transition(RemoteState.DetailSheet)
        }
        UiIntent.OpenCreator -> when (baseOf(state)) {
            is RemoteState.LongPlayer, is RemoteState.ShortFeed -> Transition(RemoteState.CreatorSheet, listOf(Effect.ClosePlayer))
            is RemoteState.Reader -> Transition(RemoteState.CreatorSheet, listOf(Effect.CloseReader))
            else -> Transition(RemoteState.CreatorSheet)
        }
        is UiIntent.PlayLong -> Transition(RemoteState.LongPlayer(intent.live, returnTarget(state)))
        UiIntent.PlayShort -> Transition(RemoteState.ShortFeed(returnTarget(state)))
        UiIntent.PlayerSurfaceClick -> playerSurfaceClick(state)
        UiIntent.PickedFromList -> when (state) {
            is RemoteState.LongPlayer -> Transition(state.copy(phase = LongPhase.Playing))
            is RemoteState.ShortFeed -> Transition(state.copy(phase = ShortPhase.FEED_PLAYING))
            else -> Transition(state)
        }
        UiIntent.LeftDrawerEdge ->
            if (state is RemoteState.ShortFeed && state.phase == ShortPhase.SIDE_DRAWER) Transition(state.copy(phase = ShortPhase.FEED_PLAYING)) else Transition(state)
        UiIntent.BottomDrawerEdge ->
            if (state is RemoteState.LongPlayer && state.phase == LongPhase.BottomDrawer) Transition(state.copy(phase = LongPhase.Playing)) else Transition(state)
        UiIntent.OpenPlaybackOptions ->
            (state as? RemoteState.ShortFeed)?.let { Transition(it.copy(phase = ShortPhase.OPTIONS)) } ?: Transition(state)
        is UiIntent.OpenModal -> Transition(RemoteState.Modal(intent.kind, state))
        UiIntent.CloseModal -> (state as? RemoteState.Modal)?.let(::closeModal) ?: Transition(state)
        UiIntent.ClosePlayer -> when (state) {
            is RemoteState.LongPlayer -> Transition(state.returnTo, listOf(Effect.ClosePlayer))
            is RemoteState.ShortFeed -> Transition(state.returnTo, listOf(Effect.ClosePlayer))
            else -> Transition(state)
        }
        UiIntent.OpenReader -> if (state is RemoteState.Reader) Transition(state.copy(overlay = ReaderOverlay.NONE)) else Transition(RemoteState.Reader(returnTarget(state)))
        UiIntent.OpenReaderMenu -> (state as? RemoteState.Reader)?.let { Transition(it.copy(overlay = ReaderOverlay.MENU)) } ?: Transition(state)
        UiIntent.CloseReaderMenu -> (state as? RemoteState.Reader)?.let { Transition(it.copy(overlay = ReaderOverlay.NONE)) } ?: Transition(state)
        UiIntent.OpenReaderToc -> (state as? RemoteState.Reader)?.let { Transition(it.copy(overlay = ReaderOverlay.TOC)) } ?: Transition(state)
        UiIntent.CloseReaderToc -> (state as? RemoteState.Reader)?.let { Transition(it.copy(overlay = ReaderOverlay.NONE)) } ?: Transition(state)
        UiIntent.CloseReader -> (state as? RemoteState.Reader)?.let { Transition(it.returnTo, listOf(Effect.CloseReader)) } ?: Transition(state)
    }

    /**
     * Reading: every arrow, the channel and media keys turn pages (→ ↓ forward, ← ↑ back); a tap of OK
     * turns forward and a held OK or MENU opens the panel, whose buttons Compose focus walks.
     */
    private fun reader(state: RemoteState.Reader, input: KeyInput): Transition {
        val key = input.key
        if (state.overlay != ReaderOverlay.NONE) {
            return onDown(state, input) {
                if (it == RemoteKey.BACK || it == RemoteKey.MENU) Transition(state.copy(overlay = ReaderOverlay.NONE)) else pass(state)
            }
        }
        if (key == RemoteKey.OK) {
            return when {
                input.phase == KeyPhase.UP -> if (state.pendingOk) Transition(state.copy(pendingOk = false), listOf(Effect.PageStep(+1))) else Transition(state)
                input.repeat > 0 -> if (state.pendingOk) Transition(state.copy(overlay = ReaderOverlay.MENU, pendingOk = false)) else Transition(state)
                else -> Transition(state.copy(pendingOk = true))
            }
        }
        return onDown(state, input) {
            when (it) {
                RemoteKey.RIGHT, RemoteKey.DOWN, RemoteKey.CHANNEL_DOWN, RemoteKey.NEXT, RemoteKey.FAST_FORWARD, RemoteKey.PLAY_PAUSE ->
                    Transition(state, listOf(Effect.PageStep(+1)))
                RemoteKey.LEFT, RemoteKey.UP, RemoteKey.CHANNEL_UP, RemoteKey.PREVIOUS, RemoteKey.REWIND ->
                    Transition(state, listOf(Effect.PageStep(-1)))
                RemoteKey.MENU -> Transition(state.copy(overlay = ReaderOverlay.MENU))
                RemoteKey.BACK -> Transition(state.returnTo, listOf(Effect.CloseReader))
                RemoteKey.OK, RemoteKey.PLAY, RemoteKey.PAUSE -> Transition(state)
            }
        }
    }

    private fun playerSurfaceClick(state: RemoteState): Transition = when (state) {
        is RemoteState.LongPlayer -> when (state.phase) {
            LongPhase.Playing -> if (state.live) Transition(state.copy(phase = LongPhase.ChannelList))
                else Transition(state.copy(pendingOk = false), listOf(Effect.TogglePlayPause))
            LongPhase.BottomDrawer, LongPhase.ChannelList -> Transition(state.copy(phase = LongPhase.Playing))
            is LongPhase.SeekPreview -> Transition(state)
        }
        is RemoteState.ShortFeed -> when (state.phase) {
            ShortPhase.FEED_PLAYING -> Transition(state, listOf(Effect.TogglePlayPause))
            ShortPhase.SIDE_DRAWER, ShortPhase.ACTION_DOCK, ShortPhase.OPTIONS ->
                Transition(state.copy(phase = ShortPhase.FEED_PLAYING))
            ShortPhase.SPEED_2X -> Transition(state)
        }
        else -> Transition(state)
    }

    /** Where a player returns on Back: the detail or creator page it came from, else the content area. */
    private fun returnTarget(state: RemoteState): RemoteState = when (state) {
        RemoteState.DetailSheet -> RemoteState.DetailSheet
        RemoteState.CreatorSheet -> RemoteState.CreatorSheet
        is RemoteState.LongPlayer -> state.returnTo
        is RemoteState.ShortFeed -> state.returnTo
        is RemoteState.Reader -> state.returnTo
        else -> RemoteState.BrowseContent
    }

    private fun browse(state: RemoteState.Browse, input: KeyInput) = onDown(state, input) {
        when (it) {
            RemoteKey.BACK -> if (state == RemoteState.BrowseContent) {
                Transition(RemoteState.BrowseRail, listOf(Effect.FocusRail))
            } else {
                Transition(state, listOf(Effect.RequestExit))
            }
            RemoteKey.MENU -> Transition(RemoteState.Modal(ModalKind.CONTEXT_MENU, state))
            else -> pass(state)
        }
    }

    private fun longPlayer(
        state: RemoteState.LongPlayer,
        input: KeyInput,
        tvUpDownKeyBehavior: TvUpDownKeyBehavior,
    ): Transition {
        val key = input.key
        // A tap of OK pauses, or on live opens the channel list; held, it opens the playback settings,
        // which live reached by ↓ before ↑↓ changed channels (#352).
        if (state.phase == LongPhase.Playing && key == RemoteKey.OK) {
            return when {
                input.phase == KeyPhase.UP && state.pendingOk ->
                    if (state.live) Transition(state.copy(phase = LongPhase.ChannelList, pendingOk = false))
                    else Transition(state.copy(pendingOk = false), listOf(Effect.TogglePlayPause))
                input.phase == KeyPhase.UP -> pass(state)
                input.repeat > 0 && state.pendingOk ->
                    Transition(state.copy(phase = LongPhase.BottomDrawer, pendingOk = false))
                input.repeat > 0 -> Transition(state)
                else -> Transition(state.copy(pendingOk = true))
            }
        }
        return when (val phase = state.phase) {
            LongPhase.Playing -> onDown(state, input) {
                when (key) {
                    RemoteKey.LEFT, RemoteKey.RIGHT ->
                        if (state.live) Transition(state.copy(phase = LongPhase.ChannelList))
                        else Transition(state.copy(phase = LongPhase.SeekPreview(direction(key) * SEEK_STEP_SEC, key), pendingOk = false))
                    RemoteKey.UP, RemoteKey.DOWN -> when {
                        input.repeat != 0 -> Transition(state)
                        !state.live && tvUpDownKeyBehavior == TvUpDownKeyBehavior.TOGGLE_CONTROL_BAR ->
                            Transition(state.copy(phase = LongPhase.BottomDrawer, pendingOk = false))
                        else -> Transition(state, listOf(step(state.live, if (key == RemoteKey.UP) -1 else 1)))
                    }
                    RemoteKey.MENU -> Transition(state.copy(phase = LongPhase.BottomDrawer, pendingOk = false))
                    RemoteKey.OK -> Transition(state) // handled above
                    RemoteKey.PLAY_PAUSE -> Transition(state, listOf(Effect.TogglePlayPause))
                    RemoteKey.PLAY -> Transition(state, listOf(Effect.SetPlaying(true)))
                    RemoteKey.PAUSE -> Transition(state, listOf(Effect.SetPlaying(false)))
                    RemoteKey.FAST_FORWARD -> Transition(state, if (state.live) emptyList() else listOf(Effect.SeekBy(SKIP_STEP_SEC)))
                    RemoteKey.REWIND -> Transition(state, if (state.live) emptyList() else listOf(Effect.SeekBy(-SKIP_STEP_SEC)))
                    RemoteKey.CHANNEL_UP, RemoteKey.PREVIOUS ->
                        Transition(state, if (input.repeat == 0) listOf(step(state.live, -1)) else emptyList())
                    RemoteKey.CHANNEL_DOWN, RemoteKey.NEXT ->
                        Transition(state, if (input.repeat == 0) listOf(step(state.live, +1)) else emptyList())
                    RemoteKey.BACK -> Transition(state.returnTo, listOf(Effect.ClosePlayer))
                }
            }
            is LongPhase.SeekPreview -> when {
                (key == RemoteKey.LEFT || key == RemoteKey.RIGHT) && input.phase == KeyPhase.DOWN ->
                    Transition(state.copy(phase = LongPhase.SeekPreview(phase.offsetSec + direction(key) * seekStep(input.repeat), key)))
                key == phase.held && input.phase == KeyPhase.UP -> commitSeek(state, phase)
                key == RemoteKey.OK && input.phase == KeyPhase.DOWN -> commitSeek(state, phase)
                key == RemoteKey.BACK && input.phase == KeyPhase.DOWN -> Transition(state.copy(phase = LongPhase.Playing))
                else -> Transition(state)
            }
            LongPhase.BottomDrawer -> onDown(state, input) {
                if (key == RemoteKey.BACK || key == RemoteKey.MENU) Transition(state.copy(phase = LongPhase.Playing)) else pass(state)
            }
            LongPhase.ChannelList -> onDown(state, input) {
                when (key) {
                    RemoteKey.BACK -> Transition(state.copy(phase = LongPhase.Playing))
                    RemoteKey.CHANNEL_UP -> Transition(state, listOf(Effect.ChannelStep(-1)))
                    RemoteKey.CHANNEL_DOWN -> Transition(state, listOf(Effect.ChannelStep(+1)))
                    else -> pass(state)
                }
            }
        }
    }

    private fun shortFeed(state: RemoteState.ShortFeed, input: KeyInput): Transition {
        val key = input.key
        if (key == RemoteKey.MENU && input.repeat > 0) return Transition(state)
        return when (state.phase) {
            ShortPhase.FEED_PLAYING -> when {
                key == RemoteKey.RIGHT && input.phase == KeyPhase.DOWN ->
                    // A held → plays at 2x; a tap (released before the first repeat) opens the side drawer.
                    if (input.repeat > 0) Transition(state.copy(phase = ShortPhase.SPEED_2X), listOf(Effect.Boost(true)))
                    else Transition(state)
                key == RemoteKey.RIGHT && input.phase == KeyPhase.UP -> Transition(state.copy(phase = ShortPhase.SIDE_DRAWER))
                else -> onDown(state, input) {
                    when (key) {
                        RemoteKey.UP, RemoteKey.CHANNEL_UP, RemoteKey.PREVIOUS ->
                            Transition(state, if (input.repeat == 0) listOf(Effect.FeedStep(-1)) else emptyList())
                        RemoteKey.DOWN, RemoteKey.CHANNEL_DOWN, RemoteKey.NEXT ->
                            Transition(state, if (input.repeat == 0) listOf(Effect.FeedStep(+1)) else emptyList())
                        RemoteKey.LEFT, RemoteKey.MENU -> Transition(state.copy(phase = ShortPhase.ACTION_DOCK))
                        RemoteKey.OK, RemoteKey.PLAY_PAUSE ->
                            Transition(state, if (input.repeat == 0) listOf(Effect.TogglePlayPause) else emptyList())
                        RemoteKey.PLAY -> Transition(state, listOf(Effect.SetPlaying(true)))
                        RemoteKey.PAUSE -> Transition(state, listOf(Effect.SetPlaying(false)))
                        RemoteKey.FAST_FORWARD -> Transition(state, listOf(Effect.SeekBy(SEEK_STEP_SEC)))
                        RemoteKey.REWIND -> Transition(state, listOf(Effect.SeekBy(-SEEK_STEP_SEC)))
                        RemoteKey.BACK -> Transition(state.returnTo, listOf(Effect.ClosePlayer))
                        RemoteKey.RIGHT -> Transition(state)
                    }
                }
            }
            ShortPhase.SPEED_2X ->
                if (key == RemoteKey.RIGHT && input.phase == KeyPhase.UP) {
                    Transition(state.copy(phase = ShortPhase.FEED_PLAYING), listOf(Effect.Boost(false)))
                } else {
                    Transition(state)
                }
            // ← moves through the episode grid first: the drawer reports LeftDrawerEdge when it cannot.
            // 菜单 always reaches the menu, even over comments that have nothing to focus (#267).
            ShortPhase.SIDE_DRAWER -> onDown(state, input) {
                when (key) {
                    RemoteKey.BACK -> Transition(state.copy(phase = ShortPhase.FEED_PLAYING))
                    RemoteKey.MENU -> Transition(state.copy(phase = ShortPhase.ACTION_DOCK))
                    else -> pass(state)
                }
            }
            ShortPhase.OPTIONS -> onDown(state, input) {
                if (key == RemoteKey.BACK || key == RemoteKey.MENU) Transition(state.copy(phase = ShortPhase.FEED_PLAYING)) else pass(state)
            }
            // → closes the dock on release: closing on press handed the release to the feed, where a
            // released → opens the side drawer (#267).
            ShortPhase.ACTION_DOCK -> when {
                key == RemoteKey.RIGHT ->
                    if (input.phase == KeyPhase.UP) Transition(state.copy(phase = ShortPhase.FEED_PLAYING)) else Transition(state)
                else -> onDown(state, input) {
                    if (key == RemoteKey.BACK || key == RemoteKey.MENU) Transition(state.copy(phase = ShortPhase.FEED_PLAYING)) else pass(state)
                }
            }
        }
    }

    /** Closing a modal over the browse layer hands focus back to the zone it came from. */
    private fun closeModal(state: RemoteState.Modal) =
        Transition(state.returnTo, listOfNotNull((state.returnTo as? RemoteState.Browse)?.let(::focusOf)))

    private fun openModePicker(state: RemoteState): Transition = when (state) {
        is RemoteState.Browse -> Transition(RemoteState.ModePicker(state))
        is RemoteState.ModePicker -> Transition(state)
        is RemoteState.Modal -> openModePicker(state.returnTo)
        is RemoteState.LongPlayer, is RemoteState.ShortFeed ->
            Transition(RemoteState.ModePicker(RemoteState.BrowseContent), listOf(Effect.ClosePlayer))
        is RemoteState.Reader ->
            Transition(RemoteState.ModePicker(RemoteState.BrowseContent), listOf(Effect.CloseReader))
        RemoteState.DetailSheet, RemoteState.CreatorSheet ->
            Transition(RemoteState.ModePicker(RemoteState.BrowseContent))
    }

    private fun baseOf(state: RemoteState): RemoteState =
        if (state is RemoteState.Modal) baseOf(state.returnTo) else state

    private fun commitSeek(state: RemoteState.LongPlayer, phase: LongPhase.SeekPreview) =
        Transition(state.copy(phase = LongPhase.Playing), if (phase.offsetSec != 0) listOf(Effect.SeekBy(phase.offsetSec)) else emptyList())

    /** Seek grows from 10 s taps to 30 s and then 60 s steps the longer ←/→ is held. */
    fun seekStep(repeat: Int): Int = when {
        repeat < 10 -> SEEK_STEP_SEC
        repeat < 30 -> 30
        else -> 60
    }

    private fun direction(key: RemoteKey) = if (key == RemoteKey.LEFT) -1 else 1

    private fun step(live: Boolean, delta: Int): Effect = if (live) Effect.ChannelStep(delta) else Effect.VideoStep(delta)

    private fun focusOf(state: RemoteState.Browse): Effect =
        if (state == RemoteState.BrowseRail) Effect.FocusRail else Effect.FocusContent

    private fun pass(state: RemoteState) = Transition(state, consumed = false)

    /** Most layers act on DOWN only; their UP events go to whoever got the DOWN. */
    private inline fun onDown(state: RemoteState, input: KeyInput, block: (RemoteKey) -> Transition): Transition =
        if (input.phase == KeyPhase.DOWN) block(input.key) else pass(state)
}

/** What OK on a card does (contract §6.3 state diagram). */
enum class OpenAction { DETAIL, LONG_PLAYER, LIVE_PLAYER, SHORT_FEED, CREATOR, DYNAMIC_POST }

fun openActionFor(card: MediaCard): OpenAction = when {
    card.isDynamicPostCard -> OpenAction.DYNAMIC_POST
    card.isUserCard -> OpenAction.CREATOR
    card.isLive || card.source == Mode.LIVE -> OpenAction.LIVE_PLAYER
    card.isCollection -> OpenAction.DETAIL
    card.source.vertical || card.isVertical -> OpenAction.SHORT_FEED
    card.source == Mode.BILI || card.source == Mode.YOUTUBE ->
        if (card.totalEpisodes > 1) OpenAction.DETAIL else OpenAction.LONG_PLAYER
    else -> OpenAction.DETAIL
}
