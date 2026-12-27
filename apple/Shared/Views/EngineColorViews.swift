// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// An engine's colour (`EngineInfo.engine_color`): the engine decides it (the one the user chose,
// else its own) and every client paints the one it says, so the same engine has the same colour
// on every device. It tints the engine's tag where the apps tell engines apart; an engine whose
// colour is not known (one never connected) keeps the neutral tag.

import KoeWire
import SwiftUI

extension EngineColor {
    /// The system colour it names; nil for a value this app does not know, shown as no colour.
    var tint: Color? {
        switch self {
        case .blue: .blue
        case .purple: .purple
        case .teal: .teal
        case .orange: .orange
        case .pink: .pink
        case .indigo: .indigo
        case .mint: .mint
        case .brown: .brown
        case .unknown: nil
        }
    }

    /// Its name, for VoiceOver and the pointer.
    var title: String {
        switch self {
        case .blue: L10n.engineColorBlue
        case .purple: L10n.engineColorPurple
        case .teal: L10n.engineColorTeal
        case .orange: L10n.engineColorOrange
        case .pink: L10n.engineColorPink
        case .indigo: L10n.engineColorIndigo
        case .mint: L10n.engineColorMint
        case .brown: L10n.engineColorBrown
        case .unknown(let raw): raw
        }
    }
}

/// «Color» in an engine's settings: the palette's swatches, the engine's colour marked. Choosing
/// one sends it to the engine (`engine.set_color`), which tells every client. Shown
/// once the engine has said its name and colour.
struct EngineColorPicker: View {
    let model: EngineName

    var body: some View {
        if model.name != nil {
            LabeledContent(L10n.engineColor) {
                HStack(spacing: 8) {
                    ForEach(EngineColor.knownCases, id: \.self) { color in
                        swatch(color)
                    }
                }
                .disabled(model.isChoosingColor)
            }
        }
    }

    private func swatch(_ color: EngineColor) -> some View {
        let selected = model.color == color
        return Button {
            Task { await model.setColor(color) }
        } label: {
            Circle()
                .fill(color.tint ?? .gray)
                .frame(width: 16, height: 16)
                .padding(3)
                .overlay {
                    Circle().strokeBorder(selected ? Color.primary.opacity(0.55) : .clear, lineWidth: 2)
                }
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .help(color.title)
        .accessibilityLabel(color.title)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
