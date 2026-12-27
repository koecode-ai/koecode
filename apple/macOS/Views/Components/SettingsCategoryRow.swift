// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Settings category row with hover.

import SwiftUI

struct SettingsCategoryRow: View {
    let category: SettingsCategory
    let isSelected: Bool
    @State private var isHovered = false

    var body: some View {
        Label(category.displayName, systemImage: category.icon)
            .background(
                RoundedRectangle(cornerRadius: 8)
                    .fill(isHovered && !isSelected ? Color.primary.opacity(0.06) : Color.clear)
                    .padding(.horizontal, -6)
                    .padding(.vertical, -3)
            )
            .onHover { hovering in
                isHovered = hovering
            }
    }
}
