// Only explicit feature use or a newly enabled setting may show UI. Startup,
// focus changes and background callbacks use granted() exclusively.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Feature {
    Selection,
    Shortcut,
    Quick,
    Writing,
    Insert,
    Ocr,
    Media,
}

impl Feature {
    pub fn granted(self) -> bool {
        #[cfg(target_os = "macos")]
        return mac::granted(self);
        #[cfg(not(target_os = "macos"))]
        true
    }

    pub fn require(self) -> bool {
        if self.granted() {
            return true;
        }
        #[cfg(target_os = "macos")]
        if let Some(app) = crate::APP_HANDLE.get() {
            let _ = app.run_on_main_thread(move || mac::explain(self));
        }
        false
    }
}

#[cfg(target_os = "macos")]
mod mac {
    use super::Feature;
    use cocoa::appkit::NSApp;
    use cocoa::base::{id, nil, YES};
    use cocoa::foundation::NSString;
    use macos_accessibility_client::accessibility::{
        application_is_trusted, application_is_trusted_with_prompt,
    };
    use objc::{class, msg_send, sel, sel_impl};
    use std::sync::Mutex;

    #[link(name = "CoreGraphics", kind = "framework")]
    extern "C" {
        fn CGPreflightScreenCaptureAccess() -> bool;
        fn CGRequestScreenCaptureAccess() -> bool;
        fn CGPreflightListenEventAccess() -> bool;
        fn CGRequestListenEventAccess() -> bool;
    }

    pub fn granted(feature: Feature) -> bool {
        match feature {
            Feature::Ocr => unsafe { CGPreflightScreenCaptureAccess() },
            Feature::Media => unsafe { CGPreflightListenEventAccess() },
            _ => application_is_trusted(),
        }
    }

    // The native alert can appear before a settings webview exists.
    // Embed the same locale resources that i18next uses.
    macro_rules! locale {
        ($lang:literal) => {
            include_str!(concat!(
                "../../src/common/i18n/locales/",
                $lang,
                "/translation.json"
            ))
        };
    }

    const LOCALES: &[(&str, &str)] = &[
        ("en", locale!("en")),
        ("zh-Hans", locale!("zh-Hans")),
        ("zh-Hant", locale!("zh-Hant")),
        ("ja", locale!("ja")),
        ("ko", locale!("ko")),
        ("th", locale!("th")),
        ("tr", locale!("tr")),
        ("pt-BR", locale!("pt-BR")),
        ("ar", locale!("ar")),
    ];

    #[derive(serde::Deserialize)]
    struct Translation {
        #[serde(rename = "Cancel")]
        cancel: String,
        #[serde(rename = "permissionDialog")]
        dialog: Dialog,
    }

    #[derive(serde::Deserialize)]
    #[serde(rename_all = "camelCase")]
    struct Dialog {
        accessibility: String,
        input_monitoring: String,
        screen_recording: String,
        open_settings: String,
        instructions: String,
        selection: String,
        shortcut: String,
        quick: String,
        writing: String,
        insert: String,
        ocr: String,
        media: String,
    }

    fn translation(language: &str) -> Translation {
        LOCALES
            .iter()
            .find(|(tag, _)| *tag == language)
            .and_then(|(_, json)| serde_json::from_str(json).ok())
            .unwrap_or_else(|| {
                serde_json::from_str(locale!("en")).expect("English permission dialog")
            })
    }

    #[test]
    fn permission_dialog_locales_are_complete() {
        for (tag, json) in LOCALES {
            let t: Translation = serde_json::from_str(json).expect(tag);
            assert_eq!(
                t.dialog.instructions.matches("{{permission}}").count(),
                1,
                "{tag}"
            );
            assert!(
                !t.cancel.is_empty() && !t.dialog.open_settings.is_empty(),
                "{tag}"
            );
        }
        assert_eq!(translation("unknown").cancel, translation("en").cancel);
    }

    pub fn explain(feature: Feature) {
        static SHOWING: Mutex<()> = Mutex::new(());
        let Ok(_guard) = SHOWING.try_lock() else {
            return;
        };
        if granted(feature) {
            return;
        }
        let config = crate::config::get_config().unwrap_or_default();
        let t = translation(config.i18n.as_deref().unwrap_or("en"));
        let dialog = &t.dialog;
        let (pane, title) = match feature {
            Feature::Ocr => ("ScreenCapture", &dialog.screen_recording),
            Feature::Media => ("ListenEvent", &dialog.input_monitoring),
            _ => ("Accessibility", &dialog.accessibility),
        };
        let reason = match feature {
            Feature::Selection => &dialog.selection,
            Feature::Shortcut => &dialog.shortcut,
            Feature::Quick => &dialog.quick,
            Feature::Writing => &dialog.writing,
            Feature::Insert => &dialog.insert,
            Feature::Ocr => &dialog.ocr,
            Feature::Media => &dialog.media,
        };
        let instructions = dialog.instructions.replace("{{permission}}", title);
        let message = format!("{reason}\n\n{instructions}");
        // NSAlert is modal and must run on AppKit's main thread.
        let confirmed = unsafe {
            let string =
                |s: &str| -> id { msg_send![NSString::alloc(nil).init_str(s), autorelease] };
            let alert: id = msg_send![class!(NSAlert), new];
            let _: () = msg_send![alert, setMessageText: string(title)];
            let _: () = msg_send![alert, setInformativeText: string(&message)];
            let _: id = msg_send![alert, addButtonWithTitle: string(&dialog.open_settings)];
            let _: id = msg_send![alert, addButtonWithTitle: string(&t.cancel)];
            let _: () = msg_send![NSApp(), activateIgnoringOtherApps: YES];
            let response: isize = msg_send![alert, runModal];
            let _: () = msg_send![alert, release];
            response == 1000
        };
        if !confirmed {
            return;
        }
        match feature {
            Feature::Ocr => unsafe {
                CGRequestScreenCaptureAccess();
            },
            Feature::Media => unsafe {
                CGRequestListenEventAccess();
            },
            _ => {
                application_is_trusted_with_prompt();
            }
        }
        let _ = std::process::Command::new("open")
            .arg(format!(
                "x-apple.systempreferences:com.apple.preference.security?Privacy_{pane}"
            ))
            .spawn();
    }
}
