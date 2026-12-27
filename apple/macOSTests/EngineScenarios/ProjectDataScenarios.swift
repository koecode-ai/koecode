// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The data of a project is the engine's, for the Mac's board and the agent's MCP; the app
/// keeps no projects of its own.
/// Each test runs its own child engine with the fake claude (`ProjectDataRig`); the app's pieces are
/// built by hand, as `TestHost.isActive` leaves no `MacOSServices`.
@MainActor
extension EngineScenarios {
    // MARK: The board's tasks

    /// The engine's agent calls `create_task` through `koecode mcp`; the board's
    /// list has it in under 2 s, with its title, area and pending status, and never the
    /// app's copy.
    func testTasksTheAgentCreatesReachTheBoard() async throws {
        let rig = try await projectDataRig(script: .createTask(prefix: "Tarea:", area: "web"))
        let p = try await rig.engineProject(named: "P")
        rig.seedAppTasks(of: p.id, titles: ["copia de la app"])
        let before = FolderChecksum.file(rig.tasksFile(of: p.id))

        let tasks = rig.projectData
        let board = try XCTUnwrap(tasks.tasks(for: .project(p.id))?.store)
        let source = try XCTUnwrap(tasks.tasks(for: .project(p.id)))
        XCTAssertTrue(board === source.store)
        try await projectDataWaitUntil(10, "the first task.list") { source.status == .ready }
        XCTAssertEqual(board.tasks, [], "the app's copy is never shown")

        let session = try await rig.startAgentSession(of: p)
        let prompt = "Tarea: revisar el login"
        try await rig.send(prompt, to: session)
        var shownAt: Date?
        try await projectDataWaitUntil(30, "the agent's task on the board") {
            if shownAt == nil, board.tasks.contains(where: { $0.title == prompt }) { shownAt = Date() }
            return shownAt != nil
        }
        let agentTasks = try await rig.engineTasks(of: p.id)
        let wire = try XCTUnwrap(agentTasks.first { $0.title == prompt })
        // The engine stamps the task when the agent's call reaches it.
        let createdAt = EngineTaskWire.date(wire.createdAt)
        XCTAssertLessThan(try XCTUnwrap(shownAt).timeIntervalSince(createdAt), 2, "shown within 2 s")
        let shown = try XCTUnwrap(board.tasks.first { $0.title == prompt })
        XCTAssertEqual(shown.id, EngineID.app(wire.id))
        XCTAssertEqual(shown.area, "web")
        XCTAssertEqual(shown.status, .pending)
        let exchange = try XCTUnwrap(rig.mcpToolCalls(forPrompt: prompt).first)
        XCTAssertEqual(exchange["tool"] as? String, "create_task")
        XCTAssertNil(exchange["failure"])
        try await assertBoard(board, matchesEngineOf: p, in: rig)

        XCTAssertEqual(FolderChecksum.file(rig.tasksFile(of: p.id)), before, "Tasks/<P>.json untouched")
    }

    /// Every edit the board offers reaches `task.list`, and the board is `task.list` after
    /// each.
    func testTaskBoardEditsReachTaskList() async throws {
        let rig = try await projectDataRig()
        let p = try await rig.engineProject(named: "P")
        rig.seedAppTasks(of: p.id, titles: ["copia de la app"])
        let before = FolderChecksum.file(rig.tasksFile(of: p.id))

        let tasks = rig.projectData
        let board = try XCTUnwrap(tasks.tasks(for: .project(p.id))?.store)
        let source = try XCTUnwrap(tasks.tasks(for: .project(p.id)))
        try await projectDataWaitUntil(10, "the first task.list") { source.status == .ready }

        // Add (the board's field), one by one as a user would.
        _ = board.addTask(title: "uno", area: "web")
        try await engineTasks(of: p, in: rig, board: board, match: "uno added") { $0.map(\.title) == ["uno"] }
        _ = board.addTask(title: "dos")
        try await engineTasks(of: p, in: rig, board: board, match: "dos added") { $0.map(\.title) == ["uno", "dos"] }
        _ = board.addTask(title: "tres")
        try await engineTasks(of: p, in: rig, board: board, match: "tres added") { $0.count == 3 }
        let ids = Dictionary(uniqueKeysWithValues: board.tasks.map { ($0.title, $0.id) })
        let uno = try XCTUnwrap(ids["uno"]), dos = try XCTUnwrap(ids["dos"]), tres = try XCTUnwrap(ids["tres"])
        XCTAssertEqual(board.tasks.first { $0.id == uno }?.area, "web")

        // Move to «En curso».
        board.setStatus(uno, status: .inProgress)
        try await engineTasks(of: p, in: rig, board: board, match: "uno in progress") {
            $0.first { $0.id == EngineID.wire(uno) }?.status == .inProgress
        }
        // Change the area.
        board.setArea(dos, area: "api")
        try await engineTasks(of: p, in: rig, board: board, match: "dos in api") {
            $0.first { $0.id == EngineID.wire(dos) }?.area == "api"
        }
        // Reorder the pending ones (drag «tres» before «dos»).
        board.movePendingTasks(from: IndexSet(integer: 1), to: 0)
        try await engineTasks(of: p, in: rig, board: board, match: "tres before dos") {
            $0.filter { $0.status == .pending }.map(\.title) == ["tres", "dos"]
        }
        // Delete.
        board.deleteTask(tres)
        try await engineTasks(of: p, in: rig, board: board, match: "tres deleted") {
            !$0.contains { $0.id == EngineID.wire(tres) }
        }
        // Finish one and delete it.
        board.setStatus(uno, status: .done)
        try await engineTasks(of: p, in: rig, board: board, match: "uno done") {
            $0.first { $0.id == EngineID.wire(uno) }?.status == .done
        }
        board.deleteTask(uno)
        try await engineTasks(of: p, in: rig, board: board, match: "uno deleted") { $0.map(\.title) == ["dos"] }
        XCTAssertNil(source.lastWriteError)
        XCTAssertEqual(rig.rpcs.methods(about: p.id, prefix: "task.").filter { $0 != RPCMethods.TaskList.name },
                       ["task.create", "task.create", "task.create", "task.update", "task.update",
                        "task.reorder", "task.delete", "task.update", "task.delete"])

        XCTAssertEqual(FolderChecksum.file(rig.tasksFile(of: p.id)), before, "Tasks/<P>.json untouched")
    }

    /// A thousand tasks with long notes, far more than a frame holds: the board has them all, without
    /// their notes, which come when one is opened, and they are edited, moved and deleted as any other.
    func testTasksBoardLoadsAThousandTasksWithLongNotes() async throws {
        let rig = try await projectDataRig()
        let p = try await rig.engineProject(named: "P")
        let notes = String(repeating: "Un requisito largo, con su contexto. ", count: 80).trimmingCharacters(in: .whitespaces)
        for n in 0..<1_000 {
            _ = try await rig.client.call(RPCMethods.TaskCreate.self, .init(
                scope: .project, scopeID: EngineID.wire(p.id), title: "Tarea \(n)", notes: notes))
        }
        let source = try XCTUnwrap(rig.projectData.tasks(for: .project(p.id)))
        let board = try XCTUnwrap(source.store)
        try await projectDataWaitUntil(20, "the list") { source.status == .ready && board.isLoaded }
        XCTAssertEqual(board.tasks(withStatus: .pending).map(\.title), (0..<1_000).map { "Tarea \($0)" })
        let first = try XCTUnwrap(board.tasks.first)
        XCTAssertTrue(first.hasNotes)
        XCTAssertNil(first.notes)
        let whole = try await board.whole(first.id)
        XCTAssertEqual(whole?.notes, notes)

        board.updateTitle(first.id, title: "Otro título")
        board.setStatus(first.id, status: .inProgress)
        let second = board.tasks[1].id
        board.deleteTask(second)
        try await projectDataWaitUntil(10, "the edits on the engine") {
            let task = try await rig.client.call(RPCMethods.TaskGet.self, .init(taskID: EngineID.wire(first.id))).task
            let listed = try await rig.engineTasks(of: p.id)
            return task.title == "Otro título" && task.status == .inProgress && task.notes == notes
                && !listed.contains { $0.id == EngineID.wire(second) }
        }
        try await projectDataWaitUntil(5, "the board after them") { board.tasks.count == 999 }
        XCTAssertNil(source.lastWriteError)
    }

    /// «Finalizado» starts with the last tasks finished and shows its whole count; «Ver más» brings the
    /// next ones. A task an app of before marks as verified is one more of them.
    func testTasksBoardShowsTheLastFinishedFirstAndMoreOnRequest() async throws {
        let rig = try await projectDataRig()
        let p = try await rig.engineProject(named: "P")
        for n in 0..<230 {
            let task = try await rig.client.call(RPCMethods.TaskCreate.self, .init(
                scope: .project, scopeID: EngineID.wire(p.id), title: "Hecha \(n)")).task
            _ = try await rig.client.call(RPCMethods.TaskUpdate.self, .init(
                scope: .project, scopeID: EngineID.wire(p.id), taskID: task.id, status: n == 229 ? .verified : .done))
        }
        let source = try XCTUnwrap(rig.projectData.tasks(for: .project(p.id)))
        let board = try XCTUnwrap(source.store)
        try await projectDataWaitUntil(20, "the list") { source.status == .ready && board.isLoaded }
        let held = board.tasks(withStatus: .done)
        XCTAssertEqual(held.first?.title, "Hecha 229")
        XCTAssertLessThan(held.count, 230)
        XCTAssertEqual(held.count + board.moreFinished(in: .all), 230)
        while board.moreFinished(in: .all) > 0 {
            let before = board.tasks.count
            board.showMoreFinished(in: .all)
            try await projectDataWaitUntil(10, "more finished tasks") { board.tasks.count > before && !board.isLoadingMore }
        }
        XCTAssertEqual(board.tasks(withStatus: .done).count, 230)
    }

    /// The engine is killed and started again with the board open; the source
    /// shows it is offline, then is `task.list` again (with a task another client created
    /// while the board's client was cut off) without being rebuilt.
    func testTasksBoardComesBackAfterTheEngineRestarts() async throws {
        let rig = try await projectDataRig(reconnectDelay: .seconds(3))
        let p = try await rig.engineProject(named: "P")
        rig.seedAppTasks(of: p.id, titles: ["copia de la app"])
        let before = FolderChecksum.file(rig.tasksFile(of: p.id))
        let tasks = rig.projectData
        let board = try XCTUnwrap(tasks.tasks(for: .project(p.id))?.store)
        let source = try XCTUnwrap(tasks.tasks(for: .project(p.id)))
        try await projectDataWaitUntil(10, "the first task.list") { source.status == .ready }
        _ = board.addTask(title: "antes del corte")
        try await engineTasks(of: p, in: rig, board: board, match: "the first task") { $0.count == 1 }

        try rig.harness.kill()
        try await projectDataWaitUntil(5, "the board offline") { source.status == .offline }
        XCTAssertEqual(source.status.message, L10n.engineDataOffline)
        XCTAssertEqual(board.tasks.map(\.title), ["antes del corte"], "the engine's last list, never the app's copy")
        try rig.harness.start()

        // Another client creates a task before the board's client is back.
        let other = projectDataClient(on: rig.harness)
        let otherState = await other.connect()
        XCTAssertTrue(otherState.isConnected, "\(otherState)")
        _ = try await other.call(RPCMethods.TaskCreate.self,
                                 .init(scope: .project, scopeID: EngineID.wire(p.id), title: "durante el corte"),
                                 timeout: .seconds(5))
        let boardClientState = await rig.client.state
        XCTAssertFalse(boardClientState.isConnected, "the task was created while the board's client was cut off")

        try await projectDataWaitUntil(15, "the board back with the new task") {
            source.status == .ready && board.tasks.map(\.title) == ["antes del corte", "durante el corte"]
        }
        XCTAssertTrue(tasks.tasks(for: .project(p.id)) === source, "the same source, the view not closed")
        try await assertBoard(board, matchesEngineOf: p, in: rig)
        XCTAssertEqual(FolderChecksum.file(rig.tasksFile(of: p.id)), before, "Tasks/<P>.json untouched")
    }

    // MARK: Helpers

    /// Waits until `task.list` of P passes `condition` and the board is `task.list`.
    private func engineTasks(of project: ScenarioProject, in rig: ProjectDataRig, board: TaskStore, match what: String,
                             _ condition: @escaping ([KoeWire.TaskType]) -> Bool) async throws {
        try await projectDataWaitUntil(5, what) {
            let listed = try await rig.engineTasks(of: project.id)
            return condition(listed) && boardFields(board.tasks) == boardFields(EngineTaskWire.items(listed))
        }
    }

    private func assertBoard(_ board: TaskStore, matchesEngineOf project: ScenarioProject, in rig: ProjectDataRig,
                             file: StaticString = #filePath, line: UInt = #line) async throws {
        let listed = try await rig.engineTasks(of: project.id)
        XCTAssertEqual(boardFields(board.tasks), boardFields(EngineTaskWire.items(listed)), file: file, line: line)
    }
}

/// What the board shows of each task, ids, titles, statuses, areas: the open ones in order, then the others.
private func boardFields(_ tasks: [TaskItem]) -> [String] {
    (tasks.filter(\.isOpen) + tasks.filter { !$0.isOpen }).map { "\($0.id.uuidString)|\($0.title)|\($0.status.rawValue)|\($0.area ?? "-")" }
}

private func sortedJSON(_ value: Any) throws -> String {
    String(decoding: try JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]), as: UTF8.self)
}
