// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Plan tab of the project's main session: a card per open plan to switch between them, and the selected
// one from top to bottom: its header (status, one action, «⋯», the goal cut to a few lines, and
// how far it is), an orange card for each thing that waits for the person, the table of its
// steps (`PlanStepTable`) and its remaining data, folded. Fed by `PlanBoardData` and
// `PlanBoardActions`, so the iPad and the iPhone mount it as is. There the plan shows once: no
// strip, its title picks another plan in a sheet. The header is laid out by the width the tab
// has, as the table. A step's detail is a sheet on the Mac and the iPad, and is pushed on the
// iPhone.

import KoeWire
import SwiftUI

struct PlanTabView: View {
    let data: PlanBoardData
    let actions: PlanBoardActions
    /// The plan shown; nil follows the open plan most in need of the user.
    @Binding var selection: UUID?
    /// The step whose detail is open.
    @Binding var openStep: String?

    @Environment(\.planBoardIsCompact) private var isCompact
    @Environment(\.planActionsInBar) private var actionsInBar
    @State private var confirmingDelete = false
    @State private var confirmingAbort = false
    @State private var failure = PlanActionFailure()
    /// The plans to pick from, opened from the plan's title (iPhone and iPad).
    @State private var choosingPlan = false
    /// The tab's width; nil before it is measured.
    @State private var width: CGFloat?
    /// The iPhone and the iPad show the plan once, whose title picks another; the Mac has its
    /// strip of cards.
    private var showsPlanOnce: Bool {
        #if os(iOS)
        true
        #else
        false
        #endif
    }

    /// The header has a phone's width, whatever the device: by the table's own rule.
    private var isNarrow: Bool { width.map { PlanStepTableLayout(width: $0) == .narrow } ?? isCompact }

    private var plans: [Plan] { data.plans }
    private var openPlans: [Plan] { plans.openPlansByUrgency }
    private var closedPlans: [Plan] { plans.filter { !$0.status.isOpen } }

    private var plan: Plan? { data.plan(selection) }

    var body: some View {
        VStack(alignment: .leading, spacing: 20) {
            if let plan {
                // The steps as a tree, built once for everything the page draws of them.
                let tree = plan.stepTree
                // With a single plan there is nothing to pick: its header says it all.
                if !showsPlanOnce, plans.count > 1 {
                    planStrip(current: plan)
                }
                VStack(alignment: .leading, spacing: 12) {
                    planHeader(plan, tree: tree)
                    waitingCards(plan, tree: tree)
                    notices(plan, tree: tree)
                }
                stepsSection(tree)
                PlanMoreDataView(rows: plan.moreData(), isNarrow: isNarrow)
                    .id(plan.id)
            } else {
                placeholder(L10n.projectPlansPlaceholder, icon: "calendar.day.timeline.left")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        #if os(iOS)
        .toolbar {
            // The iPhone's bar holds «⋯», beside the guide's «?».
            if actionsInBar, let plan {
                ToolbarItem(placement: .topBarTrailing) {
                    actionsMenu(plan)
                }
            }
        }
        .sheet(isPresented: $choosingPlan) {
            planPicker
        }
        #if DEBUG
        .task {
            // `-KoeScreenshotPlanPicker YES`: the view captures show the plans to pick from.
            if UserDefaults.standard.bool(forKey: "KoeScreenshotPlanPicker") {
                try? await Task.sleep(for: .seconds(1))
                choosingPlan = true
            }
        }
        #endif
        #endif
        .confirmationDialog(
            plan.map { L10n.planDeleteConfirm(title: $0.title) } ?? "",
            isPresented: $confirmingDelete,
            titleVisibility: .visible
        ) {
            Button(L10n.delete, role: .destructive) {
                guard let plan else { return }
                failure.perform {
                    try actions.delete(plan.id)
                    selection = nil
                }
            }
        }
        .confirmationDialog(
            plan.map { L10n.planAbortConfirm(title: $0.title) } ?? "",
            isPresented: $confirmingAbort,
            titleVisibility: .visible
        ) {
            Button(L10n.planAbort, role: .destructive) {
                guard let plan else { return }
                failure.perform { try actions.abort(plan.id) }
            }
        }
        // While a step's detail is open its own alert shows a remote error: one alert for both, and
        // this one could not present over a sheet.
        .planActionAlert($failure, remoteError: openStep == nil ? data.remoteError : nil,
                         dismissRemote: actions.dismissRemoteError)
    }

    // MARK: - Plans strip

    /// Every open plan at a glance, with its state; closed ones stay one
    /// click away in a menu. A closed plan being looked at gets a card too,
    /// so the selection is always visible.
    private func planStrip(current: Plan) -> some View {
        let shown = openPlans + (current.status.isOpen ? [] : [current])
        return VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(openPlans.isEmpty ? L10n.planNoOpenPlans : L10n.planOpenPlans(count: openPlans.count))
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                if !closedPlans.isEmpty {
                    closedPlansMenu(current: current)
                }
            }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(alignment: .top, spacing: 10) {
                    ForEach(shown) { other in
                        PlanCard(plan: other, isSelected: other.id == current.id) {
                            selection = other.id
                        }
                    }
                }
                // Room for the selected card's border.
                .padding(2)
            }
        }
    }

    private func closedPlansMenu(current: Plan) -> some View {
        Menu {
            ForEach(closedPlans) { other in
                Button {
                    selection = other.id
                } label: {
                    let text = [other.title, L10n.planStatus(other.status)].joined(separator: " · ")
                    if other.id == current.id {
                        Label(text, systemImage: "checkmark")
                    } else {
                        Text(text)
                    }
                }
            }
        } label: {
            Label(L10n.planClosedPlansCount(count: closedPlans.count), systemImage: "archivebox")
                .font(.callout)
        }
        .menuIndicator(.visible)
        .fixedSize()
        #if os(macOS)
        .menuStyle(.borderlessButton)
        #endif
    }

    // MARK: - Header

    /// The plan's title, its status and the one action that is due, its goal and how far it is.
    /// On a phone's width the status and the action go under the title.
    private func planHeader(_ plan: Plan, tree: PlanStepTree) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            if isNarrow {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    planTitle(plan)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    // The iPhone keeps «⋯» in its bar.
                    if !actionsInBar { actionsMenu(plan) }
                }
                HStack(spacing: 8) {
                    PlanStatusBadge(plan: plan)
                    unreviewedBadge(plan)
                    Spacer(minLength: 8)
                    headerAction(plan)
                }
            } else {
                HStack(spacing: 10) {
                    planTitle(plan)
                    PlanStatusBadge(plan: plan)
                        .fixedSize()
                    unreviewedBadge(plan)
                        .fixedSize()
                    Spacer(minLength: 12)
                    HStack(spacing: 8) {
                        headerAction(plan)
                        if !actionsInBar { actionsMenu(plan) }
                    }
                    .fixedSize()
                }
            }
            if !plan.goal.isEmpty {
                PlanCollapsibleText(text: plan.goal, lines: isNarrow ? 3 : 2)
                    .id(plan.id)
            }
            PlanFactsLine(plan: plan, tree: tree, isNarrow: isNarrow)
        }
    }

    /// What waits for the person, each thing in its card: a stopped step opens, and a plan that
    /// is done is integrated.
    @ViewBuilder
    private func waitingCards(_ plan: Plan, tree: PlanStepTree) -> some View {
        ForEach(plan.waitingCards(tree)) { card in
            switch card {
            case .stop(let step, _):
                if let node = tree.node(step.id), let stop = step.stop {
                    PlanStopCard(card: card, node: node, stop: stop, isNarrow: isNarrow) {
                        openStep = step.id
                    }
                }
            case .integrate(let reviewed):
                PlanWaitingCardView(card: card, isNarrow: isNarrow) {
                    if !reviewed { Text(L10n.planUnreviewedHelp) }
                    if let branch = plan.run?.branch, !branch.isEmpty {
                        Text(L10n.planToIntegrateDetail(branch: branch))
                    }
                } action: {
                    integrateButton(plan, fillsWidth: isNarrow)
                        .tint(.orange)
                }
            }
        }
    }

    /// Only what can still change something: a drafting plan cannot launch
    /// over a launched one; a launched one may conflict with a completed one
    /// at integration.
    @ViewBuilder
    private func notices(_ plan: Plan, tree: PlanStepTree) -> some View {
        unreviewedNotice(plan, steps: tree.unreviewed)
        if plan.status.isOpen {
            let found = data.overlaps(plan.id)
            if plan.status == .drafting {
                ForEach(found.filter(\.status.holdsFolders), id: \.planId) { overlap in
                    Label(Self.blockingReason(overlap), systemImage: "lock")
                        .font(.callout)
                        .foregroundStyle(.orange)
                }
            }
            ForEach(found.filter { $0.status == .completed }, id: \.planId) { overlap in
                Label(L10n.planOverlapUnintegrated(title: overlap.title, folders: overlap.folders.joined(separator: ", ")),
                      systemImage: "arrow.triangle.merge")
                    .font(.callout)
                    .foregroundStyle(.orange)
            }
        }
        ForEach(plan.run?.holds ?? [], id: \.agent) { hold in
            Label(hold.explanation, systemImage: "pause.circle")
                .font(.callout)
                .foregroundStyle(.orange)
        }
        if let disk = plan.run?.disk, let need = disk.needBytes {
            if disk.waiting && (plan.status == .running || plan.status == .needsAttention) {
                Label(L10n.planDiskWaiting(need: need, free: disk.freeBytes, minimum: disk.minFreeBytes),
                      systemImage: "internaldrive")
                    .font(.callout)
                    .foregroundStyle(.orange)
            } else if disk.pausedForDisk(plan.status) {
                Label(L10n.planDiskPaused(need: need, free: disk.freeBytes, minimum: disk.minFreeBytes),
                      systemImage: "exclamationmark.triangle")
                    .font(.callout)
                    .foregroundStyle(.orange)
            }
        }
        if let slept = plan.sleepTime, slept >= 60 {
            Label(L10n.planMacSlept(duration: PlanDuration.text(slept)), systemImage: "moon.zzz")
                .font(.callout)
                .foregroundStyle(.secondary)
        }
        if data.isOnBattery, plan.status == .running || plan.status == .needsAttention {
            Label(L10n.planOnBatteryEngine, systemImage: "battery.50")
                .font(.callout)
                .foregroundStyle(.orange)
        }
    }

    /// Why «Launch plan» is off, nil when it is on: a plan with no steps has nothing to run,
    /// and one whose folders another plan holds would be refused. The rest is the engine's.
    static func startProblem(_ plan: Plan, overlaps: [PlanFolderOverlap]) -> String? {
        if plan.steps?.isEmpty ?? true { return L10n.planNoStepsToLaunch }
        return overlaps.first { $0.status.holdsFolders }.map { blockingReason($0) }
    }

    private static func blockingReason(_ overlap: PlanFolderOverlap) -> String {
        L10n.planOverlapBlocksStart(overlap.title, overlap.status, overlap.folders.joined(separator: ", "))
    }

    private func actionsMenu(_ plan: Plan) -> some View {
        Menu {
            if plan.status.holdsFolders {
                // One action stays beside the status; aborting, rare and final, waits here.
                Button(L10n.planAbort, systemImage: "stop.circle", role: .destructive) {
                    confirmingAbort = true
                }
                Divider()
            }
            if plan.status != .archived {
                Button(L10n.planArchive) {
                    failure.perform { try actions.archive(plan.id) }
                }
                .disabled(plan.status == .running || plan.status == .paused)
            }
            Button(L10n.planDelete, role: .destructive) {
                confirmingDelete = true
            }
            .disabled(plan.status == .running || plan.status == .paused)
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .menuIndicator(.hidden)
        .fixedSize()
        #if os(macOS)
        .menuStyle(.borderlessButton)
        #endif
    }

    /// The plan's title; on the iPhone and the iPad, with other plans to go to, a button that
    /// lists them.
    @ViewBuilder
    private func planTitle(_ plan: Plan) -> some View {
        let title = Text(plan.title)
            .font((isNarrow ? Font.title3 : .title2).weight(.semibold))
            .lineLimit(3)
            .multilineTextAlignment(.leading)
        if showsPlanOnce, plans.count > 1 {
            Button {
                choosingPlan = true
            } label: {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    title
                        .foregroundStyle(.primary)
                    Image(systemName: "chevron.down")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(.secondary)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint(L10n.planChooseHint)
        } else {
            title
                .textSelection(.enabled)
        }
    }

    #if os(iOS)
    /// The plans to pick from: the open ones as the Mac's cards, the closed ones by title.
    private var planPicker: some View {
        NavigationStack {
            List {
                Section(openPlans.isEmpty ? L10n.planNoOpenPlans : L10n.planOpenPlans(count: openPlans.count)) {
                    ForEach(openPlans) { other in
                        PlanCard(plan: other, isSelected: other.id == plan?.id, width: nil) {
                            pick(other)
                        }
                        .listRowInsets(EdgeInsets(top: 4, leading: 16, bottom: 4, trailing: 16))
                        .listRowBackground(Color.clear)
                        .listRowSeparator(.hidden)
                    }
                }
                if !closedPlans.isEmpty {
                    Section(L10n.planClosedPlansCount(count: closedPlans.count)) {
                        ForEach(closedPlans) { other in
                            Button {
                                pick(other)
                            } label: {
                                HStack(spacing: 8) {
                                    Text(other.title)
                                        .foregroundStyle(.primary)
                                        .lineLimit(2)
                                    Spacer(minLength: 8)
                                    PlanStatusBadge(plan: other)
                                    if other.id == plan?.id {
                                        Image(systemName: "checkmark")
                                            .font(.callout.weight(.semibold))
                                            .foregroundStyle(Color.accentColor)
                                    }
                                }
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .accessibilityAddTraits(other.id == plan?.id ? .isSelected : [])
                        }
                    }
                }
            }
            .listStyle(.insetGrouped)
            .navigationTitle(SessionTab.plan.label)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(L10n.close) { choosingPlan = false }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func pick(_ other: Plan) {
        selection = other.id
        choosingPlan = false
    }
    #endif

    // MARK: - Its action

    /// The one action that is due (`Plan.headerAction`); aborting is in «⋯».
    @ViewBuilder
    private func headerAction(_ plan: Plan) -> some View {
        switch plan.headerAction {
        case .start:
            // What else keeps a plan from starting is the engine's to say: `plan.start` refuses it
            // with the reason.
            let problem = Self.startProblem(plan, overlaps: data.overlaps(plan.id))
            busyButton(plan, L10n.planStart, systemImage: "play.fill") { try await actions.start(plan.id) }
                .disabled(problem != nil)
                .help(problem ?? "")
        case .pause:
            Button(L10n.planPause, systemImage: "pause.fill") { failure.perform { try actions.pause(plan.id) } }
                .buttonStyle(.bordered)
                .controlSize(.small)
        case .resume:
            Button(L10n.planResume, systemImage: "play.fill") { failure.perform { try actions.resume(plan.id) } }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
        case .integrate:
            integrateButton(plan)
                .controlSize(.small)
        case nil:
            EmptyView()
        }
    }

    /// Integrates the plan: in its card when the person does it, in the header when Koe does.
    private func integrateButton(_ plan: Plan, fillsWidth: Bool = false) -> some View {
        busyButton(plan, L10n.planIntegrate, systemImage: "arrow.triangle.merge", fillsWidth: fillsWidth) {
            try await actions.integrate(plan.id)
        }
        .help(L10n.planIntegrateHelp)
    }

    /// The button of what the tab waits for. Busy is of this plan (`PlanBoardData.run`):
    /// starting or integrating another one leaves its button as it is.
    private func busyButton(_ plan: Plan, _ title: String, systemImage: String, fillsWidth: Bool = false,
                            send: @escaping () async throws -> Void) -> some View {
        let busy = data.run.isBusy(plan.id)
        return HStack(spacing: 8) {
            if busy {
                ProgressView().controlSize(.small)
            }
            Button {
                run(send)
            } label: {
                Label(title, systemImage: systemImage)
                    .frame(maxWidth: fillsWidth ? .infinity : nil)
            }
            .buttonStyle(.borderedProminent)
            .disabled(busy)
        }
    }

    /// Sends what the tab waits for (a start, an integration) and shows what the engine
    /// refuses. An unreviewed plan is not integrated by `PlanBoardActions.integrate`: its
    /// notice goes up (`PlanBoardData.run`) for the user to accept.
    private func run(_ work: @escaping () async throws -> Void) {
        Task {
            do {
                try await work()
            } catch {
                failure.message = error.localizedDescription
            }
        }
    }

    // MARK: - Steps

    /// The mark of a plan with changes that no review covers.
    @ViewBuilder
    private func unreviewedBadge(_ plan: Plan) -> some View {
        if plan.unreviewed == true {
            PlanBadge(text: L10n.planUnreviewed, tint: .orange)
                .lineLimit(1)
                .help(L10n.planUnreviewedHelp)
        }
    }

    /// The steps that left changes no review covers (`Plan.unreviewedSteps`), before the user
    /// accepts to integrate the plan all the same: nothing is integrated until then. It shows
    /// for the plan the engine refused to integrate and for no other (`PlanRunState.asksToAccept`).
    @ViewBuilder
    private func unreviewedNotice(_ plan: Plan, steps: [PlanStep]) -> some View {
        if data.run.asksToAccept(plan), let integrateUnreviewed = actions.integrateUnreviewed {
            PlanNote(L10n.planIntegrateUnreviewedTitle, icon: "exclamationmark.triangle.fill", tint: .orange) {
                VStack(alignment: .leading, spacing: 8) {
                    if steps.isEmpty {
                        // An engine that marks the plan and does not tell which steps.
                        Text(L10n.planUnreviewedHelp)
                    } else {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(L10n.planUnreviewedSteps)
                            ForEach(steps, id: \.id) { Text("• " + L10n.planStepReference($0)) }
                        }
                    }
                    // Leaving it is what Return does; integrating it all the same is there,
                    // and weighs less.
                    HStack(spacing: 12) {
                        Button(L10n.cancel, role: .cancel) { actions.dismissUnreviewed(plan.id) }
                            .keyboardShortcut(.defaultAction)
                        Button(L10n.planIntegrateUnreviewedAccept) {
                            run { try await integrateUnreviewed(plan.id) }
                        }
                        .buttonStyle(.borderless)
                    }
                    .controlSize(.small)
                    .disabled(data.run.isBusy(plan.id))
                }
            }
            .frame(maxWidth: 860, alignment: .leading)
        }
    }

    private func stepsSection(_ tree: PlanStepTree) -> some View {
        Group {
            if tree.nodes.isEmpty {
                // A plan with no steps yet says where they come from, not a table of none.
                VStack(alignment: .leading, spacing: 10) {
                    Text(L10n.planStepsTitle)
                        .font(.headline)
                    placeholder(L10n.planNoSteps, icon: "list.bullet.indent")
                }
            } else {
                PlanStepTable(tree: tree, selected: openStep, catalog: data.catalog) {
                    openStep = $0
                }
            }
        }
        .id(Self.stepsAnchor)
    }

    /// The steps' place on the page, for a scroll to them.
    static let stepsAnchor = "plan-steps"

    /// What the page says where there is nothing to show yet: no plan, or a plan with no steps.
    private func placeholder(_ text: String, icon: String) -> some View {
        VStack(spacing: 10) {
            Image(systemName: icon)
                .font(.system(size: 28))
                .foregroundStyle(.tertiary)
            Text(text)
                .multilineTextAlignment(.center)
                .foregroundStyle(.secondary)
                .frame(maxWidth: 460)
        }
        .frame(maxWidth: .infinity, minHeight: 160)
        .padding()
        .background(
            RoundedRectangle(cornerRadius: 10)
                .strokeBorder(Color.primary.opacity(0.15), style: StrokeStyle(lineWidth: 1, dash: [5, 4]))
        )
    }
}

// MARK: - Pieces

struct PlanBoardFrame: ViewModifier {
    func body(content: Content) -> some View {
        content
            .background(RoundedRectangle(cornerRadius: 8).fill(PlanBoardStyle.cardBackground))
            .clipShape(RoundedRectangle(cornerRadius: 8))
            .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color.primary.opacity(0.1)))
    }
}

struct PlanStatusBadge: View {
    let plan: Plan

    var body: some View {
        PlanBadge(text: L10n.planStatus(plan.status), tint: plan.statusTint)
            .lineLimit(1)
    }
}

/// One open plan in the strip: what it is, how far it got and whether it
/// needs someone.
private struct PlanCard: View {
    let plan: Plan
    let isSelected: Bool
    /// The strip's fixed width; nil fills the row (the plans to pick from on iOS).
    var width: CGFloat? = 250
    let select: () -> Void

    var body: some View {
        let pulse = plan.pulse
        Button(action: select) {
            VStack(alignment: .leading, spacing: 7) {
                HStack(spacing: 6) {
                    Text(plan.title)
                        .font(.headline)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    Spacer(minLength: 4)
                    PlanStatusBadge(plan: plan)
                }
                if pulse.total > 0 {
                    HStack(spacing: 8) {
                        PlanProgressBar(done: pulse.done, total: pulse.total, tint: plan.statusTint)
                            .frame(height: 5)
                        Text("\(pulse.done)/\(pulse.total)")
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(.secondary)
                    }
                }
                Group {
                    if pulse.waiting > 0 || pulse.working > 0 {
                        HStack(spacing: 10) { PlanPulseLabels(pulse: pulse) }
                    } else {
                        Text(L10n.planProgress(pulse))
                    }
                }
                .foregroundStyle(.secondary)
                .font(.caption)
                .lineLimit(1)
            }
            .padding(12)
            .frame(width: width, alignment: .leading)
            .frame(maxWidth: width == nil ? .infinity : nil, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: 10).fill(PlanBoardStyle.cardBackground))
            .overlay(
                RoundedRectangle(cornerRadius: 10)
                    .strokeBorder(isSelected ? Color.accentColor : Color.primary.opacity(0.1), lineWidth: isSelected ? 2 : 1)
            )
            .contentShape(RoundedRectangle(cornerRadius: 10))
        }
        .buttonStyle(.plain)
        .help(PlanText.summary(of: plan.goal))
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }
}

/// Long text cut to a few lines, the whole of it on demand: plan goals carry paragraphs of
/// rules that would bury the steps.
struct PlanCollapsibleText: View {
    let text: String
    /// The lines it shows folded.
    let lines: Int

    @State private var expanded = false
    /// The height of the text cut to its lines, and of the whole of it.
    @State private var cutHeight: CGFloat = 0
    @State private var wholeHeight: CGFloat = 0

    private var whole: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }
    /// Its paragraphs one after another, as the cut shows them.
    private var running: String { whole.split(whereSeparator: \.isNewline).joined(separator: " ") }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if expanded {
                MarkdownDocumentView(text: whole)
                    .font(.callout)
                    .padding(12)
                    .frame(maxWidth: 860, alignment: .leading)
                    .background(RoundedRectangle(cornerRadius: 8).fill(Color.primary.opacity(0.04)))
            } else {
                Text(running)
                    .foregroundStyle(.secondary)
                    .lineLimit(lines)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { cutHeight = $0 }
                    .background(alignment: .topLeading) {
                        Text(running)
                            .fixedSize(horizontal: false, vertical: true)
                            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { wholeHeight = $0 }
                            .hidden()
                    }
                    .frame(maxWidth: 860, alignment: .leading)
            }
            if expanded || wholeHeight > cutHeight + 1 {
                Button {
                    withAnimation(.easeInOut(duration: 0.15)) { expanded.toggle() }
                } label: {
                    Label(expanded ? L10n.planShowLess : L10n.planShowMore,
                          systemImage: expanded ? "chevron.up" : "chevron.down")
                        .font(.caption.weight(.medium))
                }
                .buttonStyle(.borderless)
            }
        }
    }
}

/// The tab before the project's plans are there: that they are loading, or that they could not be
/// loaded, with «Reintentar». That the engine is away is said by each screen, not here.
struct PlanLoadingView: View {
    let status: EngineDataStatus
    let retry: () -> Void

    private var failed: Bool {
        switch status {
        case .failed, .projectUnknown: true
        case .loading, .ready, .offline: false
        }
    }

    var body: some View {
        VStack(spacing: 12) {
            if failed {
                Text(L10n.planLoadFailed)
                    .foregroundStyle(.secondary)
                Button(L10n.retry, action: retry)
            } else {
                ProgressView()
                Text(L10n.loading)
                    .foregroundStyle(.secondary)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}
