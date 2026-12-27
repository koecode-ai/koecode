// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shows a terminal of MacPanelResources.

import SwiftUI
import AppKit

extension EnvironmentValues {
    @Entry var panelKeyboardRequest = 0
}

struct TerminalContainerView: NSViewRepresentable {
    let session: MacTerminal
    @Environment(\.isFocusedPanel) private var isFocusedPanel

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    func makeNSView(context: Context) -> NSView {
        let containerView = NSView()
        containerView.wantsLayer = true

        let terminalView = session.terminalView
        terminalView.translatesAutoresizingMaskIntoConstraints = false
        containerView.addSubview(terminalView)

        NSLayoutConstraint.activate([
            terminalView.topAnchor.constraint(equalTo: containerView.topAnchor),
            terminalView.bottomAnchor.constraint(equalTo: containerView.bottomAnchor),
            terminalView.leadingAnchor.constraint(equalTo: containerView.leadingAnchor),
            terminalView.trailingAnchor.constraint(equalTo: containerView.trailingAnchor)
        ])

        return containerView
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        context.coordinator.focus.update(session.terminalView, selected: isFocusedPanel == true,
                                         request: context.environment.panelKeyboardRequest)
        if !context.coordinator.fitted {
            context.coordinator.fitted = true
            DispatchQueue.main.async { session.fit() }
        }
    }

    class Coordinator {
        var focus = TerminalPanelFocus()
        var fitted = false
    }
}

/// Per mount, since a session reuses the same native view across visits.
/// The border and the keyboard follow the same selection, even if the agent
/// starts late. Subsequent output and layout updates never reclaim focus.
struct TerminalPanelFocus {
    private var selected: Bool?
    private var lastRequest = 0

    @MainActor
    mutating func update(_ view: NSView, selected: Bool, request: Int) {
        guard self.selected != selected || lastRequest != request,
              let terminal = view as? RendererAwareTerminalView else { return }
        lastRequest = request
        self.selected = selected
        if selected {
            terminal.requestFocus()
        } else {
            terminal.releasePanelFocus()
        }
    }
}
