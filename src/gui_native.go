//go:build windows && nativegui

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// WinUI 3 Fluent Design Dark Theme Tokens (tonal surface stepping, borderless cards)
var (
	colMicaBg           = color.NRGBA{R: 0x1E, G: 0x1E, B: 0x1E, A: 0xFF} // Canvas (#1E1E1E)
	colNavPaneBg        = color.NRGBA{R: 0x18, G: 0x18, B: 0x18, A: 0xFF} // Sidebar (#181818)
	colNavPaneActive    = color.NRGBA{R: 0x2E, G: 0x31, B: 0x36, A: 0xFF} // Active nav fill (#2E3136)
	colNavPaneHover     = color.NRGBA{R: 0x24, G: 0x26, B: 0x2A, A: 0xFF} // Hover nav fill (#24262A)
	colCardBg           = color.NRGBA{R: 0x27, G: 0x27, B: 0x27, A: 0xFF} // Surface card (#272727)
	colSubTileBg        = color.NRGBA{R: 0x2E, G: 0x2E, B: 0x2E, A: 0xFF} // Nested tile (#2E2E2E)
	colControlBg        = color.NRGBA{R: 0x30, G: 0x30, B: 0x30, A: 0xFF} // Control fill (#303030)
	colControlBgHover   = color.NRGBA{R: 0x3A, G: 0x3A, B: 0x3A, A: 0xFF} // Control hover (#3A3A3A)
	colControlBgPressed = color.NRGBA{R: 0x25, G: 0x25, B: 0x25, A: 0xFF} // Control pressed (#252525)
	colControlStroke    = color.NRGBA{R: 0x4A, G: 0x4A, B: 0x4A, A: 0xFF} // Interactive control stroke (#4A4A4A)
	colDivider          = color.NRGBA{R: 0x34, G: 0x34, B: 0x34, A: 0xFF} // Structural divider (#343434)
	colTerminalBg       = color.NRGBA{R: 0x14, G: 0x14, B: 0x14, A: 0xFF} // Log view container (#141414)

	// Windows 11 Accent: SystemAccentColor (Dark)
	colAccent          = color.NRGBA{R: 0x60, G: 0xCD, B: 0xFF, A: 0xFF} // #60CDFF
	colAccentLight     = color.NRGBA{R: 0x78, G: 0xD5, B: 0xFF, A: 0xFF} // #78D5FF
	colAccentDark      = color.NRGBA{R: 0x41, G: 0xB1, B: 0xE1, A: 0xFF} // #41B1E1
	colOnAccent        = color.NRGBA{R: 0x00, G: 0x27, B: 0x3F, A: 0xFF} // Contrast navy on accent (#00273F)
	colAccentContainer = color.NRGBA{R: 0x00, G: 0x3C, B: 0x5C, A: 0xFF} // #003C5C

	// Text Tokens (WCAG AA verified: tertiary #A6A6A6 on #272727 >= 6.2:1)
	colTextPrimary   = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF} // #FFFFFF
	colTextSecondary = color.NRGBA{R: 0xD1, G: 0xD1, B: 0xD1, A: 0xFF} // #D1D1D1
	colTextTertiary  = color.NRGBA{R: 0xA6, G: 0xA6, B: 0xA6, A: 0xFF} // #A6A6A6

	// Status Tokens
	colSuccess        = color.NRGBA{R: 0x6C, G: 0xCB, B: 0x5F, A: 0xFF} // #6CCB5F
	colError          = color.NRGBA{R: 0xFF, G: 0x99, B: 0xA4, A: 0xFF} // #FF99A4
	colErrorContainer = color.NRGBA{R: 0x54, G: 0x22, B: 0x28, A: 0xFF} // #542228
	colErrorStroke    = color.NRGBA{R: 0x7E, G: 0x2D, B: 0x37, A: 0xFF} // #7E2D37
	colWarning        = color.NRGBA{R: 0xFC, G: 0xE1, B: 0x00, A: 0xFF} // #FCE100
	colWarningBg      = color.NRGBA{R: 0x36, G: 0x30, B: 0x1A, A: 0xFF} // #36301A
)

const (
	fontSegoe = font.Typeface("Segoe UI Variable, Segoe UI, sans-serif")
	fontMono  = font.Typeface("Consolas, Segoe UI Mono, monospace")
)

type guiTab int

const (
	tabStatus guiTab = iota
	tabRouting
	tabLogs
)

type guiLogLine struct {
	text string
	col  color.NRGBA
}

type guiState struct {
	mu        sync.Mutex
	iconOnce  sync.Once
	iconOp    paint.ImageOp
	iconOK    bool
	st        Status
	busy      bool
	activeTab guiTab

	// Navigation
	tabStatusBtn    widget.Clickable
	tabRoutingBtn   widget.Clickable
	tabLogsBtn      widget.Clickable
	refreshBtn      widget.Clickable
	trayMinimizeBtn widget.Clickable

	// Status Actions
	heroToggleBtn  widget.Clickable
	heroRestartBtn widget.Clickable
	heroElevateBtn widget.Clickable

	// Routing & Settings
	settingsInitialized bool
	pendingSettings     *Status
	pendingEdits        [3]string // domain, worker, DC overrides; applied on the UI thread
	swCFPriority        widget.Bool
	swCFBalance         widget.Bool
	swDoH               widget.Bool
	swH2Media           widget.Bool
	swMediaQueue        widget.Bool
	swMediaDirectDNS    widget.Bool
	swForceTestDC       widget.Bool
	swDC203             widget.Bool
	swZoneSNI           widget.Bool

	edCustomDomain widget.Editor
	edCustomWorker widget.Editor
	edDCOverrides  widget.Editor

	poolBtn0 widget.Clickable
	poolBtn1 widget.Clickable
	poolBtn2 widget.Clickable
	poolBtn4 widget.Clickable
	poolSize int

	tlsEvasionBtnAuto  widget.Clickable
	tlsEvasionBtnSplit widget.Clickable
	tlsEvasionBtnAggr  widget.Clickable
	tlsEvasionBtnOff   widget.Clickable
	tlsEvasionMode     string

	saveConfigBtn widget.Clickable
	netResetBtn   widget.Clickable
	saveMsg       string
	saveMsgTime   time.Time

	// Logs Tab
	clearLogsBtn   widget.Clickable
	logsList       layout.List
	contentList    layout.List
	cachedLogText  string
	cachedLogLines []guiLogLine
	cachedLogCount int
}

// cmdGui opens the native WinUI 3 / Fluent desktop dashboard window. This is the
// double-click entry point on Windows (built with -tags nativegui).
func cmdGui(_ string) {
	ensureDir()

	cleanup, ok := acquireSingleInstance()
	if !ok {
		// Existing instance was brought to foreground
		return
	}
	trayCleanup := setupSystemTray(
		"TeleWEB",
		func() {
			st := status()
			target := !st.Running
			if _, err := apiDispatch(apiRequest{Cmd: "set", Enabled: &target}); err != nil {
				logf("tray: toggle failed: %v", err)
			}
		},
		func() {
			runShutdownHooks()
			os.Exit(0)
		},
	)

	var teardownOnce sync.Once
	teardown := func() {
		teardownOnce.Do(func() {
			stopAllRuntime()
			trayCleanup()
			cleanup()
		})
	}
	registerShutdownHook(teardown)
	defer teardown()

	startSignalLogger()

	go func() {
		w := new(app.Window)
		w.Option(
			app.Title("TeleWEB"),
			app.Size(unit.Dp(1080), unit.Dp(720)),
			app.MinSize(unit.Dp(860), unit.Dp(580)),
		)
		if err := guiLoop(w); err != nil {
			logf("gui: %v", err)
			fmt.Fprintln(os.Stderr, err)
			runShutdownHooks()
			os.Exit(1)
		}
		runShutdownHooks()
		os.Exit(0)
	}()
	app.Main()
}

func guiLoop(w *app.Window) error {
	th := material.NewTheme()
	th.Palette = material.Palette{
		Bg:         colMicaBg,
		Fg:         colTextPrimary,
		ContrastBg: colAccent,
		ContrastFg: colOnAccent,
	}

	st := &guiState{
		activeTab: tabStatus,
		poolSize:  2,
	}
	st.logsList.Axis = layout.Vertical
	st.logsList.ScrollToEnd = true
	st.contentList.Axis = layout.Vertical

	st.edCustomDomain.SingleLine = true
	st.edCustomWorker.SingleLine = true
	st.edDCOverrides.SingleLine = true

	st.refresh()

	stop := make(chan struct{})
	defer close(stop)
	go guiPollLoop(w, st, stop)

	var ops op.Ops
	for {
		e := w.Event()
		switch e := e.(type) {
		case app.DestroyEvent:
			return e.Err
		case app.Win32ViewEvent:
			if runtime.GOOS == "windows" {
				setMainHwnd(e.HWND)
				if e.HWND != 0 {
					applyWindowsDarkTheme()
				}
			}
		case app.ConfigEvent:
			vis := computeGuiWindowVisible(e.Config.Mode == app.Minimized)
			prev := guiWindowVisible.Swap(vis)
			if !prev && vis {
				notifyGuiWake()
			}
		case *app.ClosingEvent:
			if runtime.GOOS == "windows" {
				e.Abort()
				hideMainWindow()
			}
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			handleGuiEvents(w, st, gtx)
			guiLayout(st, gtx, th)
			e.Frame(gtx.Ops)
		}
	}
}

func guiPollLoop(w *app.Window, st *guiState, stop chan struct{}) {
	t := time.NewTicker(1500 * time.Millisecond)
	defer t.Stop()
	var trayTicks int
	var lastTrayValid bool
	var lastTrayRunning bool
	var lastTrayTip string

	syncTray := func() {
		if runtime.GOOS != "windows" {
			return
		}
		st.mu.Lock()
		running, redirector := st.st.Running, st.st.Redirector
		st.mu.Unlock()
		tip := "TeleWEB: Остановлен"
		if running {
			tip = "TeleWEB: Активен (WinDivert)"
			if !redirector {
				tip = "TeleWEB: Активен (WSS)"
			}
		}
		if !lastTrayValid || lastTrayRunning != running || lastTrayTip != tip {
			lastTrayValid = true
			lastTrayRunning = running
			lastTrayTip = tip
			updateSystemTray(running, tip)
		}
	}

	for {
		select {
		case <-stop:
			return
		case <-guiWakeCh:
			if st.refresh() {
				w.Invalidate()
			}
			syncTray()
		case <-t.C:
			if !guiWindowVisible.Load() {
				// Hidden in tray or minimized: skip heavy redraws and log reads,
				// polling lightweight running metrics only every ~6s for tray tooltip.
				trayTicks++
				if trayTicks%4 != 0 {
					continue
				}
				omit := true
				if res, err := apiDispatch(apiRequest{Cmd: "status", OmitApps: &omit, OmitLog: &omit}); err == nil {
					if s, ok := res.(Status); ok {
						st.mu.Lock()
						st.st.Running = s.Running
						st.st.Redirector = s.Redirector
						st.mu.Unlock()
						syncTray()
					}
				}
				continue
			}
			trayTicks = 0
			if st.refresh() {
				w.Invalidate()
			}
			syncTray()
		}
	}
}

func guiStatusEqual(a, b Status) bool {
	if a.Enabled != b.Enabled || a.Running != b.Running || a.Redirector != b.Redirector ||
		a.Active != b.Active || a.WS != b.WS || a.Fail != b.Fail || a.NonMTProto != b.NonMTProto ||
		a.Uptime != b.Uptime || a.MemNowBytes != b.MemNowBytes || a.MemPeakBytes != b.MemPeakBytes ||
		a.TrafficUpBytes != b.TrafficUpBytes || a.TrafficDownBytes != b.TrafficDownBytes ||
		a.TrafficTotalBytes != b.TrafficTotalBytes || a.LastCFPoP != b.LastCFPoP || a.LastCFRay != b.LastCFRay ||
		a.PoolHits != b.PoolHits || a.PoolMisses != b.PoolMisses || a.PoolIdle != b.PoolIdle ||
		a.LogSuppressed != b.LogSuppressed || a.Log != b.Log || len(a.DC) != len(b.DC) ||
		a.CFPriority != b.CFPriority || a.CFBalance != b.CFBalance || a.DoHEnabled != b.DoHEnabled ||
		a.H2MediaEnabled != b.H2MediaEnabled || a.MediaQueue != b.MediaQueue ||
		a.MediaDirectDNS != b.MediaDirectDNS || a.ForceTestDC != b.ForceTestDC ||
		a.DC203DirectTCP != b.DC203DirectTCP || a.ZoneSNI != b.ZoneSNI || a.TLSEvasion != b.TLSEvasion ||
		a.PoolSize != b.PoolSize || a.CustomCFDomain != b.CustomCFDomain ||
		a.CustomCFWorker != b.CustomCFWorker || a.DCOverrides != b.DCOverrides {
		return false
	}
	for k, v := range a.DC {
		if bv, ok := b.DC[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// refresh calls apiDispatch outside st.mu so status collection never stalls the UI thread.
func (st *guiState) refresh() bool {
	st.mu.Lock()
	tab := st.activeTab
	prevLog := st.st.Log
	hadValid := st.settingsInitialized
	st.mu.Unlock()

	omitApps := true
	omitLog := tab != tabLogs
	res, err := apiDispatch(apiRequest{Cmd: "status", OmitApps: &omitApps, OmitLog: &omitLog})
	if err != nil {
		return false
	}
	s, ok := res.(Status)
	if !ok {
		return false
	}
	if omitLog && prevLog != "" {
		s.Log = prevLog
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	changed := !hadValid || !guiStatusEqual(st.st, s)
	st.st = s

	if !st.settingsInitialized {
		st.settingsInitialized = true
		snap := s
		st.pendingSettings = &snap
		// widget.Editor / widget.Bool are not thread-safe: apply initial values
		// exclusively on the UI frame thread inside handleGuiEvents.
		st.pendingEdits = [3]string{s.CustomCFDomain, s.CustomCFWorker, s.DCOverrides}
		changed = true
	}
	return changed
}

func handleGuiEvents(w *app.Window, st *guiState, gtx layout.Context) {
	var wantHide, wantElevate bool
	defer func() {
		if wantHide {
			hideMainWindow()
		}
		if wantElevate {
			if err := restartElevated(); err != nil {
				logf("gui: elevate: %v", err)
			}
		}
	}()
	st.mu.Lock()
	defer st.mu.Unlock()
	// Apply initial settings and editor text on the UI thread only (see refresh above).
	if st.pendingSettings != nil {
		s := *st.pendingSettings
		st.pendingSettings = nil
		st.swCFPriority.Value = s.CFPriority
		st.swCFBalance.Value = s.CFBalance
		st.swDoH.Value = s.DoHEnabled
		st.swH2Media.Value = s.H2MediaEnabled
		st.swMediaQueue.Value = s.MediaQueue
		st.swMediaDirectDNS.Value = s.MediaDirectDNS
		st.swForceTestDC.Value = s.ForceTestDC
		st.swDC203.Value = s.DC203DirectTCP
		st.swZoneSNI.Value = s.ZoneSNI
		st.poolSize = s.PoolSize
		if s.TLSEvasion != "" {
			st.tlsEvasionMode = s.TLSEvasion
		} else {
			st.tlsEvasionMode = tlsEvasionModeAuto
		}
	}
	if st.pendingEdits != [3]string{} {
		st.edCustomDomain.SetText(st.pendingEdits[0])
		st.edCustomWorker.SetText(st.pendingEdits[1])
		st.edDCOverrides.SetText(st.pendingEdits[2])
		st.pendingEdits = [3]string{}
	}

	// Navigation tabs
	if st.tabStatusBtn.Clicked(gtx) {
		st.activeTab = tabStatus
		w.Invalidate()
	}
	if st.tabRoutingBtn.Clicked(gtx) {
		st.activeTab = tabRouting
		w.Invalidate()
	}
	if st.tabLogsBtn.Clicked(gtx) {
		st.activeTab = tabLogs
		notifyGuiWake()
		w.Invalidate()
	}
	if st.refreshBtn.Clicked(gtx) {
		go func() {
			st.refresh()
			w.Invalidate()
		}()
	}
	if st.trayMinimizeBtn.Clicked(gtx) {
		wantHide = true
	}

	// Hero Start / Stop Toggle
	if st.heroToggleBtn.Clicked(gtx) && !st.busy {
		target := !st.st.Running
		st.busy = true
		w.Invalidate()
		go func() {
			_, err := apiDispatch(apiRequest{Cmd: "set", Enabled: &target})
			if err != nil {
				logf("gui: toggle failed: %v", err)
			}
			time.Sleep(300 * time.Millisecond)
			st.refresh()
			st.mu.Lock()
			st.busy = false
			if err != nil {
				st.saveMsg = "Ошибка: " + err.Error()
				st.saveMsgTime = time.Now()
			}
			st.mu.Unlock()
			w.Invalidate()
		}()
	}

	// Hero Restart (full runtime restart)
	if st.heroRestartBtn.Clicked(gtx) && !st.busy {
		st.busy = true
		w.Invalidate()
		go func() {
			_, err := apiDispatch(apiRequest{Cmd: "restart"})
			if err != nil {
				logf("gui: restart failed: %v", err)
			}
			st.refresh()
			st.mu.Lock()
			st.busy = false
			if err != nil {
				st.saveMsg = "Ошибка перезапуска: " + err.Error()
				st.saveMsgTime = time.Now()
			}
			st.mu.Unlock()
			w.Invalidate()
		}()
	}

	// UAC Elevation
	if st.heroElevateBtn.Clicked(gtx) {
		wantElevate = true
	}

	// Pool size selectors
	if st.poolBtn0.Clicked(gtx) {
		st.poolSize = 0
		w.Invalidate()
	}
	if st.poolBtn1.Clicked(gtx) {
		st.poolSize = 1
		w.Invalidate()
	}
	if st.poolBtn2.Clicked(gtx) {
		st.poolSize = 2
		w.Invalidate()
	}
	if st.poolBtn4.Clicked(gtx) {
		st.poolSize = 4
		w.Invalidate()
	}

	// TLS ClientHello evasion selectors
	if st.tlsEvasionBtnAuto.Clicked(gtx) {
		st.tlsEvasionMode = tlsEvasionModeAuto
		w.Invalidate()
	}
	if st.tlsEvasionBtnSplit.Clicked(gtx) {
		st.tlsEvasionMode = tlsEvasionModeSplit
		w.Invalidate()
	}
	if st.tlsEvasionBtnAggr.Clicked(gtx) {
		st.tlsEvasionMode = tlsEvasionModeAggressive
		w.Invalidate()
	}
	if st.tlsEvasionBtnOff.Clicked(gtx) {
		st.tlsEvasionMode = tlsEvasionModeOff
		w.Invalidate()
	}

	// Save Settings
	if st.saveConfigBtn.Clicked(gtx) && !st.busy {
		st.busy = true
		w.Invalidate()
		cfPri := st.swCFPriority.Value
		cfBal := st.swCFBalance.Value
		doh := st.swDoH.Value
		h2m := st.swH2Media.Value
		mQueue := st.swMediaQueue.Value
		mDirectDNS := st.swMediaDirectDNS.Value
		tdc := st.swForceTestDC.Value
		dc203 := st.swDC203.Value
		zsni := st.swZoneSNI.Value
		cDom := strings.TrimSpace(st.edCustomDomain.Text())
		cWork := strings.TrimSpace(st.edCustomWorker.Text())
		dcOvr := strings.TrimSpace(st.edDCOverrides.Text())
		pSize := st.poolSize
		tlsEv := st.tlsEvasionMode
		if tlsEv == "" {
			tlsEv = tlsEvasionModeAuto
		}

		go func() {
			_, err := apiDispatch(apiRequest{
				Cmd:            "set",
				CFPriority:     &cfPri,
				CFBalance:      &cfBal,
				DoHEnabled:     &doh,
				H2MediaEnabled: &h2m,
				MediaQueue:     &mQueue,
				MediaDirectDNS: &mDirectDNS,
				ForceTestDC:    &tdc,
				DC203DirectTCP: &dc203,
				ZoneSNI:        &zsni,
				CustomCFDomain: &cDom,
				CustomCFWorker: &cWork,
				DCOverrides:    &dcOvr,
				PoolSize:       &pSize,
				TLSEvasion:     &tlsEv,
			})
			st.mu.Lock()
			st.busy = false
			if err != nil {
				st.saveMsg = "Ошибка: " + err.Error()
			} else {
				st.saveMsg = "Настройки сохранены"
			}
			st.saveMsgTime = time.Now()
			st.mu.Unlock()
			st.refresh()
			w.Invalidate()
		}()
	}

	// Network Reset
	if st.netResetBtn.Clicked(gtx) && !st.busy {
		st.busy = true
		w.Invalidate()
		go func() {
			err := resetNetworkStack()
			st.mu.Lock()
			st.busy = false
			if err != nil {
				st.saveMsg = "Ошибка сброса: " + err.Error()
			} else {
				st.saveMsg = "Сетевой стек и DNS сброшены"
			}
			st.saveMsgTime = time.Now()
			st.mu.Unlock()
			st.refresh()
			w.Invalidate()
		}()
	}

	// Clear Logs
	if st.clearLogsBtn.Clicked(gtx) {
		go func() {
			_, _ = apiDispatch(apiRequest{Cmd: "clearlogs"})
			st.refresh()
			w.Invalidate()
		}()
	}
}

// guiLayout renders the WinUI 3 Navigation View with a sidebar and content frame.
func guiLayout(st *guiState, gtx layout.Context, th *material.Theme) layout.Dimensions {
	// Base Mica dark background
	paint.Fill(gtx.Ops, colMicaBg)

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		// Left Navigation Pane (WinUI 3 NavigationView)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Dp(unit.Dp(230))
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(230))
			return renderNavPane(st, gtx, th)
		}),
		// 1px Vertical Separator
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, colDivider, clip.Rect{Max: image.Pt(gtx.Dp(unit.Dp(1)), gtx.Constraints.Max.Y)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Dp(unit.Dp(1)), gtx.Constraints.Max.Y)}
		}),
		// Content Area
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			st.mu.Lock()
			tab := st.activeTab
			st.mu.Unlock()

			switch tab {
			case tabStatus:
				return renderStatusPage(st, gtx, th)
			case tabRouting:
				return renderRoutingPage(st, gtx, th)
			case tabLogs:
				return renderLogsPage(st, gtx, th)
			default:
				return renderStatusPage(st, gtx, th)
			}
		}),
	)
}

// ============================================================================
// NAVIGATION PANE & VECTOR ICONS (WinUI 3 NavigationView)
// ============================================================================

type guiIcon uint8

const (
	iconStatus guiIcon = iota
	iconRouting
	iconLogs
	iconRefresh
	iconTray
	iconWarn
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
	case iconRouting:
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
		paint.FillShape(ops, col, clip.Stroke{Path: clip.UniformRRect(rect, int(math.Max(2, float64(s)*0.12))).Path(ops), Width: w}.Op())
		strokeLine(ops, col, w, f32.Pt(s*0.32, s*0.34), f32.Pt(s*0.68, s*0.34))
		strokeLine(ops, col, w, f32.Pt(s*0.32, s*0.50), f32.Pt(s*0.68, s*0.50))
		strokeLine(ops, col, w, f32.Pt(s*0.32, s*0.66), f32.Pt(s*0.56, s*0.66))
	case iconRefresh:
		cx, cy := s*0.5, s*0.5
		r := s * 0.32
		off := r * 0.7071
		start := f32.Pt(cx+off, cy-off)
		var p clip.Path
		p.Begin(ops)
		p.MoveTo(start)
		p.Arc(f32.Pt(-off, off), f32.Pt(-off, off), 1.55*math.Pi)
		paint.FillShape(ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
		// Arrow head at arc start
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
	}
	return layout.Dimensions{Size: image.Pt(px, px)}
}

func renderNavPane(st *guiState, gtx layout.Context, th *material.Theme) layout.Dimensions {
	paint.FillShape(gtx.Ops, colNavPaneBg, clip.Rect{Max: gtx.Constraints.Max}.Op())

	return layout.Inset{Top: unit.Dp(18), Bottom: unit.Dp(14), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// App Header with embedded PNG icon
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(10), Bottom: unit.Dp(18)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if iconOp, ok := st.loadAppIconOp(); ok {
								px := gtx.Dp(unit.Dp(24))
								defer clip.UniformRRect(image.Rect(0, 0, px, px), gtx.Dp(unit.Dp(6))).Push(gtx.Ops).Pop()
								gtx.Constraints.Min = image.Pt(px, px)
								gtx.Constraints.Max = image.Pt(px, px)
								return widget.Image{Src: iconOp, Fit: widget.Contain}.Layout(gtx)
							}
							px := gtx.Dp(unit.Dp(20))
							fillDot(gtx.Ops, colAccent, float32(px)/2, float32(px)/2, float32(px)/2)
							return layout.Dimensions{Size: image.Pt(px, px)}
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body1(th, "TeleWEB")
									lbl.Color = colTextPrimary
									lbl.Font.Weight = font.Bold
									lbl.Font.Typeface = fontSegoe
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Caption(th, "WSS · Windows")
									lbl.Color = colTextTertiary
									lbl.Font.Typeface = fontSegoe
									return lbl.Layout(gtx)
								}),
							)
						}),
					)
				})
			}),
			// Primary Navigation
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				st.mu.Lock()
				active := st.activeTab
				st.mu.Unlock()

				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavItem(gtx, th, &st.tabStatusBtn, iconStatus, "Состояние", active == tabStatus)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavItem(gtx, th, &st.tabRoutingBtn, iconRouting, "Маршруты", active == tabRouting)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavItem(gtx, th, &st.tabLogsBtn, iconLogs, "Журналы", active == tabLogs)
					}),
				)
			}),
			// Dock footer actions cleanly to the bottom of the sidebar
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavFooterBtn(gtx, th, &st.refreshBtn, iconRefresh, "Обновить")
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return renderNavFooterBtn(gtx, th, &st.trayMinimizeBtn, iconTray, "В трей")
					}),
				)
			}),
		)
	})
}

func navBackground(bg color.NRGBA) layout.StackChild {
	return layout.Expanded(func(gtx layout.Context) layout.Dimensions {
		if bg.A > 0 {
			rr := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(unit.Dp(6)))
			paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		}
		return layout.Dimensions{Size: gtx.Constraints.Min}
	})
}

func renderNavItem(gtx layout.Context, th *material.Theme, btn *widget.Clickable, icon guiIcon, label string, selected bool) layout.Dimensions {
	bg := color.NRGBA{}
	fg := colTextSecondary
	if selected {
		bg = colNavPaneActive
		fg = colTextPrimary
	} else if btn.Hovered() {
		bg = colNavPaneHover
	}

	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{}.Layout(gtx,
			navBackground(bg),
			// Active left accent indicator (WinUI 3 NavigationView)
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				if !selected {
					return layout.Dimensions{}
				}
				pillW := gtx.Dp(unit.Dp(3))
				pillH := gtx.Dp(unit.Dp(16))
				centerY := (gtx.Constraints.Min.Y - pillH) / 2
				if centerY < 0 {
					centerY = 0
				}
				rr := clip.UniformRRect(image.Rectangle{
					Min: image.Pt(0, centerY),
					Max: image.Pt(pillW, centerY+pillH),
				}, 2)
				paint.FillShape(gtx.Ops, colAccent, rr.Op(gtx.Ops))
				return layout.Dimensions{}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(9), Bottom: unit.Dp(9), Left: unit.Dp(14), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							iconCol := colTextTertiary
							if selected {
								iconCol = colAccent
							}
							return renderVectorIcon(gtx, unit.Dp(16), iconCol, icon)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th, label)
							lbl.Color = fg
							lbl.Font.Typeface = fontSegoe
							if selected {
								lbl.Font.Weight = font.SemiBold
							}
							return lbl.Layout(gtx)
						}),
					)
				})
			}),
		)
	})
}

func renderNavFooterBtn(gtx layout.Context, th *material.Theme, btn *widget.Clickable, icon guiIcon, label string) layout.Dimensions {
	bg := color.NRGBA{}
	if btn.Hovered() {
		bg = colNavPaneHover
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{}.Layout(gtx,
			navBackground(bg),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(14), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderVectorIcon(gtx, unit.Dp(15), colTextTertiary, icon)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Caption(th, label)
							lbl.Color = colTextSecondary
							lbl.Font.Typeface = fontSegoe
							return lbl.Layout(gtx)
						}),
					)
				})
			}),
		)
	})
}

// ============================================================================
// COMMON CONTROLS & HELPERS (Tonal Surface Containers, Control-Only Borders)
// ============================================================================

// fluentCard renders a rounded tonal container; stroke is passed only for interactive controls.
func fluentCard(gtx layout.Context, bg, stroke color.NRGBA, radius int, content layout.Widget) layout.Dimensions {
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			rr := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(unit.Dp(radius)))
			paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
			if stroke.A > 0 {
				border := clip.Stroke{
					Path:  rr.Path(gtx.Ops),
					Width: 1,
				}.Op()
				paint.FillShape(gtx.Ops, stroke, border)
			}
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
		layout.Stacked(content),
	)
}

func renderInsetDivider(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		h := gtx.Dp(unit.Dp(1))
		if h < 1 {
			h = 1
		}
		paint.FillShape(gtx.Ops, colDivider, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
	})
}

func renderStyledButton(gtx layout.Context, th *material.Theme, btn *widget.Clickable, text string, bg, hoverBg, pressedBg, stroke, hoverStroke, fg color.NRGBA, weight font.Weight, padX int) layout.Dimensions {
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if btn.Hovered() {
			bg = hoverBg
			stroke = hoverStroke
		}
		if btn.Pressed() {
			bg = pressedBg
		}
		return fluentCard(gtx, bg, stroke, 6, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(padX), Right: unit.Dp(padX)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th, text)
				lbl.Color = fg
				lbl.Font.Weight = weight
				lbl.Font.Typeface = fontSegoe
				return lbl.Layout(gtx)
			})
		})
	})
}

func renderAccentButton(gtx layout.Context, th *material.Theme, btn *widget.Clickable, text string) layout.Dimensions {
	return renderStyledButton(gtx, th, btn, text, colAccent, colAccentLight, colAccentDark, color.NRGBA{}, color.NRGBA{}, colOnAccent, font.SemiBold, 18)
}

func renderStandardButton(gtx layout.Context, th *material.Theme, btn *widget.Clickable, text string) layout.Dimensions {
	return renderStyledButton(gtx, th, btn, text, colControlBg, colControlBgHover, colControlBgPressed, colControlStroke, colControlStroke, colTextPrimary, font.Medium, 16)
}

func renderDangerButton(gtx layout.Context, th *material.Theme, btn *widget.Clickable, text string) layout.Dimensions {
	return renderStyledButton(gtx, th, btn, text, colErrorContainer, color.NRGBA{R: 0x66, G: 0x2A, B: 0x32, A: 0xFF}, color.NRGBA{R: 0x44, G: 0x1B, B: 0x20, A: 0xFF}, colErrorStroke, color.NRGBA{R: 0x93, G: 0x35, B: 0x41, A: 0xFF}, colTextPrimary, font.SemiBold, 16)
}

func renderPageHeader(gtx layout.Context, th *material.Theme, title, subtitle string, rightWidget layout.Widget) layout.Dimensions {
	return layout.Inset{Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.H5(th, title)
						lbl.Color = colTextPrimary
						lbl.Font.Weight = font.Bold
						lbl.Font.Typeface = fontSegoe
						return lbl.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th, subtitle)
						lbl.Color = colTextSecondary
						lbl.Font.Typeface = fontSegoe
						return lbl.Layout(gtx)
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

func renderSettingsRow(gtx layout.Context, th *material.Theme, title, subtitle string, control layout.Widget) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th, title)
						lbl.Color = colTextPrimary
						lbl.Font.Weight = font.SemiBold
						lbl.Font.Typeface = fontSegoe
						return lbl.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := material.Caption(th, subtitle)
						lbl.Color = colTextSecondary
						lbl.Font.Typeface = fontSegoe
						return lbl.Layout(gtx)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
			layout.Rigid(control),
		)
	})
}

func renderGroupedCard(gtx layout.Context, rows []layout.Widget) layout.Dimensions {
	return fluentCard(gtx, colCardBg, color.NRGBA{}, 12, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(rows)*2)
		for i, row := range rows {
			if i > 0 {
				children = append(children, layout.Rigid(renderInsetDivider))
			}
			children = append(children, layout.Rigid(row))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

// ============================================================================
// TAB 1: Status & Telemetry
// ============================================================================

func renderStatusPage(st *guiState, gtx layout.Context, th *material.Theme) layout.Dimensions {
	st.mu.Lock()
	s := st.st
	busy := st.busy
	saveMsg := st.saveMsg
	saveMsgTime := st.saveMsgTime
	st.mu.Unlock()

	return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(20), Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		widgets := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return renderPageHeader(gtx, th, "Состояние", "Телеметрия и управление службой", func(gtx layout.Context) layout.Dimensions {
					return renderStatusIndicator(gtx, th, s.Running, s.Redirector)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderElevationInfoBar(st, gtx, th)
			},
			func(gtx layout.Context) layout.Dimensions {
				if saveMsg == "" || time.Since(saveMsgTime) >= 6*time.Second || !strings.HasPrefix(saveMsg, "Ошибка") {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return fluentCard(gtx, colErrorContainer, color.NRGBA{}, 8, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th, saveMsg)
							lbl.Color = colError
							lbl.Font.Typeface = fontSegoe
							return lbl.Layout(gtx)
						})
					})
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderHeroCard(st, gtx, th, s, busy)
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Spacer{Height: unit.Dp(16)}.Layout(gtx)
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderDCMatrixCard(gtx, th, s)
			},
		}

		return st.contentList.Layout(gtx, len(widgets), func(gtx layout.Context, i int) layout.Dimensions {
			return widgets[i](gtx)
		})
	})
}

func renderStatusIndicator(gtx layout.Context, th *material.Theme, running, redirector bool) layout.Dimensions {
	dotCol := colError
	text := "Стоп"
	if running && redirector {
		dotCol = colSuccess
		text = "WinDivert"
	} else if running {
		dotCol = colAccent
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
			lbl := material.Body2(th, text)
			lbl.Color = colTextSecondary
			lbl.Font.Weight = font.SemiBold
			lbl.Font.Typeface = fontSegoe
			return lbl.Layout(gtx)
		}),
	)
}

func renderElevationInfoBar(st *guiState, gtx layout.Context, th *material.Theme) layout.Dimensions {
	if runtime.GOOS != "windows" || isElevated() {
		return layout.Dimensions{}
	}

	return layout.Inset{Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return fluentCard(gtx, colWarningBg, color.NRGBA{}, 10, func(gtx layout.Context) layout.Dimensions {
			return layout.Stack{}.Layout(gtx,
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					barW := gtx.Dp(unit.Dp(3))
					rr := clip.RRect{
						Rect: image.Rectangle{Max: image.Pt(barW, gtx.Constraints.Min.Y)},
						NW:   gtx.Dp(unit.Dp(10)),
						SW:   gtx.Dp(unit.Dp(10)),
					}
					paint.FillShape(gtx.Ops, colWarning, rr.Op(gtx.Ops))
					return layout.Dimensions{}
				}),
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderVectorIcon(gtx, unit.Dp(18), colWarning, iconWarn)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body2(th, "Нужны права администратора")
										lbl.Color = colTextPrimary
										lbl.Font.Weight = font.SemiBold
										lbl.Font.Typeface = fontSegoe
										return lbl.Layout(gtx)
									}),
									layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := material.Caption(th, "Для перехвата WinDivert")
										lbl.Color = colTextSecondary
										lbl.Font.Typeface = fontSegoe
										return lbl.Layout(gtx)
									}),
								)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return renderAccentButton(gtx, th, &st.heroElevateBtn, "Перезапустить с UAC")
							}),
						)
					})
				}),
			)
		})
	})
}

func renderHeroCard(st *guiState, gtx layout.Context, th *material.Theme, s Status, busy bool) layout.Dimensions {
	port := strconv.Itoa(s.Port)
	if port == "0" {
		port = "17841"
	}
	sub := fmt.Sprintf("Порт %s · Остановлена", port)
	stateText := "Служба остановлена"
	stateColor := colTextTertiary
	if s.Running {
		stateText = "Служба активна"
		stateColor = colAccent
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
				return fluentCard(gtx, colSubTileBg, color.NRGBA{}, 8, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Caption(th, item.label)
								lbl.Color = colTextTertiary
								lbl.Font.Typeface = fontSegoe
								return lbl.Layout(gtx)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body1(th, item.val)
								lbl.Color = colTextPrimary
								lbl.Font.Weight = font.SemiBold
								lbl.Font.Typeface = fontSegoe
								return lbl.Layout(gtx)
							}),
						)
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
	}

	return fluentCard(gtx, colCardBg, color.NRGBA{}, 12, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.H6(th, stateText)
									lbl.Color = stateColor
									lbl.Font.Weight = font.Bold
									lbl.Font.Typeface = fontSegoe
									return lbl.Layout(gtx)
								}),
								layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th, sub)
									lbl.Color = colTextSecondary
									lbl.Font.Typeface = fontSegoe
									return lbl.Layout(gtx)
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if s.Running {
								text := "Остановить"
								if busy {
									text = "Выполняется…"
								}
								return renderDangerButton(gtx, th, &st.heroToggleBtn, text)
							}
							text := "Запустить"
							if busy {
								text = "Выполняется…"
							}
							return renderAccentButton(gtx, th, &st.heroToggleBtn, text)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							restartText := "Перезапустить"
							if busy {
								restartText = "Выполняется…"
							}
							return renderStandardButton(gtx, th, &st.heroRestartBtn, restartText)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderMetricRow(gtx, row1)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderMetricRow(gtx, row2)
				}),
			)
		})
	})
}

func renderDCMatrixCard(gtx layout.Context, th *material.Theme, s Status) layout.Dimensions {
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
			{key: "203", title: "CDN203", city: "Медиа"},
		},
	}

	renderDCRow := func(gtx layout.Context, entries []dcEntry) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(entries)*2)
		for i, entry := range entries {
			if i > 0 {
				children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout))
			}
			e := entry
			count := s.DC[e.key]
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return fluentCard(gtx, colSubTileBg, color.NRGBA{}, 8, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := material.Body1(th, e.title)
										lbl.Color = colAccent
										lbl.Font.Weight = font.SemiBold
										lbl.Font.Typeface = fontSegoe
										return lbl.Layout(gtx)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										lbl := material.Caption(th, e.city)
										lbl.Color = colTextTertiary
										lbl.Font.Typeface = fontSegoe
										return lbl.Layout(gtx)
									}),
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								valCol := colTextTertiary
								if count > 0 {
									valCol = colSuccess
								}
								lbl := material.H5(th, strconv.Itoa(count))
								lbl.Color = valCol
								lbl.Font.Weight = font.SemiBold
								lbl.Font.Typeface = fontSegoe
								return lbl.Layout(gtx)
							}),
						)
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
	}

	return fluentCard(gtx, colCardBg, color.NRGBA{}, 12, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body1(th, "Датацентры Telegram")
					lbl.Color = colTextPrimary
					lbl.Font.Weight = font.SemiBold
					lbl.Font.Typeface = fontSegoe
					return lbl.Layout(gtx)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderDCRow(gtx, rows[0])
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return renderDCRow(gtx, rows[1])
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderMetaPair(gtx, th, "Пул WSS", strconv.Itoa(s.PoolSize))
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(20)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderMetaPair(gtx, th, "Попадания", strconv.FormatInt(s.PoolHits, 10))
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(20)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderMetaPair(gtx, th, "Сбои", strconv.FormatInt(s.Fail, 10))
						}),
					)
				}),
			)
		})
	})
}

func renderMetaPair(gtx layout.Context, th *material.Theme, label, val string) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th, label+" ")
			lbl.Color = colTextTertiary
			lbl.Font.Typeface = fontSegoe
			return lbl.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th, val)
			lbl.Color = colTextPrimary
			lbl.Font.Weight = font.SemiBold
			lbl.Font.Typeface = fontSegoe
			return lbl.Layout(gtx)
		}),
	)
}

// ============================================================================
// TAB 2: Routing & Settings
// ============================================================================

func renderRoutingPage(st *guiState, gtx layout.Context, th *material.Theme) layout.Dimensions {
	st.mu.Lock()
	busy := st.busy
	saveMsg := st.saveMsg
	saveMsgTime := st.saveMsgTime
	currentPool := st.poolSize
	currentTLSEvasion := st.tlsEvasionMode
	if currentTLSEvasion == "" {
		currentTLSEvasion = tlsEvasionModeAuto
	}
	st.mu.Unlock()

	switchRows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swCFPriority, "Форсировать Cloudflare", "Приоритет WSS для всех DC Telegram")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swCFBalance, "Балансировка доменов", "Распределение подключений по пулу фронтов")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swDoH, "Защищённый DNS (Multi-DoH)", "Параллельные запросы через DoH-резолверы")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swH2Media, "HTTP/2 для медиа", "Мультиплексирование загрузки фото и видео")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swMediaQueue, "Очередь медиа", "Эксперимент. От 3 до 5 активных сессий, ожидание до 5 с")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swMediaDirectDNS, "Прямой WSS для медиа через DNS", "Эксперимент. DNS увидит имя узла Telegram")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swForceTestDC, "Тестовые датацентры", "Перехват Test DC для отладки")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swDC203, "Прямой TCP для CDN203", "Маршрут без WSS для кэша медиа")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderSettingsSwitchRow(gtx, th, &st.swZoneSNI, "Скрывать kws в SNI", "Корневой домен фронта в TLS SNI")
		},
	}

	advancedRows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return renderTextInputRow(gtx, th, &st.edCustomDomain, "my-front.example.com", "Cloudflare-домен", "Свой SNI / Host для фронтинга")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderTextInputRow(gtx, th, &st.edCustomWorker, "edge.user.workers.dev", "Cloudflare Worker", "Свой шлюз для WSS-релея")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderTextInputRow(gtx, th, &st.edDCOverrides, "1:149.154.175.50, 2:149.154.167.220", "Ручные IP для DC", "Переопределение адресов датацентров")
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderPoolSegmentedRow(st, gtx, th, currentPool)
		},
		func(gtx layout.Context) layout.Dimensions {
			return renderTLSEvasionSegmentedRow(st, gtx, th, currentTLSEvasion)
		},
	}

	return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(20), Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		items := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return renderPageHeader(gtx, th, "Маршруты", "Cloudflare WSS, DNS и обход DPI", nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th, "Транспорт и Cloudflare")
					lbl.Color = colAccent
					lbl.Font.Weight = font.SemiBold
					lbl.Font.Typeface = fontSegoe
					return lbl.Layout(gtx)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderGroupedCard(gtx, switchRows)
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(18), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th, "Адреса, пул и обход DPI")
					lbl.Color = colAccent
					lbl.Font.Weight = font.SemiBold
					lbl.Font.Typeface = fontSegoe
					return lbl.Layout(gtx)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return renderGroupedCard(gtx, advancedRows)
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							btnText := "Сохранить настройки"
							if busy {
								btnText = "Сохранение…"
							}
							return renderAccentButton(gtx, th, &st.saveConfigBtn, btnText)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return renderStandardButton(gtx, th, &st.netResetBtn, "Сброс сети")
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if saveMsg != "" && time.Since(saveMsgTime) < 4*time.Second {
								msgColor := colSuccess
								if strings.HasPrefix(saveMsg, "Ошибка") {
									msgColor = colError
								}
								lbl := material.Body2(th, saveMsg)
								lbl.Color = msgColor
								lbl.Font.Weight = font.Medium
								lbl.Font.Typeface = fontSegoe
								return lbl.Layout(gtx)
							}
							return layout.Dimensions{}
						}),
					)
				})
			},
		}

		return st.contentList.Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
			return items[i](gtx)
		})
	})
}

func renderSettingsSwitchRow(gtx layout.Context, th *material.Theme, sw *widget.Bool, title, subtitle string) layout.Dimensions {
	return renderSettingsRow(gtx, th, title, subtitle, func(gtx layout.Context) layout.Dimensions {
		s := material.Switch(th, sw, "")
		s.Color.Enabled = colAccent
		s.Color.Disabled = colControlStroke
		s.Color.Track = colAccentContainer
		return s.Layout(gtx)
	})
}

func renderTextInputRow(gtx layout.Context, th *material.Theme, ed *widget.Editor, hint, title, subtitle string) layout.Dimensions {
	return renderSettingsRow(gtx, th, title, subtitle, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Dp(unit.Dp(260))
		gtx.Constraints.Max.X = gtx.Dp(unit.Dp(260))
		return fluentCard(gtx, colControlBg, colControlStroke, 6, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(7), Bottom: unit.Dp(7), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				editor := material.Editor(th, ed, hint)
				editor.Color = colTextPrimary
				editor.HintColor = colTextTertiary
				editor.Font.Typeface = fontSegoe
				return editor.Layout(gtx)
			})
		})
	})
}

func renderPoolSegmentedRow(st *guiState, gtx layout.Context, th *material.Theme, currentPool int) layout.Dimensions {
	return renderSettingsRow(gtx, th, "Пул WSS-сокетов", "Предпрогретые соединения на каждый DC", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPoolOption(gtx, th, &st.poolBtn0, "0", currentPool == 0)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPoolOption(gtx, th, &st.poolBtn1, "1", currentPool == 1)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPoolOption(gtx, th, &st.poolBtn2, "2", currentPool == 2)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPoolOption(gtx, th, &st.poolBtn4, "4", currentPool == 4)
			}),
		)
	})
}

func renderTLSEvasionSegmentedRow(st *guiState, gtx layout.Context, th *material.Theme, mode string) layout.Dimensions {
	return renderSettingsRow(gtx, th, "Обход DPI (TLS)", "Сегментация ClientHello и SNI", func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPoolOption(gtx, th, &st.tlsEvasionBtnAuto, "Авто", mode == tlsEvasionModeAuto)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPoolOption(gtx, th, &st.tlsEvasionBtnSplit, "Split", mode == tlsEvasionModeSplit)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPoolOption(gtx, th, &st.tlsEvasionBtnAggr, "Агресс.", mode == tlsEvasionModeAggressive)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPoolOption(gtx, th, &st.tlsEvasionBtnOff, "Выкл", mode == tlsEvasionModeOff)
			}),
		)
	})
}

func renderPoolOption(gtx layout.Context, th *material.Theme, btn *widget.Clickable, label string, selected bool) layout.Dimensions {
	bg := colControlBg
	stroke := colControlStroke
	fg := colTextSecondary
	if selected {
		bg = colAccent
		stroke = color.NRGBA{}
		fg = colOnAccent
	} else if btn.Hovered() {
		bg = colControlBgHover
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return fluentCard(gtx, bg, stroke, 6, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th, label)
				lbl.Color = fg
				lbl.Font.Typeface = fontSegoe
				if selected {
					lbl.Font.Weight = font.SemiBold
				}
				return lbl.Layout(gtx)
			})
		})
	})
}

// ============================================================================
// TAB 3: Logs
// ============================================================================

func containsDCToken(lower string) bool {
	for _, tok := range []string{"dc1", "dc2", "dc3", "dc4", "dc5", "dc203", "cdn203"} {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

func classifyLogLineColor(line string) color.NRGBA {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "fatal") {
		return colError
	}
	if strings.Contains(lower, "active") || strings.Contains(lower, "started") || strings.Contains(lower, "listening") {
		return colSuccess
	}
	if strings.Contains(lower, "wss") || containsDCToken(lower) {
		return colAccent
	}
	return colTextSecondary
}

func renderLogsPage(st *guiState, gtx layout.Context, th *material.Theme) layout.Dimensions {
	st.mu.Lock()
	logText := st.st.Log
	if logText != st.cachedLogText || len(st.cachedLogLines) == 0 {
		trimmed := strings.TrimRight(logText, "\r\n")
		if trimmed == "" {
			st.cachedLogLines = []guiLogLine{{text: "Журнал пуст", col: colTextSecondary}}
			st.cachedLogCount = 0
		} else {
			rawLines := strings.Split(trimmed, "\n")
			parsed := make([]guiLogLine, len(rawLines))
			for i, line := range rawLines {
				parsed[i] = guiLogLine{text: line, col: classifyLogLineColor(line)}
			}
			st.cachedLogLines = parsed
			st.cachedLogCount = len(rawLines)
		}
		st.cachedLogText = logText
	}
	lines := st.cachedLogLines
	lineCount := st.cachedLogCount
	st.mu.Unlock()

	return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(20), Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return renderPageHeader(gtx, th, "Журналы", fmt.Sprintf("События службы · %d строк", lineCount), func(gtx layout.Context) layout.Dimensions {
					return renderDangerButton(gtx, th, &st.clearLogsBtn, "Очистить")
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return fluentCard(gtx, colTerminalBg, color.NRGBA{}, 12, func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(14)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return st.logsList.Layout(gtx, len(lines), func(gtx layout.Context, i int) layout.Dimensions {
							entry := lines[i]
							return layout.Inset{Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Caption(th, entry.text)
								lbl.Color = entry.col
								lbl.Font.Typeface = fontMono
								return lbl.Layout(gtx)
							})
						})
					})
				})
			}),
		)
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
