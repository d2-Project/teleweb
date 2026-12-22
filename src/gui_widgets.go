//go:build windows && nativegui

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

func dpStroke(gtx layout.Context, dp unit.Dp) int {
	px := gtx.Dp(dp)
	if px < 1 {
		return 1
	}
	return px
}

func drawFocusRing(gtx layout.Context, pal guiPalette, size image.Point, radiusDp int) {
	w := float32(dpStroke(gtx, 2))
	r := gtx.Dp(unit.Dp(radiusDp))
	rr := clip.UniformRRect(image.Rectangle{Max: size}, r)
	paint.FillShape(gtx.Ops, pal.focusRing, clip.Stroke{Path: rr.Path(gtx.Ops), Width: w}.Op())
}

// ============================================================================
// NAVIGATION PANE & VECTOR ICONS
// ============================================================================

type guiIcon uint8

const (
	iconStatus guiIcon = iota
	iconLogs
	iconSettings
	iconRefresh
	iconTray
	iconWarn
	iconShield
	iconGlobe
	iconActivity
	iconPlay
	iconChevronRight
	iconChevronDown
	iconInfo
	iconCopy
	iconTrash
	iconReset
)

func decodeAppIconPNG(data []byte) (image.Image, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty icon data")
	}
	return png.Decode(bytes.NewReader(data))
}

func (st *guiState) loadAppIconOp() (paint.ImageOp, bool) {
	st.iconOnce.Do(func() {
		img, err := decodeAppIconPNG(appIconPNG)
		if err != nil {
			logf("gui: decode app icon: %v", err)
			return
		}
		st.iconOp = paint.NewImageOp(img)
		st.iconOK = true
	})
	return st.iconOp, st.iconOK
}

func strokeLine(ops *op.Ops, col color.NRGBA, w float32, a, b f32.Point) {
	var p clip.Path
	p.Begin(ops)
	p.MoveTo(a)
	p.LineTo(b)
	paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
}

func fillDot(ops *op.Ops, col color.NRGBA, cx, cy, r float32) {
	rect := image.Rect(int(math.Round(float64(cx-r))), int(math.Round(float64(cy-r))), int(math.Round(float64(cx+r))), int(math.Round(float64(cy+r))))
	rr := clip.UniformRRect(rect, int(math.Round(float64(r))))
	paint.FillShape(ops, col, rr.Op(ops))
}

func renderVectorIcon(gtx layout.Context, size unit.Dp, col color.NRGBA, kind guiIcon) layout.Dimensions {
	px := gtx.Dp(size)
	s := float32(px)
	w := float32(math.Max(1.4, float64(s)*0.10))
	ops := gtx.Ops

	switch kind {
	case iconStatus:
		pad := s * 0.14
		gap := s * 0.14
		tile := (s - 2*pad - gap) / 2
		rad := int(math.Max(1, float64(tile)*0.28))
		for row := 0; row < 2; row++ {
			for c := 0; c < 2; c++ {
				x := int(math.Round(float64(pad + float32(c)*(tile+gap))))
				y := int(math.Round(float64(pad + float32(row)*(tile+gap))))
				sz := int(math.Round(float64(tile)))
				rect := image.Rect(x, y, x+sz, y+sz)
				if row == 0 && c == 1 {
					paint.FillShape(ops, col, clip.UniformRRect(rect, rad).Op(ops))
				} else {
					paint.FillShape(ops, col, clip.Stroke{Path: clip.UniformRRect(rect, rad).Path(ops), Width: w}.Op())
				}
			}
		}
	case iconSettings:
		ys := [3]float32{0.26, 0.50, 0.74}
		ks := [3]float32{0.34, 0.68, 0.44}
		kr := s * 0.095
		for i := 0; i < 3; i++ {
			y := s * ys[i]
			kx := s * ks[i]
			if kx-kr > s*0.14 {
				strokeLine(ops, col, w, f32.Pt(s*0.14, y), f32.Pt(kx-kr, y))
			}
			if kx+kr < s*0.86 {
				strokeLine(ops, col, w, f32.Pt(kx+kr, y), f32.Pt(s*0.86, y))
			}
			fillDot(ops, col, kx, y, kr)
		}
	case iconLogs:
		rect := image.Rect(int(s*0.18), int(s*0.12), int(s*0.82), int(s*0.88))
		paint.FillShape(ops, col, clip.Stroke{Path: clip.UniformRRect(rect, int(math.Max(1, float64(s)*0.12))).Path(ops), Width: w}.Op())
		strokeLine(ops, col, w, f32.Pt(s*0.32, s*0.34), f32.Pt(s*0.68, s*0.34))
		strokeLine(ops, col, w, f32.Pt(s*0.32, s*0.50), f32.Pt(s*0.68, s*0.50))
		strokeLine(ops, col, w, f32.Pt(s*0.32, s*0.66), f32.Pt(s*0.56, s*0.66))
	case iconRefresh, iconReset:
		cx, cy := s*0.5, s*0.5
		r := s * 0.32
		off := r * 0.7071
		start := f32.Pt(cx+off, cy-off)
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(start)
		p.Arc(f32.Pt(-off, off), f32.Pt(-off, off), 1.55*math.Pi)
		paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
		strokeLine(ops, col, w, start, f32.Pt(start.X-s*0.20, start.Y))
		strokeLine(ops, col, w, start, f32.Pt(start.X, start.Y-s*0.20))
	case iconTray:
		strokeLine(ops, col, w, f32.Pt(s*0.50, s*0.16), f32.Pt(s*0.50, s*0.60))
		strokeLine(ops, col, w, f32.Pt(s*0.32, s*0.44), f32.Pt(s*0.50, s*0.62))
		strokeLine(ops, col, w, f32.Pt(s*0.68, s*0.44), f32.Pt(s*0.50, s*0.62))
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(f32.Pt(s*0.18, s*0.62))
		p.LineTo(f32.Pt(s*0.18, s*0.80))
		p.LineTo(f32.Pt(s*0.82, s*0.80))
		p.LineTo(f32.Pt(s*0.82, s*0.62))
		paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
	case iconWarn:
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(f32.Pt(s*0.50, s*0.14))
		p.LineTo(f32.Pt(s*0.88, s*0.84))
		p.LineTo(f32.Pt(s*0.12, s*0.84))
		p.Close()
		paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
		strokeLine(ops, col, w, f32.Pt(s*0.50, s*0.38), f32.Pt(s*0.50, s*0.60))
		fillDot(ops, col, s*0.50, s*0.72, w*0.55)
	case iconShield:
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(f32.Pt(s*0.50, s*0.12))
		p.LineTo(f32.Pt(s*0.82, s*0.24))
		p.LineTo(f32.Pt(s*0.78, s*0.58))
		p.LineTo(f32.Pt(s*0.50, s*0.88))
		p.LineTo(f32.Pt(s*0.22, s*0.58))
		p.LineTo(f32.Pt(s*0.18, s*0.24))
		p.Close()
		paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
	case iconGlobe:
		r := image.Rect(int(s*0.14), int(s*0.14), int(s*0.86), int(s*0.86))
		paint.FillShape(ops, col, clip.Stroke{Path: clip.Ellipse(r).Path(ops), Width: w}.Op())
		strokeLine(ops, col, w, f32.Pt(s*0.14, s*0.50), f32.Pt(s*0.86, s*0.50))
		strokeLine(ops, col, w, f32.Pt(s*0.50, s*0.14), f32.Pt(s*0.50, s*0.86))
	case iconActivity:
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(f32.Pt(s*0.10, s*0.52))
		p.LineTo(f32.Pt(s*0.28, s*0.52))
		p.LineTo(f32.Pt(s*0.40, s*0.20))
		p.LineTo(f32.Pt(s*0.58, s*0.80))
		p.LineTo(f32.Pt(s*0.72, s*0.44))
		p.LineTo(f32.Pt(s*0.90, s*0.44))
		paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
	case iconPlay:
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(f32.Pt(s*0.28, s*0.18))
		p.LineTo(f32.Pt(s*0.82, s*0.50))
		p.LineTo(f32.Pt(s*0.28, s*0.82))
		p.Close()
		paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
	case iconChevronRight:
		strokeLine(ops, col, w, f32.Pt(s*0.36, s*0.22), f32.Pt(s*0.64, s*0.50))
		strokeLine(ops, col, w, f32.Pt(s*0.64, s*0.50), f32.Pt(s*0.36, s*0.78))
	case iconChevronDown:
		strokeLine(ops, col, w, f32.Pt(s*0.22, s*0.36), f32.Pt(s*0.50, s*0.64))
		strokeLine(ops, col, w, f32.Pt(s*0.50, s*0.64), f32.Pt(s*0.78, s*0.36))
	case iconInfo:
		r := image.Rect(int(s*0.14), int(s*0.14), int(s*0.86), int(s*0.86))
		paint.FillShape(ops, col, clip.Stroke{Path: clip.Ellipse(r).Path(ops), Width: w}.Op())
		fillDot(ops, col, s*0.50, s*0.32, w*0.55)
		strokeLine(ops, col, w, f32.Pt(s*0.50, s*0.46), f32.Pt(s*0.50, s*0.70))
	case iconCopy:
		back := image.Rect(int(s*0.34), int(s*0.16), int(s*0.84), int(s*0.66))
		front := image.Rect(int(s*0.16), int(s*0.34), int(s*0.66), int(s*0.84))
		paint.FillShape(ops, col, clip.Stroke{Path: clip.UniformRRect(back, 2).Path(ops), Width: w}.Op())
		paint.FillShape(ops, col, clip.Stroke{Path: clip.UniformRRect(front, 2).Path(ops), Width: w}.Op())
	case iconTrash:
		strokeLine(ops, col, w, f32.Pt(s*0.18, s*0.28), f32.Pt(s*0.82, s*0.28))
		strokeLine(ops, col, w, f32.Pt(s*0.38, s*0.16), f32.Pt(s*0.62, s*0.16))
		body := image.Rect(int(s*0.26), int(s*0.28), int(s*0.74), int(s*0.86))
		paint.FillShape(ops, col, clip.Stroke{Path: clip.UniformRRect(body, 2).Path(ops), Width: w}.Op())
	}
	return layout.Dimensions{Size: image.Pt(px, px)}
}

func renderNavPane(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette, active guiTab, compact bool) layout.Dimensions {
	paint.FillShape(gtx.Ops, pal.navBg, clip.Rect{Max: gtx.Constraints.Max}.Op())
	padX := unit.Dp(8)
	return layout.Inset{Top: unit.Dp(16), Bottom: unit.Dp(12), Left: padX, Right: padX}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					iconWidget := func(gtx layout.Context) layout.Dimensions {
						if iconOp, ok := st.loadAppIconOp(); ok {
							px := gtx.Dp(unit.Dp(24))
							defer clip.UniformRRect(image.Rect(0, 0, px, px), gtx.Dp(unit.Dp(radiusControl))).Push(gtx.Ops).Pop()
							gtx.Constraints.Min = image.Pt(px, px)
							gtx.Constraints.Max = image.Pt(px, px)
							return widget.Image{Src: iconOp, Fit: widget.Contain}.Layout(gtx)
						}
						px := gtx.Dp(unit.Dp(20))
						fillDot(gtx.Ops, pal.accent, float32(px)/2, float32(px)/2, float32(px)/2)
						return layout.Dimensions{Size: image.Pt(px, px)}
					}
					if compact {
						return iconWidget(gtx)
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(iconWidget),
						layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := typeBodyStrong(th, pal, "TeleWEB")
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return typeCaption(th, pal.textTertiary, "WSS · Windows").Layout(gtx)
								}),
							)
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavItem(gtx, th, pal, &st.tabStatusBtn, iconStatus, "Состояние", active == tabStatus, compact)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavItem(gtx, th, pal, &st.tabLogsBtn, iconLogs, "Журналы", active == tabLogs, compact)
					}),
				)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{}
			}),
			// Footer actions with Settings pinned last per MS Guidelines for App Settings.
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavFooterBtn(gtx, th, pal, &st.refreshBtn, iconRefresh, "Обновить", compact)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavFooterBtn(gtx, th, pal, &st.trayMinimizeBtn, iconTray, "В трей", compact)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavItem(gtx, th, pal, &st.tabSettingsBtn, iconSettings, "Настройки", active == tabSettings, compact)
					}),
				)
			}),
		)
	})
}

func renderCompactTooltip(gtx layout.Context, th *material.Theme, pal guiPalette, label string) {
	m := op.Record(gtx.Ops)
	off := op.Offset(image.Pt(gtx.Constraints.Min.X+gtx.Dp(unit.Dp(8)), 0)).Push(gtx.Ops)
	fluentCard(gtx, pal.cardBg, pal.controlStroke, radiusControl, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return typeCaption(th, pal.textPrimary, label).Layout(gtx)
		})
	})
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}

func renderNavItem(gtx layout.Context, th *material.Theme, pal guiPalette, btn *widget.Clickable, icon guiIcon, label string, selected, compact bool) layout.Dimensions {
	bg := color.NRGBA{}
	fg := pal.textSecondary
	iconCol := pal.textTertiary
	if selected {
		bg = pal.navActive
		fg = pal.textPrimary
		iconCol = pal.accent
		if pal.highContrast {
			fg = pal.onAccent
			iconCol = pal.onAccent
		}
	} else if btn.Pressed() {
		bg = pal.navPressed
	} else if btn.Hovered() {
		bg = pal.navHover
		if pal.highContrast {
			fg = pal.onAccent
			iconCol = pal.onAccent
		}
	}

	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp(label).Add(gtx.Ops)
		if selected {
			semantic.SelectedOp(true).Add(gtx.Ops)
		}
		dims := layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				if bg.A > 0 {
					rr := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(unit.Dp(radiusControl)))
					paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
				}
				if gtx.Focused(btn) {
					drawFocusRing(gtx, pal, gtx.Constraints.Min, radiusControl)
				}
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				if !selected {
					return layout.Dimensions{}
				}
				pillW := gtx.Dp(unit.Dp(3))
				pillH := gtx.Dp(unit.Dp(16))
				pillR := gtx.Dp(unit.Dp(2))
				centerY := (gtx.Constraints.Min.Y - pillH) / 2
				if centerY < 0 {
					centerY = 0
				}
				pillCol := pal.accent
				if pal.highContrast {
					pillCol = pal.onAccent
				}
				rr := clip.UniformRRect(image.Rectangle{
					Min: image.Pt(0, centerY),
					Max: image.Pt(pillW, centerY+pillH),
				}, pillR)
				paint.FillShape(gtx.Ops, pillCol, rr.Op(gtx.Ops))
				return layout.Dimensions{}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				padX := unit.Dp(12)
				if compact {
					padX = unit.Dp(10)
				}
				return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: padX, Right: padX}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if compact {
						return renderVectorIcon(gtx, unit.Dp(18), iconCol, icon)
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderVectorIcon(gtx, unit.Dp(16), iconCol, icon)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := typeBody(th, fg, label)
							if selected {
								lbl.Font.Weight = font.SemiBold
							}
							return lbl.Layout(gtx)
						}),
					)
				})
			}),
		)
		if compact && btn.Hovered() {
			tgtx := gtx
			tgtx.Constraints.Min = dims.Size
			renderCompactTooltip(tgtx, th, pal, label)
		}
		return dims
	})
}

func renderNavFooterBtn(gtx layout.Context, th *material.Theme, pal guiPalette, btn *widget.Clickable, icon guiIcon, label string, compact bool) layout.Dimensions {
	bg := color.NRGBA{}
	fg := pal.textSecondary
	iconCol := pal.textTertiary
	if btn.Pressed() {
		bg = pal.navPressed
	} else if btn.Hovered() {
		bg = pal.navHover
		if pal.highContrast {
			fg = pal.onAccent
			iconCol = pal.onAccent
		}
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp(label).Add(gtx.Ops)
		dims := layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				if bg.A > 0 {
					rr := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(unit.Dp(radiusControl)))
					paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
				}
				if gtx.Focused(btn) {
					drawFocusRing(gtx, pal, gtx.Constraints.Min, radiusControl)
				}
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				padX := unit.Dp(12)
				if compact {
					padX = unit.Dp(10)
				}
				return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: padX, Right: padX}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if compact {
						return renderVectorIcon(gtx, unit.Dp(18), iconCol, icon)
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderVectorIcon(gtx, unit.Dp(16), iconCol, icon)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return typeBody(th, fg, label).Layout(gtx)
						}),
					)
				})
			}),
		)
		if compact && btn.Hovered() {
			tgtx := gtx
			tgtx.Constraints.Min = dims.Size
			renderCompactTooltip(tgtx, th, pal, label)
		}
		return dims
	})
}

// ============================================================================
// TYPOGRAPHY & COMMON CONTROLS (Windows 11 Type Ramp, 4/8dp Radii)
// ============================================================================

func fluentCard(gtx layout.Context, bg, stroke color.NRGBA, radiusDp int, content layout.Widget) layout.Dimensions {
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			rr := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(unit.Dp(radiusDp)))
			paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
			if stroke.A > 0 {
				border := clip.Stroke{
					Path:  rr.Path(gtx.Ops),
					Width: float32(dpStroke(gtx, 1)),
				}.Op()
				paint.FillShape(gtx.Ops, stroke, border)
			}
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(content),
	)
}

func renderInsetDivider(gtx layout.Context, pal guiPalette) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		h := dpStroke(gtx, 1)
		paint.FillShape(gtx.Ops, pal.divider, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
	})
}

func renderStyledButton(gtx layout.Context, th *material.Theme, pal guiPalette, btn *widget.Clickable, text string, bg, hoverBg, pressedBg, stroke, hoverStroke, fg color.NRGBA, weight font.Weight, padX int) layout.Dimensions {
	disabled := !gtx.Enabled()
	if disabled {
		fg = pal.textTertiary
		bg = pal.controlBg
		stroke = pal.divider
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp(text).Add(gtx.Ops)
		if !disabled {
			if btn.Pressed() {
				bg = pressedBg
			} else if btn.Hovered() {
				bg = hoverBg
				stroke = hoverStroke
				if pal.highContrast {
					fg = pal.onAccent
				}
			}
		}
		return layout.Stack{}.Layout(gtx,
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return fluentCard(gtx, bg, stroke, radiusControl, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(padX), Right: unit.Dp(padX)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := typeBody(th, fg, text)
						lbl.Font.Weight = weight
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

func renderAccentButton(gtx layout.Context, th *material.Theme, pal guiPalette, btn *widget.Clickable, text string) layout.Dimensions {
	return renderStyledButton(gtx, th, pal, btn, text, pal.accent, pal.accentHover, pal.accentPressed, color.NRGBA{}, color.NRGBA{}, pal.onAccent, font.SemiBold, 16)
}

func renderStandardButton(gtx layout.Context, th *material.Theme, pal guiPalette, btn *widget.Clickable, text string) layout.Dimensions {
	return renderStyledButton(gtx, th, pal, btn, text, pal.controlBg, pal.controlHover, pal.controlPressed, pal.controlStroke, pal.controlStroke, pal.textPrimary, font.Medium, 16)
}

func renderDangerButton(gtx layout.Context, th *material.Theme, pal guiPalette, btn *widget.Clickable, text string) layout.Dimensions {
	return renderStyledButton(gtx, th, pal, btn, text, pal.errorBg, pal.errorHover, pal.errorPressed, pal.errorStroke, pal.errorStroke, pal.textPrimary, font.SemiBold, 16)
}

func renderPageHeader(gtx layout.Context, th *material.Theme, pal guiPalette, title, subtitle string, rightWidget layout.Widget) layout.Dimensions {
	return layout.Inset{Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := typeTitle(th, pal.textPrimary, title)
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return typeBody(th, pal.textSecondary, subtitle).Layout(gtx)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if rightWidget != nil {
					return rightWidget(gtx)
				}
				return layout.Dimensions{}
			}),
		)
	})
}

func renderBadge(gtx layout.Context, th *material.Theme, pal guiPalette, text string, fg, bg color.NRGBA) layout.Dimensions {
	return fluentCard(gtx, bg, color.NRGBA{}, radiusControl, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := typeCaption(th, fg, text)
			lbl.Font.Weight = font.SemiBold
			return lbl.Layout(gtx)
		})
	})
}

func renderSettingsRowHeader(gtx layout.Context, th *material.Theme, pal guiPalette, icon guiIcon, title, subtitle, badge string) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return renderVectorIcon(gtx, unit.Dp(18), pal.textSecondary, icon)
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if badge == "" {
						return typeBodyStrong(th, pal, title).Layout(gtx)
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return typeBodyStrong(th, pal, title).Layout(gtx)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderBadge(gtx, th, pal, badge, pal.warning, pal.warningBg)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return typeCaption(th, pal.textSecondary, subtitle).Layout(gtx)
				}),
			)
		}),
	)
}

func renderSettingsRow(gtx layout.Context, th *material.Theme, pal guiPalette, icon guiIcon, title, subtitle, badge string, control layout.Widget) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return renderSettingsRowHeader(gtx, th, pal, icon, title, subtitle, badge)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
			layout.Rigid(control),
		)
	})
}

func renderGroupedCard(gtx layout.Context, pal guiPalette, rows []layout.Widget) layout.Dimensions {
	return fluentCard(gtx, pal.cardBg, color.NRGBA{}, radiusCard, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(rows)*2)
		for i, row := range rows {
			if i > 0 {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderInsetDivider(gtx, pal)
				}))
			}
			children = append(children, layout.Rigid(row))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

// renderFluentToggle draws a Windows 11 ToggleSwitch pill (40x20dp visual, full-row click target).
func renderFluentToggle(gtx layout.Context, pal guiPalette, checked, hovered, focused, disabled bool) layout.Dimensions {
	trackW := gtx.Dp(unit.Dp(40))
	trackH := gtx.Dp(unit.Dp(20))
	thumbSize := gtx.Dp(unit.Dp(12))
	pad := (trackH - thumbSize) / 2
	if hovered && !disabled {
		thumbSize = gtx.Dp(unit.Dp(14))
		pad = (trackH - thumbSize) / 2
	}

	trackBg := pal.controlBg
	trackStroke := pal.controlStroke
	thumbCol := pal.textSecondary
	if checked {
		trackBg = pal.accent
		trackStroke = color.NRGBA{}
		thumbCol = pal.onAccent
		if hovered && !disabled {
			trackBg = pal.accentHover
		}
	} else if hovered && !disabled {
		trackBg = pal.controlHover
	}
	if disabled {
		trackBg = pal.controlBg
		trackStroke = pal.divider
		thumbCol = pal.textTertiary
	}

	return layout.Stack{}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			r := trackH / 2
			rect := image.Rect(0, 0, trackW, trackH)
			rr := clip.UniformRRect(rect, r)
			paint.FillShape(gtx.Ops, trackBg, rr.Op(gtx.Ops))
			if trackStroke.A > 0 {
				paint.FillShape(gtx.Ops, trackStroke, clip.Stroke{Path: rr.Path(gtx.Ops), Width: float32(dpStroke(gtx, 1))}.Op())
			}
			tx := pad
			if checked {
				tx = trackW - thumbSize - pad
			}
			thumbRect := image.Rect(tx, pad, tx+thumbSize, pad+thumbSize)
			paint.FillShape(gtx.Ops, thumbCol, clip.Ellipse(thumbRect).Op(gtx.Ops))
			if focused && !disabled {
				drawFocusRing(gtx, pal, image.Pt(trackW, trackH), int(r))
			}
			return layout.Dimensions{Size: image.Pt(trackW, trackH)}
		}),
	)
}

func renderSettingsToggleRow(w *app.Window, st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette, sw *widget.Bool, settingKey string, icon guiIcon, title, subtitle, badge string) layout.Dimensions {
	inFlight := st.isInFlight(settingKey)
	rowGtx := gtx
	if inFlight {
		rowGtx = gtx.Disabled()
	}
	prevVal := sw.Value
	dims := sw.Layout(rowGtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Switch.Add(gtx.Ops)
		semantic.DescriptionOp(title).Add(gtx.Ops)
		bg := color.NRGBA{}
		if sw.Pressed() {
			bg = pal.controlPressed
		} else if sw.Hovered() && !inFlight {
			bg = pal.controlHover
		}
		return layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				if bg.A > 0 {
					paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(unit.Dp(radiusControl))).Op(gtx.Ops))
				}
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return renderSettingsRow(gtx, th, pal, icon, title, subtitle, badge, func(gtx layout.Context) layout.Dimensions {
					return renderFluentToggle(gtx, pal, sw.Value, sw.Hovered(), gtx.Focused(sw), inFlight)
				})
			}),
		)
	})
	if !inFlight && sw.Value != prevVal {
		st.applyBoolSetting(w, settingKey, prevVal, sw.Value)
	}
	return dims
}

func renderConfirmDialog(st *guiState, gtx layout.Context, th *material.Theme, pal guiPalette, kind confirmDialogKind) layout.Dimensions {
	title := "Подтверждение"
	body := ""
	acceptText := "Подтвердить"
	switch kind {
	case confirmResetNet:
		title = "Сбросить сетевой стек?"
		body = "Будут сброшены параметры TCP/IP и кэш DNS Windows. Активные соединения могут кратковременно прерваться."
		acceptText = "Сбросить"
	case confirmClearLogs:
		title = "Очистить журналы?"
		body = "Все записи в локальных файлах журналов TeleWEB будут удалены без возможности восстановления."
		acceptText = "Очистить"
	}

	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.Fill(gtx.Ops, pal.scrim)
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			maxW := gtx.Dp(unit.Dp(420))
			if gtx.Constraints.Max.X-gtx.Dp(unit.Dp(48)) < maxW {
				maxW = gtx.Constraints.Max.X - gtx.Dp(unit.Dp(48))
			}
			gtx.Constraints.Min.X = maxW
			gtx.Constraints.Max.X = maxW
			return fluentCard(gtx, pal.cardBg, pal.controlStroke, radiusCard, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(20)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return typeSubtitle(th, pal.textPrimary, title).Layout(gtx)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return typeBody(th, pal.textSecondary, body).Layout(gtx)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(20)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceStart}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return renderStandardButton(gtx, th, pal, &st.confirmCancelBtn, "Отмена")
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return renderDangerButton(gtx, th, pal, &st.confirmAcceptBtn, acceptText)
								}),
							)
						}),
					)
				})
			})
		}),
	)
}

func renderMessageBanner(gtx layout.Context, th *material.Theme, pal guiPalette, msg string) layout.Dimensions {
	isErr := strings.HasPrefix(msg, "Ошибка")
	bg := pal.cardBg
	fg := pal.success
	if isErr {
		bg = pal.errorBg
		fg = pal.error
	}
	return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return fluentCard(gtx, bg, color.NRGBA{}, radiusCard, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return typeBody(th, fg, msg).Layout(gtx)
			})
		})
	})
}

func formatBytes(b int64) string {
	if b <= 0 {
		return "0 Б"
	}
	trim := func(s string) string {
		if idx := strings.IndexByte(s, '.'); idx >= 0 {
			s = strings.TrimRight(s, "0")
			s = strings.TrimRight(s, ".")
		}
		return s
	}
	v := float64(b)
	switch {
	case b >= 1_000_000_000_000:
		if b >= 10_000_000_000_000 {
			return trim(fmt.Sprintf("%.1f", v/1e12)) + " ТБ"
		}
		return trim(fmt.Sprintf("%.2f", v/1e12)) + " ТБ"
	case b >= 1_000_000_000:
		if b >= 10_000_000_000 {
			return trim(fmt.Sprintf("%.1f", v/1e9)) + " ГБ"
		}
		return trim(fmt.Sprintf("%.2f", v/1e9)) + " ГБ"
	case b >= 1_000_000:
		switch {
		case b >= 100_000_000:
			return fmt.Sprintf("%.0f МБ", v/1e6)
		case b >= 10_000_000:
			return trim(fmt.Sprintf("%.1f", v/1e6)) + " МБ"
		default:
			return trim(fmt.Sprintf("%.2f", v/1e6)) + " МБ"
		}
	case b >= 1_000:
		if b >= 100_000 {
			return fmt.Sprintf("%.0f КБ", v/1e3)
		}
		return trim(fmt.Sprintf("%.1f", v/1e3)) + " КБ"
	default:
		return strconv.FormatInt(b, 10) + " Б"
	}
}

func formatUptime(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	if h > 0 {
		return fmt.Sprintf("%d ч %d мин", h, m)
	}
	return fmt.Sprintf("%d мин", m)
}
