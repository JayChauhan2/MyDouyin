package app

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

// dyScaleMode controls how a Douyin/TikTok live stream or video fills its stage (#455).
type dyScaleMode uint8

const (
	dyScaleFit dyScaleMode = iota
	dyScaleCover
	dyScaleStretch
	dyScale125
	dyScale150
	dyScale175
	dyScale200
)

const (
	dyZoomMin  float32 = 1.0
	dyZoomMax  float32 = 4.0
	dyZoomStep float32 = 0.1
)

type dyZoomState struct {
	zoom     float32
	panX     float32
	panY     float32
	dragX    float32
	dragY    float32
	dragging bool
	crop     *dyCropState
}

func (a *app) dyZoom() *dyZoomState { return &a.zoomState }

func (st *dyZoomState) pan(dx, dy float32) {
	st.crop = nil
	st.panX += dx
	st.panY += dy
}

func (a *app) hasCustomZoom() bool {
	return a.dyZoom().zoom > 1.005
}

func (a *app) effectiveVideoZoom() float32 {
	if st := a.dyZoom(); st.zoom > 1.005 {
		return st.zoom
	}
	return a.dyScale.option().zoom
}

func (a *app) resetVideoZoom() {
	a.zoomState = dyZoomState{zoom: dyZoomMin}
	a.dyScale = dyScaleFit
}

// zoomTo zooms st to z, within dyZoomMin..dyZoomMax: back at the least
// zoom, the picture is centered again.
func (st *dyZoomState) zoomTo(z float32) {
	st.crop = nil
	z = max(dyZoomMin, min(dyZoomMax, z))
	if z <= 1.01 {
		z = dyZoomMin
		st.panX, st.panY = 0, 0
	}
	st.zoom = float32(math.Round(float64(z)*100) / 100)
}

// level is st's zoom, 1 for one never zoomed.
func (st *dyZoomState) level() float32 { return max(st.zoom, dyZoomMin) }

// zoomed reports whether st shows the picture larger than its stage.
func (st *dyZoomState) zoomed() bool { return st.zoom > 1.005 }

// unzoom sets the picture back to its stage, centered, for a live room
// entered or left (#933). 智能去黑边 stays on.
func (st *dyZoomState) unzoom() {
	st.zoom, st.panX, st.panY, st.dragging = dyZoomMin, 0, 0, false
}

func zoomToast(z float32) string {
	return fmt.Sprintf("画面缩放：%d%%", int(math.Round(float64(z)*100)))
}

func (a *app) setVideoZoom(z float32) {
	st := a.dyZoom()
	st.zoomTo(z)
	if !st.zoomed() && a.dyScale.option().zoom > 1 {
		a.dyScale = dyScaleFit
	}
	if !a.scaleOpen { // its menu shows the zoom, and the toast would lie over the menu's buttons
		a.toast = zoomToast(st.zoom)
	}
}

// wheelZoom is the zoom z goes to for ev, a Ctrl/Cmd+Wheel turn or a
// trackpad pinch (#484, #933), and whether ev is one: a gesture that
// changes nothing, as a scroll's momentum, still is, and leaves z.
func wheelZoom(ev ui.InputEvent, z float32) (float32, bool) {
	switch ev.Kind {
	case ui.InputZoom:
		if ev.Scale <= 0 {
			return z, false
		}
		return z * ev.Scale, true
	case ui.InputScroll:
		if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
			return z, false
		}
		if ev.Momentum || ev.DY == 0 {
			return z, true
		}
		if ev.Precise {
			return z - ev.DY/160, true
		}
		return z + onOff(ev.DY < 0, dyZoomStep, -dyZoomStep), true
	default:
		return z, false
	}
}

// handleVideoZoomInput intercepts Ctrl/Cmd+Wheel and trackpad pinch gestures
// over the Douyin/TikTok video stage so they zoom the video instead of stepping
// to the previous/next feed item (#484).
func (a *app) handleVideoZoomInput(ev ui.InputEvent) bool {
	z := a.effectiveVideoZoom()
	next, ok := wheelZoom(ev, z)
	if ok && next != z {
		a.setVideoZoom(next)
	}
	return ok
}

// unzoomLiveRooms sets the picture back to its stage as s shows in place
// of what showed, if either is a live room (#933): a zoom and pan fit the
// room they were made in. A video keeps the zoom the one before had.
func (a *app) unzoomLiveRooms(s *slot) {
	was := a.zoomSlot
	a.zoomSlot = s
	if was != s && (was != nil && was.v.Live != nil || s != nil && s.v.Live != nil) {
		a.dyZoom().unzoom()
	}
}

type dyScaleOption struct {
	mode  dyScaleMode
	label string
	fit   ui.Fit
	zoom  float32
}

var dyScaleOptions = []dyScaleOption{
	{mode: dyScaleFit, label: "适应", fit: ui.Contain, zoom: 1},
	{mode: dyScaleCover, label: "铺满", fit: ui.Cover, zoom: 1},
	{mode: dyScaleStretch, label: "拉伸", fit: ui.FillBox, zoom: 1},
	{mode: dyScale125, label: "125%", fit: ui.Contain, zoom: 1.25},
	{mode: dyScale150, label: "150%", fit: ui.Contain, zoom: 1.5},
	{mode: dyScale175, label: "175%", fit: ui.Contain, zoom: 1.75},
	{mode: dyScale200, label: "200%", fit: ui.Contain, zoom: 2},
}

func (m dyScaleMode) option() dyScaleOption {
	if int(m) < len(dyScaleOptions) {
		return dyScaleOptions[m]
	}
	return dyScaleOptions[0]
}

func (m dyScaleMode) fit() ui.Fit     { return m.option().fit }
func (m dyScaleMode) isDefault() bool { return m == dyScaleFit }

// renderStageVideo paints the stage video using the active dyScale mode and
// any Ctrl/Cmd+Wheel zoom & pan (#455, #484), strictly clipping enlarged frames
// to the stage bounds.
func (a *app) renderStageVideo(c *ui.Context, vp videoPlayer, viewport ui.Element, radius float32) {
	st := a.dyZoom()
	if st.crop != nil && a.renderSmartCrop(c, vp, viewport, radius) {
		return
	}
	zoom := a.effectiveVideoZoom()
	renderScaledVideoWithPan(c, &a.mainVideo, vp, a.dyScale.fit(), zoom, &st.panX, &st.panY, viewport, radius)
}

func renderScaledVideo(c *ui.Context, surface *nativeSurface, vp videoPlayer, mode dyScaleMode, viewport ui.Element, radius float32) {
	opt := mode.option()
	renderScaledVideoWithPan(c, surface, vp, opt.fit, opt.zoom, nil, nil, viewport, radius)
}

func renderScaledVideoWithPan(c *ui.Context, surface *nativeSurface, vp videoPlayer, fit ui.Fit, zoom float32, panX, panY *float32, viewport ui.Element, radius float32) {
	if zoom <= 1 {
		if panX != nil {
			*panX = 0
		}
		if panY != nil {
			*panY = 0
		}
		surface.videoFit(c, vp, fit, ui.Element{}, radius).Fill().Fit(fit)
		return
	}
	stage := ui.Box(c.Key("dy-scale-stage")).Fill().Clip().PassThrough()
	last := stage.LayoutBounds()
	if (last.W <= 0 || last.H <= 0) && viewport.Valid() {
		if b := viewport.Bounds(); b.W > 0 && b.H > 0 {
			last = b
		}
	}
	stage.Draw(func(p *ui.Painter, r ui.Rect) {
		if r.W != last.W || r.H != last.H {
			p.After(0)
		}
	})
	stage.Children(func() {
		el := surface.videoFit(c, vp, fit, stage, radius).Fit(fit)
		if last.W > 0 && last.H > 0 {
			zw, zh := last.W*zoom, last.H*zoom
			var ox, oy float32
			if panX != nil && panY != nil {
				limitX, limitY := max(0, (zw-last.W)/2), max(0, (zh-last.H)/2)
				*panX = max(-limitX, min(*panX, limitX))
				*panY = max(-limitY, min(*panY, limitY))
				ox, oy = *panX, *panY
			}
			el.Absolute().Left((last.W-zw)/2+ox).Top((last.H-zh)/2+oy).Size(zw, zh)
		} else {
			el.Fill()
		}
	})
}

// dyScaleCompact reports whether the 画面 chip should use its short label so it
// fits alongside sibling controls on narrower stages (live bars have a wider
// base because of the live viewer badge, 弹幕, and 互动 chips).
func dyScaleCompact(w float32, live bool) bool {
	if w <= 0 {
		return false
	}
	if live {
		return w < 900
	}
	return w < 700
}

// scaleMenu renders the 画面 scale/aspect/zoom selector chip and popover in the
// Douyin/TikTok player bar for both live streams and VOD videos (#455, #484).
func (a *app) scaleMenu(c *ui.Context, w float32, live bool) {
	opt := a.dyScale.option()
	customZoom := a.hasCustomZoom()
	activeLabel := opt.label
	smart := a.dyZoom().crop != nil
	if smart {
		activeLabel = "智能去黑边"
	} else if customZoom {
		activeLabel = fmt.Sprintf("%d%%", int(math.Round(float64(a.effectiveVideoZoom())*100)))
	}
	active := !a.dyScale.isDefault() || customZoom || smart
	compact := dyScaleCompact(w, live)
	shown := "画面"
	if active && !compact {
		shown = "画面 · " + activeLabel
	}
	b := ui.ButtonBase(c.Key("scale")).Height(28).PaddingX(10).Radius(8).Center().FocusRing(false).Label(tl("画面：" + activeLabel)).Tooltip(tl("画面：" + activeLabel))
	if b.Hovered() || a.scaleOpen {
		b.Background(ui.RGBA(255, 255, 255, 0.12))
	}
	color := ui.RGBA(255, 255, 255, 0.55)
	if active || a.scaleOpen {
		color = white
	}
	b.Children(func() {
		ui.Text(c, tl(shown)).FontSize(12.5).FontWeight(600).TextColor(color).SingleLine()
	})
	if b.Clicked() {
		a.scaleOpen = !a.scaleOpen
		if a.scaleOpen {
			a.qualityOpen, a.speedOpen, a.volumeOpen, a.dmSettingsOpen, a.chaptersOpen, a.subtitleOpen = false, false, false, false, false, false
		}
	}
	a.barMenu(c, "scale-menu", b, &a.scaleOpen, 248, func() {
		if choice(c, "智能去黑边", smart).Clicked() {
			a.resetVideoZoom()
			if !smart {
				a.dyZoom().crop = &dyCropState{}
			}
			a.scaleOpen = false
		}
		for _, row := range [][]dyScaleOption{dyScaleOptions[:3], dyScaleOptions[3:]} {
			ui.Row(c).Children(func() {
				for _, o := range row {
					if choice(c, o.label, !smart && !customZoom && o.mode == a.dyScale).Grow(1).Clicked() {
						a.resetVideoZoom()
						a.dyScale = o.mode
						a.scaleOpen = false
					}
				}
			})
		}
		zoom := a.effectiveVideoZoom()
		button := func(label, text string, enabled bool) bool {
			b := ui.ButtonBase(c.Key(label)).Label(tl(label)).Height(30).Grow(1).Radius(7).Center().Disabled(!enabled)
			if enabled && (b.Hovered() || b.FocusVisible()) {
				b.Background(vid.press)
			}
			b.Children(func() {
				ui.Text(c, tl(text)).FontSize(14).TextColor(onOff(enabled, vid.text, vid.faint))
			})
			return b.Clicked()
		}
		ui.Row(c).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.06)).Radius(7).Children(func() {
			if button("缩小一级", "−", zoom > dyZoomMin) {
				a.setVideoZoom(zoom - dyZoomStep)
			}
			ui.Text(c, fmt.Sprintf("%.0f%%", zoom*100)).Width(60).TextAlign(ui.Center).FontSize(13).TextColor(white)
			if button("放大一级", "+", zoom < dyZoomMax) {
				a.setVideoZoom(zoom + dyZoomStep)
			}
		})
		ui.Row(c).Children(func() {
			for _, dir := range []struct {
				label string
				x, y  float32
			}{{"左", -24, 0}, {"上", 0, -24}, {"下", 0, 24}, {"右", 24, 0}} {
				if button(dir.label, dir.label, zoom > dyZoomMin) {
					a.dyZoom().pan(dir.x, dir.y)
				}
			}
			if button("重置缩放", "复位", active) {
				a.resetVideoZoom()
			}
		})
	})
}
