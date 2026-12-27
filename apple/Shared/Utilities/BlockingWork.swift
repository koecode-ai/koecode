// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Blocking work (a child process waited with `waitUntilExit`, slow file
// I/O) awaited from async code without holding a thread of Swift's
// cooperative pool.

import Foundation

/// `Task.detached { … }.value` runs its body on the cooperative pool, which
/// has about one thread per core. A body that waits for a process parks one
/// of them for as long as the process runs, and a few at once (a `git` check
/// per open session) hold them all and stop every async task in the app. A GCD
/// thread costs nothing to the pool and GCD adds threads when some are blocked.
enum BlockingWork {
    static func run<T>(qos: DispatchQoS.QoSClass = .userInitiated, _ work: @escaping @Sendable () -> T) async -> T {
        await withCheckedContinuation { continuation in
            #if DEBUG
            HealthCounters.blockingWorkQueued()
            #endif
            DispatchQueue.global(qos: qos).async {
                #if DEBUG
                defer { HealthCounters.blockingWorkFinished() }
                #endif
                continuation.resume(returning: work())
            }
        }
    }

    static func run<T>(qos: DispatchQoS.QoSClass = .userInitiated, _ work: @escaping @Sendable () throws -> T) async throws -> T {
        try await withCheckedThrowingContinuation { continuation in
            #if DEBUG
            HealthCounters.blockingWorkQueued()
            #endif
            DispatchQueue.global(qos: qos).async {
                #if DEBUG
                defer { HealthCounters.blockingWorkFinished() }
                #endif
                continuation.resume(with: Result { try work() })
            }
        }
    }
}
