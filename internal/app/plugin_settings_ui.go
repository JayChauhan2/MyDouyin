package app

import (
	"context"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func init() {
	enText["插件设置"] = "Plugin Settings"
	enText["关闭插件设置"] = "Close plugin settings"
	enText["刷新插件设置"] = "Refresh plugin settings"
	enText["暂无可配置项"] = "No configurable settings"
	enText["暂无条目"] = "No items"
	enText["正在应用…"] = "Applying…"
	enText["插件已热重载：%s"] = "Plugin hot-reloaded: %s"
	enText["插件热重载失败：%s"] = "Plugin hot-reload failed: %s"
	enText["--plugin-dev 需要指定本地插件目录"] = "--plugin-dev requires a local plugin directory"
}

type pluginSettingsState struct {
	open    bool
	loading bool
	busy    bool
	loaded  bool
	err     string
	notice  string
	schema  plugin.SettingsSchema
	drafts  map[string]string
	boxes   map[string]ui.Handle
	scroll  ui.ScrollState
	gen     int
}

func (s *pluginSettingsState) applySchema(schema plugin.SettingsSchema) {
	s.schema = schema
	if s.drafts == nil {
		s.drafts = map[string]string{}
	}
	for _, sec := range schema.Sections {
		for _, f := range sec.Fields {
			switch strings.ToLower(strings.TrimSpace(f.Kind)) {
			case plugin.SettingKindPassword:
				s.drafts[f.Key] = ""
			case plugin.SettingKindText, plugin.SettingKindSelect:
				s.drafts[f.Key] = f.Value
			}
		}
	}
}

func (s *pluginSettingsState) fullDraftPayload(buttonKey string) map[string]string {
	payload := make(map[string]string, len(s.drafts)+1)
	for _, sec := range s.schema.Sections {
		for _, sf := range sec.Fields {
			if sf.Key == "" {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(sf.Kind)) {
			case plugin.SettingKindText, plugin.SettingKindSelect:
				if v, ok := s.drafts[sf.Key]; ok {
					if v != "" {
						payload[sf.Key] = v
					}
				} else if sf.Value != "" {
					payload[sf.Key] = sf.Value
				}
			case plugin.SettingKindPassword:
				if v := s.drafts[sf.Key]; v != "" {
					payload[sf.Key] = v
				}
			}
		}
	}
	for k, v := range s.drafts {
		if k != "" && v != "" {
			if _, exists := payload[k]; !exists {
				payload[k] = v
			}
		}
	}
	payload["key"] = buttonKey
	return payload
}

func pluginHasDeclarativeSettings(p *pluginApp) bool {
	if p == nil || !p.hasCap(plugin.CapSettings) {
		return false
	}
	_, ok := p.inst.(plugin.Configurable)
	return ok
}

var pluginThemeOptions = []struct {
	key   string
	value string
	label string
}{
	{key: "follow", value: "", label: "跟随全局"},
	{key: "light", value: "light", label: "浅色"},
	{key: "dark", value: "dark", label: "深色"},
}

func pluginThemeLabel(theme string) string {
	switch normalizePluginTheme(theme) {
	case "light":
		return "浅色"
	case "dark":
		return "深色"
	default:
		return "跟随全局"
	}
}

func pluginThemeFromLabel(label string) string {
	switch label {
	case "浅色":
		return "light"
	case "深色":
		return "dark"
	default:
		return ""
	}
}

func (a *app) pluginThemeSettingRow(s *settingsUI, pluginID string) {
	cur := pluginThemeLabel(a.pluginTheme(pluginID))
	s.row("插件主题", "仅对当前插件生效，切换回其他模式时自动恢复全局主题", func() {
		s.seg("pluginTheme-"+pluginID, "插件主题选择", cur, []string{"跟随全局", "浅色", "深色"}, func(v string) {
			a.setPluginTheme(pluginID, pluginThemeFromLabel(v))
		})
	})
}

func (a *app) pluginRenderThemeSettingsSection(c *ui.Context, p *pluginApp, secKey string) {
	cur := a.pluginTheme(p.id)
	ui.Row(c.Key(secKey)).Padding(10, 14).Gap(12).Radius(10).AlignItems(ui.Center).
		Background(pal.hover).Border(1, pal.hairline).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl("插件主题")).FontSize(13).FontWeight(600).TextColor(pal.strong).SingleLine()
			ui.Text(c, tl("仅对当前插件生效，切换回其他模式时自动恢复全局主题")).
				FontSize(11).LineHeight(1.35).TextColor(pal.muted)
		})
		ui.Row(c.Key(secKey + "-opts")).Gap(4).AlignItems(ui.Center).Children(func() {
			for _, opt := range pluginThemeOptions {
				selected := opt.value == cur
				b := ui.ButtonBase(c.Key(secKey + "-opt-" + opt.key)).Height(28).PaddingX(10).Radius(8).
					Center().FocusRing(false).Label(tl(opt.label))
				if selected {
					b.Background(pal.accent).Border(1, pal.accent)
				} else {
					b.Background(onOff(b.Hovered(), pal.press, pal.raised)).Border(1, pal.hairline)
				}
				b.Children(func() {
					ui.Text(c, tl(opt.label)).FontSize(12).FontWeight(onOff(selected, 600, 500)).
						TextColor(onOff(selected, white, pal.text)).SingleLine()
				})
				if b.Clicked() && !selected {
					a.setPluginTheme(p.id, opt.value)
				}
			}
		})
	})
}

func (a *app) pluginOpenSettings(p *pluginApp) {
	if p == nil {
		return
	}
	p.settings.open = true
	p.settings.err = ""
	p.settings.notice = ""
	if pluginHasDeclarativeSettings(p) {
		a.pluginLoadSettingsSchema(p)
	}
}

func (s *pluginSettingsState) inputFocused(c *ui.Context) bool {
	if s == nil || !s.open || len(s.boxes) == 0 {
		return false
	}
	for _, h := range s.boxes {
		if c.Focused(h) {
			return true
		}
	}
	return false
}

func (a *app) pluginSettingsTopRight(c *ui.Context, p *pluginApp) {
	if p == nil {
		return
	}
	on := p.settings.open
	winW, _ := a.roomSize(c)
	compact := winW > 0 && winW < 600
	btn := ui.ButtonBase(c.Key("pl-" + p.id + "-settings-btn")).Height(32).Radius(16).
		AlignItems(ui.Center).FocusRing(false).Label(tl("插件设置"))
	if compact {
		btn.Width(32).Center()
	} else {
		btn.PaddingX(12).Gap(6)
	}
	btn.Background(onOff(on || btn.Hovered(), pal.pillHoverBg, pal.pillBg)).
		Border(1, onOff(on, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
		ui.Icon(c, iconSettings).Size(14, 14).TextColor(onOff(on, pal.accent, pal.text))
		if !compact {
			ui.Text(c, tl("插件设置")).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
		}
	})
	if btn.Clicked() {
		p.settings.open = !p.settings.open
		if p.settings.open {
			p.settings.err = ""
			p.settings.notice = ""
			if pluginHasDeclarativeSettings(p) {
				a.pluginLoadSettingsSchema(p)
			}
		}
	}
}

func (a *app) pluginLoadSettingsSchema(p *pluginApp) {
	if p == nil || p.inst == nil {
		return
	}
	cfg, ok := p.inst.(plugin.Configurable)
	if !ok {
		return
	}
	p.settings.gen++
	gen := p.settings.gen
	p.settings.loading = true
	p.settings.err = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		defer cancel()
		schema, err := cfg.SettingsSchema(ctx)
		a.post(func() {
			if p.settings.gen != gen {
				return
			}
			p.settings.loading = false
			if err != nil {
				p.settings.err = err.Error()
				return
			}
			p.settings.applySchema(schema)
			p.settings.loaded = true
		})
	}()
}

func (a *app) pluginCallSettingAction(p *pluginApp, actionID string, payload map[string]string) {
	if p == nil || p.inst == nil || p.settings.busy {
		return
	}
	cfg, ok := p.inst.(plugin.Configurable)
	if !ok {
		return
	}
	actionID = strings.TrimSpace(actionID)
	copied := make(map[string]string, len(payload))
	for k, v := range payload {
		copied[k] = v
	}
	p.settings.gen++
	gen := p.settings.gen
	p.settings.busy = true
	p.settings.err = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
		defer cancel()
		res, err := cfg.CallAction(ctx, actionID, copied)
		a.post(func() {
			if p.settings.gen != gen {
				return
			}
			p.settings.busy = false
			if err != nil {
				p.settings.err = err.Error()
				return
			}
			if msg := strings.TrimSpace(res.Message); msg != "" {
				p.settings.notice = msg
			}
			if res.Schema != nil {
				p.settings.applySchema(*res.Schema)
				p.settings.loaded = true
			} else {
				a.pluginLoadSettingsSchema(p)
			}
			if res.Reload {
				a.pluginReloadContent(p)
			}
		})
	}()
}

func (a *app) pluginSettingsDialog(c *ui.Context, p *pluginApp) {
	if p == nil || !p.settings.open {
		return
	}
	prefix := "pl-" + p.id + "-settings"
	hasDecl := pluginHasDeclarativeSettings(p)
	panelW, panelH, topPad := dialogSafeSize(c, 560, 632, 32, 48)
	maxBodyH := max(float32(220), panelH-200)
	title := strings.TrimSpace(p.settings.schema.Title)

	ui.DialogBase(c.Key(prefix+"-dialog"), &p.settings.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		if topPad > 0 {
			back.Padding(topPad, 0, 16, 0)
		}
		panelLabel := tl("插件设置")
		if title != "" {
			panelLabel = rawStr(title)
		}
		panel.Width(panelW).Padding(20, 22).Gap(14).Radius(16).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 24, 64, -12, pal.cardShadow).Label(rawStr(panelLabel))
		dlgTheme := *c.Theme()
		dlgTheme.Background = pal.popover
		ui.Themed(c, &dlgTheme).FillWidth().Background(ui.Transparent).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Row(c.Key(prefix + "-header")).AlignItems(ui.Center).Gap(8).Children(func() {
					if title != "" {
						rawText(c, title).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1).SingleLine()
					} else {
						ui.Text(c, tl("插件设置")).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1).SingleLine()
					}
					if p.settings.busy {
						ui.Text(c, tl("正在应用…")).FontSize(11.5).TextColor(pal.accent).SingleLine()
					}
					if hasDecl {
						if iconButton(c.Key(prefix+"-refresh"), iconRefresh, 14, pal.muted, "刷新插件设置").
							Disabled(p.settings.loading || p.settings.busy).Clicked() {
							a.pluginLoadSettingsSchema(p)
						}
					}
					if iconButton(c.Key(prefix+"-close"), iconClose, 15, pal.muted, "关闭插件设置").Clicked() {
						p.settings.open = false
					}
				})

				a.pluginRenderThemeSettingsSection(c, p, prefix+"-theme")

				if !hasDecl {
					return
				}

				if status := strings.TrimSpace(p.settings.schema.Status); status != "" {
					var stBg, stBd, stFg ui.Color
					switch strings.ToLower(strings.TrimSpace(p.settings.schema.StatusTone)) {
					case "ok":
						cOk := ui.Hex("#10B981")
						stBg, stBd, stFg = cOk.Alpha(0.12), cOk.Alpha(0.35), cOk
					case "warn":
						cWarn := ui.Hex("#F59E0B")
						stBg, stBd, stFg = cWarn.Alpha(0.12), cWarn.Alpha(0.35), cWarn
					case "error":
						stBg, stBd, stFg = pal.danger.Alpha(0.12), pal.danger.Alpha(0.35), pal.danger
					default:
						stBg, stBd, stFg = pal.hover, pal.hairline, pal.muted
					}
					ui.Row(c.Key(prefix+"-status")).Padding(8, 12).Radius(8).
						Background(stBg).Border(1, stBd).Children(func() {
						rawText(c, status).FontSize(12).FontWeight(500).TextColor(stFg).Grow(1)
					})
				}

				if p.settings.notice != "" {
					ui.Row(c.Key(prefix+"-notice")).Padding(8, 12).Radius(8).
						Background(pal.accent.Alpha(0.12)).Border(1, pal.accent.Alpha(0.32)).Children(func() {
						rawText(c, p.settings.notice).FontSize(12).TextColor(pal.accent).Grow(1)
					})
				}
				if p.settings.err != "" {
					ui.Row(c.Key(prefix+"-err")).Padding(8, 12).Radius(8).
						Background(pal.danger.Alpha(0.12)).Border(1, pal.danger.Alpha(0.35)).Children(func() {
						rawText(c, p.settings.err).FontSize(12).TextColor(pal.danger).Grow(1)
					})
				}

				ui.Scroll(c.Key(prefix + "-scroll")).MaxHeight(maxBodyH).TrackScroll(&p.settings.scroll).Children(func() {
					ui.Column(c.Key(prefix+"-body")).Gap(12).Padding(0, 4, 4, 0).Children(func() {
						if p.settings.loading && !p.settings.loaded {
							ui.Text(c, tl("加载中…")).FontSize(13).TextColor(pal.muted).Padding(16, 4)
							return
						}
						if len(p.settings.schema.Sections) == 0 {
							ui.Text(c, tl("暂无可配置项")).FontSize(13).TextColor(pal.muted).Padding(16, 4)
							return
						}
						for si, sec := range p.settings.schema.Sections {
							secKey := prefix + "-sec-" + pluginFirstNonEmpty(sec.ID, strconv.Itoa(si))
							a.pluginRenderSettingsSection(c, p, secKey, sec)
						}
					})
				})
			})
		})
	})
}

func (a *app) pluginRenderSettingsSection(c *ui.Context, p *pluginApp, secKey string, sec plugin.SettingsSection) {
	ui.Column(c.Key(secKey)).Padding(14, 16).Gap(12).Radius(12).
		Background(pal.hover).Border(1, pal.hairline).Children(func() {
		if strings.TrimSpace(sec.Title) != "" || strings.TrimSpace(sec.Description) != "" {
			ui.Column(c).Gap(2).Children(func() {
				if strings.TrimSpace(sec.Title) != "" {
					rawText(c, sec.Title).FontSize(13.5).FontWeight(600).TextColor(pal.strong)
				}
				if strings.TrimSpace(sec.Description) != "" {
					rawText(c, sec.Description).FontSize(11.5).LineHeight(1.4).TextColor(pal.muted)
				}
			})
		}
		for fi, f := range sec.Fields {
			if fi > 0 {
				ui.Box(c).Height(1).Background(pal.hairline)
			}
			fKey := secKey + "-f-" + pluginFirstNonEmpty(f.Key, strconv.Itoa(fi))
			a.pluginRenderSettingField(c, p, fKey, f)
		}
	})
}

func pluginRenderSettingLabel(c *ui.Context, f plugin.SettingField) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		rawText(c, pluginFirstNonEmpty(f.Label, f.Key)).FontSize(13).FontWeight(500).TextColor(pal.text)
		if badge := strings.TrimSpace(f.Badge); badge != "" {
			ui.Box(c).Padding(2, 6).Radius(5).Background(pal.accent.Alpha(0.14)).Children(func() {
				rawText(c, badge).FontSize(10.5).FontWeight(600).TextColor(pal.accent).SingleLine()
			})
		}
	})
	if strings.TrimSpace(f.Description) != "" {
		rawText(c, f.Description).FontSize(11.5).LineHeight(1.4).TextColor(pal.muted)
	}
}

func (a *app) pluginRenderSettingField(c *ui.Context, p *pluginApp, fKey string, f plugin.SettingField) {
	actionID := pluginFirstNonEmpty(f.ActionID, f.Key)
	kind := strings.ToLower(strings.TrimSpace(f.Kind))

	switch kind {
	case plugin.SettingKindToggle:
		ui.Row(c.Key(fKey)).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				pluginRenderSettingLabel(c, f)
			})
			val := f.BoolValue
			if ui.Switch(c.Key(fKey+"-sw"), &val).Label(rawStr(pluginFirstNonEmpty(f.Label, f.Key) + tl("开关"))).
				Disabled(p.settings.busy).Changed() {
				a.pluginCallSettingAction(p, actionID, map[string]string{
					"key":   f.Key,
					"value": strconv.FormatBool(val),
				})
			}
		})

	case plugin.SettingKindSelect:
		ui.Column(c.Key(fKey)).Gap(8).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				pluginRenderSettingLabel(c, f)
			})
			ui.Row(c.Key(fKey + "-opts")).Gap(6).Wrap().Children(func() {
				for oi, opt := range f.Options {
					selected := opt.Value == f.Value
					optLabel := pluginFirstNonEmpty(opt.Label, opt.Value)
					b := ui.ButtonBase(c.Key(fKey + "-opt-" + strconv.Itoa(oi))).Height(28).PaddingX(11).Radius(8).
						Center().FocusRing(false).Disabled(p.settings.busy).Label(rawStr(optLabel))
					if selected {
						b.Background(pal.accent).Border(1, pal.accent)
					} else {
						b.Background(onOff(b.Hovered(), pal.press, pal.raised)).Border(1, pal.hairline)
					}
					b.Children(func() {
						rawText(c, optLabel).FontSize(12).FontWeight(onOff(selected, 600, 500)).
							TextColor(onOff(selected, white, pal.text)).SingleLine()
					})
					if b.Clicked() && !selected {
						a.pluginCallSettingAction(p, actionID, map[string]string{
							"key":   f.Key,
							"value": opt.Value,
						})
					}
				}
			})
		})

	case plugin.SettingKindText:
		if p.settings.drafts == nil {
			p.settings.drafts = map[string]string{}
		}
		if p.settings.boxes == nil {
			p.settings.boxes = map[string]ui.Handle{}
		}
		draft, hasDraft := p.settings.drafts[f.Key]
		if !hasDraft {
			draft = f.Value
		}
		box := p.settings.boxes[f.Key]
		ui.Column(c.Key(fKey)).Gap(6).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				pluginRenderSettingLabel(c, f)
			})
			ui.Row(c.Key(fKey + "-row")).Gap(8).AlignItems(ui.Center).Children(func() {
				focused := c.Focused(box)
				submitted := false
				ui.Row(c.Key(fKey+"-wrap")).Grow(1).MinWidth(0).Height(34).PaddingX(10).Radius(8).AlignItems(ui.Center).
					Background(pal.searchTint).Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
					in := ui.TextInputBase(c.Key(fKey+"-in"), &draft).Bind(&box).Grow(1).MinWidth(0).
						Placeholder(rawStr(f.Placeholder)).FontSize(12.5).Label(rawStr(pluginFirstNonEmpty(f.Label, f.Key)))
					submitted = in.Submitted()
				})
				p.settings.drafts[f.Key] = draft
				p.settings.boxes[f.Key] = box

				btnLbl := strings.TrimSpace(f.ButtonLabel)
				if btnLbl == "" {
					btnLbl = tl("保存")
				} else {
					btnLbl = rawStr(btnLbl)
				}
				saveBtn := ui.ButtonBase(c.Key(fKey + "-submit")).Height(34).PaddingX(14).Radius(8).Center().
					FocusRing(false).Disabled(p.settings.busy).Label(rawStr(btnLbl))
				saveBtn.Background(onOff(saveBtn.Hovered(), pal.accent.Alpha(0.88), pal.accent))
				saveBtn.Children(func() {
					rawText(c, btnLbl).FontSize(12.5).FontWeight(600).TextColor(white).SingleLine()
				})
				if (submitted || saveBtn.Clicked()) && !p.settings.busy {
					a.pluginCallSettingAction(p, actionID, map[string]string{
						"key":   f.Key,
						"value": draft,
					})
				}
			})
		})

	case plugin.SettingKindPassword:
		if p.settings.drafts == nil {
			p.settings.drafts = map[string]string{}
		}
		if p.settings.boxes == nil {
			p.settings.boxes = map[string]ui.Handle{}
		}
		draft := p.settings.drafts[f.Key]
		box := p.settings.boxes[f.Key]
		placeholder := strings.TrimSpace(f.Placeholder)
		if f.HasSecret && draft == "" {
			placeholder = pluginFirstNonEmpty(f.Placeholder, tl("已保存密钥（留空保持不变）"))
		}
		ui.Column(c.Key(fKey)).Gap(6).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				pluginRenderSettingLabel(c, f)
			})
			ui.Row(c.Key(fKey + "-row")).Gap(8).AlignItems(ui.Center).Children(func() {
				focused := c.Focused(box)
				submitted := false
				ui.Row(c.Key(fKey+"-wrap")).Grow(1).MinWidth(0).Height(34).PaddingX(10).Radius(8).AlignItems(ui.Center).
					Background(pal.searchTint).Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).Children(func() {
					in := ui.TextInputBase(c.Key(fKey+"-in"), &draft).Bind(&box).Grow(1).MinWidth(0).
						Password().Placeholder(rawStr(placeholder)).FontSize(12.5).
						Label(rawStr(pluginFirstNonEmpty(f.Label, f.Key)))
					submitted = in.Submitted()
				})
				p.settings.drafts[f.Key] = draft
				p.settings.boxes[f.Key] = box

				btnLbl := strings.TrimSpace(f.ButtonLabel)
				if btnLbl == "" {
					btnLbl = tl("保存")
				} else {
					btnLbl = rawStr(btnLbl)
				}
				saveBtn := ui.ButtonBase(c.Key(fKey + "-submit")).Height(34).PaddingX(14).Radius(8).Center().
					FocusRing(false).Disabled(p.settings.busy).Label(rawStr(btnLbl))
				saveBtn.Background(onOff(saveBtn.Hovered(), pal.accent.Alpha(0.88), pal.accent))
				saveBtn.Children(func() {
					rawText(c, btnLbl).FontSize(12.5).FontWeight(600).TextColor(white).SingleLine()
				})
				if (submitted || saveBtn.Clicked()) && !p.settings.busy {
					a.pluginCallSettingAction(p, actionID, map[string]string{
						"key":   f.Key,
						"value": draft,
					})
				}
			})
		})

	case plugin.SettingKindButton:
		ui.Row(c.Key(fKey)).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				pluginRenderSettingLabel(c, f)
			})
			btnLbl := strings.TrimSpace(f.ButtonLabel)
			if btnLbl == "" {
				btnLbl = pluginFirstNonEmpty(f.Label, tl("执行"))
			}
			btn := ui.ButtonBase(c.Key(fKey + "-btn")).Height(30).PaddingX(12).Radius(8).Center().
				FocusRing(false).Disabled(p.settings.busy).Label(rawStr(btnLbl))
			btn.Background(onOff(btn.Hovered(), pal.accent.Alpha(0.22), pal.accent.Alpha(0.14))).
				Border(1, pal.accent.Alpha(0.35))
			btn.Children(func() {
				rawText(c, btnLbl).FontSize(12.5).FontWeight(600).TextColor(pal.accent).SingleLine()
			})
			if btn.Clicked() {
				payload := p.settings.fullDraftPayload(f.Key)
				a.pluginCallSettingAction(p, actionID, payload)
			}
		})

	case plugin.SettingKindList:
		ui.Column(c.Key(fKey)).Gap(8).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				pluginRenderSettingLabel(c, f)
			})
			if len(f.Items) == 0 {
				ui.Text(c, tl("暂无条目")).FontSize(12).TextColor(pal.muted)
				return
			}
			ui.Column(c.Key(fKey+"-items")).Radius(10).Background(pal.raised).Border(1, pal.hairline).Clip().Children(func() {
				for ii, item := range f.Items {
					if ii > 0 {
						ui.Box(c).Height(1).Background(pal.hairline)
					}
					itemKey := fKey + "-item-" + pluginFirstNonEmpty(item.ID, strconv.Itoa(ii))
					ui.Row(c.Key(itemKey)).Padding(9, 12).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								rawText(c, pluginFirstNonEmpty(item.Title, item.ID)).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine()
								if strings.TrimSpace(item.Badge) != "" {
									ui.Box(c).Padding(2, 6).Radius(5).Background(pal.accent.Alpha(0.14)).Children(func() {
										rawText(c, item.Badge).FontSize(10.5).FontWeight(600).TextColor(pal.accent).SingleLine()
									})
								}
							})
							if strings.TrimSpace(item.Subtitle) != "" {
								rawText(c, item.Subtitle).FontSize(11.5).TextColor(pal.muted).SingleLine()
							}
						})
						if item.HasToggle {
							enabled := item.Enabled
							if ui.Switch(c.Key(itemKey+"-sw"), &enabled).Label(rawStr(pluginFirstNonEmpty(item.Title, item.ID) + tl("开关"))).
								Disabled(p.settings.busy).Changed() {
								a.pluginCallSettingAction(p, actionID, map[string]string{
									"key":     f.Key,
									"item_id": item.ID,
									"op":      "toggle",
									"enabled": strconv.FormatBool(enabled),
								})
							}
						}
						if item.Removable {
							if ui.Button(c.Key(itemKey+"-rm"), tl("移除")).Disabled(p.settings.busy).Clicked() {
								a.pluginCallSettingAction(p, actionID, map[string]string{
									"key":     f.Key,
									"item_id": item.ID,
									"op":      "remove",
								})
							}
						}
					})
				}
			})
		})
	}
}
