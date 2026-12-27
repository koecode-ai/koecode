// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/project-icons: do not edit. Regenerate with `go -C assets/project-icons run ./cmd/generate`.

import Foundation

/// The icons a project may choose, in the order the pickers show them (../assets/project-icons, its README). A
/// case's raw value is the SF Symbol the project stores; its name is the engine's for the same icon.
public enum ProjectIcon: String, Codable, CaseIterable {
    case folder = "folder.fill"
    case code = "chevron.left.forwardslash.chevron.right"
    case terminal = "terminal.fill"
    case app = "app.fill"
    case gear = "gearshape.fill"
    case star = "star.fill"
    case heart = "heart.fill"
    case bookmark = "bookmark.fill"
    case flag = "flag.fill"
    case bolt = "bolt.fill"
    case leaf = "leaf.fill"
    case globe = "globe"
    case cloud = "cloud.fill"
    case server = "server.rack"
    case cpu = "cpu.fill"
    case doc = "doc.fill"
    case cube = "cube.fill"
    case gamecontroller = "gamecontroller.fill"
    case music = "music.note"
    case photo = "photo.fill"

    /// The icon of a project that chose none, and of a symbol this list does not have.
    public static var `default`: ProjectIcon { .folder }

    /// The icon's name for people, in the app's language (ProjectIcons.strings): what VoiceOver says for
    /// it in a picker.
    public var localizedName: String {
        switch self {
        case .folder: return String(localized: "folder", table: "ProjectIcons")
        case .code: return String(localized: "code", table: "ProjectIcons")
        case .terminal: return String(localized: "terminal", table: "ProjectIcons")
        case .app: return String(localized: "app", table: "ProjectIcons")
        case .gear: return String(localized: "gear", table: "ProjectIcons")
        case .star: return String(localized: "star", table: "ProjectIcons")
        case .heart: return String(localized: "heart", table: "ProjectIcons")
        case .bookmark: return String(localized: "bookmark", table: "ProjectIcons")
        case .flag: return String(localized: "flag", table: "ProjectIcons")
        case .bolt: return String(localized: "bolt", table: "ProjectIcons")
        case .leaf: return String(localized: "leaf", table: "ProjectIcons")
        case .globe: return String(localized: "globe", table: "ProjectIcons")
        case .cloud: return String(localized: "cloud", table: "ProjectIcons")
        case .server: return String(localized: "server", table: "ProjectIcons")
        case .cpu: return String(localized: "cpu", table: "ProjectIcons")
        case .doc: return String(localized: "doc", table: "ProjectIcons")
        case .cube: return String(localized: "cube", table: "ProjectIcons")
        case .gamecontroller: return String(localized: "gamecontroller", table: "ProjectIcons")
        case .music: return String(localized: "music", table: "ProjectIcons")
        case .photo: return String(localized: "photo", table: "ProjectIcons")
        }
    }
}
