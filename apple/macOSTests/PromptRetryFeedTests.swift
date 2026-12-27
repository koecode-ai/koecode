// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// «Reintentar» under a prompt «No enviado» on the iPhone, the iPad and the Mac's remote engines,
/// through `ActionDispatcher` and `HostSessionFeed` over the in-memory engine: the prompt goes again
/// as `session.send` under its own `message_id`; without the engine it waits «En cola»; a row that
/// is not «No enviado» does not go again.
@MainActor
final class PromptRetryFeedTests: XCTestCase {
    private let appId = UUID()
    private var engine: FakeEngine!
    private var client: EngineClient!
    private var state: AppState!
    private var dispatcher: ActionDispatcher!
    private var feed: HostSessionFeed!

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        engine.rpcResponder = { rpc in
            if rpc.method == RPCMethods.SessionSend.name {
                return RPCResult(id: rpc.id, result: ["item_id": rpc.params?["message_id"] ?? .string("")])
            }
            return RPCResult(id: rpc.id, result: [:])
        }
        client = EngineClient(configuration: engine.configuration())
        let connected = await client.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
        state = AppState()
        state.upsertSession(SessionSnapshot(id: appId))
        state.activeSessionId = appId
        dispatcher = ActionDispatcher(state: state)
        dispatcher.chatEventHandler = ChatEventHandler(appState: state)
        feed = HostSessionFeed(client: client)
        feed.appState = state
        feed.dispatcher = dispatcher
        // As `HostConnection.attach(dispatcher:)` wires it.
        dispatcher.onRetryPrompt = { [weak feed] sessionId, messageId in feed?.retryPrompt(messageId, in: sessionId) }
    }

    override func tearDown() async throws {
        await client?.disconnect()
        client = nil
        engine = nil
        feed = nil
        try await super.tearDown()
    }

    private func prompt(_ id: String, status: MessageStatus) {
        state.appendMessageBeforeThinking(ChatMessage(id: id, text: "hola", type: .user, status: status), for: appId)
    }

    private func status(_ id: String) -> MessageStatus? {
        state.messages(for: appId).first { $0.id == id }?.status
    }

    private func sentPrompts() throws -> [SessionSendParams] {
        try engine.transports.flatMap(\.sentFrames).compactMap { frame in
            guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.SessionSend.name else { return nil }
            return try rpc.params(RPCMethods.SessionSend.self)
        }
    }

    func testAPromptNotSentGoesAgainUnderItsOwnId() async throws {
        feed.start()
        try await waitUntil(3, "the feed sees the connection") { self.feed.isAuthenticated }
        prompt("m-1", status: .failed)

        dispatcher.dispatch(.retryPrompt(sessionId: appId, messageId: "m-1"))
        XCTAssertEqual(status("m-1"), .sending, "it leaves «No enviado» at once")
        try await waitUntil(3, "session.send goes out") { (try? self.sentPrompts().count) == 1 }
        let sent = try XCTUnwrap(sentPrompts().first)
        XCTAssertEqual(sent.messageID, "m-1")
        XCTAssertEqual(sent.text, "hola")
        try await waitUntil(3, "the engine took it") { self.status("m-1") == .sent }
        XCTAssertEqual(state.messages(for: appId).filter { $0.type == .user }.count, 1, "the same row, not a new one")
    }

    private func listening() throws -> VoiceConversationController {
        let voice = try XCTUnwrap(dispatcher.voiceFSMAdapter?.controller(for: appId))
        voice.send(.userActivatedVoice)
        voice.send(.servicesReady)
        voice.send(.readyToneCompleted)
        return voice
    }

    func testOfflinePromptOnlyAnnouncedWhenAbandoned() throws {
        let voice = try listening()
        let id = try XCTUnwrap(feed.sendPrompt("offline", isVoice: true))
        XCTAssertEqual(status(id), .queued)
        XCTAssertFalse(voice.context.hasUnsentNotice)
        feed.stop()
        XCTAssertEqual(status(id), .failed)
        XCTAssertTrue(voice.context.hasUnsentNotice)
    }

    func testTerminalDraftRefusalReturnsTheTextToTheField() async throws {
        let speech = MockTTSService()
        dispatcher.voiceFSMAdapter?.speechOverride = speech
        let voice = try listening()
        let drafts = ChatDrafts<UUID>()
        dispatcher.promptDrafts = { _ in drafts }
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.SessionSend.name else { return RPCResult(id: rpc.id, result: [:]) }
            let detail = TextType(code: "session_input_in_use", text: "input")
            return RPCResult(id: rpc.id, error: RPCError(code: .conflict, message: "input", detail: detail))
        }
        feed.start()
        try await waitUntil(3, "the feed sees the connection") { self.feed.isAuthenticated }
        let id = try XCTUnwrap(feed.sendPrompt("hello", isVoice: true))
        try await waitUntil(3, "the editor recovers the prompt") { drafts.draft(for: self.appId) == "hello" }
        XCTAssertNil(status(id))
        let second = try XCTUnwrap(feed.sendPrompt("next", isVoice: true))
        try await waitUntil(3, "the retry stays in chat") { self.status(second) == .failed }
        XCTAssertEqual(drafts.draft(for: appId), "hello")
        voice.send(.heldResponsesFlushDue)
        XCTAssertEqual(speech.spokenTexts, [Spoken.messageNotSent(language: "en")])
    }

    func testWithoutTheEngineItWaitsInTheQueue() {
        prompt("m-1", status: .failed)
        dispatcher.dispatch(.retryPrompt(sessionId: appId, messageId: "m-1"))
        XCTAssertEqual(status("m-1"), .queued)
        XCTAssertNil(ThreadDeliveryMark(.queued)?.retryTitle)
    }

    func testOnlyAPromptNotSentGoesAgain() async throws {
        feed.start()
        try await waitUntil(3, "the feed sees the connection") { self.feed.isAuthenticated }
        for (id, status) in [("m-sent", MessageStatus.sent), ("m-queued", .queued), ("m-cancelled", .cancelled)] {
            prompt(id, status: status)
            dispatcher.dispatch(.retryPrompt(sessionId: appId, messageId: id))
            XCTAssertEqual(self.status(id), status, id)
        }
        XCTAssertFalse(feed.retryPrompt("missing", in: appId))
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(try sentPrompts().isEmpty)
    }
}
