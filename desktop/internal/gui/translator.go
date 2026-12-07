package gui

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/i18n"
	"github.com/nextai-translator/nextai-translator/desktop/internal/lang"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

var T = i18n.T

// langOptions are the codes and names of a language select, auto first.
func langOptions(cfgs []lang.Config, auto string) (codes, names []string) {
	codes, names = []string{""}, []string{auto}
	for _, l := range cfgs {
		codes = append(codes, l.Code)
		names = append(names, l.Name)
	}
	return codes, names
}

// The translator lays itself out as the Tauri window does (Translator.tsx):
// a header with the logo, the languages and the actions, the editor, the
// answer under a status pill, and a footer.
func (a *App) translatorView(c *ui.Context) {
	p := pal(c)
	s := a.Settings.Get()
	if c.Shortcut(ui.Cmd, ui.KeyComma) {
		a.toggleSettings()
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyEnter) {
		a.insertIntoPrevious()
	}
	if c.Shortcut(ui.Cmd, ui.KeyBracketLeft) || c.Shortcut(0, ui.KeyBack) {
		a.navigate(-1)
	}
	if c.Shortcut(ui.Cmd, ui.KeyBracketRight) || c.Shortcut(0, ui.KeyForward) {
		a.navigate(1)
	}
	// Escape closes what floats over the page, as the Tauri app's modal and
	// word card do; it neither stops a translation nor hides the window.
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case a.tr.vocab.kind != "":
			a.tr.vocab.close()
		case a.tr.card.key != "":
			a.tr.card.hide()
		}
	}
	w, h := c.Size()
	a.loadEditorHeight(h)
	bg := p.bg
	if blurOn(s) {
		bg = ui.Color{}
	}
	a.tr.card.beginFrame()
	if a.tr.settings {
		// InnerSettings in place of the translator, under the
		// translator's footer, with the form's Save over its right.
		ui.Column(c).Fill().TextColor(p.text).CaretColor(p.text).FontSize(float32(s.UIFontSize)).Children(func() {
			// Only the form's box scrolls, so the footer and Save, fixed
			// over it, take the window's width.
			pageBackdrop(c, bg, 0)
			a.settingsPage(c, p, &a.tr.setScroll)
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Children(func() { a.footer(c, p, s) })
			a.saveButton(c, p, true).Absolute().Right(25).Bottom(7)
		})
		if overlayTitleBar {
			a.pinButton(c, p)
		}
		a.settingsDialogs(c, p)
		toastViewport(c, &a.tr.toasts)
		return
	}
	// The page holds still: its content scrolls in a box of its own, the
	// window's height (desktopContentContainer), under the fixed header
	// and footer, which blur what passes under them, with the browser's
	// standard bar on Windows. The translation's panel takes what the box
	// has left (#1992).
	g := float32(0)
	if mygoGOOS == "windows" && !blurOn(s) && a.tr.bodyScroll.MaxY >= .5 {
		g = browserBarWidth
	}
	ui.Column(c).Fill().TextColor(p.text).CaretColor(p.text).FontSize(float32(s.UIFontSize)).Children(func() {
		pageBackdrop(c, bg, 0)
		sc := ui.Scroll(c.Key("body")).Absolute().Top(0).Left(0).Right(0).Bottom(0).TrackScroll(&a.tr.bodyScroll)
		switch {
		case blurOn(s) && h > 0:
			// popupCardContentContainerBackgroundBlur: no bar, and the
			// content fades out under the header and the footer.
			black := ui.RGB(0, 0, 0)
			sc.Scrollbars(false).MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{Color: ui.Transparent, At: 58 / h}, {Color: black, At: 72 / h},
				{Color: black, At: (h - 60) / h}, {Color: ui.Transparent, At: (h - 40) / h},
			}})
		case mygoGOOS == "windows":
			browserBars(sc, ui.Color{})
		}
		// The box's top padding is the header's height, rounded.
		top := float32(math.Round(float64(a.tr.headerH)))
		sc.Children(func() {
			ui.Column(c).MinHeight(h).Padding(top, g, footerHeight, 0).Children(func() {
				plainText(ui.Column(c.Key("notices"))).Padding(0, 18).Shrink(0).Children(func() {
					a.ipNotice(c, p, s)
					if a.tr.img.dragOver {
						dropArea(c, p)
					}
					a.ocrStatus(c, p)
				})
				a.editor(c, p, s)
				if a.tr.running || a.tr.done || a.tr.err != "" {
					a.answer(c, p, s)
				}
			})
		})
		if g > 0 {
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Children(func() {
				browserBarArrows(c, true, false, ui.Color{})
			})
		}
		hdr := ui.Column(c.Key("header")).Absolute().Top(0).Left(0).Right(0).Children(func() { a.header(c, p, s, w) })
		// A header not laid out yet, as on the way back from the settings,
		// measures 0: keep the height it had, as the Tauri header keeps its
		// layout while hidden (#2002).
		if hh := hdr.LayoutBounds().H; hh > 0 && hh != a.tr.headerH {
			// The content's box is laid out from the header's height:
			// lay it out again from the new one.
			a.tr.headerH = hh
			c.After(0)
		}
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Children(func() { a.footer(c, p, s) })
	})
	if overlayTitleBar {
		a.pinButton(c, p)
	}
	a.wordCard(c, p, !a.tr.running)
	a.vocabModal(c, p)
	toastViewport(c, &a.tr.toasts)
	a.ttsNotifier(c, p)
}

func (a *App) header(c *ui.Context, p palette, s settings.Settings, w float32) {
	acts := a.Store.Actions()
	cur := a.currentAction()
	// As many actions as the header has room for, the rest in the menu.
	// The logo shows on macOS only (TranslatorWindow's showLogo), and the
	// languages lose their left padding without it.
	top, logoW, langsLeft := float32(30), float32(131), float32(10)
	if !overlayTitleBar {
		top, logoW, langsLeft = 10, 0, 0
	}
	langsW := 264 + 10 + langsLeft
	n := int((w-32-logoW-langsW-10-105)/37) + 1
	n = min(max(n, 1), 7, len(acts))
	shown := append([]store.Action(nil), acts[:n]...)
	if !slices.ContainsFunc(shown, func(x store.Action) bool { return x.ID == cur.ID }) {
		shown[n-1] = cur
	}
	var hidden []store.Action
	for _, act := range acts {
		if !slices.ContainsFunc(shown, func(x store.Action) bool { return x.ID == act.ID }) {
			hidden = append(hidden, act)
		}
	}
	// Fixed over the page, 65% of the header's color (none with the
	// window's blur) over a 20px backdrop blur.
	tint := p.header
	if blurOn(s) {
		tint = ui.Color{}
	}
	ui.Row(c).Padding(top, 16, 10, 16).AlignItems(ui.Center).Material(frosted{20, tint}).
		BorderWidth(0, 0, 1, 0).BorderColor(p.line).DragWindow().Children(func() {
		if logoW > 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Image(c, logo).Size(16, 16)
				ui.Text(c, "NextAI Translator").FontSize(12).FontWeight(600).LetterSpacing(.12).TextColor(p.body).SingleLine()
			})
		}
		ui.Spacer(c)
		ui.Row(c).Padding(5, 10, 5, langsLeft).Gap(10).AlignItems(ui.Center).Children(func() {
			// Tauri's selects have no Auto: the source shows the language
			// picked or detected, English at first, and the target the one
			// picked or the last run's, else the one a run would pick.
			src := cmp.Or(a.tr.source, a.tr.detected, "en")
			if code, ok := a.tr.sourceSel.pick(c.Key("source"), p, src, lang.Sources()); ok {
				a.tr.source = code
				a.retranslate()
			}
			swap := ghostButton(c, p, riTbArrowsExchange, "Exchange", 24, 14, 8, 1.1, p.tertiary)
			bwTip(c, p, swap, "Exchange", tipTop)
			if swap.Clicked() {
				a.swap()
			}
			tgt := cmp.Or(a.tr.target, a.tr.resolved, lang.PickAutoTarget(src, s.DefaultTargetLanguage, s.WritingTargetLanguage))
			if code, ok := a.tr.targetSel.pick(c.Key("target"), p, tgt, lang.Targets()); ok {
				a.tr.target = code
				a.retranslate()
			}
		})
		ui.Row(c).Margin(0, 0, 0, 10).Gap(4).AlignItems(ui.Center).Children(func() {
			for _, act := range shown {
				if a.actionButton(c.Key(act.ID), p, act, act.ID == cur.ID).Clicked() && act.ID != cur.ID {
					a.tr.actionID = act.ID
					a.retranslate()
				}
			}
		})
		more := ghostButton(c, p, riGrMoreVertical, T("More"), 24, 14, 8, 1.05, p.text).Margin(0, 0, 0, 5)
		// Tauri's menu is a hover popover: it opens 200ms after the pointer
		// comes onto the button and closes 200ms after it leaves both.
		if hot := more.Hovered() || (a.tr.menuOpen && a.tr.menuOnPanel); hot != a.tr.menuHot {
			a.tr.menuHot, a.tr.menuSince = hot, c.Now()
		}
		if a.tr.menuHot != a.tr.menuOpen {
			if wait := 200*time.Millisecond - c.Now().Sub(a.tr.menuSince); wait > 0 {
				c.After(wait)
			} else {
				a.tr.menuOpen = a.tr.menuHot
			}
		}
		if more.Clicked() {
			a.tr.menuOpen = true
		}
		if !a.tr.menuOpen {
			a.tr.menuOnPanel = false
		}
		ui.PopoverBase(c, more, &a.tr.menuOpen, func(panel ui.Element) {
			a.tr.menuOnPanel = panel.Hovered()
			fill, hi, dim := menuColors(p)
			// Popper centers the menu under the button and pushes it back
			// into the window, flush with its right edge, the header's
			// 16 right of the button.
			panel.AttachTo(more, ui.AnchorBottomEnd, ui.AnchorTopEnd).AttachEdgeMargin(0).Margin(13, -16, 0, 0).
				Background(fill).Radius(8).Padding(8, 0).MinWidth(150)
			bwMenuShadow(panel).Children(func() {
				// Base Web's arrow, pointing at the button's middle, in the
				// popover body's backgroundTertiary, which the list covers.
				arrow := ui.RGB(238, 238, 238)
				if p.dark {
					arrow = ui.RGB(51, 51, 51)
				}
				ui.Row(c).Absolute().Top(-6).Right(22).Width(12).Height(6).TextColor(arrow).Children(func() {
					ui.Icon(c, tipArrowUp).Size(12, 6)
				})
				item := func(icon *ui.SVG, size float32, label string, weight int) bool {
					it := ui.Row(c.Key(label)).Padding(8, 16).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(dim)
					if it.Hovered() {
						it.Background(hi)
					}
					it.Children(func() {
						ui.Icon(c, icon).Size(size, size)
						ui.Text(c, label).FontSize(14).LineHeight(20.0 / 14).FontWeight(weight).SingleLine()
					})
					return it.Clicked()
				}
				for _, act := range hidden {
					// Actions' icons are 15px, the manager's 1em.
					if item(actionIcon(act.Icon), 15, actionLabel(act), 400) {
						a.tr.menuOpen = false
						a.tr.actionID = act.ID
						a.retranslate()
					}
				}
				// StatefulMenu's divider, always there: border300, black
				// or white at .12.
				divider := ui.RGBA(0, 0, 0, .12)
				if p.dark {
					divider = ui.RGBA(255, 255, 255, .12)
				}
				ui.Box(c).Height(1).Margin(4, 12).Background(divider)
				if item(riGiPlatform, 14, T("Action Manager"), 500) {
					a.tr.menuOpen = false
					a.OpenActions()
				}
			})
		})
	})
}

// actionButton shows an action: its icon and name while it is the one
// chosen, else only its icon.
func (a *App) actionButton(c *ui.Context, p palette, act store.Action, active bool) ui.Element {
	label := actionLabel(act)
	b := ui.Row(c).Height(27).Padding(6, 8).Gap(4).Radius(4).AlignItems(ui.Center).Cursor(ui.CursorPointer).
		Focusable().Role(ui.RoleButton).Label(label)
	bwRing(b)
	bwTip(c, p, b, label, tipBottom)
	// Base Web's button: its hover fill in 200ms, linear.
	b.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: ui.Linear, Colors: true})
	switch {
	case active && p.dark:
		quietPrimary(b, p)
	case active:
		b.Background(p.primaryBg).TextColor(p.primaryFg)
		if b.Hovered() {
			b.Background(primaryHover(p))
		}
	default:
		b.Background(p.secondaryBtn).TextColor(p.text)
		if b.Hovered() {
			b.Background(actionSecondaryHover(p))
		}
	}
	b.Children(func() {
		ui.Icon(c, actionIcon(act.Icon)).Size(15, 15)
		if active {
			ui.Text(c, label).FontSize(12).FontWeight(500).SingleLine().MaxWidth(100)
		}
	})
	return b
}

// actionSecondaryHover is the hover fill of a mini secondary Button, as
// the Tauri app's stylesheet has it.
func actionSecondaryHover(p palette) ui.Color {
	if p.dark {
		return ui.RGB(84, 84, 84)
	}
	return secondaryHover(p)
}

// bwRing is Base Web's ring of a button focused from the keyboard: 3px of
// the accent inside it.
func bwRing(b ui.Element) {
	b.FocusRing(false)
	if b.FocusVisible() {
		b.InsetShadow(0, 0, 0, 3, bwAccent)
	}
}

// chromeRing is Chromium's own ring of an element without a style of its
// own focused from the keyboard (outline: auto): 2px of near black astride
// its edge, in 1px of white that shows on a dark page.
func chromeRing(e ui.Element) ui.Element {
	e.FocusRingColor(ui.RGB(16, 16, 16)).FocusRingOffset(-1)
	if e.FocusVisible() {
		e.Shadow(0, 0, 0, 2, ui.RGB(255, 255, 255))
	}
	return e
}

// langSelect is the Tauri app's language select: 110 wide, its value and
// a caret on a gray field, opening a list of the languages.
// shownLang is a translator's language select, which shows a language the
// translator works out each frame rather than one it keeps.
type shownLang struct{ value, was string }

// pick shows the select on shown, and reports the language chosen in it
// since the frame before.
func (l *shownLang) pick(c *ui.Context, p palette, shown string, cfgs []lang.Config) (string, bool) {
	chose := l.value != l.was
	code := l.value
	if !chose {
		l.value = shown
	}
	l.was = l.value
	codes, names := langOptions(cfgs, "")
	langSelect(c, p, &l.value, codes[1:], names[1:])
	return code, chose
}

func langSelect(c *ui.Context, p palette, value *string, codes, names []string) bool {
	name := names[0]
	for i, code := range codes {
		if code == *value {
			name = names[i]
		}
	}
	sel := ui.SelectBase(c, value)
	t := sel.Trigger.Row().Size(110, 32).Padding(0, 12).Gap(4).Radius(4).AlignItems(ui.Center).
		// Base Web's search input, whose border is its ring.
		Background(p.control).Border(2, p.control).Cursor(ui.CursorText).FocusRing(false)
	if t.Focused() {
		t.BorderColor(p.focus)
	}
	t.Children(func() {
		// a div, under the page's spacing
		ui.Text(c, name).FontSize(12).SingleLine().Grow(1).LetterSpacing(pageSpacing)
		ui.Icon(c, iconCaret).Size(16, 16)
	})
	sel.Popup(func(panel ui.Element) {
		fill, hi, dim := menuColors(p)
		// WKWebView lays the list right under the field, 296 high.
		gap, high := float32(1), float32(295)
		if mygoGOOS == "darwin" {
			gap, high = 0, 296
		}
		bwMenuShadow(panel.Margin(gap, 0, 0, 0).Background(fill).Radius(8).Clip())
		list := ui.Scroll(c.Key("options")).MaxHeight(high).Width(110)
		// Base Web centers the choice in the list as it opens.
		centered := ui.Local(list, "centered", func() bool { return false })
		list.Children(func() {
			ui.Column(c).Padding(8, 0).Children(func() {
				for i, code := range codes {
					it := sel.Item(code).Padding(8, 16)
					if code == *value && !*centered {
						*centered = true
						it.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
					}
					col, weight := dim, 400
					if code == *value {
						col, weight = p.text, 600
						if mygoGOOS == "darwin" {
							weight = 700 // the option's bold
						}
					}
					if it.Highlighted() || code == *value {
						it.Background(hi)
					}
					it.Children(func() {
						ui.Text(c, names[i]).FontSize(14).LineHeight(20.0 / 14).FontWeight(weight).TextColor(col).Wrap()
					})
				}
			})
		})
	})
	return t.Changed()
}

// editorRows are the Tauri window's editorRows: the input is ten lines
// high there, where the popup's grows from 3 to 12.
const editorRows = 10

// editorHeight is the height of the input of rows lines of fs, in its
// padding and border.
func editorHeight(rows int, fs float32) float32 { return float32(rows)*editorLineHeight(fs) + 8 + 4 }

// editorLineHeight is the input's line height for its font size fs:
// max(20px, 1.3em), so that the lines of a large font do not overlap.
func editorLineHeight(fs float32) float32 { return max(20, 1.3*fs) }

// editorHeightKey is where the Tauri translator keeps the height its
// input was dragged to, in its localStorage.
const editorHeightKey = "translator_editor_height"

// loadEditorHeight gives the input the height it was dragged to before,
// at most 70% of the window's height h, as the Tauri translator does
// once as it mounts.
func (a *App) loadEditorHeight(h float32) {
	if a.tr.editorLoaded {
		return
	}
	a.tr.editorLoaded = true
	if v, err := strconv.ParseFloat(a.Store.GetItem(editorHeightKey), 64); err == nil && v > 0 {
		a.tr.editorH = min(float32(v), float32(math.Round(float64(h)*.7)))
	}
}

// highlightRanges are the rune ranges of words in text, any case, as
// HighlightInTextarea marks them.
func highlightRanges(text string, words []string) [][2]int {
	low := []rune(strings.ToLower(text))
	var out [][2]int
	for _, w := range words {
		wr := []rune(strings.ToLower(strings.TrimSpace(w)))
		if len(wr) == 0 {
			continue
		}
		for i := 0; i+len(wr) <= len(low); i++ {
			if string(low[i:i+len(wr)]) == string(wr) {
				out = append(out, [2]int{i, i + len(wr)})
				i += len(wr) - 1
			}
		}
	}
	return out
}

// actionIconButton is the Tauri translator's actionButton: an icon padded
// 7 on a rounded hover, gray until hovered.
func actionIconButton(c *ui.Context, p palette, key string, icon *ui.SVG, size float32, label string, side ...tipSide) ui.Element {
	b := ui.Row(c.Key(key)).Padding(7).Radius(8).Center().Cursor(ui.CursorPointer).Shrink(0).
		Role(ui.RoleButton).Label(label)
	bwTip(c, p, b, label, append(side, tipBottom)[0])
	actionMotion(b, p)
	if icon != nil {
		// A button without an icon takes its content from the caller.
		b.Children(func() { ui.Icon(c, icon).Size(size, size) })
	}
	return b
}

// actionMotion is styles.actionButton's states: contentPrimary on a faint
// fill and 1.08 under the pointer, .92 pressed, all eased over 200ms by
// cubic-bezier(.4, 0, .2, 1).
func actionMotion(b ui.Element, p palette) {
	hoverMotion(b, p, 1.08, .92, p.secondary)
}

// hoverMotion is the states of the Tauri app's small icon buttons:
// contentPrimary on a faint fill and grow under the pointer, shrink
// pressed, all eased over 200ms by cubic-bezier(.4, 0, .2, 1).
func hoverMotion(b ui.Element, p palette, grow, shrink float32, rest ui.Color) {
	scale, bg, fg := float32(1), ui.RGBA(0, 0, 0, 0), rest
	if b.Hovered() {
		scale, bg, fg = grow, ui.RGBA(0, 0, 0, .05), p.text
		if p.dark {
			bg = ui.RGBA(255, 255, 255, .08)
		}
	}
	if b.Pressed() {
		scale = shrink
	}
	ease := ui.Animation{Duration: 200 * time.Millisecond, Ease: wiFadeEase}
	scale = b.AnimateTo("scale", scale, ease)
	b.Scale(scale, scale).Background(b.AnimateColor("bg", bg, ease)).TextColor(b.AnimateColor("fg", fg, ease))
}

// disabledIconButton is actionButtonDisabled: the icon faded, taking no
// click.
func disabledIconButton(c *ui.Context, p palette, key string, icon *ui.SVG, size float32, label string) {
	// Its tip shows, as the Tauri div's does: it is only styled disabled.
	b := ui.Row(c.Key(key)).Padding(7).Radius(8).Center().Opacity(.4).TextColor(p.faint).
		Role(ui.RoleButton).Label(label)
	bwTip(c, p, b, label, tipTop)
	b.Children(func() {
		ui.Icon(c, icon).Size(size, size)
	})
}

func (a *App) editor(c *ui.Context, p palette, s settings.Settings) {
	act := a.currentAction()
	isTranslate := act.Mode == store.ModeTranslate
	// The Tauri content starts the header's full height down, the
	// editor's container 18 below it.
	ui.Column(c.Key("editor")).Padding(18, 18, 14, 18).Children(func() {
		// The Dropzone's root takes the focus by Tab (tabIndex 0), ringed
		// by Chromium; Enter or Space there opens a file picker, which a
		// click does not (noClick). It is no button (role="presentation"),
		// so the input and its clear button inside it keep their own names.
		drag := chromeRing(ui.Column(c.Key("drop-zone")).Focusable().Role(ui.RoleGroup)).Children(func() {
			// The textarea and its resize grip (resize='vertical').
			ui.Column(c.Key("input-box")).Children(func() {
				fs := float32(s.FontSize)
				height := editorHeight(editorRows, fs)
				if a.tr.editorH > 0 {
					height = a.tr.editorH
				}
				ta := ui.TextAreaBase(c.Key("input"), &a.tr.input).AutoFocus().Label(T("Please enter the text you want to translate here.")).
					Height(height).Padding(4, 36, 4, 8).Radius(8).Border(2, p.control).TextColor(p.body).
					FontSize(fs).LineHeight(editorLineHeight(fs) / fs).
					OnTextKey(func(k ui.TextKey) bool {
						// Enter submits, Shift+Enter breaks the line.
						if k.Key == ui.KeyEnter && k.Mods&ui.Shift == 0 {
							a.tr.input = k.Text()
							a.submit()
							return true
						}
						return false
					}).
					OnPaste(func(text string) bool {
						if text == "" {
							a.pasteImage()
							return true
						}
						return false
					}).
					OnChange(func() {
						// Emptying the input by hand clears the translation
						// too, as the clear button does.
						if a.tr.input == "" {
							a.clearTranslation()
						}
					})
				if act.Mode == store.ModeExplainCode {
					ta.Font(webMono)
				}
				if a.tr.focusEditor {
					a.tr.focusEditor = false
					ta.Focus()
				}
				if blurOn(s) {
					ta.Border(1, p.control)
				}
				// The right padding leaves room for the clear button.
				areaScroll(ta, &a.tr.inScroll, [4]float32{4, 36, 4, 8})
				// The marks of highlight-in-textarea: the word being read, or
				// else the word the run explains, or else the words of the Big
				// Bang, behind the text.
				if r, ok := a.spokenRange("input", a.tr.speakIn); ok && r[1] <= len(a.tr.input) {
					back := ui.RGBA(39, 110, 241, .14)
					if p.dark {
						back = ui.RGBA(76, 132, 255, .3)
					}
					ta.TextRanges(ui.TextRange{Start: utf8.RuneCountInString(a.tr.input[:r[0]]),
						End: utf8.RuneCountInString(a.tr.input[:r[1]]), Background: back, Radius: 3})
				} else {
					words := a.tr.highlight
					if a.tr.selectedWord != "" {
						words = []string{a.tr.selectedWord}
					}
					back := ui.RGBA(248, 195, 205, .6)
					if p.dark {
						back = ui.RGBA(181, 73, 91, .5)
					}
					var tr []ui.TextRange
					for _, r := range highlightRanges(a.tr.input, words) {
						tr = append(tr, ui.TextRange{Start: r[0], End: r[1], Background: back, Radius: 2})
					}
					ta.TextRanges(tr...)
				}
				// The words selected in the input: read aloud when the settings
				// ask, and in the translate mode, once the pointer lets go or the
				// input loses the focus, the word the run explains.
				selected := ""
				i, j := ta.TextSelection()
				r := []rune(a.tr.input)
				i, j = min(max(min(i, j), 0), len(r)), min(max(max(i, j), 0), len(r))
				if i != j {
					selected = strings.TrimSpace(string(r[i:j]))
				}
				pressed, focused := ta.Pressed(), ta.Focused()
				if !pressed && selected != a.tr.selected {
					a.tr.selected = selected
					if selected != "" && s.ReadSelectedWordsFromInputElementsText {
						a.stopSpeaking()
						a.speak("input", selected, a.inputLang(), s)
					}
				}
				released := a.tr.inputPressed && !pressed
				blurred := a.tr.inputFocused && !focused
				a.tr.inputPressed, a.tr.inputFocused = pressed, focused
				if !isTranslate {
					a.tr.selectedWord = ""
				} else if released || blurred {
					word := selected
					if i == 0 && j == len(r) {
						word = ""
					}
					a.selectWord(word)
				}
				if ta.Focused() {
					// The dark theme's focus border is quieter than its
					// near-white focus.
					focus := p.focus
					if p.dark {
						focus = ui.RGBA(255, 255, 255, .4)
					}
					ta.Background(p.input).BorderColor(focus)
				} else {
					ta.Background(p.control).BorderColor(p.control)
				}
				if blurOn(s) {
					bg := p.control
					if ta.Focused() {
						bg = p.input
					}
					ta.Background(bg.Alpha(.5))
				}
				a.editorGrip(c, p, height)
				areaArrows(c, &a.tr.inScroll)
				if a.tr.input != "" {
					a.clearInputButton(c, p)
				}
			})
			a.submitRow(c, p, s)
		})
		if drag.Clicked() && drag.FocusVisible() {
			a.uploadImage()
		}
		if files := drag.DroppedFiles(); len(files) > 0 {
			a.dropImages(files)
		}
		// The Dropzone shows its area above the input while a file is over
		// it, the next frame.
		if over := drag.FileDragOver(); over != a.tr.img.dragOver {
			a.tr.img.dragOver = over
			c.Invalidate()
		}
		a.editorButtons(c, p, s)
	})
}

// clearInputButton is the 28px cross at the input's top right corner,
// shown while it holds text.
func (a *App) clearInputButton(c *ui.Context, p palette) {
	b := ui.Row(c.Key("clear-input")).Absolute().Top(4).Right(4).Size(28, 28).Radius(6).Center().
		Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(T("Clear input"))
	titleTip(c, b, T("Clear input"))
	bg, fg := ui.RGBA(0, 0, 0, 0), p.tertiary
	if b.Hovered() {
		bg, fg = p.hover, p.text
	}
	// Its colours ease over .15s; its press does not.
	ease := ui.Animation{Duration: 150 * time.Millisecond, Ease: cssEase}
	b.Background(b.AnimateColor("bg", bg, ease)).TextColor(b.AnimateColor("fg", fg, ease))
	if b.Pressed() {
		b.Scale(.97, .97)
	}
	b.Children(func() { ui.Icon(c, riRxCross2).Size(16, 16) })
	if b.Clicked() {
		a.clearInput()
	}
}

// clearInput empties the input and the translation, and focuses the
// input.
func (a *App) clearInput() {
	a.SetInput("", false)
	a.tr.lastSubmitted, a.tr.ran = "", navEntry{}
	a.tr.focusEditor = true
}

// clearTranslation drops the translation and stops the run writing it, as
// the Tauri clearTranslation empties translateDeps.text, whose effect
// aborts the run.
func (a *App) clearTranslation() {
	a.Stop()
	a.tr.lastSubmitted, a.tr.ran = "", navEntry{}
	a.tr.output, a.tr.err, a.tr.done, a.tr.notLogin = "", "", false, false
}

// editorGrip is the corner of Chromium's textarea resizer, which drags
// the input taller or shorter.
func (a *App) editorGrip(c *ui.Context, p palette, height float32) {
	col := ui.RGB(158, 158, 158)
	if p.dark {
		col = ui.RGB(110, 110, 110)
	}
	icon, in := iconGrip, float32(0)
	if mygoGOOS == "darwin" {
		// WebKit's resizer: larger dots, a pixel further in.
		icon, in = iconGripWebKit, 1.1
		col = ui.RGB(200, 200, 200)
		if p.dark {
			col = ui.RGB(100, 100, 100)
		}
	}
	g := ui.Row(c.Key("grip")).Absolute().Right(0).Bottom(0).Size(15, 15).Justify(ui.End).AlignItems(ui.End).
		Cursor(ui.CursorResizeNS).TextColor(col)
	g.Children(func() { ui.Icon(c, icon).Size(10, 10).Margin(0, in, in, 0) })
	if _, dy, ok := g.Dragged(); ok && dy != 0 {
		a.tr.editorH = max(height+dy, editorHeight(1, float32(a.Settings.Get().FontSize)))
		a.tr.gripMoved = true
	}
	// The height is kept once the pointer lets go, in whole pixels, as the
	// textarea's offsetHeight.
	if a.tr.gripMoved && !g.Pressed() {
		a.tr.gripMoved = false
		_ = a.Store.SetItem(editorHeightKey, strconv.Itoa(int(math.Round(float64(a.tr.editorH)))))
	}
}

// selectWord makes word, selected in the input, the word the run explains,
// translating again when there is a translation to replace.
func (a *App) selectWord(word string) {
	if word == a.tr.selectedWord {
		return
	}
	a.tr.selectedWord = word
	if word != "" {
		a.tr.highlight = nil
	}
	if a.tr.done || a.tr.running {
		a.Translate()
	}
}

// submit runs the current action on the input, as handleSubmit.
func (a *App) submit() {
	if strings.TrimSpace(a.tr.input) == "" {
		return
	}
	a.tr.source = "" // a new text is detected again, as getTranslateDeps does
	a.Translate()
}

// showSubmit is the Tauri showSubmitButton: while the input says
// something else than the text of the last run or the one given to it.
func (a *App) showSubmit() bool {
	return a.tr.input != "" && a.tr.input != a.tr.lastSubmitted
}

// submitRow is the row under the input with its token count, the hint
// and Submit.
func (a *App) submitRow(c *ui.Context, p palette, s settings.Settings) {
	if !a.showSubmit() {
		return
	}
	ease := ui.CubicBezier(.23, 1, .32, 1)
	ui.Row(c.Key("submit-row")).Height(36).Padding(8, 0, 0, 0).AlignItems(ui.Center).Clip().
		Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: ease,
			Enter: &ui.Motion{Opacity: 0, Collapse: true}, ExitDuration: 150 * time.Millisecond, ExitEase: ease,
			Exit: &ui.Motion{Opacity: 0, Collapse: true}}).Children(func() {
		ui.Text(c, strconv.Itoa(countTokens(a.tr.input))).FontSize(12).Font(webMono).
			TextColor(p.tertiary).Opacity(.7).SingleLine()
		ui.Spacer(c)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			plainText(ui.Text(c, "Press <Enter> to submit, <Shift+Enter> for a new line.")).FontSize(11).
				TextColor(p.tertiary).Opacity(.7).SingleLine().Shrink(1).Ellipsis("…")
			b := ui.Row(c.Key("submit")).Height(28).Padding(4, 8).Gap(6).Radius(4).AlignItems(ui.Center).
				Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton).Label(T("Submit")).Shrink(0)
			bwRing(b)
			quietPrimary(b, p)
			b.Children(func() {
				ui.Icon(c, riIoIosRocket).Size(13, 13)
				ui.Text(c, T("Submit")).FontSize(12).SingleLine()
			})
			if b.Clicked() {
				a.submit()
			}
		})
	})
}

// editorButtons are the row under the input: the image upload and the
// word book on the left; stop or retry, speak and copy on the right. The
// cross in the input clears it.
func (a *App) editorButtons(c *ui.Context, p palette, s settings.Settings) {
	ui.Row(c.Key("editor-buttons")).Margin(4, 0, 0, 0).Gap(4).AlignItems(ui.Center).Children(func() {
		// The upload is a Dropzone's root, which Tab reaches; the other
		// buttons are divs, which it passes over. Its tip is the pointer's
		// only: the Tooltip's focus handler does not reach the root.
		upload := false
		root := chromeRing(ui.Row(c.Key("upload-root")).Radius(8).Shrink(0).Focusable())
		root.Children(func() {
			label := T("Upload an image for OCR translation")
			tip := label
			if a.tr.img.tipOff {
				tip = ""
			}
			b := actionIconButton(c, p, "upload", riBsTextareaT, 18, tip).Label(label)
			upload = b.Clicked()
			// The tip comes back once the pointer is off the button, given
			// the moment the window takes to see it again after the dialog.
			if a.tr.img.tipOff && !a.tr.img.picking && !b.Hovered() {
				if wait := 300*time.Millisecond - c.Now().Sub(a.tr.img.pickedAt); wait > 0 {
					c.After(wait)
				} else {
					a.tr.img.tipOff = false
				}
			}
		})
		if upload || root.Clicked() {
			a.uploadImage()
		}
		total := strconv.Itoa(a.Store.CountWords())
		if actionIconButton(c, p, "wordbook", riAiOutlineFileSync, 18, T("words are collected", total), tipTop).Clicked() {
			a.tr.showWordbook = !a.tr.showWordbook
		}
		if a.tr.showWordbook {
			if actionIconButton(c, p, "review", riMdGrade, 18, T("Collection Review"), tipTop).Clicked() {
				a.openVocab("vocabulary")
			}
			if actionIconButton(c, p, "csv", riTbCsv, 18, T("Export your collection as a csv file"), tipTop).Clicked() {
				a.exportVocabulary()
			}
			bb := actionIconButton(c, p, "big-bang", nil, 18, "Big Bang", tipTop)
			bb.Children(func() { ui.Image(c, riFcIdea).Size(18, 18) })
			if bb.Clicked() {
				a.openVocab("article")
			}
		}
		ui.Spacer(c)
		if a.tr.input == "" {
			return
		}
		if a.tr.running {
			if actionIconButton(c, p, "stop", riRxStop, 18, T("Stop")).Clicked() {
				a.Stop()
			}
		} else if a.tr.output != "" {
			if actionIconButton(c, p, "retry", riRxReload, 18, T("Retry")).Clicked() {
				a.Retry()
			}
		}
		spoken := a.tr.input
		if a.tr.selectedWord != "" {
			spoken = a.tr.selectedWord
		}
		// The words read are marked where they are in the input: the
		// selected word's first place, as indexOf in Translator.tsx.
		offset := 0
		if a.tr.selectedWord != "" {
			offset = strings.Index(a.tr.input, a.tr.selectedWord)
		}
		a.speakerButtonWords(c, p, "input", spoken, a.inputLang(), 18, func(start, end int) {
			if offset >= 0 {
				a.tr.speakIn = spokenWord{offset + start, offset + end, a.sp.gen}
			}
		})
		a.copyButton(c, p, "copy-input", a.tr.input)
	})
}

// copyButton is the Tauri CopyButton: a 16px icon that copies text and
// says so in a toast.
func (a *App) copyButton(c *ui.Context, p palette, key, text string) {
	if actionIconButton(c, p, key, riRxCopy, 16, T("Copy to clipboard")).Clicked() {
		c.WriteClipboardThen(text, func(err error) {
			if err == nil {
				a.toast(T("Copy to clipboard"), "👏", 3*time.Second)
			}
		})
	}
}

// actionWords are the pill's words while an action runs and once it is
// done, as actionStrItems; the Tauri pill shows them in English.
var actionWords = map[string][2]string{
	store.ModeAnalyze:     {"Analyzing...", "Analyzed"},
	store.ModePolishing:   {"Polishing...", "Polished"},
	store.ModeTranslate:   {"Translating...", "Translated"},
	store.ModeSummarize:   {"Summarizing...", "Summarized"},
	store.ModeExplainCode: {"Explaining...", "Explained"},
	"big-bang":            {"Writing...", "Written"},
}

// statusWords are the pill's words of the current action, while it runs
// and once it is done: a translation into the language it is in polishes.
func (a *App) statusWords() (string, string) {
	mode := a.tr.ran.actionMode
	if a.tr.ran.actionID == 0 && mode == "" {
		mode = a.currentAction().Mode
	}
	words, ok := actionWords[mode]
	if !ok {
		words = [2]string{"Processing...", "Processed"}
	}
	if mode == store.ModeTranslate && a.tr.ran.source != "" && a.tr.ran.source == a.tr.ran.target {
		words = actionWords[store.ModePolishing]
	}
	return words[0], words[1]
}

// status is the pill's words and emoji.
func (a *App) status() (string, string) {
	running, done := a.statusWords()
	switch {
	case a.tr.running:
		return running, "✍️"
	case a.tr.err != "":
		return "Error", "😢"
	case a.tr.stopped:
		return "Stopped", "⏹️"
	}
	return done, "👍"
}

// docLink is a GitHub doc of the app, in Chinese for a Chinese interface.
func docLink(s settings.Settings, name string) string {
	if strings.Contains(strings.ToLower(s.I18n), "zh") {
		name += "-cn"
	}
	return "https://github.com/nextai-translator/nextai-translator/blob/main/docs/" + name + ".md"
}

// noteLine is the line under an error: words, a link, and words.
func noteLine(c *ui.Context, p palette, key string, size float32, before, label, url, after string) {
	ui.RichText(c.Key(key), ui.Span{Text: before}).FontSize(size).TextColor(p.text).Wrap().Children(func() {
		ui.Link(c.Key(key+"-link"), label, url).TextColor(p.secondary).Underline()
		if after != "" {
			ui.Text(c, after)
		}
	})
}

// answer is the translation's panel (desktopTranslatedPanel): it takes
// the rest of the content's box, at least 96 tall, and the translation
// scrolls inside it, over the buttons that act on it.
func (a *App) answer(c *ui.Context, p palette, s settings.Settings) {
	// The window's own colour, outlined by a hairline, as the Tauri app
	// has it; the padding is a pixel less on each side, for the border.
	line := ui.RGBA(0, 0, 0, .08)
	if p.dark {
		line = ui.RGBA(255, 255, 255, .1)
	}
	// The Tauri app lays the translation out in the direction of the
	// source language (Translator.tsx's translatedLanguageDirection), and
	// the input left to right whatever its language.
	dir := ui.LeftToRight
	if lang.Get(a.inputLang()).RTL {
		dir = ui.RightToLeft
	}
	// Its padding is 21 at the top, under the border, where the
	// translation's box goes 14 up into it.
	plainText(ui.Column(c.Key("answer"))).Basis(96).Grow(1).Shrink(0).MinHeight(96).Margin(0, 18, 12, 18).
		Padding(7, 5, 5, 13).Radius(10).Border(1, line).Direction(dir).Children(func() {
		word, emoji := a.status()
		pillBg, pillFg := p.pill, p.secondary
		if a.tr.err != "" {
			pillBg, pillFg = ui.RGB(254, 242, 242), ui.RGB(220, 38, 38)
			if p.dark {
				pillBg, pillFg = ui.RGBA(220, 38, 38, .15), ui.RGB(252, 165, 165)
			}
		}
		ui.Row(c).Absolute().Top(-12).Left(0).Right(0).Justify(ui.Center).Children(func() {
			ui.Row(c).Padding(4, 16).Gap(6).Radius(12).Background(pillBg).AlignItems(ui.Center).LetterSpacing(.3).Children(func() {
				ui.Text(c, word).FontSize(10).FontWeight(500).LetterSpacing(.3).LineHeight(1.6).TextColor(pillFg).SingleLine()
				if !a.tr.running {
					ui.Text(c, emoji).FontSize(10).LineHeight(1.6).SingleLine()
					return
				}
				// The writing hand: a 10px box it overflows, 3 after the gap,
				// where it moves 3 left and back every 1.3s, as Tauri's
				// keyframes move the inline ::after, whose bottom margin
				// moves nothing.
				k := float32(0)
				if !c.Preferences().ReduceMotion {
					if t := float32(c.Now().UnixMilli()%1300) / 650; t <= 1 {
						k = cssEase(t)
					} else {
						k = 1 - cssEase(t-1)
					}
					c.After(time.Second / 60)
				}
				ui.Box(c).Width(10).Margin(0, 0, 0, 3).Children(func() {
					ui.Text(c, emoji).FontSize(10).LineHeight(1.6).Translate(-3*k, 0).SingleLine()
				})
			})
		})
		if a.tr.err != "" {
			a.errorBox(c, p, s)
			return
		}
		body := ui.Column(c.Key("answer-body")).Grow(1)
		body.Children(func() {
			if a.tr.output != "" {
				// desktopTranslatedScroll: 8 clear of its bar, whose
				// gutter, the browser's standard one on Windows, it keeps
				// whether or not the translation overflows.
				gutter := float32(0)
				sc := ui.Scroll(c.Key("answer-scroll")).Grow(1).TrackScroll(&a.tr.outScroll)
				if mygoGOOS == "windows" {
					gutter = browserBarWidth
					browserBars(sc, ui.Color{})
				}
				sc.Padding(0, 8+gutter, 0, 0).Children(func() { a.output(c, p, s) })
				a.outputButtons(c, p, s)
				if gutter > 0 && a.tr.outScroll.MaxY >= .5 {
					r, b := sc.LayoutBounds(), body.LayoutBounds()
					ui.Box(c).Absolute().Left(r.X-b.X).Top(r.Y-b.Y).Size(r.W, r.H).Children(func() {
						browserBarArrows(c, true, false, ui.Color{})
					})
				}
			}
			a.notLoginNote(c, p, s)
		})
	})
}

// errorBox is the Tauri errorMessage, with the ChatGPT FAQ under it.
func (a *App) errorBox(c *ui.Context, p palette, s settings.Settings) {
	fg, bg, border := ui.RGB(220, 38, 38), ui.RGBA(220, 38, 38, .05), ui.RGBA(220, 38, 38, .08)
	if p.dark {
		fg, bg, border = ui.RGB(252, 165, 165), ui.RGBA(220, 38, 38, .1), ui.RGBA(220, 38, 38, .15)
	}
	ui.Row(c.Key("error")).Margin(14, 0, 0, 0).Padding(10, 14).Gap(8).Radius(10).Background(bg).Border(1, border).
		AlignItems(ui.Center).Role(ui.RoleAlert).Children(func() {
		ui.Text(c, a.tr.err).FontSize(13).LineHeight(1.6).TextColor(fg).Selectable().Wrap().Grow(1)
		if actionIconButton(c, p, "err-retry", riRxReload, 18, T("Retry")).Clicked() {
			a.Retry()
		}
	})
	if s.Provider == engine.ChatGPT {
		noteLine(c, p, "faq", 14, T("Go to the")+" ", "FAQ Page", docLink(s, "chatgpt"), " "+T("to get the solutions."))
	}
	a.notLoginNote(c, p, s)
}

// notLoginNote is the line asking to log in, or pointing to the tutorial,
// after the provider refused the request.
func (a *App) notLoginNote(c *ui.Context, p palette, s settings.Settings) {
	if !a.tr.notLogin {
		return
	}
	switch s.Provider {
	case engine.ChatGPT:
		noteLine(c, p, "login", 12, T("Please login to ChatGPT Web")+": ", "Login", "https://chat.openai.com", "")
	case engine.Kimi:
		noteLine(c, p, "login", 12, T("Go to the")+" ", "Tutorial", docLink(s, "kimi"), " "+T("to get your API Key."))
	case engine.ChatGLM:
		noteLine(c, p, "login", 12, T("Go to the")+" ", "Tutorial", docLink(s, "chatglm"), " "+T("to get your API Key."))
	}
}

// output is the answer as the action renders it: Markdown for code and
// actions that ask for it, LaTeX, or lines with their phonetics, examples
// and words explained on hover.
func (a *App) output(c *ui.Context, p palette, s settings.Settings) {
	act := a.currentAction()
	fs := float32(s.FontSize)
	switch {
	case act.Mode != store.ModeExplainCode && act.OutputRenderingFormat == "latex":
		// The Tauri translator's <Latex>: the text as it is, its math laid
		// out.
		ui.Column(c.Key("latex")).Padding(fs/2, 0).Gap(fs / 2).Selectable().Children(func() {
			latexOutput(c, "latex", a.tr.output, fs, p.body)
		})
	case act.Mode == store.ModeExplainCode || act.OutputRenderingFormat == "markdown":
		th := markdown.DefaultTheme(c.Theme())
		// 24 DIP lines and half an em between paragraphs, as on the web.
		th.FontSize, th.LineHeight, th.BlockSpacing, th.Text = fs, 24/(fs*1.2), .5, p.body
		o := &markdown.Options{Theme: th}
		ui.Box(c.Key("md")).Padding(fs/2, 0).Selectable().Children(func() {
			if a.tr.running {
				markdown.Stream(c, a.tr.output, o)
			} else {
				markdown.View(c, a.tr.output, o)
			}
		})
	default:
		a.outputLines(c, p, s)
	}
}

// caretSpan is the caret after a line being written in fs: an object the
// line draws as a bar, as tall as the Tauri span's border, the page
// font's ascent and descent.
func caretSpan(fs float32) ui.Span {
	m := ui.Font{Size: fs}.Metrics()
	return ui.Span{Text: "\uFFFC", ObjectWidth: 7, ObjectHeight: m.Ascent, ObjectDescent: m.Descent}
}

// caretEase is the Tauri caret's blink, ease-in-out between #888 and
// transparent.
var caretEase = ui.CubicBezier(.42, 0, .58, 1)

// caretAlpha is how much of the caret shows now, as the Tauri caret's
// 600ms blink fades it out and back in.
func caretAlpha(c *ui.Context) float32 {
	if c.Preferences().ReduceMotion {
		return 1
	}
	t := float32(c.Now().UnixMilli()%600) / 300
	if t < 1 {
		return 1 - caretEase(t)
	}
	return caretEase(t - 1)
}

// outputLines are the translation's lines, as the Tauri translator's
// paragraphs: the word looked up and its star first in the word mode.
func (a *App) outputLines(c *ui.Context, p palette, s settings.Settings) {
	fs := float32(s.FontSize)
	lineLang := a.outputLang(s)
	if a.tr.wordMode {
		lineLang = a.inputLang()
	}
	lines := strings.Split(a.tr.output, "\n")
	spoken, speaking := a.spokenRange("output", a.tr.speakOut)
	lineStart := 0
	ui.Column(c.Key("lines")).Padding(fs/2, 0).Gap(fs / 2).TextColor(p.body).Selectable().Children(func() {
		for i, line := range lines {
			start := lineStart
			lineStart += len(line) + 1
			// The word being read, in the line's bytes.
			hl := [2]int{}
			if speaking {
				hl = [2]int{max(0, spoken[0]-start), min(len(line), spoken[1]-start)}
			}
			last := i == len(lines)-1
			if line == "" && !(last && a.tr.running) {
				continue
			}
			key := "p-" + strconv.Itoa(i)
			if a.tr.running {
				spans := []ui.Span{{Text: line}}
				if last {
					spans = append(spans, caretSpan(fs))
				}
				alpha := caretAlpha(c)
				if last && !c.Preferences().ReduceMotion {
					c.After(time.Second / 60)
				}
				ui.RichText(c.Key(key), spans...).FontSize(fs).LineHeight(24 / fs).Wrap().
					DrawObjects(func(pt *ui.Painter, at int, r ui.Rect) {
						// WebKit snaps a border's edges to whole pixels.
						sc := pt.Scale()
						snap := func(y float32) float32 { return float32(math.Round(float64(y*sc))) / sc }
						top, bottom := snap(r.Y), snap(r.Y+r.H)
						pt.Fill(ui.Rect{X: r.X + 4, Y: top, W: fs * .2, H: bottom - top}, ui.RGBA(136, 136, 136, alpha), 0)
					})
				continue
			}
			if a.tr.wordMode && i == 0 {
				ui.Row(c.Key(key)).Gap(5).AlignItems(ui.Center).Children(func() {
					a.phoneticLine(c, p, key+"-t", line, lineLang, fs, hl)
					label, icon := T("Add to collection"), riMdOutlineGrade
					if a.tr.collected {
						label, icon = T("Remove from collection"), riMdGrade
					}
					if actionIconButton(c, p, "collect", icon, 18, label, tipRight).Clicked() {
						a.toggleCollection()
					}
				})
				continue
			}
			a.phoneticLine(c, p, key, line, lineLang, fs, hl)
		}
	})
}

// phoneticLine is PhoneticText: a line whose transcriptions and examples
// have speakers, its English words explained on hover.
// hl is the word being read, in the line's bytes; none when it is empty.
func (a *App) phoneticLine(c *ui.Context, p palette, key, line, l string, fs float32, hl [2]int) {
	segs := parsePhoneticSegments(line, a.tr.input)
	s := a.Settings.Get()
	enabled := !a.tr.running
	base := ui.Span{}
	speaker := func(k, speech string, obj ui.Span) {
		sp := titleTip(c, ui.RichText(c.Key(k), obj).Cursor(ui.CursorPointer).Role(ui.RoleButton), "播放 "+speech).Label("播放 " + speech)
		if sp.Clicked() {
			a.speak("seg-"+k, speech, l, s)
		}
	}
	// The speakers are the line's objects, each 3 after its text: a
	// transcription's ends with it, an example's has 4 more after it.
	ui.RichText(c.Key(key)).FontSize(fs).LineHeight(24 / fs).Wrap().
		DrawObjects(func(pt *ui.Painter, at int, r ui.Rect) {
			pt.Icon(riRxSpeakerLoud, ui.Rect{X: r.X + 3, Y: r.Y + (r.H-12)/2, W: 12, H: 12}, p.secondary)
		}).Children(func() {
		reading := base
		reading.Background, reading.Radius = readingBackground(p), 3
		// text is the segment at off of the line, its read word marked.
		text := func(k, text string, off int) {
			for j, part := range splitMarked(text, off, hl) {
				b := base
				if part.marked {
					b = reading
				}
				a.hoverText(c, p, k+"-m"+strconv.Itoa(j), part.text, b, enabled)
			}
		}
		off := 0
		for i, sg := range segs {
			k := key + "-" + strconv.Itoa(i)
			switch sg.kind {
			case "phonetic":
				for j, part := range splitMarked(sg.text, off, hl) {
					ph := base
					if part.marked {
						ph = reading
					}
					ph.Text = part.text
					ui.RichText(c.Key(k+"-ph"+strconv.Itoa(j)), ph)
				}
				speaker(k+"-sp", sg.speech, ui.Span{Text: "\uFFFC", ObjectWidth: 15, ObjectHeight: 10, ObjectDescent: 2})
			case "example":
				text(k, sg.text, off)
				speaker(k+"-sp", sg.speech, ui.Span{Text: "\uFFFC", ObjectWidth: 19, ObjectHeight: 11, ObjectDescent: 1})
			default:
				text(k, sg.text, off)
			}
			off += len(sg.text)
		}
	})
}

// A markedPart is a piece of a segment, the word being read or not.
type markedPart struct {
	text   string
	marked bool
}

// splitMarked is renderHighlightedRange: text, at off of its line, split
// around the bytes hl of the line.
func splitMarked(text string, off int, hl [2]int) []markedPart {
	start, end := max(0, hl[0]-off), min(len(text), hl[1]-off)
	if start >= end {
		return []markedPart{{text: text}}
	}
	var out []markedPart
	if start > 0 {
		out = append(out, markedPart{text: text[:start]})
	}
	out = append(out, markedPart{text: text[start:end], marked: true})
	if end < len(text) {
		out = append(out, markedPart{text: text[end:]})
	}
	return out
}

// A spokenWord is the bytes of the word a speaker reads, in the reading
// gen of the speech.
type spokenWord struct{ start, end, gen int }

// spokenRange is w's bytes while the speaker of key reads the speech that
// named it: it clears as the reading ends or stops.
func (a *App) spokenRange(key string, w spokenWord) ([2]int, bool) {
	if a.sp.speaking != key || w.gen != a.sp.gen || w.end <= w.start {
		return [2]int{}, false
	}
	return [2]int{w.start, w.end}, true
}

// readingBackground is the Tauri reading mark's blue.
func readingBackground(p palette) ui.Color {
	if p.dark {
		return ui.RGBA(76, 132, 255, .3)
	}
	return ui.RGBA(39, 110, 241, .14)
}

// outputButtons are the row under the answer: retry, speak, auto
// collect, insert and copy.
func (a *App) outputButtons(c *ui.Context, p palette, s settings.Settings) {
	ui.Row(c.Key("output-buttons")).Margin(4, 0, 0, 0).Padding(0, 2, 0, 0).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Spacer(c)
		if !a.tr.running {
			if actionIconButton(c, p, "out-retry", riRxReload, 18, T("Retry")).Clicked() {
				a.Retry()
			}
		}
		a.speakerButtonWords(c, p, "output", a.tr.output, a.outputLang(s), 18, func(start, end int) {
			a.tr.speakOut = spokenWord{start, end, a.sp.gen}
		})
		if a.tr.wordMode {
			icon := riLuStarOff
			if s.AutoCollect {
				icon = riLuStar
			}
			if actionIconButton(c, p, "auto-collect", icon, 18, T("Auto collect")).Clicked() {
				_ = a.Settings.Update(func(st *settings.Settings) { st.AutoCollect = !st.AutoCollect })
			}
		}
		keys := "⇧⌘↩"
		if mygoGOOS != "darwin" {
			keys = "Ctrl+Shift+Enter"
		}
		if actionIconButton(c, p, "insert", riRxEnter, 18, T("Insert into previous input")+" ("+keys+")").Clicked() {
			a.insertIntoPrevious()
		}
		a.copyButton(c, p, "out-copy", a.tr.output)
	})
}

// footerHeight is the footer's height, which the content's box leaves
// it at the bottom of the window.
const footerHeight = 42

func (a *App) footer(c *ui.Context, p palette, s settings.Settings) {
	// Half the page's color over the page, none with the window's blur,
	// with a 20px backdrop blur. Base Web's shadow700 shows while the
	// document goes on under the bar, which it never does: the translator
	// and the settings in its place each scroll only a box of their own.
	bg := ui.RGBA(p.bg.R, p.bg.G, p.bg.B, .5)
	if blurOn(s) {
		bg = ui.Color{}
	}
	bar := plainText(ui.Row(c.Key("footer"))).Height(footerHeight).Padding(0, 14).Gap(10).AlignItems(ui.Center).Material(frosted{20, bg}).
		BorderWidth(1, 0, 0, 0).BorderColor(p.line)
	bar.Children(func() {
		if a.tr.settings {
			if goBackButton(c, p).Clicked() {
				a.toggleSettings()
			}
			return
		}
		if footerButton(c, p, riIoSettingsOutline, T("Go to Settings"), tipRight).Clicked() {
			a.toggleSettings()
		}
		if a.tr.nav.canBack() || a.tr.nav.canForward() {
			ui.Row(c.Key("nav")).Gap(2).AlignItems(ui.Center).Children(func() {
				if a.tr.nav.canBack() {
					if actionIconButton(c, p, "back", riIoChevronBackOutline, 18, T("Back"), tipTop).Clicked() {
						a.navigate(-1)
					}
				} else {
					disabledIconButton(c, p, "back", riIoChevronBackOutline, 18, T("Back"))
				}
				if a.tr.nav.canForward() {
					if actionIconButton(c, p, "forward", riIoChevronForwardOutline, 18, T("Forward"), tipTop).Clicked() {
						a.navigate(1)
					}
				} else {
					disabledIconButton(c, p, "forward", riIoChevronForwardOutline, 18, T("Forward"))
				}
			})
		}
		provider, model := a.poweredBy(s)
		ui.Row(c).Gap(4).AlignItems(ui.Center).TextColor(p.tertiary).Shrink(1).Children(func() {
			ui.Text(c, "Powered by").FontSize(12).SingleLine()
			ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
				providerIcon(c, p, provider)
				ui.Text(c, provider).FontSize(12).SingleLine()
			})
			tail := model
			if provider == engine.Claude && a.thinking(s) {
				tail += " · Thinking Mode"
			}
			if tail != "" {
				ui.Text(c, tail).FontSize(12).SingleLine().Shrink(1).Ellipsis("…")
			}
		})
		ui.Spacer(c)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if u := a.upd.update; u != nil {
				a.updatePill(c, p, u.Version)
			}
			if footerButton(c, p, riMdHistory, T("History"), tipTop).Clicked() {
				a.OpenHistory()
			}
		})
	})
}

// thinking reports whether Claude thinks for the current action, as the
// action or the settings say.
func (a *App) thinking(s settings.Settings) bool {
	if t := a.currentAction().Thinking; t != nil {
		return *t
	}
	return s.ClaudeThinking
}

// updatePill is the footer's Update, when a new version is out: it opens
// the updater.
func (a *App) updatePill(c *ui.Context, p palette, version string) {
	bg, hover, fg := ui.RGBA(39, 110, 241, .09), ui.RGBA(39, 110, 241, .14), ui.RGB(39, 110, 241)
	if p.dark {
		bg, hover, fg = ui.RGBA(76, 132, 255, .16), ui.RGBA(76, 132, 255, .24), ui.RGB(160, 191, 248)
	}
	b := ui.Row(c.Key("update")).Height(24).Padding(0, 11).Gap(5).Radius(999).AlignItems(ui.Center).
		Background(bg).TextColor(fg).Cursor(ui.CursorPointer).Role(ui.RoleButton).
		Label(T("Update") + " v" + version).
		Transition(ui.ElementTransition{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(.25, .1, .25, 1)})
	bwTip(c, p, b, T("A new version is available!")+" v"+version, tipTop)
	if b.Hovered() {
		b.Background(hover)
	}
	b.Children(func() {
		ui.Icon(c, riMdBrowserUpdated).Size(12, 12)
		ui.Text(c, T("Update")).FontSize(11).FontWeight(500).SingleLine()
		ui.Text(c, "v"+version).FontSize(11).FontWeight(400).Opacity(.65).FontFeatures("tnum").SingleLine()
	})
	if b.Clicked() {
		a.OpenUpdater()
	}
}

// toastViewport is the Tauri Toaster: react-hot-toast's toasts at the top
// of the window, on a frosted card with their emoji.
// The toasts queued for the window show and leave the queue.
func toastViewport(c *ui.Context, queue *[]ui.Toast) {
	for _, t := range *queue {
		c.AddToast(t)
	}
	*queue = nil
	ease := ui.CubicBezier(.23, 1, .32, 1)
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Padding(16).Justify(ui.Start).AlignItems(ui.Center).Gap(8)
		for _, t := range toasts {
			toast := ui.ToastBase(c, t)
			text := ui.RGB(26, 26, 26)
			plainText(toast.Root.Row()).MaxWidth(360).Padding(12, 16).Radius(14).AlignItems(ui.Center).
				Material(frosted{16, ui.RGBA(255, 255, 255, .92)}).TextColor(text).
				Shadow(0, 4, 24, 0, ui.RGBA(0, 0, 0, .1)).Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, .04)).
				Shadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, .03)).
				Transition(ui.ElementTransition{Duration: 220 * time.Millisecond, Ease: ease,
					ExitDuration: 160 * time.Millisecond, ExitEase: ease,
					Enter: &ui.Motion{Y: -8, Scale: .95}, Exit: &ui.Motion{Y: -8, Scale: .95}, Position: true})
			toast.Root.Children(func() {
				if icon, _ := t.Data.(string); icon != "" {
					ui.Text(c, icon).FontSize(16).LineHeight(1).MinWidth(20).SingleLine()
				}
				ui.Text(c, t.Title).Margin(4, 10).FontSize(13).LineHeight(1.4).LetterSpacing(-.13).TextColor(text).Wrap()
			})
		}
	})
}

// footerButton is Base Web's mini tertiary button holding an 18px icon:
// 6 above and below it, 8 beside it.
func footerButton(c *ui.Context, p palette, icon *ui.SVG, label string, side tipSide) ui.Element {
	b := ui.Row(c.Key(label)).Size(34, 30).Center().Radius(8).Cursor(ui.CursorPointer).
		Focusable().Role(ui.RoleButton).Label(label)
	bwRing(b)
	bwTip(c, p, b, label, side)
	footerHover(b, p)
	b.Children(func() { ui.Icon(c, icon).Size(18, 18) })
	return b
}

// footerHover is footerIconButtonStyle, the footer's buttons in the
// dimmer tone of the other icon buttons (#1992): contentSecondary, and
// contentPrimary on a faint fill under the pointer. The fill fades in
// Base Web's 200ms, linear; the color changes at once, as Base Web's
// transition is of the background only.
func footerHover(b ui.Element, p palette) {
	fg, bg := p.secondary, ui.RGBA(0, 0, 0, 0)
	if b.Hovered() {
		fg, bg = p.text, ui.RGBA(0, 0, 0, .05)
		if p.dark {
			bg = ui.RGBA(255, 255, 255, .08)
		}
	}
	ease := ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.Linear}
	b.TextColor(fg).Background(b.AnimateColor("bg", bg, ease))
}

// goBackButton is the footer's button while the settings show in place of
// the translator: the mini tertiary button with TiArrowBack and Go back.
func goBackButton(c *ui.Context, p palette) ui.Element {
	b := ui.Row(c.Key("go-back")).Height(27).Padding(0, 8).Gap(6).AlignItems(ui.Center).Radius(8).
		Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(T("Go back")).LetterSpacing(0)
	if uiFont != "" { // a Base Web button's, in the footer's page font
		b.Font(uiFont)
	}
	bwTip(c, p, b, T("Go to Translator"), tipRight)
	footerHover(b, p)
	b.Children(func() {
		ui.Icon(c, riTiArrowBack).Size(15, 15)
		ui.Text(c, T("Go back")).FontSize(11).SingleLine()
	})
	return b
}

// poweredBy names the provider and model the current action uses.
func (a *App) poweredBy(s settings.Settings) (string, string) {
	act := a.currentAction()
	provider := s.Provider
	if act.Provider != "" {
		provider = act.Provider
	}
	if provider == "" {
		provider = engine.OpenAI
	}
	model := act.APIModel
	if model == "" {
		if e, err := engine.New(provider, s, nil); err == nil {
			model = e.Model()
		}
	}
	return provider, model
}

// pinButton is the title bar's pin at the window's top right.
func (a *App) pinButton(c *ui.Context, p palette) {
	// The window asks for the plain pin while its settings show.
	if titlebarPin(c, p, a.Pinned(), a.tr.settings) {
		a.SetPinned(!a.Pinned())
	}
}

func actionLabel(act store.Action) string {
	if act.Builtin() {
		return T(act.Name)
	}
	return act.Name
}

// retranslate runs again after the action or a language changed, when
// there is something translated to replace.
func (a *App) retranslate() {
	if a.tr.done || a.tr.running {
		a.Translate()
	}
}

// swap exchanges the languages, and the text with its translation.
func (a *App) swap() {
	src := a.tr.source
	if src == "" {
		src = a.tr.detected
	}
	tgt := a.tr.target
	if tgt == "" {
		tgt = lang.PickAutoTarget(src, a.Settings.Get().DefaultTargetLanguage, a.Settings.Get().WritingTargetLanguage)
	}
	a.tr.source, a.tr.target = tgt, src
	if a.tr.output != "" && !a.tr.running {
		a.tr.input = a.tr.output
		a.Translate()
	}
}

// outputLang is the language the translation is in.
func (a *App) outputLang(s settings.Settings) string {
	if a.tr.target != "" {
		return a.tr.target
	}
	if s.DefaultTargetLanguage != "" {
		return s.DefaultTargetLanguage
	}
	return "en"
}

// inputLang is the language of the input, as chosen or detected.
func (a *App) inputLang() string {
	if a.tr.source != "" {
		return a.tr.source
	}
	return a.tr.detected
}
