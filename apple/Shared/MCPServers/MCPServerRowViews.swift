// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Pieces shared by the project's MCP tab, on the Mac and the iPad, and the Mac's Settings
// section: the origin badge, the transport's icon and the built-in KoeCode row. The tool list
// and the restart banner are the Mac's (MCPServerMacViews.swift).

import SwiftUI

struct MCPScopeBadge: View {
    let scope: MCPScope

    var body: some View {
        Text(L10n.mcpScope(scope))
            .font(.caption2.weight(.semibold))
            .foregroundStyle(color)
            .padding(.horizontal, 6)
            .padding(.vertical, 1)
            .background(Capsule().fill(color.opacity(0.15)))
    }

    private var color: Color {
        switch scope {
        case .engine: .purple
        case .user: .blue
        case .project: .green
        case .local: .orange
        case .builtIn: .accentColor
        }
    }
}

struct MCPTransportIcon: View {
    let transport: MCPTransport

    var body: some View {
        Image(systemName: transport == .stdio ? "terminal" : "globe")
            .foregroundStyle(.secondary)
            .frame(width: 20)
            .help(L10n.mcpTransport(transport))
    }
}

/// KoeCode's own server: passed inline to every session with `--mcp-config`,
/// never written anywhere, so it can be neither edited nor turned off.
struct MCPBuiltInServerRow: View {
    /// Off under the project tab's «Integrado» group, which already says it.
    var showsBadge = true

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "lock.fill")
                .foregroundStyle(.secondary)
                .frame(width: 20)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(MCPEffectiveServer.builtInName)
                        .fontWeight(.medium)
                    if showsBadge {
                        MCPScopeBadge(scope: .builtIn)
                    }
                }
                Text(L10n.mcpBuiltInDescription)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer()
        }
    }
}
