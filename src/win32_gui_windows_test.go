//go:build windows && nativegui

package main

import (
	"fmt"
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

	// Post tray click and TaskbarCreated restore messages; must handle smoothly without stalling.
	procPostMessage.Call(hwnd, wmUserTray, 1, wmLButtonUp)
	if taskbarName, err := windows.UTF16PtrFromString("TaskbarCreated"); err == nil {
		if msgID, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(taskbarName))); msgID != 0 {
			procPostMessage.Call(hwnd, msgID, 0, 0)
		}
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
