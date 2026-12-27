// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The session's state as the engine's classifier gives it (`Session.state`, `waiting_for`,
// `waiting_since`): the phase text, the status colour and the «Needs you» reason and date
// every list, status bar and inbox row read, with the reading of `activity` as the
// fallback for an engine that sends no `state`.

import Testing
import Foundation
import KoeWire
@testable import KoeCode

@Suite("Session state from the engine")
@MainActor
struct SessionEngineStateTests {

    @Test("An agent losing its network is distinct from a service failure")
    func agentHolds() {
        let text = TextType(code: "test_service", args: ["agent": .string("Example")], text: "Service unavailable")
        let holds = [PlanHoldCause.network, .service].map {
            PlanAgentHold(agent: $0.rawValue, cause: $0, retryAt: 0, text: text)
        }
        let run = EnginePlanWire.run(.init(branch: "test", worktrees: [], holds: holds))
        let time = Date(timeIntervalSince1970: 0).formatted(date: .omitted, time: .shortened)
        #expect(run.holds?.map(\.explanation) == [L10n.planHoldNetwork(agent: "Example", retryAt: time), text.text])
        #expect(SessionBlockShown.network.text == L10n.blockReasonNetwork)
        #expect(SessionBlockShown.service.text == L10n.blockReasonService)
    }

    private static let permissionText = TextType(code: "not_a_known_code_for_tests", text: "Allow Bash: ls")

    private static let engineID = UUID().uuidString.lowercased()

    private static func session(
        state: SessionState?, wait: SessionWait? = nil, status: SessionStatus = .running,
        activity: SessionActivity = .idle, pending: PendingPermission? = nil,
        holding: Bool = false, origin: TurnOrigin? = nil, subagents: [String] = [],
        waitingSince: Int64? = nil, awaitingReplySince: Int64? = nil, queued: Int64? = nil
    ) -> KoeWire.Session {
        KoeWire.Session(id: engineID, rev: 1, name: "orbit docs", kind: .agent,
                          path: "~/p", fullPath: "/tmp/p", sortOrder: 0, isOrchestrator: false,
                          status: status, activity: activity, turnOrigin: origin, activeSubagentIDs: subagents,
                          pendingPermission: pending, awaitingReplySince: awaitingReplySince,
                          holdingPeerMessage: holding, state: state, waitingFor: wait,
                          waitingSince: waitingSince, queuedMessages: queued)
    }

    private static func snapshot(_ session: KoeWire.Session) -> SessionSnapshot {
        guard let snapshot = SessionSnapshot(engine: session) else {
            Issue.record("the engine session's id is not a UUID")
            return SessionSnapshot(id: UUID())
        }
        return snapshot
    }

    private static let question = PendingPermission(
        requestID: "r-tu-q", toolUseID: "tu-q", tool: "AskUserQuestion", message: permissionText, allowAlways: false,
        question: Question(questions: [QuestionItem(question: "¿Sigo?", options: [QuestionOption(label: "Sí")])],
                           currentIndex: 0, answers: []))
    private static let bash = PendingPermission(requestID: "r-tu-b", toolUseID: "tu-b", tool: "Bash", message: permissionText, allowAlways: true)

    struct Row: CustomStringConvertible {
        let name: String
        let session: KoeWire.Session
        let phase: String
        let color: String
        var description: String { name }
    }

    /// Every `state` × `waiting_for.kind` × `signal`, with the rows without `state` and the
    /// values this app does not know.
    static let rows: [Row] = {
        var rows: [Row] = []
        let signals: [WaitSignal] = [.hook, .protocol, .terminal]
        for signal in signals {
            // orbit docs: a question that `activity` still calls a permission.
            rows.append(Row(name: "question/\(signal)",
                            session: session(state: .waitingForUser, wait: SessionWait(kind: .question, signal: signal),
                                             activity: .waitingPermission, pending: question),
                            phase: L10n.waitingAnswer, color: "orange"))
            rows.append(Row(name: "permission/\(signal)",
                            session: session(state: .waitingForUser, wait: SessionWait(kind: .permission, signal: signal),
                                             activity: .waitingPermission, pending: bash),
                            phase: L10n.waitingPermission, color: "orange"))
            rows.append(Row(name: "held message/\(signal)",
                            session: session(state: .waitingForUser, wait: SessionWait(kind: .permission, signal: signal),
                                             holding: true),
                            phase: L10n.waitingPermission, color: "orange"))
            for reason in SessionBlockReason.knownCases {
                // Every reason the schema lists has its words here.
                let phase = SessionBlockShown(rawValue: reason.rawValue)
                    .map { L10n.sessionBlockedWithReason(reason: $0.text) } ?? "no words for \(reason)"
                rows.append(Row(name: "blocked \(reason)/\(signal)",
                                session: session(state: .waitingForUser,
                                                 wait: SessionWait(kind: .blocked, signal: signal, reason: reason)),
                                phase: phase, color: "orange"))
            }
            rows.append(Row(name: "blocked without reason/\(signal)",
                            session: session(state: .waitingForUser, wait: SessionWait(kind: .blocked, signal: signal)),
                            phase: L10n.sessionBlocked, color: "orange"))
            rows.append(Row(name: "blocked unknown reason/\(signal)",
                            session: session(state: .waitingForUser,
                                             wait: SessionWait(kind: .blocked, signal: signal, reason: .unknown("quota_v2"))),
                            phase: L10n.sessionBlocked, color: "orange"))
            rows.append(Row(name: "unknown kind/\(signal)",
                            session: session(state: .waitingForUser,
                                             wait: SessionWait(kind: .unknown("elicitation"), signal: signal)),
                            phase: L10n.waitingForUser, color: "orange"))
        }
        rows.append(Row(name: "unknown signal",
                        session: session(state: .waitingForUser, wait: SessionWait(kind: .blocked, signal: .unknown("osc")),
                                         activity: .waitingDialog),
                        phase: L10n.sessionBlocked, color: "orange"))
        rows.append(Row(name: "waiting with no waiting_for",
                        session: session(state: .waitingForUser),
                        phase: L10n.waitingForUser, color: "orange"))
        // A stopped session with Claude Code's folder trust open.
        rows.append(Row(name: "stopped with folder trust",
                        session: session(state: .waitingForUser, wait: SessionWait(kind: .blocked, signal: .protocol),
                                         status: .stopped, activity: .waitingFolderTrust),
                        phase: L10n.sessionBlocked, color: "orange"))
        rows.append(Row(name: "compacting", session: session(state: .compacting, activity: .compacting),
                        phase: L10n.compactingContext, color: "purple"))
        rows.append(Row(name: "starting", session: session(state: .starting, status: .starting),
                        phase: L10n.startingSession, color: "blue"))
        rows.append(Row(name: "working", session: session(state: .working, activity: .working, origin: .user),
                        phase: L10n.processing, color: "blue"))
        rows.append(Row(name: "working in background",
                        session: session(state: .working, activity: .working, origin: .background),
                        phase: L10n.workingInBackground, color: "blue"))
        rows.append(Row(name: "idle", session: session(state: .idle), phase: L10n.ready, color: "green"))
        // The turn is over and the agent's work in the background goes on: the working dot.
        rows.append(Row(name: "waiting for background work", session: session(state: .waitingForBackground),
                        phase: L10n.waitingForBackgroundWork, color: "blue"))
        rows.append(Row(name: "idle with subagents", session: session(state: .idle, subagents: ["a1"]),
                        phase: L10n.subagentsWorking, color: "blue"))
        rows.append(Row(name: "stopped", session: session(state: .stopped, status: .stopped),
                        phase: L10n.sessionPhaseStopped, color: "gray"))
        // No `state`: the reading of `activity` and its flags.
        rows.append(Row(name: "no state, permission",
                        session: session(state: nil, activity: .waitingPermission, pending: bash),
                        phase: L10n.waitingPermission, color: "orange"))
        rows.append(Row(name: "no state, question",
                        session: session(state: nil, activity: .waitingPermission, pending: question),
                        phase: L10n.waitingPermission, color: "orange"))
        rows.append(Row(name: "no state, held message", session: session(state: nil, holding: true),
                        phase: L10n.peerMessageHeld, color: "orange"))
        rows.append(Row(name: "no state, folder trust", session: session(state: nil, activity: .waitingFolderTrust),
                        phase: L10n.folderTrustPending, color: "orange"))
        rows.append(Row(name: "no state, working", session: session(state: nil, activity: .working, origin: .user),
                        phase: L10n.processing, color: "blue"))
        rows.append(Row(name: "no state, idle", session: session(state: nil), phase: L10n.ready, color: "green"))
        // A newer engine's state falls back to `activity`.
        rows.append(Row(name: "unknown state", session: session(state: .unknown("paused"), activity: .working, origin: .user),
                        phase: L10n.processing, color: "blue"))
        return rows
    }()

    @Test("Only a stopped credential block offers to restart the agent")
    func signInRequired() {
        let wait = SessionWait(kind: .blocked, signal: .engine, reason: .credentials)
        var stopped = Self.snapshot(Self.session(state: .starting, status: .starting))
        stopped.applyTurnState(engine: Self.session(state: .waitingForUser, wait: wait, status: .stopped))
        #expect(stopped.needsAgentSignIn)
        #expect(!Self.snapshot(Self.session(state: .waitingForUser, wait: wait)).needsAgentSignIn)
        stopped.applyTurnState(engine: Self.session(state: .starting, status: .starting))
        #expect(!stopped.needsAgentSignIn)
    }

    @Test("Phase text and colour for every state", arguments: rows)
    func shownState(_ row: Row) {
        let snapshot = Self.snapshot(row.session)
        #expect(snapshot.phaseText == row.phase, "\(row.name)")
        #expect(snapshot.statusColorName == row.color, "\(row.name)")
        let observed = ObservedSession(id: snapshot.id)
        observed.sync(from: snapshot)
        #expect(observed.phaseText == row.phase, "\(row.name)")
        #expect(observed.statusColorName == row.color, "\(row.name)")
    }

    @Test("A block's reason reads the same in the list and in the chat, in Spanish and in English")
    func blockReasonsInBothLanguages() throws {
        let bundles = try ["es", "en"].map { language in
            try #require(Bundle.main.path(forResource: language, ofType: "lproj").flatMap(Bundle.init(path:)), "\(language)")
        }
        let keys = ["session_blocked", "session_blocked_with_reason", "session_blocked_retry"]
            + SessionBlockShown.allCases.map { "block_reason_\($0.rawValue)" }
        for key in keys {
            let texts = bundles.map { $0.localizedString(forKey: key, value: "\u{1}", table: nil) }
            #expect(!texts.contains("\u{1}"), "\(key) missing")
            #expect(!texts.contains(key), "\(key) missing")
            #expect(texts.allSatisfy { !$0.isEmpty }, "\(key)")
        }
        // The schema's reasons and this app's are the same set.
        #expect(Set(SessionBlockShown.allCases.map(\.rawValue)) == Set(SessionBlockReason.knownCases.map(\.rawValue)))
        let reasons = SessionBlockShown.allCases.map(\.text)
        #expect(Set(reasons).count == reasons.count, "two reasons read the same")

        // The session list reads the snapshot and the chat's status bar the observed session:
        // one text.
        let session = Self.session(state: .waitingForUser,
                                   wait: SessionWait(kind: .blocked, signal: .engine, reason: .usageLimit))
        let snapshot = Self.snapshot(session)
        let observed = ObservedSession(id: snapshot.id)
        observed.sync(from: snapshot)
        let expected = L10n.sessionBlockedWithReason(reason: L10n.blockReasonUsageLimit)
        #expect(snapshot.phaseText == expected)
        #expect(observed.phaseText == expected)
        // The summary the iPad's list reads keeps the wait.
        #expect(SessionSummary(snapshot: snapshot).engineWait == snapshot.engineWait)
    }

    @Test("A block with retry_at says when the agent can be used again")
    func blockRetryAt() throws {
        let retry = Date().addingTimeInterval(3_600)
        let millis = Int64(retry.timeIntervalSince1970 * 1000)
        let snapshot = Self.snapshot(Self.session(state: .waitingForUser,
                                                  wait: SessionWait(kind: .blocked, signal: .engine,
                                                                    reason: .usageLimit, retryAt: millis)))
        guard case .waiting(.blocked(let reason, let retryAt))? = snapshot.engineState else {
            Issue.record("not a block: \(String(describing: snapshot.engineState))")
            return
        }
        #expect(reason == .usageLimit)
        let at = try #require(retryAt)
        #expect(abs(at.timeIntervalSince(retry)) < 0.01)
        let blocked = L10n.sessionBlockedWithReason(reason: L10n.blockReasonUsageLimit)
        let time = Calendar.current.isDateInToday(retry)
            ? retry.formatted(.dateTime.hour().minute())
            : retry.formatted(.dateTime.weekday(.abbreviated).day().hour().minute())
        #expect(snapshot.phaseText == L10n.sessionBlockedRetry(blocked: blocked, time: time))
        #expect(snapshot.phaseText.contains(time))
        // Another day reads with its day.
        let later = Date().addingTimeInterval(3 * 86_400)
        #expect(SessionWaitShown.blockedText(reason: nil, retryAt: later)
                == L10n.sessionBlockedRetry(blocked: L10n.sessionBlocked, time: later.formatted(.dateTime.weekday(.abbreviated).day().hour().minute())))
        // Without a reason it still says when.
        #expect(SessionWaitShown.blockedText(reason: nil, retryAt: nil) == L10n.sessionBlocked)
    }

    @Test("orbit docs' question never reads as a permission")
    func orbitIsAQuestion() {
        for signal: WaitSignal in [.hook, .protocol] {
            let snapshot = Self.snapshot(Self.session(state: .waitingForUser,
                                                      wait: SessionWait(kind: .question, signal: signal),
                                                      activity: .waitingPermission, pending: Self.question))
            #expect(snapshot.phaseText != L10n.waitingPermission)
            #expect(snapshot.engineState == .waiting(.question))
        }
    }

    @Test("A question Koe has first is held for Koe until it is handed to the user")
    func koeQuestionLeftOutOfNeedsYou() {
        func routed(_ route: QuestionRoute?, engineState: SessionState?) -> KoeWire.Session {
            let pending = PendingPermission(
                requestID: "r-tu-q", toolUseID: "tu-q", tool: "AskUserQuestion", message: Self.permissionText, allowAlways: false,
                question: Question(questions: [QuestionItem(question: "¿Sigo?", options: [QuestionOption(label: "Sí")])],
                                   currentIndex: 0, answers: []),
                route: route, routedAt: route == nil ? nil : 1_000,
                koeNote: route == .user ? "Sí: los datos de staging son anónimos" : nil)
            return Self.session(state: engineState,
                                wait: engineState == nil ? nil : SessionWait(kind: .question, signal: .hook),
                                activity: .waitingPermission, pending: pending, waitingSince: 1_000)
        }
        // The engine's state and `activity` alone read alike.
        for engineState: SessionState? in [.waitingForUser, nil] {
            let held = Self.snapshot(routed(.koe, engineState: engineState))
            #expect(held.pendingRequestRouting.isHeldForKoe)
            // The row and the chat still show the wait.
            #expect(held.statusColorName == "orange")

            var handedOn = held
            handedOn.apply(engine: routed(.user, engineState: engineState))
            #expect(!handedOn.pendingRequestRouting.isHeldForKoe)

            // An unknown route is the user's.
            #expect(!Self.snapshot(routed(.unknown("team"), engineState: engineState)).pendingRequestRouting.isHeldForKoe)
        }
    }

    @Test("The Mac's open sessions read the same state through applyTurnState")
    func openSessionPath() {
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.applyTurnState(engine: Self.session(state: .waitingForUser,
                                                     wait: SessionWait(kind: .question, signal: .hook),
                                                     activity: .waitingPermission, pending: Self.question,
                                                     waitingSince: 1_700_000_000_000, queued: 4))
        #expect(snapshot.engineState == .waiting(.question))
        #expect(snapshot.waitingSince == Date(timeIntervalSince1970: 1_700_000_000))
        #expect(snapshot.queuedMessages == 4)
        snapshot.applyTurnState(engine: Self.session(state: .working, activity: .working))
        #expect(snapshot.engineState == .working)
        #expect(snapshot.waitingSince == nil)
        #expect(snapshot.queuedMessages == 0)
    }

    @Test("session.patch applies and unsets the new fields")
    func patchAppliesAndUnsets() {
        let base = Self.session(state: .working, activity: .working)
        let waiting = EngineSessionPatch.apply(
            SessionPatch(sessionID: base.id, rev: 2, changes: SessionChanges(
                state: .waitingForUser, waitingFor: SessionWait(kind: .question, signal: .hook),
                waitingSince: 5_000, queuedMessages: 3)),
            to: base)
        #expect(waiting.state == .waitingForUser)
        #expect(waiting.waitingFor == SessionWait(kind: .question, signal: .hook))
        #expect(waiting.waitingSince == 5_000)
        #expect(waiting.queuedMessages == 3)
        let cleared = EngineSessionPatch.apply(
            SessionPatch(sessionID: base.id, rev: 3, changes: SessionChanges(state: .working),
                         unset: ["waiting_for", "waiting_since", "queued_messages"]),
            to: waiting)
        #expect(cleared.state == .working)
        #expect(cleared.waitingFor == nil)
        #expect(cleared.waitingSince == nil)
        #expect(cleared.queuedMessages == nil)
        let gone = EngineSessionPatch.apply(SessionPatch(sessionID: base.id, rev: 4, changes: SessionChanges(), unset: ["state"]),
                                            to: cleared)
        #expect(gone.state == nil)
    }
}
