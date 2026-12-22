package app

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// palette is one appearance's colors, for the whole window: its surfaces and
// ink, and the glass of 引力场's search field, the dock, pills and cards.
type palette struct {
	dark                bool
	bgHex               string // the window's, shown as it resizes
	bg, raised, popover ui.Color
	well                ui.Color // where a cover shows once loaded
	text, muted, faint  ui.Color
	strong              ui.Color // ink marking what is chosen
	hairline            ui.Color
	hover, press        ui.Color
	accent              ui.Color
	danger              ui.Color          // error text (pal.accent doubles as it in a few mode UIs)
	veil                []ui.GradientStop // 引力场's backdrop

	searchTint, searchFocus, searchBorder, focusBorder, searchInset, searchShadow ui.Color
	dockTint, dockBorder, dockInset, dockShadow, dockActiveBg, dockHoverBg        ui.Color
	pillBg, pillHoverBg, pillBorder                                               ui.Color
	tabActiveBg, tabActiveBd, tabHoverBg                                          ui.Color
	cardBorder, cardHoverBd, cardShadow                                           ui.Color
	popoverBd, popoverHover                                                       ui.Color
}

var (
	lightPal = palette{
		bgHex:    "#f5f7fb",
		bg:       ui.Hex("#f5f7fb"),
		raised:   ui.Hex("#ffffff"),
		popover:  ui.Hex("#ffffff"),
		well:     ui.Hex("#e4e7ee"),
		text:     ui.RGBA(17, 20, 30, 0.92),
		muted:    ui.RGBA(17, 20, 30, 0.56),
		faint:    ui.RGBA(17, 20, 30, 0.38),
		strong:   ui.Hex("#11141e"),
		hairline: ui.RGBA(17, 20, 30, 0.08),
		hover:    ui.RGBA(15, 23, 42, 0.05),
		press:    ui.RGBA(15, 23, 42, 0.08),
		accent:   ui.Hex("#fe2c55"),
		danger:   ui.Hex("#d92d20"),
		// Porcelain: brightest at the center, cooling toward the edges.
		veil: []ui.GradientStop{
			{Color: ui.Hex("#ffffff"), At: 0},
			{Color: ui.Hex("#fafbfe"), At: 0.34},
			{Color: ui.Hex("#f2f4f9"), At: 0.72},
			{Color: ui.Hex("#eaedf4"), At: 1},
		},
		searchTint:   ui.Hex("#ffffff"),
		searchFocus:  ui.Hex("#ffffff"),
		searchBorder: ui.RGBA(15, 23, 42, 0.09),
		focusBorder:  ui.RGBA(15, 23, 42, 0.24),
		searchInset:  ui.RGBA(255, 255, 255, 1),
		searchShadow: ui.RGBA(15, 23, 42, 0.09),
		dockTint:     ui.RGBA(255, 255, 255, 0.92),
		dockBorder:   ui.RGBA(15, 23, 42, 0.08),
		dockInset:    ui.RGBA(255, 255, 255, 1),
		dockShadow:   ui.RGBA(15, 23, 42, 0.08),
		dockActiveBg: ui.RGBA(15, 23, 42, 0.08),
		dockHoverBg:  ui.RGBA(15, 23, 42, 0.05),
		pillBg:       ui.RGBA(255, 255, 255, 0.88),
		pillHoverBg:  ui.Hex("#ffffff"),
		pillBorder:   ui.RGBA(15, 23, 42, 0.08),
		tabActiveBg:  ui.Hex("#ffffff"),
		tabActiveBd:  ui.RGBA(15, 23, 42, 0.09),
		tabHoverBg:   ui.RGBA(15, 23, 42, 0.045),
		cardBorder:   ui.RGBA(15, 23, 42, 0.08),
		cardHoverBd:  ui.RGBA(15, 23, 42, 0.22),
		cardShadow:   ui.RGBA(15, 23, 42, 0.16),
		popoverBd:    ui.RGBA(15, 23, 42, 0.10),
		popoverHover: ui.RGBA(15, 23, 42, 0.05),
	}

	darkPal = palette{
		dark:     true,
		bgHex:    "#000000",
		bg:       ui.Hex("#000000"),
		raised:   ui.Hex("#15161c"),
		popover:  ui.Hex("#1b1c23"),
		well:     ui.Hex("#15161c"),
		text:     ui.RGBA(255, 255, 255, 0.94),
		muted:    ui.RGBA(255, 255, 255, 0.56),
		faint:    ui.RGBA(255, 255, 255, 0.34),
		strong:   white,
		hairline: ui.RGBA(255, 255, 255, 0.08),
		hover:    ui.RGBA(255, 255, 255, 0.06),
		press:    ui.RGBA(255, 255, 255, 0.1),
		accent:   ui.Hex("#fe2c55"),
		danger:   ui.Hex("#ff453a"),
		// Black, with a faint sheen ringing the center.
		veil: []ui.GradientStop{
			{Color: ui.Hex("#000000"), At: 0},
			{Color: ui.Hex("#000000"), At: 0.24},
			{Color: ui.RGBA(130, 152, 210, 0.075), At: 0.38},
			{Color: ui.RGBA(40, 48, 76, 0.045), At: 0.56},
			{Color: ui.Hex("#000000"), At: 0.86},
			{Color: ui.Hex("#000000"), At: 1},
		},
		searchTint:   ui.Hex("#08090d"),
		searchFocus:  ui.Hex("#0c0d13"),
		searchBorder: ui.RGBA(255, 255, 255, 0.16),
		focusBorder:  ui.RGBA(255, 255, 255, 0.40),
		searchInset:  ui.RGBA(255, 255, 255, 0.10),
		searchShadow: ui.RGBA(135, 165, 240, 0.14),
		dockTint:     ui.RGBA(18, 19, 25, 0.92),
		dockBorder:   ui.RGBA(255, 255, 255, 0.09),
		dockInset:    ui.RGBA(255, 255, 255, 0.08),
		dockShadow:   ui.RGBA(0, 0, 0, 0.85),
		dockActiveBg: ui.RGBA(255, 255, 255, 0.12),
		dockHoverBg:  ui.RGBA(255, 255, 255, 0.07),
		pillBg:       ui.RGBA(255, 255, 255, 0.05),
		pillHoverBg:  ui.RGBA(255, 255, 255, 0.11),
		pillBorder:   ui.RGBA(255, 255, 255, 0.10),
		tabActiveBg:  ui.RGBA(255, 255, 255, 0.11),
		tabActiveBd:  ui.RGBA(255, 255, 255, 0.20),
		tabHoverBg:   ui.RGBA(255, 255, 255, 0.06),
		cardBorder:   ui.RGBA(255, 255, 255, 0.10),
		cardHoverBd:  ui.RGBA(255, 255, 255, 0.36),
		cardShadow:   ui.RGBA(0, 0, 0, 0.70),
		popoverBd:    ui.RGBA(255, 255, 255, 0.12),
		popoverHover: ui.RGBA(255, 255, 255, 0.07),
	}
)

var (
	douyinAccent        = ui.Hex("#fe2c55")
	hongguoAccent       = ui.Hex("#ff4d3d")
	biliAccent          = ui.Hex("#fb7299")
	youtubeAccent       = ui.Hex("#ff0033")
	renrenAccent        = ui.Hex("#0a84ff")
	tvboxAccent         = ui.Hex("#7c5cff")
	fanqieAccent        = ui.Hex("#fa541c")
	liveAccent          = ui.Hex("#10b981")
	ximalayaAccent      = ui.Hex("#f86442")
	defaultPluginAccent = ui.Hex("#6366f1")
)

func parsePluginAccent(raw string) ui.Color {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	switch len(s) {
	case 3:
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	case 6:
	default:
		return defaultPluginAccent
	}
	for i := range len(s) {
		ch := s[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return defaultPluginAccent
		}
	}
	return ui.Hex("#" + s)
}

// paletteFor returns the window palette for the given appearance and app mode
// without mutating lightPal or darkPal. Every mode shares one ground (pure
// black when dark), so switching modes never shifts it; each has its own
// accent only.
func paletteFor(dark bool, mode appMode) palette {
	p := onOff(dark, darkPal, lightPal)
	if mode.isPlugin() {
		if m, ok := knownPluginManifest(mode.pluginID()); ok {
			p.accent = parsePluginAccent(m.EffectiveAccent())
		} else {
			p.accent = defaultPluginAccent
		}
		return p
	}
	switch mode {
	case modeHongguo:
		p.accent = hongguoAccent
	case modeBili:
		p.accent = biliAccent
	case modeYouTube:
		p.accent = youtubeAccent
	case modeRenren:
		p.accent = renrenAccent
	case modeTVBox:
		p.accent = tvboxAccent
	case modeFanqie:
		p.accent = fanqieAccent
	case modeLive:
		p.accent = liveAccent
	case modeXimalaya:
		p.accent = ximalayaAccent
	default:
		p.accent = douyinAccent
	}
	return p
}

func (a *app) paletteFor(dark bool, mode appMode) palette {
	if mode.isPlugin() {
		p := onOff(dark, darkPal, lightPal)
		id := a.resolvePluginID(mode)
		if m, ok := a.lookupPluginManifest(id); ok {
			p.accent = parsePluginAccent(m.EffectiveAccent())
		} else {
			p.accent = defaultPluginAccent
		}
		return p
	}
	return paletteFor(dark, mode)
}

// normalizePluginTheme normalizes a per-plugin theme override to "light",
// "dark", or "" (follow global theme).
func normalizePluginTheme(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "light":
		return "light"
	case "dark":
		return "dark"
	default:
		return ""
	}
}

func normalizePluginThemes(in map[string]string) map[string]string {
	var out map[string]string
	for id, raw := range in {
		id = strings.TrimSpace(id)
		v := normalizePluginTheme(raw)
		if id == "" || v == "" {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[id] = v
	}
	return out
}

// pluginTheme returns the normalized per-plugin theme override ("light",
// "dark", or "" for follow global).
func (a *app) pluginTheme(id string) string {
	if a == nil {
		return ""
	}
	return normalizePluginTheme(a.pluginThemes[strings.TrimSpace(id)])
}

// setPluginTheme sets or clears ("" / "follow") a plugin's theme override,
// immediately updating native window appearance and saving settings.
func (a *app) setPluginTheme(id, theme string) {
	if a == nil {
		return
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	norm := normalizePluginTheme(theme)
	if norm == "" {
		delete(a.pluginThemes, id)
	} else {
		if a.pluginThemes == nil {
			a.pluginThemes = map[string]string{}
		}
		a.pluginThemes[id] = norm
	}
	if a.mode.isPlugin() && a.resolvePluginID(a.mode) == id {
		a.applyThemeSource()
		a.redraw()
	}
	a.saveSettings()
}

// effectiveThemeFor returns the effective theme preference ("dark", "light",
// or "" for follow system) for mode: a plugin's own override takes precedence
// over the global theme without mutating a.orbit.theme.
func (a *app) effectiveThemeFor(mode appMode) string {
	if a == nil {
		return ""
	}
	if mode.isPlugin() {
		if id := a.resolvePluginID(mode); id != "" {
			if override := a.pluginTheme(id); override != "" {
				return override
			}
		}
	}
	return a.orbit.theme
}

// isDarkFor reports whether mode renders with a dark appearance.
func (a *app) isDarkFor(mode appMode) bool {
	switch a.effectiveThemeFor(mode) {
	case "dark":
		return true
	case "light":
		return false
	default:
		if a == nil || a.win == nil {
			return false
		}
		return mygo.Theme.IsDark()
	}
}

// effectiveIsDark reports whether the currently active mode renders dark.
func (a *app) effectiveIsDark() bool {
	return a.isDarkFor(a.mode)
}

// orbitIsDark reports whether the global window theme is dark: as chosen, or
// as the system is.
func (a *app) orbitIsDark() bool {
	switch a.orbit.theme {
	case "dark":
		return true
	case "light":
		return false
	default:
		if a.win == nil {
			return false
		}
		return mygo.Theme.IsDark()
	}
}

func (a *app) effectiveThemeSource() mygo.ThemeSource {
	switch a.effectiveThemeFor(a.mode) {
	case "dark":
		return mygo.ThemeDark
	case "light":
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

// linuxGTKTitlebarButtonCSS keeps GTK3 titlebar window control buttons sized at
// 18px across normal, :hover, and :active states. Under KDE Breeze, :hover and
// :active swap in a 36x36 SVG without repeating background-size, causing the
// hover circle to zoom and clip (#1274). On macOS and Windows SetGTKCSS is a no-op.
const linuxGTKTitlebarButtonCSS = `headerbar.mygo-window-controls button.titlebutton,
headerbar.mygo-window-controls button.titlebutton:hover,
headerbar.mygo-window-controls button.titlebutton:active {
	background-size: 18px 18px;
	background-repeat: no-repeat;
	background-position: center;
}`

var (
	applyNativeThemeSource = func(src mygo.ThemeSource) { mygo.Theme.SetSource(src) }
	applyNativeGTKCSS      = func(css string) error { return mygo.Theme.SetGTKCSS(css) }
)

// applyThemeSource has the native parts (menus, scroll bars, window caption
// buttons) follow the effective theme for the active mode and applies the
// Linux GTK titlebutton CSS constraint.
func (a *app) applyThemeSource() {
	if a.win == nil {
		return
	}
	src := a.effectiveThemeSource()
	applyNativeThemeSource(src)
	_ = applyNativeGTKCSS(linuxGTKTitlebarButtonCSS)
	a.appliedThemeSource = src
	a.appliedThemeSourceSet = true
}

// syncThemeSource updates the native theme source only when the effective theme
// for a.mode differs from the last applied native theme source.
func (a *app) syncThemeSource() {
	if a.win == nil {
		return
	}
	if !a.appliedThemeSourceSet || a.appliedThemeSource != a.effectiveThemeSource() {
		a.applyThemeSource()
	}
}

func (a *app) toggleOrbitTheme() {
	a.orbit.theme = onOff(a.orbitIsDark(), "light", "dark")
	a.applyThemeSource()
}

// toggleEffectiveTheme toggles the active plugin's override when the current
// plugin has one set (keeping global a.orbit.theme untouched), and otherwise
// toggles the global theme.
func (a *app) toggleEffectiveTheme() {
	if a.mode.isPlugin() {
		if id := a.resolvePluginID(a.mode); id != "" && a.pluginTheme(id) != "" {
			a.setPluginTheme(id, onOff(a.effectiveIsDark(), "light", "dark"))
			return
		}
	}
	a.toggleOrbitTheme()
}
