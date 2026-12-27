// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The welcome's «Your agents»: the agents
// the Mac's own engine can run, from its catalogue, with nothing to choose. The installed ones
// with their icon and a check, the engine's default agent marked; with none, the agent to install
// first; the rest folded behind «See other agents». The engine itself shows only when it failed,
// with what to do. The desktop app's step is the same, with the same texts.

import KoeWire
import SwiftUI

/// An agent as the step shows it.
nonisolated struct WelcomeAgent: Identifiable, Equatable, Sendable {
    /// Its catalogue id: its icon's too.
    let id: String
    /// The product's name, never translated.
    let name: String
    /// Its CLI is found where the engine runs.
    let installed: Bool
    /// Why the engine cannot run it though it is installed (its CLI is too old), and what to do;
    /// nil for any other.
    let blockedReason: String?
    /// The version of its CLI; nil when the engine gives none.
    let version: String?
    /// The official page that tells how to install it; none for an agent the user added.
    let installURL: URL?

    init(id: String, name: String, installed: Bool, blockedReason: String? = nil, version: String? = nil,
         installURL: URL? = nil) {
        self.id = id
        self.name = name
        self.installed = installed
        self.blockedReason = blockedReason
        self.version = version
        self.installURL = installURL
    }

    init(_ agent: CatalogAgent) {
        self.init(id: agent.id, name: agent.name, installed: agent.installed,
                  blockedReason: agent.installed ? agent.unavailable.map(EngineText.display) : nil,
                  version: agent.version, installURL: agent.installURL.flatMap(URL.init(string:)))
    }

    var icon: AgentIcon { AgentIcon(catalogID: id) }
    /// Installed, and the engine can run it.
    var isReady: Bool { installed && blockedReason == nil }
    /// Offers «Install»: an installed one is not updated from its install page.
    var canInstall: Bool { !installed && installURL != nil }
}

/// What the step shows: exactly one of these.
nonisolated enum WelcomeAgentsState: Equatable, Sendable {
    /// The own engine is not connected yet, or its catalogue has not arrived.
    case searching
    /// The own engine could not be started or spoken to: why, as one sentence.
    case engineFailed(reason: String)
    /// At least one agent installed that the engine can run, in the catalogue's order, with the engine's default agent
    /// of sessions among them (nil until its agent settings arrive); `others` are the
    /// rest, in the catalogue's order.
    case found(installed: [WelcomeAgent], defaultID: String?, others: [WelcomeAgent])
    /// None the engine can run: the agent to install first (the engine's default agent of sessions,
    /// Claude Code, with which everything works, Koe included), and the rest.
    case none(recommended: WelcomeAgent?, others: [WelcomeAgent])

    /// The state of the step. `engineFailure` is why the own engine failed (nil while it is not
    /// failed); `catalog` is its catalogue once read (nil until then); `sessionAgent` the
    /// engine's default agent of sessions (`agents.settings`), nil until they arrive. The
    /// app keeps no list of agents and picks no default: the engine says both.
    static func of(engineFailure: String?, connected: Bool, catalog: EngineAgentCatalogList?,
                   sessionAgent: String?) -> WelcomeAgentsState {
        if let engineFailure { return .engineFailed(reason: engineFailure) }
        guard connected, let catalog, catalog.isLoaded else { return .searching }
        let agents = catalog.agents.map(WelcomeAgent.init)
        let installed = agents.filter(\.isReady)
        if !installed.isEmpty {
            // Marked only while it can run: the engine's default of an agent that cannot is
            // nothing to show.
            let defaultID = installed.contains { $0.id == sessionAgent } ? sessionAgent : nil
            return .found(installed: installed, defaultID: defaultID, others: agents.filter { !$0.isReady })
        }
        let recommended = agents.first { $0.id == "claude_code" }
        return .none(recommended: recommended, others: agents.filter { $0 != recommended })
    }

    /// Why the own engine failed, as Settings › Engines says it; nil while it is not failed
    /// (unused, starting, updating or connected).
    @MainActor
    static func engineFailure(_ state: EngineServiceState) -> String? {
        switch state {
        case .failed(let failure, _): return EngineSettingsModel.reason(failure)
        case .appTooOld: return L10n.engineStateAppTooOld
        case .versionMismatch: return L10n.engineStateVersionMismatch
        case .stopped: return L10n.engineStateStopped
        case .unused, .starting, .updating, .connected: return nil
        }
    }

    /// Whether the step's own button is the page's primary one: the recommended agent's
    /// «Install», while it has a page to open. «Next» then steps back to a normal button.
    static func featured(_ agents: [WelcomeAgent]) -> [WelcomeAgent] {
        ["codex", "opencode", "copilot"].compactMap { id in agents.first { $0.id == id } }
    }

    var hasPrimaryButton: Bool {
        if case .engineFailed = self { return true }
        if case .none(let recommended, _) = self { return recommended?.canInstall == true }
        return false
    }
}

/// The step's page: the title anchored at the top (it does not move between the states nor
/// when «See other agents» opens), and the state below it.
struct OnboardingAgentsStep: View {
    let state: WelcomeAgentsState
    /// «Check again» is waiting for the engine.
    let isChecking: Bool
    let onCheckAgain: () -> Void
    @State private var showsOthers: Bool
    @Environment(\.openURL) private var openURL

    /// The px of the step's rows and card (the desktop's are the same).
    static let rowIconSize: CGFloat = 30
    static let markSize: CGFloat = 24
    static let maxWidth: CGFloat = 480
    /// The px of the failure notice's symbol.
    /// The rows' and the card's fill: the text colour at 5 %, as the desktop's `--koe-fill-subtle`.
    /// Not a material: a material makes the text on it vibrant (grey in light, tinted in dark).
    static let fill = Color.primary.opacity(0.05)

    init(state: WelcomeAgentsState, isChecking: Bool, showsOthers: Bool = false, onCheckAgain: @escaping () -> Void) {
        self.state = state
        self.isChecking = isChecking
        self.onCheckAgain = onCheckAgain
        _showsOthers = State(initialValue: showsOthers)
    }

    var body: some View {
        ScrollView {
            VStack(spacing: 16) {
                Text(L10n.welcomeAgentsTitle)
                    .font(OnboardingStyle.titleFont)
                if let subtitle {
                    Text(subtitle)
                        .font(OnboardingStyle.subtitleFont)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }
                content
            }
            .frame(maxWidth: .infinity)
            .padding(.horizontal, 40)
            // Twice the page's padding, as the desktop's step.
            .padding(.vertical, 24)
        }
        .defaultScrollAnchor(.center, for: .alignment)
        .scrollBounceBehavior(.basedOnSize)
        // A legacy scroller (a mouse) would take its width from the content when the open list
        // overflows, and the page would jump sideways: the page scrolls without one.
        .scrollIndicators(.never)
        // The list scrolled under its edge stops short of the navigation bar.
        .padding(.bottom, 16)
    }

    private var subtitle: String? {
        switch state {
        case .found: return L10n.welcomeAgentsFound
        case .none: return L10n.welcomeAgentsNone
        case .searching, .engineFailed: return nil
        }
    }

    @ViewBuilder
    private var content: some View {
        switch state {
        case .searching:
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(L10n.welcomeAgentsSearching).foregroundStyle(.secondary)
            }
        case .engineFailed(let reason):
            engineFailed(reason)
        case .found(let installed, let defaultID, let others):
            VStack(spacing: 10) {
                ForEach(installed) { agent in
                    row(agent, detail: agent.id == defaultID ? L10n.welcomeAgentsDefault : nil)
                }
            }
            .frame(maxWidth: Self.maxWidth)
            if defaultID != nil {
                hint(L10n.welcomeAgentsDefaultHint(settings: L10n.settings))
            }
            otherAgents(others)
            checkAgainButton(L10n.welcomeAgentsAnother)
        case .none(let recommended, let others):
            let featured = WelcomeAgentsState.featured(others)
            VStack(spacing: 10) {
                if let recommended {
                    row(recommended, detail: L10n.welcomeAgentsRecommended)
                }
                ForEach(featured) { row($0, detail: nil) }
            }
            .frame(maxWidth: Self.maxWidth)
            otherAgents(others.filter { !featured.contains($0) })
            checkAgainButton(L10n.welcomeAgentsInstalled)
        }
    }

    private func checkAgainButton(_ prompt: String) -> some View {
        HStack(spacing: 12) {
            Text(prompt).foregroundStyle(.secondary)
            Button(L10n.welcomeAgentsRescan, action: onCheckAgain)
                .disabled(isChecking)
        }
        .padding(.top, 10)
    }

    private func hint(_ text: String) -> some View {
        Text(text)
            .font(.callout)
            .foregroundStyle(.secondary)
            .multilineTextAlignment(.center)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: Self.maxWidth)
    }

    /// An agent's row: its icon, its name over its version and a detail, and at the trailing edge
    /// a green check or its «Install». An installed one the engine cannot run has neither, and says
    /// why under its name.
    private func row(_ agent: WelcomeAgent, detail: String?) -> some View {
        HStack(spacing: 12) {
            AgentIconView(icon: agent.icon, size: Self.rowIconSize)
            VStack(alignment: .leading, spacing: 2) {
                Text(agent.id == "copilot" ? "GitHub Copilot" : agent.name)
                    .font(.system(size: 15, weight: .semibold))
                if let reason = agent.blockedReason {
                    Text(reason)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                } else if agent.version != nil || detail != nil {
                    HStack(spacing: 8) {
                        if let version = agent.version {
                            Text(version)
                                .font(.callout)
                                .foregroundStyle(.secondary)
                        }
                        if let detail {
                            Text(detail)
                                .font(.caption.weight(.medium))
                                .foregroundStyle(.blue)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 2)
                                .background(Color.blue.opacity(0.15), in: Capsule())
                        }
                    }
                }
            }
            Spacer(minLength: 0)
            if agent.isReady {
                Image(systemName: "checkmark.circle.fill")
                    .font(.system(size: Self.markSize))
                    // A white check on the green circle, light and dark, as the desktop's.
                    .symbolRenderingMode(.palette)
                    .foregroundStyle(.white, .green)
            } else if agent.canInstall, let url = agent.installURL {
                if detail != nil {
                    Button(L10n.install) { openURL(url) }.buttonStyle(.borderedProminent)
                } else {
                    Button(L10n.install) { openURL(url) }
                }
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, agent.blockedReason == nil ? 0 : 10)
        .frame(minHeight: detail == nil ? 58 : 66)
        .background(Self.fill, in: RoundedRectangle(cornerRadius: 12))
    }

    /// «See other agents»: the agents not shown above, folded until asked for.
    @ViewBuilder
    private func otherAgents(_ agents: [WelcomeAgent]) -> some View {
        if !agents.isEmpty {
            VStack(spacing: 10) {
                Button(showsOthers ? L10n.welcomeAgentsHideOthers : L10n.welcomeAgentsShowOthers(count: agents.count)) {
                    showsOthers.toggle()
                }
                .buttonStyle(.link)
                // A small control's text, a point under the hint's.
                .font(.subheadline)
                if showsOthers {
                    ForEach(agents) { agent in
                        row(agent, detail: nil)
                    }
                }
            }
            .frame(maxWidth: Self.maxWidth)
        }
    }

    /// The own engine failed: why, what to do, and «Check again», which starts it.
    private func engineFailed(_ reason: String) -> some View {
        HStack(spacing: 14) {
            Image(systemName: "exclamationmark.circle").font(.title2).foregroundStyle(.red)
            VStack(alignment: .leading, spacing: 4) {
                Text(L10n.welcomeEngineFailed).font(.headline)
                Text(L10n.welcomeEngineRetryHint).foregroundStyle(.secondary)
            }
            .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            Button(L10n.retry, action: onCheckAgain).buttonStyle(.borderedProminent).disabled(isChecking)
        }
        .onAppear { NSLog("KoeCode engine: %@", reason) }
        .padding(18)
        .frame(maxWidth: 560)
        .background(Color.red.opacity(0.12), in: RoundedRectangle(cornerRadius: 10))
    }
}
