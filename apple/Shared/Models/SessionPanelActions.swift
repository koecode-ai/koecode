// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the session's tab bar, its menu, the shortcuts, a drop on the panels and an agent's page do
// to the panels, as operations of the common model (`PanelLayout`): the one place where the Mac
// and the iPad turn a gesture into a layout. Each gesture is one operation of the common table
// (`assets/panel-layout/`), focus included: no panel has a role by its place, and nothing here
// moves the focus after the operation.

import Foundation

/// A gesture on the session's panels.
enum SessionPanelAction: Equatable {
    /// A click or a tap on a tab, and what the app opens by itself (Git from the agent's branch,
    /// Files for a file an agent opens, back to the agent, the plan's tab, a pending tab): `show`.
    /// A tab on screen is activated where it is and its panel takes the focus; another one opens
    /// in the focused panel.
    case show(SessionTab)
    /// «Split» toward `edge` from the tab's menu or a shortcut: the tab in a new panel on that
    /// side of the focused one (`split`).
    case split(SessionTab, edge: PanelEdge)
    /// «Split» toward `edge` in the «Whole window» submenu of the tab's menu: the tab in a new
    /// panel on that whole side, beside all the others (`splitRoot`).
    case splitRoot(SessionTab, edge: PanelEdge)
    /// ⌘-click: a tab another panel shows closes that panel (`close`); any other opens on the
    /// right of the focused panel (`split`).
    case toggleBeside(SessionTab)
    /// «Close panel» on a tab on screen: its panel closes (`close`).
    case closePanel(showing: SessionTab)
    /// «Close panel» from the keyboard: the focused panel closes (`close`).
    case closeFocusedPanel
    /// A click or a tap inside a panel: it takes the focus (`focus`).
    case focus(PanelLeafID)
    /// The focus to the panel next to the focused one (`focus(direction)`).
    case moveFocus(PanelDirection)
    /// A tab dropped on the panels: on a panel's edge, in a new panel there (`split`); on its
    /// center, in place of the panel's tab (`join`); on the outer edge of them all, in a new panel
    /// on that whole side (`splitRoot`).
    case drop(SessionTab, on: PanelDropTarget)
    /// An agent opened a page (`open_webview`) with its presentation (`placeWebPage`).
    case placeWebPage(presentation: String?)
    /// The page went (the island's «Cerrar la página», or closed from another device): the layout without the Web tab, as
    /// it is drawn while the session has no page (`resolve`).
    case closeWebPage
    /// «Cerrar terminal» from the island: the shell's panel closes (`close`); when it was the only
    /// panel, the agent takes its place in it (`show`).
    case closeTerminal
}

extension PanelLayout {
    /// The tab of the focused panel, the one the tab bar shows as selected.
    var focusedTab: SessionTab { leaf(focus)?.active ?? .agent }

    /// The tabs every other panel shows, accented in the tab bar.
    var otherPanelTabs: Set<SessionTab> {
        Set(leaves.filter { $0.id != focus }.map(\.active))
    }

    /// Every tab on screen.
    var shownTabs: Set<SessionTab> {
        Set(leaves.map(\.active))
    }

    /// This layout after `action`.
    func applying(_ action: SessionPanelAction) -> PanelLayout {
        var layout = self
        switch action {
        case .show(let tab):
            layout.show(tab)
        case .split(let tab, let edge):
            layout.split(tab, beside: focus, edge: edge)
        case .splitRoot(let tab, let edge):
            layout.splitRoot(tab, edge: edge)
        case .toggleBeside(let tab):
            if let shown = leafID(containing: tab), shown != focus {
                layout.close(shown)
            } else {
                layout.split(tab, beside: focus, edge: .right)
            }
        case .closePanel(let tab):
            guard let shown = leafID(containing: tab) else { return self }
            layout.close(shown)
        case .closeFocusedPanel:
            layout.close(focus)
        case .focus(let leaf):
            layout.moveFocus(to: leaf)
        case .moveFocus(let direction):
            layout.moveFocus(direction)
        case .drop(let tab, let target):
            switch target {
            case .root(let edge):
                layout.splitRoot(tab, edge: edge)
            case .panel(let leaf, let zone):
                if let edge = zone.edge {
                    layout.split(tab, beside: leaf, edge: edge)
                } else {
                    layout.join(tab, into: leaf)
                }
            }
        case .placeWebPage(let presentation):
            layout.placeWebPage(presentation: presentation)
        case .closeWebPage:
            layout = resolve(hidden: [.web])
        case .closeTerminal:
            guard let shown = leaves.first(where: { $0.active == .shell })?.id else { return self }
            if leaves.count > 1 {
                layout.close(shown)
            } else {
                layout.show(.agent)
            }
        }
        return layout
    }
}
