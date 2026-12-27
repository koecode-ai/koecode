// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation
import XCTest

import KoeWire

/// The `Text` fixtures (`rpc_result@error_detail*`): a detail with string and
/// int arguments, nested `text` and `text_list` arguments, and a code no
/// catalog has, read from the `.msgpack` and the `.json` alike.
final class TextTests: XCTestCase {
    /// The error of fixture `rpc_result@<variant>`, the same from both files.
    private func error(_ variant: String) throws -> RPCError {
        var errors: [RPCError] = []
        for ext in ["msgpack", "json"] {
            let url = FixtureTests.fixturesDir.appendingPathComponent("rpc_result@\(variant).\(ext)")
            let frame = try Frame.decode(Data(contentsOf: url))
            XCTAssertNil(frame.decodeError, "\(variant).\(ext)")
            guard case .rpcResult(let result) = frame.message, let e = result.error else {
                XCTFail("\(variant).\(ext): not an error answer")
                throw XCTSkip("no error")
            }
            errors.append(e)
        }
        XCTAssertEqual(errors[0], errors[1], "\(variant): msgpack and json differ")
        return errors[0]
    }

    func testDetailWithStringAndInt() throws {
        let e = try error("error_detail")
        XCTAssertEqual(e.code, .unavailable)
        let d = try XCTUnwrap(e.detail)
        XCTAssertEqual(d.code, "agent_start_timeout")
        XCTAssertEqual(d.text, "Codex did not start within 30 s.")
        XCTAssertEqual(d.argString("agent"), "Codex")
        XCTAssertEqual(d.argInt("seconds"), 30)
        XCTAssertEqual(d.args?.count, 2)
        // Another kind than the one asked for is only absent.
        XCTAssertNil(d.argInt("agent"))
        XCTAssertNil(d.argText("seconds"))
    }

    func testNestedTextAndList() throws {
        let d = try XCTUnwrap(try error("error_detail_nested").detail)
        XCTAssertEqual(d.code, "sample_missing")
        XCTAssertEqual(d.argText("item"), TextType(code: "sample_design", text: "Design"))
        XCTAssertNil(d.argText("item")?.args, "absent args stay absent")
        let missing = try XCTUnwrap(d.argTextList("missing"))
        XCTAssertEqual(missing.map(\.code), ["sample_requirements", "sample_group"])
        XCTAssertEqual(missing[0].text, "Requirements")
        XCTAssertEqual(missing[1].text, "Entries of group #1")
        XCTAssertEqual(missing[1].argInt("group"), 1)
        XCTAssertEqual(missing[1].argText("item"), TextType(code: "sample_breakdown", text: "Entries"))

        // Built in Swift, the same text is the same value.
        let built = TextType(
            code: d.code,
            args: [
                "item": TextType(code: "sample_design", text: "Design").toValue(),
                "missing": TextType.listValue([
                    TextType(code: "sample_requirements", text: "Requirements"),
                    TextType(
                        code: "sample_group",
                        args: ["item": TextType(code: "sample_breakdown", text: "Entries").toValue(), "group": .int(1)],
                        text: "Entries of group #1"),
                ]),
            ],
            text: d.text)
        XCTAssertEqual(built, d)
    }

    func testUnknownCodeKeepsItsArgsAndFallback() throws {
        let d = try XCTUnwrap(try error("error_detail_unknown").detail)
        XCTAssertEqual(d.code, "update_error_from_a_newer_engine")
        XCTAssertEqual(d.text, "Update 9.1.0 failed 3 times: a reason this client does not know")
        XCTAssertEqual(d.args, [
            "version": .string("9.1.0"),
            "attempts": .int(3),
            "since": .int(1_763_030_400_000),
            "reason": .map(["code": .string("update_reason_not_known_either"), "text": .string("a reason this client does not know")]),
        ])
        XCTAssertEqual(d.argText("reason")?.text, "a reason this client does not know")
    }

    func testErrorWithoutDetail() throws {
        XCTAssertNil(try error("error").detail)
    }
}
