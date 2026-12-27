// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared service that processes events and updates AppState.
// Used by iOS and macOS to keep the chat in sync.
//
// This handler is the only entry point for updating the chat.
// Every method requires sessionId: processing is independent of which
// session the user is viewing.

import Foundation
import Combine

/// Writes the session's events into its chat in `AppState`.
@MainActor
@Observable
public class ChatEventHandler: ChatEventHandlerProtocol {
    private weak var appState: AppState?

    public init(appState: AppState) {
        self.appState = appState
    }

    // MARK: - Direct Message Operations

    public func addUserMessage(sessionId: UUID, id: String, text: String, status: MessageStatus = .sending) {
        let message = ChatMessage(
            id: id,
            text: text,
            type: .user,
            timestamp: Date(),
            status: status
        )
        appState?.appendMessageBeforeThinking(message, for: sessionId)
    }

    /// Adds an assistant's message. Its row takes the engine's item id, the one the history
    /// gives it too, so what was heard of it (`lastHeardAssistantMessageId`) still names it once
    /// the chat is loaded again.
    public func addAssistantMessage(sessionId: UUID, text: String, id: String?) {
        appState?.markPendingAsDelivered(for: sessionId)
        let message = ChatMessage(id: id ?? UUID().uuidString, text: text, type: .assistant, timestamp: Date())
        appState?.appendMessageBeforeThinking(message, for: sessionId)
    }

    public func addInfoMessage(sessionId: UUID, text: String) {
        let message = ChatMessage(text: text, type: .info, timestamp: Date())
        appState?.appendMessageBeforeThinking(message, for: sessionId)
    }

    /// Adds a message from or to another session.
    public func addPeerMessage(sessionId: UUID, _ peer: PeerMessageInfo) {
        guard !(appState?.containsMessage(id: peer.id, for: sessionId) ?? false) else { return }
        appState?.appendMessageBeforeThinking(.peer(peer), for: sessionId)
    }

    public func addToolMessage(sessionId: UUID, _ message: ChatMessage) {
        guard !(appState?.containsMessage(id: message.id, for: sessionId) ?? false) else { return }
        appState?.appendMessageBeforeThinking(message, for: sessionId)
    }

    /// Completes the row of a tool that ended, or adds it when it is missing.
    public func updateToolMessage(
        sessionId: UUID,
        id: String,
        toolName: String,
        text: String,
        success: Bool,
        diffData: AgentDiffData?,
        toolDetailData: ToolDetailData?,
        autoApproved: Bool = false,
        denialReason: String? = nil,
        thread: ToolThreadData? = nil,
        clippedItem: String? = nil
    ) {
        let messages = appState?.messages(for: sessionId) ?? []
        if let index = messages.firstIndex(where: { $0.id == id }) {
            let oldMsg = messages[index]
            // A SendMessage call shown as a peer message stays one when the tool ends.
            if oldMsg.type.isPeer {
                return
            }
            let toolName = oldMsg.type.toolName ?? "Tool"
            var newMsg = ChatMessage(
                id: id,
                text: text,
                type: .tool(name: toolName, success: success),
                timestamp: oldMsg.timestamp,
                isComplete: true,
                diffData: diffData,
                toolDetailData: toolDetailData,
                status: oldMsg.status
            )
            newMsg.subagent = oldMsg.subagent
            // The start may be the only revision that told it (a catch-up after the engine marked it).
            newMsg.autoApproved = autoApproved || oldMsg.autoApproved
            // A later revision of the same denial may bring the reason, or a newer one.
            newMsg.denialReason = success ? nil : (denialReason ?? oldMsg.denialReason)
            newMsg.toolThread = thread
            newMsg.clippedItem = clippedItem
            appState?.replaceMessage(id: id, for: sessionId, with: newMsg)
        } else {
            // A blocked child call can arrive without a start row. Only its ID identifies it.
            var newMsg = ChatMessage(
                id: id,
                text: text,
                type: .tool(name: toolName, success: success),
                timestamp: Date(),
                isComplete: true,
                diffData: diffData,
                toolDetailData: toolDetailData
            )
            newMsg.autoApproved = autoApproved
            newMsg.denialReason = success ? nil : denialReason
            newMsg.toolThread = thread
            newMsg.clippedItem = clippedItem
            appState?.appendMessageBeforeThinking(newMsg, for: sessionId)
        }
    }

    /// A later revision of a call still running: its row changes in place, keeping the card and
    /// the mark it carries. A row already finished, or not shown, stays as it is.
    public func updateRunningToolMessage(sessionId: UUID, _ message: ChatMessage) {
        appState?.updateMessage(id: message.id, for: sessionId) { shown in
            guard !shown.isComplete, case .tool = shown.type else { return }
            var changed = message
            changed.subagent = shown.subagent
            changed.autoApproved = message.autoApproved || shown.autoApproved
            shown = changed
        }
    }

    /// A work thread's row (`ChatMessage.thread`): replaced in place under its id, or added.
    public func upsertThreadMessage(sessionId: UUID, _ message: ChatMessage) {
        if appState?.containsMessage(id: message.id, for: sessionId) == true {
            appState?.replaceMessage(id: message.id, for: sessionId, with: message)
        } else {
            appState?.appendMessageBeforeThinking(message, for: sessionId)
        }
    }

    /// Use the launch row only when the agent supplied that link.
    public func updateSubagentActivity(sessionId: UUID, _ activity: SubagentActivity) {
        appState?.showSubagent(activity, in: sessionId)
    }

    public func updateMessageStatus(sessionId: UUID, messageId: String, status: MessageStatus) {
        appState?.updateMessageStatus(messageId: messageId, for: sessionId, status: status)
    }

    public func markPendingAsDelivered(sessionId: UUID) {
        appState?.markPendingAsDelivered(for: sessionId)
    }

    // MARK: - Thinking Indicator

    public func showThinking(sessionId: UUID) {
        appState?.showThinking(for: sessionId)
    }

    public func hideThinking(sessionId: UUID) {
        appState?.hideThinking(for: sessionId)
    }

    // MARK: - Session Management

    public func clearMessages(sessionId: UUID) {
        appState?.clearMessages(for: sessionId)
    }
}


extension AppState {
    /// A launch result can arrive after the child's first independent card.
    /// Keep a standalone card when the launch is outside the loaded page.
    func showSubagent(_ activity: SubagentActivity, in sessionId: UUID) {
        let linked = !activity.toolUseId.isEmpty && containsMessage(id: activity.toolUseId, for: sessionId)
        let id = linked ? activity.toolUseId : activity.agentId
        if linked && id != activity.agentId && containsMessage(id: activity.agentId, for: sessionId) {
            updateSession(sessionId) { session in
                session.messages.removeAll { $0.id == activity.agentId && $0.subagent != nil }
            }
        }
        if containsMessage(id: id, for: sessionId) {
            updateMessage(id: id, for: sessionId) { row in
                row.subagent = activity
                if !linked { row.isComplete = !activity.isRunning }
            }
        } else {
            appendMessageBeforeThinking(.subagentCard(activity), for: sessionId)
        }
    }
}
