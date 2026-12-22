package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/media"
)

const (
	hgCheckpointInterval = 2 * time.Second
	hgDrawerDefaultMinW  = 1060
	hgDrawerWidth        = 340
	// hgEndStallWindow is how close to the reported duration playback must be
	// before a stalled playhead (a decoder that never reports EOF/Ended) can
	// fall back to ending the episode (#398).
	hgEndStallWindow = 500 * time.Millisecond
	// hgEndStallTimeout is how long playback must sit motionless near the end
	// before the stall fallback ends the episode (#398).
	hgEndStallTimeout     = 1500 * time.Millisecond
	hgLoadingOverlayDelay = 450 * time.Millisecond
	// hgSeamlessLoadingOverlayDelay holds 「正在解析播放地址…」 back while an
	// auto-next keeps the last frame on screen: a short drama opens its next
	// episode in 0.5–1.5s on Windows, so only a real stall shows it (#961).
	hgSeamlessLoadingOverlayDelay = 2 * time.Second
)

// hgClockPlayer is an optional interface implemented by test doubles for
// videoPlayer so hgPlayer can drive position, duration, seek, volume, mute,
// and speed without instantiating a real AVPlayer or Media Foundation engine.
type hgClockPlayer interface {
	Position() time.Duration
	Duration() time.Duration
	Seeking() bool
	Seek(time.Duration)
	SetVolume(float64)
	SetMuted(bool)
	SetSpeed(float64)
}

// hgEndReporter is an optional interface implemented by media.Live on
// platforms where episode completion must wait for split audio to drain after
// the muted video track reaches its last frame (#398).
type hgEndReporter interface {
	Ended() bool
}

// hgStageHUD tracks auto-hide state for a player's overlays and cursor. They
// show as the player opens, then only the pointer wakes them: a new episode,
// part or room keeps hidden bars hidden, in the window as in 全屏 (#330,
// #357, #524).
type hgStageHUD struct {
	opened         bool
	activeAt       time.Time
	pointerX       float32
	pointerY       float32
	wasOver        bool
	overlayHovered bool
}

func (h *hgStageHUD) want(now time.Time, px, py float32, over, pinned bool) (show bool, hideIn time.Duration) {
	if !h.opened {
		h.opened = true
		h.activeAt = now
	}
	switch {
	case over && (!h.wasOver || px != h.pointerX || py != h.pointerY):
		h.activeAt = now
		h.pointerX, h.pointerY = px, py
	case !over && h.wasOver:
		h.activeAt = time.Time{}
	}
	h.wasOver = over
	if pinned {
		return true, 0
	}
	if h.activeAt.IsZero() {
		return false, 0
	}
	elapsed := now.Sub(h.activeAt)
	if elapsed < controlsHideAfter {
		return true, controlsHideAfter - elapsed
	}
	return false, 0
}

type hgSeasonPreview struct {
	season   hg.Season
	episodes []hg.Episode
	group    int
	loading  bool
	err      hg.ErrorInfo
	cancel   context.CancelFunc
}

// hgPlayer manages active episode playback, 75% next-episode pre-resolution,
// per-series progress checkpointing, danmaku playback, and the episode drawer.
type hgPlayer struct {
	series         hg.Series
	episodes       []hg.Episode
	seasons        []hg.Season
	related        hg.RelatedWorks
	relatedLoaded  bool
	relatedLoading bool
	relatedGen     int
	authorWorks    hgAuthorWorksState
	feed           bool // in 刷剧: the wheel and ↑/↓ move to another drama
	epIdx          int
	epGroup        int
	preview        *hgSeasonPreview
	reservation    *hg.Series // upcoming season shown in the reminder dialog
	drawerOpen     bool
	drawerInit     bool
	drawerFull     theaterDrawer
	drawerTab      int // 0 = 选集, 1 = 评论, 2 = 弹幕, 3 = 简介, 4 = 相关
	commentTab     int // 0 = 本集评论, 1 = 剧评

	picking   bool // the 选集 key opened the drawer: the arrows move pick, Enter plays it (pickingEpisodes)
	pick      int
	pickMoved bool // pick moved since the drawer last showed it
	pickCols  int  // episodes in a row of 选集's grid as last laid out: wider under the video (#325)

	listLoading bool
	listLoaded  bool
	listErr     hg.ErrorInfo
	listGen     int
	fromStart   bool // the list, once loaded, plays from its first episode, not where history left off

	pb             hg.Playback
	quality        string
	activeQuality  string
	pl             players
	holdPl         players // outgoing episode kept paused during same-series seamless switch until next opens
	seamlessSwitch bool    // suppress cover flash during same-series episode cut-over (#502)
	hadEpisode     bool
	loading        bool
	loadingDelay   time.Duration // how long loading runs before its overlay shows; zero shows it at once
	loadingSince   time.Time
	cancel         context.CancelFunc
	loadGen        int
	errInfo        hg.ErrorInfo
	autoRetried    bool
	nextRendition  int  // zero after the last encode; mirrors share an encode
	readerRetry    *int // candidate to reopen if Media Engine reports a codec error

	paused          bool
	resume          time.Duration
	lastAt          time.Duration
	seekTarget      time.Duration
	seeking         bool
	seekWait        seekWait
	savedAt         time.Time
	openedUnchanged bool
	openedEpID      string
	openedEpIdx     int
	openedPos       time.Duration
	finished        bool
	endStallAt      time.Duration
	endStallSince   time.Time

	dragging bool
	dragAt   float32

	hud     hgStageHUD
	swipeAt time.Time
	lastNav time.Time

	qualityOpen    bool
	speedOpen      bool
	volumeOpen     bool
	subtitleOpen   bool
	dmSettingsOpen bool

	// 75% next-episode pre-resolve & stream pre-warm cache (never populated from browse grids).
	prefetchEpID string
	prefetchPB   *hg.Playback
	prefetchCh   <-chan *hg.Playback
	prefetchURL  string
	prefetchWarm *media.WarmVideo
	prefetchGen  int

	// Danmaku playback state.
	danmaku   []hg.Danmaku
	dm        dmField // where they fly
	dmCursor  string
	dmHasMore bool
	dmTotal   int
	dmLoaded  bool
	dmLoading bool
	dmErr     string
	dmGen     int
	dmList    ui.ListState
	dmAuto    autoPager
	dmDraft   string // the 弹幕 being written in the bar
	dmBox     ui.Handle
	dmSending bool

	// Comments & series reviews state.
	epComments     *hgCommentFeed
	seriesComments *hgCommentFeed
}

func (hp *hgPlayer) currentEpisode() (hg.Episode, bool) {
	if hp == nil || hp.epIdx < 0 || hp.epIdx >= len(hp.episodes) {
		return hg.Episode{}, false
	}
	return hp.episodes[hp.epIdx], true
}

// coverOf is episode idx's cover, else the series'.
func (hp *hgPlayer) coverOf(idx int) string {
	if idx >= 0 && idx < len(hp.episodes) && hp.episodes[idx].CoverURL != "" {
		return hp.episodes[idx].CoverURL
	}
	return hp.series.CoverURL
}

// epKey tells episode idx of the series apart from others, as a slide's end.
func (hp *hgPlayer) epKey(idx int) string { return fmt.Sprintf("%s:%d", hp.series.ID, idx) }

func (hp *hgPlayer) episodeNumber(idx int) int {
	if hp == nil {
		return idx + 1
	}
	return hgEpisodeNumber(hp.episodes, idx)
}

func hgEpisodeNumber(episodes []hg.Episode, idx int) int {
	if idx >= 0 && idx < len(episodes) && episodes[idx].Index > 0 {
		return episodes[idx].Index
	}
	return idx + 1
}

func (hp *hgPlayer) displayVP() videoPlayer {
	if hp == nil {
		return nil
	}
	if hp.pl.vp != nil {
		return hp.pl.vp
	}
	return hp.holdPl.vp
}

func (hp *hgPlayer) releaseHold() {
	if hp == nil {
		return
	}
	hp.holdPl.close()
	hp.holdPl = players{}
}

func (hp *hgPlayer) releasePlayer() {
	if hp == nil {
		return
	}
	if hp.cancel != nil {
		hp.cancel()
		hp.cancel = nil
	}
	hp.loading = false
	hp.loadingDelay = 0
	hp.loadingSince = time.Time{}
	hp.loadGen++
	hp.pl.close()
	hp.pl = players{}
	hp.releaseHold()
	hp.seamlessSwitch = false
	hp.seeking = false
	hp.endStallSince = time.Time{}
}

func (hp *hgPlayer) closePrefetch() {
	if hp == nil {
		return
	}
	if hp.prefetchWarm != nil {
		hp.prefetchWarm.Close()
		hp.prefetchWarm = nil
	}
	hp.prefetchEpID = ""
	hp.prefetchPB = nil
	hp.prefetchCh = nil
	hp.prefetchURL = ""
	hp.prefetchGen++
}

func hgNonEmptyURLs(urls ...string) []string {
	var out []string
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" || slices.Contains(out, u) {
			continue
		}
		out = append(out, u)
	}
	return out
}

type hgCandidate struct {
	url           string
	dash          *media.DASHSource
	nextRendition int
	resolution    string
}

type hgPlaybackStart struct {
	pending        <-chan *hg.Playback
	candidate      int
	mediaEngineErr error // retry this candidate with Source Reader
}

// A stalled Media Engine can leave a fully received HEVC stream at zero
// pictures without ever reporting a codec HRESULT (#701).
func hgStalledBeforePicture(vp videoPlayer, err error) bool {
	p, ok := vp.(*streamPlayer)
	if !ok || !errors.Is(err, errNoPicture) || p.lastPictures != 0 {
		return false
	}
	bytes, _ := p.bytesProgress()
	return bytes > 0
}

// hgSourceReaderError: a codec Media Engine rejected, or a loopback proxy it
// never reached behind a system proxy (0xc00d0035, #772). Source Reader plays
// a file Go downloaded, which opens no URL.
func hgSourceReaderError(code uint32) bool {
	return runtime.GOOS == "windows" && (code == 0xc00d5212 || code == 0xc00d36b4 || code == 0xc00d0035)
}

// hgClassifyPlaybackError classifies a playback error with stream codec context.
// When every stream in pb uses an undecodable codec (such as bytevc2 / VVC),
// a native decode/open error is reported as UnsupportedCodecError instead of
// blaming Windows' HEVC extension (#486).
func hgClassifyPlaybackError(pb hg.Playback, err error) hg.ErrorInfo {
	if err == nil {
		return hg.ErrorInfo{Kind: hg.ErrKindNone}
	}
	info := hg.ClassifyError(err)
	if codec := hg.UnsupportedCodec(pb); codec != "" {
		switch info.Kind {
		case hg.ErrKindCodecUnsupported, hg.ErrKindOther:
			return hg.ClassifyError(&hg.UnsupportedCodecError{
				Codec: codec,
				Code:  info.Code,
				Cause: err,
			})
		}
	}
	return info
}

func hgCandidates(pb hg.Playback, quality string, key []byte) []hgCandidate {
	var out []hgCandidate
	seen := make(map[string]bool)
	audioURLs := hgNonEmptyURLs(pb.AudioURL, pb.AudioBackupURL)
	for _, st := range hg.OrderedStreams(pb, quality, media.PreferH264) {
		urls := hgNonEmptyURLs(st.URL, st.BackupURL)
		start := len(out)
		res := hg.FormatResolution(st)
		if len(audioURLs) > 0 && len(urls) > 0 {
			dash := &media.DASHSource{
				Video: media.DASHTrack{
					URLs: urls, InitRange: st.InitRange, IndexRange: st.IndexRange,
					Bandwidth: int(st.Bitrate), Codecs: st.Codec, Width: st.Width, Height: st.Height, DecryptKey: key,
				},
				Audio:    &media.DASHTrack{URLs: audioURLs, InitRange: pb.AudioInitRange, IndexRange: pb.AudioIndexRange, DecryptKey: key},
				Duration: pb.Duration,
			}
			out = append(out, hgCandidate{url: urls[0], dash: dash, resolution: res})
		} else {
			for _, u := range urls {
				if !seen[u] {
					seen[u] = true
					out = append(out, hgCandidate{url: u, resolution: res})
				}
			}
		}
		for i := start; i < len(out); i++ {
			out[i].nextRendition = len(out)
		}
	}
	return out
}

func hgStartPrewarm(pb hg.Playback, quality string, client *http.Client) (string, *media.WarmVideo) {
	if strings.TrimSpace(pb.AudioURL) != "" {
		return "", nil
	}
	opts := media.StreamOptions{Client: client, LoudnessNorm: loudnessNormNow.Load(), SplitMP4Audio: true, ManualReaderFallback: true}
	if pb.Protected {
		key, err := hg.DecodeKeyHex(pb.KeyHex)
		if err != nil {
			return "", nil
		}
		opts.DecryptKey = key
	}
	_, candidates := hg.SelectStream(pb, quality, media.PreferH264)
	if len(candidates) == 0 {
		return "", nil
	}
	warm := media.PreloadStream(context.Background(), candidates[0], opts)
	if warm == nil {
		return "", nil
	}
	return candidates[0], warm
}

func (hp *hgPlayer) clearDanmaku() {
	if hp == nil {
		return
	}
	hp.danmaku = nil
	hp.dm = dmField{}
	hp.dmCursor = ""
	hp.dmHasMore = false
	hp.dmTotal = 0
	hp.dmLoaded = false
	hp.dmErr = ""
	hp.dmLoading = false
	hp.dmList = ui.ListState{}
}

func (hp *hgPlayer) isSeeking() bool {
	if hp == nil {
		return false
	}
	if hp.pl.live != nil {
		return hp.pl.live.Seeking()
	}
	if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
		return cp.Seeking()
	}
	return false
}

func (hp *hgPlayer) at() time.Duration {
	if hp == nil {
		return 0
	}
	switch {
	case hp.pl.live != nil:
		if p, ok := hp.pl.vp.(*streamPlayer); ok {
			p.update()
		}
		return hp.pl.live.Position()
	case hp.pl.vp != nil:
		if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
			return cp.Position()
		}
	case hp.pl.dec != nil:
		return time.Duration(hp.pl.dec.done.Load())
	}
	return hp.resume
}

func (hp *hgPlayer) currentPos() time.Duration {
	if hp == nil {
		return 0
	}
	if hp.seeking && hp.isSeeking() {
		return hp.seekTarget
	}
	return hp.at()
}

func (hp *hgPlayer) duration() time.Duration {
	if hp == nil {
		return 0
	}
	if hp.pl.live != nil {
		if d := hp.pl.live.Duration(); d > 0 {
			return d
		}
	}
	if hp.pl.vp != nil {
		if sp, ok := hp.pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Duration() > 0 {
			return sp.engine.Duration()
		}
		if cp, ok := hp.pl.vp.(hgClockPlayer); ok && cp.Duration() > 0 {
			return cp.Duration()
		}
	}
	if hp.pb.Duration > 0 {
		return hp.pb.Duration
	}
	if ep, ok := hp.currentEpisode(); ok && ep.Duration > 0 {
		return ep.Duration
	}
	if hp.pl.live != nil {
		if rem := hp.pl.live.UntilEnd(); rem > 0 && rem < time.Hour {
			return hp.pl.live.Position() + rem
		}
	}
	return 0
}

func (hp *hgPlayer) ended(at, dur time.Duration) bool {
	return hp.endedAt(at, dur, time.Now())
}

func (hp *hgPlayer) endedAt(at, dur time.Duration, now time.Time) bool {
	if hp == nil || hp.pl.vp == nil || hp.paused || hp.finished {
		return false
	}
	if hp.seeking && hp.isSeeking() {
		hp.endStallSince = time.Time{}
		return false
	}
	if errors.Is(hp.pl.vp.Err(), io.EOF) {
		return true
	}
	hasLiveEnd := false
	if hp.pl.live != nil {
		if er, ok := any(hp.pl.live).(hgEndReporter); ok {
			hasLiveEnd = true
			if er.Ended() {
				return true
			}
		}
	}
	if !hasLiveEnd {
		if sp, ok := hp.pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Ended() {
			return true
		}
		if er, ok := hp.pl.vp.(hgEndReporter); ok && er.Ended() {
			return true
		}
	}
	if dur > 5*time.Second && at+time.Second < hp.lastAt && hp.lastAt > dur-5*time.Second {
		return true
	}
	// Fallback only when a decoder freezes near the end without emitting
	// EOF/Ended: never cut off while playback is still advancing (#398).
	if dur > 2*time.Second && at >= dur-hgEndStallWindow {
		if hp.endStallSince.IsZero() || at != hp.endStallAt {
			hp.endStallAt = at
			hp.endStallSince = now
			return false
		}
		return now.Sub(hp.endStallSince) >= hgEndStallTimeout
	}
	hp.endStallSince = time.Time{}
	return false
}

func (hp *hgPlayer) applyVolume(gain float64, muted bool) {
	if hp == nil {
		return
	}
	if hp.pl.live != nil {
		hp.pl.live.SetLoudnessNorm(loudnessNormNow.Load())
		hp.pl.live.SetMuted(muted)
		hp.pl.live.SetVolume(gain)
	}
	if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
		cp.SetMuted(muted)
		cp.SetVolume(gain)
	}
}

func (hp *hgPlayer) applySpeed(speed float64) {
	if hp == nil || speed <= 0 {
		return
	}
	if hp.pl.live != nil {
		hp.pl.live.SetSpeed(speed)
	}
	if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
		cp.SetSpeed(speed)
	}
}

func (hp *hgPlayer) playMedia(gain float64, muted bool) {
	if hp == nil || hp.pl.vp == nil {
		return
	}
	hp.pl.vp.Play()
	hp.applyVolume(gain, muted)
	if hp.pl.live != nil {
		hp.pl.live.Play()
	}
}

func (hp *hgPlayer) pauseMedia() {
	if hp == nil || hp.pl.vp == nil {
		return
	}
	hp.pl.vp.Pause()
	if hp.pl.live != nil {
		hp.pl.live.Pause()
	}
}

// jump is a seek the user asked for: the stage shows when it waits for data.
func (hp *hgPlayer) jump(t time.Duration) {
	hp.seekMedia(t)
	hp.seekWait.start()
}

func (hp *hgPlayer) seekMedia(t time.Duration) {
	if hp == nil {
		return
	}
	if hp.pl.live != nil {
		hp.pl.live.Seek(t)
	}
	if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
		cp.Seek(t)
	}
	hp.seekTarget = t
	hp.seeking = true
	hp.lastAt = t
	hp.resume = t
	hp.finished = false
	hp.endStallSince = time.Time{}
}

func (hp *hgPlayer) qualityOptions() []string {
	out := []string{"智能"}
	seen := map[string]bool{"智能": true}
	if hp == nil {
		return out
	}
	for _, st := range hg.PlayableStreams(hp.pb) {
		label := strings.TrimSpace(hgFirstNonEmpty(st.Definition, st.Quality))
		if label == "" {
			continue
		}
		key := strings.ToLower(label)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, label)
	}
	return out
}

func (h *hgApp) savedPosition(seriesID string, ep hg.Episode) time.Duration {
	entry, _ := hgMergedProgress(h, seriesID)
	return entry.ResumePosition(ep)
}

// hgPlaying reports whether MyHongguo currently shows the episode player page.
func (a *app) hgPlaying() bool {
	if a.mode != modeHongguo || a.hg == nil {
		return false
	}
	top := a.hg.top()
	return top != nil && top.kind == hgPagePlayer
}

func (a *app) hgApplyVolume(gain float64, muted bool) {
	if a.hg != nil && a.hg.player != nil {
		a.hg.player.applyVolume(gain, muted)
	}
}

func (a *app) hgApplySpeed(speed float64) {
	if a.hg != nil && a.hg.player != nil {
		a.hg.player.applySpeed(speed)
	}
}

// hgOpenPlayer pushes hgPagePlayer, initializes hgPlayer, and starts playback
// (fetching episodes first when launched directly from a 追剧 card).
func (a *app) hgOpenPlayer(series hg.Series, episodes []hg.Episode, epIndex int) {
	h := a.ensureHG()
	a.hgCheckAuth()
	a.hgReleasePlayer()
	h.seenTrackUpdate(series.ID, series.EpisodeCount)
	hgSettleRelease(h, &series)

	var seasons []hg.Season
	var (
		related       hg.RelatedWorks
		relatedLoaded bool
		preEpID       string
		prePB         *hg.Playback
		prePending    <-chan *hg.Playback
		preURL        string
		preWarm       *media.WarmVideo
	)
	needCount := series.FollowCount <= 0
	if top := h.top(); top != nil && top.kind == hgPageDetail && top.seriesID == series.ID {
		needCount = needCount && top.loading // a loaded detail page already asked
		if len(top.seasons) > 0 {
			seasons = slices.Clone(top.seasons)
		}
		if top.relatedLoaded {
			related = top.related.Clone()
			relatedLoaded = true
		}
		if top.prefetchEpID != "" && (top.prefetchPB != nil || top.prefetchCh != nil) {
			preEpID = top.prefetchEpID
			prePB = top.prefetchPB
			prePending = top.prefetchCh
			preURL = top.prefetchURL
			preWarm = top.prefetchWarm
			top.prefetchWarm = nil
			top.closePrefetch()
		}
	}
	if !relatedLoaded {
		if cached := h.detailCache[series.ID]; cached != nil && cached.relatedLoaded && time.Since(cached.savedAt) < hgDetailCacheTTL {
			related = cached.related.Clone()
			relatedLoaded = true
		}
	}

	eps := slices.Clone(episodes)
	if len(eps) > 0 {
		epIndex = max(0, min(epIndex, len(eps)-1))
	} else {
		epIndex = 0
	}

	hp := &hgPlayer{
		series:        series,
		episodes:      eps,
		seasons:       seasons,
		related:       related,
		relatedLoaded: relatedLoaded,
		epIdx:         epIndex,
		epGroup:       epIndex / hgEpisodeGroupSize,
		quality:       a.quality,
		prefetchEpID:  preEpID,
		prefetchPB:    prePB,
		prefetchCh:    prePending,
		prefetchURL:   preURL,
		prefetchWarm:  preWarm,
	}
	if !a.clear && normalizeDefaultVideoPanel(a.defaultVideoPanel) == "comments" {
		hp.drawerOpen, hp.drawerInit, hp.drawerTab = true, true, hgDrawerTabComments
	}
	p := &hgPage{
		kind:     hgPagePlayer,
		title:    hgFirstNonEmpty(series.Title, "播放"),
		seriesID: series.ID,
		series:   series,
		episodes: eps,
		epIdx:    epIndex,
	}
	h.stack = append(h.stack, p)
	h.player = hp

	if len(hp.seasons) == 0 && series.ID != "" {
		a.hgFetchPlayerSeasons(hp)
	}
	if needCount {
		a.hgFetchPlayerDetail(hp)
	}
	if len(hp.episodes) == 0 {
		if hp.series.IsUpcoming() {
			hp.listLoaded = true
			return
		}
		a.hgFetchPlayerEpisodes(hp)
		return
	}
	hp.listLoaded = true
	a.hgPlayEpisode(epIndex)
}

func (a *app) hgFetchPlayerSeasons(hp *hgPlayer) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || hp.series.ID == "" {
		return
	}
	id, svc := hp.series.ID, h.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		seasons, err := svc.Seasons(ctx, id)
		cancel()
		a.post(func() {
			if a.hg != h || h.player != hp || hp.series.ID != id {
				return
			}
			if err == nil && len(seasons) > 0 {
				hp.seasons = seasons
			}
		})
	}()
}

// hgFetchPlayerDetail gets what only series detail carries for a drama the
// player opened without it (刷剧, a card, another season): the 追剧 count
// the stage's bar shows (#337) and the score, synopsis, tags and cast of
// 简介 (#356).
func (a *app) hgFetchPlayerDetail(hp *hgPlayer) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || hp.series.ID == "" || hp.series.FollowCount > 0 {
		return
	}
	id, svc := hp.series.ID, h.svc
	if e := h.detailCache[id]; e != nil && time.Since(e.savedAt) < hgDetailCacheTTL {
		hgFillSeriesInfo(&hp.series, e.series)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		s, err := svc.GetSeries(ctx, id)
		cancel()
		if err != nil {
			return
		}
		a.post(func() {
			if a.hg == h && h.player == hp && hp.series.ID == id {
				hadNovel := hp.series.RelatedNovel != nil
				hadGenre := hp.series.Category != "" || len(hp.series.Tags) > 0
				hgFillSeriesInfo(&hp.series, s)
				gainedMeta := (!hadNovel && hp.series.RelatedNovel != nil) || (!hadGenre && (hp.series.Category != "" || len(hp.series.Tags) > 0))
				if gainedMeta && (hp.relatedLoaded || hp.relatedLoading) {
					hp.relatedLoaded = false
					hp.relatedLoading = false
				}
				if hp.drawerOpen && hp.drawerTab == hgDrawerTabInfo && !hp.relatedLoaded && !hp.relatedLoading {
					a.hgLoadPlayerRelated(hp)
				}
			}
		})
	}()
}

// hgFillSeriesInfo puts on s what detail says of the series itself, its
// episodes and release state staying the player's.
func hgFillSeriesInfo(s *hg.Series, detail hg.Series) {
	s.FollowCount = cmp.Or(detail.FollowCount, s.FollowCount)
	s.Abstract = cmp.Or(detail.Abstract, s.Abstract)
	s.Score = cmp.Or(detail.Score, s.Score)
	s.Category = cmp.Or(detail.Category, s.Category)
	if s.ContentType == 0 && detail.ContentType != 0 {
		s.ContentType = detail.ContentType
	}
	if len(detail.Tags) > 0 {
		s.Tags = detail.Tags
	}
	if len(detail.Actors) > 0 {
		s.Actors = detail.Actors
	}
	if s.RelatedNovel == nil && detail.RelatedNovel != nil {
		rn := *detail.RelatedNovel
		if len(detail.RelatedNovel.Tags) > 0 {
			rn.Tags = slices.Clone(detail.RelatedNovel.Tags)
		}
		s.RelatedNovel = &rn
	}
}

func (a *app) hgFetchPlayerEpisodes(hp *hgPlayer) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || hp.series.ID == "" {
		return
	}
	hp.listGen++
	hp.listLoading = true
	hp.listLoaded = false
	hp.listErr = hg.ErrorInfo{}
	gen, id, svc := hp.listGen, hp.series.ID, h.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		eps, err := svc.ListEpisodes(ctx, id)
		cancel()
		a.post(func() {
			if a.hg != h || h.player != hp || hp.listGen != gen {
				return
			}
			hp.listLoading = false
			if err != nil {
				log.Printf("hongguo: episodes of %s: %v", hp.series.ID, err)
				hp.listErr = hg.ClassifyError(err)
				return
			}
			h.setPlayerEpisodes(hp, eps)
			if len(eps) == 0 {
				hp.errInfo = hg.ErrorInfo{}
				if hgWatched(h, id) {
					hp.listErr = hgEpisodesMissing
				}
				return
			}
			idx := 0
			if h.hist != nil && !hp.fromStart {
				if entry, ok := hgMergedProgress(h, id); ok {
					idx = hgResumeEpisodeIndex(eps, entry)
				}
			}
			hp.fromStart = false
			a.hgPlayEpisode(idx)
		})
	}()
}

func (h *hgApp) setPlayerEpisodes(hp *hgPlayer, eps []hg.Episode) {
	hp.listLoading, hp.listLoaded = false, true
	hp.listErr = hg.ErrorInfo{}
	hp.episodes = eps
	h.seenTrackUpdate(hp.series.ID, len(eps))
	if len(eps) > 0 {
		if hp.series.EpisodeCount == 0 {
			hp.series.EpisodeCount = len(eps)
		}
		if hp.series.IsUpcoming() || hp.series.ReleaseStatus == hg.ReleaseUnknown {
			hp.series.ReleaseStatus = hg.ReleaseReleased
		}
	} else if hp.series.ReleaseStatus == hg.ReleaseUnknown && !hgWatched(h, hp.series.ID) {
		hp.series.ReleaseStatus = hg.ReleaseUpcoming
	}
	if top := h.top(); top != nil && top.kind == hgPagePlayer {
		top.episodes = eps
		top.series = hp.series
	}
}

// hgPlayEpisode checkpoints the outgoing episode, releases its media player,
// and resolves + starts playback of episodes[idx] (reusing a fresh 75% prefetch
// cache entry when available).
func (a *app) hgPlayEpisode(idx int) {
	h := a.hg
	if h == nil || h.player == nil {
		return
	}
	hp := h.player
	if idx < 0 || idx >= len(hp.episodes) {
		return
	}

	hp.reservation = nil
	var delayLoading time.Duration
	if hp.hadEpisode {
		delayLoading = hgLoadingOverlayDelay
	}
	hp.hadEpisode = true

	// Checkpoint the outgoing episode before switching away.
	if hp.pl.vp != nil && !hp.finished {
		a.hgCheckpoint(true)
	}
	// On same-series seamless transitions (no vertical cover slide active), keep
	// the outgoing player paused on its last frame until the next episode opens,
	// avoiding cover flash and vertical bounce (#502).
	if a.slide == nil && hp.pl.vp != nil {
		if hp.cancel != nil {
			hp.cancel()
			hp.cancel = nil
		}
		hp.pauseMedia()
		hp.releaseHold()
		hp.holdPl = hp.pl
		hp.pl = players{}
		hp.loading = false
		hp.loadGen++
		hp.seeking = false
		hp.endStallSince = time.Time{}
		hp.seamlessSwitch = true
	} else {
		hp.releasePlayer()
	}
	hp.loadingDelay = delayLoading
	hp.loadingSince = time.Time{}

	hp.epIdx = idx
	hp.epGroup = idx / hgEpisodeGroupSize
	if top := h.top(); top != nil && top.kind == hgPagePlayer {
		top.epIdx = idx
	}

	ep := hp.episodes[idx]
	progress, watched := hgMergedProgress(h, hp.series.ID)
	resume := progress.ResumePosition(ep)
	// An episode before the one 继续播放 opens is one the user went back to:
	// the one way the series' synced progress goes back (#1026).
	if watched && h.hist != nil && ep.Index > 0 && ep.Index < progress.EpisodeIndex && idx != hgResumeEpisodeIndex(hp.episodes, progress) {
		_ = h.hist.Rewind(hp.series, ep, resume)
	}

	hp.pb = hg.Playback{}
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	hp.finished = false
	hp.paused = false
	hp.dragging = false
	hp.resume = resume
	hp.lastAt = resume
	hp.savedAt = time.Time{}

	// Consume matching non-expired prefetch entry (from detail page or 75% next-episode pre-resolve).
	var cachedPB *hg.Playback
	var warm *media.WarmVideo
	var warmURL string
	var start hgPlaybackStart
	if hp.prefetchEpID == ep.ID {
		start.pending = hp.prefetchCh
		if hp.prefetchPB != nil && !hg.IsExpired(*hp.prefetchPB, time.Now()) {
			cp := *hp.prefetchPB
			cachedPB = &cp
			warm = hp.prefetchWarm
			warmURL = hp.prefetchURL
			hp.prefetchWarm = nil
		}
	}
	hp.closePrefetch()

	hp.clearDanmaku()
	hp.dmGen++
	hp.epComments = newHGCommentFeed(hp.series.ID, ep.ID)
	if hp.seriesComments == nil || hp.seriesComments.seriesID != hp.series.ID {
		hp.seriesComments = newHGCommentFeed(hp.series.ID, "")
	}
	a.ensureEmojis()

	a.hgLoadEpisodeStream(hp, ep, cachedPB, warm, warmURL, resume, start)
	a.syncFollowAway()
	a.hgLoadCommentFeed(hp.epComments, false)
	if hp.drawerOpen && hp.drawerTab == hgDrawerTabComments && hp.commentTab == hgCommentTabSeries {
		a.hgEnsureActiveComments(hp)
	}
	if !a.dmHidden(modeHongguo) || (hp.drawerOpen && hp.drawerTab == hgDrawerTabDanmaku) {
		a.hgLoadDanmaku(hp, ep, 0, "")
	}
}

func (a *app) hgRetryPlayback() {
	h := a.hg
	if h == nil || h.player == nil {
		return
	}
	hp := h.player
	if hp.listErr.Kind != hg.ErrKindNone || len(hp.episodes) == 0 {
		a.hgFetchPlayerEpisodes(hp)
		return
	}
	ep, ok := hp.currentEpisode()
	if !ok {
		return
	}
	pos := hp.resume
	if hp.pl.vp != nil {
		pos = hp.currentPos()
	}
	hp.releasePlayer()
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	hp.finished = false
	a.hgLoadEpisodeStream(hp, ep, nil, nil, "", pos, hgPlaybackStart{})
}

func (a *app) hgSetQuality(q string) {
	h := a.hg
	if h == nil || h.player == nil {
		return
	}
	hp := h.player
	if q == "" {
		q = "智能"
	}
	cur := hp.quality
	if cur == "" {
		cur = "智能"
	}
	if q == cur {
		return
	}
	hp.quality = q
	hp.activeQuality = ""
	a.toast = "清晰度：" + q
	ep, ok := hp.currentEpisode()
	if !ok {
		return
	}
	wasOpen := hp.pl.vp != nil
	pos := hp.resume
	if wasOpen {
		pos = hp.currentPos()
		a.hgCheckpoint(true)
	}
	var cachedPB *hg.Playback
	if hp.pb.EpisodeID == ep.ID && len(hp.pb.Streams) > 0 && !hg.IsExpired(hp.pb, time.Now()) {
		cp := hp.pb
		cachedPB = &cp
	}
	hp.releasePlayer()
	if wasOpen {
		hp.loadingDelay = hgLoadingOverlayDelay
	}
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	a.hgLoadEpisodeStream(hp, ep, cachedPB, nil, "", pos, hgPlaybackStart{})
}

func (hp *hgPlayer) clearPreview() {
	if hp.preview != nil {
		hp.preview.cancel()
		hp.preview = nil
	}
}

func (a *app) hgPreviewSeason(hp *hgPlayer, sn hg.Season) {
	h := a.hg
	if sn.IsUpcoming() {
		a.hgOfferReservation(hp, sn)
		return
	}
	if sn.SeriesID == "" || h.svc == nil {
		return
	}
	if p := hp.preview; p != nil && p.season.SeriesID == sn.SeriesID && (p.loading || len(p.episodes) > 0) {
		return
	}
	hp.clearPreview()
	if sn.SeriesID == hp.series.ID {
		return
	}
	hp.picking = false
	ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
	p := &hgSeasonPreview{season: sn, loading: true, cancel: cancel}
	hp.preview = p
	svc := h.svc
	go func() {
		eps, err := svc.ListEpisodes(ctx, sn.SeriesID)
		cancel()
		a.post(func() {
			if a.hg != h || h.player != hp || hp.preview != p {
				return
			}
			p.loading = false
			if err != nil {
				p.err = hg.ClassifyError(err)
				return
			}
			p.episodes = eps
		})
	}()
}

// A drawer selection supplies the exact list and index. Automatic transitions
// and the season shortcut load a new list and start at the first or resumed episode.
func (a *app) hgPlayerSwitchSeason(sn hg.Season, fromStart bool, eps []hg.Episode, idx int) {
	h := a.hg
	if h == nil || h.player == nil || sn.SeriesID == "" || sn.SeriesID == h.player.series.ID {
		return
	}
	if sn.IsUpcoming() {
		a.hgOfferReservation(h.player, sn)
		return
	}
	hp := h.player
	if hp.pl.vp != nil && !hp.finished {
		a.hgCheckpoint(true)
	}
	hp.reservation = nil
	hp.clearPreview()
	hp.releasePlayer()
	h.seenTrackUpdate(sn.SeriesID, sn.EpisodeCount)
	hp.series = hgSeasonSeries(sn, hp.series)
	for i := range hp.seasons {
		hp.seasons[i].Current = hp.seasons[i].SeriesID == sn.SeriesID
	}
	hp.episodes = nil
	hp.hadEpisode = false
	hp.listLoaded = false
	hp.listErr = hg.ErrorInfo{}
	hp.fromStart = fromStart
	hp.epIdx = 0
	hp.epGroup = 0
	hp.pb = hg.Playback{}
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	hp.finished = false
	hp.resume = 0
	hp.lastAt = 0
	hp.closePrefetch()
	hp.clearDanmaku()
	hp.dmGen++
	hp.epComments = nil
	hp.seriesComments = newHGCommentFeed(hp.series.ID, "")
	hp.related = hg.RelatedWorks{}
	hp.relatedLoaded = false
	hp.relatedLoading = false
	hp.relatedGen++
	if top := h.top(); top != nil && top.kind == hgPagePlayer {
		top.title = hgFirstNonEmpty(hp.series.Title, "播放")
		top.seriesID = hp.series.ID
		top.series = hp.series
		top.episodes = nil
		top.epIdx = 0
	}
	if len(eps) > 0 {
		hp.listGen++
		h.setPlayerEpisodes(hp, eps)
		a.hgPlayEpisode(idx)
	} else {
		a.hgFetchPlayerEpisodes(hp)
	}
	a.hgFetchPlayerDetail(hp)
	if hp.drawerOpen && hp.drawerTab == hgDrawerTabInfo {
		a.hgLoadPlayerRelated(hp)
	}
}

// hgLeavePlayerPage stops the drama on top and takes its page away for one
// opened in its place. 刷剧's goes with the stack, so that Back from what
// opens comes back to 刷剧 on the same drama (hgPop).
func (a *app) hgLeavePlayerPage() {
	if hp := a.hg.player; hp != nil && hp.feed {
		a.hgStopPlayer()
		a.hg.discardStack()
		return
	}
	a.hgPop()
}

// hgPlayerSwitchSeries jumps directly from the player drawer's 简介 tab to
// another adaptation or related work without backing out (#423). Upcoming
// adaptations open their detail page so the user can view or reserve them.
func (a *app) hgPlayerSwitchSeries(target hg.Series) {
	h := a.hg
	if h == nil || h.player == nil || target.ID == "" || target.ID == h.player.series.ID {
		return
	}
	if target.IsUpcoming() {
		a.hgLeavePlayerPage()
		a.hgOpenDetail(target)
		return
	}
	hp := h.player
	if hp.pl.vp != nil && !hp.finished {
		a.hgCheckpoint(true)
	}
	hp.reservation = nil
	hp.clearPreview()
	hp.releasePlayer()
	hp.series = target
	h.seenTrackUpdate(target.ID, target.EpisodeCount)
	if hp.feed && h.feedIdx >= 0 && h.feedIdx < len(h.feed) {
		h.feed[h.feedIdx] = target
		if h.feedSeen != nil {
			h.feedSeen[target.ID] = true
		}
	}
	hp.seasons = nil
	hp.episodes = nil
	hp.hadEpisode = false
	hp.listLoaded = false
	hp.listErr = hg.ErrorInfo{}
	hp.fromStart = false
	hp.epIdx = 0
	hp.epGroup = 0
	hp.pb = hg.Playback{}
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	hp.finished = false
	hp.resume = 0
	hp.lastAt = 0
	hp.closePrefetch()
	hp.clearDanmaku()
	hp.dmGen++
	hp.epComments = nil
	hp.seriesComments = newHGCommentFeed(hp.series.ID, "")
	hp.related = hg.RelatedWorks{}
	hp.relatedLoaded = false
	hp.relatedLoading = false
	hp.relatedGen++
	if cached := h.detailCache[target.ID]; cached != nil && cached.relatedLoaded && time.Since(cached.savedAt) < hgDetailCacheTTL {
		hp.related = cached.related.Clone()
		hp.relatedLoaded = true
	}
	if top := h.top(); top != nil && top.kind == hgPagePlayer {
		top.title = hgFirstNonEmpty(hp.series.Title, "播放")
		top.seriesID = hp.series.ID
		top.series = hp.series
		top.episodes = nil
		top.epIdx = 0
	}
	a.hgFetchPlayerSeasons(hp)
	a.hgFetchPlayerEpisodes(hp)
	a.hgFetchPlayerDetail(hp)
	if hp.drawerOpen && hp.drawerTab == hgDrawerTabInfo && !hp.relatedLoaded {
		a.hgLoadPlayerRelated(hp)
	}
}

// hgNextSeason is the season after the one playing (seriesID) in the
// player's list, which the SDK orders by season number, and its index there;
// false at the last season, or when the one playing is not in the list.
func hgNextSeason(seasons []hg.Season, seriesID string) (hg.Season, int, bool) {
	i := slices.IndexFunc(seasons, func(s hg.Season) bool { return s.SeriesID == seriesID })
	if i < 0 {
		return hg.Season{}, 0, false
	}
	for j := i + 1; j < len(seasons); j++ {
		if s := seasons[j]; s.SeriesID != "" && s.SeriesID != seriesID {
			return s, j, true
		}
	}
	return hg.Season{}, 0, false
}

func (a *app) openHGStreamDefault(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error) {
	return openStreamPlayers(ctx, rawURL, opts, native, true)
}

// openStreamPlayers opens rawURL paused: natively where the platform can, a
// VOD (seekable) or a live stream as vod says.
func openStreamPlayers(ctx context.Context, rawURL string, opts media.StreamOptions, native, vod bool) (players, error) {
	var pl players
	var err error
	opts.LoudnessNorm = loudnessNormNow.Load()
	if native {
		pl.live, err = media.OpenNativeWithOptions(ctx, rawURL, opts, vod)
	} else if vod {
		pl.live, err = media.OpenVideoWithOptions(ctx, rawURL, opts)
	} else {
		pl.live, err = media.OpenLiveWithOptions(ctx, rawURL, opts)
	}
	if err != nil {
		return players{}, err
	}
	stream := pl.live
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	newPlayer := newStreamPlayer
	if native {
		newPlayer = newNativePlayer
	}
	vp, err := newPlayer(stream, false)
	stop()
	if err == nil {
		pl.vp = vp
		err = ctx.Err()
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		pl.close()
		return players{}, err
	}
	pl.vp.Pause()
	stream.Pause()
	return pl, nil
}

func (a *app) openHGStreamFromWarm(ctx context.Context, warm *media.WarmVideo, native bool) (players, error) {
	if warm == nil {
		return players{}, errors.New("media: nil warm video")
	}
	live, err := warm.OpenContext(ctx, native)
	if err != nil {
		return players{}, err
	}
	pl := players{live: live}
	stop := context.AfterFunc(ctx, func() { live.Close() })
	newPlayer := newStreamPlayer
	if native {
		newPlayer = newNativePlayer
	}
	vp, err := newPlayer(live, false)
	stop()
	if err == nil {
		pl.vp = vp
		err = ctx.Err()
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		pl.close()
		return players{}, err
	}
	pl.vp.Pause()
	live.Pause()
	return pl, nil
}

func (a *app) hgLoadEpisodeStream(hp *hgPlayer, ep hg.Episode, cachedPB *hg.Playback, warm *media.WarmVideo, warmURL string, resume time.Duration, start hgPlaybackStart) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil {
		warm.Close()
		return
	}
	if hp.cancel != nil {
		hp.cancel()
		hp.cancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	hp.cancel = cancel
	hp.loading = true
	hp.loadingSince = time.Time{}
	hp.loadGen++
	hp.errInfo = hg.ErrorInfo{}

	gen := hp.loadGen
	pauseOnOpen := a.pauseOnOpen()
	svc := h.svc
	quality := hp.quality
	native := a.win != nil && media.NativeAvailable
	readerFirst := a.hgSourceReader
	customOpen := a.openHGStream != nil
	openFn := a.openHGStream
	if openFn == nil {
		openFn = a.openHGStreamDefault
	}

	go func() {
		defer warm.Close()
		var nextRendition int
		var readerRetry *int
		var playedResolution string
		// readerNeeded: Source Reader played an encode Media Engine rejected.
		// engineBack: Media Engine played one Source Reader could not open.
		var readerNeeded, engineBack bool
		openFromPlayback := func(pb hg.Playback, start hgPlaybackStart) (players, error) {
			onlyUnsupported := hg.UnsupportedCodec(pb) != ""
			var key []byte
			if pb.Protected {
				var err error
				key, err = hg.DecodeKeyHex(pb.KeyHex)
				if err != nil {
					return players{}, err
				}
			}
			candidates := hgCandidates(pb, quality, key)
			if start.candidate >= len(candidates) {
				return players{}, errors.New("hg: 没有可用的播放流地址")
			}
			var lastErr error
			for i := start.candidate; i < len(candidates); i++ {
				cand := candidates[i]
				u := cand.url
				// SplitAudio, SplitMP4Audio: Windows plays the sound apart, which
				// keeps its pitch at any speed (#223), encrypted single MP4s
				// too, which most episodes are; a stream it cannot split plays
				// with its sound as before.
				opts := media.StreamOptions{Client: svc.MediaClient(), DASH: cand.dash, SplitAudio: cand.dash != nil, ManualReaderFallback: true}
				if cand.dash == nil {
					opts.DecryptKey = key
					opts.SplitMP4Audio = true
				}
				if err := ctx.Err(); err != nil {
					return players{}, err
				}
				var (
					pl                     players
					err                    error
					readerTried, viaReader bool
				)
				openReader := func() error {
					readerTried = true
					ro := opts
					ro.SourceReader = true
					var readerErr error
					pl, readerErr = openFn(ctx, u, ro, native)
					if viaReader = readerErr == nil; !viaReader {
						log.Printf("hongguo: Source Reader could not open stream %d: %v", i, readerErr)
					}
					return readerErr
				}
				retry := i == start.candidate && start.mediaEngineErr != nil
				if retry {
					err = start.mediaEngineErr
				}
				if readerFirst && err == nil {
					openReader() // on failure, Media Engine may play it after all
				}
				if !viaReader && err == nil {
					attemptCtx := ctx
					var attemptCancel context.CancelFunc
					if i < len(candidates)-1 {
						attemptCtx, attemptCancel = context.WithTimeout(ctx, 12*time.Second)
					}
					if cand.dash == nil && warm != nil && !customOpen && warmURL == u {
						w := warm
						warm = nil
						pl, err = a.openHGStreamFromWarm(attemptCtx, w, native)
						if err != nil {
							w.Close()
						}
					}
					if pl.vp == nil && !hgSourceReaderError(hg.ClassifyError(err).Code) {
						pl, err = openFn(attemptCtx, u, opts, native)
					}
					if attemptCancel != nil {
						attemptCancel()
					}
					engineBack = engineBack || err == nil && readerTried
				}
				if !readerTried && !onlyUnsupported && (retry || hgSourceReaderError(hg.ClassifyError(err).Code)) {
					log.Printf("hongguo: Media Engine rejected stream %d (%v), opening it with Source Reader", i, err)
					readerErr := openReader()
					readerNeeded = readerNeeded || viaReader
					// A stall has no HRESULT. The reader can now tell us why.
					if errors.Is(err, errNoPicture) {
						err = readerErr
					}
				}
				if viaReader || err == nil {
					playedResolution = cand.resolution
					if cand.nextRendition < len(candidates) {
						nextRendition = cand.nextRendition
					}
					if runtime.GOOS == "windows" && !viaReader && !onlyUnsupported {
						readerRetry = new(i)
					}
					return pl, nil
				}
				if onlyUnsupported || hgSourceReaderError(hg.ClassifyError(err).Code) {
					i = cand.nextRendition - 1 // neither decoder plays this encode; its mirrors share it
				}
				lastErr = err
				if ctx.Err() != nil {
					return players{}, ctx.Err()
				}
			}
			return players{}, lastErr
		}

		resolveFresh := func() (hg.Playback, error) {
			rctx, rcancel := context.WithTimeout(ctx, hgRequestTimeout)
			defer rcancel()
			return svc.ResolvePlayback(rctx, ep.ID)
		}

		var (
			pb  hg.Playback
			pl  players
			err error
		)
		if start.pending != nil {
			select {
			case cachedPB = <-start.pending:
			case <-ctx.Done():
				return
			}
		}
		if cachedPB != nil && (start.candidate > 0 || start.mediaEngineErr != nil || !hg.IsExpired(*cachedPB, time.Now())) {
			pb = *cachedPB
		} else {
			pb, err = resolveFresh()
		}
		if err == nil {
			pl, err = openFromPlayback(pb, start)
			// If opening every candidate failed (e.g. cached or signed URL expired),
			// do one fresh ResolvePlayback retry before surfacing the error.
			if err != nil && start.candidate == 0 && start.mediaEngineErr == nil && ctx.Err() == nil &&
				hg.UnsupportedCodec(pb) == "" && !hgSourceReaderError(hg.ClassifyError(err).Code) {
				if freshPB, ferr := resolveFresh(); ferr == nil {
					pb = freshPB
					pl, err = openFromPlayback(pb, start)
				} else {
					err = ferr
				}
			}
		}

		a.post(func() {
			// Media Engine rejects the same HEVC every time on a computer: once
			// Source Reader played what it rejected, skip it and its prewarm.
			if readerNeeded && !a.hgSourceReader {
				a.hgSourceReader = true
				log.Printf("hongguo: Media Engine rejects HEVC here; episodes open with Source Reader from now on")
			} else if engineBack && a.hgSourceReader {
				a.hgSourceReader = false
				log.Printf("hongguo: Media Engine played what Source Reader could not; episodes try Media Engine first again")
			}
			if a.hg != h || h.player != hp || hp.loadGen != gen || ctx.Err() != nil {
				pl.close()
				cancel()
				return
			}
			hp.loading = false
			hp.loadingDelay = 0
			hp.loadingSince = time.Time{}
			hp.cancel = nil
			cancel()
			hp.pb, hp.nextRendition, hp.readerRetry = pb, nextRendition, readerRetry
			if err != nil {
				hp.activeQuality = ""
				hp.releaseHold()
				hp.seamlessSwitch = false
				pl.close()
				log.Printf("hongguo: play %s: %v", hp.series.ID, err)
				hp.errInfo = hgClassifyPlaybackError(pb, err)
				return
			}
			hp.activeQuality = playedResolution
			hp.releaseHold()
			hp.pl = pl
			if videoPictureReady(pl.vp) {
				hp.seamlessSwitch = false
			}
			hp.errInfo = hg.ErrorInfo{}
			hp.finished = false

			startPos := resume
			if hg.PlayedThrough(startPos, hp.duration()) {
				startPos = 0
			}
			hp.applySpeed(a.rateOf(modeHongguo))
			if startPos > 0 {
				hp.seekMedia(startPos)
			} else {
				hp.lastAt = 0
				hp.resume = 0
			}
			volumeNow.Store(a.loudness())
			hp.paused = pauseOnOpen()
			if hp.paused {
				hp.pauseMedia()
			} else {
				hp.playMedia(a.sound(modeHongguo))
			}
			a.syncFollowAway()
			hp.openedUnchanged = false
			if h.hist != nil && hp.series.ID != "" {
				dur := hp.duration()
				if dur > 0 && ep.Duration <= 0 {
					ep.Duration = dur
				}
				local, hasLocal := h.hist.Get(hp.series.ID)
				if hasLocal && !local.Finished && hgSameLocalEpisode(local, ep) && (startPos-local.Position).Abs() < time.Second {
					hp.openedUnchanged = true
					hp.openedEpID = ep.ID
					hp.openedEpIdx = ep.Index
					hp.openedPos = startPos
					hp.savedAt = time.Now()
				} else {
					_ = h.hist.RecordProgressAsync(hp.series, ep, startPos)
					h.trackRev++
					hp.savedAt = time.Now()
					a.hgRecordWatch(hp.series, ep, startPos, dur)
				}
			}
		})
	}()
}

// hgEnsurePlayerResumed reopens the active Hongguo episode when returning to
// modeHongguo after a suspend that kept hgPagePlayer on the navigation stack.
func (a *app) hgEnsurePlayerResumed() {
	h := a.hg
	if h == nil || h.player == nil {
		return
	}
	hp := h.player
	if hp.pl.vp != nil || hp.loading || hp.listLoading || hp.errInfo.Kind != hg.ErrKindNone || hp.finished {
		return
	}
	ep, ok := hp.currentEpisode()
	if !ok {
		if len(hp.episodes) == 0 && hp.series.ID != "" && !hp.listLoaded && hp.listErr.Kind == hg.ErrKindNone && !hp.series.IsUpcoming() {
			a.hgFetchPlayerEpisodes(hp)
		}
		return
	}
	resume := hp.resume
	if resume <= 0 {
		resume = h.savedPosition(hp.series.ID, ep)
	}
	a.hgLoadEpisodeStream(hp, ep, nil, nil, "", resume, hgPlaybackStart{})
	if !a.dmHidden(modeHongguo) && !hp.dmLoaded && !hp.dmLoading {
		a.hgLoadDanmaku(hp, ep, 0, "")
	}
}

func hgSameLocalEpisode(local hg.WatchEntry, ep hg.Episode) bool {
	if local.EpisodeIndex <= 0 && local.EpisodeID == "" {
		return false
	}
	if local.EpisodeID != "" && ep.ID != "" {
		return local.EpisodeID == ep.ID
	}
	return local.EpisodeIndex > 0 && local.EpisodeIndex == ep.Index
}

// hgCheckpoint saves the current episode playback position to HistoryStore.
func (a *app) hgCheckpoint(force bool) {
	h := a.hg
	if h == nil || h.player == nil || h.hist == nil {
		return
	}
	hp := h.player
	if hp.pl.vp == nil || hp.finished || hp.series.ID == "" {
		return
	}
	ep, ok := hp.currentEpisode()
	if !ok {
		return
	}
	now := time.Now()
	if !force && !hp.savedAt.IsZero() && now.Sub(hp.savedAt) < hgCheckpointInterval {
		return
	}
	pos := hp.currentPos()
	if hp.openedUnchanged && hp.openedEpID == ep.ID && hp.openedEpIdx == ep.Index && (pos-hp.openedPos).Abs() < time.Second {
		return
	}
	hp.openedUnchanged = false
	dur := hp.duration()
	if dur > 0 && ep.Duration <= 0 {
		ep.Duration = dur
	}
	hp.resume = pos
	hp.savedAt = now
	_ = h.hist.RecordProgressAsync(hp.series, ep, pos)
	h.trackRev++
	a.hgRecordWatch(hp.series, ep, pos, dur)
	a.hgSyncProgress(hp.series, ep, pos, dur, force)
}

// hgStopPlayer checkpoints progress, releases active media, clears hp, and exits theater.
// hgStopPlayer closes the episode player as one leaves it: out of 网页全屏
// and 全屏 too.
func (a *app) hgStopPlayer() {
	a.hgReleasePlayer()
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
	}
}

// hgReleasePlayer lets the episode player go, leaving 网页全屏 and 全屏 as
// they are, for another drama opened in its place (#62).
func (a *app) hgReleasePlayer() {
	if a.hg != nil && a.hg.player != nil {
		hp := a.hg.player
		a.hgCheckpoint(true)
		a.hgFlushDeferredUploads(a.hg, a.hg.auth.gen)
		hp.clearPreview()
		hp.releasePlayer()
		hp.listGen++
		hp.closePrefetch()
		hp.dmGen++
		a.hg.player = nil
	}
	a.clearDanmakuCanvases()
	a.dropPicture(modeHongguo)
}

func (a *app) hgTogglePlay() {
	if a.hg == nil || a.hg.player == nil {
		return
	}
	hp := a.hg.player
	if hp.pl.vp == nil {
		return
	}
	if hp.finished {
		// Replay current episode from start when user clicks play after ending.
		hp.finished = false
		a.hgSeek(hp, 0)
		hp.paused = false
		hp.playMedia(a.sound(modeHongguo))
		a.syncFollowAway()
		return
	}
	hp.paused = !hp.paused
	hp.endStallSince = time.Time{}
	if hp.paused {
		hp.pauseMedia()
		a.hgCheckpoint(true)
	} else {
		volumeNow.Store(a.loudness())
		hp.playMedia(a.sound(modeHongguo))
	}
	a.syncFollowAway()
}

// hgPlayEpisodeSeamless cuts directly to episodes[idx] in the same series
// without a vertical slide animation (#502).
func (a *app) hgPlayEpisodeSeamless(idx int) {
	if a.hg == nil || a.hg.player == nil {
		return
	}
	hp := a.hg.player
	if idx < 0 || idx >= len(hp.episodes) {
		return
	}
	a.slide = nil
	hp.lastNav = time.Time{}
	a.hgPlayEpisode(idx)
}

func (a *app) hgStepEpisode(delta int) {
	if a.hg == nil || a.hg.player == nil || delta == 0 {
		return
	}
	hp := a.hg.player
	now := time.Now()
	if now.Sub(hp.lastNav) < 400*time.Millisecond {
		return
	}
	next := hp.epIdx + delta
	if next < 0 || next >= len(hp.episodes) {
		return
	}
	hp.lastNav = now
	a.slides++ // as the feed's step slides
	a.slide = &slide{n: a.slides, from: hp.coverOf(hp.epIdx), to: hp.epKey(next), dir: delta}
	a.hgPlayEpisode(next)
}

// pickingEpisodes reports whether the arrows and Enter pick an episode in
// 选集: from the 选集 key until the drawer closes or shows another tab.
func (hp *hgPlayer) pickingEpisodes() bool {
	return hp.picking && hp.drawerOpen && hp.drawerTab == hgDrawerTabEpisodes && len(hp.episodes) > 0
}

// togglePicker is the 选集 key (#194): the drawer opens on 选集 with the
// episode playing picked, for a remote's arrows; pressed again, it closes.
func (hp *hgPlayer) togglePicker() {
	if hp.pickingEpisodes() {
		hp.drawerOpen, hp.picking = false, false
		return
	}
	hp.showEpisodes()
	hp.picking, hp.pick = true, hp.epIdx
	hp.movePick(0)
}

func (hp *hgPlayer) showEpisodes() {
	hp.clearPreview()
	hp.drawerOpen, hp.drawerInit, hp.drawerTab = true, true, hgDrawerTabEpisodes
}

const (
	hgDrawerPadX   = 14
	hgEpisodeCellW = 50
	hgEpisodeGap   = 8
	// hgPickCols is how many episodes a row of 选集's grid holds beside the
	// video, which ↑ and ↓ move the pick by until the grid is laid out.
	hgPickCols = (hgDrawerWidth - 2*hgDrawerPadX + hgEpisodeGap) / (hgEpisodeCellW + hgEpisodeGap)
)

// movePick moves 选集's pick by d episodes, within the list, showing its
// group of episodes.
func (hp *hgPlayer) movePick(d int) {
	hp.pick = min(len(hp.episodes)-1, max(0, hp.pick+d))
	hp.epGroup = hp.pick / hgEpisodeGroupSize
	hp.pickMoved = true
}

// hgPickerKeys registers 选集's keys while it picks: the arrows move the
// pick, Enter plays it, Escape closes the drawer. Registered before the
// player's own, they take the keys from them meanwhile.
func (a *app) hgPickerKeys(c *ui.Context) {
	hp := a.hg.player
	if !hp.pickingEpisodes() {
		return
	}
	cols := cmp.Or(hp.pickCols, hgPickCols)
	for key, d := range map[ui.Key]int{ui.KeyLeft: -1, ui.KeyRight: 1, ui.KeyUp: -cols, ui.KeyDown: cols} {
		c.OnShortcut(0, key, func() { hp.movePick(d) })
	}
	c.OnShortcut(0, ui.KeyEnter, func() {
		hp.picking = false
		if hp.movePick(0); hp.pick != hp.epIdx {
			a.hgPlayEpisodeSeamless(hp.pick)
		}
	})
	c.OnShortcut(0, ui.KeyEscape, func() { hp.drawerOpen, hp.picking = false, false })
}

// hgNextDrama is 换一部 (#194): 刷剧's next drama, whatever its wheel is set
// to; from a drama opened elsewhere, 刷剧 on a drama it has not shown.
func (a *app) hgNextDrama() {
	h := a.hg
	if h.player.feed {
		a.hgFeedStep(1)
		return
	}
	h.feedIdx = len(h.feed)
	a.hgSelectRoot(hgRootFeed)
}

// hgNextSeason is 选季 (#194): the next season out, after the last the
// first, with the drawer open on 选集 to show it.
func (a *app) hgNextSeason(hp *hgPlayer) {
	cur := slices.IndexFunc(hp.seasons, func(sn hg.Season) bool { return sn.SeriesID == hp.series.ID })
	for n := 1; n < len(hp.seasons); n++ {
		i := (cur + n) % len(hp.seasons)
		if sn := hp.seasons[i]; !sn.IsUpcoming() && sn.SeriesID != hp.series.ID {
			hp.showEpisodes()
			a.hgPlayerSwitchSeason(sn, false, nil, 0)
			a.indicate("选季", a.hgSeasonLabel(sn, i))
			return
		}
	}
	a.indicate(onOff(len(hp.seasons) > 1, "没有别的已上线的季", "这部剧只有一季"), "")
}

// hgToggleComments opens the drawer on the episode's comments, or closes it.
func (a *app) hgToggleComments(hp *hgPlayer) {
	if hp.drawerOpen && hp.drawerTab == hgDrawerTabComments {
		hp.drawerOpen = false
		return
	}
	hp.drawerOpen = true
	hp.drawerTab = hgDrawerTabComments
	a.hgEnsureActiveComments(hp)
}

func (a *app) hgSeek(hp *hgPlayer, target time.Duration) {
	if hp == nil || hp.pl.vp == nil {
		return
	}
	dur := hp.duration()
	if at := hp.currentPos(); a.hg != nil && seekRunsOut(hp.paused, at, target, dur) {
		if !hp.finished {
			a.hgFinish(hp, at, dur)
		}
		return
	}
	if dur > time.Second {
		target = max(0, min(target, dur-time.Second))
	} else {
		target = max(0, target)
	}
	hp.jump(target)
	hp.dm.seek(target)
	a.hgCheckpoint(true)
}

// A switch can claim the model before the UI receives the prefetch callback.
// Publish it once without waiting for a consumer. A failed prefetch closes the
// channel without a model so foreground playback can try again.
func hgResolvePrefetch(svc hg.Service, epID string, pending chan<- *hg.Playback) (hg.Playback, error) {
	defer close(pending)
	ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
	defer cancel()
	pb, err := svc.ResolvePlayback(ctx, epID)
	if err == nil {
		pending <- &pb
	}
	return pb, err
}

func (a *app) hgPrefetchEpisode(hp *hgPlayer, ep hg.Episode) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || ep.ID == "" {
		return
	}
	hp.closePrefetch()
	hp.prefetchEpID = ep.ID
	pending := make(chan *hg.Playback, 1)
	hp.prefetchCh = pending
	gen, epID, svc, quality := hp.prefetchGen, ep.ID, h.svc, hp.quality
	prewarm := a.win != nil && a.openHGStream == nil && !a.hgSourceReader
	go func() {
		pb, err := hgResolvePrefetch(svc, epID, pending)
		a.post(func() {
			if a.hg != h || h.player != hp || hp.prefetchGen != gen {
				return
			}
			hp.prefetchCh = nil
			if err == nil {
				hp.prefetchPB = &pb
				if prewarm {
					hp.prefetchURL, hp.prefetchWarm = hgStartPrewarm(pb, quality, svc.MediaClient())
				}
			}
		})
	}()
}

// hgTick advances playback housekeeping once per frame: seek settling,
// periodic checkpointing, 75% next-episode pre-resolve, danmaku paging,
// and EOF auto-next.
func (a *app) hgTick(hp *hgPlayer, at, dur time.Duration) {
	a.hgTickAt(hp, at, dur, time.Now())
}

func (a *app) hgTickAt(hp *hgPlayer, at, dur time.Duration, now time.Time) {
	h := a.hg
	if h == nil || hp == nil || hp.pl.vp == nil || hp.finished {
		return
	}
	// Media Engine can report a codec failure after opening the URL. Retry
	// that encoding with Source Reader before trying a different rendition.
	if perr := hp.pl.vp.Err(); !hp.loading && perr != nil && !errors.Is(perr, io.EOF) {
		info := hgClassifyPlaybackError(hp.pb, perr)
		var cached *hg.Playback
		var start hgPlaybackStart
		switch {
		case info.UnsupportedCodec != "":
			return
		case hp.readerRetry != nil && (hgSourceReaderError(info.Code) || hgStalledBeforePicture(hp.pl.vp, perr)):
			pb := hp.pb
			cached = &pb
			start = hgPlaybackStart{candidate: *hp.readerRetry, mediaEngineErr: perr}
			hp.readerRetry = nil
		case info.Code == 0xc00d36b4 && hp.nextRendition > 0: // MF_E_INVALIDMEDIATYPE
			pb := hp.pb
			cached, start.candidate = &pb, hp.nextRendition
			hp.nextRendition = 0
		case !hp.autoRetried && info.Kind == hg.ErrKindNetwork:
			hp.autoRetried = true
		default:
			return
		}
		gen, pos := hp.loadGen, hp.resume
		if cur := hp.currentPos(); cur > 0 {
			pos = cur
		}
		a.post(func() {
			if a.hg != h || h.player != hp || hp.loadGen != gen || hp.loading {
				return
			}
			ep, ok := hp.currentEpisode()
			if !ok {
				return
			}
			hp.releasePlayer()
			hp.loadingDelay = hgLoadingOverlayDelay
			hp.errInfo = hg.ErrorInfo{}
			hp.finished = false
			a.hgLoadEpisodeStream(hp, ep, cached, nil, "", pos, start)
		})
		return
	}
	if hp.seeking {
		hp.endStallSince = time.Time{}
		if hp.isSeeking() {
			return
		}
		hp.seeking = false
		hp.lastAt = at
		return
	}
	if hp.paused {
		hp.endStallSince = time.Time{}
		return
	}

	// EOF / episode completion detection.
	if hp.endedAt(at, dur, now) {
		a.hgFinish(hp, at, dur)
		return
	}

	hp.lastAt = at
	hp.resume = at

	// Periodic progress checkpointing every 2s.
	a.hgCheckpoint(false)

	// 75% pre-resolve for the next episode (at most once per next episode).
	if dur > 0 && at >= dur*3/4 && hp.epIdx+1 < len(hp.episodes) {
		nextEp := hp.episodes[hp.epIdx+1]
		if nextEp.ID != "" && hp.prefetchCh == nil && hp.prefetchEpID != nextEp.ID {
			a.hgPrefetchEpisode(hp, nextEp)
		}
	}

	// Load more danmaku if paginated and playhead nears the end of loaded bullets.
	if !a.dmHidden(modeHongguo) && !hp.dmLoading {
		if ep, ok := hp.currentEpisode(); ok {
			if !hp.dmLoaded {
				a.hgLoadDanmaku(hp, ep, at.Milliseconds(), "")
			} else if hp.dmHasMore && hp.dmErr == "" && len(hp.danmaku) > 0 {
				maxAt := hp.danmaku[len(hp.danmaku)-1].At
				if at+15*time.Second >= maxAt {
					a.hgLoadDanmaku(hp, ep, at.Milliseconds(), hp.dmCursor)
				}
			}
		}
	}
}

// hgFinish ends the episode playing, at at of dur: the next one plays, or the
// series ends. Playback reaching the end calls it, and so does a seek that
// runs into the end (#739).
func (a *app) hgFinish(hp *hgPlayer, at, dur time.Duration) {
	h := a.hg
	hp.finished = true
	hp.endStallSince = time.Time{}
	if ep, ok := hp.currentEpisode(); ok && h.hist != nil && hp.series.ID != "" {
		if hp.epIdx+1 < len(hp.episodes) {
			h.hist.FinishEpisodeAsync(hp.series.ID, ep)
		} else {
			h.hist.FinishSeriesAsync(hp.series.ID, ep)
		}
		h.trackRev++
	}
	if hp.epIdx+1 < len(hp.episodes) {
		nextIdx := hp.epIdx + 1
		a.post(func() {
			if a.hg == h && h.player == hp && hp.epIdx+1 == nextIdx {
				a.hgPlayEpisodeSeamless(nextIdx)
				if hp.seamlessSwitch {
					hp.loadingDelay = hgSeamlessLoadingOverlayDelay
				}
			}
		})
	} else {
		if ep, ok := hp.currentEpisode(); ok && hp.series.ID != "" {
			donePos := dur
			if donePos <= 0 {
				donePos = at
			}
			if donePos > 0 {
				a.hgRecordWatch(hp.series, ep, donePos, dur)
				// The account's record of the series ends where the last
				// episode does, so other devices read it as 已看完 (#343).
				a.hgSyncProgress(hp.series, ep, donePos, dur, true)
			}
		}
		next, n, ok := hgNextSeason(hp.seasons, hp.series.ID)
		if ok && !hp.feed && !next.IsUpcoming() && !a.hgNextSeasonOff {
			label := hgSeasonBaseLabel(next, n)
			id := hp.series.ID
			a.post(func() {
				if a.hg == h && h.player == hp && hp.series.ID == id {
					a.hgPlayerSwitchSeason(next, true, nil, 0)
					a.toast = "已自动连播下一季：" + label
				}
			})
			return
		}
		hp.paused = true
		hp.pauseMedia()
		if ok && !hp.feed && next.IsUpcoming() && h.player == hp && a.hgPlaying() && !a.hgModalOpen() {
			a.hgOfferReservation(hp, next)
			return
		}
		a.toast = "全剧播放完毕"
	}
}

func (a *app) hgLoadDanmaku(hp *hgPlayer, ep hg.Episode, startMs int64, cursor string) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || hp.dmLoading || ep.ID == "" {
		return
	}
	hp.dmLoading = true
	hp.dmErr = ""
	gen, seriesID, epID, svc := hp.dmGen, hp.series.ID, ep.ID, h.svc
	empty := len(hp.danmaku) == 0
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		defer cancel()
		// Pages are time windows. Skip empty windows even when playback is
		// paused or screen danmaku is off, sharing one deadline for the batch.
		var page hg.DanmakuPage
		var err error
		total := 0
		for n := 1; ; n++ {
			page, err = svc.ListDanmaku(ctx, seriesID, epID, startMs, cursor)
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			if err != nil {
				break
			}
			total = max(total, page.Total)
			page.HasMore = page.HasMore && page.Cursor != "" && page.Cursor != cursor
			if !empty || !page.HasMore || n >= maxEmptySkipBatches || slices.ContainsFunc(page.Items, func(d hg.Danmaku) bool {
				return strings.TrimSpace(d.Text) != ""
			}) {
				break
			}
			startMs, cursor = 0, page.Cursor
		}
		a.post(func() {
			if a.hg != h || h.player != hp || hp.dmGen != gen {
				return
			}
			hp.dmLoading = false
			hp.dmLoaded = true
			hp.dmTotal = max(hp.dmTotal, total)
			if err != nil {
				hp.dmCursor = cursor
				info := hg.ClassifyError(err)
				switch {
				case errors.Is(err, context.DeadlineExceeded):
					hp.dmErr = "请求超时"
				case info.Kind == hg.ErrKindOther:
					hp.dmErr = "弹幕加载失败，请重试"
				default:
					hp.dmErr = info.Message
				}
				return
			}
			if len(page.Items) > 0 {
				// By id: the one the user sent is in the list as it was sent,
				// without the likes and time the service lists it with.
				key := func(d hg.Danmaku) any {
					if d.ID != "" {
						return d.ID
					}
					return d
				}
				existing := make(map[any]struct{}, len(hp.danmaku))
				for _, d := range hp.danmaku {
					existing[key(d)] = struct{}{}
				}
				for _, d := range page.Items {
					if strings.TrimSpace(d.Text) == "" {
						continue
					}
					if _, dup := existing[key(d)]; dup {
						continue
					}
					existing[key(d)] = struct{}{}
					hp.danmaku = append(hp.danmaku, d)
				}
				sort.SliceStable(hp.danmaku, func(i, j int) bool {
					return hp.danmaku[i].At < hp.danmaku[j].At
				})
			}
			hp.dmHasMore = page.HasMore
			hp.dmCursor = page.Cursor
		})
	}()
}

// hgSendDanmaku posts what is written in the bar as a 弹幕 of the episode
// playing, where it plays (#120): it flies at once, and goes back off it,
// its text back in the bar, if 红果 refused it. It needs the 红果 account.
func (a *app) hgSendDanmaku(hp *hgPlayer) {
	h := a.hg
	text := strings.TrimSpace(hp.dmDraft)
	ep, ok := hp.currentEpisode()
	if h == nil || text == "" || hp.dmSending || !ok {
		return
	}
	if h.auth.api == nil || !h.auth.signedIn {
		a.toast = "登录红果账号后才能发弹幕"
		a.hgOpenLogin()
		return
	}
	if n := len([]rune(text)); n > hg.MaxDanmakuRunes {
		a.toast = fmt.Sprintf("弹幕最多 %d 个字，现在 %d 个", hg.MaxDanmakuRunes, n)
		return
	}
	at := hp.at()
	d := hg.Danmaku{At: at + 300*time.Millisecond, Text: text}
	hp.danmaku = slices.Insert(hp.danmaku, sort.Search(len(hp.danmaku), func(i int) bool { return hp.danmaku[i].At > d.At }), d)
	hp.dm.own = dy.Danmaku{At: d.At, Text: d.Text}
	hp.dmDraft, hp.dmSending = "", true
	a.setDanmakuHidden(modeHongguo, false)
	api, gen, seriesID := h.auth.api, hp.dmGen, hp.series.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		posted, err := api.SendDanmaku(ctx, seriesID, ep.ID, at, text)
		cancel()
		a.post(func() {
			if a.hg != h || h.player != hp {
				return
			}
			hp.dmSending = false
			j := -1
			if hp.dmGen == gen { // still the episode it was sent on
				j = slices.Index(hp.danmaku, d)
			}
			if err != nil {
				if j >= 0 {
					hp.danmaku = slices.Delete(hp.danmaku, j, j+1)
				}
				if hp.dmDraft == "" {
					hp.dmDraft = text
				}
				a.toast = "弹幕没发出去：" + err.Error()
				return
			}
			if j >= 0 {
				hp.danmaku[j].ID = posted.ID
			}
			a.toast = "弹幕已发送"
		})
	}()
}

// hgPlayerView renders the Hongguo native playback stage beside a collapsible
// episode drawer (and supports full-window theater mode).
func (a *app) hgPlayerView(c *ui.Context, h *hgApp, p *hgPage) {
	hp := h.player
	if hp == nil {
		// Recover cleanly if a page stack entry exists without an active player controller.
		hp = &hgPlayer{
			series:   p.series,
			episodes: slices.Clone(p.episodes),
			epIdx:    p.epIdx,
			epGroup:  p.epIdx / hgEpisodeGroupSize,
			quality:  a.quality,
		}
		h.player = hp
	}
	if !hp.drawerInit {
		winW, _ := a.roomSize(c)
		hp.drawerOpen = hp.drawerFull.start(a.theater, winW >= hgDrawerDefaultMinW)
		hp.drawerInit = true
	}
	hp.drawerFull.follow(a.theater, &hp.drawerOpen)
	if !hp.drawerOpen || hp.drawerTab != hgDrawerTabEpisodes {
		hp.clearPreview()
	}

	if a.commentsBelow && hp.drawerOpen { // 互动面板位置 下方: the panel under the video (#325)
		stage, panel := func() { a.hgStage(c, h, hp) }, func() { a.hgEpisodeDrawer(c, h, hp) }
		if a.theater {
			a.theaterBelow(c, "hg-theater-below", stage, panel)
			return
		}
		ui.Column(c.Key("hg-player-below")).Grow(1).MinHeight(0).Padding(0, 16, 16, 0).Children(func() {
			a.belowSplit(c, "hg-below", 240, stage, panel)
		})
		return
	}
	row := ui.Row(c.Key("hg-player-row")).Grow(1).AlignItems(ui.Stretch)
	if !a.theater {
		row.Padding(0, 16, 16, 0).Gap(16)
	}
	row.Children(func() {
		a.hgStage(c, h, hp)
		if hp.drawerOpen {
			if a.theater {
				a.theaterSide(c, "hg-theater-drawer", hgDrawerWidth, func() { a.hgEpisodeDrawer(c, h, hp) })
			} else {
				a.hgEpisodeDrawer(c, h, hp)
			}
		}
	})
}

func (a *app) hgStage(c *ui.Context, h *hgApp, hp *hgPlayer) {
	radius := onOff(a.theater, float32(0), 12)
	box := ui.Box(c.Key("hg-stage")).Grow(1).Radius(radius).Clip().Background(ui.RGB(0, 0, 0))
	a.coverMenu(box, h.img, hp.coverOf(hp.epIdx), platformHongguo, hp.series.Title, hp.series.ID)
	if nativePlayer(hp.displayVP()) && !a.pipOn {
		box.Background(ui.Color{})
	}

	box.Children(func() {
		picture := ui.Box(c.Key("hg-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0)
		if !a.pipOn {
			input := a.videoInput(a.hgTogglePlay)
			picture.HandleInput(func(ev ui.InputEvent) bool {
				// Only the picture owns wheel navigation. The drawer and the
				// danmaku field have their own input targets outside it.
				if a.windowWheel(ev) {
					return true
				}
				if ev.Kind != ui.InputScroll || a.hgWheelVolume != (ev.Mods&ui.Alt != 0) {
					return input(ev)
				}
				if ev.Momentum || ev.DY == 0 {
					return false
				}
				if ev.Precise {
					same := ev.Time.Sub(hp.swipeAt) < 200*time.Millisecond
					hp.swipeAt = ev.Time
					if same {
						return true
					}
				}
				a.hgSwipe(onOff(ev.DY > 0, 1, -1))
				return true
			})
		}

		bounds := box.Bounds()
		now := c.Now()
		px, py, over := box.PointerPosition()
		overBar := over && bounds.H > 0 && py >= bounds.H-72
		overOverlay := over && !a.clear && hp.hud.overlayHovered
		pinned := hp.paused || hp.dragging ||
			(len(hp.episodes) == 0 && (hp.series.IsUpcoming() || hp.listLoaded)) ||
			hp.errInfo.Kind != hg.ErrKindNone || hp.listErr.Kind != hg.ErrKindNone ||
			hp.qualityOpen || hp.speedOpen || hp.volumeOpen || hp.subtitleOpen || hp.dmSettingsOpen || overBar || overOverlay
		epKey := hp.epKey(hp.epIdx)
		wantControls, hideIn := hp.hud.want(now, px, py, over, pinned)
		a.clearStage = true
		if hideIn > 0 {
			c.After(hideIn)
		}
		targetAlpha := onOff(wantControls, float32(1), float32(0))
		alpha := box.AnimateTo("hg-controls-alpha", targetAlpha, ui.Animation{Duration: 200 * time.Millisecond})
		if !wantControls {
			box.Cursor(ui.CursorNone)
			picture.Cursor(ui.CursorNone)
		}

		picture.Children(func() {
			displayVP := hp.displayVP()
			if displayVP != nil && a.pipOn { // playing in 小窗 (#150): a player shows in one place at a time
				a.inPip(c, h.img.get(hp.coverOf(hp.epIdx)))
				return
			}
			if displayVP != nil {
				a.mainVideo.video(c, displayVP, false, ui.Element{}, radius).Fill().Fit(ui.Contain)
			}
			if videoPictureReady(hp.pl.vp) {
				hp.seamlessSwitch = false
			}
			if !videoPictureReady(displayVP) && !hp.seamlessSwitch {
				a.hgPlaybackCover(c, h, hp.coverOf(hp.epIdx))
			}
			a.slideIn(c, epKey, hp.coverOf(hp.epIdx), h.img, bounds.H)
			if hp.paused && hp.pl.vp != nil && hp.errInfo.Kind == hg.ErrKindNone {
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
					ui.Icon(c, iconPlay).Size(60, 60).TextColor(white).Opacity(0.85)
				})
			}
		})

		at := hp.at()
		dur := hp.duration()
		a.hgTickAt(hp, at, dur, now)

		if !a.pipOn && !a.dmHidden(modeHongguo) { // 小窗 flies them meanwhile; 清屏 leaves danmaku to 弹 (#405)
			a.danmakuLayer(c, "hg-danmaku-layer", !hp.paused, func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
				if overBar || hp.hud.overlayHovered || !wantControls { // the bar and the controls over the comments take the pointer; a hidden cursor holds none (#889)
					pt = dmPointer{}
				}
				return a.hgFly(hp, w, h, late, pt)
			})
		}
		if hp.pl.vp != nil && !hp.paused {
			wake := 500 * time.Millisecond
			if dur > 0 && at >= dur-2*time.Second {
				wake = 100 * time.Millisecond
			}
			c.After(wake)
		}

		a.hgStageStatusOverlay(c, hp)
		a.stageIndicator(c)
		a.drawStageClock(c, a.fullScreen(), alpha)
		subBottom := onOff(wantControls, float32(76), 28)
		a.syncAndDrawAISubtitle(c, "hg", hp.aiSubSource(), at, hp.paused, false, subBottom, bounds.H)

		// 网页全屏 draws no top bar: the stage's top edge moves the window.
		if a.theater && !a.fullScreen() {
			ui.Box(c.Key("hg-theater-drag")).Absolute().Top(0).Left(0).Right(0).Height(theaterDragH).DragWindow()
		}
		overlayHovered := false
		if !a.clear {
			overlayHovered = a.hgStageTopOverlay(c, h, hp, alpha, wantControls)
		}
		hp.hud.overlayHovered = overlayHovered
		if overOverlay && !overlayHovered {
			c.After(controlsHideAfter)
		}

		a.hgControls(c, hp, at, dur, bounds.W, alpha, wantControls)
		if !a.clear && hp.pl.vp != nil {
			a.miniProgress(c, "hg-mini-progress", hp.at, dur, !hp.paused, alpha, pal.accent)
		}
		a.boostBadge(c)
	})
}

func (a *app) hgPlaybackCover(c *ui.Context, h *hgApp, url string) {
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGB(0, 0, 0)).PassThrough().Children(func() {
		if h != nil && h.img != nil && url != "" {
			if bmp := h.img.get(url); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain).PassThrough()
			}
		}
	})
}

// feedEpisodeText is the episode 刷剧 shows beside the title, or how many there are.
func (hp *hgPlayer) feedEpisodeText() string {
	switch {
	case len(hp.episodes) > 0:
		return fmt.Sprintf("第 %d/%d 集", hp.episodeNumber(hp.epIdx), len(hp.episodes))
	case hp.series.EpisodeCount > 0:
		return fmt.Sprintf("共 %d 集", hp.series.EpisodeCount)
	}
	return ""
}

func (a *app) hgStageTopOverlay(c *ui.Context, h *hgApp, hp *hgPlayer, alpha float32, active bool) bool {
	if alpha <= 0.01 && !active {
		return false
	}
	fav := hgIsFavorited(h, hp.series.ID)
	padL, padR := a.windowButtonsInset(c, 16)
	row := ui.Row(c.Key("hg-stage-top")).Absolute().Top(0).Left(0).Right(0).Padding(14, padR, 28, padL).Gap(10).
		AlignItems(ui.Center).Opacity(alpha).
		Gradient(ui.RGBA(0, 0, 0, 0.56), ui.RGBA(0, 0, 0, 0), 180)
	available := row.Bounds().W - padL - padR
	var season string
	if hp.feed && len(hp.seasons) > 1 {
		for i, sn := range hp.seasons {
			if sn.SeriesID == hp.series.ID || sn.Current {
				season = fmt.Sprintf("第 %d/%d 季", i+1, len(hp.seasons))
				break
			}
		}
	}
	// Reserve room for the season pill and its gap before choosing a single-row layout.
	singleRow := available
	if season != "" {
		singleRow -= onOff(uiEnglish.Load(), float32(140), 100)
	}
	compact := hp.feed && row.Bounds().W > 0 && singleRow < onOff(uiEnglish.Load(), float32(940), 760)
	stacked := season != "" && compact && singleRow < onOff(uiEnglish.Load(), float32(720), 620)
	if compact && !stacked {
		episodeW, _ := c.MeasureText(0, ui.Span{Text: tl(hp.feedEpisodeText()), Size: 12, Weight: 600})
		stacked = episodeW+18+5+hgFeedBarW(c) > available
	}
	if compact {
		row.Gap(5)
	}
	if !active {
		row.PassThrough()
	} else if a.theater && !a.fullScreen() {
		row.DragWindow()
	}
	hovered := false
	info := func() {
		if a.theater {
			back := iconButton(c.Key("hg-theater-back"), iconBack, 18, white, "退出网页全屏")
			if back.Hovered() {
				hovered = true
			}
			if back.Clicked() {
				a.setFullScreen(false)
			}
		}
		ui.Text(c, tl(hgFirstNonEmpty(hp.series.Title, "剧集播放"))).FontSize(15).FontWeight(700).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
		var episode string
		switch {
		case hp.feed:
			episode = hp.feedEpisodeText()
		case len(hp.episodes) > 0:
			episode = fmt.Sprintf("第 %d 集", hp.episodeNumber(hp.epIdx))
		}
		for _, label := range []string{episode, season} {
			if label == "" {
				continue
			}
			ui.Row(c).Height(24).PaddingX(9).Radius(12).Shrink(0).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.16)).Children(func() {
				ui.Text(c, tl(label)).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
			})
		}
		if cover := hp.coverOf(hp.epIdx); cover != "" {
			btn := iconButton(c.Key("hg-cover"), iconImage, 16, white, "下载封面")
			hovered = hovered || btn.Hovered()
			if btn.Clicked() {
				a.downloadCover(cover, platformHongguo, hp.series.Title, hp.series.ID, h.img.fetch)
			}
		}
	}
	actions := func() {
		if hp.feed && a.hgFeedBar(c, compact) {
			hovered = true
		}
		if hp.series.ID != "" {
			favLabel := onOff(fav, "已追剧", "追剧")
			iconOnly := compact && available < onOff(uiEnglish.Load(), float32(580), 480)
			fb := ui.ButtonBase(c.Key("hg-stage-fav")).Height(28).PaddingX(onOff(iconOnly, float32(6), 10)).Gap(5).Radius(14).
				AlignItems(ui.Center).FocusRing(false).Label(tl(favLabel))
			if fb.Hovered() {
				hovered = true
			}
			if fav {
				fb.Background(pal.accent.Alpha(0.28)).Border(1, pal.accent.Alpha(0.65))
			} else {
				fb.Background(onOff(fb.Hovered(), ui.RGBA(255, 255, 255, 0.22), ui.RGBA(255, 255, 255, 0.12)))
			}
			fb.Children(func() {
				ui.Icon(c, onOff(fav, iconHeartFill, iconHeart)).Size(13, 13).TextColor(onOff(fav, pal.accent, white))
				if !iconOnly {
					ui.Text(c, tl(favLabel)).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
				}
			})
			if fb.Clicked() {
				a.hgToggleFavorite(hp.series)
			}
			if !compact || available >= 620 {
				hgFollowCount(c, hp.series.FollowCount, 12, ui.RGBA(255, 255, 255, 0.78))
			}
		}
	}
	if stacked {
		row.Column().AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(5).Children(info)
			ui.Row(c).AlignItems(ui.Center).Gap(5).Children(actions)
		})
	} else {
		row.Children(func() {
			info()
			actions()
		})
	}
	return hovered
}

// hgFollowCount is how many people 追剧 the drama, beside its 追剧 button as
// 红果 shows it by the heart; nothing when unknown (#337).
func hgFollowCount(c *ui.Context, n int64, size float32, col ui.Color) {
	if n > 0 {
		ui.Text(c, tl(biliCount(n))).FontSize(size).FontWeight(600).TextColor(col).SingleLine().Shrink(0)
	}
}

func (a *app) hgStageStatusOverlay(c *ui.Context, hp *hgPlayer) {
	var errInfo hg.ErrorInfo
	var onRetry func()
	switch {
	case hp.listErr.Kind != hg.ErrKindNone:
		errInfo = hp.listErr
		onRetry = func() { a.hgFetchPlayerEpisodes(hp) }
	case hp.errInfo.Kind != hg.ErrKindNone:
		errInfo = hp.errInfo
		onRetry = a.hgRetryPlayback
	case hp.pl.vp != nil && hp.pl.vp.Err() != nil && !errors.Is(hp.pl.vp.Err(), io.EOF):
		hp.pl.logShown("hongguo", hp.series.ID, hp.pl.vp.Err().Error())
		errInfo = hgClassifyPlaybackError(hp.pb, hp.pl.vp.Err())
		onRetry = a.hgRetryPlayback
	}
	if errInfo.Kind != hg.ErrKindNone {
		ui.Column(c.Key("hg-player-err")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(24).Children(func() {
			if errInfo.UnsupportedCodec != "" {
				a.hgUnsupportedCodecBanner(c, errInfo, onRetry)
			} else {
				a.hgErrorBanner(c, "player", errInfo, onRetry)
			}
		})
		return
	}

	if len(hp.episodes) == 0 && (hp.series.IsUpcoming() || (hp.listLoaded && !hp.listLoading)) {
		msg := hgEmptyEpisodesNotice(hp.series, len(hp.seasons) > 1)
		ui.Column(c.Key("hg-player-empty")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(24).Children(func() {
			ui.Column(c).MaxWidth(420).Padding(20, 24).Gap(12).Radius(14).AlignItems(ui.Center).
				Background(ui.RGBA(20, 22, 30, 0.9)).Border(1, ui.RGBA(255, 255, 255, 0.16)).Children(func() {
				ui.Text(c, tl(msg)).FontSize(14).FontWeight(600).TextColor(white).TextAlign(ui.Center)
				if ui.Button(c.Key("hg-empty-back"), tl("返回")).Clicked() {
					a.hgPop()
				}
			})
		})
		return
	}

	if hp.seekWait.spinning(c, hp.pl.vp != nil && !hp.paused && !hp.finished, hp.currentPos()) {
		seekSpinner(c, "hg-seek-wait")
	}
	if hp.showLoadingOverlay(c) {
		msg := "正在解析播放地址…"
		if hp.listLoading {
			msg = "正在加载剧集列表…"
		}
		ui.Column(c.Key("hg-player-loading")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
			ui.Row(c).Padding(10, 16).Radius(10).Background(ui.RGBA(0, 0, 0, 0.62)).PassThrough().Children(func() {
				ui.Text(c, tl(msg)).FontSize(13).TextColor(white).PassThrough()
			})
		})
	}
}

func (hp *hgPlayer) showLoadingOverlay(c *ui.Context) bool {
	if hp.listLoading {
		return true
	}
	if !hp.loading {
		return false
	}
	if hp.loadingDelay <= 0 {
		return true
	}
	now := c.Now()
	if hp.loadingSince.IsZero() {
		hp.loadingSince = now
	}
	if wait := hp.loadingDelay - now.Sub(hp.loadingSince); wait > 0 {
		c.After(wait)
		return false
	}
	return true
}

func (a *app) hgUnsupportedCodecBanner(c *ui.Context, info hg.ErrorInfo, onRetry func()) {
	ui.Column(c.Key("hg-err:unsupported-codec")).MaxWidth(540).Padding(16, 18).Gap(12).Radius(12).
		Background(pal.raised).Border(1, pal.accent.Alpha(0.32)).Children(func() {
		ui.Text(c, tl(info.Message)).FontSize(13).TextColor(pal.text).MaxLines(4)
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key("hg-vvc-ext"), tl("用外部播放器打开")).Disabled(a.ext.handing).Clicked() {
				a.hgHandoff()
			}
			if ui.Button(c.Key("hg-vvc-copy"), tl("复制播放地址")).Disabled(a.ext.handing).Clicked() {
				a.hgCopyStreamURL()
			}
			if ui.Button(c.Key("retry:player"), tl("重试")).Clicked() && onRetry != nil {
				onRetry()
			}
		})
	})
}

// hgCopyStreamURL exposes the current episode through the local loopback proxy
// (handling CENC decryption and headers) and copies the playable URL to the
// clipboard so the user can paste it into any external player (#486).
func (a *app) hgCopyStreamURL() {
	h := a.hg
	if h == nil || h.svc == nil || h.player == nil || a.ext.handing {
		return
	}
	hp := h.player
	var key []byte
	if hp.pb.Protected {
		var err error
		if key, err = hg.DecodeKeyHex(hp.pb.KeyHex); err != nil {
			a.toast = "这一集的密钥读不出来：" + err.Error()
			return
		}
	}
	cands := hgCandidates(hp.pb, hp.quality, key)
	if len(cands) == 0 {
		a.toast = "这一集还没有播放地址，请重试"
		return
	}
	cand := cands[0]
	opts := media.StreamOptions{Client: h.svc.MediaClient(), DASH: cand.dash}
	if cand.dash == nil {
		opts.DecryptKey = key
	}
	expose := a.exposeStream
	if expose == nil {
		expose = media.ExposeProxy
	}
	protected := hp.pb.Protected
	a.ext.handing = true
	a.toast = "正在准备播放地址…"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), extHandoffTimeout)
		u, release, err := expose(ctx, cand.url, opts, true)
		cancel()
		a.post(func() {
			a.ext.handing = false
			if err != nil {
				a.toast = "生成播放地址失败：" + err.Error()
				return
			}
			if err := copyText(u); err != nil {
				release()
				a.toast = "复制播放地址失败：" + err.Error()
				return
			}
			if a.ext.release != nil {
				a.ext.release()
			}
			a.ext.release = release
			if protected {
				a.toast = "已复制本地解密播放地址，可粘贴到 mpv / PotPlayer / VLC 播放"
			} else {
				a.toast = "已复制播放地址，可粘贴到 mpv / PotPlayer / VLC 播放"
			}
		})
	}()
}

func (a *app) hgControls(c *ui.Context, hp *hgPlayer, at, dur time.Duration, w, alpha float32, active bool) {
	if alpha <= 0.01 && !active {
		return
	}
	fit := a.fitFor(c, hp.pl.vp, w, hgBarBase, a.drawerPanel(&hp.drawerOpen, hgDrawerWidth))
	show := hgBarFit(w-fit.width(), a.canShowRotateButton())
	col := ui.Column(c.Key("hg-controls")).Absolute().Left(0).Right(0).Bottom(0).
		Opacity(alpha).Translate(0, (1-alpha)*8).
		Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.65), 180)
	if !active {
		col.PassThrough()
	}
	col.Children(func() {
		a.hgProgress(c, hp, at, dur)
		ui.Row(c).Height(44).PaddingX(10).Gap(4).AlignItems(ui.Center).Children(func() {
			icon, label := iconPause, "暂停"
			if hp.paused {
				icon, label = iconPlay, "播放"
			}
			if iconButton(c.Key("hg-toggle"), icon, 16, white, label).Clicked() {
				a.hgTogglePlay()
			}
			if show[hgBarNav] {
				prev := iconButton(c.Key("hg-prev-ep"), iconBack, 15, onOff(hp.epIdx > 0, white, vid.faint), "上一集")
				if hp.epIdx <= 0 {
					prev.Disabled(true)
				} else if prev.Clicked() {
					a.hgPlayEpisodeSeamless(hp.epIdx - 1)
				}
				next := iconButton(c.Key("hg-next-ep"), iconNext, 15, onOff(hp.epIdx+1 < len(hp.episodes), white, vid.faint), "下一集")
				if hp.epIdx+1 >= len(hp.episodes) {
					next.Disabled(true)
				} else if next.Clicked() {
					a.hgPlayEpisodeSeamless(hp.epIdx + 1)
				}
			}

			shown := at
			if hp.dragging {
				shown = time.Duration(float64(dur) * float64(hp.dragAt))
			}
			playerClock(c, clock(shown), clock(dur)).Margin(0, 6, 0, 4)

			if show[hgBarDanmaku] && chip(c.Key("hg-danmaku"), "弹", !a.dmHidden(modeHongguo)).Label(tl(onOff(a.dmHidden(modeHongguo), "开启弹幕", "关闭弹幕"))).Clicked() {
				a.toggleDanmaku(modeHongguo)
				a.hgEnsureDanmaku(hp)
			}
			if show[hgBarDanmakuSet] {
				a.danmakuSettingsButton(c, "hg-dm-set", &hp.dmSettingsOpen, func() {
					hp.qualityOpen, hp.speedOpen, hp.volumeOpen, hp.subtitleOpen = false, false, false, false
				})
			}
			if show[hgBarInput] {
				danmakuField(c, "hg-dm", &hp.dmDraft, &hp.dmBox, func() { a.hgSendDanmaku(hp) })
			}

			ui.Box(c).Grow(1)

			if show[hgBarClear] && toggleChip(c.Key("hg-clear"), "清屏", a.clear).Clicked() {
				a.setClear(!a.clear)
			}
			if show[hgBarSubtitle] {
				a.hgSubtitleMenu(c, hp)
			}
			if show[hgBarQuality] {
				a.hgQualityMenu(c, hp)
			}
			if show[hgBarSpeed] {
				a.hgSpeedMenu(c, hp)
			}
			a.hgVolumeButton(c, hp)
			a.fitButton(c, "hg-fit", fit)
			if show[hgBarPip] && iconButton(c.Key("hg-pip"), iconPip, 16, onOff(a.pipOn, vid.accent, white), onOff(a.pipOn, "关闭小窗", "小窗")).Clicked() {
				a.setPip(!a.pipOn)
			}
			if show[hgBarStealth] && iconButton(c.Key("hg-stealth"), iconEyeOff, 16, onOff(a.stealth.on, vid.accent, white), onOff(a.stealth.on, "关闭隐身模式", "隐身模式")).Clicked() {
				a.toggleStealth()
			}

			if show[hgBarExt] {
				a.extPlayerButton(c, "hg-ext", a.hgHandoff)
			}
			if show[hgBarShare] && iconButton(c.Key("hg-share"), iconShare, 16, white, "分享").Clicked() {
				a.hgOpenShare(hp.series, hp.episodeNumber(hp.epIdx))
			}
			if show[hgBarDownload] {
				a.hgDownloadButton(c, hp)
			}
			if show[hgBarSplit] {
				a.splitButton(c)
			}
			if iconButton(c.Key("hg-theater"), onOff(a.theater && !a.fullScreen(), iconUnfill, iconFillWindow), 16, white, onOff(a.theater && !a.fullScreen(), "退出网页全屏", "网页全屏")).Clicked() {
				a.toggleTheater()
			}
			full := a.fullScreen()
			if show[hgBarRotate] {
				a.rotateVideoButton(c)
			}
			if iconButton(c.Key("hg-full"), onOff(full, iconShrink, iconExpand), 16, white, onOff(full, "退出全屏", "全屏")).Clicked() {
				a.toggleFullScreen()
			}
			if show[hgBarComments] && chip(c.Key("hg-comments-toggle"), "评论", hp.drawerOpen && hp.drawerTab == hgDrawerTabComments).Label(tl("评论")).Clicked() {
				a.hgToggleComments(hp)
			}
			if show[hgBarEpisodes] && chip(c.Key("hg-drawer-toggle"), "选集", hp.drawerOpen && hp.drawerTab == hgDrawerTabEpisodes).Label(tl("选集")).Clicked() {
				if hp.drawerOpen && hp.drawerTab == hgDrawerTabEpisodes {
					hp.drawerOpen = false
				} else {
					hp.drawerOpen = true
					hp.drawerTab = hgDrawerTabEpisodes
				}
			}
		})
	})
}

// hgBarItem is a control of 红果's bar that gives way when the stage is too
// narrow for all of them, as barItem: in this order, the first kept longest.
// Play, the time, the volume, 网页全屏 and 全屏 always show.
type hgBarItem int

const (
	hgBarNav hgBarItem = iota // 上一集 and 下一集
	hgBarEpisodes
	hgBarSplit // 分屏 (#166), before 小窗: the only way to 固定到分屏 from the player page
	hgBarPip   // 小窗 (#150), before 评论: watched over other work, the stage often narrow
	hgBarExt   // 外部播放 (#185)
	hgBarComments
	hgBarDanmaku
	hgBarSpeed
	hgBarQuality
	hgBarSubtitle
	hgBarDanmakuSet
	hgBarClear
	hgBarInput
	hgBarShare    // also in the drawer when space is tight
	hgBarDownload // 下载这一集 (#315), also in 选集 and on V
	hgBarStealth  // 隐身模式 (#370), gives way on narrow stages before 弹幕 input
	hgBarRotate
	hgBarItems
)

// hgBarWidth is how much of the bar each takes with the gap before it, as
// laid out (measured 2026-11-29; the definition's as barWidth's, 1080P; the
// 弹幕 input as Douyin's barInput).
var hgBarWidth = [hgBarItems]float32{70, 49, 36, 36, 36, 49, 36, 49, 76, 49, 34, 73, 270, 36, 36, 36, rotationButtonSize + 4}

// hgBarBase is what the bar always shows: padding, play, the time, the
// volume, the two fills, gaps, the least room between.
const hgBarBase = 20 + 32 + 88 + 33 + 32 + 32 + 5*4 + 8

// hgBarFit is which items a bar w wide shows.
func hgBarFit(w float32, canRotate bool) []bool {
	show := make([]bool, hgBarItems)
	room := w - hgBarBase
	for it := range hgBarItems {
		if it == hgBarRotate && !canRotate {
			continue
		}
		iw := hgBarWidth[it]
		if w > 0 && room < iw {
			if it == hgBarInput {
				continue
			}
			break
		}
		room -= iw
		show[it] = true
	}
	return show
}

// fitBar is which of a bar's items show in w: as many as fit after base,
// what always shows, in their order, the first kept longest. widths are each
// one's with the gap before it, 0 for one the bar has not now. Before the bar
// is laid out (w 0) all show.
func fitBar(w, base float32, widths []float32) []bool {
	show := make([]bool, len(widths))
	room := w - base
	for i, iw := range widths {
		if w > 0 && room < iw {
			break
		}
		room -= iw
		show[i] = true
	}
	return show
}

func (a *app) hgProgress(c *ui.Context, hp *hgPlayer, at, dur time.Duration) {
	bar := ui.Box(c.Key("hg-progress")).Height(18).Margin(0, 12).Cursor(ui.CursorPointer).Label(tl("进度"))
	w := bar.Bounds().W
	frac := func(x float32) float32 {
		if w <= 0 {
			return 0
		}
		return max(0, min(1, x/w))
	}
	bar.HandleInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0 && dur > 0 && hp.pl.vp != nil:
			hp.dragging, hp.dragAt = true, frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerMove && hp.dragging:
			hp.dragAt = frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerUp && hp.dragging:
			hp.dragging = false
			if !ev.Canceled {
				a.hgSeek(hp, time.Duration(float64(dur)*float64(frac(ev.X))))
			}
			return true
		}
		return false
	})

	f := float32(0)
	if dur > 0 {
		f = min(1, float32(at)/float32(dur))
	}
	if hp.dragging {
		f = hp.dragAt
	}
	px, _, over := bar.PointerPosition()
	hot := over || hp.dragging
	pointer := frac(px)
	if hp.dragging {
		pointer = hp.dragAt
	}
	accent := pal.accent
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		f := f
		if hp.pl.vp != nil && !hp.dragging && dur > 0 { // the clock as it paints, gliding without building the view
			f = min(1, float32(hp.at())/float32(dur))
			if !hp.paused {
				p.AnimationFrameRate(progressFPS)
			}
		}
		h := float32(3)
		if hot {
			h = 5
		}
		y := r.Y + r.H/2 - h/2
		p.Fill(ui.Rect{X: r.X - 1, Y: y - 1, W: r.W + 2, H: h + 2}, ui.RGBA(0, 0, 0, 0.25), h/2+1)
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, ui.RGBA(255, 255, 255, 0.3), h/2)
		if hot && !hp.dragging && pointer > f {
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * pointer, H: h}, ui.RGBA(255, 255, 255, 0.5), h/2)
		}
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * f, H: h}, accent, h/2)
		if hot {
			const k = 13
			p.Fill(ui.Rect{X: r.X + r.W*f - k/2, Y: y + h/2 - k/2, W: k, H: k}, white, k/2)
		}
	})
	if hot && dur > 0 && w > 0 {
		bar.Children(func() {
			hoverAt := time.Duration(float64(dur) * float64(pointer))
			var fr *media.Frames
			if !a.pipOn {
				fr = hp.pb.Frames
			}
			seekTip(c, a.hg.img, fr, w, pointer, hoverAt, clock(hoverAt))
		})
	}
}

func (hp *hgPlayer) aiSubKey() string {
	if hp == nil || hp.series.ID == "" {
		return ""
	}
	return "hg:" + hp.epKey(hp.epIdx)
}

func (hp *hgPlayer) aiSubSource() aisub.StreamSource {
	if hp == nil || hp.series.ID == "" {
		return aisub.StreamSource{}
	}
	rawURL := hp.pb.AudioURL
	if rawURL == "" && len(hp.pb.Streams) > 0 {
		rawURL = hp.pb.Streams[0].URL
	}
	return aisub.StreamSource{
		Key:      hp.aiSubKey(),
		URL:      rawURL,
		Duration: hp.duration(),
		Media:    hp.pl.live,
	}
}

func (a *app) hgSubtitleMenu(c *ui.Context, hp *hgPlayer) {
	label := onOff(a.aiSub.on, "AI 字幕", "字幕")
	b := chip(c.Key("hg-subtitle"), label, a.aiSub.on)
	b.Label(tl("字幕：" + label))
	a.pickerMenu(c, "hg-subtitle-menu", b, &hp.subtitleOpen, 184, func() {
		if choice(c, "关闭字幕", !a.aiSub.on).Clicked() {
			hp.subtitleOpen = false
			a.setAISubEnabled(false)
		}
		a.aiSubMenuItems(c, "hg-sub", func() { hp.subtitleOpen = false }, nil)
		a.subtitleSizeRow(c, "hg-sub-size")
	})
}

// hgFly is the bullet comments flying over hp's picture, w×h, for a frame
// late as danmakuLayer gives it.
func (a *app) hgFly(hp *hgPlayer, w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
	if hp.seeking && hp.isSeeking() {
		flying, _ := flyDanmakuArea(a, &hp.dm, hp.danmaku, func(d hg.Danmaku) dy.Danmaku { return dy.Danmaku{At: d.At, Text: d.Text} }, hp.seekTarget, w, h, dmPointer{})
		return flying, seekPollEvery
	}
	rate := a.rateOf(modeHongguo)
	at := hp.at() - time.Duration(float64(late)*rate)
	flying, next := flyDanmakuArea(a, &hp.dm, hp.danmaku, func(d hg.Danmaku) dy.Danmaku { return dy.Danmaku{At: d.At, Text: d.Text} }, at, w, h, pt)
	if next > 0 {
		next = time.Duration(float64(next) / rate)
	}
	return flying, next
}

// hgEnsureDanmaku loads hp's bullet comments from where it plays, once they
// are on and not loaded yet.
func (a *app) hgEnsureDanmaku(hp *hgPlayer) {
	if a.dmHidden(modeHongguo) || hp.dmLoaded || hp.dmLoading {
		return
	}
	if ep, ok := hp.currentEpisode(); ok {
		a.hgLoadDanmaku(hp, ep, hp.at().Milliseconds(), "")
	}
}

// qualityShown is the definition hp's menu marks: the one chosen, or 智能
// where this episode has none of that name.
func (hp *hgPlayer) qualityShown() string {
	if hp.quality == "" || hp.quality == "智能" {
		return "智能"
	}
	for _, opt := range hp.qualityOptions() {
		if strings.EqualFold(opt, hp.quality) {
			return opt
		}
	}
	return "智能"
}

// activeResolution returns the actual playing resolution label (e.g. "1080P")
// for hp, falling back to the playback's selected stream when not yet recorded (#1273).
func (hp *hgPlayer) activeResolution() string {
	if hp == nil {
		return ""
	}
	if hp.activeQuality != "" {
		return hp.activeQuality
	}
	if len(hp.pb.Streams) > 0 {
		chosen, _ := hg.SelectStream(hp.pb, hp.quality, media.PreferH264)
		return hg.FormatResolution(chosen)
	}
	return ""
}

// qualityDisplayLabel formats the player bar quality button label: when 智能 is
// active and the playing resolution is known, it shows "智能 · 1080P" (#1273).
func (hp *hgPlayer) qualityDisplayLabel() string {
	shown := hp.qualityShown()
	if shown == "智能" {
		if res := hp.activeResolution(); res != "" {
			return "智能 · " + res
		}
	}
	return shown
}

func (a *app) hgQualityMenu(c *ui.Context, hp *hgPlayer) {
	opts := hp.qualityOptions()
	shown := hp.qualityShown()
	label := hp.qualityDisplayLabel()
	b := chip(c.Key("hg-quality"), label, shown != "智能")
	b.Label(tl("清晰度：" + label))
	a.pickerMenu(c, "hg-quality-menu", b, &hp.qualityOpen, 124, func() {
		for _, n := range opts {
			itemLabel := n
			if n == "智能" && shown == "智能" {
				itemLabel = label
			}
			if choice(c, itemLabel, strings.EqualFold(n, shown)).Clicked() {
				hp.qualityOpen = false
				a.hgSetQuality(n)
			}
		}
	})
}

func (a *app) hgSpeedMenu(c *ui.Context, hp *hgPlayer) {
	label := "倍速"
	if a.speedOf(modeHongguo) != 1 {
		label = strconv.FormatFloat(a.speedOf(modeHongguo), 'f', -1, 64) + "x"
	}
	b := chip(c.Key("hg-speed"), label, a.speedOf(modeHongguo) != 1)
	b.Label(tl("倍速：" + label))
	a.pickerMenu(c, "hg-speed-menu", b, &hp.speedOpen, 84, func() {
		for _, sp := range speeds {
			name := strconv.FormatFloat(sp, 'f', -1, 64) + "x"
			if choice(c, name, sp == a.speedOf(modeHongguo)).Clicked() {
				hp.speedOpen = false
				a.setSpeed(modeHongguo, sp)
			}
		}
	})
}

func (a *app) hgVolumeButton(c *ui.Context, hp *hgPlayer) {
	icon := iconVolume
	if a.muted || a.volume == 0 {
		icon = iconMuted
	}
	b := iconButton(c.Key("hg-volume"), icon, 17, white, "音量").HandleInput(a.volumeWheel(a.nudgeVolume))
	a.volumeMenu(c, "hg-volume-menu", b, &hp.volumeOpen, a.nudgeVolume, func() {
		if v, ok := a.volumeControl(c, "hg-volume", "音量大小", a.loudness(), &a.bar().held); ok {
			a.setVolume(v, false)
		}
		m := iconButton(c.Key("hg-mute"), onOff(a.muted, iconMuted, iconVolume), 15, vid.text, onOff(a.muted, "取消静音", "静音")).AlignSelf(ui.Center)
		if m.Clicked() {
			if a.volume == 0 {
				a.volume = 0.5
			}
			a.setVolume(a.volume, !a.muted)
		}
	})
}

// hgSeasonSeries is season sn of the drama playing as a series, its title
// and cover the playing one's where sn has none.
func hgSeasonSeries(sn hg.Season, playing hg.Series) hg.Series {
	return hg.Series{
		ID:            sn.SeriesID,
		Title:         hgFirstNonEmpty(sn.Title, playing.Title),
		CoverURL:      hgFirstNonEmpty(sn.CoverURL, playing.CoverURL),
		EpisodeCount:  sn.EpisodeCount,
		ReleaseStatus: sn.ReleaseStatus,
		StatusText:    sn.StatusText,
	}
}

func (a *app) hgEpisodeDrawer(c *ui.Context, h *hgApp, hp *hgPlayer) {
	// 追剧 is the season the list shows, followed by its own id (#1078): a
	// season previewed says and toggles its own, named (#1113).
	favSeries, favSeason := hp.series, ""
	if p := hp.preview; p != nil {
		favSeries, favSeason = hgSeasonSeries(p.season, hp.series), hgCurrentSeason(hp.seasons, p.season.SeriesID)
	}
	fav := hgIsFavorited(h, favSeries.ID)

	a.panelWidth(ui.Column(c.Key("hg-drawer")), hgDrawerWidth).Radius(12).Clip().Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
		// Series header
		ui.Column(c.Key("hg-drawer-head")).Padding(14, 14, 10, 16).Gap(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(hgFirstNonEmpty(hp.series.Title, "选集"))).FontSize(15).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if iconButton(c.Key("hg-drawer-close"), iconClose, 15, pal.muted, "收起选集").Clicked() {
					hp.drawerOpen = false
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				meta := hp.series.DisplayStatus()
				if meta == "" && len(hp.episodes) > 0 {
					meta = fmt.Sprintf("全 %d 集", len(hp.episodes))
				}
				if meta != "" {
					ui.Text(c, tl(meta)).FontSize(12).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				a.hgShareButton(c, "hg-drawer-share", hp.series, hp.episodeNumber(hp.epIdx))
				a.hgDownloadAllPill(c, hp)
				if favSeries.ID != "" {
					favLabel, season := onOff(fav, "已追剧", "追剧"), ""
					if favSeason != "" {
						season = tl(favSeason) + " "
					}
					fb := ui.ButtonBase(c.Key("hg-drawer-fav")).Height(26).PaddingX(10).Gap(4).Radius(13).
						AlignItems(ui.Center).FocusRing(false).Label(fmt.Sprintf("%s%s", season, tl(favLabel)))
					if fav {
						fb.Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.45))
					} else {
						fb.Background(onOff(fb.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
					}
					fb.Children(func() {
						ui.Icon(c, onOff(fav, iconHeartFill, iconHeart)).Size(12, 12).TextColor(onOff(fav, pal.accent, pal.muted))
						ui.Text(c, fmt.Sprintf("%s%s", season, tl(favLabel))).FontSize(12).FontWeight(600).TextColor(onOff(fav, pal.accent, pal.text)).SingleLine()
					})
					if fb.Clicked() {
						a.hgToggleFavorite(favSeries)
					}
				}
			})
		})

		ui.Box(c).Height(1).Background(pal.hairline)

		// Drawer tabs: 选集 / 简介 / 评论 / 弹幕
		cmLabel := "评论"
		if hp.epComments != nil {
			switch {
			case hp.epComments.total > 0:
				cmLabel = fmt.Sprintf("评论 %s", count(int(hp.epComments.total)))
			case len(hp.epComments.items) > 0:
				cmLabel = fmt.Sprintf("评论 %d", len(hp.epComments.items))
			}
		}
		dmLabel := "弹幕"
		switch {
		case hp.dmTotal > 0:
			dmLabel = fmt.Sprintf("弹幕 %s", count(hp.dmTotal))
		case len(hp.danmaku) > 0:
			dmLabel = fmt.Sprintf("弹幕 %d", len(hp.danmaku))
		}
		ui.ScrollHorizontal(c.Key("hg-drawer-tabs")).Height(40).PaddingX(14).Gap(14).AlignItems(ui.Center).Children(func() {
			tabs := []struct {
				idx   int
				key   string
				label string
			}{
				{idx: hgDrawerTabEpisodes, key: "episodes", label: "选集"},
				{idx: hgDrawerTabInfo, key: "info", label: "简介"},
				{idx: hgDrawerTabComments, key: "comments", label: cmLabel},
				{idx: hgDrawerTabDanmaku, key: "danmaku", label: dmLabel},
			}
			if a.subPanel.sidebar {
				tabs = append(tabs, struct {
					idx        int
					key, label string
				}{subPanelTab, "subs", "字幕"})
			} else if hp.drawerTab == subPanelTab {
				hp.drawerTab = hgDrawerTabEpisodes
			}
			pick := func(idx int) {
				hp.drawerTab = idx
				switch idx {
				case hgDrawerTabInfo:
					if !hp.relatedLoaded && !hp.relatedLoading {
						a.hgLoadPlayerRelated(hp)
					}
				case hgDrawerTabComments:
					a.hgEnsureActiveComments(hp)
				case hgDrawerTabDanmaku:
					if !hp.dmLoaded && !hp.dmLoading {
						if ep, ok := hp.currentEpisode(); ok {
							a.hgLoadDanmaku(hp, ep, 0, "")
						}
					}
				}
			}
			ids := make([]int, len(tabs))
			for i, tb := range tabs {
				ids[i] = tb.idx
			}
			panelTabKeys(a, c, ids, hp.drawerTab, pick)
			for _, tb := range tabs {
				on := hp.drawerTab == tb.idx
				b := ui.ButtonBase(c.Key("hg-dtab:" + tb.key)).Column().Gap(4).AlignItems(ui.Center).FocusRing(false).Label(tl(tb.label))
				b.Children(func() {
					col := pal.muted
					if on {
						col = pal.strong
					} else if b.Hovered() {
						col = pal.text
					}
					ui.Text(c, tl(tb.label)).FontSize(13.5).FontWeight(onOff(on, 700, 500)).TextColor(col).SingleLine()
					bar := ui.Box(c).Width(18).Height(2.5).Radius(2)
					if on {
						bar.Background(pal.accent)
					}
				})
				if b.Clicked() {
					pick(tb.idx)
				}
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)

		switch hp.drawerTab {
		case hgDrawerTabInfo:
			a.hgInfoDrawerBody(c, h, hp)
			return
		case hgDrawerTabComments:
			a.hgCommentsDrawerBody(c, h, hp)
			return
		case hgDrawerTabDanmaku:
			a.hgDanmakuDrawerBody(c, hp)
			return
		case subPanelTab:
			a.subtitlePanel(c, "hg-subs")
			return
		}

		id, eps, group := hp.series.ID, hp.episodes, &hp.epGroup
		loading, listErr := hp.listLoading, hp.listErr
		preview := hp.preview
		if preview != nil {
			id, eps, group = preview.season.SeriesID, preview.episodes, &preview.group
			loading, listErr = preview.loading, preview.err
		}
		// Keep both wrapping rows in the grid's scroll area, even under the video.
		ui.Scroll(c.Key("hg-drawer-scroll:"+id)).Grow(1).MinHeight(0).Padding(10, hgDrawerPadX, 16, hgDrawerPadX).Gap(10).Children(func() {
			if len(hp.seasons) > 1 {
				ui.Row(c.Key("hg-drawer-seasons")).FillWidth().Wrap().Shrink(0).Gap(6).Children(func() {
					for i, sn := range hp.seasons {
						label := a.hgSeasonLabel(sn, i)
						on := sn.SeriesID == id
						if a.hgSeasonPill(c, fmt.Sprintf("pseason:%s:%d", sn.SeriesID, i), label, on, sn.IsUpcoming()) {
							a.hgPreviewSeason(hp, sn)
						}
					}
				})
			}

			groups := (len(eps) + hgEpisodeGroupSize - 1) / hgEpisodeGroupSize
			if *group < 0 || *group >= groups {
				*group = 0
			}
			showGrid := false
			if groups > 1 {
				ui.Row(c.Key("hg-drawer-groups")).FillWidth().Wrap().Shrink(0).Gap(6).Children(func() {
					for g := range groups {
						start := g * hgEpisodeGroupSize
						end := min(len(eps), start+hgEpisodeGroupSize)
						label := fmt.Sprintf("%d-%d", hgEpisodeNumber(eps, start), hgEpisodeNumber(eps, end-1))
						if a.hgPill(c, fmt.Sprintf("pepg:%d", g), label, *group == g) {
							*group = g
							showGrid = true
							hp.picking = false
						}
					}
				})
			}

			if len(eps) == 0 {
				switch {
				case preview == nil && hp.series.IsUpcoming():
					ui.Text(c, tl(hgEmptyEpisodesNotice(hp.series, len(hp.seasons) > 1))).FontSize(12.5).TextColor(pal.faint)
				case listErr.Kind != hg.ErrKindNone:
					ui.Text(c, tl("剧集列表加载失败")).FontSize(12.5).TextColor(pal.faint)
				case loading:
					ui.Text(c, tl("正在加载剧集列表…")).FontSize(12.5).TextColor(pal.faint)
				default:
					ui.Text(c, tl("暂无可播放剧集")).FontSize(12.5).TextColor(pal.faint)
				}
				return
			}
			histEntry, _ := hgMergedProgress(h, id)
			start := *group * hgEpisodeGroupSize
			end := min(len(eps), start+hgEpisodeGroupSize)
			picking := hp.pickingEpisodes()
			grid := ui.Row(c.Key(fmt.Sprintf("hg-drawer-grid:%d", *group))).FillWidth().Wrap().Shrink(0).Gap(hgEpisodeGap)
			if showGrid {
				grid.ScrollIntoView()
			}
			if w := grid.Bounds().W; w > 0 {
				hp.pickCols = max(1, int((w+hgEpisodeGap)/(hgEpisodeCellW+hgEpisodeGap)))
			}
			grid.Children(func() {
				for i := start; i < end; i++ {
					ep := eps[i]
					num := hgEpisodeNumber(eps, i)
					active := preview == nil && i == hp.epIdx
					watched := !active && histEntry.HasWatched(ep.ID, num)
					epLabel := fmt.Sprintf("%d", num)
					eb := ui.ButtonBase(c.Key(fmt.Sprintf("dep:%s:%d", ep.ID, i))).Width(hgEpisodeCellW).Height(36).Radius(8).
						Center().FocusRing(false).Label(tl(fmt.Sprintf("第%d集", num)))
					if picking && i == hp.pick {
						eb.Shadow(0, 0, 0, 2.5, pal.strong).AccessSelected(true) // a ring around it, whatever its fill
						if hp.pickMoved {
							eb.ScrollIntoView()
							hp.pickMoved = false
						}
					}
					switch {
					case active:
						eb.Background(pal.accent)
					case watched:
						eb.Background(tvOKColor.Alpha(0.10)).Border(1, tvOKColor.Alpha(0.28))
					case eb.Hovered():
						eb.Background(pal.hover).Border(1, pal.cardHoverBd)
					default:
						eb.Background(pal.pillBg).Border(1, pal.hairline)
					}
					eb.Children(func() {
						tc := pal.text
						if active {
							tc = white
						} else if watched {
							tc = pal.muted
							ui.Box(c).Absolute().Left(4).Bottom(4).Size(5, 5).Radius(3).Background(tvOKColor).PassThrough().Label(tl("看过"))
						}
						ui.Text(c, tl(epLabel)).FontSize(13).FontWeight(onOff(active || watched, 700, 500)).TextColor(tc).SingleLine()
					})
					if eb.Clicked() {
						if preview != nil {
							a.hgPlayerSwitchSeason(preview.season, false, eps, i)
						} else {
							a.hgPlayEpisodeSeamless(i)
						}
					}
				}
			})
		})
	})
}

func (a *app) hgDanmakuDrawerBody(c *ui.Context, hp *hgPlayer) {
	ep, hasEp := hp.currentEpisode()
	if hasEp && !hp.dmLoaded && !hp.dmLoading {
		a.hgLoadDanmaku(hp, ep, 0, "")
	}
	at := hp.currentPos()

	// Compact toolbar: count + screen danmaku quick switch.
	ui.Row(c.Key("hg-dm-toolbar")).Padding(10, 14, 8, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		info := fmt.Sprintf("已加载 %d 条", len(hp.danmaku))
		if hp.dmTotal > len(hp.danmaku) {
			info = fmt.Sprintf("共 %s 条 · 已获取 %d 条", count(hp.dmTotal), len(hp.danmaku))
		}
		ui.Text(c, tl(info)).FontSize(11.5).TextColor(pal.faint).SingleLine().Grow(1)
		screenOn := !a.dmHidden(modeHongguo)
		sb := ui.ButtonBase(c.Key("hg-dm-screen-toggle")).Height(24).PaddingX(8).Radius(12).
			Center().FocusRing(false).Label(tl(onOff(screenOn, "关闭屏幕弹幕", "开启屏幕弹幕")))
		if screenOn {
			sb.Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.4))
		} else {
			sb.Background(onOff(sb.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
		}
		sb.Children(func() {
			ui.Text(c, tl(onOff(screenOn, "屏幕弹幕 开", "屏幕弹幕 关"))).FontSize(11).FontWeight(600).
				TextColor(onOff(screenOn, pal.accent, pal.muted)).SingleLine()
		})
		if sb.Clicked() {
			a.toggleDanmaku(modeHongguo)
		}
	})

	more := func() { a.hgLoadDanmaku(hp, ep, at.Milliseconds(), hp.dmCursor) }
	if len(hp.danmaku) == 0 {
		ui.Column(c.Key("hg-dm-empty")).Grow(1).Center().Padding(20).Gap(8).Children(func() {
			msg, action := "本集暂无弹幕", ""
			switch {
			case hp.dmLoading:
				msg = "正在加载弹幕…"
			case hp.dmErr != "":
				msg, action = hp.dmErr, "重试"
			case hp.dmHasMore || hp.dmTotal > 0:
				msg = "暂未获取到可显示的弹幕"
				action = onOff(hp.dmHasMore, "加载更多弹幕", "重新加载")
			}
			ui.Text(c, tl(msg)).FontSize(12.5).TextColor(pal.faint)
			if !hp.dmLoading && hp.dmErr == "" && !hp.dmHasMore && hp.dmTotal > 0 {
				// Every window is read: Hongguo counts this episode's 弹幕 but
				// served this device none of them (#1018).
				ui.Text(c, tl("红果只向每台设备下发部分精选弹幕，本集没有下发到这台设备的弹幕")).
					FontSize(11.5).TextColor(pal.faint).TextAlign(ui.Center).Wrap()
			}
			if hasEp && action != "" && ui.Button(c.Key("hg-dm-retry"), tl(action)).Clicked() {
				cursor := ""
				if hp.dmHasMore || hp.dmErr != "" {
					cursor = hp.dmCursor
				}
				a.hgLoadDanmaku(hp, ep, 0, cursor)
			}
		})
		return
	}

	nItems := len(hp.danmaku)
	totalRows := nItems + 1
	hp.dmList.KeepOffset = true
	hp.dmList.Key = func(row int) any {
		if row == nItems {
			return "dm-foot"
		}
		d := hp.danmaku[row]
		if d.ID != "" {
			return d.ID
		}
		return fmt.Sprintf("%d:%d", row, d.At.Milliseconds())
	}

	canMore := hasEp && hp.dmHasMore && !hp.dmLoading && hp.dmErr == ""
	loadOnListEnd(&hp.dmList, canMore, more)
	a.scrollables.addList(&hp.dmList)
	ui.List(c.Key("hg-dm-list"), &hp.dmList, totalRows, func(row int) {
		if row == nItems {
			foot := ui.Row(c.Key("hg-dm-foot")).Padding(10, 14, 18, 14).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				switch {
				case hp.dmLoading:
					ui.Text(c, tl("正在加载更多弹幕…")).FontSize(12).TextColor(pal.faint)
				case (hp.dmHasMore || hp.dmErr != "") && hasEp:
					if hp.dmErr != "" {
						ui.Text(c, tl(hp.dmErr)).FontSize(12).TextColor(pal.faint).Shrink(1)
					}
					if ui.Button(c.Key("hg-dm-more"), tl(onOff(hp.dmErr != "", "重试", "加载更多弹幕"))).Clicked() {
						more()
					}
				default:
					ui.Text(c, tl("点击任意弹幕可跳转到对应时间")).FontSize(11.5).TextColor(pal.faint)
				}
			})
			hp.dmAuto.load(c, foot, nItems, canMore, more)
			return
		}

		d := hp.danmaku[row]
		near := at > 0 && d.At >= at-2*time.Second && d.At <= at+3*time.Second
		itemBtn := ui.ButtonBase(c.Key(fmt.Sprintf("dmrow:%d", row))).Row().Padding(7, 14).Gap(10).
			AlignItems(ui.Start).FocusRing(false).Label(fmt.Sprintf("%s %s", clock(d.At), d.Text))
		switch {
		case itemBtn.Hovered():
			itemBtn.Background(pal.hover)
		case near:
			itemBtn.Background(pal.accent.Alpha(0.08))
		}
		itemBtn.Children(func() {
			ui.Box(c).MinWidth(42).Padding(2, 6).Radius(5).Center().
				Background(onOff(near, pal.accent.Alpha(0.18), pal.pillBg)).Children(func() {
				ui.Text(c, tl(clock(d.At))).FontSize(11).FontWeight(600).
					TextColor(onOff(near, pal.accent, pal.muted)).SingleLine()
			})
			spans, pics := a.emojiSpans(d.Text, 12.5, 0)
			if len(pics) == 0 {
				ui.Text(c, tl(d.Text)).FontSize(12.5).TextColor(onOff(near, pal.strong, pal.text)).
					MaxLines(3).Grow(1).Shrink(1).MinWidth(0)
			} else {
				ui.RichText(c, spans...).FontSize(12.5).TextColor(onOff(near, pal.strong, pal.text)).
					Label(tl(d.Text)).MaxLines(3).Grow(1).Shrink(1).MinWidth(0).DrawObjects(pics.draw)
			}
			if d.Likes > 0 {
				ui.Row(c).Gap(3).AlignItems(ui.Center).Margin(2, 0, 0, 0).Children(func() {
					ui.Icon(c, iconHeart).Size(11, 11).TextColor(pal.faint)
					ui.Text(c, tl(count(int(d.Likes)))).FontSize(11).TextColor(pal.faint).SingleLine()
				})
			}
		})
		if itemBtn.Clicked() {
			a.hgSeek(hp, d.At)
		}
	}).Grow(1)
}
