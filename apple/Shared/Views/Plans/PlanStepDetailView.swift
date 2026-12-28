// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Detail of a step of a plan made of steps, from top to bottom: what it is and where, its facts, its stop and the answers
// to it, what followed a review that did not pass, its contract, verdict, handoff and brief in
// tabs, and what it spent. The step is read in full with `plan.step` (`PlanBoardData.stepDetail`),
// and again whenever the plan's copy of it changes: what was read of the step as it was is not
// shown meanwhile (`PlanStepDetailState`). Nothing of the step is edited here: the only things
// written are the user's answer to its stop and giving it up.

import KoeWire
import SwiftUI

struct PlanStepDetailView: View {
    let plan: Plan
    let stepId: String
    let data: PlanBoardData
    let actions: PlanBoardActions
    let placement: PlanDetailPlacement
    /// What is being written and was sent, kept by whoever shows the detail.
    @Binding var form: PlanStopForm
    let close: () -> Void

    @State private var reading: PlanStepReading?
    /// Bumped to read the step again after a reading that failed.
    @State private var readAttempt = 0
    /// The tab chosen; nil shows the step's first one.
    @State private var tab: PlanStepTab?
    @State private var confirmingSkip = false
    @State private var failure = PlanActionFailure()
    @Environment(\.planBoardIsCompact) private var isCompact

    /// What the step is read for: its listing, and again after a failed reading.
    private struct ReadKey: Equatable {
        let listing: PlanStepListing?
        let attempt: Int
    }

    var body: some View {
        // Built once for everything the detail draws of the plan's steps.
        let tree = plan.stepTree
        let node = tree.node(stepId)
        let listing = PlanStepListing(stepId, in: tree)
        VStack(spacing: 0) {
            // The iPhone's bar names the screen and goes back.
            if placement != .pushed {
                topLine(node)
                Divider()
            }
            if let node, let listing {
                page(node, listing, tree)
            } else {
                // The step left the plan while its detail was open.
                Text(L10n.planStepGone)
                    .foregroundStyle(.secondary)
                    .padding()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        #if os(macOS)
        .frame(minWidth: placement == .sheet ? 520 : nil, idealWidth: placement == .sheet ? 560 : nil,
               minHeight: placement == .sheet ? 560 : nil, idealHeight: placement == .sheet ? 680 : nil)
        #else
        .navigationTitle(node.map { L10n.planStepDetailTitle($0) } ?? plan.title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if placement == .pushed, let node, canSkip(node) {
                ToolbarItem(placement: .topBarTrailing) { menu(node) }
            }
        }
        #endif
        .task(id: ReadKey(listing: listing, attempt: readAttempt)) { await read(listing) }
        .confirmationDialog(L10n.planStepSkipTitle(number: Int(node?.step.number ?? 0)), isPresented: $confirmingSkip,
                            titleVisibility: .visible) {
            Button(L10n.planStepSkip, role: .destructive) {
                if let step = node?.step { submit(.skip, to: step, showing: nil) }
            }
        } message: {
            Text(L10n.planStepSkipMessage)
        }
        .planActionAlert($failure, remoteError: data.remoteError, dismissRemote: actions.dismissRemoteError)
    }

    /// Reads the step in full, and the steps it tells something of. The reading is kept with the
    /// listing it was asked for, which is what makes it count or not.
    private func read(_ listing: PlanStepListing?) async {
        guard let listing, let detail = data.stepDetail else { return }
        // Nothing when it was cancelled: the step changed again, or the detail was closed.
        if let read = await PlanStepReading.read(listing, planId: plan.id, with: detail) {
            reading = read
        }
    }

    /// Reads the step again after a reading that failed, showing that it is being read.
    private func readAgain() {
        reading = nil
        readAttempt += 1
    }

    // MARK: - Its line and its menu

    /// The number and the type, the step's menu and the way out.
    private func topLine(_ node: PlanStepTree.Node?) -> some View {
        HStack(spacing: 10) {
            if let node {
                Label(L10n.planStepDetailTitle(node), systemImage: node.type.icon)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            if let node, canSkip(node) {
                menu(node)
            }
            let button = Button(action: close) {
                Image(systemName: "xmark")
                    .frame(width: 20, height: 20)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(.secondary)
            .help(L10n.close)
            .accessibilityLabel(L10n.close)
            // Beside the steps Escape is of whatever is being typed in, such as a terminal.
            if placement == .sheet { button.keyboardShortcut(.cancelAction) } else { button }
        }
        .font(.callout.weight(.medium))
        .padding(.horizontal, 16)
        .padding(.vertical, 10)
    }

    private func canSkip(_ node: PlanStepTree.Node) -> Bool { node.offersSkip && actions.skipStep != nil }

    /// What is seldom done to a step, and final: giving it up.
    private func menu(_ node: PlanStepTree.Node) -> some View {
        Menu {
            Button(L10n.planStepSkip, systemImage: "forward.end", role: .destructive) { confirmingSkip = true }
                .disabled(form.send(.skip, for: node.step.stop, showing: nil) == nil)
        } label: {
            Image(systemName: "ellipsis")
                .frame(width: 20, height: 20)
                .contentShape(Rectangle())
        }
        .menuIndicator(.hidden)
        .accessibilityLabel(L10n.projectMore)
        #if os(macOS)
        .menuStyle(.borderlessButton)
        .fixedSize()
        #endif
    }

    // MARK: - The page

    private func page(_ node: PlanStepTree.Node, _ listing: PlanStepListing, _ tree: PlanStepTree) -> some View {
        // The step's status and its stop are the plan's; the rest is what `plan.step` gave of
        // the step as the plan lists it now, and nothing of an earlier reading.
        let state = PlanStepDetailState(reading, for: listing)
        let stop = actions.answerStep == nil ? nil : node.step.stop
        let page = ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                heading(node, tree)
                if let stop = node.step.stop {
                    PlanStopBox(stop: stop, waitsFor: node.waitsFor, contract: state.contract,
                                next: tree.stepAfterContract(node.step)) {
                        if !isCompact, actions.answerStep != nil { answers(node, stop, contract: state.contract) }
                    }
                }
                if node.isOnHold {
                    // Its badge says «Paused»: it is the plan that is, and it says how it goes on.
                    PlanNote(L10n.planStatus(.paused), icon: "pause.circle.fill", tint: PlanStatus.paused.tint) {
                        Text(L10n.planStepOnHold)
                    }
                }
                if let sequel = PlanReviewSequel(of: node.step, in: tree, nextVerdict: state.nextVerdict) {
                    sequelBox(sequel)
                }
                tabs(node, state, tree)
                spend(node)
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        return Group {
            #if os(iOS)
            if isCompact, let stop, !stop.offer.isEmpty {
                page
                    .scrollDismissesKeyboard(.interactively)
                    .safeAreaBar(edge: .bottom) {
                        answers(node, stop, contract: state.contract)
                            .padding(.horizontal, 16)
                            .padding(.vertical, 10)
                    }
            } else {
                page
            }
            #else
            page
            #endif
        }
    }

    /// Its title, where it is and its facts.
    private func heading(_ node: PlanStepTree.Node, _ tree: PlanStepTree) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(node.step.shownTitle)
                .font(.title3.weight(.semibold))
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
            let path = tree.path(to: node)
            if !path.isEmpty {
                Text(path.map(\.shownTitle).joined(separator: " · "))
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            facts(node, tree)
                .padding(.top, 2)
        }
    }

    /// «Claude Code · Opus 5.5». What no agent has told yet says it is planned: both before the
    /// step starts, and its model while it goes on.
    private func agentLine(_ agent: PlanStepAgent) -> String {
        let model = agent.shownModel.map { agent.modelIsPlanned && !agent.isPlanned ? L10n.planStepPlanned(what: $0) : $0 }
        let line = [agent.id.map(data.agentName), model].compactMap(\.self).joined(separator: " · ")
        return agent.isPlanned ? L10n.planStepPlanned(what: line) : line
    }

    private func facts(_ node: PlanStepTree.Node, _ tree: PlanStepTree) -> some View {
        // The time goes on by itself while the step does.
        TimelineView(.periodic(from: .now, by: 30)) { context in
            PlanWrappingLine(spacing: 12) {
                PlanBadge(text: L10n.planStepBadge(node), tint: node.badgeTint)
                    .lineLimit(node.step.readyReason == nil ? 1 : nil)
                times(node, at: context.date)
                if node.type == .review, let round = node.step.metrics?.round {
                    Label(L10n.planStepRound(round: Int(round)), systemImage: PlanStepType.fix.icon)
                }
                if let agent = PlanStepAgent(node, catalog: data.catalog) {
                    HStack(spacing: 5) {
                        PlanStepAgentIcon(agent: agent, size: 14, name: data.agentName)
                        Text(agentLine(agent))
                    }
                }
                if let addedBy = L10n.planStepAddedBy(node.step, in: tree) {
                    Label(addedBy, systemImage: PlanStepType.planner.icon)
                }
            }
            .labelStyle(PlanFactLabelStyle())
        }
        .font(.callout)
        .foregroundStyle(.secondary)
    }

    @ViewBuilder
    private func times(_ node: PlanStepTree.Node, at now: Date) -> some View {
        let times = node.times(at: now)
        let dates = [
            node.step.startedAt.map { L10n.planStepStarted(EngineTaskWire.date($0)) },
            node.step.finishedAt.map { L10n.planStepFinished(EngineTaskWire.date($0)) },
        ].compactMap(\.self).joined(separator: " · ")
        if let spent = times.spent {
            Label(L10n.planElapsed(spent), systemImage: "clock")
                .help(dates)
        } else if let skipped = node.step.skippedAt {
            Label(L10n.planStepSkippedAt(EngineTaskWire.date(skipped)), systemImage: "clock")
        }
        if let waiting = times.waiting {
            Text(L10n.planWaitingSince(duration: PlanDuration.text(waiting)))
                .foregroundStyle(node.waitsFor == .person ? AnyShapeStyle(.orange) : AnyShapeStyle(.secondary))
        }
    }

    // MARK: - Its stop

    private func answers(_ node: PlanStepTree.Node, _ stop: PlanStop, contract: PlanContract?) -> some View {
        PlanStopAnswers(stop: stop, waitsFor: node.waitsFor, contract: contract, inBar: isCompact, form: $form) {
            submit($0, to: node.step, showing: contract)
        }
    }

    /// Sends an answer or a skip and waits for the engine: what was written stays until it
    /// takes it, and nothing else is sent meanwhile.
    private func submit(_ answer: PlanStopAnswer, to step: PlanStep, showing contract: PlanContract?) {
        let stop = step.stop
        guard let send = form.begin(answer, for: stop, showing: contract) else { return }
        Task {
            do {
                switch send {
                case .answer(let text): try await actions.answerStep?(plan.id, step.id, text)
                case .skip: try await actions.skipStep?(plan.id, step.id)
                }
                form.end(stop, accepted: true)
            } catch {
                form.end(stop, accepted: false)
                failure.message = error.localizedDescription
            }
        }
    }

    // MARK: - What followed it

    /// What was done about a review that did not pass: green once it was corrected.
    private func sequelBox(_ sequel: PlanReviewSequel) -> some View {
        Label {
            Text(L10n.planReviewSequel(sequel))
        } icon: {
            Image(systemName: PlanStepType.fix.icon)
                .foregroundStyle(sequel.passed ? AnyShapeStyle(.green) : AnyShapeStyle(.secondary))
        }
        .font(.callout)
        .fixedSize(horizontal: false, vertical: true)
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8)
            .fill(sequel.passed ? Color.green.opacity(0.1) : Color.primary.opacity(0.05)))
    }

    // MARK: - What there is to read

    @ViewBuilder
    private func tabs(_ node: PlanStepTree.Node, _ state: PlanStepDetailState, _ tree: PlanStepTree) -> some View {
        let tabs = node.tabs
        let shown = tab.flatMap { tabs.contains($0) ? $0 : nil } ?? tabs[0]
        if tabs.count > 1 {
            Picker("", selection: Binding(get: { shown }, set: { tab = $0 })) {
                ForEach(tabs, id: \.self) { Text(L10n.planStepTab($0, contract: state.contract)).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
        }
        switch state {
        case .failed(let reason):
            PlanNote(L10n.planStepLoadFailed, icon: "exclamationmark.triangle.fill", tint: .secondary) {
                VStack(alignment: .leading, spacing: 8) {
                    Text(reason)
                    Button(L10n.retry, action: readAgain)
                        .controlSize(.small)
                }
            }
        case .reading:
            if data.stepDetail != nil {
                HStack(spacing: 6) {
                    ProgressView()
                        .controlSize(.small)
                    Text(L10n.loading)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
            }
        case .read(let step, let contract, _):
            content(shown, of: step, contract: contract, node, tree)
        }
    }

    @ViewBuilder
    private func content(_ tab: PlanStepTab, of step: PlanStep, contract: PlanContract?, _ node: PlanStepTree.Node,
                         _ tree: PlanStepTree) -> some View {
        switch tab {
        case .contract:
            if let contract, !contract.criteria.isEmpty {
                PlanCriteriaList(contract: contract)
            } else {
                absence(node, tab)
            }
        case .verdict:
            if let verdict = step.verdict {
                PlanVerdictView(verdict: verdict, contract: contract)
            } else {
                absence(node, tab)
            }
        case .handoff:
            if let handoff = step.handoff {
                handoffSections(handoff)
            } else {
                absence(node, tab)
            }
        case .brief:
            briefSections(step, node, tree)
        }
    }

    private func absence(_ node: PlanStepTree.Node, _ tab: PlanStepTab) -> some View {
        Text(L10n.planStepAbsence(node.absence, of: tab))
            .font(.callout)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }

    private func handoffSections(_ handoff: PlanHandoff) -> some View {
        let parts = [
            (L10n.planStepHandoffDone, "checkmark", handoff.done),
            (L10n.planStepHandoffDeviations, "arrowshape.turn.up.right", handoff.deviations),
            (L10n.planStepHandoffDoubts, "questionmark", handoff.doubts),
            (L10n.planStepHandoffNext, "chevron.right", handoff.next),
        ]
        return ForEach(parts.filter { !$0.2.isEmpty }, id: \.0) { title, icon, text in
            PlanDetailSection(title, icon: icon) {
                MarkdownDocumentView(text: text)
            }
        }
    }

    @ViewBuilder
    private func briefSections(_ step: PlanStep, _ node: PlanStepTree.Node, _ tree: PlanStepTree) -> some View {
        let (brief, deliverable) = (step.brief ?? "", step.deliverable ?? "")
        if brief.isEmpty, deliverable.isEmpty {
            absence(node, .brief)
        }
        if !brief.isEmpty {
            PlanDetailSection(L10n.planStepBrief, icon: "doc.text") {
                MarkdownDocumentView(text: brief)
            }
        }
        if !deliverable.isEmpty {
            PlanDetailSection(L10n.planStepDeliverable, icon: "checkmark") {
                MarkdownDocumentView(text: deliverable)
            }
        }
        let dependencies = step.dependsOn.compactMap { tree.node($0)?.step }.sorted { $0.number < $1.number }
        if !dependencies.isEmpty {
            Text(L10n.planDependsOn(list: dependencies.map { L10n.planStepReference($0) }.joined(separator: ", ")))
                .font(.footnote)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    // MARK: - What it spent

    @ViewBuilder
    private func spend(_ node: PlanStepTree.Node) -> some View {
        let rows = node.step.spendRows(catalog: data.catalog)
        if !rows.isEmpty || node.isAtWork {
            VStack(alignment: .leading, spacing: 6) {
                Divider()
                PlanDetailSection(L10n.planStepTook, icon: "gauge.with.dots.needle.33percent") {
                    VStack(alignment: .leading, spacing: 4) {
                        if rows.isEmpty {
                            Text(L10n.planStepSpendLater)
                                .foregroundStyle(.secondary)
                        } else {
                            PlanDataRows(rows: rows, isStacked: false)
                        }
                        if node.step.relaunched == true {
                            Text(L10n.planStepRelaunched)
                                .foregroundStyle(.secondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .font(.footnote)
                }
            }
        }
    }
}

// MARK: - A contract and a verdict

/// The criteria of a contract, each with how it is checked.
private struct PlanCriteriaList: View {
    let contract: PlanContract

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(Array(contract.criteria.enumerated()), id: \.offset) { index, criterion in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    PlanCriterionNumber(index: index)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(criterion.text)
                        if !criterion.check.isEmpty {
                            Text(L10n.planStepCriterionCheck(check: criterion.check))
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
            }
        }
        .font(.callout)
        .textSelection(.enabled)
        .fixedSize(horizontal: false, vertical: true)
    }
}

private struct PlanCriterionNumber: View {
    let index: Int

    var body: some View {
        Text("\(index + 1)")
            .monospacedDigit()
            .foregroundStyle(.secondary)
            .frame(minWidth: 18, alignment: .trailing)
    }
}

/// What a review found: whether it passed, its findings by kind, the blocking ones first, and
/// each criterion of the contract it judged, those not met first. An outdated verdict covers
/// nothing: it says so first, and what it judged follows without the colours of a pass or a failure.
private struct PlanVerdictView: View {
    let verdict: PlanStepVerdict
    let contract: PlanContract?

    private var isOutdated: Bool { verdict.outdated == true }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if isOutdated {
                PlanNote(L10n.planStepVerdictOutdatedTitle, icon: "clock.arrow.circlepath", tint: .secondary) {
                    Text(L10n.planStepVerdictOutdated)
                }
            }
            PlanStepRowText(pieces: L10n.planStepVerdictSummary(verdict)).styled
                .font(.callout.weight(.medium))
            if verdict.findings.isEmpty {
                Text(L10n.planStepNoFindings)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            ForEach(verdict.findingsByKind, id: \.kind) { group in
                let isBlocking = group.kind == .blocking && !isOutdated
                PlanDetailSection(L10n.planCounted(L10n.planFindingKind(group.kind), "\(group.texts.count)"),
                                  icon: Self.icon(group.kind), tint: isBlocking ? .red : .secondary) {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(Array(group.texts.enumerated()), id: \.offset) { _, text in
                            boxed(text, isBlocking ? Color.red.opacity(0.08) : Color.primary.opacity(0.04))
                        }
                    }
                }
            }
            if !verdict.criteria.isEmpty {
                PlanDetailSection(criteriaTitle, icon: PlanStepType.review.icon) {
                    VStack(alignment: .leading, spacing: 10) {
                        ForEach(verdict.criteriaToRead, id: \.index) { criterion($0.index, $0.judged) }
                    }
                }
            }
        }
        .textSelection(.enabled)
        .fixedSize(horizontal: false, vertical: true)
    }

    /// How many it found met; none of those of an outdated verdict count.
    private var criteriaTitle: String {
        let met = verdict.criteriaMet
        return isOutdated ? L10n.planCriteriaTitle
            : L10n.planCounted(L10n.planCriteriaTitle, L10n.threadPlanProgress(done: met.done, total: met.total))
    }

    private func boxed(_ text: String, _ fill: Color) -> some View {
        Text(text)
            .fixedSize(horizontal: false, vertical: true)
            .padding(8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: 6).fill(fill))
    }

    private func criterion(_ index: Int, _ judged: PlanCriterionVerdict) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            PlanCriterionNumber(index: index)
            Image(systemName: judged.met ? "checkmark" : "xmark")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(isOutdated ? Color.secondary : judged.met ? .green : .red)
                .accessibilityLabel(L10n.planStepCriterionMet(judged.met))
            VStack(alignment: .leading, spacing: 4) {
                // The verdict's criteria go in the contract's order.
                Text(contract?.criteria[safe: index]?.text ?? L10n.planStepCriterionNumber(number: index + 1))
                if !judged.evidence.isEmpty {
                    if judged.met {
                        Text(judged.evidence)
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    } else {
                        boxed(judged.evidence, Color.primary.opacity(0.05))
                            .font(.footnote)
                    }
                }
            }
        }
    }

    private static func icon(_ kind: PlanFindingKind) -> String {
        switch kind {
        case .blocking: "exclamationmark.octagon"
        case .preexisting: "clock.arrow.circlepath"
        case .note, .unknown: "note.text"
        }
    }
}
