// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The language of the screenshots' made-up content: DemoContent.swift (iPhone, iPad and the Mac's
// view captures) and the Watch's (watchOS/Services/PhoneLink.swift), which does not build
// DemoContent. The demo speaks the app's language: English when the app runs in English
// (`-AppleLanguages (en)`: scripts/screenshots.sh --lang en, scripts/capture-views.sh's
// KOECODE_CAPTURE_LANGUAGE), Spanish otherwise. Debug builds only.

#if DEBUG
import Foundation

enum DemoText {
    static var english: Bool { speaksEnglish(Bundle.main.preferredLocalizations) }

    /// Whether the demo speaks English for the app's localizations, the preferred one first.
    static func speaksEnglish(_ localizations: [String]) -> Bool { localizations.first?.hasPrefix("en") == true }

    /// `es`, or `en` when the demo speaks English.
    static func text(_ es: String, en: String) -> String { english ? en : es }

    /// The engine's and the projects' and sessions' names.
    enum Names {
        static var mac: String { text("Estudio", en: "Studio") }
        static var iPhone: String { text("iPhone de Ana", en: "Ana's iPhone") }
        static var recipes: String { text("Recetas", en: "Recipes") }
        static var recipesApi: String { text("Recetas · API", en: "Recipes · API") }
        static var shop: String { text("Tienda online", en: "Online shop") }
        static var travel: String { text("Blog de viajes", en: "Travel blog") }
    }
}
#endif
