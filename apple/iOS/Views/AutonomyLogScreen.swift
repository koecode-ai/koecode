// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The decision history, «Lo que hizo Koe», on the iPhone (pushed) and the iPad (a sheet), from Koe's band, Koe's chat menu
// and the inbox. The engine serves the pages.

import SwiftUI

struct AutonomyLogScreen: View {
    @Environment(EngineAutonomyLog.self) private var log
    @Environment(\.dismiss) private var dismiss
    let onGoToSession: (UUID) -> Void

    var body: some View {
        AdaptiveScreen(L10n.autonomyLogTitle) {
            AutonomyLogView(
                items: log.items,
                hasMore: log.hasMore,
                isLoading: log.isLoading,
                error: log.error,
                onLoadMore: { Task { await log.loadMore() } },
                onGoToSession: { id in
                    dismiss()
                    onGoToSession(id)
                },
                onDisagree: { item, comment in Task { await log.disagree(item, comment: comment) } }
            )
        }
        .task { await log.reload() }
    }
}
