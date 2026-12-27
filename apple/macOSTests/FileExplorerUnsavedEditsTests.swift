// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// What the user typed in Files and has not saved, on the real panel and its Monaco: no answer
/// of the engine takes it away. The files are outside the session's folder, which an engine
/// that started again refuses until the agent opens them again.
@MainActor
final class FileExplorerUnsavedEditsTests: XCTestCase {
    private static let doc = URL(fileURLWithPath: "/Documentos/menu.md")
    private static let other = URL(fileURLWithPath: "/Documentos/otro.md")

    /// The engine refuses the file it served a moment ago: the text stays, also when the agent
    /// opens the file again.
    func testARefusedReadKeepsTheUnsavedText() async throws {
        let panel = try await panel(showing: Self.doc)
        try await panel.type("mío ")
        panel.files.texts = [:]
        try await panel.engineChanged()
        try await panel.expectText("mío disco", "after a read the engine refused")

        panel.files.texts = [Self.doc: "disco"]
        panel.agentOpens(Self.doc)
        await panel.settle()
        try await panel.expectText("mío disco", "after the agent opened it again")
    }

    /// The same with another file in the editor: going back to the first shows what was typed.
    func testARefusedReadShowsTheTextOfAFileLeftUnsaved() async throws {
        let panel = try await panel(showing: Self.doc)
        try await panel.type("mío ")
        panel.agentOpens(Self.other)
        try await panel.waitForText("otro")
        panel.files.texts = [:]
        panel.agentOpens(Self.doc)
        try await panel.waitForText("mío disco")
    }

    /// The agent opens again the file on screen: what is typed while its read is on the way
    /// stays; with nothing typed, the new text shows.
    func testWhatIsTypedWhileTheFileIsReadAgainStays() async throws {
        let panel = try await panel(showing: Self.doc)
        panel.files.texts = [Self.doc: "nuevo"]
        panel.agentOpens(Self.doc)
        try await panel.waitForText("nuevo")

        panel.files.texts = [Self.doc: "del agente"]
        panel.files.hold()
        let reads = panel.files.reads
        panel.agentOpens(Self.doc)
        try await panel.wait("the read") { panel.files.reads > reads }
        try await panel.type("mío ")
        panel.files.release()
        await panel.settle()
        try await panel.expectText("mío nuevo", "after the read answered")
    }

    /// A save the engine refuses says why above the text, which stays unsaved; the next one that
    /// works takes the line away.
    func testARefusedSaveSaysWhyAndKeepsTheText() async throws {
        let panel = try await panel(showing: Self.doc)
        try await panel.type("mío ")
        panel.files.writeOutcome = .failed(message: L10n.filesErrorOutside)
        try await panel.save()
        XCTAssertTrue(panel.says(L10n.filesErrorOutside))
        try await panel.expectText("mío disco", "after the refused save")
        XCTAssertEqual(panel.files.texts[Self.doc], "disco")

        panel.files.writeOutcome = .saved()
        try await panel.save()
        XCTAssertFalse(panel.says(L10n.filesErrorOutside))
        XCTAssertEqual(panel.files.texts[Self.doc], "mío disco")
    }

    /// Once the agent opens the file again, nothing asks the user to have it opened.
    func testTheAgentOpeningTheFileAgainTakesTheSaveErrorAway() async throws {
        let panel = try await panel(showing: Self.doc)
        try await panel.type("mío ")
        panel.files.writeOutcome = .failed(message: L10n.filesErrorOutside)
        try await panel.save()
        XCTAssertTrue(panel.says(L10n.filesErrorOutside))
        panel.agentOpens(Self.doc)
        await panel.settle()
        XCTAssertFalse(panel.says(L10n.filesErrorOutside))
        try await panel.expectText("mío disco", "after the agent opened it again")
    }

    /// Another session and back, waiting for each and at once.
    func testAnotherSessionAndBackKeepsTheUnsavedText() async throws {
        let panel = try await panel(showing: Self.doc)
        let session = panel.host.sessionId
        try await panel.type("mío ")
        panel.host.sessionId = UUID()
        await panel.settle()
        try await panel.wait("the other session, with no file") { !panel.hasOpenFile }
        panel.host.sessionId = session
        try await panel.waitForText("mío disco")

        try await panel.type("más ", settling: false)
        panel.host.sessionId = UUID()
        panel.host.sessionId = session
        await panel.settle()
        try await panel.waitForText("más mío disco")
        try await expectUnsaved("más mío disco", in: panel)
    }

    /// The panel goes away (another tab, back on the iPhone) and comes back.
    func testThePanelGoingAwayKeepsTheUnsavedText() async throws {
        let panel = try await panel(showing: Self.doc)
        try await panel.type("mío ", settling: false)
        panel.host.isShown = false
        await panel.settle()
        XCTAssertFalse(panel.hasOpenFile)
        panel.host.isShown = true
        try await panel.waitForText("mío disco")
        try await expectUnsaved("mío disco", in: panel)
    }

    /// Another panel of the session takes its place in the same update.
    func testAPanelMountedAtOnceHasTheUnsavedText() async throws {
        let panel = try await panel(showing: Self.doc)
        panel.agentOpens(Self.other)
        try await panel.waitForText("otro")
        try await panel.type("mío ", settling: false)
        panel.host.mount += 1
        await panel.settle()
        try await panel.waitForText("mío otro")
        try await expectUnsaved("mío otro", of: Self.other, in: panel)
    }

    /// What is typed after a save is sent stays, and stays unsaved.
    func testWhatIsTypedDuringASaveStaysUnsaved() async throws {
        let panel = try await panel(showing: Self.doc)
        try await panel.type("mío ")
        panel.files.holdWrites()
        try await panel.save()
        try await panel.type("más ")
        panel.files.release()
        await panel.settle()
        XCTAssertEqual(panel.files.texts[Self.doc], "mío disco")
        try await panel.expectText("más mío disco", "after the save ended")
        try await expectUnsaved("más mío disco", in: panel)
    }

    /// A save that ends with another session on screen is of the session that sent it.
    func testASaveThatEndsInAnotherSessionLeavesTheFileSaved() async throws {
        let panel = try await panel(showing: Self.doc)
        let session = panel.host.sessionId
        try await panel.type("mío ")
        panel.files.holdWrites()
        try await panel.save()
        panel.host.sessionId = UUID()
        await panel.settle()
        panel.files.release()
        await panel.settle()
        panel.host.sessionId = session
        try await panel.waitForText("mío disco")
        panel.files.texts[Self.doc] = "del agente"
        try await panel.engineChanged()
        try await panel.waitForText("del agente")
    }

    /// `text` is still unsaved: the agent's version does not replace it. Saved, the next one does.
    private func expectUnsaved(_ text: String, of file: URL? = nil, in panel: FilesPanelRig, line: UInt = #line) async throws {
        let file = file ?? Self.doc
        panel.files.texts[file] = "del agente"
        try await panel.engineChanged()
        try await panel.expectText(text, "after the agent's change", line: line)
        try await panel.save()
        // The agent's version is not written over without asking.
        try await panel.waitForQuestion(line: line)
        try await panel.answer(L10n.filesOverwrite, line: line)
        XCTAssertEqual(panel.files.texts[file], text, line: line)
        panel.files.texts[file] = "otra vez el agente"
        try await panel.engineChanged()
        try await panel.waitForText("otra vez el agente", line: line)
    }

    // MARK: Helpers

    private func panel(showing file: URL) async throws -> FilesPanelRig {
        try TestHostIsolation.require()
        let panel = FilesPanelRig(files: ScriptedFiles(texts: [Self.doc: "disco", Self.other: "otro"]), opening: file)
        addTeardownBlock { @MainActor in panel.close() }
        try await panel.waitForText("disco")
        return panel
    }
}
