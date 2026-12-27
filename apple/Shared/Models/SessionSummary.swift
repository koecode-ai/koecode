// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The session row the shared lists (macOS and iOS/iPad) read, and the project filters of
// those lists.

import Foundation
import SwiftUI

// MARK: - Project Assignable

/// What belongs to a project (sessions, configurations…), so arrays can be filtered by it.
public protocol ProjectAssignable {
    var projectId: UUID? { get }
    /// The orchestrator belongs to no project but is not an orphan session
    /// either: lists pin it at the top.
    var isOrchestrator: Bool { get }
}

public extension ProjectAssignable {
    var isOrchestrator: Bool { false }
}

public extension Array where Element: ProjectAssignable {
    func forProject(_ projectId: UUID) -> [Element] {
        filter { $0.projectId == projectId }
    }

    /// Elements without a project, excluding the orchestrator
    var orphans: [Element] {
        filter { $0.projectId == nil && !$0.isOrchestrator }
    }

    var orchestrator: Element? {
        first { $0.isOrchestrator }
    }
}

public extension Array where Element: ProjectAssignable & Identifiable, Element.ID == UUID {
    /// The project's main session first (lists pin it), the rest in their order.
    func mainFirst(_ mainSessionId: UUID?) -> [Element] {
        guard let mainSessionId else { return self }
        return filter { $0.id == mainSessionId } + filter { $0.id != mainSessionId }
    }
}

// MARK: - Session Summary

/// A session as a list row shows it, built from its `SessionSnapshot`.
public struct SessionSummary: Identifiable, Equatable, Sendable, ProjectAssignable, BelledSession {
    public let id: UUID
    public let name: String
    public let path: String
    public let projectId: UUID?
    public let isRunning: Bool
    public let statusColor: String  // "green", "blue", "gray", etc.
    public let agentFinishedWhileAway: Bool
    public let isOrchestrator: Bool
    /// Koe looks after the session (its footprint): the row wears the fox.
    public private(set) var hasKoeFootprint = false
    /// Place in the Mac's session list.
    public let sortOrder: Int
    /// The session's agent, named on its row by the catalogue of its engine.
    private(set) var agent = SessionAgent(provider: nil)
    /// The engine's wait, which words the row's wait (a block names why).
    private(set) var engineWait: SessionWaitShown?

    public init(
        id: UUID,
        name: String,
        path: String,
        projectId: UUID?,
        isRunning: Bool,
        statusColor: String = "gray",
        agentFinishedWhileAway: Bool = false,
        isOrchestrator: Bool = false,
        sortOrder: Int = Int.max
    ) {
        self.id = id
        self.name = name
        self.path = path
        self.projectId = projectId
        self.isRunning = isRunning
        self.statusColor = statusColor
        self.agentFinishedWhileAway = agentFinishedWhileAway
        self.isOrchestrator = isOrchestrator
        self.sortOrder = sortOrder
    }

    /// Row for the shared session list built from the snapshot (the status
    /// colour is aggregated from events).
    public init(snapshot: SessionSnapshot) {
        self.init(
            id: snapshot.id,
            name: snapshot.name,
            path: snapshot.path,
            projectId: snapshot.projectId,
            isRunning: snapshot.isRunning,
            statusColor: snapshot.statusColorName,
            agentFinishedWhileAway: snapshot.agentFinishedWhileAway,
            isOrchestrator: snapshot.isOrchestrator,
            sortOrder: snapshot.sortOrder
        )
        agent = snapshot.agent
        engineWait = snapshot.engineWait
        hasKoeFootprint = snapshot.hasKoeFootprint
    }

    public var color: Color {
        switch statusColor {
        case "green": return .green
        case "blue": return .blue
        case "orange": return .orange
        case "red": return .red
        case "yellow": return .yellow
        default: return .gray
        }
    }
}

