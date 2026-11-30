package gui

import (
	"log"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
)

// The selection icon is the Tauri app's ThumbWindow: a 20x20 window with
// the app's icon that shows by the pointer when the user has
// just selected text anywhere, and translates that text when clicked. The
// global mouse hook (sys.WatchMouse) tells it when; it hides on the next
// click elsewhere, scroll or key.

// thumbOffset is how far the icon sits from the pointer, and thumbSize its
// side, as the Tauri app's. The offset is in points on macOS and in device
// pixels elsewhere, where the Tauri app placed the icon physically.
const (
	thumbOffset = 7
	thumbSize   = 20
)

type selectionState struct {
	// Watched by the hook's goroutine only.
	det       sys.SelectionDetector
	pressText string        // Linux: the primary selection at the press
	pressRead chan struct{} // closed once pressText is read
	reading   atomic.Bool   // a selection is being read

	// mu guards what the hook's goroutine reads of the main thread's state.
	mu    sync.Mutex
	shown bool           // the icon is on screen
	at    mygo.Rectangle // where it is
	text  string         // the selection it translates

	hooked bool // main thread: the hook is started
}

// WatchSelection starts the global mouse hook, the first time the setting
// to show the icon is on, and hides the icon when it is off. Main calls it
// at launch and after the settings change.
func (a *App) WatchSelection() {
	s := a.Settings.Get()
	if !s.AlwaysShowIcons {
		a.hideThumb()
		return
	}
	if a.sel.hooked {
		return
	}
	a.sel.hooked = true
	go func() {
		if err := sys.WatchMouse(a.onMouse); err != nil {
			log.Printf("mouse hook: %v", err)
		}
	}()
}

// onMouse follows the Tauri app's bind_mouse_hook. It runs on the hook's
// goroutine.
func (a *App) onMouse(ev sys.MouseEvent) {
	s := a.Settings.Get()
	switch ev.Kind {
	case sys.MousePress:
		if !s.AlwaysShowIcons {
			return
		}
		a.sel.det.Press(ev.Time)
		if mygoGOOS == "linux" {
			// X keeps the last selection as the primary one after a drag
			// that selects nothing, as a window's: only a new one counts.
			done := make(chan struct{})
			a.sel.pressRead = done
			go func() {
				text, _ := sys.SelectedText()
				a.sel.pressText = text
				close(done)
			}()
		}
	case sys.MouseRelease:
		if !s.AlwaysShowIcons {
			a.onMain(a.hideThumb)
			return
		}
		selected := a.sel.det.Release(ev.Time, ev.X, ev.Y)
		a.sel.mu.Lock()
		r, shown, text := a.sel.at, a.sel.shown, a.sel.text
		a.sel.mu.Unlock()
		onThumb := shown && ev.X >= float64(r.X) && ev.X <= float64(r.X+r.Width) && ev.Y >= float64(r.Y) && ev.Y <= float64(r.Y+r.Height)
		switch {
		case onThumb:
			a.onMain(func() {
				a.hideThumb()
				if strings.TrimSpace(text) != "" {
					a.Lookup(text)
				}
			})
		case !selected:
			a.onMain(a.hideThumb)
		case a.sel.reading.CompareAndSwap(false, true):
			pressRead := a.sel.pressRead
			go func() {
				defer a.sel.reading.Store(false)
				text, ok := a.readSelection(ev, s.SelectInputElementsText, pressRead)
				a.onMain(func() {
					if !ok {
						a.hideThumb()
						return
					}
					a.showThumb(ev.X, ev.Y, text)
				})
			}()
		}
	case sys.MouseScroll, sys.KeyPress:
		a.sel.mu.Lock()
		shown := a.sel.shown
		a.sel.mu.Unlock()
		if shown {
			a.onMain(a.hideThumb)
		}
	}
}

// readSelection reads the text the user just selected, off the main
// thread, or reports there is none to show the icon for.
func (a *App) readSelection(ev sys.MouseEvent, inInputs bool, pressRead chan struct{}) (string, bool) {
	if !sys.SelectionFrameValid(ev.X, ev.Y) {
		return "", false
	}
	if !inInputs && sys.FocusedIsInput() {
		return "", false
	}
	if mygoGOOS == "linux" {
		// The app selecting text owns the primary selection a moment after
		// the button goes up.
		if pressRead != nil {
			<-pressRead
		}
	}
	read := a.ReadSelection
	if read == nil {
		read = sys.SelectionAt
	}
	text, err := read()
	if err != nil || strings.TrimSpace(text) == "" {
		return "", false
	}
	if mygoGOOS == "linux" && text == a.sel.pressText {
		return "", false
	}
	return text, true
}

// showThumb shows the icon by the pointer at (x, y), for text.
func (a *App) showThumb(x, y float64, text string) {
	if a.thumbWin == nil || a.thumbWin.IsDestroyed() {
		a.thumbWin = mygo.NewWindow(mygo.WindowOptions{
			Title:         "",
			Content:       ui.View(themed(a.thumbView, "")),
			Width:         thumbSize,
			Height:        thumbSize,
			MinWidth:      thumbSize,
			MinHeight:     thumbSize,
			MaxWidth:      thumbSize,
			MaxHeight:     thumbSize,
			Frameless:     true,
			Panel:         true,
			SkipTaskbar:   true,
			AlwaysOnTop:   true,
			DisableResize: true,
			DisableShadow: true,
			Hidden:        true,
		})
		a.thumbWin.SetVisibleOnAllWorkspaces(true)
		sys.DropCaption(a.thumbWin.NativeHandle())
	}
	off := thumbOffset
	if runtime.GOOS != "darwin" {
		if f := mygo.Screen.DisplayNearestPoint(mygo.Point{X: int(x), Y: int(y)}).ScaleFactor; f > 0 {
			off = int(math.Round(thumbOffset / f))
		}
	}
	r := mygo.Rectangle{X: int(x) + off, Y: int(y) + off, Width: thumbSize, Height: thumbSize}
	a.thumbWin.SetBounds(r)
	a.thumbWin.SetAlwaysOnTop(true)
	a.thumbWin.ShowInactive()
	a.sel.mu.Lock()
	a.sel.shown, a.sel.at, a.sel.text = true, r, text
	a.sel.mu.Unlock()
}

// hideThumb hides the icon. Main thread.
func (a *App) hideThumb() {
	a.sel.mu.Lock()
	shown := a.sel.shown
	a.sel.shown = false
	a.sel.mu.Unlock()
	if shown && a.thumbWin != nil && !a.thumbWin.IsDestroyed() {
		a.thumbWin.Hide()
	}
}

// ThumbShown reports whether the selection icon is on screen.
func (a *App) ThumbShown() bool {
	a.sel.mu.Lock()
	defer a.sel.mu.Unlock()
	return a.sel.shown
}

func (a *App) thumbView(c *ui.Context) {
	p := pal(c)
	ui.Box(c).Fill().Background(p.bg).Children(func() {
		ui.Image(c, logo).Size(thumbSize, thumbSize)
	})
}

// Lookup translates text the way the selection icon and the other apps
// (IPC) ask for: in the compact popup when the setting is on, else in the
// translator by the pointer.
func (a *App) Lookup(text string) {
	if a.Settings.Get().UseCompactLookup {
		a.ShowInlineLookup(text)
		return
	}
	a.LeaveSettings()
	a.SetInput(text, true)
	a.ShowTranslator(true)
}
