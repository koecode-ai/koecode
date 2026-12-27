// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Plan views shared by every platform: the icon and the colour of a step in its detail. They only read a `Plan`.

import KoeWire
import SwiftUI

extension PlanStepTree.Node {
    /// The colour of its badge (`L10n.planStepBadge`): orange is what waits for the person, and
    /// red a review that did not pass, which is no stop.
    var badgeTint: Color? {
        if let waitsFor { return waitsFor == .person ? .orange : nil }
        if let outcome = step.reviewOutcome, !outcome.passed || outcome.outdated { return outcome.outdated ? nil : .red }
        return switch state {
        case .done: .green
        case .working, .underway: .blue
        case .paused, .stopped, .ready, .pending, .skipped, .other: nil
        }
    }
}

extension PlanStepType {
    var icon: String {
        switch self {
        case .contract: "list.bullet.clipboard"
        case .build: "hammer"
        case .review: "checkmark.seal"
        case .fix: "arrow.triangle.2.circlepath"
        case .planner: "text.badge.plus"
        case .parallel: "rectangle.split.3x1"
        case .block: "square.stack"
        case .work, .other: "wrench.adjustable"
        }
    }
}
