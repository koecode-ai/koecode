//! The voice log: one JSON object per line with `ev` and `mono`, the names of Android's events, and the engine's events.
//! Desktop's own tests: Android's logger writes to logcat and has none.

use std::io::Write;
use std::sync::{Arc, Mutex};

use serde_json::Value;

use crate::audio::GateTransition;
use crate::engine::{log_event, Event};
use crate::log::{line, voice_log_path, JsonLinesLog, TeeLog, VoiceLog, ROTATE_BYTES};
use crate::recognition::RecognitionResult;
use crate::testing::FakeClock;

/// A writer the test reads back.
#[derive(Clone, Default)]
struct Buffer(Arc<Mutex<Vec<u8>>>);

impl Write for Buffer {
    fn write(&mut self, bytes: &[u8]) -> std::io::Result<usize> {
        self.0.lock().unwrap().extend_from_slice(bytes);
        Ok(bytes.len())
    }

    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

impl Buffer {
    fn lines(&self) -> Vec<Value> {
        String::from_utf8(self.0.lock().unwrap().clone())
            .unwrap()
            .lines()
            .map(|l| serde_json::from_str(l).unwrap())
            .collect()
    }
}

#[test]
fn a_line_is_one_json_object_with_ev_mono_and_the_facts() {
    let text = line(
        "tts_started",
        1_234,
        crate::facts![("message", 7), ("ev", "spoofed"), ("mono", 1)],
    );
    assert!(!text.contains('\n'));
    let value: Value = serde_json::from_str(&text).unwrap();
    assert_eq!(
        value,
        serde_json::json!({"ev": "tts_started", "mono": 1_234, "message": 7})
    );
}

#[test]
fn the_log_writes_a_whole_line_per_event_with_the_clock_in_mono() {
    let clock = Arc::new(FakeClock::new(500));
    let out = Buffer::default();
    let log = JsonLinesLog::to_writer(out.clone(), clock.clone());
    log.log("speech_started", crate::facts![("id", 1)]);
    clock.advance(250);
    log.log("utterance", crate::facts![("id", 1), ("ms", 900)]);
    assert_eq!(
        out.lines(),
        vec![
            serde_json::json!({"ev": "speech_started", "mono": 500, "id": 1}),
            serde_json::json!({"ev": "utterance", "mono": 750, "id": 1, "ms": 900}),
        ]
    );
}

#[test]
fn the_file_is_in_the_app_data_appended_and_rotated_when_too_big() {
    let data = tempfile::tempdir().unwrap();
    let path = voice_log_path(data.path());
    assert_eq!(path, data.path().join("logs").join("voice.jsonl"));
    JsonLinesLog::open(&path)
        .unwrap()
        .log("command", crate::facts![("name", "routes")]);
    JsonLinesLog::open(&path)
        .unwrap()
        .log("stopped", crate::facts![]);
    let text = std::fs::read_to_string(&path).unwrap();
    let events: Vec<String> = text
        .lines()
        .map(|l| {
            serde_json::from_str::<Value>(l).unwrap()["ev"]
                .as_str()
                .unwrap()
                .to_string()
        })
        .collect();
    assert_eq!(events, ["command", "stopped"]);

    // Bigger than the limit: it moves to voice.1.jsonl and a new file starts.
    std::fs::write(&path, vec![b'x'; ROTATE_BYTES as usize + 1]).unwrap();
    JsonLinesLog::open(&path)
        .unwrap()
        .log("command", crate::facts![]);
    assert_eq!(std::fs::read_to_string(&path).unwrap().lines().count(), 1);
    assert_eq!(
        std::fs::metadata(path.with_extension("1.jsonl"))
            .unwrap()
            .len(),
        ROTATE_BYTES + 1
    );
}

#[test]
fn a_tee_gives_each_event_to_every_log() {
    let (a, b) = (Buffer::default(), Buffer::default());
    let clock = Arc::new(FakeClock::new(0));
    let tee = TeeLog(vec![
        Arc::new(JsonLinesLog::to_writer(a.clone(), clock.clone())),
        Arc::new(JsonLinesLog::to_writer(b.clone(), clock)),
    ]);
    tee.log("tone_end", crate::facts![("token", 3)]);
    assert_eq!(a.lines(), b.lines());
    assert_eq!(a.lines().len(), 1);
}

#[test]
fn the_engine_events_are_logged_with_the_names_of_section_9() {
    let out = Buffer::default();
    let log = JsonLinesLog::to_writer(out.clone(), Arc::new(FakeClock::new(0)));
    let events = [
        Event::SpeechStarted { run: 1, id: 4 },
        Event::Utterance {
            run: 1,
            id: 4,
            streamed: true,
            samples: vec![0; 16_000],
        },
        Event::Discarded {
            run: 1,
            id: 5,
            reason: "too_short".into(),
        },
        Event::Partial {
            id: 4,
            text: "haz".into(),
        },
        Event::Result {
            id: 4,
            result: RecognitionResult::Transcribed {
                text: "haz commit".into(),
                facts: Default::default(),
            },
            speaker: None,
        },
        Event::Gate(GateTransition::Paused {
            reasons: vec!["tts".into()],
        }),
        Event::TtsStarted { message: 2 },
        Event::ToneEnded { token: 9 },
        Event::Level {
            level: 0.5,
            audible: true,
        },
    ];
    for event in &events {
        log_event(&log, event);
    }
    let lines = out.lines();
    let names: Vec<&str> = lines.iter().map(|l| l["ev"].as_str().unwrap()).collect();
    // The levels, ten a second, are not logged.
    assert_eq!(
        names,
        [
            "speech_started",
            "utterance",
            "utterance_discarded",
            "partial",
            "transcript",
            "gate",
            "tts_started",
            "tone_end"
        ]
    );
    // An utterance logs its length, never its samples.
    assert_eq!(lines[1]["samples"], 16_000);
    assert_eq!(lines[1]["ms"], 1_000);
    assert_eq!(lines[4]["text"], "haz commit");
    assert!(lines.iter().all(|l| l.get("event").is_none()));
}
