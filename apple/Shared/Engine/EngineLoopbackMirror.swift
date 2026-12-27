// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import KoeWire
import os

/// The port mirror of one engine on an iPhone or iPad: while that engine's web preview is on
/// screen and the app in the foreground, whatever page the preview shows, the device listens
/// on `127.0.0.1:<p>` and `[::1]:<p>` for each port the engine admits (`loopback.ports`), and
/// each connection becomes a tunnel to the same port of the engine's computer. The web view
/// loads the agent's URL as it is: `localhost:5173` on the device reaches `localhost:5173` on the
/// engine's computer, with its WebSockets, other ports and absolute URLs.
///
/// It is an adapter on the tunnel dialer (`openTunnel`) and decides nothing about ports: the
/// engine's list is the rule, and the mirror only drops what can never be a port (outside
/// 1…65535). Its own limits bound what the open ports expose to the device's other apps:
/// at most `maximumPorts` ports and `maximumConnections` connections, only loopback peers, and
/// nothing at all outside the conditions (`Conditions.hold`).
///
/// A port is mirrored on both families or on none: with one family held by another process,
/// `localhost` would silently reach that process (WebKit tries `::1` first). Such a port is
/// reported busy (`Snapshot.busyPorts`) for the preview's error page.
nonisolated final class EngineLoopbackMirror: @unchecked Sendable {
    /// The loopback addresses a port is mirrored on. Both in the app; the scenarios, where the
    /// engine's test server holds `[::1]:<p>` on the same Mac, mirror on IPv4 only.
    nonisolated struct Families: OptionSet, Sendable, Hashable {
        let rawValue: Int
        init(rawValue: Int) { self.rawValue = rawValue }

        static let ipv4 = Families(rawValue: 1)
        static let ipv6 = Families(rawValue: 2)
        static let both: Families = [.ipv4, .ipv6]

        fileprivate var members: [Families] { [.ipv4, .ipv6].filter { contains($0) } }
    }

    /// When the mirror may listen. The views set what they know (the preview on screen, the
    /// scene's phase, the page it shows or holds), the engine's connection the rest.
    nonisolated struct Conditions: Sendable, Equatable {
        /// The engine's web preview is on screen on this device.
        var previewOnScreen = false
        /// The app is in the foreground (a voice session may keep it alive in the background).
        var foreground = false
        /// The page the preview shows or holds for the mirror: its port is mirrored first, and
        /// the error page speaks of it. It does not decide whether the mirror listens.
        var mainFrame: URL?
        /// Keep the sockets reserved across a cut. Only stopping or revoking the
        /// connection releases them while the preview is in the foreground.
        var connectionUsable = true
        /// New navigations need an authenticated connection as well as a listener.
        var tunnelsReady = true
        /// Whether the engine's last `welcome` announced `localhost_tunnel`; nil before any.
        var engineOffersTunnel: Bool?

        init(previewOnScreen: Bool = false, foreground: Bool = false, mainFrame: URL? = nil,
             connectionUsable: Bool = true, engineOffersTunnel: Bool? = nil) {
            self.previewOnScreen = previewOnScreen
            self.foreground = foreground
            self.mainFrame = mainFrame
            self.connectionUsable = connectionUsable
            self.engineOffersTunnel = engineOffersTunnel
        }

        /// The main frame is a page of loopback, decided on the URL's literal host with
        /// `LoopbackHost`, never by resolving it: a name that resolves to `127.0.0.1` is not.
        var mainFrameIsLoopback: Bool { Self.isLoopbackPage(mainFrame) }

        /// The main frame's port when it is a page of loopback.
        var mainFramePort: UInt16? {
            guard mainFrameIsLoopback, let url = mainFrame else { return nil }
            if let port = url.port { return UInt16(exactly: port) }
            return url.scheme?.lowercased() == "https" ? 443 : 80
        }

        /// Every condition for listening holds.
        var hold: Bool {
            previewOnScreen && foreground && connectionUsable && engineOffersTunnel == true
        }

        static func isLoopbackPage(_ url: URL?) -> Bool {
            guard let url, let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https",
                  let host = url.host, !host.isEmpty else { return false }
            return LoopbackHost.isLoopback(host)
        }
    }

    /// What the preview's error page says about the main frame's port.
    nonisolated enum MainFrameStatus: Sendable, Equatable {
        /// The page is not on loopback: it loads as it is, nothing to mirror.
        case notLoopback
        /// The engine does not announce `localhost_tunnel`: it has to be updated.
        case engineWithoutTunnel
        /// The other conditions do not hold (off screen, background, connection stopped or
        /// revoked, no `welcome` yet).
        case inactive
        /// No list of ports yet, or the port is being bound.
        case waiting
        /// Served by the mirror on this port.
        case mirrored(UInt16)
        /// Another process of the device holds the port on some family.
        case busyOnDevice(UInt16)
        /// Nothing the engine admits listens on this port of its computer.
        case notAdmitted(UInt16)
    }

    /// The mirror as it is now.
    nonisolated struct Snapshot: Sendable, Equatable {
        var conditions = Conditions()
        /// Whether the conditions hold.
        var isActive = false
        /// The engine's admitted ports that can be valid, ascending; nil before the first list.
        var admittedPorts: [UInt16]?
        /// The ports to mirror: the main frame's first, then ascending, at most `maximumPorts`.
        var mirroredPorts: [UInt16] = []
        /// The ports with sockets bound on loopback: listening on every family, or let go and
        /// still closing (in `closingPorts` too).
        var listeningPorts: Set<UInt16> = []
        /// The ports let go whose sockets are not closed yet: bound, but accepting nothing.
        var closingPorts: Set<UInt16> = []
        /// The ports that could not be bound on some family, so on none.
        var busyPorts: Set<UInt16> = []
        /// Local connections piped now.
        var connections = 0
        /// Tunnels asked for since the mirror was made, one per accepted connection.
        var tunnelsOpened = 0
        /// Grows with each list of ports from the engine.
        var listRevision = 0
        /// The ports the last list added (a page that waits for its server reloads on it).
        var newlyAdmitted: Set<UInt16> = []

        var mainFrameStatus: MainFrameStatus {
            guard conditions.mainFrameIsLoopback else { return .notLoopback }
            guard let offers = conditions.engineOffersTunnel else { return .inactive }
            guard offers else { return .engineWithoutTunnel }
            guard isActive, let port = conditions.mainFramePort else { return .inactive }
            guard let admitted = admittedPorts else { return .waiting }
            guard admitted.contains(port) else { return .notAdmitted(port) }
            if busyPorts.contains(port) { return .busyOnDevice(port) }
            return listeningPorts.contains(port) && !closingPorts.contains(port) ? .mirrored(port) : .waiting
        }
    }

    /// The ports a mirror serves at most (the engine's tunnels per device are fewer, 32: a page
    /// rarely uses more than a few).
    static let maximumPorts = 64
    /// The local connections piped at once at most; the next one is closed when accepted.
    static let defaultMaximumConnections = 64
    static let validPorts: ClosedRange<Int64> = 1...65535

    /// A stream to `localhost:<port>` of the engine's computer (`EngineTunnelDialer.open`).
    typealias OpenTunnel = @Sendable (UInt16) async throws -> any EngineBridgeStream
    /// The engine's admitted ports: the current list, then every later one. Followed only while
    /// the conditions hold.
    typealias PortsFeed = @Sendable () -> AsyncStream<[Int64]>

    let families: Families
    let maximumConnections: Int
    let engineLabel: String
    private let openTunnel: OpenTunnel
    private let portsFeed: PortsFeed
    private let queue = DispatchQueue(label: DiagnosticNames.queueLabel("engine.loopback-mirror"))

    // Confined to `queue`.
    private var conditions = Conditions()
    private var admitted: [UInt16]?
    private var listRevision = 0
    private var newlyAdmitted: Set<UInt16> = []
    private var mirrored: [UInt16] = []
    private var listeners: [UInt16: PortListeners] = [:]
    /// Per port, the sockets let go whose source has not run its cancel handler, which closes
    /// them, yet. Until then the address is still bound: binding it again would fail, and a
    /// connection would still be taken by the kernel.
    private var closing: [UInt16: Int] = [:]
    private var busy: Set<UInt16> = []
    private var pipes: [ObjectIdentifier: (port: UInt16, pipe: EngineStreamPipe)] = [:]
    private var tunnelsOpened = 0
    private var feedTask: Task<Void, Never>?
    private var feedGeneration = 0
    private var closed = false
    private var observer: (@Sendable (Snapshot) -> Void)?
    private var published: Snapshot?

    init(families: Families = .both, maximumConnections: Int = EngineLoopbackMirror.defaultMaximumConnections,
         engineLabel: String = "engine", openTunnel: @escaping OpenTunnel, portsFeed: @escaping PortsFeed) {
        self.families = families
        self.maximumConnections = maximumConnections
        self.engineLabel = engineLabel
        self.openTunnel = openTunnel
        self.portsFeed = portsFeed
    }

    /// The mirror now. Never call it from the observer.
    var snapshot: Snapshot { queue.sync { makeSnapshot() } }

    /// Told of every change, on the mirror's queue; replaces the previous observer.
    func setObserver(_ observer: (@Sendable (Snapshot) -> Void)?) {
        queue.async { [self] in
            self.observer = observer
            published = nil
            publish()
        }
    }

    /// Changes the conditions; the listeners follow at once.
    func update(_ change: @escaping @Sendable (inout Conditions) -> Void) {
        queue.async { [self] in
            guard !closed else { return }
            change(&conditions)
            reconcile()
        }
    }

    /// A manual retry need not wait for the next list to find the port free.
    func retryBusyPort(_ port: UInt16) {
        queue.async { [self] in
            guard !closed, busy.remove(port) != nil else { return }
            reconcile()
        }
    }

    /// Stops for good: no listener, tunnel or feed is left, and nothing opens again.
    func close() {
        queue.async { [self] in
            guard !closed else { return }
            closed = true
            conditions = Conditions()
            reconcile()
            observer = nil
        }
    }

    /// The ports to mirror from the engine's list: valid ones only, the main frame's first,
    /// then ascending, at most `maximumPorts`.
    static func selectPorts(_ admitted: [UInt16], mainFrame: UInt16?) -> [UInt16] {
        var ports = admitted
        if let mainFrame, let index = ports.firstIndex(of: mainFrame) {
            ports.remove(at: index)
            ports.insert(mainFrame, at: 0)
        }
        return Array(ports.prefix(maximumPorts))
    }

    /// The engine's list as the mirror keeps it: what can be a port (1…65535), each once,
    /// ascending.
    static func validPorts(_ ports: [Int64]) -> [UInt16] {
        Set(ports.filter { validPorts.contains($0) }.map { UInt16($0) }).sorted()
    }

    // MARK: State

    private func reconcile() {
        dispatchPrecondition(condition: .onQueue(queue))
        let active = conditions.hold && !closed
        followPorts(active)
        let wanted = active ? Self.selectPorts(admitted ?? [], mainFrame: conditions.mainFramePort) : []
        mirrored = wanted
        let wantedSet = Set(wanted)
        for (port, entry) in listeners where !wantedSet.contains(port) {
            letGo(entry)
            listeners[port] = nil
        }
        busy.formIntersection(wantedSet)
        if !active { cutAll() }
        // A port still closing is bound once its sockets are closed (`socketClosed`).
        for port in wanted where listeners[port] == nil && !busy.contains(port) && closing[port] == nil {
            bind(port)
        }
        publish()
    }

    /// Follows the engine's list while active; a list that arrives is applied on the queue.
    private func followPorts(_ active: Bool) {
        guard active != (feedTask != nil) else { return }
        feedGeneration += 1
        guard active else {
            feedTask?.cancel()
            feedTask = nil
            return
        }
        let generation = feedGeneration
        let feed = portsFeed
        let queue = queue
        feedTask = Task { [weak self] in
            for await ports in feed() {
                queue.async { [weak self] in self?.apply(ports: ports, generation: generation) }
            }
        }
    }

    private func apply(ports: [Int64], generation: Int) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard generation == feedGeneration, !closed else { return }
        let valid = Self.validPorts(ports)
        newlyAdmitted = Set(valid).subtracting(admitted ?? [])
        admitted = valid
        listRevision += 1
        // A list is the moment to try a busy port again: the process that held it may be gone.
        busy.removeAll()
        reconcile()
    }

    #if DEBUG
    /// The screenshot scenes' list of ports, as if the engine had sent it: they never connect.
    func applyPortsForScreenshots(_ ports: [Int64]) {
        queue.async { [self] in apply(ports: ports, generation: feedGeneration) }
    }
    #endif

    private func cutAll() {
        let all = pipes.values
        pipes.removeAll()
        for entry in all { entry.pipe.cancel() }
    }

    private func makeSnapshot() -> Snapshot {
        Snapshot(conditions: conditions, isActive: conditions.hold && !closed, admittedPorts: admitted,
                 mirroredPorts: mirrored,
                 listeningPorts: Set(listeners.keys).union(closing.keys),
                 closingPorts: Set(closing.keys),
                 busyPorts: busy, connections: pipes.count, tunnelsOpened: tunnelsOpened,
                 listRevision: listRevision, newlyAdmitted: newlyAdmitted)
    }

    private func publish() {
        dispatchPrecondition(condition: .onQueue(queue))
        guard let observer else { return }
        let now = makeSnapshot()
        guard now != published else { return }
        published = now
        observer(now)
    }

    // MARK: Listeners

    /// Binds both families of `port` at once, or neither. BSD sockets, not `NWListener`:
    /// Network.framework refuses `[::1]:<p>` while anything holds `127.0.0.1:<p>` and the other
    /// way round, even another process, so a port held on one family could not be told from a
    /// mirror on one family alone. `SO_REUSEADDR` binds again at once after closing with
    /// connections (TIME_WAIT), and still lets nobody else bind an address the mirror holds.
    private func bind(_ port: UInt16) {
        dispatchPrecondition(condition: .onQueue(queue))
        let entry = PortListeners(port: port)
        for family in families.members {
            let fd: Int32
            switch LoopbackSocket.listen(port: port, family: family) {
            case .success(let opened):
                fd = opened
            case .failure(let error):
                letGo(entry)
                return markBusy(port, family: family, error: error)
            }
            let source = DispatchSource.makeReadSource(fileDescriptor: fd, queue: queue)
            source.setEventHandler { [weak self, weak entry] in
                guard let self, let entry else { return }
                acceptAll(on: fd, port: port, entry: entry)
            }
            // A source's descriptor may only be closed once the source is cancelled.
            source.setCancelHandler { [weak self] in
                Darwin.close(fd)
                self?.socketClosed(port)
            }
            entry.sources.append(source)
            source.activate()
        }
        listeners[port] = entry
        Logger.engine.info("Loopback mirror of \(self.engineLabel, privacy: .public): listening on :\(port, privacy: .public)")
    }

    /// Stops accepting on `entry`'s sockets; they stay bound until their cancel handlers run.
    private func letGo(_ entry: PortListeners) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard !entry.sources.isEmpty else { return }
        closing[entry.port, default: 0] += entry.sources.count
        entry.cancel()
    }

    /// One socket of `port` is closed: when it was the last, the port can be bound again.
    private func socketClosed(_ port: UInt16) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard let pending = closing[port] else { return }
        guard pending <= 1 else {
            closing[port] = pending - 1
            return
        }
        closing[port] = nil
        reconcile()
    }

    /// One family could not be bound: the port is mirrored on none, and reported busy.
    private func markBusy(_ port: UInt16, family: Families, error: Error) {
        dispatchPrecondition(condition: .onQueue(queue))
        busy.insert(port)
        let address = family == .ipv4 ? "127.0.0.1" : "[::1]"
        Logger.engine.info("Loopback mirror of \(self.engineLabel, privacy: .public): \(address, privacy: .public):\(port, privacy: .public) is busy on this device (\(String(describing: error), privacy: .public)), so the port is not mirrored")
    }

    private func acceptAll(on listener: Int32, port: UInt16, entry: PortListeners) {
        dispatchPrecondition(condition: .onQueue(queue))
        while let (fd, isLoopback) = LoopbackSocket.accept(listener) {
            accept(fd, fromLoopback: isLoopback, port: port, entry: entry)
        }
    }

    private func accept(_ fd: Int32, fromLoopback: Bool, port: UInt16, entry: PortListeners) {
        dispatchPrecondition(condition: .onQueue(queue))
        guard listeners[port] === entry, conditions.hold, !closed, fromLoopback else {
            Darwin.close(fd)
            return
        }
        guard pipes.count < maximumConnections else {
            Logger.engine.info("Loopback mirror of \(self.engineLabel, privacy: .public): refused a connection to :\(port, privacy: .public), \(self.pipes.count, privacy: .public) open")
            Darwin.close(fd)
            return
        }
        let pipe = EngineStreamPipe(local: EngineSocketLocalPeer(fd: fd), logPrefix: "Loopback mirror :\(port)")
        let id = ObjectIdentifier(pipe)
        pipes[id] = (port, pipe)
        tunnelsOpened += 1
        let queue = queue
        pipe.onEnd = { [weak self] in
            queue.async { [weak self] in
                guard let self, self.pipes.removeValue(forKey: id) != nil else { return }
                self.publish()
            }
        }
        let openTunnel = openTunnel
        pipe.start { try await openTunnel(port) }
        publish()
    }

    /// One port's listening sockets, one per family. Confined to the mirror's queue.
    private final class PortListeners: @unchecked Sendable {
        let port: UInt16
        var sources: [DispatchSourceRead] = []

        init(port: UInt16) {
            self.port = port
        }

        /// Stops accepting; each socket closes in its source's cancel handler.
        func cancel() {
            for source in sources { source.cancel() }
            sources = []
        }
    }
}

/// The mirror's sockets on loopback.
nonisolated enum LoopbackSocket {
    /// A non-blocking listening socket on `127.0.0.1:<port>` or `[::1]:<port>` (IPv6 only).
    static func listen(port: UInt16, family: EngineLoopbackMirror.Families) -> Result<Int32, POSIXError> {
        let fd = socket(family == .ipv4 ? AF_INET : AF_INET6, SOCK_STREAM, IPPROTO_TCP)
        guard fd >= 0 else { return .failure(lastError()) }
        var on: Int32 = 1
        let size = socklen_t(MemoryLayout<Int32>.size)
        setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &on, size)
        if family == .ipv6 { setsockopt(fd, IPPROTO_IPV6, IPV6_V6ONLY, &on, size) }
        _ = fcntl(fd, F_SETFL, fcntl(fd, F_GETFL) | O_NONBLOCK)
        let bound: Int32
        if family == .ipv4 {
            var address = sockaddr_in()
            address.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
            address.sin_family = sa_family_t(AF_INET)
            address.sin_port = port.bigEndian
            address.sin_addr = in_addr(s_addr: INADDR_LOOPBACK.bigEndian)
            bound = withUnsafePointer(to: &address) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
                }
            }
        } else {
            var address = sockaddr_in6()
            address.sin6_len = UInt8(MemoryLayout<sockaddr_in6>.size)
            address.sin6_family = sa_family_t(AF_INET6)
            address.sin6_port = port.bigEndian
            address.sin6_addr = in6addr_loopback
            bound = withUnsafePointer(to: &address) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    Darwin.bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in6>.size))
                }
            }
        }
        guard bound == 0, Darwin.listen(fd, SOMAXCONN) == 0 else {
            let error = lastError()
            Darwin.close(fd)
            return .failure(error)
        }
        return .success(fd)
    }

    /// The next waiting connection, and whether its peer is on loopback; nil when none waits.
    static func accept(_ listener: Int32) -> (fd: Int32, isLoopback: Bool)? {
        var storage = sockaddr_storage()
        var length = socklen_t(MemoryLayout<sockaddr_storage>.size)
        let fd = withUnsafeMutablePointer(to: &storage) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { Darwin.accept(listener, $0, &length) }
        }
        guard fd >= 0 else { return nil }
        return (fd, isLoopback(storage))
    }

    static func isLoopback(_ storage: sockaddr_storage) -> Bool {
        var storage = storage
        switch Int32(storage.ss_family) {
        case AF_INET:
            let address = withUnsafePointer(to: &storage) {
                $0.withMemoryRebound(to: sockaddr_in.self, capacity: 1) { $0.pointee.sin_addr.s_addr }
            }
            return UInt32(bigEndian: address) >> 24 == 127
        case AF_INET6:
            var address = withUnsafePointer(to: &storage) {
                $0.withMemoryRebound(to: sockaddr_in6.self, capacity: 1) { $0.pointee.sin6_addr }
            }
            let loopback = in6addr_loopback
            return withUnsafeBytes(of: &address) { mine in
                withUnsafeBytes(of: loopback) { Array(mine) == Array($0) }
            }
        default:
            return false
        }
    }

    static func lastError() -> POSIXError {
        POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
    }
}

/// A connection the mirror accepted, as a non-blocking socket read and written when the system
/// says it can be: the pipe's local side.
nonisolated final class EngineSocketLocalPeer: EngineLocalPeer, @unchecked Sendable {
    private enum SourceState { case inactive, running, suspended }

    private let fd: Int32
    private let queue = DispatchQueue(label: DiagnosticNames.queueLabel("engine.loopback-mirror.connection"))
    private let readSource: DispatchSourceRead
    private let writeSource: DispatchSourceWrite
    // Confined to `queue`.
    private var reading: (maximumBytes: Int, continuation: CheckedContinuation<Data?, Never>)?
    private var writing: (data: Data, continuation: CheckedContinuation<Bool, Never>)?
    private var readState = SourceState.inactive
    private var writeState = SourceState.inactive
    private var cancelled = false

    init(fd: Int32) {
        self.fd = fd
        var on: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))
        _ = fcntl(fd, F_SETFL, fcntl(fd, F_GETFL) | O_NONBLOCK)
        readSource = DispatchSource.makeReadSource(fileDescriptor: fd, queue: queue)
        writeSource = DispatchSource.makeWriteSource(fileDescriptor: fd, queue: queue)
        // The socket closes once both sources are cancelled, so neither watches a reused fd.
        let closer = Closer(fd: fd)
        readSource.setCancelHandler { closer.release() }
        writeSource.setCancelHandler { closer.release() }
        readSource.setEventHandler { [weak self] in self?.readWhenReady() }
        writeSource.setEventHandler { [weak self] in self?.writeWhenReady() }
    }

    func start() {}

    func receive(maximumBytes: Int) async -> Data? {
        await withCheckedContinuation { continuation in
            queue.async { [self] in
                guard !cancelled else { return continuation.resume(returning: nil) }
                reading = (maximumBytes, continuation)
                readWhenReady()
            }
        }
    }

    func send(_ data: Data) async -> Bool {
        await withCheckedContinuation { continuation in
            queue.async { [self] in
                guard !cancelled else { return continuation.resume(returning: false) }
                writing = (data, continuation)
                writeWhenReady()
            }
        }
    }

    func cancel() {
        queue.async { [self] in
            guard !cancelled else { return }
            cancelled = true
            reading?.continuation.resume(returning: nil)
            reading = nil
            writing?.continuation.resume(returning: false)
            writing = nil
            // A source is cancelled first and then let run, so its cancel handler fires and
            // it is never released suspended or inactive.
            readSource.cancel()
            writeSource.cancel()
            Self.run(readSource, &readState)
            Self.run(writeSource, &writeState)
        }
    }

    private func readWhenReady() {
        dispatchPrecondition(condition: .onQueue(queue))
        guard let pending = reading else { return Self.pause(readSource, &readState) }
        var buffer = [UInt8](repeating: 0, count: pending.maximumBytes)
        let count = Darwin.read(fd, &buffer, buffer.count)
        if count < 0, errno == EAGAIN || errno == EINTR {
            return Self.run(readSource, &readState)
        }
        reading = nil
        Self.pause(readSource, &readState)
        pending.continuation.resume(returning: count > 0 ? Data(buffer[0..<count]) : nil)
    }

    private func writeWhenReady() {
        dispatchPrecondition(condition: .onQueue(queue))
        guard var pending = writing else { return Self.pause(writeSource, &writeState) }
        while !pending.data.isEmpty {
            let count = pending.data.withUnsafeBytes { Darwin.write(fd, $0.baseAddress, $0.count) }
            if count < 0 {
                if errno == EAGAIN || errno == EINTR {
                    writing = pending
                    return Self.run(writeSource, &writeState)
                }
                writing = nil
                Self.pause(writeSource, &writeState)
                return pending.continuation.resume(returning: false)
            }
            pending.data.removeFirst(count)
        }
        writing = nil
        Self.pause(writeSource, &writeState)
        pending.continuation.resume(returning: true)
    }

    private static func run(_ source: any DispatchSourceProtocol, _ state: inout SourceState) {
        switch state {
        case .inactive: source.activate()
        case .suspended: source.resume()
        case .running: return
        }
        state = .running
    }

    private static func pause(_ source: any DispatchSourceProtocol, _ state: inout SourceState) {
        guard state == .running else { return }
        source.suspend()
        state = .suspended
    }

    /// Closes the socket when both of its sources are done with it.
    private final class Closer: @unchecked Sendable {
        private let fd: Int32
        private let lock = NSLock()
        private var remaining = 2

        init(fd: Int32) {
            self.fd = fd
        }

        func release() {
            let last = lock.withLock { () -> Bool in
                remaining -= 1
                return remaining == 0
            }
            if last { Darwin.close(fd) }
        }
    }
}

extension EngineLoopbackMirror {
    /// The engine's admitted ports from its connection: `loopback.ports` on each authenticated
    /// connection (and after a reload), and every `loopback.ports_changed`. Each carries the
    /// whole list, so the order between the answer and an event of the same moment only
    /// matters until the next change.
    static func portsFeed(client: EngineClient) -> PortsFeed {
        {
            AsyncStream(bufferingPolicy: .bufferingNewest(8)) { continuation in
                let task = Task {
                    let events = await client.events([.loopbackPortsChanged])
                    let changes = Task {
                        for await event in events {
                            if case .loopbackPortsChanged(let changed) = event.message {
                                continuation.yield(changed.ports.map(\.port))
                            }
                        }
                    }
                    for await event in await client.lifecycle() {
                        let load: Bool
                        switch event {
                        case .connected(let info): load = info.authenticated
                        case .reloadNeeded: load = true
                        case .disconnected: load = false
                        }
                        guard load else { continue }
                        do {
                            let result = try await client.call(RPCMethods.LoopbackPorts.self, .init(), timeout: .seconds(10))
                            continuation.yield(result.ports.map(\.port))
                        } catch {
                            Logger.engine.info("loopback.ports failed: \(String(describing: error), privacy: .public)")
                        }
                    }
                    changes.cancel()
                    continuation.finish()
                }
                continuation.onTermination = { _ in task.cancel() }
            }
        }
    }
}
