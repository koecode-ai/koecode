// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import os

/// WebSocket to a local engine over its Unix socket, without TLS (KoeWire README «Transport»).
///
/// It is an RFC 6455 client of our own (`EngineWebSocket`) over a plain stream `NWConnection` to
/// `NWEndpoint.unix(path:)`. Network's `NWProtocolWebSocket` does not work here: it builds its
/// HTTP request from a URL, which a Unix endpoint does not have, so it fails before sending the
/// Upgrade («unable to create url endpoint», then ECONNABORTED). So this transport writes the
/// Upgrade (`GET /`, `Host: localhost`, no `Origin`, which coder/websocket would check against
/// the Host), validates `Sec-WebSocket-Accept`, masks every client frame, reassembles fragments
/// and answers the engine's pings itself. The TCP + TLS transport (`EngineTCPTransport`) can use
/// Network's WebSocket, since a host and port do make a URL.
///
/// All state lives on this transport's own serial queue; nothing runs on the main thread.
nonisolated final class EngineUnixTransport: EngineTransport, @unchecked Sendable {
    /// Longest path `sockaddr_un` holds (its `sun_path` minus the terminating NUL).
    static let maxSocketPathBytes = MemoryLayout.size(ofValue: sockaddr_un().sun_path) - 1
    /// Largest incoming message; the engine sends none above `max_frame_bytes` (1 MiB).
    static let maxIncomingMessageBytes = 16 * 1024 * 1024

    let socketPath: String
    var lastReceived: ContinuousClock.Instant? { core.lastReceived }
    var incoming: AsyncStream<EngineTransportEvent> { core.incoming }

    private let core: EngineNWTransportCore
    private var queue: DispatchQueue { core.queue }

    // Confined to `queue`.
    private var key = ""
    private var handshakeBuffer = Data()
    private var parser = EngineWebSocket.FrameParser(maxPayload: EngineUnixTransport.maxIncomingMessageBytes)
    private var assembler = EngineWebSocket.MessageAssembler(maxMessage: EngineUnixTransport.maxIncomingMessageBytes)

    init(socketPath: String) {
        self.socketPath = socketPath
        core = EngineNWTransportCore(name: "Unix transport \(socketPath)",
                                     queueLabel: DiagnosticNames.queueLabel("engine.unix-transport")) { connection in
            let frame = EngineWebSocket.encodeClientFrame(.close, payload: EngineWebSocket.closePayload(code: 1000))
            connection.send(content: frame, completion: .contentProcessed { _ in connection.cancel() })
        }
    }

    /// A factory for the core: a new transport to `socketPath` per connection attempt.
    /// `onCreate` lets a test reach the transport the core is using (for `cutForTesting`).
    static func factory(socketPath: String,
                        onCreate: (@Sendable (EngineUnixTransport) -> Void)? = nil) -> EngineTransportFactory {
        return {
            let transport = EngineUnixTransport(socketPath: socketPath)
            onCreate?(transport)
            return transport
        }
    }

    // MARK: EngineTransport

    func open() async throws {
        guard socketPath.utf8.count <= Self.maxSocketPathBytes else {
            let error = EngineTransportError.socketPathTooLong(path: socketPath, maxBytes: Self.maxSocketPathBytes)
            queue.async { self.core.finish(.failed(error)) }
            throw error
        }
        try await core.open { self.start() }
    }

    func send(_ message: EngineTransportMessage) async throws {
        let frame: Data
        switch message {
        case .binary(let data): frame = EngineWebSocket.encodeClientFrame(.binary, payload: data)
        case .text(let data): frame = EngineWebSocket.encodeClientFrame(.text, payload: data)
        }
        try await core.send { connection, done in
            connection.send(content: frame, completion: .contentProcessed { done($0) })
        }
    }

    func ping() async throws {
        try await core.ping { _, id in
            self.write(EngineWebSocket.encodeClientFrame(.ping, payload: Self.pingPayload(id)))
        }
    }

    func close() {
        core.close()
    }

    // MARK: Test hook

    /// Cuts the connection without a close frame, like a dropped link: the socket is
    /// torn down at once and the stream ends with `.failed(.connectionLost)`.
    func cutForTesting() {
        core.cut()
    }

    // MARK: Connection

    private func start() {
        dispatchPrecondition(condition: .onQueue(queue))
        let connection = NWConnection(to: .unix(path: socketPath), using: .tcp)
        core.connection = connection
        connection.stateUpdateHandler = { [weak self] state in self?.handle(state) }
        connection.start(queue: queue)
    }

    private func handle(_ state: NWConnection.State) {
        dispatchPrecondition(condition: .onQueue(queue))
        switch state {
        case .ready:
            guard core.phase == .connecting else { return }
            core.phase = .upgrading
            key = EngineWebSocket.makeKey()
            write(EngineWebSocket.upgradeRequest(key: key))
            receiveNext()
        case .waiting(let error), .failed(let error):
            // A socket nobody listens on parks in `.waiting` (ENOENT, ECONNREFUSED); the core
            // owns retries, so give up here and let it schedule the next attempt.
            core.finish(.failed(core.phase == .open ? EngineNWTransportCore.lost(error)
                                                    : EngineNWTransportCore.failedToConnect(error)))
        case .cancelled:
            core.finish(.failed(.connectionLost(posixCode: nil, description: "cancelled")), cancel: false)
        default:
            break
        }
    }

    private func receiveNext() {
        core.connection?.receive(minimumIncompleteLength: 1, maximumLength: 64 * 1024) { [weak self] data, _, isComplete, error in
            guard let self else { return }
            if let data, !data.isEmpty {
                core.noteBytes()
                process(data)
            }
            guard core.phase != .dropped else { return }
            if let error {
                core.finish(.failed(core.phase == .open ? EngineNWTransportCore.lost(error)
                                                        : EngineNWTransportCore.failedToConnect(error)))
            } else if isComplete {
                if core.phase == .open {
                    core.finish(.closedByPeer(code: nil))
                } else {
                    core.finish(.failed(.connectionFailed(posixCode: nil, description: "closed during the WebSocket upgrade")))
                }
            } else {
                receiveNext()
            }
        }
    }

    private func process(_ data: Data) {
        dispatchPrecondition(condition: .onQueue(queue))
        switch core.phase {
        case .upgrading:
            handshakeBuffer.append(data)
            do {
                guard try EngineWebSocket.consumeUpgradeResponse(&handshakeBuffer, key: key) else { return }
            } catch {
                core.finish(.failed(.connectionFailed(posixCode: nil, description: "WebSocket upgrade: \(error)")))
                return
            }
            parser.append(handshakeBuffer)
            handshakeBuffer = Data()
            core.markOpen()
        case .open:
            parser.append(data)
        case .idle, .connecting, .dropped:
            return
        }
        do {
            while core.phase == .open, let frame = try parser.next() {
                if let message = try assembler.add(frame) { deliver(message) }
            }
        } catch {
            // RFC 6455 §7.4.1: 1002 protocol error, 1009 message too big.
            let code: UInt16 = { if case EngineWebSocket.ProtocolError.messageTooLarge = error { return 1009 }; return 1002 }()
            write(EngineWebSocket.encodeClientFrame(.close, payload: EngineWebSocket.closePayload(code: code)))
            core.finish(.failed(.connectionLost(posixCode: nil, description: "WebSocket protocol error: \(error)")))
        }
    }

    private func deliver(_ frame: EngineWebSocket.Frame) {
        switch frame.opcode {
        case .binary:
            core.yield(.binary(frame.payload))
        case .text:
            core.yield(.text(frame.payload))
        case .ping:
            write(EngineWebSocket.encodeClientFrame(.pong, payload: frame.payload))
        case .pong:
            if let id = Self.pingID(frame.payload) { core.settlePing(id) }
        case .close:
            let payload = frame.payload
            let code = payload.count >= 2
                ? UInt16(payload[payload.startIndex]) << 8 | UInt16(payload[payload.startIndex + 1])
                : nil
            // Echo the close (RFC 6455 §5.5.1), then drop the socket once it is written.
            let connection = core.connection
            core.finish(.closedByPeer(code: code), cancel: false)
            let echo = EngineWebSocket.encodeClientFrame(.close, payload: code.map(EngineWebSocket.closePayload) ?? Data())
            connection?.send(content: echo, completion: .contentProcessed { _ in connection?.cancel() })
        case .continuation:
            break  // the assembler never hands one out
        }
    }

    private func write(_ data: Data) {
        core.connection?.send(content: data, completion: .contentProcessed { [weak self] error in
            guard let self, let error else { return }
            queue.async { self.core.finish(.failed(EngineNWTransportCore.lost(error))) }
        })
    }

    // MARK: Helpers

    private static func pingPayload(_ id: UInt64) -> Data {
        withUnsafeBytes(of: id.bigEndian) { Data($0) }
    }

    private static func pingID(_ payload: Data) -> UInt64? {
        guard payload.count == 8 else { return nil }
        return payload.reduce(UInt64(0)) { $0 << 8 | UInt64($1) }
    }
}
