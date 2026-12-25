//go:build windows && nativegui

package main

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// appVersion can be overridden at link time via -ldflags "-X main.appVersion=vX.Y.Z".
var appVersion = "dev"

const (
	repoURL       = "https://github.com/d2-Project/teleweb"
	repoIssuesURL = "https://github.com/d2-Project/teleweb/issues"
	winColorsURI  = "ms-settings:colors"

	fontSegoe = font.Typeface("Segoe UI Variable, Segoe UI, sans-serif")
	fontMono  = font.Typeface("Consolas, Segoe UI Mono, monospace")

	// Windows 11 Geometry: 4dp for controls, 8dp for containers/cards/dialogs.
	radiusControl = 4
	radiusCard    = 8

	sidebarExpandedDp = 230
	sidebarRailDp     = 56
	compactBreakDp    = 720
	settingsMaxDp     = 1000
)

type guiTab int

const (
	tabStatus guiTab = iota
	tabLogs
	tabSettings
)

type confirmDialogKind uint8

const (
	confirmNone confirmDialogKind = iota
	confirmResetNet
	confirmClearLogs
)

type logFilterMode uint8

const (
	logFilterAll logFilterMode = iota
	logFilterErrors
	logFilterWSS
)

type logLineLevel uint8

const (
	logLevelNormal logLineLevel = iota
	logLevelSuccess
	logLevelWSS
	logLevelError
)

type guiState struct {
	mu       sync.Mutex
	iconOnce sync.Once
	iconOp   paint.ImageOp
	iconOK   bool

	themeMode string
	sysApp    winSystemAppearance
	pal       guiPalette

	st        Status
	busy      bool
	busyAct   string // "toggle", "restart", "reset", "clear", "save_text"
	activeTab guiTab

	hotkeyTag int

	// Navigation
	tabStatusBtn    widget.Clickable
	tabLogsBtn      widget.Clickable
	tabSettingsBtn  widget.Clickable
	refreshBtn      widget.Clickable
	trayMinimizeBtn widget.Clickable

	// Status Actions
	heroToggleBtn   widget.Clickable
	heroRestartBtn  widget.Clickable
	heroElevateBtn  widget.Clickable
	statusResetBtn  widget.Clickable
	statusActionMsg string
	statusActionAt  time.Time

	// Settings: instant switches & selectors
	settingsInitialized bool
	pendingSettings     *Status
	pendingRollbacks    []func(*guiState)
	settingInFlight     map[string]bool

	swCFPriority     widget.Bool
	swCFBalance      widget.Bool
	swDoH            widget.Bool
	swH2Media        widget.Bool
	swMediaQueue     widget.Bool
	swMediaDirectDNS widget.Bool
	swForceTestDC    widget.Bool
	swDC203          widget.Bool
	swZoneSNI        widget.Bool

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

	// Settings: text fields with dirty tracking
	edCustomDomain   widget.Editor
	edCustomWorker   widget.Editor
	edDCOverrides    widget.Editor
	savedDomain      string
	savedWorker      string
	savedDCOverrides string
	pendingEdits     *[3]string
	applyTextBtn     widget.Clickable
	revertTextBtn    widget.Clickable

	// Settings: theme, expanders & links
	themeBtnSystem   widget.Clickable
	themeBtnDark     widget.Clickable
	themeBtnLight    widget.Clickable
	winColorsBtn     widget.Clickable
	advancedExpBtn   widget.Clickable
	aboutExpBtn      widget.Clickable
	githubBtn        widget.Clickable
	issuesBtn        widget.Clickable
	advancedExpanded bool
	aboutExpanded    bool

	saveMsg     string
	saveMsgTime time.Time

	// Confirmation Dialog
	confirmKind      confirmDialogKind
	confirmCancelBtn widget.Clickable
	confirmAcceptBtn widget.Clickable

	// Logs Tab
	logFilter       logFilterMode
	logFilterAllBtn widget.Clickable
	logFilterErrBtn widget.Clickable
	logFilterWSSBtn widget.Clickable
	copyLogsBtn     widget.Clickable
	clearLogsBtn    widget.Clickable
	logsList        layout.List
	contentList     layout.List
	cachedLogText   string
	cachedLogFilter logFilterMode
	cachedLogJoined string
	cachedLogSel    widget.Selectable
	cachedLogCount  int
	cachedErrCount  int
	cachedWSSCount  int
}

// cmdGui opens the native Fluent desktop dashboard window (-tags nativegui).
func cmdGui(_ string) {
	ensureDir()

	cleanup, ok := acquireSingleInstance()
	if !ok {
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
			app.Size(unit.Dp(1040), unit.Dp(700)),
			app.MinSize(unit.Dp(640), unit.Dp(480)),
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

func syncThemePalette(th *material.Theme, pal guiPalette) {
	th.Palette = material.Palette{
		Bg:         pal.bg,
		Fg:         pal.textPrimary,
		ContrastBg: pal.accent,
		ContrastFg: pal.onAccent,
	}
}

func guiLoop(w *app.Window) error {
	themeMode := loadGUIThemeMode()
	sysApp := readSystemAppearance()
	pal := resolvePalette(themeMode, sysApp)

	th := material.NewTheme()
	syncThemePalette(th, pal)

	st := &guiState{
		activeTab:       tabStatus,
		poolSize:        2,
		themeMode:       themeMode,
		sysApp:          sysApp,
		pal:             pal,
		settingInFlight: make(map[string]bool),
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
	type dwmThemeKey struct {
		set     bool
		dark    bool
		navBg   color.NRGBA
		divider color.NRGBA
	}
	var appliedDWM dwmThemeKey
	for {
		e := w.Event()
		switch e := e.(type) {
		case app.DestroyEvent:
			return e.Err
		case app.Win32ViewEvent:
			if runtime.GOOS == "windows" {
				setMainHwnd(e.HWND)
				if e.HWND != 0 {
					st.mu.Lock()
					p := st.pal
					st.mu.Unlock()
					applyWindowDWMTheme(p.dark, p.navBg, p.divider)
					appliedDWM = dwmThemeKey{set: true, dark: p.dark, navBg: p.navBg, divider: p.divider}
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
			st.mu.Lock()
			p := st.pal
			st.mu.Unlock()
			syncThemePalette(th, p)
			curDWM := dwmThemeKey{set: true, dark: p.dark, navBg: p.navBg, divider: p.divider}
			if runtime.GOOS == "windows" && curDWM != appliedDWM {
				applyWindowDWMTheme(p.dark, p.navBg, p.divider)
				appliedDWM = curDWM
			}
			gtx := app.NewContext(&ops, e)
			handleGuiEvents(w, st, gtx)
			guiLayout(w, st, gtx, th)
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

	syncSystemTheme := func() {
		if runtime.GOOS != "windows" {
			return
		}
		sys := readSystemAppearance()
		st.mu.Lock()
		oldPal := st.pal
		st.sysApp = sys
		st.pal = resolvePalette(st.themeMode, sys)
		changed := st.pal != oldPal
		st.mu.Unlock()
		if changed {
			w.Invalidate()
		}
	}

	for {
		select {
		case <-stop:
			return
		case <-guiWakeCh:
			syncSystemTheme()
			if st.refresh() {
				w.Invalidate()
			}
			syncTray()
		case <-t.C:
			if !guiWindowVisible.Load() {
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
			syncSystemTheme()
			if st.refresh() {
				w.Invalidate()
			}
			syncTray()
		}
	}
}

func guiStatusEqual(a, b Status) bool {
	if a.Enabled != b.Enabled || a.Running != b.Running || a.Redirector != b.Redirector || a.PortError != b.PortError ||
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
		st.savedDomain = s.CustomCFDomain
		st.savedWorker = s.CustomCFWorker
		st.savedDCOverrides = s.DCOverrides
		st.pendingEdits = &[3]string{s.CustomCFDomain, s.CustomCFWorker, s.DCOverrides}
		changed = true
	} else {
		// Sync external changes for fields not currently in flight.
		snap := s
		st.pendingSettings = &snap
		st.savedDomain = s.CustomCFDomain
		st.savedWorker = s.CustomCFWorker
		st.savedDCOverrides = s.DCOverrides
	}
	return changed
}

func handleGuiEvents(w *app.Window, st *guiState, gtx layout.Context) {
	var wantHide, wantElevate, wantSaveText bool
	var openURL string
	defer func() {
		if wantHide {
			hideMainWindow()
		}
		if wantElevate {
			if err := restartElevated(); err != nil {
				logf("gui: elevate: %v", err)
			}
		}
		if openURL != "" {
			if err := openExternalURL(openURL); err != nil {
				logf("gui: open url %q: %v", openURL, err)
			}
		}
		if wantSaveText {
			st.submitTextSettings(w)
		}
	}()

	// Global keyboard shortcuts (Ctrl+1/2/3, Ctrl+S, F5, Escape).
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: key.Name("1"), Required: key.ModCtrl},
			key.Filter{Name: key.Name("2"), Required: key.ModCtrl},
			key.Filter{Name: key.Name("3"), Required: key.ModCtrl},
			key.Filter{Name: key.Name("S"), Required: key.ModCtrl},
			key.Filter{Name: key.NameF5},
			key.Filter{Name: key.NameEscape},
		)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		st.mu.Lock()
		switch {
		case ke.Name == key.NameEscape && st.confirmKind != confirmNone:
			st.confirmKind = confirmNone
			w.Invalidate()
		case ke.Name == key.NameF5:
			go func() {
				st.refresh()
				w.Invalidate()
			}()
		case ke.Name == key.Name("1") && ke.Modifiers.Contain(key.ModCtrl):
			st.activeTab = tabStatus
			w.Invalidate()
		case ke.Name == key.Name("2") && ke.Modifiers.Contain(key.ModCtrl):
			st.activeTab = tabLogs
			notifyGuiWake()
			w.Invalidate()
		case ke.Name == key.Name("3") && ke.Modifiers.Contain(key.ModCtrl):
			st.activeTab = tabSettings
			w.Invalidate()
		case ke.Name == key.Name("S") && ke.Modifiers.Contain(key.ModCtrl):
			wantSaveText = true
		}
		st.mu.Unlock()
	}

	st.mu.Lock()
	defer st.mu.Unlock()

	// Apply queued rollbacks exclusively on the UI frame thread.
	if len(st.pendingRollbacks) > 0 {
		for _, fn := range st.pendingRollbacks {
			fn(st)
		}
		st.pendingRollbacks = nil
	}
	// Apply initial/external settings on the UI thread, skipping in-flight keys.
	if st.pendingSettings != nil {
		s := *st.pendingSettings
		st.pendingSettings = nil
		if !st.settingInFlight["cf_priority"] {
			st.swCFPriority.Value = s.CFPriority
		}
		if !st.settingInFlight["cf_balance"] {
			st.swCFBalance.Value = s.CFBalance
		}
		if !st.settingInFlight["doh"] {
			st.swDoH.Value = s.DoHEnabled
		}
		if !st.settingInFlight["h2_media"] {
			st.swH2Media.Value = s.H2MediaEnabled
		}
		if !st.settingInFlight["media_queue"] {
			st.swMediaQueue.Value = s.MediaQueue
		}
		if !st.settingInFlight["media_direct_dns"] {
			st.swMediaDirectDNS.Value = s.MediaDirectDNS
		}
		if !st.settingInFlight["force_test_dc"] {
			st.swForceTestDC.Value = s.ForceTestDC
		}
		if !st.settingInFlight["dc203_direct"] {
			st.swDC203.Value = s.DC203DirectTCP
		}
		if !st.settingInFlight["zone_sni"] {
			st.swZoneSNI.Value = s.ZoneSNI
		}
		if !st.settingInFlight["pool_size"] {
			st.poolSize = s.PoolSize
		}
		if !st.settingInFlight["tls_evasion"] {
			if s.TLSEvasion != "" {
				st.tlsEvasionMode = s.TLSEvasion
			} else {
				st.tlsEvasionMode = tlsEvasionModeAuto
			}
		}
	}
	if st.pendingEdits != nil {
		st.edCustomDomain.SetText(st.pendingEdits[0])
		st.edCustomWorker.SetText(st.pendingEdits[1])
		st.edDCOverrides.SetText(st.pendingEdits[2])
		st.pendingEdits = nil
	}

	// Confirmation dialog buttons take precedence when open.
	if st.confirmKind != confirmNone {
		if st.confirmCancelBtn.Clicked(gtx) {
			st.confirmKind = confirmNone
			w.Invalidate()
		}
		if st.confirmAcceptBtn.Clicked(gtx) {
			kind := st.confirmKind
			st.confirmKind = confirmNone
			switch kind {
			case confirmResetNet:
				if !st.busy {
					st.busy = true
					st.busyAct = "reset"
					w.Invalidate()
					go func() {
						err := resetNetworkStack()
						st.mu.Lock()
						st.busy = false
						st.busyAct = ""
						if err != nil {
							st.statusActionMsg = "Ошибка сброса: " + err.Error()
						} else {
							st.statusActionMsg = "Сетевой стек и DNS сброшены"
						}
						st.statusActionAt = time.Now()
						st.mu.Unlock()
						st.refresh()
						w.Invalidate()
					}()
				}
			case confirmClearLogs:
				go func() {
					_, err := apiDispatch(apiRequest{Cmd: "clearlogs"})
					if err != nil {
						logf("gui: clearlogs failed: %v", err)
					}
					st.refresh()
					w.Invalidate()
				}()
			}
		}
		return
	}

	// Navigation tabs
	if st.tabStatusBtn.Clicked(gtx) {
		st.activeTab = tabStatus
		w.Invalidate()
	}
	if st.tabLogsBtn.Clicked(gtx) {
		st.activeTab = tabLogs
		notifyGuiWake()
		w.Invalidate()
	}
	if st.tabSettingsBtn.Clicked(gtx) {
		st.activeTab = tabSettings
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

	// Status actions
	if st.heroToggleBtn.Clicked(gtx) && !st.busy {
		target := !st.st.Running
		st.busy = true
		st.busyAct = "toggle"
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
			st.busyAct = ""
			if err != nil {
				st.statusActionMsg = "Ошибка: " + err.Error()
				st.statusActionAt = time.Now()
			}
			st.mu.Unlock()
			w.Invalidate()
		}()
	}
	if st.heroRestartBtn.Clicked(gtx) && !st.busy {
		st.busy = true
		st.busyAct = "restart"
		w.Invalidate()
		go func() {
			_, err := apiDispatch(apiRequest{Cmd: "restart"})
			if err != nil {
				logf("gui: restart failed: %v", err)
			}
			st.refresh()
			st.mu.Lock()
			st.busy = false
			st.busyAct = ""
			if err != nil {
				st.statusActionMsg = "Ошибка перезапуска: " + err.Error()
				st.statusActionAt = time.Now()
			}
			st.mu.Unlock()
			w.Invalidate()
		}()
	}
	if st.heroElevateBtn.Clicked(gtx) {
		wantElevate = true
	}
	if st.statusResetBtn.Clicked(gtx) && !st.busy {
		st.confirmKind = confirmResetNet
		w.Invalidate()
	}

	// Instant pool size selectors
	if st.poolBtn0.Clicked(gtx) {
		go st.applyPoolSetting(w, 0)
	}
	if st.poolBtn1.Clicked(gtx) {
		go st.applyPoolSetting(w, 1)
	}
	if st.poolBtn2.Clicked(gtx) {
		go st.applyPoolSetting(w, 2)
	}
	if st.poolBtn4.Clicked(gtx) {
		go st.applyPoolSetting(w, 4)
	}

	// Instant TLS evasion selectors
	if st.tlsEvasionBtnAuto.Clicked(gtx) {
		go st.applyTLSEvasionSetting(w, tlsEvasionModeAuto)
	}
	if st.tlsEvasionBtnSplit.Clicked(gtx) {
		go st.applyTLSEvasionSetting(w, tlsEvasionModeSplit)
	}
	if st.tlsEvasionBtnAggr.Clicked(gtx) {
		go st.applyTLSEvasionSetting(w, tlsEvasionModeAggressive)
	}
	if st.tlsEvasionBtnOff.Clicked(gtx) {
		go st.applyTLSEvasionSetting(w, tlsEvasionModeOff)
	}

	// Text field apply/revert
	if st.applyTextBtn.Clicked(gtx) {
		wantSaveText = true
	}
	if st.revertTextBtn.Clicked(gtx) {
		st.edCustomDomain.SetText(st.savedDomain)
		st.edCustomWorker.SetText(st.savedWorker)
		st.edDCOverrides.SetText(st.savedDCOverrides)
		st.saveMsg = "Изменения отменены"
		st.saveMsgTime = time.Now()
		w.Invalidate()
	}

	// Theme & Expanders & External links
	if st.themeBtnSystem.Clicked(gtx) {
		go st.setThemeMode(w, guiThemeSystem)
	}
	if st.themeBtnDark.Clicked(gtx) {
		go st.setThemeMode(w, guiThemeDark)
	}
	if st.themeBtnLight.Clicked(gtx) {
		go st.setThemeMode(w, guiThemeLight)
	}
	if st.winColorsBtn.Clicked(gtx) {
		openURL = winColorsURI
	}
	if st.advancedExpBtn.Clicked(gtx) {
		st.advancedExpanded = !st.advancedExpanded
		w.Invalidate()
	}
	if st.aboutExpBtn.Clicked(gtx) {
		st.aboutExpanded = !st.aboutExpanded
		w.Invalidate()
	}
	if st.githubBtn.Clicked(gtx) {
		openURL = repoURL
	}
	if st.issuesBtn.Clicked(gtx) {
		openURL = repoIssuesURL
	}

	// Logs filter / copy / clear
	if st.logFilterAllBtn.Clicked(gtx) {
		st.logFilter = logFilterAll
		w.Invalidate()
	}
	if st.logFilterErrBtn.Clicked(gtx) {
		st.logFilter = logFilterErrors
		w.Invalidate()
	}
	if st.logFilterWSSBtn.Clicked(gtx) {
		st.logFilter = logFilterWSS
		w.Invalidate()
	}
	if st.copyLogsBtn.Clicked(gtx) {
		if st.cachedLogJoined != "" {
			gtx.Execute(clipboard.WriteCmd{
				Type: "application/text",
				Data: io.NopCloser(strings.NewReader(st.cachedLogJoined)),
			})
			st.statusActionMsg = "Логи скопированы в буфер"
			st.statusActionAt = time.Now()
			w.Invalidate()
		}
	}
	if st.clearLogsBtn.Clicked(gtx) {
		st.confirmKind = confirmClearLogs
		w.Invalidate()
	}
}

// guiLayout renders the adaptive WinUI NavigationView, content area, and modal confirmation overlay.
func guiLayout(w *app.Window, st *guiState, gtx layout.Context, th *material.Theme) layout.Dimensions {
	st.mu.Lock()
	pal := st.pal
	activeTab := st.activeTab
	confirm := st.confirmKind
	st.mu.Unlock()

	event.Op(gtx.Ops, &st.hotkeyTag)
	paint.Fill(gtx.Ops, pal.bg)

	widthDp := float32(gtx.Constraints.Max.X)
	if gtx.Metric.PxPerDp > 0 {
		widthDp /= gtx.Metric.PxPerDp
	}
	compact := widthDp < compactBreakDp
	navW := sidebarExpandedDp
	if compact {
		navW = sidebarRailDp
	}

	mainUI := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Dp(unit.Dp(navW))
				gtx.Constraints.Max.X = gtx.Dp(unit.Dp(navW))
				return renderNavPane(st, gtx, th, pal, activeTab, compact)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				divW := dpStroke(gtx, 1)
				paint.FillShape(gtx.Ops, pal.divider, clip.Rect{Max: image.Pt(divW, gtx.Constraints.Max.Y)}.Op())
				return layout.Dimensions{Size: image.Pt(divW, gtx.Constraints.Max.Y)}
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				switch activeTab {
				case tabStatus:
					return renderStatusPage(st, gtx, th, pal)
				case tabLogs:
					return renderLogsPage(st, gtx, th, pal)
				case tabSettings:
					return renderSettingsPage(w, st, gtx, th, pal)
				default:
					return renderStatusPage(st, gtx, th, pal)
				}
			}),
		)
	}

	if confirm == confirmNone {
		return mainUI(gtx)
	}
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return mainUI(gtx.Disabled())
		}),
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return renderConfirmDialog(st, gtx, th, pal, confirm)
		}),
	)
}
