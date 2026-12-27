// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A launched plan's disk (`PlanRunInfo.disk`): what the Plan tab shows
/// of it, read from the engine's plan.
final class PlanDiskTests: XCTestCase {
    private func wire(waiting: Bool? = nil, need: Int64? = nil) -> KoeWire.PlanRunInfo {
        var run = KoeWire.PlanRunInfo(branch: "plan/18-escritorio", worktrees: [])
        run.disk = KoeWire.PlanDisk(usedBytes: 23_500_000_000, freeBytes: 41_000_000_000, minFreeBytes: 20_000_000_000,
                                      waiting: waiting, needBytes: need, measuredAt: 1_762_707_100_000)
        return run
    }

    func testTheEnginesDiskReachesThePlan() throws {
        let disk = try XCTUnwrap(EnginePlanWire.run(wire(waiting: true, need: 9_000_000_000)).disk)
        XCTAssertEqual(disk.freeBytes, 41_000_000_000)
        XCTAssertEqual(disk.minFreeBytes, 20_000_000_000)
        XCTAssertTrue(disk.waiting)
        XCTAssertEqual(disk.needBytes, 9_000_000_000)

        // Not measured: none.
        XCTAssertNil(EnginePlanWire.run(KoeWire.PlanRunInfo(branch: "b", worktrees: [])).disk)
    }

    /// Paused for disk: a paused plan whose disk keeps the estimate that did not fit. A plan the
    /// user paused, or one waiting, is not.
    func testPausedForDisk() throws {
        let paused = try XCTUnwrap(EnginePlanWire.run(wire(need: 8_000_000_000)).disk)
        XCTAssertTrue(paused.pausedForDisk(.paused))
        XCTAssertFalse(paused.pausedForDisk(.running))
        XCTAssertFalse(try XCTUnwrap(EnginePlanWire.run(wire()).disk).pausedForDisk(.paused))
        XCTAssertFalse(try XCTUnwrap(EnginePlanWire.run(wire(waiting: true, need: 8_000_000_000)).disk).pausedForDisk(.paused))
    }

    /// The Plan tab's lines, in both languages, carry what is free and what is kept free.
    func testTheTabsLinesNameTheSizes() {
        for line in [L10n.planDiskWaiting(need: 9_000_000_000, free: 41_000_000_000, minimum: 20_000_000_000),
                     L10n.planDiskPaused(need: 9_000_000_000, free: 41_000_000_000, minimum: 20_000_000_000)] {
            XCTAssertFalse(line.contains("%"), line)
            XCTAssertTrue(line.contains(L10n.planBytes(41_000_000_000)), line)
            XCTAssertTrue(line.contains(L10n.planBytes(20_000_000_000)), line)
        }
    }
}
