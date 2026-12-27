// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// Asks for the calls whose input the chat holds clipped (`ChatMessage.clippedItem`) while what
/// they say is on screen, one at a time: each row then draws again, whole. It shows the spinner
/// while they travel and a failure with its retry, and nothing once none is clipped.
struct WholeItemLoad: View {
    let items: [String]
    @Environment(\.imageSession) private var session
    @State private var failed = false
    @State private var attempt = 0

    private struct Request: Equatable {
        let item: String
        let connection: Int?
        let attempt: Int
    }

    var body: some View {
        if let item = items.first {
            Group {
                if failed {
                    HStack(spacing: 8) {
                        Text(L10n.chatHistoryFailed).foregroundStyle(.secondary)
                        Button(L10n.retry) { attempt += 1 }
                            .buttonStyle(.plain)
                            .foregroundStyle(Color.accentColor)
                    }
                    .font(.caption)
                } else {
                    ProgressView().controlSize(.small)
                }
            }
            .task(id: Request(item: item, connection: session?.imageConnection, attempt: attempt)) {
                failed = false
                do { try await session?.loadWholeItem?(item) } catch { failed = !Task.isCancelled }
            }
        }
    }
}
