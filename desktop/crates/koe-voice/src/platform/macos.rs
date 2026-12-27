//! macOS: the microphone's permission (`AVCaptureDevice`) and the system's sleep (IOKit's root power domain).

use std::ffi::c_void;

use objc2::runtime::AnyObject;
use objc2::{class, msg_send};

use super::MicPermission;
use crate::routes::{RouteEvent, RouteEventSink};

#[link(name = "AVFoundation", kind = "framework")]
extern "C" {
    static AVMediaTypeAudio: *const AnyObject;
}

/// `AVCaptureDevice.authorizationStatus(for: .audio)`: 0 not determined, 1 restricted, 2 denied, 3 authorized.
pub fn mic_permission() -> MicPermission {
    // SAFETY: a class method of AVFoundation, linked above, with its own constant; it returns an NSInteger.
    let status: isize = unsafe {
        msg_send![class!(AVCaptureDevice), authorizationStatusForMediaType: AVMediaTypeAudio]
    };
    match status {
        3 => MicPermission::Granted,
        0 => MicPermission::Undetermined,
        _ => MicPermission::Denied,
    }
}

type IoConnect = u32;
type IoObject = u32;
type NotificationPort = *mut c_void;
type RunLoopSource = *const c_void;
type InterestCallback = extern "C" fn(*mut c_void, IoObject, u32, *mut c_void);

#[link(name = "IOKit", kind = "framework")]
extern "C" {
    fn IORegisterForSystemPower(
        refcon: *mut c_void,
        port: *mut NotificationPort,
        callback: InterestCallback,
        notifier: *mut IoObject,
    ) -> IoConnect;
    fn IONotificationPortGetRunLoopSource(port: NotificationPort) -> RunLoopSource;
    fn IOAllowPowerChange(kernel_port: IoConnect, notification_id: isize) -> i32;
}

#[link(name = "CoreFoundation", kind = "framework")]
extern "C" {
    static kCFRunLoopDefaultMode: *const c_void;
    fn CFRunLoopGetCurrent() -> *const c_void;
    fn CFRunLoopAddSource(run_loop: *const c_void, source: RunLoopSource, mode: *const c_void);
    fn CFRunLoopRun();
}

// IOKit's messages (`IOMessage.h`).
const CAN_SYSTEM_SLEEP: u32 = 0xe000_0270;
const SYSTEM_WILL_SLEEP: u32 = 0xe000_0280;
const SYSTEM_HAS_POWERED_ON: u32 = 0xe000_0300;

/// What the callback needs: the root port to acknowledge with, and where the events go.
struct Watch {
    root_port: IoConnect,
    sink: RouteEventSink,
}

extern "C" fn on_power(
    refcon: *mut c_void,
    _service: IoObject,
    message: u32,
    argument: *mut c_void,
) {
    // SAFETY: `refcon` is the `Watch` leaked by `watch_sleep`, alive for the whole process.
    let watch = unsafe { &*(refcon as *const Watch) };
    match message {
        // An idle sleep may be vetoed; we never do.
        CAN_SYSTEM_SLEEP => unsafe {
            IOAllowPowerChange(watch.root_port, argument as isize);
        },
        SYSTEM_WILL_SLEEP => {
            // The capture is torn down before the acknowledgement lets the system sleep.
            (watch.sink)(RouteEvent::SystemWillSleep);
            unsafe {
                IOAllowPowerChange(watch.root_port, argument as isize);
            }
        }
        SYSTEM_HAS_POWERED_ON => (watch.sink)(RouteEvent::SystemDidWake),
        _ => {}
    }
}

/// IOKit's root power domain on a `koe-voice-sleep` thread with its own run loop (NSWorkspace's notifications need
/// the main run loop, which is Tauri's).
pub fn watch_sleep(sink: RouteEventSink) -> std::io::Result<()> {
    let (ready_tx, ready_rx) = std::sync::mpsc::channel::<std::io::Result<()>>();
    std::thread::Builder::new()
        .name("koe-voice-sleep".into())
        .spawn(move || {
            let watch = Box::into_raw(Box::new(Watch { root_port: 0, sink }));
            let mut port: NotificationPort = std::ptr::null_mut();
            let mut notifier: IoObject = 0;
            // SAFETY: valid out-pointers; `watch` stays alive (leaked) as the callback's refcon.
            unsafe {
                let root = IORegisterForSystemPower(
                    watch as *mut c_void,
                    &mut port,
                    on_power,
                    &mut notifier,
                );
                if root == 0 {
                    drop(Box::from_raw(watch));
                    let _ = ready_tx.send(Err(std::io::Error::other(
                        "IORegisterForSystemPower failed",
                    )));
                    return;
                }
                (*watch).root_port = root;
                CFRunLoopAddSource(
                    CFRunLoopGetCurrent(),
                    IONotificationPortGetRunLoopSource(port),
                    kCFRunLoopDefaultMode,
                );
                let _ = ready_tx.send(Ok(()));
                CFRunLoopRun();
            }
        })?;
    ready_rx
        .recv()
        .unwrap_or_else(|_| Err(std::io::Error::other("the sleep watcher ended")))
}

#[repr(C)]
struct PropertyAddress {
    selector: u32,
    scope: u32,
    element: u32,
}

#[link(name = "CoreAudio", kind = "framework")]
extern "C" {
    fn AudioObjectGetPropertyData(
        object: u32,
        address: *const PropertyAddress,
        qualifier_size: u32,
        qualifier: *const c_void,
        data_size: *mut u32,
        data: *mut c_void,
    ) -> i32;
}

#[link(name = "CoreFoundation", kind = "framework")]
extern "C" {
    fn CFStringCreateWithBytes(
        allocator: *const c_void,
        bytes: *const u8,
        length: isize,
        encoding: u32,
        external: u8,
    ) -> *const c_void;
    fn CFRelease(object: *const c_void);
}

const fn fourcc(code: &[u8; 4]) -> u32 {
    u32::from_be_bytes(*code)
}

const SYSTEM_OBJECT: u32 = 1;
const SCOPE_GLOBAL: u32 = fourcc(b"glob");
const UTF8: u32 = 0x0800_0100;

/// The transport of the CoreAudio device with `uid` (`cpal` gives none on macOS): built-in, Bluetooth, USB…
pub fn interface_of(uid: &str) -> Option<cpal::InterfaceType> {
    // SAFETY: CoreAudio's property API with valid addresses and sizes; the CFString is released.
    let transport = unsafe {
        let cf_uid =
            CFStringCreateWithBytes(std::ptr::null(), uid.as_ptr(), uid.len() as isize, UTF8, 0);
        if cf_uid.is_null() {
            return None;
        }
        let mut device: u32 = 0;
        let mut size = std::mem::size_of::<u32>() as u32;
        let status = AudioObjectGetPropertyData(
            SYSTEM_OBJECT,
            &PropertyAddress {
                selector: fourcc(b"uidd"),
                scope: SCOPE_GLOBAL,
                element: 0,
            },
            std::mem::size_of::<*const c_void>() as u32,
            &cf_uid as *const *const c_void as *const c_void,
            &mut size,
            &mut device as *mut u32 as *mut c_void,
        );
        CFRelease(cf_uid);
        if status != 0 || device == 0 {
            return None;
        }
        let mut transport: u32 = 0;
        let mut size = std::mem::size_of::<u32>() as u32;
        let status = AudioObjectGetPropertyData(
            device,
            &PropertyAddress {
                selector: fourcc(b"tran"),
                scope: SCOPE_GLOBAL,
                element: 0,
            },
            0,
            std::ptr::null(),
            &mut size,
            &mut transport as *mut u32 as *mut c_void,
        );
        if status != 0 {
            return None;
        }
        transport
    };
    use cpal::InterfaceType as I;
    Some(match &transport.to_be_bytes() {
        b"bltn" => I::BuiltIn,
        b"blue" | b"blea" => I::Bluetooth,
        b"usb " => I::Usb,
        b"virt" => I::Virtual,
        b"grup" | b"aggr" => I::Aggregate,
        b"thun" => I::Thunderbolt,
        b"1394" => I::FireWire,
        b"hdmi" => I::Hdmi,
        b"dprt" => I::DisplayPort,
        b"pci " => I::Pci,
        _ => I::Unknown,
    })
}
