// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import SwiftUI
import os

// MARK: - The app's old project list

/// A project as the app kept it in its defaults before the engine kept the projects
/// (`savedProjects`). Only read: by the cut-over and by the move of the projects made after it
/// (`CutOverLegacyProjects`). The app shows the engine's projects as `ProjectSummary`.
struct LegacyProject: Codable, Identifiable, Equatable {
    let id: UUID
    var name: String
    var createdAt: Date
    var sortOrder: Int?
    var color: ProjectColor
    var icon: ProjectIcon
    var customIconPath: String?  // Takes priority over `icon`
    /// Folder of the project: its main session lives there, new sessions start
    /// there and relative paths resolve against it. Required for new projects;
    /// nil only on legacy projects without sessions. Other sessions may live
    /// anywhere.
    var rootDirectory: String?
    /// The project's own session, at its root, with no task area. It cannot be
    /// deleted or moved out; it goes with the project.
    var mainSessionId: UUID?
    /// Short, durable description of the project (purpose, client, how its parts
    /// fit together). Appended to the system prompt of every session in the
    /// project; maintained by the orchestrator and editable by the user.
    var context: String?
    var contextChange: ProjectContextChange?
    /// Long-running commands of the project.
    var processes: [ProjectProcess]?

    init(id: UUID = UUID(), name: String, color: ProjectColor = .default, icon: ProjectIcon = .default) {
        self.id = id
        self.name = name
        self.createdAt = Date()
        self.sortOrder = nil
        self.color = color
        self.icon = icon
        self.customIconPath = nil
    }

    // Stored data may lack the fields added later.
    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(UUID.self, forKey: .id)
        name = try container.decode(String.self, forKey: .name)
        createdAt = try container.decode(Date.self, forKey: .createdAt)
        sortOrder = try container.decodeIfPresent(Int.self, forKey: .sortOrder)
        color = try container.decodeIfPresent(ProjectColor.self, forKey: .color) ?? .default
        icon = try container.decodeIfPresent(ProjectIcon.self, forKey: .icon) ?? .default
        customIconPath = try container.decodeIfPresent(String.self, forKey: .customIconPath)
        rootDirectory = try container.decodeIfPresent(String.self, forKey: .rootDirectory)
        context = try container.decodeIfPresent(String.self, forKey: .context)
        // A source written by a newer build must not fail the whole project list.
        contextChange = try? container.decodeIfPresent(ProjectContextChange.self, forKey: .contextChange)
        processes = try container.decodeIfPresent([ProjectProcess].self, forKey: .processes)
        mainSessionId = try container.decodeIfPresent(UUID.self, forKey: .mainSessionId)
        // A `runtime` key left by an early development build is ignored, and not written again.
    }

    private enum CodingKeys: String, CodingKey {
        case id, name, createdAt, sortOrder, color, icon, customIconPath, rootDirectory, mainSessionId, context, contextChange, processes
    }
}

// MARK: - Session Type

enum SessionType: String, Codable, CaseIterable {
    case shell = "shell"
    case agent = "agent"

    var displayName: String {
        switch self {
        case .shell: return "Shell"
        case .agent: return "AI Agent"
        }
    }

    var icon: String {
        switch self {
        case .shell: return "terminal"
        case .agent: return "sparkles"
        }
    }

    /// Reads the old "claude" type as `.agent`.
    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        let rawValue = try container.decode(String.self)
        if rawValue == "claude" {
            self = .agent
        } else if let type = SessionType(rawValue: rawValue) {
            self = type
        } else {
            throw DecodingError.dataCorruptedError(in: container, debugDescription: "Unknown SessionType: \(rawValue)")
        }
    }
}

/// A session as the app kept it in its defaults (`savedSessions`) before the engine kept the
/// sessions. Only read: the cut-over imports them; the panels they kept are not (`PanelLayoutStore` reads its own format only). The
/// app shows the engine's sessions as `SessionSnapshot`, the same record the iPhone shows.
struct LegacySessionConfig: Codable, Identifiable, Equatable, ProjectAssignable {
    let id: UUID
    var name: String
    var workingDirectory: URL
    var type: SessionType
    var createdAt: Date
    var lastActivityAt: Date?
    var sortOrder: Int?
    var agentProvider: AgentProviderType?
    var providerSessionId: String?
    var projectId: UUID?
    /// nil → `.standard` (sessions saved before roles existed).
    var role: SessionRole?
    var taskArea: String?

    var isOrchestrator: Bool { role == .orchestrator }

    init(id: UUID = UUID(), name: String, workingDirectory: URL, type: SessionType, agentProvider: AgentProviderType? = nil, providerSessionId: String? = nil, projectId: UUID? = nil) {
        self.id = id
        self.name = name
        self.workingDirectory = workingDirectory
        self.type = type
        self.createdAt = Date()
        self.lastActivityAt = nil
        self.sortOrder = nil
        self.agentProvider = agentProvider ?? (type == .agent ? .claudeCode : nil)
        self.providerSessionId = providerSessionId
        self.projectId = projectId
    }
}

// MARK: - A session of the engine on the Mac

extension SessionSnapshot {
    /// A session about to be created (`session.create` gives it the engine's id), with the
    /// fields the Mac reads.
    init(id: UUID = UUID(), name: String, workingDirectory: URL, type: SessionType, projectId: UUID? = nil) {
        self.init(id: id)
        self.name = name
        self.path = workingDirectory.path
        self.fullPath = workingDirectory.path
        self.sessionType = type.rawValue
        self.projectId = projectId
    }

    /// A session to create, named after its folder unless `customName` says otherwise.
    static func create(workingDirectory: URL, type: SessionType, customName: String? = nil,
                       projectId: UUID? = nil) -> SessionSnapshot {
        SessionSnapshot(name: customName ?? workingDirectory.lastPathComponent,
                        workingDirectory: workingDirectory, type: type, projectId: projectId)
    }

    /// The session's folder (`full_path`).
    var workingDirectory: URL {
        URL(enginePath: fullPath.isEmpty ? path : fullPath, isDirectory: true)
    }

    var type: SessionType { sessionType == SessionType.shell.rawValue ? .shell : .agent }
}

/// The app's old copies of its projects and sessions, read by the cut-over and by the moves
/// to the engine. Only the tests that seed an old installation write them.
@MainActor
class SessionStore {
    static let shared = SessionStore()

    /// The defaults keys of the store (the cut-over reads them from the suite it is given).
    static let sessionsDefaultsKey = "savedSessions"
    static let projectsDefaultsKey = "savedProjects"

    private init() {}

    /// The projects the app kept in `defaults` before the engine kept them, in their order.
    static func legacyProjects(in defaults: UserDefaults) -> [LegacyProject] {
        guard let data = defaults.data(forKey: projectsDefaultsKey) else {
            return []
        }
        do {
            let projects = try JSONDecoder().decode([LegacyProject].self, from: data)
            return projects.sorted { ($0.sortOrder ?? Int.max) < ($1.sortOrder ?? Int.max) }
        } catch {
            Logger.koeSession.error("Error loading projects: \(error, privacy: .public)")
            return []
        }
    }

    /// The sessions the app kept in `defaults`, as stored.
    static func storedSessions(in defaults: UserDefaults) -> [LegacySessionConfig] {
        guard let data = defaults.data(forKey: sessionsDefaultsKey) else { return [] }
        return (try? JSONDecoder().decode([LegacySessionConfig].self, from: data)) ?? []
    }

    /// The sessions the app kept, in their saved order.
    func loadSessions() -> [LegacySessionConfig] {
        Self.storedSessions(in: .standard).sorted { ($0.sortOrder ?? Int.max) < ($1.sortOrder ?? Int.max) }
    }
}
