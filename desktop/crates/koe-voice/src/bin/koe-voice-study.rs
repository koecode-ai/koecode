//! The voice bench (feature `dev`, never in the app): runs koe-voice's models and
//! sherpa-onnx, as koe-voice pins it, over a list of 16 kHz mono WAVs and writes one JSON line per file to stdout.
//! Scoring (WER, term recall, EER) is done by the scripts of `scripts/voice-bench/`.
//!
//!     koe-voice-study asr <parakeet dir> <list> [--phrases FILE] [--boosted FILE]
//!         [--greedy | --paths N [--blank-penalty X] [--length-reward X] [--hotwords-score X] [--boosted-score X] [--pieces]
//!          [--alternatives N]]
//!         Parakeet as the app loads it (koe-voice's loader: beam search, the phrases of FILE as every utterance's
//!         hotwords, one per line, and those of --boosted with the boosted score); --greedy: as it loaded before
//!         hotwords; --paths: beam search over N paths with that blank penalty and length reward (0 unless given)
//!         and hotwords scores (the app's unless given), the hotwords in text unless --pieces (the model's pieces,
//!         as the app sends them) with N other segmentations of each (the app's unless given), to compare settings. {"path", "text", "audio_ms",
//!         "decode_ms"}; the first line is {"load_ms", "hotwords"}. `KOE_STUDY_THREADS` sets the decoder's threads
//!         (the app's unless given), to run several at once without loading the machine.
//!     koe-voice-study pieces <parakeet dir> <words file>
//!         Each line of the file as the app sends it as a hotword: its pieces separated by spaces, or the line as it
//!         is when a character is no piece, and its first 4 other segmentations. {"word", "pieces", "alternatives"}.
//!     koe-voice-study embed <model.onnx> <list> [--threads N]
//!         {"path", "embedding": [...], "audio_ms", "embed_ms"}; the first line is {"load_ms", "dim"}.
//!     koe-voice-study kws <kws dir> <keywords file> <list> [--threads N]
//!         {"path", "keyword", "detect_ms"}.
//!
//!     koe-voice-study tts <models dir> <voice id> <phrases file> <out prefix>
//!         one WAV per phrase, `<out prefix>-<n>.wav` at the voice's own rate (koe-voice's catalog and synthesis).
//!     koe-voice-study vad <silero_vad.onnx> <list>
//!         Silero as the app runs it: {"path", "speech": [[start ms, end ms], …], "speech_ms", "audio_ms"}.
//!     koe-voice-study aec <silero_vad.onnx> <koe list> <user list> <out dir> [--warm S] [--stamp-error-ms MS]
//!         [--ser DB …]
//!         The app's echo canceller over Koe's voice (`<koe list>`: 16 kHz WAVs named `<lang>-<engine>-<voice>-<n>`)
//!         played into a synthetic room (a laptop's soft-clipping speaker, 2-18 ms away, a decaying tail), after
//!         --warm seconds of Koe (default 10) and with the capture stamped --stamp-error-ms off: 8 s of Koe alone, and
//!         Koe for 2 s and then the user (`<user list>`, 16 kHz) over it at each --ser (the user's level against
//!         Koe's echo, default 0 and -6 dB). Silero runs over every result as in the app. Writes
//!         `<out>/{echo,dtSER}-NNN-{mic,aec}.wav` and `cases.jsonl`, and prints one summary line: the echo removed
//!         (ERLE), the false barge-ins (runs of speech of at least 300 or 500 ms with Koe alone, per minute) and,
//!         per SER, the users heard and when (from the user's first word to 300 ms of speech).
//!
//! `<list>` holds one WAV path per line.
use koe_voice::sherpa::parakeet::sherpa_loader;
use koe_voice::sherpa::{Decoder, Hotwords, ParakeetSpeechToText, Pieces};
use sherpa_onnx::{
    KeywordSpotter, KeywordSpotterConfig, OfflineRecognizer, OfflineRecognizerConfig,
    OfflineTransducerModelConfig, SpeakerEmbeddingExtractor, SpeakerEmbeddingExtractorConfig, Wave,
};
use std::io::Write;
use std::time::Instant;

fn arg(args: &[String], name: &str) -> Option<String> {
    args.iter()
        .position(|a| a == name)
        .and_then(|i| args.get(i + 1))
        .cloned()
}

fn list(path: &str) -> Vec<String> {
    std::fs::read_to_string(path)
        .unwrap_or_else(|e| panic!("{path}: {e}"))
        .lines()
        .map(str::trim)
        .filter(|l| !l.is_empty())
        .map(String::from)
        .collect()
}

fn wave(path: &str) -> Wave {
    let w = Wave::read(path).unwrap_or_else(|| panic!("{path}: not a WAV"));
    assert_eq!(w.sample_rate(), 16_000, "{path}: not 16 kHz");
    w
}

fn ms(t: Instant) -> u128 {
    t.elapsed().as_millis()
}

fn audio_ms(w: &Wave) -> u64 {
    (w.samples().len() as u64 * 1000) / 16_000
}

fn asr(args: &[String]) {
    let dir = std::path::Path::new(&args[0]);
    let phrases: Vec<String> = arg(args, "--phrases").map(|f| list(&f)).unwrap_or_default();
    let boosted: Vec<String> = arg(args, "--boosted").map(|f| list(&f)).unwrap_or_default();
    let hotwords = Hotwords::with_boosted(&phrases, &boosted);
    let t = Instant::now();
    let decoder: Box<dyn Decoder> = if args.iter().any(|a| a == "--greedy") {
        Box::new(Greedy(recognizer(dir, None, 0.0, 0.0)))
    } else if let Some(paths) = arg(args, "--paths") {
        let penalty =
            arg(args, "--blank-penalty").map_or(0.0, |p| p.parse().expect("--blank-penalty X"));
        let reward = arg(args, "--length-reward").unwrap_or_else(|| "0".into());
        let score = arg(args, "--hotwords-score")
            .map_or(Hotwords::SCORE, |s| s.parse().expect("--hotwords-score X"));
        let pieces = args
            .iter()
            .any(|a| a == "--pieces")
            .then(|| Pieces::load(dir).expect("tokens.txt"));
        let boosted_score = arg(args, "--boosted-score").map_or(Hotwords::BOOSTED_SCORE, |s| {
            s.parse().expect("--boosted-score X")
        });
        let alternatives = arg(args, "--alternatives").map_or(Hotwords::ALTERNATIVES, |n| {
            n.parse().expect("--alternatives N")
        });
        Box::new(Beam(
            recognizer(dir, Some(paths.parse().expect("--paths N")), penalty, score),
            reward,
            pieces,
            boosted_score,
            alternatives,
        ))
    } else {
        sherpa_loader(threads())(dir).expect("Parakeet did not load")
    };
    println!(
        "{}",
        serde_json::json!({ "load_ms": ms(t), "hotwords": hotwords.len() })
    );
    for path in list(&args[1]) {
        let w = wave(&path);
        let t = Instant::now();
        let text = decoder.decode(w.samples(), &hotwords).unwrap_or_default();
        println!(
            "{}",
            serde_json::json!({ "path": path, "text": text.trim(), "audio_ms": audio_ms(&w), "decode_ms": ms(t) })
        );
    }
}

/// Parakeet with greedy search and no BPE vocabulary (`paths` None: as the app loaded it before hotwords), or with
/// modified beam search over `paths` active paths.
/// The decoder's threads: `KOE_STUDY_THREADS`, or the app's.
fn threads() -> i32 {
    std::env::var("KOE_STUDY_THREADS")
        .ok()
        .and_then(|t| t.parse().ok())
        .unwrap_or(ParakeetSpeechToText::DEFAULT_THREADS)
}

fn recognizer(
    dir: &std::path::Path,
    paths: Option<i32>,
    blank_penalty: f32,
    hotwords_score: f32,
) -> OfflineRecognizer {
    let file = |name: &str| Some(dir.join(name).to_string_lossy().into_owned());
    let mut config = OfflineRecognizerConfig::default();
    config.feat_config.sample_rate = 16_000;
    config.feat_config.feature_dim = 80;
    config.model_config.transducer = OfflineTransducerModelConfig {
        encoder: file("encoder.int8.onnx"),
        decoder: file("decoder.int8.onnx"),
        joiner: file("joiner.int8.onnx"),
    };
    config.model_config.tokens = file("tokens.txt");
    config.model_config.model_type = Some("nemo_transducer".into());
    config.model_config.num_threads = threads();
    config.model_config.provider = Some("cpu".into());
    config.decoding_method = Some("greedy_search".into());
    if let Some(paths) = paths {
        let bpe = koe_voice::sherpa::parakeet::ensure_bpe_vocab(dir).expect("bpe.vocab");
        config.decoding_method = Some("modified_beam_search".into());
        config.max_active_paths = paths;
        config.blank_penalty = blank_penalty;
        config.hotwords_score = hotwords_score;
        config.model_config.modeling_unit = Some("bpe".into());
        config.model_config.bpe_vocab = Some(bpe.to_string_lossy().into_owned());
    }
    OfflineRecognizer::create(&config).expect("Parakeet did not load")
}

/// The beam search, its `length_reward` (a stream option), the pieces to send the hotwords as, if any, the
/// boosted hotwords' score and how many other segmentations of each go with it.
struct Beam(OfflineRecognizer, String, Option<Pieces>, f32, usize);

impl Decoder for Beam {
    fn search(&self) -> koe_voice::sherpa::Search {
        koe_voice::sherpa::Search::BEAM_WITH_HOTWORDS
    }

    fn decode(&self, samples: &[f32], hotwords: &Hotwords) -> Result<String, String> {
        let stream = if hotwords.is_empty() {
            self.0.create_stream()
        } else {
            self.0
                .create_stream_with_hotwords(&hotwords.written(self.2.as_ref(), self.3, self.4))
        };
        stream.set_option("length_reward", &self.1);
        stream.accept_waveform(16_000, samples);
        self.0.decode(&stream);
        stream
            .get_result()
            .map(|r| r.text)
            .ok_or_else(|| "no result".into())
    }
}

struct Greedy(OfflineRecognizer);

impl Decoder for Greedy {
    fn search(&self) -> koe_voice::sherpa::Search {
        koe_voice::sherpa::Search::GREEDY
    }

    fn decode(&self, samples: &[f32], _hotwords: &Hotwords) -> Result<String, String> {
        let stream = self.0.create_stream();
        stream.accept_waveform(16_000, samples);
        self.0.decode(&stream);
        stream
            .get_result()
            .map(|r| r.text)
            .ok_or_else(|| "no result".into())
    }
}

fn embed(args: &[String]) {
    let threads: i32 = arg(args, "--threads").map_or(2, |t| t.parse().unwrap());
    let config = SpeakerEmbeddingExtractorConfig {
        model: Some(args[0].clone()),
        num_threads: threads,
        debug: false,
        provider: Some("cpu".into()),
    };
    let t = Instant::now();
    let extractor =
        SpeakerEmbeddingExtractor::create(&config).expect("the embedding model did not load");
    println!(
        "{}",
        serde_json::json!({ "load_ms": ms(t), "dim": extractor.dim() })
    );
    for path in list(&args[1]) {
        let w = wave(&path);
        let t = Instant::now();
        let stream = extractor.create_stream().expect("no stream");
        stream.accept_waveform(16_000, w.samples());
        stream.input_finished();
        let embedding = if extractor.is_ready(&stream) {
            extractor.compute(&stream)
        } else {
            None
        };
        println!(
            "{}",
            serde_json::json!({ "path": path, "embedding": embedding, "audio_ms": audio_ms(&w), "embed_ms": ms(t) })
        );
    }
}

fn kws(args: &[String]) {
    let dir = &args[0];
    let threads: i32 = arg(args, "--threads").map_or(1, |t| t.parse().unwrap());
    let mut config = KeywordSpotterConfig::default();
    let file = |name: &str| Some(format!("{dir}/{name}"));
    config.model_config.transducer.encoder = file("encoder.onnx");
    config.model_config.transducer.decoder = file("decoder.onnx");
    config.model_config.transducer.joiner = file("joiner.onnx");
    config.model_config.tokens = file("tokens.txt");
    config.model_config.num_threads = threads;
    config.keywords_file = Some(args[1].clone());
    let spotter = KeywordSpotter::create(&config).expect("the keyword spotter did not load");
    for path in list(&args[2]) {
        let w = wave(&path);
        let t = Instant::now();
        let stream = spotter.create_stream();
        let mut found = Vec::new();
        // Fed in 100 ms chunks, as a microphone would.
        for chunk in w.samples().chunks(1_600) {
            stream.accept_waveform(16_000, chunk);
            while spotter.is_ready(&stream) {
                spotter.decode(&stream);
                if let Some(r) = spotter.get_result(&stream) {
                    if !r.keyword.is_empty() {
                        found.push(r.keyword.clone());
                        spotter.reset(&stream);
                    }
                }
            }
        }
        println!(
            "{}",
            serde_json::json!({ "path": path, "keywords": found, "audio_ms": audio_ms(&w), "detect_ms": ms(t) })
        );
    }
}

fn tts(args: &[String]) {
    use koe_voice::catalog::TTS_VOICES;
    use koe_voice::feasibility;
    let voice = TTS_VOICES
        .iter()
        .find(|v| v.id == args[1])
        .unwrap_or_else(|| panic!("no voice {}", args[1]));
    let dir = std::path::Path::new(&args[0]).join(voice.model.dir_name);
    let engine = feasibility::tts(voice, &dir).expect("the voice did not load");
    for (n, phrase) in list(&args[2]).iter().enumerate() {
        let (samples, rate) =
            feasibility::speak(&engine, voice, phrase, 1.0).expect("synthesis failed");
        let path = format!("{}-{}.wav", args[3], n + 1);
        write_wav(&path, &samples, rate as u32);
        println!(
            "{}",
            serde_json::json!({ "path": path, "voice": voice.id, "text": phrase })
        );
    }
}

/// 16-bit mono PCM.
fn write_wav(path: &str, samples: &[f32], rate: u32) {
    let data: Vec<u8> = samples
        .iter()
        .flat_map(|s| ((s.clamp(-1.0, 1.0) * 32767.0) as i16).to_le_bytes())
        .collect();
    let mut out = Vec::with_capacity(44 + data.len());
    out.extend_from_slice(b"RIFF");
    out.extend_from_slice(&(36 + data.len() as u32).to_le_bytes());
    out.extend_from_slice(b"WAVEfmt ");
    out.extend_from_slice(&16u32.to_le_bytes());
    out.extend_from_slice(&1u16.to_le_bytes());
    out.extend_from_slice(&1u16.to_le_bytes());
    out.extend_from_slice(&rate.to_le_bytes());
    out.extend_from_slice(&(rate * 2).to_le_bytes());
    out.extend_from_slice(&2u16.to_le_bytes());
    out.extend_from_slice(&16u16.to_le_bytes());
    out.extend_from_slice(b"data");
    out.extend_from_slice(&(data.len() as u32).to_le_bytes());
    out.extend_from_slice(&data);
    std::fs::write(path, out).unwrap_or_else(|e| panic!("{path}: {e}"));
}

/// Silero as the app runs it, frame by frame (512 samples): where each file has speech.
fn vad(args: &[String]) {
    use koe_voice::audio::pcm::FRAME_SAMPLES;
    use koe_voice::audio::vad::SpeechDetector;
    let model = std::path::Path::new(&args[0]);
    let frame_ms = (FRAME_SAMPLES * 1000 / 16_000) as u64;
    for path in list(&args[1]) {
        let mut silero = koe_voice::sherpa::SileroVad::load(model).expect("Silero did not load");
        let w = wave(&path);
        let samples: Vec<i16> = w
            .samples()
            .iter()
            .map(|s| (s.clamp(-1.0, 1.0) * 32767.0) as i16)
            .collect();
        let mut runs: Vec<[u64; 2]> = Vec::new();
        for (i, frame) in samples
            .as_chunks::<{ FRAME_SAMPLES }>()
            .0
            .iter()
            .enumerate()
        {
            if silero.is_speech(frame) {
                let at = i as u64 * frame_ms;
                match runs.last_mut() {
                    Some(run) if run[1] == at => run[1] = at + frame_ms,
                    _ => runs.push([at, at + frame_ms]),
                }
            }
        }
        let speech_ms: u64 = runs.iter().map(|r| r[1] - r[0]).sum();
        println!(
            "{}",
            serde_json::json!({ "path": path, "speech": runs, "speech_ms": speech_ms, "audio_ms": audio_ms(&w) })
        );
    }
}

/// The bench's room: the direct path after `delay_ms`, then a decaying tail of `rt60` seconds.
fn room(seed: u64, delay_ms: usize, rt60: f32) -> Vec<f32> {
    let mut rng = Lcg(seed);
    let delay = delay_ms * 16;
    let len = delay + 4_000;
    let mut h = vec![0.0; len];
    h[delay] = 1.0;
    let decay = (-6.9 / (rt60 * 16_000.0)).exp();
    let mut g = 0.4;
    for tap in h.iter_mut().skip(delay + 16) {
        *tap = rng.next() * g;
        g *= decay;
    }
    h
}

struct Lcg(u64);
impl Lcg {
    fn next(&mut self) -> f32 {
        self.0 = self
            .0
            .wrapping_mul(6_364_136_223_846_793_005)
            .wrapping_add(1_442_695_040_888_963_407);
        ((self.0 >> 33) as f32 / (1u64 << 31) as f32) * 2.0 - 1.0
    }
}

fn convolve(x: &[f32], h: &[f32]) -> Vec<f32> {
    let taps: Vec<(usize, f32)> = h
        .iter()
        .copied()
        .enumerate()
        .filter(|(_, v)| v.abs() > 1e-4)
        .collect();
    let mut y = vec![0.0; x.len()];
    for (k, v) in taps {
        for i in k..x.len() {
            y[i] += v * x[i - k];
        }
    }
    y
}

fn rms(x: &[f32]) -> f32 {
    (x.iter().map(|s| s * s).sum::<f32>() / x.len().max(1) as f32)
        .sqrt()
        .max(1e-9)
}

/// The app's canceller over `mic` while `far` plays, both from the same instant, the capture stamped `error_ms` off.
fn cancel_echo(far: &[f32], mic: &[f32], error_ms: i64) -> Vec<f32> {
    use koe_voice::audio::{pcm::FRAME_SAMPLES, EchoCanceller, EchoReference};
    let nanos = |samples: usize| samples as i64 * 62_500;
    let t0 = 10_000_000_000;
    let reference = EchoReference::new();
    let mut canceller = EchoCanceller::new();
    let mut out = Vec::with_capacity(mic.len());
    let mut cleaned = vec![0i16; FRAME_SAMPLES];
    let play = |k: usize| {
        let span = (k * FRAME_SAMPLES).min(far.len())..((k + 1) * FRAME_SAMPLES).min(far.len());
        reference.add(t0 + nanos(span.start), 16_000, far[span].iter().copied());
    };
    play(0);
    for (k, frame) in mic.as_chunks::<{ FRAME_SAMPLES }>().0.iter().enumerate() {
        play(k + 1);
        let pcm: Vec<i16> = frame
            .iter()
            .map(|s| (s.clamp(-1.0, 1.0) * 32767.0) as i16)
            .collect();
        canceller.process(
            &pcm,
            t0 + nanos((k + 1) * FRAME_SAMPLES) + error_ms * 1_000_000,
            &reference,
            &mut cleaned,
        );
        out.extend(cleaned.iter().map(|&s| s as f32 / 32768.0));
    }
    // The canceller hands every frame a chunk later: line the output up with the mic again.
    out.drain(..EchoCanceller::DELAY_SAMPLES);
    out
}

/// Silero over `samples` as the app runs it: the runs of speech, in ms.
fn speech_runs(model: &std::path::Path, samples: &[f32]) -> Vec<[u64; 2]> {
    use koe_voice::audio::pcm::FRAME_SAMPLES;
    use koe_voice::audio::vad::SpeechDetector;
    let mut silero = koe_voice::sherpa::SileroVad::load(model).expect("Silero did not load");
    let frame_ms = (FRAME_SAMPLES * 1000 / 16_000) as u64;
    let mut runs: Vec<[u64; 2]> = Vec::new();
    let pcm: Vec<i16> = samples
        .iter()
        .map(|s| (s.clamp(-1.0, 1.0) * 32767.0) as i16)
        .collect();
    for (i, frame) in pcm.as_chunks::<{ FRAME_SAMPLES }>().0.iter().enumerate() {
        if silero.is_speech(frame) {
            let at = i as u64 * frame_ms;
            match runs.last_mut() {
                Some(run) if run[1] == at => run[1] = at + frame_ms,
                _ => runs.push([at, at + frame_ms]),
            }
        }
    }
    runs
}

fn aec(args: &[String]) {
    let model = std::path::Path::new(&args[0]);
    let out = &args[3];
    std::fs::create_dir_all(out).unwrap_or_else(|e| panic!("{out}: {e}"));
    let warm: usize = arg(args, "--warm").map_or(10, |v| v.parse().expect("--warm"));
    let error_ms: i64 =
        arg(args, "--stamp-error-ms").map_or(0, |v| v.parse().expect("--stamp-error-ms"));
    let mut sers: Vec<f32> = args
        .windows(2)
        .filter(|w| w[0] == "--ser")
        .map(|w| w[1].parse().expect("--ser"))
        .collect();
    if sers.is_empty() {
        sers = vec![0.0, -6.0];
    }
    let samples = |p: &str| wave(p).samples().to_vec();
    let mut voices: std::collections::BTreeMap<String, Vec<Vec<f32>>> = Default::default();
    for p in list(&args[1]) {
        let name = p.rsplit('/').next().unwrap().trim_end_matches(".wav");
        let voice = name[..name.rfind('-').unwrap()].to_string();
        voices.entry(voice).or_default().push(samples(&p));
    }
    let far_stream = |voice: &[Vec<f32>], start: usize, len: usize| {
        let mut far = Vec::with_capacity(len + 16_000);
        let mut i = start;
        while far.len() < len {
            far.extend_from_slice(&voice[i % voice.len()]);
            far.extend(std::iter::repeat_n(0.0, 3_200));
            i += 1;
        }
        far.truncate(len);
        far
    };
    let speaker = |x: &[f32]| {
        x.iter()
            .map(|s| (1.5 * s).tanh() / 1.5)
            .collect::<Vec<f32>>()
    };
    let noise = 10f32.powf(-55.0 / 20.0);
    let mut cases = std::fs::File::create(format!("{out}/cases.jsonl")).unwrap();
    let (mut erle, mut koe_ms, mut false_300, mut false_500) = (Vec::new(), 0u64, 0u64, 0u64);
    let mut heard: std::collections::BTreeMap<String, (usize, Vec<u64>)> = Default::default();
    let ser_tag = |ser: f32| format!("dt{}", ser.round() as i32).replace('-', "m");
    let false_runs = |runs: &[[u64; 2]], until: u64, need: u64| {
        runs.iter()
            .filter(|r| r[1] - r[0] >= need && r[0] + need <= until)
            .count() as u64
    };
    for (n, user_path) in list(&args[2]).iter().enumerate() {
        let name = user_path.rsplit('/').next().unwrap();
        let lang = if user_path.contains("/es/") || name.starts_with("es-") {
            "es"
        } else {
            "en"
        };
        let names: Vec<&String> = voices.keys().filter(|v| v.starts_with(lang)).collect();
        let voice = &voices[names[n % names.len()]];
        let user = samples(user_path);
        let h = room(n as u64 + 1, 2 + (n % 5) * 4, 0.25 + (n % 3) as f32 * 0.1);
        let lead = warm * 16_000;
        let mut rng = Lcg(1_000 + n as u64);
        // Koe alone.
        let far = far_stream(voice, n, lead + 8 * 16_000);
        let echo = convolve(&speaker(&far), &h);
        let gain = 0.3 / rms(&echo) * rms(&far);
        let mic: Vec<f32> = echo.iter().map(|e| e * gain + rng.next() * noise).collect();
        let clean = cancel_echo(&far, &mic, error_ms);
        let (mic, clean) = (&mic[lead..], &clean[lead..clean.len().min(mic.len())]);
        let late = 4 * 16_000..clean.len();
        let e = 20.0 * (rms(&mic[late.clone()]) / rms(&clean[late])).log10();
        erle.push(e);
        let runs = speech_runs(model, clean);
        koe_ms += clean.len() as u64 / 16;
        false_300 += false_runs(&runs, u64::MAX, 300);
        false_500 += false_runs(&runs, u64::MAX, 500);
        write_wav(&format!("{out}/echo-{n:03}-mic.wav"), mic, 16_000);
        write_wav(&format!("{out}/echo-{n:03}-aec.wav"), clean, 16_000);
        writeln!(
            cases,
            "{}",
            serde_json::json!({ "kind": "echo", "n": n, "erle_db": e, "speech": runs })
        )
        .unwrap();
        // The user over Koe, 2 s after Koe starts.
        let start = lead + 2 * 16_000;
        let total = start + user.len() + 8_000;
        let far = far_stream(voice, n + 3, total);
        let echo = convolve(&speaker(&far), &h);
        let echo_rms = rms(&echo[start..start + user.len()]);
        for &ser in &sers {
            let g = rms(&user) / echo_rms / 10f32.powf(ser / 20.0);
            let mut rng = Lcg(2_000 + n as u64);
            let mic: Vec<f32> = (0..total)
                .map(|i| {
                    echo[i] * g
                        + if (start..start + user.len()).contains(&i) {
                            user[i - start]
                        } else {
                            0.0
                        }
                        + rng.next() * noise
                })
                .collect();
            let clean = cancel_echo(&far, &mic, error_ms);
            let (mic, clean) = (&mic[lead..], &clean[lead..clean.len().min(mic.len())]);
            let runs = speech_runs(model, clean);
            koe_ms += 2_000;
            false_300 += false_runs(&runs, 2_000, 300);
            false_500 += false_runs(&runs, 2_000, 500);
            // Heard: the first 300 ms of speech after the user starts.
            let at = runs.iter().find_map(|r| {
                let from = r[0].max(2_000);
                (r[1] >= from + 300).then_some(from + 300 - 2_000)
            });
            let tag = ser_tag(ser);
            let entry = heard.entry(tag.clone()).or_default();
            entry.0 += 1;
            entry.1.extend(at);
            write_wav(&format!("{out}/{tag}-{n:03}-mic.wav"), mic, 16_000);
            write_wav(&format!("{out}/{tag}-{n:03}-aec.wav"), clean, 16_000);
            writeln!(
                cases,
                "{}",
                serde_json::json!({ "kind": tag, "n": n, "user": user_path, "user_from_ms": 2_000, "speech": runs, "heard_after_ms": at })
            )
            .unwrap();
        }
    }
    let median = |v: &mut Vec<f32>| {
        v.sort_by(f32::total_cmp);
        v.get(v.len() / 2).copied()
    };
    let per_min = |n: u64| n as f64 * 60_000.0 / koe_ms.max(1) as f64;
    let users: serde_json::Map<String, serde_json::Value> = heard
        .into_iter()
        .map(|(tag, (total, mut at))| {
            at.sort();
            let pick = |q: f64| at.get(((at.len() as f64 - 1.0) * q).round() as usize).copied();
            (tag, serde_json::json!({ "heard": at.len(), "of": total, "median_ms": pick(0.5), "p90_ms": pick(0.9) }))
        })
        .collect();
    println!(
        "{}",
        serde_json::json!({
            "erle_median_db": median(&mut erle),
            "koe_alone_s": koe_ms / 1000,
            "false_barge_ins_per_min": { "300ms": per_min(false_300), "500ms": per_min(false_500) },
            "users": users,
        })
    );
}

fn pieces(args: &[String]) {
    let pieces = Pieces::load(std::path::Path::new(&args[0])).expect("tokens.txt");
    for word in list(&args[1]) {
        let split = pieces.split(&word).map(|p| p.join(" "));
        let alternatives: Vec<String> = pieces
            .alternatives(&word, 4)
            .iter()
            .map(|p| p.join(" "))
            .collect();
        println!(
            "{}",
            serde_json::json!({ "word": word, "pieces": split, "alternatives": alternatives })
        );
    }
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    match args.first().map(String::as_str) {
        Some("asr") => asr(&args[1..]),
        Some("pieces") => pieces(&args[1..]),
        Some("embed") => embed(&args[1..]),
        Some("kws") => kws(&args[1..]),
        Some("tts") => tts(&args[1..]),
        Some("vad") => vad(&args[1..]),
        Some("aec") => aec(&args[1..]),
        _ => {
            eprintln!("usage: koe-voice-study asr|pieces|embed|kws|tts|vad|aec … (see the source)");
            std::process::exit(2);
        }
    }
}
