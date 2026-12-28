// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Plan tab's table of steps: one row per step, each under the one that holds it. A block folds over its steps,
// with how many of them are done; a step shows who did it, where it is and how long it took, and
// opens its detail. What each row is and says is the model's (`PlanStepTree`, `PlanStepFolding`,
// `PlanStepRowText`), common to every app; here it is only drawn, in one of three layouts by the
// width the table has (`PlanStepTableLayout`). Nothing but the row of a step an agent works on
// has an activity indicator, and nothing but what waits for the person is orange.

import KoeWire
import SwiftUI

/// How the table lays its rows out, by its own width and not by the device: the Mac with a
/// step's detail open has less room than an iPad.
enum PlanStepTableLayout: Equatable {
    /// Every column.
    case wide
    /// The type, the agent and the model on a second line under the title.
    case medium
    /// No columns: the state before the title, and what it says on a line of its own.
    case narrow

    init(width: CGFloat) {
        self = width >= 864 ? .wide : width >= 560 ? .medium : .narrow
    }
}

struct PlanStepTable: View {
    /// The plan's steps (`Plan.stepTree`), which whoever shows the plan builds once.
    let tree: PlanStepTree
    /// The step its detail shows, whose row stands out.
    var selected: String?
    let catalog: EngineAgentCatalogList
    var onOpen: (String) -> Void

    /// Which blocks are unfolded. Kept while the plan is on screen.
    @State private var folding = PlanStepFolding()
    /// The table's width; nil before it is measured.
    @State private var width: CGFloat?
    @State private var measured = PlanStepWidths()
    @Environment(\.planBoardIsCompact) private var isCompact

    private var layout: PlanStepTableLayout {
        width.map { PlanStepTableLayout(width: $0) } ?? (isCompact ? .narrow : .wide)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            heading
            // The times of what is in course and of what waits go on by themselves.
            TimelineView(.periodic(from: .now, by: 30)) { context in
                rows(at: context.date)
            }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .onChange(of: selected, initial: true) {
            if let selected { folding.reveal(selected, in: tree) }
        }
        #if DEBUG
        .onAppear {
            // `-KoeScreenshotPlanUnfold <id>`, or the same default set by the Mac's captures: the
            // blocks that step is in, unfolded with no detail open.
            if let step = UserDefaults.standard.string(forKey: "KoeScreenshotPlanUnfold") { folding.reveal(step, in: tree) }
        }
        #endif
    }

    private var heading: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(L10n.planStepsTitle)
                .font(.headline)
            Text(L10n.planStepsSize(tree))
                .font(.callout)
                .foregroundStyle(.secondary)
            Spacer(minLength: 8)
            if tree.size.blocks > 0 {
                let allUnfolded = folding.isAllUnfolded(tree)
                Button(allUnfolded ? L10n.planStepsFoldAll : L10n.planStepsUnfoldAll) {
                    withAnimation(.easeInOut(duration: 0.15)) {
                        if allUnfolded { folding.foldAll(tree) } else { folding.unfoldAll(tree) }
                    }
                }
                .font(.callout)
                .buttonStyle(.borderless)
                .foregroundStyle(Color.accentColor)
            }
        }
        .lineLimit(1)
    }

    private func rows(at now: Date) -> some View {
        let layout = layout
        let widths = measured.fitting(width, layout: layout)
        return VStack(spacing: 0) {
            if layout != .narrow {
                PlanStepColumnTitles(layout: layout, widths: widths)
            }
            ForEach(Array(folding.rows(of: tree).enumerated()), id: \.element.id) { index, node in
                if index > 0 || layout != .narrow {
                    Divider()
                }
                PlanStepRow(
                    node: node, layout: layout, widths: widths, now: now, catalog: catalog, isUnfolded: folding.isUnfolded(node),
                    isSelected: node.id.lowercased() == selected?.lowercased(),
                    sayWorktrees: node.rowClass == .parallel && tree.worksInWorktrees(node),
                    toggle: { withAnimation(.easeInOut(duration: 0.15)) { folding.toggle(node) } },
                    open: { onOpen(node.id) })
            }
        }
        .onPreferenceChange(PlanStepWidths.self) { measured = $0 }
        .modifier(PlanBoardFrame())
    }
}

/// The table's measures.
private enum PlanStepColumn {
    static let inset: CGFloat = 12
    static let spacing: CGFloat = 10
    static let disclosure: CGFloat = 14
    static let number: CGFloat = 30
    static let type: CGFloat = 92
    static let agent: CGFloat = 46
    /// How far a step sits to the right of the one that holds it.
    static let indent: CGFloat = 16
    /// The state's icon.
    static let icon: CGFloat = 18

    /// Fits «lleva 12 h 54 min», in the letter of each platform.
    static func time(_ layout: PlanStepTableLayout) -> CGFloat {
        #if os(macOS)
        layout == .wide ? 104 : 96
        #else
        132
        #endif
    }
}

/// Intrinsic widths of the visible cells, including the heading. Recomputed when rows fold or their labels change.
struct PlanStepWidths: PreferenceKey, Equatable {
    var model: CGFloat = 0
    var status: CGFloat = 0

    static let defaultValue = PlanStepWidths()

    // Let the status lay out at its intrinsic width on the first pass.
    // A zero frame can suppress the measurement on iPad.
    var statusFrame: CGFloat? { status > 0 ? status : nil }

    static func reduce(value: inout PlanStepWidths, nextValue: () -> PlanStepWidths) {
        let next = nextValue()
        value.model = max(value.model, next.model)
        value.status = max(value.status, next.status)
    }

    /// The status keeps its full label. The title flexes before the model has to truncate.
    func fitting(_ width: CGFloat?, layout: PlanStepTableLayout) -> Self {
        guard let width, layout != .narrow else { return self }
        let wide = layout == .wide
        let fixed = PlanStepColumn.inset * 2 + PlanStepColumn.disclosure + PlanStepColumn.number
            + PlanStepColumn.time(layout) + PlanStepColumn.spacing * (wide ? 7 : 4)
            + (wide ? PlanStepColumn.type + PlanStepColumn.agent : 0)
        let available = max(0, width - fixed)
        return Self(model: wide ? min(model, max(0, available - status)) : 0, status: min(status, available))
    }
}

/// Measure the cell at its ideal size independently of its current frame, so it can also shrink
/// after folding a block. This includes the actual font, icons and progress bars.
private struct PlanStepCell: ViewModifier {
    let widths: PlanStepWidths
    let column: WritableKeyPath<PlanStepWidths, CGFloat>

    func body(content: Content) -> some View {
        content
            .background {
                content.fixedSize().hidden().background {
                    GeometryReader { proxy in
                        Color.clear.preference(key: PlanStepWidths.self, value: measurement(proxy.size.width))
                    }
                }
            }
            .frame(width: column == \.status ? widths.statusFrame : widths.model, alignment: .leading)
    }

    private func measurement(_ width: CGFloat) -> PlanStepWidths {
        var result = PlanStepWidths()
        result[keyPath: column] = width.rounded(.up)
        return result
    }
}

private struct PlanStepColumnTitles: View {
    let layout: PlanStepTableLayout
    let widths: PlanStepWidths

    var body: some View {
        HStack(spacing: PlanStepColumn.spacing) {
            Color.clear.frame(width: PlanStepColumn.disclosure, height: 1)
            Text("#").frame(width: PlanStepColumn.number, alignment: .trailing)
            Text(L10n.planColumnStep).frame(maxWidth: .infinity, alignment: .leading)
            if layout == .wide {
                Text(L10n.planColumnType).frame(width: PlanStepColumn.type, alignment: .leading)
                Text(L10n.agent).frame(width: PlanStepColumn.agent, alignment: .leading)
                Text(L10n.usageModel).modifier(PlanStepCell(widths: widths, column: \.model))
            }
            Text(L10n.status).modifier(PlanStepCell(widths: widths, column: \.status))
            Text(L10n.planColumnTime).frame(width: PlanStepColumn.time(layout), alignment: .trailing)
        }
        .font(.caption.weight(.medium))
        .foregroundStyle(.secondary)
        .lineLimit(1)
        .padding(.horizontal, PlanStepColumn.inset)
        .padding(.vertical, 7)
        .accessibilityHidden(true)
    }
}

/// A step's row, in the layout the table has room for.
private struct PlanStepRow: View {
    let node: PlanStepTree.Node
    let layout: PlanStepTableLayout
    let widths: PlanStepWidths
    let now: Date
    let catalog: EngineAgentCatalogList
    let isUnfolded: Bool
    let isSelected: Bool
    let sayWorktrees: Bool
    let toggle: () -> Void
    let open: () -> Void

    @State private var hovering = false

    private var step: PlanStep { node.step }
    private var isBlock: Bool { node.rowClass == .block }
    private var isParallel: Bool { node.rowClass == .parallel }
    private var waitsForPerson: Bool { node.waitsFor == .person }

    /// Deeper steps stop moving right on a phone, so a title keeps its room.
    private var indent: CGFloat {
        layout == .narrow ? CGFloat(min(node.depth, 3)) * 14 : CGFloat(node.depth) * PlanStepColumn.indent
    }

    /// A step opens its detail. A block folds, and a parallel step is a label; either opens when
    /// it has a stop of its own to answer, and by its menu always.
    private var tap: (() -> Void)? {
        guard isBlock || isParallel, step.stop == nil else { return open }
        return isBlock ? toggle : nil
    }

    var body: some View {
        Group {
            if layout == .narrow {
                narrow
            } else {
                columns
            }
        }
        .background(background)
        .contentShape(Rectangle())
        .onHover { hovering = $0 && tap != nil }
        .onTapGesture { tap?() }
        .contextMenu {
            if isBlock || isParallel {
                Button(L10n.planStepOpen, action: open)
            }
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(tap == nil ? [] : .isButton)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
        .accessibilityActions {
            if isBlock { Button(isUnfolded ? L10n.planBlockFold : L10n.planBlockUnfold, action: toggle) }
            if isBlock || isParallel { Button(L10n.planStepOpen, action: open) }
        }
    }

    @ViewBuilder
    private var background: some View {
        ZStack {
            if isSelected {
                // Over the orange too, which the state and the time of what waits still have.
                Color.accentColor.opacity(0.16)
                Rectangle().strokeBorder(Color.accentColor, lineWidth: 1.5)
            } else if waitsForPerson {
                Color.orange.opacity(0.11)
            } else if isBlock {
                Color.primary.opacity(0.035)
            }
            if hovering, !isSelected { Color.primary.opacity(0.04) }
        }
    }

    // MARK: With columns

    private var columns: some View {
        HStack(spacing: PlanStepColumn.spacing) {
            disclosure
                .frame(width: PlanStepColumn.disclosure)
            Text(isParallel ? "" : "\(step.number)")
                .font(.caption.monospacedDigit())
                .foregroundStyle(.tertiary)
                .frame(width: PlanStepColumn.number, alignment: .trailing)
            VStack(alignment: .leading, spacing: 1) {
                HStack(spacing: 8) {
                    title
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .help(step.shownTitle)
                    unreviewedBadge
                }
                if layout == .medium, !isBlock, !isParallel {
                    PlanStepKindLine(node: node, catalog: catalog)
                }
            }
            .padding(.leading, indent)
            .frame(maxWidth: .infinity, alignment: .leading)
            // A parallel step is a label: its line has the room of the columns it says nothing in.
            if layout == .wide, !isParallel {
                Text(L10n.planStepType(node.type))
                    .foregroundStyle(.secondary)
                    .frame(width: PlanStepColumn.type, alignment: .leading)
                let agent = PlanStepAgent(node, catalog: catalog)
                // In a stack, as the time below: an empty cell keeps its column's width.
                HStack(spacing: 0) { PlanStepAgentIcon(agent: agent, size: 16, name: catalog.displayName(catalogID:)) }
                    .frame(width: PlanStepColumn.agent, alignment: .leading)
                HStack(spacing: 0) {
                    if let agent { PlanStepModelText(agent: agent) }
                }
                .modifier(PlanStepCell(widths: widths, column: \.model))
            }
            if !isParallel || step.stop != nil {
                HStack(spacing: 6) {
                    if !isBlock {
                        PlanStepStateIcon(node: node, size: 14)
                            .frame(width: PlanStepColumn.icon)
                    }
                    state(barWidth: layout == .wide ? 56 : 36)
                        .lineLimit(1)
                }
                .modifier(PlanStepCell(widths: widths, column: \.status))
            }
            HStack(spacing: 0) { time }
                .frame(width: PlanStepColumn.time(layout), alignment: .trailing)
        }
        .font(.callout)
        .lineLimit(1)
        .padding(.horizontal, PlanStepColumn.inset)
        .padding(.vertical, 6)
        .frame(minHeight: isBlock ? 34 : 30)
    }

    // MARK: On a phone's width

    private var narrow: some View {
        HStack(alignment: .top, spacing: 10) {
            Group {
                if isBlock || isParallel {
                    disclosure
                } else {
                    PlanStepStateIcon(node: node, size: 17)
                }
            }
            .frame(width: 20, height: 20)
            VStack(alignment: .leading, spacing: 3) {
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    title
                        .lineLimit(2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    time
                        .font(.footnote)
                        .fixedSize()
                }
                if !isBlock, !isParallel {
                    PlanStepKindLine(node: node, catalog: catalog)
                }
                if let text = node.rowText, !text.repeatsIcon, !text.pieces.isEmpty {
                    state(barWidth: 36)
                        .font(.footnote)
                }
                unreviewedBadge
            }
        }
        .padding(.leading, 14 + indent)
        .padding(.trailing, 14)
        .padding(.vertical, 9)
    }

    // MARK: Pieces

    @ViewBuilder
    private var disclosure: some View {
        if isBlock {
            PlanRowChevron(expanded: isUnfolded, toggle: toggle)
        } else if isParallel {
            Image(systemName: "rectangle.split.3x1")
                .font(.caption)
                .foregroundStyle(.secondary)
                .accessibilityHidden(true)
        } else {
            Color.clear.frame(height: 1)
        }
    }

    private var title: Text {
        if isParallel {
            let name = Text([L10n.planStepTypeParallel, step.shownTitle].joined(separator: " · ")).fontWeight(.semibold)
            return (sayWorktrees ? Text("\(name)\(Text(" · " + L10n.planParallelWorktrees))") : name).foregroundStyle(.secondary)
        }
        let name = Text(step.shownTitle)
            .fontWeight(isBlock ? .semibold : .regular)
            .foregroundStyle(node.state == .pending ? .secondary : .primary)
        return layout == .narrow ? Text("\(Text("#\(step.number)").foregroundStyle(.tertiary)) \(name)") : name
    }

    private func state(barWidth: CGFloat) -> some View {
        HStack(spacing: 8) {
            if isBlock, let progress = node.progress, progress.total > 0 {
                PlanProgressBar(done: progress.done, total: progress.total, tint: barTint)
                    .frame(width: barWidth, height: 4)
            }
            // Koe's own stop in a block, which has no icon of its own.
            if isBlock, node.waitsFor == .koe { PlanKoeIcon(size: 14) }
            if let text = node.rowText {
                text.styled
                    .foregroundStyle(.secondary)
                    .truncationMode(.tail)
                    .help(text.text)
            }
        }
    }

    private var barTint: Color {
        switch node.state {
        case .done: .green
        case .stopped where waitsForPerson: .orange
        case .underway, .working: .blue
        default: .secondary
        }
    }

    @ViewBuilder
    private var time: some View {
        if let elapsed = node.elapsed(at: now) {
            Text(L10n.planStepElapsed(elapsed))
                .font(layout == .narrow ? .footnote : .callout)
                .monospacedDigit()
                .foregroundStyle(isWaiting(elapsed) ? Color.orange : .secondary)
                .lineLimit(1)
        }
    }

    private func isWaiting(_ elapsed: PlanElapsed) -> Bool {
        if case .waiting = elapsed { return waitsForPerson }
        return false
    }

    @ViewBuilder
    private var unreviewedBadge: some View {
        if node.unreviewed {
            // The capsule is taller than the row's text: it may not make its row taller than
            // the others.
            PlanBadge(text: L10n.planUnreviewed, tint: .orange)
                .lineLimit(1)
                .fixedSize()
                .padding(.vertical, -2)
                .help(L10n.planUnreviewedHelp)
        }
    }
}

/// «Revisión · [icon] Opus 5.5»: what the columns say in the layouts without them.
private struct PlanStepKindLine: View {
    let node: PlanStepTree.Node
    let catalog: EngineAgentCatalogList

    var body: some View {
        let agent = PlanStepAgent(node, catalog: catalog)
        HStack(spacing: 4) {
            Text(L10n.planStepType(node.type))
                .foregroundStyle(.secondary)
            if let agent {
                Text("·")
                    .foregroundStyle(.secondary)
                PlanStepAgentIcon(agent: agent, size: 13, name: catalog.displayName(catalogID:))
                PlanStepModelText(agent: agent)
            }
        }
        .font(.footnote)
        .lineLimit(1)
    }
}

/// A step's model, in gray while no agent has said it, as the title of a step to come, when it is
/// «Planned» under the pointer and for who hears it.
struct PlanStepModelText: View {
    let agent: PlanStepAgent

    var body: some View {
        if let model = agent.shownModel {
            let said = agent.modelIsPlanned ? L10n.planStepPlanned(what: model) : model
            Text(model)
                .foregroundStyle(agent.modelIsPlanned ? .secondary : .primary)
                .help(said)
                .accessibilityLabel(said)
        }
    }
}

/// The icon of the agent that did a step, named under the pointer, with how many when there
/// were several; faint for the one that is to do it.
struct PlanStepAgentIcon: View {
    let agent: PlanStepAgent?
    let size: CGFloat
    let name: (String) -> String

    var body: some View {
        if let agent, let id = agent.id {
            let named = agent.isPlanned ? L10n.planStepPlanned(what: name(id)) : name(id)
            let said = [named] + (agent.launched > 1 ? [L10n.planSpendAgents(count: agent.launched)] : [])
            HStack(spacing: 3) {
                AgentIconView(icon: AgentIcon(catalogID: id), size: size)
                    .opacity(agent.isPlanned ? 0.45 : 1)
                if agent.launched > 1 {
                    Text("×\(agent.launched)")
                        .font(.caption.weight(.medium))
                        .foregroundStyle(.secondary)
                }
            }
            .help(said.joined(separator: " · "))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(said.joined(separator: ", "))
        }
    }
}

/// Where a step is, as its icon. The activity indicator is the row's of a step an agent works
/// on, and the tab has no other that turns by itself.
struct PlanStepStateIcon: View {
    let node: PlanStepTree.Node
    var size: CGFloat = 14

    var body: some View {
        Group {
            if node.waitsFor == .koe {
                PlanKoeIcon(size: size)
            } else if node.isAtWork {
                ProgressView()
                    #if os(macOS)
                    .progressViewStyle(PlanWorkingStyle(size: size))
                    #else
                    .progressViewStyle(.circular)
                    .controlSize(.mini)
                    .tint(.blue)
                    #endif
            } else {
                Image(systemName: symbol)
                    .font(.system(size: size))
                    .foregroundStyle(style)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(L10n.planStepState(node.state, reason: node.step.readyReason))
    }

    /// A split step is at work in its pieces: until it is done its icon says only that it is not.
    private var isOpenSplit: Bool { node.rowClass == .split && node.waitsFor == nil && !node.step.isSettled }

    private var symbol: String {
        if isOpenSplit { return "circle" }
        switch node.state {
        case .done: return "checkmark.circle.fill"
        case .stopped, .paused: return "pause.circle.fill"
        case .ready: return "circle.dotted"
        case .skipped: return "forward.end.circle"
        case .pending, .working, .underway, .other: return "circle"
        }
    }

    private var style: AnyShapeStyle {
        if isOpenSplit { return AnyShapeStyle(.tertiary) }
        switch node.state {
        case .done: return AnyShapeStyle(.green)
        case .stopped where node.waitsFor == .person: return AnyShapeStyle(.orange)
        case .stopped, .paused, .ready: return AnyShapeStyle(.secondary)
        case .pending, .skipped, .working, .underway, .other: return AnyShapeStyle(.tertiary)
        }
    }
}

#if os(macOS)
/// The Mac's circular indicator takes no tint: the same one as a symbol, which does.
private struct PlanWorkingStyle: ProgressViewStyle {
    let size: CGFloat

    func makeBody(configuration: Configuration) -> some View {
        Image(systemName: "progress.indicator")
            .font(.system(size: size))
            .foregroundStyle(.blue)
            .symbolEffect(.variableColor.iterative, options: .repeat(.continuous))
    }
}
#endif

/// Koe, who answers a stop of a plan of its own: always the pixel fox.
struct PlanKoeIcon: View {
    let size: CGFloat

    var body: some View {
        KoePixelView(fitting: size, paws: false)
            .still()
            .accessibilityHidden(true)
    }
}

/// How far something is, as a thin bar of its own width.
struct PlanProgressBar: View {
    let done: Int
    let total: Int
    let tint: Color

    var body: some View {
        GeometryReader { proxy in
            ZStack(alignment: .leading) {
                Capsule().fill(Color.primary.opacity(0.12))
                Capsule()
                    .fill(tint)
                    .frame(width: total > 0 ? proxy.size.width * CGFloat(done) / CGFloat(total) : 0)
            }
        }
        .accessibilityHidden(true)
    }
}

extension PlanStepRowText {
    /// The pieces in a line, each in its colour; the plain ones take the style of where they are.
    var styled: Text {
        pieces.enumerated().reduce(Text("")) { line, item in
            let text = Text(item.element.text)
            let piece = switch item.element.tone {
            case .plain: text
            case .good: text.foregroundStyle(.green)
            case .bad: text.foregroundStyle(.red)
            case .waiting: text.foregroundStyle(.orange)
            }
            return item.offset == 0 ? piece : Text("\(line) · \(piece)")
        }
    }
}
