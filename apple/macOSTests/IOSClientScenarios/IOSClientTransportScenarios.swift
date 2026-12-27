// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// KoeWire with a Mac over TCP and mutual TLS, with the same core the Mac uses over its Unix socket.
extension IOSClientScenarios {
    /// `HostConnection` with the test identity and the pinned certificate gets an
    /// authenticated `welcome` whose `device_id` is the one `pairing.pin_confirm` gave; `hello` says
    /// iPhone and goes out in MessagePack.
    @MainActor
    func testTCPConnectsWithThePinnedCertificate() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        XCTAssertEqual(paired.pairingServerCertificate, paired.engineCertificate,
                       "the DER seen while pairing is the engine_certificate of pairing.pin_confirm")

        let log = IOSTransportLog()
        let connection = try hostConnection(engine, paired, log: log)
        let state = await connection.connect()
        guard case .connected(let info) = state else {
            return XCTFail("not connected: \(state)\n\(engine.logSinceStart())")
        }
        XCTAssertTrue(connection.isConnected)
        XCTAssertEqual(connection.status, .connected)
        XCTAssertNil(connection.statusMessage)
        XCTAssertTrue(info.authenticated)
        XCTAssertEqual(info.welcome.deviceID?.lowercased(), paired.deviceID.lowercased())
        XCTAssertEqual(connection.info, info)
        XCTAssertEqual(log.last?.inner.connectedEndpoint, try endpoint(engine))

        guard case .binary(let first)? = log.sent.first else {
            return XCTFail("the first frame sent is not MessagePack: \(String(describing: log.sent.first))")
        }
        guard case .hello(let hello) = try Frame.decode(first).message else {
            return XCTFail("the first frame sent is not hello")
        }
        XCTAssertEqual(hello.client.kind, .ios)
        XCTAssertEqual(hello.client.deviceModel, "iPhone")
        XCTAssertEqual(Set(hello.capabilities ?? []), Set(HostConnection.clientCapabilities))

        let pong = try await connection.client.call(RPCMethods.EnginePing.self, .init(), timeout: .seconds(5))
        XCTAssertGreaterThan(pong.ts, 0)
        _ = try await connection.client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
    }

    /// The same for an iPad: `hello.client.kind` is `ipad`.
    @MainActor
    func testTCPHelloOfAnIPad() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine, name: "Test iPad", tablet: true)
        let log = IOSTransportLog()
        let pad = try hostConnection(engine, paired, log: log, info: Self.phoneInfo(tablet: true, name: "Test iPad"))
        let state = await pad.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        guard case .binary(let first)? = log.sent.first, case .hello(let hello) = try Frame.decode(first).message else {
            return XCTFail("no MessagePack hello")
        }
        XCTAssertEqual(hello.client.kind, .ipad)
        XCTAssertEqual(hello.client.isTablet, true)
    }

    /// A pin that is not the engine's certificate is refused in TLS. No `hello` goes out,
    /// `HostConnection`'s state carries the typed «Mac certificate not recognised» and waits for pairing.
    @MainActor
    func testTCPRefusesAnotherCertificate() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let stranger = try IOSTestIdentity.make(commonName: "Not the Mac", in: engine.root)

        let log = IOSTransportLog()
        let connection = hostConnection(primary: try endpoint(engine), identity: paired.device,
                                        trust: .pinned(stranger.certificateDER), log: log,
                                        timing: EngineClientConfiguration.Timing())
        let state = await connection.connect()
        XCTAssertEqual(state, .disconnected(.transport(.serverCertificateRejected)))
        XCTAssertFalse(state.reconnects)
        XCTAssertEqual(connection.status, .certificateRejected)
        // «Pair this Mac again», with the reason as the detail.
        XCTAssertEqual(connection.statusMessage, L10n.hostStatusRepairNeeded)
        XCTAssertEqual(connection.status.detail, L10n.hostStatusCertificateRejected)
        XCTAssertTrue(connection.needsRepairing)
        XCTAssertFalse(connection.isConnected)

        try await Task.sleep(for: .seconds(3))
        XCTAssertEqual(connection.status, .certificateRejected, "the reason stays until a manual retry")
        let attempts = log.all
        XCTAssertTrue(log.sent.isEmpty, "no frame (no hello) may go out: \(log.sent)")
        XCTAssertEqual(attempts.count, 1)
        await connection.disconnect()
        XCTAssertEqual(connection.state, state)
        XCTAssertEqual(connection.status, .certificateRejected)
    }

    /// In pairing mode (no pin) the engine's certificate is accepted and its DER kept;
    /// the connection is unauthenticated and the core only lets the pairing calls and
    /// `engine.ping` through.
    func testTCPPairingModeAcceptsAndExposesTheCertificate() async throws {
        let engine = try await startTCPEngine()
        let identity = try IOSTestIdentity.make(commonName: "Unpaired iPhone", in: engine.root)
        let log = IOSTransportLog()
        let phone = tcpClient(primary: try endpoint(engine), identity: identity.device, trust: .pairing, log: log)
        let state = await phone.connect()
        guard case .unauthenticated(let info) = state else {
            return XCTFail("not unauthenticated: \(state)\n\(engine.logSinceStart())")
        }
        XCTAssertFalse(info.welcome.authenticated)
        let der = try XCTUnwrap(log.last?.inner.serverCertificateDER)
        XCTAssertFalse(der.isEmpty)
        XCTAssertNotNil(SecCertificateCreateWithData(nil, der as CFData), "a readable certificate")

        _ = try await phone.call(RPCMethods.EnginePing.self, .init(), timeout: .seconds(5))
        do {
            _ = try await phone.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            XCTFail("session.list before pairing")
        } catch let error as EngineRPCError {
            XCTAssertEqual(error, .notAuthenticated)
        }

        // The DER it saw is the one pairing hands over.
        let unix = unixClient(engine, name: "pairing")
        try await connectOrFail(unix, engine)
        let window = try await unix.call(RPCMethods.PairingOpen.self, .init(), timeout: .seconds(10))
        let claim = try await pinPair(phone, pin: window.pin, serverCertificate: der, identity: identity,
                                      info: Self.phoneInfo(name: "Unpaired iPhone"))
        XCTAssertEqual(claim.engineCertificate, der)
    }

    /// A frame above `welcome.max_frame_bytes` is refused by the core and the connection
    /// stays up; a `close` with `revoked` ends it without reconnecting. All over TCP, with no
    /// code of the transport's own.
    func testTCPFrameLimitAndRevocationAreTheCores() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let log = IOSTransportLog()
        let phone = tcpClient(primary: try endpoint(engine), identity: paired.device,
                              trust: .pinned(paired.engineCertificate), log: log)
        let state = await phone.connect()
        guard case .connected(let info) = state else {
            return XCTFail("not connected: \(state)\n\(engine.logSinceStart())")
        }

        let huge = String(repeating: "x", count: Int(info.maxFrameBytes) + 1024)
        do {
            _ = try await phone.call(RPCMethods.SessionSend.self,
                                     .init(sessionID: UUID().uuidString.lowercased(),
                                           messageID: UUID().uuidString.lowercased(), text: huge),
                                     timeout: .seconds(5))
            XCTFail("a frame above max_frame_bytes went out")
        } catch let error as EngineRPCError {
            guard case .frameTooLarge = error else { return XCTFail("\(error)") }
        }
        let stillUp = await phone.state
        XCTAssertTrue(stillUp.isConnected)
        _ = try await phone.call(RPCMethods.EnginePing.self, .init(), timeout: .seconds(5))

        let unix = unixClient(engine, name: "revoker")
        try await connectOrFail(unix, engine)
        _ = try await unix.call(RPCMethods.DeviceRevoke.self, .init(deviceID: paired.deviceID), timeout: .seconds(10))
        let closed = try await waitForState(phone, within: 5) {
            if case .closed(code: .revoked, _) = $0 { return true }
            return false
        }
        XCTAssertFalse(closed.reconnects)
        let transports = log.count
        try await Task.sleep(for: .seconds(2))
        XCTAssertEqual(log.count, transports, "no reconnection after revoked")
    }

    // MARK: Helpers

    func waitForState(_ client: EngineClient, within seconds: Double,
                      _ matches: @escaping @Sendable (EngineConnectionState) -> Bool) async throws -> EngineConnectionState {
        let deadline = Date().addingTimeInterval(seconds)
        while true {
            let state = await client.state
            if matches(state) { return state }
            if Date() >= deadline { throw TimedOut(what: "a connection state (last: \(state))") }
            try await Task.sleep(for: .milliseconds(20))
        }
    }
}
