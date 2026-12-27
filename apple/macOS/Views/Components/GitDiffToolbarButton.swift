// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Toolbar button to view Git diffs
// Uses the Git properties of the active session

import SwiftUI

/// Shown only when the session has a Git repository.
struct GitDiffToolbarButton: View {
    let session: MacPanelResources
    @Binding var isShowingDiff: Bool

    var body: some View {
        if session.isGitRepository {
            Button(action: { isShowingDiff.toggle() }) {
                ZStack(alignment: .topTrailing) {
                    Image(systemName: "arrow.triangle.branch")
                        .foregroundColor(isShowingDiff ? .accentColor : nil)

                    // The number of changes, only while the diff is not shown.
                    if session.gitChangesCount > 0 && !isShowingDiff {
                        Text("\(min(session.gitChangesCount, 99))")
                            .font(.system(size: 9, weight: .bold))
                            .foregroundColor(.white)
                            .padding(.horizontal, 4)
                            .padding(.vertical, 1)
                            .background(Color.orange)
                            .clipShape(Capsule())
                            .offset(x: 8, y: -6)
                    }
                }
            }
            .help(isShowingDiff ? "Volver al terminal" : "Ver cambios de Git (\(session.gitChangesCount))")
        }
    }
}
