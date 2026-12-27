// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The voice hands the capture the engine's terms of the session it speaks to: on a session
/// switch, a new vocabulary and in and out of the permission mode, with the services wired
/// as the Mac and the iPhone wire them (`ActionDispatcher.configureFSMServices`).
@MainActor
final class VoiceVocabularyCaptureTests: XCTestCase {
    private static let koeCodeTerms = ["KoeCode", "Koe", "Motor", "Web KoeCode", "CodexNew", "daemon"]

    private var appState: AppState!
    private var dispatcher: ActionDispatcher!
    private var voice: VoiceServicesContainer!
    private var capture: SharedAudioCapture { voice.audioCapture }

    override func setUp() async throws {
        appState = AppState()
        dispatcher = ActionDispatcher(state: appState)
        let tts = SharedTTSService()
        let sounds = FeedbackSounds()
        voice = VoiceServicesContainer(audioCapture: SharedAudioCapture(), asrService: SharedASRService(),
                                       ttsService: tts, headphoneService: HeadphoneControlService(),
                                       feedbackSounds: sounds)
        dispatcher.configureFSMServices(voiceManager: voice, ttsService: tts, feedbackSounds: sounds)
    }

    override func tearDown() async throws {
        dispatcher = nil
        voice = nil
        appState = nil
    }

    @discardableResult
    private func addSession(terms: [String], orchestrator: Bool = false) -> UUID {
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.voiceTerms = terms
        snapshot.isOrchestrator = orchestrator
        appState.upsertSession(snapshot)
        return snapshot.id
    }

    private var permissionLanguage: String { Locale.current.language.languageCode?.identifier ?? "en" }

    func testMuteButtonsReachCaptureAndStopSpeech() throws {
        let session = addSession(terms: [])
        appState.activeSessionId = session
        let controller = try XCTUnwrap(dispatcher.voiceFSMAdapter?.controller(for: session))
        // Observe the effects without starting the recognizer or playing audio.
        let delegate = MockVoiceConversationDelegate()
        controller.delegate = delegate
        controller.send(.userActivatedVoice)
        controller.send(.servicesReady)
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertFalse(capture.inputMuted)

        let beforeMute = delegate.executedEffects.count
        dispatcher.dispatch(.toggleMicrophone)
        XCTAssertTrue(appState.isMicMuted)
        XCTAssertTrue(capture.inputMuted)
        XCTAssertTrue(delegate.executedEffects[beforeMute...].contains(.pauseVAD))
        dispatcher.dispatch(.toggleMicrophone)
        XCTAssertFalse(capture.inputMuted)

        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        let beforeSilence = delegate.executedEffects.count
        dispatcher.dispatch(.toggleSpeaker)
        XCTAssertTrue(appState.isSpeakerMuted)
        XCTAssertTrue(delegate.executedEffects[beforeSilence...].contains(.stopTTS))
        XCTAssertFalse(capture.inputMuted)
        dispatcher.dispatch(.toggleSpeaker)
        XCTAssertFalse(appState.isSpeakerMuted)
    }

    func testTheActiveSessionsTermsAreTheContextInTheEnginesOrder() {
        appState.activeSessionId = addSession(terms: Self.koeCodeTerms)
        XCTAssertEqual(capture.analyzerContextStrings, Self.koeCodeTerms, "exactly the terms, no permission words")
    }

    func testAVocabularyGivenBeforeTheVoiceStartsIsThereFromTheFirstUtterance() {
        let state = AppState()
        state.activeSessionId = {
            var snapshot = SessionSnapshot(id: UUID())
            snapshot.voiceTerms = Self.koeCodeTerms
            state.upsertSession(snapshot)
            return snapshot.id
        }()
        let late = ActionDispatcher(state: state)
        let tts = SharedTTSService()
        let sounds = FeedbackSounds()
        let lateVoice = VoiceServicesContainer(audioCapture: SharedAudioCapture(), asrService: SharedASRService(),
                                               ttsService: tts, headphoneService: HeadphoneControlService(),
                                               feedbackSounds: sounds)
        late.configureFSMServices(voiceManager: lateVoice, ttsService: tts, feedbackSounds: sounds)
        XCTAssertEqual(lateVoice.audioCapture.analyzerContextStrings, Self.koeCodeTerms)
    }

    func testSwitchingSessionTakesTheNewSessionsTermsOnly() {
        let motor = addSession(terms: ["Motor", "KoeCode", "daemon"])
        let other = addSession(terms: ["Recetas", "Cocina App"])
        appState.activeSessionId = motor
        XCTAssertEqual(capture.analyzerContextStrings, ["Motor", "KoeCode", "daemon"])
        appState.activeSessionId = other
        XCTAssertEqual(capture.analyzerContextStrings, ["Recetas", "Cocina App"], "nothing of the other session")
        appState.activeSessionId = nil
        XCTAssertEqual(capture.analyzerContextStrings, [], "no session, no context")
    }

    func testANewVocabularyFromTheEngineReplacesTheOldOne() {
        let id = addSession(terms: ["KoeCode", "Koe"])
        appState.activeSessionId = id
        appState.updateSession(id) { $0.voiceTerms = ["KoeApp", "Koe"] }
        XCTAssertEqual(capture.analyzerContextStrings, ["KoeApp", "Koe"])
        XCTAssertFalse(capture.analyzerContextStrings.contains("KoeCode"))
    }

    func testAnotherSessionsVocabularyDoesNotReachTheCapture() {
        let active = addSession(terms: ["KoeCode"])
        let other = addSession(terms: ["Recetas"])
        appState.activeSessionId = active
        appState.updateSession(other) { $0.voiceTerms = ["Cocina"] }
        XCTAssertEqual(capture.analyzerContextStrings, ["KoeCode"])
    }

    func testKoeTakesTheTermsItsEngineGivesForIt() {
        addSession(terms: ["Recetas"])
        let koeTerms = ["Koe", "KoeCode", "Motor", "Web KoeCode", "Recetas"]
        appState.activeSessionId = addSession(terms: koeTerms, orchestrator: true)
        XCTAssertEqual(capture.analyzerContextStrings, koeTerms)
    }

    func testPermissionModePutsThePermissionWordsBeforeTheTermsAndLeavingItKeepsTheTerms() {
        appState.activeSessionId = addSession(terms: Self.koeCodeTerms)
        voice.startWaitingPermission()
        let words = SpeechContextStrings.permissionWords(language: permissionLanguage)
        XCTAssertEqual(capture.analyzerContextStrings,
                       SpeechContextStrings.compose(permissionWords: words, sessionTerms: Self.koeCodeTerms))
        XCTAssertTrue(Set(words).isSubset(of: Set(capture.analyzerContextStrings)))
        XCTAssertEqual(Array(capture.analyzerContextStrings.suffix(Self.koeCodeTerms.count)), Self.koeCodeTerms)

        voice.stopWaitingPermission()
        XCTAssertEqual(capture.analyzerContextStrings, Self.koeCodeTerms, "only the terms after the answer")
    }

    func testASessionSwitchDuringPermissionModeKeepsThePermissionWords() {
        let first = addSession(terms: ["KoeCode"])
        let second = addSession(terms: ["Recetas"])
        appState.activeSessionId = first
        voice.startWaitingPermission()
        appState.activeSessionId = second
        let words = SpeechContextStrings.permissionWords(language: permissionLanguage)
        XCTAssertEqual(capture.analyzerContextStrings,
                       SpeechContextStrings.compose(permissionWords: words, sessionTerms: ["Recetas"]))
    }

    func testWithoutVocabularyTheVoiceIsAsBefore() {
        appState.activeSessionId = addSession(terms: [])
        XCTAssertEqual(capture.analyzerContextStrings, [], "normal mode: no context")
        voice.startWaitingPermission()
        XCTAssertEqual(capture.analyzerContextStrings,
                       SpeechContextStrings.compose(
                           permissionWords: SpeechContextStrings.permissionWords(language: permissionLanguage),
                           sessionTerms: []),
                       "permission mode: the permission words of today")
        voice.stopWaitingPermission()
        XCTAssertEqual(capture.analyzerContextStrings, [])
    }
}
