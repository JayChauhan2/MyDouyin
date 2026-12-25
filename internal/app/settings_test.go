package app

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func TestVideoSheetKeepsReboundFullscreen(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	previous := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	previous.loadSettings(file)
	previous.bindKey(actFullscreen, 0, keyCombo{0, ui.KeyF})
	if err := previous.flushSettings(); err != nil {
		t.Fatal(err)
	}

	p := stub("推荐", 1)
	s := p.list[0]
	s.v = dy.Video{ID: "video", AuthorID: "author"}
	s.comments = &sheet{v: s.v, done: true}
	ready(t, s)
	a := withRoots(&app{pages: []*page{p}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Frame()
	tt.Key(0, ui.KeyF)
	tt.Frame()
	if !a.theater || a.sheet != nil {
		t.Fatal("F should enter fullscreen without opening the author panel")
	}
	tt.Key(0, ui.KeyH)
	tt.Frame()
	if a.sheet == nil || a.sheet.tab != sheetTabAuthor {
		t.Fatal("the swapped author key H did not open the panel")
	}
	tt.Key(0, ui.KeyH)
	tt.Frame()
	if a.sheet != nil || !a.theater {
		t.Fatal("H should close the panel and keep the player fullscreen")
	}
}

// The settings start from the defaults, open from the dock, take a
// switch, and are written once changed, as the bar's changes are; the next
// launch reads them back.
func TestSettings(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.autoNext || a.dmOff || a.volume != 1 || a.playSpeed() != 1 || !a.upd.auto {
		t.Fatalf("defaults: %+v", a.current())
	}
	tt := newTester(a)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsOpen || a.settingsPage != settingsModes || !tt.HasText("跳过直播间") || !tt.HasText("抖音启动页") {
		t.Fatalf("dialog: %q", tt.Texts())
	}
	// Each page shows alone, chosen at the side.
	if err := tt.Click("备份与关于"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("开发版") || !tt.HasText("这个版本不是正式打包的，不能自动更新") || tt.HasText("播完自动连播") {
		t.Fatalf("备份与关于 page: %q", tt.Texts())
	}
	if err := tt.Click("播放与弹幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("播完自动连播") || !tt.HasText("音量均衡") {
		t.Fatalf("播放与弹幕 page: %q", tt.Texts())
	}
	if err := tt.Click("连播开关"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.setSpeed(a.mode, 2)
	if a.playSpeed() != 2 || math.Float64frombits(a.speedBits.Load()) != 2 {
		t.Fatalf("抖音 playback speed: %v", a.playSpeed())
	}
	a.setVolume(0.4, false) // as the bar's volume
	a.setDanmakuStyle(danmakuStyle{Speed: 0.75, Size: 21, Weight: dmWeightNormal, Stroke: dmStrokeThick, Opacity: 0.75, Area: 0.75})
	tt.Frame()
	flushTestSettings(t, a)
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"autoNext": true`) || !strings.Contains(string(b), `"volume": 0.4`) || !strings.Contains(string(b), `"danmakuStroke": "thick"`) || !strings.Contains(string(b), `"danmakuWeight": 500`) || !strings.Contains(string(b), `"danmakuArea": 0.75`) {
		t.Fatalf("written: %s, %v", b, err)
	}
	next := &app{}
	next.loadSettings(file)
	if !next.autoNext || next.volume != 0.4 || next.playSpeed() != 2 || next.dmOff {
		t.Fatalf("read back: %+v", next.current())
	}
	if got := next.danmakuStyle(); got.Speed != 0.75 || got.Size != 21 || got.Weight != dmWeightNormal || got.Stroke != dmStrokeThick || got.Opacity != 0.75 || got.Area != 0.75 {
		t.Fatalf("danmaku style read back: %+v", got)
	}
}

func TestSystemMediaControlsSettingDefaultsOnAndPersistsOff(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	if a.systemMediaControlsOff {
		t.Fatal("missing systemMediaControls setting disabled media controls")
	}
	a.setSystemMediaControls(false)
	flushTestSettings(t, a)
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), `"systemMediaControls": false`) {
		t.Fatalf("disabled setting was not persisted: %s, %v", b, err)
	}
	next := &app{}
	next.loadSettings(file)
	if !next.systemMediaControlsOff {
		t.Fatal("explicit false systemMediaControls setting was not restored")
	}
	next.setSystemMediaControls(true)
	flushTestSettings(t, next)
	restored := &app{}
	restored.loadSettings(file)
	if restored.systemMediaControlsOff {
		t.Fatal("re-enabled systemMediaControls setting was not restored")
	}
}

func TestWindowBoundsSettingPersistsNormalFrame(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	a.windowBounds = &windowBounds{X: 140, Y: 90, Width: 1280, Height: 820}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if want := (&windowBounds{X: 140, Y: 90, Width: 1280, Height: 820}); !equalWindowBounds(next.windowBounds, want) {
		t.Fatalf("window bounds read back as %+v, want %+v", next.windowBounds, want)
	}
}

// ⌘⇧] makes the window see-through for watching over other work (#15),
// pinning it, up to 70%; ⌘⇧[ takes it back; the next launch has it again.
func TestSeeThroughKeys(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	tt.Frame()
	if a.alwaysOnTop || a.seeThrough != 0.1 || math.Abs(a.mainWindowOpacity()-0.9) > 1e-6 || !tt.HasText("透明度 10%") {
		t.Fatalf("after ⌘⇧]: pinned %v, seeThrough %v, opacity %v, texts %q", a.alwaysOnTop, a.seeThrough, a.mainWindowOpacity(), tt.Texts())
	}
	for range 9 {
		tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketLeft)
	tt.Frame()
	if !tt.HasText("透明度 60%") {
		t.Fatalf("past the most see-through and one back: texts %q, want 透明度 60%%", tt.Texts())
	}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.seeThrough != 0.6 {
		t.Fatalf("read back: %v, want 0.6", next.seeThrough)
	}
}

// The pin button's context menu picks a 透明度 and pins the window; 不透明
// takes it back. The settings' slider sets it without pinning.
func TestSeeThroughMenuAndSlider(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	if err := tt.RightClick("窗口置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := fmt.Sprint(tt.Menu()); got != "[不透明 透明度 20% 透明度 40% 透明度 60%]" {
		t.Fatalf("pin menu: %s", got)
	}
	if err := tt.ChooseMenuItem("透明度 40%"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !a.alwaysOnTop || a.seeThrough != 0.4 {
		t.Fatalf("after 透明度 40%%: pinned %v, see-through %v", a.alwaysOnTop, a.seeThrough)
	}
	if err := tt.RightClick("取消置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("不透明"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if a.seeThrough != 0 {
		t.Fatalf("after 不透明: see-through %v", a.seeThrough)
	}

	a.alwaysOnTop = false
	a.openSettings(settingsLook)
	tt.Frame()
	if !tt.HasText("透明度") || !tt.HasText("0%") {
		t.Fatalf("settings 外观与窗口: %q", tt.Texts())
	}
	tvClickScrolled(t, a, tt, "窗口透明度")
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if a.seeThrough != maxSeeThrough || a.alwaysOnTop || math.Abs(a.mainWindowOpacity()-(1-maxSeeThrough)) > 1e-6 || !tt.HasText("70%") {
		t.Fatalf("slider at its end: see-through %v, opacity %v, pinned %v", a.seeThrough, a.mainWindowOpacity(), a.alwaysOnTop)
	}
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.seeThrough != maxSeeThrough {
		t.Fatalf("read back: %v", next.seeThrough)
	}
}

func flushTestSettings(t *testing.T, a *app) {
	t.Helper()
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
}

// Changing only the bar's playback speed must save it for the next launch,
// including returning to normal speed after choosing 2x.
func TestPlaybackSpeedSettings(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := &app{}
	a.loadSettings(file)
	for _, speed := range speeds {
		a.setSpeed(a.mode, speed)
		flushTestSettings(t, a)
		next := &app{}
		next.loadSettings(file)
		if next.playSpeed() != speed || math.Float64frombits(next.speedBits.Load()) != speed {
			t.Fatalf("speed %v read back as %v", speed, next.playSpeed())
		}
	}
}

func TestVolumeStepSetting(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyMinus)
	if a.volume != .95 {
		t.Fatalf("default volume down = %g", a.volume)
	}
	a.openSettings(settingsWatch)
	tt.Frame()
	tvClickScrolled(t, a, tt, "音量快捷键步进")
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	if !tt.HasText("1%") {
		t.Fatalf("missing step readout: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	for range 7 {
		tt.Key(ui.Shift, ui.KeyMinus)
	}
	if a.volume != .88 || a.indicator.value != "88%" {
		t.Fatalf("seven 1%% steps: volume %g, indicator %q", a.volume, a.indicator.value)
	}
	flushTestSettings(t, a)
	next := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	next.loadSettings(file)
	tt = newTester(next)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyEqual)
	if next.volume != .89 {
		t.Fatalf("volume up after reload = %g", next.volume)
	}
	flushTestSettings(t, next)
}

func TestVolumeStepBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ raw, want int }{{-1, 1}, {0, 5}, {26, 25}} {
		file := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(file, []byte(fmt.Sprintf(`{"volumeStepPercent":%d}`, tc.raw)), 0o600); err != nil {
			t.Fatal(err)
		}
		a := &app{}
		a.loadSettings(file)
		if got := a.current().VolumeStepPercent; got != tc.want {
			t.Errorf("saved step for %d = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

// 调速步进 is chosen in 设置 → 播放 and kept for the next launch; a speed the
// keys set between the presets shows in 倍速 as it is.
func TestSpeedStepSetting(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.playSpeedStep() != 0.25 {
		t.Fatalf("default step %g", a.playSpeedStep())
	}
	a.setSpeed(a.mode, 1.1)
	a.openSettings(settingsWatch)
	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, "0.5x")
	tt.Frame()
	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.playSpeedStep() != 0.5 || next.playSpeed() != 1.1 {
		t.Fatalf("read back: step %g speed %g", next.playSpeedStep(), next.playSpeed())
	}
	if err := os.WriteFile(file, []byte(`{"speedStep":0.3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	next.loadSettings(file)
	if next.playSpeedStep() != 0.25 {
		t.Fatalf("unknown step read as %g", next.playSpeedStep())
	}
}

// 快捷键 binds a key as it is pressed: a modifier alone waits, a key the app
// keeps is refused, one another action has asks to 交换, and Esc cancels
// without closing 设置. Only the changed keys are saved, read back on the next
// launch, until 恢复默认.
func TestKeyBindingSettings(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"keyBindings":{"fullscreen":"Bogus+H","theater":"T","gone":"K"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if got := a.bound(actTheater).combos; len(got) != 1 || got[0] != (keyCombo{0, ui.KeyT}) {
		t.Fatalf("theater read as %v", got)
	}
	if got := a.bound(actFullscreen).combos; got[0] != (keyCombo{0, ui.KeyH}) || a.keyOverrides["fullscreen"] != "" {
		t.Fatalf("an invalid binding: fullscreen %v, overrides %v", got, a.keyOverrides)
	}
	if len(a.bound(actSplit).combos) != 0 { // T was the user's before 分屏 had it (#288)
		t.Fatalf("分屏 took the user's T: overrides %v", a.keyOverrides)
	}

	a.openSettings(settingsKeys)
	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, "修改加速的快捷键")
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyUnknown)
	tt.Key(ui.Shift, ui.KeySlash)
	tt.Frame()
	if a.keyRec == nil || !tt.HasText("Shift + / 留给了「快捷键列表」") {
		t.Fatalf("? while recording: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if !tt.HasText("J 已用于「清屏」") {
		t.Fatalf("J while recording: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyRec != nil || !a.settingsOpen || a.bound(actSpeedUp).name != "]" {
		t.Fatalf("Esc at 交换: recording %v, 设置 open %v", a.keyRec, a.settingsOpen)
	}
	tvClickScrolled(t, a, tt, "修改加速的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if err := tt.Click("交换"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.keyRec != nil || a.bound(actSpeedUp).name != "J" || a.bound(actClear).name != "]" {
		t.Fatalf("after 交换: 加速 %q, 清屏 %q", a.bound(actSpeedUp).name, a.bound(actClear).name)
	}

	tvClickScrolled(t, a, tt, "修改减速的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.keyRec != nil || !a.settingsOpen || a.bound(actSpeedDown).name != "[" {
		t.Fatalf("Esc: recording %v, 设置 open %v", a.keyRec, a.settingsOpen)
	}

	flushTestSettings(t, a)
	next := &app{}
	next.loadSettings(file)
	if next.bound(actSpeedUp).name != "J" || next.bound(actClear).name != "]" || next.bound(actTheater).name != "T" {
		t.Fatalf("read back: %v", next.keyOverrides)
	}

	tvClickScrolled(t, a, tt, "恢复默认")
	tt.Frame()
	flushTestSettings(t, a)
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "keyBindings") || a.bound(actSpeedUp).name != "]" {
		t.Fatalf("after 恢复默认: %s", b)
	}

	// Keys with ⌘ (Ctrl off macOS) can be bound, but for the window's and
	// the system's own (#48).
	tt.Scroll(550, 200, 0, -5000) // back to the top of 快捷键
	tt.Advance(time.Second)
	tt.Frame()
	tvClickScrolled(t, a, tt, "修改清屏的快捷键")
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if !tt.HasText("留给了「窗口快捷键」") {
		t.Fatalf("⌘1 while recording: %q", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	tt.Frame()
	if a.keyRec != nil || a.bound(actClear).combos[0] != (keyCombo{ui.Cmd | ui.Shift, ui.KeyJ}) {
		t.Fatalf("⌘⇧J while recording: 清屏 %q, %q", a.bound(actClear).name, tt.Texts())
	}

	// 老板键 has no key until one is bound, and only one another app's
	// typing cannot need: with Ctrl, Alt or ⌘, or an F key.
	if a.bound(actBoss).name != "未设置" {
		t.Fatalf("老板键 by default: %q", a.bound(actBoss).name)
	}
	tvClickScrolled(t, a, tt, "修改老板键的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyB)
	tt.Frame()
	if a.keyRec == nil || !tt.HasText("老板键在别的程序里也生效") {
		t.Fatalf("B for 老板键: %q", tt.Texts())
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyB)
	tt.Frame()
	if a.keyRec != nil || a.bound(actBoss).combos[0].accelerator() != "Ctrl+Alt+B" {
		t.Fatalf("Ctrl+Alt+B for 老板键: %v", a.bound(actBoss).combos)
	}
	flushTestSettings(t, a)
	again := &app{}
	again.loadSettings(file)
	if again.bound(actBoss).name != a.bound(actBoss).name {
		t.Fatalf("老板键 read back as %q", again.bound(actBoss).name)
	}
	tvClickScrolled(t, a, tt, "修改老板键的快捷键")
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if a.keyRec != nil || a.bound(actBoss).name != "未设置" {
		t.Fatalf("⌫ for 老板键: %q", a.bound(actBoss).name)
	}
	tvClickScrolled(t, a, tt, "恢复默认")
	tt.Frame()

	// Rebinding a global player key onto X must swap both Douyin's X and
	// Hongguo's X so neither disjoint mode stays in conflict with it.
	a.bindKey(actSpeedUp, 0, keyCombo{0, ui.KeyX})
	if a.bound(actSpeedUp).name != "X" || a.bound(actComments).name != "]" || a.bound(actHGComments).name != "]" {
		t.Fatalf("swap across disjoint scopes: speedUp=%q comments=%q hgComments=%q",
			a.bound(actSpeedUp).name, a.bound(actComments).name, a.bound(actHGComments).name)
	}
}

// Existing settings without a speed stay at 1x; invalid values cannot reach
// the audio/video players, and any other speed is kept within 0.25x to 4x.
func TestLoadPlaybackSpeed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		json string
		want float64
	}{
		{"legacy", `{}`, 1},
		{"zero", `{"playbackSpeed":0}`, 1},
		{"negative", `{"playbackSpeed":-2}`, 1},
		{"between presets", `{"playbackSpeed":3}`, 3},
		{"half", `{"playbackSpeed":0.5}`, 0.5},
		{"too fast", `{"playbackSpeed":9}`, maxSpeed},
		{"too slow", `{"playbackSpeed":0.1}`, minSpeed},
		{"hundredths", `{"playbackSpeed":1.234}`, 1.23},
		{"double", `{"playbackSpeed":2}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(file, []byte(tc.json), 0o600); err != nil {
				t.Fatal(err)
			}
			a := &app{}
			a.loadSettings(file)
			if a.playSpeed() != tc.want || math.Float64frombits(a.speedBits.Load()) != tc.want || a.current().PlaybackSpeed != tc.want {
				t.Fatalf("speed: got %v, want %v", a.playSpeed(), tc.want)
			}
		})
	}
	for _, speed := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(speed), func(t *testing.T) {
			a := &app{}
			a.setSpeed(a.mode, speed)
			if a.playSpeed() != 1 || math.Float64frombits(a.speedBits.Load()) != 1 {
				t.Fatalf("invalid speed reached players: %v", a.playSpeed())
			}
		})
	}
}

// Logged out, the dock and the settings offer the login; logged in, the
// settings name the account and offer to log out, and the dock does not.
func TestLoginEntries(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("登录") {
		t.Fatalf("logged out dock: %q", tt.Texts())
	}
	openAccount := func() {
		a.settingsOpen = true
		tt.Frame()
		if err := tt.Click("频道与账号"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	openAccount()
	if !tt.HasText("没登录") || !tt.HasText("扫码登录") {
		t.Fatalf("logged out settings: %q", tt.Texts())
	}
	a.signedIn, a.me, a.settingsOpen = true, dy.User{Name: "小明"}, false
	tt.Frame()
	if tt.HasText("登录") {
		t.Fatalf("logged in dock: %q", tt.Texts())
	}
	openAccount()
	if !tt.HasText("小明") || !tt.HasText("退出登录") || tt.HasText("扫码登录") {
		t.Fatalf("logged in settings: %q", tt.Texts())
	}
}

// The login shows natively: the code's place and how the scan goes, a way
// out, and no page of Douyin's.
func TestLoginPanel(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	a.loginOpen, a.login = true, login{status: "已扫码，请在手机上确认登录"}
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("扫码登录抖音") || !tt.HasText("已扫码，请在手机上确认登录") {
		t.Fatalf("panel: %q", tt.Texts())
	}
	if err := tt.Click("以后再说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.loginOpen || tt.HasText("扫码登录抖音") {
		t.Fatal("以后再说 left it open")
	}
}

// Settings dropdown popups must paint an opaque panel background even though
// the window theme leaves Background transparent for the native video layer.
func TestSettingsSelectPopupBackgroundOpaque(t *testing.T) {
	t.Parallel()
	for _, theme := range []string{"dark", "light"} {
		t.Run(theme, func(t *testing.T) {
			a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsOpen: true})
			a.orbit.theme = theme
			tt := newTester(a)
			tt.Frame()
			tvClickScrolled(t, a, tt, "TikTok 区域选择")
			tt.Frame()
			if !tt.HasText("JP") || !tt.HasText("TW") {
				t.Fatalf("select popup did not open: %q", tt.Texts())
			}
			r, ok := tt.Find("TW")
			if !ok {
				t.Fatal("missing TW option")
			}
			want := paletteFor(theme == "dark", modeDouyin).popover
			img := tt.Image()
			px := img.RGBAAt(int(r.X+r.W+24), int(r.Y+r.H/2))
			diff := func(a, b uint8) int {
				if a > b {
					return int(a - b)
				}
				return int(b - a)
			}
			if diff(px.R, want.R) > 3 || diff(px.G, want.G) > 3 || diff(px.B, want.B) > 3 || px.A != 255 {
				t.Fatalf("theme=%s select popup pixel at (%d,%d) = rgba(%d,%d,%d,%d), want opaque popover rgb(%d,%d,%d)",
					theme, int(r.X+r.W+24), int(r.Y+r.H/2), px.R, px.G, px.B, px.A, want.R, want.G, want.B)
			}
		})
	}
}

// In 红果, 频道与账号 shows 红果账号.
func TestHongguoSettingsAccount(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}, mode: modeHongguo})
	tt := newTester(a)
	a.openSettings(settingsChannels)
	tt.Frame()
	if !tt.HasText("红果账号") {
		t.Fatalf("红果 channels page: %q", tt.Texts())
	}
}

// #151: 侧栏显示文字 puts each dock entry's name under its icon with the
// pointer away, the dock no wider than at rest, and it stays on after a restart.
func TestDockLabelsSetting(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	tt := newTester(a)
	tt.Frame()
	names := func() int { return strings.Count(strings.Join(tt.Texts(), "\n"), "精选") }
	if n := names(); n != 1 {
		t.Fatalf("dock at rest should name 精选 once, for its button: %d in %q", n, tt.Texts())
	}
	rest, _ := tt.Find("精选")

	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("外观与窗口"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("侧栏显示文字开关"); err != nil {
		t.Fatalf("settings missing 侧栏显示文字: %v; %q", err, tt.Texts())
	}
	a.settingsOpen = false
	tt.Move(600, 400)
	tt.Frame()
	if n := names(); n != 2 {
		t.Fatalf("侧栏显示文字 on: 精选 should show as text under its icon: %d in %q", n, tt.Texts())
	}
	// The dock ends as far past an entry as the entry starts past the dock.
	dockRight := func(entry ui.Rect) float32 { return entry.X + entry.W + entry.X - dockLeft }
	if on, _ := tt.Find("精选"); dockRight(on) > dockRight(rest)+0.5 {
		t.Fatalf("侧栏显示文字 widened the dock: it ends at %v, at rest %v", dockRight(on), dockRight(rest))
	}

	flushTestSettings(t, a)
	reloaded := &app{}
	reloaded.loadSettings(file)
	if !reloaded.dockLabels {
		t.Fatal("reloaded settings lost 侧栏显示文字")
	}
}

// 抖音启动页 (#257), chosen in 设置, is the root 抖音 opens on at the next
// launch; settings written before it open on 引力场 as they did.
func TestLaunchPageSetting(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"autoNext":true,"mode":"douyin"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	old := withRoots(&app{pages: []*page{stub("推荐", 1)}, home: &page{title: "引力场"}})
	old.loadSettings(file)
	if old.launchRoot() != old.home {
		t.Fatalf("settings from before #257 open on %q", old.launchRoot().title)
	}

	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsFile: file})
	a.openModeSettings(modeDouyin)
	tt := newTester(a)
	tt.Frame()
	tvClickScrolled(t, a, tt, "抖音启动页")
	tt.Scroll(550, 200, 0, 120)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	r, ok := tt.Find("抖音启动页选择")
	if !ok {
		t.Fatalf("missing 抖音启动页选择: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W*0.56, r.Y+r.H/2)
	tt.Frame()
	if a.launchPage != "picks" {
		t.Fatalf("launchPage = %q after clicking 精选 (rect=%+v)", a.launchPage, r)
	}
	flushTestSettings(t, a)
	next := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	next.loadSettings(file)
	if next.launchRoot() != next.picks {
		t.Fatalf("精选 chosen: the next launch opens on %q", next.launchRoot().title)
	}
}

// Clicking 设置 from any mode lands on 各模式专属 pre-selected to that mode's
// group, places the active mode's card first with 当前正在使用, and offers a
// quick-jump button back from global pages.
func TestSettingsSmartContextEntryAndQuickJump(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		mode      appMode
		wantGroup modeGroupID
		firstCard string
		sibCard   string
	}{
		{"douyin", modeDouyin, modeGroupShort, "抖音（MyDouyin）", "TikTok（MyTikTok）"},
		{"bili", modeBili, modeGroupVideo, "哔哩哔哩（MyBili）", "YouTube（MyYouTube）"},
		{"tvbox", modeTVBox, modeGroupVOD, "MyTV 影视（TVBox 订阅与网盘）", "人人视频（MyRenren）"},
		{"fanqie", modeFanqie, modeGroupRead, "番茄小说（MyFanqie）", "喜马拉雅（MyXimalaya）"},
		{"hongguo", modeHongguo, modeGroupHongguo, "红果短剧 · 播放与浏览", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := withRoots(&app{
				pages:  []*page{stub("推荐", 1)},
				mode:   tc.mode,
				posted: make(chan func(), 16),
			})
			tt := newTester(a)
			tt.SetSize(1024, 720)
			a.settingsOpen = true
			tt.Frame()
			if a.settingsPage != settingsModes || a.settingsModeGroup != tc.wantGroup {
				t.Fatalf("mode %v opened page=%v group=%v, want settingsModes/%v", tc.mode, a.settingsPage, a.settingsModeGroup, tc.wantGroup)
			}
			if !tt.HasText("当前正在使用") {
				t.Fatalf("mode %v missing 当前正在使用 badge: %q", tc.mode, tt.Texts())
			}
			firstRect, ok := tt.Find(tc.firstCard)
			if !ok {
				t.Fatalf("mode %v missing active card %q: %q", tc.mode, tc.firstCard, tt.Texts())
			}
			if tc.sibCard != "" {
				sibRect, ok := tt.Find(tc.sibCard)
				if !ok {
					t.Fatalf("mode %v missing sibling card %q: %q", tc.mode, tc.sibCard, tt.Texts())
				}
				if firstRect.Y >= sibRect.Y {
					t.Fatalf("mode %v active card %q (Y=%.1f) should appear above sibling %q (Y=%.1f)", tc.mode, tc.firstCard, firstRect.Y, tc.sibCard, sibRect.Y)
				}
			}
			// Navigate to a global page, then use the header quick-jump button to return.
			if err := tt.Click("网络与互联"); err != nil {
				t.Fatalf("click 网络与互联: %v", err)
			}
			tt.Frame()
			if a.settingsPage != settingsNetwork {
				t.Fatalf("expected settingsNetwork, got %v", a.settingsPage)
			}
			if err := tt.Click("当前模式设置"); err != nil {
				t.Fatalf("click quick-jump 当前模式设置: %v; texts=%q", err, tt.Texts())
			}
			tt.Frame()
			if a.settingsPage != settingsModes || a.settingsModeGroup != tc.wantGroup {
				t.Fatalf("quick-jump landed on page=%v group=%v, want settingsModes/%v", a.settingsPage, a.settingsModeGroup, tc.wantGroup)
			}
		})
	}
}

func TestSettingsHGWheelAction(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"volume":0.5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if a.hgWheelVolume || a.current().HGWheelAction != "episode" {
		t.Fatal("legacy settings should keep episode navigation")
	}
	tt := newTester(a)
	a.openModeSettings(modeHongguo)
	tt.Frame()
	for _, step := range []struct{ label, action string }{{"音量调节", "volume"}, {"上下集切换", "episode"}} {
		if err := tt.Click(step.label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		flushTestSettings(t, a)
		raw, err := os.ReadFile(file)
		var saved settings
		if err != nil || json.Unmarshal(raw, &saved) != nil || saved.HGWheelAction != step.action {
			t.Fatalf("%s saved as %q, read error %v", step.label, saved.HGWheelAction, err)
		}
		next := &app{}
		next.loadSettings(file)
		if next.hgWheelVolume != (step.action == "volume") {
			t.Fatalf("lost %s on restart", step.label)
		}
	}
}

// The 6 mode-group capsules inside 各模式专属 stay on a strict single row
// (identical Y coordinates, zero line wrap) and switch cleanly across all 6 groups.
func TestSettingsSingleRowModeGroupCapsules(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	tt := newTester(a)
	tt.SetSize(1024, 720)
	a.openModeSettings(modeDouyin)
	tt.Frame()

	pills := []struct {
		label string
		group modeGroupID
		want  string
	}{
		{"短视频", modeGroupShort, "抖音启动页"},
		{"红果", modeGroupHongguo, "红果网络与签名"},
		{"视频社区", modeGroupVideo, "B 站空降助手"},
		{"影视剧集", modeGroupVOD, "MyTV 片源"},
		{"聚合直播", modeGroupLive, "五平台直播状态"},
		{"阅读听书", modeGroupRead, "番茄小说（MyFanqie）"},
	}

	var baseY float32
	for i, p := range pills {
		r, ok := tt.Find(p.label)
		if !ok {
			t.Fatalf("missing mode-group capsule %q: %q", p.label, tt.Texts())
		}
		if i == 0 {
			baseY = r.Y
		} else if math.Abs(float64(r.Y-baseY)) > 1.0 {
			t.Fatalf("capsule %q wrapped to Y=%.1f, want single-row Y=%.1f", p.label, r.Y, baseY)
		}
	}

	for _, p := range pills {
		if err := tt.Click(p.label); err != nil {
			t.Fatalf("click capsule %q: %v", p.label, err)
		}
		tt.Frame()
		if a.settingsModeGroup != p.group {
			t.Fatalf("after clicking %q: settingsModeGroup=%v, want %v", p.label, a.settingsModeGroup, p.group)
		}
		if !tt.HasText(p.want) {
			t.Fatalf("group %q missing expected content %q: %q", p.label, p.want, tt.Texts())
		}
	}
}

// Hongguo network/signing is cleanly decoupled from MyTV TMDB/engine, and
// Douyin + TikTok accounts coexist under 短视频 without state corruption.
func TestSettingsDecoupledHongguoMyTVAndCoexistingShortAccounts(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{
		pages:    []*page{stub("推荐", 1)},
		c:        &dy.Client{},
		signedIn: true,
		me:       dy.User{Name: "抖音主号"},
		ttSnap:   &platformSnapshot{signedIn: true, me: dy.User{Name: "TikTok号"}},
	})
	tt := newTester(a)
	tt.SetSize(1024, 720)
	a.openModeSettings(modeDouyin)
	tt.Frame()

	// Both Douyin and TikTok account rows coexist simultaneously.
	for _, want := range []string{"抖音账号", "抖音主号", "TikTok 账号", "TikTok号"} {
		if !tt.HasText(want) {
			t.Fatalf("短视频 missing %q: %q", want, tt.Texts())
		}
	}

	// Collapsing sibling TikTok card hides its rows and keeps Douyin intact; clicking again expands it.
	tvClickScrolled(t, a, tt, "TikTok（MyTikTok）")
	tt.Frame()
	if !a.settingsCollapsedMode[modeTikTok] || tt.HasText("TikTok 区域") || !tt.HasText("抖音启动页") {
		t.Fatalf("collapsing TikTok sibling failed: collapsed=%v texts=%q", a.settingsCollapsedMode[modeTikTok], tt.Texts())
	}
	tvClickScrolled(t, a, tt, "TikTok（MyTikTok）")
	tt.Frame()
	if a.settingsCollapsedMode[modeTikTok] || !tt.HasText("TikTok 区域") {
		t.Fatalf("expanding TikTok sibling failed: collapsed=%v texts=%q", a.settingsCollapsedMode[modeTikTok], tt.Texts())
	}

	// While in TikTok mode, Douyin's inactive state is read from dySnap without corrupting TikTok's active state.
	a.mode = modeTikTok
	a.dySnap = &platformSnapshot{signedIn: true, me: dy.User{Name: "后台抖音"}}
	a.signedIn, a.me = true, dy.User{Name: "当前TikTok"}
	a.openModeSettings(modeTikTok)
	tt.Frame()
	for _, want := range []string{"TikTok 账号", "当前TikTok", "抖音账号", "后台抖音"} {
		if !tt.HasText(want) {
			t.Fatalf("TikTok mode missing coexisting account %q: %q", want, tt.Texts())
		}
	}

	// Hongguo has its own network/signer card with zero MyTV coupling.
	a.openModeSettings(modeHongguo)
	tt.Frame()
	if !tt.HasText("红果网络与签名") || !tt.HasText("红果签名服务地址") || tt.HasText("TMDB 密钥") {
		t.Fatalf("Hongguo page coupling check failed: %q", tt.Texts())
	}

	// MyTV has its own TMDB/Android engine disclosure with zero Hongguo coupling.
	a.openModeSettings(modeTVBox)
	tt.Frame()
	if !tt.HasText("MyTV 高级 · TMDB 与安卓源引擎") || tt.HasText("红果签名服务地址") || tt.HasText("红果匿名设备") {
		t.Fatalf("MyTV page coupling check failed: %q", tt.Texts())
	}
}

func TestSettingsTrayHints(t *testing.T) {
	defer setUILang("")
	for _, lang := range []string{"", langEnglish} {
		setUILang(lang)
		a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
		a.openSettings(settingsLook)
		a.settingsQuery = "托盘"
		tt := newTester(a)
		tt.Frame()
		for _, note := range []string{
			"关窗后应用留在托盘，默认暂停播放。点击托盘图标恢复窗口，右键可退出",
			"最小化时可按设置暂停或打开小窗。缩到托盘后，任务栏图标会隐藏，第三方 Dock 也可能不再显示窗口",
			"适合听音乐。关闭或最小化到托盘后继续在后台播放，不会自动暂停或打开小窗",
		} {
			want := note
			if lang == langEnglish {
				want = enText[note]
				if want == "" || hasHan(want) {
					t.Fatalf("missing English translation for %q", note)
				}
			}
			if !tt.HasText(want) {
				t.Errorf("language %q missing tray hint %q in %q", lang, want, tt.Texts())
			}
		}
	}
}

// Typing into the sidebar global search box finds matching rows across all
// modes and global pages with source breadcrumbs, and clicking a nav tab clears search.
func TestSettingsGlobalSearch(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: &dy.Client{}})
	tt := newTester(a)
	tt.SetSize(1024, 720)
	a.openModeSettings(modeDouyin)
	tt.Frame()

	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"TMDB", []string{"搜索结果", "MyTV 高级 · TMDB 与安卓源引擎"}},
		{"空降", []string{"搜索结果", "B 站空降助手"}},
		{"代理", []string{"搜索结果", "海外网络代理", "红果绕过系统代理"}},
		{"proxy", []string{"搜索结果", "海外网络代理"}},
	} {
		a.settingsQuery = tc.query
		tt.Frame()
		for _, w := range tc.want {
			if !tt.HasText(w) {
				t.Fatalf("search %q missing %q: %q", tc.query, w, tt.Texts())
			}
		}
	}

	// Empty-state message when nothing matches.
	a.settingsQuery = "xyzzy_no_match"
	tt.Frame()
	if !tt.HasText("没有匹配的设置项") {
		t.Fatalf("unmatched query missing empty state: %q", tt.Texts())
	}

	// Clicking any sidebar nav item clears the query and displays that page.
	if err := tt.Click("外观与窗口"); err != nil {
		t.Fatalf("click 外观与窗口: %v", err)
	}
	tt.Frame()
	if a.settingsQuery != "" || a.settingsPage != settingsLook || !tt.HasText("主题模式") {
		t.Fatalf("nav click did not clear search: query=%q page=%v texts=%q", a.settingsQuery, a.settingsPage, tt.Texts())
	}
}

// Shortcuts page scope filter pills narrow visible shortcut groups in one click.
func TestSettingsKeysScopeFilterPills(t *testing.T) {
	t.Parallel()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	tt := newTester(a)
	tt.SetSize(1024, 720)
	a.openSettings(settingsKeys)
	tt.Frame()

	for _, pill := range []string{"全部", "全局与切模式", "通用播放", "抖音 · TikTok", "红果短剧", "哔哩哔哩", "番茄阅读"} {
		if !tt.HasText(pill) {
			t.Fatalf("shortcuts page missing scope pill %q: %q", pill, tt.Texts())
		}
	}

	if err := tt.Click("哔哩哔哩"); err != nil {
		t.Fatalf("click 哔哩哔哩 pill: %v", err)
	}
	tt.Frame()
	if a.settingsKeyScope != "bili" || !tt.HasText("三连") || tt.HasText("老板键") {
		t.Fatalf("bili scope filter failed: scope=%q texts=%q", a.settingsKeyScope, tt.Texts())
	}

	if err := tt.Click("番茄阅读"); err != nil {
		t.Fatalf("click 番茄阅读 pill: %v", err)
	}
	tt.Frame()
	if a.settingsKeyScope != "fanqie" || !tt.HasText("下一章") || tt.HasText("三连") {
		t.Fatalf("fanqie scope filter failed: scope=%q texts=%q", a.settingsKeyScope, tt.Texts())
	}

	if err := tt.Click("全部"); err != nil {
		t.Fatalf("click 全部 pill: %v", err)
	}
	tt.Frame()
	if a.settingsKeyScope != "all" || !tt.HasText("老板键") || !tt.HasText("三连") {
		t.Fatalf("all scope filter did not restore groups: scope=%q texts=%q", a.settingsKeyScope, tt.Texts())
	}
}

func TestSettingsPreserveUnknownFieldsOnSave(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	initial := `{
  "autoNext": true,
  "danmaku": true,
  "volume": 0.8,
  "playbackSpeed": 1,
  "autoUpdate": true,
  "theme": "dark",
  "closeToTray": true,
  "futureFeatureFlag": true,
  "futureNumeric": 42,
  "futureNested": {
    "endpoint": "https://example.test/v2",
    "tags": ["alpha", "beta"]
  }
}`
	if err := os.WriteFile(file, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if !a.autoNext || a.orbit.theme != "dark" || !a.closeToTray {
		t.Fatalf("loaded known fields mismatch: autoNext=%v theme=%q closeToTray=%v", a.autoNext, a.orbit.theme, a.closeToTray)
	}

	// Mutate known fields, including clearing omitempty fields so we verify they are not resurrected.
	a.setVolume(0.55, false)
	a.orbit.theme = ""
	a.closeToTray = false
	flushTestSettings(t, a)

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal saved settings: %v\n%s", err, raw)
	}
	if got["volume"] != 0.55 {
		t.Fatalf("volume = %v, want 0.55", got["volume"])
	}
	if _, exists := got["theme"]; exists {
		t.Fatalf("cleared omitempty field theme was resurrected: %v", got["theme"])
	}
	if _, exists := got["closeToTray"]; exists {
		t.Fatalf("cleared omitempty field closeToTray was resurrected: %v", got["closeToTray"])
	}
	if got["futureFeatureFlag"] != true {
		t.Fatalf("futureFeatureFlag = %v, want true", got["futureFeatureFlag"])
	}
	if got["futureNumeric"] != float64(42) {
		t.Fatalf("futureNumeric = %v, want 42", got["futureNumeric"])
	}
	nested, ok := got["futureNested"].(map[string]any)
	if !ok || nested["endpoint"] != "https://example.test/v2" {
		t.Fatalf("futureNested = %#v, want preserved object", got["futureNested"])
	}
}

func TestAlwaysShowTraySettingToggleAndPersistence(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "settings.json")
	factory, created := fakeTrayFactory()
	a := withRoots(&app{
		pages:   []*page{stub("推荐", 1)},
		newTray: factory,
	})
	a.loadSettings(file)
	tt := newTester(a)
	tt.SetSize(1024, 720)
	a.openSettings(settingsLook)
	tt.Frame()

	if !tt.HasText("托盘图标常驻") {
		t.Fatalf("settings look page missing 托盘图标常驻: %q", tt.Texts())
	}
	tvClickScrolled(t, a, tt, "托盘图标常驻开关")
	tt.Frame()
	if !a.alwaysShowTray || len(*created) != 1 || a.tray == nil {
		t.Fatalf("enabling 托盘图标常驻 in settings failed: alwaysShowTray=%v created=%d tray=%v", a.alwaysShowTray, len(*created), a.tray)
	}
	flushTestSettings(t, a)
	raw, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(raw), `"alwaysShowTray": true`) {
		t.Fatalf("expected alwaysShowTray persisted, got %s (%v)", raw, err)
	}

	next := &app{}
	next.loadSettings(file)
	if !next.alwaysShowTray {
		t.Fatal("reloaded settings lost alwaysShowTray")
	}

	tvClickScrolled(t, a, tt, "托盘图标常驻开关")
	tt.Frame()
	if a.alwaysShowTray || a.tray != nil || !(*created)[0].destroyed {
		t.Fatalf("disabling 托盘图标常驻 in settings did not tear down tray: alwaysShowTray=%v tray=%v destroyed=%v", a.alwaysShowTray, a.tray, (*created)[0].destroyed)
	}
}

func TestSettingsBackupCreationAndRecovery(t *testing.T) {
	origDelay := settingsIODelay
	settingsIODelay = 0
	t.Cleanup(func() { settingsIODelay = origDelay })

	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	bak := settingsBackupPath(file)

	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	a.autoNext = true
	a.orbit.theme = "dark"
	a.setVolume(0.72, false)
	flushTestSettings(t, a)

	// First write creates both settings.json and settings.json.bak.
	if _, err := os.Stat(bak); err != nil {
		t.Fatalf("expected backup created on initial save: %v", err)
	}

	// Second write rotates the previous valid JSON into settings.json.bak.
	a.setVolume(0.64, false)
	flushTestSettings(t, a)
	bakBytes, err := os.ReadFile(bak)
	if err != nil || !strings.Contains(string(bakBytes), "0.72") {
		t.Fatalf("expected rotated backup to hold previous valid volume 0.72, got %s (%v)", bakBytes, err)
	}

	// Case 1: Truncated / corrupt settings.json recovers from settings.json.bak,
	// restores settings.json, and quarantines non-empty corrupt bytes.
	if err := os.WriteFile(file, []byte(`{"volume": 0.64, "broken`), 0o644); err != nil {
		t.Fatal(err)
	}
	recovered := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	recovered.loadSettings(file)
	if !recovered.autoNext || recovered.orbit.theme != "dark" || recovered.volume != 0.72 {
		t.Fatalf("corrupt recovery mismatch: autoNext=%v theme=%q volume=%v", recovered.autoNext, recovered.orbit.theme, recovered.volume)
	}
	restoredBytes, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(restoredBytes), "0.72") {
		t.Fatalf("expected settings.json restored from backup, got %s (%v)", restoredBytes, err)
	}
	matches, err := filepath.Glob(file + ".corrupt-*")
	if err != nil || len(matches) == 0 {
		t.Fatalf("expected corrupt file quarantined next to settings.json, matches=%v err=%v", matches, err)
	}

	// Case 2: Empty or JSON "null" settings.json also recovers from settings.json.bak.
	for _, bad := range []string{"", "   \n", "null"} {
		if err := os.WriteFile(file, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		r := withRoots(&app{pages: []*page{stub("推荐", 1)}})
		r.loadSettings(file)
		if !r.autoNext || r.volume != 0.72 {
			t.Fatalf("bad content %q did not recover from backup: autoNext=%v volume=%v", bad, r.autoNext, r.volume)
		}
	}

	// Case 3: Missing settings.json with surviving settings.json.bak recovers automatically.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	missingRec := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	missingRec.loadSettings(file)
	if !missingRec.autoNext || missingRec.orbit.theme != "dark" || missingRec.volume != 0.72 {
		t.Fatalf("missing-primary recovery mismatch: autoNext=%v theme=%q volume=%v", missingRec.autoNext, missingRec.orbit.theme, missingRec.volume)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("expected missing settings.json restored from backup: %v", err)
	}
}

func TestSettingsLoadFailureDoesNotClobberExistingFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("POSIX chmod 000 unreadability test requires non-root Unix")
	}
	origDelay := settingsIODelay
	settingsIODelay = 0
	t.Cleanup(func() { settingsIODelay = origDelay })

	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	origContent := `{"autoNext":true,"danmaku":true,"volume":0.66,"playbackSpeed":1,"autoUpdate":true,"theme":"dark"}`
	if err := os.WriteFile(file, []byte(origContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(file, 0o644) })

	// Without .bak: loadSettings warns and blocks saving defaults over the unreadable file.
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.loadSettings(file)
	if !strings.Contains(a.toast, "设置没读出来") {
		t.Fatalf("expected read-failure toast, got %q", a.toast)
	}
	a.setVolume(0.25, false)
	a.autoNext = false
	if err := a.flushSettings(); err != nil {
		t.Fatalf("flushSettings on blocked file returned err: %v", err)
	}

	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != origContent {
		t.Fatalf("unreadable settings.json was clobbered:\ngot:  %s\nwant: %s", got, origContent)
	}

	// With readable .bak: loadSettings recovers from .bak even when primary is unreadable.
	if err := os.WriteFile(settingsBackupPath(file), []byte(origContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o000); err != nil {
		t.Fatal(err)
	}
	b := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	b.loadSettings(file)
	if !b.autoNext || b.orbit.theme != "dark" || b.volume != 0.66 {
		t.Fatalf("unreadable primary did not recover from backup: autoNext=%v theme=%q volume=%v", b.autoNext, b.orbit.theme, b.volume)
	}
}

func TestSaveSettingsTimerDoesNotRecreateRemovedDir(t *testing.T) {
	origDelay := settingsSaveDelay
	settingsSaveDelay = 20 * time.Millisecond
	t.Cleanup(func() { settingsSaveDelay = origDelay })

	parent := t.TempDir()
	root := filepath.Join(parent, "case")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "Douyin", "settings.json")
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, settingsFile: file})
	a.autoNext = true
	a.saveSettings()

	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)

	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("debounced save recreated removed directory %s (stat err=%v)", root, err)
	}
}
