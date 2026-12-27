// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared model for chat messages.
// Used on both iOS and macOS.

import Foundation
import KoeWire

/// Identity belongs to each attachment, even when two photos have identical bytes.
nonisolated struct ChatAttachment: Identifiable, Equatable, Sendable {
    let id = UUID()
    let image: PromptImage
}

// MARK: - Message Status (of the user's messages)

nonisolated public enum MessageStatus: Equatable, Sendable {
    case sending    // On its way
    case sent       // The engine has it
    case delivered  // The agent took it
    /// Written while the engine is away: it waits in the app's outbox (`PromptOutbox`) and goes
    /// out when the engine is back.
    case queued
    /// The outbox gave up on it: `PromptOutbox.timeToLive` passed without the engine. Never sent.
    case failed
    /// The user cancelled its turn before the agent read it (KoeWire `delivery: discarded`).
    /// Final: no later delivery rule turns it into `delivered`.
    case cancelled
}

// MARK: - Message Type

nonisolated public enum MessageType: Equatable, Sendable {
    case user
    case assistant
    case thinking
    case status
    case tool(name: String, success: Bool)  // `success`: whether it ended well
    case permission
    case info           // A line of the system
    /// Message from (`outgoing == false`) or to another Claude Code session.
    /// `name` is the other session; nil when the CLI gave none.
    case peer(name: String?, outgoing: Bool)
    /// An item of the work thread other than a tool call: a thought, the plan, the turn's files
    /// or a permission's card (`ChatMessage.threadItem`).
    case threadItem

    /// The tool's name, for a `.tool`.
    public var toolName: String? {
        if case .tool(let name, _) = self {
            return name
        }
        return nil
    }

    public var isPeer: Bool {
        if case .peer = self { return true }
        return false
    }
}

// MARK: - Chat Message

nonisolated public struct ChatMessage: Identifiable, Equatable, Sendable {
    public let id: String  // A UUID or a tool_use_id
    var imageIDs: [String] = []
    var pendingImages: [ChatAttachment] = []
    public var text: String
    public var type: MessageType
    public let timestamp: Date
    public var isComplete: Bool  // For tools: false while they run
    public var status: MessageStatus  // Only for the user's messages

    // The diff of an edit (Edit, Write)
    public var diffData: AgentDiffData?

    // What a query found (Read, Grep, Glob)
    public var toolDetailData: ToolDetailData?

    /// The card of the subagent this Agent call launched.
    public var subagent: SubagentActivity?

    /// A tool call the engine approved on its own: the row shows a discreet mark in place of a
    /// permission card.
    public var autoApproved = false

    /// Why the agent's own automatic mode blocked this tool call, verbatim as the engine gave
    /// it: the row says it was blocked and shows the reason. Nil keeps the plain failed row.
    public var denialReason: String?

    /// A subagent's message on a `.peer` row, above all its final report: a folded card.
    public var isSubagentReport = false

    /// Koe's message on a `.peer` row (`PeerMessageInfo.isKoe`): the bubble wears Koe's fox.
    public var isFromKoe = false

    /// On a `.tool` row: what the work thread knows of the call (kind, locations, output,
    /// duration); nil when the engine gave none of it.
    public var toolThread: ToolThreadData?

    /// On the row of a call: the chat item to ask for whole while its input is clipped (`ChatTool.input_truncated`).
    public var clippedItem: String?

    /// On a `.threadItem` row: the item.
    public var threadItem: ChatThreadPayload?

    // Backwards compatibility
    public var isUser: Bool { type == .user }
    public var isStatus: Bool {
        switch type {
        case .status, .tool, .info: return true
        default: return false
        }
    }

    public init(text: String, isUser: Bool, timestamp: Date, isStatus: Bool = false, status: MessageStatus = .delivered) {
        self.id = UUID().uuidString
        self.text = text
        self.timestamp = timestamp
        self.diffData = nil
        self.toolDetailData = nil
        self.isComplete = true
        self.status = isUser ? status : .delivered
        if isUser {
            self.type = .user
        } else if isStatus {
            self.type = .status
        } else {
            self.type = .assistant
        }
    }

    public init(id: String = UUID().uuidString, text: String, type: MessageType, timestamp: Date = Date(), isComplete: Bool = true, diffData: AgentDiffData? = nil, toolDetailData: ToolDetailData? = nil, status: MessageStatus = .delivered) {
        self.id = id
        self.text = text
        self.type = type
        self.timestamp = timestamp
        self.isComplete = isComplete
        self.diffData = diffData
        self.toolDetailData = toolDetailData
        self.status = type == .user ? status : .delivered
    }

    public static func == (lhs: ChatMessage, rhs: ChatMessage) -> Bool {
        lhs.id == rhs.id &&
        lhs.text == rhs.text && lhs.imageIDs == rhs.imageIDs && lhs.pendingImages == rhs.pendingImages &&
        lhs.type == rhs.type &&
        lhs.isComplete == rhs.isComplete &&
        lhs.diffData == rhs.diffData &&
        lhs.toolDetailData == rhs.toolDetailData &&
        lhs.subagent == rhs.subagent &&
        lhs.autoApproved == rhs.autoApproved &&
        lhs.denialReason == rhs.denialReason &&
        lhs.isSubagentReport == rhs.isSubagentReport &&
        lhs.isFromKoe == rhs.isFromKoe &&
        lhs.toolThread == rhs.toolThread &&
        lhs.clippedItem == rhs.clippedItem &&
        lhs.threadItem == rhs.threadItem &&
        lhs.status == rhs.status
    }
}

// MARK: - Rows of what the agent does

/// The one place a chat row is made from what the agent did, for the live events
/// (`ActionDispatcher`, `ChatEventHandler`) and for a chat history loaded from the engine
/// (`HostSessionFeed.messages(for:)`): both show the same thing.
public extension ChatMessage {
    /// A tool call's row text: the tool's name and what it works on.
    static func toolText(name: String, inputJSON: String?) -> String {
        "\(ToolHelper.displayName(name))\(ToolHelper.extractDetail(fromInputString: inputJSON, tool: name))"
    }

    /// Providers without a launch call id send an independent card keyed by the child.
    static func subagentCard(_ activity: SubagentActivity, timestamp: Date = Date()) -> ChatMessage {
        var row = ChatMessage(id: activity.agentId, text: activity.description ?? "",
                              type: .tool(name: activity.type, success: true),
                              timestamp: timestamp, isComplete: !activity.isRunning)
        row.subagent = activity
        return row
    }

    /// The row of a call of the main agent; a `SendMessage` shows as the message it sends.
    static func toolCall(name: String, inputJSON: String?, id: String, success: Bool, isComplete: Bool,
                         autoApproved: Bool = false, denialReason: String? = nil,
                         diffData: AgentDiffData? = nil, thread: ToolThreadData? = nil,
                         clippedItem: String? = nil, timestamp: Date = Date()) -> ChatMessage {
        if name == CrossSessionMessage.sendMessageToolName,
           let sent = CrossSessionMessage.outgoing(toolInputJSON: inputJSON, id: id) {
            var message = peer(sent, timestamp: timestamp)
            message.clippedItem = clippedItem
            return message
        }
        var message = ChatMessage(id: id, text: toolText(name: name, inputJSON: inputJSON),
                                  type: .tool(name: name, success: success), timestamp: timestamp, isComplete: isComplete,
                                  diffData: diffData)
        message.autoApproved = autoApproved
        message.denialReason = success ? nil : denialReason
        message.toolThread = thread
        message.clippedItem = clippedItem
        return message
    }

    /// Takes from `whole`, the same call with its whole input, what its input says; the rest may
    /// have moved on since it was asked for.
    mutating func takeInput(of whole: ChatMessage) {
        guard clippedItem != nil else { return }
        text = whole.text
        toolThread = toolThread?.with(subject: whole.toolThread?.subject)
        clippedItem = nil
    }

    /// The row of a work thread's item other than a tool call, under the item's id.
    static func thread(_ item: ChatThreadItem) -> ChatMessage {
        var message = ChatMessage(id: item.id, text: "", type: .threadItem, timestamp: item.timestamp)
        message.threadItem = item.payload
        return message
    }

    /// A message from or to another session.
    static func peer(_ peer: PeerMessageInfo, timestamp: Date = Date()) -> ChatMessage {
        var message = ChatMessage(id: peer.id, text: peer.text,
                                  type: .peer(name: peer.peerName, outgoing: peer.isOutgoing), timestamp: timestamp)
        message.isSubagentReport = peer.isSubagent
        message.isFromKoe = peer.isKoe
        return message
    }

    /// The line of an agent (re)start; nil for the restart after a compaction, which says nothing.
    static func agentStartLine(source: String?, model: String?) -> String? {
        guard source != "compact" else { return nil }
        var line = switch source {
        case "resume"?: L10n.sessionResumed
        case AgentStartInfo.attachSource?: L10n.sessionAttached
        default: L10n.sessionStarted
        }
        if let model { line += " · \(model)" }
        return line
    }
}
