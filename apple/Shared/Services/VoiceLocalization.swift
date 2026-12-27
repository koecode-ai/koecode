// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the voice says and understands, shared between iOS and macOS. The phrases and the words are not here:
// they are written once in the catalog's area `spoken` (../assets/texts/source/spoken.<lang>.arb) and read
// from the table the build puts into the bundle, through the generated `Spoken` and `SpokenTable`.

import Foundation

/// The languages of the voice.
public enum VoiceLanguage: String, CaseIterable {
    case bulgarian = "bg"
    case croatian = "hr"
    case czech = "cs"
    case danish = "da"
    case dutch = "nl"
    case english = "en"
    case estonian = "et"
    case finnish = "fi"
    case french = "fr"
    case german = "de"
    case greek = "el"
    case hungarian = "hu"
    case italian = "it"
    case latvian = "lv"
    case lithuanian = "lt"
    case maltese = "mt"
    case polish = "pl"
    case portuguese = "pt"
    case romanian = "ro"
    case russian = "ru"
    case slovak = "sk"
    case slovenian = "sl"
    case spanish = "es"
    case swedish = "sv"
    case ukrainian = "uk"

    case catalan = "ca"
    case japanese = "ja"
    case korean = "ko"
    case chinese = "zh"

    public var displayName: String {
        switch self {
        case .bulgarian: return "Български"
        case .croatian: return "Hrvatski"
        case .czech: return "Čeština"
        case .danish: return "Dansk"
        case .dutch: return "Nederlands"
        case .english: return "English"
        case .estonian: return "Eesti"
        case .finnish: return "Suomi"
        case .french: return "Français"
        case .german: return "Deutsch"
        case .greek: return "Ελληνικά"
        case .hungarian: return "Magyar"
        case .italian: return "Italiano"
        case .latvian: return "Latviešu"
        case .lithuanian: return "Lietuvių"
        case .maltese: return "Malti"
        case .polish: return "Polski"
        case .portuguese: return "Português"
        case .romanian: return "Română"
        case .russian: return "Русский"
        case .slovak: return "Slovenčina"
        case .slovenian: return "Slovenščina"
        case .spanish: return "Español"
        case .swedish: return "Svenska"
        case .ukrainian: return "Українська"
        case .catalan: return "Català"
        case .japanese: return "日本語"
        case .korean: return "한국어"
        case .chinese: return "中文"
        }
    }
}

/// What the voice says and how it hears an answer. The phrases come from `Spoken` and the words from
/// `SpokenTable`, both generated from the catalog; how an answer is matched is this code.
public struct VoiceLocalization {

    // MARK: - Permission Messages

    /// The whole permission request the voice says: what the agent asks for, then the answers.
    /// - Parameters:
    ///   - tool: The tool's name (Read, Write, Edit, Bash, etc.)
    ///   - detail: What the request names, if anything (a file, a command, etc.)
    ///   - language: The voice's language code
    public static func permissionMessage(tool: String, detail: String?, language: String, allowAlways: Bool = true) -> String {
        let action = toolAction(tool: tool, detail: detail, language: language)
        let options = permissionOptions(language: language, allowAlways: allowAlways)
        return "\(action) \(options)"
    }

    /// What the agent asks for: the phrase of its tool, with what the request names when it names something.
    /// A tool without a phrase of its own is said by its name, as the agent gives it.
    private static func toolAction(tool: String, detail: String?, language: String) -> String {
        let detail = detail ?? ""
        func pick(_ bare: (String) -> String, _ named: (String, String) -> String) -> String {
            detail.isEmpty ? bare(language) : named(detail, language)
        }
        switch tool.lowercased() {
        case "read": return pick(Spoken.permissionRead, Spoken.permissionReadDetail)
        case "write": return pick(Spoken.permissionWrite, Spoken.permissionWriteDetail)
        case "edit": return pick(Spoken.permissionEdit, Spoken.permissionEditDetail)
        case "bash": return pick(Spoken.permissionBash, Spoken.permissionBashDetail)
        case "glob": return pick(Spoken.permissionGlob, Spoken.permissionGlobDetail)
        case "grep": return pick(Spoken.permissionGrep, Spoken.permissionGrepDetail)
        case "webfetch": return pick(Spoken.permissionWebfetch, Spoken.permissionWebfetchDetail)
        case "websearch": return pick(Spoken.permissionWebsearch, Spoken.permissionWebsearchDetail)
        case "task": return Spoken.permissionTask(language: language)
        default:
            return detail.isEmpty
                ? Spoken.permissionOther(tool: tool, language: language)
                : Spoken.permissionOtherDetail(tool: tool, detail: detail, language: language)
        }
    }

    /// The answers the voice offers after a permission request.
    /// - Parameter allowAlways: true offers «always» too; false only allow and cancel.
    public static func permissionOptions(language: String, allowAlways: Bool = true) -> String {
        allowAlways
            ? Spoken.permissionOptionsAlways(language: language)
            : Spoken.permissionOptions(language: language)
    }

    /// What the voice says when it did not understand the answer to a permission request.
    public static func permissionNotUnderstood(language: String, allowAlways: Bool = true) -> String {
        Spoken.permissionNotUnderstood(options: permissionOptions(language: language, allowAlways: allowAlways), language: language)
    }

    // MARK: - Permission Response Detection

    /// The words that allow once, in a language (`SpokenTable`: its own, or the fallback's).
    public static func affirmativeWords(language: String) -> [String] {
        SpokenTable.shared.words(language: language).affirmative
    }

    /// The words that cancel.
    public static func negativeWords(language: String) -> [String] {
        SpokenTable.shared.words(language: language).negative
    }

    /// The words that allow for good.
    public static func alwaysWords(language: String) -> [String] {
        SpokenTable.shared.words(language: language).always
    }

    // MARK: - Response Detection Helpers

    /// Whether the text has the keyword as whole words: a phrase («por supuesto») anywhere in the
    /// text, a single word among the text's words.
    private static func textMatchesKeyword(_ normalized: String, keyword: String) -> Bool {
        if normalized == keyword { return true }
        if keyword.contains(" ") {
            return normalized.contains(keyword)
        }
        // By whole words, or "siempre" would match "si".
        let textWords = normalized.components(separatedBy: .whitespaces)
        return textWords.contains(keyword)
    }

    public static func isAffirmative(_ text: String, language: String) -> Bool {
        let normalized = text.lowercased()
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: .punctuationCharacters)

        // "Always" is an answer of its own.
        if isAlways(text, language: language) {
            return false
        }

        let words = affirmativeWords(language: language)
        return words.contains { textMatchesKeyword(normalized, keyword: $0) }
    }

    public static func isNegative(_ text: String, language: String) -> Bool {
        let normalized = text.lowercased()
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: .punctuationCharacters)

        let words = negativeWords(language: language)
        return words.contains { textMatchesKeyword(normalized, keyword: $0) }
    }

    public static func isAlways(_ text: String, language: String) -> Bool {
        let normalized = text.lowercased()
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: .punctuationCharacters)

        let words = alwaysWords(language: language)
        return words.contains { textMatchesKeyword(normalized, keyword: $0) }
    }

    // MARK: - Session Messages

    /// What the voice says when the agent starts compacting its conversation.
    public static func compactingSession(language: String) -> String {
        Spoken.compactingSession(language: language)
    }

    // MARK: - Voice Test Prompts

    /// What the voice test says before listening.
    public static func speakNow(language: String) -> String {
        Spoken.speakNow(language: language)
    }

    /// What the voice test says to repeat what it heard.
    public static func voiceTestResponse(_ text: String, language: String) -> String {
        Spoken.testResponse(text: text, language: language)
    }

    // MARK: - Multi-language Detection

    /// The answer to a permission request, looking first in the current language.
    /// - Parameter language: The user's language ("es"); nil tries every language.
    public static func detectPermissionResponse(_ text: String, language: String? = nil) -> (affirmative: Bool, negative: Bool, always: Bool) {
        if let lang = language {
            if isAlways(text, language: lang) { return (false, false, true) }
            if isNegative(text, language: lang) { return (false, true, false) }
            if isAffirmative(text, language: lang) { return (true, false, false) }
        }

        // Then the other languages that have words, in the table's order.
        let table = SpokenTable.shared
        for code in table.languages where table.hasWords(language: code) {
            if code == language { continue }
            if isAlways(text, language: code) { return (false, false, true) }
            if isNegative(text, language: code) { return (false, true, false) }
            if isAffirmative(text, language: code) { return (true, false, false) }
        }
        return (false, false, false)
    }
}
