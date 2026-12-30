// All native registrations live on the main event loop, independent of
// webview reloads, hidden windows and which window saved the settings.
use crate::{config::Config, mouse, permissions::Feature, windows, APP_HANDLE};
use global_hotkey::{
    hotkey::{Code, HotKey},
    GlobalHotKeyEvent, GlobalHotKeyManager, HotKeyState,
};
use std::cell::RefCell;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Action {
    Display,
    Translate,
    Quick,
    Write,
    Ocr,
}

impl Action {
    fn setting(self) -> &'static str {
        match self {
            Self::Display => "displayWindowHotkey",
            Self::Translate => "hotkey",
            Self::Quick => "quickTranslatorHotkey",
            Self::Write => "writingHotkey",
            Self::Ocr => "ocrHotkey",
        }
    }

    fn feature(self) -> Option<Feature> {
        match self {
            Self::Display => None,
            Self::Translate => Some(Feature::Shortcut),
            Self::Quick => Some(Feature::Quick),
            Self::Write => Some(Feature::Writing),
            Self::Ocr => Some(Feature::Ocr),
        }
    }

    fn run(self) {
        tauri::async_runtime::spawn(async move {
            match self {
                Self::Display => windows::show_translator_window_command().await,
                Self::Translate => {
                    windows::show_translator_window_with_selected_text_command().await
                }
                Self::Quick => windows::show_quick_translator_window_command().await,
                Self::Write => crate::writing::writing_command(),
                Self::Ocr => crate::ocr::start_ocr(),
            }
        });
    }
}

type Binding = (HotKey, Action);

// Match normalizeHotkey in the settings UI, including legacy dash separators.
pub fn normalize_hotkey(value: Option<&str>) -> Option<String> {
    let value = value?.trim();
    let normalized = if value.contains('+') {
        value.to_owned()
    } else {
        value.replace('-', "+")
    };
    normalized.parse::<HotKey>().ok().map(|_| normalized)
}

fn bindings(config: &Config) -> Vec<Binding> {
    let mut result = Vec::new();
    for (value, action) in [
        (&config.hotkey, Action::Translate),
        (&config.display_window_hotkey, Action::Display),
        (&config.ocr_hotkey, Action::Ocr),
        (&config.quick_translator_hotkey, Action::Quick),
        (&config.writing_hotkey, Action::Write),
    ] {
        let Some(value) = normalize_hotkey(value.as_deref()) else {
            continue;
        };
        if let Ok(key) = value.parse::<HotKey>() {
            if !result.iter().any(|(k, _)| *k == key) {
                result.push((key, action));
            }
        }
    }
    result
}

fn media(key: HotKey) -> bool {
    cfg!(target_os = "macos")
        && matches!(
            key.key,
            Code::MediaPlayPause
                | Code::MediaTrackNext
                | Code::MediaTrackPrevious
                | Code::MediaFastForward
                | Code::MediaRewind
        )
}

// Use the same parsed bindings as registration. A media shortcut may need
// Input Monitoring before the permission for its action can be used.
fn missing_permissions(
    config: &Config,
    granted: impl Fn(Feature) -> bool,
) -> Vec<(&'static str, Feature)> {
    let mut missing = Vec::new();
    if mouse::enabled(config) && !granted(Feature::Selection) {
        missing.push(("alwaysShowIcons", Feature::Selection));
    }
    for (key, action) in bindings(config) {
        let feature = if media(key) && !granted(Feature::Media) {
            Some(Feature::Media)
        } else {
            action.feature().filter(|f| !granted(*f))
        };
        if let Some(feature) = feature {
            missing.push((action.setting(), feature));
        }
    }
    missing
}

#[tauri::command]
#[specta::specta]
pub fn missing_input_permissions() -> Vec<String> {
    missing_permissions(
        &crate::config::get_config().unwrap_or_default(),
        Feature::granted,
    )
    .into_iter()
    .map(|(key, _)| key.to_owned())
    .collect()
}

#[tauri::command]
#[specta::specta]
pub fn explain_input_permission(setting: String) {
    let config = crate::config::get_config().unwrap_or_default();
    if let Some((_, feature)) = missing_permissions(&config, Feature::granted)
        .into_iter()
        .find(|(key, _)| *key == setting)
    {
        feature.require();
    }
}

#[derive(Default)]
struct State {
    manager: Option<GlobalHotKeyManager>,
    active: Vec<Binding>,
    configured: Vec<Binding>,
    selection: bool,
}
thread_local! { static STATE: RefCell<State> = RefCell::new(State::default()); }

pub fn start() {
    GlobalHotKeyEvent::set_event_handler(Some(|event: GlobalHotKeyEvent| {
        if event.state != HotKeyState::Pressed {
            return;
        }
        if let Some(app) = APP_HANDLE.get() {
            let _ = app.run_on_main_thread(move || {
                STATE.with_borrow(|state| {
                    if let Some((_, action)) = state.active.iter().find(|(k, _)| k.id() == event.id)
                    {
                        action.run();
                    }
                });
            });
        }
    }));
    refresh(false);
}

pub fn refresh(interactive: bool) {
    let config = crate::config::get_config().unwrap_or_default();
    let mut prompts = Vec::new();
    STATE.with_borrow_mut(|state| {
        prompts = state.update_config(&config, interactive);
        let desired: Vec<_> = state
            .configured
            .iter()
            .copied()
            .filter(|(key, _)| !media(*key) || Feature::Media.granted())
            .collect();
        if state.active == desired {
            return;
        }
        state.unregister();
        if desired.is_empty() {
            return;
        }
        let Ok(manager) = GlobalHotKeyManager::new() else {
            eprintln!("Failed to initialize global shortcuts");
            return;
        };
        for (key, action) in desired {
            match manager.register(key) {
                Ok(()) => state.active.push((key, action)),
                Err(err) => eprintln!("Failed to register {action:?} shortcut: {err}"),
            }
        }
        if !state.active.is_empty() {
            state.manager = Some(manager);
        }
    });
    mouse::refresh();
    // Never hold a RefCell borrow across a modal dialog's nested event loop.
    if let Some(feature) = prompts.into_iter().find(|f| !f.granted()) {
        feature.require();
    }
}

impl State {
    fn update_config(&mut self, config: &Config, interactive: bool) -> Vec<Feature> {
        let selection = mouse::enabled(config);
        let configured = bindings(config);
        let mut prompts = Vec::new();

        if interactive {
            if selection && !self.selection {
                prompts.push(Feature::Selection);
            }
            for &(key, action) in &configured {
                if !self.configured.contains(&(key, action)) {
                    if media(key) {
                        prompts.push(Feature::Media);
                    }
                    if let Some(feature) = action.feature() {
                        prompts.push(feature);
                    }
                }
            }
        }
        self.selection = selection;
        self.configured = configured;
        prompts
    }

    fn unregister(&mut self) {
        if let Some(manager) = self.manager.take() {
            for (key, _) in self.active.drain(..) {
                let _ = manager.unregister(key);
            }
        }
    }
}

pub fn stop() {
    STATE.with_borrow_mut(State::unregister);
    mouse::stop();
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn empty_or_local_only_settings_register_nothing() {
        let config = Config {
            hotkey: Some("  ".into()),
            writing_hotkey: Some("Ctrl+Shift".into()),
            writing_newline_hotkey: Some("Ctrl+Enter".into()),
            ..Config::default()
        };
        assert!(bindings(&Config::default()).is_empty());
        assert!(bindings(&config).is_empty());
    }

    #[test]
    fn shortcut_formats_match_settings() {
        assert_eq!(
            normalize_hotkey(Some(" ctrl-shift-y ")).as_deref(),
            Some("ctrl+shift+y")
        );
        assert_eq!(normalize_hotkey(Some("ctrl+-")).as_deref(), Some("ctrl+-"));
    }

    #[test]
    fn display_shortcut_needs_no_sensitive_permission() {
        let mut config = Config {
            display_window_hotkey: Some("Alt+T".into()),
            ..Config::default()
        };
        let keys = bindings(&config);
        assert_eq!(keys.len(), 1);
        assert_eq!(keys[0].1.feature(), None);
        assert!(!media(keys[0].0));
        config.display_window_hotkey = None;
        assert!(bindings(&config).is_empty());
    }

    #[test]
    fn only_newly_enabled_features_prompt() {
        let mut state = State::default();
        let mut config = Config {
            hotkey: Some("Ctrl+T".into()),
            ..Config::default()
        };
        assert!(state.update_config(&config, false).is_empty());
        assert!(state.update_config(&config, true).is_empty());
        config.ocr_hotkey = Some("Ctrl+O".into());
        assert_eq!(state.update_config(&config, true), [Feature::Ocr]);
        config.writing_hotkey = Some("Alt+W".into());
        assert_eq!(state.update_config(&config, true), [Feature::Writing]);
        assert!(state.update_config(&Config::default(), true).is_empty());
        assert!(state.configured.is_empty());
    }

    #[cfg(not(target_os = "linux"))]
    #[test]
    fn selection_is_opt_in_and_independent_of_shortcuts() {
        let mut state = State::default();
        for setting in [None, Some(false), Some(true), Some(true), Some(false), None] {
            let config = Config {
                always_show_icons: setting,
                ..Config::default()
            };
            let just_enabled = !state.selection && setting == Some(true);
            let prompts = state.update_config(&config, true);
            assert_eq!(prompts.contains(&Feature::Selection), just_enabled);
            assert_eq!(state.selection, setting == Some(true));
            assert!(state.configured.is_empty());
        }
    }

    #[test]
    fn warnings_follow_enabled_actions_and_grants() {
        let config = Config {
            display_window_hotkey: Some("Alt+D".into()),
            hotkey: Some("Alt+T".into()),
            quick_translator_hotkey: Some("Alt+Q".into()),
            ocr_hotkey: Some("Alt+O".into()),
            writing_hotkey: Some("Alt+W".into()),
            ..Config::default()
        };
        assert!(missing_permissions(&Config::default(), |_| panic!("disabled")).is_empty());
        assert!(missing_permissions(&config, |_| true).is_empty());
        assert_eq!(
            missing_permissions(&config, |_| false),
            [
                ("hotkey", Feature::Shortcut),
                ("ocrHotkey", Feature::Ocr),
                ("quickTranslatorHotkey", Feature::Quick),
                ("writingHotkey", Feature::Writing)
            ]
        );
        assert_eq!(
            missing_permissions(&config, |f| f != Feature::Ocr),
            [("ocrHotkey", Feature::Ocr)]
        );
    }

    #[cfg(target_os = "macos")]
    #[test]
    fn selection_and_media_warnings_clear_independently() {
        let config = Config {
            always_show_icons: Some(true),
            hotkey: Some("MediaPlayPause".into()),
            ..Config::default()
        };
        assert_eq!(
            missing_permissions(&config, |_| false),
            [
                ("alwaysShowIcons", Feature::Selection),
                ("hotkey", Feature::Media)
            ]
        );
        assert_eq!(
            missing_permissions(&config, |f| f != Feature::Shortcut),
            [("hotkey", Feature::Shortcut)]
        );
    }
}
