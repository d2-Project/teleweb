//go:build windows && nativegui

package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"
	"unsafe"

	"gioui.org/app"
	"gioui.org/op"
	"golang.org/x/sys/windows"
)

func TestFinishElevatedRestartRunsShutdownHooks(t *testing.T) {
	oldExit := elevatedExit
	t.Cleanup(func() { elevatedExit = oldExit })
	order := []string{}
	elevatedExit = func(code int) { order = append(order, fmt.Sprintf("exit(%d)", code)) }

	registerShutdownHook(func() { order = append(order, "hook") })
	finishElevatedRestart()
	if len(order) != 2 || order[0] != "hook" || order[1] != "exit(0)" {
		t.Fatalf("teardown order: %v; want [hook exit(0)]", order)
	}
}

func TestCopyUTF16AlwaysTerminates(t *testing.T) {
	var dst [8]uint16
	copyUTF16(dst[:], "TeleWEB")
	if dst[7] != 0 {
		t.Fatalf("short string not NUL-terminated: %v", dst)
	}
	if got := windows.UTF16ToString(dst[:]); got != "TeleWEB" {
		t.Fatalf("decoded %q, want TeleWEB", got)
	}

	var long [8]uint16
	copyUTF16(long[:], "TeleWEB: a very long status tip that overflows the field")
	if long[len(long)-1] != 0 {
		t.Fatalf("truncated string lost its NUL terminator: %v", long)
	}
	decoded := windows.UTF16ToString(long[:])
	if decoded == "" || !strings.HasPrefix("TeleWEB: a very long status tip that overflows the field", decoded) {
		t.Fatalf("decoded prefix %q", decoded)
	}

	var empty [4]uint16
	copyUTF16(empty[:], "")
	if empty[0] != 0 {
		t.Fatalf("empty string must be an empty C string: %v", empty)
	}
	copyUTF16(nil, "ignored")
}

func TestCreateIconFromPNG(t *testing.T) {
	for _, sz := range []int{16, 32, 48, 64} {
		hIcon := loadAppIcon(sz)
		if hIcon == 0 {
			t.Fatalf("loadAppIcon failed for size %d", sz)
		}
	}
}

func TestGetAppIconCached(t *testing.T) {
	icon16a := getAppIcon(16)
	icon16b := getAppIcon(16)
	if icon16a == 0 || icon16a != icon16b {
		t.Fatalf("expected cached 16px icon, got %v and %v", icon16a, icon16b)
	}
	icon32a := getAppIcon(32)
	icon32b := getAppIcon(32)
	if icon32a == 0 || icon32a != icon32b {
		t.Fatalf("expected cached 32px icon, got %v and %v", icon32a, icon32b)
	}
}

func TestSetMainHwnd(t *testing.T) {
	mainHwndMu.Lock()
	orig := mainHwnd
	mainHwndMu.Unlock()
	defer func() {
		mainHwndMu.Lock()
		mainHwnd = orig
		mainHwndMu.Unlock()
	}()

	dummy := uintptr(0xDEADBEEF)
	setMainHwnd(dummy)
	mainHwndMu.Lock()
	got := mainHwnd
	mainHwndMu.Unlock()
	if got != dummy {
		t.Fatalf("setMainHwnd got %v, want %v", got, dummy)
	}

	// setMainWindowIcon on a dummy handle should return immediately without blocking or panicking
	setMainWindowIcon(dummy)
	setMainWindowIcon(0)
}

func TestWindowStartup(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		w := new(app.Window)
		w.Option(app.Title("TeleWEB_Test"), app.Size(100, 100))
		timer := time.After(5 * time.Second)
		for {
			select {
			case <-timer:
				done <- fmt.Errorf("timeout waiting for frame")
				return
			default:
				e := w.Event()
				t.Logf("Received event: %T", e)
				switch e := e.(type) {
				case app.DestroyEvent:
					done <- e.Err
					return
				case app.ViewEvent:
					if we, ok := e.(app.Win32ViewEvent); ok {
						t.Logf("Win32ViewEvent HWND: 0x%x", we.HWND)
					}
				case app.FrameEvent:
					t.Logf("FrameEvent received! Calling applyWindowsDarkTheme...")
					applyWindowsDarkTheme()
					t.Logf("applyWindowsDarkTheme completed!")
					var ops op.Ops
					e.Frame(&ops)
					done <- nil
					return
				}
			}
		}
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Window startup failed: %v", err)
		}
		t.Log("Frame rendered successfully!")
	case <-time.After(6 * time.Second):
		t.Fatal("TestWindowStartup overall timeout")
	}
}

func TestSetupSystemTray(t *testing.T) {
	cleanup := setupSystemTray("TeleWEB Test", nil, nil)
	defer cleanup()

	trayMu.Lock()
	hwnd := trayHwnd
	trayMu.Unlock()
	if hwnd == 0 {
		t.Fatal("trayHwnd is 0!")
	}

	// Post tray click, update, and TaskbarCreated restore messages; must handle smoothly without stalling.
	updateSystemTray(true, "TeleWEB: test active")
	procPostMessage.Call(hwnd, wmUserTray, 1, wmLButtonUp)
	if taskbarName, err := windows.UTF16PtrFromString("TaskbarCreated"); err == nil {
		if msgID, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(taskbarName))); msgID != 0 {
			procPostMessage.Call(hwnd, msgID, 0, 0)
		}
	}
	cleanup()
	trayMu.Lock()
	remaining := trayHwnd
	trayMu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected trayHwnd cleared after cleanup, got 0x%x", remaining)
	}
}

func TestShowWindowCmd(t *testing.T) {
	if got := showWindowCmd(true, true); got != 9 {
		t.Fatalf("showWindowCmd(restore=true, iconic=true) = %d, want 9 (SW_RESTORE)", got)
	}
	if got := showWindowCmd(true, false); got != 5 {
		t.Fatalf("showWindowCmd(restore=true, iconic=false) = %d, want 5 (SW_SHOW)", got)
	}
	if got := showWindowCmd(false, true); got != 5 {
		t.Fatalf("showWindowCmd(restore=false, iconic=true) = %d, want 5 (SW_SHOW)", got)
	}
}

func TestComputeGuiWindowVisibleRespectsTrayHide(t *testing.T) {
	oldHidden := guiHiddenToTray.Load()
	oldVis := guiWindowVisible.Load()
	mainHwndMu.Lock()
	oldHwnd := mainHwnd
	mainHwnd = 0
	mainHwndMu.Unlock()
	defer func() {
		guiHiddenToTray.Store(oldHidden)
		guiWindowVisible.Store(oldVis)
		mainHwndMu.Lock()
		mainHwnd = oldHwnd
		mainHwndMu.Unlock()
	}()

	guiHiddenToTray.Store(false)
	if !computeGuiWindowVisible(false) {
		t.Fatal("expected visible when not minimized and not hidden to tray")
	}
	if computeGuiWindowVisible(true) {
		t.Fatal("expected hidden when minimized")
	}
	hideMainWindow()
	if guiWindowVisible.Load() {
		t.Fatal("hideMainWindow must mark guiWindowVisible false")
	}
	// Simulate ConfigEvent{Mode: Windowed, Focused: false} arriving after SW_HIDE.
	if computeGuiWindowVisible(false) {
		t.Fatal("ConfigEvent must not flip visibility back to true while hidden to tray")
	}
	showMainWindow(true)
	if !guiWindowVisible.Load() || !computeGuiWindowVisible(false) {
		t.Fatal("showMainWindow must restore visibility")
	}
}

func TestFindMainWindowAndTrayHideInClosingEventNoDeadlock(t *testing.T) {
	oldHidden := guiHiddenToTray.Load()
	oldVis := guiWindowVisible.Load()
	mainHwndMu.Lock()
	oldHwnd := mainHwnd
	mainHwnd = 0
	mainHwndMu.Unlock()
	defer func() {
		guiHiddenToTray.Store(oldHidden)
		guiWindowVisible.Store(oldVis)
		mainHwndMu.Lock()
		mainHwnd = oldHwnd
		mainHwndMu.Unlock()
	}()

	done := make(chan error, 1)
	go func() {
		w := new(app.Window)
		w.Option(app.Title("TeleWEB"), app.Size(180, 120))
		var ops op.Ops
		var realHwnd uintptr
		postedClose := false
		for {
			e := w.Event()
			switch e := e.(type) {
			case app.DestroyEvent:
				done <- e.Err
				return
			case app.Win32ViewEvent:
				setMainHwnd(e.HWND)
				realHwnd = e.HWND
				if realHwnd != 0 && !postedClose {
					postedClose = true
					go func() {
						time.Sleep(150 * time.Millisecond)
						procPostMessage.Call(realHwnd, 0x0010, 0, 0) // WM_CLOSE
					}()
				}
			case app.ConfigEvent:
				vis := computeGuiWindowVisible(e.Config.Mode == app.Minimized)
				guiWindowVisible.Store(vis)
			case *app.ClosingEvent:
				e.Abort()
				// Force the fallback EnumWindows path while Gio's window thread
				// is blocked in FlushEvents(); GetWindowTextW used to deadlock here.
				setMainHwnd(0)
				found := findMainWindow()
				if found != realHwnd {
					done <- fmt.Errorf("findMainWindow inside ClosingEvent = 0x%x, want 0x%x", found, realHwnd)
					return
				}
				hideMainWindow()
				if computeGuiWindowVisible(false) {
					done <- fmt.Errorf("window remained marked visible after hideMainWindow")
					return
				}
				go func() {
					time.Sleep(200 * time.Millisecond)
					if vis, _, _ := procIsWindowVisible.Call(realHwnd); vis != 0 {
						done <- fmt.Errorf("expected hidden window after WM_CLOSE, IsWindowVisible=%d", vis)
						return
					}
					showMainWindow(true)
					time.Sleep(150 * time.Millisecond)
					if vis, _, _ := procIsWindowVisible.Call(realHwnd); vis == 0 {
						done <- fmt.Errorf("expected visible window after showMainWindow, IsWindowVisible=%d", vis)
						return
					}
					done <- nil
				}()
			case app.FrameEvent:
				e.Frame(&ops)
			}
		}
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("tray hide/restore regression failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("deadlock or timeout handling WM_CLOSE -> hide to tray -> restore")
	}
}

func TestShouldRestoreTrayIcon(t *testing.T) {
	const taskbarMsg = uint32(0xC042)
	const validHwnd = uintptr(0x1234)

	if !shouldRestoreTrayIcon(uintptr(taskbarMsg), taskbarMsg, validHwnd) {
		t.Fatal("expected true when msg matches non-zero taskbarCreatedMsg and valid hwnd")
	}
	if shouldRestoreTrayIcon(0, 0, validHwnd) {
		t.Fatal("WM_NULL (0) must never trigger tray restoration when registration returned 0")
	}
	if shouldRestoreTrayIcon(uintptr(taskbarMsg), taskbarMsg, 0) {
		t.Fatal("zero hwnd must not trigger tray restoration")
	}
	if shouldRestoreTrayIcon(wmUserTray, taskbarMsg, validHwnd) {
		t.Fatal("unrelated message must not trigger tray restoration")
	}
	// On 64-bit platforms, non-zero upper 32 bits must not alias low 32-bit message ID.
	if ^uintptr(0) > 0xffffffff {
		hiMsg := (uintptr(1) << 32) | uintptr(taskbarMsg)
		if shouldRestoreTrayIcon(hiMsg, taskbarMsg, validHwnd) {
			t.Fatal("message with non-zero upper bits must not match uint32 TaskbarCreated")
		}
	}
}

func TestApplyWindowsDarkThemeNoHwnd(t *testing.T) {
	// Should gracefully return without panic when no window is present
	applyWindowsDarkTheme()
}

func TestGuiStateRefreshConcurrentRace(t *testing.T) {
	oldBase := getBaseDir()
	setBaseDir(t.TempDir())
	t.Cleanup(func() { setBaseDir(oldBase) })

	st := &guiState{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10; i++ {
			st.refresh()
		}
	}()
	for i := 0; i < 20; i++ {
		st.mu.Lock()
		_ = st.busy
		_ = st.st.Running
		st.mu.Unlock()
	}
	<-done
}

func TestFormatBytesRussianUnits(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{-5, "0 Б"},
		{0, "0 Б"},
		{999, "999 Б"},
		{1000, "1 КБ"},
		{1500, "1.5 КБ"},
		{1_500_000, "1.5 МБ"},
		{100_000_000, "100 МБ"},
		{2_000_000_000, "2 ГБ"},
		{1_250_000_000_000, "1.25 ТБ"},
	}
	for _, tc := range cases {
		if got := formatBytes(tc.in); got != tc.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestGuiStatusEqualDetectsMediaFlags(t *testing.T) {
	base := Status{PoolSize: 2, DC: map[string]int{"2": 1}}
	same := Status{PoolSize: 2, DC: map[string]int{"2": 1}}
	if !guiStatusEqual(base, same) {
		t.Fatal("identical statuses reported unequal")
	}
	withQueue := Status{PoolSize: 2, MediaQueue: true, DC: map[string]int{"2": 1}}
	if guiStatusEqual(base, withQueue) {
		t.Fatal("MediaQueue change was not detected")
	}
	withDirectDNS := Status{PoolSize: 2, MediaDirectDNS: true, DC: map[string]int{"2": 1}}
	if guiStatusEqual(base, withDirectDNS) {
		t.Fatal("MediaDirectDNS change was not detected")
	}
	withPortErr := Status{PoolSize: 2, PortError: "Порт 17841 занят", DC: map[string]int{"2": 1}}
	if guiStatusEqual(base, withPortErr) {
		t.Fatal("PortError change was not detected")
	}
}

func TestDecodeAppIconPNG(t *testing.T) {
	img, err := decodeAppIconPNG(appIconPNG)
	if err != nil {
		t.Fatalf("decodeAppIconPNG failed: %v", err)
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		t.Fatalf("decoded icon has empty bounds: %v", b)
	}
}

func TestClassifyLogLineColor(t *testing.T) {
	if got := classifyLogLineColor("ERROR: handshake failed"); got != colError {
		t.Fatalf("error line color = %v, want %v", got, colError)
	}
	if got := classifyLogLineColor("local proxy listening on 127.0.0.1:17841"); got != colSuccess {
		t.Fatalf("listening line color = %v, want %v", got, colSuccess)
	}
	if got := classifyLogLineColor("DC2 media=true WSS connected"); got != colAccent {
		t.Fatalf("dc2/wss line color = %v, want %v", got, colAccent)
	}
	// Substring "dc" inside unrelated words must not highlight as DC telemetry.
	if got := classifyLogLineColor("broadcast address abcdef updated"); got != colTextSecondary {
		t.Fatalf("unrelated 'dc' substring highlighted as %v, want %v", got, colTextSecondary)
	}
}

func TestPaletteContrastWCAG(t *testing.T) {
	pals := []struct {
		name string
		pal  guiPalette
	}{
		{"dark_default", buildDarkPalette(winSystemAppearance{})},
		{"light_default", buildLightPalette(winSystemAppearance{})},
		{"dark_system_accent", buildDarkPalette(winSystemAppearance{hasAccent: true, accent: color.NRGBA{R: 0x00, G: 0x20, B: 0x80, A: 0xFF}})},
		{"light_system_accent", buildLightPalette(winSystemAppearance{hasAccent: true, accent: color.NRGBA{R: 0xEE, G: 0xF5, B: 0x00, A: 0xFF}})},
		{"high_contrast", buildHighContrastPalette(winSystemAppearance{})},
	}
	for _, tc := range pals {
		p := tc.pal
		if r := contrastRatio(p.textPrimary, p.cardBg); r < 4.5 {
			t.Errorf("%s: textPrimary on cardBg contrast %.2f < 4.5", tc.name, r)
		}
		if r := contrastRatio(p.textSecondary, p.cardBg); r < 4.5 {
			t.Errorf("%s: textSecondary on cardBg contrast %.2f < 4.5", tc.name, r)
		}
		if r := contrastRatio(p.textTertiary, p.controlBg); r < 4.5 {
			t.Errorf("%s: textTertiary on controlBg contrast %.2f < 4.5", tc.name, r)
		}
		if r := contrastRatio(p.onAccent, p.accent); r < 4.5 {
			t.Errorf("%s: onAccent on accent contrast %.2f < 4.5", tc.name, r)
		}
		if r := contrastRatio(p.accent, p.cardBg); r < 4.5 {
			t.Errorf("%s: accent on cardBg contrast %.2f < 4.5", tc.name, r)
		}
		if r := contrastRatio(p.controlStroke, p.cardBg); r < 3.0 {
			t.Errorf("%s: controlStroke on cardBg contrast %.2f < 3.0", tc.name, r)
		}
		if r := contrastRatio(p.controlStroke, p.controlBg); r < 3.0 {
			t.Errorf("%s: controlStroke on controlBg contrast %.2f < 3.0", tc.name, r)
		}
	}
}

func TestGUIThemeModePersistenceAndURLAllowlist(t *testing.T) {
	oldBase := getBaseDir()
	setBaseDir(t.TempDir())
	t.Cleanup(func() { setBaseDir(oldBase) })

	if got := loadGUIThemeMode(); got != guiThemeSystem {
		t.Fatalf("default theme mode = %q, want %q", got, guiThemeSystem)
	}
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"light", guiThemeLight},
		{"DARK", guiThemeDark},
		{"unexpected", guiThemeSystem},
	} {
		if err := saveGUIThemeMode(tc.in); err != nil {
			t.Fatalf("saveGUIThemeMode(%q): %v", tc.in, err)
		}
		if got := loadGUIThemeMode(); got != tc.want {
			t.Fatalf("loadGUIThemeMode() after %q = %q, want %q", tc.in, got, tc.want)
		}
	}

	if !isAllowedExternalURL("https://github.com/d2-Project/teleweb") {
		t.Fatal("https URL must be allowed")
	}
	if !isAllowedExternalURL("ms-settings:colors") {
		t.Fatal("ms-settings URI must be allowed")
	}
	for _, bad := range []string{"http://example.com", "file:///C:/Windows/cmd.exe", "cmd.exe", ""} {
		if isAllowedExternalURL(bad) {
			t.Fatalf("unsafe URL %q must be rejected", bad)
		}
	}
}

func TestApplyBoolSettingPartialRequestAndRollback(t *testing.T) {
	oldDispatch := apiDispatch
	t.Cleanup(func() { apiDispatch = oldDispatch })

	var captured apiRequest
	calls := 0
	apiDispatch = func(req apiRequest) (any, error) {
		calls++
		captured = req
		if calls == 1 {
			return Status{}, nil
		}
		return nil, fmt.Errorf("disk read-only")
	}

	st := &guiState{settingInFlight: make(map[string]bool)}
	st.swDoH.Value = true
	st.applyBoolSetting(nil, "doh", false, true)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !st.isInFlight("doh") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if captured.Cmd != "set" || captured.DoHEnabled == nil || !*captured.DoHEnabled {
		t.Fatalf("unexpected request: %+v", captured)
	}
	if captured.CFPriority != nil || captured.CFBalance != nil || captured.H2MediaEnabled != nil || captured.CustomCFDomain != nil {
		t.Fatalf("partial toggle request mutated unrelated fields: %+v", captured)
	}
	st.mu.Lock()
	if !st.st.DoHEnabled || len(st.pendingRollbacks) != 0 {
		st.mu.Unlock()
		t.Fatalf("expected DoHEnabled=true and no rollbacks after success")
	}
	st.mu.Unlock()

	// Second toggle fails -> rollback must restore previous switch value on UI thread.
	st.swDoH.Value = false
	st.applyBoolSetting(nil, "doh", true, false)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !st.isInFlight("doh") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	st.mu.Lock()
	if len(st.pendingRollbacks) != 1 {
		st.mu.Unlock()
		t.Fatalf("expected 1 queued rollback, got %d", len(st.pendingRollbacks))
	}
	for _, fn := range st.pendingRollbacks {
		fn(st)
	}
	st.pendingRollbacks = nil
	gotVal := st.swDoH.Value
	gotMsg := st.saveMsg
	st.mu.Unlock()
	if !gotVal {
		t.Fatalf("rollback did not restore swDoH.Value to true")
	}
	if !strings.HasPrefix(gotMsg, "Ошибка:") {
		t.Fatalf("expected error message on failure, got %q", gotMsg)
	}
}

func TestTextConfigDirtyAndFilterLogLines(t *testing.T) {
	if isTextConfigDirty("a.com", "w.dev", "2:1.1.1.1", " a.com ", "w.dev", "2:1.1.1.1") {
		t.Fatal("trimmed identical values must not be dirty")
	}
	if !isTextConfigDirty("b.com", "w.dev", "2:1.1.1.1", "a.com", "w.dev", "2:1.1.1.1") {
		t.Fatal("changed domain must be dirty")
	}

	sample := strings.Join([]string{
		"proxy started on 17841",
		"ERROR: handshake failed",
		"DC2 WSS connected",
		"ordinary line",
	}, "\n")
	joinedErr, total, errCnt, wssCnt := filterLogLines(sample, logFilterErrors)
	if total != 4 || errCnt != 1 || wssCnt != 1 || joinedErr != "ERROR: handshake failed" {
		t.Fatalf("error filter = (%q, total=%d, err=%d, wss=%d)", joinedErr, total, errCnt, wssCnt)
	}
	joinedWSS, _, _, _ := filterLogLines(sample, logFilterWSS)
	if joinedWSS != "DC2 WSS connected" {
		t.Fatalf("wss filter = %q", joinedWSS)
	}
}

func TestHandleTraySessionMessage(t *testing.T) {
	prevRan := trayShutdownRan.Swap(false)
	prevIn := trayInShutdown.Swap(false)
	t.Cleanup(func() {
		trayShutdownRan.Store(prevRan)
		trayInShutdown.Store(prevIn)
	})

	calls := 0
	onShutdown := func() { calls++ }

	// WM_QUERYENDSESSION must approve shutdown (1) without terminating early.
	if handled, ret := handleTraySessionMessage(wmQueryEndSession, 0, onShutdown); !handled || ret != 1 || calls != 0 {
		t.Fatalf("WM_QUERYENDSESSION = (%v, %d, calls=%d), want (true, 1, 0)", handled, ret, calls)
	}
	// Cancelled WM_ENDSESSION (wParam == 0) must not tear down the proxy.
	if handled, ret := handleTraySessionMessage(wmEndSession, 0, onShutdown); !handled || ret != 0 || calls != 0 || trayInShutdown.Load() {
		t.Fatalf("cancelled WM_ENDSESSION = (%v, %d, calls=%d, inShutdown=%v)", handled, ret, calls, trayInShutdown.Load())
	}
	// Confirmed WM_ENDSESSION (wParam == 1) must run shutdown exactly once.
	if handled, ret := handleTraySessionMessage(wmEndSession, 1, onShutdown); !handled || ret != 0 || calls != 1 || !trayInShutdown.Load() {
		t.Fatalf("confirmed WM_ENDSESSION = (%v, %d, calls=%d, inShutdown=%v)", handled, ret, calls, trayInShutdown.Load())
	}
	if handled, ret := handleTraySessionMessage(wmEndSession, 1, onShutdown); !handled || ret != 0 || calls != 1 {
		t.Fatalf("duplicate WM_ENDSESSION must be idempotent: (%v, %d, calls=%d)", handled, ret, calls)
	}
	if handled, _ := handleTraySessionMessage(0x0010, 0, onShutdown); handled {
		t.Fatal("WM_CLOSE must not be handled by handleTraySessionMessage")
	}
}

func TestHandleTrayPowerMessage(t *testing.T) {
	prev := trayLastResumeNs.Swap(0)
	t.Cleanup(func() { trayLastResumeNs.Store(prev) })

	calls := 0
	onResume := func() { calls++ }
	base := int64(10 * time.Second)

	if handled, _ := handleTrayPowerMessage(0x0010, pbtAPMResumeAutomatic, base, onResume); handled || calls != 0 {
		t.Fatalf("WM_CLOSE must not be handled: handled=%v calls=%d", handled, calls)
	}
	if handled, _ := handleTrayPowerMessage(wmPowerBroadcast, 0x000A, base, onResume); handled || calls != 0 {
		t.Fatalf("unrelated PBT event must not be handled: handled=%v calls=%d", handled, calls)
	}
	if handled, ret := handleTrayPowerMessage(wmPowerBroadcast, pbtAPMResumeAutomatic, base, onResume); !handled || ret != 1 || calls != 1 {
		t.Fatalf("PBT_APMRESUMEAUTOMATIC = (%v, %d, calls=%d), want (true, 1, 1)", handled, ret, calls)
	}
	// Paired PBT_APMRESUMESUSPEND inside 3s debounce window must return TRUE without firing twice.
	if handled, ret := handleTrayPowerMessage(wmPowerBroadcast, pbtAPMResumeSuspend, base+int64(time.Second), onResume); !handled || ret != 1 || calls != 1 {
		t.Fatalf("debounced PBT_APMRESUMESUSPEND = (%v, %d, calls=%d), want (true, 1, 1)", handled, ret, calls)
	}
	// After debounce expires, resume fires again.
	if handled, ret := handleTrayPowerMessage(wmPowerBroadcast, pbtAPMResumeSuspend, base+int64(trayResumeDebounce)+1, onResume); !handled || ret != 1 || calls != 2 {
		t.Fatalf("post-debounce PBT_APMRESUMESUSPEND = (%v, %d, calls=%d), want (true, 1, 2)", handled, ret, calls)
	}
}
