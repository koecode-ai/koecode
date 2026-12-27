// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The session's tasks on iPad (its "Tareas" tab) and iPhone (the tasks
// sheet): the project board with the area filter, opened on the session's
// area, as on the Mac. The area is only shown:
// it is chosen on the Mac.

import SwiftUI

struct SessionTaskBoardView: View {
    let sessionId: UUID

    @Environment(AppState.self) private var appState
    @Environment(EngineProjectData.self) private var projectData
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @State private var filter: TaskBoardScope = .all

    var body: some View {
        let session = appState.observedSession(for: sessionId)
        let scope = TaskScope(projectId: session.projectId, sessionId: session.id)
        let sessionArea = session.taskArea
        let areas = projectData.taskAreas(in: scope, sessionAreas: sessionAreas(in: scope))
        VStack(spacing: 0) {
            header(areas: areas, sessionArea: sessionArea)
                .padding(.horizontal, 12)
                .frame(height: PanelHeaderMetrics.height)
                .background(Color(.secondarySystemBackground).opacity(0.8))
            Divider()
            if let engine = projectData.tasks(for: scope) {
                EngineDataStatusBanner(status: engine.status, writeError: engine.lastWriteError)
            }
            TaskBoardView(
                store: projectData.taskStore(for: scope),
                scope: filter,
                areas: areas,
                defaultArea: sessionArea
            )
            .padding(10)
        }
        .onChange(of: sessionArea, initial: true) { _, area in
            filter = area.map { .area($0) } ?? .all
        }
    }

    /// The default areas of the scope's sessions. Reads the memoised session rows and
    /// per-session projections, not `appState.sessions`, so hook events don't redraw the board.
    private func sessionAreas(in scope: TaskScope) -> [String] {
        appState.sessionListRows
            .filter { TaskScope(projectId: $0.projectId, sessionId: $0.id) == scope }
            .compactMap { appState.observedSession(for: $0.id).taskArea }
    }

    private func header(areas: [String], sessionArea: String?) -> some View {
        HStack(spacing: 8) {
            TaskAreaFilterBar(areas: areas, selection: $filter)

            // A phone has no room for it: the filter already opens on it.
            if horizontalSizeClass != .compact {
                Spacer(minLength: 12)
                Image(systemName: "tag")
                    .font(.system(size: PanelHeaderMetrics.iconSize))
                    .foregroundStyle(.secondary)
                Text(L10n.taskBoardSessionArea)
                    .foregroundStyle(.secondary)
                Text(sessionArea ?? L10n.taskBoardNoArea)
                    .fontWeight(.medium)
                    .lineLimit(1)
            }
        }
        .font(.system(size: PanelHeaderMetrics.titleSize))
    }
}
