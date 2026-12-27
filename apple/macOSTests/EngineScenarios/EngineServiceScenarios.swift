// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The harness plays launchd when the agent double is enabled.
@MainActor
extension EngineScenarios {
    /// `.notRegistered`: `register()` once, then whatever status it left; a relaunch does not
    /// register again.
    func testNotRegisteredRegistersOnceAndGoesOn() async throws {
        let harness = try serviceHarness()
        let agent = EngineAgentDouble(status: .notRegistered)
        agent.statusAfterRegister = .requiresApproval
        let service = makeService(on: harness, agent: agent)

        _ = try await service.engine()
        XCTAssertEqual(agent.registerCalls, 1)
        XCTAssertEqual(service.runMode, .child)
        XCTAssertEqual(service.agentNotice, .requiresApproval)

        agent.status = .notRegistered
        guard let before = connectedRun(service), let pid = service.child?.pid else {
            return XCTFail("not connected: \(service.state)")
        }
        Darwin.kill(pid, SIGKILL)
        try await serviceWaitUntil(5, "the relaunched engine") {
            self.connectedRun(service).map { $0.bootID != before.bootID } ?? false
        }
        XCTAssertEqual(agent.registerCalls, 1, "register() once per run")
        XCTAssertEqual(agent.unregisterCalls, 0)
    }

    /// `.notRegistered` that `register()` turns `.enabled`: the agent's engine (the harness
    /// plays launchd), no child.
    func testNotRegisteredThatRegistersEnabledUsesTheAgent() async throws {
        let harness = try serviceHarness()
        let agent = EngineAgentDouble(status: .notRegistered)
        agent.statusAfterRegister = .enabled
        let service = makeService(on: harness, agent: agent)

        async let request = service.engine()
        try await Task.sleep(for: .milliseconds(300))
        try harness.start()
        _ = try await request

        XCTAssertEqual(agent.registerCalls, 1)
        XCTAssertEqual(service.launchedPIDs, [])
        XCTAssertEqual(service.runMode, .agent)
        XCTAssertEqual(connectedRun(service)?.mode, .agent)
        XCTAssertNil(service.agentNotice)
    }

    /// `.notFound`, what macOS says of an agent it has never had a record of (a new install), is
    /// registered like `.notRegistered`: the engine runs as the agent, not as a child that would
    /// stop with the app.
    func testNeverRegisteredReadsAsNotFoundAndRegisters() async throws {
        let harness = try serviceHarness()
        let agent = EngineAgentDouble(status: .notFound)
        agent.statusAfterRegister = .enabled
        let service = makeService(on: harness, agent: agent)

        async let request = service.engine()
        try await Task.sleep(for: .milliseconds(300))
        try harness.start()
        _ = try await request

        XCTAssertEqual(agent.registerCalls, 1)
        XCTAssertEqual(service.launchedPIDs, [])
        XCTAssertEqual(connectedRun(service)?.mode, .agent)
        XCTAssertNil(service.agentNotice)
    }

    /// `.enabled`: only connects to the agent's socket, waiting for launchd to bring it up.
    func testEnabledOnlyConnectsToTheAgentsSocket() async throws {
        let harness = try serviceHarness()
        let agent = EngineAgentDouble(status: .enabled)
        let service = makeService(on: harness, agent: agent)

        async let request = service.engine()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(service.state, .starting(.agent))
        try harness.start()
        let client = try await request

        XCTAssertEqual(service.launchedPIDs, [])
        XCTAssertNil(service.child)
        XCTAssertEqual(connectedRun(service)?.mode, .agent)
        XCTAssertNil(service.agentNotice)
        XCTAssertEqual(agent.registerCalls, 0)
        _ = try await client.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5))
    }

    func testNotFoundRunsAChildWithItsNotice() async throws {
        let harness = try serviceHarness()
        let agent = EngineAgentDouble(status: .notFound)
        agent.registerError = EngineAgentDouble.RegisterFailure(description: "No such file")
        let service = makeService(on: harness, agent: agent)

        _ = try await service.engine()
        XCTAssertEqual(service.launchedPIDs.count, 1)
        XCTAssertEqual(connectedRun(service)?.mode, .child)
        XCTAssertEqual(service.agentNotice, .notFound)
        XCTAssertEqual(agent.registerCalls, 1)
    }

    func testAFailedRegisterRunsAChildWithTheError() async throws {
        let harness = try serviceHarness()
        let agent = EngineAgentDouble(status: .notRegistered)
        agent.registerError = EngineAgentDouble.RegisterFailure(description: "Operation not permitted")
        let service = makeService(on: harness, agent: agent)

        _ = try await service.engine()
        XCTAssertEqual(agent.registerCalls, 1)
        XCTAssertEqual(service.launchedPIDs.count, 1)
        XCTAssertEqual(connectedRun(service)?.mode, .child)
        XCTAssertEqual(service.agentNotice, .registrationFailed("Operation not permitted"))
    }

    // MARK: Approval while running as a child

    /// The agent gets approved while the engine runs as a child: the child is asked to
    /// restart when idle (it exits with the restart code, so no `force`), is not launched
    /// again, and the service connects to the agent's engine.
    func testApprovalHandsTheChildOverToTheAgent() async throws {
        let harness = try serviceHarness()
        let agent = EngineAgentDouble(status: .requiresApproval)
        let service = makeService(on: harness, agent: agent)
        let client = try await service.engine()
        guard let before = connectedRun(service), let child = service.child else {
            return XCTFail("not connected: \(service.state)")
        }

        // Nothing changes while the agent is still pending.
        service.refreshAgent()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertTrue(child.isRunning)

        agent.status = .enabled
        service.refreshAgent()
        XCTAssertNil(service.agentNotice)
        let status = await child.waitForExit(within: .seconds(10))
        XCTAssertEqual(status, .exited(EngineExitStatus.restartCode))
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(service.launchedPIDs.count, 1, "the child is not launched again")
        XCTAssertEqual(service.state, .starting(.agent))

        try harness.start()
        try await serviceWaitUntil(10, "the agent's engine") {
            guard let now = self.connectedRun(service) else { return false }
            return now.mode == .agent && now.bootID != before.bootID
        }
        XCTAssertEqual(service.runMode, .agent)
        XCTAssertNil(service.child)
        XCTAssertEqual(service.launchedPIDs.count, 1)
        XCTAssertEqual(agent.registerCalls, 0)
        let again = try await service.engine()
        XCTAssertTrue(again === client)
        _ = try await client.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5))
    }

    // MARK: Fixtures (the version scenarios use them too)

    /// The harness's folders and environment, its engine not started.
    func serviceHarness() throws -> EngineHarness {
        let harness = try EngineHarness(configuration: configuration)
        addTeardownBlock { harness.shutDown() }
        return harness
    }

    func serviceWaitUntil(_ seconds: Double, _ what: String,
                      _ condition: @escaping () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(seconds)
        while !condition() {
            if Date() >= deadline { throw TimedOut(what: what) }
            try await Task.sleep(for: .milliseconds(20))
        }
    }
}
