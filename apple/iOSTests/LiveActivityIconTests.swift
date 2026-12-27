// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import ImageIO
import UIKit
import UniformTypeIdentifiers
import XCTest
@testable import iOS

/// The session's icon the Live Activity carries (`LiveActivityManager.sessionIcon(of:)`): what the Dynamic Island
/// and the lock screen draw, within ActivityKit's 4 KB.
@MainActor
final class LiveActivityIconTests: XCTestCase {
    /// A picture for a project's own icon as an iPhone takes it, in Display P3, 512 pixels a side, made by `paint`
    /// in a fresh context. Its wide colour is what makes the renderer work in 16 bits per channel.
    private static func picture(_ paint: (CGContext, Int) -> Void) throws -> Data {
        let side = 512
        let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.displayP3))
        let context = try XCTUnwrap(CGContext(data: nil, width: side, height: side, bitsPerComponent: 8, bytesPerRow: 0,
                                              space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        paint(context, side)
        let data = NSMutableData()
        let destination = try XCTUnwrap(CGImageDestinationCreateWithData(data, "public.png" as CFString, 1, nil))
        CGImageDestinationAddImage(destination, try XCTUnwrap(context.makeImage()), nil)
        XCTAssertTrue(CGImageDestinationFinalize(destination))
        return data as Data
    }

    /// A photo: a sky over the sea, with grain.
    private static func photo() throws -> Data {
        try picture { context, side in
            let space = CGColorSpace(name: CGColorSpace.displayP3)!
            let colors = [CGColor(colorSpace: space, components: [0.3, 0.6, 0.95, 1])!,
                          CGColor(colorSpace: space, components: [1, 0.72, 0.4, 1])!,
                          CGColor(colorSpace: space, components: [0.05, 0.3, 0.45, 1])!]
            let gradient = CGGradient(colorsSpace: space, colors: colors as CFArray, locations: [0, 0.55, 1])!
            context.drawLinearGradient(gradient, start: .zero, end: CGPoint(x: 0, y: side), options: [])
            var random = Random()
            for y in stride(from: 0, to: side, by: 2) {
                for x in stride(from: 0, to: side, by: 2) {
                    context.setFillColor(gray: random.unit(), alpha: 0.12)
                    context.fill(CGRect(x: x, y: y, width: 2, height: 2))
                }
            }
        }
    }

    /// The hardest picture to compress: every pixel random, in its colour and in its transparency.
    private static func noise() throws -> Data {
        try picture { context, side in
            var random = Random()
            for y in 0..<side {
                for x in 0..<side {
                    context.setFillColor(red: random.unit(), green: random.unit(), blue: random.unit(), alpha: random.unit())
                    context.fill(CGRect(x: x, y: y, width: 1, height: 1))
                }
            }
        }
    }

    /// The same numbers every run.
    private struct Random {
        private var state: UInt64 = 42
        mutating func unit() -> CGFloat {
            state = state &* 6_364_136_223_846_793_005 &+ 1_442_695_040_888_963_407
            return CGFloat(state >> 56) / 255
        }
    }

    private static func project(picture: Data? = nil, name: String = "Fotos de viaje",
                                icon: String = ProjectIconView.defaultSymbol) -> ProjectSummary {
        ProjectSummary(id: UUID(), name: name, color: "teal", icon: icon, customIconData: picture)
    }

    private static func properties(_ data: Data, file: StaticString, line: UInt) throws
        -> (type: String, properties: [CFString: Any]) {
        let source = try XCTUnwrap(CGImageSourceCreateWithData(data as CFData, nil), file: file, line: line)
        let type = try XCTUnwrap(CGImageSourceGetType(source) as String?, file: file, line: line)
        let properties = try XCTUnwrap(CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
                                       file: file, line: line)
        return (type, properties)
    }

    /// The icon the activity gets for the project: a PNG, or a JPEG with its transparency in a PNG mask of its size
    /// (the only images the system draws in the island and on the lock screen), within the budget, at least the
    /// icon's size in pixels, and in 8 bits per channel.
    @discardableResult
    private static func assertDrawable(_ project: ProjectSummary, file: StaticString = #filePath, line: UInt = #line)
        throws -> VoiceActivityAttributes.SessionIcon {
        let icon = try XCTUnwrap(LiveActivityManager.sessionIcon(of: project), file: file, line: line)
        XCTAssertLessThanOrEqual(icon.image.count + (icon.mask?.count ?? 0), LiveActivityManager.iconBudget,
                                 file: file, line: line)
        let image = try properties(icon.image, file: file, line: line)
        XCTAssertTrue([UTType.png.identifier, UTType.jpeg.identifier].contains(image.type),
                      "\(image.type) is not drawn by the system", file: file, line: line)
        XCTAssertEqual(image.properties[kCGImagePropertyDepth] as? Int, 8, "bits per channel", file: file, line: line)
        let width = try XCTUnwrap(image.properties[kCGImagePropertyPixelWidth] as? Int, file: file, line: line)
        XCTAssertGreaterThanOrEqual(width, Int(VoiceActivityAttributes.sessionIconSize), file: file, line: line)
        if let maskData = icon.mask {
            XCTAssertEqual(image.type, UTType.jpeg.identifier, "only a JPEG needs a mask", file: file, line: line)
            let mask = try properties(maskData, file: file, line: line)
            XCTAssertEqual(mask.type, UTType.png.identifier, file: file, line: line)
            XCTAssertEqual(mask.properties[kCGImagePropertyPixelWidth] as? Int, width, file: file, line: line)
        }
        return icon
    }

    /// A photo went as a HEIC, which the Dynamic Island and the lock screen leave empty (a grey square, and the
    /// lock screen's whole view as a placeholder). It goes as a JPEG, with its rounded corners in the mask.
    func testAProjectsPhotoGoesAsAJPEGWithItsCorners() throws {
        let icon = try Self.assertDrawable(Self.project(picture: try Self.photo()))
        let source = try XCTUnwrap(CGImageSourceCreateWithData(try XCTUnwrap(icon.mask) as CFData, nil))
        let mask = try XCTUnwrap(CGImageSourceCreateImageAtIndex(source, 0, nil))
        XCTAssertEqual(try Self.alpha(of: mask, x: 0, y: 0), 0, "a rounded corner")
        XCTAssertEqual(try Self.alpha(of: mask, x: mask.width / 2, y: mask.height / 2), 255, "the picture")
    }

    /// The initials on their colour took a HEIC as well: they are not a PNG small enough.
    func testInitialsAreDrawable() throws {
        try Self.assertDrawable(Self.project(name: "Orbit Docs 2027"))
    }

    /// A symbol is a PNG, which keeps its own transparency.
    func testASymbolIsAPNG() throws {
        let icon = try Self.assertDrawable(Self.project(icon: "fork.knife"))
        XCTAssertNil(icon.mask)
    }

    /// No picture is too big for the budget: even noise in every pixel and in its transparency fits, so the icon is
    /// never missing.
    func testEvenNoiseFitsTheBudget() throws {
        try Self.assertDrawable(Self.project(picture: try Self.noise()))
    }

    /// The alpha of one pixel of `image`, from its top left.
    private static func alpha(of image: CGImage, x: Int, y: Int) throws -> UInt8 {
        var pixel = [UInt8](repeating: 0, count: 4)
        let context = try XCTUnwrap(CGContext(data: &pixel, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4,
                                              space: CGColorSpaceCreateDeviceRGB(),
                                              bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.draw(image, in: CGRect(x: -x, y: y - image.height + 1, width: image.width, height: image.height))
        return pixel[3]
    }
}
