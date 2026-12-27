// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation
import XCTest

import KoeWire

/// `CatalogText`, generated from `texts.yaml`: a received `TextType` becomes
/// the typed case of its code when the code is known and its arguments fit,
/// and `.unknown` with the text as it came otherwise.
final class CatalogTextTests: XCTestCase {
    private let notFound = TextType(code: "plan_error_plan_not_found", text: "That plan no longer exists.")
    private let notRunning = TextType(code: "plan_error_plan_not_launched", text: "The plan is no longer running.")

    private func held(_ reason: KoeValue, _ agent: KoeValue) -> TextType {
        TextType(
            code: "alert_plan_agent_held",
            args: ["reason": reason, "agent": agent],
            text: "Codex is held: That plan no longer exists.")
    }

    /// The detail of fixture `rpc_result@<variant>`.
    private func fixtureDetail(_ variant: String) throws -> TextType {
        let url = FixtureTests.fixturesDir.appendingPathComponent("rpc_result@\(variant).msgpack")
        let frame = try Frame.decode(Data(contentsOf: url))
        guard case .rpcResult(let result) = frame.message, let detail = result.error?.detail else {
            XCTFail("\(variant): no error detail")
            throw XCTSkip("no detail")
        }
        return detail
    }

    func testKnownCode() {
        let t = held(notFound.toValue(), .string("Codex"))
        let c = t.catalog
        XCTAssertEqual(c, .alertPlanAgentHeld(agent: "Codex", reason: .planErrorPlanNotFound))
        XCTAssertEqual(CatalogText(t), c)
        XCTAssertEqual(c.code, "alert_plan_agent_held")
        XCTAssertEqual(c.englishTemplate, "{agent} is held: {reason}")
        XCTAssertEqual(CatalogText(notRunning), .planErrorPlanNotLaunched)
        XCTAssertEqual(CatalogText.planErrorPlanNotLaunched.englishTemplate, "The plan is no longer running.")
    }

    func testCatalogLists() {
        // Sorted, and holding the codes these tests use (the catalog grows).
        XCTAssertEqual(CatalogText.knownCodes, CatalogText.knownCodes.sorted())
        XCTAssertTrue(Set(CatalogText.knownCodes).isSuperset(of: [
            "alert_plan_agent_held", "plan_error_no_steps", "plan_error_plan_not_launched",
            "plan_error_plan_not_found",
        ]))
        XCTAssertEqual(Set(CatalogText.englishTemplates.keys), Set(CatalogText.knownCodes))
    }

    func testUnknownCodeFromFixture() throws {
        let d = try fixtureDetail("error_detail_unknown")
        let c = d.catalog
        XCTAssertEqual(c, .unknown(d))
        XCTAssertEqual(c.code, "update_error_from_a_newer_engine")
        XCTAssertNil(c.englishTemplate)
        guard case .unknown(let kept) = c else { return XCTFail("not unknown") }
        XCTAssertEqual(kept.text, "Update 9.1.0 failed 3 times: a reason this client does not know")
        XCTAssertEqual(kept.argString("version"), "9.1.0")
    }

    func testNestedUnknownCode() {
        let review = TextType(code: "sample_review", text: "Review")
        let c = held(review.toValue(), .string("Codex")).catalog
        XCTAssertEqual(c, .alertPlanAgentHeld(agent: "Codex", reason: .unknown(review)))
    }

    func testArgumentsThatDoNotFit() {
        // A string where the catalog says text.
        let asString = held(.string("That plan no longer exists."), .string("Codex"))
        XCTAssertEqual(asString.catalog, .unknown(asString))
        // A missing argument.
        var missing = held(notFound.toValue(), .string("Codex"))
        missing.args?["agent"] = nil
        XCTAssertEqual(missing.catalog, .unknown(missing))
        // No args at all.
        let none = TextType(code: "alert_plan_agent_held", text: "x")
        XCTAssertEqual(none.catalog, .unknown(none))
        // A map that is not a text.
        let notText = held(.map(["x": .int(1)]), .string("Codex"))
        XCTAssertEqual(notText.catalog, .unknown(notText))
        // An argument the catalog does not declare is ignored.
        var extra = held(notFound.toValue(), .string("Codex"))
        extra.args?["task"] = .int(1)
        XCTAssertEqual(
            extra.catalog, .alertPlanAgentHeld(agent: "Codex", reason: .planErrorPlanNotFound))
    }

    /// The arguments of every code as `texts.yaml` declares them, read from its flow-style
    /// `args: { name: kind, … }` lines (what koegen accepts there).
    private func catalogArguments() throws -> [String: [CatalogTextArgument]] {
        let url = FixtureTests.fixturesDir.deletingLastPathComponent().appendingPathComponent("texts.yaml")
        var out: [String: [CatalogTextArgument]] = [:]
        var code: String?
        for raw in try String(contentsOf: url, encoding: .utf8).split(separator: "\n", omittingEmptySubsequences: false) {
            let line = String(raw)
            if line.hasPrefix("#") || line.trimmingCharacters(in: .whitespaces).isEmpty { continue }
            if !line.hasPrefix(" "), line.hasSuffix(":") {
                code = String(line.dropLast())
                out[code!] = []
                continue
            }
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            guard let code, trimmed.hasPrefix("args:") else { continue }
            let body = trimmed.dropFirst("args:".count).trimmingCharacters(in: CharacterSet(charactersIn: " {}"))
            out[code] = try body.split(separator: ",").map { pair in
                let parts = pair.split(separator: ":").map { $0.trimmingCharacters(in: .whitespaces) }
                let kind = try XCTUnwrap(CatalogTextArgumentKind(rawValue: parts[1]), "\(code): kind \(parts[1])")
                return CatalogTextArgument(name: parts[0], kind: kind)
            }
        }
        return out
    }

    /// The generated table gives each code's argument names and kinds, in order,
    /// exactly as `texts.yaml` declares them, and they are the template's placeholders.
    func testArgumentsMatchTheCatalog() throws {
        let want = try catalogArguments()
        XCTAssertEqual(Set(want.keys), Set(CatalogText.knownCodes))
        XCTAssertEqual(CatalogText.arguments, want)
        XCTAssertEqual(CatalogText.arguments["agent_start_timeout"], [
            CatalogTextArgument(name: "agent", kind: .string),
            CatalogTextArgument(name: "timeout", kind: .durationMs),
            CatalogTextArgument(name: "error", kind: .string),
        ])
        XCTAssertEqual(CatalogText.arguments["plan_error_plan_not_launched"], [])
        for (code, args) in CatalogText.arguments {
            let template = try XCTUnwrap(CatalogText.englishTemplates[code])
            for arg in args {
                XCTAssertTrue(template.contains("{\(arg.name)}"), "\(code): \(arg.name) not in \(template)")
            }
        }
    }
}
