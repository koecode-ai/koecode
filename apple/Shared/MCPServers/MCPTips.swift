// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The project's MCP tab's tip on the iPad: shown once at its top, which the
// user closes and that does not come back. The same text stays behind the «i» of the tab's first
// group (`MCPInfoButton`), with what every session of the project gets.

import SwiftUI
import TipKit

/// The iPad project tab only switches servers. User servers are editable in Settings.
struct MCPEditOnComputerTip: Tip {
    var title: Text { Text(L10n.mcpTipEditTitle) }
    var message: Text? { Text(L10n.mcpEditElsewhere) }
    var image: Image? { Image(systemName: "laptopcomputer") }
}

/// The «i» beside a group's title: its explanation, in a popover, for as long as the user wants it.
struct MCPInfoButton: View {
    let text: String
    @State private var isShown = false

    var body: some View {
        Button {
            isShown.toggle()
        } label: {
            Image(systemName: "info.circle")
        }
        .buttonStyle(.borderless)
        .foregroundStyle(.secondary)
        .accessibilityLabel(L10n.mcpMoreInfo)
        .help(L10n.mcpMoreInfo)
        .popover(isPresented: $isShown, arrowEdge: .bottom) {
            Text(text)
                .font(.callout)
                .fixedSize(horizontal: false, vertical: true)
                .frame(width: 300, alignment: .leading)
                .padding(14)
                .presentationCompactAdaptation(.popover)
        }
    }
}
