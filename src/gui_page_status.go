//go:build windows && nativegui

package main

import (
	"fmt"
	"image"
	"image/color"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

// ============================================================================
// TAB 1: Status & Telemetry
// ============================================================================

func renderStatusPage(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette) layout.Dimensions {
	st.mu.Lock()
	s := st.st
	busy := st.busy
	busyAct := st.busyAct
	actionMsg := st.statusActionMsg
	actionAt := st.statusActionAt
	st.mu.Unlock()

	showUAC := runtime.GOOS == "windows" && !isElevated()

	return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(20), Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		widgets := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return renderPageHeader(gtx, th, pal, "Состояние", "Телеметрия и управление службой", func(gtx layout.Context) layout.Dimensions {
					return renderStatusIndicator(gtx, th, pal, s.Running, s.Redirector)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				if !showUAC {
					return layout.Dimensions{}
				}
				return renderElevationInfoBar(st, gtx, th, pal)
			},
			func(gtx layout.Context) layout.Dimensions {
				if s.Running || s.PortError == "" {
					return layout.Dimensions{}
				}
				return renderMessageBanner(gtx, th, pal, "Ошибка: "+s.PortError)
			},
			func(gtx layout.Context) layout.Dimensions {
				if actionMsg == "" || time.Since(actionAt) >= 6*time.Second {
					return layout.Dimensions{}
				}
				if !s.Running && s.PortError != "" && strings.Contains(actionMsg, s.PortError) {
					return layout.Dimensions{}
				}
				return renderMessageBanner(gtx, th, pal, actionMsg)
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderHeroCard(st, gtx, th, pal, s, busy, busyAct, showUAC)
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Spacer{Height: unit.Dp(16)}.Layout(gtx)
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderDCMatrixCard(gtx, th, pal, s)
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Spacer{Height: unit.Dp(16)}.Layout(gtx)
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderGroupedCard(gtx, pal, []layout.Widget{
					func(gtx layout.Context) layout.Dimensions {
						btnGtx := gtx
						if busy {
							btnGtx = gtx.Disabled()
						}
						return renderSettingsRow(gtx, th, pal, iconReset, "Сброс сети", "Восстановить стек TCP/IP и очистить кэш DNS Windows", "", func(gtx layout.Context) layout.Dimensions {
							text := "Сбросить сеть"
							if busy && busyAct == "reset" {
								text = "Сброс…"
							}
							return renderStandardButton(btnGtx, th, pal, &st.statusResetBtn, text)
						})
					},
				})
			},
		}

		return st.contentList.Layout(gtx, len(widgets), func(gtx layout.Context, i int) layout.Dimensions {
			return widgets[i](gtx)
		})
	})
}

func renderStatusIndicator(gtx layout.Context, th *material.Theme, pal guiPalette, running, redirector bool) layout.Dimensions {
	dotCol := pal.error
	text := "Стоп"
	if running && redirector {
		dotCol = pal.success
		text = "WinDivert"
	} else if running {
		dotCol = pal.accent
		text = "WSS"
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			px := gtx.Dp(unit.Dp(8))
			fillDot(gtx.Ops, dotCol, float32(px)/2, float32(px)/2, float32(px)/2)
			return layout.Dimensions{Size: image.Pt(px, px)}
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := typeBody(th, pal.textSecondary, text)
			lbl.Font.Weight = font.SemiBold
			return lbl.Layout(gtx)
		}),
	)
}

func renderElevationInfoBar(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette) layout.Dimensions {
	return layout.Inset{Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return fluentCard(gtx, pal.warningBg, color.NRGBA{}, radiusCard, func(gtx layout.Context) layout.Dimensions {
			return layout.Stack{}.Layout(gtx,
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					barW := gtx.Dp(unit.Dp(3))
					rr := clip.RRect{
						Rect: image.Rectangle{Max: image.Pt(barW, gtx.Constraints.Min.Y)},
						NW:   gtx.Dp(unit.Dp(radiusCard)),
						SW:   gtx.Dp(unit.Dp(radiusCard)),
					}
					paint.FillShape(gtx.Ops, pal.warning, rr.Op(gtx.Ops))
					return layout.Dimensions{}
				}),
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderVectorIcon(gtx, unit.Dp(18), pal.warning, iconWarn)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return typeBodyStrong(th, pal, "Нужны права администратора").Layout(gtx)
									}),
									layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return typeCaption(th, pal.textSecondary, "Для системного перехвата WinDivert").Layout(gtx)
									}),
								)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderAccentButton(gtx, th, pal, &st.heroElevateBtn, "Перезапустить с UAC")
							}),
						)
					})
				}),
			)
		})
	})
}

func renderHeroCard(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette, s Status, busy bool, busyAct string, showUAC bool) layout.Dimensions {
	port := strconv.Itoa(s.Port)
	if s.Port <= 0 {
		port = strconv.Itoa(defaultPort)
	}
	sub := fmt.Sprintf("Порт %s · Остановлена", port)
	stateText := "Служба остановлена"
	stateColor := pal.textTertiary
	if s.Running {
		stateText = "Служба активна"
		stateColor = pal.accent
		if s.Redirector {
			sub = fmt.Sprintf("Порт %s · WinDivert", port)
		} else {
			sub = fmt.Sprintf("Порт %s · Ручной прокси", port)
		}
	}

	pop := s.LastCFPoP
	if pop == "" {
		pop = "—"
	}
	type metricItem struct {
		label string
		val   string
	}
	row1 := []metricItem{
		{label: "Сессии", val: strconv.FormatInt(s.Active, 10)},
		{label: "WS-сессии", val: strconv.FormatInt(s.WS, 10)},
		{label: "Память RSS", val: formatBytes(s.MemNowBytes)},
	}
	row2 := []metricItem{
		{label: "Время работы", val: formatUptime(s.Uptime)},
		{label: "Трафик", val: "↑" + formatBytes(s.TrafficUpBytes) + "  ↓" + formatBytes(s.TrafficDownBytes)},
		{label: "CF PoP", val: pop},
	}

	renderMetricRow := func(gtx layout.Context, items []metricItem) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(items)*2)
		for i, m := range items {
			if i > 0 {
				children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout))
			}
			item := m
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return fluentCard(gtx, pal.subTileBg, color.NRGBA{}, radiusControl, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return typeCaption(th, pal.textTertiary, item.label).Layout(gtx)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return typeMetric(th, pal.textPrimary, unit.Sp(14), item.val).Layout(gtx)
							}),
						)
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
	}

	return fluentCard(gtx, pal.cardBg, color.NRGBA{}, radiusCard, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return typeSubtitle(th, stateColor, stateText).Layout(gtx)
								}),
								layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return typeBody(th, pal.textSecondary, sub).Layout(gtx)
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							btnGtx := gtx
							if busy {
								btnGtx = gtx.Disabled()
							}
							if s.Running {
								text := "Остановить"
								if busy && busyAct == "toggle" {
									text = "Остановка…"
								}
								return renderDangerButton(btnGtx, th, pal, &st.heroToggleBtn, text)
							}
							text := "Запустить"
							if busy && busyAct == "toggle" {
								text = "Запуск…"
							}
							// Keep a single primary accent button visible per screen when UAC InfoBar is shown.
							if showUAC {
								return renderStandardButton(btnGtx, th, pal, &st.heroToggleBtn, text)
							}
							return renderAccentButton(btnGtx, th, pal, &st.heroToggleBtn, text)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							btnGtx := gtx
							if busy {
								btnGtx = gtx.Disabled()
							}
							restartText := "Перезапустить"
							if busy && busyAct == "restart" {
								restartText = "Перезапуск…"
							}
							return renderStandardButton(btnGtx, th, pal, &st.heroRestartBtn, restartText)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderMetricRow(gtx, row1)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderMetricRow(gtx, row2)
				}),
			)
		})
	})
}

func renderDCMatrixCard(gtx layout.Context, th *material.Theme, pal guiPalette, s Status) layout.Dimensions {
	type dcEntry struct {
		key   string
		title string
		city  string
	}
	rows := [][]dcEntry{
		{
			{key: "1", title: "DC1", city: "Майами"},
			{key: "2", title: "DC2", city: "Амстердам"},
			{key: "3", title: "DC3", city: "Майами"},
		},
		{
			{key: "4", title: "DC4", city: "Амстердам"},
			{key: "5", title: "DC5", city: "Сингапур"},
			{key: "203", title: "CDN203", city: "Медиа-кэш"},
		},
	}

	renderDCRow := func(gtx layout.Context, entries []dcEntry) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(entries)*2)
		for i, entry := range entries {
			if i > 0 {
				children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout))
			}
			e := entry
			count := s.DC[e.key]
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return fluentCard(gtx, pal.subTileBg, color.NRGBA{}, radiusControl, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := typeBodyStrong(th, pal, e.title)
										lbl.Color = pal.accent
										return lbl.Layout(gtx)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return typeCaption(th, pal.textTertiary, e.city).Layout(gtx)
									}),
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								valCol := pal.textTertiary
								if count > 0 {
									valCol = pal.success
								}
								return typeMetric(th, valCol, unit.Sp(20), strconv.Itoa(count)).Layout(gtx)
							}),
						)
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
	}

	return fluentCard(gtx, pal.cardBg, color.NRGBA{}, radiusCard, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return typeBodyStrong(th, pal, "Датацентры Telegram").Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderDCRow(gtx, rows[0])
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderDCRow(gtx, rows[1])
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderMetaPair(gtx, th, pal, "Пул WSS", strconv.Itoa(s.PoolSize))
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(20)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderMetaPair(gtx, th, pal, "Попадания", strconv.FormatInt(s.PoolHits, 10))
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(20)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderMetaPair(gtx, th, pal, "Сбои", strconv.FormatInt(s.Fail, 10))
						}),
					)
				}),
			)
		})
	})
}

func renderMetaPair(gtx layout.Context, th *material.Theme, pal guiPalette, label, val string) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return typeBody(th, pal.textTertiary, label+" ").Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return typeMetric(th, pal.textPrimary, unit.Sp(14), val).Layout(gtx)
		}),
	)
}
