//! `TextToSpeechEngineTest`.

use crate::audio::{PcmClip, PlaybackEnd};
use crate::locale::Locale;
use crate::speech::{SpeechSettings, TtsVoice};

fn voice(name: &str, locale: &str, quality: i32, network: bool) -> TtsVoice {
    TtsVoice {
        id: name.into(),
        name: name.into(),
        locale: Locale::for_language_tag(locale),
        quality,
        requires_network: network,
        model: None,
    }
}

fn names(voices: Vec<TtsVoice>) -> Vec<String> {
    voices.into_iter().map(|v| v.name).collect()
}

#[test]
fn voices_are_ordered_offline_first_then_by_quality_then_by_name() {
    let voices = [
        voice("es-cloud-best", "es-ES", 500, true),
        voice("es-b", "es-ES", 300, false),
        voice("es-a", "es-ES", 300, false),
        voice("es-best", "es-ES", 400, false),
        voice("es-cloud", "es-ES", 300, true),
    ];
    assert_eq!(
        vec!["es-best", "es-a", "es-b", "es-cloud-best", "es-cloud"],
        names(TtsVoice::ordered(&voices, None))
    );
}

// local sherpa model (Kokoro, Piper): there is no network delivery to prefer or to fall back from.

// system voices, whose ids are opaque and come in a local and a network delivery; the desktop's models have names.

#[test]
fn voices_can_be_filtered_by_language_with_or_without_region() {
    let voices = [
        voice("es-es", "es-ES", 300, false),
        voice("es-mx", "es-MX", 400, false),
        voice("en-us", "en-US", 500, false),
    ];
    assert_eq!(
        vec!["es-mx", "es-es"],
        names(TtsVoice::ordered(
            &voices,
            Some(&Locale::for_language_tag("es"))
        ))
    );
    assert_eq!(
        vec!["es-es"],
        names(TtsVoice::ordered(
            &voices,
            Some(&Locale::for_language_tag("es-ES"))
        ))
    );
}

#[test]
fn speed_stays_within_the_iphone_range() {
    let es = || Locale::for_language_tag("es-ES");
    assert_eq!(1.0, SpeechSettings::new(es()).speed());
    assert_eq!(0.5, SpeechSettings::with(es(), None, 0.1).speed());
    assert_eq!(2.0, SpeechSettings::with(es(), None, 3.0).speed());
    assert_eq!(1.25, SpeechSettings::with(es(), None, 1.25).speed());
    assert_eq!(1.0, SpeechSettings::with(es(), None, f32::NAN).speed());
    assert_eq!(2.0, SpeechSettings::new(es()).with_speed(9.0).speed());
    assert_eq!(
        SpeechSettings::with(es(), Some("v".into()), 3.0),
        SpeechSettings::with(es(), Some("v".into()), 2.0)
    );
    assert_ne!(
        SpeechSettings::new(es()).with_voice(Some("v".into())),
        SpeechSettings::new(es()).with_voice(Some("w".into()))
    );
}

#[test]
fn clips_compare_by_content_and_know_their_duration() {
    assert_eq!(
        PcmClip::new(vec![1, 2], 16_000),
        PcmClip::new(vec![1, 2], 16_000)
    );
    assert_ne!(
        PcmClip::new(vec![1, 2], 16_000),
        PcmClip::new(vec![1, 2], 24_000)
    );
    assert_eq!(500, PcmClip::new(vec![0; 12_000], 24_000).duration_ms());
    let end = PlaybackEnd {
        completed: true,
        ended_at_ms: 1_000,
        output_latency_ms: 80,
    };
    assert_eq!(1_080, end.audible_end_ms());
}

/// Not in Android's class: every voice of the catalog keeps its model in the ordered list.
#[test]
fn the_ordered_voices_keep_their_model() {
    let mut a = voice("kokoro", "es-ES", 400, false);
    a.model = Some("kokoro-multi-lang-v1_0".into());
    let b = voice("piper", "es-ES", 200, false);
    let ordered = TtsVoice::ordered([&b, &a], None);
    assert_eq!(Some("kokoro-multi-lang-v1_0"), ordered[0].model.as_deref());
    assert_eq!(None, ordered[1].model);
}
