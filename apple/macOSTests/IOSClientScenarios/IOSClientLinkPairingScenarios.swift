// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The iPhone's pairing flow pairs with the `koecode://pair` link of
/// `pairing.open` (the path a scanned QR, a pasted link and an opened URL share), pinning the
/// link's `fp` before the one-time token goes out. The harness engine listens only on
/// 127.0.0.1, so the link's hosts are swapped for it, keeping `fp`, `t` and `n`.
extension IOSClientScenarios {

    /// Delay only the bridge. The socket, TLS, greeting, claim and authenticated
    /// connections are those of the isolated loopback engine.
    @MainActor
    func testSlowBridgeHasItsOwnBudgetForLinkAndReconnect() async throws {
        let engine = try await startTCPEngine()
        let endpoint = try endpoint(engine)
        let window = try await openPairingWindow(engine)
        var link = try PairingLink(parsing: window.link)
        link.hosts = []
        link.tailcat = try TailcatLinkTests.address()
        let phone = try IOSTestIdentity.make(commonName: "Phone", in: engine.root)
        let tunnel = FakeEngineTunnel(delay: .seconds(11), port: endpoint.port)
        let sandbox = try makeSandbox(engine)
        var environment = EnginePairingFlow.Environment(identity: { phone.device },
            deviceName: "Phone", client: Self.phoneInfo())
        environment.makeTunnel = { _, _ in tunnel }
        let flow = EnginePairingFlow(environment: environment, macRegistry: sandbox.registry, pins: sandbox.pins)
        defer { flow.cancel() }
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success)
        let mac = try XCTUnwrap(flow.pairedMac)
        var config = try XCTUnwrap(HostConnection.Configuration(pairedMac: mac, pins: sandbox.pins,
            identity: phone.device, client: Self.phoneInfo()))
        config.tunnel = tunnel
        let host = HostConnection(configuration: config, appState: nil)
        let state = await host.connect()
        XCTAssertTrue(state.isConnected)
        try await waitUntil(5, "the bridge reports a direct Tailcat path") {
            host.connectionPath == .tailcatDirect
        }
        XCTAssertEqual(tunnel.opens.count, 3)
        await host.stop()
    }

    // MARK: Pairing with a link

    @MainActor
    func testLink_pairsWithTheTokenTryingTheHostsInOrder() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let log = IOSTransportLog()
        let flow = pairingFlow(sandbox, identity: identity, log: log)
        let target = try endpoint(engine)

        // The first host does not answer (the engine is not on IPv6), the second one does; the
        // Tailscale name comes last, as pairlink adds it.
        var link = try PairingLink(parsing: window.link)
        link.hosts = ["::1", target.host, "studio.tail1234.ts.net"]
        link.port = target.port
        if link.name == nil { link.name = "Studio" }
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success, "paired with the link\n\(engine.logSinceStart())")

        // The hosts in order; one pairing.claim with the token and no PIN, on the host that answered.
        XCTAssertEqual(log.all.prefix(2).map { $0.inner.endpoint.host }, ["::1", "127.0.0.1"])
        let dialled = try XCTUnwrap(log.all.first { !$0.sent.isEmpty }?.inner)
        XCTAssertEqual(dialled.connectedEndpoint?.host, "127.0.0.1")
        let claims = Self.claims(log.sent)
        XCTAssertEqual(claims.count, 1, "a single pairing.claim goes out")
        XCTAssertEqual(claims.first?.token, link.token)
        XCTAssertTrue(Self.pinExchanges(log.sent).isEmpty, "no PIN exchange with a link")
        XCTAssertEqual(claims.first?.client.kind, .ios)

        // Reconnected authenticated, pinning the certificate whose SPKI is the link's fp.
        let welcome = try XCTUnwrap(flow.pairedWelcome)
        XCTAssertTrue(welcome.authenticated)
        let presented = try XCTUnwrap(dialled.serverCertificateDER)
        XCTAssertTrue(link.matches(certificateDER: presented), "the engine of the link presented its certificate")

        XCTAssertEqual(sandbox.registry.macs.count, 1)
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertEqual(mac.name, link.name, "the link's name")
        XCTAssertEqual(mac.routes.source, .link(link.endpoints))
        XCTAssertEqual(mac.port, target.port)
        XCTAssertTrue(mac.hasDeviceId(try XCTUnwrap(welcome.deviceID)))
        XCTAssertEqual(mac.engineId, welcome.engine.engineID)
        XCTAssertEqual(sandbox.registry.activeMacId, mac.id)
        XCTAssertEqual(sandbox.pins.pinnedCertificate(for: mac.id), presented, "the pin is engine_certificate")
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 1)
    }

    /// Map the first host to a separate loopback listener. Only the engine owns the key.
    @MainActor
    func testLink_wrongKeyThenAuthenticatedWinner() async throws {
        for bridge in [false, true] {
            let engine = try await startTCPEngine()
            let target = try endpoint(engine)
            let other = try IOSTestIdentity.make(commonName: "Other", in: engine.root)
            let peer = try await FakeTunnelEngine.start(identity: other)
            defer { peer.stop() }
            let window = try await openPairingWindow(engine)
            var link = try PairingLink(parsing: window.link)
            link.hosts = bridge ? ["::1"] : ["::1", target.host]
            link.port = target.port
            link.tailcat = bridge ? try TailcatLinkTests.address() : nil
            let sandbox = try makeSandbox(engine)
            let identity = try IOSTestIdentity.make(commonName: "Phone", in: engine.root)
            let log = IOSTransportLog()
            var environment = EnginePairingFlow.Environment(identity: { identity.device },
                deviceName: "Phone", client: Self.phoneInfo(), makeTransport: { endpoint, device, trust in
                    let destination = endpoint.host == "::1" ? peer.endpoint : endpoint
                    let transport = RecordingTransport(EngineTCPTransport(primary: destination,
                                                                          identity: device, trust: trust))
                    log.append(transport)
                    return transport
                })
            let tunnel = FakeEngineTunnel(port: target.port)
            environment.makeTunnel = { _, _ in tunnel }
            let flow = EnginePairingFlow(environment: environment, macRegistry: sandbox.registry, pins: sandbox.pins)
            defer { flow.cancel() }
            await flow.pair(linkText: link.absoluteString)
            XCTAssertEqual(flow.phase, .success)
            XCTAssertEqual(flow.pairedWelcome?.authenticated, true)
            XCTAssertEqual(Self.claims(log.sent).count, 1)
            XCTAssertEqual(log.all.first?.inner.endpoint, peer.endpoint)
            XCTAssertEqual(tunnel.opens.isEmpty, !bridge)
            XCTAssertGreaterThanOrEqual(peer.accepted, 1)
            XCTAssertTrue(peer.clientCertificates.isEmpty)
            XCTAssertTrue(peer.requests.isEmpty)
            XCTAssertEqual(peer.bytesReceived, 0)
        }
    }

    /// Three refused loopback sockets leave one scheduled direct when the bridge starts.
    /// The bridge itself presents the wrong key on both rounds and on the next reconnect.
    @MainActor
    func testWrongBridgeCannotStopALaterDirect() async throws {
        let engine = try await startTCPEngine()
        let live = try endpoint(engine)
        let peer = try await FakeTunnelEngine.start(identity: IOSTestIdentity.make(commonName: "Other", in: engine.root))
        defer { peer.stop() }
        let closed = try (0..<3).map { _ in try Self.closedPort() }
        let dead = ["one.test", "two.test", "three.test"]
        let window = try await openPairingWindow(engine)
        var link = try PairingLink(parsing: window.link)
        link.hosts = dead + [live.host]
        link.port = live.port
        link.tailcat = try TailcatLinkTests.address()
        let sandbox = try makeSandbox(engine)
        let phone = try IOSTestIdentity.make(commonName: "Phone", in: engine.root)
        let tunnel = FakeEngineTunnel(port: peer.endpoint.port)
        let log = IOSTransportLog()
        var environment = EnginePairingFlow.Environment(identity: { phone.device },
            deviceName: "Phone", client: Self.phoneInfo(), makeTransport: { endpoint, device, trust in
                let target = dead.firstIndex(of: endpoint.host).map {
                    EngineTCPEndpoint(host: live.host, port: closed[$0])
                } ?? endpoint
                let transport = RecordingTransport(EngineTCPTransport(primary: target, identity: device, trust: trust))
                log.append(transport)
                return transport
            })
        environment.makeTunnel = { _, _ in tunnel }
        let flow = EnginePairingFlow(environment: environment, macRegistry: sandbox.registry, pins: sandbox.pins)
        defer { flow.cancel() }
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success)
        XCTAssertEqual(Self.claims(log.sent).count, 1)
        let mac = try XCTUnwrap(flow.pairedMac)
        var config = try XCTUnwrap(HostConnection.Configuration(pairedMac: mac, pins: sandbox.pins,
            identity: phone.device, client: Self.phoneInfo()))
        config.direct = closed.map { .init(host: live.host, port: $0) } + [live]
        config.tunnel = tunnel
        let host = HostConnection(configuration: config, appState: nil)
        let state = await host.connect()
        XCTAssertTrue(state.isConnected)
        XCTAssertEqual(host.connectionPath, .lan)
        await host.stop()
        XCTAssertEqual(tunnel.opens.count, 3)
        XCTAssertEqual(peer.accepted, 3)
        XCTAssertTrue(peer.clientCertificates.isEmpty)
        XCTAssertTrue(peer.requests.isEmpty)
        XCTAssertEqual(peer.bytesReceived, 0)
    }

    // MARK: Another fingerprint

    @MainActor
    func testLink_anotherFingerprintSendsNoToken() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let log = IOSTransportLog()
        let flow = pairingFlow(sandbox, identity: identity, log: log)
        let target = try endpoint(engine)

        var link = try PairingLink(parsing: window.link)
        link.hosts = [target.host]
        link.port = target.port
        link.fingerprint = String(repeating: "0", count: 64)
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .failed(.linkMismatch))
        XCTAssertEqual(EnginePairingError.linkMismatch.message, L10n.pairingErrorLinkMismatch)
        XCTAssertGreaterThanOrEqual(log.count, 1, "it did connect")
        XCTAssertTrue(Self.claims(log.sent).isEmpty, "the token is not sent to an engine that is not the link's")
        XCTAssertEqual(log.count, 1, "no other host and no reconnection")
        assertNothingSaved(sandbox)

        // The window is still open: the real link pairs.
        link.fingerprint = try PairingLink(parsing: window.link).fingerprint
        let again = pairingFlow(try makeSandbox(engine), identity: identity, log: IOSTransportLog())
        await again.pair(linkText: link.absoluteString)
        XCTAssertEqual(again.phase, .success, "the token was not spent\n\(engine.logSinceStart())")
    }

    // MARK: A used link, a link without a name, and a text that is not a link

    // MARK: Tailcat address

    /// Paired by the LAN, the entry keeps the link's `tc` in the keychain (not in the entry);
    /// pairing the same engine again takes the new link's `tc` and keeps the node key.
    @MainActor
    func testLink_pairedByTheLANKeepsTheTailcatAddressAndRePairingKeepsTheNodeKey() async throws {
        let engine = try await startTCPEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let target = try endpoint(engine)

        func link(tailcat: String) async throws -> PairingLink {
            var link = try PairingLink(parsing: try await openPairingWindow(engine).link)
            link.hosts = [target.host]
            link.port = target.port
            link.tailcat = tailcat
            return link
        }

        let firstAddress = try TailcatLinkTests.address()
        let first = try await link(tailcat: firstAddress)
        let flow = pairingFlow(sandbox, identity: identity, log: IOSTransportLog())
        await flow.pair(linkText: first.absoluteString)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        let credentials = sandbox.registry.tailcatCredentials
        XCTAssertEqual(credentials.address(for: mac.id), firstAddress)
        let key = try XCTUnwrap(credentials.nodePrivateKey(for: mac.id))
        let file = try String(contentsOf: sandbox.storeURL, encoding: .utf8)
        XCTAssertFalse(file.contains(firstAddress), "tc only in the keychain, not in the entries' file")

        let secondAddress = try TailcatLinkTests.address()
        let again = pairingFlow(sandbox, identity: identity, log: IOSTransportLog())
        await again.pair(linkText: try await link(tailcat: secondAddress).absoluteString)
        XCTAssertEqual(again.phase, .success, "\(engine.logSinceStart())")
        XCTAssertEqual(sandbox.registry.macs.map(\.id), [mac.id], "the same entry, found by its certificate")
        XCTAssertEqual(credentials.address(for: mac.id), secondAddress, "the new link's tc")
        XCTAssertEqual(credentials.nodePrivateKey(for: mac.id), key, "the node key is kept")
    }

    @MainActor
    func testLink_usedLinkIsRefusedAndSavesNothing() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let target = try endpoint(engine)
        var link = try PairingLink(parsing: window.link)
        link.hosts = [target.host]
        link.port = target.port
        link.name = nil

        // A link without `n`: the entry takes engine_name.
        let first = try makeSandbox(engine)
        let flow = pairingFlow(first, identity: identity, log: IOSTransportLog())
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        let welcome = try XCTUnwrap(flow.pairedWelcome)
        XCTAssertEqual(first.registry.macs.first?.name, welcome.engine.engineName)
        XCTAssertNil(first.registry.macs.first?.remoteHost, "no *.ts.net host in the link")

        // The same link again: its token was claimed, which closed its window (pairing_closed).
        let second = try makeSandbox(engine)
        let log = IOSTransportLog()
        let reused = pairingFlow(second, identity: identity, log: log)
        await reused.pair(linkText: link.absoluteString)
        XCTAssertEqual(reused.phase, .failed(.linkUsed), "\(engine.logSinceStart())")
        XCTAssertEqual(EnginePairingError.linkUsed.message, L10n.pairingErrorLinkUsed)
        XCTAssertEqual(Self.claims(log.sent).count, 1)
        XCTAssertEqual(log.count, 1, "no reconnection after a refused claim")
        assertNothingSaved(second)

        // And with a newer window open on the Mac: the old token is wrong (invalid_credentials).
        let newer = try await openPairingWindow(engine)
        XCTAssertNotEqual(try PairingLink(parsing: newer.link).token, link.token)
        let stale = IOSTransportLog()
        // A fresh registry lets the engine itself reject the stale token.
        let third = try makeSandbox(engine)
        let again = pairingFlow(third, identity: identity, log: stale)
        await again.pair(linkText: link.absoluteString)
        XCTAssertEqual(again.phase, .failed(.linkUsed), "\(engine.logSinceStart())")
        XCTAssertEqual(Self.claims(stale.sent).count, 1)
        XCTAssertEqual(stale.count, 1)
        assertNothingSaved(third)

        // Not a pairing link: nothing connects.
        let notALink = pairingFlow(second, identity: identity, log: log)
        await notALink.pair(linkText: "koecode://glasses?x=1")
        XCTAssertEqual(notALink.phase, .failed(.invalidLink))
        XCTAssertEqual(EnginePairingError.invalidLink.message, L10n.pairingErrorInvalidLink)
        XCTAssertEqual(log.count, 1)
        assertNothingSaved(second)

        let errors: [EnginePairingError] = [.wrongPin, .pairingClosed, .rateLimited, .certificateMismatch, .unreachable,
                                            .invalidLink, .linkMismatch, .linkUsed]
        XCTAssertEqual(Set(errors.map(\.message)).count, errors.count, "every error has its own text")
    }
}
