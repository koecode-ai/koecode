//! The real services of `sherpa-onnx`. Android tests them only on the device (`VoicePipelineDeviceTest`),
//! so these are our own: Parakeet's rules (load on activation, free on deactivation, one result per session, 20 s)
//! over a fake decoder; the TTS's choice of voice over a fake model folder; and, with the real models, Silero over
//! the three-phrase WAV (its model is in the repo) and Parakeet and the TTS (ignored unless asked for: they need the
//! downloaded models, `scripts/voice-feasibility.sh` fetches them; `cargo test -p koe-voice -- --ignored`).

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use crate::audio::{pcm, wav, SegmenterEvent, SpeechDetector, UtteranceSegmenter, VadConfig};
use crate::catalog::{self, ModelArchive};
use crate::locale::Locale;
use crate::log::NoLog;
use crate::recognition::{
    ChainedDecode, RecognitionCallback, RecognitionRequest, RecognitionResult, RecognitionSession,
    RecognizerAvailability, SpeechToText,
};
use crate::sherpa::parakeet::{bpe_vocab, ensure_bpe_vocab, Deadline, Loader, BPE_VOCAB};
use crate::sherpa::Pieces;
use crate::sherpa::{Decoder, Hotwords, ParakeetSpeechToText, Search, SherpaTts, SileroVad};
use crate::speech::{SpeechSettings, TextToSpeechEngine};
use crate::testing::ManualExecutor;
use crate::text::word_error_rate;

fn es() -> Locale {
    Locale::for_language_tag("es-ES")
}

// Parakeet over a fake decoder

struct Decodes {
    loads: AtomicUsize,
    heard: Mutex<Vec<usize>>,
    /// The hotwords of each decode, in order.
    hotwords: Mutex<Vec<Hotwords>>,
    answer: Mutex<Result<String, String>>,
    /// How the fake says it searches.
    search: Mutex<Search>,
}

struct FakeDecoder(Arc<Decodes>);

impl Decoder for FakeDecoder {
    fn search(&self) -> Search {
        *self.0.search.lock().unwrap()
    }

    fn decode(&self, samples: &[f32], hotwords: &Hotwords) -> Result<String, String> {
        self.0.heard.lock().unwrap().push(samples.len());
        self.0.hotwords.lock().unwrap().push(hotwords.clone());
        self.0.answer.lock().unwrap().clone()
    }
}

#[derive(Default)]
struct Results(Mutex<Vec<RecognitionResult>>);

impl RecognitionCallback for Results {
    fn on_result(&self, result: RecognitionResult) {
        self.0.lock().unwrap().push(result);
    }
}

impl Results {
    fn all(&self) -> Vec<RecognitionResult> {
        self.0.lock().unwrap().clone()
    }
}

type Timers = Arc<Mutex<Vec<(Duration, Box<dyn FnOnce() + Send>)>>>;

struct ParakeetRig {
    decodes: Arc<Decodes>,
    installed: Arc<Mutex<Option<PathBuf>>>,
    executor: Arc<ManualExecutor>,
    timers: Timers,
    stt: ParakeetSpeechToText,
}

impl ParakeetRig {
    fn new() -> Self {
        let decodes = Arc::new(Decodes {
            loads: AtomicUsize::new(0),
            heard: Mutex::default(),
            hotwords: Mutex::default(),
            answer: Mutex::new(Ok(" haz commit de los cambios ".into())),
            search: Mutex::new(Search::BEAM_WITH_HOTWORDS),
        });
        let installed = Arc::new(Mutex::new(Some(PathBuf::from("/models/parakeet"))));
        let executor = Arc::new(ManualExecutor::new());
        let timers: Timers = Arc::default();
        let loader: Loader = {
            let decodes = decodes.clone();
            Box::new(move |_dir: &Path| {
                decodes.loads.fetch_add(1, Ordering::SeqCst);
                Ok(Box::new(FakeDecoder(decodes.clone())) as Box<dyn Decoder>)
            })
        };
        let deadline: Deadline = {
            let timers = timers.clone();
            Arc::new(move |after, task| timers.lock().unwrap().push((after, task)))
        };
        let dir = installed.clone();
        let stt = ParakeetSpeechToText::with_parts(
            Arc::new(move || dir.lock().unwrap().clone()),
            loader,
            executor.clone(),
            deadline,
            Arc::new(NoLog),
        );
        Self {
            decodes,
            installed,
            executor,
            timers,
            stt,
        }
    }

    fn fire_timers(&self) {
        let timers: Vec<_> = self.timers.lock().unwrap().drain(..).collect();
        for (_, task) in timers {
            task();
        }
    }

    /// One utterance: a pre-roll and the speech, finished.
    fn utterance(&self, results: &Arc<Results>) {
        let mut session = self
            .stt
            .open(RecognitionRequest::new(es()), results.clone())
            .unwrap();
        session.write(&[1; 6_400]);
        session.write(&[2; 16_000]);
        session.finish();
    }
}

#[test]
fn parakeet_is_ready_only_with_its_model_and_in_its_languages() {
    let rig = ParakeetRig::new();
    assert_eq!(
        Ok(RecognizerAvailability::Ready),
        rig.stt.availability(&es())
    );
    assert!(matches!(
        rig.stt.availability(&Locale::for_language_tag("ja-JP")),
        Ok(RecognizerAvailability::Unsupported(_))
    ));
    *rig.installed.lock().unwrap() = None;
    assert_eq!(
        Ok(RecognizerAvailability::NeedsModel),
        rig.stt.availability(&es())
    );
    let error = rig.stt.prepare(&es()).unwrap_err();
    assert_eq!(RecognizerAvailability::NeedsModel, error.availability);
    assert_eq!(0, rig.decodes.loads.load(Ordering::SeqCst));
}

#[test]
fn parakeet_loads_when_voice_starts_once_and_frees_when_it_ends() {
    let rig = ParakeetRig::new();
    assert!(!rig.stt.is_loaded());
    rig.stt.prepare(&es()).unwrap();
    rig.stt.prepare(&es()).unwrap();
    assert!(rig.stt.is_loaded());
    assert_eq!(1, rig.decodes.loads.load(Ordering::SeqCst));
    rig.stt.release();
    assert!(!rig.stt.is_loaded());
    rig.stt.prepare(&es()).unwrap();
    assert_eq!(2, rig.decodes.loads.load(Ordering::SeqCst));
}

#[test]
fn one_decode_of_the_whole_utterance_gives_one_trimmed_result() {
    let rig = ParakeetRig::new();
    rig.stt.prepare(&es()).unwrap();
    let results = Arc::new(Results::default());
    rig.utterance(&results);
    assert!(results.all().is_empty());
    rig.executor.drain();
    assert_eq!(vec![22_400], *rig.decodes.heard.lock().unwrap());
    let all = results.all();
    assert_eq!(1, all.len());
    let RecognitionResult::Transcribed { text, facts } = &all[0] else {
        panic!("{all:?}");
    };
    assert_eq!("haz commit de los cambios", text);
    assert_eq!(
        Some(&serde_json::json!("parakeet")),
        facts.get("recognizer")
    );
    assert_eq!(Some(&serde_json::json!(1_400)), facts.get("audio_ms"));
    // The deadline that fires afterwards finds it delivered.
    assert_eq!(
        ParakeetSpeechToText::TIMEOUT,
        rig.timers.lock().unwrap()[0].0
    );
    assert_eq!(Duration::from_secs(20), ParakeetSpeechToText::TIMEOUT);
    rig.fire_timers();
    assert_eq!(1, results.all().len());
}

#[test]
fn an_empty_transcription_or_a_decode_error_fails() {
    let rig = ParakeetRig::new();
    rig.stt.prepare(&es()).unwrap();
    *rig.decodes.answer.lock().unwrap() = Ok("  ".into());
    let results = Arc::new(Results::default());
    rig.utterance(&results);
    rig.executor.drain();
    *rig.decodes.answer.lock().unwrap() = Err("onnx".into());
    rig.utterance(&results);
    rig.executor.drain();
    let errors: Vec<String> = results
        .all()
        .into_iter()
        .map(|r| match r {
            RecognitionResult::Failed { error, .. } => error,
            other => panic!("{other:?}"),
        })
        .collect();
    assert_eq!(
        vec![
            RecognitionResult::EMPTY.to_string(),
            "decode failed: onnx".to_string()
        ],
        errors
    );
}

#[test]
fn no_result_within_twenty_seconds_fails_once_and_the_late_one_is_dropped() {
    let rig = ParakeetRig::new();
    rig.stt.prepare(&es()).unwrap();
    let results = Arc::new(Results::default());
    rig.utterance(&results);
    rig.fire_timers();
    rig.executor.drain();
    let all = results.all();
    assert_eq!(1, all.len(), "{all:?}");
    assert!(
        matches!(&all[0], RecognitionResult::Failed { error, .. } if error == ParakeetSpeechToText::TIMED_OUT)
    );
}

/// A dictation of `seconds`, written as the capture does (frames of a second): its session, not finished.
fn dictation(
    rig: &ParakeetRig,
    results: &Arc<Results>,
    seconds: usize,
) -> Box<dyn RecognitionSession> {
    let mut session = rig
        .stt
        .open(RecognitionRequest::new(es()), results.clone())
        .unwrap();
    for _ in 0..seconds {
        session.write(&[5; 16_000]);
    }
    session
}

fn text_of(result: &RecognitionResult) -> &str {
    match result {
        RecognitionResult::Transcribed { text, .. } => text,
        other => panic!("{other:?}"),
    }
}

/// A dictation longer than 25 s is decoded in pieces while it is spoken, none longer than 25 s, and its texts come
/// joined in order in one result.
#[test]
fn a_long_dictation_is_decoded_in_pieces_as_it_comes_and_joined_in_order() {
    let rig = ParakeetRig::new();
    rig.stt.prepare(&es()).unwrap();
    let results = Arc::new(Results::default());
    let mut session = dictation(&rig, &results, 60);
    // Two pieces wait for the decoder while the user still talks.
    assert_eq!(2, rig.executor.pending());
    for text in ["uno", "dos"] {
        *rig.decodes.answer.lock().unwrap() = Ok(format!(" {text} "));
        rig.executor.run_next();
    }
    assert!(results.all().is_empty());
    session.finish();
    *rig.decodes.answer.lock().unwrap() = Ok("tres".into());
    rig.executor.drain();
    let heard = rig.decodes.heard.lock().unwrap().clone();
    assert_eq!(3, heard.len());
    assert!(heard
        .iter()
        .all(|&n| n <= pcm::seconds_to_samples(ChainedDecode::PIECE_SEC)));
    assert_eq!(60 * 16_000, heard.iter().sum::<usize>());
    let all = results.all();
    assert_eq!(1, all.len());
    assert_eq!("uno dos tres", text_of(&all[0]));
    assert_eq!(Some(&serde_json::json!(3)), all[0].facts().get("pieces"));
}

/// The request's contextual phrases are the hotwords of every piece of its utterance, cleaned; a request without
/// them decodes without hotwords.
#[test]
fn every_piece_of_an_utterance_decodes_with_the_requests_hotwords() {
    let rig = ParakeetRig::new();
    rig.stt.prepare(&es()).unwrap();
    let results = Arc::new(Results::default());
    let mut request = RecognitionRequest::new(es());
    request.contextual_phrases = vec![
        "KoeCode".into(),
        " worktree ".into(),
        "koecode".into(),
        "a/b".into(),
    ];
    let mut session = rig.stt.open(request, results.clone()).unwrap();
    for _ in 0..60 {
        session.write(&[5; 16_000]);
    }
    session.finish();
    rig.executor.drain();
    let expected = Hotwords::new(&["KoeCode", "worktree", "a b"]);
    assert_eq!(vec![expected; 3], *rig.decodes.hotwords.lock().unwrap());
    let facts = results.all()[0].facts().clone();
    // With the forms with a capital: «Worktree», «A b».
    assert_eq!(Some(&serde_json::json!(5)), facts.get("hotwords"));
    assert_eq!(
        Some(&serde_json::json!("modified_beam_search")),
        facts.get("decoding")
    );
    assert_eq!(Some(&serde_json::json!(2.5)), facts.get("hotwords_score"));
    assert_eq!(None, facts.get("hotwords_boosted"));

    // The boosted ones reach the decoder first, and the log counts them with their score.
    let results = Arc::new(Results::default());
    let mut request = RecognitionRequest::new(es());
    request.contextual_phrases = vec!["worktree".into(), "KoeCode".into()];
    request.boosted_phrases = vec!["KoeCode".into()];
    rig.decodes.hotwords.lock().unwrap().clear();
    let mut session = rig.stt.open(request, results.clone()).unwrap();
    session.write(&[5; 16_000]);
    session.finish();
    rig.executor.drain();
    assert_eq!(
        vec![Hotwords::with_boosted(&["worktree"], &["KoeCode"])],
        *rig.decodes.hotwords.lock().unwrap()
    );
    let facts = results.all()[0].facts().clone();
    assert_eq!(Some(&serde_json::json!(3)), facts.get("hotwords"));
    assert_eq!(Some(&serde_json::json!(1)), facts.get("hotwords_boosted"));
    assert_eq!(
        Some(&serde_json::json!(5.0)),
        facts.get("hotwords_boosted_score")
    );

    rig.decodes.hotwords.lock().unwrap().clear();
    rig.utterance(&results);
    rig.executor.drain();
    assert_eq!(
        vec![Hotwords::default()],
        *rig.decodes.hotwords.lock().unwrap()
    );
}

/// A model loaded without its BPE vocabulary searches greedily and ignores every hotword: the voice log must say so,
/// not count the list it was given as if it had been used.
#[test]
fn hotwords_a_greedy_model_ignores_are_logged_as_ignored_not_applied() {
    let rig = ParakeetRig::new();
    *rig.decodes.search.lock().unwrap() = Search::GREEDY;
    rig.stt.prepare(&es()).unwrap();
    rig.executor.drain();
    let results = Arc::new(Results::default());
    let mut request = RecognitionRequest::new(es());
    request.contextual_phrases = vec!["KoeCode".into(), "Tauri".into()];
    let mut session = rig.stt.open(request, results.clone()).unwrap();
    session.write(&[5; 16_000]);
    session.finish();
    rig.executor.drain();
    let facts = results.all()[0].facts().clone();
    assert_eq!(
        Some(&serde_json::json!("greedy_search")),
        facts.get("decoding")
    );
    assert_eq!(Some(&serde_json::json!(0)), facts.get("hotwords"));
    assert_eq!(Some(&serde_json::json!(2)), facts.get("hotwords_ignored"));
    assert_eq!(None, facts.get("hotwords_score"));
}

/// Hotwords are terms: trimmed, without `sherpa-onnx`'s separators, without repeats whatever their case (the first
/// spelling kept), none longer than 40 characters nor with a word that would read as a score (`:5`), and at most
/// 200, the first ones kept; each one followed by its form with a capital when it starts in lower case.
#[test]
fn hotwords_are_clean_terms_in_their_order() {
    let words = Hotwords::new(&[
        "  Batch   Runner ",
        "",
        "TestFlight",
        "testflight",
        "line\nbreak",
        "x/y",
        "nota :5",
        &"a".repeat(41),
        "élite",
    ]);
    assert_eq!(
        &[
            "Batch Runner",
            "TestFlight",
            "line break",
            "Line break",
            "x y",
            "X y",
            "élite",
            "Élite"
        ],
        words.words()
    );
    assert_eq!(
        "Batch Runner/TestFlight/line break/Line break/x y/X y/élite/Élite",
        words.joined()
    );
    // At most MAX terms, counted before their forms.
    let many: Vec<String> = (0..250).map(|n| format!("Term{n:03}")).collect();
    let kept = Hotwords::new(&many);
    assert_eq!(Hotwords::MAX, kept.len());
    assert_eq!("Term199", kept.words()[199]);
    let lower: Vec<String> = (0..250).map(|n| format!("term{n:03}")).collect();
    let kept = Hotwords::new(&lower);
    assert_eq!(2 * Hotwords::MAX, kept.len());
    assert_eq!(["term199", "Term199"], kept.words()[398..]);
}

/// A hotword goes to sherpa-onnx as the model's pieces: from its characters (a word start before each word), the
/// two neighbours whose union is the piece with the lowest id merge, the leftmost of equals, until no union is a
/// piece. A character that is no piece leaves it in text, and so does a piece that would read as a score.
#[test]
fn hotwords_go_as_the_models_pieces() {
    let pieces =
        Pieces::from_tokens("<unk> 0\n▁ 1\na 2\nb 3\nc 4\n: 5\n▁a 6\nbc 7\nab 8\n▁b 10\nbroken\n");
    // ▁ a b c: ▁a (6) before bc (7) and ab (8); then ▁a bc, whose union is no piece.
    assert_eq!(
        Some(vec!["▁a".to_string(), "bc".into()]),
        pieces.split("abc")
    );
    // ▁ b c ▁ a: ▁a (6), then bc (7) before ▁b (10).
    assert_eq!(
        Some(vec!["▁".to_string(), "bc".into(), "▁a".into()]),
        pieces.split("bc a")
    );
    assert_eq!(None, pieces.split("abd"));
    let hotwords = Hotwords::with_boosted(&["abc", "abd", "a:", "c :"], &["bc"]);
    // «a:» splits ▁a :, a piece that would read as a score; «B» is no piece.
    assert_eq!(
        "▁ bc :5.0/Bc :5.0/▁a bc/Abc/abd/Abd/a:/A:",
        hotwords.written(Some(&pieces), Hotwords::BOOSTED_SCORE, 0)
    );
}

/// Other segmentations of a hotword's spelling: fewer pieces first, then the lower ids; the split itself never, and
/// none for a phrase the pieces cannot write. They go right after their hotword, with its score, the boosted ones'
/// lines before the others'.
#[test]
fn a_hotword_also_goes_in_other_segmentations_of_its_spelling() {
    let pieces =
        Pieces::from_tokens("<unk> 0\n▁ 1\na 2\nb 3\nc 4\n▁a 6\nbc 7\nab 8\n▁ab 9\n▁b 10\n");
    // «abc» splits ▁a bc (▁a is 6, then bc 7). Others with at most one piece more: ▁ab c (2 pieces, ids 13), then
    // ▁ a bc (3 pieces, 10), ▁ ab c and ▁a b c (13 each).
    let alternatives = |w: &str, n: usize| -> Vec<String> {
        pieces
            .alternatives(w, n)
            .iter()
            .map(|p| p.join(" "))
            .collect()
    };
    assert_eq!(
        Some(vec!["▁a".to_string(), "bc".into()]),
        pieces.split("abc")
    );
    assert_eq!(vec!["▁ab c", "▁ a bc", "▁ ab c"], alternatives("abc", 3));
    assert_eq!(Vec::<String>::new(), alternatives("abc", 0));
    assert_eq!(Vec::<String>::new(), alternatives("abd", 3));
    // Each word of a phrase in its own ways, ranked as a whole: ▁a bc ▁ b (4 pieces, ids 17) before ▁ a bc ▁b (20).
    assert_eq!(vec!["▁ab c ▁b", "▁a bc ▁ b"], alternatives("abc b", 2));
    let hotwords = Hotwords::with_boosted(&["abc"], &["bc"]);
    assert_eq!(
        "▁ bc :5.0/▁b c :5.0/Bc :5.0/▁a bc/▁ab c/Abc",
        hotwords.written(Some(&pieces), Hotwords::BOOSTED_SCORE, 1)
    );
}

/// A word whose every substring is a piece is segmented in a bounded time.
#[test]
fn a_long_word_of_single_pieces_is_segmented_in_a_bounded_time() {
    let pieces = Pieces::from_tokens("<unk> 0\n▁ 1\na 2\naa 3\naaa 4\naaaa 5\n▁a 6\n");
    let t = std::time::Instant::now();
    let found = pieces.alternatives(&"a".repeat(40), 4);
    assert_eq!(4, found.len());
    assert!(
        t.elapsed() < std::time::Duration::from_secs(1),
        "{:?}",
        t.elapsed()
    );
}

/// The model's pieces, split as its own SentencePiece tokenizer does (checked against it with
/// `koe-voice-study pieces` on 15,898 words: the same pieces for every word whose characters are pieces).
#[test]
#[ignore = "needs Parakeet's model (scripts/voice-feasibility.sh downloads it)"]
fn hotwords_split_as_the_models_tokenizer_does() {
    let Some(dir) = installed(&catalog::PARAKEET_V3_INT8) else {
        panic!("Parakeet is not installed in {:?}", model_dirs());
    };
    let pieces = Pieces::load(&dir).unwrap();
    let split = |w: &str| pieces.split(w).map(|p| p.join(" "));
    for (word, model) in [
        ("KoeCode", "▁Ko e C ode"),
        ("worktree", "▁wor kt ree"),
        ("Worktree", "▁W or kt ree"),
        ("Hetzner", "▁Het zn er"),
        ("Revisión Codex", "▁Re v isi ón ▁C ode x"),
        ("App Mac", "▁App ▁Mac"),
        ("desktop", "▁des k to p"),
        ("desktop-app", "▁des k to p - app"),
        ("GPLv3", "▁G P L v 3"),
    ] {
        assert_eq!(Some(model.to_string()), split(word), "{word}");
    }
    // `_` is no piece of the model.
    assert_eq!(None, split("pasted_content"));
}

/// The BPE vocabulary `sherpa-onnx` needs for hotwords: each piece of `tokens.txt` with minus its id as its score.
#[test]
fn the_bpe_vocabulary_comes_from_the_tokens() {
    let tokens = "<unk> 0\n▁the 7\n▁Koe 8191\nbroken line\n";
    assert_eq!("<unk>\t0\n▁the\t-7\n▁Koe\t-8191\n", bpe_vocab(tokens));
}

#[test]
fn the_bpe_vocabulary_is_written_once_next_to_the_model_or_not_at_all() {
    let dir = tempfile::tempdir().unwrap();
    // No tokens.txt: nothing to derive it from, and nothing half-written left behind.
    assert!(ensure_bpe_vocab(dir.path()).is_err());
    assert_eq!(0, std::fs::read_dir(dir.path()).unwrap().count());

    std::fs::write(dir.path().join("tokens.txt"), "<unk> 0\n▁the 7\n").unwrap();
    let path = ensure_bpe_vocab(dir.path()).unwrap();
    assert_eq!(dir.path().join(BPE_VOCAB), path);
    assert_eq!(
        "<unk>\t0\n▁the\t-7\n",
        std::fs::read_to_string(&path).unwrap()
    );
    // Already there: kept as it is.
    std::fs::write(&path, "kept").unwrap();
    assert_eq!(path, ensure_bpe_vocab(dir.path()).unwrap());
    assert_eq!("kept", std::fs::read_to_string(&path).unwrap());
}

/// A vocabulary that cannot be written (here a folder stands where its temporary file goes, which no user may write
/// over, root included, unlike a folder without write permission) gives none, and leaves no vocabulary behind.
#[test]
fn a_bpe_vocabulary_that_cannot_be_written_gives_none() {
    let dir = tempfile::tempdir().unwrap();
    std::fs::write(dir.path().join("tokens.txt"), "<unk> 0\n").unwrap();
    std::fs::create_dir(dir.path().join(format!("{BPE_VOCAB}.part"))).unwrap();
    assert!(ensure_bpe_vocab(dir.path()).is_err());
    assert!(!dir.path().join(BPE_VOCAB).exists());
}

/// The 20 s limit is for a decode, not for the dictation: a deadline that finds a piece decoded since waits again,
/// and only one that finds no progress fails.
#[test]
fn a_dictation_whose_pieces_still_decode_does_not_time_out() {
    let rig = ParakeetRig::new();
    rig.stt.prepare(&es()).unwrap();
    let results = Arc::new(Results::default());
    // Two minutes: all its pieces still queued when it ends (the capture outran the decoder).
    let mut session = dictation(&rig, &results, 120);
    session.finish();
    for _ in 0..4 {
        rig.executor.run_next();
        rig.fire_timers();
        assert!(results.all().is_empty(), "{:?}", results.all());
    }
    rig.executor.drain();
    let all = results.all();
    assert_eq!(1, all.len());
    // Each decode heard at most 25 s (the cuts fall at ~20 s in this even audio), and every one is in the text.
    let decodes = rig.decodes.heard.lock().unwrap().len();
    assert!(decodes >= 5, "{decodes}");
    assert_eq!(
        vec!["haz commit de los cambios"; decodes].join(" "),
        text_of(&all[0])
    );
    rig.fire_timers();
    assert_eq!(1, results.all().len());

    // A decode that hangs: no progress since the last deadline, and it fails once.
    let stuck = Arc::new(Results::default());
    let mut session = dictation(&rig, &stuck, 30);
    session.finish();
    rig.executor.run_next();
    rig.fire_timers();
    assert!(stuck.all().is_empty());
    rig.fire_timers();
    assert!(matches!(
        &stuck.all()[..],
        [RecognitionResult::Failed { error, .. }] if error == ParakeetSpeechToText::TIMED_OUT
    ));
    rig.executor.drain();
    assert_eq!(1, stuck.all().len());
}

/// A cancelled dictation decodes none of its queued pieces.
#[test]
fn a_cancelled_dictation_decodes_nothing_more() {
    let rig = ParakeetRig::new();
    rig.stt.prepare(&es()).unwrap();
    let results = Arc::new(Results::default());
    let mut session = dictation(&rig, &results, 60);
    session.cancel();
    session.finish();
    rig.executor.drain();
    rig.fire_timers();
    assert!(rig.decodes.heard.lock().unwrap().is_empty());
    assert!(results.all().is_empty());
}

#[test]
fn a_session_finished_after_release_fails_and_a_cancelled_one_delivers_nothing() {
    let rig = ParakeetRig::new();
    rig.stt.prepare(&es()).unwrap();
    let results = Arc::new(Results::default());
    rig.utterance(&results);
    rig.stt.release();
    rig.executor.drain();
    assert!(matches!(
        &results.all()[..],
        [RecognitionResult::Failed { error, .. }] if error == ParakeetSpeechToText::NOT_LOADED
    ));

    rig.stt.prepare(&es()).unwrap();
    let cancelled = Arc::new(Results::default());
    let mut session = rig
        .stt
        .open(RecognitionRequest::new(es()), cancelled.clone())
        .unwrap();
    session.write(&[3; 8_000]);
    session.finish();
    session.cancel();
    rig.fire_timers();
    rig.executor.drain();
    assert!(cancelled.all().is_empty());
}

// The TTS's choice of voice over a fake model folder

fn tts_with(installed: &'static [&'static str]) -> SherpaTts {
    SherpaTts::new(
        Arc::new(move |m: &'static ModelArchive| {
            installed
                .contains(&m.id)
                .then(|| PathBuf::from("/models").join(m.dir_name))
        }),
        Arc::new(NoLog),
    )
}

fn voice_for(tts: &SherpaTts, locale: &str, voice: Option<&str>) -> Option<&'static str> {
    let settings = SpeechSettings::with(
        Locale::for_language_tag(locale),
        voice.map(String::from),
        1.0,
    );
    tts.voice_for(&settings).ok().map(|v| v.id)
}

#[test]
fn the_tts_offers_every_catalog_voice_with_its_model() {
    let tts = tts_with(&[]);
    let voices = tts.voices();
    assert_eq!(catalog::TTS_VOICES.len(), voices.len());
    assert!(voices
        .iter()
        .all(|v| v.model.is_some() && !v.requires_network));
    assert!(tts.installed_voices(None).is_empty());
    let es_voices = tts_with(&["kokoro-multi-lang-v1_0", "piper-es_ES-carlfm-x_low"])
        .installed_voices(Some(&es()));
    let ids: Vec<&str> = es_voices.iter().map(|v| v.id.as_str()).collect();
    assert_eq!(
        vec![
            "kokoro-ef_dora",
            "kokoro-em_alex",
            "piper-es_ES-carlfm-x_low"
        ],
        ids
    );
}

#[test]
fn the_tts_speaks_with_the_chosen_voice_or_the_best_installed_one_of_the_language() {
    let all = tts_with(&[
        "kokoro-multi-lang-v1_0",
        "piper-en_US-ljspeech-medium",
        "piper-es_ES-carlfm-x_low",
    ]);
    assert_eq!(Some("kokoro-ef_dora"), voice_for(&all, "es-ES", None));
    assert_eq!(
        Some("piper-es_ES-carlfm-x_low"),
        voice_for(&all, "es-ES", Some("piper-es_ES-carlfm-x_low"))
    );
    // A voice of another language, or one that does not exist, is not used.
    assert_eq!(
        Some("kokoro-ef_dora"),
        voice_for(&all, "es-ES", Some("kokoro-af_heart"))
    );
    assert_eq!(
        Some("kokoro-af_heart"),
        voice_for(&all, "en-US", Some("nobody"))
    );
    // A region without a voice speaks with another region's.
    assert_eq!(Some("kokoro-ef_dora"), voice_for(&all, "es-MX", None));

    let piper_only = tts_with(&["piper-es_ES-carlfm-x_low"]);
    assert_eq!(
        Some("piper-es_ES-carlfm-x_low"),
        voice_for(&piper_only, "es", Some("kokoro-ef_dora"))
    );
    assert_eq!(None, voice_for(&piper_only, "en-US", None));
    assert_eq!(None, voice_for(&tts_with(&[]), "es-ES", None));
}

// With the real models

/// `android/app/src/main/assets`: Silero, in the repo.
pub(super) fn android_assets() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("../../../android/app/src/main/assets")
}

/// A WAV of the desktop's own (`crates/koe-voice/test-assets`, see its README).
fn desktop_wav(name: &str) -> Vec<i16> {
    let data = wav::read_file(
        &Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("test-assets")
            .join(name),
    )
    .unwrap();
    assert_eq!(pcm::SAMPLE_RATE, data.sample_rate);
    data.samples
}

pub(super) fn test_wav(name: &str) -> Vec<i16> {
    let path = Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../../android/app/src/androidTest/assets/voice")
        .join(name);
    let data = wav::read_file(&path).unwrap();
    assert_eq!(pcm::SAMPLE_RATE, data.sample_rate);
    data.samples
}

/// Where the feasibility check leaves the models, and the folder of local copies.
pub(super) fn model_dirs() -> Vec<PathBuf> {
    let home = std::env::var_os("HOME")
        .map(PathBuf::from)
        .unwrap_or_default();
    let mut dirs: Vec<PathBuf> = std::env::var_os("KOE_VOICE_MODELS")
        .map(PathBuf::from)
        .into_iter()
        .collect();
    dirs.push(home.join(".cache/koecode-desktop/voice-models"));
    dirs.push(home.join(".cache/koecode-spike/models"));
    dirs
}

pub(super) fn installed(archive: &ModelArchive) -> Option<PathBuf> {
    model_dirs()
        .into_iter()
        .map(|d| d.join(archive.dir_name))
        .find(|d| {
            archive.all_files().all(|f| {
                d.join(f.name)
                    .metadata()
                    .map(|m| m.len() == f.size)
                    .unwrap_or(false)
            })
        })
}

#[test]
fn silero_and_the_segmenter_cut_the_three_phrase_wav_in_three() {
    let mut vad = SileroVad::load(&android_assets().join("silero_vad.onnx")).unwrap();
    let events = Arc::new(Mutex::new(Vec::new()));
    let sink = events.clone();
    let mut segmenter = UtteranceSegmenter::new(
        VadConfig::default(),
        move |e| sink.lock().unwrap().push(e),
        |_| {},
    );
    let samples = test_wav("p02_p05_p13_davefx.wav");
    // Two seconds of trailing silence let the last grace period expire.
    let total = samples.len() + pcm::SAMPLE_RATE as usize * 2;
    for frame in pcm::frames(&samples, total) {
        let speech = vad.is_speech(&frame);
        segmenter.process(&frame, speech);
    }
    let confirmed = events
        .lock()
        .unwrap()
        .iter()
        .filter(|e| matches!(e, SegmenterEvent::Confirmed(_)))
        .count();
    assert_eq!(3, confirmed);
    vad.reset();
    assert!(!vad.is_speech(&[0; pcm::FRAME_SAMPLES]));
}

#[test]
fn silero_without_its_model_fails_to_load() {
    assert!(SileroVad::load(Path::new("/nonexistent/silero_vad.onnx")).is_err());
}

#[test]
#[ignore = "needs Parakeet's model (scripts/voice-feasibility.sh downloads it)"]
fn parakeet_transcribes_p02() {
    let Some(dir) = installed(&catalog::PARAKEET_V3_INT8) else {
        panic!("Parakeet is not installed in {:?}", model_dirs());
    };
    let stt =
        ParakeetSpeechToText::new(Arc::new(move || Some(dir.clone())), Arc::new(NoLog)).unwrap();
    stt.prepare(&es()).unwrap();
    let (tx, rx) = std::sync::mpsc::channel();
    struct Send(Mutex<std::sync::mpsc::Sender<RecognitionResult>>);
    impl RecognitionCallback for Send {
        fn on_result(&self, result: RecognitionResult) {
            let _ = self.0.lock().unwrap().send(result);
        }
    }
    let samples = test_wav("p02_davefx.wav");
    crate::recognition::transcribe(
        &stt,
        RecognitionRequest::new(es()),
        &samples,
        Arc::new(Send(Mutex::new(tx))),
    )
    .unwrap();
    let result = rx.recv_timeout(Duration::from_secs(30)).unwrap();
    let RecognitionResult::Transcribed { text, .. } = result else {
        panic!("{result:?}");
    };
    // The known error of p02 («al commit…»): one word of five at most.
    assert!(
        word_error_rate("haz commit de los cambios", &text) <= 0.2,
        "{text}"
    );
    stt.release();
    assert!(!stt.is_loaded());
}

#[test]
#[ignore = "needs the TTS models (scripts/voice-feasibility.sh downloads them)"]
fn the_tts_speaks_spanish_and_english_and_faster_is_shorter() {
    let tts = SherpaTts::new(Arc::new(installed), Arc::new(NoLog));
    let say = |locale: &str, voice: &str, speed: f32| {
        let settings =
            SpeechSettings::with(Locale::for_language_tag(locale), Some(voice.into()), speed);
        tts.synthesize("Hola, el proyecto compila sin errores.", &settings)
            .unwrap()
    };
    let normal = say("es-ES", "kokoro-ef_dora", 1.0);
    let fast = say("es-ES", "kokoro-ef_dora", 2.0);
    assert!(normal.sample_rate() > 0 && normal.samples().iter().any(|&s| s.abs() > 300));
    assert!(fast.samples().len() < normal.samples().len() * 3 / 4);
    let piper = say("es-ES", "piper-es_ES-carlfm-x_low", 1.0);
    assert!(!piper.samples().is_empty());
    let english = tts
        .synthesize(
            "The project builds without errors.",
            &SpeechSettings::new(Locale::for_language_tag("en-US")),
        )
        .unwrap();
    assert!(!english.samples().is_empty());
    tts.release();
}

#[test]
#[ignore = "needs the TTS models (scripts/voice-feasibility.sh downloads them)"]
fn a_cancelled_synthesis_stops_with_cancelled() {
    let tts = Arc::new(SherpaTts::new(Arc::new(installed), Arc::new(NoLog)));
    let settings = SpeechSettings::new(es());
    tts.prepare(&settings).unwrap();
    let long = "Esta es una frase bastante larga para que la síntesis tarde un rato. ".repeat(20);
    let worker = {
        let tts = tts.clone();
        std::thread::spawn(move || tts.synthesize(&long, &settings))
    };
    // Cancels as soon as the worker is inside the synthesis (the first chunk is still far away).
    std::thread::sleep(Duration::from_millis(200));
    tts.cancel();
    let result = worker.join().unwrap();
    assert_eq!(
        Err(crate::speech::TtsError(
            crate::sherpa::tts::CANCELLED.into()
        )),
        result
    );
}

/// The project's terms as hotwords: «abre el worktree de KoeCode» (Kokoro's ef_dora) is heard «work tray de
/// Koecode» without them and right with them.
#[test]
#[ignore = "needs Parakeet's model (scripts/voice-feasibility.sh downloads it)"]
fn parakeet_hears_the_projects_terms_when_they_are_its_hotwords() {
    let Some(dir) = installed(&catalog::PARAKEET_V3_INT8) else {
        panic!("Parakeet is not installed in {:?}", model_dirs());
    };
    let stt =
        ParakeetSpeechToText::new(Arc::new(move || Some(dir.clone())), Arc::new(NoLog)).unwrap();
    stt.prepare(&es()).unwrap();
    let samples = desktop_wav("abre_el_worktree_de_koecode.wav");
    let hear_with_facts = |phrases: &[&str]| {
        let (tx, rx) = std::sync::mpsc::channel();
        struct Send(Mutex<std::sync::mpsc::Sender<RecognitionResult>>);
        impl RecognitionCallback for Send {
            fn on_result(&self, result: RecognitionResult) {
                let _ = self.0.lock().unwrap().send(result);
            }
        }
        let mut request = RecognitionRequest::new(es());
        request.contextual_phrases = phrases.iter().map(|p| p.to_string()).collect();
        crate::recognition::transcribe(&stt, request, &samples, Arc::new(Send(Mutex::new(tx))))
            .unwrap();
        match rx.recv_timeout(Duration::from_secs(30)).unwrap() {
            RecognitionResult::Transcribed { text, facts } => (text, facts),
            other => panic!("{other:?}"),
        }
    };
    let hear = |phrases: &[&str]| hear_with_facts(phrases).0;
    // The app's recognizer searches with hotwords, and says so in the voice log.
    let (_, facts) = hear_with_facts(&["KoeCode"]);
    assert_eq!(
        Some(&serde_json::json!("modified_beam_search")),
        facts.get("decoding"),
        "{facts:?}"
    );
    assert_eq!(Some(&serde_json::json!(1)), facts.get("hotwords"));
    // Without hotwords «worktree» is not heard (sherpa-onnx 2.0.2's search already hears «KoeCode» in this voice).
    let plain = hear(&[]);
    assert!(!plain.contains("worktree"), "{plain}");
    let biased = hear(&["KoeCode", "worktree", "Tauri", "TypeScript", "Parakeet"]);
    assert!(biased.contains("KoeCode"), "{biased}");
    // Hotwords match the model's tokens, so their case: this voice's «worktree» is written capitalized
    // (▁W ork T ra y, «WorkTray»), which the lowercase hotword (▁work…) never meets; the capitalized one does.
    // sherpa-onnx 2.0.1 added the bonus twice and forced the lowercase one through.
    assert!(!biased.contains("worktree"), "{biased}");
    let capitalized = hear(&["KoeCode", "Worktree", "Tauri", "TypeScript", "Parakeet"]);
    assert!(capitalized.contains("Worktree"), "{capitalized}");
    // A project with few terms of its own (the dev engine's test project): «KoeCode» is always in the vocabulary.
    let other_project = hear(&["Prueba", "Koe", "KoeCode", "Principal"]);
    assert!(other_project.contains("KoeCode"), "{other_project}");
    stt.release();
}

/// «haz commit de los cambios» and «compila el proyecto…» in turn with 0.5 s pauses, as the real two-minute dictation
/// test opens: the beam search without a blank penalty kept 2 of the 4 «haz commit»; with it, none is lost.
#[test]
#[ignore = "needs Parakeet's model (scripts/voice-feasibility.sh downloads it)"]
fn parakeet_keeps_every_phrase_of_a_dictation_with_pauses() {
    let Some(dir) = installed(&catalog::PARAKEET_V3_INT8) else {
        panic!("Parakeet is not installed in {:?}", model_dirs());
    };
    let stt =
        ParakeetSpeechToText::new(Arc::new(move || Some(dir.clone())), Arc::new(NoLog)).unwrap();
    stt.prepare(&es()).unwrap();
    let (commit, compile) = (test_wav("p02_davefx.wav"), test_wav("p13_davefx.wav"));
    let mut samples = Vec::new();
    for i in 0..8 {
        samples.extend_from_slice(if i % 2 == 0 { &commit } else { &compile });
        samples.extend(std::iter::repeat_n(0i16, 8_000));
    }
    let (tx, rx) = std::sync::mpsc::channel();
    struct Send(Mutex<std::sync::mpsc::Sender<RecognitionResult>>);
    impl RecognitionCallback for Send {
        fn on_result(&self, result: RecognitionResult) {
            let _ = self.0.lock().unwrap().send(result);
        }
    }
    let mut request = RecognitionRequest::new(es());
    request.contextual_phrases = vec!["KoeCode".into(), "Koe".into(), "Tauri".into()];
    crate::recognition::transcribe(&stt, request, &samples, Arc::new(Send(Mutex::new(tx))))
        .unwrap();
    let text = match rx.recv_timeout(Duration::from_secs(60)).unwrap() {
        RecognitionResult::Transcribed { text, .. } => text.to_lowercase(),
        other => panic!("{other:?}"),
    };
    assert_eq!(4, text.matches("cambios").count(), "{text}");
    assert_eq!(4, text.matches("proyecto").count(), "{text}");
    stt.release();
}

/// The boosted hotwords go to sherpa-onnx first, with their score, whatever their place in the request: a later
/// hotword that raised a start shared with an earlier one would leave the earlier one's bonus unrefunded
/// (k2-fsa/sherpa-onnx#4270). This test fails if the order changes; it goes with the order once sherpa-onnx fixes it.
#[test]
fn boosted_hotwords_go_first_until_sherpa_onnx_fixes_4270() {
    let hotwords = Hotwords::with_boosted(
        &[
            "desktop-app-archive",
            "Tauri",
            "KoeCode",
            "daemon",
            "CodexNew",
        ],
        &["CodexNew", "KoeCode"],
    );
    assert_eq!(
        vec![
            "CodexNew",
            "KoeCode",
            "desktop-app-archive",
            "Desktop-app-archive",
            "Tauri",
            "daemon",
            "Daemon"
        ],
        hotwords.words()
    );
    assert_eq!(2, hotwords.boosted());
    assert_eq!(
        "CodexNew :5.0/KoeCode :5.0/desktop-app-archive/Desktop-app-archive/Tauri/daemon/Daemon",
        hotwords.joined()
    );
    // A boosted one's form with a capital is boosted too, and goes with it.
    let hotwords = Hotwords::with_boosted(&["Tauri"], &["koe-voice"]);
    assert_eq!(vec!["koe-voice", "Koe-voice", "Tauri"], hotwords.words());
    assert_eq!(2, hotwords.boosted());
    // No boosted ones: the request's order, plain.
    assert_eq!(
        "Tauri/daemon/Daemon",
        Hotwords::new(&["Tauri", "daemon"]).joined()
    );
    // A boosted one another hotword starts with goes like any other, and is no longer counted.
    let hotwords = Hotwords::with_boosted(&["KoeCode", "Koe"], &["Koe"]);
    assert_eq!(vec!["KoeCode"], hotwords.words());
    assert_eq!(0, hotwords.boosted());
}

#[test]
fn a_hotword_another_one_starts_with_is_left_out_as_written() {
    let hotwords = Hotwords::new(&[
        "Prueba",
        "Koe",
        "KoeCode",
        "Stripe",
        "Stripe Tax",
        "desktop-app",
        "desktop-app-archive",
        "Code",
    ]);
    // «Code» is not the start of «KoeCode»; «koe» would not be either (another token).
    assert_eq!(
        vec![
            "Prueba",
            "KoeCode",
            "Stripe Tax",
            "desktop-app-archive",
            "Desktop-app-archive",
            "Code"
        ],
        hotwords.words()
    );
    // «koe» stays, its form with a capital («Koe») starts «KoeCode» and goes.
    assert_eq!(
        vec!["koe", "KoeCode"],
        Hotwords::new(&["koe", "KoeCode"]).words()
    );
    assert_eq!(vec!["Koe"], Hotwords::new(&["Koe"]).words());
}

/// CAM++ against voices of the TTS: a voice print of one voice, made from two sentences as the user records theirs,
/// passes another sentence of that voice and rejects a voice of another model, at the threshold of the speaker
/// filter.
#[test]
#[ignore = "needs CAM++ and the TTS models (scripts/voice-feasibility.sh downloads them)"]
fn cam_plus_tells_one_voice_from_the_others() {
    use crate::engine::speaker::{judge, Verdict, VoicePrint};
    use crate::engine::SpeakerEmbedder;
    use crate::sherpa::CamPlusEmbedder;

    let model = installed(&catalog::CAMPPLUS_SV_EN_VOXCELEB).expect("CAM++ is not installed");
    let embedder =
        CamPlusEmbedder::load(&model.join(catalog::CAMPPLUS_SV_EN_VOXCELEB.files[0].name)).unwrap();
    let tts = SherpaTts::new(Arc::new(installed), Arc::new(NoLog));
    let say = |voice: &str, text: &str| -> Vec<i16> {
        let settings =
            SpeechSettings::with(Locale::for_language_tag("es-ES"), Some(voice.into()), 1.0);
        let clip = tts.synthesize(text, &settings).unwrap();
        let floats: Vec<f32> = clip
            .samples()
            .iter()
            .map(|&s| f32::from(s) / 32_768.0)
            .collect();
        let resampler = sherpa_onnx::LinearResampler::create(
            clip.sample_rate() as i32,
            pcm::SAMPLE_RATE as i32,
        )
        .unwrap();
        resampler
            .resample(&floats, true)
            .iter()
            .map(|&f| (f * 32_767.0).clamp(-32_768.0, 32_767.0) as i16)
            .collect()
    };
    let enrolment = [
        "Hoy quiero revisar los cambios del motor antes de comer.",
        "Abre la sesión del escritorio y dime cómo van las pruebas.",
    ];
    let test = "Haz commit de la carpeta del escritorio y sube los cambios a main.";
    let mean = |embeddings: Vec<Vec<f32>>| -> Vec<f32> {
        let normal: Vec<Vec<f32>> = embeddings
            .into_iter()
            .map(|e| {
                let n = e.iter().map(|x| x * x).sum::<f32>().sqrt();
                e.into_iter().map(|x| x / n).collect()
            })
            .collect();
        (0..normal[0].len())
            .map(|i| normal.iter().map(|e| e[i]).sum::<f32>() / normal.len() as f32)
            .collect()
    };
    let user = "kokoro-ef_dora";
    let print = VoicePrint::new(&mean(
        enrolment
            .iter()
            .map(|s| embedder.embed(&say(user, s)).unwrap())
            .collect(),
    ))
    .unwrap();
    let verdict = |voice: &str| {
        let samples = say(voice, test);
        let (verdict, error) = judge(&embedder, &print, &samples, samples.len());
        assert_eq!(None, error);
        println!("{voice}: {verdict:?}");
        verdict
    };
    let same = verdict(user);
    assert_eq!(Verdict::User, same.verdict);
    assert_eq!(Verdict::Other, verdict("piper-es_ES-carlfm-x_low").verdict);
    // Two voices of one TTS model are close for CAM++: Kokoro's Alex scores about 0.46 against Dora's print, at the
    // threshold, so only that it is farther than Dora's own voice is checked.
    let alex = verdict("kokoro-em_alex");
    assert!(alex.score.unwrap() < same.score.unwrap() - 0.3, "{alex:?}");
    tts.release();
}
