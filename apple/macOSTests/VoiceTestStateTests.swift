// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The onboarding's voice test lets the user through once the models are
// ready, after a passed test, or when there is no speech recognizer at all
// (a VM, an unsupported Mac): voice can be set up later in Settings.

import Foundation
import Testing
@testable import KoeCode

@Suite("Onboarding voice test")
struct VoiceTestStateTests {

    @Test @MainActor func closingSettingsTestRestoresConversationCapture() {
        let capture = SharedAudioCapture()
        let config = VoiceDetectionConfig(postSpeechSilenceDuration: 2.4)
        capture.config = config
        var restored = false
        capture.onSpeechEnd = { restored = true }
        let saved = VoiceTestView.CaptureState(capture)
        capture.config = .default
        capture.onSpeechEnd = nil
        saved.restore(capture)
        capture.onSpeechEnd?()
        #expect(restored)
        #expect(capture.config == config)
    }

    private typealias State = VoiceTestView.VoiceTestState

    @Test func withoutSpeechRecognizerNextStillContinues() {
        #expect(State.voiceUnavailable.unlocksContinue)
    }

    @Test func nextWaitsForTheModels() {
        #expect(!State.idle.unlocksContinue)
        #expect(!State.loadingModels.unlocksContinue)
        #expect(!State.error("mic").unlocksContinue)
        #expect(State.modelsReady.unlocksContinue)
        #expect(State.completed.unlocksContinue)
    }

    /// A denied microphone holds «Next» like any failure, and the step offers the system's
    /// privacy pane of the microphone, where it is given back (the system never asks again).
    @Test func aDeniedMicrophoneOffersTheSystemsPrivacyPane() {
        #expect(!State.microphoneDenied.unlocksContinue)
        #expect(VoiceTestView.microphoneSettingsURL?.absoluteString
                == "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")
    }
}
