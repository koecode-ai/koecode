//! DNS-SD is only an address book. The normal PIN flow verifies the selected peer.
use mdns_sd::{ServiceDaemon, ServiceEvent};
use serde::Serialize;
use std::{collections::BTreeMap, net::IpAddr};
use tauri::{ipc::Channel, Manager, Runtime, Webview};

const SERVICE: &str = "_koecode._tcp.local.";

#[derive(Clone, Serialize)]
pub(crate) struct Engine {
    name: String,
    hosts: Vec<IpAddr>,
    port: u16,
}

// The webview owns the browser. Closing the resource also ends the receiver task.
struct Browser(ServiceDaemon);
impl tauri::Resource for Browser {}
impl Drop for Browser {
    fn drop(&mut self) {
        let _ = self.0.shutdown();
    }
}

fn endpoints(addresses: impl Iterator<Item = IpAddr>, local: &[IpAddr]) -> Option<Vec<IpAddr>> {
    let mut hosts = Vec::new();
    for ip in addresses {
        if local.contains(&ip) || ip.is_loopback() {
            return None;
        }
        // The PIN dialer accepts literal addresses without an IPv6 interface scope.
        if ip.is_unspecified()
            || ip.is_multicast()
            || matches!(ip, IpAddr::V6(v) if v.is_unicast_link_local())
        {
            continue;
        }
        hosts.push(ip);
    }
    (!hosts.is_empty()).then_some(hosts)
}

#[tauri::command]
pub(crate) async fn browse_engines<R: Runtime>(
    webview: Webview<R>,
    updates: Channel<Option<Vec<Engine>>>,
) -> Result<u32, String> {
    let browser = Browser(ServiceDaemon::new().map_err(|e| e.to_string())?);
    let events = browser.0.browse(SERVICE).map_err(|e| e.to_string())?;
    let id = webview.resources_table().add(browser);
    tauri::async_runtime::spawn(async move {
        let mut engines = BTreeMap::new();
        while let Ok(event) = events.recv_async().await {
            match event {
                ServiceEvent::ServiceResolved(info) => {
                    let Ok(interfaces) = if_addrs::get_if_addrs() else {
                        let _ = updates.send(None);
                        return;
                    };
                    let local: Vec<_> = interfaces.iter().map(|i| i.ip()).collect();
                    let key = info.fullname.to_ascii_lowercase();
                    engines.remove(&key);
                    if let Some(hosts) =
                        endpoints(info.addresses.iter().map(|a| a.to_ip_addr()), &local)
                    {
                        if let Some(name) = info
                            .fullname
                            .get(..info.fullname.len().saturating_sub(SERVICE.len() + 1))
                        {
                            engines.insert(
                                key,
                                Engine {
                                    name: name.to_owned(),
                                    hosts,
                                    port: info.port,
                                },
                            );
                        }
                    }
                }
                ServiceEvent::ServiceRemoved(_, name) => {
                    engines.remove(&name.to_ascii_lowercase());
                }
                _ => continue,
            }
            if updates
                .send(Some(engines.values().cloned().collect()))
                .is_err()
            {
                return;
            }
        }
        let _ = updates.send(None);
    });
    Ok(id)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hides_the_whole_local_record_and_keeps_every_remote_address() {
        let own = "192.0.2.1".parse().unwrap();
        let other = "192.0.2.2".parse().unwrap();
        let v6 = "2001:db8::1".parse().unwrap();
        assert_eq!(endpoints([other, own].into_iter(), &[own]), None);
        assert_eq!(
            endpoints([v6, other].into_iter(), &[own]),
            Some(vec![v6, other])
        );
        assert_eq!(endpoints(["::".parse().unwrap()].into_iter(), &[own]), None);
        assert_eq!(endpoints([v6].into_iter(), &[own]), Some(vec![v6]));
    }
}
