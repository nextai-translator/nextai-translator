//go:build !darwin && !windows

package sys

import (
	"errors"
	"os"
	"os/exec"
	"strings"
)

// Trusted is always true: the primary selection needs no permission.
func Trusted() bool { return true }

// AccessibilitySettingsURL is empty: there is no such setting here.
const AccessibilitySettingsURL = ""

// SelectedText returns the primary selection, which X11 and most Wayland
// desktops keep for whatever text is selected: on Wayland with wl-paste
// when it is installed, on X11 from the X server itself, else with xclip
// or xsel, whichever is installed.
func SelectedText() (string, error) {
	wayland := os.Getenv("WAYLAND_DISPLAY") != ""
	if wayland {
		if _, err := exec.LookPath("wl-paste"); err == nil {
			out, err := exec.Command("wl-paste", "--primary", "--no-newline").Output()
			if err == nil {
				return strings.TrimRight(string(out), "\x00"), nil
			}
		}
	}
	if text, err := x11PrimarySelection(); err == nil {
		return text, nil
	}
	cmds := [][]string{{"xclip", "-o", "-selection", "primary"}, {"xsel", "-o", "-p"}}
	for _, c := range cmds {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		out, err := exec.Command(c[0], c[1:]...).Output()
		if err == nil {
			return strings.TrimRight(string(out), "\x00"), nil
		}
	}
	return "", errors.New("install wl-clipboard, xclip or xsel to translate selected text")
}
