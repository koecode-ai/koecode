// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Decides whether this launch is the first one after an update and which
// versions' notes to show.

import Foundation
import Observation

@MainActor @Observable
final class WhatsNewTracker {
    static let shared = WhatsNewTracker()

    /// Last version whose notes were shown, or the version installed fresh.
    static let lastSeenKey = "whatsNewLastSeenVersion"
    /// Debug builds: `-KoeWhatsNewPreview YES` shows the newest notes at launch.
    static let previewArgument = "KoeWhatsNewPreview"
    /// An update can skip versions; more than this many would be a wall.
    private static let maxReleasesShown = 3

    /// Releases on screen; the sheet shows while this is not empty.
    private(set) var presented: [WhatsNewRelease] = []
    @ObservationIgnored private var pending: [WhatsNewRelease] = []

    /// Called once from the App's init, before onboarding can complete: a
    /// fresh install must be told apart from an update by what was stored
    /// before this launch.
    func evaluateLaunch(onboardingCompletedKey: String) {
        let defaults = UserDefaults.standard
        #if DEBUG
        if defaults.bool(forKey: Self.previewArgument) {
            pending = Array(WhatsNewCatalog.releases.prefix(1))
            return
        }
        #endif
        guard let current = AppVersion.current else { return }
        let shipped = WhatsNewCatalog.releases.filter { release in
            release.appVersion.map { $0 <= current } ?? false
        }
        if let seen = defaults.string(forKey: Self.lastSeenKey).flatMap(AppVersion.init) {
            guard seen < current else { return }
            pending = Array(shipped.filter { release in
                release.appVersion.map { $0 > seen } ?? false
            }.prefix(Self.maxReleasesShown))
        } else if defaults.bool(forKey: onboardingCompletedKey) {
            // Updated from a version that predates these notes: show only the
            // newest, not the whole history.
            pending = Array(shipped.prefix(1))
        }
        // A fresh install (the home covers it), or an update without notes.
        if pending.isEmpty {
            defaults.set(current.string, forKey: Self.lastSeenKey)
        }
    }

    /// Shows what `evaluateLaunch` found, once the main window is up. The
    /// version counts as seen when shown, not when dismissed: a launch that
    /// never shows the window (start at login) keeps it for the next one.
    func presentPending() {
        guard !pending.isEmpty else { return }
        presented = pending
        pending = []
        if let current = AppVersion.current {
            UserDefaults.standard.set(current.string, forKey: Self.lastSeenKey)
        }
    }

    /// The newest notes on demand (debug menu).
    func showLatest() {
        presented = Array(WhatsNewCatalog.releases.prefix(1))
    }

    func dismiss() {
        presented = []
    }
}
