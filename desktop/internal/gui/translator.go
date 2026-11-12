package gui

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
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
		a.OpenSettings()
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
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case a.tr.vocab.kind != "":
			a.tr.vocab.close()
		case a.tr.card.key != "":
			a.tr.card.hide()
		case a.tr.running:
			a.Stop()
		case a.translator != nil:
			a.HideTranslator()
		}
	}
	w, h := c.Size()
	bg, footerPad := p.bg, float32(0)
	if blurOn(s) {
		bg = ui.Color{}
	}
	a.tr.card.beginFrame()
	ui.Column(c).Fill().Background(bg).TextColor(p.text).FontSize(float32(s.UIFontSize)).Children(func() {
		a.header(c, p, w)
		ui.Scroll(c.Key("body")).Grow(1).Padding(0, 0, footerPad, 0).Children(func() {
			ui.Column(c).Children(func() {
				ui.Column(c.Key("notices")).Padding(0, 18).Children(func() {
					a.ipNotice(c, p, s)
					if a.tr.img.dragOver {
						dropArea(c, p)
					}
					a.ocrStatus(c, p)
				})
				a.editor(c, p, s)
				if a.tr.running || a.tr.done || a.tr.err != "" {
					a.answer(c, p, s, w)
				}
			})
		})
		a.footer(c, p, s)
	})
	a.pinButton(c, p)
	a.wordCard(c, p, !a.tr.running)
	a.vocabModal(c, p, w, h)
	a.toastViewport(c)
	a.ttsNotifier(c, p)
}

func (a *App) header(c *ui.Context, p palette, w float32) {
	acts := a.Store.Actions()
	cur := a.currentAction()
	// As many actions as the header has room for, the rest in the menu.
	n := int((w-32-131-284-10-105)/37) + 1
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
	ui.Row(c).Padding(30, 16, 10, 16).AlignItems(ui.Center).Background(p.header).
		BorderWidth(0, 0, 1, 0).BorderColor(p.line).DragWindow().Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Image(c, logo).Size(16, 16)
			ui.Text(c, "NextAI Translator").FontSize(12).FontWeight(600).LetterSpacing(.12).TextColor(p.body).SingleLine()
		})
		ui.Spacer(c)
		ui.Row(c).Padding(5, 10).Gap(10).AlignItems(ui.Center).Children(func() {
			auto := T("Auto")
			if a.tr.source == "" && a.tr.detected != "" {
				auto = lang.Get(a.tr.detected).Name
			}
			codes, names := langOptions(lang.Sources(), auto)
			if langSelect(c.Key("source"), p, &a.tr.source, codes, names) {
				a.retranslate()
			}
			swap := ghostButton(c, p, riTbArrowsExchange, T("Swap"), 24, 14, 8).TextColor(p.tertiary)
			if swap.Clicked() {
				a.swap()
			}
			// As Tauri's select does, Auto shows the language the last run
			// translated into.
			auto = T("Auto")
			if a.tr.target == "" && a.tr.resolved != "" {
				auto = lang.Get(a.tr.resolved).Name
			}
			codes, names = langOptions(lang.Targets(), auto)
			if langSelect(c.Key("target"), p, &a.tr.target, codes, names) {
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
		more := ghostButton(c, p, riGrMoreVertical, T("More"), 24, 14, 8).Margin(0, 0, 0, 5)
		if a.tr.menuOpen {
			more.Background(p.hover)
		}
		if more.Clicked() {
			a.tr.menuOpen = !a.tr.menuOpen
		}
		ui.PopoverBase(c, more, &a.tr.menuOpen, func(panel ui.Element) {
			panel.AttachTo(more, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(14, 0, 0, 0).
				Background(p.menu).Radius(12).Padding(8, 0).MinWidth(150).
				Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16)).Children(func() {
				item := func(icon *ui.SVG, label string, weight int) bool {
					it := ui.Row(c.Key(label)).Padding(10, 16).Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer).TextColor(p.secondary)
					if it.Hovered() {
						it.Background(p.menuHover)
					}
					it.Children(func() {
						ui.Icon(c, icon).Size(13, 13)
						ui.Text(c, label).FontSize(14).FontWeight(weight).SingleLine()
					})
					return it.Clicked()
				}
				for _, act := range hidden {
					if item(actionIcon(act.Icon), actionLabel(act), 400) {
						a.tr.menuOpen = false
						a.tr.actionID = act.ID
						a.retranslate()
					}
				}
				if len(hidden) > 0 {
					ui.Box(c).Height(1).Margin(4, 12).Background(p.line)
				}
				if item(riGiPlatform, T("Action Manager"), 500) {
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
	b := ui.Row(c).Height(27).Padding(6, 8).Gap(4).Radius(4).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(label)
	switch {
	case active:
		b.Background(p.primaryBg).TextColor(p.primaryFg)
		if b.Hovered() {
			b.Background(p.primaryBg.Mix(p.primaryFg, .2))
		}
	default:
		b.Background(p.secondaryBtn).TextColor(p.text).Tooltip(label)
		if b.Hovered() {
			b.Background(p.secondaryBtn.Mix(p.text, .05))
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

// langSelect is the Tauri app's language select: 110 wide, its value and
// a caret on a gray field, opening a list of the languages.
func langSelect(c *ui.Context, p palette, value *string, codes, names []string) bool {
	name := names[0]
	for i, code := range codes {
		if code == *value {
			name = names[i]
		}
	}
	sel := ui.SelectBase(c, value)
	t := sel.Trigger.Row().Size(110, 32).Padding(0, 12).Gap(4).Radius(4).AlignItems(ui.Center).
		Background(p.control).Border(2, p.control).Cursor(ui.CursorPointer)
	if t.Focused() {
		t.BorderColor(p.focus)
	}
	t.Children(func() {
		ui.Text(c, name).FontSize(12).SingleLine().Grow(1)
		ui.Icon(c, iconCaret).Size(16, 16)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Margin(1, 0, 0, 0).Background(p.menu).Radius(8).Clip().
			Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .16))
		ui.Scroll(c.Key("options")).MaxHeight(295).Width(110).Children(func() {
			ui.Column(c).Children(func() {
				for i, code := range codes {
					it := sel.Item(code).Padding(8, 16)
					col, weight := p.secondary, 400
					if code == *value {
						col, weight = p.text, 600
					}
					if it.Highlighted() || code == *value {
						it.Background(p.menuHover)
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

// editorHeight is the height of the input of rows lines of 20 DIPs, in its
// padding and border.
func editorHeight(rows int) float32 { return float32(rows)*20 + 8 + 4 }

// estimateTokens approximates the token count the Tauri editor shows, which
// js-tiktoken counts with cl100k: a token for each four letters or digits
// of a word, each punctuation mark and each CJK character, and one for
// each two bytes of other scripts.
func estimateTokens(text string) int {
	n, run := 0, 0
	flush := func() {
		n += (run + 3) / 4
		run = 0
	}
	for _, r := range text {
		switch {
		case r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			run++
			continue
		case r == ' ' && run == 0:
			// A space starts the word after it, as in cl100k.
			continue
		}
		flush()
		switch {
		case unicode.IsSpace(r):
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			n++
		case r < 0x80:
			n++
		default:
			n += (utf8.RuneLen(r) + 1) / 2
		}
	}
	flush()
	return n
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
// 6 on a rounded hover, gray until hovered.
func actionIconButton(c *ui.Context, p palette, key string, icon *ui.SVG, size float32, label string) ui.Element {
	hover := ui.RGBA(0, 0, 0, .05)
	if p.dark {
		hover = ui.RGBA(255, 255, 255, .08)
	}
	b := ui.Row(c.Key(key)).Padding(6).Radius(8).Center().Cursor(ui.CursorPointer).Shrink(0).
		Role(ui.RoleButton).Label(label).TextColor(p.secondary)
	if label != "" {
		b.Tooltip(label)
	}
	if b.Hovered() {
		b.Background(hover).TextColor(p.text)
	}
	if icon != nil {
		// A button without an icon takes its content from the caller.
		b.Children(func() { ui.Icon(c, icon).Size(size, size) })
	}
	return b
}

// disabledIconButton is actionButtonDisabled: the icon faded, taking no
// click.
func disabledIconButton(c *ui.Context, p palette, key string, icon *ui.SVG, size float32, label string) {
	ui.Row(c.Key(key)).Padding(6).Radius(8).Center().Opacity(.4).TextColor(p.faint).
		Role(ui.RoleButton).Label(label).Tooltip(label).Disabled(true).Children(func() {
		ui.Icon(c, icon).Size(size, size)
	})
}

func (a *App) editor(c *ui.Context, p palette, s settings.Settings) {
	act := a.currentAction()
	isTranslate := act.Mode == store.ModeTranslate
	ui.Column(c.Key("editor")).Padding(13, 18, 14, 18).Children(func() {
		drag := ui.Column(c.Key("drop-zone")).Children(func() {
			ta := ui.TextAreaBase(c.Key("input"), &a.tr.input).AutoFocus().Label(T("Please enter the text you want to translate here.")).
				Height(editorHeight(editorRows)).Padding(4, 8).Radius(8).Border(2, p.control).TextColor(p.body).
				FontSize(float32(s.FontSize)).LineHeight(20.0 / float32(s.FontSize)).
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
				})
			if act.Mode == store.ModeExplainCode {
				ta.Font("monospace")
			}
			if lang.Get(a.inputLang()).RTL {
				ta.Direction(ui.RightToLeft)
			}
			if a.tr.focusEditor {
				a.tr.focusEditor = false
				ta.Focus()
			}
			if blurOn(s) {
				ta.Border(1, p.control)
			}
			// The words of the Big Bang, or the word the run explains, in the
			// pink of the Tauri highlight, which a text input can only color.
			words := a.tr.highlight
			if a.tr.selectedWord != "" {
				words = []string{a.tr.selectedWord}
			}
			if rs := highlightRanges(a.tr.input, words); len(rs) > 0 {
				col := ui.RGB(181, 40, 70)
				if p.dark {
					col = ui.RGB(240, 140, 160)
				}
				var tr []ui.TextRange
				for _, r := range rs {
					tr = append(tr, ui.TextRange{Start: r[0], End: r[1], Color: col, Weight: 600})
				}
				ta.TextRanges(tr...)
			}
			// The word being read, in the blue of the Tauri reading mark,
			// over the other highlights.
			if r, ok := a.spokenRange("input", a.tr.speakIn); ok && r[1] <= len(a.tr.input) {
				ta.TextRanges(ui.TextRange{Start: utf8.RuneCountInString(a.tr.input[:r[0]]),
					End: utf8.RuneCountInString(a.tr.input[:r[1]]), Color: readingColor(p)})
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
				ta.Background(p.input).BorderColor(p.focus)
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
			a.submitRow(c, p, s)
		})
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
	a.Translate()
}

// showSubmit is the Tauri showSubmitButton: once a run was made, while
// the input says something else.
func (a *App) showSubmit() bool {
	return a.tr.lastSubmitted != "" && a.tr.input != "" && a.tr.input != a.tr.lastSubmitted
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
		ui.Text(c, " "+strconv.Itoa(estimateTokens(a.tr.input))+" ").FontSize(12).Font("monospace").
			TextColor(p.tertiary).Opacity(.7).SingleLine()
		ui.Spacer(c)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Press <Enter> to submit, <Shift+Enter> for a new line.").FontSize(11).
				TextColor(p.tertiary).Opacity(.7).SingleLine().Shrink(1).Ellipsis("…")
			b := ui.Row(c.Key("submit")).Height(28).Padding(4, 8).Gap(6).Radius(4).AlignItems(ui.Center).
				Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(T("Submit")).Shrink(0)
			if b.Hovered() {
				b.Background(p.primaryBg.Mix(p.primaryFg, .2))
			}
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
// word book on the left; stop or retry, speak, copy and clear on the right.
func (a *App) editorButtons(c *ui.Context, p palette, s settings.Settings) {
	ui.Row(c.Key("editor-buttons")).Margin(4, 0, 0, 0).Gap(4).AlignItems(ui.Center).Children(func() {
		if actionIconButton(c, p, "upload", riBsTextareaT, 15, T("Upload an image for OCR translation")).Clicked() {
			a.uploadImage()
		}
		total := strconv.Itoa(a.Store.CountWords())
		if actionIconButton(c, p, "wordbook", riAiOutlineFileSync, 15, T("words are collected", total)).Clicked() {
			a.tr.showWordbook = !a.tr.showWordbook
		}
		if a.tr.showWordbook {
			if actionIconButton(c, p, "review", riMdGrade, 15, T("Collection Review")).Clicked() {
				a.openVocab("vocabulary")
			}
			if actionIconButton(c, p, "csv", riTbCsv, 15, T("Export your collection as a csv file")).Clicked() {
				a.exportVocabulary()
			}
			bb := actionIconButton(c, p, "big-bang", nil, 15, "Big Bang")
			bb.Children(func() { ui.Image(c, riFcIdea).Size(15, 15) })
			if bb.Clicked() {
				a.openVocab("article")
			}
		}
		ui.Spacer(c)
		if a.tr.input == "" {
			return
		}
		if a.tr.running {
			if actionIconButton(c, p, "stop", riRxStop, 15, T("Stop")).Clicked() {
				a.Stop()
			}
		} else if a.tr.output != "" {
			if actionIconButton(c, p, "retry", riRxReload, 15, T("Retry")).Clicked() {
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
		a.speakerButtonWords(c, p, "input", spoken, a.inputLang(), 15, func(start, end int) {
			if offset >= 0 {
				a.tr.speakIn = spokenWord{offset + start, offset + end, a.sp.gen}
			}
		})
		a.copyButton(c, p, "copy-input", a.tr.input)
		if actionIconButton(c, p, "clear", riRxEraser, 15, T("Clear input")).Clicked() {
			a.SetInput("", false)
			a.tr.lastSubmitted, a.tr.ran = "", navEntry{}
			a.tr.focusEditor = true
		}
	})
}

// copyButton is the Tauri CopyButton: it copies text and says so in a
// toast.
func (a *App) copyButton(c *ui.Context, p palette, key, text string) {
	if actionIconButton(c, p, key, riRxCopy, 15, T("Copy to clipboard")).Clicked() {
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

func (a *App) answer(c *ui.Context, p palette, s settings.Settings, w float32) {
	line, errBorder := ui.RGBA(220, 38, 38, .08), p.line
	if p.dark {
		line = ui.RGBA(220, 38, 38, .15)
	}
	_ = errBorder
	dir := ui.LeftToRight
	if lang.Get(a.outputLang(s)).RTL {
		dir = ui.RightToLeft
	}
	ui.Column(c.Key("answer")).Padding(16, 18, 18, 18).BorderWidth(1, 0, 0, 0).BorderColor(line).Direction(dir).Children(func() {
		word, emoji := a.status()
		pillBg, pillFg := p.pill, p.secondary
		if a.tr.err != "" {
			pillBg, pillFg = ui.RGB(254, 242, 242), ui.RGB(220, 38, 38)
			if p.dark {
				pillBg, pillFg = ui.RGBA(220, 38, 38, .15), ui.RGB(252, 165, 165)
			}
		}
		ui.Row(c).Absolute().Top(-12).Left(0).Width(w).Justify(ui.Center).Children(func() {
			ui.Row(c).Padding(4, 16).Gap(6).Radius(12).Background(pillBg).AlignItems(ui.Center).Children(func() {
				ui.Text(c, word).FontSize(10).FontWeight(500).LetterSpacing(.3).LineHeight(1.6).TextColor(pillFg).SingleLine()
				ui.Text(c, emoji).FontSize(12).LineHeight(1).SingleLine()
			})
		})
		if a.tr.err != "" {
			a.errorBox(c, p, s)
			return
		}
		if a.tr.output != "" {
			a.output(c, p, s)
			a.outputButtons(c, p, s)
		}
		a.notLoginNote(c, p, s)
	})
}

// errorBox is the Tauri errorMessage, with the ChatGPT FAQ under it.
func (a *App) errorBox(c *ui.Context, p palette, s settings.Settings) {
	fg, bg, border := ui.RGB(220, 38, 38), ui.RGBA(220, 38, 38, .05), ui.RGBA(220, 38, 38, .08)
	if p.dark {
		fg, bg, border = ui.RGB(252, 165, 165), ui.RGBA(220, 38, 38, .1), ui.RGBA(220, 38, 38, .15)
	}
	ui.Row(c.Key("error")).Margin(7.5, 0).Padding(10, 14).Gap(8).Radius(10).Background(bg).Border(1, border).
		AlignItems(ui.Center).Role(ui.RoleAlert).Children(func() {
		ui.Text(c, a.tr.err).FontSize(13).TextColor(fg).Selectable().Wrap().Grow(1)
		if actionIconButton(c, p, "err-retry", riRxReload, 15, T("Retry")).TextColor(fg).Clicked() {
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

// caretSpan is the caret after a line being written: an object the line
// draws as a bar.
var caretSpan = ui.Span{Text: "￼", ObjectWidth: 7, ObjectHeight: 14, ObjectDescent: 3}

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
					spans = append(spans, caretSpan)
				}
				on := c.Preferences().ReduceMotion || c.Now().UnixMilli()/300%2 == 0
				if last {
					c.After(300 * time.Millisecond)
				}
				ui.RichText(c.Key(key), spans...).FontSize(fs).LineHeight(24 / fs).Wrap().
					DrawObjects(func(pt *ui.Painter, at int, r ui.Rect) {
						if on {
							pt.Fill(ui.Rect{X: r.X + 4, Y: r.Y, W: fs * .2, H: r.H}, ui.RGB(136, 136, 136), 0)
						}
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
					if actionIconButton(c, p, "collect", icon, 15, label).Clicked() {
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
		sp := ui.RichText(c.Key(k), obj).Cursor(ui.CursorPointer).Role(ui.RoleButton).Tooltip("播放 " + speech).Label("播放 " + speech)
		if sp.Clicked() {
			a.speak("seg-"+k, speech, l, s)
		}
	}
	// The speakers are the line's objects, each drawn at its right end.
	ui.RichText(c.Key(key)).FontSize(fs).LineHeight(24 / fs).Wrap().
		DrawObjects(func(pt *ui.Painter, at int, r ui.Rect) {
			pt.Icon(riRxSpeakerLoud, ui.Rect{X: r.X + r.W - 12, Y: r.Y + (r.H-12)/2, W: 12, H: 12}, p.secondary)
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
				ui.RichText(c.Key(k+"-sep"), ui.Span{Text: " "})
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

// readingColor is the reading mark in a text input, which colors text
// alone: the mark's blue, solid.
func readingColor(p palette) ui.Color {
	if p.dark {
		return ui.RGB(140, 175, 255)
	}
	return ui.RGB(39, 110, 241)
}

// outputButtons are the row under the answer: retry, speak, auto
// collect, insert and copy.
func (a *App) outputButtons(c *ui.Context, p palette, s settings.Settings) {
	ui.Row(c.Key("output-buttons")).Margin(4, 0, 0, 0).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Spacer(c)
		if !a.tr.running {
			if actionIconButton(c, p, "out-retry", riRxReload, 15, T("Retry")).Clicked() {
				a.Retry()
			}
		}
		a.speakerButtonWords(c, p, "output", a.tr.output, a.outputLang(s), 15, func(start, end int) {
			a.tr.speakOut = spokenWord{start, end, a.sp.gen}
		})
		if a.tr.wordMode {
			icon := riLuStarOff
			if s.AutoCollect {
				icon = riLuStar
			}
			if actionIconButton(c, p, "auto-collect", icon, 15, T("Auto collect")).Clicked() {
				_ = a.Settings.Update(func(st *settings.Settings) { st.AutoCollect = !st.AutoCollect })
			}
		}
		keys := "⇧⌘↩"
		if mygoGOOS != "darwin" {
			keys = "Ctrl+Shift+Enter"
		}
		if actionIconButton(c, p, "insert", riRxEnter, 15, T("Insert into previous input")+" ("+keys+")").Clicked() {
			a.insertIntoPrevious()
		}
		a.copyButton(c, p, "out-copy", a.tr.output)
	})
}

func (a *App) footer(c *ui.Context, p palette, s settings.Settings) {
	bg := p.bg.Alpha(.5)
	if blurOn(s) {
		bg = ui.Color{}
	}
	ui.Row(c.Key("footer")).Height(42).Padding(0, 14).Gap(10).AlignItems(ui.Center).Background(bg).
		BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
		if footerButton(c, p, riIoSettingsOutline, T("Settings")).Clicked() {
			a.OpenSettings()
		}
		if a.tr.nav.canBack() || a.tr.nav.canForward() {
			ui.Row(c.Key("nav")).Gap(2).AlignItems(ui.Center).Children(func() {
				if a.tr.nav.canBack() {
					if actionIconButton(c, p, "back", riIoChevronBackOutline, 15, T("Back")).Clicked() {
						a.navigate(-1)
					}
				} else {
					disabledIconButton(c, p, "back", riIoChevronBackOutline, 15, T("Back"))
				}
				if a.tr.nav.canForward() {
					if actionIconButton(c, p, "forward", riIoChevronForwardOutline, 15, T("Forward")).Clicked() {
						a.navigate(1)
					}
				} else {
					disabledIconButton(c, p, "forward", riIoChevronForwardOutline, 15, T("Forward"))
				}
			})
		}
		provider, model := a.poweredBy(s)
		ui.Row(c).Gap(4).AlignItems(ui.Center).TextColor(p.faint).Shrink(1).Children(func() {
			ui.Text(c, "Powered by").FontSize(8).SingleLine()
			ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
				providerIcon(c, p, provider)
				ui.Text(c, provider).FontSize(8).SingleLine()
			})
			tail := model
			if provider == engine.Claude && a.thinking(s) {
				tail += " · Thinking Mode"
			}
			if tail != "" {
				ui.Text(c, tail).FontSize(8).SingleLine().Shrink(1).Ellipsis("…")
			}
		})
		ui.Spacer(c)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if u := a.upd.update; u != nil {
				a.updatePill(c, p, u.Version)
			}
			if footerButton(c, p, riMdHistory, T("History")).Clicked() {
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
		Label(T("Update") + " v" + version).Tooltip(T("A new version is available!") + " v" + version).
		Transition(ui.ElementTransition{Duration: 150 * time.Millisecond, Ease: ui.CubicBezier(.25, .1, .25, 1)})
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
func (a *App) toastViewport(c *ui.Context) {
	for _, t := range a.tr.toasts {
		c.AddToast(t)
	}
	a.tr.toasts = nil
	ease := ui.CubicBezier(.23, 1, .32, 1)
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Padding(16).Justify(ui.Start).AlignItems(ui.Center).Gap(8)
		for _, t := range toasts {
			toast := ui.ToastBase(c, t)
			text := ui.RGB(26, 26, 26)
			toast.Root.Row().MaxWidth(360).Padding(12, 16).Radius(14).AlignItems(ui.Center).
				Background(ui.RGBA(255, 255, 255, .92)).TextColor(text).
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

// footerButton is Base Web's mini tertiary button holding an icon.
func footerButton(c *ui.Context, p palette, icon *ui.SVG, label string) ui.Element {
	b := ui.Row(c.Key(label)).Size(31, 27).Center().Radius(8).Cursor(ui.CursorPointer).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() { ui.Icon(c, icon).Size(15, 15) })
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
	label, icon := T("Pin"), iconUnpinned
	if a.Pinned() {
		label, icon = T("Unpin"), iconPinned
	}
	b := ui.Row(c.Key("pin")).Absolute().Top(0).Right(c.TitleBar().Right).Size(30, 30).Center().Radius(8).
		Cursor(ui.CursorPointer).Label(label).Tooltip(label).TextColor(p.text)
	if !a.Pinned() && !b.Hovered() {
		b.Opacity(.5)
	}
	b.Children(func() { ui.Icon(c, icon).Size(14, 14) })
	if b.Clicked() {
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
