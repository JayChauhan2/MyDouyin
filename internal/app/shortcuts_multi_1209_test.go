package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The browser's tab keys bind in 快捷键 as the others do, their defaults
// the fixed keys of before; ⌘1–9 and ⌘[ ⌘] stay fixed (#1209).
func TestBrowserTabKeysDefaultsAndRebind1209(t *testing.T) {
	want := map[keyActionID][]keyCombo{
		actBrowserMode:      {{ui.Cmd | ui.Shift, ui.KeyB}},
		actBrowserNewTab:    {{ui.Cmd, ui.KeyT}},
		actBrowserCloseTab:  {{ui.Cmd, ui.KeyW}},
		actBrowserReopenTab: {{ui.Cmd | ui.Shift, ui.KeyT}},
		actBrowserOmnibox:   {{ui.Cmd, ui.KeyL}},
		actBrowserSwitcher:  {{ui.Cmd | ui.Shift, ui.KeyA}},
		actBrowserSidebar:   {{ui.Cmd, ui.KeyBackslash}},
		actBrowserNextTab:   {{ui.Ctrl, ui.KeyTab}, {ui.Cmd | ui.Shift, ui.KeyBracketRight}, {ui.Cmd | ui.Alt, ui.KeyRight}},
		actBrowserPrevTab:   {{ui.Ctrl | ui.Shift, ui.KeyTab}, {ui.Cmd | ui.Shift, ui.KeyBracketLeft}, {ui.Cmd | ui.Alt, ui.KeyLeft}},
		actBrowserReload:    {{ui.Cmd, ui.KeyR}},
	}
	d := resolveKeys(nil)
	for id, keys := range want {
		if !slices.Equal(d[id].combos, keys) {
			t.Errorf("%s defaults %v, want %v", keyActions[id].id, d[id].combos, keys)
		}
		for _, k := range keys {
			if owners := keyOwners(&d, id, actNone, k); len(owners) > 0 {
				t.Errorf("default %s %v clashes with %v", keyActions[id].id, k, owners)
			}
		}
	}

	a := newBrowserChromeTestApp()
	a.setBrowserMode(true)
	a.openModeBrowserTab(modeBili, false)
	tt := newTester(a)
	tt.Frame()
	tabs := len(a.browser.tabs)
	a.bindKey(actBrowserNewTab, 0, keyCombo{ui.Alt | ui.Shift, ui.KeyN})
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	if len(a.browser.tabs) != tabs {
		t.Fatalf("the old ⌘T still opened a tab: %d tabs", len(a.browser.tabs))
	}
	tt.Key(ui.Alt|ui.Shift, ui.KeyN)
	tt.Frame()
	if len(a.browser.tabs) != tabs+1 || !a.browserActiveIsNewTab() {
		t.Fatalf("Alt+Shift+N: %d tabs, new tab active %v", len(a.browser.tabs), a.browserActiveIsNewTab())
	}
}

// 快捷键 shows each key of an action alone: + records one more, both work,
// × takes one away, and they are kept across a restart (#1209). Ticking
// Ctrl and Win (⌘) by hand holds them with the key pressed, all four
// modifiers at once included (#1210).
func TestShortcutBackupKeysUI1209(t *testing.T) {
	a := newBrowserChromeTestApp()
	a.settingsFile = filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(a.settingsSave.cancel)
	a.setBrowserMode(true)
	first := a.browser.tabs[0]
	a.openModeBrowserTab(modeBili, true)
	tt := newTester(a)
	tt.Frame()

	a.openSettings(settingsKeys)
	a.settingsKeyQuery = "切换到下一个标签页"
	tt.Frame()
	tt.Frame()
	if err := tt.Click("为切换到下一个标签页添加备用快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.keyRec == nil || a.keyRec.slot != 3 {
		t.Fatalf("+ records %+v", a.keyRec)
	}
	for _, m := range []ui.Modifiers{ui.Ctrl, ui.Super} {
		i := slices.IndexFunc(modNames, func(n modName) bool { return n.mod == m })
		if err := tt.Click("手动按住 " + modNames[i].label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if a.keyRec == nil || a.keyRec.mods != ui.Ctrl|ui.Super {
		t.Fatalf("ticked by hand: %+v", a.keyRec)
	}
	tt.Key(ui.Alt|ui.Shift, ui.KeyF6)
	tt.Frame()
	all := keyCombo{ui.Ctrl | ui.Alt | ui.Shift | ui.Super, ui.KeyF6}
	keys := a.bound(actBrowserNextTab).combos
	if a.keyRec != nil || len(keys) != 4 || keys[3] != all || keys[0] != (keyCombo{ui.Ctrl, ui.KeyTab}) {
		t.Fatalf("backup key: recording %v, keys %v", a.keyRec, keys)
	}
	if !tt.HasText(all.label()) || !tt.HasText(keyCombo{ui.Ctrl, ui.KeyTab}.label()) {
		t.Fatalf("pills %q", tt.Texts())
	}

	a.settingsOpen = false
	tt.Frame()
	for _, k := range []keyCombo{all, {ui.Cmd | ui.Shift, ui.KeyBracketRight}} {
		was := a.browser.activeID
		tt.Key(k.mods, k.key)
		tt.Frame()
		if a.browser.activeID == was {
			t.Fatalf("%s did not go to the next tab", k.label())
		}
	}

	a.openSettings(settingsKeys)
	a.settingsKeyQuery = "切换到下一个标签页"
	tt.Frame()
	tt.Frame()
	gone := keyCombo{ui.Cmd | ui.Shift, ui.KeyBracketRight}
	if err := tt.Click("删除切换到下一个标签页的快捷键 " + gone.label()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	keys = a.bound(actBrowserNextTab).combos
	if slices.Contains(keys, gone) || len(keys) != 3 || keys[2] != all {
		t.Fatalf("after ×: %v", keys)
	}
	a.settingsOpen = false
	tt.Frame()
	a.activateBrowserTab(first.id)
	tt.Frame()
	tt.Key(gone.mods, gone.key)
	tt.Frame()
	if a.browser.activeID != first.id {
		t.Fatal("the key taken away still went to the next tab")
	}

	flushTestSettings(t, a)
	raw, err := os.ReadFile(a.settingsFile)
	if err != nil || !strings.Contains(string(raw), "Ctrl+Alt+Shift+Super+F6") {
		t.Fatalf("settings.json: %s, %v", raw, err)
	}
	next := &app{}
	next.loadSettings(a.settingsFile)
	if got := next.bound(actBrowserNextTab).combos; !slices.Equal(got, keys) {
		t.Fatalf("reloaded %v, want %v", got, keys)
	}
}

// Recording on a key keeps the action's others; a key the window keeps is
// refused, except the action's own default (#1209). Every key of a global
// action is taken system wide, not its first alone.
func TestShortcutSlotsReservedAndGlobal1209(t *testing.T) {
	a := &app{}
	a.loadSettings(filepath.Join(t.TempDir(), "settings.json"))
	a.keyRec = &keyRecording{id: actSeekBack, slot: 1, other: actNone}
	a.recordKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyComma})
	if got := a.bound(actSeekBack).combos; !slices.Equal(got, []keyCombo{{0, ui.KeyLeft}, {0, ui.KeyComma}}) {
		t.Fatalf("A recorded over: %v", got)
	}

	a.unbindKey(actBrowserCloseTab, 0)
	a.keyRec = &keyRecording{id: actBrowserNewTab, slot: 1, other: actNone}
	a.recordKey(ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Cmd, Key: ui.KeyW})
	if a.keyRec == nil || !strings.Contains(a.keyRec.note, "系统快捷键") {
		t.Fatalf("⌘W for 新建标签页: %+v", a.keyRec)
	}
	a.keyRec = &keyRecording{id: actBrowserCloseTab, other: actNone}
	a.recordKey(ui.InputEvent{Kind: ui.InputKeyDown, Mods: ui.Cmd, Key: ui.KeyW})
	if a.keyRec != nil || !slices.Equal(a.bound(actBrowserCloseTab).combos, []keyCombo{{ui.Cmd, ui.KeyW}}) {
		t.Fatalf("⌘W back on 关闭当前标签页: %+v %v", a.keyRec, a.bound(actBrowserCloseTab).combos)
	}

	host := newFakeGlobalShortcutHost()
	a.globalKeys = host
	a.bindKey(actBoss, 0, keyCombo{ui.Ctrl | ui.Alt, ui.KeyP})
	a.bindKey(actBoss, 1, keyCombo{ui.Ctrl | ui.Alt | ui.Shift | ui.Super, ui.KeyF9})
	if host.callbacks["Ctrl+Alt+P"] == nil || host.callbacks["Ctrl+Alt+Shift+Super+F9"] == nil || a.bossErr != "" {
		t.Fatalf("老板键 registered %v, err %q", host.callbacks, a.bossErr)
	}
	a.unbindKey(actBoss, 0)
	if host.callbacks["Ctrl+Alt+P"] != nil || host.callbacks["Ctrl+Alt+Shift+Super+F9"] == nil {
		t.Fatalf("after ×: %v", host.callbacks)
	}
	host.reject["Ctrl+Alt+O"] = true
	a.bindKey(actBoss, 1, keyCombo{ui.Ctrl | ui.Alt, ui.KeyO})
	if a.bossErr == "" || len(host.callbacks) != 0 {
		t.Fatalf("one key taken elsewhere: err %q, registered %v", a.bossErr, host.callbacks)
	}
}
