// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Drawing of the `TerminalGridSource` grid for the overlay band.
//
// SwiftTerm's view cannot be captured (accelerated layers), and `ImageRenderer`
// is isolated to the MainActor, where rasterizing the grid takes long enough to
// make the camera video stutter. So the grid is drawn with CoreGraphics and
// CoreText (`TerminalGridRasterizer`) on a queue of its own.

import CoreText
import SwiftUI
import UIKit

/// State shown by the overlay's header. "Speaking" is a state of its own so the viewer
/// does not read "Listening" while Koe's voice plays. Derived from the voice state
/// machine and isProcessing (`ContentOverlayCompositor.updateOverlayContent`).
enum OverlayHeaderStatus: Hashable {
    case listening
    case thinking
    case speaking

    var label: String {
        switch self {
        case .listening: return L10n.contentOverlayStatusListening
        case .thinking: return L10n.contentOverlayStatusThinking
        case .speaking: return L10n.contentOverlayStatusSpeaking
        }
    }

    var dotColor: Color {
        switch self {
        case .listening: return .green
        case .thinking: return .orange
        case .speaking: return .cyan
        }
    }
}

/// The band's header (VU meter, name, state), apart from the grid: it depends only on the
/// quantized audio level and the state, so the compositor caches one image per variant
/// instead of rasterizing the band on every change of the level.
struct OverlayHeaderView: View {
    /// 120 pt of the video's 1920.
    static let designSize = CGSize(width: 1080, height: 120)

    let audioLevel: Float
    var status: OverlayHeaderStatus = .listening
    /// False in the immersive style, where the header floats over the video on the
    /// compositor's veil, without a black background of its own.
    var opaqueBackground: Bool = true

    var body: some View {
        HStack(spacing: 14) {
            // Not the shared `VUMeterView`: its bars come from internal state fed by
            // `.onChange`, and the rasterizer draws the view without a life cycle, so they
            // would always be flat.
            OverlayVUBarsView(audioLevel: audioLevel)
            Text(verbatim: "KoeCode")
                .font(.system(size: 38, weight: .bold))
                .foregroundColor(.white)
            Spacer()
            // Its words differ from the Dynamic Island's: those are for the user, these for
            // the video's audience.
            HStack(spacing: 10) {
                Circle()
                    .fill(status.dotColor)
                    .frame(width: 14, height: 14)
                Text(status.label)
                    .font(.system(size: 34, weight: .semibold))
                    .foregroundColor(.white)
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 9)
            .background(status.dotColor.opacity(0.18), in: Capsule())
            .overlay(Capsule().stroke(status.dotColor.opacity(0.5), lineWidth: 1.5))
        }
        .padding(.horizontal, 24)
        .frame(width: Self.designSize.width, height: Self.designSize.height)
        .background(opaqueBackground ? Color.black : Color.clear)
    }
}

/// VU bars for the rasterized header: a pure function of the level, with no `@State` or
/// `.onChange` (see `OverlayHeaderView.body`). The variation between bars is a fixed pattern
/// per level step, not random: the header is cached by variant, so two renders of the same
/// step must give the same image.
private struct OverlayVUBarsView: View {
    let audioLevel: Float

    // The voice button's four bars at about twice the scale.
    private static let barCount = 4
    private static let barWidth: CGFloat = 8
    private static let barSpacing: CGFloat = 6
    private static let minHeight: CGFloat = 9
    private static let maxHeight: CGFloat = 44

    /// Multipliers per bar, rotated by step: neighboring levels give different shapes, so the
    /// bars seem to dance.
    private static let patterns: [[CGFloat]] = [
        [0.55, 0.90, 0.75, 0.50],
        [0.70, 1.00, 0.60, 0.85],
        [0.50, 0.75, 1.00, 0.65],
        [0.85, 0.60, 0.80, 1.00],
    ]

    var body: some View {
        Canvas { context, canvasSize in
            let level = CGFloat(min(1, max(0, audioLevel)))
            let pattern = Self.patterns[Int((level * 12).rounded()) % Self.patterns.count]
            let totalWidth = CGFloat(Self.barCount) * Self.barWidth + CGFloat(Self.barCount - 1) * Self.barSpacing
            let startX = (canvasSize.width - totalWidth) / 2

            for index in 0..<Self.barCount {
                // The silence threshold of `VUMeterView.pushLevel`: below it, the bars at minimum.
                let barLevel = level > 0.05 ? min(1, level * pattern[index]) : 0
                let barHeight = Self.minHeight + barLevel * (Self.maxHeight - Self.minHeight)
                let rect = CGRect(
                    x: startX + CGFloat(index) * (Self.barWidth + Self.barSpacing),
                    y: (canvasSize.height - barHeight) / 2,
                    width: Self.barWidth,
                    height: barHeight
                )
                context.fill(Path(roundedRect: rect, cornerRadius: Self.barWidth / 2), with: .color(.white))
            }
        }
        .frame(
            width: CGFloat(Self.barCount) * Self.barWidth + CGFloat(Self.barCount - 1) * Self.barSpacing,
            height: Self.maxHeight
        )
    }
}

/// Geometry of the grid band, shared by the rasterizer, `ContentOverlayCompositor.overlayScale`
/// and the placeholder.
enum TerminalGridOverlayLayoutView {
    /// Design size in points: fonts and paddings are set for this width and scaled to the output,
    /// so 720p and 1080p give the same band. The full band is this grid plus `OverlayHeaderView`.
    static let designSize = CGSize(width: 1080, height: 736)

    /// Margins of the grid inside the band.
    static let horizontalInset: CGFloat = 16
    static let bottomInset: CGFloat = 12
}

/// Draws the grid with CoreGraphics and CoreText. `render` works on its own serial queue and
/// hands the `CGImage` to the completion, still on that queue.
final class TerminalGridRasterizer: @unchecked Sendable {
    private let queue = DispatchQueue(label: DiagnosticNames.queueLabel("overlay.grid-raster"), qos: .userInitiated)

    /// A run is drawn with one font and one color, so it breaks when any of these changes.
    private struct RunStyle: Equatable {
        let color: SwiftUI.Color
        let isBold: Bool
        let isDim: Bool
        let isUnderlined: Bool
    }

    /// `SwiftUI.Color` to `CGColor`: a terminal uses a few dozen colors, and converting each of
    /// the ~1920 cells per frame would be wasteful. Touched only from `queue`.
    private var colorCache: [SwiftUI.Color: CGColor] = [:]

    /// Advance of the "0" glyph of the system's monospaced font at size 100, a constant of the font.
    private static let referenceSize: CGFloat = 100
    private static let referenceAdvance: CGFloat = {
        let font = UIFont.monospacedSystemFont(ofSize: referenceSize, weight: .regular) as CTFont
        var glyphs: [CGGlyph] = [0]
        var characters: [UniChar] = [UniChar(("0" as Character).unicodeScalars.first!.value)]
        CTFontGetGlyphsForCharacters(font, &characters, &glyphs, 1)
        var advance = CGSize.zero
        CTFontGetAdvancesForGlyphs(font, .horizontal, glyphs, &advance, 1)
        return advance.width
    }()

    func render(
        grid: [[TerminalCell]], cols: Int, rows: Int, scale: CGFloat,
        opaqueBackground: Bool = true,
        completion: @escaping @Sendable (CGImage?, _ elapsedMs: Double) -> Void
    ) {
        queue.async { [self] in
            let start = CACurrentMediaTime()
            let image = draw(grid: grid, cols: cols, rows: rows, scale: scale, opaqueBackground: opaqueBackground)
            completion(image, (CACurrentMediaTime() - start) * 1000)
        }
    }

    private func draw(grid: [[TerminalCell]], cols: Int, rows: Int, scale: CGFloat, opaqueBackground: Bool) -> CGImage? {
        let design = TerminalGridOverlayLayoutView.designSize
        guard let context = CGContext(
            data: nil,
            width: Int(design.width * scale),
            height: Int(design.height * scale),
            bitsPerComponent: 8,
            bytesPerRow: 0,
            space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedFirst.rawValue | CGBitmapInfo.byteOrder32Little.rawValue
        ) else { return nil }

        // Work in design points with the origin at the top left (CoreGraphics' own is the bottom
        // left). `textMatrix` flips the glyphs back so they are not mirrored.
        context.scaleBy(x: scale, y: scale)
        context.translateBy(x: 0, y: design.height)
        context.scaleBy(x: 1, y: -1)
        context.textMatrix = CGAffineTransform(scaleX: 1, y: -1)

        // Cells with the default background are not painted (see TerminalOverlayTheme). In the
        // immersive style the background stays transparent: the compositor puts its veil over
        // the video and those cells let it through.
        if opaqueBackground {
            context.setFillColor(CGColor(gray: 0, alpha: 1))
            context.fill(CGRect(origin: .zero, size: design))
        } else {
            // A CGContext's memory is not guaranteed to be zeroed.
            context.clear(CGRect(origin: .zero, size: design))
        }

        // The cell size comes from the space available, so the grid fills the band. The font size
        // comes from the cell's width through the font's real advance: backgrounds follow the grid
        // but text advances by its own metrics, and deriving it from the height would let the
        // letters drift out of their cells. The clamp by height covers unusual proportions.
        let gridWidth = design.width - TerminalGridOverlayLayoutView.horizontalInset * 2
        let gridHeight = design.height - TerminalGridOverlayLayoutView.bottomInset
        let cellWidth = gridWidth / CGFloat(cols)
        let lineHeight = gridHeight / CGFloat(rows)
        let fontSize = min(cellWidth * Self.referenceSize / Self.referenceAdvance, lineHeight * 0.95)
        let font = UIFont.monospacedSystemFont(ofSize: fontSize, weight: .regular) as CTFont
        // Same advance as the regular weight, as the font is monospaced.
        let boldFont = UIFont.monospacedSystemFont(ofSize: fontSize, weight: .bold) as CTFont
        // Rows are placed by their top edge; CoreText draws from the baseline.
        let ascent = CTFontGetAscent(font)
        // Real advance of a glyph at this size: the underline spans the run's text, which can be
        // narrower than its cells when the clamp by height applies.
        let glyphAdvance = fontSize * Self.referenceAdvance / Self.referenceSize
        // The font's underline position is negative below the baseline, so on the flipped canvas
        // it is subtracted.
        let underlineOffset = ascent - CTFontGetUnderlinePosition(font)
        let underlineThickness = max(CTFontGetUnderlineThickness(font), 1)
        let originX = TerminalGridOverlayLayoutView.horizontalInset

        for (rowIndex, row) in grid.enumerated() {
            let rowTop = CGFloat(rowIndex) * lineHeight
            var runStart = 0
            var runStyle: RunStyle?
            var runText = ""

            func flushRun() {
                guard !runText.isEmpty, let style = runStyle else { return }
                // Dim is the same color at half opacity, as in SwiftTerm's interactive view.
                var textColor = cgColor(for: style.color)
                if style.isDim { textColor = textColor.copy(alpha: 0.5) ?? textColor }
                let attributes: [CFString: Any] = [
                    kCTFontAttributeName: style.isBold ? boldFont : font,
                    kCTForegroundColorAttributeName: textColor,
                ]
                guard let attributed = CFAttributedStringCreate(nil, runText as CFString, attributes as CFDictionary) else { return }
                let line = CTLineCreateWithAttributedString(attributed)
                let runX = originX + CGFloat(runStart) * cellWidth
                context.textPosition = CGPoint(x: runX, y: rowTop + ascent)
                CTLineDraw(line, context)
                if style.isUnderlined {
                    context.setFillColor(textColor)
                    context.fill(CGRect(
                        x: runX, y: rowTop + underlineOffset,
                        width: CGFloat(runText.count) * glyphAdvance, height: underlineThickness
                    ))
                }
            }

            for (colIndex, cell) in row.enumerated() {
                if cell.background != TerminalOverlayTheme.background {
                    context.setFillColor(cgColor(for: cell.background))
                    context.fill(CGRect(
                        x: originX + CGFloat(colIndex) * cellWidth, y: rowTop,
                        width: cellWidth, height: lineHeight
                    ))
                }

                // Cells never written come as NUL, not " ": drawn as a space of the same run.
                let displayCharacter: Character = cell.character.asciiValue == 0 ? " " : cell.character
                let cellStyle = RunStyle(color: cell.foreground, isBold: cell.isBold, isDim: cell.isDim, isUnderlined: cell.isUnderlined)

                if runStyle == cellStyle {
                    runText.append(displayCharacter)
                } else {
                    flushRun()
                    runStyle = cellStyle
                    runStart = colIndex
                    runText = String(displayCharacter)
                }
            }
            flushRun()
        }

        return context.makeImage()
    }

    private func cgColor(for color: SwiftUI.Color) -> CGColor {
        if let cached = colorCache[color] { return cached }
        let converted = UIColor(color).cgColor
        colorCache[color] = converted
        return converted
    }
}

/// Camera region with no source selected: a video without a camera is valid. It fills the 9:16
/// canvas and the band is composed over it. Its content is static because the compositor
/// rasterizes it once and reuses it (`ContentOverlayCompositor.placeholderBackground`).
struct ContentOverlayCameraPlaceholderView: View {
    /// Design size in points, scaled to the output with `ImageRenderer.scale`.
    static let designSize = CGSize(width: 1080, height: 1920)

    var body: some View {
        ZStack {
            LinearGradient(colors: [Color(white: 0.10), Color(white: 0.16)], startPoint: .top, endPoint: .bottom)
            VStack(spacing: 18) {
                Image(systemName: "video.slash")
                    .font(.system(size: 72))
                    .foregroundColor(.white.opacity(0.35))
                Text(L10n.contentOverlayNoCameraPlaceholder)
                    .font(.title2)
                    .foregroundColor(.white.opacity(0.5))
            }
            // Centered in what stays visible above the band (header plus grid), not in the canvas.
            .padding(.bottom, OverlayHeaderView.designSize.height + TerminalGridOverlayLayoutView.designSize.height)
        }
        .frame(width: Self.designSize.width, height: Self.designSize.height)
    }
}
