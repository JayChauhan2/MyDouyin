package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func TestPluginThemePersistenceAndNormalization(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	for _, tc := range []struct {
		in   string
		want string
	}{
		{"", ""},
		{"follow", ""},
		{" FOLLOW ", ""},
		{"light", "light"},
		{" Light ", "light"},
		{"dark", "dark"},
		{"DARK", "dark"},
		{"sepia", ""},
	} {
		if got := normalizePluginTheme(tc.in); got != tc.want {
			t.Fatalf("normalizePluginTheme(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	a.orbit.theme = "dark"
	a.setPluginTheme("zhihu", "light")
	a.setPluginTheme("xhs", "LIGHT")
	a.setPluginTheme("dongpian", "follow")
	flushTestSettings(t, a)

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read settings.json: %v", err)
	}
	if !strings.Contains(string(raw), `"pluginThemes"`) || !strings.Contains(string(raw), `"zhihu": "light"`) {
		t.Fatalf("settings.json missing pluginThemes: %s", raw)
	}
	if strings.Contains(string(raw), `"dongpian"`) {
		t.Fatalf("follow-global plugin should be omitted from settings.json: %s", raw)
	}

	reloaded := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	reloaded.loadSettings(file)
	if reloaded.orbit.theme != "dark" {
		t.Fatalf("reloaded global theme = %q, want dark", reloaded.orbit.theme)
	}
	if got := reloaded.pluginTheme("zhihu"); got != "light" {
		t.Fatalf("reloaded zhihu theme = %q, want light", got)
	}
	if got := reloaded.pluginTheme("xhs"); got != "light" {
		t.Fatalf("reloaded xhs theme = %q, want light", got)
	}
	if got := reloaded.pluginTheme("dongpian"); got != "" {
		t.Fatalf("reloaded dongpian theme = %q, want empty", got)
	}

	// Clearing an override persists cleanly and reverts to follow-global.
	reloaded.setPluginTheme("zhihu", "follow")
	flushTestSettings(t, reloaded)

	third := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	third.loadSettings(file)
	if got := third.pluginTheme("zhihu"); got != "" {
		t.Fatalf("cleared zhihu theme = %q, want empty", got)
	}
	if got := third.pluginTheme("xhs"); got != "light" {
		t.Fatalf("xhs theme should remain light, got %q", got)
	}
}

func TestPluginThemeEffectiveResolutionAndModeSwitch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	origSource := applyNativeThemeSource
	origCSS := applyNativeGTKCSS
	t.Cleanup(func() {
		applyNativeThemeSource = origSource
		applyNativeGTKCSS = origCSS
	})

	var sources []mygo.ThemeSource
	applyNativeThemeSource = func(src mygo.ThemeSource) {
		sources = append(sources, src)
	}
	applyNativeGTKCSS = func(css string) error { return nil }
	lastSource := func() mygo.ThemeSource {
		if len(sources) == 0 {
			return ""
		}
		return sources[len(sources)-1]
	}

	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		posted: make(chan func(), 64),
	})
	// Helper that runs syncThemeSource with a non-nil window handle without
	// leaving a dummy window attached during switchMode (whose IsFullScreen
	// call dispatches to the native macOS window thread).
	syncNative := func() {
		a.win = &mygo.Window{}
		a.syncThemeSource()
		a.win = nil
	}
	zhManifest := plugin.Manifest{
		ID:          "zhihu",
		Name:        "MyZhihu",
		Label:       "知乎",
		Layout:      plugin.LayoutFeed,
		Group:       plugin.GroupReadListen,
		AccentColor: "#056DE8",
		Capabilities: []string{
			plugin.CapHome, plugin.CapSearch,
		},
	}
	xhsManifest := plugin.Manifest{
		ID:          "xhs",
		Name:        "MyXHS",
		Label:       "小红书",
		Layout:      plugin.LayoutWaterfall,
		Group:       plugin.GroupReadListen,
		AccentColor: "#FF2442",
		Capabilities: []string{
			plugin.CapHome, plugin.CapCatalog,
		},
	}
	dpManifest := plugin.Manifest{
		ID:          "dongpian",
		Name:        "MyDongpian",
		Label:       "懂片帝",
		Group:       plugin.GroupVODDrama,
		AccentColor: "#6366F1",
		Capabilities: []string{
			plugin.CapHome,
		},
	}
	registerEmptyPlugin(a, zhManifest)
	registerEmptyPlugin(a, xhsManifest)
	registerEmptyPlugin(a, dpManifest)

	a.orbit.theme = "dark"
	a.setPluginTheme("zhihu", "light")
	a.setPluginTheme("xhs", "light")
	syncNative()

	if !a.effectiveIsDark() || !a.orbitIsDark() || lastSource() != mygo.ThemeDark {
		t.Fatalf("douyin expected dark: effective=%v global=%v source=%v", a.effectiveIsDark(), a.orbitIsDark(), lastSource())
	}

	// Switch to Zhihu -> light, without mutating global dark theme.
	a.switchMode(pluginMode("zhihu"))
	syncNative()
	if a.effectiveIsDark() {
		t.Fatal("zhihu should resolve to light mode")
	}
	if !a.orbitIsDark() || a.orbit.theme != "dark" {
		t.Fatalf("global theme was mutated: orbit.theme=%q", a.orbit.theme)
	}
	if lastSource() != mygo.ThemeLight {
		t.Fatalf("native theme source in zhihu = %v, want ThemeLight", lastSource())
	}
	if p := a.paletteFor(a.effectiveIsDark(), a.mode); p.dark || p.accent != parsePluginAccent("#056DE8") {
		t.Fatalf("zhihu palette mismatch: dark=%v accent=%v", p.dark, p.accent)
	}

	// Toggling the top-bar theme button inside overridden Zhihu flips Zhihu's override without touching global theme.
	a.toggleEffectiveTheme()
	syncNative()
	if !a.effectiveIsDark() || a.pluginTheme("zhihu") != "dark" || a.orbit.theme != "dark" || lastSource() != mygo.ThemeDark {
		t.Fatalf("toggleEffectiveTheme in zhihu failed: effective=%v zhihu=%q global=%q source=%v", a.effectiveIsDark(), a.pluginTheme("zhihu"), a.orbit.theme, lastSource())
	}
	a.toggleEffectiveTheme()
	syncNative()
	if a.effectiveIsDark() || a.pluginTheme("zhihu") != "light" || a.orbit.theme != "dark" || lastSource() != mygo.ThemeLight {
		t.Fatalf("second toggleEffectiveTheme in zhihu failed: effective=%v zhihu=%q global=%q source=%v", a.effectiveIsDark(), a.pluginTheme("zhihu"), a.orbit.theme, lastSource())
	}

	// Switch back to Douyin -> dark immediately restored.
	a.switchMode(modeDouyin)
	syncNative()
	if !a.effectiveIsDark() || a.orbit.theme != "dark" || lastSource() != mygo.ThemeDark {
		t.Fatalf("douyin did not restore dark: effective=%v global=%q source=%v", a.effectiveIsDark(), a.orbit.theme, lastSource())
	}

	// Switch to XHS -> light, preserving XHS accent.
	a.switchMode(pluginMode("xhs"))
	syncNative()
	if a.effectiveIsDark() || lastSource() != mygo.ThemeLight {
		t.Fatalf("xhs expected light: effective=%v source=%v", a.effectiveIsDark(), lastSource())
	}
	if p := a.paletteFor(a.effectiveIsDark(), a.mode); p.dark || p.accent != parsePluginAccent("#FF2442") {
		t.Fatalf("xhs palette mismatch: dark=%v accent=%v", p.dark, p.accent)
	}

	// Switch to Dongpian (no override) -> follows global dark.
	a.switchMode(pluginMode("dongpian"))
	syncNative()
	if !a.effectiveIsDark() || lastSource() != mygo.ThemeDark {
		t.Fatalf("dongpian follow-global expected dark: effective=%v source=%v", a.effectiveIsDark(), lastSource())
	}

	// Toggling top-bar theme button inside follow-global plugin updates global theme.
	a.toggleEffectiveTheme()
	syncNative()
	if a.orbit.theme != "light" || a.effectiveIsDark() || a.pluginTheme("dongpian") != "" || lastSource() != mygo.ThemeLight {
		t.Fatalf("toggleEffectiveTheme in follow-global plugin failed: global=%q effective=%v dongpian=%q source=%v", a.orbit.theme, a.effectiveIsDark(), a.pluginTheme("dongpian"), lastSource())
	}
}

func TestPluginThemeLiveSwitchingInPluginSettingsModal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	t.Run("xhs_without_cap_settings", func(t *testing.T) {
		a := withRoots(&app{
			pages:  []*page{stub("推荐", 1)},
			posted: make(chan func(), 64),
		})
		xhsManifest := plugin.Manifest{
			ID:          "xhs",
			Name:        "MyXHS",
			Label:       "小红书",
			Layout:      plugin.LayoutWaterfall,
			Group:       plugin.GroupReadListen,
			AccentColor: "#FF2442",
			Capabilities: []string{
				plugin.CapHome, plugin.CapCatalog, plugin.CapDetail, plugin.CapSearch,
			},
			Channels: []plugin.ChannelSpec{{ID: "discover", Title: "发现"}},
		}
		registerEmptyPlugin(a, xhsManifest)
		a.orbit.theme = "dark"

		tt := newTester(a)
		a.switchMode(pluginMode("xhs"))
		tt.Frame()
		if !pal.dark {
			t.Fatal("xhs should start dark when global theme is dark")
		}

		// Even without CapSettings, 插件设置 is available in the top bar.
		if err := tt.Click("插件设置"); err != nil {
			t.Fatalf("click 插件设置 in xhs: %v; texts=%q", err, tt.Texts())
		}
		tt.Frame()
		if !tt.HasText("插件主题") || !tt.HasText("跟随全局") || !tt.HasText("浅色") || !tt.HasText("深色") {
			t.Fatalf("plugin theme selector missing from xhs settings dialog: %q", tt.Texts())
		}
		if tt.HasText("暂无可配置项") {
			t.Fatalf("non-CapSettings plugin dialog should not show empty placeholder: %q", tt.Texts())
		}

		// Live switch to 浅色 without restart.
		if err := tt.Click("浅色"); err != nil {
			t.Fatalf("click 浅色: %v; texts=%q", err, tt.Texts())
		}
		tt.Frame()
		if pal.dark {
			t.Fatal("xhs did not switch to light palette immediately")
		}
		if a.orbit.theme != "dark" || a.pluginTheme("xhs") != "light" {
			t.Fatalf("unexpected theme state: global=%q xhs=%q", a.orbit.theme, a.pluginTheme("xhs"))
		}
		if pal.accent != parsePluginAccent("#FF2442") {
			t.Fatalf("xhs accent lost after live light switch: %v", pal.accent)
		}

		// Close modal, switch to Douyin -> dark restored, switch back to XHS -> light restored.
		if err := tt.Click("关闭插件设置"); err != nil {
			t.Fatalf("close settings modal: %v", err)
		}
		tt.Frame()
		a.switchMode(modeDouyin)
		tt.Frame()
		if !pal.dark {
			t.Fatal("switching back to douyin did not restore dark palette")
		}
		a.switchMode(pluginMode("xhs"))
		tt.Frame()
		if pal.dark {
			t.Fatal("switching back to xhs did not apply light override")
		}

		// Reset back to 跟随全局 -> dark immediately.
		if err := tt.Click("插件设置"); err != nil {
			t.Fatalf("re-open 插件设置: %v", err)
		}
		tt.Frame()
		if err := tt.Click("跟随全局"); err != nil {
			t.Fatalf("click 跟随全局: %v", err)
		}
		tt.Frame()
		if !pal.dark || a.pluginTheme("xhs") != "" {
			t.Fatalf("follow global did not restore dark: pal.dark=%v xhs=%q", pal.dark, a.pluginTheme("xhs"))
		}
	})

	t.Run("zhihu_with_cap_settings_preserves_light_palette", func(t *testing.T) {
		a := withRoots(&app{
			pages:  []*page{stub("推荐", 1)},
			posted: make(chan func(), 64),
		})
		zhManifest := plugin.Manifest{
			ID:          "zhihu",
			Name:        "MyZhihu",
			Label:       "知乎",
			Layout:      plugin.LayoutFeed,
			Group:       plugin.GroupReadListen,
			AccentColor: "#056DE8",
			Capabilities: []string{
				plugin.CapHome, plugin.CapSearch, plugin.CapSettings,
			},
			Channels: []plugin.ChannelSpec{{ID: "recommend", Title: "推荐"}},
		}
		registerEmptyPlugin(a, zhManifest)
		a.orbit.theme = "dark"

		tt := newTester(a)
		a.switchMode(pluginMode("zhihu"))
		tt.Frame()
		if !pal.dark {
			t.Fatal("zhihu should start dark when global theme is dark")
		}
		if err := tt.Click("插件设置"); err != nil {
			t.Fatalf("click 插件设置 in zhihu: %v; texts=%q", err, tt.Texts())
		}
		tt.Frame()
		if err := tt.Click("浅色"); err != nil {
			t.Fatalf("click 浅色 in zhihu: %v; texts=%q", err, tt.Texts())
		}
		tt.Frame()
		if pal.dark {
			t.Fatal("zhihu did not switch to light palette immediately")
		}
		if got := feedBackdropColor(); got != ui.Hex("#F5F7FB") {
			t.Fatalf("zhihu light feedBackdropColor() = %v, want #F5F7FB", got)
		}
		if pal.accent != parsePluginAccent("#056DE8") {
			t.Fatalf("zhihu accent lost in light mode: %v", pal.accent)
		}
		if a.orbit.theme != "dark" {
			t.Fatalf("global theme was mutated to %q", a.orbit.theme)
		}
	})
}

func TestPluginThemeEnglishTranslations(t *testing.T) {
	defer setUILang("")
	setUILang(langEnglish)

	a := withRoots(&app{
		pages:  []*page{stub("推荐", 1)},
		posted: make(chan func(), 64),
	})
	registerEmptyPlugin(a, plugin.Manifest{
		ID:          "xhs",
		Name:        "MyXHS",
		Label:       "小红书",
		Layout:      plugin.LayoutWaterfall,
		Group:       plugin.GroupReadListen,
		AccentColor: "#FF2442",
		Capabilities: []string{
			plugin.CapHome,
		},
		Channels: []plugin.ChannelSpec{{ID: "discover", Title: "发现"}},
	})
	tt := newTester(a)
	a.switchMode(pluginMode("xhs"))
	tt.Frame()

	if err := tt.Click(tl("插件设置")); err != nil {
		t.Fatalf("click Plugin Settings: %v; texts=%q", err, tt.Texts())
	}
	tt.Frame()
	for _, want := range []string{"Plugin Settings", "Plugin Theme", "Follow Global", "Light", "Dark"} {
		if !tt.HasText(want) {
			t.Fatalf("English plugin settings modal missing %q; texts=%q", want, tt.Texts())
		}
	}
}
