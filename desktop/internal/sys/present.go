//go:build darwin || windows

package sys

// ActivateWindow does nothing here: MyGo's Focus brings a window to the
// front on macOS and Windows. See present_other.go.
func ActivateWindow(uintptr) bool { return false }

// KeepUnfocused does nothing here: ShowInactive shows a window without the
// focus on macOS and Windows. See present_other.go.
func KeepUnfocused(uintptr, bool) {}
