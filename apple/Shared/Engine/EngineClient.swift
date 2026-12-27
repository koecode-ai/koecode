// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Compression
import Foundation
import zlib
import KoeWire
import os

/// One record per accepted link and one at teardown, including unsuccessful attempts.
/// Only closed vocabularies and measurements cross the public logging boundary.
nonisolated final class EngineConnectionTrace: Sendable {
    enum Request: String, Sendable {
        case connect, lifecycle, foreground, backgroundVoice, user, networkChanged, routeReplaced, retry
        case notification, watch, pairing, registry
    }
    enum Cause: String, Sendable {
        case noPong, networkChanged, transportError, peerClosed, localClose, handshakeTimeout
        case bridgeTimeout, connectTimeout, protocolMismatch, certificateRejected, notPaired
        case engineClosed, revoked, slowConsumer, background, routeReplaced, user, retired
        case unauthorized

        static func from(_ state: EngineConnectionState) -> Self {
            switch state {
            case .disconnected(.keepAliveTimedOut): return .noPong
            case .disconnected(.handshakeTimedOut): return .handshakeTimeout
            case .disconnected(.transport(.serverCertificateRejected)), .disconnected(.noCertificate): return .certificateRejected
            case .disconnected(.connectionLost(let drop)), .disconnected(.droppedDuringHandshake(let drop)):
                switch drop {
                case .closedByPeer: return .peerClosed
                case .closedLocally: return .localClose
                case .failed: return .transportError
                }
            case .disconnected(.notPaired): return .notPaired
            case .disconnected(.legacyHost), .incompatible, .closed(.protocolIncompatible, _): return .protocolMismatch
            case .closed(.revoked, _): return .revoked
            case .closed(.slowConsumer, _): return .slowConsumer
            case .closed(.unauthorized, _): return .unauthorized
            case .closed: return .engineClosed
            default: return .transportError
            }
        }
    }
    enum Route: String, Sendable { case direct, tunnel, racing }

    private let foreground = OSAllocatedUnfairLock(initialState: true)
    private let write: @Sendable (String) -> Void

    init(write: @escaping @Sendable (String) -> Void = { line in
        Logger.engine.notice("\(line, privacy: .public)")
    }) { self.write = write }

    func setForeground(_ value: Bool) { foreground.withLock { $0 = value } }

    func record(_ request: Request, route: Route, elapsed: Duration, cause: Cause? = nil) {
        let ms = elapsed / .milliseconds(1)
        let event = cause.map { "end cause=\($0.rawValue)" } ?? "open"
        let active = foreground.withLock { $0 }
        write("KoeLink \(event) request=\(request.rawValue) route=\(route.rawValue) duration_ms=\(Int(ms)) foreground=\(active)")
    }
}

/// The KoeWire client core: one connection with one engine (KoeWire README
/// «Connection»). It knows only `EngineTransport`, so the same core runs over the
/// Unix socket and over TCP + mutual TLS. There is no shared
/// instance: whoever needs an engine creates its own client.
///
/// Everything here runs on this actor or on detached tasks (frame decoding, writing), never
/// on the main thread.
actor EngineClient {
    nonisolated let settings: EngineConnectionSettings
    let configuration: EngineClientConfiguration

    /// The methods an unauthenticated connection may call.
    nonisolated static let methodsAllowedBeforeAuthentication: Set<String> = [
        RPCMethods.PairingClaim.name, RPCMethods.PairingPinExchange.name, RPCMethods.PairingPinConfirm.name,
        RPCMethods.EnginePing.name,
    ]

    private(set) var state: EngineConnectionState = .disconnected(nil) {
        didSet {
            guard state != oldValue else { return }
            if state.isConnected { configuration.pulse?.connected() } else { configuration.pulse?.disconnected() }
            configuration.observeConnection?(state, link?.transport)
            for continuation in stateContinuations.values { continuation.yield(state) }
        }
    }

    private nonisolated enum HandshakePhase { case awaitingAuthStatus, awaitingWelcome, done }

    /// One connection attempt: its transport and the tasks that serve it. A new attempt gets a
    /// new `generation`, so whatever the old transport still delivers is ignored.
    private nonisolated struct Link {
        let request: EngineConnectionTrace.Request
        let started = ContinuousClock.now
        var opened: ContinuousClock.Instant?
        let generation: UInt64
        let transport: any EngineTransport
        /// What the writer sends, in order, once the transport is open.
        let outgoing: AsyncStream<Data>
        let outbox: AsyncStream<Data>.Continuation
        let active = OSAllocatedUnfairLock(initialState: true)
        // An event supersedes every outstanding read. Replies supersede
        // earlier requests, even when the engine answers in reverse order.
        var directThrough: UInt64 = 0
        var statusThrough: UInt64 = 0
        var remoteThrough: UInt64 = 0
        var replacementThrough: UInt64 = 0
        var phase: HandshakePhase = .awaitingAuthStatus
        var authStatus: AuthStatus?
        var handshakeTimer: Task<Void, Never>?
        var keepAlive: Task<Void, Never>?
    }

    private nonisolated struct PendingCall {
        let number: UInt64
        let method: String
        let params: [String: KoeValue]
        let continuation: CheckedContinuation<RPCResult, Error>
        let timer: Task<Void, Never>
    }

    /// The answer, and the error's code when the call was refused before its handler ran
    /// (params that do not decode).
    private typealias DeviceHandler = @Sendable (RPC) async -> (result: RPCResult, refused: RPCErrorCode?)

    /// Told of each device rpc this client refused without a handler running: a method it did
    /// not register, or params that do not decode. Only the method and the code.
    typealias DeviceRPCRefusalObserver = @MainActor @Sendable (_ method: String, _ code: RPCErrorCode) -> Void

    private var generation: UInt64 = 0
    private var link: Link?
    private var handshakeWaiters: [CheckedContinuation<EngineConnectionState, Never>] = []
    private var pending: [String: PendingCall] = [:]
    private var nextCallNumber: UInt64 = 0
    private var deviceHandlers: [String: DeviceHandler] = [:]
    private var deviceRPCRefusalObserver: DeviceRPCRefusalObserver?
    private var rpcObserver: EngineRPCObserver?
    private var stateContinuations: [UUID: AsyncStream<EngineConnectionState>.Continuation] = [:]

    private nonisolated struct EventSubscriber {
        /// nil: every event.
        let types: Set<KoeWire.MessageType>?
        let continuation: AsyncStream<EngineEvent>.Continuation
    }

    private nonisolated struct StreamSubscriber {
        let types: Set<KoeWire.MessageType>
        let continuation: AsyncStream<Message>.Continuation
    }

    /// The highest `seq` delivered, and the engine run (`boot_id`) it belongs to: an event at
    /// or below it is a repeat. `seq` starts again on each engine run.
    private var lastAppliedSeq: UInt64 = 0
    private var appliedBootID: String?
    /// The chats last asked for (`watchChats`), said by the next `hello`.
    private var chatWatch: ChatWatch?
    private var eventSubscribers: [UUID: EventSubscriber] = [:]
    private var streamSubscribers: [UUID: StreamSubscriber] = [:]
    private var lifecycleContinuations: [UUID: AsyncStream<EngineLifecycleEvent>.Continuation] = [:]
    /// Whether a `welcome` ever came, so a later one with another `boot_id` is a restart.
    private var hasWelcomed = false
    /// Some migrated pairings only learn their engine id at the first pinned welcome.
    private var remoteEngineID: String?
    /// A `resync` is out and its `resync_complete` has not come: events wait in
    /// `resyncBuffer`, because live events (sent right after `welcome`) can come before the
    /// replayed ones and the replayed ones must not be dropped as repeats.
    private var resyncPending = false
    private var resyncBuffer: [EngineEvent] = []

    /// Set by `connect()`, cleared by `disconnect()`: while set, a connection that ends in a
    /// state that `reconnects` is opened again after `Timing.reconnectDelay`.
    private var wantsConnection = false
    /// Set by `shutDown()`: no `connect()` opens anything any more.
    private var isShutDown = false
    private var backoff = EngineDialCoordinator.Backoff()
    private var reconnectTask: Task<Void, Never>?

    init(configuration: EngineClientConfiguration, refusal: EngineConnectionState? = nil,
         settings: EngineConnectionSettings = EngineConnectionSettings()) {
        self.settings = settings
        self.configuration = configuration
        if let refusal, refusal.waitsForTheUser { state = refusal }
    }

    deinit {
        if state.isConnected { configuration.pulse?.disconnected() }
        reconnectTask?.cancel()
        link?.keepAlive?.cancel()
        link?.handshakeTimer?.cancel()
        link?.outbox.finish()
        link?.transport.close()
        for continuation in stateContinuations.values { continuation.finish() }
        for subscriber in eventSubscribers.values { subscriber.continuation.finish() }
        for subscriber in streamSubscribers.values { subscriber.continuation.finish() }
        for continuation in lifecycleContinuations.values { continuation.finish() }
    }

    // MARK: State

    /// The current state, then every change, until the client goes away or the consumer
    /// stops iterating.
    func stateUpdates() -> AsyncStream<EngineConnectionState> {
        let (stream, continuation) = AsyncStream.makeStream(of: EngineConnectionState.self,
                                                             bufferingPolicy: .unbounded)
        let id = UUID()
        stateContinuations[id] = continuation
        continuation.yield(state)
        continuation.onTermination = { [weak self] _ in
            Task { await self?.removeStateContinuation(id) }
        }
        return stream
    }

    private func removeStateContinuation(_ id: UUID) {
        stateContinuations[id] = nil
    }

    // MARK: Connecting

    /// Opens a connection and runs the handshake (`auth_status` → `hello` → `welcome`). Returns
    /// the state the first attempt ended in: connected, unauthenticated, incompatible, closed,
    /// or disconnected with the error. From then on the client keeps the connection up by
    /// itself, reconnecting with a growing wait, until `disconnect()` or an end that does not
    /// reconnect (`EngineConnectionState.reconnects`). With a connection already up or
    /// opening, it only returns the current state.
    @discardableResult
    func connect() async -> EngineConnectionState {
        guard let generation = beginConnecting(afterRefusal: true, request: .connect) else { return state }
        return await open(generation)
    }

    /// The app's lifecycle wants the connection up (start, back to the foreground, a retry from
    /// the screen): the one place that decides it, on the state as this actor holds it. Nothing
    /// when the connection is up or opening, nor after an end that waits for the user (a protocol
    /// mismatch, a revocation); otherwise an attempt begins at once, cutting short a wait between
    /// retries. Returns as soon as the attempt has begun (`.connecting`), not when it ends, so a
    /// `disconnect()` that comes next finds it and ends it.
    func connectIfNeeded(manual: Bool = false, request: EngineConnectionTrace.Request = .lifecycle) {
        if manual, state == .connecting { disconnect() }
        guard let generation = beginConnecting(afterRefusal: manual, request: manual ? .user : request) else { return }
        Task { _ = await self.open(generation) }
    }

    /// Wake a pending retry without replacing an open or connecting transport.
    func wake() {
        guard wantsConnection else { return }
        connectIfNeeded()
    }

    /// Only a live subscription can move to another path. A pending
    /// retry, a held greeting and an adopted session all belong to it.
    func networkChanged() {
        guard wantsConnection, !state.waitsForTheUser, configuration.hasRoute() else { return }
        generation += 1
        disconnect(cause: .networkChanged)
        connectIfNeeded(request: .networkChanged)
    }

    /// Begins an attempt unless one is up or opening, the client is shut down, or (without
    /// `afterRefusal`) the last end waits for the user; returns its generation.
    private func beginConnecting(afterRefusal: Bool, request: EngineConnectionTrace.Request) -> UInt64? {
        switch state {
        case .connecting, .connected, .unauthenticated: return nil
        default: break
        }
        guard !isShutDown, afterRefusal || !state.waitsForTheUser else { return nil }
        guard configuration.hasRoute() else {
            configuration.observeConnection?(nil, nil)
            return nil
        }
        backoff = .init()
        wantsConnection = true
        cancelReconnect()
        return beginAttempt(request)
    }

    /// `disconnect()` for good: a `connect()` already on its way to this actor, or any later
    /// one, opens nothing (a host let go of while it was about to connect).
    func shutDown() {
        isShutDown = true
        disconnect(cause: .retired)
    }

    /// Closes the connection and stops reconnecting until `connect()` is called again.
    /// In-flight calls fail with `connectionLost`.
    func disconnect(cause: EngineConnectionTrace.Cause = .user) {
        wantsConnection = false
        cancelReconnect()
        guard link != nil else {
            if !state.waitsForTheUser { state = .disconnected(nil) }
            return
        }
        end(with: .disconnected(nil), cause: cause)
    }

    // MARK: Reconnecting

    private func scheduleReconnect(_ dial: EngineDialTransport?) {
        if let dial {
            let generation = generation
            reconnectTask = Task { [weak self] in
                guard let counter = await dial.waitForRetry(), !Task.isCancelled else { return }
                await self?.reconnectNow(after: generation, backoff: counter)
            }
            return
        }
        let delay = backoff.next(configuration.timing)
        Logger.engine.info("Engine reconnection \(self.backoff.failures) in \(String(describing: delay), privacy: .public)")
        reconnectTask?.cancel()
        let generation = generation
        reconnectTask = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            await self?.reconnectNow(after: generation)
        }
    }

    private func reconnectNow(after previous: UInt64, backoff: EngineDialCoordinator.Backoff? = nil) async {
        guard generation == previous else { return }
        reconnectTask = nil
        guard wantsConnection, link == nil, state.reconnects else { return }
        guard configuration.hasRoute() else {
            configuration.observeConnection?(nil, nil)
            return
        }
        if let backoff { self.backoff = backoff }
        _ = await open(beginAttempt(.retry))
    }

    private func cancelReconnect() {
        reconnectTask?.cancel()
        reconnectTask = nil
    }

    /// The synchronous half of an attempt: a new link and its handshake timer, and `.connecting`,
    /// all in one step on this actor.
    private func beginAttempt(_ request: EngineConnectionTrace.Request) -> UInt64 {
        generation += 1
        let generation = generation
        let transport = configuration.transportFactory()
        let (outgoing, outbox) = AsyncStream.makeStream(of: Data.self, bufferingPolicy: .unbounded)
        link = Link(request: request, generation: generation, transport: transport, outgoing: outgoing, outbox: outbox)
        state = .connecting

        if transport is EngineDialTransport { return generation }
        let timeout = configuration.timing.handshakeTimeout
        link?.handshakeTimer = Task { [weak self] in
            try? await Task.sleep(for: timeout)
            guard !Task.isCancelled else { return }
            await self?.handshakeTimedOut(generation)
        }
        return generation
    }

    /// Opens the transport of attempt `generation` and runs its handshake; returns the state it
    /// ended in (or the current one, when the attempt was ended or replaced meanwhile).
    private func open(_ generation: UInt64) async -> EngineConnectionState {
        guard let link, link.generation == generation else { return state }
        let transport = link.transport
        do {
            if let dial = transport as? EngineDialTransport {
                let info = try await dial.greet(hello, round: Int(generation), timing: configuration.timing,
                                                backoff: backoff, knownID: remoteEngineID)
                guard isCurrent(generation) else { return state }
                remoteEngineID = info.engineID
                self.link?.authStatus = info.authStatus
                self.link?.phase = .awaitingWelcome
                Self.startWriter(link.outgoing, transport: transport)
                await receiveWelcome(info.welcome)
                guard isCurrent(generation) else { return state }
                startReader(transport, generation: generation)
                return state
            }
            try await transport.open()
        } catch {
            guard isCurrent(generation), case .connecting = state else { return state }
            if let refusal = error as? EngineDialTransport.Refusal {
                end(with: refusal.state)
                return state
            }
            let transportError = error as? EngineTransportError
                ?? .connectionFailed(posixCode: nil, description: String(describing: error))
            end(with: .disconnected(.transport(transportError)))
            return state
        }
        guard isCurrent(generation), case .connecting = state else { return state }

        Self.startWriter(link.outgoing, transport: transport)
        startReader(transport, generation: generation)

        return await withCheckedContinuation { continuation in
            if isCurrent(generation), case .connecting = state {
                handshakeWaiters.append(continuation)
            } else {
                continuation.resume(returning: state)
            }
        }
    }

    private func isCurrent(_ generation: UInt64) -> Bool {
        link?.generation == generation
    }

    /// Writes the outbox in order; a failed send ends the writer (the transport's own drop
    /// event then tears the connection down).
    private nonisolated static func startWriter(_ outbox: AsyncStream<Data>, transport: any EngineTransport) {
        Task.detached {
            for await data in outbox {
                do {
                    try await transport.send(.binary(data))
                } catch {
                    Logger.engine.info("Engine send failed")
                    return
                }
            }
        }
    }

    private var compressionLimit: Int? {
        guard configuration.capabilities.contains(.deflate), case .connected(let info) = state,
              info.capabilities.contains(.deflate) else { return nil }
        return Int(min(info.maxFrameBytes, 1 << 20))
    }

    private func invalidCompression(_ generation: UInt64) {
        guard isCurrent(generation) else { return }
        Logger.engine.error("Invalid compressed KoeWire reply")
        end(with: .disconnected(.transport(.connectionLost(posixCode: nil, description: "Invalid compressed KoeWire reply"))))
    }

    // Compression consumes raw DEFLATE. Check the zlib wrapper and checksum separately.
    nonisolated static func inflateReply(_ data: Data, limit: Int) -> Data? {
        guard data.count > 11, data.count <= limit, data.first == 0xc1 else { return nil }
        let length = data.dropFirst().prefix(4).reduce(0) { ($0 << 8) | Int($1) }
        let header = data.dropFirst(5).prefix(2).reduce(0) { ($0 << 8) | Int($1) }
        guard length > 0, length <= limit, length <= 1 << 20,
              header >> 8 == 0x78, header & 32 == 0, header % 31 == 0 else { return nil }
        let checksum = data.suffix(4).reduce(UInt(0)) { ($0 << 8) | UInt($1) }
        var result = Data(count: length + 1)
        let valid = data.withUnsafeBytes { source in
            result.withUnsafeMutableBytes { destination in
                let input = source.bindMemory(to: UInt8.self).baseAddress!
                let output = destination.bindMemory(to: UInt8.self).baseAddress!
                var stream = compression_stream(dst_ptr: output, dst_size: 0, src_ptr: input, src_size: 0, state: nil)
                guard compression_stream_init(&stream, COMPRESSION_STREAM_DECODE, COMPRESSION_ZLIB) == COMPRESSION_STATUS_OK else { return false }
                defer { compression_stream_destroy(&stream) }
                stream.src_ptr = input + 7
                stream.src_size = data.count - 11
                stream.dst_ptr = output
                stream.dst_size = length + 1
                // Compression can consume all the input while still holding decoded bytes.
                while true {
                    let beforeInput = stream.src_size
                    let beforeOutput = stream.dst_size
                    let status = compression_stream_process(&stream, Int32(COMPRESSION_STREAM_FINALIZE.rawValue))
                    if status == COMPRESSION_STATUS_END {
                        return stream.src_size == 0 && stream.dst_size == 1
                            && adler32(1, output, UInt32(length)) == checksum
                    }
                    guard status == COMPRESSION_STATUS_OK, stream.dst_size > 0,
                          stream.src_size < beforeInput || stream.dst_size < beforeOutput else { return false }
                }
            }
        }
        guard valid else { return nil }
        result.removeLast()
        return result
    }

    /// Reads and decodes off the actor, then hands each frame over in order.
    private func startReader(_ transport: any EngineTransport, generation: UInt64) {
        Task.detached { [weak self] in
            for await event in transport.incoming {
                switch event {
                case .message(let message):
                    let decoded: Result<Frame, Error>
                    var bytes = message.data
                    if bytes.first == 0xc1 {
                        guard let limit = await self?.compressionLimit,
                              let plain = Self.inflateReply(bytes, limit: limit) else {
                            await self?.invalidCompression(generation)
                            return
                        }
                        bytes = plain
                    }
                    do { decoded = .success(try Frame.decode(bytes)) } catch { decoded = .failure(error) }
                    guard let client = self else { return }
                    await client.receive(decoded, generation: generation)
                case .dropped(let cause):
                    await self?.transportDropped(cause, generation: generation)
                }
            }
        }
    }

    /// Sends a frame in order with everything else, unless it is larger than the engine allows.
    private func enqueue(_ frame: Frame, generation: UInt64) -> Bool {
        guard let link, link.generation == generation else { return false }
        link.outbox.yield(frame.encode())
        return true
    }

    // MARK: Receiving

    private func receive(_ decoded: Result<Frame, Error>, generation: UInt64) async {
        guard isCurrent(generation) else { return }
        configuration.pulse?.beat()
        let frame: Frame
        switch decoded {
        case .success(let value): frame = value
        case .failure:
            Logger.engine.error("Unreadable engine frame")
            return
        }
        if frame.decodeError != nil {
            Logger.engine.error("Engine frame does not decode")
            return
        }

        switch frame.message {
        case .close(let close):
            Logger.engine.info("Engine closed the connection: \(EngineDialCoordinator.Failure.close(close.code).rawValue, privacy: .public)")
            end(with: .closed(code: close.code, message: close.message))
        case .authStatus(let authStatus):
            receiveAuthStatus(authStatus, generation: generation)
        case .welcome(let welcome):
            await receiveWelcome(welcome)
        case .rpcResult(let result):
            await settle(result)
        case .rpc(let rpc):
            receiveDeviceRPC(rpc, generation: generation)
        case .resyncComplete(let done):
            await receiveResyncComplete(done, generation: generation)
            guard isCurrent(generation) else { return }
            deliverStream(frame.message)
        default:
            if let seq = frame.seq {
                let replayed = state.info.map { seq <= UInt64(max(0, $0.lastSeq)) } ?? false
                let event = EngineEvent(seq: seq, message: frame.message, replayed: replayed)
                if resyncPending { resyncBuffer.append(event) } else { await deliverEvent(event) }
            } else {
                deliverStream(frame.message)
            }
        }
    }

    private func receiveAuthStatus(_ authStatus: AuthStatus, generation: UInt64) {
        guard link?.phase == .awaitingAuthStatus else {
            Logger.engine.error("Unexpected auth_status after the handshake began")
            return
        }
        guard authStatus.protocolVersion >= EngineProtocolRange.firstEngineLine else {
            Logger.engine.info("Host answered with protocol \(authStatus.protocolVersion): the Mac's old server, not an engine")
            end(with: .disconnected(.legacyHost))
            return
        }
        let engineRange = EngineProtocolRange(min: Int(authStatus.minProtocolVersion),
                                              max: Int(authStatus.protocolVersion))
        let clientRange = configuration.protocolRange
        guard clientRange.overlaps(engineRange) else {
            Logger.engine.info("Engine protocol \(engineRange.description, privacy: .public) does not overlap the client's \(clientRange.description, privacy: .public)")
            end(with: .incompatible(EngineProtocolMismatch(client: clientRange, engine: engineRange,
                                                           engineAppVersion: authStatus.appVersion)))
            return
        }
        link?.authStatus = authStatus
        link?.phase = .awaitingWelcome
        _ = enqueue(Frame(hello), generation: generation)
    }

    private var hello: Hello {
        Hello(protocolVersion: Int64(configuration.protocolRange.max),
              minProtocolVersion: Int64(configuration.protocolRange.min),
              client: configuration.client, capabilities: configuration.capabilities,
              deviceCapabilities: configuration.deviceCapabilities, watch: chatWatch)
    }

    private func receiveWelcome(_ welcome: Welcome) async {
        guard link?.phase == .awaitingWelcome, let authStatus = link?.authStatus else {
            Logger.engine.error("Unexpected welcome outside the handshake")
            return
        }
        link?.opened = .now
        if let link {
            let dial = link.transport as? EngineDialTransport
            configuration.trace?.record(link.request, route: dial?.traceRoute ?? .direct, elapsed: link.started.duration(to: .now))
        }
        link?.phase = .done
        link?.handshakeTimer?.cancel()
        link?.handshakeTimer = nil
        let info = EngineConnectionInfo(authStatus: authStatus, welcome: welcome)
        backoff = .init()

        // A new engine run (or the first welcome): `seq` starts again, and this connection
        // gets live only the events after `welcome.last_seq` (the engine sets it and starts
        // sending in one step). The same run after a reconnection: ask for what was missed.
        var reload: EngineReloadReason?
        if !hasWelcomed || welcome.bootID != appliedBootID {
            if hasWelcomed { reload = .newBoot }
            appliedBootID = welcome.bootID
            lastAppliedSeq = UInt64(max(0, welcome.lastSeq))
        } else if welcome.authenticated, let generation = link?.generation {
            resyncPending = true
            resyncBuffer = []
            _ = enqueue(Frame(Resync(lastSeq: Int64(lastAppliedSeq), bootID: appliedBootID)), generation: generation)
            Logger.engine.info("Engine resync from seq \(self.lastAppliedSeq)")
        }
        hasWelcomed = true
        if let link { self.link?.keepAlive = startKeepAlive(link.transport, generation: link.generation) }

        state = welcome.authenticated ? .connected(info) : .unauthenticated(info)
        if settings.enabled, info.authenticated, let generation = link?.generation {
            await settings.connected(self, generation: generation, id: info.engineID)
            guard isCurrent(generation) else { return }
        }
        if !resyncPending { fetchRoutes() }
        emitLifecycle(.connected(info))
        if let reload {
            Logger.engine.info("Engine restarted (new boot_id): consumers reload")
            emitLifecycle(.reloadNeeded(reload))
        }
        resumeHandshakeWaiters()
    }

    /// The end of a resync: the events held meanwhile go out in `seq` order (repeats
    /// dropped), and a gap tells consumers to reload (README «Resync»).
    private func receiveResyncComplete(_ done: ResyncComplete, generation: UInt64) async {
        Logger.engine.info("Engine resync complete: replayed \(done.replayed), gap \(done.gap)")
        if resyncPending {
            resyncPending = false
            let held = resyncBuffer.sorted { $0.seq < $1.seq }
            resyncBuffer = []
            for event in held {
                await deliverEvent(event)
                guard isCurrent(generation) else { return }
            }
            fetchRoutes()
        }
        if done.gap { emitLifecycle(.reloadNeeded(.gap)) }
    }

    // MARK: Paired routes

    private var isAuthenticated: Bool { state.info?.authenticated == true }

    func changeSettings(_ edit: EngineConnectionSettings.Edit, generation: UInt64) async throws {
        guard isCurrent(generation), settings.enabled, !resyncPending, isAuthenticated else {
            throw EngineRPCError.notConnected
        }
        switch edit {
        case .direct(let enabled):
            _ = try await call(RPCMethods.LocalNetworkSet.self, .init(enabled: enabled))
        case .additional(let address):
            _ = try await call(RPCMethods.LocalNetworkSet.self, .init(additionalAddress: address))
        case .remote(let enabled):
            _ = try await call(RPCMethods.RemoteSet.self, .init(enabled: enabled))
        case .relay(let relay):
            _ = try await call(RPCMethods.RemoteSet.self, .init(relay: relay), timeout: .seconds(30))
        case .rotate:
            _ = try await call(RPCMethods.RemoteRotate.self, .init(), timeout: .seconds(30))
        }
    }

    func refreshSettings(_ generation: UInt64) {
        guard isCurrent(generation), !resyncPending else { return }
        fetchRoutes()
    }

    private func fetchRoutes() {
        refreshRemoteAccess()
        guard let generation = link?.generation, isAuthenticated,
              settings.enabled || configuration.learnAddresses != nil else { return }
        Task {
            guard isCurrent(generation) else { return }
            let revision = link?.directThrough
            do {
                _ = try await call(RPCMethods.LocalNetworkStatus.self, .init())
            } catch {
                if isCurrent(generation), link?.directThrough == revision {
                    await settings.readFailed(.direct, generation: generation)
                }
            }
        }
    }

    /// Consume both events and replies on the frame reader. Await the registry
    /// before the next frame (possibly close), including before resuming a setter.
    private func learn(_ status: LocalNetworkStatus?, number: UInt64? = nil) async {
        guard isAuthenticated, let status, let generation = link?.generation,
              let id = state.info?.engineID, let active = link?.active else { return }
        guard status.addresses.map(EngineRoutes.valid) ?? true else {
            await settings.readFailed(.direct, generation: generation)
            return
        }
        link?.directThrough = number ?? nextCallNumber
        let save = configuration.learnAddresses
        await MainActor.run {
            guard active.withLock({ $0 }) else { return }
            settings.confirm(status, generation: generation)
            if let rows = status.addresses { save?(id, rows) }
        }
    }

    func refreshRemoteAccess() {
        guard isAuthenticated, !resyncPending, let generation = link?.generation,
              settings.enabled || configuration.nodeKey != nil else { return }
        Task {
            guard isCurrent(generation) else { return }
            let revision = link?.statusThrough
            do {
                _ = try await call(RPCMethods.RemoteStatus.self, .init())
            } catch {
                if isCurrent(generation), link?.statusThrough == revision {
                    await settings.readFailed(.remote, generation: generation)
                }
            }
        }
    }

    private func registerTunnel() {
        guard let key = configuration.nodeKey, let id = state.info?.engineID,
              let generation = link?.generation, let revision = link?.remoteThrough,
              let active = link?.active else { return }
        Task {
            let nodeKey = await MainActor.run { active.withLock({ $0 }) ? key(id) : nil }
            guard let nodeKey, isCurrent(generation), link?.remoteThrough == revision else { return }
            _ = try? await call(RPCMethods.RemoteTailcat.self, .init(nodeKey: nodeKey))
        }
    }

    private func saveTunnel(_ address: String?) async {
        guard let save = configuration.learnTunnel, let id = state.info?.engineID,
              let active = link?.active, address.map(TailcatAddressText.isValid) ?? true else { return }
        await MainActor.run {
            if active.withLock({ $0 }) { save(id, address) }
        }
    }

    // A clean shutdown also reports off while the relay remains configured.
    private func tunnelRemoved(enabled: Bool, relay: Relay?) -> Bool {
        !enabled || relay?.kind == RelayKind.none
    }

    private func remoteState(_ state: RemoteState, enabled: Bool, relay: Relay?, through number: UInt64) async {
        guard isAuthenticated, configuration.learnTunnel != nil else { return }
        link?.remoteThrough = number
        // A starting event can precede the reply containing the replacement.
        if state != .starting { link?.replacementThrough = number }
        if tunnelRemoved(enabled: enabled, relay: relay) {
            await saveTunnel(nil)
        } else if state == .running || !enabled {
            registerTunnel()
        }
    }

    private func learnTunnel(_ result: RPCResult, for call: PendingCall) async {
        guard isAuthenticated, let link else { return }
        switch call.method {
        case RPCMethods.RemoteSet.name, RPCMethods.RemoteRotate.name:
            let status = call.method == RPCMethods.RemoteSet.name
                ? try? result.result(RPCMethods.RemoteSet.self).status
                : try? result.result(RPCMethods.RemoteRotate.self).status
            guard let status else { return }
            if call.number > link.statusThrough {
                self.link?.statusThrough = call.number
                await settings.confirm(status, generation: link.generation)
            }
            guard isCurrent(link.generation), configuration.learnTunnel != nil,
                  call.number > link.replacementThrough else { return }
            self.link?.replacementThrough = call.number
            self.link?.remoteThrough = nextCallNumber
            if tunnelRemoved(enabled: status.enabled, relay: status.relay) {
                await saveTunnel(nil)
                return
            }
            if let address = status.address, status.state == .starting || status.state == .running {
                await saveTunnel(address)
            }
            if status.state == .running, isCurrent(link.generation) { registerTunnel() }
        case RPCMethods.RemoteStatus.name:
            guard call.number > link.statusThrough,
                  let status = try? result.result(RPCMethods.RemoteStatus.self).status else { return }
            self.link?.statusThrough = call.number
            await settings.confirm(status, generation: link.generation)
            guard isCurrent(link.generation), call.number > link.remoteThrough else { return }
            await remoteState(status.state, enabled: status.enabled, relay: status.relay, through: call.number)
        case RPCMethods.RemoteTailcat.name:
            guard call.number > link.remoteThrough,
                  let address = (try? result.result(RPCMethods.RemoteTailcat.self))?.address else { return }
            self.link?.remoteThrough = call.number
            self.link?.replacementThrough = call.number
            await saveTunnel(address)
        default: break
        }
    }

    // MARK: Keep-alive

    /// Pings every `pingInterval`; while awaiting a pong only sustained silence ends the connection. A
    /// ping that throws means the transport dropped, which its own drop event reports.
    private func startKeepAlive(_ transport: any EngineTransport, generation: UInt64) -> Task<Void, Never> {
        let interval = configuration.timing.pingInterval
        let timeout = configuration.timing.pingTimeout
        let pulse = configuration.pulse
        let refreshPath = configuration.refreshPath
        return Task { [weak self] in
            while true {
                try? await Task.sleep(for: interval)
                guard !Task.isCancelled else { return }
                let deadline = Task { [weak self] in
                    let clock = ContinuousClock()
                    var due = clock.now + timeout
                    while true {
                        try? await clock.sleep(until: due)
                        guard !Task.isCancelled else { return }
                        // A sleep that woke late (a stalled thread pool, the Mac asleep) says
                        // nothing about the pong: its continuation waited for the same pool.
                        // The pong gets a fresh timeout instead of the connection being
                        // dropped for the stall.
                        let now = clock.now
                        if now - due >= timeout * 0.5 {
                            due = now + timeout
                            continue
                        }
                        // A pong can wait behind a large frame. Count even an incomplete
                        // read, but give a silent peer only the balance of its deadline.
                        guard let last = transport.lastReceived, last + timeout > now else { break }
                        due = last + timeout
                    }
                    await self?.keepAliveTimedOut(generation)
                }
                do {
                    try await transport.ping()
                } catch {
                    deadline.cancel()
                    return
                }
                deadline.cancel()
                pulse?.beat()
                refreshPath?()
            }
        }
    }

    private func keepAliveTimedOut(_ generation: UInt64) {
        guard isCurrent(generation), link?.phase == .done else { return }
        Logger.engine.info("Engine keep-alive: no inbound traffic while waiting for pong, the connection is lost")
        end(with: .disconnected(.keepAliveTimedOut))
    }

    private func handshakeTimedOut(_ generation: UInt64) {
        guard isCurrent(generation), link?.phase != .done else { return }
        Logger.engine.info("Engine handshake timed out")
        end(with: .disconnected(.handshakeTimedOut))
    }

    private func transportDropped(_ cause: EngineTransportDropCause, generation: UInt64) {
        guard isCurrent(generation) else { return }
        let handshaking = link?.phase != .done
        Logger.engine.info("Engine connection dropped")
        end(with: .disconnected(handshaking ? .droppedDuringHandshake(cause) : .connectionLost(cause)),
            transportAlreadyDropped: true)
    }

    /// Tears the current connection down: in-flight calls fail with `connectionLost` (never
    /// resent), the transport closes, anyone waiting on the handshake gets `newState`, and a
    /// reconnection is scheduled when `newState` calls for one.
    private func end(with newState: EngineConnectionState, transportAlreadyDropped: Bool = false,
                     cause: EngineConnectionTrace.Cause? = nil) {
        let retry = wantsConnection && configuration.automaticRetry && newState.reconnects && configuration.hasRoute()
        let dial = link?.transport as? EngineDialTransport
        if let link {
            let reason = cause ?? (newState == .disconnected(.handshakeTimedOut) ? dial?.timeoutCause : nil)
            configuration.trace?.record(link.request, route: dial?.traceRoute ?? .direct,
                                        elapsed: (link.opened ?? link.started).duration(to: .now), cause: reason ?? .from(newState))
            link.handshakeTimer?.cancel()
            link.keepAlive?.cancel()
            link.outbox.finish()
            if let dial {
                if !retry { dial.close() }
            } else if !transportAlreadyDropped { link.transport.close() }
        }
        if settings.enabled, let generation = link?.generation {
            Task { [settings] in await settings.disconnected(generation) }
        }
        link?.active.withLock { $0 = false }
        link = nil
        resyncPending = false
        resyncBuffer = []
        let wasUp = state.info != nil
        state = newState
        if wantsConnection && !retry && newState.reconnects {
            configuration.observeConnection?(nil, nil)
        }
        failPendingCalls(with: .connectionLost)
        if wasUp { emitLifecycle(.disconnected(newState)) }
        resumeHandshakeWaiters()
        if retry { scheduleReconnect(dial) }
    }

    private func resumeHandshakeWaiters() {
        let waiters = handshakeWaiters
        handshakeWaiters = []
        for waiter in waiters { waiter.resume(returning: state) }
    }

    // MARK: rpc

    /// Calls `method` and returns its typed result. Throws `EngineRPCError`.
    /// Not resent if the connection drops: the caller decides whether to try again.
    func call<M: RPCMethod>(_ method: M.Type, _ params: M.Params,
                            timeout: Duration? = nil) async throws -> M.Result
    where M.Params: Sendable, M.Result: Sendable {
        try await ask(method, params, timeout: timeout).result
    }

    /// Chooses which chats arrive (`chat.watch`) and remembers them: the next connection's `hello`
    /// says them, so its resync replays no other.
    func watchChats(_ watch: ChatWatch) async throws {
        chatWatch = watch
        _ = try await call(RPCMethods.ChatWatch.self, .init(sessionIDs: watch.sessionIDs, all: watch.all))
    }

    /// `call`, for what the engine's events keep up to date afterwards.
    func ask<M: RPCMethod>(_ method: M.Type, _ params: M.Params,
                           timeout: Duration? = nil) async throws -> EngineAnswer<M.Result>
    where M.Params: Sendable, M.Result: Sendable {
        let answer = try await send(M.name, params: params.toValue().mapValue ?? [:], timeout: timeout)
        do {
            return EngineAnswer(result: try answer.result(M.self), asOfSeq: UInt64(max(0, answer.asOfSeq ?? 0)))
        } catch let error as RPCError {
            throw EngineRPCError.engine(error)
        } catch {
            throw EngineRPCError.invalidResult(String(describing: error))
        }
    }

    private func send(_ method: String, params: [String: KoeValue], timeout: Duration?) async throws -> RPCResult {
        guard let link, let info = state.info else { throw EngineRPCError.notConnected }
        if !info.authenticated && !Self.methodsAllowedBeforeAuthentication.contains(method) {
            throw EngineRPCError.notAuthenticated
        }
        nextCallNumber += 1
        let id = "c\(nextCallNumber)"
        let frame = Frame(RPC(id: id, method: method, params: params))
        let data = frame.encode()
        if Int64(data.count) > info.maxFrameBytes {
            throw EngineRPCError.frameTooLarge(bytes: data.count, maxBytes: Int(info.maxFrameBytes))
        }
        let timeout = timeout ?? configuration.timing.rpcTimeout
        return try await withCheckedThrowingContinuation { continuation in
            let timer = Task { [weak self] in
                try? await Task.sleep(for: timeout)
                guard !Task.isCancelled else { return }
                await self?.fail(id, with: .timedOut)
            }
            pending[id] = PendingCall(number: nextCallNumber, method: method, params: params,
                                      continuation: continuation, timer: timer)
            link.outbox.yield(data)
        }
    }

    private func settle(_ result: RPCResult) async {
        guard let call = pending.removeValue(forKey: result.id) else {
            Logger.engine.info("Dropping rpc_result for unknown or expired call \(result.id, privacy: .public)")
            return
        }
        call.timer.cancel()
        if let rpcObserver {
            let outcome: EngineRPCRecord.Outcome = result.error.map { .failure(.engine($0)) } ?? .result(result.result ?? [:])
            rpcObserver(EngineRPCRecord(id: result.id, method: call.method, params: call.params, outcome: outcome))
        }
        if let link, call.number > link.directThrough {
            switch call.method {
            case RPCMethods.LocalNetworkStatus.name:
                await learn(try? result.result(RPCMethods.LocalNetworkStatus.self).status, number: call.number)
            case RPCMethods.LocalNetworkSet.name:
                await learn(try? result.result(RPCMethods.LocalNetworkSet.self).status, number: call.number)
            default: break
            }
        }
        if call.method.hasPrefix("remote.") { await learnTunnel(result, for: call) }
        call.continuation.resume(returning: result)
    }

    private func fail(_ id: String, with error: EngineRPCError) {
        guard let call = pending.removeValue(forKey: id) else { return }
        call.timer.cancel()
        rpcObserver?(EngineRPCRecord(id: id, method: call.method, params: call.params, outcome: .failure(error)))
        call.continuation.resume(throwing: error)
    }

    private func failPendingCalls(with error: EngineRPCError) {
        for id in pending.keys.sorted() { fail(id, with: error) }
    }

    // MARK: Device rpc

    /// Answers the engine's calls of `method` (device rpc). The handler gets the typed
    /// params and returns the result, or throws an `RPCError` that is sent as is (any other
    /// error becomes `internal`). Replaces an earlier handler of the same method.
    func handle<M: RPCMethod>(_ method: M.Type,
                              _ handler: @escaping @Sendable (M.Params) async throws -> M.Result)
    where M.Params: Sendable, M.Result: Sendable {
        deviceHandlers[M.name] = { rpc in
            let params: M.Params
            do {
                params = try rpc.params(M.self)
            } catch {
                return (.failure(id: rpc.id, code: .invalidParams, message: String(describing: error)), .invalidParams)
            }
            do {
                let result = try await handler(params)
                return (RPCResult(id: rpc.id, M.self, result: result), nil)
            } catch let error as RPCError {
                return (RPCResult(id: rpc.id, error: error), nil)
            } catch {
                return (.failure(id: rpc.id, code: .internal, message: String(describing: error)), nil)
            }
        }
    }

    /// Sets (or clears, with nil) the observer of the device rpcs refused before a handler ran.
    func observeDeviceRPCRefusals(_ observer: DeviceRPCRefusalObserver?) {
        deviceRPCRefusalObserver = observer
    }

    private func receiveDeviceRPC(_ rpc: RPC, generation: UInt64) {
        let observer = deviceRPCRefusalObserver
        guard let handler = deviceHandlers[rpc.method] else {
            let result = RPCResult.failure(id: rpc.id, code: .unknownMethod, message: "no handler for \(rpc.method)")
            guard let observer else {
                reply(result, generation: generation)
                return
            }
            // The observer hears of the call before the engine gets its answer.
            let method = rpc.method
            Task.detached { [weak self] in
                await observer(method, .unknownMethod)
                await self?.reply(result, generation: generation)
            }
            return
        }
        Task.detached { [weak self] in
            let (result, refused) = await handler(rpc)
            if let refused, let observer { await observer(rpc.method, refused) }
            await self?.reply(result, generation: generation)
        }
    }

    /// Sends one `rpc_result`, on the connection the call came on; a result larger than the
    /// engine allows becomes an `internal` error so the engine still gets its answer.
    private func reply(_ result: RPCResult, generation: UInt64) {
        guard isCurrent(generation) else {
            Logger.engine.info("Device rpc \(result.id, privacy: .public) answered after its connection ended")
            return
        }
        var frame = Frame(result)
        if let max = state.info?.maxFrameBytes, Int64(frame.encode().count) > max {
            frame = Frame(RPCResult.failure(id: result.id, code: .internal, message: "result larger than max_frame_bytes"))
        }
        _ = enqueue(frame, generation: generation)
    }

    // MARK: Events and streams

    /// The engine's events of `types` (every event with nil), in order, from now on. Repeats
    /// (a `seq` already delivered in this engine run) are dropped; a jump in `seq` is not a
    /// loss (the engine sends each connection only what it watches). The stream lives across
    /// reconnections, until the consumer stops iterating or the client goes away.
    func events(_ types: Set<KoeWire.MessageType>? = nil) -> AsyncStream<EngineEvent> {
        subscribeEvents(types).stream
    }

    private func subscribeEvents(_ types: Set<KoeWire.MessageType>?) -> (stream: AsyncStream<EngineEvent>, id: UUID) {
        let (stream, continuation) = AsyncStream.makeStream(of: EngineEvent.self, bufferingPolicy: .unbounded)
        let id = UUID()
        eventSubscribers[id] = EventSubscriber(types: types, continuation: continuation)
        continuation.onTermination = { [weak self] _ in
            Task { await self?.removeEventSubscriber(id) }
        }
        return (stream, id)
    }

    private func removeEventSubscriber(_ id: UUID) {
        eventSubscribers.removeValue(forKey: id)?.continuation.finish()
    }

    private func deliverEvent(_ event: EngineEvent) async {
        guard event.seq > lastAppliedSeq else {
            Logger.engine.debug("Dropping repeated engine event \(event.type.rawValue, privacy: .public) seq \(event.seq)")
            return
        }
        lastAppliedSeq = event.seq
        // Events up to welcome.last_seq are history. They still go to the
        // subscribers, but must not replace routes or suppress the fresh
        // snapshot requested at resync completion (especially after a gap).
        if state.info != nil, !event.replayed, let generation = link?.generation {
            switch event.message {
            case .remoteChanged(let change):
                if isAuthenticated {
                    link?.statusThrough = nextCallNumber
                    let status = RemoteStatus(enabled: change.enabled, state: change.state, reason: change.reason,
                                              forwardNodeKey: "", relay: change.relay, relayFixed: change.relayFixed)
                    await settings.confirm(status, generation: generation)
                    guard isCurrent(generation) else { return }
                }
                await remoteState(change.state, enabled: change.enabled, relay: change.relay, through: nextCallNumber)
            case .localNetworkChanged(let change):
                await learn(change.status)
            default: break
            }
            guard isCurrent(generation) else { return }
        }
        for subscriber in eventSubscribers.values where subscriber.types?.contains(event.type) ?? true {
            subscriber.continuation.yield(event)
        }
    }

    /// The engine's stream frames of `types` (`terminal.out`, `terminal.closed`,
    /// `terminal.driver`, `voice.handoff`…): no `seq`, never replayed after a reconnection.
    func streams(_ types: Set<KoeWire.MessageType>) -> AsyncStream<Message> {
        let (stream, continuation) = AsyncStream.makeStream(of: Message.self, bufferingPolicy: .unbounded)
        let id = UUID()
        streamSubscribers[id] = StreamSubscriber(types: types, continuation: continuation)
        continuation.onTermination = { [weak self] _ in
            Task { await self?.removeStreamSubscriber(id) }
        }
        return stream
    }

    private func removeStreamSubscriber(_ id: UUID) {
        streamSubscribers[id] = nil
    }

    /// Sends a client stream frame (`terminal.in`, `voice.handoff`…): no answer and no `seq`,
    /// in order with everything else; lost if the connection drops before it goes out.
    func sendStream<M: KoeMessage>(_ message: M) throws {
        guard let link, let info = state.info else { throw EngineRPCError.notConnected }
        guard info.authenticated else { throw EngineRPCError.notAuthenticated }
        let data = Frame(message).encode()
        if Int64(data.count) > info.maxFrameBytes {
            throw EngineRPCError.frameTooLarge(bytes: data.count, maxBytes: Int(info.maxFrameBytes))
        }
        link.outbox.yield(data)
    }

    private func deliverStream(_ message: Message) {
        var delivered = false
        for subscriber in streamSubscribers.values where subscriber.types.contains(message.type) {
            subscriber.continuation.yield(message)
            delivered = true
        }
        if !delivered, case .unknown = message.type {
            Logger.engine.info("Ignoring engine frame of unknown type \(message.type.rawValue, privacy: .public)")
        }
    }

    // MARK: Lifecycle

    /// Connections, reloads and disconnections, from now on; starts with `.connected` when the
    /// connection is already up.
    func lifecycle() -> AsyncStream<EngineLifecycleEvent> {
        let (stream, continuation) = AsyncStream.makeStream(of: EngineLifecycleEvent.self, bufferingPolicy: .unbounded)
        let id = UUID()
        lifecycleContinuations[id] = continuation
        if let info = state.info { continuation.yield(.connected(info)) }
        continuation.onTermination = { [weak self] _ in
            Task { await self?.removeLifecycleContinuation(id) }
        }
        return stream
    }

    private func removeLifecycleContinuation(_ id: UUID) {
        lifecycleContinuations[id] = nil
    }

    private func emitLifecycle(_ event: EngineLifecycleEvent) {
        for continuation in lifecycleContinuations.values { continuation.yield(event) }
    }

    // MARK: Load and follow

    /// Calls a list rpc and follows it: subscribes to the events of `types` before sending
    /// the call, so the events that arrive while it is in flight are kept, and hands back the
    /// result with the events whose `seq` is later than the one the list is current at.
    /// The one rule for every list a consumer mirrors (sessions, projects, tasks…).
    func loadAndFollow<M: RPCMethod>(_ method: M.Type, _ params: M.Params,
                                     events types: Set<KoeWire.MessageType>,
                                     timeout: Duration? = nil) async throws -> EngineSnapshot<M.Result>
    where M.Params: Sendable, M.Result: Sendable {
        let subscription = subscribeEvents(types)
        let answer: EngineAnswer<M.Result>
        do {
            answer = try await ask(method, params, timeout: timeout)
        } catch {
            removeEventSubscriber(subscription.id)
            throw error
        }
        let seq = answer.asOfSeq
        let all = subscription.stream
        let later = AsyncStream<EngineEvent>(bufferingPolicy: .unbounded) { continuation in
            let forward = Task.detached {
                for await event in all where event.seq > seq {
                    continuation.yield(event)
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in forward.cancel() }
        }
        return EngineSnapshot(result: answer.result, seq: seq, events: later)
    }

    // MARK: rpc observer

    /// Sets (or clears, with nil) the observer of this client's outgoing rpcs. Each
    /// call that reached the wire is reported once, when it settles; without an observer no
    /// record is built.
    func setRPCObserver(_ observer: EngineRPCObserver?) {
        rpcObserver = observer
    }
}
