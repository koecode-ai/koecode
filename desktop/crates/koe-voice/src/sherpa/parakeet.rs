//! The recognizer (Android's `ParakeetSpeechToText`): `sherpa-onnx` with NVIDIA Parakeet TDT 0.6B v3 int8, offline.
//! An utterance (pre-roll and speech) is decoded once the VAD confirms its end; a dictation longer than 25 s in pieces
//! as it comes ([`ChainedDecode`]), joined at the end ([`RecognitionResult::join`]). No partials.
//!
//! The request's contextual phrases are the utterance's hotwords ([`Hotwords`]): the project's vocabulary, or the
//! permission answers in permission mode, sent as the model's own pieces ([`Pieces`]). `sherpa-onnx` biases a beam
//! search towards them (modified beam search with a BPE vocabulary, which [`sherpa_loader`] derives from
//! `tokens.txt`, and a length reward per stream that keeps it from dropping phrases); without hotwords the same search
//! runs plainly.
//!
//! The model's folder comes from the model store (downloaded on demand, or the development copy). Without
//! it, [`SpeechToText::availability`] says [`RecognizerAvailability::NeedsModel`] and `prepare` fails. Loaded, it
//! takes about 1 GB of RAM, so `prepare` loads it when voice starts and `release` frees it when voice ends.
//!
//! Decodes run in order on one `koe-parakeet` thread; `release` waits for the one in progress. A finished
//! transcription that makes no progress for [`ParakeetSpeechToText::TIMEOUT`] (no piece decoded, no result) fails with
//! [`ParakeetSpeechToText::TIMED_OUT`] (Swift's state watchdog for `transcribing`); a result that comes later is
//! dropped, so each session ends exactly once. The pieces of a long dictation are decoded while it is spoken, and
//! each counts as progress: the limit is per decode, never for the whole dictation.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

use sherpa_onnx::{OfflineRecognizer, OfflineRecognizerConfig, OfflineTransducerModelConfig};

use super::pieces::Pieces;
use crate::audio::{pcm, Facts};
use crate::facts;
use crate::locale::Locale;
use crate::log::{NoLog, VoiceLog};
use crate::recognition::{
    ChainedDecode, RecognitionCallback, RecognitionRequest, RecognitionResult, RecognitionSession,
    RecognizerAvailability, RecognizerChoice, RecognizerUnavailable, SpeechToText,
};
use crate::time::{Executor, ThreadExecutor};

/// One loaded model: a whole utterance (16 kHz floats) and its hotwords in, its text out.
pub trait Decoder: Send + Sync {
    fn decode(&self, samples: &[f32], hotwords: &Hotwords) -> Result<String, String>;

    /// How it searches, as loaded: whether the hotwords given to [`Decoder::decode`] reach the search at all. The
    /// voice log reports what was applied, not what was asked for, so a model that loaded without them shows.
    fn search(&self) -> Search;
}

/// How a [`Decoder`] searches.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Search {
    /// `sherpa-onnx`'s `decoding_method`.
    pub method: &'static str,
    /// The `hotwords_score`, when the search takes hotwords; `None` when they are ignored.
    pub hotwords_score: Option<f32>,
}

impl Search {
    /// Greedy search: hotwords are ignored.
    pub const GREEDY: Search = Search {
        method: "greedy_search",
        hotwords_score: None,
    };
    /// Modified beam search with hotwords, as the app loads Parakeet.
    pub const BEAM_WITH_HOTWORDS: Search = Search {
        method: "modified_beam_search",
        hotwords_score: Some(Hotwords::SCORE),
    };
}

/// The words an utterance is biased towards, cleaned from the request's contextual phrases: trimmed, without the
/// separators of `sherpa-onnx`'s hotwords (`/` and line breaks), without repeats (case-insensitive, the first
/// spelling kept) and at most [`Hotwords::MAX`] of them, in the request's order (its most important first), each one
/// followed by its form with a capital when it starts in lower case. The boosted ones ([`Hotwords::BOOSTED_SCORE`])
/// go first: see [`Hotwords::with_boosted`]. Sent as the model's pieces ([`Hotwords::joined_as`]).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Hotwords {
    words: Vec<String>,
    /// The first `boosted` words take [`Hotwords::BOOSTED_SCORE`].
    boosted: usize,
}

impl Hotwords {
    /// More hotwords bias more ordinary speech towards them; the vocabulary sends its best ones first. Counted
    /// before the forms with a capital.
    pub const MAX: usize = 200;
    /// The longest phrase kept, in characters: a hotword is a term, not a sentence.
    pub const MAX_CHARS: usize = 40;
    /// How much a hotword is favoured (`hotwords_score`), per token matched. Sent as the model's pieces, a hotword
    /// matches all its tokens, so it gets the whole bonus: 3.0 inserts «Windows» in ordinary speech (WER 8.1 %),
    /// 2.5 leaves it as greedy search had it (7.5 %, greedy 7.6 %) and 2.0 finds fewer terms.
    pub const SCORE: f32 = 2.5;
    /// The reward per token emitted (`length_reward`, a stream option of sherpa-onnx's TDT beam search since 2.0.2).
    /// Without it the beam search drops whole phrases after a pause (a dictation with 0.5 s pauses kept 27 of 60
    /// «haz commit de los cambios»); 0.5, the value sherpa-onnx's fix measured, keeps 59 with no blank penalty.
    pub const LENGTH_REWARD: f32 = 0.5;
    /// The score of a boosted hotword: the names the user gave that are written as a term (`KoeCode`, a session
    /// called `CodexNew`), which ordinary speech does not say. 5.0 finds more of them and leaves ordinary speech as
    /// it was; boosting a name that is an ordinary word invents it («Motor, Motor, Motor…»), and 7.0 starts dropping
    /// words.
    pub const BOOSTED_SCORE: f32 = 5.0;
    /// How many other segmentations of each hotword's spelling go with it ([`Pieces::alternatives`]), per form
    /// written (a term and its form with a capital each take as many). None: with 4 paths, 4 of them gain one
    /// «worktree» of the user's 3 and lose two «KoeCode» of the commands; they only pay with more paths, which
    /// ordinary speech cannot take ([`Hotwords::PATHS`]). The bench measures them with `--alternatives N`.
    pub const ALTERNATIVES: usize = 0;
    /// The active paths of the beam search (`max_active_paths`). More find more terms, but let a hotword loop through
    /// at the start of an utterance («Windows Windows Windows…», each repetition earning the bonus again): 8 paths
    /// take ordinary speech from 7.5 % to 9.4 % WER, 16 to 11.3 %.
    pub const PATHS: i32 = 4;

    pub fn new<S: AsRef<str>>(phrases: &[S]) -> Self {
        Self::with_boosted(phrases, &[] as &[&str])
    }

    /// The hotwords of `phrases` and `boosted`, the boosted ones first.
    ///
    /// The order works around a bug of sherpa-onnx's hotword graph (k2-fsa/sherpa-onnx#4270, fixed by the open
    /// #4271): when a later hotword raises the score of a start it shares with an earlier one, the earlier one's
    /// nodes below keep the old score, so a hypothesis that enters it and leaves is not refunded and keeps a bonus
    /// for the rest of the utterance. With the higher scores first no later hotword raises a shared start. Once
    /// a sherpa-onnx with the fix is in, the order can go (and its test,
    /// `boosted_hotwords_go_first_until_sherpa_onnx_fixes_4270`).
    pub fn with_boosted<S: AsRef<str>, B: AsRef<str>>(phrases: &[S], boosted: &[B]) -> Self {
        let mut seen = std::collections::HashSet::new();
        let mut words = Vec::new();
        let mut boosted_count = 0;
        let lists = [
            boosted.iter().map(|b| b.as_ref()).collect::<Vec<&str>>(),
            phrases.iter().map(|p| p.as_ref()).collect::<Vec<&str>>(),
        ];
        for (list, phrases) in lists.iter().enumerate() {
            for phrase in phrases {
                let clean = phrase
                    .replace(['/', '\n', '\r'], " ")
                    .split_whitespace()
                    .collect::<Vec<_>>()
                    .join(" ");
                // A word that starts with `:` would read as a score (`KoeCode :5.0`) and make sherpa-onnx drop
                // every hotword of the stream.
                if clean.is_empty()
                    || clean.chars().count() > Self::MAX_CHARS
                    || clean.split(' ').any(|word| word.starts_with(':'))
                {
                    continue;
                }
                if seen.insert(clean.to_lowercase()) {
                    words.push((clean, list == 0));
                }
            }
        }
        words.truncate(Self::MAX);
        // Each term also as a sentence starts it: hotwords match the model's tokens, so their case, and the model
        // writes a term with a capital as often as not («Worktree», `▁W or kt ree`, which «worktree», `▁wor kt ree`,
        // never meets).
        let mut written = std::collections::HashSet::new();
        let words: Vec<String> = words
            .into_iter()
            .flat_map(|(word, boosted)| {
                let capital = (capitalized(&word) != word).then(|| capitalized(&word));
                [Some(word), capital]
                    .into_iter()
                    .flatten()
                    .map(move |w| (w, boosted))
            })
            .filter(|(w, _)| written.insert(w.clone()))
            .map(|(w, boosted)| {
                if boosted {
                    boosted_count += 1;
                }
                w
            })
            .collect();
        // A hotword that another one starts with goes (as written: hotwords match the model's tokens, so their
        // case). sherpa-onnx's beam searches walk the hotword graph in non-strict mode, which goes back to the root
        // as soon as a hotword ends, even where a longer one goes on: with «Koe» and «KoeCode» both, «KoeCode» never
        // got past «Koe» («Koe Code», «Koe Koe»). The longer one keeps the shorter one's bonus while it matches. To
        // go once sherpa-onnx's graph goes on through a longer hotword.
        let starts_another = |w: &String| {
            words
                .iter()
                .any(|other| other != w && other.starts_with(w.as_str()))
        };
        let keep: Vec<bool> = words.iter().map(|w| !starts_another(w)).collect();
        let boosted = keep[..boosted_count].iter().filter(|k| **k).count();
        let words: Vec<String> = words
            .into_iter()
            .zip(keep)
            .filter_map(|(w, k)| k.then_some(w))
            .collect();
        Self { boosted, words }
    }

    /// How many of them are boosted.
    pub fn boosted(&self) -> usize {
        self.boosted
    }

    pub fn is_empty(&self) -> bool {
        self.words.is_empty()
    }

    pub fn len(&self) -> usize {
        self.words.len()
    }

    pub fn words(&self) -> &[String] {
        &self.words
    }

    /// As `sherpa-onnx` takes them for one stream, in text: separated by `/`, a boosted one with its score
    /// (`KoeCode :5.0`).
    pub fn joined(&self) -> String {
        self.written(None, Self::BOOSTED_SCORE, 0)
    }

    /// As [`Hotwords::joined`], each one as the model's pieces (`▁Ko e C ode :5.0`), so sherpa-onnx matches the
    /// tokens the model writes; one with a character that is no piece goes in text.
    pub fn joined_as(&self, pieces: &Pieces) -> String {
        self.written(Some(pieces), Self::BOOSTED_SCORE, Self::ALTERNATIVES)
    }

    /// As sent to `sherpa-onnx`: as `pieces` when given, else in text, the boosted ones with `boosted_score`, each
    /// followed by `alternatives` other segmentations of it with its score (the bench compares both with it). The
    /// boosted ones' lines all go before the others' (k2-fsa/sherpa-onnx#4270, [`Hotwords::with_boosted`]).
    pub fn written(
        &self,
        pieces: Option<&Pieces>,
        boosted_score: f32,
        alternatives: usize,
    ) -> String {
        let write = |w: &str| -> Vec<String> {
            match pieces.and_then(|p| p.split(w).map(|split| (p, split))) {
                // A piece that starts with `:` would read as a score.
                Some((p, split)) if !split.iter().any(|piece| piece.starts_with(':')) => {
                    std::iter::once(split)
                        .chain(p.alternatives(w, alternatives))
                        .map(|line| line.join(" "))
                        .collect()
                }
                _ => vec![w.to_string()],
            }
        };
        self.words
            .iter()
            .enumerate()
            .flat_map(|(i, w)| {
                write(w).into_iter().map(move |line| {
                    if i < self.boosted {
                        format!("{line} :{boosted_score:.1}")
                    } else {
                        line
                    }
                })
            })
            .collect::<Vec<_>>()
            .join("/")
    }
}

/// `word` with its first letter in capitals.
fn capitalized(word: &str) -> String {
    let mut chars = word.chars();
    chars.next().map_or_else(String::new, |first| {
        first.to_uppercase().chain(chars).collect()
    })
}

/// Loads the model of a folder.
pub type Loader = Box<dyn Fn(&Path) -> Result<Box<dyn Decoder>, String> + Send + Sync>;
/// The model's installed folder now, or `None` (the model store's `installed_dir`).
pub type InstalledDir = Arc<dyn Fn() -> Option<PathBuf> + Send + Sync>;
/// Runs a task once a duration passed (a timer thread; by hand in the tests).
pub type Deadline = Arc<dyn Fn(Duration, Box<dyn FnOnce() + Send>) + Send + Sync>;

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(PoisonError::into_inner)
}

struct Loaded {
    dir: PathBuf,
    decoder: Box<dyn Decoder>,
}

struct Inner {
    installed_dir: InstalledDir,
    loader: Loader,
    decodes: Arc<dyn Executor>,
    deadline: Deadline,
    log: Arc<dyn VoiceLog>,
    /// Held during a decode: `release` waits for the one in progress.
    loaded: Mutex<Option<Loaded>>,
}

/// See the module.
pub struct ParakeetSpeechToText {
    inner: Arc<Inner>,
}

impl ParakeetSpeechToText {
    /// Parakeet's threads, as Android's.
    pub const DEFAULT_THREADS: i32 = 4;
    /// Swift's state watchdog for `transcribing`: no progress by then (a piece decoded, the result) is a failure.
    pub const TIMEOUT: Duration = Duration::from_secs(20);
    /// The failure of a session finished after `release`.
    pub const NOT_LOADED: &'static str = "model not loaded";
    /// The failure of a transcription without progress for [`ParakeetSpeechToText::TIMEOUT`].
    pub const TIMED_OUT: &'static str = "transcription timed out";
    /// The 25 European languages Parakeet TDT 0.6B v3 transcribes (its model card).
    pub const LANGUAGES: [&'static str; 25] = [
        "bg", "hr", "cs", "da", "nl", "en", "et", "fi", "fr", "de", "el", "hu", "it", "lv", "lt",
        "mt", "pl", "pt", "ro", "sk", "sl", "es", "sv", "ru", "uk",
    ];

    /// The real one: `sherpa-onnx`, a `koe-parakeet` thread, timer threads for the deadline.
    pub fn new(installed_dir: InstalledDir, log: Arc<dyn VoiceLog>) -> std::io::Result<Self> {
        Ok(Self::with_parts(
            installed_dir,
            sherpa_loader(Self::DEFAULT_THREADS),
            Arc::new(ThreadExecutor::new("koe-parakeet")?),
            thread_deadline(),
            log,
        ))
    }

    /// With its parts given: the tests' decoder, executor and deadline.
    pub fn with_parts(
        installed_dir: InstalledDir,
        loader: Loader,
        decodes: Arc<dyn Executor>,
        deadline: Deadline,
        log: Arc<dyn VoiceLog>,
    ) -> Self {
        Self {
            inner: Arc::new(Inner {
                installed_dir,
                loader,
                decodes,
                deadline,
                log,
                loaded: Mutex::new(None),
            }),
        }
    }

    /// Whether the model is loaded now.
    pub fn is_loaded(&self) -> bool {
        lock(&self.inner.loaded).is_some()
    }
}

/// A timer thread per deadline.
pub fn thread_deadline() -> Deadline {
    Arc::new(|after, task| {
        let _ = std::thread::Builder::new()
            .name("koe-parakeet-deadline".into())
            .spawn(move || {
                std::thread::sleep(after);
                task();
            });
    })
}

/// The BPE vocabulary `sherpa-onnx` needs to take hotwords at all, and splits a hotword given in text with (one with a
/// character that is no piece: the others go as [`Pieces`]). The model ships none: it is derived from `tokens.txt`
/// (`piece id` per line) with each piece's score minus its id, the merge order of a SentencePiece BPE model.
pub const BPE_VOCAB: &str = "bpe.vocab";

/// [`BPE_VOCAB`]'s text for a `tokens.txt`.
pub fn bpe_vocab(tokens: &str) -> String {
    let mut out = String::with_capacity(tokens.len());
    for line in tokens.lines() {
        if let Some((piece, id)) = line.rsplit_once(' ') {
            if let Ok(id) = id.trim().parse::<i64>() {
                out.push_str(piece);
                out.push('\t');
                out.push_str(&(-id).to_string());
                out.push('\n');
            }
        }
    }
    out
}

/// Writes [`BPE_VOCAB`] next to the model when it is missing (the model store checks only its own files), through
/// a temporary file so a half-written one is never read. An error when it cannot (no `tokens.txt`, a folder that
/// cannot be written): the model then loads without hotwords.
pub fn ensure_bpe_vocab(dir: &Path) -> Result<PathBuf, String> {
    let path = dir.join(BPE_VOCAB);
    if path.is_file() {
        return Ok(path);
    }
    let tokens =
        std::fs::read_to_string(dir.join("tokens.txt")).map_err(|e| format!("tokens.txt: {e}"))?;
    let partial = dir.join(format!("{BPE_VOCAB}.part"));
    std::fs::write(&partial, bpe_vocab(&tokens)).map_err(|e| format!("{BPE_VOCAB}: {e}"))?;
    std::fs::rename(&partial, &path).map_err(|e| format!("{BPE_VOCAB}: {e}"))?;
    Ok(path)
}

/// Loads Parakeet from its folder with `sherpa-onnx`: a transducer with `nemo_transducer`, modified beam search with
/// per-utterance hotwords. Without [`BPE_VOCAB`] (see [`ensure_bpe_vocab`]) or the model's pieces, greedy search and
/// no hotwords, as before them: recognition never fails for want of the vocabulary.
pub fn sherpa_loader(threads: i32) -> Loader {
    Box::new(move |dir: &Path| {
        let file = |name: &str| Some(dir.join(name).to_string_lossy().into_owned());
        let bpe = ensure_bpe_vocab(dir).ok();
        let mut config = OfflineRecognizerConfig::default();
        config.feat_config.sample_rate = pcm::SAMPLE_RATE as i32;
        config.feat_config.feature_dim = 80;
        config.model_config.transducer = OfflineTransducerModelConfig {
            encoder: file("encoder.int8.onnx"),
            decoder: file("decoder.int8.onnx"),
            joiner: file("joiner.int8.onnx"),
        };
        config.model_config.tokens = file("tokens.txt");
        config.model_config.model_type = Some("nemo_transducer".into());
        config.model_config.num_threads = threads;
        config.model_config.provider = Some("cpu".into());
        let pieces = bpe.as_ref().and_then(|_| Pieces::load(dir).ok());
        let hotwords = pieces.is_some();
        if let (Some(bpe), true) = (bpe, hotwords) {
            config.decoding_method = Some("modified_beam_search".into());
            config.max_active_paths = Hotwords::PATHS;
            config.hotwords_score = Hotwords::SCORE;
            config.model_config.modeling_unit = Some("bpe".into());
            config.model_config.bpe_vocab = Some(bpe.to_string_lossy().into_owned());
        } else {
            config.decoding_method = Some("greedy_search".into());
        }
        let recognizer = OfflineRecognizer::create(&config)
            .ok_or_else(|| format!("sherpa-onnx could not load Parakeet from {}", dir.display()))?;
        Ok(Box::new(SherpaDecoder { recognizer, pieces }) as Box<dyn Decoder>)
    })
}

struct SherpaDecoder {
    recognizer: OfflineRecognizer,
    /// The model's pieces, when it loaded with beam search and the BPE vocabulary, so it takes hotwords.
    pieces: Option<Pieces>,
}

impl Decoder for SherpaDecoder {
    fn search(&self) -> Search {
        if self.pieces.is_some() {
            Search::BEAM_WITH_HOTWORDS
        } else {
            Search::GREEDY
        }
    }

    fn decode(&self, samples: &[f32], hotwords: &Hotwords) -> Result<String, String> {
        let stream = match &self.pieces {
            Some(pieces) if !hotwords.is_empty() => self
                .recognizer
                .create_stream_with_hotwords(&hotwords.joined_as(pieces)),
            _ => self.recognizer.create_stream(),
        };
        if self.pieces.is_some() {
            stream.set_option("length_reward", &Hotwords::LENGTH_REWARD.to_string());
        }
        stream.accept_waveform(pcm::SAMPLE_RATE as i32, samples);
        self.recognizer.decode(&stream);
        stream
            .get_result()
            .map(|r| r.text)
            .ok_or_else(|| "no result".to_string())
    }
}

impl SpeechToText for ParakeetSpeechToText {
    fn kind(&self) -> RecognizerChoice {
        RecognizerChoice::Parakeet
    }

    fn availability(&self, locale: &Locale) -> Result<RecognizerAvailability, String> {
        Ok(if !Self::LANGUAGES.contains(&locale.language()) {
            RecognizerAvailability::Unsupported(format!(
                "Parakeet v3 does not transcribe {}",
                locale.language()
            ))
        } else if (self.inner.installed_dir)().is_none() {
            RecognizerAvailability::NeedsModel
        } else {
            RecognizerAvailability::Ready
        })
    }

    fn prepare(&self, locale: &Locale) -> Result<(), RecognizerUnavailable> {
        let availability = self
            .availability(locale)
            .unwrap_or_else(RecognizerAvailability::Unsupported);
        if availability != RecognizerAvailability::Ready {
            return Err(RecognizerUnavailable::new(availability));
        }
        let dir = (self.inner.installed_dir)()
            .ok_or_else(|| RecognizerUnavailable::new(RecognizerAvailability::NeedsModel))?;
        let mut loaded = lock(&self.inner.loaded);
        if loaded.as_ref().is_some_and(|l| l.dir == dir) {
            return Ok(());
        }
        *loaded = None;
        let started = Instant::now();
        let decoder = (self.inner.loader)(&dir).map_err(|e| {
            RecognizerUnavailable::new(RecognizerAvailability::Unsupported(format!(
                "Parakeet failed to load: {e}"
            )))
        })?;
        self.inner.log.log(
            "parakeet_loaded",
            facts![
                ("dir", dir.to_string_lossy().into_owned()),
                ("ms", started.elapsed().as_millis() as u64),
                ("threads", Self::DEFAULT_THREADS),
            ],
        );
        *loaded = Some(Loaded { dir, decoder });
        Ok(())
    }

    fn open(
        &self,
        request: RecognitionRequest,
        callback: Arc<dyn RecognitionCallback>,
    ) -> Result<Box<dyn RecognitionSession>, RecognizerUnavailable> {
        Ok(Box::new(Session {
            inner: self.inner.clone(),
            hotwords: Arc::new(Hotwords::with_boosted(
                &request.contextual_phrases,
                &request.boosted_phrases,
            )),
            callback,
            chain: ChainedDecode::default(),
            written: 0,
            finished: false,
            cancelled: Arc::new(AtomicBool::new(false)),
            results: Arc::default(),
            progress: Arc::new(AtomicU64::new(0)),
        }))
    }

    /// Frees the model; `prepare` loads it again. A decode in progress finishes first.
    fn release(&self) {
        let freed = lock(&self.inner.loaded).take().is_some();
        if freed {
            self.inner.log.log("parakeet_released", Facts::new());
        }
    }
}

impl Default for ParakeetSpeechToText {
    /// Without a model, nothing loads (a placeholder for the tests of other pieces).
    fn default() -> Self {
        Self::with_parts(
            Arc::new(|| None),
            Box::new(|_| Err("no model".into())),
            Arc::new(InlineExecutor),
            Arc::new(|_, _| {}),
            Arc::new(NoLog),
        )
    }
}

struct InlineExecutor;

impl Executor for InlineExecutor {
    fn execute(&self, task: Box<dyn FnOnce() + Send>) {
        task();
    }
}

/// One utterance: its audio cut into pieces of at most 25 s as it comes ([`ChainedDecode`]), each decoded on the
/// decoder thread while the user keeps talking, and the texts joined once it finishes.
struct Session {
    inner: Arc<Inner>,
    /// The same for every piece of the utterance.
    hotwords: Arc<Hotwords>,
    callback: Arc<dyn RecognitionCallback>,
    chain: ChainedDecode,
    /// Samples written, for the facts.
    written: usize,
    finished: bool,
    cancelled: Arc<AtomicBool>,
    /// The pieces' results, in order (written on the decoder thread).
    results: Arc<Mutex<Vec<RecognitionResult>>>,
    /// Pieces decoded so far: the deadline only fails a transcription that made no progress.
    progress: Arc<AtomicU64>,
}

impl RecognitionSession for Session {
    fn write(&mut self, samples: &[i16]) {
        if self.finished || self.cancelled.load(Ordering::SeqCst) {
            return;
        }
        self.written += samples.len();
        for piece in self.chain.write(samples) {
            let inner = self.inner.clone();
            let cancelled = self.cancelled.clone();
            let results = self.results.clone();
            let progress = self.progress.clone();
            let hotwords = self.hotwords.clone();
            self.inner.decodes.execute(Box::new(move || {
                if cancelled.load(Ordering::SeqCst) {
                    return;
                }
                let result = decode(&inner, &piece, &hotwords);
                lock(&results).push(result);
                progress.fetch_add(1, Ordering::SeqCst);
            }));
        }
    }

    fn finish(&mut self) {
        if self.finished || self.cancelled.load(Ordering::SeqCst) {
            return;
        }
        self.finished = true;
        let rest = self.chain.rest();
        // Exactly one result per session: the decodes' or the deadline's, whichever comes first.
        let delivered = Arc::new(AtomicBool::new(false));
        let deliver: Deliver = {
            let delivered = delivered.clone();
            let cancelled = self.cancelled.clone();
            let callback = self.callback.clone();
            Arc::new(move |result: RecognitionResult| {
                if !cancelled.load(Ordering::SeqCst) && !delivered.swap(true, Ordering::SeqCst) {
                    callback.on_result(result);
                }
            })
        };
        watch(
            self.inner.deadline.clone(),
            self.progress.clone(),
            self.progress.load(Ordering::SeqCst),
            delivered.clone(),
            deliver.clone(),
            pcm::samples_to_ms(self.written as i64),
        );
        let inner = self.inner.clone();
        let cancelled = self.cancelled.clone();
        let results = self.results.clone();
        let hotwords = self.hotwords.clone();
        self.inner.decodes.execute(Box::new(move || {
            if cancelled.load(Ordering::SeqCst) || delivered.load(Ordering::SeqCst) {
                return;
            }
            let mut results = std::mem::take(&mut *lock(&results));
            if !rest.is_empty() || results.is_empty() {
                results.push(decode(&inner, &rest, &hotwords));
            }
            deliver(RecognitionResult::join(results));
        }));
    }

    fn cancel(&mut self) {
        self.cancelled.store(true, Ordering::SeqCst);
        self.chain.rest();
    }
}

/// Delivers a session's one result.
type Deliver = Arc<dyn Fn(RecognitionResult) + Send + Sync>;

/// Fails the transcription with [`ParakeetSpeechToText::TIMED_OUT`] once [`ParakeetSpeechToText::TIMEOUT`] passes
/// without progress since `seen`; with progress it watches again from there. Nothing once delivered.
fn watch(
    deadline: Deadline,
    progress: Arc<AtomicU64>,
    seen: u64,
    delivered: Arc<AtomicBool>,
    deliver: Deliver,
    audio_ms: i64,
) {
    let again = deadline.clone();
    deadline(
        ParakeetSpeechToText::TIMEOUT,
        Box::new(move || {
            if delivered.load(Ordering::SeqCst) {
                return;
            }
            let now = progress.load(Ordering::SeqCst);
            if now != seen {
                return watch(again, progress, now, delivered, deliver, audio_ms);
            }
            deliver(RecognitionResult::Failed {
                error: ParakeetSpeechToText::TIMED_OUT.into(),
                facts: facts![
                    ("recognizer", "parakeet"),
                    ("audio_ms", audio_ms),
                    (
                        "timeout_ms",
                        ParakeetSpeechToText::TIMEOUT.as_millis() as u64
                    ),
                ],
            });
        }),
    );
}

fn decode(inner: &Inner, samples: &[i16], hotwords: &Hotwords) -> RecognitionResult {
    let loaded = lock(&inner.loaded);
    let Some(loaded) = loaded.as_ref() else {
        return RecognitionResult::Failed {
            error: ParakeetSpeechToText::NOT_LOADED.into(),
            facts: facts![("recognizer", "parakeet")],
        };
    };
    let started = Instant::now();
    let audio_ms = pcm::samples_to_ms(samples.len() as i64);
    let search = loaded.decoder.search();
    match loaded.decoder.decode(&pcm::to_floats(samples), hotwords) {
        Ok(text) => {
            let mut facts = facts![
                ("recognizer", "parakeet"),
                ("decode_ms", started.elapsed().as_millis() as u64),
                ("audio_ms", audio_ms),
                ("decoding", search.method),
            ];
            // What the search applied: none when it ignores them, however many were asked for.
            match search.hotwords_score {
                Some(score) if !hotwords.is_empty() => {
                    facts.insert("hotwords".into(), (hotwords.len() as u64).into());
                    facts.insert("hotwords_score".into(), f64::from(score).into());
                    if hotwords.boosted() > 0 {
                        facts.insert(
                            "hotwords_boosted".into(),
                            (hotwords.boosted() as u64).into(),
                        );
                        facts.insert(
                            "hotwords_boosted_score".into(),
                            f64::from(Hotwords::BOOSTED_SCORE).into(),
                        );
                    }
                }
                Some(_) => {
                    facts.insert("hotwords".into(), 0u64.into());
                }
                None => {
                    facts.insert("hotwords".into(), 0u64.into());
                    if !hotwords.is_empty() {
                        facts.insert("hotwords_ignored".into(), (hotwords.len() as u64).into());
                    }
                }
            }
            RecognitionResult::of(Some(&text), facts)
        }
        Err(e) => RecognitionResult::Failed {
            error: format!("decode failed: {e}"),
            facts: facts![("recognizer", "parakeet"), ("audio_ms", audio_ms)],
        },
    }
}
