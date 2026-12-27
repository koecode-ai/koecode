// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared voice detection configuration for iOS and macOS
// Defines the VAD (Voice Activity Detection) parameters

import Foundation

public extension Notification.Name {
    static let voiceSettingsChanged = Notification.Name("voiceSettingsChanged")
}

// MARK: - Voice Detection Config

/// Voice detection settings for iOS and macOS: how the VAD finds where speech starts and ends.
public struct VoiceDetectionConfig: Equatable, Sendable {

    /// Silence, in seconds, that ends an utterance. Higher values cut the user off less but answer
    /// later.
    public var postSpeechSilenceDuration: TimeInterval

    /// Replaces `postSpeechSilenceDuration` while recording mode is armed; nil uses the normal one.
    public var postSpeechSilenceDurationRecording: TimeInterval?

    /// Shorter speech, in seconds, is dropped as noise.
    public var minSpeechDuration: TimeInterval

    /// Audio kept from before the speech was detected, in seconds, so its start is not lost.
    public var preSpeechPadding: TimeInterval

    /// Audio added after the end of speech, in seconds.
    public var postSpeechPadding: TimeInterval

    /// Accumulated speech, pauses excluded, that makes the utterance a dictation, whose pauses to
    /// think last longer. `longSpeechSec` in Android's `VadConfig`.
    public var longSpeechDuration: TimeInterval

    /// The least silence that ends a dictation (`thinkingPauseSec` on Android).
    public var dictationMinimumSilence: TimeInterval

    /// Safety limit: at this length the utterance ends even if the VAD still hears speech, and what
    /// was transcribed is delivered. Long enough never to cut a dictation; it is for a VAD that takes
    /// noise for speech.
    public var maxUtteranceDuration: TimeInterval

    public static let defaultLongSpeechDuration: TimeInterval = 10.0
    public static let defaultDictationMinimumSilence: TimeInterval = 3.0
    public static let defaultMaxUtteranceDuration: TimeInterval = 180.0

    public init(
        postSpeechSilenceDuration: TimeInterval = 1.5,
        postSpeechSilenceDurationRecording: TimeInterval? = nil,
        minSpeechDuration: TimeInterval = 0.3,
        preSpeechPadding: TimeInterval = 0.4,
        postSpeechPadding: TimeInterval = 0.3,
        longSpeechDuration: TimeInterval = VoiceDetectionConfig.defaultLongSpeechDuration,
        dictationMinimumSilence: TimeInterval = VoiceDetectionConfig.defaultDictationMinimumSilence,
        maxUtteranceDuration: TimeInterval = VoiceDetectionConfig.defaultMaxUtteranceDuration
    ) {
        self.postSpeechSilenceDuration = postSpeechSilenceDuration
        self.postSpeechSilenceDurationRecording = postSpeechSilenceDurationRecording
        self.minSpeechDuration = minSpeechDuration
        self.preSpeechPadding = preSpeechPadding
        self.postSpeechPadding = postSpeechPadding
        self.longSpeechDuration = longSpeechDuration
        self.dictationMinimumSilence = dictationMinimumSilence
        self.maxUtteranceDuration = maxUtteranceDuration
    }

    // MARK: - End of the utterance

    /// The silence that ends a short phrase: the recording one when recording mode is armed and it
    /// is set, otherwise the normal one.
    public func shortPhraseSilence(recordingModeArmed: Bool = false) -> TimeInterval {
        (recordingModeArmed ? postSpeechSilenceDurationRecording : nil) ?? postSpeechSilenceDuration
    }

    /// The silence that ends an utterance with `voicedSeconds` of speech, pauses excluded: the short
    /// phrase's up to `longSpeechDuration`, and from there no less than `dictationMinimumSilence`,
    /// also with recording mode armed. So a short order goes after the user's own silence and a
    /// dictation waits while they think. Android follows the same rule.
    public func silenceToEnd(voicedSeconds: TimeInterval, recordingModeArmed: Bool = false) -> TimeInterval {
        let silence = shortPhraseSilence(recordingModeArmed: recordingModeArmed)
        guard voicedSeconds >= longSpeechDuration else { return silence }
        return max(silence, dictationMinimumSilence)
    }

    // MARK: - Presets

    public static var `default`: VoiceDetectionConfig {
        VoiceDetectionConfig()
    }

    /// For quick exchanges: short commands with little delay.
    public static let fast = VoiceDetectionConfig(
        postSpeechSilenceDuration: 0.8,
        minSpeechDuration: 0.2,
        preSpeechPadding: 0.3,
        postSpeechPadding: 0.2
    )

    /// For long texts dictated with natural pauses.
    public static let dictation = VoiceDetectionConfig(
        postSpeechSilenceDuration: 1.8,
        minSpeechDuration: 0.5,
        preSpeechPadding: 0.6,
        postSpeechPadding: 0.5
    )

    /// Very tolerant, for people who speak slowly.
    public static let relaxed = VoiceDetectionConfig(
        postSpeechSilenceDuration: 2.5,
        minSpeechDuration: 0.4,
        preSpeechPadding: 0.4,
        postSpeechPadding: 0.5
    )

    /// For permission answers: very quick, for short words such as "sí", "allow" or "always".
    public static let permission = VoiceDetectionConfig(
        postSpeechSilenceDuration: 0.5,
        minSpeechDuration: 0.1,  // Short enough to catch "sí"
        preSpeechPadding: 0.1,
        postSpeechPadding: 0.1
    )
}

// MARK: - Feedback Tone Configuration

/// The feedback tones, the same on every Apple platform. Frequencies in Hz, durations in seconds.
public struct FeedbackToneConfig {
    /// Ready tone: ascending, when the microphone is ready.
    public static let readyToneFrequencies: [Double] = [440, 880]
    public static let readyToneDuration: Double = 0.12

    /// Sent tone: descending, when the message is sent.
    public static let sentToneFrequencies: [Double] = [880, 440]
    public static let sentToneDuration: Double = 0.12

    /// Tool tone: a click when a tool runs.
    public static let toolToneFrequency: Double = 1200
    public static let toolToneDuration: Double = 0.05

    /// Processing tone: soft low pulses while the agent works.
    public static let processingToneFrequencies: [Double] = [220, 200, 220, 200]
    public static let processingToneDuration: Double = 0.08  // Per pulse
    public static let processingToneVolume: Float = 0.4  // Softer than the other tones

    /// The processing tone plays only after this many seconds without any other sound (speech,
    /// tools).
    public static let processingSilenceThreshold: TimeInterval = 10.0

    /// Below the speech's volume, so the tones do not stand out.
    public static let toneVolume: Float = 0.8
    public static let toolToneVolume: Float = 0.8

    /// Reconnecting tone: two descending notes, A4 -> E4, heard as "waiting".
    public static let reconnectToneFrequencies: [Double] = [440, 330]
    public static let reconnectToneDuration: Double = 0.1  // Per note
    public static let reconnectToneVolume: Float = 0.5
    public static let reconnectToneInterval: TimeInterval = 10.0

    /// Session done tone: two short ascending notes, A5 -> D6, when a session in the background
    /// finishes. Noticeable without being shrill.
    public static let sessionDoneToneFrequencies: [Double] = [880, 1175]
    public static let sessionDoneToneDuration: Double = 0.1
    public static let sessionDoneToneVolume: Float = 0.5

    /// Listening closed by the agent (`end_voice_mode`): three descending notes, E5 -> B4 -> E4, heard
    /// as «switching off» before the audio stops.
    public static let listeningClosedToneFrequencies: [Double] = [659, 494, 330]
    public static let listeningClosedToneDuration: Double = 0.12
    public static let listeningClosedToneVolume: Float = 0.5
}
