// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation

/// Reads MessagePack into `KoeValue` for KoeWire. Every integer width and
/// signedness is accepted (and normalised, see `KoeValue`), float32 is read
/// as a double, str and bin stay apart (`.string` / `.binary`), and map keys
/// must be str. Ext values (which the protocol never uses) are read as `.nil`,
/// so an unknown field that carries one is ignored like any other, and a
/// known field that carries one fails as a null would.
public struct MessagePackReader {
    /// Nesting deeper than this is rejected, so a hostile frame cannot
    /// exhaust the stack.
    public static let maxDepth = 256

    private let bytes: [UInt8]
    private var pos = 0

    public init(_ data: Data) {
        bytes = [UInt8](data)
    }

    /// Reads exactly one value; trailing bytes are an error.
    public static func read(_ data: Data) throws -> KoeValue {
        var r = MessagePackReader(data)
        let v = try r.readValue()
        guard r.pos == r.bytes.count else {
            throw KoeWireError.malformed("msgpack: \(r.bytes.count - r.pos) trailing bytes")
        }
        return v
    }

    /// Reads the next value.
    public mutating func readValue() throws -> KoeValue {
        try value(depth: 0)
    }

    private mutating func value(depth: Int) throws -> KoeValue {
        guard depth <= Self.maxDepth else { throw KoeWireError.malformed("msgpack: nested too deep") }
        let c = try byte()
        switch c {
        case 0x00...0x7f: return .int(Int64(c))
        case 0x80...0x8f: return try map(count: Int(c & 0x0f), depth: depth)
        case 0x90...0x9f: return try array(count: Int(c & 0x0f), depth: depth)
        case 0xa0...0xbf: return .string(try string(count: Int(c & 0x1f)))
        case 0xc0: return .nil
        case 0xc2: return .bool(false)
        case 0xc3: return .bool(true)
        case 0xc4: return .binary(try take(Int(try uint(1))))
        case 0xc5: return .binary(try take(Int(try uint(2))))
        case 0xc6: return .binary(try take(Int(try uint(4))))
        case 0xc7: return try ext(size: Int(try uint(1)))
        case 0xc8: return try ext(size: Int(try uint(2)))
        case 0xc9: return try ext(size: Int(try uint(4)))
        case 0xca: return .double(Double(Float(bitPattern: UInt32(try uint(4)))))
        case 0xcb: return .double(Double(bitPattern: try uint(8)))
        case 0xcc: return .int(Int64(try uint(1)))
        case 0xcd: return .int(Int64(try uint(2)))
        case 0xce: return .int(Int64(try uint(4)))
        case 0xcf: return .unsigned(try uint(8))
        case 0xd0: return .int(Int64(Int8(truncatingIfNeeded: try uint(1))))
        case 0xd1: return .int(Int64(Int16(truncatingIfNeeded: try uint(2))))
        case 0xd2: return .int(Int64(Int32(truncatingIfNeeded: try uint(4))))
        case 0xd3: return .int(Int64(bitPattern: try uint(8)))
        case 0xd4: return try ext(size: 1)
        case 0xd5: return try ext(size: 2)
        case 0xd6: return try ext(size: 4)
        case 0xd7: return try ext(size: 8)
        case 0xd8: return try ext(size: 16)
        case 0xd9: return .string(try string(count: Int(try uint(1))))
        case 0xda: return .string(try string(count: Int(try uint(2))))
        case 0xdb: return .string(try string(count: Int(try uint(4))))
        case 0xdc: return try array(count: Int(try uint(2)), depth: depth)
        case 0xdd: return try array(count: Int(try uint(4)), depth: depth)
        case 0xde: return try map(count: Int(try uint(2)), depth: depth)
        case 0xdf: return try map(count: Int(try uint(4)), depth: depth)
        case 0xe0...0xff: return .int(Int64(Int8(bitPattern: c)))
        default: throw KoeWireError.malformed("msgpack: reserved byte 0x\(String(c, radix: 16))")
        }
    }

    private mutating func byte() throws -> UInt8 {
        guard pos < bytes.count else { throw KoeWireError.malformed("msgpack: unexpected end") }
        defer { pos += 1 }
        return bytes[pos]
    }

    /// A big-endian unsigned integer of n bytes.
    private mutating func uint(_ n: Int) throws -> UInt64 {
        guard bytes.count - pos >= n else { throw KoeWireError.malformed("msgpack: unexpected end") }
        var v: UInt64 = 0
        for i in 0..<n { v = v << 8 | UInt64(bytes[pos + i]) }
        pos += n
        return v
    }

    private mutating func take(_ n: Int) throws -> Data {
        guard n >= 0, bytes.count - pos >= n else { throw KoeWireError.malformed("msgpack: unexpected end") }
        defer { pos += n }
        return Data(bytes[pos..<pos + n])
    }

    private mutating func string(count: Int) throws -> String {
        let d = try take(count)
        guard let s = String(data: d, encoding: .utf8) else {
            throw KoeWireError.malformed("msgpack: string is not UTF-8")
        }
        return s
    }

    private mutating func ext(size: Int) throws -> KoeValue {
        _ = try take(1 + size)  // type byte and payload
        return .nil
    }

    private mutating func array(count: Int, depth: Int) throws -> KoeValue {
        // Every element takes at least one byte: do not trust the count.
        guard count <= bytes.count - pos else { throw KoeWireError.malformed("msgpack: unexpected end") }
        var out = [KoeValue]()
        out.reserveCapacity(count)
        for _ in 0..<count { out.append(try value(depth: depth + 1)) }
        return .array(out)
    }

    private mutating func map(count: Int, depth: Int) throws -> KoeValue {
        guard count <= (bytes.count - pos) / 2 else { throw KoeWireError.malformed("msgpack: unexpected end") }
        var out = [String: KoeValue](minimumCapacity: count)
        for _ in 0..<count {
            let k = try value(depth: depth + 1)
            let key: String
            guard case .string(let s) = k else {
                throw KoeWireError.malformed("msgpack: map key is not a str")
            }
            key = s
            out[key] = try value(depth: depth + 1)
        }
        return .map(out)
    }
}

/// Writes `KoeValue` as MessagePack with the rules of KoeWire: integers in
/// their shortest form, doubles as float64, strings as str, `Data` as bin, and
/// map keys sorted so the output is deterministic.
public struct MessagePackWriter {
    public private(set) var bytes: [UInt8] = []

    public init() {}

    public static func write(_ value: KoeValue) -> Data {
        var w = MessagePackWriter()
        w.write(value)
        return Data(w.bytes)
    }

    public mutating func write(_ value: KoeValue) {
        switch value {
        case .nil: bytes.append(0xc0)
        case .bool(let b): bytes.append(b ? 0xc3 : 0xc2)
        case .int(let i): writeInt(i)
        case .uint(let u): writeUInt(u)
        case .double(let d):
            bytes.append(0xcb)
            put(d.bitPattern, 8)
        case .string(let s):
            let utf8 = Array(s.utf8)
            let n = utf8.count
            if n < 32 {
                bytes.append(0xa0 | UInt8(n))
            } else {
                header(n, 0xd9, 0xda, 0xdb)
            }
            bytes.append(contentsOf: utf8)
        case .binary(let d):
            header(d.count, 0xc4, 0xc5, 0xc6)
            bytes.append(contentsOf: d)
        case .array(let a):
            if a.count < 16 {
                bytes.append(0x90 | UInt8(a.count))
            } else {
                header(a.count, nil, 0xdc, 0xdd)
            }
            for e in a { write(e) }
        case .map(let m):
            if m.count < 16 {
                bytes.append(0x80 | UInt8(m.count))
            } else {
                header(m.count, nil, 0xde, 0xdf)
            }
            for k in m.keys.sorted() {
                write(.string(k))
                write(m[k]!)
            }
        }
    }

    private mutating func writeInt(_ i: Int64) {
        if i >= 0 {
            writeUInt(UInt64(i))
        } else if i >= -32 {
            bytes.append(UInt8(bitPattern: Int8(i)))
        } else if i >= Int64(Int8.min) {
            bytes.append(0xd0)
            put(UInt64(UInt8(bitPattern: Int8(i))), 1)
        } else if i >= Int64(Int16.min) {
            bytes.append(0xd1)
            put(UInt64(UInt16(bitPattern: Int16(i))), 2)
        } else if i >= Int64(Int32.min) {
            bytes.append(0xd2)
            put(UInt64(UInt32(bitPattern: Int32(i))), 4)
        } else {
            bytes.append(0xd3)
            put(UInt64(bitPattern: i), 8)
        }
    }

    private mutating func writeUInt(_ u: UInt64) {
        switch u {
        case 0...0x7f: bytes.append(UInt8(u))
        case 0...0xff: bytes.append(0xcc); put(u, 1)
        case 0...0xffff: bytes.append(0xcd); put(u, 2)
        case 0...0xffff_ffff: bytes.append(0xce); put(u, 4)
        default: bytes.append(0xcf); put(u, 8)
        }
    }

    /// A length header: 8-bit form (when it exists), 16 or 32.
    private mutating func header(_ n: Int, _ f8: UInt8?, _ f16: UInt8, _ f32: UInt8) {
        if let f8, n <= 0xff {
            bytes.append(f8)
            put(UInt64(n), 1)
        } else if n <= 0xffff {
            bytes.append(f16)
            put(UInt64(n), 2)
        } else {
            bytes.append(f32)
            put(UInt64(n), 4)
        }
    }

    private mutating func put(_ v: UInt64, _ n: Int) {
        for i in stride(from: n - 1, through: 0, by: -1) {
            bytes.append(UInt8(truncatingIfNeeded: v >> (UInt64(i) * 8)))
        }
    }
}
