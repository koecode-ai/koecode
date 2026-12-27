// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// The strip a view of a project on the engine shows above its data while the engine is not
/// there for it, and after a write the engine did not take. Nothing when all is well.
struct EngineDataStatusBanner: View {
    let status: EngineDataStatus
    var writeError: String?

    var body: some View {
        VStack(spacing: 0) {
            if let message = status.message {
                row(message, systemImage: status == .loading ? "hourglass" : "bolt.horizontal.circle",
                    tint: status == .loading ? .secondary : .orange)
            }
            if let writeError {
                row(writeError, systemImage: "exclamationmark.triangle", tint: .red)
            }
        }
    }

    private func row(_ text: String, systemImage: String, tint: Color) -> some View {
        HStack(spacing: 6) {
            Image(systemName: systemImage)
                .foregroundStyle(tint)
            Text(text)
                .font(.system(size: PanelHeaderMetrics.titleSize))
                .foregroundStyle(.secondary)
                .lineLimit(2)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(tint.opacity(0.08))
    }
}
