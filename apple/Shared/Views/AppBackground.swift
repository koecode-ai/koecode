// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Reusable gradient background for iOS and macOS

import SwiftUI

/// The app's background: two faint radial gradients on iOS, the window's own on the Mac.
public struct AppBackground: View {
    public init() {}

    public var body: some View {
        ZStack {
            #if os(iOS)
            Color(UIColor.systemBackground)

            RadialGradient(
                colors: [
                    Color.blue.opacity(0.15),
                    Color.clear
                ],
                center: .topLeading,
                startRadius: 0,
                endRadius: 400
            )

            RadialGradient(
                colors: [
                    Color.purple.opacity(0.1),
                    Color.clear
                ],
                center: .bottomTrailing,
                startRadius: 0,
                endRadius: 350
            )
            #else
            Color(NSColor.windowBackgroundColor)
            #endif
        }
        .ignoresSafeArea()
    }
}

public struct AppBackgroundModifier: ViewModifier {
    public func body(content: Content) -> some View {
        content.background(AppBackground())
    }
}

public extension View {
    func appBackground() -> some View {
        modifier(AppBackgroundModifier())
    }
}
