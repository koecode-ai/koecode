// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The outer checks of a Tailcat address (`tc…`), as it comes in a pairing link or in
/// `remote.tailcat`, without the Tailcat package: the Mac app does not link it, and the shared
/// client layer reads links on both platforms.
///
/// An address is `tc` followed by unpadded base64url of a CBOR map whose `p` is the engine's
/// 32-byte node public key. The checks here are the cheap, bounded ones that keep hostile text
/// away from the full parser (the Tailcat package's `TailcatAddress`, which accepts up to
/// 90 000 characters): at most `maximumLength` bytes, the alphabet, and a CBOR item that is
/// well formed, of definite lengths, not nested deeper than `maximumDepth`, fully consumed,
/// and a map with that key.
nonisolated enum TailcatAddressText {
    /// Generous for an address with a few relay regions (the engine's are about 250 bytes) and
    /// small enough for a QR code.
    static let maximumLength = 1024
    static let maximumDepth = 8

    /// `text` when it passes the checks, nil otherwise.
    static func validated(_ text: String) -> String? {
        isValid(text) ? text : nil
    }

    static func isValid(_ text: String) -> Bool {
        let utf8 = Array(text.utf8)
        guard utf8.count > 2, utf8.count <= maximumLength, utf8[0] == UInt8(ascii: "t"),
              utf8[1] == UInt8(ascii: "c") else { return false }
        guard let data = base64URLDecode(utf8.dropFirst(2)) else { return false }
        var reader = CBORSkimmer(bytes: data)
        guard let hasNodeKey = reader.topLevelMapHasNodeKey(), reader.atEnd else { return false }
        return hasNodeKey
    }

    static func base64URLDecode(_ body: ArraySlice<UInt8>) -> [UInt8]? {
        var standard = [UInt8]()
        standard.reserveCapacity(body.count + 3)
        for byte in body {
            switch byte {
            case UInt8(ascii: "A")...UInt8(ascii: "Z"), UInt8(ascii: "a")...UInt8(ascii: "z"),
                 UInt8(ascii: "0")...UInt8(ascii: "9"):
                standard.append(byte)
            case UInt8(ascii: "-"): standard.append(UInt8(ascii: "+"))
            case UInt8(ascii: "_"): standard.append(UInt8(ascii: "/"))
            default: return nil
            }
        }
        // A remainder of one character is never valid base64.
        guard standard.count % 4 != 1 else { return nil }
        standard.append(contentsOf: repeatElement(UInt8(ascii: "="), count: (4 - standard.count % 4) % 4))
        return Data(base64Encoded: Data(standard)).map { [UInt8]($0) }
    }
}

/// Walks one CBOR item (RFC 8949) checking it is well formed, without building it.
private nonisolated struct CBORSkimmer {
    let bytes: [UInt8]
    var offset = 0

    init(bytes: [UInt8]) { self.bytes = bytes }

    var atEnd: Bool { offset == bytes.count }

    /// Whether the item is a map with a text key `p` whose value is a 32-byte string; nil when
    /// the item is not well formed or not a map.
    mutating func topLevelMapHasNodeKey() -> Bool? {
        guard let head = readHead(), head.major == 5 else { return nil }
        var hasNodeKey = false
        for _ in 0..<head.argument {
            let keyStart = offset
            guard skipItem(depth: 1) else { return nil }
            let isP = bytes[keyStart..<offset].elementsEqual([0x61, UInt8(ascii: "p")])
            let valueStart = offset
            guard skipItem(depth: 1) else { return nil }
            if isP {
                // A byte string (major 2) of 32: head 0x58 0x20, then the bytes.
                hasNodeKey = offset - valueStart == 34 && bytes[valueStart] == 0x58 && bytes[valueStart + 1] == 32
            }
        }
        return hasNodeKey
    }

    private mutating func skipItem(depth: Int) -> Bool {
        guard depth <= TailcatAddressText.maximumDepth, let head = readHead() else { return false }
        switch head.major {
        case 0, 1, 7:
            return true
        case 2, 3:
            guard head.argument <= UInt64(bytes.count - offset) else { return false }
            offset += Int(head.argument)
            return true
        case 4, 5:
            let items: (partialValue: UInt64, overflow: Bool) = head.major == 5
                ? head.argument.multipliedReportingOverflow(by: 2) : (head.argument, false)
            // Each item takes at least one byte, which bounds the loop by the input.
            guard !items.overflow, items.partialValue <= UInt64(bytes.count - offset) else { return false }
            for _ in 0..<items.partialValue {
                guard skipItem(depth: depth + 1) else { return false }
            }
            return true
        case 6:
            return skipItem(depth: depth + 1)
        default:
            return false
        }
    }

    /// The major type and argument of the next head; nil for truncated input, reserved
    /// additional information or indefinite lengths (the engine never writes them).
    private mutating func readHead() -> (major: UInt8, argument: UInt64)? {
        guard offset < bytes.count else { return nil }
        let initial = bytes[offset]
        offset += 1
        let major = initial >> 5
        let info = initial & 0x1F
        let size: Int
        switch info {
        case 0..<24: return (major, UInt64(info))
        case 24: size = 1
        case 25: size = 2
        case 26: size = 4
        case 27: size = 8
        default: return nil
        }
        guard size <= bytes.count - offset else { return nil }
        let argument = bytes[offset..<offset + size].reduce(UInt64(0)) { $0 << 8 | UInt64($1) }
        offset += size
        return (major, argument)
    }
}
