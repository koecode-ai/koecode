// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit

/// The question before quitting with files edited and not saved in any session, on screen or not: their text is only in memory.
@MainActor
enum UnsavedFilesQuestion {
    private static let shownFiles = 6

    /// Nil when nothing would be lost. The first button, also Return's and Escape's, stays in the app;
    /// the second one quits.
    static func alert(for state: AppState?) -> NSAlert? {
        let lines = (state?.sessions.values ?? [:].values)
            .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
            .flatMap { session in
                EditorStateRegistry.shared.unsavedFiles(of: session.id).map { "\($0.lastPathComponent) (\(session.name))" }
            }
        guard !lines.isEmpty else { return nil }
        var shown = Array(lines.prefix(shownFiles))
        if lines.count > shownFiles { shown.append(L10n.quitUnsavedMore(count: lines.count - shownFiles)) }

        let alert = NSAlert()
        alert.messageText = L10n.quitUnsavedTitle
        alert.informativeText = L10n.quitUnsavedFiles(files: shown.joined(separator: "\n"))
        alert.alertStyle = .warning
        alert.addButton(withTitle: L10n.cancel)
        alert.addButton(withTitle: L10n.quitUnsavedQuit).hasDestructiveAction = true
        return alert
    }
}
