//! Files and folders for the user only: on Unix a file is `0600` and a folder `0700`; elsewhere the system's
//! defaults (the user's own profile). The one implementation the app's files, the client identity, the engines'
//! identity fallback and the engine's log share.

use std::fs;
use std::io::{self, Write};
use std::path::{Path, PathBuf};

/// The suffix of a file being written; renamed onto the real one when complete.
pub const PART_SUFFIX: &str = ".part";

/// Replaces `path` with `bytes` atomically: written to `<path>.part` for the user only, flushed, then renamed onto
/// it. A reader sees the old file or the new one, never half of it. Creates its folders (with the system's mode: the
/// caller makes them private with [`create_private_dir`] when they must be). A failed write leaves no `.part`.
pub fn write_private_atomic(path: &Path, bytes: &[u8]) -> io::Result<()> {
    if let Some(parent) = path.parent().filter(|p| !p.as_os_str().is_empty()) {
        fs::create_dir_all(parent)?;
    }
    let part = with_suffix(path, PART_SUFFIX);
    let written = (|| {
        let mut out = create_private(&part)?;
        out.write_all(bytes)?;
        out.sync_all()?;
        fs::rename(&part, path)
    })();
    if written.is_err() {
        let _ = fs::remove_file(&part);
    }
    written
}

/// Opens `path` to append, created for the user only, and its folders, created `0700` (an existing folder keeps
/// its mode).
pub fn open_private_append(path: &Path) -> io::Result<fs::File> {
    let mut options = fs::OpenOptions::new();
    options.create(true).append(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::{DirBuilderExt as _, OpenOptionsExt as _};
        if let Some(dir) = path.parent().filter(|p| !p.as_os_str().is_empty()) {
            fs::DirBuilder::new()
                .recursive(true)
                .mode(0o700)
                .create(dir)?;
        }
        options.mode(0o600);
    }
    #[cfg(not(unix))]
    if let Some(dir) = path.parent().filter(|p| !p.as_os_str().is_empty()) {
        fs::create_dir_all(dir)?;
    }
    options.open(path)
}

/// The folder, created if needed, readable only by the user (`0700`, set again on an existing one).
pub fn create_private_dir(dir: &Path) -> io::Result<()> {
    fs::create_dir_all(dir)?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt as _;
        fs::set_permissions(dir, fs::Permissions::from_mode(0o700))?;
    }
    Ok(())
}

/// Makes an existing file readable and writable by the user only (`0600`).
pub fn set_private(path: &Path) -> io::Result<()> {
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt as _;
        fs::set_permissions(path, fs::Permissions::from_mode(0o600))?;
    }
    #[cfg(not(unix))]
    let _ = path;
    Ok(())
}

/// Creates (or truncates) `file` for the user only. A `.part` left by an older version keeps its mode when
/// truncated, so it is set again.
fn create_private(file: &Path) -> io::Result<fs::File> {
    let mut options = fs::OpenOptions::new();
    options.write(true).create(true).truncate(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::{OpenOptionsExt as _, PermissionsExt as _};
        options.mode(0o600);
        let out = options.open(file)?;
        out.set_permissions(fs::Permissions::from_mode(0o600))?;
        Ok(out)
    }
    #[cfg(not(unix))]
    {
        options.open(file)
    }
}

/// `file` with `suffix` added to its whole name (`a.json` → `a.json.part`).
pub(crate) fn with_suffix(file: &Path, suffix: &str) -> PathBuf {
    let mut name = file.as_os_str().to_owned();
    name.push(suffix);
    PathBuf::from(name)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn temp(name: &str) -> PathBuf {
        let dir = std::env::temp_dir().join(format!("koe-private-{name}-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        dir
    }

    #[test]
    fn writes_atomically_creating_the_folders_and_leaving_no_part() {
        let dir = temp("write");
        let file = dir.join("a/b/secret.json");
        write_private_atomic(&file, b"one").unwrap();
        write_private_atomic(&file, b"two").unwrap();
        assert_eq!(fs::read(&file).unwrap(), b"two");
        assert!(!with_suffix(&file, PART_SUFFIX).exists());
        fs::remove_dir_all(&dir).unwrap();
    }

    #[cfg(unix)]
    #[test]
    fn files_are_0600_even_over_an_old_part_and_folders_0700() {
        use std::os::unix::fs::PermissionsExt as _;
        let dir = temp("modes");
        create_private_dir(&dir).unwrap();
        assert_eq!(
            fs::metadata(&dir).unwrap().permissions().mode() & 0o777,
            0o700
        );
        let file = dir.join("secret.json");
        let part = with_suffix(&file, PART_SUFFIX);
        fs::write(&part, b"left").unwrap();
        fs::set_permissions(&part, fs::Permissions::from_mode(0o644)).unwrap();
        write_private_atomic(&file, b"new").unwrap();
        assert_eq!(
            fs::metadata(&file).unwrap().permissions().mode() & 0o777,
            0o600
        );

        let log = dir.join("logs/engine.log");
        let mut out = open_private_append(&log).unwrap();
        out.write_all(b"a").unwrap();
        drop(out);
        open_private_append(&log).unwrap().write_all(b"b").unwrap();
        assert_eq!(fs::read(&log).unwrap(), b"ab");
        assert_eq!(
            fs::metadata(&log).unwrap().permissions().mode() & 0o777,
            0o600
        );
        assert_eq!(
            fs::metadata(log.parent().unwrap())
                .unwrap()
                .permissions()
                .mode()
                & 0o777,
            0o700
        );

        let shared = dir.join("shared");
        fs::write(&shared, b"x").unwrap();
        fs::set_permissions(&shared, fs::Permissions::from_mode(0o644)).unwrap();
        set_private(&shared).unwrap();
        assert_eq!(
            fs::metadata(&shared).unwrap().permissions().mode() & 0o777,
            0o600
        );
        fs::remove_dir_all(&dir).unwrap();
    }
}
