//! IP Helper change rows are partial. Recheck the best interface and
//! [route](https://learn.microsoft.com/windows/win32/api/netioapi/nf-netioapi-getbestroute2)
//! to each peer. Automatic metrics can fluctuate with link speed without
//! changing reachability, interface, next hop or source IPv4 / IPv6 prefix.
use super::{Changes, Emit, Path};
use std::ffi::c_void;
use std::io;
use std::net::IpAddr;
use std::ptr;
use std::sync::Mutex;
use windows_sys::Win32::NetworkManagement::IpHelper::*;
use windows_sys::Win32::Networking::WinSock::{AF_INET, AF_UNSPEC, SOCKADDR_INET};

fn ip(addr: &SOCKADDR_INET) -> IpAddr {
    // SAFETY: IP Helper supplies IPv4 or IPv6, discriminated by the common family.
    unsafe {
        if addr.si_family == AF_INET {
            addr.Ipv4.sin_addr.S_un.S_addr.to_ne_bytes().into()
        } else {
            addr.Ipv6.sin6_addr.u.Byte.into()
        }
    }
}

fn selected(route: &MIB_IPFORWARD_ROW2, source: &SOCKADDR_INET) -> Path {
    Path::new(route.InterfaceIndex, ip(&route.NextHop), ip(source))
}

pub(super) fn lookup(peer: IpAddr) -> io::Result<Option<Path>> {
    use windows_sys::Win32::Foundation::{
        ERROR_FILE_NOT_FOUND, ERROR_HOST_UNREACHABLE, ERROR_NETWORK_UNREACHABLE, ERROR_NOT_FOUND,
        ERROR_NOT_SUPPORTED,
    };
    let mut route = MIB_IPFORWARD_ROW2::default();
    let mut source = SOCKADDR_INET::default();
    let destination = socket_ip(peer);
    let mut index = 0;
    // SAFETY: both synchronous calls borrow the same initialized destination.
    // Ask for the current interface first, then its gateway and source.
    let code = unsafe {
        let status = GetBestInterfaceEx(ptr::from_ref(&destination).cast(), &mut index);
        if status != 0 {
            status
        } else {
            GetBestRoute2(
                ptr::null(),
                index,
                ptr::null(),
                &destination,
                0,
                &mut route,
                &mut source,
            )
        }
    };
    match code {
        0 => Ok(Some(selected(&route, &source))),
        ERROR_NOT_FOUND
        | ERROR_NETWORK_UNREACHABLE
        | ERROR_HOST_UNREACHABLE
        | ERROR_FILE_NOT_FOUND
        | ERROR_NOT_SUPPORTED => Ok(None),
        code => Err(io::Error::from_raw_os_error(code as _)),
    }
}

struct State {
    emit: Emit,
    changes: Mutex<Changes>,
}

unsafe fn changed(context: *const c_void, kind: MIB_NOTIFICATION_TYPE) {
    if kind == MibInitialNotification {
        return;
    }
    // SAFETY: Monitor owns this stable allocation until all subscriptions drain.
    let state = unsafe { &*context.cast::<State>() };
    state
        .changes
        .lock()
        .unwrap_or_else(|e| e.into_inner())
        .refresh(&state.emit);
}

unsafe extern "system" fn address(
    context: *const c_void,
    _: *const MIB_UNICASTIPADDRESS_ROW,
    kind: MIB_NOTIFICATION_TYPE,
) {
    unsafe { changed(context, kind) }
}

unsafe extern "system" fn route(
    context: *const c_void,
    _: *const MIB_IPFORWARD_ROW2,
    kind: MIB_NOTIFICATION_TYPE,
) {
    unsafe { changed(context, kind) }
}

// An interface cost or status update can change the best route without
// changing any route row. Only the resulting lookup can invalidate a path.
// https://learn.microsoft.com/windows/win32/api/netioapi/nf-netioapi-notifyipinterfacechange
unsafe extern "system" fn interface(
    context: *const c_void,
    _: *const MIB_IPINTERFACE_ROW,
    kind: MIB_NOTIFICATION_TYPE,
) {
    unsafe { changed(context, kind) }
}

pub struct Monitor {
    state: Option<Box<State>>,
    handles: Vec<usize>,
}

impl Monitor {
    pub fn start(emit: Emit) -> io::Result<Self> {
        let state = Box::new(State {
            emit,
            changes: Mutex::new(Changes::new()),
        });
        let context = ptr::from_ref(&*state).cast();
        let mut monitor = Self {
            state: Some(state),
            handles: Vec::new(),
        };
        let mut handle = ptr::null_mut();
        // SAFETY: all callbacks share the boxed state. Drop also cancels a
        // partial registration if a later subscription fails.
        unsafe {
            let code =
                NotifyUnicastIpAddressChange(AF_UNSPEC, Some(address), context, false, &mut handle);
            if code != 0 {
                return Err(io::Error::from_raw_os_error(code as _));
            }
            monitor.handles.push(handle as usize);
            let code = NotifyRouteChange2(AF_UNSPEC, Some(route), context, false, &mut handle);
            if code != 0 {
                return Err(io::Error::from_raw_os_error(code as _));
            }
            monitor.handles.push(handle as usize);
            let code =
                NotifyIpInterfaceChange(AF_UNSPEC, Some(interface), context, false, &mut handle);
            if code != 0 {
                return Err(io::Error::from_raw_os_error(code as _));
            }
            monitor.handles.push(handle as usize);
        }
        Ok(monitor)
    }
}

impl Drop for Monitor {
    fn drop(&mut self) {
        for handle in self.handles.drain(..) {
            // SAFETY: cancel from outside the callbacks and wait for them before
            // freeing their context. Keep it alive if Windows cannot cancel.
            if unsafe { CancelMibChangeNotify2(handle as _) } != 0 {
                std::mem::forget(self.state.take());
            }
        }
    }
}
fn socket_ip(address: IpAddr) -> SOCKADDR_INET {
    use windows_sys::Win32::Networking::WinSock::{AF_INET6, SOCKADDR_IN, SOCKADDR_IN6};
    match address {
        IpAddr::V4(v4) => {
            let mut addr = SOCKADDR_IN {
                sin_family: AF_INET,
                ..Default::default()
            };
            addr.sin_addr.S_un.S_addr = u32::from_ne_bytes(v4.octets());
            SOCKADDR_INET { Ipv4: addr }
        }
        IpAddr::V6(v6) => {
            let mut addr = SOCKADDR_IN6 {
                sin6_family: AF_INET6,
                ..Default::default()
            };
            addr.sin6_addr.u.Byte = v6.octets();
            SOCKADDR_INET { Ipv6: addr }
        }
    }
}

/// IP Helper resolves the route for the winning socket, including routing through a VPN.
pub fn direct_network(source: IpAddr, peer: IpAddr) -> Option<&'static str> {
    let mut route = MIB_IPFORWARD_ROW2::default();
    let mut best = SOCKADDR_INET::default();
    // SAFETY: all input and output buffers are live for these synchronous IP Helper calls.
    unsafe {
        if GetBestRoute2(
            ptr::null(),
            0,
            &socket_ip(source),
            &socket_ip(peer),
            0,
            &mut route,
            &mut best,
        ) != 0
            || ip(&best) != source
        {
            return None;
        }
        let mut row = MIB_IF_ROW2 {
            InterfaceLuid: route.InterfaceLuid,
            ..Default::default()
        };
        if GetIfEntry2(&mut row) != 0 {
            return None;
        }
        let description =
            String::from_utf16(&row.Description[..row.Description.iter().position(|&c| c == 0)?])
                .ok()?;
        // HardwareInterface is bit 0. Require Ethernet or Wi-Fi and an on-link next hop.
        let physical =
            row.InterfaceAndOperStatusFlags._bitfield & 1 != 0 && matches!(row.Type, 6 | 71);
        super::classify(&description, physical, ip(&route.NextHop).is_unspecified())
    }
}

#[test]
fn interface_notifications_resample_without_forcing_a_restart() {
    let (emit, events) = super::tests::recording();
    let monitor = Monitor::start(emit).unwrap();
    assert_eq!(monitor.handles.len(), 3);
    let context = ptr::from_ref(monitor.state.as_deref().unwrap()).cast();
    // SAFETY: the live monitor owns the callback state throughout.
    unsafe {
        interface(context, ptr::null(), MibInitialNotification);
        interface(context, &Default::default(), MibParameterNotification);
    }
    assert!(events.try_recv().is_err());
}

#[test]
fn metric_and_privacy_rotation_preserve_the_selected_path() {
    let source = |last| socket_ip([0x2001, 0xdb8, 0, 0, 0, 0, 0, last].into());
    let mut route = MIB_IPFORWARD_ROW2 {
        InterfaceIndex: 2,
        NextHop: source(1),
        ..Default::default()
    };
    let initial = selected(&route, &source(2));
    route.Metric += 10;
    assert!(selected(&route, &source(3)) == initial);
    route.NextHop = source(4);
    assert!(selected(&route, &source(3)) != initial);
    route.NextHop = source(1);
    route.InterfaceIndex += 1;
    assert!(selected(&route, &source(3)) != initial);
}
