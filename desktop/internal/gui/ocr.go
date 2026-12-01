package gui

import (
	"errors"
	"image"
	"log"
	"math"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
)

// The OCR overlay is the Tauri app's screenshot window: the display under
// the pointer, frozen, where a drag picks the region to read. Its text goes
// to the translator.

type ocrState struct {
	shot     *image.RGBA
	bitmap   *ui.Bitmap
	bounds   mygo.Rectangle // the display, in screen DIPs
	dragging bool
	moved    bool    // the pointer has moved since the press: the selection shows
	x0, y0   float32 // where the drag started, in the window
	x1, y1   float32
}

// StartOCR captures the display under the pointer and shows the overlay.
func (a *App) StartOCR() {
	if !sys.ScreenCaptureAllowed() {
		sys.RequestScreenCapture()
		if !sys.ScreenCaptureAllowed() {
			a.ShowNotice(T("Please grant screen recording permission to the app, then restart it"))
			a.ShowTranslator(false)
			if sys.ScreenCaptureSettingsURL != "" {
				_ = mygo.Shell.OpenExternal(sys.ScreenCaptureSettingsURL)
			}
			return
		}
	}
	if a.ocrWin != nil && !a.ocrWin.IsDestroyed() && a.ocrWin.IsVisible() {
		return
	}
	b := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).Bounds
	go func() {
		shot, err := a.Capture(b.X, b.Y, b.Width, b.Height)
		a.post(func() {
			// A failed capture shows nothing, as in the Tauri app, whose
			// overlay only appears once the screenshot has loaded (and
			// whose OCR does nothing at all on Linux).
			if err != nil {
				if !errors.Is(err, sys.ErrUnsupported) {
					log.Printf("ocr: capture: %v", err)
				}
				return
			}
			a.ocr = ocrState{shot: shot, bitmap: ui.NewBitmap(shot), bounds: b}
			if a.ocrWin == nil || a.ocrWin.IsDestroyed() {
				a.ocrWin = mygo.NewWindow(mygo.WindowOptions{
					Content:       ui.View(themed(a.ocrView, "")),
					Frameless:     true,
					Hidden:        true,
					AlwaysOnTop:   true,
					SkipTaskbar:   true,
					DisableResize: true,
					DisableShadow: true,
				})
				a.ocrWin.OnClose(func(e *mygo.CloseEvent) {
					if a.quitting {
						return
					}
					e.PreventDefault()
					a.closeOCR()
				})
			}
			// macOS keeps a titled window below the menu bar, which put the
			// frozen display a menu bar too low. It stays at the floating
			// level: over the menu bar's, it gets no secondary clicks.
			sys.CoverMenuBar(a.ocrWin.NativeHandle())
			a.ocrWin.SetBounds(b)
			a.ocrWin.Show()
			a.ocrWin.Focus()
			a.track("screen_view", map[string]any{"name": "Screenshot"})
		})
	}()
}

func (a *App) closeOCR() {
	if a.ocrWin != nil && !a.ocrWin.IsDestroyed() {
		a.ocrWin.Hide()
	}
	a.ocr = ocrState{}
}

// selection is the dragged rectangle, in the window's DIPs.
func (o *ocrState) selection() ui.Rect {
	x, y := min(o.x0, o.x1), min(o.y0, o.y1)
	return ui.Rect{X: x, Y: y, W: max(o.x0, o.x1) - x, H: max(o.y0, o.y1) - y}
}

// The Tauri overlay has no Escape key: a press of any button but the left
// one, or a click without a drag, closes it.
func (a *App) ocrView(c *ui.Context) {
	o := &a.ocr
	if o.bitmap == nil {
		return
	}
	area := ui.Box(c.Key("shot")).Fill().Cursor(ui.CursorCrosshair)
	if area.RightClicked() {
		a.closeOCR()
		return
	}
	x, y, _ := area.PointerPosition()
	switch pressed := area.Pressed(); {
	case pressed && !o.dragging:
		o.dragging, o.x0, o.y0, o.x1, o.y1 = true, x, y, x, y
	case pressed:
		if x != o.x1 || y != o.y1 {
			o.moved = true
		}
		o.x1, o.y1 = x, y
	case o.dragging:
		o.dragging, o.moved = false, false
		a.recognize(o.selection())
		return
	}
	// Any button but the left one closes the overlay, as in the Tauri app.
	if b, ok := area.PressedButton(); ok && b != 0 {
		a.closeOCR()
		return
	}
	bmp := o.bitmap
	area.Draw(func(p *ui.Painter, box ui.Rect) {
		p.Image(bmp, box, ui.FillBox)
		if o.dragging && o.moved {
			r := o.selection()
			r.X, r.Y = r.X+box.X, r.Y+box.Y
			p.Fill(r, ui.Hex("#2080f020"), 0)
			p.Stroke(r, ui.Hex("#2080f0"), 0, 1)
		}
	})
}

// recognize reads the text in r of the screenshot and translates it. A
// selection less than a pixel across closes the overlay, as in the Tauri app.
func (a *App) recognize(r ui.Rect) {
	shot, b := a.ocr.shot, a.ocr.bounds
	a.closeOCR()
	// The shot has the display's pixels; the window, its DIPs. Each edge is
	// floored, with the one scale of the widths (the Tauri app's dpi).
	dpi := float64(shot.Bounds().Dx()) / float64(b.Width)
	edge := func(v float32) int { return int(math.Floor(float64(v) * dpi)) }
	px := image.Rect(edge(r.X), edge(r.Y), edge(r.X+r.W), edge(r.Y+r.H))
	if px.Dx() <= 0 || px.Dy() <= 0 {
		return
	}
	crop := shot.SubImage(px.Add(shot.Bounds().Min).Intersect(shot.Bounds()))
	go func() {
		text, err := a.OCR(crop)
		a.post(func() {
			// A failed recognition is logged and reads as no text, as in
			// ocr.rs: the translator comes up either way, by the pointer,
			// with what was read, if anything.
			if err != nil {
				log.Printf("ocr: %v", err)
				text = ""
			}
			a.SetInput(strings.TrimSpace(text), true)
			a.ShowTranslator(true)
		})
	}()
}
