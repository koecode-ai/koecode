// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The decision history, «Lo que hizo Koe», on the Mac, opened from Koe's band and from the
// inbox. The iPhone's `EngineAutonomyLog` pages the engine's
// `autonomy_log.*`, read when the sheet opens.

import SwiftUI

struct MacAutonomyLogSheet: View {
    @Environment(MacOSServices.self) private var services
    @Environment(\.dismiss) private var dismiss
    var onOpenSession: (SessionSnapshot) -> Void = { _ in }
    /// A remote engine's Koe: that engine's log, and its sessions open on it. Nil: the local
    /// engine's.
    var remoteEngine: UUID?

    @State private var log: EngineAutonomyLog?

    var body: some View {
        NavigationStack {
            AutonomyLogView(
                items: log?.items ?? [],
                hasMore: log?.hasMore ?? false,
                isLoading: log?.isLoading ?? true,
                error: log?.error,
                onLoadMore: { Task { await log?.loadMore() } },
                onGoToSession: { id in
                    if let remoteEngine {
                        dismiss()
                        services.macEngines.openSession(MacEngines.sessionId(id, engine: remoteEngine),
                                                        engine: remoteEngine)
                        return
                    }
                    guard let config = services.openPanels.sidebar.sessions.first(where: { $0.id == id }) else { return }
                    dismiss()
                    onOpenSession(config)
                },
                onDisagree: { item, comment in
                    let text = comment.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !text.isEmpty else { return }
                    Task { await log?.disagree(item, comment: text) }
                }
            )
            .navigationTitle(L10n.autonomyLogTitle)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(L10n.close) { dismiss() }
                }
            }
        }
        .frame(minWidth: 500, idealWidth: 560, minHeight: 520, idealHeight: 640)
        .task {
            // A remote engine's log, never the local one in its place.
            let log: EngineAutonomyLog
            if let remoteEngine {
                guard let remote = services.macEngines.connection(for: remoteEngine)?.autonomyLog else { return }
                log = remote
            } else {
                log = services.koeSettings.engineLog()
            }
            self.log = log
            await log.reload()
        }
    }
}
