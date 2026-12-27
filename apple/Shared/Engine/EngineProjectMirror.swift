// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

// The common machinery of the per-project engine sources: the status they
// show instead of the app's copy when the engine is out of reach, and one loop that
// keeps a list of one project loaded and followed through the engine's events, reconnections
// and restarts. Each area (tasks, knowledge, processes, plans) gives its own rules.

/// Where an engine source of a project stands. The views show it instead of the app's copy
/// of the data, which is never shown for a project on the engine.
nonisolated enum EngineDataStatus: Equatable, Sendable {
    /// Connecting to the engine, or the first list is in flight.
    case loading
    case ready
    /// The engine is not connected (starting, restarting, incompatible, gone).
    case offline
    /// The engine does not know the project (`not_found`), with its reason.
    case projectUnknown(String)
    /// Any other engine error, already readable.
    case failed(String)

    var isReady: Bool { self == .ready }

    /// What a view shows in place of the data; nil when ready.
    var message: String? {
        switch self {
        case .ready: return nil
        case .loading: return L10n.engineDataLoading
        case .offline: return L10n.engineDataOffline
        case .projectUnknown(let reason): return L10n.engineDataProjectUnknown(reason: reason)
        case .failed(let reason): return L10n.engineDataFailed(reason: reason)
        }
    }

    /// The status an error of the engine (or of reaching it) leaves a source in.
    static func from(_ error: Error) -> EngineDataStatus {
        switch error {
        case is EngineUnreachableError:
            return .offline
        case let rpc as EngineRPCError:
            switch rpc {
            case .notConnected, .connectionLost, .timedOut, .notAuthenticated: return .offline
            case .engine(let engine) where engine.code == .notFound:
                return .projectUnknown(EngineDataError.reason(of: engine))
            case .engine(let engine): return .failed(EngineDataError.reason(of: engine))
            case .frameTooLarge, .invalidResult: return .failed(String(describing: rpc))
            }
        default:
            return .failed(error.localizedDescription)
        }
    }

    /// Whether the error means the engine could not be reached at all (it reads as «offline»).
    static func isUnreachable(_ error: Error) -> Bool {
        from(error) == .offline
    }
}

/// An error that means the engine could not be reached at all (the Mac's `EngineService` could
/// not start or adopt it): a source shows «offline» for it. Lets this file live in Shared while
/// the Mac's service error stays in macOS/.
nonisolated protocol EngineUnreachableError: Error {}

/// A write to the engine that failed, as the app's consumers report it.
nonisolated enum EngineDataError {
    /// The engine's readable reason: its `detail` rendered in the app's language, else its
    /// English `message`.
    static func reason(of error: RPCError) -> String {
        error.detail.map(EngineText.display) ?? error.message
    }

    /// Whether the engine said the thing asked for does not exist.
    static func isNotFound(_ error: Error) -> Bool {
        if case .engine(let engine) = error as? EngineRPCError { return engine.code == .notFound }
        return false
    }

    /// A message for a failed write, localized.
    static func message(_ error: Error) -> String {
        switch EngineDataStatus.from(error) {
        case .offline: return L10n.engineDataOffline
        case .projectUnknown(let reason), .failed(let reason): return reason
        case .loading, .ready: return error.localizedDescription
        }
    }
}

/// How a source reaches the engine: `EngineService.engine()` in the app, the harness's own
/// client in the tests. Called only for projects on the engine.
typealias EngineClientProvider = @MainActor @Sendable () async throws -> EngineClient

/// How long a source shows the connecting status while `engine()` has not answered,
/// before it shows the offline status and goes on waiting.
@MainActor
enum EngineWait {
    /// The limit of every source. Above the 15 s the Mac's `EngineService` gives a child
    /// engine to get ready; the tests shorten it.
    static var limit: Duration = .seconds(20)

    private final class Flag {
        var answered = false
        // Main-actor by default on iOS, which makes the deinit isolated. The last reference goes
        // when GCD disposes the timer's handler block, outside any task, and the runtime's hop
        // for an isolated deinit there aborts the app («pointer being freed was not allocated»
        // in TaskLocal::StopLookupScope). The deinit has nothing to protect.
        nonisolated deinit {}
    }

    /// `engine()`, calling `onExpiry` once on the main thread if it has not answered within
    /// `limit`; the wait goes on after that. The limit is a timer of the main queue, not a
    /// `Task.sleep`: it falls due even when the cooperative pool and GCD's global queues are
    /// stuck, which is what keeps `engine()` from answering. `onExpiry` runs in a
    /// main-actor task for the same reason, and never after `engine()` answered.
    static func client(_ engine: EngineClientProvider,
                       onExpiry: @escaping @MainActor @Sendable () async -> Void) async throws -> EngineClient {
        let flag = Flag()
        let timer = DispatchSource.makeTimerSource(queue: .main)
        timer.setEventHandler {
            MainActor.assumeIsolated {
                timer.cancel()
                guard !flag.answered else { return }
                Task { @MainActor in
                    guard !flag.answered else { return }
                    await onExpiry()
                }
            }
        }
        let (seconds, attoseconds) = limit.components
        let nanoseconds = max(0, seconds) * 1_000_000_000 + attoseconds / 1_000_000_000
        timer.schedule(deadline: .now() + .nanoseconds(Int(clamping: nanoseconds)))
        timer.resume()
        defer {
            flag.answered = true
            timer.cancel()
        }
        return try await engine()
    }
}

/// What an event did to a mirrored list.
nonisolated enum EngineMirrorOutcome: Sendable, Equatable {
    case changed
    case unchanged
    /// The event names something the list does not hold in a way it cannot place: reload.
    case needsReload
}

/// The rules of one area's list of one project: how to load it (and follow its events from
/// then on) and how each event changes it. No I/O beyond `follow`.
nonisolated protocol EngineMirrorRules: Sendable, Equatable {
    /// The engine's events this list follows.
    static var eventTypes: Set<KoeWire.MessageType> { get }
    /// Loads the list fresh and returns it with the events later than it.
    func follow(_ client: EngineClient) async throws -> (loaded: Self, events: AsyncStream<EngineEvent>)
    /// Applies one event (of any project: the rules filter their own).
    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome
}

/// What the loop hands its source, in order.
nonisolated enum EngineMirrorUpdate<Rules: EngineMirrorRules>: Sendable {
    /// A list loaded or changed by an event.
    case list(Rules)
    case status(EngineDataStatus)
}

nonisolated enum EngineMirrorLoop {
    /// How long the loop waits before asking for the engine again after it could not get it.
    static let retryDelay: Duration = .seconds(2)

    /// What may fix a list that failed to load, besides a reconnection or a reload request:
    /// a change of the list itself, or a project the engine now knows (an import).
    static func changeTypes<Rules: EngineMirrorRules>(_: Rules.Type) -> Set<KoeWire.MessageType> {
        Rules.eventTypes.union([.projectUpsert])
    }

    /// Keeps `initial`'s list loaded and followed until cancelled. It gets the client from
    /// `engine`, loads when the connection comes up (and again after a disconnection, a gap
    /// or a new engine run), and asks for the engine again when the client gives up
    /// reconnecting. `reloads` forces a load (after a failed write, to drop optimistic
    /// changes). While `engine` has not answered for `EngineWait.limit` the status is `.offline`;
    /// the loop goes on waiting and loads when it answers. A load the engine refuses is not
    /// asked again on a timer: the same request would fail the same way. It is asked again
    /// when something that could change the answer happens (`changeTypes`, a reconnection, a
    /// reload request).
    static func run<Rules: EngineMirrorRules>(
        _ initial: Rules,
        engine: @escaping EngineClientProvider,
        reloads: AsyncStream<Void>,
        publish: @escaping @Sendable (EngineMirrorUpdate<Rules>) async -> Void
    ) async {
        let reloadRequests = ReloadRelay(reloads)
        defer { reloadRequests.cancel() }
        while !Task.isCancelled {
            let client: EngineClient
            do {
                client = try await EngineWait.client(engine) {
                    await publish(.status(.offline))
                }
            } catch {
                await publish(.status(.from(error)))
                try? await Task.sleep(for: retryDelay)
                continue
            }
            await follow(initial, client: client, reloads: reloadRequests, publish: publish)
            guard !Task.isCancelled else { return }
            try? await Task.sleep(for: retryDelay)
        }
    }

    private nonisolated enum Input<Rules: EngineMirrorRules>: Sendable {
        case lifecycle(EngineLifecycleEvent)
        case reload
        /// An event of `changeTypes`, of any generation.
        case change
        case loaded(generation: Int, Rules)
        case loadFailed(generation: Int, Error)
        case event(generation: Int, EngineEvent)
    }

    /// Follows one client until its connection ends without reconnecting (or cancellation).
    private static func follow<Rules: EngineMirrorRules>(
        _ initial: Rules, client: EngineClient, reloads: ReloadRelay,
        publish: @escaping @Sendable (EngineMirrorUpdate<Rules>) async -> Void
    ) async {
        let (inputs, sink) = AsyncStream.makeStream(of: Input<Rules>.self, bufferingPolicy: .unbounded)
        let lifecycle = await client.lifecycle()
        let lifecycleTask = Task {
            for await event in lifecycle { sink.yield(.lifecycle(event)) }
            sink.finish()
        }
        let reloadTask = Task {
            for await _ in reloads.stream { sink.yield(.reload) }
        }
        // Subscribed before any load, so a change right after a failure is not missed.
        let changes = await client.events(changeTypes(Rules.self))
        let changeTask = Task {
            for await _ in changes { sink.yield(.change) }
        }
        var list: Rules?
        var generation = 0
        var loadTask: Task<Void, Never>?
        /// The last load failed with an error of the engine: the next change loads again.
        var waitsForChange = false

        func startLoad() {
            generation += 1
            let current = generation
            waitsForChange = false
            loadTask?.cancel()
            loadTask = Task {
                do {
                    let (loaded, events) = try await initial.follow(client)
                    sink.yield(.loaded(generation: current, loaded))
                    for await event in events { sink.yield(.event(generation: current, event)) }
                } catch {
                    sink.yield(.loadFailed(generation: current, error))
                }
            }
        }

        // `lifecycle()` starts with `.connected` when the connection is already up: that is
        // the one first load. Loading here as well loaded every list twice.
        if await !client.state.isConnected { await publish(.status(.offline)) }

        loop: for await input in inputs {
            if Task.isCancelled { break }
            switch input {
            case .lifecycle(.connected(let info)):
                if info.authenticated { startLoad() }
            case .lifecycle(.reloadNeeded(.newBoot)):
                // Sent right after the new run's `.connected`, which already loads.
                break
            case .lifecycle(.reloadNeeded(.gap)):
                if await client.state.isConnected { startLoad() }
            case .lifecycle(.disconnected(let state)):
                generation += 1
                loadTask?.cancel()
                await publish(.status(.offline))
                if !state.reconnects { break loop }
            case .reload:
                if await client.state.isConnected { startLoad() }
            case .change:
                if waitsForChange, await client.state.isConnected { startLoad() }
            case .loaded(let loaded, let fresh):
                guard loaded == generation else { continue }
                list = fresh
                await publish(.list(fresh))
                await publish(.status(.ready))
            case .loadFailed(let failed, let error):
                guard failed == generation else { continue }
                let status = EngineDataStatus.from(error)
                Logger.engine.info("Engine project list could not load, waiting for a change: \(String(describing: error), privacy: .public)")
                await publish(.status(status))
                waitsForChange = status != .offline
            case .event(let from, let event):
                guard from == generation, var current = list else { continue }
                switch current.apply(event) {
                case .changed:
                    list = current
                    await publish(.list(current))
                case .unchanged:
                    break
                case .needsReload:
                    startLoad()
                }
            }
        }
        lifecycleTask.cancel()
        reloadTask.cancel()
        changeTask.cancel()
        loadTask?.cancel()
    }
}

/// Lets each `follow` of the loop listen to the same reload requests in turn.
private nonisolated final class ReloadRelay: @unchecked Sendable {
    private let lock = NSLock()
    private var current: AsyncStream<Void>.Continuation?
    private var pump: Task<Void, Never>?

    init(_ source: AsyncStream<Void>) {
        pump = Task.detached { [weak self] in
            for await _ in source {
                guard let self else { return }
                self.lock.withLock { self.current }?.yield()
            }
        }
    }

    /// A fresh stream for the next follower; the previous one ends.
    var stream: AsyncStream<Void> {
        let (stream, continuation) = AsyncStream.makeStream(of: Void.self, bufferingPolicy: .bufferingNewest(1))
        let previous = lock.withLock { () -> AsyncStream<Void>.Continuation? in
            let previous = current
            current = continuation
            return previous
        }
        previous?.finish()
        return stream
    }

    func cancel() {
        pump?.cancel()
        lock.withLock { current }?.finish()
    }
}

/// Lower-case wire id of an app id (the engine's form), and back. An app id that stands in
/// for another engine's session with the same id (`EngineSessionAliases`) goes out as that
/// session's own id.
nonisolated enum EngineID {
    static func wire(_ id: UUID) -> String {
        EngineSessionAliases.shared.wire(of: id) ?? id.uuidString.lowercased()
    }
    static func app(_ id: String) -> UUID? { UUID(uuidString: id) }
}

/// The app's ids of the sessions of several engines at once (iOS). Two engines may have a
/// session with the same UUID (a copied or restored configuration), and the app keys its
/// sessions, chats and notifications by one `UUID`: the second engine's session takes a
/// local id of its own, derived from (engine, session), and every call about it goes out
/// with the engine's id again (`EngineID.wire`). A session nobody else holds keeps its id.
nonisolated final class EngineSessionAliases: @unchecked Sendable {
    static let shared = EngineSessionAliases()

    private struct Key: Hashable {
        let engine: UUID
        let wire: String
    }

    private let lock = NSLock()
    private var localByKey: [Key: UUID] = [:]
    private var wireByLocal: [UUID: String] = [:]

    /// The app's id of `engine`'s session `wire`, as last claimed; its own UUID when it has
    /// no alias. Nil when the id is not a UUID.
    func local(_ wire: String, engine: UUID?) -> UUID? {
        guard let id = UUID(uuidString: wire) else { return nil }
        guard let engine else { return id }
        return lock.withLock { localByKey[Key(engine: engine, wire: EngineID.wireForm(id))] } ?? id
    }

    /// The app's id of `engine`'s session `wire`: an alias when `heldByOther` says another
    /// engine already shows a session under the plain id. An alias, once given, stays.
    func claim(_ wire: String, engine: UUID, heldByOther: (UUID) -> Bool) -> UUID? {
        guard let id = UUID(uuidString: wire) else { return nil }
        let key = Key(engine: engine, wire: EngineID.wireForm(id))
        if let alias = lock.withLock({ localByKey[key] }) { return alias }
        guard heldByOther(id) else { return id }
        let alias = Self.alias(of: id, engine: engine)
        lock.withLock {
            localByKey[key] = alias
            wireByLocal[alias] = key.wire
        }
        return alias
    }

    /// The engine's id of an app id that is an alias; nil for any other id.
    func wire(of local: UUID) -> String? {
        lock.withLock { wireByLocal[local] }
    }

    /// The same for every run, so a chat, a draft or a notification of the session finds it
    /// again after a reconnection.
    static func alias(of id: UUID, engine: UUID) -> UUID {
        var bytes = id.uuid
        let mask = engine.uuid
        withUnsafeMutableBytes(of: &bytes) { target in
            withUnsafeBytes(of: mask) { source in
                for index in 0..<16 { target[index] ^= source[index] }
            }
        }
        // A random-version UUID, so it reads as any other.
        bytes.6 = (bytes.6 & 0x0F) | 0x40
        bytes.8 = (bytes.8 & 0x3F) | 0x80
        return UUID(uuid: bytes)
    }
}

extension EngineID {
    /// The lower-case form without looking at aliases.
    nonisolated static func wireForm(_ id: UUID) -> String { id.uuidString.lowercased() }
}
