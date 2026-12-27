//! The input devices and their changes (Android's `AndroidAudioRoutes` device callback, Swift's HAL listeners): the
//! list `cpal` gives, compared with the previous one, becomes `RouteNewDeviceAvailable`, `RouteDeviceLost` and
//! `InputDeviceChanged`. `cpal` has no device notifications, so [`DeviceMonitor`] polls the list; the diff is pure
//! ([`DeviceSnapshot::changes_since`]).

use std::collections::BTreeSet;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::time::Duration;

use cpal::traits::{DeviceTrait, HostTrait};
use serde_json::{json, Value};

use super::event::{RouteEvent, RouteEventSink};
use crate::facts;
use crate::log::VoiceLog;

/// How an input is connected, as far as the route machine cares.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum InputKind {
    /// The machine's own microphone.
    BuiltIn,
    /// A Bluetooth headset: its id counts in the machine's Bluetooth sets.
    Bluetooth,
    /// Anything else that can come and go (USB, a jack, a dock).
    External,
    /// What the system builds on top of devices (ALSA's `default`, PipeWire's and PulseAudio's plugins, aggregates):
    /// it never comes or goes on its own.
    Virtual,
}

impl InputKind {
    pub fn code(self) -> &'static str {
        match self {
            InputKind::BuiltIn => "built_in",
            InputKind::Bluetooth => "bluetooth",
            InputKind::External => "external",
            InputKind::Virtual => "virtual",
        }
    }

    /// Whether its arrival or departure is a route event (Android: «a new external device»).
    pub fn is_external(self) -> bool {
        matches!(self, InputKind::Bluetooth | InputKind::External)
    }

    /// The kind of a `cpal` input from its description. Linux's ALSA rarely says the interface, so the names decide
    /// there: BlueZ's devices are Bluetooth, the server plugins and `default` are virtual.
    pub fn classify(interface: cpal::InterfaceType, id: &str, name: &str) -> Self {
        use cpal::InterfaceType as I;
        let text = format!("{id} {name}").to_ascii_lowercase();
        match interface {
            I::Bluetooth => InputKind::Bluetooth,
            I::BuiltIn => InputKind::BuiltIn,
            I::Virtual | I::Aggregate | I::Network => InputKind::Virtual,
            _ if text.contains("bluez") || text.contains("bluetooth") => InputKind::Bluetooth,
            I::Usb
            | I::FireWire
            | I::Thunderbolt
            | I::Line
            | I::Hdmi
            | I::DisplayPort
            | I::Spdif => InputKind::External,
            _ if Self::is_virtual_name(&text) => InputKind::Virtual,
            _ => InputKind::External,
        }
    }

    fn is_virtual_name(text: &str) -> bool {
        const VIRTUAL: [&str; 8] = [
            "alsa:default",
            "alsa:sysdefault",
            "alsa:pipewire",
            "alsa:pulse",
            "alsa:jack",
            "alsa:dsnoop",
            "alsa:null",
            "alsa:samplerate",
        ];
        VIRTUAL.iter().any(|v| text.starts_with(v))
    }
}

/// One input device.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct InputDevice {
    /// `cpal`'s id (`coreaudio:…`, `alsa:hw:1,0`): the same every time the same device connects.
    pub id: String,
    pub name: String,
    pub kind: InputKind,
}

impl InputDevice {
    pub fn to_json(&self) -> Value {
        json!({"id": self.id, "name": self.name, "kind": self.kind.code()})
    }
}

/// The inputs at one moment, and the system's default one.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct DeviceSnapshot {
    pub inputs: Vec<InputDevice>,
    pub default_input: Option<String>,
}

impl DeviceSnapshot {
    /// The ids of the Bluetooth inputs.
    pub fn bluetooth_ids(&self) -> BTreeSet<String> {
        self.inputs
            .iter()
            .filter(|d| d.kind == InputKind::Bluetooth)
            .map(|d| d.id.clone())
            .collect()
    }

    /// `StartSucceeded(routeHasBluetooth)`: whether the input a capture uses is Bluetooth: `preferred` (a `cpal`
    /// id) when it is connected, else the default input.
    pub fn uses_bluetooth(&self, preferred: Option<&str>) -> bool {
        let connected = |id: &str| self.inputs.iter().find(|d| d.id == id);
        preferred
            .and_then(connected)
            .or_else(|| self.default_input.as_deref().and_then(connected))
            .is_some_and(|d| d.kind == InputKind::Bluetooth)
    }

    fn external_ids(&self) -> BTreeSet<&str> {
        self.inputs
            .iter()
            .filter(|d| d.kind.is_external())
            .map(|d| d.id.as_str())
            .collect()
    }

    /// The events from `previous` to this one, in the order the machine takes them: arrivals, departures, then a
    /// changed default input. One poll is one change: several devices in it are one event of each kind.
    pub fn changes_since(&self, previous: &DeviceSnapshot) -> Vec<RouteEvent> {
        let mut events = Vec::new();
        let now = self.external_ids();
        let before = previous.external_ids();
        let snapshot_ids = self.bluetooth_ids();
        let arrived: Vec<&str> = now.difference(&before).copied().collect();
        if !arrived.is_empty() {
            let previous_bluetooth = previous.bluetooth_ids();
            // «The last one wins»: of several arrivals in one poll, the last Bluetooth one the system lists.
            let just_arrived_id = self
                .inputs
                .iter()
                .rev()
                .find(|d| d.kind == InputKind::Bluetooth && !previous_bluetooth.contains(&d.id))
                .map(|d| d.id.clone());
            events.push(RouteEvent::RouteNewDeviceAvailable {
                just_arrived_id,
                snapshot_ids: snapshot_ids.clone(),
            });
        }
        let left = before.difference(&now).count();
        if left > 0 {
            let bluetooth_leaver_ids = previous
                .bluetooth_ids()
                .difference(&snapshot_ids)
                .cloned()
                .collect();
            events.push(RouteEvent::RouteDeviceLost {
                bluetooth_leaver_ids,
                snapshot_ids,
            });
        }
        if self.default_input != previous.default_input {
            events.push(RouteEvent::InputDeviceChanged);
        }
        events
    }

    /// For the `routes` command and the log.
    pub fn to_json(&self) -> Value {
        json!({
            "default_input": self.default_input,
            "inputs": self.inputs.iter().map(InputDevice::to_json).collect::<Vec<_>>(),
        })
    }

    /// The inputs `cpal`'s default host sees now.
    pub fn read() -> Result<Self, String> {
        let host = cpal::default_host();
        let default_input = host
            .default_input_device()
            .and_then(|d| d.id().ok())
            .map(|id| id.to_string());
        let devices = host.input_devices().map_err(|e| e.to_string())?;
        let mut inputs = Vec::new();
        for device in devices {
            let Ok(id) = device.id().map(|id| id.to_string()) else {
                continue;
            };
            let (name, mut interface) = match device.description() {
                Ok(d) => (d.name().to_string(), d.interface_type()),
                Err(_) => (id.clone(), cpal::InterfaceType::Unknown),
            };
            if interface == cpal::InterfaceType::Unknown {
                interface = crate::platform::interface_of(&id).unwrap_or(interface);
            }
            let kind = InputKind::classify(interface, &id, &name);
            inputs.push(InputDevice { id, name, kind });
        }
        Ok(Self {
            inputs,
            default_input,
        })
    }
}

/// Polls the inputs every [`DeviceMonitor::INTERVAL`] on a `koe-voice-devices` thread and sends their changes. The
/// first list is the baseline: it sends nothing (as `AndroidAudioRoutes` ignores the callback's initial burst).
pub struct DeviceMonitor {
    running: Arc<AtomicBool>,
}

impl DeviceMonitor {
    /// Swift coalesces the HAL's bursts for about this long; a poll this often stays below it.
    pub const INTERVAL: Duration = Duration::from_millis(1_000);

    pub fn start(sink: RouteEventSink, log: Arc<dyn VoiceLog>) -> std::io::Result<Self> {
        let running = Arc::new(AtomicBool::new(true));
        let alive = running.clone();
        std::thread::Builder::new()
            .name("koe-voice-devices".into())
            .spawn(move || {
                let mut previous = DeviceSnapshot::read().unwrap_or_default();
                while alive.load(Ordering::SeqCst) {
                    std::thread::sleep(Self::INTERVAL);
                    let current = match DeviceSnapshot::read() {
                        Ok(s) => s,
                        Err(e) => {
                            log.log("route_devices_error", facts![("error", e)]);
                            continue;
                        }
                    };
                    let events = current.changes_since(&previous);
                    if !events.is_empty() {
                        log.log(
                            "route_devices",
                            facts![
                                ("devices", current.to_json()),
                                (
                                    "events",
                                    events.iter().map(|e| e.to_json()).collect::<Vec<_>>()
                                ),
                            ],
                        );
                    }
                    for event in events {
                        sink(event);
                    }
                    previous = current;
                }
            })?;
        Ok(Self { running })
    }

    /// Stops polling (the thread ends within one interval).
    pub fn stop(&self) {
        self.running.store(false, Ordering::SeqCst);
    }
}

impl Drop for DeviceMonitor {
    fn drop(&mut self) {
        self.stop();
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use cpal::InterfaceType as I;

    fn device(id: &str, kind: InputKind) -> InputDevice {
        InputDevice {
            id: id.into(),
            name: id.into(),
            kind,
        }
    }

    fn snapshot(inputs: &[InputDevice], default_input: &str) -> DeviceSnapshot {
        DeviceSnapshot {
            inputs: inputs.to_vec(),
            default_input: Some(default_input.into()),
        }
    }

    fn ids(v: &[&str]) -> BTreeSet<String> {
        v.iter().map(|s| s.to_string()).collect()
    }

    #[test]
    fn the_same_list_produces_nothing() {
        let mic = device("coreaudio:mic", InputKind::BuiltIn);
        let s = snapshot(&[mic], "coreaudio:mic");
        assert!(s.changes_since(&s.clone()).is_empty());
    }

    #[test]
    fn a_bluetooth_headset_that_arrives_is_the_one_that_just_arrived() {
        let mic = device("coreaudio:mic", InputKind::BuiltIn);
        let old_bt = device("coreaudio:bt-car", InputKind::Bluetooth);
        let new_bt = device("coreaudio:bt-buds", InputKind::Bluetooth);
        let before = snapshot(&[mic.clone(), old_bt.clone()], "coreaudio:mic");
        let after = snapshot(&[mic, old_bt, new_bt], "coreaudio:mic");
        assert_eq!(
            vec![RouteEvent::RouteNewDeviceAvailable {
                just_arrived_id: Some("coreaudio:bt-buds".into()),
                snapshot_ids: ids(&["coreaudio:bt-buds", "coreaudio:bt-car"]),
            }],
            after.changes_since(&before)
        );
    }

    #[test]
    fn a_usb_mic_arrives_without_a_bluetooth_id() {
        let mic = device("alsa:hw:0,0", InputKind::BuiltIn);
        let usb = device("alsa:hw:1,0", InputKind::External);
        let before = snapshot(std::slice::from_ref(&mic), "alsa:default");
        let after = snapshot(&[mic, usb], "alsa:default");
        assert_eq!(
            vec![RouteEvent::RouteNewDeviceAvailable {
                just_arrived_id: None,
                snapshot_ids: ids(&[]),
            }],
            after.changes_since(&before)
        );
    }

    #[test]
    fn a_headset_that_leaves_and_takes_the_default_input_with_it() {
        let mic = device("coreaudio:mic", InputKind::BuiltIn);
        let bt = device("coreaudio:bt", InputKind::Bluetooth);
        let before = snapshot(&[mic.clone(), bt], "coreaudio:bt");
        let after = snapshot(&[mic], "coreaudio:mic");
        assert_eq!(
            vec![
                RouteEvent::RouteDeviceLost {
                    bluetooth_leaver_ids: ids(&["coreaudio:bt"]),
                    snapshot_ids: ids(&[]),
                },
                RouteEvent::InputDeviceChanged,
            ],
            after.changes_since(&before)
        );
    }

    #[test]
    fn built_in_and_virtual_inputs_never_produce_arrivals_or_departures() {
        let before = snapshot(&[device("alsa:hw:0,0", InputKind::BuiltIn)], "alsa:default");
        let after = snapshot(
            &[device("alsa:pipewire", InputKind::Virtual)],
            "alsa:default",
        );
        assert!(after.changes_since(&before).is_empty());
    }

    #[test]
    fn only_the_default_input_changing_is_input_device_changed() {
        let a = device("coreaudio:a", InputKind::BuiltIn);
        let b = device("coreaudio:b", InputKind::External);
        let before = snapshot(&[a.clone(), b.clone()], "coreaudio:a");
        let after = snapshot(&[a, b], "coreaudio:b");
        assert_eq!(
            vec![RouteEvent::InputDeviceChanged],
            after.changes_since(&before)
        );
    }

    #[test]
    fn the_capture_uses_bluetooth_when_its_input_is_a_bluetooth_one() {
        let mic = device("coreaudio:mic", InputKind::BuiltIn);
        let bt = device("coreaudio:bt", InputKind::Bluetooth);
        let s = snapshot(&[mic, bt], "coreaudio:mic");
        assert!(!s.uses_bluetooth(None));
        assert!(s.uses_bluetooth(Some("coreaudio:bt")));
        // A preferred input that left: the default one is used.
        assert!(!s.uses_bluetooth(Some("coreaudio:gone")));
        let on_bt = DeviceSnapshot {
            default_input: Some("coreaudio:bt".into()),
            ..s
        };
        assert!(on_bt.uses_bluetooth(None));
    }

    #[test]
    fn devices_are_classified_by_interface_and_on_alsa_by_name() {
        assert_eq!(
            InputKind::Bluetooth,
            InputKind::classify(I::Bluetooth, "coreaudio:x", "AirPods")
        );
        assert_eq!(
            InputKind::BuiltIn,
            InputKind::classify(I::BuiltIn, "coreaudio:x", "MacBook Pro Microphone")
        );
        assert_eq!(
            InputKind::External,
            InputKind::classify(I::Usb, "coreaudio:y", "Yeti")
        );
        assert_eq!(
            InputKind::Virtual,
            InputKind::classify(I::Aggregate, "coreaudio:z", "Aggregate")
        );
        assert_eq!(
            InputKind::Bluetooth,
            InputKind::classify(I::Unknown, "alsa:bluez_input.AA", "Buds")
        );
        assert_eq!(
            InputKind::Virtual,
            InputKind::classify(I::Unknown, "alsa:default", "Default")
        );
        assert_eq!(
            InputKind::Virtual,
            InputKind::classify(I::Unknown, "alsa:pipewire", "PipeWire")
        );
        assert_eq!(
            InputKind::External,
            InputKind::classify(I::Unknown, "alsa:hw:1,0", "USB Audio")
        );
    }
}

#[cfg(test)]
mod machine {
    use super::*;

    /// The real devices of this machine and the sleep watcher: by hand (`-- --ignored --nocapture`), never in the
    /// check (it reads the audio devices, never the microphone).
    #[test]
    #[ignore = "reads this machine's audio devices"]
    fn this_machine_lists_its_inputs_and_watches_its_sleep() {
        let snapshot = DeviceSnapshot::read().unwrap();
        println!(
            "{}",
            serde_json::to_string_pretty(&snapshot.to_json()).unwrap()
        );
        assert!(snapshot.changes_since(&snapshot).is_empty());
        crate::platform::watch_sleep(Arc::new(|e| println!("{e:?}"))).unwrap();
        println!("mic permission: {:?}", crate::platform::mic_permission());
    }
}
