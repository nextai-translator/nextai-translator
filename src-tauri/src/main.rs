#![cfg_attr(
    all(not(debug_assertions), target_os = "windows"),
    windows_subsystem = "windows"
)]

mod ax_context;
mod config;
mod fetch;
mod insertion;
mod lang;
mod ocr;
mod tray;
mod tts;
mod utils;
mod windows;
mod writing;

use config::get_config;
use debug_print::debug_println;
use get_selected_text::get_selected_text;
use insertion::{
    insert_translation_into_previous_input, remember_active_window, remember_active_window_command,
};
use parking_lot::Mutex;
use serde_json::json;
use std::env;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use sysinfo::{CpuExt, System, SystemExt};
use tauri_plugin_aptabase::EventTracker;
use tauri_plugin_autostart::MacosLauncher;
use tauri_plugin_updater::UpdaterExt;
use tauri_specta::Event;
use tray::{PinnedFromTrayEvent, PinnedFromWindowEvent};
use windows::{get_translator_window, CheckUpdateEvent, CheckUpdateResultEvent};

use crate::ax_context::{read_ax_context_narrow, read_ax_context_wide};
use crate::config::{clear_config_cache, get_config_content, ConfigUpdatedEvent};
use crate::fetch::{fetch_stream, init_abort_listener, log_perf_line};
use crate::lang::detect_lang;
use crate::ocr::{cut_image, finish_ocr, screenshot, start_ocr};
use crate::tts::synthesize_local_tts;
use crate::windows::{
    get_translator_window_always_on_top, get_writing_indicator_pending_lang,
    hide_inline_lookup_window, hide_quick_translator_window, hide_translator_window,
    hide_writing_indicator, recover_webview_visibility, show_action_manager_window,
    show_history_window, show_inline_lookup_window_command, show_quick_translator_window_command,
    show_translator_window_command, show_translator_window_with_selected_text_command,
    show_updater_window, show_writing_indicator, TRANSLATOR_WIN_NAME,
};
use crate::writing::{finish_writing, write_to_input, writing_command};

use mouce::{Mouse, MouseActions};
use once_cell::sync::OnceCell;
#[cfg(debug_assertions)]
use specta_typescript::{formatter::prettier, Typescript};
use tauri::{AppHandle, Emitter, LogicalPosition, LogicalSize};
use tauri::{Manager, PhysicalPosition, PhysicalSize};
use tauri_plugin_notification::NotificationExt;
use tiny_http::{Response as HttpResponse, Server};
use tokio::runtime::{
    Builder as TokioRuntimeBuilder, EnterGuard as TokioEnterGuard, Runtime as TokioRuntime,
};

pub static APP_HANDLE: OnceCell<AppHandle> = OnceCell::new();
pub static ALWAYS_ON_TOP: AtomicBool = AtomicBool::new(false);
pub static CPU_VENDOR: Mutex<String> = Mutex::new(String::new());
pub static SELECTED_TEXT: Mutex<String> = Mutex::new(String::new());
pub static PREVIOUS_PRESS_TIME: Mutex<u128> = Mutex::new(0);
pub static PREVIOUS_RELEASE_TIME: Mutex<u128> = Mutex::new(0);
pub static PREVIOUS_RELEASE_POSITION: Mutex<(i32, i32)> = Mutex::new((0, 0));
pub static RELEASE_THREAD_ID: Mutex<u32> = Mutex::new(0);

#[derive(Clone, Debug, serde::Serialize, serde::Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct UpdateResult {
    version: String,
    current_version: String,
    body: Option<String>,
}

pub static UPDATE_RESULT: Mutex<Option<Option<UpdateResult>>> = Mutex::new(None);

fn set_update_result(app: &AppHandle, update_result: Option<UpdateResult>) {
    *UPDATE_RESULT.lock() = Some(update_result.clone());
    let _ = app.emit("update-status-changed", update_result);
}

fn init_tokio_runtime() -> &'static TokioRuntime {
    use std::sync::OnceLock;

    static RUNTIME: OnceLock<&'static TokioRuntime> = OnceLock::new();
    static ENTER_GUARD: OnceLock<&'static TokioEnterGuard<'static>> = OnceLock::new();
    static SET_HANDLE: OnceLock<()> = OnceLock::new();

    let runtime = RUNTIME.get_or_init(|| {
        Box::leak(Box::new(
            TokioRuntimeBuilder::new_multi_thread()
                .enable_all()
                .build()
                .expect("failed to initialize Tokio runtime"),
        ))
    });

    ENTER_GUARD.get_or_init(|| Box::leak(Box::new(runtime.enter())));

    if SET_HANDLE.set(()).is_ok() {
        tauri::async_runtime::set(runtime.handle().clone());
    }

    runtime
}

// "Automatic check for updates" is on unless the user turned it off. When it is
// off the app never checks by itself; "Check for updates" in the tray still does (#2002).
fn automatic_update_checks_enabled() -> bool {
    get_config()
        .map(|config| config.automatic_check_for_updates != Some(false))
        .unwrap_or(true)
}

#[tauri::command]
#[specta::specta]
fn get_update_result() -> (bool, Option<UpdateResult>) {
    if UPDATE_RESULT.lock().is_none() {
        return (false, None);
    }
    return (true, UPDATE_RESULT.lock().clone().unwrap());
}
#[cfg(target_os = "macos")]
fn query_accessibility_permissions() -> bool {
    let trusted = macos_accessibility_client::accessibility::application_is_trusted_with_prompt();
    if trusted {
        print!("Application is totally trusted!");
    } else {
        print!("Application isn't trusted :(");
    }
    trusted
}

#[cfg(not(target_os = "macos"))]
fn query_accessibility_permissions() -> bool {
    return true;
}

#[inline]
fn launch_ipc_server(server: &Server) {
    for mut req in server.incoming_requests() {
        let mut selected_text = String::new();
        req.as_reader().read_to_string(&mut selected_text).unwrap();
        let use_compact = config::get_config()
            .ok()
            .and_then(|c| c.use_compact_lookup)
            .unwrap_or(false);
        if use_compact {
            let window = windows::show_inline_lookup_window(false, true, false);
            utils::send_text(selected_text);
            let _ = window.set_focus();
        } else {
            utils::send_text(selected_text);
            remember_active_window();
            let window = windows::show_translator_window(false, true, false);
            window.set_focus().unwrap();
            utils::show();
        }
        let response = HttpResponse::from_string("ok");
        req.respond(response).unwrap();
    }
}

fn bind_mouse_hook() {
    if !query_accessibility_permissions() {
        return;
    }

    // Mouse event hook requires `sudo` permission on linux.
    // Let's just skip it.
    if cfg!(target_os = "linux") {
        println!("mouse event hook skipped in linux!");
        return;
    }

    let mut mouse_manager = Mouse::new();

    let hook_result = mouse_manager.hook(Box::new(|event| {
        // The hook runs inside a system callback, where a panic cannot unwind
        // and aborts the whole app (#2019). Drop the event instead.
        let handle = std::panic::AssertUnwindSafe(|| handle_mouse_event(event));
        let _ = std::panic::catch_unwind(handle);
    }));

    match hook_result {
        Ok(_) => {
            println!("mouse event Hooked!");
        }
        Err(e) => {
            println!("Error: {}", e);
        }
    }
}

// The Aptabase plugin's own panic hook sends the report with a blocking
// request that panics again outside a Tokio runtime, so a panic anywhere
// aborted the app before its message was printed (#2019). Print first, then
// queue the report for the plugin's regular flush.
fn install_panic_hook(app_handle: AppHandle) {
    let default_hook = std::panic::take_hook();
    std::panic::set_hook(Box::new(move |info| {
        default_hook(info);
        let payload = info.payload();
        let msg = payload
            .downcast_ref::<&str>()
            .map(|msg| msg.to_string())
            .or_else(|| payload.downcast_ref::<String>().cloned())
            .unwrap_or_default();
        let location = info
            .location()
            .map(|loc| format!("{}:{}:{}", loc.file(), loc.line(), loc.column()))
            .unwrap_or_default();
        let _ = app_handle.track_event(
            "panic",
            Some(json!({
                "info": format!("{} ({})", msg, location),
            })),
        );
    }));
}

fn now_millis() -> u128 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|duration| duration.as_millis())
        .unwrap_or_default()
}

fn always_show_icons() -> bool {
    config::get_config()
        .ok()
        .and_then(|config| config.always_show_icons)
        .unwrap_or(true)
}

fn handle_mouse_event(event: &mouce::common::MouseEvent) {
    match event {
        mouce::common::MouseEvent::Press(mouce::common::MouseButton::Left) => {
            if !always_show_icons() {
                return;
            }
            let current_press_time = now_millis();
            *PREVIOUS_PRESS_TIME.lock() = current_press_time;
        }
        mouce::common::MouseEvent::Release(mouce::common::MouseButton::Left) => {
            if !always_show_icons() {
                windows::delete_thumb();
                return;
            }
            let current_release_time = now_millis();
            let mut is_text_selected_event = false;
            // GetCursorPos fails on some managed machines (#2019).
            let Ok((x, y)) = windows::get_mouse_location() else {
                return;
            };
            let (prev_release_x, prev_release_y) = { *PREVIOUS_RELEASE_POSITION.lock() };
            {
                *PREVIOUS_RELEASE_POSITION.lock() = (x, y);
            }
            let mouse_distance =
                (x as f64 - prev_release_x as f64).hypot(y as f64 - prev_release_y as f64);
            let previous_press_time: u128;
            let previous_release_time: u128;
            {
                let previous_press_time_lock = PREVIOUS_PRESS_TIME.lock();
                let mut previous_release_time_lock = PREVIOUS_RELEASE_TIME.lock();
                previous_release_time = *previous_release_time_lock;
                *previous_release_time_lock = current_release_time;
                previous_press_time = *previous_press_time_lock;
            }
            let is_pressed = previous_release_time < previous_press_time;
            let pressed_time = current_release_time.saturating_sub(previous_press_time);
            let is_double_click = current_release_time.saturating_sub(previous_release_time) < 700
                && mouse_distance < 10.0;
            if is_pressed && pressed_time > 300 && mouse_distance > 20.0 {
                is_text_selected_event = true;
            }
            if previous_release_time != 0 && is_double_click {
                is_text_selected_event = true;
            }
            let is_click_on_thumb = match APP_HANDLE.get() {
                Some(handle) => match handle.get_webview_window(windows::THUMB_WIN_NAME) {
                    Some(window) => match window.outer_position() {
                        Ok(position) => {
                            let scale_factor = window.scale_factor().unwrap_or(1.0);
                            if let Ok(size) = window.outer_size() {
                                if cfg!(target_os = "macos") {
                                    let LogicalPosition { x: x1, y: y1 } =
                                        position.to_logical::<i32>(scale_factor);
                                    let LogicalSize {
                                        width: mut w,
                                        height: mut h,
                                    } = size.to_logical::<i32>(scale_factor);
                                    if cfg!(target_os = "windows") {
                                        w = (20.0 as f64 * scale_factor) as i32;
                                        h = (20.0 as f64 * scale_factor) as i32;
                                    }
                                    let (x2, y2) = (x1 + w, y1 + h);
                                    let res = x >= x1 && x <= x2 && y >= y1 && y <= y2;
                                    res
                                } else {
                                    let PhysicalPosition { x: x1, y: y1 } = position;
                                    let PhysicalSize {
                                        width: mut w,
                                        height: mut h,
                                    } = size;
                                    if cfg!(target_os = "windows") {
                                        w = (20.0 as f64 * scale_factor) as u32;
                                        h = (20.0 as f64 * scale_factor) as u32;
                                    }
                                    let (x2, y2) = (x1 + w as i32, y1 + h as i32);
                                    let res = x >= x1 && x <= x2 && y >= y1 && y <= y2;
                                    res
                                }
                            } else {
                                false
                            }
                        }
                        Err(err) => {
                            println!("err: {:?}", err);
                            false
                        }
                    },
                    None => false,
                },
                None => false,
            };
            // debug_println!("is_text_selected_event: {}", is_text_selected_event);
            // debug_println!("is_click_on_thumb: {}", is_click_on_thumb);
            if !is_text_selected_event && !is_click_on_thumb {
                windows::close_thumb();
                // println!("not text selected event");
                // println!("is_click_on_thumb: {}", is_click_on_thumb);
                // println!("mouse_distance: {}", mouse_distance);
                // println!("pressed_time: {}", pressed_time);
                // println!("released_time: {}", current_release_time - previous_release_time);
                // println!("is_double_click: {}", is_double_click);
                return;
            }

            if !is_click_on_thumb {
                if RELEASE_THREAD_ID.is_locked() {
                    return;
                }
                #[cfg(target_os = "windows")]
                let gesture_window = utils::foreground_window_id();
                std::thread::spawn(move || {
                    #[cfg(target_os = "macos")]
                    {
                        if !utils::is_valid_selected_frame().unwrap_or(false) {
                            debug_println!("No valid selected frame");
                            windows::close_thumb();
                            return;
                        }
                    }
                    // Windows reads the selection by sending Ctrl+C.
                    #[cfg(target_os = "windows")]
                    {
                        if !utils::can_send_copy_shortcut_to(gesture_window) {
                            windows::close_thumb();
                            return;
                        }
                    }

                    let _lock = RELEASE_THREAD_ID.lock();
                    let selected_text = get_selected_text().unwrap_or_default();
                    if !selected_text.is_empty() {
                        {
                            *SELECTED_TEXT.lock() = selected_text;
                        }
                        windows::show_thumb(x, y);
                    } else {
                        windows::close_thumb();
                    }
                });
            } else {
                windows::close_thumb();
                let selected_text = (*SELECTED_TEXT.lock()).to_string();
                if !selected_text.is_empty() {
                    let use_compact = config::get_config()
                        .ok()
                        .and_then(|c| c.use_compact_lookup)
                        .unwrap_or(false);
                    if use_compact {
                        let window = windows::show_inline_lookup_window(false, true, false);
                        utils::send_text(selected_text);
                        let _ = window.set_focus();
                    } else {
                        remember_active_window();
                        let window = windows::show_translator_window(false, true, false);
                        utils::send_text(selected_text);
                        let _ = window.set_focus();
                    }
                }
            }
        }
        _ => {}
    }
}

fn main() {
    // Without a working WebView2 Runtime not a single window can be created,
    // so the app would only ever flash a frame and abort (discussion #1907).
    // Fail up front with an actionable dialog instead.
    #[cfg(target_os = "windows")]
    if let Err(err) = tauri::webview_version() {
        crate::windows::show_webview2_broken_dialog(&err.to_string());
        std::process::exit(1);
    }

    let _ = init_tokio_runtime();
    let silently = env::args().any(|arg| arg == "--silently");

    let mut sys = System::new();
    sys.refresh_cpu(); // Refreshing CPU information.
    if let Some(cpu) = sys.cpus().first() {
        let vendor_id = cpu.vendor_id().to_string();
        *CPU_VENDOR.lock() = vendor_id;
    }

    let specta_builder = tauri_specta::Builder::<tauri::Wry>::new()
        .error_handling(tauri_specta::ErrorHandlingMode::Throw)
        .commands(tauri_specta::collect_commands![
            get_config_content,
            get_update_result,
            clear_config_cache,
            show_translator_window_command,
            show_translator_window_with_selected_text_command,
            show_action_manager_window,
            show_history_window,
            show_updater_window,
            get_translator_window_always_on_top,
            fetch_stream,
            log_perf_line,
            writing_command,
            write_to_input,
            finish_writing,
            show_writing_indicator,
            hide_writing_indicator,
            get_writing_indicator_pending_lang,
            insert_translation_into_previous_input,
            remember_active_window_command,
            detect_lang,
            screenshot,
            hide_translator_window,
            hide_inline_lookup_window,
            show_inline_lookup_window_command,
            show_quick_translator_window_command,
            hide_quick_translator_window,
            read_ax_context_narrow,
            read_ax_context_wide,
            start_ocr,
            finish_ocr,
            cut_image,
            synthesize_local_tts,
            recover_webview_visibility,
        ])
        .events(tauri_specta::collect_events![
            CheckUpdateEvent,
            CheckUpdateResultEvent,
            PinnedFromWindowEvent,
            PinnedFromTrayEvent,
            ConfigUpdatedEvent
        ]);

    #[cfg(debug_assertions)]
    specta_builder
        .export(
            Typescript::default().formatter(prettier),
            "../src/tauri/bindings.ts",
        )
        .expect("Failed to export TypeScript bindings");

    let invoke_handler = specta_builder.invoke_handler();
    let specta_builder = Arc::new(specta_builder);

    let specta_builder_setup = specta_builder.clone();

    #[cfg_attr(not(target_os = "macos"), allow(unused_mut))]
    let mut app = tauri::Builder::default()
        .plugin(tauri_plugin_aptabase::Builder::new("A-US-9856842764").build())
        .plugin(tauri_plugin_http::init())
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_fs::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_single_instance::init(|app, argv, cwd| {
            println!("{}, {argv:?}, {cwd}", app.package_info().name);
            app.notification()
                .builder()
                .title("This app is already running!")
                .body("You can find it in the tray menu.")
                .show()
                .unwrap();
        }))
        .plugin(tauri_plugin_autostart::init(
            MacosLauncher::LaunchAgent,
            Some(vec!["--silently"]),
        ))
        .plugin(tauri_plugin_process::init())
        .setup(move |app| {
            specta_builder_setup.mount_events(app);
            let app_handle = app.handle();
            APP_HANDLE.get_or_init(|| app.handle().clone());
            install_panic_hook(app_handle.clone());
            init_abort_listener(app_handle);
            tray::create_tray(&app_handle)?;
            app_handle.plugin(tauri_plugin_global_shortcut::Builder::new().build())?;
            app_handle.plugin(tauri_plugin_updater::Builder::new().build())?;
            // create thumb window
            let _ = windows::get_thumb_window(0, 0);
            // Pre-create the Quick Translator and writing-indicator panels —
            // but ONLY on macOS. There the raw cocoa msg_send calls (setLevel:,
            // etc.) must run on the AppKit main thread; if we let creation
            // happen lazily inside an async Tauri command (which runs on a
            // tokio worker thread), macOS aborts the process with
            // "Must only be used from the main thread" / EXC_BREAKPOINT.
            //
            // On Windows neither constraint applies, and pre-creating these
            // hidden transparent WebView2 windows kept their renderers
            // compositing at full frame rate from launch, burning CPU while
            // the app idled in the tray (#1883, #1886). They are created
            // lazily on first use instead.
            #[cfg(target_os = "macos")]
            {
                let _ = windows::get_quick_translator_window();
                let _ = windows::get_writing_indicator_window();
            }
            if silently {
                // create translator window
                let _ = get_translator_window(false, false, false);
                windows::do_hide_translator_window();
                debug_println!("translator window is hidden");
            } else {
                let window = get_translator_window(false, false, false);
                window.set_focus().unwrap();
                window.show().unwrap();
            }
            if !query_accessibility_permissions() {
                if let Some(window) = app.get_webview_window(TRANSLATOR_WIN_NAME) {
                    window.minimize().unwrap();
                }
                app.notification()
                    .builder()
                    .title("Accessibility permissions")
                    .body("Please grant accessibility permissions to the app")
                    .icon("icon.png")
                    .show()
                    .unwrap();
            }
            std::thread::spawn(move || {
                #[cfg(target_os = "windows")]
                {
                    let server = Server::http("127.0.0.1:62007").unwrap();
                    launch_ipc_server(&server);
                }
                #[cfg(not(target_os = "windows"))]
                {
                    use std::path::Path;
                    let path = Path::new("/tmp/openai-translator.sock");
                    std::fs::remove_file(path).unwrap_or_default();
                    let server = Server::http_unix(path).unwrap();
                    launch_ipc_server(&server);
                }
            });

            // The translator webview stays alive in the tray. Wake its scheduler
            // from the native runtime so it does not depend on webview timers.
            let webdav_handle = app.handle().clone();
            tauri::async_runtime::spawn(async move {
                loop {
                    tokio::time::sleep(std::time::Duration::from_secs(30)).await;
                    let _ = webdav_handle.emit_to(TRANSLATOR_WIN_NAME, "webdav-sync-tick", ());
                }
            });

            let handle = app.handle().clone();
            tauri::async_runtime::spawn(async move {
                loop {
                    // MUST be the async sleep: std::thread::sleep here parks a
                    // tokio runtime worker for 10 minutes, and with enough
                    // concurrently blocked workers every tauri command (all
                    // webview IPC) hangs - the app looks frozen while the UI
                    // process is perfectly healthy.
                    tokio::time::sleep(std::time::Duration::from_secs(60 * 10)).await;
                    if !automatic_update_checks_enabled() {
                        continue;
                    }
                    let builder = handle.updater_builder();
                    let updater = builder.build().unwrap();

                    match updater.check().await {
                        Ok(Some(update)) => {
                            set_update_result(
                                &handle,
                                Some(UpdateResult {
                                    version: update.version,
                                    current_version: update.current_version,
                                    body: update.body,
                                }),
                            );
                            tray::create_tray(&handle).unwrap();
                        }
                        Ok(None) => {
                            let had_update = matches!(*UPDATE_RESULT.lock(), Some(Some(_)));
                            set_update_result(&handle, None);
                            if had_update {
                                tray::create_tray(&handle).unwrap();
                            }
                        }
                        Err(_) => {}
                    }
                }
            });
            let handle = app_handle.clone();
            PinnedFromWindowEvent::listen_any(app_handle, move |event| {
                let pinned = event.payload.pinned();
                ALWAYS_ON_TOP.store(*pinned, Ordering::Release);
                tray::create_tray(&handle).unwrap();
            });

            let handle = app_handle.clone();
            ConfigUpdatedEvent::listen_any(app_handle, move |_event| {
                clear_config_cache();
                tray::create_tray(&handle).unwrap();
            });
            Ok(())
        })
        .invoke_handler(invoke_handler)
        .build(tauri::generate_context!())
        .expect("error while building tauri application");

    #[cfg(target_os = "macos")]
    {
        let config = config::get_config_by_app(app.handle()).unwrap_or_default();
        if config.hide_the_icon_in_the_dock.unwrap_or(true) {
            app.set_activation_policy(tauri::ActivationPolicy::Accessory);
        } else {
            app.set_activation_policy(tauri::ActivationPolicy::Regular);
        }
    }

    app.run(|app, event| match event {
        tauri::RunEvent::Exit { .. } => {
            let _ = app.track_event("app_exited", None);
            app.flush_events_blocking();
        }
        tauri::RunEvent::Ready => {
            let _ = app.track_event("app_started", None);
            bind_mouse_hook();
            #[cfg(target_os = "windows")]
            insertion::watch_foreground_window();
            let handle = app.clone();
            tauri::async_runtime::spawn(async move {
                if !automatic_update_checks_enabled() {
                    return;
                }
                let builder = handle.updater_builder();
                let updater = builder.build().unwrap();

                match updater.check().await {
                    Ok(Some(update)) => {
                        set_update_result(
                            &handle,
                            Some(UpdateResult {
                                version: update.version,
                                current_version: update.current_version,
                                body: update.body,
                            }),
                        );
                        tray::create_tray(&handle).unwrap();
                        tokio::time::sleep(std::time::Duration::from_secs(3)).await;
                        show_updater_window();
                    }
                    Ok(None) => {
                        let had_update = matches!(*UPDATE_RESULT.lock(), Some(Some(_)));
                        set_update_result(&handle, None);
                        if had_update {
                            tray::create_tray(&handle).unwrap();
                        }
                    }
                    Err(_) => {}
                }
            });
        }
        tauri::RunEvent::WindowEvent {
            label,
            event: tauri::WindowEvent::CloseRequested { api, .. },
            ..
        } => {
            if label != TRANSLATOR_WIN_NAME {
                return;
            }

            windows::do_hide_translator_window();

            api.prevent_close();
        }
        tauri::RunEvent::WindowEvent {
            label,
            event: tauri::WindowEvent::Moved(position),
            ..
        } if label == TRANSLATOR_WIN_NAME => {
            windows::remember_translator_window_position(position);
        }
        #[cfg(target_os = "macos")]
        tauri::RunEvent::Reopen {
            has_visible_windows,
            ..
        } => {
            if !has_visible_windows {
                remember_active_window();
                windows::show_translator_window(false, false, false);
            }
        }
        _ => {}
    });
}
