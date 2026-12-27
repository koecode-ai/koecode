//! What this crate reads of the machine and of how the app was installed: the user's folders, whether it runs as
//! an AppImage, and the app's own executable. [`Host::current`] is the process's; the tests build their own.

use std::path::{Path, PathBuf};

/// The engine's stable copy for the AppImage, under the home directory: what the unit runs, never a file inside
/// the AppImage's mount (which goes away when the app closes, and changes with every run).
pub const STABLE_ENGINE_DIR: &str = ".local/lib/koecode";
/// The engine's file name in [`STABLE_ENGINE_DIR`].
pub const STABLE_ENGINE_NAME: &str = "koecode";
/// The engine's stable copy on Windows, under the user's local application data folder, beside the engine's own
/// state folder (`KoeCode\engine`): what the task runs. The installer cannot write over a `koecode.exe` that runs,
/// so the app's own engine is never run from the app's folder.
pub const WINDOWS_STABLE_ENGINE_DIR: [&str; 3] = ["KoeCode", "engine", "bin"];
/// The engine's file name in [`WINDOWS_STABLE_ENGINE_DIR`].
pub const WINDOWS_STABLE_ENGINE_NAME: &str = "koecode.exe";
/// The engine's user unit (the engine's `service.UnitName`).
pub const UNIT_NAME: &str = "koecode.service";
/// The app's autostart entry in `~/.config/autostart/`.
pub const AUTOSTART_NAME: &str = "koecode.desktop";

/// How the running app was installed.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Package {
    /// An AppImage: `file` is the `.AppImage` itself (`$APPIMAGE`), `mount` the folder it runs from (`$APPDIR`,
    /// when said).
    AppImage {
        file: PathBuf,
        mount: Option<PathBuf>,
    },
    /// Anything else: the `.deb`, or a build run from its folder. The engine is next to the app's executable,
    /// at a path that does not change between versions.
    Installed,
}

/// The facts of the machine this crate works with.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Host {
    /// Linux: the only system with a systemd user unit, linger and an XDG autostart entry.
    pub linux: bool,
    /// Windows: the autostart entry is a value of the user's `Run` key, and the engine's service is a scheduled task.
    pub windows: bool,
    pub home: Option<PathBuf>,
    /// The user's local application data folder (Windows' `FOLDERID_LocalAppData`); `None` elsewhere.
    pub local_app_data: Option<PathBuf>,
    /// `$XDG_CONFIG_HOME` when absolute (the spec ignores a relative one).
    pub config_home: Option<PathBuf>,
    /// The user's name (`$USER`), for `loginctl show-user`.
    pub user: Option<String>,
    pub package: Package,
    /// The app's executable.
    pub exe: Option<PathBuf>,
}

fn absolute_var(name: &str) -> Option<PathBuf> {
    std::env::var_os(name)
        .map(PathBuf::from)
        .filter(|path| path.is_absolute())
}

impl Host {
    /// This process's.
    pub fn current() -> Host {
        Host {
            linux: cfg!(target_os = "linux"),
            windows: cfg!(windows),
            home: absolute_var("HOME"),
            #[cfg(windows)]
            local_app_data: koe_platform::local::local_app_data(),
            #[cfg(not(windows))]
            local_app_data: None,
            config_home: absolute_var("XDG_CONFIG_HOME"),
            user: std::env::var("USER").ok().filter(|user| !user.is_empty()),
            package: match absolute_var("APPIMAGE") {
                Some(file) => Package::AppImage {
                    file,
                    mount: absolute_var("APPDIR"),
                },
                None => Package::Installed,
            },
            exe: std::env::current_exe().ok(),
        }
    }

    /// The user's configuration folder: `$XDG_CONFIG_HOME`, else `~/.config`.
    pub fn config_dir(&self) -> Option<PathBuf> {
        self.config_home
            .clone()
            .or_else(|| self.home.as_ref().map(|home| home.join(".config")))
    }

    /// Where the engine's user unit is (the engine's `systemd.Path`).
    pub fn unit_path(&self) -> Option<PathBuf> {
        self.config_dir()
            .map(|dir| dir.join("systemd/user").join(UNIT_NAME))
    }

    /// Whether the service runs a copy of the app's engine ([`stable_engine`](Host::stable_engine)) rather than the
    /// app's own file: always on Windows, and with the AppImage.
    pub fn copies_engine(&self) -> bool {
        self.windows || matches!(self.package, Package::AppImage { .. })
    }

    /// The stable copy of the engine: in the local application data folder on Windows, else under the home folder
    /// (the AppImage's).
    pub fn stable_engine(&self) -> Option<PathBuf> {
        if self.windows {
            let mut path = self.local_app_data.clone()?;
            path.extend(WINDOWS_STABLE_ENGINE_DIR);
            return Some(path.join(WINDOWS_STABLE_ENGINE_NAME));
        }
        self.home
            .as_ref()
            .map(|home| home.join(STABLE_ENGINE_DIR).join(STABLE_ENGINE_NAME))
    }

    /// The app's autostart entry.
    pub fn autostart_path(&self) -> Option<PathBuf> {
        self.config_dir()
            .map(|dir| dir.join("autostart").join(AUTOSTART_NAME))
    }

    /// What opens this app from outside: the `.AppImage` file (not its mount), else the app's executable.
    pub fn launch_target(&self) -> Option<PathBuf> {
        match &self.package {
            Package::AppImage { file, .. } => Some(file.clone()),
            Package::Installed => self.exe.clone(),
        }
    }

    /// Whether `path` is inside the AppImage's mount (gone, or another folder, on the next run).
    pub fn inside_mount(&self, path: &Path) -> bool {
        match &self.package {
            Package::AppImage {
                mount: Some(mount), ..
            } => path.starts_with(mount),
            _ => false,
        }
    }

    /// Whether `path` is inside this AppImage's mount or any AppImage's: a FUSE mount of the AppImage runtime
    /// (`/tmp/.mount_<name><random>`) or its extracted copy (`appimage_extracted_<hash>`, with
    /// `APPIMAGE_EXTRACT_AND_RUN`). An app restarted into a new version (an update) still has the old version's
    /// folders in its `PATH`, and they go away with it.
    pub fn inside_any_mount(&self, path: &Path) -> bool {
        self.inside_mount(path)
            || path.components().any(|part| {
                let name = part.as_os_str().to_string_lossy();
                name.starts_with(".mount_") || name.starts_with("appimage_extracted_")
            })
    }
}
