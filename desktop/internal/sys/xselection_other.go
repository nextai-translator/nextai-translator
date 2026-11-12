//go:build !darwin && !windows

package sys

import (
	"errors"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// x11 holds the Xlib functions that read the primary selection natively,
// so that an X11 desktop needs neither xclip nor xsel, which few install:
// the Tauri app read the selection without them too.
var x11 struct {
	once sync.Once
	err  error

	open        func(name uintptr) uintptr
	close       func(dpy uintptr) int32
	root        func(dpy uintptr) uint64
	create      func(dpy uintptr, parent uint64, x, y int32, w, h, border uint32, borderPixel, bg uint64) uint64
	destroy     func(dpy uintptr, w uint64) int32
	intern      func(dpy uintptr, name string, onlyIfExists int32) uint64
	owner       func(dpy uintptr, selection uint64) uint64
	convert     func(dpy uintptr, selection, target, property, requestor, time uint64) int32
	flush       func(dpy uintptr) int32
	checkTyped  func(dpy uintptr, w uint64, typ int32, ev unsafe.Pointer) int32
	getProperty func(dpy uintptr, w, property uint64, offset, length int64, del int32, reqType uint64,
		actualType *uint64, actualFormat *int32, nitems, bytesAfter *uint64, data *uintptr) int32
	free func(p uintptr) int32
}

const (
	xSelectionNotify = 31
	xaString         = 31 // XA_STRING
)

var errNoX11 = errors.New("no X11 display")

func loadX11() error {
	x11.once.Do(func() {
		lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			x11.err = err
			return
		}
		purego.RegisterLibFunc(&x11.open, lib, "XOpenDisplay")
		purego.RegisterLibFunc(&x11.close, lib, "XCloseDisplay")
		purego.RegisterLibFunc(&x11.root, lib, "XDefaultRootWindow")
		purego.RegisterLibFunc(&x11.create, lib, "XCreateSimpleWindow")
		purego.RegisterLibFunc(&x11.destroy, lib, "XDestroyWindow")
		purego.RegisterLibFunc(&x11.intern, lib, "XInternAtom")
		purego.RegisterLibFunc(&x11.owner, lib, "XGetSelectionOwner")
		purego.RegisterLibFunc(&x11.convert, lib, "XConvertSelection")
		purego.RegisterLibFunc(&x11.flush, lib, "XFlush")
		purego.RegisterLibFunc(&x11.checkTyped, lib, "XCheckTypedWindowEvent")
		purego.RegisterLibFunc(&x11.getProperty, lib, "XGetWindowProperty")
		purego.RegisterLibFunc(&x11.free, lib, "XFree")
	})
	return x11.err
}

// x11PrimarySelection reads the primary selection from the X server, on a
// connection and a hidden window of its own: as UTF8_STRING, else as
// STRING. No owner means no selection, which is not an error.
func x11PrimarySelection() (string, error) {
	if os.Getenv("DISPLAY") == "" {
		return "", errNoX11
	}
	if err := loadX11(); err != nil {
		return "", err
	}
	dpy := x11.open(0)
	if dpy == 0 {
		return "", errNoX11
	}
	defer x11.close(dpy)
	primary := x11.intern(dpy, "PRIMARY", 0)
	if x11.owner(dpy, primary) == 0 {
		return "", nil
	}
	win := x11.create(dpy, x11.root(dpy), 0, 0, 1, 1, 0, 0, 0)
	defer x11.destroy(dpy, win)
	prop := x11.intern(dpy, "NEXTAI_TRANSLATOR_SELECTION", 0)
	incr := x11.intern(dpy, "INCR", 0)
	for _, target := range []uint64{x11.intern(dpy, "UTF8_STRING", 0), xaString} {
		x11.convert(dpy, primary, target, prop, win, 0)
		x11.flush(dpy)
		// XSelectionEvent, in an XEvent of 24 longs: its property (None
		// when the owner refused the target) is the 8th long.
		var ev [24]uint64
		got := false
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if x11.checkTyped(dpy, win, xSelectionNotify, unsafe.Pointer(&ev[0])) != 0 {
				got = true
				break
			}
		}
		if !got {
			return "", errors.New("the selection's owner did not answer")
		}
		if ev[7] == 0 {
			continue
		}
		var typ, n, after uint64
		var format int32
		var data uintptr
		// Up to 16 MB, in 32-bit units; the property is deleted once read.
		if x11.getProperty(dpy, win, prop, 0, 1<<22, 1, 0, &typ, &format, &n, &after, &data) != 0 {
			return "", errors.New("read the selection")
		}
		if data == 0 {
			return "", nil
		}
		defer x11.free(data)
		if typ == incr {
			// Selections too large for one property come in pieces; the
			// tools below read those.
			return "", errors.New("the selection is too large")
		}
		if format != 8 {
			return "", nil
		}
		return string(unsafe.Slice((*byte)(unsafe.Add(nil, data)), n)), nil
	}
	return "", nil
}
