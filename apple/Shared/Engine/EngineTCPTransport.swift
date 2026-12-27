// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import Security
import os

/// One address of a host's engine on the network.
nonisolated struct EngineTCPEndpoint: Sendable, Codable, Equatable, CustomStringConvertible {
    var host: String
    var port: UInt16

    init(host: String, port: UInt16) {
        self.host = host
        self.port = port
    }

    var description: String { "\(host):\(port)" }

    /// Whether `host` is a Tailscale address: a MagicDNS name (`*.ts.net`, with or without the
    /// final dot), an IPv4 address in 100.64.0.0/10 or an IPv6 one in fd7a:115c:a1e0::/48.
    static func isTailscaleHost(_ host: String) -> Bool {
        let name = host.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: ".[]"))
        if name.hasSuffix(".ts.net") { return true }
        let octets = name.split(separator: ".", omittingEmptySubsequences: false).map { UInt8($0) }
        if octets.count == 4, octets.allSatisfy({ $0 != nil }), octets[0] == 100,
           let second = octets[1], (64...127).contains(second) { return true }
        return name.hasPrefix("fd7a:115c:a1e0:")
    }

    /// `wss://host:port/` (an IPv6 literal in brackets); the engine serves KoeWire at `/`.
    var webSocketURL: URL? {
        guard port != 0 else { return nil }
        var components = URLComponents()
        components.scheme = "wss"
        components.host = host.contains(":") && !host.hasPrefix("[") ? "[\(host)]" : host
        components.port = Int(port)
        components.path = "/"
        return components.url
    }

}

/// The client's TLS identity: its device certificate and private key. Wrapped because
/// `SecIdentity` is not `Sendable`; it is immutable and thread-safe.
nonisolated struct EngineDeviceIdentity: @unchecked Sendable {
    let secIdentity: SecIdentity

    init(_ secIdentity: SecIdentity) {
        self.secIdentity = secIdentity
    }

    /// The certificate's DER, as `pairing.claim` pairs it.
    var certificateDER: Data? {
        var certificate: SecCertificate?
        guard SecIdentityCopyCertificate(secIdentity, &certificate) == errSecSuccess,
              let certificate else { return nil }
        return WebSocketTLSHelper.getCertificateData(certificate)
    }
}

/// How the client judges the engine's certificate.
nonisolated enum EngineServerTrust: Sendable, Equatable {
    /// The SPKI of the stored DER certificate returned by pairing.claim.
    case pinned(Data)
    /// The link supplies the expected SPKI before the first handshake.
    case fingerprint(String)
    /// PIN only: any certificate, whose DER the transport keeps for whoever pairs to compare
    /// with `engine_certificate`. The engine admits such a connection unauthenticated.
    case pairing
}

/// One WebSocket to one engine endpoint, direct or through a loopback bridge.
/// TLS verification and connection state transitions run on the core's serial queue.
nonisolated final class EngineTCPTransport: EngineTransport, @unchecked Sendable {
    /// Largest incoming message; the engine sends none above `max_frame_bytes` (1 MiB).
    static let maxIncomingMessageBytes = 16 * 1024 * 1024

    nonisolated struct Timing: Sendable, Equatable {
        var attemptTimeout: Duration = .seconds(15)

        init() {}
    }

    let endpoint: EngineTCPEndpoint
    let trust: EngineServerTrust
    let timing: Timing
    var lastReceived: ContinuousClock.Instant? { core.lastReceived }
    var incoming: AsyncStream<EngineTransportEvent> { core.incoming }

    private let identity: EngineDeviceIdentity
    private let core: EngineNWTransportCore
    private var queue: DispatchQueue { core.queue }
    private let lock = NSLock()

    // Under `lock`: read from any thread.
    private var _serverCertificateDER: Data?
    private var _directPath: EngineConnectionPath = .direct
    var directPath: EngineConnectionPath { lock.withLock { _directPath } }

    private func recordPath(_ path: NWPath?) {
        guard let path else { return }
        let peer: String
        if case .hostPort(let host, _) = path.remoteEndpoint {
            peer = String(describing: host).components(separatedBy: "%")[0]
        } else { peer = endpoint.host }
        let route = EngineConnectionPath.direct(host: peer, vpn: path.usesInterfaceType(.other),
                                                local: path.usesInterfaceType(.loopback) ||
                                                ((path.usesInterfaceType(.wifi) || path.usesInterfaceType(.wiredEthernet))
                                                 && Self.onSubnet(peer, path: path)))
        lock.withLock { _directPath = route }
    }

    /// A physical interface alone says nothing about whether the destination is local.
    private static func onSubnet(_ peer: String, path: NWPath) -> Bool {
        guard let address = IPv4Address(peer)?.rawValue ?? IPv6Address(peer)?.rawValue else { return false }
        var first: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&first) == 0, let first else { return false }
        defer { freeifaddrs(first) }
        for item in sequence(first: first, next: { $0.pointee.ifa_next }) {
            let row = item.pointee
            guard let ip = row.ifa_addr, let mask = row.ifa_netmask,
                  path.availableInterfaces.contains(where: { $0.name == String(cString: row.ifa_name) && path.usesInterfaceType($0.type) }),
                  Int32(ip.pointee.sa_family) == (address.count == 4 ? AF_INET : AF_INET6) else { continue }
            let offset = address.count == 4 ? MemoryLayout<sockaddr_in>.offset(of: \.sin_addr)! :
                MemoryLayout<sockaddr_in6>.offset(of: \.sin6_addr)!
            let local = UnsafeRawPointer(ip).advanced(by: offset)
            let bits = UnsafeRawPointer(mask).advanced(by: offset)
            if address.indices.allSatisfy({ index in
                let byte = local.load(fromByteOffset: index, as: UInt8.self)
                return (byte ^ address[index]) & bits.load(fromByteOffset: index, as: UInt8.self) == 0
            }) { return true }
        }
        return false
    }

    private var _connectedEndpoint: EngineTCPEndpoint?

    // Confined to `queue`.
    private var rejectedCertificate = false

    init(primary: EngineTCPEndpoint, identity: EngineDeviceIdentity, trust: EngineServerTrust,
         timing: Timing = Timing()) {
        self.endpoint = primary
        self.identity = identity
        self.trust = trust
        self.timing = timing
        core = EngineNWTransportCore(name: "TCP transport",
                                     queueLabel: DiagnosticNames.queueLabel("engine.tcp-transport")) { connection in
            WebSocketFrameHelper.sendClose(to: connection) { _ in connection.cancel() }
        }
    }

    /// A factory for the core: a new transport per connection attempt. `onCreate` lets the
    /// owner reach the transport the core is using (the server's DER while pairing, tests).
    static func factory(primary: EngineTCPEndpoint,
                        identity: EngineDeviceIdentity, trust: EngineServerTrust,
                        timing: Timing = Timing(),
                        onCreate: (@Sendable (EngineTCPTransport) -> Void)? = nil) -> EngineTransportFactory {
        return {
            let transport = EngineTCPTransport(primary: primary, identity: identity,
                                               trust: trust, timing: timing)
            onCreate?(transport)
            return transport
        }
    }

    /// The DER of the certificate the engine presented in the last TLS handshake (pinned or
    /// not). In pairing mode, what to compare with `pairing.claim`'s `engine_certificate`.
    var serverCertificateDER: Data? { lock.withLock { _serverCertificateDER } }

    /// The host this transport ended up connected to, once open.
    var connectedEndpoint: EngineTCPEndpoint? { lock.withLock { _connectedEndpoint } }

    // MARK: EngineTransport

    func open() async throws {
        try await core.open { self.start() }
    }

    func send(_ message: EngineTransportMessage) async throws {
        try await core.send { connection, done in
            switch message {
            case .binary(let data): WebSocketFrameHelper.sendBinary(data, to: connection, completion: done)
            case .text(let data): WebSocketFrameHelper.sendText(data, to: connection, completion: done)
            }
        }
    }

    func ping() async throws {
        // The core runs the first closure once, on its queue, and does not keep it: `self`
        // strongly there; the completion waits for the pong, so it holds `self` weakly.
        try await core.ping { [self] connection, id in
            WebSocketFrameHelper.sendPing(to: connection, queue: queue) { [weak self] error in
                // On `queue`.
                self?.core.settlePing(id, error: error)
            }
        }
    }

    func close() {
        core.close()
    }

    // MARK: Test hook

    /// Cuts the connection without a close frame, like a dropped link.
    func cutForTesting() {
        core.cut()
    }

    // MARK: Connection

    private func start() {
        dispatchPrecondition(condition: .onQueue(queue))
        core.schedule(after: timing.attemptTimeout) { [weak self] in
            guard let self, core.phase == .connecting else { return }
            Logger.engine.info("TCP transport: attempt watchdog fired")
            core.finish(.failed(.connectionFailed(posixCode: ETIMEDOUT, description: "attempt timed out")))
        }
        // Network's WebSocket builds its Upgrade from a URL: a host-and-port endpoint fails
        // with «unable to create url endpoint».
        guard let url = endpoint.webSocketURL else {
            return core.finish(.failed(.connectionFailed(posixCode: EINVAL, description: "bad address")))
        }
        let tls = makeTLSOptions()
        let ws = WebSocketFrameHelper.createOptions(autoReplyPing: true)
        ws.maximumMessageSize = Self.maxIncomingMessageBytes
        let parameters = Self.parameters(tls: tls, host: endpoint.host)
        parameters.defaultProtocolStack.applicationProtocols.insert(ws, at: 0)
        let connection = NWConnection(to: .url(url), using: parameters)
        core.connection = connection
        connection.stateUpdateHandler = { [weak self, weak connection] state in
            guard let self, let connection, core.connection === connection else { return }
            handle(state)
        }
        connection.pathUpdateHandler = { [weak self] path in self?.recordPath(path) }
        connection.start(queue: queue)
    }

    private func makeTLSOptions() -> NWProtocolTLS.Options {
        Self.tlsOptions(identity: identity, trust: trust, queue: queue) { [weak self] der, accepted in
            guard let self else { return }
            lock.withLock { self._serverCertificateDER = der }
            if !accepted {
                Logger.engine.error("TCP transport: the engine's certificate is not the pinned one")
                rejectedCertificate = true
            }
        }
    }

    /// The parameters of a connection to `host`, over TLS. On loopback the source address is asked
    /// for, with any port. Left to itself, Network.framework gives a connection to a port that was
    /// just the client's end of a closed one that connection's other end as its source: the same
    /// pair of ports, which the system refuses with `EADDRINUSE` until TIME_WAIT ends. The local
    /// bridge's port is new each time, so it can be one of those.
    static func parameters(tls: NWProtocolTLS.Options, host: String) -> NWParameters {
        let parameters = NWParameters(tls: tls)
        let host = LoopbackHost.bare(host)
        if IPv4Address(host)?.isLoopback == true {
            parameters.requiredLocalEndpoint = .hostPort(host: .ipv4(.loopback), port: .any)
        } else if IPv6Address(host)?.isLoopback == true {
            parameters.requiredLocalEndpoint = .hostPort(host: .ipv6(.loopback), port: .any)
        }
        return parameters
    }

    /// The TLS of every connection to the engine: this device's identity, ALPN `http/1.1`
    /// (the only one the engine offers, internal/transport/tls.go) and the check of the
    /// engine's certificate against `trust`. The one place that builds it, for the KoeWire and for
    /// the loopback tunnels (`EngineTunnelDialer`), so both present and demand the same.
    /// `observe` runs on `queue` with the certificate's DER and whether it was accepted, before
    /// the handshake goes on; a peer with no certificate is refused without it.
    static func tlsOptions(identity: EngineDeviceIdentity, trust: EngineServerTrust, queue: DispatchQueue,
                           observe: @escaping @Sendable (_ der: Data, _ accepted: Bool) -> Void) -> NWProtocolTLS.Options {
        let options = NWProtocolTLS.Options()
        // Every socket must verify its own leaf before client authentication or HTTP.
        let security = options.securityProtocolOptions
        sec_protocol_options_set_tls_resumption_enabled(security, false)
        sec_protocol_options_set_tls_tickets_enabled(security, false)
        sec_protocol_options_set_tls_false_start_enabled(security, false)
        WebSocketTLSHelper.setLocalIdentity(identity.secIdentity, on: options)
        sec_protocol_options_add_tls_application_protocol(options.securityProtocolOptions, "http/1.1")
        // Runs on `queue` and must complete synchronously.
        WebSocketTLSHelper.setVerifyBlock(on: options, queue: queue) { _, secTrust, complete in
            guard let certificate = WebSocketTLSHelper.extractPeerCertificate(from: secTrust) else {
                complete(false)
                return
            }
            let der = WebSocketTLSHelper.getCertificateData(certificate)
            let accepted: Bool
            switch trust {
            case .pairing: accepted = true
            case .fingerprint(let expected):
                accepted = PairingLink.spkiFingerprint(ofCertificateDER: der) == expected
            case .pinned(let pinned):
                let expected = PairingLink.spkiFingerprint(ofCertificateDER: pinned)
                accepted = expected != nil && PairingLink.spkiFingerprint(ofCertificateDER: der) == expected
            }
            observe(der, accepted)
            complete(accepted)
        }
        return options
    }

    private func handle(_ state: NWConnection.State) {
        dispatchPrecondition(condition: .onQueue(queue))
        switch state {
        case .ready:
            guard core.phase == .connecting else { return }
            lock.withLock { self._connectedEndpoint = self.endpoint }
            recordPath(core.connection?.currentPath)
            core.markOpen()
            core.receiveNextMessage()
        case .waiting(let error):
            // A waiting connection can park indefinitely. Cancellation completes
            // outstanding reads before Network delivers .cancelled.
            core.tcpFailure(error, rejectedCertificate: rejectedCertificate)
            if core.phase == .open { core.connection?.cancel() }
        case .failed(let error):
            core.tcpFailure(error, rejectedCertificate: rejectedCertificate)
        case .cancelled:
            core.finish(.failed(.connectionLost(posixCode: nil, description: "cancelled")), cancel: false)
        default:
            break
        }
    }
}

nonisolated extension EngineNWTransportCore {
    func tcpFailure(_ error: NWError, rejectedCertificate: Bool) {
        dispatchPrecondition(condition: .onQueue(queue))
        if phase == .open {
            // One receive is always outstanding. Its completion owns the last
            // message, even when Network reports the failure first.
            if pendingTCPFailure == nil { pendingTCPFailure = error }
        } else if rejectedCertificate {
            finish(.failed(.serverCertificateRejected))
        } else {
            finish(.failed(Self.failedToConnect(error)))
        }
    }

    fileprivate func receiveNextMessage() {
        connection?.receive(minimumIncompleteLength: 1, maximumLength: 64 * 1024) { [weak self] content, context, isComplete, error in
            self?.receiveMessage(content, context: context, isComplete: isComplete, error: error)
        }
    }

    func receiveMessage(_ content: Data?, context: NWConnection.ContentContext?, isComplete: Bool, error: NWError?) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard phase == .open else { return }
        let failure = pendingTCPFailure ?? error
        if let content, !content.isEmpty { noteBytes() }
        // Network delivers the message context on completion. A control
        // message can complete between two reads of the same data message.
        let opcode = WebSocketFrameHelper.getOpcode(from: context)
        if isComplete, opcode == .close {
            let code = WebSocketFrameHelper.closeCode(from: context)
            // Network answers the close itself; drop the socket once it is done.
            let connection = self.connection
            finish(.closedByPeer(code: code), cancel: false)
            connection?.cancel()
            return
        }
        // Network can deliver the final complete WebSocket message and
        // ENOTCONN together when a setting closes its own connection.
        if let error = failure, !isComplete || content == nil {
            finish(.failed(Self.lost(error)))
            return
        }
        if opcode != .ping, opcode != .pong, opcode != .close {
            if let content, !content.isEmpty {
                if partialMessage.isEmpty { partialMessage = content }
                else { partialMessage.append(content) }
            }
            if isComplete {
                switch opcode {
                case .binary: self.yield(.binary(partialMessage))
                case .text: self.yield(.text(partialMessage))
                default:
                    if content == nil, context == nil {
                        finish(.closedByPeer(code: nil))
                        return
                    }
                }
                partialMessage = Data()
            }
        }
        if let error = failure {
            finish(.failed(Self.lost(error)))
        } else {
            receiveNextMessage()
        }
    }
}
