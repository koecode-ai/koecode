// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation

/// The client side of RFC 6455 as bytes: the HTTP Upgrade and the frame format, with no I/O.
/// `EngineUnixTransport` drives it over a stream connection (see that file for why Network's
/// own WebSocket client is not used there). Kept apart so it can be tested without sockets.
nonisolated enum EngineWebSocket {
    enum Opcode: UInt8, Sendable {
        case continuation = 0x0
        case text = 0x1
        case binary = 0x2
        case close = 0x8
        case ping = 0x9
        case pong = 0xA

        var isControl: Bool { rawValue & 0x8 != 0 }
    }

    struct Frame: Sendable, Equatable {
        var fin: Bool
        var opcode: Opcode
        var payload: Data
    }

    enum ProtocolError: Error, Sendable, Equatable {
        case handshakeTooLarge
        case badStatusLine(String)
        case upgradeRefused(status: Int, statusLine: String)
        case badAccept
        case reservedBits
        case unknownOpcode(UInt8)
        case maskedServerFrame
        case badControlFrame
        case messageTooLarge(Int)
        case unexpectedContinuation
        case interleavedMessage
    }

    // MARK: Handshake

    static let acceptGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

    /// A random `Sec-WebSocket-Key` (16 bytes, base64).
    static func makeKey() -> String {
        var bytes = [UInt8](repeating: 0, count: 16)
        for i in bytes.indices { bytes[i] = UInt8.random(in: 0...255) }
        return Data(bytes).base64EncodedString()
    }

    static func expectedAccept(forKey key: String) -> String {
        Data(Insecure.SHA1.hash(data: Data((key + acceptGUID).utf8))).base64EncodedString()
    }

    /// `GET /` asking for the Upgrade. No `Origin`: the engine (coder/websocket) refuses an
    /// Origin that does not match the Host, and a local client has none to give.
    static func upgradeRequest(key: String, host: String = "localhost", path: String = "/") -> Data {
        let lines = [
            "GET \(path) HTTP/1.1",
            "Host: \(host)",
            "Upgrade: websocket",
            "Connection: Upgrade",
            "Sec-WebSocket-Key: \(key)",
            "Sec-WebSocket-Version: 13",
        ]
        return Data((lines.joined(separator: "\r\n") + "\r\n\r\n").utf8)
    }

    /// Reads the server's Upgrade response from the front of `buffer`. Returns false while the
    /// headers are incomplete; true once they are read and valid, removing them from `buffer`
    /// (what follows is already frames).
    static func consumeUpgradeResponse(_ buffer: inout Data, key: String, maxBytes: Int = 16 * 1024) throws -> Bool {
        let terminator = Data("\r\n\r\n".utf8)
        guard let end = buffer.range(of: terminator) else {
            if buffer.count > maxBytes { throw ProtocolError.handshakeTooLarge }
            return false
        }
        let head = String(decoding: buffer[buffer.startIndex..<end.lowerBound], as: UTF8.self)
        buffer.removeSubrange(buffer.startIndex..<end.upperBound)
        buffer = Data(buffer)

        var lines = head.components(separatedBy: "\r\n")
        let statusLine = lines.removeFirst()
        let parts = statusLine.split(separator: " ", maxSplits: 2)
        guard parts.count >= 2, parts[0].hasPrefix("HTTP/1."), let status = Int(parts[1]) else {
            throw ProtocolError.badStatusLine(statusLine)
        }
        guard status == 101 else { throw ProtocolError.upgradeRefused(status: status, statusLine: statusLine) }
        var headers: [String: String] = [:]
        for line in lines {
            guard let colon = line.firstIndex(of: ":") else { continue }
            let name = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
            headers[name] = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
        }
        guard headers["upgrade"]?.lowercased() == "websocket",
              headers["connection"]?.lowercased().contains("upgrade") == true,
              headers["sec-websocket-accept"] == expectedAccept(forKey: key) else {
            throw ProtocolError.badAccept
        }
        return true
    }

    // MARK: Frames

    /// One client frame: always masked (RFC 6455 §5.3), with a fresh random key unless one is
    /// given (tests).
    static func encodeClientFrame(_ opcode: Opcode, payload: Data, fin: Bool = true,
                                  maskKey: [UInt8]? = nil) -> Data {
        var out = Data(capacity: payload.count + 14)
        out.append((fin ? 0x80 : 0) | opcode.rawValue)
        let count = payload.count
        if count < 126 {
            out.append(0x80 | UInt8(count))
        } else if count <= 0xFFFF {
            out.append(0x80 | 126)
            out.append(UInt8(count >> 8))
            out.append(UInt8(count & 0xFF))
        } else {
            out.append(0x80 | 127)
            for shift in stride(from: 56, through: 0, by: -8) {
                out.append(UInt8((UInt64(count) >> UInt64(shift)) & 0xFF))
            }
        }
        let key = maskKey ?? (0..<4).map { _ in UInt8.random(in: 0...255) }
        out.append(contentsOf: key)
        var masked = [UInt8](payload)
        for i in masked.indices { masked[i] ^= key[i & 3] }
        out.append(contentsOf: masked)
        return out
    }

    /// A close frame's payload: the status code, big endian.
    static func closePayload(code: UInt16) -> Data {
        Data([UInt8(code >> 8), UInt8(code & 0xFF)])
    }

    /// Parses server frames out of a byte stream.
    struct FrameParser: Sendable {
        /// Largest frame payload accepted; above it the connection is failed.
        var maxPayload: Int
        private var buffer = Data()

        init(maxPayload: Int) {
            self.maxPayload = maxPayload
        }

        mutating func append(_ data: Data) {
            buffer.append(data)
        }

        /// The next complete frame, or nil until more bytes arrive.
        mutating func next() throws -> Frame? {
            let bytes = buffer
            guard bytes.count >= 2 else { return nil }
            let start = bytes.startIndex
            let b0 = bytes[start], b1 = bytes[start + 1]
            guard b0 & 0x70 == 0 else { throw ProtocolError.reservedBits }
            guard let opcode = Opcode(rawValue: b0 & 0x0F) else { throw ProtocolError.unknownOpcode(b0 & 0x0F) }
            guard b1 & 0x80 == 0 else { throw ProtocolError.maskedServerFrame }
            let fin = b0 & 0x80 != 0
            var length = Int(b1 & 0x7F)
            var offset = 2
            if length == 126 {
                guard bytes.count >= 4 else { return nil }
                length = Int(bytes[start + 2]) << 8 | Int(bytes[start + 3])
                offset = 4
            } else if length == 127 {
                guard bytes.count >= 10 else { return nil }
                var value: UInt64 = 0
                for i in 0..<8 { value = value << 8 | UInt64(bytes[start + 2 + i]) }
                guard value <= UInt64(Int.max) else { throw ProtocolError.messageTooLarge(Int.max) }
                length = Int(value)
                offset = 10
            }
            if opcode.isControl, !fin || length > 125 { throw ProtocolError.badControlFrame }
            guard length <= maxPayload else { throw ProtocolError.messageTooLarge(length) }
            guard bytes.count >= offset + length else { return nil }
            let payload = Data(bytes[(start + offset)..<(start + offset + length)])
            buffer = Data(bytes[(start + offset + length)...])
            return Frame(fin: fin, opcode: opcode, payload: payload)
        }
    }

    /// Joins fragmented data frames into whole messages; control frames pass through.
    struct MessageAssembler: Sendable {
        var maxMessage: Int
        private var opcode: Opcode?
        private var parts = Data()

        init(maxMessage: Int) {
            self.maxMessage = maxMessage
        }

        /// A whole message (or control frame) once `frame` completes one; nil while a
        /// fragmented message is still open.
        mutating func add(_ frame: Frame) throws -> Frame? {
            if frame.opcode.isControl { return frame }
            if frame.opcode == .continuation {
                guard let open = opcode else { throw ProtocolError.unexpectedContinuation }
                parts.append(frame.payload)
                guard parts.count <= maxMessage else { throw ProtocolError.messageTooLarge(parts.count) }
                guard frame.fin else { return nil }
                defer { opcode = nil; parts = Data() }
                return Frame(fin: true, opcode: open, payload: parts)
            }
            guard opcode == nil else { throw ProtocolError.interleavedMessage }
            if frame.fin { return frame }
            opcode = frame.opcode
            parts = frame.payload
            return nil
        }
    }
}
