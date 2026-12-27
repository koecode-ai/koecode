//! The window's chrome as the page must draw it: the effect the window has behind its sidebar, the window buttons
//! the page draws itself, and whether it draws the edges that resize the window (the core's `system` answer).
//!
//! The window of each system comes from `src-tauri/tauri.{macos,windows,linux}.conf.json`:
//!
//! - macOS: the system's title bar as an overlay, so the system draws the traffic lights (no buttons for the page),
//!   and the vibrancy of a sidebar behind a transparent window.
//! - Windows: no system decorations, so the page draws minimize, maximize and close on the right. Mica behind a
//!   transparent window on Windows 11 (build 22000 and later); Windows 10 has no Mica, so no effect. The window
//!   asks Windows 11 for its rounded corners ([`round_corners`]): one that draws its own title bar may otherwise
//!   lose them.
//! - Linux: GTK's frame around the page, without its title bar ([`crate::frame`]): its shadow, its rounded corners and
//!   the edges that resize the window. No effect. The page draws the buttons, which follow the desktop: GNOME's own
//!   setting (`org.gnome.desktop.wm.preferences button-layout`), the three on the right on KDE and any other desktop.
//!
//! The page never guesses the system: it draws what this says. The parsing is pure, so it is tested on any system.

use serde::Serialize;

/// The effect behind the window's sidebar: none means the page paints the measured solid colour.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum WindowEffect {
    Vibrancy,
    Mica,
    None,
}

/// A window button the page draws.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum WindowButton {
    Minimize,
    Maximize,
    Close,
}

/// The window buttons the page draws on each side of its top bar, in order from the left.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct WindowButtons {
    pub left: Vec<WindowButton>,
    pub right: Vec<WindowButton>,
}

impl WindowButtons {
    /// Minimize, maximize and close on the right: Windows, KDE and any desktop that says nothing else.
    pub fn all_right() -> Self {
        Self {
            left: Vec::new(),
            right: vec![
                WindowButton::Minimize,
                WindowButton::Maximize,
                WindowButton::Close,
            ],
        }
    }
}

/// GNOME's own default for `button-layout`: only close, on the right.
pub const GNOME_DEFAULT_LAYOUT: &str = "appmenu:close";

/// The window buttons of a GNOME `button-layout` such as `appmenu:minimize,maximize,close`: the names before the
/// colon go on the left, those after it on the right (with no colon, all on the left, as GNOME does). `appmenu`,
/// `icon`, `spacer` and any unknown name are left out, and so is a button named twice. Whatever it says is kept,
/// even only `close` or no button at all.
pub fn parse_button_layout(layout: &str) -> WindowButtons {
    let (left, right) = layout.split_once(':').unwrap_or((layout, ""));
    let mut seen = Vec::new();
    let mut side = |names: &str| {
        let mut buttons = Vec::new();
        for name in names.split(',') {
            let button = match name.trim() {
                "minimize" => WindowButton::Minimize,
                "maximize" => WindowButton::Maximize,
                "close" => WindowButton::Close,
                _ => continue,
            };
            if !seen.contains(&button) {
                seen.push(button);
                buttons.push(button);
            }
        }
        buttons
    };
    let left = side(left);
    let right = side(right);
    WindowButtons { left, right }
}

/// The text of a `gsettings get` answer for a string key (`'appmenu:close'`), without its quotes; None when it is
/// not a quoted string.
pub fn gsettings_string(output: &str) -> Option<String> {
    let text = output.trim();
    let text = text.strip_prefix("@ms ").unwrap_or(text);
    let inner = text
        .strip_prefix('\'')
        .and_then(|t| t.strip_suffix('\''))
        .or_else(|| text.strip_prefix('"').and_then(|t| t.strip_suffix('"')))?;
    Some(inner.to_owned())
}

/// Whether `XDG_CURRENT_DESKTOP` (a colon-separated list such as `ubuntu:GNOME`) names GNOME.
pub fn is_gnome(current_desktop: Option<&str>) -> bool {
    current_desktop.is_some_and(|desktop| {
        desktop
            .split(':')
            .any(|name| name.trim().eq_ignore_ascii_case("gnome"))
    })
}

/// The window buttons on Linux, for the desktop of `XDG_CURRENT_DESKTOP` and, on GNOME, its `button-layout` (None
/// when it could not be read: GNOME's default). KDE and any other desktop: the three on the right.
pub fn linux_window_buttons(
    current_desktop: Option<&str>,
    gnome_layout: Option<&str>,
) -> WindowButtons {
    if is_gnome(current_desktop) {
        parse_button_layout(gnome_layout.unwrap_or(GNOME_DEFAULT_LAYOUT))
    } else {
        WindowButtons::all_right()
    }
}

/// The effect this system's window has (tauri.<os>.conf.json): vibrancy on macOS, Mica on Windows 11, none on
/// Windows 10 and Linux.
pub fn current_window_effect() -> WindowEffect {
    #[cfg(target_os = "macos")]
    {
        WindowEffect::Vibrancy
    }
    #[cfg(windows)]
    {
        // Mica is Windows 11's: build 22000 and later. Windows 10 shows nothing behind the transparent window, so
        // the page paints the solid colour.
        if windows_version::OsVersion::current().build >= 22000 {
            WindowEffect::Mica
        } else {
            WindowEffect::None
        }
    }
    #[cfg(not(any(target_os = "macos", windows)))]
    {
        WindowEffect::None
    }
}

/// Whether the page draws the edges that resize the window: only on Windows, whose window has no system frame. The
/// macOS window keeps the system's edges, and on Linux GTK's frame resizes it from around the page.
pub fn current_window_resize_edges() -> bool {
    cfg!(windows)
}

/// The window buttons the page draws on this system: None on macOS, where the system draws its traffic lights. On
/// Linux it may ask `gsettings`, so call it off the main thread.
pub fn current_window_buttons() -> Option<WindowButtons> {
    #[cfg(target_os = "macos")]
    {
        None
    }
    #[cfg(windows)]
    {
        Some(WindowButtons::all_right())
    }
    #[cfg(not(any(target_os = "macos", windows)))]
    {
        let desktop = std::env::var("XDG_CURRENT_DESKTOP").ok();
        let layout = if is_gnome(desktop.as_deref()) {
            gnome_button_layout()
        } else {
            None
        };
        Some(linux_window_buttons(desktop.as_deref(), layout.as_deref()))
    }
}

/// GNOME's `button-layout`, from `gsettings`; None when it cannot be read.
#[cfg(not(any(target_os = "macos", windows)))]
fn gnome_button_layout() -> Option<String> {
    let output = std::process::Command::new("gsettings")
        .args(["get", "org.gnome.desktop.wm.preferences", "button-layout"])
        .output()
        .ok()?;
    if !output.status.success() {
        return None;
    }
    gsettings_string(&String::from_utf8_lossy(&output.stdout))
}

/// Asks Windows 11 to round the window's corners (`DWMWA_WINDOW_CORNER_PREFERENCE`, `DWMWCP_ROUND`), as Microsoft
/// tells apps that draw their own title bar to: without the system's, Windows may leave it square. Windows 10 has no
/// rounded corners and refuses the attribute; nor does a computer without graphics acceleration round any window
/// (a virtual machine's), whatever the app asks.
///
/// # Safety
///
/// `hwnd` is the handle of a window that exists (`tauri::Window::hwnd`).
#[cfg(windows)]
pub unsafe fn round_corners(hwnd: *mut std::ffi::c_void) -> std::io::Result<()> {
    use windows_sys::Win32::Graphics::Dwm::{
        DwmSetWindowAttribute, DWMWA_WINDOW_CORNER_PREFERENCE, DWMWCP_ROUND,
    };

    let preference = DWMWCP_ROUND;
    // SAFETY: `hwnd` is a window's handle (the caller's word); the attribute's value is a DWM_WINDOW_CORNER_PREFERENCE, of its size.
    let result = unsafe {
        DwmSetWindowAttribute(
            hwnd,
            DWMWA_WINDOW_CORNER_PREFERENCE as u32,
            std::ptr::from_ref(&preference).cast(),
            std::mem::size_of_val(&preference) as u32,
        )
    };
    if result < 0 {
        return Err(std::io::Error::from_raw_os_error(result));
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use WindowButton::{Close, Maximize, Minimize};

    fn buttons(left: &[WindowButton], right: &[WindowButton]) -> WindowButtons {
        WindowButtons {
            left: left.to_vec(),
            right: right.to_vec(),
        }
    }

    #[test]
    fn gnome_default_is_only_close_on_the_right() {
        assert_eq!(
            parse_button_layout(GNOME_DEFAULT_LAYOUT),
            buttons(&[], &[Close])
        );
        assert_eq!(
            linux_window_buttons(Some("GNOME"), None),
            buttons(&[], &[Close])
        );
        assert_eq!(
            linux_window_buttons(
                Some("ubuntu:GNOME"),
                Some("appmenu:minimize,maximize,close")
            ),
            buttons(&[], &[Minimize, Maximize, Close])
        );
    }

    #[test]
    fn buttons_on_the_left() {
        assert_eq!(
            parse_button_layout("close,minimize,maximize:appmenu"),
            buttons(&[Close, Minimize, Maximize], &[])
        );
        assert_eq!(
            parse_button_layout("close,minimize,maximize"),
            buttons(&[Close, Minimize, Maximize], &[])
        );
    }

    #[test]
    fn buttons_on_both_sides() {
        assert_eq!(
            parse_button_layout("close,icon:spacer,minimize,maximize"),
            buttons(&[Close], &[Minimize, Maximize])
        );
        assert_eq!(
            parse_button_layout(" close : minimize , close "),
            buttons(&[Close], &[Minimize])
        );
    }

    #[test]
    fn layout_without_buttons_is_kept() {
        assert_eq!(parse_button_layout("appmenu:"), buttons(&[], &[]));
        assert_eq!(parse_button_layout(""), buttons(&[], &[]));
        assert_eq!(
            parse_button_layout("appmenu:help,close"),
            buttons(&[], &[Close])
        );
    }

    #[test]
    fn kde_and_unknown_desktops_have_the_three_on_the_right() {
        let all = buttons(&[], &[Minimize, Maximize, Close]);
        assert_eq!(linux_window_buttons(Some("KDE"), None), all);
        // A GNOME layout does not count outside GNOME.
        assert_eq!(linux_window_buttons(Some("KDE"), Some("close:")), all);
        assert_eq!(linux_window_buttons(Some("X-Cinnamon"), None), all);
        assert_eq!(linux_window_buttons(None, None), all);
        assert_eq!(linux_window_buttons(Some(""), None), all);
    }

    #[test]
    fn gnome_is_found_in_the_desktop_list() {
        assert!(is_gnome(Some("GNOME")));
        assert!(is_gnome(Some("ubuntu:GNOME")));
        assert!(is_gnome(Some("GNOME-Flashback:GNOME")));
        assert!(is_gnome(Some("gnome")));
        assert!(!is_gnome(Some("GNOME-Classic")));
        assert!(!is_gnome(Some("KDE")));
        assert!(!is_gnome(None));
    }

    #[test]
    fn gsettings_answer_loses_its_quotes() {
        assert_eq!(
            gsettings_string("'appmenu:close'\n").as_deref(),
            Some("appmenu:close")
        );
        assert_eq!(gsettings_string("\"close:\"").as_deref(), Some("close:"));
        assert_eq!(gsettings_string("@ms 'close:'").as_deref(), Some("close:"));
        assert_eq!(gsettings_string("No such schema"), None);
    }

    #[test]
    fn chrome_serializes_as_the_page_reads_it() {
        assert_eq!(
            serde_json::to_string(&WindowButtons::all_right()).unwrap(),
            r#"{"left":[],"right":["minimize","maximize","close"]}"#
        );
        assert_eq!(
            serde_json::to_string(&WindowEffect::Vibrancy).unwrap(),
            r#""vibrancy""#
        );
        assert_eq!(
            serde_json::to_string(&WindowEffect::None).unwrap(),
            r#""none""#
        );
    }

    #[test]
    fn this_system_reports_its_chrome() {
        let effect = current_window_effect();
        let buttons = current_window_buttons();
        if cfg!(target_os = "macos") {
            assert_eq!(effect, WindowEffect::Vibrancy);
            assert_eq!(buttons, None);
        } else {
            assert!(buttons.is_some());
        }
    }

    /// Windows 11 takes the request for a real window, even where it cannot draw the corners (a virtual machine
    /// without graphics acceleration); Windows 10 refuses the attribute.
    #[cfg(windows)]
    #[test]
    fn windows_11_takes_the_request_for_rounded_corners() {
        use windows_sys::Win32::UI::WindowsAndMessaging::{
            CreateWindowExW, DestroyWindow, WS_OVERLAPPEDWINDOW,
        };

        let class: Vec<u16> = "STATIC".encode_utf16().chain([0]).collect();
        // SAFETY: a system class, no parent, menu nor creation data; the window is destroyed below.
        let hwnd = unsafe {
            CreateWindowExW(
                0,
                class.as_ptr(),
                std::ptr::null(),
                WS_OVERLAPPEDWINDOW,
                0,
                0,
                200,
                100,
                std::ptr::null_mut(),
                std::ptr::null_mut(),
                std::ptr::null_mut(),
                std::ptr::null(),
            )
        };
        assert!(!hwnd.is_null(), "{}", std::io::Error::last_os_error());
        // SAFETY: the window made above.
        let result = unsafe { round_corners(hwnd) };
        // SAFETY: the window made above, on this thread.
        unsafe { DestroyWindow(hwnd) };
        if windows_version::OsVersion::current().build >= 22000 {
            result.unwrap();
        } else {
            assert!(result.is_err());
        }
    }
}
