// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// Koe's agent and log over the engine, with the in-memory engine (the
/// scenarios against the harness's engine are in `CutOverScenarios`).
@MainActor
final class KoeAutonomySettingsTests: XCTestCase {

    /// Koe's side of the in-memory engine: Koe's agent, an empty inbox and a one-item log,
    /// answering their rpcs and sending Koe's `session.upsert`.
    final class KoeEngine: @unchecked Sendable {
        private let lock = NSLock()
        private var seq: UInt64 = 0
        private var methods: [String] = []
        private var _koeAgent = KoeAgentResult(agent: "claude_code", state: .available, agents: KoeEngine.koeAgents)
        private var agentChanges: [String] = []
        private var _agentRefusal: RPCError?
        /// Koe's session, set by the rig: the test helpers that build one are main-actor.
        var koeSession: KoeWire.Session?
        weak var engine: FakeEngine?

        /// Claude Code and Codex can run Koe; OpenCode could, but it is not installed.
        static let koeAgents = [
            KoeAgentOption(agent: "claude_code", name: "Claude Code", provider: .claudeCode, state: .available),
            KoeAgentOption(agent: "codex", name: "Codex", provider: .codex, state: .available),
            KoeAgentOption(agent: "opencode", name: "OpenCode", provider: .opencode, state: .notInstalled),
        ]

        static let logItem = KoeWire.AutonomyLogItem.entry("log-1", at: 1_700_000_000_000, .delegation,
                                                            needsLook: true) {
            $0.outcome = .verified
            $0.text = "Sigue con la tarea"
        }
        private var _logItems = [KoeEngine.logItem]
        private var _closedDecisions: [KoeWire.Decision] = []
        /// What `autonomy_log.list` gives.
        var logItems: [KoeWire.AutonomyLogItem] {
            get { lock.withLock { _logItems } }
            set { lock.withLock { _logItems = newValue } }
        }
        /// The closed items `decision.list` adds with `include_closed`.
        var closedDecisions: [KoeWire.Decision] {
            get { lock.withLock { _closedDecisions } }
            set { lock.withLock { _closedDecisions = newValue } }
        }

        var calls: [String] { lock.withLock { methods } }
        var koeAgent: KoeAgentResult {
            get { lock.withLock { _koeAgent } }
            set { lock.withLock { _koeAgent = newValue } }
        }
        /// The `koe.update_agent` calls, in order.
        var sentAgents: [String] { lock.withLock { agentChanges } }
        /// The engine refuses `koe.update_agent` with this error.
        var agentRefusal: RPCError? {
            get { lock.withLock { _agentRefusal } }
            set { lock.withLock { _agentRefusal = newValue } }
        }

        /// What every client gets when Koe's agent changes: `session.upsert` of Koe.
        func announceKoe(on agent: String, provider: AgentProvider) {
            guard var session = lock.withLock({ koeSession }) else { return }
            session.provider = provider
            session.agent = provider == .acp ? agent : nil
            session.role = .orchestrator
            session.rev += 1
            lock.withLock { koeSession = session }
            emit(SessionUpsert(session: session))
        }

        func emit(_ message: KoeMessage) {
            let next = lock.withLock { () -> UInt64 in seq += 1; return seq }
            engine?.current?.deliver(Frame(message.asMessage, seq: next))
        }

        func answer(_ rpc: RPC) -> RPCResult? {
            lock.withLock { methods.append(rpc.method) }
            do {
                switch rpc.method {
                case RPCMethods.KoeAgent.name:
                    return RPCResult(id: rpc.id, RPCMethods.KoeAgent.self, result: koeAgent)
                case RPCMethods.KoeUpdateAgent.name:
                    let params = try rpc.params(RPCMethods.KoeUpdateAgent.self)
                    lock.withLock { agentChanges.append(params.agent) }
                    if let agentRefusal { return RPCResult(id: rpc.id, error: agentRefusal) }
                    let provider = Self.koeAgents.first { $0.agent == params.agent }?.provider ?? .acp
                    lock.withLock { _koeAgent.agent = params.agent; _koeAgent.state = .available }
                    announceKoe(on: params.agent, provider: provider)
                    return RPCResult(id: rpc.id, RPCMethods.KoeUpdateAgent.self,
                                     result: KoeUpdateAgentResult(agent: params.agent, changed: true))
                case RPCMethods.DecisionList.name:
                    let params = try rpc.params(RPCMethods.DecisionList.self)
                    let at = lock.withLock { seq }
                    let decisions = params.includeClosed == true ? closedDecisions : []
                    return RPCResult(id: rpc.id, RPCMethods.DecisionList.self, asOfSeq: Int64(at),
                                     result: DecisionListResult(decisions: decisions, koePaused: false))
                case RPCMethods.AutonomyLogList.name:
                    return RPCResult(id: rpc.id, RPCMethods.AutonomyLogList.self,
                                     result: AutonomyLogListResult(items: logItems, hasMore: false))
                case RPCMethods.AutonomyLogDisagree.name:
                    return RPCResult(id: rpc.id, RPCMethods.AutonomyLogDisagree.self, result: AutonomyLogDisagreeResult())
                default:
                    return nil
                }
            } catch {
                return .failure(id: rpc.id, code: .invalidParams, message: "\(error)")
            }
        }
    }

    private struct Rig {
        let settings: KoeAutonomySettings
        let engine: KoeEngine
    }

    /// The settings over the in-memory engine, or over `provider`.
    private func rig(koeAgent: KoeAgentResult? = nil,
                     engine provider: EngineClientProvider? = nil) async throws -> Rig {
        let fake = FakeEngine()
        let koe = KoeEngine()
        if let koeAgent { koe.koeAgent = koeAgent }
        koe.koeSession = SessionAgentTests.session(provider: .claudeCode, capabilities: SessionAgentTests.claudeCapabilities)
        koe.engine = fake
        fake.rpcResponder = { rpc in koe.answer(rpc) }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }

        let engine: EngineClientProvider = provider ?? { client }
        let settings = KoeAutonomySettings(engine: engine)
        return Rig(settings: settings, engine: koe)
    }

    // MARK: Koe's agent

    func testKoesAgentIsTheEnginesWithTheAgentsThatCanRunIt() async throws {
        let rig = try await rig()
        let koe = rig.settings
        try await waitUntil(3, "Koe's agent") { koe.koeAgent != nil }
        let summary = try XCTUnwrap(koe.koeAgent)
        XCTAssertNil(koe.koeAgentStatus)
        XCTAssertEqual(summary.agent, "claude_code")
        XCTAssertEqual(summary.current?.name, "Claude Code")
        XCTAssertEqual(summary.current?.icon, AgentIcon(provider: .claudeCode))
        XCTAssertFalse(summary.isBlocked)
        XCTAssertEqual(summary.choices.map(\.id), ["claude_code", "codex", "opencode"], "not in the catalogue's order")
        XCTAssertEqual(summary.choices.map(\.isSelectable), [true, true, false])
        let opencode = try XCTUnwrap(summary.choices.last)
        XCTAssertEqual(opencode.title, L10n.agentChoiceWithState(agent: "OpenCode", state: L10n.agentStateNotInstalled))
        XCTAssertNil(KoeAgentSettingsSection.confirmation(picking: "opencode", in: summary), "an agent that cannot run Koe")
        XCTAssertNil(KoeAgentSettingsSection.confirmation(picking: "claude_code", in: summary), "the agent Koe has")
        XCTAssertEqual(AgentChoice.State(koe: .notEligible).label, L10n.koeAgentStateNotEligible)
        XCTAssertEqual(AgentChoice.State(koe: .unknown("future_state")), .notEligible, "a state this app does not know")
    }

    func testAConfirmedChangeSendsOneUpdateAndShowsTheNewAgent() async throws {
        let rig = try await rig()
        let koe = rig.settings
        try await waitUntil(3, "Koe's agent") { koe.koeAgent != nil }
        let summary = try XCTUnwrap(koe.koeAgent)
        let choice = try XCTUnwrap(KoeAgentSettingsSection.confirmation(picking: "codex", in: summary))
        XCTAssertEqual(choice.name, "Codex")
        XCTAssertEqual(rig.engine.sentAgents, [], "picking sent the change before it was confirmed")

        let task = koe.setKoeAgent(choice.id)
        XCTAssertEqual(koe.koeAgent?.agent, "codex", "the confirmed agent is not shown at once")
        XCTAssertTrue(koe.isChangingKoeAgent)
        await task?.value
        XCTAssertEqual(rig.engine.sentAgents, ["codex"])
        try await waitUntil(3, "the engine's agent read again") {
            rig.engine.calls.filter { $0 == RPCMethods.KoeAgent.name }.count >= 2 && !koe.isChangingKoeAgent
        }
        XCTAssertEqual(koe.koeAgent?.agent, "codex")
        XCTAssertNil(koe.koeAgentWriteError)
        XCTAssertNil(koe.setKoeAgent("codex"), "an rpc for the agent Koe has")
        XCTAssertNil(koe.setKoeAgent("opencode"), "an rpc for an agent that cannot run Koe")
        XCTAssertEqual(rig.engine.sentAgents, ["codex"])
    }

    func testACancelledChangeSendsNothing() async throws {
        let rig = try await rig()
        let koe = rig.settings
        try await waitUntil(3, "Koe's agent") { koe.koeAgent != nil }
        // Picking only asks to confirm; «Cancel» drops the question.
        XCTAssertNotNil(KoeAgentSettingsSection.confirmation(picking: "codex", in: try XCTUnwrap(koe.koeAgent)))
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(rig.engine.sentAgents, [])
        XCTAssertEqual(koe.koeAgent?.agent, "claude_code")
        XCTAssertFalse(rig.engine.calls.contains(RPCMethods.KoeUpdateAgent.name))
    }

    func testARefusedChangePutsTheEnginesAgentBackWithItsReason() async throws {
        let rig = try await rig()
        let koe = rig.settings
        try await waitUntil(3, "Koe's agent") { koe.koeAgent != nil }
        let detail = TextType(code: "koe_agent_busy",
                              text: "Koe's agent can change only while Koe is idle or stopped, not while it works on a turn or waits for you.")
        rig.engine.agentRefusal = RPCError(code: .conflict, message: "koe is busy", detail: detail)
        await koe.setKoeAgent("codex")?.value
        XCTAssertEqual(rig.engine.sentAgents, ["codex"])
        XCTAssertEqual(koe.koeAgent?.agent, "claude_code", "the refused agent stayed")
        XCTAssertEqual(koe.koeAgentWriteError, EngineText.display(detail), "not the engine's reason")
        XCTAssertFalse(koe.isChangingKoeAgent)
        koe.clearKoeAgentWriteError()
        XCTAssertNil(koe.koeAgentWriteError)
    }

    func testAnotherClientsChangeIsShownWithoutReopening() async throws {
        let rig = try await rig()
        let koe = rig.settings
        try await waitUntil(3, "Koe's agent") { koe.koeAgent?.agent == "claude_code" }
        rig.engine.koeAgent.agent = "codex"
        rig.engine.announceKoe(on: "codex", provider: .codex)
        try await waitUntil(3, "the new agent") { koe.koeAgent?.agent == "codex" }
        XCTAssertEqual(rig.engine.sentAgents, [], "the app changed the agent")
    }

    func testASavedAgentThatCannotRunShowsItsState() async throws {
        let rig = try await rig(koeAgent: KoeAgentResult(agent: "codex", state: .signedOut, agents: [
            KoeAgentOption(agent: "claude_code", name: "Claude Code", provider: .claudeCode, state: .available),
            KoeAgentOption(agent: "codex", name: "Codex", provider: .codex, state: .signedOut),
        ]))
        let koe = rig.settings
        try await waitUntil(3, "Koe's agent") { koe.koeAgent != nil }
        let summary = try XCTUnwrap(koe.koeAgent)
        XCTAssertTrue(summary.isBlocked)
        XCTAssertEqual(summary.current?.stateLabel, L10n.agentStateSignedOut)
        XCTAssertNotNil(KoeAgentSettingsSection.confirmation(picking: "claude_code", in: summary), "the way out")

        // An agent that left the catalogue is still the field's value.
        let gone = KoeAgentSummary(agent: "old-acp", state: .notEligible, choices: summary.choices)
        XCTAssertTrue(gone.isBlocked)
        XCTAssertEqual(gone.pickerChoices.map(\.id), ["claude_code", "codex", "old-acp"])
        XCTAssertFalse(gone.pickerChoices.last?.isSelectable ?? true)
        XCTAssertEqual(gone.pickerChoices.last?.name, "old-acp")
        XCTAssertEqual(gone.pickerChoices.last?.icon.assetName, AgentIcon.generic.assetName)
        // A native agent that left the list keeps its own name and icon.
        let native = KoeAgentSummary(agent: "opencode", state: .notEligible, choices: summary.choices)
        XCTAssertEqual(native.pickerChoices.last?.name, "OpenCode")
        XCTAssertEqual(native.pickerChoices.last?.icon, AgentIcon(provider: .opencode))
        // No Koe yet on the engine: nothing is blocked.
        XCTAssertFalse(KoeAgentSummary(agent: nil, state: nil, choices: summary.choices).isBlocked)
    }

    // MARK: The log

    func testTheLogIsTheEngines() async throws {
        let rig = try await rig()
        let log = rig.settings.engineLog()
        await log.reload()
        XCTAssertNil(log.error)
        XCTAssertEqual(log.items.map(\.id), ["log-1"])
        XCTAssertFalse(log.hasMore)
        let item = try XCTUnwrap(log.items.first)
        await log.disagree(item, comment: "No")
        XCTAssertNil(log.error)
        XCTAssertEqual(rig.engine.calls.filter { $0.hasPrefix("autonomy_log.") },
                       [RPCMethods.AutonomyLogList.name, RPCMethods.AutonomyLogDisagree.name])
    }

    // MARK: The decision history

    private static let webId = UUID()
    private static let answeredAt: Int64 = 1_800_000_100_000
    private static let resolvedAt: Int64 = 1_800_000_200_000
    /// The inbox items behind the two decision entries.
    private static let answeredItemId = UUID().uuidString.lowercased()
    private static let resolvedItemId = UUID().uuidString.lowercased()

    /// One entry of each kind the engine writes now, and one refused send.
    private static let historyItems: [KoeWire.AutonomyLogItem] = [
        .entry("send-1", at: 1_800_000_300_000, .delegation, needsLook: true) {
            $0.outcome = .verified
            $0.sessionID = webId.uuidString.lowercased()
            $0.sessionName = "web"
            $0.text = "Corre los tests de pagos"
            $0.reason = "Se quedó parado tras el merge"
        },
        .entry("entry-1", at: answeredAt, .decision) {
            $0.sessionID = webId.uuidString.lowercased()
            $0.sessionName = "web"
            $0.text = "¿Integro la rama?"
            $0.answer = "Sí"
            $0.decisionStatus = .answered
            $0.decisionID = answeredItemId
        },
        .entry("entry-2", at: resolvedAt, .decision) {
            $0.text = "Pagos: «Checkout» está bloqueada"
            $0.decisionStatus = .resolved
            $0.decisionID = resolvedItemId
        },
        .entry("old-1", at: 1_700_000_000_000, .delegation) {
            $0.outcome = .refused
            $0.sessionName = "api"
            $0.text = "Sigue con la tarea"
        },
    ]

    /// The inbox's closed items behind the two decision entries: answered on the iPhone, and
    /// a plan's item the plan's owner resolved.
    private static let closedItems: [KoeWire.Decision] = [
        .init(id: answeredItemId, kind: .decision, title: "¿Integro la rama?", context: "", options: [],
              sessionID: webId.uuidString.lowercased(), urgency: .normal, status: .answered,
              answer: .init(text: "Sí", at: answeredAt - 400, device: "iPhone de Ana"),
              createdAt: 1_800_000_000_000, closedAt: answeredAt - 400, closedBy: .init(kind: .user, name: "iPhone de Ana")),
        .init(id: resolvedItemId, kind: .action, title: "Pagos: «Checkout» está bloqueada", context: "",
              options: [], cause: .init(planID: UUID().uuidString.lowercased()), urgency: .blocking,
              status: .resolved, createdAt: 1_800_000_000_000,
              closedAt: resolvedAt + 300, closedBy: .init(kind: .session, name: "Pagos (main)")),
    ]

    func testTheHistoryShowsKoesSendsAnswersAndClosers() async throws {
        let rig = try await rig()
        rig.engine.logItems = Self.historyItems
        rig.engine.closedDecisions = Self.closedItems
        let log = rig.settings.engineLog()
        await log.reload()
        XCTAssertNil(log.error)
        XCTAssertEqual(log.items.map(\.id), Self.historyItems.map(\.id))
        let byId = Dictionary(uniqueKeysWithValues: log.items.map { ($0.id, $0) })

        // Koe wrote to «web» on its own: the message, the reason and both actions.
        let send = try XCTUnwrap(byId["send-1"])
        XCTAssertEqual(AutonomyLogView.title(send), L10n.autonomyLogDelegation(session: "web"))
        XCTAssertEqual(send.text, "Corre los tests de pagos")
        XCTAssertEqual(send.reason, "Se quedó parado tras el merge")
        XCTAssertEqual(send.sessionId, Self.webId, "«Ir a la sesión» needs the session")
        XCTAssertTrue(AutonomyLogView.offersDisagree(send))

        // The user's answer: the question, the answer, the device and the time.
        let answered = try XCTUnwrap(byId["entry-1"])
        XCTAssertEqual(AutonomyLogView.title(answered), L10n.autonomyLogDecisionAnswered(title: "¿Integro la rama?"))
        XCTAssertEqual(answered.answer, "Sí")
        XCTAssertEqual(answered.answerDevice, "iPhone de Ana")
        XCTAssertEqual(AutonomyLogView.closure(answered),
                       L10n.autonomyLogAnsweredOn(device: "iPhone de Ana", time: answered.at.formatted(date: .omitted, time: .shortened)))

        // An item the plan's owner resolved: who and how.
        let resolved = try XCTUnwrap(byId["entry-2"])
        XCTAssertEqual(AutonomyLogView.title(resolved), L10n.autonomyLogDecisionResolved(title: "Pagos: «Checkout» está bloqueada"))
        XCTAssertEqual(AutonomyLogView.closure(resolved), L10n.autonomyLogClosedBySession(session: "Pagos (main)"))

        // A refused send reads with its text and result.
        let old = try XCTUnwrap(byId["old-1"])
        XCTAssertEqual(AutonomyLogView.title(old), L10n.autonomyLogDelegationRefused(session: "api"))
        XCTAssertEqual(old.text, "Sigue con la tarea")
        XCTAssertTrue(AutonomyLogView.offersDisagree(old))

        XCTAssertEqual(rig.engine.calls.filter { $0.hasPrefix("autonomy_log.") }, [RPCMethods.AutonomyLogList.name])
        XCTAssertTrue(rig.engine.calls.contains(RPCMethods.DecisionList.name), "the closed items were not read")
    }

    func testAnEntryTakesTheClosureOfTheItemItNamesOnly() throws {
        var answered = KoeCode.AutonomyLogItem(id: "entry-1", at: EngineTaskWire.date(Self.answeredAt), kind: .decision)
        answered.text = "¿Integro la rama?"
        answered.decisionStatus = .answered
        answered.sessionId = Self.webId
        answered.decisionId = UUID(uuidString: Self.answeredItemId)
        let decisions = Self.closedItems.compactMap(EngineDecisionWire.decision)
        // The same question, the same session and the same time, but another item (or none
        // named): nothing is guessed.
        var other = answered
        other.decisionId = UUID()
        var unnamed = answered
        unnamed.decisionId = nil
        let joined = EngineAutonomyLogWire.addingClosures(to: [answered, other, unnamed], from: decisions)
        XCTAssertEqual(joined[0].answerDevice, "iPhone de Ana")
        XCTAssertEqual(joined[0].closedBy, .init(kind: .user, name: "iPhone de Ana"))
        for entry in joined.dropFirst() {
            XCTAssertNil(entry.answerDevice)
            XCTAssertNil(entry.closedBy)
            XCTAssertNil(AutonomyLogView.closure(entry))
        }
    }

    func testAKoeOrEventCloserReadsAsSuch() {
        var item = KoeCode.AutonomyLogItem(id: "entry-9", at: Date(), kind: .decision)
        item.decisionStatus = .resolved
        item.closedBy = .init(kind: .koe)
        XCTAssertEqual(AutonomyLogView.closure(item), L10n.autonomyLogClosedByKoe)
        item.closedBy = .init(kind: .event)
        XCTAssertEqual(AutonomyLogView.closure(item), L10n.autonomyLogClosedByEvent)
        item.closedBy = .init(kind: .user, name: "Mac")
        XCTAssertEqual(AutonomyLogView.closure(item), L10n.autonomyLogClosedByUser(device: "Mac"))
        item.closedBy = .init(kind: .other)
        XCTAssertNil(AutonomyLogView.closure(item))
        var pause = KoeCode.AutonomyLogItem(id: "entry-10", at: Date(), kind: .pause)
        pause.paused = true
        XCTAssertFalse(AutonomyLogView.offersDisagree(pause))
    }

    // MARK: Edge cases

    func testWithoutTheEngineTheSettingsSayNoConnection() async throws {
        let rig = try await rig(engine: { throw EngineServiceError.shutDown })
        let koe = rig.settings
        try await waitUntil(3, "offline") { koe.koeAgentStatus == .offline }
        XCTAssertEqual(koe.koeAgentStatus?.message, L10n.engineDataOffline)
        XCTAssertNil(koe.koeAgent, "an agent shown offline")
    }
}

private extension KoeWire.AutonomyLogItem {
    /// An entry as the engine sends it, read from the wire, with `fill` setting the rest.
    static func entry(_ id: String, at: Int64, _ kind: KoeWire.AutonomyLogKind, needsLook: Bool = false,
                      _ fill: (inout Self) -> Void = { _ in }) -> Self {
        // swiftlint:disable:next force_try
        var item = try! Self(value: .map([
            "id": .string(id), "at": .int(at), "kind": .string(kind.rawValue),
            "needs_look": .bool(needsLook),
        ]))
        fill(&item)
        return item
    }
}
