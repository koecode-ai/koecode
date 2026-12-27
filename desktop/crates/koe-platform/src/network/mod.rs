//! Native path invalidation. The page never needs interface or routing data.
#[cfg(target_os = "linux")]
mod linux;
#[cfg(target_os = "linux")]
pub use linux::Monitor;
#[cfg(windows)]
mod windows;
#[cfg(windows)]
pub use windows::Monitor;

const EVENT: &str = "koe-platform:network-changed";
use std::collections::BTreeMap;
use std::net::IpAddr;
use std::sync::Mutex;

#[cfg(target_os = "linux")]
use linux::lookup;
#[cfg(windows)]
use windows::lookup;

#[derive(Clone, serde::Serialize, Default)]
pub struct Change {
    fallback: bool,
    direct: BTreeMap<String, bool>,
}

type Emit = Box<dyn Fn(&'static str, Change) + Send + Sync>;

mod paths {
    use super::*;

    #[derive(Clone, Copy, PartialEq, Eq)]
    pub(super) struct Path {
        interface: u32,
        gateway: IpAddr,
        source: IpAddr,
    }

    impl Path {
        pub(super) fn new(interface: u32, gateway: IpAddr, source: IpAddr) -> Self {
            let source = match source {
                IpAddr::V6(ip) => IpAddr::V6((u128::from(ip) & (u128::MAX << 64)).into()),
                ip => ip,
            };
            Self {
                interface,
                gateway,
                source,
            }
        }
    }

    struct Reading {
        peer: IpAddr,
        last: Option<Option<Path>>,
    }

    impl Reading {
        fn new(peer: IpAddr) -> Self {
            Self {
                peer,
                last: lookup(peer).ok(),
            }
        }

        fn update(&mut self, read: fn(IpAddr) -> std::io::Result<Option<Path>>) -> bool {
            let Ok(now) = read(self.peer) else {
                return false;
            };
            self.last.replace(now).is_some_and(|old| old != now)
        }
    }

    // One guard per direct candidate, including the winning socket. The transport
    // drops the guard when the candidate loses, closes or is cancelled.
    pub struct Watch(String);
    static WATCHES: Mutex<BTreeMap<String, (String, Reading)>> = Mutex::new(BTreeMap::new());

    impl Watch {
        pub fn new(handle: &str, engine: &str, peer: IpAddr) -> Self {
            let mut watches = WATCHES.lock().unwrap_or_else(|e| e.into_inner());
            watches.insert(handle.into(), (engine.into(), Reading::new(peer)));
            Self(handle.into())
        }
    }

    impl Drop for Watch {
        fn drop(&mut self) {
            WATCHES
                .lock()
                .unwrap_or_else(|e| e.into_inner())
                .remove(&self.0);
        }
    }

    #[test]
    fn address_and_route_without_an_offline_interval() {
        let mut reading = Reading {
            peer: [10, 0, 0, 1].into(),
            last: None,
        };
        let first = |_| {
            Ok(Some(Path::new(
                2,
                [10, 0, 0, 1].into(),
                [10, 0, 0, 2].into(),
            )))
        };
        assert!(!reading.update(first));
        assert!(!reading.update(first));
        assert!(reading.update(|_| Ok(Some(Path::new(
            2,
            [10, 0, 0, 1].into(),
            [10, 0, 0, 3].into()
        )))));
        assert!(reading.update(first));
        assert!(reading.update(|_| Ok(None)));
        assert!(!reading.update(|_| Ok(None)));
        assert!(reading.update(first));
    }

    #[test]
    fn selected_interface_changes_and_returns() {
        let (emit, events) = super::tests::recording();
        let mut changes = Changes([1, 2].map(|n| Reading {
            peer: [10, 0, 0, n].into(),
            last: None,
        }));
        let original = |ip| Ok(Some(Path::new(1, ip, ip)));
        changes.sample(&emit, original);
        changes.sample(&emit, original);
        assert!(events.try_recv().is_err());
        changes.sample(&emit, |ip| Ok(Some(Path::new(2, ip, ip))));
        super::tests::expect_event(&events);
        changes.sample(&emit, original);
        super::tests::expect_event(&events);
    }

    pub(super) struct Changes([Reading; 2]);

    impl Changes {
        pub(super) fn new() -> Self {
            // Off-link lookups for retries and local tunnel proxies without a
            // direct peer. Documentation addresses, no packets or DNS requests.
            Self([
                Reading::new([192, 0, 2, 1].into()),
                Reading::new([0x2001, 0xdb8, 0, 0, 0, 0, 0, 1].into()),
            ])
        }

        pub(super) fn refresh(&mut self, emit: &Emit) {
            self.sample(emit, lookup);
        }

        fn sample(&mut self, emit: &Emit, read: fn(IpAddr) -> std::io::Result<Option<Path>>) {
            let mut change = Change::default();
            for reading in &mut self.0 {
                change.fallback |= reading.update(read);
            }
            for (engine, reading) in WATCHES
                .lock()
                .unwrap_or_else(|e| e.into_inner())
                .values_mut()
            {
                *change.direct.entry(engine.clone()).or_default() |= reading.update(read);
            }
            if change.fallback || change.direct.values().any(|v| *v) {
                emit(EVENT, change);
            }
        }
    }
}

pub use paths::Watch;
use paths::{Changes, Path};

#[cfg(target_os = "linux")]
pub use linux::direct_network;
#[cfg(windows)]
pub use windows::direct_network;

/// Only return known names. Never pass arbitrary system strings to the page.
fn classify(name: &str, physical: bool, on_link: bool) -> Option<&'static str> {
    match name {
        "tailscale0" | "Tailscale" | "Tailscale Tunnel" => Some("Tailscale"),
        name if name.starts_with("ZeroTier One") => Some("ZeroTier"),
        _ if physical && on_link => Some("lan"),
        _ => None,
    }
}

#[test]
fn direct_network_requires_evidence() {
    assert_eq!(classify("tailscale0", false, false), Some("Tailscale"));
    assert_eq!(
        classify("ZeroTier One Virtual Port", false, true),
        Some("ZeroTier")
    );
    assert_eq!(classify("eth0", true, true), Some("lan"));
    assert_eq!(classify("eth0", true, false), None);
    assert_eq!(classify("tun0", false, true), None);
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::mpsc::{channel, Receiver};

    pub fn recording() -> (Emit, Receiver<&'static str>) {
        let (send, received) = channel();
        (
            Box::new(move |event, _| {
                let _ = send.send(event);
            }),
            received,
        )
    }

    pub fn expect_event(events: &Receiver<&str>) {
        let event = events.try_recv().unwrap();
        assert_eq!(event, "koe-platform:network-changed");
        println!("native-event={event}");
        assert!(events.try_recv().is_err());
    }

    #[test]
    fn register_and_unregister_twice() {
        for _ in 0..2 {
            drop(Monitor::start(recording().0).unwrap());
        }
    }
}
