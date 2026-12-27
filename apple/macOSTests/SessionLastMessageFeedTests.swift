// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The last message of each row of the iPhone's session list (`HostSessionFeed.list`), over the
/// in-memory engine: the listed sessions are watched with the shown one, each one's newest page
/// is asked for once, what they say then arrives live, and a session that was not watched gets
/// only what it missed (`after` its cursor). Their chats are not loaded.
@MainActor
final class SessionLastMessageFeedTests: XCTestCase {
    private let s = UUID()
    private let t = UUID()
    private let u = UUID()
    private var engine: FakeEngine!
    private var history: FakeChatHistory!
    private var client: EngineClient!
    private var state: AppState!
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
        feed = HostSessionFeed(client: client)
        feed.appState = state
        feed.dispatcher = ActionDispatcher(state: state)
        feed.start()
        // The feed knows the connection is up (the lifecycle's first event).
        try await waitUntil(3, "the first watch") { !sent(RPCMethods.ChatWatch.name).isEmpty }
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

    private func user(_ id: String, _ text: String, in session: UUID, ts: Int64, rev: Int64 = 1,
                      delivery: ChatUserDelivery = .received) -> ChatItem {
        ChatItem(id: id, sessionID: wire(session), rev: rev, ts: ts, kind: .user,
                 user: ChatUser(text: text, voice: false, delivery: delivery))
    }

    private func answer(_ id: String, _ text: String, in session: UUID, ts: Int64, rev: Int64 = 1) -> ChatItem {
        ChatItem(id: id, sessionID: wire(session), rev: rev, ts: ts, kind: .assistant,
                 assistant: ChatAssistant(text: text))
    }

    private func tool(_ id: String, in session: UUID, ts: Int64) -> ChatItem {
        ChatItem(id: id, sessionID: wire(session), rev: 1, ts: ts, kind: .tool,
                 tool: ChatTool(toolUseID: id, name: "Bash", input: ["command": .string("ls")], state: .succeeded))
    }

    private func sent(_ method: String) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    private func histories(of session: UUID) -> [RPC] {
        sent(RPCMethods.ChatHistory.name).filter { $0.params?["session_id"] == .string(wire(session)) }
    }

    private func watched(_ rpc: RPC?) -> Set<String> {
        guard case .array(let ids)? = rpc?.params?["session_ids"] else { return [] }
        return Set(ids.compactMap { if case .string(let id) = $0 { id } else { nil } })
    }

    private func after(_ rpc: RPC) -> String? {
        if case .string(let value)? = rpc.params?["after"] { return value }
        return nil
    }

    private func line(_ session: UUID) -> String? { state.sessionLastMessages[session] }

    private func settle() async throws {
        try await Task.sleep(for: .milliseconds(100))
    }

    // MARK: Listing

    func testListedSessionsAreWatchedWithTheShownOneAndShowTheirLastMessageOnOneLine() async throws {
        history.add(user("p-1", "¿qué tal?", in: s, ts: 1),
                    answer("a-1", "**Hecho**: todo listo.\n\n- uno\n- dos", in: s, ts: 2),
                    tool("tu-1", in: s, ts: 3))
        history.add(user("p-2", "arranca", in: t, ts: 1))

        feed.show(u)
        feed.list([s, t])
        try await waitUntil(3, "both lines, has \(state.sessionLastMessages)") { line(s) != nil && line(t) != nil }

        XCTAssertEqual(line(s), "Hecho: todo listo. uno dos", "the last message, not the tool after it, without markdown")
        XCTAssertEqual(line(t), "arranca", "a prompt is a message too")
        XCTAssertNil(line(u), "a session with nothing said shows its folder")
        XCTAssertEqual(watched(sent(RPCMethods.ChatWatch.name).last), [wire(s), wire(t), wire(u)])
        XCTAssertEqual(histories(of: s).count, 1)
        XCTAssertNil(after(try XCTUnwrap(histories(of: s).first)), "the newest page")
        XCTAssertTrue(state.messages(for: s).isEmpty, "a listed chat is not loaded")

        // Listed again with nothing new: nothing is asked again.
        feed.list([s, t])
        try await settle()
        XCTAssertEqual(histories(of: s).count, 1)
        XCTAssertEqual(histories(of: t).count, 1)
    }

    func testLiveItemsMoveTheLineAndAnOlderItemDoesNotReplaceIt() async throws {
        history.add(user("p-1", "hola", in: s, ts: 1))
        feed.list([s])
        try await waitUntil(3, "the first line") { line(s) == "hola" }

        feed.received(answer("a-1", "Voy", in: s, ts: 2))
        XCTAssertEqual(line(s), "Voy")
        feed.received(answer("a-1", "Voy a mirarlo", in: s, ts: 2, rev: 2))
        XCTAssertEqual(line(s), "Voy a mirarlo", "the answer as it grows")
        feed.received(user("p-1", "hola", in: s, ts: 1, rev: 2, delivery: .delivered))
        XCTAssertEqual(line(s), "Voy a mirarlo", "the prompt's delivery is older than the answer")
        feed.received(tool("tu-1", in: s, ts: 3))
        XCTAssertEqual(line(s), "Voy a mirarlo", "a tool is not a message")
        feed.received(answer("a-9", "de otra", in: u, ts: 9))
        XCTAssertNil(line(u), "a session neither listed nor shown is not followed")
    }

    func testLeavingTheListWatchesTheShownChatAloneAndComingBackAsksOnlyWhatWasMissed() async throws {
        history.add(user("p-1", "hola", in: s, ts: 1))
        feed.list([s])
        try await waitUntil(3, "the first line") { line(s) == "hola" }
        let cursor = history.newestCursor(wire(s))

        // The list leaves the screen for T's chat: S is no longer watched, and says something.
        feed.show(t)
        feed.list([])
        try await waitUntil(3, "T alone watched") { watched(sent(RPCMethods.ChatWatch.name).last) == [wire(t)] }
        history.add(answer("a-1", "Hecho", in: s, ts: 2))

        feed.show(nil)
        feed.list([s])
        try await waitUntil(3, "what S said meanwhile") { line(s) == "Hecho" }
        let asked = histories(of: s)
        XCTAssertEqual(asked.count, 2)
        XCTAssertEqual(after(asked[1]), cursor, "after the cursor it held, not the newest page again")
    }

    func testANewConnectionAsksTheListedSessionsForWhatTheyMissed() async throws {
        history.add(user("p-1", "hola", in: s, ts: 1))
        feed.list([s])
        try await waitUntil(3, "the first line") { line(s) == "hola" }
        let cursor = history.newestCursor(wire(s))

        let first = engine.current
        first?.cut()
        history.add(answer("a-1", "Mientras tanto", in: s, ts: 2))
        try await waitUntil(3, "what S said while disconnected") { line(s) == "Mientras tanto" }
        XCTAssertEqual(after(try XCTUnwrap(histories(of: s).last)), cursor)
        XCTAssertEqual(watched(sent(RPCMethods.ChatWatch.name).last), [wire(s)], "watched again on the new connection")
    }

    func testAFailedLoadWaitsForTheNextChangeOfTheList() async throws {
        history.add(user("p-1", "hola", in: s, ts: 1))
        history.failsHistory = true
        feed.list([s])
        try await waitUntil(3, "the failed load") { histories(of: s).count == 1 }
        try await settle()
        XCTAssertEqual(histories(of: s).count, 1, "not asked again in a loop")
        XCTAssertNil(line(s))

        history.failsHistory = false
        feed.list([s, t])
        try await waitUntil(3, "loaded on the next change") { line(s) == "hola" }
    }
}
