// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// How a session resolves the project task list it shows: its
// project's, the engine's `EngineTaskSource` (the app holds no copy).

import Foundation

extension TaskScope {
    init(_ config: SessionSnapshot) {
        self.init(projectId: config.projectId, sessionId: config.id)
    }
}

extension EngineProjectData {
    /// The spelling `area` already has in the scope (on a task or as a session's default),
    /// so "Web" and "web" stay one area.
    func canonicalArea(_ area: String?, in scope: TaskScope, sessions: [SessionSnapshot]) -> String? {
        guard let area = TaskItem.normalizedArea(area) else { return nil }
        return taskAreas(in: scope, sessions: sessions).first { TaskItem.sameArea($0, area) } ?? area
    }

    func taskAreas(in scope: TaskScope, sessions: [SessionSnapshot]) -> [String] {
        taskAreas(in: scope, sessionAreas: sessions.filter { TaskScope($0) == scope }.compactMap(\.taskArea))
    }
}

extension MacOSServices {

    /// The list a session works on: its project's, seen through its default area.
    struct SessionTaskList {
        let store: TaskStore
        let filter: TaskAreaFilter
        let config: SessionSnapshot
    }

    /// Reads the saved config, not the running session's copy, which does not
    /// follow a new default area. A session without a project (Koe) has none.
    func taskList(forSession sessionId: UUID) -> SessionTaskList? {
        guard let config = openPanels.sidebar.sessions.first(where: { $0.id == sessionId }),
              let store = projectData.tasks(for: TaskScope(config))?.store else { return nil }
        return SessionTaskList(
            store: store,
            filter: TaskAreaFilter(area: config.taskArea),
            config: config
        )
    }
}
