//! The supervisor against an engine's double (`koe-fake-engine`) in a temporary `--data-dir`:
//! it starts the sidecar with the engine's arguments as a separate process, adopts the one already there without
//! changing its pid, leaves it alive when the app lets go, and says why when there is no engine.
//!
//! The same tests on every system: the double listens where the engine does (a Unix socket, or on Windows the named
//! pipe the socket's path names), and the supervisor reaches it as it reaches the engine.

use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use koe_engine_supervisor::{
    ChildProcessLauncher, EngineConfig, EngineLauncher, EngineState, LaunchError, LaunchedEngine,
    Status, Supervisor, SupervisorOptions,
};
use koe_platform::local::answers;
use serde_json::{json, Value};

use process::{alive, running};

const FAKE_ENGINE: &str = env!("CARGO_BIN_EXE_koe-fake-engine");

/// A temporary engine home. The socket is in a short directory of its own ([`sockets_dir`]). Every engine started
/// in it is killed at the end: found by its `--data-dir`, which each one carries in its command line from the moment
/// it is spawned, not by the pid it notes (a replacing engine is reported started while the old one still answers,
/// before it wrote its record).
struct Home {
    dir: tempfile::TempDir,
    sockets: tempfile::TempDir,
}

/// Where the homes' sockets go. On Unix a short folder: a socket's path must fit in `sun_path`, and the temporary
/// folder of macOS is too long for one. On Windows the path only names a pipe: the temporary folder.
fn sockets_dir() -> PathBuf {
    if cfg!(unix) {
        PathBuf::from("/tmp")
    } else {
        std::env::temp_dir()
    }
}

impl Home {
    fn new() -> Home {
        Home {
            dir: tempfile::tempdir().unwrap(),
            sockets: tempfile::Builder::new()
                .prefix("koe")
                .tempdir_in(sockets_dir())
                .unwrap(),
        }
    }

    fn data_dir(&self) -> PathBuf {
        self.dir.path().join("data")
    }

    fn socket(&self) -> PathBuf {
        self.sockets.path().join("e.sock")
    }

    fn config(&self) -> EngineConfig {
        std::fs::create_dir_all(self.data_dir()).unwrap();
        EngineConfig {
            data_dir: Some(self.data_dir()),
            state_dir: self.data_dir(),
            socket: self.socket(),
            listen: None,
            binary: PathBuf::from(FAKE_ENGINE),
            may_start: true,
        }
    }

    fn supervisor(&self, config: EngineConfig) -> Supervisor {
        Supervisor::with_options(
            Ok(config),
            Arc::new(ChildProcessLauncher),
            SupervisorOptions {
                start_timeout: Duration::from_secs(20),
                poll_interval: Duration::from_millis(10),
            },
        )
    }

    /// What the fake engine noted when it started: its pid and its arguments.
    fn started(&self) -> Value {
        let text = std::fs::read_to_string(self.data_dir().join("fake-engine.json")).unwrap();
        serde_json::from_str(&text).unwrap()
    }

    fn sidecar_log_path(&self) -> PathBuf {
        self.data_dir().join("logs").join("sidecar.log")
    }

    fn sidecar_log(&self) -> String {
        std::fs::read_to_string(self.sidecar_log_path()).unwrap_or_default()
    }
}

impl Drop for Home {
    fn drop(&mut self) {
        process::kill_engines_of(&self.data_dir());
    }
}

/// The processes the tests look at, by their pid.
#[cfg(unix)]
mod process {
    use std::path::Path;
    use std::process::Command;

    /// Whether `pid` is there, also when it ended and nobody collected it yet (a zombie).
    pub fn alive(pid: u32) -> bool {
        Command::new("kill")
            .arg("-0")
            .arg(pid.to_string())
            .output()
            .unwrap()
            .status
            .success()
    }

    /// Whether `pid` still runs: a zombie (ended, not yet collected) does not.
    pub fn running(pid: u32) -> bool {
        let out = Command::new("ps")
            .args(["-o", "stat=", "-p", &pid.to_string()])
            .output()
            .unwrap();
        let stat = String::from_utf8(out.stdout).unwrap();
        !stat.trim().is_empty() && !stat.trim().starts_with('Z')
    }

    pub fn kill(pid: u32) {
        Command::new("kill")
            .args(["-9", &pid.to_string()])
            .status()
            .unwrap();
    }

    /// Kills every process whose command line carries `data_dir`: the engines of a home.
    pub fn kill_engines_of(data_dir: &Path) {
        let _ = Command::new("pkill")
            .args(["-9", "-f", "--"])
            .arg(data_dir)
            .output();
    }

    /// The process group of `pid`.
    pub fn group(pid: u32) -> u32 {
        let out = Command::new("ps")
            .args(["-o", "pgid=", "-p", &pid.to_string()])
            .output()
            .unwrap();
        String::from_utf8(out.stdout)
            .unwrap()
            .trim()
            .parse()
            .unwrap()
    }
}

#[cfg(windows)]
#[path = "support/windows.rs"]
mod windows;

/// The processes the tests look at, by their pid, through their handles.
#[cfg(windows)]
mod process {
    use std::path::Path;

    use windows_sys::Wdk::System::Threading::{
        NtQueryInformationProcess, ProcessCommandLineInformation,
    };
    use windows_sys::Win32::Foundation::{STILL_ACTIVE, UNICODE_STRING};
    use windows_sys::Win32::System::Threading::{
        GetExitCodeProcess, TerminateProcess, PROCESS_QUERY_LIMITED_INFORMATION,
        PROCESS_SYNCHRONIZE, PROCESS_TERMINATE,
    };

    use super::windows::{open, processes, Handle};
    use super::FAKE_ENGINE;

    /// Whether `pid` is there. Windows keeps nothing of a process that ended but what its handles show, so it is
    /// whether it still runs ([`running`]).
    pub fn alive(pid: u32) -> bool {
        running(pid)
    }

    /// Whether `pid` still runs: its exit code is not set yet.
    pub fn running(pid: u32) -> bool {
        let Some(process) = open(pid, PROCESS_QUERY_LIMITED_INFORMATION) else {
            return false;
        };
        let mut code = 0;
        // SAFETY: `process` is open with query access; `code` is written on success.
        let read = unsafe { GetExitCodeProcess(process.0, &mut code) };
        read != 0 && code == STILL_ACTIVE as u32
    }

    pub fn kill(pid: u32) {
        if let Some(process) = open(pid, PROCESS_TERMINATE | PROCESS_SYNCHRONIZE) {
            end(&process);
        }
    }

    /// Ends `process` and waits until it has ended: until then the files it holds (its log, in the home) cannot be
    /// removed.
    fn end(process: &Handle) {
        // SAFETY: `process` is open with terminate access.
        unsafe { TerminateProcess(process.0, 1) };
        process.wait(5_000);
    }

    /// Kills every double whose command line carries `data_dir`: the engines of a home.
    pub fn kill_engines_of(data_dir: &Path) {
        let double = Path::new(FAKE_ENGINE)
            .file_name()
            .unwrap()
            .to_string_lossy();
        let data_dir = data_dir.display().to_string();
        for entry in processes() {
            let exe = &entry.szExeFile;
            let exe = String::from_utf16_lossy(
                &exe[..exe.iter().position(|&c| c == 0).unwrap_or(exe.len())],
            );
            if !exe.eq_ignore_ascii_case(&double) {
                continue;
            }
            let Some(process) = open(
                entry.th32ProcessID,
                PROCESS_QUERY_LIMITED_INFORMATION | PROCESS_TERMINATE | PROCESS_SYNCHRONIZE,
            ) else {
                continue;
            };
            if command_line(&process).is_some_and(|line| line.contains(&data_dir)) {
                end(&process);
            }
        }
    }

    /// The command line `process` was started with, as the system keeps it from its start
    /// (`ProcessCommandLineInformation`).
    fn command_line(process: &Handle) -> Option<String> {
        let mut size = 0u32;
        // SAFETY: asks the size only: no buffer.
        unsafe {
            NtQueryInformationProcess(
                process.0,
                ProcessCommandLineInformation,
                std::ptr::null_mut(),
                0,
                &mut size,
            )
        };
        if size == 0 {
            return None;
        }
        // u64s, so the UNICODE_STRING the buffer starts with is aligned.
        let mut buffer = vec![0u64; (size as usize).div_ceil(8)];
        // SAFETY: the buffer holds `size` bytes.
        let status = unsafe {
            NtQueryInformationProcess(
                process.0,
                ProcessCommandLineInformation,
                buffer.as_mut_ptr().cast(),
                size,
                &mut size,
            )
        };
        if status < 0 {
            return None;
        }
        // SAFETY: on success the buffer starts with a UNICODE_STRING whose text (`Length` bytes) is inside it.
        let line = unsafe { &*buffer.as_ptr().cast::<UNICODE_STRING>() };
        let text = unsafe { std::slice::from_raw_parts(line.Buffer, usize::from(line.Length) / 2) };
        Some(String::from_utf16_lossy(text))
    }
}

fn pid_of(status: &Status) -> u32 {
    match status.state {
        EngineState::Started { pid: Some(pid) } => pid,
        ref other => panic!("not started: {other:?}"),
    }
}

/// Every status the supervisor tells.
fn record(supervisor: &Supervisor) -> Arc<Mutex<Vec<Value>>> {
    let seen = Arc::new(Mutex::new(Vec::new()));
    let sink = Arc::clone(&seen);
    supervisor.on_change(move |status| {
        sink.lock()
            .unwrap()
            .push(serde_json::to_value(status).unwrap())
    });
    seen
}

fn error_kind(status: &Status) -> &'static str {
    match &status.state {
        EngineState::Error { reason } => reason.kind,
        other => panic!("not an error: {other:?}"),
    }
}

fn error_message(status: &Status) -> String {
    match &status.state {
        EngineState::Error { reason } => reason.message.clone(),
        other => panic!("not an error: {other:?}"),
    }
}

// Nothing on the socket → the sidecar, with the engine's arguments, as a separate process.
#[test]
fn starts_the_sidecar_when_nothing_answers_on_the_socket() {
    let home = Home::new();
    let supervisor = home.supervisor(home.config());
    let seen = record(&supervisor);
    let socket = home.socket().display().to_string();
    assert_eq!(
        serde_json::to_value(supervisor.status()).unwrap(),
        json!({ "state": "starting", "socket": socket })
    );

    let status = supervisor.ensure();
    let started = home.started();
    let pid = pid_of(&status);
    assert_eq!(started["pid"], json!(pid));
    assert_eq!(
        started["args"],
        json!([
            "serve",
            "--embedded",
            "--data-dir",
            home.data_dir().display().to_string(),
            "--socket",
            socket,
        ])
    );
    assert!(answers(&home.socket()));
    assert_eq!(supervisor.status(), status);
    // The only change told: `starting` was already the state.
    assert_eq!(
        *seen.lock().unwrap(),
        vec![json!({ "state": "started", "pid": pid, "socket": socket })]
    );

    // A process of its own group, not the app's: it does not get what the app's group gets.
    #[cfg(unix)]
    {
        assert_eq!(process::group(pid), pid);
        assert_ne!(process::group(pid), process::group(std::process::id()));
    }
    // No console window shows for it. Only meaningful with a desktop: without one (an SSH session) none would.
    #[cfg(windows)]
    assert_eq!(started["console_window"], json!(false));
    // Its output goes to the log in the data directory.
    assert!(home.sidecar_log().contains("fake engine starting"));
}

// An engine already on the socket → adopted, nothing started, the same pid.
#[test]
fn adopts_the_engine_already_on_the_socket_without_changing_its_pid() {
    let home = Home::new();
    let first = home.supervisor(home.config());
    let pid = pid_of(&first.ensure());
    home.started();
    std::fs::remove_file(home.data_dir().join("fake-engine.json")).unwrap();

    // Another opening of the app. A binary that is not there shows nothing is started.
    let mut config = home.config();
    config.binary = home.dir.path().join("missing");
    let second = home.supervisor(config);
    let seen = record(&second);
    let status = second.ensure();
    assert_eq!(status.state, EngineState::Adopted);
    assert_eq!(
        *seen.lock().unwrap(),
        vec![json!({ "state": "adopted", "socket": home.socket().display().to_string() })]
    );
    assert!(alive(pid));
    assert!(!home.data_dir().join("fake-engine.json").exists());

    // Asked again, both keep what they had and tell nothing.
    assert_eq!(second.ensure().state, EngineState::Adopted);
    assert_eq!(pid_of(&first.ensure()), pid);
    assert_eq!(seen.lock().unwrap().len(), 1);
}

// The app quits leaving the sessions → the engine lives on, and the next opening adopts it.
#[test]
fn the_engine_stays_alive_after_the_supervisor_lets_go_and_is_adopted_next_time() {
    let home = Home::new();
    let supervisor = home.supervisor(home.config());
    let pid = pid_of(&supervisor.ensure());
    home.started();
    drop(supervisor);

    std::thread::sleep(Duration::from_millis(200));
    assert!(alive(pid));
    assert!(answers(&home.socket()));

    let again = home.supervisor(home.config());
    assert_eq!(again.ensure().state, EngineState::Adopted);
    assert!(alive(pid));
}

// An engine that stopped (somebody's `engine.shutdown`) is started again when asked.
#[test]
fn starts_another_engine_when_the_one_it_had_no_longer_answers() {
    let home = Home::new();
    let supervisor = home.supervisor(home.config());
    let first = pid_of(&supervisor.ensure());
    home.started();
    process::kill(first);
    let gone = Instant::now() + Duration::from_secs(10);
    while alive(first) && Instant::now() < gone {
        std::thread::sleep(Duration::from_millis(10));
    }
    // Collected by the supervisor: not a zombie that still looks alive (Unix; Windows keeps none).
    assert!(!alive(first));

    let second = pid_of(&supervisor.ensure());
    home.started();
    assert_ne!(second, first);
    assert!(answers(&home.socket()));
}

// No sidecar → an error with its reason, and nothing else breaks.
#[test]
fn a_missing_binary_is_an_error_with_its_reason() {
    let home = Home::new();
    let mut config = home.config();
    config.binary = home.dir.path().join("missing").join("koecode");
    let supervisor = home.supervisor(config.clone());
    let seen = record(&supervisor);

    let status = supervisor.ensure();
    assert_eq!(error_kind(&status), "binary_missing");
    assert!(error_message(&status).contains(&config.binary.display().to_string()));
    assert_eq!(
        serde_json::to_value(&status).unwrap(),
        json!({
            "state": "error",
            "reason": { "kind": "binary_missing", "message": error_message(&status) },
            "socket": home.socket().display().to_string(),
        })
    );
    assert_eq!(seen.lock().unwrap().len(), 1);
    assert!(!answers(&home.socket()));

    // Once the binary is there, asking again starts it.
    config.binary = PathBuf::from(FAKE_ENGINE);
    let fixed = home.supervisor(config);
    pid_of(&fixed.ensure());
    home.started();
}

// The sidecar does not start → an error that points at its log.
#[test]
fn an_engine_that_ends_before_listening_is_an_error_that_points_at_its_log() {
    let home = Home::new();
    let mut config = home.config();
    config.listen = Some("fake:fail".to_owned());
    let supervisor = home.supervisor(config);
    let status = supervisor.ensure();
    assert_eq!(error_kind(&status), "exited");
    // How the double's exit is told on this system (`exit status: 3`, `exit code: 3`): the same double's, run here.
    let failed = Command::new(FAKE_ENGINE)
        .args(["--listen", "fake:fail"])
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()
        .unwrap();
    assert_eq!(failed.code(), Some(3));
    assert!(
        error_message(&status).contains(&format!(
            "{failed}; see {}",
            home.sidecar_log_path().display()
        )),
        "{}",
        error_message(&status)
    );
    assert!(home.sidecar_log().contains("fake engine: cannot start"));
}

#[test]
fn quit_waits_for_the_engine_lock_even_when_the_socket_is_gone() {
    let home = Home::new();
    let config = home.config();
    let lock = std::fs::File::create(config.state_dir.join("engine.lock")).unwrap();
    lock.lock().unwrap();
    let supervisor = home.supervisor(config);
    assert!(!supervisor.wait_for_stop(Duration::from_millis(50)));
    drop(lock);
    assert!(supervisor.wait_for_stop(Duration::ZERO));
}

#[test]
fn an_engine_that_never_listens_is_a_timeout_and_keeps_running() {
    let home = Home::new();
    let mut config = home.config();
    config.listen = Some("fake:deaf".to_owned());
    let supervisor = Supervisor::with_options(
        Ok(config),
        Arc::new(ChildProcessLauncher),
        SupervisorOptions {
            start_timeout: Duration::from_millis(1500),
            poll_interval: Duration::from_millis(10),
        },
    );
    let status = supervisor.ensure();
    assert_eq!(error_kind(&status), "timeout");
    let pid = home.started()["pid"].as_u64().unwrap() as u32;
    assert!(alive(pid));
}

// A socket path that does not fit is a clear error, and nothing is started. Unix's only: on
// Windows the path names a pipe, whose name has no such limit.
#[cfg(unix)]
#[test]
fn a_socket_path_that_does_not_fit_is_a_clear_error_and_nothing_is_started() {
    use koe_engine_supervisor::{ConfigError, Environment, Os, ENV_DATA_DIR, ENV_SOCKET};

    let home = Home::new();
    let data_dir = home.data_dir().display().to_string();
    let long = format!("/tmp/{}/engine.sock", "s".repeat(110));
    let vars = [(ENV_DATA_DIR, data_dir), (ENV_SOCKET, long.clone())];
    let config = EngineConfig::resolve(&Environment {
        var: &|name| {
            vars.iter()
                .find(|(key, _)| *key == name)
                .map(|(_, value)| value.clone())
        },
        home: None,
        local_app_data: None,
        os: Os::current(),
        exe_dir: None,
        debug_build: true,
    });
    assert!(matches!(config, Err(ConfigError::SocketTooLong { .. })));

    let launched = Arc::new(Mutex::new(0));
    let supervisor = Supervisor::new(config, Arc::new(CountingLauncher(Arc::clone(&launched))));
    let seen = record(&supervisor);
    for status in [supervisor.status(), supervisor.ensure()] {
        assert_eq!(error_kind(&status), "socket_too_long");
        assert!(error_message(&status).contains(&long));
        assert!(error_message(&status).contains("KOE_ENGINE_SOCKET"));
        assert_eq!(status.socket, None);
    }
    assert_eq!(*launched.lock().unwrap(), 0);
    assert!(seen.lock().unwrap().is_empty());
}

// A debug build without KOE_ENGINE_DATA_DIR only adopts.
#[test]
fn a_supervisor_that_may_not_start_only_adopts() {
    let home = Home::new();
    let mut config = home.config();
    config.may_start = false;
    let launched = Arc::new(Mutex::new(0));
    let supervisor = Supervisor::new(
        Ok(config.clone()),
        Arc::new(CountingLauncher(Arc::clone(&launched))),
    );
    let status = supervisor.ensure();
    assert_eq!(error_kind(&status), "not_running");
    assert!(error_message(&status).contains("KOE_ENGINE_DATA_DIR"));
    assert_eq!(*launched.lock().unwrap(), 0);

    // With an engine there (the user's, started by something else), it adopts it.
    pid_of(&home.supervisor(home.config()).ensure());
    home.started();
    assert_eq!(supervisor.ensure().state, EngineState::Adopted);
    assert_eq!(*launched.lock().unwrap(), 0);
}

// An engine that holds its pipe and makes no free instance (stuck): `ensure` says it does not answer, within the
// answer limit, and starts no second engine (which would find the first one's lock).
#[cfg(windows)]
#[test]
fn an_engine_that_holds_its_pipe_and_does_not_answer_is_reported_not_replaced() {
    use std::os::windows::fs::OpenOptionsExt as _;
    use windows_sys::Win32::Foundation::INVALID_HANDLE_VALUE;
    use windows_sys::Win32::Storage::FileSystem::{PIPE_ACCESS_DUPLEX, SECURITY_IDENTIFICATION};
    use windows_sys::Win32::System::Pipes::{
        CreateNamedPipeW, PIPE_READMODE_BYTE, PIPE_TYPE_BYTE, PIPE_WAIT,
    };

    let home = Home::new();
    let name = koe_platform::local::pipe_of(&home.socket()).unwrap();
    let wide: Vec<u16> = name.encode_utf16().chain([0]).collect();
    // SAFETY: `wide` is NUL-terminated; one instance at most, no security attributes.
    let server = unsafe {
        CreateNamedPipeW(
            wide.as_ptr(),
            PIPE_ACCESS_DUPLEX,
            PIPE_TYPE_BYTE | PIPE_READMODE_BYTE | PIPE_WAIT,
            1,
            4096,
            4096,
            0,
            std::ptr::null(),
        )
    };
    assert!(server != INVALID_HANDLE_VALUE);
    let _server = windows::Handle(server);
    let _taken = std::fs::OpenOptions::new()
        .read(true)
        .write(true)
        .security_qos_flags(SECURITY_IDENTIFICATION)
        .open(&name)
        .unwrap();

    let launched = Arc::new(Mutex::new(0));
    let supervisor = Supervisor::new(
        Ok(home.config()),
        Arc::new(CountingLauncher(Arc::clone(&launched))),
    );
    let started = Instant::now();
    let status = supervisor.ensure();
    assert_eq!(error_kind(&status), "timeout");
    assert!(
        error_message(&status).contains("did not answer"),
        "{}",
        error_message(&status)
    );
    assert!(started.elapsed() < koe_platform::local::ANSWER_LIMIT + Duration::from_secs(3));
    assert_eq!(*launched.lock().unwrap(), 0);
}

// The launcher is the one place that starts the engine; another one (`koe-distribution`'s service) is only given.
#[test]
fn another_launcher_takes_the_place_of_the_child_process() {
    struct ServiceLike {
        inner: ChildProcessLauncher,
        configs: Mutex<Vec<EngineConfig>>,
    }
    impl EngineLauncher for ServiceLike {
        fn launch(&self, config: &EngineConfig) -> Result<Box<dyn LaunchedEngine>, LaunchError> {
            self.configs.lock().unwrap().push(config.clone());
            let engine = self.inner.launch(config)?;
            Ok(Box::new(NoPid(engine)))
        }
    }
    /// A launcher that does not know the pid (a service manager's).
    struct NoPid(Box<dyn LaunchedEngine>);
    impl LaunchedEngine for NoPid {
        fn pid(&self) -> Option<u32> {
            None
        }
        fn exited(&mut self) -> Option<String> {
            self.0.exited()
        }
        fn detach(self: Box<Self>) {
            self.0.detach()
        }
    }

    let home = Home::new();
    let launcher = Arc::new(ServiceLike {
        inner: ChildProcessLauncher,
        configs: Mutex::new(Vec::new()),
    });
    let supervisor = Supervisor::new(Ok(home.config()), launcher.clone());
    let status = supervisor.ensure();
    home.started();
    assert_eq!(status.state, EngineState::Started { pid: None });
    assert_eq!(
        serde_json::to_value(&status).unwrap(),
        json!({ "state": "started", "socket": home.socket().display().to_string() })
    );
    assert_eq!(*launcher.configs.lock().unwrap(), vec![home.config()]);
}

struct CountingLauncher(Arc<Mutex<u32>>);

impl EngineLauncher for CountingLauncher {
    fn launch(&self, _config: &EngineConfig) -> Result<Box<dyn LaunchedEngine>, LaunchError> {
        *self.0.lock().unwrap() += 1;
        Err(LaunchError::Failed("not expected".to_owned()))
    }
}

/// A launcher that keeps a service: asked also when an engine answers, it keeps it (`adopted`) or, told to,
/// replaces it with a new one of the plain launcher.
struct Keeping {
    calls: Mutex<u32>,
    replace: bool,
    fail: bool,
}

struct KeptEngine;

impl LaunchedEngine for KeptEngine {
    fn pid(&self) -> Option<u32> {
        None
    }
    fn exited(&mut self) -> Option<String> {
        None
    }
    fn detach(self: Box<Self>) {}
    fn adopted(&self) -> bool {
        true
    }
}

impl EngineLauncher for Keeping {
    fn launch(&self, config: &EngineConfig) -> Result<Box<dyn LaunchedEngine>, LaunchError> {
        *self.calls.lock().unwrap() += 1;
        if self.fail {
            return Err(LaunchError::Failed(
                "the service could not be installed".to_owned(),
            ));
        }
        if self.replace || !answers(&config.socket) {
            ChildProcessLauncher.launch(config)
        } else {
            Ok(Box::new(KeptEngine))
        }
    }

    fn manages_running_engine(&self) -> bool {
        true
    }
}

fn keeping(replace: bool, fail: bool) -> Arc<Keeping> {
    Arc::new(Keeping {
        calls: Mutex::new(0),
        replace,
        fail,
    })
}

// A service launcher brings its unit up to date on every start: the engine it keeps is adopted, same pid.
#[test]
fn a_launcher_that_manages_the_running_engine_is_asked_and_keeps_it() {
    let home = Home::new();
    let first = pid_of(&home.supervisor(home.config()).ensure());
    home.started();
    let launcher = keeping(false, false);
    let supervisor = Supervisor::new(Ok(home.config()), launcher.clone());
    let seen = record(&supervisor);
    assert_eq!(supervisor.ensure().state, EngineState::Adopted);
    assert_eq!(*launcher.calls.lock().unwrap(), 1);
    assert!(alive(first));
    // Never «starting» on the way: the engine was there all along.
    assert_eq!(
        *seen.lock().unwrap(),
        vec![json!({ "state": "adopted", "socket": home.socket().display().to_string() })]
    );
    // Asked again, it stays adopted.
    assert_eq!(supervisor.ensure().state, EngineState::Adopted);
    assert_eq!(*launcher.calls.lock().unwrap(), 2);
}

// …and when it replaces the engine (its unit ran another binary), the new one is `started`.
#[test]
fn a_launcher_that_replaces_the_running_engine_gives_a_started_one() {
    let home = Home::new();
    pid_of(&home.supervisor(home.config()).ensure());
    home.started();
    let launcher = keeping(true, false);
    let supervisor = Supervisor::new(Ok(home.config()), launcher.clone());
    let status = supervisor.ensure();
    pid_of(&status);
    home.started();
    assert_eq!(*launcher.calls.lock().unwrap(), 1);
}

// A launcher that fails while an engine answers leaves that engine adopted; a debug build that may not start
// never asks it.
#[test]
fn a_failing_or_forbidden_launcher_leaves_the_running_engine_adopted() {
    let home = Home::new();
    pid_of(&home.supervisor(home.config()).ensure());
    home.started();
    let failing = keeping(false, true);
    let supervisor = Supervisor::new(Ok(home.config()), failing.clone());
    assert_eq!(supervisor.ensure().state, EngineState::Adopted);
    assert_eq!(*failing.calls.lock().unwrap(), 1);

    let mut config = home.config();
    config.may_start = false;
    let launcher = keeping(false, false);
    let supervisor = Supervisor::new(Ok(config), launcher.clone());
    assert_eq!(supervisor.ensure().state, EngineState::Adopted);
    assert_eq!(*launcher.calls.lock().unwrap(), 0);
}

fn ends_within(pid: u32, limit: Duration) -> bool {
    let deadline = Instant::now() + limit;
    while running(pid) {
        if Instant::now() >= deadline {
            return false;
        }
        std::thread::sleep(Duration::from_millis(20));
    }
    true
}

// The fixture's own contract: no engine a test started outlives its home, also the one a replacing launcher
// started while the old engine still answered on the socket (the supervisor reports it before it wrote its record).
#[test]
fn every_engine_a_test_starts_ends_with_its_home() {
    let home = Home::new();
    let first = pid_of(&home.supervisor(home.config()).ensure());
    let supervisor = Supervisor::new(Ok(home.config()), keeping(true, false));
    let second = pid_of(&supervisor.ensure());
    assert_ne!(second, first);
    drop(supervisor);
    drop(home);
    assert!(
        ends_within(first, Duration::from_secs(5)),
        "the first engine outlived its home"
    );
    assert!(
        ends_within(second, Duration::from_secs(5)),
        "the replacing engine outlived its home"
    );
}

// A test run that is interrupted (Ctrl-C, a killed worker) never runs the homes' clean-up, and the engine runs
// detached (a process group of its own), so the signal does not reach it: the double ends by itself once the
// process that started it is gone.
#[test]
fn the_double_ends_when_the_process_that_started_it_is_gone() {
    let home = Home::new();
    let config = EngineConfig {
        listen: Some("fake:orphan".to_owned()),
        ..home.config()
    };
    // `fake:orphan` starts the double and ends once it answers, so the double knew it as its parent first.
    let status = Command::new(FAKE_ENGINE)
        .args(ChildProcessLauncher::arguments(&config))
        .stdout(Stdio::null())
        .status()
        .unwrap();
    assert!(status.success(), "the double did not start: {status}");
    let pid = home.started()["pid"].as_u64().unwrap() as u32;
    // The process that started it has ended: the double is an orphan now, as after an interrupted run.
    assert!(
        ends_within(pid, Duration::from_secs(5)),
        "the orphaned double kept running"
    );
}
