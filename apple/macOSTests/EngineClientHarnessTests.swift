// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The KoeWire client core against a real engine: the handshake, typed calls and errors, the session
/// mirror, and reconnection with resync. Every engine comes from the test harness, never
/// launched here. Only methods both
/// roles of the test host (`cli` or `mac_app`) may call.
final class EngineClientHarnessTests: XCTestCase {
    private func client(for engine: EngineHarness,
                        timing: EngineClientConfiguration.Timing = .init(),
                        transports: TransportBox? = nil) -> EngineClient {
        var onCreate: (@Sendable (EngineUnixTransport) -> Void)?
        if let transports { onCreate = { transports.append($0) } }
        return EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: engine.socketPath, onCreate: onCreate),
            client: ClientInfo(kind: .macApp, deviceName: "client tests", appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing))
    }

    /// `auth_status` → hello (MessagePack) → welcome over the Unix transport.
    func testHandshakeAgainstTheEngine() async throws {
        let engine = try EngineHarness.start(for: self)
        let client = client(for: engine)
        let state = await client.connect()
        guard case .connected(let info) = state else {
            return XCTFail("not connected: \(state)\n\(engine.logSinceStart())")
        }
        XCTAssertTrue(info.authenticated)
        XCTAssertFalse(info.engineID.isEmpty)
        XCTAssertFalse(info.clientID.isEmpty)
        XCTAssertNotNil(info.bootID)
        XCTAssertGreaterThanOrEqual(info.lastSeq, 0)
        XCTAssertGreaterThan(info.maxFrameBytes, 0)
        XCTAssertFalse(info.engineAppVersion.isEmpty)
        XCTAssertEqual(info.authStatus.protocolVersion, Int64(KoeWire.KoeProtocol.version))
        _ = info.capabilities

        await client.disconnect()
        let after = await client.state
        XCTAssertEqual(after, .disconnected(nil))
        XCTAssertTrue(engine.isRunning)
    }

    /// `engine.ping` and `engine.info` return their typed results.
    func testPingAndInfoReturnTypedResults() async throws {
        let engine = try EngineHarness.start(for: self)
        let client = client(for: engine)
        let state = await client.connect()
        guard let info = state.info else { return XCTFail("not connected: \(state)") }

        let before = Int64(Date().timeIntervalSince1970 * 1000)
        let pong = try await client.call(RPCMethods.EnginePing.self, .init(), timeout: .seconds(5))
        XCTAssertGreaterThan(pong.ts, before - 60_000)

        let engineInfo = try await client.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5))
        XCTAssertEqual(engineInfo.engine.engineID, info.engineID)
        await client.disconnect()
    }

    /// An engine error reaches the caller as `.engine` with its code, not as a result.
    /// For an unknown id `session.close` answers `conflict` («session: not running»,
    /// `session.Manager.Close` checks the live sessions only) and `session.delete` answers
    /// `not_found`.
    func testEngineErrorsReachTheCallerWithTheirCode() async throws {
        let engine = try EngineHarness.start(for: self)
        let client = client(for: engine)
        let records = RecordBox()
        await client.setRPCObserver { records.append($0) }
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")

        let id = UUID().uuidString.lowercased()
        do {
            _ = try await client.call(RPCMethods.SessionDelete.self, .init(sessionID: id), timeout: .seconds(5))
            XCTFail("session.delete of an unknown session succeeded")
        } catch EngineRPCError.engine(let error) {
            XCTAssertEqual(error.code, .notFound, "\(error)")
            if let detail = error.detail { XCTAssertFalse(detail.code.isEmpty) }
        }
        do {
            _ = try await client.call(RPCMethods.SessionClose.self, .init(sessionID: id), timeout: .seconds(5))
            XCTFail("session.close of an unknown session succeeded")
        } catch EngineRPCError.engine(let error) {
            XCTAssertTrue([RPCErrorCode.notFound, .conflict].contains(error.code), "\(error)")
        }
        XCTAssertEqual(records.records.map(\.method), ["session.delete", "session.close"])
        let after = await client.state
        XCTAssertTrue(after.isConnected)
        await client.disconnect()
    }

    // MARK: Session mirror

    /// An engine for the tests that create a session and need nothing of its agent. An engine
    /// that finds no agent creates none (`unavailable`), so outside the oracle this one gets the
    /// harness's stand-in claude: the session is created and its agent ends at once.
    private func engineThatCreatesSessions() throws -> EngineHarness {
        var options = EngineHarness.Options()
        options.standInClaude = true
        return try EngineHarness.start(options, for: self)
    }

    /// Polls until the mirror equals a fresh `session.list` (the engine may still be
    /// patching the session, so one list is not enough).
    @MainActor
    private func waitUntilMirrorMatchesList(_ mirror: EngineSessionMirror, _ client: EngineClient,
                                            _ what: String, within seconds: Double = 2,
                                            also: () -> Bool = { true }) async throws {
        let deadline = Date().addingTimeInterval(seconds)
        var last: [String: KoeWire.Session] = [:]
        while true {
            guard let list = try? await client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)) else {
                // Not connected again yet.
                if Date() >= deadline { throw TimedOut(what: what) }
                try await Task.sleep(for: .milliseconds(20))
                continue
            }
            last = Dictionary(uniqueKeysWithValues: list.sessions.map { ($0.id, $0) })
            if also() && mirror.sessions == last { return }
            if Date() >= deadline {
                XCTFail("\(what): mirror \(mirror.sessions) != session.list \(last)")
                throw TimedOut(what: what)
            }
            try await Task.sleep(for: .milliseconds(20))
        }
    }

    /// A session of a project in the test's folder: created, given a web page and then none,
    /// and deleted; the mirror follows each step and matches `session.list`. The engine's
    /// `session.create` ignores the `shell` kind the call sends and makes an `agent` session
    /// (`session.Manager.Create`), and the mirror is checked against whatever the engine made.
    /// Its agent ends at once here (the harness's stand-in claude), which only adds status
    /// patches for the mirror to follow.
    @MainActor
    func testMirrorFollowsASessionThroughItsLife() async throws {
        let engine = try engineThatCreatesSessions()
        let client = client(for: engine)
        let state = await client.connect()
        guard state.isConnected else { return XCTFail("not connected: \(state)\n\(engine.logSinceStart())") }
        let mirror = EngineSessionMirror(client: client)
        try await waitUntil(5, "the mirror loads") { mirror.isLoaded }

        let folder = engine.root.appendingPathComponent("project-demo", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let project = try await client.call(RPCMethods.ProjectCreate.self,
                                            .init(name: "Demo", rootDirectory: folder.path), timeout: .seconds(5)).project

        // Created → in the mirror within 2 s, with the engine's id, rev, project and kind.
        let created = try await client.call(RPCMethods.SessionCreate.self,
                                            .init(projectID: project.id, name: "demo-session", kind: .shell),
                                            timeout: .seconds(10)).session
        let id = created.id
        try await waitUntil(2, "the new session in the mirror") { mirror.sessions[id] != nil }
        try await waitUntilMirrorMatchesList(mirror, client, "the new session")
        let mirrored = try XCTUnwrap(mirror.sessions[id])
        XCTAssertEqual(mirrored.projectID, project.id)
        XCTAssertEqual(mirrored.kind, created.kind)
        XCTAssertGreaterThanOrEqual(mirrored.rev, created.rev)

        // A web page (changes), then none (unset), at the engine's rev.
        let page = WebView(url: "http://localhost:4321/", title: "Demo")
        _ = try await client.call(RPCMethods.SessionSetWebView.self, .init(sessionID: id, webView: page),
                                  timeout: .seconds(5))
        try await waitUntilMirrorMatchesList(mirror, client, "the web page") { mirror.sessions[id]?.webView == page }
        let revWithPage = try XCTUnwrap(mirror.sessions[id]).rev

        _ = try await client.call(RPCMethods.SessionSetWebView.self, .init(sessionID: id), timeout: .seconds(5))
        try await waitUntilMirrorMatchesList(mirror, client, "no web page") {
            mirror.sessions[id] != nil && mirror.sessions[id]?.webView == nil
        }
        XCTAssertGreaterThan(try XCTUnwrap(mirror.sessions[id]).rev, revWithPage)

        // Deleted → gone, and the mirror equals a fresh list.
        _ = try await client.call(RPCMethods.SessionDelete.self, .init(sessionID: id), timeout: .seconds(10))
        try await waitUntil(2, "the session gone from the mirror") { mirror.sessions[id] == nil }
        try await waitUntilMirrorMatchesList(mirror, client, "after deleting")

        mirror.stop()
        await client.disconnect()
    }

    // MARK: Reconnection and resync

    /// A project and a session of it, created through `client`, and seen by `mirror`.
    @MainActor
    private func makeSession(_ engine: EngineHarness, _ client: EngineClient,
                             _ mirror: EngineSessionMirror) async throws -> String {
        let folder = engine.root.appendingPathComponent("project-demo-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let project = try await client.call(RPCMethods.ProjectCreate.self,
                                            .init(name: "Demo", rootDirectory: folder.path), timeout: .seconds(5)).project
        let session = try await client.call(RPCMethods.SessionCreate.self,
                                            .init(projectID: project.id, name: "demo-session", kind: .shell),
                                            timeout: .seconds(10)).session
        try await waitUntil(2, "the new session in the mirror") { mirror.sessions[session.id] != nil }
        return session.id
    }

    /// The connection is cut without a close while a second connection changes the
    /// session; the first reconnects, resyncs (no gap, at least one event replayed) and its
    /// mirror has the change without a new `session.list`.
    @MainActor
    func testCutConnectionResyncsTheChangeMadeMeanwhile() async throws {
        let engine = try engineThatCreatesSessions()
        var timing = EngineClientConfiguration.Timing()
        // Long enough for the second connection to make its change while the first is down.
        timing.reconnectInitialDelay = .seconds(1)
        timing.reconnectMaxDelay = .seconds(1)
        let transports = TransportBox()
        let first = client(for: engine, timing: timing, transports: transports)
        let second = client(for: engine)
        let firstState = await first.connect()
        let secondState = await second.connect()
        guard firstState.isConnected, secondState.isConnected else {
            return XCTFail("not connected: \(firstState) / \(secondState)\n\(engine.logSinceStart())")
        }
        let mirror = EngineSessionMirror(client: first)
        try await waitUntil(5, "the mirror loads") { mirror.isLoaded }
        let id = try await makeSession(engine, second, mirror)
        try await waitUntilMirrorMatchesList(mirror, first, "the new session")

        let records = RecordBox()
        await first.setRPCObserver { records.append($0) }
        let resyncs = StreamProbe(await first.streams([.resyncComplete]))
        XCTAssertEqual(transports.count, 1)
        transports.last?.cutForTesting()
        try await within(2, "the cut seen") {
            while await first.state.isConnected { try await Task.sleep(for: .milliseconds(2)) }
        }

        let page = WebView(url: "http://localhost:4321/resync", title: "Resync")
        _ = try await second.call(RPCMethods.SessionSetWebView.self, .init(sessionID: id, webView: page),
                                  timeout: .seconds(5))
        let stillDown = await first.state.isConnected
        XCTAssertFalse(stillDown, "the first connection came back before the change: nothing to replay")

        let done = try await resyncs.next(within: 5, "resync_complete")
        guard case .resyncComplete(let complete)? = done else { return XCTFail("\(String(describing: done))") }
        XCTAssertFalse(complete.gap)
        XCTAssertGreaterThanOrEqual(complete.replayed, 1)
        XCTAssertEqual(transports.count, 2)
        try await waitUntil(2, "the replayed change in the mirror") { mirror.sessions[id]?.webView == page }
        XCTAssertFalse(records.records.contains { $0.method == RPCMethods.SessionList.name },
                       "the mirror reloaded: \(records.records.map(\.method))")
        await first.setRPCObserver(nil)
        try await waitUntilMirrorMatchesList(mirror, first, "after the resync")

        mirror.stop()
        await first.disconnect()
        await second.disconnect()
    }

    /// The engine is killed (SIGKILL) and started again on the same data
    /// and socket; the core reconnects, sees another boot, tells consumers to reload, and the
    /// mirror matches `session.list`, with the same sessions, within 5 s of the socket
    /// accepting connections.
    @MainActor
    func testEngineRestartReconnectsReloadsAndKeepsTheSessions() async throws {
        let engine = try engineThatCreatesSessions()
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(100)
        timing.reconnectMaxDelay = .milliseconds(500)
        let client = client(for: engine, timing: timing)
        let state = await client.connect()
        guard let before = state.info, state.isConnected else {
            return XCTFail("not connected: \(state)\n\(engine.logSinceStart())")
        }
        let mirror = EngineSessionMirror(client: client)
        try await waitUntil(5, "the mirror loads") { mirror.isLoaded }
        let id = try await makeSession(engine, client, mirror)
        try await waitUntilMirrorMatchesList(mirror, client, "the new session")
        let idsBefore = Set(mirror.sessions.keys)
        XCTAssertTrue(idsBefore.contains(id))
        let lifecycle = StreamProbe(await client.lifecycle())

        try engine.kill()
        try engine.start()
        let up = Date()

        var notices: [EngineLifecycleEvent] = []
        while !notices.contains(where: { if case .reloadNeeded = $0 { return true } else { return false } }) {
            guard let notice = try await lifecycle.next(within: 5, "the reload notice") else { break }
            notices.append(notice)
        }
        let after = await client.state
        XCTAssertNotEqual(after.info?.bootID, before.bootID, "the restarted engine kept its boot_id")
        try await waitUntilMirrorMatchesList(mirror, client, "after the restart", within: 5) {
            Set(mirror.sessions.keys) == idsBefore
        }
        XCTAssertLessThan(Date().timeIntervalSince(up), 5, "mirror back within 5 s")
        XCTAssertEqual(Set(mirror.sessions.keys), idsBefore)

        mirror.stop()
        await client.disconnect()
    }
}

/// The Unix transports a client opened, oldest first (to cut the live one).
final class TransportBox: @unchecked Sendable {
    private let lock = NSLock()
    private var transports: [EngineUnixTransport] = []

    func append(_ transport: EngineUnixTransport) { lock.withLock { transports.append(transport) } }
    var count: Int { lock.withLock { transports.count } }
    var last: EngineUnixTransport? { lock.withLock { transports.last } }
}
