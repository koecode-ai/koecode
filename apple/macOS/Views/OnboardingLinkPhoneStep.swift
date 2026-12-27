// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The welcome's «Link your phone», between the voice test and the end: get KoeCode on the phone
// (the stores' official badges, each a link to its listing) and pair it («Pair device», the
// pairing sheet of Settings › Engines). Optional: «Next» is never held. The desktop app's page is
// the same, from the same source, ../assets/mobile-apps (MobileApps, generated), and the same
// texts. Only in the macOS target: the Google Play badge never goes into an app that the App
// Store reviews (../assets/mobile-apps/README.md, «The badges»).

import AppKit
import SwiftUI

extension MobileApps.Language {
    /// The app's language: the badges and listings in Spanish when the app speaks Spanish, in
    /// English otherwise.
    static func of(preferredLocalizations: [String]) -> MobileApps.Language {
        preferredLocalizations.first?.hasPrefix("es") == true ? .es : .en
    }

    static var app: MobileApps.Language { of(preferredLocalizations: Bundle.main.preferredLocalizations) }
}

extension MobileApps.Store {
    /// The store's listing in `language`.
    func listingURL(_ language: MobileApps.Language) -> URL? {
        listing[language].flatMap(URL.init(string:))
    }
}

extension MobileApps.Badge {
    /// The height both badges are drawn at, in points: the least both stores allow.
    static let drawnHeight: CGFloat = 40

    /// Its size drawn `drawnHeight` high, with its viewBox's ratio.
    var drawnSize: CGSize {
        CGSize(width: Self.drawnHeight * width / height, height: Self.drawnHeight)
    }
}

/// «Link your phone».
struct OnboardingLinkPhoneStep<PairingSheet: View>: View {
    /// What the page shows, top to bottom.
    enum Part: CaseIterable {
        case art, title, message, badges, pair, note
    }

    /// The space over each part. The page's 16, but the badges sit 12 under the text and 24 over
    /// «Pair device», so the two steps (install, then scan) read apart. Every badge keeps more
    /// than a quarter of its height (10) free around it, as both stores ask.
    static func spacing(before part: Part) -> CGFloat {
        switch part {
        case .art: return 0
        case .badges: return 12
        case .pair: return 24
        case .title, .message, .note: return 16
        }
    }

    /// The points between the two badges.
    static var badgeSpacing: CGFloat { 16 }
    /// The widest the text and the note wrap at, as the welcome's subtitle and «Your agents»'
    /// hints.
    static var messageMaxWidth: CGFloat { 540 }
    static var noteMaxWidth: CGFloat { 245 }

    let language: MobileApps.Language
    /// Opens a store's listing.
    let open: (URL) -> Void
    @ViewBuilder let pairingSheet: () -> PairingSheet
    @State private var showsPairing = false

    init(language: MobileApps.Language, open: @escaping (URL) -> Void,
         @ViewBuilder pairingSheet: @escaping () -> PairingSheet) {
        self.language = language
        self.open = open
        self.pairingSheet = pairingSheet
    }

    var body: some View {
        VStack(spacing: 0) {
            Spacer(minLength: 0)
            ForEach(Part.allCases, id: \.self) { part in
                view(of: part)
                    .padding(.top, Self.spacing(before: part))
            }
            Spacer(minLength: 0)
        }
        .frame(maxWidth: .infinity)
        .padding(40)
        .sheet(isPresented: $showsPairing) {
            pairingSheet()
        }
    }

    @ViewBuilder
    private func view(of part: Part) -> some View {
        switch part {
        case .art:
            DevicesArtView()
        case .title:
            Text(L10n.welcomeLinkPhoneTitle)
                .font(OnboardingStyle.titleFont)
                .multilineTextAlignment(.center)
        case .message:
            Text(L10n.welcomeLinkPhoneMessage)
                .font(OnboardingStyle.subtitleFont)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .balancedLines(maxWidth: Self.messageMaxWidth)
        case .badges:
            HStack(spacing: Self.badgeSpacing) {
                ForEach(MobileApps.stores, id: \.id) { store in
                    badge(of: store)
                }
            }
        case .pair:
            Button {
                showsPairing = true
            } label: {
                Label(L10n.pairDevice, systemImage: "link.badge.plus")
            }
            .buttonStyle(.borderedProminent)
        case .note:
            Text(L10n.welcomeLinkPhoneLater(settings: L10n.settings, devices: L10n.settingsEngines))
                .font(.callout)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .balancedLines(maxWidth: Self.noteMaxWidth)
        }
    }

    /// A store's official badge, unmodified, a link to its listing in the system's browser.
    @ViewBuilder
    private func badge(of store: MobileApps.Store) -> some View {
        if let badge = store.badge[language], let listing = store.listingURL(language) {
            Button {
                open(listing)
            } label: {
                Image(badge.image)
                    .resizable()
                    .frame(width: badge.drawnSize.width, height: badge.drawnSize.height)
            }
            .buttonStyle(.plain)
            .pointerStyle(.link)
            .accessibilityLabel(badge.text)
            .accessibilityAddTraits(.isLink)
        }
    }
}

extension OnboardingLinkPhoneStep where PairingSheet == PairingSheetView {
    /// The page as the welcome shows it: in the app's language, the listings in the system's
    /// browser, «Pair device» with the pairing sheet of Settings › Engines.
    init() {
        self.init(language: .app, open: { NSWorkspace.shared.open($0) }) {
            PairingSheetView()
        }
    }
}

struct DevicesArtView: View {
    var body: some View {
        Image(decorative: "WelcomeDevices")
            .resizable()
            .frame(width: 300, height: 178)
            .accessibilityHidden(true)
    }
}
