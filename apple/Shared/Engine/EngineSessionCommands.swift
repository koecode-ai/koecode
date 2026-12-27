// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// KoeWire commands for one session, built by `HostSessionFeed`.
/// Each command first tells the session's translator what the app did — a
/// prompt it already shows, a permission it answered — and then gives the rpc to run, so a
/// caller cannot send one without the other. What each app shows around it (a «sending» row,
/// a status line, a card opened again) stays with the caller.
struct EngineSessionCommands {
    /// The session's id in the engine (lower case).
    let sessionID: String

    init(sessionId: UUID) {
        sessionID = EngineID.wire(sessionId)
    }

    /// One rpc ready to go; the translator already knows about it.
    struct Call: Sendable {
        fileprivate let perform: @Sendable (EngineClient) async throws -> Void

        func run(on client: EngineClient) async throws {
            try await perform(client)
        }
    }

    /// `session.send` uses the chat row’s id. A dictated prompt carries `voice.language`,
    /// and `images` go with it (`PromptImageEncoding`).
    func send(_ text: String, messageId: String, voiceLanguage: String?,
              images: [PromptImage] = [], translator: inout EngineSessionTranslator) -> Call {
        translator.noteSent(engineMessageId: messageId, appMessageId: messageId)
        let params = SessionSendParams(sessionID: sessionID, messageID: messageId, text: text,
                                       voice: voiceLanguage.map { VoiceOptions(language: $0) },
                                       images: images.isEmpty ? nil : images)
        return Call { _ = try await $0.call(RPCMethods.SessionSend.self, params) }
    }

    /// `permission.answer` for the request `requestId`. `optionId`, a card's option (`PermissionCard`), goes with
    /// the decision.
    func answerPermission(_ response: AgentPermissionResponse, optionId: String? = nil, requestId: String,
                          translator: inout EngineSessionTranslator) -> Call {
        let decision: PermissionAnswerParamsDecision
        switch response {
        case .allow: decision = .allow
        case .allowAlways: decision = .allowAlways
        case .deny: decision = .deny
        }
        translator.noteAnsweredLocally(requestId)
        let params = PermissionAnswerParams(sessionID: sessionID, requestID: requestId, decision: decision,
                                            optionID: optionId)
        return Call { _ = try await $0.call(RPCMethods.PermissionAnswer.self, params) }
    }

    /// `question.answer` for one part of the open question `requestId`. After the last part the engine
    /// closes the question itself, so the app counts it as answered: no `permission.answer`
    /// follows (it would be a `conflict`).
    func answerQuestion(requestId: String, questionIndex: Int, optionIndex: Int,
                        translator: inout EngineSessionTranslator) -> Call {
        if let question = translator.session?.pendingPermission?.question,
           questionIndex >= question.questions.count - 1 {
            translator.noteAnsweredLocally(requestId)
        }
        let params = QuestionAnswerParams(sessionID: sessionID, requestID: requestId, questionIndex: Int64(questionIndex),
                                          optionIndex: Int64(optionIndex))
        return Call { _ = try await $0.call(RPCMethods.QuestionAnswer.self, params) }
    }

    /// `session.cancel`: the agent's turn stops; nothing is typed.
    var cancel: Call {
        let params = SessionCancelParams(sessionID: sessionID)
        return Call { _ = try await $0.call(RPCMethods.SessionCancel.self, params) }
    }

    /// `session.voice_exchange`: this device is (or no longer is) talking with the session by
    /// voice; while it is, the engine holds Koe's notices (`VoiceExchangeReporter`).
    func voiceExchange(active: Bool) -> Call {
        let params = SessionVoiceExchangeParams(sessionID: sessionID, active: active)
        return Call { _ = try await $0.call(RPCMethods.SessionVoiceExchange.self, params) }
    }

    /// `session.start`: the engine resumes the session's last agent session when it can.
    var start: Call {
        let params = SessionStartParams(sessionID: sessionID)
        return Call { _ = try await $0.call(RPCMethods.SessionStart.self, params) }
    }

    var close: Call {
        let params = SessionCloseParams(sessionID: sessionID)
        return Call { _ = try await $0.call(RPCMethods.SessionClose.self, params) }
    }

    /// `session.clear`: the engine starts a new agent session; its id comes in a `session.patch`.
    var clear: Call {
        let params = SessionClearParams(sessionID: sessionID)
        return Call { _ = try await $0.call(RPCMethods.SessionClear.self, params) }
    }

    /// `session.delete`: the engine removes the session and its data; the app deletes nothing.
    var delete: Call {
        let params = SessionDeleteParams(sessionID: sessionID)
        return Call { _ = try await $0.call(RPCMethods.SessionDelete.self, params) }
    }

    func rename(_ name: String) -> Call {
        let params = SessionRenameParams(sessionID: sessionID, name: name)
        return Call { _ = try await $0.call(RPCMethods.SessionRename.self, params) }
    }

    /// `session.move`: to a project of the session's engine, or to none. The row follows the
    /// `session.patch` that confirms it. Only on an engine that announces `session_move`.
    func move(to projectId: UUID?) -> Call {
        let params = SessionMoveParams(sessionID: sessionID, projectID: projectId.map(EngineID.wire))
        return Call { _ = try await $0.call(RPCMethods.SessionMove.self, params) }
    }

    /// `session.set_koe_footprint`: the user gives the session to Koe (`koe` true) or takes it.
    /// The app changes nothing itself: the fox follows the `session.patch` that confirms it.
    func setKoeFootprint(koe: Bool) -> Call {
        let params = SessionSetKoeFootprintParams(sessionID: sessionID, koe: koe)
        return Call { _ = try await $0.call(RPCMethods.SessionSetKoeFootprint.self, params) }
    }

    /// «Approve the plan and go on»: `session.set_permission_mode` out of `plan` with
    /// `continue`, so the engine tells the agent to implement the plan in the same
    /// conversation. `agentDefault` is the agent's default mode (`PlanApproval.mode`).
    func approvePlan(agentDefault: KoeWire.PermissionMode?) -> Call {
        let params = SessionSetPermissionModeParams(sessionID: sessionID,
                                                    permissionMode: PlanApproval.mode(agentDefault: agentDefault),
                                                    continue: true)
        return Call { _ = try await $0.call(RPCMethods.SessionSetPermissionMode.self, params) }
    }

    // MARK: Rules both apps follow

    /// The engine wants a lower-case UUID: the app's id when it is one, a new one otherwise. A
    /// resend with the same `appMessageId` gives the same `message_id`, which the engine takes once.
    nonisolated static func messageId(for appMessageId: String?) -> String {
        EngineID.wire(appMessageId.flatMap(EngineID.app) ?? UUID())
    }

    nonisolated static func response(granted: Bool, always: Bool) -> AgentPermissionResponse {
        !granted ? .deny : (always ? .allowAlways : .allow)
    }

    /// Accepting a question sends nothing: the engine closes it after its last
    /// `question.answer`, and an `allow` then would be a `conflict`. Rejecting it is `deny`.
    static func sendsNothing(granted: Bool, tool: String?, question: AskUserQuestionData?) -> Bool {
        granted && isQuestionPrompt(tool: tool, question: question)
    }

    /// Whether the pending prompt is a question (`AskUserQuestion`) rather than a permission.
    nonisolated static func isQuestionPrompt(tool: String?, question: AskUserQuestionData?) -> Bool {
        question != nil || tool == "AskUserQuestion"
    }
}

/// What `session.create` says about the agent: the catalogue's id and provider untouched.
/// It names no permission mode: the engine applies the one saved for the agent.
struct EngineSessionCreate: Equatable {
    private let kind: SessionKind
    var provider: AgentProvider?
    var agent: String?
    /// The model «New session» chose, always of the agent it goes with; nil is the one the
    /// engine gives the session: its project's, else the agent's.
    var model: String?

    init(kind: SessionKind, agent choice: AgentChoice?, model: String? = nil) {
        self.kind = kind
        // A shell, or the engine's default agent.
        guard kind == .agent, let choice else { return }
        provider = choice.provider
        agent = choice.id
        self.model = model
    }

    @MainActor
    func create(on client: EngineClient, id: UUID = UUID(), projectId: UUID, name: String?,
                cwd: String? = nil) async throws -> KoeWire.Session {
        let result = try await client.call(RPCMethods.SessionCreate.self, .init(
            id: EngineID.wire(id), projectID: EngineID.wire(projectId), name: name, kind: kind, cwd: cwd,
            provider: provider, model: model, agent: agent))
        return result.session
    }

    /// The same session as `project.create`'s `main_session`, for a project «New session»
    /// makes with it: the agent and the model as `session.create` gets them, no permission mode
    /// (the engine keeps the agent's), and started by the engine once made. `name` only when one was typed
    /// (absent: the project's); `cwd` only for a folder other than the root.
    func mainSession(name: String?, cwd: String?) -> ProjectMainSession {
        ProjectMainSession(name: name?.trimmedNonBlank, provider: provider, agent: agent, model: model, cwd: cwd, start: true)
    }
}

extension ProjectMainSession {
    /// «New project» from the sidebar (the Mac's local and remote engines; the desktop's
    /// `createProject` sends the same): the engine's main session, at the root, named after the
    /// project and on the project's agent, else the default one of sessions, started so that it opens running.
    static let newProject = ProjectMainSession(start: true)
}

/// «Approve the plan and go on», the way out of plan mode for the agents that switch modes
/// while open (Codex, OpenCode, the ACP agents with modes). Claude Code keeps its own
/// ExitPlanMode approval, and Koe's session never shows the card.
nonisolated enum PlanApproval {
    /// The mode the approval asks for: the agent's default, or `default` when that is `plan`
    /// itself (or unknown), so the approval always leaves plan mode.
    static func mode(agentDefault: KoeWire.PermissionMode?) -> KoeWire.PermissionMode {
        guard let agentDefault, agentDefault != .plan else { return .default }
        return agentDefault
    }

    /// The agent's default mode as the engine's catalogue gives it (its user setting, else the
    /// agent's own); nil when the catalogue does not list the agent.
    static func agentDefault(of agent: SessionAgent, in catalog: EngineAgentCatalogList) -> KoeWire.PermissionMode? {
        guard let provider = agent.provider else { return nil }
        let id = provider.catalogId(agent: agent.catalogId)
        return catalog.agents.first { $0.id == id }?.defaultPermissionMode
    }
}

nonisolated extension SessionSnapshot {
    /// Whether the chat offers «Approve the plan and go on»: the session runs in `plan`, its
    /// agent switches modes while open, and it is quiet after answering. Anything the engine
    /// would refuse as busy (a turn, a permission or question, compacting, starting) hides it,
    /// and it shows again when the session is quiet. Never for Claude Code nor Koe, whatever
    /// the engine announces.
    var offersPlanApproval: Bool {
        guard permissionMode == KoeWire.PermissionMode.plan.rawValue,
              !isOrchestrator, !agent.isClaudeCode, agent.switchesPermissionMode else { return false }
        return isSessionReady && !isSessionStarting && !isClosing && !isProcessing && !isCompacting
            && !isWaitingPermission && !isBackgroundTurn
    }
}

/// What a session's menu (its row's and its chat's, on every platform) offers about Koe's
/// footprint: «Koe, look after it» on a session without it, «I'll look after it» on one with it.
nonisolated enum KoeFootprintAction: Equatable, Sendable {
    case give
    case take

    /// nil for Koe itself and for a session that is not running (the engine refuses both).
    init?(isOrchestrator: Bool, isRunning: Bool, hasFootprint: Bool) {
        guard isRunning, !isOrchestrator else { return nil }
        self = hasFootprint ? .take : .give
    }

    /// What `session.set_koe_footprint` asks for: true gives the session to Koe.
    var givesToKoe: Bool { self == .give }

    var title: String {
        switch self {
        case .give: return L10n.koeFootprintGive
        case .take: return L10n.koeFootprintTake
        }
    }

    var systemImage: String {
        switch self {
        case .give: return "pawprint"
        case .take: return "person.crop.circle"
        }
    }
}

/// A session or project action the engine refused or never got, as an alert shows it (the
/// Mac's main window, the iPhone's and iPad's session lists): what failed, and why.
struct SessionActionFailure: Identifiable, Equatable {
    let id = UUID()
    let title: String
    let message: String

    init(title: String, message: String) {
        self.title = title
        self.message = message
    }

    init(title: String, error: Error) {
        self.init(title: title, message: Self.reason(for: error))
    }

    /// The engine's own text when it gave one (its detail, already localized by the engine's
    /// texts), otherwise what the app knows about the failure.
    static func reason(for error: Error) -> String {
        switch error as? EngineRPCError {
        case .notConnected?, .connectionLost?, .notAuthenticated?, .timedOut?:
            return L10n.engineNotConnectedReason
        case .engine(let rpcError)?:
            let detail = rpcError.detail.map { EngineText.display($0) } ?? ""
            return detail.isEmpty ? rpcError.message : detail
        default:
            return error.localizedDescription
        }
    }
}
