// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// «Lo que te espera» and Koe's footprint against a real engine: the list is the engine's
// `waiting.list` and its `waiting.changed`, and the fox is the engine's `koe_footprint`.

@MainActor
extension EngineScenarios {
    /// One script for every session of the engine, Koe's included, told apart by the prompt:
    /// `Escala` posts an escalation (Koe's turn), `Permiso` asks for a permission, `Duda` asks a
    /// question (so does a message with `Pregúntame`), `Escribe` and `Delega` send a message to the
    /// sessions «agente» and «huella» (Koe's turns). Koe holds a
    /// session's question it is handed (`asks a question`), so its route stays Koe's.
    static func waitingScript(mcpOut: URL) -> SessionAgentScript {
        func mcp(_ name: String, _ arguments: [String: Any]) -> [String: Any] {
            ["mcp": ["out": mcpOut.path, "calls": [["name": name, "arguments": arguments]]]]
        }
        let cases: [String: Any] = [
            "Escala": [mcp("post_decision", [
                "title": "¿MQTT o HTTP?", "context": "La telemetría necesita un transporte.",
                "options": ["MQTT", "HTTP"], "recommendation": 0,
            ])],
            "Permiso": SessionAgentScript.permission("Bash", command: "ls", then: [SessionAgentScript.say("Listado")]),
            "Duda": [["tool": ["name": "AskUserQuestion", "question": true, "input": ["questions": [[
                "question": "¿Seguimos?", "header": "Seguir", "multiSelect": false,
                "options": [["label": "Sí"], ["label": "No"]],
            ]]], "after": [SessionAgentScript.say("Elegiste {{answer}}")]] as [String: Any]]],
            "Escribe": [mcp("send_message", ["to": "agente", "message": "Revisa los tests, por favor"])],
            "Delega": [mcp("send_message", ["to": "huella", "message": "Pregúntame si seguimos"])],
        ]
        let choose: [String: Any] = [
            "prompt_contains": [["when": ["asks a question"], "steps": [["sleep_ms": 60_000]]],
                                ["when": ["Pregúntame"], "steps": cases["Duda"] ?? []]],
            "prompt_cases": cases,
            "default": [],
        ]
        return SessionAgentScript(raw: ["turns": [[choose, SessionAgentScript.say("Hecho: {{prompt}}"),
                                                   SessionAgentScript.stop]]])
    }

    /// A client like the app's Koe side, connected.
    private func koeClient(on harness: EngineHarness) async throws -> EngineClient {
        let client = sessionClient(on: harness, name: "koe")
        let state = await client.connect()
        guard state.isConnected else { throw TimedOut(what: "the koe client connected: \(state)") }
        return client
    }

    /// Koe on the engine, running and idle.
    private func ensureKoe(on client: EngineClient) async throws -> String {
        let koe = try await client.call(RPCMethods.KoeEnsure.self, .init(), timeout: .seconds(20)).session
        try await waitForIdle(koe.id, on: client, what: "Koe")
        return koe.id
    }

    private func waitForIdle(_ id: String, on client: EngineClient, what: String, within seconds: Double = 20) async throws {
        try await waitUntil(seconds, "\(what) running and idle") {
            guard let session = try await client.engineSession(id) else { return false }
            return session.status == .running && session.activity == .idle
        }
    }

    private func send(_ text: String, to id: String, on client: EngineClient) async throws {
        _ = try await client.call(RPCMethods.SessionSend.self,
                                  .init(sessionID: id, messageID: UUID().uuidString.lowercased(), text: text),
                                  timeout: .seconds(10))
    }

    // MARK: «Lo que te espera»

    /// A question in a session without Koe's footprint, a permission and an escalation of Koe's
    /// are three items, newest first; a question of a session Koe looks after is Koe's, not the
    /// user's. Each answer takes its item out through `waiting.changed`, with no second
    /// `waiting.list`.
    func testWaitingListIsTheEnginesAndFollowsItsChanges() async throws {
        let scratch = try engineScratchFolder()
        let mcpOut = scratch.appendingPathComponent("mcp.jsonl")
        let rig = try await sessionRig(script: Self.waitingScript(mcpOut: mcpOut))
        let other = rig.other
        let koeSide = try await koeClient(on: rig.harness)
        let koeID = try await ensureKoe(on: koeSide)

        // Two more sessions of the project: one for the permission, one Koe looks after.
        var ids: [String: String] = ["pregunta": rig.engineId]
        for name in ["permiso", "huella"] {
            let session = try await other.call(RPCMethods.SessionCreate.self,
                                               .init(projectID: EngineID.wire(rig.project.id), name: name),
                                               timeout: .seconds(10)).session
            try await waitForIdle(session.id, on: other, what: name)
            ids[name] = session.id
        }
        let footprinted = try XCTUnwrap(ids["huella"])
        _ = try await koeSide.call(RPCMethods.SessionSetKoeFootprint.self, .init(sessionID: footprinted, koe: true),
                                   timeout: .seconds(10))
        try await waitForIdle(koeID, on: koeSide, what: "Koe after its notice")

        // The app's list: a client, its feed and a board of its own.
        let alerts = sessionClient(on: rig.harness, name: "alerts")
        let alertRPCs = SessionRPCLog()
        await alerts.setRPCObserver(alertRPCs.observer)
        let connected = await alerts.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
        let board = EngineWaitingBoard()
        let feed = EngineWaitingFeed(engine: { alerts }, board: board)
        addTeardownBlock { @MainActor in feed.stop() }
        try await waitUntil(10, "the board serves the engine's list") { board.isAvailable }
        XCTAssertEqual(board.count, 0)

        // One at a time, so each is newer than the one before.
        try await send("Escala", to: koeID, on: koeSide)
        do {
            try await waitUntil(30, "the escalation in the list") { board.items.contains { $0.isEscalation } }
        } catch {
            throw TimedOut(what: "\(error)\nmcp: \((try? String(contentsOf: mcpOut, encoding: .utf8)) ?? "-")")
        }
        try await send("Duda", to: rig.engineId, on: other)
        try await waitUntil(20, "the question in the list") { board.items.contains { $0.reason == .question } }
        let permissionSession = try XCTUnwrap(ids["permiso"])
        try await send("Permiso", to: permissionSession, on: other)
        try await waitUntil(20, "the permission in the list") { board.items.contains { $0.reason == .permission } }

        // The question of the session Koe looks after goes to Koe, which holds it. Koe starts
        // the turn: a prompt of the user's would take the session back from Koe.
        try await send("Delega", to: koeID, on: koeSide)
        do {
            try await waitUntil(20, "the footprinted session's question routed to Koe") {
                let session = try await koeSide.engineSession(footprinted)
                return session?.pendingPermission != nil && session?.attentionRoute == .koe
            }
        } catch {
            let session = try await koeSide.engineSession(footprinted)
            let koe = try await koeSide.engineSession(koeID)
            let log = (try? String(contentsOf: rig.harness.dataDir.appendingPathComponent("logs/engine.log"),
                                   encoding: .utf8)) ?? ""
            let lines = log.split(separator: "\n").filter {
                $0.localizedCaseInsensitiveContains("route") || $0.localizedCaseInsensitiveContains("koe")
            }.suffix(40)
            throw TimedOut(what: "\(error)\nsession: footprint \(String(describing: session?.koeFootprint)) "
                + "route \(String(describing: session?.attentionRoute))\nkoe: \(String(describing: koe?.status)) "
                + "\(String(describing: koe?.activity))\nengine log:\n\(lines.joined(separator: "\n"))")
        }
        try await Task.sleep(for: .seconds(2))

        XCTAssertEqual(board.count, 3, "\(board.items.map(\.alert))")
        XCTAssertEqual(board.items.map(\.reason), [.permission, .question, .escalation], "newest first")
        XCTAssertEqual(board.items.prefix(2).map(\.sessionID), [EngineID.app(permissionSession), rig.sessionId],
                       "each session's item names its session")
        XCTAssertFalse(board.items.contains { $0.alert.sessionID?.lowercased() == footprinted.lowercased() },
                       "Koe's question is not the user's")
        let since = board.items.map(\.alert.since)
        XCTAssertEqual(since, since.sorted(by: >))
        let listed = try await alerts.call(RPCMethods.WaitingList.self, .init(), timeout: .seconds(5))
        XCTAssertEqual(board.items.map(\.alert.id), listed.alerts.map(\.id), "the board is waiting.list")
        XCTAssertFalse(board.namesEngines, "one engine names none")

        // Answered from three places; each leaves the list as the engine says.
        let permission = try XCTUnwrap(board.items.first { $0.reason == .permission })
        let permissionRequest = try XCTUnwrap(permission.alert.reply?.requestID)
        _ = try await other.call(RPCMethods.PermissionAnswer.self, .init(
            sessionID: permissionSession, requestID: permissionRequest, decision: .allow),
            timeout: .seconds(10))
        try await waitUntil(15, "the permission out of the list") { !board.items.contains { $0.id == permission.id } }

        let question = try XCTUnwrap(board.items.first { $0.reason == .question })
        let questionRequest = try XCTUnwrap(question.alert.reply?.requestID)
        _ = try await other.call(RPCMethods.QuestionAnswer.self, .init(
            sessionID: rig.engineId, requestID: questionRequest, questionIndex: 0, optionIndex: 0),
            timeout: .seconds(10))
        try await waitUntil(15, "the question out of the list") { !board.items.contains { $0.id == question.id } }

        let escalation = try XCTUnwrap(board.items.first { $0.isEscalation })
        XCTAssertNotNil(escalation.decisionID)
        try await board.answer(escalation, optionIndex: 0, text: nil)
        try await waitUntil(15, "the escalation out of the list") { !board.items.contains { $0.id == escalation.id } }
        let open = try await koeSide.call(RPCMethods.DecisionList.self, .init(), timeout: .seconds(5)).decisions
        XCTAssertTrue(open.isEmpty, "the answer closed it in the engine")

        // What is left are the sessions' new turn ends, never the three answered.
        XCTAssertFalse(board.items.contains { [.permission, .question, .escalation].contains($0.reason) },
                       "\(board.items.map(\.alert))")
        XCTAssertEqual(alertRPCs.count(RPCMethods.WaitingList.name), 2,
                       "the feed's one load and the test's own: no reload")
    }

    // MARK: Koe's footprint

    /// «Koe, look after it» and «I'll look after it» from the app reach the engine and come
    /// back as the fox of the row and of the chat's title; Koe's message to the session is Koe's
    /// in the live chat and in the engine's history.
    func testFootprintFromTheAppAndKoesMessageInTheChat() async throws {
        let scratch = try engineScratchFolder()
        let mcpOut = scratch.appendingPathComponent("mcp.jsonl")
        let rig = try await sessionRig(script: Self.waitingScript(mcpOut: mcpOut))
        try await rig.open()
        let koeSide = try await koeClient(on: rig.harness)
        let koeID = try await ensureKoe(on: koeSide)
        XCTAssertFalse(rig.snapshot?.hasKoeFootprint ?? true)

        func row() -> SessionRowData {
            SessionRowData(id: rig.sessionId, name: "agente", path: "", isRunning: true, isSelected: false,
                           snapshot: rig.snapshot)
        }
        func menu() -> KoeFootprintAction? {
            KoeFootprintAction(isOrchestrator: false, isRunning: true,
                               hasFootprint: rig.snapshot?.hasKoeFootprint ?? false)
        }
        XCTAssertEqual(menu(), .give)

        // Given to Koe from the app.
        rig.manager.actions.setKoeFootprint(sessionId: rig.sessionId, koe: true)
        try await waitUntil(10, "the fox in the app") { rig.snapshot?.hasKoeFootprint == true }
        let given = try await rig.client.engineSession(rig.engineId)
        XCTAssertEqual(given?.koeFootprint, .koe)
        XCTAssertTrue(row().hasKoeFootprint, "the row wears the fox")
        // What the chat's title reads (`ContentViewPieces.titleData`).
        XCTAssertTrue(rig.state.observedSession(for: rig.sessionId).hasKoeFootprint, "the chat's title wears it")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionSetKoeFootprint.name), 1)
        XCTAssertEqual(menu(), .take)

        // Koe writes to the session: Koe's bubble, live.
        try await waitForIdle(koeID, on: koeSide, what: "Koe after its notice")
        try await send("Escribe", to: koeID, on: koeSide)
        do {
            try await waitUntil(30, "Koe's message in the chat") {
                rig.snapshot?.messages.contains { $0.isFromKoe && $0.text.contains("Revisa los tests") } == true
            }
        } catch {
            throw TimedOut(what: "\(error)\nmcp: \((try? String(contentsOf: mcpOut, encoding: .utf8)) ?? "-")")
        }
        let live = try XCTUnwrap(rig.snapshot?.messages.first { $0.isFromKoe })
        XCTAssertEqual(live.type, .peer(name: L10n.orchestratorSessionName, outgoing: false))
        XCTAssertFalse(rig.messages(.user).contains { $0.text.contains("Revisa los tests") }, "not the user's")

        // And in the history the chat loads.
        let history = try await rig.client.call(RPCMethods.ChatHistory.self, .init(sessionID: rig.engineId),
                                                timeout: .seconds(10))
        let item = try XCTUnwrap(history.items.first { $0.peer?.text.contains("Revisa los tests") == true })
        XCTAssertEqual(item.peer?.peerKind, .koe)
        XCTAssertTrue(HostSessionFeed.message(for: item)?.isFromKoe == true, "the remote chat's history")
        XCTAssertTrue(EngineSessionTranslator.peerInfo(of: item).map { ChatMessage.peer($0).isFromKoe } == true,
                      "the Mac's catch-up")

        // Taken back from the app.
        rig.manager.actions.setKoeFootprint(sessionId: rig.sessionId, koe: false)
        try await waitUntil(10, "the fox gone") { rig.snapshot?.hasKoeFootprint == false }
        let taken = try await rig.client.engineSession(rig.engineId)
        XCTAssertNotEqual(taken?.koeFootprint, .koe)
        XCTAssertFalse(row().hasKoeFootprint)
        XCTAssertFalse(rig.state.observedSession(for: rig.sessionId).hasKoeFootprint)
        XCTAssertEqual(menu(), .give)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionSetKoeFootprint.name), 2)
        XCTAssertNil(rig.manager.actions.actionFailure)
    }
}
