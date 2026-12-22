package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// The system's media controls (#786): the media keys of keyboards and
// headsets, Windows' media flyout and lock screen, macOS's Now Playing and
// Linux's MPRIS clients show and drive one session, the player the app's
// own 播放/暂停 key goes to. mygo.NowPlaying is one per app, so only this
// file talks to it.

// mediaSession is a player as the system's media controls show and drive it.
type mediaSession struct {
	title, artist, album string
	at, dur              time.Duration // dur is 0 for a live stream, which shows no progress
	rate                 float64
	playing              bool
	toggle               func()
	stop                 func()              // nil where the player has no stop
	step                 func(d int)         // nil without another episode, track or video
	canPrev, canNext     bool                // where step goes
	seek                 func(time.Duration) // nil for a live stream
}

// nowPlayingHost is the subset of *mygo.NowPlayingModule the app uses, which
// a test replaces.
type nowPlayingHost interface {
	Set(mygo.NowPlayingInfo)
	SetPlayback(mygo.PlaybackState, time.Duration)
	Clear()
	OnCommand(func(mygo.MediaCommand, time.Duration)) (off func())
}

// nowPlayingSystem is the host of an app given none: tests keep off the system's.
var nowPlayingSystem nowPlayingHost = mygo.NowPlaying

// nowPlayingShown is what the system was last told, to tell it again only
// what changed: the track's metadata, the state, or a position that jumped.
type nowPlayingShown struct {
	host  nowPlayingHost // nil uses nowPlayingSystem
	off   func()         // the command handler, while the system shows a session
	meta  nowPlayingMeta
	state mygo.PlaybackState
	at    time.Duration // the position as told, at since
	since time.Time
}

type nowPlayingMeta struct {
	title, artist, album string
	dur                  time.Duration
	rate                 float64
	commands             mygo.MediaCommand
}

// nowPlayingDrift is how far the position may stray from where the system
// counts it to be before it is told again: a seek, a stall or a reload.
const nowPlayingDrift = 2 * time.Second

func (n *nowPlayingShown) hostOrDefault() nowPlayingHost {
	if n.host != nil {
		return n.host
	}
	return nowPlayingSystem
}

// syncNowPlaying tells the system what mediaSession finds, if it changed.
// view runs it each frame; what changes playback while no frame comes, as
// Ximalaya in the tray, runs it too.
func (a *app) syncNowPlaying() {
	n := &a.nowPlaying
	host := n.hostOrDefault()
	if a.systemMediaControlsOff {
		if n.off != nil {
			n.off()
			n.off = nil
			host.Clear()
		}
		return
	}
	s, ok := a.mediaSession()
	if !ok {
		if n.off != nil {
			n.off()
			n.off = nil
			host.Clear()
		}
		return
	}
	state := onOff(s.playing, mygo.PlaybackPlaying, mygo.PlaybackPaused)
	meta := nowPlayingMeta{title: s.title, artist: s.artist, album: s.album, dur: s.dur, rate: s.rate, commands: s.commands()}
	now := a.clockNow()
	switch {
	case n.off == nil || meta != n.meta:
		if n.off == nil {
			n.off = host.OnCommand(a.mediaCommand)
		}
		host.Set(mygo.NowPlayingInfo{
			Title: rawStr(s.title), Artist: s.artist, Album: s.album,
			Duration: s.dur, Position: s.at, Rate: s.rate, State: state, Commands: meta.commands,
		})
	case state != n.state || s.dur > 0 && absDuration(s.at-n.counted(now)) > nowPlayingDrift:
		host.SetPlayback(state, s.at)
	default:
		return
	}
	n.meta, n.state, n.at, n.since = meta, state, s.at, now
}

// counted is where the system counts playback to be now.
func (n *nowPlayingShown) counted(now time.Time) time.Duration {
	if n.state != mygo.PlaybackPlaying {
		return n.at
	}
	return n.at + time.Duration(float64(now.Sub(n.since))*max(n.meta.rate, 0))
}

func absDuration(d time.Duration) time.Duration { return max(d, -d) }

func (s mediaSession) commands() mygo.MediaCommand {
	c := mygo.MediaPlay | mygo.MediaPause
	if s.stop != nil {
		c |= mygo.MediaStop
	}
	if s.step != nil && s.canPrev {
		c |= mygo.MediaPrevious
	}
	if s.step != nil && s.canNext {
		c |= mygo.MediaNext
	}
	if s.seek != nil && s.dur > 0 {
		c |= mygo.MediaSeek
	}
	return c
}

// mediaCommand does a command of the media keys or the system's controls,
// which mygo calls on the main thread, to the session as it is now.
func (a *app) mediaCommand(cmd mygo.MediaCommand, pos time.Duration) {
	if a.systemMediaControlsOff {
		return
	}
	s, ok := a.mediaSession()
	if !ok {
		return
	}
	switch cmd {
	case mygo.MediaPlay, mygo.MediaPause:
		if s.playing == (cmd == mygo.MediaPlay) {
			return
		}
		a.blurResume = nil // the user decided, as 全局播放 / 暂停 does (#531)
		s.toggle()
	case mygo.MediaStop:
		if s.stop == nil {
			return
		}
		s.stop()
	case mygo.MediaNext, mygo.MediaPrevious:
		d := onOff(cmd == mygo.MediaNext, 1, -1)
		if s.step == nil || !onOff(d > 0, s.canNext, s.canPrev) {
			return
		}
		s.step(d)
	case mygo.MediaSeek:
		if s.seek == nil || s.dur <= 0 {
			return
		}
		s.seek(pos)
	default:
		return
	}
	a.syncNowPlaying()
	a.syncFollowAway()
	a.syncAwake()
	a.redraw()
}

// mediaSession is the player the media keys go to, false while none is.
// A video playing in the main pane comes first, then 番茄听书 read in
// MyFanqie, then Ximalaya, which plays on from other modes, then a paused
// video. 老板键 and 隐身 hide the app, from the system's controls too.
func (a *app) mediaSession() (mediaSession, bool) {
	if a.quitting || a.bossHidden || a.stealth.hidMain {
		return mediaSession{}, false
	}
	video, ok := a.videoSession()
	if ok && video.playing {
		return video, true
	}
	if s, ok := a.fqTTSMediaSession(); ok {
		return s, true
	}
	if s, ok := a.xmMediaSession(); ok {
		return s, true
	}
	return video, ok
}

// videoSession is the main pane's video player, false while it shows none.
func (a *app) videoSession() (mediaSession, bool) {
	if a.isShortVideo() {
		return a.shortVideoSession()
	}
	shows := a.hgPlaying() || a.biliPlaying() || a.biliLivePlaying() || a.ytPlaying() || a.rrPlaying() ||
		a.tvPlaying() || a.tvLivePlaying() || a.pluginPlaying() || a.mode == modeLive && a.livePlaying()
	if !shows {
		return mediaSession{}, false
	}
	sp, ok := a.playback(a.mode)
	if !ok || sp.toggle == nil {
		return mediaSession{}, false
	}
	album := a.modeTitle(a.mode)
	s := mediaSession{
		title: firstNonEmptyStr(sp.title, album), artist: firstNonEmptyStr(sp.artist, album), album: album,
		playing: !sp.paused, toggle: sp.toggle, step: sp.step, canPrev: sp.canPrev, canNext: sp.canNext, rate: 1,
	}
	if !sp.live {
		s.at, s.dur, s.seek, s.rate = sp.at, sp.dur, sp.seek, a.rateOf(a.mode)
	}
	return s, true
}

func (a *app) setSystemMediaControls(on bool) {
	a.systemMediaControlsOff = !on
	a.syncNowPlaying()
}

// shortVideoSession is the Douyin or TikTok video showing: the feed's, or
// a search result playing in the single-column list (#744).
func (a *app) shortVideoSession() (mediaSession, bool) {
	s, inline := a.searchInline, a.searchInline != nil
	if !inline {
		s = a.shownVideo()
	}
	if s == nil {
		return mediaSession{}, false
	}
	album := a.modeTitle(a.mode)
	v := s.v
	ms := mediaSession{
		title:   firstNonEmptyStr(strings.Join(strings.Fields(v.Desc), " "), album),
		artist:  firstNonEmptyStr(v.Author, album),
		album:   album,
		rate:    1,
		playing: !a.paused,
		toggle:  a.toggle,
	}
	if v.Live == nil && !v.IsAlbum() {
		ms.at, ms.dur, ms.rate = s.at(), v.Duration, a.rateOf(a.mode)
		ms.seek = func(t time.Duration) { a.seek(s, t) }
	}
	if !inline { // the feed goes on both ways as ↑ and ↓ do, which load more at its ends
		ms.step, ms.canPrev, ms.canNext = a.step, true, true
	}
	return ms, true
}
