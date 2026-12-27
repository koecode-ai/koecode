// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// `EngineTextRenderer`, its rules and edge cases: every render fixes its
/// language, so the tests do not depend on the language of the Mac or of the test host.
final class EngineTextRendererTests: XCTestCase {
    private let renderer = EngineTextRenderer()
    private let es = Locale(identifier: "es")
    private let en = Locale(identifier: "en")

    private func text(_ code: String, _ args: [String: KoeValue]? = nil, _ fallback: String = "FALLBACK") -> TextType {
        TextType(code: code, args: args, text: fallback)
    }

    /// The real catalog plus codes no real text uses yet: `time_ms`, `text_list`, a repeated
    /// argument and a wrapper to nest without end.
    private func injected() throws -> EngineTextRenderer {
        let spanish = try XCTUnwrap(EngineTextCoverage.spanishTable(in: .main))
        let english = try XCTUnwrap(EngineTextCoverage.englishTable(in: .main))
        var catalog = EngineTextCatalog.generated
        catalog.spanishTemplates = spanish.merging([
            "test_since": "Desde {since}",
            "test_waiting": "Esperando {items}.",
            "test_twice": "{x} y otra vez {x}",
            "test_wrap": "<{inner}>",
        ]) { a, _ in a }
        catalog.englishTemplates = english.merging([
            "test_since": "Since {since}",
            "test_waiting": "Waiting for {items}.",
            "test_twice": "{x} and again {x}",
            "test_wrap": "[{inner}]",
        ]) { a, _ in a }
        catalog.arguments.merge([
            "test_since": [.init(name: "since", kind: .timeMs)],
            "test_waiting": [.init(name: "items", kind: .textList)],
            "test_twice": [.init(name: "x", kind: .string)],
            "test_wrap": [.init(name: "inner", kind: .text)],
        ]) { a, _ in a }
        return EngineTextRenderer(catalog: catalog)
    }

    private var actions: [TextType] {
        [text("permission_edit_file", nil, "Edit file"),
         text("permission_write_file", nil, "Write file"),
         text("permission_run_bash", nil, "Run bash command")]
    }

    // MARK: - Rendering in each language

    func testStringArgumentsInEachLanguage() {
        let t = text("update_available_notice", ["version": .string("0.4.0")], "Engine update available: 0.4.0")
        XCTAssertEqual(renderer.render(t, language: "en"), "Engine update available: 0.4.0")
        XCTAssertEqual(renderer.render(t, language: "es"), "Hay una actualización del motor: 0.4.0")
    }

    func testDurationFormattedForTheLanguage() {
        let t = text("agent_start_timeout", ["agent": .string("Codex"), "timeout": .int(30_000), "error": .string("context deadline exceeded")])
        let enOut = renderer.render(t, language: "en")
        let esOut = renderer.render(t, language: "es")
        XCTAssertEqual(enOut, "The Codex server did not answer within \(EngineTextRenderer.duration(30_000, locale: en)): context deadline exceeded")
        XCTAssertEqual(esOut, "El servidor de Codex no respondió en \(EngineTextRenderer.duration(30_000, locale: es)): context deadline exceeded")
        XCTAssertFalse(enOut.contains("30000") || esOut.contains("30000"))
        XCTAssertEqual(EngineTextRenderer.duration(90_000, locale: es).filter(\.isNumber), "130")
    }

    func testNestedTextsTranslatedInTheTemplatesOrder() {
        let t = text("plan_stop_cut_off", [
            "reason": text("permission_edit_file", nil, "Edit file").toValue(),
        ])
        XCTAssertEqual(renderer.render(t, language: "es"), "Su agente se interrumpió dos veces sin terminar el paso. La última vez: Editar archivo")
        XCTAssertEqual(renderer.render(t, language: "en"), "Its agent was interrupted twice without finishing the step. The last time: Edit file")
    }

    func testIntegersInPlainDigits() {
        let exited = text("agent_server_exited", ["agent": .string("Claude"), "exit_code": .int(137)])
        XCTAssertEqual(renderer.render(exited, language: "es"), "El servidor de Claude terminó (estado de salida 137)")
        XCTAssertEqual(renderer.render(exited, language: "en"), "The Claude server ended (exit status 137)")
        let blocked = text("alert_plan_step_stopped", [
            "number": .uint(1234), "title": .string("Sync"),
            "why": text("permission_write_file", nil, "Write file").toValue(),
        ])
        XCTAssertEqual(renderer.render(blocked, language: "es"), "El paso #1234 «Sync» está parado. Escribir archivo")
        XCTAssertEqual(renderer.render(blocked, language: "en"), "Step #1234 “Sync” is stopped. Write file")
    }

    func testTimeAndListFromAnInjectedCatalog() throws {
        let r = try injected()
        let since = text("test_since", ["since": .int(1_763_030_400_000)])
        let date = Date(timeIntervalSince1970: 1_763_030_400)
        let languages: [(String, Locale)] = [("es", es), ("en", en)]
        for (language, locale) in languages {
            let out = r.render(since, language: language)
            let expected = date.formatted(Date.FormatStyle(date: .abbreviated, time: .shortened).locale(locale))
            XCTAssertEqual(out, (language == "es" ? "Desde " : "Since ") + expected)
            XCTAssertTrue(out.contains("2025"), out)
            XCTAssertFalse(out.contains("1763030400000"), out)
        }
        XCTAssertTrue(r.render(since, language: "es").lowercased().contains("nov"))

        let waiting = text("test_waiting", ["items": TextType.listValue(actions)])
        XCTAssertEqual(r.render(waiting, language: "es"), "Esperando Editar archivo, Escribir archivo y Ejecutar comando bash.")
        XCTAssertEqual(r.render(waiting, language: "en"), "Waiting for Edit file, Write file, and Run bash command.")
    }

    func testDefaultLanguageIsTheAppsInterface() {
        let t = text("permission_write_file", nil, "Write file")
        XCTAssertEqual(EngineTextRenderer.defaultLanguage, Bundle.main.preferredLocalizations.first ?? "en")
        XCTAssertEqual(renderer.render(t), renderer.render(t, language: EngineTextRenderer.defaultLanguage))
        for spanish in ["es", "es-MX", "es_ES", "ES"] { XCTAssertTrue(EngineTextRenderer.isSpanish(spanish), spanish) }
        for other in ["en", "en-ES", "fr", "", "est"] { XCTAssertFalse(EngineTextRenderer.isSpanish(other), other) }
        XCTAssertEqual(renderer.render(t, language: "fr"), "Write file")
    }

    func testEngineTextDisplayIsTheDefaultRender() {
        let known = text("agent_server_exited", ["agent": .string("Claude"), "exit_code": .int(1)])
        let unknown = text("from_a_newer_engine", nil, "New")
        XCTAssertEqual(EngineText.display(known), renderer.render(known, language: EngineTextRenderer.defaultLanguage))
        XCTAssertEqual(EngineText.display(unknown), "New")
    }

    // MARK: - Arguments that do not fit the template

    func testMissingOrMistypedArgumentGivesText() {
        let missing = text("agent_server_exited", ["agent": .string("Claude")], "fallback missing")
        let mistyped = text("agent_server_exited", ["agent": .string("Claude"), "exit_code": .string("137")], "fallback mistyped")
        let noArgs = text("agent_server_exited", nil, "fallback none")
        for language in ["es", "en"] {
            XCTAssertEqual(renderer.render(missing, language: language), "fallback missing")
            XCTAssertEqual(renderer.render(mistyped, language: language), "fallback mistyped")
            XCTAssertEqual(renderer.render(noArgs, language: language), "fallback none")
        }
        let nestedNotAMap = text("plan_stop_cut_off", ["reason": .string("x")], "fb")
        XCTAssertEqual(renderer.render(nestedNotAMap, language: "es"), "fb")
    }

    func testExtraArgumentIsIgnored() {
        let t = text("agent_server_exited", ["agent": .string("Claude"), "exit_code": .int(2), "signal": .string("KILL")])
        XCTAssertEqual(renderer.render(t, language: "es"), "El servidor de Claude terminó (estado de salida 2)")
    }

    func testUnknownNestedShowsItsText() {
        let t = text("plan_stop_cut_off", [
            "reason": text("plan_step_from_the_future", nil, "Review").toValue(),
        ])
        XCTAssertEqual(renderer.render(t, language: "es"), "Su agente se interrumpió dos veces sin terminar el paso. La última vez: Review")
    }

    func testValuesAreNotReadAgainAsPlaceholders() {
        let t = text("agent_not_found", ["agent": .string("{command}"), "command": .string("{agent} }{")])
        XCTAssertEqual(renderer.render(t, language: "en"), "{command}'s {agent} }{ command was not found")
        XCTAssertEqual(renderer.render(t, language: "es"), "No se encontró el comando {agent} }{ de {command}")
    }

    func testUnknownCodeGivesTextInBothLanguages() {
        let t = text("update_error_from_a_newer_engine", ["version": .string("9.1.0")], "Update 9.1.0 failed")
        XCTAssertEqual(renderer.render(t, language: "es"), "Update 9.1.0 failed")
        XCTAssertEqual(renderer.render(t, language: "en"), "Update 9.1.0 failed")
    }

    // MARK: - Edge cases

    func testRegionDoesNotMixLanguages() throws {
        let r = try injected()
        let waiting = text("test_waiting", ["items": TextType.listValue(actions)])
        XCTAssertEqual(r.render(waiting, language: "es-MX"), "Esperando Editar archivo, Escribir archivo y Ejecutar comando bash.")
        XCTAssertEqual(r.render(waiting, language: "en-ES"), "Waiting for Edit file, Write file, and Run bash command.")
        let timeout = text("agent_start_timeout", ["agent": .string("A"), "timeout": .int(5_000), "error": .string("e")])
        XCTAssertEqual(r.render(timeout, language: "en_ES"), r.render(timeout, language: "en"))
        XCTAssertEqual(r.render(timeout, language: "es_MX"), r.render(timeout, language: "es"))
    }

    func testDeepNestingStopsAtTheLimit() throws {
        let r = try injected()
        var t = text("permission_write_file", nil, "Write file")
        let levels = 12
        for i in stride(from: levels - 1, through: 0, by: -1) {
            t = text("test_wrap", ["inner": t.toValue()], "L\(i)")
        }
        let depth = EngineTextRenderer.maxDepth + 1
        XCTAssertEqual(r.render(t, language: "es"),
                       String(repeating: "<", count: depth) + "L\(depth)" + String(repeating: ">", count: depth))
    }

    func testLongListsStopAtTheLimit() throws {
        let r = try injected()
        let item = text("permission_write_file", nil, "Write file")
        let atLimit = text("test_waiting", ["items": TextType.listValue(Array(repeating: item, count: EngineTextRenderer.maxListItems))], "too many")
        let over = text("test_waiting", ["items": TextType.listValue(Array(repeating: item, count: EngineTextRenderer.maxListItems + 1))], "too many")
        XCTAssertTrue(r.render(atLimit, language: "es").hasPrefix("Esperando Escribir archivo, Escribir archivo"))
        XCTAssertEqual(r.render(over, language: "es"), "too many")
        let empty = text("test_waiting", ["items": .array([])], "none")
        XCTAssertFalse(r.render(empty, language: "en").contains("{"))
        let notTexts = text("test_waiting", ["items": .array([.string("a")])], "not texts")
        XCTAssertEqual(r.render(notTexts, language: "en"), "not texts")
    }

    func testExtremeDurations() {
        func timeout(_ ms: KoeValue) -> TextType {
            text("agent_start_timeout", ["agent": .string("A"), "timeout": ms, "error": .string("e")], "the text")
        }
        let twoDaysThreeHoursFourMinutes: Int64 = 183_840_000
        let samples: [Int64] = [0, 1, 250, 999, 1_000, 59_999, 3_600_000, twoDaysThreeHoursFourMinutes, Int64(Int32.max)]
        let languages: [(String, Locale)] = [("es", es), ("en", en)]
        for (language, locale) in languages {
            for ms in samples {
                let formatted = EngineTextRenderer.duration(ms, locale: locale)
                XCTAssertFalse(formatted.isEmpty, "\(ms) in \(language)")
                let out = renderer.render(timeout(.int(ms)), language: language)
                XCTAssertTrue(out.contains(formatted), "\(ms) in \(language): \(out)")
                XCTAssertNotEqual(out, "the text")
            }
            XCTAssertTrue(EngineTextRenderer.duration(250, locale: locale).contains("250"))
            let days = EngineTextRenderer.duration(twoDaysThreeHoursFourMinutes, locale: locale)
            XCTAssertEqual(days.filter { $0.isNumber }, "23", "at most the two largest units: \(days)")
            XCTAssertEqual(renderer.render(timeout(.int(-1)), language: language), "the text")
            XCTAssertEqual(renderer.render(timeout(.string("30s")), language: language), "the text")
        }
    }

    func testTimesOutOfRangeGiveText() throws {
        let r = try injected()
        for ms: KoeValue in [.int(-1), .int(EngineTextRenderer.maxTimeMs + 1), .int(.max), .uint(.max)] {
            XCTAssertEqual(r.render(text("test_since", ["since": ms], "the text"), language: "es"), "the text", "\(ms)")
        }
        XCTAssertNotEqual(r.render(text("test_since", ["since": .int(0)], "the text"), language: "es"), "the text")
        XCTAssertNotEqual(r.render(text("test_since", ["since": .int(EngineTextRenderer.maxTimeMs)], "the text"), language: "en"), "the text")
    }

    func testRepeatedArgumentFilledEverywhere() throws {
        let r = try injected()
        let t = text("test_twice", ["x": .string("hola")])
        XCTAssertEqual(r.render(t, language: "es"), "hola y otra vez hola")
        XCTAssertEqual(r.render(t, language: "en"), "hola and again hola")
    }

    func testCodesWithoutArgumentsAndTemplatesThatAreOneArgument() {
        XCTAssertEqual(renderer.render(text("permission_write_file", nil, "Write file"), language: "es"), "Escribir archivo")
        XCTAssertEqual(renderer.render(text("permission_write_file", nil, "Write file"), language: "en"), "Write file")
        let error = text("agent_error", ["message": .string("boom {x}")], "boom {x}")
        XCTAssertEqual(renderer.render(error, language: "es"), "boom {x}")
        XCTAssertEqual(renderer.render(error, language: "en"), "boom {x}")
        let empty = text("agent_error", ["message": .string("")], "the text")
        XCTAssertEqual(renderer.render(empty, language: "es"), "the text", "never an empty string when text is not")
    }

    func testMissingOrMalformedSpanishAtRunTimeGivesText() throws {
        let t = text("permission_write_file", nil, "Write file")
        var catalog = EngineTextCatalog.generated
        catalog.spanishTemplates = [:]
        XCTAssertEqual(EngineTextRenderer(catalog: catalog).render(t, language: "es"), "Write file")
        catalog.spanishTemplates = ["permission_write_file": "Escribir archivo {"]
        XCTAssertEqual(EngineTextRenderer(catalog: catalog).render(t, language: "es"), "Write file")
        catalog.spanishTemplates = ["permission_write_file": "Escribir archivo {other}"]
        XCTAssertEqual(EngineTextRenderer(catalog: catalog).render(t, language: "es"), "Write file")

        let empty = FileManager.default.temporaryDirectory.appendingPathComponent("EngineTextRendererTests-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: empty, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: empty) }
        let bare = try XCTUnwrap(Bundle(path: empty.path))
        XCTAssertEqual(EngineTextRenderer(bundle: bare).render(t, language: "es"), "Write file")
        XCTAssertEqual(EngineTextRenderer(bundle: bare).render(t, language: "en"), "Write file")
    }

    func testTemplateParser() {
        XCTAssertEqual(EngineTextRenderer.placeholders(in: "{a} y {b_2} y {a}"), ["a", "b_2", "a"])
        XCTAssertEqual(EngineTextRenderer.placeholders(in: "sin nada"), [])
        for bad in ["{a", "a}", "{}", "{A}", "{a b}", "{{a}}", "{a-b}"] {
            XCTAssertNil(EngineTextRenderer.placeholders(in: bad), bad)
        }
    }

    // MARK: - One way from a Text to a visible string

    /// Only `EngineText.display` turns a `Text` into a string in the app: the renderer and the
    /// catalog's English are read nowhere else in `macOS/` and `Shared/`.
    func testEngineTextDisplayIsTheOnlyPathFromATextToAString() throws {
        // Both sides through resolvingSymlinksInPath: in a copy under /var (a temporary folder), #filePath
        // says /var while the enumerator says /private/var, and the relative paths would come out cut.
        let app = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .resolvingSymlinksInPath()
        let allowed: Set<String> = ["Shared/Engine/EngineText.swift"]
        let needles = ["EngineTextRenderer", "englishTemplates", "CatalogText(", ".catalog."]
        var offenders: [String] = []
        for folder in ["macOS", "Shared"] {
            let root = app.appendingPathComponent(folder)
            let files = try XCTUnwrap(FileManager.default.enumerator(at: root, includingPropertiesForKeys: nil))
            for case let url as URL in files where url.pathExtension == "swift" {
                let relative = String(url.resolvingSymlinksInPath().path.dropFirst(app.path.count + 1))
                guard !relative.hasPrefix("Shared/Texts/"), !allowed.contains(relative) else { continue }
                let source = try String(contentsOf: url, encoding: .utf8)
                for needle in needles where source.contains(needle) { offenders.append("\(relative): \(needle)") }
            }
        }
        XCTAssertEqual(offenders, [], "a Text must reach the screen through EngineText.display")
    }
}
