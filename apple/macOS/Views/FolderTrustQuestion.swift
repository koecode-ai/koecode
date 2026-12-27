// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// «Do you trust this folder?», asked right before a project is made on this Mac's engine when
/// the engine has no answer for its folder (`MacProjectActions.settleFolderTrust`, called only by
/// the local `project.create`): by «New project» from the sidebar (`NewProjectView`) and by «New
/// session» with a project «New project…» filled in (`NewSessionView`) alike. «Trust» or «Don't
/// Trust» (Escape); the engine keeps the answer and tells each agent of the project's sessions,
/// so none asks again in its terminal. The desktop's `useFolderTrustQuestion`, with the same
/// texts.
@Observable
final class FolderTrustQuestion {
    /// The folder being asked about, while the alert is up.
    private(set) var folder: URL?
    private var pending: CheckedContinuation<Bool, Never>?
    /// Counts the questions, so a dismissal answers only the question it dismissed.
    private var asked = 0

    var isAsking: Bool { folder != nil }

    /// Shows the question on `folder` and returns the user's answer: true trusts it. What the
    /// form passes as `MacProjectActions.createProject`'s `askTrust`.
    func ask(_ folder: URL) async -> Bool {
        // Never two at once: an earlier question left open counts as «Don't Trust».
        answer(false)
        asked += 1
        return await withCheckedContinuation { continuation in
            pending = continuation
            self.folder = folder
        }
    }

    func answer(_ trusted: Bool) {
        folder = nil
        let continuation = pending
        pending = nil
        continuation?.resume(returning: trusted)
    }

    /// The alert went away without its buttons (SwiftUI cleared it, as when the window closes
    /// with the sheet open): «Don't Trust», so the form's creation never waits forever. Run on
    /// the next turn of the main queue, since SwiftUI may clear the binding before it runs the
    /// button's action: a button that answered first leaves nothing for it to answer.
    func dismissed() {
        let question = asked
        DispatchQueue.main.async { [weak self] in
            guard let self, self.asked == question else { return }
            self.answer(false)
        }
    }
}

extension View {
    /// The alert of `question`, while it asks.
    func folderTrustAlert(_ question: FolderTrustQuestion) -> some View {
        // The buttons answer, and the alert goes when `folder` is cleared; one SwiftUI takes away
        // by itself counts as «Don't Trust».
        alert(L10n.folderTrustTitle, isPresented: Binding(get: { question.isAsking },
                                                          set: { if !$0 { question.dismissed() } }),
              presenting: question.folder) { _ in
            Button(L10n.folderTrustTrust) { question.answer(true) }
                .keyboardShortcut(.defaultAction)
            Button(L10n.folderTrustDecline, role: .cancel) { question.answer(false) }
        } message: { folder in
            Text(L10n.folderTrustMessage(folder: folder.tildeAbbreviatedPath))
        }
    }
}
