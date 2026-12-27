//! The route events the Rust side produces, as the route machine of `@koe/voice` takes them
//! (`packages/voice/src/route/AudioRouteEvent.ts`): only events cross to TypeScript.

use std::collections::BTreeSet;

use serde_json::{json, Value};

/// The events of `AudioRouteEvent` that have a producer in Rust: the device list, the default
/// input, the system's sleep and the capture. The rest (the user's, the timers', the mobile ones) are produced on the
/// TypeScript side or have no producer.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum RouteEvent {
    /// A new external input appeared. `just_arrived_id`: the Bluetooth input that was not in the previous snapshot;
    /// `snapshot_ids`: the Bluetooth inputs available now.
    RouteNewDeviceAvailable {
        just_arrived_id: Option<String>,
        snapshot_ids: BTreeSet<String>,
    },
    /// An external input left. `bluetooth_leaver_ids`: the Bluetooth inputs that left; `snapshot_ids`: the Bluetooth
    /// inputs available now.
    RouteDeviceLost {
        bluetooth_leaver_ids: BTreeSet<String>,
        snapshot_ids: BTreeSet<String>,
    },
    /// The system's default input changed (Swift's HAL default-input listener).
    InputDeviceChanged,
    /// The capture's input stopped delivering (it was unplugged, its stream died).
    InputDeviceDied,
    /// The audio server went away under the capture (PulseAudio or PipeWire restarted).
    MediaServicesReset,
    /// The system is about to sleep (logind's `PrepareForSleep(true)`, IOKit's `SystemWillSleep`).
    SystemWillSleep,
    /// The system woke up (logind's `PrepareForSleep(false)`, IOKit's `SystemHasPoweredOn`).
    SystemDidWake,
    /// A capture run started delivering frames.
    StartSucceeded { route_has_bluetooth: bool },
    /// A capture run could not start; `mic_held` when another app holds the microphone (no retries).
    StartFailed { mic_held: bool },
    /// The watchdog found no frame for more than 5 s.
    WatchdogTapStale,
    /// The watchdog found only zeros for more than 10 s and the permission gone (macOS).
    MicPermissionRevoked,
}

impl RouteEvent {
    /// The `kind` of the TypeScript union.
    pub fn kind(&self) -> &'static str {
        match self {
            RouteEvent::RouteNewDeviceAvailable { .. } => "RouteNewDeviceAvailable",
            RouteEvent::RouteDeviceLost { .. } => "RouteDeviceLost",
            RouteEvent::InputDeviceChanged => "InputDeviceChanged",
            RouteEvent::InputDeviceDied => "InputDeviceDied",
            RouteEvent::MediaServicesReset => "MediaServicesReset",
            RouteEvent::SystemWillSleep => "SystemWillSleep",
            RouteEvent::SystemDidWake => "SystemDidWake",
            RouteEvent::StartSucceeded { .. } => "StartSucceeded",
            RouteEvent::StartFailed { .. } => "StartFailed",
            RouteEvent::WatchdogTapStale => "WatchdogTapStale",
            RouteEvent::MicPermissionRevoked => "MicPermissionRevoked",
        }
    }

    /// The event as the TypeScript union's object: `{"kind": …, <payload in camelCase>}`. The sets go as arrays.
    pub fn to_json(&self) -> Value {
        let kind = self.kind();
        match self {
            RouteEvent::RouteNewDeviceAvailable {
                just_arrived_id,
                snapshot_ids,
            } => {
                json!({"kind": kind, "justArrivedId": just_arrived_id, "snapshotIds": snapshot_ids})
            }
            RouteEvent::RouteDeviceLost {
                bluetooth_leaver_ids,
                snapshot_ids,
            } => {
                json!({"kind": kind, "bluetoothLeaverIds": bluetooth_leaver_ids, "snapshotIds": snapshot_ids})
            }
            RouteEvent::StartSucceeded {
                route_has_bluetooth,
            } => json!({"kind": kind, "routeHasBluetooth": route_has_bluetooth}),
            RouteEvent::StartFailed { mic_held } => json!({"kind": kind, "micHeld": mic_held}),
            _ => json!({ "kind": kind }),
        }
    }
}

/// Where the producers deliver their events, from their own threads (the adapter posts them to the voice loop).
pub type RouteEventSink = std::sync::Arc<dyn Fn(RouteEvent) + Send + Sync>;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn events_serialize_as_the_typescript_union() {
        let ids = |v: &[&str]| v.iter().map(|s| s.to_string()).collect::<BTreeSet<_>>();
        assert_eq!(
            json!({"kind": "RouteNewDeviceAvailable", "justArrivedId": "bt:a", "snapshotIds": ["bt:a", "bt:b"]}),
            RouteEvent::RouteNewDeviceAvailable {
                just_arrived_id: Some("bt:a".into()),
                snapshot_ids: ids(&["bt:b", "bt:a"]),
            }
            .to_json()
        );
        assert_eq!(
            json!({"kind": "RouteDeviceLost", "bluetoothLeaverIds": [], "snapshotIds": []}),
            RouteEvent::RouteDeviceLost {
                bluetooth_leaver_ids: ids(&[]),
                snapshot_ids: ids(&[]),
            }
            .to_json()
        );
        assert_eq!(
            json!({"kind": "RouteNewDeviceAvailable", "justArrivedId": null, "snapshotIds": []}),
            RouteEvent::RouteNewDeviceAvailable {
                just_arrived_id: None,
                snapshot_ids: ids(&[]),
            }
            .to_json()
        );
        assert_eq!(
            json!({"kind": "StartFailed", "micHeld": true}),
            RouteEvent::StartFailed { mic_held: true }.to_json()
        );
        assert_eq!(
            json!({"kind": "StartSucceeded", "routeHasBluetooth": false}),
            RouteEvent::StartSucceeded {
                route_has_bluetooth: false
            }
            .to_json()
        );
        assert_eq!(
            json!({"kind": "SystemWillSleep"}),
            RouteEvent::SystemWillSleep.to_json()
        );
    }
}
