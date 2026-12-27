// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tests that verify ActionDispatcher and the processing of events/actions. The turn state of a
// session (working, compacting, pending permission) is the engine's and reaches the snapshot
// through `SessionSnapshot.applyTurnState`; these tests cover what the dispatcher itself does with
// each event.

import Testing
import SwiftUI
import Foundation
import Combine
import struct KoeWire.PendingPermission
import struct KoeWire.TextType
@testable import KoeCode

// MARK: - Mock Services

@MainActor
final class MockTTSService: TTSServiceProtocol {
    var isSpeaking: Bool = false
    var isSpeakingPublisher: AnyPublisher<Bool, Never> {
        Just(isSpeaking).eraseToAnyPublisher()
    }

    private(set) var spokenTexts: [String] = []
    var speakCalled: String?
    var stopCalled = false

    func speak(_ text: String) {
        spokenTexts.append(text)
        speakCalled = text
        isSpeaking = true
    }

    func stop() {
        stopCalled = true
        isSpeaking = false
    }
}

/// Records the tones and holds the closing tone's completion until the test ends it.
@MainActor
final class FeedbackSoundsDouble: FeedbackSoundsProtocol {
    private(set) var closedTones = 0
    private var onClosedToneEnd: (() -> Void)?

    func playToolTone() {}

    func playListeningClosedTone(completion: @escaping () -> Void) {
        closedTones += 1
        onClosedToneEnd = completion
    }

    func endClosedTone() {
        onClosedToneEnd?()
        onClosedToneEnd = nil
    }
}

// MARK: - Tests

@Suite("ActionDispatcher Tests")
@MainActor
struct ActionDispatcherTests {

    // MARK: - Helper

    private func createDispatcher() -> (ActionDispatcher, AppState) {
        let state = AppState()
        let dispatcher = ActionDispatcher(state: state)
        return (dispatcher, state)
    }

    /// A dispatcher with a session already connected.
    private func createConnectedSession() -> (ActionDispatcher, AppState, UUID) {
        let (dispatcher, state) = createDispatcher()
        let sessionId = UUID()

        var snapshot = SessionSnapshot(id: sessionId)
        snapshot.agentSessionId = "agent-123"
        state.upsertSession(snapshot)
        state.activeSessionId = sessionId

        dispatcher.processEvent(.sessionStarting(sessionId: sessionId))
        let info = AgentStartInfo(agentSessionId: "agent-123")
        dispatcher.processEvent(.agentSessionStarted(sessionId: sessionId, info: info))

        return (dispatcher, state, sessionId)
    }

    // MARK: - Voice mode closed by the agent

    @Test("endVoiceModeByAgent plays the closing tone and answers true only with voice on in that session")
    func endVoiceModeByAgent() {
        let (dispatcher, state, sessionId) = createConnectedSession()
        let sounds = FeedbackSoundsDouble()
        dispatcher.feedbackSounds = sounds

        // Voice off: nothing to close.
        #expect(dispatcher.endVoiceModeByAgent(session: sessionId) == false)
        // Voice on, in another session than the one whose agent asks.
        state.voiceFSMState = .listeningReady
        #expect(dispatcher.endVoiceModeByAgent(session: UUID()) == false)
        #expect(sounds.closedTones == 0)
        #expect(state.messages(for: sessionId).isEmpty, "the chat's line is the engine's")

        #expect(dispatcher.endVoiceModeByAgent(session: sessionId) == true)
        #expect(sounds.closedTones == 1)
        sounds.endClosedTone()
        #expect(state.messages(for: sessionId).isEmpty)
    }

    @Test("statusLine adds the engine's line once, under its chat item's id")
    func statusLineOfTheEngine() {
        let (dispatcher, state, sessionId) = createConnectedSession()
        let line = "El agente ha cerrado el modo voz: hablabas con otra persona"
        let event = AppEvent(sessionId: sessionId, type: .statusLine(text: line, id: "item-1"))
        dispatcher.processEvent(event)
        dispatcher.processEvent(event)
        let shown = state.messages(for: sessionId).filter { $0.type == .info }
        #expect(shown.map(\.text) == [line])
        #expect(shown.map(\.id) == ["item-1"])
    }

    // MARK: - Event Processing: Permissions

    @Test("permissionRequested abre la tarjeta del permiso")
    func permissionRequested() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))

        // Act
        let permission = PermissionInfo(requestId: "r-1", tool: "Bash", message: "¿Ejecutar comando?")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: permission))

        // Assert
        #expect(state.sessions[sessionId]?.isWaitingPermission == true)
        #expect(state.sessions[sessionId]?.pendingPermissionTool == "Bash")
        #expect(state.sessions[sessionId]?.pendingPermissionMessage == "¿Ejecutar comando?")
    }

    @Test("permissionResponded cierra la tarjeta del permiso")
    func permissionResponded() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let permission = PermissionInfo(requestId: "r-1", tool: "Bash", message: "¿Ejecutar?")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: permission))
        #expect(state.sessions[sessionId]?.isWaitingPermission == true)

        // Act
        dispatcher.processEvent(.permissionResponded(sessionId: sessionId, requestId: "r-1", granted: true, always: false))

        // Assert
        #expect(state.sessions[sessionId]?.isWaitingPermission == false)
        #expect(state.sessions[sessionId]?.pendingPermissionTool == nil)
    }

    // MARK: - Event Processing: Sessions

    @Test("agentSessionStarted asocia y marca sesión como ready")
    func agentSessionStarted() {
        let (dispatcher, state) = createDispatcher()
        let sessionId = UUID()

        var snapshot = SessionSnapshot(id: sessionId)
        state.upsertSession(snapshot)
        state.activeSessionId = sessionId

        state.updateSession(sessionId) { $0.isSessionStarting = true }

        // Act
        let info = AgentStartInfo(agentSessionId: "agent-123", source: "cli", model: "opus", transcriptPath: "/path")
        dispatcher.processEvent(.agentSessionStarted(sessionId: sessionId, info: info))

        #expect(state.sessions[sessionId]?.agentSessionId == "agent-123")
        #expect(state.sessions[sessionId]?.isSessionReady == true)
        #expect(state.sessions[sessionId]?.isSessionStarting == false)
    }

    @Test("agentSessionEnded marca sesión como no ready")
    func agentSessionEnded() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.agentSessionEnded(sessionId: sessionId, reason: "user_exit"))

        // Assert
        #expect(state.sessions[sessionId]?.isSessionReady == false)
        #expect(state.sessions[sessionId]?.isProcessing == false)
    }

    @Test("sessionClosed marca la sesión como cerrada")
    func sessionClosed() {
        let (dispatcher, state, sessionId) = createConnectedSession()
        #expect(state.sessions.count == 1)

        // Act
        dispatcher.processEvent(.sessionClosed(sessionId: sessionId))

        // The session is not removed, only marked as closed.
        #expect(state.sessions.count == 1)
        #expect(state.sessions[sessionId]?.isRunning == false)
        #expect(state.sessions[sessionId]?.isSessionReady == false)
        #expect(state.sessions[sessionId]?.isProcessing == false)
    }

    // MARK: - Event Processing: Compacting

    @Test("compactingStarted marca sesión como compacting")
    func compactingStarted() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))

        // Act
        dispatcher.processEvent(.compactingStarted(sessionId: sessionId))

        // Assert
        #expect(state.sessions[sessionId]?.isCompacting == true)
    }

    @Test("compactingFinished limpia estado de compacting")
    func compactingFinished() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        // Setup
        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        dispatcher.processEvent(.compactingStarted(sessionId: sessionId))
        #expect(state.sessions[sessionId]?.isCompacting == true)

        // Act
        dispatcher.processEvent(.compactingFinished(sessionId: sessionId))

        // Assert
        #expect(state.sessions[sessionId]?.isCompacting == false)
    }

    // MARK: - Event Processing: Subagents

    @Test("subagentFinished elimina subagent")
    func subagentFinished() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        state.updateSession(sessionId) { snapshot in
            snapshot.activeSubagentIds = ["subagent-1", "subagent-2"]
        }

        dispatcher.processEvent(.subagentFinished(sessionId: sessionId, subagentId: "subagent-1"))

        #expect(state.sessions[sessionId]?.activeSubagentIds.contains("subagent-1") == false)
        #expect(state.sessions[sessionId]?.activeSubagentIds.contains("subagent-2") == true)
    }

    @Test("agentSessionEnded vacía los subagentes (su SubagentStop ya no llegará)")
    func agentSessionEndedClearsSubagents() {
        let (dispatcher, state, sessionId) = createConnectedSession()
        state.updateSession(sessionId) { snapshot in
            snapshot.activeSubagentIds = ["subagent-1"]
        }

        dispatcher.processEvent(.agentSessionEnded(sessionId: sessionId, reason: nil))

        #expect(state.sessions[sessionId]?.activeSubagentIds.isEmpty == true)
    }

    // MARK: - Event Publisher

    @Test("processEvent emite evento a publisher")
    func eventPublisher() async {
        let (dispatcher, _) = createDispatcher()

        var receivedEvent: AppEvent?
        let cancellable = dispatcher.eventPublisher.sink { event in
            receivedEvent = event
        }

        dispatcher.processEvent(.status(message: "Test"))

        // Allow async delivery
        try? await Task.sleep(nanoseconds: 10_000_000)

        #expect(receivedEvent == .status(message: "Test"))
        cancellable.cancel()
    }

    // MARK: - Action Dispatch: Permissions

    @Test("dispatch respondPermission actualiza estado")
    func dispatchRespondPermission() {
        let (dispatcher, state) = createDispatcher()
        let sessionId = UUID()
        var snapshot = SessionSnapshot(id: sessionId)
        snapshot.isWaitingPermission = true
        snapshot.pendingPermissionRequestId = "r-1"
        snapshot.pendingPermissionTool = "Bash"
        state.upsertSession(snapshot)

        dispatcher.pressPermission(in: sessionId, granted: true, always: false)

        #expect(state.sessions[sessionId]?.isWaitingPermission == false)
        #expect(state.sessions[sessionId]?.pendingPermissionTool == nil)
    }

    // MARK: - Callbacks

    @Test("dispatch sendPrompt llama callback")
    func dispatchSendPromptCallback() {
        let (dispatcher, _) = createDispatcher()
        let sessionId = UUID()
        var callbackCalled = false
        var receivedSessionId: UUID?
        var receivedText: String?

        dispatcher.onSendPrompt = { id, text, _ in
            callbackCalled = true
            receivedSessionId = id
            receivedText = text
        }

        dispatcher.dispatch(.sendPrompt(sessionId: sessionId, text: "Hello", isVoice: false))

        #expect(callbackCalled == true)
        #expect(receivedSessionId == sessionId)
        #expect(receivedText == "Hello")
    }

    // MARK: - Action Dispatch: Cancel Execution

    @Test("dispatch cancelExecution llama callback; el turno acaba cuando lo dice el motor")
    func dispatchCancelExecution() {
        let (dispatcher, state, sessionId) = createConnectedSession()
        var cancelledSessionId: UUID?
        var bells: [UUID] = []
        dispatcher.onCancelExecution = { id in cancelledSessionId = id }
        dispatcher.onBackgroundSessionFinished = { bells.append($0) }
        dispatcher.processEvent(.processingStarted(sessionId: sessionId))

        dispatcher.dispatch(.cancelExecution(sessionId: sessionId))
        #expect(cancelledSessionId == sessionId)

        // The engine's idle after the cancel, on the session the user is looking at: no bell.
        dispatcher.processEvent(.processingFinished(sessionId: sessionId))
        #expect(bells.isEmpty)
        #expect(state.sessions[sessionId]?.agentFinishedWhileAway == false)
    }

    // MARK: - Turn ends

    @Test("Una sesión en segundo plano que acaba su turno suena y marca el aviso; la activa no")
    func backgroundTurnEnd() {
        let (dispatcher, state, active) = createConnectedSession()
        let away = UUID()
        state.upsertSession(SessionSnapshot(id: away))
        var bells: [UUID] = []
        dispatcher.onBackgroundSessionFinished = { bells.append($0) }

        for id in [active, away] {
            dispatcher.processEvent(.processingStarted(sessionId: id))
            dispatcher.processEvent(.processingFinished(sessionId: id))
        }

        #expect(bells == [away])
        #expect(state.sessions[away]?.agentFinishedWhileAway == true)
        #expect(state.sessions[active]?.agentFinishedWhileAway == false)
    }

    @Test("The active session has the bell when it finishes with the iPhone's list over it, without the tone")
    func activeTurnEndBehindTheList() {
        let (dispatcher, state, active) = createConnectedSession()
        var tones = 0
        dispatcher.onBackgroundSessionFinished = { _ in tones += 1 }
        dispatcher.showsActiveSession = { false }

        dispatcher.processEvent(.processingStarted(sessionId: active))
        dispatcher.processEvent(.processingFinished(sessionId: active))

        #expect(state.sessions[active]?.agentFinishedWhileAway == true)
        #expect(tones == 0)
    }

    @Test("Un permiso en una sesión en segundo plano suena una vez, no por cada permiso en cola")
    func backgroundPermissionRings() {
        let (dispatcher, state, _) = createConnectedSession()
        let away = UUID()
        state.upsertSession(SessionSnapshot(id: away))
        var bells = 0
        dispatcher.onBackgroundSessionFinished = { _ in bells += 1 }

        dispatcher.processEvent(.processingStarted(sessionId: away))
        dispatcher.processEvent(.permissionRequested(sessionId: away, permission: PermissionInfo(requestId: "r-1", tool: "Bash", message: "a")))
        dispatcher.processEvent(.permissionRequested(sessionId: away, permission: PermissionInfo(requestId: "r-2", tool: "Edit", message: "b")))

        #expect(bells == 1)
        #expect(state.sessions[away]?.agentFinishedWhileAway == false)
    }

    @Test("Una pregunta que el motor da antes a Koe no avisa hasta que pasa al usuario, y entonces una vez")
    func questionHeldForKoeCuesOnlyWhenHandedToTheUser() {
        let (dispatcher, state) = createDispatcher()
        let away = UUID()
        state.upsertSession(SessionSnapshot(id: away))
        var bells = 0
        dispatcher.onBackgroundSessionFinished = { _ in bells += 1 }

        let held = PermissionInfo(requestId: "r-t1", tool: "AskUserQuestion", toolUseId: "t1", message: "Which one?",
                                  route: PermissionInfo.koeRoute, routedAt: 1)
        dispatcher.processEvent(.processingStarted(sessionId: away))
        dispatcher.processEvent(.permissionRequested(sessionId: away, permission: held))
        #expect(bells == 0)
        #expect(state.sessions[away]?.agentFinishedWhileAway != true)

        let handed = PermissionInfo(requestId: "r-t1", tool: "AskUserQuestion", toolUseId: "t1", message: "Which one?",
                                    route: "user", routedAt: 2, koeNote: "Your call")
        dispatcher.processEvent(AppEvent(sessionId: away, type: .permissionRouteChanged(permission: handed, wasHeldForKoe: true)))
        #expect(bells == 1)
        #expect(state.sessions[away]?.agentFinishedWhileAway == false)

        let noted = PermissionInfo(requestId: "r-t1", tool: "AskUserQuestion", toolUseId: "t1", message: "Which one?",
                                   route: "user", routedAt: 2, koeNote: "Your call, B looks safer")
        dispatcher.processEvent(AppEvent(sessionId: away, type: .permissionRouteChanged(permission: noted, wasHeldForKoe: false)))
        #expect(bells == 1)
    }

    @Test("El cambio de ruta de Koe al usuario no avisa en la sesión que se mira")
    func routeChangeOnTheActiveSessionGivesNoEdge() {
        let edges = TurnEndEdges()
        let id = UUID()
        let held = PermissionInfo(requestId: "r-1", tool: "Bash", message: "rm", route: PermissionInfo.koeRoute)
        let handed = PermissionInfo(requestId: "r-1", tool: "Bash", message: "rm", route: "user")
        #expect(edges.edges(for: .permissionRequested(sessionId: id, permission: held), isActiveSession: false).isEmpty)
        #expect(edges.edges(for: AppEvent(sessionId: id, type: .permissionRouteChanged(permission: handed, wasHeldForKoe: true)),
                            isActiveSession: true).isEmpty)
        #expect(edges.edges(for: .permissionRequested(sessionId: id, permission: handed), isActiveSession: false) == [.asksAway])
    }

    @Test("El fin de turno solo marca la sesión que no se mira")
    func turnEndOnlyCuesAway() {
        let edges = TurnEndEdges()
        let id = UUID()
        #expect(edges.edges(for: .processingStarted(sessionId: id), isActiveSession: false).isEmpty)
        #expect(edges.edges(for: .userCancelled(sessionId: id), isActiveSession: false).isEmpty)
        #expect(edges.edges(for: .processingFinished(sessionId: id), isActiveSession: true).isEmpty)
        #expect(edges.edges(for: .processingFinished(sessionId: id), isActiveSession: false) == [.finishedAway])
    }

    // MARK: - AskUserQuestion

    private func makeAskUserQuestionData(questionCount: Int = 1) -> AskUserQuestionData {
        let questions = (0..<questionCount).map { i in
            AskUserQuestionItem(
                question: "Question \(i + 1)?",
                header: "Header \(i + 1)",
                options: [
                    AskUserQuestionOption(label: "Option A", description: "Desc A"),
                    AskUserQuestionOption(label: "Option B", description: "Desc B"),
                    AskUserQuestionOption(label: "Option C", description: "Desc C"),
                ]
            )
        }
        return AskUserQuestionData(questions: questions)
    }

    @Test("permissionRequested con AskUserQuestion establece pendingAskUserQuestion")
    func permissionRequestedWithAskUserQuestion() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))

        let askData = makeAskUserQuestionData(questionCount: 2)
        let permission = PermissionInfo(
            requestId: "r-1", tool: "AskUserQuestion",
            message: "Question 1?",
            askUserQuestion: askData
        )
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: permission))

        #expect(state.sessions[sessionId]?.isWaitingPermission == true)
        #expect(state.sessions[sessionId]?.pendingPermissionTool == "AskUserQuestion")
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion != nil)
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion?.questions.count == 2)
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion?.currentIndex == 0)
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion?.answers.isEmpty == true)
    }

    @Test("answerAskUserQuestion actualiza estado: appends answer y avanza currentIndex")
    func answerAskUserQuestionUpdatesState() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let askData = makeAskUserQuestionData(questionCount: 2)
        let permission = PermissionInfo(requestId: "r-1", tool: "AskUserQuestion", message: "Q1?", askUserQuestion: askData)
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: permission))

        dispatcher.pressQuestionOption(1, in: sessionId)

        let data = state.sessions[sessionId]?.pendingAskUserQuestion
        #expect(data?.answers == [1])
        #expect(data?.currentIndex == 1)
        #expect(data?.isComplete == false)
        // Questions are left, so it still waits.
        #expect(state.sessions[sessionId]?.isWaitingPermission == true)
    }

    @Test("answerAskUserQuestion llama callback con parámetros correctos")
    func answerAskUserQuestionCallsCallback() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        // Setup
        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let askData = makeAskUserQuestionData(questionCount: 2)
        let permission = PermissionInfo(requestId: "r-1", tool: "AskUserQuestion", message: "Q?", askUserQuestion: askData)
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: permission))

        var callbackCalls: [(UUID, Int, Int)] = []
        dispatcher.onAnswerAskUserQuestion = { sid, part, option in
            callbackCalls.append((sid, part, option))
        }

        dispatcher.pressQuestionOption(0, in: sessionId)

        #expect(callbackCalls.count == 1)
        #expect(callbackCalls[0].0 == sessionId)
        #expect(callbackCalls[0].1 == 0, "part")
        #expect(callbackCalls[0].2 == 0, "option")

        dispatcher.pressQuestionOption(2, in: sessionId)

        #expect(callbackCalls.count == 2)
        #expect(callbackCalls[1].1 == 1, "part")
        #expect(callbackCalls[1].2 == 2, "option")
    }

    @Test("answerAskUserQuestion NO limpia isWaitingPermission - lo hace sendPermissionResponse/respondPermission")
    func answerAskUserQuestionDoesNotCleanUpWhenComplete() {
        let (dispatcher, state) = createDispatcher()
        let sessionId = UUID()

        let askData = makeAskUserQuestionData(questionCount: 2)
        var snapshot = SessionSnapshot(id: sessionId)
        snapshot.isWaitingPermission = true
        snapshot.pendingPermissionRequestId = "r-1"
        snapshot.pendingPermissionTool = "AskUserQuestion"
        snapshot.pendingPermissionMessage = "Q?"
        snapshot.pendingAskUserQuestion = askData
        state.upsertSession(snapshot)

        #expect(askData.questions.count == 2)

        var callbackCount = 0
        dispatcher.onAnswerAskUserQuestion = { _, _, _ in callbackCount += 1 }

        dispatcher.pressQuestionOption(0, in: sessionId)

        #expect(state.sessions[sessionId]?.pendingAskUserQuestion?.answers.count == 1)
        #expect(state.sessions[sessionId]?.isWaitingPermission == true)

        dispatcher.pressQuestionOption(1, in: sessionId)

        // isWaitingPermission stays true: the CLI shows a confirmation, answered through
        // sendPermissionResponse (voice) or respondPermission (iOS).
        #expect(state.sessions[sessionId]?.isWaitingPermission == true)
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion?.answers.count == 2)
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion?.isComplete == true)
        #expect(callbackCount == 2)
    }

    @Test("answerAskUserQuestion con una sola pregunta tampoco limpia - espera confirmación")
    func answerSingleQuestionDoesNotCleanUp() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let askData = makeAskUserQuestionData(questionCount: 1)
        let permission = PermissionInfo(requestId: "r-1", tool: "AskUserQuestion", message: "Q?", askUserQuestion: askData)
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: permission))

        dispatcher.onAnswerAskUserQuestion = { _, _, _ in }

        dispatcher.pressQuestionOption(2, in: sessionId)

        // isWaitingPermission stays true until the last answer closes it.
        #expect(state.sessions[sessionId]?.isWaitingPermission == true)
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion?.isComplete == true)
    }

    @Test("Explicitly cancelling a question clears it")
    func cancelAskUserQuestionClearsQuestion() {
        let (dispatcher, state) = createDispatcher()
        let sessionId = UUID()

        var snapshot = SessionSnapshot(id: sessionId)
        snapshot.isWaitingPermission = true
        snapshot.pendingPermissionRequestId = "r-1"
        snapshot.pendingPermissionTool = "AskUserQuestion"
        snapshot.pendingPermissionMessage = "Q?"
        snapshot.pendingAskUserQuestion = makeAskUserQuestionData(questionCount: 2)
        state.upsertSession(snapshot)

        var permissionCalled = false
        dispatcher.onRespondPermission = { _, _, _ in
            permissionCalled = true
        }

        dispatcher.dispatch(.cancelAskUserQuestion(sessionId: sessionId, requestId: "r-1"))

        #expect(permissionCalled == true)
        #expect(state.sessions[sessionId]?.isWaitingPermission == false)
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion == nil)
        #expect(state.sessions[sessionId]?.pendingPermissionTool == nil)
    }

    @Test("A question stays open after a permission button is pressed")
    func liveActivityQuestion() {
        for granted in [true, false] {
            let (dispatcher, state, id) = createConnectedSession()
            state.voiceFSMState = .listeningReady
            var activity: String?
            var answers: [Bool] = []
            dispatcher.onLiveActivityUpdate = { value, _ in activity = value }
            dispatcher.onRespondPermission = { _, answer, _ in answers.append(answer) }
            let question = PermissionInfo(requestId: "q", tool: "AskUserQuestion", message: "Choose",
                                          askUserQuestion: makeAskUserQuestionData(questionCount: 1))
            dispatcher.processEvent(.permissionRequested(sessionId: id, permission: question))
            #expect(activity == "question")
            dispatcher.answerPermission("q", granted: granted)
            dispatcher.dispatch(.respondPermission(sessionId: id, requestId: "q", granted: granted, always: false))
            #expect(answers.isEmpty)
            #expect(state.activeSession?.pendingAskUserQuestion == question.askUserQuestion)
            #expect(state.activeSession?.isWaitingPermission == true)
        }
    }

    @Test("An old Live Activity cannot mute, skip or cancel in the new session")
    func staleLiveActivityControls() throws {
        let (dispatcher, state, old) = createConnectedSession()
        let current = UUID()
        state.upsertSession(SessionSnapshot(id: current))
        state.activeSessionId = current
        let adapter = try #require(dispatcher.voiceFSMAdapter)
        let speech = MockTTSService()
        adapter.speechOverride = speech
        let voice = adapter.controller(for: current)
        voice.isEnabled = true
        voice.send(.userActivatedVoice)
        voice.send(.servicesReady)
        voice.send(.readyToneCompleted)
        dispatcher.processEvent(.permissionRequested(sessionId: current, permission:
            PermissionInfo(requestId: "r", tool: "Bash", message: "ls")))
        try #require(voice.state == .speaking)
        var cancelled: UUID?
        dispatcher.onCancelExecution = { cancelled = $0 }
        let muted = state.isMicMuted
        dispatcher.handleLiveActivityControl(.permission(requestId: "r", granted: true), sessionId: old.uuidString)
        #expect(state.activeSession?.pendingPermissionRequestId == "r")
        dispatcher.handleLiveActivityControl(.skipTTS, sessionId: old.uuidString)
        #expect(voice.state == .speaking)
        dispatcher.handleLiveActivityControl(.toggleMicrophone, sessionId: old.uuidString)
        #expect(state.isMicMuted == muted)
        dispatcher.handleLiveActivityControl(.cancelExecution, sessionId: old.uuidString)
        #expect(cancelled == nil)

        dispatcher.handleLiveActivityControl(.skipTTS, sessionId: current.uuidString)
        #expect(voice.state != .speaking)
        dispatcher.handleLiveActivityControl(.toggleMicrophone, sessionId: current.uuidString)
        #expect(state.isMicMuted != muted)
        dispatcher.handleLiveActivityControl(.cancelExecution, sessionId: current.uuidString)
        #expect(cancelled == current)
    }

    @Test("The Live Activity shows the requested command, file name or tool")
    func liveActivityPermissionText() {
        let limit = String(repeating: "x", count: 60)
        let cases = [
            ("Bash", "permission_run", "command", "git status", "git status"),
            ("Bash", "permission_run", "command", limit, limit),
            ("Bash", "permission_run", "command", limit + "y", limit + "…"),
            ("Bash", "permission_run", "command", "git status\r\ngit diff", "git status…"),
            ("Edit", "permission_edit", "file", "/tmp/src/Main.swift", "Main.swift"),
            ("Write", "permission_write", "file", "C:\\src\\app.kt", "app.kt"),
            ("Bash", "permission_message", "message", "Run: ls", "Bash")
        ]
        for (tool, code, key, value, expected) in cases {
            let (dispatcher, state, id) = createConnectedSession()
            state.voiceFSMState = .listeningReady
            let text = TextType(code: code, args: [key: .string(value)], text: "fallback")
            let permission = EngineSessionTranslator.permissionInfo(PendingPermission(
                requestID: "r", tool: tool, message: text, allowAlways: false))
            var card: String?
            dispatcher.onLiveActivityUpdate = { activity, message in
                if activity == "permission" { card = message }
            }
            dispatcher.processEvent(.permissionRequested(sessionId: id, permission: permission))
            #expect(card == expected)
        }
    }

    @Test("The Live Activity's button answers the request it showed, never the one that took its place")
    func liveActivityAnswersTheRequestItShowed() {
        let (dispatcher, state, sessionId) = createConnectedSession()
        state.activeSessionId = sessionId
        var answers: [Bool] = []
        dispatcher.onRespondPermission = { _, granted, _ in answers.append(granted) }
        dispatcher.processEvent(.permissionRequested(
            sessionId: sessionId, permission: PermissionInfo(requestId: "r-2", tool: "Bash", message: "rm -rf build")))

        dispatcher.answerPermission("r-1", granted: true)
        #expect(answers.isEmpty)
        #expect(state.sessions[sessionId]?.isWaitingPermission == true)

        dispatcher.answerPermission("r-2", granted: true)
        #expect(answers == [true])
        #expect(state.sessions[sessionId]?.isWaitingPermission == false)
    }

    @Test("An answer to a request that another one replaced does nothing, and only leaves its place in the queue")
    func anAnswerToAReplacedRequestDoesNothing() {
        let (dispatcher, state, sessionId) = createConnectedSession()
        var answers = 0
        dispatcher.onRespondPermission = { _, _, _ in answers += 1 }
        dispatcher.onAnswerAskUserQuestion = { _, _, _ in answers += 1 }
        for id in ["r-2", "r-3", "r-4"] {
            dispatcher.processEvent(.permissionRequested(
                sessionId: sessionId, permission: PermissionInfo(requestId: id, tool: "Bash", message: id)))
        }

        dispatcher.dispatch(.respondPermission(sessionId: sessionId, requestId: "r-1", granted: true, always: false))
        dispatcher.dispatch(.answerAskUserQuestion(sessionId: sessionId, requestId: "r-1", questionIndex: 0, optionIndex: 0))
        dispatcher.processEvent(.permissionResponded(sessionId: sessionId, requestId: "r-3", granted: true, always: false))

        #expect(answers == 0)
        #expect(state.sessions[sessionId]?.pendingPermissionRequestId == "r-2")
        #expect(state.sessions[sessionId]?.queuedPermissions.map(\.requestId) == ["r-4"])
    }

    @Test("One answer opens one queued permission")
    func oneAnswerOpensOneQueuedPermission() async {
        let (dispatcher, state, sessionId) = createConnectedSession()
        for id in ["r-1", "r-2", "r-3"] {
            dispatcher.processEvent(.permissionRequested(
                sessionId: sessionId, permission: PermissionInfo(requestId: id, tool: "Bash", message: id)))
        }

        dispatcher.pressPermission(in: sessionId, granted: true, always: false)
        try? await Task.sleep(for: .milliseconds(50))

        #expect(state.sessions[sessionId]?.pendingPermissionRequestId == "r-2")
        #expect(state.sessions[sessionId]?.queuedPermissions.map(\.requestId) == ["r-3"])
    }

    @Test("A parallel call of the same tool closes the permission only when neither can be told by its id",
          arguments: [("call", nil, true), ("call", "other", true), ("call", "call", false), (nil, "other", false)] as [(String?, String?, Bool)])
    func aParallelCallOfTheSameTool(asked: String?, finished: String?, stillWaits: Bool) {
        let (dispatcher, state, sessionId) = createConnectedSession()
        dispatcher.processEvent(.permissionRequested(
            sessionId: sessionId, permission: PermissionInfo(requestId: "r-1", tool: "Bash", toolUseId: asked, message: "ls")))

        dispatcher.processEvent(.toolFinished(
            sessionId: sessionId, tool: ToolInfo(name: "Bash", input: nil, toolUseId: finished), success: true))

        #expect(state.sessions[sessionId]?.isWaitingPermission == stillWaits)
    }

    @Test("processingStarted limpia pendingAskUserQuestion")
    func processingStartedClearsAskUserQuestion() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let askData = makeAskUserQuestionData()
        let permission = PermissionInfo(requestId: "r-1", tool: "AskUserQuestion", message: "Q?", askUserQuestion: askData)
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: permission))
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion != nil)

        // The agent starts on the answer.
        dispatcher.processEvent(.processingStarted(sessionId: sessionId))

        // Assert: AskUserQuestion limpiado
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion == nil)
    }

    @Test("processingFinished limpia pendingAskUserQuestion")
    func processingFinishedClearsAskUserQuestion() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        state.updateSession(sessionId) { session in
            session.pendingAskUserQuestion = makeAskUserQuestionData()
        }
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion != nil)

        // Act
        dispatcher.processEvent(.processingFinished(sessionId: sessionId))

        // Assert
        #expect(state.sessions[sessionId]?.pendingAskUserQuestion == nil)
    }

    // MARK: - Permission Queue (Parallel Permissions)

    @Test("permissionRequested enqueues when one is already pending")
    func permissionRequestedEnqueuesWhenPending() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let perm1 = PermissionInfo(requestId: "r-1", tool: "WebFetch", message: "Fetch URL 1")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm1))

        #expect(state.sessions[sessionId]?.isWaitingPermission == true)
        #expect(state.sessions[sessionId]?.pendingPermissionTool == "WebFetch")
        #expect(state.sessions[sessionId]?.queuedPermissions.isEmpty == true)

        let perm2 = PermissionInfo(requestId: "r-2", tool: "Bash", message: "Run command")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm2))

        #expect(state.sessions[sessionId]?.pendingPermissionTool == "WebFetch")
        #expect(state.sessions[sessionId]?.queuedPermissions.count == 1)
        #expect(state.sessions[sessionId]?.queuedPermissions.first?.tool == "Bash")
    }

    @Test("permissionResponded dequeues next permission")
    func permissionRespondedDequeuesNext() async {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let perm1 = PermissionInfo(requestId: "r-1", tool: "WebFetch", message: "Fetch 1")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm1))
        let perm2 = PermissionInfo(requestId: "r-2", tool: "Bash", message: "Run cmd")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm2))
        #expect(state.sessions[sessionId]?.queuedPermissions.count == 1)

        // Act: resolver primer permiso
        dispatcher.processEvent(.permissionResponded(sessionId: sessionId, requestId: "r-1", granted: true, always: false))

        try? await Task.sleep(nanoseconds: 50_000_000)

        #expect(state.sessions[sessionId]?.isWaitingPermission == true)
        #expect(state.sessions[sessionId]?.pendingPermissionTool == "Bash")
        #expect(state.sessions[sessionId]?.pendingPermissionMessage == "Run cmd")
        #expect(state.sessions[sessionId]?.queuedPermissions.isEmpty == true)
    }

    @Test("processingFinished clears permission queue")
    func processingFinishedClearsQueue() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let perm1 = PermissionInfo(requestId: "r-1", tool: "WebFetch", message: "Fetch 1")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm1))
        let perm2 = PermissionInfo(requestId: "r-2", tool: "Bash", message: "Run cmd")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm2))
        #expect(state.sessions[sessionId]?.queuedPermissions.count == 1)

        dispatcher.processEvent(.processingFinished(sessionId: sessionId))

        #expect(state.sessions[sessionId]?.queuedPermissions.isEmpty == true)
    }

    @Test("userCancelled clears permission queue")
    func userCancelledClearsQueue() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let perm1 = PermissionInfo(requestId: "r-1", tool: "WebFetch", message: "Fetch 1")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm1))
        let perm2 = PermissionInfo(requestId: "r-2", tool: "Bash", message: "Run cmd")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm2))

        // Act
        dispatcher.processEvent(.userCancelled(sessionId: sessionId))

        // Assert
        #expect(state.sessions[sessionId]?.queuedPermissions.isEmpty == true)
    }

    @Test("multiple permissions enqueued in order")
    func multiplePermissionsEnqueuedInOrder() {
        let (dispatcher, state, sessionId) = createConnectedSession()

        dispatcher.processEvent(.processingStarted(sessionId: sessionId))
        let perm1 = PermissionInfo(requestId: "r-1", tool: "WebFetch", message: "Fetch 1")
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm1))

        for i in 2...4 {
            let perm = PermissionInfo(requestId: "r-\(i)", tool: "Tool\(i)", message: "Message \(i)")
            dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: perm))
        }

        #expect(state.sessions[sessionId]?.pendingPermissionTool == "WebFetch")
        #expect(state.sessions[sessionId]?.queuedPermissions.count == 3)
        #expect(state.sessions[sessionId]?.queuedPermissions[0].tool == "Tool2")
        #expect(state.sessions[sessionId]?.queuedPermissions[1].tool == "Tool3")
        #expect(state.sessions[sessionId]?.queuedPermissions[2].tool == "Tool4")
    }

    @Test("AskUserQuestionData computed properties")
    func askUserQuestionDataProperties() {
        var data = AskUserQuestionData(
            questions: [
                AskUserQuestionItem(question: "Q1?", options: [
                    AskUserQuestionOption(label: "A"),
                    AskUserQuestionOption(label: "B"),
                ]),
                AskUserQuestionItem(question: "Q2?", options: [
                    AskUserQuestionOption(label: "C"),
                ]),
            ]
        )

        #expect(data.currentQuestion?.question == "Q1?")
        #expect(data.isComplete == false)

        data.answers.append(0)
        data.currentIndex = 1
        #expect(data.currentQuestion?.question == "Q2?")
        #expect(data.isComplete == false)

        data.answers.append(0)
        data.currentIndex = 2
        #expect(data.currentQuestion == nil) // Out of range
        #expect(data.isComplete == true)
    }

    @Test func launchVoiceOnlyStartsOnceForTheOpeningSession() throws {
        let suite = UUID().uuidString
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set(true, forKey: "cloud_auto_activate_voice")
        #expect(!LaunchVoice(defaults: defaults).pending)
        defaults.set(true, forKey: LaunchVoice.key)
        let id = UUID()
        var launch = LaunchVoice(defaults: defaults)
        let loading = launch.consume(session: nil, ready: false, restoring: true, phase: .active)
        #expect(!loading)
        let waiting = launch.consume(session: id, ready: false, restoring: false, phase: .active)
        #expect(!waiting)
        let first = launch.consume(session: id, ready: true, restoring: false, phase: .active)
        #expect(first)
        let repeatStart = launch.consume(session: id, ready: true, restoring: false, phase: .active)
        #expect(!repeatStart)
        var switched = LaunchVoice(defaults: defaults)
        _ = switched.consume(session: id, ready: false, restoring: false, phase: .active)
        let afterSwitch = switched.consume(session: UUID(), ready: true, restoring: false, phase: .active)
        #expect(!afterSwitch)
        var empty = LaunchVoice(defaults: defaults)
        _ = empty.consume(session: nil, ready: false, restoring: false, phase: .active)
        let afterEmpty = empty.consume(session: id, ready: true, restoring: false, phase: .active)
        #expect(!afterEmpty)
        let dispatcher = ActionDispatcher(state: AppState())
        dispatcher.launchVoice = LaunchVoice(defaults: defaults)
        dispatcher.dispatch(.toggleVoiceMode)
        #expect(!dispatcher.launchVoice.pending)
    }
}
