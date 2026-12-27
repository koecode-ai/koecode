// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Speech

/// The live voice's recognizer: `SpeechTranscriber` with Apple's preset for live audio,
/// `progressiveTranscription` (volatile and fast results), for each utterance analyzer of
/// `SharedAudioCapture` on the Mac, the iPhone and the iPad, and for the voice benchmark
/// (scripts/voice-bench.sh), which builds this file so that it measures this configuration and
/// no copy of it.
///
/// It is `SpeechTranscriber` even though it does not act on the contextual strings.
/// `DictationTranscriber` does, but it raises the control word error rate in English by more than
/// a point, loses most of the punctuation and drops words.
/// The same module backs `SpeechLocaleResolver` and the model installation, so the resolved
/// locale is always one this transcriber supports.
enum LiveSpeechTranscriber {
    /// The one place that chooses how the live voice reports its text. With fast results the
    /// bubble writes each word about a second after it is said instead of up to twelve, at a
    /// small cost in accuracy in Spanish.
    static let preset = SpeechTranscriber.Preset.progressiveTranscription

    static func make(locale: Locale) -> SpeechTranscriber {
        SpeechTranscriber(locale: locale, preset: preset)
    }
}
