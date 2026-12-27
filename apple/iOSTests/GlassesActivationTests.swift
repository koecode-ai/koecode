// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import iOS

#if KOE_GLASSES
/// The Ray-Ban Meta glasses stay off until the person turns them on: before that, nothing sets the
/// Meta toolkit up, which is what asks iOS for Bluetooth. A stand-in for `Wearables.configure()` counts when the toolkit would be set up.
@MainActor
final class GlassesActivationTests: XCTestCase {
    private var defaults: UserDefaults!
    private var suiteName = ""
    private var configureCount = 0

    override func setUp() {
        super.setUp()
        suiteName = "GlassesActivationTests-\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suiteName)
        configureCount = 0
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suiteName)
        super.tearDown()
    }

    /// Kept alive to the end of the process, as the app keeps its one: releasing a
    /// `GlassesVideoSource` runs its frame gate's main-actor deinit inside its own, and that nested
    /// isolated deinit aborts in the Swift runtime of Xcode 27.2 (`TaskLocal::StopLookupScope`).
    private static var sources: [GlassesVideoSource] = []

    /// A source with a stand-in for `Wearables.configure()`. The tests never go past
    /// `prepareToolkit()`: what follows it is the real `Wearables.shared`, which the stand-in did
    /// not set up.
    private func makeSource(bluetoothAllowed: Bool = false) -> GlassesVideoSource {
        let source = GlassesVideoSource(defaults: defaults,
                                        bluetoothAlreadyAllowed: { bluetoothAllowed },
                                        configureToolkit: { [weak self] in self?.configureCount += 1 })
        Self.sources.append(source)
        return source
    }

    /// The app as it launched to host these tests, on an erased simulator: the launch has not set
    /// the toolkit up (that is what asked for Bluetooth on the first launch), whether the switch
    /// reads as on or off. A source made as the app makes it starts with the glasses off.
    func testACleanLaunchSetsNothingUp() throws {
        let host = try XCTUnwrap(LiveVideoSourceHook.manager as? LiveVideoSourceManager,
                                 "the host app made its live video source at launch")
        XCTAssertFalse(host.glasses.isToolkitConfigured, "the launch set the Meta toolkit up")

        let glasses = makeSource()
        XCTAssertFalse(glasses.isEnabled, "a fresh install starts with the glasses off")
        XCTAssertEqual(configureCount, 0)
        XCTAssertFalse(glasses.isToolkitConfigured)
    }

    /// With the glasses off, neither a take nor Meta AI's link touches the toolkit.
    func testATakeAndALinkLeaveItAloneWhileOff() {
        let glasses = makeSource()
        glasses.startObservingAvailability()
        glasses.handleOpenURL(URL(string: "koecode://callback")!)
        glasses.stopObservingAvailability()
        XCTAssertFalse(glasses.prepareToolkit())
        XCTAssertEqual(configureCount, 0)
        XCTAssertFalse(glasses.isDeviceAvailable)
    }

    /// Turning the switch on sets the toolkit up right then (iOS asks for Bluetooth there), once.
    func testTurningThemOnSetsTheToolkitUpOnce() {
        let glasses = makeSource()
        glasses.setEnabled(true)
        XCTAssertTrue(glasses.isEnabled)
        XCTAssertTrue(glasses.isToolkitConfigured)
        XCTAssertEqual(configureCount, 1)
        XCTAssertEqual(defaults.object(forKey: GlassesVideoSource.enabledKey) as? Bool, true)

        glasses.setEnabled(false)
        glasses.setEnabled(true)
        XCTAssertEqual(configureCount, 1, "the toolkit is set up once per process")
    }

    /// On after a relaunch: still nothing at launch; the first need sets it up.
    func testOnAfterARelaunchWaitsForTheFirstNeed() {
        defaults.set(true, forKey: GlassesVideoSource.enabledKey)
        let glasses = makeSource()
        XCTAssertTrue(glasses.isEnabled)
        XCTAssertEqual(configureCount, 0, "not at launch")
        XCTAssertTrue(glasses.prepareToolkit(), "the start of a take or Meta AI's link")
        XCTAssertEqual(configureCount, 1)
    }

    /// Phones that used the glasses before the switch existed keep them on; turning them off sticks.
    func testBluetoothAlreadyAllowedKeepsThemOn() {
        XCTAssertTrue(makeSource(bluetoothAllowed: true).isEnabled)
        XCTAssertEqual(configureCount, 0)

        defaults.set(false, forKey: GlassesVideoSource.enabledKey)
        XCTAssertFalse(makeSource(bluetoothAllowed: true).isEnabled, "the person's choice wins")
    }
}
#endif
