//go:build !windows

package sys

// UIFont returns "": elsewhere the system's font, MyGo's default, is the
// one web views draw CSS's system-ui in. See uifont_windows.go.
func UIFont() string { return "" }

// BodyFont returns "": elsewhere the system's font is MyGo's default. See
// uifont_windows.go.
func BodyFont() string { return "" }
