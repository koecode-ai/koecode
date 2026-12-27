//! [rtnetlink](https://man7.org/linux/man-pages/man7/rtnetlink.7.html) also
//! reports veth churn and IPv6 lifetime updates. Recheck the selected route
//! for each peer. Only reachability, interface, next hop or source IPv4 / IPv6
//! prefix changes can restart a direct connection.
use super::{Changes, Emit, Path};
use std::io;
use std::mem::size_of_val;
use std::net::IpAddr;
use std::os::fd::{AsRawFd, FromRawFd, OwnedFd};
use std::os::unix::net::UnixStream;
use std::thread::{self, JoinHandle};

pub struct Monitor {
    stop: UnixStream,
    worker: Option<JoinHandle<()>>,
}

fn subscribe() -> io::Result<OwnedFd> {
    // SAFETY: take sole ownership of a successful socket. sockaddr_nl has a zero
    // port id so the kernel assigns a unique one even with other subscribers.
    unsafe {
        let raw = libc::socket(
            libc::AF_NETLINK,
            libc::SOCK_RAW | libc::SOCK_CLOEXEC,
            libc::NETLINK_ROUTE,
        );
        if raw < 0 {
            return Err(io::Error::last_os_error());
        }
        let fd = OwnedFd::from_raw_fd(raw);
        let mut addr: libc::sockaddr_nl = std::mem::zeroed();
        addr.nl_family = libc::AF_NETLINK as _;
        // A VPN can select another table without editing either table.
        // https://man7.org/linux/man-pages/man8/ip-rule.8.html
        let rules = (1 << (libc::RTNLGRP_IPV4_RULE - 1)) | (1 << (libc::RTNLGRP_IPV6_RULE - 1));
        addr.nl_groups = (libc::RTMGRP_LINK
            | libc::RTMGRP_IPV4_IFADDR
            | libc::RTMGRP_IPV6_IFADDR
            | libc::RTMGRP_IPV4_ROUTE
            | libc::RTMGRP_IPV6_ROUTE) as u32
            | rules;
        if libc::bind(
            raw,
            std::ptr::from_ref(&addr).cast(),
            size_of_val(&addr) as _,
        ) < 0
        {
            return Err(io::Error::last_os_error());
        }
        Ok(fd)
    }
}

impl Monitor {
    pub fn start(emit: Emit) -> io::Result<Self> {
        let socket = subscribe()?;
        let (stop, wake) = UnixStream::pair()?;
        let mut changes = Changes::new();
        let worker = thread::Builder::new()
            .name("network".into())
            .spawn(move || {
                let poll = |fd| libc::pollfd {
                    fd,
                    events: libc::POLLIN,
                    revents: 0,
                };
                let mut fds = [poll(socket.as_raw_fd()), poll(wake.as_raw_fd())];
                loop {
                    // SAFETY: both descriptors remain owned by this thread for the entire loop.
                    if unsafe { libc::poll(fds.as_mut_ptr(), 2, -1) } < 0 {
                        if io::Error::last_os_error().kind() == io::ErrorKind::Interrupted {
                            continue;
                        }
                        break;
                    }
                    if fds[1].revents != 0 {
                        break;
                    }
                    if receive(&socket, &mut changes, &emit).is_err() {
                        break;
                    }
                }
            })?;
        Ok(Self {
            stop,
            worker: Some(worker),
        })
    }
}

// Discard the datagram. The notification itself never identifies the active route.
fn receive(socket: &OwnedFd, changes: &mut Changes, emit: &Emit) -> io::Result<()> {
    // SAFETY: a zero-length receive with MSG_TRUNC consumes one whole datagram.
    let n = unsafe {
        libc::recv(
            socket.as_raw_fd(),
            std::ptr::null_mut(),
            0,
            libc::MSG_TRUNC | libc::MSG_DONTWAIT,
        )
    };
    if n < 0 {
        let err = io::Error::last_os_error();
        if matches!(
            err.kind(),
            io::ErrorKind::Interrupted | io::ErrorKind::WouldBlock
        ) {
            return Ok(());
        }
        // Even an overflow only asks for another kernel reading.
        if err.raw_os_error() != Some(libc::ENOBUFS) {
            return Err(err);
        }
    }
    changes.refresh(emit);
    Ok(())
}

impl Drop for Monitor {
    fn drop(&mut self) {
        let _ = self.stop.shutdown(std::net::Shutdown::Both);
        if let Some(worker) = self.worker.take() {
            let _ = worker.join();
        }
    }
}

// RTM_GETROUTE returns the kernel's policy routing decision, including split
// tunnels. A fresh, unsubscribed socket receives only this lookup's reply.
pub(super) fn lookup(peer: IpAddr) -> io::Result<Option<Path>> {
    let mut request = [0u8; 48];
    let (family, size) = match peer {
        IpAddr::V4(ip) => {
            request[32..36].copy_from_slice(&ip.octets());
            (libc::AF_INET, 4)
        }
        IpAddr::V6(ip) => {
            request[32..].copy_from_slice(&ip.octets());
            (libc::AF_INET6, 16)
        }
    };
    // nlmsghdr, rtmsg and one RTA_DST attribute.
    let len = 32 + size;
    request[..4].copy_from_slice(&(len as u32).to_ne_bytes());
    request[4..6].copy_from_slice(&libc::RTM_GETROUTE.to_ne_bytes());
    request[6..8].copy_from_slice(&(libc::NLM_F_REQUEST as u16).to_ne_bytes());
    request[16] = family as u8;
    request[17] = size * 8;
    request[28..30].copy_from_slice(&(4 + size as u16).to_ne_bytes());
    request[30..32].copy_from_slice(&libc::RTA_DST.to_ne_bytes());
    let mut reply = [0u8; 8192];
    // SAFETY: the owned descriptor stays live across both synchronous calls.
    // The request and reply lengths fit the corresponding buffers.
    let n = unsafe {
        let raw = libc::socket(
            libc::AF_NETLINK,
            libc::SOCK_RAW | libc::SOCK_CLOEXEC,
            libc::NETLINK_ROUTE,
        );
        if raw < 0 {
            return Err(io::Error::last_os_error());
        }
        let fd = OwnedFd::from_raw_fd(raw);
        if libc::send(fd.as_raw_fd(), request.as_ptr().cast(), len as usize, 0) < 0 {
            return Err(io::Error::last_os_error());
        }
        libc::recv(fd.as_raw_fd(), reply.as_mut_ptr().cast(), reply.len(), 0)
    };
    if n < 0 {
        return Err(io::Error::last_os_error());
    }
    parse_route(&reply[..n as usize])
}

fn parse_route(reply: &[u8]) -> io::Result<Option<Path>> {
    let invalid = || io::Error::from(io::ErrorKind::InvalidData);
    if reply.len() < 20 {
        return Err(invalid());
    }
    let kind = u16::from_ne_bytes([reply[4], reply[5]]);
    if kind == libc::NLMSG_ERROR as u16 {
        let code = -i32::from_ne_bytes(reply[16..20].try_into().unwrap());
        return match code {
            // ip-route(8): a blackhole route reports EINVAL to a local sender.
            libc::ENETUNREACH
            | libc::EHOSTUNREACH
            | libc::EACCES
            | libc::ENETDOWN
            | libc::EINVAL => Ok(None),
            _ => Err(io::Error::from_raw_os_error(code)),
        };
    }
    if kind != libc::RTM_NEWROUTE {
        return Err(invalid());
    }
    let mut attrs = reply.get(28..).ok_or_else(invalid)?;
    let mut interface = None;
    let mut source = None;
    let mut gateway = IpAddr::V4(std::net::Ipv4Addr::UNSPECIFIED);
    let ip = |bytes: &[u8]| match bytes.len() {
        4 => Ok(IpAddr::V4(<[u8; 4]>::try_from(bytes).unwrap().into())),
        16 => Ok(IpAddr::V6(<[u8; 16]>::try_from(bytes).unwrap().into())),
        _ => Err(invalid()),
    };
    while attrs.len() >= 4 {
        let len = u16::from_ne_bytes([attrs[0], attrs[1]]) as usize;
        let data = attrs.get(4..len).ok_or_else(invalid)?;
        match u16::from_ne_bytes([attrs[2], attrs[3]]) {
            libc::RTA_OIF => {
                interface = Some(u32::from_ne_bytes(data.try_into().map_err(|_| invalid())?))
            }
            libc::RTA_PREFSRC => source = Some(ip(data)?),
            libc::RTA_GATEWAY => gateway = ip(data)?,
            libc::RTA_VIA => gateway = ip(data.get(2..).ok_or_else(invalid)?)?,
            _ => {}
        }
        attrs = attrs.get(len.next_multiple_of(4)..).unwrap_or_default();
    }
    Ok(Some(Path::new(
        interface.ok_or_else(invalid)?,
        gateway,
        source.ok_or_else(invalid)?,
    )))
}

/// Query the kernel for this socket's source and resolved peer. No packets are sent.
pub fn direct_network(source: std::net::IpAddr, peer: std::net::IpAddr) -> Option<&'static str> {
    let output = ["/usr/sbin/ip", "/usr/bin/ip"]
        .into_iter()
        .find_map(|path| {
            std::process::Command::new(path)
                .args([
                    "-j",
                    "route",
                    "get",
                    &peer.to_string(),
                    "from",
                    &source.to_string(),
                ])
                .output()
                .ok()
        })?;
    if !output.status.success() {
        return None;
    }
    let routes: Vec<serde_json::Value> = serde_json::from_slice(&output.stdout).ok()?;
    let [route] = routes.as_slice() else {
        return None;
    };
    let dev = route.get("dev")?.as_str()?;
    if dev.contains('/')
        || dev.starts_with('.')
        || route.get("type").is_some_and(|t| t != "unicast")
    {
        return None;
    }
    let interface = std::path::Path::new("/sys/class/net").join(dev);
    let physical = interface.join("device").exists()
        && std::fs::read_to_string(interface.join("type")).ok()?.trim() == "1";
    super::classify(
        dev,
        physical,
        route.get("gateway").is_none() && route.get("via").is_none(),
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::network::tests::*;

    #[test]
    fn blackhole_is_a_route_loss_but_a_failed_read_is_not() {
        let mut reply = [0u8; 20];
        reply[4..6].copy_from_slice(&(libc::NLMSG_ERROR as u16).to_ne_bytes());
        reply[16..20].copy_from_slice(&(-libc::EINVAL).to_ne_bytes());
        assert!(parse_route(&reply).unwrap().is_none());
        reply[16..20].copy_from_slice(&(-libc::ENOBUFS).to_ne_bytes());
        assert!(parse_route(&reply).is_err());
    }

    #[test]
    fn watches_both_policy_rule_groups() {
        let socket = subscribe().unwrap();
        // SAFETY: getsockname writes into a correctly sized local netlink address.
        unsafe {
            let mut addr: libc::sockaddr_nl = std::mem::zeroed();
            let mut len = size_of_val(&addr) as libc::socklen_t;
            assert_eq!(
                libc::getsockname(
                    socket.as_raw_fd(),
                    std::ptr::from_mut(&mut addr).cast(),
                    &mut len
                ),
                0
            );
            for group in [libc::RTNLGRP_IPV4_RULE, libc::RTNLGRP_IPV6_RULE] {
                assert_ne!(addr.nl_groups & (1 << (group - 1)), 0);
            }
        }
    }

    #[test]
    fn unrelated_container_link_address_and_route_notifications() {
        let (emit, events) = recording();
        let mut changes = Changes::new();
        let (kernel, listener) = std::os::unix::net::UnixDatagram::pair().unwrap();
        let listener = OwnedFd::from(listener);
        // Link, address and route notifications from a container's veth, including
        // a delete for an interface that predates the monitor.
        for kind in [
            libc::RTM_DELLINK,
            libc::RTM_NEWLINK,
            libc::RTM_NEWADDR,
            libc::RTM_NEWROUTE,
            libc::RTM_DELROUTE,
            libc::RTM_DELADDR,
            libc::RTM_DELLINK,
        ] {
            let mut packet = [0u8; 32];
            packet[..4].copy_from_slice(&32u32.to_ne_bytes());
            packet[4..6].copy_from_slice(&kind.to_ne_bytes());
            packet[16] = libc::AF_INET as u8;
            packet[20..24].copy_from_slice(&1234u32.to_ne_bytes());
            kernel.send(&packet).unwrap();
            receive(&listener, &mut changes, &emit).unwrap();
        }
        assert!(events.try_recv().is_err());
        assert!(lookup([127, 0, 0, 1].into()).unwrap().is_some());
    }
}
