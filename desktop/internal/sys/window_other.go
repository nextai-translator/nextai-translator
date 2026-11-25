//go:build !darwin

package sys

// CoverMenuBar does nothing: only macOS keeps windows below its menu bar.
func CoverMenuBar(uintptr) {}
