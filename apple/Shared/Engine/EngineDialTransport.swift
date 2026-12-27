// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// How a connection reaches the engine. Shown only in the engine's details.
nonisolated enum EngineConnectionPath: String, Sendable, Equatable {
    case computer, direct, tailcat
    case lan
    case tailscale
    case tailcatDirect
    case tailcatRelay

    static func direct(host: String, vpn: Bool, local: Bool) -> Self {
        if vpn { return EngineTCPEndpoint.isTailscaleHost(host) ? .tailscale : .direct }
        return local ? .lan : .direct
    }

    var isTailcat: Bool { self == .tailcat || self == .tailcatDirect || self == .tailcatRelay }
}

/// A tunnel to the engine reached through a local bridge on 127.0.0.1 (Tailcat on the
/// iPhone and the iPad). The implementation owns the tunnel's client and its bridge.
nonisolated protocol EngineTunnel: AnyObject, Sendable {
    /// Opens the tunnel and its bridge when they are not open, and returns the bridge's port.
    /// One try: a failure is retried by the core's next attempt, after its growing wait.
    func openBridge() async throws -> UInt16
    /// The active peer path, unqualified when the bridge cannot report it.
    func currentPath() async -> EngineConnectionPath
    /// Closes the tunnel and its bridge, leaving no client nor local port open.
    func close() async
    /// The device's network changed: the tunnel looks for its path again.
    func notifyNetworkChanged() async
    /// A connection to the bridge's `port` was refused: nothing listens there any more. A tunnel
    /// whose bridge another process keeps (the Mac's local engine's forward) forgets that port,
    /// so its next `openBridge()` asks for another. No retry of its own: the core's next attempt
    /// is the retry.
    func bridgeRefused(port: UInt16) async
}

extension EngineTunnel {
    func notifyNetworkChanged() async {}
    func bridgeRefused(port: UInt16) async {}
}

extension EngineTransportError {
    /// The connection was refused (`ECONNREFUSED`): on 127.0.0.1, nobody listens on that port.
    var isRefused: Bool {
        if case .connectionFailed(let code, _) = self { return code == ECONNREFUSED }
        return false
    }
}

/// The active engine's tunnel as the app's lifecycle allows it. It opens only on a connection
/// attempt and only while allowed (foreground, or background with voice); `suspend()` closes it
/// until `resume()`, `retire()` for good (another engine, forgotten, revoked). Each open reads
/// the engine's address anew, so an address changed by `remote.tailcat` replaces the tunnel.
nonisolated final class EngineTunnelGate: EngineTunnel, @unchecked Sendable {
    /// The engine's address now, and how to make a tunnel to it; nil: the engine has none.
    typealias Source = @Sendable () -> (address: String, make: @Sendable () -> any EngineTunnel)?

    /// Why an open was refused: no address, suspended or retired.
    struct Unavailable: Error {}

    private let source: Source
    private let lock = NSLock()
    // Under `lock`.
    private var current: (address: String, tunnel: any EngineTunnel)?
    private var lease: UUID?
    private var isSuspended = false
    private var isRetired = false

    init(source: @escaping Source) {
        self.source = source
    }

    /// Whether the gate lets a tunnel open now.
    var isOpenAllowed: Bool { lock.withLock { !isSuspended && !isRetired } }
    /// Whether a tunnel is held (opening or open).
    var holdsTunnel: Bool { lock.withLock { current != nil } }

    /// The client may start a new round before the previous round's cleanup runs.
    /// Detach the resource synchronously. An old release cannot take a newer bridge.
    fileprivate func reserve() -> UUID {
        let id = UUID()
        lock.withLock { lease = id }
        return id
    }

    fileprivate func release(_ id: UUID) {
        let tunnel = lock.withLock { () -> (any EngineTunnel)? in
            guard lease == id else { return nil }
            defer { lease = nil; current = nil }
            return current?.tunnel
        }
        if let tunnel { Task { await tunnel.close() } }
    }

    /// Read the source under the same lock as open. Detach only the old
    /// address, so asynchronous close can never take a replacement forward.
    func invalidateObsoleteBridge() {
        let stale = lock.withLock { () -> (any EngineTunnel)? in
            guard let current else { return nil }
            let next = source()?.address
            // remote.changed can withdraw the route before remote.set answers.
            // The winning dial releases its bridge when the engine ends the
            // stream. An unleased preview bridge can close immediately.
            guard current.address != next, next != nil || lease == nil else { return nil }
            self.current = nil
            return current.tunnel
        }
        if let stale { Task { await stale.close() } }
    }

    func openBridge() async throws -> UInt16 { try await openBridge(for: nil) }

    fileprivate func openBridge(for id: UUID?) async throws -> UInt16 {
        let (tunnel, stale) = lock.withLock { () -> ((any EngineTunnel)?, (any EngineTunnel)?) in
            if let id, id != lease { return (nil, nil) }
            guard !isSuspended, !isRetired, let wanted = source() else {
                // Refuse new preview flows without cutting the winning dial.
                if id == nil, lease != nil { return (nil, nil) }
                defer { current = nil }
                return (nil, current?.tunnel)
            }
            if let current, current.address == wanted.address { return (current.tunnel, nil) }
            let stale = current?.tunnel
            let made = wanted.make()
            current = (wanted.address, made)
            return (made, stale)
        }
        if let stale { await stale.close() }
        guard let tunnel else { throw Unavailable() }
        try Task.checkCancellation()
        let port = try await tunnel.openBridge()
        // Suspended or replaced while it opened: it must not stay open.
        let kept = lock.withLock { !isSuspended && !isRetired && current?.tunnel === tunnel }
        guard kept else {
            await tunnel.close()
            throw Unavailable()
        }
        return port
    }

    func currentPath() async -> EngineConnectionPath {
        await sample(for: nil) ?? .tailcat
    }

    /// A rotating gate may already serve another peer while the previous socket drains.
    fileprivate func sample(for id: UUID?) async -> EngineConnectionPath? {
        guard let tunnel = lock.withLock({ id == nil || id == lease ? current?.tunnel : nil }) else { return nil }
        let path = await tunnel.currentPath()
        guard lock.withLock({ current?.tunnel === tunnel && (id == nil || id == lease) }) else { return nil }
        return path
    }

    /// Closes the tunnel; the next attempt may open it again.
    func close() async {
        await take()?.close()
    }

    func notifyNetworkChanged() async {
        await lock.withLock({ current?.tunnel })?.notifyNetworkChanged()
    }

    func bridgeRefused(port: UInt16) async {
        await lock.withLock({ current?.tunnel })?.bridgeRefused(port: port)
    }

    /// Refuses to open the tunnel from this call on, until `resume()`, and closes it. The refusal
    /// holds at once, not when the tunnel has closed: a `resume()` right after (the app back to
    /// the foreground) comes after it. The returned task ends once the tunnel is closed.
    @discardableResult
    func suspend() -> Task<Void, Never> {
        let tunnel = lock.withLock { () -> (any EngineTunnel)? in
            isSuspended = true
            lease = nil
            defer { current = nil }
            return current?.tunnel
        }
        return Task { await tunnel?.close() }
    }

    func resume() {
        lock.withLock { isSuspended = false }
    }

    /// Closes the tunnel and never opens it again.
    func retire() async {
        lock.withLock { isRetired = true }
        await close()
    }

    private func take() -> (any EngineTunnel)? {
        lock.withLock {
            defer { current = nil }
            return current?.tunnel
        }
    }
}

/// One round of pinned KoeWire greetings. Only the selected stream reaches EngineClient.
/// Each candidate has a private reader and queue until the coordinator transfers ownership.
nonisolated final class EngineDialTransport: EnginePairingTransport, @unchecked Sendable {
    typealias MakeTransport = @Sendable (EngineTCPEndpoint) -> any EngineTransport
    typealias Coordinator = EngineDialCoordinator

    struct Refusal: Error { let state: EngineConnectionState }

    private let direct: [EngineTCPEndpoint]
    private let tunnel: (any EngineTunnel)?
    private let lease: UUID?
    private let make: MakeTransport
    private let accepts: (@Sendable (Data?) -> Bool)?
    private let expectedID: String?
    private let mode: Coordinator.Mode
    private let lock = NSLock()
    private var closed = false
    private var failedRoute: EngineConnectionTrace.Route?
    private var timedOut: EngineConnectionTrace.Cause?
    var timeoutCause: EngineConnectionTrace.Cause? { lock.withLock { timedOut } }
    var traceRoute: EngineConnectionTrace.Route {
        if let path { return path.isTailcat ? .tunnel : .direct }
        return lock.withLock { failedRoute } ?? (direct.isEmpty ? .tunnel : tunnel == nil ? .direct : .racing)
    }

    private var winner: (transport: any EngineTransport, path: EngineConnectionPath, stream: AsyncStream<EngineTransportEvent>)?
    private var cancel: (@Sendable () -> Void)?
    private var authorized = false
    private var drop: (@Sendable () -> Void)?
    private let retry = AsyncStream.makeStream(of: Coordinator.Backoff.self)

    /// A failed round is already waiting. An adopted session can fail later (including
    /// keep-alive expiry). Either way the same coordinator starts the next generation.
    func waitForRetry() async -> Coordinator.Backoff? {
        defer { close() }
        lock.withLock { drop }?()
        for await counter in retry.stream { return counter }
        return nil
    }

    init(direct: [EngineTCPEndpoint], tunnel: (any EngineTunnel)?, expectedID: String? = nil,
         accepts: (@Sendable (Data?) -> Bool)? = nil, make: @escaping MakeTransport) {
        self.direct = direct
        self.tunnel = tunnel
        lease = (tunnel as? EngineTunnelGate)?.reserve()
        self.expectedID = expectedID
        self.accepts = accepts
        self.mode = accepts == nil ? .reconnect : .link
        self.make = make
    }

    var path: EngineConnectionPath? {
        guard let winner = lock.withLock({ winner }) else { return nil }
        if winner.path.isTailcat { return winner.path }
        return (winner.transport as? EngineTCPTransport)?.directPath ?? .direct
    }

    func currentPath() async -> EngineConnectionPath? {
        guard path?.isTailcat == true else { return path }
        if let gate = tunnel as? EngineTunnelGate { return await gate.sample(for: lease) }
        return await tunnel?.currentPath() ?? .tailcat
    }
    var lastReceived: ContinuousClock.Instant? { winningTransport?.lastReceived }
    var winningTransport: (any EngineTransport)? { lock.withLock { winner?.transport } }
    var serverCertificateDER: Data? { (winningTransport as? any EnginePairingTransport)?.serverCertificateDER }
    var connectedEndpoint: EngineTCPEndpoint? {
        guard path?.isTailcat == false else { return nil }
        return (winningTransport as? any EnginePairingTransport)?.connectedEndpoint
    }

    func takeClaim() -> Bool {
        lock.withLock {
            defer { authorized = false }
            return authorized && !closed
        }
    }

    var incoming: AsyncStream<EngineTransportEvent> {
        lock.withLock { winner?.stream } ?? AsyncStream { $0.finish() }
    }

    func send(_ message: EngineTransportMessage) async throws {
        guard let winner = winningTransport else { throw EngineTransportError.notOpen }
        try await winner.send(message)
    }

    func ping() async throws {
        guard let winner = winningTransport else { throw EngineTransportError.notOpen }
        try await winner.ping()
    }

    func close() {
        let stop = lock.withLock {
            closed = true
            defer { cancel = nil }
            return cancel
        }
        releaseGate()
        stop?()
        retry.continuation.finish()
    }

    private func releaseGate() {
        if let lease { (tunnel as? EngineTunnelGate)?.release(lease) }
    }

    /// Pinned rounds require the client hello. A transport-only open cannot select a session.
    func open() async throws { throw EngineTransportError.notOpen }

    @MainActor
    func greet(_ hello: Hello, round: Int, timing: EngineClientConfiguration.Timing = .init(),
               backoff: Coordinator.Backoff = .init(), knownID: String? = nil) async throws -> EngineConnectionInfo {
        let race = Round(self, hello: hello, round: round, timing: timing, backoff: backoff, knownID: knownID)
        return try await withCheckedThrowingContinuation { continuation in
            let start = lock.withLock {
                guard !closed else { return false }
                cancel = { Task { @MainActor in race.stop() } }
                return true
            }
            guard start else { return continuation.resume(throwing: EngineTransportError.notOpen) }
            race.completion = continuation
            race.coordinator.start()
        }
    }

    @MainActor private final class Round {
        weak var owner: EngineDialTransport?
        let hello: Hello
        let expectedID: String?
        var coordinator: Coordinator!
        var completion: CheckedContinuation<EngineConnectionInfo, Error>?
        var refusal: EngineConnectionState?
        var failure: Error = EngineTransportError.notOpen

        init(_ dial: EngineDialTransport, hello: Hello, round: Int,
             timing: EngineClientConfiguration.Timing, backoff: Coordinator.Backoff, knownID: String?) {
            self.owner = dial
            self.hello = hello
            self.expectedID = dial.expectedID ?? knownID
            let routes: Coordinator.Snapshot = (dial.direct, dial.tunnel == nil ? nil : PairingLink.defaultPort)
            coordinator = Coordinator(mode: dial.mode, previousRounds: round - 1,
                timing: timing, backoff: backoff, resume: { [weak dial] in dial?.retry.continuation.yield($0) },
                snapshot: { routes }, launch: { [weak self] attempt in
                    guard let self else { return {} }
                    let candidate = Candidate()
                    candidate.task = Task { await self.run(candidate, attempt) }
                    return { candidate.close() }
                }, observe: { [weak self] _, event in self?.observe(event) })
        }

        func stop() {
            coordinator.stop()
            finish(.failure(EngineTransportError.notOpen))
        }

        func finish(_ result: Result<EngineConnectionInfo, Error>) {
            completion?.resume(with: result)
            completion = nil
        }

        func observe(_ event: Coordinator.Event) {
            switch event {
            case .failed(let attempt, let reason):
                if let owner {
                    owner.lock.withLock {
                        if case .tunnel = attempt.target { owner.failedRoute = .tunnel }
                        else { owner.failedRoute = .direct }
                        if reason == .timeout { owner.timedOut = attempt.timeoutCause }
                    }
                }
                if case .tunnel = attempt.target { owner?.releaseGate() }
                if reason == .timeout { failure = Refusal(state: .disconnected(.handshakeTimedOut)) }
            case .terminal(.pin): finish(.failure(EngineTransportError.serverCertificateRejected))
            case .terminal: finish(.failure(Refusal(state: refusal ?? .disconnected(.notPaired))))
            case .idle, .wait: finish(.failure(failure))
            default: break
            }
        }

        func run(_ candidate: Candidate, _ attempt: Coordinator.Attempt) async {
            guard let dial = owner, !Task.isCancelled else { return }
            let endpoint: EngineTCPEndpoint
            var bridgePort: UInt16?
            do {
                switch attempt.target {
                case .direct(let target):
                    endpoint = target
                    candidate.path = .direct
                case .tunnel:
                    guard let tunnel = dial.tunnel else { throw EngineTransportError.notOpen }
                    let port: UInt16
                    if let gate = tunnel as? EngineTunnelGate {
                        port = try await gate.openBridge(for: dial.lease)
                    } else {
                        port = try await tunnel.openBridge()
                    }
                    try Task.checkCancellation()
                    bridgePort = port
                    attempt.bridgeReady()
                    endpoint = EngineTCPEndpoint(host: "127.0.0.1", port: port)
                    // Peer evidence can require an RPC. Sample only after authentication,
                    // outside the race, through the winning dial's lease.
                    candidate.path = .tailcat
                }
                try Task.checkCancellation()
                let transport = dial.make(endpoint)
                if dial.lock.withLock({ dial.closed }) { transport.close(); return }
                candidate.transport = transport
                try await transport.open()
                try Task.checkCancellation()
                if let accepts = dial.accepts,
                   !accepts((transport as? any EnginePairingTransport)?.serverCertificateDER) {
                    throw EngineTransportError.serverCertificateRejected
                }
                attempt.opened(.init(close: { candidate.close() }, adopt: { [weak self] in
                    self?.adopt(candidate, attempt: attempt)
                }, claim: { [weak self, weak dial] in
                    guard let dial, let info = candidate.info else { return }
                    dial.lock.withLock { dial.authorized = true }
                    self?.finish(.success(info))
                }))
                try Task.checkCancellation()
                var auth: AuthStatus?
                let events = transport.incoming
                for await event in events {
                    try Task.checkCancellation()
                    if candidate.adopted {
                        candidate.output.yield(event)
                        break
                    }
                    guard case .message(let message) = event else { throw EngineTransportError.notOpen }
                    if candidate.info != nil {
                        if case .close(let close) = try? Frame.decode(message.data).message {
                            refusal = .closed(code: close.code, message: close.message)
                            return attempt.closed(close)
                        }
                        candidate.output.yield(event)
                        continue
                    }
                    switch try Frame.decode(message.data).message {
                    case .close(let close):
                        refusal = .closed(code: close.code, message: close.message)
                        return attempt.closed(close)
                    case .authStatus(let status) where auth == nil:
                        if let expectedID, let engine = status.engine, engine.engineID != expectedID {
                            throw EngineTransportError.notOpen
                        }
                        refusal = Self.refusal(status)
                        guard attempt.authenticate(status) != nil else { return }
                        auth = status
                        try await transport.send(.binary(Frame(hello).encode()))
                    case .welcome(let welcome):
                        guard let auth, !welcome.engine.engineID.isEmpty,
                              expectedID.map({ $0 == welcome.engine.engineID }) ?? true,
                              auth.engine.map({ $0.engineID == welcome.engine.engineID }) ?? true,
                              welcome.protocolVersion >= hello.minProtocolVersion,
                              welcome.protocolVersion <= hello.protocolVersion,
                              welcome.protocolVersion >= auth.minProtocolVersion,
                              welcome.protocolVersion <= auth.protocolVersion else {
                            throw EngineTransportError.notOpen
                        }
                        candidate.info = EngineConnectionInfo(authStatus: auth, welcome: welcome)
                        attempt.welcome(authenticated: welcome.authenticated)
                    default: throw EngineTransportError.notOpen
                    }
                    if candidate.adopted { break }
                }
                guard candidate.adopted else { throw EngineTransportError.notOpen }
                await Self.forward(events, to: candidate.output)
            } catch {
                guard !Task.isCancelled else { return }
                let error = error as? EngineTransportError ?? .notOpen
                if case .tunnel = attempt.target, error.isRefused,
                   let port = bridgePort {
                    await dial.tunnel?.bridgeRefused(port: port)
                }
                if error != .serverCertificateRejected { failure = error }
                candidate.close()
                attempt.failed(error)
            }
        }

        nonisolated static func forward(_ events: AsyncStream<EngineTransportEvent>,
                                        to output: AsyncStream<EngineTransportEvent>.Continuation) async {
            for await event in events { output.yield(event) }
            output.finish()
        }

        static func refusal(_ status: AuthStatus) -> EngineConnectionState {
            let engine = EngineProtocolRange(min: Int(status.minProtocolVersion), max: Int(status.protocolVersion))
            if engine.max < EngineProtocolRange.firstEngineLine { return .disconnected(.legacyHost) }
            if !EngineProtocolRange.current.overlaps(engine) {
                return .incompatible(.init(client: .current, engine: engine, engineAppVersion: status.appVersion))
            }
            if status.reason == .noCertificate { return .disconnected(.noCertificate) }
            return .disconnected(.notPaired)
        }

        func adopt(_ candidate: Candidate, attempt: Coordinator.Attempt) {
            guard let dial = owner, let info = candidate.info, let transport = candidate.transport else { return }
            candidate.adopted = true
            dial.lock.withLock {
                dial.winner = (transport, candidate.path, candidate.stream)
                dial.drop = { Task { @MainActor in attempt.failed(.notOpen) } }
            }
            if !candidate.path.isTailcat, let tunnel = dial.tunnel {
                if dial.lease != nil { dial.releaseGate() }
                else { Task { await tunnel.close() } }
            }
            if dial.mode == .reconnect { finish(.success(info)) }
        }
    }

    @MainActor private final class Candidate {
        let stream: AsyncStream<EngineTransportEvent>
        let output: AsyncStream<EngineTransportEvent>.Continuation
        var task: Task<Void, Never>?
        var transport: (any EngineTransport)?
        var info: EngineConnectionInfo?
        var path = EngineConnectionPath.direct
        var adopted = false
        var closed = false

        init() { (stream, output) = AsyncStream.makeStream(of: EngineTransportEvent.self) }

        func close() {
            guard !closed else { return }
            closed = true
            task?.cancel()
            transport?.close()
            output.finish()
        }
    }
}
