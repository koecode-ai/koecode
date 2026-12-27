// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Mac's own pieces of the project's MCP tab and the Settings section: the tool list with
// its allow switches and the "changes apply on restart" banner. The iPad only switches servers.

import SwiftUI

/// The server's tools, listed on demand, each with an allow toggle when
/// `setDenied` is given.
struct MCPToolsList: View {
    let listing: MCPToolListing?
    let isLoading: Bool
    var isDenied: (String) -> Bool = { _ in false }
    /// The rule is in a settings file KoeCode does not write.
    var isLocked: (String) -> Bool = { _ in false }
    var serverDenied = false
    var setDenied: ((String, Bool) -> Void)?
    let refresh: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if isLoading {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(L10n.mcpToolsLoading)
                        .foregroundStyle(.secondary)
                }
            } else if let listing {
                content(listing)
            }
        }
        .font(.callout)
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8).fill(Color.primary.opacity(0.04)))
    }

    @ViewBuilder
    private func content(_ listing: MCPToolListing) -> some View {
        switch listing {
        case .tools(let tools):
            if serverDenied {
                Label(L10n.mcpServerDenied, systemImage: "hand.raised.fill")
                    .foregroundStyle(.orange)
            }
            if tools.isEmpty {
                Text(L10n.mcpToolsEmpty).foregroundStyle(.secondary)
            }
            ForEach(tools) { tool in
                toolRow(tool)
            }
            refreshButton
        case .needsAuth:
            Text(L10n.mcpToolsNeedAuth).foregroundStyle(.secondary)
        case .unsupported:
            Text(L10n.mcpToolsUnsupported).foregroundStyle(.secondary)
        case .failed(let reason):
            Text(L10n.mcpToolsFailed(reason: reason))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            refreshButton
        }
    }

    private func toolRow(_ tool: MCPToolInfo) -> some View {
        HStack(alignment: .top, spacing: 8) {
            VStack(alignment: .leading, spacing: 1) {
                Text(tool.name)
                    .font(.callout.monospaced())
                    .strikethrough(isDenied(tool.name) || serverDenied)
                if !tool.description.isEmpty {
                    Text(tool.description)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                        .help(tool.description)
                }
            }
            Spacer(minLength: 8)
            if let setDenied {
                Toggle("", isOn: Binding(
                    get: { !isDenied(tool.name) && !serverDenied },
                    set: { setDenied(tool.name, !$0) }
                ))
                .toggleStyle(.switch)
                .controlSize(.mini)
                .labelsHidden()
                .disabled(isLocked(tool.name) || serverDenied)
                .help(isLocked(tool.name) ? L10n.mcpToolDeniedElsewhere : L10n.mcpToolsAllowedHelp)
            }
        }
    }

    private var refreshButton: some View {
        Button(L10n.mcpToolsRefresh, systemImage: "arrow.clockwise", action: refresh)
            .buttonStyle(.link)
            .font(.caption)
    }
}

/// Saved changes reach a session only when it starts again: this lists the
/// running ones and restarts them, skipping the busy ones.
struct MCPRestartBanner: View {
    let sessionNames: [String]
    let skipped: [String]
    let isRestarting: Bool
    let restart: () -> Void
    let dismiss: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "arrow.clockwise.circle.fill")
                .foregroundStyle(.orange)
                .font(.title3)
            VStack(alignment: .leading, spacing: 4) {
                Text(L10n.mcpRestartNeeded)
                    .fontWeight(.medium)
                if !sessionNames.isEmpty {
                    Text(L10n.mcpRestartRunning(sessions: sessionNames.joined(separator: ", ")))
                        .font(.callout)
                        .foregroundStyle(.secondary)
                }
                if !skipped.isEmpty {
                    Text(L10n.mcpRestartSkipped(sessions: skipped.joined(separator: ", ")))
                        .font(.callout)
                        .foregroundStyle(.orange)
                }
                HStack {
                    Button(action: restart) {
                        if isRestarting {
                            Label(L10n.mcpRestarting, systemImage: "hourglass")
                        } else {
                            Text(L10n.mcpRestartSessions)
                        }
                    }
                    .disabled(isRestarting || sessionNames.isEmpty)
                    Button(L10n.mcpRestartLater, action: dismiss)
                        .buttonStyle(.link)
                }
                .padding(.top, 2)
            }
            .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
        }
        .padding(12)
        .background(RoundedRectangle(cornerRadius: 10).fill(Color.orange.opacity(0.1)))
    }
}
