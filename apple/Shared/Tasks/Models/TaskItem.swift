// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// One task of a project.

import Foundation
import SwiftUI

nonisolated public enum TaskPriority: Int, Codable, CaseIterable, Sendable {
    case high = 1     // P1, red
    case medium = 2   // P2, orange
    case none = 3

    public var color: Color {
        switch self {
        case .high: return .red
        case .medium: return .orange
        case .none: return .clear
        }
    }

    public var label: String {
        switch self {
        case .high: return "P1"
        case .medium: return "P2"
        case .none: return ""
        }
    }
}

/// A task's column on the board.
nonisolated public enum TaskStatus: Int, Codable, Sendable {
    case pending = 0
    case done = 1
    case inProgress = 3  // Raw value appended so older files decode

    /// 2 is a finished task the user had verified by hand, in older files.
    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        let raw = try container.decode(Int.self)
        guard let status = raw == 2 ? .done : TaskStatus(rawValue: raw) else {
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "unknown task status \(raw)")
        }
        self = status
    }

    public var icon: String {
        switch self {
        case .pending: return "circle"
        case .inProgress: return "circle.lefthalf.filled"
        case .done: return "checkmark.circle.fill"
        }
    }

    public var color: Color {
        switch self {
        case .pending: return .secondary
        case .inProgress: return .purple
        case .done: return .green
        }
    }
}

/// A task of a project, or of a session without one.
nonisolated public struct TaskItem: Identifiable, Codable, Equatable, Sendable {
    public let id: UUID
    public var title: String
    public var status: TaskStatus
    public var priority: TaskPriority
    public var createdAt: Date
    public var completedAt: Date?
    public var notes: String?
    /// What was done and how to verify it, written when the task is finished; `notes` holds the
    /// original requirement.
    public var resolution: String?
    /// Part of the project the task belongs to ("web", "app"…); nil = general.
    /// Free text: sessions usually all open at the project root, so the folder
    /// cannot tell the parts apart.
    public var area: String?
    /// The task has notes that its list left out, as the engine's long lists do: `notes` is nil.
    public var leavesNotesOut = false
    /// The start of a resolution that its list left out: `resolution` is nil.
    public var resolutionExcerpt: String?

    /// Whether `notes` and `resolution` are the task's: a list may leave them out, and
    /// `TaskStore.whole` gives them.
    public var isWhole: Bool { !leavesNotesOut && resolutionExcerpt == nil }
    public var hasNotes: Bool { leavesNotesOut || !(notes?.isEmpty ?? true) }

    /// Not finished yet: pending or in progress.
    public var isOpen: Bool { status != .done }

    public init(
        id: UUID = UUID(),
        title: String,
        status: TaskStatus = .pending,
        priority: TaskPriority = .none,
        createdAt: Date = Date(),
        completedAt: Date? = nil,
        notes: String? = nil,
        resolution: String? = nil,
        area: String? = nil,
        leavesNotesOut: Bool = false,
        resolutionExcerpt: String? = nil
    ) {
        self.id = id
        self.title = title
        self.status = status
        self.priority = priority
        self.createdAt = createdAt
        self.completedAt = completedAt
        self.notes = notes
        self.resolution = resolution
        self.area = Self.normalizedArea(area)
        self.leavesNotesOut = leavesNotesOut
        self.resolutionExcerpt = resolutionExcerpt
    }

    // MARK: - Older format (isCompleted: Bool)

    private enum CodingKeys: String, CodingKey {
        case id, title, status, priority, createdAt, completedAt, notes, resolution, area
        case isCompletedLegacy = "isCompleted"
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(UUID.self, forKey: .id)
        title = try container.decode(String.self, forKey: .title)
        priority = try container.decode(TaskPriority.self, forKey: .priority)
        createdAt = try container.decode(Date.self, forKey: .createdAt)
        completedAt = try container.decodeIfPresent(Date.self, forKey: .completedAt)
        notes = try container.decodeIfPresent(String.self, forKey: .notes)
        resolution = try container.decodeIfPresent(String.self, forKey: .resolution)
        area = Self.normalizedArea(try container.decodeIfPresent(String.self, forKey: .area))

        if let status = try container.decodeIfPresent(TaskStatus.self, forKey: .status) {
            self.status = status
        } else if let isCompleted = try container.decodeIfPresent(Bool.self, forKey: .isCompletedLegacy) {
            self.status = isCompleted ? .done : .pending
        } else {
            self.status = .pending
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(id, forKey: .id)
        try container.encode(title, forKey: .title)
        try container.encode(status, forKey: .status)
        try container.encode(priority, forKey: .priority)
        try container.encode(createdAt, forKey: .createdAt)
        try container.encodeIfPresent(completedAt, forKey: .completedAt)
        try container.encodeIfPresent(notes, forKey: .notes)
        try container.encodeIfPresent(resolution, forKey: .resolution)
        try container.encodeIfPresent(area, forKey: .area)
    }
}

// MARK: - Areas

nonisolated extension TaskItem {
    /// Trimmed label, or nil when empty.
    public static func normalizedArea(_ raw: String?) -> String? {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else { return nil }
        return trimmed
    }

    public static func sameArea(_ a: String?, _ b: String?) -> Bool {
        switch (normalizedArea(a), normalizedArea(b)) {
        case (nil, nil): return true
        case let (x?, y?): return x.caseInsensitiveCompare(y) == .orderedSame
        default: return false
        }
    }
}

/// What a session's task list shows: its area plus the general tasks, or
/// every task of the project when the session has no area.
nonisolated public struct TaskAreaFilter: Equatable, Sendable {
    public let area: String?

    public init(area: String?) {
        self.area = TaskItem.normalizedArea(area)
    }

    public static let all = TaskAreaFilter(area: nil)

    public func includes(_ task: TaskItem) -> Bool {
        guard area != nil, task.area != nil else { return true }
        return TaskItem.sameArea(task.area, area)
    }
}

/// Which tasks a board shows.
nonisolated enum TaskBoardScope: Equatable, Sendable {
    case all
    /// Exactly one area; nil = only the general tasks.
    case area(String?)

    /// Whether it shows the tasks of `area`.
    func includes(area: String?) -> Bool {
        switch self {
        case .all: true
        case .area(let selected): TaskItem.sameArea(area, selected)
        }
    }

    /// The chip would repeat what the filter already says.
    func showsChip(for area: String) -> Bool {
        if case .area(let selected) = self { return !TaskItem.sameArea(selected, area) }
        return true
    }

    func isSelected(_ other: TaskBoardScope) -> Bool {
        switch (self, other) {
        case let (.area(a), .area(b)): TaskItem.sameArea(a, b)
        default: self == other
        }
    }
}

/// How many finished tasks an area has (nil: the general ones).
nonisolated struct FinishedTaskCount: Equatable, Sendable {
    let area: String?
    let count: Int
}

/// The finished tasks a list is loaded with, the last finished first: `total` at least, and as
/// many as it takes for `shown` of them to be in `scope`.
nonisolated struct FinishedTasksWish: Equatable, Sendable {
    /// How many a board starts with, and how many «Ver más» adds.
    static let step = 50

    var total = step
    var scope = TaskBoardScope.all
    var shown = 0
}

/// Who owns a task list: a project, or a session without one (the
/// orchestrator, or one moved out of its project).
nonisolated public enum TaskScope: Hashable, Sendable {
    case project(UUID)
    case session(UUID)

    public init(projectId: UUID?, sessionId: UUID) {
        if let projectId {
            self = .project(projectId)
        } else {
            self = .session(sessionId)
        }
    }
}
