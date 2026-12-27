// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The agent settings and the catalogue's changes over the in-memory engine of the client
/// core's tests: what is read and followed, that each change sends only what it changes, that
/// a refused or lost write leaves the engine's value, and «Check again», add and remove.
@MainActor
final class EngineAgentSettingsTests: XCTestCase {
    static func config(_ id: String, mode: PermissionMode? = nil, newSession: Bool = true, plans: Bool = true) -> AgentConfig {
        AgentConfig(id: id, effectivePermissionMode: mode, newSession: newSession, plans: plans)
    }

    static let settings = AgentSettings(
        sessionAgent: "claude_code", planAgent: "claude_code", coAuthorship: true,
        agents: [config("claude_code", mode: .default), config("codex", mode: .autoMode),
                 config("opencode", mode: .autoMode),
                 config("fake-acp", plans: false), config("gemini")])

    private var fake: FakeEngine!
    private var engine: StatefulAgentsEngine!
    private var client: EngineClient!

    private func connect() async {
        fake = FakeEngine()
        engine = StatefulAgentsEngine(settings: Self.settings, agents: EngineAgentCatalogTests.catalogue)
        fake.rpcResponder = { [engine] rpc in engine!.answer(rpc) }
        client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        let client = client!
        addTeardownBlock { await client.disconnect() }
    }

    private func startSettings() async throws -> EngineAgentSettings {
        let source = EngineAgentSettings()
        let client = client!
        source.start(engine: { client })
        addTeardownBlock { @MainActor in source.stop() }
        try await waitUntil(2, "the first settings") { source.settings != nil }
        return source
    }

    private func updates() -> [AgentsUpdateSettingsParams] {
        (fake.transports.flatMap(\.sentFrames)).compactMap {
            guard case .rpc(let rpc) = $0.message, rpc.method == RPCMethods.AgentsUpdateSettings.name else { return nil }
            return try? rpc.params(RPCMethods.AgentsUpdateSettings.self)
        }
    }

    private func sent(_ method: String) -> Int {
        fake.transports.flatMap(\.sentFrames).filter {
            if case .rpc(let rpc) = $0.message { return rpc.method == method }
            return false
        }.count
    }

    // MARK: Reading

    func testTheSettingsAreReadAndFollowed() async throws {
        await connect()
        let source = try await startSettings()
        XCTAssertEqual(source.config("codex")?.effectivePermissionMode, .autoMode)

        var changed = Self.settings
        changed.agents[1].permissionMode = .plan
        changed.agents[1].effectivePermissionMode = .plan
        fake.current?.deliver(Frame(AgentsSettingsChanged(settings: changed).asMessage, seq: 1))
        try await waitUntil(2, "another client's change") { source.config("codex")?.effectivePermissionMode == .plan }
    }

    /// The default agent of sessions an engine follows by itself, while unsaved, changes with
    /// what is installed and no event says so: «Check again» reads it again.
    func testReadingAgainShowsTheDefaultTheEngineFollowsByItself() async throws {
        await connect()
        let source = try await startSettings()
        XCTAssertEqual(source.settings?.sessionAgent, "claude_code")
        let before = sent(RPCMethods.AgentsSettings.name)
        engine.settings.sessionAgent = "codex"
        let failure = await source.readAgain()
        XCTAssertNil(failure)
        XCTAssertEqual(sent(RPCMethods.AgentsSettings.name), before + 1)
        XCTAssertEqual(source.settings?.sessionAgent, "codex")
        XCTAssertEqual(sent(RPCMethods.AgentsUpdateSettings.name), 0, "nothing is saved")
    }

    // MARK: Writing

    func testStartOnUseNeedsEngineSupportAndPreservesRestore() {
        var settings = Self.settings
        let change = AgentSettingsChange.startOnUse(false)
        XCTAssertNil(change.params(against: settings))
        settings.restoreSessions = true
        settings.startOnUse = true
        let params = change.params(against: settings)
        XCTAssertEqual(params?.startOnUse, false)
        XCTAssertNil(params?.restoreSessions)
        XCTAssertNil(change.params(against: change.applied(to: settings)))
    }

    func testEachChangeSendsOnlyWhatItChanges() async throws {
        await connect()
        let source = try await startSettings()

        await source.update(.permissionMode(agent: "codex", .plan))?.value
        await source.update(.newSession(agent: "codex", false))?.value
        await source.update(.model(agent: "gemini", "pro"))?.value
        await source.update(.model(agent: "gemini", nil))?.value
        await source.update(.sessionAgent("codex"))?.value
        await source.update(.coAuthorship(false))?.value

        XCTAssertEqual(updates(), [
            .init(agents: [AgentConfigUpdate(id: "codex", permissionMode: .plan)]),
            .init(agents: [AgentConfigUpdate(id: "codex", newSession: false)]),
            .init(agents: [AgentConfigUpdate(id: "gemini", model: "pro")]),
            .init(agents: [AgentConfigUpdate(id: "gemini", reset: [.model])]),
            .init(sessionAgent: "codex"),
            .init(coAuthorship: false),
        ])
        XCTAssertEqual(source.settings?.coAuthorship, false)
        XCTAssertEqual(source.config("codex")?.effectivePermissionMode, .plan)
    }

    func testAValueTheEngineAlreadyHasSendsNothing() async throws {
        await connect()
        let source = try await startSettings()
        XCTAssertNil(source.update(.newSession(agent: "codex", true)))
        XCTAssertNil(source.update(.plans(agent: "fake-acp", false)))
        XCTAssertEqual(sent(RPCMethods.AgentsUpdateSettings.name), 0)
    }

    func testARefusedChangeGoesBackToTheEnginesValueWithAWarning() async throws {
        await connect()
        let source = try await startSettings()
        engine.refusal = RPCError(code: .invalidParams, message: "Codex is the default agent of sessions")

        let write = source.update(.newSession(agent: "codex", false))
        XCTAssertEqual(source.config("codex")?.newSession, false, "shown at once")
        await write?.value
        XCTAssertEqual(source.config("codex")?.newSession, true)
        XCTAssertEqual(source.lastWriteError, L10n.agentSettingsWriteFailed(reason: "Codex is the default agent of sessions"))
    }

    func testAWriteLostToADisconnectionGoesBackToTheEnginesValue() async throws {
        await connect()
        let source = try await startSettings()
        engine.answers = false
        let write = source.update(.coAuthorship(false))
        try await waitUntil(2, "the write went") { self.sent(RPCMethods.AgentsUpdateSettings.name) == 1 }
        fake.current?.cut()
        await write?.value
        XCTAssertEqual(source.settings?.coAuthorship, true)
        XCTAssertNotNil(source.lastWriteError)
    }

    // MARK: The catalogue's changes

    private func startCatalog() async throws -> EngineAgentCatalog {
        let catalog = EngineAgentCatalog()
        let client = client!
        catalog.start(engine: { client })
        addTeardownBlock { @MainActor in catalog.stop() }
        try await waitUntil(2, "the first list") { catalog.status == .ready }
        return catalog
    }

    func testCheckAgainAsksTheEngineAndShowsWhatItFinds() async throws {
        await connect()
        let catalog = try await startCatalog()
        let before = sent(RPCMethods.AgentsList.name)
        engine.agents = EngineAgentCatalogTests.catalogue
            + [EngineAgentCatalogTests.agent("gemini", "Gemini CLI", provider: .acp)]
        engine.answers = false
        let check = Task { await catalog.checkAgain() }
        try await waitUntil(2, "the check is in flight") { catalog.isChecking }
        let second = await catalog.checkAgain()
        XCTAssertNil(second, "a second check waits for the first")
        engine.answers = true
        let pending = fake.current?.sentFrames.compactMap { frame -> RPC? in
            if case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.AgentsList.name { return rpc }
            return nil
        }.last
        fake.current?.deliver(Frame(engine.answer(try XCTUnwrap(pending))!))
        let failure = await check.value
        XCTAssertNil(failure)
        XCTAssertFalse(catalog.isChecking)
        XCTAssertEqual(sent(RPCMethods.AgentsList.name), before + 1)
        XCTAssertEqual(catalog.list.agents.last?.name, "Gemini CLI")
    }

    func testAddingAnAgentSendsItsExecutableAndArgumentsApart() async throws {
        await connect()
        let catalog = try await startCatalog()
        let failure = await catalog.add(name: " Qwen ", commandLine: "qwen --acp --profile \"my work\"")
        XCTAssertNil(failure)
        let params = fake.current?.sentFrames.compactMap { frame -> AgentsAddParams? in
            guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.AgentsAdd.name else { return nil }
            return try? rpc.params(RPCMethods.AgentsAdd.self)
        }
        XCTAssertEqual(params, [AgentsAddParams(name: "Qwen", command: "qwen", args: ["--acp", "--profile", "my work"])])
        XCTAssertEqual(catalog.list.agents.last?.id, "user-qwen")
        XCTAssertEqual(catalog.list.agents.last?.origin, .user)
    }

    func testARefusedAddShowsTheEnginesTextAndKeepsTheList() async throws {
        await connect()
        let catalog = try await startCatalog()
        engine.refusal = RPCError(code: .invalidParams, message: "npx is not allowed")
        let failure = await catalog.add(name: "Thing", commandLine: "npx thing")
        XCTAssertEqual(failure, "npx is not allowed")
        XCTAssertEqual(catalog.list.agents, EngineAgentCatalogTests.catalogue)
    }

    func testRemovingAnAgentTheUserAddedSendsItsId() async throws {
        await connect()
        let catalog = try await startCatalog()
        _ = await catalog.add(name: "Qwen", commandLine: "qwen --acp")
        let failure = await catalog.remove(id: "user-qwen")
        XCTAssertNil(failure)
        XCTAssertEqual(sent(RPCMethods.AgentsRemove.name), 1)
        XCTAssertFalse(catalog.list.agents.contains(where: { $0.id == "user-qwen" }))
    }

    func testTheCommandLineKeepsQuotedBlanksInOneWord() {
        XCTAssertEqual(AgentCommandLine.split("  qwen   --acp "), ["qwen", "--acp"])
        XCTAssertEqual(AgentCommandLine.split("'/Applications/My Agent/agent' --x ''"), ["/Applications/My Agent/agent", "--x", ""])
        XCTAssertEqual(AgentCommandLine.split(""), [])
    }
}

/// An engine that keeps the agent settings and the catalogue and answers as the real one does
/// for the cases the tests need; `refusal` refuses the next writes, `answers = false` leaves
/// every rpc unanswered.
final class StatefulAgentsEngine: @unchecked Sendable {
    private let lock = NSLock()
    private var _settings: AgentSettings
    private var _agents: [CatalogAgent]
    private var _refusal: RPCError?
    private var _answers = true

    init(settings: AgentSettings, agents: [CatalogAgent]) {
        _settings = settings
        _agents = agents
    }

    var agents: [CatalogAgent] {
        get { lock.withLock { _agents } }
        set { lock.withLock { _agents = newValue } }
    }
    var settings: AgentSettings {
        get { lock.withLock { _settings } }
        set { lock.withLock { _settings = newValue } }
    }
    var refusal: RPCError? {
        get { lock.withLock { _refusal } }
        set { lock.withLock { _refusal = newValue } }
    }
    var answers: Bool {
        get { lock.withLock { _answers } }
        set { lock.withLock { _answers = newValue } }
    }

    func answer(_ rpc: RPC) -> RPCResult? {
        lock.withLock {
            guard _answers else { return nil }
            switch rpc.method {
            case RPCMethods.AgentsSettings.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsSettings.self, result: .init(settings: _settings))
            case RPCMethods.AgentsList.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsList.self, result: .init(agents: _agents))
            case RPCMethods.AgentsUpdateSettings.name:
                if let refusal = _refusal { return RPCResult(id: rpc.id, error: refusal) }
                guard let params = try? rpc.params(RPCMethods.AgentsUpdateSettings.self) else { return nil }
                apply(params)
                return RPCResult(id: rpc.id, RPCMethods.AgentsUpdateSettings.self,
                                 result: .init(settings: _settings, changed: true))
            case RPCMethods.AgentsImportSettings.name:
                // As the engine: each value only where none is saved; the mode is Claude Code's.
                guard let params = try? rpc.params(RPCMethods.AgentsImportSettings.self) else { return nil }
                var modeApplied = false
                var coAuthorshipApplied = false
                if let mode = params.permissionMode,
                   let index = _settings.agents.firstIndex(where: { $0.id == "claude_code" }),
                   _settings.agents[index].permissionMode == nil {
                    _settings.agents[index].permissionMode = mode
                    _settings.agents[index].effectivePermissionMode = mode
                    modeApplied = true
                }
                if let kept = params.coAuthorship, _settings.coAuthorshipSaved != true {
                    _settings.coAuthorship = kept
                    _settings.coAuthorshipSaved = true
                    coAuthorshipApplied = true
                }
                return RPCResult(id: rpc.id, RPCMethods.AgentsImportSettings.self,
                                 result: .init(settings: _settings, permissionModeApplied: modeApplied,
                                               coAuthorshipApplied: coAuthorshipApplied))
            case RPCMethods.AgentsAdd.name:
                if let refusal = _refusal { return RPCResult(id: rpc.id, error: refusal) }
                guard let params = try? rpc.params(RPCMethods.AgentsAdd.self) else { return nil }
                let agent = CatalogAgent(id: "user-" + params.name.lowercased(), name: params.name, provider: .acp,
                                         origin: .user, installed: true, login: .unchecked,
                                         command: params.command, args: params.args)
                _agents.append(agent)
                return RPCResult(id: rpc.id, RPCMethods.AgentsAdd.self, result: .init(agent: agent))
            case RPCMethods.AgentsRemove.name:
                guard let params = try? rpc.params(RPCMethods.AgentsRemove.self) else { return nil }
                _agents.removeAll { $0.id == params.id }
                return RPCResult(id: rpc.id, RPCMethods.AgentsRemove.self, result: .init())
            default:
                return nil
            }
        }
    }

    private func apply(_ params: AgentsUpdateSettingsParams) {
        if let id = params.sessionAgent { _settings.sessionAgent = id; _settings.sessionAgentSaved = true }
        if let id = params.planAgent { _settings.planAgent = id; _settings.planAgentSaved = true }
        if let kept = params.coAuthorship { _settings.coAuthorship = kept; _settings.coAuthorshipSaved = true }
        for update in params.agents ?? [] {
            guard let index = _settings.agents.firstIndex(where: { $0.id == update.id }) else { continue }
            var config = _settings.agents[index]
            if update.reset?.contains(.model) == true { config.model = nil; config.effectiveModel = nil }
            if let mode = update.permissionMode { config.permissionMode = mode; config.effectivePermissionMode = mode }
            if let model = update.model { config.model = model; config.effectiveModel = model }
            if let shown = update.newSession { config.newSession = shown; config.newSessionSaved = true }
            if let allowed = update.plans { config.plans = allowed; config.plansSaved = true }
            _settings.agents[index] = config
        }
    }
}
