// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Per-session observable projection of `SessionSnapshot`.

import Foundation
import KoeWire
import SwiftUI

// MARK: - SessionEngineState

/// What a session waits for the user for, as its engine says (`Session.waiting_for`).
public enum SessionWaitShown: Equatable, Sendable {
    /// The agent asks the user a question.
    case question
    /// A tool waits for the user's permission.
    case permission
    /// The session cannot go on until the user acts (`waiting_for.kind` `blocked`). `reason`
    /// only when the engine knows it and this app does too; `retryAt` when the agent said
    /// when it can be used again.
    case blocked(reason: SessionBlockShown?, retryAt: Date?)
    /// A wait this app does not know (a newer engine): shown as a wait for the user.
    case other
}

/// Why a session is blocked, as the engine says (`SessionBlockReason`).
public enum SessionBlockShown: String, CaseIterable, Equatable, Sendable {
    case startupDialog = "startup_dialog"
    case agentDialog = "agent_dialog"
    case usageLimit = "usage_limit"
    case credentials
    case network
    case service
    case agentExited = "agent_exited"
    case messageNotDelivered = "message_not_delivered"
    case autoModeDenied = "auto_mode_denied"
    case planNeedsAttention = "plan_needs_attention"

    /// The reason in words, after «Blocked».
    var text: String {
        switch self {
        case .startupDialog: return L10n.blockReasonStartupDialog
        case .agentDialog: return L10n.blockReasonAgentDialog
        case .usageLimit: return L10n.blockReasonUsageLimit
        case .credentials: return L10n.blockReasonCredentials
        case .network: return L10n.blockReasonNetwork
        case .service: return L10n.blockReasonService
        case .agentExited: return L10n.blockReasonAgentExited
        case .messageNotDelivered: return L10n.blockReasonMessageNotDelivered
        case .autoModeDenied: return L10n.blockReasonAutoModeDenied
        case .planNeedsAttention: return L10n.blockReasonPlanNeedsAttention
        }
    }
}

/// A session's state as its engine's one classifier gives it (`Session.state`). Nil (on
/// `SessionStatusFields.engineState`) for a state this app does not
/// know: then the app reads `activity` and its flags.
public enum SessionEngineState: Equatable, Sendable {
    case stopped
    case starting
    case idle
    case working
    case compacting
    /// The turn is over and work the agent started in the background (a command, a monitor, a
    /// subagent) goes on; the agent wakes up by itself when it ends.
    case waitingForBackground
    case waiting(SessionWaitShown)
}

public extension SessionWaitShown {
    /// The wait in words, for the status bar and the session lists.
    var phaseText: String {
        switch self {
        case .question: return L10n.waitingAnswer
        case .permission: return L10n.waitingPermission
        case .blocked(let reason, let retryAt): return Self.blockedText(reason: reason, retryAt: retryAt)
        case .other: return L10n.waitingForUser
        }
    }

    /// «Blocked», its reason when there is one, and when the agent can be used again.
    static func blockedText(reason: SessionBlockShown?, retryAt: Date?) -> String {
        let blocked = reason.map { L10n.sessionBlockedWithReason(reason: $0.text) } ?? L10n.sessionBlocked
        guard let retryAt else { return blocked }
        let format: Date.FormatStyle = Calendar.current.isDateInToday(retryAt)
            ? .dateTime.hour().minute() : .dateTime.weekday(.abbreviated).day().hour().minute()
        return L10n.sessionBlockedRetry(blocked: blocked, time: retryAt.formatted(format))
    }
}

// MARK: - SessionStatusFields

/// Flags shared by `SessionSnapshot` (the value/transport type) and
/// `ObservedSession` (the per-session observable) so status colour and
/// `canSpeak` are derived in a single place.
public protocol SessionStatusFields {
    var isClosing: Bool { get }
    var isSessionStarting: Bool { get }
    var isRunning: Bool { get }
    var isSessionReady: Bool { get }
    var isCompacting: Bool { get }
    var isWaitingPermission: Bool { get }
    var isHoldingPeerMessage: Bool { get }
    var isAwaitingFolderTrust: Bool { get }
    var isProcessing: Bool { get }
    /// The turn in course is the engine's own (`turn_origin: background`), not the user's.
    var isBackgroundTurn: Bool { get }
    /// Subagents still running, possibly in background after the main turn ended.
    var hasActiveSubagents: Bool { get }
    var pendingPermissionTool: String? { get }
    /// The engine's state of the session (`SessionEngineState`); nil when the app reads
    /// `activity` and the flags above as before.
    var engineState: SessionEngineState? { get }
}

public extension SessionStatusFields {
    /// The main agent's turn or any of its subagents is running. Only the
    /// status shows it: voice stays available while background subagents
    /// work, so `canSpeak` keeps looking at `isProcessing` alone.
    var isWorking: Bool {
        isProcessing || hasActiveSubagents || engineState == .waitingForBackground
    }

    /// The session's phase in words, for those who cannot tell the status dot's colours apart:
    /// the same order of precedence as the colour.
    var phaseText: String {
        if isClosing { return L10n.sessionPhaseClosing }
        if let state = engineState {
            switch state {
            case .stopped: return L10n.sessionPhaseStopped
            case .starting: return L10n.startingSession
            case .compacting: return L10n.compactingContext
            case .waiting(let wait): return wait.phaseText
            case .working: return isBackgroundTurn ? L10n.workingInBackground : L10n.processing
            case .waitingForBackground: return L10n.waitingForBackgroundWork
            case .idle: return hasActiveSubagents ? L10n.subagentsWorking : L10n.ready
            }
        }
        if isAwaitingFolderTrust { return L10n.folderTrustPending }
        if isSessionStarting { return L10n.startingSession }
        if !isRunning && !isSessionReady { return L10n.sessionPhaseStopped }
        if isCompacting { return L10n.compactingContext }
        if isWaitingPermission { return L10n.waitingPermission }
        if isHoldingPeerMessage { return L10n.peerMessageHeld }
        if isBackgroundTurn { return L10n.workingInBackground }
        if isProcessing { return L10n.processing }
        if hasActiveSubagents { return L10n.subagentsWorking }
        return L10n.ready
    }

    /// A turn the user can stop: processing, and not one the engine opened in the background.
    var isStoppableTurn: Bool {
        isProcessing && !isBackgroundTurn
    }

    /// Ready, not processing, not compacting, not waiting for a permission.
    var canSpeak: Bool {
        isSessionReady && !isProcessing && !isCompacting && !isWaitingPermission
    }

    /// What the session waits for the user for, when its engine says it waits.
    var engineWait: SessionWaitShown? {
        if case .waiting(let wait) = engineState { return wait }
        return nil
    }

    var needsAgentSignIn: Bool {
        guard !isRunning, case .blocked(.credentials, _) = engineWait else { return false }
        return true
    }

    /// The session's state as a colour: its dot or ring, and its Dynamic Island's keyline.
    var sessionStatusColor: SessionStatusColor {
        if isClosing { return .red }
        if let state = engineState {
            switch state {
            case .stopped: return .gray
            case .starting: return .blue
            case .compacting: return .purple
            case .waiting: return .orange
            case .working, .waitingForBackground: return .blue
            case .idle: return hasActiveSubagents ? .blue : .green
            }
        }
        if isAwaitingFolderTrust { return .orange }
        if isSessionStarting { return .blue }
        if !isRunning && !isSessionReady { return .gray }
        if isCompacting { return .purple }
        if isWaitingPermission || isHoldingPeerMessage { return .orange }
        if isWorking { return .blue }
        return .green
    }

    var statusColorName: String {
        sessionStatusColor.rawValue
    }

    var statusColor: Color {
        sessionStatusColor.color
    }
}

// MARK: - ObservedSession

/// `AppState.sessions` is a single observed property: any event in any
/// session invalidates every view that reads it, even `sessions[other]`.
/// Views that live per session (the iPhone chat page, the title, the
/// trailing buttons) observe this projection instead. `AppState` refreshes
/// it from the snapshot after every mutation of `sessions`, and each
/// property is only reassigned when its value changes, so an event in
/// session B never invalidates a view of session A, and a tool event in A
/// does not re-run a view of A that only reads A's name.
@MainActor
@Observable
public final class ObservedSession: SessionStatusFields, BelledSession {
    let imageDraft = ChatImageDraft()
    var loadChatImage: ((String) async throws -> KoeWire.ChatImageResult)?
    /// Loads a chat item with its whole input (`ChatMessage.clippedItem`), into its row.
    var loadWholeItem: ((String) async throws -> Void)?
    var imageConnection = 0
    weak var imageFeed: HostSessionFeed?
    var imageInput = false
    public let id: UUID

    public private(set) var name = ""
    public private(set) var projectId: UUID?
    public private(set) var isOrchestrator = false
    /// Default task area: the session's task board shows it plus the
    /// general tasks.
    public private(set) var taskArea: String?
    public private(set) var isRunning = false
    public private(set) var isClosing = false
    public private(set) var isSessionStarting = false
    public private(set) var isSessionReady = false
    public private(set) var isProcessing = false
    public private(set) var isWaitingPermission = false
    public private(set) var isHoldingPeerMessage = false
    public private(set) var isAwaitingFolderTrust = false
    public private(set) var engineState: SessionEngineState?
    /// How many messages wait for the session, as the engine counts them.
    public private(set) var queuedMessages = 0
    /// Koe looks after the session (`SessionSnapshot.hasKoeFootprint`).
    public private(set) var hasKoeFootprint = false
    public private(set) var isCompacting = false
    public private(set) var isBackgroundTurn = false
    public private(set) var hasActiveSubagents = false
    public private(set) var currentToolName: String?
    /// The agent finished while the session was not on screen, and it has not been opened since.
    public private(set) var agentFinishedWhileAway = false

    /// Absolute working directory on the Mac (`SessionSnapshot.fullPath`),
    /// needed by the iPad's version-control and file panels.
    public private(set) var fullPath = ""
    /// The session has an agent's terminal (`SessionSnapshot.hasAgentTerminal`); without one
    /// it shows its chat and no Chat/Terminal button.
    public private(set) var hasAgentTerminal = true

    /// The agent's terminal is this device's (`../engine/docs/protocol.md`, «Terminals: open on one
    /// device»): the session shows it, and its chat otherwise. The one rule of every view of the
    /// Mac, the iPad and the iPhone: a terminal is one device's or nobody's, the device whose user
    /// pressed Terminal last until that user presses Chat or another device presses Terminal, and
    /// each device shows the terminal of the sessions whose terminal is its own and the chat of the
    /// others. Nothing else moves it: a session switch, a view that appears, a reconnection or the
    /// app starting again show the same.
    public private(set) var agentTerminalIsHere = false

    /// The user's Chat/Terminal button still in flight: true for the terminal, false for the chat.
    /// It shows at once and ends once the engine says the same, or when the connection changes
    /// (`endAgentTerminalChoice`).
    @ObservationIgnored private var agentTerminalChoice: Bool?
    /// The device the agent's terminal is open on (`SessionSnapshot.agentTerminalOpenOn`) and this
    /// device as its engine names it (`SessionSnapshot.terminalDevice`).
    @ObservationIgnored private var agentTerminalOpenOn: String?
    @ObservationIgnored private var terminalDevice: String?
    /// The user opened the session on this device and its engine has not answered yet which view
    /// the device shows it in (`session.open_view`).
    @ObservationIgnored private var isOpeningView = false

    /// The engine is still deciding whether the session the user just opened shows its terminal here:
    /// the agent's view draws neither (`AgentViewOpeningView`), as drawing the chat meanwhile flashes
    /// it before the terminal. It ends with the engine's answer, with the connection, or with the
    /// user's own choice.
    public private(set) var isDecidingView = false

    /// Whether the agent's view shows the chat: a session without a terminal always, one whose
    /// terminal is not this device's too. While the engine decides (`isDecidingView`) it is the
    /// device's own view, so that what goes around the agent's view (the island's button, the chat
    /// bar) changes at most once.
    public var showsChat: Bool {
        needsAgentSignIn || !hasAgentTerminal || !(isDecidingView ? SessionDefaultView.prefersTerminal : agentTerminalIsHere)
    }

    /// The user opened the session on this device and its engine is asked which view it shows.
    func viewAsked() {
        isOpeningView = true
        settleAgentTerminal()
    }

    /// The engine's answer: the session's terminal is this device's, or it is not (a failed call and
    /// a connection that went too). The terminal shows at once, as the user's own choice does, until
    /// the session itself says it.
    func viewAnswered(terminal: Bool) {
        guard isOpeningView else { return }
        if terminal, isDecidingView { agentTerminalChoice = true }
        isOpeningView = false
        settleAgentTerminal()
    }

    /// The user's Chat/Terminal button: the session shows what was chosen at once, and `send`
    /// asks the engine (`terminal.subscribe` with `drive` or `terminal.drive` for the terminal,
    /// `terminal.release` for the chat).
    func chooseAgentTerminal(_ terminal: Bool) {
        agentTerminalChoice = terminal
        isOpeningView = false
        settleAgentTerminal()
    }

    /// The connection changed: a choice the engine did not confirm went with it.
    func endAgentTerminalChoice() {
        guard agentTerminalChoice != nil else { return }
        agentTerminalChoice = nil
        settleAgentTerminal()
    }

    private func settleAgentTerminal() {
        let engineSays = terminalDevice.map { agentTerminalOpenOn == $0 }
        if let choice = agentTerminalChoice, engineSays == choice { agentTerminalChoice = nil }
        let isHere = agentTerminalChoice ?? engineSays ?? SessionDefaultView.prefersTerminal
        update(\.agentTerminalIsHere, \._agentTerminalIsHere, isHere)
        update(\.isDecidingView, \._isDecidingView, isOpeningView && hasAgentTerminal && !isHere)
    }
    #if os(iOS)
    @ObservationIgnored var webPreview: SessionWebPreview?
    #endif
    public private(set) var webViewURL: URL?
    public private(set) var webViewTitle: String?
    /// The chat shows the plan-mode card (`SessionSnapshot.offersPlanApproval`).
    public private(set) var offersPlanApproval = false
    /// What the conversation consumed, as the engine publishes it (`SessionSnapshot.tokenUsage`).
    public private(set) var tokenUsage: SessionTokenUsage?
    /// The catalogue id of the agent, as the subscription use is keyed.
    public private(set) var catalogAgentID: String?
    public private(set) var usesACPToolTitles = false
    /// Claude Code's own `/usage` makes sense only in a Claude Code session.
    public private(set) var offersClaudeUsage = false

    public private(set) var messages: [ChatMessage] = []
    public private(set) var isThinking = false

    public private(set) var pendingPermissionTool: String?
    public private(set) var pendingPermissionRequestId: String?
    /// The call the pending permission asks for, when the engine names one.
    public private(set) var pendingPermissionToolUseId: String?
    public private(set) var pendingPermissionMessage: String?
    public private(set) var pendingPermissionOptions: [PermissionChoice]?
    /// Who the engine gives the pending request to first, and Koe's note on it.
    public private(set) var pendingRequestRouting = PendingRequestRouting()
    public private(set) var pendingAskUserQuestion: AskUserQuestionData?
    public private(set) var voiceSelectedPermissionResponse: PermissionResponseSelection = .none

    /// The pending permission's card: its buttons and the one the voice chose.
    var permissionCard: PermissionCard {
        PermissionCard(options: pendingPermissionOptions ?? [], voiceSelection: voiceSelectedPermissionResponse)
    }

    /// The pending permission the thread's card asks, with its buttons; nil with none pending,
    /// and for a question (`pendingAskUserQuestion`), whose card stays over the chat.
    var threadPendingPermission: ThreadPendingPermission? {
        guard let requestId = pendingPermissionRequestId, let tool = pendingPermissionTool,
              pendingAskUserQuestion == nil else { return nil }
        return ThreadPendingPermission(
            permission: ThreadPermission(requestId: requestId, tool: tool, toolUseId: pendingPermissionToolUseId,
                                         message: pendingPermissionMessage ?? "",
                                         options: pendingPermissionOptions),
            card: permissionCard, routing: pendingRequestRouting)
    }

    /// The plan bar above the composer: the last turn's plan while «thinking» shows, as the
    /// thread's turn in course; nil otherwise.
    var planBar: ThreadPlanBar? {
        ThreadPlanBar.of(messages, working: isThinking)
    }

    /// False until the first `sync`. Lets `AppState` tell a store created
    /// for a session that has not arrived yet (keep it, the view holding it
    /// will be filled when the snapshot lands) from one whose session was
    /// removed (drop it so it does not pin the messages array).
    @ObservationIgnored private(set) var hasSnapshot = false

    init(id: UUID) {
        self.id = id
    }

    func sync(from snapshot: SessionSnapshot) {
        hasSnapshot = true
        update(\.name, \._name, snapshot.name)
        update(\.projectId, \._projectId, snapshot.projectId)
        update(\.isOrchestrator, \._isOrchestrator, snapshot.isOrchestrator)
        update(\.taskArea, \._taskArea, snapshot.taskArea)
        update(\.isRunning, \._isRunning, snapshot.isRunning)
        update(\.isClosing, \._isClosing, snapshot.isClosing)
        update(\.isSessionStarting, \._isSessionStarting, snapshot.isSessionStarting)
        update(\.isSessionReady, \._isSessionReady, snapshot.isSessionReady)
        update(\.isProcessing, \._isProcessing, snapshot.isProcessing)
        update(\.isWaitingPermission, \._isWaitingPermission, snapshot.isWaitingPermission)
        update(\.isHoldingPeerMessage, \._isHoldingPeerMessage, snapshot.isHoldingPeerMessage)
        update(\.isAwaitingFolderTrust, \._isAwaitingFolderTrust, snapshot.isAwaitingFolderTrust)
        update(\.engineState, \._engineState, snapshot.engineState)
        update(\.queuedMessages, \._queuedMessages, snapshot.queuedMessages)
        update(\.hasKoeFootprint, \._hasKoeFootprint, snapshot.hasKoeFootprint)
        update(\.isCompacting, \._isCompacting, snapshot.isCompacting)
        update(\.isBackgroundTurn, \._isBackgroundTurn, snapshot.isBackgroundTurn)
        update(\.hasActiveSubagents, \._hasActiveSubagents, snapshot.hasActiveSubagents)
        update(\.currentToolName, \._currentToolName, snapshot.currentToolName)
        update(\.agentFinishedWhileAway, \._agentFinishedWhileAway, snapshot.agentFinishedWhileAway)
        update(\.fullPath, \._fullPath, snapshot.fullPath)
        update(\.hasAgentTerminal, \._hasAgentTerminal, snapshot.hasAgentTerminal)
        agentTerminalOpenOn = snapshot.agentTerminalOpenOn
        terminalDevice = snapshot.terminalDevice
        settleAgentTerminal()
        #if os(iOS)
        if snapshot.webViewURL == nil { webPreview = nil }
        #endif
        update(\.webViewURL, \._webViewURL, snapshot.webViewURL)
        update(\.webViewTitle, \._webViewTitle, snapshot.webViewTitle)
        update(\.offersPlanApproval, \._offersPlanApproval, snapshot.offersPlanApproval)
        update(\.tokenUsage, \._tokenUsage, snapshot.tokenUsage)
        update(\.catalogAgentID, \._catalogAgentID, snapshot.catalogAgentID)
        update(\.usesACPToolTitles, \._usesACPToolTitles, snapshot.agent.usesACPToolTitles)
        update(\.offersClaudeUsage, \._offersClaudeUsage, snapshot.agent.isClaudeCode)
        update(\.messages, \._messages, snapshot.messages)
        update(\.isThinking, \._isThinking, snapshot.isThinking)
        update(\.pendingPermissionTool, \._pendingPermissionTool, snapshot.pendingPermissionTool)
        update(\.pendingPermissionRequestId, \._pendingPermissionRequestId, snapshot.pendingPermissionRequestId)
        update(\.pendingPermissionToolUseId, \._pendingPermissionToolUseId, snapshot.pendingPermissionToolUseId)
        update(\.pendingPermissionMessage, \._pendingPermissionMessage, snapshot.pendingPermissionMessage)
        update(\.pendingPermissionOptions, \._pendingPermissionOptions, snapshot.pendingPermissionOptions)
        update(\.pendingRequestRouting, \._pendingRequestRouting, snapshot.pendingRequestRouting)
        update(\.pendingAskUserQuestion, \._pendingAskUserQuestion, snapshot.pendingAskUserQuestion)
        update(\.voiceSelectedPermissionResponse, \._voiceSelectedPermissionResponse, snapshot.voiceSelectedPermissionResponse)
    }

    /// Observation fires on every assignment, equal or not, hence the
    /// compare. `messages` is cheap to compare: an untouched array shares
    /// its buffer with the snapshot (identity fast path) and an appended
    /// one differs in count. The compare and the write go to the macro's
    /// storage: `AppState.observedSession(for:)` runs the first sync inside
    /// a view's body, and reading the property (a key-path write reads it
    /// too) would leave that body observing the whole projection.
    private func update<T: Equatable>(
        _ keyPath: KeyPath<ObservedSession, T>,
        _ storage: ReferenceWritableKeyPath<ObservedSession, T>,
        _ value: T
    ) {
        guard self[keyPath: storage] != value else { return }
        withMutation(keyPath: keyPath) {
            self[keyPath: storage] = value
        }
    }
}

