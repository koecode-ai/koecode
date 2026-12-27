// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// The identity at the cut-over: it hands the app's key, certificate and
// trusted devices to the engine, which then presents the app's certificate on the old app's
// port, so a trusted iPhone enters without pairing again; a key the keychain does not give
// means a new identity and a notice to pair again. The TLS client is the core over the
// TCP + mTLS transport (`EngineTCPTransport`), as the iPhone's. Against a child
// engine of the harness started as the app starts it (`CutOverFixture.swift`).

/// What a TLS client saw on the engine's deferred address: how its first attempt ended and
/// the certificate the server presented.
struct CutOverProbe {
    let state: EngineConnectionState
    let serverCertificate: Data?

    var welcome: Welcome? { state.info?.welcome }
}

/// The transports a probe's core made, to read the server's certificate.
private final class CutOverProbeTransports: @unchecked Sendable {
    private let lock = NSLock()
    private var transports: [EngineTCPTransport] = []

    func append(_ transport: EngineTCPTransport) { lock.withLock { transports.append(transport) } }
    var last: EngineTCPTransport? { lock.withLock { transports.last } }
}

@MainActor
extension CutOverRig {
    /// One connection of an iPhone's core (`identity`, judging the server by `trust`) to the
    /// engine's deferred address, closed once its handshake ends.
    func probeDeferredAddress(as identity: EngineDeviceIdentity, trust: EngineServerTrust,
                              within handshake: Duration = .seconds(5)) async -> CutOverProbe {
        let made = CutOverProbeTransports()
        var transportTiming = EngineTCPTransport.Timing()
        transportTiming.attemptTimeout = handshake
        var timing = EngineClientConfiguration.Timing()
        timing.handshakeTimeout = handshake
        let factory = EngineTCPTransport.factory(primary: EngineTCPEndpoint(host: "127.0.0.1", port: UInt16(handoverPort)),
                                                 identity: identity, trust: trust, timing: transportTiming,
                                                 onCreate: { made.append($0) })
        let client = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: factory, client: IOSClientScenarios.phoneInfo(name: "identity iPhone"), timing: timing))
        let state = await client.connect()
        await client.disconnect()
        return CutOverProbe(state: state, serverCertificate: made.last?.serverCertificateDER)
    }

    func engineInfo() async throws -> EngineInfo {
        try await app.other.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5)).engine
    }

    func waitForEngineListening(within seconds: Double = 15) async throws {
        try await waitUntil(seconds, "the engine listening on its deferred address") {
            try await self.tcpStatus().state == .listening && EngineHarness.connects(loopbackPort: self.handoverPort)
        }
    }
}

@MainActor
extension CutOverScenarios {
    /// Before the cut-over the engine
    /// does not answer on its deferred address (an iPhone's core gets no KoeWire welcome there), and
    /// its TCP status says it waits for an identity.
    func testBeforeTheCutOverTheEngineDoesNotAnswer() async throws {
        let rig = try await cutOverRig()

        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, .awaitingIdentity, "the engine before the cut-over: \(tcp)")
        XCTAssertEqual(tcp.address, "127.0.0.1:\(rig.handoverPort)")
        let probe = await rig.probeDeferredAddress(as: rig.device.device, trust: .pinned(rig.macIdentity.certificateDER))
        XCTAssertNil(probe.welcome, "the engine answered before the cut-over: \(probe.state)")
        let still = try await rig.tcpStatus()
        XCTAssertEqual(still.state, .awaitingIdentity)
    }

    /// After the cut-over a TLS client on that address gets exactly the DER of the
    /// fixture's certificate; a device of `trusted_devices.json` gets a `welcome` authenticated
    /// as a device with the file's `id`, without pairing; `engine.info`'s `engine_id` is
    /// `identity.import`'s, and stays so after the harness restarts the engine.
    func testAfterTheCutOverTheDevicesEnterWithoutPairing() async throws {
        let rig = try await cutOverRig()
        let result = await rig.launch()
        rig.assertCutOverDone(result)
        XCTAssertEqual(result?.keyExported, true)
        XCTAssertEqual(result?.hadIdentity, true)
        XCTAssertFalse(result?.needsRepairing ?? true)
        XCTAssertEqual(result?.pairedDevices, 1)
        // The fixture's iPhone needs this same version, but not a new pairing.
        XCTAssertEqual(result.map(CutOverNotice.notices(for:))?.map(\.kind), [.updateDevices])
        let importedEngineID = try XCTUnwrap(result?.importedEngineID, "no engine_id from identity.import")
        try await rig.waitForEngineListening()

        func assertDeviceEnters(_ when: String) async throws {
            let probe = await rig.probeDeferredAddress(as: rig.device.device,
                                                       trust: .pinned(rig.macIdentity.certificateDER))
            XCTAssertEqual(probe.serverCertificate, rig.macIdentity.certificateDER,
                           "\(when): not the DER of the fixture's certificate")
            guard case .connected(let info) = probe.state else {
                return XCTFail("\(when): the trusted device did not enter: \(probe.state)\n\(rig.harness.logSinceStart())")
            }
            XCTAssertTrue(info.welcome.authenticated, "\(when): not authenticated")
            XCTAssertEqual(info.welcome.deviceID, rig.deviceId.uuidString,
                           "\(when): the device_id is not the file's id")
            XCTAssertEqual(info.welcome.engine.engineID, importedEngineID, "\(when): the welcome's engine_id")
        }
        try await assertDeviceEnters("after the cut-over")
        let devices = try await rig.app.other.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(5)).devices
        XCTAssertEqual(devices.map(\.deviceID), [rig.deviceId.uuidString], "the engine's devices")
        let infoAfterCutOver = try await rig.engineInfo()
        XCTAssertEqual(infoAfterCutOver.engineID, importedEngineID, "engine.info's engine_id")

        // The engine restarted by the harness, on the same address.
        try rig.harness.stop()
        try rig.harness.start(reusingPort: true)
        try await waitUntil(15, "the app's other client back") { await rig.app.other.state.isConnected }
        try await rig.waitForEngineListening()
        let infoAfterRestart = try await rig.engineInfo()
        XCTAssertEqual(infoAfterRestart.engineID, importedEngineID, "engine_id after the restart")
        try await assertDeviceEnters("after the restart")
    }

    /// The key cannot be exported: the cut-over does not fail, the engine gets a new
    /// identity without the app's devices and opens TCP with it, the result says the key was
    /// not exported, and the app's notice asks to pair the iPhones and iPads again.
    func testKeyExportFailingGivesANewIdentity() async throws {
        let rig = try await cutOverRig()
        var source = rig.identitySource
        source.keyExportable = false

        let result = await rig.launch(identity: source)

        rig.assertCutOverDone(result)
        XCTAssertEqual(result?.hadIdentity, true)
        XCTAssertEqual(result?.keyExported, false, "the result does not say the key was not exported")
        XCTAssertNotNil(result?.keyExportProblem)
        XCTAssertTrue(result?.needsRepairing ?? false)
        XCTAssertEqual(result?.pairedDevices, 1, "the devices left behind are still counted")
        let notices = result.map(CutOverNotice.notices(for:)) ?? []
        XCTAssertEqual(notices.map(\.kind), [.updateDevices, .pairAgain])
        XCTAssertEqual(notices.last?.title, L10n.cutOverRepairTitle)
        XCTAssertEqual(notices.last?.message, L10n.cutOverRepairMessage)
        XCTAssertFalse(L10n.cutOverRepairMessage.isEmpty)

        let importCall = try XCTUnwrap(rig.rpcs.calls(RPCMethods.IdentityImport.name).last)
        XCTAssertNil(importCall.params["app_trusted_devices"], "the app's devices went with a new identity")
        let devices = try await rig.app.other.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(5)).devices
        XCTAssertEqual(devices.map(\.name), [], "devices in the engine")
        try await rig.waitForEngineListening()
        let importedEngineID = try XCTUnwrap(result?.importedEngineID)
        let info = try await rig.engineInfo()
        XCTAssertEqual(info.engineID, importedEngineID)

        // The engine presents the new certificate, and the app's device is a stranger there.
        let probe = await rig.probeDeferredAddress(as: rig.device.device, trust: .pairing)
        let presented = try XCTUnwrap(probe.serverCertificate, "no certificate on the deferred address: \(probe.state)")
        XCTAssertNotEqual(presented, rig.macIdentity.certificateDER, "the engine has the app's certificate")
        let welcome = try XCTUnwrap(probe.welcome, "no KoeWire welcome on the deferred address: \(probe.state)")
        XCTAssertFalse(welcome.authenticated, "the app's device entered a new identity")
        XCTAssertNil(welcome.deviceID)
        XCTAssertEqual(welcome.engine.engineID, importedEngineID)
    }
}
