// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Arithmetic modulo p = 2^255 − 19, only what the Elligator2 map of the PIN exchange needs
/// (CryptoKit exposes X25519 but not the field). It is the one piece of
/// the exchange written by hand, so it stays in this file.
///
/// Representation and operations follow TweetNaCl's `gf`: 16 signed 64-bit limbs of 16 bits,
/// little-endian, reduced lazily. Every operation runs the same instructions and touches the
/// same limbs whatever the values: no branch and no index depends on a secret (the exponents
/// are the fixed public constants p − 2 and (p − 1) / 2; the select is a mask). The shared
/// vectors (`draft` and `generators`, through both branches of the map) cover it.
nonisolated enum EngineCPaceField {
    typealias Element = [Int64]

    static let zero: Element = Array(repeating: 0, count: 16)
    static let one: Element = [1] + Array(repeating: 0, count: 15)
    /// The Montgomery parameter A = 486662 = 0x76d06 of Curve25519.
    static let curveA: Element = [0x6d06, 0x7] + Array(repeating: 0, count: 14)

    /// RFC 7748's decodeUCoordinate for 255 bits: the top bit is ignored. The value may be
    /// up to 2^255 − 1; the operations reduce it.
    static func decode(_ bytes: [UInt8]) -> Element {
        precondition(bytes.count == 32)
        var element = zero
        for i in 0..<16 {
            element[i] = Int64(bytes[2 * i]) | (Int64(bytes[2 * i + 1]) << 8)
        }
        element[15] &= 0x7fff
        return element
    }

    /// The canonical 32-byte little-endian encoding (fully reduced below p).
    static func encode(_ element: Element) -> [UInt8] {
        var t = element
        carry(&t)
        carry(&t)
        carry(&t)
        // Twice: subtract p and keep the difference unless it borrowed.
        for _ in 0..<2 {
            var m = zero
            m[0] = t[0] &- 0xffed
            for i in 1..<15 {
                m[i] = t[i] &- 0xffff &- ((m[i - 1] >> 16) & 1)
                m[i - 1] &= 0xffff
            }
            m[15] = t[15] &- 0x7fff &- ((m[14] >> 16) & 1)
            let borrow = (m[15] >> 16) & 1
            m[14] &= 0xffff
            conditionalSwap(&t, &m, 1 &- borrow)
        }
        var bytes = [UInt8](repeating: 0, count: 32)
        for i in 0..<16 {
            bytes[2 * i] = UInt8(truncatingIfNeeded: t[i])
            bytes[2 * i + 1] = UInt8(truncatingIfNeeded: t[i] >> 8)
        }
        return bytes
    }

    static func add(_ a: Element, _ b: Element) -> Element {
        var out = zero
        for i in 0..<16 { out[i] = a[i] &+ b[i] }
        return out
    }

    static func subtract(_ a: Element, _ b: Element) -> Element {
        var out = zero
        for i in 0..<16 { out[i] = a[i] &- b[i] }
        return out
    }

    static func negate(_ a: Element) -> Element {
        subtract(zero, a)
    }

    static func multiply(_ a: Element, _ b: Element) -> Element {
        var t = [Int64](repeating: 0, count: 31)
        for i in 0..<16 {
            for j in 0..<16 {
                t[i + j] = t[i + j] &+ a[i] &* b[j]
            }
        }
        // 2^256 ≡ 38 (mod p).
        for i in 0..<15 {
            t[i] = t[i] &+ 38 &* t[i + 16]
        }
        var out = Array(t[0..<16])
        carry(&out)
        carry(&out)
        return out
    }

    static func square(_ a: Element) -> Element {
        multiply(a, a)
    }

    /// a^(p − 2): the inverse, and 0 for 0 (RFC 9380's inv0).
    static func invert(_ a: Element) -> Element {
        // p − 2 = 2^255 − 21: bits 254…0 set except bits 2 and 4.
        power(a, highestBit: 254) { $0 != 2 && $0 != 4 }
    }

    /// Whether a is a square (0 included), as RFC 9380's is_square: a^((p − 1) / 2) is not
    /// −1. 1 or 0, without a branch.
    static func isSquare(_ a: Element) -> Int64 {
        // (p − 1) / 2 = 2^254 − 10: bits 253…0 set except bits 0 and 3.
        let chi = encode(power(a, highestBit: 253) { $0 != 0 && $0 != 3 })
        let minusOne = encode(negate(one))
        var difference: UInt8 = 0
        for i in 0..<32 { difference |= chi[i] ^ minusOne[i] }
        // 1 when they differ (a square), 0 when chi is −1.
        return Int64((UInt16(difference) &+ 0xff) >> 8)
    }

    /// `a` when `choice` is 1, `b` when it is 0; `choice` must be 0 or 1.
    static func select(_ a: Element, _ b: Element, choice: Int64) -> Element {
        var first = b
        var second = a
        conditionalSwap(&first, &second, choice)
        return first
    }

    /// map_to_curve_elligator2_curve25519 of RFC 9380 §6.7.1 (Z = 2), only the u coordinate
    /// (CPace draft §8.1 and A.5): v = −A / (1 + 2r²); v when v³ + Av² + v is a square,
    /// −v − A otherwise. Encoded canonically.
    static func elligator2(_ r: Element) -> [UInt8] {
        var denominator = square(r)
        denominator = add(denominator, denominator)
        denominator = add(denominator, one)
        let v = negate(multiply(invert(denominator), curveA))
        // gx = v · (v² + A·v + 1)
        let gx = multiply(add(add(square(v), multiply(curveA, v)), one), v)
        let other = subtract(negate(v), curveA)
        return encode(select(v, other, choice: isSquare(gx)))
    }

    // MARK: Internals

    /// TweetNaCl's car25519: each limb back to 16 bits, the top carry folded in as ×38.
    private static func carry(_ o: inout Element) {
        for i in 0..<16 {
            o[i] = o[i] &+ (1 << 16)
            let c = o[i] >> 16
            if i < 15 {
                o[i + 1] = o[i + 1] &+ c &- 1
            } else {
                o[0] = o[0] &+ 38 &* (c &- 1)
            }
            o[i] = o[i] &- (c << 16)
        }
    }

    /// Swaps p and q when `bit` is 1, leaves them when 0, with a mask.
    private static func conditionalSwap(_ p: inout Element, _ q: inout Element, _ bit: Int64) {
        let mask = ~(bit &- 1)
        for i in 0..<16 {
            let t = mask & (p[i] ^ q[i])
            p[i] ^= t
            q[i] ^= t
        }
    }

    /// a raised to a fixed public exponent, given by its highest bit (set) and which of the
    /// lower bits are set: square and multiply, the same steps for every a.
    private static func power(_ a: Element, highestBit: Int, bitSet: (Int) -> Bool) -> Element {
        var c = a
        for bit in stride(from: highestBit - 1, through: 0, by: -1) {
            c = square(c)
            if bitSet(bit) { c = multiply(c, a) }
        }
        return c
    }
}
