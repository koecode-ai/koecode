// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A session of any agent: its provider and catalogue id kept as the engine gives them (also
/// values this app does not know), its name from the catalogue, the chat-only decision for an
/// agent without a terminal, and the generic chat, voice and permission path of an `acp`
/// session.
@MainActor
final class SessionAgentTests: XCTestCase {
    typealias Translator = EngineSessionTranslatorTests

    static func session(provider: AgentProvider?, agent: String? = nil,
                        capabilities: [ProviderCapability]?, kind: SessionKind = .agent,
                        rev: Int64 = 1, activity: SessionActivity = .idle,
                        pending: PendingPermission? = nil) -> KoeWire.Session {
        var session = Translator.session(rev: rev, activity: activity, pending: pending)
        session.kind = kind
        session.provider = provider
        session.agent = agent
        session.providerCapabilities = capabilities
        return session
    }

    static let acpCapabilities: [ProviderCapability] = [.toolDeny, .resume]
    static let claudeCapabilities: [ProviderCapability] = [.ptyTerminal, .hooks, .toolDeny, .crossSessionMessaging,
                                                           .backgroundTurns, .askUserQuestion, .resume]

    // MARK: Provider mapping

    func testAnAcpSessionKeepsItsProviderAgentAndCapabilities() throws {
        let snapshot = try XCTUnwrap(SessionSnapshot(listing: Self.session(
            provider: .acp, agent: "fake-acp", capabilities: Self.acpCapabilities)))
        XCTAssertEqual(snapshot.agentProvider, "acp")
        XCTAssertEqual(snapshot.agentCatalogId, "fake-acp")
        XCTAssertEqual(snapshot.agent, SessionAgent(provider: .acp, catalogId: "fake-acp",
                                                    capabilities: Self.acpCapabilities))
        XCTAssertFalse(snapshot.agent.isClaudeCode)
        XCTAssertEqual(snapshot.agent.icon, AgentIcon(catalogID: "fake-acp"))
        XCTAssertEqual(snapshot.agent.icon.assetName, AgentIcon.generic.assetName)
    }

    func testAProviderThisAppDoesNotKnowIsKeptAndNeverTakenForClaudeCode() throws {
        let unknown = AgentProvider(rawValue: "some_future_agent")
        let snapshot = try XCTUnwrap(SessionSnapshot(listing: Self.session(provider: unknown, capabilities: nil)))
        XCTAssertEqual(snapshot.agentProvider, "some_future_agent")
        XCTAssertEqual(snapshot.agent.provider, unknown)
        XCTAssertFalse(snapshot.agent.isClaudeCode)
        XCTAssertFalse(snapshot.agent.supports(.crossSessionMessaging))
        XCTAssertFalse(snapshot.agent.supports(.hooks))
        XCTAssertEqual(snapshot.agent.icon.assetName, AgentIcon.generic.assetName)
        XCTAssertEqual(snapshot.agent.displayName(in: EngineAgentCatalogList()), "some_future_agent")
    }

    func testTheNameComesFromTheCatalogueElseTheNativeNameElseTheId() {
        let catalogue = EngineAgentCatalogList(agents: EngineAgentCatalogTests.catalogue)
        let acp = SessionAgent(provider: .acp, catalogId: "fake-acp")
        XCTAssertEqual(acp.displayName(in: catalogue), "Fake ACP")
        // The agent left the catalogue: its id as the engine gives it.
        XCTAssertEqual(acp.displayName(in: EngineAgentCatalogList(agents: [])), "fake-acp")
        XCTAssertEqual(SessionAgent(provider: .codex).displayName(in: EngineAgentCatalogList()), "Codex")
        XCTAssertNil(SessionAgent(provider: nil).displayName(in: catalogue), "a shell session has no agent")
    }

    func testClaudeCodeOnlyFeaturesFollowTheCapabilitiesOrClaudeCode() {
        let claude = SessionAgent(provider: .claudeCode, capabilities: Self.claudeCapabilities)
        XCTAssertTrue(claude.isClaudeCode)
        XCTAssertTrue(claude.supports(.crossSessionMessaging))
        // An engine from before the capability list: Claude Code keeps its terminal,
        // any other agent gets nothing of it.
        XCTAssertTrue(SessionAgent(provider: .claudeCode).supports(.ptyTerminal))
        XCTAssertFalse(SessionAgent(provider: .codex).supports(.ptyTerminal))
        XCTAssertFalse(SessionAgent(provider: .acp, capabilities: Self.acpCapabilities).supports(.crossSessionMessaging))
    }

    func testTheMCPRestartOnlyCountsClaudeCodeSessions() throws {
        let acp = try XCTUnwrap(SessionSnapshot(listing: Self.session(provider: .acp, agent: "fake-acp",
                                                                      capabilities: Self.acpCapabilities)))
        let unknown = try XCTUnwrap(SessionSnapshot(listing: Self.session(
            provider: AgentProvider(rawValue: "x"), capabilities: [.ptyTerminal])))
        let claude = try XCTUnwrap(SessionSnapshot(listing: Self.session(provider: .claudeCode,
                                                                         capabilities: Self.claudeCapabilities)))
        XCTAssertEqual([acp, unknown, claude].filter { $0.agent.isClaudeCode }.map(\.agentProvider), ["claude_code"])
    }

    // MARK: Chat-only sessions

    func testASessionWithoutATerminalOpensInItsChat() throws {
        let acp = try XCTUnwrap(SessionSnapshot(engine: Self.session(provider: .acp, agent: "fake-acp",
                                                                     capabilities: Self.acpCapabilities)))
        XCTAssertFalse(acp.hasAgentTerminal)
        let observed = ObservedSession(id: acp.id)
        observed.sync(from: acp)
        XCTAssertFalse(observed.hasAgentTerminal, "the views read it per session")
        observed.chooseAgentTerminal(true)
        XCTAssertTrue(observed.showsChat, "the Terminal button cannot reach an empty terminal")
    }

    func testAChatOnlySessionShowsItsChatWhereverItsTerminalWouldBe() throws {
        let codex = try XCTUnwrap(SessionSnapshot(engine: Self.session(provider: .codex, capabilities: [])))
        let claude = try XCTUnwrap(SessionSnapshot(engine: Self.session(provider: .claudeCode,
                                                                        capabilities: Self.claudeCapabilities)))
        // Both terminals are this device's: only the session that has one shows it.
        let chatOnly = ObservedSession(id: codex.id)
        chatOnly.sync(from: Self.openHere(codex))
        let withTerminal = ObservedSession(id: claude.id)
        withTerminal.sync(from: Self.openHere(claude))
        XCTAssertTrue(chatOnly.showsChat)
        XCTAssertFalse(withTerminal.showsChat)
    }

    /// `snapshot` with its agent's terminal open on no device, from an engine that says so.
    static func openNowhere(_ snapshot: SessionSnapshot) -> SessionSnapshot {
        var nowhere = snapshot
        nowhere.terminalDevice = "this-device"
        nowhere.agentTerminalOpenOn = nil
        return nowhere
    }

    /// `snapshot` with its agent's terminal open on this device.
    static func openHere(_ snapshot: SessionSnapshot) -> SessionSnapshot {
        var here = snapshot
        here.terminalDevice = "this-device"
        here.agentTerminalOpenOn = "this-device"
        return here
    }

    func testClaudeCodeShellsAndUndescribedSessionsKeepTheirTerminal() throws {
        let claude = try XCTUnwrap(SessionSnapshot(engine: Self.session(provider: .claudeCode,
                                                                        capabilities: Self.claudeCapabilities)))
        XCTAssertTrue(claude.hasAgentTerminal)
        let older = try XCTUnwrap(SessionSnapshot(engine: Self.session(provider: .claudeCode, capabilities: nil)))
        XCTAssertTrue(older.hasAgentTerminal, "Claude Code runs with its terminal unless its list says otherwise")
        let shell = try XCTUnwrap(SessionSnapshot(engine: Self.session(provider: nil, capabilities: nil, kind: .shell)))
        XCTAssertTrue(shell.hasAgentTerminal, "a shell's terminal is its content")
        XCTAssertTrue(SessionSnapshot(id: UUID()).hasAgentTerminal, "nothing from the engine yet: as today")
        let unknownWithoutList = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: AgentProvider(rawValue: "x"), capabilities: nil)))
        XCTAssertFalse(unknownWithoutList.hasAgentTerminal)
    }

    func testAnAgentThatGainsATerminalShowsTheSwitchAgain() throws {
        var snapshot = try XCTUnwrap(SessionSnapshot(engine: Self.session(provider: .acp, agent: "fake-acp",
                                                                          capabilities: Self.acpCapabilities)))
        snapshot.applyAgent(engine: Self.session(provider: .acp, agent: "fake-acp",
                                                 capabilities: Self.acpCapabilities + [.ptyTerminal]))
        XCTAssertTrue(snapshot.hasAgentTerminal)
    }

    // MARK: The engine's terminal signal (agent_parity)

    func testWithTheSignalOnlySessionsMarkedWithAnAgentTerminalShowIt() throws {
        // OpenCode has no PTY of its own: the engine's mark is what gives it the terminal.
        let openCode = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: .opencode, capabilities: [.askUserQuestion, .resume, .agentTerminal])))
        XCTAssertTrue(openCode.hasAgentTerminal)
        let claude = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: .claudeCode, capabilities: Self.claudeCapabilities + [.agentTerminal])))
        XCTAssertTrue(claude.hasAgentTerminal)
        // Codex and an ACP agent over the protocol are not marked: they open in their chat.
        let codex = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: .codex, capabilities: [.askUserQuestion, .resume, .permissionModeSwitch])))
        XCTAssertFalse(codex.hasAgentTerminal)
        let acp = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: .acp, agent: "fake-acp", capabilities: Self.acpCapabilities + [.askUserQuestion])))
        XCTAssertFalse(acp.hasAgentTerminal)
        let observed = ObservedSession(id: codex.id)
        observed.sync(from: codex)
        observed.sync(from: Self.openHere(codex))
        XCTAssertTrue(observed.showsChat, "a chat-only session never shows an empty terminal")
        observed.sync(from: codex)
        observed.viewAsked()
        XCTAssertFalse(observed.isDecidingView, "and opening it waits for nothing: it only has its chat")
        XCTAssertTrue(observed.showsChat)
    }

    /// An `acp` agent that runs in a terminal of its own (Qwen Code's TUI) stays provider `acp`;
    /// the engine's mark, not the provider, gives it the terminal.
    static let acpTerminalCapabilities: [ProviderCapability] = [.agentTerminal, .ptyTerminal, .hooks, .toolDeny,
                                                                .resume, .crossSessionMessaging, .askUserQuestion]

    func testAnAcpSessionMarkedWithAnAgentTerminalShowsIt() throws {
        let qwen = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: .acp, agent: "qwen", capabilities: Self.acpTerminalCapabilities)))
        XCTAssertEqual(qwen.agentProvider, "acp")
        XCTAssertEqual(qwen.agentCatalogId, "qwen")
        XCTAssertFalse(qwen.agent.isClaudeCode)
        XCTAssertTrue(qwen.hasAgentTerminal)
        let observed = ObservedSession(id: qwen.id)
        observed.sync(from: qwen)
        XCTAssertTrue(observed.hasAgentTerminal, "the views read it per session")
        observed.sync(from: Self.openNowhere(qwen))
        XCTAssertTrue(observed.showsChat, "open on no device, it shows its chat")
        observed.sync(from: Self.openHere(qwen))
        XCTAssertFalse(observed.showsChat, "this device's terminal shows")
    }

    func testTheSameAcpSessionWithoutTheMarkOpensInItsChat() throws {
        // The same agent over ACP (an older CLI, another system, or the fallback at start).
        let qwen = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: .acp, agent: "qwen", capabilities: Self.acpCapabilities + [.askUserQuestion])))
        XCTAssertFalse(qwen.hasAgentTerminal)
        let observed = ObservedSession(id: qwen.id)
        observed.sync(from: qwen)
        XCTAssertFalse(observed.hasAgentTerminal)
        observed.sync(from: Self.openHere(qwen))
        XCTAssertTrue(observed.showsChat)
        // The engine marks it once it reopens in its terminal: the switch comes back.
        var reopened = qwen
        reopened.applyAgent(engine: Self.session(provider: .acp, agent: "qwen",
                                                 capabilities: Self.acpTerminalCapabilities))
        XCTAssertTrue(reopened.hasAgentTerminal)
    }

    func testWithoutTheSignalTheProvidersRuleStands() throws {
        // Claude Code by its PTY, an OpenCode session in chat.
        let claude = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: .claudeCode, capabilities: Self.claudeCapabilities)))
        XCTAssertTrue(claude.hasAgentTerminal)
        let openCode = try XCTUnwrap(SessionSnapshot(engine: Self.session(
            provider: .opencode, capabilities: [.askUserQuestion, .resume])))
        XCTAssertFalse(openCode.hasAgentTerminal)
    }

    func testOnlyTheEngineSaysASessionSwitchesItsMode() {
        XCTAssertTrue(SessionAgent(provider: .codex, capabilities: [.permissionModeSwitch]).switchesPermissionMode)
        XCTAssertFalse(SessionAgent(provider: .codex, capabilities: [.resume]).switchesPermissionMode)
        XCTAssertFalse(SessionAgent(provider: .claudeCode).switchesPermissionMode,
                       "a session without the list switches nothing")
    }

    func testTheSessionKeepsItsModeAndOnlyTheUsageTheAgentReports() throws {
        var session = Self.session(provider: .codex, capabilities: [.permissionModeSwitch])
        session.permissionMode = .plan
        session.usage = SessionUsage(inputTokens: 1200, outputTokens: 30, model: "gpt-5",
                                     cost: UsageCost(amountMicros: 420_000, unit: "USD"))
        var snapshot = try XCTUnwrap(SessionSnapshot(engine: session))
        XCTAssertEqual(snapshot.permissionMode, "plan")
        let usage = try XCTUnwrap(snapshot.tokenUsage)
        XCTAssertEqual(usage.inputTokens, 1200)
        XCTAssertEqual(usage.outputTokens, 30)
        XCTAssertNil(usage.cacheReadTokens, "not reported: absent, not 0")
        XCTAssertNil(usage.compactionWindowUsedPercent)
        XCTAssertEqual(usage.cost, SessionTokenUsage.Cost(amount: 0.42, unit: "USD"))

        // A /clear drops the usage, and a session may say no mode.
        session.usage = nil
        session.permissionMode = nil
        snapshot.apply(engine: session)
        XCTAssertNil(snapshot.tokenUsage)
        XCTAssertNil(snapshot.permissionMode)
    }

    func testAnUnsupportedCommandShowsTheEnginesText() {
        let message = TextType(code: "not_a_known_code_for_tests", text: "Codex does not support the command /compact")
        let item = Translator.item("s1", kind: .status, status: ChatStatus(code: .commandUnsupported, message: message))
        var t = EngineSessionTranslator(appSessionId: Translator.appId)
        XCTAssertEqual(t.apply(chatItem: item).map(\.type), [.agentResponse(text: EngineText.display(message), itemId: "s1")])
        XCTAssertEqual(HostSessionFeed.message(for: item)?.text, EngineText.display(message))
    }

    func testVoiceClosedByTheAgentIsALineOfTheChat() {
        let message = TextType(code: "chat_voice_ended_by_agent", args: ["reason": .string("hablabas con otra persona")],
                               text: "The agent turned voice mode off: hablabas con otra persona")
        let item = Translator.item("s2", kind: .status, status: ChatStatus(code: .voiceEnded, message: message))
        let line = EngineText.display(message)
        XCTAssertTrue(line.hasSuffix(": hablabas con otra persona"), line)
        var t = EngineSessionTranslator(appSessionId: Translator.appId)
        XCTAssertEqual(t.apply(chatItem: item).map(\.type), [.statusLine(text: line, id: "s2")],
                       "a line, never an answer the voice would read")
        let shown = HostSessionFeed.message(for: item)
        XCTAssertEqual(shown?.text, line)
        XCTAssertEqual(shown?.type, .info)
        XCTAssertEqual(shown?.id, "s2", "the same row live and from the history")
    }

    // MARK: The generic path of an acp session

    func testAnAcpSessionGoesThroughTheSamePromptVoiceAndPermissionPath() {
        var t = EngineSessionTranslator(appSessionId: Translator.appId)
        func session(rev: Int64, activity: SessionActivity = .idle, pending: PendingPermission? = nil) -> KoeWire.Session {
            Self.session(provider: .acp, agent: "fake-acp", capabilities: Self.acpCapabilities,
                         rev: rev, activity: activity, pending: pending)
        }
        XCTAssertEqual(t.apply(session: session(rev: 1)).map(\.type),
                       [.agentSessionStarted(info: AgentStartInfo(agentSessionId: "agent-1"))])
        t.noteSent(engineMessageId: "aaaa0000-0000-0000-0000-000000000002", appMessageId: "APP-2")
        XCTAssertEqual(t.apply(chatItem: Translator.item("aaaa0000-0000-0000-0000-000000000002", kind: .user,
                                                         user: ChatUser(text: "hola", voice: true, delivery: .received))).map(\.type),
                       [], "the prompt is already in the chat")
        XCTAssertEqual(t.apply(session: session(rev: 2, activity: .working)).map(\.type), [.processingStarted])

        // A permission the agent asks for gets the same card, with the engine's answers.
        let pending = PendingPermission(requestID: "r-tu1", toolUseID: "tu1", tool: "write_file", message: Translator.permissionText,
                                        allowAlways: true)
        XCTAssertEqual(t.apply(session: session(rev: 3, activity: .waitingPermission, pending: pending)).map(\.type),
                       [.permissionRequested(permission: PermissionInfo(
                        requestId: "r-tu1", tool: "write_file", toolUseId: "tu1", message: EngineText.display(Translator.permissionText),
                        allowAlways: true))])
        _ = t.apply(chatItem: Translator.item("perm-tu1", kind: .permission, permission: ChatPermission(
            requestID: "r-tu1", tool: "write_file", message: Translator.permissionText, toolUseID: "tu1", outcome: .allowed)))
        XCTAssertEqual(t.apply(session: session(rev: 4, activity: .working)).map(\.type),
                       [.permissionResponded(requestId: "r-tu1", granted: true, always: false)])

        // The whole answer, every sentence, is what voice reads.
        let answer = "First sentence. Second sentence. And the third one."
        XCTAssertEqual(t.apply(chatItem: Translator.item("r1", kind: .assistant,
                                                         assistant: ChatAssistant(text: answer))).map(\.type),
                       [.agentResponse(text: answer, itemId: "r1")])
        XCTAssertEqual(t.apply(session: session(rev: 5)).map(\.type), [.processingFinished])
    }

    /// A session row names its agent only when it is not Claude Code: the catalogue's name,
    /// else the id as the engine gives it, with the generic icon for agents the app has none for.
    func testTheRowNamesEveryAgentButClaudeCode() {
        let catalog = EngineAgentCatalogList(agents: EngineAgentCatalogTests.catalogue)
        XCTAssertNil(SessionRowAgent(SessionAgent(provider: .claudeCode), in: catalog), "Claude Code rows as before")
        XCTAssertNil(SessionRowAgent(SessionAgent(provider: nil), in: catalog), "a shell names no agent")
        let acp = SessionRowAgent(SessionAgent(provider: .acp, catalogId: "fake-acp"), in: catalog)
        XCTAssertEqual(acp?.name, "Fake ACP")
        XCTAssertEqual(acp?.icon, AgentIcon(catalogID: "fake-acp"))
        XCTAssertEqual(acp?.icon.assetName, AgentIcon.generic.assetName)
        XCTAssertEqual(SessionRowAgent(SessionAgent(provider: .codex), in: catalog)?.icon, AgentIcon(catalogID: "codex"))
        let gone = SessionRowAgent(SessionAgent(provider: AgentProvider(rawValue: "future_kind")),
                                   in: EngineAgentCatalogList())
        XCTAssertEqual(gone?.name, "future_kind")
        XCTAssertEqual(gone?.icon.assetName, AgentIcon.generic.assetName)
    }
}
