// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The pause that ends an utterance and the presets, paired with Android's
/// `VadConfigTest` and `UtteranceSegmenterTest` (`android/core/voice`).
final class VoiceDetectionConfigTests: XCTestCase {

    private func assertPreset(
        _ config: VoiceDetectionConfig, _ name: String,
        silence: TimeInterval, minSpeech: TimeInterval, pre: TimeInterval, post: TimeInterval,
        file: StaticString = #filePath, line: UInt = #line
    ) {
        XCTAssertEqual(config.postSpeechSilenceDuration, silence, "\(name) postSpeechSilenceDuration", file: file, line: line)
        XCTAssertEqual(config.minSpeechDuration, minSpeech, "\(name) minSpeechDuration", file: file, line: line)
        XCTAssertEqual(config.preSpeechPadding, pre, "\(name) preSpeechPadding", file: file, line: line)
        XCTAssertEqual(config.postSpeechPadding, post, "\(name) postSpeechPadding", file: file, line: line)
        XCTAssertNil(config.postSpeechSilenceDurationRecording, "\(name) postSpeechSilenceDurationRecording", file: file, line: line)
        XCTAssertEqual(config.maxUtteranceDuration, 180.0, "\(name) maxUtteranceDuration", file: file, line: line)
        XCTAssertEqual(config.longSpeechDuration, 10.0, "\(name) longSpeechDuration", file: file, line: line)
        XCTAssertEqual(config.dictationMinimumSilence, 3.0, "\(name) dictationMinimumSilence", file: file, line: line)
    }

    // MARK: - VadConfigTest

    func testPresetsKeepTheirValues() {
        assertPreset(.default, "default", silence: 1.5, minSpeech: 0.3, pre: 0.4, post: 0.3)
        assertPreset(.fast, "fast", silence: 0.8, minSpeech: 0.2, pre: 0.3, post: 0.2)
        assertPreset(.dictation, "dictation", silence: 1.8, minSpeech: 0.5, pre: 0.6, post: 0.5)
        assertPreset(.relaxed, "relaxed", silence: 2.5, minSpeech: 0.4, pre: 0.4, post: 0.5)
        assertPreset(.permission, "permission", silence: 0.5, minSpeech: 0.1, pre: 0.1, post: 0.1)
        XCTAssertEqual(VoiceDetectionConfig.default, VoiceDetectionConfig())
    }

    func testTenSecondsOfSpeechMakeADictation() {
        let config = VoiceDetectionConfig.default
        XCTAssertEqual(config.silenceToEnd(voicedSeconds: 9.9), 1.5)
        XCTAssertEqual(config.silenceToEnd(voicedSeconds: 10.0), 3.0)
        XCTAssertEqual(config.silenceToEnd(voicedSeconds: 0), 1.5)
    }

    func testADictationEndsAfterThreeSecondsOrTheUsersLongerSilence() {
        XCTAssertEqual(VoiceDetectionConfig(postSpeechSilenceDuration: 3.0).silenceToEnd(voicedSeconds: 30), 3.0)
        XCTAssertEqual(VoiceDetectionConfig(postSpeechSilenceDuration: 2.8).silenceToEnd(voicedSeconds: 5), 2.8)
        XCTAssertEqual(VoiceDetectionConfig(postSpeechSilenceDuration: 3.5).silenceToEnd(voicedSeconds: 30), 3.5)
        XCTAssertEqual(VoiceDetectionConfig(postSpeechSilenceDuration: 0.5).silenceToEnd(voicedSeconds: 30), 3.0)
    }

    func testPermissionPresetKeepsItsShortPause() {
        XCTAssertEqual(VoiceDetectionConfig.permission.silenceToEnd(voicedSeconds: 0.3), 0.5)
    }

    func testRecordingModeKeepsTheShortPauseOnlyForShortPhrases() {
        let config = VoiceDetectionConfig(postSpeechSilenceDuration: 1.5, postSpeechSilenceDurationRecording: 0.8)
        XCTAssertEqual(config.silenceToEnd(voicedSeconds: 3, recordingModeArmed: true), 0.8)
        XCTAssertEqual(config.silenceToEnd(voicedSeconds: 3, recordingModeArmed: false), 1.5)
        XCTAssertEqual(config.silenceToEnd(voicedSeconds: 12, recordingModeArmed: true), 3.0)
        // Armed without a recording silence: the normal one.
        XCTAssertEqual(VoiceDetectionConfig.default.silenceToEnd(voicedSeconds: 3, recordingModeArmed: true), 1.5)
    }

    // MARK: - UtteranceSegmenterTest

    /// Walks speech/silence spans through the rule as `SharedAudioCapture` does:
    /// only speech adds to the voiced time, and a silence at least as long as
    /// `silenceToEnd` ends the utterance. Returns how many utterances ended.
    private func utterancesEnded(_ spans: [(speech: TimeInterval, silence: TimeInterval)],
                                 config: VoiceDetectionConfig = .default) -> Int {
        var voiced: TimeInterval = 0
        var ended = 0
        for span in spans {
            voiced += span.speech
            if span.silence >= config.silenceToEnd(voicedSeconds: voiced) {
                ended += 1
                voiced = 0
            }
        }
        return ended
    }

    func testADictationOfMinutesWithPausesToThinkIsOneUtterance() {
        // A minute and a half: phrases of 8 s with pauses of 1 s, and some of 2.5 s to think once past 10 s.
        let spans = (0..<10).map { i in (speech: 8.0, silence: i % 3 == 2 ? 2.5 : 1.0) }
        XCTAssertEqual(utterancesEnded(spans), 0)
        XCTAssertEqual(utterancesEnded(spans + [(speech: 0, silence: 3.0)]), 1)
    }

    func testAShortPhraseStillEndsAfterTheUsersSilence() {
        XCTAssertEqual(utterancesEnded([(speech: 3.0, silence: 1.6)]), 1)
    }

    func testPausesDoNotCountAsSpeech() {
        // A short order said slowly: 4 s of speech over 10 s is still a short phrase.
        let spans: [(speech: TimeInterval, silence: TimeInterval)] = [(1, 1.4), (1, 1.4), (1, 1.4), (1, 1.6)]
        XCTAssertEqual(utterancesEnded(spans), 1)
    }

    func testLongSpeechWaitsThroughAPauseAndEndsAfterThreeSeconds() {
        XCTAssertEqual(utterancesEnded([(speech: 11, silence: 2.5)]), 0)
        XCTAssertEqual(utterancesEnded([(speech: 11, silence: 2.5), (speech: 2, silence: 3.0)]), 1)
    }
}
