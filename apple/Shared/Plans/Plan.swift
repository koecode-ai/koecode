// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A project's plan: a tree of steps that agents do, which the engine runs and the app shows
// (`Plan+Steps.swift`). Every change is the engine's; the app reads the plan and sends the
// user's actions.

import Foundation
import KoeWire

struct Plan: Codable, Identifiable, Equatable, Sendable {
    let id: UUID
    var projectId: UUID
    /// Sequential per project: "Plan 0", "Plan 1"…
    var number: Int
    var title: String
    var goal: String
    var status: PlanStatus
    var createdAt: Date
    var startedAt: Date?
    var finishedAt: Date?
    /// Set when the plan is started: its branch and worktrees.
    var run: PlanRunInfo?
    /// Time the Mac slept while the plan ran (its agents frozen meanwhile), for the plan header.
    var sleepTime: TimeInterval?
    /// Its steps, as the engine lists them (each without its brief, contract, handoff and
    /// verdict, which `plan.step` gives); nil or empty while it has none.
    var steps: [PlanStep]?
    /// A step of it changed files that no review covers.
    var unreviewed: Bool?
    /// The ids of those steps, in the plan's order (`Plan.unreviewed_steps`); nil when there
    /// is none.
    var unreviewedSteps: [String]?
    /// What its agents spent so far, as the engine adds it up over its steps; nil before any
    /// was launched.
    var spend: PlanSpend?

    /// A plan as the engine has it (its id included).
    init(engineId id: UUID, projectId: UUID, number: Int, title: String, goal: String, status: PlanStatus,
         createdAt: Date) {
        self.id = id
        self.projectId = projectId
        self.number = number
        self.title = title
        self.goal = goal
        self.status = status
        self.createdAt = createdAt
    }
}

enum PlanStatus: String, Codable, CaseIterable, Sendable {
    /// `completed`: every step settled, its branch waiting to be reviewed and
    /// integrated. `merged` ("integrado"): the branch is in the user's branch.
    case drafting, running, paused, needsAttention, completed, merged, aborted, archived

    /// Still being defined or carried out. A project may have several open
    /// plans; launched ones may not share folders.
    var isOpen: Bool {
        switch self {
        case .drafting, .running, .paused, .needsAttention: true
        case .completed, .merged, .aborted, .archived: false
        }
    }

    /// Launched and holding worktrees: its folders are taken.
    var holdsFolders: Bool {
        self == .running || self == .paused || self == .needsAttention
    }

    /// Order of open plans, most in need of the user first.
    var openRank: Int {
        switch self {
        case .needsAttention: 0
        case .running: 1
        case .paused: 2
        case .drafting: 3
        case .completed, .merged, .aborted, .archived: 4
        }
    }
}
