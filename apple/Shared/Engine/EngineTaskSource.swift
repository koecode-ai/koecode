// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

// The tasks of a project on the engine: the list `task.list` gives, page by page, kept
// current by `task.*` events, served to the board through a `TaskStore`. The engine's task is
// `KoeWire.TaskType`.

/// The rules of one project's task list on the engine: loaded with `task.list` and its
/// `seq`, then changed by the `task.*` events of that project only. The engine
/// gives the list by pages, its tasks without their long texts (`TaskItem.isWhole`): every open
/// task, and of the finished ones as many as its `wish` asks for.
nonisolated struct EngineTaskList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.taskUpsert, .taskRemoved, .taskReordered]

    /// The project, as the engine writes it (lower case).
    let scopeID: String
    private(set) var tasks: [KoeWire.TaskType] = []
    /// How many finished tasks each area has, those not in `tasks` included.
    private(set) var finished: [KoeWire.TaskAreaCount] = []
    /// What asks for the tasks that follow; nil when it has them all.
    private(set) var cursor: String?
    /// The finished tasks it loads, changed while it is followed.
    let wish: SharedFinishedWish
    /// The `seq` the loaded list is current at; nil before the first load.
    private(set) var loadedSeq: UInt64?

    init(projectId: UUID, wish: SharedFinishedWish = .init()) {
        scopeID = EngineID.wire(projectId)
        self.wish = wish
    }

    var isLoaded: Bool { loadedSeq != nil }

    mutating func load(_ tasks: [KoeWire.TaskType], seq: UInt64,
                       finished: [KoeWire.TaskAreaCount] = [], cursor: String? = nil) {
        self.tasks = tasks
        self.finished = finished
        self.cursor = cursor
        loadedSeq = seq
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineTaskList, events: AsyncStream<EngineEvent>) {
        let snapshot = try await client.loadAndFollow(
            RPCMethods.TaskList.self, .init(scope: .project, scopeID: scopeID), events: Self.eventTypes)
        var loaded = self
        loaded.load(snapshot.result.tasks, seq: snapshot.seq,
                    finished: snapshot.result.finished ?? [], cursor: snapshot.result.cursor)
        // The later pages may know of changes after the first one's `seq`: the events kept
        // meanwhile say them again, in order.
        while let next = loaded.cursor, !loaded.meetsWish {
            let page = try await client.call(
                RPCMethods.TaskList.self, .init(scope: .project, scopeID: scopeID, cursor: next))
            loaded.add(page.tasks, cursor: page.cursor)
        }
        return (loaded, snapshot.events)
    }

    /// The tasks of another page, behind those it has (a page may repeat some).
    mutating func add(_ page: [KoeWire.TaskType], cursor: String?) {
        let held = Set(tasks.map(\.id))
        tasks += page.filter { !held.contains($0.id) }
        self.cursor = cursor
    }

    /// Whether it has the finished tasks its wish asks for.
    private var meetsWish: Bool {
        let wish = wish.value
        let done = tasks.filter { EngineTaskWire.status($0.status) == .done }
        return done.count >= wish.total && done.count { wish.scope.includes(area: $0.area) } >= wish.shown
    }

    private func isOurs(_ scope: KoeWire.TaskScope, _ id: String) -> Bool {
        scope == .project && id.lowercased() == scopeID
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard let loadedSeq, event.seq > loadedSeq else { return .unchanged }
        switch event.message {
        case .taskUpsert(let upsert):
            guard isOurs(upsert.scope, upsert.scopeID) else { return .unchanged }
            let task = upsert.task, before = self
            finished = upsert.finished ?? finished
            if let index = tasks.firstIndex(where: { $0.id == task.id }) {
                tasks[index] = task
            } else {
                tasks.append(task)
            }
            return self == before ? .unchanged : .changed
        case .taskRemoved(let removed):
            guard isOurs(removed.scope, removed.scopeID) else { return .unchanged }
            let doomed = Set(removed.taskIDs)
            let before = self
            finished = removed.finished ?? finished
            tasks.removeAll { doomed.contains($0.id) }
            return self == before ? .unchanged : .changed
        case .taskReordered(let reordered):
            guard isOurs(reordered.scope, reordered.scopeID) else { return .unchanged }
            // The event carries the order of the open tasks; the others have none of their own.
            let byID = Dictionary(tasks.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
            let named = Set(reordered.taskIDs)
            guard named.isSubset(of: byID.keys) else { return .needsReload }
            let ordered = reordered.taskIDs.compactMap { byID[$0] } + tasks.filter { !named.contains($0.id) }
            guard ordered.map(\.id) != tasks.map(\.id) else { return .unchanged }
            tasks = ordered
            return .changed
        default:
            return .unchanged
        }
    }
}

/// The finished tasks a board asked for, read by each load of its list.
nonisolated final class SharedFinishedWish: Sendable, Equatable {
    private let wish = OSAllocatedUnfairLock(initialState: FinishedTasksWish())

    var value: FinishedTasksWish {
        get { wish.withLock { $0 } }
        set { wish.withLock { $0 = newValue } }
    }

    static func == (a: SharedFinishedWish, b: SharedFinishedWish) -> Bool { a === b }
}

// MARK: - Wire ↔ app

nonisolated enum EngineTaskWire {
    static func item(_ task: KoeWire.TaskType) -> TaskItem? {
        guard let id = EngineID.app(task.id) else {
            Logger.engine.error("Engine task with an id that is not a UUID: \(task.id, privacy: .public)")
            return nil
        }
        return TaskItem(id: id, title: task.title, status: status(task.status), priority: priority(task.priority),
                        createdAt: date(task.createdAt), completedAt: task.completedAt.map(date),
                        notes: task.notes, resolution: task.resolution, area: task.area,
                        leavesNotesOut: task.hasNotes == true && task.notes == nil,
                        resolutionExcerpt: task.resolution == nil ? task.resolutionExcerpt : nil)
    }

    static func items(_ tasks: [KoeWire.TaskType]) -> [TaskItem] {
        tasks.compactMap(item)
    }

    static func date(_ ms: Int64) -> Date {
        Date(timeIntervalSince1970: TimeInterval(ms) / 1000)
    }

    /// A date as the engine's milliseconds, the inverse of `date`.
    static func milliseconds(_ date: Date) -> Int64 {
        Int64((date.timeIntervalSince1970 * 1000).rounded())
    }

    /// `verified` is a finished task that the user had verified by hand.
    static func status(_ status: KoeWire.TaskStatus) -> TaskStatus {
        switch status {
        case .pending: return .pending
        case .inProgress: return .inProgress
        case .done, .verified: return .done
        case .unknown: return .pending
        }
    }

    static func status(_ status: TaskStatus) -> KoeWire.TaskStatus {
        switch status {
        case .pending: return .pending
        case .inProgress: return .inProgress
        case .done: return .done
        }
    }

    static func priority(_ priority: KoeWire.TaskPriority) -> TaskPriority {
        switch priority {
        case .high: return .high
        case .medium: return .medium
        case .none, .unknown: return .none
        }
    }

    static func priority(_ priority: TaskPriority) -> KoeWire.TaskPriority {
        switch priority {
        case .high: return .high
        case .medium: return .medium
        case .none: return .none
        }
    }
}

// MARK: - The source

/// The task list of one project on the engine, for every consumer of the app.
/// `store` is a `TaskStore` in remote mode: the board's changes show at once and go
/// to the engine as `task.*` calls, in order; the engine's list, kept current by its events,
/// then replaces it. Nothing is written to the app's `Tasks/` folder.
@MainActor @Observable
final class EngineTaskSource {
    let projectId: UUID
    private(set) var status: EngineDataStatus = .loading
    /// The last write the engine refused or could not get, localized; cleared by the next
    /// write that goes through.
    private(set) var lastWriteError: String?
    /// Whether a `task.list` has been loaded since the source started.
    private(set) var isLoaded = false

    /// The list the board reads and changes.
    @ObservationIgnored private(set) var store: TaskStore!

    @ObservationIgnored private let engine: EngineClientProvider
    @ObservationIgnored private let worker = EngineMirrorWorker()
    @ObservationIgnored private let wish = SharedFinishedWish()
    @ObservationIgnored private let reloads: AsyncStream<Void>.Continuation
    @ObservationIgnored private let writes: AsyncStream<TaskStoreAction>.Continuation
    @ObservationIgnored private var writer: Task<Void, Never>?
    @ObservationIgnored private var creation = CreationID()

    init(projectId: UUID, engine: @escaping EngineClientProvider) {
        self.projectId = projectId
        self.engine = engine
        let (reloadStream, reloads) = AsyncStream.makeStream(of: Void.self, bufferingPolicy: .bufferingNewest(1))
        self.reloads = reloads
        let (writeStream, writes) = AsyncStream.makeStream(of: TaskStoreAction.self, bufferingPolicy: .unbounded)
        self.writes = writes
        store = TaskStore(actionHandler: { [weak self] action in self?.writes.yield(action) },
                          wholeTask: { [weak self] id in try await self?.whole(id) },
                          moreFinished: { [weak self] wish in
                              self?.wish.value = wish
                              self?.reloads.yield()
                          })
        writer = Task { [weak self] in
            for await action in writeStream {
                guard let self else { return }
                await self.write(action)
            }
        }
        let rules = EngineTaskList(projectId: projectId, wish: wish)
        worker.start { [weak self] in
            await EngineMirrorLoop.run(rules, engine: engine, reloads: reloadStream) { [weak self] update in
                await self?.receive(update)
            }
        }
    }

    deinit {
        writer?.cancel()
        worker.cancel()
    }

    /// Stops following the engine (the project left it).
    func stop() {
        worker.cancel()
        writer?.cancel()
        reloads.finish()
        writes.finish()
    }

    private func receive(_ update: EngineMirrorUpdate<EngineTaskList>) {
        switch update {
        case .list(let list):
            isLoaded = true
            let items = EngineTaskWire.items(list.tasks)
            let finished = list.finished.map { FinishedTaskCount(area: $0.area, count: Int($0.count)) }
            let isPartial = list.cursor != nil
            if !store.isLoaded || store.tasks != items || store.finishedCounts != finished || store.isPartial != isPartial {
                store.applyRemoteSnapshot(items, finished: finished, isPartial: isPartial)
            }
        case .status(let status):
            // Each load ends with one, whether it came or not.
            store.finishedLoadEnded()
            if self.status != status { self.status = status }
        }
    }

    private var scopeID: String { EngineID.wire(projectId) }

    // MARK: Board actions → task.*

    /// One board action, after the store applied it optimistically. A failure reloads the
    /// engine's list, which drops the optimistic change.
    private func write(_ action: TaskStoreAction) async {
        do {
            switch action {
            case .add(let title, let area):
                _ = try await create(title: title, area: area)
            case .setRunning(let id, _):
                // The store already moved the task to its new status.
                guard let status = store.tasks.first(where: { $0.id == id })?.status else { return }
                try await update(id, status: status)
            case .setStatus(let id, let status):
                try await update(id, status: status)
            case .delete(let id):
                try await delete(id)
            case .updateTitle(let id, let title):
                try await update(id, title: title)
            case .setPriority(let id, let priority):
                try await update(id, priority: priority)
            case .updateNotes(let id, let notes):
                try await update(id, notes: notes ?? "")
            case .updateResolution(let id, let resolution):
                try await update(id, resolution: resolution ?? "")
            case .setArea(let id, let area):
                try await update(id, area: area ?? "")
            case .reorderPending(let ids):
                try await reorder(ids)
            }
            lastWriteError = nil
        } catch {
            let message = EngineDataError.message(error)
            Logger.engine.info("Engine task write failed: \(message, privacy: .public)")
            lastWriteError = L10n.engineDataWriteFailed(reason: message)
            reloads.yield()
        }
    }

    // MARK: Engine calls

    /// `task.get`: the task with its notes and its resolution, which the list leaves out.
    func whole(_ id: UUID) async throws -> TaskItem? {
        let client = try await engine()
        let result = try await client.call(RPCMethods.TaskGet.self, .init(
            scope: .project, scopeID: scopeID, taskID: EngineID.wire(id)))
        return EngineTaskWire.item(result.task)
    }

    /// `task.create`: a pending task at the end of the project's list.
    func create(title: String, area: String?, priority: TaskPriority? = nil,
                notes: String? = nil) async throws -> TaskItem {
        let client = try await engine()
        let id = creation.id(for: [title, area, priority.map { String($0.rawValue) }, notes])
        let result = try await client.call(RPCMethods.TaskCreate.self, .init(
            id: EngineID.wire(id), scope: .project, scopeID: scopeID, title: title,
            priority: priority.map(EngineTaskWire.priority), notes: notes, area: area))
        creation.done()
        guard let item = EngineTaskWire.item(result.task) else {
            throw EngineRPCError.invalidResult("task id \(result.task.id)")
        }
        return item
    }

    /// `task.update` of the fields given; blank notes, resolution or area remove them.
    @discardableResult
    func update(_ id: UUID, title: String? = nil, status: TaskStatus? = nil, priority: TaskPriority? = nil,
                notes: String? = nil, resolution: String? = nil, area: String? = nil) async throws -> TaskItem? {
        let client = try await engine()
        let result = try await client.call(RPCMethods.TaskUpdate.self, .init(
            scope: .project, scopeID: scopeID, taskID: EngineID.wire(id), title: title,
            status: status.map(EngineTaskWire.status), priority: priority.map(EngineTaskWire.priority),
            notes: notes, resolution: resolution, area: area))
        return EngineTaskWire.item(result.task)
    }

    /// `task.delete`.
    func delete(_ id: UUID) async throws {
        let client = try await engine()
        _ = try await client.call(RPCMethods.TaskDelete.self, .init(
            scope: .project, scopeID: scopeID, taskIDs: [EngineID.wire(id)]))
    }

    /// `task.reorder`: these pending tasks in this order, in their places. The engine
    /// changes nothing when an id is not a pending task: the reload puts the board back.
    func reorder(_ ids: [UUID]) async throws {
        let client = try await engine()
        let result = try await client.call(RPCMethods.TaskReorder.self, .init(
            scope: .project, scopeID: scopeID, taskIDs: ids.map(EngineID.wire)))
        if !result.reordered { reloads.yield() }
    }
}

