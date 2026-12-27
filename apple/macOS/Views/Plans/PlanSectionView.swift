// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Mac's host of the Plan tab: the engine's plans and their actions
// (`plan.*`) in the shared `PlanBoardView`, with the engine's state above them
// while it is not there.

import KoeWire
import SwiftUI

struct PlanSectionView: View {
    let projectId: UUID
    @Environment(MacOSServices.self) private var services
    /// A remote engine's project reads that engine's plans.
    @Environment(\.engineProjectData) private var remoteData

    var body: some View {
        let data = remoteData ?? services.projectData
        let source = data.plans(for: projectId)
        let header = Group {
            ProjectScreenHeader(tab: .plan)
            // Before the plans are there, `PlanLoadingView` says the rest.
            if source.status.message != nil, source.isLoaded || source.status == .offline {
                EngineDataStatusBanner(status: source.status)
            }
        }
        let margins = EdgeInsets(top: 20, leading: 24, bottom: 20, trailing: 24)
        if source.isLoaded {
            PlanBoardView(
                data: source.boardData(isOnBattery: data.power().isOnBattery, agents: data.agents()),
                actions: source.boardActions(),
                selection: data.planSelection(for: projectId),
                margins: margins
            ) { header }
        } else {
            VStack(spacing: 16) {
                header
                PlanLoadingView(status: source.status, retry: source.reload)
            }
            .padding(margins)
        }
    }
}
