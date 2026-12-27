//! Where the app's own engine lives: its data directory, local socket, listen address and binary.
//!
//! Everything can be moved with environment variables, for developing and for tests: on a developer's
//! machine neither the app nor a test may start an engine over the data of the engine the user already runs.

use std::path::{Path, PathBuf};

/// The engine's `--data-dir`. Unset: the engine's own default directories.
pub const ENV_DATA_DIR: &str = "KOE_ENGINE_DATA_DIR";
/// The engine's `--socket`. Unset: `engine.sock` in the data directory. On Windows a path or a pipe's name
/// (`koe_platform::local`).
pub const ENV_SOCKET: &str = "KOE_ENGINE_SOCKET";
/// The engine's `--listen`, for developing and for tests. Unset: no `--listen`, so the engine listens on its own
/// default address, and only while the user has connections from the local network on (the engine's setting, not
/// the app's).
pub const ENV_LISTEN: &str = "KOE_ENGINE_LISTEN";
/// The engine's binary. Unset: the sidecar next to the app's executable.
pub const ENV_BIN: &str = "KOE_ENGINE_BIN";

/// The engine's local socket in its state directory (`SocketName` in engine/cmd/koecode/serve.go). On Windows it
/// names the engine's pipe (`koe_platform::local::pipe_name`).
pub const SOCKET_NAME: &str = "engine.sock";
/// The sidecar's file name next to the app's executable (`bundle.externalBin`, without the target triple), and with
/// the system's executable extension ([`sidecar_name`]).
pub const SIDECAR_NAME: &str = "koecode";

/// The systems an engine runs on.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Os {
    Macos,
    Linux,
    Windows,
}

impl Os {
    /// This system; `None` where no engine runs.
    pub fn current() -> Option<Os> {
        if cfg!(target_os = "macos") {
            Some(Os::Macos)
        } else if cfg!(target_os = "linux") {
            Some(Os::Linux)
        } else if cfg!(windows) {
            Some(Os::Windows)
        } else {
            None
        }
    }

    // The paths of every system are worked out as text with that system's rules, so all of them are tested on any.

    /// This system's separator.
    fn separator(self) -> char {
        match self {
            Os::Windows => '\\',
            Os::Macos | Os::Linux => '/',
        }
    }

    /// `name` in the folder `dir` (just `name` when there is no folder).
    fn join(self, dir: &Path, name: &str) -> PathBuf {
        let dir = dir.to_string_lossy();
        if dir.is_empty() {
            return PathBuf::from(name);
        }
        let separator = self.separator();
        PathBuf::from(format!(
            "{}{separator}{name}",
            dir.trim_end_matches(separator)
        ))
    }

    /// Whether `path` starts at a root: `/` on macOS and Linux; a drive's root or a share on Windows.
    fn is_absolute(self, path: &Path) -> bool {
        let text = path.to_string_lossy();
        match self {
            Os::Macos | Os::Linux => text.starts_with('/'),
            Os::Windows => {
                let bytes = text.as_bytes();
                text.starts_with(r"\\")
                    || (bytes.len() >= 3
                        && bytes[0].is_ascii_alphabetic()
                        && bytes[1] == b':'
                        && matches!(bytes[2], b'\\' | b'/'))
            }
        }
    }

    /// `path`, made absolute from the current directory when it is not.
    fn absolute(self, path: &Path) -> PathBuf {
        if self.is_absolute(path) {
            return path.to_path_buf();
        }
        std::path::absolute(path).unwrap_or_else(|_| path.to_path_buf())
    }
}

/// The longest path a Unix socket may have: `sun_path` holds 104 bytes on macOS and 108 on Linux, one of them for
/// the terminating NUL (the engine's `platform.MaxSocketPath`). `None` on Windows, where the path names a pipe and
/// has no limit.
pub fn max_socket_path(os: Os) -> Option<usize> {
    match os {
        Os::Macos => Some(103),
        Os::Linux => Some(107),
        Os::Windows => None,
    }
}

/// The sidecar's file name on `os`.
pub fn sidecar_name(os: Os) -> String {
    match os {
        Os::Windows => format!("{SIDECAR_NAME}.exe"),
        Os::Macos | Os::Linux => SIDECAR_NAME.to_owned(),
    }
}

/// What the configuration is read from. [`Environment::current`] is the process's; the tests give their own.
pub struct Environment<'a> {
    /// An environment variable, when set and not empty.
    pub var: &'a dyn Fn(&str) -> Option<String>,
    /// The user's home directory.
    pub home: Option<PathBuf>,
    /// The user's local application data folder (Windows' `FOLDERID_LocalAppData`); `None` elsewhere.
    pub local_app_data: Option<PathBuf>,
    pub os: Option<Os>,
    /// The directory of the app's executable, where the sidecar is.
    pub exe_dir: Option<PathBuf>,
    /// A debug build: it only adopts unless [`ENV_DATA_DIR`] is set.
    pub debug_build: bool,
}

fn process_var(name: &str) -> Option<String> {
    std::env::var(name).ok()
}

impl Environment<'static> {
    /// The environment of this process.
    pub fn current() -> Environment<'static> {
        Environment {
            var: &process_var,
            home: process_var("HOME").map(PathBuf::from),
            #[cfg(windows)]
            local_app_data: koe_platform::local::local_app_data(),
            #[cfg(not(windows))]
            local_app_data: None,
            os: Os::current(),
            exe_dir: std::env::current_exe()
                .ok()
                .and_then(|exe| exe.parent().map(Path::to_path_buf)),
            debug_build: cfg!(debug_assertions),
        }
    }
}

/// The app's own engine, as configured.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct EngineConfig {
    /// `--data-dir`; `None` leaves the engine its own default directories.
    pub data_dir: Option<PathBuf>,
    /// The engine's state directory: `data_dir`, or the engine's default one. The sidecar's log goes in its `logs`.
    pub state_dir: PathBuf,
    /// `--socket`: where an engine is looked for and where the one started listens.
    pub socket: PathBuf,
    /// `--listen`, only when [`ENV_LISTEN`] gives one.
    pub listen: Option<String>,
    /// The engine's binary.
    pub binary: PathBuf,
    /// Whether the supervisor may start an engine, or only adopt one.
    pub may_start: bool,
}

/// Why there is no configuration to work with.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum ConfigError {
    #[error("the local socket's path is {len} bytes long and the system allows at most {max} ({path}); give a shorter one with {ENV_SOCKET}")]
    SocketTooLong {
        len: usize,
        max: usize,
        path: String,
    },
    #[error("no engine runs on this system")]
    UnsupportedSystem,
    #[error("no home directory to find the engine's data in; give one with {ENV_DATA_DIR}")]
    NoHome,
    #[error("no local application data folder to find the engine's data in; give one with {ENV_DATA_DIR}")]
    NoLocalAppData,
}

impl ConfigError {
    /// The reason's kind in [`crate::Status`].
    pub fn kind(&self) -> &'static str {
        match self {
            ConfigError::SocketTooLong { .. } => "socket_too_long",
            ConfigError::UnsupportedSystem => "unsupported_system",
            ConfigError::NoHome | ConfigError::NoLocalAppData => "no_data_dir",
        }
    }
}

impl EngineConfig {
    /// The configuration of this process's environment.
    pub fn from_env() -> Result<EngineConfig, ConfigError> {
        EngineConfig::resolve(&Environment::current())
    }

    /// The configuration `env` gives: the variables, else the engine's defaults on that system.
    pub fn resolve(env: &Environment<'_>) -> Result<EngineConfig, ConfigError> {
        let var = |name: &str| (env.var)(name).filter(|value| !value.is_empty());
        let os = env.os.ok_or(ConfigError::UnsupportedSystem)?;

        let data_dir = var(ENV_DATA_DIR).map(|dir| os.absolute(Path::new(&dir)));
        let state_dir = match &data_dir {
            Some(dir) => dir.clone(),
            None => default_state_dir(os, env, &var)?,
        };
        let socket = match var(ENV_SOCKET) {
            // A pipe's name is no path to make absolute.
            Some(name) if os == Os::Windows && koe_platform::local::is_pipe_name(&name) => {
                PathBuf::from(name)
            }
            Some(path) => os.absolute(Path::new(&path)),
            None => os.join(&state_dir, SOCKET_NAME),
        };
        check_socket_path(&socket, os)?;

        let binary = match var(ENV_BIN) {
            Some(path) => os.absolute(Path::new(&path)),
            // Without the executable's directory the launcher reports the binary as missing.
            None => os.join(
                env.exe_dir.as_deref().unwrap_or(Path::new("")),
                &sidecar_name(os),
            ),
        };
        Ok(EngineConfig {
            may_start: !env.debug_build || data_dir.is_some(),
            data_dir,
            state_dir,
            socket,
            listen: var(ENV_LISTEN),
            binary,
        })
    }
}

/// Fails, saying so, when `path` does not fit in a Unix socket's address on `os` (the system's own error is only
/// «invalid argument»). Any path fits on Windows.
pub fn check_socket_path(path: &Path, os: Os) -> Result<(), ConfigError> {
    let len = path.as_os_str().len();
    let Some(max) = max_socket_path(os) else {
        return Ok(());
    };
    if len > max {
        return Err(ConfigError::SocketTooLong {
            len,
            max,
            path: path.display().to_string(),
        });
    }
    Ok(())
}

/// The engine's default state directory (`platform.DefaultDirs` in the engine; `assets/engine-paths`).
fn default_state_dir(
    os: Os,
    env: &Environment<'_>,
    var: &dyn Fn(&str) -> Option<String>,
) -> Result<PathBuf, ConfigError> {
    let home = || env.home.as_deref().ok_or(ConfigError::NoHome);
    Ok(match os {
        Os::Macos => os.join(home()?, "Library/Application Support/KoeCode/engine"),
        Os::Linux => {
            let home = home()?;
            // The XDG spec ignores relative values.
            let base = var("XDG_STATE_HOME")
                .map(PathBuf::from)
                .filter(|path| os.is_absolute(path))
                .unwrap_or_else(|| os.join(home, ".local/state"));
            os.join(&base, "koecode")
        }
        Os::Windows => {
            // Local, not Roaming: the keys and the identity must not travel with the user's profile.
            let local = env
                .local_app_data
                .as_deref()
                .ok_or(ConfigError::NoLocalAppData)?;
            os.join(&os.join(local, "KoeCode"), "engine")
        }
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::HashMap;

    fn resolve(
        vars: &[(&str, &str)],
        os: Os,
        debug_build: bool,
    ) -> Result<EngineConfig, ConfigError> {
        let vars: HashMap<String, String> = vars
            .iter()
            .map(|(k, v)| (k.to_string(), v.to_string()))
            .collect();
        EngineConfig::resolve(&Environment {
            var: &|name| vars.get(name).cloned(),
            home: Some(PathBuf::from("/home/ana")),
            local_app_data: None,
            os: Some(os),
            exe_dir: Some(PathBuf::from("/opt/koecode")),
            debug_build,
        })
    }

    #[test]
    fn defaults_are_the_engines_own_on_each_system() {
        let linux = resolve(&[], Os::Linux, false).unwrap();
        assert_eq!(linux.data_dir, None);
        assert_eq!(
            linux.socket,
            PathBuf::from("/home/ana/.local/state/koecode/engine.sock")
        );
        assert_eq!(linux.listen, None);
        assert_eq!(linux.binary, PathBuf::from("/opt/koecode/koecode"));
        assert!(linux.may_start);

        let xdg = resolve(&[("XDG_STATE_HOME", "/var/state")], Os::Linux, false).unwrap();
        assert_eq!(xdg.socket, PathBuf::from("/var/state/koecode/engine.sock"));
        let relative = resolve(&[("XDG_STATE_HOME", "state")], Os::Linux, false).unwrap();
        assert_eq!(relative.socket, linux.socket);

        let mac = resolve(&[], Os::Macos, false).unwrap();
        assert_eq!(
            mac.socket,
            PathBuf::from("/home/ana/Library/Application Support/KoeCode/engine/engine.sock")
        );
    }

    #[test]
    fn the_variables_move_everything() {
        let config = resolve(
            &[
                (ENV_DATA_DIR, "/tmp/koe-dev/data"),
                (ENV_SOCKET, "/tmp/koe-dev/e.sock"),
                (ENV_LISTEN, "127.0.0.1:9911"),
                (ENV_BIN, "/tmp/koe-dev/koecode"),
            ],
            Os::Macos,
            true,
        )
        .unwrap();
        assert_eq!(
            config,
            EngineConfig {
                data_dir: Some(PathBuf::from("/tmp/koe-dev/data")),
                state_dir: PathBuf::from("/tmp/koe-dev/data"),
                socket: PathBuf::from("/tmp/koe-dev/e.sock"),
                listen: Some("127.0.0.1:9911".to_owned()),
                binary: PathBuf::from("/tmp/koe-dev/koecode"),
                may_start: true,
            }
        );
        // An absolute path is taken as written, on every system and from any system: these rules are the target
        // system's (Os), and the host's own `std::path::absolute` would read another system's path by its own. Its
        // spelling reaches the engine as it is; a socket's length is counted as written.
        let config = resolve(
            &[
                (ENV_DATA_DIR, "/tmp//koe-dev/./data"),
                (ENV_SOCKET, "/tmp//koe-dev/./e.sock"),
            ],
            Os::Linux,
            true,
        )
        .unwrap();
        assert_eq!(config.data_dir, Some(PathBuf::from("/tmp//koe-dev/./data")));
        assert_eq!(config.socket, PathBuf::from("/tmp//koe-dev/./e.sock"));
        // Without its own socket, the one of the data directory.
        let config = resolve(&[(ENV_DATA_DIR, "/tmp/koe-dev/data")], Os::Macos, true).unwrap();
        assert_eq!(
            config.socket,
            PathBuf::from("/tmp/koe-dev/data/engine.sock")
        );
    }

    #[test]
    fn a_debug_build_only_adopts_without_a_data_dir() {
        assert!(!resolve(&[], Os::Macos, true).unwrap().may_start);
        // A socket alone does not make it safe: the engine would still use the user's data.
        assert!(
            !resolve(&[(ENV_SOCKET, "/tmp/e.sock")], Os::Macos, true)
                .unwrap()
                .may_start
        );
        assert!(
            resolve(&[(ENV_DATA_DIR, "/tmp/d")], Os::Macos, true)
                .unwrap()
                .may_start
        );
        assert!(resolve(&[], Os::Macos, false).unwrap().may_start);
    }

    #[test]
    fn each_systems_path_rules_hold_on_any_system() {
        assert!(Os::Linux.is_absolute(Path::new("/var/state")));
        assert!(!Os::Linux.is_absolute(Path::new("state")));
        assert!(Os::Windows.is_absolute(Path::new(r"C:\Users\ana")));
        assert!(Os::Windows.is_absolute(Path::new(r"\\server\share\koecode")));
        assert!(!Os::Windows.is_absolute(Path::new(r"\koecode")));
        assert!(!Os::Windows.is_absolute(Path::new("/var/state")));
        assert_eq!(
            Os::Linux.join(Path::new("/home/ana/"), ".local/state"),
            PathBuf::from("/home/ana/.local/state")
        );
        assert_eq!(
            Os::Windows.join(Path::new(r"C:\"), "KoeCode"),
            PathBuf::from(r"C:\KoeCode")
        );
        assert_eq!(
            Os::Windows.join(Path::new(""), "koecode.exe"),
            PathBuf::from("koecode.exe")
        );
    }

    #[test]
    fn a_socket_that_does_not_fit_is_an_error_that_says_so() {
        let fits = format!("/{}", "s".repeat(102));
        let long = format!("/{}", "s".repeat(103));
        assert!(resolve(&[(ENV_SOCKET, &fits)], Os::Macos, false).is_ok());
        let error = resolve(&[(ENV_SOCKET, &long)], Os::Macos, false).unwrap_err();
        assert_eq!(
            error,
            ConfigError::SocketTooLong {
                len: 104,
                max: 103,
                path: long.clone()
            }
        );
        assert_eq!(error.kind(), "socket_too_long");
        assert!(error.to_string().contains("104 bytes"));
        assert!(error.to_string().contains("KOE_ENGINE_SOCKET"));
        // Linux allows four more.
        assert!(resolve(&[(ENV_SOCKET, &long)], Os::Linux, false).is_ok());
        let longer = format!("/{}", "s".repeat(107));
        assert!(resolve(&[(ENV_SOCKET, &longer)], Os::Linux, false).is_err());
        // Also the default one of a long data directory.
        let dir = format!("/{}", "d".repeat(100));
        assert!(resolve(&[(ENV_DATA_DIR, &dir)], Os::Macos, false).is_err());
    }

    /// `assets/engine-paths/cases.json`, where it is: the engine's own folders and socket on each system.
    #[test]
    fn engine_paths() {
        let path = concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../assets/engine-paths/cases.json"
        );
        let table: serde_json::Value =
            serde_json::from_str(&std::fs::read_to_string(path).unwrap()).unwrap();
        let cases = table["dirs"].as_array().unwrap();
        assert_eq!(cases.len(), 6);
        for case in cases {
            let os = match case["system"].as_str().unwrap() {
                "macos" => Os::Macos,
                "linux" => Os::Linux,
                "windows" => Os::Windows,
                other => panic!("unknown system {other}"),
            };
            let vars: HashMap<String, String> = case["env"]
                .as_object()
                .map(|env| {
                    env.iter()
                        .map(|(k, v)| (k.clone(), v.as_str().unwrap().to_owned()))
                        .collect()
                })
                .unwrap_or_default();
            let text = |key: &str| case[key].as_str().map(PathBuf::from);
            let config = EngineConfig::resolve(&Environment {
                var: &|name| vars.get(name).cloned(),
                home: text("home"),
                local_app_data: text("localAppData"),
                os: Some(os),
                exe_dir: None,
                debug_build: false,
            })
            .unwrap();
            assert_eq!(Some(config.state_dir), text("state"), "{case}");
            assert_eq!(Some(config.socket), text("socket"), "{case}");
        }
    }

    #[test]
    fn windows_takes_the_local_application_data_and_any_socket_length() {
        let windows = |vars: &[(&str, &str)], local: Option<&str>| {
            let vars: HashMap<String, String> = vars
                .iter()
                .map(|(k, v)| (k.to_string(), v.to_string()))
                .collect();
            EngineConfig::resolve(&Environment {
                var: &|name| vars.get(name).cloned(),
                home: None,
                local_app_data: local.map(PathBuf::from),
                os: Some(Os::Windows),
                exe_dir: Some(PathBuf::from(r"C:\Program Files\KoeCode")),
                debug_build: false,
            })
        };
        let config = windows(&[], Some(r"C:\Users\ana\AppData\Local\")).unwrap();
        assert_eq!(
            config.socket,
            PathBuf::from(r"C:\Users\ana\AppData\Local\KoeCode\engine\engine.sock")
        );
        assert_eq!(
            config.binary,
            PathBuf::from(r"C:\Program Files\KoeCode\koecode.exe")
        );
        let error = windows(&[], None).unwrap_err();
        assert_eq!(error, ConfigError::NoLocalAppData);
        assert_eq!(error.kind(), "no_data_dir");
        // A pipe's name is taken as it is, and no length is too long.
        let pipe = windows(&[(ENV_SOCKET, r"\\.\pipe\koecode-dev")], None).unwrap_err();
        assert_eq!(pipe, ConfigError::NoLocalAppData);
        let config = windows(
            &[(ENV_SOCKET, r"\\.\pipe\koecode-dev")],
            Some(r"C:\Users\ana\AppData\Local"),
        )
        .unwrap();
        assert_eq!(config.socket, PathBuf::from(r"\\.\pipe\koecode-dev"));
        let long = format!(r"C:\{}\engine.sock", "d".repeat(300));
        assert!(check_socket_path(Path::new(&long), Os::Windows).is_ok());
    }

    #[test]
    fn no_system_or_no_home_is_an_error() {
        let none = EngineConfig::resolve(&Environment {
            var: &|_| None,
            home: None,
            local_app_data: None,
            os: Some(Os::Linux),
            exe_dir: None,
            debug_build: false,
        });
        assert_eq!(none, Err(ConfigError::NoHome));
        let windows = EngineConfig::resolve(&Environment {
            var: &|_| None,
            home: None,
            local_app_data: None,
            os: None,
            exe_dir: None,
            debug_build: false,
        });
        assert_eq!(windows, Err(ConfigError::UnsupportedSystem));
    }
}
