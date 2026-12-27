// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The panels' keyboard shortcuts in the app's Window menu, on the Mac and the iPad with a
// keyboard, drawn from the one table of commands (`PanelCommand`). They reach the session on
// screen through the scene's focused value, which its view publishes wherever the keyboard is
// (the terminal, a page, a text field), so they work from inside any panel.

import SwiftUI

/// The session on screen's panels, as the window's commands see them.
struct SessionPanelsTarget {
    let panels: SessionPanels
    /// Does a command's action on the session and hands the keyboard to the panel that has the
    /// focus after it: the one place where the model's focus moves the system's.
    let perform: (SessionPanelAction) -> Void
}

extension FocusedValues {
    /// The panels of the session the scene shows; nil while it shows none, or shows something over
    /// it (Settings, a project's page).
    @Entry var sessionPanels: SessionPanelsTarget?
}

/// The commands of `PanelCommand`, each with its key, enabled when it does something to the
/// panels of the session on screen.
struct SessionPanelCommandButtons: View {
    @FocusedValue(\.sessionPanels) private var target

    var body: some View {
        ForEach(PanelCommand.allCases, id: \.self) { command in
            if command == .focusLeft || command == .splitRight { Divider() }
            let action = target.flatMap { command.action(in: $0.panels) }
            Button(command.title) {
                if let action { target?.perform(action) }
            }
            .keyboardShortcut(command.key, modifiers: command.modifiers)
            .disabled(action == nil)
        }
    }
}
