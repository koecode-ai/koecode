// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

import SwiftUI

/// Native surfaces in the local window, in the order used to restore focus.
/// The host list owns the engine sessions, terminal streams and chat history.
@MainActor
@Observable
final class MacOpenPanels {
    private var resources: [UUID: MacPanelResources] = [:]
    private var order: [UUID] = []
    var mounted: [MacPanelResources] { order.compactMap { resources[$0] } }

    func mount(_ panels: MacPanelResources) {
        if resources.updateValue(panels, forKey: panels.id) == nil {
            order.append(panels.id)
        }
    }

    func unmountAll() {
        order.removeAll()
        resources.removeAll()
    }

    let sidebar = MacSidebarRows()
    let actions: MacSessionActions
    let selection: MacWindowSelection
    let sessionLaunch = MacSessionLaunch()
    @ObservationIgnored private(set) var isShuttingDown = false

    @ObservationIgnored
    weak var actionDispatcher: ActionDispatcher? {
        didSet {
            actions.actionDispatcher = actionDispatcher
            selection.actionDispatcher = actionDispatcher
        }
    }
    @ObservationIgnored
    weak var appState: AppState? {
        didSet {
            actions.appState = appState
            selection.appState = appState
        }
    }

    @ObservationIgnored
    weak var ttsService: SharedTTSService?

    @ObservationIgnored
    var engineHost: EngineSessionHost? {
        didSet {
            guard oldValue !== engineHost else { return }
            if let oldValue {
                oldValue.stop()
                for session in mounted { dropEngineSession(session) }
            }
            configureEngineHost()
        }
    }
    @ObservationIgnored
    var engineGitDiffs: EngineGitDiffRegistry?


    public init() {
        actions = MacSessionActions(sidebar: sidebar)
        selection = MacWindowSelection(sidebar: sidebar)
        selection.onChange = { [weak self] in
            guard let self, !self.isShuttingDown else { return }
            self.saveRunningSessionIds()
        }
        actions.isOpen = { [weak self] id in self?.resources[id] != nil }
        actions.openKoe = { [weak self] activate in
            Task { @MainActor [weak self] in _ = try? await self?.ensureEngineKoe(activate: activate) }
        }
        actions.projectActions.openMain = { [weak self] session, activate in
            guard let self, let created = self.adoptEngineSession(session) else { return nil }
            self.launchEngineSession(created, fromRemote: !activate, startInEngine: false)
            return created
        }
    }

    var activeSession: MacPanelResources? {
        selection.activeSessionId.flatMap { resources[$0] }
    }

    func runningSession(for config: SessionSnapshot) -> MacPanelResources? {
        resources[config.id]
    }

    func runningSession(forAgentId agentSessionId: String) -> MacPanelResources? {
        guard let appState = appState else { return nil }
        for (sessionId, snapshot) in appState.sessions {
            if snapshot.agentSessionId == agentSessionId {
                return resources[sessionId]
            }
        }
        return nil
    }

    func associateAgentSession(_ sessionId: UUID, agentSessionId: String) {
        guard mounted.contains(where: { $0.id == sessionId }) else { return }
        appState?.updateSession(sessionId) { $0.agentSessionId = agentSessionId }
    }

    func openOrchestrator() {
        if let existing = sidebar.orchestratorConfig {
            selectSession(existing)
            return
        }
        Task { @MainActor [weak self] in
            _ = try? await self?.ensureEngineKoe(activate: true)
        }
    }

    func launchSession(_ config: SessionSnapshot, fromRemote: Bool = false) {
        if actions.cutOverGate.deferWhileRunning("launching \(config.name)", { [weak self] in
            self?.launchSession(config, fromRemote: fromRemote)
        }) { return }
        launchEngineSession(config, fromRemote: fromRemote)
    }

    func isStillLaunching(_ session: MacPanelResources) -> Bool {
        appState?.sessions[session.id]?.isClosing != true && resources[session.id] === session
    }

    func closeSession(_ session: MacPanelResources) {
        guard actions.closing.insert(session.id).inserted else { return }
        appState?.updateSession(session.id) { $0.isClosing = true }
        Task { [weak self] in
            guard let self, resources[session.id] === session else { return }
            let closed = await actions.closeInEngine(session.id)
            guard resources[session.id] === session else { return }
            if closed {
                if engineHost?.session(session.id)?.status == .stopped {
                    actions.closing.remove(session.id)
                }
                dropEngineSession(session)
            } else {
                actions.closing.remove(session.id)
                appState?.updateSession(session.id) { $0.isClosing = false }
            }
        }
    }

    /// Keep the user's panels and selection while replacing the process.
    func restartSession(_ session: MacPanelResources) async -> Bool {
        let id = session.id
        guard !actions.closing.contains(id), let list = engineHost?.list,
              !list.terminals.isStarting(id), await actions.closeInEngine(id),
              resources[id] === session, !actions.closing.contains(id),
              let start = list.startForTerminal(id) else { return false }
        let started = await start.value
        return started && engineHost?.list === list
    }

    func finalizeSessionClose(_ session: MacPanelResources) {
        guard resources[session.id] === session else { return }

        actionDispatcher?.processEvent(.sessionClosed(sessionId: session.id))

        resources[session.id] = nil
        order.removeAll { $0 == session.id }
        if !isShuttingDown { saveRunningSessionIds() }

        if selection.activeSessionId == session.id {
            selection.activeSessionId = mounted.first?.id
        }

        appState?.removeSession(session.id)
        syncOpenChats()

        actionDispatcher?.processEvent(.sessionsUpdated)
    }

    func canSelectSession(_ id: UUID, connected: Bool) -> Bool {
        connected || resources[id] != nil
    }

    func selectSession(_ config: SessionSnapshot) {
        if let running = runningSession(for: config) {
            selection.activeSessionId = running.id
            running.agent.scrollToBottom()
            actionDispatcher?.processEvent(.sessionsUpdated)
        } else {
            launchSession(config)
        }

    }

    func saveRunningSessionIds() {
        sessionLaunch.save(open: order, active: selection.activeSessionId, importing: actions.cutOverGate.isRunning)
    }

    func restoreLastSessions(afterCutOver: Bool = false) {
        sessionLaunch.restore(afterCutOver: afterCutOver) { [self] id in
            if mounted.contains(where: { $0.id == id }) { selection.activeSessionId = id }
        }
        restorePendingEngineSessions()
    }

    func closeAllSessions() {
        saveRunningSessionIds()
        isShuttingDown = true

        for session in mounted {
            session.detach()
        }

        engineHost?.stop()
        for session in mounted {
            actionDispatcher?.processEvent(.sessionClosed(sessionId: session.id))
        }
        unmountAll()
        selection.activeSessionId = nil
    }
    // MARK: Following the engine

    func configureEngineHost() {
        actions.engineHost = engineHost
        actions.projectActions.engineHost = engineHost
        actions.projectActions.pendingProjectOrder = nil
        guard let engineHost else {
            refreshEngineSessions()
            return
        }
        engineHost.onFeedReady = { [weak self] in self?.configureFeed($0) }
        if let feed = engineHost.feed { configureFeed(feed) }
        engineHost.onSessionsChanged = { [weak self] in self?.refreshEngineSessions() }
        engineHost.hostProjects.onChange = { [weak self] in self?.refreshEngineProjects() }
        startEngineHostIfNeeded()
        refreshEngineProjects()
        refreshEngineSessions()
    }

    /// Set once both of the engine's first lists are in, after the sessions and projects they
    /// carry were applied, so nothing on screen sees «loaded» with the lists still empty.
    func noteEngineListsLoaded() {
        let loaded = engineHost.map { $0.isLoaded && $0.hostProjects.loaded } ?? true
        if sidebar.engineListsLoaded != loaded { sidebar.engineListsLoaded = loaded }
    }

    /// Asks for the engine, with or without projects (Koe needs it).
    func startEngineHostIfNeeded() {
        guard let engineHost, engineHost.client == nil else { return }
        Task { @MainActor [weak engineHost] in
            do {
                try await engineHost?.start()
            } catch {
                Logger.openPanels.error("The engine for the engine's projects is not available: \(String(describing: error), privacy: .public)")
            }
        }
    }

    /// The Mac's own engine, as `PanelLayoutStore.forgetSessions` knows it: the only one whose
    /// sessions have panels here.
    static let panelLayoutEngine = "local"

    /// Rebuilds the engine's sessions from the mirror: new ones appear, changed ones update,
    /// and those the engine removed close in the app (without an rpc) and disappear.
    func refreshEngineSessions() {
        guard !isShuttingDown else { return }
        defer {
            restorePendingEngineSessions()
            attachEngineSessionsRunningElsewhere()
            syncOpenChats()
            noteEngineListsLoaded()
        }
        let host = engineHost
        let mirrored = host?.sessions ?? [:]
        let changed = sidebar.reconcile(host) { seen in
            for session in mounted where !seen.contains(session.id) {
                guard host?.isLoaded == true
                    || !sidebar.showsEngineSession(projectId: sidebar.sessions.first { $0.id == session.id }?.projectId) else { continue }
                dropEngineSession(session)
            }
        }

        // A session the engine removed, from another device or by an agent, leaves no layout
        // behind. From the mirror's whole list, not `configs`: until the projects load, those
        // leave out every session of a project.
        actions.panelLayouts.forgetSessions(removedBy: Self.panelLayoutEngine,
                                    listing: host?.isLoaded == true ? Set(mirrored.keys.compactMap(EngineID.app)) : nil)

        if changed { actionDispatcher?.processEvent(.sessionsUpdated) }
    }

    func restorePendingEngineSessions() {
        let host = engineHost
        sessionLaunch.apply(ready: host?.isLoaded == true && host?.hasWelcomed == true,
                            status: { host?.session($0)?.status }) { id, activate in
            guard actions.isEngineSession(id), let config = sidebar.sessions.first(where: { $0.id == id }) else { return false }
            if runningSession(for: config) == nil { launchSession(config, fromRemote: !activate) }
            return true
        }
    }

    /// Every session the engine runs is open here, attached and not started, whoever started
    /// it: Koe (`open_session`, `create_session`), a device, or the engine reopening it after
    /// the restore's window. The app's live state of a session (the sidebar's dot, its turn,
    /// its voice) comes from the feed, so one left unattached showed as stopped while it
    /// worked. A session this app is closing waits for the engine's `stopped`.
    func attachEngineSessionsRunningElsewhere() {
        guard let host = engineHost, host.isLoaded, !isShuttingDown else { return }
        actions.closing = actions.closing.filter { id in
            guard let status = host.session(id)?.status else { return false }
            return status != .stopped
        }
        for config in sidebar.sessions {
            guard runningSession(for: config) == nil,
                  !sessionLaunch.pending.contains(config.id),
                  !actions.closing.contains(config.id),
                  let status = host.session(config.id)?.status,
                  status == .running || status == .starting else { continue }
            Logger.openPanels.info("Engine session \(config.name, privacy: .public) runs without being open here: attaching it")
            launchSession(config, fromRemote: true)
        }
    }

    /// A session the engine no longer has: it stops showing, with no rpc of its own.
    func dropEngineSession(_ session: MacPanelResources) {
        session.detach()
        finalizeSessionClose(session)
    }

    // MARK: Koe on the engine

    @discardableResult
    func ensureEngineKoe(activate: Bool = false, atLaunch: Bool = false) async throws -> SessionSnapshot {
        try await sessionLaunch.ensureKoe(connect: { try await engineHost?.start() }, previousDirectory: {
            SessionStore.shared.loadSessions().first { $0.isOrchestrator }?.workingDirectory
        }) { session in
            guard let config = adoptEngineSession(session) else {
                throw EngineRPCError.invalidResult("koe id \(session.id)")
            }
            // The first list and koe.ensure can both precede the engine's reopen.
            // A later upsert attaches Koe, even after the restore window closes.
            if atLaunch && session.status == .stopped { return config }
            if let running = runningSession(for: config) {
                if activate { selection.activeSessionId = running.id }
            } else {
                launchEngineSession(config, fromRemote: !activate,
                                    startInEngine: session.status == .stopped)
            }
            return config
        }
    }

    // MARK: Opening

    /// The user made `sessionId` the session on the Mac's screen (`AppState.openView`): only over
    /// a connection open now.
    func showSession(_ sessionId: UUID) {
        guard let host = engineHost, host.isConnected, let client = host.client else { return }
        appState?.openView(of: sessionId, on: client)
    }

    /// Opens an engine session with the shared feed and its own terminal, no
    /// Claude id allocated here, no hooks; a stopped session is started with `session.start`
    /// (the engine resumes its agent session), a running one is only attached to.
    func launchEngineSession(_ config: SessionSnapshot, fromRemote: Bool, startInEngine: Bool = true) {
        // The mirror can attach a starting session before session.create or project.create
        // returns. A second attachment would replace the visible terminal’s size.
        if let existing = runningSession(for: config) {
            if !fromRemote { selection.activeSessionId = existing.id }
            if startInEngine { startEngineSessionIfStopped(existing) }
            return
        }
        guard !isShuttingDown, let terminals = engineHost?.list?.terminals else {
            Logger.openPanels.error("Engine session \(config.name, privacy: .public) cannot open: no engine connection")
            return
        }
        let terminal = MacTerminal(terminals: terminals, id: config.id, slot: .agent)
        let session = MacPanelResources(info: config, agent: terminal)
        session.gitSource = engineGitDiffs?.dataSource(for: config.id)
        terminal.onExit = { [weak self, weak terminal, id = config.id] in
            guard self?.engineHost?.session(id)?.isRunning == true else { return }
            terminal?.attach()
        }
        terminal.onSubmit = { [weak self, id = config.id] in
            self?.actionDispatcher?.processEvent(.terminalUserInput(sessionId: id))
        }
        mount(session)
        saveRunningSessionIds()

        var snapshot = config
        snapshot.isSessionStarting = !snapshot.needsAgentSignIn
        snapshot.launchedFromRemote = fromRemote
        snapshot.messages = engineHost?.list?.reopenMessages(config.id) ?? []
        appState?.upsertSession(snapshot)
        if !fromRemote || (selection.activeSessionId == nil && engineHost?.session(config.id)?.dormant != true) {
            selection.activeSessionId = session.id
        }

        Task { @MainActor [weak self] in
            guard self?.isStillLaunching(session) == true else { return }
            if startInEngine { self?.startEngineSessionIfStopped(session) }
            terminal.attach()
            await session.checkGitStatus()
        }

        actionDispatcher?.processEvent(.sessionStarting(sessionId: session.id))
        syncOpenChats()
        actionDispatcher?.processEvent(.sessionsUpdated)
    }

    /// Selecting an engine session that is open in the app but stopped in the engine (closed
    /// by another client, or the engine came back without it) starts it again.
    func startEngineSessionIfStopped(_ session: MacPanelResources) {
        guard let row = engineHost?.session(session.id), row.status == .stopped else { return }
        // Opening a blocked chat should show the instructions and wait for an explicit retry.
        if case .waiting(.blocked(.credentials, _)) = SessionSnapshot.engineState(of: row) { return }
        engineHost?.list?.startForTerminal(session.id)
    }

    /// One feed owns the translators for all open windows. Apply turn edges before
    /// reflecting their final state in the window, including answers on another device.
    private func configureFeed(_ feed: HostSessionFeed) {
        feed.appState = appState
        feed.dispatcher = actionDispatcher
        feed.voiceLanguage = { [weak self] in self?.ttsService?.selectedLanguage ?? "en" }
        feed.onState = { [weak self, weak feed] id, row, answered in
            guard let self, let session = self.resources[id] else { return }
            if row.isRunning, row.dormant != true, !session.agent.isRunning,
               self.isStillLaunching(session) { session.agent.attach() }
            feed?.applyOpenSession(row, answeredLocally: answered, to: id, terminalDevice: self.engineHost?.terminalDevice)
        }
        feed.onEvent = { [weak self] event in
            guard case .toolFinished(let tool, true) = event.type,
                  ["Write", "Edit", "Bash"].contains(tool.name),
                  let id = event.sessionId, let session = self?.resources[id],
                  session.isGitRepository else { return }
            session.scheduleGitChangesRefresh()
        }
    }

    func syncOpenChats() {
        engineHost?.list?.followOpenChats(Set(order))
    }

    /// A dictation explicitly addressed to stopped Koe can arrive without a
    /// detail window. Attach it first. The send itself resumes the agent.
    @discardableResult
    func sendLocalPrompt(_ text: String, to id: UUID, isVoice: Bool) -> String? {
        if isVoice, let koe = sidebar.orchestratorConfig, koe.id == id,
           engineHost?.session(id)?.status == .stopped, runningSession(for: koe) == nil,
           !actions.closing.contains(id) {
            launchEngineSession(koe, fromRemote: true, startInEngine: false)
        }
        guard let feed = engineHost?.list?.actionFeed(for: id, prompt: text) else { return nil }
        return feed.sendPrompt(text, to: id, isVoice: isVoice)
    }

    /// A session the engine answered with (`session.create`, `project.create`'s main session),
    /// in the app's list before its `session.upsert` arrives; nil for an id that is not one.
    @discardableResult
    func adoptEngineSession(_ engineSession: KoeWire.Session) -> SessionSnapshot? {
        guard !isShuttingDown, let id = EngineID.app(engineSession.id),
              let mirror = engineHost?.mirror else { return nil }
        mirror.adopt(engineSession)
        return sidebar.sessions.first { $0.id == id } ?? SessionSnapshot(listing: engineSession)
    }

    func refreshEngineProjects() {
        defer { noteEngineListsLoaded() }
        guard let engineHost, sidebar.updateProjects(from: engineHost, order: actions.projectActions.pendingProjectOrder) else { return }
        refreshEngineSessions()
        actionDispatcher?.processEvent(.sessionsUpdated)
    }
}
