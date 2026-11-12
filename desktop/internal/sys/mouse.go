package sys

// This file has no build constraint: the selection detector is plain
// arithmetic, tested everywhere; each OS's mouse_*.go feeds it.

import (
	"errors"
	"math"
	"sync"
	"time"
)

// MouseKind is what a global input event was.
type MouseKind int

const (
	MousePress   MouseKind = iota // the left button went down
	MouseRelease                  // the left button went up
	MouseScroll                   // a wheel or trackpad scroll
	KeyPress                      // a key went down
)

// MouseEvent is an input event anywhere on the screen, seen by the global
// hook. X and Y are in MyGo's screen coordinates (DIPs), for the pointer
// events.
type MouseEvent struct {
	Kind MouseKind
	X, Y float64
	Time time.Time
}

// ErrMouseHookUnsupported means the system offers no global mouse hook the
// app may use, as on Wayland.
var ErrMouseHookUnsupported = errors.New("no global mouse hook on this system")

var mouseHook struct {
	sync.Mutex
	started bool
	err     error
	fn      func(MouseEvent)
}

// WatchMouse starts the global mouse hook, once, and calls fn with each
// event from then on, on a goroutine of its own and never on the main
// thread; a later call replaces fn. On macOS the hook waits for
// Accessibility access, prompting for it once.
func WatchMouse(fn func(MouseEvent)) error {
	mouseHook.Lock()
	defer mouseHook.Unlock()
	mouseHook.fn = fn
	if mouseHook.started {
		return mouseHook.err
	}
	mouseHook.started = true
	events := make(chan MouseEvent, 64)
	go func() {
		for ev := range events {
			mouseHook.Lock()
			fn := mouseHook.fn
			mouseHook.Unlock()
			if fn != nil {
				fn(ev)
			}
		}
	}()
	mouseHook.err = startMouseHook(events)
	return mouseHook.err
}

// emit hands an event from the hook's thread to WatchMouse's goroutine
// without blocking: the system takes a slow hook out.
func emit(events chan<- MouseEvent, ev MouseEvent) {
	select {
	case events <- ev:
	default:
	}
}

// SelectionDetector tells, from the left button's presses and releases,
// when the user has likely just selected text, as the Tauri app does: a
// drag held longer than 300ms that ends more than 20 points from where the
// previous click ended, or a second click within 700ms and 10 points of
// the previous one.
type SelectionDetector struct {
	press, release time.Time
	rx, ry         float64
}

// Press records the left button going down.
func (d *SelectionDetector) Press(t time.Time) { d.press = t }

// Release records the left button going up at (x, y) and reports whether
// it ended a selection.
func (d *SelectionDetector) Release(t time.Time, x, y float64) bool {
	prev, px, py := d.release, d.rx, d.ry
	d.release, d.rx, d.ry = t, x, y
	dist := math.Hypot(x-px, y-py)
	pressed := prev.Before(d.press)
	if pressed && t.Sub(d.press) > 300*time.Millisecond && dist > 20 {
		return true
	}
	return !prev.IsZero() && t.Sub(prev) < 700*time.Millisecond && dist < 10
}

// SelectionAt reads the text just selected in the app under the pointer,
// for the selection icon: from the accessibility API where it reports the
// selection, which sends no keys and leaves the clipboard alone, else as
// SelectedText does. Call it off the main thread.
func SelectionAt() (string, error) {
	if text, ok := axSelectedText(); ok && text != "" {
		return text, nil
	}
	return SelectedText()
}

// SelectionFrameValid reports whether the pointer at (x, y) is near the
// focused element's selection, as the Tauri app checks on macOS before it
// copies anything: within 40 points of the selection's bounds, or anywhere
// when the element reports none. Elsewhere it is always true.
func SelectionFrameValid(x, y float64) bool { return selectionFrameValid(x, y) }

// FocusedIsInput reports whether the focused element is a text input (an
// edit field, a text area, a search or combo box), as far as the
// accessibility API tells; false when it cannot.
func FocusedIsInput() bool { return focusedIsInput() }

// frameNear reports whether (x, y) is inside the rectangle grown by pad on
// each side; an empty rectangle is near everything.
func frameNear(rx, ry, rw, rh, x, y, pad float64) bool {
	if rw == 0 && rh == 0 {
		return true
	}
	return x >= rx-pad && x <= rx+rw+pad && y >= ry-pad && y <= ry+rh+pad
}
