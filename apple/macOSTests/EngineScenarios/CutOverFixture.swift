// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import Security
import XCTest
@testable import KoeCode

// The fixture of the cut-over scenarios: a child engine
// of the harness started as the app starts it (`--handover-listen` on 127.0.0.1), the
// test host's own defaults with three projects, their sessions and the app's Koe, a data
// folder of the app (`autonomy/`, `Plans/`, `trusted_devices.json`),
// a throwaway identity, and folders whose `settings.local.json` hold the old app's hooks, a hook
// of the user and an `allow` list. The app runs on the engine before the
// cut-over too: no server of the old app is there. The engine reads the test host's preferences domain itself
// (`KOECODE_APP_PREFS`), so it imports exactly what the cut-over reads.

/// The identity the cut-over hands over in the scenarios: the fixture's key and certificate,
/// or, with `keyExportable` off, a key the keychain would not give.
@MainActor
struct FixtureCutOverIdentitySource: CutOverIdentitySource {
    let identity: CutOverIdentity
    /// The app's data folder of the test, where `trusted_devices.json` is.
    let appDataFolder: URL
    var keyExportable = true

    var hasIdentity: Bool { true }

    func exportIdentity() -> CertificateService.IdentityExport {
        guard keyExportable else { return .notExportable("the fixture's key is not exportable") }
        return .exported(privateKey: identity.privateKey, certificateDER: identity.certificateDER)
    }

    func trustedDevicesFile() throws -> Data? {
        let url = appDataFolder.appendingPathComponent("trusted_devices.json")
        guard FileManager.default.fileExists(atPath: url.path) else { return nil }
        return try Data(contentsOf: url)
    }

    var freshIdentityCommonName: String { "KoeCode-Fixture-New" }
}

/// One cut-over scenario: the engine, the app as it is before its first launch on the
/// version of the cut-over, and the one entry point the app's launch calls.
@MainActor
final class CutOverRig {
    /// The engine, the app's client, its rpcs and the app's side (`MacOpenPanels`,
    /// `AppState`, the dispatcher), with the app's own Koe in the store.
    let app: KoeRig
    var harness: EngineHarness { app.harness }
    var client: EngineClient { app.client }
    var rpcs: SessionRPCLog { app.rpcs }
    var manager: MacOpenPanels { app.manager }

    /// The three projects, in `savedProjects`' order; the first has a main session.
    let projects: [KoeCode.LegacyProject]
    /// Every session of the projects, as stored: P1's main one and one with `role`, then P2's
    /// and P3's, each with its `providerSessionId`.
    let sessions: [LegacySessionConfig]
    /// The session of each project that the first launch opens, in project order.
    let launchedSessions: [LegacySessionConfig]
    /// Every folder with a `settings.local.json`: each session's (Koe's included) and each
    /// project's root, once each.
    let folders: [URL]
    /// The bytes of each folder's `settings.local.json` before the cut-over.
    let originalSettings: [URL: Data]

    /// The app's data folder of the test (the engine's `KOECODE_APP_DIR`).
    var appDir: URL { harness.appDir }
    /// The Mac's identity: its key and certificate go to the engine.
    let macIdentity: IOSTestIdentity
    /// A device of `trusted_devices.json`, with its own identity for a TLS client.
    let device: IOSTestIdentity
    let deviceId: UUID

    /// The engine's deferred address (`--handover-listen`): where it listens once it has an
    /// identity, as on the port of the old app's server.
    let handoverPort: Int

    /// The gate the cut-over and `manager` share.
    let gate = CutOverGate()
    /// The MCP exchanges of the fake claude, with a `script` of `cutOverRig`.
    var mcpOut: URL?
    /// How many times the cut-over asked for the engine.
    private(set) var engineAsks = 0
    /// Runs when the cut-over asks for the engine (the cut-over is running then).
    var onEngineAsked: (() -> Void)?

    static let release = EngineLaunch.Conditions(isReleaseBuild: true, isTestHost: false)
    static let debug = EngineLaunch.Conditions(isReleaseBuild: false, isTestHost: false)

    init(app: KoeRig, projects: [KoeCode.LegacyProject], sessions: [LegacySessionConfig], launchedSessions: [LegacySessionConfig],
         folders: [URL], originalSettings: [URL: Data], macIdentity: IOSTestIdentity, device: IOSTestIdentity,
         deviceId: UUID, handoverPort: Int) {
        self.app = app
        self.projects = projects
        self.sessions = sessions
        self.launchedSessions = launchedSessions
        self.folders = folders
        self.originalSettings = originalSettings
        self.macIdentity = macIdentity
        self.device = device
        self.deviceId = deviceId
        self.handoverPort = handoverPort
        app.manager.actions.cutOverGate = gate
    }

    // MARK: The launch

    var identitySource: FixtureCutOverIdentitySource {
        FixtureCutOverIdentitySource(
            identity: CutOverIdentity(privateKey: macIdentity.privateKey.x963Representation,
                                      certificateDER: macIdentity.certificateDER),
            appDataFolder: appDir)
    }

    /// Everything injected as `CutOverLaunch.environment` wires the app's own: the engine's
    /// client, the test host's suite, the fixture's identity and «Koe on the engine» of
    /// `manager`.
    func environment(fault: CutOverFault? = nil, engineStarts: Bool = true,
                     identity: FixtureCutOverIdentitySource? = nil) -> CutOverEnvironment {
        let client = client
        let manager = manager
        var environment = CutOverEnvironment(
            engine: { [weak self] in
                self?.engineAsks += 1
                self?.onEngineAsked?()
                guard engineStarts else { throw EngineServiceError.shutDown }
                return client
            },
            defaults: .standard,
            identity: identity ?? identitySource,
            stateFolder: cutOverStateFolder,
            ensureKoe: { _ = try await manager.ensureEngineKoe() })
        environment.rpcTimeout = .seconds(15)
        environment.fault = fault
        return environment
    }

    /// How many times the first launch asked for the engine: never, with the old app's data.
    private(set) var firstLaunchEngineAsks = 0

    /// The app's launch: the one entry point `KoeCodeApp.init` calls. What the cut-over did,
    /// nil when it did not run.
    @discardableResult
    func launch(_ conditions: EngineLaunch.Conditions = CutOverRig.release, fault: CutOverFault? = nil,
                engineStarts: Bool = true, identity: FixtureCutOverIdentitySource? = nil) async -> CutOverResult? {
        let client = client
        let launchEnvironment = EngineLaunchEnvironment(
            firstLaunch: EngineFirstLaunchEnvironment(
                engine: { [weak self] in
                    self?.firstLaunchEngineAsks += 1
                    return client
                },
                defaults: .standard, commonName: "KoeCode-Fixture-First"),
            cutOver: environment(fault: fault, engineStarts: engineStarts, identity: identity))
        let outcome = await EngineLaunch.launch(launchEnvironment, conditions: conditions, gate: gate)
        XCTAssertNil(outcome?.firstLaunch, "the first launch ran over the old app's data")
        return outcome?.cutOver
    }

    var markerWritten: Bool { EngineLaunch.isDone(in: .standard) }

    /// Where the app's own launch keeps the cut-over's journal, in the fixture's data folder.
    var cutOverStateFolder: URL { appDir.appendingPathComponent("CutOver", isDirectory: true) }

    var journalPending: Bool { CutOverJournal(folder: cutOverStateFolder).isPending }

    // MARK: The engine

    func engineSessions() async throws -> [KoeWire.Session] {
        try await app.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
    }

    func runningEngineSessions() async throws -> [KoeWire.Session] {
        try await engineSessions().filter { $0.status != .stopped }
    }

    func tcpStatus() async throws -> TcpStatus {
        try await app.other.call(RPCMethods.EngineTcpStatus.self, .init(), timeout: .seconds(5)).tcp
    }

    /// The methods of the cut-over's own rpcs (imports, identity, Koe), in order.
    static let cutOverMethods: Set<String> = [RPCMethods.LegacyImport.name, RPCMethods.IdentityImport.name,
                                              RPCMethods.KoeEnsure.name]

    func cutOverCalls(from index: Int = 0) -> [EngineRPCRecord] {
        rpcs.all.dropFirst(index).filter { Self.cutOverMethods.contains($0.method) }
    }

    /// The engine has each project, session and device of the fixture once, P1's two
    /// tasks once, and no session of the app's own Koe.
    func assertNoDuplicates(extraTasks: [String] = [], file: StaticString = #filePath, line: UInt = #line) async throws {
        let engineProjects = try await app.other.call(RPCMethods.ProjectList.self, .init(), timeout: .seconds(5)).projects
        for project in projects {
            XCTAssertEqual(engineProjects.filter { $0.id.lowercased() == EngineID.wire(project.id) }.count, 1,
                           "project \(project.name) in the engine", file: file, line: line)
        }
        let listed = try await engineSessions()
        for config in sessions {
            XCTAssertEqual(listed.filter { $0.id.lowercased() == EngineID.wire(config.id) }.count, 1,
                           "session \(config.name) in the engine", file: file, line: line)
        }
        // No released version had a working Koe, so the cut-over leaves the app's out: the
        // engine makes its own.
        XCTAssertFalse(listed.contains { $0.id.lowercased() == EngineID.wire(app.appKoe.id) },
                       "the app's Koe was imported", file: file, line: line)
        XCTAssertLessThanOrEqual(listed.filter { $0.isKoe }.count, 1, "one Koe", file: file, line: line)
        let tasks = try await app.other.call(RPCMethods.TaskList.self,
                                             .init(scope: .project, scopeID: EngineID.wire(projects[0].id)),
                                             timeout: .seconds(5)).tasks
        XCTAssertEqual(tasks.map(\.title).sorted(), (["tarea dos", "tarea uno"] + extraTasks).sorted(), "P1's tasks", file: file, line: line)
        let devices = try await app.other.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(5)).devices
        XCTAssertLessThanOrEqual(devices.count, 1, "devices: \(devices.map(\.name))", file: file, line: line)
    }

    // MARK: The app's folders

    static func settingsFile(in folder: URL) -> URL {
        folder.appendingPathComponent(".claude/settings.local.json")
    }

    func settings(in folder: URL) -> Data? {
        FileManager.default.contents(atPath: Self.settingsFile(in: folder).path)
    }

    /// Every folder's `settings.local.json` is byte for byte what it was before the cut-over.
    func assertSettingsAsBefore(_ what: String, file: StaticString = #filePath, line: UInt = #line) {
        for folder in folders {
            XCTAssertEqual(settings(in: folder), originalSettings[folder],
                           "\(what): \(folder.path)/.claude/settings.local.json changed", file: file, line: line)
        }
    }

    /// No folder keeps a hook of the old app (`CutOverAppHooks`' rule).
    func assertNoAppHooks(file: StaticString = #filePath, line: UInt = #line) {
        for folder in folders {
            XCTAssertFalse(CutOverAppHooks.hasAppHooks(in: folder),
                           "app hooks left in \(folder.path)", file: file, line: line)
        }
    }

    // MARK: Outcomes

    /// The five steps done and the marker written.
    func assertCutOverDone(_ result: CutOverResult?, file: StaticString = #filePath, line: UInt = #line) {
        guard let result else { return XCTFail("the cut-over did not run", file: file, line: line) }
        XCTAssertNil(result.failure, "failed: \(String(describing: result.failure))", file: file, line: line)
        XCTAssertFalse(result.abandoned, file: file, line: line)
        XCTAssertEqual(result.completed, CutOverStep.allCases, "the five steps", file: file, line: line)
        XCTAssertTrue(result.succeeded, file: file, line: line)
        XCTAssertTrue(markerWritten, "no marker in the suite", file: file, line: line)
        XCTAssertFalse(journalPending, "the journal is still there", file: file, line: line)
    }

    /// After a failure nothing is undone. The app stays on the engine with
    /// what the attempt did, no marker is written, nothing of the old app opens or is written
    /// back, and (past step 1) the journal stays for the next launch, which runs it again.
    func assertFailedOnTheEngine(_ result: CutOverResult?, failedAt step: CutOverStep,
                                 file: StaticString = #filePath, line: UInt = #line) {
        guard let result else { return XCTFail("the cut-over did not run", file: file, line: line) }
        XCTAssertEqual(result.failure?.step, step, "failed at \(String(describing: result.failure))",
                       file: file, line: line)
        XCTAssertFalse(result.failure?.reason.isEmpty ?? true, "no reason", file: file, line: line)
        XCTAssertFalse(result.succeeded, file: file, line: line)
        XCTAssertFalse(markerWritten, "a marker after a failure", file: file, line: line)
        XCTAssertEqual(journalPending, step > .legacyImport, "the journal", file: file, line: line)
        XCTAssertEqual(CutOverNotice.notices(for: result).map(\.kind), [.failed(step)], file: file, line: line)
        // Each folder is as before the cut-over or without the old hooks (this attempt or an
        // earlier one took them out); none has them back.
        for folder in folders where settings(in: folder) != originalSettings[folder] {
            XCTAssertFalse(CutOverAppHooks.hasAppHooks(in: folder),
                           "\(folder.path) changed and keeps the old app's hooks", file: file, line: line)
        }
        for folder in result.hooksRemovedFrom {
            XCTAssertFalse(CutOverAppHooks.hasAppHooks(in: folder),
                           "the old app's hooks are back in \(folder.path)", file: file, line: line)
        }
        XCTAssertFalse(manager.mounted.contains { manager.engineHost?.list?.feed(for: $0.id) == nil },
                       "a session off the engine was made", file: file, line: line)
    }
}

@MainActor
extension CutOverScenarios {
    static let cutOverKeys = [EngineLaunch.markerKey, CutOverLaunch.disableKey,
                             CutOverLegacyProjects.legacyProjectsMovedKey, CutOverLooseSessions.importedKey]

    /// The fixture of the cut-over scenarios, ready for the app's first launch on the
    /// version of the cut-over: no marker and the old app's data in place.
    /// With `script`, the engine's agents run it (the project data flows of the single-writer scenarios).
    /// `localNetwork` off leaves the engine's port closed, as every Mac that updates has it.
    func cutOverRig(script: ProjectDataAgentScript? = nil, localNetwork: Bool = true) async throws -> CutOverRig {
        let scratch = try cutOverScratchFolder()
        let macIdentity = try IOSTestIdentity.make(commonName: "Fixture Mac", in: scratch)
        let device = try IOSTestIdentity.make(commonName: "Fixture iPhone", in: scratch)
        let domain = try XCTUnwrap(Bundle.main.bundleIdentifier, "the test host has no bundle id")

        // The cut-over's own keys, empty for the test and put back after it; the app's store
        // keys and the mode go back by `isolateStore`.
        let defaults = UserDefaults.standard
        let saved = Self.cutOverKeys.map { defaults.object(forKey: $0) }
        Self.cutOverKeys.forEach { defaults.removeObject(forKey: $0) }
        addTeardownBlock {
            for (key, value) in zip(Self.cutOverKeys, saved) {
                if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
            }
        }

        var options = EngineHarness.Options()
        options.handoverListen = true
        options.localNetwork = localNetwork
        options.requiresTestAppEngine = true
        options.extraEnvironment["KOECODE_APP_PREFS"] = domain
        let mcpOut = scratch.appendingPathComponent("mcp.jsonl")
        if let script {
            let url = scratch.appendingPathComponent("script.json")
            try script.write(to: url, mcpOut: mcpOut)
            options.fakeClaudeScript = url
        }
        var projects: [KoeCode.LegacyProject] = []
        var sessions: [LegacySessionConfig] = []
        var launched: [LegacySessionConfig] = []
        var hookFolders: [URL] = []
        var originals: [URL: Data] = [:]
        var deviceId = UUID()
        // The rest of the store, the folders and the data folder, before the app's side
        // exists, as the app finds them at launch.
        let koe = try await koeRig(options: options) { harness, rigScratch in
            let root = scratch.appendingPathComponent("projects", isDirectory: true)
            func folder(_ path: String) throws -> URL {
                let url = root.appendingPathComponent(path, isDirectory: true)
                try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
                return url.standardizedFileURL
            }
            func session(_ name: String, in folder: URL, of project: KoeCode.LegacyProject,
                         role: KoeCode.SessionRole? = nil) -> LegacySessionConfig {
                var config = LegacySessionConfig(name: name, workingDirectory: folder, type: .agent,
                                           agentProvider: .claudeCode,
                                           providerSessionId: UUID().uuidString.lowercased(), projectId: project.id)
                config.role = role
                return config
            }
            let koeFolder = rigScratch.appendingPathComponent("Koe", isDirectory: true).standardizedFileURL
            try FileManager.default.createDirectory(at: koeFolder, withIntermediateDirectories: true)
            hookFolders.append(koeFolder)
            for (index, name) in ["P1", "P2", "P3"].enumerated() {
                var project = KoeCode.LegacyProject(name: name)
                let projectRoot = try folder(name)
                project.rootDirectory = projectRoot.path
                project.sortOrder = index
                hookFolders.append(projectRoot)
                switch index {
                case 0:
                    let main = session("principal", in: projectRoot, of: project)
                    project.mainSessionId = main.id
                    let other = session("con rol", in: try folder("P1/rol"), of: project, role: .standard)
                    hookFolders.append(other.workingDirectory)
                    sessions += [main, other]
                    launched.append(main)
                case 1:
                    let only = session("app", in: try folder("P2/app"), of: project)
                    hookFolders.append(only.workingDirectory)
                    sessions.append(only)
                    launched.append(only)
                default:
                    let only = session("raíz", in: projectRoot, of: project)
                    sessions.append(only)
                    launched.append(only)
                }
                projects.append(project)
            }
            // The old app's project list, which only the cut-over reads.
            UserDefaults.standard.set(try JSONEncoder().encode(projects), forKey: SessionStore.projectsDefaultsKey)
            for config in sessions { SessionStore.shared.saveSession(config) }
            defaults.synchronize()

            // The old app's hooks, a hook of the user on the same event and an `allow` list, as
            // a folder the old app ran a session in has them.
            for hookFolder in hookFolders {
                originals[hookFolder] = try Self.seedSettings(in: hookFolder)
            }
            deviceId = try Self.seedAppData(in: harness.appDir, session: sessions[0], device: device)
        }
        let harness = koe.harness
        XCTAssertEqual(koe.koeFolder.standardizedFileURL, hookFolders.first)

        let handoverPort = try XCTUnwrap(harness.port, "the engine has no deferred address")
        let rig = CutOverRig(app: koe, projects: projects, sessions: sessions, launchedSessions: launched,
                             folders: hookFolders, originalSettings: originals, macIdentity: macIdentity,
                             device: device, deviceId: deviceId, handoverPort: handoverPort)
        if script != nil { rig.mcpOut = mcpOut }
        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, localNetwork ? .awaitingIdentity : .off, "the engine before the cut-over: \(tcp)")
        XCTAssertEqual(tcp.address, "127.0.0.1:\(handoverPort)", "the engine's deferred address")
        XCTAssertFalse(rig.markerWritten)
        rig.rpcs.reset()
        return rig
    }

    /// Writes in `folder` the hooks the old app installed (`CutOverAppHooks.oldAppSettings`),
    /// then adds a hook of the user to its `Stop` event and a rule to `permissions.allow`.
    /// Returns the file's bytes.
    static func seedSettings(in folder: URL) throws -> Data {
        let url = CutOverRig.settingsFile(in: folder)
        try CutOverAppHooks.seedOldAppSettings(in: folder)
        var json = CutOverAppHooks.oldAppSettings()
        var hooks = try XCTUnwrap(json["hooks"] as? [String: Any], "no hooks in \(url.path)")
        var stop = hooks["Stop"] as? [[String: Any]] ?? []
        stop.append(["hooks": [["type": "command", "command": "echo hook-del-usuario"]]])
        hooks["Stop"] = stop
        json["hooks"] = hooks
        var permissions = json["permissions"] as? [String: Any] ?? [:]
        permissions["allow"] = (permissions["allow"] as? [String] ?? []) + ["Bash(echo:*)"]
        json["permissions"] = permissions
        let data = try JSONSerialization.data(withJSONObject: json, options: [.prettyPrinted, .sortedKeys])
        try data.write(to: url)
        return data
    }

    /// The app's data folder as a Mac that used KoeCode has it: tasks of
    /// the first project, the autonomy files, a plan and one trusted device. Returns the
    /// device's id in `trusted_devices.json`.
    static func seedAppData(in appDir: URL, session: LegacySessionConfig, device: IOSTestIdentity) throws -> UUID {
        let fm = FileManager.default
        let tasks = session.workingDirectory.appendingPathComponent(".koecode/tasks", isDirectory: true)
        try fm.createDirectory(at: tasks, withIntermediateDirectories: true)
        let items: [[String: Any]] = ["tarea uno", "tarea dos"].map {
            ["id": UUID().uuidString, "title": $0, "status": 0, "priority": 3, "createdAt": 800_000_000]
        }
        try JSONSerialization.data(withJSONObject: items).write(to: tasks.appendingPathComponent("\(session.id.uuidString).json"))

        // The old app's Koe files, empty, as it left them: only the engine's import reads them.
        let autonomy = appDir.appendingPathComponent("autonomy", isDirectory: true)
        try fm.createDirectory(at: autonomy, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        for (name, json) in [("settings.json", "{}"), ("followed.json", #"{"entries":{}}"#), ("decisions.json", #"{"items":[]}"#)] {
            try Data(json.utf8).write(to: autonomy.appendingPathComponent(name), options: .atomic)
        }

        let plans = appDir.appendingPathComponent("Plans/\(UUID().uuidString)", isDirectory: true)
        try fm.createDirectory(at: plans, withIntermediateDirectories: true)
        try Data(#"{"name":"plan de la app"}"#.utf8).write(to: plans.appendingPathComponent("plan.json"))

        let deviceId = UUID()
        let trusted = [CertificateService.TrustedDevice(id: deviceId, name: "iPhone de prueba",
                                                        certificateDER: device.certificateDER,
                                                        addedAt: Date(timeIntervalSinceReferenceDate: 800_000_000))]
        try JSONEncoder().encode(trusted).write(to: appDir.appendingPathComponent("trusted_devices.json"))
        return deviceId
    }
}

extension SessionSnapshot {
    /// An old copy as the app shows the session once the engine has it.
    init(legacy config: LegacySessionConfig) {
        self.init(id: config.id, name: config.name, workingDirectory: config.workingDirectory,
                  type: config.type, projectId: config.projectId)
        isOrchestrator = config.isOrchestrator
        taskArea = config.taskArea
        sortOrder = config.sortOrder ?? Int.max
        agentSessionId = config.providerSessionId
    }
}

extension SessionStore {
    /// Adds or replaces an old copy (only the tests seed them).
    func saveSession(_ session: LegacySessionConfig) {
        var sessions = Self.storedSessions(in: .standard)
        if let index = sessions.firstIndex(where: { $0.id == session.id }) {
            sessions[index] = session
        } else {
            sessions.append(session)
        }
        do {
            UserDefaults.standard.set(try JSONEncoder().encode(sessions), forKey: Self.sessionsDefaultsKey)
        } catch {
            XCTFail("Cannot seed legacy sessions: \(error)")
        }
    }
}

extension KoeWire.Session {
    var isKoe: Bool { role == .orchestrator || isOrchestrator }
}
