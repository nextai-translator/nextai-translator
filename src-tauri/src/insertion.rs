use std::thread;
use std::time::Duration;

use active_win_pos_rs::{get_active_window, ActiveWindow};
use debug_print::debug_println;
use enigo::{Enigo, Keyboard, Settings};
use parking_lot::Mutex;

use crate::utils::INPUT_LOCK;

static PREVIOUS_ACTIVE_WINDOW: Mutex<Option<ActiveWindow>> = Mutex::new(None);

fn is_translator_process(window: &ActiveWindow) -> bool {
    window.process_id == std::process::id() as u64
}

/// Whether the window is part of the taskbar or the desktop. A click on the tray icon makes
/// the taskbar the foreground window.
#[cfg(target_os = "windows")]
fn is_shell_window(hwnd: windows::Win32::Foundation::HWND) -> bool {
    use windows::Win32::UI::WindowsAndMessaging::{
        GetClassNameW, GetShellWindow, GetWindowLongW, GetWindowThreadProcessId, GWL_EXSTYLE,
        WS_EX_TOOLWINDOW,
    };

    const TASKBAR_WINDOW_CLASSES: &[&str] = &[
        "Shell_TrayWnd",
        "Shell_SecondaryTrayWnd",
        "NotifyIconOverflowWindow",
        "TopLevelWindowForOverflowXamlIsland",
    ];

    let mut class_name = [0u16; 256];
    let len = unsafe { GetClassNameW(hwnd, &mut class_name) };
    let class_name = String::from_utf16_lossy(&class_name[..len.max(0) as usize]);
    if TASKBAR_WINDOW_CLASSES.contains(&class_name.as_str()) {
        return true;
    }

    // The taskbar and the desktop are tool windows of the shell process. A folder window
    // belongs to that process too and is not a tool window.
    let mut process_id = 0;
    let mut shell_process_id = 0;
    unsafe {
        GetWindowThreadProcessId(hwnd, Some(&mut process_id));
        GetWindowThreadProcessId(GetShellWindow(), Some(&mut shell_process_id));
        process_id != 0
            && process_id == shell_process_id
            && GetWindowLongW(hwnd, GWL_EXSTYLE) as u32 & WS_EX_TOOLWINDOW.0 != 0
    }
}

#[cfg(target_os = "windows")]
fn remember_window(hwnd: windows::Win32::Foundation::HWND) {
    use windows::Win32::UI::WindowsAndMessaging::GetWindowThreadProcessId;

    let mut process_id = 0;
    unsafe { GetWindowThreadProcessId(hwnd, Some(&mut process_id)) };
    if process_id == 0 || process_id == std::process::id() || is_shell_window(hwnd) {
        return;
    }
    let window = ActiveWindow {
        window_id: format!("HWND({})", hwnd.0 as isize),
        process_id: process_id as u64,
        ..Default::default()
    };
    debug_println!(
        "[insertion] remembered window: {}",
        describe_window(&window)
    );
    *PREVIOUS_ACTIVE_WINDOW.lock() = Some(window);
}

#[cfg(target_os = "windows")]
unsafe extern "system" fn on_foreground_change(
    _hook: windows::Win32::UI::Accessibility::HWINEVENTHOOK,
    _event: u32,
    hwnd: windows::Win32::Foundation::HWND,
    _object_id: i32,
    _child_id: i32,
    _thread_id: u32,
    _time: u32,
) {
    // A panic cannot unwind out of a system callback: it would abort the app.
    let _ = std::panic::catch_unwind(|| remember_window(hwnd));
}

/// Records every window that comes to the front. The window the user was in has to be known
/// before a click on the tray icon moves the foreground to the taskbar.
#[cfg(target_os = "windows")]
pub fn watch_foreground_window() {
    use windows::Win32::UI::Accessibility::SetWinEventHook;
    use windows::Win32::UI::WindowsAndMessaging::{EVENT_SYSTEM_FOREGROUND, WINEVENT_OUTOFCONTEXT};

    // The callback runs on the calling thread, from its message loop.
    unsafe {
        SetWinEventHook(
            EVENT_SYSTEM_FOREGROUND,
            EVENT_SYSTEM_FOREGROUND,
            None,
            Some(on_foreground_change),
            0,
            0,
            WINEVENT_OUTOFCONTEXT,
        );
    }
}

pub fn remember_active_window() {
    if let Ok(window) = get_active_window() {
        #[cfg(target_os = "windows")]
        if parse_hwnd(&window.window_id).is_ok_and(is_shell_window) {
            debug_println!("[insertion] active window belongs to the shell, skipping");
            return;
        }
        if !is_translator_process(&window) {
            debug_println!(
                "[insertion] remembered window: {}",
                describe_window(&window)
            );
            *PREVIOUS_ACTIVE_WINDOW.lock() = Some(window);
        } else {
            debug_println!("[insertion] active window is translator, skipping");
        }
    } else {
        debug_println!("[insertion] failed to fetch active window");
    }
}

fn describe_window(window: &ActiveWindow) -> String {
    format!(
        "title='{}', app='{}', pid={}, id={}",
        window.title, window.app_name, window.process_id, window.window_id
    )
}

#[cfg(target_os = "macos")]
fn focus_window(window: &ActiveWindow) -> Result<(), String> {
    use cocoa::appkit::{NSApplicationActivateIgnoringOtherApps, NSRunningApplication};
    #[cfg(not(target_arch = "aarch64"))]
    use cocoa::base::NO;
    use cocoa::base::{id, nil};

    unsafe {
        let running_app: id = <id as NSRunningApplication>::runningApplicationWithProcessIdentifier(
            nil,
            window.process_id as i32,
        );
        if running_app != nil {
            let activated_raw = NSRunningApplication::activateWithOptions_(
                running_app,
                NSApplicationActivateIgnoringOtherApps,
            );
            let activated = {
                #[cfg(target_arch = "aarch64")]
                {
                    activated_raw
                }
                #[cfg(not(target_arch = "aarch64"))]
                {
                    activated_raw != NO
                }
            };
            if activated {
                debug_println!(
                    "[insertion] activated app via NSRunningApplication: {}",
                    window.app_name
                );
                return Ok(());
            } else {
                debug_println!(
                    "[insertion] NSRunningApplication activation returned false for {}",
                    window.app_name
                );
            }
        } else {
            debug_println!(
                "[insertion] NSRunningApplication not found for pid {} ({})",
                window.process_id,
                window.app_name
            );
        }
    }

    if window.app_name.is_empty() {
        return Err("previous window app name is empty".to_string());
    }
    let script = format!(
        r#"tell application "{}" to activate"#,
        window.app_name.replace('"', "\\\"")
    );
    let status = std::process::Command::new("osascript")
        .arg("-e")
        .arg(&script)
        .status()
        .map_err(|e| e.to_string())?;
    if status.success() {
        debug_println!(
            "[insertion] activated app via AppleScript: {}",
            window.app_name
        );
        Ok(())
    } else {
        Err(format!("failed to focus app {}", window.app_name))
    }
}

#[cfg(target_os = "windows")]
fn parse_hwnd(window_id: &str) -> Result<windows::Win32::Foundation::HWND, String> {
    use std::ffi::c_void;
    use windows::Win32::Foundation::HWND;

    let digits = window_id
        .trim()
        .strip_prefix("HWND(")
        .and_then(|s| s.strip_suffix(')'))
        .ok_or_else(|| format!("invalid window id format: {}", window_id))?;
    // `active-win-pos-rs` formats its `HWND` with `{:?}`: decimal when that
    // type wraps an `isize`, `0x` hexadecimal when it wraps a pointer.
    let value = match digits.strip_prefix("0x") {
        Some(hex) => usize::from_str_radix(hex, 16).ok(),
        None => digits.parse::<isize>().ok().map(|value| value as usize),
    }
    .ok_or_else(|| format!("failed to parse window id {}", window_id))?;
    Ok(HWND(value as *mut c_void))
}

#[cfg(target_os = "windows")]
fn focus_window(window: &ActiveWindow) -> Result<(), String> {
    use windows::Win32::Foundation::HWND;
    use windows::Win32::System::Threading::{AttachThreadInput, GetCurrentThreadId};
    use windows::Win32::UI::WindowsAndMessaging::{
        BringWindowToTop, GetForegroundWindow, GetWindowThreadProcessId, IsIconic,
        SetForegroundWindow, ShowWindow, SW_RESTORE,
    };

    let hwnd = parse_hwnd(&window.window_id)?;

    unsafe {
        if IsIconic(hwnd).as_bool() {
            ShowWindow(hwnd, SW_RESTORE);
        }
        let fg_window: HWND = GetForegroundWindow();
        let target_thread_id = GetWindowThreadProcessId(hwnd, None);
        let foreground_thread_id = GetWindowThreadProcessId(fg_window, None);
        let current_thread_id = GetCurrentThreadId();

        if target_thread_id == 0 {
            return Err("failed to get target thread id".to_string());
        }

        // Attach our thread to the foreground thread to bypass focus restrictions.
        AttachThreadInput(foreground_thread_id, current_thread_id, true);
        AttachThreadInput(target_thread_id, current_thread_id, true);

        BringWindowToTop(hwnd);
        let success = SetForegroundWindow(hwnd);

        AttachThreadInput(foreground_thread_id, current_thread_id, false);
        AttachThreadInput(target_thread_id, current_thread_id, false);

        if success.as_bool() {
            Ok(())
        } else {
            Err("SetForegroundWindow failed".to_string())
        }
    }
}

#[cfg(target_os = "linux")]
fn focus_window(window: &ActiveWindow) -> Result<(), String> {
    use xcb::x;
    use xcb::XidNew;

    let window_id: u32 = window
        .window_id
        .parse()
        .map_err(|_| format!("invalid window id {}", window.window_id))?;

    let (conn, screen_num) = xcb::Connection::connect(None).map_err(|e| e.to_string())?;
    let setup = conn.get_setup();
    let screen = setup
        .roots()
        .nth(screen_num as usize)
        .ok_or_else(|| "failed to get screen".to_string())?;
    let root = screen.root();

    let atom = |name: &str| -> Result<x::Atom, String> {
        let cookie = conn.send_request(&x::InternAtom {
            only_if_exists: false,
            name: name.as_bytes(),
        });
        conn.wait_for_reply(cookie)
            .map(|reply| reply.atom())
            .map_err(|e| e.to_string())
    };

    let net_active_window = atom("_NET_ACTIVE_WINDOW")?;

    let data = x::ClientMessageData::Data32([1, x::CURRENT_TIME, window_id, 0, 0]);
    let window = unsafe { x::Window::new(window_id) };
    let event = x::ClientMessageEvent::new(window, net_active_window, data);

    conn.send_request(&x::SendEvent {
        propagate: false,
        destination: x::SendEventDest::Window(root),
        event: &event,
        event_mask: x::EventMask::SUBSTRUCTURE_REDIRECT | x::EventMask::SUBSTRUCTURE_NOTIFY,
    });
    conn.flush().map_err(|e| e.to_string())?;

    Ok(())
}

fn focus_previous_window() -> Result<(), String> {
    // The lock is released before the window is focused. On Windows `on_foreground_change`
    // takes the same lock on the main thread, and focusing the window waits for that thread:
    // with the lock held, each would wait for the other.
    let window = PREVIOUS_ACTIVE_WINDOW.lock().clone();
    if let Some(window) = window {
        debug_println!(
            "[insertion] focusing previous window: {}",
            describe_window(&window)
        );
        let result = focus_window(&window);
        if let Err(ref err) = result {
            debug_println!("[insertion] failed to focus window: {}", err);
            let _ = err;
        }
        result
    } else {
        debug_println!("[insertion] no previous window recorded");
        Err("no previous window recorded".to_string())
    }
}

#[cfg(target_os = "windows")]
fn with_crlf_line_breaks(text: &str) -> String {
    text.replace("\r\n", "\n")
        .replace('\r', "\n")
        .replace('\n', "\r\n")
}

#[cfg(target_os = "windows")]
fn paste_text(enigo: &mut Enigo, text: &str) -> Result<(), String> {
    use enigo::{Direction, Key};
    use windows::Win32::UI::Input::KeyboardAndMouse::{
        GetAsyncKeyState, VK_LCONTROL, VK_LMENU, VK_LSHIFT, VK_RCONTROL, VK_RMENU, VK_RSHIFT,
    };

    // On the Windows clipboard each line of a text ends with CR LF.
    arboard::Clipboard::new()
        .and_then(|mut clipboard| clipboard.set_text(with_crlf_line_breaks(text)))
        .map_err(|e| e.to_string())?;

    // A modifier that is still down from the shortcut would turn Ctrl+V into another shortcut.
    for (virtual_key, key) in [
        (VK_LCONTROL, Key::LControl),
        (VK_RCONTROL, Key::RControl),
        (VK_LSHIFT, Key::LShift),
        (VK_RSHIFT, Key::RShift),
        (VK_LMENU, Key::LMenu),
        (VK_RMENU, Key::RMenu),
    ] {
        // The highest bit is set while the key is down.
        if unsafe { GetAsyncKeyState(virtual_key.0 as i32) } < 0 {
            enigo
                .key(key, Direction::Release)
                .map_err(|e| e.to_string())?;
        }
    }
    enigo
        .key(Key::Control, Direction::Press)
        .map_err(|e| e.to_string())?;
    enigo
        .key(Key::V, Direction::Click)
        .map_err(|e| e.to_string())?;
    enigo
        .key(Key::Control, Direction::Release)
        .map_err(|e| e.to_string())
}

fn replace_input_with_text(text: &str) -> Result<(), String> {
    if text.is_empty() {
        return Ok(());
    }

    let mut enigo = Enigo::new(&Settings::default()).map_err(|e| e.to_string())?;
    {
        let _input_lock = INPUT_LOCK.lock();
        // Typed text reaches the target as key presses, and an editor handles Enter and Tab as
        // keys: it indents the next line or inserts spaces. The clipboard carries the text as
        // it is.
        #[cfg(target_os = "windows")]
        paste_text(&mut enigo, text)?;
        #[cfg(not(target_os = "windows"))]
        enigo.text(text).map_err(|e| e.to_string())?;
    }
    thread::sleep(Duration::from_millis(80));

    Ok(())
}

#[tauri::command]
#[specta::specta]
pub async fn insert_translation_into_previous_input(text: String) -> Result<(), String> {
    focus_previous_window()?;
    thread::sleep(Duration::from_millis(200));
    replace_input_with_text(&text)?;
    debug_println!("[insertion] inserted translation ({} chars)", text.len());
    Ok(())
}

#[tauri::command]
#[specta::specta]
pub fn remember_active_window_command() -> bool {
    let before = PREVIOUS_ACTIVE_WINDOW.lock().clone();
    remember_active_window();
    let has_window = PREVIOUS_ACTIVE_WINDOW.lock().is_some() || before.is_some();
    debug_println!(
        "[insertion] remember_active_window_command called, has_window={}",
        has_window
    );
    has_window
}

#[cfg(all(test, target_os = "windows"))]
mod tests {
    use super::{parse_hwnd, with_crlf_line_breaks};

    #[test]
    fn reads_a_decimal_and_a_hexadecimal_handle() {
        assert_eq!(parse_hwnd("HWND(65920)").unwrap().0 as usize, 0x10180);
        assert_eq!(parse_hwnd("HWND(0x10180)").unwrap().0 as usize, 0x10180);
        assert!(parse_hwnd("HWND()").is_err());
        assert!(parse_hwnd("HWND(0xZZ)").is_err());
        assert!(parse_hwnd("65920").is_err());
    }

    #[test]
    fn ends_every_line_with_cr_lf() {
        assert_eq!(
            with_crlf_line_breaks("one\ntwo\r\nthree\rfour"),
            "one\r\ntwo\r\nthree\r\nfour"
        );
        assert_eq!(with_crlf_line_breaks("\n\r\n\r"), "\r\n\r\n\r\n");
        assert_eq!(with_crlf_line_breaks("no\tbreak"), "no\tbreak");
    }
}
