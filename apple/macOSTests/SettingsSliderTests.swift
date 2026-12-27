// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import XCTest
@testable import KoeCode

@MainActor
final class SettingsSliderTests: XCTestCase {
    func testDraggingAndAccessibleStepsStayOnTheSameStops() {
        check(0.5...3.0, step: 0.1, drag: 1.56, expected: 1.6)
        check(0.3...2.0, step: 0.1, drag: 0.84, expected: 0.8)
        check(Float(0.5)...2, step: 0.1, drag: 1.09, expected: 1.1)
        check(Float(0)...1, step: 0.05, drag: 0.73, expected: 0.75)
    }

    func testVolumeCommitsOnceOnReleaseAndImmediatelyForAccessibility() {
        var writes: [Float] = []
        var draft: Float?
        let slider = SettingsSlider<Float>(
            value: Binding(get: { writes.last ?? 0.8 }, set: { writes.append($0) }),
            bounds: 0...1, step: 0.05,
            draft: Binding(get: { draft }, set: { draft = $0 }))
        slider.editingChanged(true)
        slider.set(0.3)
        slider.set(0.54)
        XCTAssertEqual(draft, 0.55)
        XCTAssertTrue(writes.isEmpty)
        slider.editingChanged(false)
        XCTAssertNil(draft)
        XCTAssertEqual(writes, [0.55])
        slider.adjust(.decrement)
        XCTAssertEqual(writes, [0.55, 0.5])
    }

    private func check<V: BinaryFloatingPoint>(_ range: ClosedRange<V>, step: V, drag: V, expected: V)
        where V.Stride: BinaryFloatingPoint {
        var current = range.lowerBound
        let control = SettingsSlider(value: Binding(get: { current }, set: { current = $0 }), bounds: range, step: step)
        control.adjust(.decrement)
        XCTAssertEqual(current, range.lowerBound)
        control.set(drag)
        XCTAssertEqual(current, expected)
        control.adjust(.increment)
        XCTAssertEqual(current, expected + step, accuracy: V.ulpOfOne * 2)
        control.adjust(.decrement)
        XCTAssertEqual(current, expected)
        control.set(range.upperBound)
        control.adjust(.increment)
        XCTAssertEqual(current, range.upperBound)
    }
}
