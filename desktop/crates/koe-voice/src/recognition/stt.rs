//! `core:voice` `recognition/SpeechToText`: one recognizer of utterances behind one interface. One
//! [`RecognitionSession`] per utterance: it opens when the VAD hears speech, gets the pre-roll and then the live
//! audio, and finishes when the VAD confirms the end. Parakeet, offline, gives no partials; a long utterance is
//! decoded in chained pieces ([`super::ChainedDecode`]) whose results [`RecognitionResult::join`] puts together.

use std::fmt;
use std::sync::Arc;

use super::choice::{RecognizerAvailability, RecognizerChoice};
use crate::audio::Facts;
use crate::locale::Locale;

/// The recognizer cannot run here (no model, not supported…).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct RecognizerUnavailable {
    pub availability: RecognizerAvailability,
    pub message: String,
}

impl RecognizerUnavailable {
    pub fn new(availability: RecognizerAvailability) -> Self {
        let message = format!("{availability:?}");
        Self {
            availability,
            message,
        }
    }

    pub fn with_message(availability: RecognizerAvailability, message: impl Into<String>) -> Self {
        Self {
            availability,
            message: message.into(),
        }
    }
}

impl fmt::Display for RecognizerUnavailable {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.message)
    }
}

impl std::error::Error for RecognizerUnavailable {}

/// One recognizer of utterances.
pub trait SpeechToText: Send + Sync {
    fn kind(&self) -> RecognizerChoice;

    /// Whether this recognizer can transcribe `locale` here and now; never downloads anything. It may fail when it
    /// cannot ask: callers use [`availability_or_unsupported`], which counts that as unsupported.
    fn availability(&self, locale: &Locale) -> Result<RecognizerAvailability, String>;

    /// Starts what would make it [`RecognizerAvailability::Ready`] when it is not. Returns whether a request was
    /// made; `false` when there is nothing this recognizer can ask for (Parakeet downloads its model through its own
    /// store).
    fn request_install(&self, _locale: &Locale) -> bool {
        false
    }

    /// Gets ready to open sessions in `locale`: loads the model (Parakeet takes ~1 GB of RAM, so it loads when voice
    /// mode starts). Idempotent, never on the voice loop.
    fn prepare(&self, locale: &Locale) -> Result<(), RecognizerUnavailable>;

    /// Opens the session of one utterance. [`SpeechToText::prepare`] must have succeeded for `request`'s locale.
    fn open(
        &self,
        request: RecognitionRequest,
        callback: Arc<dyn RecognitionCallback>,
    ) -> Result<Box<dyn RecognitionSession>, RecognizerUnavailable>;

    /// Frees what `prepare` took (Parakeet's model) when voice mode ends; `prepare` can take it again.
    fn release(&self) {}
}

/// What a session transcribes.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub struct RecognitionRequest {
    /// The language, shared with the TTS.
    pub locale: Locale,
    /// Words to bias the recognizer towards, most important first: the project's vocabulary, or the permission answers
    /// («sí», «no», «siempre»… of the language) in permission mode. Parakeet takes them as hotwords.
    pub contextual_phrases: Vec<String>,
    /// The phrases to favour more: names written as a term (`KoeCode`), decoded with a higher hotword score.
    pub boosted_phrases: Vec<String>,
}

impl RecognitionRequest {
    pub fn new(locale: Locale) -> Self {
        Self {
            locale,
            contextual_phrases: Vec::new(),
            boosted_phrases: Vec::new(),
        }
    }
}

/// One utterance given to a recognizer.
pub trait RecognitionSession: Send {
    /// The utterance's audio in order (16 kHz mono PCM 16-bit): the pre-roll first, then the speech as it grows.
    /// Called on the capture thread: must not block.
    fn write(&mut self, samples: &[i16]);

    /// All the audio was written (the VAD confirmed the end): the recognizer gives its final result.
    fn finish(&mut self);

    /// The utterance was discarded (too short, VAD paused, voice stopped): no result is delivered.
    fn cancel(&mut self);
}

/// What a session reports, from any thread.
pub trait RecognitionCallback: Send + Sync {
    /// The text so far, for the interface. Only before the result.
    fn on_partial(&self, _text: &str) {}

    /// Exactly once per session, unless the session was cancelled.
    fn on_result(&self, result: RecognitionResult);
}

/// The end of one utterance: its text, or why there is none (the voice machine's transcription failure).
#[derive(Clone, Debug, PartialEq)]
pub enum RecognitionResult {
    Transcribed { text: String, facts: Facts },
    Failed { error: String, facts: Facts },
}

impl RecognitionResult {
    /// The error of an empty result.
    pub const EMPTY: &'static str = "empty transcription";

    /// The result for a recognizer's `text`: trimmed, and an empty one is a failure, as on the iPhone.
    pub fn of(text: Option<&str>, facts: Facts) -> Self {
        let trimmed = text.unwrap_or_default().trim();
        if trimmed.is_empty() {
            RecognitionResult::Failed {
                error: Self::EMPTY.to_string(),
                facts,
            }
        } else {
            RecognitionResult::Transcribed {
                text: trimmed.to_string(),
                facts,
            }
        }
    }

    /// Recognizer facts for the debug log: decode time, error code…
    pub fn facts(&self) -> &Facts {
        match self {
            RecognitionResult::Transcribed { facts, .. }
            | RecognitionResult::Failed { facts, .. } => facts,
        }
    }

    /// This result with `more` facts.
    pub fn with_facts(mut self, more: Facts) -> Self {
        match &mut self {
            RecognitionResult::Transcribed { facts, .. }
            | RecognitionResult::Failed { facts, .. } => facts.extend(more),
        }
        self
    }

    /// The texts of an utterance's pieces (a long decode's pieces), as one: the blank ones left out, each trimmed,
    /// joined by a space.
    pub fn joined<S: AsRef<str>>(texts: &[S]) -> String {
        texts
            .iter()
            .map(|t| t.as_ref().trim())
            .filter(|t| !t.is_empty())
            .collect::<Vec<_>>()
            .join(" ")
    }

    /// The results of an utterance's pieces, in order, as one: their texts joined. A piece that failed is left out
    /// (its words are lost, the others kept); only with nothing recognized is it a failure (the last piece's).
    pub fn join(results: Vec<RecognitionResult>) -> RecognitionResult {
        if results.len() == 1 {
            return results.into_iter().next().unwrap();
        }
        let pieces = results.len();
        let texts = Self::transcribed(&results);
        let failed = pieces - texts.len();
        let counts = crate::facts![("pieces", pieces), ("pieces_failed", failed)];
        if texts.is_empty() {
            let error = match results.last() {
                Some(RecognitionResult::Failed { error, .. }) => error.clone(),
                _ => Self::EMPTY.to_string(),
            };
            return RecognitionResult::Failed {
                error,
                facts: counts,
            };
        }
        let text = Self::joined(&texts.iter().map(|(text, _)| *text).collect::<Vec<_>>());
        let mut facts = texts
            .last()
            .map(|(_, facts)| (*facts).clone())
            .unwrap_or_default();
        facts.extend(counts);
        Self::of(Some(&text), facts)
    }

    /// The text and facts of each of `results` that has a text, in order.
    pub fn transcribed(results: &[RecognitionResult]) -> Vec<(&str, &Facts)> {
        results
            .iter()
            .filter_map(|r| match r {
                RecognitionResult::Transcribed { text, facts } => Some((text.as_str(), facts)),
                RecognitionResult::Failed { .. } => None,
            })
            .collect()
    }
}

/// [`SpeechToText::availability`], with a question that fails counted as [`RecognizerAvailability::Unsupported`]:
/// whoever asks never fails on it.
pub fn availability_or_unsupported(
    stt: &dyn SpeechToText,
    locale: &Locale,
) -> RecognizerAvailability {
    let answer =
        std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| stt.availability(locale)));
    match answer {
        Ok(Ok(availability)) => availability,
        Ok(Err(e)) => RecognizerAvailability::Unsupported(format!("availability failed: {e}")),
        Err(_) => RecognizerAvailability::Unsupported("availability failed: panic".into()),
    }
}

/// Transcribes a whole utterance at once (a WAV in the development commands, the voice machine's `TranscribeAudio`
/// when nothing streamed it): one session, all the samples, finished.
pub fn transcribe(
    stt: &dyn SpeechToText,
    request: RecognitionRequest,
    samples: &[i16],
    callback: Arc<dyn RecognitionCallback>,
) -> Result<Box<dyn RecognitionSession>, RecognizerUnavailable> {
    let mut session = stt.open(request, callback)?;
    session.write(samples);
    session.finish();
    Ok(session)
}
