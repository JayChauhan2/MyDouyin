package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/plugin"
	"douyin/internal/tiktok"
)

const (
	pluginPlayerDrawerDefaultMinW = 1040
	pluginPlayerEpisodeGroupSize  = 50
	pluginPlayerFirstEpisodeBatch = 48
	pluginPlayerSaveEvery         = 5 * time.Second
	pluginResolvedLineTTL         = 50 * time.Second
	pluginLiveOpenAttemptTimeout  = 12 * time.Second
)

var (
	pluginDirectClientOnce sync.Once
	pluginDirectClientInst *http.Client
)

func pluginDirectMediaClient() *http.Client {
	pluginDirectClientOnce.Do(func() {
		tr := &http.Transport{
			Proxy: nil,
			DialContext: (&net.Dialer{
				Timeout:   2500 * time.Millisecond,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ResponseHeaderTimeout: 5 * time.Second,
			MaxIdleConns:          32,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       60 * time.Second,
		}
		pluginDirectClientInst = &http.Client{Transport: tr}
	})
	return pluginDirectClientInst
}

func pluginURLHost(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(u.Hostname()))
}

func isLoopbackURLHost(host string) bool {
	if host == "" || host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func isDomesticRadioHost(rawURL string) bool {
	host := pluginURLHost(rawURL)
	if host == "" || isLoopbackURLHost(host) {
		return false
	}
	if host == "cn" || strings.HasSuffix(host, ".cn") {
		return true
	}
	for _, suf := range []string{
		"qingting.fm",
		"myalicdn.com",
		"hndt.com",
		"xmcdn.com",
		"ximalaya.com",
		"fm891.net",
		"alicdn.com",
	} {
		if host == suf || strings.HasSuffix(host, "."+suf) {
			return true
		}
	}
	return false
}

func pluginLiveStreamClients(rawURL string, base *http.Client) []*http.Client {
	host := pluginURLHost(rawURL)
	if isLoopbackURLHost(host) {
		return []*http.Client{base}
	}
	direct := pluginDirectMediaClient()
	if isDomesticRadioHost(rawURL) {
		if base != nil && base != direct {
			return []*http.Client{direct, base}
		}
		return []*http.Client{direct}
	}
	if base != nil && base != direct {
		return []*http.Client{base, direct}
	}
	return []*http.Client{base, direct}
}

var pluginPlayerSpeeds = []float64{2, 1.5, 1.25, 1, 0.75, 0.5}

type cachedPluginLine struct {
	line       plugin.LineOption
	resolvedAt time.Time
}

type pluginPlayer struct {
	pluginID string
	card     plugin.CatalogCard
	detail   plugin.WorkDetail

	comments *pluginComments

	episodes       []plugin.EpisodeItem
	epIdx          int
	epGroup        int
	epSeason       string
	wantEpID       string
	wantEpToken    string
	wantEpNum      int
	wantProviderID string
	interactBusy   map[string]bool

	detailLoading bool
	detailLoaded  bool
	detailErr     string
	detailGen     int

	stream           plugin.ResolvedStream
	lines            []plugin.LineOption
	linesExpanded    bool
	switchingLineKey string
	resolvedLines    map[string]cachedPluginLine
	failedLines      map[string]bool
	autoRetried      bool
	pl               players
	loading          bool
	status           string
	cancel           context.CancelFunc
	loadGen          int
	errMsg           string
	paused           bool
	resume           time.Duration
	lastAt           time.Duration
	knownDur         time.Duration
	seekTo           time.Duration
	seeking          bool
	seekWait         seekWait
	finished         bool
	dragging         bool
	dragAt           float32

	// 自动换线路 (#1064): the lines tried since the user last picked a line
	// or an episode, and the wait of the line playing for its picture.
	autoTried map[string]bool
	watch     pictureWatch

	hud            hgStageHUD
	skip           dramaSkip
	lineOpen       bool
	audioMenuOpen  bool
	speedOpen      bool
	volumeOpen     bool
	subtitleOpen   bool
	dmSettingsOpen bool

	subTracks       []plugin.SubtitleTrack
	subIdx          int
	subOff          bool
	subCues         []tiktok.SubtitleCue
	subLoadedURL    string
	subLoading      bool
	subGen          int
	mkvAudioTracks  []media.AudioTrack
	mkvAudioNum     uint64
	wantMKVAudioNum uint64
	mkvSubTracks    []media.SubtitleTrack
	embedSubNum     uint64
	embedSubAuto    bool
	audioTracks     []plugin.AudioTrack
	activeAudioID   string

	previewSpec      *plugin.PreviewSprites
	previewFrames    *media.Frames
	previewFramesDur time.Duration
	previewImg       *images

	lastProgressSentAt time.Time
	stopReported       bool

	drawerOpen   bool
	drawerInit   bool
	drawerFull   theaterDrawer
	drawerScroll ui.ScrollState
	descOpen     bool
	footScroll   ui.ScrollState

	danmaku   []dmBullet
	dm        dmField
	dmLoaded  bool
	dmLoading bool
	dmErr     string
	dmGen     int

	lastSaveWall  time.Time
	preloadedNext bool
}

type pluginAudioPlayer struct {
	m *media.Music
}

func (p *pluginAudioPlayer) Play()                   { p.m.Play() }
func (p *pluginAudioPlayer) Pause()                  { p.m.Pause() }
func (p *pluginAudioPlayer) Playing() bool           { return p.m.Playing() }
func (p *pluginAudioPlayer) Close()                  { p.m.Close() }
func (p *pluginAudioPlayer) Err() error              { return p.m.Err() }
func (p *pluginAudioPlayer) Size() (int, int)        { return 0, 0 }
func (p *pluginAudioPlayer) Position() time.Duration { return p.m.Position() }
func (p *pluginAudioPlayer) Duration() time.Duration { return p.m.Duration() }
func (p *pluginAudioPlayer) Seeking() bool           { return false }
func (p *pluginAudioPlayer) Seek(d time.Duration)    { p.m.Seek(d) }
func (p *pluginAudioPlayer) SetVolume(v float64)     { p.m.SetVolume(v) }
func (p *pluginAudioPlayer) SetMuted(muted bool)     { p.m.SetMuted(muted) }
func (p *pluginAudioPlayer) SetSpeed(rate float64)   { p.m.SetSpeed(rate) }
func (p *pluginAudioPlayer) SetLoudnessNorm(on bool) { p.m.SetLoudnessNorm(on) }
func (p *pluginAudioPlayer) Ended() bool             { return p.m.Ended() }

func isPluginAudioPlayer(vp videoPlayer) bool {
	_, ok := vp.(*pluginAudioPlayer)
	return ok
}

func openPluginAudioPlayers(ctx context.Context, rawURL string, live bool, opts media.StreamOptions) (players, error) {
	opts.LoudnessNorm = loudnessNormNow.Load()
	var (
		m   *media.Music
		err error
	)
	if live {
		m, err = media.OpenLiveAudio(ctx, rawURL, opts)
	} else {
		m, err = media.OpenAudio(ctx, rawURL, opts)
	}
	if err != nil {
		return players{}, err
	}
	if ctx.Err() != nil {
		m.Close()
		return players{}, ctx.Err()
	}
	m.Pause()
	return players{vp: &pluginAudioPlayer{m: m}}, nil
}

func (a *app) openPluginResolvedStream(
	ctx context.Context,
	rawURL, urlKind string,
	isLive, isAudioCard bool,
	opts media.StreamOptions,
	native bool,
) (players, error) {
	live := isLive || plugin.IsLiveURLKind(urlKind)
	audioOnly := plugin.IsAudioURLKind(urlKind) || (live && isAudioCard)
	opts = pluginSplitOptions(opts, rawURL, urlKind, live, audioOnly || isAudioCard)
	if a.openPluginStream != nil {
		return a.openPluginStream(ctx, rawURL, opts, native)
	}
	if live {
		var lastErr error
		for _, cl := range pluginLiveStreamClients(rawURL, opts.Client) {
			if ctx.Err() != nil {
				return players{}, ctx.Err()
			}
			attemptCtx, attemptCancel := context.WithTimeout(ctx, pluginLiveOpenAttemptTimeout)
			attemptOpts := opts
			attemptOpts.Client = cl
			attemptOpts.FilterAds = false
			var (
				pl  players
				err error
			)
			if audioOnly {
				pl, err = openPluginAudioPlayers(attemptCtx, rawURL, true, attemptOpts)
				if err != nil && runtime.GOOS != "darwin" && attemptCtx.Err() == nil && ctx.Err() == nil {
					// Fallback for platforms where IMFSourceReader cannot demux a
					// redirected live HLS playlist (.m3u8 on Windows).
					pl, err = openStreamPlayers(attemptCtx, rawURL, attemptOpts, native, false)
				}
			} else {
				pl, err = openStreamPlayers(attemptCtx, rawURL, attemptOpts, native, false)
			}
			attemptCancel()
			if err == nil {
				return pl, nil
			}
			lastErr = err
		}
		return players{}, lastErr
	}
	if audioOnly {
		pl, err := openPluginAudioPlayers(ctx, rawURL, false, opts)
		if err == nil || ctx.Err() != nil {
			return pl, err
		}
		if runtime.GOOS == "darwin" {
			return players{}, err
		}
		// Fallback for platforms where media.OpenAudio cannot demux a redirected
		// playlist (e.g. HLS .m3u8 on Windows IMFSourceReader).
		return openStreamPlayers(ctx, rawURL, opts, native, true)
	}
	return a.openHGStreamDefault(ctx, rawURL, opts, native)
}

// Retry mirrors of this quality before switching to another menu entry.
func (a *app) openPluginLine(ctx context.Context, line plugin.LineOption, live, audio bool, opts media.StreamOptions, native bool) (players, string, error) {
	pl, err := a.openPluginResolvedStream(ctx, line.URL, line.URLKind, live, audio, opts, native)
	if err == nil {
		return pl, line.URL, nil
	}
	for _, backup := range line.BackupURLs[:min(2, len(line.BackupURLs))] {
		if ctx.Err() != nil {
			break
		}
		if backup = strings.TrimSpace(backup); backup == "" || backup == line.URL {
			continue
		}
		pl, err = a.openPluginResolvedStream(ctx, backup, line.URLKind, live, audio, opts, native)
		if err == nil {
			return pl, backup, nil
		}
	}
	return players{}, line.URL, err
}

func pluginSecDuration(sec float64) time.Duration {
	if sec <= 0 || math.IsNaN(sec) || math.IsInf(sec, 0) {
		return 0
	}
	return time.Duration(sec * float64(time.Second))
}

func (p *pluginApp) enrichLines(lines []plugin.LineOption) []plugin.LineOption {
	if p == nil {
		return lines
	}
	if len(lines) == 0 && len(p.manifest.Routes) > 1 {
		out := make([]plugin.LineOption, 0, len(p.manifest.Routes))
		for _, r := range p.manifest.Routes {
			prov := strings.TrimSpace(r.ProviderID)
			if prov == "" {
				continue
			}
			out = append(out, plugin.LineOption{
				ID:              pluginFirstNonEmpty(r.ID, prov),
				ProviderID:      prov,
				Label:           pluginFirstNonEmpty(r.Name, prov),
				ResolveRequired: true,
			})
		}
		return out
	}
	if len(p.manifest.Routes) == 0 || len(lines) == 0 {
		return lines
	}
	out := slices.Clone(lines)
	for i := range out {
		if strings.TrimSpace(out[i].Label) != "" {
			continue
		}
		prov := strings.TrimSpace(out[i].ProviderID)
		if prov == "" {
			continue
		}
		for _, r := range p.manifest.Routes {
			if strings.EqualFold(strings.TrimSpace(r.ProviderID), prov) && strings.TrimSpace(r.Name) != "" {
				out[i].Label = strings.TrimSpace(r.Name)
				break
			}
		}
	}
	return out
}

func (pl *pluginPlayer) currentEpisode() (plugin.EpisodeItem, bool) {
	if pl == nil || pl.epIdx < 0 || pl.epIdx >= len(pl.episodes) {
		return plugin.EpisodeItem{}, false
	}
	return pl.episodes[pl.epIdx], true
}

func (pl *pluginPlayer) currentEpisodeToken() string {
	if pl == nil {
		return ""
	}
	if ep, ok := pl.currentEpisode(); ok && strings.TrimSpace(ep.Token) != "" {
		return strings.TrimSpace(ep.Token)
	}
	if tok := strings.TrimSpace(pl.stream.EpisodeToken); tok != "" {
		return tok
	}
	return strings.TrimSpace(pl.wantEpToken)
}

func (pl *pluginPlayer) currentEpisodeID() string {
	if pl == nil {
		return ""
	}
	if id := strings.TrimSpace(pl.stream.EpisodeID); id != "" {
		return id
	}
	if ep, ok := pl.currentEpisode(); ok && strings.TrimSpace(ep.ID) != "" {
		return strings.TrimSpace(ep.ID)
	}
	return strings.TrimSpace(pl.wantEpID)
}

func (pl *pluginPlayer) currentEpisodeNum() int {
	if pl == nil {
		return 0
	}
	if ep, ok := pl.currentEpisode(); ok {
		if ep.Number > 0 {
			return ep.Number
		}
		return pl.epIdx + 1
	}
	if pl.wantEpNum > 0 {
		return pl.wantEpNum
	}
	return 1
}

func (pl *pluginPlayer) currentEpisodeTitle() string {
	if pl == nil {
		return ""
	}
	if ep, ok := pl.currentEpisode(); ok {
		return pluginEpisodeLabel(ep, pl.epIdx)
	}
	if s := strings.TrimSpace(pl.stream.DisplayName); s != "" {
		return s
	}
	if pl.wantEpNum > 0 {
		return fmt.Sprintf("第%d集", pl.wantEpNum)
	}
	return ""
}

func (pl *pluginPlayer) activeLineLabel() string {
	if pl == nil {
		return "线路"
	}
	if pl.switchingLineKey != "" {
		for _, l := range pl.lines {
			if pluginLineKey(l) == pl.switchingLineKey {
				return pluginLineOptionLabel(l)
			}
		}
	}
	if lbl := strings.TrimSpace(pl.stream.Label); lbl != "" {
		return lbl
	}
	for _, l := range pl.lines {
		if pluginIsLineActive(pl, l) {
			return pluginLineOptionLabel(l)
		}
	}
	if len(pl.lines) > 0 {
		return pluginLineOptionLabel(pl.lines[0])
	}
	if p := strings.TrimSpace(pl.stream.ProviderID); p != "" {
		return p
	}
	return "线路"
}

func (pl *pluginPlayer) resetEpisodeLinesState() {
	if pl == nil {
		return
	}
	pl.switchingLineKey = ""
	pl.resolvedLines = nil
	pl.failedLines = nil
	pl.autoTried = nil
}

func (pl *pluginPlayer) cacheResolvedLine(key string, resolved plugin.LineOption) {
	if pl == nil || key == "" || strings.TrimSpace(resolved.URL) == "" {
		return
	}
	if pl.resolvedLines == nil {
		pl.resolvedLines = map[string]cachedPluginLine{}
	}
	pl.resolvedLines[key] = cachedPluginLine{
		line:       resolved,
		resolvedAt: time.Now(),
	}
}

func (pl *pluginPlayer) lookupCachedLine(key string) (plugin.LineOption, bool) {
	if pl == nil || key == "" || len(pl.resolvedLines) == 0 {
		return plugin.LineOption{}, false
	}
	c, ok := pl.resolvedLines[key]
	if !ok || strings.TrimSpace(c.line.URL) == "" || time.Since(c.resolvedAt) >= pluginResolvedLineTTL {
		return plugin.LineOption{}, false
	}
	return c.line, true
}

func (pl *pluginPlayer) releasePlayer() {
	if pl == nil {
		return
	}
	if pl.cancel != nil {
		pl.cancel()
		pl.cancel = nil
	}
	pl.loading = false
	pl.switchingLineKey = ""
	pl.loadGen++
	pl.pl.close()
	pl.pl = players{}
	pl.seeking = false
	pl.knownDur = 0
	if pl.previewImg != nil {
		pl.previewImg.clear()
		pl.previewImg = nil
	}
}

func (pl *pluginPlayer) isSeeking() bool {
	if pl == nil {
		return false
	}
	if pl.pl.live != nil {
		return pl.pl.live.Seeking()
	}
	if cp, ok := pl.pl.vp.(hgClockPlayer); ok {
		return cp.Seeking()
	}
	return false
}

func (pl *pluginPlayer) at() time.Duration {
	if pl == nil {
		return 0
	}
	switch {
	case pl.pl.live != nil:
		if p, ok := pl.pl.vp.(*streamPlayer); ok {
			p.update()
		}
		return pl.pl.live.Position()
	case pl.pl.vp != nil:
		if cp, ok := pl.pl.vp.(hgClockPlayer); ok {
			return cp.Position()
		}
	case pl.pl.dec != nil:
		return time.Duration(pl.pl.dec.done.Load())
	}
	return pl.resume
}

func (pl *pluginPlayer) currentPos() time.Duration {
	if pl == nil {
		return 0
	}
	if pl.seeking && pl.isSeeking() {
		return pl.seekTo
	}
	return pl.at()
}

func (pl *pluginPlayer) isAudioCard() bool {
	if pl == nil {
		return false
	}
	kind := strings.ToLower(strings.TrimSpace(pluginFirstNonEmpty(pl.detail.Card.ContentKind, pl.card.ContentKind)))
	switch kind {
	case "radio", "audio", "podcast", "music":
		return true
	default:
		return false
	}
}

func (pl *pluginPlayer) isLive() bool {
	if pl == nil {
		return false
	}
	if pl.stream.IsLiveStream() {
		return true
	}
	if pl.isAudioCard() && strings.TrimSpace(pl.stream.StreamURL) == "" &&
		strings.TrimSpace(pl.detail.EpisodeProgressText) == "正在直播" {
		return true
	}
	return false
}

func (pl *pluginPlayer) isAudioStage() bool {
	if pl == nil {
		return false
	}
	if pl.stream.IsAudioOnly() || pl.isAudioCard() {
		return true
	}
	if pl.pl.vp != nil {
		if isPluginAudioPlayer(pl.pl.vp) {
			return true
		}
		w, h := pl.pl.vp.Size()
		if w == 0 && h == 0 && (pl.isLive() || !videoPictureReady(pl.pl.vp)) {
			return pl.isLive()
		}
	}
	return false
}

func (pl *pluginPlayer) duration() time.Duration {
	if pl == nil || pl.isLive() {
		return 0
	}
	if pl.pl.live != nil {
		if d := pl.pl.live.Duration(); d > 0 {
			pl.knownDur = d
			return d
		}
	}
	if pl.pl.vp != nil {
		if sp, ok := pl.pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Duration() > 0 {
			d := sp.engine.Duration()
			pl.knownDur = d
			return d
		}
		if cp, ok := pl.pl.vp.(hgClockPlayer); ok && cp.Duration() > 0 {
			d := cp.Duration()
			pl.knownDur = d
			return d
		}
	}
	return pl.knownDur
}

func (pl *pluginPlayer) ended(at, dur time.Duration) bool {
	if pl == nil || pl.pl.vp == nil || pl.paused || pl.finished {
		return false
	}
	if pl.seeking && pl.isSeeking() {
		return false
	}
	if errors.Is(pl.pl.vp.Err(), io.EOF) {
		return true
	}
	if pl.isLive() {
		return false
	}
	if sp, ok := pl.pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Ended() {
		return true
	}
	if er, ok := pl.pl.vp.(hgEndReporter); ok && er.Ended() {
		return true
	}
	if dur > 2*time.Second && at >= dur-300*time.Millisecond {
		return true
	}
	if dur > 5*time.Second && at+time.Second < pl.lastAt && pl.lastAt > dur-5*time.Second {
		return true
	}
	return false
}

func (pl *pluginPlayer) applyVolume(gain float64, muted bool) {
	if pl == nil {
		return
	}
	if pl.pl.live != nil {
		pl.pl.live.SetLoudnessNorm(loudnessNormNow.Load())
		pl.pl.live.SetMuted(muted)
		pl.pl.live.SetVolume(gain)
	}
	if nl, ok := pl.pl.vp.(interface{ SetLoudnessNorm(bool) }); ok {
		nl.SetLoudnessNorm(loudnessNormNow.Load())
	}
	if cp, ok := pl.pl.vp.(hgClockPlayer); ok {
		cp.SetMuted(muted)
		cp.SetVolume(gain)
	}
}

func (pl *pluginPlayer) applySpeed(speed float64) {
	if pl == nil || speed <= 0 || pl.isLive() {
		return
	}
	if pl.pl.live != nil {
		pl.pl.live.SetSpeed(speed)
	}
	if cp, ok := pl.pl.vp.(hgClockPlayer); ok {
		cp.SetSpeed(speed)
	}
}

func (pl *pluginPlayer) playMedia(gain float64, muted bool) {
	if pl == nil || pl.pl.vp == nil {
		return
	}
	pl.pl.vp.Play()
	pl.applyVolume(gain, muted)
	if pl.pl.live != nil {
		pl.pl.live.Play()
	}
}

func (pl *pluginPlayer) pauseMedia() {
	if pl == nil || pl.pl.vp == nil {
		return
	}
	pl.pl.vp.Pause()
	if pl.pl.live != nil {
		pl.pl.live.Pause()
	}
}

func (pl *pluginPlayer) jump(t time.Duration) {
	pl.seekMedia(t)
	pl.seekWait.start()
}

func (pl *pluginPlayer) seekMedia(t time.Duration) {
	if pl == nil {
		return
	}
	if pl.pl.live != nil {
		pl.pl.live.Seek(t)
	}
	if cp, ok := pl.pl.vp.(hgClockPlayer); ok {
		cp.Seek(t)
	}
	pl.seekTo = t
	pl.seeking = true
	pl.lastAt = t
	pl.resume = t
	pl.finished = false
}

func (pl *pluginPlayer) canPrev() bool {
	return pl != nil && len(pl.episodes) > 1 && pl.epIdx > 0
}

func (pl *pluginPlayer) canNext() bool {
	if pl == nil {
		return false
	}
	if len(pl.episodes) > 1 && pl.epIdx >= 0 && pl.epIdx+1 < len(pl.episodes) {
		return true
	}
	return len(pl.episodes) == 0 && strings.TrimSpace(pl.stream.NextEpisodeToken) != ""
}

func pluginEpisodeLabel(ep plugin.EpisodeItem, idx int) string {
	if t := strings.TrimSpace(ep.Title); t != "" {
		return t
	}
	no := ep.Number
	if no <= 0 {
		no = idx + 1
	}
	return fmt.Sprintf("第%d集", no)
}

func pluginEpisodeShort(ep plugin.EpisodeItem, idx int) string {
	if t := strings.TrimSpace(ep.Title); t != "" && len([]rune(t)) <= 8 {
		return t
	}
	no := ep.Number
	if no <= 0 {
		no = idx + 1
	}
	return strconv.Itoa(no)
}

func pluginLineOptionLabel(l plugin.LineOption) string {
	lbl := strings.TrimSpace(l.Label)
	if lbl != "" {
		return lbl
	}
	if q := strings.TrimSpace(l.Quality); q != "" && strings.TrimSpace(l.ProviderID) != "" {
		return q + " · " + strings.TrimSpace(l.ProviderID)
	}
	return pluginFirstNonEmpty(l.Quality, l.ProviderID, l.ID, "线路")
}

func pluginLineKey(l plugin.LineOption) string {
	if id := strings.TrimSpace(l.ID); id != "" {
		return "id:" + strings.ToLower(id)
	}
	if u := strings.TrimSpace(l.URL); u != "" && !l.ResolveRequired {
		return "url:" + u
	}
	return "prov:" + strings.ToLower(strings.TrimSpace(l.ProviderID)) + ":" + strings.ToLower(strings.TrimSpace(l.Label))
}

func pluginIsLineSelected(pl *pluginPlayer, l plugin.LineOption) bool {
	if pl == nil {
		return false
	}
	if pl.switchingLineKey != "" {
		return pluginLineKey(l) == pl.switchingLineKey
	}
	return pluginIsLineActive(pl, l)
}

func pluginIsLineActive(pl *pluginPlayer, l plugin.LineOption) bool {
	if pl == nil {
		return false
	}
	if u := strings.TrimSpace(pl.stream.StreamURL); u != "" && strings.TrimSpace(l.URL) != "" && u == strings.TrimSpace(l.URL) {
		return true
	}
	if p := strings.TrimSpace(pl.stream.ProviderID); p != "" && strings.EqualFold(p, strings.TrimSpace(l.ProviderID)) {
		curLbl := strings.TrimSpace(pl.stream.Label)
		optLbl := strings.TrimSpace(l.Label)
		return curLbl == "" || optLbl == "" || strings.EqualFold(curLbl, optLbl)
	}
	return false
}

func (a *app) pluginPlaying() bool {
	return a.pluginPlayingFor(a.activePlugin())
}

func (a *app) pluginPlayingFor(p *pluginApp) bool {
	if p == nil {
		return false
	}
	top := p.top()
	return top != nil && top.kind == pluginPagePlayer
}

func (a *app) pluginsApplyVolume() {
	for id, p := range a.plugins {
		if p != nil && p.player != nil {
			p.player.applyVolume(a.sound(pluginMode(id)))
		}
	}
}

func (a *app) pluginsApplySpeed() {
	for id, p := range a.plugins {
		if p != nil && p.player != nil {
			p.player.applySpeed(a.rateOf(pluginMode(id)))
		}
	}
}

func (a *app) pluginStopPlayerFor(p *pluginApp) {
	if p == nil {
		return
	}
	if p.player != nil {
		a.pluginCheckpointFor(p, true)
		pl := p.player
		if pl.pl.vp != nil && !pl.stopReported {
			pl.stopReported = true
			a.pluginEmitPlayProgress(p, pl, plugin.PlayEventStop, pl.currentPos(), pl.duration(), pl.paused)
		}
		pl.releasePlayer()
		pl.detailGen++
		pl.dmGen++
		pl.subGen++
		p.player = nil
	}
	if a.activePlugin() == p {
		a.clearDanmakuCanvases()
		if a.theater || a.fullScreen() {
			a.setFullScreen(false)
		}
	}
	a.dropPicture(p.mode())
}

func (a *app) pluginEnsurePlayerResumedFor(p *pluginApp) {
	if p == nil || p.player == nil {
		return
	}
	pl := p.player
	if pl.pl.vp != nil || pl.loading || pl.errMsg != "" || pl.finished {
		return
	}
	if tok := pl.currentEpisodeToken(); tok != "" {
		a.pluginResolveAndPlay(p, pl, tok, pl.wantProviderID, pl.resume)
		return
	}
	if !pl.detailLoading && !pl.detailLoaded {
		a.pluginLoadDetailAndEpisodes(p, pl, true)
	}
}

func (a *app) pluginCheckpoint(force bool) {
	a.pluginCheckpointFor(a.activePlugin(), force)
}

func (a *app) pluginCheckpointFor(p *pluginApp, force bool) {
	if p == nil || p.player == nil {
		return
	}
	pl := p.player
	if strings.TrimSpace(pl.card.ID) == "" {
		return
	}
	isLive := pl.isLive()
	pos := pl.currentPos()
	if isLive {
		pos = 0
	}
	if !isLive && pos <= 0 && !force {
		return
	}
	if isLive && !force && pl.pl.vp == nil {
		return
	}
	now := time.Now()
	if !force && !pl.lastSaveWall.IsZero() && now.Sub(pl.lastSaveWall) < pluginPlayerSaveEvery {
		return
	}
	pl.lastSaveWall = now
	dur := pl.duration()
	if isLive {
		dur = 0
	}
	epNum := pl.currentEpisodeNum()
	title := pluginFirstNonEmpty(pl.detail.Card.Title, pl.card.Title, pl.card.ID)
	poster := pluginFirstNonEmpty(pl.detail.Card.PosterURL, pl.card.PosterURL)
	kind := pluginFirstNonEmpty(pl.detail.Card.ContentKind, pl.card.ContentKind)
	remarks := pluginFirstNonEmpty(pl.detail.EpisodeProgressText, pl.detail.Card.Remarks, pl.card.Remarks)
	providerID := pluginFirstNonEmpty(pl.stream.ProviderID, pl.wantProviderID)

	if p.hist != nil && (isLive || pos > 0 || pl.currentEpisodeToken() != "") {
		p.hist.Put(plugin.HistoryEntry{
			VariantID:    pl.card.ID,
			Title:        title,
			PosterURL:    poster,
			ContentKind:  kind,
			Remarks:      remarks,
			EpisodeID:    pl.currentEpisodeID(),
			EpisodeToken: pl.currentEpisodeToken(),
			EpisodeNum:   epNum,
			EpisodeTitle: pl.currentEpisodeTitle(),
			ProviderID:   providerID,
			PositionSec:  pos.Seconds(),
			DurationSec:  dur.Seconds(),
			UpdatedAt:    now,
		})
		if force {
			_ = p.hist.Flush()
		}
	}

	if isLive || pos > 0 {
		a.recordItem(hub.Item{
			Source:      p.hubSource(),
			ID:          pl.card.ID,
			Episode:     epNum,
			Title:       title,
			Author:      remarks,
			Cover:       poster,
			ContentKind: kind,
			Live:        isLive,
			Duration:    dur,
			Progress:    pos,
		})
	}
}

func (a *app) pluginTogglePlay() {
	a.pluginTogglePlayFor(a.activePlugin())
}

func (a *app) pluginTogglePlayFor(p *pluginApp) {
	if p == nil || p.player == nil {
		return
	}
	pl := p.player
	if pl.pl.vp == nil {
		return
	}
	if pl.finished {
		pl.finished = false
		pl.stopReported = false
		a.pluginSeek(p, pl, 0)
		pl.paused = false
		pl.playMedia(a.sound(p.mode()))
		pl.lastProgressSentAt = a.clockNow()
		a.pluginEmitPlayProgress(p, pl, plugin.PlayEventStart, 0, pl.duration(), false)
		return
	}
	pl.paused = !pl.paused
	if pl.paused {
		a.pluginCheckpointFor(p, true)
		pl.pauseMedia()
		a.pluginEmitPlayProgress(p, pl, plugin.PlayEventPause, pl.currentPos(), pl.duration(), true)
	} else {
		volumeNow.Store(a.loudness())
		pl.playMedia(a.sound(p.mode()))
		pl.lastProgressSentAt = a.clockNow()
		a.pluginEmitPlayProgress(p, pl, plugin.PlayEventProgress, pl.currentPos(), pl.duration(), false)
	}
}

func (a *app) pluginSeek(p *pluginApp, pl *pluginPlayer, target time.Duration) {
	if pl == nil || pl.pl.vp == nil || pl.isLive() {
		return
	}
	dur := pl.duration()
	if p != nil && seekRunsOut(pl.paused, pl.currentPos(), target, dur) {
		if !pl.finished {
			a.pluginFinish(p, pl)
		}
		return
	}
	if dur > time.Second {
		target = max(0, min(target, dur-time.Second))
	} else {
		target = max(0, target)
	}
	pl.skip.pendingIntro = 0
	pl.jump(target)
	pl.dm.seek(target)
}

func (a *app) pluginSeekRelative(d time.Duration) {
	p := a.activePlugin()
	if p == nil || p.player == nil || p.player.pl.vp == nil || p.player.isLive() {
		return
	}
	a.pluginSeek(p, p.player, p.player.currentPos()+d)
}

func (a *app) pluginStepEpisode(delta int) {
	a.pluginStepEpisodeFor(a.activePlugin(), delta)
}

func (a *app) pluginStepEpisodeFor(p *pluginApp, delta int) {
	if p == nil || p.player == nil || delta == 0 {
		return
	}
	pl := p.player
	if len(pl.episodes) > 1 {
		next := pl.epIdx + delta
		if next >= 0 && next < len(pl.episodes) {
			a.pluginPlayEpisodeFor(p, next)
		}
		return
	}
	if delta == 1 && len(pl.episodes) == 0 && strings.TrimSpace(pl.stream.NextEpisodeToken) != "" {
		nextTok := strings.TrimSpace(pl.stream.NextEpisodeToken)
		pl.wantEpID = ""
		pl.wantEpToken = nextTok
		pl.wantEpNum++
		pl.resetEpisodeLinesState()
		pl.dmLoaded, pl.dmLoading, pl.danmaku, pl.dm = false, false, nil, dmField{}
		a.pluginResolveAndPlay(p, pl, nextTok, pl.wantProviderID, 0)
		return
	}
	if pluginIsWaterfall(p) {
		a.pluginNoteStep(p, pl.card.ID, delta)
	}
}

func (a *app) pluginPlayEpisodeFor(p *pluginApp, idx int) {
	if p == nil || p.player == nil || idx < 0 || idx >= len(p.player.episodes) {
		return
	}
	pl := p.player
	a.pluginCheckpointFor(p, true)
	if pl.pl.vp != nil && !pl.stopReported {
		pl.stopReported = true
		a.pluginEmitPlayProgress(p, pl, plugin.PlayEventStop, pl.currentPos(), pl.duration(), pl.paused)
	}
	ep := pl.episodes[idx]
	pl.epIdx = idx
	pl.epGroup = idx / pluginPlayerEpisodeGroupSize
	if tr := strings.TrimSpace(ep.Track); tr != "" {
		pl.epSeason = tr
	}
	pl.wantEpID = strings.TrimSpace(ep.ID)
	pl.wantEpToken = strings.TrimSpace(ep.Token)
	pl.wantEpNum = ep.Number
	if pl.wantEpNum <= 0 {
		pl.wantEpNum = idx + 1
	}
	pl.resume = 0
	pl.lastAt = 0
	pl.finished = false
	pl.stopReported = false
	pl.autoRetried = false
	pl.stream.EpisodeID = ""
	pl.resetEpisodeLinesState()
	pl.resetTrackState()
	pl.danmaku = nil
	pl.dm = dmField{}
	pl.dmLoaded = false
	pl.dmLoading = false
	pl.dmErr = ""
	pl.releasePlayer()
	if !a.dmHidden(p.mode()) && p.hasCap(plugin.CapDanmaku) {
		a.pluginEnsureDanmakuFor(p, pl)
	}
	a.pluginResolveAndPlay(p, pl, pl.wantEpToken, pl.wantProviderID, 0)
}

func (a *app) pluginOpenCardFor(p *pluginApp, card plugin.CatalogCard) {
	if p == nil {
		return
	}
	a.pluginStopHoverPreview(p)
	if card.ContentKind == plugin.ContentKindList {
		a.pluginOpenListFor(p, card.Title, card.ID)
		return
	}
	if p.hasCap(plugin.CapComic) || strings.EqualFold(strings.TrimSpace(card.ContentKind), "comic") {
		a.pluginOpenComicDetail(p, card)
		return
	}
	if p.hist != nil && strings.TrimSpace(card.ID) != "" {
		if saved, ok := p.hist.Get(strings.TrimSpace(card.ID)); ok {
			if card.Title == "" {
				card.Title = saved.Title
			}
			if card.PosterURL == "" {
				card.PosterURL = saved.PosterURL
			}
			if card.ContentKind == "" {
				card.ContentKind = saved.ContentKind
			}
			a.pluginOpenWorkWithEpisodeID(p, card, saved.EpisodeID, saved.EpisodeToken, saved.EpisodeNum, saved.ProviderID, pluginSecDuration(saved.PositionSec))
			return
		}
	}
	a.pluginOpenWorkAt(p, card, "", 0, p.preferredProviderID, 0)
}

func (a *app) pluginOpenHistoryEntryFor(p *pluginApp, e plugin.HistoryEntry) {
	if p != nil && (p.hasCap(plugin.CapComic) || strings.EqualFold(strings.TrimSpace(e.ContentKind), "comic")) {
		a.pluginOpenComicDetail(p, plugin.CatalogCard{
			ID:          e.VariantID,
			Title:       e.Title,
			PosterURL:   e.PosterURL,
			ContentKind: "comic",
			Remarks:     e.Remarks,
		})
		return
	}
	a.pluginOpenWorkWithEpisodeID(p, plugin.CatalogCard{
		ID:          e.VariantID,
		Title:       e.Title,
		PosterURL:   e.PosterURL,
		ContentKind: e.ContentKind,
		Remarks:     e.Remarks,
	}, e.EpisodeID, e.EpisodeToken, e.EpisodeNum, e.ProviderID, pluginSecDuration(e.PositionSec))
}

func (a *app) pluginOpenShortDramaFor(p *pluginApp, it plugin.ShortDramaItem) {
	card := it.Card
	if card.ContentKind == "" {
		card.ContentKind = "short_drama"
	}
	epNum := it.Entry.EpisodeNumber
	if epNum <= 0 {
		epNum = 1
	}
	prov := pluginFirstNonEmpty(it.Entry.ProviderID, p.preferredProviderID)
	a.pluginOpenWorkWithEpisodeID(p, card, it.Entry.EpisodeID, it.Entry.Token, epNum, prov, 0)
}

func (a *app) pluginHubOpen(id string, it hub.Item) {
	p := a.ensurePlugin(id)
	if p == nil {
		return
	}
	card := plugin.CatalogCard{
		ID:          it.ID,
		Title:       it.Title,
		PosterURL:   it.Cover,
		ContentKind: it.ContentKind,
		Remarks:     it.Author,
	}
	if pluginReaderOf(p) != nil && it.Author != "" {
		card.Actors = []string{it.Author} // a book's history entry keeps its author there
	}
	epID := ""
	epTok := ""
	epNum := it.Episode
	prov := p.preferredProviderID
	resume := it.Progress
	if p.hist != nil {
		if saved, ok := p.hist.Get(it.ID); ok {
			if saved.ProviderID != "" {
				prov = saved.ProviderID
			}
			if epNum <= 0 || epNum == saved.EpisodeNum {
				epID = saved.EpisodeID
				epTok = saved.EpisodeToken
				if epNum <= 0 {
					epNum = saved.EpisodeNum
				}
				if resume <= 0 {
					resume = pluginSecDuration(saved.PositionSec)
				}
			}
		}
	}
	a.pluginOpenWorkWithEpisodeID(p, card, epID, epTok, epNum, prov, resume)
}

func (a *app) pluginOpenWorkAt(p *pluginApp, card plugin.CatalogCard, epToken string, epNum int, providerID string, resume time.Duration) {
	a.pluginOpenWorkWithEpisodeID(p, card, "", epToken, epNum, providerID, resume)
}

func (a *app) pluginOpenWorkWithEpisodeID(p *pluginApp, card plugin.CatalogCard, epID, epToken string, epNum int, providerID string, resume time.Duration) {
	if p == nil {
		return
	}
	a.pluginStopHoverPreview(p)
	card.ID = strings.TrimSpace(card.ID)
	if card.ID == "" && strings.TrimSpace(epToken) == "" {
		return
	}
	if top := p.top(); top != nil && top.kind == pluginPageGallery {
		a.pluginPopFor(p)
	}
	if card.ContentKind == plugin.ContentKindGallery {
		if a.pluginPlayingFor(p) {
			a.pluginPopFor(p)
		}
		pg := &pluginPage{kind: pluginPageGallery, gallery: &pluginGallery{card: card}}
		p.push(pg)
		a.pluginLoadGallery(p, pg)
		return
	}
	if pluginReaderOf(p) != nil && !strings.EqualFold(strings.TrimSpace(card.ContentKind), "video") {
		// Where to resume is the reader's record, not the watch history's episode.
		a.pluginOpenReaderWork(p, card)
		return
	}
	if p.hasCap(plugin.CapComic) || strings.EqualFold(strings.TrimSpace(card.ContentKind), "comic") {
		a.pluginOpenComicDetail(p, card)
		return
	}

	replacing := false
	if top := p.top(); top != nil && top.kind == pluginPagePlayer {
		replacing = true
	}
	if replacing {
		if p.player != nil {
			a.pluginCheckpointFor(p, true)
			old := p.player
			if old.pl.vp != nil && !old.stopReported {
				old.stopReported = true
				a.pluginEmitPlayProgress(p, old, plugin.PlayEventStop, old.currentPos(), old.duration(), old.paused)
			}
			old.releasePlayer()
			old.detailGen++
			old.dmGen++
			old.subGen++
			p.player = nil
		}
		a.dropPicture(p.mode())
	} else {
		a.pluginStopPlayerFor(p)
	}

	pl := &pluginPlayer{
		skip:           a.loadDramaSkip("plugin:"+p.id, card.ID),
		pluginID:       p.id,
		card:           card,
		detail:         plugin.WorkDetail{Card: card},
		epIdx:          -1,
		subIdx:         -1,
		wantEpID:       strings.TrimSpace(epID),
		wantEpToken:    strings.TrimSpace(epToken),
		wantEpNum:      epNum,
		wantProviderID: strings.TrimSpace(providerID),
		resume:         max(0, resume),
	}
	pg := &pluginPage{
		kind:   pluginPagePlayer,
		title:  pluginFirstNonEmpty(card.Title, card.ID),
		player: pl,
	}
	if replacing {
		p.stack[len(p.stack)-1] = pg
	} else {
		p.push(pg)
	}
	p.player = pl

	if pl.wantEpToken != "" {
		if pl.wantEpID != "" && !a.dmHidden(p.mode()) && p.hasCap(plugin.CapDanmaku) {
			a.pluginEnsureDanmakuFor(p, pl)
		}
		a.pluginResolveAndPlay(p, pl, pl.wantEpToken, pl.wantProviderID, pl.resume)
		if card.ID != "" {
			a.pluginLoadDetailAndEpisodes(p, pl, false)
		}
		return
	}
	a.pluginLoadDetailAndEpisodes(p, pl, true)
}

func (a *app) pluginSwitchVariant(p *pluginApp, pl *pluginPlayer, v plugin.SeasonVariant) {
	if p == nil || pl == nil || strings.TrimSpace(v.ID) == "" || strings.TrimSpace(v.ID) == pl.card.ID {
		return
	}
	nextCard := pl.card
	nextCard.ID = strings.TrimSpace(v.ID)
	if strings.TrimSpace(v.Title) != "" {
		nextCard.Title = strings.TrimSpace(v.Title)
	}
	if strings.TrimSpace(v.Remarks) != "" {
		nextCard.Remarks = strings.TrimSpace(v.Remarks)
	}
	a.pluginOpenCardFor(p, nextCard)
}

func (a *app) pluginLoadDetailAndEpisodes(p *pluginApp, pl *pluginPlayer, startPlayback bool) {
	if p == nil || p.inst == nil || pl == nil || strings.TrimSpace(pl.card.ID) == "" {
		return
	}
	pl.detailGen++
	gen := pl.detailGen
	pl.detailLoading = true
	pl.detailErr = ""
	variantID := pl.card.ID
	wantEpNum := pl.wantEpNum
	inst := p.inst

	initOffset := 0
	if startPlayback && wantEpNum > pluginPlayerFirstEpisodeBatch {
		initOffset = ((wantEpNum - 1) / pluginPlayerFirstEpisodeBatch) * pluginPlayerFirstEpisodeBatch
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		defer cancel()

		type detailRes struct {
			detail plugin.WorkDetail
			err    error
		}
		detailCh := make(chan detailRes, 1)
		go func() {
			d, derr := inst.Detail(ctx, variantID)
			detailCh <- detailRes{detail: d, err: derr}
		}()

		var (
			eps           []plugin.EpisodeItem
			epsErr        error
			needFullFetch bool
			launchedPlay  bool
		)
		if startPlayback {
			firstPage, perr := inst.Episodes(ctx, variantID, initOffset, pluginPlayerFirstEpisodeBatch)
			if perr == nil && len(firstPage.Episodes) > 0 {
				eps = firstPage.Episodes
				needFullFetch = firstPage.HasMore || initOffset > 0 || (firstPage.TotalCount > len(firstPage.Episodes))
				initSnap := slices.Clone(eps)
				launchedPlay = true
				a.post(func() {
					if !a.pluginAlive(p) || p.player != pl || pl.detailGen != gen {
						return
					}
					pl.episodes = initSnap
					pick := pluginMatchEpisodeIndex(initSnap, pl.wantEpToken, pl.wantEpNum)
					pl.epIdx = pick
					pl.epGroup = max(0, pick) / pluginPlayerEpisodeGroupSize
					tok := pl.currentEpisodeToken()
					if tok == "" && len(pl.episodes) > 0 {
						pl.epIdx = 0
						pl.epGroup = 0
						tok = strings.TrimSpace(pl.episodes[0].Token)
					}
					if tok == "" {
						pl.errMsg = "暂无可播放的剧集源"
						return
					}
					if !a.dmHidden(p.mode()) && !pl.dmLoaded && !pl.dmLoading && p.hasCap(plugin.CapDanmaku) {
						a.pluginEnsureDanmakuFor(p, pl)
					}
					a.pluginResolveAndPlay(p, pl, tok, pl.wantProviderID, pl.resume)
				})
			} else {
				needFullFetch = true
			}
		} else {
			needFullFetch = true
		}

		if needFullFetch {
			fullEps, ferr := inst.AllEpisodes(ctx, variantID)
			if (ferr != nil || len(fullEps) == 0) && len(eps) == 0 && ctx.Err() == nil {
				if page, perr := inst.Episodes(ctx, variantID, 0, 100); perr == nil && len(page.Episodes) > 0 {
					fullEps = page.Episodes
					ferr = nil
				}
			}
			if ferr == nil && len(fullEps) > 0 {
				eps = fullEps
				epsErr = nil
			} else if len(eps) == 0 {
				epsErr = ferr
			}
		}

		dres := <-detailCh
		detail, detailErr := dres.detail, dres.err

		a.post(func() {
			if !a.pluginAlive(p) || p.player != pl || pl.detailGen != gen {
				return
			}
			pl.detailLoading = false
			if detailErr != nil && len(eps) == 0 {
				pl.detailErr = detailErr.Error()
				return
			}
			pl.detailLoaded = true
			pl.detailErr = ""
			rawDetail := detail
			if detailErr == nil {
				if detail.Card.ID == "" {
					detail.Card.ID = pl.card.ID
				}
				if detail.Card.Title == "" {
					detail.Card.Title = pl.card.Title
				}
				if detail.Card.PosterURL == "" {
					detail.Card.PosterURL = pl.card.PosterURL
				}
				if detail.Card.ContentKind == "" {
					detail.Card.ContentKind = pl.card.ContentKind
				}
				pl.detail = detail
				pl.card = detail.Card
			}
			if detailErr == nil && (detail.Card.ContentKind == plugin.ContentKindGallery || len(detail.Images) > 0) && len(eps) == 0 {
				for i := len(p.stack) - 1; i >= 0; i-- {
					if p.stack[i] != nil && p.stack[i].kind == pluginPagePlayer && p.stack[i].player == pl {
						pl.releasePlayer()
						pl.detailGen++
						pl.dmGen++
						p.player = nil
						card := detail.Card
						card.Remarks = pluginFirstNonEmpty(card.Remarks, pl.card.Remarks)
						card.Description = pluginFirstNonEmpty(detail.Description, card.Description, pl.card.Description)
						d := detail
						g := &pluginGallery{
							card:   card,
							images: detail.Images,
							detail: &d,
						}
						if len(detail.Images) == 0 {
							g.err = tl("这个图文已经没有图片了")
						}
						p.stack[i] = &pluginPage{
							kind:    pluginPageGallery,
							title:   pluginFirstNonEmpty(detail.Card.Title, detail.Card.ID),
							gallery: g,
						}
						return
					}
				}
			}
			if epsErr == nil && len(eps) > 0 {
				activeTok := pl.currentEpisodeToken()
				activeNum := pl.currentEpisodeNum()
				pl.episodes = eps
				pick := pluginMatchEpisodeIndex(eps, pluginFirstNonEmpty(activeTok, pl.wantEpToken), max(activeNum, pl.wantEpNum))
				pl.epIdx = pick
				pl.epGroup = max(0, pick) / pluginPlayerEpisodeGroupSize
			}
			if detailErr == nil && detail.Card.ContentKind == plugin.ContentKindGallery && len(pl.episodes) == 0 && !launchedPlay && pl.wantEpToken == "" {
				if a.pluginHandoffPlayerToGallery(p, pl, rawDetail) {
					return
				}
			}
			if startPlayback && !launchedPlay {
				tok := pl.currentEpisodeToken()
				if tok == "" && len(pl.episodes) > 0 {
					pl.epIdx = 0
					pl.epGroup = 0
					tok = strings.TrimSpace(pl.episodes[0].Token)
				}
				if tok == "" {
					pl.errMsg = "暂无可播放的剧集源"
					return
				}
				if !a.dmHidden(p.mode()) && !pl.dmLoaded && !pl.dmLoading && p.hasCap(plugin.CapDanmaku) {
					a.pluginEnsureDanmakuFor(p, pl)
				}
				a.pluginResolveAndPlay(p, pl, tok, pl.wantProviderID, pl.resume)
			} else if !a.dmHidden(p.mode()) && !pl.dmLoaded && !pl.dmLoading && (pl.pl.vp != nil || pl.currentEpisodeID() != "") && p.hasCap(plugin.CapDanmaku) {
				a.pluginEnsureDanmakuFor(p, pl)
			}
		})
	}()
}

// pluginHandoffPlayerToGallery replaces the active player page with a gallery
// page when a URL-opened work resolves as ContentKindGallery without episodes.
func (a *app) pluginHandoffPlayerToGallery(p *pluginApp, pl *pluginPlayer, detail plugin.WorkDetail) bool {
	if p == nil || pl == nil {
		return false
	}
	top := p.top()
	if top == nil || top.kind != pluginPagePlayer || top.player != pl {
		return false
	}
	card := pl.card
	pl.releasePlayer()
	pl.detailGen++
	pl.dmGen++
	p.player = nil
	a.dropPicture(p.mode())

	g := &pluginGallery{card: card}
	g.applyDetail(pluginIsSocialFeed(p), detail)
	pg := &pluginPage{
		kind:    pluginPageGallery,
		title:   pluginFirstNonEmpty(g.card.Title, g.card.ID),
		gallery: g,
	}
	p.stack[len(p.stack)-1] = pg
	return true
}

func pluginMatchEpisodeIndex(eps []plugin.EpisodeItem, wantToken string, wantNum int) int {
	if len(eps) == 0 {
		return -1
	}
	if tok := strings.TrimSpace(wantToken); tok != "" {
		for i, ep := range eps {
			if strings.TrimSpace(ep.Token) == tok {
				return i
			}
		}
	}
	if wantNum > 0 {
		for i, ep := range eps {
			if ep.Number == wantNum {
				return i
			}
		}
		if wantNum-1 < len(eps) {
			return wantNum - 1
		}
	}
	return 0
}

func (a *app) pluginResolveAndPlay(p *pluginApp, pl *pluginPlayer, episodeToken, preferredProviderID string, resume time.Duration) {
	tok := strings.TrimSpace(episodeToken)
	if p == nil || p.inst == nil || pl == nil || tok == "" {
		return
	}
	if pl.cancel != nil {
		pl.cancel()
		pl.cancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	pl.cancel = cancel
	pl.loading = true
	pl.loadGen++
	pl.errMsg = ""
	pl.status = fmt.Sprintf("正在解析 %s 播放线路…", p.displayLabel())

	gen := pl.loadGen
	pauseOnOpen := a.pauseOnOpen()
	inst := p.inst
	native := a.win != nil && media.NativeAvailable
	isAudioCard := pl.isAudioCard()
	pref := strings.TrimSpace(preferredProviderID)
	autoLine := a.dramaAutoLine()

	go func() {
		tried := map[string]bool{}
		rctx, rcancel := context.WithTimeout(ctx, pluginRequestTimeout)
		stream, err := inst.ResolvePlayable(rctx, tok, pref)
		if err == nil && len(stream.Lines) == 0 {
			if epRes, rerr := inst.ResolveEpisode(rctx, tok); rerr == nil && len(epRes.Lines) > 0 {
				stream.Lines = epRes.Lines
				if stream.NextEpisodeToken == "" {
					stream.NextEpisodeToken = epRes.NextEpisodeToken
				}
			}
		}
		rcancel()

		var mediaPlayers players
		if err == nil {
			if strings.TrimSpace(stream.StreamURL) == "" {
				err = errors.New("未解析到有效视频流地址")
			} else {
				mc := inst.MediaClient()
				opts := media.StreamOptions{
					Headers:   stream.Headers,
					Client:    mc,
					FilterAds: !stream.IsLiveStream() && !isAudioCard,
				}
				primary := plugin.LineOption{URL: stream.StreamURL, URLKind: stream.URLKind}
				for _, line := range stream.Lines {
					if line.URL == primary.URL {
						primary.BackupURLs = line.BackupURLs
						break
					}
				}
				mediaPlayers, stream.StreamURL, err = a.openPluginLine(ctx, primary, stream.IsLiveStream(), isAudioCard, opts, native)
				// A live or audio stream tries its other lines as before; a
				// 影视 one each of them once, while 自动换线路 is on (#1064).
				liveOrAudio := stream.IsLiveStream() || isAudioCard
				if err != nil && ctx.Err() == nil && len(stream.Lines) > 0 && (autoLine || liveOrAudio) {
					triedURL := strings.TrimSpace(stream.StreamURL)
					triedProv := strings.TrimSpace(stream.ProviderID)
					triedLbl := strings.TrimSpace(stream.Label)
					maxAttempts := len(stream.Lines)
					if liveOrAudio {
						maxAttempts = 6
					}
					attempts := 0
					for _, ln := range stream.Lines {
						if ctx.Err() != nil || attempts >= maxAttempts {
							break
						}
						if triedProv != "" && strings.EqualFold(strings.TrimSpace(ln.ProviderID), triedProv) && ln.ResolveRequired {
							if triedLbl == "" || strings.TrimSpace(ln.Label) == "" || strings.EqualFold(strings.TrimSpace(ln.Label), triedLbl) {
								tried[pluginLineKey(ln)] = true
								continue
							}
						}
						label := pluginLineOptionLabel(ln)
						a.post(func() {
							if a.pluginAlive(p) && p.player == pl && pl.loadGen == gen {
								pl.status = autoLineStatus(label)
							}
						})
						cand := ln
						if ln.ResolveRequired {
							ticket := strings.TrimPrefix(strings.TrimSpace(ln.URL), "resolve://")
							if ticket == "" {
								continue
							}
							attempts++
							tried[pluginLineKey(ln)] = true
							lctx, lcancel := context.WithTimeout(ctx, pluginRequestTimeout)
							resolved, rerr := inst.ResolveLine(lctx, ticket)
							lcancel()
							if rerr != nil || strings.TrimSpace(resolved.URL) == "" {
								continue
							}
							if resolved.ProviderID == "" {
								resolved.ProviderID = ln.ProviderID
							}
							if resolved.Label == "" {
								resolved.Label = ln.Label
							}
							cand = resolved
						} else {
							if strings.TrimSpace(cand.URL) == triedURL {
								tried[pluginLineKey(ln)] = true
							}
							if strings.TrimSpace(cand.URL) == "" || strings.TrimSpace(cand.URL) == triedURL {
								continue
							}
							attempts++
							tried[pluginLineKey(ln)] = true
						}
						cand.URLKind = pluginFirstNonEmpty(cand.URLKind, stream.URLKind)
						candLive := stream.IsLiveStream() || cand.IsLiveStream()
						candOpts := opts
						candOpts.FilterAds = !candLive && !isAudioCard
						candPl, openedURL, cerr := a.openPluginLine(ctx, cand, candLive, isAudioCard, candOpts, native)
						if cerr == nil {
							mediaPlayers = candPl
							err = nil
							stream.StreamURL = openedURL
							if cand.URLKind != "" {
								stream.URLKind = cand.URLKind
							}
							if candLive {
								stream.IsLive = true
							}
							if cand.ProviderID != "" {
								stream.ProviderID = cand.ProviderID
							}
							if lbl := pluginLineOptionLabel(cand); lbl != "" {
								stream.Label = lbl
							}
							break
						}
					}
				}
			}
		}

		a.post(func() {
			if !a.pluginAlive(p) || p.player != pl || pl.loadGen != gen || ctx.Err() != nil {
				mediaPlayers.close()
				cancel()
				return
			}
			pl.loading = false
			pl.cancel = nil
			pl.status = ""
			cancel()

			enriched := p.enrichLines(stream.Lines)
			if len(enriched) > 0 {
				pl.lines = enriched
			}
			pl.autoTried = tried
			if err != nil {
				mediaPlayers.close()
				pl.errMsg = err.Error()
				if autoLine && len(tried) > 1 && !stream.IsLiveStream() && !isAudioCard {
					pl.errMsg = allLinesTried(len(tried), err.Error())
				}
				return
			}
			pl.watch = pictureWatch{}

			pl.stream = stream
			if len(pl.lines) > 0 {
				pl.stream.Lines = pl.lines
			}
			if stream.ProviderID != "" {
				pl.wantProviderID = stream.ProviderID
			}
			for _, ln := range pl.lines {
				if pluginIsLineActive(pl, ln) && len(ln.BackupURLs) == 0 {
					pl.cacheResolvedLine(pluginLineKey(ln), plugin.LineOption{
						ID:         ln.ID,
						ProviderID: stream.ProviderID,
						Label:      pluginFirstNonEmpty(stream.Label, ln.Label),
						URL:        stream.StreamURL,
						URLKind:    stream.URLKind,
					})
					break
				}
			}
			if pref != "" && !pluginStreamMatchesPreference(stream, pref) {
				a.toast = "所选线路暂不可用，已自动切换备用线路"
			}
			pl.pl = mediaPlayers
			pl.errMsg = ""
			pl.finished = false
			pl.stopReported = false
			if pl.knownDur == 0 && stream.DurationSec > 0 {
				pl.knownDur = pluginSecDuration(stream.DurationSec)
			}

			var startPos time.Duration
			if pl.isLive() {
				pl.lastAt = 0
				pl.resume = 0
			} else {
				startPos = max(0, resume)
				if startPos <= 0 && stream.ResumePositionSec > 5 {
					startPos = pluginSecDuration(stream.ResumePositionSec)
				}
				dur := pl.duration()
				if dur > 2*time.Second && startPos >= dur-time.Second {
					startPos = 0
				}
				startPos = a.dramaStart(&pl.skip, startPos == 0 && !pl.isAudioStage(), startPos, dur)
				pl.applySpeed(a.rateOf(p.mode()))
				if startPos > 0 {
					pl.seekMedia(startPos)
				} else {
					pl.lastAt = 0
					pl.resume = 0
				}
			}
			volumeNow.Store(a.loudness())
			pl.paused = pauseOnOpen()
			if pl.paused {
				pl.pauseMedia()
			} else {
				pl.playMedia(a.sound(p.mode()))
			}

			a.pluginInitStreamTracks(p, pl, stream)
			pl.lastProgressSentAt = a.clockNow()
			a.pluginEmitPlayProgress(p, pl, plugin.PlayEventStart, startPos, pl.duration(), pl.paused)

			if !a.dmHidden(p.mode()) && !pl.dmLoaded && !pl.dmLoading && p.hasCap(plugin.CapDanmaku) {
				a.pluginEnsureDanmakuFor(p, pl)
			}
			a.pluginCheckpointFor(p, true)
		})
	}()
}

// pluginSelectLine plays the line the user picked, which starts a new round
// of 自动换线路 (#1064).
func (a *app) pluginSelectLine(p *pluginApp, pl *pluginPlayer, line plugin.LineOption) {
	if p == nil || pl == nil {
		return
	}
	pl.autoTried = nil
	a.pluginSwitchLine(p, pl, line, false)
}

// pluginAutoNextLine plays the next line of the round once the line with key
// failed or showed no picture. It reports false when 自动换线路 is off or
// every line was tried (#1064).
func (a *app) pluginAutoNextLine(p *pluginApp, pl *pluginPlayer, key string) bool {
	if !a.dramaAutoLine() || len(pl.lines) < 2 {
		return false
	}
	if pl.autoTried == nil {
		pl.autoTried = map[string]bool{}
	}
	pl.autoTried[key] = true
	cur := slices.IndexFunc(pl.lines, func(l plugin.LineOption) bool { return pluginLineKey(l) == key })
	next := nextLine(len(pl.lines), cur, func(i int) bool { return pl.autoTried[pluginLineKey(pl.lines[i])] })
	if next < 0 {
		return false
	}
	l := pl.lines[next]
	a.pluginSwitchLine(p, pl, l, true)
	pl.status = autoLineStatus(pluginLineOptionLabel(l))
	return true
}

// pluginActiveLineKey is the key of the line playing, "" when none is.
func pluginActiveLineKey(pl *pluginPlayer) string {
	for _, l := range pl.lines {
		if pluginIsLineActive(pl, l) {
			return pluginLineKey(l)
		}
	}
	return ""
}

// pluginSwitchLine opens line, keeping the video playing until it does. A
// line that fails, on its own or in a round of 自动换线路 (auto), gives
// way to the round's next line.
func (a *app) pluginSwitchLine(p *pluginApp, pl *pluginPlayer, line plugin.LineOption, auto bool) {
	lineKey := pluginLineKey(line)
	if pl.switchingLineKey == "" && pluginIsLineActive(pl, line) && pl.pl.vp != nil && pl.pl.vp.Err() == nil && pl.errMsg == "" && !pl.loading {
		return
	}
	if pl.switchingLineKey != "" && pl.switchingLineKey == lineKey && pl.loading {
		return
	}

	hadHealthyVideo := pl.pl.vp != nil && pl.pl.vp.Err() == nil
	wasPaused := hadHealthyVideo && pl.paused
	fallbackPos := pl.currentPos()
	if fallbackPos <= 0 {
		fallbackPos = pl.resume
	}
	tok := pl.currentEpisodeToken()
	lbl := pluginLineOptionLabel(line)

	if !hadHealthyVideo {
		pl.releasePlayer()
	} else if pl.cancel != nil {
		pl.cancel()
		pl.cancel = nil
	}

	pl.wantProviderID = strings.TrimSpace(line.ProviderID)
	if pl.wantProviderID != "" {
		p.preferredProviderID = pl.wantProviderID
	}
	pl.autoRetried = false
	pl.switchingLineKey = lineKey
	ctx, cancel := context.WithCancel(context.Background())
	pl.cancel = cancel
	pl.loading = true
	pl.loadGen++
	pl.errMsg = ""
	pl.status = fmt.Sprintf("正在切换 %s…", lbl)

	gen := pl.loadGen
	pauseOnOpen := a.pauseOnOpen()
	native := a.win != nil && media.NativeAvailable
	isAudioCard := pl.isAudioCard()
	wasLive := pl.isLive()
	streamKind := pl.stream.URLKind
	inst := p.inst
	var mc *http.Client
	if inst != nil {
		mc = inst.MediaClient()
	}
	headers := pl.stream.Headers
	cachedOpt, hasCached := pl.lookupCachedLine(lineKey)

	pref := pl.wantProviderID
	if pref != "" {
		shared := 0
		for _, opt := range pl.lines {
			if strings.EqualFold(strings.TrimSpace(opt.ProviderID), pref) {
				shared++
			}
		}
		if shared > 1 {
			pref = pluginFirstNonEmpty(line.ID, line.Label, pref)
		}
	}

	go func() {
		var (
			targetLine  = line
			newLines    []plugin.LineOption
			cacheTicket bool
			err         error
		)

		switch {
		case hasCached:
			targetLine = cachedOpt
			if targetLine.ProviderID == "" {
				targetLine.ProviderID = line.ProviderID
			}
			if targetLine.Label == "" {
				targetLine.Label = lbl
			}
		case !line.ResolveRequired && strings.TrimSpace(line.URL) != "":
			targetLine.URL = strings.TrimSpace(line.URL)
		case line.ResolveRequired && strings.TrimSpace(line.URL) != "" && inst != nil:
			ticket := strings.TrimPrefix(strings.TrimSpace(line.URL), "resolve://")
			rctx, rcancel := context.WithTimeout(ctx, pluginRequestTimeout)
			resolved, rerr := inst.ResolveLine(rctx, ticket)
			if errors.Is(rerr, plugin.ErrUnsupported) && tok != "" {
				stream, perr := inst.ResolvePlayable(rctx, tok, pref)
				if perr == nil {
					resolved = plugin.LineOption{
						ID:             line.ID,
						ProviderID:     pluginFirstNonEmpty(stream.ProviderID, line.ProviderID),
						Label:          pluginFirstNonEmpty(stream.Label, lbl),
						URL:            stream.StreamURL,
						URLKind:        stream.URLKind,
						PreviewSprites: stream.EffectivePreviewSprites(),
					}
					newLines = stream.Lines
					rerr = nil
				} else {
					rerr = perr
				}
			} else if rerr != nil && ctx.Err() == nil && tok != "" && strings.Contains(strings.ToLower(rerr.Error()), "ticket") {
				if epRes, eerr := inst.ResolveEpisode(rctx, tok); eerr == nil && len(epRes.Lines) > 0 {
					newLines = epRes.Lines
					for _, fresh := range epRes.Lines {
						if pluginLineKey(fresh) == lineKey && strings.TrimSpace(fresh.URL) != "" {
							ftk := strings.TrimPrefix(strings.TrimSpace(fresh.URL), "resolve://")
							if ftk != "" && ftk != ticket {
								resolved, rerr = inst.ResolveLine(rctx, ftk)
							}
							break
						}
					}
				}
			}
			rcancel()
			if rerr != nil {
				err = rerr
			} else {
				if resolved.ID == "" {
					resolved.ID = line.ID
				}
				if resolved.ProviderID == "" {
					resolved.ProviderID = line.ProviderID
				}
				if resolved.Label == "" {
					resolved.Label = lbl
				}
				targetLine = resolved
				cacheTicket = true
			}
		case tok != "" && inst != nil:
			rctx, rcancel := context.WithTimeout(ctx, pluginRequestTimeout)
			stream, perr := inst.ResolvePlayable(rctx, tok, pref)
			rcancel()
			if perr != nil {
				err = perr
			} else {
				targetLine = plugin.LineOption{
					ID:             line.ID,
					ProviderID:     pluginFirstNonEmpty(stream.ProviderID, line.ProviderID),
					Label:          pluginFirstNonEmpty(stream.Label, lbl),
					URL:            stream.StreamURL,
					URLKind:        stream.URLKind,
					PreviewSprites: stream.EffectivePreviewSprites(),
				}
				if len(stream.Headers) > 0 {
					headers = stream.Headers
				}
				newLines = stream.Lines
			}
		default:
			err = errors.New("未解析到有效视频流地址")
		}

		var mediaPlayers players
		rawURL := strings.TrimSpace(targetLine.URL)
		targetLine.URLKind = pluginFirstNonEmpty(targetLine.URLKind, streamKind)
		targetLive := wasLive || targetLine.IsLiveStream()
		if err == nil {
			if rawURL == "" {
				err = errors.New("未解析到有效视频流地址")
			} else {
				targetLine.URL = rawURL
				mediaPlayers, rawURL, err = a.openPluginLine(ctx, targetLine, targetLive, isAudioCard, media.StreamOptions{Headers: headers, Client: mc, FilterAds: !targetLive && !isAudioCard}, native)
			}
		}

		a.post(func() {
			if !a.pluginAlive(p) || p.player != pl || pl.loadGen != gen || ctx.Err() != nil {
				mediaPlayers.close()
				cancel()
				return
			}
			pl.loading = false
			pl.cancel = nil
			pl.status = ""
			pl.switchingLineKey = ""
			cancel()

			if len(newLines) > 0 {
				if enriched := p.enrichLines(newLines); len(enriched) > 0 {
					pl.lines = enriched
				}
			}
			if err != nil {
				mediaPlayers.close()
				if pl.failedLines == nil {
					pl.failedLines = map[string]bool{}
				}
				pl.failedLines[lineKey] = true
				playing := pl.pl.vp != nil && pl.pl.vp.Err() == nil
				if (auto || !playing) && a.pluginAutoNextLine(p, pl, lineKey) {
					return
				}
				switch {
				case playing && !auto:
					if pl.stream.ProviderID != "" {
						pl.wantProviderID = pl.stream.ProviderID
					}
					a.toast = tl(fmt.Sprintf("%s 暂不可用", lbl))
				case a.dramaAutoLine() && len(pl.autoTried) > 1:
					// The round is over: stop on its error, not on a line
					// that showed nothing.
					pl.releasePlayer()
					pl.errMsg = allLinesTried(len(pl.autoTried), err.Error())
				default:
					pl.releasePlayer()
					pl.errMsg = err.Error()
				}
				return
			}

			if cacheTicket {
				pl.cacheResolvedLine(lineKey, targetLine)
			}
			if pl.failedLines != nil {
				delete(pl.failedLines, lineKey)
			}

			swapPos := fallbackPos
			keepAliveVideo := pl.pl.vp != nil && pl.pl.vp.Err() == nil
			if keepAliveVideo {
				if cur := pl.currentPos(); cur > 0 {
					swapPos = cur
				}
				wasPaused = pl.paused
			}
			pl.pl.close()
			pl.pl = mediaPlayers
			pl.watch = pictureWatch{}

			pl.stream.StreamURL = rawURL
			if targetLine.URLKind != "" {
				pl.stream.URLKind = targetLine.URLKind
			}
			if targetLive {
				pl.stream.IsLive = true
			}
			pl.stream.ProviderID = targetLine.ProviderID
			pl.stream.Label = pluginLineOptionLabel(targetLine)
			if len(headers) > 0 {
				pl.stream.Headers = headers
			}
			if targetLine.ProviderID != "" {
				pl.wantProviderID = targetLine.ProviderID
			}
			if len(targetLine.Subtitles) > 0 {
				pl.stream.Subtitles = targetLine.Subtitles
			}
			if len(targetLine.AudioTracks) > 0 {
				pl.stream.AudioTracks = targetLine.AudioTracks
			}
			if targetLine.PlaySessionID != "" {
				pl.stream.PlaySessionID = targetLine.PlaySessionID
			}
			if targetLine.MediaSourceID != "" {
				pl.stream.MediaSourceID = targetLine.MediaSourceID
			}
			if ps := targetLine.EffectivePreviewSprites(); ps != nil {
				pl.stream.PreviewSprites = ps
				a.pluginInitSeekPreview(p, pl, pl.stream)
			}
			pl.errMsg = ""
			pl.finished = false
			a.pluginSyncMKVTracks(p, pl)

			if pl.isLive() {
				pl.lastAt = 0
				pl.resume = 0
			} else {
				if dur := pl.duration(); dur > 2*time.Second && swapPos >= dur-time.Second {
					swapPos = 0
				}
				pl.applySpeed(a.rateOf(p.mode()))
				if swapPos > 0 {
					pl.seekMedia(swapPos)
				}
			}
			volumeNow.Store(a.loudness())
			if keepAliveVideo {
				pl.paused = wasPaused
			} else {
				pl.paused = pauseOnOpen()
			}
			if pl.paused {
				pl.pauseMedia()
			} else {
				pl.playMedia(a.sound(p.mode()))
			}
			if !a.dmHidden(p.mode()) && !pl.dmLoaded && !pl.dmLoading && p.hasCap(plugin.CapDanmaku) {
				a.pluginEnsureDanmakuFor(p, pl)
			}
			a.pluginCheckpointFor(p, true)
		})
	}()
}

func pluginStreamMatchesPreference(stream plugin.ResolvedStream, pref string) bool {
	pref = strings.TrimSpace(pref)
	if pref == "" {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(stream.ProviderID), pref) || strings.EqualFold(strings.TrimSpace(stream.Label), pref) {
		return true
	}
	for _, ln := range stream.Lines {
		if strings.EqualFold(strings.TrimSpace(ln.ID), pref) &&
			strings.EqualFold(strings.TrimSpace(ln.ProviderID), strings.TrimSpace(stream.ProviderID)) &&
			(strings.TrimSpace(ln.Label) == "" || strings.TrimSpace(stream.Label) == "" || strings.EqualFold(strings.TrimSpace(ln.Label), strings.TrimSpace(stream.Label))) {
			return true
		}
	}
	return false
}

func (a *app) pluginRetryPlayback(p *pluginApp, pl *pluginPlayer) {
	if p == nil || pl == nil {
		return
	}
	if pl.detailErr != "" && !pl.detailLoaded && pl.currentEpisodeToken() == "" {
		a.pluginLoadDetailAndEpisodes(p, pl, true)
		return
	}
	pos := pl.resume
	if pl.pl.vp != nil {
		pos = pl.currentPos()
	}
	tok := pl.currentEpisodeToken()
	if tok == "" {
		a.pluginLoadDetailAndEpisodes(p, pl, true)
		return
	}
	pl.releasePlayer()
	pl.autoRetried = false
	pl.errMsg = ""
	a.pluginResolveAndPlay(p, pl, tok, pl.wantProviderID, pos)
}

func (a *app) pluginEnsureDanmakuFor(p *pluginApp, pl *pluginPlayer) {
	if p == nil || pl == nil || a.dmHidden(p.mode()) || pl.dmLoaded || pl.dmLoading || !p.hasCap(plugin.CapDanmaku) {
		return
	}
	epID := pl.currentEpisodeID()
	if epID == "" {
		return
	}
	a.pluginLoadDanmaku(p, pl, epID)
}

func appendPluginDanmakuBullets(dst []dmBullet, items []plugin.DanmakuItem, seq *uint64) []dmBullet {
	for _, it := range items {
		txt := strings.TrimSpace(it.Text)
		if txt == "" || it.TimeMs < 0 {
			continue
		}
		mode := dmModeScroll
		switch it.Mode {
		case 4:
			mode = dmModeBottom
		case 5:
			mode = dmModeTop
		}
		*seq++
		dst = append(dst, dmBullet{
			At:    time.Duration(it.TimeMs * float64(time.Millisecond)),
			Text:  txt,
			Color: it.Color,
			Mode:  mode,
			Seq:   *seq,
		})
	}
	slices.SortFunc(dst, func(a, b dmBullet) int {
		return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Seq, b.Seq))
	})
	return dst
}

func (a *app) pluginLoadDanmaku(p *pluginApp, pl *pluginPlayer, episodeID string) {
	if p == nil || p.inst == nil || pl == nil || strings.TrimSpace(episodeID) == "" || !p.hasCap(plugin.CapDanmaku) {
		return
	}
	pl.dmGen++
	pl.dmLoading = true
	pl.dmErr = ""
	gen := pl.dmGen
	inst := p.inst
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		var (
			merged   []dmBullet
			seq      uint64
			streamed bool
			items    []plugin.DanmakuItem
			err      error
		)
		if streamer, ok := inst.(plugin.DanmakuStreamer); ok {
			items, err = streamer.DanmakuStream(ctx, episodeID, func(batch []plugin.DanmakuItem) {
				if len(batch) == 0 {
					return
				}
				streamed = true
				merged = appendPluginDanmakuBullets(merged, batch, &seq)
				snap := slices.Clone(merged)
				a.post(func() {
					if !a.pluginAlive(p) || p.player != pl || pl.dmGen != gen {
						return
					}
					pl.danmaku = snap
				})
			})
		} else {
			items, err = inst.Danmaku(ctx, episodeID)
		}
		cancel()
		if err == nil && !streamed && len(items) > 0 {
			merged = appendPluginDanmakuBullets(make([]dmBullet, 0, len(items)), items, &seq)
		}
		finalBullets := slices.Clone(merged)
		wasStreamed := streamed
		a.post(func() {
			if !a.pluginAlive(p) || p.player != pl || pl.dmGen != gen {
				return
			}
			pl.dmLoading = false
			pl.dmLoaded = true
			if err != nil && len(finalBullets) == 0 {
				pl.dmErr = err.Error()
				return
			}
			pl.dmErr = ""
			pl.danmaku = finalBullets
			if !wasStreamed {
				pl.dm = dmField{}
			}
		})
	}()
}

func (a *app) pluginFly(p *pluginApp, pl *pluginPlayer, w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
	if p == nil || pl == nil {
		return nil, seekPollEvery
	}
	if pl.seeking && pl.isSeeking() {
		flying, _ := flyDanmakuBullets(a, &pl.dm, pl.danmaku, pl.seekTo, w, h, dmPointer{})
		return flying, seekPollEvery
	}
	sp := a.rateOf(p.mode())
	t := pl.at() - time.Duration(float64(late)*sp)
	flying, next := flyDanmakuBullets(a, &pl.dm, pl.danmaku, t, w, h, pt)
	if next > 0 && sp > 0 {
		next = time.Duration(float64(next) / sp)
	}
	return flying, next
}

func (a *app) pluginTick(p *pluginApp, pl *pluginPlayer, at, dur time.Duration) {
	if p == nil || pl == nil || pl.pl.vp == nil {
		return
	}
	if verr := pl.pl.vp.Err(); verr != nil && !errors.Is(verr, io.EOF) && !pl.loading {
		if !pl.autoRetried {
			// A CDN can also fail after the player has opened the primary.
			for _, l := range pl.lines {
				if l.URL == pl.stream.StreamURL && len(l.BackupURLs) > 0 {
					l.URL, l.BackupURLs = l.BackupURLs[0], l.BackupURLs[1:]
					a.pluginSwitchLine(p, pl, l, true)
					pl.autoRetried = true
					return
				}
			}
		}
		if !pl.autoRetried {
			pl.autoRetried = true
			if a.pluginAutoNextLine(p, pl, pluginActiveLineKey(pl)) {
				return
			}
		}
	}
	// A 影视 line that plays dramaLineWait with no picture gives way to the
	// next (#1064).
	if !pl.loading && !pl.isLive() && a.dramaAutoLine() && pl.watch.stalled(a.clockNow(), pl.pl.vp, pl.paused) {
		if a.pluginAutoNextLine(p, pl, pluginActiveLineKey(pl)) {
			return
		}
		if len(pl.autoTried) > 1 {
			pl.releasePlayer()
			pl.errMsg = allLinesTried(len(pl.autoTried), "都没有画面")
			return
		}
	}
	if pl.seeking {
		if pl.isSeeking() {
			return
		}
		pl.seeking = false
		pl.lastAt = at
		return
	}
	if intro := a.takeDramaIntro(&pl.skip, at, dur); intro > 0 {
		pl.seekMedia(intro)
		return
	}
	if pl.paused || pl.finished {
		return
	}
	skipOutro := pl.skip.inOutro(at, dur) && pl.canNext() && !pl.isLive() && !pl.isAudioStage()
	if skipOutro || pl.ended(at, dur) {
		if skipOutro {
			a.toast = "已跳过片尾，播放下一集"
		}
		a.pluginFinish(p, pl)
		return
	}
	if pluginIsWaterfall(p) && !pl.preloadedNext && at >= time.Second && !pl.loading && pl.pl.vp.Playing() {
		a.pluginPreloadNextNote(p, pl)
	}
	if len(pl.mkvAudioTracks) == 0 && len(pl.mkvSubTracks) == 0 {
		a.pluginSyncMKVTracks(p, pl)
	}
	pl.lastAt = at
	pl.resume = at
	a.pluginCheckpointFor(p, false)
	if !pl.isLive() {
		now := a.clockNow()
		if pl.lastProgressSentAt.IsZero() || now.Sub(pl.lastProgressSentAt) >= pluginPlayProgressInterval {
			pl.lastProgressSentAt = now
			a.pluginEmitPlayProgress(p, pl, plugin.PlayEventProgress, at, dur, false)
		}
	}
}

// pluginFinish ends the episode playing: the next one plays, or it stops at
// the end. Playback reaching the end calls it, and so does a seek that runs
// into the end (#739).
func (a *app) pluginFinish(p *pluginApp, pl *pluginPlayer) {
	pl.finished = true
	a.pluginCheckpointFor(p, true)
	if !pl.stopReported {
		pl.stopReported = true
		a.pluginEmitPlayProgress(p, pl, plugin.PlayEventStop, pl.currentPos(), pl.duration(), true)
	}
	if len(pl.episodes) > 1 && pl.epIdx >= 0 && pl.epIdx+1 < len(pl.episodes) {
		nextIdx := pl.epIdx + 1
		a.post(func() {
			if a.pluginAlive(p) && p.player == pl && pl.epIdx+1 == nextIdx {
				a.pluginPlayEpisodeFor(p, nextIdx)
			}
		})
	} else if len(pl.episodes) == 0 && strings.TrimSpace(pl.stream.NextEpisodeToken) != "" {
		nextTok := strings.TrimSpace(pl.stream.NextEpisodeToken)
		a.post(func() {
			if a.pluginAlive(p) && p.player == pl {
				pl.wantEpID = ""
				pl.wantEpToken = nextTok
				pl.wantEpNum++
				pl.resetEpisodeLinesState()
				pl.dmLoaded, pl.dmLoading, pl.danmaku, pl.dm = false, false, nil, dmField{}
				a.pluginResolveAndPlay(p, pl, nextTok, pl.wantProviderID, 0)
			}
		})
	} else {
		pl.paused = true
		pl.pauseMedia()
	}
}

func (a *app) pluginHandoffFor(p *pluginApp) {
	if p == nil || p.player == nil {
		return
	}
	pl := p.player
	streamURL := strings.TrimSpace(pl.stream.StreamURL)
	if streamURL == "" {
		a.toast = "当前还没有可移交的播放地址"
		return
	}
	title := pluginFirstNonEmpty(pl.detail.Card.Title, pl.card.Title, pl.card.ID)
	if epTitle := pl.currentEpisodeTitle(); epTitle != "" {
		title += " " + epTitle
	}
	var mc *http.Client
	if p.inst != nil {
		mc = p.inst.MediaClient()
	}
	a.extHandoff(extStream{
		url:   streamURL,
		opts:  media.StreamOptions{Headers: pl.stream.Headers, Client: mc, FilterAds: !pl.isLive()},
		title: title,
		at:    pl.at(),
	}, func() {
		if !pl.paused {
			a.pluginTogglePlayFor(p)
		}
	})
}

func (a *app) pluginSideLines(p *pluginApp, pl *pluginPlayer) func() []sideOption {
	if p == nil || pl == nil || len(pl.lines) == 0 {
		return nil
	}
	return func() []sideOption {
		out := make([]sideOption, 0, len(pl.lines))
		for _, line := range pl.lines {
			l := line
			out = append(out, sideOption{
				label: pluginLineOptionLabel(l),
				on:    pluginIsLineSelected(pl, l),
				pick:  func() { a.pluginSelectLine(p, pl, l) },
			})
		}
		return out
	}
}

func (a *app) pluginSideEpisodes(p *pluginApp, pl *pluginPlayer) func() []sideOption {
	if p == nil || pl == nil || len(pl.episodes) <= 1 {
		return nil
	}
	return func() []sideOption {
		labels := make([]string, len(pl.episodes))
		for i, ep := range pl.episodes {
			labels[i] = pluginEpisodeLabel(ep, i)
		}
		return sideOptions(labels, pl.epIdx, func(idx int) { a.pluginPlayEpisodeFor(p, idx) })
	}
}

func (a *app) pluginPlayerView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	if p == nil {
		return
	}
	pl := p.player
	if pl == nil && pg != nil {
		pl = pg.player
		p.player = pl
	}
	if pl == nil {
		return
	}

	prefix := "pl-" + p.id
	winW, winH := a.roomSize(c)
	if !pl.drawerInit {
		pl.drawerOpen = pl.drawerFull.start(a.theater, winW >= pluginPlayerDrawerDefaultMinW)
		pl.drawerInit = true
	}
	pl.drawerFull.follow(a.theater, &pl.drawerOpen)

	below := a.commentsBelow && pl.drawerOpen
	if a.theater && below {
		a.theaterBelow(c, prefix+"-theater-below", func() { a.pluginStage(c, p, pl, false) }, func() { a.pluginDrawer(c, p, pl, winW-32) })
		return
	}
	if a.theater {
		ui.Row(c.Key(prefix + "-player-row")).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.pluginStage(c, p, pl, false)
			if pl.drawerOpen {
				a.theaterSide(c, prefix+"-theater-drawer", sideW(winW), func() { a.pluginDrawer(c, p, pl, sideW(winW)) })
			}
		})
		return
	}

	if pluginIsTimeline(p) {
		a.pluginTimelinePlayerView(c, p, pl)
		return
	}
	if pluginIsWaterfall(p) { // the site's note page, the video on its left
		var cm *pluginComments
		if _, ok := p.commentsCapable(); ok {
			if pl.comments == nil {
				pl.comments = newPluginComments(pl.card.ID)
			}
			cm = pl.comments
		}
		var detail *plugin.WorkDetail
		if !pl.detailLoading {
			detail = &pl.detail
		}
		a.pluginNoteLayout(c, p, prefix+"-note", pl.card, detail, cm, true, func() { a.pluginStage(c, p, pl, false) })
		return
	}
	inset := pluginPageInset(winW)
	hasFooterBar := len(pl.lines) > 0 || pluginHasDanmaku(p, pl) || !pl.drawerOpen
	watchMain := func() {
		ui.Column(c.Key(prefix + "-watch-main")).Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.pluginWatchHeader(c, p, pl)
			a.pluginStage(c, p, pl, hasFooterBar)
			if hasFooterBar {
				a.pluginLineAndDanmakuBar(c, p, pl)
			}
			a.pluginWatchDescFooter(c, p, pl, winH)
		})
	}
	if below {
		ui.Column(c.Key(prefix+"-player-below")).Grow(1).MinHeight(0).Padding(6, inset, 16, inset).Children(func() {
			a.belowSplit(c, prefix+"-below", 360, watchMain, func() { a.pluginDrawer(c, p, pl, winW-2*inset) })
		})
		return
	}
	ui.Row(c.Key(prefix+"-player-row")).Grow(1).MinHeight(0).Padding(6, inset, 16, inset).Gap(18).AlignItems(ui.Stretch).Children(func() {
		watchMain()
		if pl.drawerOpen {
			a.pluginDrawer(c, p, pl, sideW(winW))
		}
	})
}

func (a *app) pluginPlayerInteract(p *pluginApp, pl *pluginPlayer, action string) {
	if p == nil || pl == nil || p.inst == nil || !p.hasCap(plugin.CapInteract) {
		return
	}
	inter, ok := p.inst.(plugin.Interactor)
	if !ok {
		return
	}
	if pl.interactBusy == nil {
		pl.interactBusy = map[string]bool{}
	}
	if pl.interactBusy[action] {
		return
	}
	workID := pluginFirstNonEmpty(pl.detail.Card.ID, pl.card.ID)
	if workID == "" {
		return
	}
	var wantOn bool
	switch action {
	case plugin.InteractCollect:
		cur := (pl.detail.Social != nil && pl.detail.Social.Collected) || (pl.card.Social != nil && pl.card.Social.Collected)
		wantOn = !cur
	case plugin.InteractWatched:
		cur := pl.detail.Card.Watched || pl.card.Watched || (pl.detail.Social != nil && pl.detail.Social.Liked)
		wantOn = !cur
	default:
		return
	}
	pl.interactBusy[action] = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := inter.Interact(ctx, workID, action, wantOn)
		cancel()
		a.post(func() {
			if !a.pluginAlive(p) || p.player != pl {
				return
			}
			pl.interactBusy[action] = false
			if err != nil {
				a.toast = fmt.Sprintf("操作失败：%s", err.Error())
				return
			}
			if pl.detail.Social == nil {
				pl.detail.Social = &plugin.NoteSocial{}
			}
			switch action {
			case plugin.InteractCollect:
				pl.detail.Social.Collected = wantOn
				if pl.card.Social != nil {
					pl.card.Social.Collected = wantOn
				}
			case plugin.InteractWatched:
				pl.detail.Social.Liked = wantOn
				pl.detail.Card.Watched = wantOn
				pl.card.Watched = wantOn
			}
		})
	}()
}

func (a *app) pluginWatchHeader(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	prefix := "pl-" + p.id
	card := pl.detail.Card
	if card.Title == "" {
		card = pl.card
	}
	title := pluginFirstNonEmpty(card.Title, pl.card.Title, pl.card.ID)
	_, canInteract := p.inst.(plugin.Interactor)
	showInteract := p.hasCap(plugin.CapInteract) && canInteract
	ui.Column(c.Key(prefix+"-watch-head")).Padding(0, 2, 10, 2).Gap(5).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			rawText(c, title).FontSize(18.5).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if epTitle := pl.currentEpisodeTitle(); epTitle != "" {
				ui.Row(c).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).Background(pal.accent.Alpha(0.14)).Children(func() {
					rawText(c, epTitle).FontSize(11.5).FontWeight(600).TextColor(pal.accent).SingleLine().MaxWidth(240)
				})
			}
			a.localBookmarkPill(c, prefix+"-head-local-fav", pluginPlayerBookmarkItem(p, pl), 26, false)
			if showInteract {
				collected := (pl.detail.Social != nil && pl.detail.Social.Collected) || (pl.card.Social != nil && pl.card.Social.Collected)
				colLbl := onOff(collected, "已收藏", "收藏")
				colBtn := ui.ButtonBase(c.Key(prefix+"-head-collect")).Height(24).PaddingX(10).Radius(6).
					AlignItems(ui.Center).FocusRing(false).Disabled(pl.interactBusy[plugin.InteractCollect]).Label(tl(colLbl))
				if collected {
					colBtn.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
				} else {
					colBtn.Background(onOff(colBtn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
				}
				colBtn.Children(func() {
					ui.Text(c, tl(colLbl)).FontSize(11.5).FontWeight(600).TextColor(onOff(collected, pal.accent, pal.text)).SingleLine()
				})
				if colBtn.Clicked() {
					a.pluginPlayerInteract(p, pl, plugin.InteractCollect)
				}

				watched := pl.detail.Card.Watched || pl.card.Watched || (pl.detail.Social != nil && pl.detail.Social.Liked)
				watchLbl := onOff(watched, "已看", "标记已看")
				watchBtn := ui.ButtonBase(c.Key(prefix+"-head-watched")).Height(24).PaddingX(10).Radius(6).
					AlignItems(ui.Center).FocusRing(false).Disabled(pl.interactBusy[plugin.InteractWatched]).Label(tl(watchLbl))
				if watched {
					cOk := ui.Hex("#10B981")
					watchBtn.Background(cOk.Alpha(0.16)).Border(1, cOk.Alpha(0.45))
				} else {
					watchBtn.Background(onOff(watchBtn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
				}
				watchBtn.Children(func() {
					ui.Text(c, tl(watchLbl)).FontSize(11.5).FontWeight(600).TextColor(onOff(watched, ui.Hex("#10B981"), pal.text)).SingleLine()
				})
				if watchBtn.Clicked() {
					a.pluginPlayerInteract(p, pl, plugin.InteractWatched)
				}
			}
			if pl.canNext() {
				nb := ui.ButtonBase(c.Key(prefix+"-head-next-ep")).Height(24).PaddingX(10).Gap(4).Radius(6).
					AlignItems(ui.Center).FocusRing(false).Label(tl("下一集")).
					Background(pal.pillBg).Border(1, pal.pillBorder)
				if nb.Hovered() {
					nb.Background(pal.pillHoverBg)
				}
				nb.Children(func() {
					ui.Text(c, tl("下一集")).FontSize(11.5).FontWeight(600).TextColor(pal.text).SingleLine()
					ui.Icon(c, iconNext).Size(12, 12).TextColor(pal.text)
				})
				if nb.Clicked() {
					a.pluginStepEpisodeFor(p, 1)
				}
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if s := strings.TrimSpace(card.Score); s != "" && s != "0" && s != "0.0" {
				rawText(c, "★ "+s).FontSize(12).FontWeight(600).TextColor(ui.Hex("#ff9f43")).SingleLine()
			}
			if kindLbl := pluginKindLabel(card.ContentKind); kindLbl != "" {
				ui.Row(c).Height(19).PaddingX(7).Radius(4).AlignItems(ui.Center).Background(pal.pillBg).Children(func() {
					ui.Text(c, tl(kindLbl)).FontSize(11).TextColor(pal.muted).SingleLine()
				})
			}
			var meta []string
			if card.Year > 0 {
				meta = append(meta, strconv.Itoa(card.Year))
			}
			if strings.TrimSpace(card.Area) != "" {
				meta = append(meta, strings.TrimSpace(card.Area))
			}
			if prog := pluginFirstNonEmpty(pl.detail.EpisodeProgressText, card.Remarks); prog != "" {
				meta = append(meta, prog)
			}
			if len(meta) > 0 {
				rawText(c, strings.Join(meta, " · ")).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(1).MinWidth(0)
			}
		})
	})
}

func (a *app) pluginLineAndDanmakuBar(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	prefix := "pl-" + p.id
	hasDM := pluginHasDanmaku(p, pl)
	ui.Column(c.Key(prefix+"-line-dm-bar")).Radius(0, 0, 8, 8).Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
		if len(pl.lines) > 0 {
			linesRow := func() {
				ui.Row(c.Key(prefix+"-lines-row")).Padding(8, 12).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, tl("播放线路")).FontSize(12).FontWeight(600).TextColor(pal.muted).Shrink(0)
					maxShow := len(pl.lines)
					if !pl.linesExpanded {
						maxShow = min(12, len(pl.lines))
					}
					shownSelected := false
					renderLinePill := func(i int, l plugin.LineOption) {
						selected := pluginIsLineSelected(pl, l)
						if selected {
							shownSelected = true
						}
						failed := pl.failedLines[pluginLineKey(l)] && !selected
						lbl := pluginLineOptionLabel(l)
						btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s-line-pill:%d:%s:%s", prefix, i, l.ProviderID, l.ID))).
							Height(25).PaddingX(10).Radius(6).Center().FocusRing(false).Label(rawStr(lbl))
						if selected {
							btn.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
						} else {
							btn.Background(onOff(btn.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
						}
						textCol := pal.text
						if selected {
							textCol = pal.accent
						} else if failed {
							textCol = pal.faint
						}
						btn.Children(func() {
							rawText(c, lbl).FontSize(11.5).FontWeight(onOff(selected, 600, 500)).
								TextColor(textCol).SingleLine()
						})
						if btn.Clicked() {
							a.pluginSelectLine(p, pl, l)
						}
					}
					for i := range maxShow {
						renderLinePill(i, pl.lines[i])
					}
					if !pl.linesExpanded && !shownSelected {
						for i := maxShow; i < len(pl.lines); i++ {
							if pluginIsLineSelected(pl, pl.lines[i]) {
								renderLinePill(i, pl.lines[i])
								break
							}
						}
					}
					if len(pl.lines) > 12 {
						moreLbl := fmt.Sprintf("全部 %d 条线路", len(pl.lines))
						if pl.linesExpanded {
							moreLbl = "收起线路"
						}
						moreBtn := ui.ButtonBase(c.Key(prefix+"-lines-more")).Height(25).PaddingX(9).Radius(6).Center().
							FocusRing(false).Label(tl(onOff(pl.linesExpanded, "收起线路", "更多线路"))).Border(1, pal.hairline)
						moreBtn.Background(onOff(moreBtn.Hovered(), pal.hover, pal.pillBg))
						moreBtn.Children(func() {
							ui.Text(c, tl(moreLbl)).FontSize(11.5).TextColor(pal.muted).SingleLine()
						})
						if moreBtn.Clicked() {
							pl.linesExpanded = !pl.linesExpanded
						}
					}
					if !hasDM && !pl.drawerOpen {
						ui.Spacer(c)
						if openSideButton(c, prefix+"-open-sidebar") {
							pl.drawerOpen = true
						}
					}
				})
			}
			if pl.linesExpanded && len(pl.lines) > 20 {
				ui.Scroll(c.Key(prefix + "-lines-scroll")).MaxHeight(118).FillWidth().Children(linesRow)
			} else {
				linesRow()
			}
			if hasDM {
				ui.Box(c).Height(1).Background(pal.hairline)
			}
		}

		if hasDM {
			ui.Row(c.Key(prefix+"-dm-row")).Height(40).Padding(0, 12, 0, 14).Gap(10).AlignItems(ui.Center).Children(func() {
				dmStat := fmt.Sprintf("已装填 %d 条弹幕", len(pl.danmaku))
				if pl.dmLoading && len(pl.danmaku) == 0 {
					dmStat = "正在装填弹幕…"
				}
				ui.Text(c, tl(dmStat)).FontSize(12).TextColor(pal.muted).SingleLine().Shrink(0)
				ui.Box(c).Width(1).Height(16).Background(pal.hairline)

				on := !a.dmHidden(p.mode())
				dmToggle := ui.ButtonBase(c.Key(prefix + "-bar-dm-toggle")).Height(26).PaddingX(8).Radius(6).Center().FocusRing(false).Label(tl("弹幕开关"))
				if on {
					dmToggle.Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.35))
				} else {
					dmToggle.Background(onOff(dmToggle.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
				}
				dmToggle.Children(func() {
					ui.Text(c, tl(onOff(on, "弹 开", "弹 关"))).FontSize(11.5).FontWeight(600).
						TextColor(onOff(on, pal.accent, pal.muted)).SingleLine()
				})
				if dmToggle.Clicked() {
					a.toggleDanmaku(p.mode())
					if !a.dmHidden(p.mode()) {
						a.pluginEnsureDanmakuFor(p, pl)
					}
				}

				ui.Spacer(c)
				if !pl.drawerOpen && openSideButton(c, prefix+"-open-sidebar") {
					pl.drawerOpen = true
				}
			})
		} else if len(pl.lines) == 0 && !pl.drawerOpen {
			ui.Row(c.Key(prefix+"-sidebar-row")).Height(38).Padding(0, 12).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if openSideButton(c, prefix+"-open-sidebar") {
					pl.drawerOpen = true
				}
			})
		}
	})
}

func (a *app) pluginWatchDescFooter(c *ui.Context, p *pluginApp, pl *pluginPlayer, winH float32) {
	prefix := "pl-" + p.id
	card := pl.detail.Card
	if card.Title == "" {
		card = pl.card
	}
	desc := strings.TrimSpace(pluginFirstNonEmpty(pl.detail.Description, card.Description, pl.card.Description))
	hasMeta := len(card.Directors) > 0 || len(card.Actors) > 0 || len(card.Genres) > 0
	if desc == "" && !hasMeta {
		return
	}
	shrink := onOff[float32](a.commentsBelow && pl.drawerOpen, 1, 0)
	ui.Scroll(c.Key(prefix+"-watch-foot:"+pl.card.ID)).MaxHeight(watchFootMaxHeight(winH, pl.descOpen)).Shrink(shrink).MinHeight(0).FillWidth().
		AlignItems(ui.Stretch).Padding(12, 2, 0, 2).Gap(10).TrackScroll(&pl.footScroll).Children(func() {
		var text func(int) ui.Element
		if desc != "" {
			text = func(lines int) ui.Element {
				return rawText(c, desc).FontSize(13).LineHeight(1.5).TextColor(pal.muted).MaxLines(lines).Selectable()
			}
		}
		var more func()
		if hasMeta {
			more = func() {
				if len(card.Directors) > 0 {
					rawText(c, strings.Join(card.Directors, " / ")).FontSize(12).TextColor(pal.faint).Selectable()
				}
				if len(card.Actors) > 0 {
					rawText(c, strings.Join(card.Actors, " / ")).FontSize(12).TextColor(pal.faint).Selectable()
				}
				if len(card.Genres) > 0 {
					ui.Row(c).Gap(6).Margin(2, 0, 0, 0).Wrap().Children(func() {
						for i, g := range card.Genres[:min(8, len(card.Genres))] {
							ui.Row(c.Key(fmt.Sprintf("%s-tag:%d", prefix, i))).Height(20).PaddingX(7).Radius(4).
								AlignItems(ui.Center).Background(pal.pillBg).Children(func() {
								rawText(c, g).FontSize(11).TextColor(pal.muted).SingleLine()
							})
						}
					})
				}
			}
		}
		watchDesc(c, prefix+"-desc", &pl.descOpen, &pl.footScroll, text, more)
	})
}

func (a *app) pluginDrawer(c *ui.Context, p *pluginApp, pl *pluginPlayer, drawerW float32) {
	prefix := "pl-" + p.id
	ui.Column(c.Key(prefix+"-drawer")).Width(drawerW).Shrink(0).MinHeight(0).Radius(12).
		Background(pal.raised).Border(1, pal.cardBorder).Clip().Children(func() {
		ui.Row(c.Key(prefix+"-drawer-head")).Height(44).Padding(0, 10, 0, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("选集与季数")).FontSize(14).FontWeight(700).TextColor(pal.strong).Grow(1)
			if len(pl.episodes) > 0 {
				ui.Text(c, tl(fmt.Sprintf("共 %d 集", len(pl.episodes)))).FontSize(12).TextColor(pal.muted)
			}
			if iconButton(c.Key(prefix+"-drawer-close"), iconClose, 14, pal.muted, "收起侧栏").Clicked() {
				pl.drawerOpen = false
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)

		ui.Scroll(c.Key(prefix + "-drawer-scroll")).Grow(1).Padding(12).Gap(14).TrackScroll(&pl.drawerScroll).Children(func() {
			if len(pl.detail.Variants) > 1 {
				ui.Column(c.Key(prefix + "-variants")).Gap(8).Children(func() {
					ui.Text(c, tl("多季 / 版本切换")).FontSize(12).FontWeight(600).TextColor(pal.muted)
					ui.Row(c).Gap(6).Wrap().Children(func() {
						for i, v := range pl.detail.Variants {
							sv := v
							active := strings.TrimSpace(sv.ID) == pl.card.ID
							lbl := pluginFirstNonEmpty(sv.Season, sv.Title, sv.ID)
							btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s-var:%d:%s", prefix, i, sv.ID))).Height(28).PaddingX(10).Radius(7).
								Center().FocusRing(false).Label(rawStr(lbl))
							if active {
								btn.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
							} else {
								btn.Background(onOff(btn.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
							}
							btn.Children(func() {
								rawText(c, lbl).FontSize(12).FontWeight(onOff(active, 600, 500)).
									TextColor(onOff(active, pal.accent, pal.text)).SingleLine()
							})
							if btn.Clicked() {
								a.pluginSwitchVariant(p, pl, sv)
							}
						}
					})
				})
			}

			if pl.detailLoading && len(pl.episodes) == 0 {
				ui.Text(c, tl("正在加载剧集列表…")).FontSize(13).TextColor(pal.muted)
				return
			}
			if len(pl.episodes) == 0 {
				ui.Text(c, tl("当前片源为单集或剧集列表为空")).FontSize(12.5).TextColor(pal.muted)
				return
			}

			var seasons []string
			seenSeason := map[string]bool{}
			for _, ep := range pl.episodes {
				if tr := strings.TrimSpace(ep.Track); tr != "" && !seenSeason[tr] {
					seenSeason[tr] = true
					seasons = append(seasons, tr)
				}
			}
			var displayIndices []int
			if len(seasons) >= 2 {
				if pl.epSeason == "" || !seenSeason[pl.epSeason] {
					if cur, ok := pl.currentEpisode(); ok && seenSeason[strings.TrimSpace(cur.Track)] {
						pl.epSeason = strings.TrimSpace(cur.Track)
					} else {
						pl.epSeason = seasons[0]
					}
				}
				ui.Row(c.Key(prefix + "-ep-seasons")).Gap(6).Wrap().Children(func() {
					for si, season := range seasons {
						sName := season
						active := pl.epSeason == sName
						sb := ui.ButtonBase(c.Key(fmt.Sprintf("%s-ep-season:%d:%s", prefix, si, sName))).Height(26).PaddingX(10).Radius(6).
							Center().FocusRing(false).Label(rawStr(sName))
						if active {
							sb.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
						} else {
							sb.Background(onOff(sb.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
						}
						sb.Children(func() {
							rawText(c, sName).FontSize(12).FontWeight(onOff(active, 600, 500)).
								TextColor(onOff(active, pal.accent, pal.text)).SingleLine()
						})
						if sb.Clicked() && !active {
							pl.epSeason = sName
							pl.epGroup = 0
						}
					}
				})
				for i, ep := range pl.episodes {
					if strings.TrimSpace(ep.Track) == pl.epSeason {
						displayIndices = append(displayIndices, i)
					}
				}
			} else {
				displayIndices = make([]int, len(pl.episodes))
				for i := range pl.episodes {
					displayIndices[i] = i
				}
			}

			total := len(displayIndices)
			groups := (total + pluginPlayerEpisodeGroupSize - 1) / pluginPlayerEpisodeGroupSize
			if groups == 0 {
				groups = 1
			}
			if pl.epGroup < 0 || pl.epGroup >= groups {
				pl.epGroup = 0
			}
			if groups > 1 {
				ui.Row(c.Key(prefix + "-ep-ranges")).Gap(6).Wrap().Children(func() {
					for g := range groups {
						gIdx := g
						startNo := gIdx*pluginPlayerEpisodeGroupSize + 1
						endNo := min(total, (gIdx+1)*pluginPlayerEpisodeGroupSize)
						rangeLbl := fmt.Sprintf("%d-%d", startNo, endNo)
						active := pl.epGroup == gIdx
						rb := ui.ButtonBase(c.Key(fmt.Sprintf("%s-ep-grp:%d", prefix, gIdx))).Height(26).PaddingX(9).Radius(6).
							Center().FocusRing(false).Label(rawStr(rangeLbl))
						if active {
							rb.Background(pal.accent.Alpha(0.16)).Border(1, pal.accent.Alpha(0.45))
						} else {
							rb.Background(onOff(rb.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
						}
						rb.Children(func() {
							rawText(c, rangeLbl).FontSize(11.5).FontWeight(onOff(active, 600, 500)).
								TextColor(onOff(active, pal.accent, pal.text)).SingleLine()
						})
						if rb.Clicked() {
							pl.epGroup = gIdx
						}
					}
				})
			}

			start := pl.epGroup * pluginPlayerEpisodeGroupSize
			end := min(total, start+pluginPlayerEpisodeGroupSize)
			cols := max(3, min(5, int((drawerW-24+8)/64)))
			cellW := max(48, (drawerW-24-barGutter-float32(cols-1)*8)/float32(cols))

			for i := start; i < end; i += cols {
				rowEnd := min(end, i+cols)
				ui.Row(c.Key(fmt.Sprintf("%s-ep-row:%d", prefix, i))).Gap(8).Children(func() {
					for pos := i; pos < rowEnd; pos++ {
						epIdx := displayIndices[pos]
						ep := pl.episodes[epIdx]
						active := pl.epIdx == epIdx
						shortLbl := pluginEpisodeShort(ep, epIdx)
						fullLbl := pluginEpisodeLabel(ep, epIdx)
						eb := ui.ButtonBase(c.Key(fmt.Sprintf("%s-ep:%d:%s", prefix, epIdx, ep.ID))).Width(cellW).Height(34).PaddingX(6).
							Radius(8).Center().FocusRing(false).Label(rawStr(fullLbl)).Tooltip(rawStr(fullLbl))
						if active {
							eb.Background(pal.accent).Border(1, pal.accent)
						} else {
							eb.Background(onOff(eb.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
						}
						eb.Children(func() {
							rawText(c, shortLbl).FontSize(12.5).FontWeight(onOff(active, 700, 500)).
								TextColor(onOff(active, white, pal.text)).SingleLine()
						})
						if eb.Clicked() {
							a.pluginPlayEpisodeFor(p, epIdx)
						}
					}
				})
			}

			if _, ok := p.commentsCapable(); ok {
				if pl.comments == nil {
					pl.comments = newPluginComments(pl.card.ID)
				}
				ui.Box(c).Height(1).Background(pal.hairline).Margin(8, 0, 0, 0)
				a.pluginCommentsSection(c, p, pl.comments, "评论")
			}
		})
	})
}

func (a *app) pluginStage(c *ui.Context, p *pluginApp, pl *pluginPlayer, attachFooter bool) {
	prefix := "pl-" + p.id
	radius := float32(8)
	if pluginIsTimeline(p) && !a.theater {
		radius = 16
	}
	if a.theater && !pl.drawerOpen {
		radius = 0
	}
	isAudioStage := pl.isAudioStage()
	box := ui.Box(c.Key(prefix + "-stage")).Grow(1).MinHeight(240).Clip().Background(ui.RGB(0, 0, 0))
	if attachFooter && !a.theater {
		box.Radius(8, 8, 0, 0)
	} else {
		box.Radius(radius)
	}
	if !isAudioStage && nativeVideoReady(pl.pl.vp) {
		box.Background(ui.Color{})
	}

	box.Children(func() {
		input := a.videoInput(func() { a.pluginTogglePlayFor(p) })
		step := a.pluginStageWheelStep(p, pl)
		wheelMode := a.pluginEffectiveWheelMode(p)
		video := input
		input = func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputScroll {
				wantStep := (wheelMode == pluginInputStep) != (ev.Mods&ui.Alt != 0)
				if wantStep {
					return step(ev)
				}
			}
			return video(ev)
		}
		picture := ui.Box(c.Key(prefix + "-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
			HandleInput(input)

		bounds := box.Bounds()
		now := c.Now()
		px, py, over := box.PointerPosition()
		overBar := over && bounds.H > 0 && py >= bounds.H-96
		overOverlay := over && !a.clear && pl.hud.overlayHovered
		pinned := pl.paused || pl.dragging || pl.errMsg != "" || isAudioStage ||
			pl.skip.open || pl.lineOpen || pl.audioMenuOpen || pl.speedOpen || pl.volumeOpen || pl.subtitleOpen || pl.dmSettingsOpen || overBar || overOverlay
		wantControls, hideIn := pl.hud.want(now, px, py, over, pinned)
		a.clearStage = true
		if hideIn > 0 {
			c.After(hideIn)
		}
		alpha := box.AnimateTo(prefix+"-controls-alpha", onOff(wantControls, float32(1), float32(0)), ui.Animation{Duration: 200 * time.Millisecond})
		if !wantControls {
			box.Cursor(ui.CursorNone)
			picture.Cursor(ui.CursorNone)
		}

		posterURL := pluginFirstNonEmpty(pl.detail.Card.PosterURL, pl.card.PosterURL)
		picture.Children(func() {
			if pl.pl.vp != nil && !isPluginAudioPlayer(pl.pl.vp) {
				a.mainVideo.video(c, pl.pl.vp, false, ui.Element{}, radius).Fill().Fit(ui.Contain)
			}
			if isAudioStage {
				a.pluginAudioStageCard(c, p, pl, posterURL)
			} else {
				if !videoPictureReady(pl.pl.vp) {
					ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGB(0, 0, 0)).PassThrough().Children(func() {
						if bmp := pluginStagePosterBitmap(p, pl, posterURL); bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain).PassThrough()
						}
					})
				}
				if pl.paused && pl.pl.vp != nil && pl.errMsg == "" {
					ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
						ui.Icon(c, iconPlay).Size(60, 60).TextColor(white).Opacity(0.85)
					})
				}
			}
		})

		at := pl.at()
		dur := pl.duration()
		a.pluginTick(p, pl, at, dur)

		if !a.clear && pluginHasDanmaku(p, pl) && !a.dmHidden(p.mode()) {
			a.pluginFeedCommentDanmaku(p, pl, dur)
			top, height := a.danmakuBand(pl.pl.vp, bounds)
			ui.Box(c.Key(prefix + "-danmaku-band")).Absolute().Top(top).Left(0).Right(0).Height(height).PassThrough().Children(func() {
				a.danmakuLayer(c, prefix+"-danmaku-layer", !pl.paused, func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
					if overBar || pl.hud.overlayHovered || !wantControls { // a hidden cursor holds none (#889)
						pt = dmPointer{}
					}
					return a.pluginFly(p, pl, w, h, late, pt)
				})
			})
		}
		if pl.pl.vp != nil && !pl.paused {
			c.After(250 * time.Millisecond)
		}

		a.pluginStageStatusOverlay(c, p, pl)
		a.boostBadge(c)
		a.stageIndicator(c)
		a.drawStageClock(c, a.fullScreen(), alpha)
		subBottom := onOff(wantControls, float32(78), 28)
		a.pluginSubtitleOverlay(c, pl, at, subBottom, bounds.H)
		a.syncAndDrawAISubtitle(c, prefix, pl.aiSubSource(), at, pl.paused, false, subBottom, bounds.H)

		if a.theater && !a.fullScreen() {
			ui.Box(c.Key(prefix + "-theater-drag")).Absolute().Top(0).Left(0).Right(0).Height(theaterDragH).DragWindow()
		}
		overlayHovered := false
		if !a.clear && (a.theater || a.fullScreen()) {
			overlayHovered = a.pluginStageTopOverlay(c, p, pl, alpha, wantControls)
		}
		pl.hud.overlayHovered = overlayHovered
		if overOverlay && !overlayHovered {
			c.After(controlsHideAfter)
		}

		a.pluginControls(c, p, pl, pl.currentPos(), dur, bounds.W, alpha, wantControls)
		if !a.clear && pl.pl.vp != nil {
			a.miniProgress(c, prefix+"-mini-progress", pl.at, dur, !pl.paused, alpha, pal.accent)
		}
	})
}

func pluginStagePosterBitmap(p *pluginApp, pl *pluginPlayer, posterURL string) *ui.Bitmap {
	if p == nil || p.img == nil || pl == nil {
		return nil
	}
	if isInsPlugin(p) {
		if pl.card.PosterURL != "" {
			if bmp := p.img.getKeyed(insCoverCacheKey(pl.card.PosterURL), pl.card.PosterURL, insGridCoverEdge); bmp != nil {
				return bmp
			}
		}
		if posterURL != "" && posterURL != pl.card.PosterURL {
			if bmp := p.img.getKeyed(insCoverCacheKey(posterURL), posterURL, insGridCoverEdge); bmp != nil {
				return bmp
			}
		}
	}
	if posterURL != "" {
		if bmp := p.img.get(posterURL); bmp != nil {
			return bmp
		}
	}
	if pl.card.PosterURL != "" && pl.card.PosterURL != posterURL {
		return p.img.get(pl.card.PosterURL)
	}
	return nil
}

func (a *app) pluginAudioStageCard(c *ui.Context, p *pluginApp, pl *pluginPlayer, posterURL string) {
	prefix := "pl-" + p.id
	card := pl.detail.Card
	if card.Title == "" {
		card = pl.card
	}
	title := pluginFirstNonEmpty(card.Title, pl.card.Title, pl.card.ID)
	lineSub := ""
	if lbl := strings.TrimSpace(pl.activeLineLabel()); lbl != "" && lbl != "线路" {
		lineSub = lbl
	}
	var subParts []string
	if lineSub != "" {
		subParts = append(subParts, lineSub)
	} else if r := strings.TrimSpace(card.Remarks); r != "" {
		subParts = append(subParts, r)
	}
	if area := strings.TrimSpace(card.Area); area != "" {
		subParts = append(subParts, area)
	}
	if lang := strings.TrimSpace(card.Language); lang != "" && len(subParts) < 3 {
		subParts = append(subParts, lang)
	}
	subtitle := strings.Join(subParts, " · ")

	ui.Column(c.Key(prefix+"-audio-stage")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(24, 24, 68, 24).
		Gradient(ui.Hex("#0B1324"), ui.Hex("#13263E"), 145).PassThrough().Children(func() {
		ui.Column(c.Key(prefix+"-audio-card")).MaxWidth(440).Padding(26, 30).Gap(12).Radius(18).AlignItems(ui.Center).
			Background(ui.RGBA(15, 23, 42, 0.72)).Border(1, ui.RGBA(148, 163, 184, 0.22)).
			Shadow(0, 18, 42, -12, ui.RGBA(0, 0, 0, 0.55)).PassThrough().Children(func() {
			// Station artwork or stylized radio broadcast glyph
			ui.Box(c.Key(prefix+"-audio-art")).Size(84, 84).Radius(20).Clip().Center().
				Background(ui.RGBA(14, 165, 233, 0.16)).Border(1, ui.RGBA(56, 189, 248, 0.35)).PassThrough().Children(func() {
				var bmp *ui.Bitmap
				if p != nil && p.img != nil && posterURL != "" {
					bmp = p.img.get(posterURL)
				}
				if bmp != nil {
					ui.Image(c, bmp).Fill().Fit(ui.Cover).PassThrough()
				} else {
					renderRadioProceduralCover(c, prefix+"-stage-art", card, 84, true)
				}
			})

			// Live / paused status pill
			if pl.isLive() {
				badgeText := "直播中"
				dotColor := ui.Hex("#EF4444")
				pillBg := ui.RGBA(239, 68, 68, 0.18)
				pillBorder := ui.RGBA(248, 113, 113, 0.42)
				if pl.paused {
					badgeText = "已暂停"
					dotColor = ui.RGBA(148, 163, 184, 0.9)
					pillBg = ui.RGBA(148, 163, 184, 0.16)
					pillBorder = ui.RGBA(148, 163, 184, 0.32)
				}
				ui.Row(c.Key(prefix+"-audio-live-badge")).Height(24).PaddingX(10).Gap(6).Radius(12).AlignItems(ui.Center).
					Background(pillBg).Border(1, pillBorder).PassThrough().Children(func() {
					ui.Box(c).Size(7, 7).Radius(4).Background(dotColor).PassThrough()
					ui.Text(c, tl(badgeText)).FontSize(11.5).FontWeight(700).TextColor(white).SingleLine().PassThrough()
				})
			}

			rawText(c, title).FontSize(19.5).FontWeight(700).TextColor(white).MaxLines(2).TextAlign(ui.Center).PassThrough()

			if subtitle != "" {
				rawText(c, subtitle).FontSize(12.5).TextColor(ui.RGBA(226, 232, 240, 0.8)).MaxLines(2).TextAlign(ui.Center).PassThrough()
			}

			if len(card.Genres) > 0 {
				ui.Row(c.Key(prefix + "-audio-tags")).Gap(6).Justify(ui.Center).Wrap().PassThrough().Children(func() {
					for i, g := range card.Genres[:min(3, len(card.Genres))] {
						ui.Row(c.Key(fmt.Sprintf("%s-audio-tag:%d", prefix, i))).Height(21).PaddingX(8).Radius(6).
							AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.09)).PassThrough().Children(func() {
							rawText(c, g).FontSize(11).TextColor(ui.RGBA(226, 232, 240, 0.88)).SingleLine().PassThrough()
						})
					}
				})
			}
		})
	})
}

func (pl *pluginPlayer) aiSubKey() string {
	if pl == nil || pl.card.ID == "" {
		return ""
	}
	return "plugin:" + pl.pluginID + ":" + pl.card.ID + ":" + pl.currentEpisodeToken()
}

func (pl *pluginPlayer) aiSubSource() aisub.StreamSource {
	if pl == nil || strings.TrimSpace(pl.stream.StreamURL) == "" {
		return aisub.StreamSource{}
	}
	return aisub.StreamSource{
		Key:      pl.aiSubKey(),
		URL:      pl.stream.StreamURL,
		Headers:  pl.stream.Headers,
		Duration: pl.duration(),
		Media:    pl.pl.live,
	}
}

func (a *app) pluginStageTopOverlay(c *ui.Context, p *pluginApp, pl *pluginPlayer, alpha float32, active bool) bool {
	if alpha <= 0.01 && !active {
		return false
	}
	prefix := "pl-" + p.id
	padL, padR := a.windowButtonsInset(c, 16)
	row := ui.Row(c.Key(prefix+"-stage-top")).Absolute().Top(0).Left(0).Right(0).Padding(14, padR, 28, padL).Gap(10).
		AlignItems(ui.Center).Opacity(alpha).
		Gradient(ui.RGBA(0, 0, 0, 0.56), ui.RGBA(0, 0, 0, 0), 180)
	if !active {
		row.PassThrough()
	} else if a.theater && !a.fullScreen() {
		row.DragWindow()
	}
	hovered := false
	title := pluginFirstNonEmpty(pl.detail.Card.Title, pl.card.Title, pl.card.ID)
	row.Children(func() {
		if a.theater {
			back := iconButton(c.Key(prefix+"-theater-back"), iconBack, 18, white, "退出网页全屏")
			if back.Hovered() {
				hovered = true
			}
			if back.Clicked() {
				a.setFullScreen(false)
			}
		}
		rawText(c, title).FontSize(15).FontWeight(700).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
		if epTitle := pl.currentEpisodeTitle(); epTitle != "" {
			ui.Row(c).Height(24).PaddingX(9).Radius(12).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.16)).Children(func() {
				rawText(c, epTitle).FontSize(12).FontWeight(600).TextColor(white).SingleLine().MaxWidth(240)
			})
		}
		ui.Spacer(c)
		a.localBookmarkPill(c, prefix+"-stage-local-fav", pluginPlayerBookmarkItem(p, pl), 28, true)
	})
	return hovered
}

func (a *app) pluginStageStatusOverlay(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	prefix := "pl-" + p.id
	errMsg := pl.errMsg
	if errMsg == "" && pl.pl.vp != nil && pl.pl.vp.Err() != nil && !errors.Is(pl.pl.vp.Err(), io.EOF) {
		errMsg = pl.pl.vp.Err().Error()
	}
	if errMsg == "" && pl.detailErr != "" && pl.pl.vp == nil && !pl.loading {
		errMsg = pl.detailErr
	}
	pl.pl.logShown(p.id, pl.card.ID, errMsg)
	if errMsg != "" {
		ui.Column(c.Key(prefix + "-player-err")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(24).Gap(12).
			Background(ui.RGBA(0, 0, 0, 0.68)).ZIndex(14).Children(func() {
			if errMsg == "暂无可播放的剧集源" || errMsg == "未解析到有效视频流地址" {
				ui.Text(c, tl(errMsg)).FontSize(13.5).TextColor(white).MaxLines(4).TextAlign(ui.Center)
			} else {
				rawText(c, errMsg).FontSize(13.5).TextColor(white).MaxLines(4).TextAlign(ui.Center)
			}
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if ui.Button(c.Key(prefix+"-err-retry"), tl("重试")).Clicked() {
					a.pluginRetryPlayback(p, pl)
				}
				if len(pl.lines) > 1 {
					if ui.Button(c.Key(prefix+"-err-switch-line"), tl("切换备用线路")).Clicked() {
						picked := false
						for _, l := range pl.lines {
							if !pluginIsLineActive(pl, l) && !pl.failedLines[pluginLineKey(l)] {
								a.pluginSelectLine(p, pl, l)
								picked = true
								break
							}
						}
						if !picked {
							for _, l := range pl.lines {
								if !pluginIsLineActive(pl, l) {
									a.pluginSelectLine(p, pl, l)
									break
								}
							}
						}
					}
				}
			})
		})
		return
	}
	if pl.seekWait.spinning(c, pl.pl.vp != nil && !pl.paused && !pl.finished, pl.currentPos()) {
		seekSpinner(c, prefix+"-seek-wait")
	}
	if pl.loading || (pl.detailLoading && pl.pl.vp == nil) {
		defStatus := fmt.Sprintf("正在解析 %s 播放线路…", p.displayLabel())
		statusTxt := pluginFirstNonEmpty(pl.status, defStatus)
		if pl.pl.vp != nil && pl.pl.vp.Err() == nil && pl.switchingLineKey != "" {
			ui.Row(c.Key(prefix+"-player-switching")).Absolute().Top(14).Right(14).Padding(7, 12).Radius(8).
				Background(ui.RGBA(0, 0, 0, 0.66)).PassThrough().ZIndex(13).Children(func() {
				ui.Text(c, tl(statusTxt)).FontSize(12).FontWeight(600).TextColor(white).PassThrough()
			})
		} else {
			ui.Column(c.Key(prefix + "-player-loading")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().ZIndex(13).Children(func() {
				ui.Row(c).Padding(10, 16).Radius(10).Background(ui.RGBA(0, 0, 0, 0.62)).PassThrough().Children(func() {
					ui.Text(c, tl(statusTxt)).FontSize(13).TextColor(white).PassThrough()
				})
			})
		}
	}
}

const (
	pluginPlayerBarDrawer = iota
	pluginPlayerBarNav
	pluginPlayerBarSplit
	pluginPlayerBarExt
	pluginPlayerBarDownload
	pluginPlayerBarDanmaku
	pluginPlayerBarLine
	pluginPlayerBarAudio
	pluginPlayerBarSkip
	pluginPlayerBarSpeed
	pluginPlayerBarSubtitle
	pluginPlayerBarDanmakuSet
	pluginPlayerBarClear
	pluginPlayerBarRotate
)

const pluginPlayerBarBase = 20 + 32 + 110 + 33 + 32 + 32 + 5*4 + 8

func (a *app) pluginControls(c *ui.Context, p *pluginApp, pl *pluginPlayer, at, dur time.Duration, w, alpha float32, active bool) {
	if alpha <= 0.01 && !active {
		return
	}
	prefix := "pl-" + p.id
	isLive := pl.isLive()
	canSkip := !isLive && !pl.isAudioStage()
	canDownload := canSkip && pl.currentEpisodeToken() != "" // a video, not live (#1141)
	hasNav := pl.canPrev() || pl.canNext()
	hasLines := len(pl.lines) > 0
	hasAudio := pl.hasAudioTracks()
	hasDM := pluginHasDanmaku(p, pl)
	winW, _ := a.roomSize(c)
	fit := a.fitFor(c, pl.pl.vp, w, pluginPlayerBarBase, a.drawerPanel(&pl.drawerOpen, sideW(winW)))
	show := fitBar(w-fit.width(), pluginPlayerBarBase, []float32{
		pluginPlayerBarDrawer:     onOff(uiEnglish.Load(), float32(112), 61),
		pluginPlayerBarSkip:       onOff(canSkip, dramaSkipWidth(), 0),
		pluginPlayerBarNav:        onOff(hasNav, float32(70), 0),
		pluginPlayerBarDanmaku:    onOff(hasDM, onOff(uiEnglish.Load(), float32(84), 36), 0),
		pluginPlayerBarLine:       onOff(hasLines, float32(96), 0),
		pluginPlayerBarAudio:      onOff(hasAudio, float32(60), 0),
		pluginPlayerBarSplit:      36,
		pluginPlayerBarExt:        36,
		pluginPlayerBarDownload:   onOff(canDownload, float32(36), 0),
		pluginPlayerBarSpeed:      onOff(isLive, float32(0), 49),
		pluginPlayerBarSubtitle:   49,
		pluginPlayerBarDanmakuSet: onOff(hasDM, float32(34), 0),
		pluginPlayerBarClear:      73,
		pluginPlayerBarRotate:     onOff(a.canShowRotateButton(), float32(rotationButtonSize+4), 0),
	})
	col := ui.Column(c.Key(prefix+"-controls")).Absolute().Left(0).Right(0).Bottom(0).
		Opacity(alpha).Translate(0, (1-alpha)*8).
		Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.65), 180)
	if !active {
		col.PassThrough()
	}
	col.Children(func() {
		if !isLive {
			a.pluginProgress(c, p, pl, at, dur)
		}
		ui.Row(c).Height(44).PaddingX(10).Gap(4).AlignItems(ui.Center).Children(func() {
			icon, label := iconPause, "暂停"
			if pl.paused {
				icon, label = iconPlay, "播放"
			}
			if iconButton(c.Key(prefix+"-toggle"), icon, 16, white, label).Clicked() {
				a.pluginTogglePlayFor(p)
			}
			if hasNav && show[pluginPlayerBarNav] {
				canP, canN := pl.canPrev(), pl.canNext()
				prev := iconButton(c.Key(prefix+"-prev-ep"), iconBack, 15, onOff(canP, white, vid.faint), "上一集")
				if !canP {
					prev.Disabled(true)
				} else if prev.Clicked() {
					a.pluginStepEpisodeFor(p, -1)
				}
				next := iconButton(c.Key(prefix+"-next-ep"), iconNext, 15, onOff(canN, white, vid.faint), "下一集")
				if !canN {
					next.Disabled(true)
				} else if next.Clicked() {
					a.pluginStepEpisodeFor(p, 1)
				}
			}

			if isLive {
				ui.Row(c.Key(prefix+"-live-pill")).Height(22).PaddingX(8).Gap(5).Radius(11).Margin(0, 6, 0, 4).
					AlignItems(ui.Center).Background(ui.RGBA(239, 68, 68, 0.22)).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(ui.Hex("#EF4444"))
					ui.Text(c, tl("直播")).FontSize(11.5).FontWeight(700).TextColor(white).SingleLine()
				})
			} else {
				shown := at
				if pl.dragging {
					shown = time.Duration(float64(dur) * float64(pl.dragAt))
				}
				playerClock(c, biliClock(shown), biliClock(dur)).Margin(0, 6, 0, 4)
			}

			if hasDM && show[pluginPlayerBarDanmaku] && chip(c.Key(prefix+"-dm"), "弹", !a.dmHidden(p.mode())).Label(tl(onOff(a.dmHidden(p.mode()), "开启弹幕", "关闭弹幕"))).Clicked() {
				a.toggleDanmaku(p.mode())
				a.pluginEnsureDanmakuFor(p, pl)
			}
			if hasDM && show[pluginPlayerBarDanmakuSet] {
				a.danmakuSettingsButton(c, prefix+"-dm-set", &pl.dmSettingsOpen, func() {
					pl.lineOpen, pl.audioMenuOpen, pl.speedOpen, pl.volumeOpen, pl.subtitleOpen = false, false, false, false, false
					pl.skip.open = false
				})
			}

			ui.Box(c).Grow(1)

			if show[pluginPlayerBarClear] && toggleChip(c.Key(prefix+"-clear"), "清屏", a.clear).Clicked() {
				a.setClear(!a.clear)
			}
			if show[pluginPlayerBarSubtitle] {
				a.pluginSubtitleMenu(c, p, pl)
			}
			if hasAudio && show[pluginPlayerBarAudio] {
				a.pluginAudioMenu(c, p, pl)
			}
			if hasLines && show[pluginPlayerBarLine] {
				a.pluginLineMenu(c, p, pl)
			}
			if !isLive && show[pluginPlayerBarSpeed] {
				a.pluginSpeedMenu(c, p, pl)
			}
			if canSkip {
				a.dramaSkipMenu(c, show[pluginPlayerBarSkip], prefix+"-skip", &pl.skip, at, dur, 0)
			}
			a.pluginVolumeButton(c, p, pl)
			a.fitButton(c, prefix+"-fit", fit)

			if canDownload && show[pluginPlayerBarDownload] {
				a.pluginDownloadButton(c, p, pl)
			}
			if show[pluginPlayerBarExt] {
				a.extPlayerButton(c, prefix+"-ext", func() { a.pluginHandoffFor(p) })
			}
			if show[pluginPlayerBarSplit] {
				a.splitButton(c)
			}
			if iconButton(c.Key(prefix+"-theater"), onOff(a.theater && !a.fullScreen(), iconUnfill, iconFillWindow), 16, white, onOff(a.theater && !a.fullScreen(), "退出网页全屏", "网页全屏")).Clicked() {
				a.toggleTheater()
			}
			full := a.fullScreen()
			if show[pluginPlayerBarRotate] {
				a.rotateVideoButton(c)
			}
			if iconButton(c.Key(prefix+"-full"), onOff(full, iconShrink, iconExpand), 16, white, onOff(full, "退出全屏", "全屏")).Clicked() {
				a.toggleFullScreen()
			}
			if show[pluginPlayerBarDrawer] && chip(c.Key(prefix+"-drawer-toggle"), onOff(pl.drawerOpen, "收起栏", "展开栏"), pl.drawerOpen).Label(tl("切换侧栏")).Clicked() {
				pl.drawerOpen = !pl.drawerOpen
			}
		})
	})
}

func (a *app) pluginProgress(c *ui.Context, p *pluginApp, pl *pluginPlayer, at, dur time.Duration) {
	prefix := "pl-" + p.id
	bar := ui.Box(c.Key(prefix+"-progress")).Height(18).Margin(0, 12).Cursor(ui.CursorPointer).Label(tl("进度"))
	w := bar.Bounds().W
	frac := func(x float32) float32 {
		if w <= 0 {
			return 0
		}
		return max(0, min(1, x/w))
	}
	bar.HandleInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0 && dur > 0 && pl.pl.vp != nil:
			pl.dragging, pl.dragAt = true, frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerMove && pl.dragging:
			pl.dragAt = frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerUp && pl.dragging:
			pl.dragging = false
			if !ev.Canceled {
				a.pluginSeek(p, pl, time.Duration(float64(dur)*float64(frac(ev.X))))
			}
			return true
		}
		return false
	})

	f := float32(0)
	if dur > 0 {
		f = min(1, float32(at)/float32(dur))
	}
	if pl.dragging {
		f = pl.dragAt
	}
	px, _, over := bar.PointerPosition()
	hot := over || pl.dragging
	pointer := frac(px)
	if pl.dragging {
		pointer = pl.dragAt
	}
	accent := pal.accent
	bar.Draw(func(painter *ui.Painter, rect ui.Rect) {
		f := f
		if pl.pl.vp != nil && !pl.dragging && dur > 0 {
			f = min(1, float32(pl.currentPos())/float32(dur))
			if !pl.paused {
				painter.AnimationFrameRate(progressFPS)
			}
		}
		h := float32(3)
		if hot {
			h = 5
		}
		y := rect.Y + rect.H/2 - h/2
		painter.Fill(ui.Rect{X: rect.X - 1, Y: y - 1, W: rect.W + 2, H: h + 2}, ui.RGBA(0, 0, 0, 0.25), h/2+1)
		painter.Fill(ui.Rect{X: rect.X, Y: y, W: rect.W, H: h}, ui.RGBA(255, 255, 255, 0.3), h/2)
		if hot && !pl.dragging && pointer > f {
			painter.Fill(ui.Rect{X: rect.X, Y: y, W: rect.W * pointer, H: h}, ui.RGBA(255, 255, 255, 0.5), h/2)
		}
		painter.Fill(ui.Rect{X: rect.X, Y: y, W: rect.W * f, H: h}, accent, h/2)
		if hot {
			const k = 13
			painter.Fill(ui.Rect{X: rect.X + rect.W*f - k/2, Y: y + h/2 - k/2, W: k, H: k}, white, k/2)
		}
	})
	if hot && dur > 0 && w > 0 {
		bar.Children(func() {
			hoverAt := time.Duration(float64(dur) * float64(pointer))
			im, fr := a.pluginSeekPreviewFor(p, pl, hoverAt, dur)
			seekTip(c, im, fr, w, pointer, hoverAt, biliClock(hoverAt))
		})
	}
}

func (a *app) pluginLineMenu(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	prefix := "pl-" + p.id
	lbl := pl.activeLineLabel()
	btn := ui.ButtonBase(c.Key(prefix + "-line-chip")).Height(26).PaddingX(9).Radius(6).Center().FocusRing(false).
		Label(tl("切换线路")).Background(ui.RGBA(255, 255, 255, 0.16))
	if btn.Hovered() || pl.lineOpen {
		btn.Background(ui.RGBA(255, 255, 255, 0.24))
	}
	btn.Children(func() {
		rawText(c, lbl).FontSize(12).FontWeight(600).TextColor(white).SingleLine().MaxWidth(84)
	})
	a.pickerMenu(c, prefix+"-line-menu", btn, &pl.lineOpen, 196, func() {
		ui.Scroll(c.Key(prefix + "-line-menu-scroll")).MaxHeight(300).Gap(2).Children(func() {
			for i, opt := range pl.lines {
				l := opt
				active := pluginIsLineSelected(pl, l)
				failed := pl.failedLines[pluginLineKey(l)] && !active
				optLbl := pluginLineOptionLabel(l)
				row := ui.ButtonBase(c.Key(fmt.Sprintf("%s-line-opt:%d:%s", prefix, i, l.ID))).Role(ui.RoleMenuItemRadio).Checked(active).
					Height(30).PaddingX(10).Radius(7).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(rawStr(optLbl))
				if row.Hovered() {
					row.Background(vid.press)
				}
				textCol := vid.text
				if active {
					textCol = vid.accent
				} else if failed {
					textCol = vid.faint
				}
				row.Children(func() {
					rawText(c, optLbl).FontSize(12.5).FontWeight(onOff(active, 700, 500)).
						TextColor(textCol).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				})
				if row.Clicked() {
					pl.lineOpen = false
					a.pluginSelectLine(p, pl, l)
				}
			}
		})
	})
}

func (a *app) pluginSubtitleMenu(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	prefix := "pl-" + p.id
	subOn := pl.subIdx >= 0 || pl.embedSubNum != 0
	hasAnySubs := len(pl.subTracks) > 0 || len(pl.mkvSubTracks) > 0
	label := "字幕"
	switch {
	case a.aiSub.on:
		label = "AI 字幕"
	case subOn:
		label = "字幕"
	case hasAnySubs:
		label = "字幕关"
	}
	btn := chip(c.Key(prefix+"-subtitle"), label, a.aiSub.on || subOn)
	btn.Label(tl("字幕：" + label))
	key := pl.aiSubKey()
	menuW := onOff(hasAnySubs, float32(280), 184)
	a.pickerMenu(c, prefix+"-subtitle-menu", btn, &pl.subtitleOpen, menuW, func() {
		if choice(c, "关闭字幕", !a.aiSub.on && !subOn).Clicked() {
			pl.subtitleOpen = false
			a.setAISubEnabled(false)
			pl.subOff = true
			pl.embedSubNum = 0
			pl.embedSubAuto = true
			a.pluginLoadSubtitleTrack(p, pl, -1)
		}
		if hasAnySubs {
			ui.Scroll(c.Key(prefix + "-sub-list")).MaxHeight(300).Shrink(0).Gap(1).Children(func() {
				for i, tr := range pl.subTracks {
					idx := i
					track := tr
					lbl := pluginFirstNonEmpty(track.Label, track.Lang, fmt.Sprintf("字幕 %d", idx+1))
					on := !a.aiSub.on && pl.embedSubNum == 0 && idx == pl.subIdx
					row := ui.ButtonBase(c.Key(fmt.Sprintf("%s-sub-ext:%d:%s", prefix, idx, track.ID))).
						Role(ui.RoleMenuItemRadio).Checked(on).Height(30).PaddingX(10).Radius(7).
						AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(rawStr(lbl))
					if row.Hovered() {
						row.Background(vid.press)
					}
					row.Children(func() {
						rawText(c, lbl).FontSize(12.5).FontWeight(onOff(on, 700, 500)).
							TextColor(onOff(on, vid.accent, vid.text)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					})
					if row.Clicked() {
						pl.subtitleOpen = false
						a.preferNativeSubtitles(key)
						a.pluginLoadSubtitleTrack(p, pl, idx)
					}
				}
				embedLabels := make(map[string]int, len(pl.mkvSubTracks))
				for i, s := range pl.mkvSubTracks {
					sub := s
					title := pluginFirstNonEmpty(sub.Label, fmt.Sprintf("字幕 %d", i+1))
					n := embedLabels[title] + 1
					embedLabels[title] = n
					if n > 1 {
						title = fmt.Sprintf("%s (%d)", title, n)
					}
					on := !a.aiSub.on && pl.embedSubNum == sub.TrackNum
					row := ui.ButtonBase(c.Key(fmt.Sprintf("%s-sub-embed:%d", prefix, sub.TrackNum))).
						Role(ui.RoleMenuItemRadio).Checked(on).Row().Gap(6).Padding(6, 10).Radius(7).
						AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(rawStr(tl("内嵌") + " · " + title))
					if row.Hovered() {
						row.Background(vid.press)
					}
					row.Children(func() {
						ui.Row(c).Height(18).PaddingX(5).Radius(4).AlignItems(ui.Center).
							Background(onOff(on, vid.accent.Alpha(0.22), ui.RGBA(255, 255, 255, 0.12))).Children(func() {
							ui.Text(c, tl("内嵌")).FontSize(10.5).FontWeight(700).TextColor(onOff(on, vid.accent, vid.text.Alpha(0.75))).SingleLine()
						})
						rawText(c, title).FontSize(12.5).FontWeight(onOff(on, 700, 500)).
							TextColor(onOff(on, vid.accent, vid.text)).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					})
					if row.Clicked() {
						pl.subtitleOpen = false
						a.preferNativeSubtitles(key)
						if pl.embedSubNum != sub.TrackNum {
							a.pluginSelectEmbeddedSubtitle(pl, sub.TrackNum)
						}
					}
				}
			})
		}
		a.aiSubMenuItems(c, prefix+"-sub", func() { pl.subtitleOpen = false }, nil)
		a.subtitleSizeRow(c, prefix+"-sub-size")
	})
}

func (a *app) pluginSpeedMenu(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	prefix := "pl-" + p.id
	sp := a.speedOf(p.mode())
	label := "倍速"
	if math.Abs(sp-1) > 0.01 {
		label = strconv.FormatFloat(sp, 'f', -1, 64) + "x"
	}
	btn := chip(c.Key(prefix+"-speed"), label, math.Abs(sp-1) > 0.01)
	btn.Label(tl("倍速：" + label))
	a.pickerMenu(c, prefix+"-speed-menu", btn, &pl.speedOpen, 84, func() {
		for _, s := range pluginPlayerSpeeds {
			name := strconv.FormatFloat(s, 'f', -1, 64) + "x"
			if choice(c, name, math.Abs(s-sp) < 0.01).Clicked() {
				pl.speedOpen = false
				a.setSpeed(p.mode(), s)
			}
		}
	})
}

func (a *app) pluginVolumeButton(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	prefix := "pl-" + p.id
	icon := iconVolume
	if a.muted || a.volume == 0 {
		icon = iconMuted
	}
	btn := iconButton(c.Key(prefix+"-volume"), icon, 17, white, "音量").HandleInput(a.volumeWheel(a.nudgeVolume))
	a.volumeMenu(c, prefix+"-volume-menu", btn, &pl.volumeOpen, a.nudgeVolume, func() {
		if v, ok := a.volumeControl(c, prefix+"-volume", "音量大小", a.loudness(), &a.bar().held); ok {
			a.setVolume(v, false)
		}
	})
}
