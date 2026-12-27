// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Block-level markdown for long documents and for the agent's messages.
// SwiftUI's `AttributedString(markdown:)` only renders inline syntax well, so
// blocks are split here and each block's inline text goes through
// `MarkdownSanitizer`. It covers headings, lists with checkboxes, tables,
// quotes, code fences and rules; a document's HTML comments are dropped.

import SwiftUI

struct MarkdownDocumentView: View {
    enum Style {
        case document
        /// The agent's message `id` in the chat: its line breaks are kept, its headings are the chat's size, its
        /// text between two blocks is one `Text` (selected in one go) and what is rendered is cached by `id`.
        case message(id: String)
    }

    let text: String
    var style: Style = .document

    /// A message's table keeps its columns legible: a cell wraps at this width, and a table wider than the chat
    /// slides in its place.
    private static let maxMessageCellWidth: CGFloat = 260

    // One blank body line, like the gap between paragraphs in a single Text.
    #if os(macOS)
    @ScaledMetric private var messageGap: CGFloat = 16
    #else
    @ScaledMetric private var messageGap: CGFloat = 20
    #endif

    var body: some View {
        switch style {
        case .document:
            VStack(alignment: .leading, spacing: 10) {
                ForEach(Array(MarkdownBlock.parse(text).enumerated()), id: \.offset) { index, block in
                    blockView(block, at: index)
                }
            }
            .textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: .leading)
        case .message(let id):
            VStack(alignment: .leading, spacing: messageGap) {
                ForEach(Array(MarkdownRenderCache.shared.message(id: id, text: text).enumerated()), id: \.offset) { index, piece in
                    switch piece {
                    case .text(_, let rendered):
                        Text(rendered).fixedSize(horizontal: false, vertical: true)
                    case .block(let block):
                        blockView(block, at: index)
                    }
                }
            }
            .macTextSelection()
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    /// `index` is the block's place in the document or message.
    @ViewBuilder
    func blockView(_ block: MarkdownBlock, at index: Int) -> some View {
        switch block {
        case .heading(let level, let text):
            inline(text)
                .font(headingFont(level))
                .padding(.top, level <= 2 ? 8 : 4)
        case .paragraph(let text):
            inline(text)
                .fixedSize(horizontal: false, vertical: true)
        case .listItem(let indent, let marker, let text):
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                switch marker {
                case .bullet:
                    Text("•").foregroundStyle(.secondary)
                case .number(let value):
                    Text("\(value).").foregroundStyle(.secondary).monospacedDigit()
                case .checkbox(let checked):
                    Image(systemName: checked ? "checkmark.square.fill" : "square")
                        .foregroundStyle(checked ? Color.green : Color.secondary)
                }
                inline(text)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.leading, CGFloat(indent) * 18)
        case .quote(let text):
            inline(text, at: "\(index)")
                .fixedSize(horizontal: false, vertical: true)
                .foregroundStyle(.secondary)
                .padding(.leading, 10)
                .overlay(alignment: .leading) {
                    Rectangle().fill(Color.secondary.opacity(0.4)).frame(width: 3)
                }
        case .code(let text):
            SlidingRow(slidesWithWheel: false) {
                Text(text)
                    .font(.system(.callout, design: .monospaced))
                    .padding(10)
            }
            .background(RoundedRectangle(cornerRadius: 6).fill(Color.primary.opacity(0.05)))
        case .table(let rows, let alignments):
            switch style {
            case .document:
                table(rows, at: index)
            case .message:
                SlidingRow(slidesWithWheel: false) { table(rows, at: index, alignments: alignments) }
            }
        case .rule:
            Divider()
        }
    }

    private func table(_ rows: [[String]], at block: Int, alignments: [TextAlignment] = []) -> some View {
        Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 6) {
            ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                GridRow {
                    ForEach(Array(row.enumerated()), id: \.offset) { column, cell in
                        let text = inline(cell, at: "\(block).\(index).\(column)")
                            .fontWeight(index == 0 ? .semibold : .regular)
                            .fixedSize(horizontal: false, vertical: true)
                        switch style {
                        case .document: text
                        case .message:
                            let alignment = alignments.indices.contains(column) ? alignments[column] : .leading
                            WidthCap(maxWidth: Self.maxMessageCellWidth) { text }
                                .multilineTextAlignment(alignment)
                                .gridCellAnchor(alignment == .trailing ? .trailing : alignment == .center ? .center : .leading)
                        }
                    }
                }
                if index == 0 { Divider().gridCellUnsizedAxes(.horizontal) }
            }
        }
        .font(.callout)
        .padding(10)
        .background(RoundedRectangle(cornerRadius: 6).strokeBorder(Color.primary.opacity(0.1)))
    }

    /// `place` tells a message's texts apart in the cache.
    private func inline(_ text: String, at place: String = "") -> Text {
        switch style {
        case .document:
            return InlineSymbol.text(text)
        case .message(let id):
            return MarkdownRenderCache.shared.attributedString(id: "\(id)/\(place)", text: text).map { Text($0) } ?? Text(text)
        }
    }

    private func headingFont(_ level: Int) -> Font {
        switch level {
        case 1: .title2.weight(.bold)
        case 2: .title3.weight(.semibold)
        case 3: .headline
        default: .subheadline.weight(.semibold)
        }
    }
}

/// SF Symbols written inline as `![](sf:mic.fill)`, or `![blue](sf:circle.fill)`
/// to tint them, so the guide can show the app's own icons instead of naming
/// them or approximating them with emoji.
enum InlineSymbol {
    struct Symbol: Equatable {
        let name: String
        let color: Color?
    }

    struct Part: Equatable {
        var text: String = ""
        var symbol: Symbol?
    }

    private static let pattern = #/!\[([a-z]*)\]\(sf:([A-Za-z0-9.]+)\)/#

    static func split(_ text: String) -> [Part] {
        var parts: [Part] = []
        var rest = text[...]
        while let match = rest.firstMatch(of: pattern) {
            let before = rest[..<match.range.lowerBound]
            if !before.isEmpty { parts.append(Part(text: String(before))) }
            parts.append(Part(symbol: Symbol(name: String(match.2), color: color(String(match.1)))))
            rest = rest[match.range.upperBound...]
        }
        if !rest.isEmpty || parts.isEmpty { parts.append(Part(text: String(rest))) }
        return parts
    }

    /// Inline Markdown with its symbols drawn in place.
    static func text(_ markdown: String) -> Text {
        let parts = split(markdown)
        guard parts.count > 1 || parts.first?.symbol != nil else { return plain(markdown) }
        return parts.reduce(Text(verbatim: "")) { result, part in
            if let symbol = part.symbol {
                let image = Text(Image(systemName: symbol.name))
                return Text("\(result)\(symbol.color.map { image.foregroundStyle($0) } ?? image)")
            }
            return Text("\(result)\(plain(part.text))")
        }
    }

    private static func plain(_ text: String) -> Text {
        if let attributed = MarkdownSanitizer.renderMarkdown(text) {
            return Text(attributed)
        }
        return Text(text)
    }

    private static func color(_ name: String) -> Color? {
        switch name {
        case "blue": .blue
        case "green": .green
        case "orange": .orange
        case "red": .red
        case "gray": .gray
        case "accent": .accentColor
        default: nil
        }
    }
}

nonisolated enum MarkdownBlock: Equatable, Sendable {
    enum ListMarker: Equatable {
        case bullet
        case number(Int)
        case checkbox(Bool)
    }

    case heading(Int, String)
    case paragraph(String)
    case listItem(indent: Int, marker: ListMarker, text: String)
    case quote(String)
    case code(String)
    case table([[String]], alignments: [TextAlignment] = [])
    case rule

    /// A block of a message and how many blank lines it had before it.
    struct Placed: Equatable {
        let block: MarkdownBlock
        var blankLinesBefore = 0
    }

    /// The blocks of a document: the lines of a paragraph run on, and HTML comments are dropped.
    static func parse(_ source: String) -> [MarkdownBlock] {
        parse(stripComments(source), keepsLines: false).map(\.block)
    }

    /// The blocks of an agent's message, written as a terminal shows it: every line of a paragraph or a quote
    /// stays a line, a comment is text, and a line with bars is a table only over its `|---|` line, which a
    /// message still arriving may not have yet.
    static func parseMessage(_ source: String) -> [Placed] {
        parse(source, keepsLines: true)
    }

    private static func parse(_ source: String, keepsLines: Bool) -> [Placed] {
        let lines = source.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")
        var blocks: [Placed] = []
        var paragraph: [String] = []
        var blankLines = 0
        var index = 0

        func append(_ block: MarkdownBlock) {
            blocks.append(Placed(block: block, blankLinesBefore: blankLines))
            blankLines = 0
        }
        func flushParagraph() {
            if !paragraph.isEmpty {
                append(.paragraph(paragraph.joined(separator: keepsLines ? "\n" : " ")))
                paragraph = []
            }
        }

        while index < lines.count {
            let line = lines[index]
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            index += 1

            if let fence = MarkdownSanitizer.fenceMarker(line) {
                flushParagraph()
                var code: [String] = []
                while index < lines.count, MarkdownSanitizer.fenceMarker(lines[index])?.hasPrefix(fence) != true {
                    code.append(lines[index])
                    index += 1
                }
                index += 1
                append(.code(code.joined(separator: "\n")))
                continue
            }
            if trimmed.isEmpty {
                flushParagraph()
                blankLines += 1
                continue
            }
            if trimmed.hasPrefix("|"), !keepsLines || (index < lines.count && isTableSeparator(lines[index])) {
                flushParagraph()
                let alignments: [TextAlignment] = keepsLines ? cells(lines[index].trimmingCharacters(in: .whitespaces)).map {
                    guard $0.hasSuffix(":") else { return .leading }
                    return $0.hasPrefix(":") ? .center : .trailing
                } : []
                var rows: [[String]] = [cells(trimmed)]
                while index < lines.count, lines[index].trimmingCharacters(in: .whitespaces).hasPrefix("|") {
                    let row = lines[index].trimmingCharacters(in: .whitespaces)
                    index += 1
                    if isTableSeparator(row) { continue }
                    rows.append(cells(row))
                }
                append(.table(rows, alignments: alignments))
                continue
            }
            if let heading = heading(trimmed) {
                flushParagraph()
                append(heading)
                continue
            }
            if trimmed == "---" || trimmed == "***" || trimmed == "___" {
                flushParagraph()
                append(.rule)
                continue
            }
            if trimmed.hasPrefix(">") {
                flushParagraph()
                let quoted = String(trimmed.dropFirst()).trimmingCharacters(in: .whitespaces)
                if keepsLines, blankLines == 0, case .quote(let before)? = blocks.last?.block {
                    blocks[blocks.count - 1] = Placed(block: .quote(before + "\n" + quoted), blankLinesBefore: blocks[blocks.count - 1].blankLinesBefore)
                } else {
                    append(.quote(quoted))
                }
                continue
            }
            if let item = listItem(line) {
                flushParagraph()
                append(item)
                continue
            }
            paragraph.append(keepsLines ? line : trimmed)
        }
        flushParagraph()
        return blocks
    }

    /// The `|---|---|` line under a table's header.
    private static func isTableSeparator(_ line: String) -> Bool {
        let row = line.trimmingCharacters(in: .whitespaces)
        return row.hasPrefix("|") && row.contains("-") && row.allSatisfy { "|-: ".contains($0) }
    }

    private static func stripComments(_ text: String) -> String {
        text.replacingOccurrences(of: #"<!--[\s\S]*?-->"#, with: "", options: .regularExpression)
    }

    private static func heading(_ line: String) -> MarkdownBlock? {
        let hashes = line.prefix { $0 == "#" }.count
        guard (1...6).contains(hashes), line.dropFirst(hashes).first == " " else { return nil }
        return .heading(hashes, String(line.dropFirst(hashes + 1)))
    }

    private static func listItem(_ line: String) -> MarkdownBlock? {
        let indent = line.prefix { $0 == " " || $0 == "\t" }.count / 2
        let body = line.trimmingCharacters(in: .whitespaces)
        for bullet in ["- ", "* ", "+ "] where body.hasPrefix(bullet) {
            let rest = String(body.dropFirst(2))
            for (box, checked) in [("[ ] ", false), ("[x] ", true), ("[X] ", true)] where rest.hasPrefix(box) {
                return .listItem(indent: indent, marker: .checkbox(checked), text: String(rest.dropFirst(4)))
            }
            return .listItem(indent: indent, marker: .bullet, text: rest)
        }
        let digits = body.prefix { $0.isNumber }
        if !digits.isEmpty, let number = Int(digits), body.dropFirst(digits.count).hasPrefix(". ") {
            return .listItem(indent: indent, marker: .number(number), text: String(body.dropFirst(digits.count + 2)))
        }
        return nil
    }

    private static func cells(_ row: String) -> [String] {
        // `\|` is a bar of the cell's own text: set aside while the row is cut.
        var content = Substring(row.replacingOccurrences(of: #"\|"#, with: "\0"))
        if content.hasPrefix("|") { content = content.dropFirst() }
        if content.hasSuffix("|") { content = content.dropLast() }
        return content.split(separator: "|", omittingEmptySubsequences: false)
            .map { $0.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: "\0", with: "|") }
    }
}

/// A part of an agent's message as the chat draws it: its text up to the next table, code block, quote or rule,
/// headings and lists included, or one of those blocks.
enum MarkdownMessagePiece {
    case text([MarkdownBlock.Placed], AttributedString)
    case block(MarkdownBlock)

    /// The pieces of `text`. `previous` are the message's before it grew: what did not change is not rendered again.
    static func pieces(of text: String, previous: [MarkdownMessagePiece] = []) -> [MarkdownMessagePiece] {
        let placed = MarkdownBlock.parseMessage(text)
        // Nothing but paragraphs: the message whole, as it was written.
        let isPlain = placed.allSatisfy { if case .paragraph = $0.block { true } else { false } }
        if isPlain { return [.text(placed, inline(text))] }

        var pieces: [MarkdownMessagePiece] = []
        var run: [MarkdownBlock.Placed] = []
        func flush() {
            guard !run.isEmpty else { return }
            if pieces.count < previous.count, case .text(run, _) = previous[pieces.count] {
                pieces.append(previous[pieces.count])
            } else {
                pieces.append(.text(run, rendered(run)))
            }
            run = []
        }
        for item in placed {
            switch item.block {
            case .paragraph, .heading, .listItem:
                run.append(item)
            case .quote, .code, .table, .rule:
                flush()
                pieces.append(.block(item.block))
            }
        }
        flush()
        return pieces
    }

    private static func rendered(_ run: [MarkdownBlock.Placed]) -> AttributedString {
        var out = AttributedString()
        for (index, item) in run.enumerated() {
            if index > 0 {
                // A heading belongs to what follows, even with no blank line in the source.
                let blanks: Int
                if case .heading = item.block {
                    blanks = 1
                } else if case .heading = run[index - 1].block {
                    blanks = 0
                } else {
                    blanks = item.blankLinesBefore
                }
                out += AttributedString(String(repeating: "\n", count: blanks + 1))
            }
            switch item.block {
            case .heading(let level, let text):
                var heading = inline(text)
                heading.font = headingFont(level)
                out += heading
            case .listItem(let indent, let marker, let text):
                let sign = switch marker {
                case .bullet: "•"
                case .number(let value): "\(value)."
                case .checkbox(let checked): checked ? "☑\u{FE0E}" : "☐"
                }
                out += AttributedString(String(repeating: "    ", count: indent) + sign + " ") + inline(text)
            case .paragraph(let text):
                out += inline(text)
            case .quote, .code, .table, .rule:
                break
            }
        }
        return out
    }

    /// The chat's headings: told apart from the text without leaving its size.
    private static func headingFont(_ level: Int) -> Font {
        switch level {
        case 1: .title2.weight(.semibold)
        case 2: .title3.weight(.semibold)
        default: .body.weight(.semibold)
        }
    }

    private static func inline(_ text: String) -> AttributedString {
        MarkdownSanitizer.chatText(text) ?? AttributedString(text)
    }
}
