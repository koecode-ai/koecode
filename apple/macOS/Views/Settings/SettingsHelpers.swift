// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

// MARK: - Status Indicators

struct StatusIndicator: View {
    let isReady: Bool

    var body: some View {
        HStack(spacing: 4) {
            Circle()
                .fill(isReady ? Color.green : Color.orange)
                .frame(width: 8, height: 8)
            Text(isReady ? L10n.ready : L10n.loading)
                .font(.caption)
                .foregroundColor(.secondary)
        }
    }
}

#Preview("Status Indicators") {
    VStack(spacing: 20) {
        StatusIndicator(isReady: true)
        StatusIndicator(isReady: false)
    }
    .padding()
}
