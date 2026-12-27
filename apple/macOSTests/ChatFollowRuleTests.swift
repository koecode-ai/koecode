// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// `ChatFollowRule` as a table: the state before, the event, the state after and the action.
final class ChatFollowRuleTests: XCTestCase {
    private typealias Rule = ChatFollowRule
    private typealias State = ChatFollowRule.State

    /// The chat `distance` above an end at `end`, on a screen of 800.
    private func at(_ distance: CGFloat, end: CGFloat = 5000) -> Rule.Place {
        Rule.Place(bottom: end - distance, end: end, screen: 800)
    }

    private func check(_ state: State, _ event: Rule.Event, follows: Bool, _ action: Rule.Action, _ name: String, line: UInt = #line) {
        let result = Rule.decide(state, event)
        XCTAssertEqual(result.state.following, follows, name, line: line)
        XCTAssertEqual(result.action, action, name, line: line)
    }

    private let following = State()
    private let reading = State(following: false)

    func testWhatArrivesNeverStopsTheFollowing() {
        let end = Rule.Action.toEnd(animated: false)
        for distance in [-600, 0, 40, 400, 4000] as [CGFloat] {
            check(following, .contentChanged(from: at(0), to: at(distance)), follows: true, end, "content, \(distance)")
            check(following, .contentChanged(from: at(distance), to: at(distance)), follows: true, end, "content from \(distance)")
            check(following, .viewportChanged(at(distance)), follows: true, end, "viewport, \(distance)")
        }
        // SwiftUI's frame with the keyboard's height and not yet its inset.
        check(following, .moved(from: at(0), to: at(400)), follows: true, .none, "the keyboard's frame")
        check(following, .shown, follows: true, end, "shown again")
    }

    func testTheEndOnScreenIsFollowed() {
        let end = Rule.Action.toEnd(animated: false)
        check(reading, .contentChanged(from: at(0), to: at(300)), follows: true, end, "an answer at the end")
        check(reading, .contentChanged(from: at(300), to: at(0)), follows: true, end, "rows that went")
        check(reading, .viewportChanged(at(0)), follows: true, end, "the keyboard down")
        check(reading, .contentChanged(from: at(300), to: at(600)), follows: false, .none, "an answer while reading")
        check(reading, .viewportChanged(at(300)), follows: false, .none, "the keyboard while reading")
        check(reading, .shown, follows: false, .none, "shown again while reading")
    }

    func testAFinger() {
        var held = Rule.decide(following, .touchBegan(at(0))).state
        XCTAssertTrue(held.touching)
        check(held, .contentChanged(from: at(0), to: at(400, end: 5400)), follows: true, .none, "an answer under it")
        check(held, .touchEnded(at(405, end: 5400)), follows: true, .toEnd(animated: false), "it went nowhere")
        check(held, .moved(from: at(0), to: at(200)), follows: false, .none, "it went up")
        held = Rule.decide(held, .moved(from: at(0), to: at(200))).state
        check(held, .touchEnded(at(200)), follows: false, .none, "it left the chat higher up")
        // Back at the end, which grows before the finger leaves.
        held = Rule.decide(held, .moved(from: at(200), to: at(0))).state
        check(held, .touchEnded(at(300, end: 5300)), follows: true, .toEnd(animated: false), "back at the end")
        // Past where the end was, but not at the end.
        held = Rule.decide(reading, .touchBegan(at(900))).state
        check(held, .touchEnded(at(500)), follows: false, .none, "down, still reading")
    }

    func testTheRest() {
        check(following, .moved(from: at(700), to: at(900)), follows: false, .none, "the status bar")
        check(following, .moved(from: at(1900), to: at(900)), follows: true, .none, "on its way to the end")
        check(following, .wentBack, follows: false, .none, "earlier rows over the first one")
        check(reading, .spoke, follows: true, .toEnd(animated: true), "sent from higher up")
        check(following, .spoke, follows: true, .toEnd(animated: false), "sent from the end")
        check(following, .permissionArrived(blockId: "b"), follows: true, .none, "a card at the end")
        check(reading, .permissionArrived(blockId: "b"), follows: false, .toBlock("b"), "a card while reading")
    }

    func testADetailStaysInPlace() {
        check(following, .disclosed, follows: false, .none, "opening")
        let opening = Rule.decide(following, .disclosed).state
        check(opening, .contentChanged(from: at(0), to: at(300)), follows: false, .none, "it goes past the screen")
        check(opening, .contentChanged(from: at(300), to: at(0)), follows: true, .none, "closed, the end is on screen")
    }

    /// The sequences every platform's chat goes through. A step ends in `follow` or `stay`.
    func testScrollSequences() throws {
        let file = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("assets/chat-thread/scroll.json")
        for sequence in try JSONDecoder().decode([[String]].self, from: Data(contentsOf: file)) {
            var state = State(), distance: CGFloat = 0
            for step in sequence {
                let parts = step.split(separator: " ")
                var events: [Rule.Event] = []
                switch parts[0] {
                case "open", "close":
                    let after: CGFloat = parts[1] == "visible" ? 0 : 300
                    events = [.disclosed, .contentChanged(from: at(distance), to: at(after))]
                    distance = after
                case "up", "down":
                    let after: CGFloat = parts[0] == "up" ? 300 : 0
                    events = [.touchBegan(at(distance)), .moved(from: at(distance), to: at(after)), .touchEnded(at(after))]
                    distance = after
                case "send": events = [.spoke]
                case "permission": events = [.permissionArrived(blockId: "p")]
                case "keyboardShow", "keyboardHide": events = [.viewportChanged(at(distance))]
                case "history": events = [.contentChanged(from: at(distance), to: at(distance))]
                case "text", "autoOpen", "finish":
                    events = [.contentChanged(from: at(distance), to: at(distance + 100))]
                    distance += 100
                default: return XCTFail(step)
                }
                var action = Rule.Action.none
                for event in events { (state, action) = Rule.decide(state, event) }
                if case .toEnd = action { distance = 0 }
                XCTAssertEqual(state.following, parts.last == "follow", "\(step) in \(sequence)")
                XCTAssertEqual(distance == 0, state.following, "\(step) in \(sequence)")
            }
        }
    }
}
