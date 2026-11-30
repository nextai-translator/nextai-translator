package sys

import (
	"syscall"
	"unsafe"
)

var (
	procGetWindowLongPtr = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtr = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procDwmSetAttribute  = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

const (
	gwlStyle        = ^uintptr(15) // GWL_STYLE, -16
	wsPopup         = 0x80000000
	wsCaption       = 0x00C00000
	wsThickFrame    = 0x00040000
	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020

	dwmaCornerPreference = 33 // DWMWA_WINDOW_CORNER_PREFERENCE
	dwmcpDoNotRound      = 1  // DWMWCP_DONOTROUND
)

// DropCaption makes a frameless window, hwnd, a popup without a caption.
// MyGo keeps WS_CAPTION on one and hides the title bar, and Windows keeps
// a window with a caption, or an overlapped one (which counts as having
// one), at least SM_CYMIN (39 pixels at 100%) tall: the 20x20 selection
// icon came out 20x39. Its corners are square, as the Tauri app's popup:
// Windows 11 rounds a tool window's, which made the icon a circle.
func DropCaption(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	if procDwmSetAttribute.Find() == nil {
		pref := uint32(dwmcpDoNotRound)
		procDwmSetAttribute.Call(hwnd, dwmaCornerPreference, uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))
	}
	style, _, _ := procGetWindowLongPtr.Call(hwnd, gwlStyle)
	want := style&^(wsCaption|wsThickFrame) | wsPopup
	if want == style {
		return
	}
	procSetWindowLongPtr.Call(hwnd, gwlStyle, want)
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChanged)
}
