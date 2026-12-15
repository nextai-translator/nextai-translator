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

    pub fn explain(feature: Feature) {
        static SHOWING: Mutex<()> = Mutex::new(());
        let Ok(_guard) = SHOWING.try_lock() else {
            return;
        };
        if granted(feature) {
            return;
        }
        let zh = crate::config::get_config()
            .unwrap_or_default()
            .i18n
            .unwrap_or_default()
            .starts_with("zh");
        let tr = |cn, en| if zh { cn } else { en };
        let (pane, title) = match feature {
            Feature::Ocr => (
                "ScreenCapture",
                tr("屏幕与系统音频录制", "Screen & System Audio Recording"),
            ),
            Feature::Media => ("ListenEvent", tr("输入监控", "Input Monitoring")),
            _ => ("Accessibility", tr("辅助功能", "Accessibility")),
        };
        let reason = match feature {
            Feature::Selection => tr("划词浮标需要监听全局鼠标左键的按下和松开，并读取其他应用中的选中文本。关闭浮标后会停止监听。", "The selection icon watches global left-button presses and releases and reads selected text in other apps. Turning it off stops the listener."),
            Feature::Shortcut => tr("划词快捷键需要读取其他应用中的选中文本。", "The translation shortcut reads selected text in other apps."),
            Feature::Quick => tr("快速翻译需要读取选区、焦点控件、鼠标下的文字和窗口上下文。", "Quick Translator reads selected, focused and hovered text and surrounding window context."),
            Feature::Writing => tr("写作翻译需要读取并替换输入框文字，必要时会使用剪贴板。", "Writing translation reads and replaces input text and may use the clipboard."),
            Feature::Insert => tr("插入译文需要在之前的应用中模拟键盘输入。", "Inserting a translation simulates typing in the previous app."),
            Feature::Ocr => tr("截图识字需要截取当前屏幕，再识别你框选的区域，不会录音。", "OCR captures the screen to recognize the region you select. It does not record audio."),
            Feature::Media => tr("媒体键快捷键需要监听系统媒体键事件。普通组合键无需此权限。", "Media shortcuts need access to system media key events. Ordinary shortcuts do not."),
        };
        let message = if zh {
            format!("{reason}\n\n请在“系统设置 → 隐私与安全性 → {title}”中开启 NextAI Translator。授权后返回应用重试，必要时重启。取消不会影响手动翻译。")
        } else {
            format!("{reason}\n\nEnable NextAI Translator in System Settings → Privacy & Security → {title}. Return and retry, restarting if needed. You can cancel and still translate manually.")
        };
        // NSAlert is modal and must run on AppKit's main thread.
        let confirmed = unsafe {
            let string =
                |s: &str| -> id { msg_send![NSString::alloc(nil).init_str(s), autorelease] };
            let alert: id = msg_send![class!(NSAlert), new];
            let _: () = msg_send![alert, setMessageText: string(title)];
            let _: () = msg_send![alert, setInformativeText: string(&message)];
            let _: id = msg_send![alert, addButtonWithTitle: string(tr("打开系统设置", "Open System Settings"))];
            let _: id = msg_send![alert, addButtonWithTitle: string(tr("取消", "Cancel"))];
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
