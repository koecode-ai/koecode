// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Each trigger of the health monitor, provoked for real: a blocked main
// thread, a parked cooperative pool, 70 parked GCD threads.

#if DEBUG
import Testing
import Foundation
@testable import KoeCode

@inline(never)
func blockMainForHealthTest(seconds: Double) {
    usleep(useconds_t(seconds * 1_000_000))
}

@inline(never)
func parkForHealthTest(_ semaphore: DispatchSemaphore) {
    semaphore.wait()
}

@Suite("Health monitor", .serialized)
struct HealthMonitorTests {

    private static func makeMonitor(cooldown: TimeInterval = 0, warnAfter: TimeInterval = 10,
                                    pulse: EngineClientPulse? = nil,
                                    engineClientStallAfter: TimeInterval = 30) -> (HealthMonitor, URL) {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("health-\(UUID().uuidString)")
        var configuration = HealthMonitor.Configuration()
        configuration.tick = 0.05
        configuration.hangThreshold = 0.3
        configuration.probeInterval = 0.2
        configuration.runsSample = false
        configuration.captureCooldown = cooldown
        configuration.warnAfter = warnAfter
        configuration.engineClientPulse = pulse
        configuration.engineClientStallAfter = engineClientStallAfter
        return (HealthMonitor(configuration: configuration, directory: directory), directory)
    }

    /// The warnings a monitor gave, as its action received them (on the main thread).
    @MainActor
    final class WarningLog {
        var warnings: [HealthMonitor.Warning] = []
        var onMainThread = true

        func count(_ warning: HealthMonitor.Warning) -> Int { warnings.filter { $0 == warning }.count }

        func attach(to monitor: HealthMonitor) {
            monitor.setActions { [self] warning in
                onMainThread = onMainThread && Thread.isMainThread
                warnings.append(warning)
            }
        }
    }

    private static func parkCooperativePool(seconds: Double) {
        let width = ProcessInfo.processInfo.activeProcessorCount * 2
        for _ in 0..<width {
            Task.detached { usleep(useconds_t(seconds * 1_000_000)) }
        }
    }

    private static func captures(in directory: URL, _ trigger: HealthMonitor.Trigger) -> [URL] {
        ((try? FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)) ?? [])
            .filter { $0.lastPathComponent.hasSuffix("-\(trigger.rawValue).txt") }
    }

    @Test("Stacks of a parked thread name the function it is parked in")
    func capturesParkedThread() async throws {
        let semaphore = DispatchSemaphore(value: 0)
        let thread = Thread { parkForHealthTest(semaphore) }
        thread.name = "health-test-parked"
        thread.start()
        defer { semaphore.signal() }
        try await Task.sleep(for: .milliseconds(200))

        let stacks = ThreadStackCapture.captureAll(mainThread: 0)
        let parked = try #require(stacks.first { $0.name == "health-test-parked" })
        let symbols = parked.frames.enumerated().map { ThreadStackCapture.symbolicate($1, isReturnAddress: $0 > 0) }
        #expect(symbols.contains { $0.contains("parkForHealthTest") }, "\(symbols)")
        #expect(stacks.contains { $0.isCaller })
    }

    @Test("A blocked main thread is captured with its stack, and its recovery noted")
    @MainActor
    func mainThreadHang() async throws {
        let (monitor, directory) = Self.makeMonitor()
        defer { try? FileManager.default.removeItem(at: directory) }
        monitor.start()
        try await Task.sleep(for: .milliseconds(300))

        blockMainForHealthTest(seconds: 1)
        try await waitUntil(3, "the health capture") {
            Self.captures(in: directory, .mainThread).contains { (try? String(contentsOf: $0, encoding: .utf8))?.contains("Recovered after") == true }
        }

        let file = try #require(Self.captures(in: directory, .mainThread).first)
        let text = try String(contentsOf: file, encoding: .utf8)
        let mainSection = try #require(text.components(separatedBy: "\nThread ").first { $0.contains("[main]") })
        #expect(mainSection.contains("blockMainForHealthTest"), "\(mainSection)")
        #expect(text.contains("Recovered after"))
        #expect(monitor.snapshot().activeTriggers.isEmpty)
    }

    @Test("A cooldown keeps a second hang from writing another capture")
    @MainActor
    func captureCooldown() async throws {
        let (monitor, directory) = Self.makeMonitor(cooldown: 300)
        defer { try? FileManager.default.removeItem(at: directory) }
        monitor.start()
        try await Task.sleep(for: .milliseconds(300))

        blockMainForHealthTest(seconds: 0.7)
        try await Task.sleep(for: .milliseconds(500))
        blockMainForHealthTest(seconds: 0.7)
        try await Task.sleep(for: .milliseconds(500))

        #expect(Self.captures(in: directory, .mainThread).count == 1)
        #expect(monitor.snapshot().episodes == 2)
    }

    @Test("A parked cooperative pool trips the cooperative probe")
    @MainActor
    func cooperativePoolSaturation() async throws {
        let (monitor, directory) = Self.makeMonitor()
        defer { try? FileManager.default.removeItem(at: directory) }
        monitor.start()
        try await Task.sleep(for: .milliseconds(300))

        // Blocking calls inside tasks hold the pool's threads, as waiting for git does.
        let width = ProcessInfo.processInfo.activeProcessorCount * 2
        for _ in 0..<width {
            Task.detached { usleep(1_500_000) }
        }
        try await waitUntil(3, "the health capture") { !Self.captures(in: directory, .cooperativePool).isEmpty }
        #expect(!Self.captures(in: directory, .cooperativePool).isEmpty)
        try await Task.sleep(for: .seconds(2))
    }

    @Test("70 parked GCD threads trip the dispatch probe")
    @MainActor
    func dispatchPoolSaturation() async throws {
        let (monitor, directory) = Self.makeMonitor()
        defer { try? FileManager.default.removeItem(at: directory) }
        monitor.start()
        try await Task.sleep(for: .milliseconds(300))

        let semaphore = DispatchSemaphore(value: 0)
        for _ in 0..<70 {
            DispatchQueue.global().async { parkForHealthTest(semaphore) }
        }
        try await waitUntil(4, "the health capture") { !Self.captures(in: directory, .dispatchPool).isEmpty }
        let file = try #require(Self.captures(in: directory, .dispatchPool).first)
        #expect(try String(contentsOf: file, encoding: .utf8).contains("parkForHealthTest"))
        for _ in 0..<70 { semaphore.signal() }
        try await Task.sleep(for: .milliseconds(500))
    }

    @Test("A pool stuck past warnAfter warns once on main; a second episode within the hour does not")
    @MainActor
    func poolWarningOncePerKind() async throws {
        let (monitor, directory) = Self.makeMonitor(warnAfter: 0.4)
        defer { try? FileManager.default.removeItem(at: directory) }
        let log = WarningLog()
        log.attach(to: monitor)
        monitor.start()
        try await Task.sleep(for: .milliseconds(300))

        Self.parkCooperativePool(seconds: 1.5)
        try await waitUntil(4, "the pool warning") { log.count(.pool) == 1 }
        try await waitUntil(4, "the pool recovering") { monitor.snapshot().activeTriggers.isEmpty }

        Self.parkCooperativePool(seconds: 1.5)
        try await waitUntil(4, "the second pool episode") { !monitor.snapshot().activeTriggers.isEmpty }
        try await waitUntil(4, "the pool recovering again") { monitor.snapshot().activeTriggers.isEmpty }
        #expect(log.warnings == [.pool])
        #expect(log.onMainThread)
        #expect(monitor.snapshot().episodes >= 2)
    }

    @Test("A connected engine client that handles nothing is a stalled episode that warns, and recovers")
    @MainActor
    func engineClientStalled() async throws {
        let pulse = EngineClientPulse()
        let (monitor, directory) = Self.makeMonitor(pulse: pulse, engineClientStallAfter: 0.5)
        defer { try? FileManager.default.removeItem(at: directory) }
        let log = WarningLog()
        log.attach(to: monitor)
        monitor.start()

        pulse.connected()
        #expect(monitor.snapshot().engineClientIdleMs != nil)
        try await waitUntil(3, "the engine client warning") { log.count(.engineClient) == 1 }
        #expect(monitor.snapshot().activeTriggers == [.engineClient])
        #expect(log.onMainThread)
        let capture = try #require(Self.captures(in: directory, .engineClient).first)
        #expect(try String(contentsOf: capture, encoding: .utf8).contains("engine client stalled"))

        // A frame handled closes the episode.
        pulse.beat()
        try await waitUntil(2, "the engine client recovering") { monitor.snapshot().activeTriggers.isEmpty }
        #expect(try String(contentsOf: capture, encoding: .utf8).contains("Recovered after"))

        // Stalled again within the hour: a new episode, no second warning.
        try await waitUntil(3, "the second stall") { monitor.snapshot().activeTriggers == [.engineClient] }
        // Disconnecting closes it too.
        pulse.disconnected()
        try await waitUntil(2, "the episode closing on disconnect") { monitor.snapshot().activeTriggers.isEmpty }
        #expect(monitor.snapshot().engineClientIdleMs == nil)
        #expect(log.warnings == [.engineClient])
    }

    @Test("A disconnected engine client never warns, however long; a beat while disconnected stays disconnected")
    @MainActor
    func engineClientDisconnectedIsQuiet() async throws {
        let pulse = EngineClientPulse()
        let (monitor, directory) = Self.makeMonitor(pulse: pulse, engineClientStallAfter: 0.2)
        defer { try? FileManager.default.removeItem(at: directory) }
        let log = WarningLog()
        log.attach(to: monitor)
        monitor.start()

        pulse.beat()
        #expect(pulse.lastInboundUptime == nil)
        try await Task.sleep(for: .seconds(1))
        #expect(log.warnings.isEmpty)
        #expect(monitor.snapshot().activeTriggers.isEmpty)
        #expect(Self.captures(in: directory, .engineClient).isEmpty)
    }

    @Test("Each kind of warning has its own hourly limit")
    @MainActor
    func warningKindsAreIndependent() async throws {
        let pulse = EngineClientPulse()
        let (monitor, directory) = Self.makeMonitor(warnAfter: 0.4, pulse: pulse, engineClientStallAfter: 0.5)
        defer { try? FileManager.default.removeItem(at: directory) }
        let log = WarningLog()
        log.attach(to: monitor)
        monitor.start()
        try await Task.sleep(for: .milliseconds(300))

        Self.parkCooperativePool(seconds: 1.5)
        try await waitUntil(4, "the pool warning") { log.count(.pool) == 1 }
        try await waitUntil(4, "the pool recovering") { !monitor.snapshot().activeTriggers.contains(.cooperativePool) }

        pulse.connected()
        try await waitUntil(3, "the engine client warning") { log.count(.engineClient) == 1 }
        pulse.disconnected()
        #expect(log.warnings == [.pool, .engineClient])
    }

    @Test("Gauges count this process's threads and descriptors")
    func gauges() {
        let gauges = HealthMonitor.measureGauges()
        #expect(gauges.threads > 1)
        #expect(gauges.openDescriptors >= 3)
        #expect(gauges.descriptorLimit >= gauges.openDescriptors)
        #expect(gauges.footprintMB > 1)
    }
}
#endif
