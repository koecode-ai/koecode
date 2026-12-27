//! `VadConfigTest`: the presets are the iPhone's `VoiceDetectionConfig`, value by value, the user's silence is
//! clamped like its slider, and a dictation waits longer.

use crate::audio::{VadConfig, VadPreset};

fn assert_preset(preset: VadPreset, silence: f64, min_speech: f64, pre: f64, post: f64) {
    let c = preset.config();
    assert_eq!(
        silence, c.post_speech_silence_sec,
        "{preset:?} postSpeechSilenceDuration"
    );
    assert_eq!(min_speech, c.min_speech_sec, "{preset:?} minSpeechDuration");
    assert_eq!(pre, c.pre_speech_padding_sec, "{preset:?} preSpeechPadding");
    assert_eq!(
        post, c.post_speech_padding_sec,
        "{preset:?} postSpeechPadding"
    );
    // Three minutes, not the 30 s this case had before long dictation (Android changed it with the same rule).
    assert_eq!(180.0, c.max_utterance_sec, "{preset:?} maxUtteranceSec");
}

#[test]
fn presets_are_the_iphone_ones() {
    assert_preset(VadPreset::Default, 1.5, 0.3, 0.4, 0.3);
    assert_preset(VadPreset::Fast, 0.8, 0.2, 0.3, 0.2);
    assert_preset(VadPreset::Dictation, 1.8, 0.5, 0.6, 0.5);
    assert_preset(VadPreset::Relaxed, 2.5, 0.4, 0.4, 0.5);
    assert_preset(VadPreset::Permission, 0.5, 0.1, 0.1, 0.1);
    assert_eq!(VadPreset::Default.config(), VadConfig::default());
}

#[test]
fn a_dictation_ends_after_three_seconds_or_the_users_longer_silence() {
    assert_eq!(10.0, VadConfig::default().long_speech_sec);
    assert_eq!(3.0, VadConfig::default().dictation_silence_sec());
    assert_eq!(3.0, VadConfig::normal(0.5).dictation_silence_sec());
    assert_eq!(3.0, VadConfig::normal(3.0).dictation_silence_sec());
    assert_eq!(
        3.5,
        VadConfig {
            post_speech_silence_sec: 3.5,
            ..VadConfig::default()
        }
        .dictation_silence_sec()
    );
}

#[test]
fn user_silence_is_clamped_to_the_slider_range() {
    assert_eq!(
        VadConfig::default(),
        VadConfig::normal(VadConfig::USER_SILENCE_DEFAULT_SEC)
    );
    assert_eq!(2.2, VadConfig::normal(2.2).post_speech_silence_sec);
    assert_eq!(0.5, VadConfig::normal(0.1).post_speech_silence_sec);
    assert_eq!(3.0, VadConfig::normal(9.0).post_speech_silence_sec);
    // Only the grace period changes.
    assert_eq!(
        VadConfig {
            post_speech_silence_sec: 2.0,
            ..VadPreset::Default.config()
        },
        VadConfig::normal(2.0)
    );
    assert_eq!(
        1.0,
        VadPreset::Fast
            .config()
            .with_user_silence(1.0)
            .post_speech_silence_sec
    );
    // Not in Android's: a NaN is the default silence.
    assert_eq!(1.5, VadConfig::normal(f64::NAN).post_speech_silence_sec);
}
