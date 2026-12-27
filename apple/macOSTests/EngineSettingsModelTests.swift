// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The model of the engine's section of the settings and the app's launch policy:
/// with no project on the engine it only reads the agent; «Reiniciar el motor ahora» sends
/// `engine.restart_when_idle {force: true}` and the engine comes back with another `boot_id`.
/// The agent is always the double; the restart runs on the harness's engine and is
/// skipped outside the oracle without an engine binary.
@MainActor
final class EngineSettingsModelTests: XCTestCase {
    private func service(binary: URL, dataDir: URL, socket: String, environment: [String: String],
                         agent: EngineAgentDouble, rpcObserver: EngineRPCObserver? = nil) -> EngineService {
        var timing = EngineServiceConfiguration.Timing()
        timing.readyTimeout = .seconds(5)
        var clientTiming = EngineClientConfiguration.Timing()
        clientTiming.reconnectInitialDelay = .milliseconds(100)
        clientTiming.reconnectMaxDelay = .seconds(1)
        let service = EngineService(configuration: EngineServiceConfiguration(
            binary: binary, dataDirOverride: dataDir, socketOverride: socket, environment: environment,
            agent: agent,
            client: ClientInfo(kind: .macApp, deviceName: "B2 settings", appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing, clientTiming: clientTiming, rpcObserver: rpcObserver))
        addTeardownBlock { @MainActor in service.shutDown() }
        return service
    }

    /// A service whose binary must never run: any launch would fail the assertions.
    private func idleService(agent: EngineAgentDouble) throws -> EngineService {
        var template = Array("/tmp/koes-XXXXXX".utf8CString)
        guard let made = mkdtemp(&template) else { throw TimedOut(what: "mkdtemp") }
        let folder = URL(fileURLWithPath: String(cString: made), isDirectory: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: folder) }
        return service(binary: URL(fileURLWithPath: "/usr/bin/false"), dataDir: folder,
                       socket: folder.appendingPathComponent("e.sock").path, environment: [:], agent: agent)
    }

    // MARK: Nothing uses the engine

    func testBeforeTheEngineIsUpTheSectionOnlyReadsTheAgent() throws {
        let agent = EngineAgentDouble(status: .notRegistered)
        let service = try idleService(agent: agent)
        let model = EngineSettingsModel(service: service)

        model.appeared()

        XCTAssertEqual(model.state, .unused)
        XCTAssertEqual(model.status, L10n.engineStateNotStarted)
        XCTAssertFalse(model.canRestart)
        XCTAssertNil(model.connectedInfo)
        XCTAssertNil(model.notice)
        XCTAssertEqual(model.agentStatusText, L10n.engineAgentNotRegistered)
        XCTAssertEqual(agent.registerCalls, 0)
        XCTAssertEqual(agent.unregisterCalls, 0)
        XCTAssertTrue(service.launchedPIDs.isEmpty)
        XCTAssertNil(service.client)
    }

    func testRestartIsRefusedWhileNotConnected() async throws {
        let agent = EngineAgentDouble(status: .requiresApproval)
        let service = try idleService(agent: agent)
        let failure = await EngineSettingsModel(service: service).restart()
        XCTAssertNotNil(failure)
        XCTAssertTrue(service.launchedPIDs.isEmpty)
        XCTAssertEqual(service.state, .unused)
    }

    func testTheSectionShowsTheApprovalNoticeAndOpensLoginItems() throws {
        let agent = EngineAgentDouble(status: .requiresApproval)
        let service = try idleService(agent: agent)
        // An engine not up yet: the notice belongs to a bring-up, so with nothing started it
        // is not shown, only the agent's status.
        let model = EngineSettingsModel(service: service)
        model.appeared()
        XCTAssertEqual(model.status, L10n.engineStateNotStarted)
        XCTAssertEqual(model.agentStatusText, L10n.engineAgentRequiresApproval)
        model.openLoginItems()
        XCTAssertEqual(agent.openLoginItemsCalls, 1)
        XCTAssertEqual(agent.registerCalls, 0)
    }

    // MARK: Texts

    func testStatesHaveTheirTexts() throws {
        let service = try idleService(agent: EngineAgentDouble())
        let model = EngineSettingsModel(service: service)
        XCTAssertEqual(EngineSettingsModel.reason(.binaryMissing(path: "/x/koecode")),
                       L10n.engineFailureBinaryMissing(path: "/x/koecode"))
        XCTAssertEqual(EngineSettingsModel.reason(.exitedRepeatedly(failures: 5, lastExit: .signaled(9))),
                       L10n.engineFailureExitedRepeatedly(failures: 5, lastExit: L10n.engineExitSignal(signal: 9)))
        XCTAssertFalse(L10n.engineExitCode(code: 1).hasPrefix("engine_"), "missing translation")
        XCTAssertEqual(model.modeText(.agent), L10n.engineModeAgent)
        XCTAssertEqual(model.modeText(.child), L10n.engineModeChild)
        for key in [L10n.engineStateUpdating,
                    L10n.engineStateAppTooOld, L10n.engineRestartConfirmMessage] {
            XCTAssertFalse(key.hasPrefix("engine_"), "missing translation: \(key)")
        }
    }

    // MARK: «Reiniciar el motor ahora»

    func testRestartNowBringsTheEngineBackWithAnotherBootID() async throws {
        try EngineHarness.require()
        let harness = try EngineHarness()
        addTeardownBlock { harness.shutDown() }
        let rpcs = VersionRPCLog()
        let agent = EngineAgentDouble(status: .requiresApproval)
        let service = service(binary: harness.binary, dataDir: harness.dataDir, socket: harness.socketPath,
                              environment: harness.environment, agent: agent, rpcObserver: rpcs.observer)

        await service.prepareAtLaunch()
        let model = EngineSettingsModel(service: service)
        guard let before = model.connectedInfo, let child = service.child else {
            return XCTFail("not connected: \(service.state)")
        }
        XCTAssertEqual(model.status, L10n.engineStateConnected)
        XCTAssertEqual(before.mode, .child)
        XCTAssertTrue(model.canRestart)
        XCTAssertTrue(model.showsApprovalButton)
        XCTAssertEqual(model.notice, L10n.engineNoticeRequiresApproval)

        let failure = await model.restart()
        XCTAssertNil(failure)
        XCTAssertEqual(rpcs.restarts.last?["force"], .bool(true))
        let status = await child.waitForExit(within: .seconds(10))
        XCTAssertEqual(status, .exited(EngineExitStatus.restartCode))
        try await waitUntil(10, "the restarted engine") {
            guard let now = model.connectedInfo else { return false }
            return now.bootID != before.bootID
        }
        XCTAssertEqual(service.launchedPIDs.count, 2)
        XCTAssertTrue(model.canRestart)
        XCTAssertEqual(agent.registerCalls, 0)
    }
}
