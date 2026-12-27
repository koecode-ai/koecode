// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// What Settings › Agents draws from the catalogue and the agent settings: the rows and their
/// marks, each agent's page with only the fields that apply to it, the reasons a switch is
/// off, the defaults and the single-agent layout. An agent the app has
/// never heard of is drawn and configured from its catalogue entry alone.
@MainActor
final class AgentSettingsPageTests: XCTestCase {
    private static let allModes: [PermissionMode] = [.default, .acceptEdits, .autoMode, .bypassPermissions, .plan]

    /// Five agents in different states: Claude Code and an ACP agent the app does not know
    /// (installed, signed in, added by the user), Codex asking to sign in, OpenCode not checked
    /// yet, and Gemini CLI not installed and in preview.
    static let catalogue: [CatalogAgent] = [
        CatalogAgent(id: "claude_code", name: "Claude Code", provider: .claudeCode, origin: .included,
                     installed: true, login: .ok, version: "2.1.340", permissionModes: allModes, defaultPermissionMode: .default,
                     autoKind: .classifier,
                     models: [PlanModelOption(value: "opus", displayName: "Opus"),
                              PlanModelOption(value: "sonnet", displayName: "Sonnet")]),
        CatalogAgent(id: "codex", name: "Codex", provider: .codex, origin: .included, installed: true,
                     login: .required, permissionModes: [.plan, .autoMode, .bypassPermissions],
                     defaultPermissionMode: .autoMode, autoKind: .classifier),
        CatalogAgent(id: "opencode", name: "OpenCode", provider: .opencode, origin: .included, installed: true,
                     login: .unchecked, permissionModes: [.autoMode, .bypassPermissions],
                     defaultPermissionMode: .autoMode, autoKind: .rules),
        CatalogAgent(id: "user-fake", name: "Fake ACP", provider: .acp, origin: .user, installed: true, login: .ok,
                     limitations: TextType(code: "not_a_known_code_for_tests", text: "No images."),
                     command: "fake-agent", args: ["--acp", "--name", "two words"],
                     permissionModes: [.default, .unknown("yolo"), .unknown(" ")]),
        CatalogAgent(id: "gemini", name: "Gemini CLI", provider: .acp, origin: .included, installed: false,
                     login: .unchecked, preview: true,
                     unavailable: TextType(code: "not_a_known_code_for_tests", text: "gemini is not installed.")),
    ]

    static let settings = AgentSettings(
        sessionAgent: "claude_code", planAgent: "claude_code", coAuthorship: true,
        agents: [
            AgentConfig(id: "claude_code", effectivePermissionMode: .default, newSession: true, plans: true),
            AgentConfig(id: "codex", newSession: true, plans: true),
            AgentConfig(id: "opencode", effectivePermissionMode: .autoMode, newSession: true, plans: true),
            // Off without the user choosing it: the engine says it cannot run plans.
            AgentConfig(id: "user-fake", newSession: true, plans: false),
            AgentConfig(id: "gemini", newSession: false, newSessionSaved: true, plans: false, plansSaved: true),
        ])

    private func page(_ id: String, settings: AgentSettings? = settings) throws -> AgentPage {
        try XCTUnwrap(AgentSettingsOverview.page(for: id, agents: Self.catalogue, settings: settings))
    }

    // MARK: Rows

    /// The version leads the line under the name, stays with the row open, and shows also for an
    /// agent the engine cannot run. Without one the line is as if there were no versions.
    func testTheVersionShowsUnderTheName() throws {
        let claude = try page("claude_code")
        XCTAssertEqual(claude.detail(isExpanded: false), "2.1.340 · " + claude.summary)
        XCTAssertEqual(claude.detail(isExpanded: true), "2.1.340")

        let openCode = try page("opencode")
        XCTAssertEqual(openCode.detail(isExpanded: false), openCode.summary)
        XCTAssertNil(openCode.detail(isExpanded: true))

        var gemini = try XCTUnwrap(Self.catalogue.last)
        XCTAssertNil(AgentPage(agent: gemini, settings: Self.settings).detail(isExpanded: false))
        gemini.version = "0.29.0"
        XCTAssertEqual(AgentPage(agent: gemini, settings: Self.settings).detail(isExpanded: false), "0.29.0")
    }

    /// An installed agent the engine cannot run is «Unavailable», with the engine's reason in
    /// the place of the version it already names.
    func testAnInstalledAgentTheEngineCannotRunSaysWhyInsteadOfItsVersion() throws {
        var old = try XCTUnwrap(Self.catalogue.first { $0.id == "opencode" })
        old.version = "1.19.5"
        old.unavailable = TextType(code: "not_a_known_code_for_tests", text: "OpenCode 1.19.5 is too old.")
        let page = AgentPage(agent: old, settings: Self.settings)
        XCTAssertEqual(page.unavailableReason, L10n.agentStateUnavailable)
        XCTAssertEqual(page.detail(isExpanded: false), "OpenCode 1.19.5 is too old.")
        XCTAssertEqual(page.detail(isExpanded: true), "OpenCode 1.19.5 is too old.")
    }

    func testCollapsedSummaryTracksTheEffectiveModelAndVisibility() throws {
        let original = try page("claude_code")
        var changed = Self.settings
        changed.agents[0].effectiveModel = "opus"
        let configured = try page("claude_code", settings: changed)
        XCTAssertNotEqual(original.summary, configured.summary)
        changed.agents[0].newSession = false
        XCTAssertNotEqual(configured.summary, try page("claude_code", settings: changed).summary)
    }

    func testRowsKeepCatalogueOrderWithinEachAvailabilityGroup() {
        let sections = AgentRowSections(agents: Self.catalogue)
        XCTAssertEqual(sections.available.map(\.name), ["Claude Code", "OpenCode", "Fake ACP"])
        XCTAssertEqual(sections.unavailable.map(\.name), ["Codex", "Gemini CLI"])
        XCTAssertEqual(sections.available.map(\.icon.id), ["claude_code", "opencode", "user-fake"])
    }

    func testEachRowCarriesTheMarksOfItsState() {
        let rows = Dictionary(uniqueKeysWithValues: Self.catalogue.map { ($0.id, AgentRow(agent: $0)) })
        XCTAssertEqual(rows["claude_code"]?.marks, [])
        XCTAssertEqual(rows["codex"]?.marks, [.signedOut])
        // Not checked yet: no sign-in mark.
        XCTAssertEqual(rows["opencode"]?.marks, [])
        XCTAssertEqual(rows["user-fake"]?.marks, [.addedByYou])
        XCTAssertEqual(rows["gemini"]?.marks, [.notInstalled, .preview])
        XCTAssertEqual(rows["gemini"]?.accessibilityLabel,
                       "Gemini CLI, \(L10n.agentStateNotInstalled), \(L10n.agentMarkPreview)")
    }

    func testALoginValueTheAppDoesNotKnowHasNoMark() {
        var agent = Self.catalogue[0]
        agent.login = .unknown("later")
        XCTAssertFalse(AgentRow(agent: agent).marks.contains(.signedOut))
        agent.autoKind = .unknown("something new")
        XCTAssertEqual(AgentRow(agent: agent).marks, [])
    }

    // MARK: An agent's page

    func testCodexOffersItsThreeModesWithTheEnginesDefaultChosen() throws {
        let codex = try page("codex")
        XCTAssertEqual(codex.modes?.map(\.mode), [.plan, .autoMode, .bypassPermissions])
        XCTAssertEqual(codex.modes?.map(\.name), [L10n.agentModePlan, L10n.agentModeAuto, L10n.agentModeBypass])
        XCTAssertTrue(codex.modes?.allSatisfy { $0.detail != nil } == true)
        // Nothing saved: the catalogue's default mode.
        XCTAssertEqual(codex.selectedMode, .autoMode)

        var saved = Self.settings
        saved.agents[1].permissionMode = .plan
        saved.agents[1].effectivePermissionMode = .plan
        XCTAssertEqual(try page("codex", settings: saved).selectedMode, .plan)
    }

    func testClaudeCodeOffersItsOwnModes() throws {
        XCTAssertEqual(try page("claude_code").modes?.map(\.mode), Self.allModes)
    }

    func testAnAgentWithoutModesHasNoModeField() throws {
        let gemini = try page("gemini")
        XCTAssertNil(gemini.modes)
        XCTAssertNil(gemini.selectedMode)
    }

    func testAModeTheAppDoesNotKnowShowsTheEnginesNameOrIsLeftOut() throws {
        let fake = try page("user-fake")
        XCTAssertEqual(fake.modes?.map(\.name), [L10n.agentModeDefault, "yolo"])
        XCTAssertNil(fake.modes?.last?.detail)
    }

    func testTheModelFieldOnlyShowsForAnAgentWithModels() throws {
        let claude = try page("claude_code")
        XCTAssertEqual(claude.models?.map(\.value), [nil, "opus", "sonnet"])
        XCTAssertEqual(claude.models?.map(\.name), [L10n.agentModelAgentsDefault, "Opus", "Sonnet"])
        XCTAssertNil(claude.selectedModel)
        XCTAssertNil(try page("codex").models)

        var saved = Self.settings
        saved.agents[0].model = "sonnet"
        saved.agents[0].effectiveModel = "sonnet"
        XCTAssertEqual(try page("claude_code", settings: saved).selectedModel, "sonnet")
    }

    func testTheEffortFieldOnlyShowsForAnAgentWithLevels() throws {
        var codex = Self.catalogue[1]
        codex.efforts = [PlanModelOption(value: "low", displayName: "Low"),
                         PlanModelOption(value: "high", displayName: "High")]
        let unsaved = AgentPage(agent: codex, settings: Self.settings)
        XCTAssertEqual(unsaved.efforts?.map(\.value), [nil, "low", "high"])
        XCTAssertEqual(unsaved.efforts?.first?.name, L10n.agentModelAgentsDefault)
        XCTAssertNil(unsaved.selectedEffort, "the agent's own effort")

        var settings = Self.settings
        settings.agents[1].effort = "high"
        settings.agents[1].effectiveEffort = "high"
        codex.defaultEffort = "high"
        XCTAssertEqual(AgentPage(agent: codex, settings: settings).selectedEffort, "high")
        XCTAssertEqual(AgentPage(agent: codex, settings: nil).selectedEffort, "high", "the catalogue's without settings")

        // Without levels (an agent without effort).
        XCTAssertNil(try page("codex").efforts)
        XCTAssertNil(try page("claude_code").selectedEffort)
        codex.efforts = []
        XCTAssertNil(AgentPage(agent: codex, settings: Self.settings).efforts)
    }

    func testAnEffortChangeSendsOnlyTheEffortOrItsReset() {
        var settings = Self.settings
        XCTAssertEqual(AgentSettingsChange.effort(agent: "codex", "high").params(against: settings),
                       .init(agents: [AgentConfigUpdate(id: "codex", effort: "high")]))
        XCTAssertNil(AgentSettingsChange.effort(agent: "codex", nil).params(against: settings), "already the agent's")

        settings.agents[1].effort = "high"
        settings.agents[1].effectiveEffort = "high"
        XCTAssertNil(AgentSettingsChange.effort(agent: "codex", "high").params(against: settings))
        XCTAssertEqual(AgentSettingsChange.effort(agent: "codex", nil).params(against: settings),
                       .init(agents: [AgentConfigUpdate(id: "codex", reset: [.effort])]))

        let shown = AgentSettingsChange.effort(agent: "codex", "low").applied(to: settings)
        XCTAssertEqual(shown.agents[1].effort, "low")
        XCTAssertEqual(shown.agents[1].effectiveEffort, "low")
    }

    func testTheHeaderSaysWhyAnAgentCannotRun() throws {
        XCTAssertEqual(try page("gemini").unavailableReason, L10n.agentStateNotInstalled)
        XCTAssertEqual(try page("codex").unavailableReason, L10n.agentStateSignedOut)
        XCTAssertNil(try page("claude_code").unavailableReason)
        var noReason = Self.catalogue[4]
        noReason.unavailable = nil
        XCTAssertEqual(AgentPage(agent: noReason, settings: Self.settings).unavailableReason,
                       L10n.agentStateNotInstalled)
    }

    func testLimitationsAreReadThroughTheEnginesTexts() throws {
        XCTAssertEqual(try page("user-fake").limitations, "No images.")
        XCTAssertNil(try page("codex").limitations)
    }

    func testTheDefaultAgentCannotBeHiddenNorLeftOutOfPlans() throws {
        let claude = try page("claude_code")
        XCTAssertEqual(claude.newSession, .init(isOn: true, disabledReason: L10n.agentIsDefaultReason))
        XCTAssertEqual(claude.plans, .init(isOn: true, disabledReason: L10n.agentIsDefaultReason))

        let codex = try page("codex")
        XCTAssertEqual(codex.newSession?.isEnabled, true)
        XCTAssertEqual(codex.plans?.isEnabled, true)

        var defaults = Self.settings
        defaults.sessionAgent = "codex"
        defaults.planAgent = "opencode"
        XCTAssertEqual(try page("codex", settings: defaults).newSession?.disabledReason, L10n.agentIsDefaultReason)
        XCTAssertNil(try page("codex", settings: defaults).plans?.disabledReason)
        XCTAssertEqual(try page("opencode", settings: defaults).plans?.disabledReason, L10n.agentIsDefaultReason)
        XCTAssertEqual(try page("claude_code", settings: defaults).newSession?.isEnabled, true)
    }

    func testAnAgentTheEngineKeepsOutOfPlansSaysSo() throws {
        XCTAssertEqual(try page("user-fake").plans, .init(isOn: false, disabledReason: L10n.agentCannotRunPlans))
        // Off because the user chose it: it can be turned on again.
        XCTAssertEqual(try page("gemini").plans, .init(isOn: false, disabledReason: nil))
    }

    /// Permissions are only the agents' native modes: even an engine that still sends
    /// OpenCode's list of allowed commands gets no field for it, and its texts are gone.
    func testNoAgentPageHasAListOfAllowedCommands() throws {
        for id in ["claude_code", "codex", "opencode", "user-fake", "gemini"] {
            let labels = Mirror(reflecting: try page(id)).children.compactMap(\.label)
            XCTAssertFalse(labels.contains { $0.localizedCaseInsensitiveContains("commands") }, id)
        }
        XCTAssertNotNil(try page("opencode").modes, "OpenCode keeps its native modes")
        for key in ["agent_allowed_commands", "agent_allowed_commands_footer", "agent_command_add",
                    "agent_command_remove", "agent_command_repeated", "agent_commands_back_to_defaults"] {
            XCTAssertEqual(Bundle.main.localizedString(forKey: key, value: nil, table: nil), key, key)
        }
    }

    func testOnlyAnAgentTheUserAddedShowsItsCommandAndCanBeRemoved() throws {
        let fake = try page("user-fake")
        XCTAssertEqual(fake.userCommand, "fake-agent --acp --name \"two words\"")
        XCTAssertEqual(AgentCommandLine.split(fake.userCommand ?? ""), ["fake-agent", "--acp", "--name", "two words"])
        XCTAssertTrue(fake.canRemove)
        XCTAssertFalse(try page("gemini").canRemove)
        XCTAssertFalse(try page("claude_code").canRemove)
    }

    func testWithoutAgentSettingsThePageShowsTheAgentButNoSwitches() throws {
        let codex = try page("codex", settings: nil)
        XCTAssertEqual(codex.modes?.count, 3)
        XCTAssertNil(codex.newSession)
        XCTAssertNil(codex.plans)
    }

    func testAnAgentNoLongerListedHasNoPage() {
        XCTAssertNil(AgentSettingsOverview.page(for: "gone", agents: Self.catalogue, settings: Self.settings))
    }

    // MARK: Defaults and the single-agent layout

    func testTheDefaultsOfferTheAgentsShownAndTheAgentsAllowedInPlans() {
        let overview = AgentSettingsOverview(agents: Self.catalogue, settings: Self.settings)
        XCTAssertEqual(overview.sessionChoices.map(\.id), ["claude_code", "codex", "opencode", "user-fake"])
        XCTAssertEqual(overview.planChoices.map(\.id), ["claude_code", "codex", "opencode"])
        XCTAssertEqual(overview.sessionAgent, "claude_code")
        XCTAssertEqual(overview.planAgent, "claude_code")
    }

    func testOneNewSessionChoiceStillLeavesAllAgentsInSettings() {
        var single = Self.settings
        for index in single.agents.indices where single.agents[index].id != "claude_code" {
            single.agents[index].newSession = false
        }
        let overview = AgentSettingsOverview(agents: Self.catalogue, settings: single)
        XCTAssertEqual(overview.sections, AgentRowSections(agents: Self.catalogue))
        XCTAssertEqual(overview.sessionChoices.map(\.id), ["claude_code"])
    }

    func testAnEngineWithoutAgentSettingsOffersNoDefaults() {
        let overview = AgentSettingsOverview(agents: Self.catalogue, settings: nil)
        XCTAssertEqual(overview.sessionChoices, [])
        XCTAssertNil(overview.sessionAgent)
        XCTAssertEqual(overview.sections.available.count, 3)
    }

    // MARK: An agent the app has never heard of

    func testAnAgentTheAppDoesNotKnowIsListedOpenedAndConfigured() async throws {
        let fake = FakeEngine()
        let engine = StatefulAgentsEngine(settings: Self.settings, agents: Self.catalogue)
        fake.rpcResponder = { rpc in engine.answer(rpc) }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }

        let catalog = EngineAgentCatalog()
        let source = EngineAgentSettings()
        catalog.start(engine: { client })
        source.start(engine: { client })
        addTeardownBlock { @MainActor in catalog.stop(); source.stop() }
        try await waitUntil(2, "the catalogue and the settings") {
            catalog.list.agents.count == 5 && source.settings != nil
        }

        let overview = AgentSettingsOverview(agents: catalog.list.agents, settings: source.settings)
        XCTAssertTrue(overview.sections.available.contains { $0.id == "user-fake" && $0.name == "Fake ACP" })
        let page = try XCTUnwrap(AgentSettingsOverview.page(for: "user-fake", agents: catalog.list.agents,
                                                           settings: source.settings))
        let yolo = try XCTUnwrap(page.modes?.last?.mode)
        XCTAssertEqual(page.newSession?.isEnabled, true)

        await source.update(.permissionMode(agent: page.id, yolo))?.value
        await source.update(.newSession(agent: page.id, false))?.value

        let sent = fake.transports.flatMap(\.sentFrames).compactMap { frame -> AgentsUpdateSettingsParams? in
            guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.AgentsUpdateSettings.name else { return nil }
            return try? rpc.params(RPCMethods.AgentsUpdateSettings.self)
        }
        XCTAssertEqual(sent, [
            .init(agents: [AgentConfigUpdate(id: "user-fake", permissionMode: .unknown("yolo"))]),
            .init(agents: [AgentConfigUpdate(id: "user-fake", newSession: false)]),
        ])
        let after = AgentPage(agent: Self.catalogue[3], settings: source.settings)
        XCTAssertEqual(after.selectedMode, .unknown("yolo"))
        XCTAssertEqual(after.newSession?.isOn, false)
    }
}

extension AgentSettingsPageTests {
    func testOtherAgentsIncludeThoseNeedingLogin() {
        var agents = Self.catalogue
        let rows = AgentRowSections(agents: agents)
        XCTAssertEqual(rows.unavailable.map(\.id), ["codex", "gemini"])
        agents[1].login = .ok
        let ready = AgentRowSections(agents: agents).available
        XCTAssertEqual(Set(ready.map(\.id)).subtracting(rows.available.map(\.id)), ["codex"])
    }
}

extension AgentSettingsPageTests {
    func testRememberedEngineKeepsItsOwnStateUntilForgotten() {
        let local = SettingsEngine(id: MacEngines.localKey, name: "Local", state: .connected)
        let id = UUID()
        for state in [EngineLiveState.offline(nil), .needsPro, .connected] {
            let other = SettingsEngine(id: id, name: "Other", state: state)
            let shown = SettingsEngine.selected(id.uuidString, in: [local, other])
            XCTAssertEqual(shown?.id, id)
            XCTAssertEqual(shown?.state, state)
        }
        XCTAssertEqual(SettingsEngine.selected(id.uuidString, in: [local])?.id, local.id)
    }
}
