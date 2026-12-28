// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// «Quit and stop the sessions» (`EngineService.stopForGood`) accepted. Only `mac_app` may call
/// `engine.shutdown`, which the oracle's engine (`koecode_testapp`) grants the test host. The
/// refused case runs without the oracle: `EngineServiceTests.testARefusedStopForGoodLeavesTheEngineAsItWas`.
@MainActor
extension EngineScenarios {
    private var stopTiming: EngineServiceConfiguration.Timing {
        var timing = EngineServiceConfiguration.Timing()
        timing.relaunchInitialDelay = .milliseconds(20)
        timing.relaunchMaxDelay = .milliseconds(80)
        return timing
    }

    /// The child ends with 0 and the service neither relaunches it nor reports a failure.
    func testStopForGoodEndsTheChildAndNothingRelaunchesIt() async throws {
        let harness = try serviceHarness()
        let service = makeService(on: harness, timing: stopTiming)
        let manager = MacOpenPanels()
        let host = EngineSessionHost(service: service)
        manager.engineHost = host
        let client = try await host.start()
        XCTAssertTrue(client === service.client)
        try await serviceWaitUntil(5, "the local list") { host.isLoaded }
        guard let child = service.child else { return XCTFail("no child") }

        try await service.stopForGood()
        manager.closeAllSessions()
        XCTAssertNil(host.mirror?.onChange)
        XCTAssertEqual(child.exitStatus, .exited(0))
        try await serviceWaitUntil(5, "the stopped state") { service.state == .stopped }
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(service.state, .stopped)
        XCTAssertEqual(service.launchedPIDs.count, 1)
    }

    func testStopForGoodDoesNotWaitForeverForAnUnreapedAgent() async throws {
        let harness = try serviceHarness()
        try harness.start()
        var timing = stopTiming
        timing.stopTimeout = .milliseconds(300)
        let service = makeService(on: harness, agent: EngineAgentDouble(status: .enabled), timing: timing)
        _ = try await service.engine()
        // The harness reaps its child only in waitForExit. The PID remains
        // present even after the socket has closed and the engine has exited.
        let start = ContinuousClock.now
        try await service.stopForGood()
        let elapsed = ContinuousClock.now - start
        XCTAssertGreaterThanOrEqual(elapsed, timing.stopTimeout)
        XCTAssertLessThan(elapsed, .seconds(5))
        XCTAssertEqual(try harness.waitForExit(), .exited(0))
    }

    /// An adopted engine (one a previous run left behind): once it is gone nothing brings up
    /// another, though no child of this run watched it.
    func testStopForGoodOnAnAdoptedEngineLaunchesNoOther() async throws {
        let harness = try serviceHarness()
        let pid = try await harness.launchLeftBehind(for: self)
        let service = makeService(on: harness, timing: stopTiming)
        _ = try await service.engine()

        try await service.stopForGood()
        XCTAssertEqual(Darwin.kill(pid, 0), -1, "quit must wait past listener close until the engine exits")
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(service.launchedPIDs, [])
        XCTAssertFalse(EngineSocketProbe.accepts(harness.socketPath))
    }
}
