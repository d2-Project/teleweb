//go:build windows && nativegui

package main

import (
	"fmt"
	"image"
	"image/color"
	"runtime"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// ============================================================================
// TAB 3: Settings (MS Guidelines for App Settings + Instant Toggles)
// ============================================================================

func renderSectionLabel(gtx layout.Context, th *material.Theme, pal guiPalette, text string, topPad unit.Dp) layout.Dimensions {
	return layout.Inset{Top: topPad, Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return typeBodyStrong(th, pal, text).Layout(gtx)
	})
}

func renderExpanderHeader(gtx layout.Context, th *material.Theme, pal guiPalette, btn *widget.Clickable, icon guiIcon, title, subtitle string, expanded bool) layout.Dimensions {
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp(title).Add(gtx.Ops)
		bg := color.NRGBA{}
		if btn.Pressed() {
			bg = pal.controlPressed
		} else if btn.Hovered() {
			bg = pal.controlHover
		}
		chev := iconChevronRight
		if expanded {
			chev = iconChevronDown
		}
		return layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				if bg.A > 0 {
					paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(unit.Dp(radiusCard))).Op(gtx.Ops))
				}
				if gtx.Focused(btn) {
					drawFocusRing(gtx, pal, gtx.Constraints.Min, radiusCard)
				}
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return renderSettingsRow(gtx, th, pal, icon, title, subtitle, "", func(gtx layout.Context) layout.Dimensions {
					return renderVectorIcon(gtx, unit.Dp(16), pal.textSecondary, chev)
				})
			}),
		)
	})
}

func renderSettingsPage(w *app.Window, st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette) layout.Dimensions {
	st.mu.Lock()
	busy := st.busy
	busyAct := st.busyAct
	saveMsg := st.saveMsg
	saveMsgTime := st.saveMsgTime
	currentPool := st.poolSize
	currentTLSEvasion := st.tlsEvasionMode
	if currentTLSEvasion == "" {
		currentTLSEvasion = tlsEvasionModeAuto
	}
	themeMode := st.themeMode
	advOpen := st.advancedExpanded
	aboutOpen := st.aboutExpanded
	var dirty bool
	if advOpen {
		dirty = isTextConfigDirty(
			st.edCustomDomain.Text(), st.edCustomWorker.Text(), st.edDCOverrides.Text(),
			st.savedDomain, st.savedWorker, st.savedDCOverrides,
		)
	}
	inFlightCFPriority := st.settingInFlight["cf_priority"]
	inFlightCFBalance := st.settingInFlight["cf_balance"]
	inFlightDoH := st.settingInFlight["doh"]
	inFlightH2Media := st.settingInFlight["h2_media"]
	inFlightZoneSNI := st.settingInFlight["zone_sni"]
	inFlightDC203 := st.settingInFlight["dc203_direct"]
	inFlightMediaQueue := st.settingInFlight["media_queue"]
	inFlightMediaDirectDNS := st.settingInFlight["media_direct_dns"]
	inFlightForceTestDC := st.settingInFlight["force_test_dc"]
	inFlightPoolSize := st.settingInFlight["pool_size"]
	inFlightTLSEvasion := st.settingInFlight["tls_evasion"]
	st.mu.Unlock()

	primaryRows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swCFPriority, "cf_priority", inFlightCFPriority, iconShield, "Форсировать Cloudflare", "Приоритет WSS для всех DC Telegram", "")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swCFBalance, "cf_balance", inFlightCFBalance, iconGlobe, "Балансировка доменов", "Распределение подключений по пулу фронтов", "")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swDoH, "doh", inFlightDoH, iconGlobe, "Защищённый DNS (Multi-DoH)", "Параллельные запросы через DoH-резолверы", "")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swH2Media, "h2_media", inFlightH2Media, iconPlay, "HTTP/2 для медиа", "Мультиплексирование загрузки фото и видео", "")
		},
	}

	advancedRows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return renderExpanderHeader(gtx, th, pal, &st.advancedExpBtn, iconSettings, "Дополнительно и эксперименты", "SNI, CDN203, очередь медиа, пул WSS, обход DPI и ручные адреса", advOpen)
		},
	}
	if advOpen {
		advancedRows = append(advancedRows,
			func(gtx layout.Context) layout.Dimensions {
				return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swZoneSNI, "zone_sni", inFlightZoneSNI, iconShield, "Скрывать kws в SNI", "Корневой домен фронта в TLS SNI", "")
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swDC203, "dc203_direct", inFlightDC203, iconActivity, "Прямой TCP для CDN203", "Маршрут без WSS для медиа-кэша Telegram", "")
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swMediaQueue, "media_queue", inFlightMediaQueue, iconPlay, "Очередь медиа", "От 3 до 5 активных сессий, ожидание до 5 с", "Эксперимент")
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swMediaDirectDNS, "media_direct_dns", inFlightMediaDirectDNS, iconGlobe, "Прямой WSS для медиа через DNS", "DNS увидит имя узла Telegram", "Эксперимент")
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderSettingsToggleRow(w, st, gtx, th, pal, &st.swForceTestDC, "force_test_dc", inFlightForceTestDC, iconInfo, "Тестовые датацентры", "Перехват Test DC для отладки (только DC1–DC3)", "Отладка")
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderPoolSegmentedRow(st, gtx, th, pal, currentPool, inFlightPoolSize)
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderTLSEvasionSegmentedRow(st, gtx, th, pal, currentTLSEvasion, inFlightTLSEvasion)
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderTextInputRow(gtx, th, pal, &st.edCustomDomain, "my-front.example.com", "Cloudflare-домен", "Свой SNI / Host для фронтинга")
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderTextInputRow(gtx, th, pal, &st.edCustomWorker, "edge.user.workers.dev", "Cloudflare Worker", "Свой шлюз для WSS-релея")
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderTextInputRow(gtx, th, pal, &st.edDCOverrides, "1:149.154.175.50, 2:149.154.167.220", "Ручные IP для DC", "Переопределение адресов датацентров")
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							msg := "Текстовые адреса применяются по кнопке или Ctrl+S"
							col := pal.textTertiary
							if dirty {
								msg = "Есть несохранённые изменения адресов"
								col = pal.warning
							}
							return typeCaption(th, col, msg).Layout(gtx)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							btnGtx := gtx
							if !dirty || busy {
								btnGtx = gtx.Disabled()
							}
							return renderStandardButton(btnGtx, th, pal, &st.revertTextBtn, "Отменить")
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							btnGtx := gtx
							if !dirty || busy {
								btnGtx = gtx.Disabled()
							}
							label := "Применить"
							if busy && busyAct == "save_text" {
								label = "Сохранение…"
							}
							return renderAccentButton(btnGtx, th, pal, &st.applyTextBtn, label)
						}),
					)
				})
			},
		)
	}

	aboutRows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return renderExpanderHeader(gtx, th, pal, &st.aboutExpBtn, iconInfo, "О программе", fmt.Sprintf("TeleWEB %s · %s/%s", appVersion, runtime.GOOS, runtime.GOARCH), aboutOpen)
		},
	}
	if aboutOpen {
		aboutRows = append(aboutRows,
			func(gtx layout.Context) layout.Dimensions {
				return renderSettingsRow(gtx, th, pal, iconInfo, "Среда выполнения", runtimeVersion(), "", func(gtx layout.Context) layout.Dimensions {
					return typeMetric(th, pal.textSecondary, unit.Sp(12), appVersion).Layout(gtx)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderStandardButton(gtx, th, pal, &st.githubBtn, "Репозиторий GitHub")
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderStandardButton(gtx, th, pal, &st.issuesBtn, "Сообщить о проблеме")
						}),
					)
				})
			},
		)
	}

	return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(20), Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		maxPx := gtx.Dp(unit.Dp(settingsMaxDp))
		if gtx.Constraints.Max.X > maxPx && gtx.Metric.PxPerDp > 0 {
			side := (gtx.Constraints.Max.X - maxPx) / 2
			return layout.Inset{Left: unit.Dp(float32(side) / gtx.Metric.PxPerDp), Right: unit.Dp(float32(side) / gtx.Metric.PxPerDp)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return renderSettingsList(st, gtx, th, pal, themeMode, primaryRows, advancedRows, aboutRows, saveMsg, saveMsgTime)
			})
		}
		return renderSettingsList(st, gtx, th, pal, themeMode, primaryRows, advancedRows, aboutRows, saveMsg, saveMsgTime)
	})
}

func renderSettingsList(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette, themeMode string, primaryRows, advancedRows, aboutRows []layout.Widget, saveMsg string, saveMsgTime time.Time) layout.Dimensions {
	items := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return renderPageHeader(gtx, th, pal, "Настройки", "Переключатели применяются сразу", nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			if saveMsg == "" || time.Since(saveMsgTime) >= 4*time.Second {
				return layout.Dimensions{}
			}
			return renderMessageBanner(gtx, th, pal, saveMsg)
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSectionLabel(gtx, th, pal, "Внешний вид", 0)
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderGroupedCard(gtx, pal, []layout.Widget{
				func(gtx layout.Context) layout.Dimensions {
					return renderSettingsRow(gtx, th, pal, iconStatus, "Тема оформления", "High Contrast Windows применяется автоматически", "", func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderSegmentOption(gtx, th, pal, &st.themeBtnSystem, "Системная", themeMode == guiThemeSystem)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderSegmentOption(gtx, th, pal, &st.themeBtnDark, "Тёмная", themeMode == guiThemeDark)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderSegmentOption(gtx, th, pal, &st.themeBtnLight, "Светлая", themeMode == guiThemeLight)
							}),
						)
					})
				},
				func(gtx layout.Context) layout.Dimensions {
					return renderSettingsRow(gtx, th, pal, iconSettings, "Цвета Windows", "Открыть системный раздел персонализации", "", func(gtx layout.Context) layout.Dimensions {
						return renderStandardButton(gtx, th, pal, &st.winColorsBtn, "Параметры цвета")
					})
				},
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSectionLabel(gtx, th, pal, "Основные", 16)
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderGroupedCard(gtx, pal, primaryRows)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Spacer{Height: unit.Dp(16)}.Layout(gtx)
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderGroupedCard(gtx, pal, advancedRows)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Spacer{Height: unit.Dp(16)}.Layout(gtx)
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderGroupedCard(gtx, pal, aboutRows)
		},
	}

	return st.contentList.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
		return items[i](gtx)
	})
}

func renderTextInputRow(gtx layout.Context, th *material.Theme, pal guiPalette, ed *widget.Editor, hint, title, subtitle string) layout.Dimensions {
	return renderSettingsRow(gtx, th, pal, iconGlobe, title, subtitle, "", func(gtx layout.Context) layout.Dimensions {
		w := gtx.Dp(unit.Dp(260))
		gtx.Constraints.Min.X = w
		gtx.Constraints.Max.X = w
		stroke := pal.controlStroke
		if gtx.Focused(ed) {
			stroke = pal.accent
		}
		return fluentCard(gtx, pal.controlBg, stroke, radiusControl, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				editor := material.Editor(th, ed, hint)
				editor.Color = pal.textPrimary
				editor.HintColor = pal.textTertiary
				editor.Font.Typeface = fontSegoe
				editor.TextSize = unit.Sp(13)
				return editor.Layout(gtx)
			})
		})
	})
}

func renderPoolSegmentedRow(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette, currentPool int, inFlight bool) layout.Dimensions {
	rowGtx := gtx
	if inFlight {
		rowGtx = gtx.Disabled()
	}
	return renderSettingsRow(rowGtx, th, pal, iconActivity, "Пул WSS-сокетов", "Предпрогретые соединения на каждый DC", "", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderSegmentOption(gtx, th, pal, &st.poolBtn0, "0", currentPool == 0)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderSegmentOption(gtx, th, pal, &st.poolBtn1, "1", currentPool == 1)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderSegmentOption(gtx, th, pal, &st.poolBtn2, "2", currentPool == 2)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderSegmentOption(gtx, th, pal, &st.poolBtn4, "4", currentPool == 4)
			}),
		)
	})
}

func renderTLSEvasionSegmentedRow(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette, mode string, inFlight bool) layout.Dimensions {
	rowGtx := gtx
	if inFlight {
		rowGtx = gtx.Disabled()
	}
	return renderSettingsRow(rowGtx, th, pal, iconShield, "Обход DPI (TLS)", "Сегментация ClientHello и SNI при блокировках", "", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderSegmentOption(gtx, th, pal, &st.tlsEvasionBtnAuto, "Авто", mode == tlsEvasionModeAuto)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderSegmentOption(gtx, th, pal, &st.tlsEvasionBtnSplit, "Split", mode == tlsEvasionModeSplit)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderSegmentOption(gtx, th, pal, &st.tlsEvasionBtnAggr, "Агресс.", mode == tlsEvasionModeAggressive)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderSegmentOption(gtx, th, pal, &st.tlsEvasionBtnOff, "Выкл", mode == tlsEvasionModeOff)
			}),
		)
	})
}

func renderSegmentOption(gtx layout.Context, th *material.Theme, pal guiPalette, btn *widget.Clickable, label string, selected bool) layout.Dimensions {
	disabled := !gtx.Enabled()
	bg := pal.controlBg
	stroke := pal.controlStroke
	fg := pal.textSecondary
	if selected {
		bg = pal.accent
		stroke = color.NRGBA{}
		fg = pal.onAccent
	} else if btn.Pressed() && !disabled {
		bg = pal.controlPressed
	} else if btn.Hovered() && !disabled {
		bg = pal.controlHover
		if pal.highContrast {
			fg = pal.onAccent
		}
	}
	if disabled {
		fg = pal.textTertiary
		stroke = pal.divider
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.RadioButton.Add(gtx.Ops)
		semantic.DescriptionOp(label).Add(gtx.Ops)
		if selected {
			semantic.SelectedOp(true).Add(gtx.Ops)
		}
		return layout.Stack{}.Layout(gtx,
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return fluentCard(gtx, bg, stroke, radiusControl, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := typeBody(th, fg, label)
						if selected {
							lbl.Font.Weight = font.SemiBold
						}
						return lbl.Layout(gtx)
					})
				})
			}),
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				if !disabled && gtx.Focused(btn) {
					drawFocusRing(gtx, pal, gtx.Constraints.Min, radiusControl)
				}
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
		)
	})
}
