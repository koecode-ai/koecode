// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The RFC 6455 client framing the Unix transport uses. Pure bytes: no socket.
final class EngineWebSocketFramingTests: XCTestCase {
    private typealias WS = EngineWebSocket

    /// RFC 6455 §1.3's own example.
    func testAcceptMatchesTheRFCExample() {
        XCTAssertEqual(WS.expectedAccept(forKey: "dGhlIHNhbXBsZSBub25jZQ=="), "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=")
    }

    func testUpgradeRequestHasHostAndNoOrigin() {
        let request = String(decoding: WS.upgradeRequest(key: "abc"), as: UTF8.self)
        XCTAssertTrue(request.hasPrefix("GET / HTTP/1.1\r\n"))
        XCTAssertTrue(request.contains("\r\nHost: localhost\r\n"))
        XCTAssertTrue(request.contains("\r\nSec-WebSocket-Key: abc\r\n"))
        XCTAssertTrue(request.contains("\r\nSec-WebSocket-Version: 13\r\n"))
        XCTAssertFalse(request.lowercased().contains("origin:"))
        XCTAssertTrue(request.hasSuffix("\r\n\r\n"))
    }

    func testUpgradeResponseIsReadOnlyWhenCompleteAndLeavesTheFramesAfterIt() throws {
        let key = WS.makeKey()
        let head = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"
            + "Sec-WebSocket-Accept: \(WS.expectedAccept(forKey: key))\r\n\r\n"
        var buffer = Data(head.utf8.dropLast(3))
        XCTAssertFalse(try WS.consumeUpgradeResponse(&buffer, key: key))
        buffer = Data(head.utf8) + Data([0x82, 0x00])
        XCTAssertTrue(try WS.consumeUpgradeResponse(&buffer, key: key))
        XCTAssertEqual(buffer, Data([0x82, 0x00]))
    }

    func testUpgradeResponseRejectsAWrongAcceptOrStatus() {
        var wrong = Data(("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"
            + "Sec-WebSocket-Accept: nope\r\n\r\n").utf8)
        XCTAssertThrowsError(try WS.consumeUpgradeResponse(&wrong, key: "k")) {
            XCTAssertEqual($0 as? WS.ProtocolError, .badAccept)
        }
        var refused = Data("HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n".utf8)
        XCTAssertThrowsError(try WS.consumeUpgradeResponse(&refused, key: "k")) {
            XCTAssertEqual($0 as? WS.ProtocolError, .upgradeRefused(status: 403, statusLine: "HTTP/1.1 403 Forbidden"))
        }
    }

    func testClientFramesAreMaskedWithEveryLengthForm() {
        let key: [UInt8] = [1, 2, 3, 4]
        let small = WS.encodeClientFrame(.binary, payload: Data([0x10, 0x20]), maskKey: key)
        XCTAssertEqual(small, Data([0x82, 0x82, 1, 2, 3, 4, 0x11, 0x22]))

        let medium = WS.encodeClientFrame(.text, payload: Data(count: 300), maskKey: key)
        XCTAssertEqual(Array(medium.prefix(4)), [UInt8]([0x81, 0xFE, 0x01, 0x2C]))
        XCTAssertEqual(medium.count, 4 + 4 + 300)

        let large = WS.encodeClientFrame(.binary, payload: Data(count: 70_000), maskKey: key)
        XCTAssertEqual(Array(large.prefix(10)), [UInt8]([0x82, 0xFF, 0, 0, 0, 0, 0, 0x01, 0x11, 0x70]))
        XCTAssertEqual(large.count, 10 + 4 + 70_000)
    }

    func testParserWaitsForWholeFramesAndReadsExtendedLengths() throws {
        var parser = WS.FrameParser(maxPayload: 1 << 20)
        let payload = Data((0..<300).map { UInt8($0 & 0xFF) })
        let frame = Data([0x82, 126, 0x01, 0x2C]) + payload
        parser.append(frame.prefix(3))
        XCTAssertNil(try parser.next())
        parser.append(frame.dropFirst(3).prefix(100))
        XCTAssertNil(try parser.next())
        parser.append(frame.dropFirst(103) + Data([0x89, 0x01, 0x07]))
        XCTAssertEqual(try parser.next(), WS.Frame(fin: true, opcode: .binary, payload: payload))
        XCTAssertEqual(try parser.next(), WS.Frame(fin: true, opcode: .ping, payload: Data([0x07])))
        XCTAssertNil(try parser.next())
    }

    func testParserRejectsMaskedServerFramesAndOversizedPayloads() {
        var masked = WS.FrameParser(maxPayload: 100)
        masked.append(Data([0x82, 0x81, 0, 0, 0, 0, 0]))
        XCTAssertThrowsError(try masked.next()) { XCTAssertEqual($0 as? WS.ProtocolError, .maskedServerFrame) }

        var big = WS.FrameParser(maxPayload: 100)
        big.append(Data([0x82, 126, 0x01, 0x00]))
        XCTAssertThrowsError(try big.next()) { XCTAssertEqual($0 as? WS.ProtocolError, .messageTooLarge(256)) }
    }

    func testAssemblerJoinsFragmentsAndLetsControlFramesThrough() throws {
        var assembler = WS.MessageAssembler(maxMessage: 1 << 20)
        XCTAssertNil(try assembler.add(WS.Frame(fin: false, opcode: .binary, payload: Data([1]))))
        let ping = WS.Frame(fin: true, opcode: .ping, payload: Data())
        XCTAssertEqual(try assembler.add(ping), ping)
        let pong = WS.Frame(fin: true, opcode: .pong, payload: Data([99]))
        XCTAssertEqual(try assembler.add(pong), pong)
        XCTAssertNil(try assembler.add(WS.Frame(fin: false, opcode: .continuation, payload: Data([2]))))
        XCTAssertEqual(try assembler.add(WS.Frame(fin: true, opcode: .continuation, payload: Data([3]))),
                       WS.Frame(fin: true, opcode: .binary, payload: Data([1, 2, 3])))
        XCTAssertThrowsError(try assembler.add(WS.Frame(fin: true, opcode: .continuation, payload: Data()))) {
            XCTAssertEqual($0 as? WS.ProtocolError, .unexpectedContinuation)
        }
    }
}
