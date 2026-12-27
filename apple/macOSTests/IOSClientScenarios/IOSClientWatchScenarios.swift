// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Apple Watch gets its `WatchStateSnapshot` from an `AppState` fed by
/// `HostConnection`, and its commands reach the Mac through it. The golden file
/// (watch-snapshot.golden.json) was written by hand from the snapshot's rule, not from
/// the code's output.
extension IOSClientScenarios {
    /// Two projects, each with its main session (made with it, never started) and three more
    /// sessions (stopped, running idle, waiting for a permission), one shown, a voice phase, the
    /// mic muted, the Mac's name and «only active»: the snapshot's JSON is the golden one.
    @MainActor
    func testTheSnapshotIsTheGoldenOne() async throws {
        let rig = try await watchRig()
        let snapshot = rig.snapshot()
        XCTAssertEqual(try Self.normalized(snapshot), try Self.golden(),
                       "the snapshot as today's rule builds it")
        XCTAssertEqual(snapshot.activeSessionId, rig.idle)
        // The main session stays first. The engine puts the newer idle session above the stopped one.
        XCTAssertEqual(snapshot.sessions.map(\.id), [rig.alfaMain, rig.idle, rig.stopped, rig.betaMain, rig.waiting])
    }

    /// The rest of the rule, with the inputs injected: a project's own image is the
    /// generic folder, each voice state's phase, and the filter (default, «projects», «active»,
    /// the inbox's stored «focus»).
    @MainActor
    func testTheRuleIsTodays() async throws {
        let appState = AppState()
        let project = UUID(), session = UUID()
        appState.projects = [ProjectSummary(id: project, name: "Imagen", color: "red", icon: "star.fill",
                                           customIconData: Data([0x89, 0x50]))]
        var snapshot = SessionSnapshot(id: session)
        snapshot.name = "con imagen"
        snapshot.projectId = project
        appState.sessions[session] = snapshot
        let built = WatchSnapshotRule.snapshot(appState: appState, connected: false, macName: nil, sessionListFilter: nil)
        XCTAssertEqual(built.sessions.first?.projectIcon, "folder.fill", "a custom image: the generic folder")
        XCTAssertEqual(built.sessions.first?.projectColor, "red")
        XCTAssertFalse(built.phoneConnectedToMac)
        XCTAssertNil(built.macName)

        let phases: [VoiceConversationState: WatchVoicePhase] = [
            .inactive: .inactive, .initializing: .starting, .listeningReady: .listening, .capturing: .listening,
            .transcribing: .processing, .waitingForAgent: .processing, .speaking: .speaking,
            .awaitingPermission: .permission, .error: .error,
        ]
        XCTAssertEqual(Set(phases.keys), Set(VoiceConversationState.allCases), "every voice state is mapped")
        for (state, phase) in phases {
            XCTAssertEqual(WatchSnapshotRule.phase(for: state), phase, "\(state)")
        }

        let filters: [(String?, Bool)] = [(nil, false), ("projects", false), ("active", true), ("focus", true)]
        for (filter, onlyActive) in filters {
            let built = WatchSnapshotRule.snapshot(appState: appState, connected: true, macName: "M",
                                                   sessionListFilter: filter)
            XCTAssertEqual(built.activeSessionsOnly, onlyActive, "filter \(filter ?? "nil")")
        }
        let empty = WatchSnapshotRule.snapshot(appState: nil, connected: false, macName: nil, sessionListFilter: nil)
        XCTAssertEqual(empty, WatchStateSnapshot(phoneConnectedToMac: false, macName: nil, voicePhase: .inactive,
                                                 isMicMuted: false, activeSessionId: nil, sessions: [],
                                                 activeSessionsOnly: false))
    }

    /// What the engine changes in a session shows in the next snapshot, and a lost
    /// connection turns `phoneConnectedToMac` false.
    @MainActor
    func testTheSnapshotFollowsTheEngineAndTheConnection() async throws {
        let rig = try await watchRig()

        // The permission is allowed: the session ends its turn and is idle again.
        let engineSession = try await rig.other.engineSession(EngineID.wire(rig.waiting))
        let pending = try XCTUnwrap(engineSession?.pendingPermission)
        _ = try await rig.other.call(RPCMethods.PermissionAnswer.self,
                                     .init(sessionID: EngineID.wire(rig.waiting), requestID: pending.requestID,
                                           decision: .allow),
                                     timeout: .seconds(10))
        try await waitUntil(15, "the snapshot shows the turn ended") {
            let info = rig.snapshot().sessions.first { $0.id == rig.waiting }
            return info?.isWaitingPermission == false && info?.isProcessing == false
        }

        // Another device starts the stopped session.
        _ = try await rig.other.call(RPCMethods.SessionStart.self, .init(sessionID: EngineID.wire(rig.stopped)),
                                     timeout: .seconds(10))
        try await waitUntil(15, "the snapshot shows it running") {
            rig.snapshot().sessions.first { $0.id == rig.stopped }?.isRunning == true
        }
        XCTAssertTrue(rig.snapshot().phoneConnectedToMac)

        // The engine goes away: the connection is lost.
        _ = try rig.engine.kill()
        try await waitUntil(10, "phoneConnectedToMac false once the connection is lost") {
            !rig.snapshot().phoneConnectedToMac
        }
        XCTAssertEqual(rig.snapshot().macName, "Mac de pruebas", "the Mac's name stays")
    }

    /// `selectSession` shows T (with `chat.watch`), `clearSession` is one `session.clear`
    /// of S, connecting first when the connection is down, and `cancelExecution` goes through
    /// the `ActionDispatcher`; a voice mode asked for in the background is the notice.
    @MainActor
    func testTheWatchCommandsGoThroughTheHostConnection() async throws {
        let rig = try await watchRig()
        let relay: WatchCommandRelay = rig.relay

        // selectSession T.
        let watches = rig.rpcs.count(RPCMethods.ChatWatch.name)
        XCTAssertNil(relay.handle(.selectSession, sessionId: rig.waiting))
        XCTAssertEqual(rig.appState.activeSessionId, rig.waiting, "T is shown")
        try await waitUntil(5, "chat.watch of T") {
            rig.rpcs.calls(RPCMethods.ChatWatch.name).dropFirst(watches)
                .contains { $0.params["session_ids"] == .array([.string(EngineID.wire(rig.waiting))]) }
        }

        // clearSession S while connected: at once, without asking to connect.
        XCTAssertNil(relay.handle(.clearSession, sessionId: rig.idle))
        let clear = try await rig.rpcs.waitForRPCs(RPCMethods.SessionClear.name, count: 1, from: "the phone", exactly: false)[0]
        XCTAssertEqual(clear.params["session_id"], .string(EngineID.wire(rig.idle)))
        XCTAssertEqual(rig.connectRequests, 0)

        // clearSession S with the connection down: it connects first, then one session.clear.
        await rig.connection.disconnect()
        try await waitUntil(5, "disconnected") { !rig.connection.isConnected }
        XCTAssertNil(relay.handle(.clearSession, sessionId: rig.idle))
        XCTAssertEqual(rig.connectRequests, 1, "asked to connect, as ensureConnectedToMac")
        let clears = try await rig.rpcs.waitForRPCs(RPCMethods.SessionClear.name, count: 2, from: "the phone", exactly: false)
        XCTAssertEqual(clears[1].params["session_id"], .string(EngineID.wire(rig.idle)))
        try await settle()
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionClear.name), 2, "one session.clear per command")

        // cancelExecution: through the dispatcher, to session.cancel; without an id, the shown one.
        XCTAssertNil(relay.handle(.cancelExecution, sessionId: nil))
        let cancel = try await rig.rpcs.waitForRPCs(RPCMethods.SessionCancel.name, count: 1, from: "the phone", exactly: false)[0]
        XCTAssertEqual(rig.cancelledByDispatcher, [rig.waiting], "the dispatcher's cancel, for the shown session")
        XCTAssertEqual(cancel.params["session_id"], .string(EngineID.wire(rig.waiting)))

        // Voice mode from the watch with the app in the background: the notice, nothing else.
        rig.appIsActive = false
        rig.appState.voiceFSMState = .inactive
        XCTAssertEqual(relay.handle(.toggleVoiceMode, sessionId: nil), .voiceNeedsForeground)
        XCTAssertEqual(rig.appState.voiceFSMState, .inactive)
        XCTAssertNil(relay.handle(.requestState, sessionId: nil), "the bridge answers it itself")
    }

    // MARK: The rig

    /// The engine with Beta («permiso», created first) and Alfa («parada», closed, and
    /// «ociosa»), besides each project's main session, the permission asked for in «permiso», and
    /// the phone connected with «ociosa» shown, voice speaking, the mic muted, the Mac's name and
    /// «only active».
    @MainActor
    func watchRig() async throws -> IOSWatchRig {
        let script = SessionAgentScript(turns: [
            SessionAgentScript.permission("Bash", command: "ls", then: [SessionAgentScript.say("Listado"), SessionAgentScript.stop]),
        ])
        let engine = try await startTCPEngine(try agentEngineOptions(script))
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "watch other")
        try await connectOrFail(other, engine)
        // The engine orders projects as they were created: Alfa first, as the golden one has it.
        let alfa = try await createProject("Alfa", color: "orange", icon: "hammer.fill", on: engine, with: other)
        let beta = try await createProject("Beta", color: "green", icon: "leaf.fill", on: engine, with: other)
        let waitingSession = try await createSession("permiso", in: beta, with: other)
        let stoppedSession = try await createSession("parada", in: alfa, with: other)
        let idleSession = try await createSession("ociosa", in: alfa, with: other)
        let waiting = try XCTUnwrap(EngineID.app(waitingSession.id))
        let stopped = try XCTUnwrap(EngineID.app(stoppedSession.id))
        let idle = try XCTUnwrap(EngineID.app(idleSession.id))
        let alfaMain = try XCTUnwrap(alfa.mainSessionID.flatMap(EngineID.app), "Alfa's main session")
        let betaMain = try XCTUnwrap(beta.mainSessionID.flatMap(EngineID.app), "Beta's main session")
        let ids = [waiting, stopped, idle]
        try await waitUntil(20, "the sessions running and idle") {
            let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return ids.allSatisfy { id in
                list.contains { EngineID.app($0.id) == id && $0.status == .running && $0.activity == .idle }
            }
        }
        _ = try await other.call(RPCMethods.SessionClose.self, .init(sessionID: EngineID.wire(stopped)),
                                 timeout: .seconds(10))
        _ = try await other.call(RPCMethods.SessionSend.self,
                                 .init(sessionID: EngineID.wire(waiting), messageID: UUID().uuidString.lowercased(),
                                       text: "lista los ficheros", voice: nil),
                                 timeout: .seconds(10))

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let rig = IOSWatchRig(engine: engine, other: other, connection: connection, appState: appState,
                              stopped: stopped, idle: idle, waiting: waiting, alfaMain: alfaMain, betaMain: betaMain)
        await connection.client.setRPCObserver(rig.rpcs.observer)
        let state = await connection.connect()
        guard state.isConnected else { throw IOSClientSetupError("not connected: \(state)\n\(engine.logSinceStart())") }
        try await waitUntil(20, "AppState has the sessions as the engine") {
            appState.sessions[alfaMain]?.isRunning == false && appState.sessions[betaMain]?.isRunning == false
                && appState.sessions[stopped]?.isRunning == false
                && appState.sessions[idle]?.isSessionReady == true && appState.sessions[idle]?.isProcessing == false
                && appState.sessions[waiting]?.isWaitingPermission == true
                && appState.projects.count == 2
        }
        connection.selectSession(idle)
        appState.voiceFSMState = .speaking
        appState.isMicMuted = true
        return rig
    }

    func createProject(_ name: String, color: String, icon: String, on engine: EngineHarness,
                       with client: EngineClient) async throws -> KoeWire.Project {
        let root = engine.root.appendingPathComponent("projects/\(name)", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        return try await client.call(RPCMethods.ProjectCreate.self,
                                     .init(name: name, rootDirectory: root.path, color: color, icon: icon),
                                     timeout: .seconds(10)).project
    }

    /// The snapshot as JSON with the session ids replaced by their place in `sessions`
    /// («session-0», …), sorted keys, so it compares with the golden file as text.
    static func normalized(_ snapshot: WatchStateSnapshot) throws -> String {
        let places = Dictionary(uniqueKeysWithValues: snapshot.sessions.enumerated().map { ($1.id.uuidString, "session-\($0)") })
        var object = try XCTUnwrap(try JSONSerialization.jsonObject(with: JSONEncoder().encode(snapshot)) as? [String: Any])
        if let active = object["activeSessionId"] as? String {
            object["activeSessionId"] = places[active] ?? "unknown"
        }
        let sessions = try XCTUnwrap(object["sessions"] as? [[String: Any]])
        object["sessions"] = sessions.map { session -> [String: Any] in
            var session = session
            session["id"] = (session["id"] as? String).flatMap { places[$0] } ?? "unknown"
            return session
        }
        return try canonical(object)
    }

    static func golden() throws -> String {
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("watch-snapshot.golden.json")
        return try canonical(JSONSerialization.jsonObject(with: Data(contentsOf: url)))
    }

    private static func canonical(_ object: Any) throws -> String {
        let data = try JSONSerialization.data(withJSONObject: object, options: [.prettyPrinted, .sortedKeys])
        return String(decoding: data, as: UTF8.self)
    }
}

/// The phone's side of a watch scenario: its `HostConnection` with the app's dispatcher
/// attached, the watch's command relay with doubles of the app's hooks, and the snapshot as
/// `WatchBridge` builds it.
@MainActor
final class IOSWatchRig {
    let engine: EngineHarness
    let other: EngineClient
    let connection: HostConnection
    let appState: AppState
    let dispatcher: ActionDispatcher
    let rpcs = SessionRPCLog()
    let stopped: UUID, idle: UUID, waiting: UUID
    /// Each project's main session, which the engine makes with the project.
    let alfaMain: UUID, betaMain: UUID
    let macName = "Mac de pruebas"
    let filter = SharedSessionListFilter.active.rawValue
    private(set) var relay: WatchCommandRelay!
    /// `iOSServices.connectIfNeeded` asked for by the relay.
    private(set) var connectRequests = 0
    /// The sessions the dispatcher's `onCancelExecution` got.
    private(set) var cancelledByDispatcher: [UUID] = []
    var appIsActive = true

    init(engine: EngineHarness, other: EngineClient, connection: HostConnection, appState: AppState,
         stopped: UUID, idle: UUID, waiting: UUID, alfaMain: UUID, betaMain: UUID) {
        self.engine = engine
        self.other = other
        self.connection = connection
        self.appState = appState
        self.stopped = stopped
        self.idle = idle
        self.waiting = waiting
        self.alfaMain = alfaMain
        self.betaMain = betaMain
        dispatcher = ActionDispatcher(state: appState)
        let chat = ChatEventHandler(appState: appState)
        dispatcher.chatEventHandler = chat
        let tts = MockTTSService()
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        connection.attach(dispatcher: dispatcher)
        let cancel = dispatcher.onCancelExecution
        dispatcher.onCancelExecution = { [weak self] sessionId in
            self?.cancelledByDispatcher.append(sessionId)
            cancel?(sessionId)
        }
        relay = WatchCommandRelay(
            appState: appState, dispatcher: dispatcher,
            connection: { [weak self] in self?.connection },
            connectIfNeeded: { [weak self] in
                self?.connectRequests += 1
                self?.connection.connectIfNeeded()
            },
            isAppActive: { [weak self] in self?.appIsActive ?? true })
    }

    /// What `WatchBridge.currentSnapshot()` builds now.
    func snapshot() -> WatchStateSnapshot {
        WatchSnapshotRule.snapshot(appState: appState, connected: connection.isConnected, macName: macName,
                                   sessionListFilter: filter)
    }

}
