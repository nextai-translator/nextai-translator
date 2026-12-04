// Package gui is the desktop app's interface, drawn with MyGo's native UI:
// the translator, its settings, the action manager and the history.
package gui

import (
	"context"
	"image"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/analytics"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/i18n"
	"github.com/nextai-translator/nextai-translator/desktop/internal/lang"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
	"github.com/nextai-translator/nextai-translator/desktop/internal/translate"
	"github.com/nextai-translator/nextai-translator/desktop/internal/webdav"
)

// App holds the state of every window. Its fields change on the main
// thread only; goroutines go through post.
type App struct {
	Settings *settings.Store
	Store    *store.Store
	// Run translates; tests replace it.
	Run func(ctx context.Context, q translate.Query, s settings.Settings, client *http.Client, onText func(string)) (translate.Result, error)
	// Detect finds the source language; tests replace it.
	Detect func(ctx context.Context, client *http.Client, engine, text string) string
	// OnSettingsSaved runs after the settings window saves, as main
	// re-registers the hotkeys.
	OnSettingsSaved func(settings.Settings) map[string]error
	// Voices lists the system's voices and Say reads text aloud; tests
	// replace them.
	Voices func() ([]sys.Voice, error)
	Say    func(ctx context.Context, text, lang, voiceID string, rate, volume float64) error
	// ReadContext reads the text around the pointer and NewEngine makes the
	// Quick Translator's picker; tests replace them.
	ReadContext func(wide bool) sys.AXContext
	NewEngine   func(provider string, s settings.Settings, client *http.Client) (engine.Engine, error)
	// Capture takes a picture of the screen and OCR reads its text; tests
	// replace them.
	Capture func(x, y, w, h int) (*image.RGBA, error)
	OCR     func(img image.Image) (string, error)
	// Languages are the languages of the system's display, most preferred
	// first; tests replace it, as it asks the main loop.
	Languages func() []string
	// OnUpdateFound runs when a check finds a new version, or finds none
	// after one was found, as main shows it in the tray.
	OnUpdateFound func(found bool)
	// Analytics sends the usage events; nil sends none.
	Analytics *analytics.Client
	// onMain runs a function on the main thread; tests replace it.
	onMain func(func())
	// ReadSelection reads the text just selected for the selection icon;
	// nil is sys.SelectionAt. Tests replace it.
	ReadSelection func() (string, error)
	// RememberForeground notes the app the user is in as the translator
	// shows, and InsertText types a translation back into it; tests
	// replace them.
	RememberForeground func()
	InsertText         func(text string) error
	// WebDAV syncs the settings and actions; nil hides the Sync tab's
	// controls.
	WebDAV *webdav.Service

	translator, settingsWin, actionsWin, historyWin, quickWin, ocrWin, updaterWin, writingWin *mygo.Window

	// The selection icon and the compact lookup (thumb.go, inline.go).
	thumbWin, inlineWin *mygo.Window
	sel                 selectionState
	inl                 inlineState

	ch   choices
	tr   translatorState
	set  settingsState
	act  actionsState
	hist historyState
	sp   speechState
	qt   quickState
	ocr  ocrState
	upd  updaterState
	wr   writingState

	raiseGen int // the translator's last raise above the other windows
	// quitting is set while a quit (the tray's Quit, a relaunch after an
	// update, SIGTERM) closes the windows, which must not keep themselves
	// open then.
	quitting bool

	clientMu  sync.Mutex
	clientFor settings.Proxy
	client    *http.Client
}

type translatorState struct {
	input    string
	source   string // "" detects it
	target   string // "" picks it from the source
	actionID int64
	menuOpen bool // the header's menu of more actions
	// settings is whether the window shows the settings in place of the
	// translator, as the footer's gear and Ctrl+, toggle them.
	settings bool
	// bodyScroll and setScroll are where the translator's page and the
	// settings in its place are scrolled.
	bodyScroll, setScroll ui.ScrollState
	// inScroll is where the input is scrolled, outScroll the translation
	// in its panel.
	inScroll, outScroll ui.ScrollState
	// headerH is how tall the last frame laid the header out, which the
	// content under it takes from the window's height.
	headerH float32
	// place is the window's size and place waiting to be saved.
	place placeState
	// menuHot is whether the pointer is on the menu or its button, since
	// menuSince: Base Web's hover popover opens and closes 200ms after.
	menuHot, menuOnPanel bool
	menuSince            time.Time

	detected string // the source of the last run
	resolved string // the target of the last run, shown while target is Auto

	sourceSel, targetSel shownLang
	editorH              float32 // the input's height dragged by its grip, 0 for its rows
	// editorLoaded is whether editorH was read back from the store, once
	// as the Tauri translator mounts; gripMoved, whether the grip moved
	// the input since it was pressed, for saving the height on release.
	editorLoaded, gripMoved bool
	output                  string
	err                     string
	running                 bool
	done                    bool
	wordMode                bool
	cancel                  context.CancelFunc
	gen                     int
	copied                  bool
	stopped                 bool   // the last run was stopped
	selected                string // the words selected in the input
	// inputPressed and inputFocused are the input's state the last frame,
	// for taking the selected word when the pointer or the focus leaves.
	inputPressed, inputFocused bool
	// speakIn and speakOut are the bytes of the word being read in the
	// input and the output, while their speakers read.
	speakIn, speakOut spokenWord

	// The translator's flow (flow.go): what the last run was of, the
	// cache, the back and forward history and the toasts to show.
	ran           navEntry
	lastSubmitted string // the text of the last run, for the submit row
	selectedWord  string // the word of the input a run explains
	retry         int    // Retry's count, which keeps a retry out of the cache
	failWord      string // the pill's word after a run failed
	notLogin      bool   // the provider answered 401, 403 or 422
	collected     bool   // the word translated is in the word book
	highlight     []string
	showWordbook  bool
	cache         *resultCache[cachedResult]
	nav           navStack
	toasts        []ui.Toast
	focusEditor   bool // the window got the focus: give it to the editor
	// The image input, the word book, the hover card and the IP notice
	// (imageinput.go, vocabulary.go, wordcard.go, ipnotice.go).
	img   imageInputState
	vocab vocabState
	card  wordCardState
	ip    ipNoticeState
}

// New makes the app; Open* show its windows.
func New(st *settings.Store, data *store.Store) *App {
	a := &App{Settings: st, Store: data, Run: translate.Run, Detect: lang.Detect, Voices: sys.Voices, Say: sys.Speak, ReadContext: sys.ReadAXContext, NewEngine: engine.New, Capture: sys.CaptureScreen, OCR: sys.RecognizeText, Languages: mygo.App.PreferredLanguages, onMain: mygo.RunOnMain, ch: choices{}}
	a.RememberForeground, a.InsertText = sys.RememberForeground, insertIntoForeground
	a.tr.nav = newNavStack()
	if mygoGOOS == "darwin" {
		// The Tauri app's pages are styled -webkit-font-smoothing:
		// antialiased, which draws light text on dark thinner than AppKit.
		ui.SetFontSmoothing(false)
		// Its border-radius corners are circular arcs, not AppKit's, and
		// WebKit puts each baseline on the nearest pixel.
		ui.SetContinuousCorners(false)
		ui.SetRoundBaselines(true)
		// Its pages are lang="en", which keeps “ ” and · narrow on a Mac
		// whose first language is Chinese or Japanese.
		ui.SetSystemFontLanguage("en")
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
	mygo.App.OnQuitCanceled(func() { a.quitting = false })
	s := st.Get()
	i18n.Set(s.I18n)
	if act, ok := defaultAction(data, s.DefaultTranslateMode); ok {
		a.tr.actionID = act.ID
	} else if acts := data.Actions(); len(acts) > 0 {
		a.tr.actionID = acts[0].ID
	}
	data.OnChange(func() { a.refresh(a.historyWin, a.actionsWin, a.translator) })
	return a
}

// defaultAction is the action the Default Action setting names, as the
// Tauri app read it: a built-in action's mode, or another's id; "nop"
// names none.
func defaultAction(data *store.Store, mode string) (store.Action, bool) {
	if mode == "" || mode == "nop" {
		return store.Action{}, false
	}
	if id, err := strconv.ParseInt(mode, 10, 64); err == nil {
		return data.Action(id)
	}
	return data.ActionByMode(mode)
}

// post runs fn on the main thread and redraws the windows.
func (a *App) post(fn func()) {
	a.onMain(func() {
		fn()
		a.redraw()
	})
}

func (a *App) redraw() {
	for _, w := range []*mygo.Window{a.translator, a.settingsWin, a.actionsWin, a.historyWin, a.quickWin, a.updaterWin, a.inlineWin} {
		if w != nil && !w.IsDestroyed() {
			w.Invalidate()
		}
	}
}

func (a *App) refresh(ws ...*mygo.Window) {
	for _, w := range ws {
		if w != nil && !w.IsDestroyed() {
			w.Update(func() {})
		}
	}
}

// httpClient is shared while the proxy stays the same.
func (a *App) httpClient(s settings.Settings) *http.Client {
	a.clientMu.Lock()
	defer a.clientMu.Unlock()
	if a.client == nil || a.clientFor != s.Proxy {
		a.client, a.clientFor = engine.NewHTTPClient(s), s.Proxy
	}
	return a.client
}

func (a *App) currentAction() store.Action {
	if act, ok := a.Store.Action(a.tr.actionID); ok {
		return act
	}
	acts := a.Store.Actions()
	if len(acts) == 0 {
		return store.Action{Mode: store.ModeTranslate, Name: "Translate"}
	}
	a.tr.actionID = acts[0].ID
	return acts[0]
}

// Stop ends the run going, keeping what came so far.
func (a *App) Stop() {
	if a.tr.cancel != nil {
		a.tr.cancel()
		a.tr.cancel = nil
	}
	a.tr.gen++
	if a.tr.running {
		a.tr.running, a.tr.done, a.tr.stopped = false, true, true
	}
}

// SetInput puts text in the translator and, unless auto translation is
// off, translates it.
func (a *App) SetInput(text string, translateNow bool) {
	a.Stop()
	if text != "" {
		a.tr.settings = false // the Tauri window's change-text
	}
	a.tr.input, a.tr.lastSubmitted = text, text // translateDeps.text, as getTranslateDeps sets it
	a.tr.output, a.tr.err, a.tr.done, a.tr.detected = "", "", false, ""
	a.tr.source = "" // detected again, as getTranslateDeps does
	a.tr.selectedWord, a.tr.highlight, a.tr.failWord, a.tr.notLogin = "", nil, "", false
	if translateNow && strings.TrimSpace(text) != "" {
		a.Translate()
	}
}

// toggleSettings shows the settings in the translator window, or the
// translator again, as the Tauri footer's gear and Ctrl+, do. The form
// starts from the saved settings each time, as InnerSettings mounts anew,
// unless the settings window is open with the same form.
func (a *App) toggleSettings() {
	a.tr.settings = !a.tr.settings
	if !a.tr.settings {
		return
	}
	if a.settingsWin == nil || a.settingsWin.IsDestroyed() {
		a.resetSettings()
	}
	a.tr.setScroll = ui.ScrollState{}
	a.tr.menuOpen = false
	a.track("screen_view", map[string]any{"name": "Settings"})
}

// LeaveSettings shows the translator in place of the settings, as the
// Tauri window does when the hotkey shows it.
func (a *App) LeaveSettings() { a.tr.settings = false }

// Shown reports whether the translator is on screen.
func (a *App) Shown() bool { return a.translator != nil && a.translator.IsVisible() }

// HideTranslator hides the translator. On macOS the app hides with it, as
// the Tauri app did, so the keyboard goes back to the app the user came
// from, unless another of its windows is still open.
func (a *App) HideTranslator() {
	if a.translator == nil || a.translator.IsDestroyed() {
		return
	}
	a.saveTranslatorPlace(true)
	if mygoGOOS == "darwin" && !a.otherWindowShown() {
		mygo.App.Hide()
	}
	a.translator.Hide()
}

// otherWindowShown reports whether a window besides the translator is on
// screen.
func (a *App) otherWindowShown() bool {
	for _, w := range []*mygo.Window{a.settingsWin, a.actionsWin, a.historyWin, a.updaterWin} {
		if w != nil && !w.IsDestroyed() && w.IsVisible() {
			return true
		}
	}
	return false
}

// raiseFor is how long a shown translator floats above the other windows,
// as the Tauri app's: an accessory app cannot always bring its window to
// the front on macOS 14 and later.
const raiseFor = 1500 * time.Millisecond

// overlayTitleBar is whether windows draw under the title bar, which then
// has no title, as Tauri's build_window makes them on macOS. Elsewhere they
// keep the system's title bar, and the pins are macOS's only (Window.tsx).
const overlayTitleBar = mygoGOOS == "darwin"

// framed gives a window Tauri's frame (build_window): on macOS a hidden
// title bar titleBar high over the page; elsewhere the system's title bar,
// with the sizes the page's, as Tauri's inner sizes are.
func framed(o mygo.WindowOptions, titleBar int) mygo.WindowOptions {
	if overlayTitleBar {
		o.TitleBarStyle, o.TitleBarHeight = mygo.TitleBarHidden, titleBar
	} else {
		o.UseContentSize = true
	}
	return o
}

// ShowTranslator brings the translator up, by the pointer unless it should
// keep its place.
func (a *App) ShowTranslator(byPointer bool) { a.showTranslator(byPointer, true) }

// ShowTranslatorForSelection brings the translator up for the text the
// selection hotkey read: by the pointer unless it should keep its place,
// inside the pointer's whole display, as
// show_translator_window_with_selected_text_command places it again after
// get_translator_window did inside the work area.
func (a *App) ShowTranslatorForSelection() { a.showTranslator(true, false) }

func (a *App) showTranslator(byPointer, work bool) {
	s := a.Settings.Get()
	created := a.translator == nil || a.translator.IsDestroyed()
	if created {
		width, height, sized := a.savedTranslatorSize(scaleOf(mygo.Screen.PrimaryDisplay().Bounds))
		if !sized {
			width, height = 620, 700
		}
		a.translator = mygo.NewWindow(framed(mygo.WindowOptions{
			Title:       "NextAI Translator",
			Content:     ui.View(themed(a.translatorView, uiFont)),
			Width:       width,
			Height:      height,
			MinWidth:    translatorMinWidth,
			MinHeight:   translatorMinHeight,
			Hidden:      true,
			AlwaysOnTop: s.Pinned,
			SkipTaskbar: s.HideTheIconInTheDock,
			Transparent: blurOn(s) || pageWindowClear,
			Vibrancy:    blurMaterial(s),
		}, 30))
		a.fitTranslator(sized)
		a.watchTranslatorPlace()
		a.translator.SetVisibleOnAllWorkspaces(true)
		a.translator.OnFocus(func() {
			a.tr.focusEditor = true
			a.translator.Invalidate()
		})
		a.watchBlur()
		if missingKey(s) {
			a.toggleSettings() // Translator's defaultShowSettings
		}
		a.translator.OnClose(func(e *mygo.CloseEvent) {
			if a.quitting {
				return
			}
			e.PreventDefault()
			a.Stop()
			a.HideTranslator()
		})
		a.translator.OnBlur(func() {
			if s := a.Settings.Get(); s.AutoHideWindowWhenOutOfFocus && !s.Pinned {
				a.HideTranslator()
			}
		})
	}
	switch {
	case s.RestorePreviousPosition && (created || !a.translator.IsVisible()):
		// The system may have moved the window while it was hidden (#1986).
		a.restoreTranslatorPlace()
	case byPointer && !s.RestorePreviousPosition:
		a.placeByPointer(a.translator, work)
	}
	// Every time, not only when the translator was hidden: open behind
	// the app the user selected text in, it would insert into whichever
	// app was in front when it first showed. The app's own windows are
	// never remembered.
	a.rememberForeground()
	if mygoGOOS == "darwin" && mygo.App.IsHidden() {
		mygo.App.Show()
	}
	a.translator.Show()
	if mygoGOOS == "darwin" {
		mygo.App.Focus()
	}
	focusWindow(a.translator)
	if !s.Pinned {
		a.translator.SetAlwaysOnTop(true)
		a.raiseGen++
		gen, w := a.raiseGen, a.translator
		time.AfterFunc(raiseFor, func() {
			a.onMain(func() {
				if gen == a.raiseGen && !a.Pinned() && !w.IsDestroyed() {
					w.SetAlwaysOnTop(false)
				}
			})
		})
	}
}

// ApplyTaskbar shows the translator on the taskbar or hides it there
// (Windows, Linux), as the setting says.
func (a *App) ApplyTaskbar(s settings.Settings) {
	if a.translator != nil && !a.translator.IsDestroyed() {
		a.translator.SetSkipTaskbar(s.HideTheIconInTheDock)
	}
}

// MinimizeTranslator minimizes the translator, as the Tauri app did at
// launch without Accessibility, so the system's prompt stays in front.
func (a *App) MinimizeTranslator() {
	if a.translator != nil && !a.translator.IsDestroyed() {
		a.translator.Minimize()
	}
}

// placeByPointer moves w's top-left corner to the pointer, as
// get_translator_window does, keeping its bottom and right edges inside
// the work area, where the taskbar or the Dock would not hide them
// (#1984). Not work: inside the whole display, and its top and left too,
// as position_translator_window_to_cursor does after the selection hotkey.
func (a *App) placeByPointer(w *mygo.Window, work bool) {
	p := mygo.Screen.CursorScreenPoint()
	d := mygo.Screen.DisplayNearestPoint(p)
	area := d.WorkArea
	if !work {
		area = d.Bounds
	}
	width, height := w.Size()
	x, y := p.X, p.Y
	if x+width > area.X+area.Width {
		x = area.X + area.Width - width
	}
	if y+height > area.Y+area.Height {
		y = area.Y + area.Height - height
	}
	if !work {
		x, y = max(x, area.X), max(y, area.Y)
	}
	w.SetPosition(x, y)
}

// focusWindow gives w the keyboard focus, in front of the app the user is
// in. On X11 the window manager would refuse it after a global hotkey or a
// click on the selection icon, which are no input of this app's windows,
// and keep the window behind that app.
// raiseWindow brings an open window to the front where it is, as
// raise_window does.
func raiseWindow(w *mygo.Window) {
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	focusWindow(w)
}

func focusWindow(w *mygo.Window) {
	w.Focus()
	if mygoGOOS == "linux" {
		sys.ActivateWindow(w.NativeHandle())
	}
}

// SetPinned keeps the translator above other windows.
func (a *App) SetPinned(on bool) {
	_ = a.Settings.Update(func(s *settings.Settings) { s.Pinned = on })
	a.raiseGen++
	if a.translator != nil {
		a.translator.SetAlwaysOnTop(on)
	}
}

// Pinned reports whether the translator stays on top.
func (a *App) Pinned() bool { return a.Settings.Get().Pinned }

func (a *App) openWindow(w **mygo.Window, title string, view func(c *ui.Context), width, height int, key string) {
	if *w != nil && !(*w).IsDestroyed() {
		(*w).Show()
		focusWindow(*w)
		return
	}
	*w = mygo.NewWindow(mygo.WindowOptions{
		Title:     title,
		Content:   ui.View(themed(view, uiFont)),
		Width:     width,
		Height:    height,
		MinWidth:  480,
		MinHeight: 360,
		StateKey:  key,
	})
}

// ShowNotice shows a message where the translation goes.
func (a *App) ShowNotice(msg string) {
	a.Stop()
	a.tr.output, a.tr.err = "", msg
}
