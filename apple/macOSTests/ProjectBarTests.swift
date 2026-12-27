// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import Testing
@testable import KoeCode

/// The project bar's processes: their order, and the row that slides when they do not fit.
@Suite("Project bar")
@MainActor
struct ProjectBarTests {
    private static func process(_ name: String, _ state: ProjectProcessState = .idle) -> ProjectProcessSummary {
        ProjectProcessSummary(id: UUID(), name: name, command: "run \(name)", folder: nil, url: nil, state: state)
    }

    private static func changed(_ process: ProjectProcessSummary, to state: ProjectProcessState) -> ProjectProcessSummary {
        ProjectProcessSummary(id: process.id, name: process.name, command: process.command, folder: nil, url: nil, state: state)
    }

    @Test func theFailedAndTheRunningComeFirst() {
        let all = [Self.process("a"), Self.process("b", .running), Self.process("c", .exited(0)), Self.process("d", .exited(1)),
                   Self.process("e", .stopping), Self.process("f", .exited(2)), Self.process("g", .stopped)]
        #expect(all.barOrder(after: []).map(\.name) == ["d", "f", "b", "e", "a", "c", "g"])
    }

    @Test func startingOneKeepsTheRowStillUnderTheFinger() {
        let a = Self.process("a"), b = Self.process("b", .running), c = Self.process("c")
        let shown = [a, b, c].barOrder(after: []).map(\.id)
        let started = [a, b, Self.changed(c, to: .running)].barOrder(after: shown)
        #expect(started.map(\.name) == ["b", "a", "c"])
        #expect(started.last?.state == .running)
        // It failed: still where it was; the next time the session comes on screen it goes first.
        let failed = [a, b, Self.changed(c, to: .exited(1))]
        #expect(failed.barOrder(after: shown).map(\.name) == ["b", "a", "c"])
        #expect(failed.barOrder(after: []).map(\.name) == ["c", "b", "a"])
    }

    @Test func aNewProcessGoesAfterTheOnesShownAndADeletedOneLeaves() {
        let a = Self.process("a"), b = Self.process("b"), c = Self.process("c", .running)
        #expect([a, b, c].barOrder(after: [b.id, a.id]).map(\.name) == ["b", "a", "c"])
        #expect([c, a].barOrder(after: [b.id, a.id]).map(\.name) == ["a", "c"])
    }

    @Test func manyProcessesSlideAndFewStayStill() throws {
        let many = try Bar(processes: (1...13).map { Self.process("process number \($0)") })
        #expect(many.contentWidth > many.row.contentView.bounds.width, "the names are whole, so they do not fit")
        let one = try Bar(processes: [Self.process("web")])
        #expect(one.contentWidth <= one.row.contentView.bounds.width)
    }

    @Test func aMouseWheelSlidesTheRow() async throws {
        let bar = try Bar(processes: (1...13).map { Self.process("process number \($0)") })
        #expect(bar.row.contentView.bounds.minX == 0)
        #expect(bar.turnWheel(by: -5), "the wheel over the row is the row's")
        for _ in 0..<40 where bar.row.contentView.bounds.minX == 0 { try await Task.sleep(for: .milliseconds(50)) }
        #expect(bar.row.contentView.bounds.minX > 0)

        let one = try Bar(processes: [Self.process("web")])
        #expect(!one.turnWheel(by: -5), "a row that fits leaves the wheel to what is under it")
    }

    /// The bar in a window off screen, 600 wide.
    private final class Bar {
        let window: NSWindow
        let row: NSScrollView
        var contentWidth: CGFloat { row.documentView?.frame.width ?? 0 }

        init(processes: [ProjectProcessSummary]) throws {
            let view = ProjectBarView(sessionId: UUID(), name: "Recipes", icon: ProjectIconView(iconName: "fork.knife", colorHex: "#FF9500", size: 13),
                                      plans: [], processes: processes, onOpenProject: {}, onOpenProcess: { _ in },
                                      onToggleProcess: { _ in })
            window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 600, height: 26), styleMask: [.borderless],
                              backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            let host = NSHostingView(rootView: view)
            host.frame = CGRect(x: 0, y: 0, width: 600, height: 26)
            window.contentView = host
            host.layoutSubtreeIfNeeded()
            func find<V: NSView>(_ type: V.Type, in view: NSView) -> V? {
                (view as? V) ?? view.subviews.lazy.compactMap { find(type, in: $0) }.first
            }
            row = try #require(find(NSScrollView.self, in: host))
            wheel = try #require(find(WheelSlidesSideways.WheelView.self, in: host))
        }

        private let wheel: WheelSlidesSideways.WheelView

        /// A click of a mouse's wheel over the row's middle.
        func turnWheel(by lines: Int32) -> Bool {
            guard let turn = CGEvent(scrollWheelEvent2Source: nil, units: .line, wheelCount: 1, wheel1: lines, wheel2: 0, wheel3: 0),
                  let event = NSEvent(cgEvent: turn), let sideways = WheelSlidesSideways.WheelView.sideways(event) else { return false }
            #expect(sideways.scrollingDeltaX != 0 && sideways.scrollingDeltaY == 0)
            return wheel.slide(event, at: CGPoint(x: row.bounds.midX, y: row.bounds.midY))
        }
    }
}
