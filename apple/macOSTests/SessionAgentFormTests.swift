// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// What «New session» and «New project» show and send of the agent and the model, for each thing
/// the person may have chosen and whenever the engine says the rest.
@MainActor
final class SessionAgentFormTests: XCTestCase {
    private static func agent(_ id: String, _ name: String, provider: AgentProvider, installed: Bool = true,
                              login: AgentLogin = .ok, unavailable: TextType? = nil,
                              models: [(String, String)] = [], defaultModel: String? = nil) -> CatalogAgent {
        var agent = EngineAgentCatalogTests.agent(id, name, provider: provider, installed: installed, login: login,
                                                  unavailable: unavailable)
        agent.models = models.isEmpty ? nil : models.map { PlanModelOption(value: $0.0, displayName: $0.1) }
        agent.defaultModel = defaultModel
        return agent
    }

    private static let claude = agent("claude_code", "Claude Code", provider: .claudeCode,
                                      models: [("opus", "Opus 5.5"), ("sonnet", "Sonnet 5.5")], defaultModel: "opus")
    private static let codex = agent("codex", "Codex", provider: .codex, models: [("gpt-5.5", "GPT-5.5"), ("mini", "GPT mini")])
    private static let gemini = agent("gemini", "Gemini CLI", provider: .acp)

    private static let projectID = UUID()

    /// An engine with `list` that starts sessions on `starts` and, with `inProject`, on that one
    /// in the tests' project; `says` is false for one that has not said it.
    private func agents(_ list: [CatalogAgent] = [claude, codex, gemini], starts: String? = "claude_code",
                        inProject: String? = nil, says: Bool = true, hidden: Set<String> = []) -> SessionAgents {
        let settings = AgentSettings(sessionAgent: "claude_code", planAgent: "claude_code", coAuthorship: false,
                                     agents: list.map { AgentConfig(id: $0.id, newSession: !hidden.contains($0.id), plans: true) })
        let projects = inProject.map { [ProjectStartingAgent(projectID: EngineID.wire(Self.projectID), agent: $0)] } ?? []
        return SessionAgents(catalog: EngineAgentCatalogList(agents: list), settings: settings,
                             starting: StartingAgentsList(says ? AgentsStartingResult(agent: starts, projects: projects) : nil))
    }

    private func form(_ agents: SessionAgents, _ selection: AgentSelection = AgentSelection(),
                      project: (agent: String?, model: String?) = (nil, nil)) -> SessionAgentForm {
        SessionAgentForm(agents: agents, selection: selection,
                         project: ProjectSummary(id: Self.projectID, name: "p", color: "blue", icon: "star.fill",
                                                 agent: project.agent, model: project.model))
    }

    private func sent(_ form: SessionAgentForm) -> EngineSessionCreate {
        EngineSessionCreate(kind: .agent, agent: form.sentAgent, model: form.sentModel)
    }

    // MARK: Nothing touched

    /// The row shows the agent the engine says it would start on (`agents.starting`), whatever it
    /// is and whatever the project, the settings and the catalogue say, and nothing of it is sent.
    func testUntouchedTheRowShowsWhatTheEngineSaysAndNothingIsSent() {
        let signedOut = Self.agent("codex", "Codex", provider: .codex, login: .required)
        let cases: [(name: String, agents: SessionAgents, project: String?, shown: String?, blocked: Bool)] = [
            ("a project without an agent", agents(starts: "codex"), nil, "codex", false),
            ("the project's agent", agents(inProject: "codex"), "codex", "codex", false),
            ("the engine passes over the project's", agents(inProject: "gemini"), "codex", "gemini", false),
            ("hidden from «New session»", agents(inProject: "codex", hidden: ["codex"]), "codex", "codex", false),
            ("signed out", agents([Self.claude, signedOut], inProject: "codex"), "codex", "codex", true),
            ("a project not made yet", agents(), "codex", "codex", false),
            ("nothing can run", agents(starts: nil), nil, nil, true),
            ("the engine has not said it", agents(says: false), "codex", nil, false),
            ("the catalogue has not arrived", SessionAgents(), nil, nil, false),
        ]
        for c in cases {
            let form = form(c.agents, project: (c.project, nil))
            XCTAssertEqual(form.agent?.id, c.shown, c.name)
            XCTAssertEqual(form.blockReason != nil, c.blocked, c.name)
            XCTAssertEqual(form.unnamedAgent, c.shown == nil && !c.blocked ? L10n.modelDefault : nil, c.name)
            XCTAssertEqual(form.offered.contains { $0.id == c.shown }, c.shown != nil, "\(c.name): the menu lists it")
            XCTAssertEqual(sent(form), EngineSessionCreate(kind: .agent, agent: nil), c.name)
        }
        XCTAssertEqual(form(agents([Self.claude, signedOut], inProject: "codex"), project: ("codex", nil)).blockReason,
                       L10n.agentSignInHint(agent: "Codex"))
    }

    /// «New project» has no project yet: its row starts on the engine's agent for one without its own.
    func testANewProjectStartsOnTheEnginesAgent() {
        let form = SessionAgentForm(agents: agents(starts: "gemini", inProject: "codex"), selection: AgentSelection())
        XCTAssertEqual(form.agent?.id, "gemini")
        XCTAssertNil(form.sentAgent)
    }

    /// Whatever may change the answer asks the engine again; the app never works it out.
    func testTheAgentIsAskedAgainWhenItMayHaveChanged() async throws {
        let fake = FakeEngine()
        let answer = LockedID("claude_code")
        fake.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.AgentsStarting.name else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.AgentsStarting.self, result: .init(agent: answer.value, projects: []))
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        let starting = EngineStartingAgents()
        starting.start { client }
        defer { starting.stop() }
        func shown(_ id: String) async throws {
            for _ in 0..<60 where starting.list.agent(in: nil) != .agent(id) { try await Task.sleep(for: .milliseconds(50)) }
            XCTAssertEqual(starting.list.agent(in: nil), .agent(id))
        }
        try await shown("claude_code")
        let events: [(String, Frame)] = [
            ("codex", Frame(AgentsChanged(agents: []), seq: 1)),
            ("gemini", Frame(AgentsSettingsChanged(settings: try XCTUnwrap(agents().settings)), seq: 2)),
            ("opencode", Frame(ProjectUpsert(project: KoeWire.Project(id: EngineID.wire(Self.projectID), rev: 1, name: "p",
                                                                        color: "blue", icon: "star.fill")), seq: 3)),
        ]
        for (id, event) in events {
            answer.value = id
            fake.current?.deliver(event)
            try await shown(id)
        }
    }

    func testTheMenuLeavesOutWhatIsHiddenOrNotInstalled() {
        let missing = Self.agent("grok", "Grok Build", provider: .acp, installed: false)
        let list = [Self.claude, Self.codex, Self.gemini, missing]
        XCTAssertEqual(form(agents(list, hidden: ["codex"])).offered.map(\.id), ["claude_code", "gemini"])
        XCTAssertEqual(form(agents(list, inProject: "codex", hidden: ["codex"]), project: ("codex", nil)).offered.map(\.id),
                       ["claude_code", "codex", "gemini"], "the project's, in its place")
    }

    // MARK: The agent chosen

    func testAnAgentChosenIsSentAndStaysWhateverArrivesLater() {
        var selection = AgentSelection()
        selection.choose(agent: "gemini")
        for (name, later) in [("another default", agents(starts: "codex")), ("not said", agents(says: false)),
                              ("hidden meanwhile", agents(hidden: ["gemini"]))] {
            let form = form(later, selection, project: ("codex", "mini"))
            XCTAssertEqual(form.agent?.id, "gemini", name)
            XCTAssertTrue(form.offered.contains { $0.id == "gemini" }, name)
            XCTAssertEqual(sent(form).agent, "gemini", name)
            XCTAssertEqual(sent(form).provider, .acp, name)
            XCTAssertNil(sent(form).model, name)
        }
        // Chosen before the catalogue arrived (an engine connecting), then uninstalled.
        XCTAssertNil(form(SessionAgents(), selection).agent)
        XCTAssertNil(form(SessionAgents(), selection).sentAgent)
        XCTAssertEqual(form(agents([Self.claude, Self.codex]), selection).agent?.id, "claude_code")
        XCTAssertNil(form(agents([Self.claude, Self.codex]), selection).sentAgent, "the engine picks again")
    }

    func testAnotherProjectBringsItsAgentUnlessOneWasChosen() {
        var untouched = AgentSelection()
        untouched.choose(model: "sonnet", of: "claude_code")
        untouched.changeProject()
        XCTAssertEqual(untouched, AgentSelection(), "a model alone is of the project's agent")
        XCTAssertEqual(form(agents(), untouched, project: ("codex", nil)).agent?.id, "codex")

        var chosen = AgentSelection()
        chosen.choose(agent: "claude_code")
        chosen.choose(model: "sonnet", of: "claude_code")
        chosen.changeProject()
        let form = form(agents(), chosen, project: ("codex", nil))
        XCTAssertEqual(form.agent?.id, "claude_code")
        XCTAssertEqual(form.sentModel, "sonnet")
    }

    /// Back from «New project» the form carries what was put there.
    func testNewProjectsAgentComesBackWithIt() {
        var selection = AgentSelection()
        selection.choose(agent: "gemini")
        selection.take(ProjectDraft(name: "Nuevo", rootDirectory: "/tmp/n"))
        XCTAssertEqual(selection.agent, "gemini", "none was put there: the one chosen here stays")
        let draft = ProjectDraft(name: "Nuevo", rootDirectory: "/tmp/n", agent: "codex", model: "mini")
        selection.take(draft)
        let form = form(agents(), selection, project: (draft.agent, draft.model))
        XCTAssertEqual(form.agent?.id, "codex")
        XCTAssertEqual(form.modelOptions.first?.name, L10n.modelDefaultNamed(model: "GPT mini"))
        XCTAssertNil(form.sentAgent, "the project has it already")
    }

    func testADuplicateStartsOnItsOriginalsAgentWhileItCanRun() {
        let selection = AgentSelection(original: "gemini")
        XCTAssertEqual(form(agents(), selection, project: ("codex", nil)).sentAgent?.id, "gemini")
        XCTAssertNil(form(SessionAgents(), selection).agent, "before the catalogue")
        let signedOut = Self.agent("gemini", "Gemini CLI", provider: .acp, login: .required)
        XCTAssertNil(form(agents([Self.claude, signedOut]), selection).sentAgent)
        var another = selection
        another.choose(agent: "codex")
        XCTAssertEqual(form(agents(), another).sentAgent?.id, "codex")
    }

    // MARK: The model

    func testTheModelsAreTheAgentsWithTheOneThatWouldRunNamedFirst() {
        func names(_ form: SessionAgentForm) -> [String] { form.modelOptions.map(\.name) }
        XCTAssertEqual(names(form(agents())), [L10n.modelDefaultNamed(model: "Opus 5.5"), "Opus 5.5", "Sonnet 5.5"])
        XCTAssertEqual(names(form(agents(), project: ("codex", "mini"))),
                       [L10n.modelDefaultNamed(model: "GPT mini"), "GPT-5.5", "GPT mini"], "the project's")
        XCTAssertEqual(names(form(agents(), project: ("codex", "gone"))).first, L10n.modelDefaultNamed(model: "gone"))
        XCTAssertEqual(names(form(agents(), project: ("codex", nil))).first, L10n.modelDefault)
        XCTAssertEqual(names(form(agents(), project: ("gemini", nil))), [], "no models, no row")

        var other = AgentSelection()
        other.choose(agent: "claude_code")
        XCTAssertEqual(names(form(agents(), other, project: ("codex", "mini"))).first,
                       L10n.modelDefaultNamed(model: "Opus 5.5"), "the project's model is of its agent alone")
        var same = AgentSelection()
        same.choose(agent: "codex")
        XCTAssertEqual(names(form(agents(), same, project: ("codex", "mini"))).first,
                       L10n.modelDefaultNamed(model: "GPT mini"), "chosen or not")
    }

    func testAModelTravelsWithItsAgent() {
        var selection = AgentSelection()
        selection.choose(model: "gpt-5.5", of: "codex")
        // Its agent was not touched: it goes all the same, and a late change does not take it away.
        for project in [("codex" as String?, "mini" as String?), (nil, nil)] {
            let request = sent(form(agents(), selection, project: project))
            XCTAssertEqual(request.agent, "codex")
            XCTAssertEqual(request.provider, .codex)
            XCTAssertEqual(request.model, "gpt-5.5")
        }
        selection.choose(model: nil, of: "codex")
        XCTAssertNil(sent(form(agents(), selection, project: ("codex", "mini"))).agent, "back to «Default»")

        selection.choose(model: "gpt-5.5", of: "codex")
        selection.choose(agent: "claude_code")
        XCTAssertNil(form(agents(), selection).model, "another agent goes back to its default")
        XCTAssertNil(sent(form(agents(), selection)).model)

        selection.choose(model: "gone", of: "claude_code")
        XCTAssertNil(sent(form(agents(), selection)).model, "one the agent no longer offers")
    }

    /// The same request in a session of a project made with it: nothing, an agent, a model.
    func testTheMainSessionCarriesTheSame() {
        var selection = AgentSelection()
        XCTAssertEqual(sent(form(agents(), selection)).mainSession(name: nil, cwd: nil), ProjectMainSession(start: true))
        selection.choose(model: "sonnet", of: "claude_code")
        XCTAssertEqual(sent(form(agents(), selection)).mainSession(name: nil, cwd: nil),
                       ProjectMainSession(provider: .claudeCode, agent: "claude_code", model: "sonnet", start: true))
    }
}

/// The agent the fake engine answers, changed while it is asked off the main thread.
private final class LockedID: @unchecked Sendable {
    private let lock = NSLock()
    private var held: String
    init(_ id: String) { held = id }
    var value: String {
        get { lock.withLock { held } }
        set { lock.withLock { held = newValue } }
    }
}
