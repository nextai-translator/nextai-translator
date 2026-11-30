package gui

import (
	"context"
	"log"
	"math"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
	"github.com/nextai-translator/nextai-translator/desktop/internal/translate"
)

// The writing flow is the Tauri app's writing hotkey: the text of the input
// the user is typing in, in whatever app, is translated into the writing
// target language and typed back in its place, while a small HUD under the
// input says what is going on.

const (
	writingHUDWidth  = 220
	writingHUDHeight = 44
	writingHUDGap    = 8
)

type writingState struct {
	lang   string
	done   bool
	fading bool // the content fades out, 350ms after done
	fresh  bool // shown and not built yet: the content fades in from nothing
	popped bool // the check has started its pop
	shown  time.Time
}

// writingBusy keeps a second press of the hotkey from starting another run
// while one is still typing.
var writingBusy atomic.Bool

// StartWriting translates the focused input of the frontmost app into the
// writing target language, in place.
func (a *App) StartWriting() {
	s := a.Settings.Get()
	// Without a target language the Tauri app does nothing (it only logs).
	if s.WritingTargetLanguage == "" {
		log.Printf("writing: no writing target language set")
		return
	}
	if !writingBusy.CompareAndSwap(false, true) {
		return
	}
	a.track("writing", nil)
	// The Tauri app writes with an action of its own, not the user's
	// translate action (whose provider or model may be another).
	action := store.Action{Name: "writing", Mode: store.ModeTranslate}
	go func() {
		defer writingBusy.Store(false)
		// The caret first: reading the text may move the focus about.
		x, y, w, h, anchored := sys.CaretRect()
		text, replaceSelection := readWritingText()
		if strings.TrimSpace(text) == "" {
			return
		}
		a.post(func() { a.showWritingHUD(s.WritingTargetLanguage, x, y, w, h, anchored) })

		client := a.httpClient(s)
		ctx := context.Background()
		src := a.Detect(ctx, client, s.LanguageDetection, text)
		// Typing goes through its own goroutine, chunk after chunk, so that a
		// slow app does not hold up the stream.
		chunks := make(chan string, 256)
		typed := make(chan error, 1)
		go func() {
			var first = true
			var err error
			for c := range chunks {
				if err != nil {
					continue
				}
				if first {
					first = false
					if !replaceSelection {
						if err = sys.SelectAll(); err != nil {
							continue
						}
						time.Sleep(50 * time.Millisecond)
					}
				}
				err = sys.TypeText(c, s.WritingNewlineHotkey, 20*time.Millisecond)
			}
			typed <- err
		}()
		_, err := a.Run(ctx, translate.Query{Text: text, Source: src, Target: s.WritingTargetLanguage, Action: action, Writing: true}, s, client, func(t string) {
			chunks <- t
		})
		close(chunks)
		if terr := <-typed; err == nil {
			err = terr
		}
		// A failure ends the run as a success does, with "Done" and no
		// message, as in TranslatorWindow.tsx, which only logs it.
		if err != nil {
			log.Printf("writing: %v", err)
		}
		a.post(a.finishWritingHUD)
	}()
}

// readWritingText reads what writing_command in writing.rs reads, in its
// order: the selection, then the whole input, through the accessibility
// API; then the selection, copied; then the whole input, selected and
// copied. replaceSelection says the text is a selection, which typing then
// replaces; otherwise the whole input is selected before the first chunk.
// A read that fails reads as nothing, as there.
func readWritingText() (text string, replaceSelection bool) {
	if t, ok := sys.SelectedTextAX(); ok {
		return t, true
	}
	if t, ok := sys.FocusedTextAX(); ok {
		return t, false
	}
	if t, err := sys.SelectedText(); err == nil && t != "" {
		return strings.ReplaceAll(t, "\r\n", "\n"), true
	} else if err != nil {
		log.Printf("writing: copy the selection: %v", err)
	}
	t, err := sys.FocusedText()
	if err != nil {
		log.Printf("writing: read the input: %v", err)
	}
	return strings.ReplaceAll(t, "\r\n", "\n"), false
}

// showWritingHUD shows the indicator centred under the anchor, or under the
// pointer when the app did not say where its input is.
func (a *App) showWritingHUD(lang string, x, y, w, h float64, anchored bool) {
	a.wr = writingState{lang: lang, shown: time.Now(), fresh: true}
	if !anchored {
		p := mygo.Screen.CursorScreenPoint()
		x, y, w, h = float64(p.X), float64(p.Y), 1, 1
	}
	if a.writingWin == nil || a.writingWin.IsDestroyed() {
		a.writingWin = mygo.NewWindow(mygo.WindowOptions{
			Content:       ui.View(themed(a.writingView, webFont)),
			Width:         writingHUDWidth,
			Height:        writingHUDHeight,
			Frameless:     true,
			Panel:         true,
			Transparent:   true,
			Vibrancy:      mygo.VibrancyHUD,
			CornerRadius:  14,
			AlwaysOnTop:   true,
			SkipTaskbar:   true,
			DisableResize: true,
			DisableShadow: true,
			Hidden:        true,
		})
		a.writingWin.SetIgnoreMouseEvents(true)
		// Typing goes on in the app in front: the indicator never takes
		// the keys, which GTK would give it on showing.
		sys.KeepUnfocused(a.writingWin.NativeHandle(), false)
	}
	px := int(math.Round(x + w/2 - writingHUDWidth/2))
	py := int(math.Round(y + h + writingHUDGap))
	// Kept on the display under the pointer, all of it, as the Tauri app
	// clamps.
	m := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).Bounds
	px = max(m.X, min(px, m.X+m.Width-writingHUDWidth))
	py = max(m.Y, min(py, m.Y+m.Height-writingHUDHeight))
	a.writingWin.SetPosition(px, py)
	a.writingWin.ShowInactive()
}

// finishWritingHUD says "Done", fades the content out from 350ms, and hides
// the indicator 700ms after finishing, as the Tauri app does.
func (a *App) finishWritingHUD() {
	if a.writingWin == nil || a.writingWin.IsDestroyed() {
		return
	}
	a.wr.done = true
	shown := a.wr.shown
	time.AfterFunc(350*time.Millisecond, func() {
		a.post(func() {
			if a.wr.shown == shown {
				a.wr.fading = true
			}
		})
	})
	time.AfterFunc(700*time.Millisecond, func() {
		a.post(func() {
			if a.wr.shown == shown {
				a.hideWritingHUD()
			}
		})
	})
}

func (a *App) hideWritingHUD() {
	if a.writingWin != nil && !a.writingWin.IsDestroyed() {
		a.writingWin.Hide()
	}
}

// The indicator's pen and check, as WritingIndicatorWindow.tsx draws them.
var (
	wiPen   = svg(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.1" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><path d="M2.4 13.6 L4.6 12.9 L13.0 4.5 L11.5 3.0 L3.1 11.4 L2.4 13.6 Z"></path><path d="M10.4 4.1 L11.9 5.6"></path></svg>`)
	wiCheck = svg(`<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" xmlns="http://www.w3.org/2000/svg"><path d="M3.2 8.4 L6.4 11.6 L12.8 4.8"></path></svg>`)
)

// The indicator's curves: CSS's ease-in-out for its loops, the content's
// fade and lift, and the check's springy pop.
var (
	wiLoopEase = ui.CubicBezier(.42, 0, .58, 1)
	wiFadeEase = ui.CubicBezier(.4, 0, .2, 1)
	wiLiftEase = ui.CubicBezier(.16, 1, .3, 1)
	wiPopEase  = ui.CubicBezier(.2, 1.4, .4, 1)
)

// wiKeyframes returns the value at p (0..1) of a loop that goes from a to b
// over [0, peak], back to a by end and holds a after, each leg along the
// loop curve, as CSS keyframes at 0%, peak and end do.
func wiKeyframes(p, peak, end, a, b float64) float64 {
	switch {
	case p < peak:
		return a + (b-a)*float64(wiLoopEase(float32(p/peak)))
	case p < end:
		return b + (a-b)*float64(wiLoopEase(float32((p-peak)/(end-peak))))
	}
	return a
}

func (a *App) writingView(c *ui.Context) {
	still := c.Preferences().ReduceMotion
	label := ui.RGBA(255, 255, 255, .88)
	// The HUD's inner highlight on top and shade at the bottom.
	panel := ui.Row(c).Fill().Radius(14).Padding(0, 14).AlignItems(ui.Center).TextColor(ui.RGBA(255, 255, 255, .92)).
		InsetShadow(0, .5, 0, 0, ui.RGBA(255, 255, 255, .10)).InsetShadow(0, -.5, 0, 0, ui.RGBA(0, 0, 0, .20))
	if runtime.GOOS != "darwin" {
		// Only macOS has the dark HUD material behind the white content.
		// Linux has none, and Windows' Acrylic stands in for it in the
		// system's light theme too, and as a flat light colour while the
		// window is inactive, which this one always is: a dark panel of
		// its own, or it shows white on white.
		panel.Background(ui.RGBA(30, 30, 32, .9))
	}
	panel.Children(func() {
		// The content fades in on show and out after "Done", lifting 2 up.
		row := ui.Row(c.Key("row")).Grow(1).MinWidth(0).Gap(9).AlignItems(ui.Center)
		if a.wr.fresh {
			a.wr.fresh = false
			row.Jump("fade", 0)
			row.Jump("lift", 0)
		}
		visible := float32(1)
		if a.wr.fading {
			visible = 0
		}
		fade := row.AnimateTo("fade", visible, ui.Animation{Duration: 260 * time.Millisecond, Ease: wiFadeEase, NonMotion: true})
		lift := row.AnimateTo("lift", visible, ui.Animation{Duration: 320 * time.Millisecond, Ease: wiLiftEase})
		row.Opacity(fade).Translate(0, -2*(1-lift))
		row.Children(func() {
			icon := ui.Row(c.Key("icon")).Size(14, 14).Center()
			if a.wr.done {
				// The check pops in from 40% and -12 degrees, past its size.
				if !a.wr.popped {
					a.wr.popped = true
					icon.Jump("pop", 0)
				}
				v := icon.AnimateTo("pop", 1, ui.Animation{Duration: 320 * time.Millisecond, Ease: wiPopEase})
				sc := .4 + .6*v
				icon.Opacity(min(1, max(0, v/.6))).Transform(ui.Rotation(-12*(1-v))).Scale(sc, sc)
				icon.Children(func() { ui.Icon(c, wiCheck).Size(13, 13).TextColor(ui.RGB(120, 220, 160)) })
			} else {
				// The pen wobbles about its nib, 1.8s a cycle.
				if !still {
					w := float64(icon.Loop("pen", 1800*time.Millisecond, ui.Linear))
					r := wiKeyframes(w, .5, 1, -3, 4)
					y := wiKeyframes(w, .5, 1, 0, -.8)
					icon.TransformOrigin(.5, .75).Transform(ui.Rotation(float32(r))).Translate(0, float32(y))
				}
				icon.Children(func() { ui.Icon(c, wiPen).Size(13, 13).TextColor(label) })
			}
			text := "Done"
			if !a.wr.done {
				text = "Translating"
				if l := strings.TrimSpace(a.wr.lang); l != "" {
					text += " · " + l
				}
			}
			ui.Text(c, text).FontSize(12.5).FontWeight(500).LetterSpacing(.05).LineHeight(1).TextColor(label).
				Grow(1).MinWidth(0).SingleLine()
			if a.wr.done {
				return
			}
			// Three dots pulse one after another, 1.3s a cycle and 140ms
			// apart: brightest and a little larger at 40%, dim from 80%.
			// Under reduced motion they only fade.
			dots := ui.Row(c.Key("dots")).Gap(3).Margin(0, 0, 0, 2).AlignItems(ui.Center)
			t := float64(dots.Loop("dots", 1300*time.Millisecond, ui.Linear))
			dots.Children(func() {
				for i := range 3 {
					ph := math.Mod(t-float64(i)*.14/1.3+1, 1)
					d := ui.Box(c.Key(i)).Size(3, 3).Radius(1.5).Background(ui.RGBA(255, 255, 255, .75)).
						Opacity(float32(wiKeyframes(ph, .4, .8, .35, 1)))
					if !still {
						sc := float32(wiKeyframes(ph, .4, .8, .82, 1.04))
						d.Scale(sc, sc)
					}
				}
			})
		})
	})
}
