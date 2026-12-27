// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// List of sessions grouped by project (as on the iPhone).
// Tapping a session activates it on the iPhone and the Mac.

import SwiftUI

struct SessionsView: View {
    @Environment(PhoneLink.self) private var phone

    var body: some View {
        if groups.isEmpty {
            VStack(spacing: 8) {
                Image(systemName: activeOnly ? "bolt.slash" : "tray")
                    .font(.title3)
                    .foregroundStyle(.secondary)
                Text(activeOnly ? L10n.noActiveSessions : L10n.noSessions)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
        } else {
            List {
                ForEach(groups) { group in
                    Section {
                        ForEach(group.sessions) { session in
                            row(for: session)
                        }
                    } header: {
                        header(for: group)
                    }
                }
            }
        }
    }

    // MARK: - Grouping by project

    /// The watch follows the iPhone's "active sessions only" filter.
    private var activeOnly: Bool {
        phone.state?.activeSessionsOnly ?? false
    }

    private struct ProjectGroup: Identifiable {
        let id: String
        let name: String?
        let color: Color
        let icon: String?
        var sessions: [WatchSessionInfo]
    }

    /// Consecutive sessions of the same project from orderedVisibleSessions, the iPhone's list. The
    /// swipe of ControlsView goes over the running sessions only, whatever this list shows.
    private var groups: [ProjectGroup] {
        var result: [ProjectGroup] = []
        for session in phone.state?.orderedVisibleSessions ?? [] {
            let key = session.projectName ?? ""
            if result.last?.id == key {
                result[result.count - 1].sessions.append(session)
            } else {
                result.append(ProjectGroup(
                    id: key,
                    name: key.isEmpty ? nil : key,
                    color: session.projectTint,
                    icon: session.projectIcon,
                    sessions: [session]
                ))
            }
        }
        return result
    }

    private func header(for group: ProjectGroup) -> some View {
        HStack(spacing: 4) {
            if let name = group.name {
                Image(systemName: group.icon ?? "folder.fill")
                    .font(.system(size: 10))
                    .foregroundStyle(group.color)
                Text(name)
            } else {
                Text(L10n.sessions)
            }
        }
        .font(.caption2)
    }

    // MARK: - Rows

    private func row(for session: WatchSessionInfo) -> some View {
        Button {
            phone.selectSession(session.id)
        } label: {
            HStack(spacing: 6) {
                Circle()
                    .fill(statusColor(for: session))
                    .frame(width: 8, height: 8)
                Text(session.name)
                    .font(.footnote)
                    .lineLimit(1)
                Spacer()
                if session.id == phone.effectiveActiveSessionId {
                    Image(systemName: "checkmark")
                        .font(.caption2)
                        .foregroundStyle(.blue)
                }
            }
        }
    }

    /// The state colors of SessionSnapshot.statusColorName.
    private func statusColor(for session: WatchSessionInfo) -> Color {
        if session.isWaitingPermission { return .orange }
        if session.isProcessing { return .blue }
        if session.isRunning { return .green }
        return .gray
    }
}

extension WatchSessionInfo {
    var projectTint: Color {
        switch projectColor {
        case "red": return .red
        case "orange": return .orange
        case "yellow": return .yellow
        case "green": return .green
        case "teal": return .teal
        case "cyan": return .cyan
        case "indigo": return .indigo
        case "purple": return .purple
        case "pink": return .pink
        case "brown": return .brown
        case "gray": return .gray
        default: return .blue
        }
    }
}
