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
	inlineGap              = 8   // between the pointer and the popup, in pixels (points on macOS)
)

type inlineState struct {
	w, h     int        // the size last given to the window
	anchor   mygo.Point // the pointer it opened by
	placedAt mygo.Point // where it was put; elsewhere, the user moved it
	sig      string     // what the last frame showed, to measure it again
	pinned   bool       // kept above other windows, and where it is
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
			// Sizes of the page, as Tauri's inner sizes: Windows keeps
			// the resizable frame's borders outside it.
			UseContentSize: true,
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
	// Pinned, it stays where it is.
	if !a.inl.pinned || !a.inlineWin.IsVisible() {
		a.inl.anchor = mygo.Screen.CursorScreenPoint()
		a.placeInline(a.inl.w, a.inl.h)
	}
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
	a.setInlinePinned(false)
	a.inlineWin.Hide()
}

// setInlinePinned keeps the popup above other windows, or not.
func (a *App) setInlinePinned(on bool) {
	if a.inl.pinned == on {
		return
	}
	a.inl.pinned = on
	a.inlineWin.SetAlwaysOnTop(on)
	a.inlineWin.Invalidate()
}

// expandInline brings up the full translator, which has the text and the
// translation already, in place of the popup.
func (a *App) expandInline() {
	a.ShowTranslator(false)
	a.HideInlineLookup()
}

// InlineLookupShown reports whether the popup is on screen.
func (a *App) InlineLookupShown() bool {
	return a.inlineWin != nil && !a.inlineWin.IsDestroyed() && a.inlineWin.IsVisible()
}

// placeInline puts a popup of w by h by the pointer it opened by, as the
// Tauri app does: moved left to stay on its display, 8 pixels below the
// pointer (points on macOS), or above it when that would cross the
// line 5/6 down the display, but not above the line 1/6 down.
func (a *App) placeInline(w, h int) {
	p := a.inl.anchor
	disp := mygo.Screen.DisplayNearestPoint(p)
	gap := inlineGap
	if mygoGOOS != "darwin" && disp.ScaleFactor > 0 {
		gap = int(math.Round(inlineGap / disp.ScaleFactor))
	}
	x, y := inlinePosition(p, disp.Bounds, w, h, gap)
	a.inlineWin.SetPosition(x, y)
	a.inl.placedAt = mygo.Point{X: x, Y: y}
}

// webMarkdown is the theme of the Tauri app's <Markdown>, which keeps a
// browser's defaults, in text fs high in lines lh times that: an em
// between blocks, none between a list's items (zero would mean the
// default), items 40 from the edge after discs, bold at 700, and code in
// the theme's secondary colors, as large as the text.
func webMarkdown(c *ui.Context, p palette, fs, lh float32, text ui.Color) *markdown.Theme {
	codeBg := ui.RGB(246, 246, 246) // backgroundSecondary
	if p.dark {
		codeBg = ui.RGB(41, 41, 41)
	}
	th := markdown.DefaultTheme(c.Theme())
	th.FontSize, th.LineHeight, th.Text = fs, lh, text
	th.BlockSpacing, th.ItemSpacing = 1, 1e-6
	th.ListIndent, th.ListDiscs, th.StrongWeight = 40/fs, true, 700
	th.Code, th.CodeBackground, th.CodeSize = p.secondary, codeBg, 1
	th.CodePadding = 3.2 / fs // padding: 0.2rem
	return th
}

func inlinePosition(p mygo.Point, d mygo.Rectangle, w, h, gap int) (int, int) {
	x := p.X
	if x+w > d.X+d.Width {
		x = d.X + d.Width - w
	}
	zone16, zone56 := d.Y+d.Height/6, d.Y+d.Height*5/6
	y := p.Y + gap
	if y+h > zone56 {
		y = max(p.Y-h-gap, zone16)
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
	a.inlineWin.SetContentSize(w, h)
	if (mygo.Point{X: x, Y: y}) == a.inl.placedAt {
		a.placeInline(w, h)
	}
}

// inlineWidth is the popup's width: that of its widest line, as the Tauri
// app's max-content, between 180 and 500.
func inlineWidth(c *ui.Context, text, errText string, fs float32) int {
	const name = "NextAI Translator"
	tw, _ := c.MeasureText(0, ui.Span{Text: name, Size: 12, Weight: 600})
	tw += .12 * float32(len(name)) // its letter-spacing
	// The header: its padding, the logo's button and its gap, the name,
	// the pin and close buttons 4 apart.
	w := 12 + 20 + 8 + tw + 22 + 4 + 22 + 12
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
	// The logo's hover is backgroundSecondary.
	line, actionHover, logoHover := ui.RGBA(0, 0, 0, .04), ui.RGBA(0, 0, 0, .06), ui.RGB(246, 246, 246)
	if p.dark {
		line, actionHover, logoHover = ui.RGBA(255, 255, 255, .04), ui.RGBA(255, 255, 255, .08), ui.RGB(41, 41, 41)
	}

	var header, content ui.Element
	ui.Column(c).Fill().Background(p.bg).Children(func() {
		header = ui.Row(c.Key("header")).Width(float32(w)).Padding(6, 12, 4, 12).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(line).Cursor(ui.CursorMove).DragWindow().Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).Children(func() {
				// The logo opens the full translator.
				lb := chromeRing(ui.Row(c.Key("expand")).Padding(2).Radius(4).Center().Cursor(ui.CursorPointer).
					Role(ui.RoleButton).Label(T("Open full translator")).Focusable())
				if lb.Hovered() {
					lb.Background(logoHover)
				}
				// LogoWithText's tip waits 300ms (onMouseEnterDelay).
				withTipDelay(c, 300*time.Millisecond, func() {
					bwTip(c, p, lb, T("Open full translator"), tipBottomStart)
				})
				lb.Children(func() { ui.Image(c, logo).Size(16, 16) })
				if lb.Clicked() {
					a.expandInline()
				}
				ui.Text(c, "NextAI Translator").FontSize(12).FontWeight(600).LetterSpacing(.12).TextColor(p.body).SingleLine()
			})
			ui.Row(c).Gap(4).Children(func() {
				// Its name is Pin, pressed or not; its title says what a
				// click does.
				icon, tip := riRxDrawingPin, T("Pin")
				if a.inl.pinned {
					icon, tip = riRxDrawingPinFilled, T("Unpin")
				}
				pin := inlineAction(c, p, "pin", icon, T("Pin"), tip, a.inl.pinned, actionHover)
				if pin.Role(ui.RoleToggleButton).Checked(a.inl.pinned).Clicked() {
					a.setInlinePinned(!a.inl.pinned)
				}
				if inlineAction(c, p, "close", riRxCross2, T("Close"), T("Close"), false, actionHover).Clicked() {
					a.HideInlineLookup()
				}
			})
		})
		ui.Scroll(c.Key("result")).Width(float32(w)).MaxHeight(inlineResultMax + 28).Grow(1).Children(func() {
			// The paragraphs' and lists' margins of an em, as on the web,
			// hold off the first and the last.
			pad := float32(14)
			if !loading && text != "" {
				pad += fs
			}
			content = ui.Column(c.Key("content")).Padding(pad, 16).TextColor(p.body).Children(func() {
				if loading {
					ui.Row(c).Center().Padding(20, 0).TextColor(p.tertiary).Children(func() {
						ui.Spinner(c).Size(20, 20)
					})
					return
				}
				if text != "" {
					o := &markdown.Options{Theme: webMarkdown(c, p, fs, 1.6, p.body)}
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

// inlineAction is one of the popup's 22px header buttons: at .6 unless
// pressed (aria-pressed), focused from the keyboard or under the pointer,
// which also grows it to 1.08 on a faint fill; .92 held down. All of it
// eases over 150ms by CSS's ease.
func inlineAction(c *ui.Context, p palette, key string, icon *ui.SVG, label, title string, pressed bool, hover ui.Color) ui.Element {
	b := chromeRing(ui.Row(c.Key(key)).Size(22, 22).Radius(6).Center().Cursor(ui.CursorPointer).TextColor(p.secondary).
		Role(ui.RoleButton).Label(label).Focusable())
	titleTip(c, b, title)
	scale, opacity, bg := float32(1), float32(.6), ui.RGBA(0, 0, 0, 0)
	if pressed || b.FocusVisible() {
		opacity = 1
	}
	if b.Hovered() {
		scale, opacity, bg = 1.08, 1, hover
	}
	if b.Pressed() {
		scale = .92
	}
	ease := ui.Animation{Duration: 150 * time.Millisecond, Ease: cssEase}
	scale = b.AnimateTo("scale", scale, ease)
	b.Scale(scale, scale).Opacity(b.AnimateTo("opacity", opacity, ease)).Background(b.AnimateColor("bg", bg, ease))
	b.Children(func() { ui.Icon(c, icon).Size(14, 14) })
	return b
}
