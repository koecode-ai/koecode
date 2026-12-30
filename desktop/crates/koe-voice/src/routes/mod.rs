//! The producers of the audio route machine's events on the desktop: the input devices and the default
//! input ([`DeviceMonitor`]), the system's sleep ([`crate::platform::watch_sleep`]) and the capture
//! ([`crate::audio::CaptureErrorKind::route_event`], [`crate::audio::CaptureWatchdog`]). What produces each event on
//! Linux and on macOS depends on the platform.

pub mod devices;
pub mod event;

pub use devices::{DeviceMonitor, DeviceSnapshot, InputDevice, InputKind};
pub use event::{RouteEvent, RouteEventSink};

#[cfg(target_os = "linux")]
mod pulse;

/// ALSA's default can survive the last microphone and start recording speaker output.
pub(crate) fn default_input(host: &cpal::Host) -> Option<cpal::Device> {
    use cpal::traits::HostTrait;

    let device = host.default_input_device()?;
    #[cfg(target_os = "linux")]
    if pulse::default_is_monitor() {
        return None;
    }
    Some(device)
}
