package sys

import "github.com/ebitengine/purego/objc"

const nsStyleTitled = 1 << 0

// CoverMenuBar takes the title bar style from the NSWindow h, which AppKit
// keeps below the menu bar, so that it can sit at its display's origin, as
// the Tauri app's borderless screenshot window does. Its class keeps it
// able to become the key window. Main thread only.
func CoverMenuBar(h uintptr) {
	if h == 0 {
		return
	}
	w := objc.ID(h)
	if mask := objc.Send[uint](w, objc.RegisterName("styleMask")); mask&nsStyleTitled != 0 {
		w.Send(objc.RegisterName("setStyleMask:"), mask&^nsStyleTitled)
	}
}
