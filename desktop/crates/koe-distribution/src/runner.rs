//! Running the system's commands (`systemctl`, `loginctl`, the engine's own `service install`) and asking who
//! serves the engine's local address: the one place this crate starts a process or asks the system about the
//! engine's, so that the tests give a double that answers as the system would.

use std::ffi::OsString;
use std::io;
use std::path::Path;
use std::process::{Command, Stdio};

/// How a command ended.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct RunOutput {
    /// It ended with exit code 0.
    pub success: bool,
    /// Its exit code, when it ended with one.
    pub code: Option<i32>,
    pub stdout: String,
    pub stderr: String,
}

impl RunOutput {
    /// The first line that says something: stderr's, else stdout's (for a message).
    pub fn detail(&self) -> String {
        first_line(&self.stderr)
            .or_else(|| first_line(&self.stdout))
            .unwrap_or_default()
    }
}

fn first_line(text: &str) -> Option<String> {
    text.lines()
        .map(str::trim)
        .find(|line| !line.is_empty())
        .map(str::to_owned)
}

/// One command, with the environment variables it changes.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Invocation {
    pub program: OsString,
    pub args: Vec<OsString>,
    /// Variables set for this command only, over the process's.
    pub env: Vec<(OsString, OsString)>,
}

impl Invocation {
    pub fn new(program: impl Into<OsString>) -> Invocation {
        Invocation {
            program: program.into(),
            args: Vec::new(),
            env: Vec::new(),
        }
    }

    pub fn arg(mut self, arg: impl Into<OsString>) -> Invocation {
        self.args.push(arg.into());
        self
    }

    pub fn args<I, S>(mut self, args: I) -> Invocation
    where
        I: IntoIterator<Item = S>,
        S: Into<OsString>,
    {
        self.args.extend(args.into_iter().map(Into::into));
        self
    }

    pub fn env(mut self, key: impl Into<OsString>, value: impl Into<OsString>) -> Invocation {
        self.env.push((key.into(), value.into()));
        self
    }

    /// The command as words, for the tests and the log.
    pub fn words(&self) -> Vec<String> {
        std::iter::once(&self.program)
            .chain(self.args.iter())
            .map(|word| word.to_string_lossy().into_owned())
            .collect()
    }
}

/// Runs commands and waits for them. Starting it at all failing (no such program) is the `Err`.
pub trait Runner: Send + Sync {
    fn run(&self, invocation: &Invocation) -> io::Result<RunOutput>;

    /// Whether `program` is on the `PATH` (or is a path to an executable file).
    fn exists(&self, program: &str) -> bool;

    /// The process that serves the engine's local address `socket`, when an engine answers there and the system
    /// says who serves it (Windows' pipe: `koe_platform::local::server_pid`).
    fn engine_pid(&self, socket: &Path) -> Option<u32>;
}

/// The system's: real processes, without a terminal's input and, on Windows, without a console window.
#[derive(Debug, Default, Clone, Copy)]
pub struct SystemRunner;

impl Runner for SystemRunner {
    fn run(&self, invocation: &Invocation) -> io::Result<RunOutput> {
        let mut command = Command::new(&invocation.program);
        command
            .args(&invocation.args)
            .envs(invocation.env.iter().map(|(k, v)| (k, v)))
            .stdin(Stdio::null());
        let output = koe_platform::process::without_console(&mut command).output()?;
        Ok(RunOutput {
            success: output.status.success(),
            code: output.status.code(),
            stdout: String::from_utf8_lossy(&output.stdout).into_owned(),
            stderr: String::from_utf8_lossy(&output.stderr).into_owned(),
        })
    }

    fn exists(&self, program: &str) -> bool {
        if program.contains('/') {
            return is_executable(Path::new(program));
        }
        std::env::var_os("PATH")
            .map(|path| std::env::split_paths(&path).any(|dir| is_executable(&dir.join(program))))
            .unwrap_or(false)
    }

    fn engine_pid(&self, socket: &Path) -> Option<u32> {
        koe_platform::local::server_pid(socket)
    }
}

fn is_executable(path: &Path) -> bool {
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt as _;
        path.metadata()
            .map(|meta| meta.is_file() && meta.permissions().mode() & 0o111 != 0)
            .unwrap_or(false)
    }
    #[cfg(not(unix))]
    {
        path.is_file()
    }
}
