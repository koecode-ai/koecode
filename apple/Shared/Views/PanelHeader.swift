// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared header for the session panels that need it: used only when it
// provides real controls (`trailing` slot, back button) or information (git
// branch, badge). Panel split/close handling lives in the session's tab bar,
// not here.

import SwiftUI

public struct PanelHeader<Trailing: View>: View {
    private let icon: String
    private let title: String
    private let badge: Int
    private let trailing: Trailing
    /// When set, the icon and the title become a back button (chevron and title in the accent color),
    /// for detail views that take the place of their parent panel.
    private let onBack: (() -> Void)?
    private let backHelp: String?

    public init(
        icon: String,
        title: String,
        badge: Int = 0,
        onBack: (() -> Void)? = nil,
        backHelp: String? = nil,
        @ViewBuilder trailing: () -> Trailing
    ) {
        self.icon = icon
        self.title = title
        self.badge = badge
        self.onBack = onBack
        self.backHelp = backHelp
        self.trailing = trailing()
    }

    public var body: some View {
        HStack(spacing: 8) {
            if let onBack {
                Button(action: onBack) {
                    HStack(spacing: 4) {
                        Image(systemName: "chevron.left")
                            .font(.system(size: PanelHeaderMetrics.iconSize, weight: .semibold))
                        Text(title)
                            .font(.system(size: PanelHeaderMetrics.titleSize, weight: .medium))
                    }
                    .foregroundColor(.accentColor)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(backHelp ?? title)
            } else {
                Image(systemName: icon)
                    .font(.system(size: PanelHeaderMetrics.iconSize))
                    .foregroundColor(.accentColor)

                Text(title)
                    .font(.system(size: PanelHeaderMetrics.titleSize, weight: .medium))
            }

            if badge > 0 {
                Text("\(min(badge, 99))")
                    .font(.caption2)
                    .fontWeight(.bold)
                    .foregroundColor(.white)
                    .padding(.horizontal, 5)
                    .padding(.vertical, 1)
                    .background(Capsule().fill(Color.orange))
            }

            Spacer()

            trailing
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .frame(height: PanelHeaderMetrics.height)
        #if os(macOS)
        .background(Color(NSColor.controlBackgroundColor).opacity(0.5))
        #else
        .background(Color(.secondarySystemBackground).opacity(0.8))
        #endif
    }
}

// MARK: - Shared metrics
//
// Every panel's header is as high as the web preview's, which needs room for its address bar, so
// a split with it lines up.
public enum PanelHeaderMetrics {
    #if os(iOS)
    public static let height: CGFloat = 40
    public static let iconSize: CGFloat = 13
    public static let titleSize: CGFloat = 13
    #else
    public static let height: CGFloat = 36
    public static let iconSize: CGFloat = 12
    public static let titleSize: CGFloat = 12
    #endif
}

// Lets a header do without the `trailing` slot.
extension PanelHeader where Trailing == EmptyView {
    public init(
        icon: String,
        title: String,
        badge: Int = 0,
        onBack: (() -> Void)? = nil,
        backHelp: String? = nil
    ) {
        self.init(
            icon: icon,
            title: title,
            badge: badge,
            onBack: onBack,
            backHelp: backHelp,
            trailing: { EmptyView() }
        )
    }
}
