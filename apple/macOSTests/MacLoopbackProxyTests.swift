// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import XCTest
@testable import KoeCode

/// The Mac's loopback proxy as an attacker meets it: its rules on the literal request, and the
/// server against doubles of the engine's tunnel and of the direct dial, so nothing reaches this
/// Mac's loopback unless a test says so. One test runs through the real dialer against a fake
/// engine, for the engine's statuses and the bytes it carries.
final class MacLoopbackProxyTests: XCTestCase {
    private static let engineID = "B4CE9E3D-6A1F-8C2B-9D0E-1F2A3B4C5D6E"
    private static let otherEngineID = "0F1E2D3C-4B5A-8978-A6B5-C4D3E2F1A0B9"
    private var alias: String { LoopbackProxyRules.alias(engineID: Self.engineID) }

    private var proxies: [MacLoopbackProxy] = []
    private var sockets: [LocalSocket] = []
    private var engines: [FakeTunnelEngine] = []
    private var root: URL?

    override func tearDown() async throws {
        for socket in sockets { socket.close() }
        for proxy in proxies { proxy.stop() }
        for engine in engines { engine.stop() }
        if let root { try? FileManager.default.removeItem(at: root) }
        try await super.tearDown()
    }

    // MARK: Rules

    func testTheAliasIsOneLowerCaseLabelOfTheEngineID() {
        let alias = LoopbackProxyRules.alias(engineID: Self.engineID)
        XCTAssertEqual(alias, "e-b4ce9e3d-6a1f-8c2b-9d0e-1f2a3b4c5d6e.localhost")
        XCTAssertEqual(alias.split(separator: ".").first?.count, 38)
    }

    func testOnlyAConnectInAuthorityFormIsARequest() {
        let auth = "Proxy-Authorization: Basic " + Data("koe-a:secret".utf8).base64EncodedString() + "\r\n"
        guard case .request(let request, let leftover) = LoopbackProxyRules.parseHead(
            Data("CONNECT \(alias):5173 HTTP/1.1\r\nHost: \(alias):5173\r\n\(auth)\r\nearly".utf8)) else {
            return XCTFail("a CONNECT with credentials is a request")
        }
        XCTAssertEqual(request, .init(host: alias, port: 5173, user: "koe-a", password: "secret"))
        XCTAssertEqual(leftover, Data("early".utf8), "bytes past the head are kept for the stream")

        let refused = [
            "GET / HTTP/1.1\r\nHost: \(alias):5173\r\n\r\n",                         // origin form (rebound page)
            "GET http://\(alias):5173/ HTTP/1.1\r\nHost: \(alias):5173\r\n\r\n",     // absolute form
            "CONNECT \(alias) HTTP/1.1\r\n\r\n",                                       // no port
            "CONNECT \(alias): HTTP/1.1\r\n\r\n",
            "CONNECT \(alias):0 HTTP/1.1\r\n\r\n",
            "CONNECT \(alias):65536 HTTP/1.1\r\n\r\n",
            "CONNECT \(alias):-1 HTTP/1.1\r\n\r\n",
            "CONNECT \(alias):+80 HTTP/1.1\r\n\r\n",
            "CONNECT ::1:5173 HTTP/1.1\r\n\r\n",                                       // IPv6 without brackets
            "CONNECT [::1 HTTP/1.1\r\n\r\n",
            "CONNECT []:5173 HTTP/1.1\r\n\r\n",
            "CONNECT :5173 HTTP/1.1\r\n\r\n",
            "BREW \(alias):5173 HTTP/1.1\r\n\r\n",                                     // unknown method
            "connect \(alias):5173 HTTP/1.1\r\n\r\n",
            "CONNECT \(alias):5173 HTTP/2\r\n\r\n",
            "CONNECT \(alias):5173\r\n\r\n",
            "CONNECT ev il:5173 HTTP/1.1\r\n\r\n",
            "CONNECT \(alias):5173 HTTP/1.1\r\nno colon here\r\n\r\n",
        ]
        for text in refused {
            XCTAssertEqual(LoopbackProxyRules.parseHead(Data(text.utf8)), .invalid, text)
        }
        XCTAssertEqual(LoopbackProxyRules.parseHead(Data("CONNECT \(alias):5173 HTTP/1.1\r\n".utf8)), .incomplete)
        let huge = "CONNECT \(alias):5173 HTTP/1.1\r\nX-Pad: " + String(repeating: "a", count: 5000)
        XCTAssertEqual(LoopbackProxyRules.parseHead(Data(huge.utf8)), .tooLarge, "no end within 4 KiB")
        XCTAssertEqual(LoopbackProxyRules.parseHead(Data((huge + "\r\n\r\n").utf8)), .tooLarge, "an end past 4 KiB")

        guard case .request(let bracketed, _) = LoopbackProxyRules.parseHead(Data("CONNECT [::1]:5173 HTTP/1.1\r\n\r\n".utf8)) else {
            return XCTFail("an IPv6 address in brackets is an authority")
        }
        XCTAssertEqual(bracketed.host, "[::1]")
        XCTAssertNil(bracketed.user, "no credentials")
    }

    func testOnlyThePagesOwnAliasGoesIntoTheTunnelDecidedOnTheLiteral() {
        func target(_ host: String, _ port: UInt16 = 5173) -> LoopbackProxyRules.Target {
            LoopbackProxyRules.target(of: .init(host: host, port: port, user: nil, password: nil), alias: alias)
        }
        XCTAssertEqual(target(alias), .tunnel(5173))
        XCTAssertEqual(target(alias, 11434), .tunnel(11434), "the engine decides which ports it admits")
        // Loopback that is not the page's alias: never this Mac's loopback, never another engine's tunnel.
        for host in [LoopbackProxyRules.alias(engineID: Self.otherEngineID), "localhost", "localhost.", "127.0.0.1",
                     "127.1", "2130706433", "0.0.0.0", "[::1]", "[::]", "[::ffff:7f00:1]", "[::ffff:127.0.0.1]",
                     "foo.localhost", alias + ".", "x." + alias] {
            XCTAssertEqual(target(host), .refused, host)
        }
        // Names that DNS may rebind to loopback are not loopback literals: dialled from the Mac as
        // with no proxy, never through the tunnel.
        for host in ["localhost.evil.com", alias + ".evil.com", "127.0.0.1.nip.io", "example.com"] {
            XCTAssertEqual(target(host), .direct(host: host, port: 5173), host)
        }
    }

    func testTheEnginesStatusChoosesTheRefusal() {
        XCTAssertEqual(MacLoopbackProxy.Refusal(EngineTunnelError.refused(status: 403), port: 22), .portNotServed(22))
        XCTAssertEqual(MacLoopbackProxy.Refusal(EngineTunnelError.refused(status: 502), port: 80), .portNotServed(80))
        XCTAssertEqual(MacLoopbackProxy.Refusal(EngineTunnelError.refused(status: 429), port: 1), .tooManyConnections)
        XCTAssertEqual(MacLoopbackProxy.Refusal(EngineTunnelError.refused(status: 503), port: 1), .tooManyConnections)
        for error: Error in [EngineTunnelError.unavailable, EngineTunnelError.closedBeforeResponse,
                             EngineTunnelError.timedOut, EngineTunnelError.connectionFailed("x"), CancellationError()] {
            XCTAssertEqual(MacLoopbackProxy.Refusal(error, port: 1), .engineOffline, "\(error)")
        }
    }

    // MARK: Rig

    private struct Rig {
        let proxy: MacLoopbackProxy
        let port: UInt16
        let engine: UUID
        let tunnels: FakeTunnels
        let direct: FakeTunnels
        let refusals: Recorder<(UUID, MacLoopbackProxy.Refusal)>
    }

    private func rig(limits: MacLoopbackProxy.Limits = .init(), available: Bool = true) async throws -> Rig {
        let direct = FakeTunnels()
        let proxy = MacLoopbackProxy(limits: limits, dialDirect: { host, port in try await direct.open("\(host):\(port)") })
        proxies.append(proxy)
        let port = try await proxy.start()
        let tunnels = FakeTunnels()
        let engine = UUID()
        proxy.addEngine(engine, engineID: Self.engineID, label: "test-engine") { try await tunnels.open("\($0)") }
        proxy.setEngineAvailable(engine, available)
        let refusals = Recorder<(UUID, MacLoopbackProxy.Refusal)>()
        proxy.setRefusalObserver { refusals.append(($0, $1)) }
        return Rig(proxy: proxy, port: port, engine: engine, tunnels: tunnels, direct: direct, refusals: refusals)
    }

    /// A client (a page) of the rig's engine.
    private func client(_ rig: Rig) -> (UUID, MacLoopbackProxy.Credential) {
        let id = UUID()
        return (id, rig.proxy.addClient(id, engine: rig.engine))
    }

    private func connect(_ rig: Rig) throws -> LocalSocket {
        let socket = try XCTUnwrap(LocalSocket.connect(port: rig.port, family: .ipv4), "connects to the proxy")
        sockets.append(socket)
        return socket
    }

    private static func connectRequest(_ host: String, _ port: UInt16,
                                       _ credential: MacLoopbackProxy.Credential?) -> Data {
        var text = "CONNECT \(host):\(port) HTTP/1.1\r\nHost: \(host):\(port)\r\n"
        if let credential {
            text += "Proxy-Authorization: Basic \(Data("\(credential.user):\(credential.password)".utf8).base64EncodedString())\r\n"
        }
        return Data((text + "\r\n").utf8)
    }

    /// Sends a `CONNECT` and returns the status of the answer.
    private func ask(_ socket: LocalSocket, _ host: String, _ port: UInt16,
                     _ credential: MacLoopbackProxy.Credential?) -> Int? {
        XCTAssertTrue(socket.send(Self.connectRequest(host, port, credential)))
        return socket.readStatus()
    }

    /// A connection through the proxy into a tunnel that echoes.
    private func tunnel(_ rig: Rig, _ credential: MacLoopbackProxy.Credential, port: UInt16 = 5173,
                        file: StaticString = #filePath, line: UInt = #line) throws -> LocalSocket {
        let socket = try connect(rig)
        XCTAssertEqual(ask(socket, alias, port, credential), 200, file: file, line: line)
        XCTAssertTrue(socket.send(Data("ping".utf8)), file: file, line: line)
        XCTAssertEqual(socket.receive(count: 4), Data("ping".utf8), "echoed through the tunnel", file: file, line: line)
        return socket
    }

    private func waitUntil(_ what: String, timeout: Duration = .seconds(5), _ condition: () -> Bool) async {
        let deadline = ContinuousClock.now + timeout
        while !condition() {
            if ContinuousClock.now > deadline { return XCTFail("timed out waiting until \(what)") }
            try? await Task.sleep(for: .milliseconds(10))
        }
    }

    // MARK: The way in

    func testThePagesAliasOpensATunnelToItsPortAndTheCredentialsEndAtTheProxy() async throws {
        let rig = try await rig()
        let (_, credential) = client(rig)
        let socket = try connect(rig)
        XCTAssertTrue(socket.send(Self.connectRequest(alias, 5173, credential) + Data("GET / HTTP/1.1\r\n".utf8)))
        XCTAssertEqual(socket.readStatus(), 200)
        XCTAssertTrue(socket.send(Data("Host: x\r\n\r\n".utf8)))
        let expected = "GET / HTTP/1.1\r\nHost: x\r\n\r\n"
        let echoed = socket.receive(count: expected.utf8.count)
        XCTAssertEqual(String(decoding: echoed, as: UTF8.self), expected,
                       "the bytes after the head reach the server; the CONNECT and its credentials do not")
        XCTAssertEqual(rig.tunnels.opened, ["5173"])
        XCTAssertFalse(rig.tunnels.written.contains(Data("Proxy-Authorization".utf8)))
        XCTAssertFalse(rig.tunnels.written.contains(Data(credential.password.utf8)))
        XCTAssertEqual(rig.proxy.openTunnels(engine: rig.engine), 1)
        XCTAssertTrue(rig.direct.opened.isEmpty)
    }

    func testEachClientHasItsOwnRandomCredentials() async throws {
        let rig = try await rig()
        let (_, first) = client(rig)
        let (_, second) = client(rig)
        XCTAssertNotEqual(first.user, second.user)
        XCTAssertNotEqual(first.password, second.password)
        XCTAssertGreaterThanOrEqual(first.password.count, 32)
    }

    func testWithoutCredentialsItAsksForThemAndTheRetryOnTheSameConnectionGetsIn() async throws {
        let rig = try await rig()
        let (_, credential) = client(rig)
        let socket = try connect(rig)
        XCTAssertEqual(ask(socket, alias, 5173, nil), 407)
        XCTAssertTrue(rig.tunnels.opened.isEmpty, "nothing dialled before the credentials")
        XCTAssertEqual(ask(socket, alias, 5173, credential), 200, "WebKit retries on the same connection")
        XCTAssertTrue(socket.send(Data("ping".utf8)))
        XCTAssertEqual(socket.receive(count: 4), Data("ping".utf8))
    }

    func testAnotherAppWithoutTheRightCredentialsGets407AndNothingIsDialled() async throws {
        let rig = try await rig()
        let (_, credential) = client(rig)
        let wrong = MacLoopbackProxy.Credential(user: credential.user, password: "not-the-password")
        let unknown = MacLoopbackProxy.Credential(user: "koe-0000", password: credential.password)
        let socket = try connect(rig)
        XCTAssertEqual(ask(socket, alias, 5173, nil), 407)
        XCTAssertEqual(ask(socket, alias, 5173, wrong), 407)
        XCTAssertEqual(ask(socket, alias, 5173, unknown), 407)
        XCTAssertTrue(socket.endedByPeer(), "closed after the last attempt")
        XCTAssertTrue(rig.tunnels.opened.isEmpty)
        XCTAssertTrue(rig.direct.opened.isEmpty)
    }

    func testARequestThatIsNotAConnectIsRefusedAndClosed() async throws {
        let rig = try await rig()
        let (_, credential) = client(rig)
        // A page DNS-rebound to the proxy's own port sends origin or absolute form.
        for text in ["GET / HTTP/1.1\r\nHost: evil.example:\(rig.port)\r\n\r\n",
                     "GET http://\(alias):5173/ HTTP/1.1\r\nHost: \(alias):5173\r\n\r\n",
                     "CONNECT \(alias):0 HTTP/1.1\r\n\r\n", "CONNECT \(alias):99999 HTTP/1.1\r\n\r\n",
                     "CONNECT ::1:5173 HTTP/1.1\r\n\r\n", "OPTIONS * HTTP/1.1\r\n\r\n"] {
            let socket = try connect(rig)
            XCTAssertTrue(socket.send(Data(text.utf8)))
            XCTAssertEqual(socket.readStatus(), 400, text)
            XCTAssertTrue(socket.endedByPeer(), text)
        }
        let huge = try connect(rig)
        XCTAssertTrue(huge.send(Self.connectRequest(alias, 5173, credential).dropLast(2)
                                + Data(("X-Pad: " + String(repeating: "a", count: 5000)).utf8)))
        XCTAssertEqual(huge.readStatus(), 400, "a head past 4 KiB")
        XCTAssertTrue(huge.endedByPeer())
        XCTAssertTrue(rig.tunnels.opened.isEmpty)
        XCTAssertTrue(rig.direct.opened.isEmpty)
    }

    func testASlowRequestIsClosedWithoutHoldingUpTheOthers() async throws {
        var limits = MacLoopbackProxy.Limits()
        limits.headTimeout = .milliseconds(500)
        let rig = try await rig(limits: limits)
        let (_, credential) = client(rig)
        let slow = try connect(rig)
        XCTAssertTrue(slow.send(Data("CONNECT \(alias):5173 HTTP/1.1\r\n".utf8)))
        // Meanwhile another page's request goes through.
        let other = try tunnel(rig, credential)
        XCTAssertTrue(other.send(Data("pong".utf8)))
        XCTAssertEqual(other.receive(count: 4), Data("pong".utf8))
        XCTAssertTrue(slow.endedByPeer(), "no end of head within the limit")
        XCTAssertEqual(rig.tunnels.opened, ["5173"], "only the other page's tunnel")
    }

    func testTheProxyListensOnlyOnIPv4Loopback() async throws {
        let rig = try await rig()
        XCTAssertNil(LocalSocket.connect(port: rig.port, family: .ipv6), "not on ::1")
        if let address = LocalSocket.nonLoopbackIPv4Address() {
            XCTAssertNil(LocalSocket.connect(port: rig.port, ipv4: address), "not on the network")
        }
    }

    // MARK: Targets

    func testLoopbackThatIsNotThePagesAliasIsNeverDialled() async throws {
        let rig = try await rig()
        let (_, credential) = client(rig)
        let other = FakeTunnels()
        let otherEngine = UUID()
        rig.proxy.addEngine(otherEngine, engineID: Self.otherEngineID, label: "other") { try await other.open("\($0)") }
        rig.proxy.setEngineAvailable(otherEngine, true)
        for host in [LoopbackProxyRules.alias(engineID: Self.otherEngineID), "localhost", "127.0.0.1", "[::1]",
                     "[::ffff:7f00:1]", "foo.localhost"] {
            let socket = try connect(rig)
            XCTAssertEqual(ask(socket, host, 5173, credential), 403, host)
            XCTAssertTrue(socket.endedByPeer(), host)
        }
        XCTAssertTrue(rig.tunnels.opened.isEmpty)
        XCTAssertTrue(other.opened.isEmpty, "never through another engine's tunnel")
        XCTAssertTrue(rig.direct.opened.isEmpty, "never this Mac's loopback")
    }

    func testRebindableNamesAreDialledFromTheMacNeverThroughTheTunnel() async throws {
        let rig = try await rig()
        let (_, credential) = client(rig)
        for host in ["localhost.evil.com", alias + ".evil.com", "127.0.0.1.nip.io"] {
            let socket = try connect(rig)
            XCTAssertEqual(ask(socket, host, 8080, credential), 200, host)
            XCTAssertTrue(socket.send(Data("ping".utf8)))
            XCTAssertEqual(socket.receive(count: 4), Data("ping".utf8))
        }
        XCTAssertEqual(rig.direct.opened, ["localhost.evil.com:8080", alias + ".evil.com:8080", "127.0.0.1.nip.io:8080"])
        XCTAssertTrue(rig.tunnels.opened.isEmpty)
        XCTAssertEqual(rig.proxy.openTunnels(), 0)
    }

    func testTheEnginesRefusalFailsOnlyThatConnectionAndSaysWhy() async throws {
        let rig = try await rig()
        let (id, credential) = client(rig)
        // The engine's own port and a port below 1024 go to the engine like any other, which refuses them.
        rig.tunnels.refuse = [8765: .refused(status: 403), 22: .refused(status: 403),
                              3000: .refused(status: 503), 4000: .refused(status: 429)]
        let open = try tunnel(rig, credential)
        for port: UInt16 in [8765, 22, 3000, 4000] {
            let socket = try connect(rig)
            XCTAssertEqual(ask(socket, alias, port, credential), port == 8765 || port == 22 ? 502 : 503)
            XCTAssertTrue(socket.endedByPeer())
        }
        await waitUntil("four refusals") { rig.refusals.values.count == 4 }
        XCTAssertEqual(rig.refusals.values.map(\.0), [id, id, id, id])
        XCTAssertEqual(rig.refusals.values.map(\.1),
                       [.portNotServed(8765), .portNotServed(22), .tooManyConnections, .tooManyConnections])
        XCTAssertTrue(open.send(Data("still".utf8)))
        XCTAssertEqual(open.receive(count: 5), Data("still".utf8), "the other tunnel goes on")
        XCTAssertTrue(rig.direct.opened.isEmpty, "no fallback to this Mac's loopback")
    }

    // MARK: The page and the engine

    func testThe65thTunnelOfAnEngineIsRefusedAndThe64GoOn() async throws {
        let rig = try await rig()
        let (id, credential) = client(rig)
        var open: [LocalSocket] = []
        for _ in 0..<64 { open.append(try tunnel(rig, credential)) }
        XCTAssertEqual(rig.proxy.openTunnels(engine: rig.engine), 64)
        let extra = try connect(rig)
        XCTAssertEqual(ask(extra, alias, 5173, credential), 503)
        XCTAssertTrue(extra.endedByPeer())
        await waitUntil("the refusal") { !rig.refusals.values.isEmpty }
        XCTAssertEqual(rig.refusals.values.first?.0, id)
        XCTAssertEqual(rig.refusals.values.first?.1, .tooManyConnections)
        XCTAssertEqual(rig.tunnels.opened.count, 64, "the 65th never reached the engine")
        for socket in open {
            XCTAssertTrue(socket.send(Data("ok".utf8)))
            XCTAssertEqual(socket.receive(count: 2), Data("ok".utf8))
        }
        open[0].close()
        await waitUntil("a tunnel closed") { rig.proxy.openTunnels(engine: rig.engine) == 63 }
        _ = try tunnel(rig, credential)
    }

    func testARevokedOrDisconnectedEngineCutsItsTunnelsUntilItIsBack() async throws {
        let rig = try await rig()
        let (id, credential) = client(rig)
        let open = try tunnel(rig, credential)
        rig.proxy.setEngineAvailable(rig.engine, false)
        XCTAssertTrue(open.endedByPeer(), "cut at once")
        await waitUntil("the stream closed") { rig.tunnels.streams.allSatisfy(\.isClosed) }
        let refused = try connect(rig)
        XCTAssertEqual(ask(refused, alias, 5173, credential), 502)
        await waitUntil("the refusal") { !rig.refusals.values.isEmpty }
        XCTAssertEqual(rig.refusals.values.map(\.1), [.engineOffline])
        XCTAssertEqual(rig.refusals.values.map(\.0), [id])
        XCTAssertEqual(rig.tunnels.opened.count, 1, "nothing dialled while it is away")

        rig.proxy.setEngineAvailable(rig.engine, true)
        _ = try tunnel(rig, credential)
    }

    func testAForgottenEngineTakesItsClientsCredentialsAlong() async throws {
        let rig = try await rig()
        let (_, credential) = client(rig)
        let open = try tunnel(rig, credential)
        rig.proxy.removeEngine(rig.engine)
        XCTAssertTrue(open.endedByPeer())
        let after = try connect(rig)
        XCTAssertEqual(ask(after, alias, 5173, credential), 407, "the credentials no longer work")
        XCTAssertEqual(rig.tunnels.opened.count, 1)
    }

    func testARemovedClientsConnectionsAreCut() async throws {
        let rig = try await rig()
        let (id, credential) = client(rig)
        let open = try tunnel(rig, credential)
        rig.proxy.removeClient(id)
        XCTAssertTrue(open.endedByPeer())
        let after = try connect(rig)
        XCTAssertEqual(ask(after, alias, 5173, credential), 407)
    }

    // MARK: Through the real dialer

    func testThroughTheDialerTheEngineGetsOnlyItsConnectAndItsStatusesComeBack() async throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("loopback-proxy-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        root = dir
        let engine = try await FakeTunnelEngine.start(identity: try IOSTestIdentity.make(commonName: "Engine", in: dir))
        engines.append(engine)
        engine.answer = { $0 == 8765 ? .status(403) : .open() }
        let device = try IOSTestIdentity.make(commonName: "Mac", in: dir)
        let route = EngineTunnelRoute(endpoint: engine.endpoint, identity: device.device,
                                      trust: .pinned(engine.certificateDER), engineLabel: "test-engine")
        let dialer = EngineTunnelDialer { route }
        let proxy = MacLoopbackProxy(dialDirect: { _, _ in throw EngineTunnelError.unavailable })
        proxies.append(proxy)
        let port = try await proxy.start()
        let key = UUID()
        proxy.addEngine(key, engineID: Self.engineID, label: "test-engine") { try await dialer.open(port: $0) }
        proxy.setEngineAvailable(key, true)
        let refusals = Recorder<(UUID, MacLoopbackProxy.Refusal)>()
        proxy.setRefusalObserver { refusals.append(($0, $1)) }
        let id = UUID()
        let credential = proxy.addClient(id, engine: key)

        let socket = try XCTUnwrap(LocalSocket.connect(port: port, family: .ipv4))
        sockets.append(socket)
        XCTAssertEqual(ask(socket, alias, 5173, credential), 200)
        let request = Data("GET / HTTP/1.1\r\nHost: \(alias):5173\r\n\r\n".utf8)
        XCTAssertTrue(socket.send(request))
        XCTAssertEqual(socket.receive(count: request.count), request, "carried untouched both ways")
        let refused = try XCTUnwrap(LocalSocket.connect(port: port, family: .ipv4))
        sockets.append(refused)
        XCTAssertEqual(ask(refused, alias, 8765, credential), 502)
        await waitUntil("the refusal") { !refusals.values.isEmpty }
        XCTAssertEqual(refusals.values.first?.1, .portNotServed(8765))
        let heads = engine.requests.map { String(decoding: $0, as: UTF8.self) }
        XCTAssertEqual(heads, ["CONNECT localhost:5173 HTTP/1.1\r\nHost: localhost:5173\r\n\r\n",
                               "CONNECT localhost:8765 HTTP/1.1\r\nHost: localhost:8765\r\n\r\n"],
                       "the engine is asked for localhost, never sees the alias or the credentials")
    }
}

// MARK: - Doubles

/// The tunnels (or direct dials) a proxy opened: each an echo, or the refusal the test sets for
/// its port.
private final class FakeTunnels: @unchecked Sendable {
    private let lock = NSLock()
    private var _opened: [String] = []
    private var _streams: [EchoStream] = []
    private var _refuse: [UInt16: EngineTunnelError] = [:]

    var opened: [String] { lock.withLock { _opened } }
    var streams: [EchoStream] { lock.withLock { _streams } }
    var refuse: [UInt16: EngineTunnelError] {
        get { lock.withLock { _refuse } }
        set { lock.withLock { _refuse = newValue } }
    }
    /// Every byte the streams were given, in order of the streams.
    var written: Data { streams.reduce(Data()) { $0 + $1.written } }

    func open(_ target: String) async throws -> any EngineBridgeStream {
        try lock.withLock {
            if let port = UInt16(target), let error = _refuse[port] { throw error }
            _opened.append(target)
            let stream = EchoStream()
            _streams.append(stream)
            return stream
        }
    }
}

/// A server that echoes what it is sent, in memory.
private final class EchoStream: EngineBridgeStream, @unchecked Sendable {
    private let lock = NSLock()
    private var pending = Data()
    private var waiting: CheckedContinuation<Data, Never>?
    private var _written = Data()
    private var closed = false

    var written: Data { lock.withLock { _written } }
    var isClosed: Bool { lock.withLock { closed } }

    func read(maximumBytes: Int) async throws -> Data {
        await withCheckedContinuation { continuation in
            let ready = lock.withLock { () -> Data? in
                if !pending.isEmpty {
                    let chunk = pending.prefix(maximumBytes)
                    pending.removeFirst(chunk.count)
                    return Data(chunk)
                }
                if closed { return Data() }
                waiting = continuation
                return nil
            }
            if let ready { continuation.resume(returning: ready) }
        }
    }

    func write(_ data: Data) async throws {
        let waiter = lock.withLock { () -> CheckedContinuation<Data, Never>? in
            _written.append(data)
            guard let waiter = waiting else {
                pending.append(data)
                return nil
            }
            waiting = nil
            return waiter
        }
        waiter?.resume(returning: data)
    }

    func close() async {
        let waiter = lock.withLock { () -> CheckedContinuation<Data, Never>? in
            closed = true
            defer { waiting = nil }
            return waiting
        }
        waiter?.resume(returning: Data())
    }
}

private extension LocalSocket {
    /// The status code of an HTTP answer, once its head arrived; nil when the connection ended first.
    func readStatus() -> Int? {
        var head = Data()
        var byte = [UInt8](repeating: 0, count: 1)
        // One byte at a time, so nothing past the head is taken from the stream.
        while !head.hasSuffix(Data("\r\n\r\n".utf8)) {
            guard recv(fd, &byte, 1, 0) == 1 else { return nil }
            head.append(byte[0])
        }
        let line = String(decoding: head, as: UTF8.self).split(separator: "\r\n").first ?? ""
        let parts = line.split(separator: " ")
        return parts.count >= 2 ? Int(parts[1]) : nil
    }
}

private extension Data {
    func hasSuffix(_ suffix: Data) -> Bool {
        count >= suffix.count && self[(endIndex - suffix.count)...] == suffix
    }

    func contains(_ other: Data) -> Bool { range(of: other) != nil }
}
