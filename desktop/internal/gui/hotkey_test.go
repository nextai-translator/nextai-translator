package gui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
)

// The recorder spells keys as react-hotkeys-hook's did in the Tauri app,
// keeps every key pressed once in order, and what it records registers.
func TestRecorderSpellsKeysAsTauri(t *testing.T) {
	var r recorder
	r.record(ui.Ctrl|ui.Shift, ui.KeyK)
	if got := strings.Join(r.keys, "+"); got != "ctrl+shift+k" {
		t.Fatalf("Ctrl+Shift+K recorded %q", got)
	}
	if r.record(ui.Ctrl|ui.Shift, ui.KeyK) {
		t.Fatal("the same keys again changed the recording")
	}
	if _, ok := sys.Accelerator("ctrl+shift+k"); !ok {
		t.Fatal("the recorded hotkey does not register")
	}

	r = recorder{}
	r.record(ui.Super|ui.Alt, ui.KeyComma)
	if got := strings.Join(r.keys, "+"); got != "alt+CommandOrControl+comma" {
		t.Fatalf("Super+Alt+, recorded %q", got)
	}
	r.record(0, ui.KeyF5)
	if got := r.keys[len(r.keys)-1]; got != "f5" {
		t.Fatalf("F5 recorded %q", got)
	}
}

func TestHotkeyShownAsTauri(t *testing.T) {
	for in, want := range map[string]string{
		"CommandOrControl+Shift+K": "CommandOrControl + Shift + K",
		"ctrl-alt-a":               "ctrl + alt + a",
		"ctrl+-":                   "ctrl + -",
		"CommandOrControl+Shift+-": "CommandOrControl + Shift + -",
		"":                         "",
	} {
		if got := hotkeyShown(in); got != want {
			t.Errorf("hotkeyShown(%q) = %q, want %q", in, got, want)
		}
	}
}
