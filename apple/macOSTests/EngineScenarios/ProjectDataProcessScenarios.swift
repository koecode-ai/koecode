// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// Project data, the processes: a project's processes are defined, run and stopped by the
// engine for the Mac's panel and chips and the agent's MCP process tools (the app runs none of
// its own). KoeWire has its own process types: the app's go by
// the aliases below.

private typealias AppProcess = KoeCode.ProjectProcess
private typealias AppProcessState = KoeCode.ProjectProcessState

/// The app's side of the processes of one scenario: the service every consumer goes through,
/// over the rig's projects, with `savedProjects` in a defaults suite of the test.
@MainActor
private final class ProcessesProbe {
    let rig: ProjectDataRig
    let defaults: UserDefaults
    private(set) lazy var service = ProjectProcessService(projectData: rig.projectData)

    init(rig: ProjectDataRig) {
        self.rig = rig
        defaults = rig.harness.makeDefaultsSuite().defaults
        saveProjects()
    }

    /// As `SessionStore` saves them.
    func saveProjects() {
        defaults.set(try? JSONEncoder().encode(rig.projects), forKey: "savedProjects")
    }

    /// The fingerprint of a project's entry in `savedProjects` of the suite.
    func savedEntry(of projectId: UUID) throws -> String {
        let data = try XCTUnwrap(defaults.data(forKey: "savedProjects"))
        let projects = try JSONSerialization.jsonObject(with: data) as? [[String: Any]] ?? []
        let entry = try XCTUnwrap(projects.first { ($0["id"] as? String) == projectId.uuidString })
        return String(decoding: try JSONSerialization.data(withJSONObject: entry, options: [.sortedKeys]), as: UTF8.self)
    }
}

/// The command lines of the test host's own children: an old app ran a process in a PTY of
/// its own (its shell ran the process's command). The engine's processes are the engine's
/// children, not these. The scenarios' commands end with a builtin so the shell does not
/// `exec` the last one and keeps the command (with its marker) in its arguments.
private func hostChildrenCommands() throws -> [String] {
    let me = ProcessInfo.processInfo.processIdentifier
    return try processCommands().filter { $0.parent == me }.map(\.command)
}

/// Every process's parent and command line.
private func processCommands() throws -> [(parent: Int32, command: String)] {
    let ps = Process()
    ps.executableURL = URL(fileURLWithPath: "/bin/ps")
    ps.arguments = ["-A", "-ww", "-o", "ppid=,command="]
    let pipe = Pipe()
    ps.standardOutput = pipe
    try ps.run()
    let data = pipe.fileHandleForReading.readDataToEndOfFile()
    ps.waitUntilExit()
    return String(decoding: data, as: UTF8.self).split(separator: "\n").compactMap { line in
        let fields = line.trimmingCharacters(in: .whitespaces).split(separator: " ", maxSplits: 1)
        guard fields.count == 2, let parent = Int32(fields[0]) else { return nil }
        return (parent, String(fields[1]))
    }
}

@MainActor
extension EngineScenarios {
    // MARK: The panel, the chips and the app's MCP

    /// The engine's agent defines and starts a process through `koecode mcp`; the
    /// panel's source has it running in under 2 s with its name, command and URL. The panel
    /// then stops, restarts, edits and removes it, each in the engine (`process.list`); its
    /// output is the engine's `process.output`, also through the app's `get_process_output`
    /// with `project` = P. The app launches no PTY for P and P's `savedProjects` entry does not
    /// change.
    func testProcessesTheAgentsProcessAndThePanelsActions() async throws {
        let marker = "d1p-\(UUID().uuidString.prefix(8))"
        let script = ProjectDataAgentScript(turns: ["Proceso:": [
            ["name": "define_process", "arguments": [
                "name": "web", "command": "echo listo-\(marker); sleep 120; echo fin-\(marker)", "url": "http://localhost:4321",
            ] as [String: Any]],
            ["name": "start_process", "arguments": ["process": "web"] as [String: Any]],
        ]])
        let rig = try await projectDataRig(script: script)
        let p = try await rig.engineProject(named: "P-motor")
        let processes = ProcessesProbe(rig: rig)
        let service = processes.service
        let savedBefore = try processes.savedEntry(of: p.id)
        let source = service.engineSource(for: p.id)
        try await projectDataWaitUntil(10, "the first process.list") { source.status == .ready }
        XCTAssertEqual(service.summaries(for: p.id), [])

        // The agent's process, running.
        let session = try await rig.startAgentSession(of: p)
        let prompt = "Proceso: web"
        try await rig.send(prompt, to: session)
        var shownAt: Date?
        try await projectDataWaitUntil(30, "the agent's process running in the panel") {
            if shownAt == nil, source.summaries.contains(where: { $0.name == "web" && $0.state == .running }) {
                shownAt = Date()
            }
            return shownAt != nil
        }
        let listed = try await rig.engineProcesses(of: p.id)
        let wire = try XCTUnwrap(listed.first { $0.name == "web" })
        let startedAt = try XCTUnwrap(wire.startedAt)
        XCTAssertLessThan(try XCTUnwrap(shownAt).timeIntervalSince(EngineTaskWire.date(startedAt)), 2, "within 2 s")
        let shown = try XCTUnwrap(service.summaries(for: p.id).first)
        let id = try XCTUnwrap(EngineID.app(wire.id))
        XCTAssertEqual(shown.id, id)
        XCTAssertEqual(shown.command, "echo listo-\(marker); sleep 120; echo fin-\(marker)")
        XCTAssertEqual(shown.url, "http://localhost:4321")
        XCTAssertEqual(service.state(of: id, in: p.id), .running)
        XCTAssertFalse(try processCommands().filter { $0.command.contains(marker) }.isEmpty,
                       "the engine's shell runs it, and the check of the app's PTYs below can see it")
        XCTAssertEqual(try hostChildrenCommands().filter { $0.contains(marker) }, [], "not a PTY of the app")

        // Its output, from process.output.
        try await projectDataWaitUntil(10, "the line it printed") {
            if case .success(let lines) = await service.outputTail(of: id, in: p.id, lines: 100) {
                return lines.contains { $0.contains("listo-\(marker)") }
            }
            return false
        }
        // The panel's actions, each in the engine.
        func engineState() async throws -> KoeWire.ProjectProcessState? {
            try await rig.engineProcesses(of: p.id).first { $0.id == wire.id }?.state
        }
        let stopped = await service.stop(id, in: p.id)
        XCTAssertNil(stopped)
        let stoppedInEngine = try await engineState()
        XCTAssertEqual(stoppedInEngine, .stopped)
        try await projectDataWaitUntil(5, "the panel stopped") { service.state(of: id, in: p.id) == .stopped }

        if case .failure(let error) = await service.restart(id, in: p.id) { XCTFail("restart: \(error)") }
        let restartedInEngine = try await engineState()
        XCTAssertEqual(restartedInEngine, .running)
        try await projectDataWaitUntil(5, "the panel running again") { service.state(of: id, in: p.id) == .running }

        var edited = shown.definition
        edited.command = "echo otra-\(marker); sleep 120; echo fin-\(marker)"
        edited.url = "http://localhost:4322"
        if case .failure(let error) = await service.save(edited, in: p.id) { XCTFail("save: \(error)") }
        let afterEdit = try await rig.engineProcesses(of: p.id)
        XCTAssertEqual(afterEdit.map(\.command), ["echo otra-\(marker); sleep 120; echo fin-\(marker)"])
        XCTAssertEqual(afterEdit.first?.url, "http://localhost:4322")
        try await projectDataWaitUntil(5, "the panel's edited process") {
            service.summaries(for: p.id).first?.url == "http://localhost:4322"
        }

        let removed = await service.remove(id, from: p.id)
        XCTAssertNil(removed)
        let afterRemove = try await rig.engineProcesses(of: p.id)
        XCTAssertEqual(afterRemove, [])
        try await projectDataWaitUntil(5, "the process gone from the panel") { service.summaries(for: p.id).isEmpty }

        let reads: Set<String> = [RPCMethods.ProcessList.name, RPCMethods.ProcessOutput.name]
        XCTAssertEqual(rig.rpcs.methods(about: p.id, prefix: "process.").filter { !reads.contains($0) },
                       ["process.stop", "process.restart", "process.define", "process.remove"])

        // No PTY of the app for P, and P's entry in savedProjects untouched.
        XCTAssertEqual(try hostChildrenCommands().filter { $0.contains(marker) }, [])
        XCTAssertEqual(try processes.savedEntry(of: p.id), savedBefore, "savedProjects entry of P untouched")
        XCTAssertNil(rig.projects.first { $0.id == p.id }?.processes)
    }
}

extension ProjectDataRig {
    /// `process.list` of a project, through a fresh rpc.
    func engineProcesses(of projectId: UUID) async throws -> [KoeWire.ProjectProcess] {
        try await client.call(RPCMethods.ProcessList.self, .init(projectID: EngineID.wire(projectId)),
                              timeout: .seconds(5)).processes
    }
}
