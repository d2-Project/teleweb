//go:build windows && nativegui

package main

import (
	"fmt"
	"image/color"
	"math"

	"gioui.org/font"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

// Exported-within-package Dark defaults kept for direct color assertions in tests.
var (
	colAccent        = color.NRGBA{R: 0x60, G: 0xCD, B: 0xFF, A: 0xFF}
	colTextSecondary = color.NRGBA{R: 0xD4, G: 0xD4, B: 0xD4, A: 0xFF}
	colSuccess       = color.NRGBA{R: 0x6C, G: 0xCB, B: 0x5F, A: 0xFF}
	colError         = color.NRGBA{R: 0xFF, G: 0x99, B: 0xA4, A: 0xFF}
)

type guiPalette struct {
	dark           bool
	highContrast   bool
	bg             color.NRGBA
	navBg          color.NRGBA
	navActive      color.NRGBA
	navHover       color.NRGBA
	navPressed     color.NRGBA
	cardBg         color.NRGBA
	subTileBg      color.NRGBA
	controlBg      color.NRGBA
	controlHover   color.NRGBA
	controlPressed color.NRGBA
	controlStroke  color.NRGBA
	divider        color.NRGBA
	terminalBg     color.NRGBA
	accent         color.NRGBA
	accentHover    color.NRGBA
	accentPressed  color.NRGBA
	onAccent       color.NRGBA
	focusRing      color.NRGBA
	textPrimary    color.NRGBA
	textSecondary  color.NRGBA
	textTertiary   color.NRGBA
	success        color.NRGBA
	error          color.NRGBA
	errorBg        color.NRGBA
	errorHover     color.NRGBA
	errorPressed   color.NRGBA
	errorStroke    color.NRGBA
	warning        color.NRGBA
	warningBg      color.NRGBA
	scrim          color.NRGBA
}

func (p guiPalette) signature() string {
	return fmt.Sprintf("%t:%t:%v:%v:%v", p.dark, p.highContrast, p.bg, p.accent, p.controlStroke)
}

func relativeLuminance(c color.NRGBA) float64 {
	chanLum := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*chanLum(c.R) + 0.7152*chanLum(c.G) + 0.0722*chanLum(c.B)
}

func contrastRatio(a, b color.NRGBA) float64 {
	l1 := relativeLuminance(a)
	l2 := relativeLuminance(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func pickContrastFg(bg color.NRGBA) color.NRGBA {
	darkInk := color.NRGBA{R: 0x00, G: 0x27, B: 0x3F, A: 0xFF}
	lightInk := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	if contrastRatio(darkInk, bg) >= contrastRatio(lightInk, bg) {
		return darkInk
	}
	return lightInk
}

func clampU8(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func shiftRGB(c color.NRGBA, delta int) color.NRGBA {
	return color.NRGBA{
		R: clampU8(int(c.R) + delta),
		G: clampU8(int(c.G) + delta),
		B: clampU8(int(c.B) + delta),
		A: 0xFF,
	}
}

func ensureContrastAgainst(fg, bg color.NRGBA, minRatio float64, lighten bool) color.NRGBA {
	cur := fg
	cur.A = 0xFF
	step := -12
	if lighten {
		step = 12
	}
	for i := 0; i < 22 && contrastRatio(cur, bg) < minRatio; i++ {
		next := shiftRGB(cur, step)
		if next == cur {
			break
		}
		cur = next
	}
	return cur
}

func buildDarkPalette(sys winSystemAppearance) guiPalette {
	cardBg := color.NRGBA{R: 0x27, G: 0x27, B: 0x27, A: 0xFF}
	accent := colAccent
	if sys.hasAccent {
		accent = ensureContrastAgainst(sys.accent, cardBg, 4.5, true)
	}
	return guiPalette{
		dark:           true,
		bg:             color.NRGBA{R: 0x1E, G: 0x1E, B: 0x1E, A: 0xFF},
		navBg:          color.NRGBA{R: 0x18, G: 0x18, B: 0x18, A: 0xFF},
		navActive:      color.NRGBA{R: 0x2E, G: 0x31, B: 0x36, A: 0xFF},
		navHover:       color.NRGBA{R: 0x24, G: 0x26, B: 0x2A, A: 0xFF},
		navPressed:     color.NRGBA{R: 0x20, G: 0x22, B: 0x26, A: 0xFF},
		cardBg:         cardBg,
		subTileBg:      color.NRGBA{R: 0x2E, G: 0x2E, B: 0x2E, A: 0xFF},
		controlBg:      color.NRGBA{R: 0x30, G: 0x30, B: 0x30, A: 0xFF},
		controlHover:   color.NRGBA{R: 0x3A, G: 0x3A, B: 0x3A, A: 0xFF},
		controlPressed: color.NRGBA{R: 0x25, G: 0x25, B: 0x25, A: 0xFF},
		// #7C7C7C yields >= 3.1:1 against both #272727 cards and #303030 controls (WCAG 1.4.11).
		controlStroke: color.NRGBA{R: 0x7C, G: 0x7C, B: 0x7C, A: 0xFF},
		divider:       color.NRGBA{R: 0x38, G: 0x38, B: 0x38, A: 0xFF},
		terminalBg:    color.NRGBA{R: 0x14, G: 0x14, B: 0x14, A: 0xFF},
		accent:        accent,
		accentHover:   shiftRGB(accent, 18),
		accentPressed: shiftRGB(accent, -24),
		onAccent:      pickContrastFg(accent),
		focusRing:     color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF},
		textPrimary:   color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF},
		textSecondary: colTextSecondary,
		textTertiary:  color.NRGBA{R: 0xAA, G: 0xAA, B: 0xAA, A: 0xFF},
		success:       colSuccess,
		error:         colError,
		errorBg:       color.NRGBA{R: 0x54, G: 0x22, B: 0x28, A: 0xFF},
		errorHover:    color.NRGBA{R: 0x66, G: 0x2A, B: 0x32, A: 0xFF},
		errorPressed:  color.NRGBA{R: 0x44, G: 0x1B, B: 0x20, A: 0xFF},
		errorStroke:   color.NRGBA{R: 0xC4, G: 0x6B, B: 0x76, A: 0xFF},
		warning:       color.NRGBA{R: 0xFC, G: 0xE1, B: 0x00, A: 0xFF},
		warningBg:     color.NRGBA{R: 0x36, G: 0x30, B: 0x1A, A: 0xFF},
		scrim:         color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xB8},
	}
}

func buildLightPalette(sys winSystemAppearance) guiPalette {
	cardBg := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	accent := color.NRGBA{R: 0x00, G: 0x5F, B: 0xB8, A: 0xFF}
	if sys.hasAccent {
		accent = ensureContrastAgainst(sys.accent, cardBg, 4.5, false)
	}
	return guiPalette{
		dark:           false,
		bg:             color.NRGBA{R: 0xF3, G: 0xF3, B: 0xF3, A: 0xFF},
		navBg:          color.NRGBA{R: 0xEB, G: 0xEB, B: 0xEB, A: 0xFF},
		navActive:      color.NRGBA{R: 0xDC, G: 0xDC, B: 0xDC, A: 0xFF},
		navHover:       color.NRGBA{R: 0xE3, G: 0xE3, B: 0xE3, A: 0xFF},
		navPressed:     color.NRGBA{R: 0xD4, G: 0xD4, B: 0xD4, A: 0xFF},
		cardBg:         cardBg,
		subTileBg:      color.NRGBA{R: 0xF6, G: 0xF6, B: 0xF6, A: 0xFF},
		controlBg:      color.NRGBA{R: 0xFB, G: 0xFB, B: 0xFB, A: 0xFF},
		controlHover:   color.NRGBA{R: 0xF0, G: 0xF0, B: 0xF0, A: 0xFF},
		controlPressed: color.NRGBA{R: 0xE6, G: 0xE6, B: 0xE6, A: 0xFF},
		controlStroke:  color.NRGBA{R: 0x6E, G: 0x6E, B: 0x6E, A: 0xFF},
		divider:        color.NRGBA{R: 0xDC, G: 0xDC, B: 0xDC, A: 0xFF},
		terminalBg:     color.NRGBA{R: 0xFA, G: 0xFA, B: 0xFA, A: 0xFF},
		accent:         accent,
		accentHover:    shiftRGB(accent, -16),
		accentPressed:  shiftRGB(accent, -30),
		onAccent:       pickContrastFg(accent),
		focusRing:      color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF},
		textPrimary:    color.NRGBA{R: 0x1A, G: 0x1A, B: 0x1A, A: 0xFF},
		textSecondary:  color.NRGBA{R: 0x40, G: 0x40, B: 0x40, A: 0xFF},
		textTertiary:   color.NRGBA{R: 0x59, G: 0x59, B: 0x59, A: 0xFF},
		success:        color.NRGBA{R: 0x0F, G: 0x7B, B: 0x0F, A: 0xFF},
		error:          color.NRGBA{R: 0xB8, G: 0x1D, B: 0x13, A: 0xFF},
		errorBg:        color.NRGBA{R: 0xFD, G: 0xE7, B: 0xE9, A: 0xFF},
		errorHover:     color.NRGBA{R: 0xFA, G: 0xD4, B: 0xD8, A: 0xFF},
		errorPressed:   color.NRGBA{R: 0xF5, G: 0xBF, B: 0xC5, A: 0xFF},
		errorStroke:    color.NRGBA{R: 0xB8, G: 0x1D, B: 0x13, A: 0xFF},
		warning:        color.NRGBA{R: 0x7A, G: 0x54, B: 0x00, A: 0xFF},
		warningBg:      color.NRGBA{R: 0xFF, G: 0xF4, B: 0xCE, A: 0xFF},
		scrim:          color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x66},
	}
}

func buildHighContrastPalette(sys winSystemAppearance) guiPalette {
	bg := sys.hcWindowBg
	fg := sys.hcWindowText
	if bg.A == 0 {
		bg = color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF}
	}
	if fg.A == 0 {
		fg = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	}
	hi := sys.hcHighlight
	if hi.A == 0 {
		hi = color.NRGBA{R: 0x1A, G: 0xEB, B: 0xFF, A: 0xFF}
	}
	hiFg := sys.hcHighlightText
	if hiFg.A == 0 {
		hiFg = pickContrastFg(hi)
	}
	hot := sys.hcHotlight
	if hot.A == 0 {
		hot = hi
	}
	face := sys.hcButtonFace
	if face.A == 0 {
		face = bg
	}
	btnFg := sys.hcButtonText
	if btnFg.A == 0 {
		btnFg = fg
	}
	dark := relativeLuminance(bg) < 0.4
	return guiPalette{
		dark:           dark,
		highContrast:   true,
		bg:             bg,
		navBg:          bg,
		navActive:      hi,
		navHover:       face,
		navPressed:     hi,
		cardBg:         bg,
		subTileBg:      bg,
		controlBg:      face,
		controlHover:   hi,
		controlPressed: hi,
		controlStroke:  fg,
		divider:        fg,
		terminalBg:     bg,
		accent:         hi,
		accentHover:    hi,
		accentPressed:  hi,
		onAccent:       hiFg,
		focusRing:      hot,
		textPrimary:    fg,
		textSecondary:  btnFg,
		textTertiary:   fg,
		success:        hot,
		error:          fg,
		errorBg:        bg,
		errorHover:     hi,
		errorPressed:   hi,
		errorStroke:    fg,
		warning:        hot,
		warningBg:      bg,
		scrim:          color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xCC},
	}
}

func resolvePalette(mode string, sys winSystemAppearance) guiPalette {
	if sys.highContrast {
		return buildHighContrastPalette(sys)
	}
	switch normalizeGUIThemeMode(mode) {
	case guiThemeLight:
		return buildLightPalette(sys)
	case guiThemeDark:
		return buildDarkPalette(sys)
	default:
		if sys.light {
			return buildLightPalette(sys)
		}
		return buildDarkPalette(sys)
	}
}

func typeTitle(th *material.Theme, col color.NRGBA, txt string) material.LabelStyle {
	lbl := material.Label(th, unit.Sp(24), txt)
	lbl.Color = col
	lbl.Font.Weight = font.SemiBold
	lbl.Font.Typeface = fontSegoe
	return lbl
}

func typeSubtitle(th *material.Theme, col color.NRGBA, txt string) material.LabelStyle {
	lbl := material.Label(th, unit.Sp(18), txt)
	lbl.Color = col
	lbl.Font.Weight = font.SemiBold
	lbl.Font.Typeface = fontSegoe
	return lbl
}

func typeBodyStrong(th *material.Theme, pal guiPalette, txt string) material.LabelStyle {
	lbl := material.Label(th, unit.Sp(14), txt)
	lbl.Color = pal.textPrimary
	lbl.Font.Weight = font.SemiBold
	lbl.Font.Typeface = fontSegoe
	return lbl
}

func typeBody(th *material.Theme, col color.NRGBA, txt string) material.LabelStyle {
	lbl := material.Label(th, unit.Sp(14), txt)
	lbl.Color = col
	lbl.Font.Typeface = fontSegoe
	return lbl
}

func typeCaption(th *material.Theme, col color.NRGBA, txt string) material.LabelStyle {
	lbl := material.Label(th, unit.Sp(12), txt)
	lbl.Color = col
	lbl.Font.Typeface = fontSegoe
	return lbl
}

func typeMetric(th *material.Theme, col color.NRGBA, size unit.Sp, txt string) material.LabelStyle {
	lbl := material.Label(th, size, txt)
	lbl.Color = col
	lbl.Font.Weight = font.SemiBold
	lbl.Font.Typeface = fontMono
	return lbl
}
