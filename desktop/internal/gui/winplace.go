package gui

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

// The translator window keeps its size, and with Fixed Position its place,
// as the Tauri app keeps them: useMemoWindow its size in localStorage's
// translator_size, and windows.rs its place in
// translator-window-position.json beside the config, both in the screen's
// pixels (#1986).

const (
	translatorMinWidth = 540
	// translatorMinHeight is TRANSLATOR_MIN_HEIGHT, low enough for the
	// window to fit, and stay resizable, on a short or highly scaled screen
	// (#1984).
	translatorMinHeight = 400
	translatorSizeKey   = "translator_size"
	translatorPlaceFile = "translator-window-position.json"
	// The size and the place are saved once the window has been still this
	// long: a drag sends a stream of them.
	translatorSaveDelay = 500 * time.Millisecond
)

// placeState is the translator's size and place waiting to be saved.
type placeState struct {
	moved, resized bool
	x, y           int // in pixels
	w, h           int // in pixels
	timer          *time.Timer
}

// pixelSize is translator_size: the window's inner size in pixels.
type pixelSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// scaleOf is the scale of the display with the most of r, 1 where there is
// none.
func scaleOf(r mygo.Rectangle) float64 {
	if s := mygo.Screen.DisplayMatching(r).ScaleFactor; s > 0 {
		return s
	}
	return 1
}

// savedTranslatorSize is the size the translator was left at, in DIPs, at
// least its minimum, on a display of scale scale. ok is false when none was
// saved.
func (a *App) savedTranslatorSize(scale float64) (w, h int, ok bool) {
	var px pixelSize
	if json.Unmarshal([]byte(a.Store.GetItem(translatorSizeKey)), &px) != nil || px.Width <= 0 || px.Height <= 0 {
		return 0, 0, false
	}
	// Floored at the window's minimum, not at a fixed 600x800, which grew
	// every smaller window back each time the app started (#1986).
	w = max(int(math.Round(float64(px.Width)/scale)), translatorMinWidth)
	h = max(int(math.Round(float64(px.Height)/scale)), translatorMinHeight)
	return w, h, true
}

// fitTranslator shrinks the translator to its display's work area, as
// fit_window_to_work_area does, so that no edge sits under the taskbar or
// off the screen, where it could not be dragged (#1984). A window given its
// saved size is also moved back inside the work area, where growing it at
// the bottom or the right left it hanging off the screen.
func (a *App) fitTranslator(keepOnScreen bool) {
	w := a.translator
	outer, inner := w.Bounds(), w.ContentBounds()
	area := mygo.Screen.DisplayMatching(outer).WorkArea
	if area.Width <= 0 || area.Height <= 0 {
		return
	}
	fw, fh := outer.Width-inner.Width, outer.Height-inner.Height
	cw, ch := min(inner.Width, area.Width-fw), min(inner.Height, area.Height-fh)
	if cw != inner.Width || ch != inner.Height {
		w.SetContentSize(cw, ch)
		outer.Width, outer.Height = cw+fw, ch+fh
	}
	if !keepOnScreen {
		return
	}
	x := max(area.X, min(outer.X, area.X+area.Width-outer.Width))
	y := max(area.Y, min(outer.Y, area.Y+area.Height-outer.Height))
	if x != outer.X || y != outer.Y {
		w.SetPosition(x, y)
	}
}

// watchTranslatorPlace notes the translator's moves and resizes, to save
// them once it holds still.
func (a *App) watchTranslatorPlace() {
	w := a.translator
	w.OnMove(func() {
		x, y := w.Position()
		s := scaleOf(w.Bounds())
		a.tr.place.x, a.tr.place.y = int(math.Round(float64(x)*s)), int(math.Round(float64(y)*s))
		a.tr.place.moved = true
		a.savePlaceLater()
	})
	w.OnResize(func() {
		// A minimized window reports a tiny size on Windows.
		if w.IsMinimized() {
			return
		}
		cw, ch := w.ContentSize()
		s := scaleOf(w.Bounds())
		a.tr.place.w, a.tr.place.h = int(math.Round(float64(cw)*s)), int(math.Round(float64(ch)*s))
		a.tr.place.resized = true
		a.savePlaceLater()
	})
}

func (a *App) savePlaceLater() {
	if t := a.tr.place.timer; t != nil {
		t.Stop()
	}
	a.tr.place.timer = time.AfterFunc(translatorSaveDelay, func() {
		a.onMain(func() { a.saveTranslatorPlace(false) })
	})
}

// saveTranslatorPlace saves the translator's size and place waiting to be
// saved. A place counts only where the user put the window, visible and
// not minimized: Windows moves a minimized window to (-32000, -32000), and
// moves hidden windows around while displays come and go, as while
// signing in (#1986). flush, as the window hides, saves the last move
// still waiting out its half second.
func (a *App) saveTranslatorPlace(flush bool) {
	st := &a.tr.place
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	if st.resized {
		st.resized = false
		data, _ := json.Marshal(pixelSize{st.w, st.h})
		_ = a.Store.SetItem(translatorSizeKey, string(data))
	}
	if !st.moved {
		return
	}
	st.moved = false
	w := a.translator
	if w == nil || w.IsDestroyed() || (!flush && (!w.IsVisible() || w.IsMinimized())) {
		return
	}
	if st.x <= -32000 || st.y <= -32000 {
		return
	}
	data, _ := json.Marshal(map[string]int{"x": st.x, "y": st.y})
	path := filepath.Join(filepath.Dir(a.Settings.Path()), translatorPlaceFile)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, data, 0o644)
}

// restoreTranslatorPlace puts the translator back where it was left, if
// its title bar would still be on a connected display, moved as needed to
// bring the whole window inside that display's work area (#1986).
func (a *App) restoreTranslatorPlace() {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(a.Settings.Path()), translatorPlaceFile))
	if err != nil {
		return
	}
	var at struct{ X, Y *int }
	if json.Unmarshal(data, &at) != nil || at.X == nil || at.Y == nil {
		return
	}
	w := a.translator
	width, height := w.Size()
	for _, d := range mygo.Screen.Displays() {
		s := d.ScaleFactor
		if s <= 0 {
			s = 1
		}
		x, y := float64(*at.X)/s, float64(*at.Y)/s
		tx, ty := x+60/s, y+10/s
		b := d.Bounds
		if tx < float64(b.X) || ty < float64(b.Y) || tx >= float64(b.X+b.Width) || ty >= float64(b.Y+b.Height) {
			continue
		}
		// Windows draws a few pixels of invisible resize border around the
		// frame, so a window flush with a screen edge sits slightly past
		// it: leave that be.
		slack := 8 / s
		clamp := func(at float64, length, start, room int) int {
			end := float64(start+room-length) + slack
			return int(math.Round(max(min(at, end), float64(start)-slack)))
		}
		area := d.WorkArea
		w.SetPosition(clamp(x, width, area.X, area.Width), clamp(y, height, area.Y, area.Height))
		return
	}
}
