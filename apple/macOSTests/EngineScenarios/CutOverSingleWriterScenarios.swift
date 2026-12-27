// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// After the cut-over the engine is the only writer. The app's data stays still on disk while
// the chat, permission, terminal, lifecycle and project-data flows run on engine sessions, no
// folder keeps a hook of the app (the user's hooks and `allow` stay), and no session writes one
// again. Against a child engine of the harness started as the app starts it
// (`CutOverFixture.swift`); the flows reuse the project-data scenarios' script and helpers
// (`ProjectDataAgentScript`, `ProjectDataRig`, `FolderChecksum`).

@MainActor
extension CutOverScenarios {
    /// The fake claude's turn of the project-data flows: the agent's task, a note of the project's
    /// knowledge, a process defined and started, and a plan, all through `koecode mcp`.
    static let singleWriterFlows = ProjectDataAgentScript(turns: ["Flujos:": [
        ["name": "create_task", "arguments": ["title": "{{prompt}}"]],
        ["name": "knowledge", "arguments": [
            "action": "save", "kind": "note", "title": "{{prompt}}",
            "description": "Cuándo leerla", "body": "nota del motor",
        ] as [String: Any]],
        ["name": "define_process", "arguments": ["name": "a14", "command": "echo a14-13"] as [String: Any]],
        ["name": "start_process", "arguments": ["process": "a14"] as [String: Any]],
        ["name": "create_plan", "arguments": [
            "title": "{{prompt}}", "goal": "Un solo escritor", "steps": [["title": "Escribir"]],
        ] as [String: Any]],
    ]])

    // MARK: The app's data stays still

    /// `savedProjects`, `savedSessions`, `.koecode/tasks/`, `autonomy/`
    /// and `Plans/` (and `trusted_devices.json`) keep their checksums through the cut-over and
    /// a turn of the fake claude, the agent's `create_task`, a process, a note of the project
    /// and a plan, on an engine session; the marker is the only new key of the suite.
    func testTheAppsDataStaysStillWhileTheEngineWrites() async throws {
        let rig = try await cutOverRig(script: Self.singleWriterFlows)
        // The keys of the open sessions are on every Mac that used KoeCode (the fixture's
        // store starts empty); the app keeps writing them on the engine.
        UserDefaults.standard.set([String](), forKey: MacSessionLaunch.lastRunningSessionIdsKey)
        UserDefaults.standard.set(rig.app.appKoe.id.uuidString, forKey: "lastActiveSessionId")
        let domain = try XCTUnwrap(Bundle.main.bundleIdentifier)
        func suiteKeys() -> Set<String> {
            Set(UserDefaults.standard.persistentDomain(forName: domain)?.keys.map { $0 } ?? [])
        }
        let keysBefore = suiteKeys()
        let before = rig.appDataChecksums()

        rig.assertCutOverDone(await rig.launch())
        XCTAssertEqual(suiteKeys().subtracting(keysBefore), [EngineLaunch.markerKey],
                       "new keys of the suite after the cut-over")

        // An engine session of P1, opened by the app as the user opens it.
        let p1 = rig.projects[0]
        let config = rig.launchedSessions[0]
        try await waitUntil(15, "\(config.name) shown from the engine") { rig.manager.actions.isEngineSession(config.id) }
        rig.manager.launchSession(try XCTUnwrap(rig.manager.sidebar.sessions.first { $0.id == config.id }))
        let session = try XCTUnwrap(rig.manager.mounted.first { $0.id == config.id }, "P1's session did not open")
        let provider = try XCTUnwrap(rig.manager.engineHost?.list?.feed(for: session.id), "not an HostSessionFeed")
        try await waitUntil(20, "P1's session idle in the engine") {
            provider.session(session.id)?.status == .running && provider.session(session.id)?.activity == .idle
        }

        // A turn of the fake claude.
        rig.app.sendPrompt("hola motor", to: config.id)
        try await waitUntil(20, "the fake claude's reply") {
            rig.app.messages(.assistant, of: config.id).contains("Hecho: hola motor")
        }

        // The project-data flows, by the engine's agent.
        let mcpOut = try XCTUnwrap(rig.mcpOut)
        let projectData = ProjectDataRig(harness: rig.harness, client: rig.app.other, rpcs: ProjectDataRPCLog(),
                                         mcpOut: mcpOut)
        let prompt = "Flujos: un solo escritor"
        rig.app.sendPrompt(prompt, to: config.id)
        try await waitUntil(30, "the flows' five tool calls") { projectData.mcpToolCalls(forPrompt: prompt).count == 5 }
        let calls = projectData.mcpToolCalls(forPrompt: prompt).map(DeviceToolResult.init)
        for call in calls { XCTAssertFalse(call.isError, "\(call)") }
        try await waitUntil(20, "the agent's task in the engine") {
            try await projectData.engineTasks(of: p1.id).contains { $0.title == prompt }
        }
        let notes = try await projectData.engineKnowledge(of: p1.id)
        XCTAssertTrue(notes.contains { $0.title == prompt }, "the agent's note in the engine")
        try await waitUntil(20, "the agent's process in the engine") {
            try await projectData.engineProcesses(of: p1.id).contains { $0.name == "a14" }
        }
        try await waitUntil(20, "the agent's plan in the engine") {
            try await rig.app.other.call(RPCMethods.PlanList.self, .init(projectID: EngineID.wire(p1.id)),
                                         timeout: .seconds(5)).plans.contains { $0.title == prompt }
        }
        try await waitUntil(20, "the turn ends") {
            rig.app.messages(.assistant, of: config.id).contains("Hecho: \(prompt)")
        }
        // What the engine writes comes after the tool calls; give a late write of the app its
        // chance to show.
        try await Task.sleep(for: .milliseconds(500))

        let after = rig.appDataChecksums()
        for (name, checksum) in before {
            XCTAssertEqual(after[name], checksum, "\(name) changed after the cut-over")
        }
        XCTAssertEqual(suiteKeys().subtracting(keysBefore), [EngineLaunch.markerKey],
                       "new keys of the suite after the flows")
        XCTAssertFalse(rig.manager.mounted.contains { rig.manager.engineHost?.list?.feed(for: $0.id) == nil },
                       "a session off the engine was made")
    }

    // MARK: No hooks, no servers

    /// Every folder (each session's of `savedSessions`, Koe's included, and each
    /// project's root) has no hook the app recognises as its own; the user's hook, its `allow`
    /// list and the other keys are as they were.
    func testFoldersLoseOnlyTheAppsHooks() async throws {
        let rig = try await cutOverRig()
        let expected = Set(rig.sessions.map { $0.workingDirectory.standardizedFileURL }
            + rig.projects.compactMap { $0.rootDirectory.map { URL(fileURLWithPath: $0, isDirectory: true).standardizedFileURL } }
            + [rig.app.koeFolder.standardizedFileURL])
        XCTAssertEqual(Set(rig.folders), expected, "the fixture's folders")

        let result = await rig.launch()
        rig.assertCutOverDone(result)
        XCTAssertEqual(Set(result?.hooksRemovedFrom ?? []), expected, "the folders the cut-over cleaned")

        rig.assertNoAppHooks()
        for folder in rig.folders {
            let original = try XCTUnwrap(rig.originalSettings[folder])
            let now = try XCTUnwrap(rig.settings(in: folder), "\(folder.path) lost its settings.local.json")
            let before = try XCTUnwrap(try JSONSerialization.jsonObject(with: original) as? [String: Any])
            let after = try XCTUnwrap(try JSONSerialization.jsonObject(with: now) as? [String: Any],
                                      "\(folder.path): unreadable settings")
            let appKeys: Set<String> = ["hooks", "_koeCodeHooksVersion"]
            XCTAssertEqual(NSDictionary(dictionary: after.filter { !appKeys.contains($0.key) }),
                           NSDictionary(dictionary: before.filter { !appKeys.contains($0.key) }),
                           "\(folder.path): keys other than the hooks changed")
            let permissions = after["permissions"] as? [String: Any]
            XCTAssertEqual(permissions?["allow"] as? [String], (before["permissions"] as? [String: Any])?["allow"] as? [String])
            XCTAssertTrue((permissions?["allow"] as? [String] ?? []).contains("Bash(echo:*)"), "\(folder.path): allow")
            let userHook: [String: Any] = ["hooks": [["type": "command", "command": "echo hook-del-usuario"]]]
            let hooks = after["hooks"] as? [String: Any] ?? [:]
            XCTAssertEqual(hooks.keys.sorted(), ["Stop"], "\(folder.path): events left \(hooks.keys.sorted())")
            let stop = hooks["Stop"] as? [[String: Any]] ?? []
            XCTAssertEqual(stop.map { NSDictionary(dictionary: $0) }, [NSDictionary(dictionary: userHook)],
                           "\(folder.path): the user's Stop hook")
        }
    }

    /// After the cut-over who answers on the port the old protocol's server had is the engine, with
    /// the app's certificate.
    func testTheEngineAnswersOnTheP2Port() async throws {
        let rig = try await cutOverRig()
        let result = await rig.launch()
        rig.assertCutOverDone(result)

        let probe = await rig.probeDeferredAddress(as: rig.device.device, trust: .pairing)
        XCTAssertEqual(probe.serverCertificate, rig.macIdentity.certificateDER,
                       "who answers on the P2 port is not the engine with the app's certificate")
        let welcome = try XCTUnwrap(probe.welcome, "no KoeWire welcome on the P2 port: \(probe.state)")
        XCTAssertEqual(welcome.engine.engineID, result?.importedEngineID, "the engine of the cut-over")
    }

    /// After the cut-over, launching the sessions writes no hook in any folder.
    func testEnginePathsWriteNoHooks() async throws {
        let rig = try await cutOverRig()
        rig.assertCutOverDone(await rig.launch())
        let settingsAfterCutOver = rig.folders.map { rig.settings(in: $0) }

        for config in rig.launchedSessions {
            try await waitUntil(15, "\(config.name) shown from the engine") { rig.manager.actions.isEngineSession(config.id) }
            rig.manager.launchSession(try XCTUnwrap(rig.manager.sidebar.sessions.first { $0.id == config.id }))
        }
        for config in rig.launchedSessions {
            let session = try XCTUnwrap(rig.manager.mounted.first { $0.id == config.id }, "\(config.name)")
            let provider = try XCTUnwrap(rig.manager.engineHost?.list?.feed(for: session.id))
            try await waitUntil(20, "\(config.name) running in the engine") { provider.session(session.id)?.status == .running }
        }
        try await Task.sleep(for: .milliseconds(300))

        XCTAssertEqual(rig.folders.map { rig.settings(in: $0) }, settingsAfterCutOver, "a settings.local.json changed")
        rig.assertNoAppHooks()
        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, .listening, "the engine keeps the P2 server's port: \(tcp)")
        XCTAssertFalse(rig.manager.mounted.contains { rig.manager.engineHost?.list?.feed(for: $0.id) == nil },
                       "a session off the engine was made")
    }
}

@MainActor
extension CutOverRig {
    /// SHA-256 of what the app owns and the cut-over must not write: its store keys
    /// and its data folder.
    func appDataChecksums() -> [String: String] {
        var sums: [String: String] = [:]
        for key in ["savedProjects", "savedSessions"] {
            sums[key] = UserDefaults.standard.data(forKey: key)
                .map { SHA256.hash(data: $0).map { String(format: "%02x", $0) }.joined() } ?? "absent"
        }
        let tasks = sessions[0].workingDirectory.appendingPathComponent(".koecode/tasks")
        sums[".koecode/tasks/"] = FolderChecksum.tree(tasks)
        for folder in ["Tasks", "Knowledge"] {
            XCTAssertFalse(FileManager.default.fileExists(atPath: appDir.appendingPathComponent(folder).path))
        }
        for folder in ["autonomy", "Plans"] {
            sums[folder + "/"] = FolderChecksum.tree(appDir.appendingPathComponent(folder, isDirectory: true))
        }
        sums["trusted_devices.json"] = FolderChecksum.file(appDir.appendingPathComponent("trusted_devices.json"))
        for (name, sum) in sums { XCTAssertNotEqual(sum, "absent", "\(name) is not in the fixture") }
        return sums
    }
}
