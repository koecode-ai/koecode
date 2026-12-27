// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

extension View {
    /// The question of a save that found another program's changes (`FileWriteOutcome.changed`),
    /// while there is a `conflict`: writing over them or going on with the text unsaved.
    func overwriteAlert<Conflict>(presenting conflict: Conflict?,
                                  overwrite: @escaping (Conflict) -> Void,
                                  keepEditing: @escaping (Conflict) -> Void) -> some View {
        alert(L10n.filesOverwriteTitle, isPresented: Binding(get: { conflict != nil }, set: { _ in }),
              presenting: conflict) { conflict in
            Button(L10n.filesOverwrite, role: .destructive) { overwrite(conflict) }
            Button(L10n.projectContextKeepEditing, role: .cancel) { keepEditing(conflict) }
        } message: { _ in
            Text(L10n.filesOverwriteMessage)
        }
    }
}
