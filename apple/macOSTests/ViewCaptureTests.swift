// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Captures of the Mac's sidebar and debug panel with the demo content
// (Shared/Models/DemoContent.swift), and of Settings › Agents and Settings ›
// Koe with the agent settings tests' catalogue, and of Koe's footprint, menu, history and
// messages, of «Lo que te espera» with Koe's escalation, of «New session», of the Plan tab (whole and with a step's detail), and of a
// remote engine's session's Web tab, and of the file explorer (a source file, a PDF in its tab, also with a search, and a
// large file's download), and of the whole window (on the recipes session's terminal, on Koe with its escalation, on a Plan tab and with its contract to approve open, on the shop's terminal, and on a session split into two and three panels), and of the chat's work thread, finished and working, and of the plan bar above the composer, and of the chat bar, and of the words being dictated above it, and of the status bar's usage, and of the welcome's «Your agents» and «Link your phone», and of the home with nothing open, and of «New project»'s question on trusting a folder, and of the project icon picker on its row, and of the project's MCP tab in a window, with the «…» menu of its local server open, and of the session's part of the window's bar with its title's menu open, and of a terminal open on another device, and of an image pasted in a remote one, and of the window whose agent's terminal went to another device, to compare a refactor's before and after by eye. Not a check: it only runs when KOECODE_CAPTURE_DIR names the
// folder for the PNGs (scripts/capture-views.sh passes it as
// TEST_RUNNER_KOECODE_CAPTURE_DIR), and only on the isolated test host,
// since the sidebar filter is a stored setting.

import AppKit
import KoeWire
import os
import PDFKit
import ScreenCaptureKit
import SwiftUI
import Testing
import WebKit
import UserNotifications
@testable import KoeCode

private enum CaptureFolder {
    static var url: URL? {
        ProcessInfo.processInfo.environment["KOECODE_CAPTURE_DIR"].map { URL(fileURLWithPath: $0, isDirectory: true) }
    }

    /// The whole window is shown on screen and taken from it (`captureWindow`): only in a macOS
    /// virtual machine of its own, never on the user's Mac, where the window and the activation
    /// would get in their way (scripts/capture-mac-window-vm.sh).
    static var onScreen: Bool { ProcessInfo.processInfo.environment["KOECODE_CAPTURE_ON_SCREEN"] == "1" }
}

@Suite("View captures", .serialized, .enabled(if: CaptureFolder.url != nil))
@MainActor
struct ViewCaptureTests {

    private static let filterKey = "sessionListFilter"
    private typealias Rig = AppWindowRig

    init() throws {
        try TestHostIsolation.require()
    }

    @Test func backgroundSubagents() throws {
        let working = SubagentActivity(agentId: "a", toolUseId: "", type: "Explore",
                                       description: "Revisar la paginación", currentTool: "Read", toolCount: 8)
        let done = SubagentActivity(agentId: "b", toolUseId: "", type: "general-purpose",
                                    description: "Comprobar las traducciones", toolCount: 12, isRunning: false)
        for (appearance, suffix) in Self.appearances {
            for (device, width) in [("mac", 640.0), ("compact", 390.0)] {
                let view = VStack(alignment: .leading, spacing: 12) {
                    SharedChatBubbleView(message: .subagentCard(working))
                    SharedChatBubbleView(message: .subagentCard(done))
                }.padding()
                try capture(view, size: CGSize(width: width, height: 240),
                            name: "\(device)-subagents-\(suffix)", appearance: appearance)
            }
        }
    }

    @Test func sidebar() throws {
        // «Lo que te espera» as the engine fills it: its counter on every filter, and its rows.
        DemoContent.fillWaiting()
        defer { EngineWaitingBoard.shared.forget(DemoContent.Ids.mac) }
        try withCleanStore {
            let rig = try Rig()
            for filter in SharedSessionListFilter.allCases {
                UserDefaults.standard.set(filter.rawValue, forKey: Self.filterKey)
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 640), name: "mac-sidebar-\(filter.rawValue)")
            }
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            rig.services.openPanels.sidebar.selectedProjectId = DemoContent.Ids.recipesProject
            try capture(rig.sidebar(), size: CGSize(width: 300, height: 640), name: "mac-sidebar-in-project")
        }
    }

    /// The window's session title, light and dark: Koe's, with its fox, and a project's session, with its icon.
    @Test func sessionTitles() throws {
        let koe = SessionTitleData(id: DemoContent.Ids.koe, name: L10n.orchestratorSessionName, isKoe: true)
        let recipes = SessionTitleData(id: DemoContent.Ids.recipes, name: DemoText.Names.recipes, projectId: DemoContent.Ids.recipesProject,
                                       projectName: DemoText.Names.recipes, projectIconName: "fork.knife", projectColorHex: "#FF9500")
        for (appearance, suffix) in Self.appearances {
            for (title, name) in [(koe, "koe"), (recipes, "recipes")] {
                try capture(SessionTitleLabel(session: title, showsChevron: false).padding(.horizontal, 16),
                            size: CGSize(width: 320, height: 52), name: "mac-session-title-\(name)-\(suffix)",
                            appearance: appearance)
            }
        }
    }

    @Test func debugPanel() throws {
        let appState = AppState()
        DemoContent.fill(appState, recipesWorking: false)
        let machines = DemoContent.stateMachines(appState: appState)
        let panel = DebugPanelView(
            voiceAdapter: machines.voice,
            sessionId: machines.sessionId,
            audioController: machines.audioRoute,
            onClose: {}
        )
        try capture(panel, size: CGSize(width: 250, height: 1400), name: "mac-debug-panel")
    }

    private func requestAgentCaptureActivation() throws -> URL {
        let folder = try #require(CaptureFolder.url)
        let request = folder.appendingPathComponent(".agent-host")
        try String(ProcessInfo.processInfo.processIdentifier).write(to: request, atomically: true, encoding: .utf8)
        return request
    }

    @Test func addAgentStates() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        let catalog = EngineAgentCatalog(list: EngineAgentCatalogList(agents: []))
        let error = EngineText.display(TextType(code: "agent_not_acp", args: ["agent": .string("Atlas")],
                                                text: "Atlas did not respond as an ACP agent."))
        for (appearance, suffix) in Self.appearances {
            for (name, failure, checking) in [("anadir", nil, false), ("comprobando", nil, true), ("fallo", error, false)] {
                let sheet = AddAgentSheet(catalog: catalog, engine: "Estudio", error: failure, isAdding: checking)
                try await capture(sheet, size: CGSize(width: 420, height: checking ? 90 : (failure == nil ? 260 : 170)),
                                  name: "mac-\(name)-\(suffix)", appearance: appearance,
                                  settle: .milliseconds(500), active: true)
            }
        }
    }

    @Test(.timeLimit(.minutes(3))) func mcpSettings() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        for (appearance, suffix) in Self.appearances {
            for scene in ["mcpList", "mcpPaste", "mcpEdit", "mcpReview", "mcpMany", "mcpAdded",
                          "mcpError", "mcpPending", "mcpLegacy", "mcpOffline", "mcpDestination", "mcpRemove"] {
                let view = MCPSettingsDemo(scene: scene)
                let size = view.showsSheet ? CGSize(width: 540, height: view.isEditor ? 600 : 390) : CGSize(width: 550, height: 730)
                try await capture(view, size: size, name: "mac-\(scene)-\(suffix)", appearance: appearance,
                                  settle: .milliseconds(500), active: true, captureSheet: scene == "mcpRemove")
            }
        }
    }

    @Test(.timeLimit(.minutes(3))) func agentSettings() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        let rig = try Rig()
        let client = try await koeClient()
        let koe = KoeAutonomySettings(engine: { client })
        rig.services.koeSettings = koe
        try await waitUntil(5, "Koe's agent") { koe.koeAgent != nil }
        var agents = AgentSettingsPageTests.catalogue
        agents[0].efforts = [PlanModelOption(value: "low", displayName: "Low"),
                             PlanModelOption(value: "high", displayName: "High")]
        agents[3].name = "Atlas"
        agents[3].limitations = nil
        agents[3].command = "atlas"
        agents[3].args = ["acp"]
        agents[4].unavailable = nil
        agents[4].installURL = "https://github.com/google-gemini/gemini-cli"
        let catalog = EngineAgentCatalog(list: EngineAgentCatalogList(agents: agents))
        let settings = EngineAgentSettings(settings: AgentSettingsPageTests.settings)
        let local = SettingsEngine(id: MacEngines.localKey, name: L10n.enginesThisComputer, state: .connected)
        let studio = SettingsEngine(id: UUID(), name: "Estudio", state: .connected)
        let laptop = SettingsEngine(id: UUID(), name: "Portátil", state: .offline(nil))
        let engines = [local, studio, laptop]
        for (appearance, suffix) in Self.appearances {
            for (name, list, open) in [("uno", [local], [String]()), ("varios", engines, [String]()),
                                       ("abierto", engines, ["claude_code"]),
                                       ("dos", engines, ["claude_code", "opencode"])] {
                let view = AgentsEngineSettingsView(catalog: catalog, settings: settings, engines: list,
                    selection: .constant(list.count == 1 ? local.id.uuidString : studio.id.uuidString),
                    expanded: Set(open))
                try await capture(view.environment(rig.services), size: CGSize(width: 550, height: CGFloat(950 + open.count * 260)),
                                  name: "mac-\(name)-\(suffix)", appearance: appearance, settle: .milliseconds(500), active: true)
            }
            let offline = UnavailableAgentsView(current: laptop, engines: engines, selection: .constant(laptop.id.uuidString))
            try await capture(offline, size: CGSize(width: 550, height: 240), name: "mac-offline-\(suffix)",
                              appearance: appearance, settle: .milliseconds(500), active: true)
        }
        await client.disconnect()
    }

    /// A session's terminal while it is open on another device (an iPad), in its place: the
    /// device, «Abierta en …», why, and «Abrir aquí»; and without a device's name, as an engine
    /// that knows none leaves it. On the terminal's own dark colours, light and dark.
    @Test func terminalOpenElsewhere() throws {
        let ipad = TerminalDevice(name: "iPad de Ana", kind: .ipad, isTablet: true)
        for (appearance, suffix) in Self.appearances {
            try capture(TerminalOpenElsewhereView(device: ipad) {}, size: CGSize(width: 900, height: 560),
                        name: "mac-terminal-open-elsewhere-\(suffix)", appearance: appearance)
            try capture(TerminalOpenElsewhereView(device: nil) {}, size: CGSize(width: 900, height: 560),
                        name: "mac-terminal-open-elsewhere-unnamed-\(suffix)", appearance: appearance)
        }
    }

    /// An image pasted in the terminal of a session on another computer: on its way, and refused by
    /// an engine from before the call. At the Mac's width and at the iPhone's.
    @Test func terminalImagePaste() throws {
        let folder = try #require(CaptureFolder.url)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let failed = EngineNotices()
        failed.showFailure(L10n.engineRemedyUpdateEngine, engineID: "engine", engineName: "Studio")
        for (appearance, suffix) in Self.appearances {
            for (device, size) in [("mac", CGSize(width: 900, height: 560)), ("compact", CGSize(width: 390, height: 640))] {
                let terminal = VStack(alignment: .leading, spacing: 0) {
                    Text(verbatim: "❯ ").font(.custom("Menlo", size: 13)).foregroundStyle(Color(white: 0.9)).padding(12)
                    Spacer()
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color(red: 0.102, green: 0.102, blue: 0.118))
                let states = [("pasting", AnyView(terminal.pastingImages(true))),
                              ("refused", AnyView(terminal.engineNotices(failed)))]
                for (state, view) in states {
                    // As the window server draws it: caching the view leaves the glass out.
                    let window = NSWindow(contentRect: CGRect(origin: .zero, size: size), styleMask: [.borderless],
                                          backing: .buffered, defer: false)
                    window.isReleasedWhenClosed = false
                    window.appearance = NSAppearance(named: appearance)
                    window.contentView = NSHostingView(rootView: view.frame(width: size.width, height: size.height))
                    defer { window.orderOut(nil) }
                    let png = try #require(Self.composited(window)?.representation(using: .png, properties: [:]))
                    try png.write(to: folder.appendingPathComponent("\(device)-terminal-image-\(state)-\(suffix).png"))
                }
            }
        }
    }

    @Test func notificationSettings() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let folder = try #require(CaptureFolder.url)
        let request = folder.appendingPathComponent(".notification-host")
        try String(ProcessInfo.processInfo.processIdentifier).write(to: request, atomically: true, encoding: .utf8)
        defer { try? FileManager.default.removeItem(at: request) }
        let switches = EngineAlertSwitches()
        let demo = AlertSettings(needsYou: true, planFinished: true, koeMessage: true, turnEnded: false)
        switches.received(demo, from: UUID()) { _ in demo }
        for (appearance, suffix) in Self.appearances {
            for (status, name) in [(UNAuthorizationStatus.authorized, "settingsNotifications"),
                                   (.notDetermined, "notificationsPending"), (.denied, "notificationsDenied")] {
                let delivery = DeviceAlertTest(devices: [.init(deviceID: "one", name: "iPhone", provider: .apns),
                                                         .init(deviceID: "two", name: "Pixel", provider: .fcm)],
                                               outcome: .init(pushDeliveries: [.init(deviceID: "one", result: "sent"),
                                                                               .init(deviceID: "two", result: "no_permit")]))
                try await capture(SharedNotificationSettingsView(switches: switches, demoStatus: status,
                                                                  demoDelivery: delivery),
                                  size: CGSize(width: 550, height: 850), name: "mac-\(name)-\(suffix)",
                                  appearance: appearance, settle: .seconds(1), active: true,
                                  prepare: { view in
                                      try #require(NSApp.isActive && view.window?.isKeyWindow == true)
                                  })
            }
        }
    }

    @Test func generalSettings() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let rig = try Rig()
        var values = AgentSettingsPageTests.settings
        values.restoreSessions = true
        values.startOnUse = true
        let settings = try #require(rig.services.openPanels.engineHost?.agentSettings)
        settings.apply(.list(EngineAgentSettingsState(settings: values)))
        settings.apply(.status(.ready))
        let suite = "general-capture-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let general = GeneralSettingsView()
            .environment(CloudSettingsService.shared)
            .environment(rig.services.shared.ttsService)
            .environment(rig.services.openPanels)
            .environment(PowerManagementService())
            .defaultAppStorage(defaults)
        let conversation = SharedConversationSettingsView()
            .environment(CloudSettingsService.shared)
            .environment(rig.services.shared.ttsService)
        for (appearance, suffix) in Self.appearances {
            defaults.set(suffix, forKey: "appTheme")
            try await capture(general, size: CGSize(width: 550, height: 590), name: "mac-settings-general-\(suffix)",
                        appearance: appearance, settle: .seconds(2), active: true)
            try await capture(conversation, size: CGSize(width: 550, height: 1390), name: "mac-settings-conversation-\(suffix)",
                        appearance: appearance, settle: .seconds(2), active: true)
        }
    }

    /// Settings' categories in the sidebar and Settings › Engines with this computer's engine
    /// and two made-up paired engines, light and dark: every engine is listed alike, each with
    /// its state and nothing else under it. The engines live in an isolated registry, never in
    /// the developer's `remote_engines.json`.
    @Test(.timeLimit(.minutes(3))) func settingsAndEngines() async throws {
        try await engineScenes()
    }

    @Test(.timeLimit(.minutes(3))) func addEngineLight() async throws {
        try await engineScenes(addAppearance: .aqua)
    }

    @Test(.timeLimit(.minutes(3))) func addEngineDark() async throws {
        try await engineScenes(addAppearance: .darkAqua)
    }

    private func engineScenes(addAppearance: NSAppearance.Name? = nil) async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("engines-captures-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let suite = "engines-captures-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { UserDefaults().removePersistentDomain(forName: suite) }
        let pins = CertificateService(isolatedTrustedDevicesAt: folder.appendingPathComponent("pins.json"))
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: folder.appendingPathComponent("remote_engines.json"),
                                                      defaults: defaults, tailcatCredentials: .inMemory()))
        for (name, host) in [("Home server", "home-server.local"), ("Office Linux", "office-linux.local")] {
            registry.add(PairedMac(id: UUID(), name: name, localHost: host, remoteHost: nil, port: 7443,
                                   deviceId: UUID(), addedAt: Date(timeIntervalSince1970: 1_800_000_000)))
        }
        let rig = try Rig()
        rig.services.macEngines = MacEngines(appState: rig.services.appState, registry: registry, pins: pins,
                                             client: ClientInfo(kind: .macApp, deviceName: "Test Mac",
                                                                appVersion: "test")) { .missing }
        var configuration = rig.services.engineService.configuration
        configuration.agent = EngineAgentDouble(status: .enabled)
        let service = EngineService(configuration: configuration)
        let stub = FakeEngine()
        let devices = [PairedDevice(deviceID: "one", name: "iPhone", pairedAt: 0, connected: true),
                       PairedDevice(deviceID: "two", name: "iPad", pairedAt: 0,
                                    lastSeenAt: Int64(Date().addingTimeInterval(-3600).timeIntervalSince1970 * 1000), connected: false)]
        let identity = EngineInfo(engineID: "demo", engineName: "Mini", kind: .macAppBundled,
                                  os: "darwin", arch: "arm64", engineVersion: "2.1.0")
        stub.rpcResponder = { rpc in
            if rpc.method == RPCMethods.EngineInfo.name {
                return RPCResult(id: rpc.id, RPCMethods.EngineInfo.self, result: .init(
                    engine: identity, capabilities: [], fingerprint: String(repeating: "7f42bc81fe2915c3", count: 4)))
            }
            guard rpc.method == RPCMethods.DeviceList.name else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.DeviceList.self, result: .init(devices: devices))
        }
        let client = EngineClient(configuration: stub.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        service.showForCaptures(Self.connected, client: client)
        let manager = rig.services.openPanels
        if manager.engineHost == nil { manager.engineHost = EngineSessionHost(service: service) }
        manager.engineHost?.engineName.apply(.list(EngineNameState(name: "Mini", color: .blue)))
        rig.services.engineDevices = EngineDevicesModel(engine: { client })
        service.settings.connected(client, generation: 1, id: "demo")
        service.settings.confirm(LocalNetworkStatus(enabled: true, tcp: .init(state: .listening),
            addresses: [.init(kind: .shortName, host: "mini.local", port: 8765),
                        .init(kind: .ip, host: "192.0.2.20", port: 8765)]), generation: 1)
        service.settings.confirm(RemoteStatus(enabled: true, state: .running, forwardNodeKey: "",
                                             relay: .init(kind: .koecode)), generation: 1)
        rig.services.engineService.showForCaptures(Self.connected, client: client)
        let engines = EnginesSettingsView()
            .environment(rig.services)
            .environment(service)
            .environment(rig.services.openPanels)
        for (appearance, suffix) in Self.appearances {
            if addAppearance == nil {
                registry.setProState(.signedOut)
                // The one-time notice would take focus from the engine page.
                registry.acknowledgeHiddenEngines()
                let remote = try #require(registry.hiddenMacs.first)
                try await captureSettings(rig, .engines, engine: remote.id, service: service,
                                          name: "mac-engineNeedsPro-\(suffix)", appearance: appearance)
                registry.setProState(.pro)
                try capture(rig.sidebar(.settings), size: CGSize(width: 300, height: 640),
                            name: "mac-settings-sidebar-\(suffix)", appearance: appearance)
                try await captureSettings(rig, .help, name: "mac-settings-help-\(suffix)", appearance: appearance)
                try await capture(engines, size: CGSize(width: 640, height: 420), name: "mac-settings-engines-\(suffix)",
                            appearance: appearance, settle: .milliseconds(500), active: true)
                try await captureSettings(rig, .engines, engine: MacEngines.localKey, service: service,
                                          name: "mac-own-\(suffix)", appearance: appearance)
                continue
            }
            guard appearance == addAppearance else { continue }
            let browser = MacBrowser()
            browser.showForScreenshots([.init(id: "studio", name: "Estudio", endpoint: .service(
                name: "Estudio", type: "_koecode._tcp", domain: "local.", interface: nil))])
            let add = AddEngineSheet(flow: rig.services.macEngines.pairingFlow, browser: browser)
            try await captureEngineSheet(add, rig: rig, service: service, name: "mac-add-\(suffix)", appearance: appearance)
            for name in ["manual", "link", "connecting", "failed", "identity", "success", "pin", "wrong", "limit", "search", "empty"] {
                let empty = MacBrowser()
                empty.showForScreenshots([])
                let view = AddEngineSheet(flow: rig.services.macEngines.pairingFlow, browser: empty,
                                          scene: PairingScene(name: name))
                try await captureEngineSheet(view, rig: rig, service: service, name: "mac-add-\(name)-\(suffix)",
                                             appearance: appearance, settle: name == "empty" ? .seconds(4) : .seconds(1))
            }
        }
    }

    /// Koe's decision history, grouped chat notice and agent change confirmation.
    @Test func koeSettingsAndHistory() async throws {
        let notice = ChatMessage(text: (1...3).map { "Plan \($0) «Pagos \($0)»\n- #\($0) Checkout: bloqueada, espera tu respuesta" }
                                    .joined(separator: "\n\n"),
                                 type: .peer(name: L10n.appName, outgoing: false))
        for (appearance, suffix) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
            try capture(AutonomyLogView(items: Self.historyItems, hasMore: false, isLoading: false, error: nil,
                                        onLoadMore: {}, onGoToSession: { _ in }, onDisagree: { _, _ in }),
                        size: CGSize(width: 560, height: 640), name: "mac-koe-history-\(suffix)", appearance: appearance)
            try capture(VStack { SharedChatBubbleView(message: notice); Spacer() }.padding(),
                        size: CGSize(width: 520, height: 360), name: "mac-chat-grouped-notice-\(suffix)",
                        appearance: appearance)
            try captureAgentConfirmation(agent: "Codex", name: "mac-settings-koe-agent-dialog-\(suffix)",
                                         appearance: appearance)
        }
    }

    /// Koe's footprint and «Lo que te espera», light and dark: the session list with a session
    /// Koe carries, «Lo que te espera» with its counter, Koe's escalation open, a session title
    /// with the fox, Koe's message in a chat and Koe's menu.
    @Test func koeFootprintAndWaiting() throws {
        DemoContent.fillWaiting()
        defer { EngineWaitingBoard.shared.forget(DemoContent.Ids.mac) }
        let escalation = try #require(EngineWaitingBoard.shared.items.first { $0.isEscalation })
        let decision = DemoContent.escalation(at: Date().addingTimeInterval(-120))
        let koeMessage = try #require(DemoContent.koeMessageConversation.first { $0.isFromKoe })
        let footprinted = SessionTitleData(id: DemoContent.Ids.travel, name: DemoText.Names.travel,
                                           projectId: DemoContent.Ids.travelProject, projectName: DemoText.Names.travel,
                                           projectIconName: "airplane", projectColorHex: "#34C759",
                                           hasKoeFootprint: true)
        let menu = KoeMenuEntries(isPaused: false, setPaused: { _ in }, openLog: {}, openKnowledge: {}, openAbout: {})
        try withCleanStore {
            let rig = try Rig()
            for (appearance, suffix) in Self.appearances {
                // «Activas» and the travel project show the footprinted session's own row, with the fox.
                rig.services.openPanels.sidebar.selectedProjectId = nil
                for filter in [SharedSessionListFilter.projects, .active, .inbox] {
                    UserDefaults.standard.set(filter.rawValue, forKey: Self.filterKey)
                    try capture(rig.sidebar(), size: CGSize(width: 300, height: 640),
                                name: "mac-sidebar-\(filter.rawValue)-\(suffix)", appearance: appearance)
                }
                UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
                rig.services.openPanels.sidebar.selectedProjectId = DemoContent.Ids.travelProject
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 640),
                            name: "mac-sidebar-footprint-project-\(suffix)", appearance: appearance)
                rig.services.openPanels.sidebar.selectedProjectId = nil
                try capture(EscalationDetailView(item: escalation, decision: decision, onClose: {}),
                            size: CGSize(width: 480, height: 640), name: "mac-escalation-\(suffix)",
                            appearance: appearance)
                try capture(SessionTitleLabel(session: footprinted, showsChevron: false).padding(.horizontal, 16),
                            size: CGSize(width: 320, height: 52), name: "mac-session-title-footprint-\(suffix)",
                            appearance: appearance)
                try capture(VStack { SharedChatBubbleView(message: koeMessage); Spacer() }.padding(),
                            size: CGSize(width: 560, height: 160), name: "mac-chat-koe-message-\(suffix)",
                            appearance: appearance)
                // A menu cannot be opened off screen: its items, as the menu lists them.
                let items = VStack(alignment: .leading, spacing: 10) { KoeMenuContent(entries: menu) }
                    .buttonStyle(.borderless)
                    .padding(14)
                    .background(RoundedRectangle(cornerRadius: 10).fill(.background))
                    .padding()
                try capture(items, size: CGSize(width: 280, height: 190), name: "mac-koe-menu-\(suffix)",
                            appearance: appearance)
            }
        }
    }

    /// The whole window, light and dark, as the website shows the Mac: the session list by
    /// projects with Koe's footprint and the counter of «What's waiting for you», the recipes
    /// session's agent, Claude Code, at work in its terminal, in voice mode, a connected engine
    /// and iPhone, with the window's own bar (its traffic lights, title and toolbar).
    /// In English for the website: scripts/capture-views.sh's KOECODE_CAPTURE_LANGUAGE=en.
    @Test func mainWindow() async throws {
        try await captureWholeWindow(session: DemoContent.Ids.recipes,
                                     terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: Self.appearances.map { WindowCapture($0.0, "mac-window-\($0.1)") }) { rig in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            rig.services.appState.voiceFSMState = .listeningReady
        }
    }

    /// The session's part of the window's bar on the recipes session, light and dark: the title,
    /// a button that opens the session's menu, and the view button paired with clear context after
    /// it, on the agent's terminal and, mac-title-bar-chat-*, on its chat. On
    /// the capture VM's screen (scripts/capture-mac-window-vm.sh) also the title's menu open (a
    /// menu cannot be opened off screen), mac-title-menu-*, and the bar with the sidebar hidden,
    /// mac-title-sidebar-hidden-*.
    @Test func sessionTitleBar() async throws {
        final class Failure { var error: Error? }
        let failure = Failure()
        var captures: [WindowCapture] = []
        for (appearance, suffix) in Self.appearances {
            captures.append(WindowCapture(appearance, "mac-title-bar-\(suffix)", onScreen: { window in
                do {
                    for part in MacTitlePart.allCases {
                        try Self.captureTitlePopover(part, in: window, name: "mac-title-\(part.rawValue)-menu-\(suffix)")
                    }
                } catch {
                    failure.error = error
                }
            }))
            if CaptureFolder.onScreen {
                captures.append(WindowCapture(appearance, "mac-title-sidebar-hidden-\(suffix)", onScreen: { window in
                    Self.hideSidebar(of: window)
                }))
            }
        }
        // Last, the same bar on the session's chat: the view button then points at the terminal.
        for (appearance, suffix) in Self.appearances {
            captures.append(WindowCapture(appearance, "mac-title-bar-chat-\(suffix)") { rig, _ in
                rig.services.appState.updateSession(DemoContent.Ids.recipes) {
                    $0.messages = DemoContent.conversation
                    $0.agentTerminalOpenOn = nil
                }
            })
        }
        try await captureWholeWindow(session: DemoContent.Ids.recipes,
                                     terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
        if let error = failure.error { throw error }
    }

    /// Opens the popover of the title's `part` and takes the window with it from the screen,
    /// then closes it. The part is a SwiftUI button, which a synthetic click does not press on
    /// the capture machine: it opens on the part's own notification for captures. The popover
    /// is a window of its own, over the main one, inside the shot's area.
    private static func captureTitlePopover(_ part: MacTitlePart, in window: NSWindow, name: String) throws {
        func popovers() -> [NSWindow] {
            NSApp.windows.filter { $0 !== window && $0.isVisible && String(describing: type(of: $0)).contains("Popover") }
        }
        NotificationCenter.default.post(name: MacTitlePart.openForCaptures, object: part.rawValue)
        let openBy = Date().addingTimeInterval(5)
        while popovers().isEmpty, Date() < openBy {
            runWithEvents(for: 0.2)
        }
        let shown = popovers()
        #expect(!shown.isEmpty, "the \(part.rawValue) part's popover did not open")
        // Its arrow's and its contents' fade in.
        runWithEvents(for: 1)
        print("ViewCaptureTests: the \(part.rawValue) part's popover \(shown.map { "\($0.frame)" })")
        let png = try screenImage(of: window)
        try png.write(to: try #require(CaptureFolder.url).appendingPathComponent("\(name).png"))
        NotificationCenter.default.post(name: MacTitlePart.openForCaptures, object: nil)
        let closeBy = Date().addingTimeInterval(5)
        while !popovers().isEmpty, Date() < closeBy {
            runWithEvents(for: 0.2)
        }
        runWithEvents(for: 0.5)
    }

    /// Hides the window's sidebar as «Hide Sidebar» does (`toggleSidebar:` to the window's split
    /// view controller, SwiftUI's), without its animation: on the capture VM's screen an
    /// animated collapse never moves, the item collapsed and the sidebar still in its place.
    private static func hideSidebar(of window: NSWindow) {
        func controller(in view: NSView) -> (NSSplitViewController, NSSplitViewItem)? {
            if let split = view as? NSSplitView {
                var responder: NSResponder? = split.delegate as? NSResponder ?? split.nextResponder
                while let next = responder {
                    if let controller = next as? NSSplitViewController,
                       let item = controller.splitViewItems.first(where: { $0.behavior == .sidebar }) {
                        return (controller, item)
                    }
                    responder = next.nextResponder
                }
            }
            return view.subviews.lazy.compactMap(controller).first
        }
        guard let (controller, sidebar) = window.contentView?.superview.flatMap(controller) else {
            print("ViewCaptureTests: no sidebar in the window")
            return
        }
        func still() {
            NSAnimationContext.runAnimationGroup { context in
                context.duration = 0
                context.allowsImplicitAnimation = false
                controller.splitView.layoutSubtreeIfNeeded()
            }
        }
        NSAnimationContext.runAnimationGroup { context in
            context.duration = 0
            context.allowsImplicitAnimation = false
            controller.toggleSidebar(nil)
        }
        still()
        runWithEvents(for: 0.5)
        if sidebar.viewController.view.frame.width > 0 {
            NSAnimationContext.runAnimationGroup { context in
                context.duration = 0
                context.allowsImplicitAnimation = false
                sidebar.isCollapsed = false
                sidebar.isCollapsed = true
            }
            still()
            runWithEvents(for: 0.5)
        }
        let view = sidebar.viewController.view
        print("ViewCaptureTests: sidebar collapsed \(sidebar.isCollapsed), its view \(view.convert(view.bounds, to: nil)),",
              "hidden \(view.isHiddenOrHasHiddenAncestor)")
    }

    /// The website's voice demo, dark: one turn of the recipes session in voice mode, in its
    /// terminal. The user speaking (the words recognized so far over the bar, «Finish» green
    /// with its meter) over the session's earlier work; Claude Code at work on it, the tests
    /// running; its answer read out loud («Finish» orange, with skip); and, in the chat, the
    /// session's question that Koe hands the user with its recommendation (only the chat's card
    /// carries Koe's note: the terminal shows Claude Code's own question).
    @Test func voiceDemo() async throws {
        let moment = OSAllocatedUnfairLock(initialState: DemoContent.RecipesMoment.listening)
        let request = try #require(DemoContent.conversation.first { if case .user = $0.type { true } else { false } }).text
        let recipes = DemoContent.Ids.recipes
        func at(_ next: DemoContent.RecipesMoment, _ voice: VoiceConversationState, level: Float = 0,
                redraw: () -> Void) {
            moment.withLock { $0 = next }
            redraw()
            AudioLevelState.shared.level = level
            LiveTranscript.shared.follow(voice)
        }
        defer {
            AudioLevelState.shared.level = 0
            LiveTranscript.shared.sent()
        }
        try await captureWholeWindow(
            session: recipes,
            terminal: { cols, rows, english in
                DemoContent.recipesTerminal(cols: cols, rows: rows, english: english, at: moment.withLock { $0 })
            },
            captures: [
                WindowCapture(.darkAqua, "mac-demo-1-listening-dark") { rig, redraw in
                    at(.listening, .capturing, level: 0.6, redraw: redraw)
                    rig.services.appState.voiceFSMState = .capturing
                    rig.services.appState.isSpeechDetected = true
                    LiveTranscript.shared.update(request)
                    rig.services.appState.updateSession(recipes) {
                        $0.isProcessing = false
                        $0.currentToolName = nil
                    }
                },
                WindowCapture(.darkAqua, "mac-demo-2-working-dark") { rig, redraw in
                    LiveTranscript.shared.sent()
                    at(.working, .waitingForAgent, redraw: redraw)
                    rig.services.appState.voiceFSMState = .waitingForAgent
                    rig.services.appState.isSpeechDetected = false
                    rig.services.appState.updateSession(recipes) {
                        $0.isProcessing = true
                        $0.currentToolName = "Bash"
                    }
                },
                WindowCapture(.darkAqua, "mac-demo-3-answering-dark") { rig, redraw in
                    at(.answered, .speaking, level: 0.45, redraw: redraw)
                    rig.services.appState.voiceFSMState = .speaking
                    rig.services.appState.updateSession(recipes) {
                        $0.isProcessing = false
                        $0.currentToolName = nil
                    }
                },
                WindowCapture(.darkAqua, "mac-demo-4-koe-dark") { rig, redraw in
                    at(.answered, .awaitingPermission, redraw: redraw)
                    rig.services.appState.voiceFSMState = .awaitingPermission
                    // The chat up to the answer, and the question Koe hands the user with its note.
                    let answer = DemoContent.conversation.lastIndex { $0.text.contains("42") } ?? 8
                    rig.services.appState.updateSession(recipes) {
                        $0.agentTerminalOpenOn = nil
                        $0.messages = Array(DemoContent.conversation.prefix(through: answer))
                        $0.isWaitingPermission = true
                        $0.pendingPermissionTool = "AskUserQuestion"
                        $0.pendingAskUserQuestion = DemoContent.question
                        $0.engineState = .waiting(.question)
                        $0.pendingRequestRouting = PendingRequestRouting(route: "user", routedAt: 2_000,
                                                                         koeNote: DemoContent.koeNote)
                    }
                },
            ]) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
    }

    /// The whole window on Koe, dark, for the website: the active sessions, the recipes session
    /// and the travel blog with Koe's footprint, Koe's terminal (what the plans did overnight; it
    /// sent both sessions their next step and left the release to the user), and Koe's
    /// escalation open over the window, with its recommendation. The escalation is taken on a
    /// screen only (scripts/capture-mac-window-vm.sh): off screen the sheet is not presented,
    /// since it would come up on the screen.
    @Test func koeWindow() async throws {
        defer { WaitingNavigation.shared.escalation = nil }
        let capture = WindowCapture(.darkAqua, "mac-koe-dark") { _, _ in
            guard CaptureFolder.onScreen,
                  let escalation = EngineWaitingBoard.shared.items.first(where: { $0.isEscalation }),
                  let decision = escalation.alert.decisionID else { return }
            WaitingNavigation.shared.escalation = .init(engineID: escalation.engineID, decisionID: decision)
        }
        try await captureWholeWindow(session: DemoContent.Ids.koe, terminal: DemoContent.koeTerminal,
                                     captures: [capture]) { rig in
            UserDefaults.standard.set(SharedSessionListFilter.active.rawValue, forKey: Self.filterKey)
            // «Active» lists what the engine runs.
            let manager = rig.services.openPanels
            manager.sidebar.running = Set(manager.sidebar.sessions.filter(\.isRunning).map(\.id))
            rig.services.appState.updateSession(DemoContent.Ids.recipes) { $0.hasKoeFootprint = true }
        }
    }

    /// The whole window on the recipes session's Plan tab, light and dark: its plan «Shared
    /// shopping list» at work (DemoContent.recipesStepPlan), as the iPhone's and the iPad's
    /// plan scene shows it.
    @Test func planWindow() async throws {
        try await captureWholeWindow(session: DemoContent.Ids.recipes, terminal: nil,
                                     captures: Self.appearances.map { WindowCapture($0.0, "mac-plan-\($0.1)") }) { rig in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            rig.services.projectData.plans(for: DemoContent.Ids.recipesProject).showForDemo([DemoContent.recipesStepPlan()])
            Self.showPanels(Self.panels(.plan), of: DemoContent.Ids.recipes, in: rig)
        }
    }

    /// The whole window on the recipes session's Plan tab, dark, for the website: its plan made of
    /// steps «Shared shopping list» at work (DemoContent.recipesStepPlan), with its first block
    /// done and reviewed twice, the apps' sync building in parallel and the sharing's contract
    /// waiting for approval. And the same window with that contract open in the panel beside the
    /// steps, its criteria with how each is checked and the buttons to approve it or ask for changes:
    /// on a screen only (scripts/capture-mac-window-vm.sh), since off screen the window's tasks, the
    /// one that opens it among them, do not go on while it is drawn (planStepPanel is off screen).
    @Test func planStepsWindow() async throws {
        let plan = DemoContent.recipesStepPlan()
        let waiting = try #require(plan.steps?.first { $0.stop != nil })
        let openStepKey = "KoeScreenshotPlanStep"
        defer { UserDefaults.standard.removeObject(forKey: openStepKey) }
        let contract = WindowCapture(.darkAqua, "mac-plan-steps-contract-dark") { _, _ in
            UserDefaults.standard.set(waiting.id, forKey: openStepKey)
        }
        let captures = [WindowCapture(.darkAqua, "mac-plan-steps-dark")] + (CaptureFolder.onScreen ? [contract] : [])
        try await captureWholeWindow(session: DemoContent.Ids.recipes, terminal: nil, captures: captures) { rig in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            rig.services.projectData.plans(for: DemoContent.Ids.recipesProject).showForDemo([plan])
            Self.showPanels(Self.panels(.plan), of: DemoContent.Ids.recipes, in: rig)
        }
    }

    /// The whole window on the online shop's session, light, for the website's downloads: its
    /// agent, Claude Code, adding Stripe Checkout in its terminal (DemoContent.shopTerminal).
    @Test func shopWindow() async throws {
        try await captureWholeWindow(session: DemoContent.Ids.shop, terminal: DemoContent.shopTerminal,
                                     captures: [WindowCapture(.aqua, "mac-shop-terminal-light")]) { rig in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            // At work on the deploy it was asked for, not yet asking for its permission.
            rig.services.appState.updateSession(DemoContent.Ids.shop) {
                $0.isWaitingPermission = false
                $0.pendingPermissionTool = nil
                $0.pendingPermissionMessage = nil
                $0.isProcessing = true
                $0.currentToolName = "Bash"
            }
        }
    }

    /// The recipes session after another device (an iPad) took its agent's terminal: the window
    /// back on the session's chat, with Terminal in the bar to take it back, light and dark. The
    /// engine says whose the terminal is (`agent_terminal_open_on`).
    @Test func terminalToAnotherDevice() async throws {
        let captures = Self.appearances.map { appearance, suffix in
            WindowCapture(appearance, "mac-terminal-to-another-device-\(suffix)") { rig, _ in
                rig.services.appState.updateSession(DemoContent.Ids.recipes) {
                    $0.agentTerminalOpenOn = Self.otherDevice
                }
            }
        }
        try await captureWholeWindow(session: DemoContent.Ids.recipes, terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
    }

    /// The whole window on the recipes session split into panels, light and dark: the agent alone
    /// (no focus border); two side by side (the agent, Files on the right); three (the agent on the
    /// left, Files over Tasks on the right) with the focus on Tasks; and four in three levels (the
    /// agent on the left, Files over Tasks beside Contexto on the right) with the focus on Files.
    /// Each split at its default shares.
    @Test func panelsWindow() async throws {
        let recipes = DemoContent.Ids.recipes
        let three: PanelLayout = {
            var layout = Self.panels(.agent, .files, .tasks)
            layout.moveFocus(to: layout.leaves[2].id)
            return layout
        }()
        let four: PanelLayout = {
            var layout = Self.fourPanels
            layout.moveFocus(to: layout.leaves[1].id)
            return layout
        }()
        let captures = Self.appearances.flatMap { appearance, suffix in
            [WindowCapture(appearance, "mac-panels-one-\(suffix)") { rig, _ in
                Self.showPanels(.agentAlone, of: recipes, in: rig)
            },
             WindowCapture(appearance, "mac-panels-two-\(suffix)") { rig, _ in
                Self.showPanels(Self.panels(.agent, .files), of: recipes, in: rig)
            },
             WindowCapture(appearance, "mac-panels-three-\(suffix)") { rig, _ in
                Self.showPanels(three, of: recipes, in: rig)
            },
             WindowCapture(appearance, "mac-panels-four-\(suffix)") { rig, _ in
                Self.showPanels(four, of: recipes, in: rig)
            }]
        }
        try await captureWholeWindow(session: recipes, terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
    }

    /// A tab of the rail dragged over the recipes session's panels, light and dark, as the drop
    /// target draws it (`SessionTabDragMonitor.seeded`): Git held over each edge of the agent's
    /// terminal alone, and over the centre of Files beside the agent.
    @Test func panelsDropWindow() async throws {
        let recipes = DemoContent.Ids.recipes
        let monitor = SessionTabDragMonitor.shared
        defer { monitor.seeded = nil }
        let edges: [(PanelDropZone, String)] = [(.left, "left"), (.right, "right"), (.top, "top"), (.bottom, "bottom")]
        let captures = Self.appearances.flatMap { appearance, suffix in
            edges.map { zone, name in
                WindowCapture(appearance, "mac-panels-drop-\(name)-\(suffix)") { rig, _ in
                    Self.showPanels(.agentAlone, of: recipes, in: rig)
                    monitor.seeded = PanelDragSeed(tab: .git, target: PanelDropTarget(leaf: 1, zone: zone))
                }
            } + [WindowCapture(appearance, "mac-panels-drop-centre-\(suffix)") { rig, _ in
                let layout = Self.panels(.agent, .files)
                Self.showPanels(layout, of: recipes, in: rig)
                monitor.seeded = PanelDragSeed(tab: .git, target: PanelDropTarget(leaf: layout.leaves[1].id, zone: .center))
            }]
        }
        try await captureWholeWindow(session: recipes, terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
    }

    /// Tasks taken to the outer edge of two panels of the recipes session, light and dark: the agent
    /// over Files and the right edge, and the agent beside Files and the bottom one. Each with the
    /// drag held in the strip (`SessionTabDragMonitor.seeded`) and once dropped, Tasks with the focus.
    @Test func panelsOuterEdgeWindow() async throws {
        let recipes = DemoContent.Ids.recipes
        let monitor = SessionTabDragMonitor.shared
        defer { monitor.seeded = nil }
        let cases: [(name: String, split: PanelEdge, outer: PanelEdge)] = [("stacked-right", .bottom, .right), ("row-bottom", .right, .bottom)]
        let captures = Self.appearances.flatMap { appearance, suffix in
            cases.flatMap { name, split, outer -> [WindowCapture] in
                var layout = PanelLayout.agentAlone
                layout.split(.files, beside: 1, edge: split)
                layout.moveFocus(to: 1)
                let two = layout
                let target = PanelDropTarget.root(outer)
                return [
                    WindowCapture(appearance, "mac-panels-edge-\(name)-preview-\(suffix)") { rig, _ in
                        Self.showPanels(two, of: recipes, in: rig)
                        monitor.seeded = PanelDragSeed(tab: .tasks, target: target)
                    },
                    WindowCapture(appearance, "mac-panels-edge-\(name)-result-\(suffix)") { rig, _ in
                        monitor.seeded = nil
                        Self.showPanels(two.applying(.drop(.tasks, on: target)), of: recipes, in: rig)
                    },
                ]
            }
        }
        try await captureWholeWindow(session: recipes, terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
    }

    /// The title's island as the focused panel gives it (assets/panel-layout/island.json), light
    /// and dark, the recipes session in two panels with the focus on the agent (view, clear and
    /// «Cerrar panel»), on the shell and on the page (the grey mark and one × only), and on Files
    /// (the mark and «Cerrar panel»); and the focus frame with two and three panels.
    @Test func islandWindow() async throws {
        let recipes = DemoContent.Ids.recipes
        func focused(_ layout: PanelLayout, on index: Int) -> PanelLayout {
            var layout = layout
            layout.moveFocus(to: layout.leaves[index].id)
            return layout
        }
        let scenes: [(String, PanelLayout)] = [
            ("agent", Self.panels(.agent, .files)),
            ("shell", focused(Self.panels(.agent, .shell), on: 1)),
            ("web", focused(Self.panels(.agent, .web), on: 1)),
            ("files", focused(Self.panels(.agent, .files), on: 1)),
            ("frame-two", focused(Self.panels(.agent, .tasks), on: 1)),
            ("frame-three", focused(Self.panels(.agent, .files, .tasks), on: 2)),
        ]
        let captures = Self.appearances.flatMap { appearance, suffix in
            scenes.map { name, layout in
                WindowCapture(appearance, "mac-island-\(name)-\(suffix)") { rig, _ in
                    // The Web tab is hidden, and its panel with it, in a session without a page.
                    if layout.shownTabs.contains(.web) {
                        Self.showDemoPage(of: recipes, in: rig)
                    } else {
                        rig.services.webPages.close(recipes)
                    }
                    Self.showPanels(layout, of: recipes, in: rig)
                }
            }
        }
        try await captureWholeWindow(session: recipes, terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
    }

    /// Settings' island on the walk session → Settings → Engines → this Mac's engine → back →
    /// back, light and dark: the breadcrumbs and the back button at each step, through the
    /// window's own stack, and the session again at the end.
    @Test(.timeLimit(.minutes(3))) func settingsSectionsWindow() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        let rig = try Rig()
        var values = AgentSettingsPageTests.settings
        values.restoreSessions = true
        values.startOnUse = true
        let settings = try #require(rig.services.openPanels.engineHost?.agentSettings)
        settings.apply(.list(EngineAgentSettingsState(settings: values)))
        settings.apply(.status(.ready))
        let client = try await koeClient()
        let koe = KoeAutonomySettings(engine: { client })
        rig.services.koeSettings = koe
        try await waitUntil(5, "Koe's agent") { koe.koeAgent != nil }
        rig.services.engineService.showForCaptures(Self.connected)
        rig.services.macEngines.registry.acknowledgeHiddenEngines()
        let account = ProAccount(store: MemoryItems(), label: "MacBook Air")
        account.showForDemo(.pro)
        let buying = ProBuying(account: account, open: { _ in })
        buying.showForDemo(.idle)
        let switches = EngineAlertSwitches()
        let demo = AlertSettings(needsYou: true, planFinished: true, koeMessage: true, turnEnded: false)
        switches.received(demo, from: UUID()) { _ in demo }
        let local = SettingsEngine(id: MacEngines.localKey, name: L10n.enginesThisComputer, state: .connected)
        let previews: [SettingsCategory: AnyView] = [
            .account: AnyView(ProBuyingSections.settings(account: account, buying: buying)),
            .notifications: AnyView(SharedNotificationSettingsView(switches: switches, demoStatus: .authorized)),
            .mcp: AnyView(MCPSettingsDemo(scene: "mcpList")),
            .agent: AnyView(AgentsEngineSettingsView(
                catalog: EngineAgentCatalog(list: EngineAgentCatalogList(agents: AgentSettingsPageTests.catalogue)),
                settings: EngineAgentSettings(settings: AgentSettingsPageTests.settings),
                engines: [local], selection: .constant(local.id.uuidString), expanded: []))
        ]
        for (appearance, suffix) in Self.appearances {
            for category in SettingsCategory.groups.joined() {
                try await captureSettings(rig, category, preview: previews[category],
                                          name: "mac-\(category.rawValue)-\(suffix)", appearance: appearance)
            }
        }
        try await Task.sleep(for: .milliseconds(500))
    }

    /// Sheets have their own window. Composite just those two windows at their AppKit coordinates.
    private func captureEngineSheet<Sheet: View>(_ sheet: Sheet, rig: Rig, engine: UUID? = nil,
                                                  service: EngineService? = nil, name: String,
                                                  appearance: NSAppearance.Name, settle: Duration = .seconds(1)) async throws {
        let navigation = AppNavigationModel(layout: .wide)
        navigation.stack.open()
        navigation.stack.section(.engines)
        if let engine { navigation.stack.push(.engine(engine)) }
        let view = rig.window(navigation: navigation, service: service)
            .sheet(isPresented: .constant(true)) { sheet.environment(rig.services) }
        let window = Rig.layOutWindow(view, size: CGSize(width: 1150, height: 850), appearance: appearance)
        defer { window.orderOut(nil); window.contentViewController = nil }
        window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
        window.makeKeyAndOrderFront(nil)
        NSApp.activate()
        try await Task.sleep(for: settle)
        let modal = try #require(window.attachedSheet)
        defer { window.endSheet(modal) }
        try #require(NSApp.isActive && modal.isKeyWindow)
        let rep = try #require(Self.composited(window, position: false))
        let front = try #require(Self.composited(modal, position: false))
        let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        front.draw(in: modal.frame.offsetBy(dx: -window.frame.minX, dy: -window.frame.minY),
                   from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: false, hints: nil)
        NSGraphicsContext.restoreGraphicsState()
        let png = try #require(rep.representation(using: .png, properties: [:]))
        let folder = try #require(CaptureFolder.url)
        try png.write(to: folder.appendingPathComponent("\(name).png"))
    }

    private func captureSettings(_ rig: Rig, _ category: SettingsCategory, engine: UUID? = nil,
                                 service: EngineService? = nil, preview: AnyView? = nil,
                                 name: String, appearance: NSAppearance.Name, prepare: () -> Void = {}) async throws {
        let navigation = AppNavigationModel(layout: .wide)
        navigation.stack.open()
        navigation.stack.section(category)
        if let engine { navigation.stack.push(.engine(engine)) }
        let full = category == .conversation || category == .agent
        let view = rig.window(navigation: navigation, service: service).environment(\.settingsPreview, preview)
        let window = Rig.layOutWindow(view, size: CGSize(width: 1150, height: full ? 1380 : (engine == nil ? 850 : 900)),
                                      appearance: appearance)
        defer { window.orderOut(nil); window.contentViewController = nil }
        window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
        window.makeKeyAndOrderFront(nil)
        NSApp.activate()
        for _ in 0..<60 where !NSApp.isActive || !window.isKeyWindow {
            try await Task.sleep(for: .milliseconds(100))
            if NSApp.isActive { window.makeKeyAndOrderFront(nil) }
        }
        prepare()
        // Yield the main actor while Conversation loads the system languages and voices.
        try await Task.sleep(for: category == .conversation ? .seconds(3) : .seconds(1))
        try #require(NSApp.isActive && window.isKeyWindow)
        let rep = try #require(Self.composited(window, position: false))
        let png = try #require(rep.representation(using: .png, properties: [:]))
        let folder = try #require(CaptureFolder.url)
        try png.write(to: folder.appendingPathComponent("\(name).png"))
    }

    @Test func settingsWalkWindow() async throws {
        let recipes = DemoContent.Ids.recipes
        let navigation = AppNavigationModel(layout: .wide)
        let steps: [(String, (inout AppNavigation) -> Void)] = [
            ("1-session", { $0.select(.session(recipes)) }),
            ("2-settings", { $0.open() }),
            ("3-engines", { $0.section(.engines) }),
            ("4-engine", { $0.push(.engine(MacEngines.localKey)) }),
            ("5-back", { $0.back() }),
            ("6-back", { $0.back() }),
        ]
        let captures = Self.appearances.flatMap { appearance, suffix in
            steps.enumerated().map { index, step in
                WindowCapture(appearance, "mac-settings-walk-\(step.0)-\(suffix)") { rig, _ in
                    if index == 0 { navigation.stack = AppNavigation(layout: .wide) }
                    step.1(&navigation.stack)
                }
            }
        }
        try await captureWholeWindow(session: recipes, terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures, navigation: navigation) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
    }

    /// The recipes session's four panels in the Mac's smallest window (900×600), light and dark:
    /// the panels do not fit, so only the focused one, Files, is drawn, full size and without a
    /// border (compact mode).
    @Test func panelsCompactWindow() async throws {
        let recipes = DemoContent.Ids.recipes
        var four = Self.fourPanels
        four.moveFocus(to: four.leaves[1].id)
        let captures = Self.appearances.map { appearance, suffix in
            WindowCapture(appearance, "mac-panels-compact-\(suffix)", size: CGSize(width: 900, height: 600)) { rig, _ in
                Self.showPanels(four, of: recipes, in: rig)
            }
        }
        try await captureWholeWindow(session: recipes, terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures) { _ in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
        }
    }

    /// Four panels in three levels: the agent on the left, Files over Tasks beside Contexto on the
    /// right.
    private static var fourPanels: PanelLayout {
        var layout = panels(.agent, .files, .tasks)
        layout.split(.context, beside: layout.leaves[2].id, edge: .right)
        return layout
    }

    /// The panels with `main` on the left, `right` beside it and `below` under the right one, each
    /// split at its default shares, the focus on the main panel.
    private static func panels(_ main: SessionTab, _ right: SessionTab? = nil, _ below: SessionTab? = nil) -> PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.join(main, into: 1)
        if let right {
            layout.split(right, beside: 1, edge: .right)
            if let below { layout.split(below, beside: layout.leaves[1].id, edge: .bottom) }
        }
        layout.moveFocus(to: 1)
        return layout
    }

    /// The session's panels saved as `layout`, as the window reads them.
    private static func showPanels(_ layout: PanelLayout, of session: UUID, in rig: Rig) {
        rig.services.openPanels.actions.panelLayouts.set(layout, for: session)
    }

    /// The session's page as an agent's `open_webview` leaves it: the made-up web app, with the
    /// address of a dev server of this Mac and nothing asked of any port.
    private static func showDemoPage(of session: UUID, in rig: Rig) {
        guard let blank = URL(string: "about:blank"), let address = URL(string: "http://localhost:5173/") else { return }
        rig.services.webPages.close(session)
        rig.services.webPages.show(blank, for: session).webView
            .loadHTMLString(CaptureDevServer.page, baseURL: address)
    }

    /// One capture of `captureWholeWindow`: its appearance, its PNG's name, and what comes up
    /// just before it (`present`, given the rig and `redraw`, which has the fake engine draw the
    /// agent's terminal again, as the transcript is now).
    private struct WindowCapture {
        let appearance: NSAppearance.Name
        let name: String
        /// The window's size; nil for `captureWholeWindow`'s.
        var size: CGSize?
        var present: (Rig, _ redraw: () -> Void) -> Void = { _, _ in }
        /// What happens once the window is on the screen and active, before it is taken (only on
        /// a virtual machine's screen, `CaptureFolder.onScreen`).
        var onScreen: ((NSWindow) -> Void)?

        init(_ appearance: NSAppearance.Name, _ name: String, size: CGSize? = nil,
             present: @escaping (Rig, _ redraw: () -> Void) -> Void = { _, _ in },
             onScreen: ((NSWindow) -> Void)? = nil) {
            self.appearance = appearance
            self.name = name
            self.size = size
            self.present = present
            self.onScreen = onScreen
        }
    }

    /// The app's whole window on `sessionId`, with the window's own bar, for each of `captures`.
    /// The session's agent is Claude Code with its terminal as in the app, subscribed to the
    /// fake engine's: what Claude Code has drawn (`terminal`, one of DemoContent's transcripts)
    /// as the engine's buffer on `terminal.subscribe`, and drawn again at each new size, as
    /// Claude Code does when its terminal is resized; nil for a window on another tab. The
    /// sidebar's foot shows the iPhone, paired and connected, as `device.list` says it, and
    /// «What's waiting for you» is filled. `prepare` sets the rest of the scene before the
    /// window is laid out.
    /// This Mac and another device as the engine names them (`welcome.terminal_device`).
    private static let thisMac = "app:mac_app"
    private static let otherDevice = "ipad"

    private func captureWholeWindow(
        session sessionId: UUID,
        terminal: (@Sendable (_ cols: Int, _ rows: Int, _ english: Bool) -> Data)?,
        captures: [WindowCapture],
        navigation: AppNavigationModel = AppNavigationModel(layout: .wide),
        prepare: (Rig) throws -> Void
    ) async throws {
        let engine = FakeEngine()
        let iPhone = PairedDevice(deviceID: UUID().uuidString, name: DemoText.Names.iPhone, pairedAt: 0, connected: true)
        let english = DemoText.english
        engine.rpcResponder = { [weak engine] rpc in
            switch rpc.method {
            case RPCMethods.DeviceList.name:
                return RPCResult(id: rpc.id, RPCMethods.DeviceList.self, result: DeviceListResult(devices: [iPhone]))
            case RPCMethods.TerminalSubscribe.name:
                guard let terminal, let params = try? rpc.params(RPCMethods.TerminalSubscribe.self) else { return nil }
                let cols = params.cols ?? 80, rows = params.rows ?? 24
                print("ViewCaptureTests: the agent's terminal subscribed at \(cols)×\(rows)")
                return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                    buffer: terminal(Int(cols), Int(rows), english),
                    cols: cols, rows: rows, driverClientID: engine?.welcome.clientID))
            case RPCMethods.TerminalResize.name, RPCMethods.TerminalDrive.name:
                guard let terminal, let params = try? rpc.params(RPCMethods.TerminalResize.self) else { return nil }
                print("ViewCaptureTests: the agent's terminal resized to \(params.cols)×\(params.rows)")
                engine?.current?.deliver(Frame(TerminalOut(
                    sessionID: params.sessionID, slot: params.slot,
                    data: terminal(Int(params.cols), Int(params.rows), english))))
                return rpc.method == RPCMethods.TerminalResize.name
                    ? RPCResult(id: rpc.id, RPCMethods.TerminalResize.self, result: TerminalResizeResult())
                    : RPCResult(id: rpc.id, RPCMethods.TerminalDrive.self, result: TerminalDriveResult())
            default:
                return nil
            }
        }
        let client = EngineClient(configuration: engine.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        let devices = EngineDevicesModel(engine: { client })
        await devices.refresh()
        try #require(devices.connectedDevices.count == 1)

        defer { EngineWaitingBoard.shared.forget(DemoContent.Ids.mac) }
        try await withCleanStore {
            let rig = try Rig()
            // After the rig: the app's services point the escalation's detail at the engine's decisions.
            DemoContent.fillWaiting()
            rig.services.engineDevices = devices
            // Claude Code, with its terminal as in the app, subscribed to the engine's and open on
            // this Mac, as the engine says.
            rig.services.appState.updateSession(sessionId) {
                $0.agentProvider = "claude_code"
                $0.agentCapabilities = nil
                $0.terminalDevice = Self.thisMac
                $0.agentTerminalOpenOn = Self.thisMac
            }
            try prepare(rig)
            let manager = rig.services.openPanels
            let info = try #require(manager.sidebar.sessions.first { $0.id == sessionId })
            let session = MacPanelResources(info: info, agent: MacTerminal(
                client: client, engineSessionId: EngineID.wire(info.id), slot: .agent))
            manager.mount(session)
            // The terminal draws with Core Graphics: with Metal it comes out blank off screen, and
            // blank or at twice its scale on the virtual machine's screen (its virtual GPU).
            RendererAwareTerminalView.drawsWithMetal = false
            defer { RendererAwareTerminalView.drawsWithMetal = true }
            session.agent.attach()
            if terminal != nil {
                try await waitUntil(5, "the agent's terminal subscribed") { session.agent.isSubscribed }
            }
            manager.selection.activeSessionId = sessionId
            rig.services.engineService.showForCaptures(Self.connected)
            // The window laid out once before the captures: the terminal takes its size there (the
            // provider sends it once it has been still for 120 ms) and Claude Code draws itself again
            // at it. Each capture's own window then finds it drawn; the window it was resized in
            // would keep showing the first drawing, at the size of the terminal before the window.
            let windowSize = CGSize(width: 1280, height: 800)
            let layout = Rig.layOutWindow(rig.window(), size: windowSize, appearance: .darkAqua)
            try await Task.sleep(for: .milliseconds(400))
            if terminal != nil {
                try await waitUntil(5, "the agent's terminal drawn at its size") {
                    let size = session.agent.size
                    let asked = engine.current?.sentFrames.last(where: Self.sizesAgentTerminal).flatMap(Self.size(of:))
                    return asked?.0 == size.cols && asked?.1 == size.rows
                }
            }
            try await Task.sleep(for: .milliseconds(500))
            layout.contentViewController = nil
            let redraw = {
                guard let terminal else { return }
                let size = session.agent.size
                engine.current?.deliver(Frame(TerminalOut(sessionID: EngineID.wire(info.id), slot: TerminalSlot.agent.rawValue,
                                                          data: terminal(size.cols, size.rows, english))))
            }
            // No alert over the window: as a sheet it dims the whole of it.
            rig.services.macEngines.registry.acknowledgeHiddenEngines()
            for capture in captures {
                capture.present(rig, redraw)
                // The terminal takes what the engine sent before the window is drawn.
                try await Task.sleep(for: .milliseconds(300))
                try captureWindow(rig.window(navigation: navigation), size: capture.size ?? windowSize, name: capture.name,
                                  appearance: capture.appearance,
                                  onScreen: capture.onScreen)
            }
        }
    }

    /// The project icon picker that «Icon…» opens, on its row of the sidebar by projects, the
    /// whole window as the screen shows it (active), light and dark, in the capture's language: on
    /// a project whose icon is one of the list's, marked, and on one with a picture, none marked and
    /// «Remove custom image» offered. The desktop's project-icon and project-icon-picture captures.
    /// And the same picker opened from the header's button of the project's Context tab.
    /// Only on a virtual machine's screen (scripts/capture-mac-window-vm.sh): the picker is a
    /// window of its own, and never opens on the Mac's.
    @Test(.enabled(if: CaptureFolder.onScreen)) func projectIconPicker() async throws {
        let picture = try Self.demoPicture()
        let language = DemoText.english ? "" : "-es"
        // On the screen the app is active: the picker leaves its window the key one, as a menu does,
        // so its sidebar keeps an active window's look.
        let open = { (place: Notification.Name, project: UUID) in
            { (window: NSWindow) in
                #expect(window.isKeyWindow)
                NotificationCenter.default.post(name: place, object: project)
                let panel = window.childWindows?.first { $0 is ProjectIconPickerPanel }
                #expect(panel?.isVisible == true)
                #expect(window.isKeyWindow, "the picker leaves its window the key one")
                #expect(panel?.isKeyWindow == false)
            }
        }
        let row = ProjectIconPickerPresenter.openForCaptures
        let rowCaptures = Self.appearances.flatMap { appearance, suffix in
            [WindowCapture(appearance, "mac-project-icon-\(suffix)\(language)", onScreen: open(row, DemoContent.Ids.shopProject)),
             WindowCapture(appearance, "mac-project-icon-picture-\(suffix)\(language)",
                           onScreen: open(row, DemoContent.Ids.travelProject))]
        }
        // Last: the session stays on its project's Context tab.
        let headerCaptures = Self.appearances.map { appearance, suffix in
            WindowCapture(appearance, "mac-project-icon-header-\(suffix)\(language)", present: { rig, _ in
                Self.showPanels(Self.panels(.context), of: DemoContent.Ids.recipes, in: rig)
            }, onScreen: open(ProjectIconPickerPresenter.openInHeaderForCaptures, DemoContent.Ids.recipesProject))
        }
        let captures = rowCaptures + headerCaptures
        try await captureWholeWindow(session: DemoContent.Ids.recipes, terminal: DemoContent.recipesTerminal(cols:rows:english:),
                                     captures: captures) { rig in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            let manager = rig.services.openPanels
            manager.sidebar.projects = manager.sidebar.projects.map { project in
                func with(icon: String, picture: Data?) -> ProjectSummary {
                    ProjectSummary(id: project.id, name: project.name, color: project.color, icon: icon,
                                   customIconData: picture, rootDirectory: project.rootDirectory,
                                   mainSessionId: project.mainSessionId, context: project.context,
                                   contextChange: project.contextChange)
                }
                switch project.id {
                case DemoContent.Ids.shopProject: return with(icon: ProjectIcon.code.rawValue, picture: nil)
                case DemoContent.Ids.travelProject: return with(icon: project.icon, picture: picture)
                default: return project
                }
            }
        }
    }

    /// The project icon picker's panel alone, drawn off screen on the window's background, light and
    /// dark, in the capture's language: a project whose icon is one of the list's (marked), the
    /// same after an arrow (the focus painted with a menu's highlight), and a project with a picture
    /// (none marked, «Remove custom image» offered). The panel never goes on the screen.
    @Test func projectIconPickerPanel() throws {
        let folder = try #require(CaptureFolder.url)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let language = DemoText.english ? "" : "-es"
        var moved = ProjectIconPickerState(current: .code, offersIcons: true, offersPicture: true, hasPicture: false)
        moved.press(.down)
        let states: [(String, ProjectIconPickerState)] = [
            ("icon", ProjectIconPickerState(current: .code, offersIcons: true, offersPicture: true, hasPicture: false)),
            ("icon-moved", moved),
            ("picture", ProjectIconPickerState(current: nil, offersIcons: true, offersPicture: true, hasPicture: true)),
        ]
        for (appearance, suffix) in Self.appearances {
            for (name, state) in states {
                let panel = ProjectIconPickerPanel(content: ProjectIconPickerView(model: ProjectIconPickerModel(state: state),
                                                                                  onChoose: { _ in }))
                panel.appearance = NSAppearance(named: appearance)
                let content = try #require(panel.contentView)
                for _ in 0..<5 {
                    RunLoop.main.run(until: Date().addingTimeInterval(0.05))
                    content.layoutSubtreeIfNeeded()
                }
                let margin: CGFloat = 16
                let canvas = NSView(frame: CGRect(x: 0, y: 0, width: content.bounds.width + 2 * margin,
                                                  height: content.bounds.height + 2 * margin))
                canvas.appearance = NSAppearance(named: appearance)
                canvas.wantsLayer = true
                canvas.layer?.backgroundColor = NSColor.windowBackgroundColor.cgColor
                let rep = try #require(canvas.bitmapImageRepForCachingDisplay(in: canvas.bounds))
                canvas.cacheDisplay(in: canvas.bounds, to: rep)
                let panelRep = try #require(content.bitmapImageRepForCachingDisplay(in: content.bounds))
                content.cacheDisplay(in: content.bounds, to: panelRep)
                NSGraphicsContext.saveGraphicsState()
                NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
                canvas.effectiveAppearance.performAsCurrentDrawingAppearance {
                    NSColor.windowBackgroundColor.setFill()
                    canvas.bounds.fill()
                    let shape = NSBezierPath(roundedRect: CGRect(x: margin, y: margin, width: content.bounds.width,
                                                                 height: content.bounds.height),
                                             xRadius: ProjectIconPickerPanel.cornerRadius,
                                             yRadius: ProjectIconPickerPanel.cornerRadius)
                    NSColor.separatorColor.setStroke()
                    shape.stroke()
                }
                // Over the canvas: the panel's corners are clear.
                panelRep.draw(in: CGRect(x: margin, y: margin, width: content.bounds.width, height: content.bounds.height),
                              from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
                NSGraphicsContext.restoreGraphicsState()
                let png = try #require(rep.representation(using: .png, properties: [:]))
                try png.write(to: folder.appendingPathComponent("mac-project-icon-panel-\(name)-\(suffix)\(language).png"))
            }
        }
    }

    /// A project's picture for the captures: a landscape, a sky over a green hill with the sun.
    private static func demoPicture() throws -> Data {
        let image = NSImage(size: CGSize(width: 128, height: 128), flipped: false) { rect in
            NSGradient(starting: NSColor(srgbRed: 0.55, green: 0.78, blue: 0.98, alpha: 1),
                       ending: NSColor(srgbRed: 0.85, green: 0.93, blue: 1, alpha: 1))?.draw(in: rect, angle: 90)
            NSColor(srgbRed: 1, green: 0.8, blue: 0.2, alpha: 1).setFill()
            NSBezierPath(ovalIn: CGRect(x: 76, y: 76, width: 28, height: 28)).fill()
            NSColor(srgbRed: 0.3, green: 0.65, blue: 0.35, alpha: 1).setFill()
            NSBezierPath(ovalIn: CGRect(x: -40, y: -90, width: 208, height: 150)).fill()
            return true
        }
        let tiff = try #require(image.tiffRepresentation)
        return try #require(NSBitmapImageRep(data: tiff)?.representation(using: .png, properties: [:]))
    }

    /// The engine of the whole window's captures, connected.
    private static let connected = EngineServiceState.connected(EngineRunInfo(
        mode: .agent, engineVersion: "2.1.0", engineProtocol: EngineProtocolRange(min: 4, max: 4),
        engineID: "demo", bootID: nil))

    /// The welcome's «Your agents», the whole window, light and dark, in the capture's language:
    /// with Claude Code and Codex installed, with the other agents open, with none installed, with
    /// the own engine failed and while it starts. The own engine is an in-memory one with the whole catalogue of
    /// the engine's agents (the desktop's captures have the same), its default agent the engine's
    /// own rule: Claude Code when installed, else the first installed.
    @Test func welcomeAgents() async throws {
        let windowSize = CGSize(width: 1280, height: 800)
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        let failed = EngineServiceState.failed(.connectionFailed(.disconnected(nil)), logPath: "")
        let cases: [(name: String, installed: [String], showsOthers: Bool, engine: EngineServiceState)] = [
            ("welcome-agents", ["claude_code", "codex"], false, Self.connected),
            ("welcome-agents-others", ["claude_code", "codex"], true, Self.connected),
            ("welcome-agents-none", [], false, Self.connected),
            ("welcome-agents-engine-failed", [], false, failed),
            ("welcome-agents-searching", [], false, .starting(.agent)),
        ]
        try await withCleanStore {
            for welcome in cases {
                let rig = try Rig()
                let client = try await welcomeEngine(installed: welcome.installed)
                let host = EngineSessionHost { client }
                rig.services.openPanels.engineHost = host
                try await waitUntil(5, "the own engine's catalogue and settings") {
                    host.agentCatalog.status == .ready && host.agentSettings.settings != nil
                }
                rig.services.engineService.showForCaptures(welcome.engine)
                var pages: [(OnboardingPage, String, VoiceTestView.VoiceTestState?)] = [(.agents, welcome.name, nil)]
                if welcome.name == "welcome-agents" {
                    pages += [(.welcome, "welcome", nil), (.linkPhone, "welcome-link-phone", nil),
                              (.voiceTest, "welcome-voice-test-loading", .loadingModels),
                              (.voiceTest, "welcome-voice-test-denied", .microphoneDenied),
                              (.voiceTest, "welcome-voice-test", .modelsReady),
                              (.voiceTest, "welcome-voice-test-listening", .listening),
                              (.voiceTest, "welcome-voice-test-completed", .completed),
                              (.alerts, "welcome-alerts", nil),
                              (.start, "welcome-finish", .completed), (.start, "welcome-finish-voice", nil)]
                } else if welcome.name == "welcome-agents-none" {
                    pages.append((.start, "welcome-finish-agent", nil))
                }
                for (page, name, voice) in pages {
                    VoiceTestView.captureState = voice
                    WelcomeSummary.captureAlerts = name == "welcome-finish"
                    WelcomeSummary.capturePhone = name == "welcome-finish" ? "iPhone de Ana" : nil
                    defer {
                        VoiceTestView.captureState = nil
                        WelcomeSummary.captureAlerts = nil
                        WelcomeSummary.capturePhone = nil
                    }
                    for (appearance, suffix) in Self.appearances {
                        let view = rig.onboarding(OnboardingView(initialPage: page, showsOtherAgents: welcome.showsOthers,
                                                                 onComplete: {}))
                        try await capture(view, size: windowSize, name: "\(name)-\(suffix)", appearance: appearance,
                                          settle: .milliseconds(700), active: true)
                    }
                }
                host.stop()
                await client.disconnect()
            }
        }
    }

    /// The welcome's «Link your phone», the whole window, light and dark, in the capture's
    /// language: welcome-link-phone-light and -dark, as the desktop's captures of the same page.
    @Test func welcomeLinkPhone() async throws {
        let windowSize = CGSize(width: 1280, height: 800)
        try await withCleanStore {
            let rig = try Rig()
            rig.services.engineService.showForCaptures(Self.connected)
            for (appearance, suffix) in Self.appearances {
                let view = rig.onboarding(OnboardingView(initialPage: .linkPhone, onComplete: {}))
                try captureWindow(view, size: windowSize, name: "welcome-link-phone-\(suffix)", appearance: appearance)
            }
        }
    }

    /// The home, the whole window with nothing open (only Koe), in the capture's language, light and dark:
    /// in a normal window (1280 × 800, the cards side by side with their full drawings) and in the Mac's
    /// narrowest (900 × 800, one under another with the compact ones); with no phone paired («Pair your
    /// phone») and with three («Ana’s iPhone and 2 more», paired). On a virtual machine's screen, also
    /// each card's sheet over it: «New project» with no folder yet, the guide's sheet on «Talking to
    /// the agent» with its index, and the pairing sheet with its QR code; and the what's-new sheet, then
    /// the guide's sheet that its «All versions» leaves in its place (mac-whats-new[-guide]-{light,dark}[-es]).
    /// mac-home-{normal,narrow}[-linked]-{light,dark}[-es], mac-home-{new-project,pairing}-{light,dark}[-es],
    /// mac-home-voice-guide-{light,dark}[-es] and mac-whats-new[-guide]-{light,dark}[-es].
    @Test func home() async throws {
        let language = DemoText.english ? "" : "-es"
        let paired = OSAllocatedUnfairLock(initialState: [PairedDevice]())
        let engine = FakeEngine()
        let link = PairingLink(hosts: [], fingerprint: String(repeating: "ab", count: 32),
                               token: "demo", name: "studio", tailcat: try TailcatLinkTests.address()).absoluteString
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.DeviceList.name:
                return RPCResult(id: rpc.id, RPCMethods.DeviceList.self,
                                 result: DeviceListResult(devices: paired.withLock { $0 }))
            case RPCMethods.PairingOpen.name:
                let expires = Int64(Date().addingTimeInterval(272).timeIntervalSince1970 * 1000)
                return RPCResult(id: rpc.id, RPCMethods.PairingOpen.self,
                                 result: PairingOpenResult(pin: "", link: link, expiresAt: expires))
            default:
                return nil
            }
        }
        let client = EngineClient(configuration: engine.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        let devices = EngineDevicesModel(engine: { client })
        let pairing = EnginePairingModel(engine: { client })
        let now = Int64(Date().timeIntervalSince1970 * 1000)
        let three = [
            PairedDevice(deviceID: "iphone", name: DemoText.Names.iPhone, pairedAt: now - 3_600_000, connected: true),
            PairedDevice(deviceID: "ipad", name: "iPad", pairedAt: now - 86_400_000, connected: false),
            PairedDevice(deviceID: "watch", name: "Apple Watch", pairedAt: now - 172_800_000, connected: false),
        ]

        try await withCleanStore {
            let rig = try Rig()
            let manager = rig.services.openPanels
            // Nothing but Koe, which every engine has, and the engine's lists already in.
            manager.sidebar.projects = []
            manager.sidebar.sessions = manager.sidebar.sessions.filter(\.isOrchestrator)
            manager.unmountAll()
            manager.selection.activeSessionId = nil
            manager.sidebar.engineListsLoaded = true
            rig.services.engineService.showForCaptures(Self.connected)
            rig.services.engineDevices = devices
            rig.services.enginePairing = pairing
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)

            @MainActor func shoot(_ name: String, size: CGSize, appearance: NSAppearance.Name, opening card: HomeWay? = nil,
                                  onScreen: ((NSWindow) -> Void)? = nil) async throws {
                await devices.refresh()
                try captureWindow(rig.window(), size: size, name: name, appearance: appearance, onScreen: onScreen ?? card.map { card in
                    { _ in NotificationCenter.default.post(name: MacHomeView.openForCaptures, object: card.rawValue) }
                })
            }
            let sizes = [("normal", CGSize(width: 1280, height: 800)), ("narrow", CGSize(width: 900, height: 800))]
            for (appearance, suffix) in Self.appearances {
                for (state, devicesPaired) in [("", [PairedDevice]()), ("-linked", three)] {
                    paired.withLock { $0 = devicesPaired }
                    for (layout, size) in sizes {
                        try await shoot("mac-home-\(layout)\(state)-\(suffix)\(language)", size: size, appearance: appearance)
                    }
                }
                guard CaptureFolder.onScreen else { continue }
                paired.withLock { $0 = [] }
                try await shoot("mac-home-new-project-\(suffix)\(language)", size: sizes[0].1, appearance: appearance,
                                opening: .project)
                try await shoot("mac-home-pairing-\(suffix)\(language)", size: sizes[0].1, appearance: appearance,
                                opening: .phone)
                // The guide's sheet is the app's, not the window's: closed before the next window.
                try await shoot("mac-home-voice-guide-\(suffix)\(language)", size: sizes[0].1, appearance: appearance,
                                opening: .voice)
                GuideNavigation.shared.close()
                GuideNavigation.shared.selection = .quickstart
                // The newest notes, and from them «All versions»: their sheet goes and the guide's
                // comes over the same window, on the version history.
                try await shoot("mac-whats-new-\(suffix)\(language)", size: sizes[0].1, appearance: appearance,
                                onScreen: { _ in WhatsNewTracker.shared.showLatest() })
                WhatsNewTracker.shared.dismiss()
                try await shoot("mac-whats-new-guide-\(suffix)\(language)", size: sizes[0].1, appearance: appearance,
                                onScreen: { window in
                    WhatsNewTracker.shared.showLatest()
                    Self.runWithEvents(for: 1.5)
                    WhatsNewPresenter.openGuide(.whatsNew)
                    Self.runWithEvents(for: 1.5)
                    #expect(WhatsNewTracker.shared.presented.isEmpty)
                    #expect(GuideNavigation.shared.isPresented)
                    // 980 points wide in this window, the guide's; the what's-new sheet is 640.
                    #expect(window.attachedSheet?.contentLayoutRect.width == GuideSheetSize.preferred.width,
                            "the sheet over the window is not the guide's: \(String(describing: window.attachedSheet?.frame))")
                })
                GuideNavigation.shared.close()
                GuideNavigation.shared.selection = .quickstart
            }
        }
    }

    /// The own engine of the welcome's captures: the engine's catalogue, in its order, with
    /// `installed` found, each agent with the engine's install page.
    private func welcomeEngine(installed: [String]) async throws -> EngineClient {
        let agents: [(String, String, AgentProvider, String)] = [
            ("claude_code", "Claude Code", .claudeCode, "https://code.claude.com/docs/en/setup"),
            ("opencode", "OpenCode", .opencode, "https://opencode.ai/docs"),
            ("codex", "Codex", .codex, "https://github.com/openai/codex"),
            ("gemini", "Gemini CLI", .acp, "https://github.com/google-gemini/gemini-cli"),
            ("antigravity", "Antigravity CLI", .acp, "https://antigravity.google/product/antigravity-cli/"),
            ("copilot", "GitHub Copilot CLI", .acp, "https://github.com/github/copilot-cli"),
            ("grok", "Grok Build", .acp, "https://x.ai/cli"),
            ("qwen", "Qwen", .acp, "https://qwen.ai"),
            ("kimi", "Kimi", .acp, "https://kimi.com"),
            ("mistral-vibe", "Mistral Vibe", .acp, "https://mistral.ai"),
            ("goose", "Goose", .acp, "https://block.github.io/goose"),
            ("cline", "Cline", .acp, "https://cline.bot"),
            ("kiro", "Kiro", .acp, "https://kiro.dev"),
            ("junie", "Junie", .acp, "https://jetbrains.com"),
            ("auggie", "Auggie", .acp, "https://augmentcode.com"),
        ]
        let versions = ["claude_code": "2.1.340", "codex": "0.176.0", "opencode": "2.5.1"]
        let catalogue = agents.map { id, name, provider, page in
            CatalogAgent(id: id, name: name, provider: provider, origin: .included, installed: installed.contains(id),
                         login: .unchecked, version: installed.contains(id) ? versions[id] : nil, installURL: page)
        }
        let sessionAgent = installed.contains("claude_code") ? "claude_code" : installed.first ?? "claude_code"
        let settings = AgentSettings(sessionAgent: sessionAgent, planAgent: sessionAgent, coAuthorship: true,
                                     agents: catalogue.map { AgentConfig(id: $0.id, newSession: true, plans: true) })
        let fake = FakeEngine()
        fake.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.AgentsList.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsList.self, result: .init(agents: catalogue))
            case RPCMethods.AgentsSettings.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsSettings.self, result: .init(settings: settings))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        return client
    }

    /// The session's state, light and dark, with the demo content: the agent's question over the
    /// waiting messages' line, folded and open; a call the agent's automatic mode blocked, with
    /// its reason; and a subagent's report, folded and open.
    @Test func sessionQueueAndReports() throws {
        let entries = DemoContent.queueEntries
        let blocked = try #require(DemoContent.deniedCallConversation.first { $0.denialReason != nil })
        let report = try #require(DemoContent.subagentReportConversation.first { $0.isSubagentReport })
        for (appearance, suffix) in Self.appearances {
            for (expanded, state) in [(false, "folded"), (true, "open")] {
                let view = VStack(spacing: 0) {
                    Spacer()
                    SharedAskUserQuestionView(questionData: DemoContent.question, onSelectOption: { _ in }, onCancel: {})
                        .padding(.horizontal, 12)
                        .padding(.bottom, 8)
                    SessionQueueLineView(sessionId: DemoContent.Ids.recipes, queuedMessages: entries.count, engine: nil,
                                         previewEntries: entries, startsExpanded: expanded)
                }
                try capture(view, size: CGSize(width: 560, height: expanded ? 720 : 480),
                            name: "mac-session-question-queue-\(state)-\(suffix)", appearance: appearance)
            }
            try capture(VStack { SharedChatBubbleView(message: blocked); Spacer() }.padding(),
                        size: CGSize(width: 560, height: 220), name: "mac-chat-tool-blocked-\(suffix)",
                        appearance: appearance)
            for (unfolded, state) in [(false, "folded"), (true, "open")] {
                try capture(VStack { SharedChatBubbleView(message: report, startsUnfolded: unfolded); Spacer() }.padding(),
                            size: CGSize(width: 560, height: unfolded ? 260 : 120),
                            name: "mac-chat-subagent-report-\(state)-\(suffix)", appearance: appearance)
            }
        }
    }

    /// A session that is starting, without and with an earlier conversation.
    @Test func chatStarting() throws {
        let earlier = [ChatMessage(id: "u", text: "Añade la búsqueda de recetas", type: .user),
                       ChatMessage(id: "a", text: "Hecho: la búsqueda ya filtra por nombre.", type: .assistant)]
        for (appearance, suffix) in Self.appearances {
            for (messages, state) in [([], "empty"), (earlier, "conversation")] {
                try capture(SharedChatView(messages: messages, isStarting: true, onViewTerminal: {}),
                            size: CGSize(width: 560, height: 420), name: "mac-chat-starting-\(state)-\(suffix)",
                            appearance: appearance)
            }
        }
    }

    /// The chat's work thread, light and dark, finished and working: the
    /// user's bubble with a delivery mark, a thought, reads and searches in one step, an edit open
    /// on its diff, a command open on its output, a failed one, the agent's text without a bubble,
    /// the summary and the turn's line.
    @Test func chatThread() throws {
        let start = Date().addingTimeInterval(-64)
        func at(_ seconds: Double) -> Date { start.addingTimeInterval(seconds) }
        func call(_ id: String, _ name: String, kind: ThreadToolKind, at time: Double, success: Bool = true,
                  complete: Bool = true, locations: [ThreadLocation] = [], output: ThreadToolOutput? = nil,
                  ms: Int? = nil, subject: String? = nil, diff: AgentDiffData? = nil) -> ChatMessage {
            ChatMessage.toolCall(name: name, inputJSON: nil, id: id, success: success, isComplete: complete,
                                 diffData: diff,
                                 thread: ToolThreadData(kind: kind, locations: locations, output: output, durationMs: ms,
                                                        subject: subject),
                                 timestamp: at(time))
        }
        func item(_ id: String, _ payload: ChatThreadPayload, at time: Double) -> ChatMessage {
            ChatMessage.thread(ChatThreadItem(id: id, timestamp: at(time), payload: payload))
        }
        let diff = AgentDiffData(filePath: "src/api/busqueda.ts", hunks: [
            AgentDiffHunk(oldStart: 12, oldLines: 3, newStart: 12, newLines: 4, lines: [
                AgentDiffLine(type: .context, content: "export async function buscarRecetas("),
                AgentDiffLine(type: .deletion, content: "  texto: string"),
                AgentDiffLine(type: .addition, content: "  texto: string,"),
                AgentDiffLine(type: .addition, content: "  cursor?: string,"),
                AgentDiffLine(type: .context, content: ") {"),
            ]),
        ])
        let newFile = AgentDiffData(filePath: "src/api/cursor.ts", isNewFile: true, hunks: [
            AgentDiffHunk(oldStart: 0, oldLines: 0, newStart: 1, newLines: 2, lines: [
                AgentDiffLine(type: .addition, content: "export const PAGINA = 20"),
                AgentDiffLine(type: .addition, content: ""),
            ]),
        ])
        let output = ThreadToolOutput(text: "> recetas@1.0.0 test\n> vitest run\n\n ✓ busqueda.test.ts (6)\n\n Test Files  1 passed (1)\n      Tests  6 passed (6)",
                                      exitCode: 0)
        let failed = ThreadToolOutput(text: "src/api/cursor.ts(3,7): error TS2304: Cannot find name 'Pagina'.",
                                      exitCode: 2)
        let finished: [ChatMessage] = [
            ChatMessage(id: "u1", text: "La búsqueda de recetas va lenta con muchos resultados. ¿Puedes paginarla?",
                        type: .user, timestamp: at(0), status: .delivered),
            item("th1", .thought(ThreadThought(text: "Primero miro cómo se busca hoy y dónde se pintan los resultados.",
                                               durationMs: 6_000)), at: 2),
            call("r1", "Read", kind: .read, at: 8, locations: [ThreadLocation(path: "src/api/busqueda.ts", line: 12)]),
            call("r2", "Read", kind: .read, at: 9, locations: [ThreadLocation(path: "src/vistas/Lista.tsx")]),
            call("s1", "Grep", kind: .search, at: 10, subject: "buscarRecetas"),
            call("e1", "Edit", kind: .edit, at: 20, locations: [ThreadLocation(path: "src/api/busqueda.ts", line: 12)],
                 diff: diff),
            call("e2", "Write", kind: .edit, at: 25, diff: newFile),
            call("x1", "Bash", kind: .execute, at: 30, success: false, output: failed, ms: 3_000, subject: "npx tsc --noEmit"),
            call("x2", "Bash", kind: .execute, at: 40, output: output, ms: 8_000, subject: "npm test"),
            ChatMessage(id: "a1", text: "Listo: la búsqueda ahora pide **20 recetas** cada vez y la lista carga más al llegar al final. Las pruebas pasan.",
                        type: .assistant, timestamp: at(60)),
            item("f1", .files([ThreadFileChange(path: "src/api/busqueda.ts", status: "modified", additions: 2, deletions: 1),
                               ThreadFileChange(path: "src/api/cursor.ts", status: "added", additions: 2, deletions: 0)]),
                 at: 61),
            ChatMessage(id: "u2", text: "Y añade una prueba del cursor", type: .user, timestamp: at(62), status: .failed),
        ]
        // Working: the second prompt waits in the queue and an edit is in course.
        let inCourse = finished.dropLast() + [
            ChatMessage(id: "u2", text: "Y añade una prueba del cursor", type: .user, timestamp: at(62), status: .queued),
            call("e3", "Edit", kind: .edit, at: 63, complete: false,
                 locations: [ThreadLocation(path: "src/api/busqueda.test.ts")]),
        ]
        // Waiting: the agent asks to run a command, with its own options; the voice chose «always».
        let options = [
            PermissionChoice(optionId: "allow_once", kind: .allowOnce, name: "Permitir una vez"),
            PermissionChoice(optionId: "allow_always", kind: .allowAlways, name: "Permitir siempre «npm install»"),
            PermissionChoice(optionId: "reject_once", kind: .rejectOnce, name: "Rechazar"),
        ]
        let request = ThreadPermission(requestId: "r-x3", tool: "Bash", toolUseId: "x3", message: "npm install --save-dev msw",
                                       options: options)
        let waiting = finished.dropLast(3) + [
            call("x3", "Bash", kind: .execute, at: 40, complete: false, subject: "npm install --save-dev msw"),
            item("p3", .permission(request), at: 41),
        ]
        let pending = ThreadPendingPermission(
            permission: request,
            card: PermissionCard(options: options, voiceSelection: .always),
            routing: PendingRequestRouting(route: "user", koeNote: DemoContent.koeNote))
        for (appearance, suffix) in Self.appearances {
            for (moment, messages, working) in [("done", finished, false), ("working", Array(inCourse), true),
                                                ("permission", Array(waiting), true)] {
                let chat = SharedChatView(messages: messages, isThinking: working, sessionId: DemoContent.Ids.recipes,
                                          projectFolder: "/work/recetas",
                                          pendingPermission: moment == "permission" ? pending : nil)
                try capture(chat, size: CGSize(width: 760, height: 1200),
                            name: "mac-chat-thread-\(moment)-\(suffix)", appearance: appearance)
            }
        }
    }

    /// The work thread in the session's chat pane, light and dark: the
    /// recipes session with an ACP agent (the mockup's session) and with Claude Code in chat
    /// mode (`DemoThread`), each at work with its plan above the composer, waiting for a
    /// permission with its card in the thread, and finished:
    /// mac-thread-<acp|claude>-<working|permission|done>-<light|dark>. The pane as AgentChatPane
    /// stacks it over the chat bar; the whole window drawn off screen comes out under a veil.
    @Test func chatThreadSessions() throws {
        let actions = ChatBarActions(send: { _ in true }, toggleVoice: {}, dispatch: { _ in })
        for agent in DemoThread.Scenario.allCases {
            for moment in DemoThread.Moment.allCases {
                var snapshot = try #require(DemoContent.sessions(recipesWorking: false).first { $0.id == DemoContent.Ids.recipes })
                DemoThread.apply(agent, moment, to: &snapshot)
                let session = ObservedSession(id: snapshot.id)
                session.sync(from: snapshot)
                for (appearance, suffix) in Self.appearances {
                    let pane = VStack(spacing: 0) {
                        SharedChatView(messages: session.messages, isThinking: session.isThinking,
                                       sessionId: session.id, projectFolder: session.fullPath,
                                       pendingPermission: session.threadPendingPermission)
                        if let planBar = session.planBar {
                            ThreadPlanBarView(bar: planBar)
                        }
                        Divider()
                        ChatBar(content: .field, appState: AppState(), session: nil, drafts: ChatDrafts<UUID>(),
                                isConnected: true, actions: actions)
                    }
                    .background(Color(nsColor: .textBackgroundColor))
                    try capture(pane, size: CGSize(width: 980, height: 900),
                                name: "mac-thread-\(agent.rawValue)-\(moment.rawValue)-\(suffix)", appearance: appearance)
                }
            }
        }
    }

    /// The agent's message with every block of its Markdown, in the chat's widest column and in a narrow one.
    @Test func agentMessage() throws {
        let messages = [
            ChatMessage(id: "markdown-user", text: "¿Cómo va el **servidor**?\n- uno", type: .user),
            ChatMessage(id: "markdown-agent", text: """
                # Estado del servidor
                Está todo **en marcha**, con `nginx` delante. Lo he mirado ahora mismo:
                una línea suelta sigue siendo otra línea.

                | | Ahora | |
                |---|---|---|
                | Procesador | 69 % libre | Bien |
                | Memoria | 41 de 64 GB | Bien, aunque la copia de seguridad de anoche la subió unos minutos hasta el límite y conviene mirarla |
                | Disco | 88 % | **Justo**: quedan 120 GB |

                ## Qué haría
                - Borrar las copias de más de 30 días
                - Mover los vídeos, que son lo que más ocupa y los que menos se usan en el día a día del proyecto
                  - Primero los de 2024

                1. Parar el servicio
                2. Copiar

                ```bash
                rsync -a --progress /srv/videos/ nas:/volumen1/videos/ && rm -rf /srv/videos/2024 # tarda unos veinte minutos
                ```

                > Ojo: el NAS se apaga a las 23:00.

                ### Siguiente paso
                ¿Empiezo? Más en [la guía](https://example.com).
                """, type: .assistant),
            ChatMessage(id: "markdown-plain", text: "Hecho.\nSin más.", type: .assistant),
        ]
        for (appearance, suffix) in Self.appearances {
            for (width, size) in [(760.0, "wide"), (380.0, "narrow")] {
                let chat = SharedChatView(messages: messages, isThinking: false, sessionId: DemoContent.Ids.recipes, projectFolder: "/work/recetas")
                try capture(chat, size: CGSize(width: width, height: width > 500 ? 900 : 1050), name: "mac-agent-message-\(size)-\(suffix)", appearance: appearance)
            }
        }
    }

    private func processes(_ count: Int, _ states: [Int: KoeCode.ProjectProcessState] = [:]) -> [ProjectProcessSummary] {
        let names = ["Web (Next.js)", "Landing", "Worker", "Engine checks", "Emulator", "Docs", "Watcher", "Account demo",
                     "Push relay", "Storybook", "Mail", "Tunnel", "Queue"]
        return names.prefix(count).enumerated().map { index, name in
            ProjectProcessSummary(id: UUID(), name: name, command: "run", folder: nil, url: nil, state: states[index] ?? .idle)
        }
    }

    /// The project bar with different process states, counts and widths.
    @Test func projectBar() throws {
        let plan = ProjectPlanSummary(number: 48, title: "New Plan tab and new session", status: .running, done: 41, total: 59)
        let cases: [(String, [ProjectPlanSummary], [ProjectProcessSummary])] = [
            ("stopped", [], processes(13)), ("running", [], processes(13, [4: .running, 9: .running])),
            ("failed", [], processes(13, [4: .running, 11: .exited(1)])), ("plan", [plan], processes(13)),
            ("one", [plan], processes(1)), ("none", [], []),
        ]
        for (appearance, suffix) in Self.appearances {
            for (width, size) in [(980.0, "wide"), (600.0, "narrow")] {
                let bars = VStack(spacing: 0) {
                    ForEach(cases, id: \.0) { _, plans, processes in
                        ProjectBarView(sessionId: UUID(), name: DemoText.Names.recipes,
                                       icon: ProjectIconView(iconName: "fork.knife", colorHex: "#FF9500", size: 13),
                                       plans: plans, processes: processes, onOpenProject: {}, onOpenPlan: { _ in },
                                       onOpenProcess: { _ in }, onAddProcess: {}, onToggleProcess: { _ in })
                        Divider()
                    }
                }
                try capture(bars, size: CGSize(width: width, height: 170), name: "mac-project-bar-\(size)-\(suffix)", appearance: appearance)
            }
        }
    }

    /// The plan bar above the composer, light and dark,
    /// folded and open: the strip of the Mac and the iPad over the chat bar, and the iPhone's
    /// card (here on a material, where the iPhone has its glass).
    @Test func planBar() throws {
        let bar = ThreadPlanBar(id: "plan-1", entries: [
            ThreadPlanEntry(content: "Localizar la consulta de búsqueda", status: .completed),
            ThreadPlanEntry(content: "Paginar el endpoint con cursor", status: .inProgress, priority: "high"),
            ThreadPlanEntry(content: "Cargar más al final de la lista", status: .pending),
            ThreadPlanEntry(content: "Añadir una prueba", status: .pending),
            ThreadPlanEntry(content: "Pasar las pruebas", status: .pending),
        ])
        let actions = ChatBarActions(send: { _ in true }, toggleVoice: {}, dispatch: { _ in })
        for (appearance, suffix) in Self.appearances {
            for (open, state) in [(false, "folded"), (true, "open")] {
                let strip = VStack(spacing: 0) {
                    Spacer()
                    ThreadPlanBarView(bar: bar)
                    Divider()
                    ChatBar(content: .field, appState: AppState(), session: nil, drafts: ChatDrafts<UUID>(),
                            isConnected: true, actions: actions)
                }
                .background(Color(nsColor: .textBackgroundColor))
                .environment(\.chatUnfoldsMessages, open)
                try capture(strip, size: CGSize(width: 560, height: open ? 260 : 140),
                            name: "mac-plan-bar-\(state)-\(suffix)", appearance: appearance)
                let card = VStack(spacing: 0) {
                    Spacer()
                    ThreadPlanBarView(bar: bar, style: .card)
                }
                .background(Color(nsColor: .textBackgroundColor))
                .environment(\.chatUnfoldsMessages, open)
                try capture(card, size: CGSize(width: 390, height: open ? 240 : 100),
                            name: "iphone-plan-card-\(state)-\(suffix)", appearance: appearance)
            }
        }
    }

    @Test func chatImages() async throws {
        try await captureChatImages(["imageEmpty", "imageSent", "imageExpired"])
    }

    @Test func draftImages() async throws {
        try await captureChatImages(["imageOne", "imageSeveral", "imageMultiline", "imageNarrow"])
    }

    private func captureChatImages(_ scenes: [String]) async throws {
        let actions = ChatBarActions(send: { _ in true }, toggleVoice: {}, dispatch: { _ in })
        for scene in scenes {
            let state = AppState()
            let id = DemoContent.Ids.recipes
            state.upsertSession(SessionSnapshot(id: id))
            let narrow = scene == "imageNarrow"
            let multiline = scene == "imageMultiline"
            DemoContent.chatImages(narrow || multiline ? "imageSeveral" : scene, state: state)
            let session = state.observedSession(for: id)
            let drafts = ChatDrafts<UUID>()
            if multiline {
                drafts.setDraft("Compare the three images.\nKeep the sky from the first one.\nUse the hills from the second.", for: id)
            }
            for (appearance, suffix) in Self.appearances {
                let view = VStack(spacing: 0) {
                    SharedChatView(messages: session.messages, isThinking: false, sessionId: id,
                                   projectFolder: session.fullPath, pendingPermission: nil)
                        .environment(\.imageSession, session)
                    if !session.imageDraft.images.isEmpty {
                        ProjectBarView(sessionId: id, name: DemoText.Names.recipes,
                                       icon: ProjectIconView(iconName: "fork.knife", colorHex: "#FF9500", size: 13),
                                       plans: [], processes: processes(narrow ? 13 : 4, [1: .running]),
                                       onOpenProject: {}, onOpenPlan: { _ in }, onOpenProcess: { _ in },
                                       onAddProcess: {}, onToggleProcess: { _ in })
                    }
                    Divider()
                    ChatBar(content: .field, appState: state, session: session, drafts: drafts,
                            isConnected: true, actions: actions)
                }
                let window = Rig.layOutWindow(view, size: CGSize(width: narrow ? 480 : 820, height: 680), appearance: appearance)
                defer { window.orderOut(nil); window.contentViewController = nil }
                _ = Self.composited(window)
                window.makeKeyAndOrderFront(nil)
                NSApp.activate()
                try await Task.sleep(for: .milliseconds(500))
                let bitmap = try #require(Self.composited(window, position: false))
                let data = try #require(bitmap.representation(using: .png, properties: [:]))
                let folder = try #require(CaptureFolder.url)
                try data.write(to: folder.appendingPathComponent("mac-\(scene)-\(suffix).png"))
            }
        }
    }

    /// The chat bar at a session's foot out of voice mode, light and dark: the empty field and the
    /// voice button, as the window draws it.
    @Test func chatBar() throws {
        let actions = ChatBarActions(send: { _ in true }, toggleVoice: {}, dispatch: { _ in })
        for (appearance, suffix) in Self.appearances {
            let bar = VStack(spacing: 0) {
                Spacer()
                Divider()
                ChatBar(content: .field, appState: AppState(), session: nil, drafts: ChatDrafts<UUID>(),
                        isConnected: true, actions: actions)
                    .background(Color(nsColor: .textBackgroundColor))
            }
            try capture(bar, size: CGSize(width: 480, height: 72), name: "mac-chat-bar-\(suffix)", appearance: appearance)
        }
    }

    /// The words being dictated, floating above the voice bar, light and dark, while the user
    /// speaks and while the recognizer finishes the utterance, and the same bar with «Show the transcript while I speak» off: no
    /// bubble. With KOECODE_CAPTURE_TIMELINE naming a timeline of
    /// scripts/voice-bench.sh (`--long --timeline`), also the bubble as that run showed it every
    /// few seconds of the dictation, dark, to compare the recognizer's pace by eye.
    @Test func dictation() throws {
        let actions = ChatBarActions(send: { _ in true }, toggleVoice: {}, dispatch: { _ in })
        let appState = AppState()
        appState.voiceFSMState = .capturing
        defer { appState.voiceFSMState = .inactive }
        // The setting as an argument: the test host uses local settings.
        func bar(settingOn: Bool = true) -> some View {
            VStack(spacing: 0) {
                Spacer()
                Divider()
                ChatBar(content: .voiceOnly, appState: appState, session: nil, drafts: ChatDrafts<UUID>(),
                        isConnected: true, actions: actions)
                    .background(Color(nsColor: .textBackgroundColor))
                    .floatingLiveTranscript(appState.showsLiveTranscript(settingOn: settingOn))
            }
        }
        let size = CGSize(width: 560, height: 260)
        let said = "Revisa los cambios de la rama y dime si las pruebas pasan antes de subirlos"
        for (appearance, suffix) in Self.appearances {
            appState.voiceFSMState = .capturing
            LiveTranscript.shared.update(said)
            try capture(bar(), size: size, name: "mac-dictation-speaking-\(suffix)", appearance: appearance)
            appState.voiceFSMState = .transcribing
            try capture(bar(), size: size, name: "mac-dictation-transcribing-\(suffix)", appearance: appearance)
            appState.voiceFSMState = .capturing
            try capture(bar(settingOn: false), size: size, name: "mac-dictation-hidden-\(suffix)", appearance: appearance)
        }
        appState.voiceFSMState = .capturing
        guard let path = ProcessInfo.processInfo.environment["KOECODE_CAPTURE_TIMELINE"] else { return }
        struct Timeline: Decodable {
            struct Entry: Decodable { let t: String; let text: String }
            let preset: String
            let timeline: [Entry]
        }
        let timeline = try JSONDecoder().decode(Timeline.self, from: Data(contentsOf: URL(fileURLWithPath: path)))
        for second in [2, 4, 6, 8, 10, 12, 15, 20, 30] {
            let shown = timeline.timeline.last { (Double($0.t) ?? .infinity) <= Double(second) }?.text ?? ""
            LiveTranscript.shared.update(shown)
            try capture(bar(), size: size, name: String(format: "mac-dictation-\(timeline.preset)-t%02d", second))
        }
    }

    /// The status bar under the chat with the session's usage, light and dark: a Claude Code
    /// session with its share of the auto-compact window (the gauge), a Codex session with tokens
    /// only (no gauge, the detail's icon), and the detail the gauge opens, with the compaction row
    /// and its note.
    @Test func usageBar() throws {
        let claude = SessionTokenUsage(inputTokens: 48_200, outputTokens: 12_900, cacheReadTokens: 1_240_000,
                                       cacheWriteTokens: 86_400, model: "claude-opus-5-5", contextTokens: 50_600,
                                       compactionWindowUsedPercent: 13)
        let codex = SessionTokenUsage(inputTokens: 40_100, outputTokens: 2_300, cacheReadTokens: 310_000,
                                      model: "gpt-5.5", contextTokens: 50_600)
        for (appearance, suffix) in Self.appearances {
            for (usage, name) in [(claude, "claude"), (codex, "codex")] {
                let state = AppState()
                var snapshot = SessionSnapshot(id: UUID())
                snapshot.isSessionReady = true
                snapshot.tokenUsage = usage
                state.upsertSession(snapshot)
                state.activeSessionId = snapshot.id
                try capture(SharedStatusBarView(appState: state), size: CGSize(width: 480, height: 28),
                            name: "mac-usage-bar-\(name)-\(suffix)", appearance: appearance)
                try capture(SessionUsageDetailView(usage: usage, line: nil).padding(14).frame(width: 260),
                            size: CGSize(width: 260, height: name == "claude" ? 250 : 170),
                            name: "mac-usage-detail-\(name)-\(suffix)", appearance: appearance)
            }
        }
    }

    /// The question card while Koe has the question first, and once Koe hands it on with its
    /// note; the permission card with a note, light and dark.
    @Test func koeQuestionCards() throws {
        let held = PendingRequestRouting(route: "koe", routedAt: 1_000)
        let handedOn = PendingRequestRouting(route: "user", routedAt: 2_000,
                                             koeNote: DemoContent.koeNote)
        for (appearance, suffix) in Self.appearances {
            for (routing, state) in [(held, "koe"), (handedOn, "note")] {
                let card = VStack {
                    Spacer()
                    SharedAskUserQuestionView(questionData: DemoContent.question, routing: routing,
                                              onSelectOption: { _ in }, onCancel: {})
                }.padding()
                try capture(card, size: CGSize(width: 560, height: 520), name: "mac-question-\(state)-\(suffix)",
                            appearance: appearance)
            }
            let request = ChatMessage.thread(ChatThreadItem(
                id: "p1", timestamp: Date(), payload: .permission(ThreadPermission(requestId: "r-1", tool: "Bash", message: "npm run test:e2e"))))
            let permission = VStack {
                Spacer()
                SharedPermissionPromptView(prompt: ThreadPermissionPrompt(ChatThreadPendingPermission(permission: request, call: nil)),
                                           card: PermissionCard(options: PermissionCardTests.claudeCodeOptions),
                                           routing: PendingRequestRouting(route: "user", koeNote: DemoContent.koeNote),
                                           onAnswer: { _ in })
            }.padding()
            try capture(permission, size: CGSize(width: 560, height: 300), name: "mac-permission-note-\(suffix)",
                        appearance: appearance)
        }
    }

    /// The project's screens with the shared header, light and dark: the MCP tab grouped by
    /// scope over the in-memory engine (the project's own servers first, one
    /// lacking a value and a local one left in Claude Code's configuration, a global SSE server
    /// Codex skips, the main «Añadir servidor» and the footer), Settings' MCP servers with their
    /// footer, Koe's Conocimiento header and the Plan tab without plans.
    /// A project's MCP servers of each origin: one of its own lacking
    /// a value and off, one on, a local one left in Claude Code's configuration, one of the
    /// repository pending, and global ones, one SSE that Codex skips and one off.
    private static var mcpStoreSample: McpConfigGetResult {
        let stdio = McpServerDefinition(type: .stdio, command: "npx", args: ["-y", "@sentry/mcp-server"])
        let http = McpServerDefinition(type: .http, url: "https://mcp.example.com/github")
        let postgres = McpServer(name: "postgres", origin: .project,
                                 definition: McpServerDefinition(type: .stdio, command: "uvx", args: ["mcp-postgres"]),
                                 enabled: false, disabled: false, approval: .pending, overrides: false,
                                 projectFile: "/srv/recetas/.mcp.json")
        let stripe = McpServer(name: "stripe", origin: .user,
                               definition: McpServerDefinition(type: .http, url: "https://mcp.stripe.com"),
                               enabled: false, disabled: true, overrides: false)
        return McpConfigGetResult(folders: ["/srv/recetas", "/srv/recetas/web"], servers: [
            McpServer(name: "aws", origin: .local,
                      definition: McpServerDefinition(type: .stdio, command: "uvx", args: ["mcp-proxy-for-aws"]),
                      enabled: true, disabled: false, overrides: false),
            McpServer(name: "events", origin: .user, definition: McpServerDefinition(type: .sse, url: "https://events.example.com/sse"),
                      enabled: true, disabled: false, overrides: false, agentsSkipping: [.codex]),
            McpServer(name: "github", origin: .user, definition: http, enabled: true, disabled: false, overrides: false),
            McpServer(name: "pagos", origin: .engine,
                      definition: McpServerDefinition(type: .http, url: "https://mcp.stripe.com",
                                                      headers: ["Authorization": ""]),
                      enabled: false, disabled: true, overrides: false, missingValues: ["Authorization"]),
            postgres,
            McpServer(name: "sentry", origin: .engine, definition: stdio, enabled: true, disabled: false, overrides: false),
            stripe,
        ])
    }

    /// The project's MCP tab over an engine that keeps each project's own servers (the data of
    /// `projectScreens`' «mac-project-mcp-store»), in a titled window. On the capture VM's screen
    /// (scripts/capture-mac-window-vm.sh) the app is active: «Añadir servidor» has the main
    /// button's style and the switches that are on their colour, which a window off screen draws
    /// as inactive. There it also opens the «…» menu of `aws`, the local server left in Claude
    /// Code's configuration, with «Guardar en el proyecto», and takes it: a menu cannot be opened
    /// off screen. Off the VM the window is drawn off screen, inactive, and no menu is taken.
    @Test func projectMCPWindow() async throws {
        let rig = try Rig()
        let project = try #require(DemoContent.projects.first)
        let fake = FakeEngine()
        let result = Self.mcpStoreSample
        fake.rpcResponder = { rpc in
            rpc.method == RPCMethods.McpConfigGet.name
                ? RPCResult(id: rpc.id, RPCMethods.McpConfigGet.self, result: result) : nil
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        rig.services.projectData = EngineProjectData(engine: { client })
        let source = rig.services.projectData.mcpConfig(for: project.id)
        await source.load()
        try #require(source.state != nil)

        for (appearance, suffix) in Self.appearances {
            var menuError: Error?
            try captureWindow(ProjectMCPView(project: project).environment(rig.services),
                              size: CGSize(width: 720, height: 860), name: "mac-project-mcp-store-window-\(suffix)",
                              appearance: appearance) { window in
                do {
                    try Self.captureActionsMenu(in: window, holding: L10n.mcpSaveToProject,
                                                name: "mac-project-mcp-store-save-\(suffix)")
                } catch {
                    menuError = error
                }
            }
            if let menuError { throw menuError }
        }
    }

    /// Opens the «…» menu of the MCP tab that holds `item` (only the local server's has
    /// «Guardar en el proyecto») and takes the window with the menu over it from the screen, then
    /// closes the menu. Only on the VM's screen, where the app is active: the menu tracks the
    /// mouse in its own loop, so the shot is taken from a timer of that loop.
    private static func captureActionsMenu(in window: NSWindow, holding item: String, name: String) throws {
        func popUps(_ view: NSView) -> [NSPopUpButton] {
            (view as? NSPopUpButton).map { [$0] } ?? view.subviews.flatMap(popUps)
        }
        let all = window.contentView.map(popUps) ?? []
        // SwiftUI fills a menu's items when it opens: the buttons are told apart by their place,
        // from the top, and the item is checked once the menu is open.
        let ordered = all.sorted { $0.convert($0.bounds, to: nil).maxY > $1.convert($1.bounds, to: nil).maxY }
        print("ViewCaptureTests: \(ordered.count) pop-up buttons at",
              ordered.map { "\($0.convert($0.bounds, to: nil).origin)" })
        // The rows of «De este proyecto»: pagos, sentry, then aws, the local one.
        let button = try #require(ordered.count > 2 ? ordered[2] : nil, "no «…» button of aws")
        final class Taken { var shot: Result<Data, Error>?; var titles: [String] = [] }
        let taken = Taken()
        let pid = ProcessInfo.processInfo.processIdentifier
        // A menu opens only in the app in front: after the window comes forward, the system may
        // take a moment to tell; one more try if the menu did not open.
        for _ in 0..<3 where taken.shot == nil {
            let frontBy = Date().addingTimeInterval(5)
            while NSWorkspace.shared.frontmostApplication?.processIdentifier != pid, Date() < frontBy {
                runWithEvents(for: 0.25)
            }
            let timer = Timer(timeInterval: 1.5, repeats: false) { _ in
                MainActor.assumeIsolated {
                    let menu = button.menu
                    taken.titles = menu?.items.map(\.title) ?? []
                    if !taken.titles.isEmpty { taken.shot = Result { try screenImage(of: window) } }
                    menu?.cancelTracking()
                }
            }
            RunLoop.main.add(timer, forMode: .common)
            button.performClick(nil)
            timer.invalidate()
            runWithEvents(for: 0.5)
        }
        print("ViewCaptureTests: the menu held \(taken.titles)")
        #expect(taken.titles.contains(item), "the menu of aws lacks \(item): \(taken.titles)")
        let png = try #require(taken.shot, "the menu did not open").get()
        try png.write(to: try #require(CaptureFolder.url).appendingPathComponent("\(name).png"))
    }

    /// The screen's part `window` and this app's windows over it (a menu, at a higher level)
    /// cover, as the screen shows it (the menu's glass over what is behind it), with
    /// ScreenCaptureKit. It waits for its answer, which comes on another queue,
    /// without the main run loop, which a menu's tracking holds.
    private static func screenImage(of window: NSWindow) throws -> Data {
        let windowID = CGWindowID(window.windowNumber)
        let scale = window.backingScaleFactor
        let done = DispatchSemaphore(value: 0)
        let lock = OSAllocatedUnfairLock<Result<CGImage, Error>?>(initialState: nil)
        SCShareableContent.getExcludingDesktopWindows(false, onScreenWindowsOnly: true) { content, error in
            guard let content, let shown = content.windows.first(where: { $0.windowID == windowID }),
                  let display = content.displays.first(where: { $0.frame.intersects(shown.frame) }) else {
                lock.withLock { $0 = .failure(error ?? CocoaError(.featureUnsupported)) }
                done.signal()
                return
            }
            let pid = ProcessInfo.processInfo.processIdentifier
            let ours = content.windows.filter {
                $0.windowID == windowID || ($0.owningApplication?.processID == pid && $0.windowLayer > 0)
            }
            let area = ours.reduce(shown.frame) { $0.union($1.frame) }.intersection(display.frame)
            let configuration = SCStreamConfiguration()
            configuration.width = Int(area.width * scale)
            configuration.height = Int(area.height * scale)
            configuration.showsCursor = false
            configuration.captureResolution = .best
            configuration.sourceRect = area.offsetBy(dx: -display.frame.minX, dy: -display.frame.minY)
            let filter = SCContentFilter(display: display, excludingWindows: [])
            SCScreenshotManager.captureImage(contentFilter: filter, configuration: configuration) { image, error in
                lock.withLock { $0 = image.map { .success($0) } ?? .failure(error ?? CocoaError(.featureUnsupported)) }
                done.signal()
            }
        }
        guard done.wait(timeout: .now() + 20) == .success, let result = lock.withLock({ $0 }) else {
            throw CocoaError(.featureUnsupported)
        }
        let image = try result.get()
        return try #require(NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:]))
    }

    @Test func projectScreens() async throws {
        let rig = try Rig()
        let http = McpServerDefinition(type: .http, url: "https://mcp.example.com/github")
        let store = Self.mcpStoreSample
        let project = try #require(DemoContent.projects.first)

        let fake = FakeEngine()
        let users = McpConfigUserServersResult(servers: [
            McpServer(name: "events", origin: .user, definition: McpServerDefinition(type: .sse, url: "https://events.example.com/sse"),
                      enabled: true, disabled: false, overrides: false),
            McpServer(name: "github", origin: .user, definition: http, enabled: true, disabled: false, overrides: false),
        ])
        fake.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.McpConfigGet.name: RPCResult(id: rpc.id, RPCMethods.McpConfigGet.self, result: store)
            case RPCMethods.McpConfigUserServers.name:
                RPCResult(id: rpc.id, RPCMethods.McpConfigUserServers.self, result: users)
            default: nil
            }
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        rig.services.projectData = EngineProjectData(engine: { client })
        let source = rig.services.projectData.mcpConfig(for: project.id)
        await source.load()
        try #require(source.state != nil)
        try await rig.services.projectData.userMCPServers().load()

        for (appearance, suffix) in Self.appearances {
            try capture(ProjectMCPView(project: project).environment(rig.services),
                        size: CGSize(width: 720, height: 900), name: "mac-project-mcp-store-\(suffix)", appearance: appearance)
            let local = SettingsEngine(id: MacEngines.localKey, name: L10n.enginesThisComputer, state: .connected)
            try capture(UserMCPServersSection(current: local, engines: [local], selection: .constant(local.id.uuidString),
                                              source: rig.services.projectData.userMCPServers())
                .formStyle(.grouped).environment(rig.services),
                        size: CGSize(width: 640, height: 380), name: "mac-settings-mcp-store-\(suffix)",
                        appearance: appearance)
        }

        for (appearance, suffix) in Self.appearances {
            let context = ProjectTabView(projectId: project.id, tab: .context,
                                         openPanels: rig.services.openPanels, appState: rig.services.appState,
                                         onOpenSession: { _ in }, onNewSession: {},
                                         contextDraft: .constant(ProjectContextDraft()),
                                         knowledgeState: .constant(KnowledgeBrowserState()))
            try capture(context.environment(rig.services), size: CGSize(width: 900, height: 520),
                        name: "mac-project-context-\(suffix)", appearance: appearance)
            try capture(VStack(alignment: .leading, spacing: 16) {
                ProjectScreenHeader(tab: .plan)
                ProjectScreenHeader(tab: .context)
                KnowledgeGlobalHeader()
                Spacer()
            }.padding(24), size: CGSize(width: 640, height: 300), name: "mac-project-headers-\(suffix)",
                appearance: appearance)
        }
    }

    @Test func helpSettings() throws {
        for (appearance, suffix) in Self.appearances {
            try capture(HelpSettingsView(), size: CGSize(width: 640, height: 560),
                        name: "mac-help-\(suffix)", appearance: appearance)
        }
    }

    /// Pro on the Mac, light and dark: Settings › Account signed out (signing in first, then «Get Pro»),
    /// with Pro (the apps with «Remove», «Manage Subscription»), lapsed («Get Pro»), waiting for a
    /// payment, and a sixth sign-in refused with the account's apps; the Add Engine sheet refusing a
    /// second engine without Pro; Settings › Engines with two engines kept out of view, «Needs Pro»,
    /// and the page of one; and the notice of engines out of view. Made-up accounts
    /// (`ProAccount.showForDemo`): no service, key or Keychain is touched.
    @Test(.timeLimit(.minutes(4))) func proScreens() async throws {
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let rig = try Rig()
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("pro-captures-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let suite = "pro-captures-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { UserDefaults().removePersistentDomain(forName: suite) }
        let pins = CertificateService(isolatedTrustedDevicesAt: folder.appendingPathComponent("pins.json"))
        // Without Pro the Mac pairs no engine besides its own.
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .signedOut,
                                   storage: .isolated(storeURL: folder.appendingPathComponent("remote_engines.json"),
                                                      defaults: defaults, tailcatCredentials: .inMemory()))
        rig.services.macEngines = MacEngines(appState: rig.services.appState, registry: registry, pins: pins,
                                             client: ClientInfo(kind: .macApp, deviceName: "Test Mac",
                                                                appVersion: "test")) { .missing }
        // Two engines paired before the lock: kept, never connected, listed as needing Pro.
        var kept: [UUID] = []
        for (name, host) in [("Home server", "home-server.local"), ("Office Linux", "office-linux.local")] {
            let mac = PairedMac(id: UUID(), name: name, localHost: host, remoteHost: nil, port: 7443, deviceId: UUID(),
                                addedAt: Date(timeIntervalSince1970: 1_800_000_000),
                                lastConnectedAt: Date(timeIntervalSince1970: 1_800_086_400))
            registry.add(mac)
            kept.append(mac.id)
        }
        let navigation = AppNavigationModel(layout: .wide)
        let enginesSettings = EnginesSettingsView().environment(\.appNavigation, navigation)
            .environment(rig.services)
            .environment(rig.services.engineService)
            .environment(rig.services.openPanels)
        func settings(_ demo: ProAccount.Demo, waiting: Bool = false) -> some View {
            let account = ProAccount(store: MemoryItems(), label: "MacBook Air")
            account.showForDemo(demo)
            let buying = ProBuying(account: account, open: { _ in })
            buying.showForDemo(waiting ? .waiting : .idle)
            return ProBuyingSections.settings(account: account, buying: buying).environment(rig.services)
        }
        let size = CGSize(width: 640, height: 760)
        for (appearance, suffix) in Self.appearances {
            for demo in ProAccount.Demo.allCases {
                try await capture(settings(demo), size: size, name: "mac-account-\(demo.rawValue)-\(suffix)",
                                  appearance: appearance, settle: .milliseconds(500), active: true,
                                  captureSheet: [.limit, .here, .all, .other].contains(demo))
            }
            try await capture(settings(.noPro, waiting: true), size: size, name: "mac-account-waiting-\(suffix)",
                              appearance: appearance, settle: .milliseconds(500), active: true)
            let sheet = AddEngineSheet(flow: rig.services.macEngines.pairingFlow).environment(rig.services)
            try capture(sheet, size: CGSize(width: 460, height: 190), name: "mac-pairing-refused-\(suffix)",
                        appearance: appearance)
            navigation.stack.select(.home)
            try capture(enginesSettings, size: CGSize(width: 640, height: 420), name: "mac-engines-needs-pro-\(suffix)",
                        appearance: appearance)
            navigation.stack.push(.engine(kept[0]))
            try capture(enginesSettings, size: CGSize(width: 640, height: 560),
                        name: "mac-engine-page-needs-pro-\(suffix)", appearance: appearance)
            navigation.stack.select(.home)
            try captureAlert(title: L10n.enginesHiddenTitle, message: L10n.enginesHiddenMessageComputer,
                             buttons: [L10n.ok], name: "mac-pro-ended-\(suffix)", appearance: appearance)
        }
    }

    /// Only synthetic credentials and in-memory transports are used for linking captures.
    @Test(.timeLimit(.minutes(3))) func localNetwork() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        for (direct, tunnel, name) in [(false, true, "pin-off"), (true, false, "local"),
                                       (true, true, "both"), (false, false, "off")] {
            try await capturePairing(direct: direct, tunnel: tunnel, name: name)
        }
    }

    private func capturePairing(direct: Bool, tunnel: Bool, name: String) async throws {
        let engine = FakeEngine()
        let status = LocalNetworkStatus(enabled: direct, tcp: TcpStatus(state: direct ? .listening : .off, address: ":8765"),
                                        addresses: direct ? [.init(kind: .shortName, host: "studio", port: 8765)] : [])
        let link = PairingLink(hosts: direct ? ["studio.local"] : [], fingerprint: String(repeating: "ab", count: 32),
                               token: "demo", name: "studio", tailcat: tunnel ? try TailcatLinkTests.address() : nil).absoluteString
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.RemoteStatus.name:
                let remote = RemoteStatus(enabled: tunnel, state: tunnel ? .running : .off, forwardNodeKey: "", relay: .init(kind: .koecode))
                return RPCResult(id: rpc.id, RPCMethods.RemoteStatus.self, result: .init(status: remote))
            case RPCMethods.LocalNetworkStatus.name:
                return RPCResult(id: rpc.id, RPCMethods.LocalNetworkStatus.self,
                                 result: LocalNetworkStatusResult(status: status))
            case RPCMethods.DeviceList.name:
                return RPCResult(id: rpc.id, RPCMethods.DeviceList.self, result: DeviceListResult(devices: []))
            case RPCMethods.PairingOpen.name:
                let expires = Int64(Date().addingTimeInterval(272).timeIntervalSince1970 * 1000)
                return RPCResult(id: rpc.id, RPCMethods.PairingOpen.self,
                                 result: PairingOpenResult(pin: direct ? "123456" : "", link: link, expiresAt: expires))
            default:
                return nil
            }
        }
        let client = EngineClient(configuration: engine.configuration(), settings: EngineConnectionSettings(role: .local))
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        let rig = try Rig()
        let localNetwork = EngineLocalNetworkModel(client.settings)
        rig.services.engineLocalNetwork = localNetwork
        let pairing = EnginePairingModel(engine: { client })
        rig.services.enginePairing = pairing
        localNetwork.begin()
        pairing.begin()
        defer {
            pairing.end()
            localNetwork.end()
        }
        try await waitUntil(5, "local_network.status") { localNetwork.isAvailable }
        try await waitUntil(5, "the pairing window") { pairing.window != nil }
        for (appearance, suffix) in Self.appearances {
            let section = EngineConnectionsForm(settings: client.settings) { .computer }
            try await capture(section, size: CGSize(width: 640, height: 720), name: "mac-network-\(name)-\(suffix)",
                              appearance: appearance, settle: .milliseconds(500), active: true)
            let sheet = EnginePairingSheetView()
                .environment(rig.services)
                .environment(rig.services.openPanels)
            try await captureEngineSheet(sheet, rig: rig, engine: MacEngines.localKey,
                                         name: "mac-pairing-\(name)-\(suffix)", appearance: appearance)
        }
    }

    /// «Do you trust this folder?», light and dark, in the capture's language: the question of
    /// `FolderTrustQuestion` before a new project's `project.create`. SwiftUI's `alert` is an
    /// `NSAlert` sheet on macOS and draws nothing off screen, so it is built with the alert's
    /// texts and buttons, «Trust» (the default) first, and the folder under the home with `~`, as
    /// the alert shows it (`tildeAbbreviatedPath`).
    @Test func folderTrustQuestion() throws {
        let folder = "~/\(DemoText.text("Proyectos", en: "Projects"))/new-idea"
        for (appearance, suffix) in Self.appearances {
            try captureAlert(title: L10n.folderTrustTitle, message: L10n.folderTrustMessage(folder: folder),
                             buttons: [L10n.folderTrustTrust, L10n.folderTrustDecline],
                             name: "mac-folder-trust-\(suffix)", appearance: appearance)
        }
    }

    /// The confirmation of a change of Koe's agent. SwiftUI's `confirmationDialog` is an
    /// `NSAlert` sheet on macOS and draws nothing in an off-screen hosting view, so the capture
    /// builds that alert with the dialog's texts and buttons, in the section's order.
    private func captureAgentConfirmation(agent: String, name: String, appearance: NSAppearance.Name) throws {
        try captureAlert(title: L10n.koeAgentConfirmTitle(agent: agent), message: L10n.koeAgentConfirmMessage(agent: agent),
                         buttons: [L10n.koeAgentConfirmChange, L10n.cancel], name: name, appearance: appearance)
    }

    /// A `confirmationDialog` drawn as the `NSAlert` it becomes on macOS: its title, message
    /// and buttons in the dialog's order.
    private func captureAlert(title: String, message: String, buttons: [String], name: String,
                              appearance: NSAppearance.Name) throws {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = message
        for button in buttons { alert.addButton(withTitle: button) }
        alert.window.appearance = NSAppearance(named: appearance)
        alert.layout()
        let window = alert.window
        let folder = try #require(CaptureFolder.url)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let view = try #require(window.contentView)
        for _ in 0..<5 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            view.layoutSubtreeIfNeeded()
        }
        let rep = try #require(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        view.cacheDisplay(in: view.bounds, to: rep)
        // The alert's background is a visual effect view, which caching leaves out: the
        // texts go over the window's background in the same appearance.
        let canvas = try #require(view.bitmapImageRepForCachingDisplay(in: view.bounds))
        let context = try #require(NSGraphicsContext(bitmapImageRep: canvas))
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        try #require(NSAppearance(named: appearance)).performAsCurrentDrawingAppearance {
            NSColor.windowBackgroundColor.setFill()
            view.bounds.fill()
        }
        rep.draw(in: view.bounds, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
        NSGraphicsContext.restoreGraphicsState()
        let png = try #require(canvas.representation(using: .png, properties: [:]))
        try png.write(to: folder.appendingPathComponent("\(name).png"))
    }

    // MARK: - Session rows' indicators

    /// A session row's indicators on the right, light and dark: with and without Koe's paw
    /// print and the bell, and a project's main session, whose name is a headline.
    @Test func sessionRowIndicators() throws {
        let project = try #require(DemoContent.projects.first)
        func row(_ name: String, footprint: Bool, bell: Bool) -> SessionRowData {
            SessionRowData(id: UUID(), name: name, path: "~/Proyectos/recetas", isRunning: true, isSelected: false,
                           statusColor: .green, bell: bell ? .finished : nil).withKoeFootprint(footprint)
        }
        let main = row(project.name, footprint: true, bell: true)
        let rows = [row("Huella y campanita", footprint: true, bell: true),
                    row("Solo huella", footprint: true, bell: false),
                    row("Solo campanita", footprint: false, bell: true),
                    row("Sin huella ni campanita", footprint: false, bell: false)]
        for (appearance, suffix) in Self.appearances {
            let sidebar = VStack(spacing: 0) {
                SessionRowView(data: main, projectIcon: ProjectIconView(project: project, size: 20))
                ForEach(rows) { SessionRowView(data: $0) }
                Spacer(minLength: 0)
            }
            .padding(8)
            try capture(sidebar, size: CGSize(width: 300, height: 300), name: "mac-row-indicators-sidebar-\(suffix)",
                        appearance: appearance)
        }
    }

    /// The sidebar with the demo sessions, light and dark, two of them with the bell (one also
    /// with Koe's paw print): «Activas» and inside the travel project.
    @Test func sidebarIndicators() throws {
        try withCleanStore {
            let rig = try Rig()
            for id in [DemoContent.Ids.travel, DemoContent.Ids.recipesApi] {
                rig.services.appState.updateSession(id) { $0.agentFinishedWhileAway = true }
            }
            for (appearance, suffix) in Self.appearances {
                rig.services.openPanels.sidebar.selectedProjectId = nil
                UserDefaults.standard.set(SharedSessionListFilter.active.rawValue, forKey: Self.filterKey)
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 640),
                            name: "mac-sidebar-indicators-active-\(suffix)", appearance: appearance)
                UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
                rig.services.openPanels.sidebar.selectedProjectId = DemoContent.Ids.travelProject
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 640),
                            name: "mac-sidebar-indicators-project-\(suffix)", appearance: appearance)
            }
        }
    }

    // MARK: - Engines in the sidebar

    /// The sidebar's engine headers, light and dark, this engine with a long real name: this
    /// engine alone (no header, and Koe's band naming this engine), with one remote engine, a
    /// Linux server, and with three: that server and a Mac with the app, both connected, and one
    /// that is off. «Proyectos» and «Activas». Each engine's header is discreet, its symbol in the
    /// colour it says (the one that is off, the one it said last), and a connected engine's page
    /// shows «Color». This engine alone and with the server, on a laptop and on a desktop as it
    /// says (`EngineInfo.machine`): its header's symbol and the one under «Koe».
    @Test func sidebarEngines() async throws {
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("sidebar-engines-captures-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let suite = "sidebar-engines-captures-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { UserDefaults().removePersistentDomain(forName: suite) }
        let pins = CertificateService(isolatedTrustedDevicesAt: folder.appendingPathComponent("pins.json"))
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: folder.appendingPathComponent("remote_engines.json"),
                                                      defaults: defaults, tailcatCredentials: .inMemory()))
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: folder)

        /// A connected engine of `kind` and `color` with its projects (name, colour, icon), in
        /// `registry`.
        func connected(_ name: String, kind: EngineKind, color: EngineColor, projects: [(String, String, String)],
                       in registry: MacRegistry) throws -> (UUID, FakeEngine) {
            let id = UUID()
            // A certificate of its own: the pins keep one engine per certificate.
            let engineFolder = folder.appendingPathComponent(id.uuidString, isDirectory: true)
            try FileManager.default.createDirectory(at: engineFolder, withIntermediateDirectories: true)
            let certificate = try IOSTestIdentity.make(commonName: name, in: engineFolder).certificateDER
            try pins.addTrustedDevice(id: id, name: name, certificateDER: certificate)
            registry.add(PairedMac(id: id, name: name, localHost: "engine-\(registry.macs.count).local", remoteHost: nil,
                                   port: 8765, deviceId: UUID(), addedAt: Date()))
            let fake = FakeEngine()
            var welcome = FakeEngine.makeWelcome()
            welcome.engine.engineName = name
            welcome.engine.kind = kind
            fake.authStatus.appVersion = "2.1.0"
            welcome.engine.os = kind == .linux ? "linux" : "darwin"
            welcome.engine.arch = kind == .linux ? "amd64" : "arm64"
            welcome.engine.engineColor = color
            fake.welcome = welcome
            let wire = projects.map { name, color, icon in
                KoeWire.Project(id: EngineID.wire(UUID()), rev: 1, name: name, color: color, icon: icon,
                                  rootDirectory: "/home/demo/Proyectos/\(name.lowercased())")
            }
            fake.rpcResponder = { rpc in
                switch rpc.method {
                case RPCMethods.SessionList.name:
                    return RPCResult(id: rpc.id, RPCMethods.SessionList.self,
                                     result: SessionListResult(sessions: []))
                case RPCMethods.ProjectList.name:
                    return RPCResult(id: rpc.id, RPCMethods.ProjectList.self,
                                     result: ProjectListResult(projects: wire))
                case RPCMethods.DecisionList.name:
                    return RPCResult(id: rpc.id, RPCMethods.DecisionList.self,
                                     result: DecisionListResult(decisions: [], koePaused: false))
                default:
                    return RPCResult(id: rpc.id, result: [:])
                }
            }
            return (id, fake)
        }
        let (linux, linuxEngine) = try connected("Servidor de ejemplo", kind: .linux, color: .purple,
                                                 projects: [("Backups", "teal", "externaldrive.fill"),
                                                            ("Scraper", "red", "ant.fill")], in: registry)
        let (mac, macEngine) = try connected("iMac de casa", kind: .macAppBundled, color: .teal,
                                             projects: [("Fotos", "pink", "camera.fill")], in: registry)
        // «Servidor de la oficina» refuses the connection, as an engine that is off would; its
        // colour is the one it said when it last connected.
        let offline = UUID()
        var office = PairedMac(id: offline, name: "Servidor de la oficina", localHost: "oficina.local",
                               remoteHost: nil, port: 8765, deviceId: UUID(), addedAt: Date())
        office.lastConnectedAt = Date().addingTimeInterval(-86400)
        office.engineColor = .orange
        registry.add(office)
        let offlineEngine = FakeEngine()
        offlineEngine.openError = .connectionFailed(posixCode: ECONNREFUSED, description: "refused")

        let saved = Rig.storeKeys.map { UserDefaults.standard.object(forKey: $0) }
        Rig.storeKeys.forEach { UserDefaults.standard.removeObject(forKey: $0) }
        defer {
            for (key, value) in zip(Rig.storeKeys, saved) {
                if let value { UserDefaults.standard.set(value, forKey: key) } else {
                    UserDefaults.standard.removeObject(forKey: key)
                }
            }
        }
        let rig = try Rig()
        let manager = rig.services.openPanels
        manager.sidebar.running = Set(manager.sidebar.sessions.filter(\.isRunning).map(\.id))
        // This engine alone: a registry of its own, empty, never the test host's.
        let alone = try #require(UserDefaults(suiteName: suite + "-alone"))
        defer { UserDefaults().removePersistentDomain(forName: suite + "-alone") }
        let empty = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                storage: .isolated(storeURL: folder.appendingPathComponent("alone.json"),
                                                   defaults: alone, tailcatCredentials: .inMemory()))
        // A real, long name for this engine, to see it under «Koe» and in its header, and how it is cut.
        let localName = "MacBook Pro de Lucía Fernández"
        let aloneEngines = MacEngines(appState: rig.services.appState, registry: empty, pins: pins,
                                      client: ClientInfo(kind: .macApp, deviceName: "Test Mac",
                                                         appVersion: "test")) { .missing }
        aloneEngines.localEngineName = { localName }
        rig.services.macEngines = aloneEngines
        let filters: [SharedSessionListFilter] = [.projects, .active]
        let machines: [MachineKind] = [.laptop, .desktop]
        for (appearance, suffix) in Self.appearances {
            for filter in filters {
                UserDefaults.standard.set(filter.rawValue, forKey: Self.filterKey)
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 640),
                            name: "mac-engines-one-\(filter.rawValue)-\(suffix)", appearance: appearance)
            }
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            for machine in machines {
                aloneEngines.localEngineMachine = { machine }
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 640),
                            name: "mac-engines-one-\(machine.rawValue)-\(suffix)", appearance: appearance)
            }
            aloneEngines.localEngineMachine = { nil }
        }

        let device = identity.device
        // This engine and one remote: a registry of its own with the Linux server alone.
        let pairDefaults = try #require(UserDefaults(suiteName: suite + "-pair"))
        defer { UserDefaults().removePersistentDomain(forName: suite + "-pair") }
        let pairRegistry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                       storage: .isolated(storeURL: folder.appendingPathComponent("pair.json"),
                                                          defaults: pairDefaults, tailcatCredentials: .inMemory()))
        let (pairServer, pairEngine) = try connected("Servidor de ejemplo", kind: .linux, color: .purple,
                                                     projects: [("Backups", "teal", "externaldrive.fill"),
                                                                ("Scraper", "red", "ant.fill")], in: pairRegistry)
        let pair = MacEngines(appState: rig.services.appState, registry: pairRegistry, pins: pins,
                              client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test")) {
            .ready(device)
        }
        pair.localEngineColor = { .blue }
        pair.localEngineName = { localName }
        pair.adjustConfiguration = { configuration, _ in configuration.wrapTransport = { _ in pairEngine.factory() } }
        pair.start()
        for _ in 0..<100 where pair.remoteProjects(of: pairServer).count < 2 {
            try await Task.sleep(for: .milliseconds(50))
        }
        try #require(pair.remoteProjects(of: pairServer).count == 2, "the Linux engine's projects")
        rig.services.macEngines = pair
        for (appearance, suffix) in Self.appearances {
            for filter in filters {
                UserDefaults.standard.set(filter.rawValue, forKey: Self.filterKey)
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 700),
                            name: "mac-engines-two-\(filter.rawValue)-\(suffix)", appearance: appearance)
            }
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            for machine in machines {
                pair.localEngineMachine = { machine }
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 700),
                            name: "mac-engines-two-\(machine.rawValue)-\(suffix)", appearance: appearance)
            }
            pair.localEngineMachine = { nil }
        }
        await pair.stop()
        if ProcessInfo.processInfo.environment["KOECODE_CAPTURE_PAIR_ONLY"] == "1" { return }

        let engines = MacEngines(appState: rig.services.appState, registry: registry, pins: pins,
                                 client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test")) {
            .ready(device)
        }
        engines.localEngineColor = { .blue }
        engines.localEngineName = { localName }
        engines.adjustConfiguration = { configuration, paired in
            let fake = paired.id == linux ? linuxEngine : paired.id == mac ? macEngine : offlineEngine
            configuration.wrapTransport = { _ in fake.factory() }
        }
        engines.start()
        for _ in 0..<100 where engines.remoteProjects(of: linux).count < 2 || engines.remoteProjects(of: mac).isEmpty
            || engines.state(of: offline) == .connecting {
            try await Task.sleep(for: .milliseconds(50))
        }
        try #require(engines.remoteProjects(of: linux).count == 2, "the Linux engine's projects")
        rig.services.macEngines = engines
        for (appearance, suffix) in Self.appearances {
            for filter in filters {
                UserDefaults.standard.set(filter.rawValue, forKey: Self.filterKey)
                try capture(rig.sidebar(), size: CGSize(width: 300, height: 760),
                            name: "mac-engines-several-\(filter.rawValue)-\(suffix)", appearance: appearance)
            }
        }
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let request = try requestAgentCaptureActivation()
        defer { try? FileManager.default.removeItem(at: request) }
        let host = try #require(engines.connection(for: linux))
        let info = try #require(host.info)
        var scene = EnginePresentation()
        scene.receive(.connected, path: .tailcatRelay)
        host.settings.connected(host.client, generation: 2, id: info.engineID)
        host.settings.confirm(LocalNetworkStatus(enabled: true, tcp: .init(state: .listening),
            addresses: [.init(kind: .localName, host: "estudio.local", port: 8765),
                        .init(kind: .ip, host: "192.0.2.34", port: 8765)]), generation: 2)
        host.settings.confirm(RemoteStatus(enabled: true, state: .running, forwardNodeKey: "",
                                           relay: .init(kind: .koecode)), generation: 2)
        rig.services.engineService.showForCaptures(Self.connected)
        for (appearance, suffix) in Self.appearances {
            for (id, name) in [(linux, "remote"), (offline, "offline")] {
                try await captureSettings(rig, .engines, engine: id,
                                          name: "mac-\(name)-\(suffix)", appearance: appearance) {
                    if id == linux { host.showForScreenshots(scene) }
                }
            }
        }
        await engines.stop()
    }

    /// The sidebar with a card per machine and the Koes at the foot, light and dark: this engine
    /// alone, with one more and with three; cards with a session that waits for the person or
    /// finished unseen, and with a question of Koe's, which has no bell; an engine that dropped, one with no Koe yet, and four engines in a low window.
    @Test func sidebarMachines() async throws {
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("sidebar-machines-captures-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let foldedKey = "sidebarFoldedEngines"
        let restore = Rig.cleanStore()
        defer {
            restore()
            UserDefaults.standard.removeObject(forKey: foldedKey)
        }
        let device = try IOSTestIdentity.make(commonName: "Test Mac", in: folder).device
        let rig = try Rig()
        rig.services.engineService.showForCaptures(Self.connected)
        let manager = rig.services.openPanels
        manager.sidebar.running = Set(manager.sidebar.sessions.filter(\.isRunning).map(\.id))

        /// Remote engines: name, kind, colour, and a project with its sessions; with a Koe or without.
        typealias Machine = (name: String, kind: EngineKind, color: EngineColor, project: (String, String, String), koe: Bool)
        let server: Machine = ("servidor", .linux, .purple, ("Backups", "teal", "externaldrive.fill"), true)
        let studio: Machine = ("Mac Studio", .macAppBundled, .orange, ("Fotos", "pink", "camera.fill"), true)
        let newcomer: Machine = ("mini", .linux, .teal, ("Scraper", "red", "ant.fill"), false)

        func scene(_ name: String, _ machines: [Machine], filters: [SharedSessionListFilter] = [.projects],
                   folded: [Int] = [], waiting: Bool = false, koeAsks: Bool = false, dropped: Int? = nil, inProject: Bool = false,
                   height: CGFloat = 640) async throws {
            let id = UUID().uuidString
            let suite = "sidebar-machines-captures-\(id)"
            let defaults = try #require(UserDefaults(suiteName: suite))
            defer { UserDefaults().removePersistentDomain(forName: suite) }
            let pins = CertificateService(isolatedTrustedDevicesAt: folder.appendingPathComponent("pins-\(id).json"))
            let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                       storage: .isolated(storeURL: folder.appendingPathComponent("engines-\(id).json"),
                                                          defaults: defaults, tailcatCredentials: .inMemory()))
            var fakes: [UUID: FakeEngine] = [:]
            for machine in machines {
                let key = UUID()
                let certificate = folder.appendingPathComponent(key.uuidString, isDirectory: true)
                try FileManager.default.createDirectory(at: certificate, withIntermediateDirectories: true)
                try pins.addTrustedDevice(id: key, name: machine.name, certificateDER:
                    IOSTestIdentity.make(commonName: machine.name, in: certificate).certificateDER)
                registry.add(PairedMac(id: key, name: machine.name, localHost: "engine-\(fakes.count).local", remoteHost: nil,
                                       port: 8765, deviceId: UUID(), addedAt: Date()))
                fakes[key] = Self.machineEngine(name: machine.name, kind: machine.kind, color: machine.color,
                                                project: machine.project, koe: machine.koe)
            }
            let keys = registry.visibleMacs.map(\.id)
            let engines = MacEngines(appState: rig.services.appState, registry: registry, pins: pins,
                                     client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test")) {
                .ready(device)
            }
            engines.localEngineColor = { .blue }
            engines.localEngineName = { "MacBook Pro 14" }
            engines.localEngineMachine = { .laptop }
            engines.adjustConfiguration = { configuration, paired in
                guard let fake = fakes[paired.id] else { return }
                configuration.wrapTransport = { _ in fake.factory() }
            }
            engines.start()
            for _ in 0..<100 where !keys.allSatisfy({ !engines.remoteProjects(of: $0).isEmpty }) {
                try await Task.sleep(for: .milliseconds(50))
            }
            try #require(keys.allSatisfy { !engines.remoteProjects(of: $0).isEmpty }, "the engines' projects")
            if let dropped {
                let fake = try #require(fakes[keys[dropped]])
                fake.openError = .connectionFailed(posixCode: ECONNREFUSED, description: "refused")
                fake.current?.cut()
                for _ in 0..<100 where engines.state(of: keys[dropped]).isConnected || engines.state(of: keys[dropped]).isAttempting {
                    try await Task.sleep(for: .milliseconds(50))
                }
            }
            let waitingSession = waiting ? engines.sidebarGroups(local: nil).groups.first?.projects.first?.mainSessionId : nil
            if let waitingSession {
                rig.services.appState.updateSession(waitingSession) { $0.agentFinishedWhileAway = true }
            }
            defer { EngineWaitingBoard.shared.forget(DemoContent.Ids.mac) }
            if waiting { DemoContent.fillWaiting() }
            if koeAsks {
                var alert = testAlert(id: "koe", reason: .escalation, family: .escalation)
                alert.sessionID = EngineID.wire(DemoContent.Ids.recipesApi)
                EngineWaitingBoard.shared.received(EngineWaitingList(alerts: [alert], engineID: "demo", engineName: "demo"),
                                                   from: DemoContent.Ids.mac) { _ in }
            }
            rig.services.macEngines = engines
            UserDefaults.standard.set(([MacEngines.localKey] + keys).enumerated().filter { folded.contains($0.offset) }
                .map(\.element.uuidString).joined(separator: ","), forKey: foldedKey)
            manager.sidebar.selectedProjectId = inProject ? DemoContent.Ids.recipesProject : nil
            for (appearance, suffix) in Self.appearances {
                for filter in filters {
                    UserDefaults.standard.set(filter.rawValue, forKey: Self.filterKey)
                    try capture(rig.sidebar(), size: CGSize(width: 300, height: height),
                                name: "mac-machines-\(name)-\(filter.rawValue)-\(suffix)", appearance: appearance, scale: 2)
                }
            }
            manager.sidebar.selectedProjectId = nil
            await engines.stop()
        }

        try await scene("one", [])
        try await scene("one-in-project", [], inProject: true)
        try await scene("two", [server], filters: [.projects, .active])
        try await scene("two-in-project", [server], inProject: true)
        try await scene("two-folded", [server], filters: [.projects, .active], folded: [1])
        try await scene("two-waiting", [server], folded: [0, 1], waiting: true)
        try await scene("two-waiting-unfolded", [server], waiting: true)
        try await scene("two-waiting-in-project", [server], waiting: true, inProject: true)
        try await scene("two-koe-asks", [server], folded: [0], koeAsks: true)
        try await scene("two-koe-asks-unfolded", [server], koeAsks: true)
        try await scene("two-offline", [server], dropped: 0)
        try await scene("three", [server, studio])
        try await scene("three-folded", [server, studio], folded: [0, 2])
        try await scene("three-without-koe", [server, newcomer])
        try await scene("four-low", [server, studio, newcomer], height: 420)
    }

    /// A remote engine for `sidebarMachines`: one project with its main session and another one,
    /// running, and its Koe when it has one.
    private static func machineEngine(name: String, kind: EngineKind, color: EngineColor,
                                      project: (String, String, String), koe: Bool) -> FakeEngine {
        let fake = FakeEngine()
        var welcome = FakeEngine.makeWelcome()
        welcome.engine.engineName = name
        welcome.engine.kind = kind
        welcome.engine.os = kind == .linux ? "linux" : "darwin"
        welcome.engine.engineColor = color
        fake.welcome = welcome
        let main = EngineID.wire(UUID()), root = "/home/demo/\(project.0.lowercased())"
        let wire = KoeWire.Project(id: EngineID.wire(UUID()), rev: 1, name: project.0, color: project.1, icon: project.2,
                                   rootDirectory: root, mainSessionID: main)
        func session(_ id: String, _ name: String, path: String, order: Int64, koe: Bool = false) -> KoeWire.Session {
            var session = KoeWire.Session(id: id, rev: 1, name: name, kind: .agent, path: path, fullPath: path, sortOrder: order,
                                          isOrchestrator: koe, agentSessionID: "agent-\(id)", status: .running, activity: .idle,
                                          turnOrigin: nil, activeSubagentIDs: [], pendingPermission: nil,
                                          holdingPeerMessage: false)
            if !koe { session.projectID = wire.id }
            return session
        }
        let sessions = [session(main, project.0, path: root, order: 0),
                        session(EngineID.wire(UUID()), "Revisión", path: root + "/revision", order: 1)]
            + (koe ? [session(EngineID.wire(UUID()), "Koe", path: "/home/demo/KoeCode/Koe", order: 2, koe: true)] : [])
        fake.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: sessions))
            case RPCMethods.ProjectList.name:
                return RPCResult(id: rpc.id, RPCMethods.ProjectList.self, result: ProjectListResult(projects: [wire]))
            case RPCMethods.DecisionList.name:
                return RPCResult(id: rpc.id, RPCMethods.DecisionList.self,
                                 result: DecisionListResult(decisions: [], koePaused: false))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        return fake
    }

    // MARK: - Agents' list

    /// Settings › Agents with the agents an engine detects, light and dark: their icons
    /// (Antigravity's among them) and marks, and the page of an agent of each Auto mode: one
    /// that judges each action, one in a sandbox, one with fixed rules and one with none.
    @Test func agentListLabels() throws {
        let rig = try Rig()
        let agents = [
            CatalogAgent(id: "claude_code", name: "Claude Code", provider: .claudeCode, origin: .included,
                         installed: true, login: .ok,
                         permissionModes: [.default, .acceptEdits, .autoMode, .bypassPermissions, .plan],
                         defaultPermissionMode: .default, autoKind: .classifier),
            CatalogAgent(id: "codex", name: "Codex", provider: .codex, origin: .included, installed: true, login: .ok,
                         permissionModes: [.plan, .autoMode, .bypassPermissions], defaultPermissionMode: .autoMode,
                         autoKind: .classifier),
            CatalogAgent(id: "antigravity", name: "Antigravity CLI", provider: .acp, origin: .included,
                         installed: true, login: .ok, command: "agy", args: ["acp"],
                         permissionModes: [.default, .autoMode], defaultPermissionMode: .default, autoKind: .sandbox),
            CatalogAgent(id: "opencode", name: "OpenCode", provider: .opencode, origin: .included, installed: true,
                         login: .ok, permissionModes: [.autoMode, .bypassPermissions], defaultPermissionMode: .autoMode,
                         autoKind: .rules),
            CatalogAgent(id: "grok", name: "Grok Build", provider: .acp, origin: .included, installed: true, login: .ok,
                         command: "grok", args: ["agent", "stdio"], permissionModes: [.default]),
            CatalogAgent(id: "copilot", name: "GitHub Copilot CLI", provider: .acp, origin: .included, installed: false,
                         login: .unchecked, preview: true,
                         unavailable: TextType(code: "not_a_known_code_for_tests", text: "copilot is not installed.")),
        ]
        let catalog = EngineAgentCatalog(list: EngineAgentCatalogList(agents: agents))
        let settings = EngineAgentSettings(settings: AgentSettings(
            sessionAgent: "claude_code", planAgent: "claude_code", coAuthorship: true,
            agents: agents.map { AgentConfig(id: $0.id, newSession: $0.installed, plans: $0.installed) }))
        for (appearance, suffix) in Self.appearances {
            try capture(AgentsEngineSettingsView(catalog: catalog, settings: settings).environment(rig.services),
                        size: CGSize(width: 640, height: 900), name: "mac-agents-list-\(suffix)", appearance: appearance)
            for id in ["claude_code", "antigravity", "opencode", "grok"] {
                let view = AgentsEngineSettingsView(catalog: catalog, settings: settings, expanded: [id])
                try capture(view.environment(rig.services), size: CGSize(width: 640, height: 1280),
                            name: "mac-agents-expanded-\(id)-\(suffix)", appearance: appearance)
            }
        }
    }

    private static let appearances: [(NSAppearance.Name, String)] = [(.aqua, "light"), (.darkAqua, "dark")]

    /// The history: a plan's item answered on the iPhone, a
    /// message Koe wrote to a session and an item a session closed.
    private static var historyItems: [KoeCode.AutonomyLogItem] {
        let base = Date(timeIntervalSince1970: 1_800_000_000)
        var plan = KoeCode.AutonomyLogItem(id: "p", at: base.addingTimeInterval(600), kind: .decision)
        plan.text = "«Pagos»: step «Checkout» is stopped"
        plan.answer = "Stripe"
        plan.answerDevice = "iPhone"
        plan.closedBy = UserDecision.Closer(kind: .user, name: "iPhone")
        plan.decisionStatus = .answered
        plan.projectName = "Pagos"
        var delegation = KoeCode.AutonomyLogItem(id: "d", at: base.addingTimeInterval(900), kind: .delegation)
        delegation.text = "Sigue con el checkout usando Stripe"
        delegation.sessionName = "Checkout"
        delegation.outcome = .verified
        delegation.reason = "La respuesta del usuario a la pregunta del plan"
        var closed = KoeCode.AutonomyLogItem(id: "c", at: base.addingTimeInterval(1_200), kind: .decision)
        closed.text = "¿Qué base de datos usamos?"
        closed.closedBy = UserDecision.Closer(kind: .session, name: "Backend")
        closed.decisionStatus = .resolved
        return [closed, delegation, plan]
    }

    /// A client of the Koe settings tests' in-memory engine, with Koe's agent.
    private func koeClient() async throws -> EngineClient {
        let fake = FakeEngine()
        let koe = KoeAutonomySettingsTests.KoeEngine()
        koe.engine = fake
        fake.rpcResponder = { rpc in koe.answer(rpc) }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        return client
    }

    /// Settings › Notifications with an engine's four switches, and the project's sessions with one
    /// blocked by its agent's usage limit: its reason and the time it is available again.
    @Test func notificationsAndBlockedSession() throws {
        try withCleanStore {
            try notificationsAndBlockedSessionCaptures()
        }
    }

    private func notificationsAndBlockedSessionCaptures() throws {
        let rig = try Rig()
        let demo = AlertSettings(needsYou: true)
        let key = UUID()
        EngineAlertSwitches.shared.received(demo, from: key) { _ in demo }
        defer { EngineAlertSwitches.shared.forget(key) }
        let retry = Calendar.current.date(bySettingHour: 18, minute: 0, second: 0, of: Date())
        rig.services.appState.updateSession(DemoContent.Ids.recipes) {
            $0.engineState = .waiting(.blocked(reason: .usageLimit, retryAt: retry))
        }
        for (appearance, suffix) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
            try capture(SharedNotificationSettingsView().environment(rig.services), size: CGSize(width: 640, height: 640),
                        name: "mac-settings-notifications-\(suffix)", appearance: appearance)
            let sessions = ProjectTabView(projectId: DemoContent.Ids.recipesProject, tab: .sessions,
                                          openPanels: rig.services.openPanels, appState: rig.services.appState,
                                          onOpenSession: { _ in }, onNewSession: {},
                                          contextDraft: .constant(ProjectContextDraft()),
                                          knowledgeState: .constant(KnowledgeBrowserState()))
            try capture(sessions.environment(rig.services), size: CGSize(width: 900, height: 420),
                        name: "mac-session-blocked-\(suffix)", appearance: appearance)
        }
    }

    // MARK: - Helpers

    /// «New session», light and dark: with other engines paired (the engine picker shows) on
    /// the local engine, on a connected Linux engine with one agent and on an offline one; with
    /// this engine alone; and inside a project; and its project menu. And «New project» filled in,
    /// with a picture too, from «New session», on the Linux engine, and a remote engine's folders.
    /// The local engine is an in-memory one with the agent settings tests' catalogue.
    @Test func newSession() async throws {
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("new-session-captures-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }

        let fake = FakeEngine()
        var welcome = FakeEngine.makeWelcome()
        welcome.engine.engineName = "MacBook Pro"
        fake.welcome = welcome
        fake.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.AgentsList.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsList.self,
                                 result: .init(agents: AgentSettingsPageTests.catalogue))
            case RPCMethods.AgentsSettings.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsSettings.self,
                                 result: .init(settings: AgentSettingsPageTests.settings))
            case RPCMethods.AgentsStarting.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsStarting.self,
                                 result: .init(agent: "claude_code", projects: []))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        let manager = MacOpenPanels()
        manager.engineHost = EngineSessionHost { client }
        for _ in 0..<100 where manager.actions.sessionAgents.choices.count < 2 || manager.actions.sessionAgents.settings == nil
            || manager.actions.sessionAgents.starting.said == nil {
            try await Task.sleep(for: .milliseconds(50))
        }
        try #require(manager.actions.sessionAgents.choices.count > 1, "the in-memory engine's catalogue")
        // With icons of the Mac's palette, which draws initials for any other; the last one keeps them.
        let projects = zip(DemoContent.projects, [.leaf, .cube, .globe, .default] as [ProjectIcon]).map { project, icon in
            ProjectSummary(id: project.id, name: project.name, color: project.color, icon: icon.rawValue,
                           rootDirectory: project.rootDirectory, mainSessionId: project.mainSessionId)
        }
        manager.sidebar.projects = projects

        let pins = CertificateService(isolatedTrustedDevicesAt: folder.appendingPathComponent("pins.json"))
        let suite = "new-session-captures-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { UserDefaults().removePersistentDomain(forName: suite) }
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: folder.appendingPathComponent("remote_engines.json"),
                                                      defaults: defaults, tailcatCredentials: .inMemory()))
        let remote = UUID()
        registry.add(PairedMac(id: remote, name: "Servidor Linux", localHost: "servidor.local", remoteHost: nil,
                               port: 8765, deviceId: UUID(), addedAt: Date()))
        // A connected remote engine, a Linux machine with one project and Claude Code alone.
        let linux = UUID()
        let testing = UUID()
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: folder)
        try pins.addTrustedDevice(id: linux, name: "Servidor de casa", certificateDER: identity.certificateDER)
        registry.add(PairedMac(id: linux, name: "Servidor de casa", localHost: "casa.local", remoteHost: nil,
                               port: 8765, deviceId: UUID(), addedAt: Date()))
        let linuxEngine = FakeEngine()
        var linuxWelcome = FakeEngine.makeWelcome()
        linuxWelcome.engine.engineName = "Servidor de casa"
        linuxWelcome.engine.kind = .linux
        linuxEngine.welcome = linuxWelcome
        let project = KoeWire.Project(id: EngineID.wire(testing), rev: 1, name: "testing", color: "blue",
                                        icon: "folder.fill", rootDirectory: "/home/demo/Proyectos/testing")
        let claudeOnly = AgentSettingsPageTests.catalogue.filter { $0.id == "claude_code" }
        linuxEngine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: []))
            case RPCMethods.ProjectList.name:
                return RPCResult(id: rpc.id, RPCMethods.ProjectList.self, result: ProjectListResult(projects: [project]))
            case RPCMethods.AgentsList.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsList.self, result: .init(agents: claudeOnly))
            case RPCMethods.AgentsSettings.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsSettings.self,
                                 result: .init(settings: AgentSettingsPageTests.settings))
            case RPCMethods.AgentsStarting.name:
                return RPCResult(id: rpc.id, RPCMethods.AgentsStarting.self,
                                 result: .init(agent: "claude_code", projects: []))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        let device = identity.device
        let engines = MacEngines(appState: AppState(), registry: registry, pins: pins,
                                 client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test")) {
            .ready(device)
        }
        // «Servidor Linux» refuses the connection, as an engine that is off would.
        let offlineEngine = FakeEngine()
        offlineEngine.openError = .connectionFailed(posixCode: ECONNREFUSED, description: "refused")
        engines.adjustConfiguration = { configuration, mac in
            let fake = mac.id == linux ? linuxEngine : offlineEngine
            configuration.wrapTransport = { _ in fake.factory() }
        }
        engines.start()
        for _ in 0..<100 where engines.connection(for: linux)?.sessionAgents.choices.isEmpty != false
            || engines.connection(for: linux)?.sessionAgents.starting.said == nil
            || engines.remoteProjects(of: linux).isEmpty {
            try await Task.sleep(for: .milliseconds(50))
        }
        try #require(engines.remoteProjects(of: linux).count == 1, "the Linux engine's project")

        let recipes = DemoContent.Ids.recipesProject
        let forms: [(String, NewSessionView)] = [
            ("two-engines", NewSessionView(openPanels: manager, engines: engines, onShowAgents: {}) { _, _, _ in }),
            ("remote", NewSessionView(openPanels: manager, engines: engines, selectedEngine: linux,
                                      selectedProject: testing, onShowAgents: {}) { _, _, _ in }),
            ("remote-offline", NewSessionView(openPanels: manager, engines: engines, selectedEngine: remote,
                                              onShowAgents: {}) { _, _, _ in }),
            ("one-engine", NewSessionView(openPanels: manager, onShowAgents: {}) { _, _, _ in }),
            ("in-project", NewSessionView(openPanels: manager, projectId: recipes, onShowAgents: {}) { _, _, _ in }),
        ]
        for (appearance, suffix) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
            for (name, form) in forms {
                try capture(form, size: CGSize(width: 460, height: 440), name: "mac-new-session-\(name)-\(suffix)",
                            appearance: appearance)
            }
        }
        // The project's menu of «New session», as its rows: a menu cannot be opened off screen.
        func projectMenu(_ scheme: ColorScheme) -> some View {
            VStack(alignment: .leading, spacing: 10) {
                NewSessionView.projectItems(projects, pending: nil, in: scheme)
            }
            .padding(14)
            .background(RoundedRectangle(cornerRadius: 10).fill(.background))
            .padding()
        }
        // «New project» filled in, with its icon and with a picture; opened from «New session»; on
        // the Linux engine; and that engine's folders.
        func filled(picture: Bool = false) -> NewProjectForm {
            let form = NewProjectForm()
            DemoContent.fill(form, picture: picture)
            return form
        }
        func newProject(picture: Bool) -> NewProjectView {
            NewProjectView(openPanels: manager, form: filled(picture: picture), onShowAgents: {}) { _, _ in }
        }
        let browser = FolderBrowser(engine: { client }) { id in DemoContent.projects.first { $0.id == id }?.name }
        browser.showForScreenshots(DemoContent.folders, home: DemoContent.home)
        for (appearance, suffix) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
            try capture(newProject(picture: false), size: CGSize(width: 440, height: 700), name: "mac-new-project-\(suffix)",
                        appearance: appearance)
            try capture(newProject(picture: true), size: CGSize(width: 440, height: 700),
                        name: "mac-new-project-picture-\(suffix)", appearance: appearance)
            try capture(NewProjectView(openPanels: manager, form: filled(), onDraft: { _ in }) { _, _ in },
                        size: CGSize(width: 440, height: 740), name: "mac-new-project-from-session-\(suffix)",
                        appearance: appearance)
            try capture(NewProjectView(openPanels: manager, engines: engines, startEngine: linux,
                                       form: filled(), onShowAgents: {}) { _, _ in },
                        size: CGSize(width: 440, height: 760), name: "mac-new-project-remote-\(suffix)", appearance: appearance)
            try capture(projectMenu(suffix == "dark" ? .dark : .light), size: CGSize(width: 320, height: 300),
                        name: "mac-new-session-project-menu-\(suffix)", appearance: appearance)
            try capture(FolderBrowserSheet(browser: browser, onUse: { _ in }, onCancel: {}),
                        size: CGSize(width: 440, height: 480), name: "mac-new-project-folders-\(suffix)", appearance: appearance)
        }
        // «Project agent» of a project with its own agent and model. A menu cannot be opened off
        // screen: its rows, as the menu lists them.
        let ownAgent = ProjectSummary(id: recipes, name: DemoText.Names.recipes, color: "orange", icon: "fork.knife",
                                      agent: "claude_code")
        let agentMenu = VStack(alignment: .leading, spacing: 10) {
            Label(L10n.projectAgent, systemImage: "cpu")
            Divider()
            ProjectAgentMenuItems(project: ownAgent, openPanels: manager)
        }
        .padding(14)
        .background(RoundedRectangle(cornerRadius: 10).fill(.background))
        .padding()
        for (appearance, suffix) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
            try capture(agentMenu, size: CGSize(width: 320, height: 420), name: "mac-project-agent-\(suffix)",
                        appearance: appearance)
        }
        manager.engineHost?.stop()
        await engines.stop()
    }

    /// The table of a long plan's steps at each width it is laid out for, light and dark: folded,
    /// with the blocks of a step whose detail is open, whole, completed, and of a plan of Koe's.
    @Test func planTable() throws {
        func tree(_ moment: PlanLongFixture.Moment, owner: PlanOwnerKind = .user) throws -> PlanStepTree {
            var wire = PlanLongFixture.plan(moment)
            wire.run?.owner = owner
            return try #require(EnginePlanWire.plan(wire)).stepTree
        }
        let open = PlanLongFixture.id(33)
        let tables: [(String, PlanStepTree, String?)] = [
            ("running", try tree(.running), nil), ("open", try tree(.running), open),
            ("contract", try tree(.running), PlanLongFixture.id(PlanLongFixture.contractNumber)),
            ("koe", try tree(.running, owner: .koe), PlanLongFixture.id(PlanLongFixture.contractNumber)),
            ("completed", try tree(.completed), PlanLongFixture.id(PlanLongFixture.failedReviewNumber)),
        ]
        for (appearance, suffix) in Self.appearances {
            for (layout, width) in [("wide", 1100), ("medium", 700), ("narrow", 400)] as [(String, CGFloat)] {
                for (name, tree, selected) in tables {
                    let table = PlanStepTable(tree: tree, selected: selected, catalog: .init()) { _ in }
                        .padding(16)
                        .frame(width: width)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxHeight: .infinity, alignment: .top)
                    try capture(table, size: CGSize(width: width, height: 900), name: "mac-plan-table-\(layout)-\(name)-\(suffix)",
                                appearance: appearance)
                }
            }
        }
    }

    /// The whole window on a Plan tab with the long plan, light and dark: its tab with the number
    /// of what waits for the person, and the table in what the sidebar leaves.
    @Test func planLongWindow() async throws {
        try await captureWholeWindow(session: DemoContent.Ids.recipes, terminal: nil,
                                     captures: Self.appearances.map { WindowCapture($0.0, "mac-plan-long-window-\($0.1)") }) { rig in
            UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: Self.filterKey)
            rig.services.projectData.plans(for: DemoContent.Ids.recipesProject).showForDemo([PlanLongFixture.plan(.running)])
            Self.showPanels(Self.panels(.plan), of: DemoContent.Ids.recipes, in: rig)
        }
    }

    /// The long plan as the engine sends it, each step in full, at work and completed: what the
    /// iPhone's and the iPad's plan scene shows with `-KoeScreenshotPlansFile`.
    @Test func planLongFiles() throws {
        let folder = try #require(CaptureFolder.url)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        for moment in PlanLongFixture.Moment.allCases {
            var plan = PlanLongFixture.plan(moment)
            plan.steps = plan.steps?.map { PlanLongFixture.fullStep($0.number, at: moment) ?? $0 }
            try JSONEncoder().encode([plan]).write(to: folder.appendingPathComponent("plan-long-\(moment).json"))
        }
    }

    /// The whole Plan tab of a long plan, light and dark, on a wide window, beside a step's detail
    /// and on a narrow one: at work with a contract to approve, the same with one of its blocks
    /// unfolded, the same of Koe's on a computer that slept and goes on battery, completed (the
    /// person's, Koe's and with changes to review), and two plans to pick from. «More plan data»
    /// is drawn unfolded on its own, at both widths.
    @Test func planTabLong() throws {
        let unfoldKey = "KoeScreenshotPlanUnfold"
        defer { UserDefaults.standard.removeObject(forKey: unfoldKey) }
        func plan(_ moment: PlanLongFixture.Moment, owner: PlanOwnerKind = .user,
                  change: (inout KoeWire.Plan) -> Void = { _ in }) throws -> KoeCode.Plan {
            var wire = PlanLongFixture.plan(moment)
            wire.run?.owner = owner
            change(&wire)
            return try #require(EnginePlanWire.plan(wire))
        }
        let running = try plan(.running), completed = try plan(.completed)
        let short = try #require(EnginePlanWire.plan(PlanStepFixture.plan(.paused)))
        let tabs: [(String, [KoeCode.Plan])] = [
            ("running", [running]), ("unfolded", [running]), ("koe", [try plan(.running, owner: .koe) { $0.sleepMs = 42 * 60_000 }]), ("completed", [completed]),
            ("completed-koe", [try plan(.completed, owner: .koe)]),
            ("unreviewed", [try plan(.completed) { $0.unreviewed = true }]), ("two", [running, short]),
        ]
        for (appearance, suffix) in Self.appearances {
            for (layout, width) in [("wide", 1100), ("medium", 720), ("narrow", 400)] as [(String, CGFloat)] {
                for (name, plans) in tabs {
                    UserDefaults.standard.set(name == "unfolded" ? PlanLongFixture.id(33) : nil, forKey: unfoldKey)
                    let data = PlanBoardData(plans: plans, overlaps: { _ in [] }, isOnBattery: name == "koe")
                    let tab = Self.planBoard(data, .captures, selection: plans[0].id)
                    try capture(tab, size: CGSize(width: width, height: 900), name: "mac-plan-tab-\(layout)-\(name)-\(suffix)",
                                appearance: appearance)
                }
                let rows = PlanMoreDataView(rows: completed.moreData(), isNarrow: layout == "narrow", isUnfolded: true)
                    .padding(20)
                    .frame(maxHeight: .infinity, alignment: .top)
                try capture(rows, size: CGSize(width: width, height: 260), name: "mac-plan-data-\(layout)-\(suffix)", appearance: appearance)
            }
        }
    }

    /// The detail of a step of the long plan beside its steps, light and dark: the contract to
    /// approve, of the person's and of Koe's, and the review that did not pass, on a wide window
    /// and on one that leaves the table a phone's width. And each alone, as tall as it is, and with
    /// the field to ask for changes open.
    @Test func planStepPanel() async throws {
        func board(_ owner: PlanOwnerKind) throws -> PlanBoardData {
            var wire = PlanLongFixture.plan(.running)
            wire.run?.owner = owner
            return PlanBoardData(plans: [try #require(EnginePlanWire.plan(wire))], overlaps: { _ in [] }, stepDetail: { _, stepId in
                guard let step = wire.steps?.first(where: { $0.id == stepId }) else { throw CancellationError() }
                return PlanLongFixture.fullStep(step.number, at: .running) ?? step
            })
        }
        let mine = try board(.user), koes = try board(.koe)
        let openStepKey = "KoeScreenshotPlanStep"
        defer { UserDefaults.standard.removeObject(forKey: openStepKey) }
        let steps: [(String, PlanBoardData, Int64)] = [
            ("contract", mine, PlanLongFixture.contractNumber), ("contract-koe", koes, PlanLongFixture.contractNumber),
            ("review", mine, PlanLongFixture.failedReviewNumber), ("working", mine, 33), ("handoff", mine, 18), ("block", mine, 35),
        ]
        var writing = PlanStopForm()
        let waiting = try #require(mine.plans[0].stepTree.node(PlanLongFixture.id(PlanLongFixture.contractNumber))?.step.stop)
        writing.write(for: waiting, showing: PlanLongFixture.contract)
        writing.draft = "Que el criterio 2 también pruebe las tildes."
        for (appearance, suffix) in Self.appearances {
            for (name, data, number) in steps.prefix(3) {
                UserDefaults.standard.set(PlanLongFixture.id(number), forKey: openStepKey)
                for (layout, width) in [("", 1180), ("narrow-", 880)] as [(String, CGFloat)] {
                    try await capture(Self.planBoard(data, .captures), size: CGSize(width: width, height: 900),
                                      name: "mac-plan-panel-\(layout)\(name)-\(suffix)", appearance: appearance, settle: .seconds(2))
                }
            }
            UserDefaults.standard.removeObject(forKey: openStepKey)
            for (name, data, number) in steps {
                try capture(Self.planStep(PlanLongFixture.id(number), of: data.plans[0], data),
                            size: CGSize(width: 360, height: name == "review" ? 1240 : 860),
                            name: "mac-plan-step-long-\(name)-\(suffix)", appearance: appearance)
            }
            try capture(Self.planStep(PlanLongFixture.id(PlanLongFixture.contractNumber), of: mine.plans[0], mine, form: writing),
                        size: CGSize(width: 360, height: 860), name: "mac-plan-step-long-changes-\(suffix)", appearance: appearance)
        }
    }

    /// The Plan tab as the Mac mounts it, without its screen's header.
    private static func planBoard(_ data: PlanBoardData, _ actions: PlanBoardActions, selection: UUID? = nil) -> some View {
        PlanBoardView(data: data, actions: actions, selection: .constant(selection),
                      margins: EdgeInsets(top: 20, leading: 20, bottom: 20, trailing: 20)) { EmptyView() }
            // Its window is never the active one: without this its buttons are drawn grey.
            .environment(\.controlActiveState, .key)
    }

    /// The detail of a step, as its panel shows it.
    private static func planStep(_ id: String, of plan: KoeCode.Plan, _ data: PlanBoardData,
                                 form: PlanStopForm = PlanStopForm()) -> some View {
        PlanStepDetailView(plan: plan, stepId: id, data: data, actions: .captures, placement: .panel, form: .constant(form)) {}
            .environment(\.controlActiveState, .key)
    }

    /// The Plan tab of a plan that has no steps yet, as one just created: a plan of steps
    /// with none, light and dark.
    @Test func planEmpty() throws {
        var wire = PlanStepFixture.plan(.running)
        wire.status = .drafting
        wire.steps = nil
        wire.startedAt = nil
        wire.run = nil
        wire.spend = nil
        let plan = try #require(EnginePlanWire.plan(wire))
        let data = PlanBoardData(plans: [plan], overlaps: { _ in [] })
        for (appearance, suffix) in Self.appearances {
            let tab = Self.planBoard(data, .captures)
            try capture(tab, size: CGSize(width: 1100, height: 420), name: "mac-plan-empty-\(suffix)",
                        appearance: appearance)
        }
    }

    /// The Plan tab of a plan made of steps, light and dark, at the moments it must show: at
    /// work on parallel branches and paused there, stopped by a question, with a contract to
    /// approve, with a review stopped after its rounds, completed and reviewed, completed with
    /// a verdict whose contract changed since, and completed with changes no review covers,
    /// with the steps the tab names when asked to integrate it. And the detail of the stopped
    /// step for every cause the engine tells, and of a review with its verdict, valid and outdated.
    @Test func planSteps() throws {
        let tabs: [PlanStepFixture.Moment] = [.running, .paused, .question, .contract, .rounds, .reviewed, .outdated, .unreviewed]
        let details: [(PlanStepFixture.Moment, PlanStepFixture.Number)] = PlanStepFixture.Moment.stops.compactMap { moment in
            PlanStepFixture.stopped(at: moment).map { (moment, $0) }
        } + [(.reviewed, .review), (.outdated, .review), (.paused, .receipt)]
        for (appearance, suffix) in Self.appearances {
            for moment in tabs {
                let fixture = PlanStepCaptureFixture(moment)
                let tab = Self.planBoard(fixture.data, fixture.actions)
                try capture(tab, size: CGSize(width: 1100, height: 620), name: "mac-plan-tab-steps-\(moment)-\(suffix)",
                            appearance: appearance)
            }
            for (moment, number) in details {
                let fixture = PlanStepCaptureFixture(moment)
                let detail = Self.planStep(PlanStepFixture.id(number), of: fixture.plan, fixture.data)
                try capture(detail, size: CGSize(width: 360, height: 820), name: "mac-plan-step-\(moment)-\(suffix)",
                            appearance: appearance)
            }
            // A contract to approve before its step is read (or with a reading of the step as
            // it was), and after a reading that failed: no criteria, nothing to approve, and
            // the reading can be asked again.
            // The step left the plan with its detail open.
            let gone = PlanStepCaptureFixture(.running)
            try capture(Self.planStep("gone", of: gone.plan, gone.data), size: CGSize(width: 360, height: 400),
                        name: "mac-plan-step-gone-\(suffix)", appearance: appearance)
            for (reading, name) in [(PlanStepCaptureFixture.Reading.pending, "reading"), (.fails, "read-failed")] {
                let contract = PlanStepCaptureFixture(.contract, reading: reading)
                let detail = Self.planStep(PlanStepFixture.id(.contract), of: contract.plan, contract.data)
                try capture(detail, size: CGSize(width: 360, height: 560), name: "mac-plan-step-contract-\(name)-\(suffix)",
                            appearance: appearance)
            }
        }
    }

    /// A remote engine's session's Web tab, light and dark: a page of the engine's computer
    /// loaded through the loopback proxy (the bar shows the agent's `localhost`, with no «Open in
    /// browser»), a port the engine does not serve, and an engine that has to be updated. The
    /// proxy, the page's own store and its credential are the app's; only the tunnels end in an
    /// in-memory dev server instead of an engine.
    @Test func remoteWebTab() async throws {
        let suite = "remote-web-captures-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        let preview = MacRemotePreview(stores: MacRemotePreviewStores(defaults: defaults))
        let engineID = "6F1C2B9A-0D3E-8F5A-9B7C-1E2D3C4B5A69"
        let alias = LoopbackProxyRules.alias(engineID: engineID)
        let served: UInt16 = 5173, notServed: UInt16 = 8765
        // The same engine computer, once with tunnels and once as an engine to update.
        let current = UUID(), old = UUID()
        for (engine, offers) in [(current, true), (old, false)] {
            var context = HostDeviceContext()
            context.engineID = { engineID }
            context.tunnelsUsable = { true }
            context.offersLoopbackTunnel = { offers }
            context.openTunnel = { port in
                guard port == served else { throw EngineTunnelError.refused(status: 403) }
                return CaptureDevServer()
            }
            preview.follow(engine: engine, context: context, label: "capture")
        }
        var pages: [UUID: MacWebPage] = [:]
        preview.onRefusal = { id, refusal in pages[id]?.tunnelRefused(refusal) }
        func open(_ engine: UUID, port: UInt16) async throws -> MacWebPage {
            let opened = try #require(await preview.openPage(engine: engine, session: UUID()))
            let url = try #require(URL(string: "http://\(alias):\(port)/"))
            let page = MacWebPage(url: url, tunnel: MacWebPageTunnel(page: opened, preview: preview))
            pages[opened.id] = page
            return page
        }
        defer {
            for page in pages.values { page.tearDown() }
            preview.proxy.stop()
            defaults.removePersistentDomain(forName: suite)
        }

        let loaded = try await open(current, port: served)
        let refused = try await open(current, port: notServed)
        let outdated = try await open(old, port: served)
        try await waitFor("the page through the tunnel") {
            loaded.webView.title == CaptureDevServer.title && !loaded.isLoading
        }
        try await waitFor("the port the engine does not serve") { refused.previewError == .portNotServed(notServed) }
        try await waitFor("the engine to update") { outdated.previewError == .engineNeedsUpdate }
        #expect(loaded.isTunnelled && loaded.previewError == nil)
        #expect(loaded.shownURL.host() == "localhost")

        for (appearance, suffix) in Self.appearances {
            for (page, name) in [(loaded, "loaded"), (refused, "port-not-served"), (outdated, "update-engine")] {
                try await capture(MacWebPreviewView(page: page), size: CGSize(width: 960, height: 620),
                                  name: "mac-remote-web-\(name)-\(suffix)", appearance: appearance,
                                  webView: page.previewError == nil ? page.webView : nil)
            }
        }
        for page in pages.values { page.tearDown() }
        pages = [:]
        for engine in [current, old] { await preview.stores.removeAll(of: engine) }
    }

    /// The file explorer beside an open file, light and dark: the tree and Monaco as the Mac shows
    /// them, on a made-up folder; and beside a file outside it that the agent opened, also with a
    /// save of it refused.
    @Test func fileExplorer() async throws {
        let root = URL(fileURLWithPath: "/recetas", isDirectory: true)
        let files = [(root.appendingPathComponent(CaptureFiles.openFile), "files"), (CaptureFiles.outsideFile, "files-outside"),
                     (CaptureFiles.outsideFile, "files-save-refused")]
        for (appearance, suffix) in Self.appearances { for (file, name) in files {
            let sessionId = UUID()
            EditorStateRegistry.shared.setPendingOpen(sessionId: sessionId,
                                                      request: OpenFileRequest(sessionId: sessionId, fileURL: file))
            let source = CaptureFiles()
            let refused = name == "files-save-refused"
            if refused { source.writeOutcome = .failed(message: L10n.filesErrorOutside) }
            let explorer = FileExplorerView(sessionId: sessionId, workingDirectory: root, dataSource: source)
            // Monaco loads and draws its file a while after the view appears.
            try await capture(explorer, size: CGSize(width: 960, height: 620), name: "mac-\(name)-\(suffix)",
                              appearance: appearance, findWebView: { view in
                                  let webView = try #require(Self.webView(in: view))
                                  let lines = "typeof editor !== 'undefined' && editor ? editor.getModel().getLineCount() : 0"
                                  let deadline = Date().addingTimeInterval(30)
                                  while (try? await webView.evaluateJavaScript(lines) as? Int) ?? 0 < 2, Date() < deadline {
                                      try await Task.sleep(for: .milliseconds(100))
                                  }
                                  if refused {
                                      _ = try await webView.evaluateJavaScript("""
                                          editor.setPosition({lineNumber: 6, column: 1});
                                          editor.trigger('keyboard', 'type', {text: '- Lentejas'});
                                          save(); 0
                                          """)
                                      try await Task.sleep(for: .milliseconds(500))
                                  }
                                  // Monaco draws on animation frames, which a window off screen does not get.
                                  _ = try? await webView.evaluateJavaScript("editor.render(true); 0")
                                  try await Task.sleep(for: .milliseconds(500))
                                  return webView
                              })
        } }
    }

    /// The Git viewer when git cannot read the repository, and with a save of its editor that failed.
    @Test func gitFailures() async throws {
        let root = URL(fileURLWithPath: "/recetas", isDirectory: true)
        for (appearance, suffix) in Self.appearances { for refusesSave in [false, true] {
            let source = DiffSource()
            source.unstaged = ["menu.txt"]
            if refusesSave {
                source.saveFailure = L10n.engineDataWriteFailed(reason: "write /recetas/menu.txt: no space left on device")
            } else {
                source.readFailure = "git: fatal: index file corrupt"
            }
            try await capture(
                GitDiffSplitView(repositoryPath: root, dataSource: source, sessionId: UUID()),
                size: CGSize(width: 960, height: 620), name: "mac-git-\(refusesSave ? "save" : "read")-failed-\(suffix)",
                appearance: appearance, findWebView: { view in
                    guard refusesSave else {
                        try await Task.sleep(for: .seconds(1))
                        return nil
                    }
                    let deadline = Date().addingTimeInterval(30)
                    let hasText = "typeof diffEditor !== 'undefined' && diffEditor.getModifiedEditor().getValue() !== ''"
                    while (try? await Self.webView(in: view)?.evaluateJavaScript(hasText)) as? Bool != true, Date() < deadline {
                        try await Task.sleep(for: .milliseconds(100))
                    }
                    let webView = try #require(Self.webView(in: view))
                    _ = try await webView.evaluateJavaScript("""
                        diffEditor.getModifiedEditor().trigger('keyboard', 'type', {text: 'Lentejas '}); save(); 0
                        """)
                    try await Task.sleep(for: .seconds(1))
                    // Monaco draws on animation frames, which a window off screen does not get.
                    _ = try? await webView.evaluateJavaScript(
                        "diffEditor.getOriginalEditor().render(true); diffEditor.getModifiedEditor().render(true); 0")
                    try await Task.sleep(for: .milliseconds(500))
                    return webView
                })
        } }
    }

    /// The two questions of the file explorer over its window: a save over the agent's changes, and
    /// a tab closed with unsaved text.
    @Test func fileQuestions() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let root = URL(fileURLWithPath: "/recetas", isDirectory: true)
        let file = root.appendingPathComponent(CaptureFiles.openFile)
        for (appearance, suffix) in Self.appearances { for name in ["conflict", "close"] {
            let sessionId = UUID()
            EditorStateRegistry.shared.setPendingOpen(sessionId: sessionId,
                                                      request: OpenFileRequest(sessionId: sessionId, fileURL: file))
            let source = CaptureFiles()
            source.writeOutcome = .changed
            let explorer = FileExplorerView(sessionId: sessionId, workingDirectory: root, dataSource: source)
            let window = Rig.layOutWindow(explorer, size: CGSize(width: 960, height: 620), appearance: appearance)
            defer { window.orderOut(nil); window.contentViewController = nil }
            window.title = "Recetas"
            window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
            window.makeKeyAndOrderFront(nil)
            NSApp.activate()
            let content = try #require(window.contentView)
            func waitFor(_ what: Comment, _ condition: () async -> Bool) async throws {
                let deadline = Date().addingTimeInterval(30)
                while await !condition(), Date() < deadline { try await Task.sleep(for: .milliseconds(100)) }
                #expect(await condition(), what)
            }
            try await waitFor("the editor") { Self.webView(in: content) != nil }
            let webView = try #require(Self.webView(in: content))
            try await waitFor("its text") {
                (try? await webView.evaluateJavaScript(
                    "typeof editor !== 'undefined' && editor ? editor.getModel().getLineCount() : 0") as? Int) ?? 0 > 1
            }
            _ = try await webView.evaluateJavaScript("""
                editor.setPosition({lineNumber: 2, column: 1});
                editor.trigger('keyboard', 'type', {text: '    let season = Season.winter\\n'}); 0
                """)
            try await Task.sleep(for: .milliseconds(500))
            if name == "conflict" {
                _ = try await webView.evaluateJavaScript(
                    "save(); 0")
            } else {
                AccessibilityProbe.setAssistiveAppAttached(true)
                let close = AccessibilityProbe.element(named: L10n.close, in: content)
                _ = try #require(close).accessibilityPerformPress?()
                AccessibilityProbe.setAssistiveAppAttached(false)
            }
            try await waitFor("the question") { window.attachedSheet != nil }
            _ = try? await webView.evaluateJavaScript("editor.render(true); 0")
            try await Task.sleep(for: .seconds(1))
            let question = try #require(window.attachedSheet)
            defer { window.endSheet(question) }
            for _ in 0..<100 where !(NSApp.isActive && question.isKeyWindow) {
                NSApp.activate()
                question.makeKey()
                try await Task.sleep(for: .milliseconds(100))
            }
            try #require(NSApp.isActive && question.isKeyWindow)
            let rep = try #require(Self.composited(window, position: false))
            try Self.draw(alert: question, at: question.frame.offsetBy(dx: -window.frame.minX, dy: -window.frame.minY), in: rep)
            let png = try #require(rep.representation(using: .png, properties: [:]))
            let folder = try #require(CaptureFolder.url)
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            try png.write(to: folder.appendingPathComponent("mac-files-question-\(name)-\(suffix).png"))
        } }
    }

    /// The question before quitting with unsaved files.
    @Test func quitQuestion() async throws {
        let policy = NSApp.activationPolicy()
        NSApp.setActivationPolicy(.regular)
        defer { NSApp.setActivationPolicy(policy) }
        let state = AppState()
        for (name, files) in [("Recetas", ["menu.md", "lista de la compra.md"]), ("Web", ["index.html"])] {
            var session = SessionSnapshot(id: UUID())
            session.name = name
            state.upsertSession(session)
            for file in files {
                let edits = EditorStateRegistry.shared.edits(for: session.id)
                edits.edit(edits.mount(URL(fileURLWithPath: "/\(name)/\(file)"), text: "", version: nil), text: "mío")
            }
        }
        for (appearance, suffix) in Self.appearances {
            let alert = try #require(UnsavedFilesQuestion.alert(for: state))
            alert.window.appearance = NSAppearance(named: appearance)
            alert.layout()
            alert.window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
            alert.window.makeKeyAndOrderFront(nil)
            defer { alert.window.orderOut(nil) }
            for _ in 0..<30 where !(NSApp.isActive && alert.window.isKeyWindow) {
                NSApp.activate()
                alert.window.makeKey()
                try await Task.sleep(for: .milliseconds(100))
            }
            // Another app may hold the foreground: the default button is then drawn without its colour.
            print("Quit capture: active \(NSApp.isActive), key \(alert.window.isKeyWindow)")
            let size = alert.window.frame.size
            let rep = try #require(NSBitmapImageRep(
                bitmapDataPlanes: nil, pixelsWide: Int(size.width) * 2, pixelsHigh: Int(size.height) * 2, bitsPerSample: 8,
                samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
            rep.size = size
            try Self.draw(alert: alert.window, at: CGRect(origin: .zero, size: size), in: rep)
            let png = try #require(rep.representation(using: .png, properties: [:]))
            let folder = try #require(CaptureFolder.url)
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            try png.write(to: folder.appendingPathComponent("mac-quit-unsaved-\(suffix).png"))
        }
    }

    /// Draws an alert's window in `place` of `rep`. The window server does not hand over an alert's
    /// panel: it draws itself, without its glass, so a plain background takes its place.
    private static func draw(alert window: NSWindow, at place: CGRect, in rep: NSBitmapImageRep) throws {
        let panel = try #require(window.contentView?.superview)
        let front = try #require(panel.bitmapImageRepForCachingDisplay(in: panel.bounds))
        panel.cacheDisplay(in: panel.bounds, to: front)
        let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
        NSGraphicsContext.saveGraphicsState()
        defer { NSGraphicsContext.restoreGraphicsState() }
        NSGraphicsContext.current = context
        window.effectiveAppearance.performAsCurrentDrawingAppearance {
            NSColor.windowBackgroundColor.setFill()
            NSBezierPath(roundedRect: place, xRadius: 26, yRadius: 26).fill()
        }
        front.draw(in: place, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: false, hints: nil)
    }

    /// A remote engine's four-page PDF in its tab (thumbnails, page, zoom and search), the same
    /// PDF after a search, and a large video downloading with its progress and «Cancel», light
    /// and dark, on the same made-up folder.
    @Test func filePreview() async throws {
        let root = URL(fileURLWithPath: "/recetas", isDirectory: true)
        for (appearance, suffix) in Self.appearances {
            for (file, name, settle, search) in [(FilePreviewSamples.pdfName, "preview", 3.0, nil),
                                                 (FilePreviewSamples.pdfName, "preview-search", 3.0, "aceite"),
                                                 (FilePreviewSamples.videoName, "download", 2.0, nil)] {
                let sessionId = UUID()
                EditorStateRegistry.shared.setPendingOpen(
                    sessionId: sessionId,
                    request: OpenFileRequest(sessionId: sessionId, fileURL: root.appendingPathComponent(file)))
                // A remote engine's session: the bytes come by ranges into a copy.
                let explorer = FileExplorerView(sessionId: sessionId, workingDirectory: root, dataSource: CaptureFiles())
                    .environment(\.projectPathsAreLocal, false)
                try await capture(explorer, size: CGSize(width: 960, height: 620), name: "mac-files-\(name)-\(suffix)",
                                  appearance: appearance, settle: .seconds(settle), prepare: { view in
                                      guard let search else { return }
                                      try await Self.searchPDF(search, in: view)
                                  }, overlay: Self.pdfRendering)
            }
        }
    }

    /// Types `text` in the PDF bar's search field and presses Return, as the user would, and
    /// checks that every match is highlighted and one, the first, in the current match's colour.
    private static func searchPDF(_ text: String, in view: NSView) async throws {
        let field = try #require(searchField(in: view), "the PDF's search field")
        let window = try #require(view.window)
        #expect(window.makeFirstResponder(field))
        let editor = try #require(field.currentEditor() as? NSTextView)
        editor.insertText(text, replacementRange: editor.selectedRange())
        editor.insertNewline(nil)
        try await Task.sleep(for: .milliseconds(200))
        let pdfView = try #require(pdfContainer(in: view)?.pdfView)
        let highlighted = pdfView.highlightedSelections ?? []
        #expect(!highlighted.isEmpty)
        #expect(highlighted.allSatisfy { $0.string?.lowercased() == text.lowercased() })
        #expect(highlighted.filter { $0.color == PDFPreviewModel.currentHighlight }.count == 1)
    }

    /// PDFKit draws the pages in tiles that caching the window leaves out: the `PDFView`'s own
    /// drawing of what it shows, as a PDF, is laid over its place instead. That drawing has no
    /// search highlights; `searchPDF` checks them.
    private static func pdfRendering(in view: NSView) -> (NSImage, NSRect)? {
        guard let pdfView = pdfContainer(in: view)?.pdfView,
              let image = NSImage(data: pdfView.dataWithPDF(inside: pdfView.bounds)) else { return nil }
        return (image, pdfView.convert(pdfView.bounds, to: nil))
    }

    private static func pdfContainer(in view: NSView) -> PDFPreviewContainer? {
        if let c = view as? PDFPreviewContainer { return c }
        return view.subviews.lazy.compactMap { pdfContainer(in: $0) }.first
    }

    private static func searchField(in view: NSView) -> NSTextField? {
        if let field = view as? NSTextField, field.placeholderString == L10n.filesPdfSearch { return field }
        return view.subviews.lazy.compactMap { searchField(in: $0) }.first
    }

    private static func webView(in view: NSView) -> WKWebView? {
        if let webView = view as? WKWebView { return webView }
        return view.subviews.lazy.compactMap { webView(in: $0) }.first
    }

    private func waitFor(_ what: String, seconds: Double = 20, _ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(seconds)
        while !condition() {
            guard Date() < deadline else {
                Issue.record("timed out waiting for \(what)")
                throw CancellationError()
            }
            try await Task.sleep(for: .milliseconds(50))
        }
    }

    private func withCleanStore(_ body: () throws -> Void) throws {
        let restore = Rig.cleanStore()
        defer { restore() }
        try body()
    }

    /// `withCleanStore`, for a test that waits for the engine meanwhile.
    private func withCleanStore(_ body: () async throws -> Void) async throws {
        let restore = Rig.cleanStore()
        defer { restore() }
        try await body()
    }

    /// A frame of the app that sizes the agent's terminal: its subscribe, a resize or taking the size.
    private static func sizesAgentTerminal(_ frame: Frame) -> Bool {
        guard case .rpc(let rpc) = frame.message else { return false }
        return [RPCMethods.TerminalSubscribe.name, RPCMethods.TerminalResize.name, RPCMethods.TerminalDrive.name]
            .contains(rpc.method)
    }

    /// The columns and rows `sizesAgentTerminal`'s frame asks for.
    private static func size(of frame: Frame) -> (Int, Int)? {
        guard case .rpc(let rpc) = frame.message else { return nil }
        if let params = try? rpc.params(RPCMethods.TerminalResize.self) { return (Int(params.cols), Int(params.rows)) }
        guard let params = try? rpc.params(RPCMethods.TerminalSubscribe.self), let cols = params.cols,
              let rows = params.rows else { return nil }
        return (Int(cols), Int(rows))
    }

    /// Draws the view, dark unless told otherwise, in an off-screen window and saves it as PNG.
    /// `scale`: the PNG's pixels per point; nil is the window's.
    private func capture<V: View>(_ view: V, size: CGSize, name: String,
                                  appearance: NSAppearance.Name = .darkAqua, scale: Int? = nil) throws {
        let folder = try #require(CaptureFolder.url)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let hosting = NSHostingView(rootView: view
            .frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor)))
        hosting.frame = CGRect(origin: .zero, size: size)
        hosting.appearance = NSAppearance(named: appearance)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.appearance = NSAppearance(named: appearance)
        window.backgroundColor = .windowBackgroundColor
        window.contentView = hosting
        // Lists fill their rows and observation settles over a few run-loop turns.
        for _ in 0..<10 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            hosting.layoutSubtreeIfNeeded()
        }
        let rep = try #require(scale.map { scale in
            NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(size.width) * scale, pixelsHigh: Int(size.height) * scale,
                             bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                             colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)
        } ?? hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
        rep.size = size
        hosting.cacheDisplay(in: hosting.bounds, to: rep)
        let png = try #require(rep.representation(using: .png, properties: [:]))
        try png.write(to: folder.appendingPathComponent("\(name).png"))
        window.contentView = nil
    }

    /// `capture`, for the app's whole window: a titled window with the app's style, whose
    /// SwiftUI toolbar and title go to the window's bar, drawn with that bar (the frame view)
    /// off screen.
    private func captureWindow<V: View>(_ view: V, size: CGSize, name: String,
                                        appearance: NSAppearance.Name, onScreen: ((NSWindow) -> Void)? = nil) throws {
        let folder = try #require(CaptureFolder.url)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let window = Rig.layOutWindow(view, size: size, appearance: appearance)
        if !CaptureFolder.onScreen, ProcessInfo.processInfo.environment["KOECODE_CAPTURE_TOOLBAR_DUMP"] == "1" {
            dumpBar(of: window)
        }
        let png: Data
        if CaptureFolder.onScreen {
            png = try screenCapture(of: window, size: size, name: name, onScreen: onScreen)
        } else {
            let frameView = try #require(window.contentView?.superview)
            let rep: NSBitmapImageRep
            if let composited = Self.composited(window) {
                rep = composited
            } else {
                rep = try #require(frameView.bitmapImageRepForCachingDisplay(in: frameView.bounds))
                frameView.cacheDisplay(in: frameView.bounds, to: rep)
                if let webView = Self.webView(in: frameView), !webView.visibleRect.isEmpty {
                    try Self.draw(webView, over: rep)
                }
            }
            png = try #require(rep.representation(using: .png, properties: [:]))
        }
        try png.write(to: folder.appendingPathComponent("\(name).png"))
        window.orderOut(nil)
        window.contentViewController = nil
    }

    /// The window as the window server composes it, placed beyond every screen and never active or
    /// key, so nobody sees it. Caching the views instead leaves the glass without its backdrop: its
    /// symbols come out white and its texts black, whatever the appearance, and the islands cannot
    /// be read. A process may read its own windows with no permission, which only the old call
    /// does (ScreenCaptureKit asks for it always); nil when it is not there.
    static func composited(_ window: NSWindow, position: Bool = true, above: Bool = false) -> NSBitmapImageRep? {
        typealias CreateImage = @convention(c) (CGRect, UInt32, UInt32, UInt32) -> Unmanaged<CGImage>?
        guard let symbol = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "CGWindowListCreateImage") else { return nil }
        let createImage = unsafeBitCast(symbol, to: CreateImage.self)
        let beyond = (NSScreen.screens.map(\.frame.maxX).max() ?? 0) + 2000
        if position {
            let top = (NSScreen.screens.map(\.frame.maxY).max() ?? 0) + 2000
            window.setFrameOrigin(above ? CGPoint(x: 0, y: top) : CGPoint(x: beyond, y: 0))
            window.orderBack(nil)
        }
        for _ in 0..<20 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            window.contentView?.layoutSubtreeIfNeeded()
        }
        // This window alone, without its shadow, at its best resolution.
        let image = createImage(.null, CGWindowListOption.optionIncludingWindow.rawValue, CGWindowID(window.windowNumber),
                                CGWindowImageOption([.boundsIgnoreFraming, .bestResolution]).rawValue)?.takeRetainedValue()
        return image.map { image in
            let rep = NSBitmapImageRep(cgImage: image)
            rep.size = window.frame.size
            return rep
        }
    }

    /// A web view draws out of process, so caching the window leaves it blank: its own snapshot
    /// is laid over its place.
    private static func draw(_ webView: WKWebView, over rep: NSBitmapImageRep) throws {
        var snapshot: Result<NSImage, Error>?
        webView.takeSnapshot(with: nil) { image, error in
            snapshot = image.map { .success($0) } ?? .failure(error ?? CocoaError(.featureUnsupported))
        }
        let deadline = Date().addingTimeInterval(10)
        while snapshot == nil, Date() < deadline { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
        let page = try #require(snapshot).get()
        let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
        NSGraphicsContext.saveGraphicsState()
        defer { NSGraphicsContext.restoreGraphicsState() }
        NSGraphicsContext.current = context
        // Window coordinates: bottom-left origin, as the bitmap's context.
        page.draw(in: webView.convert(webView.bounds, to: nil))
    }

    /// The window as the screen shows it: in front, of the active app (coloured traffic lights),
    /// its glass over the desktop. Drawn off screen the glass has nothing behind it and its
    /// labels came out dark. Taken with ScreenCaptureKit, without the shadow.
    private func screenCapture(of window: NSWindow, size: CGSize, name: String,
                               onScreen: ((NSWindow) -> Void)? = nil) throws -> Data {
        NSApp.setActivationPolicy(.regular)
        window.makeKeyAndOrderFront(nil)
        // Its whole size, centred under the menu bar: shown, AppKit fits it to the space the Dock
        // leaves, which may not have caught up with a Dock that hides.
        if let screen = window.screen ?? NSScreen.main {
            let top = screen.visibleFrame.maxY
            let y = max(screen.frame.minY, min(top - size.height, screen.frame.midY - size.height / 2))
            window.setFrame(CGRect(x: screen.frame.midX - size.width / 2, y: y, width: size.width, height: size.height),
                            display: true)
        }
        // In front: macOS does not let an app the test runner launched bring itself forward, so it
        // asks to be opened again from outside, by LaunchServices (scripts/capture-mac-window-vm.sh
        // sees the request in the capture folder and runs `open` on the test host).
        RunLoop.main.run(until: Date().addingTimeInterval(0.5))
        let request = CaptureFolder.url?.appendingPathComponent(".activate-\(name)")
        if let request { FileManager.default.createFile(atPath: request.path, contents: nil) }
        defer { if let request { try? FileManager.default.removeItem(at: request) } }
        // With a sheet over it (an escalation's detail), the sheet is the key window.
        func isKey() -> Bool { window.isKeyWindow || window.attachedSheet?.isKeyWindow == true }
        let activeBy = Date().addingTimeInterval(15)
        while !(NSApp.isActive && isKey()), Date() < activeBy {
            if NSApp.isActive { window.makeKeyAndOrderFront(nil) }
            Self.runWithEvents(for: 0.25)
        }
        print("ViewCaptureTests: window on screen, app active \(NSApp.isActive), key \(isKey()),",
              "frontmost \(NSWorkspace.shared.frontmostApplication?.bundleIdentifier ?? "none"), frame \(window.frame)")
        // Key, the window would draw the keyboard's focus ring on its first control (the Agent
        // tab's icon in the rail): no control has the focus, as before anyone uses it.
        window.makeFirstResponder(nil)
        window.attachedSheet?.makeFirstResponder(nil)
        onScreen?(window)
        Self.runWithEvents(for: 1.5)
        print("ViewCaptureTests: first responder \(window.firstResponder.map { "\(type(of: $0))" } ?? "none"),",
              "sheet \(window.attachedSheet.map { "\($0.frame)" } ?? "none")")
        if ProcessInfo.processInfo.environment["KOECODE_CAPTURE_TOOLBAR_DUMP"] == "1" { dumpBar(of: window) }

        // The window alone, or with its sheet or its child windows (a popover of its own): then the
        // screen's part the window covers, with only those windows on it.
        let windowID = CGWindowID(window.windowNumber)
        let overIDs = ([window.attachedSheet].compactMap { $0 } + (window.childWindows ?? []))
            .filter(\.isVisible).map { CGWindowID($0.windowNumber) }
        let scale = window.backingScaleFactor
        var result: Result<CGImage, Error>?
        SCShareableContent.getExcludingDesktopWindows(false, onScreenWindowsOnly: true) { content, error in
            guard let content, let shown = content.windows.first(where: { $0.windowID == windowID }) else {
                result = .failure(error ?? CocoaError(.featureUnsupported))
                return
            }
            let configuration = SCStreamConfiguration()
            configuration.width = Int(shown.frame.width * scale)
            configuration.height = Int(shown.frame.height * scale)
            configuration.showsCursor = false
            configuration.captureResolution = .best
            var filter = SCContentFilter(desktopIndependentWindow: shown)
            let over = content.windows.filter { overIDs.contains($0.windowID) }
            if !over.isEmpty, let display = content.displays.first(where: { $0.frame.contains(shown.frame) }) {
                filter = SCContentFilter(display: display, including: [shown] + over)
                configuration.sourceRect = shown.frame.offsetBy(dx: -display.frame.minX, dy: -display.frame.minY)
                configuration.backgroundColor = .clear
            }
            SCScreenshotManager.captureImage(contentFilter: filter, configuration: configuration) { image, error in
                result = image.map { .success($0) } ?? .failure(error ?? CocoaError(.featureUnsupported))
            }
        }
        let deadline = Date().addingTimeInterval(20)
        while result == nil, Date() < deadline { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
        let image = try #require(result).get()
        NSApp.setActivationPolicy(.accessory)
        return try #require(NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:]))
    }

    /// The main thread for a while, AppKit's events included: the app's activation arrives as
    /// one, and a nested `RunLoop.run` leaves them in the queue.
    private static func runWithEvents(for seconds: TimeInterval) {
        let until = Date().addingTimeInterval(seconds)
        while Date() < until {
            if let event = NSApp.nextEvent(matching: .any, until: min(until, Date().addingTimeInterval(0.05)),
                                           inMode: .default, dequeue: true) {
                NSApp.sendEvent(event)
            }
        }
    }

    /// What the window's bar holds, for the test's log: its toolbar items and every view of the
    /// bar (its top 52 points), with their frames in the window, from the left.
    private func dumpBar(of window: NSWindow) {
        print("ViewCaptureTests: title \"\(window.title)\", titleVisibility \(window.titleVisibility.rawValue)")
        let visible = Set((window.toolbar?.visibleItems ?? []).map(ObjectIdentifier.init))
        for item in window.toolbar?.items ?? [] where !visible.contains(ObjectIdentifier(item)) {
            print("ViewCaptureTests: toolbar item clipped \(item.itemIdentifier.rawValue) \(type(of: item)) label \"\(item.label)\"")
        }
        for item in window.toolbar?.items ?? [] {
            let frame = item.view.map { $0.convert($0.bounds, to: nil) }
            print("ViewCaptureTests: toolbar item \(item.itemIdentifier.rawValue) \(type(of: item)) view \(frame.map { "\($0)" } ?? "none")")
        }
        guard let root = window.contentView?.superview else { return }
        let barBottom = window.frame.height - 52
        func walk(_ view: NSView, depth: Int) {
            let frame = view.convert(view.bounds, to: nil)
            guard frame.maxY > barBottom, depth < 40 else { return }
            if frame.width < window.frame.width - 1 {
                print("ViewCaptureTests: bar view \(String(repeating: " ", count: depth))\(type(of: view)) \(frame) hidden \(view.isHiddenOrHasHiddenAncestor) alpha \(view.alphaValue)")
            }
            for subview in view.subviews { walk(subview, depth: depth + 1) }
        }
        walk(root, depth: 0)
    }

    /// `capture`, for a view that holds a `WKWebView`: the web view draws out of process, so
    /// caching the window leaves it blank, and its own snapshot is laid over its place.
    private func capture<V: View>(_ view: V, size: CGSize, name: String, appearance: NSAppearance.Name,
                                  webView: WKWebView?) async throws {
        guard let webView else { return try capture(view, size: size, name: name, appearance: appearance) }
        try await capture(view, size: size, name: name, appearance: appearance, findWebView: { _ in webView })
    }

    /// `capture`, for a view that loads its content in tasks (a download, a PDF): the window
    /// stays up for `settle` while they run, as a nested run loop would not let them. `prepare`
    /// acts on the settled view, which settles again before the capture; `overlay` draws over
    /// the capture what caching the window leaves out.
    private func capture<V: View>(_ view: V, size: CGSize, name: String, appearance: NSAppearance.Name,
                                  settle: Duration, active: Bool = false, captureSheet: Bool = false,
                                  prepare: (NSView) async throws -> Void = { _ in },
                                  overlay: (NSView) async throws -> (NSImage, NSRect)? = { _ in nil }) async throws {
        let folder = try #require(CaptureFolder.url)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let hosting = NSHostingView(rootView: view
            .frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor)))
        hosting.frame = CGRect(origin: .zero, size: size)
        hosting.appearance = NSAppearance(named: appearance)
        let window = NSWindow(contentRect: hosting.frame, styleMask: active ? [.titled] : [.borderless], backing: .buffered, defer: false)
        window.appearance = NSAppearance(named: appearance)
        window.backgroundColor = .windowBackgroundColor
        window.contentView = hosting
        defer { window.orderOut(nil); window.contentView = nil }
        if active {
            window.makeKeyAndOrderFront(nil)
            NSApp.activate()
            for _ in 0..<60 where !NSApp.isActive || !(window.attachedSheet ?? window).isKeyWindow {
                try await Task.sleep(for: .milliseconds(100))
                if NSApp.isActive { window.makeKeyAndOrderFront(nil) }
            }
            window.makeFirstResponder(nil)
            print("Settings capture: active \(NSApp.isActive), key \(window.isKeyWindow)")
        }
        func settleFor(_ duration: Duration) async throws {
            let deadline = ContinuousClock.now + duration
            while ContinuousClock.now < deadline {
                try await Task.sleep(for: .milliseconds(50))
                hosting.layoutSubtreeIfNeeded()
            }
        }
        try await settleFor(settle)
        try await prepare(hosting)
        try await settleFor(.seconds(1))
        // The confirmation is its own key window. Capture its actual content, never the desktop.
        let target = captureSheet ? try #require(window.attachedSheet) : window
        defer { if captureSheet { window.endSheet(target) } }
        if active && FileManager.default.fileExists(atPath: folder.appendingPathComponent(".agent-host").path) {
            try #require(NSApp.isActive && target.isKeyWindow)
        }
        let content = try #require(target.contentView)
        let rep = try #require(content.bitmapImageRepForCachingDisplay(in: content.bounds))
        content.cacheDisplay(in: content.bounds, to: rep)
        if let (image, rect) = try await overlay(hosting) {
            let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
            NSGraphicsContext.saveGraphicsState()
            NSGraphicsContext.current = context
            // Window coordinates: bottom-left origin, as the bitmap's context.
            image.draw(in: rect)
            NSGraphicsContext.restoreGraphicsState()
        }
        let png = try #require(rep.representation(using: .png, properties: [:]))
        try png.write(to: folder.appendingPathComponent("\(name).png"))
    }

    /// `capture`, for a view whose `WKWebView`, if it has one, is found in the window once it is laid out.
    private func capture<V: View>(_ view: V, size: CGSize, name: String, appearance: NSAppearance.Name,
                                  findWebView: (NSView) async throws -> WKWebView?) async throws {
        let folder = try #require(CaptureFolder.url)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let hosting = NSHostingView(rootView: view
            .frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor)))
        hosting.frame = CGRect(origin: .zero, size: size)
        hosting.appearance = NSAppearance(named: appearance)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.appearance = NSAppearance(named: appearance)
        window.backgroundColor = .windowBackgroundColor
        window.contentView = hosting
        defer { window.contentView = nil }
        for _ in 0..<10 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            hosting.layoutSubtreeIfNeeded()
        }
        // The page's `prefers-color-scheme` follows the appearance it is now shown in.
        try await Task.sleep(for: .milliseconds(500))
        let webView = try await findWebView(hosting)
        let page = try await webView?.takeSnapshot(configuration: nil)
        let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
        hosting.cacheDisplay(in: hosting.bounds, to: rep)
        if let webView, let page {
            let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
            NSGraphicsContext.saveGraphicsState()
            NSGraphicsContext.current = context
            // Window coordinates: bottom-left origin, as the bitmap's context; the hosting view fills the window.
            page.draw(in: webView.convert(webView.bounds, to: nil))
            NSGraphicsContext.restoreGraphicsState()
        }
        let png = try #require(rep.representation(using: .png, properties: [:]))
        try png.write(to: folder.appendingPathComponent("\(name).png"))
    }
}

/// A made-up project folder for the explorer's capture: two folders and a source file longer than
/// the view.
private final class CaptureFiles: FileExplorerDataSource {
    static let openFile = "RecipeStore.swift"
    static let outsideFile = URL(fileURLWithPath: "/Documentos/menu-de-invierno.md")
    var writeOutcome = FileWriteOutcome.saved()

    func children(of directory: URL, depth: Int) async -> [FileExplorerNode] {
        guard depth == 0 else { return [] }
        let folders = ["Sources", "Tests"].map {
            FileExplorerNode(url: directory.appendingPathComponent($0, isDirectory: true), isDirectory: true, depth: depth)
        }
        let files = ["Package.swift", FilePreviewSamples.videoName, "README.md", FilePreviewSamples.pdfName, Self.openFile]
            .map { FileExplorerNode(url: directory.appendingPathComponent($0), isDirectory: false, depth: depth) }
        return folders + files
    }

    func readRange(at url: URL, offset: Int64, length: Int64) async -> FileRangeOutcome {
        await FilePreviewSamples.readRange(at: url, offset: offset, length: length)
    }

    func readFile(at url: URL) async -> FileReadOutcome {
        guard !url.hasDirectoryPath else { return .directory }
        if let sample = FilePreviewSamples.readFile(at: url) { return sample }
        if url == Self.outsideFile { return .text("# Menú de invierno\n\n- Cocido\n- Fabada\n- Sopa de ajo\n") }
        guard url.lastPathComponent == Self.openFile else { return .text("") }
        let lines = (0..<60).map { "    func step\($0)() -> Int { \($0) }" }
        return .text((["struct RecipeStore {"] + lines + ["}"]).joined(separator: "\n"))
    }

    func writeFile(at url: URL, content: String, replacing version: String?) async -> FileWriteOutcome { writeOutcome }

    func gitStatus(workingDirectory: URL, invalidate: Bool) async -> [URL: KoeCode.GitFileStatus]? { [:] }

    func watchChanges(workingDirectory: URL, onChange: @escaping @MainActor ([URL]) -> Void) -> FileExplorerWatchToken? {
        nil
    }
}

/// A dev server of the engine's computer, as the far end of one tunnel: it reads one request and
/// answers it with a made-up page (any other path, such as the favicon, is not found), then ends.
private final class CaptureDevServer: EngineBridgeStream, @unchecked Sendable {
    static let title = "Recetas"

    private let lock = NSLock()
    private var request = Data()
    /// Nil until the request's head arrived; then what is left of the answer.
    private var answer: Data?
    private var closed = false
    private var waiting: CheckedContinuation<Data, Never>?
    private var waitingMaximum = 0

    func read(maximumBytes: Int) async throws -> Data {
        await withCheckedContinuation { continuation in
            let ready = lock.withLock { () -> Data? in
                if closed { return Data() }
                guard var answer else {
                    waiting = continuation
                    waitingMaximum = maximumBytes
                    return nil
                }
                let chunk = Data(answer.prefix(maximumBytes))
                answer.removeFirst(chunk.count)
                self.answer = answer
                return chunk
            }
            if let ready { continuation.resume(returning: ready) }
        }
    }

    func write(_ data: Data) async throws {
        let (waiter, chunk) = lock.withLock { () -> (CheckedContinuation<Data, Never>?, Data) in
            request.append(data)
            guard answer == nil, let end = request.range(of: Data("\r\n\r\n".utf8)) else { return (nil, Data()) }
            let line = String(decoding: request[..<end.lowerBound], as: UTF8.self).split(separator: "\r\n").first ?? ""
            var full = Self.response(for: line.split(separator: " ").dropFirst().first.map(String.init) ?? "/")
            guard let waiter = waiting else {
                answer = full
                return (nil, Data())
            }
            waiting = nil
            let chunk = Data(full.prefix(waitingMaximum))
            full.removeFirst(chunk.count)
            answer = full
            return (waiter, chunk)
        }
        waiter?.resume(returning: chunk)
    }

    func close() async {
        let waiter = lock.withLock { () -> CheckedContinuation<Data, Never>? in
            closed = true
            defer { waiting = nil }
            return waiting
        }
        waiter?.resume(returning: Data())
    }

    private static func response(for path: String) -> Data {
        let (status, body) = path == "/" ? ("200 OK", page) : ("404 Not Found", "")
        let head = "HTTP/1.1 \(status)\r\nContent-Type: text/html; charset=utf-8\r\n"
            + "Content-Length: \(Data(body.utf8).count)\r\nConnection: close\r\n\r\n"
        return Data((head + body).utf8)
    }

    fileprivate static let page = """
        <!doctype html><html lang="es"><head><meta charset="utf-8"><title>\(title)</title>
        <meta name="color-scheme" content="light dark"><style>
        :root { --bg: #ffffff; --fg: #1d1d1f; --muted: #6e6e73; --card: #f5f5f7; --accent: #ff9500; }
        @media (prefers-color-scheme: dark) { :root { --bg: #1c1c1e; --fg: #f5f5f7; --muted: #a1a1a6; --card: #2c2c2e; } }
        body { margin: 0; background: var(--bg); color: var(--fg); font: 15px -apple-system, system-ui, sans-serif; }
        header { padding: 28px 40px 20px; }
        h1 { margin: 0 0 4px; font-size: 28px; }
        header p { margin: 0; color: var(--muted); }
        main { display: grid; grid-template-columns: repeat(3, 1fr); gap: 16px; padding: 0 40px 40px; }
        article { background: var(--card); border-radius: 12px; padding: 18px; }
        article .dot { width: 36px; height: 36px; border-radius: 18px; background: var(--accent); margin-bottom: 12px; }
        h2 { margin: 0 0 6px; font-size: 17px; }
        article p { margin: 0; color: var(--muted); font-size: 13px; }
        </style></head><body>
        <header><h1>Recetas</h1><p>Lo que cocinamos esta semana</p></header>
        <main>
        <article><div class="dot"></div><h2>Tortilla de patatas</h2><p>45 min · 4 personas</p></article>
        <article><div class="dot"></div><h2>Gazpacho</h2><p>20 min · 6 personas</p></article>
        <article><div class="dot"></div><h2>Arroz con verduras</h2><p>40 min · 4 personas</p></article>
        <article><div class="dot"></div><h2>Lentejas</h2><p>1 h · 6 personas</p></article>
        <article><div class="dot"></div><h2>Crema de calabaza</h2><p>35 min · 4 personas</p></article>
        <article><div class="dot"></div><h2>Flan</h2><p>1 h 30 min · 8 personas</p></article>
        </main></body></html>
        """
}

/// The sample plan made of steps (`PlanStepFixture`) for the Plan tab captures, at one of
/// its moments: what the tab reads of it, and each step in full as `plan.step` would give it.
@MainActor
private struct PlanStepCaptureFixture {
    let moment: PlanStepFixture.Moment
    let plan: KoeCode.Plan
    let data: PlanBoardData
    let actions: PlanBoardActions

    /// What `plan.step` does when the detail asks for a step.
    enum Reading {
        case answers
        /// No answer while the capture is drawn: the detail is still reading.
        case pending
        case fails
    }

    private struct Offline: LocalizedError {
        var errorDescription: String? { L10n.engineDataOffline }
    }

    init(_ moment: PlanStepFixture.Moment, reading: Reading = .answers) {
        self.moment = moment
        // The fixture's plan always maps: its ids are UUIDs.
        let plan = EnginePlanWire.plan(PlanStepFixture.plan(moment))!
        self.plan = plan
        // The engine did not integrate the unreviewed plan when the tab asked: its notice is up.
        var run = PlanRunState()
        if moment == .unreviewed { run.refused(PlanUnreviewedRefusal(planId: plan.id)) }
        data = PlanBoardData(
            plans: [plan],
            overlaps: { _ in [] },
            run: run,
            stepDetail: { _, stepId in
                switch reading {
                case .answers: break
                case .pending: try await Task.sleep(for: .seconds(3600))
                case .fails: throw Offline()
                }
                guard let number = PlanStepFixture.Number.allCases.first(where: { PlanStepFixture.id($0) == stepId }) else {
                    throw CancellationError()
                }
                return PlanStepFixture.fullStep(number, at: moment)
            }
        )
        actions = .captures
    }
}

extension PlanBoardActions {
    /// Every action of the tab, doing nothing: the captures only draw it.
    static var captures: PlanBoardActions {
        PlanBoardActions(
            archive: { _ in }, delete: { _ in }, start: { _ in }, integrate: { _ in }, pause: { _ in },
            resume: { _ in }, abort: { _ in }, answerStep: { _, _, _ in }, skipStep: { _, _ in },
            integrateUnreviewed: { _ in }
        )
    }
}

// MARK: - The online shop's terminal

/// Here and not in `DemoContent`: the iPhone and iPad's code carries nothing of payments
/// (scripts/check-no-purchase.py), and only the Mac's window capture shows it.
extension DemoContent {
    /// Claude Code's terminal in the online shop's session, as `recipesTerminal`: Stripe Checkout
    /// added to the cart (the new endpoint written, the webhook changed
    /// with its diff, the tests), its answer, and the deploy to staging under way.
    nonisolated static func shopTerminal(cols: Int, rows: Int, english: Bool) -> Data {
        func text(_ es: String, _ en: String) -> String { english ? en : es }
        let (off, bold, dim, green) = (ClaudeCodeScreen.off, ClaudeCodeScreen.bold, ClaudeCodeScreen.dim, ClaudeCodeScreen.green)
        var screen = ClaudeCodeScreen(cols: cols)

        let cart = text("src/carrito/Carrito.tsx", "src/cart/Cart.tsx")
        let checkout = "src/api/checkout.ts"
        let webhooks = "src/api/webhooks.ts"
        let order = text("pedido", "order")

        screen.say("\(dim)>\(off) ", text("Añade Stripe Checkout al carrito: tarjeta y Apple Pay, y marca el pedido como pagado cuando llegue el webhook.",
                                           "Add Stripe Checkout to the cart: card and Apple Pay, and mark the order as paid when the webhook arrives."))
        screen.tool("Read", cart, ["Read \(bold)112\(off) lines"])
        screen.say("● ", text("Creo una sesión de Checkout con el carrito y marco el pedido como pagado con checkout.session.completed.",
                               "I'll create a Checkout Session from the cart and mark the order paid on checkout.session.completed."))
        screen.tool("Write", checkout, [
            "Wrote \(bold)41\(off) lines to \(bold)\(checkout)\(off)",
            "\(dim)  1\(off) import Stripe from \"stripe\";",
            "\(dim)  2\(off) import { \(text("pedidos", "orders")) } from \"./db\";",
            "\(dim)… +39 lines (ctrl+o to expand)\(off)",
        ])
        screen.tool("Update", webhooks, ["Updated \(bold)\(webhooks)\(off) with \(bold)4\(off) additions and \(bold)1\(off) removal"], blank: false)
        screen.diff(19, "-", "    // TODO: payments")
        screen.diff(19, "+", "    case \"checkout.session.completed\": {")
        screen.diff(20, "+", "      const session = event.data.object as Stripe.Checkout.Session;")
        screen.diff(21, "+", "      await \(text("marcarPagado", "markOrderPaid"))(session.metadata!.\(order)Id, session.amount_total!);")
        screen.diff(22, "+", "    }")
        screen.line()
        screen.tool("Bash", "npm test", [
            "> \(text("tienda", "shop"))@2.3.0 test",
            "\(dim)… +14 lines (ctrl+o to expand)\(off)",
            " Test Files  \(green)7 passed\(off) (7)",
            "      Tests  \(green)58 passed\(off) (58)",
        ])
        screen.say("● ", text("Hecho: Checkout cobra con tarjeta y Apple Pay, el webhook marca el pedido y pasan los 58 tests.",
                               "Done: Checkout takes card and Apple Pay, the webhook marks the order paid, and all 58 tests pass."))
        screen.say("\(dim)>\(off) ", text("Súbelo a staging para que lo pruebe con una tarjeta de prueba.", "Deploy it to staging so I can try it with a test card."))
        screen.working("Percolating", seconds: 6)
        return screen.data(rows: rows)
    }
}
