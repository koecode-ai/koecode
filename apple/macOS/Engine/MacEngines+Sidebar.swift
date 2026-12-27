// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the Mac's sidebar does with a remote engine's rows: open a session, its menu's actions and the order, each sent
// to that engine's connection and only while it is connected. The local engine's rows keep
// going through `MacOpenPanels`.

import Foundation
import KoeWire
import OSLog
import SwiftUI

extension MacEngines {
    /// The connection of a remote session's engine while it is connected; nil for a local
    /// session or an offline or forgotten engine, which act on nothing.
    func connectedRoute(ofSession sessionId: UUID) -> HostConnection? {
        guard case .remote(let connection) = route(ofSession: sessionId), connection.isConnected else { return nil }
        return connection
    }

    /// Shows a remote session in the window. The user's own pick: a remote engine never moves
    /// the window's selection by itself.
    func openSession(_ sessionId: UUID, engine engineKey: UUID) {
        guard let connection = connections.connections[engineKey],
              connection.isConnected || (appState.sessionEngines[sessionId] == engineKey
                  && appState.sessions[sessionId] != nil) else { return }
        shownRemoteSession = RemoteSelection(engine: engineKey, session: sessionId)
        connection.selectSession(sessionId)
    }

    func startSession(_ sessionId: UUID) {
        connectedRoute(ofSession: sessionId)?.startSession(sessionId)
    }

    /// Closes a remote session. When it was the one on screen, the window moves to another
    /// running session of the same engine and project, or to none: the connection's own pick
    /// looks through every session in `AppState`, the local engine's and the other engines'
    /// too, and would leave the next dictation going to a session that is not on screen.
    func closeSession(_ sessionId: UUID) {
        guard let connection = connectedRoute(ofSession: sessionId) else { return }
        let engineKey = engine(ofSession: sessionId)
        let wasActive = appState.activeSessionId == sessionId
        let sibling = wasActive
            ? remoteTitle(of: RemoteSelection(engine: engineKey, session: sessionId))?.siblings.first?.id
            : nil
        connection.closeSession(sessionId)
        guard wasActive else { return }
        if let sibling {
            openSession(sibling, engine: engineKey)
        } else {
            appState.activeSessionId = nil
            shownRemoteSession = nil
        }
    }

    func clearSession(_ sessionId: UUID) {
        connectedRoute(ofSession: sessionId)?.clearSession(sessionId)
    }

    /// The Web tab's close button of a remote session: the page goes here, and the session's
    /// `web_view` on its engine, so its other devices close it too (`closeWebView`).
    func closeWebPage(_ sessionId: UUID) {
        webPages.close(sessionId)
        connectedRoute(ofSession: sessionId)?.closeWebView(sessionId: sessionId)
    }

    /// A link the user clicked in a remote session's terminal or tabs: a page of its engine's
    /// computer in the session's Web tab, any other in the system browser (`MacRemoteLink`).
    func openRemoteLink(_ link: MacRemoteLink, selection: RemoteSelection) {
        guard let sinks = remoteDeviceSinks[selection.engine] else {
            // No connection made yet: only a page that is not the engine's can open.
            if case .browser(let url) = link { deviceEffects.openURL(url) }
            return
        }
        Task { await sinks.openLink(link, sessionId: selection.session) }
    }

    func deleteSession(_ sessionId: UUID) {
        guard let connection = connectedRoute(ofSession: sessionId) else { return }
        if appState.activeSessionId == sessionId { appState.activeSessionId = nil }
        connection.deleteSession(sessionId)
    }

    func renameSession(_ sessionId: UUID, mainOf projectId: UUID?, to name: String) async throws {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty, let connection = connectedRoute(ofSession: sessionId) else { return }
        if let projectId {
            try await connection.hostProjects.update(projectId, name: name)
        } else {
            try await connection.renameSession(sessionId, to: name)
        }
    }

    /// Drag and drop of a remote engine's projects, within its group: the whole order goes to
    /// that engine (`project.reorder`), whose upserts redraw the group.
    func moveProjects(of engineKey: UUID, ids: [UUID], from source: IndexSet, to destination: Int) {
        guard let connection = connections.connections[engineKey], connection.isConnected else { return }
        var ordered = ids
        ordered.move(fromOffsets: source, toOffset: destination)
        guard ordered != ids else { return }
        Task {
            do {
                try await connection.hostProjects.reorder(ordered)
            } catch {
                Logger.engine.error("Remote project.reorder failed: \(String(describing: error), privacy: .public)")
            }
        }
    }

    /// Drag and drop of a remote project's sessions, within it. KoeWire keeps no order of sessions,
    /// so it lasts this run on this Mac, as the local sessions' order does.
    func moveSessions(of engineKey: UUID, ids: [UUID], from source: IndexSet, to destination: Int) {
        guard state(of: engineKey).isConnected else { return }
        var ordered = ids
        ordered.move(fromOffsets: source, toOffset: destination)
        for (offset, id) in ordered.enumerated() { sessionOrder[id] = offset }
    }

    /// A disconnect leaves the active session intact. Never reselect it over a later choice.
    func dropStaleSelection(in groups: MacSidebarGroups) {
        guard let shown = shownRemoteSession else { return }
        if groups.isStale(shown) || appState.activeSessionId != shown.session {
            shownRemoteSession = nil
            if appState.activeSessionId == shown.session { appState.activeSessionId = nil }
        }
    }

    var displayedRemoteSession: RemoteSelection? {
        guard let shown = shownRemoteSession, entry(shown.engine) != nil,
              appState.activeSessionId == shown.session,
              appState.sessionEngines[shown.session] == shown.engine else { return nil }
        return shown
    }

    /// The session the window draws, the local engine's or another's: the base of its navigation.
    var shownSessionId: UUID? { displayedRemoteSession?.session ?? appState.activeSessionId }

    /// The name of the remote session the window shows, as its title has it, also while its engine
    /// is offline; nil for any other session.
    func remoteSessionName(of sessionId: UUID) -> String? {
        guard let shown = displayedRemoteSession, shown.session == sessionId else { return nil }
        return remoteTitle(of: shown)?.current.name
    }

    /// The project of a remote session, as its engine has it: what its project tabs and bar show.
    func remoteProject(of shown: RemoteSelection) -> ProjectSummary? {
        guard let mac = entry(shown.engine),
              let projectId = appState.sessions[shown.session]?.projectId
                ?? sidebarSource(mac).sessions.first(where: { $0.id == shown.session })?.projectId
        else { return nil }
        return sidebarSource(mac).projects.first { $0.id == projectId }
    }

    /// Whether a remote session's agent runs, as its engine says.
    func isRunning(_ shown: RemoteSelection) -> Bool {
        guard let connection = connection(for: shown.engine),
              let wire = EngineSessionAliases.shared.wire(of: shown.session) else { return false }
        return connection.sessionMirror.sessions[wire]?.isRunning == true
    }

    /// A remote session's name as its engine last said it, also while that engine is offline.
    func sessionName(of shown: RemoteSelection) -> String? {
        remoteTitle(of: shown)?.current.name
    }

    /// The window's title for a remote session: «Project › Session» as its engine has them,
    /// and, for its menu, the other running sessions of the same project in the same engine.
    func remoteTitle(of shown: RemoteSelection) -> MacRemoteTitle? {
        guard let group = remoteSidebarGroups().group(shown.engine), !group.isLocal else { return nil }
        return MacRemoteTitle(group: group, session: shown.session)
    }
}

/// A remote session's title and what its two parts act on, from its engine's group.
struct MacRemoteTitle: Equatable {
    let current: SessionTitleData
    /// Its project on its engine, where the project's part makes a new session; nil outside any.
    let project: EngineProjectRef?
    /// The other running sessions at its level, where the window goes when it closes.
    let siblings: [SessionTitleData]
    /// What its row's menu takes: the session, the project it is the main session of, whether
    /// it runs and whether its engine is online.
    let config: SessionSnapshot
    let mainOf: UUID?
    let isRunning: Bool
    let isEnabled: Bool

    init?(group: MacSidebarGroups.Group, session sessionId: UUID) {
        let sessions = group.orderedSessions
        guard let session = sessions.first(where: { $0.id == sessionId }) else { return nil }
        let project = session.projectId.flatMap { id in group.projects.first { $0.id == id } }
        func data(_ session: SessionSnapshot) -> SessionTitleData {
            SessionTitleData(id: session.id,
                             name: session.isOrchestrator ? L10n.orchestratorSessionName : session.name,
                             projectId: project?.id, projectName: project?.name,
                             projectIconName: project?.projectIcon.rawValue,
                             projectColorHex: project?.projectColor.hexValue,
                             projectCustomIconData: project?.customIconData,
                             isKoe: session.isOrchestrator,
                             hasKoeFootprint: session.hasKoeFootprint)
        }
        current = data(session)
        config = session
        mainOf = group.projects.first { $0.mainSessionId == sessionId }?.id
        isRunning = group.index.isRunning(sessionId)
        isEnabled = group.isEnabled
        self.project = project.map { EngineProjectRef(engine: group.id, project: $0.id) }
        // An offline engine's sessions are not opened, so none is gone to.
        siblings = group.isEnabled ? sessions.filter {
            $0.id != sessionId && $0.projectId == session.projectId && group.index.isRunning($0.id)
        }.map(data) : []
    }
}

/// The remote session the window shows, with its engine: after a forget its alias no longer
/// tells which engine it was.
struct RemoteSelection: Equatable {
    let engine: UUID
    let session: UUID
}

extension MacSidebarGroups.Group {
    /// The group's sessions in ⌃Tab's order: its Koe, then as the sidebar lists them, each
    /// project's main session and the others, then those without a project.
    var orderedSessions: [SessionSnapshot] {
        (koe.map { [$0] } ?? []) + index.orderedSessions(in: projects)
    }
}

extension SidebarIndex where Session == SessionSnapshot {
    func orderedSessions(in projects: [ProjectSummary]) -> [SessionSnapshot] {
        var sessions: [SessionSnapshot] = []
        for project in projects {
            let aggregate = self.aggregate(for: project.id)
            if let main = aggregate.main { sessions.append(main) }
            sessions += aggregate.others
        }
        return sessions + orphans
    }

    /// Keep local Koe and any attached session still missing from the list in their slots.
    func localCycleOrder(_ attached: [UUID], in projects: [ProjectSummary]) -> [UUID] {
        let running = attached.filter(isRunning)
        let ids = Set(running)
        let listed = orderedSessions(in: projects).map(\.id).filter(ids.contains)
        let visible = Set(listed)
        var next = listed.makeIterator()
        return running.map { visible.contains($0) ? (next.next() ?? $0) : $0 }
    }
}

extension MacSidebarGroups {
    /// A shown remote session the window must let go: its engine has no group (forgotten), or
    /// it is connected and no longer has the session (deleted there).
    func isStale(_ shown: RemoteSelection) -> Bool {
        guard let group = group(shown.engine), !group.isLocal else { return true }
        return group.isEnabled && !group.sessionIds.contains(shown.session)
    }

    /// The sessions ⌃Tab goes through: the local engine's running ones in their order, then each
    /// connected remote engine's, in the sidebar's order. An offline engine's are skipped.
    func cycleOrder(localRunning: [UUID]) -> [UUID] {
        localRunning + groups.filter { !$0.isLocal && $0.isEnabled }.flatMap { group in
            group.orderedSessions.map(\.id).filter { group.index.isRunning($0) }
        }
    }

    /// The next of `order` after `current`, round, or nil with nothing else to go to.
    static func adjacent(in order: [UUID], from current: UUID?, forward: Bool) -> UUID? {
        guard order.count > 1 || (order.count == 1 && order.first != current) else { return nil }
        guard let current, let index = order.firstIndex(of: current) else {
            return forward ? order.first : order.last
        }
        let next = forward ? (index + 1) % order.count : (index - 1 + order.count) % order.count
        return order[next]
    }
}
