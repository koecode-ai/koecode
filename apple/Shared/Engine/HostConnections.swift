// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Observation

/// The engines the iPhone or the iPad works with, all at once: one `HostConnection` per paired
/// engine, each with its own registries, merging its sessions and projects into the one
/// `AppState` next to the others'. A session is known by (engine, session) through
/// `AppState.sessionEngines`, and losing an engine touches only its sessions.
///
/// One of them is the focused engine: the one whose session the user has open (or the one
/// chosen in Settings). The views that still act through a single connection, and the voice
/// path, use it; opening a session of another engine moves the focus there.
@MainActor @Observable
final class HostConnections {
    /// Every engine's connection, by engine (paired Mac) id.
    private(set) var connections: [UUID: HostConnection] = [:]
    /// The focused engine; nil before the first one and after the last one goes.
    private(set) var focusedId: UUID?

    /// Times a session was opened on this device, by whatever path: a tap, a new session or
    /// project, a notification, an agent's `app.select_session`. Also the one already on screen,
    /// which changes no active session.
    private(set) var sessionsOpened = 0

    /// The focused engine's connection.
    var connection: HostConnection? { focusedId.flatMap { connections[$0] } }

    /// At least one engine is connected: the device shows the list rather than the
    /// full-screen disconnected view.
    var isAnyConnected: Bool { connections.values.contains { $0.isConnected } }

    @ObservationIgnored private let appState: AppState
    /// Whether the focused engine writes what `AppState` holds once for the whole device (Koe's
    /// pause, the knowledge base and autonomy log flags). On the Mac
    /// that state is the local engine's, which is not one of these connections: no remote
    /// engine ever writes it.
    @ObservationIgnored let focusWritesDeviceState: Bool
    /// Every session of every engine here takes an alias (`HostConnection.aliasesEverySession`):
    /// on the Mac the plain ids are the local engine's.
    @ObservationIgnored let aliasesEverySession: Bool
    /// Wires each new connection before it connects (its own callbacks).
    @ObservationIgnored var prepare: ((HostConnection) -> Void)?
    /// Wires the newly focused connection (the dispatcher's actions without a session).
    @ObservationIgnored var onFocus: ((HostConnection) -> Void)?
    /// A session of this engine was opened: the app follows it (the registry's active engine).
    @ObservationIgnored var onEngineChosen: ((UUID) -> Void)?
    /// Deletes what a forgotten engine's web previews kept on this device (its
    /// `WebPreviewDataStore`); the tests record it instead.
    @ObservationIgnored var removeWebsiteData: (UUID) -> Void = { engineId in
        Task { await WebPreviewDataStore.remove(engine: engineId) }
    }

    /// iOS keeps the defaults. The Mac, whose local engine is not one of these connections,
    /// passes `focusWritesDeviceState: false` and `aliasesEverySession: true`.
    init(appState: AppState, focusWritesDeviceState: Bool = true, aliasesEverySession: Bool = false) {
        self.appState = appState
        self.focusWritesDeviceState = focusWritesDeviceState
        self.aliasesEverySession = aliasesEverySession
    }

    /// The user made `sessionId` the session on the iPhone's or iPad's screen: its engine hears it
    /// (`session.open_view`).
    func showSession(_ sessionId: UUID) {
        connection(forSession: sessionId)?.showSession(sessionId)
    }

    /// The connection of the engine a session belongs to.
    func connection(forSession sessionId: UUID) -> HostConnection? {
        appState.sessionEngines[sessionId].flatMap { connections[$0] }
    }

    /// The sessions of the list on screen, for the last message of each row (empty: the list
    /// left the screen): each engine watches its own (`HostSessionFeed.list`); a session no
    /// engine claims goes with the focused one.
    func list(sessions sessionIds: Set<UUID>) {
        for (engineId, connection) in connections {
            let own = sessionIds.filter { id in
                appState.sessionEngines[id].map { $0 == engineId } ?? (engineId == focusedId)
            }
            connection.sessionFeed.list(own)
        }
    }

    /// Whether the engine of this session is connected; a session no engine claims follows
    /// the focused one.
    func isConnected(session sessionId: UUID) -> Bool {
        (connection(forSession: sessionId) ?? connection)?.isConnected ?? false
    }

    /// The connection of the engine a project belongs to.
    func connection(forProject projectId: UUID) -> HostConnection? {
        appState.projectEngines[projectId].flatMap { connections[$0] }
    }

    /// An open escalation of the engine `engineID` (its `engine_id`), as that engine's connection
    /// has it, focused or not; nil while the engine is not connected or the item has not arrived.
    func decision(_ id: UUID, engineID: String) -> UserDecision? {
        connections.values.first { $0.isConnected && $0.info?.engineID == engineID }?.decision(id)
    }

    /// Whether the device works with more than one engine: «New session» then asks which one.
    var hasSeveralEngines: Bool { connections.count > 1 }

    /// The engines the lists have something of: the connected ones, and those whose sessions
    /// or projects are still listed (an engine gone offline keeps its rows, disabled). An
    /// engine that never connected has nothing to tell apart.
    var listedEngineIds: Set<UUID> {
        var ids = Set(connections.filter { $0.value.isConnected }.keys)
        ids.formUnion(appState.sessionEngines.values)
        ids.formUnion(appState.projectEngines.values)
        return ids.intersection(connections.keys)
    }

    /// Whether the lists hold more than one engine's things: only then do they name each row's
    /// engine and show the engines above them.
    var listsSeveralEngines: Bool { listedEngineIds.count > 1 }

    /// What each engine has said about its lists. No engine yet counts as one on its way, as
    /// it was before the connections opened.
    var listsStates: [NoSessionPlaceholder.EngineLists] {
        connections.isEmpty ? [.waiting] : connections.values.map(\.listsState)
    }

    /// The engine whose state the screen with no session shows when none can be reached.
    var unreachableConnection: HostConnection? {
        connections.sorted { $0.key.uuidString < $1.key.uuidString }
            .first { $0.value.listsState == .unreachable }?.value
    }

    /// The focus moves to the engine of the project the user opened (its page, processes,
    /// context and plans act through the focused connection), as opening a session does.
    func focus(projectOf projectId: UUID) {
        guard let id = appState.projectEngines[projectId], id != focusedId, connections[id] != nil else { return }
        focus(id)
        onEngineChosen?(id)
    }

    // A Pro change replaces the connection but does not authorize another attempt.
    @ObservationIgnored private var hiddenPairings: [UUID: (trust: EngineServerTrust, refusal: EngineConnectionState?, presentation: EnginePresentation)] = [:]

    func visibilityChanges(in registry: MacRegistry, first: UUID? = nil) -> (close: [UUID], open: [UUID]) {
        let changes = ProEngines.connectionChanges(connected: Set(connections.keys),
                                                   visible: registry.visibleMacs.map(\.id), first: first)
        let paired = Set(registry.macs.map(\.id))
        hiddenPairings = hiddenPairings.filter { paired.contains($0.key) }
        for id in changes.close where paired.contains(id) {
            guard let leaving = connections[id] else { continue }
            var previous = leaving.presentation
            previous.receive(.disconnected)
            if previous.status == .connected { previous.receive(.connecting) }
            hiddenPairings[id] = (leaving.configuration.trust,
                                  leaving.state.waitsForTheUser ? leaving.state : nil, previous)
        }
        return changes
    }

    /// A connection for an engine, next to the others: a new one, or one that replaces the
    /// engine's previous connection (a new certificate or hosts) with nothing of it left. The
    /// first engine becomes the focused one.
    @discardableResult
    func open(_ engineId: UUID, configuration: HostConnection.Configuration, connect: Bool = true,
              request: EngineConnectionTrace.Request = .lifecycle) -> HostConnection {
        if let previous = connections.removeValue(forKey: engineId) {
            previous.detach()
            appState.removeEngine(engineId)
            Task { await previous.stop() }
        }
        let hidden = hiddenPairings.removeValue(forKey: engineId)
        let next = HostConnection(configuration: configuration, appState: appState,
                                  refusal: hidden?.trust == configuration.trust ? hidden?.refusal : nil)
        if let hidden, hidden.trust == configuration.trust { next.restorePresentation(hidden.presentation) }
        next.engineId = engineId
        next.writesDeviceState = false
        next.aliasesEverySession = aliasesEverySession
        next.connectionForSession = { [weak self] in self?.connection(forSession: $0) }
        next.onSessionOpened = { [weak self] opened in
            guard let self, let id = opened.engineId, self.connections[id] === opened else { return }
            if self.focusedId != id { self.focus(id) }
            self.onEngineChosen?(id)
            self.sessionsOpened += 1
        }
        prepare?(next)
        connections[engineId] = next
        if focusedId == nil || focusedId == engineId { focus(engineId) }
        if connect { next.connectIfNeeded(request: request) }
        return next
    }

    /// Works with this engine from now on, without closing the others.
    func focus(_ engineId: UUID) {
        guard let next = connections[engineId] else { return }
        for (id, connection) in connections where id != engineId { connection.writesDeviceState = false }
        focusedId = engineId
        next.writesDeviceState = focusWritesDeviceState
        onFocus?(next)
    }

    /// Lets go of one engine without telling it: its connection stops and its sessions leave;
    /// the focus moves to another engine, if there is one.
    func close(_ engineId: UUID) async {
        await remove(engineId)?.stop()
    }

    /// Remove synchronously so a queued close cannot target a newly visible connection.
    func remove(_ engineId: UUID) -> HostConnection? {
        guard let leaving = connections.removeValue(forKey: engineId) else { return nil }
        leaving.detach()
        appState.removeEngine(engineId)
        refocus(after: engineId)
        return leaving
    }

    /// Forgets an engine: `device.unpair` while connected, then its connection stops for good
    /// and its sessions leave.
    func forget(_ engineId: UUID) async {
        guard let leaving = connections[engineId] else { return }
        await leaving.unpair()
        guard connections[engineId] === leaving else { return }
        connections[engineId] = nil
        appState.removeEngine(engineId)
        removeWebsiteData(engineId)
        refocus(after: engineId)
        if connections.isEmpty { appState.isLoadingSessions = false }
    }

    private func refocus(after engineId: UUID) {
        guard focusedId == engineId else { return }
        focusedId = nil
        let next = connections.first { $0.value.isConnected }?.key ?? connections.keys.first
        if let next { focus(next) }
    }

    // MARK: One engine at a time

    /// Works with one engine only: the others close and `AppState` is emptied (the tests'
    /// path, and a device with a single engine).
    @discardableResult
    func switchTo(_ configuration: HostConnection.Configuration, engineId: UUID = UUID(),
                  connect: Bool = true) -> HostConnection {
        let previous = Array(connections.values)
        connections = [:]
        focusedId = nil
        previous.forEach { $0.detach() }
        appState.resetForMacSwitch()
        let next = open(engineId, configuration: configuration, connect: connect)
        for leaving in previous { Task { await leaving.stop() } }
        return next
    }

    /// Forgets the focused engine; its connection stays here, closed, until the next
    /// `switchTo` or `drop` when it was the only one, so the views always have one.
    func forget() async {
        guard let id = focusedId, let leaving = connections[id] else { return }
        await leaving.unpair()
        guard connections[id] === leaving else { return }
        appState.removeEngine(id)
        removeWebsiteData(id)
        if connections.count == 1 {
            appState.resetForMacSwitch()
            appState.isLoadingSessions = false
        } else {
            connections[id] = nil
            refocus(after: id)
        }
    }

    /// Lets go of every engine without telling them.
    func drop() async {
        let leaving = Array(connections.values)
        connections = [:]
        focusedId = nil
        appState.resetForMacSwitch()
        appState.isLoadingSessions = false
        for connection in leaving { await connection.stop() }
    }
}
