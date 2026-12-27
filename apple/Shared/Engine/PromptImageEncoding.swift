// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CoreGraphics
import Foundation
import ImageIO
import KoeWire
import UniformTypeIdentifiers

/// The one place an image becomes bytes for the engine: the annotated screenshot that goes
/// with a prompt (`session.send.images`) and the page the agent asks for
/// (`webview.screenshot`). A screen at full resolution does not fit a KoeWire frame
/// (`welcome.max_frame_bytes`, 1 MiB) as PNG, nor always as JPEG at high quality: the image
/// is JPEG, at lower quality and then smaller, until it fits `budget`.
nonisolated enum PromptImageEncoding {
    /// The most bytes an image may take, so a frame with it and its text stays under
    /// `max_frame_bytes` in either encoding: MessagePack carries the bytes as they are, JSON
    /// as base64 (4/3 of them), and up to 64 KiB is left for the rest of the frame.
    static let budget = (1 << 20) * 3 / 4 - 64 * 1024

    static let mimeType = "image/jpeg"

    static func decode(_ data: Data, side: Int = 4000) -> CGImage? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil) else { return nil }
        return CGImageSourceCreateThumbnailAtIndex(source, 0, [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceThumbnailMaxPixelSize: side
        ] as CFDictionary)
    }

    static func prepare(_ images: [PromptImage], params: SessionSendParams, limit: Int) -> [PromptImage]? {
        prepare(images, for: RPCMethods.SessionSend.self, limit: limit) {
            var request = params
            request.images = $0
            return request
        }
    }

    /// The most images a call takes.
    static let maxCount = 16

    /// `images` as they fit in one call of `method` with the params `request` makes of them, reduced
    /// when they do not as they are; nil when they cannot.
    static func prepare<M: RPCMethod>(_ images: [PromptImage], for method: M.Type, limit: Int,
                                      request: ([PromptImage]) -> M.Params) -> [PromptImage]? {
        guard (1...maxCount).contains(images.count) else { return nil }
        func fits(_ candidates: [PromptImage]) -> Bool {
            guard case .map(let fields) = request(candidates).toValue() else { return false }
            let rpc = RPC(id: String(repeating: "9", count: 36), method: M.name, params: fields)
            return candidates.reduce(0) { $0 + $1.data.count } <= 768_000 &&
                Frame(rpc).encode().count <= limit &&
                Frame(rpc).encodeJSON().count <= limit
        }
        guard fits([]) else { return nil }
        if fits(images) { return images }
        var bytes = min(768_000, limit * 3 / 4) / images.count
        while bytes > 512 {
            let reduced = images.compactMap { image -> PromptImage? in
                if image.data.count <= bytes { return image }
                return decode(image.data).flatMap { encode($0, budget: bytes) }
            }
            guard reduced.count == images.count else { return nil }
            if fits(reduced) { return reduced }
            bytes = bytes * 3 / 4
        }
        return nil
    }

    private static let qualities: [CGFloat] = [0.8, 0.6, 0.45]
    /// Each try at a smaller size keeps this much of each side.
    private static let shrink: CGFloat = 0.75
    private static let smallestSide = 240

    /// `image` as JPEG within `budget`, or nil when it cannot be encoded.
    static func encode(_ image: CGImage, budget: Int = budget) -> PromptImage? {
        var current = image
        while true {
            for quality in qualities {
                guard let data = jpeg(current, quality: quality) else { return nil }
                if data.count <= budget { return PromptImage(data: data, mimeType: mimeType) }
            }
            guard min(current.width, current.height) > smallestSide,
                  let smaller = scaled(current, by: shrink) else { return nil }
            current = smaller
        }
    }

    private static func jpeg(_ image: CGImage, quality: CGFloat) -> Data? {
        let data = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(data, UTType.jpeg.identifier as CFString, 1, nil)
        else { return nil }
        CGImageDestinationAddImage(destination, image,
                                   [kCGImageDestinationLossyCompressionQuality: quality] as CFDictionary)
        return CGImageDestinationFinalize(destination) ? data as Data : nil
    }

    /// `image` with each side times `factor`, opaque (a JPEG has no transparency).
    private static func scaled(_ image: CGImage, by factor: CGFloat) -> CGImage? {
        let width = max(1, Int(CGFloat(image.width) * factor))
        let height = max(1, Int(CGFloat(image.height) * factor))
        guard let space = CGColorSpace(name: CGColorSpace.sRGB),
              let context = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
                                      space: space, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)
        else { return nil }
        context.setFillColor(gray: 1, alpha: 1)
        context.fill(CGRect(x: 0, y: 0, width: width, height: height))
        context.interpolationQuality = .high
        context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
        return context.makeImage()
    }
}
