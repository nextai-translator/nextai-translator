//go:build !darwin && !windows

package sys

import (
	"sync"

	"github.com/ebitengine/purego"
)

var present struct {
	once sync.Once
	ok   bool

	gdkWindow   func(widget uintptr) uintptr
	x11Type     func() uintptr
	isA         func(instance, typ uintptr) bool
	serverTime  func(window uintptr) uint32
	withTime    func(window uintptr, time uint32)
	setUserTime func(window uintptr, time uint32)
}

var unfocused struct {
	once sync.Once
	ok   bool

	focusOnMap  func(window uintptr, v bool)
	acceptFocus func(window uintptr, v bool)
}

// KeepUnfocused makes a GtkWindow (a mygo.Window's NativeHandle) show
// without taking the keyboard focus, as MyGo's ShowInactive means it to:
// GTK shows it with the focus, which a window manager such as Xfwm4 then
// gives it, taking the keys from the app the user is typing in. A window
// that does not take the focus even when clicked, as a click-through HUD,
// passes acceptFocus false. Call it on the main thread, before showing the
// window.
func KeepUnfocused(gtkWindow uintptr, acceptFocus bool) {
	unfocused.once.Do(func() {
		gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&unfocused.focusOnMap, gtk, "gtk_window_set_focus_on_map")
		purego.RegisterLibFunc(&unfocused.acceptFocus, gtk, "gtk_window_set_accept_focus")
		unfocused.ok = true
	})
	if !unfocused.ok || gtkWindow == 0 {
		return
	}
	unfocused.focusOnMap(gtkWindow, false)
	if !acceptFocus {
		unfocused.acceptFocus(gtkWindow, false)
	}
}

// ActivateWindow brings a GtkWindow (a mygo.Window's NativeHandle) to the
// front with the keyboard focus on X11. GTK presents a window without a
// timestamp when no event of the app's own is being handled, as after a
// global hotkey or a click on the selection icon, and window managers that
// prevent focus stealing, as Xfwm4 and Mutter, refuse that while another
// app is in front: the window stays behind it. The X server's current time
// is later than any input of that app, so the request passes. It reports
// false where it does nothing, as on Wayland, which has no such request.
// Call it on the main thread, after showing the window.
func ActivateWindow(gtkWindow uintptr) bool {
	present.once.Do(func() {
		gtk, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		gdk, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		gobject, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		for _, name := range []string{"gdk_x11_window_get_type", "gdk_x11_get_server_time", "gdk_x11_window_set_user_time"} {
			if _, err := purego.Dlsym(gdk, name); err != nil {
				return // GDK built without X11
			}
		}
		purego.RegisterLibFunc(&present.gdkWindow, gtk, "gtk_widget_get_window")
		purego.RegisterLibFunc(&present.withTime, gtk, "gtk_window_present_with_time")
		purego.RegisterLibFunc(&present.x11Type, gdk, "gdk_x11_window_get_type")
		purego.RegisterLibFunc(&present.serverTime, gdk, "gdk_x11_get_server_time")
		purego.RegisterLibFunc(&present.setUserTime, gdk, "gdk_x11_window_set_user_time")
		purego.RegisterLibFunc(&present.isA, gobject, "g_type_check_instance_is_a")
		present.ok = true
	})
	if !present.ok || gtkWindow == 0 {
		return false
	}
	win := present.gdkWindow(gtkWindow)
	if win == 0 || !present.isA(win, present.x11Type()) {
		return false
	}
	t := present.serverTime(win)
	present.setUserTime(win, t)
	present.withTime(gtkWindow, t)
	return true
}
