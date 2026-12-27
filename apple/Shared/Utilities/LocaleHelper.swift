// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Language utilities shared between iOS and macOS

import Foundation

public struct LocaleHelper {

    public static var isSpanishSystem: Bool {
        let language = Locale.current.language.languageCode?.identifier ?? "en"
        return language == "es"
    }

    /// Guesses from common words whether the text is in Spanish.
    public static func isSpanishText(_ text: String) -> Bool {
        let spanishWords = [
            "el", "la", "los", "las", "un", "una", "de", "en", "que",
            "es", "por", "con", "para", "como", "pero", "más", "este",
            "esta", "esto", "ese", "esa", "eso", "aquí", "ahí", "allí"
        ]
        let lowercased = text.lowercased()
        return spanishWords.contains { word in
            lowercased.contains(" \(word) ") ||
            lowercased.hasPrefix("\(word) ") ||
            lowercased.hasSuffix(" \(word)")
        }
    }

    /// The speech language for the text: Spanish or English, whichever it seems to be in.
    public static func languageCodeForText(_ text: String) -> String {
        return isSpanishText(text) ? "es-ES" : "en-US"
    }

    /// The speech language for the system's language.
    public static var systemLanguageCode: String {
        return isSpanishSystem ? "es-ES" : "en-US"
    }
}
