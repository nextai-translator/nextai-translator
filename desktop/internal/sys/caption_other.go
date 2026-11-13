//go:build !windows

package sys

// DropCaption does nothing here: only Windows keeps a frameless window as
// tall as a caption. See caption_windows.go.
func DropCaption(uintptr) {}
