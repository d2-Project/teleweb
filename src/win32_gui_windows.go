//go:build windows && nativegui

package main

// Win32 integration for the native desktop window: the single instance mutex,
// the system tray icon and its menu, the DWM dark title bar, the window
// show/hide helpers and the elevation restart. It lives apart from
// sys_windows.go, which holds what the daemon needs, and is compiled only for
// the GUI variant so a service build carries none of it.

import (
	_ "embed"
	"fmt"
	"image/color"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed app_icon.png
var appIconPNG []byte

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	shell32                      = windows.NewLazySystemDLL("shell32.dll")
	dwmapi                       = windows.NewLazySystemDLL("dwmapi.dll")
	procCreateMutex              = kernel32.NewProc("CreateMutexW")
	procCloseHandle              = kernel32.NewProc("CloseHandle")
	procGetModuleHandle          = kernel32.NewProc("GetModuleHandleW")
	procSetProcessShutdownParams = kernel32.NewProc("SetProcessShutdownParameters")

	procFindWindow                  = user32.NewProc("FindWindowW")
	procShowWindowAsync             = user32.NewProc("ShowWindowAsync")
	procSetFgWindow                 = user32.NewProc("SetForegroundWindow")
	procLoadIcon                    = user32.NewProc("LoadIconW")
	procDestroyIcon                 = user32.NewProc("DestroyIcon")
	procCreateIconFromResourceEx    = user32.NewProc("CreateIconFromResourceEx")
	procDefWindowProc               = user32.NewProc("DefWindowProcW")
	procRegisterClassEx             = user32.NewProc("RegisterClassExW")
	procCreateWindowEx              = user32.NewProc("CreateWindowExW")
	procDestroyWindow               = user32.NewProc("DestroyWindow")
	procGetMessage                  = user32.NewProc("GetMessageW")
	procTranslateMessage            = user32.NewProc("TranslateMessage")
	procDispatchMessage             = user32.NewProc("DispatchMessageW")
	procPostQuitMessage             = user32.NewProc("PostQuitMessage")
	procPostMessage                 = user32.NewProc("PostMessageW")
	procGetCursorPos                = user32.NewProc("GetCursorPos")
	procCreatePopupMenu             = user32.NewProc("CreatePopupMenu")
	procAppendMenu                  = user32.NewProc("AppendMenuW")
	procTrackPopupMenuEx            = user32.NewProc("TrackPopupMenuEx")
	procDestroyMenu                 = user32.NewProc("DestroyMenu")
	procGetWindowThreadProcessId    = user32.NewProc("GetWindowThreadProcessId")
	procEnumWindows                 = user32.NewProc("EnumWindows")
	procIsWindow                    = user32.NewProc("IsWindow")
	procIsWindowVisible             = user32.NewProc("IsWindowVisible")
	procIsIconic                    = user32.NewProc("IsIconic")
	procInternalGetWindowText       = user32.NewProc("InternalGetWindowText")
	procRegisterWindowMessage       = user32.NewProc("RegisterWindowMessageW")
	procChangeWindowMessageFilterEx = user32.NewProc("ChangeWindowMessageFilterEx")
	procSystemParametersInfo        = user32.NewProc("SystemParametersInfoW")
	procGetSysColor                 = user32.NewProc("GetSysColor")

	procShellNotifyIcon = shell32.NewProc("Shell_NotifyIconW")
	procShellExecute    = shell32.NewProc("ShellExecuteW")

	procDwmSetAttr = dwmapi.NewProc("DwmSetWindowAttribute")
)

// ---------------------- Windows Modern Integration -------------------------

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

var (
	mainHwnd         uintptr
	mainHwndMu       sync.Mutex
	trayShellMu      sync.Mutex // serializes Shell_NotifyIconW RPCs; lock order: trayShellMu -> trayMu
	trayMu           sync.Mutex
	trayNID          notifyIconDataW
	trayHwnd         uintptr
	trayActive       bool
	trayTipText      = "TeleWEB: прозрачный WSS транспорт"
	trayOnToggleFn   func()
	trayOnQuitFn     func()
	trayQuitStarted  atomic.Bool
	trayInShutdown   atomic.Bool
	trayShutdownRan  atomic.Bool
	trayLastResumeNs atomic.Int64
	singleMutexH     uintptr
)

const (
	wmQueryEndSession     = 0x0011
	wmEndSession          = 0x0016
	wmPowerBroadcast      = 0x0218
	pbtAPMResumeSuspend   = 0x0007
	pbtAPMResumeAutomatic = 0x0012
	trayResumeDebounce    = 3 * time.Second
	// Highest user-application shutdown priority so WinDivert tears down cleanly
	// before Windows stops dependent services during reboot/logoff.
	shutdownPriorityFirst = 0x03FF
)

// handleTrayPowerMessage handles Windows suspend-resume notifications with a
// short debounce so paired PBT_APMRESUMEAUTOMATIC / PBT_APMRESUMESUSPEND
// events trigger a single asynchronous wake reset.
func handleTrayPowerMessage(msg, wParam uintptr, nowNs int64, onResume func()) (handled bool, ret uintptr) {
	if msg != wmPowerBroadcast {
		return false, 0
	}
	if wParam != pbtAPMResumeAutomatic && wParam != pbtAPMResumeSuspend {
		return false, 0
	}
	for {
		last := trayLastResumeNs.Load()
		if last != 0 && nowNs >= last && nowNs-last < int64(trayResumeDebounce) {
			return true, 1
		}
		if trayLastResumeNs.CompareAndSwap(last, nowNs) {
			if onResume != nil {
				onResume()
			}
			return true, 1
		}
	}
}

// handleTraySessionMessage handles Windows session-ending notifications.
// WM_QUERYENDSESSION returns TRUE (1) without terminating so other apps can
// still cancel shutdown; cleanup runs only once WM_ENDSESSION confirms wParam != 0.
func handleTraySessionMessage(msg, wParam uintptr, onShutdown func()) (handled bool, ret uintptr) {
	switch msg {
	case wmQueryEndSession:
		return true, 1
	case wmEndSession:
		if wParam != 0 && trayShutdownRan.CompareAndSwap(false, true) {
			trayInShutdown.Store(true)
			if onShutdown != nil {
				onShutdown()
			}
		}
		return true, 0
	default:
		return false, 0
	}
}

func setMainHwnd(hwnd uintptr) {
	mainHwndMu.Lock()
	mainHwnd = hwnd
	mainHwndMu.Unlock()
}

// readWindowTitleNoMsg reads a window title directly from the kernel buffer
// without sending WM_GETTEXT. Calling GetWindowTextW on a same-process window
// deadlocks whenever Gio's window thread is blocked inside FlushEvents().
func readWindowTitleNoMsg(hwnd uintptr) string {
	if procInternalGetWindowText.Find() != nil {
		return ""
	}
	var buf [128]uint16
	if n, _, _ := procInternalGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); n > 0 {
		return windows.UTF16ToString(buf[:n])
	}
	return ""
}

func isWindowIconic(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := procIsIconic.Call(hwnd)
	return r != 0
}

var enumWindowsCallback = syscall.NewCallback(func(hwnd, lParam uintptr) uintptr {
	var wndPid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&wndPid)))
	trayMu.Lock()
	isTray := (hwnd == trayHwnd)
	trayMu.Unlock()
	if wndPid == windows.GetCurrentProcessId() && !isTray {
		if vis, _, _ := procIsWindowVisible.Call(hwnd); vis != 0 {
			if readWindowTitleNoMsg(hwnd) == "TeleWEB" {
				setMainHwnd(hwnd)
				return 0 // stop enumeration
			}
		}
	}
	return 1 // continue
})

func findMainWindow() uintptr {
	mainHwndMu.Lock()
	h := mainHwnd
	mainHwndMu.Unlock()
	if h != 0 {
		if r, _, _ := procIsWindow.Call(h); r != 0 {
			return h
		}
		mainHwndMu.Lock()
		if mainHwnd == h {
			mainHwnd = 0
		}
		mainHwndMu.Unlock()
	}

	procEnumWindows.Call(enumWindowsCallback, 0)

	mainHwndMu.Lock()
	defer mainHwndMu.Unlock()
	return mainHwnd
}

func findAnyTeleWEBWindow() uintptr {
	if h := findMainWindow(); h != 0 {
		return h
	}
	title, _ := windows.UTF16PtrFromString("TeleWEB")
	h, _, _ := procFindWindow.Call(0, uintptr(unsafe.Pointer(title)))
	return h
}

var (
	iconMu      sync.Mutex
	iconCache16 uintptr
	iconCache32 uintptr
)

func getAppIcon(size int) uintptr {
	iconMu.Lock()
	defer iconMu.Unlock()
	if size == 16 {
		if iconCache16 == 0 {
			iconCache16 = loadAppIcon(16)
		}
		return iconCache16
	}
	if iconCache32 == 0 {
		iconCache32 = loadAppIcon(32)
	}
	return iconCache32
}

func destroyCachedIcons() {
	iconMu.Lock()
	if iconCache16 != 0 {
		procDestroyIcon.Call(iconCache16)
		iconCache16 = 0
	}
	if iconCache32 != 0 {
		procDestroyIcon.Call(iconCache32)
		iconCache32 = 0
	}
	iconMu.Unlock()
}

func loadAppIcon(size int) uintptr {
	if len(appIconPNG) > 0 {
		hIcon, _, _ := procCreateIconFromResourceEx.Call(
			uintptr(unsafe.Pointer(&appIconPNG[0])),
			uintptr(len(appIconPNG)),
			1,          // fIcon = TRUE
			0x00030000, // dwVersion
			uintptr(size),
			uintptr(size),
			0, // flags
		)
		if hIcon != 0 {
			return hIcon
		}
	}
	hMod, _, _ := procGetModuleHandle.Call(0)
	hIcon, _, _ := procLoadIcon.Call(hMod, 1)
	if hIcon == 0 {
		hIcon, _, _ = procLoadIcon.Call(0, 32512)
	}
	return hIcon
}

func setMainWindowIcon(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	go func() {
		hIconBig := getAppIcon(32)
		hIconSm := getAppIcon(16)
		const (
			wmSetIcon = 0x0080
			iconSmall = 0
			iconBig   = 1
		)
		if hIconBig != 0 {
			procPostMessage.Call(hwnd, wmSetIcon, iconBig, hIconBig)
		}
		if hIconSm != 0 {
			procPostMessage.Call(hwnd, wmSetIcon, iconSmall, hIconSm)
		}
	}()
}

// guiThemeMode values persisted in <baseDir>/gui_theme.
const (
	guiThemeSystem = "system"
	guiThemeDark   = "dark"
	guiThemeLight  = "light"
)

func normalizeGUIThemeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case guiThemeDark:
		return guiThemeDark
	case guiThemeLight:
		return guiThemeLight
	default:
		return guiThemeSystem
	}
}

func loadGUIThemeMode() string {
	b, err := os.ReadFile(path("gui_theme"))
	if err != nil {
		return guiThemeSystem
	}
	return normalizeGUIThemeMode(string(b))
}

func saveGUIThemeMode(mode string) error {
	norm := normalizeGUIThemeMode(mode)
	return writeFileAtomic(path("gui_theme"), []byte(norm+"\n"), 0600)
}

type winSystemAppearance struct {
	light           bool
	highContrast    bool
	accent          color.NRGBA
	hasAccent       bool
	hcWindowBg      color.NRGBA
	hcWindowText    color.NRGBA
	hcButtonFace    color.NRGBA
	hcButtonText    color.NRGBA
	hcHighlight     color.NRGBA
	hcHighlightText color.NRGBA
	hcHotlight      color.NRGBA
	hcGrayText      color.NRGBA
}

func colorFromCOLORREF(v uint32) color.NRGBA {
	return color.NRGBA{
		R: byte(v & 0xFF),
		G: byte((v >> 8) & 0xFF),
		B: byte((v >> 16) & 0xFF),
		A: 0xFF,
	}
}

func colorToCOLORREF(c color.NRGBA) uint32 {
	return uint32(c.R) | uint32(c.G)<<8 | uint32(c.B)<<16
}

func getSysColorNRGBA(index uintptr) color.NRGBA {
	v, _, _ := procGetSysColor.Call(index)
	return colorFromCOLORREF(uint32(v))
}

func readSystemAppearance() winSystemAppearance {
	var out winSystemAppearance
	// Check High Contrast first (SPI_GETHIGHCONTRAST = 0x0042, HCF_HIGHCONTRASTON = 1).
	type highContrastW struct {
		cbSize            uint32
		dwFlags           uint32
		lpszDefaultScheme *uint16
	}
	var hc highContrastW
	hc.cbSize = uint32(unsafe.Sizeof(hc))
	const (
		spiGetHighContrast = 0x0042
		hcfHighContrastOn  = 0x00000001
	)
	if r, _, _ := procSystemParametersInfo.Call(spiGetHighContrast, uintptr(hc.cbSize), uintptr(unsafe.Pointer(&hc)), 0); r != 0 && hc.dwFlags&hcfHighContrastOn != 0 {
		out.highContrast = true
		out.hcWindowBg = getSysColorNRGBA(5)       // COLOR_WINDOW
		out.hcWindowText = getSysColorNRGBA(8)     // COLOR_WINDOWTEXT
		out.hcButtonFace = getSysColorNRGBA(15)    // COLOR_BTNFACE
		out.hcButtonText = getSysColorNRGBA(18)    // COLOR_BTNTEXT
		out.hcHighlight = getSysColorNRGBA(13)     // COLOR_HIGHLIGHT
		out.hcHighlightText = getSysColorNRGBA(14) // COLOR_HIGHLIGHTTEXT
		out.hcHotlight = getSysColorNRGBA(26)      // COLOR_HOTLIGHT
		out.hcGrayText = getSysColorNRGBA(17)      // COLOR_GRAYTEXT
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetIntegerValue("AppsUseLightTheme"); err == nil {
			out.light = v != 0
		}
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\DWM`, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetIntegerValue("AccentColor"); err == nil {
			// DWM AccentColor is stored as 0xAABBGGRR.
			out.accent = colorFromCOLORREF(uint32(v))
			out.hasAccent = true
		}
		_ = k.Close()
	}
	return out
}

func isAllowedExternalURL(raw string) bool {
	s := strings.TrimSpace(raw)
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "ms-settings:")
}

func openExternalURL(rawURL string) error {
	if !isAllowedExternalURL(rawURL) {
		return fmt.Errorf("unsupported URL scheme: %s", rawURL)
	}
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(strings.TrimSpace(rawURL))
	if err != nil {
		return err
	}
	const swShowNormal = 1
	r, _, _ := procShellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, uintptr(swShowNormal))
	if r <= 32 {
		return fmt.Errorf("ShellExecute failed (code %d)", r)
	}
	return nil
}

// applyWindowDWMTheme synchronizes the native Win32 frame with the active palette.
// Mica backdrop attributes are omitted because Gio's D3D11 swapchain is opaque.
func applyWindowDWMTheme(dark bool, captionCol, borderCol color.NRGBA) {
	hwnd := findMainWindow()
	if hwnd == 0 {
		return
	}
	setMainWindowIcon(hwnd)
	var darkMode uint32
	if dark {
		darkMode = 1
	}
	// DWMWA_USE_IMMERSIVE_DARK_MODE (20 on Win10 1903+/Win11, 19 on Win10 1809)
	r, _, _ := procDwmSetAttr.Call(hwnd, 20, uintptr(unsafe.Pointer(&darkMode)), unsafe.Sizeof(darkMode))
	if r != 0 {
		procDwmSetAttr.Call(hwnd, 19, uintptr(unsafe.Pointer(&darkMode)), unsafe.Sizeof(darkMode))
	}
	// DWMWA_CAPTION_COLOR (35) and DWMWA_BORDER_COLOR (34) expect COLORREF (0x00BBGGRR).
	caption := colorToCOLORREF(captionCol)
	procDwmSetAttr.Call(hwnd, 35, uintptr(unsafe.Pointer(&caption)), unsafe.Sizeof(caption))
	border := colorToCOLORREF(borderCol)
	procDwmSetAttr.Call(hwnd, 34, uintptr(unsafe.Pointer(&border)), unsafe.Sizeof(border))
	// DWMWA_WINDOW_CORNER_PREFERENCE (33) = DWMWCP_ROUND (2)
	var cornerPref uint32 = 2
	procDwmSetAttr.Call(hwnd, 33, uintptr(unsafe.Pointer(&cornerPref)), unsafe.Sizeof(cornerPref))
}

func applyWindowsDarkTheme() {
	applyWindowDWMTheme(true, color.NRGBA{R: 0x18, G: 0x18, B: 0x18, A: 0xFF}, color.NRGBA{R: 0x34, G: 0x34, B: 0x34, A: 0xFF})
}

var (
	guiWindowVisible atomic.Bool
	guiHiddenToTray  atomic.Bool
	guiWakeCh        = make(chan struct{}, 1)
)

func init() {
	guiWindowVisible.Store(true)
}

func computeGuiWindowVisible(minimized bool) bool {
	if minimized || guiHiddenToTray.Load() {
		return false
	}
	mainHwndMu.Lock()
	h := mainHwnd
	mainHwndMu.Unlock()
	if h != 0 && isWindowIconic(h) {
		return false
	}
	return true
}

func showWindowCmd(restore, iconic bool) uintptr {
	const (
		swShow    = 5
		swRestore = 9
	)
	if restore && iconic {
		return swRestore
	}
	return swShow
}

func notifyGuiWake() {
	select {
	case guiWakeCh <- struct{}{}:
	default:
	}
}

func showMainWindow(restore bool) {
	guiHiddenToTray.Store(false)
	guiWindowVisible.Store(true)
	notifyGuiWake()
	hwnd := findMainWindow()
	if hwnd == 0 {
		return
	}
	setMainWindowIcon(hwnd)
	cmd := showWindowCmd(restore, isWindowIconic(hwnd))
	procShowWindowAsync.Call(hwnd, cmd)
	procSetFgWindow.Call(hwnd)
}

func bringExistingWindowToFront() {
	hwnd := findAnyTeleWEBWindow()
	if hwnd == 0 {
		return
	}
	cmd := showWindowCmd(true, isWindowIconic(hwnd))
	procShowWindowAsync.Call(hwnd, cmd)
	procSetFgWindow.Call(hwnd)
}

func hideMainWindow() {
	guiHiddenToTray.Store(true)
	guiWindowVisible.Store(false)
	hwnd := findMainWindow()
	if hwnd == 0 {
		return
	}
	const SW_HIDE = 0
	procShowWindowAsync.Call(hwnd, uintptr(SW_HIDE))
}

func restartElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	args, _ := windows.UTF16PtrFromString("gui --replace")
	const SW_SHOWNORMAL = 1
	r, _, _ := procShellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(args)), 0, uintptr(SW_SHOWNORMAL))
	if r > 32 {
		finishElevatedRestart()
		return nil
	}
	return fmt.Errorf("elevation failed or was cancelled (code %d)", r)
}

// finishElevatedRestart is separated so the ordering -- hooks before exit --
// can be asserted in a test without actually terminating the test process.
var elevatedExit = os.Exit

func finishElevatedRestart() {
	// The elevated process is a separate instance: without this the old GUI
	// exits via os.Exit and skips every defer in cmdGui, leaving its child
	// tgws serve, the tray icon and the single-instance mutex behind.
	runShutdownHooks()
	elevatedExit(0)
}

func hasCLIArg(flag string) bool {
	for _, a := range os.Args[1:] {
		if a == flag {
			return true
		}
	}
	return false
}

func acquireSingleInstance() (func(), bool) {
	name, _ := windows.UTF16PtrFromString("Local\\TeleWEB_SingleInstance_Mutex")
	const ERROR_ALREADY_EXISTS = 183
	maxAttempts := 1
	if hasCLIArg("--replace") {
		// Elevated replacement may start before the non-elevated instance
		// reaches finishElevatedRestart() and closes singleMutexH.
		maxAttempts = 40
	}
	for attempt := 0; attempt < maxAttempts; attempt++ {
		h, _, err := procCreateMutex.Call(0, 1, uintptr(unsafe.Pointer(name)))
		if h == 0 {
			return func() {}, true
		}
		if err != syscall.Errno(ERROR_ALREADY_EXISTS) {
			singleMutexH = h
			return func() {
				if singleMutexH != 0 {
					procCloseHandle.Call(singleMutexH)
					singleMutexH = 0
				}
			}, true
		}
		procCloseHandle.Call(h)
		if attempt+1 < maxAttempts {
			time.Sleep(50 * time.Millisecond)
		}
	}
	bringExistingWindowToFront()
	return nil, false
}

const (
	wmUserTray      = 0x0400 + 101
	msgfltAllow     = 1
	nimAdd          = 0
	nimModify       = 1
	nimDelete       = 2
	nifMessage      = 0x00000001
	nifIcon         = 0x00000002
	nifTip          = 0x00000004
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	tpmReturnCmd    = 0x0100
	tpmRightButton  = 0x0002
	mfString        = 0x00000000
	mfSeparator     = 0x00000800
	mfGrayed        = 0x00000001
)

func setupSystemTray(title string, onToggle func(), onQuit func()) func() {
	trayMu.Lock()
	trayOnToggleFn = onToggle
	trayOnQuitFn = onQuit
	trayMu.Unlock()

	ready := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		taskbarMsgName, _ := windows.UTF16PtrFromString("TaskbarCreated")
		regMsgRet, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(taskbarMsgName)))
		taskbarCreatedMsg := uint32(regMsgRet)

		className, _ := windows.UTF16PtrFromString("TeleWEB_Tray_Window_Class")
		hMod, _, _ := procGetModuleHandle.Call(0)
		hIcon := getAppIcon(16)

		wndProc := syscall.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
			switch msg {
			case wmUserTray:
				switch lParam {
				case wmLButtonUp, wmLButtonDblClk:
					showMainWindow(true)
					return 0
				case wmRButtonUp:
					var pt struct{ x, y int32 }
					procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
					procSetFgWindow.Call(hwnd)
					hMenu, _, _ := procCreatePopupMenu.Call()
					if hMenu == 0 {
						return 0
					}

					mTitle, _ := windows.UTF16PtrFromString("Показать TeleWEB")
					procAppendMenu.Call(hMenu, mfString, 101, uintptr(unsafe.Pointer(mTitle)))
					procAppendMenu.Call(hMenu, mfSeparator, 0, 0)

					trayMu.Lock()
					curTip := trayTipText
					act := trayActive
					trayMu.Unlock()

					mStatus, _ := windows.UTF16PtrFromString(curTip)
					procAppendMenu.Call(hMenu, mfString|mfGrayed, 102, uintptr(unsafe.Pointer(mStatus)))

					toggleLabel := "Запустить"
					if act {
						toggleLabel = "Остановить"
					}
					mToggle, _ := windows.UTF16PtrFromString(toggleLabel)
					procAppendMenu.Call(hMenu, mfString, 103, uintptr(unsafe.Pointer(mToggle)))

					procAppendMenu.Call(hMenu, mfSeparator, 0, 0)
					mQuit, _ := windows.UTF16PtrFromString("Выход")
					procAppendMenu.Call(hMenu, mfString, 105, uintptr(unsafe.Pointer(mQuit)))

					cmd, _, _ := procTrackPopupMenuEx.Call(hMenu, tpmReturnCmd|tpmRightButton, uintptr(pt.x), uintptr(pt.y), hwnd, 0)
					procPostMessage.Call(hwnd, 0, 0, 0) // WM_NULL: ensures tray menu dismisses cleanly
					procDestroyMenu.Call(hMenu)

					switch cmd {
					case 101:
						showMainWindow(true)
					case 103:
						trayMu.Lock()
						fn := trayOnToggleFn
						trayMu.Unlock()
						if fn != nil {
							go fn()
						}
					case 105:
						trayMu.Lock()
						fn := trayOnQuitFn
						trayMu.Unlock()
						if fn != nil && trayQuitStarted.CompareAndSwap(false, true) {
							go fn()
						}
					}
					return 0
				}
			case 0x0010: // WM_CLOSE
				procDestroyWindow.Call(hwnd)
				return 0
			case 0x0002: // WM_DESTROY
				procPostQuitMessage.Call(0)
				return 0
			default:
				if handled, ret := handleTraySessionMessage(msg, wParam, func() {
					// Remove the tray icon outside runShutdownHooks() so trayCleanup
					// never posts WM_CLOSE back onto this blocked window thread.
					trayShellMu.Lock()
					trayMu.Lock()
					nid := trayNID
					valid := (trayHwnd == hwnd)
					if valid {
						trayHwnd = 0
					}
					trayMu.Unlock()
					if valid {
						procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
					}
					trayShellMu.Unlock()
					runShutdownHooks()
				}); handled {
					return ret
				}
				if handled, ret := handleTrayPowerMessage(msg, wParam, time.Now().UnixNano(), func() {
					go resetTransientStateOnWake("Windows power resume")
				}); handled {
					return ret
				}
				if shouldRestoreTrayIcon(msg, taskbarCreatedMsg, hwnd) {
					trayShellMu.Lock()
					trayMu.Lock()
					var nid notifyIconDataW
					valid := (trayHwnd == hwnd)
					if valid {
						nid = trayNID
					}
					trayMu.Unlock()
					if valid {
						if r, _, err := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); r == 0 {
							logf("tray: restore NIM_ADD failed: %v", err)
						}
					}
					trayShellMu.Unlock()
					return 0
				}
			}
			r, _, _ := procDefWindowProc.Call(hwnd, msg, wParam, lParam)
			return r
		})

		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   wndProc,
			hInstance:     hMod,
			hIcon:         getAppIcon(32),
			hIconSm:       hIcon,
			lpszClassName: className,
		}
		procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))

		// Hidden top-level window (parent=0) rather than HWND_MESSAGE so Explorer's
		// TaskbarCreated broadcast reaches the window across shell restarts.
		hwnd, _, _ := procCreateWindowEx.Call(
			0,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(className)),
			0, 0, 0, 0, 0,
			0,
			0,
			hMod,
			0,
		)
		if hwnd != 0 && procSetProcessShutdownParams.Find() == nil {
			_, _, _ = procSetProcessShutdownParams.Call(shutdownPriorityFirst, 0)
		}
		if hwnd != 0 && procChangeWindowMessageFilterEx.Find() == nil {
			if taskbarCreatedMsg != 0 {
				_, _, _ = procChangeWindowMessageFilterEx.Call(hwnd, uintptr(taskbarCreatedMsg), msgfltAllow, 0)
			}
			// Allow tray callback messages when running elevated (UIPI).
			_, _, _ = procChangeWindowMessageFilterEx.Call(hwnd, uintptr(wmUserTray), msgfltAllow, 0)
		}

		trayShellMu.Lock()
		trayMu.Lock()
		trayHwnd = hwnd
		trayNID.cbSize = uint32(unsafe.Sizeof(trayNID))
		trayNID.hWnd = hwnd
		trayNID.uID = 1
		trayNID.uFlags = nifMessage | nifIcon | nifTip
		trayNID.uCallbackMessage = wmUserTray
		trayNID.hIcon = hIcon
		copyUTF16(trayNID.szTip[:], title)
		nid := trayNID
		trayMu.Unlock()
		if hwnd != 0 {
			if r, _, err := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); r == 0 {
				logf("tray: NIM_ADD failed: %v", err)
			}
		}
		trayShellMu.Unlock()

		close(ready)

		var msg struct {
			hwnd    uintptr
			message uint32
			wParam  uintptr
			lParam  uintptr
			time    uint32
			pt      struct{ x, y int32 }
		}
		for {
			res, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(res) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()

	<-ready
	return func() {
		trayShellMu.Lock()
		trayMu.Lock()
		hwnd := trayHwnd
		nid := trayNID
		trayHwnd = 0
		trayMu.Unlock()
		if hwnd != 0 {
			procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		}
		trayShellMu.Unlock()
		if hwnd != 0 && !trayInShutdown.Load() {
			procPostMessage.Call(hwnd, 0x0010, 0, 0)
			select {
			case <-done:
			case <-time.After(500 * time.Millisecond):
			}
		}
		destroyCachedIcons()
	}
}

func shouldRestoreTrayIcon(msg uintptr, taskbarCreatedMsg uint32, hwnd uintptr) bool {
	return taskbarCreatedMsg != 0 && hwnd != 0 && msg == uintptr(taskbarCreatedMsg)
}

func updateSystemTray(active bool, tip string) {
	trayMu.Lock()
	if trayActive == active && trayTipText == tip {
		trayMu.Unlock()
		return
	}
	trayMu.Unlock()

	trayShellMu.Lock()
	defer trayShellMu.Unlock()
	trayMu.Lock()
	if trayActive == active && trayTipText == tip {
		trayMu.Unlock()
		return
	}
	trayActive = active
	trayTipText = tip
	hwnd := trayHwnd
	var nid notifyIconDataW
	if hwnd != 0 {
		copyUTF16(trayNID.szTip[:], tip)
		nid = trayNID
	}
	trayMu.Unlock()
	if hwnd != 0 {
		procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	}
}

// copyUTF16 fills a fixed-size shell string field, always leaving the NUL
// terminator: Shell_NotifyIcon treats these fields as C strings, and a
// truncated tip without a terminator would be read past its end.
func copyUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	if n := copy(dst, windows.StringToUTF16(s)); n == len(dst) {
		dst[len(dst)-1] = 0
	}
}
