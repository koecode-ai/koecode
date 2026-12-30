// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// `EngineService` starting, adopting and relaunching the engine. The
/// engines run on the harness's folders, with the harness's binary
/// and environment injected, and never the user's agent, socket or data: the agent is
/// always the double. Without an engine binary these tests are skipped
/// outside the oracle; the ones with `/usr/bin/false`, `/usr/bin/true` or no binary always run.
@MainActor
final class EngineServiceTests: XCTestCase {
    // MARK: Fixtures

    /// The harness's folders and environment, its engine not started.
    private func harnessFolders() throws -> EngineHarness {
        try EngineHarness.require()
        let harness = try EngineHarness()
        addTeardownBlock { harness.shutDown() }
        return harness
    }

    private func isAlive(_ pid: pid_t) -> Bool {
        Darwin.kill(pid, 0) == 0
    }

    // MARK: Starting and sharing the child

    /// A child `serve --embedded` on the injected folder and
    /// socket, and a connection that got `welcome` and answers `engine.info`, in under 5 s.
    func testStartsAChildAndReturnsAnAuthenticatedConnection() async throws {
        let harness = try harnessFolders()
        let agent = EngineAgentDouble(status: .requiresApproval)
        // A child must get to open its socket even with no launchd wait budget.
        var timing = fastServiceTiming
        timing.readyTimeout = .zero
        let service = makeService(on: harness, agent: agent, timing: timing)
        XCTAssertEqual(service.state, .unused)

        let started = Date()
        let client = try await service.engine()
        XCTAssertTrue(client.settings === service.settings)
        XCTAssertEqual(service.presentation.route, .computer)
        XCTAssertNil(service.presentation.lastRoute())
        XCTAssertLessThan(Date().timeIntervalSince(started), 5)

        XCTAssertEqual(service.launchedPIDs.count, 1)
        XCTAssertEqual(service.runMode, .child)
        guard let info = connectedRun(service) else { return XCTFail("not connected: \(service.state)") }
        XCTAssertEqual(info.mode, .child)
        XCTAssertFalse(info.engineID.isEmpty)
        XCTAssertNotNil(info.bootID)
        XCTAssertFalse(info.engineVersion.isEmpty)
        let connection = await client.state
        XCTAssertEqual(connection.info?.authenticated, true)

        let engineInfo = try await client.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5))
        XCTAssertEqual(engineInfo.engine.engineID, info.engineID)

        XCTAssertEqual(service.configuration.childArguments,
                       ["serve", "--embedded",
                        "--data-dir", harness.dataDir.path, "--socket", harness.socketPath])
        XCTAssertTrue(FileManager.default.fileExists(atPath: service.configuration.childOutputURL.path))
        XCTAssertEqual(service.agentStatus, .requiresApproval)
        XCTAssertEqual(service.agentNotice, .requiresApproval)
        service.openLoginItems()
        XCTAssertEqual(agent.openLoginItemsCalls, 1)
        XCTAssertEqual(agent.registerCalls, 0)
        XCTAssertEqual(agent.unregisterCalls, 0)
    }

    /// Two requests at once, and one after, share one child and one connection.
    func testConcurrentRequestsShareOneStart() async throws {
        let harness = try harnessFolders()
        let service = makeService(on: harness)

        async let first = service.engine()
        async let second = service.engine()
        let (a, b) = try await (first, second)
        XCTAssertTrue(a === b)
        let third = try await service.engine()
        XCTAssertTrue(a === third)
        XCTAssertEqual(service.launchedPIDs.count, 1)
    }

    // MARK: Adopting an engine already running

    /// An engine already on the socket (the harness's) is adopted, nothing launched.
    func testAdoptsTheEngineAlreadyOnTheSocket() async throws {
        let harness = try harnessFolders()
        try harness.start()
        let enginePID = harness.pid
        let service = makeService(on: harness)

        let client = try await service.engine()
        XCTAssertEqual(service.launchedPIDs, [])
        XCTAssertNil(service.child)
        XCTAssertTrue(service.state.isConnected, "\(service.state)")
        _ = try await client.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5))
        _ = try await client.call(RPCMethods.EnginePing.self, .init(), timeout: .seconds(5))
        XCTAssertTrue(harness.isRunning)
        XCTAssertEqual(harness.pid, enginePID)
    }

    // MARK: Relaunching and stopping

    /// A SIGKILL'd child is launched again on the same data and the core is
    /// connected again in under 5 s, on the same client.
    func testRelaunchesAKilledChildAndTheCoreReconnects() async throws {
        let harness = try harnessFolders()
        let service = makeService(on: harness)
        let client = try await service.engine()
        guard let before = connectedRun(service), let firstPID = service.child?.pid else {
            return XCTFail("not connected: \(service.state)")
        }

        Darwin.kill(firstPID, SIGKILL)
        let killed = Date()
        try await waitUntil(5, "the relaunched engine") {
            guard let now = self.connectedRun(service) else { return false }
            return now.bootID != before.bootID
        }
        XCTAssertLessThan(Date().timeIntervalSince(killed), 5)
        XCTAssertEqual(service.launchedPIDs.count, 2)
        XCTAssertNotEqual(service.child?.pid, firstPID)
        XCTAssertEqual(connectedRun(service)?.engineID, before.engineID, "same data dir, same engine")

        let again = try await service.engine()
        XCTAssertTrue(again === client)
        _ = try await client.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5))
    }

    /// `engine.restart_when_idle` on an idle engine exits with the restart code, and
    /// the service launches it again.
    func testRelaunchesAfterTheRestartCode() async throws {
        let harness = try harnessFolders()
        let service = makeService(on: harness)
        let client = try await service.engine()
        guard let before = connectedRun(service), let child = service.child else {
            return XCTFail("not connected: \(service.state)")
        }

        _ = try? await client.call(RPCMethods.EngineRestartWhenIdle.self, .init(), timeout: .seconds(5))
        let status = await child.waitForExit(within: .seconds(10))
        XCTAssertEqual(status, .exited(EngineExitStatus.restartCode))
        try await waitUntil(5, "the relaunched engine") {
            guard let now = self.connectedRun(service) else { return false }
            return now.bootID != before.bootID
        }
        XCTAssertEqual(service.launchedPIDs.count, 2)
    }

    func testReinstallRestoresMissingEnabledAgent() async throws {
        let harness = try harnessFolders()
        let agent = EngineAgentDouble(status: .enabled, startExitStatus: 113)
        agent.statusAfterRegister = .enabled
        let service = makeService(on: harness, agent: agent, timing: fastServiceTiming)
        let opening = Task { try await service.engine() }
        try await waitUntil(5, "agent re-registration") { agent.registerCalls == 1 }
        try harness.start()
        _ = try await opening.value
        XCTAssertEqual(agent.unregisterCalls, 1)
        XCTAssertEqual(agent.registerCalls, 1)
        XCTAssertEqual(agent.status, .enabled)
        XCTAssertEqual(agent.startCalls, 1)
    }

    func testStartDemandDuringCleanAgentExit() async throws {
        let harness = try harnessFolders()
        let agent = EngineAgentDouble(status: .enabled)
        // A separate harness keeps the old PID alive without a listener on the
        // socket being reopened, just as between listener close and process exit.
        let old = try harnessFolders()
        try old.start()
        agent.startPID = old.pid
        let service = makeService(on: harness, agent: agent, timing: fastServiceTiming)
        let opening = Task { try await service.engine() }
        try await waitUntil(5, "initial demand") { agent.startCalls == 1 }
        XCTAssertEqual(try old.stop(), .exited(0))
        try await waitUntil(5, "new demand after exit") { agent.startCalls == 2 }
        try harness.start()
        _ = try await opening.value
        XCTAssertEqual(agent.startCalls, 2)
        XCTAssertEqual(agent.restartCalls, 0)
    }

    func testCleanAgentExitRequestsLaunchAndRetryCanRecover() async throws {
        let harness = try harnessFolders()
        try harness.start()
        let agent = EngineAgentDouble(status: .enabled)
        var timing = fastServiceTiming
        timing.readyTimeout = .seconds(1)
        let service = makeService(on: harness, agent: agent, timing: timing)
        let client = try await service.engine()
        XCTAssertEqual(try harness.stop(), .exited(0))
        try await waitUntil(5, "agent startup failure") {
            service.presentation.notice == .failed(.localStartFailed)
        }
        XCTAssertEqual(agent.startCalls, 1)
        let retry = Task { try await service.engine() }
        try await waitUntil(5, "retry requests launch") { agent.startCalls == 2 }
        try harness.start()
        let recovered = try await retry.value
        XCTAssertTrue(recovered === client)
        XCTAssertNil(service.presentation.notice)
        XCTAssertEqual(agent.restartCalls, 0)
    }

    /// A child that exits 0 is not launched again and the state is «stopped». The
    /// engine exits 0 on SIGTERM, as on `engine.shutdown` (which only `mac_app` may call).
    func testAChildThatExitsZeroIsNotRelaunched() async throws {
        let harness = try harnessFolders()
        let service = makeService(on: harness, timing: fastServiceTiming)
        _ = try await service.engine()
        guard let child = service.child else { return XCTFail("no child") }

        child.signal(SIGTERM)
        let status = await child.waitForExit(within: .seconds(10))
        XCTAssertEqual(status, .exited(0))
        try await waitUntil(5, "the stopped state") { service.state == .stopped }
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(service.state, .stopped)
        XCTAssertEqual(service.presentation.notice, .failed(.localStartFailed))
        XCTAssertEqual(service.launchedPIDs.count, 1)
        XCTAssertNil(service.child)
    }

    /// A child that exits 0 while starting fails the request with `stopped`.
    func testAChildThatExitsZeroWhileStartingStops() async throws {
        let folder = try engineScratchFolder()
        let service = makeService(binary: URL(fileURLWithPath: "/usr/bin/true"),
                              dataDir: folder.appendingPathComponent("data"),
                              socket: folder.appendingPathComponent("s").path,
                              environment: ["PATH": "/usr/bin:/bin"], timing: fastServiceTiming)
        do throws(EngineServiceError) {
            _ = try await service.engine()
            XCTFail("an engine that exits 0 gave a connection")
        } catch {
            XCTAssertEqual(error, .stopped)
        }
        XCTAssertEqual(service.state, .stopped)
        XCTAssertEqual(service.presentation.notice, .failed(.localStartFailed))
        XCTAssertEqual(service.launchedPIDs.count, 1)
    }

    // MARK: A child that keeps failing

    /// A child that exits non-zero right away is tried five times with a growing wait,
    /// then the state is «error» with the engine's log, and nothing is launched again.
    func testFiveFailuresInARowEndInErrorWithoutAHotLoop() async throws {
        let folder = try engineScratchFolder()
        let service = makeService(binary: URL(fileURLWithPath: "/usr/bin/false"),
                              dataDir: folder.appendingPathComponent("data"),
                              socket: folder.appendingPathComponent("s").path,
                              environment: ["PATH": "/usr/bin:/bin"], timing: fastServiceTiming)
        let started = Date()
        do throws(EngineServiceError) {
            _ = try await service.engine()
            XCTFail("an engine that always fails gave a connection")
        } catch {
            XCTAssertEqual(error, .start(.exitedRepeatedly(failures: 5, lastExit: .exited(1))))
        }
        // The waits between the five launches: 20 + 40 + 80 + 80 ms at least.
        XCTAssertGreaterThanOrEqual(Date().timeIntervalSince(started), 0.2)
        XCTAssertEqual(service.launchedPIDs.count, 5)
        guard case .failed(let failure, let logPath) = service.state else {
            return XCTFail("not failed: \(service.state)")
        }
        XCTAssertEqual(failure, .exitedRepeatedly(failures: 5, lastExit: .exited(1)))
        XCTAssertEqual(logPath, folder.appendingPathComponent("data/logs/engine.log").path)

        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(service.launchedPIDs.count, 5)
    }

    // MARK: Edge cases: the binary

    func testAMissingBinaryIsAnError() async throws {
        let folder = try engineScratchFolder()
        let binary = folder.appendingPathComponent("koecode")
        let service = makeService(binary: binary, dataDir: folder.appendingPathComponent("data"),
                              socket: folder.appendingPathComponent("s").path, environment: [:])
        var announcements: [String] = []
        service.onPresentationChange = EngineAnnouncements.observer(visibleName: { "Local" }) { announcements.append($0) }
        do throws(EngineServiceError) {
            _ = try await service.engine()
            XCTFail("started without a binary")
        } catch {
            XCTAssertEqual(error, .start(.binaryMissing(path: binary.path)))
        }
        XCTAssertEqual(service.presentation.notice, .failed(.localStartFailed))
        XCTAssertEqual(announcements.last, EngineConnectionNotice.failed(.localStartFailed).label(engine: "Local"))
        XCTAssertEqual(announcements.filter { $0 == announcements.last }.count, 1)
        guard case .failed(.binaryMissing, _) = service.state else {
            return XCTFail("not failed: \(service.state)")
        }
        XCTAssertEqual(service.launchedPIDs, [])
    }

    func testABinaryThatCannotRunIsAnError() async throws {
        let folder = try engineScratchFolder()
        let binary = folder.appendingPathComponent("koecode")
        try Data("not a program".utf8).write(to: binary)
        try FileManager.default.setAttributes([.posixPermissions: 0o644], ofItemAtPath: binary.path)
        let service = makeService(binary: binary, dataDir: folder.appendingPathComponent("data"),
                              socket: folder.appendingPathComponent("s").path, environment: [:])
        do throws(EngineServiceError) {
            _ = try await service.engine()
            XCTFail("started a binary that is not executable")
        } catch {
            XCTAssertEqual(error, .start(.binaryNotExecutable(path: binary.path)))
        }
        XCTAssertEqual(service.launchedPIDs, [])
    }

    // MARK: Quitting, and no use

    /// Edge case «the app quits with a child»: SIGTERM, and the child is gone.
    func testShutDownStopsTheChild() async throws {
        let harness = try harnessFolders()
        let service = makeService(on: harness)
        _ = try await service.engine()
        guard let child = service.child else { return XCTFail("no child") }

        service.shutDown()
        XCTAssertNotNil(child.exitStatus)
        XCTAssertFalse(isAlive(child.pid))
        XCTAssertEqual(service.launchedPIDs.count, 1)
        do throws(EngineServiceError) {
            _ = try await service.engine()
            XCTFail("an engine after shutDown")
        } catch {
            XCTAssertEqual(error, .shutDown)
        }
    }

    /// An engine a previous run of the app left behind (the app was killed, so launchd is its
    /// parent) is adopted and is the app's child: quitting stops it, as it stops one it launched.
    func testShutDownStopsAnEngineAPreviousRunLeftBehind() async throws {
        let harness = try harnessFolders()
        let pid = try await harness.launchLeftBehind(for: self)
        XCTAssertTrue(EngineLeftBehind.isAppChild(pid))
        let service = makeService(on: harness)

        _ = try await service.engine()
        XCTAssertEqual(service.launchedPIDs, [], "adopted, not launched")
        XCTAssertEqual(service.runMode, .child)

        service.shutDown()
        XCTAssertFalse(isAlive(pid), "the engine left behind outlived the app again")
    }

    /// An engine started by someone else (here the harness, its parent) is adopted but is not
    /// the app's: it keeps running when the app quits.
    func testShutDownLeavesAnEngineStartedByHand() async throws {
        let harness = try harnessFolders()
        try harness.start()
        let pid = harness.pid
        XCTAssertFalse(EngineLeftBehind.isAppChild(pid))
        let service = makeService(on: harness)

        _ = try await service.engine()
        service.shutDown()
        XCTAssertTrue(isAlive(pid))
        XCTAssertTrue(harness.isRunning)
    }

    /// «Quit and stop the sessions» refused (the test host is a `cli`, which may not call
    /// `engine.shutdown`): the error comes back, the engine keeps running, and the service
    /// still relaunches its child when it dies. With an engine that takes the test host for
    /// the app (`koecode_testapp`) the stop is accepted: `EngineServiceStopScenarios.swift`.
    func testARefusedStopForGoodLeavesTheEngineAsItWas() async throws {
        let harness = try harnessFolders()
        try XCTSkipIf(harness.configuration.engineIsTestApp, "this engine lets the test host stop it")
        let service = makeService(on: harness, timing: fastServiceTiming)
        _ = try await service.engine()
        guard let child = service.child, let before = connectedRun(service) else {
            return XCTFail("not connected: \(service.state)")
        }

        do {
            try await service.stopForGood()
            XCTFail("engine.shutdown accepted from a cli")
        } catch let EngineRPCError.engine(rpcError) {
            XCTAssertEqual(rpcError.code, .unauthorized)
        }
        XCTAssertTrue(child.isRunning)
        XCTAssertTrue(service.state.isConnected, "\(service.state)")

        Darwin.kill(child.pid, SIGKILL)
        try await waitUntil(5, "the relaunched engine") {
            guard let now = self.connectedRun(service) else { return false }
            return now.bootID != before.bootID
        }
        XCTAssertEqual(service.launchedPIDs.count, 2)
    }

    /// A service nobody asks for starts, registers and connects nothing.
    func testAServiceNobodyAsksForDoesNothing() async throws {
        let folder = try engineScratchFolder()
        let agent = EngineAgentDouble(status: .notRegistered)
        let service = makeService(binary: URL(fileURLWithPath: "/usr/bin/false"),
                              dataDir: folder.appendingPathComponent("data"),
                              socket: folder.appendingPathComponent("s").path,
                              environment: [:], agent: agent)
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(service.state, .unused)
        XCTAssertEqual(service.launchedPIDs, [])
        XCTAssertNil(service.client)
        XCTAssertEqual(agent.registerCalls, 0)
        XCTAssertEqual(agent.unregisterCalls, 0)
        XCTAssertFalse(FileManager.default.fileExists(atPath: folder.appendingPathComponent("data").path))
    }

    /// Reading the agent again while nothing uses the engine only reads it (no
    /// register, no notice, no child), and the approval button only opens Login Items.
    func testRefreshingTheAgentWhileUnusedOnlyReadsIt() async throws {
        let folder = try engineScratchFolder()
        let agent = EngineAgentDouble(status: .notRegistered)
        let service = makeService(binary: URL(fileURLWithPath: "/usr/bin/false"),
                              dataDir: folder.appendingPathComponent("data"),
                              socket: folder.appendingPathComponent("s").path,
                              environment: [:], agent: agent)
        service.refreshAgent()
        agent.status = .enabled
        service.refreshAgent()
        service.openLoginItems()
        try await Task.sleep(for: .milliseconds(200))

        XCTAssertEqual(service.agentStatus, .enabled)
        XCTAssertNil(service.agentNotice)
        XCTAssertEqual(service.state, .unused)
        XCTAssertEqual(service.launchedPIDs, [])
        XCTAssertNil(service.client)
        XCTAssertEqual(agent.registerCalls, 0)
        XCTAssertEqual(agent.unregisterCalls, 0)
        XCTAssertEqual(agent.openLoginItemsCalls, 1)
    }

    /// The app's own agent under the test host is the absent one, so a request
    /// runs a child with the «not in this build» notice and never registers anything.
    func testUnderTheTestHostTheServiceRunsAChildWithoutRegistering() async throws {
        XCTAssertTrue(TestHost.isActive)
        let harness = try harnessFolders()
        let appAgent = EngineServiceConfiguration.forApp().agent
        XCTAssertTrue(appAgent is AbsentEngineAgent)
        var clientTiming = EngineClientConfiguration.Timing()
        clientTiming.reconnectInitialDelay = .milliseconds(100)
        let service = EngineService(configuration: EngineServiceConfiguration(
            binary: harness.binary, dataDirOverride: harness.dataDir, socketOverride: harness.socketPath,
            environment: harness.environment, agent: appAgent, clientTiming: clientTiming))
        addTeardownBlock { @MainActor in service.shutDown() }

        _ = try await service.engine()
        XCTAssertEqual(service.runMode, .child)
        XCTAssertEqual(service.agentNotice, .notFound)
        XCTAssertEqual(service.launchedPIDs.count, 1)
    }
}

// Shared by EngineServiceTests and the real-engine scenarios.
@MainActor
extension XCTestCase {
    func makeService(on harness: EngineHarness, agent: EngineAgentDouble = EngineAgentDouble(),
                     timing: EngineServiceConfiguration.Timing = .init(),
                     protocolRange: EngineProtocolRange = .current,
                     bundleVersion: EngineServiceConfiguration.BundleVersion = .probe,
                     rpcObserver: EngineRPCObserver? = nil) -> EngineService {
        makeService(binary: harness.binary, dataDir: harness.dataDir, socket: harness.socketPath,
                    environment: harness.environment, agent: agent, timing: timing,
                    protocolRange: protocolRange, bundleVersion: bundleVersion, rpcObserver: rpcObserver)
    }

    func makeService(binary: URL, dataDir: URL, socket: String, environment: [String: String],
                     agent: EngineAgentDouble = EngineAgentDouble(),
                     timing: EngineServiceConfiguration.Timing = .init(),
                     protocolRange: EngineProtocolRange = .current,
                     bundleVersion: EngineServiceConfiguration.BundleVersion = .probe,
                     rpcObserver: EngineRPCObserver? = nil) -> EngineService {
        var clientTiming = EngineClientConfiguration.Timing()
        clientTiming.reconnectInitialDelay = .milliseconds(100)
        clientTiming.reconnectMaxDelay = .seconds(1)
        let service = EngineService(configuration: EngineServiceConfiguration(
            binary: binary, dataDirOverride: dataDir, socketOverride: socket, environment: environment,
            protocolRange: protocolRange, bundleVersion: bundleVersion, agent: agent,
            client: ClientInfo(kind: .macApp, deviceName: "service test", appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing, clientTiming: clientTiming, rpcObserver: rpcObserver))
        addTeardownBlock { @MainActor in service.shutDown() }
        return service
    }

    var fastServiceTiming: EngineServiceConfiguration.Timing {
        var timing = EngineServiceConfiguration.Timing()
        timing.relaunchInitialDelay = .milliseconds(20)
        timing.relaunchMaxDelay = .milliseconds(80)
        timing.readyTimeout = .seconds(5)
        return timing
    }

    func engineScratchFolder() throws -> URL {
        var template = Array("/tmp/koes-XXXXXX".utf8CString)
        guard let made = mkdtemp(&template) else { throw TimedOut(what: "mkdtemp") }
        let url = URL(fileURLWithPath: String(cString: made), isDirectory: true).resolvingSymlinksInPath()
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        return url
    }

    func connectedRun(_ service: EngineService) -> EngineRunInfo? {
        if case .connected(let info) = service.state { return info }
        return nil
    }
}
