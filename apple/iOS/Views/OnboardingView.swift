// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Onboarding view for iOS: guides the user through pairing with a Mac

import KoeWire
import SwiftUI
import Network
import os
import UIKit

// MARK: - Onboarding Styles

private enum OnboardingStyle {
    static let titleFont: Font = .system(size: 32, weight: .bold)
    static let subtitleFont: Font = .title3
    static let bulletFont: Font = .body
    static let bulletIconSize: CGFloat = 20
}

// MARK: - Pairing State

private enum OnboardingPairingState: Equatable {
    case idle
    case connecting
    case awaitingPin
    case verifying
    case success
    case error(EnginePairingError)
}

// MARK: - Onboarding View

struct OnboardingView: View {
    @Environment(SharedServices.self) var sharedServices
    @Environment(MacBrowser.self) var macBrowser
    @Environment(MacRegistry.self) var macRegistry
    @Environment(EnginePairingFlow.self) var pairingFlow
    @AppStorage("onboardingResumeStep") private var onboardingResumeStep: Int = 0
    @State private var currentPage = 0
    @State private var pinInput = ""
    @State private var selectedService: MacBrowser.DiscoveredService?
    @State private var pairingState: OnboardingPairingState = .idle
    @State private var linkedMacName = ""
    @State private var hasPassedPairingPage = false
    @State private var retryLink: PairingLink?
    @State private var scanner = false
    @State private var heights: [PairingPage?: CGFloat] = [:]
    @State private var requestingAlerts = false
    private var pad: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    @State private var manualIPAddress = ""
    @State private var useManualConnection = false

    @FocusState private var isPinFieldFocused: Bool

    @Environment(\.dismiss) private var dismiss
    @Environment(iOSServices.self) private var services
    private let repairing: PairingRepair?
    private let onComplete: (() -> Void)?
    private var adding: Bool { onComplete == nil }

    init(onComplete: @escaping () -> Void) {
        self.onComplete = onComplete
        repairing = nil
    }

    init(adding repair: PairingRepair?) {
        repairing = repair
        onComplete = nil
    }

    private let totalPages = 6

    // MARK: - Voice Test State

    @State private var voiceTestCanContinue = false
    @AppStorage("welcomeVoiceCompleted") private var voiceTestCompleted = false

    @ViewBuilder var body: some View {
        if adding {
            navigation.modifier(FittedSheet(height: heights[pairingPath.wrappedValue.last], isPage: scanner))
        } else {
            navigation
        }
    }

    private var navigation: some View {
        NavigationStack(path: pairingPath) {
            Group {
                if adding { addSheet } else { welcome }
            }
            .navigationDestination(for: PairingPage.self) { page in
                switch page {
                case .choose:
                    pairingScroll { choices }
                case .detail:
                    pairingScroll(page: .detail) { localPairingPage }
                        .navigationBarBackButtonHidden(pairingState == .success || pairingFlow.phase == .finishing)
                case .scan:
                    QRCodeScannerPage { text in
                        scanner = false
                        pairingFlow.offerLink(text)
                    }
                }
            }
        }
        .onAppear {
            if !adding { resumeOnboardingIfNeeded() }
        }
        .onChange(of: currentPage) { _, newPage in
            if newPage > 2 { hasPassedPairingPage = true }
            onboardingResumeStep = max(0, newPage - 1)
            if newPage == 2 && pairingState == .idle {
                macBrowser.startBrowsing()
            } else {
                macBrowser.stopBrowsing()
            }
        }
        .onDisappear { macBrowser.stopBrowsing() }
        .pairingScreen(pin: $pinInput, pinFocused: $isPinFieldFocused) {
            resetSelection()
            scanner = false
            if !adding { withAnimation { currentPage = 2 } }
        }
        .onChange(of: pairingFlow.phase) { _, phase in
            handlePairingPhase(phase)
        }
    }

    private enum PairingPage: Hashable { case choose, detail, scan }

    // The path mirrors the flow so a native pop cancels exactly the step
    // being left, including when a link arrives outside the scanner.
    private var pairingPath: Binding<[PairingPage]> {
        Binding {
            guard adding || currentPage == 2 else { return [] }
            var pages: [PairingPage] = adding ? [] : [.choose]
            if scanner { pages.append(.scan) }
            else if pairingFlow.pendingLink != nil || pairingState != .idle || useManualConnection {
                pages.append(.detail)
            }
            return pages
        } set: { pages in
            if !adding && pages.isEmpty && currentPage == 2 {
                currentPage = 1
            } else if pages.last != .detail && pages.last != .scan {
                if scanner { scanner = false }
                else if pairingFlow.pendingLink != nil { cancelPendingLink() }
                else if pairingState != .success { resetSelection() }
            }
        }
    }

    @ViewBuilder
    private func pairingScroll<Content: View>(page: PairingPage? = nil, @ViewBuilder content: () -> Content) -> some View {
        let scroll = ScrollView {
            content().frame(maxWidth: .infinity, alignment: .top)
        }
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.interactively)
        .navigationBarTitleDisplayMode(.inline)
        if adding {
            scroll.modifier(MeasuredHeight { heights[page] = $0 })
        } else {
            scroll.background { PairingBackground() }
        }
    }

    private var addSheet: some View {
        pairingScroll {
            if pairingFlow.showsEngineLimit(repairing: repairing?.id) {
                EngineLimitNotice()
            } else {
                choices
            }
        }
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button(L10n.close) { dismiss() }
            }
        }
        .onChange(of: pairingFlow.showsEngineLimit(repairing: repairing?.id), initial: true) { _, limited in
            if limited { macBrowser.stopBrowsing() }
            else if repairing == nil { macBrowser.startBrowsing() }
        }
        .task {
            guard pairingState == .idle, pairingFlow.pendingLink == nil else { return }
            pairingFlow.cancel()

            #if DEBUG
            if let name = ScreenshotDemo.addState {
                useManualConnection = name == "manual"
                linkedMacName = "Estudio"
                let scene = PairingScene(name: name)
                handlePairingPhase(scene.phase)
                if let link = scene.link { pairingFlow.offerLink(link.absoluteString) }
            }
            #endif
        }
    }

    private var welcome: some View {
        ZStack {
            VStack(spacing: 0) {
                GeometryReader { area in
                    ScrollView {
                        Group {
                            switch currentPage {
                            case 0: welcomePage
                            case 1, 2: networkPage
                            case 3: voiceTestPage
                            case 4: WelcomeAlerts(prompt: pad ? L10n.welcomeAlertsIpad : L10n.welcomeAlertsIphone)
                            default: completePage
                            }
                        }
                        .frame(maxWidth: .infinity, minHeight: area.size.height)
                    }
                    .id(currentPage)
                }
                if currentPage != 2 {
                    navigationBar.padding(.horizontal, 24).padding(.bottom, 24)
                }
            }
        }
        .background(PairingBackground())
    }

    // MARK: - Page 1: Welcome

    private var welcomePage: some View {
        VStack(spacing: 20) {
            Spacer()

            // The app icon, alive: Koe blinks and flicks its ears.
            KoeAppTileView()
                .shadow(radius: 10)

            Text(L10n.onboardingTitle)
                .font(OnboardingStyle.titleFont)
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)

            Text(L10n.onboardingSubtitle)
                .font(OnboardingStyle.subtitleFont)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)
                // Never truncate: the spacers give way first on small screens.
                .fixedSize(horizontal: false, vertical: true)

            VStack(alignment: .leading, spacing: 14) {
                featureRow(icon: "waveform", text: L10n.onboardingFeature1)
                featureRow(icon: "bubble.left.and.bubble.right", text: L10n.onboardingFeature2)
                featureRow(icon: "iphone", text: L10n.onboardingFeature3)
            }
            .padding(.top, 12)


            VStack(spacing: 12) {
                Text(L10n.welcomeCompatible)
                    .font(.caption)
                    .foregroundColor(.secondary.opacity(0.7))

                LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 8), count: 8), spacing: 12) {
                    ForEach(["claude_code", "codex", "copilot", "opencode", "antigravity", "gemini", "grok",
                             "qwen", "kimi", "mistral-vibe", "goose", "cline", "kiro", "junie", "auggie"], id: \.self) { id in
                        AgentIconView(icon: AgentIcon(catalogID: id), size: 28)
                            .accessibilityLabel(id)
                    }
                }
                .frame(maxWidth: 320)
            }
        }
        .frame(maxWidth: 500)  // Keeps the text narrow on the iPad
        .padding(32)
    }

    private func featureRow(icon: String, text: String) -> some View {
        HStack(spacing: 14) {
            Image(systemName: icon)
                .font(.system(size: OnboardingStyle.bulletIconSize))
                .foregroundColor(.blue)
                .frame(width: 28)

            Text(text)
                .font(OnboardingStyle.bulletFont)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var networkPage: some View {
        VStack(spacing: 26) {
            Image(decorative: "WelcomeDevices").resizable().scaledToFit().frame(maxWidth: 300)
            Text(L10n.welcomeNetwork).font(OnboardingStyle.titleFont).balancedLines(maxWidth: 310)
            WelcomeExplanation(icon: "house", title: L10n.welcomeNetworkLocal, detail: L10n.welcomeNetworkLocalHint)
            WelcomeExplanation(icon: "globe", title: L10n.welcomeNetworkOther, detail: L10n.welcomeNetworkOtherHint)
            Text(pad ? L10n.welcomeNetworkIpad : L10n.welcomeNetworkIphone)
                .font(.subheadline).foregroundStyle(.secondary)
        }.multilineTextAlignment(.center).frame(maxWidth: 420).padding(28)
    }

    private var choices: some View {
        VStack(spacing: 20) {
            if let repairing {
                Text(L10n.engineCardWindowWith(name: repairing.mac.name))
                    .font(.title2.bold()).multilineTextAlignment(.center)
                PairingLinkButtons(showScanner: $scanner) { pairingFlow.offerLink($0) }
                if !repairing.host.isEmpty {
                    Button { repair(repairing) } label: {
                        Label(L10n.pairingUsePin, systemImage: "number")
                    }
                    .buttonStyle(.bordered)
                }
            } else {
                connectionPage
            }
        }
        .frame(maxWidth: 430).padding(26)
    }

    /// Saving a pairing starts its own connection, independently of the focused engine.
    static func connectionTarget(_ paired: UUID?, state: (UUID) -> EngineLiveState) -> UUID? {
        guard let paired, !state(paired).isConnected else { return nil }
        return paired
    }

    private var localPairingPage: some View {
        VStack(spacing: 20) {
            if let link = pairingFlow.pendingLink {
                heading(L10n.welcomeLinkConfirm, L10n.welcomeLinkConfirmHint)
                VStack(spacing: 2) {
                    PairingMacCard(name: link.name ?? L10n.engineFallbackName)
                    if !link.hosts.isEmpty { route("house", L10n.engineCardWindowNetwork) }
                    if link.tailcat != nil { route("globe", L10n.enginesRemoteAccess) }
                }
                primary(L10n.engineCardWindowConfirm) { pairWithLink(link) }
                Button(L10n.cancel) { cancelPendingLink() }.buttonStyle(.bordered)
            } else {
                switch pairingState {
                case .idle:
                    if useManualConnection { addressPage }
                case .connecting:
                    ProgressView().controlSize(.large)
                    Text(pairingFlow.phase == .finishing ? L10n.pairingFinishing : L10n.connecting)
                        .font(.headline)
                    if !linkedMacName.isEmpty { PairingMacCard(name: linkedMacName) }
                case .awaitingPin, .verifying: pinInputSection
                case .success:
                    symbol("checkmark", .green)
                    if adding {
                        Text(L10n.welcomeLinked(name: linkedMacName)).font(.title2.bold()).multilineTextAlignment(.center)
                        if let target = Self.connectionTarget(pairingFlow.pairedMac?.id, state: {
                            EngineLiveState(services.activeHost.connections[$0])
                        }) {
                            if case .failed(let error) = pairingFlow.phase {
                                Text(error.message).foregroundStyle(.secondary).multilineTextAlignment(.center)
                            }
                            Button(L10n.connectNow) {
                                services.switchToMac(target)
                                dismiss()
                            }.buttonStyle(.borderedProminent)
                            Button(L10n.notNow) { dismiss() }
                        } else {
                            Button(L10n.done) { dismiss() }.buttonStyle(.borderedProminent)
                        }
                    } else {
                        heading(L10n.welcomeLinked(name: linkedMacName), L10n.welcomeFollow)
                        primary(L10n.next) { currentPage = 3 }
                    }
                case .error(let error): failure(error)
                }
            }
        }
        .frame(maxWidth: 430).padding(26)
    }

    private func heading(_ title: String, _ detail: String) -> some View {
        VStack(spacing: 12) {
            Text(title).font(OnboardingStyle.titleFont).fixedSize(horizontal: false, vertical: true)
            Text(detail).font(.title3).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }.multilineTextAlignment(.center)
    }

    private func primary(_ title: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title).font(.headline).frame(maxWidth: .infinity, minHeight: 36)
        }.buttonStyle(.borderedProminent)
    }

    private func symbol(_ icon: String, _ color: Color) -> some View {
        Image(systemName: icon).font(.largeTitle).foregroundStyle(color)
            .frame(width: 92, height: 92).background(color.opacity(0.14), in: Circle())
    }

    private func route(_ icon: String, _ title: String) -> some View {
        Label { Text(title).foregroundStyle(.secondary) } icon: { Image(systemName: icon).foregroundStyle(.blue) }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding().background(.secondary.opacity(0.09), in: RoundedRectangle(cornerRadius: 12))
    }

    private var connectionPage: some View {
        VStack(spacing: 22) {
            heading(L10n.welcomeConnect, L10n.welcomeConnectHint)
            Button { scanner = true } label: {
                Label(L10n.welcomeConnectScan, systemImage: "qrcode.viewfinder")
                    .font(.headline).frame(maxWidth: .infinity, minHeight: 38)
            }.buttonStyle(.borderedProminent)
            VStack(alignment: .leading, spacing: 10) {
                Text(L10n.welcomeConnectAlternatives).font(.headline)
                VStack(spacing: 0) {
                    Button { pairingFlow.offerLink(UIPasteboard.general.string ?? "") } label: {
                        HStack { Text(L10n.welcomeConnectPaste).foregroundStyle(.primary); Spacer(); Text(L10n.editPaste).foregroundStyle(.blue) }
                            .padding().contentShape(Rectangle())
                    }
                    Divider()
                    Button { useManualConnection = true } label: {
                        HStack { Text(L10n.engineCardWindowAddress); Spacer(); Image(systemName: "chevron.right").foregroundStyle(.secondary) }
                            .padding().contentShape(Rectangle())
                    }
                }.buttonStyle(.plain).background(.secondary.opacity(0.09), in: RoundedRectangle(cornerRadius: 18))
                if !macBrowser.shownServices.isEmpty {
                    Text(L10n.engineCardWindowNetwork).font(.headline).padding(.top, 12)
                    VStack(spacing: 0) {
                        ForEach(macBrowser.shownServices) { service in
                            if service.id != macBrowser.shownServices.first?.id { Divider() }
                            HStack {
                                Image(systemName: "laptopcomputer").foregroundStyle(.blue).font(.title2)
                                Text(service.name).fontWeight(.medium)
                                Spacer()
                                Button(L10n.engineCardWindowConfirm) { selectMac(service) }.buttonStyle(.bordered)
                            }.padding(.horizontal).padding(.vertical, 10)
                        }
                    }.background(.secondary.opacity(0.09), in: RoundedRectangle(cornerRadius: 18))
                }
            }
            VStack {
                Text(L10n.welcomeConnectInstall).foregroundStyle(.secondary)
                Link(L10n.welcomeConnectDownload, destination: URL(string: "https://koecode.ai")!)
            }.font(.subheadline)
        }
    }

    private var addressPage: some View {
        VStack(spacing: 16) {
            heading(L10n.welcomeAddress, L10n.welcomeAddressHint)
            Text(L10n.welcomeAddressPath).fontWeight(.semibold)
            TextField(L10n.welcomeAddressField, text: $manualIPAddress)
                .textInputAutocapitalization(.never).autocorrectionDisabled().keyboardType(.URL)
                .padding().background(.secondary.opacity(0.09), in: RoundedRectangle(cornerRadius: 14))
            Text(L10n.welcomeAddressExample).font(.footnote).foregroundStyle(.secondary)
            primary(L10n.engineCardWindowContinue) { connectManually(manualIPAddress) }
                .disabled(PairingAddress.parse(manualIPAddress) == nil)
        }
    }

    private func failure(_ error: EnginePairingError) -> some View {
        let issue = WelcomePairingIssue(error, localDenied: macBrowser.browserDenied, link: retryLink)
        let details = issue.presentation
        return VStack(spacing: 18) {
            symbol(details.icon, .blue)
            heading(details.title, details.detail)
            if issue == .invalid || issue == .expired {
                primary(L10n.welcomeConnectScan) { resetSelection(); scanner = true }
            } else {
                primary(L10n.retry) { retry() }
            }
            if error == .identityLost {
                NewIdentityButton {
                    pairingFlow.replaceLostIdentity()
                    if pairingFlow.phase == .idle { retry() }
                }
                .buttonStyle(.bordered)
            }
            Button(L10n.welcomeErrorBack) { resetSelection() }.buttonStyle(.bordered)
        }
    }

    private func retry() {
        if let retryLink { pairingFlow.start(link: retryLink, repairing: repairing?.id) }
        else if let repairing { repair(repairing) }
        else if let selectedService { selectMac(selectedService) }
        else { connectManually(manualIPAddress) }
    }

    private func resetSelection() {
        selectedService = nil
        retryLink = nil
        useManualConnection = false
        manualIPAddress = ""
        linkedMacName = ""
        pinInput = ""
        pairingState = .idle
        pairingFlow.cancelPendingLink()
        pairingFlow.cancel()
    }

    private func pairWithLink(_ link: PairingLink) {
        selectedService = nil
        useManualConnection = false
        linkedMacName = link.name ?? L10n.engineFallbackName
        retryLink = link
        pinInput = ""
        pairingState = .connecting
        pairingFlow.pairWithLink(repairing: repairing?.id)
    }

    /// Back to the list, or to the Mac already paired when the link came in after it.
    private func cancelPendingLink() {
        pairingFlow.cancelPendingLink()
        guard hasPassedPairingPage, let mac = macRegistry.activeMac else { return }
        linkedMacName = mac.name
        pairingState = .success
    }

    private func repair(_ repair: PairingRepair) {
        linkedMacName = repair.mac.name
        pinInput = ""
        pairingFlow.start(repairing: repair.mac, host: repair.host)
    }

    private func connectManually(_ host: String) {
        guard let address = PairingAddress.parse(host) else { return }
        linkedMacName = address.host
        pairingState = .connecting
        pairingFlow.start(host: address.host, port: address.port)
    }

    private var pinInputSection: some View {
        #if DEBUG
        let wrong = (ScreenshotDemo.addState ?? ScreenshotDemo.welcomeStep) == "wrong" || (pairingFlow.pinError != nil && pinInput.isEmpty)
        #else
        let wrong = pairingFlow.pinError != nil && pinInput.isEmpty
        #endif
        return VStack(spacing: 18) {
            heading(L10n.welcomePin, L10n.welcomePinHint)
            PairingMacCard(name: linkedMacName)
            PairingPinEntry(pin: $pinInput, focused: $isPinFieldFocused,
                            acceptsPin: pairingState == .awaitingPin, isVerifying: pairingState == .verifying,
                            error: wrong ? L10n.welcomePinError : nil) { pin in
                pairingFlow.submitPin(pin)
            }
        }
    }

    // MARK: - Page 3: Voice Test

    private var voiceTestPage: some View {
        VoiceTestView(
            audioCapture: sharedServices.audioCapture,
            asrService: sharedServices.asrService,
            ttsService: sharedServices.ttsService,
            canContinue: $voiceTestCanContinue,
            isCompleted: $voiceTestCompleted
        )
    }

    // MARK: - Page 4: Finished

    private var completePage: some View {
        let mac = macRegistry.activeMac
        var anywhere = mac.map { macRegistry.tailcatCredentials.address(for: $0.id) != nil } ?? false
        #if DEBUG
        if ScreenshotDemo.welcomeStep == "finish" { anywhere = true }
        #endif
        return VStack(spacing: 20) {
            AnimatedCheck()
            Text(L10n.allSetup).font(OnboardingStyle.titleFont)
            Text(voiceTestCompleted ? L10n.allSetupSubtitle : L10n.welcomeFollow)
                .font(.title3).foregroundStyle(.secondary).multilineTextAlignment(.center)
            WelcomeSummary(first: .computer(mac?.name ?? linkedMacName, anywhere: anywhere), voice: voiceTestCompleted)
        }.padding(28)
    }

    private var navigationBar: some View {
        HStack {
            Button(L10n.previous) { currentPage -= 1 }
                .buttonStyle(.bordered)
                .disabled(currentPage == 0).opacity(currentPage == 0 ? 0 : 1)
            Spacer()
            HStack(spacing: 7) {
                ForEach(0..<totalPages, id: \.self) { index in
                    Circle().fill(index == currentPage ? Color.blue : Color.secondary.opacity(0.3))
                        .frame(width: 7, height: 7)
                }
            }
            Spacer()
            if currentPage == 3 && !voiceTestCompleted {
                Button(L10n.skip) { currentPage = 4 }.buttonStyle(.bordered)
            } else {
                Button(currentPage == 5 ? L10n.start : L10n.next) {
                    switch currentPage {
                    case 4:
                        requestingAlerts = true
                        Task {
                            await WelcomeAlerts.request()
                            requestingAlerts = false
                            if currentPage == 4 { currentPage = 5 }
                        }
                    case 5: completeOnboarding()
                    default: currentPage += 1
                    }
                }
                .buttonStyle(.borderedProminent)
                .disabled(currentPage == 2 && pairingState != .success)
            }
        }
        .disabled(requestingAlerts)
    }

    // MARK: - Actions

    private func selectMac(_ service: MacBrowser.DiscoveredService) {
        selectedService = service
        linkedMacName = service.name
        pairingState = .connecting
        pinInput = ""

        // The Bonjour endpoint as it is: the framework resolves the service, with no trouble from
        // special characters in the host's name.
        pairingFlow.start(service: service)
    }

    /// Mirrors EnginePairingFlow's phases into the onboarding UI state.
    private func handlePairingPhase(_ phase: EnginePairingFlow.Phase) {
        switch phase {
        case .idle:
            break

        case .connecting:
            pairingState = .connecting

        case .awaitingPin:
            pairingState = .awaitingPin

        case .verifying:
            pairingState = pairingFlow.pairingByLink ? .connecting : .verifying

        case .finishing:
            pairingState = .connecting

        case .success:
            if let mac = pairingFlow.pairedMac {
                linkedMacName = mac.name
            }
            withAnimation(.spring(response: 0.4, dampingFraction: 0.8)) {
                pairingState = .success
            }

        case .failed(let error):
            if let mac = pairingFlow.pairedMac {
                // Paired and saved; the app's own connection retries the first connection.
                Logger.pairing.info("Paired, first connection failed: \(error.message, privacy: .public)")
                linkedMacName = mac.name
                withAnimation(.spring(response: 0.4, dampingFraction: 0.8)) {
                    pairingState = .success
                }
                return
            }
            pairingState = .error(error)
            pinInput = ""
        }
    }

    private func resumeOnboardingIfNeeded() {
        #if DEBUG
        if ScreenshotDemo.scene == .discovery {
            linkedMacName = ScreenshotDemo.macName
            currentPage = 2
            switch ScreenshotDemo.welcomeStep {
            case "cover": currentPage = 0
            case "network": currentPage = 1
            case "address": useManualConnection = true
            case "link":
                if var link = PairingScene(name: "link").link {
                    let node = Data([0xa1, 0x61, 0x70, 0x58, 0x20] + Array(repeating: UInt8(0), count: 32))
                    link.tailcat = "tc" + node.base64EncodedString().replacingOccurrences(of: "=", with: "")
                    pairingFlow.offerLink(link.absoluteString)
                }
            case "camera": scanner = true
            case "wrong": pairingState = .awaitingPin
            case "invalid": pairingState = .error(.invalidLink)
            case "expired": pairingState = .error(.linkUsed)
            case "failed": pairingState = .error(.unreachable)
            case "success": pairingState = .success
            case "alerts": currentPage = 4
            case "finish", "pending":
                voiceTestCompleted = ScreenshotDemo.welcomeStep == "finish"
                currentPage = 5
            case "loading", "denied", "ready", "listening", "completed":
                let states: [String: VoiceTestView.VoiceTestState] = [
                    "loading": .loadingModels, "denied": .microphoneDenied, "ready": .modelsReady,
                    "listening": .listening, "completed": .completed
                ]
                VoiceTestView.captureState = states[ScreenshotDemo.welcomeStep ?? ""]
                currentPage = 3
            default: break
            }
            return
        }
        if ScreenshotDemo.scene == .pairing {
            // A Mac found and its PIN half typed, without connecting to it.
            let service = MacBrowser.DiscoveredService(
                id: ScreenshotDemo.macName,
                name: ScreenshotDemo.macName,
                endpoint: .hostPort(host: "estudio.local", port: NWEndpoint.Port(integerLiteral: PairingLink.defaultPort))
            )
            currentPage = 2
            selectedService = service
            linkedMacName = service.name
            pairingState = .awaitingPin
            pinInput = ScreenshotDemo.pairingPin
            return
        }
        #endif
        guard onboardingResumeStep > 0 else { return }

        // Skipping the pairing page needs a pairing that still exists.
        if onboardingResumeStep >= 2 {
            guard let mac = macRegistry.activeMac else {
                onboardingResumeStep = 0
                return
            }
            pairingState = .success
            linkedMacName = mac.name
            hasPassedPairingPage = true
        }

        // Earlier versions stored pairing as 1, voice as 2 and finish as 3.
        currentPage = min(onboardingResumeStep + 1, totalPages - 1)
    }

    private func completeOnboarding() {
        onboardingResumeStep = 0
        voiceTestCompleted = false
        onComplete?()
    }
}

#Preview {
    let shared = SharedServices()
    let registry = MacRegistry(certificateService: shared.certificateService, pushRegistrar: .shared)
    OnboardingView(onComplete: {})
        .environment(shared)
        .environment(shared.macBrowser)
        .environment(shared.certificateService)
        .environment(registry)
        .environment(iOSServices.makePairingFlow(certificateService: shared.certificateService,
                                                 macRegistry: registry))
}
