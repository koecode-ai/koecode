// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The iPad's Plan tab and the iPhone's plan screen: the shared `PlanBoardView` on
// the plans the engine keeps sending while it is on screen.

import KoeWire
import SwiftUI

struct RemotePlanTabView: View {
    let projectId: UUID

    @Environment(EngineProjectData.self) private var projectData
    @Environment(\.planBoardIsCompact) private var isCompact
    @Environment(\.planActionsInBar) private var actionsInBar

    /// The iPhone's screen names itself in its bar and keeps the guide's «?» there, beside «⋯».
    @ViewBuilder
    private var header: some View {
        if !actionsInBar {
            ProjectScreenHeader(tab: .plan)
        }
    }

    private var padding: (horizontal: CGFloat, vertical: CGFloat) {
        isCompact ? (16, 12) : (24, 20)
    }

    var body: some View {
        Group {
            let source = projectData.plans(for: projectId)
            if source.isLoaded {
                // Full width, as on the Mac: the table of steps uses all of it.
                ScrollViewReader { proxy in
                    PlanBoardView(
                        data: source.boardData(isOnBattery: projectData.power().isOnBattery, agents: projectData.agents()),
                        actions: source.boardActions(),
                        selection: projectData.planSelection(for: projectId),
                        margins: EdgeInsets(top: padding.vertical, leading: padding.horizontal,
                                            bottom: padding.vertical, trailing: padding.horizontal)
                    ) { header }
                    #if DEBUG
                    .task {
                        // `-KoeScreenshotPlanScrollSteps YES`: the view captures show the steps.
                        guard UserDefaults.standard.bool(forKey: "KoeScreenshotPlanScrollSteps") else { return }
                        try? await Task.sleep(for: .seconds(1.5))
                        proxy.scrollTo(PlanTabView.stepsAnchor, anchor: .top)
                    }
                    #endif
                }
            } else {
                VStack(alignment: .leading, spacing: 0) {
                    header
                    PlanLoadingView(status: source.status, retry: source.reload)
                }
                .padding(.horizontal, padding.horizontal)
                .padding(.vertical, padding.vertical)
            }
        }
        .toolbar {
            if actionsInBar {
                ToolbarItem(placement: .topBarTrailing) {
                    GuideHelpButton(page: SessionTab.plan.guidePage ?? .projects)
                }
            }
        }
        .onAppear { projectData.holdPlans(projectId) }
        .onDisappear { projectData.releasePlans(projectId) }
    }
}

// MARK: - iPhone

/// A project's plans full screen (iPhone), pushed from a plan's card on the project's page, on
/// that plan: the same Plan tab as the iPad's, laid out for the phone's width.
struct ProjectPlanScreen: View {
    let projectId: UUID

    var body: some View {
        AdaptiveScreen(SessionTab.plan.label) {
            RemotePlanTabView(projectId: projectId)
                .environment(\.planActionsInBar, true)
        }
    }
}
