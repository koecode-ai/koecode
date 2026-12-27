// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The per-project data without a real engine: every project's sources, the task list's
/// rules (order of events, other projects, ids) and the task source over the in-memory engine of the client core's tests. The scenarios against a child engine
/// are the project data scenarios in `EngineScenarios`.
private typealias AppTaskStatus = KoeCode.TaskStatus

@MainActor
final class EngineProjectDataTests: XCTestCase {
    static let project = UUID(uuidString: "6F9619FF-8B86-D011-B42D-00C04FC964FF")!
    static let other = UUID(uuidString: "1B4E28BA-2FA1-11D2-883F-0016D3CCA427")!
    static var projectWire: String { EngineID.wire(project) }

    static func task(_ id: UUID, _ title: String, status: KoeWire.TaskStatus = .pending,
                     area: String? = nil) -> KoeWire.TaskType {
        KoeWire.TaskType(id: EngineID.wire(id), title: title, status: status, priority: .none,
                       createdAt: 1_700_000_000_000, area: area)
    }

    static func event(_ seq: UInt64, _ message: KoeMessage) -> EngineEvent {
        EngineEvent(seq: seq, message: message.asMessage)
    }

    // MARK: Every project on the engine

    func testEveryProjectIsRoutedToTheEngine() {
        let data = EngineProjectData(engine: { throw EngineServiceError.shutDown })
        XCTAssertTrue(data.tasks(for: Self.project) === data.tasks(for: Self.project))
        XCTAssertFalse(data.tasks(for: Self.project) === data.tasks(for: Self.other))

        XCTAssertTrue(data.tasks(for: .project(Self.project)) === data.tasks(for: Self.project))
        XCTAssertTrue(data.tasks(for: .project(Self.other))?.store === data.tasks(for: Self.other).store)
        XCTAssertNil(data.tasks(for: .session(Self.project)), "the engine keeps tasks per project only")
        XCTAssertNil(data.tasks(for: .session(Self.project))?.store)
    }

    func testTheGlobalKnowledgeIsTheEngines() {
        let data = EngineProjectData(engine: { throw EngineServiceError.shutDown })
        let global = data.knowledge(for: .global)
        XCTAssertTrue(global === data.knowledge(for: .global), "one source for the global scope")
        XCTAssertTrue(data.knowledge(for: .project(Self.project)) === data.knowledge(for: Self.project))
        XCTAssertFalse(global === data.knowledge(for: Self.project))
    }

    func testADeletedProjectStopsItsSources() async throws {
        let data = EngineProjectData(engine: { throw EngineServiceError.shutDown })
        let tasks = data.tasks(for: Self.project)
        let knowledge = data.knowledge(for: Self.project)
        let processes = data.processes(for: Self.project)
        let plans = data.plans(for: Self.project)
        let mcp = data.mcpConfig(for: Self.project)
        let kept = data.tasks(for: Self.other)
        try await waitUntil(2, "offline") { tasks.status == .offline }

        data.projectDeleted(Self.project)
        XCTAssertFalse(tasks === data.tasks(for: Self.project), "a fresh source after the delete")
        XCTAssertFalse(knowledge === data.knowledge(for: Self.project))
        XCTAssertFalse(processes === data.processes(for: Self.project))
        XCTAssertFalse(plans === data.plans(for: Self.project))
        XCTAssertFalse(mcp === data.mcpConfig(for: Self.project))
        XCTAssertTrue(kept === data.tasks(for: Self.other), "another project's sources stay")
    }

    // MARK: The list's rules

    func testListAppliesOnlyLaterEventsOfItsOwnProject() {
        let a = UUID(), b = UUID()
        var list = EngineTaskList(projectId: Self.project)
        XCTAssertEqual(list.apply(Self.event(1, TaskUpsert(scope: .project, scopeID: Self.projectWire,
                                                             task: Self.task(a, "a")))), .unchanged,
                       "nothing applies before the first load")
        list.load([Self.task(a, "a")], seq: 10)

        // An event at or before the list's seq is already in it.
        XCTAssertEqual(list.apply(Self.event(10, TaskUpsert(scope: .project, scopeID: Self.projectWire,
                                                              task: Self.task(a, "old")))), .unchanged)
        // Another project's, or a session scope with the same id: not ours.
        XCTAssertEqual(list.apply(Self.event(11, TaskUpsert(scope: .project, scopeID: EngineID.wire(Self.other),
                                                              task: Self.task(b, "b")))), .unchanged)
        XCTAssertEqual(list.apply(Self.event(12, TaskUpsert(scope: .session, scopeID: Self.projectWire,
                                                              task: Self.task(b, "b")))), .unchanged)
        // Upper case scope ids still match (ids that go and come back).
        XCTAssertEqual(list.apply(Self.event(13, TaskUpsert(scope: .project, scopeID: Self.project.uuidString,
                                                              task: Self.task(b, "b")))), .changed)
        XCTAssertEqual(list.tasks.map(\.title), ["a", "b"])
        XCTAssertEqual(list.apply(Self.event(14, TaskUpsert(scope: .project, scopeID: Self.projectWire,
                                                              task: Self.task(a, "a2", status: .done)))), .changed)
        XCTAssertEqual(list.tasks.map(\.title), ["a2", "b"])

        XCTAssertEqual(list.apply(Self.event(15, TaskReordered(scope: .project, scopeID: Self.projectWire,
                                                                 taskIDs: [EngineID.wire(b), EngineID.wire(a)]))), .changed)
        XCTAssertEqual(list.tasks.map(\.title), ["b", "a2"])
        // The engine names the open tasks only: the others go behind.
        XCTAssertEqual(list.apply(Self.event(16, TaskReordered(scope: .project, scopeID: Self.projectWire,
                                                                 taskIDs: [EngineID.wire(b)]))), .unchanged)
        XCTAssertEqual(list.tasks.map(\.title), ["b", "a2"])
        // A reorder naming tasks the list does not hold: reload.
        XCTAssertEqual(list.apply(Self.event(16, TaskReordered(scope: .project, scopeID: Self.projectWire,
                                                                 taskIDs: [EngineID.wire(UUID())]))), .needsReload)

        XCTAssertEqual(list.apply(Self.event(17, TaskRemoved(scope: .project, scopeID: Self.projectWire,
                                                               taskIDs: [EngineID.wire(b)]))), .changed)
        XCTAssertEqual(list.tasks.map(\.title), ["a2"])
        XCTAssertEqual(list.apply(Self.event(18, TaskRemoved(scope: .project, scopeID: Self.projectWire,
                                                               taskIDs: [EngineID.wire(b)]))), .unchanged)
    }

    func testWireTasksBecomeTheAppsTasksWithTheSameIds() throws {
        let id = UUID()
        var wire = Self.task(id, "t", status: .verified, area: "web")
        wire.priority = .high
        wire.completedAt = 1_700_000_001_000
        wire.notes = "n"
        wire.resolution = "r"
        let item = try XCTUnwrap(EngineTaskWire.item(wire))
        XCTAssertEqual(item.id, id, "a lower-case wire id is the same UUID")
        XCTAssertEqual(item.id.uuidString, id.uuidString, "the iPhone gets the app's form")
        XCTAssertEqual(item.status, .done, "a task verified in an engine of before is a finished one")
        XCTAssertEqual(item.priority, .high)
        XCTAssertEqual(item.area, "web")
        XCTAssertEqual(item.notes, "n")
        XCTAssertEqual(item.resolution, "r")
        XCTAssertEqual(item.createdAt, Date(timeIntervalSince1970: 1_700_000_000))
        for status in [AppTaskStatus.pending, .inProgress, .done] {
            XCTAssertEqual(EngineTaskWire.status(EngineTaskWire.status(status)), status)
        }
        XCTAssertNil(EngineTaskWire.item(KoeWire.TaskType(id: "not-a-uuid", title: "x", status: .pending,
                                                         priority: .none, createdAt: 0)))
    }

    // MARK: The source over the in-memory engine

    /// The engine's tasks of one project, answering `task.*` and sending their events.
    final class TaskEngine: @unchecked Sendable {
        private let lock = NSLock()
        private var tasks: [KoeWire.TaskType] = []
        private var seq: UInt64 = 0
        private(set) var methods: [String] = []
        /// `task.list` answers the engine's error for a list too large for a frame.
        private var refuses = false
        /// How many tasks a page has, without their long texts; nil answers the whole list.
        private var pageSize: Int?
        /// Runs after each page but the last, with the list as it is.
        var betweenPages: ((TaskEngine) -> Void)?
        weak var engine: FakeEngine?
        let scopeID: String

        init(scopeID: String) { self.scopeID = scopeID }

        var calls: [String] { lock.withLock { methods } }
        var lists: Int { calls.filter { $0 == RPCMethods.TaskList.name }.count }
        func pages(of size: Int, _ tasks: [KoeWire.TaskType]) {
            lock.withLock {
                pageSize = size
                self.tasks = tasks
            }
        }
        func refusesLists(_ value: Bool) { lock.withLock { refuses = value } }

        private func emit(_ message: KoeMessage) {
            let next = lock.withLock { () -> UInt64 in seq += 1; return seq }
            engine?.current?.deliver(Frame(message.asMessage, seq: next))
        }

        func answer(_ rpc: RPC) -> RPCResult? {
            lock.withLock { methods.append(rpc.method) }
            do {
                switch rpc.method {
                case RPCMethods.TaskList.name:
                    if lock.withLock({ refuses }) {
                        return .failure(id: rpc.id, code: .internal, message: "result too large for a frame")
                    }
                    let (list, at, size) = lock.withLock { (tasks, seq, pageSize) }
                    if let size {
                        let from = try rpc.params(RPCMethods.TaskList.self).cursor.flatMap(Int.init) ?? 0
                        let end = min(from + size, list.count)
                        let page = list[min(from, end)..<end].map { task in
                            var summary = task
                            summary.hasNotes = task.notes.map { _ in true }
                            summary.notes = nil
                            summary.resolutionExcerpt = task.resolution.map { String($0.prefix(5)) }
                            summary.resolution = nil
                            return summary
                        }
                        if end < list.count { betweenPages?(self) }
                        return RPCResult(id: rpc.id, RPCMethods.TaskList.self, asOfSeq: Int64(at), result: TaskListResult(
                            tasks: page, areas: [], cursor: end < list.count ? String(end) : nil,
                            finished: Self.finished(list)))
                    }
                    return RPCResult(id: rpc.id, RPCMethods.TaskList.self, asOfSeq: Int64(at),
                                     result: TaskListResult(tasks: list, areas: []))
                case RPCMethods.TaskGet.name:
                    let id = try rpc.params(RPCMethods.TaskGet.self).taskID
                    guard let task = lock.withLock({ tasks.first { $0.id == id } }) else {
                        return .failure(id: rpc.id, code: .notFound, message: "no task")
                    }
                    return RPCResult(id: rpc.id, RPCMethods.TaskGet.self,
                                     result: TaskGetResult(scope: .project, scopeID: scopeID, task: task))
                case RPCMethods.TaskCreate.name:
                    let params = try rpc.params(RPCMethods.TaskCreate.self)
                    let task = KoeWire.TaskType(id: params.id ?? EngineID.wire(UUID()), title: params.title, status: .pending,
                                              priority: params.priority ?? .none, createdAt: 1_700_000_000_000,
                                              notes: params.notes, area: params.area)
                    lock.withLock { tasks.append(task) }
                    emit(TaskUpsert(scope: .project, scopeID: scopeID, task: task))
                    return RPCResult(id: rpc.id, RPCMethods.TaskCreate.self, result: TaskCreateResult(task: task))
                case RPCMethods.TaskUpdate.name:
                    let params = try rpc.params(RPCMethods.TaskUpdate.self)
                    let updated = lock.withLock { () -> KoeWire.TaskType? in
                        guard let index = tasks.firstIndex(where: { $0.id == params.taskID }) else { return nil }
                        if let status = params.status { tasks[index].status = status }
                        if let title = params.title { tasks[index].title = title }
                        if let area = params.area { tasks[index].area = area.isEmpty ? nil : area }
                        if let notes = params.notes { tasks[index].notes = notes.isEmpty ? nil : notes }
                        return tasks[index]
                    }
                    guard let updated else { return .failure(id: rpc.id, code: .notFound, message: "no task") }
                    emit(TaskUpsert(scope: .project, scopeID: scopeID, task: updated))
                    return RPCResult(id: rpc.id, RPCMethods.TaskUpdate.self,
                                     result: TaskUpdateResult(scope: .project, scopeID: scopeID, task: updated))
                case RPCMethods.TaskDelete.name:
                    let params = try rpc.params(RPCMethods.TaskDelete.self)
                    lock.withLock { tasks.removeAll { params.taskIDs.contains($0.id) } }
                    emit(TaskRemoved(scope: .project, scopeID: scopeID, taskIDs: params.taskIDs))
                    return RPCResult(id: rpc.id, RPCMethods.TaskDelete.self,
                                     result: TaskDeleteResult(scope: .project, scopeID: scopeID, taskIDs: params.taskIDs))
                default:
                    return nil
                }
            } catch {
                return .failure(id: rpc.id, code: .invalidParams, message: "\(error)")
            }
        }

        private static func finished(_ tasks: [KoeWire.TaskType]) -> [KoeWire.TaskAreaCount] {
            Dictionary(grouping: tasks.filter { $0.status == .done }, by: \.area)
                .map { .init(area: $0, count: Int64($1.count)) }
        }

        /// A task the engine's agent creates, outside this client.
        func agentCreates(_ title: String) {
            let task = KoeWire.TaskType(id: EngineID.wire(UUID()), title: title, status: .pending, priority: .none,
                                      createdAt: 1_700_000_000_000)
            lock.withLock { tasks.append(task) }
            emit(TaskUpsert(scope: .project, scopeID: scopeID, task: task))
        }

        func agentDeletes(_ id: String) {
            lock.withLock { tasks.removeAll { $0.id == id } }
            emit(TaskRemoved(scope: .project, scopeID: scopeID, taskIDs: [id]))
        }
    }

    private func engineSource(refusingLists: Bool = false,
                              _ prepare: (TaskEngine) -> Void = { _ in }) async throws -> (EngineTaskSource, TaskEngine, EngineProjectData) {
        let fake = FakeEngine()
        let tasks = TaskEngine(scopeID: Self.projectWire)
        tasks.refusesLists(refusingLists)
        prepare(tasks)
        tasks.engine = fake
        fake.rpcResponder = { rpc in tasks.answer(rpc) }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        let store = EngineProjectData(engine: { client })
        let source = try XCTUnwrap(store.tasks(for: .project(Self.project)))
        addTeardownBlock { await client.disconnect() }
        return (source, tasks, store)
    }

    func testTheBoardFollowsTheEngineAndItsEditsReachIt() async throws {
        let (source, engine, _) = try await engineSource()
        try await waitUntil(2, "the first list") { source.status == .ready }
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(engine.lists, 1, "the list loads once when the connection is already up")

        engine.agentCreates("del agente")
        try await waitUntil(2, "the agent's task") { source.store.tasks.map(\.title) == ["del agente"] }

        source.store.addTask(title: "del tablero", area: "web")
        try await waitUntil(2, "the board's task") { source.store.tasks.count == 2 }
        let added = try XCTUnwrap(source.store.tasks.last)
        XCTAssertEqual(added.area, "web")

        source.store.setStatus(added.id, status: .inProgress)
        try await waitUntil(2, "in progress") { engine.calls.contains(RPCMethods.TaskUpdate.name) }
        try await waitUntil(2, "in progress in the list") {
            source.store.tasks.first { $0.id == added.id }?.status == .inProgress
        }

        source.store.deleteTask(added.id)
        try await waitUntil(2, "deleted in the engine") { engine.calls.contains(RPCMethods.TaskDelete.name) }
        try await waitUntil(2, "deleted") { source.store.tasks.map(\.title) == ["del agente"] }
        XCTAssertNil(source.lastWriteError)
    }

    /// A long list comes in pages, with what changes meanwhile, and without the tasks' texts:
    /// each is asked for when its task is opened, and the board says there are some.
    func testALongListComesInPagesAndATaskWholeWhenItIsOpened() async throws {
        let notes = String(repeating: "requisito ", count: 2_000)
        let many = (0..<1_000).map { index in
            var task = Self.task(UUID(), "t\(index)", status: index < 600 ? .pending : .done)
            task.notes = notes
            if index >= 600 { task.resolution = "hecho así y asá" }
            return task
        }
        let (source, engine, _) = try await engineSource { $0.pages(of: 100, many) }
        XCTAssertFalse(source.store.isLoaded, "an empty list that has not come is not a board without tasks")
        let gone = many[3].id
        engine.betweenPages = { engine in
            guard engine.lists == 2 else { return }
            engine.agentCreates("mientras tanto")
        }
        try await waitUntil(5, "the open tasks and the first finished ones") { source.store.isLoaded }
        XCTAssertEqual(engine.lists, 7, "a hundred at a time, up to the first finished ones")
        XCTAssertEqual(source.store.tasks.prefix(700).map(\.title), many.prefix(700).map(\.title))
        XCTAssertEqual(source.store.moreFinished(in: .all), 300)
        try await waitUntil(2, "what changed between two pages") { source.store.tasks.last?.title == "mientras tanto" }
        engine.agentDeletes(gone)
        try await waitUntil(2, "deleted") { source.store.tasks.count == 700 }

        // «Ver más», until there are no more.
        while source.store.moreFinished(in: .all) > 0 {
            let before = source.store.tasks.count
            source.store.showMoreFinished(in: .all)
            XCTAssertTrue(source.store.isLoadingMore)
            try await waitUntil(5, "more finished tasks") {
                source.store.tasks.count > before && !source.store.isLoadingMore
            }
        }
        XCTAssertEqual(source.store.tasks(withStatus: .done).count, 400)
        XCTAssertEqual(source.store.tasks.count, 1_000)

        let first = try XCTUnwrap(source.store.tasks.first)
        XCTAssertNil(first.notes)
        XCTAssertTrue(first.hasNotes)
        XCTAssertFalse(first.isWhole)
        let done = try XCTUnwrap(source.store.tasks.first { $0.status == .done })
        XCTAssertEqual(done.resolutionExcerpt, "hecho")
        let opened = try await source.store.whole(first.id)
        XCTAssertEqual(opened?.notes, notes)
        XCTAssertEqual(opened?.isWhole, true)

        // Changing something else sends no text, so the ones left out are not lost.
        source.store.setStatus(first.id, status: .inProgress)
        try await waitUntil(2, "in progress, whole from the event") {
            source.store.tasks.first { $0.id == first.id }?.notes == notes
        }
        XCTAssertNil(source.lastWriteError)
    }

    /// An area whose finished tasks are all further on than the loaded ones says how many there are,
    /// is one of the board's areas, and loads its own; what the others had stays.
    func testAnAreaLoadsItsOwnFinishedTasks() async throws {
        let many = (0..<500).map { Self.task(UUID(), "t\($0)", status: .done, area: $0 < 430 ? "web" : "api") }
        let (source, _, data) = try await engineSource { $0.pages(of: 100, many) }
        try await waitUntil(5, "the first finished ones") { source.store.isLoaded }
        let api = TaskBoardScope.area("api")
        XCTAssertEqual(source.store.tasks.count, 100)
        XCTAssertEqual(source.store.moreFinished(in: api), 70)
        XCTAssertEqual(data.taskAreas(in: .project(Self.project), sessionAreas: []), ["api", "web"])
        XCTAssertFalse(source.store.lacksFinished(in: .area("web")))
        XCTAssertTrue(source.store.lacksFinished(in: api))

        source.store.showFirstFinished(in: api)
        try await waitUntil(5, "those of the area") { !source.store.lacksFinished(in: api) }
        XCTAssertEqual(source.store.tasks.count { $0.area == "api" }, 70)
        XCTAssertEqual(source.store.moreFinished(in: .all), 0)
    }

    /// The engine says with each change how many finished tasks there are.
    func testTheFinishedCountFollowsTheEvents() {
        let a = UUID()
        var list = EngineTaskList(projectId: Self.project)
        list.load([Self.task(a, "a", status: .done)], seq: 1, finished: [.init(count: 120)], cursor: "next")
        XCTAssertEqual(list.apply(Self.event(2, TaskRemoved(scope: .project, scopeID: Self.projectWire,
                                                              taskIDs: [EngineID.wire(UUID())],
                                                              finished: [.init(count: 119)]))), .changed,
                       "one further on than the loaded ones")
        XCTAssertEqual(list.finished, [.init(count: 119)])
        XCTAssertEqual(list.apply(Self.event(3, TaskUpsert(scope: .project, scopeID: Self.projectWire,
                                                             task: Self.task(a, "a", status: .pending),
                                                             finished: [.init(count: 118)]))), .changed)
        XCTAssertEqual(list.finished, [.init(count: 118)])
    }

    /// A list the engine refuses is shown as failed and asked again only when something could
    /// change the answer (a change of the list), never on a timer.
    func testARefusedListIsAskedAgainOnAChangeNotOnATimer() async throws {
        let (source, engine, _) = try await engineSource(refusingLists: true)
        try await waitUntil(2, "the refused list") {
            if case .failed = source.status { return true }
            return false
        }
        try await Task.sleep(for: EngineMirrorLoop.retryDelay * 2.5)
        XCTAssertEqual(engine.lists, 1, "the refused list was asked again on a timer")
        XCTAssertFalse(source.store.isLoaded, "the board would show a project with no tasks")

        // A change of the list may fix it: asked once more, and refused again.
        engine.agentCreates("otra")
        try await waitUntil(2, "asked again on the change") { engine.lists == 2 }
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(engine.lists, 2)

        // The engine can answer now: the next change loads it.
        engine.refusesLists(false)
        engine.agentCreates("la que arregla")
        try await waitUntil(2, "loaded") { source.status == .ready }
        XCTAssertEqual(source.store.tasks.map(\.title), ["otra", "la que arregla"])
    }

    func testAnEngineThatIsNotThereIsShownAsSuchAndNothingIsWritten() async throws {
        let store = EngineProjectData(engine: { throw EngineServiceError.shutDown })
        let source = try XCTUnwrap(store.tasks(for: .project(Self.project)))
        try await waitUntil(2, "offline") { source.status == .offline }
        XCTAssertEqual(source.status.message, L10n.engineDataOffline)

        source.store.addTask(title: "no va a ningún sitio")
        try await waitUntil(2, "the write fails") { source.lastWriteError != nil }
        XCTAssertEqual(source.store.tasks.map(\.title), [], "nothing is kept in the app")
        source.stop()
    }

    func testEngineErrorsReadAsTheirStatus() {
        XCTAssertEqual(EngineDataStatus.from(EngineRPCError.notConnected), .offline)
        XCTAssertEqual(EngineDataStatus.from(EngineServiceError.shutDown), .offline)
        XCTAssertEqual(EngineDataStatus.from(EngineRPCError.engine(RPCError(code: .notFound, message: "no project"))),
                       .projectUnknown("no project"))
        XCTAssertEqual(EngineDataStatus.from(EngineRPCError.engine(RPCError(code: .internal, message: "boom"))),
                       .failed("boom"))
        XCTAssertTrue(EngineDataError.isNotFound(EngineRPCError.engine(RPCError(code: .notFound, message: ""))))
        // The pairing sheet and the devices list say «no connection» for exactly these.
        let unreachable: [Error] = [EngineRPCError.notConnected, EngineRPCError.connectionLost, EngineRPCError.timedOut,
                                    EngineRPCError.notAuthenticated, EngineServiceError.stopped, EngineServiceError.shutDown]
        for error in unreachable {
            XCTAssertTrue(EngineDataStatus.isUnreachable(error), "\(error)")
        }
        XCTAssertFalse(EngineDataStatus.isUnreachable(EngineRPCError.engine(RPCError(code: .internal, message: "boom"))))
        XCTAssertFalse(EngineDataStatus.isUnreachable(EngineRPCError.frameTooLarge(bytes: 2, maxBytes: 1)))
    }

    // MARK: Processes: no seq, the highest rev wins

    static func process(_ id: UUID, rev: Int64, state: KoeWire.ProjectProcessState = .running,
                        project: UUID = project, exitCode: Int64? = nil) -> KoeWire.ProjectProcess {
        KoeWire.ProjectProcess(id: EngineID.wire(id), projectID: EngineID.wire(project), rev: rev, name: "web",
                                 command: "npm run dev", url: "http://localhost:4200",
                                 createdAt: 1_700_000_000_000, state: state, exitCode: exitCode)
    }

    func testProcessListKeepsTheHighestRevOfItsOwnProject() {
        let web = UUID()
        var list = EngineProcessList(projectId: Self.project)
        list.load([Self.process(web, rev: 5), Self.process(UUID(), rev: 1, project: Self.other)])
        XCTAssertEqual(list.processes.map(\.rev), [5], "only its project's")

        // An upsert older than the list (it came while process.list was in flight) loses.
        XCTAssertEqual(list.apply(Self.event(1, ProcessUpsert(process: Self.process(web, rev: 4, state: .stopped)))),
                       .unchanged)
        XCTAssertEqual(list.processes.first?.state, .running)
        // A later one wins; the seq of the event does not matter.
        XCTAssertEqual(list.apply(Self.event(1, ProcessUpsert(process: Self.process(web, rev: 6, state: .stopped)))),
                       .changed)
        XCTAssertEqual(list.processes.first?.state, .stopped)
        // Another project's events are ignored, also its removals.
        XCTAssertEqual(list.apply(Self.event(9, ProcessUpsert(process: Self.process(UUID(), rev: 7, project: Self.other)))),
                       .unchanged)
        XCTAssertEqual(list.apply(Self.event(10, ProcessRemoved(projectID: EngineID.wire(Self.other),
                                                                 processID: EngineID.wire(web)))), .unchanged)
        // A new one is added at the end; the removal of an id in upper case finds it.
        let api = UUID()
        XCTAssertEqual(list.apply(Self.event(11, ProcessUpsert(process: Self.process(api, rev: 8)))), .changed)
        XCTAssertEqual(list.processes.count, 2)
        XCTAssertEqual(list.apply(Self.event(12, ProcessRemoved(projectID: Self.projectWire.uppercased(),
                                                                 processID: web.uuidString))), .changed)
        XCTAssertEqual(list.processes.map(\.id), [EngineID.wire(api)])
    }

    func testWireProcessesBecomeTheAppsSummaries() throws {
        let id = UUID()
        let summary = try XCTUnwrap(EngineProcessWire.summary(Self.process(id, rev: 1)))
        XCTAssertEqual(summary.id, id, "the app's id from the engine's lower-case one")
        XCTAssertEqual(summary.state, .running)
        XCTAssertEqual(summary.url, "http://localhost:4200")
        XCTAssertEqual(EngineProcessWire.state(Self.process(id, rev: 1, state: .failed, exitCode: 2)), .exited(2))
        XCTAssertEqual(EngineProcessWire.state(Self.process(id, rev: 1, state: .failed)), .exited(-1))
        XCTAssertEqual(EngineProcessWire.state(Self.process(id, rev: 1, state: .exited, exitCode: 0)), .exited(0))
        XCTAssertEqual(EngineProcessWire.state(Self.process(id, rev: 1, state: .idle)), .idle)
    }

    func testEngineProcessErrorsReadAsTheAppsOwn() {
        func engine(_ code: RPCErrorCode, _ message: String, _ text: String, _ args: [String: KoeValue]? = nil) -> Error {
            EngineRPCError.engine(RPCError(code: code, message: message,
                                           detail: TextType(code: text, args: args, text: message)))
        }
        XCTAssertEqual(EngineProcessWire.error(engine(.conflict, "there is already a process called 'web' in this project",
                                                      "process_error_name_taken", ["name": .string("web")])),
                       .nameTaken("web"))
        XCTAssertEqual(EngineProcessWire.error(engine(.invalidParams, "the project has no root folder; pass an absolute `folder`",
                                                      "process_error_no_root")), .noRoot)
        XCTAssertEqual(EngineProcessWire.error(engine(.unavailable, "folder does not exist: /x",
                                                      "process_error_folder_missing", ["folder": .string("/x")])),
                       .folderMissing("/x"))
        let other = EngineProcessWire.error(EngineRPCError.engine(RPCError(code: .internal, message: "boom")))
        XCTAssertEqual(other.localizedMessage, "boom", "an error without a text of its own keeps the engine's words")
        XCTAssertEqual(EngineProcessWire.error(EngineServiceError.shutDown).localizedMessage, L10n.engineDataOffline)
    }

    // MARK: The MCP editor's conversions

    func testMCPConfigWireKeepsDefinitionsStateAndErrors() throws {
        let wire = McpServerDefinition(type: .stdio, command: "npx", args: ["-y", "srv"],
                                       env: ["B": "2", "A": "${A:-1}"],
                                       extra: ["timeout": .int(30), "oauth": .map(["client": .string("x")])])
        let app = EngineMCPConfigWire.definition(wire)
        XCTAssertEqual(app.transport, .stdio)
        XCTAssertEqual(app.env.map(\.key), ["A", "B"])
        XCTAssertEqual(app.extra["timeout"], .int(30))
        XCTAssertEqual(EngineMCPConfigWire.definition(app), wire, "a definition that goes and comes back is the same")
        var http = MCPServerDefinition(transport: .http, command: "stale", url: "https://x/mcp")
        http.headers = [MCPKeyValue(key: "", value: "dropped")]
        let sent = EngineMCPConfigWire.definition(http)
        XCTAssertEqual(sent, McpServerDefinition(type: .http, url: "https://x/mcp"), "only the transport's keys")

        let result = McpConfigGetResult(folders: ["/p", "/p/web"], servers: [
            McpServer(name: "a", origin: .user, definition: wire, enabled: true, disabled: false, overrides: false,
                      deniedTools: ["t1"], differingFolders: ["/p/web"]),
            McpServer(name: "b", origin: .local, definition: wire, enabled: false, disabled: true, overrides: true),
            McpServer(name: "c", origin: .project, definition: wire, enabled: false, disabled: false,
                      approval: .pending, overrides: false, projectFile: "/p/.mcp.json"),
        ])
        let state = EngineMCPConfigWire.state(result)
        XCTAssertEqual(state.folders.map(\.folder.path), ["/p", "/p/web"])
        XCTAssertEqual(state.differingFolders, ["a": ["web"]])
        XCTAssertTrue(state.root.isDenied(MCPPermissionRule.tool("t1", of: "a")))
        XCTAssertEqual(state.servers.map(\.name), ["a", "b", "c"])
        XCTAssertEqual(state.servers.map(\.isOverride), [false, true, false])
        XCTAssertEqual(state.servers.map(\.isEnabled), [true, false, false])
        XCTAssertEqual(state.servers[2].approval, .pending)
        XCTAssertEqual(state.servers[2].projectFile?.path, "/p/.mcp.json")

        let conflict = EngineRPCError.engine(RPCError(code: .conflict, message: "taken"))
        guard case MCPConfigError.nameTaken("x")? = EngineMCPConfigWire.appError(conflict, name: "x") as? MCPConfigError else {
            return XCTFail("a conflict is the app's nameTaken")
        }
        XCTAssertEqual(EngineMCPConfigWire.appError(EngineServiceError.shutDown, name: nil).localizedDescription,
                       L10n.engineDataOffline)
    }
}
