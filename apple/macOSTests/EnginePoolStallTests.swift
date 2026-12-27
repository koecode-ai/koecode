// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

#if DEBUG
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A stalled thread pool, provoked for real: with the
/// cooperative pool parked, the health monitor warns and a project source that waits for the
/// engine says «Sin conexión»; once the pool is free the client connects and the source loads.
@MainActor
final class EnginePoolStallTests: XCTestCase {
    /// What the main thread saw and when, written only by a timer of the main queue: the
    /// test's own `await`s are late while the pool is parked.
    private final class MainClock {
        var offlineAt: Date?
        var warnedAt: Date?
        var readyAt: Date?
        var warnings: [HealthMonitor.Warning] = []
        var warnedOnMain = true
    }

    /// Lets the provider wait on the main actor until the test opens it.
    private final class Gate {
        private var waiter: CheckedContinuation<Void, Never>?
        private(set) var isWaiting = false
        private var isOpen = false

        func wait() async {
            guard !isOpen else { return }
            isWaiting = true
            await withCheckedContinuation { waiter = $0 }
        }

        func open() {
            isOpen = true
            waiter?.resume()
            waiter = nil
        }
    }

    func testAStalledPoolIsWarnedAboutShownAsOfflineAndRecoveredFrom() async throws {
        let waitLimit = 1.0
        let parkSeconds = 4.0
        let savedLimit = EngineWait.limit
        EngineWait.limit = .seconds(waitLimit)
        defer { EngineWait.limit = savedLimit }

        let fake = FakeEngine()
        let tasks = EngineProjectDataTests.TaskEngine(scopeID: EngineProjectDataTests.projectWire)
        tasks.engine = fake
        fake.rpcResponder = { rpc in tasks.answer(rpc) }
        let pulse = EngineClientPulse()
        var configuration = fake.configuration()
        configuration.pulse = pulse
        let client = EngineClient(configuration: configuration)
        addTeardownBlock { await client.disconnect() }

        var monitorConfiguration = HealthMonitor.Configuration()
        monitorConfiguration.tick = 0.05
        monitorConfiguration.hangThreshold = 0.3
        monitorConfiguration.probeInterval = 0.2
        monitorConfiguration.runsSample = false
        monitorConfiguration.captureCooldown = 0
        monitorConfiguration.warnAfter = 0.4
        monitorConfiguration.engineClientPulse = pulse
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("health-\(UUID().uuidString)")
        let monitor = HealthMonitor(configuration: monitorConfiguration, directory: directory)
        let seen = MainClock()
        monitor.setActions { warning in
            seen.warnedOnMain = seen.warnedOnMain && Thread.isMainThread
            seen.warnings.append(warning)
            if seen.warnedAt == nil { seen.warnedAt = Date() }
        }
        monitor.start()

        // The provider needs the pool as `EngineService.engine()` does: the client is an actor.
        let gate = Gate()
        let store = EngineProjectData(engine: {
            await gate.wait()
            _ = await client.connect()
            return client
        })
        let createdAt = Date()
        let source = try XCTUnwrap(store.tasks(for: .project(EngineProjectDataTests.project)))
        defer { source.stop() }
        XCTAssertEqual(source.status, .loading)

        let watch = DispatchSource.makeTimerSource(queue: .main)
        watch.setEventHandler {
            MainActor.assumeIsolated {
                if seen.offlineAt == nil, source.status == .offline { seen.offlineAt = Date() }
                if seen.readyAt == nil, source.status == .ready { seen.readyAt = Date() }
            }
        }
        watch.schedule(deadline: .now(), repeating: .milliseconds(20))
        watch.resume()
        defer { watch.cancel() }

        // The source is waiting for its engine (its limit is counting) when the pool stops.
        try await waitUntil(2, "the source asking for the engine") { gate.isWaiting }
        let parkedAt = Date()
        for _ in 0..<(ProcessInfo.processInfo.activeProcessorCount * 2) {
            Task.detached { usleep(useconds_t(parkSeconds * 1_000_000)) }
        }
        gate.open()
        // The earliest the pool can be free (twice as many sleepers as threads may take two
        // rounds): the bounds below measured from it are the strict ones.
        let releasedAt = parkedAt.addingTimeInterval(parkSeconds)

        try await waitUntil(parkSeconds + 15, "the source back to ready") { source.status == .ready }
        let readySeenAt = Date()
        let connected = await client.state.isConnected
        XCTAssertTrue(connected, "the engine client is connected once the pool is free")

        // (a) The monitor warned during the stall, once, on the main thread.
        let warnedAt = try XCTUnwrap(seen.warnedAt, "the monitor warned")
        XCTAssertLessThan(warnedAt, releasedAt, "the warning came while the pool was parked")
        XCTAssertEqual(seen.warnings, [.pool])
        XCTAssertTrue(seen.warnedOnMain)

        // (b) The source went offline within its limit + 2 s, with the pool still parked.
        let offlineAt = try XCTUnwrap(seen.offlineAt, "the source went through offline")
        XCTAssertLessThan(offlineAt.timeIntervalSince(createdAt), waitLimit + 2)
        XCTAssertLessThan(offlineAt, releasedAt, "offline did not wait for the pool")

        // (c) Connected and ready less than 15 s after the pool is free.
        let readyAt = seen.readyAt ?? readySeenAt
        XCTAssertGreaterThan(readyAt, offlineAt)
        XCTAssertLessThan(readyAt.timeIntervalSince(releasedAt), 15)
    }

    func testASourceWhoseEngineAnswersLateGoesOfflineAndThenLoads() async throws {
        let savedLimit = EngineWait.limit
        EngineWait.limit = .milliseconds(300)
        defer { EngineWait.limit = savedLimit }

        let fake = FakeEngine()
        let tasks = EngineProjectDataTests.TaskEngine(scopeID: EngineProjectDataTests.projectWire)
        tasks.engine = fake
        fake.rpcResponder = { rpc in tasks.answer(rpc) }
        let client = EngineClient(configuration: fake.configuration())
        addTeardownBlock { await client.disconnect() }

        let gate = Gate()
        let store = EngineProjectData(engine: {
            await gate.wait()
            _ = await client.connect()
            return client
        })
        let source = try XCTUnwrap(store.tasks(for: .project(EngineProjectDataTests.project)))
        defer { source.stop() }
        XCTAssertEqual(source.status, .loading)

        try await waitUntil(2, "offline after the limit") { source.status == .offline }
        XCTAssertEqual(source.status.message, L10n.engineDataOffline)

        gate.open()
        try await waitUntil(2, "ready once the engine answers") { source.status == .ready }

        // An engine that answers in time never shows offline: the limit died with the answer.
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(source.status, .ready)
    }

    /// A pool parked longer than the keep-alive's timeout is not a lost connection.
    func testAStallLongerThanTheKeepAliveDoesNotDropAConnectionWhosePongsArrive() async throws {
        let fake = FakeEngine()
        let client = EngineClient(configuration: fake.configuration { timing in
            timing.pingInterval = .milliseconds(200)
            timing.pingTimeout = .milliseconds(400)
        })
        addTeardownBlock { await client.disconnect() }
        _ = await client.connect()
        try await Task.sleep(for: .milliseconds(500))

        for _ in 0..<(ProcessInfo.processInfo.activeProcessorCount * 2) {
            Task.detached { usleep(2_000_000) }
        }
        try await Task.sleep(for: .seconds(3.5))

        let connected = await client.state.isConnected
        XCTAssertTrue(connected)
        XCTAssertEqual(fake.transports.count, 1, "no reconnection: the connection of before the stall is the one in use")
    }

    func testTheMCPTabGoesOfflineWhileItsEngineDoesNotAnswer() async throws {
        let savedLimit = EngineWait.limit
        EngineWait.limit = .milliseconds(300)
        defer { EngineWait.limit = savedLimit }

        let gate = Gate()
        let source = EngineMCPConfigSource(projectId: EngineProjectDataTests.project, engine: {
            await gate.wait()
            throw EngineServiceError.shutDown
        })
        let load = Task { await source.load() }
        XCTAssertEqual(source.status, .loading)
        try await waitUntil(2, "offline after the limit") { source.status == .offline }
        gate.open()
        await load.value
        XCTAssertEqual(source.status, .offline)
    }
}
#endif
