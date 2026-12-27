// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// `HostConnection` keeping the iPhone on its Mac, and the projects and sessions it puts into
/// `AppState`.
extension IOSClientScenarios {
    func testLargeCompressedReplyKeepsTheSameConnection() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let local = unixClient(engine, name: "Setup")
        try await connectOrFail(local, engine)
        let project = try await createProject("Compressed", on: engine, with: local)
        let file = engine.root.appendingPathComponent("projects/Compressed/payload.txt")
        var text = ""
        for i in 0..<26000 {
            let value = UInt64(i) &* 0x9e3779b97f4a7c15
            text += "\(i) src/\(String(value, radix: 16)).go\n"
        }
        try Data(text.utf8).write(to: file)

        let log = IOSTransportLog()
        let phone = tcpClient(primary: try endpoint(engine), identity: paired.device,
                              trust: .pinned(paired.engineCertificate), log: log, capabilities: [.deflate])
        try await connectOrFail(phone, engine)
        let before = await phone.state
        let result = try await phone.call(RPCMethods.FilesRead.self, .init(projectID: project.id, path: file.path))
        XCTAssertTrue(result.content == text)
        let transport = try XCTUnwrap(log.last)
        XCTAssertGreaterThan(transport.largestCompressedFrame, 200 * 1024)
        _ = try await phone.call(RPCMethods.EnginePing.self, .init())
        let after = await phone.state
        XCTAssertTrue(after.isConnected)
        XCTAssertEqual(before.info?.clientID, after.info?.clientID)
        XCTAssertEqual(log.count, 1)
    }

    func testLargeRepliesWhilePinging() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let log = IOSTransportLog()
        let phone = tcpClient(primary: try endpoint(engine), identity: paired.device,
                              trust: .pinned(paired.engineCertificate), log: log)
        try await connectOrFail(phone, engine)
        let project = try await createProject("Transfers", on: engine, with: phone)
        let file = engine.root.appendingPathComponent("projects/Transfers/payload.txt")
        let transport = try XCTUnwrap(log.last)
        let pings = Task {
            var count = 0
            while !Task.isCancelled {
                try await transport.ping()
                count += 1
            }
            return count
        }
        defer { pings.cancel() }
        for index in 0..<6 {
            let text = String(repeating: "fragment-\(index)-", count: 30000)
            try Data(text.utf8).write(to: file)
            let result = try await phone.call(RPCMethods.FilesRead.self, .init(projectID: project.id, path: file.path))
            XCTAssertTrue(result.content == text, "corrupt file reply \(index)")
        }
        pings.cancel()
        let count = try await pings.value
        XCTAssertGreaterThan(count, 1)
        XCTAssertEqual(log.count, 1)
    }

    @MainActor
    func testWrongKeyOnlyEliminatesItsDestination() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let other = try IOSTestIdentity.make(commonName: "Other", in: engine.root)
        let peer = try await FakeTunnelEngine.start(identity: other)
        defer { peer.stop() }
        let good = try endpoint(engine)
        for bridge in [false, true] {
            var config = HostConnection.Configuration(primary: peer.endpoint, fallback: bridge ? nil : good,
                identity: paired.device, trust: .pinned(paired.engineCertificate), client: Self.phoneInfo())
            if bridge { config.tunnel = FakeEngineTunnel(port: good.port) }
            let host = HostConnection(configuration: config, appState: nil)
            let state = await host.connect()
            XCTAssertTrue(state.isConnected)
            if bridge {
                // The authenticated tunnel reports its route after the connection is usable.
                try await waitUntil(5, "the bridge reports a direct Tailcat path") {
                    host.connectionPath == .tailcatDirect
                }
            } else {
                XCTAssertEqual(host.connectionPath, .lan)
            }
            await host.stop()
        }
        XCTAssertGreaterThanOrEqual(peer.accepted, 2)
        XCTAssertTrue(peer.clientCertificates.isEmpty)
        XCTAssertTrue(peer.requests.isEmpty)
        XCTAssertEqual(peer.bytesReceived, 0)
    }

    /// With nobody listening on the primary host, `HostConnection` ends up connected
    /// through the fallback in less than 8 s, having tried the primary first.
    @MainActor
    func testFallsBackToTheSecondHost() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let deadPort = try XCTUnwrap(UInt16(exactly: try EngineHarness.freeLoopbackPort()))
        let dead = EngineTCPEndpoint(host: "127.0.0.1", port: deadPort)
        XCTAssertFalse(EngineHarness.connects(loopbackPort: Int(deadPort)), "nobody listens on the primary")

        let log = IOSTransportLog()
        let connection = hostConnection(primary: dead, fallback: try endpoint(engine), identity: paired.device,
                                        trust: .pinned(paired.engineCertificate), log: log)
        let started = Date()
        let state = await connection.connect()
        let elapsed = Date().timeIntervalSince(started)
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        XCTAssertLessThan(elapsed, 8, "the fallback took \(elapsed) s")
        let transport = try XCTUnwrap(log.last?.inner)
        XCTAssertEqual(log.all.first?.inner.endpoint, dead, "the primary host is tried first")
        XCTAssertEqual(transport.connectedEndpoint, try endpoint(engine))
    }

    /// Every host is tried in order: two where nobody listens give way to the third, the
    /// engine's, as a pairing link with several hosts is dialled.
    @MainActor
    func testTriesEveryHostInOrder() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        var dead: [EngineTCPEndpoint] = []
        while dead.count < 2 {
            let port = try XCTUnwrap(UInt16(exactly: try EngineHarness.freeLoopbackPort()))
            let endpoint = EngineTCPEndpoint(host: "127.0.0.1", port: port)
            if !dead.contains(endpoint), endpoint != (try self.endpoint(engine)) { dead.append(endpoint) }
        }
        let targets = dead + [try endpoint(engine)]
        var config = HostConnection.Configuration(direct: targets, identity: paired.device,
            trust: .pinned(paired.engineCertificate), client: Self.phoneInfo())
        let log = IOSTransportLog()
        config.wrapTransport = { inner in
            let transport = RecordingTransport(inner)
            log.append(transport)
            return transport
        }
        let host = HostConnection(configuration: config, appState: nil)
        let state = await host.connect()
        XCTAssertTrue(state.isConnected)
        XCTAssertEqual(log.all.map { $0.inner.endpoint }, targets)
        XCTAssertEqual(log.last?.inner.connectedEndpoint, try endpoint(engine))
        await host.stop()
    }

    /// The engine killed and started again on the same data and port; `HostConnection`
    /// reconnects (a new transport per try) within 5 s of the port accepting, and `AppState`
    /// has the same sessions again.
    @MainActor
    func testReconnectsAfterTheEngineRestartsOnTheSamePort() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "restart other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Reinicio", on: engine, with: other)
        _ = try await createSession("uno", in: project, with: other)
        _ = try await createSession("dos", in: project, with: other)
        await other.disconnect()

        let appState = AppState()
        let log = IOSTransportLog()
        let connection = try hostConnection(engine, paired, appState: appState, log: log)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        let before = try await sessionIDs(on: engine)
        try await waitUntil(5, "AppState has the engine's sessions") { Set(appState.sessions.keys) == before }
        let port = engine.port

        try engine.kill()
        try await waitUntil(5, "the connection notices the engine is gone") { !connection.isConnected }
        let transportsWhileDown = log.count
        try engine.start(reusingPort: true)
        XCTAssertEqual(engine.port, port, "the same port")
        try await ensureTCPListening(engine)
        let portOpen = Date()
        try await waitUntil(5, "reconnected within 5 s of the port accepting") { connection.isConnected }
        let reconnectedIn = Date().timeIntervalSince(portOpen)
        XCTAssertLessThan(reconnectedIn, 5)
        XCTAssertGreaterThan(log.count, transportsWhileDown, "a new transport for the new try")
        let all = log.all
        XCTAssertEqual(Set(all.map { ObjectIdentifier($0.inner) }).count, all.count, "one transport per try")

        let after = try await sessionIDs(on: engine)
        XCTAssertEqual(after, before, "the engine kept its sessions")
        try await waitUntil(5, "AppState has the same sessions again") { Set(appState.sessions.keys) == after }
    }

    /// The engine's project and its two sessions are in `AppState` with the id,
    /// name, project, role, status and activity of `session.list`, without doubling by the case
    /// of an id; what another client creates, changes or deletes shows within 2 s.
    @MainActor
    func testProjectsAndSessionsFollowTheEngine() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "other")
        try await connectOrFail(other, engine)
        let project = try await createProject("P", on: engine, with: other)
        let first = try await createSession("uno", in: project, with: other)
        let second = try await createSession("dos", in: project, with: other)

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        let projectID = try XCTUnwrap(EngineID.app(project.id))

        try await waitUntil(5, "AppState has P") { appState.projects.contains { $0.id == projectID } }
        let shown = try XCTUnwrap(appState.projects.first { $0.id == projectID })
        XCTAssertEqual(shown.name, "P")
        XCTAssertEqual(shown.rootDirectory, project.rootDirectory)
        // The projects and the session list are two loads: the list may land a moment later.
        try await waitUntil(5, "AppState has the session list") { appState.hasSessionList }

        // The sessions move (starting → running) while the agent starts: compare until both agree.
        var mismatch = ""
        do {
            try await waitUntil(10, "AppState's sessions as session.list") {
                let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
                mismatch = Self.mismatch(appState.sessions, list)
                return mismatch.isEmpty
            }
        } catch {
            return XCTFail("\(error): \(mismatch)")
        }
        for created in [first, second] {
            let id = try XCTUnwrap(EngineID.app(created.id))
            XCTAssertEqual(appState.sessions[id]?.projectId, projectID)
            XCTAssertNotNil(EngineID.app(created.id.uppercased()).flatMap { appState.sessions[$0] },
                            "the id in either case names the same session")
        }

        // Another client creates a session.
        let third = try await createSession("tres", in: project, with: other)
        let thirdID = try XCTUnwrap(EngineID.app(third.id))
        try await waitUntil(2, "the new session in AppState") { appState.sessions[thirdID]?.name == "tres" }

        // … changes one (its web view).
        let firstID = try XCTUnwrap(EngineID.app(first.id))
        let url = "http://localhost:4321/demo"
        _ = try await other.call(RPCMethods.SessionSetWebView.self,
                                 .init(sessionID: first.id, webView: WebView(url: url, title: "Demo page")),
                                 timeout: .seconds(5))
        try await waitUntil(2, "the web view in AppState") {
            appState.sessions[firstID]?.webViewURL?.absoluteString == url
        }
        XCTAssertEqual(appState.sessions[firstID]?.webViewTitle, "Demo page")

        // … deletes one.
        let secondID = try XCTUnwrap(EngineID.app(second.id))
        _ = try await other.call(RPCMethods.SessionDelete.self, .init(sessionID: second.id), timeout: .seconds(10))
        try await waitUntil(2, "the deleted session gone from AppState") { appState.sessions[secondID] == nil }

        // … and creates a project.
        let otherProject = try await createProject("Q", on: engine, with: other)
        let otherProjectID = try XCTUnwrap(EngineID.app(otherProject.id))
        try await waitUntil(2, "the new project in AppState") {
            appState.projects.contains { $0.id == otherProjectID }
        }

        let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
        XCTAssertEqual(appState.sessions.count, list.count, "no session twice")
    }

    // MARK: Helpers

    /// What differs between `AppState.sessions` and the engine's list; empty when they agree.
    @MainActor
    static func mismatch(_ sessions: [UUID: SessionSnapshot], _ list: [KoeWire.Session]) -> String {
        var problems: [String] = []
        if sessions.count != list.count { problems.append("\(sessions.count) in AppState, \(list.count) in the engine") }
        for session in list {
            guard let id = EngineID.app(session.id), let shown = sessions[id] else {
                problems.append("\(session.name) missing")
                continue
            }
            let running = session.status == .running
            let activity: SessionActivity = running ? session.activity : .idle
            let expected: [(String, AnyHashable, AnyHashable)] = [
                ("name", session.name, shown.name),
                ("project", session.projectID.flatMap(EngineID.app), shown.projectId),
                ("role", session.isOrchestrator || session.role == .orchestrator, shown.isOrchestrator),
                ("running", session.status != .stopped, shown.isRunning),
                ("starting", session.status == .starting, shown.isSessionStarting),
                ("ready", running && activity != .waitingFolderTrust, shown.isSessionReady),
                ("working", activity == .working || activity == .compacting || activity == .waitingPermission
                    || activity == .waitingDialog, shown.isProcessing),
                ("permission", running && session.pendingPermission != nil, shown.isWaitingPermission),
            ]
            for (field, engineValue, appValue) in expected where engineValue != appValue {
                problems.append("\(session.name).\(field): engine \(engineValue), AppState \(appValue)")
            }
        }
        return problems.joined(separator: "; ")
    }

    /// An engine that runs the fake claude with `script` (by default one echo per prompt).
    func agentEngineOptions(_ script: SessionAgentScript = SessionAgentScript()) throws -> EngineHarness.Options {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-ios-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        let scriptURL = dir.appendingPathComponent("script.json")
        try script.write(to: scriptURL)
        var options = EngineHarness.Options()
        options.fakeClaudeScript = scriptURL
        options.requiresFakeClaude = true
        return options
    }

    func createProject(_ name: String, on engine: EngineHarness, with client: EngineClient) async throws -> KoeWire.Project {
        let root = engine.root.appendingPathComponent("projects/\(name)", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        return try await client.call(RPCMethods.ProjectCreate.self, .init(name: name, rootDirectory: root.path),
                                     timeout: .seconds(10)).project
    }

    func createSession(_ name: String, in project: KoeWire.Project,
                       with client: EngineClient) async throws -> KoeWire.Session {
        try await client.call(RPCMethods.SessionCreate.self, .init(projectID: project.id, name: name),
                              timeout: .seconds(10)).session
    }

    /// The ids of `session.list`, over a connection of its own.
    func sessionIDs(on engine: EngineHarness) async throws -> Set<UUID> {
        let client = unixClient(engine, name: "session list")
        try await connectOrFail(client, engine)
        defer { Task { await client.disconnect() } }
        let list = try await client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
        return Set(list.sessions.compactMap { EngineID.app($0.id) })
    }
}
