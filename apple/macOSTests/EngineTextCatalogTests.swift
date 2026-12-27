// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The engine's texts table as the build put it in the app bundle: `Generate the Engine's Texts`
/// writes `en.lproj` and `es.lproj/EngineTexts.strings` from `../assets/texts` (whose `texts check`
/// owns the catalog's rules: every code with its text, the same arguments in every language).
struct EngineTextCoverage {
    /// The English table in `bundle`, code → template, or nil if the bundle does not carry it.
    static func englishTable(in bundle: Bundle) -> [String: String]? {
        table(language: "en", in: bundle)
    }

    /// The Spanish table in `bundle`, code → template, or nil if the bundle does not carry it.
    static func spanishTable(in bundle: Bundle) -> [String: String]? {
        table(language: "es", in: bundle)
    }

    /// The generated table of `language`, keyed by the code (the table's keys carry
    /// `EngineTextRenderer.keyPrefix`).
    static func table(language: String, in bundle: Bundle) -> [String: String]? {
        guard let url = bundle.url(forResource: EngineTextRenderer.table, withExtension: "strings",
                                   subdirectory: nil, localization: language),
              let data = try? Data(contentsOf: url),
              let plist = try? PropertyListSerialization.propertyList(from: data, format: nil) as? [String: String]
        else { return nil }
        var out: [String: String] = [:]
        for (key, template) in plist where key.hasPrefix(EngineTextRenderer.keyPrefix) {
            out[String(key.dropFirst(EngineTextRenderer.keyPrefix.count))] = template
        }
        return out
    }

    /// The codes of `knownCodes` without a template in `table`, sorted.
    static func missing(in table: [String: String], knownCodes: [String]) -> [String] {
        knownCodes.filter { table[$0] == nil }.sorted()
    }

    /// A value for every argument of a code, each one telling where it lands: the strings and
    /// nested texts are `⟦name⟧`, the integers distinct numbers. `expected` is what each one
    /// must show in the rendered string of `locale`.
    static func sampleArguments(
        _ arguments: [CatalogTextArgument], locale: Locale
    ) -> (args: [String: KoeValue], expected: [String]) {
        var args: [String: KoeValue] = [:]
        var expected: [String] = []
        for (i, argument) in arguments.enumerated() {
            let marker = "⟦\(argument.name)⟧"
            switch argument.kind {
            case .string:
                args[argument.name] = .string(marker)
                expected.append(marker)
            case .int:
                let n = Int64(7_654_300 + i)
                args[argument.name] = .int(n)
                expected.append(String(n))
            case .durationMs:
                let ms = Int64(3_723_000 + i * 60_000)
                args[argument.name] = .int(ms)
                expected.append(EngineTextRenderer.duration(ms, locale: locale))
            case .timeMs:
                let ms = Int64(1_780_000_000_000) + Int64(i) * 86_400_000
                args[argument.name] = .int(ms)
                expected.append(Date(timeIntervalSince1970: Double(ms) / 1000)
                    .formatted(Date.FormatStyle(date: .abbreviated, time: .shortened).locale(locale)))
            case .text:
                // A code no catalog has renders as its own text: the marker.
                args[argument.name] = TextType(code: "zz_not_a_code", text: marker).toValue()
                expected.append(marker)
            case .textList:
                let items = ["\(argument.name)_1", "\(argument.name)_2"].map { "⟦\($0)⟧" }
                args[argument.name] = TextType.listValue(items.map { TextType(code: "zz_not_a_code", text: $0) })
                expected += items
            }
        }
        return (args, expected)
    }
}

/// The table the build generated into the app bundle, and the renderer on it: every code has its
/// template in English and Spanish, and every argument lands in its place in both languages.
/// No engine, no socket; the language is fixed in every render.
final class EngineTextCatalogTests: XCTestCase {
    /// `../protocol/schema/koewire`, found from this file (apple/macOSTests → App → its parent).
    static let schemaDir: URL = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("protocol/schema/koewire", isDirectory: true)

    private func generatedTable(_ language: String) throws -> [String: String] {
        try XCTUnwrap(EngineTextCoverage.table(language: language, in: .main),
                      "\(language).lproj/EngineTexts.strings is not in the app bundle: the build phase «Generate the Engine's Texts» writes it")
    }

    // MARK: - The table in the bundle

    func testTheBundleCarriesATemplateForEveryCodeInEachLanguage() throws {
        for language in ["en", "es"] {
            let table = try generatedTable(language)
            let missing = EngineTextCoverage.missing(in: table, knownCodes: CatalogText.knownCodes)
            XCTAssertEqual(missing, [], "codes without their \(language) template in the bundle (assets/texts)")
        }
    }

    func testAMissingTemplateIsFound() throws {
        var table = try generatedTable("es")
        table["agent_not_found"] = nil
        XCTAssertEqual(EngineTextCoverage.missing(in: table, knownCodes: CatalogText.knownCodes), ["agent_not_found"])
    }

    /// The renderer reads the bundle's table, not one of its own: with no table, every text is
    /// the engine's `text`.
    func testTheRendererReadsTheBundlesTable() throws {
        let t = TextType(code: "permission_write_file", args: nil, text: "FALLBACK")
        let renderer = EngineTextRenderer()
        XCTAssertEqual(renderer.render(t, language: "en"), try generatedTable("en")["permission_write_file"])
        XCTAssertEqual(renderer.render(t, language: "es"), try generatedTable("es")["permission_write_file"])
    }

    // MARK: - Every argument in its place

    func testEveryCodeRendersEachArgumentInItsPlace() throws {
        let renderer = EngineTextRenderer()
        var problems: [String] = []
        for language in ["en", "es"] {
            let locale = Locale(identifier: language)
            for code in CatalogText.knownCodes {
                let declared = try XCTUnwrap(CatalogText.arguments[code], code)
                let sample = EngineTextCoverage.sampleArguments(declared, locale: locale)
                let text = TextType(code: code, args: sample.args.isEmpty ? nil : sample.args, text: "FALLBACK")
                guard let rendered = renderer.renderTemplate(text, language: language) else {
                    problems.append("\(code) in \(language): no template fits, the engine's text would show")
                    continue
                }
                for value in sample.expected where !rendered.contains(value) {
                    problems.append("\(code) in \(language): «\(value)» is not in «\(rendered)»")
                }
                if rendered.contains("{") || rendered.contains("}") {
                    problems.append("\(code) in \(language): a placeholder is left in «\(rendered)»")
                }
            }
        }
        XCTAssertEqual(problems, [], problems.joined(separator: "\n"))
    }

    // MARK: - The schema fixtures

    /// The `Text` a fixture of `../protocol/schema/koewire/fixtures` carries, read from its msgpack.
    private func fixtureText(_ name: String) throws -> TextType {
        let url = Self.schemaDir.appendingPathComponent("fixtures/\(name).msgpack")
        guard FileManager.default.fileExists(atPath: url.path) else {
            XCTFail("needs the schema fixture \(url.path): the repository's engine/ folder must sit next to apple/")
            throw CocoaError(.fileNoSuchFile)
        }
        let frame = try Frame.decode(Data(contentsOf: url))
        XCTAssertNil(frame.decodeError, "\(name): \(String(describing: frame.decodeError))")
        switch frame.message {
        case .engineNotice(let notice): return notice.message
        case .chatUpsert(let upsert): return try XCTUnwrap(upsert.item.error?.message, "\(name): no error message")
        case .rpcResult(let result): return try XCTUnwrap(result.error?.detail, "\(name): no error detail")
        default:
            XCTFail("\(name) is not an engine.notice, chat.upsert or rpc_result")
            throw CocoaError(.fileReadCorruptFile)
        }
    }

    func testTheSchemaFixturesRender() throws {
        let renderer = EngineTextRenderer()
        // A known code with only string arguments is the engine's text in en, Spanish in es.
        let notice = try fixtureText("engine.notice@info")
        XCTAssertEqual(renderer.render(notice, language: "en"), notice.text)
        XCTAssertEqual(renderer.render(notice, language: "es"), "Hay una actualización del motor: 0.4.0")

        // A duration formatted for the language.
        let timeout = try fixtureText("chat.upsert@error")
        let timeoutEN = renderer.render(timeout, language: "en")
        let timeoutES = renderer.render(timeout, language: "es")
        XCTAssertEqual(timeoutEN, "The Codex server did not answer within \(EngineTextRenderer.duration(30_000, locale: Locale(identifier: "en"))): context deadline exceeded")
        XCTAssertEqual(timeoutES, "El servidor de Codex no respondió en \(EngineTextRenderer.duration(30_000, locale: Locale(identifier: "es"))): context deadline exceeded")
        for s in [timeoutEN, timeoutES] {
            XCTAssertFalse(s.contains("30000"), s)
            XCTAssertTrue(s.contains("30"), s)
        }

        // An unknown code, or a known one whose arguments do not fit, gives exactly `text`.
        for name in ["rpc_result@error_detail_unknown", "rpc_result@error_detail"] {
            let text = try fixtureText(name)
            XCTAssertEqual(CatalogText(text), .unknown(text), name)
            for language in ["es", "en"] {
                XCTAssertEqual(renderer.render(text, language: language), text.text, "\(name) in \(language)")
            }
        }
        // Its codes are not in texts.yaml; if the engine adds them, the general rule applies.
        let nested = try fixtureText("rpc_result@error_detail_nested")
        if case .unknown = CatalogText(nested) {
            for language in ["es", "en"] {
                XCTAssertEqual(renderer.render(nested, language: language), nested.text, "nested in \(language)")
            }
        }
        // Nothing rendered keeps a brace.
        for name in ["engine.notice@info", "chat.upsert@error", "rpc_result@error_detail_unknown",
                     "rpc_result@error_detail_nested", "rpc_result@error_detail"] {
            let text = try fixtureText(name)
            for language in ["es", "en"] {
                let s = renderer.render(text, language: language)
                XCTAssertFalse(s.isEmpty || s.contains("{") || s.contains("}"), "\(name) in \(language): \(s)")
            }
        }
    }
}
