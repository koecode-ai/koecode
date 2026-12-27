// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The usage view of the iPhone and the iPad: the session's agent's subscription as the engine last
// read it (never another agent's), and what the session consumed. It is built from the engine's data alone
// (`agents.subscription_usage`, the session's token usage): nothing is sent to the session, so
// Claude Code's `/usage` panel, which a chat cannot show, never opens.
//
// The same figures take two shapes: a list (`UsageScreen`, pushed on the iPhone, a sheet on the
// iPad for «/usage») and a popover (`UsagePopover`, from the iPad's status bar).

import SwiftUI

/// What the usage views show, read once per drawing from the engine and the session.
private struct UsageFigures {
    let lines: [SubscriptionUsageLine]
    /// The session's tokens; nil when the agent reported nothing worth a row.
    let tokens: SessionTokenUsage?
    let engine: HostConnection

    init(session: ObservedSession?, engine: HostConnection) {
        self.engine = engine
        lines = engine.subscriptionUsage.lines(of: session?.catalogAgentID)
        tokens = session?.tokenUsage.flatMap { raw in
            let usage = raw.forDisplay(in: engine.agentCatalog.list, agent: session?.catalogAgentID)
            return !TokenUsageFormat.rows(usage).isEmpty || TokenUsageFormat.model(usage) != nil ? usage : nil
        }
    }

    var isEmpty: Bool { lines.isEmpty && tokens == nil }

    func name(of line: SubscriptionUsageLine) -> String {
        line.agentID.map(engine.agentCatalog.list.displayName(catalogID:)) ?? L10n.subscriptionUsageTitle
    }
}

struct UsageScreen: View {
    /// The session the view was opened from: its agent goes first, and its tokens below.
    let session: ObservedSession?
    /// The session's own engine.
    let engine: HostConnection

    var body: some View {
        let figures = UsageFigures(session: session, engine: engine)
        AdaptiveScreen(L10n.usageSheetTitle) {
            List {
                if figures.isEmpty {
                    ContentUnavailableView(L10n.usageUnavailable, systemImage: "chart.bar")
                        .listRowBackground(Color.clear)
                }
                ForEach(figures.lines, id: \.agentID) { line in
                    Section {
                        UsageAgentRows(line: line)
                    } header: {
                        UsageAgentHeader(line: line, name: figures.name(of: line))
                    } footer: {
                        UsageCheckedFooter(line: line)
                    }
                }
                if let tokens = figures.tokens {
                    Section(L10n.usageTitle) {
                        UsageTokenRows(usage: tokens)
                    }
                }
            }
        }
        // The iPad's sheet; pushed on the iPhone it fills the screen.
        .presentationDetents([.medium, .large])
        // Opening the view is what may make the engine ask the agents again (it decides how
        // often); the new figures arrive through its mirror.
        .task { engine.subscriptionUsage.refresh() }
    }
}

/// The iPad status bar's usage detail: the same figures as `UsageScreen`, each group on its own
/// card, as tall as its content. A list has no height of its own, so a popover holding one shrinks
/// to nothing; this one measures its content and scrolls only when the screen is shorter. It is
/// denser than the list (the account beside the agent's name, the model beside the tokens' title,
/// one «checked» line) so that the agent and the tokens fit an 11-inch iPad in landscape.
struct UsagePopover: View {
    let session: ObservedSession?
    let engine: HostConnection

    @State private var contentHeight: CGFloat?

    var body: some View {
        let figures = UsageFigures(session: session, engine: engine)
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                if figures.isEmpty {
                    ContentUnavailableView(L10n.usageUnavailable, systemImage: "chart.bar")
                }
                ForEach(figures.lines, id: \.agentID) { line in
                    UsageCard {
                        UsageAgentRows(line: line, showsAccount: false)
                    } header: {
                        UsageAgentHeader(line: line, name: figures.name(of: line))
                        if let account = line.account {
                            Spacer(minLength: 12)
                            Text(account)
                                .font(.footnote)
                                .lineLimit(1)
                                .truncationMode(.middle)
                        }
                    }
                }
                // The engine reads every agent at once: one line, the oldest reading.
                if let checkedAt = figures.lines.compactMap(\.checkedAt).min() {
                    Text(L10n.subscriptionChecked(when: SessionUsageDetailView.checkedTime(checkedAt)))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .padding(.horizontal, 4)
                }
                if let tokens = figures.tokens {
                    UsageCard {
                        UsageTokenRows(usage: tokens, showsModel: false)
                    } header: {
                        Text(L10n.usageTitle)
                        if let model = TokenUsageFormat.model(tokens) {
                            Spacer(minLength: 12)
                            Text(model)
                                .font(.footnote)
                                .lineLimit(1)
                                .truncationMode(.middle)
                                .accessibilityLabel("\(L10n.usageModel) \(model)")
                        }
                    }
                }
            }
            .padding(16)
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { contentHeight = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .frame(width: 360)
        .frame(idealHeight: contentHeight)
        // Opaque, as the system's own popovers: the glass let whatever lies under the popover (a
        // chat bubble, the voice bar's button) show through its cards and its edge.
        .presentationBackground(Color(.systemBackground))
        // A narrow iPad window would turn it into a sheet holding a 360-point column.
        .presentationCompactAdaptation(.popover)
        .task { engine.subscriptionUsage.refresh() }
    }
}

/// A group of the popover: a header line, then its rows on a rounded card.
private struct UsageCard<Rows: View, Header: View>: View {
    @ViewBuilder let rows: Rows
    @ViewBuilder let header: Header

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 0) {
                header
            }
            .font(.subheadline.weight(.semibold))
            .foregroundStyle(.secondary)
            .padding(.horizontal, 4)
            VStack(alignment: .leading, spacing: 10) {
                rows
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        }
    }
}

/// An agent's group title: its icon and its name.
private struct UsageAgentHeader: View {
    let line: SubscriptionUsageLine
    let name: String

    var body: some View {
        HStack(spacing: 6) {
            AgentIconView(icon: AgentIcon(catalogID: line.agentID), size: 16)
            Text(name)
        }
    }
}

/// When the engine last read the agent's figures.
private struct UsageCheckedFooter: View {
    let line: SubscriptionUsageLine

    var body: some View {
        if let checkedAt = line.checkedAt {
            Text(L10n.subscriptionChecked(when: SessionUsageDetailView.checkedTime(checkedAt)))
        }
    }
}

/// One agent's subscription: its account, the engine's warning, each window with its share
/// and when each resets.
private struct UsageAgentRows: View {
    let line: SubscriptionUsageLine
    /// The popover shows the account in the group's header.
    var showsAccount = true

    var body: some View {
        if showsAccount, let account = line.account {
            Label(account, systemImage: "person.crop.circle")
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
        }
        if let warning = line.warning {
            Label(warning, systemImage: "exclamationmark.triangle.fill")
                .font(.subheadline)
                .foregroundStyle(.orange)
        }
        ForEach(line.windows) { window in
            UsageWindowRow(window: window)
        }
    }
}

/// What the session consumed: the model, then each count the agent reported; the share of the
/// auto-compact window with its neutral gauge and the note, only when the agent tells it.
private struct UsageTokenRows: View {
    let usage: SessionTokenUsage
    /// The popover shows the model in the group's header.
    var showsModel = true

    var body: some View {
        if showsModel, let model = TokenUsageFormat.model(usage) {
            UsageValueRow(label: L10n.usageModel, value: model)
        }
        ForEach(TokenUsageFormat.rows(usage)) { row in
            if row.kind == .compactionWindow, let gauge = TokenUsageFormat.contextGauge(usage) {
                VStack(alignment: .leading, spacing: 6) {
                    UsageValueRow(label: row.label, value: row.value)
                    ProgressView(value: gauge.fraction)
                        .tint(.secondary)
                        .accessibilityHidden(true)
                    if let note = TokenUsageFormat.compactionNote(usage) {
                        Text(note)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                .padding(.vertical, 2)
            } else {
                UsageValueRow(label: row.label, value: row.value)
            }
        }
    }
}

/// A label and its value at the trailing edge, as a list's value row.
private struct UsageValueRow: View {
    let label: String
    let value: String

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label)
            Spacer(minLength: 12)
            Text(value)
                .monospacedDigit()
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .accessibilityElement(children: .combine)
    }
}

/// A window: its share as a bar and the time left until it resets.
private struct UsageWindowRow: View {
    let window: SubscriptionUsageLine.Window

    private var color: Color {
        guard let percent = window.percent else { return .secondary }
        if percent >= 100 { return .red }
        return window.isNearLimit ? .orange : .accentColor
    }

    var body: some View {
        // The time left changes by itself: drawn again each minute.
        TimelineView(.periodic(from: .now, by: 60)) { context in
            VStack(alignment: .leading, spacing: 6) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(window.label)
                    Spacer()
                    if let percent = window.percent {
                        Text(L10n.subscriptionPercent(percent: percent))
                            .font(.body.monospacedDigit().weight(.semibold))
                            .foregroundStyle(color)
                    }
                }
                if let percent = window.percent {
                    ProgressView(value: Double(min(max(percent, 0), 100)), total: 100)
                        .tint(color)
                        .accessibilityHidden(true)
                }
                if let resetsAt = window.resetsAt {
                    Text(Self.resetText(resetsAt, now: context.date))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .padding(.vertical, 2)
            .accessibilityElement(children: .combine)
        }
    }

    /// «Resets in 3 h 20 min · 17:00»; once the time has passed, the time alone.
    static func resetText(_ resetsAt: Date, now: Date) -> String {
        let when = SessionUsageDetailView.resetTime(resetsAt, now: now)
        guard let left = SubscriptionUsageLine.timeLeft(until: resetsAt, now: now) else {
            return L10n.subscriptionResets(when: when)
        }
        return L10n.usageResetsIn(left: left, when: when)
    }
}
