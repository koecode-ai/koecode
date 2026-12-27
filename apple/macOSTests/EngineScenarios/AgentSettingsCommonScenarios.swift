// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// Settings › Agents, the common settings, on a real engine: the default agent of sessions and of
// plans, co-authorship and the user's MCP servers. Each change sends its own methods and the
// engine keeps it; the app runs no `claude mcp` and its MCP files layer writes nothing. The
// temporary HOME's `~/.claude.json` starts with one user server.

@MainActor
extension EngineScenarios {
    private static let commonUserServer = "buscador"

    /// The methods each common setting sends, in order, and what the engine keeps after each.
    func testAgentSettingsEachCommonSettingGoesToTheEngine() async throws {
        let rig = try await projectDataRig(claudeJSON: [
            "mcpServers": [Self.commonUserServer: ["type": "stdio", "command": "buscador-mcp", "args": ["--stdio"]]],
            "projects": [String: Any](),
        ])
        let appBackups = rig.appDir.appendingPathComponent("MCPBackups", isDirectory: true)

        let settings = EngineAgentSettings()
        let client = rig.client
        settings.start(engine: { client })
        addTeardownBlock { @MainActor in settings.stop() }
        try await projectDataWaitUntil(5, "the first agents.settings") { settings.settings != nil }
        let initial = try XCTUnwrap(settings.settings)

        /// The methods of the settings and MCP areas sent since `count`.
        func sent(since count: Int) -> [String] {
            rig.rpcs.all.dropFirst(count).map(\.method)
                .filter { $0.hasPrefix("agents.") || $0.hasPrefix("mcp_config.") }
        }
        func read() async throws -> AgentSettings {
            try await rig.client.call(RPCMethods.AgentsSettings.self, .init(), timeout: .seconds(5)).settings
        }

        // Co-authorship off: one agents.update_settings with only co_authorship.
        var before = rig.rpcs.all.count
        await settings.update(.coAuthorship(!initial.coAuthorship))?.value
        XCTAssertEqual(sent(since: before), ["agents.update_settings"])
        let coAuthorship = rig.rpcs.all.last { $0.method == "agents.update_settings" }?.params
        XCTAssertEqual(coAuthorship.map { Set($0.keys) }, ["co_authorship"], "only the changed field")
        XCTAssertNil(settings.lastWriteError)
        var kept = try await read()
        XCTAssertEqual(kept.coAuthorship, !initial.coAuthorship)
        XCTAssertEqual(kept.coAuthorshipSaved, true)

        // The default agent of sessions and of plans: another agent when the engine has one the
        // field accepts, else the same agent saved (which the engine keeps as chosen).
        let sessionAgent = initial.agents.first { $0.id != initial.sessionAgent && $0.newSession }?.id
            ?? initial.sessionAgent
        before = rig.rpcs.all.count
        await settings.update(.sessionAgent(sessionAgent))?.value
        if sessionAgent != initial.sessionAgent || initial.sessionAgentSaved != true {
            XCTAssertEqual(sent(since: before), ["agents.update_settings"])
            XCTAssertNil(settings.lastWriteError, "\(settings.lastWriteError ?? "")")
            kept = try await read()
            XCTAssertEqual(kept.sessionAgent, sessionAgent)
        }

        let planAgent = initial.agents.first { $0.id != initial.planAgent && $0.plans }?.id ?? initial.planAgent
        before = rig.rpcs.all.count
        await settings.update(.planAgent(planAgent))?.value
        if planAgent != initial.planAgent || initial.planAgentSaved != true {
            XCTAssertEqual(sent(since: before), ["agents.update_settings"])
            XCTAssertNil(settings.lastWriteError, "\(settings.lastWriteError ?? "")")
            kept = try await read()
            XCTAssertEqual(kept.planAgent, planAgent)
        }

        // The user's MCP servers: read, added, changed and removed through mcp_config.* with
        // scope user, each write followed by a fresh read.
        let servers = rig.projectData.userMCPServers()
        before = rig.rpcs.all.count
        try await servers.load()
        XCTAssertEqual(sent(since: before), ["mcp_config.user_servers"])
        XCTAssertEqual(servers.servers[Self.commonUserServer]?.command, "buscador-mcp")

        before = rig.rpcs.all.count
        let docs = MCPServerDefinition(transport: .http, url: "http://127.0.0.1:9/mcp")
        try await servers.save(name: "docs", definition: docs, original: nil)
        XCTAssertEqual(sent(since: before), ["mcp_config.save", "mcp_config.user_servers"])
        let save = rig.rpcs.all.last { $0.method == "mcp_config.save" }?.params
        XCTAssertEqual(save?["scope"], .string("user"))
        XCTAssertNil(save?["project_id"], "the user scope has no project")
        XCTAssertEqual(servers.servers["docs"]?.url, "http://127.0.0.1:9/mcp")

        var changed = try XCTUnwrap(servers.servers[Self.commonUserServer])
        changed.args = ["--stdio", "--rapido"]
        try await servers.save(name: Self.commonUserServer, definition: changed, original: Self.commonUserServer)
        XCTAssertEqual(servers.servers[Self.commonUserServer]?.args, ["--stdio", "--rapido"])

        before = rig.rpcs.all.count
        try await servers.remove("docs")
        XCTAssertEqual(sent(since: before), ["mcp_config.remove", "mcp_config.user_servers"])
        XCTAssertNil(servers.servers["docs"])

        // What the engine has now, through a fresh read.
        let onEngine = try await rig.client.call(RPCMethods.McpConfigUserServers.self, .init(), timeout: .seconds(5))
        XCTAssertEqual(Set(onEngine.servers.map(\.name)), [Self.commonUserServer])
        XCTAssertEqual(onEngine.servers.first?.definition.args, ["--stdio", "--rapido"])

        // The app's own MCP files layer was not used.
        XCTAssertFalse(FileManager.default.fileExists(atPath: appBackups.path), "the app's MCPConfigStore wrote nothing")
    }
}
