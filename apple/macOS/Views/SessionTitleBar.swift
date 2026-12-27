// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The title island of a local session in the window's toolbar: its project and its session, each
// opening its actions in a popover. The islands around it, the iPad's too, are in
// Shared/Views/SessionIslands.swift.

import SwiftUI

/// The avatar belongs to the title island but neither menu owns its hit area.
struct MacSessionAvatar: View {
    let key: UUID
    let name: String
    let project: ProjectSummary?
    let isKoe: Bool
    let observed: ObservedSession
    let engine: EnginePresentation
    @Environment(\.macNoticeRouter) private var router

    var body: some View {
        if let router {
            SessionAvatar(size: .mac, project: project, isKoe: isKoe,
                          sessionColor: observed.sessionStatusColor, engine: engine,
                          actions: router.actions(key, name: name))
                .fixedSize()
                .layoutPriority(1)
        }
    }
}

/// The window title of a local session, its island's two parts pressed apart, as Xcode's
/// scheme and destination: the project (its icon and name), whose popover holds its sidebar
/// row's menu after «Nueva sesión», «›», and the session (its name, ▾), whose popover holds its
/// row's menu. Koe, and a session outside any project, have the session's part alone.
struct MacSessionTitleMenu: View {
    @Environment(MacOSServices.self) private var services
    let session: MacPanelResources
    let openPanels: MacOpenPanels
    let observed: ObservedSession
    /// «Nueva sesión» in the project, as the sidebar's + inside it.
    let newSession: (UUID) -> Void

    var body: some View {
        let config = openPanels.sidebar.sessions.first { $0.id == session.id } ?? openPanels.appState?.sessions[session.id] ?? SessionSnapshot(id: session.id)
        let current = WindowTitleItem.titleData(for: session, in: openPanels)
        let engine = services.engineService.presentation
        HStack(spacing: 2) {
            MacSessionAvatar(key: MacEngines.localKey, name: openPanels.actions.localEngineDisplayName,
                             project: openPanels.sidebar.project(of: session), isKoe: current.isKoe,
                             observed: observed, engine: engine)
            if current.projectName != nil, let project = openPanels.sidebar.project(of: session) {
                Text(current.projectName ?? "").foregroundStyle(.secondary)
                    .macProjectContextMenu(project: project, openPanels: openPanels,
                                           placement: .title(newSession: { newSession(project.id) }))
                SessionTitleSeparator()
            }
            SessionTitleNameLabel(session: current, showsChevron: true, showsKoeIcon: false)
                .macSessionContextMenu(config: config, isRunning: true, observed: observed,
                                       openPanels: openPanels, placement: .title)
                .accessibilityValue(engine.notice?.title ?? observed.phaseText)
        }
        .environment(\.macMenuOnline, engine.liveState.isConnected)
        // New menus for each session: their dialogs' state is the session's.
        .id(session.id)
    }
}
