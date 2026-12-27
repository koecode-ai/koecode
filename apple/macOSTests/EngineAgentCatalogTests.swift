// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import AppKit
import XCTest
@testable import KoeCode

/// The agent catalogue and the picker's rules, without a real engine: what the choices say for
/// each state the catalogue gives, and the catalogue followed over the in-memory engine of the client core's tests.
@MainActor
final class EngineAgentCatalogTests: XCTestCase {
    static func agent(_ id: String, _ name: String, provider: AgentProvider, installed: Bool = true,
                      login: AgentLogin = .ok, unavailable: TextType? = nil) -> CatalogAgent {
        CatalogAgent(id: id, name: name, provider: provider, origin: id.hasPrefix("user-") ? .user : .included,
                     installed: installed, login: login, unavailable: unavailable)
    }

    /// Four agents: the three native ones and an ACP agent this app has never heard of.
    static let catalogue: [CatalogAgent] = [
        agent("claude_code", "Claude Code", provider: .claudeCode),
        agent("codex", "Codex", provider: .codex),
        agent("opencode", "OpenCode", provider: .opencode, login: .unchecked),
        agent("fake-acp", "Fake ACP", provider: .acp),
    ]

    // MARK: Choices

    func testTheChoicesAreTheCataloguesInItsOrderWithItsNames() {
        let choices = EngineAgentCatalogList(agents: Self.catalogue).choices
        XCTAssertEqual(choices.map(\.id), ["claude_code", "codex", "opencode", "fake-acp"])
        XCTAssertEqual(choices.map(\.name), ["Claude Code", "Codex", "OpenCode", "Fake ACP"])
        XCTAssertTrue(choices.allSatisfy(\.isSelectable), "an unchecked sign-in may be chosen")
        XCTAssertEqual(choices.map(\.icon.id), ["claude_code", "codex", "opencode", "fake-acp"],
                       "each choice's icon is its catalogue id's")
    }

    func testAnAgentTheAppDoesNotKnowGetsTheGenericIcon() {
        let unknown = Self.agent("user-grok", "Grok", provider: AgentProvider(rawValue: "future_kind"))
        let choice = AgentChoice(catalog: unknown)
        XCTAssertEqual(choice.icon.assetName, AgentIcon.generic.assetName)
        XCTAssertEqual(choice.name, "Grok")
        XCTAssertTrue(choice.isSelectable)
    }

    func testAnAgentNotInstalledIsShownButCannotBeChosen() {
        let choice = AgentChoice(catalog: Self.agent("gemini", "Gemini CLI", provider: .acp, installed: false,
                                                     login: .unchecked))
        XCTAssertEqual(choice.state, .notInstalled)
        XCTAssertFalse(choice.isSelectable)
        XCTAssertEqual(choice.stateLabel, L10n.agentStateNotInstalled)
        XCTAssertEqual(choice.blockReason, L10n.agentNotInstalledHint(agent: "Gemini CLI"))
        XCTAssertEqual(choice.accessibilityLabel, "Gemini CLI, \(L10n.agentStateNotInstalled)")
    }

    func testTheEnginesReasonIsShownWhenItGivesOne() {
        let reason = TextType(code: "agent_unknown_code_for_this_app", text: "Gemini CLI 0.1 is too old")
        let choice = AgentChoice(catalog: Self.agent("gemini", "Gemini CLI", provider: .acp, unavailable: reason))
        XCTAssertEqual(choice.state, .unavailable)
        XCTAssertFalse(choice.isSelectable)
        XCTAssertEqual(choice.blockReason, "Gemini CLI 0.1 is too old")
    }

    func testAnAgentThatAskedToSignInCannotBeChosenAndSaysWhatToDo() {
        let choice = AgentChoice(catalog: Self.agent("gemini", "Gemini CLI", provider: .acp, login: .required))
        XCTAssertEqual(choice.state, .signedOut)
        XCTAssertFalse(choice.isSelectable)
        XCTAssertEqual(choice.stateLabel, L10n.agentStateSignedOut)
        XCTAssertEqual(choice.blockReason, L10n.agentSignInHint(agent: "Gemini CLI"))
    }

    func testBeforeTheFirstListThereIsNothingToChoose() {
        XCTAssertTrue(EngineAgentCatalogList().choices.isEmpty)
    }

    // MARK: Picker rules

    // MARK: Names of sessions' agents

    func testASessionsAgentIsNamedByTheCatalogueElseByItsId() {
        let list = EngineAgentCatalogList(agents: Self.catalogue)
        XCTAssertEqual(list.displayName(provider: .acp, agent: "fake-acp"), "Fake ACP")
        XCTAssertEqual(list.displayName(provider: .codex, agent: nil), "Codex")
        XCTAssertEqual(list.displayName(provider: .acp, agent: "user-gone"), "user-gone")
        XCTAssertEqual(EngineAgentCatalogList().displayName(provider: .opencode, agent: nil), "OpenCode")
        XCTAssertEqual(EngineAgentCatalogList().displayName(provider: AgentProvider(rawValue: "future_kind"),
                                                            agent: nil), "future_kind",
                       "never taken for Claude Code")
    }

    // MARK: Following the engine

    func testAChoiceThatCannotRunSaysItsStateInItsLine() {
        let missing = AgentChoice(catalog: Self.agent("gemini", "Gemini CLI", provider: .acp, installed: false))
        XCTAssertEqual(missing.title, L10n.agentChoiceWithState(agent: "Gemini CLI", state: L10n.agentStateNotInstalled))
        XCTAssertEqual(AgentChoice(catalog: Self.catalogue[0]).title, "Claude Code")
    }

    // MARK: Icons

    /// The ids of the common source of the agents' icons (`../assets/agents/icons`), the one
    /// the asset catalogue is generated from.
    static func iconSourceIDs() throws -> [String] {
        let icons = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("assets/agents/icons")
        let ids = try FileManager.default.contentsOfDirectory(atPath: icons.path)
            .filter { $0.hasSuffix(".svg") }
            .map { String($0.dropLast(".svg".count)) }
            .sorted()
        XCTAssertTrue(ids.contains(AgentIcon.genericID), "the source has no generic icon")
        return ids
    }

    func testEveryIconOfTheSourceIsDrawnFromItsOwnAsset() throws {
        for id in try Self.iconSourceIDs() {
            let icon = AgentIcon(catalogID: id)
            XCTAssertEqual(icon.assetName, "AgentIcons/\(id)", "\(id) is not in the app's asset catalogue")
            XCTAssertNotNil(NSImage(named: icon.assetName), id)
        }
    }

    func testAnAgentWithoutAnIconOfItsOwnIsDrawnGeneric() throws {
        XCTAssertNotNil(NSImage(named: "AgentIcons/generic"))
        for id in ["user-x", "unknown-agent"] {
            XCTAssertEqual(AgentIcon(catalogID: id).id, id, "the icon keeps the catalogue id")
            XCTAssertEqual(AgentIcon(catalogID: id).assetName, "AgentIcons/generic", id)
        }
        XCTAssertEqual(AgentIcon(catalogID: nil).assetName, "AgentIcons/generic")
    }

    func testAnACPAgentIsDrawnByItsCatalogueIDNotByItsProvider() throws {
        let sources = try Self.iconSourceIDs()
        let copilot = SessionAgent(provider: .acp, catalogId: "copilot").icon
        XCTAssertEqual(copilot, AgentIcon(catalogID: "copilot"))
        XCTAssertEqual(copilot.assetName, sources.contains("copilot") ? "AgentIcons/copilot" : "AgentIcons/generic")
        let choice = AgentChoice(catalog: Self.agent("grok", "Grok Build", provider: .acp))
        XCTAssertEqual(choice.icon, AgentIcon(catalogID: "grok"))
        XCTAssertEqual(choice.icon.assetName, sources.contains("grok") ? "AgentIcons/grok" : "AgentIcons/generic")
        XCTAssertEqual(SessionAgent(provider: .opencode).icon, AgentIcon(catalogID: "opencode"),
                       "a native agent's id is its provider's value")
    }

    func testTheMenusDrawTheSameAssetAsTheViews() {
        for id in ["opencode", "user-x"] {
            let icon = AgentIcon(catalogID: id)
            XCTAssertEqual(NSImage(named: icon.assetName)?.isValid, true, id)
            _ = icon.menuImage(size: 16)
        }
    }

    func testASessionIsAskedForTheChosenAgentAndAModelGoesWithIt() {
        for choice in Self.catalogue.map(AgentChoice.init(catalog:)) {
            let request = EngineSessionCreate(kind: .agent, agent: choice, model: "opus")
            XCTAssertEqual(request.agent, choice.id)
            XCTAssertEqual(request.provider, choice.provider)
            XCTAssertEqual(request.model, "opus")
        }
        XCTAssertNil(EngineSessionCreate(kind: .agent, agent: nil, model: "opus").model, "a model goes with its agent")
    }

    /// The session «New session» sends in `project.create` for a project it makes: the agent
    /// `session.create` would get, the typed name trimmed or none (the project's), a folder
    /// only when it is not the root, and started.
    func testTheMainSessionOfANewProjectIsTheFormsSession() {
        let codex = AgentChoice(catalog: Self.catalogue[1])
        let draft = ProjectDraft(name: "Nuevo", rootDirectory: "/tmp/nuevo")
        let atRoot = EngineSessionCreate(kind: .agent, agent: codex)
            .mainSession(name: "  primera ", cwd: draft.mainSessionCwd(URL(fileURLWithPath: "/tmp/nuevo/", isDirectory: true)))
        XCTAssertEqual(atRoot, ProjectMainSession(name: "primera", provider: .codex, agent: "codex", cwd: nil, start: true))

        let inside = EngineSessionCreate(kind: .agent, agent: nil)
            .mainSession(name: " ", cwd: draft.mainSessionCwd(URL(fileURLWithPath: "/tmp/nuevo/web", isDirectory: true)))
        XCTAssertEqual(inside, ProjectMainSession(name: nil, provider: nil, agent: nil, cwd: "/tmp/nuevo/web", start: true))
        XCTAssertNil(draft.mainSessionCwd(nil))
    }

    func testAgentsChangedReplacesTheWholeList() {
        var list = EngineAgentCatalogList(agents: Self.catalogue)
        let fresh = Self.catalogue + [Self.agent("gemini", "Gemini CLI", provider: .acp)]
        XCTAssertEqual(list.apply(EngineEvent(seq: 1, message: AgentsChanged(agents: fresh).asMessage)), .changed)
        XCTAssertEqual(list.agents, fresh)
        XCTAssertEqual(list.apply(EngineEvent(seq: 2, message: AgentsChanged(agents: fresh).asMessage)), .unchanged)

        var unread = EngineAgentCatalogList()
        XCTAssertEqual(unread.apply(EngineEvent(seq: 3, message: AgentsChanged(agents: fresh).asMessage)), .unchanged,
                       "before the first list an event changes nothing")
    }

    func testTheCatalogueFollowsTheEngine() async throws {
        let fake = FakeEngine()
        let agents = LockedAgents(Self.catalogue)
        fake.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.AgentsList.name else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.AgentsList.self, result: AgentsListResult(agents: agents.value))
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }

        let catalog = EngineAgentCatalog()
        catalog.start(engine: { client })
        defer { catalog.stop() }
        try await waitUntil(2, "the first list") { catalog.status == .ready }
        XCTAssertEqual(catalog.choices.map(\.name), ["Claude Code", "Codex", "OpenCode", "Fake ACP"])

        let installed = Self.catalogue + [Self.agent("gemini", "Gemini CLI", provider: .acp)]
        agents.value = installed
        fake.current?.deliver(Frame(AgentsChanged(agents: installed).asMessage, seq: 1))
        try await waitUntil(2, "the new agent") { catalog.choices.last?.name == "Gemini CLI" }
    }
}

private final class LockedAgents: @unchecked Sendable {
    private let lock = NSLock()
    private var agents: [CatalogAgent]

    init(_ agents: [CatalogAgent]) { self.agents = agents }

    var value: [CatalogAgent] {
        get { lock.withLock { agents } }
        set { lock.withLock { agents = newValue } }
    }
}
