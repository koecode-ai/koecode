// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The welcome's «Your agents»: what it shows from the own engine's catalogue and agent
/// settings (the installed agents, the engine's default, the agent to install first, the
/// others), from an engine that failed or does not tell its agents, and that «Next» is never
/// held by it.
@MainActor
final class OnboardingAgentsStepTests: XCTestCase {
    private static func agent(_ id: String, _ name: String, provider: AgentProvider = .acp,
                              installed: Bool, version: String? = nil, page: String? = nil) -> CatalogAgent {
        CatalogAgent(id: id, name: name, provider: provider, origin: id.hasPrefix("user-") ? .user : .included,
                     installed: installed, login: .unchecked, version: version, installURL: page)
    }

    /// The engine's catalogue, in its order, with `installed` found: each agent it brings with its
    /// install page, the user's own without one. The step knows none of these names: they are the
    /// engine's.
    private static func catalogue(installed: Set<String> = []) -> [CatalogAgent] {
        [
            agent("claude_code", "Claude Code", provider: .claudeCode, installed: installed.contains("claude_code"),
                  version: "2.1.340", page: "https://code.claude.com/docs/en/setup"),
            agent("codex", "Codex", provider: .codex, installed: installed.contains("codex"),
                  page: "https://github.com/openai/codex"),
            agent("opencode", "OpenCode", provider: .opencode, installed: installed.contains("opencode"),
                  page: "https://opencode.ai/docs"),
            agent("gemini", "Gemini CLI", installed: installed.contains("gemini"),
                  page: "https://github.com/google-gemini/gemini-cli"),
            agent("user-mine", "My agent", installed: installed.contains("user-mine")),
        ]
    }

    private static func state(installed: Set<String>, sessionAgent: String? = "claude_code") -> WelcomeAgentsState {
        WelcomeAgentsState.of(engineFailure: nil, connected: true,
                              catalog: EngineAgentCatalogList(agents: catalogue(installed: installed)),
                              sessionAgent: sessionAgent)
    }

    func testTheInstalledAgentsShowWithTheEnginesDefaultAndTheRestFolded() throws {
        let state = Self.state(installed: ["claude_code", "codex"])
        guard case .found(let installed, let defaultID, let others) = state else {
            return XCTFail("expected the installed agents, got \(state)")
        }
        XCTAssertEqual(installed.map(\.id), ["claude_code", "codex"], "the catalogue's order")
        XCTAssertEqual(installed.map(\.name), ["Claude Code", "Codex"], "the engine's names")
        XCTAssertEqual(installed.map(\.version), ["2.1.340", nil], "the engine's versions")
        XCTAssertEqual(installed.map(\.icon.id), ["claude_code", "codex"])
        XCTAssertEqual(defaultID, "claude_code")
        XCTAssertEqual(others.map(\.id), ["opencode", "gemini", "user-mine"])
        XCTAssertEqual(others.first?.installURL, URL(string: "https://opencode.ai/docs"), "the engine's page")
        XCTAssertNil(others.last?.installURL, "an agent the user added has no page: no «Install»")
        XCTAssertFalse(state.hasPrimaryButton)
    }

    func testWithoutClaudeCodeTheEnginesDefaultAmongTheInstalledIsMarked() {
        // Without Claude Code the engine's default is the first agent installed.
        let state = Self.state(installed: ["opencode", "gemini"], sessionAgent: "opencode")
        guard case .found(let installed, let defaultID, let others) = state else {
            return XCTFail("expected the installed agents, got \(state)")
        }
        XCTAssertEqual(installed.map(\.id), ["opencode", "gemini"])
        XCTAssertEqual(defaultID, "opencode")
        XCTAssertEqual(others.map(\.id), ["claude_code", "codex", "user-mine"], "Claude Code is offered with the others")
    }

    /// Installed and too old to run: not among the ready ones nor marked as the default, with the
    /// engine's reason and no «Install», and it does not finish the welcome by itself.
    func testAnInstalledAgentTheEngineCannotRunIsNotReady() {
        func state(installed: Set<String>) -> WelcomeAgentsState {
            var agents = Self.catalogue(installed: installed)
            agents[0].unavailable = TextType(code: "not_a_known_code_for_tests", text: "Claude Code 1.0 is too old.")
            return .of(engineFailure: nil, connected: true, catalog: EngineAgentCatalogList(agents: agents),
                       sessionAgent: "claude_code")
        }
        guard case .found(let ready, let defaultID, let others) = state(installed: ["claude_code", "codex"]),
              case .none(let recommended, _) = state(installed: ["claude_code"]),
              case .none(let missing, _) = state(installed: []) else {
            return XCTFail("only Codex can run")
        }
        XCTAssertEqual(ready.map(\.id), ["codex"])
        XCTAssertNil(defaultID)
        XCTAssertEqual(others.first?.blockedReason, "Claude Code 1.0 is too old.")
        XCTAssertEqual(others.first?.canInstall, false)
        XCTAssertEqual(recommended?.blockedReason, "Claude Code 1.0 is too old.")
        XCTAssertFalse(state(installed: ["claude_code"]).hasPrimaryButton, "nothing to install")
        XCTAssertEqual(OnboardingView.WelcomeFinish(agents: state(installed: ["claude_code"]), voiceCompleted: true), .missingAgent)
        XCTAssertNil(missing?.blockedReason, "one not installed offers «Install» instead")
        XCTAssertEqual(missing?.canInstall, true)
    }

    func testADefaultThatIsNotInstalledOrNotSaidIsNotMarked() {
        guard case .found(_, let notInstalled, _) = Self.state(installed: ["codex"], sessionAgent: "claude_code"),
              case .found(_, let noSettings, _) = Self.state(installed: ["codex"], sessionAgent: nil) else {
            return XCTFail("expected the installed agents")
        }
        XCTAssertNil(notInstalled)
        XCTAssertNil(noSettings, "no default until the settings arrive")
    }

    func testWithNoneInstalledTheEnginesDefaultStandsOutWithItsInstall() {
        let state = Self.state(installed: [])
        guard case .none(let recommended, let others) = state else {
            return XCTFail("expected the agent to install first, got \(state)")
        }
        XCTAssertEqual(recommended?.id, "claude_code")
        XCTAssertEqual(recommended?.installURL, URL(string: "https://code.claude.com/docs/en/setup"))
        XCTAssertEqual(others.map(\.id), ["codex", "opencode", "gemini", "user-mine"], "the rest, without it")
        XCTAssertTrue(state.hasPrimaryButton, "its «Install» is the page's primary button")
    }

    func testWithNoneInstalledAndNoSettingsTheCataloguesFirstStandsOut() {
        guard case .none(let recommended, let others) = Self.state(installed: [], sessionAgent: nil) else {
            return XCTFail("expected the agent to install first")
        }
        XCTAssertEqual(recommended?.id, "claude_code")
        XCTAssertEqual(others.count, 4)
    }

    func testFailedEnginePreservesDiagnosticForLogging() {
        let reason = WelcomeAgentsState.engineFailure(.failed(.launchFailed(posixCode: ENOENT), logPath: "/tmp/engine.log"))
        XCTAssertEqual(reason, EngineSettingsModel.reason(.launchFailed(posixCode: ENOENT)),
                       "the reason Settings › Engines gives")
        let state = WelcomeAgentsState.of(engineFailure: reason, connected: false,
                                          catalog: EngineAgentCatalogList(agents: Self.catalogue(installed: ["codex"])),
                                          sessionAgent: "codex")
        XCTAssertEqual(state, .engineFailed(reason: reason ?? ""))
        XCTAssertTrue(state.hasPrimaryButton)
    }

    func testOnlyAFailedOrIncompatibleEngineIsAFailure() {
        let mismatch = EngineProtocolMismatch(client: EngineProtocolRange(min: 4, max: 4),
                                              engine: EngineProtocolRange(min: 5, max: 5), engineAppVersion: "9.0")
        XCTAssertEqual(WelcomeAgentsState.engineFailure(.appTooOld(mismatch)), L10n.engineStateAppTooOld)
        XCTAssertEqual(WelcomeAgentsState.engineFailure(.versionMismatch(mismatch)), L10n.engineStateVersionMismatch)
        XCTAssertEqual(WelcomeAgentsState.engineFailure(.stopped), L10n.engineStateStopped)
        for state: EngineServiceState in [.unused, .starting(nil), .starting(.agent), .updating] {
            XCTAssertNil(WelcomeAgentsState.engineFailure(state), "\(state)")
        }
    }

    func testItLooksForTheAgentsUntilTheEngineAndItsCatalogueAreIn() {
        let catalogue = EngineAgentCatalogList(agents: Self.catalogue(installed: ["codex"]))
        XCTAssertEqual(WelcomeAgentsState.of(engineFailure: nil, connected: false, catalog: catalogue,
                                             sessionAgent: nil), .searching)
        XCTAssertEqual(WelcomeAgentsState.of(engineFailure: nil, connected: true, catalog: nil,
                                             sessionAgent: nil), .searching)
    }

    func testItLooksForTheAgentsUntilTheCatalogueIsRead() {
        XCTAssertEqual(WelcomeAgentsState.of(engineFailure: nil, connected: true, catalog: EngineAgentCatalogList(),
                                             sessionAgent: nil), .searching)
    }

    func testFeaturedAgentsKeepTheirOrderRegardlessOfTheDefault() {
        guard case .none(let first, let others) = Self.state(installed: [], sessionAgent: "user-mine") else {
            return XCTFail("expected an empty installation")
        }
        XCTAssertEqual(first?.id, "claude_code")
        XCTAssertEqual(WelcomeAgentsState.featured(others).map(\.id), ["codex", "opencode"])
    }

    func testFinishUsesInstalledAgentsAndActualVoiceCompletion() {
        typealias Finish = OnboardingView.WelcomeFinish
        let installed = Self.state(installed: ["codex"])
        XCTAssertEqual(Finish(agents: installed, voiceCompleted: true), .ready)
        XCTAssertEqual(Finish(agents: installed, voiceCompleted: false), .pendingVoice)
        for completed in [true, false] {
            XCTAssertEqual(Finish(agents: Self.state(installed: []), voiceCompleted: completed), .missingAgent)
        }
    }

    func testNextRequiresSpeechEvenWhenModelsAreReady() {
        for completed in [false, true] {
            let action = OnboardingForward.on(.voiceTest, voiceTestCanContinue: true,
                                              voiceCompleted: completed, agents: .searching)
            XCTAssertEqual(action.enabled, completed)
        }
    }

    func testNextIsNeverHeldOnYourAgents() {
        let states: [WelcomeAgentsState] = [
            .searching, .engineFailed(reason: "x."),
            Self.state(installed: ["codex"]), Self.state(installed: []),
            Self.state(installed: [], sessionAgent: "user-mine"),
        ]
        for state in states {
            let forward = OnboardingForward.on(.agents, voiceTestCanContinue: false, agents: state)
            XCTAssertTrue(forward.enabled, "\(state)")
            XCTAssertEqual(forward.prominent, !state.hasPrimaryButton, "one primary button on the page: \(state)")
        }
        XCTAssertEqual(OnboardingForward.on(.voiceTest, voiceTestCanContinue: false, agents: .searching).enabled, false,
                       "the voice test holds it until it can go on")
    }
}
