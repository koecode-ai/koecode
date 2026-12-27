// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// An open file shows what is on the engine's disk, whoever wrote it, and a save never takes
/// away another program's changes without asking. On the real panel and its Monaco.
@MainActor
final class FileExplorerFreshFilesTests: XCTestCase {
    private static let doc = URL(fileURLWithPath: "/recetas/menu.md")
    private static let other = URL(fileURLWithPath: "/recetas/otro.md")

    // MARK: Up to date

    /// No `git.changed` comes: a folder without a repository, or a file outside it.
    func testAChangeShowsWithoutARepository() async throws {
        let panel = try await panel()
        panel.files.change(Self.doc, to: "del agente")
        try await panel.waitForText("del agente")
        panel.files.change(Self.doc, to: "otra vez")
        try await panel.waitForText("otra vez")
    }

    func testAChangeKeepsTheUnsavedText() async throws {
        let panel = try await panel()
        try await panel.type("mío ")
        panel.files.change(Self.doc, to: "del agente")
        await panel.settle()
        try await panel.expectText("mío disco", "after the change")
    }

    /// Removed and made again; removed with something unsaved, the text stays.
    func testARemovedFileComesBack() async throws {
        let panel = try await panel()
        panel.files.change(Self.doc, to: nil)
        try await panel.wait("the file to be gone") { panel.says(L10n.filesUnreadable) }
        panel.files.change(Self.doc, to: "de vuelta")
        try await panel.waitForText("de vuelta")

        try await panel.type("mío ")
        panel.files.change(Self.doc, to: nil)
        await panel.settle()
        try await panel.expectText("mío de vuelta", "after it was removed")
    }

    /// A text that is no longer one is not left on screen as if it were the file.
    func testATextThatBecomesBinaryIsNotShownAsText() async throws {
        let panel = try await panel()
        panel.files.others[Self.doc] = .binary(bytes: 2_000)
        panel.files.tell(Self.doc)
        let size = ByteCountFormatter.string(fromByteCount: 2_000, countStyle: .file)
        try await panel.wait("the notice") { panel.says(L10n.filesBinaryFile(size: size)) }
        panel.files.change(Self.doc, to: "texto")
        try await panel.waitForText("texto")
    }

    /// Changed while the panel was away, with nobody following it.
    func testAFileThatChangedWithThePanelAwayIsReadOnTheWayBack() async throws {
        let panel = try await panel()
        panel.host.isShown = false
        await panel.settle()
        XCTAssertEqual(panel.files.watched, [], "nobody follows a file no panel shows")
        panel.files.change(Self.doc, to: "del agente")
        panel.host.isShown = true
        try await panel.waitForText("del agente")
        panel.files.change(Self.doc, to: "otra vez")
        try await panel.waitForText("otra vez")
    }

    /// The same behind another session's files.
    func testAFileThatChangedBehindAnotherSessionIsReadOnTheWayBack() async throws {
        let panel = try await panel()
        let session = panel.host.sessionId
        panel.host.sessionId = UUID()
        await panel.settle()
        try await panel.wait("the other session, with no file") { !panel.hasOpenFile }
        XCTAssertEqual(panel.files.watched, [])
        panel.files.change(Self.doc, to: "del agente")
        panel.host.sessionId = session
        try await panel.waitForText("del agente")
        XCTAssertEqual(panel.files.watched, [Self.doc])
    }

    /// Only the file on screen is followed; a change that comes while it is being read is read too.
    func testOnlyTheFileOnScreenIsFollowed() async throws {
        let panel = try await panel()
        panel.files.hold()
        let reads = panel.files.reads
        panel.agentOpens(Self.other)
        try await panel.wait("the read") { panel.files.reads > reads }
        panel.files.texts[Self.other] = "más nuevo"
        panel.files.tell(Self.other)
        panel.files.release()
        try await panel.waitForText("más nuevo")
        XCTAssertEqual(panel.files.watched, [Self.other])
        try panel.closeTab()
        await panel.settle()
        try panel.closeTab()
        await panel.settle()
        XCTAssertEqual(panel.files.watched, [], "nothing on screen")
    }

    // MARK: Saving

    /// The agent changed the file under unsaved text: the save asks, and nothing is written until
    /// the user says so.
    func testASaveOverAnothersChangesAsks() async throws {
        let panel = try await panel()
        try await panel.type("mío ")
        panel.files.change(Self.doc, to: "del agente")
        try await panel.save()
        try await panel.waitForQuestion()
        XCTAssertEqual(Set(panel.question ?? []), [L10n.filesOverwrite, L10n.projectContextKeepEditing])
        XCTAssertEqual(panel.files.texts[Self.doc], "del agente")

        try await panel.answer(L10n.projectContextKeepEditing)
        XCTAssertEqual(panel.files.texts[Self.doc], "del agente")
        try await panel.expectText("mío disco", "after keeping on editing")

        try await panel.save()
        try await panel.waitForQuestion()
        try await panel.answer(L10n.filesOverwrite)
        XCTAssertEqual(panel.files.texts[Self.doc], "mío disco")

        // Written: the next save is over one's own text and asks nothing.
        try await panel.type("más ")
        try await panel.save()
        XCTAssertNil(panel.question)
        XCTAssertEqual(panel.files.texts[Self.doc], "más mío disco")
    }

    /// The file is gone: the text is not lost, and writing it again is the user's choice.
    func testASaveOfARemovedFileAsks() async throws {
        let panel = try await panel()
        try await panel.type("mío ")
        panel.files.change(Self.doc, to: nil)
        try await panel.save()
        try await panel.waitForQuestion()
        XCTAssertNil(panel.files.texts[Self.doc])
        try await panel.answer(L10n.filesOverwrite)
        XCTAssertEqual(panel.files.texts[Self.doc], "mío disco")
        try await panel.expectText("mío disco", "after writing it again")
    }

    /// A file the engine does not make again (`not_found`: one outside the folder): the panel says
    /// why it was not saved, and the text stays.
    func testASaveTheEngineRefusesForARemovedFileKeepsTheText() async throws {
        let panel = try await panel()
        try await panel.type("mío ")
        panel.files.change(Self.doc, to: nil)
        panel.files.writeOutcome = .failed(message: "ya no está")
        try await panel.save()
        XCTAssertNil(panel.question)
        XCTAssertTrue(panel.says("ya no está"))
        try await panel.expectText("mío disco", "after the refusal")
        try panel.closeTab()
        try await panel.waitForQuestion()
        try await panel.answer(L10n.save)
        try await panel.expectText("mío disco", "after closing it")
    }

    /// The question waits for the panel of its session.
    func testTheQuestionWaitsForThePanel() async throws {
        let panel = try await panel()
        try await panel.type("mío ")
        panel.files.change(Self.doc, to: "del agente")
        panel.files.holdWrites()
        try await panel.save()
        panel.host.isShown = false
        await panel.settle()
        panel.files.release()
        await panel.settle()
        XCTAssertNil(panel.question)
        panel.host.isShown = true
        try await panel.waitForQuestion()
        try await panel.expectText("mío disco", "with the question")
    }

    /// Two saves in a row reach the engine one at a time, and the last one is what stays.
    func testTwoSavesInARowAreWrittenInOrder() async throws {
        let panel = try await panel()
        panel.files.holdWrites()
        for text in ["uno ", "dos ", "tres "] {
            try await panel.type(text)
            try await panel.save()
        }
        XCTAssertEqual(panel.files.writes, ["uno disco"], "one write at a time")
        panel.files.release()
        try await panel.wait("the last save") { panel.files.texts[Self.doc] == "tres dos uno disco" }
        await panel.settle()
        XCTAssertEqual(panel.files.writes, ["uno disco", "tres dos uno disco"])
        XCTAssertNil(panel.question, "its own saves are no one else's change")
    }

    func testASaveWithNothingToSaveWritesNothing() async throws {
        let panel = try await panel()
        try await panel.save()
        XCTAssertEqual(panel.files.writes, [])
    }

    /// An engine that gives no versions: refreshed by `git.changed`, and nothing is written without asking.
    func testAnOlderEngineRefreshesAsBeforeAndAsksToSave() async throws {
        let panel = try await panel(olderEngine: true)
        panel.files.texts[Self.doc] = "del agente"
        try await panel.engineChanged()
        try await panel.waitForText("del agente")
        try await panel.type("mío ")
        panel.files.texts[Self.doc] = "otra vez"
        try await panel.save()
        XCTAssertEqual(panel.files.texts[Self.doc], "otra vez")
        try await panel.waitForQuestion()
        try await panel.answer(L10n.filesOverwrite)
        XCTAssertEqual(panel.files.texts[Self.doc], "mío del agente")
    }

    // MARK: Closing

    func testClosingATabWithChangesAsks() async throws {
        let panel = try await panel()
        try await panel.type("mío ")
        try panel.closeTab()
        try await panel.waitForQuestion()
        XCTAssertEqual(Set(panel.question ?? []), [L10n.save, L10n.filesDiscard, L10n.cancel])
        try await panel.answer(L10n.cancel)
        try await panel.expectText("mío disco", "after cancelling")

        try panel.closeTab()
        try await panel.waitForQuestion()
        try await panel.answer(L10n.save)
        try await panel.wait("the tab to close") { !panel.hasOpenFile }
        XCTAssertEqual(panel.files.texts[Self.doc], "mío disco")
    }

    func testClosingATabAndDiscardingWritesNothing() async throws {
        let panel = try await panel()
        try await panel.type("mío ")
        try panel.closeTab()
        try await panel.waitForQuestion()
        try await panel.answer(L10n.filesDiscard)
        try await panel.wait("the tab to close") { !panel.hasOpenFile }
        XCTAssertEqual(panel.files.writes, [])
    }

    func testClosingATabWithoutChangesDoesNotAsk() async throws {
        let panel = try await panel()
        try panel.closeTab()
        try await panel.wait("the tab to close") { !panel.hasOpenFile }
        XCTAssertNil(panel.question)
    }

    /// The save on closing finds the agent's version: the tab stays, with the question.
    func testClosingATabWhoseSaveIsRefusedKeepsIt() async throws {
        let panel = try await panel()
        try await panel.type("mío ")
        panel.files.change(Self.doc, to: "del agente")
        try panel.closeTab()
        try await panel.waitForQuestion()
        try await panel.answer(L10n.save)
        try await panel.wait("the other question") { panel.question?.contains(L10n.filesOverwrite) == true }
        try await panel.answer(L10n.projectContextKeepEditing)
        try await panel.expectText("mío disco", "after the refused save")
        XCTAssertEqual(panel.files.texts[Self.doc], "del agente")
    }

    // MARK: What the agent is told

    /// `get_editor_state` names the open file again once Files is back on screen, also when the
    /// panel that goes away does it after the new one is there.
    func testTheAgentIsToldOfTheOpenFileAfterComingBack() async throws {
        let panel = try await panel()
        let id = panel.sessionId
        XCTAssertEqual(EditorStateRegistry.shared.entry(for: id)?.openFileURL, Self.doc)
        panel.host.isShown = false
        await panel.settle()
        XCTAssertNil(EditorStateRegistry.shared.entry(for: id))
        panel.host.isShown = true
        try await panel.waitForText("disco")
        XCTAssertEqual(EditorStateRegistry.shared.entry(for: id)?.openFileURL, Self.doc)
        panel.host.mount += 1
        await panel.settle()
        try await panel.waitForText("disco")
        XCTAssertEqual(EditorStateRegistry.shared.entry(for: id)?.openFileURL, Self.doc)
    }

    private func panel(olderEngine: Bool = false) async throws -> FilesPanelRig {
        try TestHostIsolation.require()
        let files = ScriptedFiles(texts: [Self.doc: "disco", Self.other: "otro"])
        files.isOlderEngine = olderEngine
        let panel = FilesPanelRig(files: files, opening: Self.doc)
        addTeardownBlock { @MainActor in panel.close() }
        try await panel.waitForText("disco")
        return panel
    }
}
