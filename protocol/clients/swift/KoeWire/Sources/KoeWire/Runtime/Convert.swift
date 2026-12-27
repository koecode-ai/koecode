// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation

/// An error of the codec.
public enum KoeWireError: Swift.Error, Sendable, Equatable, CustomStringConvertible {
    /// The bytes are neither a MessagePack map nor a JSON object.
    case notAFrame
    /// The frame has no `type` string.
    case noType
    /// The frame's `seq` is present but not an integer >= 1.
    case badSeq(type: String)
    /// The MessagePack or JSON is broken.
    case malformed(String)
    /// A field could not be read; path is dotted from the message
    /// (`session.pending_permission.question.answers.0`).
    case field(path: String, reason: String)

    public var description: String {
        switch self {
        case .notAFrame: return "koewire: not a MessagePack map or JSON object"
        case .noType: return "koewire: frame without type"
        case .badSeq(let t): return "koewire: \(t): seq is not an integer >= 1"
        case .malformed(let m): return "koewire: \(m)"
        case .field(let p, let r): return "koewire: \(p): \(r)"
        }
    }
}

/// A type of the schema that converts to and from `KoeValue`: the generated
/// messages, defs and rpc params/results.
public protocol KoeValueConvertible: Sendable {
    /// Reads the value with the strict rules of KoeWire (see `KC`).
    init(value: KoeValue) throws
    /// The value to write: absent optionals are left out.
    func toValue() -> KoeValue
}

/// What a converter knows about the frame being read.
struct KoeContext {
    /// Dotted path of the value being read, for errors.
    var path: String
    /// True when the frame came as JSON text: bin fields are base64 strings.
    var json: Bool

    func appending(_ key: String) -> KoeContext {
        KoeContext(path: path.isEmpty ? key : path + "." + key, json: json)
    }

    func fail(_ reason: String) -> KoeWireError {
        .field(path: path.isEmpty ? "(value)" : path, reason: reason)
    }
}

/// Generated types read their fields through a reader.
protocol KoeFieldsReadable: Sendable {
    init(reader: KoeReader) throws
}

/// The fields of one object being read. Fields the type does not know are
/// ignored.
struct KoeReader {
    let fields: [String: KoeValue]
    let context: KoeContext

    init(_ value: KoeValue, _ context: KoeContext) throws {
        guard case .map(let m) = value else { throw context.fail("want map, got \(value.kindName)") }
        fields = m
        self.context = context
    }

    /// A required field. Missing is an error, and so is null: KoeWire
    /// has no null fields.
    func req<T>(_ key: String, _ conv: KoeConv<T>) throws -> T {
        let ctx = context.appending(key)
        guard let v = fields[key] else { throw ctx.fail("required field missing") }
        guard !v.isNil else { throw ctx.fail(KC.nullNotAllowed) }
        return try conv.read(v, ctx)
    }

    /// An optional field: absent is nil; present with null is an error (an
    /// absent optional is omitted, never written as null).
    func opt<T>(_ key: String, _ conv: KoeConv<T>) throws -> T? {
        guard let v = fields[key] else { return nil }
        let ctx = context.appending(key)
        guard !v.isNil else { throw ctx.fail(KC.nullNotAllowed) }
        return try conv.read(v, ctx)
    }
}

extension KoeValue {
    var kindName: String {
        switch self {
        case .nil: return "null"
        case .bool: return "bool"
        case .int, .uint: return "integer"
        case .double: return "float"
        case .string: return "string"
        case .binary: return "bin"
        case .array: return "array"
        case .map: return "map"
        }
    }
}

/// Reads one value of a field into a Swift type.
struct KoeConv<T>: Sendable {
    let read: @Sendable (KoeValue, KoeContext) throws -> T
}

/// The converters the generated code uses (one per kind of the schema). They
/// are strict: a value of another MessagePack/JSON kind is an error, with no
/// conversion between kinds (KoeWire has no tolerated quirks).
enum KC {
    static let nullNotAllowed = "null is not allowed: omit the field"

    /// A MessagePack str (JSON string) only; a bin is an error.
    static let string = KoeConv<String> { v, ctx in
        guard case .string(let s) = v else { throw ctx.fail("want string, got \(v.kindName)") }
        return s
    }

    /// An integer of any MessagePack width and signedness that fits in
    /// int64. A float (even a whole one, JSON `1.0` included) or a bool is an
    /// error.
    static let int = KoeConv<Int64> { v, ctx in
        switch v {
        case .int(let i): return i
        case .uint(let u): throw ctx.fail("integer \(u) does not fit in int64")
        default: throw ctx.fail("want integer, got \(v.kindName)")
        }
    }

    /// A number: float or integer.
    static let double = KoeConv<Double> { v, ctx in
        switch v {
        case .double(let d): return d
        case .int(let i): return Double(i)
        case .uint(let u): return Double(u)
        default: throw ctx.fail("want number, got \(v.kindName)")
        }
    }

    /// A bool only; the integers 0 and 1 are an error.
    static let bool = KoeConv<Bool> { v, ctx in
        guard case .bool(let b) = v else { throw ctx.fail("want boolean, got \(v.kindName)") }
        return b
    }

    /// A bin field (`x-encoding: bin`): MessagePack bin, or a base64 string
    /// when the frame came as JSON text. A MessagePack str is an error.
    static let bytes = KoeConv<Data> { v, ctx in
        switch v {
        case .binary(let d): return d
        case .string(let s) where ctx.json:
            guard let d = Data(base64Encoded: s) else { throw ctx.fail("want base64 bytes") }
            return d
        default: throw ctx.fail("want bin, got \(v.kindName)")
        }
    }

    /// A free value (`x-any`), kept as it is: the only place where null is
    /// allowed.
    static let any = KoeConv<KoeValue> { v, _ in v }

    static func array<E>(_ elem: KoeConv<E>) -> KoeConv<[E]> {
        KoeConv<[E]> { v, ctx in
            guard case .array(let a) = v else { throw ctx.fail("want array, got \(v.kindName)") }
            var out = [E]()
            out.reserveCapacity(a.count)
            for (i, e) in a.enumerated() {
                out.append(try elem.read(e, ctx.appending(String(i))))
            }
            return out
        }
    }

    static func map<E>(_ elem: KoeConv<E>) -> KoeConv<[String: E]> {
        KoeConv<[String: E]> { v, ctx in
            guard case .map(let m) = v else { throw ctx.fail("want map, got \(v.kindName)") }
            var out = [String: E](minimumCapacity: m.count)
            for (k, e) in m {
                out[k] = try elem.read(e, ctx.appending(k))
            }
            return out
        }
    }

    static func object<S: KoeFieldsReadable>(_: S.Type) -> KoeConv<S> {
        KoeConv<S> { v, ctx in try S(reader: KoeReader(v, ctx)) }
    }

    /// A named string enum; values the schema does not list are kept as
    /// `.unknown`.
    static func enumeration<E: RawRepresentable & Sendable>(_: E.Type) -> KoeConv<E> where E.RawValue == String {
        KoeConv<E> { v, ctx in
            let s = try string.read(v, ctx)
            guard let e = E(rawValue: s) else { throw ctx.fail("bad enum value \(s)") }
            return e
        }
    }
}
