// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import XCTest
@testable import KoeCode

/// Versions between the app and its engine. The
/// harness's engine speaks protocol 5–5 only, so these tests inject the app's range (6–6: the
/// app is newer; 4–4: the app is older) and the bundle's engine version, and count the rpcs the
/// service's connection sends. Nothing here touches the user's agent, socket or data.
@MainActor
extension EngineScenarios {
    // MARK: The app is newer

    /// The app is newer: «updating», no `hello` nor rpc, the bundle's binary replaces the
    /// engine (another pid); still no overlap after that: «version error», and no second
    /// relaunch. A request made while updating waits on the same bring-up.
    func testANewerAppUpdatesTheEngineOnceThenGivesAVersionError() async throws {
        let harness = try serviceHarness()
        let rpcs = VersionRPCLog()
        let app = EngineProtocolRange(min: 6, max: 6)
        let service = makeService(on: harness, protocolRange: app, rpcObserver: rpcs.observer)
        let states = VersionStateLog(service)
        var during: Task<EngineClient, Error>?
        states.onChange = { state in
            if state == .updating, during == nil {
                during = Task { try await service.engine() }
            }
        }

        let error = await serviceEngineError(service)
        guard case .versionMismatch(let mismatch) = error else {
            return XCTFail("not a version error: \(String(describing: error)), states \(states.states)")
        }
        XCTAssertEqual(mismatch.client, app)
        XCTAssertEqual(mismatch.engine, EngineProtocolRange(min: 5, max: 5))
        XCTAssertEqual(service.state, .versionMismatch(mismatch))
        XCTAssertTrue(states.saw(.updating, before: .versionMismatch(mismatch)), "\(states.states)")

        XCTAssertEqual(service.launchedPIDs.count, 2, "relaunched from the configured binary once")
        let pids = service.launchedPIDs
        XCTAssertNotEqual(pids.first, pids.last)
        XCTAssertNotEqual(Darwin.kill(pids[0], 0), 0, "the first engine is gone")
        XCTAssertTrue(rpcs.methods.isEmpty, "no rpc to an engine out of range: \(rpcs.methods)")
        let connection = await service.client?.state
        XCTAssertEqual(connection, .incompatible(mismatch), "no hello")

        guard let during else { return XCTFail("no request while updating: \(states.states)") }
        switch await during.result {
        case .success: XCTFail("a request during the update got a connection")
        case .failure(let failure):
            XCTAssertEqual(failure as? EngineServiceError, .versionMismatch(mismatch))
        }

        // No more relaunches, by itself or for a later request.
        try await Task.sleep(for: .seconds(1))
        let again = await serviceEngineError(service)
        XCTAssertEqual(again, .versionMismatch(mismatch))
        XCTAssertEqual(service.launchedPIDs, pids)
    }

    /// The same with an engine the app did not launch (one an older app left running): it is
    /// stopped and the configured binary runs in its place.
    func testANewerAppReplacesAnAdoptedEngine() async throws {
        let harness = try serviceHarness()
        try harness.start()
        let adoptedPID = harness.pid
        let service = makeService(on: harness, protocolRange: EngineProtocolRange(min: 6, max: 6))
        let states = VersionStateLog(service)

        let error = await serviceEngineError(service)
        guard case .versionMismatch = error else {
            return XCTFail("not a version error: \(String(describing: error)), states \(states.states)")
        }
        XCTAssertTrue(states.states.contains(.updating), "\(states.states)")
        try await serviceWaitUntil(5, "the adopted engine to go") { !harness.isRunning }
        XCTAssertEqual(service.launchedPIDs.count, 1)
        XCTAssertNotEqual(service.child?.pid, adoptedPID)
        XCTAssertEqual(service.child?.isRunning, true)
    }

    /// The same with the launchd agent: launchd restarts its engine from the bundle (the
    /// double plays `launchctl kickstart -k`, the harness plays launchd), no child.
    func testANewerAppRestartsTheAgentsEngine() async throws {
        let harness = try serviceHarness()
        try harness.start()
        let firstPID = harness.pid
        let socket = harness.socketPath
        let agent = EngineAgentDouble(status: .enabled)
        agent.onRestart = {
            Darwin.kill(firstPID, SIGTERM)
            let deadline = Date().addingTimeInterval(5)
            while EngineSocketProbe.accepts(socket), Date() < deadline { usleep(20_000) }
        }
        let service = makeService(on: harness, agent: agent, protocolRange: EngineProtocolRange(min: 6, max: 6))

        let request = Task { try await service.engine() }
        try await serviceWaitUntil(10, "launchd's restart") { agent.restartCalls == 1 }
        XCTAssertEqual(service.state, .updating)
        try harness.start()
        let result = await request.result
        guard case .failure(let failure) = result,
              case .versionMismatch = failure as? EngineServiceError else {
            return XCTFail("not a version error: \(result)")
        }
        XCTAssertNotEqual(harness.pid, firstPID)
        XCTAssertEqual(agent.restartCalls, 1)
        XCTAssertEqual(service.launchedPIDs, [])
        XCTAssertEqual(agent.registerCalls, 0)
    }

    // MARK: The app is older

    /// The app is older: «update KoeCode», the engine keeps running (same pid), and neither
    /// the service nor the core tries again.
    func testAnOlderAppSaysUpdateKoeCodeAndLeavesTheEngine() async throws {
        let harness = try serviceHarness()
        let rpcs = VersionRPCLog()
        let app = EngineProtocolRange(min: 4, max: 4)
        let service = makeService(on: harness, protocolRange: app, rpcObserver: rpcs.observer)
        let states = VersionStateLog(service)

        let error = await serviceEngineError(service)
        guard case .appTooOld(let mismatch) = error else {
            return XCTFail("not «app too old»: \(String(describing: error))")
        }
        XCTAssertEqual(mismatch.client, app)
        XCTAssertEqual(mismatch.engine, EngineProtocolRange(min: 5, max: 5))
        XCTAssertEqual(service.state, .appTooOld(mismatch))
        XCTAssertEqual(service.launchedPIDs.count, 1)
        let pid = service.child?.pid

        try await Task.sleep(for: .seconds(1.5))
        XCTAssertEqual(service.child?.pid, pid, "the engine is not relaunched")
        XCTAssertEqual(service.child?.isRunning, true)
        XCTAssertEqual(service.launchedPIDs.count, 1)
        XCTAssertFalse(states.states.contains(.updating), "\(states.states)")
        XCTAssertEqual(service.state, .appTooOld(mismatch))
        let connection = await service.client?.state
        XCTAssertEqual(connection, .incompatible(mismatch), "the core does not reconnect")
        XCTAssertTrue(rpcs.methods.isEmpty)
    }

    func testAnOlderAppLeavesAnAdoptedEngineAlone() async throws {
        let harness = try serviceHarness()
        try harness.start()
        let pid = harness.pid
        let service = makeService(on: harness, protocolRange: EngineProtocolRange(min: 4, max: 4))

        let error = await serviceEngineError(service)
        guard case .appTooOld = error else { return XCTFail("not «app too old»: \(String(describing: error))") }
        try await Task.sleep(for: .seconds(1))
        XCTAssertTrue(harness.isRunning)
        XCTAssertEqual(harness.pid, pid)
        XCTAssertEqual(service.launchedPIDs, [])
    }

    // MARK: The bundled engine is newer

    /// The bundle's binary is newer than the running engine: one `restart_when_idle` without
    /// `force`; the idle engine exits with the restart code, the service relaunches it, the
    /// core reconnects, and the same pair of versions is not asked about again.
    func testANewerBundleAsksTheEngineToRestartOnce() async throws {
        let harness = try serviceHarness()
        let rpcs = VersionRPCLog()
        let service = makeService(on: harness, timing: fastServiceTiming, bundleVersion: .fixed("9.9.9"),
                                 rpcObserver: rpcs.observer)

        let client = try await service.engine()
        guard let before = connectedRun(service), let firstChild = service.child else {
            return XCTFail("not connected: \(service.state)")
        }
        try await serviceWaitUntil(5, "restart_when_idle") { rpcs.restarts.count == 1 }
        let params = rpcs.restarts[0]
        XCTAssertNotEqual(params["force"], .bool(true), "without force: \(params)")

        let status = await firstChild.waitForExit(within: .seconds(10))
        XCTAssertEqual(status, .exited(EngineExitStatus.restartCode))
        try await serviceWaitUntil(10, "the relaunched engine") {
            guard let now = self.connectedRun(service) else { return false }
            return now.bootID != before.bootID
        }
        XCTAssertEqual(service.launchedPIDs.count, 2)
        XCTAssertEqual(connectedRun(service)?.engineVersion, before.engineVersion)

        try await Task.sleep(for: .seconds(1.5))
        XCTAssertEqual(rpcs.restarts.count, 1, "once per (engine, bundle) pair")
        XCTAssertEqual(service.launchedPIDs.count, 2)
        XCTAssertTrue(service.state.isConnected, "\(service.state)")
        _ = try await client.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5))
    }

    // MARK: The same version

    /// The same version on both sides: no `restart_when_idle`.
    func testTheSameVersionAsksNothing() async throws {
        let harness = try serviceHarness()
        let rpcs = VersionRPCLog()
        // `.probe`: the bundle's version is reported by the harness binary's
        // `koecode version`, the same binary the engine runs.
        let service = makeService(on: harness, rpcObserver: rpcs.observer)

        _ = try await service.engine()
        guard let info = connectedRun(service) else { return XCTFail("not connected: \(service.state)") }
        let bundle = await service.bundleEngineVersion()
        XCTAssertEqual(bundle?.version, info.engineVersion)
        XCTAssertEqual(bundle?.build, info.engineBuild)

        try await Task.sleep(for: .seconds(1.5))
        XCTAssertTrue(rpcs.restarts.isEmpty, "\(rpcs.methods)")
        XCTAssertEqual(service.launchedPIDs.count, 1)
        XCTAssertEqual(connectedRun(service)?.bootID, info.bootID)
    }

    // MARK: Fixtures

    /// The error a request for the engine ends in (nil: it got a connection).
    func serviceEngineError(_ service: EngineService) async -> EngineServiceError? {
        do throws(EngineServiceError) {
            _ = try await service.engine()
            return nil
        } catch {
            return error
        }
    }
}

/// The rpcs a service's connection sent, as its observer saw them.
final class VersionRPCLog: @unchecked Sendable {
    private let lock = NSLock()
    private var records: [EngineRPCRecord] = []

    var observer: EngineRPCObserver {
        { [weak self] record in self?.lock.withLock { self?.records.append(record) } }
    }

    var methods: [String] { lock.withLock { records.map(\.method) } }

    /// The params of each `engine.restart_when_idle`.
    var restarts: [[String: KoeValue]] {
        lock.withLock {
            records.filter { $0.method == RPCMethods.EngineRestartWhenIdle.name }.map(\.params)
        }
    }
}

/// Every state a service went through, in order (a state that changes and changes back
/// between two turns of the main actor may be missed; the ones the service awaits in are not).
@MainActor
final class VersionStateLog {
    private(set) var states: [EngineServiceState]
    var onChange: ((EngineServiceState) -> Void)?
    private weak var service: EngineService?

    init(_ service: EngineService) {
        self.service = service
        states = [service.state]
        track()
    }

    func saw(_ first: EngineServiceState, before second: EngineServiceState) -> Bool {
        guard let a = states.firstIndex(of: first), let b = states.lastIndex(of: second) else { return false }
        return a < b
    }

    private func track() {
        guard let service else { return }
        withObservationTracking {
            _ = service.state
        } onChange: { [weak self] in
            let log = self
            Task { @MainActor in log?.record() }
        }
    }

    private func record() {
        guard let service else { return }
        let state = service.state
        if states.last != state {
            states.append(state)
            onChange?(state)
        }
        track()
    }
}
