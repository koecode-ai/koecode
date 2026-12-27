// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The voice's table: what the voice says in each of its languages and the words it understands in an answer.
/// It is `spoken.json`, which the build phase «Generate the Texts» writes from the catalog's area `spoken`
/// (../assets/texts/source/spoken.<lang>.arb, README «The voice: `spoken`») into the bundle of the apps that
/// speak. The generated `Spoken` reads its phrases here; `VoiceLocalization` and `VoiceServicesAdapter` read the
/// words and the numbers.
///
/// The table is complete: the generator already applied the rule for a missing phrase (and a language without
/// words), so a lookup is the language's entry or the fallback, and nothing more.
nonisolated public struct SpokenTable: Decodable, Sendable {
    /// A language's words: what allows once, what cancels and what allows for good.
    public struct Words: Decodable, Sendable {
        public let affirmative: [String]
        public let negative: [String]
        public let always: [String]
    }

    /// The voice's languages, in the order in which an answer is tried in the languages other than the voice's.
    public let languages: [String]
    /// Every phrase as a code that is not a language of the voice says it.
    let fallback: [String: String]
    /// Every phrase in every language of the voice.
    let texts: [String: [String: String]]
    /// The words a language without its own, or a code that is not a language of the voice, understands.
    let fallbackWords: Words
    /// The words of each language that has them.
    let words: [String: Words]
    /// The words of the numbers 1 to 5 in every language, and the number each names.
    public let numbers: [String: Int]

    /// The table of the app's bundle, read once.
    public static let shared = SpokenTable.load(from: .main)

    static let empty = SpokenTable(languages: [], fallback: [:], texts: [:],
                                   fallbackWords: Words(affirmative: [], negative: [], always: []), words: [:], numbers: [:])

    /// Reads `spoken.json` from a bundle. The build puts it there and fails without it, so its absence is a
    /// broken build: a debug build stops, a release one stays silent rather than crash.
    static func load(from bundle: Bundle) -> SpokenTable {
        guard let url = bundle.url(forResource: "spoken", withExtension: "json") else {
            assertionFailure("spoken.json is not in the bundle: the build phase «Generate the Texts» writes it")
            return .empty
        }
        do {
            return try JSONDecoder().decode(SpokenTable.self, from: Data(contentsOf: url))
        } catch {
            assertionFailure("spoken.json cannot be read: \(error)")
            return .empty
        }
    }

    /// A phrase in a language, with its `{name}` arguments filled by name.
    public func text(_ key: String, language: String, arguments: [String: String] = [:]) -> String {
        guard let template = (texts[language] ?? fallback)[key] else {
            assertionFailure("\(key) is not in spoken.json")
            return ""
        }
        return Self.fill(template, arguments)
    }

    /// The words of a language: its own, or the fallback's when it has none.
    public func words(language: String) -> Words {
        words[language] ?? fallbackWords
    }

    /// Whether a language has words of its own.
    public func hasWords(language: String) -> Bool {
        words[language] != nil
    }

    /// Replaces each `{name}` of a template with its argument, in one pass, so an argument that holds braces is
    /// said as it is. The catalog gives a phrase no literal braces.
    static func fill(_ template: String, _ arguments: [String: String]) -> String {
        guard !arguments.isEmpty, template.contains("{") else { return template }
        var out = ""
        var rest = template[...]
        while let open = rest.firstIndex(of: "{"), let close = rest[open...].firstIndex(of: "}") {
            out += rest[..<open]
            let name = String(rest[rest.index(after: open)..<close])
            out += arguments[name] ?? String(rest[open...close])
            rest = rest[rest.index(after: close)...]
        }
        return out + rest
    }
}
