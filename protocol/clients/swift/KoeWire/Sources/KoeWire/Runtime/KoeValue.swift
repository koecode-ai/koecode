// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation

/// A free MessagePack / JSON value: what a KoeWire frame holds before it is
/// read into the generated types, and the type of the schema's `x-any` fields
/// (the only place where `.nil` is allowed).
///
/// Integers are normalised when read: every width and signedness becomes
/// `.int`, except an unsigned value above `Int64.max`, which stays `.uint`.
/// So `5` written as uint8, int32 or uint64 is always `.int(5)`.
public enum KoeValue: Sendable, Hashable {
    case `nil`
    case bool(Bool)
    case int(Int64)
    case uint(UInt64)
    case double(Double)
    case string(String)
    case binary(Data)
    case array([KoeValue])
    case map([String: KoeValue])

    /// An unsigned integer, as `.int` when it fits.
    public static func unsigned(_ u: UInt64) -> KoeValue {
        u <= UInt64(Int64.max) ? .int(Int64(u)) : .uint(u)
    }

    public var isNil: Bool {
        if case .nil = self { return true }
        return false
    }

    /// The fields of a map, or nil.
    public var mapValue: [String: KoeValue]? {
        if case .map(let m) = self { return m }
        return nil
    }

    public var arrayValue: [KoeValue]? {
        if case .array(let a) = self { return a }
        return nil
    }

    public var stringValue: String? {
        if case .string(let s) = self { return s }
        return nil
    }

    /// The value of a map's key; nil for other values.
    public subscript(key: String) -> KoeValue? {
        mapValue?[key]
    }

    /// Integers compare by value whatever their case; everything else
    /// structurally.
    public static func == (lhs: KoeValue, rhs: KoeValue) -> Bool {
        switch (lhs, rhs) {
        case (.nil, .nil): return true
        case let (.bool(a), .bool(b)): return a == b
        case let (.int(a), .int(b)): return a == b
        case let (.uint(a), .uint(b)): return a == b
        case let (.int(a), .uint(b)), let (.uint(b), .int(a)): return a >= 0 && UInt64(a) == b
        case let (.double(a), .double(b)): return a == b || (a.isNaN && b.isNaN)
        case let (.string(a), .string(b)): return a == b
        case let (.binary(a), .binary(b)): return a == b
        case let (.array(a), .array(b)): return a == b
        case let (.map(a), .map(b)): return a == b
        default: return false
        }
    }

    public func hash(into hasher: inout Hasher) {
        switch self {
        case .nil: hasher.combine(0)
        case .bool(let b): hasher.combine(1); hasher.combine(b)
        case .int(let i): hasher.combine(2); hasher.combine(i)
        case .uint(let u):
            if u <= UInt64(Int64.max) {
                hasher.combine(2); hasher.combine(Int64(u))
            } else {
                hasher.combine(3); hasher.combine(u)
            }
        case .double(let d): hasher.combine(4); hasher.combine(d.isNaN ? .nan : d)
        case .string(let s): hasher.combine(5); hasher.combine(s)
        case .binary(let d): hasher.combine(6); hasher.combine(d)
        case .array(let a): hasher.combine(7); hasher.combine(a)
        case .map(let m): hasher.combine(8); hasher.combine(m)
        }
    }
}

// MARK: - Literals (handy for building frames and in tests)

extension KoeValue: ExpressibleByNilLiteral, ExpressibleByBooleanLiteral, ExpressibleByIntegerLiteral,
    ExpressibleByFloatLiteral, ExpressibleByStringLiteral, ExpressibleByArrayLiteral,
    ExpressibleByDictionaryLiteral
{
    public init(nilLiteral: ()) { self = .nil }
    public init(booleanLiteral value: Bool) { self = .bool(value) }
    public init(integerLiteral value: Int64) { self = .int(value) }
    public init(floatLiteral value: Double) { self = .double(value) }
    public init(stringLiteral value: String) { self = .string(value) }
    public init(arrayLiteral elements: KoeValue...) { self = .array(elements) }
    public init(dictionaryLiteral elements: (String, KoeValue)...) {
        var m = [String: KoeValue](minimumCapacity: elements.count)
        for (k, v) in elements { m[k] = v }
        self = .map(m)
    }
}

// MARK: - Codable (JSON through JSONEncoder/JSONDecoder)

extension KoeValue: Codable {
    public init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        if c.decodeNil() {
            self = .nil
        } else if let b = try? c.decode(Bool.self) {
            self = .bool(b)
        } else if let i = try? c.decode(Int64.self) {
            self = .int(i)
        } else if let u = try? c.decode(UInt64.self) {
            self = .uint(u)
        } else if let d = try? c.decode(Double.self) {
            self = .double(d)
        } else if let s = try? c.decode(String.self) {
            self = .string(s)
        } else if let a = try? c.decode([KoeValue].self) {
            self = .array(a)
        } else if let m = try? c.decode([String: KoeValue].self) {
            self = .map(m)
        } else {
            throw DecodingError.dataCorruptedError(in: c, debugDescription: "not a KoeValue")
        }
    }

    /// Binary values are written as base64 strings, as in JSON frames.
    public func encode(to encoder: Encoder) throws {
        var c = encoder.singleValueContainer()
        switch self {
        case .nil: try c.encodeNil()
        case .bool(let b): try c.encode(b)
        case .int(let i): try c.encode(i)
        case .uint(let u): try c.encode(u)
        case .double(let d): try c.encode(d)
        case .string(let s): try c.encode(s)
        case .binary(let d): try c.encode(d.base64EncodedString())
        case .array(let a): try c.encode(a)
        case .map(let m): try c.encode(m)
        }
    }
}
