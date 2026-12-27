// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The user's MCP servers of Settings › MCP Servers through the engine (`EngineUserMCPServers`), over
/// the in-memory engine of the client core's tests: what is read, the methods each change sends
/// (always `scope: user` and no project), a name another server has, and that after a refused
/// write the section shows what the engine has.
@MainActor
final class EngineUserMCPServersTests: XCTestCase {
    static let echo = McpServerDefinition(type: .stdio, command: "npx", args: ["-y", "echo-mcp"])
    static let docs = McpServerDefinition(type: .http, url: "https://docs.example.com/mcp")

    private var fake: FakeEngine!
    private var engine: StatefulUserMCPEngine!
    private var client: EngineClient!

    private func connect() async -> EngineUserMCPServers {
        fake = FakeEngine()
        engine = StatefulUserMCPEngine(servers: ["echo": Self.echo, "docs": Self.docs])
        fake.rpcResponder = { [engine] rpc in engine!.answer(rpc) }
        client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        let client = client!
        addTeardownBlock { await client.disconnect() }
        return EngineUserMCPServers(engine: { client })
    }

    private func sentMethods() -> [String] {
        fake.transports.flatMap(\.sentFrames).compactMap {
            if case .rpc(let rpc) = $0.message, rpc.method.hasPrefix("mcp_config.") { return rpc.method }
            return nil
        }
    }

    private func sent<M: RPCMethod>(_ method: M.Type) -> [M.Params] {
        fake.transports.flatMap(\.sentFrames).compactMap {
            guard case .rpc(let rpc) = $0.message, rpc.method == M.name else { return nil }
            return try? rpc.params(M.self)
        }
    }

    func testTheUserServersAreReadFromTheEngine() async throws {
        let source = await connect()
        try await source.load()
        XCTAssertEqual(source.status, .ready)
        XCTAssertEqual(Set(source.servers.keys), ["echo", "docs"])
        XCTAssertEqual(source.servers["echo"]?.command, "npx")
        XCTAssertEqual(source.servers["docs"]?.url, "https://docs.example.com/mcp")
        XCTAssertEqual(sentMethods(), [RPCMethods.McpConfigUserServers.name])
    }

    func testPreviewDoesNotSaveAndToggleReloads() async throws {
        let source = await connect()
        let preview = try await source.parse("npx echo")
        XCTAssertEqual(preview.first?.name, "echo")
        XCTAssertTrue(source.servers.isEmpty)
        try await source.toggle(XCTUnwrap(preview.first))
        XCTAssertEqual(sent(RPCMethods.McpConfigSetUserEnabled.self), [.init(name: "echo", enabled: false)])
        XCTAssertEqual(sentMethods().last, RPCMethods.McpConfigUserServers.name)
        XCTAssertTrue(sent(RPCMethods.McpConfigSave.self).isEmpty)
    }

    func testChangingDestinationClearsSecretsBeforeReview() {
        var endpoint = MCPServerDefinition(transport: .http, url: "https://docs.example/a",
                                           headers: [.init(key: "Token", value: "private")])
        let original = endpoint
        endpoint.changeEndpoint(to: .init(transport: .http, url: "https://docs.example/b"))
        XCTAssertEqual(endpoint.headers.first?.value, "private")
        endpoint.changeEndpoint(to: .init(transport: .http, url: "https://new.example/b"))
        XCTAssertEqual(endpoint.headers.first?.value, "")
        XCTAssertTrue(endpoint.needsReplacement(from: original))
        endpoint.headers[0].value = "new"
        XCTAssertFalse(endpoint.needsReplacement(from: original))
    }

    func testRestartRechecksActivityAfterConfirmation() async throws {
        let source = await connect()
        var session = EngineSessionTranslatorTests.session(rev: 1)
        engine.pendingSession = session
        try await source.load()
        XCTAssertTrue(source.readyToRestart.contains(session.id))
        session.activity = .working
        engine.pendingSession = session
        try await source.restart()
        XCTAssertTrue(sent(RPCMethods.SessionClose.self).isEmpty)
        XCTAssertTrue(sent(RPCMethods.SessionStart.self).isEmpty)
        XCTAssertEqual(source.pending, [session.id])
        XCTAssertTrue(source.readyToRestart.isEmpty)
    }

    func testGlobalOffOverridesTheProjectSwitch() throws {
        let server = McpServer(name: "docs", origin: .user, definition: Self.docs,
                               enabled: false, disabledByUser: true, disabled: false, overrides: false)
        let row = try XCTUnwrap(EngineMCPConfigWire.server(server))
        XCTAssertFalse(row.isEnabled)
        XCTAssertFalse(row.isDisabled)
        XCTAssertTrue(row.disabledByUser)
    }

    func testAddingAServerSavesItInTheUserScopeAndReadsAgain() async throws {
        let source = await connect()
        try await source.load()
        let definition = MCPServerDefinition(transport: .stdio, command: "uvx", args: ["sentry-mcp"])
        try await source.save(name: "sentry", definition: definition, original: nil)

        let saves = sent(RPCMethods.McpConfigSave.self)
        XCTAssertEqual(saves.count, 1)
        XCTAssertEqual(saves.first?.scope, .user)
        XCTAssertNil(saves.first?.projectID, "the user scope has no project")
        XCTAssertNil(saves.first?.originalName)
        XCTAssertEqual(saves.first?.definition.command, "uvx")
        XCTAssertEqual(source.servers["sentry"]?.args, ["sentry-mcp"], "the engine's state is read again")
        XCTAssertEqual(sentMethods(), [RPCMethods.McpConfigUserServers.name, RPCMethods.McpConfigSave.name,
                                       RPCMethods.McpConfigUserServers.name])
    }

    func testEditingAndRenamingSendTheOriginalNameOnlyOnARename() async throws {
        let source = await connect()
        try await source.load()
        var changed = EngineMCPConfigWire.definition(Self.echo)
        changed.args = ["-y", "echo-mcp", "--verbose"]
        try await source.save(name: "echo", definition: changed, original: "echo")
        try await source.save(name: "echo2", definition: changed, original: "echo")

        let saves = sent(RPCMethods.McpConfigSave.self)
        XCTAssertEqual(saves.map(\.name), ["echo", "echo2"])
        XCTAssertEqual(saves.map(\.originalName), [nil, "echo"])
        XCTAssertNil(source.servers["echo"])
        XCTAssertEqual(source.servers["echo2"]?.args.last, "--verbose")
    }

    func testANameAnotherServerHasIsRefusedWithoutWriting() async throws {
        let source = await connect()
        try await source.load()
        do {
            try await source.save(name: "docs", definition: MCPServerDefinition(transport: .stdio, command: "x"),
                                  original: nil)
            XCTFail("a new server onto an existing name")
        } catch MCPConfigError.nameTaken(let name) {
            XCTAssertEqual(name, "docs")
        }
        XCTAssertTrue(sent(RPCMethods.McpConfigSave.self).isEmpty)
    }

    func testRemovingAServerSendsTheUserScope() async throws {
        let source = await connect()
        try await source.load()
        try await source.remove("docs")

        let removes = sent(RPCMethods.McpConfigRemove.self)
        XCTAssertEqual(removes, [McpConfigRemoveParams(scope: .user, name: "docs")])
        XCTAssertEqual(Set(source.servers.keys), ["echo"])
    }

    func testARefusedWriteShowsTheEngineReasonAndTheEngineState() async throws {
        let source = await connect()
        try await source.load()
        engine.refusal = RPCError(code: .unavailable, message: "claude: command not found")
        do {
            try await source.save(name: "new", definition: MCPServerDefinition(transport: .stdio, command: "x"),
                                  original: nil)
            XCTFail("the engine refused it")
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("claude: command not found"),
                          "the engine's text as it came: \(error.localizedDescription)")
        }
        XCTAssertNil(source.servers["new"])
        XCTAssertEqual(Set(source.servers.keys), ["echo", "docs"])
        XCTAssertFalse(source.isWorking)
    }

    func testAConflictFromTheEngineReadsAsANameTaken() async throws {
        let source = await connect()
        try await source.load()
        engine.refusal = RPCError(code: .conflict, message: "taken")
        do {
            try await source.save(name: "fresh", definition: MCPServerDefinition(transport: .stdio, command: "x"),
                                  original: nil)
            XCTFail("the engine refused it")
        } catch MCPConfigError.nameTaken(let name) {
            XCTAssertEqual(name, "fresh")
        }
    }

    func testTheProjectDataKeepsOneSourceUntilReset() {
        let data = EngineProjectData(engine: { throw EngineServiceError.shutDown })
        let source = data.userMCPServers()
        XCTAssertTrue(source === data.userMCPServers())
        data.reset()
        XCTAssertFalse(source === data.userMCPServers())
    }
}

/// The engine's user MCP servers, answering `mcp_config.user_servers`, `.save` and `.remove`
/// as the engine does for `scope: user`.
final class StatefulUserMCPEngine: @unchecked Sendable {
    private let lock = NSLock()
    private var _servers: [String: McpServerDefinition]
    private var _refusal: RPCError?
    private var _pendingSession: KoeWire.Session?
    var pendingSession: KoeWire.Session? {
        get { lock.withLock { _pendingSession } }
        set { lock.withLock { _pendingSession = newValue } }
    }

    init(servers: [String: McpServerDefinition]) {
        _servers = servers
    }

    var refusal: RPCError? {
        get { lock.withLock { _refusal } }
        set { lock.withLock { _refusal = newValue } }
    }

    func answer(_ rpc: RPC) -> RPCResult? {
        lock.withLock {
            switch rpc.method {
            case RPCMethods.McpConfigUserServers.name:
                let servers = _servers.keys.sorted().map {
                    McpServer(name: $0, origin: .user, definition: _servers[$0]!, enabled: true, disabled: false,
                              overrides: false)
                }
                return RPCResult(id: rpc.id, RPCMethods.McpConfigUserServers.self,
                                 result: .init(pendingSessionIDs: _pendingSession.map { [$0.id] }, servers: servers))
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, asOfSeq: 1,
                                 result: .init(sessions: _pendingSession.map { [$0] } ?? []))
            case RPCMethods.McpConfigParse.name:
                let row = McpServer(name: "echo", origin: .user, definition: _servers["echo"]!,
                                    enabled: true, disabled: false, overrides: false)
                return RPCResult(id: rpc.id, RPCMethods.McpConfigParse.self, result: .init(servers: [row]))
            case RPCMethods.McpConfigSetUserEnabled.name:
                return RPCResult(id: rpc.id, RPCMethods.McpConfigSetUserEnabled.self, result: .init())
            case RPCMethods.McpConfigSave.name:
                if let refusal = _refusal { return RPCResult(id: rpc.id, error: refusal) }
                guard let params = try? rpc.params(RPCMethods.McpConfigSave.self), params.scope == .user,
                      params.projectID == nil else {
                    return RPCResult(id: rpc.id, error: RPCError(code: .invalidParams, message: "scope"))
                }
                if let original = params.originalName, original != params.name {
                    _servers[original] = nil
                }
                _servers[params.name] = params.definition
                return RPCResult(id: rpc.id, RPCMethods.McpConfigSave.self, result: .init())
            case RPCMethods.McpConfigRemove.name:
                if let refusal = _refusal { return RPCResult(id: rpc.id, error: refusal) }
                guard let params = try? rpc.params(RPCMethods.McpConfigRemove.self), params.scope == .user,
                      params.projectID == nil else {
                    return RPCResult(id: rpc.id, error: RPCError(code: .invalidParams, message: "scope"))
                }
                guard _servers.removeValue(forKey: params.name) != nil else {
                    return RPCResult(id: rpc.id, error: RPCError(code: .notFound, message: "no server"))
                }
                return RPCResult(id: rpc.id, RPCMethods.McpConfigRemove.self, result: .init())
            default:
                return nil
            }
        }
    }
}
