// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AVFoundation
import KoeWire
import XCTest
@testable import KoeCode

/// The voice engine, without sound: it keeps every text it was given and plays each one until the test ends it.
@MainActor
final class FakeVoice: TTSProvider, SpeechOutput {
    nonisolated let id = "fake"
    nonisolated let displayName = "Fake"
    nonisolated let isAvailable = true
    nonisolated let availableVoices: [TTSVoice] = []
    /// Every text that went to the voice engine, in order: what the user hears.
    private(set) var spoken: [String] = []
    private var ended: (@Sendable (Bool) -> Void)?
    /// The synthesis fails.
    var fails = false

    nonisolated init() {}

    nonisolated func synthesize(text: String, voice: String, speed: Float) async throws -> AVAudioPCMBuffer {
        if await MainActor.run(body: { spoken.append(text); return fails }) { throw TTSError.synthesisError("fails") }
        let format = AVAudioFormat(standardFormatWithSampleRate: 22_050, channels: 1)!
        return AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 1)!
    }

    nonisolated func cancelSynthesis() {}

    // MARK: SpeechOutput

    var isTTSPlaying: Bool { ended != nil }

    func playSpeech(_ buffer: AVAudioPCMBuffer, completion: @escaping @Sendable (Bool) -> Void) { ended = completion }

    func stopTTSPlayback() { ended = nil }

    /// What sounds ends, or is cut.
    func end(played: Bool = true) {
        let completion = ended
        ended = nil
        completion?(played)
    }
}

/// The voice services loaded and quiet: no microphone, no models.
@MainActor
final class QuietVoiceServices: VoiceServicesContainer {
    override var servicesLoaded: Bool { true }
    override func initializeIfNeeded() async -> Bool { true }
    override func startListening() {}
    override func stopListening() {}
    override func pauseListening() {}
    private(set) var resumes = 0
    override func resumeListening() { resumes += 1 }
    private(set) var stops = 0
    override func stopAll(unloadModels: Bool = true) { stops += 1; ttsService.stop() }
}

/// The tones without sound: the ready tone ends at once, and the adapter does what it does after it.
@MainActor
final class QuietSounds: FeedbackSounds {
    override func playReadyTone(completion: @escaping () -> Void) { completion() }
}

/// What is read aloud when the session being read closes, or the user comes back to one with a new
/// reply: the app's own `MacOpenPanels`, `ActionDispatcher`, voice machines and reading queue
/// (`SharedTTSService`), over a voice engine without sound.
@MainActor
final class ReadingAcrossSessionsTests: XCTestCase {
    private var state: AppState!
    private var dispatcher: ActionDispatcher!
    private var chat: ChatEventHandler!
    private var manager: MacOpenPanels!
    private var voice: FakeVoice!
    private var tts: SharedTTSService!
    private var services: QuietVoiceServices!
    private var sounds: FeedbackSounds!
    private var restoreStore: (() -> Void)?

    private var first: UUID!
    private var second: UUID!

    override func setUp() async throws {
        try await super.setUp()
        try TestHostIsolation.require()
        restoreStore = AppWindowRig.cleanStore()
        state = AppState()
        dispatcher = ActionDispatcher(state: state)
        chat = ChatEventHandler(appState: state)
        dispatcher.chatEventHandler = chat
        manager = MacOpenPanels()
        manager.appState = state
        manager.actionDispatcher = dispatcher
        voice = FakeVoice()
        tts = SharedTTSService(provider: voice)
        sounds = QuietSounds()
        services = QuietVoiceServices(audioCapture: SharedAudioCapture(), asrService: SharedASRService(), ttsService: tts,
                                      headphoneService: HeadphoneControlService(), feedbackSounds: sounds)
        tts.audioCapture = voice
        dispatcher.ttsService = tts
        dispatcher.configureFSMServices(voiceManager: services, ttsService: tts, feedbackSounds: sounds)
        // As MacOSServices and iOSServices wire it.
        state.onActiveSessionChanged = { [weak self] old, new in
            self?.dispatcher.voiceFSMAdapter?.handleSessionChanged(from: old, to: new)
        }
        first = open("Primera")
        second = open("Segunda")
        manager.selection.activeSessionId = first
    }

    override func tearDown() async throws {
        tts.stop()
        restoreStore?()
        manager = nil
        dispatcher = nil
        services = nil
        state = nil
        try await super.tearDown()
    }

    // MARK: Steps

    private func open(_ name: String) -> UUID {
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.name = name
        snapshot.isRunning = true
        snapshot.isSessionReady = true
        state.upsertSession(snapshot)
        manager.sidebar.sessions.append(snapshot)
        let client = EngineClient(configuration: FakeEngine().configuration())
        manager.mount(MacPanelResources(info: snapshot, agent: MacTerminal(
            client: client, engineSessionId: EngineID.wire(snapshot.id), slot: .agent)))
        return snapshot.id
    }

    private var adapter: VoiceServicesAdapter { dispatcher.voiceFSMAdapter! }
    private var machine: VoiceConversationController? { adapter.activeController }

    private func settle(_ time: Duration = .milliseconds(60)) async throws { try await Task.sleep(for: time) }

    /// Past the ready tone and the margin the adapter leaves after it.
    private func readyTone() async throws { try await settle(.milliseconds(350)) }

    /// Voice on in the session on screen, listening.
    private func turnVoiceOn() async throws {
        dispatcher.dispatch(.startVoiceMode)
        try await readyTone()
        XCTAssertEqual(machine?.state, .listeningReady)
    }

    private func turnStarts(in id: UUID) {
        state.updateSession(id) { $0.isProcessing = true }
        dispatcher.processEvent(.processingStarted(sessionId: id))
    }

    private func turnEnds(in id: UUID) {
        state.updateSession(id) { $0.isProcessing = false }
        dispatcher.processEvent(.processingFinished(sessionId: id))
    }

    /// A reply as the engine's session gives it (`EngineSessionTranslator`): under its chat item's id.
    private func reply(_ text: String, in id: UUID) {
        dispatcher.processEvent(.agentResponse(text: text, sessionId: id, itemId: UUID().uuidString.lowercased()))
    }

    /// Voice on in the first session and carried to the second, whose reply sounds with another queued.
    private func readInSecond() async throws {
        try await turnVoiceOn()
        manager.selection.activeSessionId = second
        try await settle()
        try await readyTone()
        XCTAssertEqual(machine?.state, .listeningReady)
        turnStarts(in: second)
        reply("Respuesta larga de la segunda.", in: second)
        reply("Otra respuesta de la segunda.", in: second)
        try await settle()
        XCTAssertEqual(voice.spoken, ["Respuesta larga de la segunda."])
        XCTAssertTrue(voice.isTTSPlaying)
        XCTAssertEqual(state.voiceFSMState, .speaking)
    }

    /// Everything waiting is read to its end, and the quiet time of held replies passes.
    private func hearEverything() async throws {
        for _ in 0..<3 {
            for _ in 0..<6 {
                voice.end()
                try await settle()
            }
            try await settle(.milliseconds(2_500))
        }
    }

    // MARK: The session being read closes

    /// «Close session» on the Mac (`MacOpenPanels.closeSession`).
    private func closeSecond() async throws {
        let session = try XCTUnwrap(manager.mounted.first { $0.id == second })
        let engine = FakeEngine()
        engine.rpcResponder = { RPCResult(id: $0.id, result: [:]) }
        let client = EngineClient(configuration: engine.configuration())
        _ = await client.connect()
        let host = EngineSessionHost { client }
        _ = try await host.start()
        defer { host.stop() }
        manager.actions.engineHost = host
        manager.closeSession(session)
        try await waitUntil(3, "the closed session leaves the window") {
            !self.manager.mounted.contains { $0.id == session.id }
        }
        await client.disconnect()
        try await settle()
    }

    func testClosingTheOnlySessionWithVoiceCutsItsReading() async throws {
        manager.selection.activeSessionId = second
        try await settle()
        try await turnVoiceOn()
        turnStarts(in: second)
        reply("Respuesta larga de la segunda.", in: second)
        reply("Otra respuesta de la segunda.", in: second)
        try await settle()
        XCTAssertTrue(voice.isTTSPlaying)
        try await closeSecond()
        XCTAssertFalse(voice.isTTSPlaying, "the reading goes on after its session closed")
        XCTAssertFalse(tts.hasPendingTTS)
        XCTAssertEqual(state.voiceFSMState, .inactive)
    }

    func testClosingTheSessionBeingReadCutsItAndLeavesVoiceUsable() async throws {
        try await readInSecond()
        try await closeSecond()
        XCTAssertFalse(voice.isTTSPlaying, "the reading goes on after its session closed")
        XCTAssertFalse(tts.hasPendingTTS, "the closed session's replies still wait to be read")
        voice.end()
        try await settle()
        XCTAssertEqual(voice.spoken, ["Respuesta larga de la segunda."], "a reply of the closed session was read")
        // Voice goes on in the session now on screen, or ends; nothing in between.
        try await readyTone()
        XCTAssertTrue([.inactive, .listeningReady].contains(state.voiceFSMState), "\(state.voiceFSMState)")
        XCTAssertEqual(state.voiceFSMState, machine?.state ?? .inactive)
    }

    /// The same with a third session, which voice was never in, the one the window moves to.
    func testClosingTheSessionBeingReadWithVoiceNeverInTheNextOne() async throws {
        let third = open("Tercera")
        let sorted = manager.mounted.sorted { a, _ in a.id == third }
        manager.unmountAll()
        for panel in sorted { manager.mount(panel) }
        try await readInSecond()
        try await closeSecond()
        XCTAssertEqual(state.activeSessionId, third)
        XCTAssertFalse(voice.isTTSPlaying, "the reading goes on after its session closed")
        try await readyTone()
        XCTAssertTrue([.inactive, .listeningReady].contains(state.voiceFSMState), "\(state.voiceFSMState)")
        let before = state.voiceFSMState
        dispatcher.dispatch(.skipTTS)
        XCTAssertFalse(voice.isTTSPlaying, "skip does nothing in \(before)")
        // Once everything sounded, voice is not left starting for ever.
        for _ in 0..<4 { voice.end(); try await settle() }
        try await readyTone()
        XCTAssertNotEqual(state.voiceFSMState, .initializing, "voice is stuck starting")
    }

    /// Voice was in both sessions; the one on screen is read and the other one closes: the reading,
    /// what waits behind it and voice all go on.
    func testClosingAnotherSessionLeavesTheReadingAndVoiceOn() async throws {
        try await turnVoiceOn()
        manager.selection.activeSessionId = second
        try await settle()
        try await readyTone()
        manager.selection.activeSessionId = first
        try await settle()
        try await readyTone()
        XCTAssertEqual(machine?.state, .listeningReady)
        turnStarts(in: first)
        reply("Respuesta larga de la primera.", in: first)
        reply("Otra respuesta de la primera.", in: first)
        turnEnds(in: first)
        try await settle()
        XCTAssertEqual(voice.spoken, ["Respuesta larga de la primera."])
        try await closeSecond()
        XCTAssertEqual(state.activeSessionId, first)
        XCTAssertTrue(voice.isTTSPlaying, "closing another session cut the reading")
        XCTAssertTrue(tts.hasPendingTTS, "closing another session dropped what waited to be read")
        try await hearEverything()
        XCTAssertEqual(voice.spoken, ["Respuesta larga de la primera.", "Otra respuesta de la primera."])
        XCTAssertEqual(state.voiceFSMState, .listeningReady)
        XCTAssertEqual(services.stops, 0, "closing another session stopped the voice services")
    }

    /// iPhone and iPad, and a remote engine's session on the Mac: `HostSessionFeed.closeSession` moves
    /// the screen first, with the closed session's machine still there.
    func testClosingOnTheIPhoneCutsTheReading() async throws {
        try await readInSecond()
        let engine = FakeEngine()
        engine.rpcResponder = { RPCResult(id: $0.id, result: [:]) }
        let client = EngineClient(configuration: engine.configuration())
        _ = await client.connect()
        let feed = HostSessionFeed(client: client)
        feed.appState = state
        feed.dispatcher = dispatcher
        feed.closeSession(second)
        try await settle()
        XCTAssertEqual(state.activeSessionId, first)
        XCTAssertFalse(voice.isTTSPlaying)
        XCTAssertFalse(tts.hasPendingTTS)
        try await readyTone()
        XCTAssertEqual(state.voiceFSMState, .listeningReady)

        // The last one: the screen goes to the list.
        state.updateSession(second) { $0.isRunning = false }
        turnStarts(in: first)
        reply("Respuesta de la primera.", in: first)
        try await settle()
        XCTAssertTrue(voice.isTTSPlaying)
        feed.closeSession(first)
        try await settle()
        XCTAssertNil(state.activeSessionId)
        XCTAssertFalse(voice.isTTSPlaying)
        XCTAssertFalse(tts.hasPendingTTS)
        XCTAssertEqual(state.voiceFSMState, .inactive)
        print("iPhone, last session closed: the capture stopped \(services.stops) times")
        await client.disconnect()
    }

    // MARK: Back in a session with a new reply

    private func times(_ text: String) -> Int { voice.spoken.filter { $0 == text }.count }

    /// Another session sounds; the one the user comes back to has a reply not heard, and nothing more comes.
    func testTheReplyThatWaitedIsReadOnce() async throws {
        try await readInSecond()
        reply("La que esperaba.", in: first)
        manager.selection.activeSessionId = first
        try await settle()
        try await readyTone()
        try await settle(.milliseconds(600))
        try await hearEverything()
        XCTAssertEqual(times("La que esperaba."), 1, "\(voice.spoken)")
    }

    /// The same, and its turn goes on: the next reply comes just after the user is back.
    func testAReplyThatComesJustAfterComingBackIsReadOnce() async throws {
        turnStarts(in: first)
        turnEnds(in: first)
        try await readInSecond()
        turnStarts(in: first)
        reply("Antes de volver.", in: first)
        manager.selection.activeSessionId = first
        try await settle(.milliseconds(200))
        reply("Nada más volver.", in: first)
        try await settle()
        turnEnds(in: first)
        try await settle(.milliseconds(400))
        try await hearEverything()
        XCTAssertEqual(times("Nada más volver."), 1, "\(voice.spoken)")
    }

    /// The same with the turn already over and voice listening: the reply waits in the machine for quiet.
    func testAReplyHeldJustAfterComingBackIsReadOnce() async throws {
        try await readInSecond()
        reply("Antes de volver.", in: first)
        manager.selection.activeSessionId = first
        try await settle(.milliseconds(200))
        XCTAssertEqual(machine?.state, .listeningReady)
        reply("Nada más volver.", in: first)
        try await settle(.milliseconds(600))
        try await hearEverything()
        XCTAssertEqual(times("Nada más volver."), 1, "\(voice.spoken)")
    }

    /// What was heard is decided by the engine's item id, never by the text: the reply read on coming
    /// back, and the next one with the same words, are both read.
    func testTwoRepliesWithTheSameTextAreBothRead() async throws {
        try await readInSecond()
        reply("Hecho.", in: first)
        manager.selection.activeSessionId = first
        try await settle()
        try await readyTone()
        try await settle(.milliseconds(600))
        try await hearEverything()
        XCTAssertEqual(times("Hecho."), 1, "\(voice.spoken)")
        turnStarts(in: first)
        reply("Hecho.", in: first)
        turnEnds(in: first)
        try await settle()
        try await hearEverything()
        XCTAssertEqual(times("Hecho."), 2, "\(voice.spoken)")
    }

    /// A reply heard as it came; the engine restarts while the user is in another session and the chat
    /// is its history again (`HostSessionFeed.applyHistory`): the same reply, under the engine's id.
    func testAReplyAlreadyHeardIsNotReadAgainAfterItsChatIsLoadedAgain() async throws {
        try await turnVoiceOn()
        let item = ChatItem(id: "a-1", sessionID: EngineID.wire(first), rev: 1, ts: 0, kind: .assistant,
                            assistant: ChatAssistant(text: "Ya la oí."))
        var translator = EngineSessionTranslator(appSessionId: first)
        turnStarts(in: first)
        translator.apply(chatItem: item).forEach(dispatcher.processEvent)
        try await settle()
        voice.end()
        try await settle()
        turnEnds(in: first)
        try await readyTone()
        XCTAssertEqual(times("Ya la oí."), 1)

        manager.selection.activeSessionId = second
        try await settle()
        try await readyTone()
        translator.forgetChatRevisions()
        HostSessionFeed.applyHistory([item], replaces: true, to: state, sessionId: first, translator: &translator)
        manager.selection.activeSessionId = first
        try await settle()
        try await readyTone()
        try await settle(.milliseconds(600))
        XCTAssertEqual(times("Ya la oí."), 1, "\(voice.spoken)")
    }

    func testInterruptedDictationWithOriginOpenedFirst() async throws {
        try await interruptedDictation(order: [first, second])
    }

    func testInterruptedDictationWithOriginOpenedLast() async throws {
        try await interruptedDictation(order: [second, first])
    }

    private func interruptedDictation(order: [UUID]) async throws {
        let engine = FakeEngine()
        let history = FakeChatHistory()
        let rows = order.map { id -> KoeWire.Session in
            var row = EngineSessionTranslatorTests.session(rev: 1, agentSessionID: id.uuidString)
            row.id = EngineID.wire(id)
            return row
        }
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: [rows[0]]))
            case RPCMethods.SessionSend.name:
                return RPCResult(id: rpc.id, result: ["item_id": rpc.params?["message_id"] ?? .string("")])
            case RPCMethods.TerminalSubscribe.name:
                return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                    buffer: Data(), cols: 80, rows: 24, driverClientID: "mac"))
            default:
                return history.answer(rpc)
            }
        }
        let client = EngineClient(configuration: engine.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        manager.unmountAll()
        manager.engineHost = EngineSessionHost { client }
        try await waitUntil(3, "first attachment") { manager.engineHost?.list?.feed(for: order[0]) != nil }
        let feed = try XCTUnwrap(manager.engineHost?.feed)
        engine.current?.deliver(Frame(SessionUpsert(session: rows[1]), seq: 1))
        try await waitUntil(3, "both histories") {
            manager.mounted.map(\.id) == order && feed.isAuthenticated &&
                order.allSatisfy { !feed.needsChatCatchUp($0) }
        }
        manager.selection.activeSessionId = first
        adapter.onSpeechInterruptedBySessionSwitch = { [weak manager] id, text in
            manager?.sendLocalPrompt(text, to: id, isVoice: true)
        }
        try await turnVoiceOn()
        let origin = try XCTUnwrap(machine)
        origin.send(.speechStarted)
        services.audioCapture.pendingTranscription = "Desde A"
        origin.send(.speechEnded(audioSamples: []))
        manager.selection.activeSessionId = second
        try await waitUntil(3, "speech reached A") { state.messages(for: first).contains { $0.type == .user && $0.status == .sent } }
        let sent = try XCTUnwrap(state.messages(for: first).first { $0.type == .user })
        XCTAssertFalse(state.messages(for: second).contains { $0.type == .user })
        let id = EngineID.wire(first)
        let permission = PendingPermission(requestID: "r-pending", toolUseID: "pending", tool: "Bash",
                                           message: EngineSessionTranslatorTests.permissionText, allowAlways: false)
        var row = try XCTUnwrap(rows.first { $0.id == id })
        row.rev = 2
        row.activity = .waitingPermission
        row.pendingPermission = permission
        engine.resyncResponder = { [row] _ in
            [Frame(SessionUpsert(session: row), seq: 2), Frame(ResyncComplete(lastSeq: 2, replayed: 1, gap: false))]
        }
        engine.current?.cut()
        try await waitUntil(3, "A waiting while B is selected") { state.sessions[first]?.isWaitingPermission == true }
        XCTAssertEqual(manager.selection.activeSessionId, second)
        row.rev = 3
        row.pendingPermission = nil
        row.activity = .working
        engine.current?.deliver(Frame(SessionUpsert(session: row), seq: 3))
        try await waitUntil(3, "answered elsewhere") { state.sessions[first]?.isWaitingPermission == false }
        let reply = ChatItem(id: "reply", sessionID: id, rev: 1, ts: 1, kind: .assistant,
                             assistant: ChatAssistant(text: "Respuesta de A."))
        engine.current?.deliver(Frame(ChatUpsert(item: reply), seq: 4))
        row.activity = .idle
        row.rev = 4
        engine.current?.deliver(Frame(SessionUpsert(session: row), seq: 5))
        try await waitUntil(3, "A finished") { feed.session(first)?.rev == 4 }
        manager.selection.activeSessionId = first
        engine.current?.deliver(Frame(ChatUpsert(item: reply), seq: 6))
        try await waitUntil(5, "reading the background reply") { times("Respuesta de A.") == 1 }
        try await hearEverything()
        XCTAssertEqual(times("Respuesta de A."), 1)
        XCTAssertEqual(state.messages(for: first).filter { $0.id == "reply" }.count, 1)
        let sends = try engine.transports.flatMap(\.sentFrames).compactMap { frame -> SessionSendParams? in
            guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.SessionSend.name else { return nil }
            return try rpc.params(RPCMethods.SessionSend.self)
        }
        XCTAssertEqual(sends.map(\.sessionID), [id])
        XCTAssertEqual(sends.map(\.messageID), [sent.id])
        XCTAssertNotNil(sends.first?.voice)
    }

    /// A permission whose prompt is cut, or does not sound, has not been heard: the first thing said reads it again.
    func testAPromptThatDoesNotSoundWholeIsNotHeard() async throws {
        try await turnVoiceOn()
        let machine = try XCTUnwrap(machine)
        voice.fails = true
        dispatcher.processEvent(.permissionRequested(sessionId: first, permission: PermissionInfo(
            requestId: "r", tool: "Bash", toolUseId: "t", message: "r")))
        try await waitUntil(3, "the prompt") { !voice.spoken.isEmpty }
        try await settle()
        XCTAssertEqual(machine.state, .awaitingPermission)
        XCTAssertEqual(machine.context.permissionPrompt, .unheard)

        voice.fails = false
        func say() { for event in [.speechStarted, .speechEnded(audioSamples: []), .transcriptionCompleted(text: "sí")]
            as [VoiceConversationEvent] { machine.send(event) } }
        say()
        try await waitUntil(3, "the prompt") { voice.isTTSPlaying }
        voice.end(played: false)
        try await waitUntil(3, "the cut") { machine.state == .awaitingPermission }
        XCTAssertEqual(machine.context.permissionPrompt, .unheard)

        say()
        try await waitUntil(3, "the prompt") { voice.isTTSPlaying }
        voice.end()
        try await waitUntil(3, "the prompt heard") { machine.state == .awaitingPermission }
        XCTAssertEqual(machine.context.permissionPrompt, .heard)
        XCTAssertEqual(Set(voice.spoken).count, 1)
        XCTAssertEqual(voice.spoken.count, 3)
    }

    /// The first session asks for a permission, or two parts of a question, and voice listens for the answer.
    private func hearPrompt(question: Bool) async throws {
        try await turnVoiceOn()
        let parts = ["Fruta", "Bebida"].map {
            AskUserQuestionItem(question: $0, header: $0, options: [AskUserQuestionOption(label: "Manzana")])
        }
        dispatcher.processEvent(.permissionRequested(sessionId: first, permission: PermissionInfo(
            requestId: "r", tool: "Bash", toolUseId: "t", message: "r",
            askUserQuestion: question ? AskUserQuestionData(questions: parts) : nil)))
        try await waitUntil(3, "the prompt") { voice.isTTSPlaying }
        voice.end()
        try await readyTone()
        XCTAssertEqual(machine?.state, .awaitingPermission)
        XCTAssertEqual(machine?.context.permissionPrompt, .heard)
    }

    private func answer(_ text: String, whileTranscribing: () -> Void = {}) {
        machine?.send(.speechStarted)
        machine?.send(.speechEnded(audioSamples: []))
        whileTranscribing()
        machine?.send(.transcriptionCompleted(text: text))
    }

    /// The call comes while the answer is transcribed.
    func testAnAnswerNotUnderstoodDuringACallIsAskedAgainOnceItEnds() async throws {
        for question in [false, true] {
            try await tearDown()
            try await setUp()
            try await hearPrompt(question: question)
            answer("patata") { services.onAudioInterrupted?() }
            try await settle()
            XCTAssertEqual(voice.spoken.count, 1, "nothing is said during the call")
            // Said again before it ends: it is asked once.
            answer("patata")
            try await settle()
            XCTAssertEqual(voice.spoken.count, 1)

            services.onAudioRecovered?()
            try await settle()
            XCTAssertEqual(voice.spoken.count, 2)
            XCTAssertEqual(machine?.state, .speaking)
            voice.end()
            try await readyTone()
            XCTAssertEqual(machine?.state, .awaitingPermission)
            XCTAssertEqual(voice.spoken.count, 2, "once")
        }
    }

    /// The part was answered elsewhere during the call: only the next one is read.
    func testAPartAnsweredDuringACallIsNotAskedAgain() async throws {
        try await hearPrompt(question: true)
        answer("patata") { services.onAudioInterrupted?() }
        state.updateSession(first) { $0.pendingAskUserQuestion?.currentIndex = 1 }
        machine?.reconcilePermission()
        services.onAudioRecovered?()
        try await settle()
        voice.end()
        try await readyTone()
        XCTAssertEqual(voice.spoken.count, 2)
        XCTAssertTrue(voice.spoken.last?.contains("Bebida") == true, "\(voice.spoken)")
    }

    func testAReplyThatComesDuringACallIsReadOnceItEnds() async throws {
        for isMuted in [false, true] {
            try await tearDown()
            try await setUp()
            try await turnVoiceOn()
            turnStarts(in: first)
            services.onAudioInterrupted?()
            reply("Respuesta.", in: first)
            try await settle()
            XCTAssertEqual(voice.spoken, [])
            if isMuted { dispatcher.dispatch(.toggleSpeaker) }
            services.onAudioRecovered?()
            try await settle()
            XCTAssertEqual(voice.spoken, isMuted ? [] : ["Respuesta."])
        }
    }

    func testWhatWaitsForTheCallToEndGoesWithItsSession() async throws {
        try await turnVoiceOn()
        turnStarts(in: first)
        services.onAudioInterrupted?()
        reply("Respuesta de la primera.", in: first)
        manager.selection.activeSessionId = second
        try await settle()
        services.onAudioRecovered?()
        try await settle()
        XCTAssertEqual(voice.spoken, [])
    }

    /// The buttons and the text field say what the voice does not, and the mic goes on.
    func testAnAnswerNotUnderstoodWithTheSpeakerMutedSaysNothingAndListens() async throws {
        for question in [false, true] {
            try await tearDown()
            try await setUp()
            try await hearPrompt(question: question)
            dispatcher.dispatch(.toggleSpeaker)
            let resumes = services.resumes
            answer("patata")
            try await settle()
            XCTAssertEqual(voice.spoken.count, 1)
            XCTAssertEqual(machine?.state, .awaitingPermission)
            XCTAssertEqual(services.resumes, resumes + 1)

            dispatcher.dispatch(.toggleSpeaker)
            answer("patata")
            try await settle()
            XCTAssertEqual(voice.spoken.count, 2)
        }
    }

    /// iPhone and iPad, through the feed (`HostSessionFeed`): only the chat on screen is live, and what
    /// came meanwhile is its history when the user comes back.
    func testOnTheIPhoneNoReplyIsReadTwice() async throws {
        let engine = FakeEngine()
        let log = ChatLog()
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.ChatHistory.name, let params = try? rpc.params(RPCMethods.ChatHistory.self) else {
                return RPCResult(id: rpc.id, result: [:])
            }
            return RPCResult(id: rpc.id, RPCMethods.ChatHistory.self, result: log.page(of: params.sessionID, after: params.after))
        }
        let client = EngineClient(configuration: engine.configuration())
        _ = await client.connect()
        let feed = HostSessionFeed(client: client)
        feed.appState = state
        feed.dispatcher = dispatcher
        feed.start()
        try await waitUntil(3, "the feed sees the connection") { feed.isAuthenticated }
        // The list is beside the chat, as on the iPad.
        feed.list([first, second])
        func show(_ id: UUID) { manager.selection.activeSessionId = id; feed.show(id) }
        func live(_ id: String, _ text: String, in session: UUID) {
            let item = ChatItem(id: id, sessionID: EngineID.wire(session), rev: 1, ts: Int64(log.count), kind: .assistant,
                                assistant: ChatAssistant(text: text))
            log.add(item)
            feed.received(item)
        }
        show(first)
        try await settle()
        try await turnVoiceOn()
        turnStarts(in: first)
        live("a-1", "Primera.", in: first)
        try await settle()
        voice.end()
        try await settle()
        turnEnds(in: first)
        try await readyTone()
        show(second)
        try await readyTone()
        turnStarts(in: second)
        live("b-1", "De la segunda.", in: second)
        try await settle()
        XCTAssertTrue(voice.isTTSPlaying)
        // The first one answers while the second is read; the user comes back, and another reply comes at once.
        turnStarts(in: first)
        live("a-2", "Mientras no estaba.", in: first)
        show(first)
        try await settle(.milliseconds(200))
        live("a-3", "Nada más volver.", in: first)
        turnEnds(in: first)
        try await settle(.milliseconds(400))
        try await hearEverything()
        for text in ["Primera.", "Mientras no estaba.", "Nada más volver."] {
            XCTAssertLessThanOrEqual(times(text), 1, "\(text): \(voice.spoken)")
        }
        print("iPhone heard:", voice.spoken)
        await client.disconnect()
    }
}

/// The engine's chats, as `chat.history` serves them: the cursor is a position in the session's.
private final class ChatLog: @unchecked Sendable {
    private let lock = NSLock()
    private var items: [ChatItem] = []
    var count: Int { lock.withLock { items.count } }
    func add(_ item: ChatItem) { lock.withLock { items.append(item) } }
    func page(of session: String, after: String?) -> ChatHistoryResult {
        lock.withLock {
            let chat = items.filter { $0.sessionID == session }
            let start = min(after.flatMap(Int.init) ?? 0, chat.count)
            return ChatHistoryResult(items: Array(chat[start...]), hasMore: false, cursor: chat.isEmpty ? nil : String(chat.count))
        }
    }
}
