package app

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

const (
	pluginHoverPreviewDefaultLoop = 15 * time.Second
	pluginHoverPreviewMaxLoop     = 30 * time.Second
	pluginPreviewImageMaxBytes    = 16 << 20
)

type pluginHoverPreview struct {
	cover   uint64
	cardID  string
	since   time.Time
	player  *pluginPlayer
	sound   bool
	maxLoop time.Duration
	img     *images // optional custom-header image loader when PreviewHeaders are set
}

func (a *app) pluginStopHoverPreview(p *pluginApp) {
	if p == nil || p.hoverPreview == nil {
		return
	}
	pv := p.hoverPreview
	p.hoverPreview = nil
	if pv.player != nil {
		pv.player.releasePlayer()
		pv.player = nil
	}
	if pv.img != nil {
		pv.img.clear()
		pv.img = nil
	}
}

func (a *app) pluginCardHoverPreview(c *ui.Context, p *pluginApp, cover ui.Element, card plugin.CatalogCard) {
	if a == nil || p == nil {
		return
	}
	pv := p.hoverPreview
	if a.pluginModalOpen() || a.pluginPlayingFor(p) || !card.HasHoverPreview() || !cover.Hovered() {
		if pv != nil && pv.cover == cover.ID() {
			a.pluginStopHoverPreview(p)
		}
		return
	}
	if pv == nil || pv.cover != cover.ID() {
		a.pluginStopHoverPreview(p)
		pv = &pluginHoverPreview{
			cover:  cover.ID(),
			cardID: card.ID,
			since:  c.Now(),
		}
		p.hoverPreview = pv
		cover.OnUnmount(func() {
			if p.hoverPreview == pv {
				a.pluginStopHoverPreview(p)
			}
		})
	}
	if wait := pickHoverDelay - c.Now().Sub(pv.since); wait > 0 {
		c.After(wait)
		return
	}

	if spec, ok := card.EffectivePreviewVideo(); ok {
		a.pluginRenderHoverVideoPreview(c, p, pv, card, spec)
		return
	}
	a.pluginRenderHoverFramePreview(c, p, pv, cover, card)
}

func (a *app) pluginRenderHoverVideoPreview(c *ui.Context, p *pluginApp, pv *pluginHoverPreview, card plugin.CatalogCard, spec plugin.PreviewVideo) {
	if pv.player == nil {
		pv.maxLoop = pluginHoverPreviewDefaultLoop
		if spec.DurationSec > 0 {
			if d := pluginSecDuration(spec.DurationSec); d > 0 {
				pv.maxLoop = min(d, pluginHoverPreviewMaxLoop)
			}
		}
		pv.player = &pluginPlayer{pluginID: p.id, card: card}
		a.pluginLoadHoverPreview(p, pv, spec)
	}
	pl := pv.player
	if pl == nil || pl.pl.vp == nil {
		return
	}
	gain, muted := a.sound(p.mode())
	at := pl.currentPos()
	loopLimit := pv.maxLoop
	if loopLimit <= 0 {
		loopLimit = pluginHoverPreviewDefaultLoop
	}
	if !pl.paused && (at >= loopLimit || pl.ended(at, pl.duration())) {
		pl.seekMedia(0)
		pl.playMedia(gain, muted || !pv.sound)
	}
	video(c, pl.pl.vp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).PassThrough()
	previewControls(c, &pl.paused, &pv.sound, func() {
		if pl.paused {
			pl.pauseMedia()
		} else {
			pl.playMedia(gain, muted || !pv.sound)
		}
	})
}

func (a *app) pluginLoadHoverPreview(p *pluginApp, pv *pluginHoverPreview, spec plugin.PreviewVideo) {
	if p == nil || pv == nil || pv.player == nil || strings.TrimSpace(spec.URL) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
	pv.player.cancel = cancel

	headers := map[string]string{}
	if ref := strings.TrimSpace(p.manifest.Network.ImageReferer); ref != "" {
		headers["Referer"] = ref
	}
	maps.Copy(headers, spec.Headers)
	if len(headers) == 0 {
		headers = nil
	}
	var mc *http.Client
	if p.inst != nil {
		mc = p.inst.MediaClient()
	}
	opts := media.StreamOptions{
		Headers:   headers,
		Client:    mc,
		FilterAds: false,
	}
	rawURL := strings.TrimSpace(spec.URL)
	urlKind := strings.TrimSpace(spec.URLKind)

	go func() {
		opened, err := a.openPluginResolvedStream(ctx, rawURL, urlKind, false, false, opts, false)
		if err != nil {
			cancel()
			return
		}
		// A closed window may never run the queued callback.
		drop := context.AfterFunc(ctx, opened.close)
		a.post(func() {
			if !drop() {
				return
			}
			cancel()
			if !a.pluginAlive(p) || p.hoverPreview != pv || pv.player == nil {
				opened.close()
				return
			}
			pv.player.cancel = nil
			pv.player.pl = opened
			pv.player.playMedia(0, true)
		})
	}()
}

func (a *app) pluginRenderHoverFramePreview(c *ui.Context, p *pluginApp, pv *pluginHoverPreview, cover ui.Element, card plugin.CatalogCard) {
	px, _, over := cover.PointerPosition()
	bounds := cover.Bounds()
	frac := float32(0)
	if over && bounds.W > 0 {
		frac = max(0, min(1, px/bounds.W))
	}

	var headers map[string]string
	if len(card.PreviewHeaders) > 0 {
		headers = card.PreviewHeaders
	}
	if card.PreviewSprites != nil && len(card.PreviewSprites.Headers) > 0 {
		merged := map[string]string{}
		maps.Copy(merged, headers)
		maps.Copy(merged, card.PreviewSprites.Headers)
		headers = merged
	}
	im := p.img
	if len(headers) > 0 {
		if pv.img == nil {
			pv.img = a.newPluginPreviewImages(p, headers)
		}
		im = pv.img
	}
	if im == nil {
		return
	}

	drewFrame := false
	if card.PreviewSprites.HasAny() {
		dur := pluginSecDuration(card.DurationSec)
		if fr := card.PreviewSprites.ToMediaFrames(dur); fr != nil {
			t := pluginHoverSpriteTime(fr, dur, frac)
			if url, fx, fy, fw, fh, ok := fr.At(t); ok {
				if bmp := im.getSized(url, min(fr.SheetSize(), frameSheetEdge)); bmp != nil {
					if src, ok := pluginFrameSrcRect(bmp, fr, fx, fy, fw, fh); ok {
						drewFrame = true
						ui.Box(c.Key("pl-hover-sprite")).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Label(tl("预览画面")).
							Draw(func(painter *ui.Painter, r ui.Rect) {
								painter.ImageRegion(bmp, src, r, ui.ImageOptions{})
							})
					}
				}
			}
		} else if url, ok := card.PreviewSprites.WholeFrameURLAtFraction(frac); ok {
			if bmp := im.getSized(url, coverEdge); bmp != nil {
				drewFrame = true
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).PassThrough().Label(tl("预览画面"))
			}
		}
	}
	if !drewFrame {
		if imgs := card.EffectivePreviewImages(); len(imgs) > 0 {
			idx := min(len(imgs)-1, int(frac*float32(len(imgs))))
			if bmp := im.getSized(imgs[idx], coverEdge); bmp != nil {
				drewFrame = true
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).PassThrough().Label(tl("预览画面"))
			}
		}
	}
	if drewFrame {
		accent := pal.accent
		f := frac
		ui.Box(c.Key("pl-hover-scrub")).Absolute().Left(0).Right(0).Bottom(0).Height(3).PassThrough().Draw(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(r, ui.RGBA(0, 0, 0, 0.35), 0)
			if f > 0 {
				painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * f, H: r.H}, accent, 0)
			}
		})
	}
}

func pluginHoverSpriteTime(fr *media.Frames, dur time.Duration, frac float32) time.Duration {
	if fr == nil || fr.N <= 0 {
		return 0
	}
	if dur > 0 {
		return time.Duration(float64(dur) * float64(frac))
	}
	if len(fr.Times) > 0 {
		idx := min(len(fr.Times)-1, int(frac*float32(len(fr.Times))))
		return fr.Times[idx]
	}
	idx := min(fr.N-1, int(frac*float32(fr.N)))
	return time.Duration(idx) * fr.Interval
}

func pluginFrameSrcRect(bmp *ui.Bitmap, fr *media.Frames, fx, fy, fw, fh int) (ui.Rect, bool) {
	if bmp == nil || fr == nil || fw <= 0 || fh <= 0 || fr.Cols <= 0 || fr.Rows <= 0 || fr.W <= 0 || fr.H <= 0 {
		return ui.Rect{}, false
	}
	bw, bh := bmp.Size()
	k := float32(1)
	if fr.SheetSize() > frameSheetEdge && max(bw, bh) >= frameSheetEdge-1 {
		k = max(float32(bw)/float32(fr.Cols*fr.W), float32(bh)/float32(fr.Rows*fr.H))
	}
	src := ui.Rect{X: float32(fx) * k, Y: float32(fy) * k, W: float32(fw) * k, H: float32(fh) * k}
	if src.X+src.W > float32(bw)+0.5 || src.Y+src.H > float32(bh)+0.5 {
		return ui.Rect{}, false
	}
	return src, true
}

func (a *app) newPluginPreviewImages(p *pluginApp, headers map[string]string) *images {
	if a == nil || p == nil {
		return nil
	}
	hdrs := maps.Clone(headers)
	var hc *http.Client
	if p.inst != nil {
		hc = p.inst.MediaClient()
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	referer := strings.TrimSpace(p.manifest.Network.ImageReferer)
	pid := p.id
	im := newImages(func(rawURL string) ([]byte, error) {
		if fetcher, ok := p.inst.(plugin.ImageFetcher); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			data, _, handled, err := fetcher.FetchImage(ctx, rawURL)
			cancel()
			if handled {
				return data, err
			}
		}
		u, err := url.Parse(strings.TrimSpace(rawURL))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, fmt.Errorf("plugin %s: invalid preview image url", pid)
		}
		if testing.Testing() {
			host := u.Hostname()
			if host != "127.0.0.1" && host != "localhost" && host != "::1" {
				return nil, fmt.Errorf("plugin %s: external preview image disabled in unit test", pid)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", pluginWebUserAgent)
		if referer != "" {
			req.Header.Set("Referer", referer)
		}
		for k, v := range hdrs {
			if strings.TrimSpace(k) != "" {
				req.Header.Set(k, v)
			}
		}
		resp, err := hc.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("plugin %s preview image http %d", pid, resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, pluginPreviewImageMaxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > pluginPreviewImageMaxBytes {
			return nil, fmt.Errorf("plugin %s: preview image too large", pid)
		}
		return data, nil
	}, a.post)
	im.releasePixels = a.win != nil
	return im
}

func (a *app) pluginInitSeekPreview(p *pluginApp, pl *pluginPlayer, stream plugin.ResolvedStream) {
	if pl == nil {
		return
	}
	a.pluginClearSeekPreview(pl)
	spec := stream.EffectivePreviewSprites()
	if !spec.HasAny() {
		return
	}
	dur := pl.duration()
	pl.previewSpec = spec
	pl.previewFrames = spec.ToMediaFrames(dur)
	pl.previewFramesDur = dur
	if len(spec.Headers) > 0 || len(stream.Headers) > 0 {
		hdrs := map[string]string{}
		maps.Copy(hdrs, stream.Headers)
		maps.Copy(hdrs, spec.Headers)
		if len(hdrs) > 0 {
			pl.previewImg = a.newPluginPreviewImages(p, hdrs)
		}
	}
}

func (a *app) pluginClearSeekPreview(pl *pluginPlayer) {
	if pl == nil {
		return
	}
	pl.previewSpec = nil
	pl.previewFrames = nil
	pl.previewFramesDur = 0
	if pl.previewImg != nil {
		pl.previewImg.clear()
		pl.previewImg = nil
	}
}

// pluginSeekPreviewFor returns the image cache and *media.Frames to pass to
// Desktop's seekTip popup for hoverAt on pl's progress bar.
func (a *app) pluginSeekPreviewFor(p *pluginApp, pl *pluginPlayer, hoverAt, dur time.Duration) (*images, *media.Frames) {
	if a == nil || p == nil || pl == nil || a.pipOn || pl.previewSpec == nil {
		return nil, nil
	}
	if pl.previewImg == nil && (len(pl.previewSpec.Headers) > 0 || len(pl.stream.Headers) > 0) {
		hdrs := map[string]string{}
		maps.Copy(hdrs, pl.stream.Headers)
		maps.Copy(hdrs, pl.previewSpec.Headers)
		if len(hdrs) > 0 {
			pl.previewImg = a.newPluginPreviewImages(p, hdrs)
		}
	}
	im := pl.previewImg
	if im == nil {
		im = p.img
	}
	if im == nil {
		return nil, nil
	}
	if pl.previewFrames == nil || (pl.previewFramesDur == 0 && dur > 0) {
		pl.previewFrames = pl.previewSpec.ToMediaFrames(dur)
		pl.previewFramesDur = dur
	}
	if pl.previewFrames != nil {
		return im, pl.previewFrames
	}
	// Fallback for standalone frame URLs that omitted explicit pixel dimensions:
	// decode the frame image and synthesize a 1x1 media.Frames matching its bitmap
	// so Desktop's seekTip renders it identically to sprite sheets.
	url, ok := pl.previewSpec.WholeFrameURLAt(hoverAt, dur)
	if !ok {
		return nil, nil
	}
	bmp := im.getSized(url, thumbEdge)
	if bmp == nil {
		return nil, nil
	}
	bw, bh := bmp.Size()
	if bw <= 0 || bh <= 0 {
		return nil, nil
	}
	return im, &media.Frames{
		URLs:     []string{url},
		N:        1,
		Cols:     1,
		Rows:     1,
		W:        bw,
		H:        bh,
		Interval: time.Second,
	}
}
