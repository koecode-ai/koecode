// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import XCTest
@testable import iOS

@MainActor
final class DecisionRowTests: XCTestCase {
    func testSendingKeepsOptionHeight() {
        for recommended in [true, false] {
            for size in [DynamicTypeSize.large, .accessibility1] {
                let option = UserDecision.Option(label: "Use another payment provider for this project",
                                                 detail: recommended ? "Keep the current account" : nil)
                func height(sending: Bool) -> CGFloat {
                    let view = DecisionOptionLabel(option: option, recommended: recommended, sending: sending)
                        .frame(width: 300)
                        .dynamicTypeSize(size)
                    return UIHostingController(rootView: view).sizeThatFits(in: CGSize(width: 300, height: 2000)).height
                }
                let before = height(sending: false)
                XCTAssertGreaterThan(before, 0)
                XCTAssertEqual(before, height(sending: true))
            }
        }
    }

    func testRecommendedOptionReceivesTouchesAllTheWayToTheNextRow() async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        let decision = DemoContent.escalation(at: Date())
        let item = try XCTUnwrap(EngineWaitingBoard.merged([DemoContent.waitingList()]).first { $0.decisionID == decision.id })
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let previous = scene.keyWindow
        let window = UIWindow(windowScene: scene)
        defer { window.isHidden = true; previous?.makeKey() }
        window.rootViewController = UIHostingController(rootView: EscalationDetailView(item: item, decision: decision, onClose: {}))
        window.makeKeyAndVisible()

        func row(_ index: Int) -> CGRect? {
            AccessibilityProbe.elements(window).first {
                $0.accessibilityTraits.contains(.button) && $0.accessibilityLabel?.contains(decision.options[index].label) == true
            }.map { window.convert($0.accessibilityFrame, from: scene.screen.coordinateSpace) }
        }
        for _ in 0..<100 where row(1) == nil {
            try await Task.sleep(for: .milliseconds(25))
        }
        let first = try XCTUnwrap(row(0))
        let second = try XCTUnwrap(row(1))
        func target(_ x: CGFloat, _ y: CGFloat) -> UIView? {
            window.hitTest(CGPoint(x: x, y: y), with: nil)
        }
        let button = try XCTUnwrap(target(first.midX, first.midY))
        let next = try XCTUnwrap(target(second.midX, second.midY))
        XCTAssertFalse(button === next)
        // The form's separator used to take the last point of the first row.
        for x in [first.minX + 1, first.midX, first.maxX - 40, first.maxX - 1] {
            for y in [first.midY, first.maxY - 1, first.maxY - 0.5] {
                XCTAssertTrue(target(x, y) === button, "Missed the first option at (\(x), \(y))")
            }
            XCTAssertTrue(target(x, second.minY + 1) === next)
        }
    }
}
