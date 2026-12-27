// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// In a file that imports KoeWire, an unqualified `Task` is Swift's: the engine's project
/// task is generated as `TaskType` (koegen's `swiftShadowed`), so it shadows nothing.
final class EngineTaskShadowTests: XCTestCase {
    func testSwiftTaskAndTheEnginesTaskLiveSideBySide() async throws {
        let work = Task<Int, Never> { 6 * 7 }
        let answer = await work.value
        XCTAssertEqual(answer, 42)

        let detached = Task.detached { "off the main actor" }
        let text = await detached.value
        XCTAssertEqual(text, "off the main actor")

        let engineTask = TaskType(id: UUID().uuidString.lowercased(), title: "Probe", status: .pending,
                                  priority: KoeWire.TaskPriority.medium, createdAt: 0)
        XCTAssertEqual(engineTask.title, "Probe")
        let decoded = try TaskType(value: engineTask.toValue())
        XCTAssertEqual(decoded, engineTask)
    }
}
