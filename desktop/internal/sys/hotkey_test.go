package sys

import "testing"

func TestAccelerator(t *testing.T) {
	for in, want := range map[string]string{
		"CommandOrControl+Shift+x": "CmdOrCtrl+Shift+X",
		"ctrl-alt-a":               "Ctrl+Alt+A",
		"alt+arrowup":              "Alt+Up",
		"meta+period":              "CmdOrCtrl+.",
		"Option+Space":             "Alt+Space",
		"shift+KeyD":               "Shift+D",
		"F2":                       "F2",
		"ctrl+-":                   "Ctrl+-",
		"CommandOrControl+Shift+-": "CmdOrCtrl+Shift+-",
		"ctrl+minus":               "Ctrl+-",
	} {
		if got, ok := Accelerator(in); !ok || got != want {
			t.Errorf("Accelerator(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "shift", "CommandOrControl+Shift", "a+b"} {
		if got, ok := Accelerator(in); ok {
			t.Errorf("Accelerator(%q) = %q, want refused", in, got)
		}
	}
}

// Ported from src/common/hotkey.spec.ts.
func TestNormalizeHotkey(t *testing.T) {
	for in, want := range map[string]string{
		"ctrl+-":                   "ctrl+-",
		"CommandOrControl+Shift+-": "CommandOrControl+Shift+-",
		"ctrl-shift-y":             "ctrl+shift+y",
		" alt+y ":                  "alt+y",
		"":                         "",
	} {
		if got := NormalizeHotkey(in); got != want {
			t.Errorf("NormalizeHotkey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMissingNormalKey(t *testing.T) {
	for in, want := range map[string]bool{
		"ctrl+shift":               true,
		"CommandOrControl + Alt":   true,
		"Option":                   true,
		"ctrl+shift+a":             false,
		"meta+shift":               false, // not one of the Tauri app's modifiers
		"ctrl+":                    false,
		"CommandOrControl+Shift+x": false,
	} {
		if got := missingNormalKey(in); got != want {
			t.Errorf("missingNormalKey(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestHotkeysSetNotifiesModifiersOnly(t *testing.T) {
	var got []string
	old := notifyHotkey
	notifyHotkey = func(title, body string) { got = append(got, title+": "+body) }
	defer func() { notifyHotkey = old }()
	var h Hotkeys
	failed := h.Set(map[string]string{"hotkey": "ctrl+shift", "ocrHotkey": ""}, map[string]func(){"hotkey": func() {}, "ocrHotkey": func() {}})
	if len(failed) != 0 || len(h.reg) != 0 {
		t.Fatalf("failed %v, registered %v", failed, h.reg)
	}
	want := "Cannot bind hotkey: Hotkey must contain at least one normal key: ctrl+shift"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("notified %q, want %q", got, want)
	}
}
