// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The app's whole window for the tests, with the demo content: the view captures take its picture
// (ViewCaptureTests) and others press what its bar and its pages hold.

import AppKit
import KoeWire
import SwiftUI
@testable import KoeCode

/// The whole window's: it keeps the size it is given, where AppKit would fit a window on screen
/// to the space the Dock leaves, even a Dock that has just hidden.
private final class OffScreenWindow: NSWindow {
    override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
}

/// The Mac's services around the demo projects and sessions, the
/// running ones open in the app; never connected to an engine.
@MainActor
struct AppWindowRig {
    let services: MacOSServices

    init(service: EngineService? = nil) throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("app-window-rig-\(UUID().uuidString)")
        let audioCapture = SharedAudioCapture()
        let asr = SharedASRService()
        let tts = SharedTTSService()
        let headphones = HeadphoneControlService()
        let sounds = FeedbackSounds()
        let shared = SharedServices(
            certificateService: CertificateService(isolatedTrustedDevicesAt: folder.appendingPathComponent("trusted_devices.json")),
            chatEventHandler: ChatEventHandler(appState: AppState()),
            headphoneService: headphones,
            ttsService: tts,
            asrService: asr,
            audioCapture: audioCapture,
            feedbackSounds: sounds,
            voiceManager: VoiceServicesContainer(audioCapture: audioCapture, asrService: asr, ttsService: tts,
                                                 headphoneService: headphones, feedbackSounds: sounds)
        )
        // No paired engine of whoever runs the tests: a registry of the rig's own.
        let suite = "app-window-rig-\(UUID().uuidString)"
        guard let defaults = UserDefaults(suiteName: suite) else { throw CocoaError(.featureUnsupported) }
        let pins = CertificateService(isolatedTrustedDevicesAt: folder.appendingPathComponent("engine_pins.json"))
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: folder.appendingPathComponent("remote_engines.json"),
                                                      defaults: defaults, tailcatCredentials: .inMemory()))
        services = MacOSServices(shared: shared, engineService: service) { state in
            MacEngines(appState: state, registry: registry, pins: pins,
                       client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test")) { .missing }
        }
        guard service == nil else { return }

        let sessions = DemoContent.sessions(recipesWorking: true)
        DemoContent.fill(services.appState, recipesWorking: true)
        let manager = services.openPanels
        manager.sidebar.projects = DemoContent.projects
        manager.sidebar.sessions = sessions
        let client = EngineClient(configuration: FakeEngine().configuration())
        manager.unmountAll()
        for snapshot in sessions where snapshot.isRunning {
            manager.mount(MacPanelResources(info: snapshot,
                       agent: MacTerminal(client: client, engineSessionId: snapshot.id.uuidString, slot: .agent)))
        }
    }

    /// The window's content as the app gives it: the what's-new sheet on it and the guide's sheet
    /// on its root.
    func window(navigation: AppNavigationModel = AppNavigationModel(layout: .wide), service: EngineService? = nil) -> some View {
        environment(ContentView(navigation: navigation).whatsNewPresenter().guideSheet(), service: service)
    }

    /// A view of the window with the environment the app gives it.
    func environment(_ view: some View, service: EngineService? = nil) -> some View {
        view
            .environment(services.shared)
            .environment(services.shared.ttsService)
            .environment(services.shared.voiceManager)
            .environment(services.shared.certificateService)
            .environment(CloudSettingsService.shared)
            .environment(services)
            .environment(services.openPanels)
            .environment(services.annotationService)
            .environment(service ?? services.engineService)
            .environment(PowerManagementService())
    }

    /// The welcome's window content, with the environment the app gives it.
    func onboarding(_ view: OnboardingView) -> some View {
        view
            .environment(services.shared)
            .environment(services.shared.ttsService)
            .environment(services.shared.voiceManager)
            .environment(services)
            .environment(services.openPanels)
            .environment(services.engineService)
    }

    func sidebar(_ mode: ContentView.DetailView = .terminal) -> some View {
        MacSidebarView(
            openPanels: services.openPanels,
            currentMode: mode,
            settingsSection: .constant(.general),
            onSettingsTapped: {},
            onSessionTapped: {},
            onNewSession: { _ in },
            onShowProject: { _ in }
        )
        .environment(services)
        .environment(services.openPanels)
    }

    /// The app's whole window laid out off screen: titled, with the app's
    /// style, its SwiftUI toolbar and title in the window's bar.
    static func layOutWindow<V: View>(_ view: V, size: CGSize, appearance: NSAppearance.Name) -> NSWindow {
        let controller = NSHostingController(rootView: view)
        controller.sceneBridgingOptions = [.toolbars, .title]
        let window = OffScreenWindow(contentRect: CGRect(origin: .zero, size: size),
                                   styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
                                   backing: .buffered, defer: false)
        window.appearance = NSAppearance(named: appearance)
        window.titlebarAppearsTransparent = true
        window.toolbarStyle = .unified
        // The app's window has no title (ContentView's `.navigationTitle("")`). Left visible, the
        // empty title still takes its place in this window's bar and, on macOS 27, the split view's
        // tracking separator no longer fits (the bar's overflow button). In the VM's macOS 26 the
        // separator overflows even so: an empty round button left of the title.
        window.titleVisibility = .hidden
        window.contentViewController = controller
        window.setContentSize(size)
        for _ in 0..<20 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            controller.view.layoutSubtreeIfNeeded()
        }
        return window
    }

    /// What the rig writes in the standard defaults: only for a test on the isolated host.
    static let storeKeys = ["savedSessions", "savedProjects", "sessionListFilter", PanelLayoutStore.defaultsKey]

    /// The store's keys emptied; what puts them back as they were.
    static func cleanStore() -> () -> Void {
        let defaults = UserDefaults.standard
        let saved = storeKeys.map { defaults.object(forKey: $0) }
        storeKeys.forEach { defaults.removeObject(forKey: $0) }
        return {
            for (key, value) in zip(storeKeys, saved) {
                if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
            }
        }
    }
}
