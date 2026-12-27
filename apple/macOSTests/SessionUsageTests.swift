// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import SwiftUI
import AppKit
import XCTest
@testable import KoeCode

/// The status bar's usage: the tokens shown only as the agent reports them, the subscription
/// line of the session's agent (nothing without windows), its warning at 90 % or on the
/// engine's word, and the notification it raises once.
@MainActor
final class SessionUsageTests: XCTestCase {
    /// Renders an engine text as its English fallback, so the tests do not depend on the
    /// app's language.
    static let render: (TextType) -> String = { $0.text }

    static func window(_ id: String, _ label: String, percent: Int64?, resetsAt: Int64? = 1_800_000_000_000) -> UsageWindow {
        UsageWindow(id: id, label: TextType(code: "usage_window_other", text: label),
                    usedPercent: percent, resetsAt: resetsAt, reportedAt: 1_700_000_000_000)
    }

    static func usage(_ windows: [UsageWindow], agent: String = "codex", binding: String? = nil) -> SubscriptionUsage {
        var usage = SubscriptionUsage(agentID: agent, windows: windows)
        usage.bindingWindow = binding
        return usage
    }

    static func warning(_ window: UsageWindow, agent: String = "codex", text: String = "Codex is close to its limit") -> SubscriptionWarning {
        SubscriptionWarning(agentID: agent, window: window, message: TextType(code: "subscription_usage_warning_near", text: text))
    }

    // MARK: - Token usage

    static let english = Locale(identifier: "en_US")

    func testTheRowsShowOnlyWhatTheAgentReports() {
        let usage = SessionTokenUsage(inputTokens: 12_300, outputTokens: 950, model: "gpt-5")
        XCTAssertNil(TokenUsageFormat.contextGauge(usage), "input and output tokens are no gauge")
        XCTAssertEqual(TokenUsageFormat.rows(usage).map(\.kind), [.input, .output],
                       "no cache, context nor cost rows: the agent did not report them")
        XCTAssertEqual(TokenUsageFormat.model(usage), "gpt-5")

        let full = SessionTokenUsage(inputTokens: 1, outputTokens: 2, cacheReadTokens: 3, cacheWriteTokens: 4,
                                     contextTokens: 50_600, compactionWindowUsedPercent: 13,
                                     cost: .init(amount: 0.42, unit: "USD"))
        XCTAssertEqual(TokenUsageFormat.rows(full, locale: Self.english).map(\.kind),
                       [.input, .output, .cacheRead, .cacheWrite, .context, .compactionWindow, .cost])
    }

    func testNoUsageShowsNoIndicator() {
        XCTAssertNil(TokenUsageFormat.contextGauge(nil))
        XCTAssertNil(TokenUsageFormat.contextGauge(SessionTokenUsage(model: "m")), "a model alone is no gauge")
        XCTAssertTrue(TokenUsageFormat.rows(SessionTokenUsage()).isEmpty)
        XCTAssertNil(TokenUsageFormat.compactionNote(SessionTokenUsage()))
    }

    // MARK: - Context gauge

    /// Claude Code's gauge is its own share of the auto-compact window, as it comes: the app
    /// puts no threshold over it, nor works a share out of the tokens.
    func testTheGaugeIsTheAgentsShareOfTheCompactionWindow() throws {
        let gauge = try XCTUnwrap(TokenUsageFormat.contextGauge(
            SessionTokenUsage(contextTokens: 50_600, compactionWindowUsedPercent: 13), locale: Self.english))
        XCTAssertEqual(gauge.percent, 13, "the agent's percentage, not 50.6K of any window")
        XCTAssertEqual(gauge.fraction, 0.13, accuracy: 0.0001)
        XCTAssertEqual(gauge.text, "13%")
        XCTAssertEqual(gauge.help, L10n.usageCompactionWindowHelp(percent: "13%"))
        // No zone nor colour: the gauge carries only the figure and its words.
        XCTAssertEqual(Mirror(reflecting: gauge).children.compactMap(\.label), ["fraction", "percent", "text", "help"])
    }

    /// Each value as told: the text keeps it, the bar's fill stays within 0…1.
    func testTheGaugeShowsTheValueAsToldAndClampsOnlyTheFill() throws {
        let cases: [(told: Int64, fraction: Double)] = [(0, 0), (13, 0.13), (92, 0.92), (100, 1), (104, 1), (-3, 0)]
        for (told, fraction) in cases {
            let gauge = try XCTUnwrap(TokenUsageFormat.contextGauge(
                SessionTokenUsage(compactionWindowUsedPercent: told), locale: Self.english), "\(told)")
            XCTAssertEqual(gauge.percent, told)
            XCTAssertEqual(gauge.text, "\(told)%")
            XCTAssertEqual(gauge.fraction, fraction, accuracy: 0.0001, "\(told)")
        }
    }

    /// The percentage in the locale's own format: «13 %» in Spanish.
    func testThePercentageFollowsTheLocale() throws {
        let spanish = Locale(identifier: "es_ES")
        let gauge = try XCTUnwrap(TokenUsageFormat.contextGauge(
            SessionTokenUsage(compactionWindowUsedPercent: 13), locale: spanish))
        XCTAssertEqual(gauge.text, Int64(13).formatted(.percent.locale(spanish)))
        XCTAssertTrue(gauge.text.hasPrefix("13") && gauge.text.hasSuffix("%") && gauge.text != "13%")
    }

    /// Codex and ACP tell their tokens (and once their window) but not when they compact: no
    /// gauge, only the count in the detail. The same after Claude Code's `/compact`.
    func testTokensAloneAreNoGauge() {
        let codex = SessionTokenUsage(inputTokens: 40_000, outputTokens: 2_000, model: "gpt-5", contextTokens: 50_000)
        XCTAssertNil(TokenUsageFormat.contextGauge(codex))
        XCTAssertNil(TokenUsageFormat.compactionNote(codex))
        XCTAssertEqual(TokenUsageFormat.rows(codex).map(\.kind), [.input, .output, .context])
        XCTAssertNil(TokenUsageFormat.contextGauge(SessionTokenUsage(contextTokens: 900)))
    }

    /// The detail's context row is the count alone; the compaction row and the note come only
    /// with the agent's percentage. No row is a share of a window.
    func testTheDetailNeverDividesByAWindow() throws {
        let tokensOnly = TokenUsageFormat.rows(SessionTokenUsage(contextTokens: 50_600))
        XCTAssertEqual(tokensOnly, [TokenUsageFormat.Row(kind: .context, label: L10n.usageContext, value: "50.6K")])

        let claude = SessionTokenUsage(contextTokens: 50_600, compactionWindowUsedPercent: 13)
        let rows = TokenUsageFormat.rows(claude, locale: Self.english)
        XCTAssertEqual(rows, [
            TokenUsageFormat.Row(kind: .context, label: L10n.usageContext, value: "50.6K"),
            TokenUsageFormat.Row(kind: .compactionWindow, label: L10n.usageCompactionWindow,
                                 value: L10n.usageCompactionWindowUsed(percent: "13%")),
        ])
        XCTAssertEqual(TokenUsageFormat.compactionNote(claude), L10n.usageCompactionWindowNote)

        // The percentage without the tokens (an agent that told only the share): its row alone.
        XCTAssertEqual(TokenUsageFormat.rows(SessionTokenUsage(compactionWindowUsedPercent: 92), locale: Self.english)
            .map(\.kind), [.compactionWindow])
    }

    /// The engine's session usage reaches the app with the share of the auto-compact window;
    /// the deprecated window, percentage and zone are not read.
    func testTheEnginesContextFieldsReachTheSnapshot() throws {
        var wire = KoeWire.SessionUsage()
        wire.contextTokens = 50_600
        wire.compactionWindowUsedPercent = 13
        let usage = SessionTokenUsage(engine: wire)
        XCTAssertEqual(usage.contextTokens, 50_600)
        XCTAssertEqual(usage.compactionWindowUsedPercent, 13)

        let data = Data(#"{"context_tokens":90000,"context_window":200000,"context_used_percent":45,"context_zone":"good"}"#.utf8)
        let older = try JSONDecoder().decode(KoeWire.SessionUsage.self, from: data)
        let fromOlder = SessionTokenUsage(engine: older)
        XCTAssertNil(fromOlder.compactionWindowUsedPercent)
        XCTAssertNil(TokenUsageFormat.contextGauge(fromOlder), "a share of the whole window is no gauge")
        XCTAssertEqual(TokenUsageFormat.rows(fromOlder).map(\.value), ["90.0K"])
    }

    // MARK: - The limiting window

    /// The bar shows the window the engine marks, not the fullest one: the engine decides
    /// which window limits the agent, so every client shows the same.
    func testTheCompactLineIsTheWindowTheEngineMarks() throws {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let in25h = Int64((now.timeIntervalSince1970 + 25 * 3600) * 1000)
        let windows = [Self.window("five_hour", "5 h", percent: 60, resetsAt: in25h - 20 * 3_600_000),
                       Self.window("weekly", "weekly", percent: 11, resetsAt: in25h)]
        let unmarked = try XCTUnwrap(SubscriptionUsageLine.make(
            usage: Self.usage(windows, agent: "claude_code"), warning: nil, render: Self.render))
        XCTAssertNil(unmarked.compact(now: now), "no window marked: no compact form")
        XCTAssertEqual(unmarked.agentID, "claude_code")

        // The engine's binding_window, though the five-hour window is fuller.
        var line = try XCTUnwrap(SubscriptionUsageLine.make(
            usage: Self.usage(windows, agent: "claude_code", binding: "weekly"), warning: nil, render: Self.render))
        XCTAssertEqual(line.bindingWindowID, "weekly")
        let left = try XCTUnwrap(SubscriptionUsageLine.timeLeft(until: Date(timeIntervalSince1970: Double(in25h) / 1000), now: now))
        XCTAssertEqual(line.compact(now: now), L10n.subscriptionPercentResetsIn(percent: L10n.subscriptionPercent(percent: 11), resets: left))
        XCTAssertEqual(line.level, .normal)

        // A reset already past: the percentage alone, never a negative time.
        XCTAssertEqual(line.compact(now: now.addingTimeInterval(26 * 3600)), L10n.subscriptionPercent(percent: 11))

        // A marked window the line does not have, or one without a percentage: nothing.
        line.bindingWindowID = "monthly"
        XCTAssertNil(line.bindingWindow)
    }

    func testTheTimeLeftHasItsTwoLargestUnits() throws {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let dayAndHour = try XCTUnwrap(SubscriptionUsageLine.timeLeft(until: now.addingTimeInterval(25 * 3600 + 15 * 60), now: now))
        XCTAssertEqual(dayAndHour.filter(\.isNumber), "11", "1 d 1 h, without the minutes")
        let seconds = try XCTUnwrap(SubscriptionUsageLine.timeLeft(until: now.addingTimeInterval(20), now: now))
        XCTAssertEqual(seconds.filter(\.isNumber), "1", "at least a minute")
        XCTAssertNil(SubscriptionUsageLine.timeLeft(until: now, now: now))
    }

    /// Red when the limiting window is used up, amber near it (the agent's warning or 90 %).
    func testTheLevelOfTheLimitingWindow() throws {
        let full = try XCTUnwrap(SubscriptionUsageLine.make(
            usage: Self.usage([Self.window("weekly", "weekly", percent: 100)], binding: "weekly"), warning: nil, render: Self.render))
        XCTAssertEqual(full.level, .exhausted)

        let weekly = Self.window("weekly", "weekly", percent: 70)
        let near = try XCTUnwrap(SubscriptionUsageLine.make(usage: Self.usage([weekly], binding: "weekly"),
                                                             warning: Self.warning(weekly), render: Self.render))
        XCTAssertEqual(near.level, .warning)
    }

    /// The iPhone's ring: the share of the window the engine marks, never past full; no ring
    /// without a marked window.
    func testTheRingIsTheShareOfTheLimitingWindow() throws {
        let five = Self.window("five_hour", "5 h", percent: 34)
        let weekly = Self.window("weekly", "weekly", percent: 91)
        let marked = try XCTUnwrap(SubscriptionUsageLine.make(usage: Self.usage([five, weekly], binding: "weekly"),
                                                               warning: nil, render: Self.render))
        XCTAssertEqual(try XCTUnwrap(marked.bindingFraction), 0.91, accuracy: 0.0001)
        XCTAssertEqual(marked.level, .warning)

        let over = try XCTUnwrap(SubscriptionUsageLine.make(
            usage: Self.usage([Self.window("weekly", "weekly", percent: 120)], binding: "weekly"), warning: nil, render: Self.render))
        XCTAssertEqual(over.bindingFraction, 1)
        XCTAssertEqual(over.level, .exhausted)

        let unmarked = try XCTUnwrap(SubscriptionUsageLine.make(usage: Self.usage([five, weekly]), warning: nil,
                                                                 render: Self.render))
        XCTAssertNil(unmarked.bindingFraction, "the app never picks the window")
    }

    /// A session shows its own agent's subscription alone: a Qwen Code session, whose agent gives
    /// no figures, shows none, not Claude's nor Codex's, even with a window marked for them.
    func testASessionShowsOnlyItsOwnAgentsSubscription() {
        let usage = EngineSubscriptionUsage(render: Self.render)
        usage.apply(.list(EngineSubscriptionUsageState(agents: [
            Self.usage([Self.window("weekly", "weekly", percent: 11)], agent: "claude_code", binding: "weekly"),
            Self.usage([Self.window("weekly", "weekly", percent: 40)], agent: "codex"),
        ])))
        XCTAssertTrue(usage.lines(of: "qwen_code").isEmpty, "an agent without figures shows nothing")
        XCTAssertTrue(usage.lines(of: nil).isEmpty, "a shell session shows nothing")
        XCTAssertEqual(usage.lines(of: "codex").map(\.agentID), ["codex"])
        XCTAssertEqual(usage.lines(of: "claude_code").map(\.agentID), ["claude_code"])
        XCTAssertNotNil(usage.lines(of: "claude_code").first?.bindingWindow, "compact in the bar")
        XCTAssertNil(usage.lines(of: "codex").first?.bindingWindow, "no window marked: the whole line")

        let catalog = EngineAgentCatalogList()
        XCTAssertEqual(catalog.displayName(catalogID: "claude_code"), "Claude Code")
        XCTAssertEqual(catalog.displayName(catalogID: "my-acp-agent"), "my-acp-agent")
    }

    func testAnAgentsIconFromItsCatalogueID() throws {
        // A usage line names its agent by catalogue id; the icon is that id's own asset, or the
        // generic one for an id the source has no icon for.
        let sources = try EngineAgentCatalogTests.iconSourceIDs()
        for id in sources {
            XCTAssertEqual(AgentIcon(catalogID: id).assetName, "AgentIcons/\(id)", id)
        }
        for id in ["claude_code", "codex", "gemini", "user-x", "qwen"] {
            XCTAssertEqual(AgentIcon(catalogID: id).id, id)
            XCTAssertEqual(AgentIcon(catalogID: id).assetName,
                           sources.contains(id) ? "AgentIcons/\(id)" : "AgentIcons/generic", id)
        }
        XCTAssertEqual(AgentIcon(catalogID: nil), .generic)
    }

    func testCountsAndCosts() {
        XCTAssertEqual(TokenUsageFormat.tokens(999), "999")
        XCTAssertEqual(TokenUsageFormat.tokens(1_500), "1.5K")
        XCTAssertEqual(TokenUsageFormat.tokens(2_500_000), "2.5M")
        XCTAssertTrue(TokenUsageFormat.cost(.init(amount: 0.42, unit: "USD")).contains("0.42")
                      || TokenUsageFormat.cost(.init(amount: 0.42, unit: "USD")).contains("0,42"))
        XCTAssertEqual(TokenUsageFormat.cost(.init(amount: 12, unit: "credits")), L10n.usageCredits(amount: "12"))
    }

    func testClaudeUsageIsOfferedOnlyInClaudeCodeSessions() throws {
        let claude = try XCTUnwrap(SessionSnapshot(engine: SessionAgentTests.session(provider: .claudeCode, capabilities: nil)))
        let codex = try XCTUnwrap(SessionSnapshot(engine: SessionAgentTests.session(provider: .codex, capabilities: [])))
        let observedClaude = ObservedSession(id: claude.id)
        observedClaude.sync(from: claude)
        let observedCodex = ObservedSession(id: codex.id)
        observedCodex.sync(from: codex)
        XCTAssertTrue(observedClaude.offersClaudeUsage)
        XCTAssertFalse(observedCodex.offersClaudeUsage)
        XCTAssertEqual(observedCodex.catalogAgentID, "codex")
    }

    // MARK: - Subscription line

    func testTheLineHasEachWindowWithItsLabelAndReset() throws {
        let usage = Self.usage([Self.window("primary", "5 h", percent: 42), Self.window("secondary", "weekly", percent: 80)])
        let line = try XCTUnwrap(SubscriptionUsageLine.make(usage: usage, warning: nil, render: Self.render))
        XCTAssertEqual(line.summary, [L10n.subscriptionWindowPercent(label: "5 h", percent: 42), L10n.subscriptionWindowPercent(label: "weekly", percent: 80)]
            .joined(separator: " · "))
        XCTAssertEqual(line.windows.map(\.resetsAt), [Date(timeIntervalSince1970: 1_800_000_000), Date(timeIntervalSince1970: 1_800_000_000)])
        XCTAssertFalse(line.isWarning)
        XCTAssertNil(line.warning)
    }

    func testTheLineNamesItsAccountAndWhenItWasChecked() throws {
        var usage = Self.usage([Self.window("primary", "5 h", percent: 42)], agent: "claude-code")
        usage.account = SubscriptionAccount(id: "acct-1", label: "Think Big Labs")
        usage.checkedAt = 1_700_000_060_000
        let line = try XCTUnwrap(SubscriptionUsageLine.make(usage: usage, warning: nil, render: Self.render))
        XCTAssertEqual(line.account, "Think Big Labs")
        XCTAssertEqual(line.checkedAt, Date(timeIntervalSince1970: 1_700_000_060))

        // Figures only the sessions reported: no account, no check time, nothing invented.
        let reported = try XCTUnwrap(SubscriptionUsageLine.make(usage: Self.usage([Self.window("primary", "5 h", percent: 42)]),
                                                                warning: nil, render: Self.render))
        XCTAssertNil(reported.account)
        XCTAssertNil(reported.checkedAt)
    }

    /// A check time ahead of the Mac's clock reads as now, never «in 2 minutes».
    func testTheCheckTimeIsNeverInTheFuture() {
        let now = Date(timeIntervalSince1970: 1_700_000_000)
        XCTAssertEqual(SessionUsageDetailView.checkedTime(now.addingTimeInterval(120), now: now),
                       SessionUsageDetailView.checkedTime(now, now: now))
    }

    /// The week of one model, the engine's new label, in each language.
    func testTheWeekOfOneModelIsLabelledInEachLanguage() {
        let label = TextType(code: "usage_window_weekly_model", args: ["model": .string("Opus")], text: "weekly · Opus")
        let renderer = EngineTextRenderer()
        XCTAssertEqual(renderer.render(label, language: "es"), "semanal · Opus")
        XCTAssertEqual(renderer.render(label, language: "en"), "weekly · Opus")
    }

    func testCopilotMonthlyWindow() throws {
        let label = TextType(code: "usage_window_monthly", text: "monthly")
        let window = UsageWindow(id: "monthly", label: label, usedPercent: 37, resetsAt: 1_800_000_000_000, reportedAt: 1)
        let usage = Self.usage([window], agent: "copilot", binding: window.id)
        let renderer = EngineTextRenderer()
        for (language, expected) in [("en", "monthly"), ("es", "mensual")] {
            let line = try XCTUnwrap(SubscriptionUsageLine.make(usage: usage, warning: nil) {
                renderer.render($0, language: language)
            })
            XCTAssertEqual(line.summary, L10n.subscriptionWindowPercent(label: expected, percent: 37))
            XCTAssertEqual(line.windows.first?.resetsAt, Date(timeIntervalSince1970: 1_800_000_000))
        }
    }

    func testNothingWithoutWindows() {
        XCTAssertNil(SubscriptionUsageLine.make(usage: nil, warning: nil, render: Self.render), "no entry: OpenCode, ACP, an API key")
        XCTAssertNil(SubscriptionUsageLine.make(usage: Self.usage([]), warning: nil, render: Self.render))
        XCTAssertNil(SubscriptionUsageLine.make(usage: Self.usage([Self.window("five_hour", "5 h", percent: nil)]),
                                                warning: nil, render: Self.render),
                     "a reset time without a percentage is never shown as 0 %")
    }

    func testAWindowAtNinetyPercentIsAWarning() throws {
        let below = try XCTUnwrap(SubscriptionUsageLine.make(usage: Self.usage([Self.window("w", "weekly", percent: 89)]),
                                                            warning: nil, render: Self.render))
        XCTAssertFalse(below.isWarning)
        let at = try XCTUnwrap(SubscriptionUsageLine.make(usage: Self.usage([Self.window("w", "weekly", percent: 90)]),
                                                         warning: nil, render: Self.render))
        XCTAssertTrue(at.isWarning)
        XCTAssertNil(at.warning, "no text of its own: only the engine's")
    }

    func testTheEnginesWarningIsShownWithItsTextUntilTheWindowResets() throws {
        let window = Self.window("five_hour", "5 h", percent: 70)
        let warned = Self.warning(window)
        let line = try XCTUnwrap(SubscriptionUsageLine.make(usage: Self.usage([window]), warning: warned, render: Self.render))
        XCTAssertTrue(line.isWarning, "the agent said it is close, below 90 %")
        XCTAssertEqual(line.warning, "Codex is close to its limit")

        var state = EngineSubscriptionUsageState(agents: [Self.usage([window])])
        XCTAssertEqual(state.apply(EngineEvent(seq: 1, message: .agentsSubscriptionWarning(.init(warning: warned)))), .changed)
        XCTAssertEqual(state.warnings["codex"], warned)
        // The same window reported again keeps the warning; a later reset drops it.
        XCTAssertTrue(state.apply(usage: Self.usage([Self.window("five_hour", "5 h", percent: 75)])))
        XCTAssertNotNil(state.warnings["codex"])
        _ = state.apply(usage: Self.usage([Self.window("five_hour", "5 h", percent: 3, resetsAt: 1_900_000_000_000)]))
        XCTAssertNil(state.warnings["codex"])
        // Every window reset: the agent has no line.
        _ = state.apply(usage: Self.usage([]))
        XCTAssertNil(state.usage["codex"])
    }

    func testAnEngineWithoutTheCapabilityIgnoresTheEvents() {
        var state = EngineSubscriptionUsageState()
        let changed = EngineEvent(seq: 1, message: .agentsSubscriptionUsageChanged(.init(usage: Self.usage([Self.window("w", "weekly", percent: 50)]))))
        XCTAssertEqual(state.apply(changed), .unchanged)
        XCTAssertTrue(state.usage.isEmpty)
    }

    func testAWarningShowsInTheAgentsLine() {
        let store = EngineSubscriptionUsage(render: Self.render)
        let window = Self.window("secondary", "weekly", percent: 92)
        var state = EngineSubscriptionUsageState(agents: [Self.usage([window])])
        _ = state.apply(EngineEvent(seq: 1, message: .agentsSubscriptionWarning(.init(warning: Self.warning(window)))))
        store.apply(.list(state))
        XCTAssertEqual(store.line(for: "codex")?.isWarning, true)
        XCTAssertNil(store.line(for: "opencode"))
        XCTAssertNil(store.line(for: nil))
    }
}

/// The bar's usage chips with sample values, drawn to a PNG for a person to look at. Only when
/// `KOE_USAGE_BAR_SNAPSHOT` names the file; skipped otherwise.
@MainActor
final class SessionUsageBarSnapshot: XCTestCase {
    func testDrawTheBarWithSampleValues() throws {
        guard let path = ProcessInfo.processInfo.environment["KOE_USAGE_BAR_SNAPSHOT"] else {
            throw XCTSkip("KOE_USAGE_BAR_SNAPSHOT is not set")
        }
        let now = Date()
        func window(_ percent: Int64, resetsIn hours: Double) -> UsageWindow {
            UsageWindow(id: "weekly", label: TextType(code: "usage_window_weekly", text: "weekly"), usedPercent: percent,
                        resetsAt: Int64((now.timeIntervalSince1970 + hours * 3600) * 1000), reportedAt: 0)
        }
        func line(_ agent: String, _ percent: Int64, _ hours: Double) throws -> SubscriptionUsageLine {
            var line = try XCTUnwrap(SubscriptionUsageLine.make(
                usage: SubscriptionUsage(agentID: agent, windows: [window(percent, resetsIn: hours)]),
                warning: nil, render: { $0.text }))
            line.bindingWindowID = "weekly"
            return line
        }
        let lines = [try line("claude_code", 11, 25), try line("codex", 100, 80), try line("opencode", 93, 3.5)]
        let percents: [Int64] = [0, 13, 92, 100]
        let view = VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                ForEach(lines, id: \.agentID) { SubscriptionCompactChip(line: $0) }
            }
            HStack(spacing: 6) {
                ForEach(percents, id: \.self) { percent in
                    ContextGaugeChip(gauge: TokenUsageFormat.contextGauge(
                        SessionTokenUsage(compactionWindowUsedPercent: percent))!)
                }
            }
        }
        .padding(12)
        .background(Color(NSColor.windowBackgroundColor))
        .environment(\.colorScheme, .dark)
        let renderer = ImageRenderer(content: view)
        renderer.scale = 2
        let image = try XCTUnwrap(renderer.nsImage)
        let data = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(image.tiffRepresentation))?
            .representation(using: .png, properties: [:]))
        try data.write(to: URL(fileURLWithPath: path))
    }
}
