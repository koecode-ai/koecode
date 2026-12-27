// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// Project data, the MCP editor: a project's MCP tab reads `mcp_config.get` and writes through
// the engine's `mcp_config.*` (the app writes no project's configuration itself). The temporary HOME's `~/.claude.json` starts with one user server.

@MainActor
extension EngineScenarios {
    private static let userServer = "buscador"

    private static var claudeJSONFixture: [String: Any] {
        ["mcpServers": [userServer: ["type": "stdio", "command": "buscador-mcp", "args": ["--stdio"]]],
         "projects": [String: Any]()]
    }

    // MARK: The editor of a project on the engine

    /// The editor shows `mcp_config.get` of P: the user server with its origin, on, and
    /// the session folder where it resolves differently. Then the user turns it off in the
    /// project and denies one of its tools; `mcp_config.get` has both and the editor shows them
    /// without being reloaded by hand. Turning it off is the project's own (the engine's store),
    /// so `~/.claude.json` is left as it was. The other writes the tab offers (customize, save,
    /// revert, remove) go to the engine too; the first that changes `~/.claude.json` leaves its
    /// copy, as it was, in the engine's `mcpconfig/backups`, not in the app's `MCPBackups`.
    func testMcpConfigTheEditorOfAnEngineProjectUsesTheEngine() async throws {
        let rig = try await projectDataRig(claudeJSON: Self.claudeJSONFixture)
        let p = try await rig.engineProject(named: "P")
        let appBackups = rig.appDir.appendingPathComponent("MCPBackups", isDirectory: true)

        // A Claude Code session of P in a folder of its own, where the user server is covered
        // by a local one changed outside KoeCode.
        let root = rig.harness.root.appendingPathComponent("projects/P", isDirectory: true)
        let sub = root.appendingPathComponent("web", isDirectory: true)
        try FileManager.default.createDirectory(at: sub, withIntermediateDirectories: true)
        _ = try await rig.client.call(RPCMethods.SessionCreate.self,
                                      .init(projectID: EngineID.wire(p.id), name: "web", cwd: sub.path),
                                      timeout: .seconds(10))
        try patchClaudeJSON(in: rig) { config in
            var projects = config["projects"] as? [String: Any] ?? [:]
            projects[resolvedPath(sub)] = ["mcpServers": [
                Self.userServer: ["type": "stdio", "command": "buscador-mcp", "args": ["--otro"]],
            ]]
            config["projects"] = projects
        }

        let source = rig.projectData.mcpConfig(for: p.id)
        XCTAssertTrue(source.state == nil, "nothing before the first mcp_config.get")
        await source.load()
        XCTAssertEqual(source.status, .ready)

        // What the editor shows.
        let loaded = try await rig.mcpConfig(of: p.id)
        XCTAssertEqual(source.servers, loaded.servers)
        let state = try XCTUnwrap(source.state)
        XCTAssertEqual(state.folders.map { resolvedPath($0.folder) },
                       loaded.folders.map { resolvedPath(URL(fileURLWithPath: $0)) })
        XCTAssertEqual(state.folders.count, 2, "the root and the session's folder: \(loaded.folders)")
        let shown = try XCTUnwrap(state.servers.first { $0.name == Self.userServer })
        XCTAssertEqual(shown.scope, .user)
        XCTAssertTrue(shown.isEnabled)
        XCTAssertFalse(shown.isOverride)
        XCTAssertEqual(shown.definition.command, "buscador-mcp")
        XCTAssertEqual(shown.definition.args, ["--stdio"])
        XCTAssertEqual(state.differingFolders[Self.userServer], ["web"])
        XCTAssertEqual(loaded.servers.first { $0.name == Self.userServer }?.differingFolders?.count, 1)

        // Off in the project, one tool denied; each write reads the state again.
        let claudeJSON = rig.harness.home.appendingPathComponent(".claude.json")
        let claudeJSONBefore = try Data(contentsOf: claudeJSON)
        var methodsBefore = rig.rpcs.methods(about: p.id, prefix: "mcp_config.").count
        try await source.setEnabled(shown, enabled: false)
        XCTAssertEqual(Array(rig.rpcs.methods(about: p.id, prefix: "mcp_config.").dropFirst(methodsBefore)),
                       ["mcp_config.set_enabled", "mcp_config.get"])
        let afterOff = try await rig.mcpConfig(of: p.id).servers.first { $0.name == Self.userServer }
        XCTAssertEqual(afterOff?.disabled, true)
        XCTAssertEqual(afterOff?.enabled, false)
        let off = try XCTUnwrap(source.state?.servers.first { $0.name == Self.userServer })
        XCTAssertTrue(off.isDisabled)
        XCTAssertFalse(off.isEnabled, "the editor shows it off")

        methodsBefore = rig.rpcs.methods(about: p.id, prefix: "mcp_config.").count
        try await source.setTool("buscar", of: off, denied: true)
        XCTAssertEqual(Array(rig.rpcs.methods(about: p.id, prefix: "mcp_config.").dropFirst(methodsBefore)),
                       ["mcp_config.set_tool_denied", "mcp_config.get"])
        let afterDeny = try await rig.mcpConfig(of: p.id).servers.first { $0.name == Self.userServer }
        XCTAssertEqual(afterDeny?.deniedTools, ["buscar"])
        XCTAssertTrue(try XCTUnwrap(source.state).root.isDenied(MCPPermissionRule.tool("buscar", of: Self.userServer)),
                      "the editor shows the tool denied")
        let afterWrites = try await rig.mcpConfig(of: p.id)
        XCTAssertEqual(source.servers, afterWrites.servers)

        XCTAssertEqual(try Data(contentsOf: claudeJSON), claudeJSONBefore,
                       "a server off in the project is the project's own: ~/.claude.json is not written")
        let engineBackups = rig.harness.dataDir.appendingPathComponent("mcpconfig/backups", isDirectory: true)
        func claudeJSONCopies() -> [String] {
            let names = (try? FileManager.default.contentsOfDirectory(atPath: engineBackups.path)) ?? []
            return names.filter { $0.hasPrefix("claude.json.") }
        }
        XCTAssertEqual(claudeJSONCopies(), [], "no copy of a ~/.claude.json nothing wrote")
        XCTAssertFalse(FileManager.default.fileExists(atPath: appBackups.path), "the app's MCPConfigStore wrote nothing")

        // The rest of the tab's writes: a local copy, changed, back to the user server; a new
        // local server, removed.
        try await source.setEnabled(off, enabled: true)
        XCTAssertEqual(try Data(contentsOf: claudeJSON), claudeJSONBefore, "on again, also the project's own")
        let user = try XCTUnwrap(source.state?.servers.first { $0.name == Self.userServer })
        try await source.customize(user)
        let copies = claudeJSONCopies()
        XCTAssertEqual(copies.count, 1, "the engine backed up ~/.claude.json in \(engineBackups.path) before changing it")
        if let first = copies.first {
            XCTAssertEqual(try Data(contentsOf: engineBackups.appendingPathComponent(first)), claudeJSONBefore,
                           "the copy is ~/.claude.json as it was before the engine's first write")
        }
        XCTAssertNotEqual(try Data(contentsOf: claudeJSON), claudeJSONBefore, "the local copy is in ~/.claude.json")
        XCTAssertFalse(FileManager.default.fileExists(atPath: appBackups.path), "the app's MCPConfigStore wrote nothing")
        let copy = try XCTUnwrap(source.state?.servers.first { $0.name == Self.userServer })
        XCTAssertEqual(copy.scope, .local)
        XCTAssertTrue(copy.isOverride, "a customization, which «revert» removes")

        var changed = copy.definition
        changed.args = ["--stdio", "--rapido"]
        try await source.save(scope: .local, name: Self.userServer, definition: changed, original: Self.userServer)
        XCTAssertEqual(source.state?.servers.first { $0.name == Self.userServer }?.definition.args, ["--stdio", "--rapido"])
        let saved = try await rig.mcpConfig(of: p.id)
        XCTAssertEqual(saved.servers.first { $0.name == Self.userServer }?.definition.args, ["--stdio", "--rapido"])

        let customized = try XCTUnwrap(source.state?.servers.first { $0.name == Self.userServer })
        try await source.remove(customized)
        let reverted = try XCTUnwrap(source.state?.servers.first { $0.name == Self.userServer })
        XCTAssertEqual(reverted.scope, .user, "back to the user server")
        XCTAssertEqual(reverted.definition.args, ["--stdio"])

        let extra = MCPServerDefinition(transport: .http, url: "http://127.0.0.1:9/mcp",
                                        headers: [MCPKeyValue(key: "X-Token", value: "${TOKEN}")])
        try await source.save(scope: .local, name: "docs", definition: extra, original: nil)
        let docs = try XCTUnwrap(source.state?.servers.first { $0.name == "docs" })
        XCTAssertEqual(docs.scope, .local)
        XCTAssertEqual(docs.definition.transport, .http)
        XCTAssertEqual(docs.definition.url, "http://127.0.0.1:9/mcp")
        XCTAssertEqual(docs.definition.headers, [MCPKeyValue(key: "X-Token", value: "${TOKEN}")])
        let saves = rig.rpcs.count(of: "mcp_config.save")
        do {
            try await source.save(scope: .local, name: "docs", definition: extra, original: nil)
            XCTFail("a new server with a name the scope has")
        } catch MCPConfigError.nameTaken(let name) {
            XCTAssertEqual(name, "docs", "the editor's error of today")
        }
        XCTAssertEqual(rig.rpcs.count(of: "mcp_config.save"), saves, "refused before the engine overwrites it")
        try await source.remove(docs)
        XCTAssertNil(source.state?.servers.first { $0.name == "docs" })
        let removed = try await rig.mcpConfig(of: p.id)
        XCTAssertNil(removed.servers.first { $0.name == "docs" })

        XCTAssertFalse(FileManager.default.fileExists(atPath: appBackups.path))
    }

    private func patchClaudeJSON(in rig: ProjectDataRig, _ change: (inout [String: Any]) -> Void) throws {
        let url = rig.harness.home.appendingPathComponent(".claude.json")
        var config = try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any] ?? [:]
        change(&config)
        try JSONSerialization.data(withJSONObject: config, options: [.prettyPrinted, .sortedKeys]).write(to: url)
    }
}

/// A folder with its symlinks resolved: the key Claude Code files it under in `~/.claude.json`
/// when it is not in a git repository, as the harness's folders are not.
private func resolvedPath(_ folder: URL) -> String {
    let path = folder.standardizedFileURL.path
    guard let resolved = realpath(path, nil) else { return path }
    defer { free(resolved) }
    return String(cString: resolved)
}

extension ProjectDataRig {
    /// `mcp_config.get` of a project, through a fresh rpc.
    func mcpConfig(of projectId: UUID) async throws -> McpConfigGetResult {
        try await client.call(RPCMethods.McpConfigGet.self, .init(projectID: EngineID.wire(projectId)),
                              timeout: .seconds(5))
    }
}
