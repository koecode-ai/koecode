// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The home (Shared/Home/HomeView.swift): which cards each platform shows, the phone card's state from
// the engine's paired devices, when the window is too narrow for the full drawings, the drawings the
// generator writes from ../assets/home, and Koe's waving paw.

import AppKit
import KoeWire
import SwiftUI
import Testing
@testable import KoeCode

@Suite("The home")
@MainActor
struct HomeViewTests {
    private static let none = HomeActions(openVoiceGuide: {}, openGuide: {}, openKoeGuide: {})

    @Test("The Mac shows the three ways, the iPad and the iPhone two; without «New project» nor a phone to pair, only the voice")
    func cards() {
        var mac = Self.none
        mac.createProject = {}
        mac.phone = HomePhone(state: .unlinked, link: {})
        #expect(HomeView.ways(for: mac) == [.project, .voice, .phone])
        var iPad = Self.none
        iPad.createProject = {}
        #expect(HomeView.ways(for: iPad) == [.project, .voice], "the iPad and the iPhone are themselves the phone")
        #expect(HomeView.ways(for: Self.none) == [.voice])
    }

    @Test("No device paired: «Pair your phone»; paired: the device's name, a connected one first, else the last paired")
    func phoneState() {
        #expect(MacHomeView.phoneState([]) == .unlinked)
        #expect(HomePhoneState.unlinked.title == L10n.homePhoneTitle)

        func device(_ name: String, connected: Bool = false, pairedAt: Int64) -> EngineDevice {
            EngineDevice(PairedDevice(deviceID: name, name: name, pairedAt: pairedAt * 1000, connected: connected))
        }
        let one = MacHomeView.phoneState([device("Ana's iPhone", pairedAt: 100)])
        #expect(one == .linked(name: "Ana's iPhone", others: 0))
        #expect(one.title == "Ana's iPhone")

        let lastPaired = MacHomeView.phoneState([device("Old iPad", pairedAt: 100), device("Ana's iPhone", pairedAt: 300),
                                                 device("Watch", pairedAt: 200)])
        #expect(lastPaired == .linked(name: "Ana's iPhone", others: 2))
        #expect(lastPaired.title == L10n.homePhoneLinkedMore(name: "Ana's iPhone", others: 2))
        #expect(lastPaired.title.contains("Ana's iPhone") && lastPaired.title.contains("2"))

        let connected = MacHomeView.phoneState([device("Ana's iPhone", pairedAt: 300),
                                                device("Office iPad", connected: true, pairedAt: 100)])
        #expect(connected == .linked(name: "Office iPad", others: 1), "the one connected now names the card")
    }

    @Test("The cards side by side while the full drawings fit; one under another, compact, narrower")
    func compactWidth() {
        // Three cards of 240 + 28 points, two gaps of 16 and 40 on each side.
        #expect(HomeLayout.fullMinWidth(cards: 3) == 916)
        #expect(!HomeLayout.isCompact(width: 1040, cards: 3), "a 1280-point window less the sidebar")
        #expect(!HomeLayout.isCompact(width: 916, cards: 3))
        #expect(HomeLayout.isCompact(width: 915, cards: 3))
        #expect(HomeLayout.isCompact(width: 660, cards: 3), "the Mac's narrowest window less the sidebar")
        #expect(!HomeLayout.isCompact(width: 660, cards: 2), "two cards fit where three do not")
        #expect(!HomeLayout.isCompact(width: 0, cards: 3), "not measured yet")
    }

    @Test("On the iPhone each card's title takes one line beside its drawing, in English and Spanish; the Mac and the iPad keep their column")
    func phoneCardTitles() throws {
        let phone = HomeLayout.Rhythm.phone
        #expect(phone.artWidth >= HomeLayout.compactArt.width, "the drawing whole")
        #expect(HomeLayout.Rhythm.narrow.artWidth == HomeLayout.compactArtWidth)
        // The iPhone 17 Pro's 402 points, less the page's margins, the drawing's column and the words' margins.
        let room = 402 - phone.padding.leading - phone.padding.trailing - phone.artWidth - 2 * 14
        let headline = NSFont.systemFont(ofSize: 17, weight: .semibold)
        for language in ["en", "es"] {
            let bundle = try #require(Bundle.main.path(forResource: language, ofType: "lproj").flatMap(Bundle.init(path:)))
            for key in ["home_project_title", "home_voice_title"] {
                let title = bundle.localizedString(forKey: key, value: nil, table: nil)
                let width = (title as NSString).size(withAttributes: [.font: headline]).width
                #expect(width <= room, "«\(title)» is \(width) points, the card leaves \(room)")
            }
        }
    }

    @Test("Koe opens directly when listed and uses the engine's returned session when missing")
    func openKoeFromBand() async {
        let opening = KoeBandOpening()
        let listed = UUID(), created = UUID()
        var selected: [UUID] = []
        var calls = 0
        for existing in [listed, nil] {
            await opening.open(existing: existing, ensure: {
                calls += 1
                #expect(opening.pending)
                await opening.open(existing: nil, ensure: { throw HostDetached() }, select: { selected.append($0) })
                return created
            }, select: { selected.append($0) })
        }
        #expect(calls == 1)
        #expect(selected == [listed, created])
        #expect(!opening.pending && opening.failure == nil)
    }

    @Test("A failed creation leaves the band ready to retry and opens nothing")
    func retryKoeFromBand() async {
        let opening = KoeBandOpening()
        var selected: UUID?
        await opening.open(existing: nil, ensure: { throw HostDetached() }, select: { selected = $0 })
        #expect(selected == nil && !opening.pending)
        #expect(opening.failure == L10n.engineKoeNoConnection)
        let created = UUID()
        await opening.open(existing: nil, ensure: { created }, select: { selected = $0 })
        #expect(selected == created && opening.failure == nil)
    }

    @Test("Koe's band reports why the engine could not open the session")
    func koeEnsureFailure() {
        #expect(KoeEnsureFailure.reason(HostDetached()) == L10n.engineKoeNoConnection)
        #expect(KoeEnsureFailure.reason(EngineRPCError.notConnected) == L10n.engineKoeNoConnection)
        #expect(KoeEnsureFailure.reason(EngineRPCError.engine(RPCError(code: .unavailable, message: "no agent")))
                == L10n.engineKoeUnavailable)
        #expect(KoeEnsureFailure.reason(EngineRPCError.engine(RPCError(code: .internal, message: "boom"))) == L10n.engineKoeFailed)
        #expect(KoeEnsureFailure.reason(EngineRPCError.invalidResult("id")) == L10n.engineKoeFailed)
    }

    @Test("The click and tap instructions show the voice button")
    func voiceButtonInLine() {
        #expect(InlineSymbol.split(L10n.homeVoiceTextClick).compactMap(\.symbol?.name) == ["waveform"])
        #expect(InlineSymbol.split(L10n.homeVoiceTextTap).compactMap(\.symbol?.name) == ["waveform"])
        let alone = Self.measure(HomeTextSymbol.text("![](sf:waveform)"))
        #expect(abs(alone.width - HomeTextSymbol.diameter) < 0.5, "its room as wide as the button")
    }

    @Test("The subtitle breaks between its sentences, never halfway through one")
    func subtitleSentences() {
        #expect(HomeView.sentences("Your coding agents, by voice. Pick a way to begin.")
                == ["Your coding agents, by voice.", "Pick a way to begin."])
        #expect(HomeView.sentences("Tus agentes de código, con tu voz. Elige por dónde empezar.")
                == ["Tus agentes de código, con tu voz.", "Elige por dónde empezar."])
        #expect(HomeView.sentences("No stop") == ["No stop"])
    }

    @Test("The voice button keeps its line as it is, no taller and no lower, and sits on the lowercase as the desktop's")
    func voiceButtonKeepsTheLine() {
        // The line as the card shows it, with the button and without: the same height and baseline, so the voice
        // card's first line is level with the other cards' (which have no button).
        let with = Self.measure(HomeTextSymbol.text("In any session, click ![](sf:waveform) and talk."))
        let without = Self.measure(HomeTextSymbol.text("In any session, click and talk."))
        #expect(abs(with.height - without.height) < 0.5, "the line \(with.height) high, without the button \(without.height)")
        #expect(abs(with.baseline - without.baseline) < 0.5, "the baseline at \(with.baseline), without the button \(without.baseline)")

        // Centred in its room and on the lowercase letters.
        let xHeight = HomeFonts.bodyFont(.large).xHeight
        let rect = HomeTextSymbol.buttonRect(slot: CGRect(x: 100, y: 0, width: 20, height: 16), baseline: 13, xHeight: xHeight)
        #expect(rect.size == CGSize(width: 20, height: 20))
        #expect(rect.midX == 110)
        #expect(abs(rect.midY - (13 - xHeight / 2)) < 0.01)
    }

    /// A text's size and first baseline, as the home lays it out (one line, the home's body type).
    private static func measure(_ text: Text) -> (width: CGFloat, height: CGFloat, baseline: CGFloat) {
        final class Box { var dimensions: (CGFloat, CGFloat, CGFloat) = (0, 0, 0) }
        let box = Box()
        let host = NSHostingView(rootView: DimensionsProbe {
            box.dimensions = ($0.width, $0.height, $0[VerticalAlignment.firstTextBaseline])
        } content: {
            text.font(HomeFonts.body).fixedSize()
        })
        host.frame = CGRect(x: 0, y: 0, width: 800, height: 200)
        host.layoutSubtreeIfNeeded()
        return box.dimensions
    }

    @Test("The cards' buttons show their symbols together: one without room takes them from all")
    func buttonSymbolsTogether() {
        func reduce(_ fits: [Bool]) -> Bool {
            var value = HomeButtonSymbolsFit.defaultValue
            for fit in fits { HomeButtonSymbolsFit.reduce(value: &value) { fit } }
            return value
        }
        #expect(reduce([]))
        #expect(reduce([true, true]))
        #expect(!reduce([true, false]))
        #expect(!reduce([false, true]))
    }

    @Test("The subtitle breaks where the desktop's does at any size: its widest line grows with its type")
    func subtitleWidth() {
        #expect(HomeLayout.subtitleMaxWidth(pointSize: 15) == 460, "the Mac's, the desktop's")
        #expect(abs(HomeLayout.subtitleMaxWidth(pointSize: 20) - 613.3) < 0.1, "the iPad's title3")
        #expect(HomeLayout.subtitleMaxWidth(pointSize: HomeFonts.subtitleFont(.large).pointSize) == 460)
    }

    @Test("Every way's drawing is in the asset catalogue at its size, 1:1, with a dark variant")
    func drawings() throws {
        for way in HomeWay.allCases {
            for (name, size) in [(way.image, HomeLayout.fullArt), (way.compactImage, HomeLayout.compactArt)] {
                let image = try #require(NSImage(named: name), "\(name) is not in the asset catalogue")
                #expect(image.size == size, "\(name)")
                let light = try pixels(of: image, appearance: .aqua)
                let dark = try pixels(of: image, appearance: .darkAqua)
                #expect(light != dark, "\(name) draws the same in the dark appearance")
            }
        }
    }

    private func pixels(of image: NSImage, appearance: NSAppearance.Name) throws -> Data {
        let rep = try #require(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(image.size.width),
                                                pixelsHigh: Int(image.size.height), bitsPerSample: 8,
                                                samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                                colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
        try #require(NSAppearance(named: appearance)).performAsCurrentDrawingAppearance {
            image.draw(in: CGRect(origin: .zero, size: image.size))
        }
        NSGraphicsContext.restoreGraphicsState()
        return try #require(rep.representation(using: .png, properties: [:]))
    }

    @Test("Koe waves with the paw on the viewer's right beside its cheek, lifted from under the chin; still, as it always was")
    func wave() {
        let still = KoePixelArt.compose(eyesClosed: false, earsUp: false, leftEarFlick: false, rightEarFlick: false,
                                        paws: true)
        #expect(still.allSatisfy { $0.count == 16 })
        #expect(String(still[15]) == "...OOO.WW.OOO...", "both paws beside the chin")

        let low = KoePixelArt.compose(eyesClosed: false, earsUp: true, leftEarFlick: false, rightEarFlick: false,
                                      paws: true, wave: 0)
        #expect(low.allSatisfy { $0.count == 19 }, "room for the lifted paw on the right")
        #expect(String(low[15]) == "...OOO.WW..........", "the waving paw left the chin")
        #expect(String(low[16]) == "...WWW.............")
        #expect(String(low[10][15...17]) == "OOO" && String(low[11][15...17]) == "WWW")

        let high = KoePixelArt.compose(eyesClosed: false, earsUp: true, leftEarFlick: false, rightEarFlick: false,
                                       paws: true, wave: 1)
        #expect(String(high[7].suffix(3)) == "OOO" && String(high[8].suffix(3)) == "WWW")
        #expect(high[7][15] == ".", "higher and further out")
        // The head is the same fox in every frame.
        for row in 5..<15 {
            #expect(Array(low[row].prefix(15)) == Array(still[row].prefix(15)) || row == 10 || row == 11)
        }
        // Without paws there is no paw to lift.
        let pawless = KoePixelArt.compose(eyesClosed: false, earsUp: false, leftEarFlick: false, rightEarFlick: false,
                                          wave: 1)
        #expect(pawless == KoePixelArt.compose(eyesClosed: false, earsUp: false, leftEarFlick: false, rightEarFlick: false))
    }

    @Test("Koe greets a moment after it appears: ears up, the paw swinging in frames of 0.32 s, ears down before it rests")
    func waveTimes() {
        // The desktop's KoeFox.test.tsx expects the same timeline from its copy of KoePixelWave.
        let greeting = KoePixelWave.greeting()
        let expected: [KoePixelWave.Step] = [
            .init(at: 400, change: .earsUp(true)),
            .init(at: 560, change: .frame(0)),
            .init(at: 670, change: .frame(1)),
            .init(at: 990, change: .frame(0)),
            .init(at: 1310, change: .frame(1)),
            .init(at: 1630, change: .frame(0)),
            .init(at: 1950, change: .frame(1)),
            .init(at: 1960, change: .earsUp(false)),
            .init(at: 2270, change: .frame(0)),
            .init(at: 2590, change: .frame(1))
        ]
        #expect(greeting.steps == expected)
        #expect(greeting.end == 2690, "both paws down")
    }
}

/// Lays out its one view at its own size and hands over its dimensions (height, baselines).
private struct DimensionsProbe<Content: View>: View {
    let report: (ViewDimensions) -> Void
    @ViewBuilder let content: Content

    var body: some View {
        Layout(report: report) { content }
    }

    private struct Layout: SwiftUI.Layout {
        let report: (ViewDimensions) -> Void

        func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
            guard let view = subviews.first else { return .zero }
            let dimensions = view.dimensions(in: .unspecified)
            report(dimensions)
            return CGSize(width: dimensions.width, height: dimensions.height)
        }

        func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
            subviews.first?.place(at: bounds.origin, proposal: .unspecified)
        }
    }
}
