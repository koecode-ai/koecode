// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The interface tables as the build put them in the app bundle: «Generate the Texts» writes
/// `en.lproj` and `es.lproj/Localizable.strings` and `Localizable.stringsdict` from `../assets/texts`,
/// whose `texts check` owns the catalog's rules. These tests read the bundle's tables in each language,
/// as the app does in it, and check what only the app can: that Foundation picks each plural's form from
/// the generated stringsdict and puts each argument in its place.
final class TextTablesTests: XCTestCase {
    /// The app bundle's tables of `language`.
    private func bundle(_ language: String) throws -> Bundle {
        let path = try XCTUnwrap(Bundle.main.path(forResource: language, ofType: "lproj"),
                                 "the app bundle has no \(language).lproj: the build phase «Generate the Texts» did not run")
        return try XCTUnwrap(Bundle(path: path))
    }

    /// The text of `key` in `language`, formatted with `arguments` as `L10n` formats it.
    private func text(_ key: String, _ language: String, _ arguments: CVarArg...) throws -> String {
        try text(key, language, arguments: arguments)
    }

    private func text(_ key: String, _ language: String, arguments: [CVarArg]) throws -> String {
        let format = try bundle(language).localizedString(forKey: key, value: "\u{1}", table: nil)
        XCTAssertNotEqual(format, "\u{1}", "\(key) is not in the \(language) table")
        return String(format: format, arguments: arguments)
    }

    /// The arguments a plural takes before its count, in the order of their declaration.
    private let argumentsBeforeTheCount: [String: [CVarArg]] = [
        "plan_pieces_progress": [0],
        "plan_step_criteria_met": [0],
        "plan_steps_in_blocks": [40],
        "plan_steps_settled": [0],
        "thread_turn_meta": ["9:33–9:37", "4 min"],
    ]

    /// Every plural of the catalog that reaches the Mac, with its text for 1 and for 5 in each language.
    private let plurals: [String: (en: (String, String), es: (String, String))] = [
        "autonomy_log_context_folded": (("… 1 line unchanged", "… 5 lines unchanged"),
                                        ("… 1 línea sin cambios", "… 5 líneas sin cambios")),
        "git_scope_staged_outside": (("1 staged outside scope", "5 staged outside scope"),
                                     ("1 staged fuera del scope", "5 staged fuera del scope")),
        "lines_more": (("... 1 more line", "... 5 more lines"), ("... 1 línea más", "... 5 líneas más")),
        "plan_contract_criteria": (("It has 1 criterion.", "It has 5 criteria."), ("Es 1 criterio.", "Son 5 criterios.")),
        "plan_correction_rounds": (("1 round of corrections", "5 rounds of corrections"),
                                   ("1 ronda de corrección", "5 rondas de corrección")),
        "plan_data_worktrees": (("Worktree", "Worktrees"), ("Worktree", "Worktrees")),
        "plan_findings_blocking": (("1 blocking", "5 blocking"), ("1 bloqueante", "5 bloqueantes")),
        "plan_findings_notes": (("1 note", "5 notes"), ("1 nota", "5 notas")),
        "plan_findings_preexisting": (("1 preexisting", "5 preexisting"), ("1 preexistente", "5 preexistentes")),
        "plan_open_plans": (("1 open plan", "5 open plans"), ("1 plan abierto", "5 planes abiertos")),
        "plan_pieces_progress": (("0 of 1 piece", "0 of 5 pieces"), ("0 de 1 pieza", "0 de 5 piezas")),
        "plan_spend_agents": (("1 agent", "5 agents"), ("1 agente", "5 agentes")),
        "plan_step_criteria_met": (("0 of 1 criterion", "0 of 5 criteria"), ("0 de 1 criterio", "0 de 5 criterios")),
        "plan_steps_in_blocks": (("40 in 1 block", "40 in 5 blocks"), ("40 en 1 bloque", "40 en 5 bloques")),
        "plan_steps_settled": (("0 of 1 step", "0 of 5 steps"), ("0 de 1 paso", "0 de 5 pasos")),
        "plan_waits_person_count": (("1 waits for you", "5 wait for you"), ("1 te espera", "5 te esperan")),
        "processes_running": (("1 process running", "5 processes running"),
                              ("1 proceso en marcha", "5 procesos en marcha")),
        "queue_count": (("1 message waiting", "5 messages waiting"), ("1 mensaje esperando", "5 mensajes esperando")),
        "session_count": (("1 session", "5 sessions"), ("1 sesión", "5 sesiones")),
        "subagent_tool_count": (("1 tool", "5 tools"), ("1 herramienta", "5 herramientas")),
        "thread_group_and_searched_times": (("and searched once", "and searched 5 times"),
                                            ("y buscó una vez", "y buscó 5 veces")),
        "thread_group_files": (("1 file", "5 files"), ("1 archivo", "5 archivos")),
        "thread_group_searches": (("1 search", "5 searches"), ("1 búsqueda", "5 búsquedas")),
        "thread_group_read": (("Read 1 file", "Read 5 files"), ("Leyó 1 archivo", "Leyó 5 archivos")),
        "thread_group_searched_times": (("Searched once", "Searched 5 times"), ("Buscó una vez", "Buscó 5 veces")),
        "thread_output_last_lines": (("Last line", "Last 5 lines"), ("Última línea", "Últimas 5 líneas")),
        "thread_turn_meta": (("9:33–9:37 · 4 min · 1 step", "9:33–9:37 · 4 min · 5 steps"),
                             ("9:33–9:37 · 4 min · 1 paso", "9:33–9:37 · 4 min · 5 pasos")),
    ]

    func testThePluralsAreTheStringsdictsOfTheBundle() throws {
        for language in ["en", "es"] {
            let url = try XCTUnwrap(try bundle(language).url(forResource: "Localizable", withExtension: "stringsdict"),
                                    "no \(language).lproj/Localizable.stringsdict in the app bundle")
            let dict = try XCTUnwrap(
                PropertyListSerialization.propertyList(from: Data(contentsOf: url), format: nil) as? [String: Any])
            XCTAssertEqual(Set(dict.keys), Set(plurals.keys), "the plurals of \(language)")
        }
    }

    func testEachPluralPicksItsFormInEnglishAndSpanish() throws {
        for (key, forms) in plurals {
            let before = argumentsBeforeTheCount[key] ?? []
            XCTAssertEqual(try text(key, "en", arguments: before + [1]), forms.en.0, key)
            XCTAssertEqual(try text(key, "en", arguments: before + [5]), forms.en.1, key)
            XCTAssertEqual(try text(key, "es", arguments: before + [1]), forms.es.0, key)
            XCTAssertEqual(try text(key, "es", arguments: before + [5]), forms.es.1, key)
        }
    }

    /// The generated accessor gives the text of the app's language with the form of its count.
    func testTheAccessorOfAPlural() {
        let one = L10n.sessionCount(count: 1), five = L10n.sessionCount(count: 5)
        XCTAssertNotEqual(one, five)
        XCTAssertTrue(one.contains("1") && five.contains("5"), "\(one) / \(five)")
        XCTAssertFalse(one.contains("%") || five.contains("%"), "\(one) / \(five)")
    }

    /// Two arguments land where each language puts them, by their position in the format.
    func testArgumentsLandInTheirPlace() throws {
        XCTAssertEqual(try text("knowledge_changed_by_session", "en", "today", "Koe"),
                       "Changed today by the session “Koe”")
        XCTAssertEqual(try text("knowledge_changed_by_session", "es", "hoy", "Koe"),
                       "Cambiada hoy por la sesión «Koe»")
        XCTAssertEqual(try text("plan_step_criteria_met", "en", 2, 3), "2 of 3 criteria")
    }

    /// A text with arguments keeps a literal percent sign; one without them shows it as written.
    func testPercentSigns() throws {
        XCTAssertEqual(try text("subscription_percent", "en", 42), "42%")
        XCTAssertFalse(try text("files_zoom_actual_size", "en").contains("%%"))
    }
}
