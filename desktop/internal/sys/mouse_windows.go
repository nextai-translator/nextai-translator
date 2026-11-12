package sys

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	procSetWindowsHookEx = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx   = user32.NewProc("CallNextHookEx")
	procGetMessage       = user32.NewProc("GetMessageW")
	procGetModuleHandle  = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

const (
	whKeyboardLL  = 13
	whMouseLL     = 14
	wmKeyDown     = 0x0100
	wmSysKeyDown  = 0x0104
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmMouseWheel  = 0x020A
	wmMouseHWheel = 0x020E
	llkhfInjected = 0x10
)

// msllHook is MSLLHOOKSTRUCT.
type msllHook struct {
	x, y      int32
	mouseData uint32
	flags     uint32
	time      uint32
	extra     uintptr
}

// kbdllHook is KBDLLHOOKSTRUCT.
type kbdllHook struct {
	vk, scan, flags, time uint32
	extra                 uintptr
}

// rawPoint is a pointer event from the hook, in the screen's pixels.
type rawPoint struct {
	kind MouseKind
	x, y int32
	time time.Time
}

// startMouseHook installs low-level mouse and keyboard hooks on a thread
// of their own that pumps its messages, as the Tauri app's mouce crate
// does. The hooks only pass events on: converting pixels to DIPs, which
// asks for the monitors, happens on another goroutine, since Windows drops
// a hook that takes too long.
func startMouseHook(events chan<- MouseEvent) error {
	raw := make(chan rawPoint, 64)
	go func() {
		for p := range raw {
			if p.kind == KeyPress {
				emit(events, MouseEvent{Kind: KeyPress, Time: p.time})
				continue
			}
			x, y, _, _ := pixelRectToDIP(displays(), int(p.x), int(p.y), 0, 0)
			emit(events, MouseEvent{Kind: p.kind, X: x, Y: y, Time: p.time})
		}
	}()
	send := func(p rawPoint) {
		select {
		case raw <- p:
		default:
		}
	}
	mouse := syscall.NewCallback(func(code, wparam, lparam uintptr) uintptr {
		if int32(code) >= 0 {
			h := (*msllHook)(unsafe.Add(nil, lparam))
			now := time.Now()
			switch wparam {
			case wmLButtonDown:
				send(rawPoint{MousePress, h.x, h.y, now})
			case wmLButtonUp:
				send(rawPoint{MouseRelease, h.x, h.y, now})
			case wmMouseWheel, wmMouseHWheel:
				send(rawPoint{MouseScroll, h.x, h.y, now})
			}
		}
		r, _, _ := procCallNextHookEx.Call(0, code, wparam, lparam)
		return r
	})
	keys := syscall.NewCallback(func(code, wparam, lparam uintptr) uintptr {
		if int32(code) >= 0 && (wparam == wmKeyDown || wparam == wmSysKeyDown) {
			// The copy this app presses to read a selection is injected.
			if h := (*kbdllHook)(unsafe.Add(nil, lparam)); h.flags&llkhfInjected == 0 {
				send(rawPoint{kind: KeyPress, time: time.Now()})
			}
		}
		r, _, _ := procCallNextHookEx.Call(0, code, wparam, lparam)
		return r
	})
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		mod, _, _ := procGetModuleHandle.Call(0)
		h, _, err := procSetWindowsHookEx.Call(whMouseLL, mouse, mod, 0)
		if h == 0 {
			done <- err
			return
		}
		procSetWindowsHookEx.Call(whKeyboardLL, keys, mod, 0)
		done <- nil
		var msg [48]byte // MSG
		for {
			if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0); int32(r) <= 0 {
				return
			}
		}
	}()
	return <-done
}

// selectionFrameValid is true: the Tauri app checks the frame on macOS only.
func selectionFrameValid(x, y float64) bool { return true }

const uiaEditControlType = 50004

func focusedIsInput() bool {
	return withUIA(func(u *uia) bool {
		el := u.focused()
		if el == 0 {
			return false
		}
		defer comRelease(el)
		var typ int32
		return !failed(comCall(el, vtProcessID+1, uintptr(unsafe.Pointer(&typ)))) && typ == uiaEditControlType
	})
}
