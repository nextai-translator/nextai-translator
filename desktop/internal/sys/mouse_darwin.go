package sys

import (
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// tap holds what the global mouse hook calls: a listen-only Quartz event
// tap, run on a thread of its own.
var tap struct {
	once sync.Once
	err  error

	create      func(tap, place, options uint32, mask uint64, callback, info uintptr) uintptr
	enable      func(port uintptr, on bool)
	location    func(ev uintptr) cgPoint
	intField    func(ev uintptr, field uint32) int64
	portSource  func(alloc, port uintptr, order int) uintptr
	runLoop     func() uintptr
	addSource   func(rl, source, mode uintptr)
	run         func()
	commonModes uintptr

	port uintptr // the tap, to enable again when macOS turns it off
}

type cgPoint struct{ x, y float64 }

// Quartz event types and fields.
const (
	cgLeftMouseDown   = 1
	cgLeftMouseUp     = 2
	cgKeyDown         = 10
	cgScrollWheel     = 22
	cgTapDisabledTime = 0xFFFFFFFE
	cgTapDisabledUser = 0xFFFFFFFF
	cgSourcePID       = 41 // kCGEventSourceUnixProcessID
)

func loadTap() error {
	tap.once.Do(func() {
		if tap.err = loadCG(); tap.err != nil {
			return
		}
		as, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			tap.err = err
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			tap.err = err
			return
		}
		purego.RegisterLibFunc(&tap.create, as, "CGEventTapCreate")
		purego.RegisterLibFunc(&tap.enable, as, "CGEventTapEnable")
		purego.RegisterLibFunc(&tap.location, as, "CGEventGetLocation")
		purego.RegisterLibFunc(&tap.intField, as, "CGEventGetIntegerValueField")
		purego.RegisterLibFunc(&tap.portSource, cf, "CFMachPortCreateRunLoopSource")
		purego.RegisterLibFunc(&tap.runLoop, cf, "CFRunLoopGetCurrent")
		purego.RegisterLibFunc(&tap.addSource, cf, "CFRunLoopAddSource")
		purego.RegisterLibFunc(&tap.run, cf, "CFRunLoopRun")
		if sym, err := purego.Dlsym(cf, "kCFRunLoopCommonModes"); err == nil {
			tap.commonModes = **(**uintptr)(unsafe.Pointer(&sym))
		}
	})
	return tap.err
}

// startMouseHook waits for Accessibility access, which reading the
// selection needs too and which main asks for at launch, then taps the left button, the scroll wheel and the
// keys, session wide, listening only.
func startMouseHook(events chan<- MouseEvent) error {
	if err := loadTap(); err != nil {
		return err
	}
	trusted := cg.axTrusted()
	self := int64(os.Getpid())
	callback := purego.NewCallback(func(proxy, typ, ev, info uintptr) uintptr {
		now := time.Now()
		switch uint32(typ) {
		case cgTapDisabledTime, cgTapDisabledUser:
			if tap.port != 0 {
				tap.enable(tap.port, true)
			}
		case cgLeftMouseDown, cgLeftMouseUp:
			p := tap.location(ev)
			kind := MousePress
			if uint32(typ) == cgLeftMouseUp {
				kind = MouseRelease
			}
			emit(events, MouseEvent{Kind: kind, X: p.x, Y: p.y, Time: now})
		case cgScrollWheel:
			p := tap.location(ev)
			emit(events, MouseEvent{Kind: MouseScroll, X: p.x, Y: p.y, Time: now})
		case cgKeyDown:
			// The copy this app presses to read a selection is not the user's.
			if tap.intField(ev, cgSourcePID) != self {
				emit(events, MouseEvent{Kind: KeyPress, Time: now})
			}
		}
		return ev
	})
	go func() {
		for !trusted {
			time.Sleep(2 * time.Second)
			trusted = cg.axTrusted()
		}
		runtime.LockOSThread()
		const mouse = 1<<cgLeftMouseDown | 1<<cgLeftMouseUp | 1<<cgScrollWheel
		// kCGSessionEventTap, kCGHeadInsertEventTap, kCGEventTapOptionListenOnly.
		port := tap.create(1, 0, 1, mouse|1<<cgKeyDown, callback, 0)
		if port == 0 {
			port = tap.create(1, 0, 1, mouse, callback, 0)
		}
		if port == 0 {
			return
		}
		tap.port = port
		src := tap.portSource(0, port, 0)
		tap.addSource(tap.runLoop(), src, tap.commonModes)
		tap.enable(port, true)
		tap.run()
	}()
	return nil
}

// selectionFrameValid is the Tauri app's is_valid_selected_frame: the
// focused element's selection bounds, grown by 40 points, must hold the
// pointer; an element with no selection bounds passes.
func selectionFrameValid(x, y float64) bool {
	if !axReady() {
		return true
	}
	el, ok := focusedElement()
	if !ok {
		return true
	}
	defer cg.release(el)
	v, ok := axAttr(el, "AXSelectedTextRange")
	if !ok {
		return true
	}
	defer cg.release(v)
	var out uintptr
	if cg.axCopyParam(el, cfName("AXBoundsForRange"), v, &out) != 0 || out == 0 {
		return true
	}
	defer cg.release(out)
	var r cgRect
	if !axValue(out, axRectType, unsafe.Pointer(&r)) {
		return true
	}
	return frameNear(r.x, r.y, r.w, r.h, x, y, 40)
}

func focusedIsInput() bool {
	if !axReady() {
		return false
	}
	el, ok := focusedElement()
	if !ok {
		return false
	}
	defer cg.release(el)
	role, _ := axString(el, "AXRole")
	switch role {
	case "AXTextField", "AXTextArea", "AXComboBox", "AXSearchField":
		return true
	}
	return false
}
