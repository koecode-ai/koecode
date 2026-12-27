//! Windows: the microphone's permission from the privacy settings (`DeviceAccessInformation` of the audio capture
//! class: the switches «Microphone access» and «Let apps access your microphone»), and the system's sleep from
//! `PowerRegisterSuspendResumeNotification`, whose callback the system calls on a thread of its own.

use std::ffi::c_void;

use windows::Devices::Enumeration::{DeviceAccessInformation, DeviceAccessStatus, DeviceClass};
use windows_sys::Win32::System::Power::{
    PowerRegisterSuspendResumeNotification, DEVICE_NOTIFY_SUBSCRIBE_PARAMETERS,
};
use windows_sys::Win32::UI::WindowsAndMessaging::{
    DEVICE_NOTIFY_CALLBACK, PBT_APMRESUMEAUTOMATIC, PBT_APMSUSPEND,
};

use super::MicPermission;
use crate::routes::{RouteEvent, RouteEventSink};

/// The privacy settings' page of the microphone.
pub const MICROPHONE_PRIVACY_URL: &str = "ms-settings:privacy-microphone";

/// The permission the privacy settings give the audio capture now. Not set yet counts as granted: Windows asks
/// nothing of a desktop app, and a capture it refuses fails on its own.
pub fn mic_permission() -> MicPermission {
    let status = DeviceAccessInformation::CreateFromDeviceClass(DeviceClass::AudioCapture)
        .and_then(|access| access.CurrentStatus());
    match status {
        Ok(DeviceAccessStatus::DeniedByUser | DeviceAccessStatus::DeniedBySystem) => {
            MicPermission::Denied
        }
        _ => MicPermission::Granted,
    }
}

/// The route machine's event of a power broadcast: the suspend, and the automatic resume (sent on every wake, also
/// when nobody touched the computer); the rest are not the voice's.
pub fn sleep_event(broadcast: u32) -> Option<RouteEvent> {
    match broadcast {
        PBT_APMSUSPEND => Some(RouteEvent::SystemWillSleep),
        PBT_APMRESUMEAUTOMATIC => Some(RouteEvent::SystemDidWake),
        _ => None,
    }
}

unsafe extern "system" fn on_power(
    context: *const c_void,
    broadcast: u32,
    _: *const c_void,
) -> u32 {
    // SAFETY: `context` is the sink leaked in `watch_sleep`, alive as long as the process.
    let sink = unsafe { &*context.cast::<RouteEventSink>() };
    if let Some(event) = sleep_event(broadcast) {
        sink(event);
    }
    0
}

/// Registers for the suspend and resume broadcasts; they come to `sink` as long as the process lives.
pub fn watch_sleep(sink: RouteEventSink) -> std::io::Result<()> {
    // Leaked: the registration lasts as long as the process, as on the other systems.
    let context: &'static RouteEventSink = Box::leak(Box::new(sink));
    let parameters: &'static DEVICE_NOTIFY_SUBSCRIBE_PARAMETERS =
        Box::leak(Box::new(DEVICE_NOTIFY_SUBSCRIBE_PARAMETERS {
            Callback: Some(on_power),
            Context: (context as *const RouteEventSink).cast_mut().cast(),
        }));
    let mut registration = std::ptr::null_mut();
    // SAFETY: `parameters` and its context live for the whole process; the registration is never ended.
    let result = unsafe {
        PowerRegisterSuspendResumeNotification(
            DEVICE_NOTIFY_CALLBACK,
            (parameters as *const DEVICE_NOTIFY_SUBSCRIBE_PARAMETERS)
                .cast_mut()
                .cast(),
            &mut registration,
        )
    };
    if result != 0 {
        return Err(std::io::Error::from_raw_os_error(result as i32));
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_suspend_and_the_resume_map_to_the_route_machine_events() {
        assert_eq!(
            Some(RouteEvent::SystemWillSleep),
            sleep_event(PBT_APMSUSPEND)
        );
        assert_eq!(
            Some(RouteEvent::SystemDidWake),
            sleep_event(PBT_APMRESUMEAUTOMATIC)
        );
        // PBT_APMRESUMESUSPEND comes after the automatic resume when the user wakes it: not twice.
        assert_eq!(None, sleep_event(7));
    }

    #[test]
    fn the_permission_and_the_sleep_watch_answer() {
        // Whatever the settings say, the system answers without failing.
        let _ = mic_permission();
        watch_sleep(std::sync::Arc::new(|_| {})).unwrap();
    }
}
