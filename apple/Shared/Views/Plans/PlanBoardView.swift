// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Plan tab with the detail of a step: the page of
// the plan, which scrolls, and beside it the panel of the step that is open, which scrolls on
// its own. Where there is no room for both the step opens in a sheet, and on the iPhone it is
// pushed onto its stack. The Mac and iOS mount it with the header of their screen.

import KoeWire
import SwiftUI

/// Where the detail of a step opens.
enum PlanDetailPlacement: Equatable {
    /// To the right of the steps, which stay in sight.
    case panel
    case sheet
    /// On the iPhone's navigation stack.
    case pushed

    static let panelWidth: CGFloat = 360
    /// What the page keeps beside the panel: under it the table's titles have no room.
    static let minimumPageWidth: CGFloat = 420

    /// By what the app is and the width the tab has; nil before it is measured.
    init(pushesDetails: Bool, width: CGFloat?) {
        if pushesDetails {
            self = .pushed
        } else {
            self = (width ?? 0) >= Self.minimumPageWidth + Self.panelWidth ? .panel : .sheet
        }
    }
}

struct PlanBoardView<Header: View>: View {
    let data: PlanBoardData
    let actions: PlanBoardActions
    /// The plan shown; nil follows the open plan most in need of the user.
    @Binding var selection: UUID?
    /// The page's margins.
    let margins: EdgeInsets
    @ViewBuilder var header: Header

    @Environment(\.pushesDetails) private var pushesDetails
    @State private var openStep: OpenStep?
    /// What is being written and was sent of each step, by its id: it outlives its detail, which
    /// goes when it is closed and when it changes of place.
    @State private var forms: [String: PlanStopForm] = [:]
    @State private var width: CGFloat?

    private struct OpenStep: Identifiable, Hashable {
        let id: String
    }

    private var placement: PlanDetailPlacement { PlanDetailPlacement(pushesDetails: pushesDetails, width: width) }

    var body: some View {
        let plan = data.plan(selection)
        let placement = placement
        HStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    header
                    PlanTabView(data: data, actions: actions, selection: $selection, openStep: Binding(
                        get: { openStep?.id }, set: { openStep = $0.map(OpenStep.init(id:)) }))
                }
                .padding(margins)
            }
            .frame(maxWidth: .infinity)
            if placement == .panel, let plan, let openStep {
                Divider()
                detail(openStep, of: plan, placement)
                    .frame(width: PlanDetailPlacement.panelWidth)
            }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .adaptiveDestination(item: Binding(
            get: { placement == .panel ? nil : openStep },
            // The panel takes the step over when there is room for it: the sheet that goes does
            // not close it.
            set: { if self.placement != .panel { openStep = $0 } }
        )) { openStep in
            if let plan { detail(openStep, of: plan, placement) }
        }
        // Another plan has other steps.
        .onChange(of: plan?.id) { openStep = nil }
        #if DEBUG
        .task {
            // `-KoeScreenshotPlanStep <id>`, or the same default set by the Mac's window
            // captures: the detail of that step.
            if let step = UserDefaults.standard.string(forKey: "KoeScreenshotPlanStep") {
                try? await Task.sleep(for: .seconds(1))
                openStep = OpenStep(id: step)
            }
        }
        #endif
    }

    private func detail(_ openStep: OpenStep, of plan: Plan, _ placement: PlanDetailPlacement) -> some View {
        let form = Binding(get: { forms[openStep.id] ?? PlanStopForm() }, set: { forms[openStep.id] = $0 })
        return PlanStepDetailView(plan: plan, stepId: openStep.id, data: data, actions: actions, placement: placement,
                                  form: form) { self.openStep = nil }
            // What was read and the tab that shows are of one step.
            .id(openStep.id)
    }
}
