// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

// The data of the chat's work thread as the app keeps it: built by
// `EngineSessionTranslator` from KoeWire's items, the same live and in the history, and carried
// on `ChatMessage`. Nonisolated, as `Shared/Engine` builds them.

/// What a tool call does (`ChatTool.kind`): its icon and how the thread draws it. A kind this
/// app does not know is `other`, as KoeWire asks.
nonisolated public enum ThreadToolKind: String, Equatable, Codable, Sendable, CaseIterable {
    case read, edit, delete, move, search, execute, think, fetch
    case switchMode = "switch_mode"
    case other
}

/// A file a tool call works on (`ToolLocation`): relative to the session's folder inside it,
/// absolute outside it.
nonisolated public struct ThreadLocation: Equatable, Codable, Sendable {
    public let path: String
    /// From 1, when the agent gave one.
    public let line: Int?

    public init(path: String, line: Int? = nil) {
        self.path = path
        self.line = line
    }
}

/// The tail of what a command printed (`ToolOutput`).
nonisolated public struct ThreadToolOutput: Equatable, Codable, Sendable {
    /// At most 40 lines, cleaned by the engine; may be empty.
    public let text: String
    /// The engine left out its start.
    public let truncated: Bool
    /// When the agent gave it (Claude Code does not).
    public let exitCode: Int?
    /// The signal that ended the command, when the agent gave it.
    public let signal: String?

    public init(text: String, truncated: Bool = false, exitCode: Int? = nil, signal: String? = nil) {
        self.text = text
        self.truncated = truncated
        self.exitCode = exitCode
        self.signal = signal
    }
}

/// What the thread knows of a tool call besides its name, input and diff. Nil on a call that
/// brings none of it (an old history): its row is the plain one.
nonisolated public struct ToolThreadData: Equatable, Codable, Sendable {
    /// Nil when the engine gave none: the row takes its icon from the name and is never grouped.
    public let kind: ThreadToolKind?
    public let locations: [ThreadLocation]
    /// On a finished `execute` call.
    public let output: ThreadToolOutput?
    /// Once the call ended; a call rebuilt from an agent's history may have none.
    public let durationMs: Int?
    /// What the call works on, whole, from its input when the agent gave it there: the command
    /// of an `execute` call, the pattern or query of a `search`, the address of a `fetch`. Nil
    /// otherwise, and for an ACP agent whose call's title (its name) already says it.
    public let subject: String?

    public init(kind: ThreadToolKind? = nil, locations: [ThreadLocation] = [], output: ThreadToolOutput? = nil,
                durationMs: Int? = nil, subject: String? = nil) {
        self.kind = kind
        self.locations = locations
        self.output = output
        self.durationMs = durationMs
        self.subject = subject
    }

    func with(subject: String?) -> ToolThreadData {
        ToolThreadData(kind: kind, locations: locations, output: output, durationMs: durationMs, subject: subject)
    }
}

/// A stretch of the agent's thinking (`ChatThought`).
nonisolated public struct ThreadThought: Equatable, Sendable {
    /// Empty when the agent hides its thinking.
    public let text: String
    /// Nil while the stretch is open («thinking»).
    public let durationMs: Int?

    public init(text: String, durationMs: Int? = nil) {
        self.text = text
        self.durationMs = durationMs
    }
}

/// One entry of the agent's plan (`ChatPlanEntry`).
nonisolated public struct ThreadPlanEntry: Equatable, Sendable {
    public enum Status: Equatable, Sendable {
        case pending, inProgress, completed
        /// A status this app does not know, kept.
        case other(String)
    }

    public let content: String
    public let status: Status
    /// `high`, `medium`, `low` or one this app does not know; nil when the agent gave none.
    public let priority: String?

    public init(content: String, status: Status, priority: String? = nil) {
        self.content = content
        self.status = status
        self.priority = priority
    }
}

/// One file a turn changed (`FileChange`).
nonisolated public struct ThreadFileChange: Equatable, Sendable {
    /// Relative to the session's folder.
    public let path: String
    /// As git names it (`modified`, `added`, `deleted`…); open text.
    public let status: String
    public let additions: Int
    public let deletions: Int

    public init(path: String, status: String, additions: Int, deletions: Int) {
        self.path = path
        self.status = status
        self.additions = additions
        self.deletions = deletions
    }
}

/// A permission request in the chat (`ChatPermission`), pending or answered.
nonisolated public struct ThreadPermission: Equatable, Sendable {
    public enum Outcome: Equatable, Sendable {
        case allowed, allowedAlways, denied
        /// The request closed and the engine does not know how (answered in the agent's own
        /// terminal, dropped by the agent).
        case closed
        /// An outcome this app does not know, kept: the request is answered.
        case other(String)
    }

    /// Which request it is (`request_id`).
    public let requestId: String
    /// The tool's name as the engine gives it.
    public let tool: String
    /// The call that asked; nil when the engine names none.
    public let toolUseId: String?
    /// What the agent asks, as text.
    public let message: String
    /// The request's options in their order; nil when it lists none.
    public let options: [PermissionChoice]?
    /// Nil while pending.
    public let outcome: Outcome?
    /// The option chosen, once answered with one.
    public let optionId: String?

    public init(requestId: String, tool: String, toolUseId: String? = nil, message: String, options: [PermissionChoice]? = nil,
                outcome: Outcome? = nil, optionId: String? = nil) {
        self.requestId = requestId
        self.tool = tool
        self.toolUseId = toolUseId
        self.message = message
        self.options = options
        self.outcome = outcome
        self.optionId = optionId
    }

    public var isPending: Bool { outcome == nil }
}

/// What a chat item of the work thread other than a tool call brings.
nonisolated public enum ChatThreadPayload: Equatable, Sendable {
    case thought(ThreadThought)
    /// The turn's plan, its entries whole: drawn in the bar above the composer, never in the thread.
    case plan([ThreadPlanEntry])
    /// The files the turn changed: the turn's summary.
    case files([ThreadFileChange])
    case permission(ThreadPermission)
}

/// A `thought`, `plan`, `files` or `permission` item of the chat, as one conversion gives it
/// for the live chat and the history (`EngineSessionTranslator.threadItem(of:)`).
nonisolated public struct ChatThreadItem: Equatable, Sendable {
    /// The item's id: its row's id, live and in the history.
    public let id: String
    /// When the engine created the item.
    public let timestamp: Date
    public let payload: ChatThreadPayload

    public init(id: String, timestamp: Date, payload: ChatThreadPayload) {
        self.id = id
        self.timestamp = timestamp
        self.payload = payload
    }
}
