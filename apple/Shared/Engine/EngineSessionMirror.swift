// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

/// The mirror's rules, with no I/O: a `session.list` loads it, then each
/// event is applied only when its `seq` is later than the list's; `session.upsert` replaces a
/// session unless it is older than the copy, `session.patch` applies only with a higher `rev`,
/// and `session.removed` deletes. Only sessions.
nonisolated struct EngineSessionStore: Sendable, Equatable {
    nonisolated enum Outcome: Sendable, Equatable {
        case changed
        case unchanged
        /// A patch of a session the store does not know: reload with `session.list`.
        case needsReload
    }

    private(set) var sessions: [String: KoeWire.Session] = [:]
    /// The `seq` of the last list loaded; nil before the first.
    private(set) var loadedSeq: UInt64?

    init() {}

    var isLoaded: Bool { loadedSeq != nil }

    mutating func load(_ sessions: [KoeWire.Session], seq: UInt64) {
        self.sessions = Dictionary(sessions.map { ($0.id, $0) }, uniquingKeysWith: { $0.rev >= $1.rev ? $0 : $1 })
        loadedSeq = seq
    }

    mutating func apply(_ event: EngineEvent) -> Outcome {
        guard let loadedSeq, event.seq > loadedSeq else { return .unchanged }
        switch event.message {
        case .sessionUpsert(let upsert):
            let session = upsert.session
            if let current = sessions[session.id], current.rev > session.rev { return .unchanged }
            guard sessions[session.id] != session else { return .unchanged }
            sessions[session.id] = session
            return .changed
        case .sessionPatch(let patch):
            guard let current = sessions[patch.sessionID] else { return .needsReload }
            guard patch.rev > current.rev else { return .unchanged }
            sessions[patch.sessionID] = EngineSessionPatch.apply(patch, to: current)
            return .changed
        case .sessionRemoved(let removed):
            return sessions.removeValue(forKey: removed.sessionID) == nil ? .unchanged : .changed
        default:
            return .unchanged
        }
    }
}

/// The engine's sessions of one `EngineClient`, for the main actor: read-only for
/// consumers and observable with Observation. It loads with `session.list` when the
/// connection comes up, follows `session.*` events, and reloads when a patch names a session
/// it does not know or the client says the engine's events cannot be replayed.
///
/// The work runs off the main thread; each change reaches this object as a whole snapshot,
/// in order.
@MainActor @Observable
final class EngineSessionMirror {
    /// The sessions by id (the wire's lower-case UUID).
    private(set) var sessions: [String: KoeWire.Session] = [:]
    /// Whether a `session.list` has been loaded.
    private(set) var isLoaded = false

    @ObservationIgnored private let worker = EngineMirrorWorker()
    /// Called after each change, in order: for a consumer that needs every step (a turn's
    /// start and end), not only the last state that Observation coalesces to.
    @ObservationIgnored var onChange: (@MainActor () -> Void)?

    init(client: EngineClient, chat: (@MainActor @Sendable (EngineEvent.ChatUpdate) -> Void)? = nil) {
        worker.start { [weak self] in
            await Self.run(client: client, chat: chat, beforeLoad: { [weak self] in
                await self?.beginLoad()
            }) { [weak self] store in
                await self?.publish(store)
            }
        }
    }

    /// Stops following the engine; the last sessions stay.
    func stop() {
        worker.cancel()
    }

    // A reply may precede its event. Keep only the ids still awaiting that event,
    // so an unrelated publication cannot roll back a successful create or delete.
    @ObservationIgnored private var awaitingInsert: Set<String> = []
    @ObservationIgnored private var awaitingRemoval: Set<String> = []

    /// The next list supersedes replies already received, even if the corresponding
    /// events were lost in a gap. Replies during the load still need their events.
    private func beginLoad() {
        awaitingInsert.removeAll()
        awaitingRemoval.removeAll()
    }

    func adopt(_ session: KoeWire.Session) {
        let key = session.id.lowercased()
        guard sessions[key] == nil, !awaitingRemoval.contains(key) else { return }
        awaitingInsert.insert(key)
        sessions[key] = session
        onChange?()
    }

    func forget(_ id: UUID) {
        let key = EngineID.wire(id)
        guard sessions.removeValue(forKey: key) != nil else { return }
        awaitingInsert.remove(key)
        awaitingRemoval.insert(key)
        onChange?()
    }

    private func publish(_ store: EngineSessionStore) {
        var next = store.sessions
        awaitingInsert.subtract(next.keys)
        awaitingRemoval.formIntersection(next.keys)
        for key in awaitingInsert { next[key] = sessions[key] }
        for key in awaitingRemoval { next[key] = nil }
        guard sessions != next || isLoaded != store.isLoaded else { return }
        if sessions != next { sessions = next }
        if isLoaded != store.isLoaded { isLoaded = store.isLoaded }
        onChange?()
    }

    nonisolated static let sessionEventTypes: Set<KoeWire.MessageType> = [.sessionUpsert, .sessionPatch, .sessionRemoved]

    private nonisolated enum Input: Sendable {
        case lifecycle(EngineLifecycleEvent)
        case loaded(generation: Int, EngineAnswer<SessionListResult>)
        case loadFailed(generation: Int, Error)
        case event(EngineEvent)
    }

    /// Feeds lifecycle notices and the current load's events into one ordered loop that owns
    /// the store, until cancelled.
    private nonisolated static func run(client: EngineClient,
                                        chat: (@MainActor @Sendable (EngineEvent.ChatUpdate) -> Void)?,
                                        beforeLoad: @escaping @Sendable () async -> Void,
                                        publish: @escaping @Sendable (EngineSessionStore) async -> Void) async {
        let (inputs, sink) = AsyncStream.makeStream(of: Input.self, bufferingPolicy: .unbounded)
        // A session.list sequence covers session changes only. It cannot
        // discard chat items, including those crossing a reload or restart.
        let types = chat == nil ? sessionEventTypes : sessionEventTypes.union([.chatUpsert])
        let events = await client.events(types)
        let eventTask = Task {
            for await event in events { sink.yield(.event(event)) }
        }
        let lifecycle = await client.lifecycle()
        let lifecycleTask = Task {
            for await event in lifecycle { sink.yield(.lifecycle(event)) }
        }
        var store = EngineSessionStore()
        var pending: [EngineEvent] = []
        var needsLoad = true
        var generation = 0
        var loadTask: Task<Void, Never>?

        func startLoad() {
            needsLoad = true
            generation += 1
            let current = generation
            loadTask?.cancel()
            loadTask = Task {
                do {
                    await beforeLoad()
                    let result = try await client.ask(RPCMethods.SessionList.self, .init())
                    sink.yield(.loaded(generation: current, result))
                } catch {
                    sink.yield(.loadFailed(generation: current, error))
                }
            }
        }

        func apply(_ event: EngineEvent) async {
            if let update = event.chatUpdate {
                await chat?(update)
                return
            }
            switch store.apply(event) {
            case .changed: await publish(store)
            case .unchanged: break
            case .needsReload: startLoad()
            }
        }

        for await input in inputs {
            switch input {
            case .lifecycle(.connected(let info)):
                if needsLoad && info.authenticated { startLoad() }
            case .lifecycle(.reloadNeeded):
                // The next list supersedes session patches, never chat.
                pending.removeAll { event in
                    if case .chatUpsert = event.message { return false }
                    return true
                }
                needsLoad = true
                if case .connected = await client.state { startLoad() }
            case .lifecycle(.disconnected):
                break
            case .loaded(let loaded, let snapshot):
                guard loaded == generation else { continue }
                needsLoad = false
                loadTask = nil
                store.load(snapshot.result.sessions, seq: snapshot.asOfSeq)
                await publish(store)
                let buffered = pending
                pending.removeAll()
                for event in buffered {
                    if needsLoad { pending.append(event) }
                    else { await apply(event) }
                }
            case .loadFailed(let failed, let error):
                guard failed == generation else { continue }
                loadTask = nil
                for event in pending {
                    if let update = event.chatUpdate { await chat?(update) }
                }
                pending.removeAll()
                // Tried again on the next connection.
                Logger.engine.info("Engine session mirror could not load: \(String(describing: error), privacy: .public)")
            case .event(let event):
                if !needsLoad {
                    await apply(event)
                } else if loadTask != nil {
                    pending.append(event)
                } else if let update = event.chatUpdate {
                    await chat?(update)
                }
            }
        }
        eventTask.cancel()
        lifecycleTask.cancel()
        loadTask?.cancel()
    }
}

/// Holds the mirror's background task so that the mirror going away cancels it.
nonisolated final class EngineMirrorWorker: @unchecked Sendable {
    private let lock = NSLock()
    private var task: Task<Void, Never>?

    func start(_ body: @escaping @Sendable () async -> Void) {
        let task = Task.detached { await body() }
        lock.withLock {
            self.task?.cancel()
            self.task = task
        }
    }

    func cancel() {
        lock.withLock { task }?.cancel()
    }

    deinit {
        task?.cancel()
    }
}
