// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The chevron that folds and unfolds a block of a plan's table (`PlanStepTable`).

import SwiftUI

/// The chevron that unfolds a block.
struct PlanRowChevron: View {
    let expanded: Bool
    let toggle: () -> Void

    var body: some View {
        Button {
            withAnimation(.easeInOut(duration: 0.15)) { toggle() }
        } label: {
            Image(systemName: "chevron.right")
                .font(.caption.weight(.semibold))
                .rotationEffect(.degrees(expanded ? 90 : 0))
                .foregroundStyle(.secondary)
                .frame(width: 14, height: 18)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(expanded ? L10n.planBlockFold : L10n.planBlockUnfold)
    }
}
