// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import os

/// The lifecycle both `NWConnection` transports share (`EngineUnixTransport`,
/// `EngineTCPTransport`): the incoming stream, the phases, the pending `open()`, the pings
/// waiting for their pong, the timers of an attempt, the close and the single drop, and how a
/// Network error becomes an `EngineTransportError`. Each transport owns one core per
/// connection and only adds its framing (our `EngineWebSocket` over a plain stream, or
/// Network's WebSocket) and, on TCP, TLS.
///
/// Every member except `lastReceived`, `incoming`, `open`, `send`, `ping`, `close` and `cut` must be used on
/// `queue`, which is also the queue the transport starts its `NWConnection` on.
nonisolated final class EngineNWTransportCore: @unchecked Sendable {
    enum Phase { case idle, connecting, upgrading, open, dropped }

    let queue: DispatchQueue
    let incoming: AsyncStream<EngineTransportEvent>

    /// Who this core is in the log («Unix transport /path», «TCP transport»).
    private let name: String
    /// Writes the transport's own close frame on an open connection and cancels it once
    /// written.
    private let sendCloseFrame: @Sendable (NWConnection) -> Void
    private let continuation: AsyncStream<EngineTransportEvent>.Continuation

    private let received = OSAllocatedUnfairLock<ContinuousClock.Instant?>(initialState: nil)
    var lastReceived: ContinuousClock.Instant? { received.withLock { $0 } }

    func noteBytes() {
        received.withLock { $0 = .now }
    }

    // Confined to `queue`.
    var partialMessage = Data()
    var phase = Phase.idle
    var connection: NWConnection?
    // The TCP state callback can precede completion of the outstanding WebSocket read.
    var pendingTCPFailure: NWError?
    private var openContinuation: CheckedContinuation<Void, Error>?
    private var pendingPings: [UInt64: CheckedContinuation<Void, Error>] = [:]
    private var nextPingID: UInt64 = 0
    private var timers: [DispatchWorkItem] = []

    init(name: String, queueLabel: String, sendCloseFrame: @escaping @Sendable (NWConnection) -> Void) {
        self.name = name
        self.sendCloseFrame = sendCloseFrame
        queue = DispatchQueue(label: queueLabel)
        (incoming, continuation) = AsyncStream.makeStream(of: EngineTransportEvent.self, bufferingPolicy: .unbounded)
    }

    deinit {
        connection?.cancel()
        continuation.finish()
    }

    // MARK: EngineTransport

    /// Moves to `.connecting` and calls `start` on `queue`; returns once `markOpen()` runs and
    /// throws the drop's error if `finish` comes first. Cancelling the task closes.
    func open(_ start: @escaping @Sendable () -> Void) async throws {
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
                queue.async {
                    guard self.phase == .idle else {
                        cont.resume(throwing: EngineTransportError.notOpen)
                        return
                    }
                    self.phase = .connecting
                    self.openContinuation = cont
                    start()
                }
            }
        } onCancel: {
            close()
        }
    }

    /// Hands the open connection to `write` and maps the completion's error to `lost`.
    func send(_ write: @escaping @Sendable (NWConnection, @escaping @Sendable (Error?) -> Void) -> Void) async throws {
        try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
            queue.async {
                guard self.phase == .open, let connection = self.connection else {
                    cont.resume(throwing: EngineTransportError.notOpen)
                    return
                }
                write(connection) { error in
                    if let error {
                        cont.resume(throwing: Self.lost(error))
                    } else {
                        cont.resume()
                    }
                }
            }
        }
    }

    /// Registers a ping and hands its id to `send`; it returns when `settlePing(id)` runs
    /// and fails when the connection drops first.
    func ping(_ send: @escaping @Sendable (NWConnection, UInt64) -> Void) async throws {
        try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
            queue.async {
                guard self.phase == .open, let connection = self.connection else {
                    cont.resume(throwing: EngineTransportError.notOpen)
                    return
                }
                self.nextPingID += 1
                let id = self.nextPingID
                self.pendingPings[id] = cont
                send(connection, id)
            }
        }
    }

    /// Settles the ping `id` (its pong arrived, or sending it failed). A pong after the drop
    /// finds no pending ping.
    func settlePing(_ id: UInt64, error: Error? = nil) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard let cont = pendingPings.removeValue(forKey: id) else { return }
        if let error {
            cont.resume(throwing: Self.lost(error))
        } else {
            cont.resume()
        }
    }

    func close() {
        queue.async {
            switch self.phase {
            case .dropped:
                return
            case .open:
                guard let connection = self.connection else { return self.finish(.closedLocally) }
                self.finish(.closedLocally, cancel: false)
                self.sendCloseFrame(connection)
            case .idle, .connecting, .upgrading:
                self.finish(.closedLocally)
            }
        }
    }

    /// Cuts the connection without a close frame, like a dropped link: the socket is torn
    /// down at once and the stream ends with `.failed(.connectionLost)`.
    func cut() {
        queue.async {
            self.connection?.forceCancel()
            self.finish(.failed(.connectionLost(posixCode: nil, description: "cut by test hook")), cancel: false)
        }
    }

    // MARK: Lifecycle

    /// The WebSocket is up: cancels the attempt's timers and lets `open()` return.
    func markOpen() {
        dispatchPrecondition(condition: .onQueue(queue))
        phase = .open
        cancelTimers()
        let cont = openContinuation
        openContinuation = nil
        cont?.resume()
    }

    func yield(_ message: EngineTransportMessage) {
        continuation.yield(.message(message))
    }

    /// Runs `block` on `queue` after `delay` unless the attempt opens or drops first.
    func schedule(after delay: Duration, _ block: @escaping @Sendable () -> Void) {
        dispatchPrecondition(condition: .onQueue(queue))
        let item = DispatchWorkItem(block: block)
        timers.append(item)
        let (seconds, attoseconds) = delay.components
        queue.asyncAfter(deadline: .now() + Double(seconds) + Double(attoseconds) / 1e18, execute: item)
    }

    /// Ends the connection once: fails the pending open and pings, yields the drop and
    /// finishes the stream.
    func finish(_ cause: EngineTransportDropCause, cancel: Bool = true) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard phase != .dropped else { return }
        phase = .dropped
        partialMessage = Data()
        cancelTimers()
        if case .failed = cause {
            Logger.engine.info("\(self.name, privacy: .public) dropped")
        }
        if cancel { connection?.cancel() }
        let open = openContinuation
        openContinuation = nil
        let pings = pendingPings.values
        pendingPings.removeAll()
        if case .failed(let error) = cause {
            open?.resume(throwing: error)
        } else {
            open?.resume(throwing: EngineTransportError.notOpen)
        }
        for ping in pings { ping.resume(throwing: EngineTransportError.notOpen) }
        continuation.yield(.dropped(cause))
        continuation.finish()
    }

    private func cancelTimers() {
        for timer in timers { timer.cancel() }
        timers.removeAll()
    }

    // MARK: Errors

    static func posixCode(_ error: NWError) -> Int32? {
        if case .posix(let code) = error { return code.rawValue }
        return nil
    }

    /// A connection that never opened.
    static func failedToConnect(_ error: NWError) -> EngineTransportError {
        .connectionFailed(posixCode: posixCode(error), description: String(describing: error))
    }

    /// An open connection that failed.
    static func lost(_ error: Error) -> EngineTransportError {
        guard let nw = error as? NWError else {
            return .connectionLost(posixCode: nil, description: String(describing: error))
        }
        return .connectionLost(posixCode: posixCode(nw), description: String(describing: nw))
    }
}
