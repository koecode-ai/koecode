// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// The message and the Commit button under the Git viewer's file list, on the iPad and the
/// iPhone. The message survives a refusal (a hook, no git identity), whose text shows under it;
/// it is cleared only once the engine made the commit.
struct GitCommitBar: View {
    let stagedCount: Int
    /// Commits with the trimmed message; throws with the reason worded for the user.
    let commit: (String) async throws -> Void

    @State private var message = ""
    @State private var isCommitting = false
    @State private var failure: String?

    private var canCommit: Bool {
        GitCommitRules.canCommit(stagedCount: stagedCount, message: message, isCommitting: isCommitting)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            TextField(L10n.gitCommitMessageHint, text: $message, axis: .vertical)
                .lineLimit(1...4)
                .textFieldStyle(.roundedBorder)
                .disabled(isCommitting)
            HStack {
                if isCommitting {
                    ProgressView()
                        .controlSize(.small)
                }
                Spacer()
                Button(L10n.gitCommitAction) { send() }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                    .disabled(!canCommit)
            }
            if let failure {
                Text(failure)
                    .font(.caption)
                    .foregroundStyle(.red)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(10)
    }

    private func send() {
        guard canCommit, let text = GitCommitRules.message(message) else { return }
        isCommitting = true
        failure = nil
        Task {
            do {
                try await commit(text)
                message = ""
            } catch {
                failure = error.localizedDescription
            }
            isCommitting = false
        }
    }
}
