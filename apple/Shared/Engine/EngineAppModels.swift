// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

// The engine's KoeWire records as the models the app's views already read: a `Session` as the
// `SessionSnapshot` of `AppState.sessions`, a `Project` as the `ProjectSummary` of
// `AppState.projects`. One place for every client of an engine: the iPhone's `HostConnection`
// takes the whole session, the Mac's open sessions their turn state (`applyTurnState`); the
// pending permission goes through the same `EngineSessionTranslator` rules.

extension KoeWire.Session {
    /// The agent's process is there, so its terminal can be shown. It also is while the session
    /// starts: the agent may be asking something there that the user has to answer first.
    var isRunning: Bool { status != .stopped }
}

extension SessionSnapshot {
    /// The app's id of an engine session: the engine sends lower-case UUIDs, the app keys by
    /// `UUID`, so an id that goes and comes back names the same session whatever its case.
    static func appID(_ engineSession: KoeWire.Session) -> UUID? {
        EngineID.app(engineSession.id)
    }

    /// Everything the engine says about the session, over what only the app keeps (its chat,
    /// the voice's choices, the «finished while away» bell).
    mutating func apply(engine session: KoeWire.Session) {
        applyListing(engine: session)

        applyTurnState(engine: session)
        let running = session.status == .running
        isAwaitingFolderTrust = running && session.activity == .waitingFolderTrust
        setEngineTurn(background: EngineSessionTranslator.isBackgroundTurn(session))
        activeSubagentIds = running ? session.activeSubagentIDs : []
        isHoldingPeerMessage = session.holdingPeerMessage

        let permission = (running ? session.pendingPermission : nil).map(EngineSessionTranslator.permissionInfo)
        pendingPermissionAllowAlways = permission?.allowAlways ?? true
        pendingPermissionOptions = permission?.options
        pendingAskUserQuestion = permission?.askUserQuestion

        webViewURL = session.webView.flatMap { URL(string: $0.url) }
        webViewTitle = session.webView?.title
        webViewPresentation = session.webView?.presentation
        applyParity(engine: session)
    }

    /// The session's permission mode and token use.
    mutating func applyParity(engine session: KoeWire.Session) {
        permissionMode = session.permissionMode?.rawValue
        tokenUsage = session.usage.map { SessionTokenUsage(engine: $0) }
    }

    /// The state of the session's turn as the engine publishes it: starting, ready, working,
    /// compacting, the tool in course and the pending permission. Every client takes it from
    /// here, so the app never derives it a second way. `permissionAnsweredLocally`: the user
    /// already answered the pending prompt here and the engine has not cleared it yet, so the
    /// card does not open again.
    mutating func applyTurnState(engine session: KoeWire.Session, permissionAnsweredLocally: Bool = false) {
        // An open chat also receives this update when startup fails before the first turn.
        isRunning = session.isRunning
        let running = session.status == .running
        let activity: SessionActivity = running ? session.activity : .idle
        isSessionStarting = session.status == .starting
        isSessionReady = running && activity != .waitingFolderTrust
        isCompacting = activity == .compacting
        isProcessing = activity == .working || activity == .compacting
            || activity == .waitingPermission || activity == .waitingDialog
        currentToolName = running ? session.currentTool : nil

        let pending = permissionAnsweredLocally ? nil : (running ? session.pendingPermission : nil)
        let permission = pending.map(EngineSessionTranslator.permissionInfo)
        isWaitingPermission = permission != nil
        pendingPermissionTool = permission?.tool
        pendingPermissionRequestId = permission?.requestId
        pendingPermissionToolUseId = permission?.toolUseId
        pendingPermissionMessage = permission?.message
        pendingPermissionDetail = permission?.detail
        pendingRequestRouting = permission.map(PendingRequestRouting.init) ?? PendingRequestRouting()

        engineState = Self.engineState(of: session)
        waitingSince = session.state == .waitingForUser
            ? session.waitingSince.map { Date(timeIntervalSince1970: Double($0) / 1000) } : nil
        queuedMessages = session.queuedMessages.map { Int(clamping: max(0, $0)) } ?? 0
        applyKoeFootprint(engine: session)
        applyAgentTerminal(engine: session)
    }

    /// The one place that reads the engine's classifier (`Session.state`, `waiting_for`): every
    /// list, status bar and «Needs you» row of every client goes through it. Nil for
    /// a state this app does not know, when the app reads `activity`; never worked out from screen or transcript text.
    nonisolated static func engineState(of session: KoeWire.Session) -> SessionEngineState? {
        switch session.state {
        case nil, .unknown?: return nil
        case .stopped?: return .stopped
        case .starting?: return .starting
        case .idle?: return .idle
        case .working?: return .working
        case .compacting?: return .compacting
        case .waitingForBackground?: return .waitingForBackground
        case .waitingForUser?: return .waiting(shownWait(session))
        }
    }

    private nonisolated static func shownWait(_ session: KoeWire.Session) -> SessionWaitShown {
        guard let wait = session.waitingFor else { return .other }
        switch wait.kind {
        case .question: return .question
        case .permission: return .permission
        case .blocked:
            // A reason this app does not know reads as a block without reason.
            let reason = wait.reason.flatMap { SessionBlockShown(rawValue: $0.rawValue) }
            let retryAt = wait.retryAt.map { Date(timeIntervalSince1970: Double($0) / 1000) }
            return .blocked(reason: reason, retryAt: retryAt)
        default: return .other
        }
    }

    /// A new snapshot of an engine session; nil when its id is not a UUID.
    init?(engine session: KoeWire.Session) {
        guard let id = Self.appID(session) else { return nil }
        self.init(id: id)
        apply(engine: session)
    }

    /// What a session list shows of an engine session: its name, folder, kind, project, area,
    /// role, place and agent session, without its live state. The Mac's sidebar keeps these
    /// (its live state comes from the session's own provider); the iPhone takes them with the
    /// rest in `apply(engine:)`.
    mutating func applyListing(engine session: KoeWire.Session) {
        name = session.name
        path = session.path
        fullPath = session.fullPath
        sessionType = session.kind == .shell ? "shell" : "agent"
        projectId = session.projectID.flatMap(EngineID.app)
        taskArea = TaskItem.normalizedArea(session.taskArea)
        isOrchestrator = session.isOrchestrator || session.role == .orchestrator
        sortOrder = Int(clamping: session.sortOrder)
        agentSessionId = session.agentSessionID
        applyAgent(engine: session)
        applyVoiceVocabulary(engine: session)
        applyKoeFootprint(engine: session)
        applyAgentTerminal(engine: session)
    }

    /// The device the agent's terminal is open on, as the engine says it: in the listing and in
    /// the turn state, as `applyKoeFootprint`.
    mutating func applyAgentTerminal(engine session: KoeWire.Session) {
        agentTerminalOpenOn = session.agentTerminalOpenOn
    }

    /// Whether Koe looks after the session: in the listing (the Mac's remote sidebars keep only
    /// that) and in the turn state (the Mac's own sessions take only that). `taken_by_user` and
    /// a value this app does not know read as no footprint.
    mutating func applyKoeFootprint(engine session: KoeWire.Session) {
        hasKoeFootprint = session.koeFootprint == .koe
    }

    /// The terms the engine gives for the session's speech recogniser, untouched; none before
    /// its first `session.patch` brings them.
    mutating func applyVoiceVocabulary(engine session: KoeWire.Session) {
        voiceTerms = session.voiceVocabulary?.terms ?? []
    }

    /// The session's agent: its provider (also one this app does not know), its catalogue id
    /// and what it supports (`SessionAgent`).
    mutating func applyAgent(engine session: KoeWire.Session) {
        agentProvider = session.provider?.rawValue
        agentCatalogId = session.agent
        agentCapabilities = session.providerCapabilities?.map(\.rawValue)
    }

    /// The listing of an engine session (`applyListing`); nil when its id is not a UUID.
    init?(listing session: KoeWire.Session) {
        guard let id = Self.appID(session) else { return nil }
        self.init(id: id)
        applyListing(engine: session)
    }
}

extension SessionTokenUsage {
    /// The engine's `SessionUsage`, keeping absent what the agent does not report. The
    /// deprecated `context_window`, `context_used_percent` and `context_zone` are not read: a
    /// share of the model's whole window says nothing of when the agent compacts.
    init(engine usage: KoeWire.SessionUsage) {
        self.init(inputTokens: usage.inputTokens, outputTokens: usage.outputTokens,
                  cacheReadTokens: usage.cacheReadTokens, cacheWriteTokens: usage.cacheWriteTokens,
                  model: usage.model, contextTokens: usage.contextTokens,
                  compactionWindowUsedPercent: usage.compactionWindowUsedPercent,
                  cost: usage.cost.map { Cost(amount: Double($0.amountMicros) / 1_000_000, unit: $0.unit) })
    }
}

extension ProjectSummary {
    /// The engine's project as the iPhone's list shows it. What the engine keeps elsewhere
    /// (processes, open plans) the registries add later.
    /// `picture` is the PNG of `project.image`, when the host has it (`project.image`).
    /// `sessionId` gives the app's id of the engine's main session, which differs from the
    /// engine's when the session takes an alias (`EngineSessionAliases`, every remote session
    /// on the Mac): with the engine's id the main session would match no session.
    init?(engine project: KoeWire.Project, picture: Data? = nil,
          sessionId: (String) -> UUID? = EngineID.app) {
        guard let id = EngineID.app(project.id) else { return nil }
        let change = project.contextUpdatedAt.map { ms in
            ProjectContextChange(date: Date(timeIntervalSince1970: Double(ms) / 1000),
                                 source: project.contextUpdatedBy.flatMap(ProjectContextChange.Source.init(rawValue:)),
                                 sessionName: project.contextUpdatedBySession)
        }
        self.init(id: id, name: project.name, color: project.color, icon: project.icon,
                  customIconData: picture ?? project.customIcon.flatMap { Data(base64Encoded: $0) },
                  rootDirectory: project.rootDirectory,
                  mainSessionId: project.mainSessionID.flatMap(sessionId),
                  agent: project.agent, model: project.model,
                  context: project.context, contextChange: change)
    }
}

/// What the user asked of an engine session, for the text a failure gets in the chat.
nonisolated enum EngineActionKind: Sendable {
    case prompt, permission, question, cancel
    /// `session.start`, asked by opening the agent's terminal of a stopped session.
    case start

    /// The text the chat shows for a failed rpc, or nil when there is nothing to tell. The
    /// engine answers `conflict` both for a session that is not running (a prompt, a cancel)
    /// and for an answer to a prompt that is no longer current, which is not the user's to fix.
    /// A prompt the engine took and its agent refused comes as the engine's own error item.
    static func message(for error: Error, kind: EngineActionKind) -> String? {
        switch error as? EngineRPCError {
        case .notConnected?, .connectionLost?, .notAuthenticated?, .timedOut?:
            return L10n.engineActionNotConnected
        case .engine(let rpcError)? where kind == .start:
            // The engine's reason (a folder that is gone, an agent that is not installed).
            let detail = rpcError.detail.map { EngineText.display($0) } ?? ""
            return L10n.engineActionStartFailed(reason: detail.isEmpty ? rpcError.message : detail)
        case .engine(let rpcError)?:
            switch rpcError.code {
            case .conflict:
                return kind == .prompt || kind == .cancel ? L10n.engineActionSessionNotRunning : nil
            case .unavailable, .notFound:
                return L10n.engineActionSessionNotRunning
            case .invalidParams where kind == .prompt:
                // The engine refused what went with the prompt (an image): its reason.
                return rpcError.detail.map { L10n.engineActionFailed(reason: EngineText.display($0)) }
            default:
                guard kind != .prompt else { return nil }
                let detail = rpcError.detail.map { EngineText.display($0) } ?? ""
                return L10n.engineActionFailed(reason: detail.isEmpty ? rpcError.message : detail)
            }
        default:
            return kind == .start ? L10n.engineActionStartFailed(reason: error.localizedDescription)
                : L10n.engineActionFailed(reason: error.localizedDescription)
        }
    }

    /// Whether a failed `session.start` says the session already runs (the engine's
    /// `conflict`: another device started it meanwhile), which is a start that worked.
    static func isAlreadyRunning(_ error: Error) -> Bool {
        guard case .engine(let rpcError)? = error as? EngineRPCError else { return false }
        return rpcError.code == .conflict
    }
}

/// The engine's projects, loaded with `project.list` and followed through `project.upsert` and
/// `project.removed` by `EngineMirrorLoop`, the «load and follow» loop of the Mac's project
/// data.
nonisolated struct EngineProjectList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.projectUpsert, .projectRemoved]

    private(set) var projects: [String: KoeWire.Project] = [:]

    init(projects: [KoeWire.Project] = []) {
        self.projects = Dictionary(projects.map { ($0.id.lowercased(), $0) },
                                   uniquingKeysWith: { $0.rev >= $1.rev ? $0 : $1 })
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineProjectList, events: AsyncStream<EngineEvent>) {
        let snapshot = try await client.loadAndFollow(RPCMethods.ProjectList.self, .init(), events: Self.eventTypes)
        return (EngineProjectList(projects: snapshot.result.projects), snapshot.events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        switch event.message {
        case .projectUpsert(let upsert):
            let key = upsert.project.id.lowercased()
            if let current = projects[key], current.rev > upsert.project.rev || current == upsert.project {
                return .unchanged
            }
            projects[key] = upsert.project
            return .changed
        case .projectRemoved(let removed):
            return projects.removeValue(forKey: removed.projectID.lowercased()) == nil ? .unchanged : .changed
        default:
            return .unchanged
        }
    }

    /// An rpc's answer with a project (`project.create`, `project.update`…), applied as its
    /// `project.upsert` will be, so the caller sees the change before the event arrives.
    mutating func adopt(_ project: KoeWire.Project) -> EngineMirrorOutcome {
        let key = project.id.lowercased()
        if let current = projects[key], current.rev >= project.rev { return .unchanged }
        projects[key] = project
        return .changed
    }

    mutating func remove(_ id: String) -> EngineMirrorOutcome {
        projects.removeValue(forKey: id.lowercased()) == nil ? .unchanged : .changed
    }

    /// In the user's order (`sort_order`); by name where the engine
    /// gives none.
    var sorted: [KoeWire.Project] {
        projects.values.sorted {
            ($0.sortOrder ?? .max, $0.name.localizedLowercase, $0.id) < ($1.sortOrder ?? .max, $1.name.localizedLowercase, $1.id)
        }
    }
}
