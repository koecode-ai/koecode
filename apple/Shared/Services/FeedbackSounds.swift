// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared feedback sounds service for iOS and macOS
// Delegates playback to SharedAudioCapture, which uses an AVAudioPlayerNode attached to the same
// AVAudioEngine as the microphone

import Foundation
import Combine
import os

/// Feedback sounds for iOS and macOS, played by SharedAudioCapture so their volume is consistent.
@MainActor
@Observable
public class FeedbackSounds: FeedbackSoundsProtocol {
    // MARK: - Dependencies

    private var cloud: CloudSettingsService { CloudSettingsService.shared }

    private weak var audioCapture: SharedAudioCapture?

    public weak var voiceManager: VoiceServicesContainer?

    public weak var ttsService: SharedTTSService?

    /// Says whether the speaker is muted.
    public weak var appState: AppState?

    public init() {
    }

    // MARK: - Configuration

    /// Sets who plays the tones. Without it they are silent.
    public func configure(audioCapture: SharedAudioCapture) {
        self.audioCapture = audioCapture
        Logger.feedbackSounds.info("Configured with SharedAudioCapture")
    }

    // MARK: - Public API

    /// Ready to listen (ascending).
    public func playReadyTone() {
        guard cloud.feedbackEnabled else { return }
        Logger.feedbackSounds.debug("READY tone")
        audioCapture?.playReadyTone()
    }

    /// Ready to listen; `completion` runs when it ends, or at once with the sounds off.
    public func playReadyTone(completion: @escaping () -> Void) {
        guard cloud.feedbackEnabled else {
            completion()
            return
        }
        Logger.feedbackSounds.debug("READY tone (with callback)")
        audioCapture?.playReadyTone(completion: completion)
    }

    /// Message sent (descending).
    public func playSentTone() {
        guard cloud.feedbackEnabled else { return }
        Logger.feedbackSounds.debug("SENT tone")
        audioCapture?.playSentTone()
    }

    /// A tool runs (a click). Silent while the speaker is muted.
    public func playToolTone() {
        guard cloud.feedbackEnabled else { return }
        guard !(appState?.isSpeakerMuted ?? false) else { return }
        Logger.feedbackSounds.debug("TOOL tone")
        audioCapture?.playToolTone()
    }

    /// The agent works (low pulses). Silent while the speaker is muted.
    public func playProcessingTone() {
        guard cloud.feedbackEnabled else { return }
        guard !(appState?.isSpeakerMuted ?? false) else { return }
        Logger.feedbackSounds.debug("PROCESSING tone")
        audioCapture?.playProcessingTone()
    }

    /// Trying to reconnect (two descending notes). Silent while the speaker is muted.
    public func playReconnectTone() {
        guard cloud.feedbackEnabled else { return }
        guard !(appState?.isSpeakerMuted ?? false) else { return }
        Logger.feedbackSounds.debug("RECONNECT tone")
        audioCapture?.playReconnectTone()
    }

    /// A session in the background finished. Silent while the speaker is muted.
    public func playSessionDoneTone() {
        guard cloud.feedbackEnabled else { return }
        guard !(appState?.isSpeakerMuted ?? false) else { return }
        Logger.feedbackSounds.debug("SESSION DONE tone")
        audioCapture?.playSessionDoneTone()
    }

    /// Listening closed by the agent (`end_voice_mode`); `completion` always runs.
    public func playListeningClosedTone(completion: @escaping () -> Void) {
        guard cloud.feedbackEnabled, !(appState?.isSpeakerMuted ?? false), let audioCapture else {
            completion()
            return
        }
        audioCapture.playListeningClosedTone(completion: completion)
    }
}
