// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The one rule of the chat's work thread: the chat's rows as the blocks
/// the views draw, the same for the Mac, the iPad and the iPhone. Pure: no SwiftUI, no state.
/// Its cases are the common table `../assets/chat-thread/cases.json`, which the desktop and
/// Android follow too.
public enum ChatThread {
    static func visibleOutput(_ output: ThreadToolOutput?) -> String? {
        guard let text = output?.text, !text.allSatisfy(\.isWhitespace) else { return nil }
        return text
    }

    /// The blocks of a chat's rows, in order. `working`: the last turn is in course (what draws
    /// «thinking», `isThinking`).
    public static func blocks(of messages: [ChatMessage], working: Bool) -> [ChatThreadBlock] {
        let rows = messages.filter { $0.type != .thinking }
        // A permission goes with its call when the chat has it: pending, it takes the call's
        // place; answered, it is part of the call's step.
        let callIds = Set(rows.filter { isCall($0) }.map(\.id))
        var permissionOfCall: [String: ChatMessage] = [:]
        for row in rows {
            if let toolUseId = permission(of: row)?.toolUseId, callIds.contains(toolUseId) {
                permissionOfCall[toolUseId] = row
            }
        }
        var turns: [[ChatMessage]] = []
        for row in rows {
            if turns.isEmpty || startsTurn(row) { turns.append([row]) } else { turns[turns.count - 1].append(row) }
        }
        var blocks: [ChatThreadBlock] = []
        for (index, turn) in turns.enumerated() {
            var rule = Turn(rows: turn, inCourse: working && index == turns.count - 1,
                            callIds: callIds, permissionOfCall: permissionOfCall)
            blocks += rule.blocks()
        }
        return blocks
    }

    /// A user prompt, or a message from another session that the agent answers in a turn of its
    /// own (not a subagent's report, which is part of the turn that launched it).
    static func startsTurn(_ row: ChatMessage) -> Bool {
        switch row.type {
        case .user: return true
        case .peer(_, let outgoing): return !outgoing && !row.isSubagentReport
        default: return false
        }
    }

    /// A call of the main agent drawn as a step. A call with a subagent's card or blocked by the
    /// agent's automatic mode is drawn as a row.
    static func isCall(_ row: ChatMessage) -> Bool {
        guard case .tool = row.type else { return false }
        return row.subagent == nil && row.denialReason == nil
    }

    static func permission(of row: ChatMessage) -> ThreadPermission? {
        if case .permission(let permission)? = row.threadItem { return permission }
        return nil
    }

    /// One turn's blocks.
    private struct Turn {
        let rows: [ChatMessage]
        let inCourse: Bool
        let callIds: Set<String>
        let permissionOfCall: [String: ChatMessage]

        private var out: [ChatThreadBlock] = []
        private var steps: [ChatThreadStep] = []
        private var stepCount = 0
        private var hasAgent = false
        private var waits = false
        private var thinking = false

        init(rows: [ChatMessage], inCourse: Bool, callIds: Set<String>, permissionOfCall: [String: ChatMessage]) {
            self.rows = rows
            self.inCourse = inCourse
            self.callIds = callIds
            self.permissionOfCall = permissionOfCall
        }

        mutating func blocks() -> [ChatThreadBlock] {
            for row in rows { add(row) }
            flush()
            // While the turn waits on a permission, the card is what the user sees.
            if let first = rows.first, let last = rows.last, (inCourse && !waits) || (!inCourse && hasAgent) {
                out.append(.meta(ChatThreadTurnMeta(id: "meta-\(first.id)", start: first.timestamp,
                                                       end: last.timestamp, steps: stepCount,
                                                       working: inCourse, thinking: inCourse && thinking)))
            }
            return out
        }

        private mutating func flush() {
            guard !steps.isEmpty else { return }
            out.append(.steps(steps))
            steps = []
        }

        private mutating func cut(_ block: ChatThreadBlock) {
            flush()
            out.append(block)
        }

        private mutating func add(_ row: ChatMessage) {
            switch row.type {
            case .user:
                cut(.user(row))
            case .assistant:
                hasAgent = true
                cut(.text(row))
            case .tool where ChatThread.isCall(row):
                addCall(row)
            case .tool:
                hasAgent = true
                stepCount += 1
                cut(.row(row))
            case .threadItem:
                addThreadItem(row)
            case .thinking:
                break
            default:
                cut(.row(row))
            }
        }

        private mutating func addThreadItem(_ row: ChatMessage) {
            switch row.threadItem {
            case .thought(let thought)?:
                hasAgent = true
                thinking = thought.durationMs == nil
            case .files?:
                break
            case .permission(let permission)?:
                // With its call, it is drawn where the call is.
                if let toolUseId = permission.toolUseId, callIds.contains(toolUseId) { return }
                hasAgent = true
                stepCount += 1
                if permission.isPending {
                    waits = true
                    cut(.permission(ChatThreadPendingPermission(permission: row, call: nil)))
                } else {
                    steps.append(.permission(row))
                }
            case .plan?, nil:
                // The plan is the bar above the composer.
                break
            }
        }

        private mutating func addCall(_ row: ChatMessage) {
            hasAgent = true
            stepCount += 1
            let permission = permissionOfCall[row.id]
            if let permission, ChatThread.permission(of: permission)?.isPending == true {
                waits = true
                cut(.permission(ChatThreadPendingPermission(permission: permission, call: row)))
                return
            }
            if permission == nil, Self.groups(row) {
                if case .group(let group)? = steps.last {
                    steps[steps.count - 1] = .group(group.adding(row))
                } else {
                    steps.append(.group(ChatThreadGroup(calls: [row])))
                }
                return
            }
            steps.append(.tool(ChatThreadToolStep(call: row, permission: permission, opensByDefault: Self.opens(row))))
        }

        /// Reads and searches that did not fail join their neighbours; a call without `kind` never.
        private static func groups(_ row: ChatMessage) -> Bool {
            guard let kind = row.toolThread?.kind, kind == .read || kind == .search else { return false }
            if case .tool(_, let success) = row.type, !success, row.isComplete { return false }
            return true
        }

        /// Everything starts folded with its counts in sight: only a call that failed starts
        /// open, on its output. Nothing to show, nothing to open.
        private static func opens(_ row: ChatMessage) -> Bool {
            guard row.isComplete, ChatThread.visibleOutput(row.toolThread?.output) != nil,
                  case .tool(_, let success) = row.type else { return false }
            return !success
        }
    }
}

/// A block of the work thread: what one view draws. Blocks carry rows and data, never texts.
nonisolated public enum ChatThreadBlock: Equatable, Identifiable, Sendable {
    /// A user prompt, in its bubble.
    case user(ChatMessage)
    /// The agent's text, without a bubble.
    case text(ChatMessage)
    /// A permission waiting for the user, where its call is.
    case permission(ChatThreadPendingPermission)
    /// What the agent did between two of the others: one row per step.
    case steps([ChatThreadStep])
    /// The end of a turn: its time and steps, or that it is still working.
    case meta(ChatThreadTurnMeta)
    /// Any other row, drawn as it is: another session's message, Koe's, a subagent's card, a
    /// status line, a call blocked by the automatic mode.
    case row(ChatMessage)

    public var id: String {
        switch self {
        case .user(let row), .text(let row), .row(let row): return row.id
        case .permission(let pending): return pending.permission.id
        case .steps(let steps): return "steps-\(steps.first?.id ?? "")"
        case .meta(let meta): return meta.id
        }
    }
}

/// A pending permission and the call it asks for, when the chat has it (its command, its diff).
nonisolated public struct ChatThreadPendingPermission: Equatable, Sendable {
    /// The `.threadItem` row with its `.permission`.
    public let permission: ChatMessage
    public let call: ChatMessage?
}

/// One step of the thread.
nonisolated public enum ChatThreadStep: Equatable, Identifiable, Sendable {
    /// Consecutive reads and searches.
    case group(ChatThreadGroup)
    /// One call, with the permission it asked and was answered, if any.
    case tool(ChatThreadToolStep)
    /// An answered permission whose call the chat does not have.
    case permission(ChatMessage)

    public var id: String {
        switch self {
        case .group(let group): return group.id
        case .tool(let step): return step.call.id
        case .permission(let row): return row.id
        }
    }

    /// The chat items to ask for whole while the step is open: what it shows of their input is clipped.
    var clippedItems: [String] {
        switch self {
        case .group(let group): return group.calls.compactMap(\.clippedItem)
        case .tool(let step): return step.call.toolThread?.kind == .execute ? [step.call.clippedItem].compactMap(\.self) : []
        case .permission: return []
        }
    }
}

/// Reads and searches in a row: «Leyó 3 archivos y buscó «X»».
nonisolated public struct ChatThreadGroup: Equatable, Sendable {
    public let calls: [ChatMessage]

    init(calls: [ChatMessage]) {
        self.calls = calls
    }

    public var id: String { "group-\(calls.first?.id ?? "")" }
    public var reads: Int { calls.filter { $0.toolThread?.kind == .read }.count }
    public var searches: [ChatMessage] { calls.filter { $0.toolThread?.kind == .search } }

    func adding(_ call: ChatMessage) -> ChatThreadGroup {
        ChatThreadGroup(calls: calls + [call])
    }
}

/// One call drawn as a step.
nonisolated public struct ChatThreadToolStep: Equatable, Sendable {
    /// The `.tool` row.
    public let call: ChatMessage
    /// The answered permission's `.threadItem` row, when the call asked one.
    public let permission: ChatMessage?
    /// It starts open: only a call that failed, with its output.
    public let opensByDefault: Bool
}

/// The end of a turn.
nonisolated public struct ChatThreadTurnMeta: Equatable, Sendable {
    public let id: String
    /// The turn's prompt, or its first row.
    public let start: Date
    /// Its last row.
    public let end: Date
    /// Every call and every permission without a call.
    public let steps: Int
    /// The turn is in course: «Trabajando · 1 min 4 s», counted from `start`.
    public let working: Bool
    public let thinking: Bool
}
