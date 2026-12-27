// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// Moving to the engine's agent settings loses nothing and the app stops keeping them: the
/// Mac's old permission mode (seeded in a test `UserDefaults`) and co-authorship (a fake cloud
/// value) reach its own engine once and never overwrite a saved value nor a remote engine;
/// `session.create` carries no app mode; and «New session» follows the engine's default and its «New session» list.
@MainActor
final class EngineAgentSettingsImportTests: XCTestCase {
    private var defaults: UserDefaults!
    private var fake: FakeEngine!
    private var engine: StatefulAgentsEngine!
    private var client: EngineClient!

    override func setUp() async throws {
        try await super.setUp()
        let suite = "koe-agent-settings-import-\(UUID().uuidString)"
        defaults = try XCTUnwrap(UserDefaults(suiteName: suite))
        addTeardownBlock { UserDefaults().removePersistentDomain(forName: suite) }
    }

    /// The engine's settings with nothing saved: what an engine has right after updating.
    private static let unsaved = AgentSettings(
        sessionAgent: "claude_code", planAgent: "claude_code", coAuthorship: true,
        agents: [EngineAgentSettingsTests.config("claude_code", mode: .default),
                 EngineAgentSettingsTests.config("codex", mode: .autoMode)])

    private func connect(settings: AgentSettings = unsaved,
                         also: @escaping @Sendable (RPC) -> RPCResult? = { _ in nil }) async {
        fake = FakeEngine()
        engine = StatefulAgentsEngine(settings: settings, agents: EngineAgentCatalogTests.catalogue)
        fake.rpcResponder = { [engine] rpc in also(rpc) ?? engine!.answer(rpc) }
        client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        let client = client!
        addTeardownBlock { await client.disconnect() }
    }

    /// This Mac on the old Settings › Agent: `mode` chosen, co-authorship off in the cloud.
    private func importer(mode: AgentPermissionMode? = .autoMode, coAuthorshipOff: Bool = true) -> EngineAgentSettingsImport {
        if let mode { defaults.set(mode.rawValue, forKey: AgentPermissionMode.settingKey) }
        let defaults = defaults!
        return EngineAgentSettingsImport(defaults: defaults) {
            LegacyAgentSettings.read(defaults: defaults, coAuthorshipDisabled: coAuthorshipOff)
        }
    }

    private func sent<M: RPCMethod>(_ method: M.Type) -> [M.Params] {
        fake.transports.flatMap(\.sentFrames).compactMap {
            guard case .rpc(let rpc) = $0.message, rpc.method == M.name else { return nil }
            return try? rpc.params(M.self)
        }
    }

    // MARK: The one-time hand-over

    func testTheOldModeAndCoAuthorshipReachTheLocalEngineOnce() async throws {
        await connect()
        let importer = importer()

        await importer.run(on: client)

        let imports = sent(RPCMethods.AgentsImportSettings.self)
        XCTAssertEqual(imports, [AgentsImportSettingsParams(permissionMode: .autoMode, coAuthorship: false)])
        XCTAssertTrue(importer.isDone)
        // What the page reads afterwards is the engine's, with the Mac's values.
        let settings = try await client.call(RPCMethods.AgentsSettings.self, .init()).settings
        XCTAssertEqual(settings.agents.first { $0.id == "claude_code" }?.permissionMode, .autoMode)
        XCTAssertEqual(settings.coAuthorship, false)
        XCTAssertEqual(settings.coAuthorshipSaved, true)

        // The next connection hands over nothing, not even after the user resets a value.
        engine.settings = Self.unsaved
        await importer.run(on: client)
        XCTAssertEqual(sent(RPCMethods.AgentsImportSettings.self).count, 1)
    }

    func testValuesTheEngineAlreadySavedAreNotSent() async throws {
        var saved = Self.unsaved
        saved.agents[0].permissionMode = .acceptEdits
        saved.coAuthorship = true
        saved.coAuthorshipSaved = true
        await connect(settings: saved)
        let importer = importer()

        await importer.run(on: client)

        XCTAssertTrue(sent(RPCMethods.AgentsImportSettings.self).isEmpty)
        XCTAssertTrue(importer.isDone)
        XCTAssertEqual(engine.settings, saved)
    }

    func testOnlyTheValueTheEngineLacksIsSent() async throws {
        var saved = Self.unsaved
        saved.coAuthorship = true
        saved.coAuthorshipSaved = true
        await connect(settings: saved)

        await importer().run(on: client)

        XCTAssertEqual(sent(RPCMethods.AgentsImportSettings.self),
                       [AgentsImportSettingsParams(permissionMode: .autoMode)])
        XCTAssertEqual(engine.settings.coAuthorship, true)
    }

    func testAMacThatChoseNothingHandsOverNothing() async throws {
        await connect()
        let importer = importer(mode: nil, coAuthorshipOff: false)

        await importer.run(on: client)

        XCTAssertTrue(sent(RPCMethods.AgentsImportSettings.self).isEmpty)
        XCTAssertTrue(importer.isDone)
    }

    func testTheLocalEngineHostHandsOverOnConnecting() async throws {
        // The host hands over after `chat.watch`: answered, so the wait is not its rpc timeout.
        await connect(also: { rpc in
            rpc.method == RPCMethods.ChatWatch.name
                ? RPCResult(id: rpc.id, RPCMethods.ChatWatch.self, result: .init()) : nil
        })
        let host = EngineSessionHost { [client] in client! }
        host.settingsImport = importer()
        addTeardownBlock { @MainActor in host.stop() }

        try await host.start()

        try await waitUntil(2, "the hand-over") { !self.sent(RPCMethods.AgentsImportSettings.self).isEmpty }
        XCTAssertEqual(engine.settings.agents.first?.permissionMode, .autoMode)
    }

    func testARemoteEngineGetsNothing() async throws {
        let fake = FakeEngine()
        let engine = StatefulAgentsEngine(settings: Self.unsaved, agents: EngineAgentCatalogTests.catalogue)
        fake.rpcResponder = { rpc in engine.answer(rpc) }
        defaults.set(AgentPermissionMode.autoMode.rawValue, forKey: AgentPermissionMode.settingKey)

        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-remote-import-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: root)
        var configuration = HostConnection.Configuration(
            primary: EngineTCPEndpoint(host: "engine.tailnet", port: 1), identity: identity.device,
            trust: .pinned(identity.certificateDER), client: IOSClientScenarios.phoneInfo())
        configuration.timing.handshakeTimeout = .seconds(2)
        let factory = fake.factory
        configuration.wrapTransport = { _ in factory() }
        let connection = HostConnection(configuration: configuration, appState: nil)
        addTeardownBlock { await connection.stop() }

        _ = await connection.connect()
        // Followed like any engine (its catalogue is asked for), but nothing of this Mac's goes.
        try await waitUntil(3, "the remote catalogue") {
            fake.transports.flatMap(\.sentFrames).contains {
                if case .rpc(let rpc) = $0.message { return rpc.method == RPCMethods.AgentsList.name }
                return false
            }
        }
        try await Task.sleep(for: .milliseconds(100))
        let imports = fake.transports.flatMap(\.sentFrames).filter {
            if case .rpc(let rpc) = $0.message { return rpc.method == RPCMethods.AgentsImportSettings.name }
            return false
        }
        XCTAssertTrue(imports.isEmpty)
        XCTAssertEqual(engine.settings, Self.unsaved)
    }

    // MARK: session.create

    private func createdSession() -> KoeWire.Session {
        KoeWire.Session(id: UUID().uuidString.lowercased(), rev: 1, name: "New", kind: .agent,
                          projectID: UUID().uuidString.lowercased(), path: "~/p", fullPath: "/tmp/p",
                          sortOrder: 0, isOrchestrator: false, agentSessionID: "agent-new",
                          status: .running, activity: .idle, activeSubagentIDs: [], holdingPeerMessage: false)
    }

    /// The old Settings › Agent on a mode other than the default, so a missing
    /// `permission_mode` is the engine's settings' doing.
    private func withAppPermissionMode(_ mode: AgentPermissionMode) {
        let standard = UserDefaults.standard
        let saved = standard.object(forKey: AgentPermissionMode.settingKey)
        standard.set(mode.rawValue, forKey: AgentPermissionMode.settingKey)
        addTeardownBlock {
            if let saved { standard.set(saved, forKey: AgentPermissionMode.settingKey) } else {
                standard.removeObject(forKey: AgentPermissionMode.settingKey)
            }
        }
    }

    private func createOnHost(agent: AgentChoice?) async throws -> SessionCreateParams {
        let session = createdSession()
        await connect { rpc in
            guard rpc.method == RPCMethods.SessionCreate.name else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.SessionCreate.self, result: SessionCreateResult(session: session))
        }
        let host = EngineSessionHost { [client] in client! }
        host.settingsImport = importer(mode: nil, coAuthorshipOff: false)
        addTeardownBlock { @MainActor in host.stop() }
        _ = try await host.createSession(projectId: UUID(), name: "New", workingDirectory: nil, kind: .agent, agent: agent)
        return try XCTUnwrap(sent(RPCMethods.SessionCreate.self).last)
    }

    func testTheEngineGetsNoAppMode() async throws {
        withAppPermissionMode(.acceptEdits)
        let claude = AgentChoice(catalog: EngineAgentCatalogTests.catalogue[0])

        let withAgent = try await createOnHost(agent: claude)
        XCTAssertNil(withAgent.permissionMode)
        XCTAssertEqual(withAgent.agent, "claude_code")

        let byDefault = try await createOnHost(agent: nil)
        XCTAssertNil(byDefault.permissionMode)
    }

    // MARK: «New session»

    private static var choices: [AgentChoice] {
        EngineAgentCatalogTests.catalogue.map(AgentChoice.init(catalog:))
    }

    private static func settings(sessionAgent: String, hidden: Set<String>) -> AgentSettings {
        AgentSettings(sessionAgent: sessionAgent, planAgent: "claude_code", coAuthorship: true,
                      agents: EngineAgentCatalogTests.catalogue.map {
                          EngineAgentSettingsTests.config($0.id, newSession: !hidden.contains($0.id))
                      })
    }

    func testNewSessionHidesTheAgentsTurnedOffButNeverTheDefault() {
        let settings = Self.settings(sessionAgent: "fake-acp", hidden: ["codex", "fake-acp"])
        XCTAssertEqual(AgentChoices.newSession(Self.choices, settings: settings).map(\.id),
                       ["claude_code", "opencode", "fake-acp"])
        XCTAssertEqual(AgentChoices.newSession(Self.choices, settings: nil).map(\.id),
                       ["claude_code", "codex", "opencode", "fake-acp"], "until the engine's settings arrive")
    }

}
