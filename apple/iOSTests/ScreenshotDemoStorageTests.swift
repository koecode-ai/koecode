// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import iOS

/// A demo scene launched on a real device leaves the user's data as it was: the registry of paired
/// engines, the pins and the settings the scene needs go where the app never keeps the user's
/// (`ScreenshotDemo.prepareStorage`), and the app reads them from there.
@MainActor
final class ScreenshotDemoStorageTests: XCTestCase {
    /// The keys of the app's defaults a scene sets: the registry's and the settings it reads at launch.
    private static let sceneKeys = ["activeMacId", "engines.toldHidden", "engines.hiddenNotice", "setupComplete",
                                    "onboardingResumeStep", "appTheme", "sessionListFilter",
                                    WhatsNewTracker.lastSeenKey]

    /// Kept alive to the end of the process, as the app keeps its own: releasing a pin store or a registry
    /// runs a main-actor deinit, which aborts in the Swift runtime of Xcode 27.2 (`TaskLocal::StopLookupScope`).
    private static var kept: [AnyObject] = []

    private var argumentsBefore: [String: Any] = [:]
    private var scratch: URL!

    override func setUp() async throws {
        argumentsBefore = UserDefaults.standard.volatileDomain(forName: UserDefaults.argumentDomain)
        scratch = FileManager.default.temporaryDirectory.appending(path: "ScreenshotDemoStorageTests-\(UUID())")
        try FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: true)
    }

    override func tearDown() async throws {
        let defaults = UserDefaults.standard
        defaults.removeVolatileDomain(forName: UserDefaults.argumentDomain)
        defaults.setVolatileDomain(argumentsBefore, forName: UserDefaults.argumentDomain)
        try? FileManager.default.removeItem(at: scratch)
    }

    func testAListSceneLeavesTheUsersRegistryAndSettingsAndShowsTheDemoEngine() {
        let before = UserData.now()

        ScreenshotDemo.prepareStorage(for: .list, registry: .demo, defaults: .standard)

        XCTAssertEqual(UserData.now(), before)
        let registry = demoRegistry()
        XCTAssertEqual(registry.macs.map(\.localHost), ["estudio.local"])
        XCTAssertEqual(registry.activeMac?.id, DemoContent.Ids.mac)
        // The app reads the scene's settings, which are held in memory only.
        XCTAssertTrue(UserDefaults.standard.bool(forKey: "setupComplete"))
        XCTAssertEqual(UserDefaults.standard.string(forKey: "appTheme"), AppTheme.dark.rawValue)
        XCTAssertEqual(UserDefaults.standard.string(forKey: "sessionListFilter"),
                       SharedSessionListFilter.projects.rawValue)
    }

    func testAnOnboardingSceneRemovesNoPairingOfTheUser() {
        ScreenshotDemo.prepareStorage(for: .list, registry: .demo, defaults: .standard)
        let before = UserData.now()

        ScreenshotDemo.prepareStorage(for: .pairing, registry: .demo, defaults: .standard)

        XCTAssertEqual(UserData.now(), before)
        XCTAssertTrue(demoRegistry().macs.isEmpty)
        XCTAssertFalse(UserDefaults.standard.bool(forKey: "setupComplete"))
    }

    func testTheLaunchArgumentsStayBesideTheScenesSettings() {
        let defaults = UserDefaults.standard
        defaults.removeVolatileDomain(forName: UserDefaults.argumentDomain)
        defaults.setVolatileDomain(["KoeScreenshot": "usageLight", "KoeScreenshotTheme": "light"],
                                   forName: UserDefaults.argumentDomain)

        ScreenshotDemo.prepareStorage(for: .usageLight, registry: .demo, defaults: defaults)

        XCTAssertEqual(defaults.string(forKey: "KoeScreenshot"), "usageLight")
        XCTAssertEqual(defaults.string(forKey: "KoeScreenshotTheme"), "light")
        XCTAssertEqual(defaults.string(forKey: "appTheme"), AppTheme.light.rawValue)
        XCTAssertTrue(defaults.bool(forKey: "setupComplete"))
    }

    func testTheDemosPinStoreIsNotTheApps() throws {
        let before = UserData.now()
        let pins = ScreenshotDemo.makeCertificateService()
        let appPins = CertificateService()
        Self.kept += [pins, appPins]
        let id = DemoContent.Ids.mac

        let (_, certificate) = try CertificateService.makeIdentity(commonName: "Estudio")
        try pins.addTrustedDevice(id: id, name: "Estudio", certificateDER: certificate)
        defer { try? pins.removeTrustedDevice(id: id) }

        XCTAssertNotNil(pins.pinnedCertificate(for: id))
        XCTAssertNil(appPins.pinnedCertificate(for: id))
        XCTAssertEqual(UserData.now(), before)
    }

    private func demoRegistry() -> MacRegistry {
        let pins = CertificateService(isolatedTrustedDevicesAt: scratch.appending(path: "pins.json"))
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro, storage: .demo)
        Self.kept += [pins, registry]
        return registry
    }

    /// What the app keeps of the user: its registry file, its pins file and the scene's keys in its own
    /// (persistent) defaults.
    private struct UserData: Equatable {
        let registry: Data?
        let pins: Data?
        let settings: NSDictionary

        static func now() -> UserData {
            let pinsURL = MacRegistry.appSupportFile("trusted_devices.json")
            let domain = Bundle.main.bundleIdentifier.flatMap(UserDefaults.standard.persistentDomain(forName:)) ?? [:]
            return UserData(registry: try? Data(contentsOf: MacRegistry.storeURL),
                            pins: try? Data(contentsOf: pinsURL),
                            settings: domain.filter { ScreenshotDemoStorageTests.sceneKeys.contains($0.key) } as NSDictionary)
        }
    }
}
