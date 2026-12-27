//! Keeping the computer awake while the app runs («Evitar el reposo», Settings › General › System; the Mac's
//! `PowerManagementService`).
//!
//! - [`SleepPrevention`]: the Mac's three modes. `never` holds nothing; `idle_only` keeps the system from sleeping
//!   when idle (a closed lid still sleeps); `always` keeps it from sleeping at all, also with the lid closed.
//! - [`SleepKeeper`]: the mode in force and what holds it. Changing the mode lets go of the old hold first; `never`
//!   lets go of everything. The hold belongs to the process: when the app quits (also from the tray) the system takes
//!   it back by itself (the inhibitor's descriptor closes, `caffeinate -w` sees the app gone).
//! - The system's mechanism ([`SystemSleep`]): on Linux, a logind inhibitor (`Inhibit` on the system bus, mode
//!   `block`): `idle` for `idle_only`; `idle:sleep:handle-lid-switch` for `always`, offered only when logind grants
//!   it. On macOS (development only), `caffeinate`. On Windows, a power request object
//!   (`PowerCreateRequest` with `PowerRequestSystemRequired`) for `idle_only`, released when its handle closes, from
//!   any thread. Windows lets no app keep it awake with the lid closed or after the user asks it to sleep, so it
//!   does not offer `always`.

use std::sync::Mutex;

use serde::{Deserialize, Serialize};

/// The Mac's modes (`never`, `idleOnly`, `always`).
#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum SleepPrevention {
    Never,
    IdleOnly,
    Always,
}

/// Something the system holds while it lives: the system takes the hold back when it is dropped.
pub type SleepHold = Box<dyn Send>;

/// How the system is kept awake ([`SystemSleep`]; a fake in the tests).
pub trait SleepBackend: Send + Sync {
    /// The modes this system can hold, `never` first.
    fn supported(&self) -> Vec<SleepPrevention>;
    /// Holds `mode` (never `never`) until what it returns is dropped.
    fn hold(&self, mode: SleepPrevention) -> Result<SleepHold, String>;
}

/// The mode in force and its hold.
pub struct SleepKeeper {
    backend: Box<dyn SleepBackend>,
    held: Mutex<Option<(SleepPrevention, SleepHold)>>,
}

impl SleepKeeper {
    pub fn new(backend: Box<dyn SleepBackend>) -> Self {
        Self {
            backend,
            held: Mutex::new(None),
        }
    }

    /// The modes Settings offers.
    pub fn supported(&self) -> Vec<SleepPrevention> {
        self.backend.supported()
    }

    /// The mode in force.
    pub fn current(&self) -> SleepPrevention {
        self.lock()
            .as_ref()
            .map_or(SleepPrevention::Never, |(mode, _)| *mode)
    }

    /// Puts `mode` in force: the old hold goes first, and `never` holds nothing. A mode the system refuses leaves
    /// nothing held (the error says why).
    pub fn set(&self, mode: SleepPrevention) -> Result<(), String> {
        let mut held = self.lock();
        if held.as_ref().map(|(current, _)| *current) == Some(mode) {
            return Ok(());
        }
        *held = None;
        if mode == SleepPrevention::Never {
            return Ok(());
        }
        let hold = self.backend.hold(mode)?;
        *held = Some((mode, hold));
        Ok(())
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, Option<(SleepPrevention, SleepHold)>> {
        self.held
            .lock()
            .unwrap_or_else(|poisoned| poisoned.into_inner())
    }
}

/// This system's mechanism.
#[derive(Debug, Default)]
pub struct SystemSleep;

impl SleepBackend for SystemSleep {
    fn supported(&self) -> Vec<SleepPrevention> {
        system_supported()
    }

    fn hold(&self, mode: SleepPrevention) -> Result<SleepHold, String> {
        system_hold(mode)
    }
}

#[cfg(all(unix, not(target_os = "macos")))]
mod logind {
    use std::time::Duration;

    use super::{SleepHold, SleepPrevention};

    const WHO: &str = "KoeCode";
    const WHY: &str = "Prevent sleep (KoeCode settings)";

    /// What logind is asked to inhibit for `mode`.
    pub fn what(mode: SleepPrevention) -> &'static str {
        match mode {
            SleepPrevention::Never => "",
            SleepPrevention::IdleOnly => "idle",
            SleepPrevention::Always => "idle:sleep:handle-lid-switch",
        }
    }

    /// A logind inhibitor of `what`, held while its descriptor is open.
    pub fn inhibit(what: &str) -> Result<dbus::arg::OwnedFd, String> {
        let connection = dbus::blocking::Connection::new_system().map_err(|e| e.to_string())?;
        let manager = connection.with_proxy(
            "org.freedesktop.login1",
            "/org/freedesktop/login1",
            Duration::from_secs(5),
        );
        let (fd,): (dbus::arg::OwnedFd,) = manager
            .method_call(
                "org.freedesktop.login1.Manager",
                "Inhibit",
                (what, WHO, WHY, "block"),
            )
            .map_err(|e| e.to_string())?;
        Ok(fd)
    }

    pub fn supported() -> Vec<SleepPrevention> {
        // Each mode only when logind grants its inhibitor now (asked and let go at once).
        let mut modes = vec![SleepPrevention::Never];
        for mode in [SleepPrevention::IdleOnly, SleepPrevention::Always] {
            if inhibit(what(mode)).is_ok() {
                modes.push(mode);
            }
        }
        modes
    }

    pub fn hold(mode: SleepPrevention) -> Result<SleepHold, String> {
        Ok(Box::new(inhibit(what(mode))?))
    }
}

#[cfg(target_os = "macos")]
mod caffeinate {
    use std::process::{Child, Command};

    use super::{SleepHold, SleepPrevention};

    /// `caffeinate` until dropped; with `-w` it also ends when the app does.
    struct Caffeinate(Child);

    impl Drop for Caffeinate {
        fn drop(&mut self) {
            let _ = self.0.kill();
            let _ = self.0.wait();
        }
    }

    pub fn hold(mode: SleepPrevention) -> Result<SleepHold, String> {
        let flags: &[&str] = match mode {
            SleepPrevention::Never => &[],
            SleepPrevention::IdleOnly => &["-i"],
            SleepPrevention::Always => &["-i", "-s"],
        };
        let child = Command::new("/usr/bin/caffeinate")
            .args(flags)
            .arg("-w")
            .arg(std::process::id().to_string())
            .spawn()
            .map_err(|e| e.to_string())?;
        Ok(Box::new(Caffeinate(child)))
    }
}

#[cfg(all(unix, not(target_os = "macos")))]
fn system_supported() -> Vec<SleepPrevention> {
    logind::supported()
}

#[cfg(all(unix, not(target_os = "macos")))]
fn system_hold(mode: SleepPrevention) -> Result<SleepHold, String> {
    logind::hold(mode)
}

#[cfg(target_os = "macos")]
fn system_supported() -> Vec<SleepPrevention> {
    vec![
        SleepPrevention::Never,
        SleepPrevention::IdleOnly,
        SleepPrevention::Always,
    ]
}

#[cfg(target_os = "macos")]
fn system_hold(mode: SleepPrevention) -> Result<SleepHold, String> {
    caffeinate::hold(mode)
}

#[cfg(windows)]
mod power_request {
    use windows_sys::Win32::Foundation::{CloseHandle, HANDLE, INVALID_HANDLE_VALUE};
    use windows_sys::Win32::System::Power::{
        PowerClearRequest, PowerCreateRequest, PowerRequestSystemRequired, PowerSetRequest,
    };
    use windows_sys::Win32::System::SystemServices::POWER_REQUEST_CONTEXT_VERSION;
    use windows_sys::Win32::System::Threading::{
        POWER_REQUEST_CONTEXT_SIMPLE_STRING, REASON_CONTEXT, REASON_CONTEXT_0,
    };

    use super::{SleepHold, SleepPrevention};

    /// Why, as Windows shows it (`powercfg /requests`).
    const WHY: &str = "Prevent sleep (KoeCode settings)";

    /// A power request in force until dropped.
    struct Request(HANDLE);

    // SAFETY: a power request's handle may be used and closed from any thread.
    unsafe impl Send for Request {}

    impl Drop for Request {
        fn drop(&mut self) {
            // SAFETY: the handle is open, owned here, and its request was set.
            unsafe {
                PowerClearRequest(self.0, PowerRequestSystemRequired);
                CloseHandle(self.0);
            }
        }
    }

    pub fn hold(mode: SleepPrevention) -> Result<SleepHold, String> {
        if mode != SleepPrevention::IdleOnly {
            return Err("Windows keeps the computer awake only while idle".to_owned());
        }
        let mut why: Vec<u16> = WHY.encode_utf16().chain([0]).collect();
        let context = REASON_CONTEXT {
            Version: POWER_REQUEST_CONTEXT_VERSION,
            Flags: POWER_REQUEST_CONTEXT_SIMPLE_STRING,
            Reason: REASON_CONTEXT_0 {
                SimpleReasonString: why.as_mut_ptr(),
            },
        };
        // SAFETY: `context` and the string it points to live through the call, which copies them.
        let handle = unsafe { PowerCreateRequest(&context) };
        if handle.is_null() || handle == INVALID_HANDLE_VALUE {
            return Err(std::io::Error::last_os_error().to_string());
        }
        // SAFETY: `handle` is the request just created.
        if unsafe { PowerSetRequest(handle, PowerRequestSystemRequired) } == 0 {
            let error = std::io::Error::last_os_error().to_string();
            // SAFETY: the handle is open and owned here.
            unsafe { CloseHandle(handle) };
            return Err(error);
        }
        Ok(Box::new(Request(handle)))
    }
}

#[cfg(windows)]
fn system_supported() -> Vec<SleepPrevention> {
    vec![SleepPrevention::Never, SleepPrevention::IdleOnly]
}

#[cfg(windows)]
fn system_hold(mode: SleepPrevention) -> Result<SleepHold, String> {
    power_request::hold(mode)
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::sync::Arc;

    use super::*;

    /// Counts the holds alive.
    struct FakeSleep {
        alive: Arc<AtomicUsize>,
        refuse: bool,
    }

    struct FakeHold(Arc<AtomicUsize>);

    impl Drop for FakeHold {
        fn drop(&mut self) {
            self.0.fetch_sub(1, Ordering::SeqCst);
        }
    }

    impl SleepBackend for FakeSleep {
        fn supported(&self) -> Vec<SleepPrevention> {
            vec![SleepPrevention::Never, SleepPrevention::IdleOnly]
        }

        fn hold(&self, _mode: SleepPrevention) -> Result<SleepHold, String> {
            if self.refuse {
                return Err("refused".to_owned());
            }
            self.alive.fetch_add(1, Ordering::SeqCst);
            Ok(Box::new(FakeHold(self.alive.clone())))
        }
    }

    fn keeper(refuse: bool) -> (SleepKeeper, Arc<AtomicUsize>) {
        let alive = Arc::new(AtomicUsize::new(0));
        let backend = FakeSleep {
            alive: alive.clone(),
            refuse,
        };
        (SleepKeeper::new(Box::new(backend)), alive)
    }

    #[test]
    fn never_holds_nothing() {
        let (keeper, alive) = keeper(false);
        keeper.set(SleepPrevention::Never).unwrap();
        assert_eq!(keeper.current(), SleepPrevention::Never);
        assert_eq!(alive.load(Ordering::SeqCst), 0);
    }

    #[test]
    fn a_mode_holds_one_and_back_to_never_lets_it_go() {
        let (keeper, alive) = keeper(false);
        keeper.set(SleepPrevention::IdleOnly).unwrap();
        keeper.set(SleepPrevention::IdleOnly).unwrap();
        assert_eq!(keeper.current(), SleepPrevention::IdleOnly);
        assert_eq!(alive.load(Ordering::SeqCst), 1);
        keeper.set(SleepPrevention::Always).unwrap();
        assert_eq!(alive.load(Ordering::SeqCst), 1);
        keeper.set(SleepPrevention::Never).unwrap();
        assert_eq!(alive.load(Ordering::SeqCst), 0);
    }

    #[test]
    fn dropping_the_keeper_lets_the_hold_go() {
        let (keeper, alive) = keeper(false);
        keeper.set(SleepPrevention::Always).unwrap();
        drop(keeper);
        assert_eq!(alive.load(Ordering::SeqCst), 0);
    }

    #[test]
    fn a_refused_mode_leaves_nothing_held() {
        let (keeper, alive) = keeper(true);
        assert!(keeper.set(SleepPrevention::IdleOnly).is_err());
        assert_eq!(keeper.current(), SleepPrevention::Never);
        assert_eq!(alive.load(Ordering::SeqCst), 0);
        assert_eq!(
            keeper.supported(),
            vec![SleepPrevention::Never, SleepPrevention::IdleOnly]
        );
    }

    #[test]
    fn modes_cross_the_ipc_in_snake_case() {
        let json = serde_json::to_string(&SleepPrevention::IdleOnly).unwrap();
        assert_eq!(json, "\"idle_only\"");
    }

    #[cfg(windows)]
    #[test]
    fn windows_holds_idle_only_with_a_power_request() {
        assert_eq!(
            SystemSleep.supported(),
            vec![SleepPrevention::Never, SleepPrevention::IdleOnly]
        );
        let keeper = SleepKeeper::new(Box::new(SystemSleep));
        keeper.set(SleepPrevention::IdleOnly).unwrap();
        assert_eq!(keeper.current(), SleepPrevention::IdleOnly);
        keeper.set(SleepPrevention::Never).unwrap();
        assert!(SystemSleep.hold(SleepPrevention::Always).is_err());
    }
}
