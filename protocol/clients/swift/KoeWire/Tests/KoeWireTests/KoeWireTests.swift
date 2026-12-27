// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation
import XCTest

@testable import KoeWire

/// Builds MessagePack by hand, so a test controls the exact encoding of each
/// value (an integer as uint8, int32, uint64; a string as str or bin…).
private struct MP {
    var bytes: [UInt8] = []

    static func map(_ count: Int) -> MP { MP(bytes: [0x80 | UInt8(count)]) }

    func str(_ s: String) -> MP {
        let u = Array(s.utf8)
        precondition(u.count < 32)
        return MP(bytes: bytes + [0xa0 | UInt8(u.count)] + u)
    }

    func bin(_ b: [UInt8]) -> MP { MP(bytes: bytes + [0xc4, UInt8(b.count)] + b) }

    func raw(_ b: [UInt8]) -> MP { MP(bytes: bytes + b) }

    var data: Data { Data(bytes) }
}

private let float64_200: [UInt8] = [0xcb] + withUnsafeBytes(of: Double(200).bitPattern.bigEndian, Array.init)
private let uint64Max: [UInt8] = [0xcf, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff]

/// `terminal.out` with each field encoded as given.
private func terminalOut(sessionID: [UInt8], data: [UInt8]) -> Data {
    MP.map(4).str("type").str("terminal.out").str("session_id").raw(sessionID).str("slot").str("agent")
        .str("data").raw(data).data
}

/// `resync_complete` (last_seq, replayed: integers; gap: boolean).
private func resyncComplete(lastSeq: [UInt8], gap: [UInt8] = [0xc2]) -> Data {
    MP.map(4).str("type").str("resync_complete").str("last_seq").raw(lastSeq).str("replayed").raw([0x03])
        .str("gap").raw(gap).data
}

final class KoeWireTests: XCTestCase {
    private func json(_ s: String) throws -> Frame { try Frame.decode(Data(s.utf8)) }

    private func assertFieldError(_ f: Frame, path: String, _ reasonContains: String = "",
                                  file: StaticString = #filePath, line: UInt = #line)
    {
        guard case .field(let p, let reason)? = f.decodeError else {
            return XCTFail("want a field error at \(path), got \(f)", file: file, line: line)
        }
        XCTAssertEqual(p, path, file: file, line: line)
        if !reasonContains.isEmpty {
            XCTAssertTrue(reason.contains(reasonContains), "\(reason)", file: file, line: line)
        }
        guard case .unknown(let type, _) = f.message else {
            return XCTFail("a failed frame is .unknown, got \(f.message)", file: file, line: line)
        }
        XCTAssertEqual(type, f.message.type.rawValue, file: file, line: line)
    }

    // MARK: string

    func testStringIsStrOnly() throws {
        let ok = try Frame.decode(terminalOut(sessionID: [0xa1, 0x53], data: [0xc4, 0x01, 0x07]))
        XCTAssertNil(ok.decodeError)
        XCTAssertEqual(ok.message, .terminalOut(TerminalOut(sessionID: "S", slot: "agent", data: Data([7]))))

        // The same string as bin.
        let bad = try Frame.decode(terminalOut(sessionID: [0xc4, 0x01, 0x53], data: [0xc4, 0x01, 0x07]))
        assertFieldError(bad, path: "session_id", "want string, got bin")

        XCTAssertNotNil(try json(#"{"type":"close","code":"revoked","message":5}"#).decodeError)
        XCTAssertNil(try json(#"{"type":"close","code":"revoked","message":"bye"}"#).decodeError)
    }

    // MARK: integer

    func testIntegerAnyWidth() throws {
        // 200 as uint8, uint16, int16, uint32, int32, uint64, int64.
        let widths: [[UInt8]] = [
            [0xcc, 0xc8], [0xcd, 0x00, 0xc8], [0xd1, 0x00, 0xc8], [0xce, 0, 0, 0, 0xc8], [0xd2, 0, 0, 0, 0xc8],
            [0xcf, 0, 0, 0, 0, 0, 0, 0, 0xc8], [0xd3, 0, 0, 0, 0, 0, 0, 0, 0xc8],
        ]
        var encoded = Set<Data>()
        for w in widths {
            let f = try Frame.decode(resyncComplete(lastSeq: w))
            XCTAssertNil(f.decodeError, "\(w)")
            guard case .resyncComplete(let m) = f.message else { return XCTFail("\(w): \(f)") }
            XCTAssertEqual(m.lastSeq, 200)
            encoded.insert(f.encode())
        }
        XCTAssertEqual(encoded.count, 1, "every width encodes back the same")

        // Negative fixint and int8, and Int64.max as uint64 still fit.
        for (w, want): ([UInt8], Int64) in [([0xff], -1), ([0xd0, 0x80], -128),
                                            ([0xcf, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff], .max)]
        {
            guard case .resyncComplete(let m) = try Frame.decode(resyncComplete(lastSeq: w)).message else {
                return XCTFail("\(w)")
            }
            XCTAssertEqual(m.lastSeq, want)
        }
    }

    func testIntegerAboveInt64IsAnError() throws {
        assertFieldError(try Frame.decode(resyncComplete(lastSeq: uint64Max)), path: "last_seq", "does not fit in int64")
    }

    func testIntegerRejectsFloatAndBool() throws {
        assertFieldError(try Frame.decode(resyncComplete(lastSeq: float64_200)), path: "last_seq", "want integer, got float")
        assertFieldError(try Frame.decode(resyncComplete(lastSeq: [0xca, 0x43, 0x48, 0, 0])), path: "last_seq") // float32 200
        assertFieldError(try Frame.decode(resyncComplete(lastSeq: [0xc3])), path: "last_seq", "want integer, got bool")

        // JSON: an integer literal only.
        let base = #"{"type":"resync","last_seq":"#
        XCTAssertNil(try json(base + "12}").decodeError)
        XCTAssertNil(try json(base + "-0}").decodeError)
        assertFieldError(try json(base + "12.0}"), path: "last_seq")
        assertFieldError(try json(base + "1e2}"), path: "last_seq")
        assertFieldError(try json(base + "true}"), path: "last_seq")
        assertFieldError(try json(base + #""12"}"#), path: "last_seq")
        assertFieldError(try json(base + "18446744073709551615}"), path: "last_seq", "does not fit")
    }

    // MARK: number

    func testNumberIsFloatOrInteger() throws {
        // KoeWire has no number field yet: test the converter the generator uses.
        let ctx = KoeContext(path: "n", json: false)
        XCTAssertEqual(try KC.double.read(.double(1.5), ctx), 1.5)
        XCTAssertEqual(try KC.double.read(.int(-3), ctx), -3)
        XCTAssertEqual(try KC.double.read(.uint(.max), ctx), Double(UInt64.max))
        XCTAssertThrowsError(try KC.double.read(.bool(true), ctx))
        XCTAssertThrowsError(try KC.double.read(.string("1"), ctx))
        // float32 reads as a double.
        XCTAssertEqual(try MessagePackReader.read(Data([0xca, 0x3f, 0xc0, 0, 0])), .double(1.5))
    }

    // MARK: boolean

    func testBooleanIsBoolOnly() throws {
        guard case .resyncComplete(let m) = try Frame.decode(resyncComplete(lastSeq: [0x01], gap: [0xc3])).message else {
            return XCTFail()
        }
        XCTAssertTrue(m.gap)
        assertFieldError(try Frame.decode(resyncComplete(lastSeq: [0x01], gap: [0x01])), path: "gap", "want boolean, got integer")
        assertFieldError(try Frame.decode(resyncComplete(lastSeq: [0x01], gap: [0x00])), path: "gap")
        assertFieldError(try json(#"{"type":"resync_complete","last_seq":1,"replayed":0,"gap":0}"#), path: "gap")
        XCTAssertNil(try json(#"{"type":"resync_complete","last_seq":1,"replayed":0,"gap":false}"#).decodeError)
        XCTAssertThrowsError(try EngineInfoParams(value: ["debug": 1]))
        XCTAssertEqual(try EngineInfoParams(value: ["debug": true]).debug, true)
    }

    // MARK: bin

    func testBinField() throws {
        // MessagePack: bin only.
        let ok = try Frame.decode(terminalOut(sessionID: [0xa1, 0x53], data: [0xc4, 0x02, 0xde, 0xad]))
        guard case .terminalOut(let o) = ok.message else { return XCTFail("\(ok)") }
        XCTAssertEqual(o.data, Data([0xde, 0xad]))
        let str = try Frame.decode(terminalOut(sessionID: [0xa1, 0x53], data: [0xa4] + Array("3q0=".utf8)))
        assertFieldError(str, path: "data", "want bin, got string")

        // JSON: a base64 string.
        let j = try json(#"{"type":"terminal.out","session_id":"S","slot":"agent","data":"3q0="}"#)
        XCTAssertEqual(j, ok)
        assertFieldError(try json(#"{"type":"terminal.out","session_id":"S","slot":"agent","data":"not base64!"}"#),
                         path: "data", "base64")
        assertFieldError(try json(#"{"type":"terminal.out","session_id":"S","slot":"agent","data":[222,173]}"#), path: "data")
        XCTAssertTrue(String(decoding: ok.encodeJSON(), as: UTF8.self).contains(#""data":"3q0=""#))
    }

    func testBinInTypedRPCHelpersAcceptsBinOrBase64() throws {
        // The free `result` map does not know its frame's encoding: a bin
        // field read through the typed helper takes bin or base64.
        let fields: [String: KoeValue] = ["cols": 80, "rows": 24]
        var asBin = fields
        asBin["buffer"] = .binary(Data([1, 2, 3]))
        var asBase64 = fields
        asBase64["buffer"] = "AQID"
        let a = try RPCResult(id: "1", result: asBin).result(RPCMethods.TerminalSubscribe.self)
        let b = try RPCResult(id: "1", result: asBase64).result(RPCMethods.TerminalSubscribe.self)
        XCTAssertEqual(a.buffer, Data([1, 2, 3]))
        XCTAssertEqual(a, b)
        // Everything else stays strict there.
        var badInt = asBin
        badInt["cols"] = 80.0
        XCTAssertThrowsError(try RPCResult(id: "1", result: badInt).result(RPCMethods.TerminalSubscribe.self)) {
            XCTAssertEqual($0 as? KoeWireError, .field(path: "result.cols", reason: "want integer, got float"))
        }
        var nullField = asBin
        nullField["driver_client_id"] = nil as KoeValue
        XCTAssertThrowsError(try RPCResult(id: "1", result: nullField).result(RPCMethods.TerminalSubscribe.self))
        // Outside the helpers, a typed value read directly is strict.
        XCTAssertThrowsError(try TerminalSubscribeResult(value: .map(asBase64)))
    }

    // MARK: null

    func testNullIsNotAllowed() throws {
        // An optional field present with null.
        let opt = try json(#"{"type":"close","code":"revoked","message":"m","extra":null}"#)
        XCTAssertNil(opt.decodeError, "an unknown field holding null is ignored")
        let optNull = try json(#"{"type":"hello","protocol_version":5,"min_protocol_version":5,"#
            + #""client":{"kind":"ios","device_name":"P","app_version":"1"},"capabilities":null}"#)
        assertFieldError(optNull, path: "capabilities", "null is not allowed: omit the field")
        // A required field present with null.
        let reqNull = MP.map(4).str("type").str("terminal.out").str("session_id").raw([0xc0]).str("slot").str("a")
            .str("data").bin([1]).data
        assertFieldError(try Frame.decode(reqNull), path: "session_id", "null is not allowed")
        // Nested.
        let nested = try json(#"{"type":"hello","protocol_version":5,"min_protocol_version":5,"#
            + #""client":{"kind":"ios","device_name":"P","app_version":"1","os_version":null}}"#)
        assertFieldError(nested, path: "client.os_version", "null is not allowed")
        // In an array of strings.
        XCTAssertThrowsError(try SessionPatch(value: ["session_id": "S", "rev": 1, "changes": [:], "unset": ["a", nil]]))

        // Inside a free value (x-any), null is kept.
        let tool = try ChatTool(value: ["tool_use_id": "t", "name": "Bash", "state": "running",
                                        "input": ["command": "ls", "timeout": nil]])
        XCTAssertEqual(tool.input?["timeout"], KoeValue.nil)
        XCTAssertEqual(tool.toValue()["input"], ["command": "ls", "timeout": nil])
        let call = try json(#"{"type":"rpc","id":"1","method":"x.y","params":{"a":null,"b":[null]}}"#)
        XCTAssertNil(call.decodeError)
        guard case .rpc(let r) = call.message else { return XCTFail() }
        XCTAssertEqual(r.params, ["a": .nil, "b": [nil]])
    }

    // MARK: unknown fields, types and enum values

    func testUnknownFieldsAreIgnored() throws {
        let plain = try Frame.decode(terminalOut(sessionID: [0xa1, 0x53], data: [0xc4, 0x01, 0x07]))
        let extra = MP.map(6).str("type").str("terminal.out").str("session_id").str("S").str("slot").str("agent")
            .str("data").bin([7]).str("brand_new").raw([0x93, 0x01, 0xc0, 0xc3]).str("e").raw([0xd4, 0x01, 0xff]).data
        let f = try Frame.decode(extra)
        XCTAssertNil(f.decodeError)
        XCTAssertEqual(f, plain)
        let j = try json(#"{"type":"session.removed","seq":9,"session_id":"S","future":{"a":[1,null]}}"#)
        XCTAssertNil(j.decodeError)
        XCTAssertEqual(j.message, .sessionRemoved(SessionRemoved(sessionID: "S")))
    }

    func testUnknownFrameType() throws {
        let data = MP.map(3).str("type").str("future.thing").str("seq").raw([0x07]).str("x").raw([0x2a]).data
        let f = try Frame.decode(data)
        XCTAssertNil(f.decodeError)
        XCTAssertEqual(f.seq, 7)
        XCTAssertEqual(f.type, "future.thing")
        XCTAssertEqual(f.message, .unknown("future.thing", ["x": 42]))
        XCTAssertEqual(f.message.type, .unknown("future.thing"))
        XCTAssertEqual(try Frame.decode(f.encode()), f)
        XCTAssertEqual(try Frame.decode(f.encodeJSON()), f)
    }

    func testUnknownEnumValueIsKept() throws {
        let f = try json(#"{"type":"close","code":"engine_on_fire","message":"m"}"#)
        guard case .close(let c) = f.message else { return XCTFail("\(f)") }
        XCTAssertEqual(c.code, .unknown("engine_on_fire"))
        XCTAssertFalse(c.code.isKnown)
        XCTAssertEqual(c.toValue()["code"], "engine_on_fire")
        // An enum value is still a string: a number is an error.
        assertFieldError(try json(#"{"type":"close","code":3,"message":"m"}"#), path: "code")
    }

    // MARK: missing required field

    func testMissingRequiredFieldGivesUnknownWithError() throws {
        let f = try json(#"{"type":"session.removed","seq":3}"#)
        XCTAssertEqual(f.decodeError, .field(path: "session_id", reason: "required field missing"))
        XCTAssertEqual(f.seq, 3)
        XCTAssertEqual(f.message, .unknown("session.removed", [:]))
        XCTAssertEqual(f.message.type, .sessionRemoved)

        let nested = try json(#"{"type":"chat.upsert","seq":4,"item":{"id":"i","session_id":"S","rev":1,"ts":2,"#
            + #""kind":"tool","tool":{"tool_use_id":"t","name":"Edit"}}}"#)
        assertFieldError(nested, path: "item.tool.state", "required field missing")
    }

    // MARK: frame envelope

    func testEnvelope() {
        XCTAssertThrowsError(try Frame.decode(Data([0x93, 1, 2, 3]))) { XCTAssertEqual($0 as? KoeWireError, .notAFrame) }
        XCTAssertThrowsError(try Frame.decode(Data("[1]".utf8))) { XCTAssertEqual($0 as? KoeWireError, .notAFrame) }
        XCTAssertThrowsError(try Frame.decode(Data(#"{"seq":1}"#.utf8))) { XCTAssertEqual($0 as? KoeWireError, .noType) }
        // type as bin is not a type.
        XCTAssertThrowsError(try Frame.decode(MP.map(1).str("type").bin(Array("close".utf8)).data)) {
            XCTAssertEqual($0 as? KoeWireError, .noType)
        }
        XCTAssertThrowsError(try Frame.decode(Data([0x81, 0xa4]))) // truncated
        // A map key that is not a str.
        XCTAssertThrowsError(try Frame.decode(MP.map(1).bin(Array("type".utf8)).str("close").data))
        for seq in ["0", "-1", "1.0", "true", "null", #""1""#, "18446744073709551615"] {
            XCTAssertThrowsError(try Frame.decode(Data(#"{"type":"session.removed","session_id":"S","seq":\#(seq)}"#.utf8)),
                                 seq) { XCTAssertEqual($0 as? KoeWireError, .badSeq(type: "session.removed")) }
        }
        XCTAssertEqual(try Frame.decode(Data(#"{"type":"session.removed","session_id":"S","seq":1}"#.utf8)).seq, 1)
    }

    // MARK: round trips of generated types

    private func session() -> Session {
        Session(
            id: "6f9619ff-8b86-d011-b42d-00c04fc964ff", rev: 42, name: "koecode", kind: .agent, projectID: "p1",
            path: "~/koecode", fullPath: "/home/a/koecode", sortOrder: 3, isOrchestrator: false, provider: .claudeCode,
            providerCapabilities: [.unknown("future_cap")], model: "opus", status: .running, activity: .waitingPermission,
            turnOrigin: .unknown("cron"), currentTool: "AskUserQuestion", activeSubagentIDs: ["a1", "a2"],
            pendingPermission: PendingPermission(
                requestID: "r-toolu_1", toolUseID: "toolu_1", tool: "AskUserQuestion", message: TextType(code: "permission_message", args: ["message": .string("Which one?")], text: "Which one?"), allowAlways: false,
                question: Question(
                    questions: [
                        QuestionItem(question: "Pick a colour", header: "Colour",
                                     options: [QuestionOption(label: "Red", description: "warm"), QuestionOption(label: "Blue")]),
                        QuestionItem(question: "Size?", options: [QuestionOption(label: "L")]),
                    ],
                    currentIndex: 1, answers: [0])),
            awaitingReplySince: 1_762_771_200_000, holdingPeerMessage: true,
            webView: WebView(url: "http://localhost:3000", title: "Dev"))
    }

    private func toolItem() -> ChatItem {
        ChatItem(
            id: "i7", sessionID: "S", rev: 2, ts: 1_762_771_200_123, kind: .tool,
            tool: ChatTool(
                toolUseID: "toolu_9", name: "Edit", input: ["file_path": "a.go", "replace_all": false, "n": 1.5, "x": nil],
                state: .succeeded, detail: ToolDetail(primaryInfo: "a.go", resultInfo: "+1 −1"),
                diff: Diff(filePath: "a.go", isNewFile: false, hunks: [
                    DiffHunk(oldStart: 1, oldLines: 2, newStart: 1, newLines: 2, lines: [" a", "-b", "+c", "\tü 😀"]),
                ])))
    }

    func testRoundTrips() throws {
        let frames: [Frame] = [
            Frame(SessionUpsert(session: session()), seq: 17),
            Frame(ChatUpsert(item: toolItem()), seq: UInt64(Int64.max)),
            Frame(TerminalOut(sessionID: "S", slot: "agent", data: Data([0, 1, 2, 0xff, 0x1b, 0x80]))),
            Frame(TerminalIn(sessionID: "S", slot: "shell", data: Data())),
            Frame(Hello(protocolVersion: 5, minProtocolVersion: 5,
                        client: ClientInfo(kind: .ios, isTablet: false, deviceName: "iPhone ¡\"x\"\n", appVersion: "2.0"),
                        capabilities: [.unknown("future")])),
        ]
        for f in frames {
            let mp = f.encode()
            XCTAssertTrue(KoeProtocol.isMessagePack(mp))
            let back = try Frame.decode(mp)
            XCTAssertNil(back.decodeError, "\(back.decodeError!)")
            XCTAssertEqual(back, f)
            let js = f.encodeJSON()
            XCTAssertEqual(js.first, UInt8(ascii: "{"))
            XCTAssertEqual(try Frame.decode(js), f, String(decoding: js, as: UTF8.self))
            XCTAssertEqual(f.encode(), mp, "deterministic")
        }
        // The nested values survive.
        guard case .sessionUpsert(let s) = try Frame.decode(frames[0].encodeJSON()).message else { return XCTFail() }
        XCTAssertEqual(s.session.pendingPermission?.question?.questions[0].options[0].description, "warm")
        XCTAssertEqual(s.session.turnOrigin, .unknown("cron"))
        guard case .chatUpsert(let c) = try Frame.decode(frames[1].encode()).message else { return XCTFail() }
        XCTAssertEqual(c.item.tool?.diff?.hunks[0].lines[3], "\tü 😀")
        XCTAssertEqual(c.item.tool?.input?["n"], 1.5)
    }

    func testRPCHelpers() throws {
        let call = RPC(id: "1", RPCMethods.TerminalSubscribe.self,
                       params: TerminalSubscribeParams(sessionID: "S", slot: "agent", cols: 80, rows: 24, drive: true))
        XCTAssertEqual(call.method, "terminal.subscribe")
        for data in [Frame(call).encode(), Frame(call).encodeJSON()] {
            guard case .rpc(let rpc) = try Frame.decode(data).message else { return XCTFail() }
            XCTAssertEqual(try rpc.params(RPCMethods.TerminalSubscribe.self).cols, 80)
        }
        let result = TerminalSubscribeResult(buffer: Data([0x1b, 0x5b, 0xff]), cols: 80, rows: 24)
        let ok = RPCResult(id: "1", RPCMethods.TerminalSubscribe.self, result: result)
        XCTAssertEqual(try MessagePackReader.read(Frame(ok).encode())["result"]?["buffer"], .binary(Data([0x1b, 0x5b, 0xff])))
        for data in [Frame(ok).encode(), Frame(ok).encodeJSON()] {
            guard case .rpcResult(let r) = try Frame.decode(data).message else { return XCTFail() }
            XCTAssertEqual(try r.result(RPCMethods.TerminalSubscribe.self), result)
        }
        let fail = RPCResult.failure(id: "2", code: .notFound, message: "no")
        XCTAssertThrowsError(try fail.result(RPCMethods.DeviceRevoke.self)) {
            XCTAssertEqual(($0 as? RPCError)?.code, .notFound)
        }
        XCTAssertEqual(RPCMethods.all.count, Set(RPCMethods.all).count, "duplicate RPC method")
    }

    // MARK: writing

    func testEncodingRules() throws {
        // Absent optionals are not written; bin stays bin; type and seq are set.
        let f = Frame(TerminalOut(sessionID: "S", slot: "m", data: Data([1, 2])))
        XCTAssertEqual(try MessagePackReader.read(f.encode()),
                       ["type": "terminal.out", "session_id": "S", "slot": "m", "data": .binary(Data([1, 2]))])
        let removed = Frame(SessionRemoved(sessionID: "S"), seq: 5)
        XCTAssertEqual(Array(removed.encode()),
                       Array(MP.map(3).str("seq").raw([0x05]).str("session_id").str("S").str("type").str("session.removed").bytes))
        let hello = Frame(Hello(protocolVersion: 5, minProtocolVersion: 5,
                                client: ClientInfo(kind: .android, deviceName: "P", appVersion: "1")))
        XCTAssertEqual(try MessagePackReader.read(hello.encode()).mapValue?.keys.sorted(),
                       ["client", "min_protocol_version", "protocol_version", "type"])
        XCTAssertFalse(String(decoding: hello.encodeJSON(), as: UTF8.self).contains("null"))
    }

    func testShortestIntegersAndFloat64() throws {
        let cases: [(KoeValue, [UInt8])] = [
            (.int(0), [0x00]), (.int(127), [0x7f]), (.int(128), [0xcc, 0x80]), (.int(256), [0xcd, 0x01, 0x00]),
            (.int(70000), [0xce, 0x00, 0x01, 0x11, 0x70]), (.int(-1), [0xff]), (.int(-32), [0xe0]),
            (.int(-33), [0xd0, 0xdf]), (.int(-200), [0xd1, 0xff, 0x38]),
            (.int(Int64.min), [0xd3, 0x80, 0, 0, 0, 0, 0, 0, 0]),
            (.uint(.max), uint64Max),
            (.double(1), [0xcb, 0x3f, 0xf0, 0, 0, 0, 0, 0, 0]),
            (.binary(Data([9])), [0xc4, 0x01, 0x09]),
        ]
        for (v, want) in cases {
            XCTAssertEqual(Array(MessagePackWriter.write(v)), want, "\(v)")
            XCTAssertEqual(try MessagePackReader.read(MessagePackWriter.write(v)), v)
        }
        // A whole double is written to JSON as a float literal and reads back as one.
        XCTAssertEqual(String(decoding: KoeJSON.write(.double(2)), as: UTF8.self), "2.0")
        guard case .double = try KoeJSON.read(KoeJSON.write(.double(2))) else { return XCTFail() }
    }

    func testHostileInput() {
        XCTAssertThrowsError(try MessagePackReader.read(Data([0xdd, 0xff, 0xff, 0xff, 0xff])))
        XCTAssertThrowsError(try MessagePackReader.read(Data(repeating: 0x91, count: 10_000) + Data([0x00])))
        XCTAssertThrowsError(try KoeJSON.read(Data((String(repeating: "[", count: 10_000)).utf8)))
    }

    // MARK: catalog

    func testCatalog() {
        XCTAssertEqual(KoeProtocol.version, 5)
        XCTAssertEqual(KoeProtocol.minVersion, 5)
        XCTAssertEqual(MessageType(rawValue: "session.patch"), .sessionPatch)
        XCTAssertEqual(MessageType.chatUpsert.rawValue, "chat.upsert")
        XCTAssertEqual(MessageType(rawValue: "session_patch"), .unknown("session_patch"))
        for t in MessageType.knownCases {
            XCTAssertEqual(MessageType(rawValue: t.rawValue), t)
            XCTAssertNotNil(t.info)
        }
        XCTAssertEqual(MessageType.sessionPatch.info?.ephemeral, false)
        XCTAssertEqual(MessageType.terminalOut.info?.ephemeral, true)
    }
}
