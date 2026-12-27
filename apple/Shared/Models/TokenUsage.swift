// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The tokens a session's conversation consumed, as the engine publishes them for any agent.

import Foundation
import KoeWire

/// What a session's conversation consumed, as the engine publishes it for any agent. Every
/// value is optional: one the agent does not report stays nil and is not shown, never as 0.
public struct SessionTokenUsage: Sendable, Equatable {
    func forDisplay(in catalog: EngineAgentCatalogList, agent: String?) -> Self {
        var copy = self
        copy.model = model.map { catalog.modelName($0, agent: agent) }
        return copy
    }

    /// A cost in `unit`: an ISO 4217 code or `credits`.
    public struct Cost: Sendable, Equatable {
        public var amount: Double
        public var unit: String

        public init(amount: Double, unit: String) {
            self.amount = amount
            self.unit = unit
        }
    }

    public var inputTokens: Int64?
    public var outputTokens: Int64?
    public var cacheReadTokens: Int64?
    public var cacheWriteTokens: Int64?
    public var model: String?
    /// Tokens in the agent's context now: a count only, never divided by a window.
    public var contextTokens: Int64?
    /// How much of the agent's auto-compact window is used, in whole percent, as the agent
    /// tells it (Claude Code 2.1.336 or later); nil for every other agent, an older Claude Code,
    /// and after `/compact` until the next answer.
    public var compactionWindowUsedPercent: Int64?
    public var cost: Cost?

    public init(inputTokens: Int64? = nil, outputTokens: Int64? = nil, cacheReadTokens: Int64? = nil,
                cacheWriteTokens: Int64? = nil, model: String? = nil, contextTokens: Int64? = nil,
                compactionWindowUsedPercent: Int64? = nil, cost: Cost? = nil) {
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.cacheReadTokens = cacheReadTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.model = model
        self.contextTokens = contextTokens
        self.compactionWindowUsedPercent = compactionWindowUsedPercent
        self.cost = cost
    }
}

/// How the status bar and the usage detail show a `SessionTokenUsage`: only what the agent
/// reported, in the app's language. Plain values, so tests check them without a view.
nonisolated enum TokenUsageFormat {
    enum RowKind: String, Sendable {
        case input, output, cacheRead, cacheWrite, context, compactionWindow, cost
    }

    struct Row: Equatable, Sendable, Identifiable {
        let kind: RowKind
        let label: String
        let value: String
        var id: RowKind { kind }
    }

    /// The bar's context gauge: how much of the agent's auto-compact window is in use, as the
    /// agent tells it. Always neutral: the app puts no thresholds nor zones over it, since the
    /// agent compacts at a margin below 100 % it does not publish, and also while idle. The bar
    /// shows no input and output tokens (the detail has them).
    struct ContextGauge: Equatable, Sendable {
        /// 0…1, the bar's fill: the percentage clamped.
        let fraction: Double
        /// The percentage as the agent told it, not clamped.
        let percent: Int64
        /// «13 %», in the app's locale.
        let text: String
        /// «13 % of the auto-compact window»: the chip's tooltip and VoiceOver label.
        let help: String
    }

    /// The gauge of `usage`: only from the agent's own share of its auto-compact window. nil
    /// without it (Codex, ACP, OpenCode, an older Claude Code, after `/compact`), whatever
    /// tokens it reports: a share of the model's whole window says nothing of when it compacts.
    static func contextGauge(_ usage: SessionTokenUsage?, locale: Locale = .autoupdatingCurrent) -> ContextGauge? {
        guard let told = usage?.compactionWindowUsedPercent else { return nil }
        let text = percent(told, locale: locale)
        return ContextGauge(fraction: min(1, max(0, Double(told) / 100)), percent: told, text: text,
                            help: L10n.usageCompactionWindowHelp(percent: text))
    }

    /// The note under the detail's rows, with the compaction row: the agent compacts before
    /// 100 % and also while idle.
    static func compactionNote(_ usage: SessionTokenUsage) -> String? {
        usage.compactionWindowUsedPercent == nil ? nil : L10n.usageCompactionWindowNote
    }

    /// The detail's rows, in a fixed order, without the values the agent did not report. The
    /// context is its token count alone; the auto-compact window's share comes only from the
    /// agent's percentage.
    static func rows(_ usage: SessionTokenUsage, locale: Locale = .autoupdatingCurrent) -> [Row] {
        var rows: [Row] = []
        if let value = usage.inputTokens { rows.append(Row(kind: .input, label: L10n.usageInput, value: tokens(value))) }
        if let value = usage.outputTokens { rows.append(Row(kind: .output, label: L10n.usageOutput, value: tokens(value))) }
        if let value = usage.cacheReadTokens {
            rows.append(Row(kind: .cacheRead, label: L10n.usageCacheRead, value: tokens(value)))
        }
        if let value = usage.cacheWriteTokens {
            rows.append(Row(kind: .cacheWrite, label: L10n.usageCacheWrite, value: tokens(value)))
        }
        if let value = usage.contextTokens {
            rows.append(Row(kind: .context, label: L10n.usageContext, value: tokens(value)))
        }
        if let gauge = contextGauge(usage, locale: locale) {
            rows.append(Row(kind: .compactionWindow, label: L10n.usageCompactionWindow,
                            value: L10n.usageCompactionWindowUsed(percent: gauge.text)))
        }
        if let cost = usage.cost { rows.append(Row(kind: .cost, label: L10n.usageCost, value: self.cost(cost))) }
        return rows
    }

    /// The model, when the agent names it.
    static func model(_ usage: SessionTokenUsage) -> String? {
        guard let model = usage.model?.trimmingCharacters(in: .whitespaces), !model.isEmpty else { return nil }
        return model
    }

    /// A whole percentage in the locale's format: «13%», «13 %».
    static func percent(_ value: Int64, locale: Locale = .autoupdatingCurrent) -> String {
        value.formatted(.percent.locale(locale))
    }

    /// A count in compact form: «950», «12.3K», «1.2M».
    static func tokens(_ count: Int64) -> String {
        let value = Double(count)
        if count >= 1_000_000 { return String(format: "%.1fM", value / 1_000_000) }
        if count >= 1_000 { return String(format: "%.1fK", value / 1_000) }
        return "\(count)"
    }

    /// A currency with its code (`USD`), or the credits the agent counts in.
    static func cost(_ cost: SessionTokenUsage.Cost) -> String {
        let unit = cost.unit.trimmingCharacters(in: .whitespaces)
        if unit.count == 3, unit.uppercased() == unit, unit.allSatisfy(\.isLetter) {
            return cost.amount.formatted(.currency(code: unit).precision(.fractionLength(2...4)))
        }
        return L10n.usageCredits(amount: cost.amount.formatted(.number.precision(.fractionLength(0...2))))
    }
}
