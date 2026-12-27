// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

// The seam between the KoeWire client core and the wire.
// The core speaks only this protocol: whole WebSocket messages in and out, a ping that waits
// for its pong, a close, and why the connection dropped. EngineUnixTransport implements it over
// a Unix socket and EngineTCPTransport over TCP + mutual TLS. KoeWire's own `close` frame is not
// part of this seam: it is one more message, read by the core.

/// One whole WebSocket message: one KoeWire frame (README «Transport»).
nonisolated enum EngineTransportMessage: Sendable, Equatable {
    /// A MessagePack frame.
    case binary(Data)
    /// A JSON frame (UTF-8 text).
    case text(Data)

    var data: Data {
        switch self {
        case .binary(let data), .text(let data): return data
        }
    }
}

/// Why a transport could not open or stopped working.
nonisolated enum EngineTransportError: Error, Sendable, Equatable {
    /// `sockaddr_un` holds at most `maxBytes` bytes of path (about 103 on Apple platforms).
    case socketPathTooLong(path: String, maxBytes: Int)
    /// The connection could not be set up (nobody listening, refused, the Upgrade failed…).
    /// `posixCode` is the errno when the system gave one.
    case connectionFailed(posixCode: Int32?, description: String)
    /// An open connection failed (reset, broken pipe, cut by a test hook…).
    case connectionLost(posixCode: Int32?, description: String)
    /// `send` or `ping` on a transport that is not open (any more).
    case notOpen
    /// TCP + TLS: the server's certificate is not the one pinned for this host, so the TLS
    /// handshake was refused before any WebSocket (or `hello`) went out.
    case serverCertificateRejected
}

/// How an open connection ended; the last event of `EngineTransport.incoming`.
nonisolated enum EngineTransportDropCause: Sendable, Equatable {
    /// The peer sent a WebSocket close frame (`code` when it carried one) or ended the stream.
    case closedByPeer(code: UInt16?)
    /// The transport failed.
    case failed(EngineTransportError)
    /// `close()` was called on this side.
    case closedLocally
}

nonisolated enum EngineTransportEvent: Sendable, Equatable {
    case message(EngineTransportMessage)
    /// Always last: the stream finishes right after it.
    case dropped(EngineTransportDropCause)
}

/// A WebSocket to one engine. Each instance is one connection: the core asks its factory for a
/// fresh one on every (re)connection.
nonisolated protocol EngineTransport: AnyObject, Sendable {
    /// Opens the connection; when it returns the WebSocket is up (Upgrade done and, on TCP,
    /// TLS too). Throws `EngineTransportError`. Called once per instance.
    func open() async throws

    /// Sends one whole message. Throws `EngineTransportError.notOpen` once the connection is
    /// gone.
    func send(_ message: EngineTransportMessage) async throws

    /// Arrival at the transport, before buffering a complete message or decoding it.
    var lastReceived: ContinuousClock.Instant? { get }

    /// Incoming messages in order, then one `.dropped` and the end of the stream. Valid from
    /// creation; it yields nothing before `open()` succeeds.
    var incoming: AsyncStream<EngineTransportEvent> { get }

    /// Sends a WebSocket ping and returns when its pong arrives. It has no deadline of its
    /// own: the core's keep-alive clock decides when a pong is too late. Throws when the
    /// connection drops before the pong.
    func ping() async throws

    /// Closes cleanly (a WebSocket close frame when the protocol allows). Idempotent; the
    /// stream ends with `.dropped(.closedLocally)` unless it had already dropped.
    func close()
}

/// Makes a new, unopened transport for each connection attempt.
typealias EngineTransportFactory = @Sendable () -> any EngineTransport
