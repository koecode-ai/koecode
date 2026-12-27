// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// Project data, the knowledge base: a project's scope is the engine's for the Mac's browser
// and the agent's MCP (and the global scope too). KoeWire has its own
// knowledge types: the app's go by the aliases below.

private typealias AppKnowledgeEntry = KoeCode.KnowledgeEntry
private typealias AppKnowledgeKind = KoeCode.KnowledgeKind
private typealias AppKnowledgeScope = KoeCode.KnowledgeScope

@MainActor
extension EngineScenarios {
    // MARK: The Contexto tab's browser

    /// The engine's agent saves a project note through `koecode mcp`; the
    /// browser's list has it in under 2 s, unreviewed and by the agent. The user then reads
    /// it, turns it into a procedure, marks it reviewed, edits and saves it, and deletes it
    /// from the browser: each change is in `knowledge.list`/`knowledge.get`, what the user
    /// saves is the user's, and `Knowledge/projects/<P>` of the app is never touched.
    func testKnowledgeTheAgentsNoteAndTheBrowsersEdits() async throws {
        let rig = try await projectDataRig(script: .saveNote(prefix: "Nota:", body: "Primero las migraciones."))
        let p = try await rig.engineProject(named: "P")
        try rig.seedAppKnowledge(of: p.id)
        let before = FolderChecksum.tree(rig.knowledgeFolder(of: p.id))

        let source = rig.projectData.knowledge(for: AppKnowledgeScope.project(p.id))
        try await projectDataWaitUntil(10, "the first knowledge.list") { source.status == .ready }
        XCTAssertEqual(source.entries, [], "the app's copy is never shown")

        // The agent's note.
        let session = try await rig.startAgentSession(of: p)
        let prompt = "Nota: despliegue de la tienda"
        try await rig.send(prompt, to: session)
        var shownAt: Date?
        try await projectDataWaitUntil(30, "the agent's note in the browser") {
            if shownAt == nil, source.entries.contains(where: { $0.title == prompt }) { shownAt = Date() }
            return shownAt != nil
        }
        let afterNote = try await rig.engineKnowledge(of: p.id)
        let wire = try XCTUnwrap(afterNote.first { $0.title == prompt })
        XCTAssertLessThan(try XCTUnwrap(shownAt).timeIntervalSince(EngineTaskWire.date(wire.updatedAt)), 2, "within 2 s")
        let note = try XCTUnwrap(source.entries.first { $0.title == prompt })
        XCTAssertEqual(note.id, EngineID.app(wire.id))
        XCTAssertEqual(note.kind, .note)
        XCTAssertFalse(note.reviewed, "«sin revisar»")
        guard case .session = note.author else { return XCTFail("the agent's author, got \(note.author)") }
        let exchange = try XCTUnwrap(rig.mcpToolCalls(forPrompt: prompt).first)
        XCTAssertEqual(exchange["tool"] as? String, "knowledge")
        XCTAssertNil(exchange["failure"])
        try await assertKnowledge(source, matchesEngineOf: p, in: rig)

        // The browser's actions.
        let actions = source.actions
        let content = try await actions.load(note.id)
        XCTAssertEqual(content.body.trimmingCharacters(in: .whitespacesAndNewlines), "Primero las migraciones.")
        let got = try await rig.engineKnowledgeEntry(note.id, of: p.id)
        XCTAssertEqual(content, KnowledgeEntryContent(body: got.body, files: got.files))

        try await actions.setKind(note.id, .procedure)
        try await engineEntry(note.id, of: p, in: rig, source: source, match: "a procedure") { entry in
            entry.kind == .procedure && !entry.reviewed && entry.author == .session
        }

        try await actions.markReviewed(note.id)
        try await engineEntry(note.id, of: p, in: rig, source: source, match: "reviewed") { entry in
            entry.reviewed && entry.author == .session
        }

        var draft = KnowledgeEntryDraft(entry: try XCTUnwrap(source.entry(note.id)), body: content.body)
        draft.fields.title = "Desplegar la tienda"
        draft.fields.summary = "Cuando se despliega"
        draft.fields.tags = "tienda, despliegue"
        draft.fields.body = "Primero las migraciones, luego la web."
        let saved = try await actions.save(draft.edit)
        XCTAssertEqual(saved.id, note.id)
        XCTAssertEqual(saved.author, .user)
        try await engineEntry(note.id, of: p, in: rig, source: source, match: "the user's edit") { entry in
            entry.title == "Desplegar la tienda" && entry.description == "Cuando se despliega"
                && entry.tags == ["tienda", "despliegue"] && entry.author == .user && entry.reviewed
        }
        let edited = try await rig.engineKnowledgeEntry(note.id, of: p.id)
        XCTAssertEqual(edited.body.trimmingCharacters(in: .whitespacesAndNewlines), "Primero las migraciones, luego la web.")

        try await actions.delete(note.id)
        try await projectDataWaitUntil(5, "the note deleted") {
            try await rig.engineKnowledge(of: p.id).isEmpty && source.entries.isEmpty
        }
        // The reads are the browser's and the test's own (same client): only the writes count.
        let reads: Set<String> = [RPCMethods.KnowledgeList.name, RPCMethods.KnowledgeGet.name]
        XCTAssertEqual(rig.rpcs.methods(about: p.id, prefix: "knowledge.").filter { !reads.contains($0) },
                       ["knowledge.set_kind", "knowledge.mark_reviewed", "knowledge.save", "knowledge.delete"])
        XCTAssertEqual(rig.rpcs.globalKnowledgeMethods, [])
        XCTAssertEqual(FolderChecksum.tree(rig.knowledgeFolder(of: p.id)), before, "Knowledge/projects/<P> untouched")
    }

    // MARK: Helpers

    /// Waits until `knowledge.get` of the entry passes `condition` and the source's list is
    /// `knowledge.list`.
    private func engineEntry(_ id: UUID, of project: ScenarioProject, in rig: ProjectDataRig, source: EngineKnowledgeSource,
                             match what: String,
                             _ condition: @escaping (KoeWire.KnowledgeEntry) -> Bool) async throws {
        try await projectDataWaitUntil(5, what) {
            let got = try await rig.engineKnowledgeEntry(id, of: project.id)
            let listed = try await rig.engineKnowledge(of: project.id)
            return condition(got.entry) && source.entries == EngineKnowledgeWire.sorted(listed)
        }
    }

    private func assertKnowledge(_ source: EngineKnowledgeSource, matchesEngineOf project: ScenarioProject, in rig: ProjectDataRig,
                                 file: StaticString = #filePath, line: UInt = #line) async throws {
        let listed = try await rig.engineKnowledge(of: project.id)
        XCTAssertEqual(source.entries, EngineKnowledgeWire.sorted(listed), file: file, line: line)
    }
}
