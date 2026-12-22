package app

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
	"douyin/internal/media"
)

// The window is laid out as Douyin's own, with less in it: a floating dock
// down the left (引力场, 精选, 推荐, 关注…), the search field centered along
// the top, and under it a grid of covers or the video playing. The components
// are MySpotify's: its buttons, its rows, its type sizes.

const (
	// barGutter is the room a scroll keeps clear for its bar, which MyGo
	// draws over the content 3 to 9 DIPs in from the edge: a list whose rows
	// keep this much clear themselves needs none.
	barGutter    = 12
	topBarHeight = 56
)

// pal is the window's colors, light or dark as the user chose (a.view sets
// it as each frame starts); vid is what sits over a video, always dark.
var pal, vid = darkPal, palette{
	bg:       ui.Hex("#161823"),
	raised:   ui.Hex("#21232e"),
	popover:  ui.Hex("#252632"),
	text:     ui.RGBA(255, 255, 255, 0.92),
	muted:    ui.RGBA(255, 255, 255, 0.6),
	faint:    ui.RGBA(255, 255, 255, 0.36),
	strong:   white,
	hairline: ui.RGBA(255, 255, 255, 0.08),
	hover:    ui.RGBA(255, 255, 255, 0.06),
	press:    ui.RGBA(255, 255, 255, 0.1),
	accent:   ui.Hex("#fe2c55"),
}

var systemUIFont = func() string {
	switch runtime.GOOS {
	case "darwin":
		return "system-ui"
	case "windows":
		return "system-ui, Microsoft YaHei UI"
	default:
		return "system-ui, Noto Sans CJK SC, Noto Sans SC"
	}
}()

var appFont = func() string {
	if runtime.GOOS == "darwin" {
		return "system-ui"
	}
	return "MiSans, HarmonyOS Sans SC, PingFang SC, Noto Sans SC, Source Han Sans SC, " + systemUIFont
}()

type uiFontPreset struct {
	value    string   // persisted in settings.UIFont ("" = default)
	label    string   // shown in Settings -> Appearance dropdown
	family   string   // primary comma-separated family list
	prefixes []string // family prefixes for variant matching on Windows single-weight packs
}

const uiFontCustomLabel = "自定义字体"

var uiFontPresets = []uiFontPreset{
	{value: "", label: "默认"},
	{value: "system-ui", label: "跟随系统", family: systemUIFont},
	{value: "HarmonyOS Sans SC", label: "HarmonyOS Sans SC", family: "HarmonyOS Sans SC, HarmonyOS Sans", prefixes: []string{"HarmonyOS Sans SC", "HarmonyOS Sans"}},
	{value: "MiSans", label: "MiSans", family: "MiSans, MiSans VF, MiSans Normal", prefixes: []string{"MiSans"}},
	{value: "LXGW WenKai", label: "霞鹜文楷", family: "LXGW WenKai, 霞鹜文楷, LXGW WenKai Screen, LXGW WenKai GB, LXGW WenKai GB Screen", prefixes: []string{"LXGW WenKai"}},
	{value: "Noto Sans SC", label: "思源黑体 / Noto Sans SC", family: "Noto Sans SC, Noto Sans CJK SC, Source Han Sans SC, Source Han Sans CN, 思源黑体", prefixes: []string{"Noto Sans SC", "Noto Sans CJK SC", "Source Han Sans SC", "Source Han Sans CN"}},
	{value: "PingFang SC", label: "苹方 / PingFang SC", family: "PingFang SC, PingFang, PingFangSC, 苹方-简, Hiragino Sans GB", prefixes: []string{"PingFang SC", "PingFangSC", "PingFang"}},
	{value: "Microsoft YaHei UI", label: "微软雅黑", family: "Microsoft YaHei UI, Microsoft YaHei", prefixes: []string{"Microsoft YaHei UI", "Microsoft YaHei"}},
}

type uiFontResolution struct {
	stack   string // comma-separated family stack passed to ui.Theme.Font
	matched string // first installed family matched in the system font list
	missing bool   // true when system fonts are known and chosen font matched none
}

var (
	sysFontsMu     sync.RWMutex
	sysFontsLoaded bool
	sysFontsStart  sync.Once
	sysFontsNames  []string
)

func isGenericFontFamily(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "system-ui", "sans-serif", "serif", "monospace", "ui-sans-serif", "ui-serif", "ui-monospace":
		return true
	default:
		return false
	}
}

func hasNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

func isUIFontPreset(value string) bool {
	value = strings.TrimSpace(value)
	for _, p := range uiFontPresets {
		if strings.EqualFold(p.value, value) {
			return true
		}
	}
	return false
}

func appendFontFallback(primary, fallback string) string {
	var out []string
	seen := map[string]bool{}
	add := func(list string) {
		for _, part := range strings.Split(list, ",") {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, name)
		}
	}
	add(primary)
	add(fallback)
	return strings.Join(out, ", ")
}

func uiFontVariantScore(suffix string) int {
	s := strings.ToLower(strings.TrimSpace(suffix))
	switch {
	case s == "" || s == "regular" || s == "normal" || s == "vf":
		return 0
	case s == "sc" || s == "sc regular" || s == "sc normal" || s == "cn" || s == "cn regular":
		return 1
	case s == "medium" || s == "sc medium" || s == "screen" || s == "gb" || s == "gb screen":
		return 2
	case strings.Contains(s, "italic") || strings.Contains(s, "oblique"):
		return 6
	case strings.Contains(s, "thin") || strings.Contains(s, "extralight") || strings.Contains(s, "ultralight") ||
		strings.Contains(s, "heavy") || strings.Contains(s, "black") || strings.Contains(s, "bold"):
		return 5
	case strings.Contains(s, "light") || strings.Contains(s, "demibold") || strings.Contains(s, "semibold"):
		return 4
	default:
		return 3
	}
}

func matchInstalledFontVariant(prefixes, installed []string) string {
	best := ""
	bestScore := 999
	for _, pref := range prefixes {
		lp := strings.ToLower(strings.TrimSpace(pref))
		if lp == "" {
			continue
		}
		for _, fam := range installed {
			lf := strings.ToLower(fam)
			if !strings.HasPrefix(lf, lp) || len(lf) <= len(lp) {
				continue
			}
			sep := lf[len(lp)]
			if sep != ' ' && sep != '-' {
				continue
			}
			score := uiFontVariantScore(lf[len(lp)+1:])
			if best == "" || score < bestScore || (score == bestScore && (len(fam) < len(best) || (len(fam) == len(best) && fam < best))) {
				best = fam
				bestScore = score
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}

func resolveUIFontWithInstalled(choice string, installed []string) uiFontResolution {
	choice = strings.TrimSpace(choice)
	var byLower map[string]string
	if len(installed) > 0 {
		byLower = make(map[string]string, len(installed))
		for _, fam := range installed {
			name := strings.TrimSpace(fam)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if _, exists := byLower[key]; !exists {
				byLower[key] = name
			}
		}
	}
	findExactBeforeGeneric := func(list string) string {
		if len(byLower) == 0 {
			return ""
		}
		for _, part := range strings.Split(list, ",") {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			if isGenericFontFamily(name) {
				return ""
			}
			if matched, ok := byLower[strings.ToLower(name)]; ok {
				return matched
			}
		}
		return ""
	}
	if choice == "" {
		return uiFontResolution{
			stack:   appFont,
			matched: findExactBeforeGeneric(appFont),
		}
	}
	for _, p := range uiFontPresets {
		if p.value == "" || !strings.EqualFold(p.value, choice) {
			continue
		}
		if p.value == "system-ui" {
			return uiFontResolution{stack: systemUIFont}
		}
		matched := findExactBeforeGeneric(p.family)
		if matched == "" && len(byLower) > 0 {
			matched = matchInstalledFontVariant(p.prefixes, installed)
		}
		primary := p.family
		if matched != "" {
			primary = matched + ", " + p.family
		}
		return uiFontResolution{
			stack:   appendFontFallback(primary, systemUIFont),
			matched: matched,
			missing: len(byLower) > 0 && matched == "",
		}
	}
	var matched string
	hasGeneric := false
	hasLocalized := false
	for _, part := range strings.Split(choice, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if isGenericFontFamily(name) {
			hasGeneric = true
			continue
		}
		if hasNonASCII(name) {
			hasLocalized = true
		}
		if matched == "" && len(byLower) > 0 {
			if m, ok := byLower[strings.ToLower(name)]; ok {
				matched = m
			}
		}
	}
	return uiFontResolution{
		stack:   appendFontFallback(choice, systemUIFont),
		matched: matched,
		missing: len(byLower) > 0 && matched == "" && !hasGeneric && !hasLocalized,
	}
}

func resolveUIFont(choice string) string {
	return resolveUIFontWithInstalled(choice, nil).stack
}

func (a *app) installedUIFonts() []string {
	if a.uiFontListFn != nil {
		return a.uiFontListFn()
	}
	if a.win == nil {
		return nil
	}
	sysFontsMu.RLock()
	if sysFontsLoaded {
		out := sysFontsNames
		sysFontsMu.RUnlock()
		return out
	}
	sysFontsMu.RUnlock()
	sysFontsStart.Do(func() {
		go func() {
			fams := ui.FontFamilies()
			names := make([]string, 0, len(fams))
			for _, f := range fams {
				if name := strings.TrimSpace(f.Name); name != "" {
					names = append(names, name)
				}
			}
			sysFontsMu.Lock()
			sysFontsNames = names
			sysFontsLoaded = true
			sysFontsMu.Unlock()
			a.post(func() { a.redraw() })
		}()
	})
	return nil
}

func (a *app) resolveCurrentUIFont() uiFontResolution {
	return resolveUIFontWithInstalled(a.uiFont, a.installedUIFonts())
}

func (a *app) effectiveUIFont() string {
	return a.resolveCurrentUIFont().stack
}

func (a *app) setUIFont(raw string) {
	v := strings.TrimSpace(raw)
	for _, p := range uiFontPresets {
		if p.value != "" && strings.EqualFold(v, p.value) {
			v = p.value
			break
		}
	}
	a.uiFont = v
	a.uiFontDraft = v
	a.uiFontCustom = v != "" && !isUIFontPreset(v)
}

func (a *app) uiFontSelectLabel() string {
	if a.uiFontCustom {
		return uiFontCustomLabel
	}
	v := strings.TrimSpace(a.uiFont)
	for _, p := range uiFontPresets {
		if strings.EqualFold(p.value, v) {
			return p.label
		}
	}
	if v != "" {
		return uiFontCustomLabel
	}
	return uiFontPresets[0].label
}

func (a *app) applyCustomUIFont(raw string) {
	v := strings.TrimSpace(raw)
	if v == "" {
		a.setUIFont("")
		a.toast = "界面字体已恢复默认"
		return
	}
	a.setUIFont(v)
	if res := a.resolveCurrentUIFont(); res.missing {
		a.toast = fmt.Sprintf("系统未找到字体「%s」，已回退到系统默认字体", a.uiFont)
		return
	}
	a.toast = "界面字体已切换：" + a.uiFont
}

var (
	white     = ui.RGB(255, 255, 255)
	baseDark  = *ui.DarkTheme()
	baseLight = *ui.LightTheme()
)

func (a *app) view(c *ui.Context) {
	a.beginMenus(&a.menus)
	pal = a.paletteFor(a.effectiveIsDark(), a.mode)
	a.syncThemeSource()
	t := onOff(pal.dark, baseDark, baseLight)
	t.Background, t.Text, t.TextMuted = ui.Color{}, pal.text, pal.muted
	if a.win != nil && a.winBg != pal.bgHex { // what shows as the window resizes, before a frame
		a.winBg = pal.bgHex
		a.win.SetBackgroundColor(pal.bgHex)
	}
	zoom := a.fitZoom()
	c.SetZoom(zoom)
	a.syncMinSize(c)
	a.clearStage = false
	defer a.syncWindowButtons()
	defer a.syncTitleBarHeight(zoom)
	defer a.refreshTrayMenu()
	var p *page
	if a.isShortVideo() && len(a.pages) > 0 {
		p = a.cur()
		if p != nil {
			a.syncLiveRoom(p)
		}
	}
	if m := a.collectFolders; m != nil && (a.mode != modeDouyin || p == nil || !p.plays() || a.clear || p.idx >= len(p.list) || p.list[p.idx] != m.slot) {
		a.collectFolders = nil
	}
	if s := a.shownVideo(); s == nil || s.v.Live != nil || s.v.IsAlbum() || len(s.v.Chapters) == 0 {
		a.chaptersOpen = false
	}
	if a.bili != nil && a.bili.player != nil && (!a.biliPlaying() || len(a.bili.player.chapters) == 0) {
		a.bili.player.chaptersOpen = false
	}
	if s := a.shownVideo(); s == nil || s.v.IsAlbum() {
		a.scaleOpen = false
	}
	a.tickPictureTap(c)
	if a.spaceTap.held && !c.KeyDown(ui.KeySpace) {
		a.spaceTap.held = false
	}
	if confirm := a.followConfirmation; confirm.slot != nil {
		if left := confirm.until.Sub(a.clockNow()); left > 0 && a.signedIn && a.mode == modeDouyin && a.shownVideo() == confirm.slot {
			c.After(left)
		} else {
			a.followConfirmation = followConfirmation{}
		}
	}
	giftOpen := a.isShortVideo() && a.liveChat != nil && a.liveChat.gifts.open
	a.mainVideo.begin(a.win)
	a.videoRotation.show(a.rotationVideo())
	a.unzoomLiveRooms(a.shownVideo())
	a.mainVideo.rotation = &a.videoRotation
	defer a.mainVideo.end()
	switch a.mode {
	case modeHongguo:
		a.mainVideo.off = !a.hgPlaying() || a.settingsOpen || a.upd.dialogOpen || a.hgModalOpen() || a.picViewer.open
	case modeBili:
		a.mainVideo.off = !(a.biliPlaying() || a.biliLivePlaying()) || a.settingsOpen || a.upd.dialogOpen || a.biliModalOpen() || a.picViewer.open
	case modeYouTube:
		a.mainVideo.off = !a.ytPlaying() || a.settingsOpen || a.upd.dialogOpen || a.ytModalOpen() || a.picViewer.open
	case modeRenren:
		a.mainVideo.off = !a.rrPlaying() || a.settingsOpen || a.upd.dialogOpen || a.rrModalOpen() || a.picViewer.open
	case modeTVBox:
		a.mainVideo.off = !(a.tvPlaying() || a.tvLivePlaying()) || a.settingsOpen || a.upd.dialogOpen || a.tvModalOpen() || a.picViewer.open
	case modeFanqie:
		a.mainVideo.off = true
	case modeLive:
		a.mainVideo.off = true
	case modeXimalaya:
		a.mainVideo.off = true
	default:
		if a.mode.isPlugin() {
			a.mainVideo.off = !a.pluginPlaying() || a.settingsOpen || a.upd.dialogOpen || a.pluginModalOpen() || a.picViewer.open
		} else {
			a.mainVideo.off = giftOpen || a.group.open || a.cmShare != nil || a.picViewer.open || a.dyPreview.open || a.upd.dialogOpen || a.loginOpen && a.login.verify && a.web.v != nil
		}
	}
	if a.fq != nil && a.fq.reader.autoRead.active && a.mode != modeFanqie && !a.fqBeside() && !a.fqHosted() {
		a.fqAutoReadStop()
	}
	if a.dragTrack.on && (!a.split.on || a.split.detached) { // the drop zone goes over the picture, which would hide it
		a.mainVideo.off = true
	}
	if a.browserActiveIsNewTab() || a.webview2ModalOpen() {
		a.mainVideo.off = true
	}
	a.syncClip() // as the slideshow moved on, or the mode changed
	a.syncAwake()
	a.syncNowPlaying()
	a.syncVideoMute()
	if a.browser.on {
		a.browserTickBackgroundTabs(a.clockNow())
		a.browserApplyPendingActiveContext()
	}
	t.Accent, t.AccentText = pal.accent, white
	t.Inverse, t.InverseText = onOff(pal.dark, white, ui.Hex("#11141e")), onOff(pal.dark, ui.Hex("#11141e"), white) // toasts': by default the text is the Background, clear here
	t.Selection = pal.accent.Alpha(0.35)
	t.Font = a.effectiveUIFont()
	c.SetTheme(&t)
	defer a.sweepModeImages(a.hubUI.open)
	defer a.fqSweepImages()
	defer a.img.sweep()
	defer a.photos.sweep()
	defer a.saveSettings()

	liveInputFocused := a.isShortVideo() && a.liveChat != nil && c.Focused(a.liveChat.input)
	dmInputFocused := a.dms != nil && a.dms.open >= 0 && (c.Focused(a.dms.input) || a.dms.emojiOpen)
	commentInputFocused := a.isShortVideo() && a.sheet != nil && a.sheet.tab == sheetTabComments && (c.Focused(a.sheet.draft.input) || a.sheet.draft.emojiOpen || a.sheet.draft.mention.open ||
		a.sheet.findBar != nil && c.Focused(a.sheet.findBar.box))
	settingsInputFocused := c.Focused(a.settingsSearchBox) || c.Focused(a.settingsKeyBox) || c.Focused(a.hgSignerURLBox) || c.Focused(a.hgSignerTokenBox) || c.Focused(a.dmBlockBox) || c.Focused(a.ext.argsBox) || c.Focused(a.pluginMarketURLBox) || c.Focused(a.uiFontBox)
	hgSearchFocused := a.mode == modeHongguo && a.hg != nil && c.Focused(a.hg.searchBox)
	biliSearchFocused := a.mode == modeBili && a.bili != nil && c.Focused(a.bili.searchBox)
	biliPlayerInputFocused := a.mode == modeBili && a.bili != nil &&
		((a.bili.player != nil && (c.Focused(a.bili.player.dmInputBox) || c.Focused(a.bili.player.cmInputBox))) ||
			(a.bili.live != nil && c.Focused(a.bili.live.chatBox)))
	ytSearchFocused := a.mode == modeYouTube && a.yt != nil && c.Focused(a.yt.searchBox)
	rrInputFocused := a.mode == modeRenren && a.rr != nil &&
		(c.Focused(a.rr.searchBox) || c.Focused(a.rr.mobileBox) || c.Focused(a.rr.smsCodeBox))
	tvInputFocused := a.mode == modeTVBox && a.tv != nil && a.tv.inputFocused(c)
	fqInputFocused := (a.mode == modeFanqie || a.fqHosted() || (a.fqBeside() && !a.split.detached)) && a.fq != nil && a.fq.inputFocused(c)
	mlInputFocused := a.mode == modeLive && a.ml != nil && a.ml.inputFocused(c)
	xmInputFocused := a.mode == modeXimalaya && a.xm != nil && a.xm.inputFocused(c)
	pluginInputFocused := a.mode.isPlugin() && a.activePlugin() != nil && a.activePlugin().inputFocused(c)
	collectFolderInput := a.collectFolders != nil && a.collectFolders.open && a.collectFolders.newOpen
	modalOpen := a.quitConfirmOpen || a.settingsOpen || a.upd.dialogOpen || a.loginOpen || a.webview2ModalOpen() || a.group.open || a.cmShare != nil && a.isShortVideo() || a.relations.open || a.picViewer.open || a.dyPreview.open || giftOpen || a.hgModalOpen() || a.biliModalOpen() || a.ytModalOpen() || a.rrModalOpen() || a.tvModalOpen() || a.fqModalOpen() || a.liveModalOpen() || a.xmModalOpen() || a.pluginModalOpen() || a.hubUI.open || a.dl.open || a.lv.modalOpen() && a.isShortVideo() || a.browser.switcherOpen
	pageSearch := c.Focused(a.searchBox) || hgSearchFocused || biliSearchFocused || ytSearchFocused ||
		rrInputFocused && c.Focused(a.rr.searchBox) || tvInputFocused && c.Focused(a.tv.searchBox) ||
		a.mode == modeFanqie && fqInputFocused && c.Focused(a.fq.searchBox) || mlInputFocused && c.Focused(a.ml.searchBox) ||
		xmInputFocused && c.Focused(a.xm.searchBox) || pluginInputFocused && c.Focused(a.activePlugin().searchBox)
	composerFocused := liveInputFocused || dmInputFocused || commentInputFocused || settingsInputFocused || biliPlayerInputFocused || c.Focused(a.shareBox) || c.Focused(a.dmBox) || collectFolderInput || c.Focused(a.lv.catBox) || c.Focused(a.split.picker.searchBox) || c.Focused(a.subPanel.box)
	// Any other field taking text keeps the keys too, as Hongguo's 弹幕 bar (#1222): no list of boxes stays whole.
	otherInput := !pageSearch && (rrInputFocused || tvInputFocused || fqInputFocused || mlInputFocused || xmInputFocused || pluginInputFocused || c.FocusTakesText())
	textFocused := composerFocused || pageSearch || otherInput
	if !modalOpen && !composerFocused && !otherInput {
		if a.browser.on {
			a.browserTabKeys(c, textFocused)
		} else {
			a.modeGroupKeys(c)
		}
	}
	if !modalOpen && !textFocused {
		a.quickModeKeys(c) // #1178
		for _, k := range a.bound(actCycleMode).combos {
			if a.mode == modeLive && a.livePlaying() && k.mods == 0 && k.key == ui.KeyM {
				continue // M mutes the focused cell while MyLive has a stream loaded
			}
			c.OnShortcut(k.mods, k.key, func() {
				if !c.ShortcutRepeated() {
					a.cycleMode()
				}
			})
		}
		for _, k := range a.bound(actSplit).combos { // 分屏 (#288)
			c.OnShortcut(k.mods, k.key, func() {
				if !c.ShortcutRepeated() {
					a.splitKey()
				}
			})
		}
		a.appMuteKeys(c) // #981
		a.tabMuteKeys(c) // #1173
		if a.hgPlaying() && a.hg.player != nil {
			a.hgPickerKeys(c) // before ↑/↓, the seek keys and Escape, which it takes while 选集 picks
		}
	}
	if step := a.playerStep(); step != nil && !modalOpen && !textFocused {
		a.stepKeys(c, step)
	}
	if a.isShortVideo() && !modalOpen && !textFocused {
		if s := a.shownVideo(); s != nil && s.v.Live == nil && !s.v.IsAlbum() && len(s.v.Chapters) > 0 {
			c.OnShortcut(0, ui.KeyO, func() {
				if !c.ShortcutRepeated() {
					a.toggleChaptersMenu()
				}
			})
		}
	}
	if a.biliPlaying() && !modalOpen && !textFocused {
		if bp := a.bili.player; bp != nil && len(bp.chapters) > 0 {
			c.OnShortcut(0, ui.KeyO, func() {
				if !c.ShortcutRepeated() {
					a.biliToggleChaptersMenu(bp)
				}
			})
		}
	}
	if a.autoScroll.on() {
		// Before the page's Esc, which would go back too.
		c.OnShortcut(0, ui.KeyEscape, a.autoScroll.stop)
	}
	if a.gesture.held {
		c.OnShortcut(0, ui.KeyEscape, a.gesture.cancel)
	}
	c.OnShortcut(0, ui.KeyEscape, a.escape)
	// Before the player's ?, which it takes while 界面快捷键提示 are on (#1004).
	a.keyHintKeys(c, modalOpen || textFocused)
	a.playerKeys(c, modalOpen || textFocused, false)
	// Mouse side buttons use the same page history as the browser navigation
	// controls when enabled. Keep Esc as the fallback when there is no page
	// history, and leave the buttons unregistered when the setting is off.
	// 页面后退 / 页面前进 take them from the keyboard too (#1221).
	goBack := func() {
		if !a.navigationGoBack() {
			a.escape()
		}
	}
	goForward := func() { a.navigationGoForward() }
	if a.sideNavigationEnabled() {
		c.OnShortcut(0, ui.KeyBack, goBack)
		c.OnShortcut(0, ui.KeyForward, goForward)
	}
	if !modalOpen && !textFocused {
		for id, run := range map[keyActionID]func(){actNavBack: goBack, actNavForward: goForward} {
			for _, k := range a.bound(id).combos {
				c.OnShortcut(k.mods, k.key, func() {
					if !c.ShortcutRepeated() {
						run()
					}
				})
			}
		}
	}
	// F5 reloads MyBili's list showing (#351), after the player's keys so
	// an action bound to F5 there keeps it.
	if a.mode == modeBili && !modalOpen && !textFocused {
		c.OnShortcut(0, ui.KeyF5, func() {
			if !c.ShortcutRepeated() {
				a.biliRefreshKey()
			}
		})
	}
	// F5 and ⌘R (Ctrl+R) load the list showing anew in 抖音 and YouTube as
	// in MyBili (#1010); a video playing plays on. Plain R rotates the video.
	if refresh := a.refreshFunc(); refresh != nil && a.mode != modeBili && !modalOpen && !textFocused {
		key := func() {
			if !c.ShortcutRepeated() {
				refresh()
			}
		}
		c.OnShortcut(0, ui.KeyF5, key)
		c.OnShortcut(ui.Cmd, ui.KeyR, key)
	}
	if a.mode == modeLive && !modalOpen && !textFocused {
		a.liveKeys(c)
	}
	if a.mode.isPlugin() && !modalOpen && !textFocused {
		a.pluginFeedKeys(c)
	}
	a.browserWindowKeys(c, modalOpen, textFocused)
	if !a.browser.on {
		a.windowPinKeys(c, true, a.toggleAlwaysOnTop)
		a.windowSeeThroughKeys(c, true, false)
	}
	a.windowZoomKeys(c, false)
	root := ui.Box(c).Fill().Font(t.Font).HandleInput(a.windowWheel)
	a.mainVideo.wheel = a.windowWheel
	a.dragTrack.watch(root)
	root.ObserveInput(func(ev ui.InputEvent) {
		a.autoScrollInput(c, ev)
		a.gestureInput(ev)
	})
	shortVideoBlocked := modalOpen || textFocused
	if !a.browserActiveIsNewTab() {
		if toggle := a.playPause(modalOpen || textFocused, shortVideoBlocked); toggle != nil {
			// 播放/暂停 works wherever the focus is, as in MySpotify: on the box
			// around everything it comes before a button the pointer focused,
			// which would take Space as a click; on the window, as nothing has
			// the focus.
			for _, k := range a.bound(actPlayPause).combos {
				fn := toggle
				if a.isShortVideo() && k.mods == 0 && k.key == ui.KeySpace {
					fn = func() { a.pressSpacePlayPause(c) }
				}
				root.OnShortcut(k.mods, k.key, fn)
				c.OnShortcut(k.mods, k.key, fn)
			}
		}
	}
	content := func() {
		a.beginDockBackToTop()
		defer a.finishDockBackToTop(c)
		if a.browserActiveIsNewTab() {
			a.mainVideo.off = true
			a.browserNewTabView(c)
			return
		}
		if a.mode == modeHongguo {
			a.hgView(c)
			return
		}
		if a.mode == modeBili {
			a.biliView(c)
			return
		}
		if a.mode == modeYouTube {
			a.ytView(c)
			return
		}
		if a.mode == modeRenren {
			a.rrView(c)
			return
		}
		if a.mode == modeTVBox {
			a.tvView(c)
			return
		}
		if a.mode == modeFanqie {
			a.fqView(c)
			return
		}
		if a.mode == modeLive {
			a.liveView(c)
			return
		}
		if a.mode == modeXimalaya {
			a.xmView(c)
			return
		}
		if a.mode.isPlugin() {
			a.pluginView(c)
			return
		}
		var curPage *page
		if len(a.pages) > 0 {
			curPage = a.cur()
		}
		if curPage == nil {
			return
		}
		if curPage != p {
			p = curPage
			a.syncLiveRoom(p)
		}
		if chat := a.liveChat; chat != nil && chat.view != nil {
			ui.WebView(c.Key("live-web"), chat.view).Absolute().Top(0).Left(0).Size(4, 4).ZIndex(-3)
		}
		if a.web.v != nil && a.web.layout && !a.loginOpen { // the login lays it out itself
			// Laid out for a script, under the app: the rows paint over it.
			ui.WebView(c.Key("bg-web"), a.web.v).Absolute().Top(0).Left(0).Right(0).Bottom(0).ZIndex(-2)
		}
		if a.ttWeb.v != nil && a.ttWeb.layout {
			title := a.ttWeb.title
			if title == "" {
				title = "TikTok"
			}
			ui.Column(c.Key("tt-web-overlay")).Absolute().Top(topBarHeight).Left(0).Right(0).Bottom(0).
				Background(pal.popover).ZIndex(40).Children(func() {
				ui.Row(c.Key("tt-web-bar")).Height(44).PaddingX(16).Gap(8).AlignItems(ui.Center).
					Background(pal.raised).Children(func() {
					ui.Text(c, tl(title)).FontSize(13.5).FontWeight(600).TextColor(pal.strong).Grow(1).SingleLine()
					if a.ttWeb.login {
						if ui.Button(c.Key("tt-login-browser"), tl("浏览器通行密钥登录")).Clicked() {
							a.ttWeb.importOpen = true
							a.ttWeb.importErr = ""
							if err := mygo.Shell.OpenExternal(tiktokLoginURL); err != nil {
								a.toast = "打不开浏览器：" + err.Error()
							} else {
								a.toast = "已在浏览器打开 TikTok，登录后点「从剪贴板导入」"
							}
						}
						if ui.Button(c.Key("tt-login-import"), tl("导入 Cookie")).Clicked() {
							a.ttWeb.importOpen = !a.ttWeb.importOpen
							a.ttWeb.importErr = ""
						}
						if ui.Button(c.Key("tt-login-all"), tl("全部方式")).Clicked() {
							a.ttWeb.importOpen = false
							_ = a.ttWeb.open(tiktokLoginURL)
						}
						if ui.Button(c.Key("tt-login-email"), tl("密码登录")).Clicked() {
							a.ttWeb.importOpen = false
							_ = a.ttWeb.open(tiktokLoginEmailURL)
						}
						if ui.Button(c.Key("tt-login-qr"), tl("二维码")).Clicked() {
							a.ttWeb.importOpen = false
							_ = a.ttWeb.open(tiktokLoginQRURL)
						}
					}
					if ui.Button(c.Key("tt-web-close"), tl("关闭")).Clicked() {
						a.ttWeb.layout = false
						a.ttWeb.login = false
						a.ttWeb.importOpen = false
						a.ttWeb.title = ""
					}
				})
				if a.ttWeb.login && a.ttWeb.importOpen {
					ui.Column(c.Key("tt-cookie-import")).Padding(12, 16).Gap(8).Background(pal.popover).Children(func() {
						ui.Text(c, tl("浏览器通行密钥登录步骤：1. 在外部浏览器登录 tiktok.com  →  2. 按 F12 打开「网络(Network)」右键任意 tiktok.com 请求选「复制为 cURL」（或用 Cookie-Editor 导出 JSON）  →  3. 点下方「从剪贴板导入」即可")).
							FontSize(12).TextColor(pal.muted)
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.TextInput(c.Key("tt-cookie-input"), &a.ttWeb.cookieDraft).Grow(1).Height(32).
								Placeholder(tl("粘贴 Copy as cURL / Cookie-Editor JSON / Cookie 请求头")).Label("TikTok Cookie")
							if ui.Button(c.Key("tt-cookie-paste"), tl("从剪贴板导入")).Disabled(a.ttWeb.importing).Clicked() {
								clip := mygo.Clipboard.ReadText()
								a.ttWeb.cookieDraft = clip
								a.importTikTokCookies(clip)
							}
							if ui.Button(c.Key("tt-cookie-apply"), tl("确认导入")).Disabled(a.ttWeb.importing).Clicked() {
								a.importTikTokCookies(a.ttWeb.cookieDraft)
							}
						})
						if a.ttWeb.importErr != "" {
							ui.Text(c, tl(a.ttWeb.importErr)).FontSize(12).TextColor(pal.accent)
						}
					})
				}
				ui.WebView(c.Key("tt-web"), a.ttWeb.v).Grow(1)
			})
		}
		a.mainVideo.background(c, pal.bg)
		if a.theater && p.plays() { // 网页全屏: the video filling the window, its comments beside it once opened
			_, h := a.roomSize(c)
			a.dock(c, h)
			// sh, not a.sheet, goes under the video: the rail laid out
			// before it may close a.sheet this frame (#299).
			if sh := a.sheet; sh != nil && a.commentsBelow {
				w, _ := a.roomSize(c)
				a.theaterBelow(c, "theater-comments", func() { a.stage(c, p) }, func() { a.commentPanel(c, sh, w-32) })
				return
			}
			ui.Row(c.Key("theater-row")).Fill().AlignItems(ui.Stretch).Children(func() {
				a.stage(c, p)
				if a.sheet != nil {
					w, _ := a.roomSize(c)
					side, resizing := a.commentsSideW(w, w-16), false
					panel := a.theaterSide(c, "theater-comments", side, func() { resizing = a.commentPanel(c, a.sheet, side) })
					if a.mode == modeDouyin && !resizing {
						panel.Transition(videoSheetMotion)
					}
				}
			})
			return
		}
		a.chrome(c, p) // first: the focus comes to the dock first; it is drawn over the page
		if a.isHome(p) {
			a.orbitView(c)
			return
		}
		if p.order.hot() {
			p.order.rank(p, nil, true)
		}
		if f := p.worksFeed; f != nil && f.page == p && f.order.hot() {
			f.order.rank(p, nil, true)
		}
		ui.Row(c.Key("main-row")).Fill().AlignItems(ui.Stretch).Children(func() {
			ui.Column(c.Key("main")).Grow(1).Children(func() {
				a.topBar(c, p)
				// Over a list, the notifications or the inbox stand beside the
				// whole page, from under the top bar down: its own rows (搜索's
				// 筛选 and accounts, 精选's tabs) stay over the list, not over
				// them (#859). Beside a video, as every panel there, they share
				// its row: the stage sizes itself to the window and would
				// overflow under a panel beside the row.
				beside := !p.plays() && (a.notes != nil || a.dms != nil)
				ui.Row(c.Key("main-body")).Grow(1).PaddingStart(a.pageLeft()).AlignItems(ui.Stretch).Children(func() {
					ui.Column(c.Key("page")).Grow(1).Basis(0).MinWidth(0).Children(func() {
						a.pageBody(c, p, beside)
					})
					if beside {
						ui.Row(c.Key("side")).Padding(0, 16, 16, 0).AlignItems(ui.Stretch).Children(func() {
							if a.notes != nil {
								a.notePanel(c, a.notes)
							} else {
								a.dmPanel(c, a.dms)
							}
						})
					}
				})
			})
		})
		a.renderDockBackToTop(c)
	}
	a.threeColOn = false // until pageBody lays out three columns (#982)
	root.Children(func() {
		if a.guestSigner.wv != nil {
			ui.WebView(c.Key("guest-live-sign-web"), a.guestSigner.wv).Absolute().Top(0).Left(0).Size(2, 2).ZIndex(-3)
		}
		if a.mode == modeLive && a.web.v != nil && !a.loginOpen && !a.liveAuthUsesDouyinWeb() {
			ui.WebView(c.Key("live-dy-sign-web"), a.web.v).Absolute().Top(0).Left(0).Size(4, 4).Opacity(0).ZIndex(-3)
		}
		stage := func() {
			if a.split.on && !a.split.detached {
				a.splitView(c, content)
			} else {
				content()
			}
		}
		a.browserWrapContent(c, stage)
		a.autoScrollFrame(c, root)
		a.gestureFrame(c, root)
	})
	if a.isShortVideo() && len(a.pages) > 0 {
		p = a.cur()
	} else {
		p = nil
	}
	if !modalOpen {
		a.searchKeys(c, textFocused)
	}
	if a.split.search && !a.split.detached { // 副栏搜索 opened the side's picker
		a.split.search = false
		c.Resolve(a.split.picker.searchBox).Focus()
	}
	if a.isShortVideo() && c.Focused(a.searchBox) && !a.isHome(p) {
		a.searchList(c)
	}
	if a.mode == modeHongguo && a.hg != nil && c.Focused(a.hg.searchBox) && !a.isHGOrbit() {
		a.hgSearchList(c)
	}
	if a.mode == modeBili && a.bili != nil && c.Focused(a.bili.searchBox) {
		a.biliSearchList(c)
	}
	if a.mode == modeYouTube && a.yt != nil && c.Focused(a.yt.searchBox) {
		a.ytSearchList(c)
	}
	if a.mode == modeRenren && a.rr != nil && c.Focused(a.rr.searchBox) {
		a.rrSearchList(c)
	}
	if (a.mode == modeFanqie || (a.fqBeside() && !a.split.detached)) && a.fq != nil && c.Focused(a.fq.searchBox) {
		a.fqSearchList(c)
	}
	if a.mode == modeXimalaya && a.xm != nil && c.Focused(a.xm.searchBox) {
		a.xmSearchList(c)
	}
	if p := a.activePlugin(); p != nil && c.Focused(p.searchBox) {
		a.pluginSearchList(c)
	}
	a.brandMenu(c, a.brandMenuLeft())
	a.zoomBadge(c)
	a.keyHintCard(c)
	px, py, over := root.PointerPosition()
	a.edgeDock(c, px, py, over, a.leftEdge(modalOpen) == leftEdgeModeDock)
	a.modeDropZone(c)
	if a.dragTrack.settle() {
		c.Invalidate()
	}
	a.settingsDialog(c)
	a.sessionVaultDialog(c)
	a.webview2RuntimeDialog(c)
	a.updateDialog(c)
	a.picViewerDialog(c) // comment pictures, of whichever mode
	a.dyPreviewDialog(c)
	a.downloadsDialog(c) // 抖音, TikTok and 红果's (#315)
	if a.isShortVideo() {
		a.commentGroupDialog(c)
		a.commentShareDialog(c)
		a.relationsDialog(c)
		a.localDialogs(c)
		if a.liveChat != nil && a.liveChat.gifts.open && p != nil && p.idx < len(p.list) {
			a.liveGiftDialog(c, a.liveChat, p.list[p.idx].v.Author)
		}
		a.loginPanel(c)
		a.dyPasteDialog(c)
	}
	if a.mode == modeHongguo {
		a.hgLoginDialog(c)
		a.hgAccountDialog(c)
	}
	if a.mode == modeBili {
		a.biliLoginDialog(c)
		a.biliAccountDialog(c)
		a.biliFavDialog(c)
	}
	if a.mode == modeYouTube {
		a.ytLoginDialog(c)
		a.ytAccountDialog(c)
		a.ytVerifyDialog(c)
		a.ytDownloadDialogs(c)
	}
	if a.mode == modeLive {
		a.ytLoginDialog(c)
		a.ytAccountDialog(c)
	}
	if a.mode == modeRenren {
		a.rrLoginDialog(c)
		a.rrAccountDialog(c)
	}
	if a.mode == modeTVBox {
		a.tvSubDialog(c)
	}
	if a.mode == modeFanqie {
		a.fqDialogs(c)
	}
	if a.mode == modeLive {
		a.liveDialogs(c)
		if !a.liveModalOpen() {
			a.loginPanel(c)
		}
	}
	if a.mode == modeXimalaya {
		a.xmDialogs(c)
	}
	if a.mode.isPlugin() {
		a.pluginDialogs(c)
	}
	a.hubOverlay(c) // 历史 / 全部来源搜索, over whichever mode shows
	a.quitConfirmDialog(c)
	a.indicatorElsewhere(c)
	a.settleSpeed(c)
	if a.toast != "" {
		if a.interceptMissingWebView2Toast() {
			a.toast = ""
			c.Invalidate()
		} else {
			log.Printf("toast: %s", a.toast)
			c.Toast(tl(a.toast))
			a.toast = ""
		}
	}
	a.flushSaveToasts(c)
	if (a.isShortVideo() || a.mode == modeHongguo) && a.pip != nil { // 小窗 follows what this window plays
		a.pip.Invalidate()
	}
	if a.splitWin != nil {
		a.splitWin.Invalidate()
	}
	a.biliInvalidateWindows()
	a.liveInvalidateWindows()
}

type saveProgressToast struct {
	id    string
	title string
}

// flushSaveToasts drains queued download progress and outcome toasts.
// In-flight updates (Timeout < 0) mutate saveProgress in place instead of
// calling c.AddToast on every progress tick, which resets mygo's toast age and
// restarts its fade-in animation (causing strobing on fast downloads, #1246).
// Final outcomes (Timeout >= 0) clear the active progress pill and show via
// mygo's standard timed toast.
func (a *app) flushSaveToasts(c *ui.Context) {
	if len(a.saveToasts) > 0 {
		queued := a.saveToasts
		a.saveToasts = nil
		for _, t := range queued {
			if t.Timeout < 0 && t.ID != "" {
				if i := slices.IndexFunc(a.saveProgress, func(p saveProgressToast) bool { return p.id == t.ID }); i >= 0 {
					a.saveProgress[i].title = t.Title
				} else {
					a.saveProgress = append(a.saveProgress, saveProgressToast{id: t.ID, title: t.Title})
					c.CloseToast(t.ID)
				}
				continue
			}
			if t.ID != "" {
				a.saveProgress = slices.DeleteFunc(a.saveProgress, func(p saveProgressToast) bool { return p.id == t.ID })
			}
			c.AddToast(t)
		}
	}
	if len(a.saveProgress) == 0 {
		return
	}
	a.renderSaveProgressViewport(c)
}

// renderSaveProgressViewport shares the bottom toast viewport between any
// timed mygo toasts and steady in-flight download progress pills so they stack
// cleanly without overlapping or re-triggering entrance animations.
func (a *app) renderSaveProgressViewport(c *ui.Context) {
	t := c.Theme()
	fill, text := t.Inverse, t.InverseText
	if fill == ui.Transparent {
		fill = t.Text
	}
	if text == ui.Transparent {
		text = t.Background
	}
	w, _ := c.Size()
	maxW := max(0, w-t.Space(12))
	const fade = 200 * time.Millisecond
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Bottom(t.Space(6)).AlignItems(ui.Center).Gap(t.Space(2))
		for _, ts := range toasts {
			p := ui.ToastBase(c, ts)
			box := p.Root.Row().AlignItems(ui.Center).Gap(t.Space(4)).
				Padding(t.Space(2.5), t.Space(4)).Radius(t.Space(2)).MaxWidth(maxW).
				Background(fill).TextColor(text).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.25))
			if left := p.Left(); left > 0 {
				if left < fade {
					box.Opacity(float32(left) / float32(fade))
					c.AnimationFrame()
				} else {
					c.After(left - fade)
				}
			}
			box.Children(func() {
				if ts.Description == "" {
					rawText(c, ts.Title)
				} else {
					ui.Column(c).Shrink(1).Gap(t.Space(0.5)).Children(func() {
						rawText(c, ts.Title).FontWeight(600)
						rawText(c, ts.Description).TextColor(text.Alpha(0.75))
					})
				}
				if ts.Action == "" {
					return
				}
				b := p.ActionButton().Padding(t.Space(1), t.Space(2.5)).Radius(t.Radius).
					TextColor(t.Accent.Mix(text, 0.35)).FontWeight(600)
				if b.Hovered() {
					b.Background(text.Alpha(0.12))
				}
				b.Children(func() { rawText(c, ts.Action) })
			})
		}
		start := max(0, len(a.saveProgress)-3)
		for _, sp := range a.saveProgress[start:] {
			ui.Row(c.Key("save-progress:"+sp.id)).Role(ui.RoleStatus).
				AlignItems(ui.Center).Gap(t.Space(4)).
				Padding(t.Space(2.5), t.Space(4)).Radius(t.Space(2)).MaxWidth(maxW).
				Background(fill).TextColor(text).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.25)).
				Children(func() {
					rawText(c, sp.title).FontFeatures("tnum")
				})
		}
	})
}

// pageBody is the page under the top bar: its own rows, then what it
// lists or plays and the panel beside it, unless that is beside the page.
func (a *app) pageBody(c *ui.Context, p *page, beside bool) {
	if !p.plays() {
		if p.query != "" && a.mode == modeDouyin {
			a.searchHeader(c, p)
		}
		switch {
		case p == a.picks:
			a.tabsRow(c)
		case p == a.drama:
			a.dyDramaBrowseHeader(c)
		case p == a.live:
			a.liveCategoriesRow(c)
		case p == a.lv.page:
			a.localHeader(c)
		case p == a.follow || p == a.ttFollow:
			a.followsRow(c)
		case a.isMine(p):
			a.mineHeader(c)
		case p.user != nil:
			a.profileHeader(c, *p.user, false)
			if p.authorID != "" && !a.isTikTok() {
				a.creatorTabs(c, p)
			}
		case p.dramaMeta != nil:
			a.dyDramaEpisodeHeader(c, p)
		case len(p.users) > 0 || len(p.searchLive) > 0:
			a.usersRow(c.Key("users"), p.users, a.searchLiveRooms(p))
		}
	}
	winW, winH := a.roomSize(c)
	rightW := a.commentsSideW(winW, winW-a.pageLeft()-16)
	leftW, three := a.threeColumns(p, winW, winH, rightW)
	a.threeColOn = three
	ui.Row(c).Grow(1).Padding(0, 16, 16, 0).Gap(16).AlignItems(ui.Stretch).Children(func() {
		if p.plays() && a.commentsBelow && a.notes == nil && a.dms == nil {
			stage := func() { a.stage(c, p) }
			if sh := a.sheet; sh != nil {
				w, _ := a.roomSize(c)
				a.belowSplit(c, "comments-below", 240, stage, func() { a.commentPanel(c, sh, w-a.pageLeft()-16) })
				return
			}
			if chat := a.liveChat; chat != nil && !chat.hidden && !a.clear {
				a.belowSplit(c, "live-below", 240, stage, func() { a.liveMessagePanel(c, chat) })
				return
			}
		}
		switch {
		case p.plays():
			if three {
				a.threeColPanel(c, a.sheet, leftW)
			}
			a.stage(c, p)
		case p == a.lv.page:
			a.localGrid(c, p)
		case p.replays:
			a.replayList(c, p)
		case p.dramas != nil:
			a.dyDramaGrid(c, p)
		default:
			a.grid(c, p)
		}
		switch {
		case beside:
		case a.notes != nil:
			a.notePanel(c, a.notes)
		case a.dms != nil:
			a.dmPanel(c, a.dms)
		case a.sheet != nil && p.plays():
			a.commentPanel(c, a.sheet, rightW)
		case a.liveChat != nil && !a.liveChat.hidden && !a.clear:
			a.liveMessagePanel(c, a.liveChat)
		}
	})
}

// The search field's room in the top bar, between what is at its left (back
// and the title, or the brand) and the buttons at the right, each as laid out
// the frame before: the buttons are as many and as wide as the mode, the
// login, the update and the OS make them, which no number kept here knows.
const (
	topGap      = 12  // the least between the field and either side
	searchMinW  = 200 // the field's least, which a long title gives way to
	searchMaxW  = 460
	searchIconW = 250 // narrower, its 搜索 button an icon alone
)

// searchField is where the search field sits in the window: its left edge
// and width, centered over the content where it has the room, else as wide as
// the room allows, against the buttons at the right.
func (a *app) searchField(c *ui.Context) (left, width float32) {
	w, _ := a.roomSize(c)
	l, r := a.topLeftEnd, a.topRightX
	if l <= 0 { // not laid out yet: the brand's width
		l = brandBarLeft() + 150
	}
	if r <= 0 {
		r = w - 330
	}
	l, r = l+topGap, r-topGap
	mid := (w + a.pageLeft()) / 2
	if width = min(searchMaxW, 2*min(mid-l, r-mid)); width >= 220 {
		return mid - width/2, width
	}
	width = max(0, min(searchMaxW, r-l))
	return r - width, width
}

// searchDropdownPosition returns the search dropdown's window coordinates. The
// fallback matches the top bar's field geometry when its element has not been
// laid out yet. Browser chrome moves the page stage, so its inset belongs in
// both coordinates.
func (a *app) searchDropdownPosition(c *ui.Context, field ui.Element) (left, width, top float32) {
	left, width = a.searchField(c)
	chromeW, chromeH := a.browserChromeInset(c)
	left += chromeW
	top = chromeH + float32(topBarHeight-4)
	if field.Valid() {
		if r := field.Bounds(); r.W > 100 {
			return r.X, r.W, r.Y + r.H + 4
		}
	}
	return left, width, top
}

// topLeftMax is the most the top bar's left group (back and the title) takes,
// so that the search field keeps enough width without forcing the fixed-width
// brand switcher and refresh button to overflow under the search field.
func (a *app) topLeftMax(c *ui.Context) float32 {
	w, _ := a.roomSize(c)
	r := a.topRightX
	if r <= 0 {
		r = w - 330
	}
	minSearch := min(float32(searchMinW), max(180, r-brandBarLeft()-210))
	return max(80, r-2*topGap-minSearch-brandBarLeft())
}

// measured keeps v, a size laid out last frame that the next one lays out
// by, and has that frame come once it changed.
func measured(c *ui.Context, at *float32, v float32) {
	measuredServices(c.Services(), at, v)
}

func measuredServices(sv ui.Services, at *float32, v float32) {
	if math.Abs(float64(*at-v)) > 0.05 {
		*at = v
		sv.Invalidate()
	}
}

// topLeft is the top bar's left group, its right edge measured for the
// search field.
func (a *app) topLeft(c *ui.Context, key string, children func()) {
	g := ui.Row(c.Key(key)).Gap(4).AlignItems(ui.Center).Shrink(1).MinWidth(0).MaxWidth(a.topLeftMax(c))
	if b := g.Bounds(); b.W > 0 {
		measured(c, &a.topLeftEnd, b.X+b.W)
	}
	sv := c.Services()
	g.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W > 0 {
			measuredServices(sv, &a.topLeftEnd, r.X+r.W)
		}
	})
	g.Children(children)
}

// searchButton is the field's 搜索, an icon alone in a narrow field.
func searchButton(c *ui.Context, key string, fieldW float32) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(34).PaddingX(14).Gap(6).AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮")).Radius(0, 10, 10, 0)
	if b.Hovered() {
		b.Background(pal.hover)
	}
	return b.Children(func() {
		ui.Icon(c, iconSearch).Size(15, 15).TextColor(pal.text)
		if fieldW >= searchIconW {
			ui.Text(c, tl("搜索")).FontSize(13.5).FontWeight(600).TextColor(pal.text)
		}
	})
}

// searchList drops from the focused search field: the hot search list's
// first ten while it is empty, what Douyin suggests for what is typed once
// something is; a press searches for one. A press, not a click: the field
// loses the focus as it is pressed, which takes the list away before a release.
func (a *app) searchList(c *ui.Context) {
	q := strings.TrimSpace(a.query)
	var words []string
	switch {
	case q == "":
		for _, h := range a.hot {
			words = append(words, h.Word)
		}
	case q == a.sugFor:
		words = a.sugs
	}
	words = words[:min(10, len(words))]
	var guesses []string
	if q == "" && !a.isTikTok() && !a.hideGuess {
		a.loadDouyinGuess(false)
		guesses = a.guess.words
	}
	history := a.searchHistory(a.shortVideoSource())
	hasRecent := len(history.Searches(1)) > 0
	if len(words) == 0 && len(guesses) == 0 && !hasRecent {
		return
	}
	left, width, top := a.searchDropdownPosition(c, ui.Element{})
	ui.Column(c.Key("hot")).Absolute().Top(top).Left(left).Width(width).Padding(8, 6).Radius(12).
		Background(pal.popover).Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Children(func() {
		if q == "" {
			a.hubRecentRows(c, history, func(w string) {
				a.query = w
				a.search(w)
			})
			a.guessRows(c, guesses)
		}
		if q == "" && len(words) > 0 {
			ui.Text(c, tl("抖音热搜")).FontSize(12).FontWeight(600).TextColor(pal.faint).Margin(2, 10, 6, 10)
		}
		for i, w := range words {
			row := ui.Row(c.Key(fmt.Sprintf("search-word:%d:%s", i, w))).Height(34).PaddingX(10).Gap(10).Radius(8).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(tl(w))
			row.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					a.query = w
					a.search(w)
					return true
				}
				return false
			})
			if row.Hovered() {
				row.Background(pal.hover)
			}
			row.Children(func() {
				if q != "" {
					ui.Icon(c, iconSearch).Size(13, 13).TextColor(pal.faint)
					ui.Text(c, tl(w)).FontSize(13.5).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					return
				}
				rank, color := fmt.Sprint(i), pal.faint
				switch {
				case i == 0:
					rank, color = "顶", pal.accent
				case i <= 3:
					color = ui.Hex("#ff9f43")
				}
				ui.Text(c, tl(rank)).FontSize(13).FontWeight(700).TextColor(color).Width(20)
				ui.Text(c, tl(w)).FontSize(13.5).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if v := a.hot[i].Value; v > 0 {
					ui.Text(c, tl(count(v))).FontSize(11.5).TextColor(pal.faint)
				}
			})
		}
		a.hubEverywhereRow(c, q)
	})
}

// guessRows are 猜你想搜 in searchList, between 搜索历史 and 抖音热搜:
// chips searched for at a press, and 换一换 for ten others (#1188).
func (a *app) guessRows(c *ui.Context, words []string) {
	if len(words) == 0 {
		return
	}
	ui.Row(c.Key("dy-guess-head")).Margin(2, 10, 2, 10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("猜你想搜")).FontSize(12).FontWeight(600).TextColor(pal.faint).Grow(1)
		hubPressText(c, "dy-guess-more", "换一换", "换一换猜你想搜", func() { a.loadDouyinGuess(true) })
	})
	ui.Row(c.Key("dy-guess")).Wrap().Gap(6).Padding(4, 10, 8, 10).Children(func() {
		for _, w := range words {
			chip := ui.Row(c.Key("dy-guess:"+w)).Height(28).PaddingX(10).Radius(14).AlignItems(ui.Center).
				Background(pal.pillBg).Border(1, pal.pillBorder).Cursor(ui.CursorPointer).Label(tl(w))
			if chip.Hovered() {
				chip.Background(pal.pillHoverBg)
			}
			chip.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 {
					a.query = w
					a.search(w)
					return true
				}
				return false
			})
			chip.Children(func() {
				ui.Text(c, tl(w)).FontSize(12.5).TextColor(pal.text).SingleLine().MaxWidth(200)
			})
		}
	})
}

// followsRow shows live accounts first, then the other accounts followed.
func (a *app) followsRow(c *ui.Context) {
	msg, us := a.followMsg, a.follows
	var rooms []dy.Video
	if a.isTikTok() {
		msg, us = a.ttFollowMsg, a.ttFollows
	} else {
		if a.signedIn && a.c != nil {
			a.refreshFollowLive()
			if !a.followLiveSync.busy {
				c.After(max(time.Second, time.Until(a.followLiveSync.at.Add(accountCooldown))))
			}
		}
		visible := func(id string) bool {
			st, changed := a.followState[id]
			return !changed || st > 0 || a.followBusy[id]
		}
		var followed []dy.User
		for _, u := range us {
			if visible(u.ID) {
				followed = append(followed, u)
			}
		}
		us = followed
		for _, v := range a.followLive {
			if visible(v.AuthorID) {
				rooms = append(rooms, v)
			}
		}
	}
	a.usersRow(c.Key("follows"), us, rooms)
	if msg != "" {
		ui.Text(c, tl(msg)).FontSize(12).TextColor(pal.faint).Margin(4, 24, 8, 24)
	}
}

// usersRow shows followed or searched accounts. A live account's avatar
// opens its broadcast, and its name still opens the profile.
func (a *app) usersRow(c *ui.Context, us []dy.User, rooms []dy.Video) {
	if len(us) == 0 && len(rooms) == 0 {
		return
	}
	ui.ScrollHorizontal(c).Height(84+barGutter).Padding(0, 18, barGutter, 18).Gap(4).AlignItems(ui.Center).Children(func() {
		live := make(map[string]bool, len(rooms))
		liveUID := make(map[string]bool, len(rooms))
		for _, v := range rooms {
			if v.AuthorID != "" {
				live[v.AuthorID] = true
			}
			if v.AuthorUID != "" {
				liveUID[v.AuthorUID] = true
			}
			a.followLiveAvatar(c.Key(dyLiveKey(v)), v)
		}
		seen := make(map[string]bool, len(us))
		for _, u := range us {
			// An account Douyin lists twice (its follows paged as they
			// changed) shows once: two would share the key "u:"+ID.
			if (u.ID != "" && (live[u.ID] || seen[u.ID])) || (u.UID != "" && liveUID[u.UID]) {
				continue
			}
			seen[u.ID] = true
			b := ui.ButtonBase(c.Key("u:"+u.ID)).Column().Width(68).Padding(6, 2).Gap(6).Radius(10).AlignItems(ui.Center).FocusRing(false).Label(tl(u.Name))
			if b.Hovered() {
				b.Background(pal.hover)
			}
			b.Children(func() {
				a.avatar(c, pal, u.Avatar, u.Name, 44)
				ui.Text(c, tl(u.Name)).FontSize(11.5).TextColor(pal.muted).SingleLine().MaxWidth(64)
			})
			if b.Clicked() {
				a.openAuthorHandle(a.cur(), u.Name, u.ID, u.Handle)
			}
		}
	})
}

func (a *app) followLiveAvatar(c *ui.Context, v dy.Video) {
	ui.Column(c).Width(68).Gap(2).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("watch")).Size(62, 54).Radius(10).Center().FocusRing(false).
			Cursor(ui.CursorPointer).Label(tl("观看" + v.Author + "的直播"))
		if b.Hovered() {
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Box(c).Size(46, 46).Radius(23).Border(2, pal.accent).Center().Margin(0, 0, 5, 0).Children(func() {
				a.avatar(c, pal, v.Avatar, v.Author, 38)
			})
			ui.Box(c).Absolute().Left(10).Right(10).Bottom(0).Height(15).Radius(5).Center().Background(pal.accent).Children(func() {
				ui.Text(c, tl("直播中")).FontSize(10).FontWeight(700).TextColor(white).SingleLine()
			})
		})
		if b.Clicked() {
			a.openAccountLive(v)
		}
		if v.AuthorID == "" {
			ui.Text(c, tl(v.Author)).FontSize(11.5).TextColor(pal.muted).SingleLine().MaxWidth(64)
			return
		}
		name := ui.ButtonBase(c.Key("profile")).Width(64).Height(22).Radius(6).Center().FocusRing(false).
			Cursor(ui.CursorPointer).Label(tl(v.Author))
		if name.Hovered() {
			name.Background(pal.hover)
		}
		name.Children(func() { ui.Text(c, tl(v.Author)).FontSize(11.5).TextColor(pal.muted).SingleLine().MaxWidth(64) })
		if name.Clicked() {
			a.openAuthor(a.cur(), v.Author, v.AuthorID)
		}
	})
}

// mineHeader tops 我的: the user's profile, and the tabs of their videos,
// likes, saves and watch history.
func (a *app) mineHeader(c *ui.Context) {
	a.profileHeader(c, a.me, true)
	ui.Row(c).Height(40).PaddingX(24).Gap(26).AlignItems(ui.Center).Children(func() {
		for _, name := range mineTabs {
			if a.mine != nil && a.mine[name] == nil { // a tab the platform has no list for (TikTok: 观看历史, 稍后再看)
				continue
			}
			on := name == a.mineTab
			b := ui.ButtonBase(c.Key("mine:" + name)).Column().Gap(5).AlignItems(ui.Center).FocusRing(false).Label(tl(name))
			b.Children(func() {
				color, weight := pal.muted, 500
				switch {
				case on:
					color, weight = pal.strong, 700
				case b.Hovered():
					color = pal.text
				}
				ui.Text(c, tl(name)).FontSize(15).FontWeight(weight).TextColor(color).SingleLine()
				bar := ui.Box(c).Width(16).Height(3).Radius(2)
				if on {
					bar.Background(pal.accent)
				}
			})
			if b.Clicked() { // the tab shown: refreshed
				a.showMine(name)
			}
		}
		if a.mineTab == "观看历史" && a.mine["观看历史"] != nil {
			ui.Box(c).Grow(1)
			ui.Row(c.Key("history-tools")).Gap(8).AlignItems(ui.Center).Children(func() {
				a.historyFilterSelect(c)
				a.historyFindField(c)
			})
		}
		if p := a.mine[a.mineTab]; (a.mineTab == "喜欢" || a.mineTab == "收藏") && p != nil && len(p.list) > 0 {
			ui.Box(c).Grow(1)
			if ui.Button(c.Key("mine-download-all"), tl(onOff(a.dl.batch != nil, "批量下载中…", "下载全部"))).Clicked() {
				a.downloadAll(a.mineTab)
			}
		}
	})
	if a.mineTab == "收藏" && !a.isTikTok() {
		if p := a.mine["收藏"]; p != nil {
			a.savesFoldersBar(c, p)
		}
	}
}

// historyFindField finds in 观看历史 what is typed, on Enter (#61).
func (a *app) historyFindField(c *ui.Context) {
	ui.Row(c.Key("history-find")).Width(260).Height(32).Radius(8).Padding(0, 4, 0, 10).Gap(6).
		AlignItems(ui.Center).Background(pal.searchTint).Border(1, pal.searchBorder).Children(func() {
		ui.Icon(c, iconSearch).Size(13, 13).TextColor(pal.faint)
		in := ui.TextInputBase(c.Key("history-find-in"), &a.historyFind).Grow(1).MinWidth(0).
			Placeholder(tl("搜看过的视频或直播：标题、主播")).FontSize(13).Label(tl("搜索观看历史"))
		if in.Submitted() && !in.Composing() {
			a.findInHistory(a.historyFind)
		}
		if a.historyFind != "" && iconButton(c.Key("history-find-clear"), iconClose, 11, pal.muted, "清空").Clicked() {
			a.historyFind = ""
		}
	})
}

// profileHeader is an account's picture, name, follow button (on others'
// profiles), counts, 抖音号 and region where known, and signature.
func (a *app) profileHeader(c *ui.Context, u dy.User, isSelf bool) {
	ui.Row(c).Padding(6, 24, 14, 24).Gap(18).AlignItems(ui.Center).Children(func() {
		a.avatar(c, pal, u.Avatar, u.Name, 72)
		ui.Column(c).Gap(8).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(u.Name)).FontSize(20).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
				if !a.isTikTok() && u.Live != nil {
					watch := ui.ButtonBase(c.Key("profile-live")).Height(28).PaddingX(9).Gap(5).Radius(8).
						AlignItems(ui.Center).FocusRing(false).Cursor(ui.CursorPointer).Label(tl("观看直播"))
					watch.Background(pal.accent.Alpha(onOff[float32](watch.Hovered(), 0.23, 0.14)))
					watch.Children(func() {
						ui.Icon(c, iconLive).Size(14, 14).TextColor(pal.accent)
						ui.Text(c, tl("直播中")).FontSize(12).FontWeight(700).TextColor(pal.accent).SingleLine()
					})
					if watch.Clicked() {
						a.openAccountLive(*u.Live)
					}
				}
				if !isSelf && u.ID != "" && u.ID != a.me.ID {
					a.followPill(c, u.ID, u.UID, u.Name, u.FollowStatus)
				}
			})
			ui.Row(c).Gap(18).Children(func() {
				a.accountCounts(c, u, isSelf, 13, 15)
			})
			var ids []string
			if u.Handle != "" {
				if a.isTikTok() {
					ids = append(ids, "@"+u.Handle)
				} else {
					ids = append(ids, "抖音号："+u.Handle)
				}
			}
			if u.Place != "" && !a.isTikTok() {
				ids = append(ids, "IP属地："+u.Place)
			}
			if len(ids) > 0 {
				ui.Text(c, tl(strings.Join(ids, "   "))).FontSize(12).TextColor(pal.faint).SingleLine()
			}
			if u.Signature != "" {
				// On one line: a signature's blank lines would leave the second empty but for its ellipsis.
				sig := strings.Join(strings.Fields(u.Signature), " ")
				if a.isTikTok() {
					ui.Text(c, tl(sig)).FontSize(12.5).TextColor(pal.faint).MaxLines(2)
				} else {
					a.descText(c, a.cur(), nil, sig, 12.5, pal.faint, pal.strong, nil)
				}
			}
		})
	})
}

// followPill follows or unfollows secUID, labelled as Douyin's is: 关注,
// or 已关注 and 互相关注, which turn to 取消关注 under the pointer.
func (a *app) followPill(c *ui.Context, secUID, uid, name string, fallback int) {
	status := a.followStatus(secUID, fallback)
	busy := a.followBusy[secUID]
	followed := status > 0
	label := "关注"
	if status == 2 {
		label = "互相关注"
	} else if followed {
		label = "已关注"
	}
	fb := ui.ButtonBase(c.Key("follow-pill:" + secUID)).Height(32).PaddingX(16).Gap(5).Radius(8).
		AlignItems(ui.Center).FocusRing(false).Label(tl(onOff(followed, "取消关注", "关注")))
	if followed {
		text := label
		if fb.Hovered() && !busy {
			text = "取消关注"
		}
		fb.Background(onOff(fb.Hovered(), pal.press, pal.hover)).Border(1, pal.pillBorder).Children(func() {
			ui.Text(c, tl(text)).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine()
		})
	} else {
		fb.Background(onOff(fb.Hovered(), pal.accent.Alpha(0.9), pal.accent)).Children(func() {
			ui.Icon(c, iconPlus).Size(13, 13).TextColor(white)
			ui.Text(c, tl(label)).FontSize(13).FontWeight(600).TextColor(white).SingleLine()
		})
	}
	if busy {
		fb.Opacity(0.55)
	} else if fb.Clicked() {
		a.toggleFollow(secUID, uid, name, fallback)
	}
}

// accountCounts is u's 关注, 粉丝 and 获赞, in a row the caller lays out.
// On the signed-in account's own, a press on 关注 or 粉丝 lists them.
func (a *app) accountCounts(c *ui.Context, u dy.User, own bool, nameSize, numSize float32) {
	for i, kv := range [][2]string{{"关注", count(u.Following)}, {"粉丝", count(u.Followers)}, {"获赞", count(u.Liked)}} {
		body := func(name, num ui.Color) {
			ui.Text(c, tl(kv[0])).FontSize(nameSize).TextColor(name)
			ui.Text(c, tl(kv[1])).FontSize(numSize).FontWeight(700).TextColor(num)
		}
		tab := relationTab(i)
		if !own || tab > relFollowers {
			ui.Row(c).Gap(4).AlignItems(ui.Baseline).Children(func() { body(pal.muted, pal.text) })
			continue
		}
		b := ui.ButtonBase(c.Key("count:" + kv[0])).Row().Gap(4).AlignItems(ui.Baseline).FocusRing(false).
			Label(tl("查看" + kv[0])).Cursor(ui.CursorPointer)
		b.Children(func() { body(onOff(b.Hovered(), pal.text, pal.muted), onOff(b.Hovered(), pal.accent, pal.text)) })
		if b.Clicked() {
			a.openRelations(tab)
		}
	}
}

// avatar is an account's picture in a circle, or its name's first character
// while it loads, in p's colors: vid's over a video.
func (a *app) avatar(c *ui.Context, p palette, url, name string, size float32) {
	box := ui.Box(c).Size(size, size).Radius(size / 2).Clip().Background(p.press).Center()
	box.Children(func() {
		if bmp := a.img.getSized(url, avatarEdge); bmp != nil {
			ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
			return
		}
		ch := "?"
		if r := []rune(name); len(r) > 0 {
			ch = strings.ToUpper(string(r[0]))
		}
		ui.Text(c, tl(ch)).FontSize(size * 0.44).FontWeight(600).TextColor(p.muted)
	})
}

// topBar holds the way back with the page's name, and the search field in
// the middle; it drags the window. The buttons at its right are chrome's.
func (a *app) topBar(c *ui.Context, p *page) {
	ui.Row(c).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, "top-left", func() {
			// 我的 is a root, so it names itself here and backs to the pages it
			// was opened over; any page over it backs as usual.
			mine := a.isMine(p) && p == a.pages[0] && a.mineFrom != nil && !(p.grid && p.playing) // a video of it plays: back to its covers first
			if mine || len(a.pages) > 1 || p.grid && p.playing {
				if iconButton(c.Key("back"), iconBack, 18, pal.muted, "返回").Clicked() {
					if mine {
						a.backMine()
					} else {
						a.navigationGoBack()
					}
				}
			}
			if a.canExitShortSearch() {
				exit := ui.ButtonBase(c.Key("exit-search")).Height(26).PaddingX(7).Radius(8).
					AlignItems(ui.Center).FocusRing(false).Label(tl("返回首页 / 退出搜索"))
				exit.Background(onOff(exit.Hovered() || exit.FocusVisible(), pal.press, ui.RGBA(0, 0, 0, 0))).
					Border(1, onOff(exit.Hovered() || exit.FocusVisible(), pal.hairline, ui.RGBA(0, 0, 0, 0)))
				exit.Children(func() {
					ui.Text(c, tl("首页")).FontSize(11.5).FontWeight(600).
						TextColor(onOff(exit.Hovered(), pal.text, pal.muted)).SingleLine()
				})
				if exit.Clicked() {
					a.exitShortSearch()
				}
			}
			if mine {
				ui.Text(c, tl("我的")).FontSize(15).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(220)
			} else if a.pages[0] != p || p.grid && p.playing {
				if p.query == "" || p.plays() || a.mode != modeDouyin {
					ui.Text(c, tl(p.title)).FontSize(15).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(220)
				}
			} else { // a root, which the dock names: the mark, where 引力场 has it
				a.brandSwitcher(c)
				// What the dock's 推荐 does pressed again, in sight (#147).
				if p == a.feed || p == a.ttFeed {
					if refreshIconButton(c.Key("feed-refresh"), 16, pal.muted, "刷新推荐").Tooltip(tl("刷新推荐")).Clicked() {
						a.refresh(p)
					}
					if p == a.feed {
						a.feedViewToggle(c)
					}
				} else if p.restart != nil { // 精选, 关注, 直播 and the other lists, as 推荐 (#1010)
					if refreshIconButton(c.Key("list-refresh"), 16, pal.muted, "刷新列表").Tooltip(tl("刷新列表")).Clicked() {
						a.refresh(p)
					}
				}
				if p == a.follow { // 综合排序 as Douyin orders it, or 最新发布 first (#227), plus 全部/直播中/视频 filter (#467)
					order := onOff(a.followLatest, "最新发布", "综合排序")
					if trSelect(c.Key("follow-order"), &order, []string{"综合排序", "最新发布"}).Width(112).Label(tl("关注排序")).Changed() {
						a.setFollowLatest(order == "最新发布")
					}
					a.followFilterSelect(c)
				}
			}
		})
		left, fieldW := a.searchField(c)
		field := ui.Row(c).Absolute().Top(10).Left(left).Width(fieldW).Height(36).Radius(12).PaddingStart(14).
			AlignItems(ui.Center).Background(pal.searchTint).Shadow(0, 6, 18, -8, pal.searchShadow)
		if c.Focused(a.searchBox) {
			field.Border(1, pal.focusBorder)
		} else {
			field.Border(1, pal.searchBorder)
		}
		field.Children(func() {
			hint := "搜索你感兴趣的内容"
			if !a.isTikTok() && p.isLiveOnly() {
				hint = "搜索直播间"
			}
			in := ui.TextInputBase(c.Key("search"), &a.query).Bind(&a.searchBox).Grow(1).MinWidth(0).
				Placeholder(tl(hint)).FontSize(13.5).Label(tl("搜索"))
			a.keyBadge(c, in, actFocusSearch)
			if in.Submitted() {
				a.search(a.query)
			} else if in.Changed() {
				a.suggest()
			}
			if a.query != "" && iconButton(c.Key("search-clear"), iconClose, 12, pal.muted, "清空搜索").Tooltip(tl("清空搜索")).Clicked() {
				a.query, a.sugFor, a.sugs = "", "", nil
				a.cancelSuggestions()
				in.Focus()
			}
			ui.Box(c).Width(1).Height(16).Background(pal.hairline)
			if searchButton(c, "go", fieldW).Clicked() {
				a.search(a.query)
			}
		})
	})
}

// tabsRow is 精选's categories, the one shown marked, scrolling sideways
// where the window is too narrow for them.
func (a *app) tabsRow(c *ui.Context) {
	ui.ScrollHorizontal(c.Key("tabs")).MinWidth(0).Height(40+barGutter).Padding(0, 24, barGutter, 24).Gap(22).AlignItems(ui.Center).Children(func() {
		for _, t := range dy.VisibleTabs(a.hiddenPickTabs) {
			b := ui.ButtonBase(c.Key(t.Name)).Column().Gap(5).AlignItems(ui.Center).FocusRing(false).Label(tl(t.Name))
			on := t.ID == a.tab
			b.Children(func() {
				color := pal.muted
				switch {
				case on:
					color = pal.strong
				case b.Hovered():
					color = pal.text
				}
				weight := 500
				if on {
					weight = 700
				}
				ui.Text(c, tl(t.Name)).FontSize(15).FontWeight(weight).TextColor(color).SingleLine()
				bar := ui.Box(c).Width(16).Height(3).Radius(2)
				if on {
					bar.Background(pal.accent)
				}
			})
			if b.Clicked() { // the tab shown: refreshed
				a.showTab(t.ID)
			}
		}
	})
}

// coverShape is the shape Douyin crops a list's covers to, which the grid's
// cards take whole rather than crop them again: Douyin's 横封面 in 精选,
// search and series; its 竖封面 in a profile's lists (作品, 喜欢, 收藏, 观看历史,
// 稍后再看); a live room's own picture in 直播.
type coverShape uint8

const (
	landscapeCovers coverShape = iota // 4:3
	portraitCovers                    // 3:4
	liveCovers                        // 16:9
)

// ratio is a card's cover, width over height.
func (s coverShape) ratio() float32 {
	switch s {
	case portraitCovers:
		return 3.0 / 4
	case liveCovers:
		return 16.0 / 9
	}
	return 4.0 / 3
}

// minWidth is a card's narrowest: an upright one shows as much as a wide
// one does narrower, and a row holds more of them.
func (s coverShape) minWidth() float32 {
	if s == portraitCovers {
		return 200
	}
	return 260
}

// grid is p's covers, as many columns as fit, loading more near its end. 精选's
// first video is a big card that plays, silent, as Douyin's does. Virtualized
// via ui.List so off-screen covers are not built or retained in memory.
func (a *app) grid(c *ui.Context, p *page) {
	w, _ := a.roomSize(c)
	inner := w - a.pageLeft() - 24 - barGutter - 16 // the grid's padding, the row's
	if a.notes != nil || a.dms != nil {
		inner -= 360 + 16
	}
	cols := max(2, int((inner+16)/(p.covers.minWidth()+16)))
	if p.query != "" && a.mode == modeDouyin {
		cols = a.searchColumns(p, cols)
	}
	colW := (inner - 16*float32(cols-1)) / float32(cols)
	// 精选's first video spans span columns and two rows; the next ones take
	// the rest of those two rows, side to a row.
	span, side, bigH := 0, 0, float32(0)
	if a.picksLayout(p) && a.pickHero(cols) && len(p.list) > 0 {
		bigH = 2*(colW/p.covers.ratio()+63) + 26
		span = bigSpan(cols, colW, bigH)
		side = cols - span
	}
	hasBig := span > 0
	nCardRows := 0
	if hasBig {
		nCardRows = 1
		if rem := len(p.list) - 1 - 2*side; rem > 0 {
			nCardRows += (rem + cols - 1) / cols
		}
	} else if len(p.list) > 0 {
		nCardRows = (len(p.list) + cols - 1) / cols
	}
	totalRows := nCardRows + 1 // trailing status/footer row
	if p == a.picks {
		a.settlePickPreview(c, a.restPreview(hasBig))
	}
	p.gridList.KeepOffset = true
	p.gridList.Key = func(row int) any {
		if row == nCardRows {
			return "foot"
		}
		if hasBig && row == 0 {
			return "big"
		}
		return row
	}
	a.registerBackToTopList(&p.gridList)
	var viewport ui.Element
	viewport = ui.List(c.Key("grid:"+p.title), &p.gridList, totalRows, func(row int) {
		if row >= nCardRows-2 && !p.done && p.msg == "" {
			a.more(p)
		}
		if row == nCardRows {
			text := ""
			switch {
			case p.msg != "":
				text = p.msg
			case p.fetching:
				text = "载入中…"
			case p.done && len(p.list) == 0:
				text = "没有结果"
			case p.done:
				text = "没有更多了"
			}
			ui.Row(c.Key("grid-foot")).Padding(24, 0, 32, 0).Justify(ui.Center).Children(func() {
				ui.Text(c, tl(text)).FontSize(12.5).TextColor(pal.faint)
			})
			return
		}
		if cols == 1 {
			a.searchCard(c.Key(fmt.Sprint(row)), p, row, viewport)
			return
		}
		if hasBig && row == 0 {
			// Grown by their widths, the big card and the cards beside it line
			// up with the columns under them.
			ui.Row(c).Padding(0, barGutter, 26, 24).Gap(16).AlignItems(ui.Stretch).Children(func() {
				a.bigCard(c.Key("0"), p, p.list[0], spanWidth(span, colW), bigH, viewport)
				ui.Column(c.Key("side")).Grow(spanWidth(side, colW)).Basis(0).MinWidth(0).Gap(26).Children(func() {
					for r := range 2 {
						ui.Row(c.Key(fmt.Sprint("side", r))).Gap(16).AlignItems(ui.Start).Children(func() {
							for j := range side {
								if idx := 1 + r*side + j; idx < len(p.list) {
									a.card(c.Key(fmt.Sprint(idx)), p, idx, p.list[idx], viewport).Grow(1).Basis(0).MinWidth(0)
								} else {
									ui.Box(c).Grow(1).Basis(0).MinWidth(0)
								}
							}
						})
					}
				})
			})
			return
		}
		start := row * cols
		if hasBig {
			start = 1 + 2*side + (row-1)*cols
		}
		ui.Row(c).Padding(0, barGutter, 26, 24).Gap(16).AlignItems(ui.Start).Children(func() {
			for j := range cols {
				idx := start + j
				if idx < len(p.list) {
					a.card(c.Key(fmt.Sprint(idx)), p, idx, p.list[idx], viewport).Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(4, 0, 0, 0)
}

// bigSpan is how many of cols columns colW wide 精选's big card spans, h
// high: those that make it the nearest to 16:9, two at least and one left
// for the cards beside it, which a window of the usual size shows with it.
func bigSpan(cols int, colW, h float32) int {
	off := func(n int) float32 { d := spanWidth(n, colW) - h*16/9; return max(d, -d) }
	best := 2
	for n := 3; n < cols; n++ {
		if off(n) < off(best) {
			best = n
		}
	}
	return best
}

// spanWidth is n columns colW wide and the gaps between them.
func spanWidth(n int, colW float32) float32 { return float32(n)*colW + 16*float32(n-1) }

// cardByline makes the author a separate hit target inside the video card.
func (a *app) cardByline(c *ui.Context, p *page, v dy.Video, size float32, weight int, base, hover ui.Color) {
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		author := strings.TrimSpace(v.Author)
		text := func(c *ui.Context, label string, ink ui.Color) ui.Element {
			return ui.Text(c, tl(label)).FontSize(size).FontWeight(weight).TextColor(ink).SingleLine()
		}
		if author != "" {
			name := "@" + author
			if v.AuthorID == "" {
				text(c, name, base).Shrink(1).MinWidth(0)
			} else {
				b := ui.ButtonBase(c.Key("author")).FocusRing(false).Label(tl(name)).Cursor(ui.CursorPointer).Shrink(1).MinWidth(0)
				var openAuthorTab func(bool)
				if a.browser.on {
					openAuthorTab = func(bg bool) {
						a.browserOpenDouyinAuthorTab(a.mode, author, v.AuthorID, v.AuthorHandle, bg)
					}
					a.browserCardGesture(b, openAuthorTab)
				}
				b.Children(func() { text(c, name, onOff(b.Hovered(), hover, base)) })
				if b.Clicked() && !a.browserHandleCardClick(b, openAuthorTab) {
					a.openAuthorHandle(p, author, v.AuthorID, v.AuthorHandle)
				}
			}
		}
		if v.Live == nil {
			day := ago(v.Created, time.Now())
			if author != "" {
				day = " · " + day
			}
			text(c, day, base)
		}
	})
}

// card is a video in the grid: its cover with its likes and length, its text
// in two lines, and its author and day.
func (a *app) card(c *ui.Context, p *page, i int, s *slot, viewport ui.Element) ui.Element {
	v := s.v
	b := ui.ButtonBase(c).Column().AlignItems(ui.Stretch).Justify(ui.Start).Gap(8).FocusRing(false).Label(tl(v.Desc))
	openInTab := func(bg bool) { a.browserOpenDouyinVideoTab(a.mode, v, bg) }
	a.browserDyCardMenu(b, p, s, v.Cover, openInTab)
	previewing := a.previews(p, i) && s.vp != nil
	b.Children(func() {
		cover := ui.Box(c).AspectRatio(p.covers.ratio()).Radius(10).Clip().Background(pal.well)
		pictureReady := previewing && videoPictureReady(s.vp)
		if pictureReady && nativePlayer(s.vp) {
			cover.Background(ui.Color{}) // AVPlayerLayer sits behind the card.
		}
		cover.Children(func() {
			if bmp := a.img.getSized(a.cardCover(p, v), coverEdge); bmp != nil && !pictureReady {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
			}
			if previewing {
				a.mainVideo.video(c, s.vp, true, viewport, 10).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				previewControls(c, &a.pickPrev.paused, &a.pickPrev.sound, a.sync)
				a.dislikeButton(c, p, i, b.Hovered())
				return
			}
			if b.Hovered() {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(255, 255, 255, 0.06))
			}
			a.dislikeButton(c, p, i, b.Hovered())
			if v.Live != nil {
				liveBadge(c)
			} else if p.authorID != "" && v.Pinned {
				ui.Row(c).Absolute().Top(8).Left(8).Height(20).PaddingX(8).Radius(5).AlignItems(ui.Center).Background(ui.Hex("#f9cc66")).Children(func() {
					ui.Text(c, tl("置顶")).FontSize(11).FontWeight(700).TextColor(vid.bg)
				})
			} else if p.dramaMeta != nil && v.Mix.Episode > 0 {
				ui.Row(c).Absolute().Top(8).Left(8).Height(20).PaddingX(7).Radius(5).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.65)).Children(func() {
					ui.Text(c, tl(fmt.Sprintf("第 %d 集", v.Mix.Episode))).FontSize(11).FontWeight(600).TextColor(white)
				})
			}
			ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Padding(18, 10, 7, 10).AlignItems(ui.Center).
				Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.55), 180).Children(func() {
				if v.Live != nil {
					if v.Live.Viewers != "" {
						ui.Text(c, tl(v.Live.Viewers+" 人在看")).FontSize(12).FontWeight(500).TextColor(white)
					} else {
						ui.Text(c, tl("直播")).FontSize(12).FontWeight(500).TextColor(white)
					}
					return
				}
				ui.Icon(c, iconHeart).Size(13, 13).TextColor(white)
				ui.Text(c, tl(count(v.Likes))).FontSize(12).FontWeight(500).TextColor(white).Margin(0, 0, 0, 4).Grow(1)
				ui.Text(c, tl(lengthLabel(v))).FontSize(12).FontWeight(500).TextColor(white)
			})
		})
		title := ui.Text(c, tl(v.Desc)).FontSize(14).TextColor(pal.text).MaxLines(2)
		if b.Hovered() {
			title.TextColor(pal.strong)
		}
		a.cardByline(c, p, v, 12, 0, pal.faint, pal.strong)
	})
	if b.Hovered() {
		a.img.get(v.Poster) // what the stage shows until the video does, there as it is clicked
		a.hoverPick(c, p, i)
	}
	if b.Clicked() && !a.browserHandleCardClick(b, openInTab) {
		a.play(p, i)
	}
	return b
}

// bigCard is 精选's first video, and 推荐's 与精选一致, width by height,
// 精选's playing silent once loaded, its cover until then, with its author
// and text over it. A card wider than 4:3 takes the 16:9 cover 精选 has for
// most videos: its 4:3 one would be stretched across it more than twice.
func (a *app) bigCard(c *ui.Context, p *page, s *slot, width, height float32, viewport ui.Element) {
	v := s.v
	cover := a.cardCover(p, v)
	if v.WideCover != "" && width/height > 4.0/3 {
		cover = v.WideCover
	}
	b := ui.ButtonBase(c).Grow(width).Basis(0).MinWidth(0).Height(height).Radius(12).Clip().Background(ui.RGB(0, 0, 0)).FocusRing(false).Label(tl(v.Desc))
	openInTab := func(bg bool) { a.browserOpenDouyinVideoTab(a.mode, v, bg) }
	a.browserDyCardMenu(b, p, s, cover, openInTab)
	if nativePlayer(s.vp) {
		b.Background(ui.Color{})
	}
	b.Children(func() {
		previewing := a.previews(p, 0) && s.vp != nil
		if previewing {
			a.mainVideo.video(c, s.vp, true, viewport, 12).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
		}
		if !previewing || !videoPictureReady(s.vp) {
			a.playbackCover(c, a.img.getSized(cover, wideCoverEdge), ui.Cover)
		}
		if v.Live != nil {
			liveBadge(c)
		} else if v.IsAlbum() {
			albumBadge(c, v)
		}
		ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Padding(60, 18, onOff[float32](previewing, 52, 16), 18).Gap(6).
			Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.6), 180).Children(func() {
			a.cardByline(c, p, v, 15, 700, ui.RGBA(255, 255, 255, 0.88), white)
			ui.Text(c, tl(v.Desc)).FontSize(13.5).TextColor(ui.RGBA(255, 255, 255, 0.85)).MaxLines(2)
		})
		if previewing {
			previewControls(c, &a.pickPrev.paused, &a.pickPrev.sound, a.sync)
		}
		a.dislikeButton(c, p, 0, b.Hovered())
	})
	if b.Hovered() {
		a.hoverPick(c, p, 0)
	}
	if b.Clicked() && !a.browserHandleCardClick(b, openInTab) {
		a.play(p, 0)
	}
}

// pickPreview is which of 精选's covers plays (#210): one at a time, the big
// card's until the pointer rests on another card for pickHoverDelay, and the
// big card's again once it has left them that long. Moving on to another
// releases the one before (fill). Silent until 声音 is turned on.
type pickPreview struct {
	idx    int       // the card playing
	seen   int       // the card the last frame built hovered, -1 for none
	hover  int       // the card the pointer is on, -1 for none
	since  time.Time // when it came there
	sound  bool
	paused bool
}

// pickHoverDelay is how long the pointer rests on a card before it plays, so
// passing over the grid opens no stream.
const pickHoverDelay = 350 * time.Millisecond

// previews reports whether p's card i plays as a preview: 精选's covers'
// one, unless a 图文 post's, whose card shows its cover.
func (a *app) previews(p *page, i int) bool {
	return p == a.picks && !p.plays() && i == a.pickPrev.idx && i < len(p.list) && !p.list[i].v.IsAlbum() && a.gridPreview != gridPreviewOff
}

// hoverPick notes that the pointer is over p's card i, built this frame, and
// comes back once it may have rested there long enough.
func (a *app) hoverPick(c *ui.Context, p *page, i int) {
	pv := &a.pickPrev
	if p != a.picks || a.gridPreview == gridPreviewOff {
		return
	}
	pv.seen = i
	if i != pv.hover {
		pv.hover, pv.since = i, c.Now()
		c.After(pickHoverDelay)
	}
}

// settlePickPreview plays the card the pointer rests on once it has rested
// pickHoverDelay, and the first card's once it has left them that long,
// unless first is false: none then (#906). The grid's rows are built after
// it (ui.List), so it goes by the frame before.
func (a *app) settlePickPreview(c *ui.Context, first bool) {
	pv := &a.pickPrev
	if pv.seen < 0 && pv.hover >= 0 { // the pointer left the cards
		pv.hover, pv.since = -1, c.Now()
	}
	pv.seen = -1
	if pv.hover >= 0 {
		c.After(pickHoverDelay) // to find it gone, as no card says so
	}
	want := max(onOff(first, 0, -1), pv.hover)
	if want == pv.idx {
		return
	}
	if wait := pickHoverDelay - c.Now().Sub(pv.since); wait > 0 {
		c.After(wait)
		return
	}
	pv.idx, pv.paused = want, false
	a.fill()
}

// previewControls are the playing card's 暂停/播放 at its bottom left and
// 声音 at its bottom right (#210).
func previewControls(c *ui.Context, paused, sound *bool, changed func()) {
	ui.Row(c.Key("preview-controls")).Absolute().Left(6).Right(6).Bottom(6).AlignItems(ui.Center).Children(func() {
		if iconButton(c.Key("preview-play"), onOff(*paused, iconPlay, iconPause), 14, white, onOff(*paused, "播放预览", "暂停预览")).
			Background(ui.RGBA(0, 0, 0, 0.45)).Clicked() {
			*paused = !*paused
			changed()
		}
		ui.Box(c).Grow(1)
		if iconButton(c.Key("preview-sound"), onOff(*sound, iconVolume, iconMuted), 14, white, onOff(*sound, "预览静音", "预览打开声音")).
			Background(ui.RGBA(0, 0, 0, 0.45)).Clicked() {
			*sound = !*sound
			changed()
		}
	})
}

// controlsHideAfter is how long the bottom playback bar stays visible after
// pointer activity or switching to a video before fading out during playback.
const controlsHideAfter = 2500 * time.Millisecond

type picturePress struct {
	page            *page
	slot            *slot
	nav             time.Time
	x, y            float32
	mouse           bool
	moved           bool
	second, toggled bool
}

type dyDoubleClick int

const (
	doubleLike dyDoubleClick = iota
	doubleFullscreen
	doublePlayPause
	doubleNone
)

// The system can still report a double click after the first click toggled playback.
type pictureTap struct {
	slot    *slot
	nav     time.Time
	at      time.Time
	pending bool // its pause still waits
	toggled bool // its pause was done
}

const doubleClickWait = 250 * time.Millisecond

// spaceTap tracks Space key taps on a short video so a double tap within
// doubleClickWait likes the video at the center of the frame while keeping
// the pre-double-tap playback state intact (#391).
type spaceTap struct {
	slot    *slot
	nav     time.Time
	at      time.Time
	toggled bool // true when the previous Space tap toggled playback
	held    bool // true while Space stays held down without a key release
}

// likeHeart is where a double click or double Space on slot's picture liked it,
// at, as the picture's box has it.
type likeHeart struct {
	slot     *slot
	x, y     float32
	at       time.Time
	id       uint64
	centered bool
}

const likeHeartTime = 500 * time.Millisecond

func (a *app) pictureInput(p *page, ev ui.InputEvent) bool {
	if a.menus.pictureInput(ev) || a.pictureClickInput(ev, a.toggleFullScreen, a.toggleTheater) {
		return true
	}
	if ev.Button != 0 {
		return false
	}
	if ev.Kind == ui.InputPointerDown {
		a.blurClick.onPointerDown(a.clockNow(), ev.Clicks, a.blurResume != nil)
		s := a.shownVideo()
		a.picturePress = picturePress{page: p, slot: s, nav: a.lastNav, x: ev.X, y: ev.Y, mouse: ev.Pointer == ui.PointerMouse}
		a.dyZoom().dragging = false
		if s != nil && !s.v.IsAlbum() && !a.listen && a.effectiveVideoZoom() > 1.005 {
			st := a.dyZoom()
			st.dragX, st.dragY, st.dragging = ev.X, ev.Y, true
		}
		if tap := a.pictureTap; ev.Clicks >= 2 && s != nil && tap.slot == s && tap.nav == a.lastNav && ev.Time.Sub(tap.at) < time.Second {
			a.picturePress.second, a.picturePress.toggled = true, tap.toggled
			a.pictureTap = pictureTap{}
		}
		return true
	}
	press := &a.picturePress
	if press.page == nil {
		return false
	}
	const clickSlop, swipeDistance = 8, 48
	dx, dy := math.Abs(float64(ev.X-press.x)), math.Abs(float64(ev.Y-press.y))
	switch ev.Kind {
	case ui.InputPointerMove:
		press.moved = press.moved || max(dx, dy) >= clickSlop
		if st := a.dyZoom(); st.dragging && press.moved {
			st.pan(ev.X-st.dragX, ev.Y-st.dragY)
			st.dragX, st.dragY = ev.X, ev.Y
		}
		return true
	case ui.InputPointerUp:
		suppressed := a.blurClick.onPointerUp(a.clockNow(), ev.Clicks, ev.Canceled, false)
		started := *press
		*press = picturePress{}
		zoomedDrag := false
		if st := a.dyZoom(); st.dragging {
			st.dragging = false
			zoomedDrag = started.moved || max(dx, dy) >= clickSlop
			if zoomedDrag && !ev.Canceled && started.slot == a.shownVideo() {
				st.pan(ev.X-st.dragX, ev.Y-st.dragY)
			}
		}
		if !ev.Canceled && started.page == p && a.cur() == p && started.slot == a.shownVideo() && started.nav == a.lastNav {
			s := started.slot
			action := doubleLike
			if started.mouse && a.mode == modeDouyin {
				action = a.douyinDoubleClick
			}
			switch {
			case zoomedDrag: // panned a zoomed frame instead of swiping the feed (#484)
			case started.mouse && s != nil && dy >= swipeDistance && dy > dx:
				a.stepVideo(p, onOff(ev.Y < started.y, 1, -1), time.Now())
			case started.mouse && (started.moved || max(dx, dy) >= clickSlop): // a drag
			case s == nil || s.v.Live != nil || action == doubleNone:
				if !suppressed {
					a.toggle()
				}
			case started.second && action == doublePlayPause:
				if !started.toggled {
					a.toggle()
				}
			case started.second:
				if started.toggled {
					a.toggle()
				}
				if action == doubleFullscreen {
					a.toggleFullScreen()
					break
				}
				a.likeOn(s)
				a.likeHeartSeq++
				a.likeHeart = likeHeart{slot: s, x: ev.X, y: ev.Y, at: ev.Time, id: a.likeHeartSeq}
				a.pictureTap = pictureTap{slot: s, nav: started.nav, at: ev.Time} // a third press likes too
			default:
				a.pictureTap = pictureTap{slot: s, nav: started.nav, at: ev.Time, pending: !suppressed}
			}
		}
		return true
	}
	return false
}

// tickPictureTap pauses or plays for the last click on the picture once no
// second press came, the video still shown as it left it.
func (a *app) tickPictureTap(c *ui.Context) {
	tap := &a.pictureTap
	if !tap.pending {
		return
	}
	if left := tap.at.Add(doubleClickWait).Sub(c.Now()); left > 0 {
		c.After(left)
		return
	}
	tap.pending = false
	if tap.slot == a.shownVideo() && tap.nav == a.lastNav {
		a.toggle()
		tap.toggled = true
	}
}

// pressSpacePlayPause handles Space in short-video playback: a single tap
// toggles play/pause immediately, while a second tap within doubleClickWait
// restores the pre-tap playback state, likes the video (without unliking),
// and bursts a centered heart animation (#391). Key auto-repeat while held is
// ignored so holding Space never triggers a false double-tap like.
func (a *app) pressSpacePlayPause(c *ui.Context) {
	if c.ShortcutRepeated() || a.spaceTap.held {
		return
	}
	held := c.KeyDown(ui.KeySpace)
	if !a.doubleSpaceLikeEnabled() {
		a.toggle()
		a.spaceTap = spaceTap{held: held}
		return
	}
	s := a.shownVideo()
	if s == nil || s.v.Live != nil {
		a.toggle()
		a.spaceTap = spaceTap{held: held}
		return
	}
	now := c.Now()
	tap := a.spaceTap
	if tap.slot == s && tap.nav == a.lastNav && !tap.at.IsZero() && now.Sub(tap.at) <= doubleClickWait {
		if tap.toggled {
			a.toggle()
		}
		a.likeOn(s)
		a.likeHeartSeq++
		a.likeHeart = likeHeart{
			slot:     s,
			x:        a.pictureBounds.W / 2,
			y:        a.pictureBounds.H / 2,
			at:       now,
			id:       a.likeHeartSeq,
			centered: true,
		}
		a.spaceTap = spaceTap{slot: s, nav: a.lastNav, at: now, toggled: false, held: held}
		return
	}
	a.toggle()
	a.spaceTap = spaceTap{slot: s, nav: a.lastNav, at: now, toggled: true, held: held}
}

// drawLikeHeart shows, where a double click or double Space liked s, a heart
// that comes in and goes.
func (a *app) drawLikeHeart(c *ui.Context, s *slot, bounds ui.Rect) {
	h := a.likeHeart
	if h.slot != s {
		return
	}
	left := h.at.Add(likeHeartTime).Sub(c.Now())
	if left <= 0 {
		a.likeHeart = likeHeart{}
		return
	}
	c.After(left)
	x, y := h.x, h.y
	if h.centered && bounds.W > 0 && bounds.H > 0 {
		x, y = bounds.W/2, bounds.H/2
	}
	const size = 88
	ui.Box(c.Key(fmt.Sprintf("like-heart:%d:%d", h.at.UnixNano(), h.id))).Absolute().Left(x-size/2).Top(y-size/2).Size(size, size).PassThrough().
		Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, Enter: &ui.Motion{Scale: 0.5}, Exit: &ui.Motion{Scale: 1.3}}).
		Children(func() {
			ui.Icon(c, iconHeartFill).Size(size, size).TextColor(vid.accent)
		})
}

// The stage takes the wheel. Only its picture takes a press so the controls
// above it keep their own click and drag gestures.
func (a *app) stage(c *ui.Context, p *page) {
	var albumWait time.Duration
	if p.idx < len(p.list) {
		if s := p.list[p.idx]; s.albumOpen() {
			albumWait = a.tickAlbum(s, a.clockNow())
			a.syncClip()
		}
	}
	radius := onOff(a.theater, float32(0), 12)
	box := ui.Box(c.Key("stage")).Grow(1).Radius(radius).Clip().Background(ui.RGB(0, 0, 0))
	if a.mode == modeDouyin {
		box.Transition(ui.ElementTransition{Width: true, Duration: videoSheetMotion.Duration, Ease: smoothstep})
	}
	if p.idx < len(p.list) && !a.listen && !a.pipOn && (nativeVideoReady(p.list[p.idx].vp) || nativeVideoReady(a.clipPlayer(p.list[p.idx]))) {
		box.Background(ui.Color{})
	}
	stageW := box.LayoutBounds().W // the wheel's halves (#972), in its own units as ev.X
	box.HandleInput(func(ev ui.InputEvent) bool {
		if a.windowWheel(ev) {
			return true
		}
		// Ctrl/Cmd+Wheel or trackpad pinch zooms the video stage instead of
		// advancing to the previous/next feed item (#484).
		if p.idx < len(p.list) && !p.list[p.idx].v.IsAlbum() && !a.listen && !a.pipOn {
			if a.handleVideoZoomInput(ev) {
				return true
			}
		}
		// A sideways swipe goes through a 图文 post's pictures; up and down, the list.
		var album *slot
		if p.idx < len(p.list) && len(p.list[p.idx].photos()) > 1 {
			album = p.list[p.idx]
		}
		overUnfoldedDesc := a.descScrollHit
		a.descScrollHit = false
		sideways := album != nil && math.Abs(float64(ev.DX)) > math.Abs(float64(ev.DY))
		if ev.Kind != ui.InputScroll || ev.Momentum || ev.DY == 0 && !sideways || (!sideways && overUnfoldedDesc) {
			return false
		}
		// 播放画面鼠标滚轮 (#972): this half of the picture turns the sound,
		// as the volume keys do, a trackpad's swipe smoothly.
		if !sideways && a.stageWheel.volumeAt(ev.X, stageW, ev.Mods&ui.Alt != 0) {
			if d, ok := a.wheelVolume(ev); ok {
				a.nudgeVolume(d)
			}
			return true
		}
		// A trackpad swipe is a stream of scrolls, which may last past step's
		// 400 ms: the ones closer than 200 ms are the same swipe, one step.
		if ev.Precise {
			same := ev.Time.Sub(a.swipeAt) < 200*time.Millisecond
			a.swipeAt = ev.Time
			if same {
				return true
			}
		}
		switch {
		case sideways:
			a.stepPhoto(album, onOff(ev.DX > 0, 1, -1))
		case ev.DY > 0:
			a.step(1)
		default:
			a.step(-1)
		}
		return true
	})
	box.Children(func() {
		a.drawVideoFeedback(c, p)
		picture := ui.Box(c.Key("picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0)
		if !a.pipOn {
			picture.HandleInput(func(ev ui.InputEvent) bool {
				return a.pictureInput(p, ev)
			})
		}
		if p.idx >= len(p.list) {
			f, text := p, "载入中…"
			if p.from != nil { // its source fetches
				f = p.from
			}
			switch {
			case f.msg != "":
				text = f.msg
			case f.done:
				text = "没有结果"
			}
			picture.Center().Children(func() {
				ui.Text(c, tl(text)).FontSize(13).TextColor(vid.muted)
			})
			return
		}
		s := p.list[p.idx]
		bounds := box.Bounds()
		if bounds.W > 0 && bounds.H > 0 {
			a.pictureBounds = bounds
		}
		now := c.Now()
		px, py, over := box.PointerPosition()
		controls := ui.Local(box, "controls", func() ui.Handle { return ui.Handle{} })
		barH := controls.Bounds(c).H
		if barH == 0 {
			barH = 62
		}
		// With 沉浸播放 off the bar stays through playback: it sits under the
		// picture, not over the bottom of it where subtitles are (#901). In
		// 沉浸播放 it comes and goes, and the picture keeps the whole stage.
		if a.keepOverlay && !a.clear && !s.v.IsAlbum() {
			picture.Bottom(barH)
			ui.Box(c.Key("bar-dock")).Absolute().Left(0).Right(0).Bottom(0).Height(barH).Background(ui.RGB(0, 0, 0)).PassThrough()
		}
		overBar := over && bounds.H > 0 && py >= bounds.H-barH-6
		overOverlay := over && !a.clear && a.stageHUD.overlayHovered
		pinned := (!a.clear && (a.keepOverlay || s.descOpen)) || a.paused || a.dragging || a.listen || a.pipOn ||
			a.qualityOpen || a.speedOpen || a.volumeOpen || a.dmSettingsOpen || a.subtitleOpen || a.chaptersOpen || a.scaleOpen || a.barMoreOpen || a.moreOpen || a.shareOpen ||
			a.collectFolders != nil && a.collectFolders.open || a.lv.catOpen ||
			c.Focused(a.dmBox) || overBar || overOverlay
		wantControls, hideIn := a.stageHUD.want(now, px, py, over, pinned, a.clear)
		a.clearStage = true
		if hideIn > 0 {
			c.After(hideIn)
		}
		targetAlpha := float32(0)
		if wantControls {
			targetAlpha = 1
		}
		alpha := box.AnimateTo("controls-alpha", targetAlpha, ui.Animation{Duration: 200 * time.Millisecond})
		if !wantControls {
			box.Cursor(ui.CursorNone)
			picture.Cursor(ui.CursorNone)
		}

		picture.Children(func() {
			if s.opened() && a.listen { // 听抖音: the sound goes on, the picture gives way to the cover
				if bmp := a.img.get(s.v.Poster); bmp != nil {
					ui.Image(c, bmp).Fill().Fit(ui.Contain).Opacity(0.35)
				}
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).Children(func() {
					ui.Icon(c, iconHeadphones).Size(48, 48).TextColor(white)
					label := onOff(a.isTikTok(), "听音频中", "听抖音中")
					if s.albumOpen() && s.music == nil {
						label = "这条图文没有配乐"
					}
					ui.Text(c, tl(label)).FontSize(15).FontWeight(600).TextColor(white)
				})
			} else if s.opened() && a.pipOn { // playing in 小窗: a player shows in one place at a time
				a.inPip(c, a.img.get(s.v.Poster))
			} else if s.v.IsAlbum() {
				a.albumPicture(c, s, &a.mainVideo, radius)
			} else {
				if s.vp != nil {
					a.renderStageVideo(c, s.vp, picture, radius)
				}
				if !videoPictureReady(s.vp) {
					a.playbackCover(c, a.img.get(s.v.Poster), a.dyScale.fit())
				}
			}
			a.slideInFit(c, s, s.v.Poster, a.img, bounds.H, a.dyScale.fit())
			a.drawLikeHeart(c, s, bounds)
			if a.paused && s.opened() {
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() {
					ui.Icon(c, iconPlay).Size(60, 60).TextColor(white).Opacity(0.85)
				})
			}
		})
		if !a.switchStream(s) {
			a.playbackStatus(c, s)
		}
		albumNavHovered := false
		if s.v.IsAlbum() && !a.listen && !a.pipOn {
			albumNavHovered = a.albumNav(c, s, bounds.H, alpha, wantControls)
			if !a.clear {
				a.livePhotoBadge(c, s)
			}
		}
		at := time.Duration(0)
		switch {
		case s.albumOpen(): // how long it played on screen, which counts it watched as a video's time does
			at = s.clock.played(a.clockNow())
			a.watch(s, at)
		case s.vp != nil: // the sound's clock, or the picture's for a video without
			at = s.at()
			if s.v.Live == nil {
				if a.watch(s, at) { // after this frame, which is building the stage
					a.advanceAfterFrame(p, s)
				}
				dmAt := at
				if s.seeking {
					dmAt = s.seekTarget
				}
				if !s.v.IsReplay() {
					a.loadDanmaku(s, dmAt)
				}
			}
		}
		if !a.listen && !a.pipOn {
			a.drawSeekBuffering(c, s, at)
		}
		if left, ok := a.tickLiveSkip(p, s, a.clockNow()); ok {
			a.liveSkipHint(c, left)
		}
		if !s.v.IsAlbum() {
			if s.v.Live == nil {
				a.ensureSubtitle(s)
			}
			subAt := at
			if s.vp == nil {
				subAt = s.at()
			}
			subBottom := barH + 46
			if !wantControls {
				subBottom = 72
			}
			hasNative := a.nativeSubs(s)
			if !a.syncAndDrawAISubtitle(c, "dy", a.slotAISubSource(s), subAt, a.paused, hasNative, subBottom, bounds.H) {
				if s.v.Live == nil {
					a.subtitleOverlay(c, s, subAt, subBottom, bounds.H)
				}
			}
		}
		if !a.pipOn && a.dmShows(a.shortMode()) && !s.v.IsAlbum() && (s.v.Live == nil || !a.paused) { // 小窗 flies them meanwhile
			isLive := s.v.Live != nil && a.liveChat != nil
			clock := func(late time.Duration) time.Duration { // as at: the player's, read again as each frame paints, at the frame's time
				if s.vp == nil {
					return 0
				}
				if s.seeking {
					return s.seekTarget
				}
				return s.at() - time.Duration(float64(late)*a.rate())
			}
			if isLive {
				started := a.liveChat.started
				clock = func(late time.Duration) time.Duration { return time.Since(started) - late }
			}
			a.danmakuLayer(c, "danmaku-layer", !a.paused, func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
				if overBar || a.stageHUD.overlayHovered || s.seeking || !wantControls { // the bar, the rail and the caption over the comments take the pointer; a hidden cursor holds none (#889)
					pt = dmPointer{}
				}
				if isLive {
					return flyDanmakuIn(a, &s.dm, s.danmaku, func(d dy.Danmaku) dy.Danmaku { return d }, clock(late), w, h, a.dmRealFlight(), pt)
				}
				flying, next := flyDanmakuArea(a, &s.dm, s.danmaku, func(d dy.Danmaku) dy.Danmaku { return d }, clock(late), w, h, pt)
				if next > 0 {
					next = time.Duration(float64(next) / a.rate())
				}
				return flying, next
			})
		}
		switch {
		case albumWait > 0: // the next picture, and 1 s and 2 s in for the comments and 已看
			c.After(min(albumWait, 500*time.Millisecond))
		case s.vp != nil && !a.paused:
			c.After(500 * time.Millisecond) // the time moves on
		}
		// 网页全屏 draws no top bar: the stage's top edge moves the window, as
		// in the other players; the top back button, caption and rail above it
		// keep their clicks.
		if a.theater && !a.fullScreen() {
			ui.Box(c.Key("theater-drag")).Absolute().Top(0).Left(0).Right(0).Height(theaterDragH).DragWindow()
		}
		overlayHovered := albumNavHovered
		if !a.clear { // 清屏: the video alone, the bar left to bring the rest back
			if a.theater && a.stageTopOverlay(c, alpha, wantControls) {
				overlayHovered = true
			}
			if s.v.Live != nil && a.liveChat != nil {
				a.liveLotteryBadge(c, a.liveChat.lottery)
			}
		}
		// Lay the overlays out in the space left by the controls in this frame,
		// including while the comments panel animates the stage width.
		ui.Column(c.Key("stage-hud")).Absolute().Top(0).Bottom(0).Left(0).Right(0).PassThrough().Children(func() {
			upper := ui.Box(c.Key("above-controls")).Grow(1).MinHeight(0).PassThrough()
			if !a.clear {
				if isLocalVideo(s.v) {
					// Local captions and rail already reserve a single row and progress.
					upper.MarginBottom(-62)
				}
				upper.Children(func() {
					if a.caption(c, p, s, bounds.H-barH, alpha, wantControls) {
						overlayHovered = true
					}
					if !s.v.IsReplay() && a.rail(c, p, s, bounds.H-barH, alpha, wantControls) {
						overlayHovered = true
					}
				})
			}
			if s.v.IsAlbum() {
				if alpha > 0.01 || wantControls {
					bar := ui.Box(c).Height(onOff[float32](len(s.photos()) > 1, 62, 44)).PassThrough()
					if !a.clear && !s.descOpen {
						// The album bar starts transparent. Fade the caption out behind it.
						bar.Opacity(alpha).Translate(0, (1-alpha)*8).Gradient(captionShade, captionShade.Alpha(0), 180)
					}
					a.albumControls(c, s, bounds.W, alpha, wantControls)
				}
			} else {
				a.controls(c, s, at, bounds.W, alpha, wantControls, controls)
			}
		})
		a.stageHUD.overlayHovered = overlayHovered
		if overOverlay && !overlayHovered {
			c.After(controlsHideAfter)
		}
		if !s.v.IsAlbum() && s.v.Live == nil {
			a.miniProgress(c, "mini-progress", func() time.Duration {
				if s.vp != nil {
					return s.at()
				}
				return at
			}, slotDuration(s), s.vp != nil && !a.paused, alpha, white)
		}
		a.boostBadge(c)
		a.stageIndicator(c)
		a.drawStageClock(c, a.fullScreen(), alpha)
	})
}

// stageTopOverlay draws the top-left 退出网页全屏 back button over the
// short-video stage in 网页全屏 (#549), matching biliStageTopOverlay. It fades
// with the stage HUD, clears the OS window buttons, and keeps the HUD pinned
// while hovered.
func (a *app) stageTopOverlay(c *ui.Context, alpha float32, active bool) bool {
	if alpha <= 0.01 && !active {
		return false
	}
	padL, padR := a.windowButtonsInset(c, 16)
	row := ui.Row(c.Key("stage-top")).Absolute().Top(0).Left(0).Right(0).Padding(14, padR, 28, padL).Gap(10).
		AlignItems(ui.Center).Opacity(alpha).PassThrough().
		Gradient(ui.RGBA(0, 0, 0, 0.56), ui.RGBA(0, 0, 0, 0), 180)
	hovered := false
	row.Children(func() {
		back := iconButton(c.Key("theater-back"), iconBack, 18, white, "退出网页全屏")
		if !active {
			back.PassThrough()
		}
		if active && back.Hovered() {
			hovered = true
		}
		if back.Clicked() {
			a.setFullScreen(false)
		}
	})
	return hovered
}

func (a *app) playbackCover(c *ui.Context, bmp *ui.Bitmap, fit ui.Fit) {
	// Keep the cover above the native layer until that layer can display a frame.
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGB(0, 0, 0)).PassThrough().Children(func() {
		if bmp != nil {
			ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(fit).PassThrough()
		}
	})
}

// slide is a step from one video to the next (dir 1) or the last (-1): the
// one left, by its cover, goes off the way the wheel went as the one
// stepped to comes in behind it, as Douyin's do.
type slide struct {
	n    int    // which step, keying its element
	from string // the cover of the video left
	to   any    // what was stepped to, a *slot or a Hongguo episode's key: another showing, the slide is stale
	dir  int
}

const slideTime = 320 * time.Millisecond

// slideIn draws the step to what shows, to, whose cover from img is cover,
// over the picture (whose native layer cannot move) and h tall, until it is
// over; then the picture shows as it is.
func (a *app) slideIn(c *ui.Context, to any, cover string, img *images, h float32) {
	a.slideInFit(c, to, cover, img, h, ui.Contain)
}

func (a *app) slideInFit(c *ui.Context, to any, cover string, img *images, h float32, fit ui.Fit) {
	sl := a.slide
	if sl == nil || h <= 0 {
		return
	}
	if sl.to != to {
		a.slide = nil
		return
	}
	box := ui.Box(c.Key(fmt.Sprint("slide", sl.n))).Absolute().Top(0).Left(0).Right(0).Bottom(0).Clip().PassThrough()
	if started := ui.Local(box, "started", func() bool { return false }); !*started {
		box.Jump("t", 0)
		*started = true
	}
	t := box.AnimateTo("t", 1, ui.Animation{Duration: slideTime, Ease: func(x float32) float32 { return 1 - (1-x)*(1-x)*(1-x) }})
	if t >= 0.999 {
		a.slide = nil
		return
	}
	off := h * float32(sl.dir)
	box.Background(ui.RGB(0, 0, 0)).Children(func() {
		for _, it := range []struct {
			url string
			y   float32
		}{{sl.from, -off * t}, {cover, off * (1 - t)}} {
			page := ui.Box(c).Absolute().Left(0).Right(0).Top(it.y).Height(h)
			if bmp := img.get(it.url); bmp != nil {
				page.Children(func() { ui.Image(c, bmp).Fill().Fit(fit) })
			}
		}
	})
}

// listFade is how tall the foot of a list in a panel fades, and the room
// the list keeps at its end, so its last row scrolls clear of the fade.
const listFade = 24

// listFoot fades the foot of the list filling its parent into the panel's
// color, rather than cutting the row there in a hard line at the panel's
// edge. The scroll bar beside the list stays clear of it.
func listFoot(c *ui.Context) {
	ui.Box(c).Absolute().Left(0).Right(barGutter).Bottom(0).Height(listFade).ZIndex(1).
		Gradient(pal.raised.Alpha(0), pal.raised, 180).PassThrough()
}

func (a *app) drawSeekBuffering(c *ui.Context, s *slot, at time.Duration) {
	show, wait := a.seekBuffering(s, at, a.clockNow())
	if wait > 0 {
		c.After(wait)
		return
	}
	if !show {
		return
	}
	ui.Column(c.Key("seek-buffering")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
		ui.Row(c).Height(34).PaddingX(16).Radius(17).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() {
			ui.Text(c, tl("正在缓冲…")).FontSize(13).FontWeight(600).TextColor(white)
		})
	})
}

func (a *app) playbackStatus(c *ui.Context, s *slot) {
	err := s.err
	if s.vp != nil && s.vp.Err() != nil {
		err = s.vp.Err()
	}
	if err == nil {
		s.logShown("", "", "")
		return
	}
	s.logShown(a.mode.String(), s.v.ID, err.Error())
	msg := "视频暂时无法播放"
	switch {
	case errors.Is(err, dy.ErrLiveEnded):
		msg = "主播已下播"
	case errors.Is(err, media.ErrNoSystemPlayer):
		msg = "系统缺少媒体功能，Windows N 版需安装 Media Feature Pack"
	}
	ui.Column(c.Key("playback-status")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(12).PassThrough().Children(func() {
		ui.Text(c, tl(msg)).FontSize(14).TextColor(white).PassThrough()
		// The cause in small print, Douyin's as TikTok's: a screenshot of it
		// says what failed (#32).
		ui.Text(c, tl(err.Error())).FontSize(11.5).TextColor(vid.muted).MaxLines(3).TextAlign(ui.Center).MaxWidth(420).PassThrough()
		if ui.Button(c.Key("retry-video"), tl("重新加载")).Clicked() {
			s.liveFreshAt, s.liveFrom = time.Time{}, 0
			a.release(s)
			a.prepare(s)
		}
	})
}

func (s *slot) clearDanmaku() {
	s.danmaku, s.dm = nil, dmField{}
}

func (a *app) briefCaption(s *slot, alpha float32, active bool) bool {
	return a.keepIdleCaption && a.mode == modeDouyin && !isLocalVideo(s.v) && s.v.Live == nil && !s.v.IsAlbum() &&
		!active && alpha <= 0.01
}

var captionShade = ui.RGBA(0, 0, 0, 0.55)

func (a *app) caption(c *ui.Context, p *page, s *slot, stageH, alpha float32, active bool) bool {
	if isLocalVideo(s.v) {
		return a.localCaption(c, s, stageH, alpha, active)
	}
	if a.briefCaption(s, alpha, active) {
		a.ttEnsureAutoDesc(s)
		desc := s.v.Desc
		if a.isTikTok() && s.descShowTrans && s.descTrans != "" {
			desc = s.descTrans
		}
		line, _, _ := strings.Cut(strings.TrimSpace(desc), "\n")
		text := strings.TrimSpace("@" + s.v.Author + "  " + line)
		rawText(c.Key("brief-caption"), text).Absolute().Left(18).Right(48).Bottom(7).PassThrough().
			SingleLine().FontSize(13).TextColor(ui.RGBA(255, 255, 255, 0.85)).TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.65))
		return false
	}
	if alpha <= 0.01 && !active {
		return false
	}
	left, bottom := float32(18), float32(6)
	if a.mode == modeDouyin && s.v.Live == nil && !s.v.IsAlbum() {
		if a.theater && stageH < 240 {
			// In short windows the caption can reach the theater back button.
			padL, _ := a.windowButtonsInset(c, 16)
			left = padL + 40
		}
		bottom = 1
	}
	col := ui.Column(c.Key("caption")).Absolute().Left(0).Right(0).Bottom(0).Padding(64, 96, bottom, left).Gap(4).
		Opacity(alpha).Translate(0, (1-alpha)*8)
	shadow := ui.RGBA(0, 0, 0, 0.9)
	if !s.descOpen {
		col.Gradient(captionShade.Alpha(0), captionShade, 180)
		shadow = ui.RGBA(0, 0, 0, 0.4)
	}
	compact := stageH < 100
	if compact {
		col.Gap(0)
	}
	if !active {
		col.PassThrough()
	}
	hovered := false
	col.Children(func() {
		if s.coCreatorsOpen && len(s.v.CoCreators) > 0 {
			hovered = a.coCreatorList(c, p, s.v) || hovered
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			name := "@" + s.v.Author
			b := ui.ButtonBase(c.Key("author")).Shrink(1).MinWidth(0).FocusRing(false).Label(tl(name))
			if b.Hovered() {
				hovered = true
			}
			b.Children(func() {
				t := ui.Text(c, tl(name)).SingleLine().Shrink(1).MinWidth(0).FontSize(16).FontWeight(700).TextColor(white).TextShadow(0, 1, 2, shadow)
				if b.Hovered() {
					t.Underline()
				}
			})
			if b.Clicked() {
				a.openAuthorHandle(p, s.v.Author, s.v.AuthorID, s.v.AuthorHandle)
			}
			if n := len(s.v.CoCreators); n > 0 {
				cb := ui.ButtonBase(c.Key("co-creators")).Row().Gap(4).AlignItems(ui.Center).Height(22).PaddingX(8).Radius(11).FocusRing(false).Shrink(0).
					Cursor(ui.CursorPointer).Label(tl(onOff(s.coCreatorsOpen, "收起共创作者", "查看共创作者")))
				cb.Background(ui.RGBA(255, 255, 255, onOff[float32](cb.Hovered() || s.coCreatorsOpen, 0.28, 0.16)))
				cb.Children(func() {
					ui.Icon(c, iconFriends).Size(13, 13).TextColor(white)
					ui.Text(c, tl(fmt.Sprintf("共创 · %d人", n+1))).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
				})
				hovered = hovered || cb.Hovered()
				if cb.Clicked() {
					s.coCreatorsOpen = !s.coCreatorsOpen
				}
			}
			when := ago(s.v.Created, time.Now())
			if s.v.Live != nil {
				when = "直播中"
			}
			ui.Text(c, tl("· "+when)).FontSize(12.5).TextColor(ui.RGBA(255, 255, 255, 0.6)).TextShadow(0, 1, 2, shadow)
			if compact && s.v.Mix.ID != "" {
				b := ui.ButtonBase(c.Key("mix")).Label(tl("合集：" + s.v.Mix.Name)).PaddingX(6).FocusRing(false)
				b.Children(func() { ui.Icon(c, iconLayers).Size(16, 16).TextColor(white) })
				hovered = hovered || b.Hovered()
				if b.Clicked() {
					a.toggleVideoSheet(s, sheetTabMix)
				}
			}
		})
		a.ttEnsureAutoDesc(s)
		bilingualCaption := a.isTikTok() && a.ttAutoTranslate && !compact
		descText := s.v.Desc
		if a.isTikTok() && !bilingualCaption && s.descShowTrans && s.descTrans != "" {
			descText = s.descTrans
		}
		translate := a.ttCaptionCanTranslate(s)
		if translate {
			stageH -= 24
		}
		if bilingualCaption && s.descShowTrans && ttDiffersFromOriginal(s.v.Desc, s.descTrans) {
			stageH -= 42
		}
		if !compact && s.v.Mix.ID != "" {
			stageH -= 38
		}
		a.captionDesc(c, p, s, descText, a.isTikTok(), stageH, &hovered)
		if bilingualCaption {
			a.ttCaptionTranslationBlock(c, s, &hovered)
		}
		if translate {
			label := a.ttDescTranslateLabel(s, compact)
			tb := ui.ButtonBase(c.Key("translate-desc")).AlignSelf(ui.Start).FocusRing(false).Label(tl(label)).Disabled(s.descTranslating)
			if tb.Hovered() {
				hovered = true
			}
			tb.Children(func() {
				t := ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(ui.RGBA(255, 255, 255, 0.78)).
					TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.4))
				if tb.Hovered() {
					t.Underline()
				}
			})
			if tb.Clicked() {
				a.toggleDescTranslation(s)
			}
		}
		if m := s.v.Mix; !compact && m.ID != "" {
			text := "合集 · " + m.Name
			if m.Episode > 0 {
				text += fmt.Sprintf(" · 第%d集", m.Episode)
			}
			if m.Updated > 0 {
				text += fmt.Sprintf("，更新至第%d集", m.Updated)
			}
			b := ui.ButtonBase(c.Key("mix")).AlignSelf(ui.Start).Height(30).PaddingX(12).Gap(6).Radius(8).AlignItems(ui.Center).FocusRing(false).Label(tl("合集："+m.Name)).Margin(4, 0, 0, 0)
			bg := ui.RGBA(255, 255, 255, 0.14)
			if b.Hovered() {
				hovered = true
				bg = ui.RGBA(255, 255, 255, 0.22)
			}
			b.Background(bg).Children(func() {
				ui.Icon(c, iconLayers).Size(14, 14).TextColor(white)
				ui.Text(c, tl(text)).FontSize(12.5).FontWeight(500).TextColor(white).SingleLine()
			})
			if b.Clicked() { // 合集 beside the video, as the avatar opens TA的作品 (#266)
				a.toggleVideoSheet(s, sheetTabMix)
			}
		}
	})
	return hovered
}

// captionDesc renders a short-video caption over the bottom of the stage:
// clamped to 2 lines by default with an 展开 button when truncated, unfolding
// into a bounded scrollable box with a 收起 button (#424).
func (a *app) captionDesc(c *ui.Context, p *page, s *slot, descText string, plain bool, stageH float32, hovered *bool) {
	if strings.TrimSpace(descText) == "" {
		return
	}
	captionInk := ui.RGBA(255, 255, 255, 0.88)
	draw := func(key string, lines int) ui.Element {
		if plain {
			el := ui.Text(c.Key(key), tl(descText)).FontSize(14).TextColor(captionInk).
				TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.4)).Selectable()
			if lines > 0 {
				el.MaxLines(lines)
			}
			return el
		}
		return a.descTextAt(c, key, p, s, descText, 14, lines, captionInk, white, hovered)
	}
	a.descScrollHit = false
	paraKey := "caption-desc:" + s.v.ID
	compact := stageH < 100
	if !s.descOpen {
		if s.descMeasured != descText {
			s.descMeasured = descText
			c.After(0)
		}
		collapsed := func() {
			para := draw(paraKey, onOff(compact, 1, 2))
			if compact {
				para.Grow(1).Basis(0).MinWidth(0)
			}
			if para.Truncated() && captionToggleButton(c, "caption-expand:"+s.v.ID, "展开", hovered) {
				s.descOpen = true
				s.descScroll = ui.ScrollState{}
			}
		}
		if compact {
			ui.Row(c).AlignItems(ui.Center).Children(collapsed)
		} else {
			collapsed()
		}
		return
	}

	// Leave space for the author, the collapse button and the box padding.
	maxH := max(float32(20), min(280, stageH*0.42, stageH-80))
	box := ui.Column(c.Key("caption-unfolded:"+s.v.ID)).FillWidth().Gap(6).Padding(8, 10).Radius(10).
		HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputScroll {
				a.descScrollHit = true
			}
			return false
		})
	if compact {
		// Put the toggle beside the scroll area to keep the author in view.
		box.Row().Padding(0, 4)
		maxH = max(20, stageH-24)
	}
	if box.Hovered() && hovered != nil {
		*hovered = true
	}
	box.Children(func() {
		scroll := ui.Scroll(c.Key("caption-scroll:" + s.v.ID)).MaxHeight(maxH)
		if compact {
			scroll.Grow(1).Basis(0).MinWidth(0)
		} else {
			scroll.FillWidth()
		}
		scroll.AlignItems(ui.Stretch).TrackScroll(&s.descScroll).Children(func() {
			draw(paraKey+":open", 0).TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.9))
		})
		if captionToggleButton(c, "caption-collapse:"+s.v.ID, "收起", hovered) {
			s.descOpen = false
			s.descScroll = ui.ScrollState{}
		}
	})
}

func captionToggleButton(c *ui.Context, key, label string, hovered *bool) bool {
	btn := ui.ButtonBase(c.Key(key)).Height(22).PaddingX(8).Radius(6).AlignItems(ui.Center).
		AlignSelf(ui.Start).FocusRing(false).Label(tl(label))
	over := btn.Hovered()
	if over && hovered != nil {
		*hovered = true
	}
	btn.Background(ui.RGBA(255, 255, 255, onOff[float32](over, 0.24, 0.14))).Children(func() {
		ui.Text(c, tl(label)).FontSize(12).FontWeight(600).TextColor(white).
			TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.9)).SingleLine()
	})
	return btn.Clicked()
}

// The controls wrap upward so play and the clock stay on the bottom line.
func (a *app) controls(c *ui.Context, s *slot, at time.Duration, w, alpha float32, active bool, handle *ui.Handle) {
	if alpha <= 0.01 && !active {
		return
	}
	live := s.v.Live != nil
	local := isLocalVideo(s.v)
	canSkipLive := live && len(a.pages) > 0 && !a.cur().isLiveOnly()
	fit := a.fitFor(c, s.vp, w, 0, a.commentsPanel(c))
	ordered := len(a.pages) > 0 && a.cur().ordered()
	of := slotDuration(s)
	shown := at
	if !live && a.dragging {
		shown = time.Duration(float64(of) * float64(a.dragAt))
	}
	// The caption's scrim ends at 0.55 on the bar's top edge; carry it on so
	// the two read as one. Without a caption the bar fades in by itself.
	top := captionShade
	if a.clear || local || s.descOpen {
		top = captionShade.Alpha(0)
	}
	col := ui.Column(c.Key("controls")).Bind(handle).Shrink(0).
		Opacity(alpha).Translate(0, (1-alpha)*8).
		Gradient(top, captionShade, 180)
	if !active {
		col.PassThrough()
	}
	col.Children(func() {
		if !live {
			a.progress(c, s, at, of, true)
		}
		gap, padX := float32(6), float32(10)
		single := a.mode == modeDouyin && !local && !live
		row := ui.Row(c).MinHeight(44).Padding(5.5, padX).AlignItems(ui.Center).Justify(ui.End)
		if !single {
			row.WrapReverse()
		}
		if w > 0 && (w < 500 || single && w < 1000) {
			gap, padX = 2, 6
			row.Padding(2, padX)
		}
		row.Gap(gap)
		// Live, local and TikTok controls still wrap by group. When one line cannot hold
		// the groups, playback and the window buttons take the bottom line. The
		// widths come from the frame before; none depends on that choice, so it
		// cannot flip back and forth.
		widths := ui.Local(col, "group-widths", func() [5]float32 { return [5]float32{} })
		need, inner := gap*4, w-2*padX
		for _, v := range widths {
			need += v
		}
		compact := !single && widths[0] > 0 && need > inner
		// Reserve the core controls first. Allocate the remaining DIP in priority
		// order, independent of the order in which the buttons are drawn.
		space := w - 280
		chapters := w >= 440
		if chapters && len(s.v.Chapters) > 0 {
			space -= chapterBarNeed(w)
		}
		reserve := func(width float32) bool {
			space -= width
			return space >= 0
		}
		showClock := reserve(110)
		rotate := reserve(50)
		picture := reserve(155)
		danmaku := reserve(85)
		fieldWidth := min(260, max(144, w*0.2))
		input := reserve(fieldWidth + gap)
		toggles := reserve(onOff(ordered, float32(240), 170))
		fitDirect := reserve(fit.width())
		extras := reserve(160)
		var extra []func()
		place := func(direct bool, draw func()) {
			if single && !direct {
				extra = append(extra, draw)
			} else {
				draw()
			}
		}
		var groups [5]ui.Element
		group := func(key string) ui.Element {
			return ui.Row(c.Key(key)).Gap(gap).AlignItems(ui.Center)
		}
		row.Children(func() {
			windowButtons := func() {
				groups[4] = ui.Row(c.Key("window-buttons")).Gap(6).AlignItems(ui.Center).Children(func() {
					a.volumeButton(c)
					if fit != nil {
						place(fitDirect, func() { a.fitButton(c, "fit", fit) })
					}
					theater := iconButton(c.Key("theater"), onOff(a.theater && !a.fullScreen(), iconUnfill, iconFillWindow), 16, white, onOff(a.theater && !a.fullScreen(), "退出网页全屏", "网页全屏"))
					a.keyBadge(c, theater, actTheater)
					if theater.Clicked() {
						a.toggleTheater()
					}
					place(rotate, func() { a.rotateVideoButton(c) })
					if single {
						a.barMore(c, extra)
					}
					full := a.fullScreen()
					fb := iconButton(c.Key("full"), onOff(full, iconShrink, iconExpand), 16, white, onOff(full, "退出全屏", "全屏"))
					a.keyBadge(c, fb, actFullscreen)
					if fb.Clicked() {
						a.toggleFullScreen()
					}
				})
			}
			groups[0] = group("play-group").Children(func() {
				icon, label := iconPause, "暂停"
				if a.paused {
					icon, label = iconPlay, "播放"
				}
				tb := iconButton(c.Key("toggle"), icon, 16, white, label)
				a.keyBadge(c, tb, actPlayPause)
				if tb.Clicked() {
					if !a.blurClick.consumeClick(a.clockNow()) {
						a.toggle()
					}
				}
				if live {
					ui.Box(c).Size(7, 7).Radius(4).Background(vid.accent)
					ui.Text(c, tl("直播中 · "+s.v.Live.Viewers+" 人在看")).FontSize(12).FontWeight(500).TextColor(ui.RGBA(255, 255, 255, 0.8))
				} else {
					place(showClock, func() { playerClock(c, clock(shown), clock(of)).Margin(0, 6, 0, 2) })
				}
			})
			if compact {
				// Filling the rest of the bottom line keeps the other groups off it.
				ui.Box(c.Key("play-fill")).MinWidth(max(0, inner-widths[0]-widths[4]-2*gap-0.5)).Grow(1)
				windowButtons()
			}
			groups[1] = group("danmaku-group").Children(func() {
				if live {
					if chat := a.liveChat; chat != nil {
						if chip(c.Key("live-danmaku"), "弹幕", a.dmShows(a.shortMode())).Clicked() {
							a.toggleStageDanmaku(a.shortMode())
							s.clearDanmaku()
						}
						a.danmakuSettingsButton(c, "live-dm-set", &a.dmSettingsOpen, func() {
							a.qualityOpen, a.speedOpen, a.volumeOpen, a.chaptersOpen, a.scaleOpen = false, false, false, false, false
						})
						if !a.theater && chip(c.Key("live-chat"), "互动", !chat.hidden && !a.clear).Clicked() {
							a.toggleLiveChat()
						}
					}
				} else {
					// A local video's are those saved beside it: shown, never sent.
					if !a.isTikTok() && (!local || s.sidecars != nil && len(s.sidecars.danmaku) > 0) {
						place(danmaku, func() {
							dm := chip(c.Key("danmaku"), "弹幕", a.dmShows(a.shortMode()))
							a.keyBadge(c, dm, actDanmaku)
							if dm.Clicked() {
								a.toggleStageDanmaku(a.shortMode())
							}
							a.danmakuSettingsButton(c, "dm-set", &a.dmSettingsOpen, func() {
								a.qualityOpen, a.speedOpen, a.volumeOpen, a.chaptersOpen, a.scaleOpen = false, false, false, false, false
							})
						})
						if !local {
							place(input, func() {
								danmakuField(c, "dm", &a.dmText, &a.dmBox, func() { a.sendBullet(s) }).
									Width(fieldWidth)
							})
						}
					}
					if len(s.v.Chapters) > 0 {
						if single && !chapters && a.chaptersOpen {
							a.barMoreOpen = true
						}
						place(chapters, func() {
							ui.Row(c.Key("chapters-slot")).Shrink(0).Children(func() {
								chWas := a.chaptersOpen
								a.chaptersMenu(c, s, shown, w)
								if !chWas && a.chaptersOpen {
									a.scaleOpen = false
								}
							})
						})
					}
				}
			})
			// It keeps the danmaku group left on its line. A growing group would be
			// measured too narrow to wrap; one DIP keeps it off the filled bottom line.
			ui.Box(c).MinWidth(1).Grow(1)
			groups[2] = group("toggle-group").Children(func() {
				place(toggles, func() {
					if !live {
						next := toggleChip(c.Key("next"), "连播", a.autoNext)
						a.keyBadge(c, next, actAutoNext)
						if next.Clicked() {
							a.autoNext = !a.autoNext
						}
					}
					if !live && ordered && toggleChip(c.Key("reverse"), "倒序", a.reverseNext).Clicked() {
						a.reverseNext = !a.reverseNext
					}
					if canSkipLive && chip(c.Key("skip-live"), "跳过直播", false).Clicked() {
						a.setSkipLive(true)
						a.toast = "已开启跳过直播，可在「设置 → 播放」关闭"
					}
					clear := toggleChip(c.Key("clear"), "清屏", a.clear)
					a.keyBadge(c, clear, actClear)
					if clear.Clicked() {
						a.setClear(!a.clear)
					}
				})
			})
			groups[3] = group("menu-group").Children(func() {
				if !local && (!live || len(s.v.Qualities) > 0) {
					a.qualityMenu(c, s)
				}
				place(picture, func() {
					a.scaleMenu(c, w-fit.width(), live)
					a.subtitleMenu(c, s)
				})
				if !live {
					a.speedMenu(c)
				}
				place(extras, func() {
					if !live && !a.isTikTok() && !local { // 稍后再看 is Douyin's own
						on := a.later[s.v.ID]
						label := onOff(on, "移出稍后再看", "稍后再看")
						b := iconButton(c.Key("later"), onOff(on, iconLaterOn, iconLater), 17, onOff(on, vid.accent, white), label).Tooltip(tl(label))
						a.keyBadge(c, b, actLater)
						if a.laterBusy[s.v.ID] {
							b.Opacity(0.5)
						} else if b.Clicked() {
							a.toggleLater(s.v)
						}
					}
					pip := onOff(a.pipOn, "关闭小窗", "小窗")
					if iconButton(c.Key("pip"), iconPip, 17, onOff(a.pipOn, vid.accent, white), pip).Tooltip(tl(pip)).Clicked() {
						a.setPip(!a.pipOn)
					}
					stealth := onOff(a.stealth.on, "关闭隐身模式", "隐身模式")
					if iconButton(c.Key("stealth"), iconEyeOff, 17, onOff(a.stealth.on, vid.accent, white), stealth).Tooltip(tl(stealth)).Clicked() {
						a.toggleStealth()
					}
					a.extPlayerButton(c, "dy-ext", a.dyHandoff)
				})
			})
			if !compact {
				windowButtons()
			}
		})
		for i, g := range groups {
			widths[i] = g.LayoutBounds().W
		}
	})
}

func (a *app) barMore(c *ui.Context, extra []func()) {
	if len(extra) == 0 {
		a.barMoreOpen = false
		return
	}
	b := iconButton(c.Key("bar-more"), iconMore, 16, onOff(a.barMoreOpen, vid.accent, white), "更多播放选项").Tooltip(tl("更多"))
	if b.Clicked() {
		a.barMoreOpen = !a.barMoreOpen
	}
	a.barMenu(c, "bar-more-menu", b, &a.barMoreOpen, 356, func() {
		ui.Row(c).Wrap().Gap(6).Padding(4).AlignItems(ui.Center).Children(func() {
			for _, draw := range extra {
				draw()
			}
		})
	})
}

// commentsPanel is the comments theaterSide shows beside a short video.
func (a *app) commentsPanel(c *ui.Context) theaterPanel {
	if a.sheet == nil {
		return theaterPanel{}
	}
	if a.commentsBelow { // under the video, not beside it: 去黑边 plans for the video alone
		return theaterPanel{}
	}
	w, _ := a.roomSize(c)
	return theaterPanel{w: a.commentsSideW(w, w-16), close: func() { a.sheet = nil }}
}

// danmakuField is where a bullet comment is written, Douyin's and 红果's:
// Enter or 发送 calls send, which posts *text where the video plays, for
// everyone watching to see.
func danmakuField(c *ui.Context, key string, text *string, box *ui.Handle, send func()) ui.Element {
	field := ui.Row(c.Key(key+"-bar")).Width(260).Height(30).Radius(8).PaddingStart(10).Gap(4).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.12)).Margin(0, 0, 0, 4)
	return field.Children(func() {
		in := ui.TextInputBase(c.Key(key+"-input"), text).Bind(box).Grow(1).Placeholder(tl("发一条友好的弹幕吧")).PlaceholderColor(vid.faint).TextColor(vid.text).FontSize(12.5).Label(tl("弹幕内容"))
		if in.Submitted() {
			send()
		}
		b := ui.ButtonBase(c.Key(key+"-send")).Height(30).PaddingX(12).Radius(0, 8, 8, 0).Center().FocusRing(false).Label(tl("发送弹幕"))
		ready := strings.TrimSpace(*text) != ""
		b.Background(onOff(ready, vid.accent, ui.RGBA(255, 255, 255, 0.08))).Children(func() {
			ui.Text(c, tl("发送")).FontSize(12.5).FontWeight(600).TextColor(onOff(ready, white, ui.RGBA(255, 255, 255, 0.5)))
		})
		if b.Clicked() {
			send()
		}
	})
}

// inPip is where the main window's player was while 小窗 plays it: the
// cover, dimmed, and a way back.
func (a *app) inPip(c *ui.Context, cover *ui.Bitmap) {
	if cover != nil {
		ui.Image(c, cover).Fill().Fit(ui.Contain).Opacity(0.3)
	}
	ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(14).Children(func() {
		ui.Icon(c, iconPip).Size(44, 44).TextColor(white)
		ui.Text(c, tl("小窗播放中")).FontSize(15).FontWeight(600).TextColor(white)
		if ui.Button(c.Key("pip-back"), tl("回到这里播放")).Clicked() {
			a.setPip(false)
		}
	})
}

// pipView is 小窗: the current video alone, 红果's episode (#150) or B 站's
// video, 番剧 or live room (#297), which
// drags the window, with its bullet comments as the main window would show
// them. Under the pointer the progress, the previous and next video or
// episode, a play button, 回到主窗口 and a close one, which pauses as it
// leaves the main window minimized (#177), as a browser's
// picture-in-picture does (#178). Escape is 回到主窗口.
func (a *app) pipView(c *ui.Context) {
	a.beginMenus(&a.pipMenus)
	a.syncVideoMute() // the main window may not draw under 小窗
	s := a.shownVideo()
	shortVOD := s != nil && s.v.Live == nil && !s.v.IsAlbum()
	var hp *hgPlayer
	if a.mode == modeHongguo && a.hg != nil {
		hp = a.hg.player
	}
	// B 站's video, 番剧 or live room (#297), as the player page shows it.
	var (
		bp *biliPlayer
		lp *biliLivePlayer
	)
	switch {
	case a.biliPlaying() && a.bili.player != nil:
		bp = a.bili.player
	case a.biliLivePlaying() && a.bili.live != nil:
		lp = a.bili.live
	}
	// MyLive's cell, the wheel and ↑/↓ going through the cells playing.
	ls, lcell := a.livePipCell()
	toggle := a.toggle
	switch {
	case a.mode == modeHongguo:
		toggle = a.hgTogglePlay
	case bp != nil:
		toggle = a.biliTogglePlay
	case lp != nil:
		toggle = a.biliToggleLivePlay
	case lcell != nil:
		toggle = func() { a.liveToggleCellPlay(ls) }
	}
	c.OnShortcut(0, ui.KeyEscape, func() { a.leavePip(); a.redraw() })
	for _, k := range a.bound(actPlayPause).combos {
		c.OnShortcut(k.mods, k.key, func() { toggle(); a.redraw() })
	}
	var nav func(d int) // 上一个 and 下一个's step, which the wheel and their keys take too (#371)
	a.stepKeys(c, func(d int) {
		if nav != nil {
			a.pipStep(nav, d)
		}
	})
	a.playerKeys(c, false, true)
	a.appMuteKeys(c)
	a.tabMuteKeys(c)
	if lcell != nil {
		a.volumeKeys(c, false, func(d float64) { a.liveNudgeCellVolume(ls, d) })
	}
	a.windowPinKeys(c, false, a.togglePipAlwaysOnTop)
	a.windowSeeThroughKeys(c, false, true)
	t := *ui.DarkTheme()
	t.Inverse, t.InverseText = t.Text, t.Background // keep tooltip text opaque over the transparent video surface
	t.Background = ui.Color{}
	t.Font = a.effectiveUIFont()
	c.SetTheme(&t)
	a.syncAwake() // paused here while the main window builds no frame
	a.pipVideo.begin(a.pip)
	a.pipVideo.rotation = nil
	defer a.pipVideo.end()
	box := ui.Box(c).Fill().Font(t.Font).HandleInput(func(ev ui.InputEvent) bool {
		delta, ok := a.wheelVolume(ev)
		if !ok {
			return false
		}
		if ev.Mods&ui.Alt != 0 {
			switch {
			case lcell != nil:
				a.liveNudgeCellVolume(ls, delta)
			case bp != nil && bp.owner != nil:
				bp.owner.nudgeVolume(delta)
			case s != nil || hp != nil || bp != nil || lp != nil:
				a.nudgeVolume(delta)
			default:
				return false
			}
			a.redraw()
			return true
		}
		if nav == nil {
			return false
		}
		if ev.Precise { // a trackpad's swipe: one step
			same := ev.Time.Sub(a.swipeAt) < 200*time.Millisecond
			a.swipeAt = ev.Time
			if same {
				return true
			}
		}
		a.pipStep(nav, onOff(ev.DY > 0, 1, -1))
		return true
	})
	box.Children(func() {
		a.pipVideo.background(c, ui.RGB(0, 0, 0))
		// Over the background, which takes the wheel: it comes up to box
		// whatever shows, as the next video loads too.
		ui.Box(c.Key("pip-wheel")).Absolute().Top(0).Left(0).Right(0).Bottom(0)
		paused, title := a.paused, ""
		// What the bar has for what plays: the progress, the step to the
		// previous (-1) or next (+1) one, and the comments flying at w×h.
		var (
			progress             func()
			step                 func(d int)
			canPrev, canNext     bool
			prevLabel, nextLabel = "上一个", "下一个"
			fly                  func(w, h float32, late time.Duration) ([]dmFlying, time.Duration)
		)
		rated := func(flying []dmFlying, next time.Duration) ([]dmFlying, time.Duration) {
			if next > 0 {
				next = time.Duration(float64(next) / a.rate())
			}
			return flying, next
		}
		var waiting string
		if s != nil {
			p := a.cur()
			step = func(d int) { a.stepVideo(p, d, time.Now()) }
			canPrev, canNext = p.idx > 0, p.idx+1 < len(p.list)
		}
		defer func() { nav = step }() // set below for 红果 and B 站
		switch {
		case hp != nil:
			vp := hp.displayVP()
			if vp != nil {
				a.pipVideo.video(c, vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(vp.Size())
			}
			if !videoPictureReady(vp) {
				a.hgPlaybackCover(c, a.hg, hp.coverOf(hp.epIdx))
				waiting = onOff(hp.errInfo.Message == "" && hp.listErr.Message == "", "正在加载…", "视频暂时无法播放")
			}
			paused, title = hp.paused, hp.series.Title
			if _, ok := hp.currentEpisode(); ok {
				title += fmt.Sprintf(" · 第%d集", hp.episodeNumber(hp.epIdx))
			}
			progress = func() { a.hgProgress(c, hp, hp.at(), hp.duration()) }
			step = func(d int) {
				hp.lastNav = time.Time{}
				a.hgStepEpisode(d)
			}
			canPrev, canNext = hp.epIdx > 0, hp.epIdx+1 < len(hp.episodes)
			prevLabel, nextLabel = "上一集", "下一集"
			fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
				return a.hgFly(hp, w, h, late, dmPointer{})
			}
		case bp != nil:
			paused, title = bp.paused, biliPipTitle(bp)
			if bp.pl.vp != nil {
				a.pipVideo.video(c, bp.pl.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(bp.pl.vp.Size())
			}
			if !videoPictureReady(bp.pl.vp) { // the next part or episode loading, not nothing to play
				a.biliPipWaiting(c, bp.video.Cover, "正在解析 B 站播放流…")
			}
			at, dur := bp.at(), bp.duration()
			progress = func() { a.biliProgress(c, bp, at, dur) }
			if hasPrev, hasNext, hasMulti := bp.episodeNav(); hasMulti {
				step = a.biliStepPart
				canPrev, canNext = hasPrev, hasNext
				prevLabel, nextLabel = "上一集", "下一集"
			}
			fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
				return a.biliFly(bp, w, h, late, dmPointer{})
			}
		case lp != nil:
			paused, title = lp.paused, lp.room.Title
			if lp.pl.vp != nil {
				a.pipVideo.video(c, lp.pl.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.fitPip(lp.pl.vp.Size())
			}
			if !videoPictureReady(lp.pl.vp) {
				a.biliPipWaiting(c, lp.room.Cover, "正在连接 B 站直播流…")
			}
			fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
				return a.biliLiveFly(lp, w, h, late, dmPointer{})
			}
		case lcell != nil:
			a.liveTick(nil) // as the stage does, which the minimized window builds none of
			paused, title = lcell.paused, fmt.Sprintf("#%d %s", ls+1, lcell.displayTitle())
			lcell.rotation.show(rotationTarget{item: lcell}, lcell.pl.vp)
			a.pipVideo.rotation = &lcell.rotation
			if lcell.pl.vp != nil {
				a.pipVideo.video(c, lcell.pl.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				w, h := lcell.pl.vp.Size()
				a.fitPip(rotatedVideoSize(w, h, lcell.rotation.turns))
			}
			if !videoPictureReady(lcell.pl.vp) {
				waiting = onOff(lcell.paused, "已暂停", "正在连接直播流…")
			}
			if len(a.ml.visibleRoomSlots()) > 1 {
				step = a.liveStepPip
				canPrev, canNext = true, true
				prevLabel, nextLabel = "上一格", "下一格"
			}
			if a.ml.showsDanmaku(lcell) {
				fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
					return a.liveCellFly(lcell, w, h, late, dmPointer{})
				}
			}
		case s == nil:
			box.Center().Children(func() {
				ui.Text(c, tl(onOff(a.mode == modeHongguo, "在主窗口里选一部剧播放", "在主窗口里选一个视频播放"))).FontSize(13).TextColor(vid.muted)
			})
			return
		case s.albumOpen(): // the picture shown, moving on here too: the main window may draw nothing meanwhile
			if wait := a.tickAlbum(s, a.clockNow()); wait > 0 {
				c.After(wait)
			}
			a.syncClip()
			a.albumPicture(c, s, &a.pipVideo, 0)
			title = "@" + s.v.Author
		default:
			if s.vp != nil {
				a.pipVideo.video(c, s.vp, false, ui.Element{}, 0).Fill().Fit(ui.Contain)
				a.switchStream(s)
				a.fitPip(s.vp.Size())
			}
			if !videoPictureReady(s.vp) {
				a.playbackCover(c, a.img.get(s.v.Poster), ui.Contain)
				waiting = onOff(s.err == nil, "正在加载…", "视频暂时无法播放")
			}
			title = "@" + s.v.Author
			if shortVOD {
				at, of := s.at(), slotDuration(s)
				progress = func() { a.progress(c, s, at, of, false) }
				if s.vp == nil {
					break
				}
				dmAt := at
				if s.seeking {
					dmAt = s.seekTarget
				}
				a.loadDanmaku(s, dmAt) // as the stage does, which a minimized window builds none of
				fly = func(w, h float32, late time.Duration) ([]dmFlying, time.Duration) {
					t := s.seekTarget
					if !s.seeking {
						t = s.at() - time.Duration(float64(late)*a.rate())
					}
					return rated(flyDanmakuArea(a, &s.dm, s.danmaku, func(d dy.Danmaku) dy.Danmaku { return d }, t, w, h, dmPointer{}))
				}
			}
		}
		if waiting != "" {
			ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
				ui.Text(c, tl(waiting)).FontSize(13).TextColor(white).PassThrough()
			})
		}
		dmShown := true // a MyLive cell's fly comes only while its own 弹 is on
		switch {
		case hp != nil:
			dmShown = !a.dmHidden(modeHongguo)
		case bp != nil:
			dmShown = !a.dmHidden(modeBili) && !a.clear
		case lcell == nil:
			dmShown = a.dmShows(a.shortMode())
		}
		if fly != nil && dmShown {
			a.danmakuLayer(c, "pip-danmaku", !paused, func(w, h float32, late time.Duration, _ dmPointer) ([]dmFlying, time.Duration) {
				return fly(w, h, late)
			})
		}
		canSpeed := hp != nil || bp != nil || shortVOD
		speedOpen := ui.Local(box, "pip-speed-open", func() bool { return false })
		if canSpeed {
			a.boostBadge(c)
		} else {
			*speedOpen = false
		}
		// Popovers pass outside presses through. The first click should only dismiss the menu.
		if !*speedOpen {
			ui.Box(c.Key("pip-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).HandleInput(func(ev ui.InputEvent) bool {
				return a.pipPictureInput(ev, toggle, startPipSystemDrag)
			})
		}
		if !box.Hovered() && !paused && !*speedOpen {
			return
		}
		ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.6), 180).Children(func() {
			if progress != nil {
				progress()
			}
			ui.Row(c).Wrap().Padding(2, 6).GapX(4).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				stepButton := func(key string, icon *ui.SVG, label string, can bool, d int) {
					b := iconButton(c.Key(key), icon, 15, onOff(can, white, vid.faint), label)
					if !can {
						b.Disabled(true)
					} else if b.Clicked() {
						step(d)
						a.redraw()
					}
				}
				if step != nil {
					stepButton("pip-prev", iconBack, prevLabel, canPrev, -1)
				}
				if iconButton(c.Key("pip-toggle"), onOff(paused, iconPlay, iconPause), 16, white, onOff(paused, "播放", "暂停")).Clicked() {
					toggle()
					a.redraw()
				}
				if step != nil {
					stepButton("pip-next", iconNext, nextLabel, canNext, 1)
				}
				ui.Text(c, tl(title)).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.85)).SingleLine().Basis(0).Grow(1).MinWidth(0)
				if canSpeed {
					a.pipSpeedButton(c, bp, speedOpen)
				}
				ui.Row(c).Wrap().GapX(4).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					a.pipShapeButton(c)
					pipPinLabel := onOff(a.pipPinned(), "取消置顶", "窗口置顶")
					if iconButton(c.Key("pip-pin"), onOff(a.pipPinned(), iconPinFilled, iconPin), 16, onOff(a.pipPinned(), vid.accent, white), pipPinLabel).
						Tooltip(tl(pipPinLabel)).Clicked() {
						a.togglePipAlwaysOnTop()
					}
					if iconButton(c.Key("pip-stealth"), iconEyeOff, 16, onOff(a.stealth.on, vid.accent, white), onOff(a.stealth.on, "关闭隐身模式", "隐身模式")).Clicked() {
						a.toggleStealth()
						a.redraw()
					}
					if iconButton(c.Key("pip-back"), iconPipBack, 16, white, "回到主窗口").Clicked() {
						a.leavePip()
						a.redraw()
					}
					if iconButton(c.Key("pip-close"), iconClose, 15, white, "关闭小窗").Clicked() {
						if !paused {
							toggle()
						}
						a.setPip(false)
						a.redraw()
					}
				})
			})
		})
	})
}

type pipPress struct {
	x, y          float32
	down, dragged bool
	clicked       bool // the OS counts presses even when the first one was a drag
}

// Keep presses in the client for clicks and double clicks under 4 px (#620).
// At 4 px, hand the drag to the OS for snapping (#643), falling back to
// SetPosition where native dragging is unavailable.
func (a *app) pipPictureInput(ev ui.InputEvent, toggle func(), startDrag func(*mygo.Window) bool) bool {
	p := &a.pipPress
	if ev.Button != 0 {
		return false
	}
	if ev.Kind == ui.InputPointerDown {
		p.x, p.y, p.down, p.dragged = ev.X, ev.Y, true, false
		return true
	}
	if !p.down || (ev.Kind != ui.InputPointerMove && ev.Kind != ui.InputPointerUp) {
		return false
	}
	dx, dy := ev.X-p.x, ev.Y-p.y
	if !p.dragged && dx*dx+dy*dy >= 16 {
		p.dragged, p.clicked = true, false
		if ev.Kind == ui.InputPointerMove {
			// ReleaseCapture can synchronously send a canceled pointer up.
			drag := *p
			*p = pipPress{}
			if startDrag(a.pip) {
				return true
			}
			*p = drag
		}
	}
	if ev.Kind == ui.InputPointerUp {
		p.down = false
		double := p.clicked && ev.Clicks == 2
		p.clicked = !p.dragged && !ev.Canceled
		if p.clicked {
			toggle() // the second click undoes the first before returning
			if double {
				a.leavePip()
			}
			a.redraw()
		}
	} else if p.dragged && a.pip != nil {
		x, y := a.pip.Position()
		a.pip.SetPosition(x+int(math.Round(float64(dx))), y+int(math.Round(float64(dy))))
	}
	return true
}

// pipShapeButton is 小窗方向 in 小窗's bar (#371): 自动, 竖屏 or 横屏, a
// click on it the next of them.
func (a *app) pipShapeButton(c *ui.Context) {
	i := 0
	for j, p := range pipShapes {
		if p.value == a.pipShape {
			i = j
		}
	}
	label := pipShapes[i].label
	if pipChip(c.Key("pip-shape"), label, "小窗方向："+label, "小窗方向：自动跟随视频 / 固定竖屏 / 固定横屏，点一下切换").Clicked() {
		a.setPipShape(pipShapes[(i+1)%len(pipShapes)].value)
	}
}

func (a *app) pipSpeedButton(c *ui.Context, bp *biliPlayer, open *bool) {
	base := a.playSpeed()
	if bp != nil {
		base = a.biliSpeedFor(bp)
	}
	label := strings.TrimSuffix(fmt.Sprintf("%.2f", base), "0") + "x"
	if a.fwd.boosted {
		label = fmt.Sprintf("%gx", a.boostRateValue())
	}
	b := pipChip(c.Key("pip-speed"), label, "倍速："+label, "倍速")
	if a.fwd.boosted {
		b.Background(vid.accent)
	}
	if b.Clicked() {
		*open = !*open
	}
	// Fit both minimum shapes, 240×135 and 135×240.
	w, _ := c.Size()
	const cellW = 54
	cols := onOff(w >= 240, 4, 2)
	a.barMenu(c, "pip-speed-menu", b, open, float32(cols*cellW+12), func() {
		ui.Row(c).Wrap().GapY(1).Children(func() {
			for _, rate := range speeds {
				item := choice(c, fmt.Sprintf("%gx", rate), rate == base).Size(cellW, 26).PaddingX(3)
				if !item.Clicked() {
					continue
				}
				*open = false
				if bp != nil {
					a.biliSetSpeedFor(bp, rate)
				} else {
					a.setSpeed(a.mode, rate)
				}
				a.redraw()
			}
		})
	})
}

func pipChip(c *ui.Context, text, label, tip string) ui.Element {
	b := ui.ButtonBase(c).Height(22).PaddingX(7).Radius(6).Center().FocusRing(false).Label(tl(label)).Tooltip(tl(tip))
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.16))
	}
	return b.Children(func() {
		ui.Text(c, tl(text)).FontSize(11.5).FontWeight(600).TextColor(white).SingleLine()
	})
}

// redraw has both windows build again, after a change in the other one.
func (a *app) redraw() {
	a.refreshTrayMenu()
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.pip != nil {
		a.pip.Invalidate()
	}
	if a.splitWin != nil {
		a.splitWin.Invalidate()
	}
	a.biliInvalidateWindows()
	a.liveInvalidateWindows()
}

// The window's least size: what the dock, bars and rails need, or while a
// video plays, what the video alone and its bar need (网页全屏), so that a
// vertical drama can take a window as narrow as itself (#12).
const (
	minWinW, minWinH         = 960, 620
	launchWinW, launchWinH   = 1280, 820 // a first launch's, before window-state.json has one
	fqMinWinW                = 500       // MyFanqie reading/browsing shrinks narrower than video modes (#433)
	theaterMinW, theaterMinH = 400, 200  // a side panel, 360, floats in it
)

// theaterSide is a panel w wide in 网页全屏, the comments or the episodes: beside
// the video where the window leaves it theaterVideoW, else over it at the
// right, as a phone's sheet, the window as narrow as the user made it.
func (a *app) theaterSide(c *ui.Context, key string, w float32, panel func()) ui.Element {
	// Inset 16 all round: apart from the video beside it as from the window's
	// edges. Where the window's own buttons sit over its top (Windows' on the
	// right, or macOS's when the window leaves no room left of it), it starts
	// below them, so its own close button stays in reach.
	winW, _ := a.roomSize(c)
	top := float32(16)
	if bar := c.TitleBar(); (!a.splitHorizontal() && bar.Right > 0) || winW-16-w < bar.Left {
		top = max(top, bar.Bottom+8)
	}
	box := ui.Row(c.Key(key)).Padding(top, 16, 16, 16).AlignItems(ui.Stretch)
	if !panelBeside(winW, w) {
		box.Absolute().Top(0).Right(0).Bottom(0).ZIndex(40)
	}
	return box.Children(panel)
}

// theaterVideoW is the least the video keeps beside a panel in 网页全屏: room
// for a bar's always-shown controls and 去黑边.
const theaterVideoW = 360

// dialogCaptionSafeTop returns the top inset a centered DialogBase backdrop
// needs so the dialog panel (and its top-right close button) sits below native
// top-right window caption buttons (Windows/Linux minimize/maximize/close).
func dialogCaptionSafeTop(c *ui.Context) float32 {
	if bar := c.TitleBar(); bar.Right > 0 {
		return max(bar.Bottom, bar.Height, float32(36)) + 8
	}
	if runtime.GOOS == "windows" {
		return topBarHeight + 8
	}
	return 0
}

// dialogSafeSize computes a centered DialogBase panel's size and backdrop top
// padding so the panel stays inside compact viewports and clears native
// top-right window caption buttons.
func dialogSafeSize(c *ui.Context, wantW, wantH, marginX, marginY float32) (panelW, panelH, topPad float32) {
	w, h := c.Size()
	topPad = dialogCaptionSafeTop(c)
	availW := max(float32(160), w-marginX)
	panelW = min(wantW, availW)
	bottomPad := float32(0)
	if topPad > 0 {
		bottomPad = 16
	}
	availH := max(float32(160), h-max(marginY, topPad+bottomPad))
	panelH = min(wantH, availH)
	return panelW, panelH, topPad
}

// panelBeside tells whether theaterSide lays a panel w wide beside the video
// in a window winW wide, rather than over it.
func panelBeside(winW, w float32) bool { return winW >= theaterVideoW+w+32 }

// commentsMinH is the least the comments keep under the video, for their
// tabs and a comment or two (#207).
const commentsMinH = 160

// belowSplit lays stage over panel, the comments or live chat under the
// video while 互动面板位置 is 下方 (#207, #325): the divider between them
// sizes the panel, its height kept in a.commentsH for every mode, and a
// double click on it puts back the default. stageMin is the least the video
// side keeps. The panel fills its pane's width (panelWidth): a width of its
// own, as the last frame's, would hold the page that wide as the window
// narrows.
func (a *app) belowSplit(c *ui.Context, key string, stageMin float32, stage func(), panel func()) {
	_, roomH := a.roomSize(c)
	def := max(commentsMinH, float32(math.Round(float64(roomH*0.42))))
	if a.commentsH <= 0 {
		a.commentsH = def
	}
	// Each pane is a row, as the stage and the panel are laid out beside each
	// other: they take the room's width, not their content's, which a stage
	// first laid out sizes to all its bar's buttons (barFit).
	ui.SplitVertical(c, &a.commentsH, func() {
		ui.Row(c.Key(key + "-stage")).Fill().MinWidth(0).AlignItems(ui.Stretch).Children(stage)
	}, func() {
		ui.Row(c.Key(key + "-pane")).Fill().MinWidth(0).AlignItems(ui.Stretch).Children(panel)
	}).SplitSecond().SplitReset(def).SplitLimits(ui.SplitLimits{FirstMin: stageMin, SecondMin: commentsMinH}).
		SplitGap(12).Label(tl("互动面板分隔条")).Grow(1).AlignSelf(ui.Stretch).MinWidth(0).MinHeight(0)
}

// theaterBelow is belowSplit in 网页全屏: the video over the panel, which
// keeps 16 from the window's edges.
func (a *app) theaterBelow(c *ui.Context, key string, stage, panel func()) {
	a.belowSplit(c, key, theaterMinH, stage, func() {
		ui.Row(c).Fill().Padding(0, 16, 16, 16).AlignItems(ui.Stretch).Children(panel)
	})
}

// panelWidth sizes a comments or chat panel: w wide beside the video, or its
// pane's whole width under it (belowSplit).
func (a *app) panelWidth(panel ui.Element, w float32) ui.Element {
	if a.commentsBelow {
		return panel.Grow(1).MinWidth(0)
	}
	return panel.Width(w)
}

// theaterDragH is how far down a player's stage moves the window in 网页全屏,
// which draws no top bar.
const theaterDragH = 44

// modeMinSize returns the non-player minimum window size for the active mode.
// Standalone MyFanqie allows narrower windows so readers can place the novel
// beside other apps on scaled screens (#433).
func (a *app) modeMinSize() (int, int) {
	if a.mode == modeFanqie && (!a.split.on || a.split.detached) {
		return fqMinWinW, minWinH
	}
	return minWinW, minWinH
}

// syncMinSize fits the window's least size, and 网页全屏, to what it shows.
// While a video plays the window shrinks past what the dock, bars and rails
// need, and the video then fills it on its own (#16); grown back, the
// regular layout returns. Out of 网页全屏 by hand while that small, or with
// the video gone, the window takes back the size the regular layout last had.
func (a *app) syncMinSize(c *ui.Context) {
	var win sizedWindow
	if a.win != nil {
		win = a.win
	}
	w, h := c.Size()
	a.syncWindowSize(win, w, h, c.Zoom())
}

// sizedWindow is what syncWindowSize does with a window: *mygo.Window.
type sizedWindow interface {
	IsMaximized() bool
	IsFullScreen() bool
	IsMinimized() bool
	SetMinimumSize(width, height int)
	SetSize(width, height int)
}

// syncWindowSize is syncMinSize for win, nil without a window, whose view
// is w by h, zoomed by z. Only a normal window has a size of the layout's:
// a maximized, full-screen or minimized one has the system's, which is
// neither kept as the regular size nor sized (#1007). Kept, a maximized
// frame came back as the bounds of a normal window too small for the
// layout, out of 网页全屏, its edges past the screen where no drag could
// reach them; sized, a maximized window lost its maximized state.
func (a *app) syncWindowSize(win sizedWindow, w, h, z float32) {
	player := a.showsPlayer()
	minW, minH := a.modeMinSize()
	minGrew := a.lastMinW > 0 && minW > a.lastMinW
	a.lastMinW = minW
	normal := !a.winFS
	if win != nil {
		normal = !win.IsMaximized() && !win.IsFullScreen() && !win.IsMinimized()
	}
	small := w < float32(minW) || h < float32(minH)
	switch {
	case a.autoTheater && !a.theater: // left by hand
		a.autoTheater = false
	case a.autoTheater && (!small || !player):
		a.theater, a.autoTheater = false, false
	case !a.theater && player && small && !a.wasSmall && !minGrew: // shrunk just now
		a.theater, a.autoTheater = true, true
	}
	a.wasSmall = small
	videoOnly := a.theater && player
	if !videoOnly && !small && normal {
		a.regularSize = [2]int{int(w), int(h)}
	}
	if win == nil {
		return
	}
	// The window's sizes are in its own units, z times the view's.
	zoomed := func(w, h int) [2]int {
		return [2]int{int(math.Ceil(float64(float32(w) * z))), int(math.Ceil(float64(float32(h) * z)))}
	}
	least := zoomed(minW, minH)
	if player {
		least = zoomed(theaterMinW, theaterMinH)
	}
	if least != a.minSize {
		a.minSize = least
		win.SetMinimumSize(least[0], least[1])
	}
	if !videoOnly && small && normal {
		size := zoomed(max(a.regularSize[0], minW), max(a.regularSize[1], minH))
		win.SetSize(size[0], size[1])
	}
}

// uiScales are 界面大小's steps (#37): the whole view zooms, text, icons
// and spacing alike, as a browser zooms a page.
var uiScales = []float32{0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5}

// zoomScale is 界面大小, 1 unless chosen.
func (a *app) zoomScale() float32 { return onOff(a.uiScale > 0, a.uiScale, 1) }

// stepZoom moves 界面大小 d steps; 0 puts it back to 100%.
// From a wheel's step between them (#965) it goes to the nearest step that
// way. The window's corner shows the zoom it lands on.
func (a *app) stepZoom(d int) {
	z, cur := float32(1), a.zoomScale()
	switch {
	case d > 0:
		z = max(cur, uiScales[len(uiScales)-1])
		if i := slices.IndexFunc(uiScales, func(s float32) bool { return s > cur }); i >= 0 {
			z = uiScales[i]
		}
	case d < 0:
		z = min(cur, uiScales[0])
		for _, s := range uiScales {
			if s < cur {
				z = s
			}
		}
	}
	a.setUIScale(z)
}

func (a *app) onMacCloseMenu(w *mygo.Window) bool {
	return a.onMacCloseMenuWith(w, func(win *mygo.Window) {
		if win != nil {
			win.Close()
		}
	})
}

func (a *app) onMacCloseMenuWith(w *mygo.Window, closeWin func(*mygo.Window)) bool {
	if a.browserHandleCloseShortcut(w) {
		return true
	}
	if closeWin != nil {
		closeWin(w)
	}
	return false
}

// installZoomMenu makes the zoom items of macOS's 显示 menu step 界面大小.
// The default menu's items zoom web pages only and do nothing here, yet
// take ⌘= ⌘- ⌘0 before the view sees them. Elsewhere there is no menu and
// the view's own shortcuts take the keys.
func (a *app) installZoomMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	zoom := func(d int) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { a.post(func() { a.stepZoom(d) }) }
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleFileMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleClose, Click: func(_ *mygo.MenuItem, w *mygo.Window) {
				a.post(func() {
					a.onMacCloseMenu(w)
				})
			}},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleToggleDevTools},
			mygo.Separator(),
			{Role: mygo.RoleResetZoom, Click: zoom(0)},
			{Role: mygo.RoleZoomIn, Click: zoom(1)},
			{Role: mygo.RoleZoomOut, Click: zoom(-1)},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	}))
}

// fitZoom is the zoom the view takes: 界面大小, but no larger than lets the
// regular layout fit on the window's screen.
func (a *app) fitZoom() float32 {
	z := a.zoomScale()
	if z <= 1 || a.win == nil {
		return z
	}
	b, cb := a.win.Bounds(), a.win.ContentBounds()
	work := mygo.Screen.DisplayMatching(b).WorkArea
	room := min(float32(work.Width-(b.Width-cb.Width))/minWinW, float32(work.Height-(b.Height-cb.Height))/minWinH)
	return max(1, min(z, room))
}

// showsPlayer tells whether the mode plays a video, which 网页全屏 fills.
func (a *app) showsPlayer() bool {
	switch a.mode {
	case modeHongguo:
		return a.hgPlaying()
	case modeBili:
		return a.biliPlaying() || a.biliLivePlaying()
	case modeRenren:
		return a.rrPlaying()
	case modeTVBox:
		return a.tvPlaying() || a.tvLivePlaying()
	case modeYouTube:
		return a.ytPlaying()
	case modeFanqie:
		return false
	case modeLive:
		return a.livePlaying()
	case modeXimalaya:
		return false
	default:
		if a.mode.isPlugin() {
			return a.pluginPlaying()
		}
	}
	return len(a.pages) > 0 && a.cur().plays()
}

// leftEdgeOwner identifies which control owns pointer hover along the left edge.
type leftEdgeOwner uint8

const (
	leftEdgeNone leftEdgeOwner = iota
	leftEdgePageDock
	leftEdgeModeDock
)

// 网页全屏 and 全屏 keep the mode's own dock sliding out of the left edge, even
// with auto-hide off, the other modes listed under it (#548, #890). Live has
// no dock, so the edge stays the mode switcher's.
func (a *app) pageDockAtEdge() bool {
	if a.theater && a.showsPlayer() {
		return a.mode != modeLive && !(a.split.on && !a.split.detached && a.split.zoomed)
	}
	if a.mode == modeBili && a.biliPlaying() && a.biliImmersiveWatch() && !a.commentsBelow {
		return false
	}
	return a.dockAway()
}

// leftEdge resolves the single owner of the window's left edge (#538, #548).
func (a *app) leftEdge(modalOpen bool) leftEdgeOwner {
	if modalOpen || a.brandMenuOpen {
		return leftEdgeNone
	}
	if a.browser.on && a.browserLayout() == browserTabsSide && !a.browserChromeAutoHidden() {
		return leftEdgeNone
	}
	if a.pageDockAtEdge() {
		return leftEdgePageDock
	}
	if (a.mode == modeFanqie || a.fqHosted()) && a.fq != nil && a.fq.top() != nil && a.fq.top().kind == fqPageReader && a.fq.reader.tocOpen {
		return leftEdgeNone
	}
	if a.dockOff {
		return leftEdgeNone
	}
	return leftEdgeModeDock
}

// canFit tells whether 贴合视频 shows: in 网页全屏, where the window is the
// video's to size.
func (a *app) canFit() bool { return a.theater && !a.fullScreen() }

// fitButtonW is what 去黑边 takes of a bar, with the gap before it.
const fitButtonW float32 = 80

// theaterPanel is the panel theaterSide shows beside the video, which
// 去黑边 plans around: w wide while open, 0 while closed, and how it closes.
type theaterPanel struct {
	w     float32
	close func()
}

// sidePanel is the theaterPanel w wide that open shows.
func sidePanel(open *bool, w float32) theaterPanel {
	return theaterPanel{w: onOff(*open, w, 0), close: func() { *open = false }}
}

// drawerPanel is sidePanel for a panel 互动面板位置 can put under the video,
// where 去黑边 plans for the video alone (#325).
func (a *app) drawerPanel(open *bool, w float32) theaterPanel {
	if a.commentsBelow {
		return theaterPanel{}
	}
	return sidePanel(open, w)
}

// fitPlan is what 去黑边 does: the window's content size it takes, in the
// view's units, and whether the panel closes first, as at that size it would
// float over the picture.
type fitPlan struct {
	w, h       float32
	closePanel bool
}

// pixels is the plan's content size in the window's DIPs, the view zoomed by z.
func (p fitPlan) pixels(z float32) (int, int) {
	return int(math.Round(float64(p.w * z))), int(math.Round(float64(p.h * z)))
}

// planFit is 去黑边 for a window win (content, in the view's units) in
// 网页全屏, a picture of shape r on its stage and a panel side wide beside it
// (0 while closed), with room for the content on the screen: the stage takes
// the picture's shape, the window kept within theaterMinW×theaterMinH, by
// growing the other way, and room. The panel stays where it leaves the
// picture theaterVideoW beside it, else closes. gain is how many px of black
// bars it takes away.
func planFit(win [2]float32, r, side float32, room [2]float32) (p fitPlan, gain float32) {
	beside := float32(0)
	if side > 0 && panelBeside(win[0], side) {
		beside = side + 32
	}
	sw, sh := win[0]-beside, win[1]
	tw, th := sw, sh
	if sw > sh*r {
		tw = sh * r
	} else {
		th = sw / r
	}
	if side > 0 && (beside == 0 || tw < theaterVideoW) {
		p.closePanel, beside = true, 0
	}
	if tw+beside < theaterMinW {
		tw = theaterMinW - beside
		th = tw / r
	}
	if th < theaterMinH {
		th = theaterMinH
		tw = th * r
	}
	tw, th = min(tw, room[0]-beside), min(th, room[1])
	p.w, p.h = tw+beside, th
	return p, blackBars(sw, sh, r) - blackBars(tw, th, r)
}

// blackBars is how many px a stage w×h leaves beside or above a picture of
// shape r.
func blackBars(w, h, r float32) float32 { return max(w-h*r, h-w/r) }

// fitFor is 去黑边 for a bar under a stage sw wide whose always-shown
// controls take base, beside side: nil while it does not show, which is
// outside 网页全屏, where it would take away less than 8 px of black bars,
// and where the bar has no room for it.
func (a *app) fitFor(c *ui.Context, vp videoPlayer, sw, base float32, side theaterPanel) *fitAction {
	if vp == nil {
		return nil
	}
	vw, vh := vp.Size()
	vw, vh = rotatedVideoSize(vw, vh, a.videoRotation.of(vp).turns)
	return a.fitSize(c, vw, vh, sw, base, side)
}

// fitSize is fitFor for a picture vw by vh, as a 图文 post's shown.
func (a *app) fitSize(c *ui.Context, vw, vh int, sw, base float32, side theaterPanel) *fitAction {
	if !a.canFit() || sw-base < fitButtonW {
		return nil
	}
	winW, winH := a.roomSize(c) // in 网页全屏 the stage is the window's height
	if vw <= 0 || vh <= 0 || winW <= 0 || winH <= 0 {
		return nil
	}
	win := [2]float32{winW, winH}
	p, gain := planFit(win, float32(vw)/float32(vh), side.w, a.contentRoom(c, win))
	if gain < 8 {
		return nil
	}
	return &fitAction{fitPlan: p, close: side.close}
}

// fitAction is a 去黑边 that shows: its plan, and how the panel closes.
type fitAction struct {
	fitPlan
	close func()
}

// width is what 去黑边 takes of its bar: nothing while it does not show.
func (f *fitAction) width() float32 { return onOff(f != nil, fitButtonW, 0) }

// contentRoom is the most content the window can have on its screen, in the
// view's units: the screen's work area less the window's frame, never less
// than win, the content now. Without a screen to ask, it is win.
func (a *app) contentRoom(c *ui.Context, win [2]float32) [2]float32 {
	if a.win == nil {
		return win
	}
	b, cb := a.win.Bounds(), a.win.ContentBounds()
	work := mygo.Screen.DisplayMatching(b).WorkArea
	z := c.Zoom()
	return [2]float32{
		max(win[0], float32(work.Width-(b.Width-cb.Width))/z),
		max(win[1], float32(work.Height-(b.Height-cb.Height))/z),
	}
}

// fitButton is 去黑边 in a bar, while fit shows: it sizes the window so that
// the stage takes the picture's shape, the black bars gone. Named for what it
// does and there only when it can, so that it says what it is for.
func (a *app) fitButton(c *ui.Context, key string, fit *fitAction) {
	if fit == nil {
		return
	}
	b := ui.ButtonBase(c.Key(key)).Height(26).PaddingX(9).Gap(5).Radius(13).AlignItems(ui.Center).
		FocusRing(false).Label(tl("去黑边：窗口贴合视频比例"))
	b.Background(ui.RGBA(255, 255, 255, onOff(b.Hovered(), float32(0.26), 0.14))).Children(func() {
		ui.Icon(c, iconFitVideo).Size(14, 14).TextColor(white)
		ui.Text(c, tl("去黑边")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
	})
	if b.Clicked() {
		a.fitWindow(c.Zoom(), fit)
	}
}

// fitWindow carries out fit, the view zoomed by z.
func (a *app) fitWindow(z float32, fit *fitAction) {
	if fit.closePanel {
		fit.close()
	}
	if a.win == nil {
		return
	}
	if a.win.IsMaximized() {
		a.win.Unmaximize()
	}
	a.win.SetContentSize(fit.pixels(z))
}

// fullScreen tells whether the window fills the screen.
func (a *app) fullScreen() bool {
	if a.win != nil {
		return a.win.IsFullScreen()
	}
	return a.winFS
}

// toggleFullScreen enters full screen, or leaves it for the layout it came
// from: 网页全屏, its window fitted to the video, stays so (#24). Escape and
// the back buttons leave both, through setFullScreen.
func (a *app) toggleFullScreen() {
	on := !a.fullScreen()
	if on {
		a.theaterPrev = a.theater
	}
	if a.win != nil {
		a.win.SetFullScreenMaximized(a.fullScreenMaximized)
		a.win.SetFullScreen(on)
	} else {
		a.winFS = on
	}
	a.theater = on || a.theaterPrev
}

func (a *app) volumeWheel(nudge func(float64)) func(ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		if a.windowWheel(ev) {
			return true
		}
		delta, ok := a.wheelVolume(ev)
		if ok {
			nudge(delta)
		}
		return ok
	}
}

// volumePanelWheel is the input of a volume panel: the wheel turns the
// sound (#1000), and it takes every other scroll over it, a swipe's
// momentum and a sideways one, so none reaches the picture under it to
// step to another video.
func (a *app) volumePanelWheel(nudge func(float64)) func(ui.InputEvent) bool {
	wheel := a.volumeWheel(nudge)
	return func(ev ui.InputEvent) bool { return wheel(ev) || ev.Kind == ui.InputScroll }
}

// wheelVolume is how much a turn of the wheel, or a trackpad's swipe, ev
// turns the sound up (above 0) or down, by 滚轮音量步进 a notch; false for
// an event that turns none.
func (a *app) wheelVolume(ev ui.InputEvent) (float64, bool) {
	if ev.Kind != ui.InputScroll || ev.DY == 0 || ev.Momentum {
		return 0, false
	}
	step := float64(a.wheelVolumeStep()) / 100
	if ev.Precise {
		return min(step, max(-step, -float64(ev.DY)*step/40)), true
	}
	return math.Copysign(step, -float64(ev.DY)), true
}

// pictureAction is what 设置 has a click of the right or the middle button
// do over a playing video's picture (#963).
type pictureAction string

const (
	pictureNone       pictureAction = ""
	pictureFullScreen pictureAction = "fullscreen"
	pictureTheater    pictureAction = "theater"
)

var pictureActions = []struct {
	action pictureAction
	label  string
}{{pictureNone, "无"}, {pictureFullScreen, "切换全屏"}, {pictureTheater, "切换网页全屏"}}

// parsePictureAction reads a saved action; anything else is none.
func parsePictureAction(s string) pictureAction {
	for _, p := range pictureActions {
		if string(p.action) == s {
			return p.action
		}
	}
	return pictureNone
}

func pictureActionLabel(act pictureAction) string {
	for _, p := range pictureActions {
		if p.action == act {
			return p.label
		}
	}
	return pictureActions[0].label
}

// pictureButtonAction is what button 1 (right) or 2 (middle) does over the
// picture. The right button's former switch, rightClickFullScreen, still
// means 切换全屏 where no action was chosen.
func (a *app) pictureButtonAction(button int) pictureAction {
	switch button {
	case 1:
		if a.rightClick == pictureNone && a.rightClickFullScreen {
			return pictureFullScreen
		}
		return a.rightClick
	case 2:
		return a.middleClick
	}
	return pictureNone
}

// setRightClick chooses the right button's action, keeping its former switch
// in step for a build that reads only that.
func (a *app) setRightClick(act pictureAction) {
	a.rightClick = act
	a.rightClickFullScreen = act == pictureFullScreen
}

// pictureClickInput is 设置's right and middle click over a video's picture
// (#963): a click of a button set to 切换全屏 calls fullScreen, one set to
// 切换网页全屏 calls theater, and the press is the picture's, not its
// menu's. theater is nil where the picture has no 网页全屏; the click is
// then left alone. It reports whether it took ev.
func (a *app) pictureClickInput(ev ui.InputEvent, fullScreen, theater func()) bool {
	var act func()
	switch a.pictureButtonAction(ev.Button) {
	case pictureFullScreen:
		act = fullScreen
	case pictureTheater:
		act = theater
	}
	if act == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		return true
	case ui.InputPointerUp:
		if !ev.Canceled && !a.gesture.took {
			act()
		}
		return true
	}
	return false
}

// playerStep is 上一个 / 下一个 of what the mode shows, as its keys and the
// mouse gestures have it, nil where there is none.
func (a *app) playerStep() func(d int) {
	switch {
	case a.isShortVideo():
		return a.step
	case a.hgPlaying():
		return a.hgSwipe
	case a.biliPlaying():
		return a.biliStepPart
	case a.rrPlaying():
		return a.rrStepEpisode
	case a.tvPlaying():
		return a.tvStepEpisode
	case a.pluginPlaying():
		return a.pluginStepEpisode
	}
	return nil
}

// refreshFunc loads the list showing anew, as F5 does, nil where nothing
// does.
func (a *app) refreshFunc() func() {
	switch a.mode {
	case modeBili:
		return a.biliRefreshKey
	case modeDouyin, modeTikTok:
		return a.refreshKey
	case modeYouTube:
		return a.ytRefreshKey
	case modeRenren:
		return a.rrRefreshKey
	case modeHongguo:
		return func() {
			if a.hg != nil && a.hg.top() == nil && a.hg.root != hgRootFeed {
				a.hgRefreshRoot()
			}
		}
	case modeFanqie:
		return a.fqRefreshKey
	case modeTVBox:
		return func() {
			if a.tv != nil && a.tv.top() == nil && a.tv.root != tvRootMine {
				a.tvSelectRoot(a.tv.root)
			}
		}
	case modeXimalaya:
		return a.xmRefreshKey
	}
	return a.pluginActiveRefreshFunc()
}

// videoInput is what the pointer does over a long video's picture (#194): a
// click plays or pauses it; a double click goes full screen or back, the
// first click's pause undone; the wheel turns the sound up or down rather
// than going to another episode.
func (a *app) videoInput(toggle func()) func(ui.InputEvent) bool {
	menus := a.bar()
	return func(ev ui.InputEvent) bool {
		if menus.pictureInput(ev) || a.pictureClickInput(ev, a.toggleFullScreen, a.toggleTheater) || a.windowWheel(ev) {
			return true
		}
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0:
			a.blurClick.onPointerDown(a.clockNow(), ev.Clicks, a.blurResume != nil)
			return true
		case ev.Kind == ui.InputPointerUp && ev.Button == 0:
			suppressed := a.blurClick.onPointerUp(a.clockNow(), ev.Clicks, ev.Canceled, true)
			if !ev.Canceled {
				if !suppressed {
					toggle()
				}
				if ev.Clicks == 2 {
					a.toggleFullScreen()
				}
			}
			return true
		}
		if d, ok := a.wheelVolume(ev); ok {
			a.nudgeVolume(d)
			return true
		}
		return false
	}
}

// setFullScreen has the video fill the screen, or not: the window full
// screen, and the video filling it.
func (a *app) setFullScreen(on bool) {
	if a.win != nil {
		a.win.SetFullScreenMaximized(a.fullScreenMaximized)
		a.win.SetFullScreen(on)
	} else {
		a.winFS = on
	}
	a.theater = on
}

// slotDuration is how long s's video runs: as its audio player or Douyin
// says, else as its open stream does, the only one to know a local file's
// (#860).
func slotDuration(s *slot) time.Duration {
	if s.ap != nil && s.ap.Duration() > 0 {
		return s.ap.Duration()
	}
	if s.v.Duration > 0 || s.live == nil || s.v.Live != nil {
		return s.v.Duration
	}
	return s.live.Duration()
}

// progressFPS is how often the bar's fill moves on as the video plays: a few
// px a second, smooth at it.
const progressFPS = 30

// progress is the line of how far the video played, over the bar, as
// Douyin's: inset as the bar's buttons are, thicker under the pointer with a
// knob, the stretch up to the pointer lighter and the time there above it.
// A press or a drag moves the video there, at its release. A video with
// 章节 (chapter_list) has a white dot where each starts, as Douyin's app,
// and the time above the pointer names the chapter there; one with frames
// (big_thumbs) shows the frame there above it, where frames: not in the
// picture-in-picture window, which may be lower than the frame.
func (a *app) progress(c *ui.Context, s *slot, at, of time.Duration, frames bool) {
	bar := ui.Box(c.Key("progress")).Height(18).Margin(0, 12).Cursor(ui.CursorPointer).Label(tl("进度"))
	w := bar.Bounds().W
	frac := func(x float32) float32 {
		if w <= 0 {
			return 0
		}
		return max(0, min(1, x/w))
	}
	bar.HandleInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0 && of > 0 && (s.dec != nil || s.live != nil && s.v.Live == nil):
			a.dragging, a.dragAt = true, frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerMove && a.dragging:
			a.dragAt = frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerUp && a.dragging:
			a.dragging = false
			if !ev.Canceled {
				a.seek(s, time.Duration(float64(of)*float64(frac(ev.X))))
			}
			return true
		}
		return false
	})
	f := float32(0)
	if of > 0 {
		f = min(1, float32(at)/float32(of))
	}
	if a.dragging {
		f = a.dragAt
	}
	// Asked for as it is built, the pointer brings a frame each time it moves
	// over the bar: the time above it follows it, not the clock's redraws.
	px, _, over := bar.PointerPosition()
	hot := over || a.dragging
	pointer := frac(px)
	if a.dragging {
		pointer = a.dragAt
	}
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		f := f
		if s.vp != nil && !a.dragging && of > 0 { // the clock as it paints, gliding without building the view
			f = min(1, float32(s.at())/float32(of))
			if !a.paused {
				p.AnimationFrameRate(progressFPS)
			}
		}
		h := float32(3)
		if hot {
			h = 5
		}
		y := r.Y + r.H/2 - h/2
		// A faint dark edge keeps the line seen over a bright picture.
		p.Fill(ui.Rect{X: r.X - 1, Y: y - 1, W: r.W + 2, H: h + 2}, ui.RGBA(0, 0, 0, 0.25), h/2+1)
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, ui.RGBA(255, 255, 255, 0.3), h/2)
		if hot && !a.dragging && pointer > f {
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * pointer, H: h}, ui.RGBA(255, 255, 255, 0.5), h/2)
		}
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * f, H: h}, white, h/2)
		// The chapters' dots: white, a dark ring keeping them seen on the
		// played (white) stretch; none at 0, where the line begins anyway.
		if of > 0 {
			d := h + 2
			for _, ch := range s.v.Chapters {
				if ch.At <= 0 || ch.At >= of {
					continue
				}
				cx := r.X + r.W*float32(ch.At)/float32(of)
				p.Fill(ui.Rect{X: cx - d/2 - 1, Y: y + h/2 - d/2 - 1, W: d + 2, H: d + 2}, ui.RGBA(0, 0, 0, 0.35), d/2+1)
				p.Fill(ui.Rect{X: cx - d/2, Y: y + h/2 - d/2, W: d, H: d}, white, d/2)
			}
		}
		if hot {
			const k = 13
			p.Fill(ui.Rect{X: r.X + r.W*f - k/2, Y: y + h/2 - k/2, W: k, H: k}, white, k/2)
		}
	})
	if hot && of > 0 && w > 0 {
		bar.Children(func() {
			t := time.Duration(float64(of) * float64(pointer))
			text := clock(t)
			if ch, ok := s.v.ChapterAt(t); ok {
				text += " · " + ch.Title
			}
			var fr *media.Frames
			if frames {
				fr = s.v.Thumbs
			}
			seekTip(c, a.img, fr, w, pointer, t, text)
		})
	}
}

// toggleChip is a switch of the bar with its name, as Douyin's 连播 and 清屏.
func toggleChip(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(6).Gap(6).Radius(8).AlignItems(ui.Center).FocusRing(false).Label(tl(label)).Role(ui.RoleSwitch).Checked(on)
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.1))
	}
	return b.Children(func() {
		track := onOff(on, vid.accent, ui.RGBA(255, 255, 255, 0.3))
		ui.Box(c).Width(26).Height(15).Draw(func(p *ui.Painter, r ui.Rect) {
			// Laid out as two boxes, the track's and the knob's edges each
			// round to a device pixel of their own: at 2x with 界面大小 110%
			// the knob sat half a pixel low (#1192). The knob goes in from
			// the track's rounded edges by whole pixels instead.
			s := p.Scale()
			px := func(v float32) float32 { return float32(math.Round(float64(v*s))) / s }
			x0, y0, x1, y1 := px(r.X), px(r.Y), px(r.X+r.W), px(r.Y+r.H)
			p.Fill(ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, track, (y1-y0)/2)
			inset := px(2)
			d := y1 - y0 - 2*inset
			p.Fill(ui.Rect{X: onOff(on, x1-inset-d, x0+inset), Y: y0 + inset, W: d, H: d}, white, d/2)
		})
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(onOff(on, white, ui.RGBA(255, 255, 255, 0.75)))
	})
}

// choice is an item of a bar's menu, marked while chosen.
func choice(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c.Key(label)).Role(ui.RoleMenuItemRadio).Checked(on).Label(tl(label)).Height(30).PaddingX(10).Radius(7).
		AlignItems(ui.Center).Justify(ui.Center).FocusRing(false)
	if b.Hovered() || b.FocusVisible() {
		b.Background(vid.press)
	}
	return b.Children(func() {
		// One line, cut short where the menu is too narrow: a wrapped label
		// would spill over the items under it.
		ui.Text(c, tl(label)).FontSize(13).FontWeight(onOff(on, 700, 500)).TextColor(onOff(on, vid.accent, vid.text)).
			SingleLine().Shrink(1).MinWidth(0)
	})
}

// qualityMenu chooses the definition: Douyin's pick (智能), or one the
// video or live room comes in.
func (a *app) qualityMenu(c *ui.Context, s *slot) {
	live := s.v.Live != nil
	cur := a.quality
	if live {
		cur = a.liveQuality
	}
	if cur == "" {
		cur = "智能"
	}
	shown := "智能"
	if live {
		if st := preferredLiveStream(s.v.Live, cur); st != nil {
			shown = st.Name
		}
	} else if q := videoQuality(s.v, cur); q.Name != "" {
		shown = q.Name
	}
	b := chip(c.Key("quality"), shown, shown != "智能")
	b.Label(tl("清晰度：" + shown))
	a.pickerMenu(c, "quality-menu", b, &a.qualityOpen, 96, func() {
		names := []string{"智能"}
		for _, q := range s.v.Qualities {
			names = append(names, q.Name)
		}
		for _, n := range names {
			if choice(c, n, n == shown).Clicked() {
				a.qualityOpen = false
				if n != cur {
					if live {
						a.setLiveQuality(n)
					} else {
						a.setQuality(n)
					}
					a.toast = "清晰度：" + n
				}
			}
		}
	})
}

// speedMenu chooses the speed: 3x down to 0.75x.
func (a *app) speedMenu(c *ui.Context) {
	label := "倍速"
	if a.playSpeed() != 1 {
		label = strconv.FormatFloat(a.playSpeed(), 'f', -1, 64) + "x"
	}
	b := chip(c.Key("speed"), label, a.playSpeed() != 1)
	b.Label(tl("倍速：" + label))
	a.pickerMenu(c, "speed-menu", b, &a.speedOpen, 84, func() {
		for _, sp := range speeds {
			name := strconv.FormatFloat(sp, 'f', -1, 64) + "x"
			if choice(c, name, sp == a.playSpeed()).Clicked() {
				a.speedOpen = false
				a.setSpeed(a.mode, sp)
			}
		}
	})
}

func (a *app) speakerButton(c *ui.Context) ui.Element {
	// Silent is muted, a slider dragged to zero, 全局静音 (#981) or a video
	// muted for itself (#980): any way the speaker offers sound, and a click
	// brings it back.
	silent := a.muted || a.volume == 0 || a.globalMute || a.shownVideoMuted()
	b := iconButton(c.Key("volume"), onOff(silent, iconMuted, iconVolume), 17, white, onOff(silent, "取消静音", "静音")).
		HandleInput(a.volumeWheel(a.nudgeVolume))
	if b.Clicked() {
		if silent {
			a.unmuteShownVideo()
			if a.globalMute {
				a.setGlobalMute(false)
			}
			if a.volume == 0 {
				a.volume = 0.5
			}
			a.setVolume(a.volume, false)
		} else {
			a.setVolume(a.volume, true)
		}
	}
	return b
}

// volumeButton is the speaker, whose slider opens as the pointer comes onto
// it; a click mutes or unmutes.
func (a *app) volumeButton(c *ui.Context) {
	b := a.speakerButton(c)
	a.volumeMenu(c, "volume-menu", b, &a.volumeOpen, a.nudgeVolume, func() {
		if v, ok := a.volumeControl(c, "volume", "音量大小", a.loudness(), &a.bar().held); ok {
			a.unmuteShownVideo() // #980
			a.setVolume(v, false)
		}
	})
}

// volumeControl is a volume menu's reading, its slider up to maxVolume and,
// away from 100%, a button back to it (#922). loud is the sound playing, 0
// while muted. It returns the volume the user set, to set unmuted, and
// whether they set one.
func (a *app) volumeControl(c *ui.Context, key, label string, loud float64, held *bool) (float64, bool) {
	pct := int(math.Round(loud * 100))
	ui.Text(c, tl(fmt.Sprint(pct))).FontSize(12).TextColor(onOff(pct > 100, vid.accent, vid.text)).AlignSelf(ui.Center).Margin(4, 0)
	v := loud
	set := volumeSlider(c.Key(key+"-slider"), &v, a.maxVolume(), 0.01, label, held)
	if pct != 100 {
		reset := ui.ButtonBase(c.Key(key+"-reset")).AlignSelf(ui.Center).PaddingX(4).Height(20).Radius(6).Margin(4, 0, 0, 0).FocusRing(false).Label(tl("重置为 100%"))
		if reset.Hovered() {
			reset.Background(ui.RGBA(255, 255, 255, 0.12))
		}
		reset.Children(func() { ui.Text(c, "100%").FontSize(11).TextColor(vid.text) })
		if reset.Clicked() {
			return 1, true
		}
	}
	return v, set
}

func volumeSlider(c *ui.Context, value *float64, maxVolume, step float64, label string, held *bool) bool {
	const knob, track = 14, 4
	sl := ui.SliderBase(c, value, 0, maxVolume).Vertical().Size(knob+12, 110).PaddingY(knob / 2).Step(step).
		AlignSelf(ui.Center).FocusRing(false).Label(tl(label))
	_, *held = sl.PressedButton()
	v := *value
	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		top, foot := r.Y+knob/2, r.Y+r.H-knob/2
		x := r.X + (r.W-track)/2
		y := foot - (foot-top)*float32(v/maxVolume)
		p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, ui.RGBA(255, 255, 255, 0.2), track/2)
		p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, vid.accent, track/2)
		if maxVolume > 1 { // where 100% is, on a slider that goes past it
			p.Fill(ui.Rect{X: x - 4, Y: foot - (foot-top)*float32(1/maxVolume) - 0.5, W: track + 8, H: 1}, ui.RGBA(255, 255, 255, 0.6), 0)
		}
		p.Fill(ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}, white, knob/2)
	})
	return sl.Changed()
}

// rail is the column down the right of the video, as Douyin's: the author,
// the likes, the comments, the saves, sharing, listening, and more. A like
// or a save shows at once and goes to Douyin through the app's page, a
// moment on (some seconds the first time); the star is dimmed till then, the
// heart not (#282). On a short stage the column shrinks to fit. It fades
// with the controls and reports whether the column is hovered.
func (a *app) rail(c *ui.Context, p *page, s *slot, height, alpha float32, active bool) bool {
	if alpha <= 0.01 && !active {
		return false
	}
	icon, gap := float32(34), float32(14)
	switch {
	case height < 410:
		icon, gap = 19, 2
	case height < 470:
		icon, gap = 22, 3
	case height < 618:
		icon, gap = 28, 8
	}
	if isLocalVideo(s.v) {
		return a.localRail(c, s, icon, gap, alpha, active)
	}
	var col ui.Element
	if height < 400 {
		col = ui.Scroll(c.Key("rail")).Right(8).PaddingX(6).MaxHeightPercent(98)
	} else {
		col = ui.Column(c.Key("rail")).Right(14)
	}
	col.Absolute().Bottom(2).Gap(gap).AlignItems(ui.Center).Opacity(alpha)
	if !active {
		col.PassThrough()
	}
	col.Children(func() {
		avatarSize := icon + 16
		canFollow := s.v.AuthorID != "" && s.v.AuthorID != a.me.ID
		author := ui.Box(c.Key("author-wrap")).Size(avatarSize, avatarSize+onOff(canFollow, float32(10), float32(0))).Margin(0, 0, 2, 0)
		author.Children(func() {
			// The avatar opens TA的作品 beside the video (#29); the name
			// opens the author's page.
			works := s.v.Live == nil && a.tabShows(sheetTabAuthor, s.v)
			ab := ui.ButtonBase(c.Key("avatar")).Absolute().Top(0).Left(0).FocusRing(false).Label(tl(onOff(works, "TA的作品", "作者主页"))).
				Radius(999).Border(2, white)
			ab.Children(func() { a.avatar(c, vid, s.v.Avatar, s.v.Author, avatarSize) })
			a.keyBadge(c, ab, actAuthor)
			if ab.Clicked() {
				switch {
				case !works:
					a.openAuthorHandle(p, s.v.Author, s.v.AuthorID, s.v.AuthorHandle)
				default:
					a.toggleVideoSheet(s, sheetTabAuthor)
				}
			}
			if !canFollow {
				return
			}
			// Followed, the badge goes once its confirmation has shown, as
			// Douyin's: a press on the avatar never unfollows (#282). The
			// author's page and TA的作品 still do.
			busy := a.followBusy[s.v.AuthorID]
			followed := a.followStatus(s.v.AuthorID, s.v.AuthorFollow) > 0
			const badge = float32(22)
			left := (avatarSize - badge) / 2
			badgeBG, badgeBorder := ui.RGBA(34, 38, 48, 0.94), ui.RGBA(255, 255, 255, 0.75)
			if followed && !busy {
				if a.followConfirmation.slot == s {
					ui.Box(c.Key("follow-confirmed")).Absolute().Left(left).Bottom(0).Size(badge, badge).Radius(badge/2).
						Center().PassThrough().Role(ui.RoleStatus).Label(tl("关注成功")).Background(badgeBG).Border(1.5, badgeBorder).Children(func() {
						ui.Icon(c, iconCheck).Size(12, 12).TextColor(white)
					})
				}
				return
			}
			fb := ui.ButtonBase(c.Key("follow:"+s.v.AuthorID)).Absolute().
				Left(left).Bottom(0).Size(badge, badge).Radius(badge/2).Center().FocusRing(false).Label(tl("关注作者")).
				Background(vid.accent).Border(1.5, white)
			fb.Children(func() { ui.Icon(c, iconPlus).Size(12, 12).TextColor(white) })
			a.keyBadge(c, fb, actFollow)
			if busy {
				fb.Opacity(0.55)
			} else if fb.Clicked() {
				a.toggleFollow(s.v.AuthorID, s.v.AuthorUID, s.v.Author, s.v.AuthorFollow)
			}
		})
		action := func(key string, ic *ui.SVG, label, text string, color ui.Color) ui.Element {
			return railAction(c, key, ic, icon, label, text, color)
		}
		shares := count(s.v.Shares)
		if s.v.Live == nil { // a room has no counts, nor comments the client reads
			like := action("like", iconHeartFill, onOff(s.v.Liked, "取消点赞", "点赞"), count(s.v.Likes), onOff(s.v.Liked, vid.accent, white))
			a.keyBadge(c, like, actLike)
			if like.Clicked() {
				a.like(s)
			}
			comments := action("comments", iconComment, "评论", count(s.v.Comments), white)
			a.keyBadge(c, comments, actComments)
			if comments.Clicked() {
				a.toggleVideoSheet(s, sheetTabComments)
			}
			collect := action("collects", iconStar, onOff(s.v.Saved, "取消收藏", "收藏"), count(s.v.Collects), onOff(s.v.Saved, starColor, white))
			a.keyBadge(c, collect, actCollect)
			if s.saving {
				collect.Opacity(0.55)
			} else if collect.Clicked() {
				if m := a.collectFolders; m != nil {
					m.open, m.hoverUsed = false, true
				}
				a.collect(s)
			}
			if !a.isTikTok() && a.c != nil && s.v.ID != "" {
				a.collectFolderPicker(c, collect, s, active)
			}
		} else {
			shares = "分享"
		}
		if a.isTikTok() {
			if action("share", iconShare, "分享：复制链接", shares, white).Clicked() {
				a.copyLink(s.v)
			}
		} else {
			share := action("share", iconShare, "分享", shares, onOff(a.shareOpen, vid.accent, white))
			if share.Clicked() {
				a.shareOpen, a.shareQuery = !a.shareOpen, ""
				if a.shareOpen {
					a.openShare(s.v)
				}
			}
			a.sharePanel(c, share, s)
		}
		color := white
		if a.listen {
			color = vid.accent
		}
		listenLabel := onOff(a.isTikTok(), "听音频", "听抖音")
		if action("listen", iconHeadphones, listenLabel, listenLabel, color).Clicked() {
			a.listen = !a.listen
		}
		more := action("more", iconMore, "更多", "", white)
		if more.Clicked() {
			a.moreOpen = !a.moreOpen
		}
		a.moreMenu(c, more, s)
	})
	return col.Hovered()
}

// railAction is a button of the rail: its icon in a circle, and its count
// under it, which a press on takes too, as Douyin's.
func railAction(c *ui.Context, key string, ic *ui.SVG, icon float32, label, text string, color ui.Color) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Column().Gap(2).AlignItems(ui.Center).Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	bg = b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond})
	return b.Children(func() {
		ui.Box(c).Size(icon+16, icon+16).Center().Radius(999).Background(bg).Children(func() { pressedIcon(c, b, ic, icon) })
		if text != "" {
			ui.Text(c, tl(text)).FontSize(14).FontWeight(600).TextColor(ui.RGBA(255, 255, 255, 0.9)).TextShadow(0, 1, 3, ui.RGBA(0, 0, 0, 0.45)).SingleLine()
		}
	})
}

// sharePanel opens beside the rail's 分享, as Douyin's: a search, the
// friends Douyin's panel offers, each with a button that sends them the video in a
// direct message (through the app's page, some seconds on), and below, copying
// its link, saving it, and opening it on the web.
func (a *app) sharePanel(c *ui.Context, anchor ui.Element, s *slot) {
	ui.PopoverBase(c.Key("share-panel"), anchor, &a.shareOpen, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorStart, ui.AnchorEnd).Margin(0, 10, 0, 0).Width(340).Height(440).Padding(12, 0, 0, 0).
			Radius(14).Background(ui.Hex("#252632")).Border(0.5, ui.RGBA(255, 255, 255, 0.12)).Shadow(0, 10, 30, -6, ui.RGBA(0, 0, 0, 0.5)).
			Role(ui.RoleDialog).Label(tl("分享")).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.96}, Exit: &ui.Motion{Scale: 0.98}})
		panel.Children(func() {
			ui.Row(c).Height(38).Margin(0, 12, 8, 12).PaddingX(12).Gap(8).Radius(10).AlignItems(ui.Center).Background(vid.hover).Children(func() {
				ui.Icon(c, iconSearch).Size(15, 15).TextColor(vid.faint)
				ui.TextInputBase(c.Key("share-search"), &a.shareQuery).Bind(&a.shareBox).Grow(1).Placeholder(tl("搜索")).PlaceholderColor(vid.faint).TextColor(vid.text).FontSize(13.5).Label(tl("搜索朋友"))
			})
			ui.Text(c, tl("分享给朋友")).FontSize(12).TextColor(vid.faint).Margin(4, 16, 6, 16)
			ui.Scroll(c.Key("share-list")).Grow(1).Children(func() {
				shown := 0
				for _, u := range a.shareFriends {
					if !nameMatches(a.shareQuery, u.Name, u.Nickname) {
						continue
					}
					shown++
					state := a.shared[shareKey(s.v, u)]
					ui.Row(c.Key("to:" + u.ID)).Height(56).PaddingX(16).Gap(12).AlignItems(ui.Center).Children(func() {
						a.avatar(c, vid, u.Avatar, u.Name, 40)
						ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							ui.Text(c, tl(u.Name)).FontSize(14).TextColor(vid.text).SingleLine().Shrink(1).MinWidth(0)
							if u.Group {
								ui.Text(c, tl("群聊")).FontSize(11).TextColor(vid.faint).Padding(1, 5).Radius(4).Background(vid.hover)
							}
						})
						label := map[string]string{"": "分享", "sending": "发送中…", "done": "已分享", "unconfirmed": "待确认"}[state]
						b := ui.ButtonBase(c.Key("send")).Height(32).Width(72).Radius(8).Center().FocusRing(false).Label(tl("分享给" + u.Name))
						bg := vid.accent
						switch {
						case state != "":
							bg = vid.press
						case b.Hovered():
							bg = ui.Hex("#ff4d6d")
						}
						b.Background(bg).Children(func() {
							ui.Text(c, tl(label)).FontSize(13).FontWeight(600).TextColor(white)
						})
						if state != "" {
							b.Disabled(true)
						} else if b.Clicked() {
							a.shareTo(s.v, u)
						}
					})
				}
				if shown == 0 {
					text := "没有搜索到朋友"
					switch {
					case len(a.shareFriends) > 0:
					case a.shareLoading:
						text = "载入中…"
					case a.shareMsg != "":
						text = a.shareMsg
					default:
						text = "抖音的分享列表里还没有人"
					}
					ui.Text(c, tl(text)).FontSize(12.5).TextColor(vid.faint).Margin(16, 16)
				}
			})
			ui.Row(c).Padding(10, 12, 12, 12).Gap(8).AlignItems(ui.Center).BorderWidth(0.5, 0, 0, 0).BorderColor(vid.hairline).Children(func() {
				link := ui.ButtonBase(c.Key("copy")).Grow(1).Height(38).Radius(10).Gap(6).Center().FocusRing(false).Label(tl("复制链接"))
				link.Background(onOff(link.Hovered(), vid.press, vid.hover)).Children(func() {
					ui.Icon(c, iconLink).Size(15, 15).TextColor(vid.text)
					ui.Text(c, tl("复制链接")).FontSize(13.5).TextColor(vid.text)
				})
				if link.Clicked() {
					a.shareOpen = false
					a.copyLink(s.v)
				}
				square := func(key string, ic *ui.SVG, label string) ui.Element {
					b := ui.ButtonBase(c.Key(key)).Size(38, 38).Radius(10).Center().FocusRing(false).Label(tl(label))
					return b.Background(onOff(b.Hovered(), vid.press, vid.hover)).Children(func() {
						ui.Icon(c, ic).Size(16, 16).TextColor(vid.text)
					})
				}
				if b := square("download", iconDownload, onOff(s.v.IsAlbum(), "保存全部图片", "下载")); !canSave(s) {
					b.Disabled(true).Opacity(0.4)
				} else if b.Clicked() {
					a.shareOpen = false
					a.save(s)
				}
				if square("web", iconGlobe, "在浏览器中打开").Clicked() {
					a.shareOpen = false
					if err := mygo.Shell.OpenExternal(videoURL(s.v)); err != nil {
						a.toast = "打不开浏览器：" + err.Error()
					}
				}
			})
		})
	})
}

// canSave reports whether s can be saved to Downloads now: a video once
// opened, a 图文 post at once, never a live room or while a save is on its way.
func canSave(s *slot) bool {
	return s.v.Live == nil && (s.vp != nil || s.v.IsAlbum()) && s.saved != "保存中…"
}

// moreMenu drops from the rail's 更多: saving the video to Downloads,
// copying its link, and opening it on the web.
func (a *app) moreMenu(c *ui.Context, anchor ui.Element, s *slot) {
	ui.PopoverBase(c.Key("more-menu"), anchor, &a.moreOpen, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorStart, ui.AnchorEnd).Margin(0, 8, 0, 0).Padding(5).Gap(1).Width(200).
			Radius(12).Background(ui.Hex("#2b2b2e")).Border(0.5, ui.RGBA(255, 255, 255, 0.14)).Shadow(0, 8, 24, -4, ui.RGBA(0, 0, 0, 0.35)).
			Role(ui.RoleMenu).FocusGroup(ui.Vertical).Label(tl("更多")).
			Transition(ui.ElementTransition{Animation: &ui.Snappy, Enter: &ui.Motion{Scale: 0.96}, Exit: &ui.Motion{Scale: 0.98}})
		if a.mode == modeDouyin && s.v.ID != "" && s.v.Live == nil {
			state := a.videoFeedback[s.v.ID]
			pending := state != nil && state.pending
			if a.canRecommend(s) {
				recommended := a.videoRecommended(s)
				b := menuItem(c, onOff(recommended, iconCheck, iconSpark), onOff(recommended, "取消推荐", "推荐给朋友"))
				if pending {
					b.Disabled(true).Opacity(0.4)
				} else if b.Clicked() {
					a.sendVideoFeedback(s, feedbackRecommend)
				}
			}
			if a.canMarkNotInterested(s) {
				b := menuItem(c, iconClose, "不感兴趣")
				if pending {
					b.Disabled(true).Opacity(0.4)
				} else if b.Clicked() {
					a.sendVideoFeedback(s, feedbackNotInterested)
				}
			}
			if s.v.AuthorID != "" && menuItem(c, iconEyeOff, "屏蔽该作者").Clicked() {
				a.dyBlockAuthor(s.v)
			}
		}
		label, ic := onOff(s.v.IsAlbum(), "保存全部图片到「下载」", "下载到「下载」文件夹"), iconDownload
		if s.v.Live != nil { // a stream has no file to keep
			label = ""
		}
		switch {
		case s.saved == "保存中…":
			label = "保存中…"
		case strings.HasPrefix(s.saved, "已存到"):
			label, ic = "已下载", iconCheck
		}
		if label != "" {
			if b := menuItem(c, ic, label); !canSave(s) {
				b.Disabled(true).Opacity(0.4)
			} else if b.Clicked() {
				a.moreOpen = false
				a.save(s)
			}
		}
		if len(s.photos()) > 1 {
			if b := menuItem(c, iconDownload, "保存当前图片"); !canSave(s) {
				b.Disabled(true).Opacity(0.4)
			} else if b.Clicked() {
				a.moreOpen = false
				a.saveShownPhoto(s)
			}
		}
		if ph, _ := s.photoAt(); ph.IsLive() {
			if b := menuItem(c, iconLivePhoto, "保存实况视频"); !canSave(s) {
				b.Disabled(true).Opacity(0.4)
			} else if b.Clicked() {
				a.moreOpen = false
				a.saveLiveClip(s)
			}
		}
		if cover := dyPlayerCover(s.v); cover != "" && menuItem(c, iconImage, "下载封面").Clicked() {
			a.moreOpen = false
			a.downloadDyCover(s.v, cover)
		}
		if menuItem(c, iconLink, "复制链接").Clicked() {
			a.moreOpen = false
			a.copyLink(s.v)
		}
		if menuItem(c, iconGlobe, "在浏览器中打开").Clicked() {
			a.moreOpen = false
			if err := mygo.Shell.OpenExternal(videoURL(s.v)); err != nil {
				a.toast = "打不开浏览器：" + err.Error()
			}
		}
	})
}

// menuItem is an item of a dropdown: an icon and its label, MySpotify's.
func menuItem(c *ui.Context, ic *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c.Key(label)).Role(ui.RoleMenuItem).Label(tl(label)).Height(32).PaddingX(9).Gap(9).Radius(7).
		AlignItems(ui.Center).Justify(ui.Start).FocusRing(false)
	if b.Hovered() || b.FocusVisible() {
		b.Background(vid.press)
	}
	return b.Children(func() {
		ui.Icon(c, ic).Size(15, 15).TextColor(vid.muted)
		ui.Text(c, tl(label)).FontSize(13).TextColor(vid.text)
	})
}

func liveRoomURL(webRID string) string { return "https://live.douyin.com/" + webRID }

// videoURL is a video's page on the web, a 图文 post's /note/.
func videoURL(v dy.Video) string {
	if v.Live != nil {
		return liveRoomURL(v.Live.WebRID)
	}
	return v.PageURL()
}

// lengthLabel is what a card says of v's length: 图文 · 9 for a post of
// pictures, which has none, 实况 · 9 where one of them is 实况.
func lengthLabel(v dy.Video) string {
	if !v.IsAlbum() {
		return clock(v.Duration)
	}
	kind := onOff(v.HasLivePhoto(), "实况", "图文")
	if n := len(v.Album.Photos); n > 1 {
		return fmt.Sprintf("%s · %d", kind, n)
	}
	return kind
}

// albumBadge marks a 图文 post's cover at its top left, as liveBadge a live room's.
func albumBadge(c *ui.Context, v dy.Video) {
	ui.Row(c).Absolute().Top(8).Left(8).Height(20).PaddingX(8).Radius(5).AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
		ui.Text(c, tl(lengthLabel(v))).FontSize(11).FontWeight(700).TextColor(white)
	})
}

func (a *app) videoURL(v dy.Video) string {
	if a.isTikTok() {
		if v.Live != nil {
			if v.Live.WebRID != "" {
				return "https://www.tiktok.com/@" + v.Live.WebRID + "/live"
			}
			return "https://www.tiktok.com/live"
		}
		return "https://www.tiktok.com/@/video/" + v.ID
	}
	return videoURL(v)
}

// copyLink puts v's link on the clipboard, as Douyin's share does with no app
// to share to.
func (a *app) copyLink(v dy.Video) {
	if err := copyText(a.videoURL(v)); err != nil {
		a.toast = "复制失败：" + err.Error()
		return
	}
	if v.Live != nil {
		a.toast = "已复制直播间链接"
		return
	}
	a.toast = "已复制视频链接"
}

// copyText writes text to the clipboard; a test puts its own.
var copyText = func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) }

// sideW is how wide a player's side panel is in a window winW wide, 抖音's
// 评论 and 相关推荐 as B 站's: room for its covers to read at a glance, as
// bilibili.com's.
func sideW(winW float32) float32 {
	switch {
	case winW >= 1500:
		return 420
	case winW > 0 && winW < 1200:
		return 340
	}
	return 380
}

// commentsMinW and commentsMaxW bound how wide 抖音's comments are beside
// the video as their edge is dragged (#226): their tabs on one line, and
// the video still the most of the page.
const commentsMinW, commentsMaxW = 300, 720

// commentsSideW is how wide 抖音's comments are beside the video in a
// window winW wide, room being what the video, the gap and they share: as
// their edge was dragged, short of taking the video's theaterVideoW, else
// sideW's, which follows the window.
func (a *app) commentsSideW(winW, room float32) float32 {
	if a.commentsW <= 0 {
		return sideW(winW)
	}
	return max(commentsMinW, min(a.commentsW, commentsMaxW, room-16-theaterVideoW))
}

// commentsResizer is the strip along the left edge of 抖音's comments
// beside the video, panelW wide, that the pointer drags to size them
// (#226), their width kept in a.commentsW; a double click puts back
// sideW's. It reports whether it is pressed, as the panel then follows the
// pointer rather than slides.
func (a *app) commentsResizer(c *ui.Context, panelW float32) bool {
	return sideResizer(c, "comments-resizer", "评论区宽度分隔条", &a.commentsW, &a.commentsDrag, panelW, false)
}

// sideDrag is a press on a sideResizer: the panel's width as it began and
// how far the pointer moved since, so that the edge stays under the pointer,
// and comes back to it after it ran past commentsMinW or commentsMaxW.
type sideDrag struct {
	on            bool
	startW, moved float32
}

// sideResizer is the strip along the left edge of a panel beside the video,
// or its right edge for a panel left of it (#982), panelW wide, that the
// pointer drags to size it, its width kept in *w between commentsMinW and
// commentsMaxW, measured from where the press began (d); a double click sets
// *w to 0, the default's. It reports whether it is pressed.
func sideResizer(c *ui.Context, key, label string, w *float32, d *sideDrag, panelW float32, right bool) bool {
	strip := ui.Box(c.Key(key)).Absolute().Top(0).Bottom(0).Width(8).ZIndex(10).
		Cursor(ui.CursorResizeEW).Label(tl(label))
	grow := float32(-1) // dragged left, a panel at the right widens
	if right {
		strip.Right(0)
		grow = 1
	} else {
		strip.Left(0)
	}
	if strip.DoubleClicked() {
		*w = 0
	}
	dx, _, ok := strip.Dragged()
	if !ok {
		if d.on && *w > panelW { // let go past the room the video leaves: keep what shows
			*w = panelW
		}
		d.on = false
		return strip.Pressed()
	}
	if !d.on {
		*d = sideDrag{on: true, startW: panelW}
	}
	if dx != 0 {
		d.moved += dx
		*w = min(max(d.startW+grow*d.moved, commentsMinW), commentsMaxW)
	}
	return strip.Pressed()
}

var videoSheetMotion = ui.ElementTransition{
	Duration: 180 * time.Millisecond,
	Ease:     smoothstep,
	Position: true,
	Enter:    &ui.Motion{X: 16, XPercent: 100},
	Exit:     &ui.Motion{X: 16, XPercent: 100},
}

// commentsBelowMotion brings the comments up from under the video, as
// videoSheetMotion brings them in from its right (#207).
var commentsBelowMotion = ui.ElementTransition{
	Duration: 180 * time.Millisecond,
	Ease:     smoothstep,
	Position: true,
	Enter:    &ui.Motion{Y: 16, YPercent: 100},
	Exit:     &ui.Motion{Y: 16, YPercent: 100},
}

// commentPanel is the panel beside the video, or under it (#207): its tabs,
// and under them the tab on screen, which dissolves into the one pressed next
// rather than cuts. panelW is its width beside the video, and the width its
// lists lay out in. Beside the video, its left edge sizes it
// (commentsResizer): it reports whether that edge is being dragged.
func (a *app) commentPanel(c *ui.Context, sh *sheet, panelW float32) (resizing bool) {
	if sh.tab == sheetTabSubtitles && !a.subPanel.sidebar {
		a.showSheetTab(sh, sheetTabComments)
	}
	panel := a.panelWidth(ui.Column(c.Key("comments")).Radius(12).Clip().Background(pal.raised), panelW)
	panel.Children(func() {
		a.sheetTabsRow(c, sh, panelW)
		dissolve := ui.Animation{Duration: 150 * time.Millisecond, Ease: smoothstep, NonMotion: true}
		body := ui.Column(c.Key("sheet-body")).Grow(1).MinHeight(0)
		vis := body.AnimateTo("vis", onOff[float32](sh.fading, 0, 1), dissolve)
		if sh.fading && vis <= 0.02 { // faded out: the tab asked for fades in
			sh.fading = false
			vis = body.AnimateTo("vis", 1, dissolve)
		}
		if vis < 1 {
			body.Opacity(vis)
		}
		body.Children(func() {
			switch t := sh.shown(); t {
			case sheetTabComments:
				a.commentList(c, sh)
			case sheetTabAuthor:
				a.worksTab(c, sh, panelW)
			case sheetTabSubtitles:
				a.subtitlePanel(c, "dy-subs")
			default:
				if t == sheetTabMix {
					a.mixHead(c, sh)
				}
				ui.Column(c).Grow(1).MinHeight(0).Children(func() {
					listFoot(c)
					a.sheetVideoList(c, sh, t, panelW)
				})
			}
		})
		if !a.commentsBelow {
			resizing = a.commentsResizer(c, panelW)
		}
	})
	if a.mode == modeDouyin && (!a.theater || a.commentsBelow) && !resizing {
		panel.Transition(onOff(a.commentsBelow, commentsBelowMotion, videoSheetMotion))
	}
	return resizing
}

// smoothstep eases a motion in and out.
func smoothstep(x float32) float32 { return x * x * (3 - 2*x) }

// sheetTabGap is how far apart the panel's tabs are, sheetTabMinGap the
// least they close to in a narrow panel, and sheetTabLeast the least of 评论
// left before the other labels end in … too (#1033).
const sheetTabGap, sheetTabMinGap, sheetTabLeast = 24, 8, 40

// sheetTabsShown are the tabs atop sh in the order they show: those its
// video has, less the left column's in three columns (#982).
func (a *app) sheetTabsShown(sh *sheet) []sheetTab {
	var tabs []sheetTab
	for _, t := range sheetTabOrder {
		if a.tabShows(t, sh.v) && !(a.threeColOn && (t == sheetTabMix || t == sheetTabRelated)) {
			tabs = append(tabs, t)
		}
	}
	return tabs
}

// sheetTabsRow is the tabs atop a panel panelW wide and its close button.
// The tab asked for is marked at once, under a bar that slides to it from
// the one before. Short of room, the gaps between the tabs close up, then
// 评论 drops its count and then ends in …, and only then do the other labels;
// the buttons at the right keep their size (#1033).
func (a *app) sheetTabsRow(c *ui.Context, sh *sheet, panelW float32) {
	const padL, padR, padB, barW, fontSize = 14, 8, 6, 14, 13.5
	showFind := a.mode == modeDouyin && sh.tab == sheetTabComments
	showClose := !a.threeColOn // three columns keep the comments: F or the avatar again goes back to them
	tabs := a.sheetTabsShown(sh)
	panelTabKeys(a, c, tabs, sh.tab, func(t sheetTab) { a.pickSheetTab(sh, t) })
	counted := sh.total > 0
	label := func(t sheetTab) string {
		if t == sheetTabComments && counted {
			return sheetTabs[t].label + " " + count(sh.total)
		}
		return sheetTabs[t].label
	}
	measure := func(t sheetTab) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: tl(label(t)), Size: fontSize, Weight: onOff(sh.tab == t, 700, 500)})
		return w
	}
	labelsW := func() (w float32) {
		for _, t := range tabs {
			w += measure(t)
		}
		return w
	}
	// The tabs' room: the row less its padding and the buttons at the right,
	// each iconButton's icon and 16 around it, 6 before it.
	room := panelW - padL - padR - onOff[float32](showFind, 6+15+16, 0) - onOff[float32](showClose, 6+16+16, 0)
	gaps, labels := float32(max(len(tabs)-1, 1)), labelsW()
	if counted && labels+gaps*sheetTabMinGap > room {
		counted = false
		labels = labelsW()
	}
	gap := min(sheetTabGap, max(sheetTabMinGap, (room-labels-1)/gaps)) // 1 for the measures' rounding
	over := labels + gaps*gap - room
	commentsGive := over > 0 && measure(sheetTabComments)-over >= sheetTabLeast

	row := ui.Row(c.Key("sheet-tabs")).Padding(10, padR, padB, padL).Gap(6).AlignItems(ui.Center)
	row.Children(func() {
		barX := float32(-1)
		ui.Row(c.Key("sheet-tab-list")).Grow(1).MinWidth(0).Clip().Gap(gap).AlignItems(ui.Center).Children(func() {
			for _, t := range tabs {
				text := label(t)
				on := sh.tab == t
				b := ui.ButtonBase(c.Key(t)).Column().Gap(4).AlignItems(ui.Stretch).FocusRing(false).Label(tl(text)).Cursor(ui.CursorPointer)
				if over > 0 && (t == sheetTabComments || !commentsGive) {
					b.Shrink(1).MinWidth(0) // its text ends in …
				} else {
					b.Shrink(0)
				}
				b.Children(func() {
					color := pal.muted
					switch {
					case on:
						color = pal.strong
					case b.Hovered():
						color = pal.text
					}
					ui.Text(c, tl(text)).FontSize(fontSize).FontWeight(onOff(on, 700, 500)).TextColor(color).SingleLine().Ellipsis("…").MinWidth(0)
					ui.Box(c).Width(barW).Height(2) // where the bar runs under it
				})
				if on {
					if bb, rb := b.Bounds(), row.Bounds(); bb.W > 0 && rb.W > 0 {
						barX = bb.X - rb.X + (bb.W-barW)/2
					} else {
						c.AnimationFrame() // laid out this frame: the bar shows in the next
					}
				}
				if b.Clicked() && !on {
					a.pickSheetTab(sh, t)
				}
			}
		})
		if showFind {
			find := iconButton(c.Key("find"), iconSearch, 15, pal.muted, "评论区查找")
			if find.Shrink(0); find.Clicked() {
				sh.openCommentFind(c)
			}
		}
		if showClose {
			x := iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭评论")
			if x.Shrink(0); x.Clicked() {
				a.sheet = nil
			}
		}
		if barX < 0 {
			return
		}
		x := row.AnimateTo("bar", barX, ui.Animation{Duration: 260 * time.Millisecond, Ease: smoothstep})
		ui.Box(c.Key("bar")).Absolute().Bottom(padB).Left(x).Width(barW).Height(2).Radius(1).Background(pal.accent)
	})
}

// commentList is the comments tab: 大家都在搜, the comments a page at a time,
// and the composer, which no other tab has.
func (a *app) commentList(c *ui.Context, sh *sheet) {
	a.loadCommentSearchPrompt(sh)
	if a.isTikTok() {
		a.ttCommentAutoTranslateBar(c, sh)
	}
	if sh.findBar == nil && sh.searchPrompt.Word != "" {
		a.searchPromptBar(c, sh.searchPrompt)
	}
	sh.rows = sh.rows[:0]
	for i, cm := range sh.items {
		sh.rows = append(sh.rows, commentRow{kind: rowComment, ci: i})
		if cm.Replies > 0 {
			if th := sh.threads[cm.ID]; th != nil && th.open {
				n := len(th.items)
				if !a.isTikTok() {
					n = th.visibleReplies()
				}
				for j := range n {
					sh.rows = append(sh.rows, commentRow{kind: rowReply, ci: i, ri: j})
				}
			}
			sh.rows = append(sh.rows, commentRow{kind: rowReplyActions, ci: i})
		}
	}
	sh.rows = append(sh.rows, commentRow{kind: rowFooter})
	if f := sh.findBar; f != nil {
		a.commentFindBar(c, sh, f)
	} else {
		a.locateNoticeComment(c, sh)
	}
	sh.list.KeepOffset = true
	sh.list.NearEnd = 2
	sh.list.EndReached = func(_ int) {
		if sh.findBar == nil && len(sh.items) > 0 && sh.msg == "" {
			a.moreComments(sh)
		}
	}
	if sh.list.Key == nil {
		sh.list.Key = func(i int) any {
			r := sh.rows[i]
			switch r.kind {
			case rowComment:
				if id := sh.items[r.ci].ID; id != "" {
					return "c:" + id
				}
				return r.ci
			case rowReply:
				cm := sh.items[r.ci]
				th := sh.threads[cm.ID]
				if id := th.items[r.ri].ID; id != "" {
					return "r:" + id
				}
				return fmt.Sprintf("r:%d:%d", r.ci, r.ri)
			case rowReplyActions:
				if id := sh.items[r.ci].ID; id != "" {
					return "a:" + id
				}
				return fmt.Sprintf("a:%d", r.ci)
			default:
				return "foot"
			}
		}
	}
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		listFoot(c)
		a.scrollables.addList(&sh.list)
		ui.List(c.Key("comment-list"), &sh.list, len(sh.rows), func(i int) {
			r := sh.rows[i]
			switch r.kind {
			case rowComment:
				cm := sh.items[r.ci]
				padBottom := float32(14)
				if cm.Replies > 0 {
					padBottom = 4
				}
				ui.Row(c).Background(sh.commentRowColor(i, cm.ID)).Padding(14, cmPadX, padBottom, cmPadX).Gap(cmGap).AlignItems(ui.Start).Children(func() {
					a.commentAvatar(c, cm, cmAvatar)
					ui.Column(c).Gap(6).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						a.commentText(c, sh, cm, cmText, false, cm.ID)
					})
				})
			case rowReply:
				cm := sh.items[r.ci]
				th := sh.threads[cm.ID]
				rep := th.items[r.ri]
				ui.Row(c).Background(sh.commentRowColor(i, rep.ID)).Padding(8, cmPadX, 0, cmReplyIndent).Gap(10).AlignItems(ui.Start).Children(func() {
					a.commentAvatar(c, rep, cmReplyAvatar)
					ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						a.commentText(c, sh, rep, cmReplyText, true, cm.ID)
					})
				})
			case rowReplyActions:
				cm := sh.items[r.ci]
				ui.Column(c).Padding(4, cmPadX, 12, cmReplyIndent).Gap(2).Children(func() {
					a.replyThreadActions(c, sh, cm)
				})
			case rowFooter:
				foot := ui.Row(c.Key("comment-foot")).Padding(12, 16, 12+listFade, 16).Justify(ui.Center).Children(func() {
					switch {
					case sh.fetching:
						ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
					case sh.msg != "":
						ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tl(sh.msg)).FontSize(12).TextColor(pal.faint)
							if !sh.done && !sh.verifying {
								if ui.Button(c.Key("retry"), tl("重试")).Clicked() {
									a.moreComments(sh)
								}
							}
						})
					case !sh.done:
						if ui.Button(c.Key("more"), tl("更多评论")).Clicked() {
							a.moreComments(sh)
						}
					case len(sh.items) == 0:
						ui.Text(c, tl("还没有评论")).FontSize(12).TextColor(pal.faint)
					}
				})
				// A notice's comment being found and shown pages the list itself (locateNoticeComment).
				sh.auto.load(c, foot, len(sh.items), sh.findBar == nil && sh.focus == nil && !sh.fetching && !sh.verifying && !sh.done && sh.msg == "", func() { a.moreComments(sh) })
			}
		}).Grow(1)
		if a.isTikTok() {
			a.ttFlushCommentQueue()
		}
	})
	a.commentComposer(c, sh)
}

// The one scale every comment list draws in, 抖音's, 红果's and B 站's: a
// comment, the replies under it, and the small print about them.
const (
	cmAvatar      = 36
	cmReplyAvatar = 24
	cmText        = 15
	cmReplyText   = 14
	cmSmall       = 12   // when and where from, 回复, like counts
	cmLink        = 12.5 // 展开, 共 N 条回复, 加载更多
	cmLineHeight  = 1.55
	cmPadX        = 16
	cmGap         = 12 // from the avatar to the text
	cmReplyIndent = cmPadX + cmAvatar + cmGap
)

func (a *app) commentAvatar(c *ui.Context, cm dy.Comment, size float32) {
	if cm.AuthorID == "" {
		a.avatar(c, pal, cm.Avatar, cm.Author, size)
		return
	}
	b := ui.ButtonBase(c.Key("avatar:"+cm.ID)).Size(size, size).Radius(size / 2).Clip().FocusRing(false).
		Cursor(ui.CursorPointer).Label(tl("查看 " + cm.Author + " 主页"))
	b.Children(func() {
		a.avatar(c, pal, cm.Avatar, cm.Author, size)
	})
	if b.Clicked() {
		a.openAuthorHandle(a.cur(), cm.Author, cm.AuthorID, cm.AuthorHandle)
	}
}

// commentText is a comment's author (and whom a reply answers), its text,
// and when and where from, in its text size, beside its reply and like buttons.
func (a *app) commentText(c *ui.Context, sh *sheet, cm dy.Comment, size float32, reply bool, rootID string) {
	nameSize := size - 2
	authorMarks := sh.findMarks(cm.ID, findAuthor, cm.Author)
	// name is the author's, or starts with it, where the find marks it.
	nameText := func(name string, marks []findMark, ink ui.Color) ui.Element {
		if len(marks) == 0 {
			return ui.Text(c, tl(name)).FontSize(nameSize).TextColor(ink).SingleLine()
		}
		return ui.RichText(c, markSpans(name, 0, marks, plainSpans)...).FontSize(nameSize).TextColor(ink).Label(tl(name)).SingleLine()
	}
	nameBtn := func(key, name, id, handle string, marks []findMark) {
		if id == "" {
			nameText(name, marks, pal.muted).Shrink(1).MinWidth(0)
			return
		}
		b := ui.ButtonBase(c.Key(key)).Radius(4).FocusRing(false).Cursor(ui.CursorPointer).Shrink(1).MinWidth(0).Label(tl(name))
		b.Children(func() {
			nameText(name, marks, onOff(b.Hovered(), pal.strong, pal.muted))
		})
		if b.Clicked() {
			a.openAuthorHandle(a.cur(), name, id, handle)
		}
	}
	// byAuthor reports whether a commenter posted the video. An empty ID or
	// handle never matches, so a comment missing them is never marked (#364).
	byAuthor := func(id, handle string) bool {
		return id != "" && id == sh.v.AuthorID || handle != "" && handle == sh.v.AuthorHandle
	}
	if cm.AuthorID == "" && cm.ReplyToID == "" {
		who := cm.Author
		if cm.ReplyTo != "" {
			who += " ▸ " + cm.ReplyTo
		}
		nameText(who, authorMarks, pal.muted)
	} else {
		ui.Row(c.Key("who")).Gap(4).AlignItems(ui.Center).Children(func() {
			nameBtn("author:"+cm.ID, cm.Author, cm.AuthorID, cm.AuthorHandle, authorMarks)
			if byAuthor(cm.AuthorID, cm.AuthorHandle) {
				biliTag(c, "作者", white, pal.accent)
			}
			if cm.ReplyTo != "" {
				ui.Text(c, "▸").FontSize(nameSize).TextColor(pal.faint)
				nameBtn("replyto:"+cm.ID, cm.ReplyTo, cm.ReplyToID, "", nil)
				if byAuthor(cm.ReplyToID, "") {
					biliTag(c, "作者", white, pal.accent)
				}
			}
		})
	}
	a.ttEnsureAutoComment(sh, cm)
	tr := sh.trans[cm.ID]
	bilingualComment := a.isTikTok() && a.ttAutoTranslate
	body := cm
	if !bilingualComment && tr != nil && tr.show && tr.text != "" {
		body.Text, body.Links = tr.text, nil
	}
	a.commentBody(c, sh, body, size)
	if bilingualComment && tr != nil && tr.show && tr.text != "" {
		a.ttCommentTranslationBlock(c, cm.ID, cm.Text, tr.text, size)
	}
	meta := ago(cm.Time, time.Now())
	if cm.Place != "" {
		meta += " · " + cm.Place
	}
	ui.Row(c.Key("meta")).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(meta)).FontSize(cmSmall).TextColor(pal.faint).Grow(1).SingleLine()
		if a.isTikTok() && ytCommentNeedsTranslation(cm.Text, a.ytCommentTarget()) {
			label := a.ttCommentTranslateLabel(tr)
			tb := ui.ButtonBase(c.Key("translate:" + cm.ID)).PaddingX(6).Height(26).Radius(6).Center().FocusRing(false).Label(tl(label))
			tb.Children(func() {
				ui.Text(c, tl(label)).FontSize(cmSmall).TextColor(onOff(tb.Hovered(), pal.text, pal.faint))
			})
			if tb.Clicked() {
				a.toggleCommentTranslation(sh, cm)
			}
		}
		if rootID != "" {
			rb := ui.ButtonBase(c.Key("reply:" + cm.ID)).PaddingX(6).Height(26).Radius(6).Center().FocusRing(false).Label(tl("回复"))
			rb.Children(func() {
				ui.Text(c, tl("回复")).FontSize(cmSmall).TextColor(onOff(rb.Hovered(), pal.text, pal.faint))
			})
			if rb.Clicked() {
				replyID := ""
				if reply {
					replyID = cm.ID
				}
				a.setReplyTarget(sh, rootID, replyID, cm.Author)
			}
		}
		if rootID != "" && !a.isTikTok() && sh.v.ID != "" && sh.v.Live == nil {
			shb := ui.ButtonBase(c.Key("share:" + cm.ID)).Row().Gap(3).PaddingX(6).Height(26).Radius(6).AlignItems(ui.Center).FocusRing(false).
				Label(tl("分享" + cm.Author + "的评论"))
			color := onOff(shb.Hovered(), pal.text, pal.faint)
			shb.Children(func() {
				ui.Icon(c, iconShare).Size(13, 13).TextColor(color)
				ui.Text(c, tl("分享")).FontSize(cmSmall).TextColor(color)
			})
			if shb.Clicked() {
				a.openCommentShare(sh.v, cm)
			}
		}
		b := ui.ButtonBase(c.Key("like:" + cm.ID)).Row().Gap(4).PaddingX(6).Height(26).Radius(6).AlignItems(ui.Center).FocusRing(false).
			Label(tl(onOff(cm.Liked, "取消赞评论", "赞评论")))
		color := onOff(cm.Liked, pal.accent, onOff(b.Hovered(), pal.text, pal.faint))
		b.Children(func() {
			ui.Icon(c, onOff(cm.Liked, iconHeartFill, iconHeart)).Size(14, 14).TextColor(color)
			ui.Text(c, tl(count(cm.Likes))).FontSize(cmSmall).TextColor(color)
		})
		if sh.liking[cm.ID] {
			b.Opacity(0.5)
		} else if b.Clicked() {
			a.toggleCommentLike(sh, cm.ID, reply)
		}
	})
}

// emojiName finds what may name an emoji in a comment, as [捂脸].
var emojiName = regexp.MustCompile(`\[[^\[\]]{1,8}\]`)

// emojiPics are the pictures of a text's emoji, by the rune of their object.
type emojiPics map[int]*ui.Bitmap

func (e emojiPics) draw(p *ui.Painter, at int, r ui.Rect) { p.Image(e[at], r, ui.Contain) }

type emojiKey struct {
	text   string
	size   float32
	weight int
}

type emojiRef struct {
	runePos int
	url     string
}

type emojiCached struct {
	spans []ui.Span
	refs  []emojiRef
}

// emojiSpans are text in size and weight, the emoji it names objects in it,
// as Douyin draws them, whose pictures pics draws (Element.DrawObjects). A
// name not among a.emoji stays text; a.emoji loads once first asked for.
func (a *app) emojiSpans(text string, size float32, weight int) ([]ui.Span, emojiPics) {
	a.ensureEmojis()
	key := emojiKey{text: text, size: size, weight: weight}
	entry, ok := a.emojiCache[key]
	if !ok {
		var spans []ui.Span
		var refs []emojiRef
		if len(a.emoji) > 0 && strings.ContainsRune(text, '[') {
			runes, last := 0, 0
			for _, m := range emojiName.FindAllStringIndex(text, -1) {
				u := a.emoji[text[m[0]:m[1]]]
				if u == "" {
					continue
				}
				before := text[last:m[0]]
				spans = append(spans, ui.Span{Text: before, Size: size, Weight: weight},
					ui.Span{Text: "\uFFFC", ObjectWidth: size * 1.3, ObjectHeight: size * 1.1, ObjectDescent: size * 0.2})
				runes += utf8.RuneCountInString(before)
				refs = append(refs, emojiRef{runePos: runes, url: u})
				runes++
				last = m[1]
			}
			spans = append(spans, ui.Span{Text: text[last:], Size: size, Weight: weight})
		} else {
			spans = []ui.Span{{Text: text, Size: size, Weight: weight}}
		}
		entry = emojiCached{spans: spans, refs: refs}
		if a.emojiCache == nil || len(a.emojiCache) >= 512 {
			a.emojiCache = map[emojiKey]emojiCached{}
		}
		a.emojiCache[key] = entry
	}
	if len(entry.refs) == 0 {
		return entry.spans, nil
	}
	pics := make(emojiPics, len(entry.refs))
	for _, ref := range entry.refs {
		pics[ref.runePos] = a.img.getSized(ref.url, emojiEdge)
	}
	return entry.spans, pics
}

// emojiRuns makes the spans of a text a piece at a time, as emojiSpans
// does, offset counting the runes of the pieces so far: it keeps each
// piece's emoji pictures in pics at their rune in the whole.
func (a *app) emojiRuns(size float32, pics emojiPics, offset *int) func(string) []ui.Span {
	return func(text string) []ui.Span {
		spans, images := a.emojiSpans(text, size, 0)
		for pos, bmp := range images {
			pics[*offset+pos] = bmp
		}
		for _, span := range spans {
			*offset += utf8.RuneCountInString(span.Text)
		}
		return spans
	}
}

// commentBody is a comment's text, with the emoji it names drawn in it, as
// Douyin's, and the find's occurrences marked, then its pictures.
func (a *app) commentBody(c *ui.Context, sh *sheet, cm dy.Comment, size float32) {
	marks := sh.findMarks(cm.ID, findText, cm.Text)
	switch {
	case len(cm.Links) != 0:
		a.commentRichText(c, sh, cm, size)
	case cm.Text == "":
	case len(marks) != 0:
		pics, offset := emojiPics{}, 0
		spans := markSpans(cm.Text, 0, marks, a.emojiRuns(size, pics, &offset))
		ui.RichText(c, spans...).FontSize(size).LineHeight(cmLineHeight).TextColor(pal.text).Label(tl(cm.Text)).DrawObjects(pics.draw).Selectable()
	default:
		spans, pics := a.emojiSpans(cm.Text, size, 0)
		if len(pics) == 0 {
			ui.Text(c, tl(cm.Text)).FontSize(size).LineHeight(cmLineHeight).TextColor(pal.text).Selectable()
		} else {
			ui.RichText(c, spans...).FontSize(size).LineHeight(cmLineHeight).TextColor(pal.text).Label(tl(cm.Text)).DrawObjects(pics.draw).Selectable()
		}
	}
	for i, pic := range cm.Pics {
		const edge = 120
		bmp, player := a.img.getMotion(pic.Thumb, pic.Thumb, commentPicEdge) // a GIF or an animated WebP plays (#230)
		w, h := float32(edge), float32(edge)
		if bmp != nil {
			bw, bh := bmp.Size()
			s := edge / float32(max(bw, bh))
			w, h = float32(bw)*s, float32(bh)*s
		}
		b := ui.ButtonBase(c.Key(fmt.Sprint("pic", i))).Size(w, h).Radius(8).Clip().Background(pal.hover).Margin(2, 0, 0, 0).FocusRing(false).Label(tl("查看评论图片"))
		a.commentPicThumbMenu(b, cm, i)
		b.Children(func() {
			switch {
			case player != nil:
				ui.Video(c, player).Size(w, h)
			case bmp != nil:
				ui.Image(c, bmp).Size(w, h)
			}
		})
		if b.Clicked() {
			a.openCommentPicViewer(a.img, cm.Pics, i, commentPicSaveBase(cm.ID, i))
		}
	}
}

// replyThreadActions offers another batch or the short remainder of a thread.
func (a *app) replyThreadActions(c *ui.Context, sh *sheet, cm dy.Comment) {
	th := sh.threads[cm.ID]
	open := th != nil && th.open
	if open && th.msg != "" {
		ui.Text(c, tl(th.msg)).FontSize(cmLink).TextColor(pal.faint)
	}
	link := func(key, label string) bool {
		b := ui.ButtonBase(c.Key(key)).Padding(4, 6).Margin(0, 0, 0, -6).Radius(6).FocusRing(false).Label(tl(label))
		b.Children(func() {
			ui.Text(c, tl(label)).FontSize(cmLink).FontWeight(600).TextColor(onOff(b.Hovered(), pal.text, pal.muted))
		})
		return b.Clicked()
	}
	row := ui.Row(c.Key("reply-actions")).Gap(16).AlignItems(ui.Center).Children(func() {
		switch {
		case !open:
			if link("open", fmt.Sprintf("展开 %d 条回复", cm.Replies)) {
				a.toggleReplies(cm)
			}
			return
		case th.fetching || th.verifying:
			ui.Text(c, tl("载入中…")).FontSize(cmLink).TextColor(pal.faint)
			return
		case th.msg != "":
			if link("retry", "重试") {
				a.moreReplies(th)
			}
		case a.isTikTok():
			if !th.done && len(th.items) < cm.Replies && link("more", "展开更多") {
				a.moreReplies(th)
			}
		default:
			if label, target := th.nextReplyBatch(cm.Replies); label != "" && link("more", label) {
				th.limit = target
				if target > len(th.items) {
					a.moreReplies(th)
				}
			}
		}
		if link("close", "收起") {
			a.toggleReplies(cm)
		}
	})
	// TikTok's 展开更多 pages an open thread as its end shows; 抖音's
	// 继续展开 reveals five at a time, as Douyin's does, at a press.
	if open && a.isTikTok() {
		th.auto.load(c, row, len(th.items), !th.fetching && !th.verifying && !th.done && th.msg == "" && len(th.items) < cm.Replies, func() { a.moreReplies(th) })
	}
}

// searchPromptBar is the word Douyin suggests searching atop the comments,
// 大家都在搜's; a press searches it.
func (a *app) searchPromptBar(c *ui.Context, p dy.SearchPrompt) {
	hint := strings.TrimRight(p.Hint, "：: ")
	if hint == "" {
		hint = "大家都在搜"
	}
	ui.Row(c).Padding(0, 8, 4, 8).Children(func() {
		b := ui.ButtonBase(c.Key("search-prompt")).Row().Grow(1).MinWidth(0).Padding(6, 8).Gap(6).Radius(8).
			AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(hint + "：" + p.Word))
		if b.Hovered() {
			b.Background(pal.hover)
		}
		b.Children(func() {
			ui.Icon(c, iconSearch).Size(13, 13).Shrink(0).TextColor(pal.faint)
			ui.Text(c, tl(hint+"：")).FontSize(13).TextColor(pal.faint).SingleLine().Shrink(0)
			ui.Text(c, tl(p.Word)).FontSize(13).TextColor(commentLinkInk()).MaxLines(1).Shrink(1).MinWidth(0)
		})
		if b.Clicked() {
			a.search(p.Word)
		}
	})
}

// mixHead tops 合集: the series' name, collect toggle, how far it has come,
// how many episodes remain unwatched, and, opened near a late episode, the way
// to its first.
func (a *app) mixHead(c *ui.Context, sh *sheet) {
	m, f := sh.v.Mix, sh.feed(sheetTabMix)
	a.syncMixWatchedFromHub(sh.v)
	vs, _, _, _ := f.videos()
	st := a.mixStatusFor(m.ID, m.Updated, 0, 0, 0, vs)
	ui.Column(c).Padding(12, 16, 6, 18).Gap(4).Children(func() {
		title := onOff(m.Name != "", "合集 · "+m.Name, "合集")
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(title)).FontSize(15).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1).MinWidth(0)
			a.mixCollectButton(c, "mix-collect", m.ID, func() { a.toggleMixCollectFromVideo(sh.v) })
			if !a.isTikTok() && a.c != nil && m.ID != "" && ui.Link(c.Key("mix-download"), tl("缓存全部"), "").FontSize(13).TextColor(commentLinkInk()).Shrink(0).Clicked() {
				pager := a.c.MixVideos(m.ID)
				if m.IsSeries {
					pager = a.c.SeriesVideos(m.ID)
				}
				a.startDownloadBatch(title, pager)
			}
		})
		if m.Updated <= 0 && f.startCursor <= 0 && st.Total <= 0 {
			return
		}
		showUnwatched := !a.isTikTok() && st.Total > 0
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if m.Updated > 0 {
				ui.Text(c, tl(fmt.Sprintf("更新至第 %d 集", m.Updated))).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(1).MinWidth(0)
			}
			if showUnwatched && f.startCursor <= 0 {
				if m.Updated > 0 {
					ui.Text(c, "·").FontSize(12).TextColor(pal.faint).SingleLine().Shrink(0)
				}
				if st.Unwatched > 0 {
					ui.Text(c, tl(fmt.Sprintf("还有 %d 集未看", st.Unwatched))).FontSize(12).FontWeight(500).TextColor(pal.accent).SingleLine().Shrink(0)
				} else {
					ui.Text(c, tl("已全部看完")).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(0)
				}
			}
			ui.Box(c).Grow(1)
			if f.startCursor > 0 && ui.Link(c.Key("earlier"), tl("查看更早剧集（从第 1 集）"), "").FontSize(12).TextColor(commentLinkInk()).Shrink(0).Clicked() {
				a.earlierEpisodes(sh)
			}
		})
		if showUnwatched && f.startCursor > 0 {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if st.Unwatched > 0 {
					ui.Text(c, tl(fmt.Sprintf("还有 %d 集未看", st.Unwatched))).FontSize(12).FontWeight(500).TextColor(pal.accent).SingleLine().Shrink(0)
				} else {
					ui.Text(c, tl("已全部看完")).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(0)
				}
			})
		}
	})
}

// sheetVideoList is 合集 or 相关推荐 beside the comments, in rows as B 站's
// (sideRow) in a panel panelW wide, the one playing tinted; a row pressed
// plays it. 相关推荐 shows what its filter keeps (#1041), and stops loading
// on its own once 连续过滤暂停上限 videos in a row at its end are left out.
func (a *app) sheetVideoList(c *ui.Context, sh *sheet, t sheetTab, panelW float32) {
	f := sh.feed(t)
	vs, busy, done, msg := f.videos()
	loaded := len(vs)
	if t == sheetTabRelated {
		var run int
		if vs, run = a.relatedShown(sh, vs); run >= a.dyf.rules.skipCap() && !done && msg == "" {
			msg = relatedPaused
		}
	}
	// Ask for the next page as scrolling nears the end, as TA的作品 does: a
	// page only appends rows, so they keep their keys and the list its place.
	f.list.KeepOffset = true
	f.list.Key = func(i int) any {
		if i == len(vs) {
			return "foot"
		}
		return i
	}
	f.list.NearEnd = 2
	f.list.EndReached = func(last int) {
		if !busy && !done && msg == "" && loaded > 0 {
			a.moreFeed(sh, t)
		}
	}
	a.scrollables.addList(&f.list)
	ui.List(c.Key(t), &f.list, len(vs)+1, func(i int) {
		if i == len(vs) {
			ui.Column(c).Padding(0, 0, listFade, 0).Children(func() {
				a.feedFoot(c, sh, t, len(vs), loaded, busy, done, msg)
			})
			return
		}
		v := vs[i]
		lead := "@" + v.Author
		if t == sheetTabMix && v.Mix.Episode > 0 {
			lead = fmt.Sprintf("第 %d 集", v.Mix.Episode)
		}
		var b ui.Element
		if t == sheetTabMix {
			vMix := v
			if vMix.Mix.ID == "" {
				vMix.Mix.ID = sh.v.Mix.ID
			}
			if vMix.Mix.Name == "" {
				vMix.Mix.Name = sh.v.Mix.Name
			}
			watched := a.isMixEpisodeWatched(vMix)
			b = a.mixSideRow(c, fmt.Sprint(i), vMix, lead, a.img.getSized(v.Cover, thumbEdge), lengthLabel(v), panelW, v.ID == sh.v.ID, watched)
		} else {
			b = sideRow(c, fmt.Sprint(i), v.Desc, true, a.img.getSized(v.Cover, thumbEdge), lengthLabel(v), panelW, v.ID == sh.v.ID, func() {
				subLine(c, lead, v.Likes)
			})
		}
		if b.Hovered() {
			a.img.get(v.Poster) // what the stage shows until the video does
		}
		if b.Clicked() {
			if t == sheetTabMix {
				vMix := v
				if vMix.Mix.ID == "" {
					vMix.Mix.ID = sh.v.Mix.ID
				}
				if vMix.Mix.Name == "" {
					vMix.Mix.Name = sh.v.Mix.Name
				}
				a.recordMixWatched(vMix)
			}
			a.playSheetVideo(sh, t, i)
		}
	}).Padding(4, 8, 0, 8)
}

// feedFoot ends a tab's videos: loading, why they failed, the press for
// more, or what the tab says with none. Scrolling near the end loads the
// next page, and so does the end staying in view, as under a first page
// too short to scroll (autoPager); 更多 is for when that stops. n videos
// show of the loaded ones, which a filter may leave fewer (#1041): a page
// it empties still counts as one loaded, and 更多 stays.
func (a *app) feedFoot(c *ui.Context, sh *sheet, t sheetTab, n, loaded int, busy, done bool, msg string) {
	foot := ui.Row(c).Padding(12, 0).Justify(ui.Center).Children(func() {
		switch {
		case busy:
			ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
		case msg != "":
			ui.Text(c, tl(msg)).FontSize(12).TextColor(pal.faint)
		case !done && loaded > 0:
			if ui.Button(c.Key("more"), tl("更多")).Clicked() {
				a.moreFeed(sh, t)
			}
		case n == 0:
			ui.Text(c, tl(sheetTabs[t].empty)).FontSize(12).TextColor(pal.faint)
		}
	})
	sh.feed(t).auto.load(c, foot, loaded, !busy && !done && msg == "", func() { a.moreFeed(sh, t) })
}

// subLine is a side row's second line: lead (who posted it, or the
// episode) and its likes on one line. A long lead ends in an ellipsis; the
// likes always show whole.
func subLine(c *ui.Context, lead string, likes int) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(lead)).FontSize(12).TextColor(pal.faint).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		ui.Text(c, tl("♥ "+count(likes))).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(0)
	})
}

type workRowKey string

// worksTab is TA的作品: the author atop it (worksHead), then their videos'
// covers three to a row, the one playing marked, a press playing it. Older
// pages load near the bottom, and after jumpWorks newer pages load near the
// top while keeping the rows in view anchored (#567).
func (a *app) worksTab(c *ui.Context, sh *sheet, panelW float32) {
	const pad, gap = 12, 4
	a.loadAuthorProfile(sh)
	f := sh.feed(sheetTabAuthor)
	vs, busy, done, msg := f.videos()
	end := 1 + (len(vs)+2)/3
	w := float32(int((panelW - 2*pad - 2*gap) / 3))
	f.list.KeepOffset = f.order.hot()
	f.list.Key = func(row int) any {
		switch row {
		case 0:
			return "head"
		case end:
			return "foot"
		default:
			if i := 3 * (row - 1); i >= 0 && i < len(vs) && vs[i].ID != "" {
				return workRowKey(vs[i].ID)
			}
			return row
		}
	}
	f.list.NearEnd = 2
	f.list.EndReached = func(last int) {
		if !busy && !done && msg == "" && len(vs) > 0 {
			a.moreFeed(sh, sheetTabAuthor)
		}
	}
	a.locatePlaying(sh, f, vs, busy, done, msg)
	if sh.tab == sheetTabAuthor && !f.seeking && !busy && !done && msg == "" {
		f.order.prefetch(c, len(vs), func() { a.moreFeed(sh, sheetTabAuthor) })
	}
	if f.prevWaitLayout {
		f.prevWaitLayout = false
	} else if len(vs) > 0 {
		first, last := f.list.Visible()
		if last >= first {
			justJumped := f.justJumped
			f.justJumped = false
			// Newer works load while the top is in view, as older ones do at the end:
			// a batch of a row or less leaves it in view, and scrolling up there moves nothing (#992).
			if first <= 1 && f.canLoadNewer() && !f.prevBusy && f.prevMsg == "" {
				if justJumped && sh.v.ID != "" {
					f.recenterID = sh.v.ID
				}
				a.moreNewerWorks(f)
			}
		}
	}
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		listFoot(c)
		a.scrollables.addList(&f.list)
		ui.List(c.Key(sheetTabAuthor), &f.list, end+1, func(row int) {
			switch row {
			case 0:
				ui.Column(c).Children(func() {
					a.worksHead(c, sh, f.profile)
					if !a.isTikTok() {
						f.order.controls(c, pad, len(vs), done, func(hot bool) {
							a.setWorksSort(sh, hot)
						})
					}
					if f.canLoadNewer() {
						a.worksNewerBar(c, f)
					}
				})
			case end:
				ui.Column(c).Padding(0, 0, listFade, 0).Children(func() {
					a.feedFoot(c, sh, sheetTabAuthor, len(vs), len(vs), busy, done, msg)
				})
			default:
				i := 3 * (row - 1)
				ui.Row(c).Padding(0, pad, gap, pad).Gap(gap).Children(func() {
					for j := i; j < min(i+3, len(vs)); j++ {
						a.workCell(c, sh, vs[j], j, w)
					}
				})
			}
		}).Grow(1)
		a.worksPlayingPill(c, sh, f, vs)
	})
}

// worksPlayingPill floats 正在播放 over TA的作品, newest first as Douyin's
// app lists an author's videos, while the video playing is not in sight:
// scrolled away, or further down than the pages loaded. A press brings the
// grid to it (locatePlaying), loading the pages before it first; it says
// 定位中… until then, and is gone for a video found not among the works.
func (a *app) worksPlayingPill(c *ui.Context, sh *sheet, f *sheetFeed, vs []dy.Video) {
	if sh.v.ID == "" || sh.v.Live != nil || f.recenterID != "" || len(vs) == 0 || f.missing == sh.v.ID {
		return
	}
	first, last := f.list.Visible()
	if last < first {
		return // not laid out yet
	}
	if at := workIndex(vs, sh.v.ID); at >= 0 {
		if row := 1 + at/3; row >= first && row <= last {
			return
		}
	}
	label := onOff(f.seeking, "定位中…", "正在播放")
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(18).ZIndex(2).Justify(ui.Center).PassThrough().Children(func() {
		b := ui.ButtonBase(c.Key("works-playing")).Height(30).PaddingX(16).Radius(15).AlignItems(ui.Center).
			Background(white).Shadow(0, 6, 18, -6, ui.RGBA(0, 0, 0, 0.5)).
			FocusRing(false).Cursor(ui.CursorPointer).Label(tl(label))
		b.Children(func() {
			ui.Text(c, tl(label)).FontSize(13).FontWeight(600).TextColor(ui.Hex("#161823")).SingleLine()
		})
		if b.Clicked() && !f.seeking {
			f.seeking, f.seekPages = true, 0
		}
	})
}

// jumpWorks locates the video playing inside TA的作品 on Douyin in one jump
// from its publish time (PostsFrom), then fetches one contiguous batch of newer
// works above it (PostsNewer) so the grid centers the playing video with both
// newer and older works around it and can scroll/step seamlessly in either
// direction all the way to the true newest or oldest work (#294, #567). A
// work the author pinned is on no page from a time, only atop the newest, so
// missing from the jump it is looked for there, the grid starting from the
// newest again (#1187). Not found in either, the grid stays as it was, a
// page playing it keeps it, and 正在播放 no longer offers it.
func (a *app) jumpWorks(sh *sheet, f *sheetFeed) {
	id := sh.v.ID
	start := sh.v.Created.UnixMilli() + 1000 // the cursor is exclusive: the video itself comes first
	olderNext := a.feedPager(sh, sheetTabAuthor, start)
	newestNext := a.feedPager(sh, sheetTabAuthor, 0)
	if f.startCursor == 0 && len(f.headItems) == 0 {
		if cur, _, _, _ := f.videos(); len(cur) > 0 {
			f.headItems = append([]dy.Video(nil), cur...)
		}
	}
	headItems := append([]dy.Video(nil), f.headItems...)
	headCeilMs, headSpanMs := worksHeadBounds(headItems)
	f.busy = true
	go func() {
		next, newest := olderNext, false
		older, err := olderNext()
		if err == nil && workIndex(older, id) < 0 {
			next, newest = newestNext, true
			older, err = newestNext()
		}
		if err != nil || workIndex(older, id) < 0 {
			a.post(func() {
				f.busy = false
				if !f.seeking {
					return
				}
				f.seeking, f.seekPages = false, 0
				if err != nil {
					a.toast = err.Error()
				} else {
					f.missing = id
					a.toast = worksMissing
				}
			})
			return
		}
		var prev func() ([]dy.Video, bool, error)
		var newer []dy.Video
		prevMore, useHead := false, false
		if !newest { // the newest have none above them
			afterMs := sh.v.Created.UnixMilli()
			if len(older) > 0 && !older[0].Created.IsZero() {
				afterMs = older[0].Created.UnixMilli()
			}
			_, spanMs := worksHeadBounds(older)
			if spanMs <= 0 {
				spanMs = headSpanMs
			}
			ceilMs := int64(0)
			useHead = headCeilMs > 0 && afterMs <= headCeilMs
			if useHead {
				ceilMs = headCeilMs
			}
			prev = a.newerWorksPager(sh, afterMs, ceilMs, spanMs)
			if prev != nil {
				var prevErr error
				newer, prevMore, prevErr = prev()
				if prevErr != nil {
					// Keep the located older page and leave prev ready to retry on upward scroll/step.
					newer, prevMore = nil, true
				} else if !prevMore && useHead {
					newer = mergeNewerWorks(headItems, newer)
				}
			}
		}
		combined := mergeNewerWorks(newer, older)
		a.post(func() {
			f.busy = false
			if !f.seeking {
				return
			}
			f.seeking, f.seekPages = false, 0
			f.gen++
			// A page playing the old list keeps it and its own pager.
			f.page, f.items, f.next, f.done, f.msg = nil, combined, next, false, ""
			f.prev, f.prevBusy, f.prevDone, f.prevMsg = prev, false, !prevMore, ""
			f.prevUseHead = useHead && prevMore
			f.stepUp, f.stepUpPage, f.stepUpFrom = false, nil, ""
			if prevMore {
				f.startCursor = start
			} else {
				f.startCursor = 0
			}
			f.recenterID, f.located = "", true
			at := workIndex(f.items, id)
			row := 1 + max(at, 0)/3
			f.list.ScrollTo(row, ui.Center)
			f.prevWaitLayout = true
			f.justJumped = f.canLoadNewer()
		})
	}()
}

// worksNewerBar sits below worksHead while newer works remain above a jumped
// TA的作品 window: it shows loading progress, retry on error, or a manual More
// trigger symmetric with feedFoot.
func (a *app) worksNewerBar(c *ui.Context, f *sheetFeed) {
	ui.Row(c).Padding(0, 12, 8, 12).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		switch {
		case f.prevBusy:
			ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
		case f.prevMsg != "":
			ui.Text(c, tl(f.prevMsg)).FontSize(12).TextColor(pal.faint).SingleLine().Shrink(1).MinWidth(0)
			if ui.Button(c.Key("works-newer-retry"), tl("重试")).Clicked() {
				a.moreNewerWorks(f)
			}
		default:
			if ui.Button(c.Key("works-newer-more"), tl("更多")).Clicked() {
				a.moreNewerWorks(f)
			}
		}
	})
}

// workIndex is where the video id is in vs, or -1.
func workIndex(vs []dy.Video, id string) int {
	for i, v := range vs {
		if v.ID == id {
			return i
		}
	}
	return -1
}

// worksSeekPages caps how many pages 正在播放 fetches looking for the video
// playing: a page is about 18, so some 500 videos back.
const worksSeekPages = 30

// worksMissing says why 正在播放 found the video playing nowhere among the
// author's works, Douyin's list of them having none.
const worksMissing = "TA的作品里没有这个视频：可能是共创、未公开或已删除的作品"

// locatePlaying, once 正在播放 is pressed, brings TA的作品 to the video
// playing, centred. Loaded already, it scrolls to it; on Douyin it is
// otherwise reached via jumpWorks with both newer and older neighbors; on
// TikTok, whose cursor is not a time, the pages before it are fetched one
// after another until it shows up. Found near an unloaded edge, it fetches the
// adjacent page and centres again once loaded. It gives up at the end of the
// author's videos, on an error, or after worksSeekPages, and says so.
func (a *app) locatePlaying(sh *sheet, f *sheetFeed, vs []dy.Video, busy, done bool, msg string) {
	if f.recenterID != "" && !busy && !f.prevBusy {
		if at := workIndex(vs, f.recenterID); at >= 0 {
			if (at+6 < len(vs) || done) && (at >= 6 || !f.canLoadNewer()) {
				f.list.ScrollTo(1+at/3, ui.Center)
				f.prevWaitLayout = true
				f.recenterID = ""
			}
		} else {
			f.recenterID = ""
		}
	}
	if !f.seeking {
		return
	}
	if at := workIndex(vs, sh.v.ID); at >= 0 {
		row := 1 + at/3 // row 0 is the author (worksHead)
		f.list.ScrollTo(row, ui.Center)
		f.prevWaitLayout = true
		if at+6 >= len(vs) && !done && !f.order.hot() {
			f.recenterID = sh.v.ID
			a.moreFeed(sh, sheetTabAuthor)
		}
		if at < 6 && f.canLoadNewer() {
			f.recenterID = sh.v.ID
			a.moreNewerWorks(f)
		}
		f.seeking, f.seekPages, f.located = false, 0, true
		return
	}
	if busy || f.busy { // f.busy: a jump on its way, while a page plays the grid
		return
	}
	if f.order.hot() {
		a.setWorksSort(sh, false)
	}
	if !a.isTikTok() && a.c != nil && !sh.v.Created.IsZero() {
		a.jumpWorks(sh, f)
		return
	}
	if done || msg != "" || f.seekPages >= worksSeekPages {
		f.seeking, f.seekPages = false, 0
		a.toast = "TA的作品里没找到正在播放的视频"
		return
	}
	f.seekPages++
	a.moreFeed(sh, sheetTabAuthor)
}

// worksHead is the author atop TA的作品: their picture and name, a press
// away from their page, how many follow them and have liked their videos,
// and the press that follows them, where that is someone else on Douyin.
func (a *app) worksHead(c *ui.Context, sh *sheet, u *dy.User) {
	v := sh.worksOf()
	ui.Row(c).Padding(10, 12, 12, 12).Gap(10).AlignItems(ui.Center).Children(func() {
		who := ui.ButtonBase(c.Key("works-who")).Row().Gap(10).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).
			Justify(ui.Start).FocusRing(false).Cursor(ui.CursorPointer).Label(tl("查看 " + v.Author + " 的主页"))
		who.Children(func() {
			a.avatar(c, pal, v.Avatar, v.Author, 40)
			ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tl("@"+v.Author)).FontSize(14.5).FontWeight(600).TextColor(onOff(who.Hovered(), pal.accent, pal.strong)).SingleLine()
				if u != nil && u.Followers > 0 {
					stats := count(u.Followers) + " 粉丝"
					if u.Liked > 0 {
						stats += " · " + count(u.Liked) + " 获赞"
					}
					ui.Text(c, tl(stats)).FontSize(12).TextColor(pal.faint).SingleLine()
				}
			})
		})
		if who.Clicked() {
			a.openAuthorHandle(a.cur(), v.Author, v.AuthorID, v.AuthorHandle)
		}
		if a.isTikTok() || v.AuthorID == "" || v.AuthorID == a.me.ID {
			return
		}
		uid, status := v.AuthorUID, v.AuthorFollow
		if u != nil && u.ID == v.AuthorID {
			if uid == "" {
				uid = u.UID
			}
			status = max(status, u.FollowStatus)
		}
		a.followPill(c, v.AuthorID, uid, v.Author, status)
	})
}

// workCell is video i of TA的作品, w wide: its cover with its likes, 置顶
// where the author pinned it, and a mark on the one playing.
func (a *app) workCell(c *ui.Context, sh *sheet, v dy.Video, i int, w float32) {
	playing := v.ID != "" && v.ID == sh.v.ID
	b := ui.ButtonBase(c.Key(fmt.Sprint("work:", i, v.ID))).Size(w, w*4/3).Radius(6).Clip().Background(pal.press).
		FocusRing(false).Cursor(ui.CursorPointer).Label(tl(v.Desc))
	b.Children(func() {
		if bmp := a.img.getSized(v.Cover, thumbEdge); bmp != nil {
			img := ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
			if playing {
				img.Blur(workPlayingBlur) // frosted, so the one playing stands apart from the sharp covers around it (#1075)
			}
		}
		if v.Pinned {
			ui.Row(c).Absolute().Top(5).Left(5).Height(18).PaddingX(6).Radius(4).AlignItems(ui.Center).Background(ui.Hex("#f9cc66")).Children(func() {
				ui.Text(c, tl("置顶")).FontSize(10.5).FontWeight(700).TextColor(vid.bg)
			})
		}
		ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Padding(14, 6, 5, 6).Gap(3).AlignItems(ui.Center).
			Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.55), 180).Children(func() {
			ui.Icon(c, iconHeart).Size(11, 11).TextColor(white)
			ui.Text(c, tl(count(v.Likes))).FontSize(11.5).FontWeight(500).TextColor(white).SingleLine().Grow(1)
			if v.IsAlbum() {
				ui.Text(c, tl(lengthLabel(v))).FontSize(11).FontWeight(500).TextColor(white).SingleLine()
			}
		})
		switch {
		case playing:
			ui.Column(c.Key("work-playing")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Radius(6).
				Background(workPlayingShade).Border(2, pal.accent).Center().Gap(6).Children(func() {
				a.playingBars(c)
				ui.Text(c, tl("播放中")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
			})
		case b.Hovered():
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGBA(255, 255, 255, 0.08))
		}
	})
	if b.Hovered() {
		a.img.get(v.Poster) // what the stage shows until the video does
	}
	if b.Clicked() {
		a.playSheetVideo(sh, sheetTabAuthor, i)
	}
}

// The card of TA的作品 playing (#1075): its cover blurred this much and
// darkened by workPlayingShade, under the accent's ring, the bars and 播放中.
const workPlayingBlur = 6

var workPlayingShade = ui.RGBA(0, 0, 0, 0.6)

// playingBarsFPS is how often the bars of 播放中 move: smooth enough for a
// slow bounce, a fraction of the display's rate.
const playingBarsFPS = 20

// playingBars draws the three bars over 播放中, bouncing while the video
// plays and standing still while it is paused. They move by repainting alone,
// never building the view, and only while on screen.
func (a *app) playingBars(c *ui.Context) {
	moving := !a.paused && len(a.pages) > 0 && a.cur().plays()
	ui.Box(c.Key("work-playing-bars")).Size(16, 14).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		moves := moving && !p.Preferences().ReduceMotion
		const bw = 3
		gap := (r.W - 3*bw) / 2
		for i, f := range playingBarHeights(p.Now(), moves) {
			h := max(bw, r.H*f)
			p.Fill(ui.Rect{X: r.X + float32(i)*(bw+gap), Y: r.Y + r.H - h, W: bw, H: h}, white, bw/2)
		}
		if moves {
			p.AnimationFrameRate(playingBarsFPS)
		}
	})
}

// playingBarHeights is how tall each bar of playingBars stands at now, as a
// share of its box: each on its own beat while moving, so they never rise
// together, and low and even when still.
func playingBarHeights(now time.Time, moving bool) [3]float32 {
	if !moving {
		return [3]float32{0.4, 0.6, 0.4}
	}
	sec := float64(now.UnixMilli()%3_600_000) / 1000
	speed := [3]float64{7.1, 9.3, 5.7}
	phase := [3]float64{0, 2.1, 4.2}
	var h [3]float32
	for i := range h {
		h[i] = 0.3 + 0.7*float32(0.5+0.5*math.Sin(sec*speed[i]+phase[i]))
	}
	return h
}

// sideRow is a video in a player's side panel, panelW wide, as bilibili.com
// lists them: B 站's 选集 and 相关推荐 and 抖音's 相关推荐 alike. Its cover,
// where it has one, with length on it, near half the row; the title in two
// lines beside it, and sub under that; the one playing tinted.
func sideRow(c *ui.Context, key, title string, hasCover bool, cover *ui.Bitmap, length string, panelW float32, active bool, sub func()) ui.Element {
	thumbW := float32(int(min(max((panelW-36)*0.46, 132), 184)))
	btn := ui.ButtonBase(c.Key(key)).Row().FillWidth().Padding(8, 10).Gap(12).Radius(8).
		AlignItems(ui.Start).Justify(ui.Start).FocusRing(false).Label(tl(title))
	switch {
	case active:
		btn.Background(pal.accent.Alpha(0.10))
	case btn.Hovered():
		btn.Background(pal.hover)
	}
	btn.Children(func() {
		if hasCover {
			ui.Box(c).Size(thumbW, thumbW*9/16).Shrink(0).Radius(6).Clip().Background(pal.press).Children(func() {
				if cover != nil {
					ui.Image(c, cover).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
				if length != "" {
					ui.Box(c).Absolute().Right(5).Bottom(5).Padding(1, 5).Radius(4).Background(ui.RGBA(0, 0, 0, 0.72)).Children(func() {
						ui.Text(c, tl(length)).FontSize(11).FontWeight(600).TextColor(white).SingleLine()
					})
				}
			})
		}
		ui.Column(c).Gap(5).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			tc := pal.text
			switch {
			case active:
				tc = pal.accent
			case btn.Hovered():
				tc = pal.strong
			}
			ui.Text(c, tl(title)).FontSize(14).FontWeight(onOff(active, 600, 400)).LineHeight(1.4).TextColor(tc).MaxLines(2)
			sub()
		})
	})
	return btn
}

// starColor is a saved video's star, as Douyin's.
var starColor = ui.Hex("#ffb802")

// onOff is yes when on, else no.
func onOff[T any](on bool, yes, no T) T {
	if on {
		return yes
	}
	return no
}

// liveBadge marks a live room's cover, at its top left.
func liveBadge(c *ui.Context) {
	ui.Row(c).Absolute().Top(8).Left(8).Height(20).PaddingX(7).Gap(4).Radius(5).AlignItems(ui.Center).Background(pal.accent).Children(func() {
		ui.Box(c).Size(5, 5).Radius(3).Background(white)
		ui.Text(c, tl("直播中")).FontSize(11).FontWeight(700).TextColor(white)
	})
}

// chip is a small text button of the control bar, bright while on.
func chip(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(10).Radius(8).Center().FocusRing(false).Label(tl(label))
	if b.Hovered() {
		b.Background(ui.RGBA(255, 255, 255, 0.12))
	}
	color := ui.RGBA(255, 255, 255, 0.55)
	if on {
		color = white
	}
	return b.Children(func() { ui.Text(c, tl(label)).FontSize(12.5).FontWeight(600).TextColor(color) })
}

// coCreatorList shows everyone who made v, a 共创, over its author's line:
// its author first, marked 主作者, then each 共创 with their part in it.
// A press opens that one's works as the author's name does (#760, #1055).
// It reports whether the pointer is over one, which keeps the caption up.
func (a *app) coCreatorList(c *ui.Context, p *page, v dy.Video) (hovered bool) {
	maker := func(key, id, handle, name, avatar, mark, role string) {
		b := ui.ButtonBase(c.Key(key)).Row().Gap(6).AlignItems(ui.Center).Height(28).Padding(0, 10, 0, 4).Radius(14).
			FocusRing(false).Cursor(ui.CursorPointer).Label(tl("@" + name))
		b.Background(ui.RGBA(0, 0, 0, onOff[float32](b.Hovered(), 0.55, 0.38)))
		b.Children(func() {
			a.avatar(c, vid, avatar, name, 20)
			ui.Text(c, tl(name)).FontSize(12.5).FontWeight(600).TextColor(white).SingleLine()
			if mark != "" {
				ui.Box(c).Height(16).PaddingX(5).Radius(4).Center().Background(vid.accent).Children(func() {
					ui.Text(c, tl(mark)).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
				})
			}
			if role != "" {
				ui.Text(c, tl(role)).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.6)).SingleLine()
			}
		})
		hovered = hovered || b.Hovered()
		if b.Clicked() {
			a.openAuthorHandle(p, name, id, handle)
		}
	}
	ui.Row(c.Key("co-creator-list")).Wrap().Gap(6).Children(func() {
		maker("co-author", v.AuthorID, v.AuthorHandle, v.Author, v.Avatar, "主作者", v.AuthorRole)
		for _, cc := range v.CoCreators {
			maker("co:"+cc.ID, cc.ID, "", cc.Name, cc.Avatar, "", cmp.Or(cc.Role, "共创"))
		}
	})
	return hovered
}

// noticeTabs are the notification panel's tabs, 0 for 全部 (#766).
var noticeTabs = []struct {
	kind  dy.NoticeKind
	label string
}{{0, "全部"}, {dy.NoticeComment, "评论"}, {dy.NoticeLike, "点赞"}, {dy.NoticeFollow, "关注"}}

// noticeRow is a row of the notification panel: a notice, and, for a like,
// everyone who liked the same thing in it and the likes just after it (#766).
type noticeRow struct {
	dy.Notice
	likers int
}

// noticeRows are the rows of the notices of kind, 0 for all: a like folds
// into the row before it when that is a like of the same thing, counting
// each liker once, as Douyin's own app shows them.
func noticeRows(ns []dy.Notice, kind dy.NoticeKind) []noticeRow {
	var rows []noticeRow
	var seen map[string]bool // the likers of the last row
	for _, n := range ns {
		if kind != 0 && n.Kind != kind {
			continue
		}
		last := len(rows) - 1
		if n.Kind != dy.NoticeLike || last < 0 || rows[last].Kind != dy.NoticeLike ||
			rows[last].VideoID != n.VideoID || rows[last].CommentID != n.CommentID ||
			rows[last].Action != n.Action || rows[last].Text != n.Text {
			rows, seen, last = append(rows, noticeRow{Notice: n}), map[string]bool{}, last+1
		}
		if n.Kind != dy.NoticeLike {
			continue
		}
		for _, u := range append([]dy.User{n.User}, n.Others...) {
			if !seen[u.ID] {
				seen[u.ID] = true
				rows[last].likers++
			}
		}
	}
	return rows
}

// notePanel is the notifications beside the page, loaded a page at a time:
// who, what they did, and what it was about, all of them or one kind.
func (a *app) notePanel(c *ui.Context, n *notes) {
	ui.Column(c.Key("notes")).Width(360).Radius(12).Clip().Background(pal.raised).Children(func() {
		listFoot(c) // under the list, the last flow child
		ui.Row(c).Padding(10, 8, 6, 16).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("通知")).FontSize(14).FontWeight(600).TextColor(pal.text).Grow(1)
			if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭通知").Clicked() {
				a.notes = nil
			}
		})
		ui.Row(c.Key("note-tabs")).Padding(0, 16, 6, 16).Gap(14).AlignItems(ui.Center).Children(func() {
			for _, t := range noticeTabs {
				on := n.kind == t.kind
				b := ui.ButtonBase(c.Key(t.label)).Column().Gap(4).AlignItems(ui.Center).FocusRing(false).Cursor(ui.CursorPointer).
					AccessSelected(on).Label(tl("通知分类：" + t.label))
				b.Children(func() {
					ui.Text(c, tl(t.label)).FontSize(13).FontWeight(onOff(on, 700, 500)).
						TextColor(onOff(on, pal.strong, onOff(b.Hovered(), pal.text, pal.muted))).SingleLine()
					ui.Box(c).Width(14).Height(2).Radius(1).Background(onOff(on, pal.accent, ui.Color{}))
				})
				if b.Clicked() {
					n.kind = t.kind
				}
			}
		})
		rows := noticeRows(n.items, n.kind)
		ui.Scroll(c.Key(fmt.Sprint("note-list", n.kind))).Grow(1).Padding(0, 0, listFade, 0).Children(func() {
			for i, it := range rows {
				ui.Row(c.Key(fmt.Sprint(i))).Padding(10, 16).Gap(10).AlignItems(ui.Start).Children(func() {
					a.avatar(c, pal, it.User.Avatar, it.User.Name, 34)
					ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							b := ui.ButtonBase(c.Key("who")).FocusRing(false).Cursor(ui.CursorPointer).Label(tl(it.User.Name)).Shrink(1).MinWidth(0)
							b.Children(func() {
								ui.Text(c, tl(it.User.Name)).FontSize(13).FontWeight(600).TextColor(onOff(b.Hovered(), pal.strong, pal.text)).SingleLine()
							})
							if b.Clicked() {
								a.openAuthorHandle(a.cur(), it.User.Name, it.User.ID, it.User.Handle)
							}
							if it.likers > 1 {
								ui.Text(c, tl(fmt.Sprintf("等 %d 人", it.likers))).FontSize(12.5).TextColor(pal.muted).SingleLine().Shrink(0)
							}
							ui.Text(c, tl(it.Action)).FontSize(12.5).TextColor(pal.muted).SingleLine()
						})
						if it.Text != "" {
							ui.Text(c, tl(it.Text)).FontSize(13).TextColor(pal.text).MaxLines(2)
						}
						ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tl(ago(it.Time, time.Now()))).FontSize(11).TextColor(pal.faint)
							if it.VideoID == "" {
								return
							}
							comment := it.CommentID != ""
							label := onOff(comment, "查看评论", "查看视频")
							v := ui.ButtonBase(c.Key("video")).FocusRing(false).Cursor(ui.CursorPointer).Label(tl(label))
							v.Children(func() {
								ui.Text(c, tl(label)).FontSize(11).TextColor(onOff(v.Hovered(), pal.strong, pal.muted))
							})
							if v.Clicked() {
								var focus *commentFocus
								if comment {
									focus = &commentFocus{id: it.CommentID, root: onOff(it.RootCommentID != "", it.RootCommentID, it.CommentID)}
								}
								a.openVideoAt(it.VideoID, a.c.Video, focus)
							}
						})
					})
				})
			}
			foot := ui.Row(c.Key("note-foot")).Padding(12, 16).Justify(ui.Center).Children(func() {
				switch {
				case n.fetching:
					ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
				case n.msg != "":
					ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tl(n.msg)).FontSize(12).TextColor(pal.faint)
						if !n.done && ui.Button(c.Key("retry"), tl("重试")).Clicked() {
							a.moreNotes()
						}
					})
				case !n.done:
					if ui.Button(c.Key("more"), tl("更多通知")).Clicked() {
						a.moreNotes()
					}
				case len(rows) == 0:
					ui.Text(c, tl("没有通知")).FontSize(12).TextColor(pal.faint)
				}
			})
			n.auto.load(c, foot, len(n.items), !n.fetching && !n.done && n.msg == "", a.moreNotes)
		})
	})
}

// dmPanel is the inbox beside the page: the chats, each its peer and last
// message, and a chat's messages once one is clicked, the user's on the
// right. Opening a conversation syncs its read state with Douyin.
func (a *app) dmPanel(c *ui.Context, d *dms) {
	if d.account == "" && a.me.ID != "" {
		d.account = a.me.ID // the profile arrived after the inbox opened
		a.unhideNewDMs(d.account, d.chats)
	}
	if a.me.ID != "" && d.account != a.me.ID {
		a.dms = nil
		return
	}
	if id := a.readingDM(); id != "" {
		a.readDMs(id)
		if d.open >= 0 && d.open < len(d.chats) && d.chats[d.open].ID == id {
			a.syncChatRead(d.chats[d.open], false)
		}
	}
	hidden := a.hiddenDMs[d.account]
	hiddenCount := 0
	panel := ui.Column(c.Key("dms")).Width(360).FillHeight().Radius(12).Clip().Background(pal.raised)
	panel.Children(func() {
		var open *dy.Chat
		if d.open >= 0 && d.open < len(d.chats) {
			open = &d.chats[d.open]
		}
		if open != nil && !d.sending && !d.preparing {
			if panel.FileDragOver() {
				panel.Border(1.5, pal.accent)
			}
			if paths := panel.DroppedFiles(); len(paths) > 0 {
				a.prepareDMFiles(d, *open, slices.Clone(paths), nil)
			}
		}
		ui.Row(c).Padding(10, 8, 6, 8).Gap(2).AlignItems(ui.Center).Children(func() {
			title := "私信"
			if open != nil {
				if iconButton(c.Key("inbox"), iconBack, 16, pal.muted, "返回私信列表").Clicked() {
					a.closeChat(d)
					open = nil
				} else {
					title = open.Peer.Name
				}
			}
			ui.Text(c, tl(title)).FontSize(14).FontWeight(600).TextColor(pal.text).Grow(1).SingleLine().Shrink(1).MinWidth(0).Margin(0, 8)
			if iconButton(c.Key("close"), iconClose, 16, pal.muted, "关闭私信").Clicked() {
				a.dms = nil
			}
		})
		ui.Column(c).Grow(1).MinHeight(0).Children(func() { // the list, above the note at the foot
			listFoot(c)
			if open != nil {
				a.chatView(c, d, open)
			} else {
				if (d.loading || len(hidden) > 0) && !a.acctBusy && !d.sending && !d.preparing {
					a.refreshDMs(d)
					if !d.sync.busy {
						c.After(max(time.Second, time.Until(d.sync.at.Add(accountCooldown))))
					}
				}
				ui.Scroll(c.Key("chat-list")).Grow(1).Padding(0, 0, listFade, 0).Children(func() {
					for i, ch := range d.chats {
						if _, ok := hidden[ch.ID]; ok {
							hiddenCount++
							continue
						}
						b := ui.ButtonBase(c.Key(ch.ID)).Row().Padding(10, 16).Gap(10).AlignItems(ui.Center).Justify(ui.Start).FocusRing(false).Label(tl(ch.Peer.Name))
						if b.Hovered() {
							b.Background(pal.hover)
						}
						canHide := d.account != "" && ch.ID != ""
						hide := false
						if canHide {
							b.ContextMenu(func(m *ui.Menu) {
								hide = m.Item(tl("隐藏此会话")).Chosen()
							})
						}
						b.Children(func() {
							a.avatar(c, pal, ch.Peer.Avatar, ch.Peer.Name, 40)
							ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
								var m dy.Message
								if len(ch.Msgs) > 0 {
									m = ch.Msgs[len(ch.Msgs)-1]
								}
								ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Text(c, tl(ch.Peer.Name)).FontSize(13.5).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).Grow(1)
									ui.Text(c, tl(ago(m.Time, time.Now()))).FontSize(11).TextColor(pal.faint)
								})
								text := m.Text
								if m.Sender.Name != "" {
									text = m.Sender.Name + "：" + text
								}
								a.chatText(c, text, 12.5, pal.muted).SingleLine()
							})
							if canHide && b.Hovered() {
								btn := iconButton(c.Key("hide"), iconEyeOff, 15, pal.muted, "隐藏此会话").Tooltip(tl("隐藏此会话"))
								hide = hide || btn.Clicked()
							}
							if w := a.dmWatch; w != nil && w.account == d.account && w.unread[ch.ID] > 0 {
								n := w.unread[ch.ID]
								ui.Box(c).MinWidth(18).Height(18).PaddingX(5).Radius(9).Background(pal.accent).Center().Children(func() {
									ui.Text(c, tl(onOff(n > 99, "99+", fmt.Sprint(n)))).FontSize(11).FontWeight(700).TextColor(white)
								})
							}
						})
						if hide {
							a.hideDM(d.account, ch)
						} else if b.Clicked() {
							a.openChat(d, i)
						}
					}
					ui.Row(c).Padding(12, 16).Justify(ui.Center).Children(func() {
						switch {
						case d.loading:
							ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
						case d.msg != "":
							ui.Text(c, tl(d.msg)).FontSize(12).TextColor(pal.faint)
						case len(d.chats) == 0:
							ui.Text(c, tl("没有私信")).FontSize(12).TextColor(pal.faint)
						}
					})
				})
			}
		})
		if open == nil {
			if hiddenCount > 0 {
				label := fmt.Sprintf("已隐藏 %d 个会话 · 全部恢复", hiddenCount)
				btn := ui.ButtonBase(c.Key("restore-dms")).Label(tl(label)).Padding(7, 16).FocusRing(false)
				btn.Children(func() {
					ui.Text(c, tl(label)).FontSize(12).TextColor(onOff(btn.Hovered(), pal.accent, pal.muted))
				})
				if btn.Clicked() {
					a.restoreDMs(d.account)
				}
			}
		} else {
			a.dmReplyInput(c, d, open)
		}
	})
}

func (a *app) dmReplyInput(c *ui.Context, d *dms, open *dy.Chat) {
	wrap := ui.Column(c.Key("dm-compose")).Padding(8, 12, 12, 12).Gap(6)
	wrap.Children(func() {
		a.dmPending(c, d, open.ID)
		// Only an upload holds the composer: text replies go behind each other (#950).
		uploading := d.sending && len(d.outgoing) == 0
		var smile, in ui.Element
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			files := iconButton(c.Key("dm-files"), iconFolder, 17, pal.muted, "图片、视频和文件").Disabled(d.sending || d.preparing || open.ID == "")
			if files.Clicked() {
				d.emojiOpen = false
				a.prepareDMFiles(d, *open, nil, nil)
			}
			in = ui.TextInputBase(c.Key("dm-input"), &d.draft).Bind(&d.input).Grow(1).Shrink(1).MinWidth(0).
				Height(32).PaddingX(9).Radius(7).Background(pal.hover).FontSize(13).
				Placeholder(tl("回复私信…")).Label(tl("私信回复内容")).Disabled(uploading).OnPaste(func(text string) bool {
				if text != "" || d.sending || d.preparing {
					return false
				}
				data := readClipboardImage()
				if len(data) == 0 {
					return false
				}
				a.prepareDMFiles(d, *open, nil, data)
				return true
			})
			if d.caret > 0 {
				in.Focus().SetTextSelection(d.caret-1, d.caret-1)
				d.caret = 0
			}
			smile = iconButton(c.Key("dm-emoji"), iconSmile, 18, onOff(d.emojiOpen, pal.accent, pal.muted), "选择表情").Disabled(uploading || d.preparing)
			if smile.Clicked() {
				d.emojiOpen = !d.emojiOpen
				if d.emojiOpen {
					a.ensureEmojis()
				}
			}
			count := len(d.pending[open.ID])
			busy := d.sending && (count > 0 || uploading)
			caption := "发送"
			if busy {
				caption = "发送中…"
			} else if count > 0 && d.sendError != "" {
				caption = "重试"
			}
			button := ui.Button(c.Key("dm-send"), tl(caption)).Label(tl("发送私信")).
				Disabled(busy || d.preparing || count == 0 && strings.TrimSpace(d.draft) == "" || open.ShortID == 0)
			if in.Changed() {
				d.sendError = ""
			}
			if (in.Submitted() && !in.Composing()) || button.Clicked() {
				d.emojiOpen = false
				a.sendDirectMessage(d)
			}
		})
		if d.emojiOpen {
			a.dmEmojiPicker(c, d, open.ID, wrap, smile, in)
		}
		if d.sendError != "" {
			ui.Text(c, tl(d.sendError)).FontSize(11).TextColor(commentLinkColor)
		} else if d.preparing {
			ui.Spinner(c).TextColor(pal.accent)
		} else if n := len(d.pending[open.ID]); n > 0 {
			ui.Text(c, tl(fmt.Sprintf("待发送 %d 项", n))).FontSize(11).TextColor(pal.muted)
		} else {
			ui.Text(c, tl("点文件夹选文件，也可拖入文件或粘贴截图")).FontSize(11).TextColor(pal.faint)
		}
	})
}

// chatView is a chat's messages as bubbles, the user's on the right in the
// accent, the peer's on the left, Douyin's tips small in the middle, and a
// shared work as its cover, a shared comment with its work's, as Douyin's
// web page shows them; one clicked plays.
func (a *app) chatView(c *ui.Context, d *dms, ch *dy.Chat) {
	if d.scroll.Y >= d.scroll.MaxY-3 {
		d.scroll.Y = math.MaxFloat32
	}
	ui.Scroll(c.Key("chat:"+ch.ID)).TrackScroll(&d.scroll).Grow(1).Padding(8, 14, listFade, 14).Gap(10).Children(func() {
		for i, m := range ch.Msgs {
			if m.Tip {
				ui.Text(c.Key(fmt.Sprint(i)), tl(m.Text)).FontSize(11).TextColor(pal.faint).TextAlign(ui.Center).Margin(4, 16)
				continue
			}
			row := ui.Row(c.Key(fmt.Sprint(i))).Justify(ui.Start)
			bg, ink, when := pal.press, pal.text, pal.faint
			if m.Mine {
				row.Justify(ui.End)
				bg, ink, when = pal.accent, white, ui.RGBA(255, 255, 255, 0.55)
			}
			sender := m.Sender.Name != "" && (i == 0 || ch.Msgs[i-1].Sender.ID != m.Sender.ID)
			row.Children(func() {
				if sender {
					ui.Column(c).Gap(4).AlignItems(ui.Start).Children(func() {
						ui.Text(c, tl(m.Sender.Name)).FontSize(11).TextColor(pal.faint).SingleLine().MaxWidth(250).Margin(0, 4)
						a.chatMessage(c, d, m, bg, ink, when)
					})
				} else {
					a.chatMessage(c, d, m, bg, ink, when)
				}
			})
		}
		a.dmOutgoingBubbles(c, d, ch.ID)
	})
	// A poll can replace old messages or refresh signed image URLs.
	for id, im := range d.pictures {
		if p := im.m["thumb"]; p == nil || p.used < im.frame {
			delete(d.pictures, id)
		}
		im.frame++
	}
}

// chatMessage draws a message on either side of the conversation.
func (a *app) chatMessage(c *ui.Context, d *dms, m dy.Message, bg, ink, when ui.Color) {
	s := m.Share
	switch {
	case m.Sticker != nil:
		a.chatSticker(c, m.Sticker, m.Text, pal.muted)
	case m.Picture != nil:
		im := a.dmPictureImages(d, m.Picture)
		bmp := im.getSized("thumb", commentPicEdge)
		if bmp == nil {
			ui.Text(c, tl(m.Text)).FontSize(13.5).TextColor(ink).Padding(8, 12).Radius(12).Background(bg)
			return
		}
		bw, bh := bmp.Size()
		scale := float32(168) / float32(max(bw, bh))
		w, h := max(36, float32(bw)*scale), max(36, float32(bh)*scale)
		label := onOff(m.Picture.Video, "查看视频封面", "查看私信图片")
		b := ui.ButtonBase(c.Key("picture")).Size(w, h).Radius(10).Clip().FocusRing(false).Label(tl(label))
		b.Children(func() {
			ui.Image(c, bmp).Size(w, h).Fit(ui.Contain)
			if m.Picture.Video {
				ui.Text(c, tl("视频")).FontSize(11).TextColor(white).Background(ui.RGBA(0, 0, 0, .6)).Padding(2, 5).Radius(4).Absolute().Bottom(5).Right(5)
			}
		})
		if b.Clicked() {
			// Keep full-size pixels only in the viewer, outside the chat's thumbnail cache.
			viewer := newImages(im.fetch, a.post)
			viewer.m["@motion:thumb"] = &picture{bmp: bmp}
			a.openPicViewer(viewer, []dy.CommentPic{{Thumb: "thumb", Origin: "full"}}, 0)
			a.picViewer.label, a.picViewer.saveTitle, a.picViewer.saveBase = label, "保存图片", "douyin"
			a.picViewer.fullEdge = photoEdge
		}
	case s.ID == "":
		ui.Column(c).MaxWidth(250).Padding(8, 12).Radius(12).Background(bg).Gap(3).Children(func() {
			a.chatText(c, m.Text, 13.5, ink).Selectable()
			ui.Text(c, tl(ago(m.Time, time.Now()))).FontSize(10).TextColor(when)
		})
	case s.Comment != "":
		w := d.works[s.ID]
		b := ui.ButtonBase(c.Key("share")).Column().AlignItems(ui.Stretch).Width(230).Padding(10, 12).Radius(12).Background(bg).Gap(6).FocusRing(false).Label(tl(m.Text))
		b.Children(func() {
			if s.Commenter != "" {
				ui.Text(c, tl("分享 @"+s.Commenter+" 的评论")).FontSize(11.5).TextColor(when).SingleLine()
			}
			a.chatText(c, s.Comment, 13.5, ink).MaxLines(4)
			ui.Box(c).Height(1).Background(when).Margin(2, 0)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				a.shareCover(c, b, onOff(s.Cover != "", s.Cover, w.Cover), 56, 56, 18)
				ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tl(onOff(s.Album || w.IsAlbum(), "来自图文", "来自视频"))).FontSize(11).TextColor(when)
					if t := strings.TrimSpace(w.Desc); t != "" {
						a.chatText(c, t, 12.5, ink).MaxLines(2)
					}
				})
			})
		})
		if b.Clicked() {
			a.playShare(d, s)
		}
	default:
		w := d.works[s.ID]
		b := ui.ButtonBase(c.Key("share")).Size(120, 160).Radius(10).Clip().FocusRing(false).Label(tl(m.Text))
		b.Children(func() {
			a.shareCover(c, b, onOff(s.Cover != "", s.Cover, w.Cover), 120, 160, 30)
			if s.Album {
				ui.Icon(c, iconImages).Size(16, 16).TextColor(white).Absolute().Top(7).Right(7)
			}
			if w.Author != "" {
				ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Padding(18, 7, 6, 7).Gap(5).AlignItems(ui.Center).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.6), 180).Children(func() {
					a.avatar(c, pal, w.Avatar, w.Author, 16)
					ui.Text(c, tl(w.Author)).FontSize(11.5).FontWeight(500).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
				})
			}
		})
		if b.Clicked() {
			a.playShare(d, s)
		}
	}
}

func (a *app) chatText(c *ui.Context, text string, size float32, color ui.Color) ui.Element {
	if strings.Contains(text, "[") {
		spans, pics := a.emojiSpans(text, size, 0)
		if len(pics) > 0 {
			return ui.RichText(c, spans...).FontSize(size).TextColor(color).Label(tl(text)).DrawObjects(pics.draw)
		}
	}
	return ui.Text(c, tl(text)).FontSize(size).TextColor(color)
}

func (a *app) chatSticker(c *ui.Context, sticker *dy.Sticker, label string, color ui.Color) {
	const edge = 120
	for _, url := range sticker.URLs {
		bmp, player := a.img.getMotion(url, url, commentPicEdge)
		if a.img.failedAt("@motion:" + url) {
			continue
		}
		w, h := sticker.Width, sticker.Height
		if bmp != nil {
			w, h = bmp.Size()
		}
		width, height := float32(edge), float32(edge)
		if w > 0 && h > 0 {
			scale := float32(edge) / float32(max(w, h))
			width, height = float32(w)*scale, float32(h)*scale
		}
		if player != nil {
			ui.Video(c, player).Size(width, height).Label(tl(label))
		} else if bmp != nil {
			ui.Image(c, bmp).Size(width, height).Fit(ui.Contain).Label(tl(label))
		} else {
			ui.Box(c).Size(width, height).Center().Children(func() {
				ui.Text(c, tl(label)).FontSize(12).TextColor(color).MaxLines(2)
			})
		}
		return
	}
	ui.Text(c, tl(label)).FontSize(13.5).TextColor(color).Padding(8, 12)
}

// shareCover is a shared work's cover, w by h, with a play mark in the
// middle that grows a little while b, the card, is under the pointer.
func (a *app) shareCover(c *ui.Context, b ui.Element, url string, w, h, mark float32) {
	ui.Box(c).Size(w, h).Radius(8).Clip().Background(ui.RGBA(0, 0, 0, 0.35)).Children(func() {
		if bmp := a.img.getSized(url, coverEdge); bmp != nil {
			ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
		}
		pose := ui.Pose{}
		if b.Hovered() {
			pose.Scale = 1.12
		}
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() { // over the cover
			ui.Icon(c, iconPlay).Size(mark, mark).TextColor(ui.RGBA(255, 255, 255, 0.92)).AnimatePose(pose, ui.Snappy)
		})
	})
}

// countBadge is the count of what is new at the top right of the icon button
// before it, in a box around the two: nothing for 0, 99 at most.
func countBadge(c *ui.Context, n int) {
	if n <= 0 {
		return
	}
	ui.Box(c).Absolute().Top(3).Right(2).MinWidth(15).Height(15).PaddingX(4).Radius(8).
		Background(pal.accent).Center().
		HitTest(func(float32, float32, ui.Rect) bool { return false }). // the button under it takes the click
		Children(func() {
			ui.Text(c, tl(fmt.Sprint(min(n, 99)))).FontSize(9.5).FontWeight(700).TextColor(white)
		})
}

// iconButton is a borderless round button showing an icon, which a soft
// circle marks under the pointer and which gives a little as it is
// pressed: MySpotify's.
func iconButton(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string) ui.Element {
	return iconButtonWith(c, icon, size, color, label, pressedIcon)
}

// iconButtonWith is iconButton, drawing its icon with draw, so a refresh
// button can turn its icon instead of shrinking it.
func iconButtonWith(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string, draw func(*ui.Context, ui.Element, *ui.SVG, float32) ui.Element) ui.Element {
	b := ui.ButtonBase(c).Size(size+16, size+16).Center().Radius(999).Label(tl(label)).TextColor(color).FocusRing(false)
	bg := ui.Transparent
	if b.Hovered() {
		bg = ui.RGBA(128, 128, 128, 0.2)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	return b.Children(func() { draw(c, b, icon, size) })
}

// pressedIcon is icon in b, shrinking while b is pressed. The icon shrinks,
// not b, whose shrinking took its edge from a press soon after the last
// (2026-11-19: 50 ms after) and, on the rail, would shrink the count with it.
func pressedIcon(c *ui.Context, b ui.Element, icon *ui.SVG, size float32) ui.Element {
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.88
	}
	return ui.Icon(c, icon).Size(size, size).AnimatePose(pose, ui.Snappy)
}

// refreshSpinAnim turns a refresh glyph one full circle after a click.
var refreshSpinAnim = ui.Animation{Duration: 480 * time.Millisecond, Ease: ui.EaseInOut}

// refreshSpin is the accumulated turn of a refresh button. MyGo can build a
// frame more than once after a click; last filters the repeats so one click
// is one turn.
type refreshSpin struct {
	turn float32
	last time.Time
}

// spinningRefresh draws icon in b, turning it a full circle on each click.
// The angle accumulates, so a second click adds another turn instead of
// undoing the first. Every refresh button uses it, so the feedback is the
// same on 换一换, 刷新, 换一批 and the rest.
func spinningRefresh(c *ui.Context, b ui.Element, icon *ui.SVG, size float32) ui.Element {
	s := ui.Local(b, "refresh-spin", func() refreshSpin { return refreshSpin{} })
	if n := b.Clicks(); n > 0 && time.Since(s.last) > 100*time.Millisecond {
		s.turn += float32(n) * 360
		s.last = time.Now()
	}
	pose := ui.Pose{Rotate: s.turn}
	if b.Pressed() {
		pose.Scale = 0.88
	}
	return ui.Icon(c, icon).Size(size, size).AnimatePose(pose, refreshSpinAnim)
}

// refreshIconButton is iconButton for iconRefresh, whose icon turns a full
// circle when clicked.
func refreshIconButton(c *ui.Context, size float32, color ui.Color, label string) ui.Element {
	return iconButtonWith(c, iconRefresh, size, color, label, spinningRefresh)
}

// ago is when something was posted, as Douyin says it: minutes, hours or
// days ago within a week, then the day, with the year if not this one.
func ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case t.IsZero() || t.Unix() <= 0:
		return ""
	case uiEnglish.Load():
		return agoEnglish(t, now, d)
	case d < time.Hour:
		return fmt.Sprintf("%d分钟前", max(1, int(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d小时前", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d天前", int(d.Hours()/24))
	case t.Year() == now.Year():
		return fmt.Sprintf("%d月%d日", t.Month(), t.Day())
	default:
		return fmt.Sprintf("%d年%d月%d日", t.Year(), t.Month(), t.Day())
	}
}

// playerTime is a player's "at / of", at padded to of's h:mm:ss so the
// text keeps its length while it plays (#782).
func playerTime(at, of string) string {
	if strings.Count(of, ":") > strings.Count(at, ":") {
		at = "0:" + at
	}
	return at + " / " + of
}

// playerClock is a player bar's time in tabular digits: a ticking second
// never resizes it and nudges the controls after it (#782).
func playerClock(c *ui.Context, at, of string) ui.Element {
	return ui.Text(c, tl(playerTime(at, of))).FontSize(12).FontWeight(500).FontFeatures("tnum").
		TextColor(ui.RGBA(255, 255, 255, 0.85)).SingleLine()
}

// clock is a length as 07:24, or 1:02:03 past an hour.
func clock(d time.Duration) string {
	s := int(max(0, d).Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

func count(n int) string {
	if uiEnglish.Load() {
		return countEnglish(int64(n))
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/10000)
	}
	return fmt.Sprint(n)
}

// Icons on a 24-point grid in the color of the text, as MySpotify's: the
// play marks, the heart and the star filled, the rest in a 1.75-point stroke.
func strokeIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
}

func fillIcon(paths string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor">` + paths + `</svg>`))
}

const (
	heartPath   = `<path d="M19 14c1.5-1.5 3-3.2 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.8 0-3 .5-4.5 2-1.5-1.5-2.7-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4 3 5.5l7 7z"/>`
	pinHeadPath = `<path d="M9 10.76a2 2 0 0 1 -1.11 1.79l-1.78 .9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1 -1v-.76a2 2 0 0 0 -1.11 -1.79l-1.78 -.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1 -1a2 2 0 0 0 0 -4H8a2 2 0 0 0 0 4a1 1 0 0 1 1 1z"/>`
)

var (
	iconPlay           = fillIcon(`<path d="M7 4.6v14.8c0 .8.9 1.3 1.6.9l12-7.4c.6-.4.6-1.3 0-1.7l-12-7.4C7.9 3.3 7 3.8 7 4.6z"/>`)
	iconPause          = fillIcon(`<rect x="5.5" y="4" width="4.5" height="16" rx="1.4"/><rect x="14" y="4" width="4.5" height="16" rx="1.4"/>`)
	iconHeartFill      = fillIcon(heartPath)
	iconHeart          = strokeIcon(heartPath)
	iconStar           = fillIcon(`<path d="M12 2.8l2.8 5.7 6.3.9-4.6 4.4 1.1 6.3L12 17.1l-5.6 3 1.1-6.3L2.9 9.4l6.3-.9z"/>`)
	iconSearch         = strokeIcon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`)
	iconLogout         = strokeIcon(`<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>`)
	iconGridDense      = strokeIcon(`<rect x="3.5" y="3.5" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="3.5" width="4.5" height="4.5" rx="1"/><rect x="16" y="3.5" width="4.5" height="4.5" rx="1"/><rect x="3.5" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="16" y="9.75" width="4.5" height="4.5" rx="1"/><rect x="3.5" y="16" width="4.5" height="4.5" rx="1"/><rect x="9.75" y="16" width="4.5" height="4.5" rx="1"/><rect x="16" y="16" width="4.5" height="4.5" rx="1"/>`)
	iconGrid           = strokeIcon(`<rect x="3.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="3.5" width="7" height="7" rx="1.5"/><rect x="3.5" y="13.5" width="7" height="7" rx="1.5"/><rect x="13.5" y="13.5" width="7" height="7" rx="1.5"/>`)
	iconSpark          = strokeIcon(`<path d="M12 3v4"/><path d="M12 17v4"/><path d="M3 12h4"/><path d="M17 12h4"/><path d="m6 6 2.5 2.5"/><path d="m15.5 15.5 2.5 2.5"/><path d="m6 18 2.5-2.5"/><path d="m15.5 8.5 2.5-2.5"/>`)
	iconBack           = strokeIcon(`<path d="m15 18-6-6 6-6"/>`)
	iconBackToTop      = strokeIcon(`<path d="M5 5h14"/><path d="M12 19V9"/><path d="m7 14 5-5 5 5"/>`)
	iconComment        = fillIcon(`<path d="M12 3C6.5 3 2 6.8 2 11.5c0 2.6 1.4 4.9 3.6 6.5L5 21.5l4-2c.9.2 1.9.3 3 .3 5.5 0 10-3.8 10-8.5S17.5 3 12 3z"/>`)
	iconDownload       = strokeIcon(`<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M5 21h14"/>`)
	iconCheck          = strokeIcon(`<path d="M20 6 9 17l-5-5"/>`)
	iconMinus          = strokeIcon(`<path d="M5 12h14"/>`)
	iconCompass        = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="m15.5 8.5-2 5-5 2 2-5z"/>`)
	iconFollow         = strokeIcon(`<circle cx="9" cy="8" r="4"/><path d="M2 20c0-3.5 3-6 7-6 1.3 0 2.5.3 3.5.8"/><path d="m15 17 2 2 4-4"/>`)
	iconFriends        = strokeIcon(`<circle cx="9" cy="8" r="4"/><path d="M2 20c0-3.5 3-6 7-6s7 2.5 7 6"/><path d="M16 4.2a4 4 0 0 1 0 7.6"/><path d="M19 14.5c1.8.9 3 2.9 3 5.5"/>`)
	iconSettings       = strokeIcon(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/>`)
	iconUser           = strokeIcon(`<circle cx="12" cy="8" r="4"/><path d="M4 21c0-4 3.6-7 8-7s8 3 8 7"/>`)
	iconLive           = strokeIcon(`<circle cx="12" cy="12" r="2"/><path d="M8.5 8.5a5 5 0 0 0 0 7"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M5.6 5.6a9 9 0 0 0 0 12.8"/><path d="M18.4 5.6a9 9 0 0 1 0 12.8"/>`)
	iconDrama          = strokeIcon(`<rect x="4" y="3" width="16" height="18" rx="2"/><path d="m10 9 5 3-5 3z"/>`)
	iconLater          = strokeIcon(`<path d="M4 6h12"/><path d="M4 12h8"/><path d="M4 18h6"/><circle cx="17" cy="16" r="4"/><path d="M17 14.5V16l1 1"/>`)
	iconLaterOn        = strokeIcon(`<path d="M4 6h12"/><path d="M4 12h8"/><path d="M4 18h6"/><path d="m14 16 2 2 4-4"/>`)
	iconHistory        = strokeIcon(`<path d="M3 12a9 9 0 1 0 2.7-6.4"/><path d="M3 4v5h5"/><path d="M12 8v4l3 2"/>`)
	iconPip            = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/><rect x="12" y="12" width="7" height="5" rx="1"/>`)
	iconSwap           = strokeIcon(`<path d="M7 4 3 8l4 4"/><path d="M3 8h14"/><path d="m17 20 4-4-4-4"/><path d="M21 16H7"/>`)
	iconPipBack        = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m15 15-6-6"/><path d="M9 13V9h4"/>`)
	iconVolume         = strokeIcon(`<path d="M11 5 6 9H3v6h3l5 4z"/><path d="M15.5 8.5a5 5 0 0 1 0 7"/><path d="M18.5 5.5a9 9 0 0 1 0 13"/>`)
	iconMuted          = strokeIcon(`<path d="M11 5 6 9H3v6h3l5 4z"/><path d="m22 9-6 6"/><path d="m16 9 6 6"/>`)
	iconFillWindow     = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M8 10V8h2"/><path d="M16 14v2h-2"/>`)
	iconUnfill         = strokeIcon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M10 8v2H8"/><path d="M14 16v-2h2"/>`)
	iconExpand         = strokeIcon(`<path d="M4 9V4h5"/><path d="M20 9V4h-5"/><path d="M4 15v5h5"/><path d="M20 15v5h-5"/>`)
	iconShrink         = strokeIcon(`<path d="M9 4v5H4"/><path d="M15 4v5h5"/><path d="M9 20v-5H4"/><path d="M15 20v-5h5"/>`)
	iconLayers         = strokeIcon(`<path d="m12 3 9 5-9 5-9-5z"/><path d="m3 13 9 5 9-5"/>`)
	iconShare          = fillIcon(`<path d="M13.5 4.5v3.6C7.2 8.8 3.6 12.7 3 19.5c2.3-3.2 5.4-4.9 10.5-5v3.9L21 11z"/>`)
	iconHeadphones     = strokeIcon(`<path d="M3 18v-6a9 9 0 0 1 18 0v6"/><path d="M21 19a2 2 0 0 1-2 2h-1a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2h3zM3 19a2 2 0 0 0 2 2h1a2 2 0 0 0 2-2v-3a2 2 0 0 0-2-2H3z"/>`)
	iconMore           = fillIcon(`<circle cx="5" cy="12" r="2"/><circle cx="12" cy="12" r="2"/><circle cx="19" cy="12" r="2"/>`)
	iconLink           = strokeIcon(`<path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7"/><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7"/>`)
	iconGlobe          = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3a14 14 0 0 1 0 18 14 14 0 0 1 0-18z"/>`)
	iconChat           = strokeIcon(`<path d="M22 2 11 13"/><path d="M22 2 15 22l-4-9-9-4z"/>`)
	iconBell           = strokeIcon(`<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>`)
	iconClose          = strokeIcon(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	iconNext           = strokeIcon(`<path d="m9 18 6-6-6-6"/>`)
	iconZoomIn         = strokeIcon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/><path d="M11 8v6"/><path d="M8 11h6"/>`)
	iconLivePhoto      = strokeIcon(`<circle cx="12" cy="12" r="2" fill="currentColor"/><circle cx="12" cy="12" r="5.5"/><circle cx="12" cy="12" r="9.25" stroke-dasharray="1.6 2.4"/>`)
	iconZoomOut        = strokeIcon(`<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/><path d="M8 11h6"/>`)
	iconCopy           = strokeIcon(`<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>`)
	iconAt             = strokeIcon(`<circle cx="12" cy="12" r="4"/><path d="M16 8v5a3 3 0 0 0 6 0v-1a10 10 0 1 0-4 8"/>`)
	iconSmile          = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M8.5 14.5c1 1.5 2.2 2.2 3.5 2.2s2.5-.7 3.5-2.2"/><circle cx="9" cy="9.5" r=".8" fill="currentColor"/><circle cx="15" cy="9.5" r=".8" fill="currentColor"/>`)
	iconImages         = strokeIcon(`<rect x="7" y="7" width="14" height="14" rx="2"/><path d="M17 3H5a2 2 0 0 0-2 2v12"/>`)
	iconImage          = strokeIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="m21 16-5-5-6 6-2-2-5 5"/>`)
	iconPlus           = strokeIcon(`<path d="M12 5v14"/><path d="M5 12h14"/>`)
	iconChevronDown    = strokeIcon(`<path d="m6 9 6 6 6-6"/>`)
	iconFitVideo       = strokeIcon(`<path d="M3 4v16M21 4v16"/><path d="M7 12h4m-2-2 2 2-2 2"/><path d="M17 12h-4m2-2-2 2 2 2"/>`)
	iconPin            = strokeIcon(pinHeadPath + `<path d="M12 17v5"/>`)
	iconPinFilled      = fillIcon(pinHeadPath + `<rect x="11.1" y="16.5" width="1.8" height="5.5" rx="0.9"/>`)
	iconExternalWindow = strokeIcon(`<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>`)
)
