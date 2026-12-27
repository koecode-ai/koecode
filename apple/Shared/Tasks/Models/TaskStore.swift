// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Observable store for the task list of a project (or of a session without a project) with on-disk
// persistence

import Foundation
import SwiftUI
import os

private let logger = Logger.taskStore

/// The changes a remote TaskStore forwards to the engine. They all go by id: a client filters by
/// area on its side, so a reorder sends the tasks it affects, not indexes.
public enum TaskStoreAction: Equatable, Sendable {
    case add(title: String, area: String?)
    case delete(id: UUID)
    case updateTitle(id: UUID, title: String)
    case setPriority(id: UUID, priority: TaskPriority)
    case updateNotes(id: UUID, notes: String?)
    case updateResolution(id: UUID, resolution: String?)
    case setRunning(id: UUID, running: Bool)
    case setStatus(id: UUID, status: TaskStatus)
    case setArea(id: UUID, area: String?)
    /// The visible pending tasks in their new order.
    case reorderPending(ids: [UUID])
}

/// The tasks of a scope: a project, or a session without one.
///
/// It works in two ways:
///
/// 1. **Local** (`init(fileURL:)`): keeps the list in a `Tasks/*.json` file, the format of the
///    old app. Only the tests use it, to prepare what the import into the engine reads.
///
/// 2. **Remote** (`init(actionHandler:)`), on the Mac, the iPhone and the iPad: writes nothing to
///    disk. `actionHandler` forwards each change to the engine (`EngineTaskSource`), which gives
///    back the whole list, taken by `applyRemoteSnapshot(_:)`.
///
/// A reorder depends on what is shown, so it takes the visible list's `TaskAreaFilter` and leaves
/// the tasks of other areas alone.
@MainActor
@Observable
public class TaskStore {
    public private(set) var tasks: [TaskItem] = []

    /// Whether `tasks` is the list: a remote one is not until its first snapshot, and an empty
    /// `tasks` says nothing until then.
    public private(set) var isLoaded = true

    /// How many pending tasks the filter shows.
    public func pendingCount(in filter: TaskAreaFilter = .all) -> Int {
        tasks.filter { $0.status == .pending && filter.includes($0) }.count
    }

    /// How many finished tasks each area has, those not in `tasks` included. Only of a list that
    /// leaves some out (`isPartial`).
    private(set) var finishedCounts: [FinishedTaskCount] = []
    /// The engine has more finished tasks than `tasks`.
    private(set) var isPartial = false
    /// More finished tasks are on their way.
    private(set) var isLoadingMore = false

    private let fileURL: URL?

    /// The file could not be read nor moved aside: saving would destroy it.
    @ObservationIgnored private var isSavingBlocked = false

    /// When set, each change is forwarded instead of saved to disk. It applies here at once, and the
    /// snapshot the engine gives back corrects it.
    private let remoteActionHandler: ((TaskStoreAction) -> Void)?

    /// Gives a task with the texts a remote list leaves out.
    private let wholeTask: ((UUID) async throws -> TaskItem?)?

    /// Loads a remote list again with more of its finished tasks.
    private let moreFinishedHandler: ((FinishedTasksWish) -> Void)?

    /// Whether the list is the engine's: `save()` then does nothing and the changes go to
    /// `remoteActionHandler`.
    public var isRemote: Bool { remoteActionHandler != nil }

    /// A store kept in `fileURL`, loaded from it when it exists.
    public init(fileURL: URL) {
        self.fileURL = fileURL
        self.remoteActionHandler = nil
        self.wholeTask = nil
        self.moreFinishedHandler = nil
        load()
    }

    /// A store kept nowhere (previews and tests).
    public init() {
        self.fileURL = nil
        self.remoteActionHandler = nil
        self.wholeTask = nil
        self.moreFinishedHandler = nil
    }

    /// Remote store: nothing on disk, every change is forwarded to the engine.
    init(actionHandler: @escaping (TaskStoreAction) -> Void,
         wholeTask: ((UUID) async throws -> TaskItem?)? = nil,
         moreFinished: ((FinishedTasksWish) -> Void)? = nil) {
        self.fileURL = nil
        self.remoteActionHandler = actionHandler
        self.wholeTask = wholeTask
        self.moreFinishedHandler = moreFinished
        self.isLoaded = false
    }

    /// The task with its notes and its resolution; nil when there is no such task.
    public func whole(_ id: UUID) async throws -> TaskItem? {
        guard let task = tasks.first(where: { $0.id == id }) else { return nil }
        guard !task.isWhole, let wholeTask else { return task }
        return try await wholeTask(id)
    }

    // MARK: - Finished tasks, the last ones first

    /// How many finished tasks of `scope` are in `tasks`.
    private func finishedHeld(in scope: TaskBoardScope) -> Int {
        tasks.count { $0.status == .done && scope.includes(area: $0.area) }
    }

    /// How many finished tasks of `scope` are not in `tasks`: «Ver más» brings them.
    func moreFinished(in scope: TaskBoardScope) -> Int {
        guard isPartial else { return 0 }
        let all = finishedCounts.reduce(0) { scope.includes(area: $1.area) ? $0 + $1.count : $0 }
        return max(0, all - finishedHeld(in: scope))
    }

    /// Whether `scope` has finished tasks further on than the loaded ones, and too few to start with.
    func lacksFinished(in scope: TaskBoardScope) -> Bool {
        finishedHeld(in: scope) < FinishedTasksWish.step && moreFinished(in: scope) > 0
    }

    /// Loads `FinishedTasksWish.step` more finished tasks of `scope`, keeping the others.
    func showMoreFinished(in scope: TaskBoardScope) {
        loadFinished(in: scope, shown: finishedHeld(in: scope) + FinishedTasksWish.step)
    }

    /// Loads the first finished tasks of `scope`.
    func showFirstFinished(in scope: TaskBoardScope) {
        loadFinished(in: scope, shown: FinishedTasksWish.step)
    }

    private func loadFinished(in scope: TaskBoardScope, shown: Int) {
        guard let moreFinishedHandler else { return }
        isLoadingMore = true
        moreFinishedHandler(.init(total: max(FinishedTasksWish.step, finishedHeld(in: .all)), scope: scope, shown: shown))
    }

    /// The load `showMoreFinished` asked for ended, with the list or without it.
    func finishedLoadEnded() {
        if isLoadingMore { isLoadingMore = false }
    }

    /// The areas of every task, those of the finished ones not in `tasks` too.
    var taskAreas: [String] { tasks.compactMap(\.area) + finishedCounts.compactMap(\.area) }

    // MARK: - CRUD

    /// Returns the new task's id (nil in remote mode: the engine creates it and
    /// gives the area of the session the operation came from).
    @discardableResult
    public func addTask(title: String, area: String? = nil) -> UUID? {
        if let handler = remoteActionHandler {
            // The engine gives the task its id: it shows when the snapshot arrives.
            handler(.add(title: title, area: area))
            return nil
        }
        let task = TaskItem(title: title, area: area)
        tasks.append(task)
        save()
        return task.id
    }

    /// Sets the status directly (agent via MCP, a drag between columns).
    public func setStatus(_ id: UUID, status: TaskStatus) {
        guard let task = tasks.first(where: { $0.id == id }), task.status != status else { return }
        applyStatus(id, status)
        if let handler = remoteActionHandler {
            handler(.setStatus(id: id, status: status))
            return
        }
        save()
    }

    private func applyStatus(_ id: UUID, _ status: TaskStatus) {
        guard let index = tasks.firstIndex(where: { $0.id == id }) else { return }
        tasks[index].status = status
        tasks[index].completedAt = status == .done ? tasks[index].completedAt ?? Date() : nil
    }

    public func deleteTask(_ id: UUID) {
        if let handler = remoteActionHandler {
            tasks.removeAll { $0.id == id }
            handler(.delete(id: id))
            return
        }
        tasks.removeAll { $0.id == id }
        save()
    }

    public func updateTitle(_ id: UUID, title: String) {
        guard let index = tasks.firstIndex(where: { $0.id == id }) else { return }
        tasks[index].title = title
        if let handler = remoteActionHandler {
            handler(.updateTitle(id: id, title: title))
            return
        }
        save()
    }

    public func setPriority(_ id: UUID, priority: TaskPriority) {
        guard let index = tasks.firstIndex(where: { $0.id == id }) else { return }
        tasks[index].priority = priority
        if let handler = remoteActionHandler {
            handler(.setPriority(id: id, priority: priority))
            return
        }
        save()
    }

    public func updateNotes(_ id: UUID, notes: String?) {
        guard let index = tasks.firstIndex(where: { $0.id == id }) else { return }
        let trimmed = notes?.trimmingCharacters(in: .whitespacesAndNewlines)
        let sanitized: String? = (trimmed?.isEmpty ?? true) ? nil : trimmed
        tasks[index].notes = sanitized
        tasks[index].leavesNotesOut = false
        if let handler = remoteActionHandler {
            handler(.updateNotes(id: id, notes: sanitized))
            return
        }
        save()
    }

    public func updateResolution(_ id: UUID, resolution: String?) {
        guard let index = tasks.firstIndex(where: { $0.id == id }) else { return }
        let trimmed = resolution?.trimmingCharacters(in: .whitespacesAndNewlines)
        let sanitized: String? = (trimmed?.isEmpty ?? true) ? nil : trimmed
        tasks[index].resolution = sanitized
        tasks[index].resolutionExcerpt = nil
        if let handler = remoteActionHandler {
            handler(.updateResolution(id: id, resolution: sanitized))
            return
        }
        save()
    }

    /// Moves the task to another area of the project (nil or blank = general).
    public func setArea(_ id: UUID, area: String?) {
        guard let index = tasks.firstIndex(where: { $0.id == id }) else { return }
        let normalized = TaskItem.normalizedArea(area)
        guard tasks[index].area != normalized else { return }
        tasks[index].area = normalized
        if let handler = remoteActionHandler {
            handler(.setArea(id: id, area: normalized))
            return
        }
        save()
    }

    /// The agent started (`true`) or stopped (`false`) working on the task:
    /// in progress ↔ pending. A finished task is left alone.
    public func setRunning(_ id: UUID, running: Bool) {
        guard let index = tasks.firstIndex(where: { $0.id == id }) else { return }
        let current = tasks[index].status
        let target: TaskStatus
        switch (running, current) {
        case (true, .pending): target = .inProgress
        case (false, .inProgress): target = .pending
        default: return
        }
        applyStatus(id, target)
        if let handler = remoteActionHandler {
            handler(.setRunning(id: id, running: running))
            return
        }
        save()
    }

    /// The tasks of a board's column: the pending ones by priority, then manual order; the
    /// finished ones, the last finished first.
    public func tasks(withStatus status: TaskStatus) -> [TaskItem] {
        let column = tasks.filter { $0.status == status }
        switch status {
        case .pending: return pendingTasks()
        case .inProgress: return column
        case .done:
            return column.sorted { ($0.completedAt ?? $0.createdAt) > ($1.completedAt ?? $1.createdAt) }
        }
    }

    /// Pending tasks as the list shows them: by priority, then manual order.
    public func pendingTasks(in filter: TaskAreaFilter = .all) -> [TaskItem] {
        tasks
            .filter { $0.status == .pending && filter.includes($0) }
            .sorted { $0.priority.rawValue < $1.priority.rawValue }
    }

    /// The colour of the tasks' badge, on every app: red with any high-priority pending task,
    /// orange when the highest is medium, green otherwise.
    public func pendingBadgeColor(in filter: TaskAreaFilter = .all) -> Color {
        let priorities = Set(pendingTasks(in: filter).map(\.priority))
        if priorities.contains(.high) { return TaskPriority.high.color }
        if priorities.contains(.medium) { return TaskPriority.medium.color }
        return .green
    }

    /// Reorders the visible pending tasks (indexes into `pendingTasks(in:)`);
    /// hidden tasks of other areas keep their places.
    public func movePendingTasks(from source: IndexSet, to destination: Int, in filter: TaskAreaFilter = .all) {
        let slots = tasks.indices.filter { tasks[$0].status == .pending && filter.includes(tasks[$0]) }
        var visible = pendingTasks(in: filter)
        let items = source.sorted().reversed().map { visible.remove(at: $0) }.reversed()
        visible.insert(contentsOf: items, at: min(destination, visible.count))
        for (slot, task) in zip(slots, visible) {
            tasks[slot] = task
        }
        if let handler = remoteActionHandler {
            handler(.reorderPending(ids: visible.map(\.id)))
            return
        }
        save()
    }

    /// Puts these pending tasks in this order, in the places they already
    /// occupy; the other tasks keep theirs. Applies a remote reorder.
    public func reorderPending(ids: [UUID]) {
        let wanted = Set(ids)
        let slots = tasks.indices.filter { tasks[$0].status == .pending && wanted.contains(tasks[$0].id) }
        let byId = Dictionary(uniqueKeysWithValues: slots.map { (tasks[$0].id, tasks[$0]) })
        let ordered = ids.compactMap { byId[$0] }
        guard ordered.count == slots.count else { return }
        for (slot, task) in zip(slots, ordered) {
            tasks[slot] = task
        }
        // The Mac's list of a project is remote too: the engine reorders it.
        if let handler = remoteActionHandler {
            handler(.reorderPending(ids: ids))
            return
        }
        save()
    }

    // MARK: - Persistence

    private func save() {
        guard let fileURL else { return }
        guard !isSavingBlocked else {
            logger.error("Not saving tasks over unreadable \(fileURL.path, privacy: .public)")
            return
        }

        do {
            let dir = fileURL.deletingLastPathComponent()
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)

            let data = try JSONEncoder().encode(tasks)
            try data.write(to: fileURL, options: .atomic)
        } catch {
            logger.error("Error saving tasks: \(error, privacy: .public)")
        }
    }

    private func load() {
        guard let fileURL, FileManager.default.fileExists(atPath: fileURL.path) else { return }

        do {
            let data = try Data(contentsOf: fileURL)
            tasks = try JSONDecoder().decode([TaskItem].self, from: data)
            logger.debug("Loaded \(self.tasks.count) tasks")
        } catch {
            logger.error("Error loading tasks from \(fileURL.path, privacy: .public): \(error, privacy: .public)")
            setAsideUnreadableFile(fileURL)
        }
    }

    /// The list starts empty, and its next save would overwrite the file: it
    /// is renamed first so the tasks can still be recovered by hand. If that
    /// fails too, nothing is saved over it.
    private func setAsideUnreadableFile(_ url: URL) {
        let aside = Self.corruptFileURL(for: url, at: Date())
        do {
            try FileManager.default.moveItem(at: url, to: aside)
            logger.error("Moved unreadable task file to \(aside.path, privacy: .public)")
        } catch {
            isSavingBlocked = true
            logger.error("Could not move unreadable task file \(url.path, privacy: .public): \(error, privacy: .public)")
        }
    }

    /// `<name>.corrupt-<yyyyMMdd-HHmmss>.json`, next to the original.
    static func corruptFileURL(for url: URL, at date: Date) -> URL {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = TimeZone.current
        formatter.dateFormat = "yyyyMMdd-HHmmss"
        let stem = url.deletingPathExtension().lastPathComponent
        return url.deletingLastPathComponent()
            .appendingPathComponent("\(stem).corrupt-\(formatter.string(from: date)).json")
    }

    // MARK: - Remote Sync

    /// Replaces the list with the engine's, without calling `remoteActionHandler` or saving.
    ///
    /// `finished` and `isPartial`: what the list leaves out of its finished tasks.
    func applyRemoteSnapshot(_ tasks: [TaskItem], finished: [FinishedTaskCount] = [], isPartial: Bool = false) {
        self.tasks = tasks
        finishedCounts = finished
        self.isPartial = isPartial
        isLoaded = true
    }
}
