// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The title's island follows the focused panel, on the Mac and the iPad as on the desktop: what
// the capsule after the title holds for the focused leaf, a pure function over the panels as they
// are drawn. The rule is the one of the common table (`../assets/panel-layout/island.json`, its
// README), written here once and compared with every row of it by `PanelIslandCasesTests`. The
// focus is the layout's own (`PanelLayout.focus`), the same the tab bar and the frame show.

import CoreGraphics

/// An action of a tab's own in the island, in the common table's names.
enum IslandTabAction: String, CaseIterable {
    /// The agent seen as its chat or its terminal.
    case view
    /// Clear the agent's context.
    case clear
    /// «Cerrar terminal»: asks first, closes the shell in the engine and closes its panel, the
    /// agent taking its place when it was the only one.
    case closeTerminal
    /// «Cerrar la página»: closes the page, which leaves the layout.
    case closeWebPage

    /// Whether the action closes its panel as it closes what lives in it: with one of them the
    /// island has no «Cerrar panel» (one × only).
    var closesItsPanel: Bool { self == .closeTerminal || self == .closeWebPage }

    /// Each tab's own actions, in their order; a tab with none has no capsule of its own (Files,
    /// Knowledge, Git, Tasks…).
    static func of(_ tab: SessionTab) -> [IslandTabAction] {
        switch tab {
        case .agent: return [.view, .clear]
        case .shell: return [.closeTerminal]
        case .web: return [.closeWebPage]
        case .files, .tasks, .git, .plan, .sessions, .context, .mcp, .knowledge: return []
        }
    }
}

/// What the island's capsule holds for the focused panel.
struct PanelIsland: Equatable {
    /// The focused panel's tab.
    let tab: SessionTab
    /// The panel's mark at the start of the capsule, small and grey, not a button: the focused
    /// tab, only with two panels or more on screen (not in compact mode); otherwise nil.
    let icon: SessionTab?
    /// The tab's own actions, in order.
    let actions: [IslandTabAction]
    /// «Cerrar panel», last: with two panels or more on screen, never on the last panel nor in
    /// compact mode, nor when one of the tab's actions closes its panel already.
    let closePanel: Bool

    /// The island of `drawn`, the layout as the window draws it in `container` (nil: not laid out
    /// yet, which is not compact mode).
    init(_ drawn: PanelLayout, in container: CGSize?) {
        let tab = drawn.leaf(drawn.focus)?.active ?? .agent
        let compact = container.map { PanelMinimums.isCompact(drawn, in: $0) } ?? false
        let several = drawn.leaves.count > 1 && !compact
        let actions = IslandTabAction.of(tab)
        self.tab = tab
        self.icon = several ? tab : nil
        self.actions = actions
        self.closePanel = several && !actions.contains(where: \.closesItsPanel)
    }

    /// Whether the island has a capsule at all: something to show in it.
    var hasCapsule: Bool { icon != nil || !actions.isEmpty || closePanel }
}
