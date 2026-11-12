//go:build !darwin && !windows

package analytics

import (
	"os"
	"strings"
)

func osRelease() map[string]string {
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		b, _ = os.ReadFile("/usr/lib/os-release")
	}
	m := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			m[k] = strings.Trim(v, `"'`)
		}
	}
	return m
}

// linuxName is the distribution, as os_info names it; "Flatpak" inside a
// Flatpak, as the Tauri plugin did.
func linuxName() string {
	if os.Getenv("container") != "" {
		return "Flatpak"
	}
	if n := osRelease()["NAME"]; n != "" {
		return strings.TrimSuffix(strings.TrimSuffix(n, " Linux"), " GNU/Linux")
	}
	return "Linux"
}

func osVersion() string { return osRelease()["VERSION_ID"] }
