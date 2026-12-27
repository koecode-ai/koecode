// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Project processes: the operations the UI uses,
// through `processService`, on the engine.

import Foundation

extension MacOSServices {

    // MARK: - Operations (UI)

    func project(withId id: UUID) -> ProjectSummary? {
        openPanels.sidebar.projects.first { $0.id == id }
    }

    /// The processes of a project as the panel and the chips show them, from the engine.
    func processSummaries(for project: ProjectSummary) -> [ProjectProcessSummary] {
        processService.summaries(for: project.id)
    }

    /// Start when stopped, stop when running: the status bar's one button.
    func toggleProcess(_ processId: UUID, in projectId: UUID) async -> Result<Void, ProjectProcessError> {
        await processService.toggle(processId, in: projectId)
    }

    // MARK: - Plans

    /// The open plans of a project as the status bar shows them, the one
    /// most in need of the user first: the engine's.
    func planSummaries(forProject projectId: UUID) -> [ProjectPlanSummary] {
        projectData.openPlanSummaries(forProject: projectId)
    }

    /// Opens plan `number` of a project in its Plan tab (the caller shows the tab).
    func selectPlan(number: Int, inProject projectId: UUID) {
        guard let plan = projectData.plans(for: projectId).plans.first(where: { $0.number == number }) else { return }
        projectData.planSelection.selectedPlanIds[projectId] = plan.id
    }

    /// Opens a plan of a project by its id in the Plan tab (an inbox item's «View plan»).
    func selectPlan(id planId: UUID, inProject projectId: UUID) {
        projectData.planSelection.selectedPlanIds[projectId] = planId
    }

    /// Keeps the status bar up to date with process states and open plans.
    func configureProcessSync() {
        processService.onChange = { [weak self] in
            self?.actionDispatcher.processEvent(.sessionsUpdated)
        }
        // Plans change often (every drafting step): only a change of what
        // the status bar shows is worth a `sessions` update.
        projectData.onPlansChanged = { [weak self] _ in self?.plansDidChange() }
    }

    private func plansDidChange() {
        let summaries = openPanels.sidebar.projects.map { planSummaries(forProject: $0.id) }
        guard summaries != lastBroadcastPlanSummaries else { return }
        lastBroadcastPlanSummaries = summaries
        actionDispatcher.processEvent(.sessionsUpdated)
    }
}
