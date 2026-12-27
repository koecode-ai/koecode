// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

// The use of each agent's subscription as the agents themselves last reported it: read with
// `agents.subscription_usage`, replaced per agent by `agents.subscription_usage_changed`, and
// warned about with `agents.subscription_warning`. The app never estimates a window: an agent
// the engine has nothing for shows nothing. Reading never makes the agents query again; opening the meter does (`refresh`).

/// One engine's subscription use as last read, by catalogue agent id, with the last warning of
/// each agent while the window it is about has not reset.
nonisolated struct EngineSubscriptionUsageState: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.agentsSubscriptionUsageChanged, .agentsSubscriptionWarning]

    private(set) var isLoaded = false
    private(set) var usage: [String: SubscriptionUsage] = [:]
    private(set) var warnings: [String: SubscriptionWarning] = [:]

    init() {}

    init(agents: [SubscriptionUsage]) {
        isLoaded = true
        for entry in agents { usage[entry.agentID] = entry }
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineSubscriptionUsageState, events: AsyncStream<EngineEvent>) {
        let events = await client.events(Self.eventTypes)
        let result = try await client.call(RPCMethods.AgentsSubscriptionUsage.self, .init())
        return (EngineSubscriptionUsageState(agents: result.agents), events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard isLoaded else { return .unchanged }
        switch event.message {
        case .agentsSubscriptionUsageChanged(let changed):
            return apply(usage: changed.usage) ? .changed : .unchanged
        case .agentsSubscriptionWarning(let warned):
            guard warnings[warned.warning.agentID] != warned.warning else { return .unchanged }
            warnings[warned.warning.agentID] = warned.warning
            return .changed
        default:
            return .unchanged
        }
    }

    /// Takes an agent's whole new use; a warning whose window reset (gone, or a later reset
    /// time) goes with it. Returns whether anything changed.
    mutating func apply(usage fresh: SubscriptionUsage) -> Bool {
        let id = fresh.agentID
        let before = (usage[id], warnings[id])
        usage[id] = fresh.windows.isEmpty ? nil : fresh
        if let warning = warnings[id], !SubscriptionUsageLine.warningApplies(warning, to: fresh) {
            warnings[id] = nil
        }
        return before.0 != usage[id] || before.1 != warnings[id]
    }
}

/// The subscription line of one agent as the status bar and the usage detail show it.
nonisolated struct SubscriptionUsageLine: Equatable, Sendable {
    /// A window at or past this percentage shows as a warning even before the engine warns.
    static let warningPercent = 90

    struct Window: Equatable, Sendable, Identifiable {
        let id: String
        let label: String
        /// nil while the agent gave a reset time but no percentage: shown without one.
        let percent: Int?
        let resetsAt: Date?
        var isNearLimit: Bool { (percent ?? 0) >= SubscriptionUsageLine.warningPercent }
    }

    let windows: [Window]
    /// The engine's warning for this agent, rendered; nil when it sent none.
    let warning: String?
    /// The catalogue agent the line is of, for its icon; nil in a line built without one.
    var agentID: String?
    /// The window that limits the agent now, as the engine marks it (`binding_window`): the
    /// bar shows that one alone. The app never picks it; nil when it marks
    /// none, and the bar then shows every window (`summary`).
    var bindingWindowID: String?
    /// The account the windows are of, as the user recognises it (the organisation or the
    /// e-mail); nil while the engine does not know it. Shown, never logged.
    var account: String?
    /// When the engine last asked the agent for these figures; nil when they are only what
    /// the sessions reported.
    var checkedAt: Date?

    /// Highlighted: a window at 90 % or more, or the engine's warning.
    var isWarning: Bool { warning != nil || windows.contains(where: \.isNearLimit) }

    /// The window the engine marked as the one that limits the agent, when it has a percentage.
    var bindingWindow: Window? {
        guard let id = bindingWindowID else { return nil }
        return windows.first { $0.id == id && $0.percent != nil }
    }

    /// How the bar colours the agent: used up at 100 % of the window that limits it.
    enum Level: Equatable, Sendable { case normal, warning, exhausted }

    var level: Level {
        if let percent = bindingWindow?.percent, percent >= 100 { return .exhausted }
        return isWarning ? .warning : .normal
    }

    /// How much of the limiting window is used, from 0 to 1, for a ring; nil without a window
    /// marked by the engine.
    var bindingFraction: Double? {
        bindingWindow?.percent.map { min(1, max(0, Double($0) / 100)) }
    }

    /// «11 % 1 d 1 h»: the limiting window's use and the time until it resets; nil without a
    /// window marked by the engine. A reset already past shows the percentage alone.
    func compact(now: Date = Date()) -> String? {
        guard let window = bindingWindow, let percent = window.percent else { return nil }
        guard let resetsAt = window.resetsAt, let left = Self.timeLeft(until: resetsAt, now: now) else {
            return L10n.subscriptionPercent(percent: percent)
        }
        return L10n.subscriptionPercentResetsIn(percent: L10n.subscriptionPercent(percent: percent), resets: left)
    }

    /// «1 d 1 h», «3 h 20 min», «5 min»: the two largest units until `date`, at least a
    /// minute; nil once it has passed.
    static func timeLeft(until date: Date, now: Date = Date()) -> String? {
        let seconds = date.timeIntervalSince(now)
        guard seconds > 0 else { return nil }
        let formatter = DateComponentsFormatter()
        formatter.allowedUnits = [.day, .hour, .minute]
        formatter.unitsStyle = .abbreviated
        formatter.maximumUnitCount = 2
        return formatter.string(from: max(60, seconds))
    }

    /// «5 h 42% · weekly 80%»: the windows with a percentage, in the agent's order.
    var summary: String {
        windows.compactMap { window in window.percent.map { L10n.subscriptionWindowPercent(label: window.label, percent: $0) } }
            .joined(separator: " · ")
    }

    /// The line of `usage`; nil when there is nothing true to show (no windows, or none with
    /// a percentage and no warning): never a 0 % nor an estimate.
    static func make(usage: SubscriptionUsage?, warning: SubscriptionWarning?,
                     render: (TextType) -> String) -> SubscriptionUsageLine? {
        let windows = (usage?.windows ?? []).map { window in
            Window(id: window.id, label: render(window.label),
                   percent: window.usedPercent.map(Int.init),
                   resetsAt: window.resetsAt.map { Date(timeIntervalSince1970: Double($0) / 1000) })
        }
        let shown = warning.flatMap { warning -> String? in
            guard let usage, warningApplies(warning, to: usage) else { return nil }
            return render(warning.message)
        }
        guard windows.contains(where: { $0.percent != nil }) || shown != nil else { return nil }
        return SubscriptionUsageLine(windows: windows, warning: shown, agentID: usage?.agentID,
                                     bindingWindowID: usage?.bindingWindow, account: usage?.account?.label,
                                     checkedAt: usage?.checkedAt.map { Date(timeIntervalSince1970: Double($0) / 1000) })
    }

    /// A warning is about a window still published with the same period: once the window is
    /// gone or resets later, the warning no longer holds.
    static func warningApplies(_ warning: SubscriptionWarning, to usage: SubscriptionUsage) -> Bool {
        guard let window = usage.windows.first(where: { $0.id == warning.window.id }) else { return false }
        guard let warned = warning.window.resetsAt, let now = window.resetsAt else { return true }
        return now <= warned
    }
}

/// One engine's subscription use, kept loaded and followed for the views while `start` runs it.
@MainActor @Observable
final class EngineSubscriptionUsage {
    private(set) var state = EngineSubscriptionUsageState()
    @ObservationIgnored private let worker = EngineMirrorWorker()
    @ObservationIgnored private let render: (TextType) -> String
    @ObservationIgnored private var engine: EngineClientProvider?

    init(render: @escaping (TextType) -> String = EngineText.display) {
        self.render = render
    }

    func start(engine: @escaping EngineClientProvider) {
        self.engine = engine
        worker.start { [weak self] in
            await EngineMirrorLoop.run(EngineSubscriptionUsageState(), engine: engine,
                                       reloads: AsyncStream { _ in }) { [weak self] update in
                await self?.apply(update)
            }
        }
    }

    func stop() {
        worker.cancel()
        engine = nil
    }

    /// The user opened the meter: the engine asks the agents again if its figures may be old
    /// (it decides how often), and the new ones arrive as `agents.subscription_usage_changed`
    /// through the mirror. Its immediate answer is what the mirror already has.
    func refresh() {
        guard let engine else { return }
        Task { @MainActor in
            do {
                let client = try await engine()
                guard await client.state.info != nil else { return }
                _ = try await client.call(RPCMethods.AgentsSubscriptionUsage.self, .init(refresh: true))
            } catch {
                Logger.engine.error("agents.subscription_usage refresh failed: \(String(describing: error), privacy: .public)")
            }
        }
    }

    func apply(_ update: EngineMirrorUpdate<EngineSubscriptionUsageState>) {
        // A warning shows in the meter; any notification about it is the engine's alert.
        guard case .list(let fresh) = update, fresh != state else { return }
        state = fresh
    }

    /// The line of the agent with catalogue id `agentID`; nil without one.
    func line(for agentID: String?) -> SubscriptionUsageLine? {
        guard let agentID else { return nil }
        return SubscriptionUsageLine.make(usage: state.usage[agentID], warning: state.warnings[agentID], render: render)
    }

    /// The lines a session shows, in its bar and in its usage view: its own agent's alone, or
    /// none when that agent gives no figures. Never another agent's, so a Qwen Code session never
    /// shows Claude's subscription.
    func lines(of agentID: String?) -> [SubscriptionUsageLine] {
        line(for: agentID).map { [$0] } ?? []
    }
}

nonisolated extension SessionSnapshot {
    /// The catalogue id of the session's agent, as the subscription use is keyed; nil for a
    /// shell session.
    var catalogAgentID: String? {
        guard let provider = agent.provider else { return nil }
        return provider.catalogId(agent: agent.catalogId)
    }
}
