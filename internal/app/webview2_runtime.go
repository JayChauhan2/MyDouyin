package app

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	webview2DownloadURL   = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
	webview2BgLogCooldown = time.Minute
)

var (
	webview2OpenURLFn     = mygo.Shell.OpenExternal
	webview2CopyTextFn    = copyText
	webview2OpenSessionFn = func(a *app) { a.openSessionVaultImportPicker() }
)

type webview2RuntimeUIState struct {
	open         bool
	actionLabel  string
	retry        func()
	lastBgLogAt  time.Time
	lastBgScope  string
	bgLogCount   int
	bgSuppressed int
}

func (a *app) webview2State() *webview2RuntimeUIState { return &a.webview2 }

func (a *app) webview2ModalOpen() bool {
	return a != nil && a.webview2.open
}

func (st *webview2RuntimeUIState) close() {
	st.open = false
	st.actionLabel = ""
	st.retry = nil
}

// isMissingWebView2Error reports whether err came from a missing or incomplete
// Microsoft Edge WebView2 Runtime on Windows (mygo/internal/webview2).
func isMissingWebView2Error(err error) bool {
	if err == nil {
		return false
	}
	return isMissingWebView2Text(err.Error())
}

func isMissingWebView2Text(msg string) bool {
	lower := strings.ToLower(msg)
	if !strings.Contains(lower, "webview2") {
		return false
	}
	return strings.Contains(lower, "webview2 runtime is not installed") ||
		strings.Contains(lower, "holds no webview2 runtime") ||
		(strings.Contains(lower, "webview2 runtime") &&
			(strings.Contains(lower, "missing or incomplete") || strings.Contains(lower, "reinstall it from")))
}

// handleMissingWebView2 intercepts a missing-WebView2 error from a
// user-initiated action and opens the native guidance dialog instead of
// flashing a truncated raw English toast.
func (a *app) handleMissingWebView2(err error, actionLabel string, retry func()) bool {
	if !isMissingWebView2Error(err) {
		return false
	}
	st := a.webview2State()
	st.open = true
	st.actionLabel = strings.TrimSpace(actionLabel)
	st.retry = retry
	log.Printf("webview2: runtime missing during %q: %v", st.actionLabel, err)
	return true
}

// noteBackgroundWebView2Missing records a missing-WebView2 failure from a
// background or automatic attempt without showing a toast or unsolicited modal.
func (a *app) noteBackgroundWebView2Missing(scope string, err error) bool {
	if !isMissingWebView2Error(err) {
		return false
	}
	st := a.webview2State()
	now := a.clockNow()
	if !st.lastBgLogAt.IsZero() && st.lastBgScope == scope && now.Sub(st.lastBgLogAt) < webview2BgLogCooldown {
		st.bgSuppressed++
		return true
	}
	if st.bgSuppressed > 0 {
		log.Printf("webview2: runtime missing in background (%s, suppressed %d repeats): %v", scope, st.bgSuppressed, err)
		st.bgSuppressed = 0
	} else {
		log.Printf("webview2: runtime missing in background (%s): %v", scope, err)
	}
	st.lastBgLogAt = now
	st.lastBgScope = scope
	st.bgLogCount++
	return true
}

// interceptMissingWebView2Toast catches any raw missing-WebView2 error toast
// emitted by other desktop WebView callers so the user never sees a truncated
// raw English error banner.
func (a *app) interceptMissingWebView2Toast() bool {
	if !isMissingWebView2Text(a.toast) {
		return false
	}
	action := ""
	if prefix, _, ok := strings.Cut(a.toast, "："); ok {
		action = strings.TrimSpace(prefix)
	}
	st := a.webview2State()
	st.open = true
	if action != "" && st.actionLabel == "" {
		st.actionLabel = action
	}
	log.Printf("webview2: intercepted raw runtime toast: %s", a.toast)
	return true
}

func (a *app) webview2RuntimeDialog(c *ui.Context) {
	if a.toast != "" && a.interceptMissingWebView2Toast() {
		a.toast = ""
	}
	if !a.webview2ModalOpen() {
		return
	}
	st := a.webview2State()
	width, _ := c.Size()
	ui.DialogBase(c.Key("webview2-runtime-dialog"), &st.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.55))
		panel.Width(min(480, width-32)).Padding(20, 22, 20, 22).Gap(12).Radius(14).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl("缺少 Microsoft Edge WebView2 运行时"))

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("缺少 Microsoft Edge WebView2 运行时")).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
			if iconButton(c.Key("close-webview2-dialog"), iconClose, 16, pal.muted, "关闭 WebView2 提示窗口").Clicked() {
				st.close()
			}
		})

		if st.actionLabel != "" {
			ui.Text(c, tl(fmt.Sprintf("当前操作：%s", st.actionLabel))).FontSize(12).FontWeight(600).TextColor(pal.accent)
		}

		ui.Text(c, tl("当前 Windows 系统未安装微软 Edge WebView2 运行时（常见于精简版 / LTSC 系统），因此无法在软件内打开网页扫码或网页登录窗口；安装后无需重装软件即可直接登录。")).
			FontSize(13).TextColor(pal.text)

		ui.Column(c).Padding(10, 12).Gap(4).Radius(10).Background(pal.hover).Border(1, pal.hairline).Children(func() {
			ui.Text(c, tl("微软官方下载链接（Evergreen 引导安装程序）")).FontSize(11.5).FontWeight(600).TextColor(pal.muted)
			ui.Text(c, rawStr(webview2DownloadURL)).FontSize(12.5).TextColor(pal.strong).MaxLines(3)
		})

		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			dlBtn := ui.Button(c.Key("wv2-open-download"), tl("打开微软官方下载页")).Background(pal.accent).TextColor(white)
			if dlBtn.Clicked() {
				if err := webview2OpenURLFn(webview2DownloadURL); err != nil {
					a.toast = "打不开浏览器：" + err.Error()
				} else {
					a.toast = "已在浏览器打开 WebView2 官方下载页"
				}
			}
			if ui.Button(c.Key("wv2-copy-link"), tl("复制下载链接")).Clicked() {
				if err := webview2CopyTextFn(webview2DownloadURL); err != nil {
					a.toast = "复制失败：" + err.Error()
				} else {
					a.toast = "已复制 WebView2 官方下载链接"
				}
			}
		})

		ui.Column(c).Padding(10, 12).Gap(8).Radius(10).Background(pal.raised).Border(1, pal.hairline).Children(func() {
			ui.Text(c, tl("如果另一台电脑已登录 MyDouyin，也可直接导入加密登录会话，无需安装 WebView2。")).
				FontSize(12).TextColor(pal.muted)
			ui.Row(c).Children(func() {
				if ui.Button(c.Key("wv2-import-session"), tl("导入加密登录会话")).Clicked() {
					st.close()
					webview2OpenSessionFn(a)
				}
			})
		})

		ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if st.retry != nil {
				if ui.Button(c.Key("wv2-retry"), tl("我已安装，重新尝试")).Clicked() {
					retry := st.retry
					st.close()
					retry()
				}
			}
			if ui.Button(c.Key("wv2-close"), tl("关闭")).Clicked() {
				st.close()
			}
		})
	})
	if !st.open {
		st.close()
	}
}
