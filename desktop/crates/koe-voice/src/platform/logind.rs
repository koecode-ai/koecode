//! Linux: the system's sleep from logind (`org.freedesktop.login1.Manager.PrepareForSleep(bool)` on the system bus),
//! through `zbus` (pure Rust, no libdbus). Also built in the tests on macOS, so its code is checked there.

use crate::routes::{RouteEvent, RouteEventSink};

const DESTINATION: &str = "org.freedesktop.login1";
const PATH: &str = "/org/freedesktop/login1";
const INTERFACE: &str = "org.freedesktop.login1.Manager";
const SIGNAL: &str = "PrepareForSleep";

/// `PrepareForSleep(start)`: true before the sleep, false after the wake.
pub fn sleep_event(start: bool) -> RouteEvent {
    if start {
        RouteEvent::SystemWillSleep
    } else {
        RouteEvent::SystemDidWake
    }
}

/// Subscribes to `PrepareForSleep` and delivers its events from a `koe-voice-sleep` thread. Fails when there is no
/// system bus or no logind (a container, a system without systemd).
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub fn watch_sleep(sink: RouteEventSink) -> std::io::Result<()> {
    let to_io = |e: zbus::Error| std::io::Error::other(e.to_string());
    let connection = zbus::blocking::Connection::system().map_err(to_io)?;
    let proxy =
        zbus::blocking::Proxy::new(&connection, DESTINATION, PATH, INTERFACE).map_err(to_io)?;
    let signals = proxy.receive_signal(SIGNAL).map_err(to_io)?;
    std::thread::Builder::new()
        .name("koe-voice-sleep".into())
        .spawn(move || {
            // The proxy and the connection live as long as the iterator.
            let _keep = (&connection, &proxy);
            for message in signals {
                if let Ok(start) = message.body().deserialize::<bool>() {
                    sink(sleep_event(start));
                }
            }
        })?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn prepare_for_sleep_maps_to_the_route_machine_events() {
        assert_eq!(RouteEvent::SystemWillSleep, sleep_event(true));
        assert_eq!(RouteEvent::SystemDidWake, sleep_event(false));
    }
}
