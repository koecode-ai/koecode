// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import XCTest
@testable import KoeCode

final class EngineTCPTransportTests: XCTestCase {
    func testControlsInsideFragmentedMessages() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let engine = try await FakeTunnelEngine.start(identity: IOSTestIdentity.make(commonName: "Engine", in: root))
        defer { engine.stop() }
        engine.answer = { _ in .webSocket }
        let device = try IOSTestIdentity.make(commonName: "Phone", in: root)
        let transport = EngineTCPTransport(primary: engine.endpoint, identity: device.device,
                                           trust: .pinned(engine.certificateDER))
        try await transport.open()
        defer { transport.close() }
        try await within(10, "fragmented data with interleaved controls") {
            var events = transport.incoming.makeAsyncIterator()
            let prefix = Data(repeating: 65, count: 16384)
            for opcode: UInt8 in [1, 2] {
                for control: UInt8 in [0x89, 0x8a] {
                    let start = ContinuousClock.now
                    engine.sendBytes(Data([opcode, 126, 64, 0]) + prefix)
                    while (transport.lastReceived ?? start) <= start { try await Task.sleep(for: .milliseconds(5)) }
                    engine.sendBytes(Data([control, 2, 72, 73, 0, 1, 66, 0x80, 0]))
                    let event = await events.next()
                    let expected = prefix + Data([66])
                    XCTAssertEqual(event, .message(opcode == 1 ? .text(expected) : .binary(expected)))
                }
            }
            engine.sendBytes(Data([2, 1, 65, 0x88, 2, 3, 232]))
            let end = await events.next()
            // Network may report ENOTCONN instead of delivering the close metadata.
            guard case .dropped = end else { return XCTFail("incomplete message was delivered") }
            let trailing = await events.next()
            XCTAssertNil(trailing)
        }
    }

    func testPartialReadsNeedNoContextAndControlsKeepTheirOwnPayload() async {
        let core = EngineNWTransportCore(name: "test", queueLabel: "test") { _ in }
        core.queue.sync {
            core.markOpen()
            func context(_ opcode: NWProtocolWebSocket.Opcode) -> NWConnection.ContentContext {
                NWConnection.ContentContext(identifier: "WebSocket", metadata: [NWProtocolWebSocket.Metadata(opcode: opcode)])
            }
            core.receiveMessage(Data([1]), context: nil, isComplete: false, error: nil)
            core.receiveMessage(Data([8]), context: context(.pong), isComplete: false, error: nil)
            core.receiveMessage(Data([9]), context: context(.pong), isComplete: true, error: nil)
            core.receiveMessage(Data([2]), context: nil, isComplete: false, error: nil)
            core.receiveMessage(nil, context: context(.binary), isComplete: true, error: nil)
            core.receiveMessage(Data([3]), context: nil, isComplete: false, error: nil)
            let close = NWProtocolWebSocket.Metadata(opcode: .close)
            close.closeCode = .protocolCode(.normalClosure)
            core.receiveMessage(nil, context: NWConnection.ContentContext(identifier: "WebSocket", metadata: [close]),
                                isComplete: true, error: .posix(.ENOTCONN))
            XCTAssertTrue(core.partialMessage.isEmpty)
        }
        guard core.queue.sync(execute: { core.phase == .dropped }) else {
            return XCTFail("close did not end the stream")
        }
        var events: [EngineTransportEvent] = []
        for await event in core.incoming { events.append(event) }
        XCTAssertEqual(events, [.message(.binary(Data([1, 2]))), .dropped(.closedByPeer(code: 1000))])
    }

    func testBytesArriveBeforeTheWebSocketMessageIsComplete() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let engine = try await FakeTunnelEngine.start(identity: IOSTestIdentity.make(commonName: "Engine", in: root))
        defer { engine.stop() }
        engine.answer = { _ in .webSocket }
        let device = try IOSTestIdentity.make(commonName: "Phone", in: root)
        let transport = EngineTCPTransport(primary: engine.endpoint, identity: device.device,
                                           trust: .pinned(engine.certificateDER))
        try await transport.open()
        defer { transport.close() }
        // One 128 KiB binary frame, with only the first 4 KiB available.
        let start = ContinuousClock.now
        engine.sendBytes(Data([0x82, 127, 0, 0, 0, 0, 0, 2, 0, 0]) + Data(repeating: 65, count: 4096))
        try await within(3, "partial frame received") {
            while (transport.lastReceived ?? start) <= start { try await Task.sleep(for: .milliseconds(5)) }
        }
        engine.sendBytes(Data(repeating: 65, count: 131071 - 4096) + Data([66]))
        try await within(3, "complete frame") {
            var events = transport.incoming.makeAsyncIterator()
            let event = await events.next()
            XCTAssertEqual(event, .message(.binary(Data(repeating: 65, count: 131071) + Data([66]))))
        }
    }

    func testFailureBeforeOutstandingReceivePreservesOnlyCompleteMessages() async {
        let reply = Data([1, 2, 3])
        let error = NWError.posix(.ENOTCONN)
        let drop = EngineTransportEvent.dropped(.failed(EngineNWTransportCore.lost(error)))
        let cases: [(Data?, Bool, NWError?, [EngineTransportEvent])] = [
            (reply, true, .posix(.ECONNRESET), [.message(.binary(reply)), drop]),
            (reply, true, nil, [.message(.binary(reply)), drop]),
            (reply, true, .posix(.ENOTCONN), [.message(.binary(reply)), drop]),
            (reply, false, .posix(.ENOTCONN), [drop]),
            (nil, false, .posix(.ENOTCONN), [drop])
        ]
        for (content, complete, receiveError, expected) in cases {
            let core = EngineNWTransportCore(name: "test", queueLabel: "test") { _ in }
            core.queue.sync {
                core.markOpen()
                let context = NWConnection.ContentContext(identifier: "reply",
                    metadata: [NWProtocolWebSocket.Metadata(opcode: .binary)])
                core.tcpFailure(error, rejectedCertificate: false)
                core.receiveMessage(content, context: context, isComplete: complete, error: receiveError)
            }
            guard core.queue.sync(execute: { core.phase == .dropped }) else {
                return XCTFail("The outstanding receive did not end the failed connection")
            }
            var events: [EngineTransportEvent] = []
            for await event in core.incoming { events.append(event) }
            XCTAssertEqual(events, expected)
        }
    }
}
