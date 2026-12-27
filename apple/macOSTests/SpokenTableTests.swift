// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tests for the voice's table, spoken.json, which the build generates from the catalog into the app's
// bundle, and for the generated Spoken that reads it.

import Foundation
import Testing
@testable import KoeCode

struct SpokenTableTests {

    @Test func theBundleHasTheVoicesTable() {
        let table = SpokenTable.shared
        #expect(table.languages.contains("en"))
        #expect(table.languages.contains("es"))
        #expect(table.hasWords(language: "es"))
        #expect(!table.numbers.isEmpty)
    }

    @Test func aPhraseIsSaidInTheVoicesLanguageWithItsArguments() {
        #expect(Spoken.permissionReadDetail(detail: "main.swift", language: "es") == "Necesito permiso para leer main.swift.")
        #expect(Spoken.permissionReadDetail(detail: "main.swift", language: "en") == "I need permission to read main.swift.")
        #expect(Spoken.permissionOther(tool: "TodoWrite", language: "fr") == "J'ai besoin de permission pour TodoWrite.")
    }

    @Test func anUnknownCodeSaysTheFallback() {
        #expect(Spoken.speakNow(language: "xx") == Spoken.speakNow(language: "en"))
        // The test phrase says it is in English, so its fallback is the digits.
        #expect(Spoken.testPhrase(language: "xx") == "1, 2, 3, 4, 5, 6, 7, 8, 9, 10.")
    }

    @Test func aLanguageWithoutWordsHearsTheEnglishOnes() {
        let english = SpokenTable.shared.words(language: "en")
        #expect(!SpokenTable.shared.hasWords(language: "xx"))
        #expect(SpokenTable.shared.words(language: "xx").affirmative == english.affirmative)
        #expect(SpokenTable.shared.words(language: "xx").always == english.always)
    }

    @Test func theNumbersOfEveryLanguage() {
        #expect(SpokenTable.shared.numbers["three"] == 3)
        #expect(SpokenTable.shared.numbers["cuatro"] == 4)
        #expect(SpokenTable.shared.numbers["五"] == 5)
    }

    @Test func argumentsAreFilledByNameInOnePass() {
        #expect(SpokenTable.fill("{tool}: {detail}.", ["detail": "{tool}", "tool": "Bash"]) == "Bash: {tool}.")
        #expect(SpokenTable.fill("{detail}を読む", ["detail": "a.txt"]) == "a.txtを読む")
        #expect(SpokenTable.fill("no arguments", [:]) == "no arguments")
    }
}
