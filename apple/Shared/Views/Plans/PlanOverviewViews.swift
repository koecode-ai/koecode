// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the Plan tab draws around the table of steps (`Plan+Overview.swift`): the line of facts
// of its header, the orange cards of what waits for the person, and «More plan data», folded
// under the steps.

import KoeWire
import SwiftUI

// MARK: - Facts

/// How far the plan is, its time, who works and what waits for the person, on a line that goes
/// on below when it does not fit: no figure is ever squeezed. On a phone's width the bar has a
/// line of its own.
struct PlanFactsLine: View {
    let plan: Plan
    let tree: PlanStepTree
    let isNarrow: Bool

    var body: some View {
        let pulse = tree.pulse
        // The time goes on by itself while the plan does.
        TimelineView(.periodic(from: .now, by: plan.status.holdsFolders ? 30 : 3600)) { context in
            if isNarrow {
                VStack(alignment: .leading, spacing: 8) {
                    progress(pulse)
                    PlanWrappingLine { facts(pulse, at: context.date) }
                }
            } else {
                PlanWrappingLine {
                    progress(pulse)
                    facts(pulse, at: context.date)
                }
            }
        }
        .font(.callout)
        .foregroundStyle(.secondary)
    }

    @ViewBuilder
    private func progress(_ pulse: Plan.Pulse) -> some View {
        if pulse.total > 0 {
            HStack(spacing: 8) {
                PlanProgressBar(done: pulse.done, total: pulse.total, tint: plan.statusTint)
                    .frame(maxWidth: isNarrow ? .infinity : 150)
                    .frame(width: isNarrow ? nil : 150, height: 5)
                Text(L10n.planStepsSettled(done: pulse.done, total: pulse.total))
                    .monospacedDigit()
                    .fixedSize()
            }
        }
    }

    @ViewBuilder
    private func facts(_ pulse: Plan.Pulse, at now: Date) -> some View {
        if let elapsed = plan.elapsed(at: now) {
            Label(L10n.planElapsed(elapsed), systemImage: "clock")
                .labelStyle(PlanFactLabelStyle())
                .help(L10n.planTotalElapsedHelp)
        }
        PlanPulseLabels(pulse: pulse)
        if let rounds = plan.correctionRounds(tree) {
            Label(L10n.planAllReviewed(rounds: rounds), systemImage: "checkmark.seal")
                .labelStyle(PlanFactLabelStyle())
                .foregroundStyle(.green)
        }
    }
}

/// Agents at work, with a dot that does not turn, and steps that wait for the person; nothing
/// when all is quiet. Each is a view of its own, for the line or the stack it is put in.
struct PlanPulseLabels: View {
    let pulse: Plan.Pulse

    var body: some View {
        if pulse.working > 0 {
            HStack(spacing: 5) {
                Circle()
                    .fill(.blue)
                    .frame(width: 7, height: 7)
                Text(L10n.planWorkingCount(count: pulse.working))
            }
            .accessibilityElement(children: .combine)
        }
        if pulse.waiting > 0 {
            Label(L10n.planWaitsPersonCount(count: pulse.waiting), systemImage: "pause.circle.fill")
                .labelStyle(PlanFactLabelStyle())
                .foregroundStyle(.orange)
        }
    }
}

/// A label whose icon sits close to its text, for figures that share a line.
struct PlanFactLabelStyle: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 4) {
            configuration.icon
            configuration.title
        }
    }
}

/// Views one after another that go on in a line below when the width ends. Each has the width
/// it asks for, or the whole line's when it asks for more.
struct PlanWrappingLine: Layout {
    var spacing: CGFloat = 16
    var lineSpacing: CGFloat = 6

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let lines = lines(of: subviews, within: proposal.width ?? .infinity)
        return CGSize(width: lines.map(\.width).max() ?? 0,
                      height: lines.map(\.height).reduce(0, +) + lineSpacing * CGFloat(max(lines.count - 1, 0)))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = bounds.minY
        for line in lines(of: subviews, within: bounds.width) {
            var x = bounds.minX
            for (index, size) in line.items {
                subviews[index].place(at: CGPoint(x: x, y: y + line.height / 2), anchor: .leading, proposal: ProposedViewSize(size))
                x += size.width + spacing
            }
            y += line.height + lineSpacing
        }
    }

    private struct Line {
        var items: [(index: Int, size: CGSize)] = []
        var width: CGFloat = 0
        var height: CGFloat = 0
    }

    private func lines(of subviews: Subviews, within width: CGFloat) -> [Line] {
        var lines: [Line] = []
        for index in subviews.indices {
            var size = subviews[index].sizeThatFits(.unspecified)
            if size.width > width { size = subviews[index].sizeThatFits(ProposedViewSize(width: width, height: nil)) }
            // Half a point of slack: the width offered back is the one measured, rounded.
            if let line = lines.last, line.width + spacing + size.width <= width + 0.5 {
                lines[lines.count - 1].width += spacing + size.width
            } else {
                lines.append(Line(width: size.width))
            }
            lines[lines.count - 1].items.append((index, size))
            lines[lines.count - 1].height = max(lines[lines.count - 1].height, size.height)
        }
        return lines
    }
}

// MARK: - What waits for the person

/// Something that waits for the person: what it is, what is said of it and the button that
/// opens it or does it. Orange, the one colour of what waits for them.
struct PlanWaitingCardView<Detail: View, Action: View>: View {
    let card: PlanWaitingCard
    let isNarrow: Bool
    @ViewBuilder var detail: Detail
    /// Its button, which takes the whole width on a phone's.
    @ViewBuilder var action: Action

    private var icon: String {
        switch card {
        case .stop: "pause.circle.fill"
        case .integrate: "arrow.triangle.merge"
        }
    }

    var body: some View {
        Group {
            if isNarrow {
                VStack(alignment: .leading, spacing: 8) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        symbol
                        title
                    }
                    details
                    action
                        .controlSize(.large)
                }
            } else {
                HStack(spacing: 12) {
                    symbol
                    VStack(alignment: .leading, spacing: 2) {
                        title
                        details
                    }
                    Spacer(minLength: 12)
                    action
                        .fixedSize()
                }
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 12).fill(Color.orange.opacity(0.09)))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color.orange.opacity(0.45)))
        .contentShape(RoundedRectangle(cornerRadius: 12))
    }

    private var symbol: some View {
        Image(systemName: icon)
            .font(.title3)
            .foregroundStyle(.orange)
            .accessibilityHidden(true)
    }

    private var title: some View {
        Text(L10n.planCardTitle(card))
            .font(.body.weight(.semibold))
            .fixedSize(horizontal: false, vertical: true)
    }

    private var details: some View {
        VStack(alignment: .leading, spacing: 2) { detail }
            .font(.callout)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// The card of a stopped step: the engine's words, since when it waits, and the way to it.
struct PlanStopCard: View {
    let card: PlanWaitingCard
    let node: PlanStepTree.Node
    let stop: PlanStop
    let isNarrow: Bool
    let open: () -> Void

    var body: some View {
        PlanWaitingCardView(card: card, isNarrow: isNarrow) {
            Text(EngineText.display(stop.text))
                .lineLimit(4)
            TimelineView(.periodic(from: .now, by: 30)) { context in
                if case .waiting(let time) = node.elapsed(at: context.date) {
                    Text(L10n.planWaitingSince(duration: PlanDuration.text(time)))
                        .fontWeight(.medium)
                        .foregroundStyle(.orange)
                }
            }
        } action: {
            Button(action: open) {
                Text(L10n.planCardButton(stop))
                    .frame(maxWidth: isNarrow ? .infinity : nil)
            }
            .buttonStyle(.borderedProminent)
            .tint(.orange)
        }
        // The block names where it is; the step itself, under the pointer.
        .help(L10n.planStepReference(node.step))
        .onTapGesture(perform: open)
    }
}

// MARK: - More plan data

/// The plan's branch, worktrees, agents and cost, folded: what is seldom looked for.
struct PlanMoreDataView: View {
    let rows: [PlanDatum]
    let isNarrow: Bool
    @State var isUnfolded = false

    var body: some View {
        if !rows.isEmpty {
            VStack(alignment: .leading, spacing: 10) {
                Divider()
                Button {
                    withAnimation(.easeInOut(duration: 0.15)) { isUnfolded.toggle() }
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: "chevron.right")
                            .font(.caption.weight(.semibold))
                            .rotationEffect(.degrees(isUnfolded ? 90 : 0))
                            .accessibilityHidden(true)
                        Text(L10n.planMoreData)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                if isUnfolded {
                    PlanDataRows(rows: rows, isStacked: isNarrow)
                        .padding(.leading, 18)
                }
            }
            .font(.callout)
        }
    }
}

/// Rows of a label and its value, in two columns or, stacked, each under its label.
struct PlanDataRows: View {
    let rows: [PlanDatum]
    let isStacked: Bool

    var body: some View {
        if isStacked {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(rows) { row in
                    VStack(alignment: .leading, spacing: 1) {
                        label(row).font(.footnote)
                        value(row)
                    }
                }
            }
        } else {
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: 16, verticalSpacing: 5) {
                ForEach(rows) { row in
                    GridRow {
                        label(row)
                        value(row)
                    }
                }
            }
        }
    }

    private func label(_ row: PlanDatum) -> some View {
        Text(row.label)
            .foregroundStyle(.secondary)
    }

    private func value(_ row: PlanDatum) -> some View {
        Text(row.value)
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .help(row.help ?? "")
    }
}
