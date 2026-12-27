//! The Tauri adapter: the plugin `koe-organization`.
//!
//! | Command (`plugin:koe-organization\|…`) | Answer |
//! |---|---|
//! | `set_theme { theme: 'system' \| 'light' \| 'dark' }` | nothing; the calling window's frame follows the theme |

use tauri::plugin::{Builder, TauriPlugin};
use tauri::{Runtime, Theme, Window};

use crate::AppTheme;

/// The plugin's name: its commands are `plugin:koe-organization|…` and its permission `koe-organization:default`.
pub const PLUGIN_NAME: &str = "koe-organization";

/// The plugin.
pub fn init<R: Runtime>() -> TauriPlugin<R> {
    Builder::new(PLUGIN_NAME)
        .invoke_handler(tauri::generate_handler![set_theme])
        .build()
}

/// The theme of the window that asks: `None` (the system's) for System. A frame that cannot change is no error
/// for the app, which has already applied the theme to its page.
///
/// Off the window's thread: the change goes to the event loop, never inside the handler of the page's call. On
/// Windows that handler is the window's thread, and a dark frame changed from there left the window without
/// answering (the page's pictures, served on that thread, did not load) for half a minute and more.
#[tauri::command]
async fn set_theme<R: Runtime>(window: Window<R>, theme: AppTheme) -> Result<(), String> {
    let theme = match theme {
        AppTheme::System => None,
        AppTheme::Light => Some(Theme::Light),
        AppTheme::Dark => Some(Theme::Dark),
    };
    window.set_theme(theme).map_err(|e| e.to_string())
}
