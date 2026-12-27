//! `core:voice` `recognition/RecognizerChoice`: which recognizer voice mode uses, and the fallback rule, kept for when
//! there are more recognizers. On the desktop, Parakeet is the only one.

use std::collections::BTreeMap;
use std::sync::Arc;

use super::stt::{availability_or_unsupported, RecognizerUnavailable, SpeechToText};
use crate::locale::Locale;

/// The recognizers the user can choose from. Android also has the system's on-device recognizer; Linux and macOS
/// have none here, so Parakeet is the only entry.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub enum RecognizerChoice {
    /// Parakeet TDT 0.6B v3 int8 on sherpa-onnx, downloaded on demand.
    Parakeet,
}

impl RecognizerChoice {
    /// Every recognizer, in order (Kotlin's `entries`).
    pub const ALL: [RecognizerChoice; 1] = [RecognizerChoice::Parakeet];

    /// The default: the only recognizer of the desktop (Android's is the system's).
    pub const DEFAULT: RecognizerChoice = RecognizerChoice::Parakeet;

    /// Its stable id, for the settings and the logs.
    pub fn id(self) -> &'static str {
        match self {
            RecognizerChoice::Parakeet => "parakeet",
        }
    }
}

/// Whether a recognizer can transcribe a language here and now.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub enum RecognizerAvailability {
    /// It can.
    Ready,
    /// A system recognizer exists but the language is not installed (Android's; no desktop recognizer reports it).
    NeedsLanguagePack,
    /// Parakeet's model is not on the machine: its store downloads it.
    NeedsModel,
    /// It cannot run here at all.
    Unsupported(String),
}

/// Which recognizer voice mode uses, and why.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum RecognizerResolution {
    /// Use `recognizer`; `is_fallback` when it is not the one the user chose.
    Use {
        recognizer: RecognizerChoice,
        is_fallback: bool,
    },
    /// No recognizer can run: what each one lacks, for the interface to say what to install.
    NoRecognizer {
        availability: BTreeMap<RecognizerChoice, RecognizerAvailability>,
    },
}

/// The fallback rule, in one place: the user's `choice` when it is ready, otherwise the first other recognizer that
/// is ready, otherwise none. A recognizer missing from `availability` is unsupported.
pub fn effective_recognizer(
    choice: RecognizerChoice,
    availability: &BTreeMap<RecognizerChoice, RecognizerAvailability>,
) -> RecognizerResolution {
    let order =
        std::iter::once(choice).chain(RecognizerChoice::ALL.into_iter().filter(|&c| c != choice));
    let ready = order
        .into_iter()
        .find(|c| availability.get(c) == Some(&RecognizerAvailability::Ready));
    match ready {
        Some(recognizer) => RecognizerResolution::Use {
            recognizer,
            is_fallback: recognizer != choice,
        },
        None => RecognizerResolution::NoRecognizer {
            availability: RecognizerChoice::ALL
                .iter()
                .map(|&c| {
                    let a = availability
                        .get(&c)
                        .cloned()
                        .unwrap_or_else(|| RecognizerAvailability::Unsupported("absent".into()));
                    (c, a)
                })
                .collect(),
        },
    }
}

/// What [`select_recognizer`] found: the recognizer to use (`None` when none can run) and why.
#[derive(Clone)]
pub struct RecognizerSelection {
    pub recognizer: Option<Arc<dyn SpeechToText>>,
    pub resolution: RecognizerResolution,
}

/// What each of `recognizers` lacks for `locale`, if anything (never fails: a question that fails is unsupported).
pub fn availability(
    recognizers: &[Arc<dyn SpeechToText>],
    locale: &Locale,
) -> BTreeMap<RecognizerChoice, RecognizerAvailability> {
    recognizers
        .iter()
        .map(|stt| {
            (
                stt.kind(),
                availability_or_unsupported(stt.as_ref(), locale),
            )
        })
        .collect()
}

/// The recognizer of `kind` among `recognizers`.
pub fn of_kind(
    recognizers: &[Arc<dyn SpeechToText>],
    kind: RecognizerChoice,
) -> Option<Arc<dyn SpeechToText>> {
    recognizers.iter().find(|stt| stt.kind() == kind).cloned()
}

/// Asks each of `recognizers` for its availability in `locale` and picks one with [`effective_recognizer`]. Its
/// recognizer is `None` when none can run: voice mode then says there is no recognizer instead of failing or waiting
/// forever.
pub fn select_recognizer(
    choice: RecognizerChoice,
    locale: &Locale,
    recognizers: &[Arc<dyn SpeechToText>],
) -> RecognizerSelection {
    let resolution = effective_recognizer(choice, &availability(recognizers, locale));
    let recognizer = match &resolution {
        RecognizerResolution::Use { recognizer, .. } => of_kind(recognizers, *recognizer),
        RecognizerResolution::NoRecognizer { .. } => None,
    };
    RecognizerSelection {
        recognizer,
        resolution,
    }
}

/// [`select_recognizer`], then the one picked gets ready for `locale` ([`SpeechToText::prepare`]; nothing when none
/// can run). `on_selected` hears the selection before it loads, so a caller cancelled meanwhile knows what to free.
/// Fails with what the preparation fails with.
pub fn select_and_prepare(
    choice: RecognizerChoice,
    locale: &Locale,
    recognizers: &[Arc<dyn SpeechToText>],
    on_selected: impl FnOnce(&RecognizerSelection),
) -> Result<RecognizerSelection, RecognizerUnavailable> {
    let selection = select_recognizer(choice, locale, recognizers);
    on_selected(&selection);
    if let Some(recognizer) = &selection.recognizer {
        recognizer.prepare(locale)?;
    }
    Ok(selection)
}
