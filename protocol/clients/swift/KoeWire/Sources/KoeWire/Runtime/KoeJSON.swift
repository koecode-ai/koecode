// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation

/// JSON text ↔ `KoeValue`, for KoeWire frames sent as WebSocket text.
///
/// Its own small parser keeps the kind of each literal: an integer literal is
/// `.int` (or `.uint` above `Int64.max`), a number with a fraction or exponent
/// is `.double` (so `80.0` is not an integer), and `true`/`false` are never
/// 1/0. Writing sorts map keys, so the output is deterministic, writes
/// `.binary` as base64 and a whole double with `.0`, so it reads back as a
/// float.
public enum KoeJSON {
    public static let maxDepth = MessagePackReader.maxDepth

    public static func read(_ data: Data) throws -> KoeValue {
        var p = Parser(bytes: [UInt8](data))
        p.skipSpace()
        let v = try p.value(depth: 0)
        p.skipSpace()
        guard p.pos == p.bytes.count else { throw p.error("trailing characters") }
        return v
    }

    public static func write(_ value: KoeValue) -> Data {
        var out = ""
        write(value, into: &out)
        return Data(out.utf8)
    }

    private static func write(_ value: KoeValue, into out: inout String) {
        switch value {
        case .nil: out += "null"
        case .bool(let b): out += b ? "true" : "false"
        case .int(let i): out += String(i)
        case .uint(let u): out += String(u)
        case .double(let d):
            if !d.isFinite {
                out += "null"
            } else if d == d.rounded(), abs(d) < 1e15 {
                out += String(Int64(d)) + ".0"
            } else {
                out += "\(d)"
            }
        case .string(let s): writeString(s, into: &out)
        case .binary(let d): writeString(d.base64EncodedString(), into: &out)
        case .array(let a):
            out += "["
            for (i, e) in a.enumerated() {
                if i > 0 { out += "," }
                write(e, into: &out)
            }
            out += "]"
        case .map(let m):
            out += "{"
            for (i, k) in m.keys.sorted().enumerated() {
                if i > 0 { out += "," }
                writeString(k, into: &out)
                out += ":"
                write(m[k]!, into: &out)
            }
            out += "}"
        }
    }

    private static func writeString(_ s: String, into out: inout String) {
        out += "\""
        for u in s.unicodeScalars {
            switch u {
            case "\"": out += "\\\""
            case "\\": out += "\\\\"
            case "\n": out += "\\n"
            case "\r": out += "\\r"
            case "\t": out += "\\t"
            case "\u{08}": out += "\\b"
            case "\u{0C}": out += "\\f"
            default:
                if u.value < 0x20 {
                    let hex = String(u.value, radix: 16)
                    out += "\\u" + String(repeating: "0", count: 4 - hex.count) + hex
                } else {
                    out.unicodeScalars.append(u)
                }
            }
        }
        out += "\""
    }

    private struct Parser {
        let bytes: [UInt8]
        var pos = 0

        func error(_ msg: String) -> KoeWireError {
            .malformed("json: \(msg) at offset \(pos)")
        }

        mutating func skipSpace() {
            while pos < bytes.count, [0x20, 0x09, 0x0a, 0x0d].contains(bytes[pos]) { pos += 1 }
        }

        mutating func value(depth: Int) throws -> KoeValue {
            guard depth <= KoeJSON.maxDepth else { throw error("nested too deep") }
            guard pos < bytes.count else { throw error("unexpected end") }
            switch bytes[pos] {
            case UInt8(ascii: "{"): return try object(depth: depth)
            case UInt8(ascii: "["): return try array(depth: depth)
            case UInt8(ascii: "\""): return .string(try string())
            case UInt8(ascii: "t"): try literal("true"); return .bool(true)
            case UInt8(ascii: "f"): try literal("false"); return .bool(false)
            case UInt8(ascii: "n"): try literal("null"); return .nil
            default: return try number()
            }
        }

        mutating func literal(_ word: String) throws {
            let w = Array(word.utf8)
            guard bytes.count - pos >= w.count, Array(bytes[pos..<pos + w.count]) == w else {
                throw error("invalid literal")
            }
            pos += w.count
        }

        mutating func expect(_ c: UInt8) throws {
            skipSpace()
            guard pos < bytes.count, bytes[pos] == c else {
                throw error("expected '\(Character(Unicode.Scalar(c)))'")
            }
            pos += 1
        }

        mutating func object(depth: Int) throws -> KoeValue {
            pos += 1
            var m = [String: KoeValue]()
            skipSpace()
            if pos < bytes.count, bytes[pos] == UInt8(ascii: "}") {
                pos += 1
                return .map(m)
            }
            while true {
                skipSpace()
                guard pos < bytes.count, bytes[pos] == UInt8(ascii: "\"") else { throw error("expected a key") }
                let key = try string()
                try expect(UInt8(ascii: ":"))
                skipSpace()
                m[key] = try value(depth: depth + 1)
                skipSpace()
                guard pos < bytes.count else { throw error("unexpected end") }
                if bytes[pos] == UInt8(ascii: ",") {
                    pos += 1
                    continue
                }
                try expect(UInt8(ascii: "}"))
                return .map(m)
            }
        }

        mutating func array(depth: Int) throws -> KoeValue {
            pos += 1
            var a = [KoeValue]()
            skipSpace()
            if pos < bytes.count, bytes[pos] == UInt8(ascii: "]") {
                pos += 1
                return .array(a)
            }
            while true {
                skipSpace()
                a.append(try value(depth: depth + 1))
                skipSpace()
                guard pos < bytes.count else { throw error("unexpected end") }
                if bytes[pos] == UInt8(ascii: ",") {
                    pos += 1
                    continue
                }
                try expect(UInt8(ascii: "]"))
                return .array(a)
            }
        }

        mutating func hex4() throws -> UInt32 {
            guard bytes.count - pos >= 4 else { throw error("bad \\u escape") }
            var v: UInt32 = 0
            for _ in 0..<4 {
                guard let d = Character(Unicode.Scalar(bytes[pos])).hexDigitValue else { throw error("bad \\u escape") }
                v = v << 4 | UInt32(d)
                pos += 1
            }
            return v
        }

        mutating func string() throws -> String {
            pos += 1  // opening quote
            var raw = [UInt8]()
            while true {
                guard pos < bytes.count else { throw error("unterminated string") }
                let c = bytes[pos]
                pos += 1
                switch c {
                case UInt8(ascii: "\""):
                    guard let s = String(bytes: raw, encoding: .utf8) else { throw error("string is not UTF-8") }
                    return s
                case UInt8(ascii: "\\"):
                    guard pos < bytes.count else { throw error("unterminated string") }
                    let e = bytes[pos]
                    pos += 1
                    switch e {
                    case UInt8(ascii: "\""), UInt8(ascii: "\\"), UInt8(ascii: "/"): raw.append(e)
                    case UInt8(ascii: "b"): raw.append(0x08)
                    case UInt8(ascii: "f"): raw.append(0x0c)
                    case UInt8(ascii: "n"): raw.append(0x0a)
                    case UInt8(ascii: "r"): raw.append(0x0d)
                    case UInt8(ascii: "t"): raw.append(0x09)
                    case UInt8(ascii: "u"):
                        var cp = try hex4()
                        if (0xd800..<0xdc00).contains(cp), bytes.count - pos >= 6,
                            bytes[pos] == UInt8(ascii: "\\"), bytes[pos + 1] == UInt8(ascii: "u")
                        {
                            let save = pos
                            pos += 2
                            let lo = try hex4()
                            if (0xdc00..<0xe000).contains(lo) {
                                cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
                            } else {
                                pos = save
                            }
                        }
                        let scalar = Unicode.Scalar(cp) ?? "\u{FFFD}"
                        raw.append(contentsOf: Array(String(scalar).utf8))
                    default: throw error("bad escape")
                    }
                default:
                    if c < 0x20 { throw error("control character in string") }
                    raw.append(c)
                }
            }
        }

        mutating func number() throws -> KoeValue {
            let start = pos
            var isFloat = false
            if pos < bytes.count, bytes[pos] == UInt8(ascii: "-") { pos += 1 }
            let digitsStart = pos
            while pos < bytes.count {
                let c = bytes[pos]
                if c >= UInt8(ascii: "0") && c <= UInt8(ascii: "9") {
                    pos += 1
                } else if c == UInt8(ascii: ".") || c == UInt8(ascii: "e") || c == UInt8(ascii: "E")
                    || ((c == UInt8(ascii: "+") || c == UInt8(ascii: "-")) && pos > digitsStart)
                {
                    isFloat = true
                    pos += 1
                } else {
                    break
                }
            }
            guard pos > digitsStart, let text = String(bytes: bytes[start..<pos], encoding: .ascii) else {
                throw error("unexpected character")
            }
            if !isFloat {
                if let i = Int64(text) { return .int(i) }
                if let u = UInt64(text) { return .uint(u) }
            }
            guard let d = Double(text), d.isFinite else { throw error("invalid number \(text)") }
            return .double(d)
        }
    }
}
