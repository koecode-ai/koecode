// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/mobile-apps: do not edit. Regenerate with `go -C assets/mobile-apps run ./cmd/generate`.

import Foundation

/// The stores and badges for «Link your phone», in display order.
/// Only the macOS target includes the Google Play badge.
nonisolated enum MobileApps {
    /// The apps' languages, the ones every listing and badge is given in.
    enum Language: String, CaseIterable, Sendable {
        case en
        case es
    }

    /// A store's official badge in one language: its image set, what it says (its link's accessible name) and its
    /// SVG's viewBox, whose ratio it is drawn with.
    struct Badge: Equatable, Sendable {
        let image: String
        let text: String
        let width: Double
        let height: Double
    }

    /// A store of the mobile app: its listing and its badge in each language.
    struct Store: Equatable, Sendable {
        let id: String
        let listing: [Language: String]
        let badge: [Language: Badge]
    }

    /// The stores, in the order of their badges: the App Store's first.
    static let stores: [Store] = [
        Store(
            id: "app_store",
            listing: [
                .en: "https://apps.apple.com/us/app/id6758522991",
                .es: "https://apps.apple.com/es/app/id6758522991",
            ],
            badge: [
                .en: Badge(image: "StoreBadges/app_store-en", text: "Download on the App Store", width: 119.66407, height: 40),
                .es: Badge(image: "StoreBadges/app_store-es", text: "Consíguelo en el App Store", width: 119.66407, height: 40),
            ]
        ),
        Store(
            id: "google_play",
            listing: [
                .en: "https://play.google.com/store/apps/details?id=ai.koecode.android&hl=en",
                .es: "https://play.google.com/store/apps/details?id=ai.koecode.android&hl=es",
            ],
            badge: [
                .en: Badge(image: "StoreBadges/google_play-en", text: "Get it on Google Play", width: 238.96, height: 70.87),
                .es: Badge(image: "StoreBadges/google_play-es", text: "Descargar en Google Play", width: 238.96, height: 70.87),
            ]
        ),
    ]
}
