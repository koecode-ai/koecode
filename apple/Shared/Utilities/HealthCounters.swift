// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Load gauges that macOS's HealthMonitor reads (developer builds only).

#if DEBUG
import Synchronization

/// Atomics, so reading them never waits on the actor or queue they count.
nonisolated enum HealthCounters {
    private static let blockingWork = Atomic<Int>(0)

    /// BlockingWork jobs queued or running on GCD.
    static var blockingWorkInFlight: Int { blockingWork.load(ordering: .relaxed) }

    static func blockingWorkQueued() { blockingWork.add(1, ordering: .relaxed) }
    static func blockingWorkFinished() { blockingWork.subtract(1, ordering: .relaxed) }
}
#endif
