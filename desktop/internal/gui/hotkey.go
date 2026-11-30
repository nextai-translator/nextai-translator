package gui

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// recordedKey names a key as react-hotkeys-hook's recorder did, which the
// Tauri app stored: its code in lower case without "Key", "Digit" or
// "Arrow".
func recordedKey(k ui.Key) string {
	switch {
	case k >= ui.KeyA && k <= ui.KeyZ:
		return string(rune('a' + int(k-ui.KeyA)))
	case k >= ui.Key0 && k <= ui.Key9:
		return string(rune('0' + int(k-ui.Key0)))
	case k >= ui.KeyF1 && k <= ui.KeyF12:
		return "f" + itoa(int64(k-ui.KeyF1+1))
	}
	return map[ui.Key]string{
		ui.KeySpace: "space", ui.KeyEnter: "enter", ui.KeyEscape: "escape", ui.KeyTab: "tab",
		ui.KeyBackspace: "backspace", ui.KeyDelete: "delete", ui.KeyInsert: "insert",
		ui.KeyHome: "home", ui.KeyEnd: "end", ui.KeyPageUp: "pageup", ui.KeyPageDown: "pagedown",
		ui.KeyUp: "up", ui.KeyDown: "down", ui.KeyLeft: "left", ui.KeyRight: "right",
		ui.KeyMinus: "minus", ui.KeyEqual: "equal", ui.KeyComma: "comma", ui.KeyPeriod: "period",
		ui.KeySlash: "slash", ui.KeySemicolon: "semicolon", ui.KeyQuote: "quote",
		ui.KeyBracketLeft: "bracketleft", ui.KeyBracketRight: "bracketright",
		ui.KeyBackslash: "backslash", ui.KeyBackquote: "backquote", ui.KeyContextMenu: "contextmenu",
	}[k]
}

// record adds a key press to the keys recorded, in the order pressed, each
// once, as the Tauri recorder did: the modifiers held first (it saw them
// pressed before the key), with Command or the Windows key ("meta") as
// CommandOrControl. It reports whether the keys changed.
func (r *recorder) record(mods ui.Modifiers, k ui.Key) bool {
	names := []string{}
	if mods&ui.Ctrl != 0 {
		names = append(names, "ctrl")
	}
	if mods&ui.Shift != 0 {
		names = append(names, "shift")
	}
	if mods&ui.Alt != 0 {
		names = append(names, "alt")
	}
	if mods&ui.Super != 0 {
		names = append(names, "CommandOrControl")
	}
	if n := recordedKey(k); n != "" {
		names = append(names, n)
	}
	changed := false
	for _, n := range names {
		if !slices.Contains(r.keys, n) {
			r.keys = append(r.keys, n)
			changed = true
		}
	}
	return changed
}

// recorder is which hotkey recorder records, and since when.
type recorder struct {
	key   string
	since time.Time
	keys  []string // pressed since it started
}

// hotkeyRecorder is a field that takes the next key press with modifiers as
// the hotkey; Backspace or its clear button clears it. As the Tauri app's,
// a click starts recording, a click on it again or anywhere else stops it,
// and while it records the box pulses with a dashed border. It writes *value
// between frames, so value must outlive the frame. It reports whether it is
// recording.
func hotkeyRecorder(c *ui.Context, p palette, rec *recorder, key string, value *string) bool {
	bg := ui.RGBA(0, 0, 0, .04)
	if p.dark {
		bg = ui.RGBA(255, 255, 255, .06)
	}
	// 300 wide in 14 of padding and a 1 border, 34 high in the border.
	box := ui.Row(c.Key(key)).Focusable().FocusRing(false).Width(330).Height(36).Padding(0, 14).Radius(10).
		Border(1, ui.RGBA(0, 0, 0, 0)).BorderStyle(ui.BorderDashed).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).TextColor(p.text).Label(T("Hotkey"))
	if box.Clicked() {
		if rec.key == key {
			rec.key = ""
		} else {
			*rec = recorder{key: key, since: c.Now()}
		}
	}
	if rec.key == key && !box.Focused() {
		rec.key = ""
	}
	recording := rec.key == key
	if recording {
		// The 2s pulse: from nothing to a grey fill and border and back,
		// each half in CSS's ease.
		t := float32(c.Now().Sub(rec.since)%(2*time.Second)) / float32(time.Second)
		if t > 1 {
			t = 2 - t
		}
		k := cssEase(t)
		box.Background(ui.RGBA(128, 128, 128, .12*k)).BorderColor(ui.RGBA(128, 128, 128, .4*k))
		c.AnimationFrame()
	} else {
		box.Background(bg)
	}
	box.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputKeyDown || !recording {
			return false
		}
		// Every key goes in, Tab, Escape and Backspace too.
		if rec.record(ev.Mods, ev.Key) {
			*value = strings.Join(rec.keys, "+")
			c.Invalidate()
		}
		return true
	}).Children(func() {
		plainText(ui.Text(c, hotkeyShown(*value))).FontSize(14).SingleLine().Grow(1)
		if *value != "" && !recording {
			b := ui.Row(c.Key("clear")).Absolute().Top(10).Right(12).Size(14, 14).Cursor(ui.CursorPointer).Label(T("Clear"))
			b.Children(func() { ui.Icon(c, riIoCloseCircle).Size(14, 14) })
			if b.Clicked() {
				*value = ""
			}
		}
	})
	return recording
}
