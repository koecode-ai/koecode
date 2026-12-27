// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import Network
import XCTest
@testable import KoeCode

/// The port mirror against a fake engine: which ports it listens on and on which addresses,
/// that every connection becomes a tunnel to the same port with its bytes untouched, that
/// nothing listens outside its conditions, its limits, the ports that come and go, and the
/// signals the preview's error page reads.
final class EngineLoopbackMirrorTests: XCTestCase {
    private var root: URL?
    private var engines: [FakeTunnelEngine] = []
    private var mirrors: [EngineLoopbackMirror] = []
    private var sockets: [LocalSocket] = []

    override func tearDown() async throws {
        for socket in sockets { socket.close() }
        for mirror in mirrors { mirror.close() }
        for engine in engines { engine.stop() }
        if let root { try? FileManager.default.removeItem(at: root) }
        try await super.tearDown()
    }

    // MARK: Rig

    private struct Rig {
        let engine: FakeTunnelEngine
        let dialer: EngineTunnelDialer
        let mirror: EngineLoopbackMirror
        let ports: PortsSource
    }

    private func rig(families: EngineLoopbackMirror.Families = .both,
                     maximumConnections: Int = EngineLoopbackMirror.defaultMaximumConnections) async throws -> Rig {
        if root == nil {
            let dir = FileManager.default.temporaryDirectory
                .appendingPathComponent("loopback-mirror-\(UUID().uuidString.prefix(8))", isDirectory: true)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            root = dir
        }
        let dir = try XCTUnwrap(root)
        let engineIdentity = try IOSTestIdentity.make(commonName: "Engine", in: dir)
        let device = try IOSTestIdentity.make(commonName: "iPhone", in: dir)
        let engine = try await FakeTunnelEngine.start(identity: engineIdentity)
        engines.append(engine)
        let route = EngineTunnelRoute(endpoint: engine.endpoint, identity: device.device,
                                      trust: .pinned(engine.certificateDER), engineLabel: "test-engine")
        let dialer = EngineTunnelDialer { route }
        let ports = PortsSource()
        let mirror = EngineLoopbackMirror(families: families, maximumConnections: maximumConnections,
                                          engineLabel: "test-engine",
                                          openTunnel: { try await dialer.open(port: $0) },
                                          portsFeed: { ports.feed() })
        mirrors.append(mirror)
        return Rig(engine: engine, dialer: dialer, mirror: mirror, ports: ports)
    }

    /// Every condition holding, with the main frame on `localhost:<port>`.
    private static func showing(_ port: UInt16) -> EngineLoopbackMirror.Conditions {
        EngineLoopbackMirror.Conditions(previewOnScreen: true, foreground: true,
                                        mainFrame: URL(string: "http://localhost:\(port)/"),
                                        connectionUsable: true, engineOffersTunnel: true)
    }

    private func activate(_ rig: Rig, mainFrame port: UInt16) {
        let conditions = Self.showing(port)
        rig.mirror.update { $0 = conditions }
    }

    private func waitUntil(_ what: String, timeout: Duration = .seconds(5),
                           _ condition: () -> Bool) async {
        let deadline = ContinuousClock.now + timeout
        while !condition() {
            if ContinuousClock.now > deadline {
                XCTFail("timed out waiting until \(what)")
                return
            }
            try? await Task.sleep(for: .milliseconds(10))
        }
    }

    private func connect(_ port: UInt16, _ family: EngineLoopbackMirror.Families = .ipv4) -> LocalSocket? {
        let socket = LocalSocket.connect(port: port, family: family)
        if let socket { sockets.append(socket) }
        return socket
    }

    /// A connection to the mirror that went through a tunnel: the fake engine echoes.
    private func piped(_ port: UInt16, _ family: EngineLoopbackMirror.Families = .ipv4,
                       _ text: String = "ping", file: StaticString = #filePath, line: UInt = #line) throws -> LocalSocket {
        let socket = try XCTUnwrap(connect(port, family), "connects to :\(port)", file: file, line: line)
        XCTAssertTrue(socket.send(Data(text.utf8)), file: file, line: line)
        XCTAssertEqual(socket.receive(count: text.utf8.count), Data(text.utf8), "echoed through the tunnel",
                       file: file, line: line)
        return socket
    }

    private static func connectLines(_ engine: FakeTunnelEngine) -> [String] {
        engine.requests.map { String(String(decoding: $0, as: UTF8.self).split(separator: "\r\n").first ?? "") }
    }

    // MARK: Ports and addresses

    func testMirrorsTheValidAdmittedPortsOnBothFamiliesEachToTheSamePortOfTheEngine() async throws {
        let rig = try await rig()
        let free = try LocalSocket.freePorts(3)
        let (low, high) = (min(free[0], free[1]), max(free[0], free[1]))
        let notListed = free[2]
        rig.ports.set([Int64(low), 0, Int64(high), 70_000, -1])
        activate(rig, mainFrame: high)
        await waitUntil("both ports listen") { rig.mirror.snapshot.listeningPorts == [low, high] }
        let snapshot = rig.mirror.snapshot
        XCTAssertEqual(snapshot.admittedPorts, [low, high], "what can never be a port is dropped")
        XCTAssertEqual(snapshot.mirroredPorts, [high, low], "the main frame's port first, then ascending")

        _ = try piped(high, .ipv4)
        _ = try piped(high, .ipv6)
        _ = try piped(low, .ipv6)
        XCTAssertEqual(Self.connectLines(rig.engine),
                       ["CONNECT localhost:\(high) HTTP/1.1", "CONNECT localhost:\(high) HTTP/1.1",
                        "CONNECT localhost:\(low) HTTP/1.1"])
        XCTAssertNil(connect(notListed, .ipv4), "a port the engine did not list is refused by the system")
        XCTAssertNil(connect(notListed, .ipv6))
        XCTAssertEqual(rig.mirror.snapshot.tunnelsOpened, 3)
        XCTAssertEqual(rig.mirror.snapshot.mainFrameStatus, .mirrored(high))
    }

    func testARequestForAnotherHostGoesUnchangedToTheSamePort() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        let request = "GET / HTTP/1.1\r\nHost: evil.example\r\n\r\n"
        _ = try piped(port, .ipv4, request)
        XCTAssertEqual(Self.connectLines(rig.engine), ["CONNECT localhost:\(port) HTTP/1.1"],
                       "the tunnel's destination is the port, never the request's Host")
    }

    func testTheMainFrameIsLoopbackOnlyByItsLiteralHost() {
        let loopback = ["http://localhost:5173/", "http://127.0.0.1:5173/", "http://[::1]:5173/",
                        "https://localhost/app", "http://app.localhost:3000/"]
        let other = ["http://evil.example:5173/", "http://localhost.evil.com:5173/", "http://127.0.0.1.nip.io:5173/",
                     "http://192.168.1.10:5173/", "http://[::ffff:10.0.0.1]:5173/", "file:///tmp/index.html",
                     "about:blank"]
        for text in loopback {
            XCTAssertTrue(EngineLoopbackMirror.Conditions.isLoopbackPage(URL(string: text)), text)
        }
        for text in other {
            XCTAssertFalse(EngineLoopbackMirror.Conditions.isLoopbackPage(URL(string: text)), text)
        }
        XCTAssertEqual(Self.showing(5173).mainFramePort, 5173)
        var https = Self.showing(5173)
        https.mainFrame = URL(string: "https://localhost/")
        XCTAssertEqual(https.mainFramePort, 443)
    }

    /// As in a browser on the engine's computer, the page shown does not decide whether the
    /// mirror listens: a site of outside, a name that resolves to `127.0.0.1` or no page at all
    /// leave its ports and open tunnels as they are.
    func testThePageShownDoesNotStopTheMirror() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        let open = try piped(port)

        for shown in [URL(string: "https://example.com/"), URL(string: "http://127.0.0.1.nip.io:\(port)/"), nil] {
            rig.mirror.update { $0.mainFrame = shown }
            await waitUntil("\(String(describing: shown)): applied") { rig.mirror.snapshot.conditions.mainFrame == shown }
            XCTAssertTrue(rig.mirror.snapshot.isActive, "\(String(describing: shown))")
            XCTAssertEqual(rig.mirror.snapshot.listeningPorts, [port])
            XCTAssertEqual(rig.mirror.snapshot.mainFrameStatus, .notLoopback)
        }
        XCTAssertFalse(open.endedByPeer(), "the open tunnel stays")
        _ = try piped(port, .ipv6)
    }

    func testNothingListensOutsideTheConditions() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        var missing: [(String, @Sendable (inout EngineLoopbackMirror.Conditions) -> Void)] = []
        missing.append(("off screen", { $0.previewOnScreen = false }))
        missing.append(("in the background", { $0.foreground = false }))
        missing.append(("stopped or revoked", { $0.connectionUsable = false }))
        missing.append(("no localhost_tunnel", { $0.engineOffersTunnel = false }))
        missing.append(("no welcome yet", { $0.engineOffersTunnel = nil }))
        for (name, change) in missing {
            var conditions = Self.showing(port)
            change(&conditions)
            let set = conditions
            rig.mirror.update { $0 = set }
            await waitUntil("\(name): nothing listens") { rig.mirror.snapshot.listeningPorts.isEmpty }
            try? await Task.sleep(for: .milliseconds(100))
            XCTAssertTrue(rig.mirror.snapshot.listeningPorts.isEmpty, name)
            XCTAssertFalse(rig.mirror.snapshot.isActive, name)
            XCTAssertNil(connect(port, .ipv4), name)
            XCTAssertNil(connect(port, .ipv6), name)
        }
        XCTAssertEqual(rig.ports.subscriptions, 0, "the engine's list is not followed while inactive")
        XCTAssertEqual(rig.engine.accepted, 0)

        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        XCTAssertEqual(rig.ports.subscriptions, 1)
        if let address = LocalSocket.nonLoopbackIPv4Address() {
            XCTAssertNil(LocalSocket.connect(port: port, ipv4: address),
                         "the mirror cannot be reached by another address of the device")
        }
        rig.mirror.update { $0.foreground = false }
        await waitUntil("nothing listens in the background") { rig.mirror.snapshot.listeningPorts.isEmpty }
        XCTAssertNil(connect(port, .ipv4))
    }

    func testAForegroundCutKeepsTheListenerUntilThePortIsWithdrawn() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.mainFrameStatus == .mirrored(port) }
        rig.mirror.update { $0.tunnelsReady = false }
        let offline = rig.mirror.snapshot
        XCTAssertTrue(offline.isActive)
        XCTAssertEqual(offline.listeningPorts, [port])
        XCTAssertNil(LocalSocket.listen(port: port, family: .ipv4, reuse: true))
        rig.mirror.update { $0.tunnelsReady = true }
        XCTAssertEqual(rig.mirror.snapshot.tunnelsOpened, 0)
        rig.ports.set([])
        await waitUntil("port withdrawn") { rig.mirror.snapshot.listeningPorts.isEmpty }
    }

    func testARevokedConnectionEndsTheTunnelsAndOpensNoOther() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        let one = try piped(port, .ipv4)
        let two = try piped(port, .ipv6)
        XCTAssertEqual(rig.engine.accepted, 2)

        rig.engine.cutAll()
        rig.mirror.update { $0.connectionUsable = false }
        await waitUntil("nothing listens") { rig.mirror.snapshot.listeningPorts.isEmpty }
        XCTAssertTrue(one.endedByPeer())
        XCTAssertTrue(two.endedByPeer())
        XCTAssertNil(connect(port, .ipv4))
        XCTAssertNil(connect(port, .ipv6))
        try? await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(rig.engine.accepted, 2, "no tunnel is tried after the revocation")
        XCTAssertEqual(rig.mirror.snapshot.mainFrameStatus, .inactive)
    }

    // MARK: Limits

    func testAtMost64PortsWithTheMainFramesFirstThenAscending() async throws {
        let hundred = (0..<100).map { UInt16(20_000 + $0 * 3) }
        let selected = EngineLoopbackMirror.selectPorts(hundred, mainFrame: hundred[90])
        XCTAssertEqual(selected.count, 64)
        XCTAssertEqual(selected.first, hundred[90])
        XCTAssertEqual(Array(selected.dropFirst()), Array(hundred.prefix(63)))
        XCTAssertEqual(EngineLoopbackMirror.validPorts([70_000, 3000, 1023, 1024, 65_535, 65_536, -1, 3000]),
                       [1023, 1024, 3000, 65_535])

        let rig = try await rig()
        let free = try LocalSocket.freePorts(70).sorted()
        rig.ports.set(free.map(Int64.init))
        let main = free[69]
        activate(rig, mainFrame: main)
        let expected = [main] + Array(free.prefix(63))
        await waitUntil("64 ports listen", timeout: .seconds(10)) { rig.mirror.snapshot.listeningPorts.count == 64 }
        XCTAssertEqual(rig.mirror.snapshot.mirroredPorts, expected)
        XCTAssertEqual(rig.mirror.snapshot.listeningPorts, Set(expected))
        XCTAssertNil(connect(free[64]), "the 65th port is not mirrored")
    }

    func testThe65thConnectionIsClosedWithoutATunnel() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        for index in 0..<64 {
            _ = try piped(port, index.isMultiple(of: 2) ? .ipv4 : .ipv6, "c\(index)")
        }
        XCTAssertEqual(rig.mirror.snapshot.connections, 64)
        XCTAssertEqual(rig.engine.accepted, 64)
        let extra = try XCTUnwrap(connect(port), "the system accepts it, the mirror closes it")
        XCTAssertTrue(extra.endedByPeer())
        try? await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(rig.engine.accepted, 64, "no tunnel for the 65th")
        XCTAssertEqual(rig.mirror.snapshot.tunnelsOpened, 64)
    }

    func testAHundredConnectionsAgainstAFullEngineOpenAtMostAHundredTunnelsAndLeaveTheConnectionUp() async throws {
        let rig = try await rig()
        let free = try LocalSocket.freePorts(2)
        let (port, standIn) = (free[0], free[1])
        // The KoeWire connection's stand-in: another connection to the same engine, open before.
        rig.engine.answer = { $0 == standIn ? .open() : .status(503) }
        let koewire = try await rig.dialer.open(port: standIn)
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }

        let opened = await withTaskGroup(of: LocalSocket?.self) { group in
            for index in 0..<100 {
                group.addTask {
                    guard let socket = LocalSocket.connect(port: port, family: index.isMultiple(of: 2) ? .ipv4 : .ipv6) else {
                        return nil
                    }
                    _ = socket.send(Data("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n".utf8))
                    return socket
                }
            }
            var all: [LocalSocket] = []
            for await socket in group { if let socket { all.append(socket) } }
            return all
        }
        sockets.append(contentsOf: opened)
        for socket in opened { XCTAssertTrue(socket.endedByPeer(), "each one is closed") }
        await waitUntil("every connection ended") { rig.mirror.snapshot.connections == 0 }
        let refused = rig.engine.requests.count - 1
        XCTAssertLessThanOrEqual(refused, 100)
        XCTAssertGreaterThan(refused, 0)

        try await koewire.write(Data("still up".utf8))
        let echoed = try await koewire.read(maximumBytes: 64)
        XCTAssertEqual(echoed, Data("still up".utf8), "the other connection to the engine is untouched")
        await koewire.close()
    }

    // MARK: Ports that come and go

    func testAPortThatAppearsLaterIsMirroredAndAnnounced() async throws {
        let rig = try await rig()
        let free = try LocalSocket.freePorts(2)
        let (page, api) = (free[0], free[1])
        rig.ports.set([Int64(page)])
        activate(rig, mainFrame: page)
        await waitUntil("the page's port listens") { rig.mirror.snapshot.listeningPorts == [page] }
        let revision = rig.mirror.snapshot.listRevision
        XCTAssertNil(connect(api))

        rig.ports.set([Int64(page), Int64(api)])
        await waitUntil("the API's port listens") { rig.mirror.snapshot.listeningPorts == [page, api] }
        let snapshot = rig.mirror.snapshot
        XCTAssertEqual(snapshot.newlyAdmitted, [api], "the page learns which port came")
        XCTAssertGreaterThan(snapshot.listRevision, revision)
        _ = try piped(api)
        XCTAssertEqual(Self.connectLines(rig.engine), ["CONNECT localhost:\(api) HTTP/1.1"])
    }

    func testAPortThatLeavesTheListIsNoLongerMirrored() async throws {
        let rig = try await rig()
        let free = try LocalSocket.freePorts(2)
        let (page, api) = (free[0], free[1])
        rig.ports.set([Int64(page), Int64(api)])
        activate(rig, mainFrame: page)
        await waitUntil("both listen") { rig.mirror.snapshot.listeningPorts == [page, api] }
        rig.ports.set([Int64(page)])
        await waitUntil("the API's port is let go") { rig.mirror.snapshot.listeningPorts == [page] }
        XCTAssertNil(connect(api, .ipv4))
        XCTAssertNil(connect(api, .ipv6))
        XCTAssertEqual(rig.mirror.snapshot.newlyAdmitted, [])
    }

    // MARK: Busy ports and signals

    func testAPortHeldByAnotherProcessOnOneFamilyIsMirroredOnNone() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        let squatter = try XCTUnwrap(LocalSocket.listen(port: port, family: .ipv6))
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port is busy") { rig.mirror.snapshot.busyPorts == [port] }
        try? await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(rig.mirror.snapshot.listeningPorts, [])
        XCTAssertNil(connect(port, .ipv4), "not mirrored on the family that was free either")
        XCTAssertEqual(rig.mirror.snapshot.mainFrameStatus, .busyOnDevice(port))
        XCTAssertEqual(rig.engine.accepted, 0)

        // Gone, the next list tries it again.
        squatter.close()
        rig.ports.set([Int64(port)])
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        XCTAssertEqual(rig.mirror.snapshot.busyPorts, [])
        _ = try piped(port, .ipv6)
    }

    func testManualRetryBindsAFreedPortWithoutAnotherList() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        let squatter = try XCTUnwrap(LocalSocket.listen(port: port, family: .ipv4))
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("busy") { rig.mirror.snapshot.busyPorts == [port] }
        squatter.close()
        rig.mirror.retryBusyPort(port)
        await waitUntil("listening") { rig.mirror.snapshot.mainFrameStatus == .mirrored(port) }
        _ = try piped(port, .ipv4)
    }

    func testAnotherProcessCannotTakeAMirroredAddress() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        XCTAssertNil(LocalSocket.listen(port: port, family: .ipv4, reuse: true))
        XCTAssertNil(LocalSocket.listen(port: port, family: .ipv6, reuse: true))
    }

    func testListenersCanBeBoundAgainAtOnceAfterClosingWithConnections() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        let four = try piped(port, .ipv4)
        let six = try piped(port, .ipv6)
        rig.mirror.update { $0.foreground = false }
        await waitUntil("closed") { rig.mirror.snapshot.listeningPorts.isEmpty }
        XCTAssertTrue(four.endedByPeer())
        XCTAssertTrue(six.endedByPeer())
        rig.mirror.update { $0.foreground = true }
        await waitUntil("listening again", timeout: .seconds(2)) { rig.mirror.snapshot.listeningPorts == [port] }
        XCTAssertEqual(rig.mirror.snapshot.busyPorts, [])
        _ = try piped(port, .ipv4)
        _ = try piped(port, .ipv6)
    }

    /// The conditions go and come back before the let-go sockets are closed (a scene phase that
    /// flickers): the port is bound again once they are, never reported busy against itself, and
    /// until then it is not reported mirrored.
    func testConditionsThatComeBackAtOnceBindThePortAgainOnceItsSocketsAreClosed() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the port listens") { rig.mirror.snapshot.listeningPorts == [port] }
        for _ in 0..<20 {
            rig.mirror.update { $0.foreground = false }
            rig.mirror.update { $0.foreground = true }
        }
        await waitUntil("listening again", timeout: .seconds(2)) {
            let snapshot = rig.mirror.snapshot
            return snapshot.listeningPorts == [port] && snapshot.closingPorts.isEmpty
        }
        XCTAssertEqual(rig.mirror.snapshot.busyPorts, [])
        XCTAssertEqual(rig.mirror.snapshot.mainFrameStatus, .mirrored(port))
        _ = try piped(port, .ipv4)
        _ = try piped(port, .ipv6)

        // Let go: once nothing is reported listening, nothing accepts either.
        rig.mirror.update { $0.foreground = false }
        await waitUntil("closed") { rig.mirror.snapshot.listeningPorts.isEmpty }
        XCTAssertNil(connect(port, .ipv4))
        XCTAssertNil(connect(port, .ipv6))
    }

    func testTheMainFrameStatusSaysWhatTheErrorPageNeeds() async throws {
        let rig = try await rig()
        let free = try LocalSocket.freePorts(2)
        let (page, other) = (free[0], free[1])
        var conditions = Self.showing(page)
        conditions.engineOffersTunnel = false
        let without = conditions
        rig.mirror.update { $0 = without }
        await waitUntil("without the tunnel") { rig.mirror.snapshot.mainFrameStatus == .engineWithoutTunnel }
        XCTAssertEqual(rig.ports.subscriptions, 0, "nothing asked of an engine without the tunnel")

        activate(rig, mainFrame: page)
        await waitUntil("waiting for the list") { rig.mirror.snapshot.mainFrameStatus == .waiting }
        rig.ports.set([Int64(other)])
        await waitUntil("not admitted") { rig.mirror.snapshot.mainFrameStatus == .notAdmitted(page) }
        XCTAssertNil(connect(page))

        rig.ports.set([Int64(other), Int64(page)])
        await waitUntil("mirrored") { rig.mirror.snapshot.mainFrameStatus == .mirrored(page) }
        XCTAssertTrue(rig.mirror.snapshot.newlyAdmitted.contains(page))

        let elsewhere = URL(string: "https://example.com/")
        rig.mirror.update { $0.mainFrame = elsewhere }
        await waitUntil("not loopback") { rig.mirror.snapshot.mainFrameStatus == .notLoopback }
    }

    func testTheObserverIsToldOfEachChange() async throws {
        let rig = try await rig()
        let port = try LocalSocket.freePorts(1)[0]
        let seen = Recorder<EngineLoopbackMirror.Snapshot>()
        rig.mirror.setObserver { seen.append($0) }
        rig.ports.set([Int64(port)])
        activate(rig, mainFrame: port)
        await waitUntil("the observer sees the port listen") {
            seen.values.last?.mainFrameStatus == .mirrored(port)
        }
        rig.mirror.close()
        try? await Task.sleep(for: .milliseconds(100))
        XCTAssertNil(connect(port))
    }

    // MARK: The engine's connection

    @MainActor
    func testAHostConnectionsMirrorWaitsForAWelcomeAndClosesWithTheHost() async throws {
        let rig = try await rig()
        let device = try IOSTestIdentity.make(commonName: "iPad", in: try XCTUnwrap(root))
        let configuration = HostConnection.Configuration(primary: rig.engine.endpoint, fallback: nil,
                                                         identity: device.device,
                                                         trust: .pinned(rig.engine.certificateDER),
                                                         client: IOSClientScenarios.phoneInfo())
        let host = HostConnection(configuration: configuration, appState: nil)
        let port = try LocalSocket.freePorts(1)[0]
        let page = URL(string: "http://localhost:\(port)/")
        host.loopbackMirror.update {
            $0.previewOnScreen = true
            $0.foreground = true
            $0.mainFrame = page
        }
        await waitUntil("the views' conditions arrive") { host.loopbackMirror.snapshot.conditions.mainFrame == page }
        let before = host.loopbackMirror.snapshot
        XCTAssertNil(before.conditions.engineOffersTunnel, "no welcome yet")
        XCTAssertFalse(before.isActive)
        XCTAssertEqual(before.mainFrameStatus, .inactive, "not «update the engine» before it is known")

        await host.stop()
        host.loopbackMirror.update { $0.engineOffersTunnel = true }
        try? await Task.sleep(for: .milliseconds(100))
        XCTAssertFalse(host.loopbackMirror.snapshot.isActive, "a stopped host's mirror never opens again")
        XCTAssertNil(connect(port))
    }
}

// MARK: - Doubles

/// The engine's list of admitted ports as the mirror follows it: the list now on each
/// subscription, then every change.
final class PortsSource: @unchecked Sendable {
    private let lock = NSLock()
    private var ports: [Int64]?
    private var continuations: [UUID: AsyncStream<[Int64]>.Continuation] = [:]
    private var opened = 0

    /// Feeds opened so far.
    var subscriptions: Int { lock.withLock { opened } }

    func set(_ ports: [Int64]) {
        let all = lock.withLock { () -> [AsyncStream<[Int64]>.Continuation] in
            self.ports = ports
            return Array(continuations.values)
        }
        for continuation in all { continuation.yield(ports) }
    }

    func feed() -> AsyncStream<[Int64]> {
        let (stream, continuation) = AsyncStream.makeStream(of: [Int64].self)
        let id = UUID()
        let now = lock.withLock { () -> [Int64]? in
            opened += 1
            continuations[id] = continuation
            return ports
        }
        if let now { continuation.yield(now) }
        continuation.onTermination = { [weak self] _ in
            guard let self else { return }
            lock.withLock { _ = self.continuations.removeValue(forKey: id) }
        }
        return stream
    }
}

final class Recorder<Value>: @unchecked Sendable {
    private let lock = NSLock()
    private var _values: [Value] = []

    var values: [Value] { lock.withLock { _values } }

    func append(_ value: Value) {
        lock.withLock { _values.append(value) }
    }
}

/// A plain BSD socket on loopback, for what another process of the device does: connect to
/// the mirror, or hold one of its ports.
final class LocalSocket: @unchecked Sendable {
    let fd: Int32
    private let lock = NSLock()
    private var isClosed = false

    private init(fd: Int32) {
        self.fd = fd
    }

    /// A connection to `port` on `127.0.0.1` or `::1`; nil when the system refuses it.
    static func connect(port: UInt16, family: EngineLoopbackMirror.Families) -> LocalSocket? {
        let fd = socket(family == .ipv4 ? AF_INET : AF_INET6, SOCK_STREAM, 0)
        guard fd >= 0 else { return nil }
        configure(fd)
        let result = withAddress(port: port, family: family) { Darwin.connect(fd, $0, $1) }
        guard result == 0 else {
            Darwin.close(fd)
            return nil
        }
        return LocalSocket(fd: fd)
    }

    /// A connection to `port` on an IPv4 address of this machine.
    static func connect(port: UInt16, ipv4 address: in_addr) -> LocalSocket? {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { return nil }
        configure(fd)
        var target = sockaddr_in()
        target.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        target.sin_family = sa_family_t(AF_INET)
        target.sin_port = port.bigEndian
        target.sin_addr = address
        let result = withUnsafePointer(to: &target) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                Darwin.connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        guard result == 0 else {
            Darwin.close(fd)
            return nil
        }
        return LocalSocket(fd: fd)
    }

    /// A listening socket on `port`, as another app would hold it; nil when the bind fails.
    static func listen(port: UInt16, family: EngineLoopbackMirror.Families, reuse: Bool = false) -> LocalSocket? {
        let fd = socket(family == .ipv4 ? AF_INET : AF_INET6, SOCK_STREAM, 0)
        guard fd >= 0 else { return nil }
        var on: Int32 = 1
        if family == .ipv6 { setsockopt(fd, IPPROTO_IPV6, IPV6_V6ONLY, &on, socklen_t(MemoryLayout<Int32>.size)) }
        if reuse {
            setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &on, socklen_t(MemoryLayout<Int32>.size))
            setsockopt(fd, SOL_SOCKET, SO_REUSEPORT, &on, socklen_t(MemoryLayout<Int32>.size))
        }
        let bound = withAddress(port: port, family: family) { bind(fd, $0, $1) }
        guard bound == 0, Darwin.listen(fd, 16) == 0 else {
            Darwin.close(fd)
            return nil
        }
        return LocalSocket(fd: fd)
    }

    /// Its own port; both families keep it in the same place.
    var localPort: UInt16 {
        var address = sockaddr_in()
        var length = socklen_t(MemoryLayout<sockaddr_in>.size)
        _ = withUnsafeMutablePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { getsockname(fd, $0, &length) }
        }
        return UInt16(bigEndian: address.sin_port)
    }

    /// Ports free on both loopback addresses now, from the system's ephemeral range.
    static func freePorts(_ count: Int) throws -> [UInt16] {
        var found: [UInt16] = []
        var held: [LocalSocket] = []
        defer { for socket in held { socket.close() } }
        var attempts = 0
        while found.count < count {
            attempts += 1
            guard attempts < count * 20 else { throw XCTSkip("no free loopback ports") }
            guard let four = listen(port: 0, family: .ipv4) else { continue }
            held.append(four)
            let port = four.localPort
            guard let six = listen(port: port, family: .ipv6) else { continue }
            held.append(six)
            found.append(port)
        }
        return found
    }

    /// An IPv4 address of an interface that is up and not loopback, if the machine has one.
    static func nonLoopbackIPv4Address() -> in_addr? {
        var list: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&list) == 0, let first = list else { return nil }
        defer { freeifaddrs(list) }
        var cursor: UnsafeMutablePointer<ifaddrs>? = first
        while let entry = cursor {
            defer { cursor = entry.pointee.ifa_next }
            let flags = Int32(entry.pointee.ifa_flags)
            guard let address = entry.pointee.ifa_addr, address.pointee.sa_family == sa_family_t(AF_INET),
                  flags & IFF_UP != 0, flags & IFF_LOOPBACK == 0 else { continue }
            return address.withMemoryRebound(to: sockaddr_in.self, capacity: 1) { $0.pointee.sin_addr }
        }
        return nil
    }

    func send(_ data: Data) -> Bool {
        data.withUnsafeBytes { buffer in
            Darwin.send(fd, buffer.baseAddress, buffer.count, 0) == buffer.count
        }
    }

    /// Up to `count` bytes, waiting at most a few seconds; what came before the end or the wait.
    func receive(count: Int) -> Data {
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 65_536)
        while data.count < count {
            let read = recv(fd, &buffer, buffer.count, 0)
            guard read > 0 else { break }
            data.append(contentsOf: buffer[0..<read])
        }
        return data
    }

    /// Whether the other side closed (end of stream or reset) within the receive timeout.
    func endedByPeer() -> Bool {
        var buffer = [UInt8](repeating: 0, count: 4096)
        while true {
            let read = recv(fd, &buffer, buffer.count, 0)
            if read == 0 { return true }
            if read < 0 { return errno == ECONNRESET || errno == EPIPE }
        }
    }

    func close() {
        let first = lock.withLock { () -> Bool in
            defer { isClosed = true }
            return !isClosed
        }
        if first { Darwin.close(fd) }
    }

    private static func configure(_ fd: Int32) {
        var timeout = timeval(tv_sec: 5, tv_usec: 0)
        setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, socklen_t(MemoryLayout<timeval>.size))
        var on: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))
    }

    private static func withAddress<T>(port: UInt16, family: EngineLoopbackMirror.Families,
                                       _ body: (UnsafePointer<sockaddr>, socklen_t) -> T) -> T {
        if family == .ipv4 {
            var address = sockaddr_in()
            address.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
            address.sin_family = sa_family_t(AF_INET)
            address.sin_port = port.bigEndian
            address.sin_addr = in_addr(s_addr: INADDR_LOOPBACK.bigEndian)
            return withUnsafePointer(to: &address) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { body($0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
            }
        }
        var address = sockaddr_in6()
        address.sin6_len = UInt8(MemoryLayout<sockaddr_in6>.size)
        address.sin6_family = sa_family_t(AF_INET6)
        address.sin6_port = port.bigEndian
        address.sin6_addr = in6addr_loopback
        return withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { body($0, socklen_t(MemoryLayout<sockaddr_in6>.size)) }
        }
    }
}
