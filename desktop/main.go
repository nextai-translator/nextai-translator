// NextAI Translator's desktop app, on MyGo's native UI.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/analytics"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/gui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/i18n"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
	"github.com/nextai-translator/nextai-translator/desktop/internal/webdav"
)

//go:embed resources/tray.png
var trayIcon []byte

// trayIconWindows is the Tauri app's tray icon on Windows, the 64 px image
// of its favicon.ico, which Tao shows in color.
//
//go:embed resources/tray-windows.png
var trayIconWindows []byte

// stats sends the app's usage events to Aptabase, as the Tauri app's
// plugin did, unless the user turned collecting statistics off.
var stats *analytics.Client

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return // the running app tells the user it is running
	}
	defer func() {
		if r := recover(); r != nil {
			stats.Track("panic", map[string]any{"info": fmt.Sprint(r)})
			flushStats()
			panic(r)
		}
	}()
	// Text reads in its element's direction, as in the Tauri app's
	// webview: an Arabic label starts at the left, its words in order
	// from there.
	ui.SetParagraphsFollowElement(true)
	mygo.App.WhenReady(start)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func start() {
	path, err := settings.DefaultPath()
	if err != nil {
		log.Fatal(err)
	}
	cfg, err := settings.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	data, err := store.Open(filepath.Join(filepath.Dir(path), "desktop-data.json"))
	if err != nil {
		log.Fatal(err)
	}
	if _, err := data.ImportTauri(filepath.Join(filepath.Dir(path), store.TauriExportFile)); err != nil {
		log.Printf("import the Tauri app's data: %v", err)
	}
	engine.SaveTokens = func(fn func(*settings.Settings)) {
		if err := cfg.Update(fn); err != nil {
			log.Printf("save tokens: %v", err)
		}
	}
	stats = analytics.New(mygo.App.Version(), mygo.App.Locale(),
		func() bool { return !cfg.Get().DisableCollectingStatistics }, nil)
	stats.Track("app_started", nil)
	// WebDAV sync runs on its saved schedule, if the user turned one on.
	davSync := webdav.NewService(cfg, data)
	davSync.Start()
	mygo.App.OnQuit(func() {
		davSync.Stop()
		stats.Track("app_exited", nil)
		flushStats()
	})
	s := cfg.Get()
	gui.ApplyAppearance(s)
	applyDock(s)
	app := gui.New(cfg, data)
	app.WebDAV = davSync
	app.Analytics = stats

	var hotkeys sys.Hotkeys
	actions := map[string]func(){
		"hotkey":                func() { translateSelection(app) },
		"displayWindowHotkey":   func() { app.ShowTranslator(false) },
		"ocrHotkey":             app.StartOCR,
		"quickTranslatorHotkey": app.ShowQuickTranslator,
		"writingHotkey":         app.StartWriting,
	}
	bind := func(s settings.Settings) map[string]error {
		keys := map[string]string{
			"hotkey":                s.Hotkey,
			"displayWindowHotkey":   s.DisplayWindowHotkey,
			"quickTranslatorHotkey": s.QuickTranslatorHotkey,
			"writingHotkey":         s.WritingHotkey,
		}
		if runtime.GOOS != "linux" {
			keys["ocrHotkey"] = s.OCRHotkey
		}
		return hotkeys.Set(keys, actions)
	}
	for name, err := range bind(s) {
		log.Printf("hotkey %s: %v", name, err)
	}
	startup := s.RunAtStartup
	migrateLoginItem(s.RunAtStartup)
	app.OnSettingsSaved = func(s settings.Settings) map[string]error {
		applyDock(s)
		app.ApplyTaskbar(s)
		if s.RunAtStartup != startup {
			if err := mygo.App.SetOpenAtLogin(s.RunAtStartup); err == nil {
				startup = s.RunAtStartup
			}
		}
		makeTray(app)
		app.WatchSelection()
		return bind(s)
	}
	app.WatchSelection()

	app.OnUpdateFound = func(bool) { makeTray(app) }
	makeTray(app)
	app.CheckForUpdates()
	if _, err := sys.ServeIPC(func(text string) {
		mygo.RunOnMain(func() { app.Lookup(text) })
	}); err != nil {
		log.Printf("ipc: %v", err)
	}
	mygo.App.OnSecondInstance(func([]string, string) {
		notify("This app is already running!", "You can find it in the tray menu.")
	})
	mygo.App.OnWindowAllClosed(func() {}) // the tray keeps the app running
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			app.ShowTranslator(false)
		}
	})
	if !mygo.App.WasOpenedAtLogin() {
		app.ShowTranslator(false)
	}
	if !accessibilityTrusted() {
		app.MinimizeTranslator()
		notify("Accessibility permissions", "Please grant accessibility permissions to the app")
	}
}

// accessibilityTrusted asks macOS for Accessibility with its own prompt
// when the app lacks it, as the Tauri app did at launch. Other systems
// don't gate reading the selection.
func accessibilityTrusted() bool {
	if runtime.GOOS != "darwin" {
		return true
	}
	st, err := permissionflow.Request(context.Background(), permissionflow.Accessibility)
	return err != nil || st == permissionflow.Granted
}

// notify shows a system notification, in the Tauri app's English.
func notify(title, body string) {
	n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body})
	go func() {
		if err := n.Show(); err != nil {
			log.Printf("notification %q: %v", title, err)
		}
	}()
}

// flushStats sends the queued events before the process ends.
func flushStats() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stats.Flush(ctx)
}

func applyDock(s settings.Settings) {
	if runtime.GOOS != "darwin" {
		return
	}
	if s.HideTheIconInTheDock {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	} else {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	}
}

var tray *mygo.Tray

// makeTray builds the tray icon's menu, again whenever its labels change.
// It keeps the Tauri app's items and order. As there, a left click shows
// the translator and a right click opens the menu; Linux panels open the
// menu on any click.
func makeTray(app *gui.App) {
	T := i18n.T
	s := app.Settings.Get()
	pin := T("Pin")
	if app.Pinned() {
		pin = T("Unpin")
	}
	update := T("Check for Updates...")
	if app.UpdateAvailable() {
		update = "💡 " + T("New version available!")
	}
	items := []*mygo.MenuItem{
		{Label: update, Click: func(*mygo.MenuItem, *mygo.Window) { app.OpenUpdater() }},
		{Label: T("Settings"), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { app.OpenSettings() }},
	}
	// Tauri's predefined Hide item shows its shortcut on Windows.
	hideAccel := ""
	if runtime.GOOS == "windows" {
		hideAccel = "CmdOrCtrl+H"
	}
	if runtime.GOOS != "linux" {
		items = append(items, &mygo.MenuItem{Label: "OCR", Accelerator: s.OCRHotkey, Click: func(*mygo.MenuItem, *mygo.Window) { app.StartOCR() }})
	}
	menu := mygo.NewMenu(append(items, []*mygo.MenuItem{
		{Label: T("Show"), Accelerator: s.DisplayWindowHotkey, Click: func(*mygo.MenuItem, *mygo.Window) { app.ShowTranslator(false) }},
		{Label: T("Hide"), Accelerator: hideAccel, Click: func(*mygo.MenuItem, *mygo.Window) { app.HideTranslator() }},
		{Label: pin, Click: func(*mygo.MenuItem, *mygo.Window) {
			app.SetPinned(!app.Pinned())
			makeTray(app)
		}},
		mygo.Separator(),
		{Label: T("Quit"), Role: mygo.RoleQuit},
	}...))
	trayMenu = menu
	if tray != nil {
		if runtime.GOOS != "darwin" {
			tray.SetMenu(menu)
		}
		return
	}
	opts := mygo.TrayOptions{ID: "main", Icon: trayIcon, ToolTip: "NextAI Translator"}
	if runtime.GOOS == "windows" {
		// As Tauri's icon there: its favicon, no tooltip, and a Win32 menu.
		opts.Icon, opts.ToolTip, opts.ClassicMenu = trayIconWindows, "", true
	}
	if runtime.GOOS != "darwin" {
		// Windows opens an attached menu on a right click only.
		opts.Menu = menu
	}
	t, err := mygo.NewTray(opts)
	if err != nil {
		log.Printf("tray: %v", err)
		return
	}
	tray = t
	if runtime.GOOS == "linux" {
		return
	}
	t.OnClick(func() { app.ShowTranslator(false) })
	if runtime.GOOS == "darwin" {
		// A menu attached to a macOS status item opens on every click, so
		// it is attached only while the right click shows it.
		t.OnRightClick(func() {
			t.SetMenu(trayMenu)
			t.PopUpMenu()
			t.SetMenu(nil)
		})
	}
}

var trayMenu *mygo.Menu

// translateSelection reads the text selected in the app in front, then
// shows the translator by the pointer and translates it.
func translateSelection(app *gui.App) {
	go func() {
		text, err := sys.SelectedText()
		mygo.RunOnMain(func() {
			switch {
			case errors.Is(err, sys.ErrNoPermission):
				app.ShowNotice(i18n.T("Please grant accessibility permissions to the app"))
				if sys.AccessibilitySettingsURL != "" {
					_ = mygo.Shell.OpenExternal(sys.AccessibilitySettingsURL)
				}
			case err != nil:
				log.Printf("selected text: %v", err)
			case strings.TrimSpace(text) != "":
				app.SetInput(text, true)
			}
			app.LeaveSettings() // the Tauri window's show event
			app.ShowTranslatorForSelection()
		})
	}()
}

// migrateLoginItem moves start-at-login over from the Tauri app. On macOS
// its LaunchAgent starts Contents/MacOS/app, which the update to this app
// removed, so the agent goes and this app's own login item takes its place.
// Elsewhere the installer moved the entry over; this only makes sure the
// setting and the system agree.
func migrateLoginItem(want bool) {
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			p := filepath.Join(home, "Library", "LaunchAgents", "NextAI Translator.plist")
			if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "Contents/MacOS/app") {
				if err := os.Remove(p); err != nil {
					log.Printf("remove the Tauri app's login item: %v", err)
				}
			}
		}
	}
	if want != mygo.App.OpenAtLogin() {
		if err := mygo.App.SetOpenAtLogin(want); err != nil {
			log.Printf("open at login: %v", err)
		}
	}
}
