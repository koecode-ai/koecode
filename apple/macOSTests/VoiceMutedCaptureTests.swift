// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import FluidAudio
import XCTest
@testable import KoeCode

/// The capture runs whenever voice is on, also with the mic muted, which keeps its VAD paused and, on the iPhone, its
/// input muted (`VoiceServicesAdapter.captureStep`, `SharedAudioCapture.inputMuted`). Turning voice on starts the
/// capture as the models load. Turning it on again from the error of a terminal audio failure finds the models loaded
/// and the capture stopped: there `startVAD` is what starts it, also with the mic muted. Without a capture iOS
/// suspends the app in the background, the engine closes its connection, and the Live Activity's buttons on the
/// locked phone can neither start the mic nor reach the engine.
@MainActor
final class VoiceMutedCaptureTests: XCTestCase {
    private var controller: VoiceConversationController!
    private var delegate: MockVoiceConversationDelegate!
    private var appState: AppState!
    private var services = Services()

    func testMuteBeforeTheFirstWordRemovesTheMeter() {
        let capture = SharedAudioCapture()
        defer { capture.stopAnalyzer() }
        capture.onSpeechStart = { LiveTranscript.shared.follow(.capturing) }
        capture.handleVadEvent(.init(kind: .speechStart, sampleIndex: 0))
        XCTAssertTrue(LiveTranscript.shared.showsWave)
        capture.inputMuted = true
        XCTAssertFalse(LiveTranscript.shared.isVisible)
    }

    func testMuteDiscardsLiveWordsBeforeNextSpeechStart() {
        let capture = SharedAudioCapture()
        defer { capture.stopAnalyzer() }
        capture.handleVadEvent(.init(kind: .speechStart, sampleIndex: 0))
        capture.handleTranscriberResult(text: "old", isFinal: true)
        capture.handleTranscriberResult(text: "words", isFinal: false)
        XCTAssertEqual(LiveTranscript.shared.text, "old words")

        capture.inputMuted = true
        capture.pauseProcessing()
        capture.inputMuted = false
        capture.resumeProcessing()
        capture.handleVadEvent(.init(kind: .speechStart, sampleIndex: 1))
        XCTAssertEqual(capture.lastVolatileText, "")
        XCTAssertEqual(LiveTranscript.shared.text, "")
        capture.handleTranscriberResult(text: "new", isFinal: true)
        XCTAssertEqual(LiveTranscript.shared.text, "new")
    }

    override func setUp() async throws {
        setUpController()
    }

    override func tearDown() async throws {
        controller = nil
        delegate = nil
        appState = nil
    }

    /// The voice's services as `VoiceServicesContainer` runs the FSM's effects on them: loading the models
    /// (`initializeIfNeeded`) starts the capture with the VAD paused, and does nothing when they are loaded;
    /// `startListening` starts it with the VAD paused, and does nothing when it runs; `pauseAllServices` stops it and
    /// keeps the models; `stopAllServices` stops it and unloads them.
    private struct Services {
        var loaded = false
        var capturing = false
        var listening = false

        mutating func run(_ effect: VoiceSideEffect, micMuted: Bool) {
            switch effect {
            case .initializeServices:
                guard !loaded else { return }
                loaded = true
                startPaused()
            case .pauseAllServices:
                capturing = false
                listening = false
            case .stopAllServices:
                loaded = false
                capturing = false
                listening = false
            case .startVAD: apply(VoiceServicesAdapter.captureStep(for: .start, micMuted: micMuted))
            case .pauseVAD: apply(VoiceServicesAdapter.captureStep(for: .pause, micMuted: micMuted))
            case .resumeVAD: apply(VoiceServicesAdapter.captureStep(for: .resume, micMuted: micMuted))
            default: break
            }
        }

        private mutating func apply(_ step: VoiceServicesAdapter.CaptureStep) {
            switch step {
            case .startPaused: if !capturing { startPaused() }
            case .pause: listening = false
            case .resume: listening = true
            case .keepPaused: break
            }
        }

        private mutating func startPaused() {
            capturing = true
            listening = false
        }
    }

    /// Sends `event` and runs the effects it gave on the services, with the mic as it is now.
    private func send(_ event: VoiceConversationEvent) {
        let before = delegate.executedEffects.count
        controller.send(event)
        for effect in delegate.executedEffects[before...] {
            services.run(effect, micMuted: appState.isMicMuted)
        }
    }

    private func session(processing: Bool = false, permission: String? = nil) {
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.isProcessing = processing
        snapshot.isWaitingPermission = permission != nil
        snapshot.pendingPermissionTool = permission
        appState.upsertSession(snapshot)
        appState.activeSessionId = snapshot.id
    }

    private func turnVoiceOn() {
        send(.userActivatedVoice)
        send(.servicesReady)
        send(.readyToneCompleted)
    }

    private func toggleMute() {
        // As VoiceServicesAdapter does: AppState first, then the event.
        appState.isMicMuted.toggle()
        send(.userToggledMute)
    }

    /// The case that failed: a terminal audio failure, the mic muted, and voice turned on again from the error.
    func testVoiceTurnedOnAgainMutedAfterAnAudioFailureCapturesWithTheVADPaused() {
        session()
        turnVoiceOn()
        send(.audioRecoveryFailed(reason: "the mic is held by another app"))
        XCTAssertEqual(controller.state, .error)
        XCTAssertTrue(services.loaded, "the error keeps the models")
        XCTAssertFalse(services.capturing)

        toggleMute()
        turnVoiceOn()
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertTrue(services.capturing, "voice is on again with the mic muted and no capture")
        XCTAssertFalse(services.listening, "the mic is muted: the VAD stays paused")

        toggleMute()
        XCTAssertTrue(services.listening, "unmuting resumes the VAD")
    }

    func testVoiceTurnedOnMutedCapturesWithTheVADPaused() {
        session()
        appState.isMicMuted = true
        turnVoiceOn()
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertTrue(services.capturing)
        XCTAssertFalse(services.listening, "the mic is muted: the VAD stays paused")
    }

    func testVoiceTurnedOnMutedWhileTheAgentWorksOrAsksCapturesToo() {
        for (processing, permission) in [(true, nil), (false, "Bash")] as [(Bool, String?)] {
            setUpController()
            session(processing: processing, permission: permission)
            appState.isMicMuted = true
            turnVoiceOn()
            XCTAssertTrue(services.capturing, "processing \(processing), permission \(permission ?? "none")")
            XCTAssertFalse(services.listening, "processing \(processing), permission \(permission ?? "none")")
        }
    }

    func testUnmutingAfterAMutedStartOnlyResumesTheVAD() {
        session()
        appState.isMicMuted = true
        turnVoiceOn()
        XCTAssertTrue(services.capturing, "unmuting would have to start recording in the background")
        toggleMute()
        XCTAssertTrue(services.capturing)
        XCTAssertTrue(services.listening)
    }

    func testAMutedStartEndsAsMutingLater() {
        session()
        turnVoiceOn()
        toggleMute()
        let mutedLater = services

        setUpController()
        session()
        appState.isMicMuted = true
        turnVoiceOn()

        XCTAssertEqual(services.capturing, mutedLater.capturing)
        XCTAssertEqual(services.listening, mutedLater.listening)
        XCTAssertTrue(mutedLater.capturing)
        XCTAssertFalse(mutedLater.listening)
    }

    /// Muted, the capture keeps running (and with it the app in the background) but the app's input is muted, so
    /// nothing is recorded and the orange dot goes off; with no capture the app's input is left unmuted.
    func testTheMuteMutesTheInputOnlyWhileCapturing() {
        XCTAssertTrue(SharedAudioCapture.systemInputMuted(userMuted: true, capturing: true))
        XCTAssertFalse(SharedAudioCapture.systemInputMuted(userMuted: false, capturing: true))
        XCTAssertFalse(SharedAudioCapture.systemInputMuted(userMuted: true, capturing: false))
        XCTAssertFalse(SharedAudioCapture.systemInputMuted(userMuted: false, capturing: false))
        // A take keeps the ambient sound around the user, muted or not.
        XCTAssertFalse(SharedAudioCapture.systemInputMuted(userMuted: true, capturing: true, takeOpen: true))
    }

    /// The silence of a muted input is the mute's, not a dead microphone the watchdog should signal.
    func testTheWatchdogIgnoresTheSilenceOfAMutedInput() {
        XCTAssertFalse(SharedAudioCapture.watchesSilence(inputMuted: true))
        XCTAssertTrue(SharedAudioCapture.watchesSilence(inputMuted: false))
    }

    /// The Live Activity's state is what the voice and the session do, muted or not: the agent at work keeps its
    /// cancel button and a reading its skip; the mute is not a state.
    func testTheLiveActivitysStateIgnoresTheMute() {
        XCTAssertEqual(ActionDispatcher.liveActivityState(speaking: false, waitingPermission: false, working: true),
                       "waitingForAgent")
        XCTAssertEqual(ActionDispatcher.liveActivityState(speaking: true, waitingPermission: false, working: true),
                       "speaking")
        XCTAssertEqual(ActionDispatcher.liveActivityState(speaking: false, waitingPermission: true, working: true),
                       "permission")
        XCTAssertEqual(ActionDispatcher.liveActivityState(speaking: false, waitingPermission: false, working: false),
                       "listening")
    }

    /// A fresh controller, state and services, for a test that runs several starts.
    private func setUpController() {
        appState = AppState()
        controller = VoiceConversationController()
        controller.appState = appState
        delegate = MockVoiceConversationDelegate()
        controller.delegate = delegate
        controller.isEnabled = true
        services = Services()
    }
}
