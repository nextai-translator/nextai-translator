package gui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// The compact lookup is the Tauri app's InlineLookupWindow: a small
// frameless popup by the pointer that shows only the translation, which
// the translator (hidden) streams into it. It takes the size of what it
// shows, 180 to 500 wide, and its result scrolls past 340.

const (
	inlineMinW, inlineMaxW = 180, 500
	inlineMinH, inlineMaxH = 48, 400
	inlineResultMax        = 340 // the result's text, without its padding
	inlineGap              = 8   // between the pointer and the popup
)

type inlineState struct {
	w, h     int        // the size last given to the window
	anchor   mygo.Point // the pointer it opened by
	placedAt mygo.Point // where it was put; elsewhere, the user moved it
	sig      string     // what the last frame showed, to measure it again
}

// ShowInlineLookup translates text in the compact popup, by the pointer.
func (a *App) ShowInlineLookup(text string) {
	if a.inlineWin == nil || a.inlineWin.IsDestroyed() {
		a.inl.w, a.inl.h = 240, 60
		a.inlineWin = mygo.NewWindow(mygo.WindowOptions{
			Title:       "",
			Content:     ui.View(themed(a.inlineView, webFont)),
			Width:       a.inl.w,
			Height:      a.inl.h,
			MinWidth:    inlineMinW,
			MinHeight:   inlineMinH,
			MaxWidth:    inlineMaxW,
			MaxHeight:   inlineMaxH,
			Frameless:   true,
			SkipTaskbar: true,
			Hidden:      true,
		})
		a.inlineWin.SetVisibleOnAllWorkspaces(true)
		a.inlineWin.OnClose(func(e *mygo.CloseEvent) {
			if a.quitting {
				return
			}
			e.PreventDefault()
			a.HideInlineLookup()
		})
	}
	a.SetInput(text, true)
	a.inl.anchor = mygo.Screen.CursorScreenPoint()
	a.placeInline(a.inl.w, a.inl.h)
	if mygoGOOS == "darwin" && mygo.App.IsHidden() {
		mygo.App.Show()
	}
	a.inlineWin.Show()
	if mygoGOOS == "darwin" {
		mygo.App.Focus()
	}
	focusWindow(a.inlineWin)
	a.inlineWin.Invalidate()
}

// HideInlineLookup hides the popup; on macOS the app hides with it when no
// other window shows, so the keyboard goes back to the app the user was in.
func (a *App) HideInlineLookup() {
	if a.inlineWin == nil || a.inlineWin.IsDestroyed() || !a.inlineWin.IsVisible() {
		return
	}
	if mygoGOOS == "darwin" && !a.Shown() && !a.otherWindowShown() {
		mygo.App.Hide()
	}
	a.inlineWin.Hide()
}

// InlineLookupShown reports whether the popup is on screen.
func (a *App) InlineLookupShown() bool {
	return a.inlineWin != nil && !a.inlineWin.IsDestroyed() && a.inlineWin.IsVisible()
}

// placeInline puts a popup of w by h by the pointer it opened by, as the
// Tauri app does: moved left to stay on its display, 8 points below the
// pointer, or above it when that would cross the line 5/6 down the
// display, but not above the line 1/6 down.
func (a *App) placeInline(w, h int) {
	p := a.inl.anchor
	d := mygo.Screen.DisplayNearestPoint(p).Bounds
	x, y := inlinePosition(p, d, w, h)
	a.inlineWin.SetPosition(x, y)
	a.inl.placedAt = mygo.Point{X: x, Y: y}
}

func inlinePosition(p mygo.Point, d mygo.Rectangle, w, h int) (int, int) {
	x := p.X
	if x+w > d.X+d.Width {
		x = d.X + d.Width - w
	}
	zone16, zone56 := d.Y+d.Height/6, d.Y+d.Height*5/6
	y := p.Y + inlineGap
	if y+h > zone56 {
		y = max(p.Y-h-inlineGap, zone16)
	}
	return x, y
}

// resizeInline gives the popup the size of its content. A popup the user
// moved stays where they put it.
func (a *App) resizeInline(w, h int) {
	if a.inlineWin == nil || a.inlineWin.IsDestroyed() {
		return
	}
	w, h = min(max(w, inlineMinW), inlineMaxW), min(max(h, inlineMinH), inlineMaxH)
	if w == a.inl.w && h == a.inl.h {
		return
	}
	x, y := a.inlineWin.Position()
	a.inl.w, a.inl.h = w, h
	a.inlineWin.SetSize(w, h)
	if (mygo.Point{X: x, Y: y}) == a.inl.placedAt {
		a.placeInline(w, h)
	}
}

// inlineWidth is the popup's width: that of its widest line, as the Tauri
// app's max-content, between 180 and 500.
func inlineWidth(c *ui.Context, text, errText string, fs float32) int {
	tw, _ := c.MeasureText(0, ui.Span{Text: "NextAI Translator", Size: 12, Weight: 600})
	// The header: its padding, the logo and its gap, the name, the close
	// button.
	w := 12 + 16 + 8 + tw + 22 + 12
	widest := func(s string, size float32) {
		for _, line := range strings.Split(s, "\n") {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			// The result's markdown draws without letter-spacing, so the
			// line is measured as drawn, with a point for rounding: a
			// narrower popup wraps its last word.
			lw, _ := c.MeasureText(0, ui.Span{Text: line, Size: size})
			w = max(w, lw+32+1)
		}
	}
	widest(text, fs)
	widest(errText, 13)
	return min(max(int(math.Ceil(float64(w))), inlineMinW), inlineMaxW)
}

func (a *App) inlineView(c *ui.Context) {
	p := pal(c)
	s := a.Settings.Get()
	fs := float32(s.FontSize)
	if fs <= 0 {
		fs = 14
	}
	if c.Shortcut(0, ui.KeyEscape) {
		a.HideInlineLookup()
	}
	text, running := a.tr.output, a.tr.running
	errText := ""
	if !running {
		errText = a.tr.err
	}
	loading := running && text == ""
	w := inlineWidth(c, text, errText, fs)
	line := ui.RGBA(0, 0, 0, .04)
	closeHover := ui.RGBA(0, 0, 0, .06)
	if p.dark {
		line, closeHover = ui.RGBA(255, 255, 255, .04), ui.RGBA(255, 255, 255, .08)
	}

	var header, content ui.Element
	ui.Column(c).Fill().Background(p.bg).Children(func() {
		header = ui.Row(c.Key("header")).Width(float32(w)).Padding(6, 12, 4, 12).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(line).DragWindow().Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).Children(func() {
				ui.Image(c, logo).Size(16, 16)
				ui.Text(c, "NextAI Translator").FontSize(12).FontWeight(600).LetterSpacing(.12).TextColor(p.body).SingleLine()
			})
			b := ui.Row(c.Key("close")).Size(22, 22).Radius(6).Center().Cursor(ui.CursorPointer).TextColor(p.secondary).
				Role(ui.RoleButton).Label(T("Close")).Tooltip(T("Close"))
			// 150ms with CSS's ease, to 1.08 on hover and .92 pressed.
			scale, opacity, bg := float32(1), float32(.6), ui.RGBA(0, 0, 0, 0)
			if b.Hovered() {
				scale, opacity, bg = 1.08, 1, closeHover
			}
			if b.Pressed() {
				scale = .92
			}
			ease := ui.Animation{Duration: 150 * time.Millisecond, Ease: cssEase}
			scale = b.AnimateTo("scale", scale, ease)
			b.Scale(scale, scale).Opacity(b.AnimateTo("opacity", opacity, ease)).Background(b.AnimateColor("bg", bg, ease))
			b.Children(func() { ui.Icon(c, riRxCross2).Size(14, 14) })
			if b.Clicked() {
				a.HideInlineLookup()
			}
		})
		ui.Scroll(c.Key("result")).Width(float32(w)).MaxHeight(inlineResultMax + 28).Grow(1).Children(func() {
			content = ui.Column(c.Key("content")).Padding(14, 16).TextColor(p.body).Children(func() {
				if loading {
					ui.Row(c).Center().Padding(20, 0).TextColor(p.tertiary).Children(func() {
						ui.Spinner(c).Size(20, 20)
					})
					return
				}
				if text != "" {
					th := markdown.DefaultTheme(c.Theme())
					th.FontSize, th.LineHeight, th.Text = fs, 1.6, p.body
					o := &markdown.Options{Theme: th}
					if running {
						markdown.Stream(c, text, o)
					} else {
						markdown.View(c, text, o)
					}
				}
				if running {
					// The caret blinks: #888 to clear and back in 600ms.
					ui.Row(c).Height(fs * 1.6).AlignItems(ui.Center).Children(func() {
						caret := ui.Box(c.Key("caret")).Size(.2*fs, 1.15*fs).MarginStart(4)
						t := caret.Loop("blink", 600*time.Millisecond, ui.Linear)
						caret.Background(ui.RGBA(136, 136, 136, .5+.5*float32(math.Cos(2*math.Pi*float64(t)))))
					})
				}
				if errText != "" {
					ui.Text(c, errText).FontSize(13).TextColor(p.errText).Wrap().Selectable()
				}
			})
		})
	})

	// Fit the window to what it shows, measured in the frame before.
	sig := fmt.Sprintf("%d %g %t %q %q", w, fs, running, errText, text)
	if sig != a.inl.sig {
		a.inl.sig = sig
		c.AnimationFrame()
		return
	}
	hb, cb := header.LayoutBounds(), content.LayoutBounds()
	if hb.H == 0 || cb.H == 0 {
		c.AnimationFrame()
		return
	}
	h := int(math.Ceil(float64(hb.H + min(cb.H, inlineResultMax+28))))
	if w != a.inl.w || h != a.inl.h {
		a.onMain(func() { a.resizeInline(w, h) })
	}
}
