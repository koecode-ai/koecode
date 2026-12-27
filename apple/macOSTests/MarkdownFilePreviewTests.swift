// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Testing
import XCTest
@testable import KoeCode

@MainActor
struct MarkdownFilePreviewTests {
    @Test func extensionsAndNavigation() throws {
        for name in ["README.md", "notes.MARKDOWN", "a.Md"] {
            #expect(MarkdownFilePreview.supports(URL(fileURLWithPath: name)))
        }
        #expect(!MarkdownFilePreview.supports(URL(fileURLWithPath: "a.md.txt")))
        for uri in ["../secret", "javascript:test", "file:///tmp/a", "koecode://open", "//example.org"] {
            let url = try #require(URL(string: uri))
            #expect(!MarkdownFilePreview.webLink(url))
        }
        #expect(MarkdownFilePreview.webLink(try #require(URL(string: "https://example.org"))))
    }

    @Test func largeDocument() async {
        let source = String(repeating: "# Title\n\n- [x] Done\n- Item\n\n", count: 1000)
        let start = ContinuousClock.now
        let blocks = await Task.detached { MarkdownBlock.parse(source) }.value
        print("Markdown 5000 lines: \(start.duration(to: .now))")
        #expect(blocks.count == 3000)
    }
}

/// From a file's text to its formatted view and back, on the real panel.
@MainActor
final class MarkdownFilePanelTests: XCTestCase {
    private static let menu = URL(fileURLWithPath: "/recetas/menu.md")
    private static let stew = URL(fileURLWithPath: "/recetas/cocido.md")
    private static let notes = URL(fileURLWithPath: "/recetas/notas.txt")
    /// Long enough to be seen while it is parsed.
    private static let long = String(repeating: "# Cocido\n\n- [x] Garbanzos\n- Repollo\n\n", count: 4000)

    /// The text stays until the document is ready, which then takes the whole panel at once.
    func testTheDocumentReplacesTheTextAtOnce() async throws {
        for text in [Self.long, "# Menú\n", ""] {
            let panel = try await panel([Self.menu: text], opening: Self.menu)
            try panel.focusEditor()
            XCTAssertTrue(panel.editorHasKeyboard)
            try panel.press(L10n.filesShowMarkdown)
            try await panel.wait("the document") {
                XCTAssertFalse(panel.showsProgress)
                guard let document = panel.documentFrame else { return false }
                XCTAssertEqual(document, panel.editorFrame)
                return true
            }
            await panel.settle()
            XCTAssertEqual(panel.documentFrame, panel.editorFrame)
            XCTAssertFalse(panel.editorHasKeyboard, "the covered editor keeps the keyboard")

            try panel.press(L10n.filesShowSource)
            try await panel.wait("the text") { panel.documentFrame == nil }
            try await panel.expectText(text, "back from the document")
        }
    }

    /// What was typed after going back to the text is in the next document, with nothing older before it.
    func testTheDocumentIsTheTextOnScreen() async throws {
        let panel = try await panel([Self.menu: "disco"], opening: Self.menu)
        try panel.press(L10n.filesShowMarkdown)
        try await panel.wait("the document") { panel.documentFrame != nil && panel.says("disco") }
        try panel.press(L10n.filesShowSource)
        try await panel.type("nuevo ")
        try panel.press(L10n.filesShowMarkdown)
        try await panel.wait("the document") {
            guard panel.documentFrame != nil else { return false }
            XCTAssertTrue(panel.says("nuevo disco"))
            return true
        }
    }

    func testTabsShownFormattedDoNotFlashTheirText() async throws {
        let panel = try await panel([Self.menu: "# Lentejas", Self.stew: Self.long, Self.notes: "sal"], opening: Self.menu)
        try panel.press(L10n.filesShowMarkdown)
        try await panel.wait("the first document") { panel.documentFrame != nil }
        panel.agentOpens(Self.stew)
        try await panel.waitForText(Self.long)
        try panel.press(L10n.filesShowMarkdown)
        try await panel.wait("the second document") { panel.documentFrame != nil }

        // From one document to the other there is always one.
        for (file, title) in [(Self.menu, "Lentejas"), (Self.stew, "Garbanzos")] {
            panel.agentOpens(file)
            try await panel.wait(title) {
                XCTAssertEqual(panel.documentFrame, panel.editorFrame)
                return panel.says(title)
            }
        }

        // From a text, the document comes with its file.
        panel.agentOpens(Self.notes)
        try await panel.waitForText("sal")
        XCTAssertNil(panel.documentFrame)
        panel.agentOpens(Self.stew)
        let deadline = Date().addingTimeInterval(20)
        while panel.documentFrame == nil, Date() < deadline {
            let text = await panel.text()
            if panel.documentFrame == nil { XCTAssertEqual(text, "sal") }
        }
        XCTAssertEqual(panel.documentFrame, panel.editorFrame)
    }

    private func panel(_ texts: [URL: String], opening file: URL) async throws -> FilesPanelRig {
        let panel = FilesPanelRig(files: ScriptedFiles(texts: texts), opening: file)
        addTeardownBlock { await panel.close() }
        try await panel.waitForText(try XCTUnwrap(texts[file]))
        return panel
    }
}
