// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Synchronization

// The public vocabulary of `EngineClient`: its configuration, the connection's state, the
// errors of a connection and of an rpc, and the record the rpc observer receives. Errors are
// typed cases, never user-facing text: whoever shows them localizes them.

/// A range of protocol lines, as `auth_status` and `hello` carry them. Not a `ClosedRange`:
/// an engine could send `min > max`, which must not crash the client.
nonisolated struct EngineProtocolRange: Sendable, Equatable, CustomStringConvertible {
    var min: Int
    var max: Int

    init(min: Int, max: Int) {
        self.min = min
        self.max = max
    }

    /// This client's own range, from the schema it was generated from.
    static let current = EngineProtocolRange(min: KoeWire.KoeProtocol.minVersion,
                                             max: KoeWire.KoeProtocol.version)

    /// The engine's first protocol line. An `auth_status` below it comes from the app's old
    /// server on the Mac (the old protocol), not from an engine.
    static let firstEngineLine = 4

    func overlaps(_ other: EngineProtocolRange) -> Bool {
        min <= max && other.min <= other.max && min <= other.max && other.min <= max
    }

    var description: String { "\(min)–\(max)" }
}

/// What `EngineClient` needs to open its connections.
nonisolated struct EngineClientConfiguration: Sendable {
    nonisolated struct Timing: Sendable, Equatable {
        /// How long an rpc waits for its `rpc_result` unless the call gives its own.
        var rpcTimeout: Duration = .seconds(30)
        /// From asking the transport to open until `welcome` (or giving up).
        var handshakeTimeout: Duration = .seconds(10)
        /// Keep-alive: a WebSocket ping this often, and how long the peer may stay silent after it.
        var pingInterval: Duration = .seconds(15)
        var pingTimeout: Duration = .seconds(10)
        /// Reconnection back-off: first wait, doubling up to the cap.
        var reconnectInitialDelay: Duration = .milliseconds(500)
        var reconnectMaxDelay: Duration = .seconds(10)

        init() {}

        /// The wait before reconnection attempt `attempt` (1 for the first after a drop).
        func reconnectDelay(attempt: Int) -> Duration {
            let doublings = Swift.max(0, Swift.min(attempt - 1, 30))
            let delay = reconnectInitialDelay * (1 << doublings)
            return Swift.min(delay, reconnectMaxDelay)
        }
    }

    var trace: EngineConnectionTrace?
    /// A fresh, unopened transport per connection attempt.
    var transportFactory: EngineTransportFactory
    var automaticRetry = true
    /// An owner can subscribe before the first attempt, including an attempt with no routes.
    var observeConnection: (@Sendable (EngineConnectionState?, (any EngineTransport)?) -> Void)?
    var refreshPath: (@Sendable () -> Void)?
    /// Installed only for a pinned remote connection, before any frames arrive.
    var learnAddresses: (@MainActor @Sendable (String, [DirectAddress]) -> Void)?
    var nodeKey: (@MainActor @Sendable (String) -> String?)?
    var learnTunnel: (@MainActor @Sendable (String, String?) -> Void)?
    /// A paired engine can withdraw every route while a session is still up.
    var hasRoute: @Sendable () -> Bool = { true }
    /// Sent in `hello`.
    var client: ClientInfo
    var capabilities: [Capability] = []
    var deviceCapabilities: [DeviceCapability] = []
    /// The protocol lines this client speaks; injectable so tests can make them not overlap.
    var protocolRange: EngineProtocolRange = .current
    var timing = Timing()
    /// Written on every inbound frame and connection change, for a watcher that cannot wait
    /// on this actor (the Mac's health monitor).
    var pulse: EngineClientPulse?

    init(transportFactory: @escaping EngineTransportFactory, client: ClientInfo,
         capabilities: [Capability] = [], deviceCapabilities: [DeviceCapability] = [],
         protocolRange: EngineProtocolRange = .current, timing: Timing = Timing(),
         pulse: EngineClientPulse? = nil) {
        self.transportFactory = transportFactory
        self.client = client
        self.capabilities = capabilities
        self.deviceCapabilities = deviceCapabilities
        self.protocolRange = protocolRange
        self.timing = timing
        self.pulse = pulse
    }
}

/// Whether a client is connected and when it last handled an inbound frame (an event, an
/// `rpc_result`, a pong…). An atomic, so it reads from any thread without waiting on the
/// client's actor, the cooperative pool or GCD, which may be what is stuck.
nonisolated final class EngineClientPulse: Sendable {
    /// The app's own client (`EngineService`).
    static let app = EngineClientPulse()

    /// `CLOCK_UPTIME_RAW` nanoseconds of the last inbound frame; 0 while not connected.
    private let lastInbound = Atomic<UInt64>(0)

    init() {}

    /// The uptime of the last inbound frame, or nil while the client is not connected.
    var lastInboundUptime: UInt64? {
        let value = lastInbound.load(ordering: .acquiring)
        return value == 0 ? nil : value
    }

    func connected() { lastInbound.store(Self.now(), ordering: .releasing) }

    func disconnected() { lastInbound.store(0, ordering: .releasing) }

    /// An inbound frame was handled; ignored while not connected.
    func beat() {
        let now = Self.now()
        var current = lastInbound.load(ordering: .relaxed)
        while current != 0 {
            let (exchanged, original) = lastInbound.compareExchange(
                expected: current, desired: now, ordering: .acquiringAndReleasing)
            if exchanged { return }
            current = original
        }
    }

    static func now() -> UInt64 { clock_gettime_nsec_np(CLOCK_UPTIME_RAW) }
}

/// What the handshake learnt about the engine and this connection.
nonisolated struct EngineConnectionInfo: Sendable, Equatable {
    let authStatus: AuthStatus
    let welcome: Welcome

    var authenticated: Bool { welcome.authenticated }
    /// The engine's version (`auth_status.app_version`).
    var engineAppVersion: String { authStatus.appVersion }
    var engine: EngineInfo { welcome.engine }
    var engineID: String { welcome.engine.engineID }
    var clientID: String { welcome.clientID }
    var bootID: String? { welcome.bootID }
    var lastSeq: Int64 { welcome.lastSeq }
    var maxFrameBytes: Int64 { welcome.maxFrameBytes }
    var capabilities: [Capability] { welcome.capabilities }
    /// This device as the engine names it where terminals are open (`welcome.terminal_device`);
    /// nil while not authenticated.
    var terminalDevice: String? { welcome.terminalDevice }
}

/// The engine speaks no protocol line this client speaks: the client sent no `hello`.
/// The two ranges and the engine's version let the app tell «updating the engine…» from
/// «update KoeCode…».
nonisolated struct EngineProtocolMismatch: Sendable, Equatable {
    let client: EngineProtocolRange
    let engine: EngineProtocolRange
    let engineAppVersion: String
}

/// Why a connection could not be set up or was lost.
nonisolated enum EngineConnectionError: Error, Sendable, Equatable {
    /// The transport could not open (nobody listening, socket path too long…).
    case transport(EngineTransportError)
    /// No `welcome` within `Timing.handshakeTimeout`: the network's, never a sign of the
    /// engine's version (only `legacyHost` and `EngineConnectionState.incompatible` are).
    case handshakeTimedOut
    /// The host answered with the `auth_status` of the Mac's old server (protocol below
    /// `EngineProtocolRange.firstEngineLine`): a Mac whose KoeCode predates the engine. Not
    /// `incompatible`: the client waits for an update.
    case legacyHost
    case notPaired
    /// The engine got no client certificate, so it cannot tell which device this is.
    case noCertificate
    /// The transport dropped before `welcome`.
    case droppedDuringHandshake(EngineTransportDropCause)
    /// An established connection dropped without a KoeWire `close`.
    case connectionLost(EngineTransportDropCause)
    /// No bytes or pong arrived for `Timing.pingTimeout` with a ping pending. The connection is taken
    /// for dead, as after the Mac wakes from sleep with a stale socket.
    case keepAliveTimedOut
}

/// The connection with one engine.
nonisolated enum EngineConnectionState: Sendable, Equatable {
    /// No connection: never connected, disconnected on request (`nil`), or failed.
    case disconnected(EngineConnectionError?)
    case connecting
    /// No common protocol line; the client did not say `hello`.
    case incompatible(EngineProtocolMismatch)
    /// `welcome.authenticated == false`: only `pairing.claim` and `engine.ping` may be called.
    case unauthenticated(EngineConnectionInfo)
    case connected(EngineConnectionInfo)
    /// The engine sent a KoeWire `close`.
    case closed(code: CloseCode, message: String)

    /// The handshake data while the connection is up (authenticated or not).
    var info: EngineConnectionInfo? {
        switch self {
        case .connected(let info), .unauthenticated(let info): return info
        default: return nil
        }
    }

    var isConnected: Bool {
        if case .connected = self { return true }
        return false
    }

    /// Retry ordinary failures and drops until explicitly disconnected or refused.
    var reconnects: Bool {
        switch self {
        case .disconnected(let error): return error != nil && !waitsForTheUser
        case .closed: return !waitsForTheUser
        case .incompatible, .connecting, .connected, .unauthenticated: return false
        }
    }

    /// An end that only the user can get past (a new version on one side, pairing again): the
    /// app's lifecycle does not try again by itself (`EngineClient.connectIfNeeded`).
    var waitsForTheUser: Bool {
        switch self {
        case .incompatible, .disconnected(.legacyHost), .disconnected(.notPaired), .disconnected(.noCertificate),
             .disconnected(.transport(.serverCertificateRejected)): return true
        case .closed(let code, _): return EngineDialCoordinator.Failure.close(code).terminal
        case .disconnected, .connecting, .connected, .unauthenticated: return false
        }
    }
}

/// Why an rpc failed.
nonisolated enum EngineRPCError: Error, Sendable, Equatable {
    /// The engine answered with an error (`code`, `message`, `detail`).
    case engine(RPCError)
    /// No `rpc_result` within the call's timeout; a late one is dropped.
    case timedOut
    /// The connection dropped while the call was in flight; it is never sent again.
    case connectionLost
    /// The connection is not authenticated and the method is neither `pairing.claim` nor
    /// `engine.ping`; nothing was sent.
    case notAuthenticated
    /// The encoded frame is larger than `welcome.max_frame_bytes`; nothing was sent and the
    /// connection stays up.
    case frameTooLarge(bytes: Int, maxBytes: Int)
    /// There is no connection (not connected yet, connecting, closed…); nothing was sent.
    case notConnected
    /// The `rpc_result` came but its result does not read as the method's result type.
    case invalidResult(String)
}

/// One outgoing rpc, as the rpc observer sees it once it is settled.
nonisolated struct EngineRPCRecord: Sendable, Equatable {
    nonisolated enum Outcome: Sendable, Equatable {
        /// The engine's result map, as received.
        case result([String: KoeValue])
        case failure(EngineRPCError)
    }

    let id: String
    let method: String
    /// The params exactly as encoded in the `rpc` frame.
    let params: [String: KoeValue]
    let outcome: Outcome
}

/// Receives every rpc a connection sent, when it settles. Called off the main thread.
typealias EngineRPCObserver = @Sendable (EngineRPCRecord) -> Void

/// An engine event (a frame with `seq`), as `EngineClient.events` delivers it: already
/// checked against the last `seq` applied of the same engine run.
nonisolated struct EngineEvent: Sendable, Equatable {
    struct ChatUpdate: Sendable {
        let item: ChatItem
        let replayed: Bool
    }

    var chatUpdate: ChatUpdate? {
        guard case .chatUpsert(let upsert) = message else { return nil }
        return ChatUpdate(item: upsert.item, replayed: replayed)
    }

    let seq: UInt64
    let message: Message
    /// The engine had already emitted this event at welcome.last_seq.
    var replayed = false

    var type: KoeWire.MessageType { message.type }
}

/// What happened to the connection, for consumers that keep data of their own.
nonisolated enum EngineLifecycleEvent: Sendable, Equatable {
    /// `welcome` arrived (authenticated or not).
    case connected(EngineConnectionInfo)
    /// The events since the last one applied cannot be replayed: reload what you hold.
    case reloadNeeded(EngineReloadReason)
    /// The connection ended; the state says how.
    case disconnected(EngineConnectionState)
}

nonisolated enum EngineReloadReason: Sendable, Equatable {
    /// `resync_complete.gap == true`.
    case gap
    /// The engine restarted (another `boot_id`): `seq` started again.
    case newBoot
}

/// What the engine answered, and the `seq` of its last event when it began the call:
/// later events are not in it.
nonisolated struct EngineAnswer<Result: Sendable>: Sendable {
    let result: Result
    let asOfSeq: UInt64
}

/// A list loaded with `EngineClient.loadAndFollow`: the result, the `seq` it is current at,
/// and the events of the asked types with a later `seq`, from right before the rpc was sent
/// on (those that came while it was in flight included), in order, without gaps or repeats.
nonisolated struct EngineSnapshot<Result: Sendable>: Sendable {
    let result: Result
    let seq: UInt64
    let events: AsyncStream<EngineEvent>
}
