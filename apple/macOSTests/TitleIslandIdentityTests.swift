// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import XCTest
@testable import KoeCode

/// The centre of the window's bar is one item for as long as the window lives. AppKit brings an item
/// in growing from a fifth of its size: were it a new one each time the window is evaluated, the island
/// would stay tiny all through a resize.
@MainActor
final class TitleIslandIdentityTests: XCTestCase {
    func testTheIslandIsTheSameItemThroughAResizeAndAChangeOfPanel() throws {
        try TestHostIsolation.require()
        let restore = AppWindowRig.cleanStore()
        defer { restore() }
        let rig = try AppWindowRig()
        let recipes = DemoContent.Ids.recipes
        let manager = rig.services.openPanels
        manager.selection.activeSessionId = recipes
        let navigation = AppNavigationModel(layout: .wide)
        let window = AppWindowRig.layOutWindow(rig.window(navigation: navigation), size: CGSize(width: 1280, height: 800),
                                               appearance: .darkAqua)
        defer { window.contentViewController = nil }

        // The sidebar's button and the spaces are the system's, with names of their own.
        func centre() -> [String] {
            for _ in 0..<4 { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
            return (window.toolbar?.items ?? []).filter { $0.view != nil }.map(\.itemIdentifier.rawValue)
                .filter { !$0.hasPrefix("com.apple.") }
        }
        let island = centre()
        XCTAssertEqual(island.count, 1)
        for width in [1240, 1180, 1100] as [CGFloat] {
            window.setContentSize(CGSize(width: width, height: 800))
            XCTAssertEqual(centre(), island, "resized to \(width)")
        }
        var split = PanelLayout.agentAlone
        split.split(.files, beside: 1, edge: .right)
        manager.actions.panelLayouts.set(split, for: recipes)
        XCTAssertEqual(centre(), island, "with a second panel")
        navigation.stack.open()
        XCTAssertEqual(centre(), island, "over Settings")
        navigation.stack.back()
        XCTAssertEqual(centre(), island, "back on the session")
    }
}

extension TitleIslandIdentityTests {
    func testLongTitleKeepsSeparateMenuAndNoticeThroughRecovery() throws {
        try TestHostIsolation.require()
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { restore(); AccessibilityProbe.setAssistiveAppAttached(false) }
        let rig = try AppWindowRig()
        let manager = rig.services.openPanels
        manager.selection.activeSessionId = DemoContent.Ids.recipes
        let session = try XCTUnwrap(manager.activeSession)
        let index = try XCTUnwrap(manager.sidebar.sessions.firstIndex { $0.id == session.id })
        manager.sidebar.sessions[index].name = String(repeating: "Recipes ", count: 40)
        let service = rig.services.engineService
        service.showForCaptures(.failed(.binaryMissing(path: "demo"), logPath: ""))
        let window = AppWindowRig.layOutWindow(rig.window(), size: CGSize(width: 940, height: 700),
                                               appearance: .aqua)
        window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
        window.orderBack(nil)
        defer { window.orderOut(nil); window.contentViewController = nil }
        func settle() {
            for _ in 0..<12 { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
        }
        func button(_ label: String) -> AnyObject? {
            window.toolbar?.items.compactMap(\.view).compactMap {
                AccessibilityProbe.element(named: label, in: $0)
            }.first
        }
        func popover() -> NSWindow? {
            NSApp.windows.first { $0.isVisible && String(describing: type(of: $0)).contains("Popover") }
        }
        settle()
        let notice = try XCTUnwrap(service.presentation.notice)
        let label = notice.label(engine: manager.actions.localEngineDisplayName)
        let sidebar = try XCTUnwrap(window.contentView)
        let headerButton = try XCTUnwrap(AccessibilityProbe.rowButton(named: label, in: sidebar))
        XCTAssertTrue(headerButton.accessibilityPerformPress?() ?? false)
        settle()
        XCTAssertTrue(AccessibilityProbe.contains(text: notice.advice, in: try XCTUnwrap(popover()?.contentView)))
        popover()?.performClose(nil)
        settle()
        let avatar = try XCTUnwrap(button(label))
        let menu = try XCTUnwrap(button(L10n.sessionActions))
        let target = try XCTUnwrap(avatar.accessibilityFrame?())
        let title = try XCTUnwrap(menu.accessibilityFrame?())
        XCTAssertGreaterThanOrEqual(target.width, 28)
        XCTAssertGreaterThanOrEqual(target.height, 28)
        XCTAssertGreaterThanOrEqual(title.width, 28)
        XCTAssertLessThanOrEqual(target.maxX, title.minX)
        XCTAssertNil(popover())
        XCTAssertTrue(avatar.accessibilityPerformPress?() ?? false)
        settle()
        let panel = try XCTUnwrap(popover()?.contentView)
        XCTAssertTrue(AccessibilityProbe.contains(text: notice.title, in: panel))
        XCTAssertTrue(AccessibilityProbe.contains(text: notice.advice, in: panel))
        service.showForCaptures(.connected(.init(mode: .agent, engineVersion: "demo",
                                                 engineProtocol: .current, engineID: "demo", bootID: nil)))
        settle()
        XCTAssertNil(button(label))
        XCTAssertNil(popover())
        XCTAssertTrue(button(L10n.sessionActions)?.accessibilityPerformPress?() ?? false)
        settle()
        XCTAssertNotNil(popover())
        NotificationCenter.default.post(name: MacTitlePart.openForCaptures, object: nil)
        settle()
        XCTAssertNil(popover())
    }
}
