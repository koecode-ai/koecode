// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import os

/// Where a loopback tunnel to an engine opens: the endpoint of the KoeWire connection that is up (the
/// host it dialled, or the local Tailcat bridge), with the same identity and trust.
nonisolated struct EngineTunnelRoute: Sendable {
    let endpoint: EngineTCPEndpoint
    let identity: EngineDeviceIdentity
    let trust: EngineServerTrust
    /// Names the engine in the log; never a secret.
    let engineLabel: String

    init(endpoint: EngineTCPEndpoint, identity: EngineDeviceIdentity, trust: EngineServerTrust, engineLabel: String) {
        self.endpoint = endpoint
        self.identity = identity
        self.trust = trust
        self.engineLabel = engineLabel
    }
}

/// Why a tunnel did not open. None is retried: the caller closes what asked for it.
nonisolated enum EngineTunnelError: Error, Equatable, Sendable, CustomStringConvertible {
    /// No KoeWire connection is up, or its engine does not announce `localhost_tunnel`: nothing was dialled.
    case unavailable
    case connectionFailed(String)
    /// The engine did not present the pinned certificate.
    case certificateRejected
    /// The engine answered the `CONNECT` with another status (403 nothing admitted listens there,
    /// 429 too many opens, 502 the server did not answer, 503 too many tunnels…).
    case refused(status: Int)
    /// The answer was not an HTTP/1.x status line.
    case malformedResponse
    /// The answer's head went past `EngineTunnelDialer.maximumResponseHeadBytes`.
    case responseTooLarge
    /// The engine closed before answering (it closes without a word on a device it does not let in).
    case closedBeforeResponse
    /// No answer within the dialer's `responseTimeout`.
    case timedOut

    var description: String {
        switch self {
        case .unavailable: return "no connection to the engine with localhost_tunnel"
        case .connectionFailed(let reason): return "connection failed: \(reason)"
        case .certificateRejected: return "the engine's certificate is not the pinned one"
        case .refused(let status): return "refused with \(status)"
        case .malformedResponse: return "malformed answer"
        case .responseTooLarge: return "answer head too large"
        case .closedBeforeResponse: return "closed before answering"
        case .timedOut: return "no answer in time"
        }
    }
}

/// Opens loopback tunnels to one engine (KoeWire README «Transport», `CONNECT`): a new TLS connection
/// by the same way, identity and pin as the KoeWire connection that is up, which asks for
/// `localhost:<port>` of the engine's computer and, once the engine answers `200`, is a byte
/// stream to the server there. It is the only piece of the Apple apps that opens tunnels; what
/// listens for the web view (the iPhone's mirror, the Mac's proxy) sits on top of it.
///
/// The engine decides which ports a tunnel may reach; the dialer asks for the port it is given
/// and never retries a refusal. It always asks for `localhost`: the engine picks the family.
nonisolated final class EngineTunnelDialer: Sendable {
    nonisolated struct Timing: Sendable, Equatable {
        /// From the dial to the end of the engine's answer. Of the order of the engine's own
        /// limit for reading the request; it bounds a dial nobody answers, it syncs nothing.
        var responseTimeout: Duration = .seconds(10)

        init() {}
    }

    /// The largest answer head the dialer reads (the engine's own limit for the request).
    static let maximumResponseHeadBytes = 4096

    /// The route of the KoeWire connection that is up; nil when none is, or its engine does not
    /// announce `localhost_tunnel`.
    typealias Route = @Sendable () async -> EngineTunnelRoute?

    let timing: Timing
    private let route: Route

    init(timing: Timing = Timing(), route: @escaping Route) {
        self.timing = timing
        self.route = route
    }

    /// The `CONNECT` request for `port`, byte for byte.
    static func request(port: UInt16) -> Data {
        Data("CONNECT localhost:\(port) HTTP/1.1\r\nHost: localhost:\(port)\r\n\r\n".utf8)
    }

    /// A stream to `localhost:<port>` of the engine's computer.
    func open(port: UInt16) async throws -> EngineTunnelStream {
        guard let route = await route() else {
            Logger.engine.info("Tunnel :\(port, privacy: .public) not dialled: \(EngineTunnelError.unavailable.description, privacy: .public)")
            throw EngineTunnelError.unavailable
        }
        do {
            return try await Attempt(route: route, port: port, timeout: timing.responseTimeout).run()
        } catch let error as EngineTunnelError {
            Logger.engine.info("Tunnel to \(route.engineLabel, privacy: .public) :\(port, privacy: .public) failed: \(error.description, privacy: .public)")
            throw error
        }
    }

    /// The engine's answer once its head is complete (or can no longer be valid): the bytes after
    /// a `200`'s head, or why it is no tunnel. Nil: read more.
    static func parseResponseHead(_ head: Data) -> Result<Data, EngineTunnelError>? {
        let end = head.range(of: Data("\r\n\r\n".utf8))
        guard let end else {
            return head.count > EngineTunnelDialer.maximumResponseHeadBytes ? .failure(.responseTooLarge) : nil
        }
        guard end.upperBound - head.startIndex <= EngineTunnelDialer.maximumResponseHeadBytes else {
            return .failure(.responseTooLarge)
        }
        let lineEnd = head.range(of: Data("\r\n".utf8))?.lowerBound ?? end.lowerBound
        guard let line = String(data: head[head.startIndex..<lineEnd], encoding: .utf8) else {
            return .failure(.malformedResponse)
        }
        let parts = line.split(separator: " ", maxSplits: 2, omittingEmptySubsequences: false)
        guard parts.count >= 2, parts[0].hasPrefix("HTTP/1."), parts[1].count == 3,
              let status = Int(parts[1]) else {
            return .failure(.malformedResponse)
        }
        guard status == 200 else { return .failure(.refused(status: status)) }
        return .success(Data(head[end.upperBound...]))
    }

    // MARK: Attempt

    /// One dial: TLS, the request, the answer's head. Everything on its connection's queue.
    private final class Attempt: @unchecked Sendable {
        let route: EngineTunnelRoute
        let port: UInt16
        let timeout: Duration
        let queue = DispatchQueue(label: DiagnosticNames.queueLabel("engine.tunnel"))

        // Confined to `queue`.
        private var connection: NWConnection?
        private var continuation: CheckedContinuation<EngineTunnelStream, Error>?
        private var head = Data()
        private var rejectedCertificate = false
        private var requested = false

        init(route: EngineTunnelRoute, port: UInt16, timeout: Duration) {
            self.route = route
            self.port = port
            self.timeout = timeout
        }

        func run() async throws -> EngineTunnelStream {
            try await withTaskCancellationHandler {
                try await withCheckedThrowingContinuation { continuation in
                    queue.async { self.start(continuation) }
                }
            } onCancel: {
                queue.async { self.settle(.failure(CancellationError())) }
            }
        }

        private func start(_ continuation: CheckedContinuation<EngineTunnelStream, Error>) {
            dispatchPrecondition(condition: .onQueue(queue))
            self.continuation = continuation
            guard let enginePort = NWEndpoint.Port(rawValue: route.endpoint.port), route.endpoint.port != 0 else {
                return settle(.failure(EngineTunnelError.connectionFailed("bad address \(route.endpoint)")))
            }
            let tls = EngineTCPTransport.tlsOptions(identity: route.identity, trust: route.trust, queue: queue) { [weak self] _, accepted in
                if !accepted { self?.rejectedCertificate = true }
            }
            let connection = NWConnection(host: NWEndpoint.Host(LoopbackHost.bare(route.endpoint.host)), port: enginePort,
                                          using: EngineTCPTransport.parameters(tls: tls, host: route.endpoint.host))
            self.connection = connection
            connection.stateUpdateHandler = { [weak self] state in self?.handle(state) }
            connection.start(queue: queue)
            let seconds = Double(timeout.components.seconds) + Double(timeout.components.attoseconds) / 1e18
            queue.asyncAfter(deadline: .now() + seconds) { [weak self] in
                self?.settle(.failure(EngineTunnelError.timedOut))
            }
        }

        private func handle(_ state: NWConnection.State) {
            dispatchPrecondition(condition: .onQueue(queue))
            switch state {
            case .ready:
                guard !requested, let connection else { return }
                requested = true
                connection.send(content: EngineTunnelDialer.request(port: port), completion: .contentProcessed { [weak self] error in
                    guard let self, let error else { return }
                    settle(.failure(EngineTunnelError.connectionFailed("\(error)")))
                })
                receiveHead()
            case .waiting(let error), .failed(let error):
                // A host nobody listens on parks in `.waiting`; this is one try.
                settle(.failure(rejectedCertificate ? EngineTunnelError.certificateRejected
                                                    : EngineTunnelError.connectionFailed("\(error)")))
            case .cancelled:
                settle(.failure(EngineTunnelError.closedBeforeResponse))
            default:
                break
            }
        }

        private func receiveHead() {
            connection?.receive(minimumIncompleteLength: 1, maximumLength: EngineTunnelDialer.maximumResponseHeadBytes) {
                [weak self] data, _, isComplete, error in
                guard let self, continuation != nil else { return }
                if let data { head.append(data) }
                if let result = EngineTunnelDialer.parseResponseHead(head) {
                    return settle(result.mapError { $0 as Error })
                }
                if let error { return settle(.failure(EngineTunnelError.connectionFailed("\(error)"))) }
                if isComplete { return settle(.failure(EngineTunnelError.closedBeforeResponse)) }
                receiveHead()
            }
        }

        private func settle(_ result: Result<Data, Error>) {
            dispatchPrecondition(condition: .onQueue(queue))
            guard let continuation else { return }
            self.continuation = nil
            let connection = self.connection
            self.connection = nil
            connection?.stateUpdateHandler = nil
            switch result {
            case .success(let leftover):
                guard let connection else {
                    return continuation.resume(throwing: EngineTunnelError.closedBeforeResponse)
                }
                continuation.resume(returning: EngineTunnelStream(connection: connection, port: port,
                                                                  engineLabel: route.engineLabel, leftover: leftover))
            case .failure(let error):
                connection?.cancel()
                continuation.resume(throwing: error)
            }
        }
    }
}

/// One open tunnel: bytes to and from a server on the engine's computer. Whoever opened it
/// reads and writes it until either side ends, and closes it; the close is logged with the
/// bytes each way and why it ended, never what they were.
nonisolated final class EngineTunnelStream: EngineBridgeStream, @unchecked Sendable {
    let port: UInt16
    private let connection: NWConnection
    private let engineLabel: String
    private let lock = NSLock()
    // Under `lock`.
    private var leftover: Data
    private var bytesIn = 0
    private var bytesOut = 0
    private var endReason: String?
    private var closed = false

    fileprivate init(connection: NWConnection, port: UInt16, engineLabel: String, leftover: Data) {
        self.connection = connection
        self.port = port
        self.engineLabel = engineLabel
        self.leftover = leftover
        connection.stateUpdateHandler = { [weak self] state in
            if case .failed(let error) = state { self?.noteEnd("failed: \(error)") }
        }
    }

    /// Bytes from the engine's side so far, and to it.
    var byteCounts: (received: Int, sent: Int) { lock.withLock { (bytesIn, bytesOut) } }

    func read(maximumBytes: Int) async throws -> Data {
        let early = lock.withLock { () -> Data? in
            guard !leftover.isEmpty else { return nil }
            let chunk = leftover.prefix(maximumBytes)
            leftover.removeFirst(chunk.count)
            bytesIn += chunk.count
            return Data(chunk)
        }
        if let early { return early }
        while true {
            let (data, isComplete, error) = await withCheckedContinuation { continuation in
                connection.receive(minimumIncompleteLength: 1, maximumLength: maximumBytes) { data, _, isComplete, error in
                    continuation.resume(returning: (data, isComplete, error))
                }
            }
            if let data, !data.isEmpty {
                lock.withLock { bytesIn += data.count }
                return data
            }
            if let error {
                noteEnd("read failed: \(error)")
                throw error
            }
            if isComplete {
                noteEnd("closed by the engine's side")
                return Data()
            }
        }
    }

    func write(_ data: Data) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            connection.send(content: data, completion: .contentProcessed { error in
                if let error { continuation.resume(throwing: error) } else { continuation.resume() }
            })
        }
        lock.withLock { bytesOut += data.count }
    }

    func close() async {
        let log = lock.withLock { () -> (reason: String, received: Int, sent: Int)? in
            guard !closed else { return nil }
            closed = true
            return (endReason ?? "closed by the device's side", bytesIn, bytesOut)
        }
        connection.stateUpdateHandler = nil
        connection.cancel()
        guard let log else { return }
        Logger.engine.info("Tunnel to \(self.engineLabel, privacy: .public) :\(self.port, privacy: .public) closed (\(log.reason, privacy: .public)), \(log.received, privacy: .public) bytes in, \(log.sent, privacy: .public) out")
    }

    private func noteEnd(_ reason: String) {
        lock.withLock { if endReason == nil { endReason = reason } }
    }
}
