// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// `MarkdownSanitizer.plainText` with Android's `MarkdownTextTest` cases
// (android/core/text/src/test/kotlin/ai/koecode/text/MarkdownTextTest.kt):
// same inputs, same outputs. The marks go, every word stays.

import XCTest
@testable import KoeCode

final class MarkdownPlainTextTests: XCTestCase {
    private func plain(_ text: String) -> String { MarkdownSanitizer.plainText(text) }

    func testEmphasisLosesItsMarks() {
        XCTAssertEqual(
            plain("He revisado la rama y **está lista para integrar**. Solo falta que _la pruebes_ en el *Pixel*."),
            "He revisado la rama y está lista para integrar. Solo falta que la pruebes en el Pixel."
        )
        XCTAssertEqual(plain("Es **muy _importante_** y ~~ya no~~ vale."), "Es muy importante y ya no vale.")
        XCTAssertEqual(plain("__Hecho.__"), "Hecho.")
    }

    func testHeadingsBulletsNumbersAndQuotesLoseTheirMarksAndKeepTheirLines() {
        let koe = """
            ## Resumen del día
            Tienes tres sesiones abiertas:
            - **KoeCode**: trabajando en la voz.
            * Atlas, esperando tu respuesta.
            1. Primero, prueba el APK.
            2) Después, dime si lo integro.
            - [x] El chat
            - [ ] La voz
            > Ojo: el emulador sigue encendido.
            """
        XCTAssertEqual(
            plain(koe).components(separatedBy: "\n"),
            [
                "Resumen del día",
                "Tienes tres sesiones abiertas:",
                "KoeCode: trabajando en la voz.",
                "Atlas, esperando tu respuesta.",
                "Primero, prueba el APK.",
                "Después, dime si lo integro.",
                "El chat",
                "La voz",
                "Ojo: el emulador sigue encendido.",
            ]
        )
    }

    func testCodeKeepsItsTextWithoutBackticksOrFencesAndNothingInItReadsAsMarkdown() {
        XCTAssertEqual(plain("Cambié `parse_args` en `main.kt` y el test **pasa**."), "Cambié parse_args en main.kt y el test pasa.")
        XCTAssertEqual(plain("Usa ``a`b`` aquí."), "Usa a`b aquí.")
        XCTAssertEqual(plain("Mira `**esto**`: `x = 2 * 3`"), "Mira **esto**: x = 2 * 3")
        XCTAssertEqual(
            plain("Lánzalo así:\n```bash\n./gradlew test --tests '*Voice*'\n# no es un título\n```\nY ya está."),
            "Lánzalo así:\n./gradlew test --tests '*Voice*'\n# no es un título\nY ya está."
        )
    }

    func testCodeBetweenTripleBackticksOnOneLineIsInlineCodeNotAFence() {
        XCTAssertEqual(plain("```npm test```\nY luego **esto** y *aquello*."), "npm test\nY luego esto y aquello.")
    }

    func testACompactTableSeparatorAndALinkWithParenthesesReadWell() {
        XCTAssertEqual(plain("|a|b|\n|:-|:-:|\n|1|2|"), "a, b\n1, 2")
        XCTAssertEqual(plain("Mira [Foo](https://es.wikipedia.org/wiki/Foo_(bar))."), "Mira Foo.")
    }

    func testALinkOrAnImageKeepsItsTextNotItsAddress() {
        XCTAssertEqual(
            plain("Abrí [la tarea 19a5de80](https://koecode.app/tasks/19a5de80) y ![la captura del chat](shot.png)."),
            "Abrí la tarea 19a5de80 y la captura del chat."
        )
    }

    func testATableReadsAsItsCellsWithoutSeparatorsOrRules() {
        XCTAssertEqual(
            plain("| Rama | Estado |\n|---|:---:|\n| android/chat | **aprobada** |\n\n---\nPor encima."),
            "Rama, Estado\nandroid/chat, aprobada\n\nPor encima."
        )
    }

    func testWhatIsNotMarkdownIsLeftAsItIs() {
        let text = "snake_case_name, 2 * 3 * 4, a*b*c, el 50% de *, ~/KoeCode y si a < b > c, __init__.py, 2**10, src/**/*.kt y test/*.kt"
        XCTAssertEqual(plain(text), text)
        XCTAssertEqual(plain("*"), "*")
    }

    // MARK: - Edge cases

    func testBrokenMarkdownLosesNoText() {
        XCTAssertEqual(plain("Esto es **importante y sigue"), "Esto es **importante y sigue")
        XCTAssertEqual(plain("Así:\n```\nlet x = 1\n**no**"), "Así:\nlet x = 1\n**no**")
    }

    func testOnlyMarkupLeavesNothingToRead() {
        XCTAssertEqual(plain("---").trimmingCharacters(in: .whitespacesAndNewlines), "")
    }

    func testTagsInCodeAreKeptForTheSpeechStripper() {
        XCTAssertEqual(MarkdownSanitizer.stripTagsForSpeech(plain("Mira `<Button>` aquí.")), "Mira Button aquí.")
    }
}

/// What the voice hands the TTS of the agent's words: no markdown, the app's option numbers kept.
@MainActor
final class SpokenAgentTextTests: XCTestCase {
    private let sessionId = UUID()
    private var state: AppState!
    private var adapter: VoiceServicesAdapter!
    private var tts: MockTTSService!

    override func setUp() {
        super.setUp()
        state = AppState()
        state.upsertSession(SessionSnapshot(id: sessionId))
        state.activeSessionId = sessionId
        adapter = VoiceServicesAdapter(appState: state)
        tts = MockTTSService()
        adapter.speechOverride = tts
    }

    private var question: AskUserQuestionItem {
        AskUserQuestionItem(
            question: "¿Qué **base** usamos?",
            options: [AskUserQuestionOption(label: "*Postgres*"), AskUserQuestionOption(label: "`sqlite3`")]
        )
    }

    func testAReplyIsReadWithoutItsMarkdown() {
        let controller = adapter.controller(for: sessionId)
        adapter.voiceController(controller, execute: .speakResponse(
            text: "## Hecho\n**Listo**: mira <Button> en [main.swift](src/main.swift)."
        ))
        let spoken = MarkdownSanitizer.stripTagsForSpeech(tts.speakCalled ?? "")
        XCTAssertEqual(spoken.components(separatedBy: "\n"), ["Hecho", "Listo: mira Button en main.swift."])
    }

    func testAQuestionIsReadWithoutItsMarkdownKeepingTheOptionNumbers() {
        state.updateSession(sessionId) { $0.pendingAskUserQuestion = AskUserQuestionData(questions: [self.question]) }
        let controller = adapter.controller(for: sessionId)
        adapter.voiceController(controller, execute: .speakPermissionPrompt(tool: "AskUserQuestion", allowAlways: false))
        XCTAssertEqual(tts.speakCalled, "¿Qué base usamos?\n\n1. Postgres.\n\n2. sqlite3.")
    }

    func testASpokenAnswerMatchesTheLabelAsItWasRead() {
        XCTAssertEqual(VoiceServicesAdapter.matchOptionLabel("postgres", options: question.options), 0)
        XCTAssertEqual(VoiceServicesAdapter.matchOptionLabel("SQLite3.", options: question.options), 1)
    }

    func testTheAppsOwnPhrasesAreLeftAsWritten() {
        // With no TTS the adapter speaks in English. A tool name with underscores in the app's phrase stays as written.
        let phrase = VoiceLocalization.permissionMessage(tool: "mcp__koecode__list_tasks", detail: nil, language: "en", allowAlways: false)
        let controller = adapter.controller(for: sessionId)
        adapter.voiceController(controller, execute: .speakPermissionPrompt(tool: "mcp__koecode__list_tasks", allowAlways: false))
        XCTAssertEqual(tts.speakCalled, phrase)
    }
}
