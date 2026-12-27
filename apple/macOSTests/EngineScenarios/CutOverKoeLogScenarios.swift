// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// «Lo que hizo Koe» only from the engine. The Mac's log sheet reads `KoeAutonomySettings`
// over the engine's Koe.

/// The engine's Koe open in the app, with Koe's settings and log as the Mac reads them.
@MainActor
final class KoeLogRig {
    let koe: KoeRig
    let koeSettings: KoeAutonomySettings

    init(koe: KoeRig) {
        self.koe = koe
        let client = koe.client
        koeSettings = KoeAutonomySettings(engine: { client })
    }
}

@MainActor
extension CutOverScenarios {
    /// Koe's turn `delega` sends a message to Koe itself: the engine refuses it and logs the
    /// attempt as a send of Koe.
    static var logScript: ProjectDataAgentScript {
        var script = ProjectDataAgentScript(turns: [:])
        script.turns["delega"] = [["name": "send_message", "arguments": [
            "to": "Koe",
            "message": "Sigue con la migración",
            "reason": "Me lo pidió el usuario",
        ] as [String: Any]]]
        script.turns["Contexto inicial:"] = [["name": "project_context", "arguments": [
            "context": Self.contextBefore,
        ] as [String: Any]]]
        script.turns["Contexto nuevo:"] = [["name": "project_context", "arguments": [
            "context": Self.contextAfter,
        ] as [String: Any]]]
        return script
    }

    static let contextBefore = "Usa SwiftUI\nPruebas con Quick\nSin dependencias nuevas"
    static let contextAfter = "Usa SwiftUI\nPruebas con XCTest\nSin dependencias nuevas"

    private func logRig() async throws -> (rig: KoeLogRig, koeId: UUID) {
        let scratch = try cutOverScratchFolder()
        let scriptURL = scratch.appendingPathComponent("script.json")
        try Self.logScript.write(to: scriptURL, mcpOut: scratch.appendingPathComponent("mcp.jsonl"))
        var options = EngineHarness.Options()
        options.fakeClaudeScript = scriptURL
        let koe = try await koeRig(options: options)
        let config = try await koe.manager.ensureEngineKoe()
        _ = try await koe.waitForKoeOpen()
        return (KoeLogRig(koe: koe), config.id)
    }

    // MARK: «Lo que hizo Koe» and «Lo que Koe puede decidir»

    /// «Lo que hizo Koe» is `autonomy_log.list` (Koe's refused message is there, and
    /// nothing of the app's log); «No estaba de acuerdo» is `autonomy_log.disagree` with the
    /// item's id. The history offers no «Desactivar esta regla».
    func testLogFromTheEngine() async throws {
        let (rig, koeId) = try await logRig()
        let koe = rig.koeSettings
        try await waitUntil(10, "Koe's agent") { koe.koeAgent != nil && koe.koeAgentStatus == nil }

        rig.koe.sendPrompt("delega", to: koeId)
        // What the Mac's sheet reads (`MacAutonomyLogSheet`).
        let log = koe.engineLog()
        var delegation: KoeCode.AutonomyLogItem?
        try await waitUntil(20, "Koe's delegation in «Lo que hizo Koe»") {
            await log.reload()
            delegation = log.items.first { $0.kind == .delegation && $0.outcome == .refused }
            return delegation != nil
        }
        let item = try XCTUnwrap(delegation)
        XCTAssertEqual(item.outcome, .refused)

        await log.reload()
        XCTAssertNil(log.error)
        let listed = try await rig.koe.other.call(RPCMethods.AutonomyLogList.self, .init(), timeout: .seconds(5))
        XCTAssertEqual(log.items.map(\.id), listed.items.compactMap(EngineAutonomyLogWire.item).map(\.id),
                       "the sheet's list is not autonomy_log.list")
        XCTAssertEqual(log.hasMore, listed.hasMore)

        await log.disagree(item, comment: "No delegues en ti mismo")
        XCTAssertNil(log.error)
        let disagreements = rig.koe.rpcs.calls(RPCMethods.AutonomyLogDisagree.name)
        XCTAssertEqual(disagreements.count, 1)
        XCTAssertEqual(disagreements.first?.params["item_id"], .string(item.id))
        XCTAssertEqual(disagreements.first?.params["comment"], .string("No delegues en ti mismo"))
        rig.koe.assertAppKoeUntouched()
    }

    /// A project's main session changes its project's context through `project_context`, and
    /// «Lo que hizo Koe» shows
    /// the session, the project and the whole text before and after, as a line diff.
    func testAContextChangeShowsInTheLog() async throws {
        let (rig, _) = try await logRig()
        let other = rig.koe.other
        let root = rig.koe.harness.root.appendingPathComponent("projects/contexto", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let project = try await other.call(RPCMethods.ProjectCreate.self, .init(name: "Contexto", rootDirectory: root.path),
                                           timeout: .seconds(10)).project
        let session = try await other.call(RPCMethods.SessionCreate.self, .init(projectID: project.id, name: "principal"),
                                           timeout: .seconds(10)).session
        _ = try await other.call(RPCMethods.ProjectUpdate.self, .init(projectID: project.id, mainSessionID: session.id),
                                 timeout: .seconds(10))
        try await waitUntil(20, "the main session ready") {
            let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            return list.sessions.contains { $0.id == session.id && $0.status == .running && $0.activity == .idle }
        }

        let log = rig.koeSettings.engineLog()
        // Two turns of the main session: it writes the context, then changes a line of it.
        for (prompt, count) in [("Contexto inicial: escribe", 1), ("Contexto nuevo: cambia las pruebas", 2)] {
            _ = try await other.call(RPCMethods.SessionSend.self,
                                     .init(sessionID: session.id, messageID: UUID().uuidString.lowercased(), text: prompt),
                                     timeout: .seconds(10))
            try await waitUntil(30, "context change \(count) in «Lo que hizo Koe»") {
                await log.reload()
                return log.items.filter { $0.kind == .projectContext }.count == count
            }
        }
        let first = log.items.last { $0.kind == .projectContext }
        XCTAssertEqual(first?.contextBefore ?? "", "", "the first change starts from no context")
        XCTAssertEqual(first?.contextAfter, Self.contextBefore)
        let change = log.items.first { $0.kind == .projectContext }
        let item = try XCTUnwrap(change)
        XCTAssertEqual(item.contextBefore, Self.contextBefore)
        XCTAssertEqual(item.contextAfter, Self.contextAfter)
        XCTAssertEqual(item.projectName, "Contexto")
        XCTAssertEqual(item.sessionName, "principal")
        XCTAssertFalse(item.needsLook)
        XCTAssertEqual(AutonomyLogView.title(item), L10n.autonomyLogProjectContext(session: "principal", project: "Contexto"))
        XCTAssertEqual(LineDiff.lines(from: Self.contextBefore, to: Self.contextAfter), [
            .init(kind: .same, text: "Usa SwiftUI"),
            .init(kind: .removed, text: "Pruebas con Quick"),
            .init(kind: .added, text: "Pruebas con XCTest"),
            .init(kind: .same, text: "Sin dependencias nuevas"),
        ])
    }
}
