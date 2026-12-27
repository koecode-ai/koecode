// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import XCTest
@testable import iOS

@MainActor
final class ChatDisclosureTests: XCTestCase {
    func testLongChatFollowsEndAcrossHistoryUpdates() throws {
        let messages = (0..<100).map {
            ChatMessage(id: "m\($0)", text: "Message \($0)", type: $0.isMultiple(of: 2) ? .user : .assistant)
        }
        func findScroll(_ view: UIView) -> UIScrollView? {
            if let scroll = view as? UIScrollView { return scroll }
            return view.subviews.lazy.compactMap { findScroll($0) }.first
        }
        let cases = [
            ("loaded", [100]), ("late", [0, 100]), ("batches", [0, 2, 40, 100]),
            ("away", [40, 100]), ("background", [40, 100])
        ]
        for (name, counts) in cases {
            func chat(_ count: Int, phase: ScenePhase = .active) -> some View {
                SharedChatView(messages: Array(messages.prefix(count)))
                    .frame(height: name == "loaded" ? 500 : nil)
                    .environment(\.scenePhase, phase)
            }
            var built: Set<String> = []
            ChatThreadBlockView.didBuild = { built.insert($0) }
            defer { ChatThreadBlockView.didBuild = nil }
            let host = UIHostingController(rootView: chat(counts[0]))
            let window = UIWindow(frame: UIScreen.main.bounds)
            window.rootViewController = host
            window.isHidden = false
            defer { window.isHidden = true }
            func layout() {
                window.layoutIfNeeded()
                host.view.setNeedsLayout()
                host.view.layoutIfNeeded()
                CATransaction.flush()
            }
            for (index, count) in counts.enumerated() {
                if index > 0 {
                    if name == "away" { window.isHidden = true }
                    if name == "background" {
                        host.rootView = chat(counts[index - 1], phase: .background)
                        layout()
                    }
                    built.removeAll()
                    host.rootView = chat(count)
                    window.isHidden = false
                }
                layout()
                layout()
                guard count >= 40 else { continue }
                let scroll = try XCTUnwrap(findScroll(host.view))
                XCTAssertEqual(built.count, 20, name)
                XCTAssertEqual(scroll.contentOffset.y + scroll.bounds.height,
                               scroll.contentSize.height + scroll.adjustedContentInset.bottom,
                               accuracy: 1, "\(name) at \(count)")
                guard name == "loaded" else { continue }
                // A scroll bar or accessibility can move the offset without a drag phase.
                scroll.setContentOffset(CGPoint(x: 0, y: 40), animated: false)
                let remaining = scroll.contentSize.height - scroll.contentOffset.y
                layout()
                layout()
                XCTAssertEqual(built.count, 40)
                XCTAssertEqual(scroll.contentSize.height - scroll.contentOffset.y, remaining, accuracy: 1)
            }
        }
    }

    private final class Probe {
        var y: CGFloat?
        var toggle: (() -> Void)?
        var resize: (() -> Void)?
        var pinned = true
        var append: (() -> Void)?
    }

    private struct Header: View {
        let probe: Probe
        @Environment(\.chatDisclosure) private var disclose
        @State private var open = false
        var body: some View {
            Color.blue.frame(height: 40)
                .onGeometryChange(for: CGFloat.self) { $0.frame(in: .global).minY } action: { probe.y = $0 }
                .onAppear { probe.toggle = { disclose { open.toggle() } } }
            if open { Color.red.frame(height: 900) }
        }
    }

    private struct Conversation: View {
        let probe: Probe
        let middle: Bool
        let short: Bool
        var bar = false
        @State private var height: CGFloat = 300
        @State private var extra: CGFloat = 0
        @State private var follow = ChatFollowRule.State()
        @State private var position = ScrollPosition(edge: .bottom)
        var body: some View {
            VStack(spacing: 0) {
                ChatScrollView(position: $position, follow: $follow) {
                    VStack(spacing: 0) {
                        Color.clear.frame(height: short ? 40 : 600)
                        Header(probe: probe)
                        Color.clear.frame(height: (middle ? 600 : 60) + extra)
                    }
                }
                .onAppear {
                    if middle { follow.following = false; position.scrollTo(y: 500) }
                    probe.resize = { height = height == 300 ? 180 : 300 }
                    probe.append = { extra += 200 }
                }
                .safeAreaInset(edge: .bottom, spacing: 0) { Color.clear.frame(height: bar ? 80 : 0) }
                .onChange(of: follow.following) { probe.pinned = follow.following }
                .frame(width: 300, height: height)
                TextField("Message", text: .constant("")).frame(width: 300)
            }
        }
    }

    func testKeyboardAndResume() throws {
        for mode in ["end", "reading", "card", "short", "card over a bar"] {
            let probe = Probe()
            let host = UIHostingController(rootView: Conversation(probe: probe, middle: mode == "reading", short: mode == "short",
                                                                         bar: mode == "card over a bar"))
            let window = UIWindow(frame: UIScreen.main.bounds)
            window.rootViewController = host
            window.isHidden = false
            defer { window.isHidden = true }
            func layout() {
                host.view.setNeedsLayout()
                host.view.layoutIfNeeded()
                CATransaction.flush()
                host.view.setNeedsLayout()
                host.view.layoutIfNeeded()
                CATransaction.flush()
            }
            func capture(_ name: String) {
                let image = UIGraphicsImageRenderer(bounds: window.bounds).image { context in
                    window.layer.render(in: context.cgContext)
                }
                let shot = XCTAttachment(image: image)
                shot.name = mode + "-" + name
                shot.lifetime = .keepAlways
                add(shot)
            }
            layout()
            layout()
            // The bar's inset takes a pass of the run loop.
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.1))
            layout()
            let toggle = try XCTUnwrap(probe.toggle)
            let resize = try XCTUnwrap(probe.resize)
            let card = mode.hasPrefix("card") || mode == "short"
            if card { toggle(); layout() }
            let y = try XCTUnwrap(probe.y)
            capture("start")
            resize()
            layout()
            capture("keyboard")
            // The centered fixture moves down 60 points as its viewport loses 120.
            XCTAssertEqual(try XCTUnwrap(probe.y), y - 60, accuracy: 1, mode)
            resize()
            layout()
            XCTAssertEqual(probe.y, y, mode)
            if card {
                toggle()
                layout()
                XCTAssertEqual(probe.y, y, mode)
                XCTAssertTrue(probe.pinned, mode)
                probe.append?()
                layout()
                capture("append")
                XCTAssertEqual(try XCTUnwrap(probe.y), y - 200, accuracy: 1, mode)
            }
        }
    }

    func testHeaderStaysInPlace() throws {
        for (middle, short) in [(false, false), (true, false), (false, true)] {
            let probe = Probe()
            let host = UIHostingController(rootView: Conversation(probe: probe, middle: middle, short: short))
            let window = UIWindow(frame: UIScreen.main.bounds)
            window.rootViewController = host
            window.isHidden = false
            defer { window.isHidden = true }
            func layout() {
                host.view.setNeedsLayout()
                host.view.layoutIfNeeded()
                CATransaction.flush()
                host.view.setNeedsLayout()
                host.view.layoutIfNeeded()
                CATransaction.flush()
            }
            layout()
            layout()
            let before = try XCTUnwrap(probe.y)
            let toggle = try XCTUnwrap(probe.toggle)
            let append = try XCTUnwrap(probe.append)
            for change in [toggle, append, toggle] {
                change()
                layout()
                XCTAssertEqual(probe.y, before, "middle = \(middle), short = \(short)")
            }
        }
    }
}
