// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Blocking work awaited through BlockingWork must leave Swift's cooperative
// pool free for the rest of the app's async tasks.

import Testing
import Foundation
@testable import KoeCode

@Suite("BlockingWork")
struct BlockingWorkTests {

    /// On the cooperative pool (about one thread per core) 48 waits of 2 s
    /// queue up and take ~10 s on a 10-core Mac; on GCD they run side by side.
    /// GCD gives a process at most 64 constrained threads
    /// (`kern.wq_max_constrained_threads`), and the test host keeps some of
    /// them busy, so 64 waits would need a second wave and take 4 s on GCD too.
    @Test("Many blocked waits run side by side instead of queueing on the pool")
    func waitsDoNotQueue() async {
        let start = ContinuousClock.now
        await withTaskGroup(of: Void.self) { group in
            for _ in 0..<48 {
                group.addTask {
                    await BlockingWork.run { Thread.sleep(forTimeInterval: 2) }
                }
            }
        }
        #expect(ContinuousClock.now - start < .seconds(4))
    }

    @Test("Errors thrown by the work reach the caller")
    func passesErrors() async {
        struct Failure: Error {}
        await #expect(throws: Failure.self) {
            try await BlockingWork.run { () throws -> Int in throw Failure() }
        }
    }
}
