// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The line of the project's MCP tab that says where its servers apply: the whole project, by the
// root folder's name and its subfolders, and by name only the session folders outside the root.

import Foundation
import KoeWire
import Testing
@testable import KoeCode

@Suite("Where the project's MCP servers apply")
struct MCPProjectScopeTests {
    @Test("Folders inside the root are its subfolders: only the root is named")
    func inside() {
        let scope = MCPProjectScope(folders: ["/srv/sample-app", "/srv/sample-app/App",
                                              "/srv/sample-app/daemon/"])
        #expect(scope == MCPProjectScope(rootName: "sample-app", outside: []))
    }

    @Test("A session folder outside the root is named, by its name")
    func outside() {
        let scope = MCPProjectScope(folders: ["/srv/sample-app", "/srv/sample-app/App",
                                              "/opt/infra/windows-vm", "/srv/sample-application"])
        #expect(scope.rootName == "sample-app")
        // A sibling whose name starts like the root's is not inside it.
        #expect(scope.outside == ["windows-vm", "sample-application"])
    }

    @Test("An engine on Windows sends its paths with backslashes")
    func windowsPaths() {
        let scope = MCPProjectScope(folders: [#"C:\Proyectos\web"#, #"C:\Proyectos\web\api"#, #"D:\infra"#])
        #expect(scope == MCPProjectScope(rootName: "web", outside: ["infra"]))
    }

    @Test("The tab's state takes it from the engine's folders, and the line names the root and the outside ones")
    func fromEngine() {
        let state = EngineMCPConfigWire.state(McpConfigGetResult(
            folders: ["/srv/web", "/srv/web/api", "/opt/tools"], servers: []))
        #expect(state.scope == MCPProjectScope(rootName: "web", outside: ["tools"]))
        let line = L10n.mcpProjectScope(state.scope)
        #expect(line.contains("web") && line.contains("tools"))
        #expect(!line.contains("/srv"))
        #expect(!L10n.mcpProjectScope(MCPProjectScope(folders: ["/srv/web", "/srv/web/api"])).contains("/"))
    }
}

private extension MCPProjectScope {
    init(rootName: String, outside: [String]) {
        self.init(folders: ["/" + rootName] + outside.map { "/elsewhere/" + $0 })
    }
}
