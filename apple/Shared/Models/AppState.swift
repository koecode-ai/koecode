// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Centralized application state - single source of truth.
// Uses @Observable (iOS 17+/macOS 14+) for efficient reactivity.
//
// ARCHITECTURE:
// =============
// AppState is the only place where mutable state is stored.
// Views observe AppState and send AppAction to the ActionDispatcher.
// The ActionDispatcher processes actions and updates AppState.
//
// Flow: Events → ActionDispatcher → AppState → UI

import Foundation
import SwiftUI
import Combine

// MARK: - AudioLevelState

/// The microphone's level, apart from AppState: it changes many times a second and only the
/// views with the level meter observe it.
@MainActor
@Observable
public final class AudioLevelState {
    /// From 0 to 1.
    public var level: Float = 0.0

    public static let shared = AudioLevelState()

    private init() {}
}

// MARK: - PermissionResponseSelection

/// The permission answer chosen by voice, shown in the card.
public enum PermissionResponseSelection: String, Codable, Sendable {
    case none
    case deny
    case allow
    case always
}

// MARK: - SessionSnapshot

/// The state of one session, a value so that two can be compared.
public struct SessionSnapshot: Equatable, Sendable, Identifiable, ProjectAssignable, SessionStatusFields, BelledSession {
    public let id: UUID
    public var agentSessionId: String?
    public var isProcessing: Bool = false
    public var isWaitingPermission: Bool = false
    public var isCompacting: Bool = false
    /// The turn in course was opened by the engine (`turn_origin: background`: a notice to
    /// Koe, a message Koe sent on its own, another session's message, a task notification), not by the user:
    /// no «processing», no stop button and no `session.cancel` for it.
    public private(set) var isBackgroundTurn: Bool = false
    /// A prompt of this app made the background turn the user's before the engine said so:
    /// the `background` the engine still shows does not take it back.
    private var userClaimedTurn: Bool = false
    public var isSessionReady: Bool = false
    public var isSessionStarting: Bool = false
    public var isSessionActive: Bool = false
    public var launchedFromRemote: Bool = false
    public var currentToolName: String?
    public var pendingPermissionTool: String?
    /// Which request the pending permission is (`request_id`): what its answer names.
    public var pendingPermissionRequestId: String?
    /// The call it asks for, when the engine names one.
    public var pendingPermissionToolUseId: String?
    public var pendingPermissionMessage: String?
    public var pendingPermissionDetail: PermissionInfo.Detail?
    public var pendingPermissionAllowAlways: Bool = true
    /// The pending request's options (`PermissionInfo.options`), the card's buttons
    /// (`PermissionCard`); nil with none pending and for a question.
    public var pendingPermissionOptions: [PermissionChoice]?
    public var pendingAskUserQuestion: AskUserQuestionData?

    var isQuestionPrompt: Bool {
        EngineSessionCommands.isQuestionPrompt(tool: pendingPermissionTool, question: pendingAskUserQuestion)
    }
    /// Who the engine gives the pending request to first, as `PermissionInfo` keeps it (route,
    /// when it was set, the question's id and Koe's note); all nil with no request pending.
    public var pendingRequestRouting = PendingRequestRouting()
    public var voiceSelectedPermissionResponse: PermissionResponseSelection = .none
    public var queuedPermissions: [PermissionInfo] = []

    /// Whether the tool call that ended is the one the pending permission asks for. By the call's id; by the
    /// tool's name only when the request has no id, since a parallel call may be of the same tool.
    func isPendingPermissionCall(tool: String, toolUseId: String?) -> Bool {
        isWaitingPermission && Self.isPermissionCall(
            pendingToolUseId: pendingPermissionToolUseId, pendingTool: pendingPermissionTool,
            toolUseId: toolUseId, tool: tool)
    }

    /// The rule of `isPendingPermissionCall`, for whoever keeps the pending permission elsewhere (`VoiceContext`).
    static func isPermissionCall(pendingToolUseId: String?, pendingTool: String?, toolUseId: String?, tool: String) -> Bool {
        if let pendingToolUseId { return pendingToolUseId == toolUseId }
        return pendingTool == tool
    }

    /// The permission `requestId` no longer waits, whoever answered it: the only way a permission closes. Returns
    /// the queued one that takes its place, which the caller opens. A request that is not the pending one only
    /// leaves the queue.
    mutating func closePermission(_ requestId: String) -> PermissionInfo? {
        guard isWaitingPermission, pendingPermissionRequestId == requestId else {
            queuedPermissions.removeAll { $0.requestId == requestId }
            return nil
        }
        isWaitingPermission = false
        pendingPermissionTool = nil
        pendingPermissionRequestId = nil
        pendingPermissionToolUseId = nil
        pendingPermissionMessage = nil
        pendingPermissionDetail = nil
        pendingPermissionAllowAlways = true
        pendingPermissionOptions = nil
        pendingRequestRouting = PendingRequestRouting()
        pendingAskUserQuestion = nil
        voiceSelectedPermissionResponse = .none
        return queuedPermissions.isEmpty ? nil : queuedPermissions.removeFirst()
    }
    /// A message from another session waits for approval in this session's terminal. Not a
    /// permission: the app cannot answer that dialog, it only sends the user there.
    public var isHoldingPeerMessage: Bool = false
    /// The starting CLI waits in its terminal for the user to trust the
    /// folder (a git repository opened for the first time). Like a held
    /// message, only the user answers it there; until then nothing typed
    /// reaches the agent.
    public var isAwaitingFolderTrust: Bool = false
    /// The session's state as its engine classifies it (`Session.state` and `waiting_for`);
    /// nil for a state this app does not know. Set only by `applyTurnState(engine:)`.
    public var engineState: SessionEngineState?
    /// Since when the session waits for the user, as its engine dates it (`waiting_since`), so
    /// every device shows the same time; nil when it does not wait or the engine gives none.
    public var waitingSince: Date?
    /// How many messages wait to reach the session (`queued_messages`); 0 when none.
    public var queuedMessages: Int = 0
    /// Koe looks after the session (`koe_footprint` is `koe`): its rows and its chat wear Koe's
    /// fox. Set only by `applyKoeFootprint(engine:)`.
    public var hasKoeFootprint: Bool = false
    /// The device the agent's terminal is open on (`Session.agent_terminal_open_on`); nil when
    /// it is open on no device. Set only by `applyAgentTerminal(engine:)`.
    public var agentTerminalOpenOn: String?
    /// This device as the session's engine names it where terminals are open
    /// (`welcome.terminal_device`), set by the host that brings the session; nil
    /// before its engine has welcomed this app.
    public var terminalDevice: String?
    public var activeSubagentIds: [String] = []
    public var hasActiveSubagents: Bool { !activeSubagentIds.isEmpty }

    // Web preview (MCP)
    public var webViewURL: URL?
    public var webViewTitle: String?
    /// Where the agent asked for the page: "fullscreen" (the default) or "split" (a second panel).
    /// The view reads it when `webViewURL` changes, to place the web view.
    public var webViewPresentation: String?

    public var messages: [ChatMessage] = []

    /// Shows «thinking» at the end of the chat. A flag and not a message, so `messages` only grows
    /// at its end: inserting real messages before a fake one makes the LazyVStack miscount heights
    /// and leaves blank space.
    public var isThinking: Bool = false

    /// The engine's word on the turn in course: background when the session works or compacts
    /// with `turn_origin: background`. The last value wins, except a `background` the user
    /// already claimed with a prompt of this app.
    public mutating func setEngineTurn(background: Bool) {
        if background {
            isBackgroundTurn = !userClaimedTurn
        } else {
            isBackgroundTurn = false
            userClaimedTurn = false
        }
    }

    /// A prompt this app sends inside a background turn makes the turn the user's at once.
    public mutating func claimTurnForUser() {
        guard isBackgroundTurn else { return }
        isBackgroundTurn = false
        userClaimedTurn = true
    }

    /// The last assistant message the user heard in this session, read aloud as it came or on
    /// coming back to the session.
    public var lastHeardAssistantMessageId: String?

    /// The agent finished while the user was not looking at this session, until it is opened: one
    /// of the reasons of its bell (`EngineWaitingBoard.bell`).
    public var agentFinishedWhileAway: Bool = false

    // Fields for the session lists
    public var name: String = ""
    public var path: String = ""
    /// The working directory's absolute path on the engine's computer; `path` has it shortened
    /// with ~, to show.
    public var fullPath: String = ""
    public var isRunning: Bool = false
    public var isClosing: Bool = false
    public var sessionType: String = "claude_code"
    /// The session's agent as the engine names it (`Session.provider`), kept as given even when
    /// this app does not know the value; nil for shell sessions. Read it through `agent`.
    public var agentProvider: String?
    /// The catalogue id of the session's agent (`Session.agent`; only `acp` sessions have one).
    public var agentCatalogId: String?
    /// What the session's agent supports (`Session.provider_capabilities`), as the engine gives
    /// them; nil when it gives none.
    public var agentCapabilities: [String]?
    /// The permission mode the session runs with (`Session.permission_mode`), as the engine
    /// names it; nil when the engine does not publish it.
    public var permissionMode: String?
    /// What the session's conversation consumed (`Session.usage`); nil while there is no data
    /// or the engine does not publish it.
    public var tokenUsage: SessionTokenUsage?
    /// The terms the speech recogniser is biased towards while the voice talks to this session
    /// (`Session.voice_vocabulary.terms`), as its engine gives them and in its order; empty when
    /// the engine gives none. Never computed here.
    public var voiceTerms: [String] = []
    public var projectId: UUID?
    /// Default task area of the session: its task list shows that area plus
    /// the general tasks of the project.
    public var taskArea: String?
    public var isOrchestrator: Bool = false
    public var sortOrder: Int = Int.max

    public init(id: UUID) {
        self.id = id
    }

    public init(id: UUID, name: String, path: String, isRunning: Bool, type: String, projectId: UUID?) {
        self.id = id
        self.name = name
        self.path = path
        self.isRunning = isRunning
        self.sessionType = type
        self.projectId = projectId
    }

    // `canSpeak`, `statusColorName` and `statusColor`
    // come from `SessionStatusFields` (shared with `ObservedSession`).
}

/// The color of a group of sessions (a project's dot): the most urgent of its sessions'
/// `statusColorName`.
public enum SessionStatusAggregator {
    public static func aggregate(colorNames: [String]) -> Color? {
        guard !colorNames.isEmpty else { return nil }
        let priority: [(String, Color)] = [
            ("red", .red), ("orange", .orange), ("purple", .purple),
            ("blue", .blue), ("green", .green)
        ]
        for (name, color) in priority where colorNames.contains(name) {
            return color
        }
        return .gray
    }
}

public extension AppState {
    /// The aggregated color of these sessions; nil when none has a snapshot.
    func aggregatedStatusColor(forSessions ids: [UUID]) -> Color? {
        SessionStatusAggregator.aggregate(colorNames: ids.compactMap { sessions[$0]?.statusColorName })
    }
}

// MARK: - AppState

/// The app's central state. Observed through @Observable: views use @Bindable or read it
/// directly, never with @ObservedObject.
@MainActor
@Observable
public final class AppState {
    /// Resolve labels against the engine that owns this session, even when another is focused.
    @ObservationIgnored var sessionCatalog: (UUID) -> EngineAgentCatalogList = { _ in .init() }

    // MARK: - Sessions

    /// Each session's state by id. Every assignment publishes, equal or not, and re-runs each view
    /// that reads it: write through `updateSession`/`upsertSession` and the message helpers, which
    /// skip writes that change nothing.
    public var sessions: [UUID: SessionSnapshot] = [:] {
        didSet {
            sortedSessionsCache = nil
            syncDerivedSessionState()
            syncActiveVoiceTerms()
        }
    }

    /// Per-session observable projections (see `ObservedSession`). Not observed
    /// itself: a view asks for its projection once and observes its
    /// properties, which `syncDerivedSessionState` refreshes after every
    /// mutation of `sessions`.
    @ObservationIgnored private var observedSessions: [UUID: ObservedSession] = [:]

    // The Mac builds its own sidebar index from the host listings in MacSidebarRows.
    #if os(iOS)
    /// Running sessions in display order, reassigned only when the set or
    /// the order changes: the iPhone pager reads this instead of
    /// `sortedSessions`, so chat events do not re-evaluate it.
    public private(set) var runningSessionIds: [UUID] = []

    /// `!sessions.isEmpty` without observing the whole dictionary.
    public private(set) var hasSessions = false
    /// A session other than Koe, which every engine has: what the screen with no session open
    /// asks (`NoSessionPlaceholder.hasSomethingToPick`), without observing the whole dictionary.
    public private(set) var hasSessionsBesideKoe = false

    /// Rows of the shared session list (iPad sidebar) in display order, reassigned only when a row
    /// changes, so the chat events of a session do not re-evaluate the whole sidebar.
    public private(set) var sessionListRows: [SessionSummary] = []

    /// Aggregated status dot per project (most urgent running session, see
    /// `SessionStatusAggregator`); no entry when nothing of the project runs.
    /// Memoized for the same reason as `sessionListRows`.
    public private(set) var projectStatusDots: [UUID: Color] = [:]
    #endif

    /// Observable projection of one session, created on demand. The
    /// snapshot is read from the macro's storage (`_sessions`), untracked:
    /// views call this in their body (the Mac window does it on every
    /// render), and a tracked read on first creation would make that body
    /// observe the whole dictionary until its next re-run.
    public func observedSession(for id: UUID) -> ObservedSession {
        if let existing = observedSessions[id] { return existing }
        let observed = ObservedSession(id: id)
        if let snapshot = _sessions[id] {
            observed.sync(from: snapshot)
        }
        observedSessions[id] = observed
        return observed
    }

    /// A host's connection changed: the Chat/Terminal choices of its sessions that the engine did
    /// not confirm went with it (`ObservedSession.endAgentTerminalChoice`).
    public func endAgentTerminalChoices(of ids: some Sequence<UUID>) {
        for id in ids { observedSessions[id]?.endAgentTerminalChoice() }
    }

    private func syncDerivedSessionState() {
        var removed: [UUID] = []
        for (id, observed) in observedSessions {
            if let snapshot = sessions[id] {
                observed.sync(from: snapshot)
            } else if observed.hasSnapshot {
                removed.append(id)
            }
        }
        for id in removed {
            observedSessions[id] = nil
        }
        #if os(iOS)
        syncSessionLists()
        #endif
    }

    #if os(iOS)
    private func syncSessionLists() {
        let sorted = sortedSessions
        let running = sorted.filter(\.isRunning).map(\.id)
        if running != runningSessionIds {
            runningSessionIds = running
        }
        if hasSessions != !sessions.isEmpty {
            hasSessions = !sessions.isEmpty
        }
        let besideKoe = NoSessionPlaceholder.hasSomethingToPick(sessions.values, projects: [])
        if hasSessionsBesideKoe != besideKoe {
            hasSessionsBesideKoe = besideKoe
        }
        let rows = sorted.map { SessionSummary(snapshot: $0) }
        if rows != sessionListRows {
            sessionListRows = rows
        }
        var colorNamesByProject: [UUID: [String]] = [:]
        for session in sorted where session.isRunning {
            guard let projectId = session.projectId else { continue }
            colorNamesByProject[projectId, default: []].append(session.statusColorName)
        }
        let dots = colorNamesByProject.compactMapValues { SessionStatusAggregator.aggregate(colorNames: $0) }
        if dots != projectStatusDots {
            projectStatusDots = dots
        }
    }
    #endif

    /// `sortedSessions` is read many times per render (once per project in the session lists, plus
    /// orphans and orchestrator lookups), so the sorted list is kept until `sessions` changes.
    @ObservationIgnored private var sortedSessionsCache: [SessionSnapshot]?

    /// The session on screen. Changing it calls `onActiveSessionChanged`.
    public var activeSessionId: UUID? {
        didSet {
            if oldValue != activeSessionId {
                if let newId = activeSessionId {
                    updateSession(newId) { $0.agentFinishedWhileAway = false }
                }
                onActiveSessionChanged?(oldValue, activeSessionId)
                syncActiveVoiceTerms()
            }
        }
    }

    /// The active session changed; the voice moves with it.
    @ObservationIgnored
    public var onActiveSessionChanged: ((_ oldSessionId: UUID?, _ newSessionId: UUID?) -> Void)?

    /// The engine's voice terms of the session the voice speaks to: the active one, whichever
    /// engine runs it (Koe's too). Empty with no active session or no vocabulary.
    public var activeVoiceTerms: [String] { activeSession?.voiceTerms ?? [] }

    /// Called with `activeVoiceTerms` each time they change: on a session switch and when the
    /// active session's engine sends a new vocabulary. The voice hands them to the capture.
    @ObservationIgnored
    public var onActiveVoiceTermsChanged: (([String]) -> Void)?

    /// The terms last handed to `onActiveVoiceTermsChanged`, so that the many writes to
    /// `sessions` that change no vocabulary call nothing.
    @ObservationIgnored private var notifiedVoiceTerms: [String] = []

    private func syncActiveVoiceTerms() {
        let terms = activeVoiceTerms
        guard terms != notifiedVoiceTerms else { return }
        notifiedVoiceTerms = terms
        onActiveVoiceTermsChanged?(terms)
    }

    /// The projects of every engine, in the engines' order.
    public var projects: [ProjectSummary] = []

    /// Whether Koe is paused, from the focused engine's `decision.list`; nil while the engine
    /// has not said.
    public var koePaused: Bool?

    /// The sessions of the engine are still loading (iOS).
    public var isLoadingSessions: Bool = false

    /// The connected Mac's session list arrived at least once (iOS). Until
    /// then an empty `sessions` means "not known yet", not "there are none",
    /// so the home waits (see `NoSessionPlaceholder`).
    public var hasSessionList = false

    /// Sessions whose chat history the iPhone/iPad asked the Mac for and is
    /// still waiting on, so the chat shows a progress indicator instead of an
    /// empty conversation (for iOS).
    public var historyLoadingSessionIds: Set<UUID> = []

    /// The last thing said in each listed session's chat (a prompt, an answer or a peer
    /// message), on one line: the iPhone's session rows show it under the name
    /// (`HostSessionFeed.list`). A session without one shows its folder.
    public var sessionLastMessages: [UUID: String] = [:]

    // MARK: - Several engines

    /// The engine each session and project came from, when the device works with several
    /// engines at once (iOS). Empty with a single engine that owns everything (the Mac).
    public private(set) var sessionEngines: [UUID: UUID] = [:]
    public private(set) var projectEngines: [UUID: UUID] = [:]

    /// The (engine, session) a session id refers to; nil when no engine claims it.
    public func sessionRef(_ sessionId: UUID) -> SessionRef? {
        sessionEngines[sessionId].map { SessionRef(engineId: $0, sessionId: sessionId) }
    }

    /// One engine's sessions as it has them now: its sessions that are gone leave, the others
    /// stay as they are. Two engines' sessions with the same UUID come with different app ids
    /// (`EngineSessionAliases`), so both show; an id that still clashes keeps its first engine
    /// rather than one engine overwriting another's session.
    public func mergeSessions(_ updated: [UUID: SessionSnapshot], from engineId: UUID) {
        var all = sessions
        var owners = sessionEngines
        for (id, owner) in owners where owner == engineId && updated[id] == nil {
            all[id] = nil
            owners[id] = nil
        }
        for (id, snapshot) in updated {
            if let owner = owners[id], owner != engineId { continue }
            // A session no engine claims is the Mac's own engine's (`MacOpenPanels` writes
            // it): another engine never replaces it, whatever id it sends.
            if owners[id] == nil, all[id] != nil { continue }
            all[id] = snapshot
            owners[id] = engineId
        }
        if owners != sessionEngines { sessionEngines = owners }
        if all != sessions { sessions = all }
    }

    /// One engine's projects, in its order, after those of the engines that came before.
    public func mergeProjects(_ updated: [ProjectSummary], from engineId: UUID) {
        var owners = projectEngines
        let others = projects.filter { owners[$0.id] != nil && owners[$0.id] != engineId }
        for (id, owner) in owners where owner == engineId { owners[id] = nil }
        var mine: [ProjectSummary] = []
        for project in updated where owners[project.id] == nil {
            owners[project.id] = engineId
            mine.append(project)
        }
        let merged = others + mine
        if owners != projectEngines { projectEngines = owners }
        if merged != projects { projects = merged }
    }

    /// Takes away everything one engine brought (it was forgotten): its sessions, their chat
    /// selection and its projects. The other engines' stay.
    public func removeEngine(_ engineId: UUID) {
        let ids = Set(sessionEngines.filter { $0.value == engineId }.keys)
        if let active = activeSessionId, ids.contains(active) { activeSessionId = nil }
        if !ids.isEmpty {
            sessions = sessions.filter { !ids.contains($0.key) }
            sessionEngines = sessionEngines.filter { $0.value != engineId }
            sessionLastMessages = sessionLastMessages.filter { !ids.contains($0.key) }
        }
        let projectIds = Set(projectEngines.filter { $0.value == engineId }.keys)
        if !projectIds.isEmpty {
            projects.removeAll { projectIds.contains($0.id) }
            projectEngines = projectEngines.filter { $0.value != engineId }
        }
    }

    /// Drops everything that came from the connected engines: sessions, messages and projects. The
    /// next engine's own fill the state again once it connects.
    public func resetForMacSwitch() {
        activeSessionId = nil
        sessions = [:]
        sessionLastMessages = [:]
        projects = []
        sessionEngines = [:]
        projectEngines = [:]
        forcedTerminalClose = nil
        pendingWebView = nil
        pendingLinkPreview = nil
        pendingFiles = nil
        isLoadingSessions = true
        hasSessionList = false
        historyLoadingSessionIds = []
        fsmDebugCaptureEnabled = false
        // The other engine's Koe; the new one sends its own on connect.
        koePaused = nil
    }

    // MARK: - Voice

    /// The voice FSM's state, the single source of truth for the voice.
    public var voiceFSMState: VoiceConversationState = .inactive {
        didSet {
            guard voiceFSMState != oldValue else { return }
            LiveTranscript.shared.follow(voiceFSMState)
            // Back to listening (or out of voice) without sending what was said: a voice command,
            // a failed transcription, a cancel. Its provisional bubble fades out; a sent one has
            // already left (`LiveTranscript.sent`).
            switch voiceFSMState {
            case .inactive, .listeningReady, .speaking, .awaitingPermission, .error:
                LiveTranscript.shared.dropped()
            case .initializing, .capturing, .transcribing, .waitingForAgent:
                break
            }
        }
    }

    /// Why voice did not start or could not recognize what was said, for the chat's bar to say until the next try.
    var voiceFailure: String?

    /// Voice came into the active session from another one with its services already up. That
    /// session's machine still goes through `initializing`, only to play the ready tone, so the
    /// state alone does not say whether voice is starting. `VoiceServicesAdapter` sets it when it
    /// carries voice over and clears it when that machine leaves `initializing` or the session changes.
    public var isVoiceCarriedIn = false

    /// A take is being recorded. ActionDispatcher sets it when the take starts and clears it when it
    /// stops; VoiceServicesAdapter also clears it when recording mode ends.
    public var isVoiceTakeRecording: Bool = false

    /// Recording mode, turned on by a long press on the voice button, lasts the whole conversation.
    /// The toolbar then shows the video source and record controls instead of terminal and tasks.
    /// Nothing need be recording yet: that is `isVoiceTakeRecording`.
    public var isRecordingModeActive: Bool = false

    /// The iPhone shows a screen that is dark in either theme, its terminal or the live
    /// preview: the window is dark meanwhile, so the system's status bar is light over it.
    public var showsDarkScreen = false

    public var isMicMuted: Bool = false

    /// Capture runs but only zeros arrive: the microphone is muted at its source (a car), the
    /// MacBook's lid is closed or the Bluetooth channel is not open. Shown on the microphone button,
    /// apart from `isMicMuted`, which the user sets. `SharedAudioCapture` reports it through
    /// `onHearingSilenceChanged`, also when sound comes back.
    public var isMicHearingSilence: Bool = false

    public var isSpeakerMuted: Bool = false

    public var isSpeechDetected: Bool = false

    // MARK: - Debug capture

    /// Shows the debug indicator while this device forwards its FSM transitions to a debug capture.
    public var fsmDebugCaptureEnabled: Bool = false

    // MARK: - Remote connection

    /// A terminal the engine closed or could not start: its view goes back.
    public var forcedTerminalClose: TerminalCloseEvent?

    /// A page the agent asked to show, waiting for a view to take it.
    public var pendingWebView: WebViewRequest?

    /// iPad: which sessions' pages are still to be placed (`WebPageArrivals`). Here, not in the
    /// iPad's view, so a view built again (after the connection screen) does not take every
    /// session for one shown the first time.
    @ObservationIgnored public var webPageArrivals = WebPageArrivals()

    /// iOS: the agent opened a file of a session (`open_file`, through `OpenInFilesAction`): the
    /// iPhone pushes the session's Files screen, the iPad shows the session with its Files panel.
    public var pendingFiles: FilesRequest?

    /// A session whose Files the agent asked to show; a new id each time, so the same session
    /// asked twice shows again.
    public struct FilesRequest: Equatable, Identifiable {
        public let id = UUID()
        public let sessionId: UUID
    }

    /// iOS: a link to a page of an engine's computer that the user opened (a process's URL, a
    /// link of the terminal or the chat), shown in the app's preview without touching the
    /// session's web view on the engine: pushed on the iPhone, in a sheet on the iPad.
    public var pendingLinkPreview: WebViewRequest?

    /// iOS: the last process action that failed, shown by the processes UI and cleared when
    /// dismissed.
    var processActionError: String?

    /// A terminal closed from outside its view.
    public struct TerminalCloseEvent: Equatable {
        public let sessionId: UUID
        public let slot: TerminalSlot
        public let timestamp: Date

        public init(sessionId: UUID, slot: TerminalSlot) {
            self.sessionId = sessionId
            self.slot = slot
            self.timestamp = Date()
        }
    }

    /// A page to show in a web view.
    public struct WebViewRequest: Equatable, Identifiable {
        public let id: UUID
        public let url: URL
        public let title: String?
        /// The session the page belongs to. The iPhone's preview registers its view under it in
        /// WebViewRegistry, where the agent's calls (screenshot, console, navigate) find it.
        public let sessionId: UUID?
        /// The engine whose page this is, when it is not the session's (a process's link has no
        /// session); nil follows the session's engine.
        public let engineId: UUID?
        /// Where the agent asked to show the page (`fullscreen`, `split` or nil), which
        /// `PanelLayout.placeWebPage` reads.
        public let presentation: String?

        public init(url: URL, title: String? = nil, sessionId: UUID? = nil, engineId: UUID? = nil,
                    presentation: String? = nil) {
            self.id = UUID()
            self.url = url
            self.title = title
            self.sessionId = sessionId
            self.engineId = engineId
            self.presentation = presentation
        }

        public static func == (lhs: WebViewRequest, rhs: WebViewRequest) -> Bool {
            lhs.id == rhs.id
        }
    }

    // MARK: - Computed properties

    public var activeSession: SessionSnapshot? {
        guard let id = activeSessionId else { return nil }
        return sessions[id]
    }

    /// Every session, in `sortOrder` (the Mac's order).
    public var sortedSessions: [SessionSnapshot] {
        // Reading `sessions` keeps views observing it even on a cache hit.
        let current = sessions
        if let cached = sortedSessionsCache { return cached }
        let sorted = current.values.sorted { $0.sortOrder < $1.sortOrder }
        sortedSessionsCache = sorted
        return sorted
    }

    /// Whether the user can speak now: the voice listens and nothing gets in its way. Also decides
    /// whether the level meter moves.
    public var canSpeak: Bool {
        guard let session = activeSession else { return false }
        return canSpeak(sessionReady: session.isSessionReady, compacting: session.isCompacting)
    }

    /// Same rule as `canSpeak`, for views that observe an `ObservedSession`
    /// instead of `activeSession` (reading `activeSession` would observe the
    /// whole `sessions` dictionary).
    public func canSpeak(sessionReady: Bool, compacting: Bool) -> Bool {
        switch voiceFSMState {
        case .listeningReady, .awaitingPermission, .capturing:
            break
        default:
            return false
        }
        guard !isMicMuted else { return false }
        guard sessionReady, !compacting else { return false }
        return true
    }

    public var isVoiceModeActive: Bool {
        voiceFSMState != .inactive
    }

    /// What the user is saying shows while they say it (`ProvisionalUserBubble`, in the chat or
    /// floating where no chat shows), as the setting «Show the transcript while I speak» says.
    /// Every view that shows it reads this.
    public var showsLiveTranscript: Bool {
        showsLiveTranscript(settingOn: CloudSettingsService.shared.showLiveTranscript)
    }

    /// The one rule: voice mode is on and the setting is on.
    public func showsLiveTranscript(settingOn: Bool) -> Bool {
        isVoiceModeActive && settingOn
    }

    /// The bar shows startup while another device releases the audio. The voice
    /// machine stays inactive until it can actually start the services.
    var isAwaitingVoiceHandoff = false

    /// Voice is starting: waiting for handoff, loading services, or the ready tone is
    /// playing. Not while voice carried from another session waits for its ready tone: voice is
    /// already on and its services are up (`isVoiceCarriedIn`).
    public var isVoiceInitializing: Bool {
        isAwaitingVoiceHandoff || (voiceFSMState == .initializing && !isVoiceCarriedIn)
    }

    public var isVoiceReady: Bool {
        switch voiceFSMState {
        case .listeningReady, .awaitingPermission, .capturing, .transcribing, .waitingForAgent, .speaking:
            return true
        case .inactive, .initializing, .error:
            return false
        }
    }

    public var isVoiceSpeaking: Bool {
        voiceFSMState == .speaking
    }

    /// The voice button's color on every platform, from the FSM's state: blue while it waits for
    /// speech, green while it hears it, gray when off or muted, orange for the rest (starting,
    /// transcribing, waiting for the agent, speaking or an error).
    public var buttonColor: Color {
        if isMicMuted { return .gray }

        switch voiceFSMState {
        case .listeningReady, .awaitingPermission:
            return isSpeechDetected ? .green : .blue

        case .capturing:
            return .green

        case .inactive:
            return .gray

        default:
            return .orange
        }
    }

    public init() {}

    // MARK: - Session changes

    public func upsertSession(_ session: SessionSnapshot) {
        guard sessions[session.id] != session else { return }
        sessions[session.id] = session
    }

    /// The session with this id, created when there is none.
    public func session(for id: UUID) -> SessionSnapshot {
        if let existing = sessions[id] {
            return existing
        }
        let newSession = SessionSnapshot(id: id)
        sessions[id] = newSession
        return newSession
    }

    /// Updates a session if it exists. Only publishes when the update changed something: callers
    /// may rewrite every flag.
    public func updateSession(_ id: UUID, _ update: (inout SessionSnapshot) -> Void) {
        guard let current = sessions[id] else { return }
        var updated = current
        update(&updated)
        guard updated != current else { return }
        sessions[id] = updated
    }

    public func removeSession(_ id: UUID) {
        sessions.removeValue(forKey: id)
        if activeSessionId == id {
            activeSessionId = nil
        }
    }

    // MARK: - Chat Messages

    /// Upper bound of messages kept per session: an agent working for hours adds a bubble per tool
    /// call, and without a bound the app's memory grows without end.
    #if os(macOS)
    public static let maxStoredMessagesPerSession = 1500
    #else
    public static let maxStoredMessagesPerSession = 500
    #endif

    public func appendMessage(_ message: ChatMessage, for sessionId: UUID) {
        updateSession(sessionId) { session in
            session.messages.append(message)
            let overflow = session.messages.count - Self.maxStoredMessagesPerSession
            if overflow > 0 {
                session.messages.removeFirst(overflow)
            }
        }
    }

    /// Appends a message of the agent. The «thinking» indicator is not in the list
    /// (`isThinking`) and is drawn after it.
    public func appendMessageBeforeThinking(_ message: ChatMessage, for sessionId: UUID) {
        appendMessage(message, for: sessionId)
    }

    public func replaceMessage(id: String, for sessionId: UUID, with newMessage: ChatMessage) {
        updateMessage(id: id, for: sessionId) { $0 = newMessage }
    }

    public func updateMessage(id: String, for sessionId: UUID, update: (inout ChatMessage) -> Void) {
        guard let index = sessions[sessionId]?.messages.firstIndex(where: { $0.id == id }),
              let original = sessions[sessionId]?.messages[index] else { return }
        var message = original
        update(&message)
        // `ChatMessage ==` ignores `timestamp`, which `replaceMessage` can change.
        guard message != original || message.timestamp != original.timestamp else { return }
        sessions[sessionId]?.messages[index] = message
    }

    public func updateMessageStatus(messageId: String, for sessionId: UUID, status: MessageStatus) {
        updateMessage(id: messageId, for: sessionId) { msg in
            msg.status = status
        }
    }

    /// Marks the user's pending messages as delivered.
    public func markPendingAsDelivered(for sessionId: UUID) {
        // Called on every assistant message; usually nothing is pending.
        // A cancelled, queued or failed prompt has not reached the agent: a later answer is not to it.
        func isPending(_ message: ChatMessage) -> Bool {
            message.type == .user && (message.status == .sending || message.status == .sent)
        }
        guard sessions[sessionId]?.messages.contains(where: isPending) == true else { return }
        updateSession(sessionId) { session in
            for i in session.messages.indices {
                if isPending(session.messages[i]) {
                    session.messages[i].status = .delivered
                }
            }
        }
    }

    /// Appends a status line unless the chat already shows the same one after its last prompt:
    /// a cancel reaches the chat from the app's `session.cancel` and from the engine's item,
    /// with a late answer maybe in between, and shows once.
    public func appendStatusLineOnce(_ text: String, id: String = UUID().uuidString, for sessionId: UUID) {
        guard let messages = sessions[sessionId]?.messages, !messages.contains(where: { $0.id == id }) else { return }
        let sinceLastPrompt = messages.reversed().prefix { $0.type != .user }
        guard !sinceLastPrompt.contains(where: { $0.type == .info && $0.text == text }) else { return }
        appendMessageBeforeThinking(ChatMessage(id: id, text: text, type: .info), for: sessionId)
    }

    public func containsMessage(id: String, for sessionId: UUID) -> Bool {
        sessions[sessionId]?.messages.contains { $0.id == id } ?? false
    }

    public func showThinking(for sessionId: UUID) {
        updateSession(sessionId) { session in
            session.isThinking = true
        }
    }

    public func hideThinking(for sessionId: UUID) {
        updateSession(sessionId) { session in
            session.isThinking = false
        }
    }

    public func clearMessages(for sessionId: UUID) {
        guard sessions[sessionId]?.messages.isEmpty == false else { return }
        updateSession(sessionId) { session in
            session.messages.removeAll()
        }
    }

    public func messages(for sessionId: UUID) -> [ChatMessage] {
        sessions[sessionId]?.messages ?? []
    }
}

public extension AppState {
    /// `ids` in the order of the «Activas» list: project by project (the projects' order, main
    /// session first), then loose sessions, then Koe (its band at the foot of the list). Shared by
    /// the iPhone's swipe between sessions and the Apple Watch, so both go the same way.
    func idsInActiveListOrder(_ ids: [UUID]) -> [UUID] {
        var byProject: [UUID: [UUID]] = [:]
        var loose: [UUID] = []
        var koe: [UUID] = []
        for id in ids {
            let session = observedSession(for: id)
            if let projectId = session.projectId {
                byProject[projectId, default: []].append(id)
            } else if session.isOrchestrator {
                koe.append(id)
            } else {
                loose.append(id)
            }
        }
        var ordered: [UUID] = []
        for project in projects {
            if let projectIds = byProject.removeValue(forKey: project.id) {
                ordered += Self.mainFirst(projectIds, project.mainSessionId)
            }
        }
        // Sessions of a project the list does not know yet keep their order.
        let unknown = Set(byProject.values.joined())
        return ordered + ids.filter(unknown.contains) + loose + koe
    }

    static func mainFirst(_ ids: [UUID], _ mainId: UUID?) -> [UUID] {
        guard let mainId, ids.contains(mainId) else { return ids }
        return [mainId] + ids.filter { $0 != mainId }
    }
}

/// A session as a device that works with several engines names it: the engine it lives in
/// and its id there. Two engines may hold sessions with the same id; the pair tells them apart.
public struct SessionRef: Hashable, Sendable {
    public let engineId: UUID
    public let sessionId: UUID

    public init(engineId: UUID, sessionId: UUID) {
        self.engineId = engineId
        self.sessionId = sessionId
    }
}
