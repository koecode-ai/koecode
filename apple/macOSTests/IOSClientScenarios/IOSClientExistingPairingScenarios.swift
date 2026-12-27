// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The pairings an iPhone already has keep working after the hand-over. The hand-over is simulated
/// with `identity.import` over the engine's Unix socket (role `mac_app`, which a
/// `koecode_testapp` engine grants the test host): a fixture Mac identity, and the Mac app's
/// `trusted_devices.json` naming a fixture iPhone with id D. The iPhone side holds what a
/// paired iPhone saves, in the test's own files: the entry M in `MacRegistry` and M's pin
/// (the fixture Mac's DER) in `trusted_devices.json`.
extension IOSClientScenarios {

    // MARK: A saved pairing connects

    @MainActor
    func testSavedPairingConnectsAuthenticatedWithoutPairing() async throws {
        let handover = try await prepareHandover()
        let mac = handover.mac
        let log = IOSTransportLog()
        let connection = try pairedHostConnection(handover, log: log)

        let state = await connection.connect()
        guard case .connected(let info) = state, info.authenticated else {
            return XCTFail("not authenticated with the saved pairing: \(state)\n\(handover.engine.logSinceStart())")
        }
        XCTAssertEqual(connection.status, .connected)
        XCTAssertFalse(connection.needsRepairing)
        XCTAssertTrue(Self.pairingCalls(log.sent).isEmpty, "no pairing call goes out")
        XCTAssertEqual(log.all.first?.inner.serverCertificateDER, handover.macIdentity.certificateDER,
                       "the engine presents the Mac's certificate handed over")

        // Query independently over Unix so the assertion itself cannot
        // populate the pinned client's registry.
        let unix = unixClient(handover.engine, name: "routes")
        try await connectOrFail(unix, handover.engine)
        let status = try await unix.call(RPCMethods.LocalNetworkStatus.self, .init()).status
        let rows = try XCTUnwrap(status.addresses)
        try await waitUntil(5, "advertised routes saved") {
            handover.sandbox.registry.macs.first?.routes.source == .advertised(rows)
        }
        try await waitUntil(5, "engine_id saved") { handover.sandbox.registry.macs.first?.engineId == info.engineID }
        let saved = try XCTUnwrap(handover.sandbox.registry.macs.first)
        XCTAssertEqual(handover.sandbox.registry.macs.count, 1)
        XCTAssertEqual(saved.id, mac.id)
        XCTAssertEqual(saved.name, info.engine.engineName, "the engine's name from welcome")
        XCTAssertEqual(connection.directEndpoints, saved.routes.snapshot)
        XCTAssertEqual(saved.remoteHost, mac.remoteHost)
        XCTAssertEqual(saved.port, mac.port)
        XCTAssertEqual(saved.deviceId, handover.deviceId, "D is kept")
        let welcomeDevice = try XCTUnwrap(info.welcome.deviceID)
        XCTAssertTrue(saved.hasDeviceId(welcomeDevice), "D compared as a UUID: \(welcomeDevice)")
        XCTAssertEqual(handover.sandbox.registry.activeMacId, mac.id)
        XCTAssertEqual(handover.sandbox.pins.trustedDevices.count, 1)
        XCTAssertEqual(handover.sandbox.pins.pinnedCertificate(for: mac.id), handover.macIdentity.certificateDER,
                       "the pin is the same")
    }

    // MARK: The engine's device id

    @MainActor
    func testSavedPairingAdoptsTheEnginesDeviceId() async throws {
        let other = UUID()
        let handover = try await prepareHandover(savedDeviceId: other)
        let connection = try pairedHostConnection(handover)

        let state = await connection.connect()
        guard case .connected(let info) = state, info.authenticated else {
            return XCTFail("not authenticated: \(state)\n\(handover.engine.logSinceStart())")
        }
        try await waitUntil(5, "the engine's device id adopted") {
            handover.sandbox.registry.macs.first?.deviceId == handover.deviceId
        }
        let saved = try XCTUnwrap(handover.sandbox.registry.macs.first)
        XCTAssertEqual(saved.id, handover.mac.id)
        XCTAssertEqual(saved.engineId, info.engineID)
        XCTAssertEqual(handover.sandbox.registry.macs.count, 1)
    }

    // MARK: Another certificate, a revoked device

    /// Another certificate (the key could not be handed over): the entry stays, «pair this Mac
    /// again», and pairing again with the PIN updates M (same `id`, hosts and port) with the
    /// new pin.
    @MainActor
    func testOtherCertificateKeepsTheEntryAndPairingAgainUpdatesIt() async throws {
        let handover = try await prepareHandover()
        let engine = handover.engine
        let sandbox = handover.sandbox
        let oldMac = try IOSTestIdentity.make(commonName: "Old Mac", in: engine.root)
        try sandbox.pins.addTrustedDevice(id: handover.mac.id, name: handover.mac.name,
                                          certificateDER: oldMac.certificateDER)
        let log = IOSTransportLog()
        let connection = try pairedHostConnection(handover, log: log)

        _ = await connection.connect()
        try await waitUntil(5, "certificate rejected") { connection.status == .certificateRejected }
        XCTAssertTrue(connection.needsRepairing)
        XCTAssertEqual(connection.statusMessage, L10n.hostStatusRepairNeeded)
        XCTAssertTrue(log.sent.isEmpty, "nothing is sent to a Mac with another certificate")
        await connection.disconnect()
        XCTAssertEqual(sandbox.registry.macs, [handover.mac], "the entry is not removed")
        XCTAssertEqual(sandbox.pins.pinnedCertificate(for: handover.mac.id), oldMac.certificateDER,
                       "nor its pin")

        // «Pair again»: the PIN pairing flow towards M's host.
        let window = try await openPairingWindow(engine)
        let flow = pairingFlow(sandbox, identity: handover.phone, log: IOSTransportLog())
        await flow.connect(repairing: handover.mac, host: handover.mac.localHost)
        XCTAssertEqual(flow.phase, .awaitingPin, "\(engine.logSinceStart())")
        await flow.pair(pin: window.pin)
        XCTAssertEqual(flow.phase, .success, "paired again\n\(engine.logSinceStart())")
        XCTAssertEqual(sandbox.registry.macs.count, 1, "no other entry")
        let saved = try XCTUnwrap(sandbox.registry.macs.first)
        XCTAssertEqual(saved.id, handover.mac.id)
        XCTAssertEqual(saved.localHost, handover.mac.localHost)
        XCTAssertEqual(saved.remoteHost, handover.mac.remoteHost)
        XCTAssertEqual(saved.port, handover.mac.port)
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 1)
        XCTAssertEqual(sandbox.pins.pinnedCertificate(for: saved.id), handover.macIdentity.certificateDER,
                       "the new pin is the engine's certificate")
        XCTAssertEqual(flow.pairedMac?.id, handover.mac.id)
    }

    /// `close {revoked}` and `welcome.authenticated == false`: the entry and its pin stay, and
    /// the connection says «pair this Mac again». The device revoked is one paired with the PIN
    /// after the hand-over: `device.revoke` does not reach the devices an import brought.
    @MainActor
    func testRevokedOrUnknownDeviceKeepsTheEntry() async throws {
        let handover = try await prepareHandover()
        let engine = handover.engine
        let sandbox = handover.sandbox
        let paired = try await pairTestClient(engine, name: "Paired iPhone")
        XCTAssertEqual(paired.engineCertificate, handover.macIdentity.certificateDER)
        var entry = handover.mac
        entry.deviceId = try XCTUnwrap(UUID(uuidString: paired.deviceID))
        sandbox.registry.update(entry)
        let connection = try pairedHostConnection(handover, phone: paired.device)
        let state = await connection.connect()
        guard case .connected(let info) = state, info.authenticated else {
            return XCTFail("not authenticated: \(state)\n\(engine.logSinceStart())")
        }

        let unix = unixClient(engine, name: "revoke")
        try await connectOrFail(unix, engine)
        _ = try await unix.call(RPCMethods.DeviceRevoke.self,
                                .init(deviceID: paired.deviceID), timeout: .seconds(10))
        await unix.disconnect()
        try await waitUntil(10, "revoked") { connection.status == .revoked }
        XCTAssertTrue(connection.needsRepairing)
        XCTAssertEqual(connection.statusMessage, L10n.hostStatusRepairNeeded)
        XCTAssertEqual(connection.status.detail, L10n.hostStatusRevoked)
        await connection.stop()
        XCTAssertEqual(sandbox.registry.macs.count, 1, "the entry is not removed")
        XCTAssertEqual(sandbox.registry.macs.first?.id, handover.mac.id)
        XCTAssertEqual(sandbox.pins.pinnedCertificate(for: handover.mac.id), handover.macIdentity.certificateDER)

        // Connecting again: the engine no longer knows this device.
        let again = try pairedHostConnection(handover, phone: paired.device)
        let next = await again.connect()
        guard case .disconnected(.notPaired) = next else {
            return XCTFail("expected pairing refusal after revocation: \(next)\n\(engine.logSinceStart())")
        }
        XCTAssertEqual(again.status, .notPaired)
        XCTAssertTrue(again.needsRepairing)
        XCTAssertEqual(again.statusMessage, L10n.hostStatusRepairNeeded)
        await again.stop()
        XCTAssertEqual(sandbox.registry.macs.count, 1, "the entry is not removed")
        XCTAssertEqual(sandbox.pins.trustedDevices.count, 1)
    }

    // MARK: Preparation

    struct Handover {
        let engine: EngineHarness
        let sandbox: Sandbox
        /// The fixture Mac identity handed over to the engine (M's pin).
        let macIdentity: IOSTestIdentity
        /// The fixture iPhone the Mac app trusted, with id D.
        let phone: IOSTestIdentity
        let deviceId: UUID
        /// The entry M as the app saves it.
        let mac: PairedMac
    }

    /// An engine after `identity.import` with a fixture Mac identity and the Mac app's
    /// `trusted_devices.json` naming a fixture iPhone (id D, upper-case as the app writes it),
    /// and the iPhone's side as a paired iPhone saves it: M in `MacRegistry` (localHost
    /// 127.0.0.1, the harness's port, `deviceId` D unless `savedDeviceId`) and M's pin.
    @MainActor
    func prepareHandover(savedDeviceId: UUID? = nil) async throws -> Handover {
        guard configuration.engineIsTestApp else {
            throw IOSClientSetupError("needs a koecode_testapp engine (identity.import is mac_app's)")
        }
        let engine = try await startTCPEngine()
        let macIdentity = try IOSTestIdentity.make(commonName: "Fixture Mac", in: engine.root)
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let deviceId = UUID()

        // The Mac app's trusted_devices.json, byte for byte as CertificateService writes it.
        let macSide = engine.root.appendingPathComponent("mac-app-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: macSide, withIntermediateDirectories: true)
        let macTrusted = macSide.appendingPathComponent("trusted_devices.json")
        let macPins = CertificateService(isolatedTrustedDevicesAt: macTrusted)
        try macPins.addTrustedDevice(id: deviceId, name: "Test iPhone", certificateDER: phone.certificateDER)
        let appTrustedDevices = try Data(contentsOf: macTrusted)

        let unix = unixClient(engine, name: "identity import")
        try await connectOrFail(unix, engine)
        _ = try await unix.call(RPCMethods.IdentityImport.self,
                                .init(privateKey: macIdentity.privateKey.x963Representation,
                                      certificate: macIdentity.certificateDER,
                                      appTrustedDevices: appTrustedDevices),
                                timeout: .seconds(10))
        await unix.disconnect()
        try await ensureTCPListening(engine)

        let sandbox = try makeSandbox(engine)
        let target = try endpoint(engine)
        let mac = PairedMac(id: UUID(), name: "Studio", localHost: target.host, remoteHost: nil, port: target.port,
                            deviceId: savedDeviceId ?? deviceId, addedAt: Date(timeIntervalSinceNow: -86_400),
                            lastConnectedAt: nil)
        try sandbox.pins.addTrustedDevice(id: mac.id, name: mac.name, certificateDER: macIdentity.certificateDER)
        sandbox.registry.add(mac)
        sandbox.registry.activeMacId = mac.id
        return Handover(engine: engine, sandbox: sandbox, macIdentity: macIdentity, phone: phone,
                        deviceId: deviceId, mac: mac)
    }

    /// The app's connection of the active entry, as `iOSServices` makes it: only that entry's
    /// pin, and each authenticated `welcome` remembered in the registry.
    @MainActor
    func pairedHostConnection(_ handover: Handover, phone: EngineDeviceIdentity? = nil,
                              log: IOSTransportLog = IOSTransportLog()) throws -> HostConnection {
        let registry = handover.sandbox.registry
        let mac = try XCTUnwrap(registry.activeMac)
        // The isolated listener is on loopback even after the registry learns the engine's advertised routes.
        let target = try endpoint(handover.engine)
        var configuration = try XCTUnwrap(HostConnection.Configuration(
            pairedMac: mac, pins: handover.sandbox.pins, identity: phone ?? handover.phone.device,
            client: Self.phoneInfo(), primary: target))
        configuration.wrapTransport = { inner in
            let transport = RecordingTransport(inner)
            log.append(transport)
            return transport
        }
        let connection = HostConnection(configuration: configuration, appState: nil)
        connection.remembersWelcomes(in: registry, macId: mac.id)
        addTeardownBlock { await connection.stop() }
        return connection
    }
}
