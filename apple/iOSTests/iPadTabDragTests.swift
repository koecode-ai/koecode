// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit
import UniformTypeIdentifiers
import XCTest
@testable import iOS

/// The iPad's tab drag: the system's drag interaction says when a tab's drag begins and ends, and
/// the panels' drop target covers them only in between. Where a drop goes and what it does is
/// common (PanelDropOfferTests and SessionPanelActionsTests on the Mac).
@MainActor
final class iPadTabDragTests: XCTestCase {
    private let panels = CGSize(width: 900, height: 700)

    func testTheTargetCoversThePanelsOnlyFromTheDragsBeginningToItsEnd() {
        let monitor = SessionTabDragMonitor()
        let source = SessionTabDragCoordinator(tab: .git, monitor: monitor)
        let interaction = UIDragInteraction(delegate: source)
        let session = FakeDragSession()
        XCTAssertEqual(PanelDropOverlay.targetSize(over: panels, monitor: monitor), .zero)

        // The lift, which a long press that only opens the menu also asks for: nothing begins.
        XCTAssertEqual(source.dragInteraction(interaction, itemsForBeginning: session).count, 1)
        XCTAssertFalse(monitor.isDragging, "a long press without moving left the target over the panels")
        XCTAssertEqual(PanelDropOverlay.targetSize(over: panels, monitor: monitor), .zero)

        source.dragInteraction(interaction, sessionWillBegin: session)
        XCTAssertTrue(monitor.isDragging)
        XCTAssertEqual(monitor.draggedTab, .git)
        XCTAssertEqual(PanelDropOverlay.targetSize(over: panels, monitor: monitor), panels)

        let items = PanelPlacement.items(of: .agentAlone, in: CGRect(origin: .zero, size: panels))
        let hover = PanelDragHover(tab: .git, location: CGPoint(x: 450, y: 650))
        XCTAssertEqual(PanelDropOverlay.shownHover(hover, monitor: monitor, items: items), hover)

        source.dragInteraction(interaction, session: session, didEndWith: .move)
        XCTAssertFalse(monitor.isDragging)
        XCTAssertNil(monitor.draggedTab)
        XCTAssertEqual(PanelDropOverlay.targetSize(over: panels, monitor: monitor), .zero)
        XCTAssertNil(PanelDropOverlay.shownHover(hover, monitor: monitor, items: items),
                     "a preview stayed after the drag ended")
    }

    func testACancelledDragAndADropWhereNothingTakesItEndTheDragToo() {
        for operation in [UIDropOperation.cancel, .forbidden, .copy] {
            let monitor = SessionTabDragMonitor()
            let source = SessionTabDragCoordinator(tab: .files, monitor: monitor)
            let interaction = UIDragInteraction(delegate: source)
            let session = FakeDragSession()
            _ = source.dragInteraction(interaction, itemsForBeginning: session)
            source.dragInteraction(interaction, sessionWillBegin: session)
            XCTAssertEqual(monitor.draggedTab, .files)
            source.dragInteraction(interaction, session: session, didEndWith: operation)
            XCTAssertFalse(monitor.isDragging, "\(operation.rawValue)")
            XCTAssertEqual(PanelDropOverlay.targetSize(over: panels, monitor: monitor), .zero)
        }
    }

    func testAnEndWithoutABeginningLeavesNothingOn() {
        let monitor = SessionTabDragMonitor()
        let source = SessionTabDragCoordinator(tab: .files, monitor: monitor)
        let interaction = UIDragInteraction(delegate: source)
        source.dragInteraction(interaction, session: FakeDragSession(), didEndWith: .cancel)
        XCTAssertFalse(monitor.isDragging)
        XCTAssertNil(monitor.draggedTab)
    }

    func testTheTabStaysInTheApp() throws {
        let source = SessionTabDragCoordinator(tab: .tasks, monitor: SessionTabDragMonitor())
        let interaction = UIDragInteraction(delegate: source)
        let session = FakeDragSession()
        XCTAssertTrue(source.dragInteraction(interaction, sessionIsRestrictedToDraggingApplication: session))
        let item = try XCTUnwrap(source.dragInteraction(interaction, itemsForBeginning: session).first)
        XCTAssertEqual(item.itemProvider.registeredTypeIdentifiers, [UTType.koeSessionTab.identifier])
        XCTAssertEqual(item.localObject as? SessionTab, .tasks)
    }

    func testTheMenuIsTheTabsMenu() throws {
        var layout = PanelLayout.agentAlone
        layout.split(.git, beside: layout.focus, edge: .right)
        let entries = SessionPanels(layout: layout, hidden: [], size: CGSize(width: 1100, height: 800)).menu(for: .agent)
        var chosen: [SessionTabMenuEntry.Kind] = []
        let elements = SessionTabDragCoordinator.menuElements(entries) { chosen.append($0) }

        let actions = elements.flatMap { element -> [UIAction] in
            if let action = element as? UIAction { return [action] }
            return (element as? UIMenu)?.children.compactMap { $0 as? UIAction } ?? []
        }
        let flat = entries.flatMap { $0.submenu.isEmpty ? [$0] : $0.submenu }
        XCTAssertEqual(flat.count, 9)
        XCTAssertEqual(actions.map(\.title), flat.map(\.kind.title))
        XCTAssertEqual(actions.map { !$0.attributes.contains(.disabled) }, flat.map(\.isEnabled))
        // The whole window's four sides, in a submenu between the splits and «Close panel»: the
        // agent takes the whole left side already.
        let whole = try XCTUnwrap(elements[4] as? UIMenu)
        XCTAssertEqual(whole.title, SessionTabMenuEntry.Kind.wholeWindow.title)
        XCTAssertFalse(whole.options.contains(.displayInline), "a submenu, not a section")
        let sides = whole.children.compactMap { $0 as? UIAction }
        XCTAssertEqual(sides.map(\.title), SessionTabMenuEntry.splitEdges.map { SessionTabMenuEntry.Kind.split($0).title })
        XCTAssertEqual(sides.map { !$0.attributes.contains(.disabled) }, [false, true, true, true])
        XCTAssertEqual(elements.count, 6)
        let close = try XCTUnwrap(elements.last as? UIMenu, "«Close panel» after a separator, as on the Mac")
        XCTAssertTrue(close.options.contains(.displayInline))
        XCTAssertEqual(entries.last?.kind, .closePanel)
    }

    /// The drag shows the tab's chip, its symbol and its name, from the lift on: the tab's snapshot
    /// came out as a black block on the iPad.
    func testTheDragShowsTheTabsChip() throws {
        let source = SessionTabDragCoordinator(tab: .git, monitor: SessionTabDragMonitor())
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 200, height: 200))
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        let tab = UIView(frame: CGRect(x: 0, y: 0, width: 36, height: 36))
        window.addSubview(tab)
        let interaction = UIDragInteraction(delegate: source)
        tab.addInteraction(interaction)
        let session = FakeDragSession()
        let item = try XCTUnwrap(source.dragInteraction(interaction, itemsForBeginning: session).first)

        let lift = try XCTUnwrap(source.dragInteraction(interaction, previewForLifting: item, session: session))
        let chip = try XCTUnwrap(lift.view as? UIImageView, "the lift shows a snapshot, not the chip")
        XCTAssertNotNil(chip.image)
        XCTAssertEqual(chip.bounds.height, 36, accuracy: 0.5)
        XCTAssertGreaterThan(chip.bounds.width, chip.bounds.height, "the chip carries the tab's name beside its symbol")
        XCTAssertEqual(lift.target.container, tab)

        let preview = try XCTUnwrap(item.previewProvider?(), "the drag keeps the system's default preview")
        XCTAssertTrue(preview.view is UIImageView)
    }

    func testTheChipFollowsTheLightAndDarkLooks() throws {
        let light = try XCTUnwrap(SessionTabDragCoordinator.chip(for: .files, style: .light)?.image?.pngData())
        let dark = try XCTUnwrap(SessionTabDragCoordinator.chip(for: .files, style: .dark)?.image?.pngData())
        XCTAssertNotEqual(light, dark)
    }

    /// In a window, a touch on the tab reaches the one view that holds both the drag and the menu,
    /// which the system coordinates only on the same view; the drag only on the iPad.
    func testTheTabsDragAndMenuAreOnTheViewATouchReaches() throws {
        let button = SharedTabButton(tab: .files, isSelected: false,
                                     menu: [SessionTabMenuEntry(kind: .split(.right), isEnabled: true)],
                                     action: {})
        let host = UIHostingController(rootView: button.frame(width: 44, height: 44))
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        window.frame = CGRect(x: 0, y: 0, width: 200, height: 200)
        window.rootViewController = host
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        host.view.frame = window.bounds
        host.view.layoutIfNeeded()
        // SwiftUI mounts the representable on its next update.
        let mounted = expectation(description: "the tab is mounted")
        DispatchQueue.main.async { mounted.fulfill() }
        wait(for: [mounted], timeout: 2)
        host.view.layoutIfNeeded()

        // The view that holds the tab's drag, and what a touch on the middle of the tab reaches:
        // that view, with nothing SwiftUI draws in front of it taking the touch.
        let view = try XCTUnwrap(Self.views(in: window).first { view in
            view.interactions.contains { $0 is UIDragInteraction }
        }, "no drag interaction on the tab\n" + Self.tree(of: window))
        XCTAssertEqual(view.bounds.size, CGSize(width: 36, height: 36), "the drag covers the tab's icon")
        let middle = view.convert(CGPoint(x: view.bounds.midX, y: view.bounds.midY), to: window)
        let hit = window.hitTest(middle, with: nil)
        XCTAssertTrue(hit?.isDescendant(of: view) == true,
                      "a touch on the tab reaches \(hit.map { "\(type(of: $0))" } ?? "nothing")\n" + Self.tree(of: window))
        // The tap stays the button's (`TabClickGesture`), on a view the touch passes through.
        var chain: [UIView] = []
        var next: UIView? = hit
        while let current = next { chain.append(current); next = current.superview }
        XCTAssertTrue(chain.contains { view in
            view.gestureRecognizers?.contains { $0 is UITapGestureRecognizer && $0.isEnabled } == true
        }, "no tap recognizer gets a touch on the tab")
        XCTAssertTrue(view.interactions.contains { $0 is UIContextMenuInteraction },
                      "the menu is on another view: the long press would compete with the drag")
        let drag = try XCTUnwrap(view.interactions.compactMap { $0 as? UIDragInteraction }.first)
        XCTAssertEqual(drag.isEnabled, UIDevice.current.userInterfaceIdiom == .pad)
    }

    private static func views(in view: UIView) -> [UIView] {
        [view] + view.subviews.flatMap { views(in: $0) }
    }

    /// The views under `view`, with their frames and interactions, for a failure's message.
    private static func tree(of view: UIView, depth: Int = 0) -> String {
        let line = String(repeating: "  ", count: depth) + "\(type(of: view)) \(view.frame) "
            + view.interactions.map { "\(type(of: $0))" }.joined(separator: ",")
        return ([line] + view.subviews.map { tree(of: $0, depth: depth + 1) }).joined(separator: "\n")
    }
}

/// A drag session for the delegate's calls: they read nothing of it.
private final class FakeDragSession: NSObject, UIDragSession {
    var localContext: Any?
    var items: [UIDragItem] = []
    func location(in view: UIView) -> CGPoint { .zero }
    var allowsMoveOperation: Bool { true }
    var isRestrictedToDraggingApplication: Bool { true }
    func hasItemsConforming(toTypeIdentifiers typeIdentifiers: [String]) -> Bool { false }
    func canLoadObjects(ofClass aClass: any NSItemProviderReading.Type) -> Bool { false }
}
