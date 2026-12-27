// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import os
import SwiftUI
import AppKit
import KoeWire
// Apple Events constants (kAEOpenApplication, keyAELaunchedAsLogInItem), to tell a launch as a login item.
import CoreServices
import TelemetryDeck
import Sparkle

/// Handles windowShouldClose and forwards everything else to SwiftUI's own delegate, which saves
/// the frame, resizes and so on.
@MainActor
class WindowCloseProxy: NSObject, NSWindowDelegate {
    var original: (any NSWindowDelegate)?

    func windowShouldClose(_ sender: NSWindow) -> Bool {
        // Hide it and keep the app in the Dock, as macOS apps do. Not closing it keeps its size,
        // its position and its terminals.
        sender.orderOut(nil)
        return false
    }

    // AppKit registers these with NotificationCenter when the delegate is set. Without explicit
    // implementations the forwarding can fail when `original` changes or is nil, and the app
    // crashes with an unrecognized selector.
    func windowDidBecomeKey(_ notification: Notification) {
        original?.windowDidBecomeKey?(notification)
    }

    func windowDidResignKey(_ notification: Notification) {
        original?.windowDidResignKey?(notification)
    }

    func windowDidBecomeMain(_ notification: Notification) {
        original?.windowDidBecomeMain?(notification)
    }

    func windowDidResignMain(_ notification: Notification) {
        original?.windowDidResignMain?(notification)
    }

    func windowDidResize(_ notification: Notification) {
        original?.windowDidResize?(notification)
    }

    func windowDidMove(_ notification: Notification) {
        original?.windowDidMove?(notification)
    }

    func windowDidMiniaturize(_ notification: Notification) {
        original?.windowDidMiniaturize?(notification)
    }

    func windowDidDeminiaturize(_ notification: Notification) {
        original?.windowDidDeminiaturize?(notification)
    }

    func windowWillEnterFullScreen(_ notification: Notification) {
        original?.windowWillEnterFullScreen?(notification)
    }

    func windowDidEnterFullScreen(_ notification: Notification) {
        original?.windowDidEnterFullScreen?(notification)
    }

    func windowWillExitFullScreen(_ notification: Notification) {
        original?.windowWillExitFullScreen?(notification)
    }

    func windowDidExitFullScreen(_ notification: Notification) {
        original?.windowDidExitFullScreen?(notification)
    }

    // Private AppKit methods, sent to the delegate through NotificationCenter by orderOut and
    // makeKeyAndOrderFront. Forwarding alone fails with an unrecognized selector.
    @objc func windowDidOrderOffScreen(_ notification: Notification) {
        let sel = NSSelectorFromString("windowDidOrderOffScreen:")
        if let obj = original as AnyObject?, obj.responds(to: sel) {
            _ = obj.perform(sel, with: notification)
        }
    }

    @objc func windowDidOrderOnScreen(_ notification: Notification) {
        let sel = NSSelectorFromString("windowDidOrderOnScreen:")
        if let obj = original as AnyObject?, obj.responds(to: sel) {
            _ = obj.perform(sel, with: notification)
        }
    }

    override func responds(to aSelector: Selector!) -> Bool {
        if aSelector == #selector(NSWindowDelegate.windowShouldClose(_:)) {
            return true
        }
        return original?.responds(to: aSelector) ?? super.responds(to: aSelector)
    }

    override func forwardingTarget(for aSelector: Selector!) -> Any? {
        if let original, original.responds(to: aSelector) {
            return original
        }
        return super.forwardingTarget(for: aSelector)
    }
}

/// The app launched by XCTest to host the unit tests. It shares defaults and the Application
/// Support folder with the user's own KoeCode, which is usually running at the same time, unless
/// it is built with another bundle id. Starting anything here would collide with it, so a test
/// host builds no services at all; the tests create what they need themselves.
enum TestHost {
    static let isActive: Bool = {
        let environment = ProcessInfo.processInfo.environment
        let hosting = ["XCTestConfigurationFilePath", "XCTestBundlePath", "XCTestSessionIdentifier", "XCInjectBundleInto"]
            .contains(where: { environment[$0] != nil })
            || environment["DYLD_INSERT_LIBRARIES"]?.contains("libXCTestBundleInject") == true
        return hosting
    }()

    /// The host runs while someone works on the Mac: no Dock icon and no activation, so the
    /// app in front stays in front. `scripts/run-mac-tests.sh` also builds it as an
    /// LSUIElement, which keeps the icon out of the Dock from the first moment.
    @MainActor
    static func stayOutOfTheWay() {
        guard isActive else { return }
        NSApp.setActivationPolicy(.accessory)
    }

    /// Takes the scene's window off screen. SwiftUI shows it after mounting its content, so
    /// it is made invisible at once and ordered out on the next turns of the run loop.
    @MainActor
    static func hide(_ window: NSWindow) {
        guard isActive else { return }
        window.alphaValue = 0
        window.ignoresMouseEvents = true
        window.orderOut(nil)
        for delay in [0, 0.1, 0.5] {
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak window] in
                window?.orderOut(nil)
            }
        }
    }
}

/// What the test host puts in the app's only window: nothing, and it hides the window.
private struct TestHostPlaceholder: NSViewRepresentable {
    final class HidingView: NSView {
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if let window { TestHost.hide(window) }
        }
    }

    func makeNSView(context: Context) -> HidingView { HidingView() }
    func updateNSView(_ nsView: HidingView, context: Context) {}
}

/// AppKit adds «Close All» to the Window menu, the alternate of «Close» with ⌥⌘W. The app has one
/// window, so it would only repeat «Close», and its key is the panels' «Close panel»
/// (`PanelCommand`): it is taken out each time AppKit adds it, and «Close» (⌘W) stays.
enum CloseAllMenuItem {
    private static let action = NSSelectorFromString("closeAll:")

    static func keepOut() {
        NotificationCenter.default.addObserver(forName: NSMenu.didAddItemNotification, object: nil, queue: .main) { note in
            MainActor.assumeIsolated {
                guard let menu = note.object as? NSMenu else { return }
                while let index = menu.items.firstIndex(where: { $0.action == action }) {
                    menu.removeItem(at: index)
                }
            }
        }
    }
}

class AppDelegate: NSObject, NSApplicationDelegate {
    func application(_ application: NSApplication, didReceiveRemoteNotification userInfo: [String: Any]) {
        guard CloudSettingsService.isSettingsPush(userInfo) else { return }
        Task { _ = await CloudSettingsService.shared.receivePush() }
    }

    weak var openPanels: MacOpenPanels?

    weak var appState: AppState?

    /// The engine's service: its child engine is stopped when the app quits.
    weak var engineService: EngineService?

    var windowCloseProxy: WindowCloseProxy?

    /// The system launched the app as a login item (SMAppService), read from the opening Apple Event.
    private(set) var launchedAsLoginItem = false

    /// One use only: the window's first rendering after a launch as a login item is hidden. A flag
    /// and not a time limit, because a slow cold start can take any time to render the window. The
    /// user reopening the app (applicationShouldHandleReopen) clears it first.
    private var pendingLoginLaunchWindowHide = false

    /// Consumes the flag.
    func shouldHideWindowForLoginLaunch() -> Bool {
        defer { pendingLoginLaunchWindowHide = false }
        return pendingLoginLaunchWindowHide
    }

    func applicationWillFinishLaunching(_ notification: Notification) {
        NSWindow.allowsAutomaticWindowTabbing = false
        CloseAllMenuItem.keepOut()
        TestHost.stayOutOfTheWay()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        // No tab holds a preview copy yet: any copy is a leftover of a run that ended badly.
        FilePreviewCopies.standard.removeAll()
        if let event = NSAppleEventManager.shared().currentAppleEvent,
           event.eventID == AEEventID(kAEOpenApplication),
           let propData = event.paramDescriptor(forKeyword: AEKeyword(keyAEPropData)) {
            launchedAsLoginItem = propData.enumCodeValue == OSType(keyAELaunchedAsLogInItem)
            pendingLoginLaunchWindowHide = launchedAsLoginItem
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        // The open tabs' copies of a remote engine's files die with the app, not at the next launch.
        FilePreviewCopies.standard.removeAll()
        guard !TestHost.isActive else { return }
        // A child engine has nobody to watch it once the app is gone (an agent's keeps running).
        engineService?.shutDown()
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        // The user asks for the window: if it has not rendered yet after a launch as a login
        // item, its first rendering must show.
        pendingLoginLaunchWindowHide = false
        if !flag {
            let appWindows = NSApp.windows.filter { !($0 is NSPanel) && KoeCodeApp.isAppWindow($0) }
            // Launched at login, SwiftUI may never have created the window: true lets the system
            // create it now, and false would do nothing on the click in the Dock.
            guard !appWindows.isEmpty else { return true }

            // The window exists but is hidden: show it, without making another.
            for window in appWindows {
                window.makeKeyAndOrderFront(nil)
            }
            NSApp.activate()
            return false
        }
        return true
    }

    /// «Quit and stop the sessions» was chosen: the quit waits for the engine to stop.
    var stopsEngineOnQuit = false

    /// Whether the Mac's engine is up for `engine.shutdown`.
    @MainActor var canStopEngine: Bool { engineService?.state.isConnected == true }

    /// Shows a question and returns the button pressed. Tests answer it here.
    @MainActor var ask: (NSAlert) -> NSApplication.ModalResponse = { $0.runModal() }

    /// The app menu's «Quit and stop the sessions».
    @MainActor func quitAndStopSessions() {
        stopsEngineOnQuit = true
        NSApp.terminate(nil)
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        // First of all, and whatever quits the app: the menu, an update or the end of the Mac's session.
        if let question = UnsavedFilesQuestion.alert(for: appState), ask(question) != .alertSecondButtonReturn {
            stopsEngineOnQuit = false
            return .terminateCancel
        }

        if stopsEngineOnQuit { return stopEngineThenQuit() }

        // Only the local engine's working sessions ask: the remote engines' go on running there.
        let processingSessions = appState?.processingLocalSessions ?? []

        if processingSessions.isEmpty {
            openPanels?.closeAllSessions()
            return .terminateNow
        }

        let alert = NSAlert()
        alert.messageText = L10n.quitConfirmTitle
        // The launchd agent's engine outlives the app with its sessions; a child engine stops
        // with it, and its sessions come back when the app opens again.
        alert.informativeText = engineService?.runMode == .agent
            ? L10n.quitConfirmMessageSessionsGoOn(count: processingSessions.count)
            : L10n.quitConfirmMessage(count: processingSessions.count)
        alert.alertStyle = .warning
        alert.addButton(withTitle: L10n.quitConfirmQuit)
        alert.addButton(withTitle: L10n.cancel)
        if canStopEngine { alert.addButton(withTitle: L10n.quitAndStopSessions) }

        switch ask(alert) {
        case .alertFirstButtonReturn:
            openPanels?.closeAllSessions()
            return .terminateNow
        case .alertThirdButtonReturn:
            stopsEngineOnQuit = true
            return stopEngineThenQuit()
        default:
            return .terminateCancel
        }
    }

    /// `engine.shutdown`, then the app quits. When the engine refuses the app stays open and
    /// says so: the user can still quit without stopping it.
    @MainActor private func stopEngineThenQuit() -> NSApplication.TerminateReply {
        guard let engineService, canStopEngine else {
            stopsEngineOnQuit = false
            openPanels?.closeAllSessions()
            return .terminateNow
        }
        Task { @MainActor in
            do {
                try await engineService.stopForGood()
                self.openPanels?.closeAllSessions()
                NSApp.reply(toApplicationShouldTerminate: true)
            } catch {
                self.stopsEngineOnQuit = false
                NSApp.reply(toApplicationShouldTerminate: false)
                let alert = NSAlert()
                alert.messageText = L10n.quitStopFailed
                alert.informativeText = Self.stopFailureText(error)
                alert.alertStyle = .warning
                alert.runModal()
            }
        }
        return .terminateLater
    }

    private static func stopFailureText(_ error: Error) -> String {
        switch error as? EngineRPCError {
        case .engine(let rpcError)?:
            let detail = rpcError.detail.map { EngineText.display($0) } ?? ""
            return detail.isEmpty ? rpcError.message : detail
        case .notConnected?, .connectionLost?, .notAuthenticated?, .timedOut?:
            return L10n.engineActionNotConnected
        default:
            return error.localizedDescription
        }
    }
}

/// The app's services, made together outside the view's `@State`.
@MainActor
struct MacAppServices {
    let shared: SharedServices
    let macOS: MacOSServices

    init() {
        self.shared = SharedServices()
        self.macOS = MacOSServices(shared: shared)
    }
}

@main
struct KoeCodeApp: App {
    // Initialize before the delegate, AppStorage and the shared services.
    private let defaultsMigration: Void = LegacyDefaultsMigration.runIfNeeded()

    @NSApplicationDelegateAdaptor(AppDelegate.self) var appDelegate
    @AppStorage("hasCompletedOnboarding") private var hasCompletedOnboarding = false
    @AppStorage("appTheme") private var appTheme: AppTheme = .dark
    @AppStorage("sleepPreventionMode") private var sleepPreventionMode: SleepPreventionMode = .never

    /// Local state for the change from onboarding to the app: a launch argument
    /// (-hasCompletedOnboarding false) overrides @AppStorage, so writing it has no effect.
    @State private var showOnboarding: Bool?

    // The app's services, made once per process: `init` starts these and the window shows
    // these. Not `@State` initial values: SwiftUI on macOS 27 evaluates such an expression
    // twice and gives the views the second instance, which nobody started.
    private static let appServices: MacAppServices? = TestHost.isActive ? nil : MacAppServices()
    private static let appPowerService = PowerManagementService()

    // nil when hosting tests (see TestHost).
    private let services = KoeCodeApp.appServices

    private let powerService = KoeCodeApp.appPowerService

    // Sparkle auto-updater
    @State private var updaterController: SPUStandardUpdaterController

    init() {
        Self.raiseDescriptorLimit()
        // Also in the test host: the captures show the tips.
        AppTips.configure()
        guard !TestHost.isActive else {
            // Test host: no telemetry, updater, launch bookkeeping or services.
            self.updaterController = SPUStandardUpdaterController(
                startingUpdater: false,
                updaterDelegate: nil,
                userDriverDelegate: nil
            )
            return
        }
        #if DEBUG
        HealthMonitor.shared.start()
        #endif
        if let appID = PublisherConfig.telemetryDeckAppID {
            TelemetryDeck.initialize(config: TelemetryDeck.Config(appID: appID))
        }
        let controller = SPUStandardUpdaterController(
            startingUpdater: false,
            updaterDelegate: nil,
            userDriverDelegate: nil
        )
        // Without a feed (a build without Config/Local.xcconfig) there is nothing to update from.
        if PublisherConfig.hasUpdateFeed {
            // Enable automatic checks by default; user can disable in Settings
            if UserDefaults.standard.object(forKey: "SUEnableAutomaticChecks") == nil {
                controller.updater.automaticallyChecksForUpdates = true
            }
            try? controller.updater.start()
        }
        self.updaterController = controller
        WhatsNewTracker.shared.evaluateLaunch(onboardingCompletedKey: "hasCompletedOnboarding")
        // The KoeCode account: refreshed in the background; the own engine never waits for it.
        ProAccount.shared.startRefreshing()

        // Services start with the app, not with its window: opened at login the window may never
        // render, and its .task would not run.
        guard let macServices = services?.macOS else { return }
        // A cut-over to run holds back every session launch from now on.
        EngineLaunch.holdLaunchesAtAppLaunch(macServices)
        let power = powerService
        let mode = sleepPreventionMode
        let delegate = appDelegate
        Task { @MainActor in
            delegate.openPanels = macServices.openPanels
            delegate.appState = macServices.appState
            delegate.engineService = macServices.engineService
            power.updateMode(mode)
            #if DEBUG
            HealthMonitor.shared.setActions { warning in
                switch warning {
                case .pool:
                    MacNotificationService.shared.post(title: L10n.healthWarningTitle, body: L10n.healthWarningBody)
                case .engineClient:
                    MacNotificationService.shared.post(title: L10n.healthWarningEngineClientTitle,
                                                       body: L10n.healthWarningEngineClientBody)
                }
            }
            #endif
            // Before any session is restored: the engine's identity on a fresh install, or the
            // cut-over on a Mac where the old app ran; with the marker, nothing. After a
            // failure the app stays on the engine and the next launch tries again.
            let launched = await EngineLaunch.atAppLaunch(macServices)
            let cutOver = launched?.cutOver
            await macServices.startServices()
            // Not awaited: an engine coming up must not hold back the sessions' restore.
            Task { await macServices.prepareEngineAtLaunch() }
            // The projects made after the cut-over, kept only in the app's defaults.
            let manager = macServices.openPanels
            Task {
                await CutOverLegacyProjects.moveIfNeeded(host: manager.engineHost, gate: manager.actions.cutOverGate)
                // Last, with every project in the engine: each loose session goes to one of them.
                await CutOverLooseSessions.importIfNeeded(host: manager.engineHost)
            }
            // The engine reopens its own sessions. Use the same choice for local
            // windows and the first launch after importing legacy sessions.
            let restore: Bool
            if manager.sessionLaunch.isRestoring {
                let settings = try? await macServices.engineService.engine().call(RPCMethods.AgentsSettings.self, .init())
                restore = settings?.settings.restoreSessions ?? true
            } else {
                restore = true
            }
            if restore {
                manager.restoreLastSessions(afterCutOver: cutOver?.succeeded == true)
            } else {
                manager.sessionLaunch.skipRestore()
            }
            if let cutOver {
                CutOverNoticePresenter.present(CutOverNotice.notices(for: cutOver))
            }
        }
    }

    /// launchd starts apps with a soft limit of 256 descriptors, which many sessions can reach.
    /// Past it `Pipe()` fails silently and a command's output reads as empty. The app's children,
    /// its engine among them, inherit the raised limit.
    private static func raiseDescriptorLimit() {
        var limit = rlimit()
        guard getrlimit(RLIMIT_NOFILE, &limit) == 0 else { return }
        let target = min(rlim_t(8_192), limit.rlim_max)
        guard limit.rlim_cur < target else { return }
        limit.rlim_cur = target
        if setrlimit(RLIMIT_NOFILE, &limit) != 0 {
            Logger.macServices.error("setrlimit(RLIMIT_NOFILE, \(target, privacy: .public)) failed: errno \(errno, privacy: .public)")
        }
    }

    var body: some Scene {
        Window(L10n.appName, id: Self.mainWindowID) {
            if let services {
                appWindow(services)
            } else {
                // Test host: nothing behind the window, which hides itself.
                TestHostPlaceholder().frame(width: 1, height: 1)
            }
        }
        .commands {
            // No "New Window" (Cmd+N): the app has one window.
            CommandGroup(replacing: .newItem) { }

            CommandGroup(after: .appTermination) {
                Button(L10n.quitAndStopSessions) {
                    appDelegate.quitAndStopSessions()
                }
                .keyboardShortcut("q", modifiers: [.command, .option])
            }

            CommandGroup(replacing: .help) {
                GuideMenuButton()
                WhatsNewMenuButton()
                #if DEBUG
                Button(L10n.whatsNewDebugShow) {
                    WhatsNewTracker.shared.showLatest()
                }
                #endif
            }

            CommandGroup(after: .windowArrangement) {
                Button(L10n.nextSession) {
                    switchToAdjacentSession(forward: true)
                }
                .keyboardShortcut(.tab, modifiers: .control)

                Button(L10n.previousSession) {
                    switchToAdjacentSession(forward: false)
                }
                .keyboardShortcut(.tab, modifiers: [.control, .shift])

                Button(L10n.nextSessionNeedingYou) {
                    openNextNeedingAttention()
                }
                .keyboardShortcut("a", modifiers: [.command, .shift])

                Divider()

                Button(L10n.closeSession) {
                    closeCurrentSession()
                }
                .keyboardShortcut("q", modifiers: .control)

                SessionPanelCommandButtons()
            }
        }
    }

    /// The app's one window, which the Help menu's guide entries bring forward.
    static let mainWindowID = "main"

    /// The scene's window (SwiftUI names it after the scene's id).
    static func isMainWindow(_ window: NSWindow) -> Bool {
        window.identifier?.rawValue.hasPrefix(mainWindowID) == true
    }

    private func appWindow(_ services: MacAppServices) -> some View {
            // Never empty while `showOnboarding` is unset: modifiers on a Group go to its children,
            // so with none `.onAppear` never fires and the window stays blank.
            Group {
                if showOnboarding ?? !hasCompletedOnboarding {
                    OnboardingView {
                        hasCompletedOnboarding = true
                        showOnboarding = false
                    }
                } else {
                    ContentView()
                        .modifier(LaunchVoiceModifier(dispatcher: services.macOS.actionDispatcher,
                                                      restoring: services.macOS.openPanels.sessionLaunch.awaitingSessions))
                        .whatsNewPresenter()
                        .sessionActionFailureAlert(services.macOS.openPanels)
                }
            }
            .onAppear {
                if showOnboarding == nil {
                    showOnboarding = !hasCompletedOnboarding
                }
            }
            .environment(services.shared)
            .environment(services.shared.ttsService)
            .environment(services.shared.voiceManager)
            .environment(services.shared.certificateService)
            .environment(CloudSettingsService.shared)
            .environment(services.macOS)
            .environment(services.macOS.openPanels)
            .environment(services.macOS.annotationService)
            .environment(services.macOS.engineService)
            .environment(powerService)
            .environment(\.sparkleUpdater, PublisherConfig.hasUpdateFeed ? updaterController.updater : nil)
            .preferredColorScheme(appTheme.colorScheme)
            // The guide, over the window: every way into it opens this one sheet.
            .guideSheet()
            .task {
                // Only what is the window's: services, the sessions' restore and the power mode start
                // in init, as the window may never render when the app opens at login.
                setupWindowCloseProxy()
                // Launched at login: hide the window (the app stays in the Dock). A window created
                // later by a click in the Dock runs this .task with the flag already cleared.
                if appDelegate.shouldHideWindowForLoginLaunch() {
                    for window in NSApp.windows where !(window is NSPanel) {
                        window.orderOut(nil)
                    }
                }
            }
    }

    /// ⌃Tab and ⌃⇧Tab: the running sessions of every engine in the sidebar's order, the local
    /// engine's first; an offline engine's are skipped.
    private func switchToAdjacentSession(forward: Bool) {
        guard let services = services?.macOS else { return }
        let openPanels = services.openPanels
        let groups = services.macEngines.sidebarGroups(local: nil)
        let local = openPanels.sidebar.index.localCycleOrder(openPanels.mounted.map(\.id),
                                                                 in: openPanels.sidebar.projects)
        let order = groups.cycleOrder(localRunning: local)
        guard let next = MacSidebarGroups.adjacent(in: order, from: openPanels.selection.activeSessionId,
                                                   forward: forward) else { return }
        open(next, groups: groups, services: services)
    }

    /// ⌘⇧A: the next item of «Lo que te espera», of any connected engine.
    private func openNextNeedingAttention() {
        WaitingNavigation.shared.openNext()
    }

    private func open(_ sessionId: UUID, groups: MacSidebarGroups, services: MacOSServices) {
        if let group = groups.group(ofSession: sessionId), !group.isLocal {
            services.macEngines.openSession(sessionId, engine: group.id)
        } else {
            services.openPanels.selection.activeSessionId = sessionId
        }
    }

    private func closeCurrentSession() {
        guard let openPanels = services?.macOS.openPanels,
              let currentId = openPanels.selection.activeSessionId,
              let session = openPanels.mounted.first(where: { $0.id == currentId }) else { return }
        openPanels.closeSession(session)
    }
}

// MARK: - App Lifecycle Extension

extension KoeCodeApp {
    /// Installs the window delegate proxy that handles closing, over SwiftUI's own delegate.
    @MainActor
    func setupWindowCloseProxy() {
        let proxy = WindowCloseProxy()
        appDelegate.windowCloseProxy = proxy // Keeps a strong reference

        // Only the app's own windows, not a framework's such as Sparkle's.
        for window in NSApp.windows where !(window is NSPanel) && Self.isAppWindow(window) {
            proxy.original = window.delegate
            window.delegate = proxy
            window.collectionBehavior.insert(.fullScreenPrimary)
        }

        NotificationCenter.default.addObserver(
            forName: NSWindow.didBecomeMainNotification,
            object: nil,
            queue: .main
        ) { [weak proxy] notification in
            let window = notification.object as? NSWindow
            // `queue: .main` runs it on the main thread.
            MainActor.assumeIsolated {
                guard let proxy,
                      let window,
                      !(window is NSPanel),
                      !(window.delegate is WindowCloseProxy),
                      Self.isAppWindow(window) else { return }
                proxy.original = window.delegate
                window.delegate = proxy
                window.collectionBehavior.insert(.fullScreenPrimary)
            }
        }
    }

    /// Whether a window is the app's and not a third-party framework's. Sparkle uses plain NSWindows
    /// (bundle com.apple.AppKit) without SwiftUI content, so Apple's base classes must also hold it.
    /// Also used by AppDelegate.applicationShouldHandleReopen and the agents' notifications.
    static func isAppWindow(_ window: NSWindow) -> Bool {
        let windowBundle = Bundle(for: type(of: window))
        if windowBundle == Bundle.main {
            return true
        }
        let bundleId = windowBundle.bundleIdentifier ?? ""
        if bundleId.hasPrefix("com.apple."), let contentView = window.contentView {
            let viewType = String(describing: type(of: contentView))
            return viewType.contains("SwiftUI") || viewType.contains("NSHostingView")
        }
        return false
    }
}

// MARK: - Sparkle Environment Key

private struct SparkleUpdaterKey: EnvironmentKey {
    static let defaultValue: SPUUpdater? = nil
}

extension EnvironmentValues {
    var sparkleUpdater: SPUUpdater? {
        get { self[SparkleUpdaterKey.self] }
        set { self[SparkleUpdaterKey.self] = newValue }
    }
}

