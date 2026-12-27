// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A permission with the voice on: the card answers its own request at once, and what the user says
// answers only the request they heard.

import XCTest
@testable import KoeCode

@MainActor
final class VoicePermissionTests: XCTestCase {
    private let id = UUID()
    private var state: AppState!
    private var dispatcher: ActionDispatcher!
    private var voice: VoiceConversationController!
    private var tts: MockTTSService!
    /// Each answer sent: the request it went to, and its option or its decision.
    private var sent: [String] = []
    /// What waits in the text field.
    private var kept: [String] = []

    override func setUp() async throws {
        state = AppState()
        state.upsertSession(SessionSnapshot(id: id))
        state.activeSessionId = id
        dispatcher = ActionDispatcher(state: state)
        tts = MockTTSService()
        sent = []
        kept = []
        let pending = { [unowned self] in self.state.sessions[self.id]?.pendingPermissionRequestId ?? "none" }
        dispatcher.onRespondPermission = { [unowned self] _, granted, always in
            self.sent.append("\(pending()) \(granted ? (always ? "always" : "allow") : "deny")")
        }
        dispatcher.onRespondPermissionOption = { [unowned self] _, _, _, option in self.sent.append("\(pending()) \(option)") }
        dispatcher.onAnswerAskUserQuestion = { [unowned self] _, part, option in
            self.sent.append("\(pending()) part \(part) option \(option)")
        }
        dispatcher.onTranscriptionReady = { [unowned self] text, _ in self.sent.append("message \(text)") }
        dispatcher.onKeepDictation = { [unowned self] _, text in self.kept.append(text) }

        let adapter = try XCTUnwrap(dispatcher.voiceFSMAdapter)
        adapter.speechOverride = tts
        voice = adapter.controller(for: id)
        voice.isEnabled = true
        voice.send(.userActivatedVoice)
        voice.send(.servicesReady)
        voice.send(.readyToneCompleted)
        XCTAssertEqual(voice.state, .listeningReady)
    }

    private func ask(_ requestId: String, question: AskUserQuestionData? = nil) {
        dispatcher.processEvent(.permissionRequested(sessionId: id, permission: PermissionInfo(
            requestId: requestId, tool: "Bash", toolUseId: "t-\(requestId)", message: requestId, askUserQuestion: question)))
    }

    private func promptIsHeard() {
        voice.send(.ttsFinishedSpeaking)
        voice.send(.readyToneCompleted)
        XCTAssertEqual(voice.state, .awaitingPermission)
    }

    private func say(_ text: String) {
        voice.send(.speechStarted)
        voice.send(.speechEnded(audioSamples: []))
        voice.send(.transcriptionCompleted(text: text))
    }

    /// Longer than the pause that shows the voice's choice on the card.
    private func settle() async throws { try await Task.sleep(for: .milliseconds(800)) }

    func testTheCardsButtonSendsItsOptionAtOnceInEveryVoiceState() async throws {
        let states: [(String, () -> Void)] = [
            ("read aloud", { [self] in ask("r") }),
            ("listened for", { [self] in ask("r"); promptIsHeard() }),
            ("being answered", { [self] in ask("r"); promptIsHeard(); voice.send(.speechStarted) }),
            ("while dictating", { [self] in voice.send(.speechStarted); ask("r") }),
            ("while transcribing", { [self] in
                voice.send(.speechStarted); voice.send(.speechEnded(audioSamples: [])); ask("r")
            }),
        ]
        for (name, reach) in states {
            try await setUp()
            reach()
            dispatcher.pressPermission(in: id, granted: false, always: false, optionId: "never")
            XCTAssertEqual(sent, ["r never"], name)
            XCTAssertEqual(state.sessions[id]?.isWaitingPermission, false, name)
            XCTAssertFalse(voice.context.isWaitingPermission, name)
            try await settle()
            XCTAssertEqual(sent, ["r never"], "\(name): sent once")
        }
    }

    func testAPressWhileDictatingKeepsTheDictation() {
        voice.send(.speechStarted)
        ask("r")
        dispatcher.pressPermission(in: id, granted: true, always: false, optionId: "once")
        XCTAssertEqual(voice.state, .capturing)
    }

    func testAPressWhileAnsweringDropsWhatWasBeingSaid() async throws {
        ask("r")
        promptIsHeard()
        voice.send(.speechStarted)
        dispatcher.pressPermission(in: id, granted: true, always: false, optionId: "once")
        XCTAssertEqual(voice.state, .waitingForAgent)
        voice.send(.speechEnded(audioSamples: []))
        voice.send(.transcriptionCompleted(text: "no"))
        try await settle()
        XCTAssertEqual(sent, ["r once"])
    }

    func testADictationIsNoAnswerToAPermissionNotHeard() async throws {
        voice.send(.speechStarted)
        ask("r")
        voice.send(.speechEnded(audioSamples: []))
        voice.send(.transcriptionCompleted(text: "sí"))
        XCTAssertEqual(voice.state, .speaking)
        XCTAssertEqual(tts.spokenTexts.count, 1, "its prompt is read now")
        try await settle()
        XCTAssertEqual(sent, [])
        XCTAssertEqual(kept, ["sí"], "what they dictated waits in the text field")

        promptIsHeard()
        say("sí")
        try await settle()
        XCTAssertEqual(sent, ["r allow"])
        XCTAssertEqual(kept, ["sí"])
    }

    func testCancellingADictationReadsThePermissionItHeldBack() async throws {
        for transcribing in [false, true] {
            try await setUp()
            voice.send(.speechStarted)
            ask("r")
            if transcribing { voice.send(.speechEnded(audioSamples: [])) }
            voice.send(.userCancelled)
            XCTAssertEqual(voice.state, .speaking)
            XCTAssertEqual(tts.spokenTexts.count, 1)
            try await settle()
            XCTAssertEqual(sent, [], "not denied")
            XCTAssertEqual(kept, [], "the user dropped it")

            promptIsHeard()
            voice.send(.speechStarted)
            voice.send(.userCancelled)
            try await settle()
            XCTAssertEqual(sent, ["r deny"], "the one they were answering is")
        }
    }

    func testADictationIsNotSentWhileKoeHasTheRequest() {
        state.updateSession(id) {
            $0.isWaitingPermission = true
            $0.pendingPermissionTool = "Bash"
            $0.pendingPermissionRequestId = "r"
            $0.pendingRequestRouting = PendingRequestRouting(route: PermissionInfo.koeRoute)
        }
        say("and the tests")
        XCTAssertEqual(sent, [])
        XCTAssertEqual(kept, ["and the tests"])
        XCTAssertEqual(voice.state, .listeningReady)
    }

    // MARK: Another session

    func testWhatWasBeingSaidOnLeavingASessionIsSentOnlyWithNoRequestWaiting() throws {
        let adapter = try XCTUnwrap(dispatcher.voiceFSMAdapter)
        adapter.onSpeechInterruptedBySessionSwitch = { [unowned self] _, text in self.sent.append("message \(text)") }
        voice.send(.speechStarted)
        adapter.leave("one", saidIn: id, to: voice.context)
        XCTAssertEqual(sent, ["message one"])
        ask("r")
        adapter.leave("two", saidIn: id, to: voice.context)
        voice.send(.permissionCleared)
        adapter.leave("three", saidIn: id, to: voice.context)
        XCTAssertEqual(sent, ["message one"])
        XCTAssertEqual(kept, ["two", "three"], "the session still waits, whether voice asks it or not")
    }

    func testAKeptDictationGoesAfterWhatWasTyped() {
        let drafts = ChatDrafts<UUID>()
        drafts.setDraft("typed", for: id)
        drafts.append("said", for: id)
        XCTAssertEqual(drafts.draft(for: id), "typed\nsaid")
    }

    private func visitAnotherSession(meanwhile: () -> Void = {}) {
        let other = UUID()
        state.upsertSession(SessionSnapshot(id: other))
        state.activeSessionId = other
        dispatcher.voiceFSMAdapter?.handleSessionChanged(from: id, to: other)
        meanwhile()
        state.activeSessionId = id
        dispatcher.voiceFSMAdapter?.handleSessionChanged(from: other, to: id)
    }

    func testAPermissionAskedWhileTheUserWasAwayIsReadOnReturn() async throws {
        dispatcher.voiceFSMAdapter?.handleSessionChanged(from: nil, to: id)
        voice.send(.agentProcessingStarted)
        visitAnotherSession { ask("r") }
        XCTAssertEqual(voice.state, .speaking)
        XCTAssertEqual(tts.spokenTexts.count, 1)
        promptIsHeard()
        say("sí")
        try await settle()
        XCTAssertEqual(sent, ["r allow"], "the first answer counts")
        XCTAssertEqual(kept, [])
    }

    func testAPromptCutByLeavingItsSessionIsReadWholeOnReturn() async throws {
        dispatcher.voiceFSMAdapter?.handleSessionChanged(from: nil, to: id)
        ask("r")
        XCTAssertEqual(voice.state, .speaking)
        visitAnotherSession()
        XCTAssertEqual(voice.state, .speaking)
        XCTAssertEqual(tts.spokenTexts.count, 2)
        XCTAssertEqual(tts.spokenTexts.first, tts.spokenTexts.last)
        say("sí")
        XCTAssertEqual(sent, [], "nothing is heard until it was read")
        promptIsHeard()
        say("sí")
        try await settle()
        XCTAssertEqual(sent, ["r allow"])
    }

    func testWithTheSpeakerMutedAPermissionAskedMeanwhileCountsAsSeen() async throws {
        dispatcher.voiceFSMAdapter?.handleSessionChanged(from: nil, to: id)
        voice.send(.agentProcessingStarted)
        state.isSpeakerMuted = true
        visitAnotherSession { ask("r") }
        XCTAssertEqual(voice.state, .awaitingPermission)
        XCTAssertEqual(tts.spokenTexts, [])
        say("sí")
        try await settle()
        XCTAssertEqual(sent, ["r allow"])
    }

    func testAnAnswerToOnePermissionIsNoAnswerToTheNext() async throws {
        ask("r1")
        ask("r2")
        promptIsHeard()
        voice.send(.speechStarted)
        dispatcher.processEvent(.permissionResponded(sessionId: id, requestId: "r1", granted: true, always: false))
        try await Task.sleep(for: .milliseconds(50))
        XCTAssertEqual(state.sessions[id]?.pendingPermissionRequestId, "r2")
        voice.send(.speechEnded(audioSamples: []))
        voice.send(.transcriptionCompleted(text: "sí"))
        try await settle()
        XCTAssertEqual(sent, [])
        XCTAssertEqual(kept, [], "it was no dictation")
        XCTAssertEqual(voice.state, .speaking, "the second one is read")
    }

    func testTheVoicesAnswerIsNotSentToAPermissionThatTookItsPlace() async throws {
        ask("r1")
        ask("r2")
        promptIsHeard()
        say("sí")
        // Within the pause that shows the choice.
        dispatcher.processEvent(.permissionResponded(sessionId: id, requestId: "r1", granted: false, always: false))
        try await settle()
        XCTAssertEqual(state.sessions[id]?.pendingPermissionRequestId, "r2")
        XCTAssertEqual(sent, [])
    }

    func testAMutedSpeakerListensForThePermissionTheDictationHeldBack() {
        state.isSpeakerMuted = true
        voice.send(.speechStarted)
        ask("r")
        voice.send(.speechEnded(audioSamples: []))
        voice.send(.transcriptionFailed(error: "nothing"))
        XCTAssertEqual(voice.state, .awaitingPermission)
        XCTAssertEqual(tts.spokenTexts, [])
    }

    // MARK: An answer to a permission that is gone, and an utterance that is lost

    func testAnAnswerToAPermissionAnsweredElsewhereIsNoMessage() async throws {
        for (transcribing, processing) in [(false, false), (false, true), (true, false), (true, true)] {
            try await setUp()
            ask("r")
            promptIsHeard()
            voice.send(.speechStarted)
            if transcribing { voice.send(.speechEnded(audioSamples: [])) }
            LiveTranscript.shared.update("sí")
            state.updateSession(id) { $0.isProcessing = processing }
            dispatcher.processEvent(.permissionResponded(sessionId: id, requestId: "r", granted: processing, always: false))
            try await Task.sleep(for: .milliseconds(50))
            XCTAssertEqual(voice.state, processing ? .waitingForAgent : .listeningReady)
            XCTAssertEqual(LiveTranscript.shared.text, "")
            if !transcribing { voice.send(.speechEnded(audioSamples: [])) }
            voice.send(.transcriptionCompleted(text: "sí"))
            try await settle()
            XCTAssertEqual(sent, [])
            XCTAssertEqual(kept, [])
        }
    }

    func testAnAnswerHalfSaidOnLeavingItsSessionIsNoMessage() async throws {
        let adapter = try XCTUnwrap(dispatcher.voiceFSMAdapter)
        adapter.onSpeechInterruptedBySessionSwitch = { [unowned self] _, text in self.sent.append("message \(text)") }
        adapter.handleSessionChanged(from: nil, to: id)
        ask("r")
        promptIsHeard()
        voice.send(.speechStarted)
        voice.send(.speechEnded(audioSamples: []))
        LiveTranscript.shared.update("sí")
        visitAnotherSession { [self] in
            dispatcher.processEvent(.permissionResponded(sessionId: id, requestId: "r", granted: true, always: false))
            voice.send(.permissionCleared)
            voice.send(.transcriptionCompleted(text: "sí"))
            XCTAssertEqual(LiveTranscript.shared.text, "", "its bubble does not stay in the other chat")
        }
        try await settle()
        XCTAssertEqual(sent, [])
        XCTAssertEqual(kept, [])
        // The one it answered is gone, and what is left of it is no message either.
        adapter.leave("sí", saidIn: id, to: voice.context)
        XCTAssertEqual(sent, [])
    }

    func testLosingADictationReadsThePermissionItHeldBack() async throws {
        let mute: () -> Void = { [unowned self] in
            self.state.isMicMuted = true
            self.voice.send(.userToggledMute)
        }
        let losses: [(String, Bool, () -> Void)] = [
            ("muted", false, mute), ("muted while transcribing", true, mute),
            ("interrupted", false, { [unowned self] in
                self.voice.send(.audioInterrupted)
                self.voice.send(.audioRecovered)
            }),
            ("recovered", false, { [unowned self] in self.voice.send(.audioRecovered) }),
        ]
        for (name, transcribing, lose) in losses {
            try await setUp()
            voice.send(.speechStarted)
            ask("r")
            if transcribing { voice.send(.speechEnded(audioSamples: [])) }
            lose()
            if transcribing { voice.send(.transcriptionCompleted(text: "sí")) }
            XCTAssertEqual(voice.state, .speaking, name)
            XCTAssertEqual(kept, transcribing ? ["sí"] : [], name)
            XCTAssertEqual(tts.spokenTexts.count, 1, name)

            // One already heard goes on waiting for its answer.
            try await setUp()
            ask("r")
            promptIsHeard()
            voice.send(.speechStarted)
            if transcribing { voice.send(.speechEnded(audioSamples: [])) }
            lose()
            if transcribing { voice.send(.transcriptionCompleted(text: "sí")) }
            XCTAssertEqual(voice.state, .awaitingPermission, name)
            XCTAssertEqual(tts.spokenTexts.count, 1, name)
        }
    }

    // MARK: A call, and a prompt that does not sound

    /// Whatever voice was doing, a permission is not read during a call, and what is said before it is read afterwards
    /// answers nothing.
    func testAPermissionIsNotReadDuringACallButOnceItEnds() async throws {
        let calls: [(String, reads: Int, () -> Void)] = [
            ("dictating", 0, { [self] in voice.send(.speechStarted); ask("r"); voice.send(.audioInterrupted) }),
            ("transcribing", 0, { [self] in
                voice.send(.speechStarted); voice.send(.speechEnded(audioSamples: [])); ask("r")
                voice.send(.audioInterrupted); voice.send(.transcriptionFailed(error: "nothing"))
            }),
            ("asked during it", 0, { [self] in voice.send(.audioInterrupted); ask("r") }),
            ("being read", 1, { [self] in ask("r"); voice.send(.audioInterrupted) }),
            ("reading a reply", 0, { [self] in
                voice.send(.ttsStartedSpeaking); ask("r"); voice.send(.audioInterrupted); voice.send(.ttsCut)
            }),
        ]
        for (name, reads, call) in calls {
            try await setUp()
            call()
            XCTAssertEqual(voice.state, .listeningReady, name)
            XCTAssertEqual(tts.spokenTexts.count, reads, name)
            // What was left of the reading it cut.
            voice.send(.ttsFinishedSpeaking)
            say("sí")
            XCTAssertEqual(tts.spokenTexts.count, reads, "\(name): not while it lasts")

            voice.send(.audioRecovered)
            XCTAssertEqual(voice.state, .speaking, name)
            XCTAssertEqual(tts.spokenTexts.count, reads + 1, name)
            try await settle()
            XCTAssertEqual(sent, [], name)
            promptIsHeard()
            XCTAssertEqual(tts.spokenTexts.count, reads + 1, "\(name): once")
            say("sí")
            try await settle()
            XCTAssertEqual(sent, ["r allow"], name)
        }
    }

    func testAPromptAlreadyHeardIsNotReadAgainAfterACall() async throws {
        ask("r")
        promptIsHeard()
        voice.send(.audioInterrupted)
        voice.send(.audioRecovered)
        XCTAssertEqual(voice.state, .awaitingPermission)
        XCTAssertEqual(tts.spokenTexts.count, 1)
        say("sí")
        try await settle()
        XCTAssertEqual(sent, ["r allow"])
    }

    func testAPromptThatFailsIsReadAgainBeforeItsAnswerCounts() async throws {
        for failure in [.ttsCut, .ttsFailed(error: "no voice")] as [VoiceConversationEvent] {
            try await setUp()
            ask("r")
            voice.send(failure)
            voice.send(.readyToneCompleted)
            XCTAssertEqual(voice.state, .awaitingPermission, "it listens, and does not try for ever")
            XCTAssertEqual(tts.spokenTexts.count, 1)
            say("sí")
            XCTAssertEqual(tts.spokenTexts.count, 2)
            promptIsHeard()
            try await settle()
            XCTAssertEqual(sent, [])
            say("sí")
            try await settle()
            XCTAssertEqual(sent, ["r allow"])
        }
    }

    func testSkippingAReplyReadsThePermissionThatWaitedForIt() {
        voice.send(.ttsStartedSpeaking)
        ask("r")
        voice.send(.userSkippedTTS)
        voice.send(.ttsCut)
        XCTAssertEqual(voice.state, .speaking)
        XCTAssertEqual(tts.spokenTexts.count, 1)
    }

    /// The call goes on in the session the user moves to, and ends there.
    func testACallGoesWithTheUserToAnotherSession() async throws {
        dispatcher.voiceFSMAdapter?.handleSessionChanged(from: nil, to: id)
        voice.send(.agentProcessingStarted)
        let other = UUID()
        func move(from old: UUID, to new: UUID) {
            state.activeSessionId = new
            dispatcher.voiceFSMAdapter?.handleSessionChanged(from: old, to: new)
        }
        state.upsertSession(SessionSnapshot(id: other))
        move(from: id, to: other)
        dispatcher.voiceFSMAdapter?.activeController?.send(.audioInterrupted)
        ask("r")
        move(from: other, to: id)
        XCTAssertEqual(tts.spokenTexts, [])
        voice.send(.audioRecovered)
        XCTAssertEqual(tts.spokenTexts.count, 1)

        // And back once it is over.
        voice.send(.audioInterrupted)
        move(from: id, to: other)
        dispatcher.voiceFSMAdapter?.activeController?.send(.audioRecovered)
        move(from: other, to: id)
        XCTAssertEqual(voice.state, .speaking)
        XCTAssertEqual(tts.spokenTexts.count, 2)
    }

    // MARK: A question of several parts

    private func askQuestion(parts: Int = 2) {
        ask("q", question: AskUserQuestionData(questions: (1...parts).map { part in
            AskUserQuestionItem(question: "Part \(part)?", options: ["One", "Two"].map { AskUserQuestionOption(label: $0) })
        }))
    }

    private var read: [String] { tts.spokenTexts.map { String($0.prefix(7)) } }

    func testTheNextPartOfAQuestionIsReadOnceAndTheLastOneClosesIt() async throws {
        askQuestion()
        promptIsHeard()
        say("Two")
        promptIsHeard()
        XCTAssertEqual(read, ["Part 1?", "Part 2?"])
        say("One")
        try await settle()
        XCTAssertEqual(sent, ["q part 0 option 1", "q part 1 option 0", "q allow"])
        XCTAssertEqual(state.sessions[id]?.isWaitingPermission, false)
        XCTAssertEqual(voice.state, .waitingForAgent)
    }

    func testWhatIsSaidForOnePartDoesNotAnswerTheNext() async throws {
        askQuestion()
        promptIsHeard()
        voice.send(.speechStarted)
        dispatcher.pressQuestionOption(0, in: id)
        voice.send(.speechEnded(audioSamples: []))
        voice.send(.transcriptionCompleted(text: "Two"))
        XCTAssertEqual(sent, ["q part 0 option 0"])
        XCTAssertEqual(kept, [])
        promptIsHeard()
        XCTAssertEqual(read, ["Part 1?", "Part 2?"])
        say("Two")
        try await settle()
        XCTAssertEqual(sent, ["q part 0 option 0", "q part 1 option 1", "q allow"])
    }

    func testWhatIsSaidForAPartIsNoMessageWhenTheCardAnswersThemAll() async throws {
        askQuestion()
        promptIsHeard()
        voice.send(.speechStarted)
        dispatcher.pressQuestionOption(0, in: id)
        dispatcher.pressQuestionOption(1, in: id)
        try await settle()
        voice.send(.speechEnded(audioSamples: []))
        voice.send(.transcriptionCompleted(text: "Two"))
        XCTAssertEqual(sent, ["q part 0 option 0", "q part 1 option 1", "q allow"])
        XCTAssertEqual(voice.state, .waitingForAgent)
    }

    func testAPartAnsweredOnAnotherDeviceIsFollowed() {
        askQuestion(parts: 3)
        promptIsHeard()
        voice.send(.speechStarted)
        state.updateSession(id) { $0.pendingAskUserQuestion?.answer(part: 0, option: 0) }
        dispatcher.voiceFSMAdapter?.reconcileVoicePermission(for: id)
        voice.send(.speechEnded(audioSamples: []))
        voice.send(.transcriptionCompleted(text: "Two"))
        XCTAssertEqual(sent, [])
        promptIsHeard()
        XCTAssertEqual(read, ["Part 1?", "Part 2?"])
    }

    func testAPartTappedWhileThePartBeforeIsReadIsNotReadOver() {
        askQuestion()
        dispatcher.pressQuestionOption(0, in: id)
        XCTAssertTrue(tts.stopCalled)
        voice.send(.ttsFinishedSpeaking)
        XCTAssertEqual(read, ["Part 1?", "Part 2?"])
        promptIsHeard()
    }

    func testAStateOlderThanTheAnswerDoesNotTakeVoiceBack() {
        askQuestion(parts: 3)
        promptIsHeard()
        say("One")
        promptIsHeard()
        state.updateSession(id) { $0.pendingAskUserQuestion?.currentIndex = 0 }
        say("Two")
        XCTAssertEqual(sent, ["q part 0 option 0", "q part 1 option 1"])
    }

    func testTheLastPartRefusedAtOnceStaysOpen() async throws {
        askQuestion()
        let asked = state.sessions[id]?.pendingAskUserQuestion
        dispatcher.pressQuestionOption(0, in: id)
        dispatcher.onAnswerAskUserQuestion = { [unowned self] _, _, _ in
            self.state.updateSession(self.id) { $0.pendingAskUserQuestion = asked }
        }
        dispatcher.pressQuestionOption(1, in: id)
        try await settle()
        XCTAssertEqual(sent, ["q part 0 option 0"])
        XCTAssertEqual(state.sessions[id]?.isWaitingPermission, true)
    }

    func testAQuestionWithItsFirstPartAnsweredElsewhereIsReadOnce() {
        var question = AskUserQuestionData(questions: ["Part 1?", "Part 2?"].map {
            AskUserQuestionItem(question: $0, options: [AskUserQuestionOption(label: "One")])
        })
        question.answer(part: 0, option: 0)
        ask("q", question: question)
        promptIsHeard()
        XCTAssertEqual(read, ["Part 2?"])
    }
}
