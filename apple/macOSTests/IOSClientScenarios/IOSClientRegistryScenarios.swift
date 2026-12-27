// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The tabs through `HostConnection`'s registries: what each registry
/// shows is compared with the engine's list rpc, read over a second connection. This file
/// imports KoeWire: the app's plan and task types shadow KoeWire's.
extension IOSClientScenarios {
    /// The project's store has the tasks of `task.list`, one another client
    /// creates shows within 2 s, and after each action of the store (add, change status, change
    /// area, reorder the pending ones, delete several) `task.list` and the store agree in ids,
    /// titles, statuses, areas and order.
    @MainActor
    func testTasksFollowTheEngineAndTakeTheStoreActions() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "tasks other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Tareas", on: engine, with: other)
        let projectID = try XCTUnwrap(EngineID.app(project.id))
        for title in ["primera", "segunda", "tercera"] {
            _ = try await createTask(title, area: "app", in: project, with: other)
        }

        let connection = try hostConnection(engine, paired, appState: AppState())
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        let store = connection.projectData.taskStore(for: .project(projectID))

        func agree(_ seconds: Double, _ what: String, also: @escaping @MainActor ([TaskRow]) -> Bool = { _ in true })
            async throws {
            var shown = "", listed = ""
            do {
                try await waitUntil(seconds, what) {
                    let list = try await self.taskRows(of: project, with: other)
                    let rows = store.tasks.map(TaskRow.init)
                    shown = "\(rows)"
                    listed = "\(list)"
                    return rows == list && also(list)
                }
            } catch {
                throw IOSScenarioFailure("\(error)\n  store: \(shown)\n  task.list: \(listed)")
            }
        }

        try await agree(5, "the store has task.list") { $0.count == 3 }

        let created = try await createTask("de otro cliente", area: nil, in: project, with: other)
        try await agree(2, "another client's task in the store") { rows in rows.contains { $0.id == created.id } }

        _ = store.addTask(title: "añadida", area: "web")
        try await agree(5, "added") { $0.contains { $0.title == "añadida" && $0.area == "web" } }

        let first = try XCTUnwrap(store.tasks.first { $0.title == "primera" }).id
        store.setStatus(first, status: .inProgress)
        try await agree(5, "status changed") { $0.first { $0.id == first }?.status == .inProgress }

        let second = try XCTUnwrap(store.tasks.first { $0.title == "segunda" }).id
        store.setArea(second, area: "docs")
        try await agree(5, "area changed") { $0.first { $0.id == second }?.area == "docs" }

        let pending = store.pendingTasks().map(\.id)
        XCTAssertGreaterThan(pending.count, 2)
        let reordered = Array(pending.reversed())
        store.reorderPending(ids: reordered)
        try await agree(5, "pending reordered") { rows in
            rows.filter { $0.status == .pending }.map(\.id) == reordered
        }

        let doomed: Set<UUID> = [second, created.id]
        for id in doomed { store.deleteTask(id) }
        try await agree(5, "several deleted") { rows in rows.allSatisfy { !doomed.contains($0.id) } }
        XCTAssertNil(connection.projectData.tasks(for: projectID).lastWriteError)
    }

    /// Subscribed to P, the board has the plans of `plan.list` with the detail of
    /// `plan.get`; a plan of steps the engine's agent creates (and its steps changed)
    /// shows within 2 s; the tab's commands that launch no agents (archive, delete) reach
    /// `plan.get`.
    @MainActor
    func testPlanBoardFollowsTheEngineAndTakesTheTabCommands() async throws {
        let engine = try await startPlanEngine()
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "plan other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Plan", on: engine, with: other)
        let projectID = try XCTUnwrap(EngineID.app(project.id))
        let agent = try await createSession("agente", in: project, with: other)
        let firstPlan = try await createPlan("Primer plan", by: agent, in: project, with: other)

        let connection = try hostConnection(engine, paired, appState: AppState())
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        let boards = connection.projectData
        boards.holdPlans(projectID)

        func agree(_ seconds: Double, _ what: String, also: @escaping @MainActor ([KoeCode.Plan]) -> Bool = { _ in true })
            async throws {
            var shown = "", listed = ""
            do {
                try await waitUntil(seconds, what) {
                    let engineSide = try await self.plans(of: project, with: other)
                    let board = boards.loadedPlans(of: projectID)?.boardData().plans ?? []
                    shown = "\(board.map(PlanRow.init))"
                    listed = "\(engineSide.map(PlanRow.init))"
                    return board.map(PlanRow.init) == engineSide.map(PlanRow.init) && also(board)
                }
            } catch {
                throw IOSScenarioFailure("\(error)\n  board: \(shown)\n  plan.list/get: \(listed)")
            }
        }

        try await agree(5, "the board has plan.list and plan.get") { $0.count == 1 }

        let secondPlan = try await createPlan("Segundo plan", by: agent, in: project, with: other)
        try await agree(2, "the agent's second plan on the board") { $0.contains { $0.id == secondPlan } }

        let actions = boards.plans(for: projectID).boardActions()
        try actions.archive(firstPlan)
        try await waitUntil(5, "plan.get says archived") {
            try await self.fetchPlan(firstPlan, with: other)?.status == .archived
        }
        try await agree(2, "the board shows it archived") { $0.first { $0.id == firstPlan }?.status == .archived }

        // A step added to the one open plan: its upsert carries that step alone and the ids of all of them.
        let added = "\(Self.addStepPrefix) Segundo paso"
        try await sendPrompt(added, to: agent, with: other)
        try await agree(5, "the new step on the board") { plans in
            plans.first { $0.id == secondPlan }?.steps?.map(\.title) == [Self.firstStepTitle, added]
        }

        try actions.delete(secondPlan)
        try await agree(5, "deleted from the engine and the board") { plans in !plans.contains { $0.id == secondPlan } }
        XCTAssertNil(boards.loadedPlans(of: projectID)?.boardData().remoteError)
    }

    /// For a session of P, what the registry lists and reads is what is on disk,
    /// and what it writes ends up on disk.
    @MainActor
    func testFilesListReadAndWriteTheSessionsFolder() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "files other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Ficheros", on: engine, with: other)
        let session = try await createSession("ficheros", in: project, with: other)
        let sessionID = try XCTUnwrap(EngineID.app(session.id))
        let root = URL(fileURLWithPath: session.fullPath, isDirectory: true)
        let fm = FileManager.default
        try fm.createDirectory(at: root.appendingPathComponent("src"), withIntermediateDirectories: true)
        try "hola desde el disco\n".write(to: root.appendingPathComponent("leeme.txt"), atomically: true, encoding: .utf8)
        try "let x = 1\n".write(to: root.appendingPathComponent("src/main.swift"), atomically: true, encoding: .utf8)
        try "oculto".write(to: root.appendingPathComponent(".oculto"), atomically: true, encoding: .utf8)

        let connection = try hostConnection(engine, paired, appState: AppState())
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        let files = connection.fileExplorers.dataSource(for: sessionID)

        let listed = await files.children(of: root, depth: 0)
        let onDisk = try fm.contentsOfDirectory(atPath: root.path).filter { !$0.hasPrefix(".") }
        XCTAssertEqual(Set(listed.map { $0.url.lastPathComponent }), Set(onDisk), "the listing is the folder's")
        XCTAssertEqual(listed.first { $0.url.lastPathComponent == "src" }?.isDirectory, true)
        XCTAssertEqual(listed.first { $0.url.lastPathComponent == "leeme.txt" }?.isDirectory, false)
        let inner = await files.children(of: root.appendingPathComponent("src", isDirectory: true), depth: 1)
        XCTAssertEqual(inner.map { $0.url.lastPathComponent }, ["main.swift"])

        let read = await files.readFile(at: root.appendingPathComponent("leeme.txt"))
        let disk = try String(contentsOf: root.appendingPathComponent("leeme.txt"), encoding: .utf8)
        XCTAssertEqual(read.text, disk, "what is read is the file on disk")

        let written = root.appendingPathComponent("src/nuevo.md")
        let ok = await files.writeFile(at: written, content: "# Escrito desde el iPhone\n", replacing: nil)
        XCTAssertTrue(ok.isSaved)
        XCTAssertEqual(try String(contentsOf: written, encoding: .utf8), "# Escrito desde el iPhone\n",
                       "what is written is on disk")
        let outside = await files.writeFile(at: engine.root.appendingPathComponent("fuera.txt"), content: "no", replacing: nil)
        XCTAssertEqual(outside, .failed(message: L10n.filesErrorOutside), "a path outside the session's folder is refused")
        XCTAssertFalse(fm.fileExists(atPath: engine.root.appendingPathComponent("fuera.txt").path))
    }

    // MARK: Helpers

    /// What the task tab shows of a task.
    struct TaskRow: Equatable, CustomStringConvertible {
        let id: UUID
        let title: String
        let status: KoeCode.TaskStatus
        let area: String?

        init(_ item: TaskItem) {
            id = item.id
            title = item.title
            status = item.status
            area = item.area
        }

        var description: String { "\(title)[\(status.rawValue),\(area ?? "-")]" }
    }

    /// What the plan tab shows of a plan, enough to tell two apart.
    struct PlanRow: Equatable, CustomStringConvertible {
        let id: UUID
        let number: Int
        let title: String
        let status: KoeCode.PlanStatus
        let steps: [String]

        init(_ plan: KoeCode.Plan) {
            id = plan.id
            number = plan.number
            title = plan.title
            status = plan.status
            steps = plan.steps?.map(\.title) ?? []
        }

        var description: String { "#\(number) \(title)[\(status.rawValue)] \(steps)" }
    }

    func createTask(_ title: String, area: String?, in project: KoeWire.Project,
                    with client: EngineClient) async throws -> TaskItem {
        let result = try await client.call(RPCMethods.TaskCreate.self, .init(
            scope: .project, scopeID: project.id, title: title, area: area), timeout: .seconds(5))
        return try XCTUnwrap(EngineTaskWire.item(result.task))
    }

    func taskRows(of project: KoeWire.Project, with client: EngineClient) async throws -> [TaskRow] {
        let list = try await client.call(RPCMethods.TaskList.self, .init(scope: .project, scopeID: project.id),
                                         timeout: .seconds(5))
        return EngineTaskWire.items(list.tasks).map(TaskRow.init)
    }

    /// The fake claude's turns that make and grow a plan: a prompt that starts with
    /// `createPlanPrefix` creates, through `koecode mcp`, a plan of one step titled with the
    /// prompt, as only an agent can; one that starts with
    /// `addStepPrefix` adds a step titled with the prompt to the project's one open plan.
    static let createPlanPrefix = "Plan:"
    static let addStepPrefix = "Paso:"
    static let firstStepTitle = "Primer paso"

    /// An engine whose sessions run the fake claude of `createPlanPrefix` and `addStepPrefix`.
    func startPlanEngine() async throws -> EngineHarness {
        let mcpOut = FileManager.default.temporaryDirectory.appendingPathComponent("koe-ios-plan-\(UUID().uuidString).jsonl")
        addTeardownBlock { try? FileManager.default.removeItem(at: mcpOut) }
        let turns: [String: [[String: Any]]] = [
            Self.createPlanPrefix: [DeviceAgentScript.call("create_plan", [
                "title": "{{prompt}}", "steps": [["title": Self.firstStepTitle]],
            ])],
            Self.addStepPrefix: [DeviceAgentScript.call("add_steps", ["steps": [["title": "{{prompt}}"]]])],
        ]
        return try await startTCPEngine(try agentEngineOptions(script: DeviceAgentScript(turns: turns), mcpOut: mcpOut))
    }

    /// A plan of steps titled `title`, created by the agent of `session` (of an engine from
    /// `startPlanEngine`), once `plan.list` has it.
    func createPlan(_ title: String, by session: KoeWire.Session, in project: KoeWire.Project,
                    with client: EngineClient) async throws -> UUID {
        let prompt = "\(Self.createPlanPrefix) \(title)"
        try await sendPrompt(prompt, to: session, with: client)
        var found: UUID?
        try await waitUntil(20, "the agent's plan «\(prompt)» in plan.list") {
            let list = try await client.call(RPCMethods.PlanList.self, .init(projectID: project.id), timeout: .seconds(5))
            found = list.plans.first { $0.title == prompt }.flatMap { EngineID.app($0.id) }
            return found != nil
        }
        return try XCTUnwrap(found)
    }

    /// Types `prompt` into `session` once it is idle: its turn runs the fake claude's MCP calls.
    func sendPrompt(_ prompt: String, to session: KoeWire.Session, with client: EngineClient) async throws {
        try await waitUntil(20, "\(session.name) running and idle") {
            let list = try await client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return list.contains { $0.id == session.id && $0.status == .running && $0.activity == .idle }
        }
        _ = try await client.call(RPCMethods.SessionSend.self,
                                  .init(sessionID: session.id, messageID: EngineID.wire(UUID()), text: prompt),
                                  timeout: .seconds(10))
    }

    func fetchPlan(_ planId: UUID, with client: EngineClient) async throws -> KoeCode.Plan? {
        let plan = try await client.call(RPCMethods.PlanGet.self, .init(planID: EngineID.wire(planId)),
                                         timeout: .seconds(5)).plan
        return EnginePlanWire.plan(plan)
    }

    /// `plan.list` of the project with each plan's `plan.get`, newest first as the board.
    func plans(of project: KoeWire.Project, with client: EngineClient) async throws -> [KoeCode.Plan] {
        let list = try await client.call(RPCMethods.PlanList.self, .init(projectID: project.id), timeout: .seconds(5))
        var plans: [KoeCode.Plan] = []
        for summary in list.plans {
            guard let id = EngineID.app(summary.id) else { continue }
            do {
                if let plan = try await fetchPlan(id, with: client) { plans.append(plan) }
            } catch where EngineDataError.isNotFound(error) {
                // Deleted between plan.list and plan.get.
            }
        }
        return plans.sorted { $0.number > $1.number }
    }
}

/// A failed comparison with both sides spelled out.
struct IOSScenarioFailure: Error, CustomStringConvertible {
    let description: String
    init(_ description: String) { self.description = description }
}
