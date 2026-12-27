// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
import Testing
import Foundation
@testable import KoeCode

@Suite("MCPServerDefinition")
struct MCPServerDefinitionTests {

    @Test("Literal env values are flagged, ${VAR} ones are not")
    func literalSecrets() {
        let definition = MCPServerDefinition(command: "node", env: [
            MCPKeyValue(key: "API_KEY", value: "sk-123"),
            MCPKeyValue(key: "PROFILE", value: "${PROFILE:-default}"),
        ])
        #expect(definition.literalSecretKeys == ["API_KEY"])
    }

    @Test("Permission rules use Claude Code's normalized names")
    func permissionRules() {
        #expect(MCPPermissionRule.tool("run_script", of: "aws-mcp") == "mcp__aws-mcp__run_script")
        #expect(MCPPermissionRule.tool("a.b", of: "claude.ai Docs") == "mcp__claude_ai_Docs__a_b")
        #expect(MCPPermissionRule.server("weather") == "mcp__weather")
    }

    @Test("A folder holds only where it is and its deny rules: the servers it gets are the engine's")
    func folderHoldsNoResolution() {
        var root = MCPFolderConfig(folder: URL(fileURLWithPath: "/p"), configKey: "/p")
        root.localDenyRules = ["mcp__weather__write"]
        root.otherDenyRules = ["mcp__stripe__refund"]
        #expect(root.isDenied("mcp__weather__write"))
        #expect(root.isDenied("mcp__stripe__refund"))
        #expect(!root.isDenied("mcp__weather__read"))
        // A second resolution of the scopes here would contradict the engine's (mcp_config.get).
        #expect(Mirror(reflecting: root).children.compactMap(\.label) ==
                ["folder", "configKey", "localDenyRules", "otherDenyRules"])
    }
}
