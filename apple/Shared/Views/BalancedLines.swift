// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Text in balanced lines, as CSS's `text-wrap: balance`: the welcome's pages on the Mac and the home on every
// platform.

import SwiftUI

/// A text in balanced lines, as CSS's `text-wrap: balance`: as few lines as `maxWidth` (or the
/// width offered, if narrower) allows, each about as long as the others, so no word is left
/// alone on the last one. The text is as wide as its longest line.
struct BalancedLines: Layout {
    let maxWidth: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let text = subviews.first else { return .zero }
        let width = Self.balancedWidth(of: text, within: min(maxWidth, proposal.width ?? maxWidth))
        // The height offered goes to the text as it is: offered none (the window's minimum size
        // asks with zero), a text truncates as any other, instead of claiming one line a word.
        return text.sizeThatFits(ProposedViewSize(width: width, height: proposal.height))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: CGPoint(x: bounds.midX, y: bounds.minY), anchor: .top,
                              proposal: ProposedViewSize(width: bounds.width, height: bounds.height))
    }

    /// The narrowest width at which `text` takes no more lines than at `available`.
    static func balancedWidth(of text: LayoutSubview, within available: CGFloat) -> CGFloat {
        let oneLine = text.sizeThatFits(.unspecified)
        guard oneLine.width > available else { return oneLine.width }
        let height = text.sizeThatFits(ProposedViewSize(width: available, height: nil)).height
        var narrow: CGFloat = 0
        var wide = available
        while wide - narrow > 0.5 {
            let middle = (narrow + wide) / 2
            if text.sizeThatFits(ProposedViewSize(width: middle, height: nil)).height <= height + 0.5 {
                wide = middle
            } else {
                narrow = middle
            }
        }
        return wide.rounded(.up)
    }
}

extension View {
    /// The text in balanced lines (`BalancedLines`), at most `maxWidth` wide.
    func balancedLines(maxWidth: CGFloat) -> some View {
        BalancedLines(maxWidth: maxWidth).callAsFunction { self }
    }
}
