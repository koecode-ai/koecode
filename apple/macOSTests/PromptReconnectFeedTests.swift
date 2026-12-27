// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Combine
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A prompt sent from the iPhone or the iPad (`HostSessionFeed`) whose connection drops before
/// the engine answers its `session.send`: the device still took the engine as connected (the
/// network changed under it), so the prompt went out rather than to the outbox. It goes back to
/// the outbox, «En cola», and goes out by itself on the next connection, once, with the same
/// `message_id`; nothing says it was not sent. Over the in-memory engine.
@MainActor
final class PromptReconnectFeedTests: XCTestCase {
    private let s = UUID()
    private var engine: FakeEngine!
    private var client: EngineClient!
    private var state: AppState!
    private var dispatcher: ActionDispatcher!
    private var feed: HostSessionFeed!
    /// Whether the engine answers `session.send`; when false the call waits.
    private let answersSends = LockedFlag(true)
    /// What the engine answers `session.send` with, when it answers.
    private let refusesSends = LockedFlag(false)

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        let answersSends = answersSends
        let refusesSends = refusesSends
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.SessionSend.name else { return RPCResult(id: rpc.id, result: [:]) }
            guard answersSends.value else { return nil }
            if refusesSends.value {
                return RPCResult(id: rpc.id, error: RPCError(code: .notFound, message: "session: not found"))
            }
            guard case .string(let messageId)? = rpc.params?["message_id"] else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.SessionSend.self, result: SessionSendResult(itemID: messageId))
        }
        engine.resyncResponder = { resync in [Frame(ResyncComplete(lastSeq: resync.lastSeq, replayed: 0, gap: false))] }
        client = EngineClient(configuration: engine.configuration {
            $0.reconnectInitialDelay = .milliseconds(20)
            $0.reconnectMaxDelay = .milliseconds(20)
        })
        let connected = await client.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")

        state = AppState()
        state.upsertSession(SessionSnapshot(id: s))
        state.activeSessionId = s
        dispatcher = ActionDispatcher(state: state)
        dispatcher.chatEventHandler = ChatEventHandler(appState: state)
        feed = HostSessionFeed(client: client)
        feed.appState = state
        feed.dispatcher = dispatcher
        feed.start()
        try await waitUntil(3, "the feed takes the connection") { self.feed.isAuthenticated }
    }

    override func tearDown() async throws {
        feed?.stop()
        await client?.disconnect()
        client = nil
        engine = nil
        feed = nil
        try await super.tearDown()
    }

    private func sends(on transport: EngineTransportDouble? = nil) -> [String] {
        (transport.map { [$0] } ?? engine.transports).flatMap(\.sentFrames).compactMap { frame in
            guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.SessionSend.name,
                  case .string(let id)? = rpc.params?["message_id"] else { return nil }
            return id
        }
    }

    private func status(_ messageId: String) -> MessageStatus? {
        state.messages(for: s).first { $0.id == messageId }?.status
    }

    private func notSentLines() -> [String] {
        state.messages(for: s).filter { $0.type == .info }.map(\.text)
            .filter { $0 == L10n.engineActionNotConnected }
    }

    /// From Wi-Fi to mobile data with a prompt on its way: the connection drops, the app
    /// reconnects, and the prompt must not stay unsent.
    func testAPromptWhoseConnectionDropsGoesOutOnceOnTheNextConnection() async throws {
        try await checkInterruptedSend()
    }

    func testOpenChatsRetryTheSendWithoutStartingAnotherVoiceTurn() async throws {
        feed.stop()
        feed = HostSessionFeed(client: client, scope: .allOpen)
        feed.appState = state
        feed.dispatcher = dispatcher
        feed.followOpenSessions([s])
        feed.start()
        try await waitUntil(3, "the feed takes the connection") { self.feed.isAuthenticated }
        var turns = 0
        let observation = dispatcher.eventPublisher.sink { event in
            if case .userMessage = event.type { turns += 1 }
        }
        defer { observation.cancel() }
        try await checkInterruptedSend()
        XCTAssertEqual(turns, 1)
    }

    private func checkInterruptedSend() async throws {
        answersSends.value = false
        let first = try XCTUnwrap(engine.current)
        let messageId = try XCTUnwrap(feed.sendPrompt("ábreme una página", to: s, isVoice: true))
        XCTAssertEqual(status(messageId), .sending)
        try await waitUntil(3, "the prompt goes out on the first connection") { self.sends(on: first) == [messageId] }

        // The network changes: the connection breaks with the prompt unanswered.
        answersSends.value = true
        first.cut()
        try await waitUntil(5, "a new connection") { self.engine.current !== first && self.feed.isAuthenticated }
        let second = try XCTUnwrap(engine.current)

        try await waitUntil(5, "the prompt goes out again on its own") { self.status(messageId) == .sent }
        XCTAssertEqual(sends(on: second), [messageId], "once, with the same message id")
        XCTAssertEqual(sends(), [messageId, messageId], "the engine takes a resent message id once")
        XCTAssertEqual(notSentLines(), [], "nothing says it was not sent")
        XCTAssertEqual(state.messages(for: s).filter { $0.type == .user }.count, 1, "one row in the chat")
    }

    /// Several prompts lost by the same drop go out on the next connection in the order they
    /// were written.
    func testPromptsLostByADropGoOutInTheirOrder() async throws {
        answersSends.value = false
        let first = try XCTUnwrap(engine.current)
        let one = try XCTUnwrap(feed.sendPrompt("uno", to: s, isVoice: false))
        let two = try XCTUnwrap(feed.sendPrompt("dos", to: s, isVoice: false))
        try await waitUntil(3, "both go out") { self.sends(on: first).count == 2 }

        answersSends.value = true
        first.cut()
        try await waitUntil(5, "both sent again") { self.status(one) == .sent && self.status(two) == .sent }
        let second = try XCTUnwrap(engine.current)
        XCTAssertEqual(sends(on: second), [one, two])
    }

    /// A prompt the engine refuses is not sent again: «No enviado», and its turn is not
    /// waited for.
    func testAPromptTheEngineRefusesIsMarkedNotSent() async throws {
        refusesSends.value = true
        let messageId = try XCTUnwrap(feed.sendPrompt("hola", to: s, isVoice: true))
        try await waitUntil(3, "the refusal") { self.status(messageId) == .failed }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(sends(), [messageId], "not sent again")
    }
}

/// A flag the fake engine's responder reads from its own thread.
private final class LockedFlag: @unchecked Sendable {
    private let lock = NSLock()
    private var _value: Bool
    init(_ value: Bool) { _value = value }
    var value: Bool {
        get { lock.withLock { _value } }
        set { lock.withLock { _value = newValue } }
    }
}
