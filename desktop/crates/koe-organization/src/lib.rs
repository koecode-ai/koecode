//! `koe-organization`: what `@koe/organization` needs of the system.
//!
//! The plugin's `set_theme` makes the window's frame follow the app's theme ([`AppTheme`]). Opening a
//! project's folder in the file manager is `koe-platform`'s `open_folder`.
//!
//! - The Tauri plugin ([`init`], feature `tauri`): the command `set_theme { theme }`.

use serde::{Deserialize, Serialize};

#[cfg(feature = "tauri")]
mod plugin;

#[cfg(feature = "tauri")]
pub use plugin::{init, PLUGIN_NAME};

/// The app's theme (Settings › General › Apariencia), as the interface sends it.
#[derive(Debug, Clone, Copy, Deserialize, Serialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub enum AppTheme {
    /// The system's.
    System,
    Light,
    Dark,
}
