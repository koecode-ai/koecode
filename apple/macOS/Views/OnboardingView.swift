// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Mac's welcome: the app, «Your agents» (OnboardingAgentsStep.swift), the
// voice test (which asks for the microphone), «Link your phone» (OnboardingLinkPhoneStep.swift)
// and how to get started.

import KoeWire
import SwiftUI

// MARK: - Onboarding Styles

enum OnboardingStyle {
    static let titleFont: Font = .system(size: 38, weight: .bold)
    static let subtitleFont: Font = .title2
    static let bulletFont: Font = .title3
    static let bulletIconSize: CGFloat = 22
}

/// The welcome's pages, in order. The raw value is the name the resume page keeps, which stays
/// the page's when a page is added before it.
enum OnboardingPage: String, CaseIterable {
    case welcome, agents, voiceTest, linkPhone, alerts, start

    /// Its place in the welcome.
    var index: Int { Self.allCases.firstIndex(of: self) ?? 0 }

    /// The page `step` pages after (before, when negative) this one, if there is one.
    func advanced(by step: Int) -> OnboardingPage? {
        let target = index + step
        return Self.allCases.indices.contains(target) ? Self.allCases[target] : nil
    }

    /// Old numeric positions 1 and 2 both resume at the agents page.
    static let legacyOrder: [OnboardingPage] = [.welcome, .agents, .agents, .voiceTest, .start]

    /// The page the welcome resumes at: the kept page, else the one an older version kept as an
    /// index; nil on the first page or with nothing kept.
    static func resumed(page: String, legacyStep: Int) -> OnboardingPage? {
        if page == "howItWorks" { return .agents }
        let kept = OnboardingPage(rawValue: page)
            ?? (legacyOrder.indices.contains(legacyStep) ? legacyOrder[legacyStep] : nil)
        return kept == .welcome ? nil : kept
    }
}

/// The welcome's «Next» on a page: whether it can be pressed and whether it is the page's
/// primary button.
nonisolated struct OnboardingForward: Equatable {
    let enabled: Bool
    let prominent: Bool

    /// Only the voice test holds «Next», until it can go on (it has «Skip»). «Your agents» never
    /// does: an agent can be installed later. There, «Next» steps back to a normal button while
    /// the recommended agent's «Install» is the page's primary one. «Link your phone» never does
    /// either: a phone can be paired later from Settings › Devices.
    static func on(_ page: OnboardingPage, voiceTestCanContinue: Bool, voiceCompleted: Bool = false, agents: WelcomeAgentsState) -> OnboardingForward {
        switch page {
        case .welcome, .linkPhone, .alerts, .start: return OnboardingForward(enabled: true, prominent: true)
        case .agents: return OnboardingForward(enabled: true, prominent: !agents.hasPrimaryButton)
        case .voiceTest: return OnboardingForward(enabled: voiceTestCanContinue && voiceCompleted, prominent: true)
        }
    }
}

struct OnboardingView: View {
    /// The furthest page reached, by name, to resume there.
    @AppStorage("macOnboardingResumePage") private var macOnboardingResumePage: String = ""
    /// What older versions kept: the furthest page's index in `OnboardingPage.legacyOrder`.
    @AppStorage("macOnboardingResumeStep") private var macOnboardingResumeStep: Int = 0
    @State private var currentPage: OnboardingPage
    @State private var navigatingForward = true
    @Environment(MacOSServices.self) var macOSServices
    @Environment(SharedServices.self) var sharedServices

    // Voice Test State
    @State private var voiceTestCanContinue = false
    @State private var voiceTestCompleted = false
    @AppStorage("welcomeVoiceCompleted") private var savedVoiceTest = false
    @State private var requestingAlerts = false

    /// The page the window opens on instead of resuming (the captures give it).
    private let initialPage: OnboardingPage?
    /// «See other agents» starts open (the captures).
    private let showsOtherAgents: Bool
    var onComplete: () -> Void

    init(initialPage: OnboardingPage? = nil, showsOtherAgents: Bool = false, onComplete: @escaping () -> Void) {
        #if DEBUG
        if initialPage == .start, VoiceTestView.captureState == .completed {
            _voiceTestCompleted = State(initialValue: true)
        }
        #endif
        self.initialPage = initialPage
        self.showsOtherAgents = showsOtherAgents
        self.onComplete = onComplete
        _currentPage = State(initialValue: initialPage ?? .welcome)
    }

    var body: some View {
        VStack(spacing: 0) {
            Group {
                switch currentPage {
                case .welcome:
                    welcomePage
                case .agents:
                    agentsPage
                case .voiceTest:
                    voiceTestPage
                case .linkPhone:
                    OnboardingLinkPhoneStep()
                case .alerts:
                    WelcomeAlerts(prompt: L10n.welcomeAlertsMac)
                case .start:
                    startPage
                }
            }
            .id(currentPage)
            .transition(.asymmetric(
                insertion: .move(edge: navigatingForward ? .trailing : .leading),
                removal: .move(edge: navigatingForward ? .leading : .trailing)
            ))
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .clipped()

            navigationBar
                .disabled(requestingAlerts)
                .padding(.horizontal, 40)
                .padding(.bottom, 30)
        }
        .frame(minWidth: 620, minHeight: 760)
        .appBackground()
        .toolbarBackground(.hidden, for: .windowToolbar)
        .onAppear {
            if initialPage == nil { voiceTestCompleted = savedVoiceTest }
            resumeOnboardingIfNeeded()
        }
        .onChange(of: voiceTestCompleted) { _, completed in
            if initialPage == nil { savedVoiceTest = completed }
        }
    }

    // MARK: - Page 1: Welcome

    private var welcomePage: some View {
        VStack(spacing: 28) {
            Spacer()

            // The app icon, alive: Koe blinks and flicks its ears.
            KoeAppTileView()
                .shadow(color: .black.opacity(0.25), radius: 10, y: 4)

            Text(L10n.onboardingTitle)
                .font(OnboardingStyle.titleFont)

            Text(L10n.onboardingSubtitle)
                .font(OnboardingStyle.subtitleFont)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)
                .frame(maxWidth: 540)

            VStack(alignment: .leading, spacing: 22) {
                featureRow(icon: "waveform", text: L10n.onboardingFeature1)
                featureRow(icon: "bubble.left.and.bubble.right", text: L10n.onboardingFeature2)
                featureRow(icon: "iphone", text: L10n.onboardingFeature3)
            }
            .padding(.top, 24)

            Spacer()

            VStack(spacing: 12) {
                Text(L10n.welcomeCompatible)
                    .font(.caption)
                    .foregroundColor(.secondary.opacity(0.7))

                HStack(spacing: 12) {
                    ForEach(engineHost?.agentCatalog.list.agents ?? [], id: \.id) { agent in
                        AgentIconView(icon: AgentIcon(catalogID: agent.id), size: 28)
                            .accessibilityLabel(agent.name)
                    }
                }
            }
        }
        .padding(40)
    }

    private func featureRow(icon: String, text: String) -> some View {
        HStack(spacing: 14) {
            Image(systemName: icon)
                .font(.system(size: OnboardingStyle.bulletIconSize))
                .foregroundColor(.blue)
                .frame(width: 28)

            Text(text)
                .font(OnboardingStyle.bulletFont)
        }
    }

    // MARK: - Page 2: Your agents

    /// The own engine's host: its catalogue and agent settings are what the step shows.
    private var engineHost: EngineSessionHost? { macOSServices.openPanels.engineHost }

    private var agentsState: WelcomeAgentsState {
        let engine = macOSServices.engineService.state
        let catalog = engineHost?.agentCatalog
        return WelcomeAgentsState.of(
            engineFailure: WelcomeAgentsState.engineFailure(engine),
            connected: engine.isConnected,
            catalog: catalog?.status == .ready ? catalog?.list : nil,
            sessionAgent: engineHost?.agentSettings.settings?.sessionAgent)
    }

    private var agentsPage: some View {
        OnboardingAgentsStep(state: agentsState, isChecking: engineHost?.agentCatalog.isChecking ?? false,
                             showsOthers: showsOtherAgents) {
            Task { await checkAgentsAgain() }
        }
    }

    /// «Check again»: the engine looks for the agents' CLIs again (each `agents.list` does) and
    /// says its default agent again; with the engine failed, it is started first.
    private func checkAgentsAgain() async {
        if WelcomeAgentsState.engineFailure(macOSServices.engineService.state) != nil {
            // The failure, if it happens again, is the service's state, which the step shows.
            _ = try? await macOSServices.engineService.engine()
            _ = try? await engineHost?.start()
            return
        }
        guard let engineHost else { return }
        // The catalogue first: the default agent the engine says next follows what it found.
        await engineHost.agentCatalog.checkAgain()
        await engineHost.agentSettings.readAgain()
    }

    // MARK: - Page 3: Voice test

    private var voiceTestPage: some View {
        VoiceTestView(
            audioCapture: sharedServices.audioCapture,
            asrService: sharedServices.asrService,
            ttsService: sharedServices.ttsService,
            canContinue: $voiceTestCanContinue,
            isCompleted: $voiceTestCompleted
        )
    }

    enum WelcomeFinish: Equatable {
        case ready, pendingVoice, missingAgent

        init(agents: WelcomeAgentsState, voiceCompleted: Bool) {
            guard case .found(let installed, _, _) = agents, installed.contains(where: \.isReady) else {
                self = .missingAgent
                return
            }
            self = voiceCompleted ? .ready : .pendingVoice
        }

        var message: String {
            switch self {
            case .ready: L10n.allSetupSubtitle
            case .pendingVoice: L10n.welcomeSummaryStart
            case .missingAgent: L10n.welcomeWithoutAgent
            }
        }
    }


    private var defaultAgent: String? {
        guard case let .found(installed, id, _) = agentsState else { return nil }
        return installed.first(where: { $0.id == id })?.name
    }

    private var linkedPhone: String? {
        #if DEBUG
        if initialPage != nil { return WelcomeSummary.capturePhone }
        #endif
        if case let .linked(name, _) = MacHomeView.phoneState(macOSServices.engineDevices.devices) {
            return name
        }
        return nil
    }

    private var startPage: some View {
        let finish = WelcomeFinish(agents: agentsState, voiceCompleted: voiceTestCompleted)
        return VStack(spacing: 10) {
            Group {
                if finish == .missingAgent {
                    Image(systemName: "exclamationmark.circle.fill")
                        .font(.system(size: 72))
                        .foregroundStyle(.orange)
                } else {
                    AnimatedCheck(size: 72)
                }
            }
            .padding(.bottom, 16)
            Text(finish == .missingAgent ? L10n.welcomeAlmostReady : L10n.allReady)
                .font(OnboardingStyle.titleFont)
            Text(finish.message)
                .font(OnboardingStyle.subtitleFont)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .balancedLines(maxWidth: 560)
            WelcomeSummary(first: .agent(defaultAgent), voice: voiceTestCompleted, phone: .phone(linkedPhone))
                .padding(.top, 18)
                .onAppear { if initialPage == nil { macOSServices.engineDevices.begin() } }
                .onDisappear { if initialPage == nil { macOSServices.engineDevices.end() } }
        }
        .padding(40)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - Navigation Bar

    private func navigateTo(_ page: OnboardingPage) {
        navigatingForward = page.index > currentPage.index
        // Keep the progress when a page further on is reached.
        let reached = OnboardingPage.resumed(page: macOnboardingResumePage, legacyStep: macOnboardingResumeStep)
        if page.index > (reached?.index ?? 0) {
            macOnboardingResumePage = page.rawValue
        }
        withAnimation(.easeInOut(duration: 0.3)) {
            currentPage = page
        }
    }

    /// The page after (`step` 1) or before (`step` -1) the current one.
    private func page(_ step: Int) -> OnboardingPage {
        currentPage.advanced(by: step) ?? currentPage
    }

    private var navigationBar: some View {
        // The page dots centred in the window, whatever the buttons at either side measure.
        ZStack {
            HStack(spacing: 8) {
                ForEach(OnboardingPage.allCases, id: \.self) { index in
                    Circle()
                        .fill(index == currentPage ? Color.blue : Color.secondary.opacity(0.3))
                        .frame(width: 8, height: 8)
                }
            }

            HStack {
                if currentPage != .welcome {
                    Button(L10n.previous) {
                        navigateTo(page(-1))
                    }
                    .buttonStyle(.bordered)
                }

                Spacer()

                if currentPage == .start {
                    Button(L10n.start) {
                        completeOnboarding()
                    }
                    .buttonStyle(.borderedProminent)
                } else {
                    forwardButton(OnboardingForward.on(currentPage, voiceTestCanContinue: voiceTestCanContinue, voiceCompleted: voiceTestCompleted,
                                                       agents: currentPage == .agents ? agentsState : .searching))
                }
            }
        }
    }

    @ViewBuilder
    private func forwardButton(_ forward: OnboardingForward) -> some View {
        if !forward.enabled {
            Button(L10n.skip) { navigateTo(page(1)) }
                .buttonStyle(.bordered)
        } else if forward.prominent {
            Button(L10n.next) {
                guard currentPage == .alerts else { navigateTo(page(1)); return }
                requestingAlerts = true
                Task {
                    await WelcomeAlerts.request()
                    requestingAlerts = false
                    navigateTo(.start)
                }
            }
                .buttonStyle(.borderedProminent)
        } else {
            Button(L10n.next) { navigateTo(page(1)) }
                .buttonStyle(.bordered)
        }
    }

    // MARK: - Actions

    private func resumeOnboardingIfNeeded() {
        guard initialPage == nil,
              let page = OnboardingPage.resumed(page: macOnboardingResumePage, legacyStep: macOnboardingResumeStep)
        else { return }
        // An older version's index becomes the page's name.
        macOnboardingResumePage = page.rawValue
        macOnboardingResumeStep = 0
        currentPage = page
    }

    private func completeOnboarding() {
        savedVoiceTest = false
        macOnboardingResumePage = ""
        macOnboardingResumeStep = 0
        onComplete()
    }
}

#Preview {
    OnboardingView(onComplete: {})
}
