//! `koe-platform`: the services of the system the app needs.
//!
//! - [`chrome`]: the window's chrome the page draws: the effect behind the sidebar (vibrancy, Mica or none) and the
//!   window buttons (none on macOS; on Linux, GNOME's `button-layout` or the three on the right), and whether the
//!   page draws the edges that resize the window (only on Windows).
//! - [`frame`]: GTK's frame for the window on Linux (its shadow, its edges and the theme's rounded corners), the
//!   radius of those corners the page clips its content to ([`WindowCorners`]), and the window's size between
//!   launches there ([`FrameSize`]).
//! - [`files`]: the app's own files ([`AppFiles`]), under its data or its cache directory: read, replace
//!   atomically (`.part` and rename) and move aside (`.corrupt`). Nothing outside those directories.
//! - [`private`]: files and folders for the user only (`0600`, `0700`): the atomic writer ([`write_private_atomic`])
//!   the app's files, the client identity and the engines' identity share, and the engine's log.
//! - [`local`]: the local engine's address: a Unix socket at its path, or on Windows the named pipe that path names,
//!   whose server must run as this user ([`local::answers`]; the connections dial it).
//! - [`locale`]: the language of the texts from the system's locale (`sys-locale`): `es*` is Spanish, anything
//!   else English. WebKitGTK does not always follow `LANG`, so the page never guesses it.
//! - [`process`]: starting the system's programs without a console window ([`process::without_console`]), and the
//!   engine detached from the app ([`process::detached`]: its own process group, and out of the app's job on Windows).
//! - [`notifications`]: system notifications with an id, withdrawn by it, that tell when they are clicked or one of
//!   their buttons is pressed ([`Notifier`]). Linux: the freedesktop notifications over one session bus connection
//!   for the app's life (`zbus`), with the `default` action, and the buttons as
//!   freedesktop actions when the server has the `actions` capability (else it only opens); macOS (development only):
//!   `mac-notification-sys`; Windows: toasts, with their buttons. Each one with its sound ([`NotificationSound`]); the system's permission for
//!   them ([`notification_permission`]).
//! - [`device`]: what an engine may ask this computer: a text in the system's clipboard
//!   ([`SystemClipboard`]) and a web page in the system's browser ([`open_web_url`], `http`/`https` only); and a
//!   folder of this computer in its file manager ([`open_local_folder`]).
//! - [`sleep`]: keeping the system awake while the app runs («Evitar el reposo»; [`SleepKeeper`]): a logind
//!   inhibitor on Linux, `caffeinate` on macOS (development only), a power request on Windows.
//! - [`tray`]: whether this desktop shows tray icons ([`tray_available`]: on Linux, a StatusNotifierWatcher on the
//!   session bus) and what closing the window does ([`WindowClose`]); the icon and its menu are the interface's.
//! - The Tauri plugin ([`init`], feature `tauri`): those as commands, plus the window's size and position
//!   (`tauri-plugin-window-state`) and a single instance (`tauri-plugin-single-instance`: a second run brings the
//!   open window to the front), the system's folder picker (`tauri-plugin-dialog`), and GTK's frame on Linux
//!   ([`frame()`](plugin::frame), for the app's real window).

pub mod chrome;
#[cfg(feature = "tauri")]
mod clipboard_images;
pub mod device;
pub mod files;
pub mod frame;
pub mod local;
pub mod locale;
#[cfg(any(windows, target_os = "linux"))]
pub mod network;
pub mod notifications;
pub mod private;
pub mod process;
pub mod sleep;
pub mod tray;

#[cfg(feature = "tauri")]
mod plugin;

pub use chrome::{
    current_window_buttons, current_window_effect, current_window_resize_edges,
    linux_window_buttons, parse_button_layout, WindowButton, WindowButtons, WindowEffect,
};
pub use device::{
    local_folder, open_local_folder, open_web_url, web_url, DeviceError, SystemClipboard,
};
pub use files::{AppFiles, FilesError, CORRUPT_SUFFIX};
pub use frame::{FrameSize, NormalSize, WindowCorners, FRAME_SIZE_FILE, WINDOW_CORNERS_EVENT};
pub use locale::{current_os, language_of, system_language, Language};
pub use notifications::{
    notification_permission, open_notification_settings, Clicked, NotificationAction,
    NotificationBackend, NotificationError, NotificationPermission, NotificationSound, Notifier,
    ShowResult, Shown, SystemNotification, SystemNotifications,
};
pub use private::{
    create_private_dir, open_private_append, set_private, write_private_atomic, PART_SUFFIX,
};
pub use sleep::{SleepBackend, SleepHold, SleepKeeper, SleepPrevention, SystemSleep};
pub use tray::{
    tray_available, OnClose, WindowClose, CLOSE_REQUESTED_EVENT, STATUS_NOTIFIER_WATCHER,
};

#[cfg(feature = "tauri")]
pub use plugin::{
    dialog, frame, handle_file_drop, init, single_instance, window_state,
    NOTIFICATION_CLICKED_EVENT, PLUGIN_NAME,
};
