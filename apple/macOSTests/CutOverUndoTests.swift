// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import Testing
@testable import KoeCode

/// The cut-over after a failure and its retry against the in-memory `FakeEngine`: nothing is undone,
/// the marker is not written, and the next launch runs every step again over what the attempt
/// left. The cut-over scenarios check the same against the harness engine.
@MainActor
@Suite("Cut-over failure and retry")
struct CutOverUndoTests {
    /// A small stateful engine: the TCP port follows `identity.import`,
    /// sessions follow `session.close`, and every rpc is recorded in order.
    final class Script: @unchecked Sendable {
        private let lock = NSLock()
        private var _methods: [String] = []
        private var _tcp: TcpState = .awaitingIdentity
        private var _sessions: [KoeWire.Session] = []
        private var _failures: [String: RPCErrorCode] = [:]
        private var _failingCloses: Set<String> = []
        private var _tcpWithIdentity: TcpState = .listening
        private var _imports: [String] = []
        private var _failingImports: Set<String> = []

        var methods: [String] { lock.withLock { _methods } }
        var tcp: TcpState {
            get { lock.withLock { _tcp } }
            set { lock.withLock { _tcp = newValue } }
        }
        var sessions: [KoeWire.Session] {
            get { lock.withLock { _sessions } }
            set { lock.withLock { _sessions = newValue } }
        }
        var failures: [String: RPCErrorCode] {
            get { lock.withLock { _failures } }
            set { lock.withLock { _failures = newValue } }
        }
        /// The sessions whose `session.close` fails, by id.
        var failingCloses: Set<String> {
            get { lock.withLock { _failingCloses } }
            set { lock.withLock { _failingCloses = newValue } }
        }
        /// The port once the engine has its identity.
        var tcpWithIdentity: TcpState {
            get { lock.withLock { _tcpWithIdentity } }
            set { lock.withLock { _tcpWithIdentity = newValue } }
        }
        /// The projects imported, by id, and "global".
        var imports: [String] { lock.withLock { _imports } }
        /// The projects whose import fails, by id.
        var failingImports: Set<String> {
            get { lock.withLock { _failingImports } }
            set { lock.withLock { _failingImports = newValue } }
        }
        var running: [String] { sessions.filter { $0.status != .stopped }.map(\.id) }
        func count(_ method: String) -> Int { methods.filter { $0 == method }.count }

        func answer(_ rpc: RPC) -> RPCResult? {
            lock.withLock { _methods.append(rpc.method) }
            if let code = failures[rpc.method] {
                return .failure(id: rpc.id, code: code, message: "scripted \(code)")
            }
            switch rpc.method {
            case RPCMethods.LegacyImport.name:
                var what = "global"
                if case .string(let id)? = rpc.params?["project_id"] { what = id }
                if failingImports.contains(what) {
                    return .failure(id: rpc.id, code: .conflict, message: "scripted import failure")
                }
                lock.withLock { _imports.append(what) }
                return RPCResult(id: rpc.id, RPCMethods.LegacyImport.self,
                                 result: LegacyImportResult(imported: LegacyImportCounts(projects: 1)))
            case RPCMethods.IdentityImport.name:
                lock.withLock { _tcp = _tcpWithIdentity }
                return RPCResult(id: rpc.id, RPCMethods.IdentityImport.self,
                                 result: IdentityImportResult(engineID: "imported", devicesAdded: 0, devices: 0,
                                                              tcp: TcpStatus(state: tcp, address: "127.0.0.1:1")))
            case RPCMethods.EngineTcpStatus.name:
                return RPCResult(id: rpc.id, RPCMethods.EngineTcpStatus.self,
                                 result: EngineTcpStatusResult(tcp: TcpStatus(state: tcp)))
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self,
                                 result: SessionListResult(sessions: sessions))
            case RPCMethods.SessionClose.name:
                let id = rpc.params?["session_id"]
                if case .string(let closing) = id, failingCloses.contains(closing) {
                    return .failure(id: rpc.id, code: .unavailable, message: "scripted close failure")
                }
                lock.withLock {
                    _sessions = _sessions.map { session in
                        var session = session
                        if id == .string(session.id) { session.status = .stopped }
                        return session
                    }
                }
                return RPCResult(id: rpc.id, result: [:])
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
    }

    struct FixtureIdentity: CutOverIdentitySource {
        let identity: CutOverIdentity
        var hasIdentity: Bool { true }
        func exportIdentity() -> CertificateService.IdentityExport {
            .exported(privateKey: identity.privateKey, certificateDER: identity.certificateDER)
        }
        func trustedDevicesFile() throws -> Data? { nil }
        var freshIdentityCommonName: String { "KoeCode-Test" }
    }

    @MainActor
    final class Fixture {
        let script = Script()
        let engine = FakeEngine()
        let client: EngineClient
        let defaults: UserDefaults
        let suiteName = "koe-cutover-undo-\(UUID().uuidString)"
        let root: URL
        let folders: [URL]
        let project: UUID
        var originals: [Data] = []
        let koe = UUID().uuidString.lowercased()
        var stateFolder: URL { root.appendingPathComponent("state", isDirectory: true) }
        var journalPending: Bool { CutOverJournal(folder: stateFolder).isPending }

        init() async throws {
            let script = script
            engine.rpcResponder = { rpc in script.answer(rpc) }
            client = EngineClient(configuration: engine.configuration())
            let connected = await client.connect()
            #expect(connected.isConnected)

            defaults = try #require(UserDefaults(suiteName: suiteName))
            root = FileManager.default.temporaryDirectory
                .appendingPathComponent("koe-cutover-undo-\(UUID().uuidString)", isDirectory: true)
            var project = KoeCode.LegacyProject(name: "P")
            self.project = project.id
            let projectRoot = root.appendingPathComponent("project", isDirectory: true)
            project.rootDirectory = projectRoot.path
            let sessionFolder = root.appendingPathComponent("session", isDirectory: true)
            folders = [sessionFolder, projectRoot]
            for folder in folders {
                try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
                try CutOverAppHooks.seedOldAppSettings(in: folder)
                originals.append(try Data(contentsOf: folder.appendingPathComponent(".claude/settings.local.json")))
            }
            let session = LegacySessionConfig(name: "S", workingDirectory: sessionFolder, type: .agent, projectId: project.id)
            defaults.set(try JSONEncoder().encode([project]), forKey: SessionStore.projectsDefaultsKey)
            defaults.set(try JSONEncoder().encode([session]), forKey: SessionStore.sessionsDefaultsKey)
        }

        func settings(_ folder: URL) throws -> Data {
            try Data(contentsOf: folder.appendingPathComponent(".claude/settings.local.json"))
        }

        func environment(fault: CutOverFault? = nil, koeFails: Bool = false,
                         noAgentForKoe: Bool = false) throws -> CutOverEnvironment {
            let client = client
            let script = script
            let koe = koe
            var environment = CutOverEnvironment(
                engine: { client },
                defaults: defaults,
                identity: FixtureIdentity(identity: try CutOverIdentity.fresh(commonName: "KoeCode-Fixture")),
                stateFolder: stateFolder,
                ensureKoe: {
                    if noAgentForKoe {
                        throw EngineRPCError.engine(RPCError(code: .unavailable, message: "no agent can run Koe here"))
                    }
                    script.sessions = [KoeWire.Session(id: koe, rev: 1, name: "Koe", kind: .agent, path: "~/koe",
                                                         fullPath: "/tmp/koe", sortOrder: 0, isOrchestrator: true,
                                                         status: .running, activity: .idle, activeSubagentIDs: [],
                                                         holdingPeerMessage: false)]
                    if koeFails { throw CutOverFailure(step: .koe, reason: "koe failed") }
                })
            environment.rpcTimeout = .seconds(2)
            environment.fault = fault
            return environment
        }

        /// The launch over this fixture: the old app's data in its suite, so the cut-over runs.
        func launchEnvironment(fault: CutOverFault? = nil) throws -> EngineLaunchEnvironment {
            let client = client
            return EngineLaunchEnvironment(
                firstLaunch: EngineFirstLaunchEnvironment(engine: { client }, defaults: defaults,
                                                          commonName: "KoeCode-Fixture"),
                cutOver: try environment(fault: fault))
        }

        func tearDown() {
            UserDefaults.standard.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: root)
        }
    }

    @Test
    func missingKeyWithTrustedDevicesRequiresPairingAgain() async throws {
        struct MissingKey: CutOverIdentitySource {
            var hasIdentity: Bool { false }
            func exportIdentity() -> CertificateService.IdentityExport { .none }
            func trustedDevicesFile() throws -> Data? { Data("[{}]".utf8) }
            var freshIdentityCommonName: String { "KoeCode-Test" }
        }
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        var environment = try fixture.environment()
        environment.identity = MissingKey()
        let result = await CutOverService(environment: environment).run()
        #expect(result.needsRepairing)
        #expect(CutOverNotice.notices(for: result).map(\.kind) == [.updateDevices, .pairAgain])
    }

    private func hasAppHooks(_ folder: URL) -> Bool { CutOverAppHooks.hasAppHooks(in: folder) }

    /// Whatever failed, nothing goes back (no session closed, no hook
    /// written again), no marker, the failure is told, and the journal waits for the
    /// next launch.
    /// `journal`: whether the attempt wrote its journal (from step 2's start on, once it began).
    private func expectLeftAsIs(_ fixture: Fixture, _ result: CutOverResult, failedAt step: CutOverStep,
                                journal: Bool? = nil) throws {
        #expect(result.failure?.step == step)
        #expect(!result.succeeded)
        #expect(!EngineLaunch.isDone(in: fixture.defaults))
        #expect(CutOverNotice.notices(for: result).map(\.kind) == [.failed(step)])
        #expect(fixture.journalPending == (journal ?? (step > .legacyImport)))
        for (folder, original) in zip(fixture.folders, fixture.originals) {
            if result.hooksRemovedFrom.contains(folder) {
                #expect(!hasAppHooks(folder), "the old app's hooks are back in \(folder.path)")
            } else {
                #expect(try fixture.settings(folder) == original)
            }
        }
    }

    @Test(arguments: [
        CutOverFault.fail(at: .start(.identity)),
        CutOverFault.fail(at: .end(.identity)),
        CutOverFault.fail(at: .afterHooksRemoved(count: 1)),
        CutOverFault.fail(at: .end(.handOver)),
        CutOverFault.fail(at: .start(.marker)),
    ])
    func aFailureFromStepTwoOnUndoesNothing(fault: CutOverFault) async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let result = await CutOverService(environment: try fixture.environment(fault: fault)).run()
        let step: CutOverStep
        switch fault.point {
        case .start(let s), .end(let s): step = s
        case .afterHooksRemoved: step = .handOver
        }
        try expectLeftAsIs(fixture, result, failedAt: step, journal: fault != .fail(at: .start(.identity)))
        // The identity the engine got stays: it listens for the paired devices.
        #expect(fixture.script.tcp == (fault == .fail(at: .start(.identity)) ? .awaitingIdentity : .listening))
        if case .afterHooksRemoved = fault.point {
            #expect(result.hooksRemovedFrom.count == 1)
        }
    }

    @Test func koeFailingLeavesKoeAndTheIdentity() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let result = await CutOverService(environment: try fixture.environment(koeFails: true)).run()
        try expectLeftAsIs(fixture, result, failedAt: .koe)
        #expect(fixture.script.running == [fixture.koe])
        #expect(fixture.script.tcp == .listening)
        #expect(result.closedEngineSessions.isEmpty)
    }

    /// Without an agent that can run Koe (none installed or signed in) the old app's data still
    /// moves whole: hooks out, marker written, and no failure to tell the user.
    @Test func noAgentForKoeDoesNotStopTheCutOver() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let result = await CutOverService(environment: try fixture.environment(noAgentForKoe: true)).run()
        #expect(result.succeeded, "\(String(describing: result.failure))")
        #expect(EngineLaunch.isDone(in: fixture.defaults))
        #expect(!fixture.journalPending)
        for folder in fixture.folders {
            #expect(!hasAppHooks(folder), "\(folder.path) keeps the old app's hooks")
        }
        #expect(CutOverNotice.notices(for: result).isEmpty)
    }

    /// The next launch runs every step again over what the failed one left, and ends
    /// with the marker, the hooks out of every folder and no journal.
    @Test(arguments: [
        CutOverFault.fail(at: .end(.identity)),
        CutOverFault.fail(at: .afterHooksRemoved(count: 1)),
        CutOverFault.fail(at: .start(.marker)),
    ])
    func aFailedAttemptRunsAgainAtTheNextLaunch(fault: CutOverFault) async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let failed = await CutOverService(environment: try fixture.environment(fault: fault)).run()
        #expect(failed.failure != nil)
        #expect(EngineLaunch.decide(try fixture.launchEnvironment(), conditions: Self.release) == .cutOver)

        let done = await CutOverService(environment: try fixture.environment()).run()
        #expect(done.succeeded, "\(String(describing: done.failure))")
        #expect(EngineLaunch.isDone(in: fixture.defaults))
        #expect(!fixture.journalPending)
        for folder in fixture.folders {
            #expect(!hasAppHooks(folder), "\(folder.path) keeps the old app's hooks")
        }
        #expect(EngineLaunch.decide(try fixture.launchEnvironment(), conditions: Self.release) == .alreadyDone)
    }

    private static let debug = CutOverLaunchTests.debug
    private static let release = CutOverLaunchTests.release

    /// Edge case: a Debug attempt cut short, then disabled by the hidden setting.
    /// The next launch runs nothing and undoes nothing: the app opens on the engine as it is.
    @Test func aDisabledDebugLaunchLeavesACutShortAttemptAsItIs() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let gate = CutOverGate()
        let cut = await EngineLaunch.launch(try fixture.launchEnvironment(fault: .abandon(at: .end(.koe))),
                                            conditions: Self.debug, gate: gate)?.cutOver
        #expect(cut?.abandoned == true)
        #expect(fixture.journalPending)

        fixture.defaults.set(true, forKey: CutOverLaunch.disableKey)
        #expect(EngineLaunch.decide(try fixture.launchEnvironment(), conditions: Self.debug) == .cutOverDisabled)
        let asked = fixture.script.methods.count
        #expect(await EngineLaunch.launch(try fixture.launchEnvironment(), conditions: Self.debug, gate: gate) == nil)
        #expect(fixture.script.methods.count == asked)
        #expect(fixture.script.running == [fixture.koe])
        #expect(fixture.journalPending)
        #expect(!gate.isRunning)
    }

    // MARK: The copies of the hooks on disk

    private static func checksum(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }

    /// An attempt cut short once the app's hooks are out of the folders keeps a copy of
    /// every `settings.local.json` in the cut-over's own folder, byte for byte; a failed retry
    /// keeps them and writes no hook back; the attempt that finishes deletes them.
    @Test func theCopiesOfTheHooksStayUntilTheCutOverIsDone() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let checksums = fixture.originals.map(Self.checksum)
        let cut = await CutOverService(environment: try fixture.environment(
            fault: .abandon(at: .afterHooksRemoved(count: fixture.folders.count)))).run()
        #expect(cut.abandoned)
        #expect(cut.hooksRemovedFrom.map(\.path) == fixture.folders.map(\.path))

        // The copies are in the cut-over's folder, none in a project's.
        let journal = CutOverJournal(folder: fixture.stateFolder)
        #expect(journal.hooksFolder.path.hasPrefix(fixture.stateFolder.path))
        let copies = try journal.hookBackups()
        #expect(copies.map(\.folder.path) == fixture.folders.map(\.path))
        #expect(copies.map { Self.checksum($0.original) } == checksums)
        for folder in fixture.folders {
            let claude = folder.appendingPathComponent(".claude")
            let names = (try? FileManager.default.contentsOfDirectory(atPath: claude.path)) ?? []
            #expect(names.allSatisfy { $0 == "settings.local.json" }, "\(claude.path): \(names)")
        }

        let failed = await CutOverService(environment: try fixture.environment(fault: .fail(at: .end(.koe)))).run()
        #expect(failed.failure?.step == .koe)
        #expect(try journal.hookBackups().map { Self.checksum($0.original) } == checksums)
        for folder in fixture.folders {
            #expect(!hasAppHooks(folder), "the old app's hooks are back in \(folder.path)")
        }

        let done = await CutOverService(environment: try fixture.environment()).run()
        #expect(done.succeeded, "\(String(describing: done.failure))")
        #expect(done.hooksRemovedFrom.isEmpty, "the cut attempt left hooks to take out")
        #expect(!FileManager.default.fileExists(atPath: fixture.stateFolder.path))
    }

    /// A finished attempt deletes its copies with the rest of the journal.
    @Test func aFinishedAttemptDeletesItsCopies() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let journal = CutOverJournal(folder: fixture.stateFolder)
        _ = await CutOverService(environment: try fixture.environment(
            fault: .abandon(at: .afterHooksRemoved(count: 1)))).run()
        #expect(try journal.hookBackups().count == 1)
        let done = await CutOverService(environment: try fixture.environment()).run()
        #expect(done.succeeded, "\(String(describing: done.failure))")
        #expect(!FileManager.default.fileExists(atPath: fixture.stateFolder.path))
    }

    /// Any attempt that went past step 1 and did not finish leaves the journal; step 1 never
    /// wrote one; a finished attempt removes it.
    @Test func anUnfinishedAttemptLeavesAJournal() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        _ = await CutOverService(environment: try fixture.environment(fault: .fail(at: .end(.legacyImport)))).run()
        #expect(!fixture.journalPending)
        _ = await CutOverService(environment: try fixture.environment(fault: .abandon(at: .start(.identity)))).run()
        #expect(!fixture.journalPending)
        _ = await CutOverService(environment: try fixture.environment(fault: .fail(at: .end(.koe)))).run()
        #expect(fixture.journalPending)
        let done = await CutOverService(environment: try fixture.environment()).run()
        #expect(done.succeeded)
        #expect(!fixture.journalPending)
    }

    @Test func aFailureInStepOneRunsNothingAfter() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        fixture.script.failures = [RPCMethods.LegacyImport.name: .unavailable]
        let result = await CutOverService(environment: try fixture.environment()).run()
        #expect(result.failure?.step == .legacyImport)
        #expect(result.completed.isEmpty)
        #expect(fixture.script.methods == [RPCMethods.SessionList.name, RPCMethods.LegacyImport.name])
        for (folder, original) in zip(fixture.folders, fixture.originals) {
            #expect(try fixture.settings(folder) == original)
        }
    }

    /// The port is the user's setting, off by default, and an address another program has is
    /// told in the settings: neither keeps the cut-over from ending, or it would run at every
    /// launch.
    @Test(arguments: [TcpState.off, .awaitingPort])
    func aPortThatDoesNotListenEndsTheCutOver(state: TcpState) async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        fixture.script.tcpWithIdentity = state
        let result = await CutOverService(environment: try fixture.environment()).run()
        #expect(result.succeeded, "\(String(describing: result.failure))")
        #expect(result.tcp?.state == state)
        #expect(EngineLaunch.isDone(in: fixture.defaults))
    }

    /// The user works on the engine after a failed attempt, and an import replaces the
    /// project's sessions: the next attempt imports only what the failed one did not.
    @Test func aRetryImportsOnlyWhatIsMissing() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let project = EngineID.wire(fixture.project)
        fixture.script.failingImports = ["global"]
        let failed = await CutOverService(environment: try fixture.environment()).run()
        #expect(failed.failure?.step == .legacyImport)
        #expect(fixture.script.imports == [project])

        fixture.script.failingImports = []
        let failedLater = await CutOverService(environment: try fixture.environment(koeFails: true)).run()
        #expect(failedLater.failure?.step == .koe)
        #expect(fixture.script.imports == [project, "global"])

        let done = await CutOverService(environment: try fixture.environment()).run()
        #expect(done.succeeded, "\(String(describing: done.failure))")
        #expect(fixture.script.imports == [project, "global"])
        #expect(!FileManager.default.fileExists(atPath: fixture.stateFolder.path))
    }

    /// An attempt cut short after step 3 leaves Koe running and the identity
    /// imported; the next one has nothing to import, closes nothing and finishes over what it left.
    @Test func aCutShortAttemptIsTakenOverByTheNext() async throws {
        let fixture = try await Fixture()
        defer { fixture.tearDown() }
        let cut = await CutOverService(environment: try fixture.environment(fault: .abandon(at: .end(.koe)))).run()
        #expect(cut.abandoned)
        #expect(fixture.script.tcp == .listening)
        #expect(fixture.script.running == [fixture.koe])
        #expect(fixture.journalPending)

        let done = await CutOverService(environment: try fixture.environment()).run()
        #expect(done.succeeded, "\(String(describing: done.failure))")
        #expect(done.closedEngineSessions.isEmpty)
        #expect(fixture.script.running == [fixture.koe])
        #expect(EngineLaunch.isDone(in: fixture.defaults))
    }
}
