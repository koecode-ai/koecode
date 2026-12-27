//! One model on disk (Android's `ParakeetModelStore`, made generic: Parakeet and every TTS voice model):
//! downloaded on demand from its [`ModelArchive`]'s URL into the app's data, never half-installed:
//!
//! 1. the archive is downloaded to `<dir_name>.tar.bz2.part`, resuming with `Range` what is already there, with the
//!    progress in [`ModelStore::state`];
//! 2. its SHA-256 is checked (a mismatch deletes it);
//! 3. the model's files are unpacked into `<dir_name>.staging`, each checked against its size and SHA-256 (a model
//!    published as its only file, [`Packing::File`], is moved there as it is: its SHA-256 was the archive's);
//! 4. the staging folder is renamed to `<dir_name>` (atomic), and the archive deleted.
//!
//! Only a `<dir_name>` folder with every file at its size counts as installed, so a cut, a cancellation, a full disk
//! or a crash at any step leaves nothing taken for a model. [`ModelStore::cancel`] keeps the partial archive to
//! resume later; [`ModelStore::delete`] removes everything.
//!
//! The local development copy (the feasibility check's cache or `~/.cache/koecode-spike/models`) is a
//! folder with the files: when complete, it is used instead of downloading, and nothing here ever deletes it.
//!
//! Kotlin's coroutines become tokio: a download runs as a task of the runtime the store is given, cancelled through
//! a token that a blocked read also sees (the request is dropped at once, without waiting for the read timeout);
//! hashing and unpacking run on tokio's blocking threads and stop between two buffers.

use std::fs::{self, File};
use std::io::{self, BufReader, Read, Write};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use reqwest::header::{CONTENT_RANGE, RANGE};
use reqwest::StatusCode;
use serde_json::{json, Value};
use sha2::{Digest, Sha256};
use tokio::io::AsyncWriteExt;
use tokio::runtime::Handle;
use tokio::sync::watch;
use tokio_util::sync::CancellationToken;

use crate::catalog::{ModelArchive, ModelFile, Packing};
use crate::facts;
use crate::log::{NoLog, VoiceLog};

use super::http::SharedClient;

/// Where a model is, as the settings show it.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum ModelState {
    /// Not installed. `partial_bytes` of the archive are already here: [`ModelStore::download`] resumes.
    Absent {
        partial_bytes: u64,
    },
    Downloading {
        bytes: u64,
        total_bytes: u64,
    },
    /// Checking the archive's SHA-256 and unpacking it.
    Installing,
    /// Ready in `dir`; `is_local_override` when it is the development copy instead of a download.
    Installed {
        dir: PathBuf,
        is_local_override: bool,
    },
    /// The last download failed; `partial_bytes` of the archive are kept when it can resume.
    Failed {
        error: ModelError,
        detail: String,
        partial_bytes: u64,
    },
}

impl ModelState {
    /// The fraction downloaded, 0 to 1, while downloading.
    pub fn fraction(&self) -> f32 {
        match *self {
            ModelState::Downloading { bytes, total_bytes } if total_bytes > 0 => {
                (bytes as f64 / total_bytes as f64).clamp(0.0, 1.0) as f32
            }
            _ => 0.0,
        }
    }

    pub fn is_installed(&self) -> bool {
        matches!(self, ModelState::Installed { .. })
    }

    /// The state's name in the voice log and in [`ModelState::to_json`].
    pub fn kind(&self) -> &'static str {
        match self {
            ModelState::Absent { .. } => "absent",
            ModelState::Downloading { .. } => "downloading",
            ModelState::Installing => "installing",
            ModelState::Installed { .. } => "installed",
            ModelState::Failed { .. } => "failed",
        }
    }

    /// The shape the interface receives: `{"kind": "absent", "partialBytes": …}`,
    /// `{"kind": "downloading", "bytes": …, "totalBytes": …}`, `{"kind": "installing"}`,
    /// `{"kind": "installed", "dir": …, "localCopy": …}`, `{"kind": "failed", "error": <code>, "detail": …,
    /// "partialBytes": …}`. The detail is for the log, never shown as is.
    pub fn to_json(&self) -> Value {
        let kind = self.kind();
        match self {
            ModelState::Absent { partial_bytes } => {
                json!({"kind": kind, "partialBytes": partial_bytes})
            }
            ModelState::Downloading { bytes, total_bytes } => {
                json!({"kind": kind, "bytes": bytes, "totalBytes": total_bytes})
            }
            ModelState::Installing => json!({ "kind": kind }),
            ModelState::Installed {
                dir,
                is_local_override,
            } => {
                json!({"kind": kind, "dir": dir.to_string_lossy(), "localCopy": is_local_override})
            }
            ModelState::Failed {
                error,
                detail,
                partial_bytes,
            } => json!({
                "kind": kind,
                "error": error.code(),
                "detail": detail,
                "partialBytes": partial_bytes,
            }),
        }
    }
}

/// Why a download failed.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum ModelError {
    /// The connection failed or was cut, or the server answered with an error: retrying resumes.
    Network,
    /// The archive or a file in it is not the pinned one: it was deleted, retrying starts over.
    Checksum,
    /// The files could not be written.
    Storage,
    /// Not enough room for the archive and the installed files, or the disk filled up while writing. The partial
    /// archive is kept, so retrying once there is room resumes.
    DiskFull,
}

impl ModelError {
    /// The stable code the interface translates.
    pub fn code(self) -> &'static str {
        match self {
            ModelError::Network => "network",
            ModelError::Checksum => "checksum",
            ModelError::Storage => "storage",
            ModelError::DiskFull => "disk_full",
        }
    }

    /// The error of a failed write: [`ModelError::DiskFull`] when the disk or the quota is full.
    pub fn of_write(error: &io::Error) -> ModelError {
        let full = matches!(
            error.kind(),
            io::ErrorKind::StorageFull | io::ErrorKind::QuotaExceeded
        );
        #[cfg(unix)]
        let full = full || matches!(error.raw_os_error(), Some(libc::ENOSPC | libc::EDQUOT));
        if full {
            ModelError::DiskFull
        } else {
            ModelError::Storage
        }
    }
}

/// Why [`ModelStore::verified_dir`] gives no folder.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Unverified {
    NotInstalled,
    /// A file was not the pinned one: deleted when it was our download.
    Corrupt,
}

/// The space free for the app at a path, in bytes, or `None` when it cannot be known (the check is skipped).
pub type FreeSpace = Arc<dyn Fn(&Path) -> Option<u64> + Send + Sync>;

/// Told of every change of a store's state, from the thread that changed it.
pub type StateListener = Arc<dyn Fn(&ModelState) + Send + Sync>;

/// The space free for an unprivileged user on the file system of `path` (`statvfs`).
pub fn free_space(path: &Path) -> Option<u64> {
    #[cfg(unix)]
    {
        use std::ffi::CString;
        use std::os::unix::ffi::OsStrExt;
        let c_path = CString::new(path.as_os_str().as_bytes()).ok()?;
        // SAFETY: statvfs only writes into the zeroed struct it is given, and the path is a valid C string.
        let mut stat: libc::statvfs = unsafe { std::mem::zeroed() };
        if unsafe { libc::statvfs(c_path.as_ptr(), &mut stat) } != 0 {
            return None;
        }
        #[allow(clippy::unnecessary_cast)] // The field types differ between Linux and macOS.
        Some((stat.f_bavail as u64).saturating_mul(stat.f_frsize as u64))
    }
    #[cfg(not(unix))]
    {
        let _ = path;
        None
    }
}

/// How a store is set up beyond its folder and model.
pub struct StoreOptions {
    /// A folder with the model's files that takes the download's place when complete, never deleted.
    pub local_override: Option<PathBuf>,
    pub log: Arc<dyn VoiceLog>,
    /// How many downloaded bytes between two progress updates.
    pub progress_step_bytes: u64,
    pub free_space: FreeSpace,
    pub on_change: Option<StateListener>,
}

impl Default for StoreOptions {
    fn default() -> Self {
        Self {
            local_override: None,
            log: Arc::new(NoLog),
            progress_step_bytes: 1 << 20,
            free_space: Arc::new(free_space),
            on_change: None,
        }
    }
}

/// A download started with [`ModelStore::start`]: [`DownloadJob::join`] waits for its final state.
#[derive(Clone)]
pub struct DownloadJob {
    token: CancellationToken,
    done: watch::Receiver<Option<ModelState>>,
}

impl DownloadJob {
    /// Stops it; the partial archive stays, so the next download resumes.
    pub fn cancel(&self) {
        self.token.cancel();
    }

    pub fn is_finished(&self) -> bool {
        self.done.borrow().is_some()
    }

    /// The final state of the download (also in [`ModelStore::state`]).
    pub async fn join(&self) -> ModelState {
        let mut done = self.done.clone();
        let finished = done.wait_for(Option::is_some).await;
        match finished {
            Ok(state) => state
                .clone()
                .unwrap_or(ModelState::Absent { partial_bytes: 0 }),
            // The task was dropped with its runtime: nothing more will happen.
            Err(_) => ModelState::Absent { partial_bytes: 0 },
        }
    }
}

/// See the module. Cheap to clone: the clones share the model.
#[derive(Clone)]
pub struct ModelStore {
    inner: Arc<Inner>,
}

struct Inner {
    root: PathBuf,
    archive: ModelArchive,
    target: PathBuf,
    staging: PathBuf,
    part: PathBuf,
    local_override: Option<PathBuf>,
    http: SharedClient,
    runtime: Handle,
    log: Arc<dyn VoiceLog>,
    progress_step_bytes: u64,
    free_space: FreeSpace,
    on_change: Option<StateListener>,
    state: watch::Sender<ModelState>,
    /// One download or delete at a time.
    busy: tokio::sync::Mutex<()>,
    job: Mutex<Option<DownloadJob>>,
}

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

/// Why the steps of a download stopped.
enum Stop {
    Interrupted(String),
    Cancelled,
    Failed(ModelError, String),
}

impl Stop {
    fn write(error: io::Error) -> Stop {
        Stop::Failed(ModelError::of_write(&error), error.to_string())
    }
}

const BUFFER: usize = 1 << 16;
const MB: u64 = 1_000_000;

impl ModelStore {
    /// The store of `archive` in `root` (the app's voice models folder), downloading with `http` on `runtime`.
    pub fn new(
        root: impl Into<PathBuf>,
        archive: ModelArchive,
        http: SharedClient,
        runtime: Handle,
        options: StoreOptions,
    ) -> Self {
        let root = root.into();
        let target = root.join(archive.dir_name);
        let staging = root.join(format!("{}.staging", archive.dir_name));
        let part = root.join(match archive.packing {
            Packing::TarBz2 => format!("{}.tar.bz2.part", archive.dir_name),
            Packing::File => format!("{}.part", archive.dir_name),
        });
        let (state, _) = watch::channel(ModelState::Absent { partial_bytes: 0 });
        let inner = Arc::new(Inner {
            root,
            archive,
            target,
            staging,
            part,
            local_override: options.local_override,
            http,
            runtime,
            log: options.log,
            progress_step_bytes: options.progress_step_bytes.max(1),
            free_space: options.free_space,
            on_change: options.on_change,
            state,
            busy: tokio::sync::Mutex::new(()),
            job: Mutex::new(None),
        });
        inner.state.send_replace(inner.state_on_disk());
        Self { inner }
    }

    pub fn archive(&self) -> &ModelArchive {
        &self.inner.archive
    }

    /// Where the model is now.
    pub fn state(&self) -> ModelState {
        self.inner.state.borrow().clone()
    }

    /// Follows [`ModelStore::state`] (Kotlin's `StateFlow`).
    pub fn subscribe(&self) -> watch::Receiver<ModelState> {
        self.inner.state.subscribe()
    }

    /// The folder with the model's files when it is complete (the development copy first), or `None`. Cheap: sizes
    /// only.
    pub fn installed_dir(&self) -> Option<PathBuf> {
        self.inner.installed_dir()
    }

    /// Starts [`ModelStore::download`] in the background unless it is already running; [`ModelStore::cancel`] stops
    /// it.
    pub fn start(&self) -> DownloadJob {
        let mut current = lock(&self.inner.job);
        if let Some(job) = current.as_ref().filter(|j| !j.is_finished()) {
            return job.clone();
        }
        let token = CancellationToken::new();
        let (done_tx, done) = watch::channel(None);
        let job = DownloadJob {
            token: token.clone(),
            done,
        };
        let inner = self.inner.clone();
        self.inner.runtime.spawn(async move {
            let state = inner.download(&token).await;
            done_tx.send_replace(Some(state));
        });
        *current = Some(job.clone());
        job
    }

    /// Stops a download in progress; the partial archive stays, so the next one resumes.
    pub fn cancel(&self) {
        if let Some(job) = lock(&self.inner.job).as_ref() {
            job.cancel();
        }
    }

    /// Downloads, checks and installs the model unless it is installed (joining the download in progress, if any);
    /// returns the final state (also in [`ModelStore::state`]). A failure is a [`ModelState::Failed`]; a
    /// cancellation, an [`ModelState::Absent`] with the partial archive kept.
    pub async fn download(&self) -> ModelState {
        self.start().join().await
    }

    /// The installed folder, each file checked against its SHA-256 now, before a model is loaded from it (the
    /// installed check is only sizes). A file that is not the pinned one (truncated, replaced) is never handed out:
    /// our download is deleted, the state becomes absent and the log says `corrupt`; a development copy is left
    /// alone (it is not ours) but refused all the same.
    pub fn verified_dir(&self) -> Result<PathBuf, Unverified> {
        let inner = &self.inner;
        let dir = inner
            .local_override
            .as_ref()
            .filter(|d| inner.is_complete(d))
            .or_else(|| Some(&inner.target).filter(|d| d.is_dir()))
            .cloned()
            .ok_or(Unverified::NotInstalled)?;
        let bad = inner.archive.all_files().find(|f| {
            let digest = File::open(dir.join(f.name)).and_then(|mut file| {
                let mut hasher = Sha256::new();
                let size = io::copy(&mut file, &mut hasher)?;
                Ok((size, hex(&hasher.finalize())))
            });
            !matches!(digest, Ok((size, sha)) if size == f.size && sha == f.sha256)
        });
        let Some(bad) = bad else {
            return Ok(dir);
        };
        let ours = dir == inner.target;
        inner.log.log(
            "model",
            facts![
                ("id", inner.archive.id),
                ("outcome", "corrupt"),
                ("file", bad.name),
                ("deleted", ours)
            ],
        );
        if ours {
            remove_dir(&inner.target);
            inner.set(inner.state_on_disk());
        }
        Err(Unverified::Corrupt)
    }

    /// Removes the installed model and any partial download (never the development copy, which is not ours).
    pub async fn delete(&self) {
        let running = lock(&self.inner.job).clone();
        if let Some(job) = running {
            job.cancel();
            job.join().await;
        }
        let _busy = self.inner.busy.lock().await;
        let inner = self.inner.clone();
        let removed = tokio::task::spawn_blocking(move || {
            remove_dir(&inner.target);
            remove_dir(&inner.staging);
            remove_file(&inner.part);
        })
        .await;
        if let Err(e) = removed {
            self.inner.log.log(
                "model",
                facts![
                    ("id", self.inner.archive.id),
                    ("delete_failed", e.to_string())
                ],
            );
        }
        self.inner.set(self.inner.state_on_disk());
        self.inner.log.log(
            "model",
            facts![("id", self.inner.archive.id), ("outcome", "deleted")],
        );
    }
}

fn remove_dir(dir: &Path) {
    let _ = fs::remove_dir_all(dir);
}

fn remove_file(file: &Path) {
    let _ = fs::remove_file(file);
}

fn file_len(file: &Path) -> u64 {
    fs::metadata(file).map(|m| m.len()).unwrap_or(0)
}

impl Inner {
    fn set(&self, state: ModelState) {
        self.state.send_replace(state.clone());
        if let Some(listener) = &self.on_change {
            listener(&state);
        }
    }

    fn installed_dir(&self) -> Option<PathBuf> {
        self.local_override
            .as_ref()
            .filter(|d| self.is_complete(d))
            .or_else(|| Some(&self.target).filter(|d| self.is_complete(d)))
            .cloned()
    }

    fn installed_state(&self) -> Option<ModelState> {
        self.installed_dir().map(|dir| ModelState::Installed {
            is_local_override: Some(&dir) == self.local_override.as_ref(),
            dir,
        })
    }

    fn state_on_disk(&self) -> ModelState {
        self.installed_state().unwrap_or(ModelState::Absent {
            partial_bytes: file_len(&self.part),
        })
    }

    fn is_complete(&self, dir: &Path) -> bool {
        self.archive.all_files().all(|f| {
            fs::metadata(dir.join(f.name))
                .map(|m| m.is_file() && m.len() == f.size)
                .unwrap_or(false)
        })
    }

    async fn download(self: &Arc<Self>, token: &CancellationToken) -> ModelState {
        let _busy = self.busy.lock().await;
        if let Some(installed) = self.installed_state() {
            self.set(installed.clone());
            return installed;
        }
        let outcome = self.steps(token).await;
        // A staging folder is never left behind, whatever happened.
        let staging = self.staging.clone();
        let _ = tokio::task::spawn_blocking(move || remove_dir(&staging)).await;
        let result = match outcome {
            Ok(state) => state,
            Err(Stop::Cancelled) => {
                let partial = file_len(&self.part);
                let state = ModelState::Absent {
                    partial_bytes: partial,
                };
                self.set(state.clone());
                self.log.log(
                    "model",
                    facts![
                        ("id", self.archive.id),
                        ("outcome", "cancelled"),
                        ("partial_bytes", partial)
                    ],
                );
                return state;
            }
            Err(Stop::Interrupted(detail)) => ModelState::Failed {
                error: ModelError::Network,
                detail,
                partial_bytes: file_len(&self.part),
            },
            Err(Stop::Failed(error, detail)) => {
                // Something that is not the pinned archive is never kept to resume from.
                if error == ModelError::Checksum {
                    remove_file(&self.part);
                }
                ModelState::Failed {
                    error,
                    detail,
                    partial_bytes: file_len(&self.part),
                }
            }
        };
        self.set(result.clone());
        let mut facts = facts![("id", self.archive.id), ("outcome", result.kind())];
        if let ModelState::Failed { error, detail, .. } = &result {
            facts.insert("error".into(), error.code().into());
            facts.insert("detail".into(), detail.clone().into());
        }
        self.log.log("model", facts);
        result
    }

    async fn steps(self: &Arc<Self>, token: &CancellationToken) -> Result<ModelState, Stop> {
        // Retry broken transfers only. Each attempt rechecks space and resumes the flushed file.
        let mut retries = 0;
        loop {
            match self.fetch_archive(token).await {
                Err(Stop::Interrupted(_)) if retries < 2 => {
                    tokio::select! {
                        _ = token.cancelled() => return Err(Stop::Cancelled),
                        _ = tokio::time::sleep(std::time::Duration::from_secs(1 << retries)) => {}
                    }
                    retries += 1;
                }
                result => break result?,
            }
        }
        self.set(ModelState::Installing);
        let this = self.clone();
        let token = token.clone();
        tokio::task::spawn_blocking(move || {
            this.verify_archive(&token)?;
            this.unpack(&token)?;
            this.install()
        })
        .await
        .map_err(|e| Stop::Failed(ModelError::Storage, e.to_string()))?
    }

    /// Downloads what is missing of the archive into the `.part` file, resuming it when the server allows.
    async fn fetch_archive(&self, token: &CancellationToken) -> Result<(), Stop> {
        let size = self.archive.size;
        tokio::fs::create_dir_all(&self.root)
            .await
            .map_err(Stop::write)?;
        let mut have = file_len(&self.part);
        if have > size {
            remove_file(&self.part);
            have = 0;
        }
        let needed = (size - have) + self.archive.installed_size();
        if let Some(free) = (self.free_space)(&self.root) {
            if free < needed {
                return Err(Stop::Failed(
                    ModelError::DiskFull,
                    format!("needs {} MB, {} MB free", needed / MB, free / MB),
                ));
            }
        }
        if have == size {
            return Ok(());
        }
        self.set(ModelState::Downloading {
            bytes: have,
            total_bytes: size,
        });

        let http = self
            .http
            .get()
            .map_err(|e| Stop::Failed(ModelError::Network, e))?;
        let mut request = http.get(self.archive.url);
        if have > 0 {
            request = request.header(RANGE, format!("bytes={have}-"));
        }
        // A blocked send or read does not see the cancellation by itself: racing it with the token drops the
        // request (and its connection) at once.
        let response = tokio::select! {
            biased;
            _ = token.cancelled() => return Err(Stop::Cancelled),
            response = request.send() => response.map_err(|e| {
                if e.is_timeout() {
                    Stop::Interrupted(e.to_string())
                } else {
                    Stop::Failed(ModelError::Network, e.to_string())
                }
            })?,
        };
        let status = response.status();
        let resumes = format!("bytes {have}-");
        let append = if status == StatusCode::PARTIAL_CONTENT
            && have > 0
            && response
                .headers()
                .get(CONTENT_RANGE)
                .and_then(|v| v.to_str().ok())
                .is_some_and(|v| v.starts_with(&resumes))
        {
            true
        } else if status.is_success() {
            false // The whole file (the server ignored the range): from the start.
        } else {
            // A range past the end, or a resource that changed: start over next time.
            if status == StatusCode::RANGE_NOT_SATISFIABLE {
                remove_file(&self.part);
            }
            return Err(Stop::Failed(
                ModelError::Network,
                format!("HTTP {}", status.as_u16()),
            ));
        };
        if !append {
            have = 0;
        }
        let mut out = tokio::fs::OpenOptions::new()
            .create(true)
            .write(true)
            .append(append)
            .truncate(!append)
            .open(&self.part)
            .await
            .map_err(Stop::write)?;
        let copied = self.copy_body(response, &mut out, &mut have, token).await;
        // What was written stays in the partial archive, also when cancelled or cut.
        let flushed = out.flush().await;
        drop(out);
        flushed.map_err(Stop::write)?;
        copied?;
        self.set(ModelState::Downloading {
            bytes: have,
            total_bytes: size,
        });
        if have < size {
            return Err(Stop::Interrupted(format!("cut at {have} of {size} bytes")));
        }
        Ok(())
    }

    async fn copy_body(
        &self,
        mut response: reqwest::Response,
        out: &mut tokio::fs::File,
        have: &mut u64,
        token: &CancellationToken,
    ) -> Result<(), Stop> {
        let size = self.archive.size;
        let mut reported = *have;
        loop {
            let chunk = tokio::select! {
                biased;
                _ = token.cancelled() => return Err(Stop::Cancelled),
                chunk = response.chunk() => chunk,
            };
            let chunk = match chunk {
                Ok(Some(chunk)) => chunk,
                Ok(None) => return Ok(()),
                Err(e) => return Err(Stop::Interrupted(e.to_string())),
            };
            if *have + chunk.len() as u64 > size {
                return Err(Stop::Failed(
                    ModelError::Checksum,
                    format!("the archive is larger than {size} bytes"),
                ));
            }
            out.write_all(&chunk).await.map_err(Stop::write)?;
            *have += chunk.len() as u64;
            if *have - reported >= self.progress_step_bytes {
                reported = *have;
                self.set(ModelState::Downloading {
                    bytes: *have,
                    total_bytes: size,
                });
            }
        }
    }

    fn verify_archive(&self, token: &CancellationToken) -> Result<(), Stop> {
        let mut input = File::open(&self.part).map_err(Stop::write)?;
        // A read error here is the disk's, not the archive's: the partial archive is kept.
        let (_, actual) = sha256(&mut input, None, token, Stop::write)?;
        if actual != self.archive.sha256 {
            return Err(Stop::Failed(
                ModelError::Checksum,
                format!("archive SHA-256 {actual}, expected {}", self.archive.sha256),
            ));
        }
        Ok(())
    }

    /// Unpacks the archive's model files into the staging folder, each checked against its size and SHA-256.
    fn unpack(&self, token: &CancellationToken) -> Result<(), Stop> {
        remove_dir(&self.staging);
        fs::create_dir_all(&self.staging).map_err(Stop::write)?;
        if self.archive.packing == Packing::File {
            return self.place_file();
        }
        let wanted: Vec<(String, &ModelFile)> = self
            .archive
            .all_files()
            .map(|f| (format!("{}/{}", self.archive.dir_name, f.name), f))
            .collect();
        let mut found: Vec<&str> = Vec::new();
        let input = BufReader::with_capacity(BUFFER, File::open(&self.part).map_err(Stop::write)?);
        let mut tar = tar::Archive::new(bzip2::read::MultiBzDecoder::new(input));
        let corrupt = |e: io::Error| Stop::Failed(ModelError::Checksum, e.to_string());
        for entry in tar.entries().map_err(corrupt)? {
            if token.is_cancelled() {
                return Err(Stop::Cancelled);
            }
            let mut entry = entry.map_err(corrupt)?;
            if !entry.header().entry_type().is_file() {
                continue;
            }
            let path = entry
                .path()
                .map_err(corrupt)?
                .to_string_lossy()
                .into_owned();
            let path = path.strip_prefix("./").unwrap_or(&path);
            let Some((_, file)) = wanted.iter().find(|(name, _)| name == path) else {
                continue;
            };
            let destination = self.staging.join(file.name);
            if let Some(parent) = destination.parent() {
                fs::create_dir_all(parent).map_err(Stop::write)?;
            }
            let mut out = File::create(&destination).map_err(Stop::write)?;
            let (size, actual) = sha256(&mut entry, Some(&mut out), token, corrupt)?;
            out.sync_all().map_err(Stop::write)?;
            if size != file.size || actual != file.sha256 {
                return Err(Stop::Failed(
                    ModelError::Checksum,
                    format!("{}: {size} bytes, SHA-256 {actual}", file.name),
                ));
            }
            found.push(file.name);
        }
        let missing: Vec<&str> = wanted
            .iter()
            .map(|(_, f)| f.name)
            .filter(|name| !found.contains(name))
            .collect();
        if !missing.is_empty() {
            return Err(Stop::Failed(
                ModelError::Checksum,
                format!("the archive lacks {missing:?}"),
            ));
        }
        Ok(())
    }

    /// A model that is its only file: the checked download becomes that file in the staging folder.
    fn place_file(&self) -> Result<(), Stop> {
        let [file] = self.archive.files else {
            return Err(Stop::Failed(
                ModelError::Checksum,
                format!("{} must have exactly one file", self.archive.id),
            ));
        };
        if file.size != self.archive.size || file.sha256 != self.archive.sha256 {
            return Err(Stop::Failed(
                ModelError::Checksum,
                format!("{}: the file's pins are not the download's", file.name),
            ));
        }
        fs::rename(&self.part, self.staging.join(file.name)).map_err(Stop::write)
    }

    /// Moves the checked files into place in one rename, then drops the archive.
    fn install(&self) -> Result<ModelState, Stop> {
        remove_dir(&self.target);
        fs::rename(&self.staging, &self.target).map_err(|e| {
            Stop::Failed(
                ModelError::Storage,
                format!("cannot rename {}: {e}", self.staging.display()),
            )
        })?;
        remove_file(&self.part);
        Ok(ModelState::Installed {
            dir: self.target.clone(),
            is_local_override: false,
        })
    }
}

/// Reads `input` to its end (copying it to `copy_to`): its size and SHA-256 in lowercase hex. Stops when cancelled;
/// `read_error` says what a failed read means.
fn sha256(
    input: &mut impl Read,
    mut copy_to: Option<&mut File>,
    token: &CancellationToken,
    read_error: impl Fn(io::Error) -> Stop,
) -> Result<(u64, String), Stop> {
    let mut digest = Sha256::new();
    let mut buffer = vec![0u8; BUFFER];
    let mut size = 0u64;
    loop {
        if token.is_cancelled() {
            return Err(Stop::Cancelled);
        }
        let read = match input.read(&mut buffer) {
            Ok(0) => break,
            Ok(n) => n,
            Err(e) if e.kind() == io::ErrorKind::Interrupted => continue,
            Err(e) => return Err(read_error(e)),
        };
        if let Some(out) = copy_to.as_mut() {
            out.write_all(&buffer[..read]).map_err(Stop::write)?;
        }
        digest.update(&buffer[..read]);
        size += read as u64;
    }
    Ok((size, hex(&digest.finalize())))
}

/// Lowercase hex, as the pins are written.
pub fn hex(bytes: &[u8]) -> String {
    bytes.iter().map(|b| format!("{b:02x}")).collect()
}
