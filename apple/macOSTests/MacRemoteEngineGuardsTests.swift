// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac as a client of remote engines next to its local one: the remote engines'
/// connections share the Mac's `AppState`, which already holds the local engine's sessions
/// (unmarked, written by `MacOpenPanels`). No remote engine replaces a local session, every
/// remote session takes an alias, none writes the device-wide state, and a device rpc names
/// only a session of its own engine. Two `HostConnection`s over two in-memory engines.
@MainActor
final class MacRemoteEngineGuardsTests: XCTestCase {
    private let homeId = UUID()
    private let cloudId = UUID()
    private let homeSession = UUID()
    private let cloudSession = UUID()
    /// A session of the Mac's own engine, unmarked in `AppState`.
    private let localSession = UUID()
    private var home: FakeEngine!
    private var cloud: FakeEngine!
    private var state: AppState!
    private var engines: HostConnections!
    private var identityRoot: URL?
    private var nextID = 0

    override func setUp() async throws {
        try await super.setUp()
        state = AppState()
        var local = SessionSnapshot(id: localSession)
        local.name = "local"
        state.upsertSession(local)
        engines = HostConnections(appState: state, focusWritesDeviceState: false, aliasesEverySession: true)
        home = FakeEngine()
        cloud = FakeEngine()
        let homeWire = [Self.session(homeSession, name: "casa")]
        // The cloud engine also has a session with the local session's UUID.
        let cloudWire = [Self.session(cloudSession, name: "nube"), Self.session(localSession, name: "impostora")]
        home.rpcResponder = { Self.answer($0, sessions: homeWire) }
        cloud.rpcResponder = { Self.answer($0, sessions: cloudWire) }
    }

    override func tearDown() async throws {
        if let engines {
            for id in Array(engines.connections.keys) { await engines.close(id) }
        }
        engines = nil
        home = nil
        cloud = nil
        if let identityRoot { try? FileManager.default.removeItem(at: identityRoot) }
        identityRoot = nil
        try await super.tearDown()
    }

    private static func session(_ id: UUID, name: String) -> KoeWire.Session {
        KoeWire.Session(id: EngineID.wireForm(id), rev: 1, name: name, kind: .agent, path: "~/\(name)",
                          fullPath: "/tmp/\(name)", sortOrder: 0, isOrchestrator: false,
                          agentSessionID: "agent-\(name)", status: .stopped, activity: .idle, turnOrigin: nil,
                          activeSubagentIDs: [], pendingPermission: nil, holdingPeerMessage: false)
    }

    private nonisolated static func answer(_ rpc: RPC, sessions: [KoeWire.Session]) -> RPCResult? {
        if rpc.method == RPCMethods.SessionList.name {
            return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: sessions))
        }
        return RPCResult(id: rpc.id, result: [:])
    }

    private func configuration(_ engine: FakeEngine) throws -> HostConnection.Configuration {
        let root = identityRoot ?? FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-mac-remote-guards-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        identityRoot = root
        let identity = try IOSTestIdentity.make(commonName: "Test Mac \(UUID().uuidString.prefix(4))", in: root)
        var configuration = HostConnection.Configuration(
            primary: EngineTCPEndpoint(host: "engine.local", port: 1), fallback: nil, identity: identity.device,
            trust: .pinned(identity.certificateDER), client: IOSClientScenarios.phoneInfo())
        configuration.timing.handshakeTimeout = .seconds(2)
        let factory = engine.factory
        configuration.wrapTransport = { _ in factory() }
        return configuration
    }

    private func alias(_ id: UUID, _ engine: UUID) -> UUID { EngineSessionAliases.alias(of: id, engine: engine) }

    /// Both engines connected, with every one of their sessions merged under its alias.
    private func connectBoth() async throws {
        engines.open(homeId, configuration: try configuration(home))
        engines.open(cloudId, configuration: try configuration(cloud))
        try await waitUntil(5, "both engines' sessions") {
            self.state.sessionRef(self.alias(self.homeSession, self.homeId))?.engineId == self.homeId
                && self.state.sessionRef(self.alias(self.cloudSession, self.cloudId))?.engineId == self.cloudId
                && self.state.sessionRef(self.alias(self.localSession, self.cloudId))?.engineId == self.cloudId
        }
    }

    /// Sends one device rpc from `engine` and waits for its `rpc_result`.
    private func call<M: RPCMethod>(_ engine: FakeEngine, _ method: M.Type, _ params: M.Params) async throws -> RPCResult {
        nextID += 1
        let id = "d\(nextID)"
        let transport = engine.current
        transport?.deliver(Frame(RPC(id: id, M.self, params: params)))
        return try await within(5, "rpc_result \(id)") {
            while true {
                for frame in transport?.sentFrames ?? [] {
                    if case .rpcResult(let result) = frame.message, result.id == id { return result }
                }
                try await Task.sleep(for: .milliseconds(2))
            }
        }
    }

    // MARK: AppState

    func testARemoteSessionWithALocalSessionsIdNeverReplacesIt() async throws {
        try await connectBoth()

        XCTAssertEqual(state.sessions[localSession]?.name, "local")
        XCTAssertNil(state.sessionRef(localSession), "the local session stays unmarked")
        XCTAssertEqual(state.sessions[alias(localSession, cloudId)]?.name, "impostora")
    }

    func testEveryRemoteSessionTakesAnAliasEvenWithoutAClash() async throws {
        try await connectBoth()

        XCTAssertNil(state.sessions[homeSession])
        XCTAssertNil(state.sessions[cloudSession])
        XCTAssertEqual(state.sessions[alias(homeSession, homeId)]?.name, "casa")
        XCTAssertEqual(state.sessions[alias(cloudSession, cloudId)]?.name, "nube")
        // Outbound, the alias is the engine's own id again.
        XCTAssertEqual(EngineID.wire(alias(cloudSession, cloudId)), EngineID.wireForm(cloudSession))
    }

    func testLosingAnEngineLeavesTheLocalSessionAndTheOtherEngine() async throws {
        try await connectBoth()

        await engines.close(cloudId)

        XCTAssertEqual(state.sessions[localSession]?.name, "local")
        XCTAssertEqual(state.sessions[alias(homeSession, homeId)]?.name, "casa")
        XCTAssertNil(state.sessions[alias(cloudSession, cloudId)])
        XCTAssertNil(state.sessions[alias(localSession, cloudId)])
    }

    func testNoRemoteEngineWritesTheDeviceWideState() async throws {
        try await connectBoth()

        XCTAssertEqual(engines.focusedId, homeId)
        XCTAssertTrue(engines.connections.values.allSatisfy { !$0.writesDeviceState })
        engines.focus(cloudId)
        XCTAssertTrue(engines.connections.values.allSatisfy { !$0.writesDeviceState })
    }

    func testTheDefaultsStayIOSs() {
        let ios = HostConnections(appState: AppState())
        XCTAssertTrue(ios.focusWritesDeviceState)
        XCTAssertFalse(ios.aliasesEverySession)
    }

    // MARK: Device rpcs name only their own engine's sessions

    func testADeviceRPCForAnotherEnginesOrTheLocalOrAnUnknownSessionIsNotFound() async throws {
        try await connectBoth()
        let sinks = DeviceSinksDouble()
        try XCTUnwrap(engines.connections[homeId]).deviceSinks = sinks

        for (what, target) in [
            ("the cloud engine's session", EngineID.wireForm(cloudSession)),
            ("the cloud engine's session by its app id", EngineID.wireForm(alias(cloudSession, cloudId))),
            ("the local engine's session", EngineID.wireForm(localSession)),
            ("an unknown session", EngineID.wireForm(UUID())),
        ] {
            let result = try await call(home, RPCMethods.ClipboardCopy.self, .init(sessionID: target, text: "x"))
            XCTAssertEqual(result.error?.code, .notFound, what)
        }
        XCTAssertTrue(sinks.isUntouched)

        let own = try await call(home, RPCMethods.ClipboardCopy.self,
                                 .init(sessionID: EngineID.wireForm(homeSession), text: "hola"))
        XCTAssertNil(own.error)
        XCTAssertEqual(sinks.copied, ["hola"])
    }

    /// The cloud engine's own session with the local session's UUID is the cloud's, under its
    /// alias; the call never reaches the local session.
    func testAnEnginesOwnSessionThatClashesWithALocalOneIsItsOwn() async throws {
        try await connectBoth()
        let sinks = DeviceSinksDouble()
        try XCTUnwrap(engines.connections[cloudId]).deviceSinks = sinks

        let result = try await call(cloud, RPCMethods.ClipboardCopy.self,
                                    .init(sessionID: EngineID.wireForm(localSession), text: "nube"))

        XCTAssertNil(result.error)
        XCTAssertEqual(sinks.copied, ["nube"])
        XCTAssertEqual(state.sessions[localSession]?.name, "local")
    }
}
