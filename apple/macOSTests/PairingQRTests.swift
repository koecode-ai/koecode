// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import CoreImage
import XCTest
@testable import KoeCode

/// The QR of «Vincular dispositivo» stays readable with the engine's Tailcat address in the
/// link: the longest link expected is encoded and read back to the same text.
final class PairingQRTests: XCTestCase {
    /// A `tc` of `bytes` bytes or slightly more, from a real address whose relay host name
    /// is stretched to fill it.
    private func tailcatAddress(atLeast bytes: Int) throws -> String {
        for hostLength in 1...400 {
            let address = try TailcatLinkTests.address(hostLength: hostLength)
            if address.utf8.count >= bytes { return address }
        }
        throw XCTSkip("no address reached \(bytes) bytes")
    }

    func testTheLongestExpectedLinkReadsBackFromTheQR() throws {
        let tc = try tailcatAddress(atLeast: 250)
        XCTAssertGreaterThanOrEqual(tc.utf8.count, 250)
        // Five hosts, as many as an engine with several interfaces writes: IPv6 addresses
        // and a long .local name are the widest each can be.
        let hosts = [
            "192.168.100.200",
            "fd7a:115c:a1e0:ab12:4843:cd96:6258:b240",
            "2001:0db8:85a3:0000:0000:8a2e:0370:7334",
            "100.101.102.103",
            "a-rather-long-engine-name.local",
        ]
        let link = PairingLink(hosts: hosts, port: 8765,
                               fingerprint: String(repeating: "ab", count: 32),
                               token: String(repeating: "T", count: 43),
                               name: "The studio engine with a long name",
                               tailcat: tc)
        let text = link.absoluteString
        XCTAssertEqual(try PairingLink(parsing: text), link, "the link itself reads back")

        let image = try XCTUnwrap(EnginePairingModel.qrCode(for: text), "a QR for \(text.utf8.count) bytes")
        let grid = try XCTUnwrap(EnginePairingModel.qrCode(for: text, scale: 1))
        let bitmap = NSBitmapImageRep(cgImage: grid)
        let firstDark = (0..<grid.width).first { x in
            bitmap.colorAt(x: x, y: 4)?.usingColorSpace(.deviceGray)?.whiteComponent == 0
        }
        XCTAssertEqual(firstDark, 4)

        let context = try XCTUnwrap(CGContext(data: nil, width: 250, height: 250, bitsPerComponent: 8,
                                             bytesPerRow: 0, space: CGColorSpaceCreateDeviceGray(), bitmapInfo: 0))
        context.interpolationQuality = .none
        context.draw(image, in: CGRect(x: 0, y: 0, width: 250, height: 250))
        let decoded = Self.decodeQR(try XCTUnwrap(context.makeImage()))
        XCTAssertEqual(decoded, [text], "the QR of a \(text.utf8.count)-byte link reads back to the same text")
    }

    /// The texts of the QR codes CoreImage's detector finds in `image`.
    static func decodeQR(_ image: CGImage) -> [String] {
        let detector = CIDetector(ofType: CIDetectorTypeQRCode, context: nil,
                                  options: [CIDetectorAccuracy: CIDetectorAccuracyHigh])
        return (detector?.features(in: CIImage(cgImage: image)) ?? [])
            .compactMap { ($0 as? CIQRCodeFeature)?.messageString }
    }
}

