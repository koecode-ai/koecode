// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import AppKit
import KoeWire
import XCTest
@testable import KoeCode

/// The chat input's rules: Return alone sends, Shift/Option+Return break the
/// line, nothing is sent during an input method's composition or when the
/// text is blank, and each session keeps its own draft.
@MainActor
final class ChatComposerTests: XCTestCase {
    func testOverlappingImportsKeepOrder() async throws {
        let draft = ChatImageDraft()
        let landscape = PromptImageFixture.png(PromptImageFixture.gradient(width: 120, height: 80))
        let portrait = PromptImageFixture.png(PromptImageFixture.gradient(width: 80, height: 120))
        draft.load(1) { _ in await Task.yield(); return landscape }
        draft.load(1) { _ in portrait }
        try await waitUntil(3, "both imports complete") { !draft.busy }
        XCTAssertEqual(draft.images.compactMap { PromptImageFixture.size(of: $0.image.data)?.width }, [120, 80])
    }

    private func finderBoard(for url: URL) throws -> NSPasteboard {
        let board = NSPasteboard.withUniqueName()
        let item = NSPasteboardItem()
        item.setString(url.absoluteString, forType: .fileURL)
        item.setString(url.lastPathComponent, forType: .string)
        let icon = NSImage(cgImage: PromptImageFixture.gradient(width: 32, height: 32), size: .zero)
        item.setData(try XCTUnwrap(icon.tiffRepresentation), forType: .tiff)
        XCTAssertTrue(board.writeObjects([item]))
        return board
    }

    func testFinderPhotoWinsOverFilenameAndIcon() async throws {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".png")
        try PromptImageFixture.png(PromptImageFixture.gradient(width: 320, height: 240)).write(to: url)
        defer { try? FileManager.default.removeItem(at: url) }
        let board = try finderBoard(for: url)
        defer { board.releaseGlobally() }
        let field = ChatBarTextView.Field(frame: .zero)
        let draft = ChatImageDraft()
        field.draft = draft
        XCTAssertTrue(field.canReceive(board))
        XCTAssertTrue(field.receive(board))
        try await waitUntil(3, "file prepared") { !draft.busy }
        XCTAssertEqual(draft.images.compactMap { PromptImageFixture.size(of: $0.image.data) }, [CGSize(width: 320, height: 240)])
    }

    func testFinderDocumentLeavesFilenameForTextPaste() throws {
        let board = try finderBoard(for: URL(fileURLWithPath: "/tmp/report.txt"))
        defer { board.releaseGlobally() }
        let field = ChatBarTextView.Field(frame: .zero)
        let draft = ChatImageDraft()
        field.draft = draft
        XCTAssertFalse(field.canReceive(board))
        XCTAssertFalse(field.receive(board))
        XCTAssertFalse(draft.busy)
        XCTAssertEqual(board.string(forType: .string), "report.txt")
    }

    func testTextAndFinderIconAreNotAttachments() {
        let board = NSPasteboard.withUniqueName()
        defer { board.releaseGlobally() }
        let field = ChatBarTextView.Field(frame: .zero)
        let draft = ChatImageDraft()
        field.draft = draft
        let png = PromptImageFixture.png(PromptImageFixture.gradient(width: 64, height: 64))
        board.setString("A\tB", forType: .string)
        board.setData(png, forType: .png)
        XCTAssertFalse(field.receive(board))
        board.clearContents()
        board.setString("file:///tmp/report.txt", forType: .fileURL)
        board.setData(png, forType: .png)
        XCTAssertFalse(field.receive(board))
    }

    func testImagePasteLeavesPlainTextToTheField() async throws {
        let board = NSPasteboard.withUniqueName()
        defer { board.releaseGlobally() }
        let field = ChatBarTextView.Field(frame: .zero)
        let draft = ChatImageDraft()
        field.draft = draft
        board.setString("/tmp/photo.png", forType: .string)
        XCTAssertFalse(field.receive(board))
        board.clearContents()
        board.setData(PromptImageFixture.png(PromptImageFixture.gradient(width: 300, height: 300)), forType: .png)
        XCTAssertTrue(field.receive(board))
        try await waitUntil(3, "the image is prepared") { !draft.busy }
        XCTAssertEqual(draft.images.count, 1)
        draft.remove(try XCTUnwrap(draft.images.first).id)
        XCTAssertTrue(draft.images.isEmpty)
    }

    func testReturnAloneSends() {
        XCTAssertTrue(ChatComposerRules.sendsOnReturn(shift: false, option: false, control: false,
                                                      command: false, isComposing: false))
    }

    func testShiftOrOptionReturnBreaksTheLine() {
        XCTAssertFalse(ChatComposerRules.sendsOnReturn(shift: true, option: false, control: false,
                                                       command: false, isComposing: false))
        XCTAssertFalse(ChatComposerRules.sendsOnReturn(shift: false, option: true, control: false,
                                                       command: false, isComposing: false))
    }

    func testControlOrCommandReturnDoesNotSend() {
        XCTAssertFalse(ChatComposerRules.sendsOnReturn(shift: false, option: false, control: true,
                                                       command: false, isComposing: false))
        XCTAssertFalse(ChatComposerRules.sendsOnReturn(shift: false, option: false, control: false,
                                                       command: true, isComposing: false))
    }

    func testReturnDuringCompositionDoesNotSend() {
        XCTAssertFalse(ChatComposerRules.sendsOnReturn(shift: false, option: false, control: false,
                                                       command: false, isComposing: true))
    }

    func testBlankTextIsNotSendable() {
        XCTAssertNil(ChatComposerRules.sendableText(""))
        XCTAssertNil(ChatComposerRules.sendableText("   "))
        XCTAssertNil(ChatComposerRules.sendableText(" \n\t\n "))
    }

    func testSendableTextKeepsInnerLineBreaks() {
        XCTAssertEqual(ChatComposerRules.sendableText("hola"), "hola")
        XCTAssertEqual(ChatComposerRules.sendableText("  one\ntwo\n\nthree \n"), "one\ntwo\n\nthree")
    }

    func testLongPasteIsSentWhole() {
        let long = String(repeating: "line of a long paste\n", count: 500) + "end"
        XCTAssertEqual(ChatComposerRules.sendableText(long), long)
    }

    func testDraftsBelongToEachSession() {
        let drafts = ChatDrafts<UUID>()
        let a = UUID()
        let b = UUID()
        drafts.setDraft("draft of A", for: a)
        XCTAssertEqual(drafts.draft(for: a), "draft of A")
        XCTAssertEqual(drafts.draft(for: b), "")
        drafts.setDraft("draft of B", for: b)
        XCTAssertEqual(drafts.draft(for: a), "draft of A")
        XCTAssertEqual(drafts.draft(for: b), "draft of B")
    }

    func testClearingADraftForgetsIt() {
        let drafts = ChatDrafts<UUID>()
        let a = UUID()
        drafts.setDraft("sent soon", for: a)
        drafts.setDraft("", for: a)
        XCTAssertEqual(drafts.draft(for: a), "")
    }

    /// Claude Code's /usage (and its aliases) opens the app's usage view on the iPhone and the
    /// iPad, never the agent's terminal panel; a command with arguments, another command or a
    /// sentence that mentions it still goes to the agent.
    func testUsageCommandsOpenTheUsageView() {
        for text in ["/usage", " /usage\n", "/USAGE", "/cost", "/stats"] {
            XCTAssertTrue(ChatComposerRules.opensUsageView(text), text)
        }
        for text in ["", "/usage-credits", "/context", "/usage now", "show /usage", "usage"] {
            XCTAssertFalse(ChatComposerRules.opensUsageView(text), text)
        }
    }

    func testTheInputGrowsToSixLines() {
        XCTAssertEqual(ChatComposerRules.maxVisibleLines, 6)
        XCTAssertGreaterThan(ChatBarTextView.maximumHeight, ChatBarTextView.minimumHeight * 4)
    }

    /// The iPhone and the iPad share one rule: with text send takes the voice button's place, without it voice is
    /// back; never both. The Mac keeps send inside the field, beside voice.
    func testSendTakesTheVoiceButtonsPlaceOnATouchScreen() {
        XCTAssertEqual(ChatComposerRules.sendPlacement(hasSendableText: true, touchScreen: true), .voicePlace)
        XCTAssertEqual(ChatComposerRules.sendPlacement(hasSendableText: false, touchScreen: true), .none)
        XCTAssertEqual(ChatComposerRules.sendPlacement(hasSendableText: true, touchScreen: false), .insideField)
        XCTAssertEqual(ChatComposerRules.sendPlacement(hasSendableText: false, touchScreen: false), .none)
    }
}
