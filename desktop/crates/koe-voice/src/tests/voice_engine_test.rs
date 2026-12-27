//! The Rust half of the adapter ([`VoiceEngine`]) with the crate's fakes: what `VoiceAudioAdapterTest` checks over the
//! fake engine of `@koe/voice` (testFixtures/adapter/FakeVoiceEngine.ts), here over the real gate, pipeline, queue and
//! load generations. Not translations: the Kotlin tests are in packages/voice/test/adapter.

use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::mpsc::{self, Receiver};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde_json::Value;

use crate::audio::{
    AudioFrameSource, AudioOutput, CaptureError, Facts, PcmClip, PlaybackEnd, PlaybackGate,
    PlaybackListener, SourceError, SpeechDetector,
};
use crate::engine::{
    CaptureRoutes, Command, EngineServices, EngineThreads, Event, Recordings, RouteSnapshot,
    SpeakerEmbedder, SpeakerFailure, SpeakerServices, VoiceEngine, VoicePrints,
};
use crate::recognition::{RecognizerAvailability, RecognizerChoice, SpeechToText};
use crate::testing::{
    quiet_frame, speech_frame, FakeClock, FakeDetector, FakeDetectorHandle, FakeRecognizer,
    FakeTtsEngine, Gate,
};
use crate::time::{Executor, MonotonicClock, ThreadExecutor};
use crate::tone::ToneSynth;

const BOUND: Duration = Duration::from_secs(10);

/// Delivers the frames the test sends, until the run is torn down.
struct ChannelSource {
    frames: Mutex<Receiver<Vec<i16>>>,
    done: mpsc::Sender<()>,
}

impl AudioFrameSource for ChannelSource {
    fn label(&self) -> String {
        "test".into()
    }

    fn run(
        &self,
        is_active: &dyn Fn() -> bool,
        on_started: &mut dyn FnMut(Facts),
        on_frame: &mut dyn FnMut(&[i16]),
    ) -> Result<(), SourceError> {
        on_started(Facts::new());
        let frames = self.frames.lock().unwrap();
        while is_active() {
            match frames.recv_timeout(Duration::from_millis(5)) {
                Ok(frame) if frame.is_empty() => {
                    let _ = self.done.send(());
                }
                Ok(frame) => on_frame(&frame),
                Err(mpsc::RecvTimeoutError::Timeout) => {}
                Err(mpsc::RecvTimeoutError::Disconnected) => break,
            }
        }
        Ok(())
    }
}

struct TestRoutes {
    source: Mutex<Option<ChannelSource>>,
}

impl CaptureRoutes for TestRoutes {
    fn begin_capture(
        &self,
        _allow_bluetooth: bool,
    ) -> Result<Box<dyn AudioFrameSource>, CaptureError> {
        Ok(Box::new(self.source.lock().unwrap().take().unwrap()))
    }

    fn snapshot(&self) -> RouteSnapshot {
        RouteSnapshot {
            mic_permission: true,
            ..RouteSnapshot::default()
        }
    }
}

/// An output whose clips the test ends.
#[derive(Default)]
struct HeldOutput {
    plays: Mutex<Vec<Box<dyn PlaybackListener>>>,
    stops: AtomicUsize,
    pauses: AtomicUsize,
    resumes: AtomicUsize,
}

impl AudioOutput for HeldOutput {
    fn pause(&self) {
        self.pauses.fetch_add(1, Ordering::SeqCst);
    }

    fn resume(&self) {
        self.resumes.fetch_add(1, Ordering::SeqCst);
    }

    fn play(&self, _clip: PcmClip, _kind: &str, listener: Box<dyn PlaybackListener>) {
        self.plays.lock().unwrap().push(listener);
    }

    fn stop(&self) {
        self.stops.fetch_add(1, Ordering::SeqCst);
    }
}

impl HeldOutput {
    /// What it holds starts to sound.
    fn start_all(&self) {
        for listener in self.plays.lock().unwrap().iter() {
            listener.on_started();
        }
    }

    fn end_all(&self, now: i64) {
        for listener in self.plays.lock().unwrap().drain(..) {
            listener.on_started();
            listener.on_ended(PlaybackEnd {
                completed: true,
                ended_at_ms: now,
                output_latency_ms: 20,
            });
        }
    }
}

struct Rig {
    clock: Arc<FakeClock>,
    engine: VoiceEngine,
    events: Receiver<Value>,
    frames: mpsc::Sender<Vec<i16>>,
    fed: Receiver<()>,
    detector: FakeDetector,
    recognizer: Arc<FakeRecognizer>,
    /// Whether the recognizer can hear the language (its model is on the machine).
    recognizer_ready: Arc<AtomicBool>,
    tts: Arc<FakeTtsEngine>,
    tts_output: Arc<HeldOutput>,
    tone_output: Arc<HeldOutput>,
    echo_ready: Arc<AtomicBool>,
    log: Arc<Captured>,
}

impl Rig {
    fn new() -> Self {
        Self::keeping(None)
    }

    /// With the utterances kept in `recordings` when the pipeline says so.
    fn keeping(recordings: Option<Arc<Recordings>>) -> Self {
        Self::with(recordings, None)
    }

    fn with(recordings: Option<Arc<Recordings>>, speaker: Option<SpeakerServices>) -> Self {
        let log = Arc::new(Captured::default());
        let clock = Arc::new(FakeClock::new(1_000));
        let (frames, receiver) = mpsc::channel();
        let (done, fed) = mpsc::channel();
        let detector = FakeDetector::default();
        let recognizer_ready = Arc::new(AtomicBool::new(true));
        let model_here = recognizer_ready.clone();
        let recognizer = Arc::new(FakeRecognizer::new(
            RecognizerChoice::Parakeet,
            Box::new(move || {
                Ok(if model_here.load(Ordering::SeqCst) {
                    RecognizerAvailability::Ready
                } else {
                    RecognizerAvailability::NeedsModel
                })
            }),
        ));
        let tts = Arc::new(FakeTtsEngine::new());
        let tts_output = Arc::new(HeldOutput::default());
        let tone_output = Arc::new(HeldOutput::default());
        let loaded = detector.clone();
        let echo_ready = Arc::new(AtomicBool::new(true));
        let ready = echo_ready.clone();
        let services = EngineServices {
            routes: Arc::new(TestRoutes {
                source: Mutex::new(Some(ChannelSource {
                    frames: Mutex::new(receiver),
                    done,
                })),
            }),
            load_detector: Box::new(move || {
                Ok(Box::new(FakeDetectorHandle(loaded.clone())) as Box<dyn SpeechDetector>)
            }),
            recognizers: vec![recognizer.clone() as Arc<dyn SpeechToText>],
            tts_engine: tts.clone(),
            tts_output: tts_output.clone(),
            tone_output: tone_output.clone(),
            tone_synth: ToneSynth::new(16_000),
            gate: Arc::new(PlaybackGate::new(clock.clone())),
            clock: clock.clone(),
            log: log.clone(),
            recordings,
            speaker,
            echo_ready: Arc::new(move || ready.load(Ordering::SeqCst)),
        };
        let threads = EngineThreads {
            capture: Arc::new(ThreadExecutor::new("koe-voice-capture-test").unwrap()),
            work: Arc::new(ThreadExecutor::new("koe-voice-work-test").unwrap()),
            synthesis: Arc::new(Inline),
        };
        let (sink, events) = mpsc::channel();
        let sink = Mutex::new(sink);
        let engine = VoiceEngine::new(
            services,
            threads,
            Arc::new(move |event: Event| {
                let _ = sink.lock().unwrap().send(event.to_json());
            }),
        );
        Self {
            clock,
            engine,
            events,
            frames,
            fed,
            detector,
            recognizer,
            recognizer_ready,
            tts,
            tts_output,
            tone_output,
            echo_ready,
            log,
        }
    }

    fn command(&self, json: Value) {
        self.engine.handle(Command::from_json(json).unwrap());
    }

    /// The next event named `name`, skipping the others (levels, routes…).
    fn next(&self, name: &str) -> Value {
        loop {
            let event = self.events.recv_timeout(BOUND).expect(name);
            if event["event"] == name {
                return event;
            }
        }
    }

    /// Every event until now, without waiting.
    fn drain(&self) -> Vec<Value> {
        self.events.try_iter().collect()
    }

    fn feed(&self, frames: Vec<Vec<i16>>) {
        for frame in frames {
            self.frames.send(frame).unwrap();
        }
        self.frames.send(Vec::new()).unwrap();
        self.fed.recv_timeout(BOUND).unwrap();
    }

    fn phrase(&self) {
        self.feed([vec![speech_frame(); 20], vec![quiet_frame(); 60]].concat());
    }

    fn load_and_capture(&self) {
        self.command(serde_json::json!({"cmd": "load", "generation": 1, "recognizer": "parakeet", "locale": "es-ES"}));
        assert_eq!(Value::Null, self.next("loaded")["failure"]);
        self.command(serde_json::json!({
            "cmd": "pipeline", "listening": true, "permission": false, "userSilenceSec": 1.5, "locale": "es-ES"
        }));
        self.command(serde_json::json!({"cmd": "captureStart", "run": 1, "allowBluetooth": true}));
        self.next("captureStarted");
    }
}

struct Inline;

impl Executor for Inline {
    fn execute(&self, task: Box<dyn FnOnce() + Send>) {
        task();
    }
}

#[test]
fn a_phrase_streams_to_parakeet_and_its_result_comes_with_its_id() {
    let rig = Rig::new();
    rig.load_and_capture();
    rig.phrase();
    assert_eq!(1, rig.next("speechStarted")["id"]);
    let utterance = rig.next("utterance");
    assert_eq!(true, utterance["streamed"]);
    rig.recognizer.sessions()[0].answer("hola");
    let result = rig.next("result");
    assert_eq!(
        (1, "hola"),
        (
            result["id"].as_i64().unwrap(),
            result["text"].as_str().unwrap()
        )
    );
}

/// With `keepAudio`, each utterance's audio is a WAV in the recordings folder and its transcript a line of the
/// bench's manifest and list; without it, nothing is written. An utterance not heard keeps its WAV, with no line.
#[test]
fn the_utterances_are_kept_with_their_transcripts_only_when_the_user_asks() {
    let dir = tempfile::tempdir().unwrap();
    let rig = Rig::keeping(Some(Arc::new(Recordings::new(dir.path()))));
    rig.load_and_capture();
    let wavs = || {
        let mut wavs: Vec<_> = std::fs::read_dir(dir.path())
            .unwrap()
            .map(|e| e.unwrap().path())
            .filter(|p| p.extension().is_some_and(|e| e == "wav"))
            .collect();
        wavs.sort();
        wavs
    };
    let lines = |name: &str| -> Vec<String> {
        std::fs::read_to_string(dir.path().join(name))
            .map(|t| t.lines().map(String::from).collect())
            .unwrap_or_default()
    };
    // The files are written on the work thread: wait for them.
    let wait = |done: &dyn Fn() -> bool| {
        let start = std::time::Instant::now();
        while !done() {
            assert!(start.elapsed() < BOUND, "never written");
            std::thread::sleep(Duration::from_millis(5));
        }
    };

    // Off (the default): nothing.
    rig.phrase();
    rig.next("utterance");
    rig.recognizer.sessions()[0].answer("hola");
    rig.next("result");
    rig.command(serde_json::json!({
        "cmd": "pipeline", "listening": true, "permission": false, "userSilenceSec": 1.5, "locale": "es-ES",
        "keepAudio": true
    }));
    // On: the WAV, then its line once it is heard.
    rig.phrase();
    let utterance = rig.next("utterance");
    rig.recognizer.sessions()[1].answer("haz commit");
    rig.next("result");
    wait(&|| lines(Recordings::LIST).len() == 1);
    let kept = wavs();
    assert_eq!(1, kept.len());
    assert!(kept[0]
        .file_name()
        .unwrap()
        .to_string_lossy()
        .ends_with(&format!("-{}.wav", utterance["id"])));
    let audio = crate::audio::wav::read_file(&kept[0]).unwrap();
    assert_eq!(16_000, audio.sample_rate);
    // The utterance as the adapter got it.
    assert_eq!(
        utterance["samples"].as_str().unwrap(),
        crate::engine::protocol::samples_to_base64(&audio.samples)
    );
    let line: Value = serde_json::from_str(&lines(Recordings::MANIFEST)[0]).unwrap();
    assert_eq!(
        serde_json::json!({
            "path": kept[0].to_string_lossy(), "text": "haz commit", "heard": "haz commit", "lang": "es"
        }),
        line
    );
    assert_eq!(
        vec![kept[0].to_string_lossy().into_owned()],
        lines(Recordings::LIST)
    );
    // Not heard: its WAV stays, with no line.
    rig.phrase();
    rig.next("utterance");
    rig.recognizer.sessions()[2].answer("");
    rig.next("result");
    wait(&|| wavs().len() == 2);
    assert_eq!(1, lines(Recordings::MANIFEST).len());
}

/// An utterance nothing streamed (its recognizer was loaded once it had started) is transcribed whole, under another
/// id: its audio kept still gets its line.
#[test]
fn an_utterance_transcribed_whole_closes_its_recording() {
    let dir = tempfile::tempdir().unwrap();
    let rig = Rig::keeping(Some(Arc::new(Recordings::new(dir.path()))));
    rig.recognizer_ready.store(false, Ordering::SeqCst);
    rig.command(serde_json::json!({"cmd": "load", "generation": 1, "recognizer": "parakeet", "locale": "es-ES"}));
    assert_ne!(Value::Null, rig.next("loaded")["failure"]);
    rig.command(serde_json::json!({
        "cmd": "pipeline", "listening": true, "permission": false, "userSilenceSec": 1.5, "locale": "es-ES",
        "keepAudio": true
    }));
    rig.command(serde_json::json!({"cmd": "captureStart", "run": 1, "allowBluetooth": true}));
    rig.next("captureStarted");
    rig.phrase();
    let utterance = rig.next("utterance");
    assert_eq!(false, utterance["streamed"]);
    rig.recognizer_ready.store(true, Ordering::SeqCst);
    rig.command(serde_json::json!({"cmd": "load", "generation": 2, "recognizer": "parakeet", "locale": "es-ES"}));
    rig.next("loaded");
    rig.command(serde_json::json!({
        "cmd": "transcribe", "id": -1, "utterance": utterance["id"], "samples": utterance["samples"], "locale": "es-ES"
    }));
    let start = std::time::Instant::now();
    while rig.recognizer.sessions().is_empty() {
        assert!(start.elapsed() < BOUND, "no session");
        std::thread::sleep(Duration::from_millis(5));
    }
    rig.recognizer.sessions()[0].answer("haz commit");
    assert_eq!(-1, rig.next("result")["id"]);

    let manifest = dir.path().join(Recordings::MANIFEST);
    // Its line is whole once it ends.
    let written = || std::fs::read_to_string(&manifest).unwrap_or_default();
    while !written().ends_with('\n') {
        assert!(start.elapsed() < BOUND, "its recording was never closed");
        std::thread::sleep(Duration::from_millis(5));
    }
    let line: Value = serde_json::from_str(&written()).unwrap();
    assert_eq!("haz commit", line["heard"]);
}

#[test]
fn the_vad_hears_nothing_while_our_own_audio_sounds_nor_until_it_drains() {
    let rig = Rig::new();
    rig.load_and_capture();
    rig.command(serde_json::json!({
        "cmd": "speak", "message": 7, "text": "Respuesta larga.", "locale": "es-ES", "voice": null, "speed": 1.0
    }));
    // Sounding: deaf.
    rig.phrase();
    assert!(!rig.drain().iter().any(|e| e["event"] == "speechStarted"));
    // Ended, but still draining (latency + margin): deaf.
    rig.tts_output.end_all(rig.clock.now_ms());
    assert_eq!(7, rig.next("ttsFinished")["message"]);
    rig.phrase();
    assert!(!rig.drain().iter().any(|e| e["event"] == "speechStarted"));
    // Drained: heard.
    rig.clock.advance(20 + PlaybackGate::SPEAKER_MARGIN_MS);
    rig.phrase();
    rig.next("speechStarted");
}

#[test]
fn speech_reports_its_start_and_end_with_the_adapter_id_and_a_stop_cancels_at_once() {
    let rig = Rig::new();
    rig.command(serde_json::json!({
        "cmd": "speak", "message": 41, "text": "<b>Hola</b>", "locale": "es-ES", "voice": null, "speed": 1.0
    }));
    // Its tags stripped before the synthesis, as Swift's TTS (`SpeechText`).
    assert_eq!(
        vec![crate::speech::speech_text::strip_tags("<b>Hola</b>")],
        rig.tts.synthesized()
    );
    rig.tts_output.end_all(rig.clock.now_ms());
    assert_eq!(41, rig.next("ttsStarted")["message"]);
    let end = rig.next("ttsFinished");
    assert_eq!(
        ("Completed", true),
        (
            end["outcome"].as_str().unwrap(),
            end["idle"].as_bool().unwrap()
        )
    );

    rig.command(serde_json::json!({
        "cmd": "speak", "message": 42, "text": "Uno. Dos.", "locale": "es-ES", "voice": null, "speed": 1.0
    }));
    rig.command(serde_json::json!({"cmd": "stopTts"}));
    assert_eq!(1, rig.tts.cancels());
    assert_eq!(1, rig.tts_output.stops.load(Ordering::SeqCst));
    assert_eq!("Stopped", rig.next("ttsFinished")["outcome"]);
}

/// The voice test's «Speech» step: the voice of the settings is loaded before the first phrase, and a voice that cannot
/// load says why.
#[test]
fn the_voice_is_prepared_before_the_first_phrase_and_a_failed_load_says_why() {
    let rig = Rig::new();
    rig.command(serde_json::json!({
        "cmd": "prepareSpeech", "token": 7, "locale": "es-ES", "voice": "kokoro-ef_dora"
    }));
    let ready = rig.next("speechPrepared");
    assert_eq!(
        (7, true),
        (ready["token"].as_u64().unwrap(), ready["error"].is_null())
    );
    let prepared = rig.tts.prepared();
    assert_eq!(1, prepared.len());
    assert_eq!(
        ("es-ES".to_string(), Some("kokoro-ef_dora")),
        (
            prepared[0].locale().to_language_tag(),
            prepared[0].voice_id()
        )
    );
    assert!(rig.tts.synthesized().is_empty());

    rig.tts.fail_prepare("kokoro is not installed");
    rig.command(
        serde_json::json!({"cmd": "prepareSpeech", "token": 8, "locale": "es-ES", "voice": null}),
    );
    let failed = rig.next("speechPrepared");
    assert_eq!(
        (8, "kokoro is not installed"),
        (
            failed["token"].as_u64().unwrap(),
            failed["error"].as_str().unwrap()
        )
    );
}

/// Not in Android's: the reply of `VoiceAudioAdapterTest`'s markdown case, as the adapter sends it without its markdown,
/// is read sentence by sentence, a heading on its own, with the tag's brackets gone.
#[test]
fn a_reply_without_its_markdown_is_read_line_by_line_without_tag_brackets() {
    let rig = Rig::new();
    rig.command(serde_json::json!({
        "cmd": "speak", "message": 43, "text": "Hecho\nListo: mira <Button> en main.kt.", "locale": "es-ES",
        "voice": null, "speed": 1.0
    }));
    rig.tts_output.end_all(rig.clock.now_ms());
    rig.tts_output.end_all(rig.clock.now_ms());
    assert_eq!(
        vec![
            "Hecho".to_string(),
            "Listo: mira Button en main.kt.".to_string()
        ],
        rig.tts.synthesized()
    );
}

#[test]
fn a_tone_that_must_not_sound_ends_at_once_and_one_that_sounds_at_its_real_end() {
    let rig = Rig::new();
    let off = serde_json::json!({"enabled": false, "feedbackVolume": 0.8, "toolVolume": 0.7, "processingVolume": 0.7});
    rig.command(serde_json::json!({"cmd": "tone", "token": 1, "tone": "ready", "settings": off, "speakerMuted": false}));
    assert_eq!(1, rig.next("toneEnded")["token"]);
    assert!(rig.tone_output.plays.lock().unwrap().is_empty());

    let on = serde_json::json!({"enabled": true, "feedbackVolume": 0.8, "toolVolume": 0.7, "processingVolume": 0.7});
    rig.command(serde_json::json!({"cmd": "tone", "token": 2, "tone": "sent", "settings": on, "speakerMuted": true}));
    assert!(rig.drain().is_empty());
    rig.tone_output.end_all(rig.clock.now_ms());
    assert_eq!(2, rig.next("toneEnded")["token"]);
}

#[test]
fn voice_stopped_while_the_recognizer_loads_frees_what_the_load_took() {
    let rig = Rig::new();
    let gate = Arc::new(Gate::new());
    *rig.recognizer.prepare_gate.lock().unwrap() = Some(gate.clone());
    rig.command(serde_json::json!({"cmd": "load", "generation": 1, "recognizer": "parakeet", "locale": "es-ES"}));
    rig.command(serde_json::json!({"cmd": "stop", "unload": true}));
    gate.open();
    // The release runs on the work thread, after the load.
    let deadline = std::time::Instant::now() + BOUND;
    while rig.recognizer.releases() == 0 && std::time::Instant::now() < deadline {
        std::thread::yield_now();
    }
    assert_eq!(1, rig.recognizer.releases());
    assert!(rig.detector.closed());
    assert!(!rig.drain().iter().any(|e| e["event"] == "loaded"));
}

/// Barge-in: the adapter allows it and Koe speaks, so the VoiceFSM paused the VAD.
fn koe_speaks_with_barge_in(rig: &Rig) {
    rig.load_and_capture();
    rig.command(serde_json::json!({
        "cmd": "pipeline", "listening": false, "permission": false, "userSilenceSec": 1.5, "locale": "es-ES",
        "bargeIn": true
    }));
    rig.command(serde_json::json!({
        "cmd": "speak", "message": 7, "text": "Respuesta larga.", "locale": "es-ES", "voice": null, "speed": 1.0
    }));
    rig.tts_output.start_all();
    assert_eq!(7, rig.next("ttsStarted")["message"]);
}

fn barge_in_frames() -> usize {
    (crate::engine::UtterancePipeline::BARGE_IN_SPEECH_MS * 16_000 / 1_000 / 512 + 1) as usize
}

#[test]
fn with_barge_in_the_user_talking_over_koe_is_told_and_koe_holds_and_goes_on_when_asked() {
    let rig = Rig::new();
    koe_speaks_with_barge_in(&rig);
    // Koe's voice does not close the gate: the echo canceller takes it out.
    rig.feed(vec![speech_frame(); barge_in_frames()]);
    let events = rig.drain();
    assert!(!events.iter().any(|e| e["event"] == "gate"), "{events:?}");
    assert!(!events.iter().any(|e| e["event"] == "speechStarted"));
    assert_eq!(
        1,
        events.iter().filter(|e| e["event"] == "bargedIn").count(),
        "{events:?}"
    );

    // Held while the user talks: nothing more is watched for, so the user's next words are no second barge-in.
    rig.command(serde_json::json!({"cmd": "pauseTts"}));
    assert_eq!(1, rig.tts_output.pauses.load(Ordering::SeqCst));
    rig.feed(vec![quiet_frame(); 60]);
    rig.next("utterance");
    rig.feed(vec![speech_frame(); barge_in_frames() * 2]);
    assert!(!rig.drain().iter().any(|e| e["event"] == "bargedIn"));
    // It was not the user: Koe goes on, and the user may talk over it again.
    rig.command(serde_json::json!({"cmd": "resumeTts"}));
    assert_eq!(1, rig.tts_output.resumes.load(Ordering::SeqCst));
    rig.feed(vec![quiet_frame(); 2]);
    rig.feed(vec![speech_frame(); barge_in_frames()]);
    rig.next("bargedIn");
}

/// Cancelled while the user talks over Koe, with no tone to close the gate: the VAD was paused already, so only the
/// drop ends the utterance.
#[test]
fn a_barge_in_dropped_leaves_the_next_phrase_alone() {
    let rig = Rig::new();
    koe_speaks_with_barge_in(&rig);
    rig.feed(vec![speech_frame(); barge_in_frames()]);
    let barged_in = rig.next("bargedIn")["id"].clone();
    rig.command(serde_json::json!({"cmd": "pauseTts"}));
    rig.command(serde_json::json!({"cmd": "stopTts"}));
    rig.command(serde_json::json!({"cmd": "dropUtterance"}));
    rig.command(serde_json::json!({
        "cmd": "pipeline", "listening": true, "permission": false, "userSilenceSec": 1.5, "locale": "es-ES",
        "bargeIn": true
    }));
    rig.phrase();
    let events = rig.drain();
    let ids = |name: &str| -> Vec<Value> {
        let named = events.iter().filter(|e| e["event"] == name);
        named.map(|e| e["id"].clone()).collect()
    };
    assert_eq!(vec![barged_in], ids("discarded"), "{events:?}");
    assert_eq!(1, ids("speechStarted").len(), "{events:?}");
    assert_eq!(ids("speechStarted"), ids("utterance"));
}

#[test]
fn until_the_echo_canceller_is_ready_koe_speaking_keeps_the_gate_closed() {
    let rig = Rig::new();
    rig.echo_ready.store(false, Ordering::SeqCst);
    koe_speaks_with_barge_in(&rig);
    rig.feed(vec![speech_frame(); barge_in_frames() * 2]);
    let events = rig.drain();
    assert!(events.iter().any(|e| e["event"] == "gate"), "{events:?}");
    assert!(!events.iter().any(|e| e["event"] == "bargedIn"));
}

#[test]
fn once_koe_is_done_nothing_is_watched() {
    let rig = Rig::new();
    koe_speaks_with_barge_in(&rig);
    rig.tts_output.end_all(rig.clock.now_ms());
    rig.next("ttsFinished");
    rig.feed(vec![speech_frame(); barge_in_frames() * 2]);
    assert!(!rig.drain().iter().any(|e| e["event"] == "bargedIn"));
}

/// The voice log, kept to read.
#[derive(Default)]
struct Captured(Mutex<Vec<(String, Facts)>>);

impl crate::log::VoiceLog for Captured {
    fn log(&self, event: &str, facts: Facts) {
        self.0.lock().unwrap().push((event.to_string(), facts));
    }
}

impl Captured {
    fn lines(&self) -> Vec<String> {
        self.0
            .lock()
            .unwrap()
            .iter()
            .map(|(name, facts)| format!("{name} {}", Value::Object(facts.clone())))
            .collect()
    }
}

/// How the fake embedder answers.
#[derive(Clone, Copy, PartialEq)]
enum Embeds {
    /// `[3a + 4b, 4a - 3b]` for `a` samples of the user's voice ([`speech_frame`], 1000) and `b` of another (2000):
    /// the user's print is `[0.6, 0.8]` and the other voice is orthogonal to it.
    Voices,
    Fails,
    NotNumbers,
    Panics,
}

/// The speaker filter's fake embedder; it remembers the longest clip it was given.
struct FakeEmbedder {
    embeds: Mutex<Embeds>,
    longest: AtomicUsize,
}

impl SpeakerEmbedder for FakeEmbedder {
    fn embed(&self, samples: &[i16]) -> Result<Vec<f32>, String> {
        self.longest.fetch_max(samples.len(), Ordering::SeqCst);
        let count = |v: i16| samples.iter().filter(|&&s| s == v).count() as f32;
        let (a, b) = (count(1_000), count(2_000));
        let embeds = *self.embeds.lock().unwrap();
        match embeds {
            Embeds::Voices => Ok(vec![3.0 * a + 4.0 * b, 4.0 * a - 3.0 * b]),
            Embeds::Fails => Err("no stream".into()),
            Embeds::NotNumbers => Ok(vec![f32::NAN, 1.0]),
            Embeds::Panics => panic!("the embedder broke"),
        }
    }
}

/// The filter of the tests: the fake embedder, or a model that fails to load with `failure`, and the prints in a
/// temporary folder.
struct Filter {
    dir: tempfile::TempDir,
    embedder: Arc<FakeEmbedder>,
    failure: Arc<Mutex<Option<&'static str>>>,
}

impl Filter {
    fn new() -> Self {
        Self {
            dir: tempfile::tempdir().unwrap(),
            embedder: Arc::new(FakeEmbedder {
                embeds: Mutex::new(Embeds::Voices),
                longest: AtomicUsize::new(0),
            }),
            failure: Arc::new(Mutex::new(None)),
        }
    }

    fn file(&self) -> std::path::PathBuf {
        self.dir.path().join(VoicePrints::FILE)
    }

    fn services(&self) -> SpeakerServices {
        let embedder = self.embedder.clone();
        let failure = self.failure.clone();
        SpeakerServices {
            load: Arc::new(move || match *failure.lock().unwrap() {
                Some(code) => Err(SpeakerFailure::new(code, "test")),
                None => Ok(embedder.clone() as Arc<dyn SpeakerEmbedder>),
            }),
            prints: Arc::new(VoicePrints::new(self.file(), "test-model", 2)),
        }
    }

    fn rig(&self) -> Rig {
        Rig::with(None, Some(self.services()))
    }

    fn set(&self, embeds: Embeds) {
        *self.embedder.embeds.lock().unwrap() = embeds;
    }
}

fn other_frame() -> Vec<i16> {
    vec![2_000; crate::audio::pcm::FRAME_SAMPLES]
}

/// `seconds` of the user's voice as the engine takes it.
fn voice(seconds: usize) -> String {
    crate::engine::protocol::samples_to_base64(&vec![1_000; 16_000 * seconds])
}

impl Rig {
    fn speaking(&self, frame: Vec<i16>, frames: usize) {
        self.feed([vec![frame; frames], vec![quiet_frame(); 60]].concat());
    }

    /// The result of the next utterance, answered `text`.
    fn answered(&self, session: usize, text: &str) -> Value {
        self.next("utterance");
        self.recognizer.sessions()[session].answer(text);
        self.next("result")
    }

    fn filter(&self, on: bool) {
        self.command(serde_json::json!({
            "cmd": "pipeline", "listening": true, "permission": false, "userSilenceSec": 1.5, "locale": "es-ES",
            "speakerFilter": on
        }));
    }

    /// Records the user's voice with three phrases of 2 s and saves it.
    fn enrol(&self) -> Value {
        self.command(serde_json::json!({"cmd": "speakerEnrolStart"}));
        assert_eq!(false, self.next("speakerProfile")["enrolled"]);
        for id in 1..=3 {
            self.command(serde_json::json!({"cmd": "speakerEnrol", "id": id, "samples": voice(2)}));
            let enrolled = self.next("speakerEnrolled");
            assert_eq!(
                (id, Value::Null),
                (
                    enrolled["phrases"].as_i64().unwrap(),
                    enrolled["error"].clone()
                )
            );
        }
        self.command(serde_json::json!({"cmd": "speakerSave"}));
        self.next("speakerProfile")
    }

    fn status(&self) -> Value {
        self.command(serde_json::json!({"cmd": "speakerStatus"}));
        self.next("speakerProfile")
    }
}

fn verdict(result: &Value) -> (String, Value) {
    (
        result["speaker"]["verdict"]
            .as_str()
            .unwrap_or("none")
            .to_string(),
        result["speaker"]["error"].clone(),
    )
}

fn failed(code: &str) -> (String, Value) {
    ("failed".to_string(), Value::from(code))
}

/// With the filter on, each result says whose voice it is: the user's, another's (1.5 s of speech or more, below
/// the threshold) or too short to judge; off, nothing. Every result comes.
#[test]
fn with_the_filter_on_each_result_says_whose_voice_it_is() {
    let filter = Filter::new();
    let rig = filter.rig();
    rig.load_and_capture();
    assert_eq!(
        serde_json::json!({"event": "speakerProfile", "enrolled": true, "error": null}),
        rig.enrol()
    );
    // 60 frames of 32 ms: 1.9 s of speech; 20 frames: 0.6 s.
    rig.speaking(other_frame(), 60);
    assert_eq!(Value::Null, rig.answered(0, "la tele")["speaker"]);

    rig.filter(true);
    rig.speaking(speech_frame(), 60);
    let mine = rig.answered(1, "haz commit");
    assert_eq!(
        (
            "haz commit",
            serde_json::json!({"verdict": "user", "score": 1.0, "error": null})
        ),
        (mine["text"].as_str().unwrap(), mine["speaker"].clone())
    );
    rig.speaking(other_frame(), 60);
    let theirs = rig.answered(2, "y ahora las noticias");
    assert_eq!(
        (
            "y ahora las noticias",
            serde_json::json!({"verdict": "other", "score": 0.0, "error": null})
        ),
        (theirs["text"].as_str().unwrap(), theirs["speaker"].clone())
    );
    rig.speaking(other_frame(), 20);
    assert_eq!(
        serde_json::json!({"verdict": "unsure", "score": null, "error": null}),
        rig.answered(3, "no")["speaker"]
    );

    rig.filter(false);
    rig.speaking(other_frame(), 60);
    assert_eq!(Value::Null, rig.answered(4, "otra")["speaker"]);
}

/// The voice print is the user's biometric data: it is kept only in its file (0600), never sent to the interface
/// and never written to the voice log; «Borrar mi voz» deletes the file for good, and from then on the filter fails
/// closed until the user records their voice again.
#[test]
fn the_voice_print_stays_in_its_file_and_forgetting_it_deletes_it_for_good() {
    let filter = Filter::new();
    let rig = filter.rig();
    rig.load_and_capture();
    assert_eq!(false, rig.status()["enrolled"]);
    rig.enrol();
    let stored: Value = serde_json::from_slice(&std::fs::read(filter.file()).unwrap()).unwrap();
    assert_eq!(
        serde_json::json!({"model": "test-model", "print": [0.6, 0.8]}),
        round(&stored)
    );
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let mode = std::fs::metadata(filter.file())
            .unwrap()
            .permissions()
            .mode();
        assert_eq!(0o600, mode & 0o777, "{mode:o}");
    }
    let names: Vec<String> = std::fs::read_dir(filter.dir.path())
        .unwrap()
        .map(|e| e.unwrap().file_name().to_string_lossy().into_owned())
        .collect();
    assert_eq!(vec![VoicePrints::FILE.to_string()], names);
    rig.filter(true);
    rig.speaking(speech_frame(), 60);
    assert_eq!("user", rig.answered(0, "hola")["speaker"]["verdict"]);
    // Nothing that left the engine or reached the log carries it: no list of numbers, no print or embedding.
    let mut sent: Vec<Value> = rig
        .drain()
        .into_iter()
        .filter(|e| e["event"] != "level")
        .collect();
    sent.push(rig.status());
    let logged = rig.log.lines();
    for text in sent
        .iter()
        .map(Value::to_string)
        .chain(logged.iter().cloned())
    {
        assert!(!text.contains("0.6") && !text.contains("0.8"), "{text}");
        assert!(
            !text.contains("\"print\"") && !text.contains("\"embedding\""),
            "{text}"
        );
    }
    assert!(logged
        .iter()
        .any(|l| l.starts_with("speaker_verdict ") && l.contains("\"score\":1.0")));

    rig.command(serde_json::json!({"cmd": "speakerForget"}));
    assert_eq!(
        serde_json::json!({"event": "speakerProfile", "enrolled": false, "error": null}),
        rig.next("speakerProfile")
    );
    assert!(!filter.file().exists());
    assert_eq!(0, std::fs::read_dir(filter.dir.path()).unwrap().count());
    rig.speaking(speech_frame(), 60);
    assert_eq!(failed("no_print"), verdict(&rig.answered(1, "hola")));
    // Even a short answer: the filter is on and cannot judge.
    rig.speaking(speech_frame(), 20);
    assert_eq!(failed("no_print"), verdict(&rig.answered(2, "sí")));
    // Another start of the engine finds nothing either.
    drop(rig);
    assert_eq!(false, filter.rig().status()["enrolled"]);
}

fn round(value: &Value) -> Value {
    match value {
        Value::Number(n) => serde_json::json!((n.as_f64().unwrap() * 1000.0).round() / 1000.0),
        Value::Array(a) => Value::Array(a.iter().map(round).collect()),
        Value::Object(o) => Value::Object(o.iter().map(|(k, v)| (k.clone(), round(v))).collect()),
        other => other.clone(),
    }
}

/// A voice print file that is not one (garbage, another size, values that are not numbers, another model's) is
/// never used: the status says it, and with the filter on every turn fails closed with its code; the results come.
#[test]
fn a_corrupt_voice_print_fails_closed_and_visibly() {
    for content in [
        b"\x00\xffnot json".to_vec(),
        br#"{"model": "test-model", "print": [0.6, 0.8, 0.1]}"#.to_vec(),
        br#"{"model": "test-model", "print": [0.6, "x"]}"#.to_vec(),
        br#"{"model": "test-model", "print": [0.0, 0.0]}"#.to_vec(),
        br#"{"model": "test-model", "print": [1e39, 1.0]}"#.to_vec(),
        br#"{"model": "another-model", "print": [0.6, 0.8]}"#.to_vec(),
        br#"{"model": "test-model"}"#.to_vec(),
        Vec::new(),
    ] {
        let filter = Filter::new();
        std::fs::write(filter.file(), &content).unwrap();
        let rig = filter.rig();
        let label = String::from_utf8_lossy(&content).into_owned();
        assert_eq!(
            serde_json::json!({"event": "speakerProfile", "enrolled": false, "error": "print_corrupt"}),
            rig.status(),
            "{label}"
        );
        rig.load_and_capture();
        rig.filter(true);
        rig.speaking(speech_frame(), 60);
        let result = rig.answered(0, "hola");
        assert_eq!(
            ("hola", failed("print_corrupt")),
            (result["text"].as_str().unwrap(), verdict(&result)),
            "{label}"
        );
    }
}

/// A model that is missing, or whose file is not the pinned one (the loader hashes it and deletes it), never judges:
/// every turn fails closed with its code, and recording the voice says why it cannot.
#[test]
fn a_missing_or_corrupt_model_fails_closed_and_visibly() {
    for code in [
        SpeakerFailure::NO_MODEL,
        SpeakerFailure::MODEL_CORRUPT,
        SpeakerFailure::MODEL_FAILED,
    ] {
        let filter = Filter::new();
        let rig = filter.rig();
        rig.enrol();
        *filter.failure.lock().unwrap() = Some(code);
        // A new engine: the model is loaded again.
        let rig = filter.rig();
        rig.load_and_capture();
        rig.filter(true);
        rig.speaking(speech_frame(), 60);
        assert_eq!(failed(code), verdict(&rig.answered(0, "hola")), "{code}");
        rig.speaking(speech_frame(), 20);
        assert_eq!(failed(code), verdict(&rig.answered(1, "sí")), "{code}");
        rig.command(serde_json::json!({"cmd": "speakerEnrol", "id": 9, "samples": voice(2)}));
        assert_eq!(
            Value::from(code),
            rig.next("speakerEnrolled")["error"],
            "{code}"
        );
    }
    // No filter in this build: on, it fails closed too.
    let rig = Rig::new();
    rig.load_and_capture();
    rig.filter(true);
    rig.speaking(speech_frame(), 60);
    assert_eq!(failed("no_print"), verdict(&rig.answered(0, "hola")));
}

/// An embedder that errs, answers values that are not numbers or panics fails the turn closed; the engine goes on.
#[test]
fn an_embedding_that_fails_fails_closed_and_the_engine_goes_on() {
    let filter = Filter::new();
    let rig = filter.rig();
    rig.enrol();
    rig.load_and_capture();
    rig.filter(true);
    for (i, embeds) in [Embeds::Fails, Embeds::NotNumbers, Embeds::Panics]
        .into_iter()
        .enumerate()
    {
        filter.set(embeds);
        rig.speaking(speech_frame(), 60);
        assert_eq!(
            failed("embedding_failed"),
            verdict(&rig.answered(i, "hola"))
        );
    }
    filter.set(Embeds::Voices);
    rig.speaking(speech_frame(), 60);
    assert_eq!("user", rig.answered(3, "hola")["speaker"]["verdict"]);
    filter.set(Embeds::Panics);
    rig.command(serde_json::json!({"cmd": "speakerEnrol", "id": 1, "samples": voice(2)}));
    assert_eq!("embedding_failed", rig.next("speakerEnrolled")["error"]);
}

/// A huge clip (ten minutes, sent whole or as a phrase of the recording) is embedded only up to its first 20 s:
/// the verdict comes at once, the engine does not hang. A recording holds at most ten phrases, none shorter than
/// 1.5 s, and saving none is refused.
#[test]
fn a_huge_clip_is_judged_on_its_first_seconds_and_the_recording_has_limits() {
    let filter = Filter::new();
    let rig = filter.rig();
    rig.enrol();
    rig.load_and_capture();
    rig.filter(true);
    let huge = voice(600);
    rig.command(
        serde_json::json!({"cmd": "transcribe", "id": -1, "samples": huge, "locale": "es-ES"}),
    );
    // The work thread judges it, then opens its session.
    let start = std::time::Instant::now();
    while rig.recognizer.sessions().is_empty() {
        assert!(start.elapsed() < BOUND, "no session");
        std::thread::sleep(Duration::from_millis(5));
    }
    rig.recognizer.sessions()[0].answer("un discurso");
    let result = rig.next("result");
    assert_eq!(
        (-1, "user"),
        (
            result["id"].as_i64().unwrap(),
            result["speaker"]["verdict"].as_str().unwrap()
        )
    );
    assert_eq!(20 * 16_000, filter.embedder.longest.load(Ordering::SeqCst));

    rig.command(serde_json::json!({"cmd": "speakerEnrolStart"}));
    rig.next("speakerProfile");
    rig.command(serde_json::json!({"cmd": "speakerSave"}));
    assert_eq!("no_phrases", rig.next("speakerProfile")["error"]);
    rig.command(serde_json::json!({"cmd": "speakerEnrol", "id": 1, "samples": crate::engine::protocol::samples_to_base64(&[1_000; 16_000])}));
    assert_eq!(
        serde_json::json!([0, "too_short"]),
        serde_json::json!([rig.next("speakerEnrolled")["phrases"], "too_short"])
    );
    for id in 0..10 {
        rig.command(serde_json::json!({"cmd": "speakerEnrol", "id": id, "samples": huge}));
        assert_eq!(Value::Null, rig.next("speakerEnrolled")["error"]);
    }
    rig.command(serde_json::json!({"cmd": "speakerEnrol", "id": 10, "samples": voice(2)}));
    let eleventh = rig.next("speakerEnrolled");
    assert_eq!(
        (10, "too_many"),
        (
            eleventh["phrases"].as_i64().unwrap(),
            eleventh["error"].as_str().unwrap()
        )
    );
    assert_eq!(20 * 16_000, filter.embedder.longest.load(Ordering::SeqCst));
}

/// The result may come before or after its verdict: either way it comes once, with it.
#[test]
fn a_result_answered_before_its_verdict_waits_for_it() {
    let filter = Filter::new();
    let rig = filter.rig();
    rig.enrol();
    rig.load_and_capture();
    rig.filter(true);
    rig.speaking(other_frame(), 60);
    rig.next("utterance");
    rig.recognizer.sessions()[0].answer("la tele");
    assert_eq!("other", rig.next("result")["speaker"]["verdict"]);
    std::thread::sleep(Duration::from_millis(50));
    assert!(rig.drain().iter().all(|e| e["event"] != "result"));
}
