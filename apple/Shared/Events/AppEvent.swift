// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Normalized system events, shared between macOS and iOS.
// These events are independent of the provider (Claude, OpenCode, etc.)
// and are the unified format both platforms process.
//
// ARCHITECTURE:
// =============
// AppEvent is a struct with:
// - sessionId: optional UUID (nil for global events such as status/error)
// - type: AppEventType enum with the event-specific data
//
// The flow is: engine (EngineSessionTranslator) → AppEvent → AppState → UI

import Foundation

// MARK: - Associated Structs

/// A tool call.
nonisolated public struct ToolInfo: Equatable, Codable, Sendable {
    public let name: String
    public let input: String?
    public let toolUseId: String?
    /// Structured diff of the file, for editing tools.
    public let diffData: AgentDiffData?
    /// Details of the call, shown in the chat.
    public let toolDetailData: ToolDetailData?
    /// The subagent that makes the call; nil for the main agent. Child calls are silent.
    /// Permissions and blocked calls remain visible.
    public let agentId: String?
    /// Stored optional so an encoded `ToolInfo` from before it still decodes.
    private let approvedAutomatically: Bool?
    /// The engine approved the call on its own (`ChatTool.approval`): no permission card went
    /// out for it, and its row carries the «approved automatically» mark instead.
    public var autoApproved: Bool { approvedAutomatically == true }
    /// Why the agent's own automatic mode denied the call, verbatim (`ChatTool.denial_reason`);
    /// nil for a call it did not deny, or denied without a reason.
    public let denialReason: String?
    /// Creation time of the engine item, preserved across live revisions.
    public let startedAt: Date?
    /// What the work thread knows of the call (`ChatTool.kind`, `locations`, `output`,
    /// `duration_ms`); nil when the engine gave none of it.
    public let thread: ToolThreadData?
    /// The chat item to ask for whole while `input` is clipped (`ChatTool.input_truncated`); nil when it is whole.
    public let clippedItem: String?

    public init(name: String, input: String? = nil, toolUseId: String? = nil, diffData: AgentDiffData? = nil, toolDetailData: ToolDetailData? = nil, agentId: String? = nil,
                autoApproved: Bool = false, denialReason: String? = nil, startedAt: Date? = nil, thread: ToolThreadData? = nil,
                clippedItem: String? = nil) {
        self.name = name
        self.input = input
        self.toolUseId = toolUseId
        self.diffData = diffData
        self.toolDetailData = toolDetailData
        self.agentId = agentId
        self.approvedAutomatically = autoApproved ? true : nil
        self.denialReason = denialReason
        self.startedAt = startedAt
        self.thread = thread
        self.clippedItem = clippedItem
    }
}

nonisolated public struct AskUserQuestionOption: Equatable, Codable, Sendable {
    public let label: String
    public let description: String?

    public init(label: String, description: String? = nil) {
        self.label = label
        self.description = description
    }
}

nonisolated public struct AskUserQuestionItem: Equatable, Codable, Sendable {
    public let question: String
    public let header: String?
    public let options: [AskUserQuestionOption]

    public init(question: String, header: String? = nil, options: [AskUserQuestionOption]) {
        self.question = question
        self.header = header
        self.options = options
    }
}

/// The questions of an AskUserQuestion call (1 to 4).
nonisolated public struct AskUserQuestionData: Equatable, Codable, Sendable {
    /// All questions from the tool invocation
    public let questions: [AskUserQuestionItem]
    /// Index of the question currently being shown (0-based)
    public var currentIndex: Int
    /// Collected answers (option index per answered question)
    public var answers: [Int]

    public init(questions: [AskUserQuestionItem], currentIndex: Int = 0, answers: [Int] = []) {
        self.questions = questions
        self.currentIndex = currentIndex
        self.answers = answers
    }

    /// The question currently being displayed
    public var currentQuestion: AskUserQuestionItem? {
        guard currentIndex < questions.count else { return nil }
        return questions[currentIndex]
    }

    /// Whether all questions have been answered
    public var isComplete: Bool {
        currentIndex >= questions.count
    }

    /// The part `part` was answered with `option`.
    mutating func answer(part: Int, option: Int) {
        answers.append(option)
        currentIndex = part + 1
    }
}

/// A permission request.
nonisolated public struct PermissionInfo: Equatable, Codable, Sendable {
    /// Which request it is (`pending_permission.request_id`), the same across its routes: what
    /// its answer names.
    public let requestId: String
    public let tool: String
    public let toolUseId: String?
    public let message: String
    public let detail: Detail?
    nonisolated public enum Detail: Equatable, Codable, Sendable {
        case command(String)
        case file(String)

        var cardText: String {
            switch self {
            case .file(let name): return name
            case .command(let command):
                let start = command.prefix(60).prefix { !$0.isNewline }
                return start.endIndex == command.endIndex ? command : String(start) + "…"
            }
        }
    }

    public let askUserQuestion: AskUserQuestionData?
    /// Whether the request offers "always" besides yes and no.
    public let allowAlways: Bool
    /// Who the engine gives the request to first (`pending_permission.route`): `koe` for a
    /// question of a session Koe follows, `user` otherwise; nil when it does
    /// not say. Kept raw, so a value this app does not know still reads as the user's.
    public let route: String?
    /// When the engine set `route`, in Unix ms.
    public let routedAt: Int64?
    /// Koe's recommendation on the request, shown on the card and in the notification.
    public let koeNote: String?
    /// The answers the request offers, in their order (`pending_permission.options`); nil on
    /// a question. `PermissionCard` makes its buttons.
    public let options: [PermissionChoice]?

    public init(requestId: String, tool: String, toolUseId: String? = nil, message: String, detail: Detail? = nil,
                askUserQuestion: AskUserQuestionData? = nil, allowAlways: Bool = true,
                route: String? = nil, routedAt: Int64? = nil,
                koeNote: String? = nil, options: [PermissionChoice]? = nil) {
        self.requestId = requestId
        self.tool = tool
        self.toolUseId = toolUseId
        self.message = message
        self.detail = detail
        self.askUserQuestion = askUserQuestion
        self.allowAlways = allowAlways
        self.route = route
        self.routedAt = routedAt
        self.koeNote = koeNote
        self.options = options
    }

    /// The raw `route` of a request the engine gave Koe first.
    public static let koeRoute = "koe"

    /// Whether the engine holds the request for Koe: only an explicit `koe`. An absent or
    /// unknown route is the user's.
    public var isHeldForKoe: Bool { route == Self.koeRoute }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        requestId = try container.decode(String.self, forKey: .requestId)
        tool = try container.decode(String.self, forKey: .tool)
        toolUseId = try container.decodeIfPresent(String.self, forKey: .toolUseId)
        message = try container.decode(String.self, forKey: .message)
        detail = try container.decodeIfPresent(Detail.self, forKey: .detail)
        askUserQuestion = try container.decodeIfPresent(AskUserQuestionData.self, forKey: .askUserQuestion)
        allowAlways = try container.decodeIfPresent(Bool.self, forKey: .allowAlways) ?? true
        route = try container.decodeIfPresent(String.self, forKey: .route)
        routedAt = try container.decodeIfPresent(Int64.self, forKey: .routedAt)
        koeNote = try container.decodeIfPresent(String.self, forKey: .koeNote)
        options = try container.decodeIfPresent([PermissionChoice].self, forKey: .options)
    }
}

/// Who the engine gives a pending request to first, as the session's snapshot keeps it for the
/// notifier and the chat's card (`PermissionInfo`'s routing fields).
nonisolated public struct PendingRequestRouting: Equatable, Codable, Sendable {
    public var route: String?
    public var routedAt: Int64?
    public var koeNote: String?

    public init(route: String? = nil, routedAt: Int64? = nil, koeNote: String? = nil) {
        self.route = route
        self.routedAt = routedAt
        self.koeNote = koeNote
    }

    public init(_ permission: PermissionInfo) {
        self.init(route: permission.route, routedAt: permission.routedAt,
                  koeNote: permission.koeNote)
    }

    /// Only an explicit `koe` holds the request for Koe; anything else is the user's.
    public var isHeldForKoe: Bool { route == PermissionInfo.koeRoute }

    /// Koe's note, when it has any text.
    public var note: String? {
        guard let koeNote, !koeNote.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        return koeNote
    }
}

/// What the engine tells of the agent's session when it starts.
nonisolated public struct AgentStartInfo: Equatable, Codable, Sendable {
    public let agentSessionId: String
    public let source: String?
    public let model: String?
    public let transcriptPath: String?

    /// `source` of a session attached to a live Claude Code background session.
    public static let attachSource = "attach"

    public init(agentSessionId: String, source: String? = nil, model: String? = nil, transcriptPath: String? = nil) {
        self.agentSessionId = agentSessionId
        self.source = source
        self.model = model
        self.transcriptPath = transcriptPath
    }
}

/// State of a subagent for its card in the chat. The row of the main agent's call that launched it
/// (`toolUseId`) shows the description, whether it is still working, its current tool and how many
/// it has used.
nonisolated public struct SubagentActivity: Equatable, Codable, Sendable {
    public let agentId: String
    public let toolUseId: String
    public let type: String
    public let description: String?
    public var currentTool: String?
    public var toolCount: Int
    public var isRunning: Bool

    public init(agentId: String, toolUseId: String, type: String, description: String?, currentTool: String? = nil, toolCount: Int = 0, isRunning: Bool = true) {
        self.agentId = agentId
        self.toolUseId = toolUseId
        self.type = type
        self.description = description
        self.currentTool = currentTool
        self.toolCount = toolCount
        self.isRunning = isRunning
    }
}

/// Where a user's message comes from.
nonisolated public enum MessageSource: String, Equatable, Codable, Sendable {
    case ios    // A paired device
    case macos  // This computer: the Mac app or the session's terminal
}

/// How far a user's message has got.
nonisolated public enum MessageAckStatus: String, Equatable, Codable, Sendable {
    case received    // The engine has it (one tick)
    case processing  // The agent read it (two ticks)
    /// The user cancelled the turn before the agent read the prompt (KoeWire `delivery: discarded`).
    case discarded
}

// MARK: - AppEventType

/// The events the system can emit.
nonisolated public enum AppEventType: Equatable, Sendable {

    // MARK: - Processing

    case processingStarted

    /// The turn about to start was not opened by the user (a background task
    /// notification, a message from another session or from KoeCode). Comes
    /// right before its `processingStarted`.
    case backgroundTurnStarted

    /// The engine's word on whose turn is in course changed: `background` while the session
    /// works or compacts in a turn the engine opened. Unlike `backgroundTurnStarted` it also
    /// comes in the middle of a turn and when it ends; only the session's state follows it.
    case turnOriginChanged(background: Bool)

    case processingFinished

    /// A prompt of the user's will never reach the engine: the engine refused it, or the
    /// device's outbox gave it up («No enviado»). No turn comes for it.
    case promptNotSent(messageId: String)

    /// The user cancelled the turn.
    case userCancelled

    /// The agent took the prompt.
    case userPromptSubmitted(prompt: String)

    // MARK: - Tools

    case toolStarted(tool: ToolInfo)

    case toolFinished(tool: ToolInfo, success: Bool)

    /// A later revision of a call still running (its diff, locations or kind arrived): only its
    /// chat row follows it, nothing is spoken.
    case toolChanged(tool: ToolInfo)

    /// A new revision of a work thread's item other than a tool call (a thought, the plan, the
    /// turn's files, a permission's card): its chat row is added or replaced in place. Never
    /// spoken: a thought is not read aloud.
    case chatThreadItem(item: ChatThreadItem)

    // MARK: - Permissions

    case permissionRequested(permission: PermissionInfo)

    /// The permission `requestId` was answered, here or anywhere else.
    case permissionResponded(requestId: String, granted: Bool, always: Bool)

    /// The pending request is the same, but the engine changed its route or Koe's note on it
    /// (`pending_permission.route`, `koe_note`). `wasHeldForKoe`: its route was `koe` before,
    /// so a change to the user's is when the user hears of it.
    case permissionRouteChanged(permission: PermissionInfo, wasHeldForKoe: Bool)

    // MARK: - Cross-session messaging

    /// Message received from, or sent to, another Claude Code session
    case peerMessage(message: PeerMessageInfo)

    /// A message from another session waits for approval in this session's
    /// terminal (`isHeld == true`), or no longer does
    case peerMessageHeld(isHeld: Bool)

    /// The starting CLI shows its "trust this folder?" dialog in the session's
    /// terminal (`isPending == true`), or no longer does
    case folderTrustPending(isPending: Bool)

    // MARK: - Sessions

    /// The agent's session started, or changed to another one.
    case agentSessionStarted(info: AgentStartInfo)

    case agentSessionEnded(reason: String?)

    case subagentFinished(subagentId: String)

    /// A subagent's card changed: it started, moved on or finished.
    case subagentActivity(activity: SubagentActivity)

    case compactingStarted

    case compactingFinished

    // MARK: - Replies

    /// A reply of the agent. `itemId` is the id of the engine's chat item, the one its row has in
    /// the history too.
    case agentResponse(text: String, itemId: String? = nil)

    /// A user's message, typed or spoken, from any device.
    case userMessage(text: String, messageId: String, source: MessageSource, isVoice: Bool)

    /// A user's message moved on (`MessageAckStatus`).
    case userMessageAck(messageId: String, status: MessageAckStatus)

    // MARK: - UI and App State

    case status(message: String)

    /// A status line the engine wrote in the session's chat that no other event shows (the
    /// agent turned voice mode off), under its chat item's id.
    case statusLine(text: String, id: String)

    case error(message: String)

    case sessionChanged(previousSessionId: UUID?)

    case sessionsUpdated

    /// The user closed the session.
    case sessionClosed

    case sessionStarting

    /// The user submitted a line in the session's terminal.
    case terminalUserInput
}

// MARK: - AppEvent

/// A system event. Global ones (`status`, `error`, `sessionsUpdated`) have no session.
nonisolated public struct AppEvent: Equatable, Sendable {
    public let sessionId: UUID?

    public let type: AppEventType

    public init(sessionId: UUID?, type: AppEventType) {
        self.sessionId = sessionId
        self.type = type
    }

    public init(sessionId: UUID, type: AppEventType) {
        self.sessionId = sessionId
        self.type = type
    }
}

// MARK: - Factory Methods

nonisolated extension AppEvent {

    // MARK: - Processing

    public static func backgroundTurnStarted(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .backgroundTurnStarted)
    }

    public static func processingStarted(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .processingStarted)
    }

    public static func processingFinished(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .processingFinished)
    }

    public static func userCancelled(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .userCancelled)
    }

    public static func userPromptSubmitted(sessionId: UUID, prompt: String) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .userPromptSubmitted(prompt: prompt))
    }

    // MARK: - Tools

    public static func toolStarted(sessionId: UUID, tool: ToolInfo) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .toolStarted(tool: tool))
    }

    public static func toolFinished(sessionId: UUID, tool: ToolInfo, success: Bool) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .toolFinished(tool: tool, success: success))
    }

    // MARK: - Permissions

    public static func permissionRequested(sessionId: UUID, permission: PermissionInfo) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .permissionRequested(permission: permission))
    }

    public static func permissionResponded(sessionId: UUID, requestId: String, granted: Bool, always: Bool) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .permissionResponded(requestId: requestId, granted: granted, always: always))
    }

    // MARK: - Cross-session messaging

    public static func peerMessage(sessionId: UUID, message: PeerMessageInfo) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .peerMessage(message: message))
    }

    public static func peerMessageHeld(sessionId: UUID, isHeld: Bool) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .peerMessageHeld(isHeld: isHeld))
    }

    public static func folderTrustPending(sessionId: UUID, isPending: Bool) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .folderTrustPending(isPending: isPending))
    }

    // MARK: - Sessions

    public static func agentSessionStarted(sessionId: UUID, info: AgentStartInfo) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .agentSessionStarted(info: info))
    }

    public static func agentSessionEnded(sessionId: UUID, reason: String?) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .agentSessionEnded(reason: reason))
    }

    public static func subagentFinished(sessionId: UUID, subagentId: String) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .subagentFinished(subagentId: subagentId))
    }

    public static func subagentActivity(sessionId: UUID, activity: SubagentActivity) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .subagentActivity(activity: activity))
    }

    public static func compactingStarted(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .compactingStarted)
    }

    public static func compactingFinished(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .compactingFinished)
    }

    // MARK: - Replies

    public static func agentResponse(text: String, sessionId: UUID, itemId: String? = nil) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .agentResponse(text: text, itemId: itemId))
    }

    public static func userMessage(text: String, sessionId: UUID, messageId: String, source: MessageSource, isVoice: Bool = false) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .userMessage(text: text, messageId: messageId, source: source, isVoice: isVoice))
    }

    public static func userMessageAck(sessionId: UUID, messageId: String, status: MessageAckStatus) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .userMessageAck(messageId: messageId, status: status))
    }

    // MARK: - UI and App State

    public static func status(message: String) -> AppEvent {
        AppEvent(sessionId: nil, type: .status(message: message))
    }

    public static func error(message: String) -> AppEvent {
        AppEvent(sessionId: nil, type: .error(message: message))
    }

    public static func sessionChanged(sessionId: UUID, previousSessionId: UUID? = nil) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .sessionChanged(previousSessionId: previousSessionId))
    }

    public static var sessionsUpdated: AppEvent {
        AppEvent(sessionId: nil, type: .sessionsUpdated)
    }

    public static func sessionClosed(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .sessionClosed)
    }

    public static func sessionStarting(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .sessionStarting)
    }

    public static func terminalUserInput(sessionId: UUID) -> AppEvent {
        AppEvent(sessionId: sessionId, type: .terminalUserInput)
    }
}
