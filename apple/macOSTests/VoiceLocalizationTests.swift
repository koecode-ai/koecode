// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tests for detecting permission answers given by voice.

import Testing
@testable import KoeCode

struct VoiceLocalizationTests {

    enum Answer { case allow, always, deny, unknown }

    static let phrases: [(String, String?, Answer)] = [
        ("siempre", "es", .always),
        ("siempre", nil, .always),
        ("sí siempre", "es", .always),
        ("siempre por favor", "es", .always),
        ("permitir", "es", .allow),
        ("cancelar", "es", .deny),
        ("Permitir", "es", .allow),
        ("SIEMPRE", "es", .always),
        ("Cancelar", "es", .deny),
        ("permitir.", "es", .allow),
        ("siempre!", "es", .always),
        ("por supuesto", "es", .allow),
        ("para siempre", "es", .always),
        ("allow", "en", .allow),
        ("permitir", "en", .allow),
        ("always", "en", .always),
        ("sempre", "it", .always),
        ("oui", "fr", .allow),
        ("banana", "es", .unknown)
    ]

    @Test(arguments: phrases)
    func permissionAnswer(text: String, language: String?, expected: Answer) {
        let response = VoiceLocalization.detectPermissionResponse(text, language: language)
        #expect(response.affirmative == (expected == .allow))
        #expect(response.negative == (expected == .deny))
        #expect(response.always == (expected == .always))
    }

    @Test func keywordsNeedWordBoundaries() {
        #expect(!VoiceLocalization.isAffirmative("siempre", language: "it"))
        #expect(!VoiceLocalization.isNegative("bueno", language: "es"))
    }
}
