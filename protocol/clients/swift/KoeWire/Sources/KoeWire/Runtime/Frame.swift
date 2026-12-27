// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation

/// A message of the catalog: every generated message type conforms.
public protocol KoeMessage: KoeValueConvertible, Equatable {
    static var messageType: MessageType { get }
    /// The message wrapped in `Message`.
    var asMessage: Message { get }
}

/// Who sends a message.
public enum Direction: String, Sendable {
    case serverToClient = "s2c"
    case clientToServer = "c2s"
    case both
}

/// A message of the catalog, as the schema describes it (extensions x-*).
public struct MessageInfo: Sendable, Equatable {
    public let direction: Direction
    /// Never replayed by resync (no `seq`).
    public let ephemeral: Bool
    /// Documentation area.
    public let area: String
    /// Capability the message needs, if any.
    public let capability: Capability?
}

/// One KoeWire frame: a flat map with `type` (`session.patch`), the
/// engine's sequence number `seq` (events only, >= 1), and the fields of the
/// message.
public struct Frame: Sendable, Equatable {
    /// The engine's sequence number (>= 1), present on events only.
    public var seq: UInt64?
    public var message: Message
    /// Set by `decode` when the frame has a known type but could not be read
    /// as it (a required field missing, a field of the wrong kind, a null):
    /// `message` is then `.unknown`, so the caller can log it and go on.
    public var decodeError: KoeWireError?

    public init(_ message: Message, seq: UInt64? = nil) {
        self.message = message
        self.seq = seq
    }

    public init<M: KoeMessage>(_ message: M, seq: UInt64? = nil) {
        self.init(message.asMessage, seq: seq)
    }

    /// The frame's `type`.
    public var type: String { message.type.rawValue }

    /// Reads one frame, MessagePack or JSON text (told apart by the first
    /// byte, see `KoeProtocol.isMessagePack`), with the strict rules of
    /// KoeWire (see `KC`). Unknown fields are ignored. A type this package
    /// does not know is returned as `.unknown` without error; a known type
    /// that fails to read is returned as `.unknown` with `decodeError` set. It
    /// throws only when the bytes are not a frame: broken encoding, no `type`
    /// string, or a `seq` that is not an integer >= 1.
    public static func decode(_ data: Data) throws -> Frame {
        if KoeProtocol.isMessagePack(data) {
            return try decode(value: MessagePackReader.read(data), json: false)
        }
        if KoeProtocol.isJSONObject(data) {
            return try decode(value: KoeJSON.read(data), json: true)
        }
        throw KoeWireError.notAFrame
    }

    /// `decode` for a frame already read into a value. With `json`, bin
    /// fields are read from base64 strings.
    public static func decode(value: KoeValue, json: Bool = false) throws -> Frame {
        guard case .map(var fields) = value else { throw KoeWireError.notAFrame }
        guard case .string(let type)? = fields["type"], !type.isEmpty else { throw KoeWireError.noType }
        var seq: UInt64?
        if let s = fields["seq"] {
            // Strict like any integer field: no null, no float, no bool.
            let ctx = KoeContext(path: "seq", json: json)
            guard let n = try? KC.int.read(s, ctx), n >= 1 else {
                throw KoeWireError.badSeq(type: type)
            }
            seq = UInt64(n)
        }
        fields["type"] = nil
        fields["seq"] = nil
        let rest = KoeValue.map(fields)
        let messageType = MessageType(rawValue: type)
        do {
            let message = try Message.read(messageType, rest, KoeContext(path: "", json: json))
            return Frame(message, seq: seq)
        } catch let error as KoeWireError {
            var f = Frame(.unknown(type, rest), seq: seq)
            f.decodeError = error
            return f
        }
    }

    /// The frame as one map: the message's fields, `type` and `seq`.
    public func toValue() -> KoeValue {
        var m = message.toValue().mapValue ?? [:]
        m["type"] = .string(type)
        if let seq { m["seq"] = .unsigned(seq) }
        return .map(m)
    }

    /// The frame as MessagePack: keys as the schema names them, absent
    /// optionals omitted (never null), integers in their shortest form, bin
    /// fields as bin, numbers as float64, map keys sorted.
    public func encode() -> Data {
        MessagePackWriter.write(toValue())
    }

    /// The frame as JSON text (bin fields as base64 strings).
    public func encodeJSON() -> Data {
        KoeJSON.write(toValue())
    }
}

/// Facts about the protocol; the versions are generated from the schema.
public enum KoeProtocol {
    /// Whether the bytes start like a MessagePack map (fixmap, map16 or
    /// map32); a JSON frame starts with `{`.
    public static func isMessagePack(_ data: Data) -> Bool {
        guard let c = data.first else { return false }
        return (0x80...0x8f).contains(c) || c == 0xde || c == 0xdf
    }

    static func isJSONObject(_ data: Data) -> Bool {
        data.first(where: { ![0x20, 0x09, 0x0a, 0x0d].contains($0) }) == UInt8(ascii: "{")
    }
}

// MARK: - rpc

/// An rpc method of the schema (schema/koewire/rpc/<method>.json), with its typed
/// params and result. The generated `RPCMethods.EngineInfo`… conform.
/// A method type is only its name and its types, with no state, so its
/// conformance is never isolated to an actor (SendableMetatype): a caller on
/// one actor can hand it to a client on another.
public protocol RPCMethod: SendableMetatype {
    associatedtype Params: KoeValueConvertible
    associatedtype Result: KoeValueConvertible
    /// The wire name, `engine.info`.
    static var name: String { get }
}

extension RPCError: Swift.Error {}

extension RPC {
    /// The rpc that calls method M.
    public init<M: RPCMethod>(id: String, _: M.Type, params: M.Params) {
        self.init(id: id, method: M.name, params: params.toValue().mapValue ?? [:])
    }

    /// The params of an rpc that calls method M, read with the strict rules
    /// (see `readFree`).
    public func params<M: RPCMethod>(_: M.Type) throws -> M.Params {
        try readFree(M.Params.self, .map(params ?? [:]), path: "params")
    }
}

extension RPCResult {
    /// The successful rpc_result of method M.
    public init<M: RPCMethod>(id: String, _: M.Type, asOfSeq: Int64? = nil, result: M.Result) {
        self.init(id: id, asOfSeq: asOfSeq, result: result.toValue().mapValue ?? [:])
    }

    /// The rpc_result that answers call id with an error.
    public static func failure(id: String, code: RPCErrorCode, message: String) -> RPCResult {
        RPCResult(id: id, error: RPCError(code: code, message: message))
    }

    /// The result of method M, read with the strict rules (see `readFree`);
    /// an error result is thrown as `RPCError`.
    public func result<M: RPCMethod>(_: M.Type) throws -> M.Result {
        if let error { throw error }
        return try readFree(M.Result.self, .map(result ?? [:]), path: "result")
    }
}

/// Reads typed params or a typed result out of the free map of an `rpc` /
/// `rpc_result`. The map does not remember whether the frame came as
/// MessagePack or as JSON, so a bin field of the method may hold MessagePack
/// bin or a base64 string; every other rule is as strict as for a frame.
private func readFree<T: KoeValueConvertible>(_: T.Type, _ value: KoeValue, path: String) throws -> T {
    guard let R = T.self as? KoeFieldsReadable.Type else { return try T(value: value) }
    // swiftlint:disable:next force_cast
    return try R.init(reader: KoeReader(value, KoeContext(path: path, json: true))) as! T
}
