//! The local engine's address: the one decision of which local socket a path names, shared by the supervisor (does
//! an engine answer?) and the connections (dial it).
//!
//! On macOS and Linux it is a Unix socket at the path. On Windows it is a named pipe, as the engine's
//! `platform.LocalAddress` decides (`assets/engine-paths/README.md`): a pipe's name (`\\.\pipe\…`) is used as it
//! is; a path names `\\.\pipe\koecode-` and the first 16 hex digits of the SHA-256 of the path, its ASCII letters
//! in lower case, its folder taken as the system names it ([`pipe_of`]). The app keeps speaking of the socket's path,
//! as on every system, and only the dial turns it into a pipe.
//!
//! On Windows a client never talks to a pipe's server before checking that it runs as this process's user, at
//! medium integrity or above ([`check_pipe_server`]): a pipe of that name created first by another user, or by a
//! sandboxed process of this one, gets nothing. It opens it at the identification level, so the engine cannot act
//! as the client either.

use sha2::{Digest as _, Sha256};

/// The folder of Windows' named pipes.
const PIPE_PREFIX: &str = r"\\.\pipe\";

/// Whether `name` is a Windows named pipe's (`\\.\pipe\…`, in any case).
pub fn is_pipe_name(name: &str) -> bool {
    name.len() > PIPE_PREFIX.len()
        && name.is_char_boundary(PIPE_PREFIX.len())
        && name[..PIPE_PREFIX.len()].eq_ignore_ascii_case(PIPE_PREFIX)
}

/// The named pipe of the engine whose socket would be at `path` (absolute): `koecode-` and the first 16 hex digits
/// of the SHA-256 of the path, its separators as Windows takes them ([`pipe_separators`]) and its ASCII letters in
/// lower case (Windows' paths ignore case). No other letter is lowered: Unicode's case tables differ between Rust's
/// and Go's releases, and a folder that exists already comes in the case the disk gives it ([`pipe_of`]). Plain text
/// work, tested on every system, as the engine's `platform.PipeName`.
pub fn pipe_name(path: &str) -> String {
    let lower = pipe_separators(path).to_ascii_lowercase();
    let digest = Sha256::digest(lower.as_bytes());
    let mut name = format!("{PIPE_PREFIX}koecode-");
    for byte in &digest[..8] {
        name.push_str(&format!("{byte:02x}"));
    }
    name
}

/// A Windows path with its separators as Windows takes them, whatever system reads it: each `/` a `\`, a run of
/// them one (but the two that start a network path), and none at the end but a root's (`C:\`, `\`). Folders named
/// `.` or `..` are left: an absolute path has none. The engine's `pipeSeparators`.
fn pipe_separators(path: &str) -> String {
    let mut out = String::with_capacity(path.len());
    for c in path.chars() {
        let c = if c == '/' { '\\' } else { c };
        if c == '\\' && out.len() > 1 && out.ends_with('\\') {
            continue;
        }
        out.push(c);
    }
    while out.len() > 1
        && out.ends_with('\\')
        && !(out.len() == 3 && out.as_bytes()[1] == b':')
        && out != r"\\"
    {
        out.pop();
    }
    out
}

/// How long a local engine has to answer, while every instance of its pipe is taken (Windows): an engine that makes
/// no new one in that time holds its pipe but does not answer ([`Reach::Stuck`]).
pub const ANSWER_LIMIT: std::time::Duration = std::time::Duration::from_secs(5);

/// What is on the local socket at a path ([`reach`]).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Reach {
    /// An engine answers: something of this user accepts a connection there.
    Answers,
    /// Nothing answers there: no engine, or a socket file nobody listens on.
    Absent,
    /// An engine holds its pipe but did not answer within [`ANSWER_LIMIT`]: every instance of the pipe stayed
    /// taken (Windows). Starting another engine would not help: it would find the first one's lock.
    Stuck,
}

/// What is on the local socket at `path`: an engine that answers (on Windows, a pipe of this user), nothing, or an
/// engine that holds its pipe and does not answer.
pub fn reach(path: &std::path::Path) -> Reach {
    #[cfg(unix)]
    {
        match std::os::unix::net::UnixStream::connect(path) {
            Ok(_) => Reach::Answers,
            Err(_) => Reach::Absent,
        }
    }
    #[cfg(windows)]
    {
        match open_local(path, ANSWER_LIMIT) {
            Ok(_) => Reach::Answers,
            Err(error) if error.kind() == std::io::ErrorKind::TimedOut => Reach::Stuck,
            Err(_) => Reach::Absent,
        }
    }
}

/// Whether an engine answers on the local socket at `path` ([`reach`]).
pub fn answers(path: &std::path::Path) -> bool {
    reach(path) == Reach::Answers
}

/// The process that serves the local engine's address at `path`, when an engine answers there and the system says
/// who serves it: on Windows the pipe's server (`GetNamedPipeServerProcessId`, the same check as
/// [`answers`]). Elsewhere `None`: nothing asks it there.
pub fn server_pid(path: &std::path::Path) -> Option<u32> {
    #[cfg(windows)]
    {
        use std::os::windows::io::AsRawHandle as _;
        let pipe = open_local(path, ANSWER_LIMIT).ok()?;
        windows::server_process(pipe.as_raw_handle()).ok()
    }
    #[cfg(not(windows))]
    {
        let _ = path;
        None
    }
}

#[cfg(windows)]
pub use windows::{check_pipe_server, local_app_data, open_local, pipe_of};

#[cfg(windows)]
mod windows {
    use std::ffi::OsStr;
    use std::fs::{File, OpenOptions};
    use std::io;
    use std::os::windows::ffi::OsStrExt as _;
    use std::os::windows::fs::OpenOptionsExt as _;
    use std::os::windows::io::{AsRawHandle as _, RawHandle};

    use std::path::Path;
    use std::time::{Duration, Instant};

    use windows_sys::Win32::Foundation::{
        CloseHandle, ERROR_FILE_NOT_FOUND, ERROR_PATH_NOT_FOUND, ERROR_PIPE_BUSY,
        ERROR_SEM_TIMEOUT, HANDLE, INVALID_HANDLE_VALUE,
    };
    use windows_sys::Win32::Security::{
        GetLengthSid, GetSidSubAuthority, GetSidSubAuthorityCount, GetTokenInformation,
        TokenIntegrityLevel, TokenUser, PSID, TOKEN_INFORMATION_CLASS, TOKEN_MANDATORY_LABEL,
        TOKEN_QUERY, TOKEN_USER,
    };
    use windows_sys::Win32::Storage::FileSystem::{
        CreateFileW, GetFinalPathNameByHandleW, FILE_FLAG_BACKUP_SEMANTICS, FILE_FLAG_OVERLAPPED,
        FILE_NAME_NORMALIZED, FILE_SHARE_DELETE, FILE_SHARE_READ, FILE_SHARE_WRITE, OPEN_EXISTING,
        VOLUME_NAME_DOS,
    };
    use windows_sys::Win32::System::Pipes::{GetNamedPipeServerProcessId, WaitNamedPipeW};
    use windows_sys::Win32::System::SystemServices::SECURITY_MANDATORY_MEDIUM_RID;
    use windows_sys::Win32::System::Threading::{
        GetCurrentProcessId, OpenProcess, OpenProcessToken, PROCESS_QUERY_LIMITED_INFORMATION,
    };

    /// The quality of service a client opens the engine's pipe with: the server may learn who the client is, never
    /// act as it.
    const SECURITY_IDENTIFICATION: u32 =
        windows_sys::Win32::Storage::FileSystem::SECURITY_IDENTIFICATION;

    fn wide(text: &OsStr) -> Vec<u16> {
        text.encode_wide().chain([0]).collect()
    }

    /// The pipe a local address names, as the engine's `pipeOf`: itself when it is a pipe's name, else
    /// [`super::pipe_name`] of the absolute path, its folder as the system names it ([`final_dir`]), so that a short
    /// 8.3 name, a junction or a link to the same folder give the same pipe.
    pub fn pipe_of(address: &Path) -> io::Result<String> {
        let text = address.to_string_lossy();
        if super::is_pipe_name(&text) {
            return Ok(text.into_owned());
        }
        let path = std::path::absolute(address)?;
        let (Some(dir), Some(name)) = (path.parent(), path.file_name()) else {
            return Ok(super::pipe_name(&path.to_string_lossy()));
        };
        let dir = final_dir(dir)?;
        Ok(super::pipe_name(&format!(
            "{}\\{}",
            dir.trim_end_matches('\\'),
            name.to_string_lossy()
        )))
    }

    /// The folder `dir` as the system names it, its final path (`GetFinalPathNameByHandle`: long names, links and
    /// junctions followed) without the `\\?\` prefix. A folder not made yet has none: it is `dir` as given.
    fn final_dir(dir: &Path) -> io::Result<String> {
        let name = wide(dir.as_os_str());
        // SAFETY: `name` is NUL-terminated; no security attributes nor template.
        let handle = unsafe {
            CreateFileW(
                name.as_ptr(),
                0,
                FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                std::ptr::null(),
                OPEN_EXISTING,
                FILE_FLAG_BACKUP_SEMANTICS,
                std::ptr::null_mut(),
            )
        };
        if handle == INVALID_HANDLE_VALUE {
            let error = io::Error::last_os_error();
            return match error.raw_os_error().map(|code| code as u32) {
                Some(ERROR_FILE_NOT_FOUND | ERROR_PATH_NOT_FOUND) => {
                    Ok(dir.to_string_lossy().into_owned())
                }
                _ => Err(error),
            };
        }
        let handle = Owned(handle);
        let mut buffer = vec![0u16; 32_768];
        // SAFETY: `handle` is open; the buffer holds `buffer.len()` characters.
        let length = unsafe {
            GetFinalPathNameByHandleW(
                handle.0,
                buffer.as_mut_ptr(),
                buffer.len() as u32,
                FILE_NAME_NORMALIZED | VOLUME_NAME_DOS,
            )
        } as usize;
        if length == 0 || length > buffer.len() {
            return Err(io::Error::last_os_error());
        }
        let path = String::from_utf16_lossy(&buffer[..length]);
        if let Some(share) = path.strip_prefix(r"\\?\UNC\") {
            return Ok(format!(r"\\{share}"));
        }
        Ok(path.strip_prefix(r"\\?\").unwrap_or(&path).to_owned())
    }

    /// Opens the local engine's pipe ([`pipe_of`] of `address`) for reading and writing, at the identification
    /// level, and checks its server ([`check_pipe_server`]). While every instance is taken (the engine is making the
    /// next one) it waits for one with `WaitNamedPipe`, `limit` at most in all: past it, an error of kind `TimedOut`
    /// (the engine holds its pipe and makes no new instance: it does not answer). The one way the app opens it: the
    /// supervisor's [`super::reach`] and the connections' dial, which hands the handle to its runtime, and so it is
    /// opened for overlapped I/O.
    pub fn open_local(address: &Path, limit: Duration) -> io::Result<File> {
        let name = pipe_of(address)?;
        let deadline = Instant::now() + limit;
        loop {
            match OpenOptions::new()
                .read(true)
                .write(true)
                .security_qos_flags(SECURITY_IDENTIFICATION)
                .custom_flags(FILE_FLAG_OVERLAPPED)
                .open(&name)
            {
                Ok(pipe) => {
                    check_pipe_server(pipe.as_raw_handle())?;
                    return Ok(pipe);
                }
                Err(error) if error.raw_os_error() == Some(ERROR_PIPE_BUSY as i32) => {
                    let left = deadline.saturating_duration_since(Instant::now());
                    if left.is_zero() {
                        return Err(io::Error::new(
                            io::ErrorKind::TimedOut,
                            format!(
                                "the local engine holds its pipe but did not answer in {} s: every instance stayed taken",
                                limit.as_secs_f32()
                            ),
                        ));
                    }
                    wait_pipe(&name, left)?;
                }
                Err(error) => return Err(error),
            }
        }
    }

    /// Waits until an instance of the pipe `name` is free, `within` at most: `Ok` also when that time passes, so the
    /// caller tries to open it again (and finds its deadline).
    fn wait_pipe(name: &str, within: Duration) -> io::Result<()> {
        let name = wide(OsStr::new(name));
        let millis = within.as_millis().clamp(1, u128::from(u32::MAX - 1)) as u32;
        // SAFETY: `name` is a NUL-terminated UTF-16 string that outlives the call.
        if unsafe { WaitNamedPipeW(name.as_ptr(), millis) } == 0 {
            let error = io::Error::last_os_error();
            // No instance came free in time: the caller tries again.
            if error.raw_os_error() != Some(ERROR_SEM_TIMEOUT as i32) {
                return Err(error);
            }
        }
        Ok(())
    }

    /// Fails unless the server of the pipe whose client end is `pipe` runs as this process's user (the same SID) at
    /// medium integrity or above, both read on its one token: a sandboxed process of the user shares the pipes'
    /// names and could make the engine's first.
    pub fn check_pipe_server(pipe: RawHandle) -> io::Result<()> {
        let server = server_process(pipe)?;
        // SAFETY: no arguments.
        let me = unsafe { GetCurrentProcessId() };
        let server = token_of(server)?;
        if server.sid()? != token_of(me)?.sid()? {
            return Err(io::Error::new(
                io::ErrorKind::PermissionDenied,
                "the local engine's pipe is served by another user",
            ));
        }
        let integrity = server.integrity()?;
        if integrity < SECURITY_MANDATORY_MEDIUM_RID as u32 {
            return Err(io::Error::new(
                io::ErrorKind::PermissionDenied,
                format!("the local engine's pipe is served at integrity level {integrity:#x}, below medium"),
            ));
        }
        Ok(())
    }

    /// The process id of the server of the pipe whose client end is `pipe`.
    pub(super) fn server_process(pipe: RawHandle) -> io::Result<u32> {
        let mut server = 0u32;
        // SAFETY: `pipe` is an open handle of a pipe's client end; `server` is written on success.
        if unsafe { GetNamedPipeServerProcessId(pipe as HANDLE, &mut server) } == 0 {
            return Err(io::Error::last_os_error());
        }
        Ok(server)
    }

    /// The user's local application data folder (`FOLDERID_LocalAppData`), where the engine keeps its data on
    /// Windows: read from the shell's known folders, as the engine does, never from the environment.
    pub fn local_app_data() -> Option<std::path::PathBuf> {
        use std::os::windows::ffi::OsStringExt as _;
        use windows_sys::Win32::System::Com::CoTaskMemFree;
        use windows_sys::Win32::UI::Shell::{FOLDERID_LocalAppData, SHGetKnownFolderPath};

        let mut path: *mut u16 = std::ptr::null_mut();
        // SAFETY: `path` is written with a string the shell allocates, freed below whatever the result.
        let result = unsafe {
            SHGetKnownFolderPath(&FOLDERID_LocalAppData, 0, std::ptr::null_mut(), &mut path)
        };
        let folder = (result == 0 && !path.is_null()).then(|| {
            // SAFETY: on success `path` is a NUL-terminated UTF-16 string.
            let length = (0..).take_while(|&i| unsafe { *path.add(i) } != 0).count();
            let wide = unsafe { std::slice::from_raw_parts(path, length) };
            std::path::PathBuf::from(std::ffi::OsString::from_wide(wide))
        });
        // SAFETY: the shell's allocation (null is allowed).
        unsafe { CoTaskMemFree(path.cast()) };
        folder
    }

    /// An open handle, closed when dropped.
    struct Owned(HANDLE);

    impl Drop for Owned {
        fn drop(&mut self) {
            // SAFETY: the handle is open and owned here.
            unsafe { CloseHandle(self.0) };
        }
    }

    /// The token of the process `pid`, open for queries.
    fn token_of(pid: u32) -> io::Result<Owned> {
        // SAFETY: plain call; a null handle is an error.
        let process = unsafe { OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, pid) };
        if process.is_null() {
            return Err(io::Error::last_os_error());
        }
        let process = Owned(process);
        let mut token: HANDLE = std::ptr::null_mut();
        // SAFETY: `process` is open; `token` is written on success.
        if unsafe { OpenProcessToken(process.0, TOKEN_QUERY, &mut token) } == 0 {
            return Err(io::Error::last_os_error());
        }
        Ok(Owned(token))
    }

    impl Owned {
        /// A piece of the token's information: u64s, so the structure the buffer starts with is aligned.
        fn information(&self, class: TOKEN_INFORMATION_CLASS) -> io::Result<Vec<u64>> {
            let mut size = 0u32;
            // SAFETY: asks the size only: no buffer.
            unsafe { GetTokenInformation(self.0, class, std::ptr::null_mut(), 0, &mut size) };
            if size == 0 {
                return Err(io::Error::last_os_error());
            }
            let mut buffer = vec![0u64; (size as usize).div_ceil(8)];
            // SAFETY: the buffer holds `size` bytes.
            if unsafe {
                GetTokenInformation(self.0, class, buffer.as_mut_ptr().cast(), size, &mut size)
            } == 0
            {
                return Err(io::Error::last_os_error());
            }
            Ok(buffer)
        }

        /// The SID of the token's user, as its bytes.
        fn sid(&self) -> io::Result<Vec<u8>> {
            let buffer = self.information(TokenUser)?;
            // SAFETY: the buffer starts with a TOKEN_USER whose SID points inside the buffer, alive until the bytes
            // are copied.
            let sid = unsafe { (*buffer.as_ptr().cast::<TOKEN_USER>()).User.Sid };
            let length = unsafe { GetLengthSid(sid) } as usize;
            Ok(unsafe { std::slice::from_raw_parts(sid.cast::<u8>(), length) }.to_vec())
        }

        /// The token's integrity level: the last sub-authority of its label's SID (`SECURITY_MANDATORY_*_RID`).
        fn integrity(&self) -> io::Result<u32> {
            let buffer = self.information(TokenIntegrityLevel)?;
            // SAFETY: the buffer starts with a TOKEN_MANDATORY_LABEL whose SID points inside the buffer, alive here;
            // a label's SID has at least one sub-authority.
            unsafe {
                let sid: PSID = (*buffer.as_ptr().cast::<TOKEN_MANDATORY_LABEL>()).Label.Sid;
                let count = u32::from(*GetSidSubAuthorityCount(sid));
                Ok(*GetSidSubAuthority(sid, count - 1))
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// `assets/engine-paths/cases.json`, where it is.
    fn table() -> serde_json::Value {
        let path = concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../assets/engine-paths/cases.json"
        );
        serde_json::from_str(&std::fs::read_to_string(path).unwrap()).unwrap()
    }

    #[test]
    fn engine_paths() {
        let table = table();
        let pipes = table["pipes"].as_array().unwrap();
        assert!(!pipes.is_empty(), "no pipe case in the shared table");
        for case in pipes {
            let address = case["address"].as_str().unwrap();
            // The text rule; Windows' pipe_of adds the folder's final path, tested with a junction below.
            let pipe = if is_pipe_name(address) {
                address.to_owned()
            } else {
                pipe_name(address)
            };
            assert_eq!(pipe, case["pipe"].as_str().unwrap(), "{address}");
        }
        for case in table["dirs"].as_array().unwrap() {
            if let Some(pipe) = case["pipe"].as_str() {
                assert_eq!(pipe_name(case["socket"].as_str().unwrap()), pipe);
            }
        }
    }

    #[test]
    fn separators_as_windows_takes_them() {
        // The engine's TestPipeSeparators.
        for (path, want) in [
            (r"C:\x\engine.sock", r"C:\x\engine.sock"),
            (r"C:\x\\engine.sock", r"C:\x\engine.sock"),
            (r"C:\x\engine.sock\", r"C:\x\engine.sock"),
            (r"C:/x//engine.sock//", r"C:\x\engine.sock"),
            (r"C:\", r"C:\"),
            (r"C:\\", r"C:\"),
            (r"\\server\share\\x\", r"\\server\share\x"),
            (r"\\\server\share", r"\\server\share"),
            (r"\", r"\"),
            (r"\\", r"\\"),
            (r"D:\Ana María\\engine", r"D:\Ana María\engine"),
        ] {
            assert_eq!(pipe_separators(path), want, "{path}");
        }
    }

    #[test]
    fn only_the_pipe_folder_names_a_pipe() {
        assert!(is_pipe_name(r"\\.\pipe\koecode-x"));
        assert!(is_pipe_name(r"\\.\Pipe\x"));
        assert!(!is_pipe_name(r"\\.\pipe\"));
        assert!(!is_pipe_name(r"C:\pipe\x"));
        assert!(!is_pipe_name("/tmp/engine.sock"));
        assert!(!is_pipe_name("ñ"));
    }

    /// A pipe whose one instance is taken, as an engine that makes no new one: opening it waits `limit` and says
    /// it timed out, and [`reach`] calls it stuck instead of absent.
    #[cfg(windows)]
    #[test]
    fn an_engine_that_makes_no_free_instance_is_stuck_not_absent() {
        use std::os::windows::fs::OpenOptionsExt as _;
        use std::time::{Duration, Instant};
        use windows_sys::Win32::Foundation::{CloseHandle, INVALID_HANDLE_VALUE};
        use windows_sys::Win32::Storage::FileSystem::PIPE_ACCESS_DUPLEX;
        use windows_sys::Win32::System::Pipes::{
            CreateNamedPipeW, PIPE_READMODE_BYTE, PIPE_TYPE_BYTE, PIPE_WAIT,
        };

        let root = tempfile::tempdir().unwrap();
        let socket = root.path().join("engine.sock");
        assert_eq!(reach(&socket), Reach::Absent);
        let name = pipe_of(&socket).unwrap();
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
        assert!(
            server != INVALID_HANDLE_VALUE,
            "{}",
            std::io::Error::last_os_error()
        );
        // The one instance, taken by a client that stays.
        let taken = std::fs::OpenOptions::new()
            .read(true)
            .write(true)
            .security_qos_flags(windows_sys::Win32::Storage::FileSystem::SECURITY_IDENTIFICATION)
            .open(&name)
            .unwrap();

        let started = Instant::now();
        let error = open_local(&socket, Duration::from_millis(300)).unwrap_err();
        assert_eq!(error.kind(), std::io::ErrorKind::TimedOut, "{error}");
        assert!(started.elapsed() >= Duration::from_millis(300));
        assert!(
            started.elapsed() < Duration::from_secs(3),
            "{:?}",
            started.elapsed()
        );

        let started = Instant::now();
        assert_eq!(reach(&socket), Reach::Stuck);
        assert!(started.elapsed() < ANSWER_LIMIT + Duration::from_secs(2));
        assert!(!answers(&socket));
        assert_eq!(server_pid(&socket), None);

        drop(taken);
        // SAFETY: the server end is open and owned here.
        unsafe { CloseHandle(server) };
        assert_eq!(reach(&socket), Reach::Absent);
    }

    /// A junction to the data folder names the folder's pipe, as the engine's `pipeOf` does; a folder not made yet
    /// is taken as written.
    #[cfg(windows)]
    #[test]
    fn a_junction_to_the_folder_gives_its_pipe() {
        let root = tempfile::tempdir().unwrap();
        let data = root.path().join("data");
        std::fs::create_dir(&data).unwrap();
        let link = root.path().join("link");
        let made = std::process::Command::new("cmd")
            .args(["/C", "mklink", "/J"])
            .arg(&link)
            .arg(&data)
            .output()
            .unwrap();
        assert!(made.status.success(), "{made:?}");
        let real = pipe_of(&data.join("engine.sock")).unwrap();
        assert_eq!(pipe_of(&link.join("engine.sock")).unwrap(), real);
        assert_ne!(pipe_of(&root.path().join("engine.sock")).unwrap(), real);
        let later = root.path().join("later").join("engine.sock");
        assert_eq!(
            pipe_of(&later).unwrap(),
            pipe_name(&std::path::absolute(&later).unwrap().to_string_lossy())
        );
        assert_eq!(
            pipe_of(std::path::Path::new(r"\\.\pipe\koecode-dev")).unwrap(),
            r"\\.\pipe\koecode-dev"
        );
    }
}
