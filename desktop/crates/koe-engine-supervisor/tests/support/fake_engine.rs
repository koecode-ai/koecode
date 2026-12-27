//! The engine's double of the supervisor's tests: it takes the engine's arguments, notes them and its pid in
//! `<data-dir>/fake-engine.json`, and listens on `--socket` until it is killed: on a Unix socket at the path, or on
//! Windows on the named pipe the path names (`koe_platform::local::pipe_of`), as the engine does.
//!
//! The value of `--listen` changes how it behaves (the tests run in parallel, so not the environment): `fake:fail`
//! ends at once with a message, `fake:deaf` runs without ever listening, and `fake:orphan` starts another double
//! with the same arguments that listens, and ends once that one answers, leaving it without the process that
//! started it.
//!
//! Unlike the engine, it does not outlive the process that started it (the test binary): once that one is gone it
//! ends, so an interrupted test run leaves none behind (each runs detached, in a process group of its own, which the
//! run's signal does not reach).
//!
//! On Windows it also notes whether it has a console window that shows (`console_window`): the launcher starts the
//! engine without one.

use std::fmt::Write as _;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

fn flag(args: &[String], name: &str) -> Option<String> {
    let at = args.iter().position(|arg| arg == name)?;
    args.get(at + 1).cloned()
}

fn main() {
    platform::end_with_parent();
    let args: Vec<String> = std::env::args().skip(1).collect();
    let mode = flag(&args, "--listen").unwrap_or_default();
    if mode == "fake:orphan" {
        orphan(&args);
    }
    println!("fake engine starting");
    if mode == "fake:fail" {
        eprintln!("fake engine: cannot start");
        std::process::exit(3);
    }

    let data_dir = PathBuf::from(flag(&args, "--data-dir").expect("--data-dir"));
    let socket = PathBuf::from(flag(&args, "--socket").expect("--socket"));
    note(&data_dir, &args);
    if mode == "fake:deaf" {
        loop {
            std::thread::park();
        }
    }
    platform::listen(&socket);
}

/// Writes `fake-engine.json`: this process's pid and arguments (and on Windows whether its console window shows).
fn note(data_dir: &Path, args: &[String]) {
    let mut json = format!("{{\"pid\":{},\"args\":[", std::process::id());
    for (index, arg) in args.iter().enumerate() {
        let comma = if index == 0 { "" } else { "," };
        write!(json, "{comma}{arg:?}").unwrap();
    }
    json.push(']');
    #[cfg(windows)]
    write!(json, ",\"console_window\":{}", platform::console_window()).unwrap();
    json.push('}');
    std::fs::write(data_dir.join("fake-engine.json"), json).expect("write fake-engine.json");
}

/// `fake:orphan`: starts a double with these arguments but a real `--listen`, and ends once it answers on the
/// socket: that double knew this process as its parent, and is left without it. Exits 4 if it does not listen in
/// time.
fn orphan(args: &[String]) -> ! {
    let mut double = args.to_vec();
    if let Some(at) = double.iter().position(|arg| arg == "--listen") {
        double[at + 1] = "127.0.0.1:0".to_owned();
    }
    Command::new(std::env::current_exe().expect("this program's path"))
        .args(&double)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .expect("start the double");
    let socket = PathBuf::from(flag(args, "--socket").expect("--socket"));
    let deadline = Instant::now() + Duration::from_secs(10);
    while Instant::now() < deadline {
        if koe_platform::local::answers(&socket) {
            std::process::exit(0);
        }
        std::thread::sleep(Duration::from_millis(10));
    }
    eprintln!("fake engine: the double it started did not listen");
    std::process::exit(4);
}

#[cfg(unix)]
mod platform {
    use std::os::unix::net::UnixListener;
    use std::path::Path;

    /// Ends this process when its parent is gone (it is then the child of another, launchd or init), also when it
    /// was gone before this one got here.
    pub fn end_with_parent() {
        let parent = std::os::unix::process::parent_id();
        if parent == 1 {
            std::process::exit(0);
        }
        std::thread::spawn(move || loop {
            if std::os::unix::process::parent_id() != parent {
                std::process::exit(0);
            }
            std::thread::sleep(std::time::Duration::from_millis(100));
        });
    }

    pub fn listen(socket: &Path) {
        let _ = std::fs::remove_file(socket);
        let listener = UnixListener::bind(socket).expect("bind the socket");
        for stream in listener.incoming() {
            drop(stream);
        }
    }
}

#[cfg(windows)]
#[path = "windows.rs"]
mod windows;

#[cfg(windows)]
mod platform {
    use std::io;
    use std::path::Path;

    use windows_sys::Win32::Foundation::{FILETIME, HANDLE, INVALID_HANDLE_VALUE};
    use windows_sys::Win32::Storage::FileSystem::PIPE_ACCESS_DUPLEX;
    use windows_sys::Win32::System::Console::GetConsoleWindow;
    use windows_sys::Win32::System::Pipes::{
        ConnectNamedPipe, CreateNamedPipeW, PIPE_READMODE_BYTE, PIPE_REJECT_REMOTE_CLIENTS,
        PIPE_TYPE_BYTE, PIPE_UNLIMITED_INSTANCES, PIPE_WAIT,
    };
    use windows_sys::Win32::System::Threading::{
        GetCurrentProcess, GetCurrentProcessId, GetProcessTimes, INFINITE,
        PROCESS_QUERY_LIMITED_INFORMATION, PROCESS_SYNCHRONIZE,
    };
    use windows_sys::Win32::UI::WindowsAndMessaging::IsWindowVisible;

    use super::windows::{open, processes, Handle};

    /// Ends this process when the process that started it ends, also when that one had ended before this one got
    /// here: then it cannot be opened, or its pid is already another's, started after this one.
    pub fn end_with_parent() {
        // SAFETY: no arguments; the pseudo handle needs no closing.
        let (me, this) = unsafe { (GetCurrentProcessId(), GetCurrentProcess()) };
        let parent = processes()
            .into_iter()
            .find(|process| process.th32ProcessID == me)
            .and_then(|me| {
                open(
                    me.th32ParentProcessID,
                    PROCESS_SYNCHRONIZE | PROCESS_QUERY_LIMITED_INFORMATION,
                )
            })
            .filter(|parent| started(parent.0) <= started(this));
        let Some(parent) = parent else {
            std::process::exit(0);
        };
        std::thread::spawn(move || {
            parent.wait(INFINITE);
            std::process::exit(0);
        });
    }

    /// When `process` started, in 100 ns since 1601.
    fn started(process: HANDLE) -> u64 {
        let mut times = [FILETIME::default(); 4];
        let [created, exited, kernel, user] = &mut times;
        // SAFETY: `process` is open with query access; the four times are written on success.
        let read = unsafe { GetProcessTimes(process, created, exited, kernel, user) };
        assert!(
            read != 0,
            "the process's times: {}",
            io::Error::last_os_error()
        );
        u64::from(created.dwHighDateTime) << 32 | u64::from(created.dwLowDateTime)
    }

    /// Whether this process has a console window that shows (`GetConsoleWindow`, `IsWindowVisible`). Started with
    /// `CREATE_NO_WINDOW` it has none; without a desktop (an SSH session) none would show either way.
    pub fn console_window() -> bool {
        // SAFETY: no arguments; a null window is none.
        let window = unsafe { GetConsoleWindow() };
        !window.is_null() && unsafe { IsWindowVisible(window) } != 0
    }

    /// Serves the pipe `socket` names, as the engine does: one instance always waits for a client, so that a
    /// client never finds the pipe missing between two connections.
    pub fn listen(socket: &Path) {
        let name = koe_platform::local::pipe_of(socket).expect("the socket's pipe");
        let name: Vec<u16> = name.encode_utf16().chain([0]).collect();
        let mut waiting = instance(&name);
        loop {
            // A client connects, or had connected and left already (the call then fails): either way the next
            // instance is made before this one is closed.
            // SAFETY: `waiting` is a pipe's open server end, waited on synchronously (no OVERLAPPED).
            unsafe { ConnectNamedPipe(waiting.0, std::ptr::null_mut()) };
            drop(std::mem::replace(&mut waiting, instance(&name)));
        }
    }

    /// A new instance of the pipe `name` (NUL-terminated), for local clients only, with the default security (this
    /// user's).
    fn instance(name: &[u16]) -> Handle {
        // SAFETY: `name` is NUL-terminated; no security attributes.
        let pipe = unsafe {
            CreateNamedPipeW(
                name.as_ptr(),
                PIPE_ACCESS_DUPLEX,
                PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS,
                PIPE_UNLIMITED_INSTANCES,
                4096,
                4096,
                0,
                std::ptr::null(),
            )
        };
        assert!(
            pipe != INVALID_HANDLE_VALUE,
            "create the pipe: {}",
            io::Error::last_os_error()
        );
        Handle(pipe)
    }
}
