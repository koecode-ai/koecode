// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Thin bar above the voice controls of a session that belongs to a project: the project, its open plans and its processes,
// visible from any tab. The session's own status bar stays as it is.

import SwiftUI

struct ProjectBarView: View {
    /// The session on screen: its processes are put in order when it comes on screen.
    let sessionId: UUID
    let name: String
    let icon: ProjectIconView
    /// Open plans, the one most in need of the user first.
    let plans: [ProjectPlanSummary]
    let processes: [ProjectProcessSummary]
    /// Opens the project's main session.
    var onOpenProject: () -> Void
    /// Opens the Plan tab on plan `number`, or as it is for nil («+N»). Nil
    /// where there is no plan view to open (the iPhone, or an iPad on a Mac
    /// that predates its Plan tab).
    var onOpenPlan: ((_ number: Int?) -> Void)?
    /// Opens (or closes, for the one already shown) the session's processes panel.
    var onOpenProcess: (UUID) -> Void
    /// Opens the session's processes panel empty, to add the first process.
    /// Nil where processes cannot be added.
    var onAddProcess: (() -> Void)?
    var onToggleProcess: (UUID) -> Void
    /// Process shown in the session's processes panel, if open.
    var shownProcessId: UUID?
    var isEnabled = true

    /// The processes on screen, in the order they came on it (`barOrder`).
    @State private var processOrder: [UUID] = []
    /// What long plan titles leave the processes: room for one and the start of the next.
    private static let minProcessesWidth: CGFloat = 120

    var body: some View {
        HStack(spacing: 14) {
            Button(action: onOpenProject) {
                HStack(spacing: 5) {
                    icon
                    Text(name)
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(.primary)
                        .lineLimit(1)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(L10n.projectOverview)

            ForEach(plans.prefix(Self.maxPlanChips), id: \.number) { plan in
                planItem(plan)
            }
            if plans.count > Self.maxPlanChips {
                morePlansItem(Array(plans.dropFirst(Self.maxPlanChips)))
            }

            // The project and its plans stay whole: the processes slide in the room left.
            SlidingRow(alignment: .trailing) {
                HStack(spacing: 8) {
                    ForEach(processes.barOrder(after: processOrder)) { process in
                        processItem(process)
                    }
                    if processes.isEmpty, let onAddProcess {
                        Button(action: onAddProcess) {
                            Label(L10n.processAdd, systemImage: "plus")
                                .labelStyle(.titleAndIcon)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(!isEnabled)
                    }
                }
            }
            .id(sessionId)
            .frame(minWidth: processes.isEmpty ? 0 : Self.minProcessesWidth)
            .layoutPriority(-1)
        }
        .onChange(of: processes.map(\.id), initial: true) {
            processOrder = processes.barOrder(after: processOrder).map(\.id)
        }
        .onChange(of: sessionId) { processOrder = processes.barOrder(after: []).map(\.id) }
        .padding(.horizontal, 12)
        // Never wider than offered: on the iPad the bar shares a VStack with
        // the session's tabs and terminal, and an overflowing bar widened the
        // whole column past the sidebar, clipping it on both sides.
        .frame(minWidth: 0, maxWidth: .infinity, minHeight: 26, maxHeight: 26, alignment: .leading)
        .clipped()
        .font(.system(size: 11))
        .foregroundStyle(.secondary)
    }

    // MARK: - Plan

    /// More open plans collapse into «+N».
    private static let maxPlanChips = 2
    private static let maxPlanTitleWidth: CGFloat = 180

    /// Attention wins over running: a plan waiting for the user must stand out
    /// from one that is merely working (green, like a running process).
    private static func planTint(_ statuses: [PlanStatus]) -> Color {
        if statuses.contains(.needsAttention) { return .orange }
        if statuses.contains(.running) { return .green }
        return .secondary
    }

    @ViewBuilder
    private func planItem(_ plan: ProjectPlanSummary) -> some View {
        let needsAttention = plan.status == .needsAttention
        let tint = Self.planTint([plan.status])
        let content = HStack(spacing: 4) {
            Image(systemName: needsAttention ? "exclamationmark.circle.fill" : "point.3.connected.trianglepath.dotted")
                .foregroundStyle(tint)
            // The title truncates on its own so the status always shows, and
            // is capped so a long one cannot crowd out the rest of the bar.
            if !plan.title.isEmpty {
                // Capped, never stretched: a flexible frame would grow a short title to the cap.
                WidthCap(maxWidth: Self.maxPlanTitleWidth) {
                    Text(plan.title)
                        .foregroundStyle(tint)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                .layoutPriority(-1)
                Text(verbatim: "·")
                    .foregroundStyle(.tertiary)
            }
            Text(L10n.planStatus(plan.status))
                .foregroundStyle(tint)
                .lineLimit(1)
            if plan.total > 0 {
                Text("\(plan.done)/\(plan.total)")
                    .monospacedDigit()
            }
        }
        .contentShape(Rectangle())

        if let onOpenPlan {
            Button { onOpenPlan(plan.number) } label: { content }
                .buttonStyle(.plain)
                .help(plan.title.isEmpty ? L10n.planShowPlan : plan.title)
        } else {
            content
        }
    }

    @ViewBuilder
    private func morePlansItem(_ hidden: [ProjectPlanSummary]) -> some View {
        let content = Text(L10n.planChipsMore(count: hidden.count))
            .monospacedDigit()
            .foregroundStyle(Self.planTint(hidden.map(\.status)))
            .contentShape(Rectangle())
        let help = L10n.planChipsMoreHelp(plans: hidden.map { L10n.planChip($0.title, L10n.planStatus($0.status)) }.joined(separator: ", "))

        if let onOpenPlan {
            Button { onOpenPlan(nil) } label: { content }
                .buttonStyle(.plain)
                .help(help)
        } else {
            content
                .help(help)
        }
    }

    // MARK: - Processes

    private func processItem(_ process: ProjectProcessSummary) -> some View {
        let isShown = process.id == shownProcessId
        return HStack(spacing: 4) {
            Button {
                onOpenProcess(process.id)
            } label: {
                HStack(spacing: 5) {
                    Circle()
                        .fill(ProjectProcessStateStyle.color(process.state))
                        .frame(width: 7, height: 7)
                    Text(process.name)
                        .fontWeight(isShown ? .semibold : .regular)
                        .foregroundStyle(process.state.isFailure ? Color.red : (process.state.isAlive || isShown ? Color.primary : Color.secondary))
                        .lineLimit(1)
                }
                .padding(.horizontal, 5)
                .padding(.vertical, 2)
                .background(RoundedRectangle(cornerRadius: 4).fill(isShown ? Color.primary.opacity(0.09) : Color.clear))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(L10n.processState(process.state))

            Button {
                onToggleProcess(process.id)
            } label: {
                Image(systemName: process.state.isAlive ? "stop.fill" : "play.fill")
                    .font(.system(size: 8))
                    .frame(width: 16, height: 16)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(process.state == .stopping || !isEnabled)
            .help(process.state.isAlive ? L10n.processStop : L10n.processStart)
        }
    }
}
