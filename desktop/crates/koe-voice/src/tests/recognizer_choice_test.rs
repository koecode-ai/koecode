//! `RecognizerChoiceTest`, with Parakeet as the only recognizer: the cases of the fallback between Android's
//! two recognizers do not apply, and say why.

use std::collections::BTreeMap;
use std::sync::Arc;

use crate::locale::Locale;
use crate::recognition::RecognizerAvailability::{NeedsModel, Ready, Unsupported};
use crate::recognition::RecognizerChoice::Parakeet;
use crate::recognition::{
    effective_recognizer, select_and_prepare, select_recognizer, transcribe, RecognitionCallback,
    RecognitionRequest, RecognitionResult, RecognizerAvailability, RecognizerChoice,
    RecognizerResolution, SpeechToText,
};
use crate::testing::FakeRecognizer;

fn es() -> Locale {
    Locale::for_language_tag("es-ES")
}

fn availability(
    items: &[(RecognizerChoice, RecognizerAvailability)],
) -> BTreeMap<RecognizerChoice, RecognizerAvailability> {
    items.iter().cloned().collect()
}

fn no_recognizer(items: &[(RecognizerChoice, RecognizerAvailability)]) -> RecognizerResolution {
    RecognizerResolution::NoRecognizer {
        availability: availability(items),
    }
}

fn recognizers(items: &[&Arc<FakeRecognizer>]) -> Vec<Arc<dyn SpeechToText>> {
    items
        .iter()
        .map(|r| (*r).clone() as Arc<dyn SpeechToText>)
        .collect()
}

// default, checked by parakeet_is_the_only_recognizer_and_the_default.
#[test]
fn parakeet_is_the_only_recognizer_and_the_default() {
    assert_eq!(Parakeet, RecognizerChoice::DEFAULT);
    assert_eq!([Parakeet], RecognizerChoice::ALL);
    assert_eq!("parakeet", Parakeet.id());
}

#[test]
fn the_choice_wins_when_ready() {
    assert_eq!(
        RecognizerResolution::Use {
            recognizer: Parakeet,
            is_fallback: false
        },
        effective_recognizer(Parakeet, &availability(&[(Parakeet, Ready)]))
    );
}

#[test]
fn no_model_means_no_recognizer() {
    // Android's AC3 with Parakeet alone: no model, no recognizer, whatever the choice.
    for choice in RecognizerChoice::ALL {
        let availability = availability(&[(Parakeet, NeedsModel)]);
        assert_eq!(
            RecognizerResolution::NoRecognizer {
                availability: availability.clone()
            },
            effective_recognizer(choice, &availability)
        );
    }
}

#[test]
fn a_missing_recognizer_is_unsupported() {
    let resolution = effective_recognizer(Parakeet, &BTreeMap::new());
    let RecognizerResolution::NoRecognizer { availability } = resolution else {
        panic!("{resolution:?}");
    };
    assert!(matches!(availability[&Parakeet], Unsupported(_)));
}

#[test]
fn select_recognizer_says_there_is_none_without_failing() {
    let parakeet = Arc::new(FakeRecognizer::answering(Parakeet, NeedsModel));
    let selection = select_recognizer(Parakeet, &es(), &recognizers(&[&parakeet]));
    assert!(selection.recognizer.is_none());
    assert_eq!(
        no_recognizer(&[(Parakeet, NeedsModel)]),
        selection.resolution
    );
    assert_eq!(vec![es()], parakeet.asked());
}

#[test]
fn a_recognizer_whose_question_fails_is_unsupported() {
    let failing = Arc::new(FakeRecognizer::new(
        Parakeet,
        Box::new(|| Err("service died".into())),
    ));
    let none = select_recognizer(Parakeet, &es(), &recognizers(&[&failing]));
    assert!(none.recognizer.is_none());
    let RecognizerResolution::NoRecognizer { availability } = none.resolution else {
        panic!("{:?}", none.resolution);
    };
    assert_eq!(
        Unsupported("availability failed: service died".into()),
        availability[&Parakeet]
    );
    // Not in Android's: one that panics too.
    let panicking = Arc::new(FakeRecognizer::new(Parakeet, Box::new(|| panic!("boom"))));
    let none = select_recognizer(Parakeet, &es(), &recognizers(&[&panicking]));
    assert!(none.recognizer.is_none());
    // And none at all.
    let none = select_recognizer(Parakeet, &es(), &[]);
    let RecognizerResolution::NoRecognizer { availability } = none.resolution else {
        panic!("{:?}", none.resolution);
    };
    assert!(matches!(availability[&Parakeet], Unsupported(_)));
}

// Android's API 33 (UnavailableSpeechToText) has no desktop counterpart; «no model, no recognizer» is
// no_model_means_no_recognizer and select_recognizer_says_there_is_none_without_failing.

#[test]
fn an_empty_result_is_a_transcription_failure() {
    let failed = RecognitionResult::Failed {
        error: RecognitionResult::EMPTY.into(),
        facts: Default::default(),
    };
    assert_eq!(failed, RecognitionResult::of(Some(""), Default::default()));
    assert_eq!(
        failed,
        RecognitionResult::of(Some("  \n"), Default::default())
    );
    assert_eq!(failed, RecognitionResult::of(None, Default::default()));
    assert_eq!(
        RecognitionResult::Transcribed {
            text: "sí".into(),
            facts: Default::default()
        },
        RecognitionResult::of(Some(" sí "), Default::default())
    );
}

struct Ignore;

impl RecognitionCallback for Ignore {
    fn on_result(&self, _result: RecognitionResult) {}
}

#[test]
fn transcribe_writes_everything_and_finishes() {
    let stt = FakeRecognizer::answering(Parakeet, Ready);
    let request = RecognitionRequest {
        locale: es(),
        contextual_phrases: vec!["sí".into(), "no".into()],
        boosted_phrases: vec![],
    };
    transcribe(&stt, request.clone(), &[1, 2, 3], Arc::new(Ignore)).unwrap();
    let sessions = stt.sessions();
    assert_eq!(1, sessions.len());
    let session = &sessions[0];
    assert_eq!(request, session.request);
    assert_eq!(vec![1, 2, 3], session.written());
    assert!(session.finished());
}

/// Not in Android's class: the selection is told before the model loads, and a recognizer that is ready gets
/// prepared for the language (what the adapter frees when voice stops mid-load).
#[test]
fn select_and_prepare_tells_the_selection_before_loading() {
    let parakeet = Arc::new(FakeRecognizer::answering(Parakeet, Ready));
    let list = recognizers(&[&parakeet]);
    let mut told = None;
    let selection = select_and_prepare(Parakeet, &es(), &list, |s| {
        told = Some(s.resolution.clone());
    })
    .unwrap();
    assert_eq!(
        Some(RecognizerResolution::Use {
            recognizer: Parakeet,
            is_fallback: false
        }),
        told
    );
    assert!(Arc::ptr_eq(
        &list[0],
        selection.recognizer.as_ref().unwrap()
    ));
    assert_eq!(vec![es()], parakeet.prepared());

    let missing = Arc::new(FakeRecognizer::answering(Parakeet, NeedsModel));
    let selection = select_and_prepare(Parakeet, &es(), &recognizers(&[&missing]), |_| {}).unwrap();
    assert!(selection.recognizer.is_none());
    assert!(missing.prepared().is_empty());
}
