// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Mac's local `CONNECT` proxy for the web pages of remote engines. WebKit never sends a loopback literal to a proxy, so a
// remote engine's `localhost:<port>` loads as `e-<engine_id>.localhost:<port>`, the engine's
// alias, and this proxy turns each `CONNECT` to that alias into a loopback tunnel through the
// engine's `EngineTunnelDialer`. It is a thin adapter on the dialer, as the iPhone's port mirror
// is: the engine alone decides which ports a tunnel may reach.

import Foundation
import Network
import os

/// What the proxy decides from a request's bytes alone. Pure, so the attacker cases are tested
/// without sockets; every decision is taken on the literal text, never on DNS.
nonisolated enum LoopbackProxyRules {
    /// The largest request head read, as the engine's own limit for its `CONNECT`.
    static let maximumHeadBytes = 4096

    /// The name a remote engine's loopback loads under on this Mac: one DNS label of 38
    /// characters for an `engine_id` (a UUID), in lower case as WebKit sends it.
    static func alias(engineID: String) -> String {
        "e-\(engineID.lowercased()).localhost"
    }

    /// A request the proxy may act on: `CONNECT host:port` in authority form.
    nonisolated struct Request: Equatable, Sendable {
        /// Lower case; an IPv6 address keeps its brackets, as it came.
        let host: String
        let port: UInt16
        /// From `Proxy-Authorization: Basic`, when present and well formed.
        let user: String?
        let password: String?
    }

    nonisolated enum Head: Equatable, Sendable {
        /// The head has not ended yet and is still within the limit.
        case incomplete
        /// Anything that is not a well formed `CONNECT` in authority form: refused with `400`.
        case invalid
        /// The head went past `maximumHeadBytes`.
        case tooLarge
        /// A request, and the bytes that came after its head.
        case request(Request, leftover: Data)
    }

    /// Reads a request head from the bytes received so far.
    static func parseHead(_ data: Data) -> Head {
        guard let end = data.range(of: Data("\r\n\r\n".utf8)) else {
            return data.count > maximumHeadBytes ? .tooLarge : .incomplete
        }
        guard end.upperBound - data.startIndex <= maximumHeadBytes else { return .tooLarge }
        guard let text = String(data: data[data.startIndex..<end.lowerBound], encoding: .utf8) else { return .invalid }
        let lines = text.components(separatedBy: "\r\n")
        let parts = lines[0].split(separator: " ", omittingEmptySubsequences: false)
        guard parts.count == 3, parts[0] == "CONNECT", parts[2] == "HTTP/1.1" || parts[2] == "HTTP/1.0",
              let (host, port) = authority(String(parts[1])) else { return .invalid }
        var user: String?, password: String?
        for line in lines.dropFirst() {
            guard let colon = line.firstIndex(of: ":") else { return .invalid }
            let name = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            guard name == "proxy-authorization" else { continue }
            let value = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            if let pair = basicCredentials(value) { (user, password) = pair }
        }
        return .request(Request(host: host, port: port, user: user, password: password),
                        leftover: Data(data[end.upperBound...]))
    }

    /// `host:port` with a port of 1…65535; a name or an IPv4 address of plain characters, or an
    /// IPv6 address in brackets. An IPv6 address without them, an empty host or a missing port
    /// is no authority.
    static func authority(_ text: String) -> (host: String, port: UInt16)? {
        guard let colon = text.lastIndex(of: ":") else { return nil }
        let host = String(text[..<colon]).lowercased()
        let portText = text[text.index(after: colon)...]
        guard !portText.isEmpty, portText.count <= 5, portText.allSatisfy(\.isASCIIDigit),
              let port = UInt16(portText), port != 0 else { return nil }
        if host.hasPrefix("[") {
            let inside = host.dropFirst().dropLast()
            guard host.hasSuffix("]"), !inside.isEmpty,
                  inside.allSatisfy({ $0.isHexDigit || $0 == ":" || $0 == "." }) else { return nil }
            return (host, port)
        }
        let allowed = Set("abcdefghijklmnopqrstuvwxyz0123456789.-_")
        guard !host.isEmpty, host.allSatisfy({ allowed.contains($0) }) else { return nil }
        return (host, port)
    }

    /// `Basic <base64 of user:password>`.
    static func basicCredentials(_ value: String) -> (String, String)? {
        let parts = value.split(separator: " ", maxSplits: 1)
        guard parts.count == 2, parts[0].lowercased() == "basic",
              let decoded = Data(base64Encoded: String(parts[1]).trimmingCharacters(in: .whitespaces)),
              let text = String(data: decoded, encoding: .utf8), let colon = text.firstIndex(of: ":") else { return nil }
        return (String(text[..<colon]), String(text[text.index(after: colon)...]))
    }

    /// Where a request of a page whose engine's alias is `alias` goes.
    nonisolated enum Target: Equatable, Sendable {
        /// The engine's loopback at this port, through its tunnel.
        case tunnel(UInt16)
        /// Never dialled: a loopback name that is not the page's own alias would be this Mac's
        /// loopback (or another engine's), and neither is the page's.
        case refused
        /// Any other host, dialled from this Mac as it would be with no proxy.
        case direct(host: String, port: UInt16)
    }

    static func target(of request: Request, alias: String) -> Target {
        if request.host == alias { return .tunnel(request.port) }
        if LoopbackHost.isLoopback(request.host) { return .refused }
        return .direct(host: LoopbackHost.bare(request.host), port: request.port)
    }
}

private extension Character {
    nonisolated var isASCIIDigit: Bool { isASCII && isNumber }
}

/// The proxy. It listens on `127.0.0.1` on a port the system picks, speaks only `CONNECT`, and
/// lets in only a client (a page) that presents the random credentials it got at registration,
/// which live only in memory for this launch. A client's alias goes into its engine's tunnel;
/// nothing else of loopback is ever dialled, and there is no fallback to this Mac's loopback.
nonisolated final class MacLoopbackProxy: @unchecked Sendable {
    nonisolated struct Limits: Sendable {
        /// A request head must arrive within this, or the connection is closed (slow-loris).
        var headTimeout: Duration = .seconds(10)
        /// Tunnels open or opening at once per engine; the next gets `503`.
        var tunnelsPerEngine = 64
        /// Connections at once in all, authenticated or not.
        var connections = 256
        /// Requests one connection may make: WebKit asks without credentials, then with them.
        var requestsPerConnection = 3

        init() {}
    }

    /// A client's credentials for `Proxy-Authorization: Basic`.
    nonisolated struct Credential: Sendable, Equatable {
        let user: String
        let password: String
    }

    /// Why a client's tunnel did not open, for its page's error. Chosen from the dialer's
    /// structured error (the engine's status), never from text.
    nonisolated enum Refusal: Sendable, Equatable {
        /// The engine does not serve this port: `403` (nothing it admits listens there, below
        /// 1024, its own, another user's), or `502` (the server did not answer).
        case portNotServed(UInt16)
        /// The engine's limits (`429`, `503`) or this proxy's.
        case tooManyConnections
        /// No connection to the engine that lets tunnels in.
        case engineOffline

        init(_ error: Error, port: UInt16) {
            switch error as? EngineTunnelError {
            case .refused(let status) where status == 403 || status == 502: self = .portNotServed(port)
            case .refused(let status) where status == 429 || status == 503: self = .tooManyConnections
            default: self = .engineOffline
            }
        }
    }

    typealias OpenTunnel = @Sendable (UInt16) async throws -> any EngineBridgeStream
    typealias DialDirect = @Sendable (String, UInt16) async throws -> any EngineBridgeStream
    typealias RefusalObserver = @Sendable (UUID, Refusal) -> Void

    let limits: Limits
    private let dialDirect: DialDirect
    private let queue = DispatchQueue(label: DiagnosticNames.queueLabel("engine.loopback-proxy"))

    // Confined to `queue`.
    private var listener: NWListener?
    private var listeningPort: UInt16?
    private var startContinuation: CheckedContinuation<UInt16, Error>?
    private var stopped = false
    private var engines: [UUID: Engine] = [:]
    private var clients: [UUID: Client] = [:]
    private var connections: [ObjectIdentifier: Connection] = [:]
    private var refusalObserver: RefusalObserver?
    /// Tunnels piped since the start, by engine and port: what the proxy has carried, for the
    /// scenarios (`tunnelsOpened`), which never wait on time.
    private var piped: [UUID: [UInt16: Int]] = [:]

    nonisolated private struct Engine {
        let alias: String
        let label: String
        let openTunnel: OpenTunnel
        var available: Bool
    }

    nonisolated private struct Client {
        let engine: UUID
        let credential: Credential
    }

    init(limits: Limits = Limits(), dialDirect: @escaping DialDirect = MacDirectStream.dial) {
        self.limits = limits
        self.dialDirect = dialDirect
    }

    // MARK: Lifecycle

    /// Starts listening, once; later calls give the same port.
    func start() async throws -> UInt16 {
        if let port = queue.sync(execute: { listeningPort }) { return port }
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: .ipv4(.loopback), port: .any)
        parameters.acceptLocalOnly = true
        let listener = try NWListener(using: parameters)
        return try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<UInt16, Error>) in
            queue.async { [self, listener] in
                if let port = listeningPort { return continuation.resume(returning: port) }
                guard !stopped, self.listener == nil else {
                    return continuation.resume(throwing: EngineTransportError.notOpen)
                }
                self.listener = listener
                startContinuation = continuation
                listener.stateUpdateHandler = { [weak self, weak listener] state in
                    guard let self else { return }
                    switch state {
                    case .ready:
                        let port = listener?.port?.rawValue ?? 0
                        listeningPort = port
                        settleStart(.success(port))
                    case .failed(let error):
                        settleStart(.failure(error))
                        self.listener = nil
                        listener?.cancel()
                    case .cancelled:
                        settleStart(.failure(EngineTransportError.notOpen))
                    default:
                        break
                    }
                }
                listener.newConnectionHandler = { [weak self] connection in self?.accept(connection) }
                listener.start(queue: queue)
            }
        }
    }

    private func settleStart(_ result: Result<UInt16, Error>) {
        dispatchPrecondition(condition: .onQueue(queue))
        let continuation = startContinuation
        startContinuation = nil
        continuation?.resume(with: result)
    }

    /// Stops listening and cuts every connection; the proxy does not start again.
    func stop() {
        queue.sync {
            stopped = true
            listener?.cancel()
            listener = nil
            listeningPort = nil
            for connection in connections.values { connection.close() }
            connections.removeAll()
        }
    }

    func setRefusalObserver(_ observer: RefusalObserver?) {
        queue.sync { refusalObserver = observer }
    }

    // MARK: Engines and clients

    /// An engine whose pages may tunnel: its `engine_id` (for the alias), a label for the log
    /// and its dialer. Unavailable until `setEngineAvailable`.
    func addEngine(_ key: UUID, engineID: String, label: String, openTunnel: @escaping OpenTunnel) {
        queue.sync {
            let available = engines[key]?.available ?? false
            engines[key] = Engine(alias: LoopbackProxyRules.alias(engineID: engineID), label: label,
                                  openTunnel: openTunnel, available: available)
        }
    }

    /// Whether the engine's connection lets tunnels in now (connected, not revoked). False cuts
    /// its open tunnels and refuses new ones until it is true again.
    func setEngineAvailable(_ key: UUID, _ available: Bool) {
        queue.sync {
            guard engines[key] != nil else { return }
            engines[key]?.available = available
            if !available { cutTunnels { $0.engine == key } }
        }
    }

    /// The engine is gone (forgotten): its clients, their tunnels and their credentials too.
    func removeEngine(_ key: UUID) {
        queue.sync {
            engines[key] = nil
            let gone = clients.filter { $0.value.engine == key }.map(\.key)
            for id in gone { clients[id] = nil }
            cutConnections { gone.contains($0.client ?? UUID()) }
        }
    }

    /// A new client (a page) of `engine`, with credentials of its own for this launch. Its alias
    /// goes into the engine's tunnel until the page closes, whatever its main frame shows: as in a
    /// browser on the engine's computer, any document of the page reaches the ports the engine admits.
    func addClient(_ id: UUID, engine: UUID) -> Credential {
        let credential = Credential(user: "koe-" + Self.randomHex(bytes: 8), password: Self.randomHex(bytes: 24))
        queue.sync { clients[id] = Client(engine: engine, credential: credential) }
        return credential
    }

    /// The client's page is gone: its connections are cut and its credentials no longer work.
    func removeClient(_ id: UUID) {
        queue.sync {
            clients[id] = nil
            cutConnections { $0.client == id }
        }
    }

    /// Whether the engine is registered and lets tunnels in now.
    func isEngineAvailable(_ key: UUID) -> Bool {
        queue.sync { engines[key]?.available == true }
    }

    /// Tunnels open or opening now: of one engine, or of all.
    func openTunnels(engine: UUID? = nil) -> Int {
        queue.sync { connections.values.filter { $0.isTunnel && (engine == nil || $0.engine == engine) }.count }
    }

    /// Connections the proxy holds now, of any kind.
    var connectionCount: Int { queue.sync { connections.count } }

    /// Tunnels of `engine` the proxy has piped since it started: to `port`, or to any.
    func tunnelsOpened(engine: UUID, port: UInt16? = nil) -> Int {
        queue.sync {
            let ports = piped[engine] ?? [:]
            return port.map { ports[$0] ?? 0 } ?? ports.values.reduce(0, +)
        }
    }

    // MARK: Connections

    private func accept(_ nw: NWConnection) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard !stopped, connections.count < limits.connections, EngineLocalBridge.isLoopback(nw.endpoint) else {
            Logger.engine.info("Loopback proxy: refused a connection (\(self.connections.count, privacy: .public) open)")
            nw.cancel()
            return
        }
        let connection = Connection(nw)
        connections[ObjectIdentifier(connection)] = connection
        nw.stateUpdateHandler = { [weak self, weak connection] state in
            guard let self, let connection else { return }
            switch state {
            case .failed, .cancelled: drop(connection)
            default: break
            }
        }
        nw.start(queue: queue)
        armDeadline(connection)
        receive(connection)
    }

    private func armDeadline(_ connection: Connection) {
        let generation = connection.requests
        let timeout = limits.headTimeout
        let seconds = Double(timeout.components.seconds) + Double(timeout.components.attoseconds) / 1e18
        queue.asyncAfter(deadline: .now() + seconds) { [weak self, weak connection] in
            guard let self, let connection, case .readingHead = connection.state,
                  connection.requests == generation else { return }
            Logger.engine.info("Loopback proxy: no request in time")
            drop(connection)
        }
    }

    private func receive(_ connection: Connection) {
        connection.nw.receive(minimumIncompleteLength: 1, maximumLength: LoopbackProxyRules.maximumHeadBytes + 1) {
            [weak self, weak connection] data, _, isComplete, error in
            guard let self, let connection, case .readingHead = connection.state else { return }
            if let data { connection.head.append(data) }
            switch LoopbackProxyRules.parseHead(connection.head) {
            case .incomplete:
                if isComplete || error != nil { return drop(connection) }
                receive(connection)
            case .invalid, .tooLarge:
                reply(connection, Self.badRequest, close: true)
            case .request(let request, let leftover):
                handle(request, leftover: leftover, on: connection)
            }
        }
    }

    private func handle(_ request: LoopbackProxyRules.Request, leftover: Data, on connection: Connection) {
        dispatchPrecondition(condition: .onQueue(queue))
        connection.requests += 1
        connection.head = Data()
        guard let (id, client) = authenticate(request) else {
            // WebKit asks without credentials first and again with them on the same connection.
            let last = connection.requests >= limits.requestsPerConnection
            reply(connection, last ? Self.authenticationRequiredClosing : Self.authenticationRequired, close: last)
            if !last {
                armDeadline(connection)
                receive(connection)
            }
            return
        }
        connection.client = id
        connection.engine = client.engine
        guard let engine = engines[client.engine] else { return reply(connection, Self.forbidden, close: true) }
        switch LoopbackProxyRules.target(of: request, alias: engine.alias) {
        case .refused:
            reply(connection, Self.forbidden, close: true)
        case .direct(let host, let port):
            connection.state = .opening
            open(connection, leftover: leftover, label: "direct :\(port)") { [dialDirect] in try await dialDirect(host, port) }
                onFailure: { [weak self] _ in self?.reply(connection, Self.badGateway, close: true) }
        case .tunnel(let port):
            guard engine.available else {
                notify(id, .engineOffline)
                return reply(connection, Self.badGateway, close: true)
            }
            guard openTunnels(of: client.engine) < limits.tunnelsPerEngine else {
                Logger.engine.info("Loopback proxy: \(engine.label, privacy: .public) has \(self.limits.tunnelsPerEngine, privacy: .public) tunnels open; refused :\(port, privacy: .public)")
                notify(id, .tooManyConnections)
                return reply(connection, Self.unavailable, close: true)
            }
            connection.state = .opening
            connection.isTunnel = true
            connection.port = port
            let openTunnel = engine.openTunnel
            open(connection, leftover: leftover, label: "\(engine.label) :\(port)") { try await openTunnel(port) }
                onFailure: { [weak self] error in
                    let refusal = Refusal(error, port: port)
                    self?.notify(id, refusal)
                    self?.reply(connection, refusal == .tooManyConnections ? Self.unavailable : Self.badGateway, close: true)
                }
        }
    }

    /// The client whose credentials the request carries, compared in constant time.
    private func authenticate(_ request: LoopbackProxyRules.Request) -> (UUID, Client)? {
        guard let user = request.user, let password = request.password else { return nil }
        for (id, client) in clients where client.credential.user == user {
            return Self.constantTimeEqual(client.credential.password, password) ? (id, client) : nil
        }
        return nil
    }

    private func openTunnels(of engine: UUID) -> Int {
        connections.values.filter { $0.isTunnel && $0.engine == engine }.count
    }

    private func open(_ connection: Connection, leftover: Data, label: String,
                      dial: @escaping @Sendable () async throws -> any EngineBridgeStream,
                      onFailure: @escaping (Error) -> Void) {
        let queue = queue
        Task {
            let result: Result<any EngineBridgeStream, Error>
            do {
                let stream = try await dial()
                // Bytes a client sent past its request head belong to the stream.
                if !leftover.isEmpty { try await stream.write(leftover) }
                result = .success(stream)
            } catch {
                result = .failure(error)
            }
            queue.async { [self] in
                switch result {
                case .success(let stream):
                    guard case .opening = connection.state else {
                        Task { await stream.close() }
                        return
                    }
                    pipe(connection, to: stream, label: label)
                case .failure(let error):
                    guard case .opening = connection.state else { return }
                    Logger.engine.info("Loopback proxy: \(label, privacy: .public) not opened")
                    onFailure(error)
                }
            }
        }
    }

    private func pipe(_ connection: Connection, to stream: any EngineBridgeStream, label: String) {
        dispatchPrecondition(condition: .onQueue(queue))
        connection.nw.send(content: Self.established, completion: .contentProcessed { _ in })
        if connection.isTunnel, let engine = connection.engine, let port = connection.port {
            piped[engine, default: [:]][port, default: 0] += 1
        }
        let pipe = EngineStreamPipe(local: EngineNWLocalPeer(connection.nw, queue: queue), logPrefix: "Loopback proxy")
        connection.state = .piping(pipe)
        let queue = queue
        pipe.onEnd = { [weak self, weak connection] in
            queue.async { if let connection { self?.drop(connection) } }
        }
        pipe.start(openStream: { stream })
    }

    private func reply(_ connection: Connection, _ response: Data, close: Bool) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard close else {
            connection.nw.send(content: response, completion: .contentProcessed { _ in })
            return
        }
        connection.state = .closing
        connection.nw.send(content: response, completion: .contentProcessed { [weak self, weak connection] _ in
            guard let self, let connection else { return }
            drop(connection)
        })
    }

    private func notify(_ client: UUID, _ refusal: Refusal) {
        refusalObserver?(client, refusal)
    }

    private func drop(_ connection: Connection) {
        dispatchPrecondition(condition: .onQueue(queue))
        connections[ObjectIdentifier(connection)] = nil
        connection.close()
    }

    private func cutTunnels(_ matching: (Connection) -> Bool) {
        cutConnections { $0.isTunnel && matching($0) }
    }

    private func cutConnections(_ matching: (Connection) -> Bool) {
        dispatchPrecondition(condition: .onQueue(queue))
        for connection in connections.values where matching(connection) { drop(connection) }
    }

    // MARK: Connection

    /// Confined to the proxy's queue; `@unchecked Sendable` only so the network callbacks,
    /// which all run on that queue, may hold it.
    nonisolated private final class Connection: @unchecked Sendable {
        enum State {
            case readingHead
            case opening
            case piping(EngineStreamPipe)
            case closing
            case closed
        }

        let nw: NWConnection
        var state = State.readingHead
        var head = Data()
        var requests = 0
        var client: UUID?
        var engine: UUID?
        var isTunnel = false
        /// The engine's port a tunnel goes to.
        var port: UInt16?

        init(_ nw: NWConnection) {
            self.nw = nw
        }

        func close() {
            let previous = state
            state = .closed
            nw.stateUpdateHandler = nil
            if case .piping(let pipe) = previous { pipe.cancel() }
            nw.cancel()
        }
    }

    // MARK: Responses

    private static func response(_ status: String, _ headers: String = "") -> Data {
        Data("HTTP/1.1 \(status)\r\n\(headers)Connection: close\r\nContent-Length: 0\r\n\r\n".utf8)
    }

    static let established = Data("HTTP/1.1 200 Connection Established\r\n\r\n".utf8)
    static let badRequest = response("400 Bad Request")
    static let forbidden = response("403 Forbidden")
    static let badGateway = response("502 Bad Gateway")
    static let unavailable = response("503 Service Unavailable")
    private static let challenge = "Proxy-Authenticate: Basic realm=\"KoeCode\"\r\n"
    /// Kept open for the retry with credentials.
    static let authenticationRequired =
        Data("HTTP/1.1 407 Proxy Authentication Required\r\n\(challenge)Content-Length: 0\r\n\r\n".utf8)
    static let authenticationRequiredClosing = response("407 Proxy Authentication Required", challenge)

    // MARK: Credentials

    private static func randomHex(bytes: Int) -> String {
        var generator = SystemRandomNumberGenerator()
        return (0..<bytes).map { _ in String(format: "%02x", UInt8.random(in: .min ... .max, using: &generator)) }.joined()
    }

    private static func constantTimeEqual(_ a: String, _ b: String) -> Bool {
        let x = Array(a.utf8), y = Array(b.utf8)
        guard x.count == y.count else { return false }
        return zip(x, y).reduce(UInt8(0)) { $0 | ($1.0 ^ $1.1) } == 0
    }
}

/// A connection from this Mac to a host that is not loopback, for the proxy's direct targets:
/// what the page would have dialled itself with no proxy.
nonisolated final class MacDirectStream: EngineBridgeStream, @unchecked Sendable {
    private let connection: NWConnection

    private init(_ connection: NWConnection) {
        self.connection = connection
    }

    @Sendable static func dial(host: String, port: UInt16) async throws -> any EngineBridgeStream {
        guard let nwPort = NWEndpoint.Port(rawValue: port) else { throw EngineTransportError.notOpen }
        let connection = NWConnection(host: NWEndpoint.Host(host), port: nwPort, using: .tcp)
        let queue = DispatchQueue(label: DiagnosticNames.queueLabel("engine.loopback-proxy.direct"))
        let gate = OneShot()
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            connection.stateUpdateHandler = { state in
                switch state {
                case .ready: if gate.fire() { continuation.resume() }
                case .waiting(let error), .failed(let error): if gate.fire() { continuation.resume(throwing: error) }
                case .cancelled: if gate.fire() { continuation.resume(throwing: EngineTransportError.notOpen) }
                default: break
                }
            }
            connection.start(queue: queue)
            queue.asyncAfter(deadline: .now() + 10) {
                if gate.fire() { continuation.resume(throwing: EngineTransportError.notOpen) }
            }
        }
        connection.stateUpdateHandler = nil
        return MacDirectStream(connection)
    }

    func read(maximumBytes: Int) async throws -> Data {
        while true {
            let (data, isComplete, error) = await withCheckedContinuation { continuation in
                connection.receive(minimumIncompleteLength: 1, maximumLength: maximumBytes) { data, _, isComplete, error in
                    continuation.resume(returning: (data, isComplete, error))
                }
            }
            if let data, !data.isEmpty { return data }
            if let error { throw error }
            if isComplete { return Data() }
        }
    }

    func write(_ data: Data) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            connection.send(content: data, completion: .contentProcessed { error in
                if let error { continuation.resume(throwing: error) } else { continuation.resume() }
            })
        }
    }

    func close() async {
        connection.cancel()
    }

    /// The first of several racing callbacks wins.
    nonisolated private final class OneShot: @unchecked Sendable {
        private let lock = NSLock()
        private var fired = false

        func fire() -> Bool {
            lock.withLock {
                defer { fired = true }
                return !fired
            }
        }
    }
}
