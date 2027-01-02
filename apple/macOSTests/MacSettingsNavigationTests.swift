// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// Settings' navigation on the Mac with the window's own names and pages: this computer's engine is
/// called the same in its row, in the last breadcrumb and in «Back to …», and a link to a section
/// from an engine's page stacks, so back returns to that engine; and the island in the bar of the
/// app's whole window moves that window's stack.
@MainActor
final class MacSettingsNavigationTests: XCTestCase {
    func testLocalEngineVersionHasOnePrefix() {
        for version in ["3.0.0", "v3.0.0"] {
            XCTAssertTrue(EnginesSettingsView.localDetail(version: version).hasSuffix(" · v3.0.0"))
        }
    }

    private var engines: MacEngines!
    private var manager: MacOpenPanels!

    override func setUp() async throws {
        try await super.setUp()
        // `MacOpenPanels` reads and writes the standard defaults.
        try TestHostIsolation.require()
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("mac-settings-navigation-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let suiteName = "ai.koecode.macos.testhost.settings-navigation-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        addTeardownBlock {
            defaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: dir)
        }
        let pins = CertificateService(isolatedTrustedDevicesAt: dir.appendingPathComponent("trusted_devices.json"))
        // Without Pro: the paired engines are out of view, as `NeedsProEnginePage` shows them.
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .signedOut,
                                   storage: .isolated(storeURL: dir.appendingPathComponent("paired_macs.json"),
                                                      defaults: defaults),
                                   home: .ownEngine)
        engines = MacEngines(appState: AppState(), registry: registry, pins: pins,
                             client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test")) { .missing }
        manager = MacOpenPanels()
    }

    override func tearDown() async throws {
        await engines?.stop()
        engines = nil
        manager = nil
        try await super.tearDown()
    }

    private func island(_ stack: AppNavigation) -> SettingsIsland {
        SettingsIsland(stack, names: NavigationPlaceNames(openPanels: manager, engines: engines))
    }

    /// Engines, then this computer's engine, and Account over it: its name as the last breadcrumb
    /// and as the place back leads to.
    private func expectLocalEngine(named name: String, line: UInt = #line) {
        // Its row in Settings › Engines shows this same value (`EnginesSettingsView`).
        XCTAssertEqual(manager.actions.localEngineDisplayName, name, line: line)
        var stack = AppNavigation(layout: .wide)
        stack.open()
        stack.section(.engines)
        stack.push(.engine(MacEngines.localKey))
        XCTAssertEqual(island(stack).crumbs.map(\.title), [L10n.settings, L10n.settingsEngines, name], line: line)
        stack.push(.section(.account))
        XCTAssertEqual(island(stack).backLabel, L10n.backTo(place: name), line: line)
    }

    func testThisComputersEngineWithoutANameIsThisComputerEverywhere() {
        expectLocalEngine(named: L10n.enginesThisComputer)
    }

    func testThisComputersEngineHasItsNameEverywhere() async throws {
        let fake = FakeEngine()
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        manager.engineHost = EngineSessionHost { client }
        try await waitUntil(3, "the engine's name") { manager.engineHost?.engineName.name != nil }
        expectLocalEngine(named: "Fake")
    }

    // MARK: Links to a section

    /// «Sign In», pressed on the page of an engine out of view without Pro, opens Account over it,
    /// and back returns to that engine.
    func testSignInOnAnEnginesPageOpensAccountAndBackReturnsToIt() throws {
        let remote = UUID()
        engines.registry.add(PairedMac(id: remote, name: "studio", localHost: "studio.local", remoteHost: nil,
                                       port: 40001, deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil))
        XCTAssertNotNil(engines.hiddenEntry(remote))
        let navigation = AppNavigationModel(layout: .wide)
        navigation.stack.open()
        navigation.stack.section(.engines)
        navigation.stack.push(.engine(remote))

        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 620, height: 560), styleMask: [.titled],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let host = NSHostingView(rootView: NeedsProEnginePage(engines: engines, engineKey: remote, localName: nil)
            .environment(\.appNavigation, navigation))
        window.contentView = host
        defer { window.contentView = nil }
        for _ in 0..<10 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            host.layoutSubtreeIfNeeded()
        }
        let button = try XCTUnwrap(AccessibilityProbe.element(named: L10n.enginesNeedsProSignIn, in: host), "the «Sign In» button")
        XCTAssertTrue(button.accessibilityPerformPress?() ?? false)

        XCTAssertEqual(navigation.stack.settings, [.section(.engines), .engine(remote), .section(.account)])
        XCTAssertEqual(island(navigation.stack).backLabel, L10n.backTo(place: "studio"))
        navigation.stack.back()
        XCTAssertEqual(navigation.stack.enginePage, remote)
    }

    // MARK: The island in the window's bar

    /// The app's whole window on Settings › Engines › this Mac's engine, and the stack after `press`
    /// on the bar's own island.
    private func stack(afterPressing press: (_ island: NSView) throws -> AnyObject?, line: UInt = #line) throws -> AppNavigation {
        let restore = AppWindowRig.cleanStore()
        defer { restore() }
        let rig = try AppWindowRig()
        rig.services.openPanels.selection.activeSessionId = DemoContent.Ids.recipes
        let navigation = AppNavigationModel(layout: .wide)
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        let window = AppWindowRig.layOutWindow(rig.window(navigation: navigation), size: CGSize(width: 1280, height: 800),
                                               appearance: .darkAqua)
        defer { window.contentViewController = nil }
        navigation.stack.open()
        navigation.stack.section(.engines)
        navigation.stack.push(.engine(MacEngines.localKey))
        for _ in 0..<10 { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
        // The bar's item alone: the sidebar has an «Engines» of its own.
        let island = try XCTUnwrap(window.toolbar?.items.compactMap(\.view).first { Self.backButton(in: $0) != nil },
                                   "the island in the bar", line: line)
        let pressed = try XCTUnwrap(press(island), "what is pressed", line: line)
        // The system's segment acts and still answers that it did not: the stack says it.
        _ = pressed.accessibilityPerformPress?()
        for _ in 0..<4 { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
        return navigation.stack
    }

    /// The back button, which the system draws as the pressed segment of a control with a menu.
    private static func backButton(in island: NSView) -> AnyObject? {
        AccessibilityProbe.element(named: L10n.backTo(place: L10n.settingsEngines), role: .popUpButton, in: island)
            .flatMap { ($0.accessibilityChildren?() ?? nil)?.first as AnyObject? }
    }

    /// The back button of the window's own bar goes back on the window's stack.
    func testTheBarsBackButtonGoesBack() throws {
        XCTAssertEqual(try stack(afterPressing: Self.backButton).settings, [.section(.engines)])
    }

    func testSettingsHelpOpensTheEnginesGuide() throws {
        let guide = GuideNavigation.shared
        let previous = guide.selection
        defer { guide.close(); guide.selection = previous }
        guide.close()
        guide.selection = .quickstart
        let engines = GuidePage(rawValue: "engines")
        _ = try stack(afterPressing: { island in
            AccessibilityProbe.element(named: L10n.guideOpenPage(page: engines.title), in: island)
        })
        XCTAssertEqual(guide.selection, engines)
    }

    /// And a breadcrumb goes up to its page.
    func testTheBarsBreadcrumbGoesUp() throws {
        XCTAssertEqual(try stack(afterPressing: { AccessibilityProbe.element(named: L10n.settingsEngines, in: $0) }).settings,
                       [.section(.engines)])
    }
}
