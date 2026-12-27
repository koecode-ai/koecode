//! The system tray: whether this desktop has one, and what closing the window does.
//!
//! The icon and its menu are the interface's (Tauri's tray API, `@koe/platform`'s `TauriTray`): its texts are
//! translated there and its «Te necesitan» follows the state. Here is only what the page cannot know or do:
//!
//! - [`tray_available`]: on Linux a tray icon is a StatusNotifierItem, shown only while some program owns
//!   `org.kde.StatusNotifierWatcher` on the session bus (KDE, and GNOME with the AppIndicator extension). Without
//!   one the icon would never show, so the app keeps its window as the only way in and closing it quits. macOS
//!   (development only) and Windows always have their menu bar or notification area.
//! - [`WindowClose`]: once the icon is up, closing the window hides it and the app goes on (with its
//!   notifications); until then, and always without a tray, closing the window quits the app (the engine and its
//!   sessions go on in their own service). With something unsaved the page asks first.

use std::sync::atomic::{AtomicBool, Ordering};

/// The D-Bus name of the tray's host on Linux desktops (the StatusNotifierItem specification).
pub const STATUS_NOTIFIER_WATCHER: &str = "org.kde.StatusNotifierWatcher";

/// Whether this desktop shows tray icons. On Linux it asks the session bus (blocking for at most half a second).
pub fn tray_available() -> bool {
    #[cfg(all(unix, not(target_os = "macos")))]
    {
        status_notifier_watcher_present()
    }
    #[cfg(not(all(unix, not(target_os = "macos"))))]
    {
        true
    }
}

/// Whether something owns [`STATUS_NOTIFIER_WATCHER`] on the session bus. No bus, or no answer, is no tray.
#[cfg(all(unix, not(target_os = "macos")))]
fn status_notifier_watcher_present() -> bool {
    use std::time::Duration;
    let Ok(connection) = dbus::blocking::Connection::new_session() else {
        return false;
    };
    let bus = connection.with_proxy(
        "org.freedesktop.DBus",
        "/org/freedesktop/DBus",
        Duration::from_millis(500),
    );
    let owned: Result<(bool,), dbus::Error> = bus.method_call(
        "org.freedesktop.DBus",
        "NameHasOwner",
        (STATUS_NOTIFIER_WATCHER,),
    );
    matches!(owned, Ok((true,)))
}

/// The event for the page of a close of the window that waits for its question ([`OnClose::Ask`]).
pub const CLOSE_REQUESTED_EVENT: &str = "koe-platform:close-requested";

/// What closing the app's window does.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OnClose {
    /// Hides it: the app stays in the tray.
    Hide,
    /// Leaves it open while the page asks: something would be lost.
    Ask,
    /// Quits the app (the default).
    Quit,
}

/// Decides what closing the app's window does.
#[derive(Debug, Default)]
pub struct WindowClose {
    in_tray: AtomicBool,
    asks: AtomicBool,
    /// The page was told of a close and has not answered since.
    unanswered: AtomicBool,
}

impl WindowClose {
    /// The tray icon is up (`true`) or gone (`false`).
    pub fn keep_in_tray(&self, in_tray: bool) {
        self.in_tray.store(in_tray, Ordering::SeqCst);
    }

    /// Whether the page asks before the window closes. Hearing from the page at all says that it answers.
    pub fn ask_before_closing(&self, asks: bool) {
        self.asks.store(asks, Ordering::SeqCst);
        self.unanswered.store(false, Ordering::SeqCst);
    }

    /// The window was asked to close. A page that did not answer the last request (it hangs, it crashed) is not asked
    /// again: it never keeps the window from closing.
    pub fn requested(&self) -> OnClose {
        if self.in_tray.load(Ordering::SeqCst) {
            OnClose::Hide
        } else if self.asks.load(Ordering::SeqCst) && !self.unanswered.swap(true, Ordering::SeqCst)
        {
            OnClose::Ask
        } else {
            OnClose::Quit
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn without_a_tray_closing_the_window_quits() {
        assert_eq!(OnClose::Quit, WindowClose::default().requested());
    }

    #[test]
    fn with_the_tray_icon_up_closing_the_window_hides_it_until_the_icon_goes() {
        let close = WindowClose::default();
        close.keep_in_tray(true);
        close.ask_before_closing(true);
        assert_eq!(OnClose::Hide, close.requested());
        close.keep_in_tray(false);
        close.ask_before_closing(false);
        assert_eq!(OnClose::Quit, close.requested());
    }

    #[test]
    fn a_page_that_would_lose_something_asks_each_time_while_it_answers() {
        let close = WindowClose::default();
        close.ask_before_closing(true);
        for _ in 0..3 {
            assert_eq!(OnClose::Ask, close.requested());
            close.ask_before_closing(true);
        }
        close.ask_before_closing(false);
        assert_eq!(OnClose::Quit, close.requested());
    }

    #[test]
    fn a_page_that_does_not_answer_never_keeps_the_window_open() {
        let close = WindowClose::default();
        close.ask_before_closing(true);
        assert_eq!(OnClose::Ask, close.requested());
        assert_eq!(OnClose::Quit, close.requested());
    }

    #[cfg(not(all(unix, not(target_os = "macos"))))]
    #[test]
    fn macos_and_windows_always_have_a_tray() {
        assert!(tray_available());
    }
}
