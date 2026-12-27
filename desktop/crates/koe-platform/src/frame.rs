//! The window's frame on Linux: GTK draws it, as it draws any GNOME app's (client-side decorations): the shadow, the
//! edges that resize the window, and the theme's rounded corners.
//!
//! `src-tauri/tauri.linux.conf.json` opens the window hidden, without tao's decorations and with a transparent
//! background. Without decorations tao gives the window, on Wayland, an empty title bar: GTK then draws no title bar
//! of its own, and the compositor none either. Before the window shows, [`frame_window`] (the plugin [`crate::frame()`],
//! when the window is ready):
//!
//! - gives it that empty title bar where tao did not (X11): GTK draws its frame around a window with a title bar of
//!   its own, set before the window is shown;
//! - asks GTK for its decorations: the frame around the page, and nothing of a title bar;
//! - marks it `unified`, the class of libhandy's windows: the theme (Adwaita, Yaru) rounds the four corners of such
//!   a window and of its frame while it is not maximized, tiled nor full screen, as libadwaita's windows are.
//!
//! GTK 3 does not clip the window's content to those corners: the page does (`@koe/shell`'s `WindowFrame.tsx`), with
//! the radius the theme gives the window at each moment ([`WindowCorners`]). The plugin passes it on at every change
//! of the window's style (maximized, tiled, full screen, a theme), as [`WINDOW_CORNERS_EVENT`].
//!
//! macOS and Windows clip the window to their own corners: there the radius stays 0.
//!
//! The frame is only the app's real window's (Wry's): the plugins' own tests run on Tauri's mock runtime, whose
//! window has no GTK window.
//!
//! The window's size between launches is also the frame's on Linux ([`FrameSize`]): tao reports as the window's
//! inner size the size of its surface, which with GTK's frame takes the shadow in, but it sets the size it is given
//! as the content's. `tauri-plugin-window-state` would save one and restore the other, and the window would grow by
//! its shadow at each launch. GTK's own pair is the content's both ways (`gtk_window_get_size`, `gtk_window_resize`):
//! the frame keeps the window's size with it, and the plugin the rest (its position and whether it is maximized or
//! full screen).

use std::io;
use std::path::Path;
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::Mutex;

use serde::{Deserialize, Serialize};

use crate::private::write_private_atomic;

/// The event of a change of the radius of the window's corners: the radius, in CSS pixels.
pub const WINDOW_CORNERS_EVENT: &str = "koe-platform:window-corners";

/// The radius of the window's corners the page clips its content to, in CSS pixels: the theme's while GTK rounds the
/// window's corners, 0 while it does not (maximized, tiled, full screen) and on macOS and Windows.
#[derive(Debug, Default)]
pub struct WindowCorners(AtomicU32);

impl WindowCorners {
    /// The radius now.
    pub fn radius(&self) -> u32 {
        self.0.load(Ordering::Acquire)
    }

    /// Keeps `radius`; whether it changed.
    pub fn set(&self, radius: u32) -> bool {
        self.0.swap(radius, Ordering::AcqRel) != radius
    }
}

/// The file of the window's size, in the app's configuration folder, beside `tauri-plugin-window-state`'s.
pub const FRAME_SIZE_FILE: &str = "window-size.json";

/// The size of the window's content while it is neither maximized, tiled nor full screen, in GTK's (logical)
/// pixels: what the window opens at on the next launch (above).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub struct FrameSize {
    pub width: u32,
    pub height: u32,
}

impl FrameSize {
    /// A size of GTK's; None when it has no area.
    pub fn new(width: i32, height: i32) -> Option<Self> {
        let width = u32::try_from(width).ok().filter(|w| *w > 0)?;
        let height = u32::try_from(height).ok().filter(|h| *h > 0)?;
        Some(Self { width, height })
    }

    /// The size kept in `dir`; None when there is none, or it is not a size.
    pub fn read(dir: &Path) -> Option<Self> {
        let bytes = std::fs::read(dir.join(FRAME_SIZE_FILE)).ok()?;
        let size: Self = serde_json::from_slice(&bytes).ok()?;
        (size.width > 0 && size.height > 0).then_some(size)
    }

    /// Keeps the size in `dir`, replacing the one there.
    pub fn write(self, dir: &Path) -> io::Result<()> {
        let bytes = serde_json::to_vec(&self).map_err(io::Error::other)?;
        write_private_atomic(&dir.join(FRAME_SIZE_FILE), &bytes)
    }
}

/// The window's last size while it was neither maximized, tiled nor full screen, kept when the app quits.
#[derive(Debug, Default)]
pub struct NormalSize(Mutex<Option<FrameSize>>);

impl NormalSize {
    pub fn get(&self) -> Option<FrameSize> {
        *self.0.lock().unwrap_or_else(|e| e.into_inner())
    }

    pub fn set(&self, size: FrameSize) {
        *self.0.lock().unwrap_or_else(|e| e.into_inner()) = Some(size);
    }
}

/// GTK's frame for the window, before it shows (above), at `size` when there is one. Calls `corners` with the
/// theme's radius now and at every change of the window's style, and `normal_size` with the window's size whenever
/// it changes while it is neither maximized, tiled nor full screen. On the main thread, as GTK's calls are.
#[cfg(all(feature = "tauri", not(any(target_os = "macos", windows))))]
pub(crate) fn frame_window<R: tauri::Runtime>(
    window: &tauri::Window<R>,
    size: Option<FrameSize>,
    corners: impl Fn(u32) + 'static,
    normal_size: impl Fn(FrameSize) + 'static,
) -> tauri::Result<()> {
    use gtk::prelude::*;

    let gtk_window = window.gtk_window()?;
    if gtk_window.titlebar().is_none() {
        gtk_window.set_titlebar(Some(&gtk::EventBox::new()));
    }
    gtk_window.style_context().add_class("unified");
    gtk_window.set_decorated(true);
    if let Some(size) = size {
        gtk_window.resize(
            i32::try_from(size.width).unwrap_or(i32::MAX),
            i32::try_from(size.height).unwrap_or(i32::MAX),
        );
    }
    corners(theme_radius(&gtk_window));
    gtk_window.connect_style_updated(move |gtk_window| corners(theme_radius(gtk_window)));
    gtk_window.connect_size_allocate(move |gtk_window, _| {
        if let Some(size) = size_while_normal(gtk_window) {
            normal_size(size);
        }
    });
    Ok(())
}

/// The window's size (its content's, without the frame), while it is neither maximized, tiled nor full screen.
#[cfg(all(feature = "tauri", not(any(target_os = "macos", windows))))]
fn size_while_normal(window: &gtk::ApplicationWindow) -> Option<FrameSize> {
    use gtk::gdk::WindowState;
    use gtk::prelude::*;

    let filling = WindowState::MAXIMIZED
        | WindowState::FULLSCREEN
        | WindowState::TILED
        | WindowState::TOP_TILED
        | WindowState::RIGHT_TILED
        | WindowState::BOTTOM_TILED
        | WindowState::LEFT_TILED;
    if window.window()?.state().intersects(filling) {
        return None;
    }
    let (width, height) = window.size();
    FrameSize::new(width, height)
}

/// The radius the theme gives the window's corners now (`border-radius`, as libhandy reads it for its own windows):
/// 0 when the theme does not round them.
#[cfg(all(feature = "tauri", not(any(target_os = "macos", windows))))]
fn theme_radius(window: &gtk::ApplicationWindow) -> u32 {
    use gtk::prelude::*;

    let style = window.style_context();
    style
        .style_property_for_state("border-radius", style.state())
        .get::<i32>()
        .map_or(0, |radius| u32::try_from(radius).unwrap_or(0))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_size_is_kept_between_launches() {
        let dir = tempfile::tempdir().unwrap();
        assert_eq!(FrameSize::read(dir.path()), None, "the first launch");
        let size = FrameSize::new(907, 503).unwrap();
        size.write(dir.path()).unwrap();
        assert_eq!(FrameSize::read(dir.path()), Some(size));
        FrameSize::new(1200, 800)
            .unwrap()
            .write(dir.path())
            .unwrap();
        assert_eq!(FrameSize::read(dir.path()), FrameSize::new(1200, 800));
    }

    #[test]
    fn a_size_without_area_or_a_file_that_is_not_one_is_no_size() {
        assert_eq!(FrameSize::new(0, 500), None);
        assert_eq!(FrameSize::new(800, -1), None);
        let dir = tempfile::tempdir().unwrap();
        for text in [
            "",
            "{",
            "{\"width\":0,\"height\":500}",
            "{\"width\":-3,\"height\":500}",
        ] {
            std::fs::write(dir.path().join(FRAME_SIZE_FILE), text).unwrap();
            assert_eq!(FrameSize::read(dir.path()), None, "{text}");
        }
    }

    #[test]
    fn the_normal_size_is_the_last_one() {
        let normal = NormalSize::default();
        assert_eq!(normal.get(), None);
        normal.set(FrameSize::new(900, 600).unwrap());
        normal.set(FrameSize::new(907, 503).unwrap());
        assert_eq!(normal.get(), FrameSize::new(907, 503));
    }

    #[test]
    fn the_corners_say_when_their_radius_changes() {
        let corners = WindowCorners::default();
        assert_eq!(corners.radius(), 0);
        assert!(!corners.set(0), "square, as before");
        assert!(corners.set(12));
        assert_eq!(corners.radius(), 12);
        assert!(
            !corners.set(12),
            "a style change that leaves the radius as it was"
        );
        assert!(corners.set(0), "maximized");
        assert_eq!(corners.radius(), 0);
    }
}
