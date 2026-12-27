// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The screens opened from the project's side bar: the Sesiones tab is parked on every
// session, local or remote; each screen's «?» names a guide page that exists in both
// languages; and the MCP tab groups a project's servers by scope.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

@MainActor
final class ProjectScreensTests: XCTestCase {
    // MARK: - The parked Sesiones tab

    func testTheSessionsTabIsHiddenOnALocalProjectSession() throws {
        try TestHostIsolation.require()
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("screens-\(UUID().uuidString)")
        let project = ProjectSummary(id: UUID(), name: "Alfa", color: "blue", icon: "folder.fill",
                                     rootDirectory: root.path)
        let config = SessionSnapshot(name: "Alfa", workingDirectory: root, type: .agent, projectId: project.id)
        let client = EngineClient(configuration: FakeEngine().configuration())
        let session = MacPanelResources(info: config, agent: MacTerminal(
            client: client, engineSessionId: config.id.uuidString, slot: .agent))

        let hidden = SessionTabBarContainer.hiddenTabs(for: session, project: project, hasWebPage: true)
        XCTAssertTrue(hidden.contains(.sessions))
        // The other project screens stay.
        for tab in [SessionTab.plan, .context, .mcp] {
            XCTAssertFalse(hidden.contains(tab), "\(tab) should be shown")
        }
    }

    func testTheSessionsTabIsHiddenOnARemoteProjectSession() {
        XCTAssertTrue(SessionTabRules(hasProject: true, isKoe: false, hasGitRepository: true, hasWebPage: false,
                                      unavailable: ProjectPathActions.remoteUnavailableTabs).hidden.contains(.sessions))
    }

    /// A remote session's page (its agent's, or a link of its engine's computer) has its Web tab,
    /// as a local session's: only the Sesiones tab and the tab of this Mac stay parked.
    func testARemoteProjectSessionWithAPageShowsItsWebTab() {
        let hidden = SessionTabRules(hasProject: true, isKoe: false, hasGitRepository: true, hasWebPage: true,
                                     unavailable: ProjectPathActions.remoteUnavailableTabs).hidden
        XCTAssertFalse(hidden.contains(.web))
        XCTAssertTrue(hidden.isSuperset(of: [.sessions, .mcp]))
    }

    // MARK: - Help links

    func testEveryProjectScreenOpensAGuidePageWrittenInBothLanguages() throws {
        let pages: [SessionTab: GuidePage] = [.plan: .plans, .context: .knowledge, .knowledge: .knowledge, .mcp: .mcp]
        let guide = try XCTUnwrap(Bundle.main.resourceURL).appendingPathComponent(GuideIndex.folder)
        for (tab, page) in pages {
            XCTAssertEqual(tab.guidePage, page, "\(tab)")
            XCTAssertTrue(page.exists, "\(page.rawValue) is not in the guide's index")
            for language in BundledMarkdown.languages {
                let file = guide.appendingPathComponent("guide-\(page.rawValue).\(language).md")
                XCTAssertTrue(FileManager.default.fileExists(atPath: file.path), "\(file.lastPathComponent) is not in the app")
            }
        }
        XCTAssertEqual(GuidePage(guideURL: try XCTUnwrap(URL(string: "koe-guide:mcp"))), .mcp)
    }

    // MARK: - MCP groups

    private func server(_ name: String, _ scope: MCPScope, covers: MCPScope? = nil,
                        definition: MCPServerDefinition = MCPServerDefinition(),
                        missing: [String] = []) -> MCPEffectiveServer {
        MCPEffectiveServer(
            name: name, scope: scope, definition: definition, isDisabled: false,
            approval: scope == .project ? .approved : nil,
            userDefinition: scope == .user || covers == .user ? definition : nil,
            projectDefinition: scope == .project || covers == .project ? definition : nil,
            projectFile: nil, missingValues: missing)
    }

    func testTheMCPTabGroupsServersByScope() {
        let groups = MCPServerGroups([
            server("github", .user),
            server("sentry", .local, covers: .user),
            server("db", .project),
            server("figma", .local, covers: .project),
            server("notes", .local),
            server("koecode", .builtIn),
        ])
        XCTAssertEqual(groups.own.map(\.name), ["sentry", "figma", "notes"])
        XCTAssertEqual(groups.project.map(\.name), ["db"])
        XCTAssertEqual(groups.user.map(\.name), ["github"])
        // What a local copy replaces stays in its own group, dimmed.
        XCTAssertEqual(groups.customizedUser, ["sentry"])
        XCTAssertEqual(groups.customizedProject, ["figma"])
    }

    func testAProjectWithoutServersHasEmptyGroups() {
        let groups = MCPServerGroups([])
        XCTAssertTrue(groups.own.isEmpty && groups.project.isEmpty && groups.user.isEmpty)
        XCTAssertTrue(groups.customizedUser.isEmpty && groups.customizedProject.isEmpty)
    }

    /// With the project's store the first group is «De este proyecto»: its own servers first, then
    /// Claude Code's local ones left in the folders, which still mark what they replace.
    func testTheProjectsOwnServersLeadTheFirstGroupBeforeTheLocalOnes() {
        let groups = MCPServerGroups([
            server("aws", .local),
            server("github", .user),
            server("sentry", .engine),
            server("stripe", .local, covers: .user),
            server("db", .engine),
        ])
        XCTAssertEqual(groups.own.map(\.name), ["sentry", "db", "aws", "stripe"])
        XCTAssertEqual(groups.own.map(\.scope), [.engine, .engine, .local, .local])
        XCTAssertEqual(groups.user.map(\.name), ["github"])
        XCTAssertEqual(groups.customizedUser, ["stripe"])
        XCTAssertTrue(groups.own[0].isEnabled, "the project's own is on unless turned off")
    }

    /// «Falta un valor» opens the editor of the server, in its own scope, on the missing value; a
    /// global server is edited in Settings and the built-in one nowhere.
    func testAMissingValueOpensTheEditorOnIt() throws {
        let definition = MCPServerDefinition(transport: .http, url: "https://mcp.stripe.com",
                                             headers: [MCPKeyValue(key: "Authorization", value: "")])
        let request = try XCTUnwrap(MCPEditorRequest.editing(
            server("stripe", .engine, definition: definition, missing: ["Authorization"])))
        XCTAssertEqual(request.destination, .engine)
        XCTAssertEqual(request.name, "stripe")
        XCTAssertEqual(request.original, "stripe")
        XCTAssertEqual(request.focusKey, "Authorization")
        XCTAssertEqual(request.definition, definition)
        XCTAssertEqual(MCPEditorRequest.editing(server("aws", .local))?.destination, .local)
        XCTAssertNil(MCPEditorRequest.editing(server("aws", .local))?.focusKey)
        XCTAssertEqual(MCPEditorRequest.editing(server("db", .project))?.destination, .project)
        XCTAssertNil(MCPEditorRequest.editing(server("github", .user, missing: ["TOKEN"])))
        XCTAssertNil(MCPEditorRequest.editing(server("koecode", .builtIn)))
    }

    /// The line of a server some agents skip: the agents by name, and why when it is SSE.
    func testTheLineOfTheAgentsThatSkipAServer() {
        XCTAssertEqual(L10n.mcpAgentName(.codex), "Codex")
        XCTAssertEqual(L10n.mcpAgentName(.claudeCode), "Claude Code")
        XCTAssertEqual(L10n.mcpAgentName(.acp), L10n.mcpAgentAcp)
        let sse = L10n.mcpAgentsSkipping([.codex], transport: .sse)
        XCTAssertEqual(sse, L10n.mcpAgentsSkippingSse(agents: "Codex"))
        let both = L10n.mcpAgentsSkipping([.codex, .acp], transport: .http)
        XCTAssertTrue(both.contains("Codex") && both.contains(L10n.mcpAgentAcp), both)
        XCTAssertEqual(both, L10n.mcpAgentsSkipping(agents: ListFormatter.localizedString(byJoining: ["Codex", L10n.mcpAgentAcp])))
    }
}
