//! Long dictation through the whole pipeline, with no Kotlin original: a WAV composed of Android's test phrases
//! (`androidTest/assets/voice`) and silences in between goes through Silero (its model is in the repo), the segmenter
//! with the user's silence at 1.5 s, and Parakeet's session — `ChainedDecode` and `RecognitionResult::join` — over a
//! decoder that knows each phrase by its samples, so the joined text tells which parts were decoded and in what order.
//! The same WAV through the real Parakeet is ignored unless asked for (`cargo test -p koe-voice -- --ignored`).

use std::path::Path;
use std::sync::atomic::AtomicU64;
use std::sync::{Arc, Mutex};

use super::sherpa_services_test::{android_assets, installed, model_dirs, test_wav};
use crate::audio::{pcm, Utterance, VadConfig};
use crate::catalog;
use crate::engine::{PipelineListener, RecognitionTarget, UtterancePipeline};
use crate::locale::Locale;
use crate::log::NoLog;
use crate::recognition::{ChainedDecode, RecognitionRequest, RecognitionResult, SpeechToText};
use crate::sherpa::parakeet::Loader;
use crate::sherpa::{Decoder, Hotwords, ParakeetSpeechToText, SileroVad};
use crate::testing::FakeClock;
use crate::text::word_error_rate;
use crate::time::Executor;

const P02: &str = "haz commit de los cambios";
const P13: &str = "compila el proyecto y dime si hay errores";
const SI_ADELANTE: &str = "sí, adelante";

/// One of Android's test phrases, trimmed to its speech with 0.2 s on each side (the files have ~0.6 s of silence
/// at each end), so the test sets the pauses between phrases itself.
struct Phrase {
    text: &'static str,
    samples: Vec<i16>,
}

impl Phrase {
    fn load(file: &str, text: &'static str) -> Self {
        let all = test_wav(file);
        let loud = |frame: &[i16]| {
            let energy: f64 = frame.iter().map(|&s| f64::from(s) * f64::from(s)).sum();
            (energy / frame.len() as f64).sqrt() > 300.0
        };
        let frames: Vec<&[i16]> = all.chunks(pcm::FRAME_SAMPLES).collect();
        let first = frames.iter().position(|f| loud(f)).unwrap();
        let last = frames.iter().rposition(|f| loud(f)).unwrap();
        let margin = pcm::seconds_to_samples(0.2);
        let from = (first * pcm::FRAME_SAMPLES).saturating_sub(margin);
        let to = ((last + 1) * pcm::FRAME_SAMPLES + margin).min(all.len());
        Self {
            text,
            samples: all[from..to].to_vec(),
        }
    }

    /// The samples around its loudest one: found only where the phrase is.
    fn fingerprint(&self) -> Vec<f32> {
        let loudest = (0..self.samples.len())
            .max_by_key(|&i| i32::from(self.samples[i]).abs())
            .unwrap();
        let half = 200;
        let from = loudest.saturating_sub(half);
        pcm::to_floats(&self.samples[from..(from + 2 * half).min(self.samples.len())])
    }
}

fn phrases() -> (Phrase, Phrase, Phrase) {
    (
        Phrase::load("p02_davefx.wav", P02),
        Phrase::load("p13_davefx.wav", P13),
        Phrase::load("p31_davefx.wav", SI_ADELANTE),
    )
}

/// A WAV being composed: phrases and silences, and the texts of its phrases in order.
#[derive(Default)]
struct Composed {
    samples: Vec<i16>,
    texts: Vec<&'static str>,
    voiced: usize,
}

impl Composed {
    fn phrase(mut self, phrase: &Phrase) -> Self {
        self.samples.extend_from_slice(&phrase.samples);
        self.texts.push(phrase.text);
        self.voiced += phrase.samples.len();
        self
    }

    fn silence(mut self, seconds: f64) -> Self {
        self.samples
            .extend(std::iter::repeat_n(0, pcm::seconds_to_samples(seconds)));
        self
    }

    fn voiced_sec(&self) -> f64 {
        self.voiced as f64 / f64::from(pcm::SAMPLE_RATE)
    }
}

/// Parakeet's decoder that recognizes the test phrases by their samples: the texts of the phrases whose fingerprint
/// is in the piece, in the order they are, and the length of each piece decoded.
struct KnownPhrases {
    phrases: Vec<(Vec<f32>, &'static str)>,
    pieces: Arc<Mutex<Vec<usize>>>,
}

impl Decoder for KnownPhrases {
    fn search(&self) -> crate::sherpa::Search {
        crate::sherpa::Search::BEAM_WITH_HOTWORDS
    }

    fn decode(&self, samples: &[f32], _hotwords: &Hotwords) -> Result<String, String> {
        self.pieces.lock().unwrap().push(samples.len());
        let mut found: Vec<(usize, &str)> = Vec::new();
        for (print, text) in &self.phrases {
            let mut at = 0;
            while at + print.len() <= samples.len() {
                if samples[at..at + print.len()] == print[..] {
                    found.push((at, text));
                    at += print.len();
                } else {
                    at += 1;
                }
            }
        }
        found.sort_by_key(|(at, _)| *at);
        Ok(found
            .iter()
            .map(|(_, text)| *text)
            .collect::<Vec<_>>()
            .join(" "))
    }
}

struct Inline;

impl Executor for Inline {
    fn execute(&self, task: Box<dyn FnOnce() + Send>) {
        task();
    }
}

#[derive(Default)]
struct Heard {
    utterances: Mutex<Vec<Utterance>>,
    results: Mutex<Vec<RecognitionResult>>,
}

impl PipelineListener for Heard {
    fn on_utterance(&self, _id: u64, utterance: &Utterance, streamed: bool) {
        assert!(streamed, "every utterance goes to Parakeet as it is spoken");
        self.utterances.lock().unwrap().push(utterance.clone());
    }

    fn on_result(&self, _id: u64, result: RecognitionResult) {
        self.results.lock().unwrap().push(result);
    }
}

/// `samples` through Silero, the segmenter with the user's silence at 1.5 s and `stt`, as the microphone would give
/// them, and 0.5 s more of silence: what it heard.
fn listen(samples: &[i16], stt: Arc<dyn SpeechToText>) -> Arc<Heard> {
    let silero = SileroVad::load(&android_assets().join("silero_vad.onnx")).unwrap();
    let heard = Arc::new(Heard::default());
    let request = RecognitionRequest::new(Locale::for_language_tag("es-ES"));
    let mut pipeline = UtterancePipeline::new(
        Arc::new(Mutex::new(Box::new(silero))),
        None,
        Arc::new(FakeClock::new(0)),
        heard.clone(),
        Box::new(|| (true, false)),
        Box::new(|| VadConfig::normal(1.5)),
        Box::new(move || {
            Some(RecognitionTarget {
                recognizer: stt.clone(),
                request: request.clone(),
            })
        }),
        Arc::new(AtomicU64::new(0)),
    );
    pipeline.start();
    let total = samples.len() + pcm::seconds_to_samples(0.5);
    for frame in pcm::frames(samples, total) {
        pipeline.process(&frame);
    }
    heard
}

/// Parakeet's session over [`KnownPhrases`]; the lengths of the pieces it decodes.
fn parakeet_knowing(phrases: &[&Phrase]) -> (Arc<dyn SpeechToText>, Arc<Mutex<Vec<usize>>>) {
    let pieces = Arc::new(Mutex::new(Vec::new()));
    let known: Vec<(Vec<f32>, &'static str)> =
        phrases.iter().map(|p| (p.fingerprint(), p.text)).collect();
    let decoded = pieces.clone();
    let loader: Loader = Box::new(move |_dir: &Path| {
        Ok(Box::new(KnownPhrases {
            phrases: known.clone(),
            pieces: decoded.clone(),
        }) as Box<dyn Decoder>)
    });
    let stt = ParakeetSpeechToText::with_parts(
        Arc::new(|| Some("/models/parakeet".into())),
        loader,
        Arc::new(Inline),
        Arc::new(|_, _| {}),
        Arc::new(NoLog),
    );
    stt.prepare(&Locale::for_language_tag("es-ES")).unwrap();
    (Arc::new(stt), pieces)
}

fn texts(heard: &Heard) -> Vec<String> {
    heard
        .results
        .lock()
        .unwrap()
        .iter()
        .map(|r| match r {
            RecognitionResult::Transcribed { text, .. } => text.clone(),
            other => panic!("{other:?}"),
        })
        .collect()
}

/// More than 10 s of speech, then phrases after pauses of 2 s to think, then 3.5 s of silence; over 25 s in all, so
/// Parakeet gets it in more than one piece.
fn dictation(p02: &Phrase, p13: &Phrase, si: &Phrase) -> Composed {
    let mut wav = Composed::default().silence(0.5);
    // Phrases one after the other, with breaths of 0.5 s, past 10 s of speech.
    for (i, phrase) in [p13, p02, p13, p02, p13, p02, p13].into_iter().enumerate() {
        if i > 0 {
            wav = wav.silence(0.5);
        }
        wav = wav.phrase(phrase);
    }
    assert!(wav.voiced_sec() > 12.0, "{}", wav.voiced_sec());
    // Pauses of 2 s to think.
    for phrase in [p02, si, p13, p02] {
        wav = wav.silence(2.0).phrase(phrase);
    }
    wav.silence(3.5)
}

/// More than 10 s of speech with pauses of 2 s, and 3.5 s of silence after: one utterance, its text the parts' texts
/// in order, none repeated or lost, decoded in pieces of at most 25 s.
#[test]
fn a_dictation_past_ten_seconds_with_pauses_of_two_seconds_is_one_utterance_with_its_parts_in_order(
) {
    let (p02, p13, si) = phrases();
    let wav = dictation(&p02, &p13, &si);
    let (stt, pieces) = parakeet_knowing(&[&p02, &p13, &si]);
    let heard = listen(&wav.samples, stt);

    let utterances = heard.utterances.lock().unwrap().clone();
    assert_eq!(
        1,
        utterances.len(),
        "{:?}",
        utterances
            .iter()
            .map(|u| u.duration_ms())
            .collect::<Vec<_>>()
    );
    assert_eq!("silence", utterances[0].reason);
    assert!(utterances[0].duration_ms() > 25_000);
    // Closed by the silence of a dictation, 3 s, not the user's 1.5 s.
    let silence = utterances[0].confirmed_at_sample - utterances[0].speech_end_sample;
    assert!(silence >= pcm::seconds_to_samples(3.0) as i64, "{silence}");
    assert_eq!(vec![wav.texts.join(" ")], texts(&heard));

    let pieces = pieces.lock().unwrap().clone();
    assert!(pieces.len() >= 2, "{pieces:?}");
    assert!(pieces
        .iter()
        .all(|&n| n <= pcm::seconds_to_samples(ChainedDecode::PIECE_SEC)));
}

/// Less than 10 s of speech, a pause of 2 s and another phrase: two utterances, the user's silence (1.5 s) still
/// ends the first.
#[test]
fn under_ten_seconds_of_speech_a_pause_of_two_seconds_ends_the_utterance() {
    let (p02, p13, si) = phrases();
    let wav = Composed::default()
        .silence(0.5)
        .phrase(&p13)
        .silence(0.5)
        .phrase(&p02)
        .silence(2.0)
        .phrase(&p13)
        .silence(3.5);
    assert!(wav.voiced_sec() < 10.0);
    let (stt, _) = parakeet_knowing(&[&p02, &p13, &si]);
    let heard = listen(&wav.samples, stt);

    let utterances = heard.utterances.lock().unwrap().clone();
    assert_eq!(2, utterances.len());
    let silence = utterances[0].confirmed_at_sample - utterances[0].speech_end_sample;
    assert!(silence < pcm::seconds_to_samples(2.0) as i64, "{silence}");
    assert_eq!(vec![format!("{P13} {P02}"), P13.to_string()], texts(&heard));
}

/// The dictation through the real Parakeet: one utterance, close to the parts' texts in order. Needs Parakeet's model
/// (scripts/voice-feasibility.sh downloads it).
#[test]
#[ignore = "needs Parakeet's model (scripts/voice-feasibility.sh downloads it)"]
fn the_dictation_through_parakeet_is_one_text_with_its_parts_in_order() {
    let Some(dir) = installed(&catalog::PARAKEET_V3_INT8) else {
        panic!("Parakeet is not installed in {:?}", model_dirs());
    };
    let (p02, p13, si) = phrases();
    let wav = dictation(&p02, &p13, &si);
    let stt = ParakeetSpeechToText::with_parts(
        Arc::new(move || Some(dir.clone())),
        crate::sherpa::parakeet::sherpa_loader(ParakeetSpeechToText::DEFAULT_THREADS),
        Arc::new(Inline),
        Arc::new(|_, _| {}),
        Arc::new(NoLog),
    );
    stt.prepare(&Locale::for_language_tag("es-ES")).unwrap();
    let heard = listen(&wav.samples, Arc::new(stt));
    assert_eq!(1, heard.utterances.lock().unwrap().len());
    let texts = texts(&heard);
    let expected = wav.texts.join(" ");
    let wer = word_error_rate(&expected, &texts[0]);
    // p02 comes out «al commit…»: a few words may differ, none may be lost or repeated.
    assert!(wer <= 0.15, "WER {wer}: {texts:?}");
}
