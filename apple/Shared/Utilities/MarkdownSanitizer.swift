// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import SwiftUI

nonisolated enum MarkdownSanitizer {
    /// Compiled once: both patterns are constant, and compiling them on every bubble render is
    /// slow.
    private static let speechTagRegex = try! NSRegularExpression(pattern: #"<(/?[A-Za-z][^<>]*)>"#)
    private static let angleBracketRegex = try! NSRegularExpression(pattern: #"<(?=[A-Za-z/!])"#)

    /// Parses `text` as markdown after escaping `<tag>`-like substrings so
    /// the CommonMark parser doesn't mark them as raw inline HTML. SwiftUI's
    /// `Text(AttributedString)` hides runs with the `inlineHTML` intent, so
    /// without this step anything the model writes inside angle brackets —
    /// and occasionally text that follows — is silently dropped from the
    /// rendered bubble.
    static func renderMarkdown(_ text: String) -> AttributedString? {
        let escaped = escapeAngleBrackets(text)
        return try? AttributedString(
            markdown: escaped,
            options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)
        )
    }

    static func chatText(_ text: String, inBubble: Bool = false) -> AttributedString? {
        guard var rendered = renderMarkdown(text) else { return nil }
        for run in rendered.runs where run.inlinePresentationIntent?.contains(.code) == true {
            rendered[run.range].backgroundColor = inBubble ? Color.black.opacity(0.2) : Color.primary.opacity(0.1)
        }
        return rendered
    }

    /// Strips tag-like `<...>` substrings from text bound for a TTS engine.
    /// AVSpeechSynthesizer on macOS/iOS stops synthesis when it encounters
    /// `<tag>`-style content, so the voice cuts off at the first bracket.
    /// Removing the brackets preserves the tag name so the sentence still
    /// reads naturally.
    static func stripTagsForSpeech(_ text: String) -> String {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        return speechTagRegex.stringByReplacingMatches(in: text, range: range, withTemplate: "$1")
    }

    private static func escapeAngleBrackets(_ text: String) -> String {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        return angleBracketRegex.stringByReplacingMatches(in: text, range: range, withTemplate: #"\\<"#)
    }

    // MARK: - Plain text

    /// The agent's markdown as plain text, keeping every word. The same rule as
    /// Android's `MarkdownText.plain`:
    /// - no `**`, `__`, `*`, `_` or `~~` around emphasis;
    /// - no `#` before a heading, no bullet or number before a list item (nor its `[ ]`), no `>` before a quote;
    /// - no backticks or code fences, the code kept;
    /// - a link's or an image's text without its address;
    /// - a table's cells joined by commas, its separator row and rule lines (`---`) gone.
    ///
    /// What is not markdown is left as it is (`snake_case`, `2 * 3`, a lone asterisk), and each
    /// line stays a line. It is for the agent's words only: the voice reads the app's own
    /// phrases as written. A view showing an agent message on one line must use this rule too,
    /// with the lines joined.
    static func plainText(_ text: String) -> String {
        var code: [String] = []
        var lines: [String] = []
        var fence: String?
        for line in text.components(separatedBy: "\n") {
            let marker = fenceMarker(line)
            if let open = fence, let marker, marker.hasPrefix(open) {
                fence = nil
            } else if fence != nil {
                lines.append(keep(line, in: &code))
            } else if let marker {
                fence = marker
            } else if let plain = plainLine(line, code: &code) {
                lines.append(plain)
            }
        }
        return replacing(PlainRegex.kept, in: lines.joined(separator: "\n")) { match, source in
            Int(group(1, of: match, in: source)).map { code[$0] } ?? ""
        }
    }

    /// One line outside a code block without its markdown; nil for a line that is only markup (a rule).
    private static func plainLine(_ line: String, code: inout [String]) -> String? {
        if matchesWhole(PlainRegex.rule, line) || matchesWhole(PlainRegex.tableSeparator, line) { return nil }
        var out = replacing(PlainRegex.code, in: line) { match, source in
            keep(group(2, of: match, in: source), in: &code)
        }
        out = replacing(PlainRegex.heading, in: out, template: "$1")
        out = replacing(PlainRegex.quote, in: out, template: "")
        out = replacing(PlainRegex.item, in: out, template: "")
        if matchesWhole(PlainRegex.tableRow, out) {
            var row = out.trimmingCharacters(in: .whitespacesAndNewlines)
            if row.hasPrefix("|") { row.removeFirst() }
            if row.hasSuffix("|") { row.removeLast() }
            out = row.components(separatedBy: "|")
                .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
                .filter { !$0.isEmpty }
                .joined(separator: ", ")
        }
        out = replacing(PlainRegex.image, in: out, template: "$1")
        out = replacing(PlainRegex.link, in: out, template: "$1")
        // Twice: emphasis inside emphasis («**muy _importante_**»).
        for _ in 0..<2 {
            out = replacing(PlainRegex.strong, in: out, template: "$2")
            out = replacing(PlainRegex.strike, in: out, template: "$1")
            out = replacing(PlainRegex.emphasisStar, in: out, template: "$1")
            out = replacing(PlainRegex.emphasisUnderscore, in: out, template: "$1")
        }
        return out
    }

    /// `code` set aside, so nothing in it reads as markdown; `plainText` puts it back at the end.
    private static func keep(_ code: String, in kept: inout [String]) -> String {
        kept.append(code)
        return "\u{0}\(kept.count - 1)\u{0}"
    }

    /// The fence a line opens or closes (its backticks or tildes), or nil.
    static func fenceMarker(_ line: String) -> String? {
        guard let match = wholeMatch(PlainRegex.fence, line) else { return nil }
        let backticks = group(1, of: match, in: line)
        return backticks.isEmpty ? group(2, of: match, in: line) : backticks
    }

    private enum PlainRegex {
        static let kept = regex(#"\x{0}(\d+)\x{0}"#)
        // A backtick fence's info string has no backtick (CommonMark): «```npm test```» is inline code, not a fence.
        static let fence = whole(#"\s*(?:(`{3,})[^`]*|(~{3,}).*)"#)
        static let code = regex(#"(`+)(.+?)\1"#)
        static let heading = regex(#"^\s{0,3}#{1,6}\s+(.*?)(\s+#+)?\s*$"#)
        static let quote = regex(#"^\s*(>\s?)+"#)
        static let item = regex(#"^\s*([-*+•]|\d{1,3}[.)])\s+(\[[ xX]\]\s+)?"#)
        static let rule = whole(#"\s*([-*_])(\s*\1){2,}\s*"#)
        static let tableRow = whole(#"\s*\|.*\|\s*"#)
        static let tableSeparator = whole(#"\s*\|?(\s*:?-+:?\s*\|)+(\s*:?-+:?\s*)?\|?\s*"#)
        static let image = regex(#"!\[([^\]]*)\]\([^)]*\)"#)
        static let link = regex(#"\[([^\]]+)\]\((?:[^()]|\([^)]*\))*\)"#)
        // Not inside a word, nor before an extension: «__init__.py», «2**10».
        static let strong = regex(#"(?<![\w*])(\*\*|__)(?=\S)(.+?)(?<=\S)\1(?![\w*]|\.\w)"#)
        static let strike = regex(#"~~(?=\S)(.+?)(?<=\S)~~"#)
        // Not in a path or a glob either: «src/*.kt».
        static let emphasisStar = regex(#"(?<![\w*/])\*(?=[^\s*/])([^*\n]*?[^\s*/])\*(?![\w*/]|\.\w)"#)
        static let emphasisUnderscore = regex(#"(?<![\w_])_(?=[^\s_])([^_\n]*?[^\s_])_(?![\w_]|\.\w)"#)

        private static func regex(_ pattern: String) -> NSRegularExpression {
            try! NSRegularExpression(pattern: pattern)
        }

        /// A pattern that must match the whole line (Kotlin's `matchEntire`).
        private static func whole(_ pattern: String) -> NSRegularExpression {
            regex(#"\A(?:"# + pattern + #")\z"#)
        }
    }

    private static func wholeMatch(_ regex: NSRegularExpression, _ text: String) -> NSTextCheckingResult? {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        return regex.firstMatch(in: text, range: range)
    }

    private static func matchesWhole(_ regex: NSRegularExpression, _ text: String) -> Bool {
        wholeMatch(regex, text) != nil
    }

    private static func group(_ index: Int, of match: NSTextCheckingResult, in text: String) -> String {
        guard let range = Range(match.range(at: index), in: text) else { return "" }
        return String(text[range])
    }

    private static func replacing(_ regex: NSRegularExpression, in text: String, template: String) -> String {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        return regex.stringByReplacingMatches(in: text, range: range, withTemplate: template)
    }

    private static func replacing(
        _ regex: NSRegularExpression,
        in text: String,
        with replacement: (NSTextCheckingResult, String) -> String
    ) -> String {
        let range = NSRange(text.startIndex..<text.endIndex, in: text)
        var out = ""
        var last = text.startIndex
        for match in regex.matches(in: text, range: range) {
            guard let matched = Range(match.range, in: text) else { continue }
            out += text[last..<matched.lowerBound]
            out += replacement(match, text)
            last = matched.upperBound
        }
        out += text[last...]
        return out
    }
}

/// Rendered Markdown of chat messages, keyed by message id and validated
/// against the text, so a bubble re-render (or a session switch back to a
/// chat) does not run `AttributedString(markdown:)` again. A message whose
/// text changes is re-rendered on its next lookup. Bounded by an `NSCache`,
/// which also drops entries under memory pressure.
final class MarkdownRenderCache {
    static let shared = MarkdownRenderCache()

    private final class Entry {
        let text: String
        /// nil when the text is not valid Markdown: callers fall back to plain text.
        let rendered: AttributedString?

        init(text: String, rendered: AttributedString?) {
            self.text = text
            self.rendered = rendered
        }
    }

    /// A message's pieces (`MarkdownMessagePiece`), kept as `Entry` is.
    private final class MessageEntry {
        let text: String
        let pieces: [MarkdownMessagePiece]

        init(text: String, pieces: [MarkdownMessagePiece]) {
            self.text = text
            self.pieces = pieces
        }
    }

    private let cache = NSCache<NSString, Entry>()
    private let messages = NSCache<NSString, MessageEntry>()

    private init() {
        // Several sessions' worth of visible messages; cost is the UTF-16 length.
        cache.countLimit = 4_000
        cache.totalCostLimit = 8_000_000
        messages.countLimit = 4_000
        messages.totalCostLimit = 8_000_000
    }

    /// The agent's message `id` in pieces; of one that grew, only what changed is rendered.
    func message(id: String, text: String) -> [MarkdownMessagePiece] {
        let key = id as NSString
        let previous = messages.object(forKey: key)
        if let previous, previous.text == text { return previous.pieces }
        let entry = MessageEntry(text: text, pieces: MarkdownMessagePiece.pieces(of: text, previous: previous?.pieces ?? []))
        messages.setObject(entry, forKey: key, cost: text.utf16.count)
        return entry.pieces
    }

    func attributedString(id: String, text: String, inBubble: Bool = false) -> AttributedString? {
        let key = (inBubble ? "bubble/" + id : id) as NSString
        if let entry = cache.object(forKey: key), entry.text == text {
            return entry.rendered
        }
        let entry = Entry(text: text, rendered: MarkdownSanitizer.chatText(text, inBubble: inBubble))
        cache.setObject(entry, forKey: key, cost: text.utf16.count)
        return entry.rendered
    }
}
