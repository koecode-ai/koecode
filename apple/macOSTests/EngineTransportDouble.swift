// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
#if os(iOS)
@testable import iOS
#else
@testable import KoeCode
#endif

/// An in-memory engine for the KoeWire client core's tests: no socket, no
/// process. `FakeEngine` holds the script (what `auth_status` and `welcome` say,
/// how rpcs are answered, whether pings get a pong) and hands the core a fresh
/// `EngineTransportDouble` per connection through `factory`. Tests can also push frames,
/// cut the connection or close it from the engine's side.
final class FakeEngine: @unchecked Sendable {
    private let lock = NSLock()
    private var _transports: [EngineTransportDouble] = []

    private var _silent = false
    var silent: Bool {
        get { lock.withLock { _silent } }
        set { lock.withLock { _silent = newValue } }
    }

    // The script. Change it before the connection that should see it.
    private var _authStatus = AuthStatus(authenticated: true, protocolVersion: 5, minProtocolVersion: 5,
                                         appVersion: "9.9.9-fake", hostname: "fake-host")
    private var _welcome = FakeEngine.makeWelcome()
    private var _answersPings = true
    private var _openError: EngineTransportError?
    private var _rpcResponder: (@Sendable (RPC) -> RPCResult?)?
    private var _resyncResponder: (@Sendable (Resync) -> [Frame])?

    var authStatus: AuthStatus {
        get { lock.withLock { _authStatus } }
        set { lock.withLock { _authStatus = newValue } }
    }
    var welcome: Welcome {
        get { lock.withLock { _welcome } }
        set { lock.withLock { _welcome = newValue } }
    }
    /// When false, `ping()` never returns until the connection drops.
    var answersPings: Bool {
        get { lock.withLock { _answersPings } }
        set { lock.withLock { _answersPings = newValue } }
    }
    /// When set, `open()` fails with it.
    var openError: EngineTransportError? {
        get { lock.withLock { _openError } }
        set { lock.withLock { _openError = newValue } }
    }
    /// Answers each rpc the client sends; nil (or returning nil) leaves it unanswered so the
    /// test can answer it with `deliver`.
    var rpcResponder: (@Sendable (RPC) -> RPCResult?)? {
        get { lock.withLock { _rpcResponder } }
        set { lock.withLock { _rpcResponder = newValue } }
    }

    /// Answers the client's `resync` with these frames (replayed events, `resync_complete`);
    /// nil leaves it unanswered so the test can answer with `deliver`.
    var resyncResponder: (@Sendable (Resync) -> [Frame])? {
        get { lock.withLock { _resyncResponder } }
        set { lock.withLock { _resyncResponder = newValue } }
    }

    static func makeWelcome(authenticated: Bool = true, maxFrameBytes: Int64 = 1 << 20,
                            lastSeq: Int64 = 0, bootID: String? = "boot-1") -> Welcome {
        Welcome(protocolVersion: 5, authenticated: authenticated,
                engine: EngineInfo(engineID: "engine-fake", engineName: "Fake", kind: .macAppBundled,
                                   os: "darwin", arch: "arm64", engineVersion: "9.9.9-fake"),
                clientID: "client-1", capabilities: [], maxFrameBytes: maxFrameBytes,
                lastSeq: lastSeq, bootID: bootID)
    }

    /// Every transport the core asked for, oldest first.
    var transports: [EngineTransportDouble] { lock.withLock { _transports } }
    var current: EngineTransportDouble? { transports.last }

    var factory: EngineTransportFactory {
        return { [self] in
            let transport = EngineTransportDouble(engine: self)
            lock.withLock { _transports.append(transport) }
            return transport
        }
    }

    /// A configuration for an `EngineClient` of this engine, with test-sized timings.
    func configuration(protocolRange: EngineProtocolRange = .current,
                       rpcTimeout: Duration = .seconds(2),
                       adjust: (inout EngineClientConfiguration.Timing) -> Void = { _ in }) -> EngineClientConfiguration {
        var timing = EngineClientConfiguration.Timing()
        timing.rpcTimeout = rpcTimeout
        timing.handshakeTimeout = .seconds(2)
        adjust(&timing)
        return EngineClientConfiguration(transportFactory: factory,
                                         client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test"),
                                         protocolRange: protocolRange, timing: timing)
    }
}

/// One connection of `FakeEngine`.
final class EngineTransportDouble: EngineTransport, @unchecked Sendable {
    let incoming: AsyncStream<EngineTransportEvent>
    /// The frames the client sent, decoded, in order.
    let sent: AsyncStream<Frame>
    /// When the core asked the factory for this connection (to measure the back-off).
    let createdAt = Date()

    /// Weak: the client's writer task can still send after the test let go
    /// of its FakeEngine; a frame for a gone engine is simply dropped.
    private weak var engine: FakeEngine?
    private let incomingContinuation: AsyncStream<EngineTransportEvent>.Continuation
    private let sentContinuation: AsyncStream<Frame>.Continuation
    private let lock = NSLock()
    private var isOpen = false
    private var isDropped = false
    private var _sentFrames: [Frame] = []
    private var _pingCount = 0
    private var _closeCalls = 0
    private var stalledPings: [CheckedContinuation<Void, Error>] = []

    init(engine: FakeEngine) {
        self.engine = engine
        (incoming, incomingContinuation) = AsyncStream.makeStream(of: EngineTransportEvent.self, bufferingPolicy: .unbounded)
        (sent, sentContinuation) = AsyncStream.makeStream(of: Frame.self, bufferingPolicy: .unbounded)
    }

    var sentFrames: [Frame] { lock.withLock { _sentFrames } }
    var pingCount: Int { lock.withLock { _pingCount } }
    var closeCalls: Int { lock.withLock { _closeCalls } }
    var wasOpened: Bool { lock.withLock { isOpen || isDropped } }

    func open() async throws {
        guard let engine else { throw EngineTransportError.notOpen }
        if let error = engine.openError {
            drop(.failed(error))
            throw error
        }
        lock.withLock { isOpen = true }
        deliver(Frame(engine.authStatus))
    }

    func send(_ message: EngineTransportMessage) async throws {
        let open = lock.withLock { isOpen && !isDropped }
        guard open else { throw EngineTransportError.notOpen }
        guard case .binary(let data) = message else {
            preconditionFailure("the core must send MessagePack (binary) frames")
        }
        let frame = try Frame.decode(data)
        guard let engine else { return }
        lock.withLock { _sentFrames.append(frame) }
        sentContinuation.yield(frame)
        switch frame.message {
        case .hello:
            if !engine.silent { deliver(Frame(engine.welcome)) }
        case .rpc(let rpc):
            if let result = engine.rpcResponder?(rpc) { deliver(Frame(result)) }
        case .resync(let resync):
            for reply in engine.resyncResponder?(resync) ?? [] { deliver(reply) }
        default:
            break
        }
    }

    func ping() async throws {
        let (open, answers) = lock.withLock { (isOpen && !isDropped, engine?.answersPings ?? true) }
        guard open else { throw EngineTransportError.notOpen }
        lock.withLock { _pingCount += 1 }
        if answers { return }
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            let stillOpen = lock.withLock {
                if isDropped { return false }
                stalledPings.append(continuation)
                return true
            }
            if !stillOpen { continuation.resume(throwing: EngineTransportError.notOpen) }
        }
    }

    func close() {
        lock.withLock { _closeCalls += 1 }
        drop(.closedLocally)
    }

    // MARK: The engine's side

    private var received: ContinuousClock.Instant?
    var lastReceived: ContinuousClock.Instant? { lock.withLock { received } }

    /// Sends a frame to the client (MessagePack, or JSON text with `json`).
    func deliver(_ frame: Frame, json: Bool = false) {
        guard lock.withLock({ !isDropped }) else { return }
        lock.withLock { received = .now }
        incomingContinuation.yield(.message(json ? .text(frame.encodeJSON()) : .binary(frame.encode())))
    }

    /// Sends raw bytes (to test unreadable frames).
    func deliverRaw(_ data: Data) {
        guard lock.withLock({ !isDropped }) else { return }
        if !data.isEmpty { lock.withLock { received = .now } }
        incomingContinuation.yield(.message(.binary(data)))
    }

    /// The connection breaks without a close (like `EngineUnixTransport.cutForTesting`).
    func cut() {
        drop(.failed(.connectionLost(posixCode: nil, description: "cut by the test")))
    }

    /// The engine closes the WebSocket.
    func closeByPeer(code: UInt16? = 1000) {
        drop(.closedByPeer(code: code))
    }

    private func drop(_ cause: EngineTransportDropCause) {
        let stalled: [CheckedContinuation<Void, Error>]? = lock.withLock {
            if isDropped { return nil }
            isDropped = true
            let pings = stalledPings
            stalledPings = []
            return pings
        }
        guard let stalled else { return }
        for ping in stalled { ping.resume(throwing: EngineTransportError.notOpen) }
        incomingContinuation.yield(.dropped(cause))
        incomingContinuation.finish()
        sentContinuation.finish()
    }
}
