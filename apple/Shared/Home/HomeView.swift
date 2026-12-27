// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The home: what the window shows once the engines said they hold nothing (`NoSessionPlaceholder.home`).
// Koe waves, a short title and one line, then the ways in as cards, each with its drawing from the common
// source (../assets/home, generated into Shared/Assets.xcassets/Home): create the first project, talk to the
// agents by voice, pair the phone. Below, «Or just ask Koe» and the links to the guide. One view for the Mac,
// the iPad and the iPhone: each app says which ways it has and what each does (`HomeActions`).

import KoeWire
import SwiftUI
#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// What the home offers on a platform, and what each of its ways does.
struct HomeActions {
    /// «Create your first project»: the app's own «New project». Nil where the app cannot make one.
    var createProject: (() -> Void)?
    /// The voice card: the guide's page on talking to the agent.
    var openVoiceGuide: () -> Void
    /// «Pair your phone» with its state. Nil where the app is the phone.
    var phone: HomePhone?
    /// The guide, on its first page.
    var openGuide: () -> Void
    /// «What Koe can do»: the guide's page on Koe.
    var openKoeGuide: () -> Void
    /// «Or just ask Koe»: Koe's session with the request typed in its chat. Nil where Koe cannot be opened.
    var askKoe: ((String) -> Void)?
}

/// A tap can arrive before the first session list, even when the engine already has Koe.
@MainActor @Observable
final class KoeBandOpening {
    private(set) var pending = false
    var failure: String?

    func open(existing: UUID?, ensure: () async throws -> UUID, select: (UUID) -> Void) async {
        guard !pending else { return }
        failure = nil
        if let existing {
            select(existing)
            return
        }
        pending = true
        defer { pending = false }
        do {
            let id = try await ensure()
            select(id)
        } catch {
            failure = KoeEnsureFailure.reason(error)
        }
    }
}

/// Why the engine could not open Koe.
enum KoeEnsureFailure {
    static func reason(_ error: Error) -> String {
        switch error {
        case EngineRPCError.engine(let rpcError) where rpcError.code == .unavailable:
            return L10n.engineKoeUnavailable
        case EngineRPCError.engine, EngineRPCError.invalidResult:
            return L10n.engineKoeFailed
        default:
            return L10n.engineKoeNoConnection
        }
    }
}

extension View {
    /// Keep the band available for another attempt after dismissing the error.
    func homeAskKoeFailureAlert(_ failure: Binding<String?>) -> some View {
        alert(L10n.homeAskKoeFailed,
              isPresented: Binding(get: { failure.wrappedValue != nil }, set: { if !$0 { failure.wrappedValue = nil } }),
              presenting: failure.wrappedValue) { _ in
            Button(L10n.ok) {}
        } message: { reason in
            Text(reason)
        }
    }
}

/// «Pair your phone»: what the engine’s paired devices say, and what pairs one.
struct HomePhone {
    var state: HomePhoneState
    /// The pairing sheet, with its QR code.
    var link: () -> Void
}

/// Whether a phone is linked, from the engine's list of paired devices (the same list as Settings › Devices).
enum HomePhoneState: Equatable {
    case unlinked
    /// `name` is the device the card names: a connected one first, else the last paired; `others` the rest.
    case linked(name: String, others: Int)

    struct Device: Equatable {
        let name: String
        let connected: Bool
        let pairedAt: Date
    }

    init(devices: [Device]) {
        let named = devices.min { first, second in
            first.connected != second.connected ? first.connected : first.pairedAt > second.pairedAt
        }
        guard let named else {
            self = .unlinked
            return
        }
        self = .linked(name: named.name, others: devices.count - 1)
    }

    /// The card’s title: «Pair your phone», or the device's name, «… and 2 more» with several.
    var title: String {
        switch self {
        case .unlinked: return L10n.homePhoneTitle
        case .linked(let name, 0): return name
        case .linked(let name, let others): return L10n.homePhoneLinkedMore(name: name, others: others)
        }
    }
}

/// The ways in, in the order the home shows them: each has its drawing in the asset catalogue.
enum HomeWay: String, CaseIterable {
    case project, voice, phone

    /// The full drawing, 240 × 128, and the compact one, 120 × 64, for a narrow window: shown at their own size.
    var image: String { "Home/\(rawValue)" }
    var compactImage: String { "Home/\(rawValue)-compact" }
}

/// The home's measures, in points: the desktop's too.
enum HomeLayout {
    static let fullArt = CGSize(width: 240, height: 128)
    static let compactArt = CGSize(width: 120, height: 64)
    /// Around the full drawing, inside its card.
    static let artInsets = EdgeInsets(top: 10, leading: 14, bottom: 4, trailing: 14)
    /// The compact drawing's column.
    static let compactArtWidth: CGFloat = 150
    static let cardsMaxWidth: CGFloat = 880
    static let compactCardsMaxWidth: CGFloat = 600
    static let cardSpacing: CGFloat = 16
    static let compactCardSpacing: CGFloat = 10
    static let cornerRadius: CGFloat = 14
    static let padding: CGFloat = 40
    static let compactPadding: CGFloat = 24

    /// The margins and gaps of the page, wide, narrow, and on a phone.
    struct Rhythm: Equatable {
        var padding: EdgeInsets
        var foxScale: CGFloat
        var titleTop: CGFloat
        var cardsTop: CGFloat
        var askKoeTop: CGFloat
        /// The compact drawing's column.
        var artWidth: CGFloat

        /// The desktop's.
        static let wide = Rhythm(padding: EdgeInsets(top: 36, leading: HomeLayout.padding, bottom: 32, trailing: HomeLayout.padding),
                                 foxScale: 5, titleTop: 14, cardsTop: 30, askKoeTop: 26, artWidth: HomeLayout.compactArtWidth)
        static let narrow = Rhythm(padding: EdgeInsets(top: 28, leading: HomeLayout.compactPadding, bottom: 24,
                                                       trailing: HomeLayout.compactPadding),
                                   foxScale: 5, titleTop: 14, cardsTop: 22, askKoeTop: 26, artWidth: HomeLayout.compactArtWidth)
        /// A phone's narrow screen (the iPhone 17 Pro's is 402 × 874 points): the whole home between the
        /// navigation bar and Koe's capsule, and each card's title on one line beside a column as wide as its
        /// drawing, 120, and a little air.
        static let phone = Rhythm(padding: EdgeInsets(top: 12, leading: 16, bottom: 16, trailing: 16),
                                  foxScale: 4, titleTop: 8, cardsTop: 16, askKoeTop: 16, artWidth: 128)
    }

    /// The subtitle's widest line: the desktop's 460 at its 15-point type, as many of its letters at any other
    /// size (the touch screens' larger text style), so it breaks where the desktop's does.
    static func subtitleMaxWidth(pointSize: CGFloat) -> CGFloat {
        460 * pointSize / 15
    }

    /// The narrowest content the cards fit side by side in, each with its full drawing; narrower, the cards go
    /// one under another with the compact drawings.
    static func fullMinWidth(cards: Int) -> CGFloat {
        let card = fullArt.width + artInsets.leading + artInsets.trailing
        return CGFloat(cards) * card + CGFloat(max(cards - 1, 0)) * cardSpacing + 2 * padding
    }

    static func isCompact(width: CGFloat, cards: Int) -> Bool {
        width > 0 && width < fullMinWidth(cards: cards)
    }
}

struct HomeView: View {
    let actions: HomeActions

    @State private var size: CGSize = .zero
    /// The height the page shows between the bars over it (the iPhone's navigation bar and Koe's capsule).
    @State private var shownHeight: CGFloat = 0
    /// Whether every card's button has room for its symbol: they show it all, or none does.
    @State private var buttonSymbols = true
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    private var ways: [HomeWay] { Self.ways(for: actions) }

    /// The cards a platform shows, in order: the voice always, the project and the phone where the app has them.
    static func ways(for actions: HomeActions) -> [HomeWay] {
        HomeWay.allCases.filter { way in
            switch way {
            case .project: return actions.createProject != nil
            case .voice: return true
            case .phone: return actions.phone != nil
            }
        }
    }

    private var compact: Bool { HomeLayout.isCompact(width: size.width, cards: ways.count) }

    /// The iPhone. Not an iPad, whose split view may call its detail column compact too.
    private var phone: Bool {
        #if os(iOS)
        UIDevice.current.userInterfaceIdiom == .phone
        #else
        false
        #endif
    }

    private var rhythm: HomeLayout.Rhythm { phone ? .phone : compact ? .narrow : .wide }

    var body: some View {
        ScrollView {
            VStack(spacing: 0) {
                hero
                cards
                    .environment(\.homeButtonSymbols, buttonSymbols)
                    .onPreferenceChange(HomeButtonSymbolsFit.self) { buttonSymbols = $0 }
                    .padding(.top, rhythm.cardsTop)
                if let askKoe = actions.askKoe {
                    HomeAskKoe { askKoe(L10n.homeAskKoeRequest) }
                        .padding(.top, rhythm.askKoeTop)
                }
                links
                    .padding(.top, actions.askKoe == nil ? rhythm.askKoeTop : 12)
            }
            .padding(rhythm.padding)
            .frame(maxWidth: .infinity)
            // In the middle of the window while it fits; scrolled when it does not. On a phone, of what
            // shows above Koe's capsule, which the page scrolls under.
            .frame(minHeight: phone ? shownHeight : size.height)
        }
        .scrollBounceBehavior(.basedOnSize)
        // No minimum width of its own: the cards side by side would otherwise widen the window's
        // detail column past the window (pushing the sidebar out) and never measure it narrow.
        .frame(minWidth: 0, maxWidth: .infinity)
        .onGeometryChange(for: CGSize.self) { $0.size } action: { size = $0 }
        .onGeometryChange(for: CGFloat.self) { proxy in
            proxy.size.height - proxy.safeAreaInsets.top - proxy.safeAreaInsets.bottom
        } action: { shownHeight = max($0, 0) }
    }

    private var hero: some View {
        VStack(spacing: 0) {
            KoePixelView(scale: rhythm.foxScale).waving()
            Text(L10n.homeTitle)
                .font(HomeFonts.title(compact: compact))
                .multilineTextAlignment(.center)
                .padding(.top, rhythm.titleTop)
                .accessibilityAddTraits(.isHeader)
            subtitle
                .font(HomeFonts.subtitle)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .padding(.top, 8)
        }
    }

    /// The subtitle on one line where it fits; where not, a line per sentence, each in balanced lines, so no line
    /// ends halfway through one («…con tu / voz.»).
    private var subtitle: some View {
        let maxWidth = HomeLayout.subtitleMaxWidth(pointSize: HomeFonts.subtitleFont(dynamicTypeSize).pointSize)
        return ViewThatFits(in: .horizontal) {
            Text(L10n.homeSubtitle)
                .fixedSize()
            VStack(spacing: 0) {
                ForEach(Array(Self.sentences(L10n.homeSubtitle).enumerated()), id: \.offset) { _, sentence in
                    Text(sentence).balancedLines(maxWidth: maxWidth)
                }
            }
            .accessibilityElement(children: .combine)
        }
        .frame(maxWidth: maxWidth)
    }

    /// `text`'s sentences, each with its full stop.
    static func sentences(_ text: String) -> [String] {
        var sentences: [String] = []
        var sentence = ""
        for word in text.split(separator: " ") {
            sentence += sentence.isEmpty ? String(word) : " \(word)"
            if word.hasSuffix(".") {
                sentences.append(sentence)
                sentence = ""
            }
        }
        if !sentence.isEmpty { sentences.append(sentence) }
        return sentences
    }

    @ViewBuilder
    private var cards: some View {
        if compact {
            HomeCardColumn(spacing: HomeLayout.compactCardSpacing) {
                ForEach(ways, id: \.self) { card(for: $0) }
            }
            .frame(maxWidth: HomeLayout.compactCardsMaxWidth)
        } else {
            HStack(alignment: .top, spacing: HomeLayout.cardSpacing) {
                ForEach(ways, id: \.self) { card(for: $0) }
            }
            // As tall as the tallest, so the buttons line up.
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: HomeLayout.cardsMaxWidth)
        }
    }

    @ViewBuilder
    private func card(for way: HomeWay) -> some View {
        switch way {
        case .project:
            HomeCard(way: way, compact: compact, artWidth: rhythm.artWidth, title: L10n.homeProjectTitle,
                     text: Text(L10n.homeProjectText), accessibilityText: L10n.homeProjectText,
                     button: HomeCardButton(title: L10n.newProjectEllipsis, symbol: "folder.badge.plus", prominent: true),
                     perform: actions.createProject ?? {})
        case .voice:
            HomeCard(way: way, compact: compact, artWidth: rhythm.artWidth, title: L10n.homeVoiceTitle,
                     text: HomeTextSymbol.text(HomeView.voiceText),
                     accessibilityText: L10n.homeVoiceAccessibilityText,
                     button: HomeCardButton(title: L10n.homeVoiceAction, symbol: "questionmark.circle"),
                     perform: actions.openVoiceGuide)
        case .phone:
            let phone = actions.phone ?? HomePhone(state: .unlinked, link: {})
            if case .linked = phone.state {
                HomeCard(way: way, compact: compact, artWidth: rhythm.artWidth, title: phone.state.title, linked: true,
                         text: Text(L10n.homePhoneLinkedText), accessibilityText: L10n.homePhoneLinkedText,
                         button: HomeCardButton(title: L10n.homePhoneLinkAnother, symbol: "qrcode"),
                         perform: phone.link)
            } else {
                HomeCard(way: way, compact: compact, artWidth: rhythm.artWidth, title: phone.state.title,
                         text: Text(L10n.homePhoneText), accessibilityText: L10n.homePhoneText,
                         button: HomeCardButton(title: L10n.homePhoneAction, symbol: "qrcode"),
                         perform: phone.link)
            }
        }
    }

    /// Where the voice button is: clicked with a pointer on the Mac, tapped on a touch screen.
    static var voiceText: String {
        #if os(macOS)
        L10n.homeVoiceTextClick
        #else
        L10n.homeVoiceTextTap
        #endif
    }

    /// On one line, or one under the other where they do not fit (the iPhone).
    private var links: some View {
        let guide = HomeLink(title: L10n.guideTitle, symbol: "books.vertical", action: actions.openGuide)
        let koe = HomeLink(title: L10n.homeKoeLink, symbol: "pawprint", action: actions.openKoeGuide)
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: 2) {
                guide
                Text(verbatim: "·")
                    .foregroundStyle(.tertiary)
                    .accessibilityHidden(true)
                koe
            }
            VStack(spacing: 2) {
                guide
                koe
            }
        }
    }
}

/// The type of the home: on the Mac in points, the desktop's too; on a touch screen its text styles, which follow
/// the reader's size.
enum HomeFonts {
    static func title(compact: Bool) -> Font {
        #if os(macOS)
        .system(size: compact ? 24 : 28, weight: .bold)
        #else
        compact ? .title.bold() : .largeTitle.bold()
        #endif
    }

    static var subtitle: Font {
        #if os(macOS)
        .system(size: 15)
        #else
        .title3
        #endif
    }

    static var cardTitle: Font {
        #if os(macOS)
        .system(size: 15, weight: .semibold)
        #else
        .headline
        #endif
    }

    static var body: Font {
        #if os(macOS)
        .system(size: 13)
        #else
        .subheadline
        #endif
    }

    /// Regular, as every bordered button of the platform.
    static var button: Font {
        #if os(macOS)
        .system(size: 13)
        #else
        .subheadline
        #endif
    }

    #if os(macOS)
    typealias PlatformFont = NSFont
    #else
    typealias PlatformFont = UIFont
    #endif

    /// `body` as the platform's font at the reader's size, for what is measured from it.
    static func bodyFont(_ size: DynamicTypeSize) -> PlatformFont {
        #if os(macOS)
        .systemFont(ofSize: 13)
        #else
        .preferredFont(forTextStyle: .subheadline, compatibleWith: traits(size))
        #endif
    }

    /// `subtitle` as the platform's font at the reader's size.
    static func subtitleFont(_ size: DynamicTypeSize) -> PlatformFont {
        #if os(macOS)
        .systemFont(ofSize: 15)
        #else
        .preferredFont(forTextStyle: .title3, compatibleWith: traits(size))
        #endif
    }

    #if !os(macOS)
    private static func traits(_ size: DynamicTypeSize) -> UITraitCollection {
        UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(size))
    }
    #endif
}

/// The home's colours, the desktop's tokens (which come from the Mac), in each appearance.
struct HomePalette {
    let dark: Bool

    init(_ scheme: ColorScheme) {
        dark = scheme == .dark
    }

    var cardFill: Color { dark ? .white.opacity(0.035) : .white }
    var artFill: Color { dark ? .white.opacity(0.025) : Color(red: 0xF6 / 255, green: 0xF6 / 255, blue: 0xF8 / 255) }
    var cardLine: Color { dark ? .white.opacity(0.1) : .black.opacity(0.12) }
    /// The line of a card the pointer is over: the text's colour at 22 %.
    var hoverLine: Color { text.opacity(0.22) }
    var separator: Color { dark ? .white.opacity(0.1) : .black.opacity(0.1) }
    var shadow: Color { dark ? .clear : .black.opacity(0.06) }
    var controlFill: Color { dark ? .white.opacity(0.12) : .white }
    var controlLine: Color { dark ? .white.opacity(0.12) : .black.opacity(0.15) }
    var subtleFill: Color { text.opacity(0.05) }
    var hoverFill: Color { text.opacity(0.06) }
    private var text: Color { dark ? .white.opacity(0.85) : .black.opacity(0.85) }
}

/// What a card's button says. The whole card is the button; this only shows what it does.
struct HomeCardButton {
    let title: String
    let symbol: String
    var prominent = false
}

/// One way in: its drawing over (or, compact, beside) its title, one line and its button. The whole card acts,
/// and VoiceOver reads it as one button: its title, then what it does.
struct HomeCard: View {
    let way: HomeWay
    let compact: Bool
    /// The compact drawing's column.
    var artWidth = HomeLayout.compactArtWidth
    let title: String
    /// The phone's card with a phone paired: a green done mark before the title, as the desktop's.
    var linked = false
    let text: Text
    /// The line as VoiceOver reads it, without the symbols drawn in it.
    let accessibilityText: String
    let button: HomeCardButton
    let perform: () -> Void

    var body: some View {
        Button(action: perform) {
            if compact {
                HStack(spacing: 0) {
                    art
                    words
                }
            } else {
                VStack(alignment: .leading, spacing: 0) {
                    art
                    words
                }
            }
        }
        .buttonStyle(HomeCardStyle(primary: way == .project, compact: compact))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(linked ? L10n.homePhoneLinkedAccessibility(name: title) : title)
        .accessibilityHint("\(accessibilityText) \(button.title)")
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { perform() }
        .accessibilityIdentifier("home-card-\(way.rawValue)")
    }

    @ViewBuilder
    private var art: some View {
        HomeCardArt(way: way, compact: compact, artWidth: artWidth, primary: way == .project)
    }

    private var words: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                if linked {
                    Image(systemName: "checkmark.circle.fill")
                        .font(HomeFonts.cardTitle)
                        .foregroundStyle(.green)
                }
                Text(title)
                    .font(HomeFonts.cardTitle)
                    .lineLimit(2)
            }
            HomeCardLine(text: text)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.top, compact ? 3 : 4)
            Spacer(minLength: compact ? 10 : 14)
            HomeCardButtonLabel(button: button)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .padding(compact ? EdgeInsets(top: 12, leading: 14, bottom: 12, trailing: 14)
                 : EdgeInsets(top: 14, leading: 16, bottom: 16, trailing: 16))
    }
}

/// A card's line under its title, in the secondary colour, with the buttons drawn in it (`HomeTextSymbol`).
struct HomeCardLine: View {
    let text: Text
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.colorSchemeContrast) private var contrast

    var body: some View {
        // The words and the buttons take one colour, resolved here: the renderer's drawing context resolved a
        // style for the wrong appearance (the Mac's light window drew the button white), so it gets a colour.
        let color = HomeTextSymbol.lineColor(colorScheme, contrast)
        text
            .font(HomeFonts.body)
            .foregroundStyle(color)
            .textRenderer(HomeTextSymbol.Renderer(xHeight: HomeFonts.bodyFont(dynamicTypeSize).xHeight, color: color))
    }
}

/// A card's drawing on its band: the full one over the words, or the compact one in a column beside them. The
/// first card's band takes a touch of the accent.
private struct HomeCardArt: View {
    let way: HomeWay
    let compact: Bool
    let artWidth: CGFloat
    let primary: Bool
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        let palette = HomePalette(colorScheme)
        Group {
            if compact {
                Image(way.compactImage)
                    .frame(width: HomeLayout.compactArt.width, height: HomeLayout.compactArt.height)
                    .frame(width: artWidth)
                    .frame(maxHeight: .infinity)
                    .padding(.vertical, 8)
            } else {
                Image(way.image)
                    .frame(width: HomeLayout.fullArt.width, height: HomeLayout.fullArt.height)
                    .padding(HomeLayout.artInsets)
                    .frame(maxWidth: .infinity)
            }
        }
        .background {
            palette.artFill
            if primary { Color.accentColor.opacity(0.05) }
        }
        .overlay(alignment: compact ? .trailing : .bottom) {
            palette.separator
                .frame(width: compact ? 1 : nil, height: compact ? nil : 1)
        }
        .accessibilityHidden(true)
    }
}

/// What a card's button looks like: the accent's for the first way, the bordered one for the rest. Its words
/// whole: where the symbol leaves no room for them in one card (the iPhone's narrow cards), every card's button
/// goes without it (`HomeButtonSymbolsFit`), and only a button still too narrow then takes its words a touch smaller.
private struct HomeCardButtonLabel: View {
    let button: HomeCardButton
    @State private var room: CGFloat = .infinity
    @State private var needed: CGFloat = 0
    @Environment(\.homeButtonSymbols) private var symbols
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        label(symbol: symbols)
            // The room the card leaves it, whatever it shows.
            .frame(maxWidth: .infinity, alignment: .leading)
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { room = $0 }
            // What it needs with its symbol, measured unseen.
            .background(alignment: .leading) {
                label(symbol: true)
                    .fixedSize()
                    .hidden()
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { needed = $0 }
            }
            .preference(key: HomeButtonSymbolsFit.self, value: needed <= room + 0.5)
    }

    private func label(symbol: Bool) -> some View {
        let palette = HomePalette(colorScheme)
        let shape = RoundedRectangle(cornerRadius: 6, style: .continuous)
        return HStack(spacing: 6) {
            if symbol { Image(systemName: button.symbol) }
            Text(button.title)
                .lineLimit(1)
                .minimumScaleFactor(symbol ? 1 : 0.8)
        }
        .font(HomeFonts.button)
        .foregroundStyle(button.prominent ? Color.white : Color.primary)
        .padding(.horizontal, 12)
        .frame(minHeight: HomeCardStyle.buttonHeight)
        .background(shape.fill(button.prominent ? Color.accentColor : palette.controlFill))
        .overlay {
            if !button.prominent { shape.strokeBorder(palette.controlLine, lineWidth: 1) }
        }
    }
}

/// Whether every card's button fits with its symbol: one that does not takes it from all of them.
struct HomeButtonSymbolsFit: PreferenceKey {
    static let defaultValue = true

    static func reduce(value: inout Bool, nextValue: () -> Bool) {
        value = value && nextValue()
    }
}

extension EnvironmentValues {
    /// Whether the home's card buttons show their symbols (`HomeButtonSymbolsFit`).
    @Entry var homeButtonSymbols = true
}

/// The card: its surface, its line (the first way's in the accent) and the pointer over it.
private struct HomeCardStyle: ButtonStyle {
    let primary: Bool
    let compact: Bool

    static var buttonHeight: CGFloat {
        #if os(macOS)
        28
        #else
        34
        #endif
    }

    func makeBody(configuration: Configuration) -> some View {
        HomeCardSurface(configuration: configuration, primary: primary)
    }
}

private struct HomeCardSurface: View {
    let configuration: ButtonStyleConfiguration
    let primary: Bool
    @State private var hovering = false
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        let palette = HomePalette(colorScheme)
        let shape = RoundedRectangle(cornerRadius: HomeLayout.cornerRadius, style: .continuous)
        let line: Color = primary
            ? Color.accentColor.opacity(hovering ? 1 : 0.55)
            : (hovering ? palette.hoverLine : palette.cardLine)
        configuration.label
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .background(palette.cardFill)
            .clipShape(shape)
            .overlay { shape.strokeBorder(line, lineWidth: primary ? 1.5 : 1) }
            .shadow(color: palette.shadow, radius: 1.5, y: 1)
            .contentShape(shape)
            .opacity(configuration.isPressed ? 0.85 : 1)
            .onHover { hovering = $0 }
            .animation(.easeOut(duration: 0.15), value: hovering)
    }
}

/// «Or just ask Koe: …»: Koe's session with the request in its chat, for the user to send. The lead and the request
/// on one line where they fit; where not, the request on its own line below the lead, as the desktop's.
private struct HomeAskKoe: View {
    let action: () -> Void
    @State private var hovering = false
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        let palette = HomePalette(colorScheme)
        // The lead as the rest of the home's secondary text; the request as Koe would read it.
        let lead = Text(L10n.homeAskKoeLead).foregroundStyle(hovering ? .primary : .secondary)
        let request = Text(L10n.homeAskKoeQuoted(request: L10n.homeAskKoeRequest)).foregroundStyle(.primary)
        Button(action: action) {
            HStack(spacing: 10) {
                KoePixelView(fitting: 16).still()
                ViewThatFits(in: .horizontal) {
                    Text("\(lead) \(request)")
                        .fixedSize()
                    VStack(alignment: .leading, spacing: 0) {
                        lead
                        request
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .font(HomeFonts.body)
                .multilineTextAlignment(.leading)
            }
            .padding(EdgeInsets(top: 8, leading: 10, bottom: 8, trailing: 14))
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(hovering ? palette.hoverFill : palette.subtleFill))
            .contentShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        .accessibilityIdentifier("home-ask-koe")
    }
}

/// A small link under the cards: the guide, what Koe can do.
private struct HomeLink: View {
    let title: String
    let symbol: String
    let action: () -> Void
    @State private var hovering = false
    @Environment(\.colorScheme) private var colorScheme

    var body: some View {
        Button(action: action) {
            Label(title, systemImage: symbol)
                .font(HomeFonts.body)
                .foregroundStyle(hovering ? .primary : .secondary)
                .padding(.horizontal, 8)
                .padding(.vertical, 4)
                .background(RoundedRectangle(cornerRadius: 6, style: .continuous)
                    .fill(hovering ? HomePalette(colorScheme).hoverFill : .clear))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovering = $0 }
        // A link, not a button: VoiceOver says the one trait.
        .accessibilityRemoveTraits(.isButton)
        .accessibilityAddTraits(.isLink)
    }
}

/// The narrow layout's cards, one under another, each as tall as the tallest one's words: their buttons in line, and
/// none stretched to a tall screen (the iPad upright).
private struct HomeCardColumn: Layout {
    let spacing: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let height = cardHeight(width: proposal.width, subviews)
        let width = proposal.width ?? subviews.map { $0.sizeThatFits(.unspecified).width }.max() ?? 0
        let count = CGFloat(subviews.count)
        return CGSize(width: width, height: count * height + max(count - 1, 0) * spacing)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let height = cardHeight(width: bounds.width, subviews)
        var y = bounds.minY
        for subview in subviews {
            subview.place(at: CGPoint(x: bounds.minX, y: y), anchor: .topLeading,
                          proposal: ProposedViewSize(width: bounds.width, height: height))
            y += height + spacing
        }
    }

    /// The tallest card's own height at `width`.
    private func cardHeight(width: CGFloat?, _ subviews: Subviews) -> CGFloat {
        subviews.map { $0.sizeThatFits(ProposedViewSize(width: width, height: nil)).height }.max() ?? 0
    }
}

/// A button of the window drawn in a line of a card's text as it looks where it is: the voice button, the
/// round waveform of a session's chat bar, a circle with a thin edge, in the line's colour, its edge at 30 % of
/// it, as the desktop's `HomeTextSymbol`. The line keeps room for it as wide as the button and a point tall, so
/// it is no taller and sits where it would without it, level with the other cards' first lines; `Renderer`
/// draws the button in that room, centred on the lowercase letters, reaching above and below them.
enum HomeTextSymbol {
    nonisolated static let diameter: CGFloat = 20
    nonisolated static let glyphSize: CGFloat = 12
    /// Medium, as the desktop's glyph: a regular one reads faint in the dark.
    nonisolated static let glyphWeight = HomeFonts.PlatformFont.Weight.medium

    /// The line's colour, the platform's secondary label, as `scheme` and `contrast` draw it.
    static func lineColor(_ scheme: ColorScheme, _ contrast: ColorSchemeContrast) -> Color {
        let dark = scheme == .dark
        let increased = contrast == .increased
        #if os(macOS)
        let name: NSAppearance.Name = switch (dark, increased) {
        case (false, false): .aqua
        case (true, false): .darkAqua
        case (false, true): .accessibilityHighContrastAqua
        case (true, true): .accessibilityHighContrastDarkAqua
        }
        var color = Color.secondary
        NSAppearance(named: name)?.performAsCurrentDrawingAppearance {
            color = Color(nsColor: NSColor.secondaryLabelColor.usingColorSpace(.sRGB) ?? .secondaryLabelColor)
        }
        return color
        #else
        let traits = UITraitCollection {
            $0.userInterfaceStyle = dark ? .dark : .light
            $0.accessibilityContrast = increased ? .high : .normal
        }
        return Color(uiColor: UIColor.secondaryLabel.resolvedColor(with: traits))
        #endif
    }

    @MainActor private static var room: Image?

    /// The room a button takes in the line, with the symbol `Renderer` draws there.
    nonisolated struct Slot: TextAttribute {
        let symbol: String
    }

    /// `markdown` with room in its line for each of its symbols (`![](sf:waveform)`, `InlineSymbol`), drawn as a
    /// button by the text's `Renderer`.
    @MainActor
    static func text(_ markdown: String) -> Text {
        InlineSymbol.split(markdown).reduce(Text(verbatim: "")) { result, part in
            guard let symbol = part.symbol else { return Text("\(result)\(InlineSymbol.text(part.text))") }
            return Text("\(result)\(Text(roomImage()).customAttribute(Slot(symbol: symbol.name)))")
        }
    }

    /// Where the button goes for its room at `slot` in a line whose baseline is at `baseline` (y grows down):
    /// centred in the room, and its middle on the middle of the lowercase letters (`xHeight`), as the desktop's.
    nonisolated static func buttonRect(slot: CGRect, baseline: CGFloat, xHeight: CGFloat) -> CGRect {
        CGRect(x: slot.midX - diameter / 2, y: baseline - xHeight / 2 - diameter / 2, width: diameter, height: diameter)
    }

    /// Draws a text's lines, and its buttons in their rooms: the edge and the symbol in `color`, the line's,
    /// resolved by the view, so the drawing never depends on what the drawing context takes for the appearance.
    nonisolated struct Renderer: TextRenderer {
        /// The x-height of the text's font.
        let xHeight: CGFloat
        let color: Color

        /// A button reaches out of its line by up to half its height.
        var displayPadding: EdgeInsets {
            EdgeInsets(top: diameter / 2, leading: 0, bottom: diameter / 2, trailing: 0)
        }

        func draw(layout: Text.Layout, in context: inout GraphicsContext) {
            for line in layout {
                for run in line {
                    guard let slot = run[Slot.self] else {
                        context.draw(run)
                        continue
                    }
                    let bounds = run.typographicBounds
                    let rect = buttonRect(slot: bounds.rect, baseline: bounds.origin.y, xHeight: xHeight)
                    context.stroke(Path(ellipseIn: rect.insetBy(dx: 0.5, dy: 0.5)), with: .color(color.opacity(0.3)),
                                   lineWidth: 1)
                    // The symbol in one font, which also says where its middle is: SF Symbols are centred on
                    // the cap height of the type they sit in.
                    let font = HomeFonts.PlatformFont.systemFont(ofSize: glyphSize, weight: glyphWeight)
                    var glyph = context.resolve(Text(Image(systemName: slot.symbol)).font(Font(font as CTFont)))
                    glyph.shading = .color(color)
                    let room = CGSize(width: diameter * 2, height: diameter * 2)
                    let size = glyph.measure(in: room)
                    let baseline = glyph.firstBaseline(in: room)
                    context.draw(glyph, at: CGPoint(x: rect.midX - size.width / 2,
                                                    y: rect.midY + font.capHeight / 2 - baseline),
                                 anchor: .topLeading)
                }
            }
        }
    }

    /// The room: clear, as wide as the button, a point tall.
    @MainActor
    private static func roomImage() -> Image {
        if let room { return room }
        let size = CGSize(width: diameter, height: 1)
        #if os(macOS)
        let image = Image(nsImage: NSImage(size: size, flipped: false) { _ in true })
        #else
        let image = Image(uiImage: UIGraphicsImageRenderer(size: size).image { _ in })
        #endif
        room = image
        return image
    }
}
