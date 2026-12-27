// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac's window with two real engines: its local one and a remote one paired through
/// `MacEngines`. What the user does on a remote session (open it, a typed turn, a permission,
/// a cancel) reaches the remote engine and never the local one; the remote engine going away
/// dims only its group, and its sessions come back when it does; the remote engine's own
/// activity never moves the session the window shows.
extension IOSClientScenarios {

    /// «lista» asks for a permission, «trabaja» works until the cancel's Escape, anything else
    /// is echoed.
    static let twoEngineScript = SessionAgentScript(turns: [[
        ["prompt_cases": [
            "lista": SessionAgentScript.permission("Bash", command: "ls",
                                                   then: [SessionAgentScript.say("Listado"), SessionAgentScript.stop]),
            "trabaja": [SessionAgentScript.say("trabajando")]
                + SessionAgentScript.workUntilEscape(otherwise: [SessionAgentScript.say("no debería llegar"),
                                                                 SessionAgentScript.stop]),
         ],
         "default": SessionAgentScript.echo] as [String: Any],
    ]])

    @MainActor
    func testMacWindow_twoEngines_actionsReachOnlyTheRemoteAndItsGroupComesBack() async throws {
        // The local engine, with a session of its own; every rpc the Mac's local path would
        // make is observed.
        let local = try await startTCPEngine(try agentEngineOptions(Self.twoEngineScript))
        let localClient = unixClient(local, name: "the Mac's local engine")
        try await connectOrFail(localClient, local)
        let localRPCs = SessionRPCLog()
        await localClient.setRPCObserver(localRPCs.observer)
        let localProject = try await createProject("Local", on: local, with: localClient)
        let localSession = try await createSession("aquí", in: localProject, with: localClient)
        let localSessionId = try XCTUnwrap(EngineID.app(localSession.id))
        localRPCs.reset()

        // The remote engine, with the project's main session, made with it, and two more: the
        // one the user works on and another one.
        let remote = try await startTCPEngine(try agentEngineOptions(Self.twoEngineScript))
        let remoteUser = unixClient(remote, name: "remote user")
        try await connectOrFail(remoteUser, remote)
        let remoteProject = try await createProject("Remoto", on: remote, with: remoteUser)
        let worked = try await createSession("servidor", in: remoteProject, with: remoteUser)
        let other = try await createSession("otra", in: remoteProject, with: remoteUser)
        let remoteMain = try XCTUnwrap(remoteProject.mainSessionID, "the remote project's main session")
        try await waitUntil(20, "both remote sessions running and idle") {
            let list = try await remoteUser.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return [worked.id, other.id].allSatisfy { id in
                list.contains { $0.id == id && $0.status == .running && $0.activity == .idle }
            }
        }

        let appState = AppState()
        appState.activeSessionId = nil
        let (engines, mac, rpcs) = try await connectedMacEngines(remote, appState: appState)
        // The harness listens only on loopback, outside the engine's advertised addresses.
        let loopback = try endpoint(remote)
        XCTAssertTrue(engines.updateAdditional(of: mac.id, host: loopback.host, port: loopback.port))
        // The Mac shows a remote engine's session under its own id (EngineSessionAliases): the
        // remote project's main session, made with it, and the two above, each by its id.
        func appId(_ wire: String) -> UUID? { EngineSessionAliases.shared.local(wire, engine: mac.id) }
        func remoteSessions() -> Set<UUID> { Set([remoteMain, worked.id, other.id].compactMap(appId)) }
        try await waitUntil(10, "the remote sessions in AppState, marked as the engine's") {
            Set(appState.sessions.values.filter { appState.sessionEngines[$0.id] == mac.id }.map(\.id)) == remoteSessions()
        }
        let shown = try XCTUnwrap(appId(worked.id))
        let otherId = try XCTUnwrap(appId(other.id))
        XCTAssertEqual(appState.sessions[shown]?.name, "servidor")
        XCTAssertEqual(appState.sessions[otherId]?.name, "otra")

        var localSource = EngineSidebarSource(key: MacEngines.localKey, isLocal: true, name: "Mac",
                                              state: .connected, projects: [], sessions: [])
        localSource.sessions = [SessionSnapshot(id: localSessionId)]
        func groups() -> MacSidebarGroups { engines.sidebarGroups(local: localSource) }
        let localGroupBefore = try XCTUnwrap(groups().group(MacEngines.localKey))
        XCTAssertTrue(groups().showsHeaders, "two engines: one header each")
        let remoteGroupBefore = try XCTUnwrap(groups().group(mac.id)?.sessionIds)
        XCTAssertEqual(Set(remoteGroupBefore), remoteSessions(), "the remote group has the engine's sessions")
        XCTAssertEqual(remoteGroupBefore.count, remoteSessions().count, "each once")

        // What MacOSServices does: the remote route first, the local engine only when it is
        // not a remote engine's session.
        func act(_ remoteAction: () -> Bool, local localAction: () async throws -> Void) async throws {
            if !remoteAction() { try await localAction() }
        }

        // Open the remote session.
        engines.openSession(shown, engine: mac.id)
        XCTAssertEqual(engines.shownRemoteSession, RemoteSelection(engine: mac.id, session: shown))
        guard case .remote = engines.route(ofSession: shown) else { return XCTFail("a remote session routes to its engine") }
        guard case .local = engines.route(ofSession: localSessionId) else { return XCTFail("an unmarked one stays local") }

        // A typed turn.
        try await act({ engines.sendPrompt("hola", to: shown, isVoice: false) }) {
            _ = try await localClient.call(RPCMethods.SessionSend.self, .init(
                sessionID: localSession.id, messageID: UUID().uuidString.lowercased(), text: "hola", voice: nil),
                timeout: .seconds(5))
        }
        let prompt = try await rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 1, from: "the Mac")[0]
        XCTAssertEqual(prompt.params["session_id"], .string(worked.id))
        // The engine's fake agent logs each prompt it gets as «prompt <n>».
        func prompts(_ engine: EngineHarness) -> Int {
            engine.fakeClaudeLog().components(separatedBy: "\n").filter { $0.contains(" prompt ") }.count
        }
        try await waitUntil(20, "the remote agent got the turn") { prompts(remote) == 1 }

        // A permission, allowed from the Mac.
        _ = engines.sendPrompt("lista", to: shown, isVoice: false)
        // On the Mac itself: it answers the request it shows, which reaches each client on its own.
        try await waitUntil(20, "the permission pending on the Mac") {
            appState.sessions[shown]?.pendingPermissionRequestId != nil
        }
        try await act({ engines.respondPermission(sessionId: shown, granted: true, always: false) }) {
            XCTFail("a remote session's permission fell to the local engine")
        }
        let answer = try await rpcs.waitForRPCs(RPCMethods.PermissionAnswer.name, count: 1, from: "the Mac")[0]
        XCTAssertEqual(answer.params["session_id"], .string(worked.id))
        XCTAssertEqual(answer.params["decision"], .string("allow"))
        try await waitUntil(20, "the turn ends after the permission") {
            let session = try await remoteUser.engineSession(worked.id)
            return session?.pendingPermission == nil && session?.activity == .idle
        }

        // A cancel of a working turn.
        _ = engines.sendPrompt("trabaja", to: shown, isVoice: false)
        try await waitUntil(20, "the remote turn is working") {
            let session = try await remoteUser.engineSession(worked.id)
            return prompts(remote) == 3 && session?.activity != .idle
        }
        try await act({ engines.cancel(sessionId: shown) }) {
            XCTFail("a remote session's cancel fell to the local engine")
        }
        let cancel = try await rpcs.waitForRPCs(RPCMethods.SessionCancel.name, count: 1, from: "the Mac")[0]
        XCTAssertEqual(cancel.params["session_id"], .string(worked.id))
        try await waitUntil(10, "the remote agent's turn interrupted by the Escape") { remote.fakeClaudeLog().contains("turn interrupted") }

        // Nothing of it reached the local engine.
        XCTAssertTrue(localRPCs.all.isEmpty, "the local engine got \(localRPCs.all.map(\.method))")
        XCTAssertEqual(prompts(local), 0, "the local agent got no prompt")
        let localChat = try await localClient.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            .sessions.first { $0.id == localSession.id }
        XCTAssertEqual(localChat?.activity, .idle, "the local session never worked")
        localRPCs.reset()

        // The remote engine's own activity on another session never moves the window.
        let selected = appState.activeSessionId
        _ = try await remoteUser.call(RPCMethods.SessionSend.self, .init(
            sessionID: other.id, messageID: UUID().uuidString.lowercased(), text: "eco", voice: nil),
            timeout: .seconds(5))
        try await waitUntil(20, "the other remote session's turn") {
            try await remoteUser.engineSession(other.id)?.activity == .idle
        }
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(engines.shownRemoteSession, RemoteSelection(engine: mac.id, session: shown))
        XCTAssertEqual(appState.activeSessionId, selected)
        await remoteUser.disconnect()

        // The remote engine goes away: only its group is dimmed, within 10 s.
        _ = try remote.stop()
        let stopped = Date()
        try await waitUntil(10, "the remote group offline") { groups().group(mac.id)?.isEnabled == false }
        XCTAssertLessThan(Date().timeIntervalSince(stopped), 10)
        let localGroupOffline = try XCTUnwrap(groups().group(MacEngines.localKey))
        XCTAssertTrue(localGroupOffline.isEnabled)
        XCTAssertEqual(localGroupOffline.sessionIds, localGroupBefore.sessionIds, "the local group does not change")
        XCTAssertEqual(groups().group(mac.id)?.sessionIds, remoteGroupBefore, "dimmed, not gone")
        guard case .local = engines.route(ofSession: localSessionId) else { return XCTFail("local stays local") }
        // Ownership survives the drop. Only the prompt feed accepts new work.
        XCTAssertEqual(appState.sessionEngines[shown], mac.id)
        XCTAssertEqual(appState.activeSessionId, selected)
        XCTAssertFalse(groups().group(ofSession: shown)?.isEnabled == true, "the offline engine's row is disabled")
        if case .remote = engines.route(ofSession: shown) { XCTFail("nothing goes to an offline engine") }
        XCTAssertTrue(localRPCs.all.isEmpty)

        // Back: its sessions are usable again within 10 s of it being connected.
        try remote.start(reusingPort: true)
        try await ensureTCPListening(remote)
        engines.retry(mac.id)
        try await waitUntil(30, "the remote engine connected again") { engines.state(of: mac.id) == .connected }
        let connected = Date()
        try await waitUntil(10, "its sessions available again") {
            guard let group = groups().group(mac.id), group.isEnabled, group.sessionIds == remoteGroupBefore else {
                return false
            }
            if case .remote = engines.route(ofSession: shown) { return true }
            return false
        }
        XCTAssertLessThan(Date().timeIntervalSince(connected), 10)
        engines.dropStaleSelection(in: groups())
        XCTAssertEqual(engines.shownRemoteSession, RemoteSelection(engine: mac.id, session: shown),
                       "the user's pick stays")
        XCTAssertEqual(groups().group(MacEngines.localKey)?.sessionIds, localGroupBefore.sessionIds)
        XCTAssertTrue(localRPCs.all.isEmpty)
        await localClient.disconnect()
    }
}
