// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import SwiftUI
import WebKit
import os
import XCTest
@testable import KoeCode

/// The Mac's remote engines (`MacEngines`): one connection per entry of its own registry,
/// each with its live state; an engine that drops, is revoked or presents another
/// certificate affects only itself, leaves nothing of its data behind, and the local
/// engine's sessions never change. Two in-memory engines, an isolated registry and pins.
@MainActor
final class MacEnginesTests: XCTestCase {
    private var root: URL!
    private var defaults: UserDefaults!
    private var suiteName: String!
    private var credentials: TailcatCredentialStore!
    private var pins: CertificateService!
    private var registry: MacRegistry!
    private var state: AppState!
    private var engines: MacEngines!
    private var device: EngineDeviceIdentity!
    private var certificate: Data!
    private var fakes: [UUID: FakeEngine] = [:]
    private var effects = RemoteDeviceEffectsDouble()
    private var deviceCalls: [MacEngines.DeviceCall] = []
    private var nextRPC = 0
    private let homeId = UUID()
    private let cloudId = UUID()
    private let homeSession = UUID()
    private let cloudSession = UUID()
    private let localSession = UUID()

    override func setUp() async throws {
        try await super.setUp()
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-mac-engines-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        suiteName = "koe-mac-engines-\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suiteName)
        credentials = .inMemory()
        pins = CertificateService(isolatedTrustedDevicesAt: root.appendingPathComponent("pins.json"))
        registry = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro,
                               storage: .isolated(storeURL: root.appendingPathComponent("remote_engines.json"),
                                                  defaults: defaults, tailcatCredentials: credentials))
        let identity = try IOSTestIdentity.make(commonName: "Test Mac", in: root)
        device = identity.device
        certificate = identity.certificateDER
        state = AppState()
        var local = SessionSnapshot(id: localSession)
        local.name = "local"
        state.upsertSession(local)
        fakes = [homeId: Self.fake(session: homeSession, name: "casa"),
                 cloudId: Self.fake(session: cloudSession, name: "nube")]
    }

    override func tearDown() async throws {
        await engines?.stop()
        engines = nil
        fakes = [:]
        if let suiteName { UserDefaults().removePersistentDomain(forName: suiteName) }
        if let root { try? FileManager.default.removeItem(at: root) }
        try await super.tearDown()
    }

    private static func fake(session: UUID, name: String, also others: [(UUID, String)] = [],
                             projects: [KoeWire.Project] = [], koePaused: Bool = false,
                             status: KoeWire.SessionStatus = .stopped, pending: PendingPermission? = nil,
                             history: FakeChatHistory? = nil, decisions: [KoeWire.Decision] = []) -> FakeEngine {
        let engine = FakeEngine()
        let wire = ([(session, name)] + others).map { id, title in KoeWire.Session(
            id: EngineID.wireForm(id), rev: 1, name: title, kind: .agent, projectID: projects.first?.id, path: "~/\(title)",
            fullPath: "/tmp/\(title)", sortOrder: 0, isOrchestrator: title == "Koe", agentSessionID: "agent-\(title)",
            status: status, activity: .idle, turnOrigin: nil, activeSubagentIDs: [], pendingPermission: pending,
            holdingPeerMessage: false) }
        engine.rpcResponder = { rpc in
            if rpc.method == RPCMethods.SessionSend.name, case .string(let messageId)? = rpc.params?["message_id"] {
                return RPCResult(id: rpc.id, RPCMethods.SessionSend.self, result: SessionSendResult(itemID: messageId))
            }
            if let history, rpc.method == RPCMethods.ChatHistory.name { return history.answer(rpc) }
            if rpc.method == RPCMethods.SessionList.name {
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: wire))
            }
            if rpc.method == RPCMethods.ProjectList.name {
                return RPCResult(id: rpc.id, RPCMethods.ProjectList.self, result: ProjectListResult(projects: projects))
            }
            if rpc.method == RPCMethods.DecisionList.name {
                return RPCResult(id: rpc.id, RPCMethods.DecisionList.self,
                                 result: DecisionListResult(decisions: decisions, koePaused: koePaused))
            }
            if rpc.method == RPCMethods.EngineRename.name,
               let params = try? rpc.params(RPCMethods.EngineRename.self) {
                // An empty name goes back to the engine's default one.
                let newName = (params.name ?? "").isEmpty ? "Default \(name)" : params.name ?? ""
                let engine = EngineInfo(engineID: "engine-\(name)", engineName: newName, kind: .linux,
                                        os: "linux", arch: "amd64", engineVersion: "9.9.9-fake")
                return RPCResult(id: rpc.id, RPCMethods.EngineRename.self, result: EngineRenameResult(engine: engine))
            }
            return RPCResult(id: rpc.id, result: [:])
        }
        return engine
    }

    /// Each engine its own certificate: the pin store keeps one entry per certificate.
    private func pair(_ id: UUID, name: String, host: String) throws {
        let pinned = id == homeId ? certificate! : try IOSTestIdentity.make(commonName: name, in: root).certificateDER
        try pins.addTrustedDevice(id: id, name: name, certificateDER: pinned)
        registry.add(PairedMac(id: id, name: name, localHost: host, remoteHost: nil, port: 8765,
                               deviceId: UUID(), addedAt: Date()))
    }

    private func makeEngines(identity: MacEngines.ClientIdentity? = nil, handshake: Duration = .seconds(2)) {
        let device = device!
        // The remote pages' stores are listed in this test's defaults, never the host's.
        let preview = MacRemotePreview(stores: MacRemotePreviewStores(defaults: defaults) {
            try await WKWebsiteDataStore.remove(forIdentifier: $0)
        })
        engines = MacEngines(appState: state, registry: registry, pins: pins,
                             client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test"),
                             identity: { identity ?? .ready(device) }, remotePreview: preview)
        paths.install(on: engines.pathMonitor)
        engines.deviceEffects = effects
        engines.recordDeviceCall = { [weak self] call in self?.deviceCalls.append(call) }
        let fakes = fakes
        engines.adjustConfiguration = { configuration, mac in
            configuration.timing.handshakeTimeout = handshake
            configuration.timing.reconnectInitialDelay = .milliseconds(50)
            configuration.timing.reconnectMaxDelay = .milliseconds(300)
            if let factory = fakes[mac.id]?.factory { configuration.wrapTransport = { _ in factory() } }
        }
    }

    private func alias(_ id: UUID, _ engine: UUID) -> UUID { EngineSessionAliases.alias(of: id, engine: engine) }

    private func connection(_ id: UUID) throws -> HostConnection { try XCTUnwrap(engines.connection(for: id)) }

    /// Both engines paired and connected from `start()`, with their sessions merged.
    private func startBoth(handshake: Duration = .seconds(2)) async throws {
        try pair(homeId, name: "Casa", host: "casa.local")
        try pair(cloudId, name: "Nube", host: "192.0.2.10")
        makeEngines(handshake: handshake)
        engines.start()
        try await waitUntil(5, "both engines connected with their sessions") {
            self.engines.state(of: self.homeId) == .connected && self.engines.state(of: self.cloudId) == .connected
                && self.state.sessions[self.alias(self.homeSession, self.homeId)] != nil
                && self.state.sessions[self.alias(self.cloudSession, self.cloudId)] != nil
        }
    }

    private func assertLocalUntouched(file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(state.sessions[localSession]?.name, "local", file: file, line: line)
        XCTAssertNil(state.sessionRef(localSession), file: file, line: line)
    }

    private func loseConnection(_ id: UUID) async throws {
        let engine = try XCTUnwrap(fakes[id])
        engine.openError = .connectionFailed(posixCode: 61, description: "refused")
        engine.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "offline with the outbox ready") {
            let host = try self.connection(id)
            return host.presentation.status.isFailure && !host.sessionFeed.isAuthenticated
        }
    }

    private func recover(_ id: UUID) async throws {
        fakes[id]?.openError = nil
        engines.retry(id)
        try await waitUntil(5, "authenticated") { try self.connection(id).sessionFeed.isAuthenticated }
    }

    private struct SessionProbe: View {
        var engine = SessionViewEngine()
        let inspect: (SessionViewEngine) -> Void

        var body: some View {
            let _ = inspect(engine)
            Color.clear.frame(width: 10, height: 10)
        }
    }

    func testRemoteSessionDotsAndPanelControlsFollowTheirEngineThroughReload() async throws {
        try await startBoth()
        engines.connections.focus(cloudId)
        let home = try connection(homeId)
        var snapshot: SessionViewEngine?
        let view = NSHostingView(rootView: SessionProbe { snapshot = $0 }.environment(home))
        _ = view.fittingSize
        let engine = try XCTUnwrap(snapshot)
        XCTAssertTrue(engine.isConnected)
        XCTAssertEqual(engine.presentation?.sessionStatusColor(.green), .green)
        let loaded = GitChanges(staged: [], unstaged: [], untracked: [.init(path: "notes")])
        var diff = loaded
        let interrupted = await engine.readWorkingTree {
            do { try await self.loseConnection(self.homeId) } catch { XCTFail("\(error)") }
            return (nil, GitChanges(staged: [], unstaged: [], untracked: []))
        }
        if let interrupted { diff = interrupted.1 }
        XCTAssertFalse(engine.isConnected)
        XCTAssertEqual(engine.presentation?.sessionStatusColor(.green), .red)
        XCTAssertTrue(try connection(cloudId).isConnected)
        let offline = await engine.readWorkingTree {
            XCTFail("offline reload reached the data source")
            return (nil, GitChanges(staged: [], unstaged: [], untracked: []))
        }
        XCTAssertNil(offline)
        XCTAssertEqual(diff, loaded)
        try await recover(homeId)
        XCTAssertTrue(engine.isConnected)
        XCTAssertEqual(engine.presentation?.sessionStatusColor(.green), .green)
    }

    func testTwoOfflineEnginesKeepTheShownProjectAndQueueForTheirOwnSessions() async throws {
        let project = KoeWire.Project(id: EngineID.wireForm(UUID()), rev: 1, name: "api", color: "blue",
                                        icon: "folder.fill", mainSessionID: EngineID.wireForm(homeSession))
        let history = FakeChatHistory()
        history.add(ChatItem(id: "history", sessionID: EngineID.wireForm(homeSession), rev: 1, ts: 0,
                             kind: .assistant, assistant: ChatAssistant(text: "loaded")))
        fakes[homeId] = Self.fake(session: homeSession, name: "casa", projects: [project], status: .running,
                                  history: history)
        fakes[cloudId] = Self.fake(session: cloudSession, name: "Koe", status: .running)
        try await startBoth()
        let normal = alias(homeSession, homeId)
        let koe = alias(cloudSession, cloudId)
        engines.openSession(normal, engine: homeId)
        engines.connections.focus(cloudId)
        let selection = try XCTUnwrap(engines.displayedRemoteSession)
        try await waitUntil(5, "the project and only its engine watching the chat") {
            try self.engines.remoteProject(of: selection) != nil
                && self.connection(self.homeId).sessionFeed.shownSessionId == normal
                && self.connection(self.cloudId).sessionFeed.shownSessionId == nil
        }
        let observed = state.observedSession(for: normal)
        XCTAssertTrue(state.sessions[koe]?.isOrchestrator == true)
        try await waitUntil(5, "loaded conversation") { observed.messages.last?.text == "loaded" }
        let terminals = try connection(homeId).terminals
        terminals.retain(sessionId: normal, slot: .agent)
        defer { terminals.release(sessionId: normal, slot: .agent) }
        engines.remoteDrafts[homeId]?.setDraft("unfinished", for: normal)
        try await loseConnection(cloudId)
        XCTAssertNotNil(engines.connectedRoute(ofSession: normal))
        try await loseConnection(homeId)
        let groups = engines.remoteSidebarGroups()
        for key in [homeId, cloudId] {
            let engine = try connection(key).presentation
            XCTAssertEqual(groups.group(key)?.state, engine.liveState)
            XCTAssertEqual(engines.offlineEngine(key)?.notice, .failed(.unreachable))
            XCTAssertEqual(engine.sessionStatusColor(.green), .red)
        }
        engines.dropStaleSelection(in: groups)
        XCTAssertEqual(engines.displayedRemoteSession, selection)
        XCTAssertTrue(state.observedSession(for: normal) === observed)
        XCTAssertEqual(observed.messages.last?.text, "loaded")
        XCTAssertEqual(engines.remoteDrafts[homeId]?.draft(for: normal), "unfinished")
        XCTAssertEqual(engines.remoteProject(of: selection)?.name, "api")
        XCTAssertTrue(engines.isRunning(selection))
        XCTAssertEqual(terminals.consumerCount(sessionId: normal, slot: .agent), 1)
        XCTAssertFalse(SessionIslandActions(remote: selection, engines: engines, appState: state).isEnabled)
        XCTAssertNil(engines.connectedRoute(ofSession: normal))
        XCTAssertTrue(try engines.sendFromComposer("one", to: normal, on: connection(homeId), isVoice: true))
        XCTAssertEqual(engines.sendDictation("two", isVoice: true), .waiting(normal))
        XCTAssertTrue(engines.sendPrompt("fox", to: koe, isVoice: false))
        XCTAssertEqual(observed.messages.suffix(2).map(\.status), [.queued, .queued])
        XCTAssertEqual(state.messages(for: koe).last?.status, .queued)
        engines.openSession(koe, engine: cloudId)
        XCTAssertEqual(engines.displayedRemoteSession?.session, koe)
        XCTAssertEqual(state.observedSession(for: koe).messages.last?.text, "fox")
        XCTAssertNil(engines.connectedRoute(ofSession: koe))
        engines.openSession(normal, engine: homeId)
        XCTAssertEqual(engines.displayedRemoteSession, selection)
        XCTAssertEqual(state.observedSession(for: normal).messages.first?.text, "loaded")
        XCTAssertNil(engines.connectedRoute(ofSession: normal))
        try await recover(cloudId)
        try await waitUntil(5, "only Koe's message") {
            self.state.messages(for: koe).last?.status == .sent
        }
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.text), [])
        engines.openSession(koe, engine: cloudId)
        try await recover(homeId)
        try await waitUntil(5, "typed and dictated messages") {
            observed.messages.suffix(2).map(\.status) == [.sent, .sent]
        }
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self) { $0.voice == nil ? "text" : "voice" }, ["voice", "voice"])
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.text), ["one", "two"])
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.sessionID), Array(repeating: EngineID.wireForm(homeSession), count: 2))
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [EngineID.wireForm(cloudSession)])
        XCTAssertEqual(engines.displayedRemoteSession?.session, koe)
        XCTAssertTrue(state.messages(for: localSession).isEmpty)
    }

    func testReplacingAPairingDropsItsWorkAndRejectsLateComposerActions() async throws {
        try await startBoth()
        let old = try connection(homeId)
        let session = alias(homeSession, homeId)
        engines.openSession(session, engine: homeId)
        try await loseConnection(homeId)
        engines.remoteDrafts[homeId]?.setDraft("private", for: session)
        XCTAssertTrue(engines.sendFromComposer("pending", to: session, on: old))
        fakes[homeId]?.openError = nil
        engines.pairingFlow.onSaved?(try XCTUnwrap(engines.entry(homeId)))
        XCTAssertNil(state.sessions[session])
        XCTAssertNil(engines.displayedRemoteSession)
        try await waitUntil(5, "replacement loaded") { self.state.sessions[session] != nil }
        engines.openSession(session, engine: homeId)
        XCTAssertEqual(engines.remoteDrafts[homeId]?.draft(for: session), "")
        XCTAssertFalse(engines.sendFromComposer("late", to: session, on: old))
        XCTAssertTrue(state.messages(for: session).isEmpty)
        XCTAssertTrue(sent(homeId, RPCMethods.SessionSend.self, \.text).isEmpty)
    }

    // MARK: Connections

    func testEveryPairedEngineConnectsAtStartNextToTheLocalSessions() async throws {
        try await startBoth()

        XCTAssertEqual(state.sessionRef(alias(homeSession, homeId))?.engineId, homeId)
        XCTAssertEqual(state.sessionRef(alias(cloudSession, cloudId))?.engineId, cloudId)
        XCTAssertEqual(engines.engine(ofSession: alias(cloudSession, cloudId)), cloudId)
        XCTAssertEqual(engines.engine(ofSession: localSession), MacEngines.localKey)
        XCTAssertNil(engines.connection(for: MacEngines.localKey))
        XCTAssertTrue(engines.connections.connections.values.allSatisfy { !$0.writesDeviceState })
        let hello = try XCTUnwrap(fakes[homeId]?.current?.sentFrames.lazy.compactMap { frame -> Hello? in
            if case .hello(let hello) = frame.message { return hello }
            return nil
        }.first)
        XCTAssertEqual(hello.client.kind, .macApp)
        XCTAssertEqual(Set(hello.deviceCapabilities ?? []),
                       [.clipboard, .openURL, .webview, .screenshot, .consoleLogs, .voiceEnd, .editor],
                       "only what makes sense from another computer, and no push token")
        XCTAssertEqual(Set(hello.capabilities ?? []), Set(HostConnection.clientCapabilities))
        assertLocalUntouched()
    }

    /// This Mac's symbol is the computer its engine says it runs on, a desktop until it says it; a
    /// remote engine's stays by its kind, whatever computer it says (a Mac with the app a desktop,
    /// a Linux engine a server).
    func testTheLocalEngineIsDrawnAsTheComputerItSaysAndARemoteOneByItsKind() async throws {
        for fake in fakes.values { fake.welcome.engine.machine = .laptop }
        fakes[cloudId]?.welcome.engine.kind = .linux
        try await startBoth()
        XCTAssertEqual(engines.machine(of: MacEngines.localKey), .desktop, "nothing said yet")
        engines.localEngineMachine = { .laptop }
        XCTAssertEqual(engines.machine(of: MacEngines.localKey), .laptop)
        engines.localEngineMachine = { .desktop }
        XCTAssertEqual(engines.machine(of: MacEngines.localKey), .desktop)
        XCTAssertEqual(try connection(homeId).info?.engine.machine, .laptop)
        XCTAssertEqual(engines.machine(of: homeId), .desktop)
        XCTAssertEqual(engines.machine(of: cloudId), .server)
    }

    func testAnEngineThatDropsKeepsWorkInMemoryAndComesBackAlone() async throws {
        try await startBoth()
        let home = try XCTUnwrap(fakes[homeId])

        home.openError = .connectionFailed(posixCode: 61, description: "refused")
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "the home engine offline, its data retained") {
            if case .offline = self.engines.state(of: self.homeId) {
                return self.state.sessions[self.alias(self.homeSession, self.homeId)] != nil
            }
            return false
        }
        XCTAssertEqual(engines.state(of: cloudId), .connected)
        XCTAssertNotNil(state.sessions[alias(cloudSession, cloudId)])
        assertLocalUntouched()
        // Nothing of the engine's sessions went to disk.
        let saved = try String(contentsOf: root.appendingPathComponent("remote_engines.json"), encoding: .utf8)
        XCTAssertFalse(saved.contains("casa") && saved.contains(EngineID.wireForm(homeSession)))
        let files = try FileManager.default.contentsOfDirectory(atPath: root.path)
        for file in files where file.hasSuffix(".json") {
            let text = try String(contentsOf: root.appendingPathComponent(file), encoding: .utf8)
            XCTAssertFalse(text.contains(EngineID.wireForm(homeSession)), file)
        }

        home.openError = nil
        try await waitUntil(5, "the home engine back by itself") { self.engines.state(of: self.homeId) == .connected }
        try await waitUntil(5, "the home engine's sessions back") {
            self.state.sessions[self.alias(self.homeSession, self.homeId)] != nil
        }
        assertLocalUntouched()
    }

    /// The sidebar groups come from each connection's own lists: an engine that drops keeps
    /// the rows it had, with commands disabled; a forgotten one leaves.
    func testTheSidebarKeepsAnOfflineEnginesRowsAndDropsAForgottenOne() async throws {
        try await startBoth()
        let local = EngineSidebarSource(key: MacEngines.localKey, isLocal: true, name: "Test Mac",
                                        state: .connected, projects: [], sessions: [state.sessions[localSession]!])
        var groups = engines.sidebarGroups(local: local)
        XCTAssertEqual(groups.groups.map(\.id), [MacEngines.localKey, homeId, cloudId])
        // The registry's names (the welcome gave both the fake engine's), told apart by host.
        XCTAssertEqual(groups.groups.map(\.name), ["Test Mac", engines.displayName(of: homeId), engines.displayName(of: cloudId)])
        XCTAssertNotEqual(engines.displayName(of: homeId), engines.displayName(of: cloudId))
        XCTAssertEqual(groups.group(homeId)?.index.orphans.map(\.id), [alias(homeSession, homeId)])
        XCTAssertTrue(groups.group(ofSession: alias(homeSession, homeId))?.isEnabled == true)
        XCTAssertEqual(groups.engineLabel(ofSession: alias(cloudSession, cloudId)), engines.displayName(of: cloudId))

        let home = try XCTUnwrap(fakes[homeId])
        home.openError = .connectionFailed(posixCode: 61, description: "refused")
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "the home engine offline, its data retained in AppState") {
            if case .offline = self.engines.state(of: self.homeId) {
                return self.state.sessions[self.alias(self.homeSession, self.homeId)] != nil
            }
            return false
        }
        groups = engines.sidebarGroups(local: local)
        XCTAssertEqual(groups.group(homeId)?.index.orphans.map(\.id), [alias(homeSession, homeId)])
        XCTAssertEqual(groups.group(homeId)?.isEnabled, false)
        XCTAssertFalse(groups.group(ofSession: alias(homeSession, homeId))?.isEnabled == true)
        XCTAssertTrue(groups.group(ofSession: alias(cloudSession, cloudId))?.isEnabled == true)
        XCTAssertTrue(groups.group(ofSession: localSession)?.isEnabled == true)

        await engines.forget(homeId)
        groups = engines.sidebarGroups(local: local)
        XCTAssertEqual(groups.groups.map(\.id), [MacEngines.localKey, cloudId])
        assertLocalUntouched()
    }

    func testRetryingOneEngineDoesNotTouchTheOthers() async throws {
        try await startBoth()
        let home = try XCTUnwrap(fakes[homeId])
        let cloud = try XCTUnwrap(fakes[cloudId])
        home.openError = .connectionFailed(posixCode: 61, description: "refused")
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "home offline") { !(try self.connection(self.homeId).isConnected) }
        try await waitUntil(5, "home's header offers Retry") { self.engines.connection(for: self.homeId)?.presentation.notice?.actions.first == .retry }
        XCTAssertNil(engines.connection(for: cloudId)?.presentation.notice?.actions.first, "a connected engine's header offers nothing")
        XCTAssertNil(engines.connection(for: MacEngines.localKey)?.presentation.notice?.actions.first)
        let offline = try XCTUnwrap(engines.offlineEngine(homeId), "the forms and the header explain it")
        XCTAssertEqual(offline.notice?.actions.first, .retry)
        XCTAssertEqual(offline.state, engines.state(of: homeId))
        XCTAssertEqual(offline.status, try connection(homeId).status)
        XCTAssertEqual(offline.name, engines.remoteSidebarGroups().group(homeId)?.name, "its group's shown name")
        XCTAssertNil(engines.offlineEngine(cloudId), "a connected engine needs no explanation")
        XCTAssertNil(engines.offlineEngine(MacEngines.localKey))
        let cloudTransports = cloud.transports.count
        home.openError = nil
        let homeTransports = home.transports.count

        let router = MacNoticeRouter(engines: engines, navigation: AppNavigationModel(layout: .wide),
                                     repair: { _ in XCTFail() }, download: { _ in XCTFail() })
        router.actions(homeId, name: offline.name)(.retry)

        try await waitUntil(5, "home connected again") { self.engines.state(of: self.homeId) == .connected }
        XCTAssertGreaterThan(home.transports.count, homeTransports)
        XCTAssertEqual(cloud.transports.count, cloudTransports, "the other engine's connection is left alone")
        XCTAssertEqual(engines.state(of: cloudId), .connected)
    }

    private let paths = PathUpdates()

    func testMovingPath() async throws {
        try pair(homeId, name: "Home", host: "home.local")
        makeEngines()
        let direct = try XCTUnwrap(fakes[homeId])
        let bridge = FakeEngine()
        engines.adjustConfiguration = { config, _ in
            PathUpdates.configure(&config, direct: direct, bridge: bridge)
        }
        engines.start()
        try await paths.exercise(connection(homeId), direct: direct, bridge: bridge)
        assertLocalUntouched()
    }

    func testOnlinePathReplacement() async throws {
        try await startBoth()
        try await paths.baseline()
        engines.wake()
        let home = try XCTUnwrap(fakes[homeId])
        let cloud = try XCTUnwrap(fakes[cloudId])
        home.silent = true
        paths.change()
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertEqual(home.transports.count, 2)
        XCTAssertEqual(cloud.transports.count, 2)
        let stale = try XCTUnwrap(home.current)
        home.silent = false
        paths.change()
        try await Task.sleep(for: .milliseconds(150))
        stale.deliver(Frame(home.welcome))
        stale.cut()
        await (try connection(cloudId)).disconnect()
        paths.change()
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertEqual(home.transports.count, 4)
        XCTAssertEqual(cloud.transports.count, 3)
        XCTAssertEqual(engines.state(of: homeId), .connected)
        registry.setProState(.signedOut)
        paths.change()
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertEqual(home.transports.count, 4)
        assertLocalUntouched()
    }

    func testHiddenRefusalStillRequiresManualRetry() async throws {
        try await startBoth()
        let home = try XCTUnwrap(fakes[homeId])
        home.current?.deliver(Frame(Close(code: .revoked, message: "retry")))
        try await waitUntil(5, "revoked") { try self.connection(self.homeId).status == .revoked }
        XCTAssertEqual(try connection(homeId).presentation.notice, .failed(.revoked))
        registry.setProState(.signedOut)
        try await waitUntil(5, "hidden") { self.engines.connections.connections.isEmpty }
        XCTAssertEqual(engines.state(of: homeId), .needsPro)
        XCTAssertNil(engines.connection(for: homeId))
        registry.setProState(.pro)
        try await waitUntil(5, "visible") { self.engines.state(of: self.cloudId) == .connected }
        engines.networkMayHaveChanged(reason: "test")
        try await Task.sleep(for: .milliseconds(150))
        let restored = try connection(homeId)
        XCTAssertEqual(restored.status, .revoked)
        XCTAssertEqual(home.transports.count, 1)
        restored.connectIfNeeded(manual: true)
        try await waitUntil(5, "manual retry") { restored.isConnected }
        XCTAssertEqual(home.transports.count, 2)
        assertLocalUntouched()
    }

    func testLocalNoticeRetriesTheSupervisorAfterStartupFailed() async throws {
        makeEngines()
        let binary = root.appendingPathComponent("missing")
        let service = EngineService(configuration: .init(
            binary: binary, dataDirOverride: root, socketOverride: root.appendingPathComponent("s").path,
            environment: [:], agent: EngineAgentDouble()))
        defer { service.shutDown() }
        _ = try? await service.engine()
        XCTAssertEqual(service.presentation.notice, .failed(.localStartFailed))
        engines.localPresentation = { service.presentation }
        XCTAssertFalse(engines.createEngines(localName: "Local").isAvailable(MacEngines.localKey))
        XCTAssertEqual(engines.offlineEngine(MacEngines.localKey)?.notice, service.presentation.notice)
        try Data().write(to: binary)
        engines.localEngine = { try await service.engine() }
        let router = MacNoticeRouter(engines: engines, navigation: AppNavigationModel(layout: .wide),
                                     repair: { _ in XCTFail() }, download: { _ in XCTFail() })
        router.actions(MacEngines.localKey, name: "Local")(.retry)
        try await waitUntil(5, "the supervisor checks the binary again") {
            if case .failed(.binaryMissing, _) = service.state { return false }
            if case .failed = service.state { return true }
            return false
        }
        XCTAssertEqual(service.presentation.notice, .failed(.localStartFailed))
    }

    func testNoticeDestinationsIgnoreFocusAndRevalidateVisibility() async throws {
        try await startBoth()
        let nav = AppNavigationModel(layout: .wide)
        var repaired: UUID?
        var downloads: [URL] = []
        let router = MacNoticeRouter(engines: engines, navigation: nav,
                                     repair: { repaired = $0.id }, download: { downloads.append($0) })
        let actions = router.actions(homeId, name: "Casa")
        engines.openSession(alias(cloudSession, cloudId), engine: cloudId)
        actions(.details)
        XCTAssertEqual(nav.stack.enginePage, homeId)
        actions(.pairAgain)
        XCTAssertEqual(repaired, homeId)
        actions(.updateApp)
        XCTAssertEqual(downloads.map(\.absoluteString), ["https://get.koecode.ai/desktop/mac/KoeCode.dmg"])
        router.actions(MacEngines.localKey, name: "Local")(.details)
        XCTAssertEqual(nav.stack.enginePage, MacEngines.localKey)
        registry.forget(id: homeId)
        actions(.details)
        actions(.updateApp)
        XCTAssertEqual(nav.stack.enginePage, MacEngines.localKey)
        XCTAssertEqual(downloads.map(\.absoluteString), ["https://get.koecode.ai/desktop/mac/KoeCode.dmg"])
    }

    func testARevokedEngineForgetsItsRouteAndDoesNotRetry() async throws {
        try await startBoth()
        credentials.setAddress("100.64.0.7", for: homeId)
        _ = credentials.nodePublicKeyText(for: homeId)
        let home = try XCTUnwrap(fakes[homeId])

        home.current?.deliver(Frame(Close(code: .revoked, message: "device revoked")))

        try await waitUntil(5, "revoked") { try self.connection(self.homeId).status == .revoked }
        XCTAssertTrue(try connection(homeId).needsRepairing)
        XCTAssertEqual(engines.connection(for: homeId)?.presentation.notice?.actions.first, .pairAgain, "the header offers to pair again, not Retry")
        XCTAssertEqual(engines.offlineEngine(homeId)?.notice?.actions.first, .pairAgain, "so do the forms")
        XCTAssertEqual(EngineConnectionNotice.Action.pairAgain.title, L10n.hostRepairAction,
                       "the same choice on the offline session's screen")
        XCTAssertNil(credentials.address(for: homeId))
        XCTAssertTrue(registry.macs.contains { $0.id == homeId }, "the entry stays, to pair again or forget")
        let transports = home.transports.count
        try await Task.sleep(for: .milliseconds(600))
        XCTAssertEqual(home.transports.count, transports, "no retry after a revocation")
        engines.networkMayHaveChanged(reason: "test")
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(home.transports.count, transports, "waking does not retry a revoked engine")
        XCTAssertEqual(engines.state(of: cloudId), .connected)
        XCTAssertNotNil(state.sessions[alias(homeSession, homeId)])
        assertLocalUntouched()
    }

    func testAnotherCertificateAsksToPairAgainAndTouchesNoOtherEngine() async throws {
        try await startBoth()
        let home = try XCTUnwrap(fakes[homeId])

        home.openError = .serverCertificateRejected
        home.current?.closeByPeer(code: 1001)

        try await waitUntil(5, "the certificate rejected") {
            try self.connection(self.homeId).status == .certificateRejected
        }
        XCTAssertTrue(try connection(homeId).needsRepairing)
        try await waitUntil(5, "the header offers to pair again") { self.engines.connection(for: self.homeId)?.presentation.notice?.actions.first == .pairAgain }
        XCTAssertEqual(pins.pinnedCertificate(for: homeId), certificate, "the pin is never replaced")
        XCTAssertEqual(engines.state(of: cloudId), .connected)
        assertLocalUntouched()
    }

    func testMissingIdentityOffersRepairOnTheExistingEntry() throws {
        try pair(homeId, name: "Casa", host: "casa.local")
        makeEngines(identity: .missing)
        engines.start()
        XCTAssertNil(engines.connection(for: homeId))
        XCTAssertEqual(engines.remotePresentation(for: homeId).notice, .failed(.notPaired))
        XCTAssertEqual(engines.offlineEngine(homeId)?.notice?.actions.first, .pairAgain)
        XCTAssertEqual(engines.registry.visibleMacs.map(\.id), [homeId])
        assertLocalUntouched()
    }

    func testAnUnreadableIdentityLeavesEveryRemoteEngineOfflineAndMakesNoOther() throws {
        try pair(homeId, name: "Casa", host: "casa.local")
        makeEngines(identity: .unreadable)
        engines.start()

        XCTAssertTrue(engines.connections.connections.isEmpty)
        XCTAssertEqual(engines.state(of: homeId), .offline(L10n.engineClientIdentityUnreadable))
        XCTAssertTrue(engines.identityUnreadable)
        assertLocalUntouched()
    }

    /// No registry: the sidebar, «Te necesitan», the notifications and the forms all take the one
    /// rule (more than one engine group), so nothing names an engine to tell it from another; Koe's
    /// band still says where Koe lives.
    func testWithTheLocalEngineAloneNothingNamesAnEngine() {
        makeEngines()
        engines.localEngineName = { "Studio" }
        engines.start()
        let local = EngineSidebarSource(key: MacEngines.localKey, isLocal: true, name: "Studio", state: .connected,
                                        projects: [], sessions: [])

        let groups = engines.sidebarGroups(local: local)
        XCTAssertEqual(groups.groups.map(\.id), [MacEngines.localKey])
        XCTAssertFalse(groups.showsHeaders)
        XCTAssertNil(groups.engineLabel(of: MacEngines.localKey))
        XCTAssertNil(groups.engineLabel(ofSession: localSession))
        XCTAssertFalse(engines.createEngines(localName: "Studio").showsPicker)
        XCTAssertNil(engines.offlineEngine(MacEngines.localKey))
    }

    /// An engine that never connected since the app started (here, no client identity to
    /// connect with) has no lists, yet it counts as an engine: the headers, the labels and the
    /// picker show, and the forms explain it with its reason.
    func testAnEngineOfflineSinceTheStartCountsAsAnEngineWithItsReason() throws {
        try pair(homeId, name: "Casa", host: "casa.local")
        makeEngines(identity: .unreadable)
        engines.localEngineName = { "Studio" }
        engines.start()
        let local = EngineSidebarSource(key: MacEngines.localKey, isLocal: true, name: "Studio", state: .connected,
                                        projects: [], sessions: [])

        let groups = engines.sidebarGroups(local: local)
        XCTAssertEqual(groups.groups.map(\.id), [MacEngines.localKey, homeId])
        XCTAssertTrue(groups.showsHeaders)
        XCTAssertEqual(groups.engineLabel(of: MacEngines.localKey), "Studio")
        XCTAssertEqual(groups.engineLabel(ofSession: localSession), "Studio")
        XCTAssertTrue(try XCTUnwrap(groups.group(homeId)).projects.isEmpty)

        let create = engines.createEngines(localName: "Studio")
        XCTAssertTrue(create.showsPicker)
        XCTAssertTrue(create.contains(homeId))
        XCTAssertFalse(create.isAvailable(homeId))
        XCTAssertEqual(create.initial(selected: homeId), homeId)
        let offline = try XCTUnwrap(engines.offlineEngine(homeId))
        XCTAssertEqual(offline.name, "Casa")
        XCTAssertEqual(offline.state, .offline(L10n.engineClientIdentityUnreadable))
        XCTAssertNil(offline.notice)
        XCTAssertTrue(engines.remoteProjects(of: homeId).isEmpty)

        // Forgotten: back to one engine, and nothing names one again.
        registry.forget(id: homeId)
        XCTAssertFalse(engines.sidebarGroups(local: local).showsHeaders)
        XCTAssertNil(engines.sidebarGroups(local: local).engineLabel(of: MacEngines.localKey))
        XCTAssertFalse(engines.createEngines(localName: "Studio").showsPicker)
        XCTAssertEqual(engines.createEngines(localName: "Studio").initial(selected: homeId), MacEngines.localKey)
        XCTAssertNil(engines.offlineEngine(homeId))
    }

    func testANewEntryConnectsAndAForgottenOneLeavesWithItsPinAndRoute() async throws {
        makeEngines()
        engines.start()
        try pair(homeId, name: "Casa", host: "casa.local")
        try await waitUntil(5, "a newly paired engine connects") { self.engines.state(of: self.homeId) == .connected }
        credentials.setAddress("100.64.0.7", for: homeId)

        await engines.forget(homeId)

        XCTAssertNil(engines.connection(for: homeId))
        XCTAssertFalse(registry.macs.contains { $0.id == homeId })
        XCTAssertNil(pins.pinnedCertificate(for: homeId))
        XCTAssertNil(credentials.address(for: homeId))
        XCTAssertNil(state.sessions[alias(homeSession, homeId)])
        let unpaired = fakes[homeId]?.transports.flatMap(\.sentFrames).contains { frame in
            if case .rpc(let rpc) = frame.message { return rpc.method == RPCMethods.DeviceUnpair.name }
            return false
        }
        XCTAssertEqual(unpaired, true, "a connected engine is told with device.unpair")
        assertLocalUntouched()
    }

    func testNewAddressesReconnectThatEngineOnly() async throws {
        try await startBoth()
        let cloud = try XCTUnwrap(fakes[cloudId])
        let cloudTransports = cloud.transports.count
        var entry = try XCTUnwrap(registry.macs.first { $0.id == homeId })
        entry.routes.edit(.init(host: "casa-nueva.local", port: 8765))

        registry.update(entry)

        try await waitUntil(5, "home reconnected to its new address") {
            try self.connection(self.homeId).isConnected
                && self.fakes[self.homeId]!.transports.count > 1
        }
        XCTAssertEqual(cloud.transports.count, cloudTransports)
    }

    // MARK: An engine's page

    func testAPageGoesBackToTheListWhenItsEngineLeavesTheRegistry() async throws {
        try await startBoth()
        XCTAssertEqual(engines.shownSettingsPage(MacEngines.localKey), MacEngines.localKey,
                       "this computer's engine always has a page")

        XCTAssertEqual(engines.shownSettingsPage(homeId), homeId)
        registry.forget(id: homeId)
        XCTAssertNil(engines.shownSettingsPage(homeId), "an engine forgotten elsewhere takes its page with it")

        XCTAssertEqual(engines.shownSettingsPage(cloudId), cloudId)
        await engines.forget(cloudId)
        XCTAssertNil(engines.shownSettingsPage(cloudId))
        assertLocalUntouched()
    }

    /// Without Pro the remote engines leave the view and their connections close, but Settings ›
    /// Engines still lists them, «Needs Pro», each with its page: none disappears without a trace,
    /// and one can be removed from there. With Pro back they connect again.
    func testEnginesHiddenWithoutProStayListedAsNeedingProAndCanBeRemoved() async throws {
        try await startBoth()
        let names = engines.remoteRows(localName: nil).map(\.name)
        let session = alias(cloudSession, cloudId)
        engines.openSession(session, engine: cloudId)
        try await loseConnection(cloudId)
        engines.remoteDrafts[cloudId]?.setDraft("private", for: session)
        XCTAssertTrue(engines.sendPrompt("pending", to: session, isVoice: false))
        registry.setProState(.signedOut)
        try await waitUntil(5, "both connections closed") { self.engines.connections.connections.isEmpty }

        XCTAssertNil(engines.shownRemoteSession)
        XCTAssertNil(state.sessions[session])
        XCTAssertNil(engines.remoteDrafts[cloudId])
        fakes[cloudId]?.openError = nil
        let rows = engines.remoteRows(localName: nil)
        XCTAssertEqual(rows.map(\.id), [homeId, cloudId], "every pairing is listed, in the registry's order")
        XCTAssertEqual(rows.map(\.state), [.needsPro, .needsPro])
        XCTAssertEqual(rows.map(\.name), names, "named as while they were shown")
        XCTAssertEqual(engines.state(of: homeId).text, L10n.enginesStateNeedsPro)
        XCTAssertNil(engines.entry(homeId), "never one of the engines shown and connected")

        XCTAssertEqual(engines.shownSettingsPage(homeId), homeId, "its page opens")
        XCTAssertEqual(engines.hiddenEntry(homeId)?.id, homeId)
        await engines.forget(homeId)
        XCTAssertNil(engines.shownSettingsPage(homeId))
        XCTAssertEqual(registry.macs.map(\.id), [cloudId], "removed from there, it leaves the registry")
        XCTAssertEqual(engines.remoteRows(localName: nil).map(\.id), [cloudId])

        registry.setProState(.pro)
        try await waitUntil(5, "the kept engine connected again") { self.engines.state(of: self.cloudId) == .connected }
        XCTAssertEqual(engines.remoteRows(localName: nil).map(\.state), [.connected])
        XCTAssertEqual(engines.remoteDrafts[cloudId]?.draft(for: session), "")
        XCTAssertTrue(sent(cloudId, RPCMethods.SessionSend.self, \.text).isEmpty)
        assertLocalUntouched()
    }

    func testThePageSavesNewAddressesAndReconnectsThatEngineOnly() async throws {
        try await startBoth()
        let cloud = try XCTUnwrap(fakes[cloudId])
        let cloudTransports = cloud.transports.count
        let homeTransports = try XCTUnwrap(fakes[homeId]).transports.count

        XCTAssertFalse(engines.updateAdditional(of: homeId, host: "", port: 8765),
                       "the same addresses change nothing")
        XCTAssertTrue(engines.updateAdditional(of: homeId, host: " casa.tail ",
                                              port: 9000))

        let entry = try XCTUnwrap(engines.entry(homeId))
        XCTAssertEqual(entry.localHost, "casa.local")
        XCTAssertEqual(entry.remoteHost, "casa.tail")
        XCTAssertEqual(entry.editablePort, 9000)
        try await waitUntil(5, "home reconnected to its new addresses") {
            try self.connection(self.homeId).isConnected && self.fakes[self.homeId]!.transports.count > homeTransports
        }
        XCTAssertEqual(cloud.transports.count, cloudTransports, "the other engine is left alone")
        XCTAssertEqual(entry.addressLine, "casa.local:8765")
        assertLocalUntouched()
    }

    func testThePageShowsThePinnedFingerprint() throws {
        try pair(homeId, name: "Casa", host: "casa.local")
        makeEngines(identity: .missing)

        let fingerprint = try XCTUnwrap(engines.pinnedFingerprint(of: homeId))
        XCTAssertEqual(fingerprint, PairingLink.spkiFingerprint(ofCertificateDER: certificate))
        XCTAssertEqual(PairingLink.shortFingerprint(hex: fingerprint).count, 19, "four groups of four")
        XCTAssertNil(engines.pinnedFingerprint(of: cloudId))
    }

    func testRenamingARemoteEngineShowsTheNewNameWithoutReconnecting() async throws {
        try await startBoth()
        let home = try connection(homeId)
        try await waitUntil(5, "the engine's name") { home.engineName.name != nil }
        XCTAssertTrue(home.engineName.blankRestoresDefault)
        let transports = try XCTUnwrap(fakes[homeId]).transports.count
        let cloudName = engines.entry(cloudId)?.name

        let error = await home.engineName.rename("Estudio")
        XCTAssertNil(error)
        try await waitUntil(5, "the row's new name") {
            self.engines.remoteRows(localName: nil).first { $0.id == self.homeId }?.name == "Estudio"
        }
        XCTAssertEqual(engines.entry(homeId)?.name, "Estudio")

        let reset = await home.engineName.rename("   ")
        XCTAssertNil(reset)
        try await waitUntil(5, "back to the engine's default name") {
            self.engines.entry(self.homeId)?.name == "Default casa"
        }
        XCTAssertEqual(fakes[homeId]?.transports.count, transports, "no reconnection")
        XCTAssertEqual(engines.entry(cloudId)?.name, cloudName)
        assertLocalUntouched()
    }

    // MARK: Quitting

    func testOnlyTheLocalEnginesWorkingSessionsHoldTheQuit() {
        var local = SessionSnapshot(id: UUID())
        local.isProcessing = true
        state.upsertSession(local)
        var remote = SessionSnapshot(id: UUID())
        remote.isProcessing = true
        state.mergeSessions([remote.id: remote], from: cloudId)

        XCTAssertEqual(state.processingLocalSessions.map(\.id), [local.id])
    }

    // MARK: Identity and registry

    func testTheMacsClientIsAMacApp() {
        let client = MacEngines.clientInfo()
        XCTAssertEqual(client.kind, .macApp)
        XCTAssertFalse(client.deviceName.isEmpty)
        XCTAssertNotNil(client.osVersion)
    }

    func testTheMacsStoresAreTheirOwn() {
        let storage = MacRegistryStorage.mac
        XCTAssertEqual(storage.storeURL.lastPathComponent, "remote_engines.json")
        XCTAssertFalse(storage.migratesLegacyPairing)
        XCTAssertNotEqual(MacEngines.clientIdentityLabel, "com.koecode.identity")
        XCTAssertNotEqual(MacEngines.clientPinsFileName, "trusted_devices.json")
        XCTAssertNotEqual(MacEngines.localKey, homeId)
    }

    func testAnIsolatedPinStoreHasNoIdentityToMakeOrRead() {
        guard case .absent = pins.lookUpIdentity() else { return XCTFail("an isolated store reads no keychain") }
        XCTAssertThrowsError(try pins.identityCreatingIfAbsent(commonName: "x", hasPairings: false))
    }

    func testReconnectionReadsCurrentRoutesAfterReplay() async throws {
        let home = try XCTUnwrap(fakes[homeId])
        let current = LocalNetworkStatus(enabled: true, tcp: .init(state: .off),
                                         addresses: [.init(kind: .shortName, host: "studio", port: 4321)])
        let fallback = home.rpcResponder
        home.rpcResponder = { rpc in
            if rpc.method == RPCMethods.LocalNetworkStatus.name { return nil }
            return fallback?(rpc)
        }
        try await startBoth()
        let host = try connection(homeId)
        await host.disconnect()
        home.welcome.lastSeq = 1
        home.resyncResponder = { _ in
            let withdrawn = LocalNetworkStatus(enabled: false, tcp: .init(state: .off), addresses: [])
            return [Frame(LocalNetworkChanged(status: withdrawn).asMessage, seq: 1),
                    Frame(ResyncComplete(lastSeq: 1, replayed: 1, gap: true))]
        }
        home.rpcResponder = { rpc in
            if rpc.method == RPCMethods.LocalNetworkStatus.name {
                return RPCResult(id: rpc.id, RPCMethods.LocalNetworkStatus.self, result: .init(status: current))
            }
            return fallback?(rpc)
        }
        _ = await host.connect()
        try await waitUntil(2, "fresh status after replay") { host.directEndpoints.first?.port == 4321 }
        XCTAssertEqual(host.settings.direct, current)
    }

    func testOldRouteReplies() async throws {
        let home = try XCTUnwrap(fakes[homeId])
        let fallback = home.rpcResponder
        let pending = OSAllocatedUnfairLock(initialState: [String]())
        home.rpcResponder = { rpc in
            if rpc.method == RPCMethods.LocalNetworkStatus.name {
                pending.withLock { $0.append(rpc.id) }
                return nil
            }
            return fallback?(rpc)
        }
        try await startBoth()
        let host = try connection(homeId)
        try await waitUntil(2, "status pending") { pending.withLock { !$0.isEmpty } }
        let fresh = LocalNetworkStatus(enabled: true, tcp: .init(state: .off),
                                       addresses: [.init(kind: .shortName, host: "studio", port: 4321)])
        let empty = LocalNetworkStatus(enabled: false, tcp: .init(state: .off), addresses: [])
        let transport = try XCTUnwrap(home.current)
        transport.deliver(Frame(LocalNetworkChanged(status: fresh).asMessage, seq: 1))
        let id = try XCTUnwrap(pending.withLock { $0.first })
        transport.deliver(Frame(RPCResult(id: id, RPCMethods.LocalNetworkStatus.self, result: .init(status: empty))))
        _ = try await host.client.call(RPCMethods.ProjectList.self, .init())
        XCTAssertEqual(host.directEndpoints.map(\.port), [4321])
        XCTAssertEqual(host.settings.direct, fresh)
        let other = try IOSTestIdentity.make(commonName: "Replacement", in: root)
        try pins.addTrustedDevice(id: homeId, name: "Replacement", certificateDER: other.certificateDER)
        transport.deliver(Frame(LocalNetworkChanged(status: empty).asMessage, seq: 2))
        _ = try await host.client.call(RPCMethods.ProjectList.self, .init())
        XCTAssertEqual(host.directEndpoints.map(\.port), [4321])
        XCTAssertEqual(host.settings.direct, fresh)
    }

    func testWinnerLearnsRoutes() async throws {
        let home = try XCTUnwrap(fakes[homeId])
        home.welcome.engine.engineID = "home"
        let rows = [DirectAddress(kind: .localName, host: "studio.local", port: 4321),
                    DirectAddress(kind: .additional, host: "studio.local", port: 4321),
                    DirectAddress(kind: .ip, host: "192.0.2.1", port: 9988)]
        let initial = LocalNetworkStatus(enabled: true, tcp: .init(state: .off), addresses: rows)
        let updated = LocalNetworkStatus(enabled: true, tcp: .init(state: .off), addresses: [rows[2]])
        let fallback = home.rpcResponder
        home.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.LocalNetworkStatus.name:
                return RPCResult(id: rpc.id, RPCMethods.LocalNetworkStatus.self, result: .init(status: initial))
            case RPCMethods.LocalNetworkSet.name:
                return RPCResult(id: rpc.id, RPCMethods.LocalNetworkSet.self, result: .init(status: updated))
            default: return fallback?(rpc)
            }
        }
        try await startBoth()
        let host = try connection(homeId)
        try await waitUntil(2, "initial routes") { host.directEndpoints.first?.port == 4321 }
        let storage = MacRegistryStorage.isolated(storeURL: root.appendingPathComponent("remote_engines.json"),
                                                  defaults: defaults, tailcatCredentials: credentials)
        let reopened = MacRegistry(certificateService: pins, pushRegistrar: nil, storage: storage)
        let learned = try XCTUnwrap(reopened.macs.first)
        XCTAssertEqual(learned.routes.source, .advertised(rows))
        try await connect(learned, expecting: ["studio.local:4321", "192.0.2.1:9988"])
        _ = try await host.client.call(RPCMethods.LocalNetworkSet.self, .init(enabled: true))
        XCTAssertEqual(host.directEndpoints.map(\.port), [9988])
        home.current?.deliver(Frame(LocalNetworkChanged(status: initial).asMessage, seq: 1))
        try await waitUntil(2, "event") { host.directEndpoints.count == 2 }
        var absent = initial
        absent.addresses = nil
        home.current?.deliver(Frame(LocalNetworkChanged(status: absent).asMessage, seq: 2))
        _ = try await host.client.call(RPCMethods.ProjectList.self, .init())
        XCTAssertEqual(host.directEndpoints.map(\.port), [4321, 9988])
        absent.addresses = []
        home.current?.deliver(Frame(LocalNetworkChanged(status: absent).asMessage, seq: 3))
        try await waitUntil(2, "withdrawal") { host.directEndpoints.isEmpty }
        XCTAssertEqual(try connection(cloudId).directEndpoints, [.init(host: "192.0.2.10", port: 8765)])
    }

    func testLearningChangesOnlyTheNextTransport() async throws {
        try await startBoth()
        let home = try connection(homeId)
        let before = try XCTUnwrap(fakes[homeId]?.transports.count)
        XCTAssertTrue(registry.replaceAddresses([.init(kind: .localName, host: "studio.local", port: 4321)],
                                                for: homeId))
        engines.sync()
        XCTAssertTrue(home.isConnected)
        XCTAssertEqual(fakes[homeId]?.transports.count, before)
        XCTAssertEqual(home.directEndpoints, [.init(host: "studio.local", port: 4321)])
        XCTAssertEqual(try connection(cloudId).directEndpoints, [.init(host: "192.0.2.10", port: 8765)])
        XCTAssertTrue(registry.replaceAddresses([], for: homeId))
        engines.sync()
        XCTAssertEqual(home.directEndpoints, [])
        await home.disconnect()
        let end = await home.connect()
        XCTAssertFalse(end.isConnected)
        XCTAssertEqual(fakes[homeId]?.transports.count, before)
    }

    func testDurableRoutes() async throws {
        try pins.addTrustedDevice(id: homeId, name: "Home", certificateDER: certificate)
        let tc = try TailcatLinkTests.address()
        credentials.setAddress(tc, for: cloudId)
        let key = try XCTUnwrap(credentials.nodePrivateKey(for: cloudId))
        for file in ["paired_macs.json", "remote_engines.json"] {
            let url = root.appendingPathComponent(file)
            let storage = MacRegistryStorage.isolated(storeURL: url, defaults: defaults, tailcatCredentials: credentials)
            let mobile = file == "paired_macs.json"
            func reopen() -> MacRegistry {
                MacRegistry(certificateService: pins, pushRegistrar: nil, storage: storage,
                            home: mobile ? .firstPaired : .ownEngine)
            }
            let deviceID = UUID()
            let original = Data("""
            [{"id":"\(homeId)","name":"Home","deviceId":"\(deviceID)","addedAt":123,
              "localHost":"home.ts.net","remoteHost":"my.example","port":8888,"engineId":"home"},
             {"id":"broken"},
             {"id":"\(cloudId)","name":"Cloud","deviceId":"\(deviceID)","addedAt":456,"localHost":"","port":9999}]
            """.utf8)
            try original.write(to: url)
            let first = reopen()
            XCTAssertEqual(first.macs.map(\.id), [homeId, cloudId])
            XCTAssertEqual(try Data(contentsOf: url.appendingPathExtension("unreadable")), original)
            let upgraded = try Data(contentsOf: url)
            let second = reopen()
            XCTAssertEqual(try Data(contentsOf: url), upgraded)
            XCTAssertEqual(second.macs, first.macs)
            XCTAssertEqual(second.hiddenMacs.map(\.id), mobile ? [cloudId] : [homeId, cloudId])
            let home = try XCTUnwrap(second.macs.first)
            XCTAssertEqual(home.deviceId, deviceID)
            XCTAssertEqual(home.engineId, "home")
            XCTAssertEqual(home.addedAt.timeIntervalSinceReferenceDate, 123)
            XCTAssertEqual(home.port, 8888)
            XCTAssertFalse(second.replaceAddresses(nil, for: homeId))
            XCTAssertFalse(second.replaceAddresses([.init(kind: .ip, host: "bad host", port: 1)], for: homeId))
            XCTAssertFalse(second.replaceAddresses([.init(kind: .ip, host: "192.0.2.1", port: 65536)], for: homeId))
            for invalid in ["999.0.2.1", "127.1", "192.000.2.1"] {
                XCTAssertFalse(second.replaceAddresses([.init(kind: .additional, host: invalid, port: 8888)], for: homeId))
            }
            XCTAssertEqual(reopen().macs.first, home)
            try await connect(home, expecting: ["home.ts.net:8888", "my.example:8888"])

            let list = [DirectAddress(kind: .additional, host: "new.example", port: 9123),
                        DirectAddress(kind: .shortName, host: "NEW.example.", port: 9123),
                        DirectAddress(kind: .ip, host: "2001:db8::1", port: 9876),
                        DirectAddress(kind: .ip, host: "2001:db8:0::1", port: 9876),
                        DirectAddress(kind: .additional, host: "new.example", port: 9124)]
            XCTAssertTrue(second.replaceAddresses(list, for: homeId))
            let third = reopen()
            let learned = try XCTUnwrap(third.macs.first)
            XCTAssertEqual(learned.routes.source, .advertised(list))
            XCTAssertEqual(learned.port, home.port)
            try await connect(learned, expecting: ["new.example:9123", "2001:db8::1:9876", "new.example:9124", "my.example:8888"])
            XCTAssertEqual(third.macs.last, first.macs.last)
            XCTAssertEqual(third.macs.last?.routes.snapshot, [])
            XCTAssertTrue(third.setAdditional(.init(host: "NEW.EXAMPLE", port: 9123), for: homeId))
            XCTAssertEqual(reopen().macs.first?.routes.snapshot.count, 3)
            XCTAssertTrue(third.replaceAddresses([], for: homeId))
            XCTAssertEqual(reopen().macs.first?.routes.snapshot, [.init(host: "NEW.EXAMPLE", port: 9123)])
            XCTAssertTrue(third.setAdditional(nil, for: homeId))
            XCTAssertEqual(reopen().macs.first?.routes.snapshot, [])
            XCTAssertEqual(third.tailcatCredentials.address(for: cloudId), tc)
            XCTAssertTrue(third.tailcatCredentials.nodePrivateKey(for: cloudId) == key)
            let saved = try Data(contentsOf: url)
            XCTAssertNil(saved.range(of: Data(tc.utf8)))
            XCTAssertNil(saved.range(of: Data(key.base64EncodedString().utf8)))
            XCTAssertFalse(second.setAdditional(.init(host: "stale", port: 9), for: homeId))
            XCTAssertEqual(second.macs.first, learned)
            XCTAssertEqual(try Data(contentsOf: url), saved)
        }
    }

    private func connect(_ mac: PairedMac, expecting targets: [String]) async throws {
        let savedPins = CertificateService(isolatedTrustedDevicesAt: root.appendingPathComponent("pins.json"))
        XCTAssertEqual(savedPins.pinnedCertificate(for: mac.id), certificate)
        var config = try XCTUnwrap(HostConnection.Configuration(
            pairedMac: mac, pins: savedPins, identity: device, client: IOSClientScenarios.phoneInfo()))
        let factory = Self.fake(session: homeSession, name: "Home")
        XCTAssertEqual(config.direct.map(\.description), targets)
        let wrongIdentity = FakeEngine()
        factory.welcome.engine.engineID = try XCTUnwrap(mac.engineId)
        let attempts = OSAllocatedUnfairLock(initialState: [String]())
        config.wrapTransport = { transport in
            attempts.withLock { $0.append(transport.endpoint.description) }
            return transport.endpoint.description == targets.last ? factory.factory() : wrongIdentity.factory()
        }
        let host = HostConnection(configuration: config, appState: nil)
        let state = await host.connect()
        XCTAssertTrue(state.isConnected)
        XCTAssertEqual(attempts.withLock { $0 }, targets)
        XCTAssertEqual(wrongIdentity.transports.count, targets.count - 1)
        XCTAssertTrue(wrongIdentity.transports.allSatisfy { $0.closeCalls == 1 && $0.sentFrames.count == 1 })
        await host.disconnect()
    }

    func testFirstListConsumesOnlyTheEditableCandidate() throws {
        let url = root.appendingPathComponent("remote_engines.json")
        func reopen() -> MacRegistry {
            MacRegistry(certificateService: pins, pushRegistrar: nil,
                        storage: .isolated(storeURL: url, defaults: defaults))
        }
        for host in ["office.ts.net", "personal.example"] {
            let mac = PairedMac(id: homeId, name: "Home", localHost: "local.ts.net", remoteHost: host,
                                port: 8910, deviceId: UUID(), addedAt: Date())
            XCTAssertTrue(reopen().add(mac))
            XCTAssertTrue(reopen().replaceAddresses([], for: homeId))
            XCTAssertEqual(reopen().macs.first?.routes.snapshot, [.init(host: host, port: 8910)])
            XCTAssertTrue(reopen().add(mac))
            XCTAssertTrue(reopen().replaceAddresses([.init(kind: .additional, host: host.uppercased(), port: 9)], for: homeId))
            XCTAssertNil(reopen().macs.first?.routes.additional)
            XCTAssertTrue(reopen().replaceAddresses([], for: homeId))
            XCTAssertEqual(reopen().macs.first?.routes.snapshot, [])
            XCTAssertTrue(reopen().add(mac))
            XCTAssertTrue(reopen().setAdditional(nil, for: homeId))
            XCTAssertTrue(reopen().replaceAddresses([], for: homeId))
            XCTAssertEqual(reopen().macs.first?.routes.snapshot, [])
            XCTAssertTrue(reopen().add(mac))
            let edit = EngineTCPEndpoint(host: "edited", port: 55)
            XCTAssertTrue(reopen().setAdditional(edit, for: homeId))
            XCTAssertTrue(reopen().replaceAddresses([], for: homeId))
            XCTAssertEqual(reopen().macs.first?.routes.snapshot, [edit])
        }
    }

    func testTruncationAndNewerVersionsAreRecoverable() throws {
        for file in ["paired_macs.json", "remote_engines.json"] {
            let url = root.appendingPathComponent(file)
            let storage = MacRegistryStorage.isolated(storeURL: url, defaults: defaults)
            let new = PairedMac(id: homeId, name: "New", localHost: "new", remoteHost: nil,
                                port: 9000, deviceId: UUID(), addedAt: Date())
            let truncated = Data("[{\"id\":".utf8)
            try truncated.write(to: url)
            let broken = MacRegistry(certificateService: pins, pushRegistrar: nil, storage: storage)
            XCTAssertTrue(broken.storeWasUnreadable)
            XCTAssertEqual(try Data(contentsOf: url), truncated)
            XCTAssertTrue(broken.add(new))
            XCTAssertEqual(try Data(contentsOf: url.appendingPathExtension("unreadable")), truncated)
            let future = Data("[{\"routes\":{\"version\":2}}]".utf8)
            try future.write(to: url)
            let newer = MacRegistry(certificateService: pins, pushRegistrar: nil, storage: storage)
            XCTAssertFalse(newer.add(new))
            XCTAssertEqual(try Data(contentsOf: url), future)
        }
    }

    func testAnUnreadableRegistryIsNotOverwrittenUntilTheUserChangesIt() throws {
        let url = root.appendingPathComponent("broken.json")
        try Data("{ not json".utf8).write(to: url)
        let storage = MacRegistryStorage.isolated(storeURL: url, defaults: defaults)

        let broken = MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro, storage: storage)
        XCTAssertTrue(broken.macs.isEmpty)
        broken.touchConnected(id: UUID())
        broken.recordWelcome(engineId: "e", deviceId: nil, for: UUID())
        XCTAssertEqual(try String(contentsOf: url, encoding: .utf8), "{ not json")

        broken.add(PairedMac(id: homeId, name: "Casa", localHost: "casa.local", remoteHost: nil, port: 8765,
                             deviceId: UUID(), addedAt: Date()))
        XCTAssertEqual(try String(contentsOf: url.appendingPathExtension("unreadable"), encoding: .utf8), "{ not json")
        XCTAssertEqual(MacRegistry(certificateService: pins, pushRegistrar: nil, proState: .pro, storage: storage).macs.map(\.id), [homeId])
    }

    func testANameIsShownSanitisedAndToldApartFromTheLocalEngine() {
        let long = String(repeating: "a", count: 100)
        XCTAssertEqual(PairedMac.sanitizedName("Ser\u{0007}vi\ndor\t  uno"), "Ser vi dor uno")
        XCTAssertEqual(PairedMac.sanitizedName(long).count, PairedMac.maxNameLength)
        XCTAssertEqual(PairedMac.sanitizedName("Casa"), "Casa")

        let mac = PairedMac(id: homeId, name: "Mi Mac\n", localHost: "casa.local", remoteHost: nil, port: 8765,
                            deviceId: UUID(), addedAt: Date())
        XCTAssertEqual([mac].displayName(of: mac), "Mi Mac")
        XCTAssertEqual([mac].displayName(of: mac, reservedNames: ["Mi Mac"]), L10n.engineNameWithHost(name: "Mi Mac", host: "casa.local"))
        let twin = PairedMac(id: cloudId, name: "Mi Mac", localHost: "", remoteHost: "nube.ts.net", port: 8765,
                             deviceId: UUID(), addedAt: Date())
        XCTAssertEqual([mac, twin].displayName(of: twin), L10n.engineNameWithHost(name: "Mi Mac", host: "nube.ts.net"))
    }

    // MARK: Device rpcs of a remote engine

    /// Sends one device rpc from `engine` and waits for its `rpc_result`.
    private func call<M: RPCMethod>(_ engine: UUID, _ method: M.Type, _ params: M.Params) async throws -> RPCResult {
        nextRPC += 1
        return try await send(engine, RPC(id: "d\(nextRPC)", M.self, params: params))
    }

    /// A device rpc as the engine writes it, whatever its method and params.
    private func call(_ engine: UUID, method: String, params: [String: KoeValue]) async throws -> RPCResult {
        nextRPC += 1
        return try await send(engine, RPC(id: "d\(nextRPC)", method: method, params: params))
    }

    private func send(_ engine: UUID, _ rpc: RPC) async throws -> RPCResult {
        let id = rpc.id
        let transport = try XCTUnwrap(fakes[engine]?.current)
        transport.deliver(Frame(rpc))
        return try await within(5, "rpc_result \(id)") {
            while true {
                for frame in transport.sentFrames {
                    if case .rpcResult(let result) = frame.message, result.id == id { return result }
                }
                try await Task.sleep(for: .milliseconds(2))
            }
        }
    }

    func testARemoteEnginesClipboardAndPageReachTheMac() async throws {
        try await startBoth()
        let own = EngineID.wireForm(cloudSession)

        let copy = try await call(cloudId, RPCMethods.ClipboardCopy.self, .init(sessionID: own, text: "git push"))
        let page = try await call(cloudId, RPCMethods.WebviewOpen.self, .init(sessionID: own, url: "http://localhost:5173/"))

        XCTAssertNil(copy.error)
        XCTAssertEqual(effects.copied, ["git push"])
        // The page opens in the session's Web tab, never in the browser, its engine's localhost
        // under the engine's alias. This engine does not announce `localhost_tunnel`: it is told
        // to update, and the tab says so (its proxy lets nothing through for it).
        XCTAssertEqual(page.error?.code, .unavailable)
        XCTAssertTrue(effects.opened.isEmpty)
        let session = alias(cloudSession, cloudId)
        let engineID = try XCTUnwrap(try connection(cloudId).info?.engineID)
        let webPage = try XCTUnwrap(engines.webPages.page(for: session))
        XCTAssertEqual(webPage.requestedURL.absoluteString, "http://\(LoopbackProxyRules.alias(engineID: engineID)):5173/")
        XCTAssertEqual(webPage.tunnel?.page.engine, cloudId)
        XCTAssertEqual(webPage.shownURL.absoluteString, "http://localhost:5173/", "the bar shows the agent's URL")
        XCTAssertTrue(webPage.isTunnelled)
        XCTAssertEqual(engines.webPageShown?.sessionId, session)
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSetWebView.self) { $0.sessionID }, [own])
        XCTAssertEqual(webPagesKept(cloudId).last, "http://localhost:5173/", "the engine keeps the agent's URL")

        // Closed with its button: the page goes, and the session's `web_view` on its engine.
        engines.closeWebPage(session)
        XCTAssertNil(engines.webPages.page(for: session))
        var polls = 0
        while sent(cloudId, RPCMethods.SessionSetWebView.self, { $0.sessionID }).count < 2, polls < 2500 {
            polls += 1
            try await Task.sleep(for: .milliseconds(2))
        }
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSetWebView.self) { $0.sessionID }, [own, own])
        XCTAssertNil(webPagesKept(cloudId).last ?? nil)
        assertLocalUntouched()
        // The store stays for the session's next page; the test's goes.
        try? await WKWebsiteDataStore.remove(forIdentifier: MacRemotePreviewStores.identifier(engine: cloudId,
                                                                                                session: session))
    }

    /// The URL of each `session.set_web_view` the Mac sent to an engine; nil clears it.
    private func webPagesKept(_ engine: UUID) -> [String?] {
        (fakes[engine]?.transports ?? []).flatMap(\.sentFrames).compactMap { frame in
            guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.SessionSetWebView.name,
                  let params = try? rpc.params(RPCMethods.SessionSetWebView.self) else { return nil }
            return .some(params.webView?.url)
        }
    }

    func testForgettingARemoteEngineClosesItsPages() async throws {
        try await startBoth()
        let own = EngineID.wireForm(cloudSession)
        _ = try await call(cloudId, RPCMethods.WebviewOpen.self, .init(sessionID: own, url: "http://localhost:5173/"))
        let session = alias(cloudSession, cloudId)
        XCTAssertNotNil(engines.webPages.page(for: session))
        XCTAssertEqual(engines.remotePreview.pages(of: cloudId).count, 1)

        await engines.forget(cloudId)

        XCTAssertNil(engines.webPages.page(for: session))
        XCTAssertTrue(engines.remotePreview.pages(of: cloudId).isEmpty)
        XCTAssertTrue(engines.remotePreview.stores.identifiers(of: cloudId).isEmpty, "its stores went with it")
    }

    func testWhatTheMacDoesNotAnnounceToARemoteEngineIsAnUnknownMethod() async throws {
        try await startBoth()
        let own = EngineID.wireForm(cloudSession)
        let shown = UUID()
        state.activeSessionId = shown

        let result = try await call(cloudId, RPCMethods.AppSelectSession.self, .init(sessionID: own, targetSessionID: own))

        XCTAssertEqual(result.error?.code, .unknownMethod)
        XCTAssertTrue(effects.isUntouched)
        XCTAssertEqual(state.activeSessionId, shown, "the Mac's window keeps its session")
    }

    /// The agent's `open_file` waits for that engine's session, whose Files read the engine's file.
    func testARemoteEnginesFileOpensInItsOwnSessionsFiles() async throws {
        try await startBoth()
        let session = alias(cloudSession, cloudId)
        let result = try await call(cloudId, RPCMethods.EditorOpenFile.self,
                                    .init(sessionID: EngineID.wireForm(cloudSession), path: "/srv/notes.md", line: 2))
        XCTAssertNil(result.error)
        let request = try XCTUnwrap(EditorStateRegistry.shared.takePendingOpen(sessionId: session))
        XCTAssertEqual(request.fileURL.path, "/srv/notes.md")
        XCTAssertEqual(request.line, 2)
        XCTAssertTrue(effects.isUntouched)
    }

    func testACallNamingAnotherEnginesOrTheLocalSessionIsNotFound() async throws {
        try await startBoth()

        for (what, target) in [
            ("the home engine's session", EngineID.wireForm(homeSession)),
            ("the home engine's session by its app id", EngineID.wireForm(alias(homeSession, homeId))),
            ("the local engine's session", EngineID.wireForm(localSession)),
            ("an unknown session", EngineID.wireForm(UUID())),
        ] {
            let result = try await call(cloudId, RPCMethods.ClipboardCopy.self, .init(sessionID: target, text: "x"))
            XCTAssertEqual(result.error?.code, .notFound, what)
        }
        XCTAssertTrue(effects.isUntouched)
    }

    func testOneEnginesLimitDoesNotTouchAnotherEngine() async throws {
        try await startBoth()
        let cloudOwn = EngineID.wireForm(cloudSession)
        for index in 0..<MacRemoteDeviceSinks.callsPerMinute {
            let result = try await call(cloudId, RPCMethods.ClipboardCopy.self, .init(sessionID: cloudOwn, text: "c\(index)"))
            XCTAssertNil(result.error)
        }

        let over = try await call(cloudId, RPCMethods.ClipboardCopy.self, .init(sessionID: cloudOwn, text: "over"))
        let big = String(repeating: "a", count: MacRemoteDeviceSinks.maxClipboardBytes + 1)
        let tooBig = try await call(homeId, RPCMethods.ClipboardCopy.self,
                                    .init(sessionID: EngineID.wireForm(homeSession), text: big))
        let home = try await call(homeId, RPCMethods.ClipboardCopy.self,
                                  .init(sessionID: EngineID.wireForm(homeSession), text: "casa"))

        XCTAssertEqual(over.error?.code, .rateLimited)
        XCTAssertEqual(tooBig.error?.code, .invalidParams)
        XCTAssertNil(home.error, "the other engine has its own limit")
        XCTAssertEqual(effects.copied.last, "casa")
        XCTAssertEqual(effects.copied.count, MacRemoteDeviceSinks.callsPerMinute + 1)
    }

    func testEveryCallIsLoggedWithItsEngineMethodAndResultButNoContent() async throws {
        try await startBoth()
        let own = EngineID.wireForm(cloudSession)
        let secret = "s3cr3t-token"

        _ = try await call(cloudId, RPCMethods.ClipboardCopy.self, .init(sessionID: own, text: secret))
        _ = try await call(cloudId, RPCMethods.BrowserOpenURL.self,
                           .init(sessionID: own, url: "https://example.com/callback?code=\(secret)"))
        _ = try await call(cloudId, RPCMethods.BrowserOpenURL.self, .init(sessionID: own, url: "file:///\(secret)"))
        _ = try await call(cloudId, RPCMethods.ClipboardCopy.self, .init(sessionID: EngineID.wireForm(UUID()), text: secret))
        // Refused before any handler runs: params that do not decode, and what the Mac does
        // not announce to a remote engine.
        let undecodable = try await call(cloudId, method: RPCMethods.ClipboardCopy.name,
                                         params: ["session_id": .string(own), "text": .int(7), "note": .string(secret)])
        let unannounced = try await call(cloudId, RPCMethods.AppSelectSession.self,
                                         .init(sessionID: own, targetSessionID: own))
        _ = try await call(cloudId, RPCMethods.EditorOpenFile.self, .init(sessionID: own, path: "/\(secret)"))
        XCTAssertNotNil(EditorStateRegistry.shared.takePendingOpen(sessionId: alias(cloudSession, cloudId)))
        let unknown = try await call(cloudId, method: "shell.run", params: ["command": .string(secret)])
        let smuggled = try await call(cloudId, method: "x \(secret) https://example.com", params: [:])

        XCTAssertEqual(undecodable.error?.code, .invalidParams)
        for result in [unannounced, unknown, smuggled] { XCTAssertEqual(result.error?.code, .unknownMethod) }
        XCTAssertEqual(effects.copied, [secret], "only the first copy reached the Mac")
        XCTAssertEqual(deviceCalls, [
            .init(engine: cloudId, method: RPCMethods.ClipboardCopy.name, error: nil),
            .init(engine: cloudId, method: RPCMethods.BrowserOpenURL.name, error: nil),
            .init(engine: cloudId, method: RPCMethods.BrowserOpenURL.name, error: .invalidParams),
            .init(engine: cloudId, method: RPCMethods.ClipboardCopy.name, error: .notFound),
            .init(engine: cloudId, method: RPCMethods.ClipboardCopy.name, error: .invalidParams),
            .init(engine: cloudId, method: RPCMethods.AppSelectSession.name, error: .unknownMethod),
            .init(engine: cloudId, method: RPCMethods.EditorOpenFile.name, error: nil),
            .init(engine: cloudId, method: EngineDeviceRPCHandler.unknownMethodPlaceholder, error: .unknownMethod),
            .init(engine: cloudId, method: EngineDeviceRPCHandler.unknownMethodPlaceholder, error: .unknownMethod),
        ])
        for line in deviceCalls.map(\.logLine) {
            XCTAssertFalse(line.contains(secret), line)
            XCTAssertFalse(line.contains("example.com"), line)
            XCTAssertTrue(line.contains(cloudId.uuidString), line)
        }
    }

    // MARK: Isolation

    /// A remote engine's Koe, decisions and voice hand-off never reach what the Mac holds for the
    /// local engine: Koe's pause, and the voice mode stay as they were.
    func testARemoteEnginesKoeDecisionsAndVoiceHandoffLeaveTheLocalStateAlone() async throws {
        fakes[cloudId] = Self.fake(session: cloudSession, name: "nube", koePaused: true)
        state.koePaused = false
        let before = (state.koePaused, state.isVoiceModeActive, state.activeSessionId)

        try await startBoth()
        let cloud = try connection(cloudId)
        try await waitUntil(5, "the cloud engine served its decisions") {
            self.fakes[self.cloudId]?.current?.sentFrames.contains { frame in
                if case .rpc(let rpc) = frame.message { return rpc.method == RPCMethods.DecisionList.name }
                return false
            } == true
        }
        try await Task.sleep(for: .milliseconds(200))
        cloud.voice.receive(.voiceHandoff(VoiceHandoff(handoff: .request)))

        XCTAssertFalse(cloud.writesDeviceState)
        XCTAssertNil(cloud.voice.onStopForHandoff, "no voice wired to a remote engine")
        XCTAssertEqual(state.koePaused, before.0)
        XCTAssertEqual(state.isVoiceModeActive, before.1)
        XCTAssertEqual(state.activeSessionId, before.2)
        assertLocalUntouched()
    }

    func testLocalListSurvivesAConflictingPairingAndLossOfPro() async throws {
        fakes[homeId] = Self.fake(session: localSession, name: "Remote")
        try pair(homeId, name: "Casa", host: "casa.local")
        makeEngines()
        let local = Self.fake(session: localSession, name: "Local")
        let client = EngineClient(configuration: local.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        let host = EngineSessionHost { client }
        engines.installLocal(host)
        _ = try await host.start()
        engines.start()
        let remoteID = alias(localSession, homeId)
        try await waitUntil(5, "both lists") {
            host.isLoaded && self.state.sessions[remoteID]?.name == "Remote"
        }
        let list = try XCTUnwrap(engines.sessionList(for: MacEngines.localKey))
        XCTAssertEqual(list.snapshots(terminalDevice: nil)[localSession]?.name, "Local")
        registry.setProState(.signedOut)
        try await waitUntil(5, "remote removed") { self.engines.connections.connections.isEmpty }
        XCTAssertTrue(engines.sessionList(for: MacEngines.localKey) === list)
        XCTAssertTrue(host.client === client)
        XCTAssertTrue(host.isConnected)
        XCTAssertNil(state.sessions[remoteID])
        XCTAssertEqual(host.session(localSession)?.name, "Local")
    }

    /// Sessions with the ids of the local engine's and of another engine's, and an engine with
    /// the name of another: each stays its own (engine, id), and the names are told apart.
    func testIdsAndNamesThatClashStayWithTheirOwnEngine() async throws {
        fakes[cloudId] = Self.fake(session: cloudSession, name: "nube",
                                   also: [(localSession, "impostora"), (homeSession, "gemela")])
        try pair(homeId, name: "Casa", host: "casa.local")
        try pair(cloudId, name: "Casa", host: "192.0.2.10")
        makeEngines()
        engines.start()
        try await waitUntil(5, "both engines with their sessions") {
            self.state.sessions[self.alias(self.homeSession, self.homeId)] != nil
                && self.state.sessions[self.alias(self.homeSession, self.cloudId)] != nil
                && self.state.sessions[self.alias(self.localSession, self.cloudId)] != nil
        }

        XCTAssertEqual(state.sessions[alias(homeSession, homeId)]?.name, "casa")
        XCTAssertEqual(state.sessions[alias(homeSession, cloudId)]?.name, "gemela")
        XCTAssertEqual(state.sessions[alias(localSession, cloudId)]?.name, "impostora")
        XCTAssertEqual(engines.engine(ofSession: alias(homeSession, cloudId)), cloudId)
        XCTAssertEqual(engines.engine(ofSession: alias(homeSession, homeId)), homeId)
        assertLocalUntouched()

        let rows = engines.remoteRows(localName: "Casa")
        XCTAssertEqual(Set(rows.map(\.name)).count, 2, "two engines named alike are told apart")
        XCTAssertFalse(rows.contains { $0.name == "Casa" }, "neither passes for the local engine")
        XCTAssertNotEqual(engines.displayName(of: homeId), engines.displayName(of: cloudId))

        // The clashing session is the cloud's: a call for it reaches the Mac.
        let result = try await call(cloudId, RPCMethods.ClipboardCopy.self,
                                    .init(sessionID: EngineID.wireForm(homeSession), text: "t"))
        XCTAssertNil(result.error)
        XCTAssertEqual(effects.copied, ["t"])
    }

    /// A remote project names its main session by the engine's id; on the Mac that session
    /// shows under its alias, and so does the project's main session: the sidebar finds its
    /// row and «Ver plan» opens it.
    func testARemoteProjectsMainSessionIsItsAliasedSession() async throws {
        let projectId = UUID()
        let wireProject = KoeWire.Project(id: EngineID.wireForm(projectId), rev: 1, name: "api", color: "blue",
                                            icon: "folder.fill", mainSessionID: EngineID.wireForm(homeSession))
        fakes[homeId] = Self.fake(session: homeSession, name: "casa", projects: [wireProject])
        try await startBoth()
        let main = alias(homeSession, homeId)
        try await waitUntil(5, "the home engine's project merged") {
            self.state.projects.contains { $0.id == projectId }
        }

        XCTAssertEqual(state.projects.first { $0.id == projectId }?.mainSessionId, main)
        let home = engines.sidebarSource(try XCTUnwrap(engines.entry(homeId)))
        XCTAssertEqual(home.projects.first { $0.id == projectId }?.mainSessionId, main)
        let group = try XCTUnwrap(engines.sidebarGroups(local: nil).groups.first { $0.id == homeId })
        XCTAssertEqual(group.index.aggregate(for: projectId).main?.id, main)
        assertLocalUntouched()
    }

    // MARK: Routing the user's actions by the session's engine

    /// The session ids (as the engine knows them) of every `M` rpc the Mac sent to an engine.
    private func sent<M: RPCMethod>(_ engine: UUID, _ method: M.Type, _ session: (M.Params) -> String) -> [String] {
        (fakes[engine]?.transports ?? []).flatMap(\.sentFrames).compactMap { frame in
            guard case .rpc(let rpc) = frame.message, rpc.method == M.name,
                  let params = try? rpc.params(M.self) else { return nil }
            return session(params)
        }
    }

    /// Two remote engines each with a Koe of the same fixed id, and one of them with a session
    /// of the local session's UUID: every action reaches only the engine of the session it
    /// names, and a local session's goes to the local path.
    func testEachActionGoesOnlyToItsSessionsEngineWhateverTheIdsShare() async throws {
        let koe = UUID()
        let request = PendingPermission(requestID: "r-1", toolUseID: "t1", tool: "Bash", message: EngineSessionTranslatorTests.permissionText,
                                        allowAlways: true)
        fakes = [homeId: Self.fake(session: homeSession, name: "casa", also: [(koe, "Koe")], status: .running, pending: request),
                 cloudId: Self.fake(session: cloudSession, name: "nube", also: [(koe, "Koe"), (localSession, "impostora")],
                                    status: .running, pending: request)]
        try await startBoth()
        try await waitUntil(5, "the clashing sessions merged") {
            self.state.sessions[self.alias(koe, self.homeId)]?.pendingPermissionRequestId != nil
                && self.state.sessions[self.alias(koe, self.cloudId)]?.pendingPermissionRequestId != nil
                && self.state.sessions[self.alias(self.localSession, self.cloudId)] != nil
        }
        let homeKoe = alias(koe, homeId)
        let cloudKoe = alias(koe, cloudId)
        let impostor = alias(localSession, cloudId)
        let wire = EngineID.wireForm

        XCTAssertTrue(engines.sendPrompt("a casa", to: homeKoe, isVoice: false))
        XCTAssertTrue(engines.sendPrompt("a la nube", to: impostor, isVoice: true))
        XCTAssertTrue(engines.respondPermission(sessionId: cloudKoe, granted: true, always: false))
        XCTAssertTrue(engines.answerQuestion(sessionId: homeKoe, questionIndex: 0, optionIndex: 0))
        XCTAssertTrue(engines.cancel(sessionId: cloudKoe))
        // The local engine's sessions are not the remote engines' to take.
        XCTAssertFalse(engines.sendPrompt("local", to: localSession, isVoice: false))
        XCTAssertFalse(engines.respondPermission(sessionId: localSession, granted: true, always: false))
        XCTAssertFalse(engines.answerQuestion(sessionId: localSession, questionIndex: 0, optionIndex: 0))
        XCTAssertFalse(engines.cancel(sessionId: localSession))

        try await waitUntil(5, "every rpc out") {
            self.sent(self.cloudId, RPCMethods.SessionCancel.self, \.sessionID).count == 1
                && self.sent(self.homeId, RPCMethods.QuestionAnswer.self, \.sessionID).count == 1
                && self.sent(self.cloudId, RPCMethods.PermissionAnswer.self, \.sessionID).count == 1
                && self.sent(self.cloudId, RPCMethods.SessionSend.self, \.sessionID).count == 1
        }
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.sessionID), [wire(koe)])
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [wire(localSession)])
        XCTAssertEqual(sent(cloudId, RPCMethods.PermissionAnswer.self, \.sessionID), [wire(koe)])
        XCTAssertEqual(sent(homeId, RPCMethods.PermissionAnswer.self, \.sessionID), [])
        XCTAssertEqual(sent(homeId, RPCMethods.QuestionAnswer.self, \.sessionID), [wire(koe)])
        XCTAssertEqual(sent(cloudId, RPCMethods.QuestionAnswer.self, \.sessionID), [])
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionCancel.self, \.sessionID), [wire(koe)])
        XCTAssertEqual(sent(homeId, RPCMethods.SessionCancel.self, \.sessionID), [])
        // Each prompt shows in its own session's chat only, never in the local one's (the fake
        // engine's empty answer adds an error line, which is not what is checked here).
        XCTAssertEqual(state.messages(for: homeKoe).filter { $0.type == .user }.map(\.text), ["a casa"])
        XCTAssertEqual(state.messages(for: impostor).filter { $0.type == .user }.map(\.text), ["a la nube"])
        XCTAssertTrue(state.messages(for: cloudKoe).filter { $0.type == .user }.isEmpty)
        XCTAssertTrue(state.messages(for: localSession).isEmpty)
        assertLocalUntouched()
    }

    func testTheRouteFollowsTheSessionsEngineMark() async throws {
        try await startBoth()

        if case .local = engines.route(ofSession: localSession) {} else { XCTFail("an unmarked session is the local engine's") }
        guard case .remote(let connection) = engines.route(ofSession: alias(cloudSession, cloudId)) else {
            return XCTFail("a connected remote engine's session")
        }
        XCTAssertTrue(connection === engines.connection(for: cloudId))
    }

    /// An engine that went offline gets nothing: its prompts stay in the outbox, and an
    /// action that still names one never reaches the other engine.
    func testAnOfflineEnginesSessionSendsNothingAnywhere() async throws {
        try await startBoth()
        let home = try XCTUnwrap(fakes[homeId])
        let homeSessionId = alias(homeSession, homeId)
        home.openError = .connectionFailed(posixCode: 61, description: "refused")
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "the home engine offline") {
            if case .offline = self.engines.state(of: self.homeId) { return true }
            return false
        }

        engines.sendPrompt("nadie", to: homeSessionId, isVoice: false)
        engines.cancel(sessionId: homeSessionId)
        try await Task.sleep(for: .milliseconds(150))

        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [])
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionCancel.self, \.sessionID), [])
        XCTAssertEqual(state.messages(for: homeSessionId).last?.status, .queued)
        assertLocalUntouched()
    }

    /// A remote session stays on screen while its engine is offline, and stays
    /// the active session: a dictation that ends then reaches no local session.
    func testADictationForAShownSessionOfAnOfflineEngineReachesNoLocalSession() async throws {
        try await startBoth()
        let homeSessionId = alias(homeSession, homeId)
        state.activeSessionId = homeSessionId
        engines.shownRemoteSession = RemoteSelection(engine: homeId, session: homeSessionId)
        XCTAssertEqual(engines.sendDictation("a casa", isVoice: true), .remote(homeSessionId))

        let home = try XCTUnwrap(fakes[homeId])
        home.openError = .connectionFailed(posixCode: 61, description: "refused")
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "the home engine offline, the active session retained") {
            if case .offline = self.engines.state(of: self.homeId) { return self.state.activeSessionId == homeSessionId }
            return false
        }
        XCTAssertEqual(engines.displayedRemoteSession?.session, homeSessionId, "still on screen")

        XCTAssertEqual(engines.sendDictation("nadie", isVoice: true), .waiting(homeSessionId))
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [])
        XCTAssertTrue(state.messages(for: localSession).isEmpty)
        XCTAssertEqual(state.messages(for: homeSessionId).first { $0.text == "nadie" }?.status, .queued)
        assertLocalUntouched()

        // With no remote session on screen the local engine's path takes it.
        engines.shownRemoteSession = nil
        state.activeSessionId = nil
        XCTAssertEqual(engines.sendDictation("local", isVoice: false), .local)
        state.activeSessionId = localSession
        XCTAssertEqual(engines.sendDictation("local", isVoice: false), .local)
    }

    /// The window's base is the session it draws, another engine's too: Settings' back names it
    /// while its engine is connected and once it is offline, with the same active session.
    func testSettingsLeadsBackToARemoteSessionAlsoOffline() async throws {
        try await startBoth()
        let homeSessionId = alias(homeSession, homeId)
        state.activeSessionId = homeSessionId
        engines.shownRemoteSession = RemoteSelection(engine: homeId, session: homeSessionId)
        let name = try XCTUnwrap(state.sessions[homeSessionId]?.name)
        XCTAssertFalse(name.isEmpty)
        let names = NavigationPlaceNames(session: { self.engines.remoteSessionName(of: $0) })
        var stack = AppNavigation(layout: .wide)
        stack.rebase(session: engines.shownSessionId)
        stack.open()
        XCTAssertEqual(SettingsIsland(stack, names: names).backLabel, L10n.backTo(place: name))

        let home = try XCTUnwrap(fakes[homeId])
        home.openError = .connectionFailed(posixCode: 61, description: "refused")
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "the home engine offline, the active session retained") {
            if case .offline = self.engines.state(of: self.homeId) { return self.state.activeSessionId == homeSessionId }
            return false
        }
        XCTAssertEqual(engines.shownSessionId, homeSessionId)
        stack.rebase(session: engines.shownSessionId)
        XCTAssertTrue(stack.isInSettings, "the engine going offline takes nobody out of Settings")
        XCTAssertEqual(stack.base, .session(homeSessionId))
        XCTAssertEqual(SettingsIsland(stack, names: names).backLabel, L10n.backTo(place: name))

        // A local session on screen is the base, and no remote one's name is its.
        engines.shownRemoteSession = nil
        state.activeSessionId = localSession
        XCTAssertEqual(engines.shownSessionId, localSession)
        XCTAssertNil(engines.remoteSessionName(of: localSession))
    }

    /// A dictation for the shown session of an offline engine waits for it, as on the desktop:
    /// nothing goes out while it is offline, and once it is back the prompt goes once, to that
    /// engine only, never to a local session nor to another engine.
    func testADictationForAnOfflineEnginesSessionIsSentOnceWhenItComesBack() async throws {
        try await startBoth()
        let homeSessionId = alias(homeSession, homeId)
        state.activeSessionId = homeSessionId
        engines.shownRemoteSession = RemoteSelection(engine: homeId, session: homeSessionId)
        let home = try XCTUnwrap(fakes[homeId])
        home.openError = .connectionFailed(posixCode: 61, description: "refused")
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "the home engine offline, the active session retained") {
            if case .offline = self.engines.state(of: self.homeId) { return self.state.activeSessionId == homeSessionId }
            return false
        }

        XCTAssertEqual(engines.sendDictation("espera a casa", isVoice: true), .waiting(homeSessionId))
        XCTAssertEqual(state.messages(for: homeSessionId).last?.status, .queued)
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.sessionID), [])
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [])

        home.openError = nil
        try await waitUntil(5, "the waiting dictation sent to the home engine") {
            self.sent(self.homeId, RPCMethods.SessionSend.self, \.sessionID) == [EngineID.wireForm(self.homeSession)]
        }
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.text), ["espera a casa"])
        XCTAssertEqual(state.messages(for: homeSessionId).filter { $0.type == .user }.map(\.text), ["espera a casa"])

        // Once only: another reconnection sends nothing more.
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "the home engine back again") {
            self.engines.state(of: self.homeId) == .connected
                && self.state.sessions[homeSessionId] != nil
        }
        try await Task.sleep(for: .milliseconds(150))
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.sessionID).count, 1)
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [])
        XCTAssertTrue(state.messages(for: localSession).isEmpty)
        assertLocalUntouched()
    }

    /// An explicit retry uses the same trust and outbox. Pairing again would discard both.
    func testAWaitingDictationGoesOutAfterManualRetryWithSamePairing() async throws {
        try await startBoth()
        let homeSessionId = alias(homeSession, homeId)
        state.activeSessionId = homeSessionId
        engines.shownRemoteSession = RemoteSelection(engine: homeId, session: homeSessionId)
        let home = try XCTUnwrap(fakes[homeId])
        home.current?.deliver(Frame(Close(code: .revoked, message: "device revoked")))
        try await waitUntil(5, "revoked") { try self.connection(self.homeId).status == .revoked }
        let revoked = try connection(homeId)

        XCTAssertEqual(engines.sendDictation("tras revocar", isVoice: true), .waiting(homeSessionId))

        engines.retry(homeId)
        try await waitUntil(5, "the waiting dictation sent after retry") {
            self.sent(self.homeId, RPCMethods.SessionSend.self, \.sessionID) == [EngineID.wireForm(self.homeSession)]
        }
        XCTAssertTrue(try connection(homeId) === revoked)
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.text), ["tras revocar"])
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [])
        assertLocalUntouched()
    }

    /// A waiting dictation leaves with its engine when the engine is forgotten.
    func testAForgottenEngineTakesItsWaitingDictationWithIt() async throws {
        try await startBoth()
        let homeSessionId = alias(homeSession, homeId)
        engines.shownRemoteSession = RemoteSelection(engine: homeId, session: homeSessionId)
        let home = try XCTUnwrap(fakes[homeId])
        home.openError = .connectionFailed(posixCode: 61, description: "refused")
        home.current?.closeByPeer(code: 1001)
        try await waitUntil(5, "the home engine offline") {
            if case .offline = self.engines.state(of: self.homeId) { return true }
            return false
        }
        XCTAssertEqual(engines.sendDictation("olvidada", isVoice: false), .waiting(homeSessionId))
        XCTAssertEqual(state.messages(for: homeSessionId).last?.status, .queued)

        await engines.forget(homeId)

        XCTAssertNil(state.sessions[homeSessionId])
        XCTAssertNil(engines.remoteDrafts[homeId])
        XCTAssertTrue(engines.sendPrompt("late", to: homeSessionId, isVoice: false), "no local fallback")
        XCTAssertEqual(sent(homeId, RPCMethods.SessionSend.self, \.sessionID), [])
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [])
        assertLocalUntouched()
    }

    /// Closing the remote session on screen never hands the window to a session the user does
    /// not see: not another engine's running one, nor a local one, which the connection's own
    /// pick would take since every engine's sessions share `AppState`.
    func testClosingTheShownRemoteSessionActivatesNoOtherEnginesSession() async throws {
        fakes = [homeId: Self.fake(session: homeSession, name: "casa", status: .running),
                 cloudId: Self.fake(session: cloudSession, name: "nube", status: .running)]
        state.sessions[localSession]?.isRunning = true
        try await startBoth()
        let homeSessionId = alias(homeSession, homeId)
        let cloudSessionId = alias(cloudSession, cloudId)
        try await waitUntil(5, "both remote sessions running") {
            self.state.sessions[homeSessionId]?.isRunning == true && self.state.sessions[cloudSessionId]?.isRunning == true
        }
        engines.openSession(homeSessionId, engine: homeId)
        XCTAssertEqual(state.activeSessionId, homeSessionId)

        engines.closeSession(homeSessionId)

        XCTAssertNotEqual(state.activeSessionId, cloudSessionId)
        XCTAssertNotEqual(state.activeSessionId, localSession)
        XCTAssertNil(state.activeSessionId)
        XCTAssertNil(engines.shownRemoteSession)
        XCTAssertNil(engines.displayedRemoteSession)
        XCTAssertEqual(engines.sendDictation("a nadie remoto", isVoice: true), .local)
        try await waitUntil(5, "the close sent to the home engine") {
            self.sent(self.homeId, RPCMethods.SessionClose.self, \.sessionID) == [EngineID.wireForm(self.homeSession)]
        }
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [])
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionClose.self, \.sessionID), [])
        XCTAssertTrue(state.messages(for: cloudSessionId).filter { $0.type == .user }.isEmpty)
    }

    /// The window shows a remote session's terminal from the moment its agent starts: it may be
    /// asking there before the session runs.
    func testARemoteSessionsAgentRunsFromTheMomentItStarts() async throws {
        try await startBoth()
        let selection = RemoteSelection(engine: homeId, session: alias(homeSession, homeId))
        XCTAssertFalse(engines.isRunning(selection), "stopped")
        for (index, status) in [SessionStatus.starting, .running].enumerated() {
            fakes[homeId]?.current?.deliver(Frame(SessionPatch(
                sessionID: EngineID.wireForm(homeSession), rev: Int64(index + 2),
                changes: SessionChanges(status: status)), seq: UInt64(index + 1)))
            let mirror = try connection(homeId).sessionMirror
            try await waitUntil(3, "\(status)") { mirror.sessions[EngineID.wireForm(self.homeSession)]?.status == status }
            XCTAssertTrue(engines.isRunning(selection), "\(status)")
        }
    }

    /// With another running session of the same engine and project, closing the one on screen
    /// opens it, and the window, the active session and the next dictation all follow.
    func testClosingTheShownRemoteSessionOpensARunningSiblingOfItsEngine() async throws {
        let sibling = UUID()
        fakes = [homeId: Self.fake(session: homeSession, name: "casa", also: [(sibling, "casa-2")], status: .running),
                 cloudId: Self.fake(session: cloudSession, name: "nube", status: .running)]
        state.sessions[localSession]?.isRunning = true
        try await startBoth()
        let homeSessionId = alias(homeSession, homeId)
        let siblingId = alias(sibling, homeId)
        try await waitUntil(5, "the home engine's sessions running") {
            self.state.sessions[homeSessionId]?.isRunning == true && self.state.sessions[siblingId]?.isRunning == true
        }
        engines.openSession(homeSessionId, engine: homeId)

        engines.closeSession(homeSessionId)

        XCTAssertEqual(state.activeSessionId, siblingId)
        XCTAssertEqual(engines.shownRemoteSession, RemoteSelection(engine: homeId, session: siblingId))
        XCTAssertEqual(engines.sendDictation("a la hermana", isVoice: true), .remote(siblingId))
        try await waitUntil(5, "the dictation sent to the home engine") {
            self.sent(self.homeId, RPCMethods.SessionSend.self, \.sessionID) == [EngineID.wireForm(sibling)]
        }
        XCTAssertEqual(sent(cloudId, RPCMethods.SessionSend.self, \.sessionID), [])
        assertLocalUntouched()
    }

    /// A remote engine that takes the local engine's name never reads as it.
    func testARemoteEngineNamedLikeTheLocalOneNeverReadsAsIt() async throws {
        try pair(cloudId, name: "Nube", host: "192.0.2.10")
        makeEngines()
        engines.localEngineName = { "Fake" }
        engines.start()
        // The fake engine's welcome calls it «Fake», which the registry remembers.
        try await waitUntil(5, "the cloud engine connected under the local engine's name") {
            self.engines.state(of: self.cloudId) == .connected
                && self.registry.macs.first { $0.id == self.cloudId }?.name == "Fake"
        }

        let subtitle = try XCTUnwrap(engines.displayName(of: cloudId))
        XCTAssertNotEqual(subtitle, "Fake")
        XCTAssertEqual(subtitle, L10n.engineNameWithHost(name: "Fake", host: "192.0.2.10"))
        XCTAssertEqual(engines.remoteRows(localName: "Fake").map(\.name), [subtitle])

        // Reached through remote access only, it has no host to tell it apart: it says so.
        let hostless = PairedMac(id: homeId, name: "Fake", localHost: "", remoteHost: nil, port: 8765,
                                 deviceId: UUID(), addedAt: Date())
        let name = MacEngines.displayName(of: hostless, in: [hostless], localName: "Fake\n")
        XCTAssertNotEqual(name, "Fake")
        XCTAssertEqual(name, L10n.engineNameWithHost(name: "Fake", host: L10n.enginesRemoteAccess))
        XCTAssertEqual(MacEngines.displayName(of: hostless, in: [hostless], localName: "Casa"), "Fake")
    }

    /// With the app's dispatcher set, each connection brings its sessions' events to it,
    /// without taking the dispatcher's action sinks.
    func testEveryConnectionTakesTheDispatcherForEventsOnly() async throws {
        let dispatcher = ActionDispatcher(state: state)
        var prompts: [UUID] = []
        dispatcher.onSendPrompt = { id, _, _ in prompts.append(id) }
        try pair(homeId, name: "Casa", host: "casa.local")
        makeEngines()
        engines.dispatcher = dispatcher
        engines.start()
        try await waitUntil(5, "the home engine connected") { self.engines.state(of: self.homeId) == .connected }

        XCTAssertTrue(try connection(homeId).sessionFeed.dispatcher === dispatcher)
        XCTAssertNotNil(dispatcher.onSendPrompt, "the Mac's sinks stay its own")
        dispatcher.onSendPrompt?(localSession, "x", false)
        XCTAssertEqual(prompts, [localSession])
    }
}

extension MacEnginesTests {
    /// Real work windows in the isolated host. The initial and returning projections
    /// are held still over loaded content. Failure and recovery use the fake transports.
    func testWorkNoticeWindows() async throws {
        try TestHostIsolation.require()
        let folder = ProcessInfo.processInfo.environment["KOECODE_CAPTURE_DIR"].map {
            URL(fileURLWithPath: $0, isDirectory: true)
        }
        if let folder { try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true) }
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { restore(); AccessibilityProbe.setAssistiveAppAttached(false) }
        UserDefaults.standard.set(SharedSessionListFilter.active.rawValue, forKey: "sessionListFilter")
        let rig = try AppWindowRig()
        state = rig.services.appState
        let project = KoeWire.Project(id: EngineID.wireForm(UUID()), rev: 1, name: "Recetas", color: "blue",
                                        icon: "folder.fill", mainSessionID: EngineID.wireForm(homeSession))
        for (engine, session, isKoe) in [(homeId, homeSession, false), (cloudId, cloudSession, true)] {
            let history = FakeChatHistory()
            let id = EngineID.wireForm(session)
            history.add(ChatItem(id: "question", sessionID: id, rev: 1, ts: 1, kind: .user,
                                 user: ChatUser(text: "¿Cómo va la lista de la compra?", voice: false, delivery: .received)))
            history.add(ChatItem(id: "answer", sessionID: id, rev: 1, ts: 2, kind: .assistant,
                                 assistant: ChatAssistant(text: "Ya puedes marcar ingredientes y compartir la lista.\n\nHe probado el cambio con dos recetas que llevan aceite. La lista suma las dos cantidades.")))
            fakes[engine] = Self.fake(session: session, name: isKoe ? "Koe" : "Lista compartida",
                                      projects: isKoe ? [] : [project], status: .running, history: history)
            fakes[engine]?.welcome.terminalDevice = "app:mac_app"
            fakes[engine]?.welcome.engine.engineName = isKoe ? "Estudio" : "Casa"
        }
        try await startBoth(handshake: .seconds(30))
        let devices = FakeEngine()
        devices.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.DeviceList.name else { return nil }
            let phone = PairedDevice(deviceID: "demo", name: "iPhone", pairedAt: 0, connected: true)
            return RPCResult(id: rpc.id, RPCMethods.DeviceList.self, result: DeviceListResult(devices: [phone]))
        }
        let client = EngineClient(configuration: devices.configuration())
        _ = await client.connect()
        defer { Task { await client.disconnect() } }
        rig.services.engineDevices = EngineDevicesModel(engine: { client })
        await rig.services.engineDevices.refresh()
        rig.services.macEngines = engines
        engines.localEngineName = { L10n.enginesThisComputer }
        rig.services.engineService.showForCaptures(.connected(.init(
            mode: .agent, engineVersion: "demo", engineProtocol: .current, engineID: "demo", bootID: nil)))
        for (key, session, name) in [(homeId, homeSession, "session"), (cloudId, cloudSession, "koe")] {
            let local = alias(session, key)
            let host = try connection(key)
            engines.openSession(local, engine: key)
            engines.connections.focus(key == homeId ? cloudId : homeId)
            try await waitUntil(5, "loaded work") { self.state.messages(for: local).count == 2 }
            for (appearance, theme) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
                let window = AppWindowRig.layOutWindow(rig.window(), size: CGSize(width: 1180, height: 700),
                                                       appearance: appearance)
                defer { window.orderOut(nil); window.contentViewController = nil }
                func toolbarButton(_ label: String) -> AnyObject? {
                    window.toolbar?.items.compactMap(\.view).compactMap {
                        AccessibilityProbe.element(named: label, in: $0)
                    }.first
                }
                var previousLabel: String?
                func take(_ stage: String, open: Bool = false, header: Bool = false) throws {
                    state.observedSession(for: local).chooseAgentTerminal(false)
                    let image: NSBitmapImageRep?
                    if folder != nil {
                        image = try XCTUnwrap(ViewCaptureTests.composited(window, above: true))
                    } else {
                        // Exercise the same mounted toolbar without requiring window capture.
                        image = nil
                        window.setFrameOrigin(CGPoint(x: 0, y: 30000))
                        window.orderBack(nil)
                        for _ in 0..<10 { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
                    }
                    XCTAssertTrue(state.observedSession(for: local).showsChat)
                    let menu = try XCTUnwrap(toolbarButton(L10n.sessionActions))
                    let title = try XCTUnwrap(menu.accessibilityFrame?())
                    XCTAssertGreaterThanOrEqual(title.width, 28)
                    XCTAssertGreaterThanOrEqual(title.height, 28)
                    if stage == "recovered" {
                        XCTAssertNil(host.presentation.notice)
                        XCTAssertNil(toolbarButton(try XCTUnwrap(previousLabel)))
                    } else {
                        let notice = try XCTUnwrap(host.presentation.notice)
                        let label = notice.label(engine: try XCTUnwrap(engines.displayName(of: key)))
                        previousLabel = label
                        let avatar = try XCTUnwrap(toolbarButton(label))
                        let frame = try XCTUnwrap(avatar.accessibilityFrame?())
                        XCTAssertGreaterThanOrEqual(frame.width, 28)
                        XCTAssertGreaterThanOrEqual(frame.height, 28)
                        XCTAssertLessThanOrEqual(frame.maxX, title.minX)
                        if let project = toolbarButton(L10n.projectActions) {
                            XCTAssertLessThanOrEqual(frame.maxX, try XCTUnwrap(project.accessibilityFrame?()).minX)
                        }
                    }
                    if open {
                        let notice = try XCTUnwrap(host.presentation.notice)
                        let label = try XCTUnwrap(previousLabel)
                        let target = header ? AccessibilityProbe.rowButton(named: label, in: try XCTUnwrap(window.contentView))
                            : toolbarButton(label)
                        let button = try XCTUnwrap(target)
                        let location = window.convertFromScreen(try XCTUnwrap(button.accessibilityFrame?()))
                        // Outside all displays AppKit constrains the popover to x = 0.
                        // Centre the title target over it without moving either view.
                        window.setFrameOrigin(CGPoint(x: min(0, 178 - location.midX), y: window.frame.minY))
                        XCTAssertTrue(button.accessibilityPerformPress?() ?? false)
                        for _ in 0..<12 { RunLoop.main.run(until: Date().addingTimeInterval(0.05)) }
                        let panel = try XCTUnwrap(NSApp.windows.first {
                            $0.isVisible && String(describing: type(of: $0)).contains("Popover")
                        })
                        defer { panel.performClose(nil) }
                        panel.appearance = window.appearance
                        let content = try XCTUnwrap(panel.contentView)
                        XCTAssertTrue(AccessibilityProbe.contains(text: notice.title, in: content))
                        XCTAssertTrue(AccessibilityProbe.contains(text: notice.advice, in: content))
                        for action in notice.actions {
                            let control = try XCTUnwrap(AccessibilityProbe.element(named: action.title, in: content))
                            XCTAssertTrue(control.isAccessibilityEnabled?() ?? false)
                        }
                        guard let image else { return }
                        let popover = try XCTUnwrap(ViewCaptureTests.composited(panel, position: false))
                        let rect = window.convertFromScreen(panel.frame)
                        XCTAssertTrue(rect.minX <= location.midX && rect.maxX >= location.midX)
                        XCTAssertEqual(rect.maxY, location.minY, accuracy: 2)
                        let context = try XCTUnwrap(NSGraphicsContext(bitmapImageRep: image))
                        NSGraphicsContext.saveGraphicsState()
                        NSGraphicsContext.current = context
                        popover.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1,
                                     respectFlipped: false, hints: nil)
                        NSGraphicsContext.restoreGraphicsState()
                    }
                    guard let image, let folder else { return }
                    let data = try XCTUnwrap(image.representation(using: .png, properties: [:]))
                    try data.write(to: folder.appendingPathComponent("mac-\(name)-\(stage)-\(theme).png"))
                }
                let transport = try XCTUnwrap(fakes[key])
                transport.silent = true
                transport.current?.closeByPeer(code: 1001)
                try await waitUntil(5, "handshake held before welcome") {
                    host.presentation.liveState.isAttempting && !host.isConnected
                        && transport.current?.wasOpened == true
                }
                let returning = host.presentation
                var projection = EnginePresentation()
                projection.receive(.connecting)
                host.restorePresentation(projection)
                try take("first")
                host.restorePresentation(returning)
                try take("returning")
                transport.silent = false
                try await loseConnection(key)
                try take("failed")
                try take("open", open: true)
                try take("list", open: true, header: true)
                try await recover(key)
                try take("recovered")
            }
        }
    }
}

extension MacEnginesTests {
    /// The Shell tab of another engine's session in the whole window: a stopped session offers to
    /// start, a running one shows a shell of its engine that leaving the tab, coming back and a lost
    /// connection keep, and its `exit` or «Close terminal» lead back to the agent.
    func testTheShellTabOfARemoteSession() async throws {
        try TestHostIsolation.require()
        let folder = ProcessInfo.processInfo.environment["KOECODE_CAPTURE_DIR"].map { URL(fileURLWithPath: $0, isDirectory: true) }
        if let folder { try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true) }
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        RendererAwareTerminalView.drawsWithMetal = false
        defer {
            restore()
            AccessibilityProbe.setAssistiveAppAttached(false)
            RendererAwareTerminalView.drawsWithMetal = true
        }
        let rig = try AppWindowRig()
        state = rig.services.appState
        let project = KoeWire.Project(id: EngineID.wireForm(UUID()), rev: 1, name: "Recetas", color: "blue",
                                      icon: "folder.fill", mainSessionID: EngineID.wireForm(homeSession))
        let home = Self.fake(session: homeSession, name: "Lista compartida", projects: [project])
        let answer = try XCTUnwrap(home.rpcResponder)
        home.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.TerminalSubscribe.name else { return answer(rpc) }
            return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                buffer: Data("casa:~/recetas$ ls\r\nREADME.md  fotos  recetas.json\r\ncasa:~/recetas$ ".utf8), cols: 80, rows: 24))
        }
        fakes[homeId] = home
        try await startBoth(handshake: .seconds(30))
        rig.services.macEngines = engines
        rig.services.engineService.showForCaptures(.connected(.init(
            mode: .agent, engineVersion: "demo", engineProtocol: .current, engineID: "demo", bootID: nil)))
        let session = alias(homeSession, homeId)
        let selection = RemoteSelection(engine: homeId, session: session)
        let wire = EngineID.wireForm(homeSession)
        engines.openSession(session, engine: homeId)
        engines.connections.focus(cloudId)
        let shells = { self.sent(self.homeId, RPCMethods.TerminalSubscribe.self, \.slot).filter { $0 == "shell" }.count }
        func unsubscribed() -> Int {
            sent(homeId, RPCMethods.TerminalUnsubscribe.self, \.slot).filter { $0 == "shell" }.count
        }
        let host = try connection(homeId)
        var phase: EngineTerminalPhase? { host.terminals.phase(sessionId: session, slot: .shell) }
        let window = AppWindowRig.layOutWindow(rig.window(), size: CGSize(width: 1180, height: 700), appearance: .aqua)
        addTeardownBlock { @MainActor in
            withExtendedLifetime(rig) { window.orderOut(nil); window.contentViewController = nil }
        }
        let content = try XCTUnwrap(window.contentView)
        func take(_ name: String) throws {
            guard let folder else { return }
            for (appearance, theme) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
                window.appearance = NSAppearance(named: appearance)
                let image = try XCTUnwrap(ViewCaptureTests.composited(window, above: true))
                let data = try XCTUnwrap(image.representation(using: .png, properties: [:]))
                try data.write(to: folder.appendingPathComponent("mac-remote-shell-\(name)-\(theme).png"))
            }
        }

        // Stopped: nothing is asked of the engine until its button starts the session.
        engines.shownRemoteTab = .shell
        try await waitUntil(5, "the start button") { AccessibilityProbe.element(named: L10n.sessionStart, in: content) != nil }
        XCTAssertEqual(shells(), 0)
        try take("stopped")
        let start = try XCTUnwrap(AccessibilityProbe.element(named: L10n.sessionStart, in: content))
        XCTAssertTrue(start.accessibilityPerformPress?() ?? false)
        try await waitUntil(5, "session.start") { self.sent(self.homeId, RPCMethods.SessionStart.self, \.sessionID) == [wire] }

        // It shows while the session starts, and goes on as it runs.
        home.current?.deliver(Frame(SessionPatch(sessionID: wire, rev: 2, changes: SessionChanges(status: .starting)), seq: 1))
        try await waitUntil(5, "the shell") { phase == .subscribed }
        home.current?.deliver(Frame(SessionPatch(sessionID: wire, rev: 3, changes: SessionChanges(status: .running)), seq: 2))
        try await waitUntil(5, "running") { host.sessionMirror.sessions[wire]?.status == .running }
        XCTAssertEqual(shells(), 1)
        XCTAssertEqual(SessionIslandActions(remote: selection, engines: engines, appState: state).island.actions, [.closeTerminal])
        try await waitUntil(5, "the shell painted") { host.terminalStreams.getBuffer(sessionId: session, slot: .shell) != nil }
        try take("running")

        // Another tab lets the subscription go, and coming back takes it again.
        engines.shownRemoteTab = .context
        try await waitUntil(5, "let go") { phase == nil && unsubscribed() == 1 }
        engines.shownRemoteTab = .shell
        try await waitUntil(5, "back") { phase == .subscribed && shells() == 2 }

        // A lost connection leaves the tab where it was, and it follows again by itself.
        try await loseConnection(homeId)
        XCTAssertEqual(engines.shownRemoteTab, .shell)
        try await recover(homeId)
        try await waitUntil(5, "followed again") { phase == .subscribed && shells() == 3 }

        // The user's `exit`.
        home.current?.deliver(Frame(TerminalClosed(sessionID: wire, slot: "shell", reason: .exited)))
        try await waitUntil(5, "the agent") { self.engines.shownRemoteTab == .agent }

        engines.shownRemoteTab = .shell
        try await waitUntil(5, "a new shell") { phase == .subscribed && shells() == 4 }
        SessionIslandActions(remote: selection, engines: engines, appState: state).onCloseTerminal()
        try await waitUntil(5, "terminal.close") { self.sent(self.homeId, RPCMethods.TerminalClose.self, \.slot) == ["shell"] }
        XCTAssertEqual(engines.shownRemoteTab, .agent)
        XCTAssertEqual(SessionIslandActions(remote: selection, engines: engines, appState: state).island.actions, [.view, .clear])
    }
}

extension MacEnginesTests {
    func testRevokedHeaderOpensItsEnginePageAndRepairSheet() async throws {
        try TestHostIsolation.require()
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { restore(); AccessibilityProbe.setAssistiveAppAttached(false) }
        let rig = try AppWindowRig()
        state = rig.services.appState
        try await startBoth()
        rig.services.macEngines = engines
        engines.connections.focus(cloudId)
        fakes[homeId]?.current?.deliver(Frame(Close(code: .revoked, message: "revoked")))
        let home = try connection(homeId)
        try await waitUntil(5, "revoked") { home.status == .revoked }
        let label = try XCTUnwrap(home.presentation.notice).label(engine: try XCTUnwrap(engines.displayName(of: homeId)))
        let navigation = AppNavigationModel(layout: .wide)
        let window = AppWindowRig.layOutWindow(rig.window(navigation: navigation),
                                               size: CGSize(width: 1180, height: 760), appearance: .darkAqua)
        window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
        window.orderBack(nil)
        defer { window.orderOut(nil); window.contentViewController = nil }
        func choose(_ action: String) async throws {
            let sidebar = try XCTUnwrap(window.contentView)
            let header = try XCTUnwrap(AccessibilityProbe.rowButton(named: label, in: sidebar))
            XCTAssertTrue(header.accessibilityPerformPress?() ?? false)
            try await Task.sleep(for: .milliseconds(500))
            let content = try XCTUnwrap(NSApp.windows.first {
                $0.isVisible && String(describing: type(of: $0)).contains("Popover")
            }?.contentView)
            let button = try XCTUnwrap(AccessibilityProbe.element(named: action, in: content))
            XCTAssertTrue(button.accessibilityPerformPress?() ?? false)
            try await Task.sleep(for: .milliseconds(500))
        }
        try await choose(L10n.engineDetails)
        XCTAssertEqual(navigation.stack.enginePage, homeId)
        let page = try XCTUnwrap(window.contentView)
        XCTAssertTrue(AccessibilityProbe.contains(text: L10n.enginePageLastConnected, in: page))
        XCTAssertNotNil(AccessibilityProbe.element(named: L10n.engineCardUnlink, in: page))
        XCTAssertFalse(AccessibilityProbe.contains(text: L10n.enginePageAddressesFooter, in: page))
        XCTAssertNotNil(AccessibilityProbe.element(named: L10n.engineCardPair, in: page))
        XCTAssertNotNil(home.presentation.lastRoute())
        navigation.stack.back()
        try await Task.sleep(for: .milliseconds(600))
        try await choose(L10n.hostRepairAction)
        let sheet = try XCTUnwrap(window.attachedSheet)
        defer { window.endSheet(sheet) }
        let content = try XCTUnwrap(sheet.contentView)
        XCTAssertTrue(AccessibilityProbe.contains(text: L10n.engineCardPair, in: content))
        XCTAssertNotNil(AccessibilityProbe.element(named: L10n.editPaste, in: content))
    }
}

extension MacEnginesTests {
    func testSettingsWindows() async throws {
        try TestHostIsolation.require()
        let folder = ProcessInfo.processInfo.environment["KOECODE_CAPTURE_DIR"].map {
            URL(fileURLWithPath: $0, isDirectory: true)
        }
        if let folder { try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true) }
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { restore(); AccessibilityProbe.setAssistiveAppAttached(false) }
        let rig = try AppWindowRig()
        state = rig.services.appState
        try await startBoth()
        rig.services.macEngines = engines
        engines.connections.focus(cloudId)
        let home = try connection(homeId)
        let service = rig.services.engineService
        service.showForCaptures(.connected(.init(
            mode: .agent, engineVersion: "demo", engineProtocol: .current, engineID: "demo", bootID: nil)))
        let settings = service.settings
        let client = EngineClient(configuration: FakeEngine().configuration())
        settings.connected(client, generation: 1, id: "demo")
        settings.confirm(RemoteStatus(enabled: false, state: .off, forwardNodeKey: "",
                                      relay: .init(kind: .none)), generation: 1)
        settings.confirm(LocalNetworkStatus(enabled: true, tcp: .init(state: .listening),
            addresses: [.init(kind: .shortName, host: "studio", port: 8765)]), generation: 1)
        for (appearance, theme) in [(NSAppearance.Name.aqua, "light"), (.darkAqua, "dark")] {
            func capture(_ window: NSWindow, _ page: String) throws {
                guard let folder else { return }
                let image = try XCTUnwrap(ViewCaptureTests.composited(window, position: false))
                let data = try XCTUnwrap(image.representation(using: .png, properties: [:]))
                try data.write(to: folder.appendingPathComponent("mac-\(page)-\(theme).png"))
            }
            let navigation = AppNavigationModel(layout: .wide)
            navigation.stack.open()
            navigation.stack.section(.engines)
            navigation.stack.push(.engine(homeId))
            let window = AppWindowRig.layOutWindow(rig.window(navigation: navigation),
                                                   size: CGSize(width: 1180, height: 760), appearance: appearance)
            window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
            window.orderBack(nil)
            defer { window.orderOut(nil); window.contentViewController = nil }
            let page = try XCTUnwrap(window.contentView)
            try await Task.sleep(for: .milliseconds(500))
            XCTAssertNotNil(AccessibilityProbe.element(named: L10n.engineCardUnlink, in: page))
            try capture(window, "detail")
            try await loseConnection(homeId)
            try await Task.sleep(for: .milliseconds(500))
            XCTAssertNotNil(home.presentation.lastRoute())
            try capture(window, "offline")
            try await recover(homeId)
            navigation.stack.back()
            navigation.stack.push(.engine(MacEngines.localKey))
            try await Task.sleep(for: .milliseconds(500))
            try capture(window, "computer")
            XCTAssertTrue(AccessibilityProbe.contains(text: L10n.engineCardNear, in: page))
            XCTAssertTrue(AccessibilityProbe.contains(text: L10n.remoteAccess, in: page))
        }
    }
}

extension MacEnginesTests {
    /// The row of a project wears the bell while the row of one of its sessions does, on this
    /// engine and on a remote one, so a project not entered says that it needs the person.
    func testAProjectRowHasTheBellOfItsSessions() async throws {
        try TestHostIsolation.require()
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { restore(); AccessibilityProbe.setAssistiveAppAttached(false) }
        UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: "sessionListFilter")
        let rig = try AppWindowRig()
        state = rig.services.appState
        let backups = KoeWire.Project(id: EngineID.wireForm(UUID()), rev: 1, name: "Copias", color: "teal",
                                      icon: "folder.fill", mainSessionID: EngineID.wireForm(homeSession))
        fakes[homeId] = Self.fake(session: homeSession, name: "Copias", projects: [backups])
        try await startBoth()
        rig.services.macEngines = engines
        rig.services.engineService.showForCaptures(.connected(.init(
            mode: .agent, engineVersion: "demo", engineProtocol: .current, engineID: "demo", bootID: nil)))
        let window = AppWindowRig.layOutWindow(rig.sidebar(), size: CGSize(width: 300, height: 900), appearance: .aqua)
        defer { window.orderOut(nil); window.contentViewController = nil }
        window.setFrameOrigin(CGPoint(x: 0, y: 30000))
        window.orderBack(nil)

        func hasBell(_ project: String) -> Bool? {
            AccessibilityProbe.rows(in: window.contentView).first { AccessibilityProbe.contains(text: project, in: $0) }
                .map { AccessibilityProbe.contains(text: L10n.sessionFinishedWhileAway, in: $0) }
        }
        // A session of the local project that is not its main one, and the remote project's, stopped.
        let rows = [(DemoText.Names.recipes, DemoContent.Ids.recipesApi), ("Copias", alias(homeSession, homeId))]
        try await waitUntil(5, "both projects without the bell") { rows.allSatisfy { hasBell($0.0) == false } }
        for (project, session) in rows {
            state.updateSession(session) { $0.agentFinishedWhileAway = true }
            try await waitUntil(5, "\(project) with the bell") { hasBell(project) == true }
            state.updateSession(session) { $0.agentFinishedWhileAway = false }
            try await waitUntil(5, "\(project) without the bell again") { hasBell(project) == false }
        }
    }

    /// A folded card has the bell of the sessions it hides, never one that no row has once
    /// unfolded: a question of Koe's that names a session is in «Lo que te espera» alone.
    func testAFoldedCardHasTheBellOfItsRows() async throws {
        try TestHostIsolation.require()
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        let board = UUID()
        defer {
            restore()
            AccessibilityProbe.setAssistiveAppAttached(false)
            EngineWaitingBoard.shared.forget(board)
            UserDefaults.standard.removeObject(forKey: FoldedEngines.defaultsKey)
        }
        UserDefaults.standard.set(SharedSessionListFilter.projects.rawValue, forKey: "sessionListFilter")
        let rig = try AppWindowRig()
        state = rig.services.appState
        try await startBoth()
        engines.localEngineName = { "Portátil" }
        rig.services.macEngines = engines
        rig.services.engineService.showForCaptures(.connected(.init(
            mode: .agent, engineVersion: "demo", engineProtocol: .current, engineID: "demo", bootID: nil)))
        let window = AppWindowRig.layOutWindow(rig.sidebar(), size: CGSize(width: 300, height: 900), appearance: .aqua)
        defer { window.orderOut(nil); window.contentViewController = nil }
        window.setFrameOrigin(CGPoint(x: 0, y: 30000))
        window.orderBack(nil)

        let session = DemoContent.Ids.recipesApi
        func row(_ name: String) -> NSTableRowView? {
            AccessibilityProbe.rows(in: window.contentView).first { AccessibilityProbe.contains(text: name, in: $0) }
        }
        func hasBell(_ name: String) -> Bool? {
            row(name).map { row in
                [L10n.attentionWaiting, L10n.sessionFinishedWhileAway].contains { AccessibilityProbe.contains(text: $0, in: row) }
            }
        }
        func waits(for reason: AlertReason?) {
            let alerts: [KoeWire.Alert] = reason.map { reason -> [KoeWire.Alert] in
                var alert = testAlert(id: reason.rawValue, reason: reason, family: reason == .escalation ? .escalation : .needsYou)
                alert.sessionID = EngineID.wire(session)
                if reason == .escalation { alert.decisionID = EngineID.wire(UUID()) }
                return [alert]
            } ?? []
            EngineWaitingBoard.shared.received(EngineWaitingList(alerts: alerts, engineID: "demo", engineName: "Portátil"),
                                               from: board, answer: { _ in })
        }
        /// Every step says its own failure, and the next ones go on.
        func expect(_ what: String, _ condition: @MainActor () -> Bool) async {
            do { try await waitUntil(5, what, condition) } catch { XCTFail("\(error)") }
        }
        let project = DemoText.Names.recipes
        for (reason, finished, bell) in [(AlertReason.escalation, false, false), (.permission, false, true), (.question, false, true),
                                         (nil, false, false), (.blocked, false, true), (.escalation, true, true)] {
            waits(for: reason)
            state.updateSession(session) { $0.agentFinishedWhileAway = finished }
            let what = "\(reason?.rawValue ?? "nothing"), finished: \(finished)"
            UserDefaults.standard.set("", forKey: FoldedEngines.defaultsKey)
            await expect("\(what): the project's row, bell \(bell)") { hasBell(project) == bell }
            await expect("\(what): no bell on the unfolded card") { hasBell("Portátil") == false }
            UserDefaults.standard.set(MacEngines.localKey.uuidString, forKey: FoldedEngines.defaultsKey)
            await expect("\(what): the folded card, bell \(bell)") { row(project) == nil && hasBell("Portátil") == bell }
        }
    }

    /// In «Activas» two projects are as close as two sessions of one of them, with this engine
    /// alone and with several.
    func testActiveProjectsAreAsCloseAsTheirSessions() async throws {
        try TestHostIsolation.require()
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { restore(); AccessibilityProbe.setAssistiveAppAttached(false) }
        UserDefaults.standard.set(SharedSessionListFilter.active.rawValue, forKey: "sessionListFilter")
        let rig = try AppWindowRig()
        state = rig.services.appState
        rig.services.openPanels.sidebar.running = Set(rig.services.openPanels.sidebar.sessions.filter(\.isRunning).map(\.id))
        rig.services.engineService.showForCaptures(.connected(.init(
            mode: .agent, engineVersion: "demo", engineProtocol: .current, engineID: "demo", bootID: nil)))
        try await startBoth()
        for several in [false, true] {
            if several { rig.services.macEngines = engines }
            let window = AppWindowRig.layOutWindow(rig.sidebar(), size: CGSize(width: 300, height: 900), appearance: .aqua)
            defer { window.orderOut(nil); window.contentViewController = nil }
            window.setFrameOrigin(CGPoint(x: 0, y: 30000))
            window.orderBack(nil)
            // The recipes project's two sessions, then the main session of each of the next two.
            let names = [DemoText.Names.recipes, DemoText.Names.recipesApi, DemoText.Names.shop, DemoText.Names.travel]
            func listed() -> ArraySlice<NSTableRowView>? {
                let rows = AccessibilityProbe.rows(in: window.contentView)
                return rows.firstIndex { AccessibilityProbe.contains(text: names[0], in: $0) }.map { rows[$0...].prefix(names.count) }
            }
            try await waitUntil(5, "the four sessions in four rows on end, several engines: \(several)") {
                guard let rows = listed(), rows.count == names.count else { return false }
                return zip(rows, names).allSatisfy { AccessibilityProbe.contains(text: $1, in: $0) }
            }
            let tops = try XCTUnwrap(listed()).map(\.frame.minY)
            let steps = zip(tops.dropFirst(), tops).map { $0 - $1 }
            for step in steps.dropFirst() {
                XCTAssertEqual(step, steps[0], accuracy: 1, "several engines: \(several), \(steps)")
            }
        }
    }

    /// A click anywhere on an engine's card folds its projects, but on the symbol and name of one
    /// not connected, which open its panel; the arrow stays the only button that folds.
    func testAClickAnywhereOnAnEngineCardFoldsIt() async throws {
        try TestHostIsolation.require()
        let restore = AppWindowRig.cleanStore()
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer {
            restore()
            UserDefaults.standard.removeObject(forKey: "sidebarFoldedEngines")
            AccessibilityProbe.setAssistiveAppAttached(false)
        }
        let rig = try AppWindowRig()
        state = rig.services.appState
        try await startBoth()
        rig.services.macEngines = engines
        let window = AppWindowRig.layOutWindow(rig.window(navigation: AppNavigationModel(layout: .wide)),
                                               size: CGSize(width: 1180, height: 900), appearance: .aqua)
        defer { window.orderOut(nil); window.contentViewController = nil }
        window.setFrameOrigin(CGPoint(x: 0, y: 30000))
        window.orderBack(nil)

        let name = try XCTUnwrap(engines.displayName(of: homeId))
        let labels = [false: L10n.engineGroupFold(name: name), true: L10n.engineGroupUnfold(name: name)]
        func card() -> NSTableRowView? {
            AccessibilityProbe.rows(in: window.contentView).first { row in
                labels.values.contains { AccessibilityProbe.element(named: $0, in: row) != nil }
            }
        }
        func isFolded() -> Bool? {
            card().map { AccessibilityProbe.element(named: labels[true]!, in: $0) != nil }
        }
        /// Clicks the card at `x` from the window's leading edge, as the pointer does.
        func click(_ x: CGFloat) async throws {
            // The list settles, a fold's animation included, before the pointer comes.
            try await Task.sleep(for: .milliseconds(500))
            let row = try XCTUnwrap(card())
            let point = CGPoint(x: x, y: row.convert(row.bounds, to: nil).midY)
            for type in [NSEvent.EventType.leftMouseDown, .leftMouseUp] {
                window.sendEvent(try XCTUnwrap(NSEvent.mouseEvent(
                    with: type, location: point, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                    windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1,
                    pressure: type == .leftMouseDown ? 1 : 0)))
            }
        }
        func popover() -> NSWindow? {
            NSApp.windows.first { $0.isVisible && String(describing: type(of: $0)).contains("Popover") }
        }
        try await waitUntil(5, "the card unfolded") { isFolded() == false }
        XCTAssertTrue(AccessibilityProbe.contains(text: L10n.connected, in: try XCTUnwrap(card())), "its state is read")
        XCTAssertNil(AccessibilityProbe.element(named: name, in: try XCTUnwrap(card())), "one button")
        let button = try XCTUnwrap(AccessibilityProbe.element(named: labels[false]!, in: try XCTUnwrap(card())))
        let frame = window.convertFromScreen(try XCTUnwrap(button.accessibilityFrame?()))
        let end = frame.maxX - 6 - ProjectRowLayout.inset - SidebarRowEnd.width / 2
        let dot = end - SidebarRowEnd.width / 2 - ProjectRowLayout.spacing - 4
        let symbol = frame.minX + 6 + ProjectRowLayout.inset + ProjectRowLayout.iconSize / 2, middle = dot - 20
        var folded = false
        for (part, x) in [("symbol", symbol), ("name", symbol + 30), ("gap", middle), ("dot", dot), ("arrow", end)] {
            try await click(x)
            folded.toggle()
            try await waitUntil(5, "a click on the \(part) folds or unfolds") { isFolded() == folded }
        }

        try await loseConnection(homeId)
        let notice = try XCTUnwrap(try connection(homeId).presentation.notice).label(engine: name)
        try await waitUntil(5, "the notice") {
            card().flatMap { AccessibilityProbe.element(named: notice, in: $0) } != nil
        }
        for (part, x) in [("gap", middle), ("dot", dot)] {
            try await click(x)
            folded.toggle()
            try await waitUntil(5, "without connection, a click on the \(part)") { isFolded() == folded }
            XCTAssertNil(popover(), part)
        }
        try await click(symbol)
        try await waitUntil(5, "the notice's panel") { popover() != nil }
        XCTAssertEqual(isFolded(), folded, "the notice does not fold")
        popover()?.performClose(nil)
    }
}
