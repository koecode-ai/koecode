// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Network
import XCTest
@testable import KoeCode

/// An iPhone paired with a Mac whose KoeCode predates the engine. The host is `OldMacHost`, a
/// stand-in for that app's old protocol server, replaying its recorded bytes.
extension IOSClientScenarios {
    /// TLS passes with the pinned certificate and the host sends the old server's
    /// `auth_status` (protocol 3). The connection says «This Mac needs to update KoeCode», never
    /// «Update KoeCode» nor «not responding», sends no `hello`, and waits for the update.
    @MainActor
    func testOldMacAuthStatusShowsMacNeedsUpdate() async throws {
        let root = try oldMacRoot()
        let host = try await startOldMac(greeting: OldMacHost.knownDeviceGreeting, root: root)
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let log = IOSTransportLog()
        let connection = hostConnection(primary: host.endpoint, identity: phone.device,
                                        trust: .pinned(host.certificateDER), log: log,
                                        timing: EngineClientConfiguration.Timing())

        let state = await connection.connect()
        XCTAssertEqual(state, .disconnected(.legacyHost))
        XCTAssertFalse(state.reconnects)
        XCTAssertEqual(connection.status, .macNeedsUpdate)
        XCTAssertTrue(connection.status.isFailure)
        XCTAssertEqual(connection.statusMessage, L10n.hostStatusMacNeedsUpdate)
        XCTAssertNil(connection.status.detail)
        XCTAssertFalse(connection.needsRepairing, "the pairing is kept, not offered again")
        XCTAssertFalse(connection.isConnected)

        try await Task.sleep(for: .seconds(3))
        XCTAssertEqual(connection.status, .macNeedsUpdate, "the reason stays until a manual retry")
        XCTAssertTrue(log.sent.isEmpty, "no hello to the old server: \(log.sent)")
        let attempts = log.all
        XCTAssertEqual(attempts.count, 1)
        XCTAssertEqual(host.greetingsSent, 1)
        await connection.disconnect()
        XCTAssertEqual(connection.status, .macNeedsUpdate)
    }

    /// A host that says nothing within the handshake timeout tells nothing of its version: the
    /// connection says the engine cannot be reached and keeps retrying, never «needs to update»,
    /// which only an old server's `auth_status` says.
    @MainActor
    func testSilentHostIsUnreachableNotAMacToUpdate() async throws {
        let root = try oldMacRoot()
        let host = try await startOldMac(greeting: nil, root: root)
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        var timing = EngineClientConfiguration.Timing()
        timing.handshakeTimeout = .seconds(1)
        let connection = hostConnection(primary: host.endpoint, identity: phone.device,
                                        trust: .pinned(host.certificateDER), timing: timing)

        let state = await connection.connect()
        XCTAssertEqual(state, .disconnected(.handshakeTimedOut))
        XCTAssertTrue(state.reconnects)
        XCTAssertEqual(connection.status, .unreachable)
        XCTAssertEqual(connection.statusMessage, L10n.hostStatusUnreachable)
        XCTAssertNotEqual(connection.statusMessage, L10n.hostStatusMacNeedsUpdate)
        await connection.disconnect()
    }

    /// Pairing (onboarding or «Add another Mac») against the old server, which answers an
    /// unknown device with `pairing_required` and protocol 2, ends in `.failed(.macNeedsUpdate)`
    /// with its text, and saves nothing.
    @MainActor
    func testPairingWithAnOldMacFailsWithMacNeedsUpdate() async throws {
        let root = try oldMacRoot()
        let host = try await startOldMac(greeting: OldMacHost.unknownDeviceGreeting, root: root)
        let phone = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        let sandbox = try makeSandbox(root: root)
        let flow = pairingFlow(sandbox, identity: phone, log: IOSTransportLog())

        await flow.connect(host: host.endpoint.host, port: host.endpoint.port)
        XCTAssertEqual(flow.phase, .failed(.macNeedsUpdate))
        XCTAssertEqual(EnginePairingError.macNeedsUpdate.message, L10n.hostStatusMacNeedsUpdate)
        assertNothingSaved(sandbox)
    }

    private func startOldMac(greeting: Data?, root: URL) async throws -> OldMacHost {
        let host = try await OldMacHost.start(identity: IOSTestIdentity.make(commonName: "Old Mac", in: root),
                                              greeting: greeting)
        addTeardownBlock { host.stop() }
        return host
    }

    private func oldMacRoot() throws -> URL {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("koecode-old-mac-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: root) }
        return root
    }
}

/// A Mac running KoeCode before the engine, as the iPhone meets it: a WebSocket over TLS on
/// 127.0.0.1 with the Mac's own certificate, asking for the client's, that greets every
/// connection with the old server's `auth_status` (MessagePack in a binary message) and
/// never says anything more. With no greeting it stays silent.
final class OldMacHost: @unchecked Sendable {
    /// The old server's `auth_status` for a device it trusts (protocol 3, the old protocol's last):
    /// `type`, `authenticated: true`, `device_name`, `protocol_version: 3`,
    /// `min_protocol_version: 1`, `app_version: "2.1.0"`, `answers_history_requests: true`.
    /// Recorded bytes, so the test does not need the Mac's MessagePack encoder.
    static let knownDeviceGreeting = hex("""
        87a474797065ab617574685f737461747573ad61757468656e74696361746564c3ab6465766963655f6e616d65ab5465\
        7374206950686f6e65b070726f746f636f6c5f76657273696f6e03b46d696e5f70726f746f636f6c5f76657273696f6e\
        01ab6170705f76657273696f6ea5322e312e30b8616e73776572735f686973746f72795f7265717565737473c3
        """)
    /// The old server's `auth_status` for a certificate it does not know (protocol 2):
    /// `authenticated: false`, `reason: "pairing_required"`, `hostname`, `protocol_version: 2`,
    /// `min_protocol_version: 1`, `app_version: "2.0.0"`.
    static let unknownDeviceGreeting = hex("""
        87a474797065ab617574685f737461747573ad61757468656e74696361746564c2a6726561736f6eb070616972696e67\
        5f7265717569726564a8686f73746e616d65ad4f6c642d4d61632e6c6f63616cb070726f746f636f6c5f76657273696f\
        6e02b46d696e5f70726f746f636f6c5f76657273696f6e01ab6170705f76657273696f6ea5322e302e30
        """)

    let endpoint: EngineTCPEndpoint
    let certificateDER: Data
    private let listener: NWListener
    private let queue: DispatchQueue
    private let lock = NSLock()
    private var connections: [NWConnection] = []
    private var _greetingsSent = 0

    var greetingsSent: Int { lock.withLock { _greetingsSent } }

    private init(listener: NWListener, queue: DispatchQueue, port: UInt16, certificateDER: Data) {
        self.listener = listener
        self.queue = queue
        self.endpoint = EngineTCPEndpoint(host: "127.0.0.1", port: port)
        self.certificateDER = certificateDER
    }

    static func start(identity: IOSTestIdentity, greeting: Data?) async throws -> OldMacHost {
        let queue = DispatchQueue(label: "old-mac-host")
        let tls = NWProtocolTLS.Options()
        let security = tls.securityProtocolOptions
        sec_protocol_options_set_local_identity(security, try XCTUnwrap(sec_identity_create(identity.device.secIdentity)))
        sec_protocol_options_set_peer_authentication_required(security, true)
        sec_protocol_options_set_verify_block(security, { _, _, complete in complete(true) }, queue)
        let parameters = NWParameters(tls: tls)
        let webSocket = NWProtocolWebSocket.Options()
        webSocket.autoReplyPing = true
        parameters.defaultProtocolStack.applicationProtocols.insert(webSocket, at: 0)
        parameters.requiredLocalEndpoint = .hostPort(host: .ipv4(.loopback), port: .any)
        let listener = try NWListener(using: parameters)

        let port: UInt16 = try await withCheckedThrowingContinuation { continuation in
            let once = OnceFlag()
            listener.stateUpdateHandler = { state in
                switch state {
                case .ready:
                    if once.claim() {
                        guard let port = listener.port?.rawValue else {
                            return continuation.resume(throwing: IOSClientSetupError("old Mac host has no port"))
                        }
                        continuation.resume(returning: port)
                    }
                case .failed(let error):
                    if once.claim() { continuation.resume(throwing: error) }
                default:
                    break
                }
            }
            listener.newConnectionHandler = { _ in }
            listener.start(queue: queue)
        }
        let host = OldMacHost(listener: listener, queue: queue, port: port, certificateDER: identity.certificateDER)
        listener.newConnectionHandler = { [weak host] connection in host?.accept(connection, greeting: greeting) }
        return host
    }

    private func accept(_ connection: NWConnection, greeting: Data?) {
        lock.withLock { connections.append(connection) }
        connection.stateUpdateHandler = { [weak self, weak connection] state in
            guard let self, let connection, case .ready = state else { return }
            self.receive(on: connection)
            guard let greeting else { return }
            let metadata = NWProtocolWebSocket.Metadata(opcode: .binary)
            let context = NWConnection.ContentContext(identifier: "auth_status", metadata: [metadata])
            connection.send(content: greeting, contentContext: context, isComplete: true,
                            completion: .contentProcessed { _ in })
            self.lock.withLock { self._greetingsSent += 1 }
        }
        connection.start(queue: queue)
    }

    /// Reads and drops whatever the client sends, as the old server ignores a KoeWire `hello`.
    private func receive(on connection: NWConnection) {
        connection.receiveMessage { [weak self, weak connection] _, _, _, error in
            guard error == nil, let self, let connection else { return }
            self.receive(on: connection)
        }
    }

    func stop() {
        listener.cancel()
        for connection in lock.withLock({ connections }) { connection.cancel() }
    }

    private static func hex(_ text: String) -> Data {
        let digits = Array(text.filter(\.isHexDigit))
        return Data(stride(from: 0, to: digits.count, by: 2).map { UInt8(String(digits[$0...$0 + 1]), radix: 16)! })
    }
}

private final class OnceFlag: @unchecked Sendable {
    private let lock = NSLock()
    private var claimed = false

    func claim() -> Bool {
        lock.withLock {
            defer { claimed = true }
            return !claimed
        }
    }
}
