// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import XCTest
@testable import KoeCode

/// An engine's TLS listener as a loopback tunnel meets it, on 127.0.0.1: it presents its own
/// certificate, demands the client's, reads each request head and answers what the test asks
/// for. It records every request head and client certificate it saw, never more than one
/// request per connection, as the engine does.
final class FakeTunnelEngine: @unchecked Sendable {
    /// What the engine does with a `CONNECT`.
    enum Answer: Sendable {
        /// `200`, then `extra` in the same write, then echoes every byte back.
        case open(extra: Data = Data())
        /// This status with `Connection: close`, then closes.
        case status(Int)
        /// These bytes; then closes when `close`, else keeps the connection open and silent.
        case raw(Data, close: Bool)
        /// Never answers.
        case silent
        case webSocket
    }

    let endpoint: EngineTCPEndpoint
    let certificateDER: Data
    private let listener: NWListener
    private let queue = DispatchQueue(label: "fake-tunnel-engine")
    private let lock = NSLock()
    // Under `lock`.
    private var _answer: (UInt16) -> Answer = { _ in .open() }
    private var _requests: [Data] = []
    private var _clientCertificates: [Data] = []
    private var _bytesReceived = 0
    private var _readsEnded = 0
    var bytesReceived: Int { lock.withLock { _bytesReceived } }
    var readsEnded: Int { lock.withLock { _readsEnded } }
    private var _accepted = 0
    private var connections: [NWConnection] = []
    private var _clientPorts: [UInt16] = []

    /// The answer for each request, by the port it asks for.
    var answer: (UInt16) -> Answer {
        get { lock.withLock { _answer } }
        set { lock.withLock { _answer = newValue } }
    }
    /// The request heads received, `\r\n\r\n` included.
    var requests: [Data] { lock.withLock { _requests } }
    /// The client certificates presented, one per TLS handshake.
    var clientCertificates: [Data] { lock.withLock { _clientCertificates } }
    /// TCP connections accepted.
    var accepted: Int { lock.withLock { _accepted } }
    /// The source port of each of them.
    var clientPorts: [UInt16] { lock.withLock { _clientPorts } }

    private init(listener: NWListener, port: UInt16, certificateDER: Data) {
        self.listener = listener
        self.endpoint = EngineTCPEndpoint(host: "127.0.0.1", port: port)
        self.certificateDER = certificateDER
    }

    static func start(identity: IOSTestIdentity) async throws -> FakeTunnelEngine {
        let box = Box()
        let tls = NWProtocolTLS.Options()
        let security = tls.securityProtocolOptions
        sec_protocol_options_set_local_identity(security, try XCTUnwrap(sec_identity_create(identity.device.secIdentity)))
        sec_protocol_options_set_peer_authentication_required(security, true)
        sec_protocol_options_add_tls_application_protocol(security, "http/1.1")
        sec_protocol_options_set_verify_block(security, { _, trust, complete in
            if let certificate = WebSocketTLSHelper.extractPeerCertificate(from: trust) {
                box.engine?.noteClientCertificate(WebSocketTLSHelper.getCertificateData(certificate))
            }
            complete(true)
        }, DispatchQueue(label: "fake-tunnel-engine-verify"))
        let parameters = NWParameters(tls: tls)
        parameters.requiredLocalEndpoint = .hostPort(host: .ipv4(.loopback), port: .any)
        let listener = try NWListener(using: parameters)
        let port: UInt16 = try await withCheckedThrowingContinuation { continuation in
            let once = TunnelTestOnce()
            listener.stateUpdateHandler = { state in
                switch state {
                case .ready: if once.claim() { continuation.resume(returning: listener.port?.rawValue ?? 0) }
                case .failed(let error): if once.claim() { continuation.resume(throwing: error) }
                default: break
                }
            }
            listener.newConnectionHandler = { $0.cancel() }
            listener.start(queue: DispatchQueue(label: "fake-tunnel-engine-listener"))
        }
        let engine = FakeTunnelEngine(listener: listener, port: port, certificateDER: identity.certificateDER)
        box.engine = engine
        listener.newConnectionHandler = { [weak engine] connection in engine?.accept(connection) }
        return engine
    }

    func stop() {
        listener.cancel()
        for connection in lock.withLock({ connections }) { connection.cancel() }
    }

    /// Cuts every connection the engine holds, as the engine does on a revocation.
    func cutAll() {
        let all = lock.withLock { () -> [NWConnection] in
            defer { connections = [] }
            return connections
        }
        for connection in all { connection.cancel() }
    }

    private final class Box: @unchecked Sendable {
        weak var engine: FakeTunnelEngine?
    }

    private func noteClientCertificate(_ der: Data) {
        lock.withLock { _clientCertificates.append(der) }
    }

    private func accept(_ connection: NWConnection) {
        lock.withLock {
            _accepted += 1
            connections.append(connection)
            if case .hostPort(_, let port) = connection.endpoint { _clientPorts.append(port.rawValue) }
        }
        connection.start(queue: queue)
        readHead(connection, Data())
    }

    private func readHead(_ connection: NWConnection, _ head: Data) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: 8192) { [weak self] data, _, isComplete, error in
            guard let self else { return }
            var head = head
            if let data {
                lock.withLock { self._bytesReceived += data.count }
                head.append(data)
            }
            if let end = head.range(of: Data("\r\n\r\n".utf8)) {
                let request = Data(head[..<end.upperBound])
                let rest = Data(head[end.upperBound...])
                lock.withLock { self._requests.append(request) }
                respond(connection, request: request, rest: rest)
                return
            }
            if error != nil || isComplete {
                lock.withLock { self._readsEnded += 1 }
                return connection.cancel()
            }
            readHead(connection, head)
        }
    }

    private func respond(_ connection: NWConnection, request: Data, rest: Data) {
        let line = String(decoding: request, as: UTF8.self).split(separator: "\r\n").first ?? ""
        let port = line.split(separator: " ").dropFirst().first.flatMap { $0.split(separator: ":").last }.flatMap { UInt16($0) } ?? 0
        switch answer(port) {
        case .open(let extra):
            connection.send(content: Data("HTTP/1.1 200 OK\r\n\r\n".utf8) + extra, completion: .contentProcessed { _ in })
            if !rest.isEmpty { connection.send(content: rest, completion: .contentProcessed { _ in }) }
            echo(connection)
        case .status(let status):
            let head = "HTTP/1.1 \(status) Refused\r\nConnection: close\r\n\r\n"
            connection.send(content: Data(head.utf8), isComplete: true, completion: .contentProcessed { _ in
                connection.cancel()
            })
        case .raw(let bytes, let close):
            connection.send(content: bytes, isComplete: close, completion: .contentProcessed { _ in
                if close { connection.cancel() }
            })
        case .webSocket:
            let fields = String(decoding: request, as: UTF8.self).components(separatedBy: "\r\n")
            guard let field = fields.first(where: { $0.lowercased().hasPrefix("sec-websocket-key:") }) else {
                connection.cancel()
                return
            }
            let key = String(field.dropFirst("sec-websocket-key:".count)).trimmingCharacters(in: .whitespaces)
            let upgrade = "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n"
                + "Sec-WebSocket-Accept: \(EngineWebSocket.expectedAccept(forKey: key))\r\n\r\n"
            connection.send(content: Data(upgrade.utf8), completion: .contentProcessed { _ in })
        case .silent:
            break
        }
    }

    func sendBytes(_ data: Data) {
        lock.withLock { connections.last }?.send(content: data, completion: .contentProcessed { _ in })
    }

    private func echo(_ connection: NWConnection) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: 65_536) { [weak self] data, _, isComplete, error in
            if let data, !data.isEmpty {
                connection.send(content: data, completion: .contentProcessed { _ in })
            }
            if isComplete || error != nil { return connection.cancel() }
            self?.echo(connection)
        }
    }
}

/// True the first time only: settles a continuation that several callbacks may race to.
final class TunnelTestOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var claimed = false

    func claim() -> Bool {
        lock.withLock {
            defer { claimed = true }
            return !claimed
        }
    }
}
