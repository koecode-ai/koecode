// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The decision history, «Lo que hizo Koe», shared by the Mac and the iPhone: what Koe sent on its own and why,
// what the user answered and where, who closed each inbox item, and Koe's
// mode changes with the user's words. By day, filterable by project, with
// what to look at first marked. Each item opens to its detail and its
// actions: go to the session, tell Koe you disagree. Old entries written
// under rules read like the rest, without the rule.

import SwiftUI

public struct AutonomyLogView: View {
    let items: [AutonomyLogItem]
    let hasMore: Bool
    let isLoading: Bool
    let error: String?
    let onLoadMore: () -> Void
    let onGoToSession: ((UUID) -> Void)?
    let onDisagree: (AutonomyLogItem, String) -> Void

    @State private var projectFilter: UUID?
    @State private var expanded: Set<String> = []
    @State private var disagreeing: AutonomyLogItem?
    @State private var comment = ""

    public init(
        items: [AutonomyLogItem],
        hasMore: Bool,
        isLoading: Bool,
        error: String?,
        onLoadMore: @escaping () -> Void,
        onGoToSession: ((UUID) -> Void)?,
        onDisagree: @escaping (AutonomyLogItem, String) -> Void
    ) {
        self.items = items
        self.hasMore = hasMore
        self.isLoading = isLoading
        self.error = error
        self.onLoadMore = onLoadMore
        self.onGoToSession = onGoToSession
        self.onDisagree = onDisagree
    }

    private var projects: [(id: UUID, name: String)] {
        var seen = Set<UUID>()
        return items.compactMap { item in
            guard let id = item.projectId, let name = item.projectName, seen.insert(id).inserted else { return nil }
            return (id, name)
        }
        .sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }

    private var shown: [AutonomyLogItem] {
        guard let projectFilter else { return items }
        return items.filter { $0.projectId == projectFilter }
    }

    private var days: [(day: Date, items: [AutonomyLogItem])] {
        let calendar = Calendar.current
        var result: [(Date, [AutonomyLogItem])] = []
        for item in shown {
            let day = calendar.startOfDay(for: item.at)
            if let last = result.last, last.0 == day {
                result[result.count - 1].1.append(item)
            } else {
                result.append((day, [item]))
            }
        }
        return result
    }

    public var body: some View {
        List {
            if projects.count > 1 {
                Picker(L10n.autonomyLogProject, selection: $projectFilter) {
                    Text(L10n.autonomyLogAllProjects).tag(UUID?.none)
                    ForEach(projects, id: \.id) { project in
                        Text(project.name).tag(UUID?.some(project.id))
                    }
                }
            }
            if let error {
                Label(error, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.orange)
            }
            if shown.isEmpty, !isLoading, error == nil {
                Text(L10n.autonomyLogEmpty)
                    .foregroundStyle(.secondary)
            }
            ForEach(days, id: \.day) { day in
                Section {
                    ForEach(day.items) { item in
                        row(item)
                    }
                } header: {
                    Text(day.day, format: .dateTime.weekday(.wide).day().month(.wide))
                }
            }
            if isLoading {
                HStack {
                    Spacer()
                    ProgressView()
                    Spacer()
                }
            } else if hasMore {
                Button(L10n.autonomyLogLoadMore, action: onLoadMore)
            }
        }
        .alert(L10n.autonomyLogDisagreeTitle, isPresented: Binding(
            get: { disagreeing != nil },
            set: { if !$0 { disagreeing = nil } }
        )) {
            TextField(L10n.autonomyLogDisagreePlaceholder, text: $comment)
            Button(L10n.autonomyLogDisagreeSend) {
                if let item = disagreeing {
                    onDisagree(item, comment)
                }
                comment = ""
            }
            Button(L10n.cancel, role: .cancel) {
                comment = ""
            }
        } message: {
            Text(L10n.autonomyLogDisagreeMessage)
        }
    }

    private func row(_ item: AutonomyLogItem) -> some View {
        let isOpen = expanded.contains(item.id)
        return VStack(alignment: .leading, spacing: 6) {
            Button {
                if isOpen { expanded.remove(item.id) } else { expanded.insert(item.id) }
            } label: {
                HStack(alignment: .top, spacing: 8) {
                    Image(systemName: Self.icon(item))
                        .foregroundStyle(item.outcome == .imitation ? Color.red : Color.secondary)
                        .frame(width: 20)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(Self.title(item))
                            .fontWeight(item.needsLook ? .semibold : .regular)
                            .multilineTextAlignment(.leading)
                        HStack(spacing: 4) {
                            if item.needsLook {
                                Text(L10n.autonomyLogLook)
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(.orange)
                            }
                            Text(Self.origin(item))
                                .font(.caption2)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                    }
                    Spacer(minLength: 4)
                    Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                        .font(.caption)
                        .foregroundStyle(.tertiary)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if isOpen {
                detail(item)
                    .padding(.leading, 28)
            }
        }
        .padding(.vertical, 2)
    }

    @ViewBuilder
    private func detail(_ item: AutonomyLogItem) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if let outcome = Self.outcomeText(item) {
                Text(outcome)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            if item.kind == .delegation, let text = item.text, !text.isEmpty {
                Text(text)
                    .font(.callout)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let reason = item.reason, !reason.isEmpty {
                Text(L10n.autonomyLogReason(reason: reason))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let answer = item.answer, !answer.isEmpty {
                Text(L10n.autonomyLogAnswer(answer: answer))
                    .font(.caption)
            }
            if let closure = Self.closure(item) {
                Text(closure)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            if item.kind == .projectContext {
                ProjectContextChangeView(before: item.contextBefore ?? "", after: item.contextAfter ?? "")
            }
            if let sessions = item.wakeSessions, !sessions.isEmpty {
                Text(sessions.joined(separator: ", "))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            actions(item)
        }
    }

    private func actions(_ item: AutonomyLogItem) -> some View {
        HStack(spacing: 12) {
            if let sessionId = item.sessionId, let onGoToSession {
                Button(L10n.autonomyLogGoToSession) { onGoToSession(sessionId) }
            }
            if Self.offersDisagree(item) {
                Button(L10n.autonomyLogDisagree) { disagreeing = item }
            }
        }
        .font(.caption)
        .buttonStyle(.borderless)
    }

    // MARK: - Wording

    static func icon(_ item: AutonomyLogItem) -> String {
        if item.outcome == .imitation { return "exclamationmark.shield" }
        switch item.kind {
        case .wake: return "alarm"
        case .decision: return "questionmark.bubble"
        case .delegation: return "arrowshape.turn.up.right"
        case .action: return SessionTab.plan.icon
        case .pause: return item.paused == true ? "pause.circle" : "play.circle"
        case .projectContext: return "doc.text"
        }
    }

    static func title(_ item: AutonomyLogItem) -> String {
        let session = item.sessionName ?? L10n.peerMessageUnknownSession
        let text = item.text ?? ""
        switch item.kind {
        case .wake:
            return L10n.autonomyLogWake(count: item.wakeEventCount ?? 0)
        case .decision:
            switch item.decisionStatus {
            case .answered?: return L10n.autonomyLogDecisionAnswered(title: text)
            case .withdrawn?: return L10n.autonomyLogDecisionWithdrawn(title: text)
            case .resolved?: return L10n.autonomyLogDecisionResolved(title: text)
            case .open?, nil: return L10n.autonomyLogDecisionPosted(title: text)
            }
        case .delegation:
            switch item.outcome {
            case .imitation?: return L10n.autonomyLogImitation(session: session)
            case .refused?: return L10n.autonomyLogDelegationRefused(session: session)
            default: return L10n.autonomyLogDelegation(session: session)
            }
        case .action:
            let done = item.outcome == .done
            // Only an old entry's rule tells a started plan from an integrated one.
            if item.startsNextInSeries {
                return done ? L10n.autonomyLogPlanStarted(plan: text) : L10n.autonomyLogPlanStartRefused(plan: text)
            }
            return done ? L10n.autonomyLogPlanIntegrated(plan: text) : L10n.autonomyLogPlanIntegrateRefused(plan: text)
        case .pause:
            return item.paused == true ? L10n.autonomyLogPaused : L10n.autonomyLogResumed
        case .projectContext:
            return L10n.autonomyLogProjectContext(session: session, project: item.projectName ?? L10n.autonomyLogUnknownProject)
        }
    }

    private static func origin(_ item: AutonomyLogItem) -> String {
        let time = item.at.formatted(date: .omitted, time: .shortened)
        // A delegation's title already names the session.
        let place = [item.projectName, item.kind == .delegation ? nil : item.sessionName]
            .compactMap { $0 }
            .reduce(into: [String]()) { names, name in
                if !names.contains(where: { $0.caseInsensitiveCompare(name) == .orderedSame }) { names.append(name) }
            }
        return (place + [time]).joined(separator: " · ")
    }

    static func outcomeText(_ item: AutonomyLogItem) -> String? {
        guard item.kind == .delegation || item.kind == .action else { return nil }
        switch item.outcome {
        case .queued?: return L10n.autonomyLogOutcomeQueued
        case .sent?: return L10n.autonomyLogOutcomeSent
        case .verified?: return L10n.autonomyLogOutcomeVerified
        case .expired?: return L10n.autonomyLogOutcomeExpired
        case .refused?: return L10n.autonomyLogOutcomeRefused
        case .imitation?: return L10n.autonomyLogOutcomeImitation
        case .discarded?: return L10n.autonomyLogOutcomeDiscarded
        case .done?, nil: return nil
        }
    }

    /// Where and when the user answered, or who else closed the item.
    static func closure(_ item: AutonomyLogItem) -> String? {
        guard item.kind == .decision else { return nil }
        if item.decisionStatus == .answered, let device = item.answerDevice, !device.isEmpty {
            return L10n.autonomyLogAnsweredOn(device: device, time: item.at.formatted(date: .omitted, time: .shortened))
        }
        guard let closer = item.closedBy else { return nil }
        switch closer.kind {
        case .user:
            return closer.name.map(L10n.autonomyLogClosedByUser) ?? L10n.autonomyLogClosedByYou
        case .koe:
            return L10n.autonomyLogClosedByKoe
        case .session:
            return L10n.autonomyLogClosedBySession(session: closer.name ?? L10n.peerMessageUnknownSession)
        case .event:
            return L10n.autonomyLogClosedByEvent
        case .other:
            return nil
        }
    }

    /// «No estaba de acuerdo» is for what Koe did: not for the old pause.
    static func offersDisagree(_ item: AutonomyLogItem) -> Bool {
        item.kind != .pause
    }
}

/// What a project's main session changed in the project's context: the changed lines, with
/// a little of what is around them, and each whole text a click away.
struct ProjectContextChangeView: View {
    let before: String
    let after: String

    @State private var showingWhole = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let lines = LineDiff.lines(from: before, to: after) {
                VStack(alignment: .leading, spacing: 1) {
                    ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                        lineView(line)
                    }
                }
                .font(.caption.monospaced())
                .textSelection(.enabled)
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(RoundedRectangle(cornerRadius: 6).fill(Color.primary.opacity(0.04)))
            }
            DisclosureGroup(isExpanded: $showingWhole) {
                VStack(alignment: .leading, spacing: 8) {
                    whole(L10n.autonomyLogContextBefore, before)
                    whole(L10n.autonomyLogContextAfter, after)
                }
                .padding(.top, 4)
            } label: {
                Text("\(L10n.autonomyLogContextBefore) · \(L10n.autonomyLogContextAfter)")
                    .font(.caption)
            }
        }
    }

    @ViewBuilder
    private func lineView(_ line: LineDiff.Line) -> some View {
        switch line.kind {
        case .same:
            Text("  " + line.text).foregroundStyle(.secondary)
        case .removed:
            Text("− " + line.text).foregroundStyle(.red)
        case .added:
            Text("+ " + line.text).foregroundStyle(.green)
        case .folded(let count):
            Text(L10n.autonomyLogContextFolded(count: count)).foregroundStyle(.tertiary).italic()
        }
    }

    private func whole(_ title: String, _ text: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.caption.weight(.semibold))
                .foregroundStyle(.secondary)
            Text(text.isEmpty ? L10n.autonomyLogContextEmpty : text)
                .font(.caption)
                .foregroundStyle(text.isEmpty ? .tertiary : .primary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}
