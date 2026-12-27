// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the app reads of a plan's run: where its
// agents work and its disk. The engine runs the plan and makes every change.

import Foundation
import KoeWire

/// Where a running plan's agents work: a git worktree per repository on the
/// plan's own branch, so the user's working tree and branch are never touched.
struct PlanRunInfo: Codable, Equatable, Sendable {
    var branch: String
    /// The paths of the plan's worktrees, one per repository, on `branch`.
    var worktrees: [String]
    /// The paths of the own copies of the steps that work apart from the others, so they build
    /// in parallel. Their work is merged into the plan branch.
    var lanes: [String] = []
    /// The plan's owner, whom its stops wait for: a session, Koe or the user. Nil when
    /// the engine does not tell it.
    var owner: PlanOwnerKind?
    /// The plan's disk: what is free and the minimum the engine keeps free. Nil until the engine
    /// measured it.
    var disk: Disk?
    var holds: [PlanAgentHold]?

    /// A launched plan's disk, as the engine measured it (PlanDisk): before
    /// starting an agent it estimates what its build adds and keeps
    /// `minFreeBytes` free; a step that does not fit waits for another
    /// agent's end, and when not even one fits the plan is paused.
    struct Disk: Codable, Equatable, Sendable {
        var freeBytes: Int64
        var minFreeBytes: Int64
        /// A ready step waits for disk.
        var waiting: Bool = false
        /// What the next agent's build is estimated to add, while waiting
        /// or after a pause for disk.
        var needBytes: Int64?

        /// The plan was paused for lack of disk: a paused plan whose disk
        /// still records the estimate that did not fit.
        func pausedForDisk(_ status: PlanStatus) -> Bool {
            status == .paused && !waiting && needBytes != nil
        }
    }
}

extension PlanAgentHold {
    var explanation: String {
        guard cause == .network, let retryAt else { return EngineText.display(text) }
        let name: String
        if case .string(let displayName) = text.args?["agent"] { name = displayName }
        else { name = agent }
        let date = Date(timeIntervalSince1970: Double(retryAt) / 1000)
        return L10n.planHoldNetwork(agent: name, retryAt: date.formatted(date: .omitted, time: .shortened))
    }
}
