//! System notifications: shown with an id, withdrawn by it, and telling the app when one is clicked or one of its
//! buttons is pressed. Where a click takes the app, and what a button does, is the interface's business
//! (`@koe/platform`'s service navigates or answers); here a click is only the id of the notification, and a button
//! the id of the notification with the id of the button.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

#[cfg(any(all(unix, not(target_os = "macos")), all(test, target_os = "macos")))]
mod freedesktop;

/// A notification as the system shows it. Its texts come already translated.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SystemNotification {
    pub id: String,
    pub title: String,
    pub body: String,
    pub sound: NotificationSound,
    /// Its buttons, in order, where the system's notification server has them (freedesktop's `actions`
    /// capability); without it the notification only opens. Empty: it only opens.
    pub actions: Vec<NotificationAction>,
}

/// A button of a notification: the id the app hears when it is pressed, and its text, already translated.
#[derive(Debug, Clone, PartialEq, Eq, serde::Deserialize)]
pub struct NotificationAction {
    pub id: String,
    pub label: String,
}

/// The freedesktop action of a click on the notification itself: no button may take its id.
const DEFAULT_ACTION: &str = "default";

/// The sound a notification plays (Settings › Notifications): the system's own, none, or one of
/// a short list of tones of the system's sound theme.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum NotificationSound {
    /// Whatever the system plays for a notification: what the app did before the setting existed.
    #[default]
    System,
    None,
    Message,
    Bell,
    Complete,
}

impl NotificationSound {
    /// The sound of the interface's id (`system`, `none`, `message`, `bell`, `complete`); an unknown one is the
    /// system's, so an id from a newer interface still plays something.
    pub fn from_id(id: Option<&str>) -> Self {
        match id {
            Some("none") => Self::None,
            Some("message") => Self::Message,
            Some("bell") => Self::Bell,
            Some("complete") => Self::Complete,
            _ => Self::System,
        }
    }

    /// The name in the freedesktop sound naming spec, for the `sound-name` hint.
    #[cfg_attr(not(all(unix, not(target_os = "macos"))), allow(dead_code))]
    fn freedesktop_name(self) -> Option<&'static str> {
        match self {
            Self::Message => Some("message-new-instant"),
            Self::Bell => Some("bell"),
            Self::Complete => Some("complete"),
            Self::System | Self::None => None,
        }
    }

    /// Audition the same sound event without posting or replacing a notification.
    pub fn preview(self) -> Result<(), String> {
        if self == Self::None {
            return Ok(());
        }
        #[cfg(windows)]
        {
            use windows_sys::Win32::Media::Audio::{PlaySoundW, SND_ALIAS, SND_ASYNC};
            let event = self
                .windows_name()
                .unwrap_or("ms-winsoundevent:Notification.Default");
            let name: Vec<u16> = event
                .trim_start_matches("ms-winsoundevent:")
                .encode_utf16()
                .chain([0])
                .collect();
            // SAFETY: name is a terminated alias. PlaySound copies it before returning.
            if unsafe { PlaySoundW(name.as_ptr(), std::ptr::null_mut(), SND_ALIAS | SND_ASYNC) }
                == 0
            {
                return Err("PlaySoundW failed".into());
            }
        }
        #[cfg(all(unix, not(target_os = "macos")))]
        {
            let name = self.freedesktop_name().unwrap_or("message");
            let status = std::process::Command::new("canberra-gtk-play")
                .args(["--id", name])
                .status()
                .map_err(|e| e.to_string())?;
            if !status.success() {
                return Err(status.to_string());
            }
        }
        Ok(())
    }

    /// The sound of a Windows toast (`ms-winsoundevent:`), for its `audio` element.
    #[cfg_attr(not(windows), allow(dead_code))]
    fn windows_name(self) -> Option<&'static str> {
        match self {
            Self::Message => Some("ms-winsoundevent:Notification.IM"),
            Self::Bell => Some("ms-winsoundevent:Notification.Reminder"),
            Self::Complete => Some("ms-winsoundevent:Notification.Mail"),
            Self::System | Self::None => None,
        }
    }

    /// The name of a macOS system sound (development only).
    #[cfg_attr(not(target_os = "macos"), allow(dead_code))]
    fn macos_name(self) -> Option<&'static str> {
        match self {
            Self::Message => Some("Glass"),
            Self::Bell => Some("Ping"),
            Self::Complete => Some("Hero"),
            Self::System | Self::None => None,
        }
    }
}

/// Whether the system lets the app show notifications (Settings › Notifications).
#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Serialize)]
#[serde(rename_all = "snake_case")]
pub enum NotificationPermission {
    Allowed,
    Denied,
}

/// The system's permission for the app's notifications. Linux and the BSDs have none to ask: always allowed. On
/// macOS (development only) `mac-notification-sys` cannot read it: it says allowed, so the section offers no button
/// that could do nothing. On Windows only an explicit user or app opt-out shows the settings button.
pub fn notification_permission() -> NotificationPermission {
    #[cfg(windows)]
    {
        toasts::permission()
    }
    #[cfg(not(windows))]
    {
        NotificationPermission::Allowed
    }
}

/// Opens the system's notification settings, for a permission denied. Nothing to open on Linux.
pub fn open_notification_settings() -> Result<(), NotificationError> {
    #[cfg(target_os = "macos")]
    let page = Some("x-apple.systempreferences:com.apple.preference.notifications");
    #[cfg(windows)]
    let page = Some("ms-settings:notifications");
    #[cfg(not(any(target_os = "macos", windows)))]
    let page: Option<&str> = None;
    match page {
        Some(page) => {
            open::that_detached(page).map_err(|e| NotificationError::System(e.to_string()))
        }
        None => Ok(()),
    }
}

#[derive(Debug, thiserror::Error)]
pub enum NotificationError {
    /// The system's notification service refused it or is not there (no D-Bus notification server, say).
    #[error("the system could not show the notification: {0}")]
    System(String),
}

/// What to run when the notification is clicked (`None`) or one of its buttons pressed (`Some` of its id).
pub type Clicked = Box<dyn FnOnce(Option<&str>) + Send + 'static>;

/// What the app runs on a click or a button: the notification's id, and the button's when one was pressed.
pub type OnClick = dyn Fn(&str, Option<&str>) + Send + Sync;

/// How showing a notification went, told when the system answers.
pub type ShowResult = tokio::sync::oneshot::Receiver<Result<(), NotificationError>>;

/// What a system did with a notification it was handed.
pub enum Shown {
    /// It took it (macOS, Windows).
    Now,
    /// It is being shown out of the caller's way (the freedesktop notifications, on the notifier's thread): the
    /// result comes when the notification server answers, and never while it does not.
    Later(ShowResult),
}

/// One system's way of showing notifications.
pub trait NotificationBackend: Send + Sync {
    /// Shows `notification`; `clicked` runs (on any thread) if the user clicks it or presses one of its buttons.
    fn show(
        &self,
        notification: &SystemNotification,
        clicked: Clicked,
    ) -> Result<Shown, NotificationError>;
    /// Takes the notification `id` away, if the system can.
    fn withdraw(&self, id: &str);
    /// Takes away every notification it showed that is still there, if the system can: at the app's end, so the
    /// next run neither leaves one whose alert was resolved nor shows a second copy of one still in force.
    fn withdraw_all(&self) {}
    /// Whether the notifications can carry buttons now. Without them a notification only opens.
    fn supports_actions(&self) -> bool {
        false
    }
}

/// The notifications of the app over a [`NotificationBackend`]. A notification shown again with the same id
/// replaces the first; a click on one that was withdrawn or replaced is ignored, so the app never goes where it
/// no longer should, nor answers what it no longer should. The buttons go only where the backend has them: elsewhere
/// the notification only opens.
pub struct Notifier {
    backend: Arc<dyn NotificationBackend>,
    on_click: Arc<OnClick>,
    /// The notifications shown, by id, with the generation of the last one: only its click counts.
    shown: Arc<Mutex<HashMap<String, u64>>>,
    next: Mutex<u64>,
}

impl Notifier {
    pub fn new(
        backend: Arc<dyn NotificationBackend>,
        on_click: impl Fn(&str, Option<&str>) + Send + Sync + 'static,
    ) -> Self {
        Self {
            backend,
            on_click: Arc::new(on_click),
            shown: Arc::default(),
            next: Mutex::new(0),
        }
    }

    /// Shows `notification`: an error if the system refused it at once, or how it went later (see [`Shown`]).
    pub fn show(&self, mut notification: SystemNotification) -> Result<Shown, NotificationError> {
        // A button with no id, or with the click's own, could not be told apart: it goes.
        notification
            .actions
            .retain(|action| !action.id.is_empty() && action.id != DEFAULT_ACTION);
        if !notification.actions.is_empty() && !self.backend.supports_actions() {
            notification.actions.clear();
        }
        let generation = {
            let mut next = self.next.lock().unwrap();
            *next += 1;
            *next
        };
        if self
            .shown
            .lock()
            .unwrap()
            .insert(notification.id.clone(), generation)
            .is_some()
        {
            self.backend.withdraw(&notification.id);
        }
        let shown = Arc::clone(&self.shown);
        let on_click = Arc::clone(&self.on_click);
        let id = notification.id.clone();
        let buttons: Vec<String> = notification.actions.iter().map(|a| a.id.clone()).collect();
        let clicked: Clicked = Box::new(move |action| {
            // A button the notification does not have (a server that made one up) is a click on it.
            let action = action.filter(|action| buttons.iter().any(|b| b == action));
            let current = {
                let mut shown = shown.lock().unwrap();
                let current = shown.get(&id) == Some(&generation);
                if current {
                    shown.remove(&id);
                }
                current
            };
            if current {
                on_click(&id, action);
            }
        });
        let result = self.backend.show(&notification, clicked);
        if result.is_err() {
            let mut shown = self.shown.lock().unwrap();
            if shown.get(&notification.id) == Some(&generation) {
                shown.remove(&notification.id);
            }
        }
        result
    }

    pub fn withdraw(&self, id: &str) {
        self.shown.lock().unwrap().remove(id);
        self.backend.withdraw(id);
    }

    /// Takes away every notification still shown, at the app's end: what the system keeps on screen would outlive
    /// the app, and the next run does not know it. A click that comes after is ignored.
    pub fn withdraw_all(&self) {
        self.shown.lock().unwrap().clear();
        self.backend.withdraw_all();
    }
}

/// The system's notifications: the freedesktop notifications over D-Bus on Linux (and the BSDs), `mac-notification-sys`
/// on macOS (only for developing on a Mac: the Mac's own app is the Swift one), toasts on Windows.
#[derive(Default)]
pub struct SystemNotifications {
    /// The freedesktop notifications ([`freedesktop`]): one connection to the notification server, kept while it is
    /// open, and every call to the server on the notifier's own thread.
    #[cfg(all(unix, not(target_os = "macos")))]
    freedesktop: freedesktop::Notifications,
    #[cfg(windows)]
    toasts: toasts::Toasts,
}

#[cfg(all(unix, not(target_os = "macos")))]
impl NotificationBackend for SystemNotifications {
    /// Handed to the notifier's thread, which shows it: the window never waits for the server. The `default` action
    /// is the click on the notification itself; the others, its buttons.
    fn show(
        &self,
        notification: &SystemNotification,
        clicked: Clicked,
    ) -> Result<Shown, NotificationError> {
        Ok(Shown::Later(
            self.freedesktop.show(notification.clone(), clicked),
        ))
    }

    fn withdraw(&self, id: &str) {
        self.freedesktop.withdraw(id);
    }

    /// At the app's end: handed to the notifier's thread, without waiting for it.
    fn withdraw_all(&self) {
        self.freedesktop.withdraw_all();
    }

    /// The buttons always go to the notifier's thread, which asks the server for its `actions` capability before each
    /// notification and drops them there where it has none: asking here would make the window wait for the server.
    fn supports_actions(&self) -> bool {
        true
    }
}

#[cfg(target_os = "macos")]
impl NotificationBackend for SystemNotifications {
    fn show(
        &self,
        notification: &SystemNotification,
        clicked: Clicked,
    ) -> Result<Shown, NotificationError> {
        let title = notification.title.clone();
        let body = notification.body.clone();
        let sound = notification.sound.macos_name();
        // `wait_for_click` blocks until the user acts: on its own thread.
        std::thread::spawn(move || {
            ensure_macos_application();
            let mut shown = mac_notification_sys::Notification::new();
            shown.title(&title).message(&body).wait_for_click(true);
            if let Some(sound) = sound {
                shown.sound(sound);
            }
            let response = shown.send();
            if let Ok(mac_notification_sys::NotificationResponse::Click) = response {
                clicked(None);
            }
        });
        Ok(Shown::Now)
    }

    /// Not withdrawn from the screen on macOS (development only); its click is ignored by [`Notifier`].
    fn withdraw(&self, _id: &str) {}
}

/// The desktop app's identifier (`identifier` in `src-tauri/tauri.conf.json`): its bundle identifier on macOS, its
/// AppUserModelID on Windows.
#[cfg(any(target_os = "macos", windows))]
const APP_IDENTIFIER: &str = "ai.koecode.desktop";

/// Sets, once and before the first notification, the app macOS shows the notifications as
/// ([`macos_notification_app`]). Without it `mac-notification-sys` looks one up with the AppleScript
/// `get id of application "use_default"`, and macOS asks the user «Where is use_default?». The crate takes one try
/// only (a `Once` inside it, spent even when the app is not found), so the app is chosen before it is set.
#[cfg(target_os = "macos")]
fn ensure_macos_application() {
    static SET: std::sync::Once = std::sync::Once::new();
    SET.call_once(|| {
        let _ = mac_notification_sys::set_application(&macos_notification_app());
    });
}

/// The bundle identifier the notifications go as. A bundled app (run from its `.app`) keeps its own. A run without a
/// bundle (`tauri dev`, which may still embed the identifier in the binary) goes as KoeCode's app when the system
/// has one registered, else as Terminal: an app every Mac has, which `set_application` needs to find (a process
/// without a bundle cannot post notifications as itself), and the one a `tauri dev` run is started from.
#[cfg(target_os = "macos")]
fn macos_notification_app() -> String {
    use objc2_app_kit::NSWorkspace;
    use objc2_foundation::{NSBundle, NSString};
    let bundle = NSBundle::mainBundle();
    if bundle.bundlePath().to_string().ends_with(".app") {
        if let Some(id) = bundle.bundleIdentifier() {
            return id.to_string();
        }
    }
    let ours = NSString::from_str(APP_IDENTIFIER);
    if NSWorkspace::sharedWorkspace()
        .URLForApplicationWithBundleIdentifier(&ours)
        .is_some()
    {
        return APP_IDENTIFIER.to_owned();
    }
    "com.apple.Terminal".to_owned()
}

/// Windows' toasts (WinRT `ToastNotification`), as the app's AppUserModelID [`toasts::APP_ID`]: each tagged with
/// its id, so it can be withdrawn, in the app's group, so all can; a click on it or on one of its buttons is its
/// `Activated` event, while the app runs.
#[cfg(windows)]
mod toasts {
    use std::collections::HashMap;
    use std::sync::{Arc, Mutex};

    use sha2::{Digest as _, Sha256};
    use windows::core::{IInspectable, Interface as _, HSTRING};
    use windows::Data::Xml::Dom::XmlDocument;
    use windows::Foundation::TypedEventHandler;
    use windows::UI::Notifications::{
        NotificationSetting, ToastActivatedEventArgs, ToastDismissedEventArgs, ToastNotification,
        ToastNotificationManager,
    };

    use super::{
        Clicked, NotificationBackend, NotificationError, NotificationPermission, NotificationSound,
        Shown, SystemNotification,
    };

    /// The app's AppUserModelID: its identifier (`tauri.conf.json`), the one its Start menu shortcut carries. The
    /// process takes it and registers it for the user ([`register`]), so its toasts show as KoeCode's also before
    /// an installer made the shortcut.
    pub const APP_ID: &str = super::APP_IDENTIFIER;
    /// The group every toast of the app is in.
    const GROUP: &str = "koecode";
    /// The name the toasts show for the app.
    const DISPLAY_NAME: &str = "KoeCode";

    /// Makes [`APP_ID`] this process's, registered for the user (`HKCU\Software\Classes\AppUserModelId`, how
    /// an app without a package gives its toasts a name). Once per process.
    fn register() -> Result<(), NotificationError> {
        static DONE: std::sync::OnceLock<Result<(), String>> = std::sync::OnceLock::new();
        DONE.get_or_init(|| {
            let key = windows_registry::CURRENT_USER
                .create(format!(r"Software\Classes\AppUserModelId\{APP_ID}"))
                .map_err(|e| e.to_string())?;
            key.set_string("DisplayName", DISPLAY_NAME)
                .map_err(|e| e.to_string())?;
            let id: Vec<u16> = APP_ID.encode_utf16().chain([0]).collect();
            // SAFETY: `id` is a NUL-terminated UTF-16 string that outlives the call.
            let result = unsafe {
                windows_sys::Win32::UI::Shell::SetCurrentProcessExplicitAppUserModelID(id.as_ptr())
            };
            windows::core::HRESULT(result).ok().map_err(|e| e.message())
        })
        .clone()
        .map_err(NotificationError::System)
    }

    fn system(error: windows::core::Error) -> NotificationError {
        NotificationError::System(error.message())
    }

    /// Runs `work`, the toasts' WinRT, in the multithreaded apartment (MTA), and answers what it answers.
    ///
    /// `ToastNotificationManager` and `ToastNotification` are registered for the MTA alone. Called from a
    /// single-threaded apartment (STA), as the app's main thread is (Tauri runs its synchronous commands there,
    /// inside WebView2's handler of the request), COM does not call them directly: it marshals the call to the MTA
    /// and waits for the answer in its modal loop, which dispatches the thread's `WM_PAINT`. tao runs the app's event
    /// handler from the `WM_PAINT` of its thread's event window, so the event loop ran again inside the command, and
    /// waited forever for the plugins' lock (`PluginStore`) that the command itself holds. The same call from an STA
    /// with nothing of its own to run again (PowerShell) only waits: about 160 ms the first time.
    ///
    /// In the MTA the calls are direct, with no proxy and no modal loop: the caller's thread dispatches nothing,
    /// whoever it is. A thread already in the MTA runs `work` itself; any other waits for a thread of the MTA that
    /// runs it, without pumping its messages. The MTA is kept for the whole process: the toasts shown live in it, with
    /// their handlers of a click.
    fn in_mta<T: Send>(work: impl FnOnce() -> T + Send) -> T {
        use windows_sys::Win32::System::Com::{
            CoGetApartmentType, CoIncrementMTAUsage, APTTYPE, APTTYPEQUALIFIER, APTTYPE_MTA,
        };
        static KEPT: std::sync::OnceLock<()> = std::sync::OnceLock::new();
        KEPT.get_or_init(|| {
            let mut cookie = std::ptr::null_mut();
            // SAFETY: `cookie` is written by the call. It is never given back: the MTA lasts as the process.
            // A failure leaves a thread without COM to join the MTA when it first calls WinRT, as before.
            let _ = unsafe { CoIncrementMTAUsage(&mut cookie) };
        });
        let mut kind: APTTYPE = 0;
        let mut qualifier: APTTYPEQUALIFIER = 0;
        // SAFETY: both are written by the call. With the MTA kept, a thread without COM of its own is in it (the
        // implicit MTA); an STA, or a thread whose COM fails, goes to another.
        let in_mta =
            unsafe { CoGetApartmentType(&mut kind, &mut qualifier) } >= 0 && kind == APTTYPE_MTA;
        if in_mta {
            return work();
        }
        std::thread::scope(|scope| match scope.spawn(work).join() {
            Ok(answer) => answer,
            Err(panic) => std::panic::resume_unwind(panic),
        })
    }

    /// A toast's tag for the notification `id`: tags hold 64 characters at most, so the first 32 hex digits of
    /// its SHA-256.
    pub fn tag(id: &str) -> String {
        Sha256::digest(id.as_bytes())[..16]
            .iter()
            .map(|byte| format!("{byte:02x}"))
            .collect()
    }

    /// `text` escaped for an XML attribute or element.
    pub fn escape(text: &str) -> String {
        text.replace('&', "&amp;")
            .replace('<', "&lt;")
            .replace('>', "&gt;")
            .replace('"', "&quot;")
            .replace('\'', "&apos;")
    }

    /// The toast's XML: title, body, its buttons (each with its id as the arguments) and its sound. A click on the
    /// toast itself has no arguments.
    pub fn xml(notification: &SystemNotification) -> String {
        let mut xml = format!(
            "<toast><visual><binding template=\"ToastGeneric\"><text>{}</text><text>{}</text></binding></visual>",
            escape(&notification.title),
            escape(&notification.body)
        );
        if !notification.actions.is_empty() {
            xml.push_str("<actions>");
            for action in &notification.actions {
                xml.push_str(&format!(
                    "<action content=\"{}\" arguments=\"{}\" activationType=\"foreground\"/>",
                    escape(&action.label),
                    escape(&action.id)
                ));
            }
            xml.push_str("</actions>");
        }
        match notification.sound {
            NotificationSound::System => {}
            NotificationSound::None => xml.push_str("<audio silent=\"true\"/>"),
            named => {
                if let Some(src) = named.windows_name() {
                    xml.push_str(&format!("<audio src=\"{src}\"/>"));
                }
            }
        }
        xml.push_str("</toast>");
        xml
    }

    /// Only an explicit user or application setting means the user switched off toasts.
    pub fn permission() -> NotificationPermission {
        if register().is_err() {
            return NotificationPermission::Allowed;
        }
        let setting = in_mta(|| {
            ToastNotificationManager::CreateToastNotifierWithId(&HSTRING::from(APP_ID))
                .and_then(|notifier| notifier.Setting())
        });
        match setting {
            Ok(
                NotificationSetting::DisabledForApplication | NotificationSetting::DisabledForUser,
            ) => NotificationPermission::Denied,
            _ => NotificationPermission::Allowed,
        }
    }

    /// The toasts shown that may still be clicked, by id: the system only tells a click while its toast object
    /// lives.
    #[derive(Default)]
    pub struct Toasts {
        shown: Arc<Mutex<HashMap<String, ToastNotification>>>,
    }

    impl Toasts {
        fn forget(
            shown: &Mutex<HashMap<String, ToastNotification>>,
            id: &str,
            toast: &ToastNotification,
        ) {
            let mut shown = shown.lock().unwrap();
            if shown.get(id) == Some(toast) {
                shown.remove(id);
            }
        }

        /// [`NotificationBackend::show`]'s WinRT, in the MTA ([`in_mta`]).
        fn show_in_mta(
            &self,
            notification: &SystemNotification,
            clicked: Clicked,
        ) -> Result<(), NotificationError> {
            let document = XmlDocument::new().map_err(system)?;
            document
                .LoadXml(&HSTRING::from(xml(notification)))
                .map_err(system)?;
            let toast = ToastNotification::CreateToastNotification(&document).map_err(system)?;
            toast
                .SetTag(&HSTRING::from(tag(&notification.id)))
                .map_err(system)?;
            toast.SetGroup(&HSTRING::from(GROUP)).map_err(system)?;

            let id = notification.id.clone();
            let clicked = Mutex::new(Some(clicked));
            let shown = Arc::clone(&self.shown);
            toast
                .Activated(&TypedEventHandler::<ToastNotification, IInspectable>::new(
                    move |toast, args| {
                        let action = args
                            .as_ref()
                            .and_then(|args| args.cast::<ToastActivatedEventArgs>().ok())
                            .and_then(|args| args.Arguments().ok())
                            .map(|arguments| arguments.to_string())
                            .filter(|arguments| !arguments.is_empty());
                        if let Some(toast) = toast.as_ref() {
                            Toasts::forget(&shown, &id, toast);
                        }
                        if let Some(clicked) = clicked.lock().unwrap().take() {
                            clicked(action.as_deref());
                        }
                        Ok(())
                    },
                ))
                .map_err(system)?;
            let id = notification.id.clone();
            let shown = Arc::clone(&self.shown);
            toast
                .Dismissed(&TypedEventHandler::<
                    ToastNotification,
                    ToastDismissedEventArgs,
                >::new(move |toast, _| {
                    if let Some(toast) = toast.as_ref() {
                        Toasts::forget(&shown, &id, toast);
                    }
                    Ok(())
                }))
                .map_err(system)?;
            self.shown
                .lock()
                .unwrap()
                .insert(notification.id.clone(), toast.clone());
            let shown = ToastNotificationManager::CreateToastNotifierWithId(&HSTRING::from(APP_ID))
                .and_then(|notifier| notifier.Show(&toast))
                .map_err(system);
            if shown.is_err() {
                Toasts::forget(&self.shown, &notification.id, &toast);
            }
            shown
        }
    }

    impl NotificationBackend for Toasts {
        fn show(
            &self,
            notification: &SystemNotification,
            clicked: Clicked,
        ) -> Result<Shown, NotificationError> {
            register()?;
            in_mta(|| self.show_in_mta(notification, clicked)).map(|()| Shown::Now)
        }

        fn withdraw(&self, id: &str) {
            self.shown.lock().unwrap().remove(id);
            in_mta(|| {
                if let Ok(history) = ToastNotificationManager::History() {
                    let _ = history.RemoveGroupedTagWithId(
                        &HSTRING::from(tag(id)),
                        &HSTRING::from(GROUP),
                        &HSTRING::from(APP_ID),
                    );
                }
            });
        }

        fn withdraw_all(&self) {
            self.shown.lock().unwrap().clear();
            in_mta(|| {
                if let Ok(history) = ToastNotificationManager::History() {
                    let _ =
                        history.RemoveGroupWithId(&HSTRING::from(GROUP), &HSTRING::from(APP_ID));
                }
            });
        }

        fn supports_actions(&self) -> bool {
            true
        }
    }
}

#[cfg(windows)]
impl NotificationBackend for SystemNotifications {
    fn show(
        &self,
        notification: &SystemNotification,
        clicked: Clicked,
    ) -> Result<Shown, NotificationError> {
        self.toasts.show(notification, clicked)
    }

    fn withdraw(&self, id: &str) {
        self.toasts.withdraw(id);
    }

    fn withdraw_all(&self) {
        self.toasts.withdraw_all();
    }

    fn supports_actions(&self) -> bool {
        self.toasts.supports_actions()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[cfg(windows)]
    #[test]
    fn a_toast_carries_its_texts_buttons_and_sound_escaped() {
        let notification = SystemNotification {
            id: "session:1".into(),
            title: "Permiso <Bash>".into(),
            body: "rm \"a\" & 'b'".into(),
            sound: NotificationSound::Bell,
            actions: vec![NotificationAction {
                id: "allow".into(),
                label: "Permitir".into(),
            }],
        };
        assert_eq!(
            toasts::xml(&notification),
            "<toast><visual><binding template=\"ToastGeneric\"><text>Permiso &lt;Bash&gt;</text>\
             <text>rm &quot;a&quot; &amp; &apos;b&apos;</text></binding></visual><actions>\
             <action content=\"Permitir\" arguments=\"allow\" activationType=\"foreground\"/></actions>\
             <audio src=\"ms-winsoundevent:Notification.Reminder\"/></toast>"
        );
        let silent = SystemNotification {
            sound: NotificationSound::None,
            actions: Vec::new(),
            ..notification
        };
        assert!(toasts::xml(&silent).ends_with("</visual><audio silent=\"true\"/></toast>"));
        let tag = toasts::tag(&"x".repeat(300));
        assert_eq!(tag.len(), 32);
        assert_eq!(tag, toasts::tag(&"x".repeat(300)));
        assert_ne!(tag, toasts::tag("y"));
    }

    /// A toast reaches the Action Center and is withdrawn from it. It needs the user's desktop session (not an SSH
    /// one, which has no Action Center), so it runs by hand there: `cargo test -p koe-platform -- --ignored toast`.
    #[cfg(windows)]
    #[test]
    #[ignore = "it shows a toast: run by hand in a desktop session"]
    fn a_toast_shown_is_in_the_action_center_until_withdrawn() {
        use windows::core::HSTRING;
        use windows::UI::Notifications::ToastNotificationManager;

        let in_center = |id: &str| {
            let history = ToastNotificationManager::History()
                .and_then(|history| history.GetHistoryWithId(&HSTRING::from(toasts::APP_ID)))
                .unwrap();
            history
                .into_iter()
                .any(|toast| toast.Tag().unwrap() == toasts::tag(id).as_str())
        };
        assert_eq!(notification_permission(), NotificationPermission::Allowed);
        let toasts = SystemNotifications::default();
        let notification = SystemNotification {
            id: "koe-platform-test".into(),
            title: "KoeCode".into(),
            body: "Prueba de notificaciones de Windows".into(),
            sound: NotificationSound::None,
            actions: vec![NotificationAction {
                id: "ok".into(),
                label: "Vale".into(),
            }],
        };
        toasts.show(&notification, Box::new(|_| {})).unwrap();
        assert!(in_center(&notification.id));
        std::thread::sleep(std::time::Duration::from_secs(3));
        toasts.withdraw(&notification.id);
        assert!(!in_center(&notification.id));
    }

    /// A test binary has no bundle: its notifications would go as KoeCode's registered app or as Terminal, never
    /// through the crate's own lookup of «use_default». Nothing is shown.
    #[cfg(target_os = "macos")]
    #[test]
    fn an_unbundled_run_goes_as_koecode_or_terminal() {
        let app = macos_notification_app();
        assert!(
            app == APP_IDENTIFIER || app == "com.apple.Terminal",
            "{app}"
        );
    }

    /// Where a «server» that answers later tells how a notification went.
    type Answer = tokio::sync::oneshot::Sender<Result<(), NotificationError>>;

    /// Keeps what is shown and lets the test click it or press one of its buttons.
    #[derive(Default)]
    struct Recorder {
        shown: Mutex<Vec<(SystemNotification, Option<Clicked>)>>,
        withdrawn: Mutex<Vec<String>>,
        fail: Mutex<bool>,
        /// Whether the «server» has buttons.
        actions: Mutex<bool>,
        /// When set, the «server» answers later, as the freedesktop notifications do: each answer goes here.
        answers_later: Mutex<Option<std::sync::mpsc::Sender<Answer>>>,
    }

    impl Recorder {
        fn click(&self, index: usize) {
            let clicked = self.shown.lock().unwrap()[index].1.take().unwrap();
            clicked(None);
        }

        fn press(&self, index: usize, action: &str) {
            let clicked = self.shown.lock().unwrap()[index].1.take().unwrap();
            clicked(Some(action));
        }
    }

    impl NotificationBackend for Recorder {
        fn show(
            &self,
            n: &SystemNotification,
            clicked: Clicked,
        ) -> Result<Shown, NotificationError> {
            if *self.fail.lock().unwrap() {
                return Err(NotificationError::System("no server".into()));
            }
            self.shown.lock().unwrap().push((n.clone(), Some(clicked)));
            if let Some(answers) = &*self.answers_later.lock().unwrap() {
                let (answer, result) = tokio::sync::oneshot::channel();
                answers.send(answer).unwrap();
                return Ok(Shown::Later(result));
            }
            Ok(Shown::Now)
        }

        fn withdraw(&self, id: &str) {
            self.withdrawn.lock().unwrap().push(id.to_owned());
        }

        /// Takes away, in the order shown, each notification not taken away already.
        fn withdraw_all(&self) {
            let shown: Vec<String> = self
                .shown
                .lock()
                .unwrap()
                .iter()
                .map(|(n, _)| n.id.clone())
                .collect();
            let mut withdrawn = self.withdrawn.lock().unwrap();
            for id in shown {
                if !withdrawn.contains(&id) {
                    withdrawn.push(id);
                }
            }
        }

        fn supports_actions(&self) -> bool {
            *self.actions.lock().unwrap()
        }
    }

    /// The clicks heard: the notification's id, with `#` and the button's when one was pressed.
    type Clicks = Arc<Mutex<Vec<String>>>;

    fn notifier() -> (Arc<Recorder>, Clicks, Notifier) {
        let backend = Arc::new(Recorder::default());
        let clicks = Arc::new(Mutex::new(Vec::new()));
        let seen = Arc::clone(&clicks);
        let notifier = Notifier::new(backend.clone(), move |id, action| {
            let heard = match action {
                Some(action) => format!("{id}#{action}"),
                None => id.to_owned(),
            };
            seen.lock().unwrap().push(heard)
        });
        (backend, clicks, notifier)
    }

    fn with_buttons(id: &str, buttons: &[&str]) -> SystemNotification {
        SystemNotification {
            actions: buttons
                .iter()
                .map(|b| NotificationAction {
                    id: (*b).to_owned(),
                    label: b.to_uppercase(),
                })
                .collect(),
            ..notification(id)
        }
    }

    fn notification(id: &str) -> SystemNotification {
        SystemNotification {
            id: id.into(),
            title: "Title".into(),
            body: "Body".into(),
            sound: NotificationSound::System,
            actions: Vec::new(),
        }
    }

    #[test]
    fn a_sound_id_names_its_sound_and_an_unknown_one_is_the_systems() {
        assert_eq!(NotificationSound::from_id(None), NotificationSound::System);
        assert_eq!(
            NotificationSound::from_id(Some("system")),
            NotificationSound::System
        );
        assert_eq!(
            NotificationSound::from_id(Some("none")),
            NotificationSound::None
        );
        assert_eq!(
            NotificationSound::from_id(Some("bell")),
            NotificationSound::Bell
        );
        assert_eq!(
            NotificationSound::from_id(Some("chime-2030")),
            NotificationSound::System
        );
        assert_eq!(
            NotificationSound::Message.freedesktop_name(),
            Some("message-new-instant")
        );
        assert_eq!(NotificationSound::None.freedesktop_name(), None);
    }

    /// Windows' permission is the toasts' setting (`toasts::permission`), which the desktop session tells.
    #[cfg(not(windows))]
    #[test]
    fn the_permission_on_linux_is_always_allowed() {
        assert_eq!(notification_permission(), NotificationPermission::Allowed);
    }

    #[test]
    fn a_click_tells_the_notifications_id_once() {
        let (backend, clicks, notifier) = notifier();
        notifier.show(notification("n1")).unwrap();
        backend.click(0);
        assert_eq!(*clicks.lock().unwrap(), vec!["n1".to_owned()]);
    }

    #[test]
    fn a_withdrawn_notification_is_taken_away_and_its_click_ignored() {
        let (backend, clicks, notifier) = notifier();
        notifier.show(notification("n1")).unwrap();
        notifier.withdraw("n1");
        backend.click(0);
        assert_eq!(*backend.withdrawn.lock().unwrap(), vec!["n1".to_owned()]);
        assert!(clicks.lock().unwrap().is_empty());
    }

    #[test]
    fn showing_the_same_id_again_replaces_the_first() {
        let (backend, clicks, notifier) = notifier();
        notifier.show(notification("n1")).unwrap();
        notifier.show(notification("n1")).unwrap();
        assert_eq!(*backend.withdrawn.lock().unwrap(), vec!["n1".to_owned()]);
        backend.click(0);
        assert!(clicks.lock().unwrap().is_empty());
        backend.click(1);
        assert_eq!(*clicks.lock().unwrap(), vec!["n1".to_owned()]);
    }

    #[test]
    fn the_apps_end_takes_away_every_notification_shown_and_ignores_later_clicks() {
        let (backend, clicks, notifier) = notifier();
        notifier.show(notification("n1")).unwrap();
        notifier.show(notification("n2")).unwrap();
        notifier.show(notification("n3")).unwrap();
        notifier.withdraw("n2");
        notifier.withdraw_all();
        assert_eq!(
            *backend.withdrawn.lock().unwrap(),
            vec!["n2".to_owned(), "n1".to_owned(), "n3".to_owned()]
        );
        backend.click(0);
        backend.click(2);
        assert!(clicks.lock().unwrap().is_empty());
    }

    #[test]
    fn a_notification_the_system_refused_is_an_error() {
        let (backend, _clicks, notifier) = notifier();
        *backend.fail.lock().unwrap() = true;
        assert!(notifier.show(notification("n1")).is_err());
    }

    #[test]
    fn a_notification_shown_out_of_the_way_tells_later_how_it_went() {
        let (backend, _clicks, notifier) = notifier();
        let (answers, to_answer) = std::sync::mpsc::channel();
        *backend.answers_later.lock().unwrap() = Some(answers);
        let Ok(Shown::Later(refused)) = notifier.show(notification("n1")) else {
            panic!("shown at once");
        };
        let Ok(Shown::Later(mut shown)) = notifier.show(notification("n2")) else {
            panic!("shown at once");
        };
        // Nothing yet: the server has not answered.
        assert!(shown.try_recv().is_err());
        to_answer
            .recv()
            .unwrap()
            .send(Err(NotificationError::System("refused".into())))
            .unwrap();
        to_answer.recv().unwrap().send(Ok(())).unwrap();
        assert_eq!(
            refused.blocking_recv().unwrap().unwrap_err().to_string(),
            "the system could not show the notification: refused"
        );
        assert!(shown.blocking_recv().unwrap().is_ok());
    }

    #[test]
    fn a_pressed_button_arrives_with_its_id_and_the_notifications() {
        let (backend, clicks, notifier) = notifier();
        *backend.actions.lock().unwrap() = true;
        notifier
            .show(with_buttons("alerts/e1/a1", &["allow", "deny"]))
            .unwrap();
        let shown = backend.shown.lock().unwrap()[0].0.actions.clone();
        assert_eq!(
            shown,
            vec![
                NotificationAction {
                    id: "allow".into(),
                    label: "ALLOW".into()
                },
                NotificationAction {
                    id: "deny".into(),
                    label: "DENY".into()
                },
            ]
        );
        backend.press(0, "deny");
        assert_eq!(
            *clicks.lock().unwrap(),
            vec!["alerts/e1/a1#deny".to_owned()]
        );
    }

    #[test]
    fn without_buttons_on_the_server_the_notification_only_opens() {
        let (backend, clicks, notifier) = notifier();
        notifier
            .show(with_buttons("n1", &["allow", "deny"]))
            .unwrap();
        assert!(backend.shown.lock().unwrap()[0].0.actions.is_empty());
        backend.click(0);
        assert_eq!(*clicks.lock().unwrap(), vec!["n1".to_owned()]);
    }

    #[test]
    fn a_button_the_notification_does_not_have_is_a_click_on_it() {
        let (backend, clicks, notifier) = notifier();
        *backend.actions.lock().unwrap() = true;
        notifier
            .show(with_buttons("n1", &["allow", "default", ""]))
            .unwrap();
        let ids: Vec<String> = backend.shown.lock().unwrap()[0]
            .0
            .actions
            .iter()
            .map(|a| a.id.clone())
            .collect();
        assert_eq!(ids, vec!["allow".to_owned()]);
        backend.press(0, "made-up");
        assert_eq!(*clicks.lock().unwrap(), vec!["n1".to_owned()]);
    }

    #[test]
    fn a_button_of_a_withdrawn_or_replaced_notification_is_ignored() {
        let (backend, clicks, notifier) = notifier();
        *backend.actions.lock().unwrap() = true;
        notifier.show(with_buttons("n1", &["allow"])).unwrap();
        notifier.show(with_buttons("n1", &["allow"])).unwrap();
        backend.press(0, "allow");
        notifier.withdraw("n1");
        backend.press(1, "allow");
        assert!(clicks.lock().unwrap().is_empty());
    }
}
