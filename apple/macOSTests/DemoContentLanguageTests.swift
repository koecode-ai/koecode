// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The screenshots' made-up content (Shared/Models/DemoText.swift, DemoContent.swift) speaks the
// app's language: English when the app runs in English, Spanish otherwise.

import Testing
@testable import KoeCode

@Suite("Demo content's language")
struct DemoContentLanguageTests {

    @Test("English when the app's preferred localization is English, of any region")
    func english() {
        #expect(DemoText.speaksEnglish(["en"]))
        #expect(DemoText.speaksEnglish(["en-GB", "es"]))
    }

    @Test("Spanish otherwise, and when the app has no localization")
    func spanish() {
        #expect(!DemoText.speaksEnglish(["es"]))
        #expect(!DemoText.speaksEnglish(["es", "en"]))
        #expect(!DemoText.speaksEnglish([]))
    }

    @Test("Each text in the app's language")
    func text() {
        let expected = DemoText.english ? "Recipes" : "Recetas"
        #expect(DemoText.Names.recipes == expected)
        #expect(DemoContent.projects.first?.name == expected)
    }
}
