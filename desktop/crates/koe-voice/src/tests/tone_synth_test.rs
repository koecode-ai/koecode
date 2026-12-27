//! `ToneSynthTest`: every tone, its volume and the switches.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use crate::audio::{AudioOutput, PcmClip, PlaybackEnd, PlaybackListener};
use crate::tone::{Tone, ToneSettings, ToneSynth};

const RATE: u32 = 48_000;

fn synth() -> ToneSynth {
    ToneSynth::new(RATE)
}

fn full() -> ToneSettings {
    ToneSettings::new(true, 1.0, 1.0, 1.0)
}

fn volumes(volume: f32) -> ToneSettings {
    ToneSettings::new(true, volume, volume, volume)
}

fn render(synth: &ToneSynth, tone: Tone, settings: &ToneSettings) -> Vec<i16> {
    synth
        .render(tone, settings, false)
        .unwrap_or_else(|| panic!("{tone:?} is silent"))
        .into_samples()
}

fn peak(samples: &[i16]) -> i32 {
    samples.iter().map(|&s| (s as i32).abs()).max().unwrap_or(0)
}

/// Frequency of a stretch of samples from its zero crossings.
fn frequency(samples: &[i16], from: usize, to: usize) -> f64 {
    let crossings = (from + 1..to)
        .filter(|&i| (samples[i - 1] < 0) != (samples[i] < 0))
        .count();
    crossings as f64 / 2.0 / ((to - from) as f64 / RATE as f64)
}

#[test]
fn the_tones_are_the_iphones() {
    assert_eq!(&[440.0, 880.0], Tone::Ready.frequencies());
    assert_eq!(&[880.0, 440.0], Tone::Sent.frequencies());
    assert_eq!(&[1200.0], Tone::Tool.frequencies());
    assert_eq!(
        &[220.0, 200.0, 220.0, 200.0],
        Tone::Processing.frequencies()
    );
    assert_eq!(&[440.0, 330.0], Tone::Reconnect.frequencies());
    assert_eq!(&[880.0, 1175.0], Tone::SessionDone.frequencies());
    assert_eq!(&[659.0, 494.0, 330.0], Tone::ListeningClosed.frequencies());
    let levels: HashMap<Tone, f32> = Tone::ALL.iter().map(|&t| (t, t.level())).collect();
    let expected: HashMap<Tone, f32> = [
        (Tone::Ready, 0.8),
        (Tone::Sent, 0.8),
        (Tone::Tool, 0.8),
        (Tone::Processing, 0.4),
        (Tone::Reconnect, 0.5),
        (Tone::SessionDone, 0.5),
        (Tone::ListeningClosed, 0.5),
    ]
    .into_iter()
    .collect();
    assert_eq!(expected, levels);
    assert_eq!("tone.sessiondone", Tone::SessionDone.kind());
    assert_eq!("tone.listeningclosed", Tone::ListeningClosed.kind());
}

#[test]
fn lengths_follow_the_notes() {
    let synth = synth();
    let expected_ms = [
        (Tone::Ready, 240),
        (Tone::Sent, 240),
        (Tone::Tool, 50),
        (Tone::Processing, 320),
        (Tone::Reconnect, 200),
        (Tone::SessionDone, 200),
        (Tone::ListeningClosed, 360),
    ];
    for (tone, ms) in expected_ms {
        let clip = synth.render(tone, &full(), false).unwrap();
        assert_eq!(RATE, clip.sample_rate());
        assert_eq!(
            synth.samples_per_note(tone) * tone.frequencies().len(),
            clip.samples().len(),
            "{tone:?}"
        );
        assert_eq!(ms, clip.duration_ms(), "{tone:?}");
    }
    assert_eq!(1_920, ToneSynth::new(16_000).samples_per_note(Tone::Ready));
}

#[test]
fn every_note_has_its_frequency() {
    let synth = synth();
    for tone in Tone::ALL {
        let clip = render(&synth, tone, &full());
        let per_note = synth.samples_per_note(tone);
        for (n, &expected) in tone.frequencies().iter().enumerate() {
            // The middle half of the note: the envelope is near zero at the edges.
            let from = n * per_note + per_note / 4;
            let to = n * per_note + 3 * per_note / 4;
            // Counting crossings resolves to about one per window: 25 Hz on a 40 ms window.
            let tolerance = (expected * 0.03).max(RATE as f64 / (to - from) as f64);
            let got = frequency(&clip, from, to);
            assert!(
                (expected - got).abs() <= tolerance,
                "{tone:?} note {n}: {got} vs {expected}"
            );
        }
    }
}

#[test]
fn envelope_starts_and_ends_silent_and_peaks_at_level_times_volume() {
    let synth = synth();
    for tone in Tone::ALL {
        for volume in [1.0f32, 0.5] {
            let clip = render(&synth, tone, &volumes(volume));
            let per_note = synth.samples_per_note(tone);
            for n in 0..tone.frequencies().len() {
                assert_eq!(0, clip[n * per_note], "{tone:?} note {n} starts silent");
                assert!(
                    (clip[(n + 1) * per_note - 1] as i32).abs() < 400,
                    "{tone:?} note {n} ends silent"
                );
            }
            let peak = peak(&clip) as f32;
            let expected = tone.level() * volume * i16::MAX as f32;
            assert!(
                peak <= expected + 1.0,
                "{tone:?} at {volume}: peak {peak} > {expected}"
            );
            assert!(
                peak > expected * 0.95,
                "{tone:?} at {volume}: peak {peak} < {expected}"
            );
        }
    }
}

#[test]
fn each_tone_follows_its_volume() {
    let synth = synth();
    let settings = ToneSettings::new(true, 0.8, 0.4, 0.2);
    let peak_at = |tone: Tone| peak(&render(&synth, tone, &settings)) as f64;
    let full_peak = |tone: Tone| peak(&render(&synth, tone, &full())) as f64;
    for tone in [Tone::Ready, Tone::Sent, Tone::Reconnect, Tone::SessionDone] {
        assert!(
            (full_peak(tone) * 0.8 - peak_at(tone)).abs() <= 2.0,
            "{tone:?}"
        );
    }
    assert!((full_peak(Tone::Tool) * 0.4 - peak_at(Tone::Tool)).abs() <= 2.0);
    assert!((full_peak(Tone::Processing) * 0.2 - peak_at(Tone::Processing)).abs() <= 2.0);
}

#[test]
fn the_defaults_are_the_iphones() {
    let defaults = ToneSettings::default();
    assert!(defaults.enabled());
    assert_eq!(0.8, defaults.volume_of(Tone::Ready));
    assert_eq!(0.7, defaults.volume_of(Tone::Tool));
    assert_eq!(0.7, defaults.volume_of(Tone::Processing));
    let d = ToneSettings::default();
    assert_eq!(
        1.0,
        ToneSettings::new(true, 4.0, d.tool_volume(), d.processing_volume()).feedback_volume()
    );
    assert_eq!(
        0.0,
        ToneSettings::new(true, d.feedback_volume(), -1.0, d.processing_volume()).tool_volume()
    );
    assert_eq!(
        0.0,
        ToneSettings::new(true, d.feedback_volume(), d.tool_volume(), f32::NAN).processing_volume()
    );
}

#[test]
fn the_switch_silences_everything() {
    let synth = synth();
    let off = ToneSettings::default().with_enabled(false);
    for tone in Tone::ALL {
        assert_eq!(None, synth.render(tone, &off, false), "{tone:?}");
    }
}

#[test]
fn a_zero_volume_silences_its_tones() {
    let synth = synth();
    let no_tools = ToneSettings::default().with(crate::tone::ToneVolume::Tool, 0.0);
    assert_eq!(None, synth.render(Tone::Tool, &no_tools, false));
    assert!(synth.render(Tone::Ready, &no_tools, false).is_some());
}

#[test]
fn a_muted_speaker_only_keeps_ready_and_sent() {
    let synth = synth();
    let audible: Vec<Tone> = Tone::ALL
        .into_iter()
        .filter(|&t| synth.render(t, &full(), true).is_some())
        .collect();
    assert_eq!(vec![Tone::Ready, Tone::Sent], audible);
}

#[test]
fn rendering_is_repeatable() {
    let synth = synth();
    assert_eq!(
        synth.render(Tone::Ready, &full(), false),
        synth.render(Tone::Ready, &full(), false)
    );
}

#[derive(Default)]
struct OneOutput {
    plays: Mutex<Vec<(String, Box<dyn PlaybackListener>)>>,
}

impl AudioOutput for OneOutput {
    fn pause(&self) {}

    fn resume(&self) {}

    fn play(&self, _clip: PcmClip, kind: &str, listener: Box<dyn PlaybackListener>) {
        self.plays
            .lock()
            .unwrap()
            .push((kind.to_string(), listener));
    }

    fn stop(&self) {}
}

/// Not in Android's class: `play` tells the real end once, or `None` at once when the tone must not sound (the ready
/// tone's end).
#[test]
fn play_tells_the_real_end_or_none_at_once() {
    let synth = synth();
    let output = OneOutput::default();
    let ends: Arc<Mutex<Vec<Option<PlaybackEnd>>>> = Arc::default();
    let heard = ends.clone();
    assert!(
        synth.play(&output, Tone::Ready, &full(), false, move |end| heard
            .lock()
            .unwrap()
            .push(end))
    );
    let end = PlaybackEnd {
        completed: true,
        ended_at_ms: 10,
        output_latency_ms: 5,
    };
    {
        let plays = output.plays.lock().unwrap();
        assert_eq!("tone.ready", plays[0].0);
        plays[0].1.on_ended(end);
        plays[0].1.on_ended(end);
    }
    assert_eq!(vec![Some(end)], *ends.lock().unwrap());

    let heard = ends.clone();
    let off = ToneSettings::default().with_enabled(false);
    assert!(
        !synth.play(&output, Tone::Ready, &off, false, move |end| heard
            .lock()
            .unwrap()
            .push(end))
    );
    assert_eq!(vec![Some(end), None], *ends.lock().unwrap());
    assert_eq!(1, output.plays.lock().unwrap().len());
}
