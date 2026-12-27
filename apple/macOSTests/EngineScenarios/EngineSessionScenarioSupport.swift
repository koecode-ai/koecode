// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Combine
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// The pieces of the session scenarios: a child engine of the
// harness running the fake claude with a script of the test, a project and a session made in
// it with `project.create`/`session.create`, the app's `Project` with the engine's id and
// the app-wide mode on `.engine`, and the app's real `MacOpenPanels`, `ActionDispatcher`, `AppState` and
// chat handler over a client of their own, wired as `MacOSServices` wires them, with
// `MockTTSService` for the voice. Every rpc the app's client sends is in `rpcs`; the
// test's own calls (creating, closing from «another device») go through `other`, so they are
// not counted as the app's.

/// Every rpc a client sent, as it settled (the harness's rpc log).
final class SessionRPCLog: @unchecked Sendable {
    private let lock = NSLock()
    private var records: [EngineRPCRecord] = []

    var observer: EngineRPCObserver {
        { [weak self] record in self?.lock.withLock { self?.records.append(record) } }
    }

    var all: [EngineRPCRecord] { lock.withLock { records } }

    /// Forgets what was recorded so far (a rig's own preparation).
    func reset() {
        lock.withLock { records.removeAll() }
    }

    func calls(_ method: String) -> [EngineRPCRecord] {
        all.filter { $0.method == method }
    }

    func count(_ method: String) -> Int {
        calls(method).count
    }

    /// Whether the call settled with an engine error of `code`.
    static func failed(_ record: EngineRPCRecord, with code: RPCErrorCode) -> Bool {
        if case .failure(.engine(let error)) = record.outcome { return error.code == code }
        return false
    }

    /// Waits for `count` calls of `method` from `client`, then (`exactly`) a little longer for a
    /// late duplicate, failing when there is one (one rpc per action), and returns them.
    @MainActor @discardableResult
    func waitForRPCs(_ method: String, count: Int, from client: String = "the app", within seconds: Double = 10,
                     exactly: Bool = true, file: StaticString = #filePath,
                     line: UInt = #line) async throws -> [EngineRPCRecord] {
        try await waitUntil(seconds, "\(count) \(method) from \(client)") { self.count(method) >= count }
        guard exactly else { return calls(method) }
        try await Task.sleep(for: .milliseconds(150))
        let found = calls(method)
        XCTAssertEqual(found.count, count, "exactly \(count) \(method)", file: file, line: line)
        return found
    }
}

extension EngineClient {
    /// The session `id` (its wire id, any case) as a fresh `session.list` gives it.
    func engineSession(_ id: String) async throws -> KoeWire.Session? {
        try await call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            .sessions.first { $0.id.lowercased() == id.lowercased() }
    }
}

/// The fake claude's script (JSON of the engine's `script` package): one turn per prompt, in
/// order, the last one repeating. With no turns, every prompt gets the default turn
/// («Received: {{prompt}}»).
struct SessionAgentScript {
    var turns: [[[String: Any]]] = []
    /// A whole script of the fake claude's format, written as it is instead of `turns`.
    var raw: [String: Any]?

    func write(to url: URL) throws {
        var script: [String: Any] = raw ?? [:]
        if raw == nil, !turns.isEmpty { script["turns"] = turns }
        try JSONSerialization.data(withJSONObject: script, options: [.prettyPrinted, .sortedKeys]).write(to: url)
    }

    // MARK: Steps

    static func say(_ text: String) -> [String: Any] { ["say": text] }

    static let stop: [String: Any] = ["hook": "Stop", "fields": ["stop_hook_active": false]]

    /// Text written to the agent's terminal (its PTY).
    static func print(_ text: String) -> [String: Any] { ["print": text] }

    /// Reads one key from the PTY ({{key}}): `cases` by key («\u{1b}» is Escape), `otherwise`
    /// for any other.
    static func awaitKey(cases: [String: [[String: Any]]] = [:], otherwise: [[String: Any]]) -> [String: Any] {
        ["await_key": true, "cases": cases, "default": otherwise]
    }

    /// Works until the Escape of a cancel, which interrupts the turn as it does Claude Code's:
    /// the turn wrote output, so its transcript gets the interruption record and no Stop (the
    /// fake claude's `sleep_ms`). With no Escape within a minute, `otherwise` runs.
    static func workUntilEscape(otherwise: [[String: Any]]) -> [[String: Any]] {
        [["sleep_ms": 60_000]] + otherwise
    }

    /// The default turn: a reply with the prompt, and the end of the turn.
    static let echo: [[String: Any]] = [say("Received: {{prompt}}"), stop]

    /// A tool call that asks for permission; `always` offers «allow always» (the CLI's rule
    /// suggestion). `then` runs after it when allowed; a refusal aborts the turn (no Stop).
    static func permission(_ tool: String, command: String, always: Bool = false,
                           then: [[String: Any]]) -> [[String: Any]] {
        var call: [String: Any] = ["name": tool, "input": ["command": command], "permission": true]
        if always {
            call["permission_suggestions"] = [["type": "addRules", "rules": [["toolName": tool]],
                                               "behavior": "allow", "destination": "localSettings"]]
        }
        return [["tool": call]] + then
    }

    /// An AskUserQuestion of `parts` questions with two options each; after it, «Elegiste
    /// <keys>» (option i is key i+1) and the end of the turn.
    static func question(parts: Int) -> [[String: Any]] {
        let questions: [[String: Any]] = (0..<parts).map { index in
            ["question": "¿Pregunta \(index + 1)?", "header": "P\(index + 1)", "multiSelect": false,
             "options": [["label": "Sí"], ["label": "No"]]]
        }
        return [["tool": ["name": "AskUserQuestion", "question": true, "input": ["questions": questions],
                          "after": [say("Elegiste {{answer}}")]] as [String: Any]],
                stop]
    }
}

/// One engine, its session and the app's side of one scenario.
@MainActor
final class SessionRig {
    let harness: EngineHarness
    /// The app's client (`EngineService.engine()` in the app), through `EngineSessionHost`.
    let client: EngineClient
    /// Every rpc the app's client sent.
    let rpcs: SessionRPCLog
    /// The test's own client: «another device» of the user, and the one that makes the
    /// project and the session.
    let other: EngineClient

    let project: KoeCode.LegacyProject
    /// The engine session, with the same id in the app.
    let sessionId: UUID
    var engineId: String { EngineID.wire(sessionId) }

    let state: AppState
    let dispatcher: ActionDispatcher
    let chat: ChatEventHandler
    let manager: MacOpenPanels
    let tts: MockTTSService
    let agentOutput: TerminalOutputTap

    init(harness: EngineHarness, client: EngineClient, rpcs: SessionRPCLog, other: EngineClient,
         project: KoeCode.LegacyProject, sessionId: UUID, host: EngineSessionHost, output: TerminalOutputTap) {
        agentOutput = output
        self.harness = harness
        self.client = client
        self.rpcs = rpcs
        self.other = other
        self.project = project
        self.sessionId = sessionId

        state = AppState()
        dispatcher = ActionDispatcher(state: state)
        chat = ChatEventHandler(appState: state)
        dispatcher.chatEventHandler = chat
        tts = MockTTSService()
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        manager = MacOpenPanels()
        manager.appState = state
        manager.actionDispatcher = dispatcher
        manager.connectTestActions(dispatcher)
        let id = sessionId
        eventSubscription = dispatcher.eventPublisher.sink { [weak self] event in
            guard event.sessionId == id else { return }
            MainActor.assumeIsolated { self?.events.append(event.type) }
        }
        manager.engineHost = host
    }

    /// Every `AppEvent` of the session that went through `ActionDispatcher`, in order.
    private(set) var events: [AppEventType] = []
    private var eventSubscription: AnyCancellable?

    /// The events of the session from `index` on (`events.count` before an action).
    func events(since index: Int) -> [AppEventType] {
        Array(events.dropFirst(index))
    }

    func permissionRequests(since index: Int) -> [PermissionInfo] {
        events(since: index).compactMap {
            if case .permissionRequested(let permission) = $0 { return permission }
            return nil
        }
    }

    // MARK: The app's session

    /// The open session in the app and its provider.
    var session: MacPanelResources? { manager.mounted.first { $0.id == sessionId } }
    var provider: HostSessionFeed? { manager.engineHost?.list?.feed(for: sessionId) }
    var snapshot: SessionSnapshot? { state.sessions[sessionId] }

    /// Opens the engine's session in the app, as selecting it in the sidebar does, and waits
    /// until its provider knows the agent session.
    @discardableResult
    func open() async throws -> (MacPanelResources, HostSessionFeed) {
        try await waitUntil(10, "the engine's session in the app") {
            self.manager.sidebar.sessions.contains { $0.id == self.sessionId }
        }
        let config = try XCTUnwrap(manager.sidebar.sessions.first { $0.id == sessionId })
        XCTAssertEqual(config.projectId, project.id)
        manager.launchSession(config)
        let session = try XCTUnwrap(self.session, "launchSession opened nothing")
        let provider = try XCTUnwrap(self.provider, "not an HostSessionFeed")
        try await waitUntil(10, "the provider loads the running session") { provider.session(sessionId)?.status == .running }
        let agentId = try XCTUnwrap(provider.session(sessionId)?.agentSessionID)
        try await waitUntil(10, "the app knows the agent session") { self.snapshot?.agentSessionId == agentId }
        try await waitUntil(10, "the session is idle") { self.snapshot?.isProcessing == false }
        infoAtOpen = Set(messages(.info).map(\.id))
        return (session, provider)
    }

    /// A prompt as the app sends one (the chat input or the voice FSM): shown in the chat with
    /// its pending message id, then dispatched. Returns the app's message id.
    @discardableResult
    func sendPrompt(_ text: String, isVoice: Bool) -> String {
        guard let id = provider?.sendPrompt(text, to: sessionId, isVoice: isVoice) else {
            XCTFail("No open feed")
            return ""
        }
        return id
    }

    // MARK: What the app shows

    func messages(_ type: KoeCode.MessageType) -> [ChatMessage] {
        (snapshot?.messages ?? []).filter { $0.type == type }
    }

    func hasReply(_ text: String) -> Bool {
        messages(.assistant).contains { $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == text }
    }

    /// The chat's info lines added since the session opened (its «session started» is not one).
    func infoMessages() -> [String] {
        messages(.info).filter { !infoAtOpen.contains($0.id) }.map(\.text).filter { !Self.isAgentStartLine($0) }
    }

    /// The agent's «session started» line comes from the engine's `agent_session_started`,
    /// which may land after `open()` took its snapshot of the info lines; it is not an
    /// answer to anything the test did, so it never counts as one.
    private static func isAgentStartLine(_ text: String) -> Bool {
        [L10n.sessionStarted, L10n.sessionResumed, L10n.sessionAttached].contains {
            text == $0 || text.hasPrefix($0 + " · ")
        }
    }
    private var infoAtOpen: Set<String> = []

    /// Waits for `reply` in the chat and the end of the turn.
    func waitForReply(_ reply: String, within seconds: Double = 15) async throws {
        try await waitUntil(seconds, "the reply «\(reply)»") { self.hasReply(reply) }
        try await waitForIdle(within: seconds)
    }

    /// Waits until the turn ended in the engine and in the app.
    func waitForIdle(within seconds: Double = 15) async throws {
        try await waitUntil(seconds, "the turn ends") {
            self.provider?.session(self.sessionId)?.activity == .idle && self.snapshot?.isProcessing == false
                && self.snapshot?.isWaitingPermission == false
        }
    }

    // MARK: The engine's side

    /// How many prompts the fake claude got, over every agent run of the test.
    func promptsTyped() -> Int {
        harness.fakeClaudeLog().components(separatedBy: "\n")
            .filter { $0.contains("prompt ") && $0.contains(" bytes)") }.count
    }

    /// The fake claude's start lines («start --session-id X» or «start --resume X»), one per
    /// agent run.
    func agentStarts() -> [String] {
        harness.fakeClaudeLog().components(separatedBy: "\n").filter { $0.contains("start --") }
    }

    /// The contexts the fake claude cleared in its process (session.clear, no restart).
    func agentClears() -> Int {
        harness.fakeClaudeLog().components(separatedBy: "\n").filter { $0.contains(" cleared ") }.count
    }

    // MARK: Terminals

    /// Types `text` into a terminal as SwiftTerm hands the view's keys to its delegate.
    func type(_ text: String, into terminal: MacTerminal) throws {
        let view = try XCTUnwrap(terminal.terminalView as? RendererAwareTerminalView)
        terminal.send(source: view, data: ArraySlice(Array(text.utf8)))
    }
}

/// The bytes sent to a single native terminal, including the initial snapshot.
@MainActor
final class TerminalOutputTap {
    private(set) var bytes = Data()
    private var subscription: AnyCancellable?

    convenience init(_ terminal: MacTerminal) {
        self.init(terminal.terminals, id: terminal.id, slot: terminal.slot)
    }

    init(_ host: HostTerminals, id: UUID, slot: TerminalSlot) {
        subscription = host.streams.outputPublisher
            .filter { $0.sessionId == id && $0.slot == slot }
            .sink { [weak self] in self?.bytes.append($0.data) }
    }

    func contains(_ text: String) -> Bool {
        bytes.range(of: Data(text.utf8)) != nil
    }

    var text: String { String(decoding: bytes, as: UTF8.self) }
}

/// What another client of the engine sees of one terminal slot: its output and the
/// `terminal.driver` frames.
@MainActor
final class TerminalWatcher {
    private(set) var bytes = Data()
    private(set) var drivers: [TerminalDriver] = []

    /// Follows `slot` of `sessionId` on `client`, then subscribes it (as a viewer).
    static func watch(_ client: EngineClient, sessionId: String, slot: String,
                      cols: Int64 = 80, rows: Int64 = 24) async throws -> TerminalWatcher {
        let watcher = TerminalWatcher()
        let stream = await client.streams([.terminalOut, .terminalDriver])
        // The stream ends with the client (the test's teardown disconnects it).
        Task { @MainActor [weak watcher] in
            for await message in stream {
                guard let watcher else { return }
                switch message {
                case .terminalOut(let out) where out.sessionID == sessionId && out.slot == slot:
                    watcher.bytes.append(out.data)
                case .terminalDriver(let driver) where driver.sessionID == sessionId && driver.slot == slot:
                    watcher.drivers.append(driver)
                default:
                    break
                }
            }
        }
        let result = try await client.call(RPCMethods.TerminalSubscribe.self,
                                           .init(sessionID: sessionId, slot: slot, cols: cols, rows: rows),
                                           timeout: .seconds(10))
        watcher.bytes.append(result.buffer)
        return watcher
    }
}

/// The lifecycle events of a client, from when it is followed on.
@MainActor
final class LifecycleLog {
    private(set) var events: [EngineLifecycleEvent] = []

    func follow(_ client: EngineClient) async {
        let stream = await client.lifecycle()
        // The stream ends with the client (the test's teardown disconnects it).
        Task { @MainActor [weak self] in
            for await event in stream {
                guard let self else { return }
                self.events.append(event)
            }
        }
    }
}

extension Data {
    /// The bytes from the first `start` through the first `end` after it (both included).
    func slice(from start: String, through end: String) -> Data? {
        guard let from = range(of: Data(start.utf8)),
              let to = range(of: Data(end.utf8), in: from.lowerBound..<endIndex) else { return nil }
        return subdata(in: from.lowerBound..<to.upperBound)
    }
}

@MainActor
extension EngineScenarios {
    private static let storeKeys = ["savedSessions", "savedProjects", MacSessionLaunch.lastRunningSessionIdsKey,
                                    "lastActiveSessionId"]

    /// A child engine with the fake claude running `script`, a project and a running session
    /// of it made in the engine, and the app's side on a client of its own. The app's store
    /// keys (in the test host's own defaults domain, never the app's) are put back by the
    /// teardown.
    func sessionRig(script: SessionAgentScript = SessionAgentScript()) async throws -> SessionRig {
        let scratch = try engineScratchFolder()
        let scriptURL = scratch.appendingPathComponent("script.json")
        try script.write(to: scriptURL)
        var options = EngineHarness.Options()
        options.fakeClaudeScript = scriptURL
        options.requiresFakeClaude = true
        let harness = try startEngine(options)

        let rpcs = SessionRPCLog()
        let client = sessionClient(on: harness, name: "app")
        await client.setRPCObserver(rpcs.observer)
        let other = sessionClient(on: harness, name: "other")
        for c in [client, other] {
            let connected = await c.connect()
            guard connected.isConnected else {
                throw TimedOut(what: "connecting to the engine: \(connected)\n\(harness.logSinceStart())")
            }
        }

        // The project and its session, in the engine (same ids, without legacy.import).
        let root = harness.root.appendingPathComponent("projects/demo", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let engineProject = try await other.call(RPCMethods.ProjectCreate.self,
                                                 .init(name: "Demo", rootDirectory: root.path), timeout: .seconds(10)).project
        let projectId = try XCTUnwrap(UUID(uuidString: engineProject.id), "engine project id \(engineProject.id)")
        let created = try await other.call(RPCMethods.SessionCreate.self,
                                           .init(projectID: engineProject.id, name: "agente"),
                                           timeout: .seconds(10)).session
        let sessionId = try XCTUnwrap(UUID(uuidString: created.id), "engine session id \(created.id)")
        try await waitUntil(20, "the engine session ready") {
            let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            guard let session = list.sessions.first(where: { $0.id == created.id }) else { return false }
            return session.status == .running && session.activity == .idle
        }

        // The app's store, clean: the project comes from the engine's list.
        let defaults = UserDefaults.standard
        let saved = Self.storeKeys.map { defaults.object(forKey: $0) }
        Self.storeKeys.forEach { defaults.removeObject(forKey: $0) }
        addTeardownBlock {
            for (key, value) in zip(Self.storeKeys, saved) {
                if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
            }
        }
        var project = KoeCode.LegacyProject(id: projectId, name: "Demo")
        project.rootDirectory = root.path

        let host = EngineSessionHost { client }
        _ = try await host.start()
        let terminals = try XCTUnwrap(host.list?.terminals)
        let output = TerminalOutputTap(terminals, id: sessionId, slot: .agent)
        let rig = SessionRig(harness: harness, client: client, rpcs: rpcs, other: other,
                        project: project, sessionId: sessionId, host: host, output: output)
        return rig
    }

    /// A client like `EngineService`'s, on the harness's socket.
    func sessionClient(on harness: EngineHarness, name: String) -> EngineClient {
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(100)
        timing.reconnectMaxDelay = .seconds(1)
        let client = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: harness.socketPath),
            client: ClientInfo(kind: .macApp, deviceName: name, appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing))
        addTeardownBlock { await client.disconnect() }
        return client
    }
}
