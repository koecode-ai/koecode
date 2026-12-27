// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The session's pending permission as the thread's card draws it: what it asks, its buttons with the one the voice chose, and Koe's
/// note. The session's state, not the chat's rows, says whether a permission is pending and what
/// it offers: the two come apart, so the state can say it before its item is in the chat, and an
/// answered one's item can arrive after the state moved on.
nonisolated struct ThreadPendingPermission: Equatable, Sendable {
    /// The request as a thread item: its tool, call, message and options.
    let permission: ThreadPermission
    /// Its buttons, what each one answers, and the one the voice highlights.
    let card: PermissionCard
    let routing: PendingRequestRouting
}

extension ChatThread {
    /// The id of the row `rows(_:pending:)` adds for a pending permission the chat has no item of.
    static let sessionPermissionRowId = "session-pending-permission"

    /// The chat's rows with the session's pending permission in them. With its
    /// item in the chat, the rows are left as they are; until it arrives, the
    /// request goes at the end of the chat as that item, so the rule
    /// (`blocks(of:working:)`) cuts the thread there and the card is drawn in it.
    static func rows(_ messages: [ChatMessage], pending: ThreadPermission?) -> [ChatMessage] {
        guard let pending else { return messages }
        let hasItem = messages.contains { row in
            guard let item = permission(of: row), item.isPending else { return false }
            return item.requestId == pending.requestId
        }
        if hasItem { return messages }
        let item = ChatThreadItem(id: sessionPermissionRowId, timestamp: messages.last?.timestamp ?? Date(),
                                  payload: .permission(pending))
        return messages + [.thread(item)]
    }

    /// The blocks the chat draws: the rule over `messages` with the session's pending permission
    /// in them (`rows(_:pending:)`). The one composition of the thread: the chat view calls it,
    /// and the tests check what it gives.
    public static func blocks(of messages: [ChatMessage], pending: ThreadPermission?, working: Bool) -> [ChatThreadBlock] {
        blocks(of: rows(messages, pending: pending), working: working)
    }

    /// The block the session's pending permission card goes in: the last pending one. An earlier
    /// one is an item the engine has not closed yet, and draws nothing. None while the session
    /// waits on no permission (`waiting` false): a pending item then has its answer on the way.
    static func cardBlockId(in blocks: [ChatThreadBlock], waiting: Bool) -> String? {
        guard waiting else { return nil }
        return blocks.last { if case .permission = $0 { return true } else { return false } }?.id
    }
}
