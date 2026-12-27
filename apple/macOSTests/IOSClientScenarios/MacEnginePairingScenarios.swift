// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac pairs with another engine through `MacEngines`' pairing environment: the shared
/// `EnginePairingFlow`, the Mac's client identity, `hello` as `mac_app`, and its own engine
/// refused. Against an engine of the harness listening on TCP.
extension IOSClientScenarios {

    /// `MacEngines` over a throwaway registry and pin store, whose pairing flow presents
    /// `identity` and records its transports in `log`.
    @MainActor
    func macPairing(_ sandbox: PairingSandbox, identity: IOSTestIdentity, log: IOSTransportLog,
                    own: EnginePairingFlow.OwnEngine = .init()) -> (MacEngines, EnginePairingFlow) {
        let engines = MacEngines(appState: AppState(), registry: sandbox.registry, pins: sandbox.pins,
                                 client: MacEngines.clientInfo(), identity: { .ready(identity.device) },
                                 makeIdentity: { identity.device })
        engines.ownEngine = { own }
        let environment = engines.pairingEnvironment { endpoint, identity, trust in
            let transport = RecordingTransport(EngineTCPTransport(primary: endpoint, identity: identity, trust: trust))
            log.append(transport)
            return transport
        }
        let flow = engines.makePairingFlow(environment: environment)
        addTeardownBlock { @MainActor in
            flow.cancel()
            await engines.stop()
        }
        return (engines, flow)
    }

    @MainActor
    func testMacPairing_pinPairsAsAMacAppShowingTheFingerprint() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: engine.root)
        let log = IOSTransportLog()
        let (_, flow) = macPairing(sandbox, identity: identity, log: log)
        let target = try endpoint(engine)

        await flow.connect(host: target.host, port: target.port)
        XCTAssertEqual(flow.phase, .awaitingPin, "\(engine.logSinceStart())")
        let presented = try XCTUnwrap(log.all.first?.inner.serverCertificateDER)
        let fingerprint = try XCTUnwrap(PairingLink.spkiFingerprint(ofCertificateDER: presented))
        XCTAssertEqual(flow.presentedFingerprint, PairingLink.shortFingerprint(hex: fingerprint),
                       "the short fingerprint of the engine that answered, to compare")
        XCTAssertEqual(flow.presentedFingerprint?.count, 19, "four groups of four")

        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        let exchange = try XCTUnwrap(Self.pinExchanges(log.sent).first)
        XCTAssertEqual(exchange.client.kind, .macApp, "the Mac pairs as mac_app")
        XCTAssertFalse(Self.frames(log.sent, contain: window.pin), "the PIN travels in no frame")
        XCTAssertEqual(sandbox.registry.macs.count, 1)
        let mac = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertEqual(sandbox.pins.pinnedCertificate(for: mac.id), presented)
        XCTAssertEqual(mac.addressLine, "127.0.0.1:\(target.port)")
    }

    @MainActor
    func testMacPairing_aWrongPinAsksAgainAndSavesNothing() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: engine.root)
        let (_, flow) = macPairing(sandbox, identity: identity, log: IOSTransportLog())
        let target = try endpoint(engine)

        await flow.connect(host: target.host, port: target.port)
        let wrong = window.pin == "000000" ? "111111" : "000000"
        await flow.pair(pin: wrong)
        XCTAssertEqual(flow.phase, .awaitingPin)
        XCTAssertEqual(flow.pinError, .wrongPin)
        assertNothingSaved(sandbox)

        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .success, "the right PIN on the same connection\n\(engine.logSinceStart())")
    }

    @MainActor
    func testMacPairing_aLinkPairsAndALinkOfAnotherEngineSendsNoToken() async throws {
        let engine = try await startTCPEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: engine.root)
        let log = IOSTransportLog()
        let (_, flow) = macPairing(sandbox, identity: identity, log: log)
        let target = try endpoint(engine)

        var other = try PairingLink(parsing: try await openPairingWindow(engine).link)
        other.hosts = [target.host]
        other.port = target.port
        other.fingerprint = String(repeating: "0", count: 64)
        await flow.pair(linkText: other.absoluteString)
        XCTAssertEqual(flow.phase, .failed(.linkMismatch))
        XCTAssertTrue(Self.claims(log.sent).isEmpty, "the token is not sent")
        assertNothingSaved(sandbox)

        var link = try PairingLink(parsing: try await openPairingWindow(engine).link)
        link.hosts = [target.host]
        link.port = target.port
        await flow.pair(linkText: link.absoluteString)
        XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        XCTAssertEqual(Self.claims(log.sent).last?.client.kind, .macApp)
        XCTAssertEqual(sandbox.registry.macs.count, 1)
    }

    @MainActor
    func testMacPairing_pairingAgainUpdatesTheEntry() async throws {
        let engine = try await startTCPEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: engine.root)
        let (_, flow) = macPairing(sandbox, identity: identity, log: IOSTransportLog())
        let target = try endpoint(engine)

        for _ in 0..<2 {
            let window = try await openPairingWindow(engine)
            await flow.connect(host: target.host, port: target.port)
            await flow.pair(pin: window.pin)
            XCTAssertEqual(flow.phase, .success, "\(engine.logSinceStart())")
        }
        XCTAssertEqual(sandbox.registry.macs.count, 1, "the same certificate keeps its entry")
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 1)
    }

    @MainActor
    func testMacPairing_theOwnEngineIsRefused() async throws {
        let engine = try await startTCPEngine()
        let window = try await openPairingWindow(engine)
        let own = EnginePairingFlow.OwnEngine(engineId: nil,
                                              spkiFingerprints: [try PairingLink(parsing: window.link).fingerprint])
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: engine.root)
        let log = IOSTransportLog()
        let (_, flow) = macPairing(sandbox, identity: identity, log: log, own: own)
        let target = try endpoint(engine)

        // Its link: refused before anything is dialled.
        await flow.pair(linkText: window.link)
        XCTAssertEqual(flow.phase, .failed(.ownEngine))
        XCTAssertEqual(log.count, 0, "nothing is dialled for the own engine's link")
        XCTAssertEqual(EnginePairingError.ownEngine.message, L10n.pairingErrorOwnEngine)

        // Its address: refused once its certificate is seen, before the PIN is asked for.
        await flow.connect(host: target.host, port: target.port)
        XCTAssertEqual(flow.phase, .failed(.ownEngine))
        XCTAssertTrue(Self.pinExchanges(log.sent).isEmpty)
        assertNothingSaved(sandbox)
    }

    @MainActor
    func testMacPairing_theOwnEngineIsRefusedByItsEngineId() async throws {
        let engine = try await startTCPEngine()
        let unix = unixClient(engine, name: "own engine")
        let state = await unix.connect()
        guard case .connected(let info) = state else { return XCTFail("no welcome: \(state)") }
        await unix.disconnect()
        _ = try await openPairingWindow(engine)
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: engine.root)
        let (_, flow) = macPairing(sandbox, identity: identity, log: IOSTransportLog(),
                                   own: .init(engineId: info.engineID))
        let target = try endpoint(engine)

        await flow.connect(host: target.host, port: target.port)
        XCTAssertEqual(flow.phase, .failed(.ownEngine))
        assertNothingSaved(sandbox)
    }

    @MainActor
    func testMacPairing_fingerprintsAndAddressLines() {
        XCTAssertEqual(PairingLink.shortFingerprint(hex: "1a2b3c4d5e6f7a8b9c0d"), "1A2B 3C4D 5E6F 7A8B")
        XCTAssertEqual(PairingLink.fullFingerprint(hex: "1a2b3c4d5e6f7a8b"), "1A2B 3C4D 5E6F 7A8B")
        XCTAssertFalse(EnginePairingFlow.OwnEngine().matches(engineId: "e1"), "an unknown own engine matches nothing")
        XCTAssertTrue(EnginePairingFlow.OwnEngine(engineId: "e1").matches(engineId: "e1"))
        let base = PairedMac(id: UUID(), name: "Server", localHost: "192.0.2.10", remoteHost: nil, port: 8765,
                             deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil)
        XCTAssertEqual(base.addressLine, "192.0.2.10:8765")
        var tailscaleOnly = base
        tailscaleOnly.routes = .legacy(local: "", remote: "server.tail1234.ts.net", port: 8765)
        XCTAssertEqual(tailscaleOnly.addressLine, "server.tail1234.ts.net:8765")
        var remoteOnly = tailscaleOnly
        remoteOnly.routes.source = .link([])
        XCTAssertEqual(remoteOnly.addressLine, L10n.enginesRemoteAccess,
                       "no address of its own: never the Tailcat one")
        var ipv6 = base
        ipv6.routes.source = .link([.init(host: "fd00::1", port: 8765)])
        XCTAssertEqual(ipv6.addressLine, "[fd00::1]:8765")
    }
}
