// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The floating capsule of glass of the web preview's screens (its address bar, the annotation
// editor's tools): one look and one size for both.

import SwiftUI

/// A capsule of the app's glass that floats over a page, with its buttons in a row.
struct FloatingGlassBar<Content: View>: View {
    static var height: CGFloat { 50 }

    @ViewBuilder let content: Content

    var body: some View {
        HStack(spacing: 0) { content }
            .padding(.horizontal, 6)
            .frame(height: Self.height)
            .clipShape(.capsule)
            .glassEffect(.regular.interactive(), in: .capsule)
    }
}

/// One button of a `FloatingGlassBar`: a symbol, dimmed while disabled, named for VoiceOver.
struct FloatingGlassBarButton: View {
    let symbol: String
    let label: String
    var enabled = true
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 17, weight: .medium))
                .frame(width: 40, height: 44)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .foregroundStyle(enabled ? AnyShapeStyle(.primary) : AnyShapeStyle(.tertiary))
        .disabled(!enabled)
        .accessibilityLabel(label)
    }
}
