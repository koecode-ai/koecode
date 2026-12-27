// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The session's title, shared between macOS and iOS: "Project › Session", its parts apart for the
// title islands (Shared/Views/SessionIslands.swift), where each part opens its actions.

import SwiftUI

// MARK: - Session Data for Title View

/// What the title needs of a session.
public struct SessionTitleData: Identifiable, Equatable {
    public let id: UUID
    public let name: String
    public let projectId: UUID?
    public let projectName: String?
    public let projectIconName: String?
    public let projectColorHex: String?
    public let projectCustomIconData: Data?
    /// Koe's session, which wears the fox where the others wear their project's icon.
    public let isKoe: Bool
    /// Koe looks after the session (its footprint): the title wears the fox after the name.
    public var hasKoeFootprint: Bool

    public init(
        id: UUID,
        name: String,
        projectId: UUID? = nil,
        projectName: String? = nil,
        projectIconName: String? = nil,
        projectColorHex: String? = nil,
        projectCustomIconData: Data? = nil,
        isKoe: Bool = false,
        hasKoeFootprint: Bool = false
    ) {
        self.id = id
        self.name = name
        self.projectId = projectId
        self.projectName = projectName
        self.projectIconName = projectIconName
        self.projectColorHex = projectColorHex
        self.projectCustomIconData = projectCustomIconData
        self.isKoe = isKoe
        self.hasKoeFootprint = hasKoeFootprint
    }
}

/// "Project > Session" (the project's icon before it, Koe's fox, the footprint after the name),
/// with the dropdown's chevron when the title opens something, in one piece. The title islands
/// press its two parts apart (`SessionTitleProjectLabel`, `SessionTitleNameLabel`).
public struct SessionTitleLabel: View {
    let session: SessionTitleData
    var showsChevron: Bool

    public init(session: SessionTitleData, showsChevron: Bool) {
        self.session = session
        self.showsChevron = showsChevron
    }

    public var body: some View {
        HStack(spacing: 6) {
            if session.projectName != nil {
                SessionTitleProjectLabel(session: session)

                SessionTitleSeparator()
            }

            SessionTitleNameLabel(session: session, showsChevron: showsChevron)
        }
    }
}

/// The title's project: its icon and its name; nothing outside a project.
public struct SessionTitleProjectLabel: View {
    let session: SessionTitleData

    public init(session: SessionTitleData) {
        self.session = session
    }

    public var body: some View {
        if let projectName = session.projectName {
            HStack(spacing: 6) {
                ProjectIconView(
                    iconName: session.projectIconName ?? "folder.fill",
                    colorHex: session.projectColorHex ?? "#007AFF",
                    customIconData: session.projectCustomIconData,
                    size: 20,
                    name: projectName
                )

                Text(projectName)
                    .foregroundColor(.secondary)
            }
        }
    }
}

/// The «›» between the title's project and its session.
public struct SessionTitleSeparator: View {
    public init() {}

    public var body: some View {
        Image(systemName: "chevron.right")
            .font(.caption)
            .foregroundStyle(.tertiary)
    }
}

/// The title's session: Koe's fox, its name, the footprint, and the chevron when it opens
/// something.
public struct SessionTitleNameLabel: View {
    let session: SessionTitleData
    var showsChevron: Bool
    var showsKoeIcon: Bool

    public init(session: SessionTitleData, showsChevron: Bool, showsKoeIcon: Bool = true) {
        self.session = session
        self.showsChevron = showsChevron
        self.showsKoeIcon = showsKoeIcon
    }

    public var body: some View {
        HStack(spacing: 6) {
            if showsKoeIcon && session.isKoe {
                KoePixelView(fitting: 20)
            }

            Text(session.name)
                .fontWeight(.medium)

            if session.hasKoeFootprint {
                KoeFootprintMark(width: 16)
            }

            if showsChevron {
                Image(systemName: "chevron.down")
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
            }
        }
    }
}

// MARK: - Preview

#Preview {
    VStack(spacing: 20) {
        // Without a project
        SessionTitleLabel(session: SessionTitleData(id: UUID(), name: "Mi Sesión"), showsChevron: false)

        // With a project
        SessionTitleLabel(
            session: SessionTitleData(
                id: UUID(),
                name: "Feature Branch",
                projectId: UUID(),
                projectName: "KoeCode",
                projectIconName: "terminal.fill",
                projectColorHex: "#34C759"
            ),
            showsChevron: true
        )
    }
    .padding()
}
