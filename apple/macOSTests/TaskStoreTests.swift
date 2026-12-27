// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Task files are never lost: an unreadable list is set aside before the
// store writes, and the legacy migration retries the folders it could not read.
// The tasks' badge takes the colour of the most urgent pending task.

import Testing
import Foundation
import SwiftUI
@testable import KoeCode

@MainActor
@Suite("TaskStore persistence Tests")
struct TaskStorePersistenceTests {

    private func makeDirectory() throws -> URL {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("TaskStoreTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        return url
    }

    private func corruptFiles(in directory: URL) throws -> [String] {
        try FileManager.default.contentsOfDirectory(atPath: directory.path)
            .filter { $0.hasPrefix("tasks.corrupt-") && $0.hasSuffix(".json") }
    }

    @Test("Un fichero ilegible se aparta antes de que se escriba encima")
    func unreadableFileIsSetAside() throws {
        let directory = try makeDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let file = directory.appendingPathComponent("tasks.json")
        let garbage = Data("{ not a task list".utf8)
        try garbage.write(to: file)

        let store = TaskStore(fileURL: file)
        #expect(store.tasks.isEmpty)
        #expect(!FileManager.default.fileExists(atPath: file.path))
        let aside = try corruptFiles(in: directory)
        #expect(aside.count == 1)

        store.addTask(title: "new")

        #expect(TaskStore(fileURL: file).tasks.map(\.title) == ["new"])
        let kept = try Data(contentsOf: directory.appendingPathComponent(aside[0]))
        #expect(kept == garbage)
    }

    @Test("Un fichero legible no se aparta")
    func readableFileStays() throws {
        let directory = try makeDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let file = directory.appendingPathComponent("tasks.json")
        try JSONEncoder().encode([TaskItem(title: "a")]).write(to: file)

        #expect(TaskStore(fileURL: file).tasks.map(\.title) == ["a"])
        #expect(try corruptFiles(in: directory).isEmpty)
    }

    @Test("Una tarea verificada de un fichero de antes es una finalizada")
    func verifiedOfBeforeIsDone() throws {
        let directory = try makeDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let file = directory.appendingPathComponent("tasks.json")
        let id = UUID()
        let old = """
        [{"id":"\(id.uuidString)","title":"a","status":2,"priority":3,"createdAt":0,"completedAt":10,"verifiedAt":20}]
        """
        try Data(old.utf8).write(to: file)

        let task = try #require(TaskStore(fileURL: file).tasks.first)
        #expect(task.id == id)
        #expect(task.status == .done)
        #expect(task.completedAt == Date(timeIntervalSinceReferenceDate: 10))
        #expect(try corruptFiles(in: directory).isEmpty)
        #expect(try Data(contentsOf: file) == Data(old.utf8), "reading does not write it again")
    }

    @Test("Nombre del fichero apartado")
    func corruptFileName() {
        let url = URL(fileURLWithPath: "/tmp/Tasks/ABC.json")
        let aside = TaskStore.corruptFileURL(for: url, at: Date())
        let name = aside.lastPathComponent
        #expect(aside.deletingLastPathComponent().path == "/tmp/Tasks")
        #expect(name.hasPrefix("ABC.corrupt-"))
        #expect(name.hasSuffix(".json"))
        // yyyyMMdd-HHmmss
        #expect(name.count == "ABC.corrupt-".count + 15 + ".json".count)
    }
}

@MainActor
@Suite("TaskStore pending badge Tests")
struct TaskStorePendingBadgeTests {
    private func store(_ tasks: [TaskItem]) -> TaskStore {
        let store = TaskStore(actionHandler: { _ in })
        store.applyRemoteSnapshot(tasks)
        return store
    }

    @Test("The badge takes the colour of the most urgent pending task")
    func colourFollowsTheMostUrgentPendingTask() {
        #expect(store([TaskItem(title: "a"), TaskItem(title: "b", priority: .high)]).pendingBadgeColor() == .red)
        #expect(store([TaskItem(title: "a", priority: .medium)]).pendingBadgeColor() == .orange)
        #expect(store([TaskItem(title: "a")]).pendingBadgeColor() == .green)
    }

    @Test("Only pending tasks in the filter's area count")
    func onlyPendingTasksOfTheAreaCount() {
        let tasks = store([
            TaskItem(title: "done", status: .done, priority: .high),
            TaskItem(title: "web", priority: .high, area: "web"),
            TaskItem(title: "app", area: "app"),
        ])
        #expect(tasks.pendingBadgeColor(in: TaskAreaFilter(area: "app")) == .green)
        #expect(tasks.pendingCount(in: TaskAreaFilter(area: "app")) == 1)
        #expect(tasks.pendingBadgeColor() == .red)
    }
}
