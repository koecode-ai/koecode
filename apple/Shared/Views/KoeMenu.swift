// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Koe's menu, the one behind the «⋯» of its capsule or band and its context menu on every
// device: «Pausar a Koe» or «Reanudar a Koe» as the engine
// says (`decision.paused`), «Lo que hizo Koe», the global knowledge and «Sobre Koe».

import SwiftUI

/// What Koe's menu holds; a nil entry is left out.
struct KoeMenuEntries {
    /// Whether the engine has Koe paused; nil until it said, which leaves the entry out.
    var isPaused: Bool?
    /// Sends `decision.pause`; nil where the engine does not serve it.
    var setPaused: ((Bool) -> Void)?
    var openLog: (() -> Void)?
    var openKnowledge: (() -> Void)?
    var openAbout: (() -> Void)?
}

/// The menu's items, for a `Menu` and a `contextMenu` alike.
struct KoeMenuContent: View {
    let entries: KoeMenuEntries

    var body: some View {
        if let isPaused = entries.isPaused, let setPaused = entries.setPaused {
            Button {
                setPaused(!isPaused)
            } label: {
                Label(isPaused ? L10n.koeMenuResume : L10n.koeMenuPause,
                      systemImage: isPaused ? "play.circle" : "pause.circle")
            }
        }
        if let openLog = entries.openLog {
            Button(action: openLog) {
                Label(L10n.autonomyLogTitle, systemImage: "list.bullet.rectangle")
            }
        }
        if let openKnowledge = entries.openKnowledge {
            Button(action: openKnowledge) {
                Label(L10n.knowledgeGlobalTitle, systemImage: "books.vertical")
            }
        }
        if let openAbout = entries.openAbout {
            Button(action: openAbout) {
                Label(L10n.aboutKoe, systemImage: "info.circle")
            }
        }
    }
}

/// The «⋯» that opens Koe's menu, at the end of its capsule or band.
struct KoeMenuButton: View {
    /// The side of its tap target.
    static let side: CGFloat = 28

    let entries: KoeMenuEntries
    var font: Font = .body

    var body: some View {
        Menu {
            KoeMenuContent(entries: entries)
        } label: {
            Image(systemName: "ellipsis")
                .font(font.weight(.semibold))
                .foregroundStyle(.secondary)
                .frame(minWidth: Self.side, minHeight: Self.side)
                .contentShape(Rectangle())
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .fixedSize()
        .accessibilityLabel(L10n.koeMenu)
    }
}
