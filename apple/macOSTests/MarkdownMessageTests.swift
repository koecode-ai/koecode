// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import Testing
@testable import KoeCode

/// The agent's message in the chat: its blocks, its text between them in one piece, and its cache.
@Suite("Markdown of a message")
struct MarkdownMessageTests {
    private static let table = """
        | | Ahora | |
        |---|---|---|
        | Procesador | 69 % libre | Bien: `a \\| b` |
        """

    /// Each piece in short: a text's characters, or the block.
    private enum Short: Equatable {
        case text(String)
        case block(MarkdownBlock)
    }

    private func short(_ source: String, previous: [MarkdownMessagePiece] = []) -> [Short] {
        MarkdownMessagePiece.pieces(of: source, previous: previous).map {
            switch $0 {
            case .text(_, let rendered): .text(String(rendered.characters))
            case .block(let block): .block(block)
            }
        }
    }

    @Test func aMessageOfParagraphsIsTheTextAsItWasWritten() throws {
        let source = "Uno **dos**\ntres\n\n\n    cuatro <tag>\n| no es | tabla |\n"
        let pieces = MarkdownMessagePiece.pieces(of: source)
        #expect(pieces.count == 1)
        guard case .text(_, let rendered)? = pieces.first else { Issue.record("not a text"); return }
        #expect(rendered == MarkdownSanitizer.renderMarkdown(source))
    }

    @Test func aTableKeepsItsEmptyHeaderCellsAndTheBarsOfItsText() {
        #expect(short("Así está:\n\n\(Self.table)\n\nTodo bien.") == [
            .text("Así está:"),
            .block(.table([["", "Ahora", ""], ["Procesador", "69 % libre", "Bien: `a | b`"]], alignments: [.leading, .leading, .leading])),
            .text("Todo bien."),
        ])
    }

    @Test func aTableStillArrivingBreaksNothing() {
        // Cut at every character: never a crash, never a lost word, and a table once its second line is there.
        for end in Self.table.indices {
            let part = String(Self.table[..<end])
            #expect(MarkdownMessagePiece.pieces(of: part).count == 1)
        }
        #expect(short("| | Ahora | |") == [.text("| | Ahora | |")])
        #expect(short("| | Ahora | |\n|---") == [.block(.table([["", "Ahora", ""]], alignments: [.leading]))])
        #expect(short("| | Ahora | |\n|---|---|---|\n| Proc") == [.block(.table([["", "Ahora", ""], ["Proc"]], alignments: [.leading, .leading, .leading]))])
    }

    @Test func columnAlignmentAndInlineCode() throws {
        #expect(short("|A|B|C|\n|:-|:-:|--:|\n|a|b|1|") == [
            .block(.table([["A", "B", "C"], ["a", "b", "1"]], alignments: [.leading, .center, .trailing])),
        ])
        for bubble in [true, false] {
            let text = try #require(MarkdownSanitizer.chatText("Run `test`", inBubble: bubble))
            let code = try #require(text.range(of: "test"))
            #expect(text[code].backgroundColor != nil)
            #expect(text.runs.first?.backgroundColor == nil)
        }
        #expect(short("## Two\n### Three\n\nBody") == [.text("Two\n\nThree\nBody")])
    }

    @Test func headingsAndListsAreOneTextWithTheirLines() throws {
        let source = "## Resumen\nHecho:\n- uno\n- **dos**\n  - tres\n\n1. cuatro\n- [x] cinco\n- [ ] seis"
        #expect(short(source) == [.text("Resumen\nHecho:\n• uno\n• dos\n    • tres\n\n1. cuatro\n☑\u{FE0E} cinco\n☐ seis")])
        guard case .text(_, let rendered)? = MarkdownMessagePiece.pieces(of: source).first else { return }
        let heading = try #require(rendered.range(of: "Resumen"))
        let text = try #require(rendered.range(of: "Hecho:"))
        #expect(rendered[heading].font != nil)
        #expect(rendered[text].font == nil)
    }

    @Test func aCodeBlockIsVerbatimAndAQuoteKeepsItsLines() {
        #expect(short("Mira:\n```swift\nlet a = 1\n\n# no | es | título <!-- c -->\n```\n> uno\n> dos\n---\nfin") == [
            .text("Mira:"), .block(.code("let a = 1\n\n# no | es | título <!-- c -->")),
            .block(.quote("uno\ndos")), .block(.rule), .text("fin"),
        ])
        // Still arriving, without its closing fence; and a line between fences is inline code, not a block.
        #expect(short("```\nlet a") == [.block(.code("let a"))])
        #expect(short("```npm test``` pasa\n\n# Sí") == [.text("npm test pasa\n\nSí")])
    }

    @Test func aMessageThatGrowsRendersOnlyWhatChanged() {
        let start = "# Uno\n\(Self.table)\n\ndos"
        let before = MarkdownMessagePiece.pieces(of: start)
        // A mark on the first piece shows whether it was rendered again.
        guard case .text(let lines, _)? = before.first else { Issue.record("not a text"); return }
        let marked = [MarkdownMessagePiece.text(lines, AttributedString("marked"))] + before.dropFirst()
        let grown = short(start + " y tres", previous: marked)
        #expect(grown.first == .text("marked"))
        #expect(grown.last == .text("dos y tres"))
        #expect(short(start.replacingOccurrences(of: "Uno", with: "Cero"), previous: marked).first == .text("Cero"))
    }

    @Test func theCacheFollowsTheMessagesText() {
        let id = UUID().uuidString
        #expect(MarkdownRenderCache.shared.message(id: id, text: "# a").count == 1)
        #expect(MarkdownRenderCache.shared.message(id: id, text: "# a\n---\nb").count == 3)
    }

    @Test func aDocumentIsReadAsBefore() {
        #expect(MarkdownBlock.parse("uno\n  dos\n<!-- no -->\n> a\n> b\n\n| x |\n") == [
            .paragraph("uno dos"), .quote("a"), .quote("b"), .table([["x"]]),
        ])
    }
}
