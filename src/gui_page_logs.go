//go:build windows && nativegui

package main

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

// ============================================================================
// TAB 2: Logs (Selectable, Copyable, Filterable)
// ============================================================================

func containsDCToken(lower string) bool {
	for _, tok := range []string{"dc1", "dc2", "dc3", "dc4", "dc5", "dc203", "cdn203"} {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

func classifyLogLevel(line string) logLineLevel {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "fatal") {
		return logLevelError
	}
	if strings.Contains(lower, "active") || strings.Contains(lower, "started") || strings.Contains(lower, "listening") {
		return logLevelSuccess
	}
	if strings.Contains(lower, "wss") || containsDCToken(lower) {
		return logLevelWSS
	}
	return logLevelNormal
}

func classifyLogLineColor(line string) color.NRGBA {
	switch classifyLogLevel(line) {
	case logLevelError:
		return colError
	case logLevelSuccess:
		return colSuccess
	case logLevelWSS:
		return colAccent
	default:
		return colTextSecondary
	}
}

func filterLogLines(raw string, mode logFilterMode) (joined string, total, errCount, wssCount int) {
	trimmed := strings.TrimRight(raw, "\r\n")
	if trimmed == "" {
		return "", 0, 0, 0
	}
	lines := strings.Split(trimmed, "\n")
	total = len(lines)
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		lvl := classifyLogLevel(line)
		if lvl == logLevelError {
			errCount++
		}
		if lvl == logLevelWSS {
			wssCount++
		}
		switch mode {
		case logFilterErrors:
			if lvl == logLevelError {
				kept = append(kept, line)
			}
		case logFilterWSS:
			if lvl == logLevelWSS {
				kept = append(kept, line)
			}
		default:
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n"), total, errCount, wssCount
}

func renderLogsPage(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette) layout.Dimensions {
	st.mu.Lock()
	logText := st.st.Log
	filter := st.logFilter
	actionMsg := st.statusActionMsg
	actionAt := st.statusActionAt
	if logText != st.cachedLogText || filter != st.cachedLogFilter {
		joined, total, errCnt, wssCnt := filterLogLines(logText, filter)
		st.cachedLogText = logText
		st.cachedLogFilter = filter
		st.cachedLogCount = total
		st.cachedErrCount = errCnt
		st.cachedWSSCount = wssCnt
		if joined != st.cachedLogJoined {
			st.cachedLogJoined = joined
			display := joined
			if display == "" {
				if total == 0 {
					display = "Журнал пуст"
				} else {
					display = "Нет записей для выбранного фильтра"
				}
			}
			st.cachedLogSel.SetText(display)
		}
	}
	lineCount := st.cachedLogCount
	errCount := st.cachedErrCount
	wssCount := st.cachedWSSCount
	canCopy := st.cachedLogJoined != ""
	st.mu.Unlock()

	textCol := pal.textSecondary
	switch filter {
	case logFilterErrors:
		textCol = pal.error
	case logFilterWSS:
		textCol = pal.accent
	}

	return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(20), Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPageHeader(gtx, th, pal, "Журналы", fmt.Sprintf("События службы · %d строк (можно выделить и Ctrl+C)", lineCount), func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							btnGtx := gtx
							if !canCopy {
								btnGtx = gtx.Disabled()
							}
							return renderStandardButton(btnGtx, th, pal, &st.copyLogsBtn, "Копировать всё")
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderDangerButton(gtx, th, pal, &st.clearLogsBtn, "Очистить")
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if actionMsg == "" || time.Since(actionAt) >= 4*time.Second || !strings.Contains(actionMsg, "Логи") {
					return layout.Dimensions{}
				}
				return renderMessageBanner(gtx, th, pal, actionMsg)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderSegmentOption(gtx, th, pal, &st.logFilterAllBtn, fmt.Sprintf("Все (%d)", lineCount), filter == logFilterAll)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderSegmentOption(gtx, th, pal, &st.logFilterErrBtn, fmt.Sprintf("Ошибки (%d)", errCount), filter == logFilterErrors)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderSegmentOption(gtx, th, pal, &st.logFilterWSSBtn, fmt.Sprintf("WSS (%d)", wssCount), filter == logFilterWSS)
						}),
					)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return fluentCard(gtx, pal.terminalBg, color.NRGBA{}, radiusCard, func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return st.logsList.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
							lbl := material.Label(th, unit.Sp(12), st.cachedLogSel.Text())
							lbl.Color = textCol
							lbl.Font.Typeface = fontMono
							lbl.State = &st.cachedLogSel
							return lbl.Layout(gtx)
						})
					})
				})
			}),
		)
	})
}
