// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Made-up files for the captures of the Files panel's previews, served without an engine by the
// demo data sources (`ScreenshotDemo.DemoFiles` on iOS, `CaptureFiles` in the Mac's view
// captures): a PDF drawn here, so no binary sits in the repository, and a large video whose
// download stops part of the way, to show the progress bar with «Cancel».

import CoreGraphics
import CoreText
import Foundation

enum FilePreviewSamples {
    /// A short recipe book, a four-page PDF.
    static let pdfName = "Recetario.pdf"
    /// A video above `files.read`'s limit whose bytes stop coming after `videoServed`.
    static let videoName = "Presentación.mov"
    static let videoSize: Int64 = 86_507_520
    static let videoServed: Int64 = 30_408_704

    /// What `files.read` says of the samples; nil for any other file.
    static func readFile(at url: URL) -> FileReadOutcome? {
        switch url.lastPathComponent {
        case pdfName: .binary(bytes: pdf.count)
        case videoName: .tooLarge(bytes: Int(videoSize))
        default: nil
        }
    }

    /// A range of a sample, as `files.read_range` would give it. The video's ranges stop at
    /// `videoServed`: the next one waits until its task is cancelled.
    static func readRange(at url: URL, offset: Int64, length: Int64) async -> FileRangeOutcome {
        switch url.lastPathComponent {
        case pdfName:
            let start = Int(min(max(offset, 0), Int64(pdf.count)))
            let end = Int(min(Int64(start) + max(length, 0), Int64(pdf.count)))
            return .chunk(FileChunk(data: pdf.subdata(in: start..<end), size: Int64(pdf.count),
                                    modifiedAt: modifiedAt, eof: end == pdf.count))
        case videoName:
            guard offset < videoServed else {
                try? await Task.sleep(for: .seconds(3600))
                return .failed
            }
            let count = min(length, videoServed - offset)
            return .chunk(FileChunk(data: Data(count: Int(count)), size: videoSize, modifiedAt: modifiedAt, eof: false))
        default:
            return .unreadable
        }
    }

    private static let modifiedAt: Int64 = 1_796_000_000_000

    /// The recipe book, drawn once with Core Graphics and Core Text: an A4 title page and three
    /// pages of recipes.
    static let pdf: Data = {
        let data = NSMutableData()
        var box = CGRect(x: 0, y: 0, width: 595, height: 842)
        guard let consumer = CGDataConsumer(data: data as CFMutableData),
              let context = CGContext(consumer: consumer, mediaBox: &box, nil) else { return Data() }
        let accent = CGColor(red: 0.80, green: 0.33, blue: 0.18, alpha: 1)
        let ink = CGColor(gray: 0.12, alpha: 1)
        let muted = CGColor(gray: 0.42, alpha: 1)

        context.beginPDFPage(nil)
        context.setFillColor(accent)
        context.fill(CGRect(x: 0, y: 842 - 300, width: 595, height: 300))
        draw("Recetario", size: 54, bold: true, color: CGColor(gray: 1, alpha: 1),
             in: CGRect(x: 56, y: 842 - 210, width: 480, height: 80), context: context)
        draw("Cocina de casa · Ocho platos para cada estación", size: 17, bold: false,
             color: CGColor(gray: 1, alpha: 0.9), in: CGRect(x: 56, y: 842 - 260, width: 480, height: 40), context: context)
        let contents = ["Gazpacho", "Tortilla de patatas", "Paella valenciana", "Salmorejo",
                        "Croquetas de jamón", "Fabada asturiana", "Pisto manchego", "Cocido madrileño"]
        draw("Índice", size: 22, bold: true, color: ink, in: CGRect(x: 56, y: 842 - 380, width: 480, height: 40), context: context)
        for (index, dish) in contents.enumerated() {
            let y = 842 - 420 - CGFloat(index) * 34
            draw(dish, size: 15, bold: false, color: ink, in: CGRect(x: 56, y: y, width: 380, height: 26), context: context)
            draw("\(3 + index * 2)", size: 15, bold: false, color: muted, in: CGRect(x: 500, y: y, width: 40, height: 26), context: context)
        }
        context.endPDFPage()

        recipePage(
            "Gazpacho", "4 raciones · 20 minutos · sin cocción",
            ingredients: ["1 kg de tomate maduro", "1 pimiento verde", "1 pepino", "1 diente de ajo",
                          "50 ml de aceite de oliva virgen extra", "2 cucharadas de vinagre de Jerez", "Sal"],
            steps: ["Lava las verduras y córtalas en trozos grandes.",
                    "Tritúralas con el ajo, el vinagre y la sal hasta que quede fino.",
                    "Añade el aceite poco a poco sin dejar de batir.",
                    "Cuélalo y déjalo en la nevera al menos dos horas."],
            accent: accent, ink: ink, muted: muted, context: context)
        recipePage(
            "Tortilla de patatas", "4 raciones · 45 minutos",
            ingredients: ["6 huevos", "700 g de patatas", "1 cebolla", "200 ml de aceite de oliva", "Sal"],
            steps: ["Pela las patatas y córtalas en láminas finas con la cebolla.",
                    "Fríelas a fuego lento en el aceite hasta que estén tiernas.",
                    "Escúrrelas y mézclalas con los huevos batidos y la sal.",
                    "Cuájala en la sartén por un lado, dale la vuelta con un plato y cuájala por el otro."],
            accent: accent, ink: ink, muted: muted, context: context)
        recipePage(
            "Paella valenciana", "6 raciones · 1 hora",
            ingredients: ["400 g de arroz bomba", "1 pollo troceado", "300 g de judía verde plana", "200 g de garrofó",
                          "1 tomate rallado", "Azafrán y pimentón dulce", "1,2 l de agua", "Aceite de oliva y sal"],
            steps: ["Dora el pollo en la paella con el aceite y una pizca de sal.",
                    "Añade la verdura, el tomate y el pimentón, y sofríelo todo junto.",
                    "Vierte el agua con el azafrán y deja que hierva veinte minutos.",
                    "Reparte el arroz, cuécelo dieciocho minutos sin removerlo y déjalo reposar."],
            accent: accent, ink: ink, muted: muted, context: context)
        context.closePDF()
        return data as Data
    }()

    /// A page of one recipe: its name, its servings and time, its ingredients and its steps.
    private static func recipePage(
        _ name: String, _ summary: String, ingredients: [String], steps: [String],
        accent: CGColor, ink: CGColor, muted: CGColor, context: CGContext
    ) {
        context.beginPDFPage(nil)
        draw(name, size: 30, bold: true, color: accent, in: CGRect(x: 56, y: 842 - 110, width: 480, height: 50), context: context)
        draw(summary, size: 14, bold: false, color: muted, in: CGRect(x: 56, y: 842 - 140, width: 480, height: 24), context: context)
        draw("Ingredientes", size: 18, bold: true, color: ink, in: CGRect(x: 56, y: 842 - 190, width: 480, height: 30), context: context)
        draw(ingredients.map { "•  \($0)" }.joined(separator: "\n"), size: 14, bold: false, color: ink,
             in: CGRect(x: 56, y: 842 - 400, width: 480, height: 200), context: context)
        draw("Preparación", size: 18, bold: true, color: ink, in: CGRect(x: 56, y: 842 - 450, width: 480, height: 30), context: context)
        let numbered = steps.enumerated().map { "\($0.offset + 1).  \($0.element)" }
        draw(numbered.joined(separator: "\n\n"), size: 14, bold: false, color: ink,
             in: CGRect(x: 56, y: 842 - 680, width: 480, height: 220), context: context)
        context.endPDFPage()
    }

    private static func draw(_ text: String, size: CGFloat, bold: Bool, color: CGColor, in rect: CGRect, context: CGContext) {
        let font = CTFontCreateUIFontForLanguage(bold ? .emphasizedSystem : .system, size, nil)
            ?? CTFontCreateWithName("Helvetica" as CFString, size, nil)
        let attributes: [NSAttributedString.Key: Any] = [
            NSAttributedString.Key(kCTFontAttributeName as String): font,
            NSAttributedString.Key(kCTForegroundColorAttributeName as String): color,
        ]
        let framesetter = CTFramesetterCreateWithAttributedString(NSAttributedString(string: text, attributes: attributes))
        let frame = CTFramesetterCreateFrame(framesetter, CFRange(location: 0, length: 0), CGPath(rect: rect, transform: nil), nil)
        CTFrameDraw(frame, context)
    }
}
