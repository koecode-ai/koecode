// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

extension View {
    /// Covers the view of a terminal with no chat to fall back to (a process's, the Shell tab's)
    /// with the «Abierta en ‹dispositivo›» notice while it is away, with «Abrir aquí» (`openHere`,
    /// the user's take). The agent's terminal never shows it: its session shows the chat instead
    /// (`ObservedSession.showsChat`). Every such view of the Mac, the iPhone and the iPad shows it
    /// this way, and only this way.
    func terminalOpenElsewhere(_ away: TerminalAway?, canOpenHere: Bool = true,
                               openHere: @escaping () -> Void) -> some View {
        overlay {
            if let away {
                TerminalOpenElsewhereView(device: away.device, canOpenHere: canOpenHere, onOpenHere: openHere)
            }
        }
    }
}

/// In place of a terminal with no chat that is open on another device (`../engine/docs/protocol.md`,
/// «Terminals: open on one device»): that device, «Abierta en ‹dispositivo›» (or «en otro
/// dispositivo» when the engine does not say which), why, and «Abrir aquí», the gesture that takes
/// it. The same notice as Android's and the desktop's, on the terminal's own dark colours in light
/// and dark. Placed with `terminalOpenElsewhere`.
struct TerminalOpenElsewhereView: View {
    let device: TerminalDevice?
    /// Off while the engine is not connected: nothing could take it.
    var canOpenHere = true
    let onOpenHere: () -> Void

    var body: some View {
        ZStack {
            Self.background.ignoresSafeArea()
            VStack(spacing: 0) {
                Image(systemName: Self.symbol(for: device))
                    .font(.system(size: 40, weight: .light))
                    .foregroundStyle(Self.foreground.opacity(0.8))
                    .padding(.bottom, 12)
                Text(device.map { L10n.terminalOpenOn(device: $0.name) } ?? L10n.terminalOpenOnAnotherDevice)
                    .font(.title3.weight(.semibold))
                    .foregroundStyle(Self.foreground)
                    .padding(.bottom, 4)
                Text(L10n.terminalOneDeviceAtATime)
                    .font(.callout)
                    .foregroundStyle(Self.foreground.opacity(0.7))
                    .padding(.bottom, 16)
                Button(L10n.terminalOpenHere, action: onOpenHere)
                    .buttonStyle(.bordered)
                    .tint(Self.foreground)
                    .disabled(!canOpenHere)
                    .accessibilityIdentifier("terminal-open-here")
            }
            .multilineTextAlignment(.center)
            .padding(24)
        }
        .environment(\.colorScheme, .dark)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("terminal-open-elsewhere")
    }

    /// The terminals' own background and text (`MacTerminal`, `RemoteSwiftTermView`).
    static let background = Color(red: 0.102, green: 0.102, blue: 0.118)
    static let foreground = Color(red: 0.898, green: 0.898, blue: 0.898)

    /// The device's symbol, as every client draws it: a laptop for the Mac, a tablet, a phone,
    /// else a computer.
    static func symbol(for device: TerminalDevice?) -> String {
        switch device?.kind {
        case .macApp: "laptopcomputer"
        case .ipad: "ipad"
        case .ios: "iphone"
        case .android: device?.isTablet == true ? "ipad" : "iphone"
        default: "desktopcomputer"
        }
    }
}
