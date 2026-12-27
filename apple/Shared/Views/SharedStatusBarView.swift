// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Session status view shared between macOS and iOS.
// Shows information about the current state (processing, tool, permission, etc.)

import SwiftUI

/// What the status bar shows of a repository.
public struct BranchSummary: Identifiable, Hashable, Sendable {
    public let id: URL
    public let name: String
    public let branch: String?
    public let additions: Int
    public let deletions: Int

    public init(id: URL, name: String, branch: String?, additions: Int, deletions: Int) {
        self.id = id
        self.name = name
        self.branch = branch
        self.additions = additions
        self.deletions = deletions
    }
}

/// Status bar of the active session.
public struct SharedStatusBarView: View {

    var appState: AppState
    /// The engine's subscription use, for the line of the session's agent; nil hides it.
    var subscriptionUsage: EngineSubscriptionUsage?
    /// Sends Claude Code's `/usage`; offered only in a Claude Code session.
    var onShowUsage: (() -> Void)?
    var branches: [BranchSummary]
    /// Opens the Git changes view on the repository with this root; `nil`, always the case with a single
    /// repository, keeps the one already active.
    var onTapBranch: ((URL?) -> Void)?
    /// The usage popover's content where the platform has its own (the iPad's); nil shows
    /// `SessionUsageDetailView`, the Mac's.
    var usageDetail: (() -> AnyView)?

    @State private var showUsagePopover = false
    @State private var showBranchPopover = false

    /// When set, the bar observes this projection instead of
    /// `appState.activeSession`, which observes the whole `sessions`
    /// dictionary, so any event of any session would re-run the bar. The iPad
    /// and the Mac pass it.
    var observedSession: ObservedSession?

    /// The handful of fields the bar renders, from whichever source is wired.
    private struct StatusFields {
        let color: SessionStatusColor
        /// The phase in words, from the shared `SessionStatusFields.phaseText`.
        let phaseText: String
        let currentToolName: String?

        init(_ source: some SessionStatusFields, currentToolName: String?) {
            color = source.sessionStatusColor
            phaseText = source.phaseText
            self.currentToolName = currentToolName
        }
    }

    private var session: StatusFields? {
        if let observedSession {
            return StatusFields(observedSession, currentToolName: observedSession.currentToolName)
        }
        guard let snapshot = appState.activeSession else { return nil }
        return StatusFields(snapshot, currentToolName: snapshot.currentToolName)
    }

    init(
        appState: AppState,
        observedSession: ObservedSession? = nil,
        subscriptionUsage: EngineSubscriptionUsage? = nil,
        onShowUsage: (() -> Void)? = nil,
        branches: [BranchSummary] = [],
        onTapBranch: ((URL?) -> Void)? = nil,
        usageDetail: (() -> AnyView)? = nil,
        showsUsageInitially: Bool = false
    ) {
        self.usageDetail = usageDetail
        self._showUsagePopover = State(initialValue: showsUsageInitially)
        self.appState = appState
        self.observedSession = observedSession
        self.subscriptionUsage = subscriptionUsage
        self.onShowUsage = onShowUsage
        self.branches = branches
        self.onTapBranch = onTapBranch
    }

    public var body: some View {
        HStack(spacing: 8) {
            sessionStatusIndicator

            Spacer()

            // The tool in use changes the most: on the left, it does not push the stable chips.
            if let tool = session?.currentToolName {
                toolIndicator(tool)
            }

            // Subscription line and token usage, one chip each, opening the same detail.
            usageIndicators

            // Git branch, which opens the changes view: one repository has its own chip, several share
            // a summary chip with a popover per repository.
            if branches.count == 1 {
                singleRepoIndicator(branches[0])
            } else if branches.count > 1 {
                multiRepoIndicator(branches)
            }

            if appState.isVoiceModeActive {
                voiceModeIndicator
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .frame(height: 28)  // Fixed, so the bar does not change size
        #if os(macOS)
        .background(Color(NSColor.controlBackgroundColor).opacity(0.5))
        #else
        .background(Color(.secondarySystemBackground).opacity(0.8))
        #endif
    }

    /// Where the popovers' arrow goes. On the Mac `.bottom` is the anchor's edge, so the popover
    /// hangs below the bar. iPadOS reads it as the popover's own edge and puts the popover above
    /// the bar, squeezed into the few points left up to the top of the screen; there the system
    /// chooses, which is below.
    private static var popoverArrowEdge: Edge? {
        #if os(macOS)
        .bottom
        #else
        nil
        #endif
    }

    // MARK: - Subviews

    @ViewBuilder
    private var sessionStatusIndicator: some View {
        HStack(spacing: 6) {
            Circle()
                .fill(statusColor)
                .frame(width: 8, height: 8)

            Text(statusText)
                .font(.system(size: 11, weight: .medium))
                .foregroundColor(.secondary)
        }
    }

    /// The token usage of the session, as the engine publishes it for any agent.
    private var tokenUsage: SessionTokenUsage? {
        guard let id = observedSession?.id ?? appState.activeSessionId else { return nil }
        let usage = observedSession.map { $0.tokenUsage } ?? appState.activeSession?.tokenUsage
        return usage?.forDisplay(in: appState.sessionCatalog(id), agent: sessionAgentID)
    }

    private var sessionAgentID: String? {
        observedSession?.catalogAgentID ?? appState.activeSession?.catalogAgentID
    }

    private var subscriptionLine: SubscriptionUsageLine? {
        subscriptionUsage?.line(for: sessionAgentID)
    }

    private var showUsageAction: (() -> Void)? {
        let isClaudeCode = observedSession?.offersClaudeUsage ?? appState.activeSession?.agent.isClaudeCode ?? false
        return isClaudeCode ? onShowUsage : nil
    }

    /// The session's agent's subscription, compact (icon, the limiting window's percentage,
    /// time to reset) when the engine marks that window, else its whole line; then the context
    /// gauge. Never another agent's subscription. One button, one detail.
    @ViewBuilder
    private var usageIndicators: some View {
        let line = subscriptionLine
        let usage = tokenUsage
        let gauge = TokenUsageFormat.contextGauge(usage)
        let hasTokens = usage.map { !TokenUsageFormat.rows($0).isEmpty } ?? false
        if line != nil || gauge != nil || hasTokens {
            Button(action: { showUsagePopover.toggle() }) {
                HStack(spacing: 6) {
                    if let line {
                        if line.bindingWindow != nil {
                            SubscriptionCompactChip(line: line)
                        } else {
                            SubscriptionLineChip(line: line)
                        }
                    }
                    if let gauge {
                        ContextGaugeChip(gauge: gauge)
                    } else if line == nil {
                        // Tokens without the auto-compact window's share: only the way to their detail.
                        Image(systemName: "chart.bar")
                            .font(.system(size: 10))
                            .foregroundColor(.secondary)
                            .accessibilityLabel(L10n.usageTitle)
                    }
                }
            }
            .buttonStyle(.plain)
            .help(line?.warning ?? gauge?.help ?? L10n.usageTitle)
            .popover(isPresented: $showUsagePopover, arrowEdge: Self.popoverArrowEdge) {
                if let usageDetail {
                    usageDetail()
                } else {
                    SessionUsageDetailView(usage: usage, line: line, onShowUsage: showUsageAction)
                        .padding(14)
                        .frame(width: 260)
                        .task { subscriptionUsage?.refresh() }
                }
            }
        }
    }

    @ViewBuilder
    private func singleRepoIndicator(_ summary: BranchSummary) -> some View {
        let content = HStack(spacing: 4) {
            Image(systemName: "arrow.triangle.branch")
                .font(.system(size: 10))
                .foregroundColor(.secondary)

            Text(summary.branch ?? "—")
                .font(.system(size: 10, weight: .medium, design: .monospaced))
                .foregroundColor(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)

            if summary.additions > 0 {
                Text("+\(summary.additions)")
                    .font(.system(size: 10, weight: .medium, design: .monospaced))
                    .foregroundColor(.green)
            }
            if summary.deletions > 0 {
                Text("-\(summary.deletions)")
                    .font(.system(size: 10, weight: .medium, design: .monospaced))
                    .foregroundColor(.red)
            }
        }
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background(Color.secondary.opacity(0.1))
        .cornerRadius(4)

        if let onTapBranch {
            Button(action: { onTapBranch(nil) }) { content }
                .buttonStyle(.plain)
                .help(L10n.viewGitChanges)
        } else {
            content
        }
    }

    @ViewBuilder
    private func multiRepoIndicator(_ summaries: [BranchSummary]) -> some View {
        let totalAdditions = summaries.reduce(0) { $0 + $1.additions }
        let totalDeletions = summaries.reduce(0) { $0 + $1.deletions }

        let content = HStack(spacing: 4) {
            Image(systemName: "arrow.triangle.branch")
                .font(.system(size: 10))
                .foregroundColor(.secondary)

            Text("\(summaries.count) repos")
                .font(.system(size: 10, weight: .medium, design: .monospaced))
                .foregroundColor(.secondary)
                .lineLimit(1)

            if totalAdditions > 0 {
                Text("+\(totalAdditions)")
                    .font(.system(size: 10, weight: .medium, design: .monospaced))
                    .foregroundColor(.green)
            }
            if totalDeletions > 0 {
                Text("-\(totalDeletions)")
                    .font(.system(size: 10, weight: .medium, design: .monospaced))
                    .foregroundColor(.red)
            }
        }
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background(Color.secondary.opacity(0.1))
        .cornerRadius(4)

        Button(action: { showBranchPopover.toggle() }) { content }
            .buttonStyle(.plain)
            .help(L10n.viewGitChanges)
            .popover(isPresented: $showBranchPopover, arrowEdge: Self.popoverArrowEdge) {
                WorkspaceReposPopoverContent(
                    summaries: summaries,
                    onSelect: { repoRoot in
                        showBranchPopover = false
                        onTapBranch?(repoRoot)
                    }
                )
            }
    }

    @ViewBuilder
    private func toolIndicator(_ tool: String) -> some View {
        HStack(spacing: 4) {
            Image(systemName: ToolHelper.iconForTool(tool))
                .font(.system(size: 10))
                .foregroundColor(.secondary)

            Text(ToolHelper.displayName(tool))
                .font(StatusChipFont.text)
                .foregroundColor(.secondary)
                .lineLimit(1)
        }
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background(Color.secondary.opacity(0.1))
        .cornerRadius(4)
    }

    @ViewBuilder
    private var voiceModeIndicator: some View {
        HStack(spacing: 4) {
            Image(systemName: "waveform")
                .font(.system(size: 10))
                .foregroundColor(.green)

            Text(L10n.voiceMode)
                .font(.system(size: 10, weight: .medium))
                .foregroundColor(.green)
        }
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background(Color.green.opacity(0.1))
        .cornerRadius(4)
    }

    // MARK: - Computed Properties

    private var engine = SessionViewEngine()

    private var statusColor: Color {
        guard let session else { return .gray }
        return (engine.presentation?.sessionStatusColor(session.color) ?? session.color).color
    }

    /// The same words, in the same order, as the iPhone's title.
    private var statusText: String {
        session?.phaseText ?? L10n.noSession
    }
}

// MARK: - Usage detail

/// The status bar chips' type: the system's, with tabular figures so a percentage does not
/// shift its neighbours as it changes. Branch names keep the monospaced face of code.
enum StatusChipFont {
    #if os(macOS)
    static let size: CGFloat = 10
    #else
    static let size: CGFloat = 11
    #endif
    static let text = Font.system(size: size, weight: .medium)
    static let figures = text.monospacedDigit()
}

/// The share of a window in use. The auto-compact window stays neutral.
struct ContextGaugeBar: View {
    let fraction: Double
    var color: Color = .secondary

    var body: some View {
        GeometryReader { geometry in
            ZStack(alignment: .leading) {
                Capsule().fill(Color.secondary.opacity(0.2))
                Capsule()
                    .fill(color)
                    .frame(width: max(2, geometry.size.width * fraction))
            }
        }
        .accessibilityHidden(true)
    }
}

/// The context gauge in the bar: the bar and the agent's percentage.
struct ContextGaugeChip: View {
    let gauge: TokenUsageFormat.ContextGauge

    var body: some View {
        HStack(spacing: 4) {
            ContextGaugeBar(fraction: gauge.fraction)
                .frame(width: 36, height: 5)
            Text(gauge.text)
                .font(StatusChipFont.figures)
                .foregroundColor(.secondary)
                .lineLimit(1)
        }
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background(Color.secondary.opacity(0.1))
        .cornerRadius(4)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(gauge.help)
    }
}

/// One agent's subscription in the bar: its icon, the limiting window's percentage and the time
/// until it resets; amber near the limit, red used up.
struct SubscriptionCompactChip: View {
    let line: SubscriptionUsageLine

    private var color: Color { line.level.color }

    var body: some View {
        // The time left changes by itself: drawn again each minute.
        TimelineView(.periodic(from: .now, by: 60)) { context in
            HStack(spacing: 4) {
                AgentIconView(icon: AgentIcon(catalogID: line.agentID), size: 11)
                Text(line.compact(now: context.date) ?? "")
                    .font(StatusChipFont.figures)
                    .foregroundColor(color)
                    .lineLimit(1)
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background((line.level == .normal ? Color.secondary : color).opacity(line.level == .normal ? 0.1 : 0.15))
            .cornerRadius(4)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(L10n.subscriptionCompactAccessibility(compact: line.compact(now: context.date) ?? ""))
        }
    }
}

extension SubscriptionUsageLine.Level {
    /// The level's colour wherever the subscription shows: amber near the limit, red used up.
    var color: Color {
        switch self {
        case .normal: return .secondary
        case .warning: return .orange
        case .exhausted: return .red
        }
    }
}

/// The session's agent's subscription on the iPhone's chat bar: a ring of the limiting
/// window's use, in its level's colour, around the agent's icon.
struct SubscriptionRing: View {
    let line: SubscriptionUsageLine
    var diameter: CGFloat = 26
    var lineWidth: CGFloat = 2.5

    var body: some View {
        let color = line.level.color
        ZStack {
            Circle()
                .stroke(color.opacity(0.25), lineWidth: lineWidth)
            Circle()
                .trim(from: 0, to: line.bindingFraction ?? 0)
                .stroke(color, style: StrokeStyle(lineWidth: lineWidth, lineCap: .round))
                .rotationEffect(.degrees(-90))
            AgentIconView(icon: AgentIcon(catalogID: line.agentID), size: diameter * 0.5)
        }
        .frame(width: diameter, height: diameter)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(L10n.subscriptionCompactAccessibility(compact: line.compact() ?? ""))
    }
}

/// The subscription line as a chip: orange with a warning sign near the limit.
struct SubscriptionLineChip: View {
    let line: SubscriptionUsageLine

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: line.isWarning ? "exclamationmark.triangle.fill" : "gauge.with.dots.needle.33percent")
                .font(.system(size: 9))
            Text(line.summary.isEmpty ? L10n.subscriptionUsageTitle : line.summary)
                .font(StatusChipFont.figures)
                .lineLimit(1)
        }
        .foregroundColor(line.isWarning ? .orange : .secondary)
        .padding(.horizontal, 6)
        .padding(.vertical, 2)
        .background((line.isWarning ? Color.orange : Color.secondary).opacity(line.isWarning ? 0.15 : 0.1))
        .cornerRadius(4)
    }
}

/// What a session consumed and its agent's subscription use: only what the agent reported.
/// The Mac's and iPad's status bar show it in a popover, the iPhone in a sheet.
struct SessionUsageDetailView: View {
    let usage: SessionTokenUsage?
    let line: SubscriptionUsageLine?
    /// Claude Code's `/usage`; nil for any other agent.
    var onShowUsage: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let line {
                subscription(line)
            }
            if let usage, !TokenUsageFormat.rows(usage).isEmpty || TokenUsageFormat.model(usage) != nil {
                if line != nil { Divider().opacity(0.5) }
                tokens(usage)
            }
            if let onShowUsage {
                Divider().opacity(0.5)
                Button(action: onShowUsage) {
                    HStack(spacing: 4) {
                        Image(systemName: "chart.bar")
                            .font(.system(size: 10))
                        Text(L10n.usageViewFull)
                            .font(.caption2)
                    }
                    .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
            }
        }
    }

    @ViewBuilder
    private func subscription(_ line: SubscriptionUsageLine) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(L10n.subscriptionUsageTitle)
                .font(.caption.bold())
            if let account = line.account {
                Label(account, systemImage: "person.crop.circle")
                    .font(.caption2)
                    .foregroundColor(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            if let warning = line.warning {
                Label(warning, systemImage: "exclamationmark.triangle.fill")
                    .font(.caption2)
                    .foregroundColor(.orange)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ForEach(line.windows) { window in
                let level: SubscriptionUsageLine.Level = (window.percent ?? 0) >= 100 ? .exhausted : window.isNearLimit ? .warning : .normal
                VStack(alignment: .leading, spacing: 1) {
                    HStack {
                        Text(window.label)
                            .font(.caption2)
                            .foregroundColor(.secondary)
                        Spacer()
                        if let percent = window.percent {
                            Text(L10n.subscriptionPercent(percent: percent))
                                .font(.system(.caption2, design: .monospaced))
                                .foregroundColor(level == .normal ? .primary : level.color)
                        }
                    }
                    if let percent = window.percent {
                        ContextGaugeBar(fraction: Double(min(max(percent, 0), 100)) / 100, color: level.color)
                            .frame(height: 4)
                            .padding(.vertical, 3)
                    }
                    if let resetsAt = window.resetsAt {
                        Text(L10n.subscriptionResets(when: Self.resetTime(resetsAt)))
                            .font(.caption2)
                            .foregroundColor(.secondary)
                    }
                }
            }
            if let checkedAt = line.checkedAt {
                Text(L10n.subscriptionChecked(when: Self.checkedTime(checkedAt)))
                    .font(.caption2)
                    .foregroundColor(.secondary)
            }
        }
    }

    @ViewBuilder
    private func tokens(_ usage: SessionTokenUsage) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(L10n.usageTitle)
                    .font(.caption.bold())
                Spacer()
                if let model = TokenUsageFormat.model(usage) {
                    Text(model)
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Color.secondary.opacity(0.15))
                        .cornerRadius(4)
                        .accessibilityLabel("\(L10n.usageModel) \(model)")
                }
            }
            ForEach(TokenUsageFormat.rows(usage)) { row in
                HStack(spacing: 6) {
                    Text(row.label)
                        .font(.caption2)
                        .foregroundColor(.secondary)
                    Spacer()
                    Text(row.value)
                        .font(.system(.caption2, design: .monospaced))
                }
                if row.kind == .compactionWindow, let gauge = TokenUsageFormat.contextGauge(usage) {
                    ContextGaugeBar(fraction: gauge.fraction)
                        .frame(height: 4)
                    if let note = TokenUsageFormat.compactionNote(usage) {
                        Text(note)
                            .font(.caption2)
                            .foregroundColor(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
        }
    }

    /// «hace 3 minutos»: how old the figures are, the one thing the user needs of that time.
    static func checkedTime(_ date: Date, now: Date = Date()) -> String {
        min(date, now).formatted(.relative(presentation: .named, unitsStyle: .wide))
    }

    /// The time alone when the window resets today, else the day and the time.
    static func resetTime(_ date: Date, now: Date = Date()) -> String {
        Calendar.current.isDate(date, inSameDayAs: now)
            ? date.formatted(date: .omitted, time: .shortened)
            : date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute())
    }
}

// MARK: - Workspace Repos Popover

private struct WorkspaceReposPopoverContent: View {
    let summaries: [BranchSummary]
    /// Called with the root of the clicked repository, or `nil` from the generic "open changes
    /// view" button, which keeps the repository already active.
    var onSelect: ((URL?) -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(L10n.workspaceReposTitle)
                    .font(.caption.bold())
                Spacer()
                Text("\(summaries.count)")
                    .font(.system(.caption2, design: .monospaced))
                    .foregroundColor(.secondary)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(Color.secondary.opacity(0.15))
                    .cornerRadius(4)
            }

            Divider().opacity(0.5)

            VStack(spacing: 2) {
                ForEach(summaries) { summary in
                    RepoRow(summary: summary) {
                        onSelect?(summary.id)
                    }
                }
            }

            if let onSelect {
                Divider().opacity(0.5)
                Button(action: { onSelect(nil) }) {
                    HStack(spacing: 4) {
                        Image(systemName: "square.split.2x1")
                            .font(.system(size: 10))
                        Text(L10n.workspaceReposOpenChanges)
                            .font(.caption2)
                    }
                    .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
            }
        }
        .padding(14)
        .background {
            RoundedRectangle(cornerRadius: 12)
                .fill(.ultraThinMaterial)
                .shadow(color: .black.opacity(0.15), radius: 8, x: 0, y: 4)
        }
        .overlay {
            RoundedRectangle(cornerRadius: 12)
                .strokeBorder(Color.white.opacity(0.2), lineWidth: 1)
        }
        .frame(width: 260)
    }
}

private struct RepoRow: View {
    let summary: BranchSummary
    let onTap: () -> Void
    @State private var isHovered = false

    var body: some View {
        Button(action: onTap) {
            HStack(spacing: 8) {
                Image(systemName: "folder")
                    .font(.system(size: 10))
                    .foregroundColor(.secondary)
                    .frame(width: 12)

                VStack(alignment: .leading, spacing: 1) {
                    Text(summary.name)
                        .font(.system(.caption2).bold())
                        .lineLimit(1)
                        .truncationMode(.middle)

                    HStack(spacing: 3) {
                        Image(systemName: "arrow.triangle.branch")
                            .font(.system(size: 8))
                        Text(summary.branch ?? "—")
                            .font(.system(.caption2, design: .monospaced))
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    .foregroundColor(.secondary)
                }

                Spacer()

                if summary.additions > 0 {
                    Text("+\(summary.additions)")
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(.green)
                }
                if summary.deletions > 0 {
                    Text("-\(summary.deletions)")
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(.red)
                }
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 4)
            .background(isHovered ? Color.secondary.opacity(0.15) : Color.clear)
            .cornerRadius(4)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { isHovered = $0 }
    }
}
