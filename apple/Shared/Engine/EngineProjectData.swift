// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os
import SwiftUI

/// The engine sources of each project's data, the same on the Mac and the iPhone:
/// its tasks, knowledge, plans, processes and MCP configuration are
/// read and written in the engine. One source per project and kind, made on first use, dropped
/// when the project is deleted and all of them when the app leaves the host (`reset`).
@MainActor @Observable
final class EngineProjectData {
    @ObservationIgnored private let engine: EngineClientProvider
    /// False while the host is known to be disconnected: the iPhone's panels then act on
    /// nothing. Always true on the Mac, whose engine is local.
    @ObservationIgnored var isConnected: () -> Bool = { true }
    /// The iPhone words its knowledge errors as its other remote tabs do (`EngineCalling`).
    @ObservationIgnored private let remote: Bool

    @ObservationIgnored private var taskSources: [UUID: EngineTaskSource] = [:]
    @ObservationIgnored private var knowledgeSources: [KnowledgeScope: EngineKnowledgeSource] = [:]
    @ObservationIgnored private var processSources: [UUID: EngineProcessSource] = [:]
    @ObservationIgnored private var planSources: [UUID: EnginePlanSource] = [:]
    @ObservationIgnored private var mcpConfigSources: [UUID: EngineMCPConfigSource] = [:]
    @ObservationIgnored private var userMCPSource: EngineUserMCPServers?
    @ObservationIgnored private var powerSource: EnginePowerSource?
    /// A session scope has no list on the engine: its board is this empty one.
    @ObservationIgnored private lazy var noTasks: TaskStore = {
        let store = TaskStore(actionHandler: { _ in })
        store.applyRemoteSnapshot([])
        return store
    }()
    /// The iPad's Plan tabs on screen, per project (`holdPlans`).
    @ObservationIgnored private var planHolds: [UUID: Int] = [:]

    /// The plan each project's Plan tab shows.
    let planSelection = PlanSelection()

    /// The processes of a project changed (a definition or a state).
    @ObservationIgnored var onProcessesChanged: ((UUID) -> Void)?
    /// The plans of a project changed: the status bar's plan chips are due.
    @ObservationIgnored var onPlansChanged: ((UUID) -> Void)?
    /// The agents of this engine, for the names of those that did a plan's steps.
    @ObservationIgnored var agents: () -> EngineAgentCatalogList = { EngineAgentCatalogList() }

    /// How long the iPad keeps following a project's plans after its Plan tab goes: switching
    /// tabs and back is common, and each new source loads the plans again (megabytes for a
    /// project with long plans).
    static let planReleaseGrace: Duration = .seconds(60)

    init(remote: Bool = false, engine: @escaping EngineClientProvider) {
        self.remote = remote
        self.engine = engine
    }

    /// The project is being deleted: its sources stop. Its data is the engine's to delete.
    func projectDeleted(_ projectId: UUID) {
        taskSources.removeValue(forKey: projectId)?.stop()
        knowledgeSources.removeValue(forKey: .project(projectId))?.stop()
        processSources.removeValue(forKey: projectId)?.stop()
        planSources.removeValue(forKey: projectId)?.stop()
        planHolds.removeValue(forKey: projectId)
        mcpConfigSources.removeValue(forKey: projectId)
    }

    /// Everything belonged to the host being left.
    func reset() {
        for source in taskSources.values { source.stop() }
        for source in knowledgeSources.values { source.stop() }
        for source in processSources.values { source.stop() }
        for source in planSources.values { source.stop() }
        taskSources.removeAll()
        knowledgeSources.removeAll()
        processSources.removeAll()
        planSources.removeAll()
        planHolds.removeAll()
        mcpConfigSources.removeAll()
        userMCPSource = nil
        powerSource?.stop()
        powerSource = nil
        planSelection.reset()
    }

    // MARK: Tasks

    func tasks(for projectId: UUID) -> EngineTaskSource {
        if let source = taskSources[projectId] { return source }
        let source = EngineTaskSource(projectId: projectId, engine: engine)
        taskSources[projectId] = source
        return source
    }

    /// The engine's list of a scope. The engine keeps tasks per project only, so a session
    /// without one (Koe) has none.
    func tasks(for scope: TaskScope) -> EngineTaskSource? {
        guard case .project(let projectId) = scope else { return nil }
        return tasks(for: projectId)
    }

    /// The board of a scope, empty for one without a list.
    func taskStore(for scope: TaskScope) -> TaskStore {
        tasks(for: scope)?.store ?? noTasks
    }

    /// Every area of a scope's tasks and sessions (their default areas), one spelling each,
    /// sorted for menus and filter chips. Derived, not stored: an area exists while a task or
    /// a session uses it.
    func taskAreas(in scope: TaskScope, sessionAreas: [String]) -> [String] {
        var unique: [String] = []
        for area in taskStore(for: scope).taskAreas + sessionAreas
        where !unique.contains(where: { TaskItem.sameArea($0, area) }) {
            unique.append(area)
        }
        return unique.sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
    }

    // MARK: Knowledge

    /// The engine's knowledge base of a scope: a project's or the global one.
    func knowledge(for scope: KnowledgeScope) -> EngineKnowledgeSource {
        if let source = knowledgeSources[scope] { return source }
        var hostIsConnected: (@MainActor () -> Bool)?
        if remote { hostIsConnected = { [weak self] in self?.isConnected() ?? false } }
        let source = EngineKnowledgeSource(scope: scope, engine: engine, hostIsConnected: hostIsConnected)
        knowledgeSources[scope] = source
        return source
    }

    func knowledge(for projectId: UUID) -> EngineKnowledgeSource {
        knowledge(for: .project(projectId))
    }

    // MARK: Processes

    func processes(for projectId: UUID) -> EngineProcessSource {
        if let source = processSources[projectId] { return source }
        let source = EngineProcessSource(projectId: projectId, engine: engine)
        source.onChange = { [weak self] in self?.onProcessesChanged?(projectId) }
        processSources[projectId] = source
        return source
    }

    /// The source of a project's processes, while followed.
    func followedProcesses(of projectId: UUID) -> EngineProcessSource? {
        processSources[projectId]
    }

    /// The iPhone follows the processes of every project of its host while the engine serves
    /// them: the sources of the others stop.
    func followProcesses(of projectIds: Set<UUID>) {
        for (id, source) in processSources where !projectIds.contains(id) {
            source.stop()
            processSources.removeValue(forKey: id)
        }
        for id in projectIds { _ = processes(for: id) }
    }

    /// The iPhone's processes panel of a project, one `process.*` call each; the new state
    /// comes back through the project's source.
    func processActions(projectId: UUID, openURL: @escaping (String) -> Void) -> ProjectProcessActions {
        let source = processSources[projectId]
        func run(_ what: String, _ work: @escaping @MainActor (EngineProcessSource) async throws -> Void) {
            guard let source else { return }
            Task { @MainActor in
                do {
                    try await work(source)
                } catch {
                    Logger.engine.info("process \(what, privacy: .public) failed: \(String(describing: error), privacy: .public)")
                }
            }
        }
        return ProjectProcessActions(
            start: { id in run("start") { _ = try await $0.start(id) } },
            stop: { id in run("stop") { try await $0.stop(id) } },
            restart: { id in run("restart") { try await $0.restart(id) } },
            remove: { id in run("remove") { try await $0.remove(id) } },
            save: { process in
                run("define") { _ = try await $0.define(process) }
                return nil
            },
            openURL: openURL,
            isEnabled: isConnected() && source != nil
        )
    }

    // MARK: Plans

    /// The engine's plans of a project.
    func plans(for projectId: UUID) -> EnginePlanSource {
        if let source = planSources[projectId] { return source }
        let source = EnginePlanSource(projectId: projectId, engine: engine)
        source.onChange = { [weak self] in self?.onPlansChanged?(projectId) }
        planSources[projectId] = source
        return source
    }

    /// Whether the engine's computer runs on battery, for its Plan tabs (false until it says so).
    func power() -> EnginePowerSource {
        if let source = powerSource { return source }
        let source = EnginePowerSource(engine: engine)
        powerSource = source
        return source
    }

    /// The plans of a project once loaded; nil before (and while nothing follows them).
    func loadedPlans(of projectId: UUID) -> EnginePlanSource? {
        planSources[projectId].flatMap { $0.isLoaded ? $0 : nil }
    }

    /// The iPad's Plan tab is on screen: the project's plans are followed.
    func holdPlans(_ projectId: UUID) {
        planHolds[projectId, default: 0] += 1
        _ = plans(for: projectId)
    }

    /// The iPad's Plan tab left the screen: its source goes after `planReleaseGrace` unless
    /// a tab holds it again. The Mac never releases them: its status bar shows every
    /// project's open plans.
    func releasePlans(_ projectId: UUID) {
        guard let count = planHolds[projectId] else { return }
        guard count <= 1 else {
            planHolds[projectId] = count - 1
            return
        }
        planHolds.removeValue(forKey: projectId)
        Task { [weak self] in
            try? await Task.sleep(for: Self.planReleaseGrace)
            guard let self, self.planHolds[projectId] == nil else { return }
            self.planSources.removeValue(forKey: projectId)?.stop()
        }
    }

    /// The open plans of a project as the status bar shows them, the one most in need of the
    /// user first (none until they are loaded).
    func openPlanSummaries(forProject projectId: UUID) -> [ProjectPlanSummary] {
        plans(for: projectId).openPlans.map(\.barSummary)
    }

    /// The number on the Plan tab of a project: the stops of its open plans that wait for the
    /// person (none until they are loaded, and for a session without a project).
    func planStopsForPerson(inProject projectId: UUID?) -> Int {
        projectId.map { plans(for: $0).openPlans.stepsWaitingForPerson } ?? 0
    }

    /// The Plan tab's selection of a project, which a plan asked for by number follows once
    /// the plans are there.
    func planSelection(for projectId: UUID) -> Binding<UUID?> {
        planSelection.binding(for: projectId) { [weak self] in self?.loadedPlans(of: projectId)?.plans }
    }

    // MARK: MCP configuration

    /// The engine's MCP servers of a project. It has no events: the tab loads it.
    func mcpConfig(for projectId: UUID) -> EngineMCPConfigSource {
        if let source = mcpConfigSources[projectId] { return source }
        let source = EngineMCPConfigSource(projectId: projectId, engine: engine)
        mcpConfigSources[projectId] = source
        return source
    }

    /// The engine's user MCP servers (every project's and every agent's).
    func userMCPServers() -> EngineUserMCPServers {
        if let source = userMCPSource { return source }
        let source = EngineUserMCPServers(engine: engine)
        userMCPSource = source
        return source
    }
}

/// The plan the Plan tab shows, per project; nil follows the engine's open plan. Not saved:
/// it lives with the project data so a status bar chip can open its own plan.
@MainActor @Observable
final class PlanSelection {
    var selectedPlanIds: [UUID: UUID] = [:]
    /// Asked for by number (a status bar chip) before the plans arrived.
    private var requestedPlanNumbers: [UUID: Int] = [:]

    /// A status bar chip opens the tab on its plan, now or when the plans arrive.
    func request(number: Int, in projectId: UUID) {
        requestedPlanNumbers[projectId] = number
        selectedPlanIds.removeValue(forKey: projectId)
    }

    func binding(for projectId: UUID, plans: @escaping () -> [Plan]?) -> Binding<UUID?> {
        Binding(
            get: { [weak self] in
                guard let self else { return nil }
                if let number = self.requestedPlanNumbers[projectId],
                   let plan = plans()?.first(where: { $0.number == number }) {
                    return plan.id
                }
                return self.selectedPlanIds[projectId]
            },
            set: { [weak self] id in
                self?.requestedPlanNumbers.removeValue(forKey: projectId)
                self?.selectedPlanIds[projectId] = id
            }
        )
    }

    func reset() {
        selectedPlanIds.removeAll()
        requestedPlanNumbers.removeAll()
    }
}
