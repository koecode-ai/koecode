// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// Catching up the chat on the iPhone/iPad: the chat of `HostSessionFeed` over the in-memory engine. A chat the user comes back to, a new
/// connection and a load that failed get what they missed with `chat.history {after}`; every
/// item shows once, and a load left behind by a newer one reaches no chat.
@MainActor
final class ChatCatchUpFeedTests: XCTestCase {
    private let s = UUID()
    private let t = UUID()
    private let u = UUID()
    private var engine: FakeEngine!
    private var history: FakeChatHistory!
    private var client: EngineClient!
    private var state: AppState!
    private var dispatcher: ActionDispatcher!
    private var chat: ChatEventHandler!
    private var tts: MockTTSService!
    private var feed: HostSessionFeed!

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        let history = FakeChatHistory()
        self.history = history
        engine.rpcResponder = { history.answer($0) }
        engine.resyncResponder = { resync in [Frame(ResyncComplete(lastSeq: resync.lastSeq, replayed: 0, gap: false))] }
        client = EngineClient(configuration: engine.configuration {
            $0.reconnectInitialDelay = .milliseconds(20)
            $0.reconnectMaxDelay = .milliseconds(20)
        })
        let connected = await client.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")

        state = AppState()
        for id in [s, t, u] { state.upsertSession(SessionSnapshot(id: id)) }
        dispatcher = ActionDispatcher(state: state)
        tts = MockTTSService()
        chat = ChatEventHandler(appState: state)
        dispatcher.chatEventHandler = chat
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        feed = HostSessionFeed(client: client)
        feed.appState = state
        feed.dispatcher = dispatcher
        feed.start()
    }

    override func tearDown() async throws {
        feed?.stop()
        await client?.disconnect()
        client = nil
        engine = nil
        feed = nil
        try await super.tearDown()
    }

    // MARK: Helpers

    private func wire(_ id: UUID) -> String { EngineID.wire(id) }

    private func user(_ id: String, _ text: String, in session: UUID, rev: Int64 = 1,
                      delivery: ChatUserDelivery = .received) -> ChatItem {
        ChatItem(id: id, sessionID: wire(session), rev: rev, ts: 0, kind: .user,
                 user: ChatUser(text: text, voice: false, delivery: delivery))
    }

    private func answer(_ id: String, _ text: String, in session: UUID, rev: Int64 = 1) -> ChatItem {
        ChatItem(id: id, sessionID: wire(session), rev: rev, ts: 0, kind: .assistant,
                 assistant: ChatAssistant(text: text))
    }

    private func texts(_ session: UUID) -> [String] { state.messages(for: session).map(\.text) }

    private func sent(_ method: String, on transport: EngineTransportDouble? = nil) -> [RPC] {
        (transport.map { [$0] } ?? engine.transports).flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    private func histories(of session: UUID, on transport: EngineTransportDouble? = nil) -> [RPC] {
        sent(RPCMethods.ChatHistory.name, on: transport).filter { $0.params?["session_id"] == .string(wire(session)) }
    }

    private func after(_ rpc: RPC) -> String? {
        if case .string(let value)? = rpc.params?["after"] { return value }
        return nil
    }

    private func settle() async throws {
        try await Task.sleep(for: .milliseconds(100))
    }

    /// Shows `session` and waits for its chat to hold `count` messages.
    private func show(_ session: UUID, until count: Int) async throws {
        feed.show(session)
        try await waitUntil(3, "\(count) messages, has \(texts(session))") { texts(session).count == count }
    }

    private func reconnect() async throws -> EngineTransportDouble {
        let first = engine.current
        first?.cut()
        try await waitUntil(3, "a new connection") { engine.transports.count >= 2 && engine.current !== first }
        return try XCTUnwrap(engine.current)
    }

    // MARK: Coming back to a chat

    func testComingBackToAChatAsksForWhatItMissedOnceAndInOrder() async throws {
        history.add(user("p-1", "hola", in: s), answer("a-1", "Recibido: hola", in: s))
        history.add(answer("t-1", "en T", in: t))
        try await show(s, until: 2)
        XCTAssertNil(after(try XCTUnwrap(histories(of: s).last)), "a first load has no cursor")
        let firstCursor = history.newestCursor(wire(s))

        try await show(t, until: 1)
        // S talks while T is shown: nothing of it arrives (it is not watched). Its prompt
        // changes too.
        history.add(user("p-2", "otra", in: s), answer("a-2", "Recibido: otra", in: s),
                    user("p-1", "hola", in: s, rev: 2, delivery: .delivered))
        history.pageSize = 2

        let watches = sent(RPCMethods.ChatWatch.name).count
        let before = histories(of: s).count
        tts.speakCalled = nil
        try await show(s, until: 4)
        try await settle()

        let watch = try XCTUnwrap(sent(RPCMethods.ChatWatch.name).dropFirst(watches).first)
        XCTAssertEqual(watch.params?["session_ids"], .array([.string(wire(s))]))
        let asked = Array(histories(of: s).dropFirst(before))
        XCTAssertEqual(asked.count, 2, "pages while has_more")
        XCTAssertEqual(after(asked[0]), firstCursor, "from the newest cursor it held of S")
        XCTAssertNotNil(after(asked[1]))
        XCTAssertNotEqual(after(asked[1]), firstCursor)

        XCTAssertEqual(texts(s), ["hola", "Recibido: hola", "otra", "Recibido: otra"])
        XCTAssertEqual(state.messages(for: s).first?.status, .delivered, "changed in its place")
        XCTAssertNil(tts.speakCalled, "a catch-up is not read aloud")
        XCTAssertFalse(state.sessions[s]?.isProcessing ?? false, "nor changes the session's state")
        XCTAssertEqual(texts(t), ["en T"])
    }

    /// The chat already shown asks for nothing.
    func testShowingTheShownChatAgainAsksForNothing() async throws {
        history.add(answer("a-1", "uno", in: s))
        try await show(s, until: 1)
        let watches = sent(RPCMethods.ChatWatch.name).count
        let asked = sent(RPCMethods.ChatHistory.name).count
        feed.show(s)
        try await settle()
        XCTAssertEqual(sent(RPCMethods.ChatWatch.name).count, watches)
        XCTAssertEqual(sent(RPCMethods.ChatHistory.name).count, asked)
    }

    /// More missed than the page limit lets through: what came shows, and the next occasion
    /// goes on from where it stopped.
    func testACatchUpStopsAtThePageLimitAndGoesOnTheNextTime() async throws {
        history.add(answer("a-0", "m0", in: s))
        try await show(s, until: 1)
        feed.show(nil)
        let missed = EngineChatCatchUp.maxPages + 2
        for index in 1...missed { history.add(answer("a-\(index)", "m\(index)", in: s)) }
        history.pageSize = 1

        let before = histories(of: s).count
        try await show(s, until: 1 + EngineChatCatchUp.maxPages)
        try await settle()
        XCTAssertEqual(histories(of: s).count - before, EngineChatCatchUp.maxPages)

        // Still pending: showing it again goes on, with no need to leave it.
        feed.show(s)
        try await waitUntil(3, "the rest: \(texts(s).count)") { texts(s).count == 1 + missed }
        XCTAssertEqual(texts(s), (0...missed).map { "m\($0)" })
    }

    // MARK: A catch-up that fails

    func testACatchUpThatFailsIsRepeatedFromTheSameCursor() async throws {
        history.add(answer("a-1", "uno", in: s))
        try await show(s, until: 1)
        let cursor = history.newestCursor(wire(s))
        feed.show(t)
        try await settle()
        history.add(answer("a-2", "dos", in: s))

        history.failsHistory = true
        var before = histories(of: s).count
        feed.show(s)
        try await waitUntil(3, "the failed catch-up") { histories(of: s).count > before }
        try await settle()
        XCTAssertEqual(texts(s), ["uno"], "nothing lost, nothing added")
        XCTAssertFalse(state.historyLoadingSessionIds.contains(s))

        // The next time S is shown.
        history.failsHistory = false
        before = histories(of: s).count
        feed.show(s)
        try await waitUntil(3, "the missed answer: \(texts(s))") { texts(s) == ["uno", "dos"] }
        XCTAssertEqual(after(try XCTUnwrap(histories(of: s).dropFirst(before).first)), cursor, "the same after")

        // Complete now: showing it again asks for nothing.
        before = histories(of: s).count
        feed.show(s)
        try await settle()
        XCTAssertEqual(histories(of: s).count, before)
    }

    func testACatchUpThatFailedIsRepeatedOnTheNextConnection() async throws {
        history.add(answer("a-1", "uno", in: s))
        try await show(s, until: 1)
        let cursor = history.newestCursor(wire(s))
        feed.show(t)
        try await settle()
        history.add(answer("a-2", "dos", in: s))
        history.failsHistory = true
        let before = histories(of: s).count
        feed.show(s)
        try await waitUntil(3, "the failed catch-up") { histories(of: s).count > before }
        try await settle()

        history.failsHistory = false
        let second = try await reconnect()
        try await waitUntil(3, "the missed answer: \(texts(s))") { texts(s) == ["uno", "dos"] }
        XCTAssertEqual(after(try XCTUnwrap(histories(of: s, on: second).first)), cursor)
    }

    // MARK: A new connection

    func testANewConnectionGetsTheLastWatchAndCatchesTheShownChatUp() async throws {
        history.add(user("p-1", "hola", in: s), answer("a-1", "Recibido: hola", in: s))
        try await show(s, until: 2)
        let cursor = history.newestCursor(wire(s))

        history.add(answer("a-2", "durante el corte", in: s))
        let second = try await reconnect()
        try await waitUntil(3, "the answer of the cut: \(texts(s))") { texts(s).count == 3 }
        try await settle()

        let watch = try XCTUnwrap(sent(RPCMethods.ChatWatch.name, on: second).last)
        XCTAssertEqual(watch.params?["session_ids"], .array([.string(wire(s))]))
        let asked = histories(of: s, on: second)
        XCTAssertFalse(asked.isEmpty)
        XCTAssertTrue(asked.allSatisfy { after($0) == cursor }, "\(asked.map(\.params))")
        XCTAssertEqual(texts(s), ["hola", "Recibido: hola", "durante el corte"])
    }

    /// A gap (`resync_complete {gap: true}`) catches the shown chat up too, once each item.
    func testAGapCatchesTheShownChatUp() async throws {
        history.add(answer("a-1", "uno", in: s))
        try await show(s, until: 1)
        history.add(answer("a-2", "dos", in: s))
        engine.resyncResponder = { resync in [Frame(ResyncComplete(lastSeq: resync.lastSeq, replayed: 0, gap: true))] }
        _ = try await reconnect()
        try await waitUntil(3, "the answer of the gap: \(texts(s))") { texts(s).count == 2 }
        try await settle()
        XCTAssertEqual(texts(s), ["uno", "dos"])
    }

    // MARK: Another run of the engine

    func testResetWithinTheSameRunReplacesHistoryAndKeepsPendingPrompts() async throws {
        history.add(answer("old", "old", in: s))
        try await show(s, until: 1)
        feed.show(nil)
        state.appendMessageBeforeThinking(ChatMessage(id: "mine", text: "pending", type: .user, status: .sending),
                                          for: s)
        let count = histories(of: s).count
        history.reset()
        history.add(answer("new", "new", in: s))
        // The connection stays in the same run. Only the RPC signals a lost cursor.
        feed.show(s)
        try await waitUntil(3, "replacement history") { texts(s) == ["new", "pending"] }
        XCTAssertEqual(histories(of: s).count, count + 1)
    }

    func testAnotherRunOfTheEngineReplacesTheChatWithItsNewestPage() async throws {
        history.add(answer("a-1", "antes", in: s))
        try await show(s, until: 1)
        // A prompt this app sent that the engine does not hold yet.
        state.appendMessageBeforeThinking(ChatMessage(id: "mine", text: "sin confirmar", type: .user, status: .sending),
                                          for: s)

        let oldCursor = try XCTUnwrap(history.newestCursor(wire(s)))
        history.reset()
        history.add(answer("b-1", "después", in: s))
        engine.welcome = FakeEngine.makeWelcome(bootID: "boot-2")
        let second = try await reconnect()
        try await waitUntil(3, "the new run's chat: \(texts(s))") { texts(s) == ["después", "sin confirmar"] }
        // The old run's cursor goes as `after`, and the new run answers it with
        // its newest page, which is not paged on (the connection and its resync may each ask).
        let asked = histories(of: s, on: second)
        XCTAssertFalse(asked.isEmpty)
        XCTAssertTrue(asked.allSatisfy { after($0) == oldCursor }, "\(asked.map(\.params))")
    }

    // MARK: Quick changes

    func testQuickChangesLeaveNoItemInAnotherChatAndNoChatFalselyComplete() async throws {
        history.add(answer("s-1", "en S", in: s))
        history.add(answer("t-1", "en T", in: t))
        history.add(answer("u-1", "en U", in: u))
        try await show(s, until: 1)
        history.add(answer("s-2", "más en S", in: s))
        feed.show(u)
        try await waitUntil(3, "U loaded") { texts(u) == ["en U"] }

        // S → T → U before any load ends: the engine answers them late, the oldest last.
        history.add(answer("u-2", "más en U", in: u))
        history.holdsHistory = true
        let held = sent(RPCMethods.ChatHistory.name).count
        feed.show(s)
        feed.show(t)
        feed.show(u)
        try await waitUntil(3, "three loads asked") { sent(RPCMethods.ChatHistory.name).count == held + 3 }
        let asked = Array(sent(RPCMethods.ChatHistory.name).dropFirst(held))
        history.holdsHistory = false
        for rpc in asked.reversed() {
            engine.current?.deliver(Frame(try XCTUnwrap(history.answer(rpc))))
        }
        try await waitUntil(3, "U complete: \(texts(u))") { texts(u) == ["en U", "más en U"] }
        try await settle()

        XCTAssertEqual(texts(s), ["en S"], "the load left behind reached no chat")
        XCTAssertTrue(texts(t).isEmpty)
        XCTAssertEqual(sent(RPCMethods.ChatWatch.name).last?.params?["session_ids"], .array([.string(wire(u))]))

        // S and T complete when they are shown again; S from its cursor.
        var before = histories(of: s).count
        try await show(s, until: 2)
        XCTAssertEqual(texts(s), ["en S", "más en S"])
        XCTAssertNotNil(after(try XCTUnwrap(histories(of: s).dropFirst(before).first)))
        before = histories(of: t).count
        try await show(t, until: 1)
        XCTAssertNil(after(try XCTUnwrap(histories(of: t).dropFirst(before).first)), "T never loaded")
        XCTAssertEqual(texts(u), ["en U", "más en U"])
    }

    /// A live item that the catch-up also brings shows once.
    func testRestartHistoryCannotEraseAnAcknowledgedSendOrConsumeALiveReply() async throws {
        feed.stop()
        feed = HostSessionFeed(client: client, scope: .allOpen)
        feed.appState = state
        feed.dispatcher = dispatcher
        feed.followOpenSessions([s])
        let log = try XCTUnwrap(history)
        engine.rpcResponder = { rpc in
            if rpc.method == RPCMethods.SessionSend.name {
                return RPCResult(id: rpc.id, result: ["item_id": rpc.params?["message_id"] ?? .string("")])
            }
            return log.answer(rpc)
        }
        var spokenEvents: [String] = []
        feed.onEvent = { event in
            if case .agentResponse(let text, _) = event.type { spokenEvents.append(text) }
        }
        feed.start()
        try await waitUntil(3, "initial history") { feed.isAuthenticated && !feed.needsChatCatchUp(s) }
        history.holdsHistory = true
        engine.welcome = FakeEngine.makeWelcome(bootID: "boot-2")
        let transport = try await reconnect()
        try await waitUntil(3, "replacement requested") { histories(of: s, on: transport).count == 1 }
        let request = try XCTUnwrap(histories(of: s, on: transport).first)
        let message = try XCTUnwrap(feed.sendPrompt("hello", to: s, isVoice: true))
        try await waitUntil(3, "send acknowledged before history") {
            state.messages(for: s).contains { $0.id == message && $0.status == .sent }
        }
        history.holdsHistory = false
        transport.deliver(Frame(try XCTUnwrap(history.answer(request))))
        try await waitUntil(3, "replacement applied") { !feed.needsChatCatchUp(s) }
        XCTAssertEqual(state.messages(for: s).filter { $0.id == message }.count, 1)

        history.holdsHistory = true
        let next = try await reconnect()
        try await waitUntil(3, "catch-up requested") { histories(of: s, on: next).count == 1 }
        let reply = answer("a", "answer", in: s)
        feed.received(reply)
        history.add(reply)
        history.holdsHistory = false
        let catchUp = try XCTUnwrap(histories(of: s, on: next).first)
        next.deliver(Frame(try XCTUnwrap(history.answer(catchUp))))
        try await waitUntil(3, "catch-up finished") { !feed.needsChatCatchUp(s) }
        feed.received(reply)
        XCTAssertEqual(spokenEvents, ["answer"])
        XCTAssertEqual(texts(s).filter { $0 == "answer" }.count, 1)
    }

    func testOnlyOpenChatsLoadHistoryInALargeSessionList() async throws {
        feed.stop()
        let sessions = (0..<210).map { _ in UUID() }
        let open = Set(sessions.prefix(30))
        for id in sessions {
            state.upsertSession(SessionSnapshot(id: id))
            history.add(answer("first", "reply", in: id))
        }
        feed = HostSessionFeed(client: client, scope: .allOpen)
        feed.appState = state
        feed.followOpenSessions(open)
        feed.start()
        try await waitUntil(5, "open chats loaded") { open.allSatisfy { texts($0) == ["reply"] } }
        XCTAssertEqual(sent(RPCMethods.ChatHistory.name).count, open.count)
        XCTAssertTrue(sessions.dropFirst(30).allSatisfy { texts($0).isEmpty })
        XCTAssertTrue(sent(RPCMethods.SessionStart.name).isEmpty)
    }

    func testOpenChatsKeepTheirOwnLoadsAndCursorsAcrossSelectionAndReconnect() async throws {
        feed.stop()
        feed = HostSessionFeed(client: client, scope: .allOpen)
        feed.appState = state
        feed.dispatcher = dispatcher
        history.add(answer("s1", "one", in: s), answer("t1", "two", in: t))
        history.holdsHistory = true
        feed.followOpenSessions([s, t])
        feed.start()
        try await waitUntil(3, "both loads") { sent(RPCMethods.ChatHistory.name).count == 2 }
        feed.show(s)
        feed.show(t)
        let live = answer("s2", "three", in: s)
        feed.received(live)
        history.holdsHistory = false
        for rpc in sent(RPCMethods.ChatHistory.name).reversed() {
            engine.current?.deliver(Frame(try XCTUnwrap(history.answer(rpc))))
        }
        try await waitUntil(3, "background reply") { texts(s) == ["one", "three"] && texts(t) == ["two"] }
        let cursor = history.newestCursor(wire(s))
        history.add(live, answer("t2", "four", in: t))
        let transport = try await reconnect()
        try await waitUntil(3, "both caught up") {
            histories(of: s, on: transport).count == 1 && texts(t) == ["two", "four"]
        }
        XCTAssertEqual(after(try XCTUnwrap(histories(of: s, on: transport).first)), cursor)
        XCTAssertEqual(texts(s), ["one", "three"])
        XCTAssertTrue(histories(of: u).isEmpty)
        XCTAssertTrue(sent(RPCMethods.SessionStart.name).isEmpty)
        feed.followOpenSessions([t])
        feed.received(answer("s3", "closed", in: s))
        XCTAssertEqual(texts(s), ["one", "three"])
    }

    func testALiveItemAndTheCatchUpShowAnItemOnce() async throws {
        history.add(answer("a-1", "uno", in: s))
        try await show(s, until: 1)
        feed.show(t)
        try await settle()
        let late = answer("a-2", "dos", in: s)
        history.add(late)
        try await show(s, until: 2)
        feed.received(late)
        try await settle()
        XCTAssertEqual(texts(s), ["uno", "dos"])
    }
}

/// The engine's chats for `FakeEngine.rpcResponder`: each session's items in the order they
/// were written (a changed item is written again), with the position as the cursor.
final class FakeChatHistory: @unchecked Sendable {
    private let lock = NSLock()
    private var logs: [String: [ChatItem]] = [:]
    private var _pageSize = 100
    private var _failsHistory = false
    private var _holdsHistory = false

    /// The items a page of a catch-up holds at most.
    var pageSize: Int {
        get { lock.withLock { _pageSize } }
        set { lock.withLock { _pageSize = newValue } }
    }
    var failsHistory: Bool {
        get { lock.withLock { _failsHistory } }
        set { lock.withLock { _failsHistory = newValue } }
    }
    /// `chat.history` stays unanswered, for the test to answer it later.
    var holdsHistory: Bool {
        get { lock.withLock { _holdsHistory } }
        set { lock.withLock { _holdsHistory = newValue } }
    }

    func add(_ items: ChatItem...) {
        lock.withLock { for item in items { logs[item.sessionID, default: []].append(item) } }
    }

    func reset() {
        lock.withLock {
            logs = [:]
            run += 1
        }
    }

    func newestCursor(_ session: String) -> String? {
        lock.withLock { logs[session].flatMap { $0.isEmpty ? nil : cursor($0.count) } }
    }

    /// Cursors name the run they belong to: `reset()` starts another, as an engine restart.
    private var run = 1

    private func cursor(_ position: Int) -> String { "\(run):\(position)" }

    private func position(_ cursor: String) -> Int? {
        let parts = cursor.split(separator: ":")
        guard parts.count == 2, Int(parts[0]) == run else { return nil }
        return Int(parts[1])
    }

    func answer(_ rpc: RPC) -> RPCResult? {
        guard rpc.method == RPCMethods.ChatHistory.name else { return RPCResult(id: rpc.id, result: [:]) }
        if holdsHistory { return nil }
        if failsHistory { return RPCResult(id: rpc.id, error: RPCError(code: .unavailable, message: "chat: not now")) }
        guard case .string(let session)? = rpc.params?["session_id"] else { return nil }
        return lock.withLock {
            let log = logs[session] ?? []
            let result: ChatHistoryResult
            // A cursor of another run gets the newest page, as the engine answers it.
            if case .string(let after)? = rpc.params?["after"], let start = position(after) {
                let end = min(log.count, start + _pageSize)
                result = ChatHistoryResult(items: Array(log[min(start, end)..<end]), hasMore: end < log.count,
                                           cursor: end > start ? cursor(end) : nil)
            } else {
                // The newest page: each item once, as it is now.
                var newest: [ChatItem] = []
                for item in log {
                    if let index = newest.firstIndex(where: { $0.id == item.id }) { newest[index] = item } else { newest.append(item) }
                }
                let reset = rpc.params?["after"] != nil
                result = ChatHistoryResult(items: newest, hasMore: reset, reset: reset ? true : nil,
                                           cursor: log.isEmpty ? nil : cursor(log.count))
            }
            return RPCResult(id: rpc.id, RPCMethods.ChatHistory.self, result: result)
        }
    }
}
