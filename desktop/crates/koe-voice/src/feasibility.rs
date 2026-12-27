//! The feasibility check: Silero, Parakeet and the TTS through `sherpa-onnx`, over Android's
//! test WAVs, with no microphone and no speaker. `scripts/voice-feasibility.sh` runs it natively on macOS and in a
//! Linux container.
//!
//! Development only (feature `dev`): the app's own services are in [`crate::sherpa`].

use std::fs::File;
use std::io::{self, Read};
use std::path::{Path, PathBuf};
use std::time::Instant;

use sha2::{Digest, Sha256};
use sherpa_onnx::{
    GenerationConfig, LinearResampler, OfflineRecognizer, OfflineRecognizerConfig,
    OfflineTransducerModelConfig, OfflineTts, OfflineTtsConfig, OfflineTtsKokoroModelConfig,
    OfflineTtsModelConfig, OfflineTtsVitsModelConfig, SileroVadModelConfig, VadModelConfig,
    VoiceActivityDetector, Wave,
};

use crate::catalog::{
    ModelArchive, ModelFile, TtsEngine, TtsVoiceSpec, ESPEAK_NG_DATA_DIR, PARAKEET_V3_INT8,
    SILERO_VAD,
};
use crate::phonemes;
use crate::text::{word_edits, word_error_rate};

/// The sample rate of everything the VAD and the recognizer get.
pub const SAMPLE_RATE: i32 = 16_000;
/// Silero's window, and the capture's frame.
pub const FRAME_SAMPLES: usize = 512;
/// The TTS's threads: Kokoro runs at RTF 0.22 with 4 and 0.39 with 2 on an M2 Max.
pub const TTS_THREADS: i32 = 4;

/// Finds `archive` installed in one of `dirs`: the first `<dir>/<dir_name>` where every file has its pinned size
/// (and, with `verify`, its pinned SHA-256).
pub fn locate(
    archive: &ModelArchive,
    dirs: &[PathBuf],
    verify: bool,
) -> io::Result<Option<PathBuf>> {
    for dir in dirs {
        let candidate = dir.join(archive.dir_name);
        if !archive
            .all_files()
            .all(|f| has_size(&candidate.join(f.name), f.size))
        {
            continue;
        }
        if verify {
            for f in archive.all_files() {
                check_sha(&candidate.join(f.name), f)?;
            }
        }
        return Ok(Some(candidate));
    }
    Ok(None)
}

/// Finds Silero's file in one of `dirs`, checked against its pin.
pub fn locate_silero(dirs: &[PathBuf]) -> io::Result<Option<PathBuf>> {
    for dir in dirs {
        let path = dir.join(SILERO_VAD.name);
        if has_size(&path, SILERO_VAD.size) {
            check_sha(&path, &SILERO_VAD)?;
            return Ok(Some(path));
        }
    }
    Ok(None)
}

fn has_size(path: &Path, size: u64) -> bool {
    path.metadata()
        .map(|m| m.is_file() && m.len() == size)
        .unwrap_or(false)
}

fn check_sha(path: &Path, file: &ModelFile) -> io::Result<()> {
    let actual = sha256_of(path)?;
    if actual == file.sha256 {
        Ok(())
    } else {
        Err(io::Error::new(
            io::ErrorKind::InvalidData,
            format!(
                "{}: SHA-256 {actual}, pinned {}",
                path.display(),
                file.sha256
            ),
        ))
    }
}

/// The SHA-256 of a file, in lowercase hex.
pub fn sha256_of(path: &Path) -> io::Result<String> {
    let mut file = File::open(path)?;
    let mut hasher = Sha256::new();
    let mut buffer = vec![0u8; 1 << 20];
    loop {
        let n = file.read(&mut buffer)?;
        if n == 0 {
            break;
        }
        hasher.update(&buffer[..n]);
    }
    Ok(hasher
        .finalize()
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect())
}

/// Reads a WAV as 16 kHz mono floats.
pub fn read_wav_16k(path: &Path) -> Result<Vec<f32>, String> {
    let wave = Wave::read(&path.to_string_lossy())
        .ok_or_else(|| format!("cannot read {}", path.display()))?;
    Ok(resample(wave.samples(), wave.sample_rate(), SAMPLE_RATE))
}

/// `samples` at `from` Hz, resampled to `to` Hz.
pub fn resample(samples: &[f32], from: i32, to: i32) -> Vec<f32> {
    if from == to {
        return samples.to_vec();
    }
    LinearResampler::create(from, to)
        .expect("resampler")
        .resample(samples, true)
}

/// An utterance found by the VAD, in seconds from the start of the audio.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Segment {
    pub start: f64,
    pub end: f64,
}

/// Cuts `samples` (16 kHz) into utterances: Silero with the settings of Android's `SileroVad` (threshold 0.5,
/// minimum silence 0.25 s, minimum speech 0.1 s, 512-sample window), frame by frame, plus the grace period and the
/// minimum duration of Android's default `VadConfig` (1.5 s and 0.3 s). The full segmenter (pre-roll, padding, the
/// 30 s cap and the presets) comes with `UtteranceSegmenter`.
pub fn segment(silero: &Path, samples: &[f32]) -> Result<Vec<Segment>, String> {
    const GRACE_SEC: f64 = 1.5;
    const MIN_SPEECH_SEC: f64 = 0.3;
    let config = VadModelConfig {
        silero_vad: SileroVadModelConfig {
            model: Some(silero.to_string_lossy().into_owned()),
            threshold: 0.5,
            min_silence_duration: 0.25,
            min_speech_duration: 0.1,
            window_size: FRAME_SAMPLES as i32,
            max_speech_duration: 60.0,
        },
        sample_rate: SAMPLE_RATE,
        num_threads: 1,
        provider: Some("cpu".into()),
        debug: false,
        ..Default::default()
    };
    let vad = VoiceActivityDetector::create(&config, 60.0).ok_or("cannot create Silero")?;
    let frame_sec = FRAME_SAMPLES as f64 / SAMPLE_RATE as f64;
    let mut segments: Vec<Segment> = Vec::new();
    let mut open: Option<Segment> = None;
    let mut last_speech_end = 0.0;
    for (i, frame) in samples.chunks(FRAME_SAMPLES).enumerate() {
        if frame.len() < FRAME_SAMPLES {
            break;
        }
        vad.accept_waveform(frame);
        if !vad.is_empty() {
            vad.clear();
        }
        let t = i as f64 * frame_sec;
        if vad.detected() {
            last_speech_end = t + frame_sec;
            if open.is_none() {
                open = Some(Segment { start: t, end: t });
            }
        } else if let Some(mut s) = open {
            if t - last_speech_end >= GRACE_SEC {
                s.end = last_speech_end;
                if t - s.start >= MIN_SPEECH_SEC {
                    segments.push(s);
                }
                open = None;
            }
        }
    }
    if let Some(mut s) = open {
        s.end = last_speech_end;
        if s.end - s.start >= MIN_SPEECH_SEC {
            segments.push(s);
        }
    }
    Ok(segments)
}

/// The utterance `segment` of `samples` as the pipeline hands it to the recognizer: with the pre-roll and the
/// trailing padding of Android's default `VadConfig`.
pub fn cut(samples: &[f32], segment: &Segment) -> Vec<f32> {
    let at = |sec: f64| ((sec.max(0.0) * SAMPLE_RATE as f64) as usize).min(samples.len());
    samples[at(segment.start - PRE_SPEECH_PADDING_SEC)..at(segment.end + POST_SPEECH_PADDING_SEC)]
        .to_vec()
}

/// Parakeet, loaded from its installed folder (a transducer with `nemo_transducer`, as Android).
pub fn parakeet(dir: &Path) -> Result<OfflineRecognizer, String> {
    let file = |name: &str| Some(dir.join(name).to_string_lossy().into_owned());
    let mut config = OfflineRecognizerConfig::default();
    config.feat_config.sample_rate = SAMPLE_RATE;
    config.feat_config.feature_dim = 80;
    config.model_config.transducer = OfflineTransducerModelConfig {
        encoder: file("encoder.int8.onnx"),
        decoder: file("decoder.int8.onnx"),
        joiner: file("joiner.int8.onnx"),
    };
    config.model_config.tokens = file("tokens.txt");
    config.model_config.model_type = Some("nemo_transducer".into());
    config.model_config.num_threads = 4;
    config.model_config.provider = Some("cpu".into());
    config.decoding_method = Some("greedy_search".into());
    OfflineRecognizer::create(&config).ok_or_else(|| "cannot create Parakeet".to_string())
}

/// One decode of a whole utterance (16 kHz).
pub fn transcribe(recognizer: &OfflineRecognizer, samples: &[f32]) -> String {
    let stream = recognizer.create_stream();
    stream.accept_waveform(SAMPLE_RATE, samples);
    recognizer.decode(&stream);
    stream
        .get_result()
        .map(|r| r.text.trim().to_string())
        .unwrap_or_default()
}

/// The TTS of a voice, loaded from its model's installed folder (espeak-ng is initialized with the folder's
/// `espeak-ng-data` if it was not yet).
pub fn tts(voice: &TtsVoiceSpec, dir: &Path) -> Result<OfflineTts, String> {
    phonemes::initialize(&dir.join(ESPEAK_NG_DATA_DIR))?;
    let file = |name: &str| Some(dir.join(name).to_string_lossy().into_owned());
    let mut model = OfflineTtsModelConfig {
        num_threads: TTS_THREADS,
        provider: Some("cpu".into()),
        ..Default::default()
    };
    let onnx = voice
        .model
        .files
        .iter()
        .find(|f| f.name.ends_with(".onnx"))
        .ok_or("no .onnx")?;
    match voice.engine {
        TtsEngine::Kokoro => {
            model.kokoro = OfflineTtsKokoroModelConfig {
                model: file(onnx.name),
                voices: file("voices.bin"),
                tokens: file("tokens.txt"),
                ..Default::default()
            };
        }
        TtsEngine::Piper => {
            model.vits = OfflineTtsVitsModelConfig {
                model: file(onnx.name),
                tokens: file("tokens.txt"),
                noise_scale: 0.667,
                noise_scale_w: 0.8,
                length_scale: 1.0,
                ..Default::default()
            };
        }
    }
    let config = OfflineTtsConfig {
        model,
        ..Default::default()
    };
    OfflineTts::create(&config).ok_or_else(|| format!("cannot create the TTS of {}", voice.id))
}

/// Speaks `text` with `voice`: the text is phonemized by espeak-ng ([`phonemes`]) and the phonemes go to
/// `sherpa-onnx`, which no longer phonemizes on its own (2.x). Returns the PCM and its sample rate.
pub fn speak(
    engine: &OfflineTts,
    voice: &TtsVoiceSpec,
    text: &str,
    speed: f32,
) -> Result<(Vec<f32>, i32), String> {
    let sentences = phonemes::phonemize(text, voice.espeak_voice)?;
    let config = GenerationConfig {
        sid: voice.speaker,
        speed,
        phoneme_codepoints: Some(sentences),
        ..Default::default()
    };
    let audio = engine
        .generate_with_config("", &config, None::<fn(&[f32], f32) -> bool>)
        .ok_or("generation failed")?;
    Ok((audio.samples().to_vec(), audio.sample_rate()))
}

/// Where the check finds its inputs.
pub struct Inputs {
    /// Folders searched for the models, in order (the download cache, the local copies…).
    pub model_dirs: Vec<PathBuf>,
    /// Android's test WAVs (`android/app/src/androidTest/assets/voice`).
    pub wavs: PathBuf,
    /// Verify each model file's SHA-256 (seconds for Parakeet's 650 MB), not only its size.
    pub verify: bool,
    /// The voices to speak with.
    pub voices: Vec<&'static TtsVoiceSpec>,
}

/// The phrases of Android's test WAVs (`android/scripts/voice/phrases.txt`: p02, p05, p13 and p31, «sí, adelante»),
/// spoken by Piper's es_ES-davefx voice.
pub const P02_TEXT: &str = "haz commit de los cambios";
pub const P05_TEXT: &str = "siempre";
pub const P13_TEXT: &str = "compila el proyecto y dime si hay errores";
pub const SI_ADELANTE_TEXT: &str = "sí, adelante";
/// The highest WER of Parakeet over the battery of the check. Over Android's 60 WAVs it is 6.5–9.2 %, with
/// the errors this battery hits: «haz» → «al» and «commit» → «cómic»/«con Mid». The int8 model gives one word
/// more or less on each platform (its kernels round differently), so the check measures the WER and prints every text, exact or not, rather than one exact text.
pub const PARAKEET_MAX_WER: f64 = 0.15;
/// The pre-roll and the trailing padding of Android's default `VadConfig`: how the pipeline cuts an utterance.
pub const PRE_SPEECH_PADDING_SEC: f64 = 0.4;
pub const POST_SPEECH_PADDING_SEC: f64 = 0.3;
/// The TTS's phrase in `locale`'s language: the voice test phrase of the common catalog (`spoken_test_phrase`, through
/// [`crate::spoken`]), the same sentence the apps say when a voice is tried.
pub fn tts_phrase(locale: &str) -> &'static str {
    crate::spoken::test_phrase(locale)
}

/// One utterance of the recognizer's battery: its label, its audio (16 kHz) and the text it says.
type Utterance = (String, Result<Vec<f32>, String>, &'static str);

/// Runs the check, printing one line per step; true when every step passed.
pub fn run(inputs: &Inputs) -> bool {
    let mut ok = true;
    let mut step = |name: &str, passed: bool, detail: String| {
        println!("{} {name}: {detail}", if passed { "PASS" } else { "FAIL" });
        // For scripts/voice-feasibility.sh, which compares the outcomes of macOS and Linux.
        println!("RESULT {name} {}", if passed { "PASS" } else { "FAIL" });
        ok &= passed;
    };

    let hosts = cpal::available_hosts()
        .iter()
        .map(|h| h.name())
        .collect::<Vec<_>>()
        .join(", ");
    step("cpal", true, format!("linked; hosts: {hosts}"));
    step(
        "piper-phonemize",
        true,
        format!("version {}", phonemes::version()),
    );

    // Silero over the three-phrase WAV.
    let mut cuts: Vec<Vec<f32>> = Vec::new();
    match locate_silero(&inputs.model_dirs) {
        Ok(Some(silero)) => {
            let started = Instant::now();
            let three = read_wav_16k(&inputs.wavs.join("p02_p05_p13_davefx.wav"));
            match three.and_then(|samples| segment(&silero, &samples).map(|s| (samples, s))) {
                Ok((samples, segments)) => {
                    let spans = segments
                        .iter()
                        .map(|s| format!("{:.2}-{:.2}", s.start, s.end))
                        .collect::<Vec<_>>();
                    step(
                        "silero",
                        segments.len() == 3,
                        format!(
                            "{} utterances [{}] in {} ms",
                            segments.len(),
                            spans.join(" "),
                            started.elapsed().as_millis()
                        ),
                    );
                    cuts = segments.iter().map(|s| cut(&samples, s)).collect();
                }
                Err(e) => step("silero", false, e),
            }
        }
        Ok(None) => step("silero", false, "silero_vad.onnx not found".into()),
        Err(e) => step("silero", false, e.to_string()),
    }

    // Parakeet over the battery: the whole WAVs, and the three utterances Silero cut as the pipeline would.
    let recognizer = match locate(&PARAKEET_V3_INT8, &inputs.model_dirs, inputs.verify) {
        Ok(Some(dir)) => {
            let started = Instant::now();
            match parakeet(&dir) {
                Ok(r) => {
                    let load_ms = started.elapsed().as_millis();
                    let mut battery: Vec<Utterance> = [
                        ("p02_davefx.wav", P02_TEXT),
                        ("p13_davefx.wav", P13_TEXT),
                        ("p31_davefx.wav", SI_ADELANTE_TEXT),
                    ]
                    .into_iter()
                    .map(|(wav, text)| {
                        (wav.to_string(), read_wav_16k(&inputs.wavs.join(wav)), text)
                    })
                    .collect();
                    for (i, (samples, text)) in
                        cuts.iter().zip([P02_TEXT, P05_TEXT, P13_TEXT]).enumerate()
                    {
                        battery.push((
                            format!("p02_p05_p13_davefx.wav, utterance {}", i + 1),
                            Ok(samples.clone()),
                            text,
                        ));
                    }
                    let (mut edits, mut words, mut decode_ms) = (0, 0, 0);
                    let mut readable = true;
                    for (label, samples, expected) in &battery {
                        match samples {
                            Ok(samples) => {
                                let started = Instant::now();
                                let text = transcribe(&r, samples);
                                decode_ms += started.elapsed().as_millis();
                                let (e, w) = word_edits(expected, &text);
                                edits += e;
                                words += w;
                                let verdict = if e == 0 {
                                    "exact".to_string()
                                } else {
                                    format!("{e} word(s) off")
                                };
                                println!("  {label}: «{text}» ({verdict}; expected «{expected}»)");
                            }
                            Err(e) => {
                                println!("  {label}: {e}");
                                readable = false;
                            }
                        }
                    }
                    let wer = if words == 0 {
                        1.0
                    } else {
                        edits as f64 / words as f64
                    };
                    step(
                        "parakeet",
                        readable && cuts.len() == 3 && wer <= PARAKEET_MAX_WER,
                        format!(
                            "WER {:.1} % over {} utterances ({edits} of {words} words; at most {:.0} %), load {load_ms} ms, decode {decode_ms} ms in all",
                            wer * 100.0,
                            battery.len(),
                            PARAKEET_MAX_WER * 100.0
                        ),
                    );
                    Some(r)
                }
                Err(e) => {
                    step("parakeet", false, e);
                    None
                }
            }
        }
        Ok(None) => {
            step(
                "parakeet",
                false,
                format!("{} not installed", PARAKEET_V3_INT8.dir_name),
            );
            None
        }
        Err(e) => {
            step("parakeet", false, e.to_string());
            None
        }
    };

    // The TTS: one phrase per voice, in its language, and Parakeet listening back to it (intelligibility).
    for voice in &inputs.voices {
        let name = format!("tts {}", voice.id);
        let dir = match locate(voice.model, &inputs.model_dirs, inputs.verify) {
            Ok(Some(dir)) => dir,
            Ok(None) => {
                step(
                    &name,
                    false,
                    format!("{} not installed", voice.model.dir_name),
                );
                continue;
            }
            Err(e) => {
                step(&name, false, e.to_string());
                continue;
            }
        };
        let phrase = tts_phrase(voice.locale);
        let started = Instant::now();
        let mut load = 0.0;
        match tts(voice, &dir).and_then(|engine| {
            load = started.elapsed().as_secs_f64();
            speak(&engine, voice, phrase, 1.0)
        }) {
            Ok((pcm, rate)) => {
                let elapsed = started.elapsed().as_secs_f64() - load;
                let seconds = pcm.len() as f64 / rate.max(1) as f64;
                let heard = recognizer
                    .as_ref()
                    .map(|r| transcribe(r, &resample(&pcm, rate, SAMPLE_RATE)));
                let wer = heard.as_deref().map(|h| word_error_rate(phrase, h));
                step(
                    &name,
                    !pcm.is_empty() && rate > 0 && pcm.iter().any(|s| s.abs() > 0.01),
                    format!(
                        "{} samples at {rate} Hz ({seconds:.2} s of audio in {elapsed:.2} s, RTF {:.2}, load {load:.2} s); Parakeet hears «{}» (WER {})",
                        pcm.len(),
                        elapsed / seconds.max(0.001),
                        heard.unwrap_or_default(),
                        wer.map(|w| format!("{w:.2}")).unwrap_or_else(|| "-".into()),
                    ),
                );
            }
            Err(e) => step(&name, false, e),
        }
    }
    ok
}
