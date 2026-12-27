// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// More tabs through `HostConnection`'s registries: Git,
/// knowledge, processes, decisions, Koe's log and the offline state. As in
/// `IOSClientRegistryScenarios.swift`, what each shows is compared with the engine's own rpc
/// (or the disk) read over a second connection. This file imports KoeWire: the app's types
/// shadow KoeWire's.
extension IOSClientScenarios {
    /// On a real repository with changes in the session's folder, the registry
    /// shows what `git status` says, staging a file leaves it staged, and a later change on
    /// disk refreshes the watcher (`git.changed`) within 5 s.
    @MainActor
    func testGitShowsTheChangesStagesAndRefreshesOnGitChanged() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "git other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Git", on: engine, with: other)
        let session = try await createSession("git", in: project, with: other)
        let sessionID = try XCTUnwrap(EngineID.app(session.id))
        let root = URL(fileURLWithPath: session.fullPath, isDirectory: true)
        try git(["init", "-q", "-b", "main"], in: root)
        try "uno\n".write(to: root.appendingPathComponent("cambiado.txt"), atomically: true, encoding: .utf8)
        try "fijo\n".write(to: root.appendingPathComponent("fijo.txt"), atomically: true, encoding: .utf8)
        try git(["add", "."], in: root)
        try git(["-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-q", "-m", "inicio"], in: root)
        try "uno\ndos\n".write(to: root.appendingPathComponent("cambiado.txt"), atomically: true, encoding: .utf8)
        try "nuevo\n".write(to: root.appendingPathComponent("nuevo.txt"), atomically: true, encoding: .utf8)

        let connection = try hostConnection(engine, paired, appState: AppState())
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        let source = connection.gitDiffs.dataSource(for: sessionID)

        let repos = await source.repositories(workingDirectory: root)
        XCTAssertEqual(repos.map { $0.root.standardizedFileURL.resolvingSymlinksInPath().path },
                       [root.standardizedFileURL.resolvingSymlinksInPath().path], "the session's folder is the repo")
        let repo = try XCTUnwrap(repos.first).root
        let branch = await source.currentBranch(repo: repo)
        XCTAssertEqual(branch, "main")

        func agree(_ what: String) async throws {
            let changes = try await source.loadAllChanges(repo: repo)
            let status = try gitStatus(in: root)
            XCTAssertEqual(Set(changes.staged.map(\.path)), status.staged, "\(what): staged")
            XCTAssertEqual(Set(changes.unstaged.map(\.path)), status.unstaged, "\(what): unstaged")
            XCTAssertEqual(Set(changes.untracked.map(\.path)), status.untracked, "\(what): untracked")
        }
        try await agree("before staging")
        let before = try gitStatus(in: root)
        XCTAssertEqual(before.unstaged, ["cambiado.txt"])
        XCTAssertEqual(before.untracked, ["nuevo.txt"])

        await source.perform(.stageFile(path: "cambiado.txt"), repo: repo)
        let after = try gitStatus(in: root)
        XCTAssertEqual(after.staged, ["cambiado.txt"], "the file is staged on disk")
        try await agree("after staging")
        let head = await source.fileContent(.head, path: "cambiado.txt", repo: repo)
        XCTAssertEqual(head.text, "uno\n")
        let added = await source.fileContent(.head, path: "nuevo.txt", repo: repo)
        XCTAssertNil(added.text, "a file HEAD does not have has no content there")

        let refreshes = IOSCounter()
        let token = source.watchChanges(repo: repo) { refreshes.value += 1 }
        defer { token?.stop() }
        // The watch travels to the engine; a change before it lands would go unseen.
        try await Task.sleep(for: .milliseconds(500))
        let baseline = refreshes.value
        try "otro\n".write(to: root.appendingPathComponent("despues.txt"), atomically: true, encoding: .utf8)
        try await waitUntil(5, "git.changed refreshes the watcher") { refreshes.value > baseline }
        try await agree("after the change on disk")
    }

    /// The registry lists the project's and the global knowledge, saves an
    /// entry, marks it reviewed and deletes it, each step agreeing with `knowledge.list` and
    /// `knowledge.get`; an entry another client saves shows within 2 s.
    @MainActor
    func testKnowledgeListsSavesReviewsAndDeletesLikeTheEngine() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "knowledge other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Conocimiento", on: engine, with: other)
        let projectID = try XCTUnwrap(EngineID.app(project.id))
        _ = try await saveKnowledge("Nota previa", body: "de antes", scope: .project, projectID: project.id, with: other)
        _ = try await saveKnowledge("Global previa", body: "para todos", scope: .global, projectID: nil, with: other)

        let connection = try hostConnection(engine, paired, appState: AppState())
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        let registry = connection.projectData
        let projectScope = KoeCode.KnowledgeScope.project(projectID)
        _ = registry.knowledge(for: projectScope)
        _ = registry.knowledge(for: KoeCode.KnowledgeScope.global)

        func agree(_ scope: KoeCode.KnowledgeScope, _ seconds: Double, _ what: String,
                   also: @escaping @MainActor ([KnowledgeRow]) -> Bool = { _ in true }) async throws {
            var shown = "", listed = ""
            do {
                try await waitUntil(seconds, what) {
                    let list = try await self.knowledgeRows(scope, with: other)
                    let source = registry.knowledge(for: scope)
                    let rows = source.isLoaded ? source.entries.map(KnowledgeRow.init) : nil
                    shown = "\(rows.map { "\($0)" } ?? "nil")"
                    listed = "\(list)"
                    return rows == list && also(list)
                }
            } catch {
                throw IOSScenarioFailure("\(error)\n  registry: \(shown)\n  knowledge.list: \(listed)")
            }
        }
        try await agree(projectScope, 5, "the project's list") { $0.map(\.title) == ["Nota previa"] }
        try await agree(.global, 5, "the global list") { $0.contains { $0.title == "Global previa" } }

        let actions = registry.knowledge(for: projectScope).actions
        let saved = try await actions.save(KnowledgeEdit(id: nil, kind: .note, slug: nil, title: "Desde el iPhone",
                                                         summary: "Cuándo leerla", tags: ["ios"], body: "Cuerpo del iPhone"))
        try await agree(projectScope, 2, "the saved entry") { $0.contains { $0.id == saved.id } }
        let content = try await actions.load(saved.id)
        let got = try await other.call(RPCMethods.KnowledgeGet.self, .init(
            scope: .project, projectID: project.id, entryID: EngineID.wire(saved.id)), timeout: .seconds(5))
        XCTAssertEqual(content.body, got.body)
        XCTAssertEqual(got.body, "Cuerpo del iPhone")

        let globalSaved = try await registry.knowledge(for: KoeCode.KnowledgeScope.global).actions.save(KnowledgeEdit(
            id: nil, kind: .procedure, slug: nil, title: "Procedimiento global", summary: "Siempre",
            tags: [], body: "Pasos"))
        try await agree(.global, 2, "the saved global entry") { $0.contains { $0.id == globalSaved.id } }

        try await actions.markReviewed(saved.id)
        try await agree(projectScope, 2, "marked reviewed") { $0.first { $0.id == saved.id }?.reviewed == true }

        let fromOther = try await saveKnowledge("De otro cliente", body: "otro", scope: .project,
                                                projectID: project.id, with: other)
        try await agree(projectScope, 2, "another client's entry") { $0.contains { $0.id == fromOther } }

        try await actions.delete(saved.id)
        try await agree(projectScope, 2, "deleted") { rows in !rows.contains { $0.id == saved.id } }
        try await registry.knowledge(for: KoeCode.KnowledgeScope.global).actions.delete(globalSaved.id)
        try await agree(.global, 2, "the global one deleted") { rows in !rows.contains { $0.id == globalSaved.id } }
        XCTAssertNil(registry.knowledge(for: projectScope).listStatus)
    }

    /// A process defined in the engine reaches the project in
    /// `AppState.projects` with its state; the panel's actions (start, stop, restart, save,
    /// remove) happen in the engine (`process.list`), and `AppState` follows within 2 s.
    @MainActor
    func testProcessesReachTheProjectAndTakeThePanelActions() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "processes other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Procesos", on: engine, with: other)
        let projectID = try XCTUnwrap(EngineID.app(project.id))
        let defined = try await other.call(RPCMethods.ProcessDefine.self, .init(
            projectID: project.id, name: "servidor", command: "sleep 60"), timeout: .seconds(5)).process
        let processID = try XCTUnwrap(EngineID.app(defined.id))

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")

        func agree(_ seconds: Double, _ what: String,
                   also: @escaping @MainActor ([ProcessRow]) -> Bool = { _ in true }) async throws {
            var shown = "", listed = ""
            do {
                try await waitUntil(seconds, what) {
                    let list = try await other.call(RPCMethods.ProcessList.self, .init(projectID: project.id),
                                                    timeout: .seconds(5)).processes.compactMap(ProcessRow.init(wire:))
                    let rows = appState.projects.first { $0.id == projectID }?.processes.map(ProcessRow.init) ?? []
                    shown = "\(rows)"
                    listed = "\(list)"
                    return rows == list && also(list)
                }
            } catch {
                throw IOSScenarioFailure("\(error)\n  AppState: \(shown)\n  process.list: \(listed)")
            }
        }
        try await agree(5, "the project carries the process") { $0.map(\.id) == [processID] }
        try await waitUntil(2, "the panel has its source") { connection.projectData.followedProcesses(of: projectID) != nil }
        let actions = connection.projectData.processActions(projectId: projectID, openURL: { _ in })
        XCTAssertTrue(actions.isEnabled)

        actions.start(processID)
        try await agree(5, "started") { $0.first?.state == .running }
        actions.stop(processID)
        try await agree(10, "stopped") { $0.first.map { !$0.state.isAlive } == true }
        actions.restart(processID)
        try await agree(10, "restarted") { $0.first?.state == .running }

        let watcher = ProjectProcess(name: "vigilante", command: "sleep 30")
        XCTAssertNil(actions.save(watcher))
        try await agree(5, "saved") { $0.contains { $0.id == watcher.id && $0.name == "vigilante" } }
        var renamed = watcher
        renamed.name = "vigilante 2"
        XCTAssertNil(actions.save(renamed))
        try await agree(5, "changed") { $0.contains { $0.id == watcher.id && $0.name == "vigilante 2" } }

        actions.remove(watcher.id)
        try await agree(10, "removed") { rows in !rows.contains { $0.id == watcher.id } }
        actions.stop(processID)
        try await agree(10, "stopped at the end") { $0.first.map { !$0.state.isAlive } == true }
    }

    /// Koe on the engine (`koe.ensure`, a fake claude that posts a decision)
    /// puts it in the connection's `decisions`, with `koePaused` as `decision.list` says;
    /// pausing sends `decision.pause`, and both follow `decision.removed`/`decision.paused`.
    @MainActor
    func testDecisionsReachTheInboxAndTakeAnswerAndPause() async throws {
        let mcpOut = FileManager.default.temporaryDirectory.appendingPathComponent("koe-ios-mcp-\(UUID().uuidString).jsonl")
        addTeardownBlock { try? FileManager.default.removeItem(at: mcpOut) }
        let script = DeviceAgentScript(turns: ["Pregunta": [DeviceAgentScript.call("post_decision", [
            "title": "¿MQTT o HTTP?", "context": "La telemetría necesita un transporte.",
            "options": ["MQTT", ["label": "HTTP", "detail": "Más sencillo"]] as [Any], "recommendation": 0,
        ])]])
        let engine = try await startTCPEngine(try agentEngineOptions(script: script, mcpOut: mcpOut))
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "decisions other")
        try await connectOrFail(other, engine)

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let rpcs = SessionRPCLog()
        await connection.client.setRPCObserver(rpcs.observer)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        try await waitUntil(5, "koePaused from decision.list") { appState.koePaused == false }
        XCTAssertTrue(connection.decisions.isEmpty)

        let koe = try await other.call(RPCMethods.KoeEnsure.self, .init(), timeout: .seconds(20)).session
        let koeID = try XCTUnwrap(EngineID.app(koe.id))
        _ = try await other.call(RPCMethods.SessionSend.self, .init(
            sessionID: koe.id, messageID: UUID().uuidString.lowercased(), text: "Pregunta", voice: nil),
            timeout: .seconds(20))
        do {
            try await waitUntil(30, "the decision on the connection") { !connection.decisions.isEmpty }
        } catch {
            throw IOSScenarioFailure("\(error)\n  mcp: \((try? String(contentsOf: mcpOut, encoding: .utf8)) ?? "-")\n\(engine.logSinceStart())")
        }
        let listed = try await other.call(RPCMethods.DecisionList.self, .init(), timeout: .seconds(5))
        XCTAssertEqual(connection.decisions.map(\.id), listed.decisions.compactMap { EngineID.app($0.id) })
        let item = try XCTUnwrap(connection.decisions.first)
        XCTAssertEqual(connection.decision(item.id), item)
        XCTAssertEqual(item.title, "¿MQTT o HTTP?")
        XCTAssertEqual(item.options.map(\.label), ["MQTT", "HTTP"])
        XCTAssertEqual(item.options.last?.detail, "Más sencillo")
        XCTAssertEqual(item.recommendation, 0)
        XCTAssertEqual(item.sessionId ?? koeID, koeID)
        XCTAssertEqual(appState.koePaused, listed.koePaused)

        connection.setKoePaused(true)
        try await waitUntil(5, "decision.paused") {
            try await other.call(RPCMethods.DecisionList.self, .init(), timeout: .seconds(5)).koePaused
        }
        // The engine may say «paused» before this client has the call's answer (and its record).
        _ = try await waitForRPC(RPCMethods.DecisionPause.name, in: rpcs)
        XCTAssertEqual(rpcs.count(RPCMethods.DecisionPause.name), 1)
        XCTAssertEqual(appState.koePaused, true)
        // Another client resumes Koe: `decision.paused` reaches AppState.
        _ = try await other.call(RPCMethods.DecisionPause.self, .init(paused: false), timeout: .seconds(5))
        try await waitUntil(2, "AppState follows decision.paused") { appState.koePaused == false }

        // Answered elsewhere («Lo que te espera» on another device): it leaves the connection's list.
        _ = try await other.call(RPCMethods.DecisionAnswer.self, .init(
            decisionID: EngineID.wire(item.id), optionIndex: 1, text: "y documéntalo"), timeout: .seconds(5))
        try await waitUntil(5, "the answered item leaves the connection") { connection.decisions.isEmpty }
    }

    /// The registry's list is `autonomy_log.list`'s.
    @MainActor
    func testAutonomyLogIsTheEnginesList() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "log other")
        try await connectOrFail(other, engine)
        // Pausing Koe is one of the log's items.
        _ = try await other.call(RPCMethods.DecisionPause.self, .init(paused: true), timeout: .seconds(5))
        _ = try await other.call(RPCMethods.DecisionPause.self, .init(paused: false), timeout: .seconds(5))

        let connection = try hostConnection(engine, paired, appState: AppState())
        let rpcs = SessionRPCLog()
        await connection.client.setRPCObserver(rpcs.observer)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        let log = connection.autonomyLog
        await log.reload()
        XCTAssertNil(log.error)
        let listed = try await other.call(RPCMethods.AutonomyLogList.self, .init(), timeout: .seconds(5))
        XCTAssertEqual(log.items.map(\.id), listed.items.map(\.id))
        XCTAssertEqual(log.items.map(\.kind.rawValue), listed.items.map(\.kind.rawValue))
        XCTAssertEqual(log.hasMore, listed.hasMore)
        XCTAssertEqual(rpcs.count(RPCMethods.AutonomyLogList.name), 1)
        XCTAssertFalse(log.items.isEmpty, "pausing and resuming Koe left items: \(listed.items)")
    }

    /// The offline state: with the engine stopped every tab answers «no connection» at once
    /// (`isConnected == false`, no wait without end) and shows nothing of the old data.
    @MainActor
    func testOfflineTabsAnswerAtOnce() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "offline other")
        try await connectOrFail(other, engine)
        let project = try await createProject("SinConexion", on: engine, with: other)
        let projectID = try XCTUnwrap(EngineID.app(project.id))
        let session = try await createSession("sin-conexion", in: project, with: other)
        let sessionID = try XCTUnwrap(EngineID.app(session.id))
        let root = URL(fileURLWithPath: session.fullPath, isDirectory: true)
        try "hola\n".write(to: root.appendingPathComponent("leeme.txt"), atomically: true, encoding: .utf8)

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        let files = connection.fileExplorers.dataSource(for: sessionID)
        let listed = await files.children(of: root, depth: 0)
        XCTAssertTrue(listed.contains { $0.url.lastPathComponent == "leeme.txt" })
        let log = connection.autonomyLog
        await log.reload()
        XCTAssertNil(log.error)

        _ = try engine.stop()
        try await waitUntil(5, "the connection sees the engine gone") { !connection.isConnected }

        func quickly<T>(_ what: String, _ work: @MainActor () async throws -> T) async rethrows -> T {
            let started = Date()
            let value = try await work()
            XCTAssertLessThan(Date().timeIntervalSince(started), 2, "\(what) waited")
            return value
        }
        let offlineListing = await quickly("files.list") { await files.children(of: root, depth: 0) }
        XCTAssertTrue(offlineListing.isEmpty)
        let offlineRead = await quickly("files.read") { await files.readFile(at: root.appendingPathComponent("leeme.txt")) }
        XCTAssertEqual(offlineRead, .unreadable)
        let offlineChanges = await quickly("git.changes") {
            try? await connection.gitDiffs.dataSource(for: sessionID).loadAllChanges(repo: root)
        }
        XCTAssertNil(offlineChanges, "no answer is not a repository without changes")
        await quickly("autonomy_log.list") { await log.reload() }
        XCTAssertEqual(log.error, L10n.knowledgeRemoteNoConnection)
        do {
            _ = try await quickly("knowledge.save") {
                try await connection.projectData.knowledge(for: .project(projectID)).actions.save(KnowledgeEdit(
                    id: nil, kind: .note, slug: nil, title: "x", summary: "y", tags: [], body: "z"))
            }
            XCTFail("saved without a connection")
        } catch {
            XCTAssertEqual(error.localizedDescription, L10n.knowledgeRemoteNoConnection)
        }
        let actions = connection.projectData.processActions(projectId: projectID, openURL: { _ in })
        XCTAssertFalse(actions.isEnabled, "the processes panel is disabled without a connection")
        connection.setKoePaused(true)
        XCTAssertNotEqual(appState.koePaused, true, "nothing is shown as done without a connection")
    }

    // MARK: Helpers

    /// What the knowledge tab shows of an entry.
    struct KnowledgeRow: Equatable, CustomStringConvertible {
        let id: UUID
        let title: String
        let kind: String
        let reviewed: Bool

        init(_ entry: KoeCode.KnowledgeEntry) {
            id = entry.id
            title = entry.title
            kind = entry.kind.rawValue
            reviewed = entry.reviewed
        }

        var description: String { "\(title)[\(kind)\(reviewed ? ",reviewed" : "")]" }
    }

    /// `knowledge.list` of a scope, as the browser sorts it.
    func knowledgeRows(_ scope: KoeCode.KnowledgeScope, with client: EngineClient) async throws -> [KnowledgeRow] {
        let wire = scope.engineWire
        let list = try await client.call(RPCMethods.KnowledgeList.self, .init(scope: wire.scope, projectID: wire.projectID),
                                         timeout: .seconds(5))
        return EngineKnowledgeWire.sorted(list.entries).map(KnowledgeRow.init)
    }

    func saveKnowledge(_ title: String, body: String, scope: KoeWire.KnowledgeScope, projectID: String?,
                       with client: EngineClient) async throws -> UUID {
        let result = try await client.call(RPCMethods.KnowledgeSave.self, .init(
            scope: scope, projectID: projectID, kind: .note, title: title, description: "Cuándo leerla", body: body),
            timeout: .seconds(5))
        return try XCTUnwrap(EngineID.app(result.entry.id))
    }

    /// What the processes panel shows of a process.
    struct ProcessRow: Equatable, CustomStringConvertible {
        let id: UUID
        let name: String
        let command: String
        let state: KoeCode.ProjectProcessState

        init(_ summary: ProjectProcessSummary) {
            id = summary.id
            name = summary.name
            command = summary.command
            state = summary.state
        }

        init?(wire: KoeWire.ProjectProcess) {
            guard let summary = EngineProcessWire.summary(wire) else { return nil }
            self.init(summary)
        }

        var description: String { "\(name)[\(state.wireName)]" }
    }

    /// The engine's options with a fake claude whose prompts run `koecode` MCP tool calls.
    func agentEngineOptions(script: DeviceAgentScript, mcpOut: URL) throws -> EngineHarness.Options {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-ios-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        let scriptURL = dir.appendingPathComponent("script.json")
        try script.write(to: scriptURL, mcpOut: mcpOut)
        var options = EngineHarness.Options()
        options.fakeClaudeScript = scriptURL
        options.requiresFakeClaude = true
        return options
    }

    @MainActor
    func waitForRPC(_ method: String, in log: SessionRPCLog, seconds: Double = 5) async throws -> EngineRPCRecord {
        try await waitUntil(seconds, "\(method) sent") { log.count(method) > 0 }
        return try XCTUnwrap(log.calls(method).first)
    }


    /// What `git status --porcelain` says of a folder: staged, unstaged and untracked paths.
    struct GitStatusSets: Equatable {
        var staged: Set<String> = []
        var unstaged: Set<String> = []
        var untracked: Set<String> = []
    }

    func gitStatus(in folder: URL) throws -> GitStatusSets {
        var sets = GitStatusSets()
        for line in try git(["status", "--porcelain", "-uall"], in: folder).split(separator: "\n") {
            let chars = Array(line)
            guard chars.count > 3 else { continue }
            let path = String(chars[3...])
            if chars[0] == "?" { sets.untracked.insert(path); continue }
            if chars[0] != " " { sets.staged.insert(path) }
            if chars[1] != " " { sets.unstaged.insert(path) }
        }
        return sets
    }

    @discardableResult
    func git(_ arguments: [String], in folder: URL) throws -> String {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/git")
        process.arguments = arguments
        process.currentDirectoryURL = folder
        var environment = ProcessInfo.processInfo.environment
        environment["GIT_CONFIG_NOSYSTEM"] = "1"
        environment["GIT_CONFIG_GLOBAL"] = "/dev/null"
        process.environment = environment
        let output = Pipe()
        process.standardOutput = output
        process.standardError = output
        try process.run()
        let data = output.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        let text = String(decoding: data, as: UTF8.self)
        guard process.terminationStatus == 0 else {
            throw IOSScenarioFailure("git \(arguments.joined(separator: " ")): \(text)")
        }
        return text
    }
}

/// A count a main-actor callback bumps.
@MainActor
final class IOSCounter {
    var value = 0
}
