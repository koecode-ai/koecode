// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Unit tests for the voice finite state machine.
// Verify transitions, side effects and deterministic behavior.

import XCTest
@testable import KoeCode

@MainActor
final class VoiceFSMTests: XCTestCase {

    var controller: VoiceConversationController!
    var mockDelegate: MockVoiceConversationDelegate!
    var appState: AppState!

    override func setUp() async throws {
        appState = AppState()
        controller = VoiceConversationController()
        controller.debugMode = true
        controller.appState = appState
        mockDelegate = MockVoiceConversationDelegate()
        controller.delegate = mockDelegate
        controller.isEnabled = true
    }

    override func tearDown() async throws {
        controller = nil
        mockDelegate = nil
        appState = nil
    }

    /// Toggles the mic as VoiceServicesAdapter does: AppState first, then the event.
    @discardableResult
    private func toggleMicMute() -> Bool {
        appState.isMicMuted.toggle()
        return controller.send(.userToggledMute)
    }

    /// Toggles the speaker: the caller updates AppState before the event.
    @discardableResult
    private func toggleSpeakerMute(_ muted: Bool) -> Bool {
        appState.isSpeakerMuted = muted
        return controller.send(.userToggledSpeakerMute(muted: muted))
    }

    private func startPermissionPrompt(in id: UUID) throws -> ActionDispatcher {
        appState.activeSessionId = id
        appState.upsertSession(SessionSnapshot(id: id))
        let dispatcher = ActionDispatcher(state: appState)
        controller = try XCTUnwrap(dispatcher.voiceFSMAdapter).controller(for: id)
        controller.delegate = mockDelegate
        controller.isEnabled = true
        goToListeningReady()
        dispatcher.processEvent(.permissionRequested(
            sessionId: id, permission: PermissionInfo(requestId: "r-call", tool: "Bash", toolUseId: "call", message: "Run?")
        ))
        XCTAssertEqual(controller.state, .speaking)
        return dispatcher
    }

    func testExternalResolutionWhileReadingDoesNotAnswerAgain() throws {
        let id = UUID()
        let dispatcher = try startPermissionPrompt(in: id)
        dispatcher.processEvent(.permissionResponded(sessionId: id, requestId: "r-call", granted: true, always: false))
        XCTAssertFalse(controller.context.isWaitingPermission)
        XCTAssertFalse(mockDelegate.executedEffects.contains(.sendPermissionResponse(granted: true, always: false, requestId: "r-call")))
    }

    func testPermissionClearedWhileItIsAnsweredDropsTheAnswer() throws {
        let id = UUID()
        let dispatcher = try startPermissionPrompt(in: id)
        controller.send(.ttsFinishedSpeaking)
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .awaitingPermission)
        controller.send(.speechStarted)
        dispatcher.processEvent(.permissionResponded(sessionId: id, requestId: "r-call", granted: true, always: false))
        XCTAssertFalse(controller.context.isWaitingPermission)
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "yes"))
        XCTAssertFalse(mockDelegate.executedEffects.contains(.sendToAgent(text: "yes")))
        XCTAssertEqual(controller.state, .listeningReady)
    }

    func testReturningAfterPermissionDisappearsDoesNotRestoreItOnSkip() throws {
        let id = UUID()
        let other = UUID()
        let dispatcher = try startPermissionPrompt(in: id)
        let adapter = try XCTUnwrap(dispatcher.voiceFSMAdapter)
        controller.send(.ttsFinishedSpeaking)
        controller.send(.readyToneCompleted)
        controller.send(.speechStarted)
        controller.send(.sessionSuspended)
        appState.activeSessionId = other
        appState.upsertSession(SessionSnapshot(id: other))
        adapter.reconcileVoicePermission(for: id)
        XCTAssertTrue(controller.context.isWaitingPermission)
        appState.updateSession(id) { $0.isWaitingPermission = false }
        adapter.reconcileVoicePermission(for: id)
        XCTAssertFalse(controller.context.isWaitingPermission)
        appState.activeSessionId = id
        controller.send(.sessionResumed)
        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        controller.send(.userSkippedTTS)
        XCTAssertEqual(controller.state, .listeningReady)
    }

    // MARK: - Helpers

    /// listeningReady -> speaking (prompt) -> ttsFinished -> readyTone -> awaitingPermission
    @discardableResult
    private func goToAwaitingPermission(tool: String) -> Bool {
        controller.send(.userActivatedVoice)
        controller.send(.servicesReady)
        controller.send(.readyToneCompleted)
        controller.send(.agentRequestedPermission(tool: tool, message: nil, allowAlways: true))
        controller.send(.ttsFinishedSpeaking)
        controller.send(.readyToneCompleted)
        return controller.state == .awaitingPermission
    }

    private func goToListeningReady() {
        controller.send(.userActivatedVoice)
        controller.send(.servicesReady)
        controller.send(.readyToneCompleted)
    }

    private func submitVoicePrompt() {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "test"))
    }

    private func spokenTexts() -> [String] {
        mockDelegate.executedEffects.compactMap { effect in
            if case .speakResponse(let text) = effect { return text }
            return nil
        }
    }

    /// A background turn (task notification) that ends with `final`.
    private func runBackgroundTurn(intermediate: String = "Voy a mirarlo", final: String) {
        controller.send(.backgroundTurnStarted)
        controller.send(.agentProcessingStarted)
        controller.send(.toolStarted(tool: "Read"))
        controller.send(.agentResponseReceived(text: intermediate))
        controller.send(.agentResponseReceived(text: final))
        controller.send(.agentProcessingFinished)
    }

    // MARK: - Activation Flow Tests

    func testActivationFlow() async throws {
        XCTAssertEqual(controller.state, .inactive)

        let activated = controller.send(.userActivatedVoice)
        XCTAssertTrue(activated)
        XCTAssertEqual(controller.state, .initializing)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.initializeServices))
        XCTAssertEqual(controller.state, .initializing)

        let ready = controller.send(.servicesReady)
        XCTAssertTrue(ready)
        XCTAssertEqual(controller.state, .initializing)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))

        mockDelegate.executedEffects.removeAll()
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.startVAD))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.resumeVAD))
    }

    func testDeactivationFromAnyState() async throws {
        controller.send(.userActivatedVoice)
        controller.send(.servicesReady)
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .listeningReady)

        let deactivated = controller.send(.userDeactivatedVoice)
        XCTAssertTrue(deactivated)
        XCTAssertEqual(controller.state, .inactive)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopAllServices))
    }

    // MARK: - Speech Capture Flow Tests

    func testSpeechCaptureFlow() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        let speechStarted = controller.send(.speechStarted)
        XCTAssertTrue(speechStarted)
        XCTAssertEqual(controller.state, .capturing)

        let speechEnded = controller.send(.speechEnded(audioSamples: [0.1, 0.2]))
        XCTAssertTrue(speechEnded)
        XCTAssertEqual(controller.state, .transcribing)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .transcribeAudio = effect { return true }
            return false
        })
    }

    func testTranscriptionFlow() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        mockDelegate.executedEffects.removeAll()

        let completed = controller.send(.transcriptionCompleted(text: "hola mundo"))
        XCTAssertTrue(completed)
        XCTAssertEqual(controller.state, .waitingForAgent)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.playSentTone))
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .sendToAgent(let text) = effect {
                return text == "hola mundo"
            }
            return false
        })

        XCTAssertEqual(controller.context.lastTranscription, "hola mundo")
    }

    // MARK: - A prompt that never reaches the agent

    /// The dictated prompt was given up or refused (`promptNotSent`): no turn comes for it, so
    /// voice stops waiting and gives the user the floor. `agentProcessingFinished` alone would leave
    /// it waiting for ever, as no reply came.
    func testAPromptNotSentEndsTheWaitForTheAgent() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "ábreme una página"))
        XCTAssertEqual(controller.state, .waitingForAgent)

        controller.send(.agentProcessingFinished)
        XCTAssertEqual(controller.state, .waitingForAgent, "no reply yet: a turn's end alone keeps waiting")
        mockDelegate.executedEffects.removeAll()

        XCTAssertTrue(controller.send(.promptNotSent))
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertFalse(controller.context.isAgentProcessing)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopProcessingFeedback))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))
    }

    func testUnsentNoticeWaitsForQuietAndPausesDetectionOnce() {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.promptNotSent)
        controller.send(.promptNotSent)
        XCTAssertEqual(controller.state, .capturing)
        XCTAssertFalse(controller.send(.heldResponsesFlushDue))
        controller.send(.speechDiscarded)
        mockDelegate.executedEffects.removeAll()
        controller.send(.heldResponsesFlushDue)
        controller.send(.heldResponsesFlushDue)
        XCTAssertEqual(mockDelegate.executedEffects, [.pauseVAD, .speakUnsentNotice])
        controller.send(.ttsStartedSpeaking)
        controller.send(.ttsFinishedSpeaking)
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .listeningReady)
    }

    func testNoUnsentNoticeDuringMuteOrCall() {
        goToListeningReady()
        appState.isSpeakerMuted = true
        controller.send(.promptNotSent)
        XCTAssertFalse(controller.context.hasUnsentNotice)
        appState.isSpeakerMuted = false
        controller.send(.audioInterrupted)
        controller.send(.promptNotSent)
        XCTAssertFalse(controller.context.hasUnsentNotice)
    }

    /// A reply already on its way to the speaker closes the turn through the TTS cycle.
    func testAPromptNotSentWhileAReplyIsAboutToSoundLeavesTheTTSToEndTheTurn() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "uno"))
        controller.send(.agentResponseReceived(text: "Respuesta"))
        XCTAssertTrue(controller.context.isAwaitingTTSStart)

        controller.send(.promptNotSent)
        XCTAssertEqual(controller.state, .waitingForAgent)
    }

    // MARK: - Agent Response Flow Tests

    func testAgentResponseFlow() async throws {
        submitVoicePrompt()
        mockDelegate.executedEffects.removeAll()

        // It stays in waitingForAgent until the TTS starts.
        let responseReceived = controller.send(.agentResponseReceived(text: "Respuesta de Claude"))
        XCTAssertTrue(responseReceived)
        XCTAssertEqual(controller.state, .waitingForAgent)

        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .speakResponse(let text) = effect {
                return text == "Respuesta de Claude"
            }
            return false
        })

        mockDelegate.executedEffects.removeAll()
        let ttsStarted = controller.send(.ttsStartedSpeaking)
        XCTAssertTrue(ttsStarted)
        XCTAssertEqual(controller.state, .speaking)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopProcessingFeedback))
    }

    func testTTSStartWhileCapturingKeepsCapture() async throws {
        // The auto-read (or another TTS outside the FSM) starts while the user speaks: the user has
        // the floor, so the TTS stops and the capture goes on.
        goToListeningReady()
        controller.send(.speechStarted)
        XCTAssertEqual(controller.state, .capturing)
        mockDelegate.executedEffects.removeAll()

        let handled = controller.send(.ttsStartedSpeaking)
        XCTAssertTrue(handled, "ttsStartedSpeaking en capturing no debe ignorarse")
        XCTAssertEqual(controller.state, .capturing)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopTTS))
        XCTAssertFalse(mockDelegate.executedEffects.contains(.pauseVAD))
    }

    func testTTSStartWhileSpeakingReanchorsGating() async throws {
        // A new queued chunk sounds with the FSM already in speaking (during the ready tone): the
        // self-loop must apply pauseVAD again.
        submitVoicePrompt()
        controller.send(.agentResponseReceived(text: "respuesta"))
        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        mockDelegate.executedEffects.removeAll()

        let handled = controller.send(.ttsStartedSpeaking)
        XCTAssertTrue(handled, "ttsStartedSpeaking en speaking no debe ignorarse")
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))
    }

    func testTTSCompletionFlow() async throws {
        submitVoicePrompt()
        controller.send(.agentResponseReceived(text: "respuesta"))
        controller.send(.ttsStartedSpeaking)
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .speaking)

        // It stays in speaking while the ready tone plays.
        let ttsFinished = controller.send(.ttsFinishedSpeaking)
        XCTAssertTrue(ttsFinished)
        XCTAssertEqual(controller.state, .speaking)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))

        mockDelegate.executedEffects.removeAll()
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.resumeVAD))
    }

    // MARK: - Mute Tests

    func testMuteKeepsTranscriptionBeforeNextPhrase() {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: [1]))
        _ = toggleMicMute()
        _ = toggleMicMute()
        XCTAssertTrue(controller.send(.transcriptionCompleted(text: "old")))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.keepDictation(text: "old")))
        XCTAssertTrue(controller.send(.speechStarted))
        controller.send(.speechEnded(audioSamples: [2]))
        controller.send(.transcriptionCompleted(text: "new"))
        XCTAssertFalse(mockDelegate.executedEffects.contains(.sendToAgent(text: "old")))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.sendToAgent(text: "new")))
    }

    func testMuteUnmuteFlow() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        let muted = toggleMicMute()
        XCTAssertTrue(muted)
        XCTAssertEqual(controller.state, .listeningReady)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))
        mockDelegate.executedEffects.removeAll()

        let unmuted = toggleMicMute()
        XCTAssertTrue(unmuted)
        XCTAssertEqual(controller.state, .listeningReady)

        // Starts the capture if it was not running, and resumes the VAD.
        XCTAssertEqual(mockDelegate.executedEffects, [.startVAD, .resumeVAD])

        mockDelegate.executedEffects.removeAll()
        controller.send(.readyToneCompleted)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.resumeVAD))
    }

    // MARK: - Permission Flow Tests

    func testPermissionRequestFlow() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        let permissionRequested = controller.send(.agentRequestedPermission(tool: "Bash", message: nil, allowAlways: true))
        XCTAssertTrue(permissionRequested)
        XCTAssertEqual(controller.state, .speaking)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.configureVADForPermission))
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .speakPermissionPrompt(let tool, _) = effect {
                return tool == "Bash"
            }
            return false
        })

        XCTAssertTrue(controller.context.isWaitingPermission)
        XCTAssertEqual(controller.context.pendingPermissionTool, "Bash")

        mockDelegate.executedEffects.removeAll()
        controller.send(.ttsFinishedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .awaitingPermission)
    }

    func testPermissionVADWaitsForTTSToFinish() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        controller.send(.agentRequestedPermission(tool: "Bash", message: nil, allowAlways: true))
        XCTAssertEqual(controller.state, .speaking)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))
        XCTAssertFalse(mockDelegate.executedEffects.contains(.resumeVAD))
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .speakPermissionPrompt(_) = effect {
                return true
            }
            return false
        })

        mockDelegate.executedEffects.removeAll()
        controller.send(.ttsFinishedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertFalse(mockDelegate.executedEffects.contains(.resumeVAD))

        mockDelegate.executedEffects.removeAll()
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .awaitingPermission)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.resumeVAD))
    }

    func testPermissionWithSpeakerMutedActivatesVADImmediately() async throws {
        goToListeningReady()

        toggleSpeakerMute(true)
        mockDelegate.executedEffects.removeAll()

        // With the speaker muted there is no TTS to wait for.
        controller.send(.agentRequestedPermission(tool: "Bash", message: nil, allowAlways: true))
        XCTAssertEqual(controller.state, .awaitingPermission)

        XCTAssertFalse(mockDelegate.executedEffects.contains { effect in
            if case .speakPermissionPrompt(_) = effect {
                return true
            }
            return false
        })

        // The VAD was already on in listeningReady: it is only configured for the permission.
        XCTAssertTrue(mockDelegate.executedEffects.contains(.configureVADForPermission))
        XCTAssertFalse(mockDelegate.executedEffects.contains(.pauseVAD))
    }

    func testPermissionGrantedFlow() async throws {
        goToAwaitingPermission(tool: "Bash")
        mockDelegate.executedEffects.removeAll()

        let granted = controller.send(.userRespondedPermission(granted: true, always: false, requestId: nil))
        XCTAssertTrue(granted)
        XCTAssertEqual(controller.state, .waitingForAgent)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopTTS))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.playSentTone))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.configureVADNormal))
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .sendPermissionResponse(let g, let a, _) = effect {
                return g == true && a == false
            }
            return false
        })
    }

    func testPermissionDeniedViaCancelFlow() async throws {
        goToAwaitingPermission(tool: "Bash")
        mockDelegate.executedEffects.removeAll()

        let cancelled = controller.send(.userCancelled)
        XCTAssertTrue(cancelled)
        XCTAssertEqual(controller.state, .listeningReady)

        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .sendPermissionResponse(let g, let a, _) = effect {
                return g == false && a == false
            }
            return false
        })
        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))
    }

    // MARK: - Skip TTS Tests

    func testSkipTTSFlow() async throws {
        submitVoicePrompt()
        controller.send(.agentResponseReceived(text: "respuesta larga"))
        controller.send(.ttsStartedSpeaking)
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .speaking)

        let skipped = controller.send(.userSkippedTTS)
        XCTAssertTrue(skipped)
        XCTAssertEqual(controller.state, .listeningReady)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopTTS))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))

        mockDelegate.executedEffects.removeAll()
        controller.send(.readyToneCompleted)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.resumeVAD))
    }

    // MARK: - Error Handling Tests

    func testInitializationFailure() async throws {
        controller.send(.userActivatedVoice)
        mockDelegate.executedEffects.removeAll()

        let failed = controller.send(.initializationFailed(error: "No microphone"))
        XCTAssertTrue(failed)
        XCTAssertEqual(controller.state, .error)

        XCTAssertEqual(controller.context.lastError, "No microphone")

        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .showError(let message) = effect {
                return message == "No microphone"
            }
            return false
        })
    }

    // MARK: - Transition History Tests

    func testTransitionHistory() async throws {
        XCTAssertTrue(controller.transitionHistory.isEmpty)

        controller.send(.userActivatedVoice)
        controller.send(.servicesReady) // self-transition (initializing -> initializing)
        controller.send(.readyToneCompleted)
        controller.send(.speechStarted)

        // Self-transitions are recorded too.
        XCTAssertEqual(controller.transitionHistory.count, 4)

        let first = controller.transitionHistory[0]
        XCTAssertEqual(first.fromState, .inactive)
        XCTAssertEqual(first.toState, .initializing)

        let second = controller.transitionHistory[1]
        XCTAssertEqual(second.fromState, .initializing)
        XCTAssertEqual(second.toState, .initializing)

        let third = controller.transitionHistory[2]
        XCTAssertEqual(third.fromState, .initializing)
        XCTAssertEqual(third.toState, .listeningReady)

        let last = controller.transitionHistory[3]
        XCTAssertEqual(last.fromState, .listeningReady)
        XCTAssertEqual(last.toState, .capturing)
    }

    // MARK: - Invalid Event Tests

    func testIgnoredEventsInInactiveState() async throws {
        XCTAssertEqual(controller.state, .inactive)

        let speechStarted = controller.send(.speechStarted)
        XCTAssertFalse(speechStarted)
        XCTAssertEqual(controller.state, .inactive)

        let transcription = controller.send(.transcriptionCompleted(text: "test"))
        XCTAssertFalse(transcription)
        XCTAssertEqual(controller.state, .inactive)

        let ttsFinished = controller.send(.ttsFinishedSpeaking)
        XCTAssertFalse(ttsFinished)
        XCTAssertEqual(controller.state, .inactive)
    }

    // MARK: - Permission Flow Tests

    func testAgentRequestedPermissionFromWaitingForAgentProducesUpdateVoiceModeListening() async throws {
        submitVoicePrompt()
        XCTAssertEqual(controller.state, .waitingForAgent)
        mockDelegate.executedEffects.removeAll()

        controller.send(.agentRequestedPermission(tool: "Bash", message: nil, allowAlways: true))
        XCTAssertEqual(controller.state, .speaking)

        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .speakPermissionPrompt(let tool, _) = effect {
                return tool == "Bash"
            }
            return false
        }, "agentRequestedPermission desde waitingForAgent debe hablar el prompt")

        mockDelegate.executedEffects.removeAll()
        controller.send(.ttsFinishedSpeaking)
        XCTAssertEqual(controller.state, .speaking)

        mockDelegate.executedEffects.removeAll()
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .awaitingPermission)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.resumeVAD),
            "readyTone terminado debe activar VAD para escuchar respuesta de permiso")
    }

    func testAgentRequestedPermissionFromSpeakingProducesUpdateVoiceModeListening() async throws {
        submitVoicePrompt()
        controller.send(.agentResponseReceived(text: "respuesta"))
        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        mockDelegate.executedEffects.removeAll()

        // Asked while the TTS speaks: it stays in speaking with the permission pending.
        controller.send(.agentRequestedPermission(tool: "Edit", message: nil, allowAlways: true))

        XCTAssertEqual(controller.state, .speaking)

        XCTAssertTrue(controller.context.isWaitingPermission)
        XCTAssertEqual(controller.context.pendingPermissionTool, "Edit")

        XCTAssertFalse(mockDelegate.executedEffects.contains(.stopTTS))

        // Only when the current TTS ends does it speak the permission prompt.
        mockDelegate.executedEffects.removeAll()
        controller.send(.ttsFinishedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .speakPermissionPrompt(let tool, _) = effect {
                return tool == "Edit"
            }
            return false
        })

        mockDelegate.executedEffects.removeAll()
        controller.send(.ttsFinishedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))

        mockDelegate.executedEffects.removeAll()
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .awaitingPermission)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.resumeVAD),
            "readyTone terminado debe activar VAD para escuchar respuesta de permiso")
    }

    // MARK: - Processing Feedback Tests

    func testProcessingFeedbackStartsOnTranscriptionCompleted() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        mockDelegate.executedEffects.removeAll()

        controller.send(.transcriptionCompleted(text: "test"))

        XCTAssertTrue(mockDelegate.executedEffects.contains(.startProcessingFeedback),
            "transcriptionCompleted debe iniciar startProcessingFeedback")
    }

    func testProcessingFeedbackStopsOnTTSStarted() async throws {
        submitVoicePrompt()
        controller.send(.agentResponseReceived(text: "respuesta"))
        mockDelegate.executedEffects.removeAll()

        controller.send(.ttsStartedSpeaking)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopProcessingFeedback),
            "ttsStartedSpeaking debe producir stopProcessingFeedback")
    }

    func testProcessingFeedbackStopsOnAgentFinished() async throws {
        submitVoicePrompt()
        mockDelegate.executedEffects.removeAll()

        // No reply yet: it stays in waitingForAgent, as the reply can arrive after the end of
        // processing.
        controller.send(.agentProcessingFinished)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopProcessingFeedback),
            "agentProcessingFinished debe producir stopProcessingFeedback")
        XCTAssertEqual(controller.state, .waitingForAgent)
    }

    // MARK: - Cancel Flow Tests

    func testUserCancelledFromCapturing() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .capturing)

        let cancelled = controller.send(.userCancelled)
        XCTAssertTrue(cancelled)
        XCTAssertEqual(controller.state, .listeningReady)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))

        mockDelegate.executedEffects.removeAll()
        controller.send(.readyToneCompleted)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.resumeVAD))
    }

    func testUserCancelledFromWaitingForAgent() async throws {
        submitVoicePrompt()
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .waitingForAgent)

        let cancelled = controller.send(.userCancelled)
        XCTAssertTrue(cancelled)
        XCTAssertEqual(controller.state, .listeningReady)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopProcessingFeedback))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.cancelAgentOperation))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))
    }

    // MARK: - Transcription Error Tests

    func testTranscriptionFailed() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .transcribing)

        let failed = controller.send(.transcriptionFailed(error: "No se pudo transcribir"))
        XCTAssertTrue(failed)
        XCTAssertEqual(controller.state, .listeningReady)

        XCTAssertEqual(controller.context.lastError, "No se pudo transcribir")

        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .showError(let msg) = effect {
                return msg == "No se pudo transcribir"
            }
            return false
        })
    }

    // MARK: - Compacting Flow Tests

    func testCompactingStartedFromListeningReady() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        // Compacting empieza
        let compacting = controller.send(.agentCompactingStarted)
        XCTAssertTrue(compacting)
        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertTrue(controller.context.isCompacting)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.speakCompactingMessage))
    }

    func testCompactingFinishedFromWaitingForAgent() async throws {
        goToListeningReady()
        controller.send(.agentCompactingStarted)
        mockDelegate.executedEffects.removeAll()

        XCTAssertTrue(controller.context.isCompacting)

        let finished = controller.send(.agentCompactingFinished)
        XCTAssertTrue(finished)
        XCTAssertFalse(controller.context.isCompacting)
    }

    // MARK: - Session Ended Tests

    func testSessionEndedFromListeningReady() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        // The session ends (on a clear, for example): voice mode stays on.
        let ended = controller.send(.sessionEnded)
        XCTAssertTrue(ended)
        XCTAssertEqual(controller.state, .listeningReady)

        // Services go on; only the processing state is cleared.
        XCTAssertFalse(mockDelegate.executedEffects.contains(.stopAllServices))
    }

    func testSessionEndedFromWaitingForAgent() async throws {
        submitVoicePrompt()
        mockDelegate.executedEffects.removeAll()

        // The session ends while waiting for the reply ("continue with clear" in plan mode):
        // voice mode stays on for the new session.
        let ended = controller.send(.sessionEnded)
        XCTAssertTrue(ended)
        XCTAssertEqual(controller.state, .listeningReady)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopProcessingFeedback))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.configureVADNormal))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))
    }

    // MARK: - Muted State Response Tests

    func testAgentResponseWhileMicMuted() async throws {
        goToListeningReady()
        toggleMicMute() // Mute mic, stay in listeningReady
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .listeningReady)

        // The agent starts on a prompt typed in the terminal.
        controller.send(.agentProcessingStarted)
        XCTAssertEqual(controller.state, .waitingForAgent)

        let response = controller.send(.agentResponseReceived(text: "Respuesta"))
        XCTAssertTrue(response)

        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertTrue(appState.isMicMuted)
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .speakResponse(let text) = effect {
                return text == "Respuesta"
            }
            return false
        })

        mockDelegate.executedEffects.removeAll()
        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertTrue(appState.isMicMuted)
    }

    // MARK: - User Prompt Submitted Tests

    func testUserPromptSubmittedFromListeningReady() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        let submitted = controller.send(.userPromptSubmitted)
        XCTAssertTrue(submitted)
        XCTAssertEqual(controller.state, .waitingForAgent)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.markMessageSent))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.startProcessingFeedback))
    }

    func testUserPromptSubmittedFromInactiveIsIgnored() async throws {
        XCTAssertEqual(controller.state, .inactive)
        mockDelegate.executedEffects.removeAll()

        // A prompt typed while voice mode is off must not turn it on.
        let submitted = controller.send(.userPromptSubmitted)
        XCTAssertFalse(submitted, "userPromptSubmitted debe ser ignorado en estado inactive")
        XCTAssertEqual(controller.state, .inactive, "Estado debe permanecer inactive")

        XCTAssertTrue(mockDelegate.executedEffects.isEmpty,
            "No debe haber side effects cuando userPromptSubmitted es ignorado")
    }

    func testUserPromptSubmittedFromSpeaking() async throws {
        submitVoicePrompt()
        controller.send(.agentResponseReceived(text: "respuesta"))
        controller.send(.ttsStartedSpeaking)
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .speaking)

        let submitted = controller.send(.userPromptSubmitted)
        XCTAssertTrue(submitted)
        XCTAssertEqual(controller.state, .waitingForAgent)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopTTS))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.startProcessingFeedback))
    }

    // MARK: - Speaker Mute Tests

    func testSpeakerMuteToggle() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        XCTAssertFalse(appState.isSpeakerMuted)

        let muted = toggleSpeakerMute(true)
        XCTAssertTrue(muted)
        XCTAssertTrue(appState.isSpeakerMuted)

        XCTAssertEqual(controller.state, .listeningReady)

        toggleSpeakerMute(false)
        XCTAssertFalse(appState.isSpeakerMuted)
    }

    // MARK: - Tool Started Tests

    func testToolStartedPlaysToolTone() async throws {
        submitVoicePrompt()
        mockDelegate.executedEffects.removeAll()

        let toolStarted = controller.send(.toolStarted(tool: "Bash"))
        XCTAssertTrue(toolStarted)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.playToolTone))

        XCTAssertEqual(controller.state, .waitingForAgent)
    }

    // MARK: - Agent Processing From Listening Tests

    func testAgentProcessingStartedFromListeningReady() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        let processing = controller.send(.agentProcessingStarted)
        XCTAssertTrue(processing)
        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertTrue(controller.context.isAgentProcessing)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.markProcessingStarted))
        XCTAssertTrue(mockDelegate.executedEffects.contains(.startProcessingFeedback))
    }

    // MARK: - Permission from Awaiting Speech Tests

    func testSpeechStartedFromAwaitingPermission() async throws {
        goToAwaitingPermission(tool: "Bash")
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .awaitingPermission)

        let speechStarted = controller.send(.speechStarted)
        XCTAssertTrue(speechStarted)
        XCTAssertEqual(controller.state, .capturing)

        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopTTS))
    }

    // MARK: - Tool Started Clears lastAgentResponse Tests

    func testToolStartedClearsLastAgentResponse() async throws {
        submitVoicePrompt()

        controller.send(.agentResponseReceived(text: "Voy a leer el archivo"))
        XCTAssertNotNil(controller.context.lastAgentResponse)

        controller.send(.toolStarted(tool: "Read"))
        XCTAssertNil(controller.context.lastAgentResponse,
            "toolStarted debe limpiar lastAgentResponse para esperar respuesta final post-herramienta")
    }

    func testToolStartedClearsLastAgentResponseDuringSpeaking() async throws {
        submitVoicePrompt()
        controller.send(.agentResponseReceived(text: "respuesta intermedia"))
        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertNotNil(controller.context.lastAgentResponse)

        controller.send(.toolStarted(tool: "Bash"))
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertNil(controller.context.lastAgentResponse,
            "toolStarted durante speaking debe limpiar lastAgentResponse")
    }

    // MARK: - Race Condition: procEnd Timing Tests

    func testProcEndWithResponseGoesToListeningReady() async throws {
        submitVoicePrompt()

        controller.send(.agentResponseReceived(text: "resultado"))
        controller.send(.ttsStartedSpeaking)
        controller.send(.ttsFinishedSpeaking) // readyTone
        controller.send(.readyToneCompleted) // listeningReady
        XCTAssertEqual(controller.state, .listeningReady)

        // The end of processing arrives late: it only clears the processing flag.
        mockDelegate.executedEffects.removeAll()
        controller.send(.agentProcessingFinished)
        XCTAssertEqual(controller.state, .listeningReady)
    }

    func testProcEndAfterToolStartedStaysWaiting() async throws {
        // 1. The agent sends an intermediate text.
        // 2. A tool starts, which clears lastAgentResponse.
        // 3. The end of processing arrives with lastAgentResponse nil: it keeps waiting.
        // 4. The final reply arrives and is spoken.
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "haz algo"))

        // 1.
        controller.send(.agentResponseReceived(text: "Voy a hacerlo"))
        XCTAssertNotNil(controller.context.lastAgentResponse)

        // 2.
        controller.send(.toolStarted(tool: "Bash"))
        XCTAssertNil(controller.context.lastAgentResponse)

        // 3.
        mockDelegate.executedEffects.removeAll()
        controller.send(.agentProcessingFinished)
        XCTAssertEqual(controller.state, .waitingForAgent,
            "procEnd sin lastAgentResponse debe quedarse en waitingForAgent")

        // 4.
        controller.send(.agentResponseReceived(text: "Listo, archivo creado"))
        XCTAssertTrue(mockDelegate.executedEffects.contains { effect in
            if case .speakResponse(let text) = effect {
                return text == "Listo, archivo creado"
            }
            return false
        })
    }

    // MARK: - Held replies (the user has the floor)

    func testBackgroundTurnKeepsMicAndHoldsOnlyFinalReply() async throws {
        goToListeningReady()
        mockDelegate.executedEffects.removeAll()

        runBackgroundTurn(final: "Ha terminado el subagente de tests")

        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertFalse(mockDelegate.executedEffects.contains(.pauseVAD), "A background turn must not take the mic")
        XCTAssertFalse(mockDelegate.executedEffects.contains(.playToolTone))
        XCTAssertTrue(spokenTexts().isEmpty, "Nothing is read until the user is quiet")
        XCTAssertEqual(controller.context.heldResponses, ["Ha terminado el subagente de tests"])
        XCTAssertFalse(controller.context.isBackgroundTurn)
        XCTAssertFalse(controller.context.isAgentProcessing)
    }

    func testHeldRepliesAreReadInOrderWhenQuiet() async throws {
        goToListeningReady()
        runBackgroundTurn(final: "Primero")
        runBackgroundTurn(final: "Segundo")
        runBackgroundTurn(final: "Tercero")
        mockDelegate.executedEffects.removeAll()

        XCTAssertTrue(controller.send(.heldResponsesFlushDue))

        XCTAssertEqual(spokenTexts(), ["Primero", "Segundo", "Tercero"])
        XCTAssertEqual(mockDelegate.executedEffects.first, .pauseVAD)
        XCTAssertTrue(controller.context.heldResponses.isEmpty)

        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        mockDelegate.executedEffects.removeAll()
        controller.send(.ttsFinishedSpeaking)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.playReadyTone))
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .listeningReady)
    }

    func testFlushWithEmptyQueueIsIgnored() async throws {
        goToListeningReady()
        XCTAssertFalse(controller.send(.heldResponsesFlushDue))
    }

    func testFlushWhileCapturingIsIgnored() async throws {
        goToListeningReady()
        runBackgroundTurn(final: "Aviso")
        controller.send(.speechStarted)

        XCTAssertFalse(controller.send(.heldResponsesFlushDue))
        XCTAssertEqual(controller.state, .capturing)
        XCTAssertEqual(controller.context.heldResponses, ["Aviso"])
    }

    func testCaptureSurvivesRepliesPromptsAndTools() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        mockDelegate.executedEffects.removeAll()

        controller.send(.agentProcessingStarted)
        controller.send(.agentResponseReceived(text: "Respuesta mientras hablas"))
        controller.send(.userPromptSubmitted)
        XCTAssertFalse(controller.send(.toolStarted(tool: "Bash")))
        controller.send(.agentProcessingFinished)

        XCTAssertEqual(controller.state, .capturing)
        XCTAssertTrue(mockDelegate.executedEffects.isEmpty, "The capture must not be paused, spoken over or toned")
        XCTAssertEqual(controller.context.heldResponses, ["Respuesta mientras hablas"])
        XCTAssertFalse(controller.context.isAgentProcessing, "procEnd during capture must not leave a stale flag")

        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "mi mensaje"))
        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertTrue(controller.context.heldResponses.isEmpty, "The sent message supersedes the held replies")
    }

    func testBackgroundTurnInterruptedByUserMessageDropsItsLatestReply() async throws {
        goToListeningReady()
        controller.send(.backgroundTurnStarted)
        controller.send(.agentProcessingStarted)
        controller.send(.speechStarted)
        controller.send(.agentResponseReceived(text: "Parcial"))
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "otra cosa"))

        XCTAssertFalse(controller.context.isBackgroundTurn)
        XCTAssertNil(controller.context.backgroundTurnResponse)
        XCTAssertTrue(controller.context.heldResponses.isEmpty)
    }

    func testSuspendedControllerHoldsNothingAndReturnReadsNoQueue() async throws {
        // The user is in another session: background turns of this one must
        // not fill the queue, or on return the auto-read and the drain both
        // read the same reply.
        goToListeningReady()
        controller.send(.sessionSuspended)

        runBackgroundTurn(final: "Primero")
        runBackgroundTurn(final: "Segundo")
        XCTAssertTrue(controller.context.heldResponses.isEmpty)
        XCTAssertFalse(controller.context.isBackgroundTurn)

        controller.send(.sessionResumed)
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertTrue(controller.context.heldResponses.isEmpty)
        XCTAssertFalse(controller.send(.heldResponsesFlushDue), "Nothing is left for the drain after returning")
    }

    func testSuspendedListeningReadyDoesNotHoldStrayReplies() async throws {
        goToListeningReady()
        controller.send(.sessionSuspended)

        controller.send(.agentResponseReceived(text: "Respuesta suelta"))

        XCTAssertTrue(controller.context.heldResponses.isEmpty)
        XCTAssertEqual(controller.context.lastAgentResponse, "Respuesta suelta")
    }

    func testSentDictationDropsStaleHeldRepliesBeforeTheNewAnswer() async throws {
        goToListeningReady()
        runBackgroundTurn(final: "Aviso viejo")
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "nueva pregunta"))
        XCTAssertTrue(controller.context.heldResponses.isEmpty)

        mockDelegate.executedEffects.removeAll()
        controller.send(.agentResponseReceived(text: "Respuesta nueva"))
        controller.send(.ttsStartedSpeaking)
        controller.send(.agentProcessingFinished)
        controller.send(.ttsFinishedSpeaking)
        controller.send(.readyToneCompleted)

        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertFalse(controller.send(.heldResponsesFlushDue), "The old reply must not be read after the new answer")
        XCTAssertEqual(spokenTexts(), ["Respuesta nueva"])
    }

    func testSubmittedPromptDropsHeldReplies() async throws {
        goToListeningReady()
        runBackgroundTurn(final: "Aviso")
        controller.send(.backgroundTurnStarted)

        controller.send(.userPromptSubmitted)

        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertTrue(controller.context.heldResponses.isEmpty)
        XCTAssertFalse(controller.context.isBackgroundTurn)
    }

    func testBackgroundTurnThroughPermissionNeverQueuesItsReply() async throws {
        goToListeningReady()
        controller.send(.backgroundTurnStarted)
        controller.send(.agentProcessingStarted)
        controller.send(.agentResponseReceived(text: "A"))
        XCTAssertEqual(controller.context.backgroundTurnResponse, "A")

        controller.send(.agentRequestedPermission(tool: "Bash", message: nil, allowAlways: true))
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertFalse(controller.context.isBackgroundTurn, "Asking the user makes it a foreground turn")
        XCTAssertNil(controller.context.backgroundTurnResponse)

        controller.send(.ttsFinishedSpeaking)
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .awaitingPermission)
        controller.send(.userRespondedPermission(granted: true, always: false, requestId: nil))
        XCTAssertEqual(controller.state, .waitingForAgent)

        mockDelegate.executedEffects.removeAll()
        controller.send(.agentResponseReceived(text: "B"))
        controller.send(.ttsStartedSpeaking)
        controller.send(.agentProcessingFinished)
        controller.send(.ttsFinishedSpeaking)
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertEqual(spokenTexts(), ["B"])
        XCTAssertTrue(controller.context.heldResponses.isEmpty)
        XCTAssertFalse(controller.send(.heldResponsesFlushDue))

        // The next turn the user opens is not mistaken for a background one.
        controller.send(.agentProcessingStarted)
        XCTAssertEqual(controller.state, .waitingForAgent)
        controller.send(.userPromptSubmitted)
        XCTAssertTrue(controller.context.heldResponses.isEmpty, "A is never queued later")
    }

    func testBackgroundTurnIsDroppedWhenItsPermissionIsAnsweredFromTheTerminal() async throws {
        goToListeningReady()
        controller.send(.backgroundTurnStarted)
        controller.send(.agentProcessingStarted)
        controller.send(.agentResponseReceived(text: "A"))
        appState.isSpeakerMuted = true
        controller.send(.agentRequestedPermission(tool: "Bash", message: nil, allowAlways: true))
        XCTAssertEqual(controller.state, .awaitingPermission)

        // Denied from the terminal: the turn ends without its reply queued.
        controller.send(.agentProcessingFinished)
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertTrue(controller.context.heldResponses.isEmpty)
        XCTAssertFalse(controller.context.isBackgroundTurn)
    }

    func testMutingSpeakerWhileReadingDuringBackgroundTurnKeepsTheFloor() async throws {
        goToListeningReady()
        runBackgroundTurn(final: "Aviso")
        controller.send(.backgroundTurnStarted)
        controller.send(.agentProcessingStarted)
        controller.send(.heldResponsesFlushDue)
        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)

        toggleSpeakerMute(true)

        XCTAssertEqual(controller.state, .listeningReady, "A background turn never takes the mic")
        XCTAssertTrue(controller.context.isBackgroundTurn)
    }

    func testFlushWithSpeakerMutedDropsQueueSilently() async throws {
        goToListeningReady()
        runBackgroundTurn(final: "Aviso")
        appState.isSpeakerMuted = true
        mockDelegate.executedEffects.removeAll()

        XCTAssertTrue(controller.send(.heldResponsesFlushDue))
        XCTAssertTrue(spokenTexts().isEmpty)
        XCTAssertTrue(controller.context.heldResponses.isEmpty)
    }

    func testLeavingSessionDropsHeldReplies() async throws {
        goToListeningReady()
        runBackgroundTurn(final: "Aviso")
        controller.send(.backgroundTurnStarted)

        controller.send(.sessionSuspended)

        XCTAssertTrue(controller.context.heldResponses.isEmpty)
        XCTAssertFalse(controller.context.isBackgroundTurn)
    }

    func testHeldQueueHasASafetyCap() async throws {
        goToListeningReady()
        for index in 0..<(VoiceContext.maxHeldResponses + 5) {
            runBackgroundTurn(final: "Aviso \(index)")
        }
        XCTAssertEqual(controller.context.heldResponses.count, VoiceContext.maxHeldResponses)
        XCTAssertEqual(controller.context.heldResponses.first, "Aviso 5")
    }

    func testUserTurnStillTakesTheMic() async throws {
        // The user opened this turn (no backgroundTurnStarted).
        goToListeningReady()
        controller.send(.agentProcessingStarted)
        XCTAssertEqual(controller.state, .waitingForAgent)
    }

    // MARK: - Mic Mute Toggle From Various States Tests

    func testMuteToggleFromSpeaking() async throws {
        submitVoicePrompt()
        controller.send(.agentResponseReceived(text: "respuesta"))
        controller.send(.ttsStartedSpeaking)
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .speaking)

        toggleMicMute()
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertFalse(mockDelegate.executedEffects.contains(.stopTTS),
            "Mute no debe detener TTS")

        toggleMicMute()
        XCTAssertEqual(controller.state, .speaking)
    }

    func testMuteToggleFromWaitingForAgent() async throws {
        submitVoicePrompt()
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .waitingForAgent)

        toggleMicMute()
        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertTrue(mockDelegate.executedEffects.isEmpty,
            "Mute en waitingForAgent no debe producir side effects")

        toggleMicMute()
        XCTAssertEqual(controller.state, .waitingForAgent)
    }

    func testMuteToggleFromAwaitingPermission() async throws {
        goToAwaitingPermission(tool: "Bash")
        mockDelegate.executedEffects.removeAll()

        XCTAssertEqual(controller.state, .awaitingPermission)

        // Mute - pausa VAD (no queremos detectar voz)
        toggleMicMute()
        XCTAssertEqual(controller.state, .awaitingPermission)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.pauseVAD))

        // Starts the capture if needed and then resumes the VAD, in that order.
        mockDelegate.executedEffects.removeAll()
        toggleMicMute()
        XCTAssertEqual(controller.state, .awaitingPermission)
        XCTAssertEqual(mockDelegate.executedEffects, [.startVAD, .resumeVAD])
    }

    // MARK: - Cancelled turns

    // A turn cancelled with a reply about to be read leaves the next one waiting for no TTS
    func testCancelledTurnWithReplyAboutToBeReadLeavesNextTurnWaitingForNoTTS() async throws {
        goToListeningReady()
        controller.send(.agentProcessingStarted)
        XCTAssertEqual(controller.state, .waitingForAgent)
        controller.send(.agentResponseReceived(text: "Respuesta"))
        XCTAssertTrue(controller.context.isAwaitingTTSStart)
        XCTAssertTrue(controller.send(.userCancelled))
        XCTAssertEqual(controller.state, .listeningReady)

        // With the speaker muted, the next turn ends when the agent does.
        toggleSpeakerMute(true)
        controller.send(.agentProcessingStarted)
        XCTAssertFalse(controller.context.isAwaitingTTSStart)
        controller.send(.agentResponseReceived(text: "Otra"))
        controller.send(.agentProcessingFinished)
        XCTAssertEqual(controller.state, .listeningReady)
    }

    func testADiscardedSpeechListensAgainInSilence() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        mockDelegate.executedEffects.removeAll()
        XCTAssertTrue(controller.send(.speechDiscarded))
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertEqual(mockDelegate.executedEffects, [])
        XCTAssertFalse(controller.send(.speechDiscarded), "Only capturing waits for it")
    }

    func testADiscardedAnswerToAPermissionListensForItAgain() async throws {
        XCTAssertTrue(goToAwaitingPermission(tool: "Bash"))
        controller.send(.speechStarted)
        XCTAssertEqual(controller.state, .capturing)
        mockDelegate.executedEffects.removeAll()
        XCTAssertTrue(controller.send(.speechDiscarded))
        XCTAssertEqual(controller.state, .awaitingPermission)
        XCTAssertEqual(mockDelegate.executedEffects, [])
    }

    func testADiscardedDictationReadsThePermissionItHeldBack() async throws {
        goToListeningReady()
        controller.send(.speechStarted)
        controller.send(.agentRequestedPermission(tool: "Bash", message: nil, allowAlways: true))
        XCTAssertEqual(controller.state, .capturing)
        mockDelegate.executedEffects.removeAll()
        XCTAssertTrue(controller.send(.speechDiscarded))
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertEqual(mockDelegate.executedEffects,
                       [.pauseVAD, .configureVADForPermission, .speakPermissionPrompt(tool: "Bash", allowAlways: true)])
    }

    // A prompt typed after a turn cancelled with a reply about to be read waits for no TTS
    func testPromptTypedAfterCancelledTurnWithReplyAboutToBeReadWaitsForNoTTS() async throws {
        goToListeningReady()
        controller.send(.agentProcessingStarted)
        controller.send(.agentResponseReceived(text: "Respuesta"))
        XCTAssertTrue(controller.send(.userCancelled))

        toggleSpeakerMute(true)
        controller.send(.userPromptSubmitted)
        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertFalse(controller.context.isAwaitingTTSStart)
        controller.send(.agentResponseReceived(text: "Otra"))
        controller.send(.agentProcessingFinished)
        XCTAssertEqual(controller.state, .listeningReady)
    }

    func testEveryTurnStartClearsAwaitingTTSStart() async throws {
        let stale = VoiceContext().withAwaitingTTSStart(true).withAgentResponse("Vieja")
        let starts: [(VoiceConversationState, VoiceConversationEvent)] = [
            (.listeningReady, .agentProcessingStarted),
            (.awaitingPermission, .agentProcessingStarted),
            (.awaitingPermission, .userPromptSubmitted),
            (.transcribing, .transcriptionCompleted(text: "hola")),
            (.listeningReady, .userPromptSubmitted),
            (.speaking, .userPromptSubmitted),
            (.waitingForAgent, .userPromptSubmitted),
        ]
        for (state, event) in starts {
            let result = VoiceTransitionTable.transition(
                from: state, on: event, context: stale, session: nil,
                isMicMuted: false, isSpeakerMuted: true
            )
            let context = result?.contextUpdate?(stale)
            XCTAssertEqual(result?.newState, .waitingForAgent, "\(state) + \(event)")
            XCTAssertEqual(context?.isAwaitingTTSStart, false, "\(state) + \(event)")
            XCTAssertEqual(context?.isAgentProcessing, true, "\(state) + \(event)")
            XCTAssertNil(context?.lastAgentResponse, "\(state) + \(event)")
        }
    }

    func testDeactivateFromErrorStopsAllServices() async throws {
        controller.send(.userActivatedVoice)
        controller.send(.initializationFailed(error: "No microphone"))
        XCTAssertEqual(controller.state, .error)
        mockDelegate.executedEffects.removeAll()

        XCTAssertTrue(controller.send(.userDeactivatedVoice))
        XCTAssertEqual(controller.state, .inactive)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.stopAllServices))
    }

    func testActivateAfterSuspendWhileInitializingClearsSuspended() async throws {
        controller.send(.userActivatedVoice)
        XCTAssertEqual(controller.state, .initializing)
        controller.send(.sessionSuspended)
        XCTAssertEqual(controller.state, .inactive)
        XCTAssertTrue(controller.context.isSuspended)
        mockDelegate.executedEffects.removeAll()

        XCTAssertTrue(controller.send(.userActivatedVoice))
        XCTAssertEqual(controller.state, .initializing)
        XCTAssertFalse(controller.context.isSuspended)
        XCTAssertTrue(mockDelegate.executedEffects.contains(.initializeServices))
    }

    func testMutePersistsThroughStateTransitions() async throws {
        goToListeningReady()

        toggleMicMute()

        controller.send(.agentProcessingStarted)
        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertTrue(appState.isMicMuted, "Mic mute debe persistir en waitingForAgent")

        controller.send(.agentResponseReceived(text: "respuesta"))
        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertTrue(appState.isMicMuted, "Mic mute debe persistir en speaking")

        controller.send(.ttsFinishedSpeaking)
        controller.send(.readyToneCompleted)
        XCTAssertEqual(controller.state, .listeningReady)
        XCTAssertTrue(appState.isMicMuted, "Mic mute debe persistir tras volver a listeningReady")
    }
}

// MARK: - Mock Delegate

@MainActor
final class MockVoiceConversationDelegate: VoiceConversationDelegate {
    var transitions: [(from: VoiceConversationState, to: VoiceConversationState, event: VoiceConversationEvent)] = []
    var executedEffects: [VoiceSideEffect] = []
    var errors: [String] = []

    func voiceController(
        _ controller: VoiceConversationController,
        didTransitionFrom oldState: VoiceConversationState,
        to newState: VoiceConversationState,
        on event: VoiceConversationEvent
    ) {
        transitions.append((from: oldState, to: newState, event: event))
    }

    func voiceController(
        _ controller: VoiceConversationController,
        didEncounterError error: String
    ) {
        errors.append(error)
    }

    func voiceController(
        _ controller: VoiceConversationController,
        execute effect: VoiceSideEffect
    ) {
        executedEffects.append(effect)
    }
}

// MARK: - Helper Extension

extension Array where Element == VoiceSideEffect {
    func contains(_ predicate: (VoiceSideEffect) -> Bool) -> Bool {
        for element in self {
            if predicate(element) {
                return true
            }
        }
        return false
    }
}
