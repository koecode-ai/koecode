// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// Switching and forgetting the active host through `HostConnections`, the path
/// `iOSServices.switchToMac` and «Desvincular» take.
extension IOSClientScenarios {
    /// Connected to a first engine, switching to a second leaves `AppState` and the
    /// registries without anything of the first (no session, project, task or plan), and they
    /// fill with the second's.
    @MainActor
    func testSwitchingHostsLeavesNothingOfTheFirst() async throws {
        let first = try await HostFixture.make(on: try await startPlanEngine(), name: "Uno", in: self)
        let second = try await HostFixture.make(on: try await startPlanEngine(), name: "Dos", in: self)

        let appState = AppState()
        let active = HostConnections(appState: appState)
        addTeardownBlock { await active.connection?.stop() }

        let firstConnection = active.switchTo(try first.configuration(self))
        try await first.waitShown(in: appState, connection: firstConnection, by: self)

        let secondConnection = active.switchTo(try second.configuration(self))
        XCTAssertFalse(firstConnection === secondConnection, "a new host is a new connection")
        // At once: nothing of the first host is left, in AppState or in its registries.
        XCTAssertTrue(appState.sessions.isEmpty, "\(appState.sessions.keys)")
        XCTAssertTrue(appState.projects.isEmpty, "\(appState.projects.map(\.name))")
        XCTAssertNil(appState.activeSessionId)
        XCTAssertTrue(firstConnection.projectData.taskStore(for: .project(first.projectID)).tasks.isEmpty)
        XCTAssertNil(firstConnection.projectData.loadedPlans(of: first.projectID)?.boardData())

        try await second.waitShown(in: appState, connection: secondConnection, by: self)
        try await waitUntil(5, "the first host's connection closed") { !firstConnection.isConnected }

        // A while later still nothing of the first: no follower of it wrote into AppState.
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertNil(appState.sessions[first.sessionID], "the first host's session came back")
        XCTAssertFalse(appState.projects.contains { $0.id == first.projectID }, "the first host's project came back")
        // The second engine's sessions and no other: its agent's engine also runs Koe's.
        let secondSessions = try await second.sessionIDs(self)
        XCTAssertTrue(secondSessions.contains(second.sessionID))
        XCTAssertEqual(Set(appState.sessions.keys), secondSessions)
        XCTAssertEqual(appState.projects.map(\.id), [second.projectID])
        let tasks = secondConnection.projectData.taskStore(for: .project(second.projectID)).tasks
        XCTAssertEqual(tasks.map(\.title), ["tarea de Dos"])
        XCTAssertTrue(secondConnection.projectData.taskStore(for: .project(first.projectID)).tasks.isEmpty)
        XCTAssertNil(secondConnection.projectData.loadedPlans(of: first.projectID)?.boardData())
    }

    /// Forgetting the active host sends `device.unpair` before closing (the engine no
    /// longer lists the device), and the connection does not come back.
    @MainActor
    func testForgettingTheHostUnpairsAndDoesNotReconnect() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let appState = AppState()
        let active = HostConnections(appState: appState)
        addTeardownBlock { await active.connection?.stop() }

        let log = IOSTransportLog()
        var configuration = HostConnection.Configuration(primary: try endpoint(engine), identity: paired.device,
                                                         trust: .pinned(paired.engineCertificate),
                                                         client: Self.phoneInfo())
        configuration.wrapTransport = { inner in
            let transport = RecordingTransport(inner)
            log.append(transport)
            return transport
        }
        let connection = active.switchTo(configuration)
        let rpcs = SessionRPCLog()
        await connection.client.setRPCObserver(rpcs.observer)
        try await waitUntil(5, "connected") { connection.isConnected }

        let other = unixClient(engine, name: "forget other")
        try await connectOrFail(other, engine)
        let before = try await other.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(5)).devices
        XCTAssertTrue(before.contains { $0.deviceID == paired.deviceID }, "paired before: \(before.map(\.deviceID))")

        await active.forget()

        XCTAssertEqual(rpcs.count(RPCMethods.DeviceUnpair.name), 1, "\(rpcs.all.map(\.method))")
        XCTAssertFalse(connection.isConnected)
        let after = try await other.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(5)).devices
        XCTAssertFalse(after.contains { $0.deviceID == paired.deviceID }, "still paired: \(after.map(\.deviceID))")
        XCTAssertTrue(appState.sessions.isEmpty && appState.projects.isEmpty)

        // No reconnection, not even when the app comes back to the foreground.
        let transports = log.count
        connection.connectIfNeeded()
        try await Task.sleep(for: .seconds(3))
        XCTAssertEqual(log.count, transports, "a new transport after forgetting the host")
        XCTAssertFalse(connection.isConnected)
    }
}

/// One engine of a host-switching test (`startPlanEngine`): a paired test client, and a
/// project with a session, a task and a plan of steps its session's agent made.
@MainActor
struct HostFixture {
    let engine: EngineHarness
    let paired: IOSTestClient
    let project: KoeWire.Project
    let projectID: UUID
    let sessionID: UUID
    let planID: UUID

    static func make(on engine: EngineHarness, name: String, in test: IOSClientScenarios) async throws -> HostFixture {
        let paired = try await test.pairTestClient(engine, name: "iPhone de \(name)")
        let other = test.unixClient(engine, name: "\(name) data")
        try await test.connectOrFail(other, engine)
        let project = try await test.createProject("Proyecto \(name)", on: engine, with: other)
        let session = try await test.createSession("sesión de \(name)", in: project, with: other)
        _ = try await test.createTask("tarea de \(name)", area: nil, in: project, with: other)
        let planID = try await test.createPlan("plan de \(name)", by: session, in: project, with: other)
        await other.disconnect()
        return HostFixture(engine: engine, paired: paired, project: project,
                           projectID: try XCTUnwrap(EngineID.app(project.id)),
                           sessionID: try XCTUnwrap(EngineID.app(session.id)), planID: planID)
    }

    /// The sessions `session.list` of this engine has now.
    func sessionIDs(_ test: IOSClientScenarios) async throws -> Set<UUID> {
        let client = test.unixClient(engine, name: "sessions of \(project.name)")
        try await test.connectOrFail(client, engine)
        let list = try await client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
        await client.disconnect()
        return Set(list.compactMap { EngineID.app($0.id) })
    }

    func configuration(_ test: IOSClientScenarios) throws -> HostConnection.Configuration {
        HostConnection.Configuration(primary: try test.endpoint(engine), identity: paired.device,
                                     trust: .pinned(paired.engineCertificate),
                                     client: IOSClientScenarios.phoneInfo())
    }

    /// This host's session, project, task and plan, in `AppState` and the connection's registries.
    func waitShown(in appState: AppState, connection: HostConnection, by test: IOSClientScenarios) async throws {
        try await waitUntil(10, "\(project.name) and its session in AppState") {
            appState.sessions[sessionID] != nil && appState.projects.contains { $0.id == projectID }
        }
        let store = connection.projectData.taskStore(for: .project(projectID))
        try await waitUntil(5, "\(project.name)'s task in its store") { !store.tasks.isEmpty }
        connection.projectData.holdPlans(projectID)
        try await waitUntil(5, "\(project.name)'s plan on its board") {
            connection.projectData.loadedPlans(of: projectID)?.boardData().plans.contains { $0.id == planID } == true
        }
    }
}
