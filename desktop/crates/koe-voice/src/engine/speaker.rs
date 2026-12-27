//! The speaker filter: whether an utterance is the user's own voice, by the cosine of its
//! speaker embedding (CAM++) against the user's voice print. The engine only scores and tells: each result carries its
//! [`SpeakerVerdict`], and the adapter decides what a turn of another voice does.
//!
//! The speaker filter uses a cosine threshold of 0.45. At that threshold,
//! 1 % of strangers pass on 3 s of clean speech, and 0.2 % of the user's turns fail (1.9 % on 1.5 s).
//! Below 1.5 s of speech the verdict is [`Verdict::Unsure`]: too short to judge, and the short answers («sí», «no»,
//! «para») must never be lost.
//!
//! The filter fails closed: while it is on, anything that keeps it from judging (no voice print, a print that does
//! not read, a model that is missing or not the pinned one, an embedding that fails) is [`Verdict::Failed`], with its
//! code, never a turn let through in silence.
//!
//! The voice print is biometric data. It lives only in [`VoicePrints`]' file in the app's data folder (0600 on Unix),
//! never crosses to the interface, and never reaches the voice log: only scores and verdicts do.

use std::collections::HashMap;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use serde_json::{json, Value};

use crate::audio::pcm;
use crate::recognition::RecognitionResult;

/// Turns speech into a speaker embedding (CAM++ in the app, a fake in the tests). Called on the work thread.
pub trait SpeakerEmbedder: Send + Sync {
    /// The embedding of `samples` (16 kHz mono), not normalized. Fails when the audio is too short for the model.
    fn embed(&self, samples: &[i16]) -> Result<Vec<f32>, String>;
}

/// Why the embedder could not be loaded: `code` for the interface ([`Verdict::Failed`]), `detail` for the log.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SpeakerFailure {
    pub code: &'static str,
    pub detail: String,
}

impl SpeakerFailure {
    /// The model is not downloaded.
    pub const NO_MODEL: &'static str = "no_model";
    /// The model's file was not the pinned one: it was deleted, never loaded.
    pub const MODEL_CORRUPT: &'static str = "model_corrupt";
    /// The model did not load.
    pub const MODEL_FAILED: &'static str = "model_failed";

    pub fn new(code: &'static str, detail: impl Into<String>) -> Self {
        Self {
            code,
            detail: detail.into(),
        }
    }
}

/// Loads the embedder on the work thread.
pub type LoadSpeaker =
    Arc<dyn Fn() -> Result<Arc<dyn SpeakerEmbedder>, SpeakerFailure> + Send + Sync>;

/// What the speaker filter runs on: its model and where the voice print is kept.
#[derive(Clone)]
pub struct SpeakerServices {
    pub load: LoadSpeaker,
    pub prints: Arc<VoicePrints>,
}

/// The cosine at or above which an utterance is the user's.
pub const THRESHOLD: f32 = 0.45;
/// The speech below which an utterance is not judged.
pub const MIN_SPEECH_SEC: f64 = 1.5;
/// The most of an utterance that is embedded: its first 20 s. A longer one (a dictation, or anything sent to
/// make the engine work) costs no more, and 20 s tells a voice as well as a minute.
pub const MAX_EMBED_SEC: usize = 20;

/// The most phrases held while the user records their voice (three are asked for).
pub const MAX_ENROL_PHRASES: usize = 10;

fn seconds(samples: usize) -> f64 {
    samples as f64 / f64::from(pcm::SAMPLE_RATE)
}

/// At most [`MAX_EMBED_SEC`] of `samples`.
pub fn capped(samples: &[i16]) -> &[i16] {
    &samples[..samples.len().min(MAX_EMBED_SEC * pcm::SAMPLE_RATE as usize)]
}

/// The user's voice print: the mean of their enrolment embeddings, L2-normalized.
#[derive(Clone, PartialEq)]
pub struct VoicePrint(Vec<f32>);

// Never its values, even in a debug print.
impl std::fmt::Debug for VoicePrint {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "VoicePrint({} values)", self.0.len())
    }
}

impl VoicePrint {
    /// `None` for an empty vector, one of zeros, or one with a value that is not a finite number.
    pub fn new(embedding: &[f32]) -> Option<Self> {
        normalized(embedding).map(Self)
    }

    /// The print of several embeddings: the mean of each normalized. `None` when none is usable.
    pub fn mean(embeddings: &[Vec<f32>]) -> Option<Self> {
        let normal: Vec<Vec<f32>> = embeddings.iter().filter_map(|e| normalized(e)).collect();
        let first = normal.first()?;
        if normal.iter().any(|e| e.len() != first.len()) {
            return None;
        }
        let mean: Vec<f32> = (0..first.len())
            .map(|i| normal.iter().map(|e| e[i]).sum::<f32>() / normal.len() as f32)
            .collect();
        Self::new(&mean)
    }

    pub fn len(&self) -> usize {
        self.0.len()
    }

    pub fn is_empty(&self) -> bool {
        self.0.is_empty()
    }

    /// The cosine of `embedding` against this print; `None` when the sizes differ (a print of another model) or the
    /// embedding is not usable.
    pub fn score(&self, embedding: &[f32]) -> Option<f32> {
        if embedding.len() != self.0.len() {
            return None;
        }
        let other = normalized(embedding)?;
        let score: f32 = self.0.iter().zip(&other).map(|(a, b)| a * b).sum();
        score.is_finite().then_some(score)
    }
}

fn normalized(v: &[f32]) -> Option<Vec<f32>> {
    if v.iter().any(|x| !x.is_finite()) {
        return None;
    }
    let norm = v.iter().map(|x| x * x).sum::<f32>().sqrt();
    (norm.is_finite() && norm > 0.0).then(|| v.iter().map(|x| x / norm).collect())
}

/// Why the stored voice print cannot be used.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum PrintError {
    /// The user has not recorded their voice (or deleted it).
    None,
    /// The file does not read as a voice print of this model: unreadable, garbage, another model's, the wrong size,
    /// values that are not numbers.
    Corrupt,
}

impl PrintError {
    pub fn code(self) -> &'static str {
        match self {
            PrintError::None => "no_print",
            PrintError::Corrupt => "print_corrupt",
        }
    }
}

/// Where the voice print is kept: one file in the app's data folder, written whole (a temporary file renamed over
/// it), readable only by the user on Unix (0600; on Windows the folder is the user's own). Its content is
/// `{"model": <the catalog id>, "print": [numbers]}`.
pub struct VoicePrints {
    path: PathBuf,
    model: &'static str,
    dim: usize,
}

impl VoicePrints {
    /// The file's name in the app's data folder.
    pub const FILE: &'static str = "voice-print.json";

    /// The prints of `model`, whose embeddings have `dim` values, at `path`.
    pub fn new(path: impl Into<PathBuf>, model: &'static str, dim: usize) -> Self {
        Self {
            path: path.into(),
            model,
            dim,
        }
    }

    pub fn path(&self) -> &Path {
        &self.path
    }

    /// The stored print.
    pub fn load(&self) -> Result<VoicePrint, PrintError> {
        let text = match std::fs::read(&self.path) {
            Ok(text) => text,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Err(PrintError::None),
            Err(_) => return Err(PrintError::Corrupt),
        };
        let value: Value = serde_json::from_slice(&text).map_err(|_| PrintError::Corrupt)?;
        if value["model"] != self.model {
            return Err(PrintError::Corrupt);
        }
        let values: Vec<f32> = value["print"]
            .as_array()
            .ok_or(PrintError::Corrupt)?
            .iter()
            .map(|v| v.as_f64().map(|f| f as f32))
            .collect::<Option<_>>()
            .ok_or(PrintError::Corrupt)?;
        if values.len() != self.dim {
            return Err(PrintError::Corrupt);
        }
        VoicePrint::new(&values).ok_or(PrintError::Corrupt)
    }

    /// Writes `print` over the stored one.
    pub fn save(&self, print: &VoicePrint) -> std::io::Result<()> {
        if print.len() != self.dim {
            return Err(std::io::Error::new(
                std::io::ErrorKind::InvalidInput,
                "a voice print of another size",
            ));
        }
        if let Some(dir) = self.path.parent() {
            std::fs::create_dir_all(dir)?;
        }
        let temporary = self.path.with_extension("json.tmp");
        let _ = std::fs::remove_file(&temporary);
        let written = (|| {
            let mut file = private_file(&temporary)?;
            let content = json!({"model": self.model, "print": print.0});
            file.write_all(content.to_string().as_bytes())?;
            file.sync_all()?;
            std::fs::rename(&temporary, &self.path)
        })();
        if written.is_err() {
            let _ = std::fs::remove_file(&temporary);
        }
        written
    }

    /// Deletes the stored print: the file is gone (overwritten with zeros first, so its values do not stay in the
    /// file's old blocks on a plain disk). Nothing stored is not an error.
    pub fn forget(&self) -> std::io::Result<()> {
        if let Ok(meta) = std::fs::metadata(&self.path) {
            if let Ok(mut file) = std::fs::OpenOptions::new().write(true).open(&self.path) {
                let _ = file.write_all(&vec![0u8; meta.len() as usize]);
                let _ = file.sync_all();
            }
        }
        match std::fs::remove_file(&self.path) {
            Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e),
            _ => Ok(()),
        }
    }
}

/// A new file only its owner can read and write (0600 on Unix).
fn private_file(path: &Path) -> std::io::Result<std::fs::File> {
    let mut options = std::fs::OpenOptions::new();
    options.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.mode(0o600);
    }
    options.open(path)
}

/// Whose voice an utterance is.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Verdict {
    /// The user's: as always.
    User,
    /// Clearly someone else's: the adapter does not send it to the agent and says so.
    Other,
    /// Too short to judge: as always.
    Unsure,
    /// The filter is on but could not judge it ([`SpeakerVerdict::error`] says why): not sent, and the bar says so.
    Failed,
}

impl Verdict {
    pub fn code(self) -> &'static str {
        match self {
            Verdict::User => "user",
            Verdict::Other => "other",
            Verdict::Unsure => "unsure",
            Verdict::Failed => "failed",
        }
    }
}

/// An utterance's verdict with its score, when it was scored, or why it could not be judged.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct SpeakerVerdict {
    pub verdict: Verdict,
    pub score: Option<f32>,
    pub error: Option<&'static str>,
}

impl SpeakerVerdict {
    pub const UNSURE: SpeakerVerdict = SpeakerVerdict {
        verdict: Verdict::Unsure,
        score: None,
        error: None,
    };

    pub fn failed(code: &'static str) -> Self {
        Self {
            verdict: Verdict::Failed,
            score: None,
            error: Some(code),
        }
    }

    /// `{"verdict": "user" | "other" | "unsure" | "failed", "score": number | null, "error": code | null}`, the
    /// score to three decimals.
    pub fn to_json(&self) -> Value {
        json!({
            "verdict": self.verdict.code(),
            "score": self.score.map(|s| (f64::from(s) * 1000.0).round() / 1000.0),
            "error": self.error,
        })
    }
}

/// An embedding that failed.
pub const EMBEDDING_FAILED: &str = "embedding_failed";

/// The embedding of at most [`MAX_EMBED_SEC`] of `samples`, or why there is none: an error of the embedder, a panic
/// of it (caught: the work thread goes on), or values that are not finite numbers.
pub fn embed(embedder: &dyn SpeakerEmbedder, samples: &[i16]) -> Result<Vec<f32>, String> {
    let embedded = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
        embedder.embed(capped(samples))
    }))
    .map_err(|_| "the embedder panicked".to_string())??;
    if embedded.is_empty() || embedded.iter().any(|x| !x.is_finite()) {
        return Err(format!(
            "an unusable embedding of {} values",
            embedded.len()
        ));
    }
    Ok(embedded)
}

/// Judges `samples`, of which `speech_samples` are speech, against `print`: at most [`MAX_EMBED_SEC`] are embedded.
/// An embedding that fails, or does not compare with the print, is [`Verdict::Failed`]; the second value is the
/// embedder's own reason, for the log.
pub fn judge(
    embedder: &dyn SpeakerEmbedder,
    print: &VoicePrint,
    samples: &[i16],
    speech_samples: usize,
) -> (SpeakerVerdict, Option<String>) {
    if seconds(speech_samples) < MIN_SPEECH_SEC {
        return (SpeakerVerdict::UNSURE, None);
    }
    let embedding = match embed(embedder, samples) {
        Ok(embedding) => embedding,
        Err(e) => return (SpeakerVerdict::failed(EMBEDDING_FAILED), Some(e)),
    };
    let Some(score) = print.score(&embedding) else {
        return (
            SpeakerVerdict::failed(EMBEDDING_FAILED),
            Some(format!("an embedding of {} values", embedding.len())),
        );
    };
    let verdict = if score >= THRESHOLD {
        Verdict::User
    } else {
        Verdict::Other
    };
    (
        SpeakerVerdict {
            verdict,
            score: Some(score),
            error: None,
        },
        None,
    )
}

/// What is known of an utterance being judged, waiting for the rest: Parakeet decodes on its own thread and the
/// embedding runs on the work thread, so its result and its verdict come in either order, and its result may even
/// come before the capture thread tells the utterance ended.
enum Half {
    /// Being judged; neither has come.
    Judging,
    Verdict(SpeakerVerdict),
    Result(RecognitionResult),
}

/// The engine's results and verdicts, paired by utterance id. A result is never held for a verdict that will not
/// come: it goes on without one when its utterance ended unjudged (no voice print then), or when the filter is off.
#[derive(Default)]
pub struct Pairing {
    halves: HashMap<i64, Half>,
    /// The last utterance whose end was told.
    ended: i64,
}

impl Pairing {
    /// Utterance `id` ended, `judging` it or not. Its result, when it came first and waits for nothing now.
    pub fn ended(&mut self, id: i64, judging: bool) -> Option<RecognitionResult> {
        self.ended = self.ended.max(id);
        if judging {
            self.halves.entry(id).or_insert(Half::Judging);
            return None;
        }
        match self.halves.remove(&id) {
            Some(Half::Result(result)) => Some(result),
            Some(other) => {
                self.halves.insert(id, other);
                None
            }
            None => None,
        }
    }

    /// Utterance `id`'s result, with the filter `on` now: what to send (with its verdict, if it was judged), or
    /// nothing while its verdict may still come.
    pub fn result(
        &mut self,
        id: i64,
        result: RecognitionResult,
        on: bool,
    ) -> Option<(RecognitionResult, Option<SpeakerVerdict>)> {
        match self.halves.remove(&id) {
            Some(Half::Verdict(verdict)) => Some((result, Some(verdict))),
            Some(Half::Judging | Half::Result(_)) => {
                self.halves.insert(id, Half::Result(result));
                None
            }
            None if id <= self.ended || !on => Some((result, None)),
            None => {
                self.halves.insert(id, Half::Result(result));
                None
            }
        }
    }

    /// Utterance `id`'s verdict: the pair when its result is here.
    pub fn verdict(
        &mut self,
        id: i64,
        verdict: SpeakerVerdict,
    ) -> Option<(RecognitionResult, SpeakerVerdict)> {
        match self.halves.remove(&id) {
            Some(Half::Result(result)) => Some((result, verdict)),
            _ => {
                self.halves.insert(id, Half::Verdict(verdict));
                None
            }
        }
    }

    /// Forgets every utterance (voice stopped): what waited is not asked for any more.
    pub fn clear(&mut self) {
        self.halves.clear();
    }

    /// How many utterances wait (the tests).
    pub fn waiting(&self) -> usize {
        self.halves.len()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    struct Fixed(Result<Vec<f32>, String>);

    impl SpeakerEmbedder for Fixed {
        fn embed(&self, _samples: &[i16]) -> Result<Vec<f32>, String> {
            self.0.clone()
        }
    }

    const SECOND: usize = 16_000;

    fn heard(text: &str) -> RecognitionResult {
        RecognitionResult::Transcribed {
            text: text.into(),
            facts: Default::default(),
        }
    }

    #[test]
    fn the_verdict_follows_the_studys_threshold_and_minimum_speech() {
        let print = VoicePrint::new(&[2.0, 0.0]).unwrap();
        let judged = |embedding: Vec<f32>, speech: usize| {
            judge(&Fixed(Ok(embedding)), &print, &[], speech).0
        };
        // cos = 0.45 is the user's; just below is not.
        let at = |cos: f32| vec![cos, (1.0 - cos * cos).sqrt()];
        assert_eq!(Verdict::User, judged(at(0.45), 3 * SECOND).verdict);
        assert_eq!(Verdict::Other, judged(at(0.44), 3 * SECOND).verdict);
        assert_eq!(Verdict::Other, judged(at(0.44), SECOND * 3 / 2).verdict);
        assert_eq!(SpeakerVerdict::UNSURE, judged(at(0.0), SECOND * 3 / 2 - 1));
        // An embedding that fails or does not compare fails closed.
        let failed = SpeakerVerdict::failed(EMBEDDING_FAILED);
        assert_eq!(
            failed,
            judge(&Fixed(Err("x".into())), &print, &[], 3 * SECOND).0
        );
        assert_eq!(failed, judged(vec![1.0; 3], 3 * SECOND));
        assert_eq!(failed, judged(vec![f32::NAN, 1.0], 3 * SECOND));
        assert_eq!(failed, judged(vec![0.0, 0.0], 3 * SECOND));
        assert_eq!(None, VoicePrint::new(&[0.0, 0.0]));
        assert_eq!(None, VoicePrint::new(&[]));
        assert_eq!(None, VoicePrint::new(&[f32::INFINITY, 1.0]));
        assert_eq!("VoicePrint(2 values)", format!("{print:?}"));
    }

    #[test]
    fn the_print_is_the_mean_of_the_phrases_and_round_trips_through_its_file() {
        let print =
            VoicePrint::mean(&[vec![2.0, 0.0], vec![0.0, 5.0], vec![f32::NAN, 1.0]]).unwrap();
        assert!((print.score(&[1.0, 1.0]).unwrap() - 1.0).abs() < 1e-6);
        assert_eq!(None, VoicePrint::mean(&[]));
        assert_eq!(
            None,
            VoicePrint::mean(&[vec![1.0, 0.0], vec![1.0, 0.0, 0.0]])
        );

        let dir = tempfile::tempdir().unwrap();
        let prints = VoicePrints::new(dir.path().join("nested").join(VoicePrints::FILE), "m", 2);
        assert_eq!(Err(PrintError::None), prints.load());
        prints.save(&print).unwrap();
        let same = |loaded: Result<VoicePrint, PrintError>| {
            (loaded.unwrap().score(&print.0).unwrap() - 1.0).abs() < 1e-6
        };
        assert!(same(prints.load()));
        assert!(prints
            .save(&VoicePrint::new(&[1.0, 0.0, 0.0]).unwrap())
            .is_err());
        assert!(same(prints.load()));
        prints.forget().unwrap();
        assert!(!prints.path().exists());
        assert_eq!(Err(PrintError::None), prints.load());
        prints.forget().unwrap();
    }

    #[test]
    fn at_most_twenty_seconds_are_embedded() {
        let long = vec![1_i16; 60 * SECOND];
        assert_eq!(MAX_EMBED_SEC * SECOND, capped(&long).len());
        assert_eq!(100, capped(&long[..100]).len());
    }

    #[test]
    fn a_result_and_its_verdict_pair_in_either_order_and_a_result_never_waits_for_nothing() {
        let user = SpeakerVerdict {
            verdict: Verdict::User,
            score: Some(0.8),
            error: None,
        };
        let mut pairing = Pairing::default();
        // Ended and judged; the verdict first, then the result.
        assert!(pairing.ended(1, true).is_none());
        assert!(pairing.verdict(1, user).is_none());
        assert_eq!(
            Some((heard("a"), Some(user))),
            pairing.result(1, heard("a"), true)
        );
        // The result first.
        assert!(pairing.ended(2, true).is_none());
        assert!(pairing.result(2, heard("b"), true).is_none());
        assert_eq!(Some((heard("b"), user)), pairing.verdict(2, user));
        // The result before the capture thread told the end: it waits; judged, it pairs; not judged, it goes on.
        assert!(pairing.result(3, heard("c"), true).is_none());
        assert!(pairing.ended(3, true).is_none());
        assert_eq!(Some((heard("c"), user)), pairing.verdict(3, user));
        assert!(pairing.result(4, heard("d"), true).is_none());
        assert_eq!(Some(heard("d")), pairing.ended(4, false));
        // Ended unjudged, then the filter turned on: the result goes on without a verdict.
        assert!(pairing.ended(5, false).is_none());
        assert_eq!(
            Some((heard("e"), None)),
            pairing.result(5, heard("e"), true)
        );
        // Filter off, the result first: it goes on at once.
        assert_eq!(
            Some((heard("f"), None)),
            pairing.result(6, heard("f"), false)
        );
        assert_eq!(0, pairing.waiting());
        // Voice stopped: what waited is forgotten.
        assert!(pairing.ended(7, true).is_none());
        pairing.clear();
        assert_eq!(0, pairing.waiting());
    }
}
