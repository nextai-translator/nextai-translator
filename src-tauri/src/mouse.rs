use crate::{config, permissions::Feature, utils, windows, APP_HANDLE};
use std::{
    cell::RefCell,
    sync::atomic::{AtomicUsize, Ordering},
    time::Instant,
};
use tauri::Manager;

// Main-thread ownership lets us remove the OS hook itself on disable.
// A generation also invalidates outstanding selection reads.
thread_local! {
    static HOOK: RefCell<Option<platform::Hook>> = const { RefCell::new(None) };
    static GESTURE: RefCell<Gesture> = RefCell::new(Gesture::default());
}
static GENERATION: AtomicUsize = AtomicUsize::new(0);

pub fn enabled(config: &config::Config) -> bool {
    !cfg!(target_os = "linux") && config.always_show_icons == Some(true)
}

fn wanted() -> bool {
    config::get_config().is_ok_and(|c| enabled(&c)) && Feature::Selection.granted()
}

pub fn refresh() {
    if !wanted() {
        stop();
        return;
    }
    HOOK.with_borrow_mut(|slot| {
        if slot.is_none() {
            *slot = platform::Hook::install();
            if slot.is_none() {
                eprintln!("Could not install selection mouse listener");
            }
        }
    });
}

pub fn stop() {
    if HOOK.with_borrow_mut(Option::take).is_some() {
        GENERATION.fetch_add(1, Ordering::SeqCst);
        GESTURE.replace(Gesture::default());
        windows::close_thumb();
    }
}

#[derive(Default)]
struct Gesture {
    press: Option<(Instant, i32, i32)>,
    release: Option<(Instant, i32, i32)>,
    text: String,
}

// Never unwind across a native mouse callback (#2019).
fn left_button(down: bool) {
    let _ = std::panic::catch_unwind(|| handle_button(down));
}

fn handle_button(down: bool) {
    let Ok((x, y)) = windows::get_mouse_location() else {
        return;
    };
    let now = Instant::now();
    if down {
        GESTURE.with_borrow_mut(|g| g.press = Some((now, x, y)));
        return;
    }
    let generation = GENERATION.fetch_add(1, Ordering::SeqCst) + 1;
    let (selected, text) = GESTURE.with_borrow_mut(|g| {
        let distance = |a, b| (f64::from(x) - f64::from(a)).hypot(f64::from(y) - f64::from(b));
        let drag = g
            .press
            .take()
            .is_some_and(|(t, a, b)| t.elapsed().as_millis() > 300 && distance(a, b) > 20.);
        let double = g
            .release
            .replace((now, x, y))
            .is_some_and(|(t, a, b)| t.elapsed().as_millis() < 700 && distance(a, b) < 10.);
        (drag || double, std::mem::take(&mut g.text))
    });
    if !text.is_empty() {
        let clicked = on_thumb(x, y);
        windows::close_thumb();
        if clicked {
            if config::get_config()
                .ok()
                .and_then(|c| c.use_compact_lookup)
                .unwrap_or(false)
            {
                let window = windows::show_inline_lookup_window(false, true, false);
                utils::send_text(text);
                let _ = window.set_focus();
            } else {
                crate::insertion::remember_active_window();
                let window = windows::show_translator_window(false, true, false);
                utils::send_text(text);
                let _ = window.set_focus();
            }
            return;
        }
    }
    if !selected {
        return;
    }
    #[cfg(target_os = "windows")]
    let gesture_window = utils::foreground_window_id();
    std::thread::spawn(move || {
        static READING: parking_lot::Mutex<()> = parking_lot::Mutex::new(());
        let Some(_guard) = READING.try_lock() else {
            return;
        };
        if generation != GENERATION.load(Ordering::SeqCst) || !wanted() {
            return;
        }
        #[cfg(target_os = "macos")]
        if !utils::is_valid_selected_frame().unwrap_or(false) {
            return;
        }
        if generation != GENERATION.load(Ordering::SeqCst) {
            return;
        }
        // A simulated Ctrl+C must not interrupt a console or land in a
        // different window opened by a double click (#2017).
        #[cfg(target_os = "windows")]
        if !utils::can_send_copy_shortcut_to(gesture_window) {
            return;
        }
        let text = utils::selected_text();
        if text.is_empty() {
            return;
        }
        if let Some(app) = APP_HANDLE.get() {
            let _ = app.run_on_main_thread(move || {
                if generation == GENERATION.load(Ordering::SeqCst) && wanted() {
                    GESTURE.with_borrow_mut(|g| g.text = text);
                    windows::show_thumb(x, y);
                }
            });
        }
    });
}

fn on_thumb(x: i32, y: i32) -> bool {
    let Some(window) = APP_HANDLE
        .get()
        .and_then(|a| a.get_webview_window(windows::THUMB_WIN_NAME))
    else {
        return false;
    };
    let (Ok(pos), Ok(size)) = (window.outer_position(), window.outer_size()) else {
        return false;
    };
    let scale = if cfg!(target_os = "macos") {
        window.scale_factor().unwrap_or(1.)
    } else {
        1.
    };
    let pos = pos.to_logical::<i32>(scale);
    let size = size.to_logical::<i32>(scale);
    (pos.x..=pos.x + size.width).contains(&x) && (pos.y..=pos.y + size.height).contains(&y)
}

#[cfg(target_os = "macos")]
mod platform {
    use core_foundation::{
        base::TCFType,
        mach_port::CFMachPortInvalidate,
        runloop::{kCFRunLoopCommonModes, CFRunLoop, CFRunLoopSource},
    };
    use core_graphics::event::{
        CGEventTap, CGEventTapLocation, CGEventTapOptions, CGEventTapPlacement, CGEventType,
    };
    pub struct Hook(CGEventTap<'static>, CFRunLoopSource);

    impl Hook {
        pub fn install() -> Option<Self> {
            use CGEventType::{LeftMouseDown, LeftMouseUp};
            let tap = CGEventTap::new(
                CGEventTapLocation::Session,
                CGEventTapPlacement::TailAppendEventTap,
                CGEventTapOptions::ListenOnly,
                vec![LeftMouseDown, LeftMouseUp],
                |_, kind, _| {
                    match kind {
                        LeftMouseDown => super::left_button(true),
                        LeftMouseUp => super::left_button(false),
                        _ => {}
                    }
                    None
                },
            )
            .ok()?;
            let source = tap.mach_port.create_runloop_source(0).ok()?;
            CFRunLoop::get_main().add_source(&source, unsafe { kCFRunLoopCommonModes });
            tap.enable();
            Some(Self(tap, source))
        }
    }

    impl Drop for Hook {
        fn drop(&mut self) {
            unsafe {
                CFRunLoop::get_main().remove_source(&self.1, kCFRunLoopCommonModes);
                CFMachPortInvalidate(self.0.mach_port.as_concrete_TypeRef());
            }
        }
    }
}

#[cfg(target_os = "windows")]
mod platform {
    use windows::Win32::{
        Foundation::{LPARAM, LRESULT, WPARAM},
        UI::WindowsAndMessaging::*,
    };
    pub struct Hook(HHOOK);
    unsafe extern "system" fn handle(code: i32, w: WPARAM, l: LPARAM) -> LRESULT {
        if code >= 0 {
            match w.0 as u32 {
                WM_LBUTTONDOWN => super::left_button(true),
                WM_LBUTTONUP => super::left_button(false),
                _ => {}
            }
        }
        CallNextHookEx(None, code, w, l)
    }
    impl Hook {
        pub fn install() -> Option<Self> {
            unsafe {
                SetWindowsHookExW(WH_MOUSE_LL, Some(handle), None, 0)
                    .ok()
                    .map(Self)
            }
        }
    }
    impl Drop for Hook {
        fn drop(&mut self) {
            unsafe {
                let _ = UnhookWindowsHookEx(self.0);
            }
        }
    }
}

#[cfg(target_os = "linux")]
mod platform {
    pub struct Hook;
    impl Hook {
        pub fn install() -> Option<Self> {
            None
        }
    }
}
