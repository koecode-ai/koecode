// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Combine
import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The scenarios of the cut-over, each against a child engine of the harness: Koe on the
/// engine here, the rest in files of their own as extensions of this class. Outside the oracle the
/// whole class is skipped with its reason; inside it a missing requirement fails.
/// It is not a subclass of `EngineScenarios`, so it does not run that class's tests again.
///
/// Every scenario uses the test host's own defaults domain (`ai.koecode.mac.testhost`) and
/// temporary folders, never the user's app, engine or data; the store keys it touches are put
/// back by its teardown; on any other host it fails before writing (`TestHostIsolation`).
class CutOverScenarios: XCTestCase {
    static let skipReason = "only with KOE_ORACLE=1"

    var configuration: EngineHarness.Configuration { .current }

    override func setUpWithError() throws {
        try super.setUpWithError()
        guard configuration.isOracle else { throw XCTSkip(Self.skipReason) }
        try TestHostIsolation.require()
    }

    func startEngine(_ options: EngineHarness.Options = EngineHarness.Options()) throws -> EngineHarness {
        try EngineHarness.start(options, for: self, configuration: configuration)
    }

    /// A folder under /tmp (short, for the engine's socket paths), removed by the teardown.
    func cutOverScratchFolder() throws -> URL {
        var template = Array("/tmp/koec-XXXXXX".utf8CString)
        guard let made = mkdtemp(&template) else { throw TimedOut(what: "mkdtemp") }
        let url = URL(fileURLWithPath: String(cString: made), isDirectory: true).resolvingSymlinksInPath()
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        return url
    }

    /// A client like `EngineService`'s, on the harness's socket.
    func cutOverClient(on harness: EngineHarness, name: String) -> EngineClient {
        var timing = EngineClientConfiguration.Timing()
        timing.reconnectInitialDelay = .milliseconds(100)
        timing.reconnectMaxDelay = .seconds(1)
        let client = EngineClient(configuration: EngineClientConfiguration(
            transportFactory: EngineUnixTransport.factory(socketPath: harness.socketPath),
            client: ClientInfo(kind: .macApp, deviceName: name, appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString),
            timing: timing), settings: EngineConnectionSettings(role: .local))
        addTeardownBlock { await client.disconnect() }
        return client
    }

    private static let storeKeys = ["savedSessions", "savedProjects", MacSessionLaunch.lastRunningSessionIdsKey,
                                    "lastActiveSessionId"]

    /// Empties the app's store keys for the test and puts them back after it.
    func isolateStore() {
        let defaults = UserDefaults.standard
        let saved = Self.storeKeys.map { defaults.object(forKey: $0) }
        Self.storeKeys.forEach { defaults.removeObject(forKey: $0) }
        addTeardownBlock {
            for (key, value) in zip(Self.storeKeys, saved) {
                if let value { defaults.set(value, forKey: key) } else { defaults.removeObject(forKey: key) }
            }
        }
    }

    /// A child engine with the fake claude (its default turn echoes the prompt), the app's
    /// side on a client of its own, and the app's Koe stored with its folder in `scratch`.
    /// `prepare` runs once the app's Koe is stored and before the app's side is made, with the
    /// rig's scratch folder: the rest of the store.
    @MainActor
    func koeRig(options: EngineHarness.Options? = nil, connect: Bool = true,
                restoring appKoeWasRunning: Bool = false,
                prepare: ((EngineHarness, URL) async throws -> Void)? = nil) async throws -> KoeRig {
        let scratch = try cutOverScratchFolder()
        var engineOptions = options ?? EngineHarness.Options()
        engineOptions.requiresFakeClaude = true
        let harness = try startEngine(engineOptions)

        let rpcs = SessionRPCLog()
        let client = cutOverClient(on: harness, name: "app")
        await client.setRPCObserver(rpcs.observer)
        let other = cutOverClient(on: harness, name: "other")
        for c in connect ? [client, other] : [other] {
            let connected = await c.connect()
            guard connected.isConnected else {
                throw TimedOut(what: "connecting to the engine: \(connected)\n\(harness.logSinceStart())")
            }
        }

        isolateStore()
        let koeFolder = scratch.appendingPathComponent("Koe", isDirectory: true)
        var appKoe = LegacySessionConfig(name: L10n.orchestratorSessionName, workingDirectory: koeFolder,
                                         type: .agent, agentProvider: .claudeCode)
        appKoe.role = .orchestrator
        appKoe.sortOrder = 0
        appKoe.providerSessionId = UUID().uuidString.lowercased()
        SessionStore.shared.saveSession(appKoe)
        if appKoeWasRunning {
            UserDefaults.standard.set([appKoe.id.uuidString], forKey: MacSessionLaunch.lastRunningSessionIdsKey)
            UserDefaults.standard.set(appKoe.id.uuidString, forKey: "lastActiveSessionId")
        }
        try await prepare?(harness, scratch)

        return KoeRig(harness: harness, client: client, rpcs: rpcs, other: other,
                      koeFolder: koeFolder, appKoe: appKoe)
    }
}

/// The engine, the app's Koe in the store and the app's side of one Koe scenario, wired as
/// `MacOSServices` wires them.
@MainActor
final class KoeRig {
    let harness: EngineHarness
    let client: EngineClient
    let rpcs: SessionRPCLog
    let other: EngineClient
    /// The folder of the app's Koe (the one `koe.ensure` must name).
    let koeFolder: URL
    /// The app's own Koe, as the store has it before the test.
    let appKoe: LegacySessionConfig
    /// The checksum of the app's Koe entry in `savedSessions` before the test.
    let appKoeChecksumAtStart: String?

    let state: AppState
    let dispatcher: ActionDispatcher
    let chat: ChatEventHandler
    let manager: MacOpenPanels
    let tts: MockTTSService

    init(harness: EngineHarness, client: EngineClient, rpcs: SessionRPCLog, other: EngineClient,
         koeFolder: URL, appKoe: LegacySessionConfig) {
        self.harness = harness
        self.client = client
        self.rpcs = rpcs
        self.other = other
        self.koeFolder = koeFolder
        self.appKoe = appKoe
        appKoeChecksumAtStart = Self.storedChecksum(of: appKoe.id)

        state = AppState()
        dispatcher = ActionDispatcher(state: state)
        chat = ChatEventHandler(appState: state)
        dispatcher.chatEventHandler = chat
        tts = MockTTSService()
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        manager = MacOpenPanels()
        manager.appState = state
        manager.actionDispatcher = dispatcher
        manager.connectTestActions(dispatcher)
        let client = client
        manager.engineHost = EngineSessionHost { client }
    }

    // MARK: Koe

    /// The Mac's Koe: `MacOpenPanels`'s, which the band and the services read.
    var koe: SessionSnapshot? { manager.sidebar.orchestratorConfig }
    var koeSession: MacPanelResources? { koe.flatMap { manager.runningSession(for: $0) } }
    var orchestrators: [SessionSnapshot] { manager.sidebar.sessions.filter(\.isOrchestrator) }

    /// Koe as a fresh `session.list` of the engine gives it.
    func engineKoe() async throws -> KoeWire.Session? {
        try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            .sessions.first { $0.isKoe }
    }

    /// Waits until Koe is open in the app with the engine's providers and idle.
    func waitForKoeOpen() async throws -> (MacPanelResources, HostSessionFeed) {
        try await waitUntil(15, "Koe open in the app") { self.koeSession != nil }
        let session = try XCTUnwrap(koeSession)
        let provider = try XCTUnwrap(manager.engineHost?.list?.feed(for: session.id), "not an HostSessionFeed")
        try await waitUntil(15, "Koe running in the engine") { provider.session(session.id)?.status == .running }
        try await waitUntil(15, "Koe idle in the app") {
            self.state.sessions[session.id]?.isProcessing == false
                && self.state.sessions[session.id]?.agentSessionId != nil
        }
        return (session, provider)
    }

    // MARK: Chat

    func sendPrompt(_ text: String, to sessionId: UUID) {
        XCTAssertNotNil(manager.engineHost?.list?.feed(for: sessionId)?.sendPrompt(text, to: sessionId, isVoice: false))
    }

    func messages(_ type: KoeCode.MessageType, of sessionId: UUID) -> [String] {
        (state.sessions[sessionId]?.messages ?? []).filter { $0.type == type }
            .map { $0.text.trimmingCharacters(in: .whitespacesAndNewlines) }
    }

    // MARK: The store

    /// SHA-256 of the session's entry in `savedSessions`, keys sorted; nil without one.
    static func storedChecksum(of id: UUID) -> String? {
        guard let data = UserDefaults.standard.data(forKey: "savedSessions"),
              let list = try? JSONSerialization.jsonObject(with: data) as? [[String: Any]],
              let entry = list.first(where: { ($0["id"] as? String)?.uppercased() == id.uuidString }),
              let bytes = try? JSONSerialization.data(withJSONObject: entry, options: [.sortedKeys]) else { return nil }
        return SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
    }

    /// The app never ran its own Koe: no session of it, local or not, and its entry is as it was.
    func assertAppKoeUntouched(file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertNil(manager.mounted.first { $0.id == appKoe.id }, "the app's Koe was launched",
                     file: file, line: line)
        XCTAssertNotNil(appKoeChecksumAtStart, file: file, line: line)
        XCTAssertEqual(Self.storedChecksum(of: appKoe.id), appKoeChecksumAtStart,
                       "the app's Koe entry in savedSessions changed", file: file, line: line)
    }
}

@MainActor
extension CutOverScenarios {
    // MARK: Koe on the engine

    /// One `koe.ensure` with the app's Koe folder; the session it gives is the Mac's
    /// Koe (MacOpenPanels, band, voice), with the engine's id and providers.
    func testKoeOnTheEngine() async throws {
        let rig = try await koeRig()
        let noKoeYet = try await rig.engineKoe()
        XCTAssertNil(noKoeYet, "the engine had a Koe before the app asked")

        let config = try await rig.manager.ensureEngineKoe()

        let calls = rig.rpcs.calls(RPCMethods.KoeEnsure.name)
        XCTAssertEqual(calls.count, 1, "exactly one koe.ensure")
        XCTAssertEqual(calls.first?.params["path"], .string(rig.koeFolder.standardizedFileURL.path))
        if case .result(let result) = calls.first?.outcome {
            XCTAssertEqual(result["created"], .bool(true))
        } else {
            XCTFail("koe.ensure failed: \(String(describing: calls.first?.outcome))")
        }

        let listedKoe = try await rig.engineKoe()
        let engineKoe = try XCTUnwrap(listedKoe, "no Koe in the engine")
        XCTAssertEqual(engineKoe.role, .orchestrator)
        XCTAssertNil(engineKoe.projectID)
        XCTAssertEqual(EngineID.wire(config.id), engineKoe.id.lowercased())
        XCTAssertEqual(rig.koe?.id, config.id, "MacOpenPanels's Koe is the engine's")
        XCTAssertEqual(rig.manager.sidebar.sessions.orchestrator?.id, config.id, "the band's Koe is the engine's")
        XCTAssertNil(config.projectId)
        XCTAssertTrue(rig.manager.actions.isEngineSession(config.id))
        XCTAssertEqual(rig.orchestrators.count, 1, "one Koe")
        XCTAssertNil(rig.manager.sessionLaunch.engineKoeError)

        let (session, _) = try await rig.waitForKoeOpen()
        XCTAssertEqual(session.id, config.id)
        XCTAssertEqual(rig.state.sessions[config.id]?.isOrchestrator, true, "Koe is the voice's orchestrator")
        try await waitUntil(10, "the mirror has Koe") { rig.manager.actions.isEngineSession(config.id) }
        rig.assertAppKoeUntouched()
    }

    /// Asking again (a second launch) gives the same Koe, `created == false`, and the
    /// app still has one Koe.
    func testKoeEnsureIsIdempotent() async throws {
        let rig = try await koeRig()
        let first = try await rig.manager.ensureEngineKoe()
        _ = try await rig.waitForKoeOpen()

        let second = try await rig.manager.ensureEngineKoe()

        XCTAssertEqual(second.id, first.id)
        let calls = rig.rpcs.calls(RPCMethods.KoeEnsure.name)
        XCTAssertEqual(calls.count, 2)
        if case .result(let result) = calls.last?.outcome {
            XCTAssertEqual(result["created"], .bool(false))
        } else {
            XCTFail("the second koe.ensure failed: \(String(describing: calls.last?.outcome))")
        }
        XCTAssertEqual(rig.orchestrators.count, 1, "one Koe")
        XCTAssertEqual(rig.manager.mounted.filter { $0.isOrchestrator }.count, 1, "Koe open once")
        let list = try await rig.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
        XCTAssertEqual(list.sessions.filter { $0.isKoe }.count, 1, "one Koe in the engine")
        rig.assertAppKoeUntouched()
    }

    func testStoppedKoeWithRestoreOffStartsOnlyOnExplicitUse() async throws {
        let rig = try await koeRig()
        let settings = cutOverClient(on: rig.harness, name: "settings")
        _ = await settings.connect()
        _ = try await settings.call(RPCMethods.AgentsUpdateSettings.self, .init(restoreSessions: false))
        let config = try await rig.manager.ensureEngineKoe()
        let (session, _) = try await rig.waitForKoeOpen()
        rig.manager.closeSession(session)
        try await waitUntil(15, "Koe stopped") {
            rig.koeSession == nil && rig.manager.engineHost?.session(config.id)?.status == .stopped
        }
        try rig.harness.kill()
        try await waitUntil(10, "offline") { rig.manager.engineHost?.isConnected == false }
        try rig.harness.start()
        try await waitUntil(20, "reconnected") { rig.manager.engineHost?.isConnected == true }
        let kept = try await settings.call(RPCMethods.AgentsSettings.self, .init())
        XCTAssertEqual(kept.settings.restoreSessions, false)
        try await rig.manager.ensureEngineKoe(atLaunch: true)
        XCTAssertNil(rig.koeSession)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionStart.name), 0)
        let message = try XCTUnwrap(rig.manager.sendLocalPrompt("hola Koe", to: config.id, isVoice: true))
        try await waitUntil(20, "Koe answers the dictation") {
            rig.messages(.assistant, of: config.id).contains("Received: hola Koe")
        }
        let sends = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 1)
        XCTAssertEqual(sends.first?.params["message_id"], .string(message))
        XCTAssertNotNil(sends.first?.params["voice"])
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionStart.name), 0)
        let open = try XCTUnwrap(rig.koeSession)
        rig.manager.closeSession(open)
        try await waitUntil(15, "Koe stopped again") {
            rig.koeSession == nil && rig.manager.engineHost?.session(config.id)?.status == .stopped
        }
        rig.manager.openOrchestrator()
        _ = try await rig.waitForKoeOpen()
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionStart.name), 1)
    }

    /// A prompt to Koe by the usual path is one `session.send` to it, and Koe's chat has
    /// the prompt and the fake claude's reply.
    func testKoePromptGoesToTheEngine() async throws {
        let rig = try await koeRig()
        let config = try await rig.manager.ensureEngineKoe()
        let (session, _) = try await rig.waitForKoeOpen()
        XCTAssertEqual(session.id, config.id)

        rig.sendPrompt("hola Koe", to: config.id)

        try await waitUntil(15, "Koe's reply") { rig.messages(.assistant, of: config.id).contains("Received: hola Koe") }
        try await waitUntil(10, "one session.send") { rig.rpcs.count(RPCMethods.SessionSend.name) >= 1 }
        try await Task.sleep(for: .milliseconds(150))
        let sends = rig.rpcs.calls(RPCMethods.SessionSend.name)
        XCTAssertEqual(sends.count, 1, "exactly one session.send")
        XCTAssertEqual(sends.first?.params["session_id"], .string(EngineID.wire(config.id)))
        XCTAssertTrue(rig.messages(.user, of: config.id).contains("hola Koe"), "the prompt in Koe's chat")
        rig.assertAppKoeUntouched()
    }

    /// On the engine, restoring the sessions does not launch the app's Koe (no
    /// local agent provider nor PTY), no second Koe appears, and its entry keeps its checksum.
    func testKoeOfTheAppIsNotRestored() async throws {
        let rig = try await koeRig(restoring: true)
        XCTAssertNil(rig.koe, "the app's Koe is shown on the engine")

        rig.manager.restoreLastSessions()
        let config = try await rig.manager.ensureEngineKoe()
        _ = try await rig.waitForKoeOpen()
        try await waitUntil(10, "the restore ends") { !rig.manager.sessionLaunch.isRestoring }
        // The restore launches one by one; give it the time a second one would take.
        try await Task.sleep(for: .milliseconds(500))

        XCTAssertEqual(rig.koe?.id, config.id)
        XCTAssertNotEqual(config.id, rig.appKoe.id)
        XCTAssertEqual(rig.orchestrators.count, 1, "one Koe")
        XCTAssertEqual(rig.manager.mounted.map(\.id), [config.id])

        // Creating Koe from the band with it there selects it; nothing of the app's runs.
        rig.manager.openOrchestrator()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(rig.manager.mounted.map(\.id), [config.id])
        rig.assertAppKoeUntouched()
    }

    /// `koe.ensure` failing in the engine (Koe's folder cannot be made: a file is in
    /// its place) shows a localized error in the band, and no Koe of the app takes its place.
    func testKoeEnsureFailingShowsAnError() async throws {
        let rig = try await koeRig()
        try Data("not a folder".utf8).write(to: rig.koeFolder)

        do {
            _ = try await rig.manager.ensureEngineKoe()
            XCTFail("koe.ensure worked with a file for Koe's folder")
        } catch EngineRPCError.engine(let error) {
            XCTAssertEqual(error.code, .internal)
        }
        XCTAssertEqual(rig.manager.sessionLaunch.engineKoeError, L10n.engineKoeFailed)
        XCTAssertNil(rig.koe, "a Koe without the engine's")

        // The band's tap goes to the engine again, never to a Koe of the app.
        rig.manager.openOrchestrator()
        try await waitUntil(10, "the band's second koe.ensure") { rig.rpcs.count(RPCMethods.KoeEnsure.name) == 2 }
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(rig.manager.sessionLaunch.engineKoeError, L10n.engineKoeFailed)
        XCTAssertNil(rig.koe)
        XCTAssertTrue(rig.manager.mounted.isEmpty)
        let engineKoe = try await rig.engineKoe()
        XCTAssertNil(engineKoe, "a Koe in the engine")
        rig.assertAppKoeUntouched()
    }

    /// `koe.ensure` answered with `unavailable` shows its localized error and no Koe of
    /// the app. The harness's engine registers its agent providers at start whatever its PATH,
    /// so it never answers `unavailable` to `koe.ensure`: the in-memory engine answers it here
    /// as the KoeWire schema documents it.
    func testKoeUnavailableShowsAnError() async throws {
        isolateStore()
        var appKoe = LegacySessionConfig(name: L10n.orchestratorSessionName,
                                         workingDirectory: URL(fileURLWithPath: "/tmp/koe-unavailable", isDirectory: true),
                                         type: .agent, agentProvider: .claudeCode)
        appKoe.role = .orchestrator
        appKoe.sortOrder = 0
        SessionStore.shared.saveSession(appKoe)

        let engine = FakeEngine()
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: []))
            case RPCMethods.KoeEnsure.name:
                return RPCResult(id: rpc.id, error: RPCError(code: .unavailable, message: "session: unknown provider"))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
        let client = EngineClient(configuration: engine.configuration())
        addTeardownBlock { await client.disconnect() }
        let connected = await client.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
        let manager = MacOpenPanels()
        manager.engineHost = EngineSessionHost { client }
        let checksum = KoeRig.storedChecksum(of: appKoe.id)

        do {
            _ = try await manager.ensureEngineKoe()
            XCTFail("koe.ensure worked")
        } catch EngineRPCError.engine(let error) {
            XCTAssertEqual(error.code, .unavailable)
        }
        XCTAssertEqual(manager.sessionLaunch.engineKoeError, L10n.engineKoeUnavailable)
        manager.openOrchestrator()
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertNil(manager.sidebar.orchestratorConfig, "a Koe without the engine's")
        XCTAssertTrue(manager.mounted.isEmpty)
        XCTAssertNotNil(checksum)
        XCTAssertEqual(KoeRig.storedChecksum(of: appKoe.id), checksum)
    }

    /// With the engine not connected, the band shows «no connection» and no Koe of the
    /// app takes its place.
    func testKoeWithoutEngineConnection() async throws {
        let rig = try await koeRig(connect: false)

        do {
            _ = try await rig.manager.ensureEngineKoe()
            XCTFail("koe.ensure worked with no connection")
        } catch EngineRPCError.notConnected {}
        XCTAssertEqual(rig.manager.sessionLaunch.engineKoeError, L10n.engineKoeNoConnection)
        XCTAssertNil(rig.koe)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.KoeEnsure.name), 0, "nothing sent without a connection")

        rig.manager.openOrchestrator()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertNil(rig.koe)
        XCTAssertTrue(rig.manager.mounted.isEmpty)
        rig.assertAppKoeUntouched()
    }
}
