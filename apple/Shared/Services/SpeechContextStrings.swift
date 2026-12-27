// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The contextual strings one utterance analyzer is biased towards. Two sources only: the localized permission words, while a
/// session waits for a permission, and the terms the session's engine gives in its
/// `voice_vocabulary`, in the engine's order. The app adds no term of its own: the engine
/// computes the list once for every client.
enum SpeechContextStrings {
    /// Apple's documented ceiling for `AnalysisContext.contextualStrings`, counting every tag.
    static let limit = 100

    /// The permission words of `language`: affirmative, negative and «always», as the voice
    /// matches them in `VoiceLocalization`.
    static func permissionWords(language: String) -> [String] {
        VoiceLocalization.affirmativeWords(language: language)
            + VoiceLocalization.negativeWords(language: language)
            + VoiceLocalization.alwaysWords(language: language)
    }

    /// The strings of the context: the permission words first, then the session's terms, with
    /// no two equal ignoring case and at most `limit`. Only terms are cut, from the end: the
    /// engine orders them from most to least important, and the permission words of every
    /// language fit within the limit on their own. Empty means no context at all.
    static func compose(permissionWords: [String], sessionTerms: [String]) -> [String] {
        var seen: Set<String> = []
        var strings: [String] = []
        for string in permissionWords + sessionTerms where strings.count < limit {
            if seen.insert(string.lowercased()).inserted {
                strings.append(string)
            }
        }
        return strings
    }
}
