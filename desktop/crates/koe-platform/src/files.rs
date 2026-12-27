//! The app's own files: everything the app keeps (`engines.json`, `store/<feature>.json`, the projects'
//! pictures…) lives under one directory, and a path from the page can never leave it.

use std::fs;
use std::io;
use std::path::{Component, Path, PathBuf};

use crate::private::{with_suffix, write_private_atomic};

/// The suffix of a file moved aside because it could not be read.
pub const CORRUPT_SUFFIX: &str = ".corrupt";

#[derive(Debug, thiserror::Error)]
pub enum FilesError {
    /// The path is empty, absolute, or goes up (`..`): not one of the app's files.
    #[error("not a path of the app's files: {0:?}")]
    BadPath(String),
    #[error("{0}")]
    Io(#[from] io::Error),
}

impl FilesError {
    /// The kind the interface sees.
    pub fn kind(&self) -> &'static str {
        match self {
            FilesError::BadPath(_) => "bad_path",
            FilesError::Io(_) => "io",
        }
    }
}

/// The files under one directory of the app (its data, or its cache). Paths are relative, with `/`.
#[derive(Debug, Clone)]
pub struct AppFiles {
    root: PathBuf,
}

impl AppFiles {
    pub fn new(root: impl Into<PathBuf>) -> Self {
        Self { root: root.into() }
    }

    pub fn root(&self) -> &Path {
        &self.root
    }

    /// Where `path` is, when it is one of these files: relative, with no `..`, `.` or root in it.
    pub fn resolve(&self, path: &str) -> Result<PathBuf, FilesError> {
        let relative = Path::new(path);
        let normal = !path.is_empty()
            && !path.contains('\\')
            && relative
                .components()
                .all(|component| matches!(component, Component::Normal(_)));
        if !normal {
            return Err(FilesError::BadPath(path.to_owned()));
        }
        Ok(self.root.join(relative))
    }

    /// The file's bytes; `None` when it does not exist.
    pub fn read(&self, path: &str) -> Result<Option<Vec<u8>>, FilesError> {
        let file = self.resolve(path)?;
        match fs::read(&file) {
            Ok(bytes) => Ok(Some(bytes)),
            Err(e) if e.kind() == io::ErrorKind::NotFound => Ok(None),
            Err(e) => Err(e.into()),
        }
    }

    /// Replaces the file with `bytes` atomically: written to `<path>.part`, flushed, then renamed onto it. A reader
    /// sees the old file or the new one, never half of it. Creates its folders. On Unix the file is readable and
    /// writable by its owner only (0600): some hold secrets (the paired engines' remote access addresses).
    pub fn write(&self, path: &str, bytes: &[u8]) -> Result<(), FilesError> {
        let file = self.resolve(path)?;
        Ok(write_private_atomic(&file, bytes)?)
    }

    /// Moves the file aside to `<path>.corrupt` (replacing an older one), so that it is neither read again nor
    /// overwritten. False when there was no file.
    pub fn set_aside(&self, path: &str) -> Result<bool, FilesError> {
        let file = self.resolve(path)?;
        match fs::rename(&file, with_suffix(&file, CORRUPT_SUFFIX)) {
            Ok(()) => Ok(true),
            Err(e) if e.kind() == io::ErrorKind::NotFound => Ok(false),
            Err(e) => Err(e.into()),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn files() -> (tempfile::TempDir, AppFiles) {
        let dir = tempfile::tempdir().unwrap();
        let files = AppFiles::new(dir.path().join("data"));
        (dir, files)
    }

    #[test]
    fn a_missing_file_reads_as_none() {
        let (_dir, files) = files();
        assert_eq!(files.read("engines.json").unwrap(), None);
    }

    #[test]
    fn writing_creates_the_folders_and_replaces_the_file_leaving_no_part() {
        let (_dir, files) = files();
        files.write("store/shell.json", b"{}").unwrap();
        files.write("store/shell.json", b"{\"a\":1}").unwrap();
        assert_eq!(
            files.read("store/shell.json").unwrap().as_deref(),
            Some(&b"{\"a\":1}"[..])
        );
        let names: Vec<_> = fs::read_dir(files.root().join("store"))
            .unwrap()
            .map(|e| e.unwrap().file_name().into_string().unwrap())
            .collect();
        assert_eq!(names, vec!["shell.json".to_owned()]);
    }

    #[cfg(unix)]
    #[test]
    fn files_are_written_for_their_owner_only() {
        use std::os::unix::fs::PermissionsExt;
        let (_dir, files) = files();
        files.write("engines.json", b"{}").unwrap();
        let mode = |path: &str| {
            fs::metadata(files.resolve(path).unwrap())
                .unwrap()
                .permissions()
                .mode()
                & 0o777
        };
        assert_eq!(mode("engines.json"), 0o600);
        // A file from before, readable by others, is replaced by one that is not.
        let old = files.resolve("store/engines.json").unwrap();
        fs::create_dir_all(old.parent().unwrap()).unwrap();
        fs::write(&old, b"[]").unwrap();
        fs::set_permissions(&old, fs::Permissions::from_mode(0o644)).unwrap();
        files.write("store/engines.json", b"[1]").unwrap();
        assert_eq!(mode("store/engines.json"), 0o600);
    }

    #[test]
    fn a_file_set_aside_is_not_read_again_and_keeps_its_bytes() {
        let (_dir, files) = files();
        files.write("engines.json", b"not json").unwrap();
        assert!(files.set_aside("engines.json").unwrap());
        assert_eq!(files.read("engines.json").unwrap(), None);
        assert_eq!(
            files.read("engines.json.corrupt").unwrap().as_deref(),
            Some(&b"not json"[..])
        );
        assert!(!files.set_aside("engines.json").unwrap());
    }

    #[test]
    fn paths_that_leave_the_directory_are_refused() {
        let (_dir, files) = files();
        for path in [
            "",
            "../x",
            "a/../../x",
            "/etc/passwd",
            "./x",
            "a//b/..",
            "a\\..\\x",
        ] {
            assert!(
                matches!(files.resolve(path), Err(FilesError::BadPath(_))),
                "{path:?} was accepted"
            );
            assert!(files.write(path, b"x").is_err(), "{path:?} was written");
        }
        assert!(files.resolve("project-images/abc").is_ok());
    }
}
