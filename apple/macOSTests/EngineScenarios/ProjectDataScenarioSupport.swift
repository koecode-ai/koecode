// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// The pieces every project-data scenario is built from: a child engine with the
// fake claude, a KoeWire client, a project P on the
// engine with the same id as the app's `Project`, an engine session of P whose fake claude
// calls the `koecode` MCP tools, an rpc observer per project, and the checksums of the
// app's files. This file imports KoeWire: the app's task types go by the aliases below.

typealias ScenarioTaskStatus = KoeCode.TaskStatus
typealias ScenarioTaskScope = KoeCode.TaskScope
typealias ScenarioProject = KoeCode.LegacyProject

/// One engine and the app's side of one project-data scenario.
@MainActor
final class ProjectDataRig {
    let harness: EngineHarness
    /// The client the app's sources use (`EngineService.engine()` in the app).
    let client: EngineClient
    /// Every rpc `client` sent.
    let rpcs: ProjectDataRPCLog
    /// The app's data folder of the test (`Tasks/`, `Knowledge/`…), the engine's
    /// `KOECODE_APP_DIR` too. Never the user's.
    var appDir: URL { harness.appDir }
    /// The MCP exchanges of the fake claude (`MCPSession.out`), one JSON line each.
    let mcpOut: URL
    /// The app's saved projects.
    var projects: [ScenarioProject] = []
    private(set) lazy var projectData = EngineProjectData(engine: { [client] in client })

    init(harness: EngineHarness, client: EngineClient, rpcs: ProjectDataRPCLog, mcpOut: URL) {
        self.harness = harness
        self.client = client
        self.rpcs = rpcs
        self.mcpOut = mcpOut
    }

    /// `Tasks/` of the app's data folder of the test.
    var tasksDir: URL { appDir.appendingPathComponent("Tasks", isDirectory: true) }

    func tasksFile(of projectId: UUID) -> URL {
        tasksDir.appendingPathComponent("\(projectId.uuidString).json")
    }

    // MARK: Projects

    /// P: created in the engine with `project.create` (its root a folder of the harness), and
    /// the app's `Project` with the engine's id.
    func engineProject(named name: String) async throws -> ScenarioProject {
        let root = harness.root.appendingPathComponent("projects/\(name)", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let created = try await client.call(RPCMethods.ProjectCreate.self,
                                            .init(name: name, rootDirectory: root.path), timeout: .seconds(10))
        let id = try XCTUnwrap(EngineID.app(created.project.id), "engine project id \(created.project.id)")
        let project = ScenarioProject(id: id, name: name)
        projects.append(project)
        return project
    }

    /// A copy of the app's tasks of `projectId` as an old version left it: `Tasks/<id>.json`
    /// with these titles. Its checksum must not change.
    func seedAppTasks(of projectId: UUID, titles: [String]) {
        let store = TaskStore(fileURL: tasksFile(of: projectId))
        for title in titles { _ = store.addTask(title: title) }
    }

    // MARK: The engine's agent

    /// An engine session of `project` (`session.create` by KoeWire) running the fake claude, once
    /// its agent is ready for a prompt.
    func startAgentSession(of project: ScenarioProject, name: String = "agente") async throws -> String {
        let created = try await client.call(RPCMethods.SessionCreate.self,
                                            .init(projectID: EngineID.wire(project.id), name: name),
                                            timeout: .seconds(10))
        let id = created.session.id
        try await projectDataWaitUntil(20, "the engine session \(name) ready") { [client] in
            let list = try await client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            guard let session = list.sessions.first(where: { $0.id == id }) else { return false }
            return session.status == .running && session.activity == .idle
        }
        return id
    }

    /// Types `prompt` into the engine session; its turn runs the script's MCP calls.
    func send(_ prompt: String, to sessionId: String) async throws {
        _ = try await client.call(RPCMethods.SessionSend.self,
                                  .init(sessionID: sessionId, messageID: EngineID.wire(UUID()), text: prompt),
                                  timeout: .seconds(10))
    }

    /// The `tools/call` exchanges the fake claude recorded for the turn of `prompt`.
    func mcpToolCalls(forPrompt prompt: String) -> [[String: Any]] {
        guard let text = try? String(contentsOf: mcpOut, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap { line in
            guard let data = line.data(using: .utf8),
                  let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  object["prompt"] as? String == prompt, object["method"] as? String == "tools/call" else { return nil }
            return object
        }
    }

    // MARK: The engine's view of the data

    /// `knowledge.list` of a project, through a fresh rpc.
    func engineKnowledge(of projectId: UUID) async throws -> [KoeWire.KnowledgeEntry] {
        try await client.call(RPCMethods.KnowledgeList.self,
                              .init(scope: .project, projectID: EngineID.wire(projectId)), timeout: .seconds(5)).entries
    }

    /// `knowledge.get` of an entry of a project, through a fresh rpc.
    func engineKnowledgeEntry(_ id: UUID, of projectId: UUID) async throws -> KnowledgeGetResult {
        try await client.call(RPCMethods.KnowledgeGet.self,
                              .init(scope: .project, projectID: EngineID.wire(projectId), entryID: EngineID.wire(id)),
                              timeout: .seconds(5))
    }

    /// `Knowledge/` of the app's data folder of the test.
    var knowledgeDir: URL { appDir.appendingPathComponent("Knowledge", isDirectory: true) }

    /// `Knowledge/projects/<id>`: a project's knowledge in the app.
    func knowledgeFolder(of projectId: UUID) -> URL {
        knowledgeDir.appendingPathComponent("projects/\(projectId.uuidString)", isDirectory: true)
    }

    /// A copy of the app's knowledge of `projectId` as an old version left it: one note in
    /// `Knowledge/projects/<id>`. Its checksum must not change.
    func seedAppKnowledge(of projectId: UUID) throws {
        let folder = knowledgeFolder(of: projectId)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try Data("texto de la app\n".utf8).write(to: folder.appendingPathComponent("copia-de-la-app.md"))
    }

    /// `task.list` of a project, through a fresh rpc.
    func engineTasks(of projectId: UUID) async throws -> [KoeWire.TaskType] {
        try await client.call(RPCMethods.TaskList.self,
                              .init(scope: .project, scopeID: EngineID.wire(projectId)), timeout: .seconds(5)).tasks
    }
}

/// The fake claude's script for the engine's agent: each prompt that starts with a key of
/// `turns` runs that turn's MCP tool calls (`koecode mcp`, as the CLI does) and ends the turn.
/// String arguments may use `{{prompt}}`.
struct ProjectDataAgentScript {
    var turns: [String: [[String: Any]]]

    func write(to url: URL, mcpOut: URL) throws {
        var cases: [String: Any] = [:]
        for (prefix, calls) in turns {
            cases[prefix] = [["mcp": ["out": mcpOut.path, "calls": calls]]]
        }
        let script: [String: Any] = ["turns": [[
            ["prompt_cases": cases, "default": []],
            ["say": "Hecho: {{prompt}}"],
            ["hook": "Stop", "fields": ["stop_hook_active": false]],
        ]]]
        try JSONSerialization.data(withJSONObject: script, options: [.prettyPrinted, .sortedKeys]).write(to: url)
    }

    /// `knowledge` `save` of a project note titled with the prompt.
    static func saveNote(prefix: String, body: String) -> ProjectDataAgentScript {
        ProjectDataAgentScript(turns: [prefix: [["name": "knowledge", "arguments": [
            "action": "save", "kind": "note", "title": "{{prompt}}",
            "description": "Cuándo leerla", "body": body,
        ] as [String: Any]]]])
    }

    /// `create_task` with the prompt after `prefix` as its title, in `area`.
    static func createTask(prefix: String, area: String?) -> ProjectDataAgentScript {
        var arguments: [String: Any] = ["title": "{{prompt}}"]
        if let area { arguments["area"] = area }
        return ProjectDataAgentScript(turns: [prefix: [["name": "create_task", "arguments": arguments]]])
    }
}

/// The rpcs a client sent, by project: the ones whose params name it as `scope_id` (tasks,
/// knowledge) or `project_id` (processes, plans, MCP configuration).
final class ProjectDataRPCLog: @unchecked Sendable {
    private let lock = NSLock()
    private var records: [EngineRPCRecord] = []

    var observer: EngineRPCObserver {
        { [weak self] record in self?.lock.withLock { self?.records.append(record) } }
    }

    var all: [EngineRPCRecord] { lock.withLock { records } }

    /// The methods sent about `projectId`, in order, those starting with `prefix` only.
    func methods(about projectId: UUID, prefix: String = "") -> [String] {
        let wire = EngineID.wire(projectId)
        return all.filter { record in
            guard record.method.hasPrefix(prefix) else { return false }
            return [record.params["scope_id"], record.params["project_id"]].contains { value in
                if case .string(let id)? = value { return id.lowercased() == wire }
                return false
            }
        }.map(\.method)
    }

    /// The `knowledge.*` rpcs of the global scope (there must be none).
    var globalKnowledgeMethods: [String] {
        all.filter { record in
            guard record.method.hasPrefix("knowledge.") else { return false }
            if case .string(let scope)? = record.params["scope"] { return scope == "global" }
            return record.params["project_id"] == nil
        }.map(\.method)
    }

    func count(of method: String) -> Int {
        all.filter { $0.method == method }.count
    }
}

/// Fingerprints of the app's files: the same before and after means 0 writes.
enum FolderChecksum {
    /// A file's SHA-256, or "absent".
    static func file(_ url: URL) -> String {
        guard let data = FileManager.default.contents(atPath: url.path) else { return "absent" }
        return SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }

    /// A folder's tree (relative paths and contents), or "absent".
    static func tree(_ url: URL) -> String {
        let fm = FileManager.default
        var isDirectory: ObjCBool = false
        guard fm.fileExists(atPath: url.path, isDirectory: &isDirectory) else { return "absent" }
        guard isDirectory.boolValue else { return file(url) }
        var hasher = SHA256()
        let paths = (fm.enumerator(atPath: url.path)?.compactMap { $0 as? String } ?? []).sorted()
        for path in paths {
            hasher.update(data: Data(path.utf8))
            hasher.update(data: Data(file(url.appendingPathComponent(path)).utf8))
        }
        return hasher.finalize().map { String(format: "%02x", $0) }.joined()
    }
}

/// Polls `condition` until it holds, every 20 ms, failing after `seconds`.
@MainActor
func projectDataWaitUntil(_ seconds: Double, _ what: String, _ condition: () async throws -> Bool) async throws {
    let deadline = Date().addingTimeInterval(seconds)
    var lastError: Error?
    while true {
        do {
            if try await condition() { return }
        } catch {
            lastError = error
        }
        if Date() >= deadline {
            throw TimedOut(what: what + (lastError.map { " (last error: \($0))" } ?? ""))
        }
        try await Task.sleep(for: .milliseconds(20))
    }
}

@MainActor
extension EngineScenarios {
    /// A child engine with the fake claude running `script`, and a client of the app's on it.
    func projectDataRig(script: ProjectDataAgentScript = ProjectDataAgentScript(turns: [:]),
               reconnectDelay: Duration = .milliseconds(100),
               claudeJSON: [String: Any]? = nil)
        async throws -> ProjectDataRig {
        let scratch = try engineScratchFolder()
        let mcpOut = scratch.appendingPathComponent("mcp.jsonl")
        let scriptURL = scratch.appendingPathComponent("script.json")
        try script.write(to: scriptURL, mcpOut: mcpOut)
        var options = EngineHarness.Options()
        options.fakeClaudeScript = scriptURL
        options.requiresFakeClaude = true
        if let claudeJSON {
            let url = scratch.appendingPathComponent("claude.json")
            try JSONSerialization.data(withJSONObject: claudeJSON, options: [.prettyPrinted, .sortedKeys]).write(to: url)
            options.claudeJSONFixture = url
        }
        let harness = try startEngine(options)

        let rpcs = ProjectDataRPCLog()
        let client = projectDataClient(on: harness, reconnectDelay: reconnectDelay)
        await client.setRPCObserver(rpcs.observer)
        let state = await client.connect()
        guard state.isConnected else {
            throw TimedOut(what: "connecting to the engine: \(state)\n\(harness.logSinceStart())")
        }
        return ProjectDataRig(harness: harness, client: client, rpcs: rpcs, mcpOut: mcpOut)
    }

    /// A client like `EngineService`'s, on the harness's socket.
    func projectDataClient(on harness: EngineHarness, reconnectDelay: Duration = .milliseconds(100)) -> EngineClient {
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = reconnectDelay
        timing.reconnectMaxDelay = max(reconnectDelay, .seconds(1))
        let client = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: harness.socketPath),
            client: ClientInfo(kind: .macApp, deviceName: "project data", appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing))
        addTeardownBlock { await client.disconnect() }
        return client
    }
}
