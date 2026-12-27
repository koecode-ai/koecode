// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import Foundation
import KoeWire
import os


/// Menu and form actions. The host mirror publishes the result of each command.
@MainActor
@Observable
final class MacSessionActions {
    @ObservationIgnored weak var engineHost: EngineSessionHost?
    @ObservationIgnored weak var appState: AppState?
    @ObservationIgnored weak var actionDispatcher: ActionDispatcher?
    @ObservationIgnored var openKoe: ((Bool) -> Void)?
    @ObservationIgnored var isOpen: ((UUID) -> Bool)?
    @ObservationIgnored var closing = Set<UUID>()
    var actionFailure: SessionActionFailure?
    var cutOverGate: CutOverGate = .shared
    let sidebar: MacSidebarRows
    let projectActions: MacProjectActions
    let panelLayouts = PanelLayoutStore()

    init(sidebar: MacSidebarRows) {
        self.sidebar = sidebar
        projectActions = MacProjectActions(sidebar: sidebar)
        projectActions.report = { [weak self] in self?.actionFailure = $0 }
        projectActions.deleteSession = { [weak self] in self?.deleteEngineSession($0, completion: nil) }
    }

    /// The local engine's name as the window shows it (sanitised, as a remote engine's is),
    /// or «This computer» while the engine has not said it. The one place it comes from: its row in
    /// Settings › Engines, the breadcrumbs and «Back to …», the sidebar and the notifications.
    var localEngineDisplayName: String {
        engineHost?.engineName.name.map { PairedMac.sanitizedName($0) } ?? L10n.enginesThisComputer
    }
    func title(_ id: UUID) -> String {
        sidebar.sessions.first { $0.id == id }?.name ?? appState?.sessions[id]?.name ?? ""
    }

    func isEngineSession(_ id: UUID) -> Bool {
        engineHost?.session(id) != nil
    }

    /// The engine's agents as the forms that start sessions need them (`SessionAgentForm`).
    var sessionAgents: SessionAgents {
        guard let engineHost else { return SessionAgents() }
        return SessionAgents(catalog: engineHost.agentCatalog.list, settings: engineHost.agentSettings.settings,
                             starting: engineHost.startingAgents.list)
    }

    /// The catalogue that names the agents of the Mac's sessions; empty without an engine yet.
    var agentCatalogList: EngineAgentCatalogList {
        engineHost?.agentCatalog.list ?? EngineAgentCatalogList()
    }

    /// «Koe, look after it» or «I'll look after it» on a local session. The fox follows the
    /// engine's `session.patch`; a refusal shows the window's alert with the engine's reason.
    func setKoeFootprint(sessionId: UUID, koe: Bool) {
        guard let engineHost else { return }
        Task { @MainActor [weak self] in
            do {
                try await engineHost.setKoeFootprint(sessionId, koe: koe)
            } catch {
                Logger.engine.error("session.set_koe_footprint failed for \(sessionId): \(String(describing: error), privacy: .public)")
                self?.actionFailure = SessionActionFailure(title: L10n.koeFootprintFailed, error: error)
            }
        }
    }

    /// «Approve the plan and go on» from the chat's plan-mode card: the session leaves plan
    /// mode for its agent's default and goes on. A refusal (the session started working, the
    /// mode is not offered) is said in its chat with the engine's text; the card stays while
    /// the session still offers it.
    func approvePlan(sessionId: UUID) async {
        guard let engineHost, let snapshot = appState?.sessions[sessionId] else { return }
        let agentDefault = PlanApproval.agentDefault(of: snapshot.agent, in: engineHost.agentCatalog.list)
        await engineHost.feed?.approvePlan(sessionId: sessionId, agentDefault: agentDefault)
    }

    /// The catalogue id of an engine session's agent, so «Duplicate session» can keep it: an
    /// `acp` session's `agent`, else its provider's value (the id the native agents have).
    func agentChoiceId(of sessionId: UUID) -> String? {
        guard let session = engineHost?.session(sessionId) else { return nil }
        return session.provider?.catalogId(agent: session.agent) ?? session.agent
    }

    func createSession(config: SessionSnapshot, activate: Bool = true, agent: AgentChoice? = nil, model: String? = nil) {
        if cutOverGate.deferWhileRunning("creating \(config.name)", { [weak self] in
            self?.createSession(config: config, activate: activate, agent: agent, model: model)
        }) { return }
        if config.isOrchestrator {
            openKoe?(activate)
            return
        }
        if sidebar.isEngineProject(config.projectId) {
            Task { @MainActor [weak self] in
                do {
                    try await self?.createEngineSession(config: config, activate: activate, agent: agent, model: model)
                } catch {
                    Logger.openPanels.error("session.create failed for \(config.name, privacy: .public): \(String(describing: error), privacy: .public)")
                    self?.actionFailure = SessionActionFailure(title: L10n.sessionCreateFailedTitle(name: config.name), error: error)
                }
            }
            return
        }
        // The engine keeps sessions per project, and Koe.
        Logger.openPanels.error("Session \(config.name, privacy: .public) has no project: not created")
        actionFailure = SessionActionFailure(title: L10n.sessionCreateFailedTitle(name: config.name),
                                             message: L10n.sessionNoProjectReason)
    }

    /// `session.create` in the project's engine: the app's session takes the engine's id (the
    /// one in `config` is not used) and opens, attached to the agent the engine started.
    @discardableResult
    func createEngineSession(config: SessionSnapshot, activate: Bool = true,
                             agent: AgentChoice? = nil, model: String? = nil) async throws -> SessionSnapshot {
        guard let engineHost, let projectId = config.projectId else {
            throw EngineRPCError.notConnected
        }
        let engineSession = try await engineHost.createSession(
            projectId: projectId, name: config.name, workingDirectory: config.workingDirectory,
            kind: config.type == .shell ? .shell : .agent, agent: agent, model: model)
        guard self.engineHost === engineHost else { throw EngineRPCError.notConnected }
        guard let created = projectActions.openMain?(engineSession, activate) else {
            throw EngineRPCError.invalidResult("session id \(engineSession.id)")
        }
        return created
    }

    /// A close reply confirms the process stopped. The listing can still be
    /// showing the previous process when the reply arrives.
    func closeInEngine(_ id: UUID) async -> Bool {
        let name = title(id)
        do {
            guard let client = engineHost?.client else { throw EngineRPCError.notConnected }
            try await EngineSessionCommands(sessionId: id).close.run(on: client)
            return engineHost?.client === client
        } catch {
            Logger.openPanels.error("session.close failed for \(name, privacy: .public): \(String(describing: error), privacy: .public)")
            actionFailure = SessionActionFailure(title: L10n.sessionCloseFailedTitle(name: name), error: error)
            return false
        }
    }

    /// `session.clear`, never a typed `/clear`: the engine starts a new agent session, whose
    /// id comes in a `session.patch`.
    func clearSession(_ sessionId: UUID) {
        let name = title(sessionId)
        guard isOpen?(sessionId) == true,
              let client = engineHost?.client else {
            Logger.openPanels.error("Engine session \(sessionId) is not open: nothing to clear")
            return
        }
        Task { @MainActor [weak self] in
            do {
                try await EngineSessionCommands(sessionId: sessionId).clear.run(on: client)
            } catch {
                Logger.openPanels.error("session.clear failed for \(name, privacy: .public): \(String(describing: error), privacy: .public)")
                self?.actionFailure = SessionActionFailure(title: L10n.sessionClearFailedTitle(name: name), error: error)
            }
        }
    }

    /// `session.delete`: the engine removes the session and its data; the app deletes
    /// nothing of its own (no store entry, transcript or folder) and only stops showing it.
    func deleteEngineSession(_ config: SessionSnapshot, completion: (() -> Void)?) {
        guard let engineHost else {
            Logger.openPanels.error("Engine session \(config.name, privacy: .public) cannot be deleted: no engine")
            actionFailure = SessionActionFailure(title: L10n.sessionDeleteFailedTitle(name: config.name),
                                                 message: L10n.engineNotConnectedReason)
            completion?()
            return
        }
        Task { @MainActor [weak self] in
            do {
                try await engineHost.deleteSession(config.id)
                guard let self else { return }
                guard self.engineHost === engineHost else { return }
                engineHost.mirror?.forget(config.id)
            } catch {
                Logger.openPanels.error("session.delete failed for \(config.name, privacy: .public): \(String(describing: error), privacy: .public)")
                self?.actionFailure = SessionActionFailure(title: L10n.sessionDeleteFailedTitle(name: config.name), error: error)
            }
            completion?()
        }
    }

    func deleteSession(_ config: SessionSnapshot, completion: (() -> Void)? = nil) {
        guard !sidebar.isMainSession(config) else {
            Logger.openPanels.error("Refused to delete \(config.name, privacy: .public): it is a project's main session")
            return
        }
        panelLayouts.remove(config.id)
        deleteEngineSession(config, completion: completion)
    }

    func renameSession(_ config: SessionSnapshot, newName: String) {
        if let project = sidebar.project(mainOf: config) {
            projectActions.renameProject(project, newName: newName)
            return
        }
        guard let engineHost else { return }
        Task {
            do {
                let client = try await engineHost.start()
                try await EngineSessionCommands(sessionId: config.id).rename(newName).run(on: client)
            } catch {
                actionFailure = SessionActionFailure(title: L10n.renameSession, error: error)
            }
        }
    }

    /// «Mover a proyecto»: the session to another project, or to none (`session.move`).
    func moveSession(_ sessionId: UUID, toProject projectId: UUID?) {
        guard let engineHost else { return }
        Task {
            do {
                try await engineHost.moveSession(sessionId, toProject: projectId)
            } catch {
                actionFailure = SessionActionFailure(title: L10n.moveToProject, error: error)
            }
        }
    }

    /// Default task area of a session (nil or blank clears it).
    func setTaskArea(_ area: String?, forSession sessionId: UUID) {
        setTaskAreas([sessionId: area])
    }

    func setTaskAreas(_ areas: [UUID: String?]) {
        var changed = false
        for (sessionId, area) in areas {
            // The main session sees every area of its project.
            guard var config = sidebar.sessions.first(where: { $0.id == sessionId }),
                  !sidebar.isMainSession(config) else { continue }
            let normalized = TaskItem.normalizedArea(area)
            guard config.taskArea != normalized else { continue }
            config.taskArea = normalized
            guard isEngineSession(sessionId), let engineIndex = sidebar.sessions.firstIndex(where: { $0.id == sessionId }) else { continue }
            sidebar.sessions[engineIndex] = config
            changed = true
        }
        guard changed else { return }
        actionDispatcher?.processEvent(.sessionsUpdated)
    }

}
