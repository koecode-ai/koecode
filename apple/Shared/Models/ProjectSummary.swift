// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A project of the engine as the Mac and the iPhone show it; EngineAppModels
// fills it from the engine.

import Foundation
import SwiftUI

/// A project of the engine, as the session lists show it.
public struct ProjectSummary: Identifiable, Equatable, Sendable {
    public let id: UUID
    public let name: String
    public let color: String  // The color's name (blue, red…)
    public let icon: String   // The SF Symbol's name (folder.fill…)
    public let customIconData: Data?  // A picture of its own, as a PNG
    public let rootDirectory: String?  // Absolute path on the engine's computer; informative only on iOS
    /// The project's own session at its root.
    public let mainSessionId: UUID?
    /// The project's own agent, a catalogue id, and its model: what its new sessions run unless
    /// another is chosen; nil for a project without them.
    public let agent: String?
    public let model: String?
    public let context: String?
    /// Max size of a project context: it travels in argv (`--append-system-prompt`),
    /// so it must stay far below ARG_MAX, and it is paid for in every session.
    nonisolated public static let maxContextLength = 8_000
    /// Nil for contexts written before it was recorded.
    public let contextChange: ProjectContextChange?
    /// Live state, filled from the engine's project.
    var processes: [ProjectProcessSummary] = []
    /// The one most in need of the user first.
    var openPlans: [ProjectPlanSummary] = []

    public init(
        id: UUID,
        name: String,
        color: String,
        icon: String,
        customIconData: Data? = nil,
        rootDirectory: String? = nil,
        mainSessionId: UUID? = nil,
        agent: String? = nil,
        model: String? = nil,
        context: String? = nil,
        contextChange: ProjectContextChange? = nil
    ) {
        self.id = id
        self.name = name
        self.color = color
        self.icon = icon
        self.customIconData = customIconData
        // An empty path or context means none, the same as nil.
        self.rootDirectory = Self.nonEmpty(rootDirectory)
        self.mainSessionId = mainSessionId
        self.agent = agent
        self.model = model
        self.context = Self.nonEmpty(context)
        self.contextChange = contextChange
    }

    private static func nonEmpty(_ value: String?) -> String? {
        guard let value, !value.isEmpty else { return nil }
        return value
    }

    /// The colour of the palette the project has; the default one for a name it does not know.
    public var projectColor: ProjectColor { ProjectColor(rawValue: color) ?? .default }

    /// The symbol of the Mac's choices the project has; the default one for a symbol it does
    /// not know.
    public var projectIcon: ProjectIcon { ProjectIcon(rawValue: icon) ?? .default }

    /// The project whose root is `directory` or one of its ancestors; with
    /// nested roots, the deepest. A session created there belongs to it, and
    /// with it its project skills, notes and context.
    public static func containing(_ directory: URL, in projects: [ProjectSummary]) -> ProjectSummary? {
        let path = directory.standardizedFileURL.path
        return projects
            .compactMap { project -> (ProjectSummary, String)? in
                guard let root = project.rootDirectory, !root.isEmpty else { return nil }
                let rootPath = URL(fileURLWithPath: NSString(string: root).expandingTildeInPath).standardizedFileURL.path
                guard path == rootPath || path.hasPrefix(rootPath.hasSuffix("/") ? rootPath : rootPath + "/") else { return nil }
                return (project, rootPath)
            }
            .max { $0.1.count < $1.1.count }?.0
    }
}

// MARK: - Project Draft

/// A project «New project…» hands back to «New session», not on the engine yet: «New
/// session» shows it as its chosen project and makes it with its session as the main one, in
/// one `project.create`. Cancelling «New session» leaves nothing made.
public nonisolated struct ProjectDraft: Identifiable, Equatable, Sendable {
    /// The project's id: its entry in «New session»'s project picker until the engine makes it,
    /// and the one the engine makes it with (`made(as:)` gives it another), so that «Create» again
    /// does not make a second one.
    public let id: UUID
    public var name: String
    /// The root on the engine's machine: an absolute path, or one relative to its home.
    public var rootDirectory: String
    /// Absent: the engine's choice.
    public var color: String?
    public var icon: String?
    /// The project's own agent and model, when they were chosen; a model goes with its agent.
    public var agent: String?
    public var model: String?
    /// A PNG, sent with `project.set_image` once the project is made.
    public var picture: Data?

    /// This draft, for the engine to make with `id`: «New session» gives it the id of all it sends
    /// (`CreationID`), as its session's name, agent and model go in the same `project.create`.
    func made(as id: UUID) -> ProjectDraft {
        ProjectDraft(id: id, name: name, rootDirectory: rootDirectory, color: color,
                     icon: icon, agent: agent, model: model, picture: picture)
    }

    /// This draft, or `last`, the one the form sent before, when they say the same.
    func resuming(_ last: ProjectDraft?) -> ProjectDraft {
        guard let last else { return self }
        return made(as: last.id) == last ? last : self
    }

    public init(id: UUID = UUID(), name: String, rootDirectory: String, color: String? = nil,
                icon: String? = nil, agent: String? = nil, model: String? = nil, picture: Data? = nil) {
        self.id = id
        self.name = name
        self.rootDirectory = rootDirectory
        self.color = color
        self.icon = icon
        self.agent = agent
        self.model = model
        self.picture = picture
    }

    /// A session's folder as `main_session.cwd` takes it: nil for the root itself, which is
    /// what an absent `cwd` means.
    public func mainSessionCwd(_ folder: URL?) -> String? {
        guard let folder else { return nil }
        let path = folder.standardizedFileURL.path
        let root = URL(fileURLWithPath: NSString(string: rootDirectory).expandingTildeInPath).standardizedFileURL.path
        return path == root ? nil : path
    }
}

// MARK: - Project Color

/// The colors a project can have.
public enum ProjectColor: String, Codable, CaseIterable {
    case blue
    case purple
    case pink
    case red
    case orange
    case yellow
    case green
    case teal
    case gray

    public var color: Color {
        switch self {
        case .blue: return .blue
        case .purple: return .purple
        case .pink: return .pink
        case .red: return .red
        case .orange: return .orange
        case .yellow: return .yellow
        case .green: return .green
        case .teal: return .teal
        case .gray: return .gray
        }
    }

    /// The color in hexadecimal, for ProjectIconView.
    public var hexValue: String {
        switch self {
        case .blue: return "#007AFF"
        case .purple: return "#AF52DE"
        case .pink: return "#FF2D55"
        case .red: return "#FF3B30"
        case .orange: return "#FF9500"
        case .yellow: return "#FFCC00"
        case .green: return "#34C759"
        case .teal: return "#5AC8FA"
        case .gray: return "#8E8E93"
        }
    }

    public static var `default`: ProjectColor { .blue }
}

/// When the project context last changed and who changed it, as far as the engine
/// can tell: the editor (Mac or a paired device) is the user; an MCP call
/// names its calling session.
public nonisolated struct ProjectContextChange: Codable, Equatable, Sendable {
    public enum Source: String, Codable, Sendable {
        case user
        case orchestrator
        case session
    }

    public let date: Date
    public let source: Source?
    /// Only for `.session`.
    public let sessionName: String?

    public init(date: Date = Date(), source: Source?, sessionName: String? = nil) {
        self.date = date
        self.source = source
        self.sessionName = sessionName
    }
}
