// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import os
import KoeWire
import XCTest
@testable import KoeCode

/// The project's MCP tab and Settings › Agents with the in-memory engine of the client core's
/// tests: how the project's own servers, what they lack and who skips them reach the tab, and «Guardar en el proyecto».
@MainActor
final class EngineMCPProjectStoreTests: XCTestCase {
    static let project = UUID()
    static let stripe = McpServerDefinition(type: .http, url: "https://mcp.stripe.com", headers: ["Authorization": ""])
    static let aws = McpServerDefinition(type: .stdio, command: "uvx", args: ["mcp-proxy-for-aws"], env: ["AWS_PROFILE": "dev"])

    private var fake: FakeEngine!

    private func connect() async -> EngineClient {
        fake = FakeEngine()
        let result = McpConfigGetResult(folders: ["/srv/web"], servers: [
            McpServer(name: "aws", origin: .local, definition: Self.aws, enabled: true, disabled: false, overrides: false),
            McpServer(name: "stripe", origin: .engine, definition: Self.stripe, enabled: false, disabled: true,
                      overrides: false, missingValues: ["Authorization"]),
            McpServer(name: "events", origin: .user, definition: McpServerDefinition(type: .sse, url: "https://e/sse"),
                      enabled: true, disabled: false, overrides: false, agentsSkipping: [.codex]),
        ])
        fake.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.McpConfigGet.name:
                return RPCResult(id: rpc.id, RPCMethods.McpConfigGet.self, result: result)
            case RPCMethods.McpConfigUserServers.name:
                return RPCResult(id: rpc.id, RPCMethods.McpConfigUserServers.self, result: .init(servers: []))
            case RPCMethods.McpConfigSave.name:
                return RPCResult(id: rpc.id, RPCMethods.McpConfigSave.self, result: .init())
            case RPCMethods.McpConfigRemove.name:
                return RPCResult(id: rpc.id, RPCMethods.McpConfigRemove.self, result: .init())
            case RPCMethods.McpConfigSaveToProject.name:
                return RPCResult(id: rpc.id, RPCMethods.McpConfigSaveToProject.self, result: .init())
            case RPCMethods.McpConfigSetEnabled.name:
                return RPCResult(id: rpc.id, RPCMethods.McpConfigSetEnabled.self, result: .init())
            default:
                return nil
            }
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        return client
    }

    private func sent<M: RPCMethod>(_ method: M.Type) -> [M.Params] {
        fake.transports.flatMap(\.sentFrames).compactMap {
            guard case .rpc(let rpc) = $0.message, rpc.method == M.name else { return nil }
            return try? rpc.params(M.self)
        }
    }

    func testTheProjectsOwnServersReachTheTabWithWhatTheyLackAndWhoSkipsThem() async throws {
        let client = await connect()
        let source = EngineMCPConfigSource(projectId: Self.project, engine: { client })
        await source.load()
        let state = try XCTUnwrap(source.state)
        let groups = MCPServerGroups(state.servers)
        XCTAssertEqual(groups.own.map(\.name), ["stripe", "aws"], "the project's own first, then the local ones")
        XCTAssertEqual(groups.own.map(\.scope), [.engine, .local])
        let stripe = groups.own[0]
        XCTAssertEqual(stripe.missingValues, ["Authorization"])
        XCTAssertFalse(stripe.isEnabled)
        XCTAssertEqual(MCPEditorRequest.editing(stripe)?.focusKey, "Authorization")
        XCTAssertEqual(groups.user.first?.agentsSkipping, [.codex])
        XCTAssertEqual(EngineMCPConfigWire.origin(.engine), .engine)
    }

    func testANewServerOfTheProjectIsSavedInItsOwnStore() async throws {
        let client = await connect()
        let source = EngineMCPConfigSource(projectId: Self.project, engine: { client })
        await source.load()
        let definition = MCPServerDefinition(transport: .stdio, command: "npx", args: ["github-mcp"])
        try await source.save(scope: .engine, name: "github", definition: definition, original: nil)
        let saves = sent(RPCMethods.McpConfigSave.self)
        XCTAssertEqual(saves.map(\.scope), [.engine])
        XCTAssertEqual(saves.first?.projectID, EngineID.wire(Self.project))
        // A new server onto a name the project's own has is refused before anything is sent.
        do {
            try await source.save(scope: .engine, name: "stripe", definition: definition, original: nil)
            XCTFail("a new server onto an existing name")
        } catch MCPConfigError.nameTaken(let name) {
            XCTAssertEqual(name, "stripe")
        }
        XCTAssertEqual(sent(RPCMethods.McpConfigSave.self).count, 1)
    }

    /// «Guardar en el proyecto» is one call to the engine, `mcp_config.save_to_project`, which saves
    /// the server among the project's own and removes its local copies: the app chains nothing and
    /// sends no definition.
    func testSavingALocalServerInTheProjectIsOneCallToTheEngine() async throws {
        let client = await connect()
        let source = EngineMCPConfigSource(projectId: Self.project, engine: { client })
        await source.load()
        let aws = try XCTUnwrap(source.state?.servers.first { $0.name == "aws" })
        XCTAssertTrue(aws.isInClaudeCodeConfig)
        try await source.saveToProject(aws)

        XCTAssertEqual(sent(RPCMethods.McpConfigSaveToProject.self),
                       [McpConfigSaveToProjectParams(projectID: EngineID.wire(Self.project), name: "aws")])
        XCTAssertTrue(sent(RPCMethods.McpConfigSave.self).isEmpty)
        XCTAssertTrue(sent(RPCMethods.McpConfigRemove.self).isEmpty)
        XCTAssertEqual(sent(RPCMethods.McpConfigGet.self).count, 2, "read again after the change")
    }

    /// When the engine saved the server but could not remove its local copy, the error reaches the
    /// tab and the server comes back as the project's own with the copy marked: the row keeps the
    /// local mark and «Guardar en el proyecto», which sends the same call again.
    func testACopyLeftInClaudeCodeKeepsTheMarkAndTheAction() async throws {
        fake = FakeEngine()
        let moved = OSAllocatedUnfairLock(initialState: false)
        let left = "MCP server aws is the project's own now, but its local copy is still in Claude Code's configuration"
        fake.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.McpConfigGet.name:
                let aws = moved.withLock { $0 }
                    ? McpServer(name: "aws", origin: .engine, definition: Self.aws, enabled: true, disabled: false,
                                overrides: false, localCopy: true)
                    : McpServer(name: "aws", origin: .local, definition: Self.aws, enabled: true, disabled: false,
                                overrides: false)
                return RPCResult(id: rpc.id, RPCMethods.McpConfigGet.self,
                                 result: McpConfigGetResult(folders: ["/srv/web"], servers: [aws]))
            case RPCMethods.McpConfigSaveToProject.name:
                moved.withLock { $0 = true }
                return RPCResult(id: rpc.id, error: RPCError(code: .unavailable, message: left))
            default:
                return nil
            }
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        let source = EngineMCPConfigSource(projectId: Self.project, engine: { client })
        await source.load()
        let aws = try XCTUnwrap(source.state?.servers.first { $0.name == "aws" })
        do {
            try await source.saveToProject(aws)
            XCTFail("the engine's error should reach the tab")
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("local copy is still"), "\(error)")
        }
        let after = try XCTUnwrap(source.state?.servers.first { $0.name == "aws" })
        XCTAssertEqual(after.scope, .engine)
        XCTAssertTrue(after.hasLocalCopy)
        XCTAssertTrue(after.isInClaudeCodeConfig, "the row keeps the local mark and «Guardar en el proyecto»")
        XCTAssertEqual(MCPServerGroups(source.state?.servers ?? []).own.map(\.name), ["aws"])

        try? await source.saveToProject(after)
        XCTAssertEqual(sent(RPCMethods.McpConfigSaveToProject.self).count, 2, "the same call again")
    }

    // MARK: The iPad's tab: the servers, their switch and nothing else

    /// The iPad hides the tab where its rules say so and in a session without a project.
    func testTheTabsRulesHideTheMCPTab() {
        let rules = { (unavailable: Set<SessionTab>) in
            SessionTabRules(hasProject: true, isKoe: false, hasGitRepository: true, hasWebPage: false,
                            unavailable: unavailable).hidden
        }
        XCTAssertTrue(rules([.mcp]).contains(.mcp))
        XCTAssertFalse(rules([]).contains(.mcp))
        XCTAssertTrue(SessionTabRules(hasProject: false, isKoe: false, hasGitRepository: true, hasWebPage: false)
            .hidden.contains(.mcp), "a session without a project has no project tab")
    }

    /// What the engine sends a device: every value masked. The tab keeps them masked, its lines show
    /// none, and what a server lacks or who skips it still reaches the rows.
    func testADevicesServersKeepTheirValuesMasked() async throws {
        let masked = "••••"
        fake = FakeEngine()
        let result = McpConfigGetResult(folders: ["/srv/web"], servers: [
            McpServer(name: "stripe", origin: .engine,
                      definition: McpServerDefinition(type: .http, url: "https://mcp.stripe.com",
                                                      headers: ["Authorization": masked]),
                      enabled: false, disabled: true, overrides: false, missingValues: ["Authorization"]),
            McpServer(name: "db", origin: .local,
                      definition: McpServerDefinition(type: .stdio, command: "db-mcp", env: ["DB_PASSWORD": masked]),
                      enabled: true, disabled: false, overrides: false, agentsSkipping: [.opencode]),
        ])
        fake.rpcResponder = { rpc in
            rpc.method == RPCMethods.McpConfigGet.name
                ? RPCResult(id: rpc.id, RPCMethods.McpConfigGet.self, result: result) : nil
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }

        let source = EngineMCPConfigSource(projectId: Self.project, engine: { client })
        await source.load()
        let servers = try XCTUnwrap(source.state?.servers)
        let values = servers.flatMap { $0.definition.env + $0.definition.headers }.map(\.value)
        XCTAssertEqual(values, [masked, masked])
        XCTAssertFalse(servers.contains { $0.definition.summary.contains(masked) }, "a row's line shows no value")
        XCTAssertEqual(servers.first { $0.name == "stripe" }?.missingValues, ["Authorization"])
        XCTAssertEqual(servers.first { $0.name == "db" }?.agentsSkipping, [.opencode])
    }

    /// The iPad's switch is `mcp_config.set_enabled` of the project and the server, and nothing
    /// else is written; the state is read again after it.
    func testTheSwitchSendsSetEnabledAndNothingElse() async throws {
        let client = await connect()
        let source = EngineMCPConfigSource(projectId: Self.project, engine: { client })
        await source.load()
        let stripe = try XCTUnwrap(source.state?.servers.first { $0.name == "stripe" })
        try await source.setEnabled(stripe, enabled: true)
        let events = try XCTUnwrap(source.state?.servers.first { $0.name == "events" })
        try await source.setEnabled(events, enabled: false)

        let project = EngineID.wire(Self.project)
        XCTAssertEqual(sent(RPCMethods.McpConfigSetEnabled.self), [
            McpConfigSetEnabledParams(projectID: project, name: "stripe", enabled: true),
            McpConfigSetEnabledParams(projectID: project, name: "events", enabled: false),
        ])
        XCTAssertTrue(sent(RPCMethods.McpConfigSave.self).isEmpty)
        XCTAssertTrue(sent(RPCMethods.McpConfigRemove.self).isEmpty)
        XCTAssertTrue(sent(RPCMethods.McpConfigCustomize.self).isEmpty)
        XCTAssertTrue(sent(RPCMethods.McpConfigRevert.self).isEmpty)
        XCTAssertTrue(sent(RPCMethods.McpConfigSetToolDenied.self).isEmpty)
        XCTAssertEqual(sent(RPCMethods.McpConfigGet.self).count, 3, "read again after each switch")
    }

    /// The iPad's mode offers the switch and nothing else: no editor, so «Falta un valor» only says
    /// it. The Mac keeps its editor.
    func testTheIPadsModeOffersOnlyTheSwitch() async throws {
        let client = await connect()
        let source = EngineMCPConfigSource(projectId: Self.project, engine: { client })
        await source.load()
        let stripe = try XCTUnwrap(source.state?.servers.first { $0.name == "stripe" })
        XCTAssertFalse(MCPTabMode.switches.edits)
        XCTAssertFalse(MCPTabMode.switches.opensEditor(on: stripe))
        XCTAssertTrue(MCPTabMode.editor.edits)
        XCTAssertTrue(MCPTabMode.editor.opensEditor(on: stripe))
        XCTAssertEqual(MCPTabMode.platform, .editor, "the Mac edits")
    }
}
