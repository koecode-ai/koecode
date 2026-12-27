// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// On the iPhone/iPad, opening the agent's
/// terminal of a stopped session starts it — `session.start`, and only after its answer the
/// view's `terminal.subscribe`. A
/// `HostConnection` over the in-memory engine; the view's part is its `terminals.retain`.
@MainActor
final class AgentTerminalStartTests: XCTestCase {
    private let sessionId = UUID()
    private var engine: FakeEngine!
    private var script: Script!
    private var state: AppState!
    private var connection: HostConnection!
    private var identityRoot: URL?

    /// What the engine answers; the session's status is the test's to set.
    private final class Script: @unchecked Sendable {
        private let lock = NSLock()
        private var _status: SessionStatus = .stopped
        private var _startFailure: RPCError?
        private var _holdsStart = false
        private var _holdsSubscribe = false
        let wireId: String

        init(wireId: String) { self.wireId = wireId }

        var status: SessionStatus {
            get { lock.withLock { _status } }
            set { lock.withLock { _status = newValue } }
        }
        var startFailure: RPCError? {
            get { lock.withLock { _startFailure } }
            set { lock.withLock { _startFailure = newValue } }
        }
        /// `session.start` stays unanswered, for the test to answer it later.
        var holdsStart: Bool {
            get { lock.withLock { _holdsStart } }
            set { lock.withLock { _holdsStart = newValue } }
        }

        /// `terminal.subscribe` stays unanswered, for the test to answer it later.
        var holdsSubscribe: Bool {
            get { lock.withLock { _holdsSubscribe } }
            set { lock.withLock { _holdsSubscribe = newValue } }
        }

        func answer(_ rpc: RPC) -> RPCResult? {
            switch rpc.method {
            case RPCMethods.SessionList.name:
                let session = KoeWire.Session(id: wireId, rev: 1, name: "S", kind: .agent, path: "~/p", fullPath: "/tmp/p",
                                                sortOrder: 0, isOrchestrator: false, agentSessionID: "agent-1",
                                                status: status, activity: .idle, turnOrigin: nil,
                                                activeSubagentIDs: [], pendingPermission: nil, holdingPeerMessage: false)
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: [session]))
            case RPCMethods.SessionStart.name:
                if holdsStart { return nil }
                if let failure = startFailure { return RPCResult(id: rpc.id, error: failure) }
                return RPCResult(id: rpc.id, result: [:])
            case RPCMethods.TerminalSubscribe.name:
                if holdsSubscribe { return nil }
                return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                    buffer: Data("agent> ".utf8), cols: 60, rows: 30, driverClientID: "client-1"))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
    }

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        let script = Script(wireId: EngineID.wire(sessionId))
        self.script = script
        engine.rpcResponder = { script.answer($0) }
        state = AppState()
    }

    override func tearDown() async throws {
        await connection?.stop()
        connection = nil
        engine = nil
        if let identityRoot { try? FileManager.default.removeItem(at: identityRoot) }
        identityRoot = nil
        try await super.tearDown()
    }

    // MARK: Helpers

    /// Connects the phone and waits for it to know the session.
    private func connect() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-terminal-start-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        identityRoot = root
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        var configuration = HostConnection.Configuration(
            primary: EngineTCPEndpoint(host: "mac.local", port: 1), fallback: nil, identity: identity.device,
            trust: .pinned(identity.certificateDER), client: IOSClientScenarios.phoneInfo())
        configuration.timing.handshakeTimeout = .seconds(2)
        let factory = engine.factory
        configuration.wrapTransport = { _ in factory() }
        connection = HostConnection(configuration: configuration, appState: state)
        let connected = await connection.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
        try await waitUntil(3, "the phone knows the session") { self.state.sessions[self.sessionId] != nil }
    }

    private func sent(_ method: String) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    /// The `session.start` and `terminal.subscribe` the phone sent, in order.
    private var startsAndSubscribes: [String] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            guard case .rpc(let rpc) = frame.message,
                  rpc.method == RPCMethods.SessionStart.name || rpc.method == RPCMethods.TerminalSubscribe.name else { return nil }
            return rpc.method
        }
    }

    private var infoLines: [String] {
        state.messages(for: sessionId).filter { $0.type == .info }.map(\.text)
    }

    private func settle() async throws {
        try await Task.sleep(for: .milliseconds(150))
    }

    /// What the Terminal button and the view it opens do: the user's take, then the view's retain.
    private func mountTerminal() {
        connection.terminals.take(sessionId: sessionId, slot: .agent)
        connection.terminals.retain(sessionId: sessionId, slot: .agent, cols: 60, rows: 30)
    }

    private func deliver(_ status: SessionStatus, rev: Int64) {
        engine.current?.deliver(Frame(SessionPatch(sessionID: script.wireId, rev: rev,
                                                   changes: SessionChanges(status: status)), seq: UInt64(rev - 1)))
    }

    private var phase: EngineTerminalPhase? {
        connection.terminals.phase(sessionId: sessionId, slot: .agent)
    }

    // MARK: A stopped session starts on opening its terminal

    /// The chat of a stopped session starts nothing; opening its terminal is
    /// exactly one `session.start` and, only once answered, one `terminal.subscribe` of `agent`.
    func testOpeningTheTerminalOfAStoppedSessionStartsItAndThenSubscribes() async throws {
        script.holdsStart = true
        try await connect()

        connection.selectSession(sessionId)
        try await settle()
        XCTAssertEqual(startsAndSubscribes, [], "showing the chat started the session")

        connection.openAgentTerminal(sessionId)
        mountTerminal()
        try await waitUntil(3, "session.start sent") { self.sent(RPCMethods.SessionStart.name).count == 1 }
        // A second tap while the start is out sends nothing more.
        connection.openAgentTerminal(sessionId)
        try await settle()
        XCTAssertEqual(startsAndSubscribes, [RPCMethods.SessionStart.name], "the subscribe did not wait for the start")
        XCTAssertEqual(phase, .idle)
        let start = sent(RPCMethods.SessionStart.name)[0]
        XCTAssertEqual(start.params?["session_id"], .string(EngineID.wire(sessionId)))

        engine.current?.deliver(Frame(RPCResult(id: start.id, result: [:])))
        try await waitUntil(3, "the agent's terminal subscribed") { self.phase == .subscribed }
        XCTAssertEqual(startsAndSubscribes, [RPCMethods.SessionStart.name, RPCMethods.TerminalSubscribe.name])
        let subscribe = sent(RPCMethods.TerminalSubscribe.name)[0]
        XCTAssertEqual(subscribe.params?["session_id"], .string(EngineID.wire(sessionId)))
        XCTAssertEqual(subscribe.params?["slot"], .string("agent"))
        XCTAssertEqual(connection.terminalStreams.getBuffer(sessionId: sessionId, slot: .agent), Data("agent> ".utf8),
                       "the engine's buffer is painted with no further action")
        XCTAssertEqual(infoLines, [])
        XCTAssertNil(state.forcedTerminalClose)
    }

    /// A running session's terminal is only a `terminal.subscribe`.
    func testOpeningTheTerminalOfARunningSessionSendsNoStart() async throws {
        script.status = .running
        try await connect()

        connection.selectSession(sessionId)
        connection.openAgentTerminal(sessionId)
        mountTerminal()
        try await waitUntil(3, "the agent's terminal subscribed") { self.phase == .subscribed }
        try await settle()
        XCTAssertEqual(startsAndSubscribes, [RPCMethods.TerminalSubscribe.name])
    }

    /// The terminal view is laid out again while its `terminal.subscribe` is out (an agent
    /// terminal the engine starts on demand answers once its session is ready): the subscribe
    /// asked for the old size and drives at it, so the view's size goes out once it is answered.
    func testAResizeWhileTheSubscribeIsOutReachesThePTY() async throws {
        script.status = .running
        script.holdsSubscribe = true
        try await connect()

        connection.selectSession(sessionId)
        connection.openAgentTerminal(sessionId)
        mountTerminal()
        try await waitUntil(3, "terminal.subscribe sent") { self.sent(RPCMethods.TerminalSubscribe.name).count == 1 }
        connection.terminals.resize(sessionId: sessionId, slot: .agent, cols: 90, rows: 40)
        XCTAssertEqual(phase, .subscribing)
        XCTAssertTrue(sent(RPCMethods.TerminalResize.name).isEmpty, "a resize before the answer has no subscription to go to")

        let subscribe = sent(RPCMethods.TerminalSubscribe.name)[0]
        engine.current?.deliver(Frame(RPCResult(id: subscribe.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
            buffer: Data(), cols: 60, rows: 30, driverClientID: "client-1"))))
        try await waitUntil(3, "terminal.resize") { !self.sent(RPCMethods.TerminalResize.name).isEmpty }
        let resize = try sent(RPCMethods.TerminalResize.name)[0].params(RPCMethods.TerminalResize.self)
        XCTAssertEqual([resize.cols, resize.rows], [90, 40])
        XCTAssertTrue(sent(RPCMethods.TerminalDrive.name).isEmpty, "it already drives")
    }

    /// The user goes back to the chat before the start is answered: nothing is subscribed.
    func testLeavingTheTerminalBeforeTheStartAnswersSubscribesNothing() async throws {
        script.holdsStart = true
        try await connect()

        connection.openAgentTerminal(sessionId)
        mountTerminal()
        try await waitUntil(3, "session.start sent") { self.sent(RPCMethods.SessionStart.name).count == 1 }
        connection.terminals.release(sessionId: sessionId, slot: .agent)
        engine.current?.deliver(Frame(RPCResult(id: sent(RPCMethods.SessionStart.name)[0].id, result: [:])))
        try await settle()
        XCTAssertEqual(startsAndSubscribes, [RPCMethods.SessionStart.name])
        XCTAssertEqual(sent(RPCMethods.TerminalUnsubscribe.name).count, 0)
        XCTAssertFalse(connection.terminals.isStarting(sessionId))
    }

    // MARK: A session that cannot start

    /// A session the engine cannot start sends no `terminal.subscribe`; its chat gets
    /// one status line with the engine's reason and the view is sent back to the chat.
    func testAStartThatFailsSubscribesNothingAndSaysWhyInTheChat() async throws {
        script.startFailure = RPCError(code: .internal, message: "session: folder /tmp/p does not exist")
        try await connect()

        connection.openAgentTerminal(sessionId)
        mountTerminal()
        try await waitUntil(3, "the view is sent back to the chat") {
            self.state.forcedTerminalClose?.sessionId == self.sessionId && self.state.forcedTerminalClose?.slot == .agent
        }
        XCTAssertEqual(infoLines, [L10n.engineActionStartFailed(reason: "session: folder /tmp/p does not exist")])
        XCTAssertFalse(connection.terminals.isStarting(sessionId))
        try await settle()
        connection.terminals.release(sessionId: sessionId, slot: .agent)
        try await settle()
        XCTAssertEqual(startsAndSubscribes, [RPCMethods.SessionStart.name], "subscribed to a session that did not start")
        XCTAssertEqual(sent(RPCMethods.TerminalUnsubscribe.name).count, 0)
    }

    /// Started from another device after that failure, a terminal still on screen is subscribed while
    /// the session starts: its agent may be asking there before it runs.
    func testATerminalKeptAfterAFailedStartIsSubscribedWhenTheSessionStarts() async throws {
        script.startFailure = RPCError(code: .internal, message: "no")
        try await connect()
        connection.openAgentTerminal(sessionId)
        mountTerminal()
        try await waitUntil(3, "the start refused") { self.state.forcedTerminalClose != nil }
        XCTAssertEqual(phase, .idle)

        deliver(.starting, rev: 2)
        try await waitUntil(3, "the agent's terminal subscribed") { self.phase == .subscribed }
    }

    /// A session closed and started again at once stays on the Mac's screen: its view follows the
    /// new process.
    func testTheMacsRemoteTerminalFollowsTheAgentStartedAgain() async throws {
        script.status = .running
        try await connect()
        let window = AppWindowRig.layOutWindow(
            MacRemoteTerminalView(sessionId: sessionId, slot: .agent, connection: connection, openLink: { _ in }),
            size: CGSize(width: 800, height: 600), appearance: .aqua)
        addTeardownBlock { @MainActor in window.contentViewController = nil }
        try await waitUntil(3, "the agent's terminal subscribed") { self.phase == .subscribed }

        deliver(.stopped, rev: 2)
        deliver(.starting, rev: 3)
        engine.current?.deliver(Frame(TerminalClosed(sessionID: script.wireId, slot: "agent", reason: .exited)))
        try await waitUntil(3, "the new process's terminal") {
            self.phase == .subscribed && self.sent(RPCMethods.TerminalSubscribe.name).count == 2
        }
    }

    /// The engine's `conflict` (another device started the session meanwhile) is a start that
    /// worked: the terminal is subscribed and the chat says nothing.
    func testAConflictOnStartCountsAsStarted() async throws {
        script.startFailure = RPCError(code: .conflict, message: "session: already running")
        try await connect()

        connection.openAgentTerminal(sessionId)
        mountTerminal()
        try await waitUntil(3, "the agent's terminal subscribed") { self.phase == .subscribed }
        XCTAssertEqual(startsAndSubscribes, [RPCMethods.SessionStart.name, RPCMethods.TerminalSubscribe.name])
        XCTAssertEqual(infoLines, [])
        XCTAssertNil(state.forcedTerminalClose)
    }
}
