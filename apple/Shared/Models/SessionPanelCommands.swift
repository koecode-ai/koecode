// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What a tab's menu in the session's tab bar and the panels' keyboard shortcuts offer, on the Mac
// and the iPad: pure functions over the session's panels as they are drawn. Each entry and each
// command is a gesture of `SessionPanelAction`, so an operation of the common model, and is enabled
// only when that operation changes the layout and, for a split, fits by the panels' minimums
// (`PanelMinimums.canSplit` and `canSplitRoot`, the checks a dragged tab uses too).

import SwiftUI

/// A session's panels as its tab bar's menu and the shortcuts see them.
struct SessionPanels: Equatable {
    /// The layout as it is drawn (`PanelLayoutStore.drawn`).
    var layout: PanelLayout
    /// The tabs the tab bar hides (`SessionTabRules.hidden`).
    var hidden: Set<SessionTab>
    /// The size the panels are drawn in: `PanelTreeView`'s container. Zero until it is drawn,
    /// when nothing fits.
    var size: CGSize

    /// Whether `tab` can open in a new panel on `edge` of the focused one: the split changes the
    /// layout, and both panels fit by their minimums as the focused one is drawn.
    func canSplit(_ tab: SessionTab, toward edge: PanelEdge) -> Bool {
        layout.applying(.split(tab, edge: edge)) != layout
            && PanelMinimums.canSplit(layout.focus, toward: edge, with: tab, in: layout, size: size)
    }

    /// Whether `tab` can open in a new panel on the whole `edge` of the window: it changes the
    /// layout, and the one it leaves fits by its panels' minimums.
    func canSplitRoot(_ tab: SessionTab, toward edge: PanelEdge) -> Bool {
        layout.applying(.splitRoot(tab, edge: edge)) != layout
            && PanelMinimums.canSplitRoot(layout, toward: edge, with: tab, size: size)
    }

    /// The first tab of the tab bar, in its order and without the hidden ones, that no panel shows:
    /// the one a «Split» shortcut opens.
    var firstTabOffScreen: SessionTab? {
        let shown = layout.shownTabs
        return SessionTab.allCases.first { !hidden.contains($0) && !shown.contains($0) }
    }

    /// The menu of `tab` in the tab bar: «Split» toward each edge of the focused panel, so any
    /// panel splits once it has the focus; while two panels or more are, the «Whole window» submenu,
    /// with «Split» toward each side of them all; and «Close panel» for a tab on screen, also with
    /// two panels or more. An entry that would change nothing, or that does not fit, is disabled,
    /// and so is the submenu when all of its own are.
    func menu(for tab: SessionTab) -> [SessionTabMenuEntry] {
        var entries = SessionTabMenuEntry.splitEdges.map { edge in
            SessionTabMenuEntry(kind: .split(edge), isEnabled: canSplit(tab, toward: edge))
        }
        guard layout.leaves.count > 1 else { return entries }
        let sides = SessionTabMenuEntry.splitEdges.map { edge in
            SessionTabMenuEntry(kind: .splitRoot(edge), isEnabled: canSplitRoot(tab, toward: edge))
        }
        entries.append(SessionTabMenuEntry(kind: .wholeWindow, isEnabled: sides.contains(where: \.isEnabled), submenu: sides))
        if layout.shownTabs.contains(tab) {
            entries.append(SessionTabMenuEntry(kind: .closePanel, isEnabled: true))
        }
        return entries
    }
}

/// An entry of a tab's menu in the session's tab bar.
struct SessionTabMenuEntry: Hashable {
    enum Kind: Hashable {
        /// The tab in a new panel on this edge of the focused one (`split`).
        case split(PanelEdge)
        /// The submenu of the four `splitRoot`.
        case wholeWindow
        /// The tab in a new panel on this whole side of the window (`splitRoot`).
        case splitRoot(PanelEdge)
        /// The panel that shows the tab closes (`close`).
        case closePanel
    }

    let kind: Kind
    let isEnabled: Bool
    /// The entries a submenu opens, in order; empty for an entry that does something itself.
    var submenu: [SessionTabMenuEntry] = []

    /// The edges «Split» offers, in the menu's order.
    static let splitEdges: [PanelEdge] = [.left, .right, .top, .bottom]
}

extension SessionTabMenuEntry.Kind {
    /// What the entry does on `tab`; nil for a submenu, whose entries do.
    func action(for tab: SessionTab) -> SessionPanelAction? {
        switch self {
        case .split(let edge): return .split(tab, edge: edge)
        case .wholeWindow: return nil
        case .splitRoot(let edge): return .splitRoot(tab, edge: edge)
        case .closePanel: return .closePanel(showing: tab)
        }
    }

    var title: String {
        switch self {
        case .split(.left), .splitRoot(.left): return L10n.panelSplitLeft
        case .split(.right), .splitRoot(.right): return L10n.panelSplitRight
        case .split(.top), .splitRoot(.top): return L10n.panelSplitUp
        case .split(.bottom), .splitRoot(.bottom): return L10n.panelSplitDown
        case .wholeWindow: return L10n.panelWholeWindow
        case .closePanel: return L10n.tabContextClosePanel
        }
    }

    var systemImage: String {
        switch self {
        case .split(.left), .splitRoot(.left): return "rectangle.lefthalf.inset.filled"
        case .split(.right), .splitRoot(.right): return "rectangle.righthalf.inset.filled"
        case .split(.top), .splitRoot(.top): return "rectangle.tophalf.inset.filled"
        case .split(.bottom), .splitRoot(.bottom): return "rectangle.bottomhalf.inset.filled"
        case .wholeWindow: return "rectangle.inset.filled"
        case .closePanel: return "xmark"
        }
    }
}

/// The panels' keyboard shortcuts, in the Window menu of the Mac and of the iPad with a keyboard:
/// the one table both apps draw their commands from (`SessionPanelCommandButtons`). No other
/// shortcut moves, opens or closes a panel.
enum PanelCommand: CaseIterable, Hashable {
    case focusLeft, focusRight, focusUp, focusDown
    case splitRight, splitDown
    case closePanel

    var title: String {
        switch self {
        case .focusLeft: return L10n.panelFocusLeft
        case .focusRight: return L10n.panelFocusRight
        case .focusUp: return L10n.panelFocusUp
        case .focusDown: return L10n.panelFocusDown
        case .splitRight: return L10n.panelSplitRight
        case .splitDown: return L10n.panelSplitDown
        case .closePanel: return L10n.tabContextClosePanel
        }
    }

    /// ⌥⌘ and an arrow move the focus; ⌃⌥⌘ and an arrow split; ⌥⌘W closes.
    var key: KeyEquivalent {
        switch self {
        case .focusLeft: return .leftArrow
        case .focusRight, .splitRight: return .rightArrow
        case .focusUp: return .upArrow
        case .focusDown, .splitDown: return .downArrow
        case .closePanel: return "w"
        }
    }

    var modifiers: EventModifiers {
        switch self {
        case .splitRight, .splitDown: return [.control, .option, .command]
        default: return [.option, .command]
        }
    }

    /// What the command does to `panels`, or nil while it is disabled:
    /// - the focus moves to the panel on that side (`focus(direction)`), when there is one;
    /// - «Split» opens the first tab off screen (`SessionPanels.firstTabOffScreen`) in a new panel
    ///   on that side of the focused one (`split`), when there is one and it fits;
    /// - «Close panel» closes the focused panel (`close`), when it is not the only one.
    func action(in panels: SessionPanels) -> SessionPanelAction? {
        switch self {
        case .focusLeft, .focusRight, .focusUp, .focusDown:
            let action = SessionPanelAction.moveFocus(direction)
            return panels.layout.applying(action) != panels.layout ? action : nil
        case .splitRight, .splitDown:
            let edge: PanelEdge = self == .splitRight ? .right : .bottom
            guard let tab = panels.firstTabOffScreen, panels.canSplit(tab, toward: edge) else { return nil }
            return .split(tab, edge: edge)
        case .closePanel:
            return panels.layout.leaves.count > 1 ? .closeFocusedPanel : nil
        }
    }

    private var direction: PanelDirection {
        switch self {
        case .focusLeft: return .left
        case .focusUp: return .up
        case .focusDown: return .down
        default: return .right
        }
    }
}
