//! What the voice asks the system outside `cpal`: the microphone's permission and the system's sleep.
//!
//! - macOS: the permission from `AVCaptureDevice` (CoreAudio delivers zeros, not an error, without it); the sleep
//!   from IOKit's `IORegisterForSystemPower`, on a thread of its own with its run loop.
//! - Linux: there is no permission dialog; the sleep from logind's `PrepareForSleep` signal on the system bus.
//! - Windows: the permission from the privacy settings of the microphone (no dialog either); the sleep from the
//!   suspend and resume broadcasts.

use crate::routes::RouteEventSink;

#[cfg(target_os = "macos")]
mod macos;

#[cfg(any(target_os = "linux", all(test, target_os = "macos")))]
mod logind;

#[cfg(windows)]
pub mod windows;

/// Whether the app may open the microphone.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum MicPermission {
    /// It may (always on Linux, which has no dialog; on Windows, unless the privacy settings deny it).
    Granted,
    /// The user or a policy denied it: the capture fails with `permission_denied`.
    Denied,
    /// Not asked yet (macOS): the first capture shows the system's dialog.
    Undetermined,
}

/// The microphone's permission now. Cheap: the watchdog asks it after 10 s of zeros.
pub fn mic_permission() -> MicPermission {
    #[cfg(target_os = "macos")]
    {
        macos::mic_permission()
    }
    #[cfg(windows)]
    {
        windows::mic_permission()
    }
    #[cfg(not(any(target_os = "macos", windows)))]
    {
        MicPermission::Granted
    }
}

/// How the device with `cpal`'s `id` is connected, when the platform says it and `cpal` does not (macOS's transport
/// type); `None` elsewhere.
pub fn interface_of(id: &str) -> Option<cpal::InterfaceType> {
    #[cfg(target_os = "macos")]
    {
        id.strip_prefix("coreaudio:").and_then(macos::interface_of)
    }
    #[cfg(not(target_os = "macos"))]
    {
        let _ = id;
        None
    }
}

/// `AudioRoutePlatform.hasMicPermission`: anything but denied.
pub fn has_mic_permission() -> bool {
    mic_permission() != MicPermission::Denied
}

/// Starts watching the system's sleep: `SystemWillSleep` before it sleeps and `SystemDidWake` when it wakes, on
/// `sink`, from a thread of its own that lives as long as the process. Fails where there is nothing to watch (no
/// system bus, no logind) or the platform has no producer; the route machine then never hears them.
pub fn watch_sleep(sink: RouteEventSink) -> std::io::Result<()> {
    #[cfg(target_os = "macos")]
    {
        macos::watch_sleep(sink)
    }
    #[cfg(target_os = "linux")]
    {
        logind::watch_sleep(sink)
    }
    #[cfg(windows)]
    {
        windows::watch_sleep(sink)
    }
    #[cfg(not(any(target_os = "macos", target_os = "linux", windows)))]
    {
        let _ = sink;
        Err(std::io::Error::new(
            std::io::ErrorKind::Unsupported,
            "no sleep producer on this platform",
        ))
    }
}
