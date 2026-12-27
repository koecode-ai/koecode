//! Windows: a call to the toasts never makes the thread that calls pump its messages.
//!
//! The app's main thread is a single-threaded apartment (STA) with windows, and the toasts' WinRT classes
//! (`ToastNotificationManager`, `ToastNotification`) live only in the multithreaded apartment (MTA). Called from an
//! STA, COM marshals the call and waits in its modal loop, which dispatches the thread's window messages: in the
//! app, tao's, so the event loop runs again inside the Tauri command that called, and blocks on the lock that
//! command holds. Without a message filter of the app's own, the modal loop leaves keyboard and mouse aside but
//! dispatches `WM_PAINT`, and tao runs the app's event handler from the `WM_PAINT` of its thread's event window, which
//! it marks for one (`RedrawWindow` with `RDW_INTERNALPAINT`) on every message of every window. The test is that
//! thread without the app: an STA with a window that another thread keeps marking the same way while each call runs,
//! and sending messages to (`SendNotifyMessageW`), which any wait that pumps delivers: a session without a desktop
//! (the CI's) paints no window, but delivers those. A call that dispatched either would have run the app's event
//! loop inside the call. Each test binary is a process of its own, so the activation factories are not cached yet, as in
//! an app that has just started.
#![cfg(windows)]

use std::sync::atomic::{AtomicBool, AtomicU32, Ordering};

use koe_platform::notifications::{
    notification_permission, NotificationBackend, NotificationSound, SystemNotification,
    SystemNotifications,
};
use windows_sys::Win32::Foundation::{HWND, LPARAM, LRESULT, WPARAM};
use windows_sys::Win32::Graphics::Gdi::{RedrawWindow, ValidateRect, RDW_INTERNALPAINT};
use windows_sys::Win32::System::Com::{CoInitializeEx, COINIT_APARTMENTTHREADED};
use windows_sys::Win32::System::LibraryLoader::GetModuleHandleW;
use windows_sys::Win32::UI::WindowsAndMessaging::{
    CreateWindowExW, DefWindowProcW, DispatchMessageW, PeekMessageW, RegisterClassW,
    SendNotifyMessageW, SetWindowLongPtrW, GWL_STYLE, MSG, PM_REMOVE, WM_APP, WM_PAINT, WNDCLASSW,
    WS_EX_LAYERED, WS_EX_NOACTIVATE, WS_EX_TOOLWINDOW, WS_EX_TRANSPARENT, WS_OVERLAPPED, WS_POPUP,
    WS_VISIBLE,
};

/// The message sent to the window.
const PROBE: u32 = WM_APP + 1;
/// How many times the window got its `WM_PAINT` or [`PROBE`].
static DISPATCHED: AtomicU32 = AtomicU32::new(0);

unsafe extern "system" fn window(
    hwnd: HWND,
    message: u32,
    wparam: WPARAM,
    lparam: LPARAM,
) -> LRESULT {
    if message == WM_PAINT || message == PROBE {
        DISPATCHED.fetch_add(1, Ordering::SeqCst);
        if message == WM_PAINT {
            // SAFETY: this window, painted: no more `WM_PAINT` until it is marked again.
            unsafe { ValidateRect(hwnd, std::ptr::null()) };
        }
        return 0;
    }
    // SAFETY: the arguments are the system's, for this window.
    unsafe { DefWindowProcW(hwnd, message, wparam, lparam) }
}

/// A window of this thread made as tao makes its thread's event window: visible, so that it gets `WM_PAINT`, but
/// layered, so that nothing shows.
fn probe_window() -> HWND {
    let class: Vec<u16> = "KoeToastsApartmentProbe\0".encode_utf16().collect();
    // SAFETY: `class` is NUL-terminated and outlives both calls; the procedure is `window`.
    unsafe {
        let instance = GetModuleHandleW(std::ptr::null());
        let wc = WNDCLASSW {
            lpfnWndProc: Some(window),
            hInstance: instance,
            lpszClassName: class.as_ptr(),
            ..std::mem::zeroed()
        };
        assert_ne!(RegisterClassW(&wc), 0, "RegisterClassW");
        let hwnd = CreateWindowExW(
            WS_EX_NOACTIVATE | WS_EX_TRANSPARENT | WS_EX_LAYERED | WS_EX_TOOLWINDOW,
            class.as_ptr(),
            std::ptr::null(),
            WS_OVERLAPPED,
            0,
            0,
            0,
            0,
            std::ptr::null_mut(),
            std::ptr::null_mut(),
            instance,
            std::ptr::null(),
        );
        assert!(!hwnd.is_null(), "CreateWindowExW");
        SetWindowLongPtrW(hwnd, GWL_STYLE, (WS_VISIBLE | WS_POPUP) as isize);
        hwnd
    }
}

/// Runs `call` while another thread keeps marking `hwnd` for a `WM_PAINT` and sending it [`PROBE`], and says whether
/// the call dispatched any. Then they are dispatched here, which shows that they were there to be.
fn pumps(hwnd: HWND, call: impl FnOnce()) -> bool {
    DISPATCHED.store(0, Ordering::SeqCst);
    let done = AtomicBool::new(false);
    let target = hwnd as usize;
    let during = std::thread::scope(|scope| {
        let poster = scope.spawn(|| {
            let mut posted = 0;
            while !done.load(Ordering::SeqCst) || posted == 0 {
                // SAFETY: the window lives until the scope ends; RedrawWindow may mark another thread's window.
                let marked = unsafe {
                    RedrawWindow(
                        target as HWND,
                        std::ptr::null(),
                        std::ptr::null_mut(),
                        RDW_INTERNALPAINT,
                    )
                };
                assert_ne!(marked, 0, "RedrawWindow");
                // SAFETY: as above; SendNotifyMessageW to another thread's window returns at once.
                let sent = unsafe { SendNotifyMessageW(target as HWND, PROBE, 0, 0) };
                assert_ne!(sent, 0, "SendNotifyMessageW");
                posted += 1;
                std::thread::sleep(std::time::Duration::from_millis(1));
            }
        });
        call();
        let during = DISPATCHED.load(Ordering::SeqCst);
        done.store(true, Ordering::SeqCst);
        poster.join().unwrap();
        during
    });
    // SAFETY: `msg` is written by the system before it is read.
    unsafe {
        let mut msg: MSG = std::mem::zeroed();
        while PeekMessageW(&mut msg, hwnd, 0, 0, PM_REMOVE) != 0 {
            DispatchMessageW(&msg);
        }
    }
    assert!(
        DISPATCHED.load(Ordering::SeqCst) > 0,
        "nothing was there to be dispatched"
    );
    during > 0
}

#[test]
fn the_toasts_never_pump_the_messages_of_a_single_threaded_apartment() {
    std::thread::spawn(|| {
        // SAFETY: a new thread, joined to an STA as the app's main thread is.
        let joined = unsafe { CoInitializeEx(std::ptr::null(), COINIT_APARTMENTTHREADED as u32) };
        assert!(joined >= 0, "CoInitializeEx: {joined:#x}");
        let hwnd = probe_window();
        let toasts = SystemNotifications::default();
        let notification = SystemNotification {
            id: "koe-platform-apartment-test".into(),
            title: "KoeCode".into(),
            body: "Prueba del apartamento de los avisos".into(),
            sound: NotificationSound::None,
            actions: Vec::new(),
        };
        // Whatever the answers (a session without a desktop refuses the toast), no call may pump.
        assert!(
            !pumps(hwnd, || {
                notification_permission();
            }),
            "the permission pumped the caller's messages"
        );
        assert!(
            !pumps(hwnd, || drop(toasts.show(&notification, Box::new(|_| {})))),
            "showing a toast pumped the caller's messages"
        );
        assert!(
            !pumps(hwnd, || toasts.withdraw(&notification.id)),
            "withdrawing a toast pumped the caller's messages"
        );
        assert!(
            !pumps(hwnd, || toasts.withdraw_all()),
            "withdrawing every toast pumped the caller's messages"
        );
    })
    .join()
    .unwrap();
}
