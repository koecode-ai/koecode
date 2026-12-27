// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit
import XCTest
@testable import iOS

/// The iPad's divider is the Mac's (`SessionSplit`): it stops at the same minimums in points
/// (`PanelMinimums`), and has an area a finger can take.
final class iPadSessionSplitTests: XCTestCase {
    func testADragStopsAtTheMacsMinimums() {
        XCTAssertEqual(PanelMinimums.size(of: .agent), CGSize(width: 280, height: 200))
        let minimums: [CGFloat] = [280, 240]
        XCTAssertEqual(SessionSplit.sizes([0.5, 0.5], draggingDividerAfter: 0, to: 100, length: 1001,
                                          minimums: minimums), [0.28, 0.72])
        XCTAssertEqual(SessionSplit.sizes([0.5, 0.5], draggingDividerAfter: 0, to: 900, length: 1001,
                                          minimums: minimums), [0.76, 0.24])
    }

    func testAFingerTakesTheDragWithin44Points() {
        XCTAssertEqual(SessionSplit.dragArea, 44)
    }

    /// Over the divider a trackpad's pointer takes the system's resize shape: a beam along the
    /// line with an arrow on each side, pointing the ways the divider moves.
    @MainActor
    func testThePointerOverTheDividerIsTheResizePointer() {
        let sideBySide = DividerPointerDelegate.style(for: .horizontal)
        XCTAssertEqual(Set(sideBySide.accessories.map(\.position.angle)),
                       Set([UIPointerAccessory.Position.left.angle, UIPointerAccessory.Position.right.angle]))
        let stacked = DividerPointerDelegate.style(for: .vertical)
        XCTAssertEqual(Set(stacked.accessories.map(\.position.angle)),
                       Set([UIPointerAccessory.Position.top.angle, UIPointerAccessory.Position.bottom.angle]))
    }

    /// The pointer's view answers the pointer's hover alone: a finger's or a click's touch goes on
    /// to the divider's drag, under it.
    @MainActor
    func testThePointersViewLetsTouchesThrough() {
        let view = DividerPointerView(frame: CGRect(x: 0, y: 0, width: 44, height: 300))
        let middle = CGPoint(x: 22, y: 150)
        XCTAssertNil(view.hitTest(middle, with: nil))
        XCTAssertNil(view.hitTest(middle, with: TypedEvent(type: .touches)))
        XCTAssertTrue(view.hitTest(middle, with: TypedEvent(type: .hover)) === view)
    }
}

/// An event of a given type, for a hit test.
private final class TypedEvent: UIEvent {
    private let eventType: UIEvent.EventType

    init(type: UIEvent.EventType) {
        eventType = type
        super.init()
    }

    override var type: UIEvent.EventType { eventType }
}
