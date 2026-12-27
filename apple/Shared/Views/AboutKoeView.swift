// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Card behind "About Koe…" in the band's context menu: the living fox at a
// size where its pixels show, and where the name and the face come from.

import SwiftUI

public struct AboutKoeView: View {
    /// Folder of Koe's memory, shown on the Mac only (remote devices cannot open it).
    let memoryFolder: String?
    @Environment(\.dismiss) private var dismiss

    public init(memoryFolder: String? = nil) {
        self.memoryFolder = memoryFolder
    }

    public var body: some View {
        #if os(macOS)
        card
            .padding(28)
            .frame(width: 360)
        #else
        // A medium sheet is shorter than the card: scroll from the top so the
        // fox is never clipped, and let the user pull it to full height.
        ScrollView {
            card
                .padding(.horizontal, 28)
                .padding(.top, 32)
                .padding(.bottom, 28)
                .frame(maxWidth: 420)
                .frame(maxWidth: .infinity)
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        #endif
    }

    private var card: some View {
        VStack(spacing: 16) {
            // 16 px grid × 6: integer scale keeps every pixel square.
            KoePixelView(scale: 6, paws: true)

            VStack(spacing: 4) {
                Text(L10n.orchestratorSessionName)
                    .font(.title.weight(.bold))
                Text(L10n.aboutKoeTagline)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }

            Text(L10n.aboutKoeStory)
                .font(.body)
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)

            if let memoryFolder {
                Text(L10n.aboutKoeMemory(folder: memoryFolder))
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }

            #if os(macOS)
            Button(L10n.close) { dismiss() }
                .keyboardShortcut(.defaultAction)
                .padding(.top, 4)
            #endif
        }
    }
}
