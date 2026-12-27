// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The session's "Tareas" tab: the project board with the area filter,
// opened on the session's default area, plus that area's picker.

import SwiftUI

struct SessionTasksView: View {
    let sessionId: UUID

    @Environment(MacOSServices.self) private var services
    @Environment(MacOpenPanels.self) private var openPanels
    @State private var filter: TaskBoardScope = .all
    @State private var isNamingArea = false
    @State private var newAreaName = ""

    var body: some View {
        if let list = services.taskList(forSession: sessionId) {
            let scope = TaskScope(list.config)
            let areas = services.projectData.taskAreas(in: scope, sessions: openPanels.sidebar.sessions)
            VStack(spacing: 0) {
                header(list, areas: areas)
                    .padding(.horizontal, 12)
                    .frame(height: PanelHeaderMetrics.height)
                    .background(Color(NSColor.controlBackgroundColor).opacity(0.5))
                Divider()
                // A project on the engine shows the engine's state, never the app's copy.
                if let engine = services.projectData.tasks(for: scope) {
                    EngineDataStatusBanner(status: engine.status, writeError: engine.lastWriteError)
                }
                TaskBoardView(
                    store: list.store,
                    scope: filter,
                    areas: areas,
                    resolveArea: { canonicalArea($0, in: scope) },
                    defaultArea: list.config.taskArea
                )
                .padding(10)
            }
            .onChange(of: list.config.taskArea, initial: true) { _, area in
                filter = area.map { .area($0) } ?? .all
            }
            .alert(L10n.taskBoardNewAreaTitle, isPresented: $isNamingArea) {
                TextField(L10n.taskBoardNewAreaPlaceholder, text: $newAreaName)
                Button(L10n.cancel, role: .cancel) { newAreaName = "" }
                Button(L10n.create) {
                    if let area = canonicalArea(newAreaName, in: scope) {
                        setSessionArea(area)
                    }
                    newAreaName = ""
                }
            } message: {
                Text(L10n.taskBoardNewAreaMessage)
            }
        }
    }

    private func header(_ list: MacOSServices.SessionTaskList, areas: [String]) -> some View {
        HStack(spacing: 8) {
            TaskAreaFilterBar(areas: areas, selection: $filter)

            Spacer(minLength: 12)

            // The main session sees every area of its project: it has none to pick.
            if !openPanels.sidebar.isMainSession(list.config) {
                sessionAreaMenu(list, areas: areas)
            }
        }
    }

    @ViewBuilder
    private func sessionAreaMenu(_ list: MacOSServices.SessionTaskList, areas: [String]) -> some View {
        Image(systemName: "tag")
            .font(.system(size: PanelHeaderMetrics.iconSize))
            .foregroundStyle(.secondary)
        Text(L10n.taskBoardSessionArea)
            .font(.system(size: PanelHeaderMetrics.titleSize))
            .foregroundStyle(.secondary)
        Menu {
            TaskAreaMenuItems(
                areas: areas,
                current: list.config.taskArea,
                onSelect: setSessionArea,
                onNew: {
                    newAreaName = ""
                    isNamingArea = true
                }
            )
        } label: {
            Text(list.config.taskArea ?? L10n.taskBoardNoArea)
                .font(.system(size: PanelHeaderMetrics.titleSize, weight: .medium))
        }
        .menuStyle(.borderlessButton)
        .fixedSize()
        .help(L10n.taskBoardSessionAreaHelp)
    }

    private func canonicalArea(_ typed: String, in scope: TaskScope) -> String? {
        services.projectData.canonicalArea(typed, in: scope, sessions: openPanels.sidebar.sessions)
    }

    private func setSessionArea(_ area: String?) {
        openPanels.actions.setTaskArea(area, forSession: sessionId)
    }
}
