// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac as a client of a remote engine through its own engine's forward, with two harness
/// engines and one local relay: engine A plays the Mac's local engine (reached over its Unix
/// socket, as the app reaches it) and engine B the remote one. The shared client layer pairs
/// with B through A's `remote.forward`, comes back as a device with B's window closed, gets a
/// new forward after A restarts, and closes the forward when it is done.
extension TailcatClientScenarios {
    /// A harness engine on 127.0.0.1 whose remote access uses `relay`, ready once its pairing
    /// link carries its `tc`.
    func startTailcatEngine(relay: TailcatTestRelay) async throws -> EngineHarness {
        var options = EngineHarness.Options()
        options.extraArguments = ["--tailcat-derp", relay.hostPort, "--tailcat-derp-insecure", "--debug"]
        return try await startTCPEngine(options)
    }

    /// The Mac's `hello.client` for a remote engine.
    static func macInfo() -> ClientInfo {
        ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test",
                   osVersion: ProcessInfo.processInfo.operatingSystemVersionString, deviceModel: "Mac")
    }

    /// Whether something accepts TCP connections on 127.0.0.1:`port`.
    static func isListening(_ port: UInt16) -> Bool {
        guard let fd = openSocket(port) else { return false }
        close(fd)
        return true
    }

    /// A connection to 127.0.0.1:`port`, for the caller to close; nil when it is refused.
    static func openSocket(_ port: UInt16) -> Int32? {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { return nil }
        var address = sockaddr_in()
        address.sin_family = sa_family_t(AF_INET)
        address.sin_port = port.bigEndian
        address.sin_addr.s_addr = inet_addr("127.0.0.1")
        let connected = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) == 0
            }
        }
        guard connected else {
            close(fd)
            return nil
        }
        return fd
    }

    /// A tunnel that remembers the last port it opened.
    final class PortRecorder: EngineTunnel, @unchecked Sendable {
        let inner: any EngineTunnel
        private let lock = NSLock()
        private var port: UInt16?
        init(_ inner: any EngineTunnel) { self.inner = inner }
        var lastPort: UInt16? { lock.withLock { port } }
        func openBridge() async throws -> UInt16 {
            let opened = try await inner.openBridge()
            lock.withLock { port = opened }
            return opened
        }
        func currentPath() async -> EngineConnectionPath { await inner.currentPath() }
        func close() async { await inner.close() }
    }

    @MainActor
    func testTailcat_macReachesARemoteEngineThroughItsEnginesForward() async throws {
        guard let binary = TailcatTestRelay.binary(configuration) else {
            throw IOSClientSetupError("no test relay (KOE_TESTRELAY_BIN): run scripts/engine-scenarios.sh")
        }
        let relay = try TailcatTestRelay(binary: binary, for: self)
        let local = try await startTailcatEngine(relay: relay)
        let remote = try await startTailcatEngine(relay: relay)
        _ = try await tailcatLink(local)
        try await closePairingWindow(local)

        // The app's connection to its own engine, which reconnects by itself.
        let app = unixClient(local, name: "the Mac")
        let rpcs = SessionRPCLog()
        await app.setRPCObserver(rpcs.observer)
        try await connectOrFail(app, local)

        // Pairing with B's link whose LAN host is a black hole: only the forward reaches B, and
        // the flow pins B's certificate by the link's fp.
        var link = try await tailcatLink(remote)
        link.port = try endpoint(remote).port
        link.hosts = ["192.0.2.1"]
        let sandbox = try makeSandbox(remote)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: remote.root)

        // The app's own key for its forwards: its identity's, which the local engine gives on
        // `remote.forward_key`.
        let appIdentity = try XCTUnwrap(EngineRemoteForward.identity(of: identity.device))
        XCTAssertEqual(appIdentity.count, 64)
        XCTAssertEqual(appIdentity, appIdentity.lowercased())
        let givenKey = await EngineRemoteForward.forwardNodeKey(app, device: identity.device)
        let forwardKey = try XCTUnwrap(givenKey, "the local engine gives the identity's forward key")
        let identityKey = try await app.call(RPCMethods.RemoteForwardKey.self, .init(identity: appIdentity)).nodeKey
        XCTAssertEqual(forwardKey, identityKey, "the key to register is remote.forward_key's")
        XCTAssertEqual(rpcs.calls(RPCMethods.RemoteForwardKey.name).first?.params["identity"], .string(appIdentity))
        let log = IOSTransportLog()
        var environment = EnginePairingFlow.Environment(
            identity: { identity.device }, deviceName: "Test Mac", client: Self.macInfo(),
            makeTransport: { endpoint, identity, trust in
                let transport = RecordingTransport(EngineTCPTransport(primary: endpoint, identity: identity,
                                                                      trust: trust))
                log.append(transport)
                return transport
            })
        environment.makeTunnel = EngineRemoteForward.makeTunnel(device: identity.device, local: { app })
        let flow = EnginePairingFlow(environment: environment, macRegistry: sandbox.registry, pins: sandbox.pins)
        addTeardownBlock { @MainActor in flow.cancel() }
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success,
                       "paired through the forward\n\(local.logSinceStart())\n\(remote.logSinceStart())")
        XCTAssertEqual(Self.claims(log.sent).count, 1, "a single pairing.claim")
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertTrue(link.matches(certificateDER: try XCTUnwrap(sandbox.pins.pinnedCertificate(for: mac.id))))
        XCTAssertEqual(sandbox.registry.tailcatCredentials.address(for: mac.id), link.tailcat)
        flow.cancel()
        try await closePairingWindow(remote)

        // Back as a device with B's window closed, through a new forward.
        let (configuration, gate, tunnelsGate) = try XCTUnwrap(EngineRemoteForward.configuration(
            for: mac, pins: sandbox.pins, credentials: sandbox.registry.tailcatCredentials,
            identity: identity.device, client: Self.macInfo(),
            primary: EngineTCPEndpoint(host: "192.0.2.1", port: link.port),
            forwardNodeKey: forwardKey, local: { app }))
        var timed = configuration
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(200)
        timing.reconnectMaxDelay = .seconds(2)
        timed.timing = timing
        let ports = PortRecorder(gate)
        timed.tunnel = ports
        let connection = HostConnection(configuration: timed, appState: nil)
        addTeardownBlock {
            await connection.stop()
            await gate.retire()
            await tunnelsGate.retire()
        }
        _ = await connection.connect()
        let connected = try await waitUntil(20) { connection.isConnected && connection.info?.authenticated == true }
        XCTAssertTrue(connected, "authenticated through the forward\n\(local.logSinceStart())\n\(remote.logSinceStart())")
        XCTAssertEqual(connection.connectionPath?.isTailcat, true, "\(String(describing: connection.connectionPath))")
        let firstPort = try XCTUnwrap(ports.lastPort, "the connection went through a forward")
        let forwards = rpcs.calls(RPCMethods.RemoteForward.name)
        XCTAssertFalse(forwards.isEmpty)
        for forward in forwards {
            XCTAssertEqual(forward.params["identity"], .string(appIdentity), "every forward carries the app's identity")
        }
        XCTAssertTrue(Self.isListening(firstPort))

        // The remote engine crashes with one of its pages open: the forward of tunnels stays, and
        // the connection comes back.
        let pagePort = try await tunnelsGate.openBridge()
        let page = try XCTUnwrap(Self.openSocket(pagePort))
        defer { Darwin.close(page) }
        for _ in 0..<100 {
            if await tunnelsGate.currentPath() != .tailcat { break }
            try await Task.sleep(for: .milliseconds(50))
        }
        let pagePath = await tunnelsGate.currentPath()
        XCTAssertNotEqual(pagePath, .tailcat, "the page's stream reached the remote engine")
        let lost = connection.info?.clientID
        try remote.kill()
        try remote.start(reusingPort: true)
        let restarted = Date()
        let returned = try await waitUntil(60) { connection.isConnected && connection.info?.clientID != lost }
        XCTAssertTrue(returned, "back after the remote engine restarted\n\(local.logSinceStart())")
        print("back \(Date().timeIntervalSince(restarted)) s after the remote engine started again")
        let portBefore = ports.lastPort

        // The local engine restarts: its forwards are gone, and the connection comes back
        // through a new one.
        _ = try local.stop()
        try local.start()
        let back = try await waitUntil(60) {
            connection.isConnected && connection.info?.authenticated == true && ports.lastPort != portBefore
        }
        XCTAssertTrue(back, "back through a new forward after the local engine restarted\n\(local.logSinceStart())")
        let secondPort = try XCTUnwrap(ports.lastPort)
        XCTAssertTrue(Self.isListening(secondPort))

        // Done with the remote engine: the forward closes.
        await connection.stop()
        await gate.retire()
        let closed = try await waitUntil(5) { !Self.isListening(secondPort) }
        XCTAssertTrue(closed, "remote.forward_close stopped the forward's port")
    }
}
