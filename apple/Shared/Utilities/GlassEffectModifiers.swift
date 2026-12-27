// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// ViewModifiers to apply glassEffect with dynamic parameters.

import SwiftUI

// MARK: - Glass Effect Modifiers

struct GlassEffectRectModifier: ViewModifier {
    let tint: Color?
    let cornerRadius: CGFloat

    func body(content: Content) -> some View {
        if let tint = tint {
            content.glassEffect(.regular.tint(tint), in: .rect(cornerRadius: cornerRadius))
        } else {
            content.glassEffect(.regular, in: .rect(cornerRadius: cornerRadius))
        }
    }
}

struct GlassEffectCapsuleModifier: ViewModifier {
    let tint: Color?

    init(tint: Color? = nil) {
        self.tint = tint
    }

    func body(content: Content) -> some View {
        if let tint = tint {
            content.glassEffect(.regular.tint(tint), in: .capsule)
        } else {
            content.glassEffect(.regular, in: .capsule)
        }
    }
}

struct CompatGlassEffectContainer<Content: View>: View {
    let content: Content

    init(@ViewBuilder content: () -> Content) {
        self.content = content()
    }

    var body: some View {
        GlassEffectContainer {
            content
        }
    }
}

// MARK: - Glass Effect View Extensions

extension View {
    @ViewBuilder
    func compatGlassEffect(
        tint: Color? = nil,
        cornerRadius: CGFloat = 12
    ) -> some View {
        if let tint = tint {
            self.glassEffect(.regular.tint(tint), in: .rect(cornerRadius: cornerRadius))
        } else {
            self.glassEffect(.regular, in: .rect(cornerRadius: cornerRadius))
        }
    }
}
