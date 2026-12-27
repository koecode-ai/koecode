// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import os
import SwiftUI
import TelemetryDeck

/// The app's services, made together outside the view's `@State`.
@MainActor
struct AppServices {
    let shared: SharedServices
    let ios: iOSServices

    init() {
        #if DEBUG
        // A demo scene keeps its pins and identity apart from the user's.
        ScreenshotDemo.prepareStorage()
        self.shared = ScreenshotDemo.scene == nil
            ? SharedServices() : SharedServices(certificateService: ScreenshotDemo.makeCertificateService())
        #else
        self.shared = SharedServices()
        #endif
        self.ios = iOSServices(shared: shared)
        #if DEBUG
        ScreenshotDemo.apply(shared: shared, ios: ios)
        #endif
    }
}

@main
struct KoeCodeApp: App {
    // The app delegate decides the allowed orientations at run time.
    @UIApplicationDelegateAdaptor(AppDelegate.self) var appDelegate

    @AppStorage("setupComplete") private var setupComplete = false
    /// The key the shared settings picker writes.
    @AppStorage("appTheme") private var appTheme: AppTheme = .dark
    @AppStorage(ScreenDuration.key) private var screenDuration = ScreenDuration.system
    @Environment(\.scenePhase) private var scenePhase

    // The app's services, made once per process. Not a `@State` initial value: SwiftUI
    // evaluates such an expression twice (seen on macOS 27) and gives the views the second
    // instance, while the first one has already run its side effects.
    private static let appServices = AppServices()

    private let services = KoeCodeApp.appServices
    /// «Add Mac» opened for a koecode://pair URL.
    @State private var showLinkPairing = false

    init() {
        if let appID = PublisherConfig.telemetryDeckAppID {
            TelemetryDeck.initialize(config: TelemetryDeck.Config(appID: appID))
        }
        WhatsNewTracker.shared.evaluateLaunch(onboardingCompletedKey: "setupComplete")
        AppTips.configure()
        // The KoeCode account: refreshed in the background; no engine waits for it. A demo scene
        // shows a made-up account and never asks the service.
        #if DEBUG
        let demoScene = ScreenshotDemo.scene != nil
        #else
        let demoScene = false
        #endif
        if !demoScene { ProAccount.shared.startRefreshing() }
        // No tab holds a preview copy yet: any copy is a leftover of a run that ended badly.
        FilePreviewCopies.standard.removeAll()
    }

    /// The permission prompt waits for the end of onboarding.
    private func configureNotifications() {
        #if DEBUG
        // The system prompt would cover the screenshot.
        guard ScreenshotDemo.scene == nil else { return }
        #endif
        if setupComplete {
            NotificationDelegate.requestAuthorization()
        }
    }

    private var shouldShowApp: Bool {
        services.ios.macRegistry.isPaired && setupComplete
    }

    @ViewBuilder
    private var appRoot: some View {
        if shouldShowApp, let host = services.ios.hostConnection {
            ContentView()
                .modifier(LaunchVoiceModifier(dispatcher: services.ios.actionDispatcher,
                                              restoring: !services.ios.appState.hasSessionList))
                .whatsNewPresenter()
                // A koecode://pair URL with Macs already paired: «Add Mac» with that
                // link, unless a pairing screen is on show and takes it itself.
                .sheet(isPresented: $showLinkPairing) {
                    AddMacPairingView()
                }
                .onChange(of: services.ios.pairingFlow.offeredLinkText, initial: true) { _, offered in
                    if offered != nil, services.ios.pairingFlow.visibleScreens == 0 {
                        showLinkPairing = true
                    }
                    #if DEBUG
                    if ScreenshotDemo.scene == .addMac || ScreenshotDemo.scene == .pairingRefused {
                        showLinkPairing = true
                    }
                    #endif
                }
                // The active Mac's connection and the registries the tabs read:
                // a new Mac brings new ones.
                .environment(host)
                .environment(host.projectData)
                .environment(host.fileExplorers)
                .environment(host.gitDiffs)
                .environment(host.autonomyLog)
        } else {
            OnboardingView {
                // ContentView shows the connection screen from its first render.
                services.ios.appState.isLoadingSessions = true
                setupComplete = true
            }
        }
    }

    var body: some Scene {
        WindowGroup {
            Group {
                #if DEBUG
                if ScreenshotDemo.replacesRoot {
                    ScreenshotDemo.RootView()
                } else {
                    appRoot
                }
                #else
                appRoot
                #endif
            }
            .environment(services.shared)
            .environment(services.shared.ttsService)
            .environment(services.shared.voiceManager)
            .environment(services.shared.chatEventHandler)
            .environment(services.shared.feedbackSounds)
            .environment(services.shared.certificateService)
            .environment(services.shared.macBrowser)
            .environment(CloudSettingsService.shared)
            .environment(services.ios)
            .environment(services.ios.macRegistry)
            .environment(services.ios.pairingFlow)
            .environment(services.ios.appState)
            .environment(services.ios.actionDispatcher)
            .environment(services.ios.liveActivityManager)
            .environment(services.ios.annotationService)
            .environment(services.ios.liveVideoSourceManager)
            .environment(services.ios.network)
            .task { configureNotifications() }
            // koecode://pair is a pairing link: the pairing screen
            // shows it for confirmation. Meta AI hands control back to the app
            // through this same scheme after registering it for the glasses;

            .onOpenURL { url in
                if PairingLink.isPairingURL(url) {
                    services.ios.pairingFlow.offer(linkText: url.absoluteString)
                    return
                }
                services.ios.liveVideoSourceManager.glasses.handleOpenURL(url)
            }
            .modifier(WindowColorScheme(appState: services.ios.appState, theme: appTheme))
        }
        .commands {
            // The session's panels, with a keyboard: only the iPad draws a session in panels.
            if UIDevice.current.userInterfaceIdiom == .pad {
                CommandGroup(after: .windowArrangement) {
                    SessionPanelCommandButtons()
                }
            }
        }
        .onChange(of: screenDuration, initial: true) {
            ScreenAwake.shared.update(screenDuration, active: scenePhase == .active)
        }
        .onChange(of: scenePhase) { oldPhase, newPhase in
            ScreenAwake.shared.update(screenDuration, active: newPhase == .active)
            handleScenePhaseChange(from: oldPhase, to: newPhase)
        }
    }

    private func handleScenePhaseChange(from oldPhase: ScenePhase, to newPhase: ScenePhase) {
        switch newPhase {
        case .background:
            services.ios.sceneChanged(inBackground: true)

        case .active:
            services.ios.sceneChanged(inBackground: false, connects: shouldShowApp)

        case .inactive:
            // Request execution before entering the background. An interruption
            // that returns straight to active releases the assertion there.
            if oldPhase == .active { services.ios.prepareBackgroundTask() }

        @unknown default:
            break
        }
    }
}

/// The app's theme, or dark while the iPhone shows a screen dark in either theme (its terminal,
/// the live preview): the system's status bar follows the window, and would be dark over black.
private struct WindowColorScheme: ViewModifier {
    let appState: AppState
    let theme: AppTheme

    func body(content: Content) -> some View {
        content.preferredColorScheme(appState.showsDarkScreen ? .dark : theme.colorScheme)
    }
}
