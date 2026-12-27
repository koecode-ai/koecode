//! `ParakeetModelStoreTest` (Android's `app`): the model download against a local HTTP server, with small archives
//! shaped like sherpa-onnx's (a folder with the model's files and others that are not kept): a good one, a corrupt
//! one, a cut one, a cancelled one; never a half-written file taken for a model.
//!
//! Every case runs twice: with Parakeet's shape (the model
//! files at the top) and with a TTS voice's (a `MODEL_CARD` and part of `espeak-ng-data`, in subfolders).
//!
//! No test sleeps. Kotlin's slow server (20 ms between chunks) and stalled one (60 s) are one here: the server sends
//! its first chunk and then waits, without a timer, until the test lets it go; the bounds of the waits are 10 s, and
//! 3 s for the cancel that must not wait for the client's read timeout ([`crate::models::http::READ_TIMEOUT`]).

use std::collections::BTreeSet;
use std::fs;
use std::io::{self, BufRead, BufReader, Write};
use std::net::{Shutdown, TcpListener, TcpStream};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Condvar, Mutex, MutexGuard};
use std::thread;
use std::time::Duration;

use tempfile::TempDir;
use tokio::runtime::Handle;

use crate::catalog::{License, ModelArchive, ModelFile};
use crate::models::http;
use crate::models::store::hex;
use crate::models::{FreeSpace, ModelError, ModelState, ModelStore, StoreOptions};

const DIR: &str = "test-model";
const CHUNK: usize = 16 * 1024;
const BOUND: Duration = Duration::from_secs(10);

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap()
}

fn sha256(bytes: &[u8]) -> String {
    use sha2::Digest;
    hex(&sha2::Sha256::digest(bytes))
}

/// Deterministic incompressible bytes (Kotlin's `Random(7).nextBytes`).
fn random_bytes(seed: u64, len: usize) -> Vec<u8> {
    let mut x = seed.wrapping_mul(0x9E37_79B9_7F4A_7C15) | 1;
    (0..len)
        .map(|_| {
            x ^= x << 13;
            x ^= x >> 7;
            x ^= x << 17;
            (x >> 24) as u8
        })
        .collect()
}

fn leak<T: ?Sized>(value: Box<T>) -> &'static T {
    Box::leak(value)
}

/// A `.tar.bz2` of `entries` (a `None` content is a folder).
fn archive_of(entries: &[(String, Option<Vec<u8>>)]) -> Vec<u8> {
    let encoder = bzip2::write::BzEncoder::new(Vec::new(), bzip2::Compression::default());
    let mut tar = tar::Builder::new(encoder);
    for (name, content) in entries {
        let mut header = tar::Header::new_gnu();
        match content {
            None => {
                header.set_entry_type(tar::EntryType::Directory);
                header.set_size(0);
                header.set_mode(0o755);
                tar.append_data(&mut header, name, io::empty()).unwrap();
            }
            Some(bytes) => {
                header.set_entry_type(tar::EntryType::Regular);
                header.set_size(bytes.len() as u64);
                header.set_mode(0o644);
                tar.append_data(&mut header, name, bytes.as_slice())
                    .unwrap();
            }
        }
    }
    tar.into_inner().unwrap().finish().unwrap()
}

/// The two shapes of a model archive.
#[derive(Clone, Copy, Debug)]
enum Shape {
    Parakeet,
    Voice,
}

const SHAPES: [Shape; 2] = [Shape::Parakeet, Shape::Voice];

impl Shape {
    /// The files kept, with their content: the first is the model.
    fn kept(self) -> Vec<(&'static str, Vec<u8>)> {
        let model = random_bytes(7, 300_000);
        let tokens = "▁a 0\n▁b 1\n".as_bytes().to_vec();
        match self {
            Shape::Parakeet => vec![("model.onnx", model), ("tokens.txt", tokens)],
            Shape::Voice => vec![
                ("es_ES-test-x_low.onnx", model),
                ("tokens.txt", tokens),
                (
                    "MODEL_CARD",
                    b"# Model card\nLicense: public domain\n".to_vec(),
                ),
                ("espeak-ng-data/phontab", random_bytes(11, 5_000)),
                ("espeak-ng-data/lang/roa/es", b"name Spanish\n".to_vec()),
            ],
        }
    }

    /// The archive's entries: the folders, the kept files and others that are not kept.
    fn entries(self) -> Vec<(String, Option<Vec<u8>>)> {
        let mut entries: Vec<(String, Option<Vec<u8>>)> = vec![(format!("{DIR}/"), None)];
        if let Shape::Voice = self {
            for dir in [
                "espeak-ng-data",
                "espeak-ng-data/lang",
                "espeak-ng-data/lang/roa",
            ] {
                entries.push((format!("{DIR}/{dir}/"), None));
            }
        }
        for (name, content) in self.kept() {
            entries.push((format!("{DIR}/{name}"), Some(content)));
        }
        entries.push((format!("{DIR}/README.md"), Some(b"not kept".to_vec())));
        match self {
            // Same name as a model file, deeper: not the model's.
            Shape::Parakeet => entries.push((
                format!("{DIR}/test_wavs/model.onnx"),
                Some(b"decoy".to_vec()),
            )),
            Shape::Voice => {
                entries.push((
                    format!("{DIR}/espeak-ng-data/fr_dict"),
                    Some(b"not kept".to_vec()),
                ));
                entries.push((
                    format!("{DIR}/test/espeak-ng-data/phontab"),
                    Some(b"decoy".to_vec()),
                ));
            }
        }
        entries
    }
}

/// What the server serves: the bytes, whether it honours `Range`, where it cuts, whether it stalls after its first
/// chunk; and the `Range` of each request.
struct Served {
    body: Mutex<Vec<u8>>,
    honour_range: AtomicBool,
    cut_at: Mutex<Option<usize>>,
    stall: Mutex<bool>,
    unstalled: Condvar,
    ranges: Mutex<Vec<Option<String>>>,
}

impl Served {
    fn set_stall(&self, stall: bool) {
        *lock(&self.stall) = stall;
        self.unstalled.notify_all();
    }

    fn wait_while_stalled(&self) {
        let mut stall = lock(&self.stall);
        while *stall {
            stall = self.unstalled.wait(stall).unwrap();
        }
    }

    fn ranges(&self) -> Vec<Option<String>> {
        lock(&self.ranges).clone()
    }
}

/// A local HTTP server: one thread per request, answered and closed (`Connection: close`).
struct Server {
    port: u16,
    served: Arc<Served>,
    closed: Arc<AtomicBool>,
}

impl Server {
    fn start(body: Vec<u8>) -> Self {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let port = listener.local_addr().unwrap().port();
        let served = Arc::new(Served {
            body: Mutex::new(body),
            honour_range: AtomicBool::new(true),
            cut_at: Mutex::new(None),
            stall: Mutex::new(false),
            unstalled: Condvar::new(),
            ranges: Mutex::new(Vec::new()),
        });
        let closed = Arc::new(AtomicBool::new(false));
        let (shared, done) = (served.clone(), closed.clone());
        thread::spawn(move || {
            for socket in listener.incoming() {
                if done.load(Ordering::SeqCst) {
                    break;
                }
                let Ok(socket) = socket else { break };
                let served = shared.clone();
                thread::spawn(move || serve(socket, &served));
            }
        });
        Self {
            port,
            served,
            closed,
        }
    }
}

impl Drop for Server {
    fn drop(&mut self) {
        self.closed.store(true, Ordering::SeqCst);
        self.served.set_stall(false);
        // Wakes the accept loop so it sees it is closed.
        let _ = TcpStream::connect(("127.0.0.1", self.port));
    }
}

fn serve(mut socket: TcpStream, served: &Served) {
    let mut reader = BufReader::new(socket.try_clone().unwrap());
    let mut headers = Vec::new();
    loop {
        let mut line = String::new();
        if reader.read_line(&mut line).unwrap_or(0) == 0 {
            return;
        }
        let line = line.trim_end().to_string();
        if line.is_empty() {
            break;
        }
        headers.push(line);
    }
    let range = headers
        .iter()
        .skip(1)
        .find(|h| h.to_ascii_lowercase().starts_with("range:"))
        .map(|h| h["range:".len()..].trim().to_string());
    lock(&served.ranges).push(range.clone());
    let body = lock(&served.body).clone();
    let from = range
        .filter(|_| served.honour_range.load(Ordering::SeqCst))
        .and_then(|r| {
            r.strip_prefix("bytes=")?
                .strip_suffix('-')?
                .parse::<usize>()
                .ok()
        })
        .unwrap_or(0);
    let mut head = String::new();
    head.push_str(if from > 0 {
        "HTTP/1.1 206 Partial Content\r\n"
    } else {
        "HTTP/1.1 200 OK\r\n"
    });
    head.push_str(&format!("Content-Length: {}\r\n", body.len() - from));
    if from > 0 {
        head.push_str(&format!(
            "Content-Range: bytes {from}-{}/{}\r\n",
            body.len() - 1,
            body.len()
        ));
    }
    head.push_str("Connection: close\r\n\r\n");
    // A write that fails is the client that went away (cancelled).
    let _ = (|| -> io::Result<()> {
        socket.write_all(head.as_bytes())?;
        let end = lock(&served.cut_at).unwrap_or(body.len());
        let mut at = from;
        while at < end {
            let n = CHUNK.min(end - at);
            socket.write_all(&body[at..at + n])?;
            socket.flush()?;
            at += n;
            served.wait_while_stalled();
        }
        Ok(())
    })();
    let _ = socket.shutdown(Shutdown::Both);
}

/// One case's world: a temporary folder, the server and the archive of a shape.
struct Fixture {
    shape: Shape,
    temp: TempDir,
    root: PathBuf,
    good: Vec<u8>,
    kept: Vec<(&'static str, Vec<u8>)>,
    server: Server,
    free: Arc<AtomicU64>,
}

impl Fixture {
    fn new(shape: Shape) -> Self {
        let temp = tempfile::tempdir().unwrap();
        let root = temp.path().join("models");
        let good = archive_of(&shape.entries());
        let server = Server::start(good.clone());
        Self {
            shape,
            temp,
            root,
            kept: shape.kept(),
            server,
            good,
            free: Arc::new(AtomicU64::new(u64::MAX)),
        }
    }

    fn served(&self) -> &Served {
        &self.server.served
    }

    fn dir(&self) -> PathBuf {
        self.root.join(DIR)
    }

    fn archive(&self) -> ModelArchive {
        let files: Vec<ModelFile> = self
            .kept
            .iter()
            .map(|(name, content)| ModelFile {
                name,
                size: content.len() as u64,
                sha256: leak(sha256(content).into_boxed_str()),
            })
            .collect();
        ModelArchive {
            id: "test-model",
            url: leak(
                format!("http://127.0.0.1:{}/model.tar.bz2", self.server.port).into_boxed_str(),
            ),
            sha256: leak(sha256(&self.good).into_boxed_str()),
            size: self.good.len() as u64,
            dir_name: DIR,
            files: leak(files.into_boxed_slice()),
            packing: crate::catalog::Packing::TarBz2,
            espeak_ng_data: false,
            license: License {
                spdx: "MIT",
                attribution: "test",
                source: "test",
            },
        }
    }

    fn store(&self) -> ModelStore {
        self.store_with(self.archive(), None)
    }

    fn store_with(&self, archive: ModelArchive, local_override: Option<PathBuf>) -> ModelStore {
        let free = self.free.clone();
        let free_space: FreeSpace = Arc::new(move |_: &Path| Some(free.load(Ordering::SeqCst)));
        ModelStore::new(
            &self.root,
            archive,
            http::SharedClient::default(),
            Handle::current(),
            StoreOptions {
                local_override,
                progress_step_bytes: 1,
                free_space,
                ..StoreOptions::default()
            },
        )
    }

    fn installed(&self) -> ModelState {
        ModelState::Installed {
            dir: self.dir(),
            is_local_override: false,
        }
    }

    /// Writes the kept files into `dir`, as a development copy or a half-written folder.
    fn write_files(&self, dir: &Path, truncate_model: bool) {
        for (i, (name, content)) in self.kept.iter().enumerate() {
            let path = dir.join(name);
            fs::create_dir_all(path.parent().unwrap()).unwrap();
            let content = if i == 0 && truncate_model {
                &content[..content.len() - 1]
            } else {
                &content[..]
            };
            fs::write(path, content).unwrap();
        }
    }

    fn assert_installed_files(&self) {
        for (name, content) in &self.kept {
            assert_eq!(
                content,
                &fs::read(self.dir().join(name)).unwrap(),
                "{:?} {name}",
                self.shape
            );
        }
    }
}

/// The files under `dir`, relative and with `/`.
fn files_under(dir: &Path) -> BTreeSet<String> {
    fn walk(base: &Path, dir: &Path, out: &mut BTreeSet<String>) {
        for entry in fs::read_dir(dir).unwrap() {
            let path = entry.unwrap().path();
            if path.is_dir() {
                walk(base, &path, out);
            } else {
                let relative = path.strip_prefix(base).unwrap();
                out.insert(relative.to_string_lossy().replace('\\', "/"));
            }
        }
    }
    let mut out = BTreeSet::new();
    walk(dir, dir, &mut out);
    out
}

fn names_in(dir: &Path) -> BTreeSet<String> {
    fs::read_dir(dir)
        .map(|entries| {
            entries
                .map(|e| e.unwrap().file_name().to_string_lossy().into_owned())
                .collect()
        })
        .unwrap_or_default()
}

async fn wait_downloading(store: &ModelStore) {
    let mut states = store.subscribe();
    tokio::time::timeout(
        BOUND,
        states.wait_for(|s| matches!(s, ModelState::Downloading { bytes, .. } if *bytes > 0)),
    )
    .await
    .expect("no progress in 10 s")
    .unwrap();
}

fn failed(state: &ModelState) -> (ModelError, u64) {
    match state {
        ModelState::Failed {
            error,
            partial_bytes,
            ..
        } => (*error, *partial_bytes),
        other => panic!("not failed: {other:?}"),
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_good_archive_installs_the_checked_files_only() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        let store = f.store();
        assert_eq!(ModelState::Absent { partial_bytes: 0 }, store.state());
        assert_eq!(None, store.installed_dir());

        let result = store.download().await;

        assert_eq!(f.installed(), result, "{shape:?}");
        assert_eq!(result, store.state());
        assert_eq!(Some(f.dir()), store.installed_dir());
        f.assert_installed_files();
        let pinned: BTreeSet<String> = f.kept.iter().map(|(n, _)| n.to_string()).collect();
        assert_eq!(pinned, files_under(&f.dir()), "{shape:?}");
        // Nothing left behind: no partial archive, no staging folder.
        assert_eq!(BTreeSet::from([DIR.to_string()]), names_in(&f.root));
        // Installed: a second download asks nothing.
        lock(&f.served().ranges).clear();
        assert_eq!(result, store.download().await);
        assert!(f.served().ranges().is_empty());
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_corrupt_archive_is_deleted_and_nothing_is_installed() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        let mut corrupt = f.good.clone();
        let middle = corrupt.len() / 2;
        corrupt[middle] = corrupt[middle].wrapping_add(1);
        *lock(&f.served().body) = corrupt;
        let store = f.store();

        let result = store.download().await;

        assert_eq!((ModelError::Checksum, 0), failed(&result), "{shape:?}");
        assert_eq!(None, store.installed_dir());
        assert!(names_in(&f.root).is_empty(), "{:?}", names_in(&f.root));

        // Retrying starts over (no range) and installs the good one.
        *lock(&f.served().body) = f.good.clone();
        lock(&f.served().ranges).clear();
        assert!(store.download().await.is_installed());
        assert_eq!(vec![None::<String>], f.served().ranges());
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_file_that_is_not_the_pinned_one_is_not_installed() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        // The archive is the pinned one, but its model file is not what the pins say.
        let mut archive = f.archive();
        let mut files = archive.files.to_vec();
        files[0].sha256 = leak("0".repeat(64).into_boxed_str());
        archive.files = leak(files.into_boxed_slice());
        let store = f.store_with(archive, None);

        let result = store.download().await;

        assert_eq!(ModelError::Checksum, failed(&result).0, "{shape:?}");
        assert_eq!(None, store.installed_dir());
        assert!(!f.dir().exists());
        assert!(!f.root.join(format!("{DIR}.staging")).exists());
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_paused_then_cut_download_resumes_automatically() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        *lock(&f.served().cut_at) = Some(2 * CHUNK);
        f.served().set_stall(true);
        let store = f.store();
        let job = store.start();
        wait_downloading(&store).await;
        // The current response already has its cut point. Only the next one can finish.
        *lock(&f.served().cut_at) = None;
        f.served().set_stall(false);
        tokio::time::timeout(BOUND, job.join()).await.unwrap();
        assert_eq!(f.installed(), store.state());
        assert_eq!(
            vec![None, Some(format!("bytes={}-", 2 * CHUNK))],
            f.served().ranges()
        );
        f.assert_installed_files();
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_cut_download_is_not_installed_and_the_retry_resumes() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        *lock(&f.served().cut_at) = Some(f.good.len() / 2);
        let store = f.store();

        let cut = store.download().await;

        assert_eq!(3, f.served().ranges().len());
        let (error, partial) = failed(&cut);
        assert_eq!(ModelError::Network, error, "{shape:?}");
        assert!(
            (1..f.good.len() as u64).contains(&partial),
            "kept {partial}"
        );
        assert_eq!(None, store.installed_dir());
        assert!(!f.dir().exists());
        assert_eq!(cut, store.state());

        *lock(&f.served().cut_at) = None;
        lock(&f.served().ranges).clear();
        let resumed = store.download().await;

        assert_eq!(f.installed(), resumed);
        assert_eq!(vec![Some(format!("bytes={partial}-"))], f.served().ranges());
        f.assert_installed_files();
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_server_that_ignores_the_range_starts_over() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        *lock(&f.served().cut_at) = Some(f.good.len() / 3);
        let store = f.store();
        assert!(matches!(store.download().await, ModelState::Failed { .. }));

        *lock(&f.served().cut_at) = None;
        f.served().honour_range.store(false, Ordering::SeqCst);
        assert_eq!(f.installed(), store.download().await, "{shape:?}");
        f.assert_installed_files();
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn cancelling_keeps_the_partial_archive_to_resume() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        f.served().set_stall(true);
        let store = f.store();

        let job = store.start();
        wait_downloading(&store).await;
        store.cancel();
        tokio::time::timeout(BOUND, job.join()).await.unwrap();

        let cancelled = store.state();
        assert!(
            matches!(cancelled, ModelState::Absent { partial_bytes } if (1..f.good.len() as u64).contains(&partial_bytes)),
            "{shape:?} {cancelled:?}"
        );
        assert_eq!(None, store.installed_dir());
        assert!(!f.dir().exists());

        f.served().set_stall(false);
        lock(&f.served().ranges).clear();
        assert_eq!(f.installed(), store.download().await);
        let ranges = f.served().ranges();
        assert_eq!(1, ranges.len());
        assert!(
            ranges[0]
                .as_deref()
                .is_some_and(|r| r.starts_with("bytes=")),
            "{ranges:?}"
        );
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn cancelling_a_stalled_download_stops_at_once() {
    for shape in SHAPES {
        // After its first chunk the server goes quiet: the client waits for bytes, well under its read timeout.
        // Cancelling must drop the request, not wait for that timeout.
        let f = Fixture::new(shape);
        f.served().set_stall(true);
        let store = f.store();

        let job = store.start();
        wait_downloading(&store).await;
        store.cancel();
        tokio::time::timeout(Duration::from_secs(3), job.join())
            .await
            .expect("the cancel waited");

        let cancelled = store.state();
        assert!(
            matches!(cancelled, ModelState::Absent { partial_bytes } if (1..f.good.len() as u64).contains(&partial_bytes)),
            "{shape:?} {cancelled:?}"
        );
        assert_eq!(None, store.installed_dir());
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_half_written_model_folder_is_not_a_model() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        f.write_files(&f.dir(), true);

        let store = f.store();

        assert_eq!(None, store.installed_dir(), "{shape:?}");
        assert_eq!(ModelState::Absent { partial_bytes: 0 }, store.state());
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_previous_version_of_the_model_is_updated_by_the_download() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        // The folder of an older version: the same files, the first one (the encoder) of another size.
        for (i, (name, content)) in f.kept.iter().enumerate() {
            let path = f.dir().join(name);
            fs::create_dir_all(path.parent().unwrap()).unwrap();
            let mut old = content.clone();
            if i == 0 {
                old.extend_from_slice(b"previous version");
            }
            fs::write(path, old).unwrap();
        }
        let store = f.store();
        // Not installed, and not a failure: the download is offered as for a model that is not there.
        assert_eq!(None, store.installed_dir(), "{shape:?}");
        assert_eq!(ModelState::Absent { partial_bytes: 0 }, store.state());

        let result = store.download().await;

        // The new version replaces the old one whole.
        assert_eq!(f.installed(), result, "{shape:?}");
        f.assert_installed_files();
        assert_eq!(BTreeSet::from([DIR.to_string()]), names_in(&f.root));
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn delete_removes_the_model_and_any_partial_download() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        let store = f.store();
        assert!(store.download().await.is_installed());
        fs::write(f.root.join(format!("{DIR}.tar.bz2.part")), [1u8, 2, 3]).unwrap();

        store.delete().await;

        assert_eq!(
            ModelState::Absent { partial_bytes: 0 },
            store.state(),
            "{shape:?}"
        );
        assert_eq!(None, store.installed_dir());
        assert!(names_in(&f.root).is_empty());
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn the_debug_copy_is_used_without_downloading() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        let local = f.temp.path().join("pushed");
        f.write_files(&local, false);
        let store = f.store_with(f.archive(), Some(local.clone()));
        let expected = ModelState::Installed {
            dir: local.clone(),
            is_local_override: true,
        };

        assert_eq!(expected, store.state(), "{shape:?}");
        assert_eq!(Some(local), store.installed_dir());
        assert_eq!(expected, store.download().await);
        assert!(f.served().ranges().is_empty());
    }
}

// Android's `Unexpected` is a URL the HTTP client refuses before any connection; here that error is the client's
// like any other, a `Network` failure, and neither `download` nor the job of `start` panics.
#[tokio::test(flavor = "multi_thread")]
async fn an_address_the_client_refuses_is_a_failed_download_not_a_crash() {
    let f = Fixture::new(Shape::Parakeet);
    let broken = ModelArchive {
        url: "not a url",
        ..f.archive()
    };

    let result = f.store_with(broken, None).download().await;

    assert_eq!((ModelError::Network, 0), failed(&result));
    assert!(names_in(&f.root).is_empty(), "{:?}", names_in(&f.root));

    let store = f.store_with(broken, None);
    let job = store.start();
    assert_eq!(ModelError::Network, failed(&job.join().await).0);
    assert_eq!(ModelError::Network, failed(&store.state()).0);
    assert!(f.served().ranges().is_empty());
}

// Beyond Android: the development copy survives a delete, and a full disk fails with its code.

#[tokio::test(flavor = "multi_thread")]
async fn delete_never_touches_the_development_copy() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        let local = f.temp.path().join("pushed");
        f.write_files(&local, false);
        let store = f.store_with(f.archive(), Some(local.clone()));

        store.delete().await;

        assert_eq!(
            ModelState::Installed {
                dir: local.clone(),
                is_local_override: true
            },
            store.state(),
            "{shape:?}"
        );
        let pinned: BTreeSet<String> = f.kept.iter().map(|(n, _)| n.to_string()).collect();
        assert_eq!(pinned, files_under(&local));
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_full_disk_fails_with_its_code_and_installs_nothing() {
    for shape in SHAPES {
        let f = Fixture::new(shape);
        // Room for the archive, not for the archive and the installed files.
        f.free.store(f.good.len() as u64, Ordering::SeqCst);
        let store = f.store();

        let result = store.download().await;

        assert_eq!((ModelError::DiskFull, 0), failed(&result), "{shape:?}");
        assert!(f.served().ranges().is_empty(), "it asked the server");
        assert_eq!(None, store.installed_dir());
        assert!(names_in(&f.root).is_empty(), "{:?}", names_in(&f.root));
        assert_eq!(
            "disk_full",
            result.to_json()["error"].as_str().unwrap_or_default()
        );

        // Once there is room, it installs.
        f.free.store(u64::MAX, Ordering::SeqCst);
        assert_eq!(f.installed(), store.download().await);
    }
}

#[test]
fn a_write_that_finds_the_disk_full_is_disk_full() {
    #[cfg(unix)]
    assert_eq!(
        ModelError::DiskFull,
        ModelError::of_write(&io::Error::from_raw_os_error(libc::ENOSPC))
    );
    // ERROR_DISK_FULL.
    #[cfg(windows)]
    assert_eq!(
        ModelError::DiskFull,
        ModelError::of_write(&io::Error::from_raw_os_error(112))
    );
    assert_eq!(
        ModelError::DiskFull,
        ModelError::of_write(&io::Error::from(io::ErrorKind::StorageFull))
    );
    assert_eq!(
        ModelError::Storage,
        ModelError::of_write(&io::Error::from(io::ErrorKind::PermissionDenied))
    );
}

#[test]
fn the_states_reach_the_interface_with_their_codes() {
    use serde_json::json;
    assert_eq!(
        json!({"kind": "absent", "partialBytes": 5}),
        ModelState::Absent { partial_bytes: 5 }.to_json()
    );
    assert_eq!(
        json!({"kind": "downloading", "bytes": 1, "totalBytes": 4}),
        ModelState::Downloading {
            bytes: 1,
            total_bytes: 4
        }
        .to_json()
    );
    assert_eq!(
        json!({"kind": "installing"}),
        ModelState::Installing.to_json()
    );
    assert_eq!(
        json!({"kind": "installed", "dir": "/m/p", "localCopy": true}),
        ModelState::Installed {
            dir: PathBuf::from("/m/p"),
            is_local_override: true
        }
        .to_json()
    );
    assert_eq!(
        json!({"kind": "failed", "error": "checksum", "detail": "d", "partialBytes": 0}),
        ModelState::Failed {
            error: ModelError::Checksum,
            detail: "d".into(),
            partial_bytes: 0
        }
        .to_json()
    );
    assert_eq!(
        0.25,
        ModelState::Downloading {
            bytes: 1,
            total_bytes: 4
        }
        .fraction()
    );
}

/// A model published as its only file (CAM++): the download is the file, checked and put in the model's folder.
fn single_file(f: &Fixture, body: &[u8]) -> ModelArchive {
    let name = "speaker.onnx";
    ModelArchive {
        url: leak(format!("http://127.0.0.1:{}/speaker.onnx", f.server.port).into_boxed_str()),
        sha256: leak(sha256(body).into_boxed_str()),
        size: body.len() as u64,
        files: leak(
            vec![ModelFile {
                name,
                size: body.len() as u64,
                sha256: leak(sha256(body).into_boxed_str()),
            }]
            .into_boxed_slice(),
        ),
        packing: crate::catalog::Packing::File,
        ..f.archive()
    }
}

#[tokio::test(flavor = "multi_thread")]
async fn a_model_that_is_one_file_installs_as_it_is() {
    let f = Fixture::new(Shape::Parakeet);
    let body = random_bytes(5, 200_000);
    *lock(&f.served().body) = body.clone();
    let store = f.store_with(single_file(&f, &body), None);

    let result = store.download().await;

    assert_eq!(f.installed(), result);
    assert_eq!(body, fs::read(f.dir().join("speaker.onnx")).unwrap());
    assert_eq!(
        BTreeSet::from(["speaker.onnx".to_string()]),
        files_under(&f.dir())
    );
    assert_eq!(BTreeSet::from([DIR.to_string()]), names_in(&f.root));
    // Installed: a second store finds it on disk.
    assert!(f
        .store_with(single_file(&f, &body), None)
        .state()
        .is_installed());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_corrupt_single_file_is_deleted_and_nothing_is_installed() {
    let f = Fixture::new(Shape::Parakeet);
    let body = random_bytes(5, 200_000);
    let mut corrupt = body.clone();
    corrupt[100_000] = corrupt[100_000].wrapping_add(1);
    *lock(&f.served().body) = corrupt;
    let store = f.store_with(single_file(&f, &body), None);

    assert_eq!((ModelError::Checksum, 0), failed(&store.download().await));
    assert!(names_in(&f.root).is_empty(), "{:?}", names_in(&f.root));

    *lock(&f.served().body) = body.clone();
    assert!(store.download().await.is_installed());
    assert_eq!(body, fs::read(f.dir().join("speaker.onnx")).unwrap());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_single_file_whose_pins_are_not_the_downloads_is_not_installed() {
    let f = Fixture::new(Shape::Parakeet);
    let body = random_bytes(5, 200_000);
    *lock(&f.served().body) = body.clone();
    let mut archive = single_file(&f, &body);
    let mut files = archive.files.to_vec();
    files[0].sha256 = leak("0".repeat(64).into_boxed_str());
    archive.files = leak(files.into_boxed_slice());

    let result = f.store_with(archive, None).download().await;

    assert_eq!(ModelError::Checksum, failed(&result).0);
    assert!(!f.dir().exists());
}

/// Before a model is loaded its files are hashed again: a file truncated or replaced after the download is never
/// handed out; our copy is deleted and the store says absent, a development copy is refused but left alone.
#[tokio::test(flavor = "multi_thread")]
async fn a_model_changed_after_its_download_is_deleted_and_never_handed_out() {
    use crate::models::Unverified;
    let f = Fixture::new(Shape::Parakeet);
    let body = random_bytes(5, 200_000);
    *lock(&f.served().body) = body.clone();
    let store = f.store_with(single_file(&f, &body), None);
    assert_eq!(Err(Unverified::NotInstalled), store.verified_dir());
    assert!(store.download().await.is_installed());
    assert_eq!(Ok(f.dir()), store.verified_dir());

    // Same size, another byte: the installed check (sizes) still passes, the hash does not.
    let file = f.dir().join("speaker.onnx");
    let mut tampered = body.clone();
    tampered[10] ^= 0xff;
    fs::write(&file, &tampered).unwrap();
    assert!(store.state().is_installed());
    assert_eq!(Err(Unverified::Corrupt), store.verified_dir());
    assert!(!f.dir().exists());
    assert_eq!(ModelState::Absent { partial_bytes: 0 }, store.state());

    // Truncated.
    assert!(store.download().await.is_installed());
    fs::write(&file, &body[..1000]).unwrap();
    assert_eq!(Err(Unverified::Corrupt), store.verified_dir());
    assert!(!f.dir().exists());

    // A development copy that is not the pinned one is refused, never deleted.
    let local = f.temp.path().join("local").join(DIR);
    fs::create_dir_all(&local).unwrap();
    fs::write(local.join("speaker.onnx"), &tampered).unwrap();
    let store = f.store_with(single_file(&f, &body), Some(local.clone()));
    assert_eq!(Err(Unverified::Corrupt), store.verified_dir());
    assert_eq!(tampered, fs::read(local.join("speaker.onnx")).unwrap());
}
