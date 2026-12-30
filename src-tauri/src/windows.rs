use crate::config;
use crate::insertion::remember_active_window;
use crate::utils;
use crate::UpdateResult;
use crate::ALWAYS_ON_TOP;
use crate::APP_HANDLE;
use active_win_pos_rs::get_active_window;
#[cfg(target_os = "macos")]
use cocoa::appkit::NSWindow;
use debug_print::debug_println;
use enigo::*;
use get_selected_text::get_selected_text;
use mouse_position::mouse_position::Mouse;
use serde_json::json;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;
use tauri::{Emitter, Listener, LogicalPosition, Manager, PhysicalPosition, PhysicalSize};
use tauri_plugin_updater::UpdaterExt;
use tauri_specta::Event;
use tokio::time::sleep;

pub const TRANSLATOR_WIN_NAME: &str = "translator";
pub const SETTINGS_WIN_NAME: &str = "settings";
pub const ACTION_MANAGER_WIN_NAME: &str = "action_manager";
pub const UPDATER_WIN_NAME: &str = "updater";
pub const THUMB_WIN_NAME: &str = "thumb";
pub const HISTORY_WIN_NAME: &str = "history";
pub const INLINE_LOOKUP_WIN_NAME: &str = "inline_lookup";
pub const QUICK_TRANSLATOR_WIN_NAME: &str = "quick_translator";
pub const WRITING_INDICATOR_WIN_NAME: &str = "writing_indicator";
#[cfg(any(target_os = "windows", target_os = "macos"))]
pub const SCREENSHOT_WIN_NAME: &str = "screenshot";

fn get_dummy_window() -> tauri::WebviewWindow {
    let app_handle = APP_HANDLE.get().unwrap();
    match app_handle.get_webview_window("dummy") {
        Some(window) => {
            debug_println!("Dummy window found!");
            window
        }
        None => {
            debug_println!("Create dummy window!");
            checked_build(
                tauri::WebviewWindowBuilder::new(
                    app_handle,
                    "dummy",
                    tauri::WebviewUrl::App("src/tauri/dummy.html".into()),
                )
                .title("Dummy")
                .visible(false),
            )
        }
    }
}

pub fn get_current_monitor() -> tauri::Monitor {
    let window = get_dummy_window();
    let (mouse_logical_x, mouse_logical_y): (i32, i32) = get_mouse_location().unwrap();
    let scale_factor = window.scale_factor().unwrap_or(1.0);
    let mut mouse_physical_position = PhysicalPosition::new(mouse_logical_x, mouse_logical_y);
    if cfg!(target_os = "macos") {
        mouse_physical_position =
            LogicalPosition::new(mouse_logical_x as f64, mouse_logical_y as f64)
                .to_physical(scale_factor);
    }
    window
        .available_monitors()
        .map(|monitors| {
            monitors
                .iter()
                .find(|monitor| {
                    let monitor_physical_size = monitor.size();
                    let monitor_physical_position = monitor.position();
                    mouse_physical_position.x >= monitor_physical_position.x
                        && mouse_physical_position.x
                            <= monitor_physical_position.x + (monitor_physical_size.width as i32)
                        && mouse_physical_position.y >= monitor_physical_position.y
                        && mouse_physical_position.y
                            <= monitor_physical_position.y + (monitor_physical_size.height as i32)
                })
                .cloned()
        })
        .unwrap_or_else(|e| {
            eprintln!("Error get available monitors: {}", e);
            None
        })
        .or_else(|| window.current_monitor().unwrap())
        .or_else(|| window.primary_monitor().unwrap())
        .expect("No current monitor found")
}

pub fn get_mouse_location() -> Result<(i32, i32), String> {
    let position = Mouse::get_mouse_position();
    match position {
        Mouse::Position { x, y } => Ok((x, y)),
        Mouse::Error => Err("Error getting mouse position".to_string()),
    }
}

pub fn set_translator_window_always_on_top() -> bool {
    let handle = APP_HANDLE.get().unwrap();
    if let Some(window) = handle.get_webview_window(TRANSLATOR_WIN_NAME) {
        let always_on_top = ALWAYS_ON_TOP.load(Ordering::Acquire);

        if !always_on_top {
            window.set_always_on_top(true).unwrap();
            ALWAYS_ON_TOP.store(true, Ordering::Release);
        } else {
            window.set_always_on_top(false).unwrap();
            ALWAYS_ON_TOP.store(false, Ordering::Release);
        }
        ALWAYS_ON_TOP.load(Ordering::Acquire)
    } else {
        false
    }
}

#[tauri::command]
#[specta::specta]
pub fn get_translator_window_always_on_top() -> bool {
    ALWAYS_ON_TOP.load(Ordering::Acquire)
}

#[tauri::command]
#[specta::specta]
pub async fn show_translator_window_with_selected_text_command() {
    remember_active_window();
    let config = config::get_config().ok();
    let restore_previous_position = config
        .as_ref()
        .and_then(|conf| conf.restore_previous_position)
        .unwrap_or(false);
    let read_selected_text = || -> String {
        match get_selected_text() {
            Ok(text) => text,
            Err(e) => {
                eprintln!("Error getting selected text natively: {}", e);
                String::new()
            }
        }
    };

    let selected_text = read_selected_text();

    // Show the translator window only after we've captured the current selection.
    let window = show_translator_window(false, true, true);

    if !selected_text.trim().is_empty() {
        utils::send_text(selected_text);
    }

    if !restore_previous_position {
        position_translator_window_to_cursor(&window);
    }
    focus_translator_window(&window);
    utils::show();
}

fn is_translator_foreground() -> bool {
    match get_active_window() {
        Ok(window) => window.process_id == std::process::id() as u64,
        Err(_) => false,
    }
}

pub fn do_hide_translator_window() {
    if let Some(handle) = APP_HANDLE.get() {
        match handle.get_webview_window(TRANSLATOR_WIN_NAME) {
            Some(window) => {
                flush_translator_window_position();
                #[cfg(not(target_os = "macos"))]
                {
                    window.hide().unwrap();
                }
                #[cfg(target_os = "macos")]
                {
                    tauri::AppHandle::hide(&handle).unwrap();
                    window.hide().unwrap();
                }
            }
            None => {}
        }
    }
}

#[tauri::command]
#[specta::specta]
pub async fn hide_translator_window() {
    do_hide_translator_window();
}

pub fn delete_thumb() {
    match APP_HANDLE.get() {
        Some(handle) => match handle.get_webview_window(THUMB_WIN_NAME) {
            Some(window) => {
                window.close().unwrap();
            }
            None => {}
        },
        None => {}
    }
}

pub fn close_thumb() {
    match APP_HANDLE.get() {
        Some(handle) => match handle.get_webview_window(THUMB_WIN_NAME) {
            Some(window) => {
                window
                    .set_position(LogicalPosition::new(-100.0, -100.0))
                    .unwrap();
                window.set_always_on_top(false).unwrap();
                window.hide().unwrap();
            }
            None => {}
        },
        None => {}
    }
}

pub fn show_thumb(x: i32, y: i32) {
    let window = get_thumb_window(x, y);
    window.show().unwrap();
    nudge_webview_visibility(&window);
}

pub fn get_thumb_window(x: i32, y: i32) -> tauri::WebviewWindow {
    let handle = APP_HANDLE.get().unwrap();
    let position_offset = 7.0 as f64;
    let window = match handle.get_webview_window(THUMB_WIN_NAME) {
        Some(window) => {
            debug_println!("Thumb window already exists");
            window.unminimize().unwrap();
            window.set_always_on_top(true).unwrap();
            window
        }
        None => {
            debug_println!("Thumb window does not exist");
            #[cfg_attr(not(target_os = "windows"), allow(unused_mut))]
            let mut builder = tauri::WebviewWindowBuilder::new(
                handle,
                THUMB_WIN_NAME,
                tauri::WebviewUrl::App("src/tauri/index.html".into()),
            )
            .fullscreen(false)
            .focused(false)
            .inner_size(20.0, 20.0)
            .min_inner_size(20.0, 20.0)
            .max_inner_size(20.0, 20.0)
            .visible(false)
            .resizable(false)
            .skip_taskbar(true)
            .minimizable(false)
            .maximizable(false)
            .closable(false)
            .decorations(false);

            #[cfg(target_os = "windows")]
            {
                builder = builder.shadow(false);
            }

            let window = checked_build(builder);
            #[cfg(target_os = "windows")]
            {
                // use SetWindowLongPtrW in tao page to disable minimize, maximize and close buttons
                use windows::Win32::UI::WindowsAndMessaging::{
                    SetWindowLongPtrW, GWL_STYLE, WS_POPUP,
                };
                // Tauri's hwnd() comes from its own `windows` version, which may differ from ours.
                let hwnd = windows::Win32::Foundation::HWND(window.hwnd().unwrap().0);
                unsafe {
                    // let mut style = GetWindowLongPtrW(hwnd, GWL_STYLE);
                    // style = style & !(0x00020000 | 0x00010000 | 0x00080000); // WS_MINIMIZEBOX | WS_MAXIMIZEBOX | WS_SYSMENU
                    let style: u32 = WS_POPUP.0;
                    SetWindowLongPtrW(hwnd, GWL_STYLE, style as isize);
                }
                window
                    .set_size(tauri::LogicalSize {
                        width: 20.0,
                        height: 20.0,
                    })
                    .unwrap();
            }
            post_process_window(&window);

            window.unminimize().unwrap();
            window.set_always_on_top(true).unwrap();

            window
        }
    };

    if cfg!(target_os = "macos") {
        window
            .set_position(LogicalPosition::new(
                x as f64 + position_offset,
                y as f64 + position_offset,
            ))
            .unwrap();
    } else {
        window
            .set_position(PhysicalPosition::new(
                x as f64 + position_offset,
                y as f64 + position_offset,
            ))
            .unwrap();
    }

    window
}

pub fn post_process_window<R: tauri::Runtime>(window: &tauri::WebviewWindow<R>) {
    window.set_visible_on_all_workspaces(true).unwrap();

    let _ = window.current_monitor();

    #[cfg(target_os = "macos")]
    {
        use cocoa::appkit::NSWindowCollectionBehavior;
        use cocoa::base::id;

        let ns_win = window.ns_window().unwrap() as id;

        unsafe {
            // Disable the automatic creation of "Show Tab Bar" etc menu items on macOS
            NSWindow::setAllowsAutomaticWindowTabbing_(ns_win, cocoa::base::NO);

            let mut collection_behavior = ns_win.collectionBehavior();
            collection_behavior |=
                NSWindowCollectionBehavior::NSWindowCollectionBehaviorCanJoinAllSpaces;

            ns_win.setCollectionBehavior_(collection_behavior);
        }
    }
}

/// Tauri/wry never propagate native window visibility to the WebView2
/// controller on Windows: a window created with `.visible(false)` — or hidden
/// later via `window.hide()` — keeps `ICoreWebView2Controller.IsVisible ==
/// TRUE`, so its renderer keeps compositing frames. For the transparent,
/// always-alive panel windows (Quick Translator, writing indicator) that
/// meant constant WebView2 CPU usage while the app sat idle in the tray
/// (#1883, #1886). Explicitly sync the controller whenever those panels are
/// created hidden, shown, or hidden again.
#[cfg(target_os = "windows")]
pub fn set_webview_visibility(window: &tauri::WebviewWindow, visible: bool) {
    let _ = window.with_webview(move |webview| unsafe {
        let _ = webview.controller().SetIsVisible(visible);
    });
}

#[cfg(not(target_os = "windows"))]
pub fn set_webview_visibility(_window: &tauri::WebviewWindow, _visible: bool) {}

// A broken WebView2 Runtime (Windows' registry says it is installed but its
// files are gone, so its own installer refuses to repair it - see discussion
// #1907) used to surface as an unwrap panic on the first webview build: the
// window frame flashed and the process aborted with 0xc0000409 before any UI
// existed, at every launch, across reinstalls. Explain and point at the
// repair download instead.
#[cfg(target_os = "windows")]
pub fn show_webview2_broken_dialog(detail: &str) {
    use windows::core::PCWSTR;
    use windows::Win32::UI::WindowsAndMessaging::{
        MessageBoxW, IDOK, MB_ICONERROR, MB_OKCANCEL, MB_SETFOREGROUND,
    };

    let encode = |s: &str| {
        s.encode_utf16()
            .chain(std::iter::once(0))
            .collect::<Vec<u16>>()
    };
    let text = encode(&format!(
        "NextAI Translator cannot start because the Microsoft Edge WebView2 Runtime on this computer is missing or broken.\n\nClick OK to open the WebView2 download page, run the installer as administrator, then start NextAI Translator again.\n\nTechnical detail: {detail}"
    ));
    let caption = encode("NextAI Translator");
    let pressed = unsafe {
        MessageBoxW(
            None,
            PCWSTR(text.as_ptr()),
            PCWSTR(caption.as_ptr()),
            MB_OKCANCEL | MB_ICONERROR | MB_SETFOREGROUND,
        )
    };
    if pressed == IDOK {
        let _ = std::process::Command::new("rundll32")
            .args([
                "url.dll,FileProtocolHandler",
                "https://developer.microsoft.com/microsoft-edge/webview2/",
            ])
            .spawn();
    }
}

fn handle_webview_build_failure(e: &tauri::Error) -> ! {
    #[cfg(target_os = "windows")]
    {
        show_webview2_broken_dialog(&e.to_string());
        std::process::exit(1);
    }
    #[cfg(not(target_os = "windows"))]
    panic!("failed to create webview window: {e}");
}

pub fn checked_build<R: tauri::Runtime, M: tauri::Manager<R>>(
    builder: tauri::WebviewWindowBuilder<'_, R, M>,
) -> tauri::WebviewWindow<R> {
    match builder.build() {
        Ok(window) => window,
        Err(e) => handle_webview_build_failure(&e),
    }
}

/// Low enough for the translator window to fit, and stay resizable, on a short or highly scaled
/// screen (#1984).
const TRANSLATOR_MIN_HEIGHT: f64 = 400.0;

/// Shrinks a window that is taller or wider than its monitor's work area, so that no edge sits
/// under the taskbar or off the screen, where it could not be dragged (#1984).
fn fit_window_to_work_area<R: tauri::Runtime>(window: &tauri::WebviewWindow<R>) {
    let Ok(Some(monitor)) = window.current_monitor() else {
        return;
    };
    let (Ok(outer), Ok(inner)) = (window.outer_size(), window.inner_size()) else {
        return;
    };
    let work_area = monitor.work_area().size;
    let frame_width = outer.width.saturating_sub(inner.width);
    let frame_height = outer.height.saturating_sub(inner.height);
    let width = inner.width.min(work_area.width.saturating_sub(frame_width));
    let height = inner
        .height
        .min(work_area.height.saturating_sub(frame_height));
    if (width, height) != (inner.width, inner.height) {
        if let Err(e) = window.set_size(PhysicalSize::new(width, height)) {
            eprintln!("Error fitting the window to the screen: {}", e);
        }
    }
}

pub fn build_window<'a, R: tauri::Runtime, M: tauri::Manager<R>>(
    builder: tauri::WebviewWindowBuilder<'a, R, M>,
) -> tauri::WebviewWindow<R> {
    #[cfg(target_os = "macos")]
    {
        let window = checked_build(
            builder
                .title_bar_style(tauri::TitleBarStyle::Overlay)
                .hidden_title(true)
                .transparent(true),
        );

        post_process_window(&window);

        window
    }

    #[cfg(not(target_os = "macos"))]
    {
        let window = checked_build(builder.transparent(true).decorations(true));

        post_process_window(&window);

        window
    }
}

#[tauri::command]
#[specta::specta]
pub async fn show_translator_window_command() {
    remember_active_window();
    show_translator_window(false, false, true);
}

/// WKWebView tracks page visibility from view/window state; after a
/// hide() -> show() cycle this can desync, leaving the page believing it
/// is hidden (rendering paused, timers throttled, process eventually
/// suspended) while the window is visibly on screen - the UI then looks
/// frozen. Toggling the view's hidden flag forces WebKit to re-evaluate.
///
/// Hiding the first responder hands first-responder status to its next
/// valid key view, and the webview has none, so the window itself is left
/// as first responder and unhiding does not give it back. Keystrokes then
/// stop reaching the page: the input looks focused but typing does nothing
/// until the user clicks it (#1915). Hand first responder back afterwards.
#[cfg(target_os = "macos")]
pub fn nudge_webview_visibility(window: &tauri::WebviewWindow) {
    let _ = window.with_webview(|webview| unsafe {
        use cocoa::base::{id, nil, BOOL, NO, YES};
        use objc::{msg_send, sel, sel_impl};
        let wv = webview.inner() as id;
        let _: () = msg_send![wv, setHidden: YES];
        let _: () = msg_send![wv, setHidden: NO];
        let ns_window: id = msg_send![wv, window];
        if ns_window != nil {
            let first_responder: id = msg_send![ns_window, firstResponder];
            if first_responder == nil || first_responder == ns_window {
                let _: BOOL = msg_send![ns_window, makeFirstResponder: wv];
            }
        }
    });
}

#[cfg(not(target_os = "macos"))]
pub fn nudge_webview_visibility(_window: &tauri::WebviewWindow) {}

/// Self-healing hook for the page-side visibility watchdog: when a page
/// believes it is hidden but its window is actually (at least partially)
/// visible on screen, force WebKit to re-evaluate. WebKit's own recovery
/// notification is unreliable after occlusion/raise cycles, which left
/// pages permanently throttled (frozen rendering, crawling async work)
/// while sitting right in front of the user.
#[tauri::command]
#[specta::specta]
pub fn recover_webview_visibility(window: tauri::WebviewWindow) {
    #[cfg(target_os = "macos")]
    {
        let w = window.clone();
        let _ = window.run_on_main_thread(move || {
            use cocoa::base::id;
            use objc::{msg_send, sel, sel_impl};
            const NS_WINDOW_OCCLUSION_STATE_VISIBLE: u64 = 1 << 1;
            if let Ok(ns_win) = w.ns_window() {
                let occlusion: u64 = unsafe { msg_send![ns_win as id, occlusionState] };
                if occlusion & NS_WINDOW_OCCLUSION_STATE_VISIBLE == 0 {
                    // The window really is fully occluded or hidden; the
                    // page's hidden state is correct.
                    return;
                }
            }
            nudge_webview_visibility(&w);
        });
    }
    #[cfg(not(target_os = "macos"))]
    {
        let _ = window;
    }
}

pub fn show_translator_window(
    center: bool,
    to_mouse_position: bool,
    set_focus: bool,
) -> tauri::WebviewWindow {
    let window = get_translator_window(center, to_mouse_position, set_focus);
    window.show().unwrap();
    nudge_webview_visibility(&window);
    if set_focus {
        // An accessory app cannot reliably raise its windows above other
        // apps' windows on macOS 14+ (cooperative activation may be
        // refused), so a summoned window could stay buried under the window
        // stack - looking frozen. Temporarily float it to guarantee it
        // surfaces, then restore the user's pin preference.
        let _ = window.set_always_on_top(true);
        if !ALWAYS_ON_TOP.load(Ordering::Acquire) {
            let w = window.clone();
            std::thread::spawn(move || {
                std::thread::sleep(Duration::from_millis(1500));
                if !ALWAYS_ON_TOP.load(Ordering::Acquire) {
                    let _ = w.set_always_on_top(false);
                }
            });
        }
    }
    // On macOS 14+, cooperative activation can silently refuse to activate
    // an accessory app: the window is on screen but never becomes key, so
    // every click and keystroke goes nowhere and the UI appears frozen.
    // Explicitly activate the app and make the window key.
    #[cfg(target_os = "macos")]
    if set_focus {
        let w = window.clone();
        let _ = window.run_on_main_thread(move || unsafe {
            use cocoa::appkit::NSApp;
            use cocoa::base::{id, nil, YES};
            use objc::{msg_send, sel, sel_impl};

            let app: id = NSApp();
            // The modern cooperative request first, then the legacy forced
            // variant as a fallback for systems where cooperation is refused.
            let _: () = msg_send![app, activate];
            let _: () = msg_send![app, activateIgnoringOtherApps: YES];
            if let Ok(ns_win) = w.ns_window() {
                let _: () = msg_send![ns_win as id, makeKeyAndOrderFront: nil];
            }
        });
    }
    window
}

fn position_translator_window_to_cursor(window: &tauri::WebviewWindow) {
    let current_monitor = get_current_monitor();
    let mouse_position = get_mouse_location();
    let window_physical_size = window.outer_size();
    if mouse_position.is_err() || window_physical_size.is_err() {
        return;
    }
    let (mouse_logical_x, mouse_logical_y) = mouse_position.unwrap();
    let window_physical_size = window_physical_size.unwrap();
    let scale_factor = window.scale_factor().unwrap_or(1.0);
    let mut mouse_physical_position = PhysicalPosition::new(mouse_logical_x, mouse_logical_y);
    if cfg!(target_os = "macos") {
        mouse_physical_position =
            LogicalPosition::new(mouse_logical_x as f64, mouse_logical_y as f64)
                .to_physical(scale_factor);
    }

    let monitor_physical_size = current_monitor.size();
    let monitor_physical_position = current_monitor.position();

    let mut window_physical_position = mouse_physical_position;
    if window_physical_position.x < monitor_physical_position.x {
        window_physical_position.x = monitor_physical_position.x;
    }
    if window_physical_position.y < monitor_physical_position.y {
        window_physical_position.y = monitor_physical_position.y;
    }
    if window_physical_position.x + (window_physical_size.width as i32)
        > monitor_physical_position.x + (monitor_physical_size.width as i32)
    {
        window_physical_position.x = monitor_physical_position.x
            + (monitor_physical_size.width as i32)
            - (window_physical_size.width as i32);
    }
    if window_physical_position.y + (window_physical_size.height as i32)
        > monitor_physical_position.y + (monitor_physical_size.height as i32)
    {
        window_physical_position.y = monitor_physical_position.y
            + (monitor_physical_size.height as i32)
            - (window_physical_size.height as i32);
    }

    if let Err(e) = window.set_position(window_physical_position) {
        eprintln!("Error setting translator window position: {}", e);
    }
}

fn focus_translator_window(window: &tauri::WebviewWindow) {
    if let Err(e) = window.unminimize() {
        eprintln!("Error unminimizing translator window: {}", e);
    }

    if let Err(e) = window.set_focus() {
        eprintln!("Error focusing translator window: {}", e);
    }

    let should_restore_on_top = !ALWAYS_ON_TOP.load(Ordering::Acquire);
    if let Err(e) = window.set_always_on_top(true) {
        eprintln!("Error enabling always on top for translator window: {}", e);
        return;
    }

    if should_restore_on_top {
        if let Err(e) = window.set_always_on_top(false) {
            eprintln!(
                "Error disabling temporary always on top for translator window: {}",
                e
            );
        }
    }
}

const TRANSLATOR_POSITION_FILE: &str = "translator-window-position.json";

/// The translator window's latest position and when it got there, waiting to
/// be written to disk.
static PENDING_TRANSLATOR_POSITION: parking_lot::Mutex<
    Option<(PhysicalPosition<i32>, std::time::Instant)>,
> = parking_lot::Mutex::new(None);
static TRANSLATOR_POSITION_SAVER_RUNNING: std::sync::atomic::AtomicBool =
    std::sync::atomic::AtomicBool::new(false);

fn translator_position_path() -> Option<std::path::PathBuf> {
    let dir = APP_HANDLE
        .get()?
        .path()
        .resolve(
            "xyz.yetone.apps.openai-translator",
            tauri::path::BaseDirectory::Config,
        )
        .ok()?;
    Some(dir.join(TRANSLATOR_POSITION_FILE))
}

/// Remembers where the translator window is, so that with "Fixed Position"
/// on it reopens there after the app is quit and started again. A drag sends
/// a stream of moves; the position is written once the window has been still
/// for half a second.
pub fn remember_translator_window_position(position: PhysicalPosition<i32>) {
    *PENDING_TRANSLATOR_POSITION.lock() = Some((position, std::time::Instant::now()));
    if TRANSLATOR_POSITION_SAVER_RUNNING.swap(true, Ordering::AcqRel) {
        return;
    }
    std::thread::spawn(|| {
        let position = loop {
            std::thread::sleep(Duration::from_millis(250));
            let mut pending = PENDING_TRANSLATOR_POSITION.lock();
            match *pending {
                Some((_, moved_at)) if moved_at.elapsed() < Duration::from_millis(500) => {}
                _ => {
                    TRANSLATOR_POSITION_SAVER_RUNNING.store(false, Ordering::Release);
                    break pending.take().map(|(position, _)| position);
                }
            }
        };
        let Some(position) = position else { return };
        // Only where the user put it: Windows moves a minimized window to
        // (-32000, -32000), and moves hidden windows around while displays
        // come and go, e.g. while signing in (#1986).
        let user_placed = APP_HANDLE
            .get()
            .and_then(|handle| handle.get_webview_window(TRANSLATOR_WIN_NAME))
            .map(|window| {
                window.is_visible().unwrap_or(false) && !window.is_minimized().unwrap_or(false)
            })
            .unwrap_or(false);
        if user_placed {
            write_translator_window_position(position);
        }
    });
}

fn write_translator_window_position(position: PhysicalPosition<i32>) {
    if position.x <= -32000 || position.y <= -32000 {
        return;
    }
    let Some(path) = translator_position_path() else {
        return;
    };
    if let Some(dir) = path.parent() {
        let _ = std::fs::create_dir_all(dir);
    }
    let content = json!({ "x": position.x, "y": position.y }).to_string();
    if let Err(e) = std::fs::write(&path, content) {
        eprintln!("Error saving translator window position: {}", e);
    }
}

/// Writes a move that is still waiting out its half second, before the window
/// is hidden and such moves stop counting.
pub fn flush_translator_window_position() {
    let pending = PENDING_TRANSLATOR_POSITION.lock().take();
    if let Some((position, _)) = pending {
        write_translator_window_position(position);
    }
}

/// The saved translator window position, if its title bar would still be on
/// a connected display, moved as needed to bring the whole window inside that
/// display's work area (#1986).
fn saved_translator_window_position(
    window: &tauri::WebviewWindow,
) -> Option<PhysicalPosition<i32>> {
    let content = std::fs::read_to_string(translator_position_path()?).ok()?;
    let value: serde_json::Value = serde_json::from_str(&content).ok()?;
    let x = i32::try_from(value.get("x")?.as_i64()?).ok()?;
    let y = i32::try_from(value.get("y")?.as_i64()?).ok()?;
    let (title_x, title_y) = (x.saturating_add(60), y.saturating_add(10));
    let monitors = window.available_monitors().ok()?;
    let monitor = monitors.iter().find(|monitor| {
        let origin = monitor.position();
        let size = monitor.size();
        title_x >= origin.x
            && title_y >= origin.y
            && title_x < origin.x + size.width as i32
            && title_y < origin.y + size.height as i32
    })?;
    let area = monitor.work_area();
    let size = window.outer_size().ok()?;
    let clamp = |at: i32, length: u32, start: i32, room: u32| {
        // Windows draws a few pixels of invisible resize border around the frame,
        // so a window flush with a screen edge sits slightly past it; leave that be.
        let slack = 8;
        let end = start + room as i32 - length as i32 + slack;
        at.min(end).max(start - slack)
    };
    Some(PhysicalPosition::new(
        clamp(x, size.width, area.position.x, area.size.width),
        clamp(y, size.height, area.position.y, area.size.height),
    ))
}

fn restore_translator_window_position(window: &tauri::WebviewWindow) {
    if let Some(position) = saved_translator_window_position(window) {
        if let Err(e) = window.set_position(position) {
            eprintln!("Error restoring translator window position: {}", e);
        }
    }
}

pub fn get_translator_window(
    center: bool,
    to_mouse_position: bool,
    set_focus: bool,
) -> tauri::WebviewWindow {
    let current_monitor = get_current_monitor();
    let handle = APP_HANDLE.get().unwrap();
    let restore_previous_position = match config::get_config() {
        Ok(config) => config.restore_previous_position.unwrap_or(false),
        Err(e) => {
            eprintln!("Error getting config: {}", e);
            false
        }
    };
    let window = match handle.get_webview_window(TRANSLATOR_WIN_NAME) {
        Some(window) => {
            // The system may have moved the window while it was hidden (#1986).
            if restore_previous_position && !window.is_visible().unwrap_or(true) {
                restore_translator_window_position(&window);
            }
            window.unminimize().unwrap();
            if set_focus {
                window.set_focus().unwrap();
            }
            window
        }
        None => {
            let config = config::get_config_by_app(handle).unwrap();

            let builder = tauri::WebviewWindowBuilder::new(
                handle,
                TRANSLATOR_WIN_NAME,
                tauri::WebviewUrl::App("src/tauri/index.html".into()),
            )
            .title("NextAI Translator")
            .fullscreen(false)
            .inner_size(620.0, 700.0)
            .min_inner_size(540.0, TRANSLATOR_MIN_HEIGHT)
            .resizable(true)
            .skip_taskbar(config.hide_the_icon_in_the_dock.unwrap_or(true))
            .visible(false)
            .focused(false);

            let window = build_window(builder);
            fit_window_to_work_area(&window);
            if restore_previous_position {
                restore_translator_window_position(&window);
            }
            window
        }
    };

    if restore_previous_position {
        debug_println!("Restoring previous position");
        if !cfg!(target_os = "macos") {
            window.unminimize().unwrap();
        }
    } else if to_mouse_position {
        debug_println!("Setting position to mouse position");
        let (mouse_logical_x, mouse_logical_y): (i32, i32) = get_mouse_location().unwrap();
        let window_physical_size = window.outer_size().unwrap();
        let scale_factor = window.scale_factor().unwrap_or(1.0);
        let mut mouse_physical_position = PhysicalPosition::new(mouse_logical_x, mouse_logical_y);
        if cfg!(target_os = "macos") {
            mouse_physical_position =
                LogicalPosition::new(mouse_logical_x as f64, mouse_logical_y as f64)
                    .to_physical(scale_factor);
        }

        // Keep the window inside the work area, so its bottom edge never lands under the taskbar
        // or the Dock, where it could not be dragged (#1984).
        let monitor_physical_size = &current_monitor.work_area().size;
        let monitor_physical_position = &current_monitor.work_area().position;

        let mut window_physical_position = mouse_physical_position;
        if mouse_physical_position.x + (window_physical_size.width as i32)
            > monitor_physical_position.x + (monitor_physical_size.width as i32)
        {
            window_physical_position.x = monitor_physical_position.x
                + (monitor_physical_size.width as i32)
                - (window_physical_size.width as i32);
        }
        if mouse_physical_position.y + (window_physical_size.height as i32)
            > monitor_physical_position.y + (monitor_physical_size.height as i32)
        {
            window_physical_position.y = monitor_physical_position.y
                + (monitor_physical_size.height as i32)
                - (window_physical_size.height as i32);
        }
        if !cfg!(target_os = "macos") {
            window.unminimize().unwrap();
        }
        debug_println!("Mouse physical position: {:?}", mouse_physical_position);
        debug_println!("Monitor physical size: {:?}", monitor_physical_size);
        debug_println!("Monitor physical position: {:?}", monitor_physical_position);
        debug_println!("Window physical size: {:?}", window_physical_size);
        debug_println!("Window physical position: {:?}", window_physical_position);
        window.set_position(window_physical_position).unwrap();
    } else if center {
        if !cfg!(target_os = "macos") {
            window.unminimize().unwrap();
        }
        window.center().unwrap();
    }

    window
}

#[tauri::command]
#[specta::specta]
pub async fn show_action_manager_window() {
    let window = get_action_manager_window();
    window.center().unwrap();
    window.show().unwrap();
    nudge_webview_visibility(&window);
}

pub fn get_action_manager_window() -> tauri::WebviewWindow {
    let handle = APP_HANDLE.get().unwrap();
    let window = match handle.get_webview_window(ACTION_MANAGER_WIN_NAME) {
        Some(window) => {
            window.unminimize().unwrap();
            window.set_focus().unwrap();
            window
        }
        None => {
            let builder = tauri::WebviewWindowBuilder::new(
                handle,
                ACTION_MANAGER_WIN_NAME,
                tauri::WebviewUrl::App("src/tauri/index.html".into()),
            )
            .title("NextAI Translator Action Manager")
            .fullscreen(false)
            .inner_size(700.0, 700.0)
            .min_inner_size(660.0, 600.0)
            .resizable(true)
            .skip_taskbar(true)
            .focused(true);

            return build_window(builder);
        }
    };

    window
}

/// Brings an open window to the front where it already is.
fn raise_window(window: &tauri::WebviewWindow) {
    let _ = window.unminimize();
    let _ = window.show();
    let _ = window.set_focus();
    nudge_webview_visibility(window);
}

/// A new window is built hidden and its page shows it once it has rendered and been put in place,
/// so it never flashes up blank (white) at one spot and then jumps to another (#1997). When the page
/// has shown it, wake its webview as `raise_window` does; should the page never get that far, show
/// the window anyway after a moment.
fn show_when_rendered(window: &tauri::WebviewWindow) {
    let window = window.clone();
    std::thread::spawn(move || {
        let step = std::time::Duration::from_millis(50);
        for _ in 0..60 {
            std::thread::sleep(step);
            match window.is_visible() {
                Ok(true) => {
                    nudge_webview_visibility(&window);
                    return;
                }
                Ok(false) => {}
                // The window was closed before it was shown.
                Err(_) => return,
            }
        }
        raise_window(&window);
    });
}

#[tauri::command]
#[specta::specta]
pub async fn show_history_window() {
    let handle = APP_HANDLE.get().unwrap();
    if let Some(window) = handle.get_webview_window(HISTORY_WIN_NAME) {
        raise_window(&window);
        return;
    }
    let builder = tauri::WebviewWindowBuilder::new(
        handle,
        HISTORY_WIN_NAME,
        tauri::WebviewUrl::App("src/tauri/index.html".into()),
    )
    .title("NextAI Translator History")
    .fullscreen(false)
    .inner_size(760.0, 720.0)
    .min_inner_size(660.0, 600.0)
    .resizable(true)
    .skip_taskbar(true)
    .visible(false)
    .focused(true);
    // The page restores the size and place it was last left at, then shows it.
    let window = build_window(builder);
    show_when_rendered(&window);
}

pub fn show_settings_window() {
    let handle = APP_HANDLE.get().unwrap();
    if let Some(window) = handle.get_webview_window(SETTINGS_WIN_NAME) {
        raise_window(&window);
        return;
    }
    let builder = tauri::WebviewWindowBuilder::new(
        handle,
        SETTINGS_WIN_NAME,
        tauri::WebviewUrl::App("src/tauri/index.html".into()),
    )
    .title("NextAI Translator Settings")
    .fullscreen(false)
    .inner_size(660.0, 800.0)
    .min_inner_size(660.0, 600.0)
    .resizable(true)
    .skip_taskbar(true)
    .visible(false)
    .focused(true);
    let window = build_window(builder);
    let _ = window.center();
    show_when_rendered(&window);
}

#[derive(serde::Serialize, serde::Deserialize, Debug, Clone, specta::Type, tauri_specta::Event)]
pub struct CheckUpdateResultEvent(UpdateResult);

#[derive(serde::Serialize, serde::Deserialize, Debug, Clone, specta::Type, tauri_specta::Event)]
pub struct CheckUpdateEvent;

#[tauri::command]
#[specta::specta]
pub fn show_updater_window() {
    let window = get_updater_window();
    window.center().unwrap();
    window.show().unwrap();
    nudge_webview_visibility(&window);

    let handle = APP_HANDLE.get().unwrap();
    CheckUpdateEvent::listen(handle, move |event| {
        let window_clone = window.clone();
        tauri::async_runtime::spawn(async move {
            let builder = handle.updater_builder();
            let updater = builder.build().unwrap();

            match updater.check().await {
                Ok(Some(update)) => {
                    CheckUpdateResultEvent(UpdateResult {
                        version: update.version,
                        current_version: update.current_version,
                        body: update.body,
                    })
                    .emit(handle)
                    .unwrap();
                }
                Ok(None) => {
                    handle
                        .emit(
                            "update_result",
                            json!({
                                "result": None::<UpdateResult>
                            }),
                        )
                        .unwrap();
                }
                Err(_) => {}
            }
            window_clone.unlisten(event.id)
        });
    });
}

pub fn get_updater_window() -> tauri::WebviewWindow {
    let handle = APP_HANDLE.get().unwrap();
    let window = match handle.get_webview_window(UPDATER_WIN_NAME) {
        Some(window) => {
            window.unminimize().unwrap();
            window.set_focus().unwrap();
            window
        }
        None => {
            let builder = tauri::WebviewWindowBuilder::new(
                handle,
                UPDATER_WIN_NAME,
                tauri::WebviewUrl::App("src/tauri/index.html".into()),
            )
            .title("NextAI Translator Updater")
            .fullscreen(false)
            .inner_size(500.0, 500.0)
            .min_inner_size(200.0, 200.0)
            .resizable(true)
            .skip_taskbar(true)
            .focused(true);

            return build_window(builder);
        }
    };

    window
}

pub fn get_inline_lookup_window() -> tauri::WebviewWindow {
    let handle = APP_HANDLE.get().unwrap();
    let window = match handle.get_webview_window(INLINE_LOOKUP_WIN_NAME) {
        Some(window) => {
            window.unminimize().unwrap();
            window
        }
        None => {
            #[cfg_attr(not(target_os = "windows"), allow(unused_mut))]
            let mut builder = tauri::WebviewWindowBuilder::new(
                handle,
                INLINE_LOOKUP_WIN_NAME,
                tauri::WebviewUrl::App("src/tauri/index.html".into()),
            )
            .title("")
            .fullscreen(false)
            .inner_size(240.0, 60.0)
            .min_inner_size(180.0, 48.0)
            .max_inner_size(500.0, 400.0)
            .visible(false)
            .resizable(true)
            .skip_taskbar(true)
            .minimizable(false)
            .maximizable(false)
            .closable(false)
            .decorations(false)
            .shadow(true);

            let window = checked_build(builder);
            post_process_window(&window);

            window
        }
    };

    window
}

pub fn show_inline_lookup_window(
    _center: bool,
    to_mouse_position: bool,
    _set_focus: bool,
) -> tauri::WebviewWindow {
    let window = get_inline_lookup_window();
    let keep_position =
        window.is_visible().unwrap_or(false) && window.is_always_on_top().unwrap_or(false);
    if to_mouse_position && !keep_position {
        let (mouse_logical_x, mouse_logical_y): (i32, i32) = get_mouse_location().unwrap();
        let scale_factor = window.scale_factor().unwrap_or(1.0);
        let current_monitor = get_current_monitor();
        let monitor_physical_size = current_monitor.size();
        let monitor_physical_position = current_monitor.position();
        let window_physical_size = window.outer_size().unwrap_or_default();

        let mut mouse_physical_position = PhysicalPosition::new(mouse_logical_x, mouse_logical_y);
        if cfg!(target_os = "macos") {
            mouse_physical_position =
                LogicalPosition::new(mouse_logical_x as f64, mouse_logical_y as f64)
                    .to_physical(scale_factor);
        }

        let mut window_physical_position = mouse_physical_position;

        // Horizontal: clamp to right edge
        if window_physical_position.x + (window_physical_size.width as i32)
            > monitor_physical_position.x + (monitor_physical_size.width as i32)
        {
            window_physical_position.x = monitor_physical_position.x
                + (monitor_physical_size.width as i32)
                - (window_physical_size.width as i32);
        }

        // Vertical: screen divided into 6 zones
        // Flip above if bottom crosses 5/6 line, flip below if top crosses 1/6 line
        let h = monitor_physical_size.height as i32;
        let top_edge = monitor_physical_position.y;
        let zone_1_6 = top_edge + h / 6;
        let zone_5_6 = top_edge + h * 5 / 6;

        // Default: place below mouse with small gap
        let gap = 8i32;
        window_physical_position.y = mouse_physical_position.y + gap;
        let would_be_bottom = window_physical_position.y + (window_physical_size.height as i32);
        if would_be_bottom > zone_5_6 {
            // Flip above mouse with gap
            let above_y = mouse_physical_position.y - (window_physical_size.height as i32) - gap;
            if above_y >= zone_1_6 {
                window_physical_position.y = above_y;
            } else {
                window_physical_position.y = zone_1_6;
            }
        }
        let _ = window.set_position(window_physical_position);
    }
    window.show().unwrap();
    nudge_webview_visibility(&window);
    window
}

pub fn close_inline_lookup_window() {
    if let Some(handle) = APP_HANDLE.get() {
        if let Some(window) = handle.get_webview_window(INLINE_LOOKUP_WIN_NAME) {
            let _ = window.set_always_on_top(false);
            let _ = window.hide();
        }
    }
}

#[tauri::command]
#[specta::specta]
pub async fn hide_inline_lookup_window() {
    close_inline_lookup_window();
}

#[tauri::command]
#[specta::specta]
pub async fn show_inline_lookup_window_command() {
    show_inline_lookup_window(false, true, true);
}

#[cfg(any(target_os = "windows", target_os = "macos"))]
pub fn show_screenshot_window() {
    // A leftover window from a failed run has already consumed its one-shot
    // capture flow; reusing it silently does nothing (#1872), so always
    // start from a fresh window.
    let handle = APP_HANDLE.get().unwrap();
    if let Some(window) = handle.get_webview_window(SCREENSHOT_WIN_NAME) {
        let _ = window.destroy();
    }
    let _ = get_screenshot_window();
}

#[cfg(any(target_os = "windows", target_os = "macos"))]
pub fn get_screenshot_window() -> tauri::WebviewWindow {
    let handle = APP_HANDLE.get().unwrap();
    let current_monitor = get_current_monitor();
    let dpi = current_monitor.scale_factor();
    let physical_position = current_monitor.position();
    let position: tauri::LogicalPosition<f64> = physical_position.to_logical(dpi);

    let window = match handle.get_webview_window(SCREENSHOT_WIN_NAME) {
        Some(window) => {
            window.set_focus().unwrap();
            window
        }
        None => {
            let builder = tauri::WebviewWindowBuilder::new(
                handle,
                SCREENSHOT_WIN_NAME,
                tauri::WebviewUrl::App("src/tauri/index.html".into()),
            )
            .title("NextAI Translator Screenshot")
            .position(position.x, position.y)
            .visible(false)
            .focused(true);

            let window = build_window(builder);
            window
        }
    };

    if let Err(e) = window.set_resizable(false) {
        eprintln!("screenshot window set_resizable failed: {e:?}");
    }
    if let Err(e) = window.set_skip_taskbar(true) {
        eprintln!("screenshot window set_skip_taskbar failed: {e:?}");
    }
    #[cfg(target_os = "macos")]
    {
        let size = current_monitor.size();
        if let Err(e) = window.set_decorations(false) {
            eprintln!("screenshot window set_decorations failed: {e:?}");
        }
        if let Err(e) = window.set_size(*size) {
            eprintln!("screenshot window set_size failed: {e:?}");
        }
    }

    #[cfg(not(target_os = "macos"))]
    window.set_fullscreen(true).unwrap();

    if let Err(e) = window.set_always_on_top(true) {
        eprintln!("screenshot window set_always_on_top failed: {e:?}");
    }

    window
}

#[cfg(target_os = "macos")]
fn apply_quick_translator_panel_traits(window: &tauri::WebviewWindow) {
    // We intentionally do NOT change the NSWindow class to NSPanel here.
    // Tao installs its own NSWindow subclass with method overrides; replacing
    // its class with NSPanel at runtime corrupts the responder chain and
    // crashes the process the next time AppKit dispatches certain selectors.
    //
    // The "doesn't steal focus" behaviour we need is already covered by:
    //   * the WebviewWindowBuilder is built with .focused(false)
    //   * we never call window.set_focus() for this window
    //   * the app activation policy is Accessory on macOS
    // What we still tweak natively here is the window level (so the panel
    // floats above the previously active app's windows) and behaviour on
    // app deactivation (don't hide when our app loses focus).
    use cocoa::base::{id, NO};
    use objc::{msg_send, sel, sel_impl};

    const NS_FLOATING_WINDOW_LEVEL: i64 = 3;

    let Some(ns_win) = window.ns_window().ok().map(|p| p as id) else {
        return;
    };

    unsafe {
        let _: () = msg_send![ns_win, setLevel: NS_FLOATING_WINDOW_LEVEL];
        let _: () = msg_send![ns_win, setHidesOnDeactivate: NO];
    }
}

#[cfg(not(target_os = "macos"))]
fn apply_quick_translator_panel_traits(_window: &tauri::WebviewWindow) {}

pub fn get_quick_translator_window() -> tauri::WebviewWindow {
    let handle = APP_HANDLE.get().unwrap();
    if let Some(window) = handle.get_webview_window(QUICK_TRANSLATOR_WIN_NAME) {
        let _ = window.unminimize();
        return window;
    }

    let builder = tauri::WebviewWindowBuilder::new(
        handle,
        QUICK_TRANSLATOR_WIN_NAME,
        tauri::WebviewUrl::App("src/tauri/index.html".into()),
    )
    .title("")
    .fullscreen(false)
    .inner_size(560.0, 320.0)
    .min_inner_size(420.0, 220.0)
    .max_inner_size(820.0, 620.0)
    .visible(false)
    .resizable(true)
    .skip_taskbar(true)
    .minimizable(false)
    .maximizable(false)
    .closable(false)
    .focused(false)
    .decorations(false)
    .transparent(true)
    .shadow(true);

    let window = checked_build(builder);
    post_process_window(&window);
    apply_quick_translator_panel_traits(&window);
    // Created hidden — suspend the WebView2 renderer until first show.
    set_webview_visibility(&window, false);

    #[cfg(target_os = "macos")]
    {
        use tauri::utils::config::WindowEffectsConfig;
        use tauri::utils::{WindowEffect, WindowEffectState};
        let _ = window.set_effects(WindowEffectsConfig {
            effects: vec![WindowEffect::HudWindow],
            state: Some(WindowEffectState::Active),
            radius: Some(14.0),
            color: None,
            interactive: false,
        });
    }
    window
}

fn position_quick_translator_window(window: &tauri::WebviewWindow) {
    // Anchor the Quick Translator panel to the bottom-horizontal-center of the
    // monitor that currently holds the mouse cursor, with a comfortable gap
    // from the bottom edge (Dock-aware fallback uses a fixed margin).
    let current_monitor = get_current_monitor();
    let window_outer_size = match window.outer_size() {
        Ok(size) => size,
        Err(_) => return,
    };

    let monitor_physical_size = current_monitor.size();
    let monitor_physical_position = current_monitor.position();
    let scale_factor = window.scale_factor().unwrap_or(1.0);
    let bottom_margin_logical = 96.0_f64;
    let bottom_margin_physical = (bottom_margin_logical * scale_factor).round() as i32;

    let x = monitor_physical_position.x
        + ((monitor_physical_size.width as i32) - (window_outer_size.width as i32)) / 2;
    let y = monitor_physical_position.y + (monitor_physical_size.height as i32)
        - (window_outer_size.height as i32)
        - bottom_margin_physical;

    let clamped_x = x.max(monitor_physical_position.x);
    let clamped_y = y.max(monitor_physical_position.y);
    let _ = window.set_position(PhysicalPosition::new(clamped_x, clamped_y));
}

pub fn show_quick_translator_window() -> tauri::WebviewWindow {
    let window = get_quick_translator_window();
    position_quick_translator_window(&window);
    set_webview_visibility(&window, true);
    let _ = window.show();
    nudge_webview_visibility(&window);
    let _ = window.set_always_on_top(true);
    if let Err(e) = APP_HANDLE
        .get()
        .map(|h| h.emit("quick-translator-shown", ()))
        .transpose()
    {
        eprintln!("failed to emit quick-translator-shown: {}", e);
    }
    window
}

#[tauri::command]
#[specta::specta]
pub async fn show_quick_translator_window_command() {
    remember_active_window();
    show_quick_translator_window();
}

#[tauri::command]
#[specta::specta]
pub async fn hide_quick_translator_window() {
    if let Some(handle) = APP_HANDLE.get() {
        if let Some(window) = handle.get_webview_window(QUICK_TRANSLATOR_WIN_NAME) {
            let _ = window.set_always_on_top(false);
            let _ = window.hide();
            set_webview_visibility(&window, false);
        }
    }
}

// ---------------------------------------------------------------------------
// Writing indicator panel
//
// A small floating, focus-less, click-through HUD anchored just below the
// currently focused input box (or the selection bounds, if a selection drove
// the writing command). Shows the "translating to <lang>" shimmer animation
// while the Writing flow streams text into the input — replacing the old
// behaviour where a placeholder like `<Translating ✍️>` was typed INTO the
// input and later backspaced away (which was the root cause of over-deletion
// when emoji grapheme widths, IME state or autocomplete made the backspace
// count wrong).
// ---------------------------------------------------------------------------

const WRITING_INDICATOR_WIDTH: f64 = 220.0;
const WRITING_INDICATOR_HEIGHT: f64 = 44.0;
const WRITING_INDICATOR_ANCHOR_GAP: f64 = 8.0;

#[cfg(target_os = "macos")]
fn apply_writing_indicator_panel_traits(window: &tauri::WebviewWindow) {
    // Same rationale as `apply_quick_translator_panel_traits`: don't reclass
    // NSWindow to NSPanel (tao's subclass breaks). Just bump the level so the
    // HUD floats above the previously active app, keep it visible when our app
    // is in the background, and make it click-through so it never accidentally
    // intercepts the user's clicks.
    use cocoa::base::{id, NO, YES};
    use objc::{class, msg_send, sel, sel_impl};

    const NS_FLOATING_WINDOW_LEVEL: i64 = 3;

    let Some(ns_win) = window.ns_window().ok().map(|p| p as id) else {
        return;
    };

    unsafe {
        let _: () = msg_send![ns_win, setLevel: NS_FLOATING_WINDOW_LEVEL];
        let _: () = msg_send![ns_win, setHidesOnDeactivate: NO];
        let _: () = msg_send![ns_win, setIgnoresMouseEvents: YES];
        // Tauri's `.transparent(true)` alone leaves a faint background in the
        // corners outside the React-rendered rounded card on some macOS
        // versions. Force the NSWindow itself to draw absolutely nothing so
        // only our rounded card is visible.
        let clear_color: id = msg_send![class!(NSColor), clearColor];
        let _: () = msg_send![ns_win, setBackgroundColor: clear_color];
        let _: () = msg_send![ns_win, setOpaque: NO];
        let _: () = msg_send![ns_win, setHasShadow: NO];
    }
}

#[cfg(not(target_os = "macos"))]
fn apply_writing_indicator_panel_traits(_window: &tauri::WebviewWindow) {}

pub fn get_writing_indicator_window() -> tauri::WebviewWindow {
    let handle = APP_HANDLE.get().unwrap();
    if let Some(window) = handle.get_webview_window(WRITING_INDICATOR_WIN_NAME) {
        return window;
    }

    let builder = tauri::WebviewWindowBuilder::new(
        handle,
        WRITING_INDICATOR_WIN_NAME,
        tauri::WebviewUrl::App("src/tauri/index.html".into()),
    )
    .title("")
    .fullscreen(false)
    .inner_size(WRITING_INDICATOR_WIDTH, WRITING_INDICATOR_HEIGHT)
    .visible(false)
    .resizable(false)
    .skip_taskbar(true)
    .minimizable(false)
    .maximizable(false)
    .closable(false)
    .focused(false)
    .decorations(false)
    .transparent(true)
    .shadow(false);

    let window = checked_build(builder);
    post_process_window(&window);
    apply_writing_indicator_panel_traits(&window);
    // Created hidden — suspend the WebView2 renderer until first show.
    set_webview_visibility(&window, false);

    // Native macOS HUD vibrancy material. With the NSWindow background set to
    // clearColor (above) the effect material is what the user actually sees
    // outside the React content — giving a true frosted-glass appearance that
    // looks at home on macOS instead of a flat CSS rgba background.
    #[cfg(target_os = "macos")]
    {
        use tauri::utils::config::WindowEffectsConfig;
        use tauri::utils::{WindowEffect, WindowEffectState};
        let _ = window.set_effects(WindowEffectsConfig {
            effects: vec![WindowEffect::HudWindow],
            state: Some(WindowEffectState::Active),
            radius: Some(14.0),
            color: None,
            interactive: false,
        });
    }

    window
}

/// Position the indicator window centered horizontally under the anchor rect
/// and `WRITING_INDICATOR_ANCHOR_GAP` pixels below it. Anchor coords are in
/// macOS logical screen points (top-left origin), matching AX coordinates.
fn position_writing_indicator_window_at_anchor(
    window: &tauri::WebviewWindow,
    anchor_x: f64,
    anchor_y: f64,
    anchor_w: f64,
    anchor_h: f64,
) {
    let scale = window.scale_factor().unwrap_or(1.0);
    let outer = match window.outer_size() {
        Ok(s) => s,
        Err(_) => return,
    };

    // Convert the desired logical top-left into physical pixels.
    let outer_logical_w = (outer.width as f64) / scale;
    let center_logical_x = anchor_x + anchor_w / 2.0;
    let top_logical_x = center_logical_x - outer_logical_w / 2.0;
    let top_logical_y = anchor_y + anchor_h + WRITING_INDICATOR_ANCHOR_GAP;

    let physical = LogicalPosition::new(top_logical_x, top_logical_y).to_physical::<i32>(scale);

    // Clamp to the monitor that holds the anchor's center (best effort).
    let monitor = get_current_monitor();
    let m_pos = monitor.position();
    let m_size = monitor.size();
    let max_x = m_pos.x + (m_size.width as i32) - (outer.width as i32);
    let max_y = m_pos.y + (m_size.height as i32) - (outer.height as i32);
    let x = physical.x.clamp(m_pos.x, max_x.max(m_pos.x));
    let y = physical.y.clamp(m_pos.y, max_y.max(m_pos.y));

    let _ = window.set_position(PhysicalPosition::new(x, y));
}

fn position_writing_indicator_window_near_mouse(window: &tauri::WebviewWindow) {
    let (mouse_logical_x, mouse_logical_y) = match get_mouse_location() {
        Ok(p) => p,
        Err(_) => return,
    };
    // Treat the mouse position as a 1x1 anchor so the "below + center" math
    // collapses to "below + center on cursor".
    position_writing_indicator_window_at_anchor(
        window,
        mouse_logical_x as f64,
        mouse_logical_y as f64,
        1.0,
        1.0,
    );
}

#[derive(Clone, Debug, serde::Serialize, serde::Deserialize, specta::Type)]
#[serde(tag = "action", rename_all = "lowercase")]
pub enum WritingIndicatorState {
    Translate {
        #[serde(rename = "targetLanguage")]
        target_language: String,
        language: String,
    },
    Polishing {
        language: String,
    },
}

// Each show invalidates pending hide timers from previous writing sessions.
pub static WRITING_INDICATOR_GENERATION: AtomicUsize = AtomicUsize::new(0);

// The panel can mount after the start event. Keep the same payload for recovery.
pub static WRITING_INDICATOR_PENDING_STATE: parking_lot::Mutex<Option<WritingIndicatorState>> =
    parking_lot::Mutex::new(None);

#[tauri::command]
#[specta::specta]
pub async fn show_writing_indicator(state: WritingIndicatorState) {
    debug_println!("[indicator] show_writing_indicator({:?})", state);
    let window = get_writing_indicator_window();
    match crate::writing::peek_cached_anchor() {
        Some((x, y, w, h)) => {
            debug_println!(
                "[indicator] anchor (logical pts): ({},{},{},{})",
                x,
                y,
                w,
                h
            );
            position_writing_indicator_window_at_anchor(&window, x, y, w, h)
        }
        None => {
            debug_println!("[indicator] no AX anchor — falling back to mouse position");
            position_writing_indicator_window_near_mouse(&window);
        }
    }

    // Mirror state for the React mount-time poll.
    WRITING_INDICATOR_GENERATION.fetch_add(1, Ordering::Relaxed);
    *WRITING_INDICATOR_PENDING_STATE.lock() = Some(state.clone());

    set_webview_visibility(&window, true);
    let _ = window.show();
    nudge_webview_visibility(&window);
    let _ = window.set_always_on_top(true);
    if let Some(handle) = APP_HANDLE.get() {
        // Broadcast (not emit_to). Targeted delivery to a webview that may
        // still be hidden has been observed to drop silently on some Tauri 2
        // builds; broadcast always reaches whoever is listening, and only the
        // indicator listens for this event name.
        match handle.emit("writing-indicator-start", state) {
            Ok(_) => {
                debug_println!("[indicator] emitted writing-indicator-start");
            }
            Err(e) => {
                debug_println!("[indicator] FAILED to emit start: {:?}", e);
            }
        }
    }
}

/// Returns the state of the currently-showing indicator, if any.
/// React calls this on mount to recover from the case where the
/// `writing-indicator-start` event was emitted before its listener was wired.
#[tauri::command]
#[specta::specta]
pub async fn get_writing_indicator_pending_state() -> Option<WritingIndicatorState> {
    WRITING_INDICATOR_PENDING_STATE.lock().clone()
}

#[tauri::command]
#[specta::specta]
pub async fn hide_writing_indicator() {
    debug_println!("[indicator] hide_writing_indicator called");
    *WRITING_INDICATOR_PENDING_STATE.lock() = None;
    if let Some(handle) = APP_HANDLE.get() {
        if let Some(window) = handle.get_webview_window(WRITING_INDICATOR_WIN_NAME) {
            let _ = window.set_always_on_top(false);
            match window.hide() {
                Ok(_) => {
                    debug_println!("[indicator] window hidden");
                }
                Err(e) => {
                    debug_println!("[indicator] window.hide() failed: {:?}", e);
                }
            }
            set_webview_visibility(&window, false);
        }
    }
}
