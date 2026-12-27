// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CoreGraphics

/// Whether the chat follows its end. One rule: **with the end on screen the chat follows it, and only
/// the reader going away from it stops that.** What arrives, however much and whenever, is never the
/// reader going away.
///
/// Pure, so its cases are a table (`ChatFollowRuleTests`): the view reports what happened with where
/// the chat is, and applies the action.
struct ChatFollowRule {
    struct State: Equatable {
        var following = true
        /// A finger, or its momentum, moves the chat: nothing else does meanwhile. On the Mac also the
        /// wheel, a page up or down and the scroll bar's knob, which SwiftUI reports as a finger's.
        var touching = false
        /// The last end the reader had on screen under the finger. An answer or the keyboard moves
        /// the end away from a finger that went nowhere, so leaving is measured from here.
        var seenEnd: CGFloat = 0
        /// The next layout is a row's detail opening or closing.
        var disclosing = false
    }

    /// Where the chat is, in its content's coordinates.
    struct Place: Equatable {
        /// The bottom of what is visible, with the bar and the keyboard over it.
        var bottom: CGFloat
        /// The bottom that shows the last line right above the bar and the keyboard.
        var end: CGFloat
        /// The height of what is visible, with the bars and the keyboard over it.
        var screen: CGFloat

        var showsEnd: Bool { bottom >= end - 1 }
        var isNearEnd: Bool { bottom >= end - ChatFollowRule.margin }
    }

    /// How far from the end a finger leaves the chat still at it.
    static let margin: CGFloat = 60

    enum Event: Equatable {
        /// The chat came on screen, maybe again.
        case shown
        case touchBegan(Place)
        case touchEnded(Place)
        /// The chat moved over the same content and viewport.
        case moved(from: Place, to: Place)
        /// Rows arrived, grew, opened or went.
        case contentChanged(from: Place, to: Place)
        /// The keyboard, the bar or a rotation changed the room the chat has.
        case viewportChanged(Place)
        /// The reader is opening or closing a row's detail, which must stay where it is.
        case disclosed
        /// Earlier rows were added because the reader reached the top.
        case wentBack
        /// The user sent a prompt or started to speak.
        case spoke
        /// A pending permission's card appeared, in the block with this id.
        case permissionArrived(blockId: String)
    }

    enum Action: Equatable {
        case none
        case toEnd(animated: Bool)
        /// Bring the block with this id on screen, at its bottom.
        case toBlock(String)
    }

    static func decide(_ state: State, _ event: Event) -> (state: State, action: Action) {
        var next = state
        switch event {
        case .shown:
            // Leaving the screen can cut a touch short.
            next.touching = false
        case .touchBegan(let place):
            next.touching = true
            next.seenEnd = place.end
            return (next, .none)
        case .touchEnded(let place):
            next.touched(place)
            next.touching = false
        case .moved(let from, let to):
            if state.touching {
                next.touched(to)
            } else if to.bottom < from.bottom, to.bottom < to.end - to.screen {
                // A tap on the status bar or VoiceOver, which report no touch. While the keyboard moves,
                // SwiftUI reports for a frame a place off by its height: only more than a screen is the
                // reader's.
                next.following = false
            }
            return (next, .none)
        case .contentChanged(let from, let to):
            if state.touching {
                next.touched(to)
            } else if state.disclosing {
                next.disclosing = false
                next.following = to.showsEnd
                return (next, .none)
            } else if from.showsEnd || to.showsEnd {
                next.following = true
            }
        case .viewportChanged(let place):
            if !state.touching, place.showsEnd { next.following = true }
        case .disclosed:
            next.following = false
            next.disclosing = true
            return (next, .none)
        case .wentBack:
            next.following = false
            return (next, .none)
        case .spoke:
            next.following = true
            // Already there, an animation would only run behind the rows that arrive.
            return (next, .toEnd(animated: !state.following))
        case .permissionArrived(let blockId):
            return (next, state.following ? .none : .toBlock(blockId))
        }
        return (next, next.following && !next.touching ? .toEnd(animated: false) : .none)
    }
}

private extension ChatFollowRule.State {
    /// The chat is at `place` under the finger.
    mutating func touched(_ place: ChatFollowRule.Place) {
        if place.isNearEnd {
            following = true
            seenEnd = place.end
        } else if place.bottom < min(seenEnd, place.end) - ChatFollowRule.margin {
            following = false
        }
    }
}
