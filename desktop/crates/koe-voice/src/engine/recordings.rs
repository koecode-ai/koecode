//! The utterances the user chose to keep (the voice setting «Keep the audio of what I say», off by default): each
//! one's audio as a WAV in the app's data folder, `voice-recordings/`, and its transcript as a line of the files the
//! voice bench reads. Nothing leaves the machine.
//!
//! - `<unix ms>-<id>.wav`: the utterance as the recognizer got it (pre-roll and speech), 16 kHz mono.
//! - `manifest.jsonl`: `{"path", "text", "heard", "lang"}` per utterance transcribed. `text` starts as what was
//!   heard; the user corrects it to what they said, and the bench scores against it. `heard` stays as it was.
//! - `list.txt`: the WAVs that have a line in the manifest, one per line (the bench's list).

use std::collections::HashMap;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::{Mutex, PoisonError};

use crate::audio::{pcm, wav};

/// Where the kept utterances go.
pub struct Recordings {
    dir: PathBuf,
    /// The WAV of each utterance kept, by its id, until its transcript comes.
    kept: Mutex<HashMap<u64, PathBuf>>,
}

impl Recordings {
    /// The folder, inside the app's data folder.
    pub const FOLDER: &'static str = "voice-recordings";
    pub const MANIFEST: &'static str = "manifest.jsonl";
    pub const LIST: &'static str = "list.txt";

    pub fn new(dir: impl Into<PathBuf>) -> Self {
        Self {
            dir: dir.into(),
            kept: Mutex::new(HashMap::new()),
        }
    }

    pub fn dir(&self) -> &Path {
        &self.dir
    }

    /// Writes utterance `id`'s audio as `<stamp>-<id>.wav` (the stamp keeps the ids of each start of the engine
    /// apart) and remembers it for its transcript. The file written.
    pub fn keep(&self, id: u64, stamp: u128, samples: &[i16]) -> std::io::Result<PathBuf> {
        let path = self.dir.join(format!("{stamp}-{id}.wav"));
        wav::write_file(&path, samples, pcm::SAMPLE_RATE)?;
        self.lock().insert(id, path.clone());
        Ok(path)
    }

    /// Utterance `id`'s transcript, in language `lang` (`es`): a line of the manifest and of the list, when its audio
    /// was kept and it was heard. `None` when it was not kept; an utterance kept but not heard leaves its WAV alone.
    pub fn transcribed(
        &self,
        id: u64,
        heard: Option<&str>,
        lang: &str,
    ) -> Option<std::io::Result<PathBuf>> {
        let path = self.lock().remove(&id)?;
        let heard = heard?;
        Some(self.append(&path, heard, lang).map(|()| path))
    }

    fn append(&self, path: &Path, heard: &str, lang: &str) -> std::io::Result<()> {
        let line = serde_json::json!({
            "path": path.to_string_lossy(),
            "text": heard,
            "heard": heard,
            "lang": lang,
        });
        let open = |name: &str| {
            std::fs::OpenOptions::new()
                .create(true)
                .append(true)
                .open(self.dir.join(name))
        };
        writeln!(open(Self::MANIFEST)?, "{line}")?;
        writeln!(open(Self::LIST)?, "{}", path.to_string_lossy())
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, HashMap<u64, PathBuf>> {
        self.kept.lock().unwrap_or_else(PoisonError::into_inner)
    }
}
