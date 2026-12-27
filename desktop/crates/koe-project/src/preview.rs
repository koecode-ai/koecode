//! The Files tab's previews: the files its viewer has open, and the folder of the copies of a remote engine's files.
//!
//! A remote engine's file reaches the viewer as a copy in this computer's cache, written chunk by chunk as the
//! chunks arrive ([`Previews::create`], [`Previews::append`]); nothing here ever holds a whole file in memory. Each
//! copy has a folder of its own (`<copies>/<id>/<name>`, with the file's own name, so two files of the same name do
//! not meet), and becomes read only when it is complete ([`Previews::finish`]), so the app that opens it does not
//! let the user believe they save into the project.
//!
//! The own engine's files are on this disk: the viewer shows them where they are ([`Previews::allow`]), and the
//! window gets to read only the files the viewer has open, never the disk.
//!
//! Every open file has a random id; the viewer reads it by ranges ([`Previews::read`]) or loads it through the
//! plugin's `koe-preview` scheme ([`Previews::serve`]). A copy is removed when its tab closes ([`Previews::remove`]),
//! and the whole folder when the app starts and when it exits ([`Previews::clear`]); a copy another app still holds
//! open (Windows) is left for the next of those.

use std::collections::HashMap;
use std::fs::{File, OpenOptions};
use std::io::{Read, Seek, SeekFrom, Write};
use std::path::{Component, Path, PathBuf};
use std::sync::Mutex;

use serde::Serialize;

/// The folder of the copies, in the app's cache folder.
pub const COPIES_DIR: &str = "previews";

/// The most bytes one read gives: pdf.js asks small ranges, and the media elements ask open ranges (`bytes=N-`).
pub const MAX_READ: u64 = 2 * 1024 * 1024;

/// Why a preview command failed: `{ kind, message }` for the interface.
#[derive(Debug, thiserror::Error, Serialize, PartialEq, Eq)]
#[serde(tag = "kind", content = "message", rename_all = "snake_case")]
pub enum PreviewError {
    /// The name is not a single file name.
    #[error("not a file name: {0}")]
    BadName(String),
    /// The path is not an absolute path to a regular file.
    #[error("not a file: {0}")]
    NotFile(String),
    /// No open preview has this id.
    #[error("no preview {0}")]
    Unknown(String),
    /// A chunk that does not go at the end of the copy, or a copy that is already complete.
    #[error("chunk out of place: {0}")]
    OutOfPlace(String),
    /// The disk refused (no space, no permission…).
    #[error("{0}")]
    Disk(String),
}

fn disk(e: std::io::Error) -> PreviewError {
    PreviewError::Disk(e.to_string())
}

/// A copy just made: its id, and where it is.
#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct Created {
    pub id: String,
    pub path: String,
}

/// An open file of the viewer.
#[derive(Debug)]
struct Entry {
    path: PathBuf,
    mime: String,
    /// A copy of ours (removed with it), with its file while it is being written; `None` for an own engine's file.
    copy: Option<Copy>,
}

#[derive(Debug)]
struct Copy {
    /// Open for appending until [`Previews::finish`].
    writing: Option<File>,
    written: u64,
}

/// A range of an open file: its bytes and the file's size.
#[derive(Debug, PartialEq, Eq)]
pub struct Range {
    pub start: u64,
    pub bytes: Vec<u8>,
    pub size: u64,
}

/// What `serve` answers.
#[derive(Debug, PartialEq, Eq)]
pub enum Served {
    /// The whole file (a request without `Range`).
    Whole { bytes: Vec<u8>, mime: String },
    /// A part (`206`), `bytes` from `start` of a file of `size`.
    Part {
        start: u64,
        bytes: Vec<u8>,
        size: u64,
        mime: String,
    },
    /// A range the file does not have (`416`).
    Unsatisfiable { size: u64 },
    /// No open file has this id, or it is still being written (`404`).
    NotFound,
}

/// The viewer's open files and the folder of the copies.
#[derive(Debug)]
pub struct Previews {
    copies: PathBuf,
    open: Mutex<HashMap<String, Entry>>,
}

impl Previews {
    /// The previews whose copies go in `copies` (made when the first copy is).
    pub fn new(copies: PathBuf) -> Self {
        Previews {
            copies,
            open: Mutex::new(HashMap::new()),
        }
    }

    /// The folder of the copies.
    pub fn copies(&self) -> &Path {
        &self.copies
    }

    /// A new empty copy named `name` (a single file name), open for its chunks, with the MIME type it is served
    /// with.
    pub fn create(&self, name: &str, mime: &str) -> Result<Created, PreviewError> {
        if !is_file_name(name) {
            return Err(PreviewError::BadName(name.to_owned()));
        }
        let id = new_id();
        let folder = self.copies.join(&id);
        std::fs::create_dir_all(&folder).map_err(disk)?;
        let path = folder.join(name);
        let file = OpenOptions::new()
            .write(true)
            .create_new(true)
            .open(&path)
            .map_err(|e| {
                let _ = std::fs::remove_dir_all(&folder);
                disk(e)
            })?;
        let created = Created {
            id: id.clone(),
            path: path.to_string_lossy().into_owned(),
        };
        self.lock().insert(
            id,
            Entry {
                path,
                mime: mime.to_owned(),
                copy: Some(Copy {
                    writing: Some(file),
                    written: 0,
                }),
            },
        );
        Ok(created)
    }

    /// Writes `bytes` at `offset` of the copy `id`, which must be where the copy ends: the chunks go in order, each
    /// one to the disk as it comes.
    pub fn append(&self, id: &str, offset: u64, bytes: &[u8]) -> Result<u64, PreviewError> {
        let mut open = self.lock();
        let entry = open
            .get_mut(id)
            .ok_or_else(|| PreviewError::Unknown(id.to_owned()))?;
        let copy = entry
            .copy
            .as_mut()
            .ok_or_else(|| PreviewError::OutOfPlace(id.to_owned()))?;
        let file = copy
            .writing
            .as_mut()
            .ok_or_else(|| PreviewError::OutOfPlace(id.to_owned()))?;
        if offset != copy.written {
            return Err(PreviewError::OutOfPlace(format!(
                "{id}: at {offset}, the copy has {}",
                copy.written
            )));
        }
        file.write_all(bytes).map_err(disk)?;
        copy.written += bytes.len() as u64;
        Ok(copy.written)
    }

    /// The copy `id` is complete: its file is flushed, closed and made read only, and the viewer may read it.
    pub fn finish(&self, id: &str) -> Result<Created, PreviewError> {
        let mut open = self.lock();
        let entry = open
            .get_mut(id)
            .ok_or_else(|| PreviewError::Unknown(id.to_owned()))?;
        let copy = entry
            .copy
            .as_mut()
            .ok_or_else(|| PreviewError::OutOfPlace(id.to_owned()))?;
        let file = copy
            .writing
            .take()
            .ok_or_else(|| PreviewError::OutOfPlace(id.to_owned()))?;
        file.sync_all().map_err(disk)?;
        drop(file);
        set_read_only(&entry.path, true).map_err(disk)?;
        Ok(Created {
            id: id.to_owned(),
            path: entry.path.to_string_lossy().into_owned(),
        })
    }

    /// Lets the viewer read the own engine's file at `path` (absolute, a regular file), where it is: no copy.
    pub fn allow(&self, path: &str, mime: &str) -> Result<String, PreviewError> {
        let target = Path::new(path);
        let regular = std::fs::metadata(target)
            .map(|m| m.is_file())
            .unwrap_or(false);
        if !target.is_absolute() || !regular {
            return Err(PreviewError::NotFile(path.to_owned()));
        }
        let id = new_id();
        self.lock().insert(
            id.clone(),
            Entry {
                path: target.to_path_buf(),
                mime: mime.to_owned(),
                copy: None,
            },
        );
        Ok(id)
    }

    /// Forgets the open file `id` and removes it if it is a copy (complete or not). A copy the disk does not let go
    /// (another app has it open) stays for [`Previews::clear`]. Nothing when there is no such id.
    pub fn remove(&self, id: &str) {
        let entry = self.lock().remove(id);
        if let Some(Entry {
            path,
            copy: Some(copy),
            ..
        }) = entry
        {
            drop(copy);
            remove_copy(&path);
        }
    }

    /// Up to `length` bytes (and never more than [`MAX_READ`]) of the complete file `id` from `offset`.
    pub fn read(&self, id: &str, offset: u64, length: u64) -> Result<Range, PreviewError> {
        let path = self.readable(id)?.0;
        let mut file = File::open(&path).map_err(disk)?;
        let size = file.metadata().map_err(disk)?.len();
        let start = offset.min(size);
        let length = length.min(MAX_READ).min(size - start);
        file.seek(SeekFrom::Start(start)).map_err(disk)?;
        let mut bytes = Vec::with_capacity(length as usize);
        file.take(length).read_to_end(&mut bytes).map_err(disk)?;
        Ok(Range { start, bytes, size })
    }

    /// The answer to the scheme's request for `id` with this `Range` header (or none).
    pub fn serve(&self, id: &str, range: Option<&str>) -> Served {
        let Ok((path, mime)) = self.readable(id) else {
            return Served::NotFound;
        };
        let Ok(mut file) = File::open(&path) else {
            return Served::NotFound;
        };
        let size = file.metadata().map(|m| m.len()).unwrap_or(0);
        // Only an image is served whole, because `<img>` asks for its whole file and the webview decodes it whole
        // anyway. Anything else without `Range` gets its first part, as `bytes=0-` (a `206` that tells the media
        // elements they can ask by ranges), so the core never holds a whole video or audio (pdf.js reads by
        // `read`).
        let range = match range {
            Some(range) => range,
            None if mime.starts_with("image/") => {
                let mut bytes = Vec::new();
                return match file.read_to_end(&mut bytes) {
                    Ok(_) => Served::Whole { bytes, mime },
                    Err(_) => Served::NotFound,
                };
            }
            None => "bytes=0-",
        };
        let Some((start, end)) = parse_range(range, size) else {
            return Served::Unsatisfiable { size };
        };
        let length = (end - start + 1).min(MAX_READ);
        let mut bytes = Vec::with_capacity(length as usize);
        let read = file
            .seek(SeekFrom::Start(start))
            .and_then(|_| (&mut file).take(length).read_to_end(&mut bytes));
        match read {
            Ok(_) => Served::Part {
                start,
                bytes,
                size,
                mime,
            },
            Err(_) => Served::NotFound,
        }
    }

    /// Removes every copy (the open ones too) and forgets every open file: when the app starts and when it exits.
    /// What the disk does not let go stays for the next time.
    pub fn clear(&self) {
        self.lock().clear();
        let Ok(folders) = std::fs::read_dir(&self.copies) else {
            return;
        };
        for folder in folders.flatten() {
            let folder = folder.path();
            if let Ok(files) = std::fs::read_dir(&folder) {
                for file in files.flatten() {
                    let _ = set_read_only(&file.path(), false);
                }
            }
            let _ = std::fs::remove_dir_all(&folder);
        }
    }

    /// The path and type of the complete file `id`.
    fn readable(&self, id: &str) -> Result<(PathBuf, String), PreviewError> {
        let open = self.lock();
        let entry = open
            .get(id)
            .ok_or_else(|| PreviewError::Unknown(id.to_owned()))?;
        if entry.copy.as_ref().is_some_and(|c| c.writing.is_some()) {
            return Err(PreviewError::Unknown(id.to_owned()));
        }
        Ok((entry.path.clone(), entry.mime.clone()))
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, HashMap<String, Entry>> {
        self.open.lock().unwrap_or_else(|e| e.into_inner())
    }
}

/// Whether `name` is a single file name: no folder, no `.` or `..`, nothing that leaves the copy's folder.
pub fn is_file_name(name: &str) -> bool {
    let mut parts = Path::new(name).components();
    matches!((parts.next(), parts.next()), (Some(Component::Normal(part)), None) if part == name)
        && !name.contains(['/', '\\'])
}

/// The first and last byte a `Range` header (`bytes=a-b`, `bytes=a-`, `bytes=-n`) asks of a file of `size`, when it
/// has them. Only the first range of a list is taken.
pub fn parse_range(header: &str, size: u64) -> Option<(u64, u64)> {
    let spec = header.trim().strip_prefix("bytes=")?;
    let first = spec.split(',').next()?.trim();
    let (from, to) = first.split_once('-')?;
    let (from, to) = (from.trim(), to.trim());
    if size == 0 {
        return None;
    }
    let last = size - 1;
    if from.is_empty() {
        let suffix: u64 = to.parse().ok()?;
        if suffix == 0 {
            return None;
        }
        return Some((size.saturating_sub(suffix), last));
    }
    let start: u64 = from.parse().ok()?;
    if start > last {
        return None;
    }
    let end = if to.is_empty() {
        last
    } else {
        to.parse::<u64>().ok()?.min(last)
    };
    (end >= start).then_some((start, end))
}

/// A random id: 128 bits in hex, so a page of the Web tab cannot guess a preview's address.
fn new_id() -> String {
    let mut bytes = [0u8; 16];
    getrandom::fill(&mut bytes).expect("the system's random source");
    bytes.iter().map(|b| format!("{b:02x}")).collect()
}

fn set_read_only(path: &Path, read_only: bool) -> std::io::Result<()> {
    let mut permissions = std::fs::metadata(path)?.permissions();
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        permissions.set_mode(if read_only { 0o444 } else { 0o644 });
    }
    #[cfg(not(unix))]
    permissions.set_readonly(read_only);
    std::fs::set_permissions(path, permissions)
}

/// Removes the copy at `path` and its folder; on Windows a read only file is made writable first.
fn remove_copy(path: &Path) {
    let _ = set_read_only(path, false);
    if let Some(folder) = path.parent() {
        let _ = std::fs::remove_dir_all(folder);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_range_header_gives_its_first_and_last_byte() {
        assert_eq!(parse_range("bytes=0-", 10), Some((0, 9)));
        assert_eq!(parse_range("bytes=2-5", 10), Some((2, 5)));
        assert_eq!(parse_range("bytes=2-50", 10), Some((2, 9)));
        assert_eq!(parse_range("bytes=-3", 10), Some((7, 9)));
        assert_eq!(parse_range("bytes=-30", 10), Some((0, 9)));
        assert_eq!(parse_range("bytes=4-6, 8-9", 10), Some((4, 6)));
        assert_eq!(parse_range("bytes=10-", 10), None);
        assert_eq!(parse_range("bytes=5-2", 10), None);
        assert_eq!(parse_range("bytes=0-", 0), None);
        assert_eq!(parse_range("items=0-", 10), None);
        assert_eq!(parse_range("bytes=-0", 10), None);
    }

    #[test]
    fn a_name_is_a_single_file_name() {
        for good in ["informe.docx", "a b.pdf", ".hidden", "sin-extension"] {
            assert!(is_file_name(good), "{good}");
        }
        for bad in ["", ".", "..", "a/b.pdf", "../x", "/etc/passwd", "a\\b"] {
            assert!(!is_file_name(bad), "{bad}");
        }
    }

    #[test]
    fn ids_are_random() {
        let (a, b) = (new_id(), new_id());
        assert_eq!(a.len(), 32);
        assert_ne!(a, b);
    }
}
