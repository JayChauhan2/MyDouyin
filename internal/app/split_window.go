package app

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// splitWindowTitle returns the window title key for the detached secondary
// window (#431), passed through tl() when creating or updating a.splitWin.
func (a *app) splitWindowTitle() string {
	side := a.split.side
	if !a.split.on || side == modeNone {
		return "MyDouyin 副屏窗口"
	}
	return a.modeTitle(side) + " 副屏窗口"
}

func (a *app) syncSplitWindowTitle() {
	if a.splitWin != nil {
		a.splitWin.SetTitle(tl(a.splitWindowTitle()))
	}
}

func (a *app) splitWinFullScreen() bool {
	if a.splitWin != nil {
		return a.splitWin.IsFullScreen()
	}
	return a.split.winFS
}

func (a *app) toggleSplitWindowFullScreen() {
	if a.splitWin != nil {
		a.splitWin.ToggleFullScreen()
	} else {
		a.split.winFS = !a.split.winFS
	}
	a.redraw()
}

func (a *app) setSplitWindowFullScreen(on bool) {
	if a.splitWin != nil {
		a.splitWin.SetFullScreen(on)
	} else {
		a.split.winFS = on
	}
	a.redraw()
}

func (a *app) toggleSplitWindowPin() {
	a.setSplitWindowPin(!a.split.winPinned)
}

func (a *app) setSplitWindowPin(on bool) {
	a.split.winPinned = on
	if a.splitWin != nil {
		a.splitWin.SetAlwaysOnTop(on)
	}
	a.split.toast = onOff(on, "副屏窗口已置顶", "已取消副屏窗口置顶")
	a.redraw()
}

func (a *app) toggleSideMute() {
	silent := a.split.sideMuted || a.sideVolume() == 0
	v := a.sideVolume()
	if silent && v == 0 {
		v = 0.5
	}
	a.setSideVolume(v, !silent)
}

func (a *app) nudgeSideVolume(d float64) {
	a.setSideVolume(nudgedVolume(a.sideVolume(), d), false)
}

// ensureSplitWindow creates a.splitWin on the single running process when
// a.win != nil, or focuses it when already open. In headless unit tests where
// a.win == nil, detached state runs without an OS window so a second ui.Tester
// can drive splitWindowView directly.
func (a *app) ensureSplitWindow() {
	if a.win == nil {
		return
	}
	if a.splitWin != nil {
		a.syncSplitWindowTitle()
		a.splitWin.SetAlwaysOnTop(a.split.winPinned)
		a.focusSplitWindow()
		return
	}
	sideMode := a.split.side
	if sideMode == modeNone {
		sideMode = a.mode
	}
	p := a.paletteFor(a.isDarkFor(sideMode), sideMode)
	a.split.winBg = p.bgHex
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:           tl(a.splitWindowTitle()),
		Width:           1024,
		Height:          640,
		MinWidth:        420,
		MinHeight:       260,
		StateKey:        "secondary",
		BackgroundColor: p.bgHex,
		Content:         ui.View(a.splitWindowView),
	})
	a.splitWin = w
	w.SetAlwaysOnTop(a.split.winPinned)
	w.OnBlur(a.windowBlurred)
	w.OnFocus(a.cameBack)
	w.OnLeaveFullScreen(func() {
		if a.splitWin == w {
			w.SetAlwaysOnTop(a.split.winPinned)
		}
	})
	a.followWhileMinimized(w)
	w.OnClosed(func() {
		if a.splitWin == w {
			a.splitWin = nil
			a.split.winBg = ""
			a.split.winFS = false
			a.splitClose()
		}
	})
}

func (a *app) focusSplitWindow() {
	if a.splitWin == nil {
		return
	}
	if a.splitWin.IsMinimized() {
		a.splitWin.Restore()
	}
	a.splitWin.Show()
	a.splitWin.Focus()
	a.splitWin.Invalidate()
}

// closeSplitWindow tears down the OS secondary window without mutating split
// playback state itself; callers either dock back (dockSplitWindow) or stop
// side playback (splitClose / main window OnClosed).
func (a *app) closeSplitWindow() {
	a.splitVideo.hide()
	a.splitVideo.player = nil
	a.split.winBg = ""
	a.split.winFS = false
	a.split.badgeMenu = false
	if a.splitWin != nil {
		w := a.splitWin
		a.splitWin = nil
		w.Close()
	}
}

// detachSplitWindow pops an active in-window split pane out into the
// independent secondary window (a.splitWin), giving a.win back 100% of its
// room without interrupting playback.
func (a *app) detachSplitWindow() {
	if !a.split.on {
		a.openSplitWindow(modeNone)
		return
	}
	if a.split.detached {
		a.focusSplitWindow()
		a.redraw()
		return
	}
	a.splitVideo.hide()
	a.splitVideo.player = nil
	a.split.detached = true
	a.split.zoomed = false
	a.split.menu = sideMenuNone
	a.split.badgeMenu = false
	a.redrawerMode(a.mode)
	a.ensureSplitWindow()
	a.redraw()
}

// dockSplitWindow ("收回分屏") docks the secondary window back into a.win's
// side-by-side split view without stopping playback.
func (a *app) dockSplitWindow() {
	if !a.split.on || !a.split.detached {
		return
	}
	a.splitVideo.hide()
	a.splitVideo.player = nil
	a.split.detached = false
	a.split.zoomed = false
	a.split.menu = sideMenuNone
	a.split.badgeMenu = false
	a.closeSplitWindow()
	a.redrawerMode(a.mode)
	a.showMain()
	a.redraw()
}

func (a *app) fallbackMainMode(leaving appMode) appMode {
	back := a.split.prev
	if back == leaving || back == modeNone {
		return modeDouyin
	}
	return back
}

// openSplitWindow opens or focuses the detached secondary window (#431) for
// mode m (or chooses a sensible mode when m == modeNone). When m is currently
// active in the main window (e.g. popping MyLive or MyBili out to Monitor 2),
// m moves into the secondary window with its playback preserved while the main
// window switches back to the previous mode (or MyDouyin) at 100% full width.
func (a *app) openSplitWindow(m appMode) {
	a.brandMenuOpen = false
	a.split.badgeMenu = false

	if m == modeNone {
		if a.split.on {
			if !a.split.detached {
				a.detachSplitWindow()
			} else {
				a.ensureSplitWindow()
				a.focusSplitWindow()
				a.redraw()
			}
			return
		}
		if a.mode == modeLive || a.movable(a.mode) {
			m = a.mode
		} else {
			m = a.defaultSplitSide()
		}
	}

	if m != modeNone && !sideable(m) {
		if (m == modeDouyin || m == modeTikTok) && sideable(a.mode) {
			a.splitVideo.hide()
			a.splitVideo.player = nil
			a.mainVideo.hide()
			a.mainVideo.player = nil
			if a.mode == modeLive {
				a.liveDetachCellSurfaces()
			}
			a.split.detached = true
			a.splitSwapIn(m)
			a.ensureSplitWindow()
			a.redraw()
			return
		}
		a.toast = a.modeTitle(m) + " 仅支持在主窗口使用"
		a.redraw()
		return
	}

	if m == a.mode && sideable(m) {
		a.mainVideo.hide()
		a.mainVideo.player = nil
		a.splitVideo.hide()
		a.splitVideo.player = nil
		if m == modeLive {
			a.liveDetachCellSurfaces()
		}
		leftYT := false
		if old := a.split.side; a.split.on && old != modeNone && old != m {
			a.suspendMode(old)
			leftYT = old == modeYouTube
		}
		wasSplit := a.split.on
		a.split.on = true
		a.split.detached = true
		a.split.zoomed = false
		a.split.setSide(m)
		a.split.sideMuted, a.split.sideVolumeSet, a.split.picker.open = a.muted, false, false
		if leftYT {
			a.ytWeb.touch()
		}
		if !wasSplit {
			a.split.winPinned = false
		}
		back := a.fallbackMainMode(m)
		a.switchMode(back)
		a.ensureSplitWindow()
		a.syncSplitWindowTitle()
		a.redraw()
		return
	}

	if !a.split.on {
		a.splitVideo.hide()
		a.splitVideo.player = nil
		a.split.on = true
		a.split.detached = true
		a.split.zoomed = false
		a.split.winPinned = false
		a.split.sideMuted, a.split.sideVolumeSet, a.split.picker.open = false, false, false
		a.split.setSide(modeNone)
		if m != modeNone {
			a.splitSetSide(m)
		}
	} else {
		if !a.split.detached {
			a.splitVideo.hide()
			a.splitVideo.player = nil
			a.split.detached = true
			a.split.zoomed = false
			a.redrawerMode(a.mode)
		}
		if m != modeNone && a.split.side != m {
			a.splitVideo.hide()
			a.splitVideo.player = nil
			a.splitSetSide(m)
		}
	}
	a.ensureSplitWindow()
	a.syncSplitWindowTitle()
	a.redraw()
}

// splitTogglePicker ("切换内容") opens or closes the secondary window's
// built-in content picker so the user can switch rooms, videos, dramas, or
// channels right on Monitor 2.
func (a *app) splitTogglePicker() {
	if a.split.side == modeNone {
		a.toggleSideMenu(sideMenuMode)
		return
	}
	if a.split.side == modeFanqie {
		a.toggleSideMenu(sideMenuMode)
		return
	}
	a.splitSearch()
}

func (a *app) splitWindowEscape() {
	if a.split.winMenus.dismiss() { // a bar's menu first (#1296)
		a.redraw()
		return
	}
	if a.split.picker.open {
		if _, playing := a.sidePlayback(); playing {
			a.split.picker.open = false
			a.redraw()
			return
		}
	}
	if a.splitWinFullScreen() {
		a.setSplitWindowFullScreen(false)
	}
}

// splitWindowView renders the detached secondary window (#431).
func (a *app) splitWindowView(c *ui.Context) {
	a.beginMenus(&a.split.winMenus)
	prevPal := pal
	defer func() { pal = prevPal }()

	sideMode := a.split.side
	if sideMode == modeNone {
		sideMode = a.mode
	}
	pal = a.paletteFor(a.isDarkFor(sideMode), sideMode)
	t := onOff(pal.dark, baseDark, baseLight)
	t.Background, t.Text, t.TextMuted = ui.Color{}, pal.text, pal.muted
	t.Accent, t.AccentText = pal.accent, white
	t.Inverse, t.InverseText = onOff(pal.dark, white, ui.Hex("#11141e")), onOff(pal.dark, ui.Hex("#11141e"), white)
	t.Selection = pal.accent.Alpha(0.35)
	t.Font = a.effectiveUIFont()
	if a.splitWin != nil && a.split.winBg != pal.bgHex {
		a.split.winBg = pal.bgHex
		_ = a.splitWin.SetBackgroundColor(pal.bgHex)
	}
	c.SetZoom(a.fitZoom())
	c.SetTheme(&t)

	a.syncAwake()

	sp, playing := a.sidePlayback()
	if playing && sp.tick != nil {
		sp.tick()
	}

	side := a.split.side
	book := side == modeFanqie
	picking := side != modeNone && !book && (a.split.picker.open || !playing)
	fqFocused := book && a.fq != nil && a.fq.inputFocused(c)
	textFocused := c.Focused(a.split.picker.searchBox) || fqFocused || c.FocusTakesText()

	c.OnShortcut(0, ui.KeyEscape, a.splitWindowEscape)
	a.windowPinKeys(c, true, a.toggleSplitWindowPin)
	a.windowZoomKeys(c, true)

	root := ui.Box(c.Key("split-win-root")).Fill().Font(t.Font)
	a.dragTrack.watch(root)

	if !textFocused {
		if !book && playing && sp.toggle != nil {
			toggleSide := func() {
				if !c.ShortcutRepeated() {
					sp.toggle()
					a.redraw()
				}
			}
			for _, k := range a.bound(actPlayPause).combos {
				root.OnShortcut(k.mods, k.key, toggleSide)
				c.OnShortcut(k.mods, k.key, toggleSide)
			}
		}
		if !book {
			c.OnShortcut(0, ui.KeyM, func() {
				if !c.ShortcutRepeated() {
					a.toggleSideMute()
					a.redraw()
				}
			})
		}
		for _, fk := range []ui.Key{ui.KeyF, ui.KeyH} {
			key := fk
			c.OnShortcut(0, key, func() {
				if !c.ShortcutRepeated() {
					a.toggleSplitWindowFullScreen()
				}
			})
		}
		if book && a.fq != nil && a.fqTTSActiveForReader(a.fq, &a.fq.reader) {
			a.volumeKeys(c, false, a.nudgeSideVolume)
		}
		if !book && !picking {
			a.volumeKeys(c, true, func(d float64) {
				a.nudgeSideVolume(d)
				a.redraw()
			})
			if !sp.live && sp.seek != nil {
				c.OnShortcut(0, ui.KeyLeft, func() {
					sp.seek(max(0, sp.at-a.seekStep()))
					a.redraw()
				})
				c.OnShortcut(0, ui.KeyRight, func() {
					target := sp.at + a.seekStep()
					if sp.dur > 0 {
						target = min(sp.dur, target)
					}
					sp.seek(target)
					a.redraw()
				})
			}
			if sp.step != nil {
				c.OnShortcut(0, ui.KeyPageUp, func() {
					if !c.ShortcutRepeated() && sp.canPrev {
						sp.step(-1)
						a.redraw()
					}
				})
				c.OnShortcut(0, ui.KeyPageDown, func() {
					if !c.ShortcutRepeated() && sp.canNext {
						sp.step(1)
						a.redraw()
					}
				})
			}
		}
	}

	w, _ := a.sideRoom(c)
	root.Children(func() {
		a.sidePane(c, sp, playing, w)
	})

	if a.split.search {
		a.split.search = false
		c.Resolve(a.split.picker.searchBox).Focus()
	}
	if book && a.fq != nil && c.Focused(a.fq.searchBox) {
		a.fqSearchList(c)
	}
	if a.dragTrack.settle() {
		c.Invalidate()
	}
	if a.split.toast != "" {
		log.Printf("splitWin toast: %s", a.split.toast)
		c.Toast(tl(a.split.toast))
		a.split.toast = ""
	}
	if a.win == nil && a.toast != "" {
		log.Printf("toast: %s", a.toast)
		c.Toast(tl(a.toast))
		a.toast = ""
	}
}

// detachedSideHeader renders the secondary window's top toolbar controls:
// mode switcher, stream/video title, 切换内容, 与主屏互换, 收回分屏, 置顶, and 全屏.
func (a *app) detachedSideHeader(c *ui.Context, sp sidePlay, book bool, sideW float32) {
	side := a.split.side
	wide := sideW >= 680
	actionBtn := func(key string, icon *ui.SVG, text, tip string, active bool) bool {
		b := ui.ButtonBase(c.Key(key)).Row().Height(30).PaddingX(onOff(wide, float32(10), 8)).Gap(5).Radius(8).
			AlignItems(ui.Center).Shrink(0).FocusRing(false).Label(tl(text)).Tooltip(tl(tip))
		switch {
		case active:
			b.Background(pal.accent.Alpha(onOff(b.Hovered(), float32(0.22), 0.14))).Border(1, pal.accent.Alpha(0.45))
		case b.Hovered():
			b.Background(pal.press)
		}
		ink := onOff(active, pal.accent, pal.text)
		b.Children(func() {
			ui.Icon(c, icon).Size(14, 14).TextColor(ink)
			if wide {
				ui.Text(c, tl(text)).FontSize(12.5).FontWeight(600).TextColor(ink).SingleLine()
			}
		})
		return b.Clicked()
	}

	a.sideModeSwitcher(c)
	title := sp.title
	if title == "" && side != modeNone {
		title = a.modeAboutOf(side).sub
	}
	ui.Text(c, tl(title)).FontSize(13).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)

	if side != modeNone {
		pickActive := !book && a.split.picker.open
		if actionBtn("split-win-pick", iconSearch, "切换内容", onOff(book, "切换副屏窗口频道", "在副屏窗口搜索或切换内容"), pickActive) {
			a.splitTogglePicker()
		}
		if actionBtn("split-win-swap", iconSwap, "与主屏互换", "交换主窗口与副屏窗口的内容和音量", false) {
			a.splitSwap()
		}
		if actionBtn("split-win-close-main", iconCloseMain, "关闭主栏", "关闭主栏，将副屏内容移回主窗口", false) {
			a.splitCloseMain()
			return
		}
	}
	if actionBtn("split-win-dock", iconPipBack, "收回分屏", "收回主窗口并排分屏（播放不中断）", false) {
		a.dockSplitWindow()
	}
	pinLabel := onOff(a.split.winPinned, "取消置顶", "置顶")
	if iconButton(c.Key("split-win-pin"), onOff(a.split.winPinned, iconPinFilled, iconPin), 15, onOff(a.split.winPinned, pal.accent, pal.text), pinLabel).
		Tooltip(tl(onOff(a.split.winPinned, "取消副屏窗口置顶", "置顶副屏窗口"))).Clicked() {
		a.toggleSplitWindowPin()
	}
	fs := a.splitWinFullScreen()
	fsLabel := onOff(fs, "退出全屏", "全屏")
	if iconButton(c.Key("split-win-fs"), onOff(fs, iconShrink, iconExpand), 15, onOff(fs, pal.accent, pal.text), fsLabel).
		Tooltip(tl(onOff(fs, "退出副屏窗口全屏 (F / Esc)", "副屏窗口全屏 (F / 双击画面)"))).Clicked() {
		a.toggleSplitWindowFullScreen()
	}
}
