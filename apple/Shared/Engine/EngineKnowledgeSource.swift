// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

// A knowledge base on the engine, a project's or the global one: the
// entries `knowledge.list` gives, kept current by `knowledge.*` events, and the
// browser's actions as `knowledge.*` calls. The Mac and the iPhone both read it through
// `EngineProjectData`.
// The app's types (`KnowledgeEntry`, `KnowledgeKind`, `KnowledgeScope`) shadow KoeWire's
// here; the engine's are written `KoeWire.…`.

/// The rules of one scope's knowledge list on the engine: loaded with `knowledge.list` and
/// its `seq`, then changed by the `knowledge.*` events of that scope only.
nonisolated struct EngineKnowledgeList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.knowledgeUpsert, .knowledgeRemoved]

    let wireScope: KoeWire.KnowledgeScope
    /// The project, as the engine writes it (lower case); nil for the global scope.
    let projectID: String?
    private(set) var entries: [KoeWire.KnowledgeEntry] = []
    private(set) var loadedSeq: UInt64?

    init(scope: KnowledgeScope) {
        (wireScope, projectID) = scope.engineWire
    }

    mutating func load(_ entries: [KoeWire.KnowledgeEntry], seq: UInt64) {
        self.entries = entries
        loadedSeq = seq
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineKnowledgeList, events: AsyncStream<EngineEvent>) {
        let snapshot = try await client.loadAndFollow(
            RPCMethods.KnowledgeList.self, .init(scope: wireScope, projectID: projectID), events: Self.eventTypes)
        var loaded = self
        loaded.load(snapshot.result.entries, seq: snapshot.seq)
        return (loaded, snapshot.events)
    }

    private func isOurs(_ scope: KoeWire.KnowledgeScope, _ id: String?) -> Bool {
        scope == wireScope && (projectID == nil || id?.lowercased() == projectID)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard let loadedSeq, event.seq > loadedSeq else { return .unchanged }
        switch event.message {
        case .knowledgeUpsert(let upsert):
            guard isOurs(upsert.scope, upsert.projectID) else { return .unchanged }
            let entry = upsert.entry
            if let index = entries.firstIndex(where: { $0.id.lowercased() == entry.id.lowercased() }) {
                guard entries[index] != entry else { return .unchanged }
                entries[index] = entry
            } else {
                entries.append(entry)
            }
            return .changed
        case .knowledgeRemoved(let removed):
            guard isOurs(removed.scope, removed.projectID) else { return .unchanged }
            let before = entries.count
            entries.removeAll { $0.id.lowercased() == removed.entryID.lowercased() }
            return entries.count == before ? .unchanged : .changed
        default:
            return .unchanged
        }
    }
}

/// What to change when saving; nil fields keep the current value.
nonisolated struct KnowledgeDraft: Sendable {
    var id: UUID?
    /// The id of a new entry (no `id`), when the editor made it.
    var newId: UUID?
    var kind: KnowledgeKind?
    var slug: String?
    var title: String?
    var summary: String?
    var tags: [String]?
    var body: String?
}

nonisolated extension KnowledgeScope {
    /// The scope as `knowledge.*` names it.
    var engineWire: (scope: KoeWire.KnowledgeScope, projectID: String?) {
        switch self {
        case .global: return (.global, nil)
        case .project(let id): return (.project, EngineID.wire(id))
        }
    }
}

// MARK: - The calls

/// The `knowledge.*` calls of one scope, with the engine's entries made the app's.
struct EngineKnowledgeCalls {
    let scope: KnowledgeScope
    /// How long each call waits; nil is the client's own limit.
    var timeout: Duration?

    private var wire: (scope: KoeWire.KnowledgeScope, projectID: String?) {
        scope.engineWire
    }

    private func entry(_ wire: KoeWire.KnowledgeEntry) throws -> KnowledgeEntry {
        guard let entry = EngineKnowledgeWire.entry(wire) else {
            throw EngineRPCError.invalidResult("knowledge entry \(wire.id)")
        }
        return entry
    }

    /// `knowledge.list`, sorted as the browser lists it.
    func list(_ client: EngineClient) async throws -> [KnowledgeEntry] {
        let result = try await client.call(RPCMethods.KnowledgeList.self,
                                           .init(scope: wire.scope, projectID: wire.projectID), timeout: timeout)
        return EngineKnowledgeWire.sorted(result.entries)
    }

    /// `knowledge.get`: the entry with its body and attached files.
    func get(_ id: UUID, _ client: EngineClient) async throws -> (entry: KnowledgeEntry, content: KnowledgeEntryContent) {
        let result = try await client.call(RPCMethods.KnowledgeGet.self, .init(
            scope: wire.scope, projectID: wire.projectID, entryID: EngineID.wire(id)), timeout: timeout)
        return (try entry(result.entry), KnowledgeEntryContent(body: result.body, files: result.files))
    }

    /// `knowledge.save`: creates the entry (no id) or changes the fields given. The engine
    /// records it as the user's and reviewed.
    func save(_ draft: KnowledgeDraft, _ client: EngineClient) async throws -> KnowledgeEntry {
        let result = try await client.call(RPCMethods.KnowledgeSave.self, .init(
            id: draft.newId.map(EngineID.wire), scope: wire.scope, projectID: wire.projectID, entryID: draft.id.map(EngineID.wire),
            kind: draft.kind.map(EngineKnowledgeWire.kind), slug: draft.slug, title: draft.title,
            description: draft.summary, tags: draft.tags, body: draft.body), timeout: timeout)
        return try entry(result.entry)
    }

    /// `knowledge.set_kind`: procedure ↔ note, keeping author and review mark.
    func setKind(_ id: UUID, _ kind: KnowledgeKind, _ client: EngineClient) async throws -> KnowledgeEntry {
        let result = try await client.call(RPCMethods.KnowledgeSetKind.self, .init(
            scope: wire.scope, projectID: wire.projectID, entryID: EngineID.wire(id),
            kind: EngineKnowledgeWire.kind(kind)), timeout: timeout)
        return try entry(result.entry)
    }

    /// `knowledge.mark_reviewed`.
    func markReviewed(_ id: UUID, _ client: EngineClient) async throws -> KnowledgeEntry {
        let result = try await client.call(RPCMethods.KnowledgeMarkReviewed.self, .init(
            scope: wire.scope, projectID: wire.projectID, entryID: EngineID.wire(id)), timeout: timeout)
        return try entry(result.entry)
    }

    /// `knowledge.delete`: the engine moves it to its own trash, not macOS's.
    func delete(_ id: UUID, _ client: EngineClient) async throws {
        _ = try await client.call(RPCMethods.KnowledgeDelete.self, .init(
            scope: wire.scope, projectID: wire.projectID, entryID: EngineID.wire(id)), timeout: timeout)
    }
}

// MARK: - The source

/// One knowledge base on the engine (a project's or the global one) for the browser.
/// What the user saves goes through the engine as theirs and reviewed (the engine makes every
/// client's save the user's).
@MainActor @Observable
final class EngineKnowledgeSource {
    let scope: KnowledgeScope
    private(set) var status: EngineDataStatus = .loading
    /// Sorted by title, as the browser lists them.
    private(set) var entries: [KnowledgeEntry] = []
    /// Whether a `knowledge.list` has been loaded since the source started.
    private(set) var isLoaded = false

    @ObservationIgnored private let engine: EngineClientProvider
    /// The iPhone's host: false while it is known to be disconnected, so an action fails at
    /// once, and each call waits `engineRequestTimeout` (the rules of `EngineCalling`). Nil on
    /// the Mac, whose engine is local.
    @ObservationIgnored private let hostIsConnected: (@MainActor () -> Bool)?
    @ObservationIgnored private let worker = EngineMirrorWorker()
    @ObservationIgnored private let reloads: AsyncStream<Void>.Continuation
    /// Bodies by entry, valid for the `updatedAt` they were read at.
    @ObservationIgnored private var bodies: [UUID: (updatedAt: Date, content: KnowledgeEntryContent)] = [:]

    init(scope: KnowledgeScope, engine: @escaping EngineClientProvider,
         hostIsConnected: (@MainActor () -> Bool)? = nil) {
        self.scope = scope
        self.engine = engine
        self.hostIsConnected = hostIsConnected
        let (reloadStream, reloads) = AsyncStream.makeStream(of: Void.self, bufferingPolicy: .bufferingNewest(1))
        self.reloads = reloads
        let rules = EngineKnowledgeList(scope: scope)
        worker.start { [weak self] in
            await EngineMirrorLoop.run(rules, engine: engine, reloads: reloadStream) { [weak self] update in
                await self?.receive(update)
            }
        }
    }

    deinit {
        worker.cancel()
    }

    /// Stops following the engine (the project was deleted).
    func stop() {
        worker.cancel()
        reloads.finish()
    }

    /// Loads the list again (the browser's «retry»).
    func reload() {
        reloads.yield()
    }

    #if DEBUG
    /// The screenshot demo's list, with no engine behind it.
    func showForDemo(_ fresh: [KnowledgeEntry]) {
        isLoaded = true
        replace(with: fresh)
    }
    #endif

    func entry(_ id: UUID) -> KnowledgeEntry? {
        entries.first { $0.id == id }
    }

    private func receive(_ update: EngineMirrorUpdate<EngineKnowledgeList>) {
        switch update {
        case .list(let list):
            isLoaded = true
            replace(with: EngineKnowledgeWire.sorted(list.entries))
        case .status(let status):
            if self.status != status { self.status = status }
        }
    }

    private func replace(with fresh: [KnowledgeEntry]) {
        guard fresh != entries else { return }
        entries = fresh
    }

    /// What a write returned, shown at once; the engine's event brings the same.
    @discardableResult
    private func stored(_ entry: KnowledgeEntry) -> KnowledgeEntry {
        var fresh = entries.filter { $0.id != entry.id }
        fresh.append(entry)
        replace(with: fresh.sorted { $0.title.localizedCaseInsensitiveCompare($1.title) == .orderedAscending })
        return entry
    }

    private var calls: EngineKnowledgeCalls {
        EngineKnowledgeCalls(scope: scope, timeout: hostIsConnected == nil ? nil : engineRequestTimeout)
    }

    // MARK: Engine calls

    /// The scope's entries as the engine has them now (`knowledge.list`).
    func list() async throws -> [KnowledgeEntry] {
        try await calls.list(engine())
    }

    /// `knowledge.get`: the entry with its body and attached files.
    func get(_ id: UUID) async throws -> (entry: KnowledgeEntry, body: String, files: [String]) {
        let found = try await calls.get(id, engine())
        return (found.entry, found.content.body, found.content.files)
    }

    @discardableResult
    func save(_ draft: KnowledgeDraft) async throws -> KnowledgeEntry {
        stored(try await calls.save(draft, engine()))
    }

    @discardableResult
    func setKind(_ id: UUID, _ kind: KnowledgeKind) async throws -> KnowledgeEntry {
        stored(try await calls.setKind(id, kind, engine()))
    }

    @discardableResult
    func markReviewed(_ id: UUID) async throws -> KnowledgeEntry {
        stored(try await calls.markReviewed(id, engine()))
    }

    func delete(_ id: UUID) async throws {
        try await calls.delete(id, engine())
        bodies.removeValue(forKey: id)
        replace(with: entries.filter { $0.id != id })
    }

    // MARK: The browser

    /// The browser's actions (the Mac's Contexto tab), with their
    /// errors worded for the user.
    var actions: KnowledgeActions {
        KnowledgeActions(
            load: { [self] id in
                // Read again only when the entry changed since.
                let updatedAt = entry(id)?.updatedAt
                if let cached = bodies[id], cached.updatedAt == updatedAt { return cached.content }
                let found = try await userFacing { try await get(id) }
                let content = KnowledgeEntryContent(body: found.body, files: found.files)
                if let updatedAt { bodies[id] = (updatedAt, content) }
                return content
            },
            save: { [self] edit in
                try await userFacing {
                    try await save(KnowledgeDraft(id: edit.id, newId: edit.newId, kind: edit.kind, slug: edit.slug, title: edit.title,
                                                  summary: edit.summary, tags: edit.tags, body: edit.body))
                }
            },
            setKind: { [self] id, kind in
                _ = try await userFacing { try await setKind(id, kind) }
            },
            markReviewed: { [self] id in
                _ = try await userFacing { try await markReviewed(id) }
            },
            delete: { [self] id in
                try await userFacing { try await delete(id) }
            }
        )
    }

    /// What the browser shows instead of the list when the engine could not give one yet
    /// (connecting shows as `EngineDataStatusBanner`).
    var listStatus: KnowledgeListStatus? {
        guard !isLoaded else { return nil }
        switch status {
        case .ready, .loading: return nil
        case .offline, .projectUnknown, .failed:
            return .failed(listFailureMessage, retry: { [weak self] in self?.reload() })
        }
    }

    /// The iPhone words a list it could not get as it words the entries: the Mac it is
    /// connected to, not the engine behind it.
    private var listFailureMessage: String {
        guard let hostIsConnected else { return status.message ?? L10n.engineDataOffline }
        if !hostIsConnected() { return L10n.knowledgeRemoteNoConnection }
        switch status {
        case .failed(let reason), .projectUnknown(let reason): return reason
        default: return L10n.knowledgeRemoteNoResponse
        }
    }

    private func userFacing<T>(_ work: () async throws -> T) async throws -> T {
        if hostIsConnected?() == false { throw KnowledgeUIError(message: L10n.knowledgeRemoteNoConnection) }
        do {
            return try await work()
        } catch let error as KnowledgeUIError {
            throw error
        } catch {
            throw KnowledgeUIError(message: userMessage(error))
        }
    }

    /// The iPhone words a timeout and an entry it cannot show as its other remote tabs do.
    private func userMessage(_ error: Error) -> String {
        if hostIsConnected != nil, let rpcError = error as? EngineRPCError {
            switch rpcError {
            case .timedOut: return L10n.knowledgeRemoteNoResponse
            case .invalidResult: return L10n.knowledgeRemoteInvalidRequest
            default: break
            }
        }
        return Self.userMessage(error)
    }

    /// An engine error worded for the user.
    static func userMessage(_ error: Error) -> String {
        EngineKnowledgeWire.userMessage(error)
    }
}
