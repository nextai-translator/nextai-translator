//go:build !darwin && !windows

package sys

import (
	"os"
	"runtime"
	"strconv"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The Tauri app hooks no mouse on Linux at all (its crate needs root
// there). This app watches X11 with the RECORD extension, which any X
// client may use; Wayland lets no app see another's input, so there it
// has no hook, like the Tauri app.

// X11 event types and the RECORD extension's constants.
const (
	xKeyPress          = 2
	xButtonPress       = 4
	xButtonRelease     = 5
	xRecordAllClients  = 3
	xRecordFromServer  = 0
	xRecordRangeDevice = 18 // XRecordRange.device_events
)

// startMouseHook records the core device events of every X client on a
// connection of its own, which XRecordEnableContext blocks.
func startMouseHook(events chan<- MouseEvent) error {
	if os.Getenv("DISPLAY") == "" || os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland" {
		return ErrMouseHookUnsupported
	}
	x11, err := purego.Dlopen("libX11.so.6", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	xtst, err := purego.Dlopen("libXtst.so.6", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	var (
		openDisplay func(name uintptr) uintptr
		sync        func(dpy uintptr, discard int32) int32
		allocRange  func() uintptr
		create      func(dpy uintptr, flags int32, clients *uint64, nclients int32, ranges *uintptr, nranges int32) uint64
		enable      func(dpy uintptr, ctx uint64, callback, closure uintptr) int32
		freeData    func(data uintptr)
		free        func(p uintptr) int32
	)
	purego.RegisterLibFunc(&openDisplay, x11, "XOpenDisplay")
	purego.RegisterLibFunc(&sync, x11, "XSync")
	purego.RegisterLibFunc(&free, x11, "XFree")
	purego.RegisterLibFunc(&allocRange, xtst, "XRecordAllocRange")
	purego.RegisterLibFunc(&create, xtst, "XRecordCreateContext")
	purego.RegisterLibFunc(&enable, xtst, "XRecordEnableContext")
	purego.RegisterLibFunc(&freeData, xtst, "XRecordFreeData")

	control := openDisplay(0)
	data := openDisplay(0)
	if control == 0 || data == 0 {
		return ErrMouseHookUnsupported
	}
	rng := allocRange()
	if rng == 0 {
		return ErrMouseHookUnsupported
	}
	r := unsafe.Slice((*byte)(unsafe.Add(nil, rng)), 32)
	r[xRecordRangeDevice], r[xRecordRangeDevice+1] = xKeyPress, xButtonRelease
	clients := uint64(xRecordAllClients)
	ctx := create(control, 0, &clients, 1, &rng, 1)
	free(rng)
	if ctx == 0 {
		return ErrMouseHookUnsupported
	}
	sync(control, 0)

	scale := 1.0
	if s, err := strconv.ParseFloat(os.Getenv("GDK_SCALE"), 64); err == nil && s > 0 {
		scale = s
	}
	// XRecordInterceptData: category at 24, data at 32. A core event: its
	// type, its detail (the button), and the pointer on the root window.
	callback := purego.NewCallback(func(closure, intercept uintptr) uintptr {
		d := unsafe.Slice((*byte)(unsafe.Add(nil, intercept)), 48)
		category := *(*int32)(unsafe.Pointer(&d[24]))
		p := *(*uintptr)(unsafe.Pointer(&d[32]))
		if category == xRecordFromServer && p != 0 {
			ev := unsafe.Slice((*byte)(unsafe.Add(nil, p)), 32)
			typ, detail := ev[0]&0x7f, ev[1]
			x := float64(*(*int16)(unsafe.Pointer(&ev[20]))) / scale
			y := float64(*(*int16)(unsafe.Pointer(&ev[22]))) / scale
			now := time.Now()
			switch {
			case typ == xKeyPress:
				emit(events, MouseEvent{Kind: KeyPress, Time: now})
			case typ == xButtonPress && detail == 1:
				emit(events, MouseEvent{Kind: MousePress, X: x, Y: y, Time: now})
			case typ == xButtonRelease && detail == 1:
				emit(events, MouseEvent{Kind: MouseRelease, X: x, Y: y, Time: now})
			case typ == xButtonPress && detail >= 4 && detail <= 7:
				emit(events, MouseEvent{Kind: MouseScroll, X: x, Y: y, Time: now})
			}
		}
		freeData(intercept)
		return 0
	})
	go func() {
		runtime.LockOSThread()
		enable(data, ctx, callback, 0)
	}()
	return nil
}

func selectionFrameValid(x, y float64) bool { return true }

func focusedIsInput() bool { return false }
