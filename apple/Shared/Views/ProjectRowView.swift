// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The project row of every session list: the Mac and iPad sidebars and the
// iPhone. Each platform adds its context menu around it.

import SwiftUI

/// A sidebar's project row, which the Mac's machine card lines up with.
enum ProjectRowLayout {
    static let iconSize: CGFloat = 24
    static let spacing: CGFloat = 10
    static let inset: CGFloat = 4
}

#if os(macOS)
/// What every row of the Mac's sidebar ends in: its status dot, then one column for its last
/// element (a project's «›», a machine's arrow, Koe's «⋯», nothing on a session), as wide in all of
/// them, so the dots fall on one vertical.
enum SidebarRowEnd {
    static let width: CGFloat = 14
    /// From the dot's trailing edge to the row's.
    static let dotInset = ProjectRowLayout.inset + width + ProjectRowLayout.spacing
}
#endif

struct ProjectRowView<StatusIndicator: View>: View {
    let project: ProjectSummary
    let sessionCount: Int
    /// Processes of the project, for the running badge.
    let processes: [ProjectProcessSummary]
    let style: SessionListRowStyle
    /// The bell and the aggregated status dot. The Mac sidebar passes a view observing the
    /// project's sessions, so their events redraw that view and not the row.
    let statusIndicator: StatusIndicator
    /// The project's engine, while the device works with several (iPhone and iPad).
    var engineName: String?

    #if os(macOS)
    @State private var isHovered = false
    #endif

    init(
        project: ProjectSummary,
        sessionCount: Int,
        processes: [ProjectProcessSummary],
        style: SessionListRowStyle = .sidebar,
        engineName: String? = nil,
        @ViewBuilder statusIndicator: () -> StatusIndicator
    ) {
        self.project = project
        self.sessionCount = sessionCount
        self.processes = processes
        self.style = style
        self.statusIndicator = statusIndicator()
        self.engineName = engineName
    }

    private var isCard: Bool { style == .card }

    var body: some View {
        HStack(spacing: isCard ? 12 : ProjectRowLayout.spacing) {
            ProjectIconView(project: project, size: isCard ? 28 : ProjectRowLayout.iconSize)

            VStack(alignment: .leading, spacing: 2) {
                Text(project.name)
                    .fontWeight(.medium)
                    .lineLimit(1)

                HStack(spacing: 6) {
                    if let engineName {
                        EngineNameTag(name: engineName)
                    }
                    Text(L10n.sessionCount(count: sessionCount))
                }
                .font(.caption)
                .foregroundStyle(.secondary)
            }

            Spacer()

            ProjectProcessesBadge(processes: processes)

            statusIndicator

            Image(systemName: "chevron.right")
                .font(.caption)
                .foregroundStyle(.tertiary)
                #if os(macOS)
                .frame(width: SidebarRowEnd.width)
                #endif
        }
        .padding(.vertical, isCard ? 14 : 6)
        .padding(.horizontal, isCard ? 16 : ProjectRowLayout.inset)
        #if os(macOS)
        .background {
            if isHovered {
                RoundedRectangle(cornerRadius: 8)
                    .fill(Color.primary.opacity(0.06))
                    .padding(.horizontal, -6)
                    .padding(.vertical, -3)
            }
        }
        .onHover { hovering in
            isHovered = hovering
        }
        #endif
        .contentShape(Rectangle())
        .sessionListCard(style)
    }
}

extension ProjectRowView where StatusIndicator == ProjectStatusIndicators {
    /// `statusDotColor`: the most urgent colour of the running sessions; nil
    /// when none runs (no dot). `bell`: that of its sessions.
    init(
        project: ProjectSummary,
        sessionCount: Int,
        statusDotColor: Color?,
        bell: SessionBellReason? = nil,
        style: SessionListRowStyle = .sidebar,
        engineName: String? = nil
    ) {
        self.init(project: project, sessionCount: sessionCount, processes: project.processes, style: style,
                  engineName: engineName) {
            ProjectStatusIndicators(color: statusDotColor, bell: bell)
        }
    }
}

/// Trailing end of a project row, as its sessions' (`SessionStatusIndicators`): the bell while the
/// row of one of them has it, then the aggregated status dot, none when no session runs.
struct ProjectStatusIndicators: View {
    let color: Color?
    let bell: SessionBellReason?

    var body: some View {
        if color != nil || bell != nil {
            HStack(spacing: 8) {
                if let bell {
                    SessionBell(reason: bell)
                }
                // Without a dot its room stays, so the bells fall on one column.
                Circle()
                    .fill(color ?? .clear)
                    .frame(width: 8, height: 8)
            }
        }
    }
}

#if DEBUG
#Preview("Project Rows") {
    List {
        ProjectRowView(
            project: ProjectSummary(id: UUID(), name: "My Project", color: "blue", icon: "folder.fill"),
            sessionCount: 3,
            statusDotColor: .blue
        )
        ProjectRowView(
            project: ProjectSummary(id: UUID(), name: "Another Project", color: "purple", icon: "star.fill"),
            sessionCount: 1,
            statusDotColor: nil
        )
    }
    .frame(width: 280)
}
#endif
