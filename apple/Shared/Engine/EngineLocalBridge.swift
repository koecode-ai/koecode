// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import os

/// One byte stream inside a tunnel to the engine (a Tailcat TCP flow). The bridge copies
/// bytes both ways and never looks at them: the TLS inside is the transport's.
nonisolated protocol EngineBridgeStream: AnyObject, Sendable {
    /// The next bytes; empty at the end of the stream.
    func read(maximumBytes: Int) async throws -> Data
    func write(_ data: Data) async throws
    func close() async
}

/// A local listener on 127.0.0.1 whose connections each become a stream to the engine's TLS
/// port inside a tunnel. Network.framework cannot run its TLS over a stream of our own, so
/// `EngineTCPTransport` connects here with its TLS unchanged (device identity, pin, ALPN) and
/// the bridge only copies bytes: it never terminates or relaxes the TLS.
///
/// The port is the system's choice on each open (never a fixed one, which another process may
/// hold); only loopback peers are accepted, and at most `maximumConnections` at once, so
/// nothing else on the device can use the tunnel to open flows without bound.
nonisolated final class EngineLocalBridge: @unchecked Sendable {
    /// One transport attempt needs one connection; a few more cover an attempt that is still
    /// closing while the next one opens.
    static let defaultMaximumConnections = 4
    /// The loopback tunnels the engine lets one device have open at once (`EngineTunnelDialer`).
    static let engineTunnelsPerDevice = 32
    /// A bridge that also carries the loopback tunnels, each a connection of its own next to the
    /// KoeWire one: still a cap, so nothing else on the device opens flows without bound.
    static let tunnelMaximumConnections = defaultMaximumConnections + engineTunnelsPerDevice
    static let readChunk = 64 * 1024

    typealias OpenStream = @Sendable () async throws -> any EngineBridgeStream

    let maximumConnections: Int
    /// Called once, on the bridge's queue, when it stops listening without `close()`: the
    /// listener failed, or the system took its socket away (iOS does with an app it suspends,
    /// Technical Note TN2277). Whoever hands out the port must stop handing it out. Set before
    /// `open()`.
    var onEnded: (@Sendable () -> Void)?
    private let openStream: OpenStream
    private let queue = DispatchQueue(label: DiagnosticNames.queueLabel("engine.local-bridge"))

    // Confined to `queue`.
    private var listener: NWListener?
    private var connections: [ObjectIdentifier: EngineStreamPipe] = [:]
    private var closed = false
    private var openContinuation: CheckedContinuation<UInt16, Error>?

    init(maximumConnections: Int = EngineLocalBridge.defaultMaximumConnections, openStream: @escaping OpenStream) {
        self.maximumConnections = maximumConnections
        self.openStream = openStream
    }

    /// The connections being piped now.
    var activeConnections: Int { queue.sync { connections.count } }

    /// Starts listening on 127.0.0.1 and returns the port the system chose.
    func open() async throws -> UInt16 {
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: .ipv4(.loopback), port: .any)
        parameters.acceptLocalOnly = true
        parameters.allowLocalEndpointReuse = false
        let listener = try NWListener(using: parameters)
        return try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<UInt16, Error>) in
            // `listener` strongly only for the time of this block; the handler it keeps
            // holds it weakly, so it does not keep itself alive.
            queue.async { [self, listener] in
                guard !closed else {
                    continuation.resume(throwing: EngineTransportError.notOpen)
                    return
                }
                self.listener = listener
                openContinuation = continuation
                listener.stateUpdateHandler = { [weak self, weak listener] state in
                    guard let self else { return }
                    switch state {
                    case .ready:
                        settleOpen(.success(listener?.port?.rawValue ?? 0))
                    case .failed(let error):
                        settleOpen(.failure(error))
                        stop(asked: false)
                    case .cancelled:
                        settleOpen(.failure(EngineTransportError.notOpen))
                        stop(asked: false)
                    default:
                        break
                    }
                }
                listener.newConnectionHandler = { [weak self] connection in
                    self?.accept(connection)
                }
                listener.start(queue: queue)
            }
        }
    }

    private func settleOpen(_ result: Result<UInt16, Error>) {
        dispatchPrecondition(condition: .onQueue(queue))
        let continuation = openContinuation
        openContinuation = nil
        continuation?.resume(with: result)
    }

    /// Stops listening and cuts every piped connection with its stream.
    func close() {
        queue.async { [self] in stop(asked: true) }
    }

    /// Takes the listener and its connections away without `close()`, as iOS does with the
    /// sockets of an app it suspended (Technical Note TN2277): `onEnded` follows.
    func cut() {
        queue.async { [self] in listener?.cancel() }
    }

    /// Stops listening and cuts every piped connection with its stream, once; `onEnded` when
    /// nobody asked for it.
    private func stop(asked: Bool) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard !closed else { return }
        closed = true
        listener?.cancel()
        listener = nil
        let pipes = connections.values
        connections.removeAll()
        for pipe in pipes { pipe.cancel() }
        guard !asked else { return }
        Logger.engine.info("Local bridge: stopped listening without being closed")
        onEnded?()
    }

    // MARK: Connections

    private func accept(_ connection: NWConnection) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard !closed, connections.count < maximumConnections, Self.isLoopback(connection.endpoint) else {
            Logger.engine.info("Local bridge: refused a connection (\(self.connections.count) open)")
            connection.cancel()
            return
        }
        let pipe = EngineStreamPipe(local: EngineNWLocalPeer(connection, queue: queue), logPrefix: "Local bridge")
        let id = ObjectIdentifier(pipe)
        connections[id] = pipe
        let queue = queue
        pipe.onEnd = { [weak self] in
            queue.async { [weak self] in self?.connections[id] = nil }
        }
        pipe.start(openStream: openStream)
    }

    static func isLoopback(_ endpoint: NWEndpoint) -> Bool {
        guard case .hostPort(let host, _) = endpoint else { return false }
        switch host {
        case .ipv4(let address): return address.isLoopback
        case .ipv6(let address): return address.isLoopback
        default: return false
        }
    }
}

/// The device's side of a pipe: a local connection to copy bytes from and to.
nonisolated protocol EngineLocalPeer: AnyObject, Sendable {
    func start()
    /// The next bytes; nil once the connection ended. Never empty.
    func receive(maximumBytes: Int) async -> Data?
    /// Whether the bytes were written.
    func send(_ data: Data) async -> Bool
    /// Closes the connection; pending calls return at once. More than once is harmless.
    func cancel()
}

/// A local connection Network.framework accepted (the local bridge's).
nonisolated final class EngineNWLocalPeer: EngineLocalPeer, @unchecked Sendable {
    let connection: NWConnection
    private let queue: DispatchQueue

    init(_ connection: NWConnection, queue: DispatchQueue) {
        self.connection = connection
        self.queue = queue
    }

    /// Starts the connection unless its owner already did (the Mac's loopback proxy reads the
    /// request head before the pipe takes the connection over).
    func start() {
        guard case .setup = connection.state else { return }
        connection.start(queue: queue)
    }

    func receive(maximumBytes: Int) async -> Data? {
        while true {
            let (data, ended) = await withCheckedContinuation { (continuation: CheckedContinuation<(Data?, Bool), Never>) in
                connection.receive(minimumIncompleteLength: 1, maximumLength: maximumBytes) { data, _, isComplete, error in
                    continuation.resume(returning: (data, isComplete || error != nil))
                }
            }
            if let data, !data.isEmpty { return data }
            if ended || Task.isCancelled { return nil }
        }
    }

    func send(_ data: Data) async -> Bool {
        await withCheckedContinuation { continuation in
            connection.send(content: data, completion: .contentProcessed { error in
                continuation.resume(returning: error == nil)
            })
        }
    }

    func cancel() {
        connection.cancel()
    }
}

/// One local connection and its stream to the engine, copied both ways until either side ends.
/// The local bridge's, the loopback mirror's and the Mac's loopback proxy's connections all go
/// through it: none looks at the bytes.
nonisolated final class EngineStreamPipe: @unchecked Sendable {
    let local: any EngineLocalPeer
    /// Names the owner in the log.
    let logPrefix: String
    /// Called once, when the pipe ends; set before `start`.
    var onEnd: (@Sendable () -> Void)?
    private let lock = NSLock()
    private var stream: (any EngineBridgeStream)?
    private var ended = false
    private var tasks: [Task<Void, Never>] = []

    init(local: any EngineLocalPeer, logPrefix: String) {
        self.local = local
        self.logPrefix = logPrefix
    }

    func start(openStream: @escaping EngineLocalBridge.OpenStream) {
        local.start()
        let task = Task { [self] in
            let stream: any EngineBridgeStream
            do {
                stream = try await openStream()
            } catch {
                Logger.engine.info("\(self.logPrefix, privacy: .public): no stream to the engine: \(String(describing: error), privacy: .public)")
                cancel()
                return
            }
            let keep = lock.withLock { () -> Bool in
                guard !ended else { return false }
                self.stream = stream
                return true
            }
            guard keep else {
                await stream.close()
                return
            }
            let upstream = Task { await self.copyToStream(stream) }
            lock.withLock { tasks.append(upstream) }
            await copyFromStream(stream)
        }
        lock.withLock { tasks.append(task) }
    }

    /// Local connection → tunnel.
    private func copyToStream(_ stream: any EngineBridgeStream) async {
        while let data = await local.receive(maximumBytes: EngineLocalBridge.readChunk) {
            do { try await stream.write(data) } catch { break }
        }
        cancel()
    }

    /// Tunnel → local connection.
    private func copyFromStream(_ stream: any EngineBridgeStream) async {
        while true {
            let data: Data
            do { data = try await stream.read(maximumBytes: EngineLocalBridge.readChunk) } catch { break }
            if data.isEmpty { break }
            guard await local.send(data) else { break }
        }
        cancel()
    }

    func cancel() {
        let ending = lock.withLock { () -> (first: Bool, stream: (any EngineBridgeStream)?, tasks: [Task<Void, Never>]) in
            guard !ended else { return (false, nil, []) }
            ended = true
            defer { self.stream = nil; self.tasks = [] }
            return (true, self.stream, self.tasks)
        }
        guard ending.first else { return }
        let (stream, tasks) = (ending.stream, ending.tasks)
        local.cancel()
        for task in tasks { task.cancel() }
        if let stream { Task { await stream.close() } }
        onEnd?()
    }
}
