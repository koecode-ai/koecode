// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// View that shows a standalone shell terminal in the session's working directory.
// Uses the shell associated with the session (lazy, kept while the session is active).

import SwiftUI
import AppKit

struct ShellTerminalView: View {
    let session: MacPanelResources

    var body: some View {
        let shell = session.getOrCreateShell()
        TerminalContainerView(session: shell)
            .panelSurface(Color(nsColor: shell.backgroundColor))
            .id(session.id)
    }
}
