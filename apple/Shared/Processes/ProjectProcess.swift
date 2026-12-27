// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Long-running commands of a project (dev servers, watchers…). The engine keeps their
// definitions and runs them.

import Foundation

struct ProjectProcess: Codable, Identifiable, Equatable, Hashable, Sendable {
    let id: UUID
    /// Unique within the project, compared case-insensitively.
    var name: String
    /// Shell command line, run through the user's login + interactive shell.
    var command: String
    /// Relative to the project root, or absolute; nil runs at the root.
    var folder: String?
    /// Where the process serves, if anywhere (e.g. http://localhost:4200).
    var url: String?
    var createdAt: Date

    init(id: UUID = UUID(), name: String, command: String, folder: String? = nil, url: String? = nil, createdAt: Date = Date()) {
        self.id = id
        self.name = name
        self.command = command
        self.folder = folder
        self.url = url
        self.createdAt = createdAt
    }
}

enum ProjectProcessState: Equatable, Hashable, Sendable {
    /// Never started since the app launched.
    case idle
    case running
    /// Asked to stop, still alive.
    case stopping
    /// Ended because the user or an agent stopped it.
    case stopped
    /// Ended by itself (or could not launch, code -1).
    case exited(Int32)

    var isAlive: Bool {
        self == .running || self == .stopping
    }

    var isFailure: Bool {
        if case .exited(let code) = self { return code != 0 }
        return false
    }

    /// Stable identifier of the state, as the engine names it.
    var wireName: String {
        switch self {
        case .idle: "idle"
        case .running: "running"
        case .stopping: "stopping"
        case .stopped: "stopped"
        case .exited(let code): code == 0 ? "exited" : "failed"
        }
    }

    var exitCode: Int32? {
        if case .exited(let code) = self { return code }
        return nil
    }
}

enum ProjectProcessError: Error, Equatable {
    case nameRequired
    case commandRequired
    case nameTaken(String)
    case noRoot
    case folderMissing(String)
    case launchFailed(String)
    /// An error of the engine with no case of its own here, in the app's language.
    case engine(message: String)

    var localizedMessage: String {
        switch self {
        case .nameRequired: L10n.processErrorNameRequired
        case .commandRequired: L10n.processErrorCommandRequired
        case .nameTaken(let name): L10n.processErrorNameTaken(name: name)
        case .noRoot: L10n.processErrorNoRoot
        case .folderMissing(let path): L10n.processErrorFolderMissing(path: path)
        case .launchFailed(let command): L10n.processErrorLaunch(command: command)
        case .engine(let message): message
        }
    }
}

/// A process with its live state: what the status bar, the sidebar and the
/// Processes tab render.
struct ProjectProcessSummary: Identifiable, Equatable, Sendable {
    let id: UUID
    let name: String
    let command: String
    let folder: String?
    let url: String?
    let state: ProjectProcessState

    init(id: UUID, name: String, command: String, folder: String?, url: String?, state: ProjectProcessState) {
        self.id = id
        self.name = name
        self.command = command
        self.folder = folder
        self.url = url
        self.state = state
    }

    init(_ process: ProjectProcess, state: ProjectProcessState) {
        self.init(id: process.id, name: process.name, command: process.command, folder: process.folder, url: process.url, state: state)
    }

    /// The editable part, for the editor sheet.
    var definition: ProjectProcess {
        ProjectProcess(id: id, name: name, command: command, folder: folder, url: url)
    }
}

extension Array where Element == ProjectProcessSummary {
    var runningCount: Int { filter { $0.state.isAlive }.count }
    var hasFailure: Bool { contains { $0.state.isFailure } }

    /// The project bar's order: those that failed first, then those running, then the rest, each in the
    /// project's own order. `shown` are the ones already on screen, which keep their place whatever their
    /// state becomes: starting one never moves the row under the finger. New ones go after them.
    func barOrder(after shown: [UUID]) -> [ProjectProcessSummary] {
        let kept = shown.compactMap { id in first { $0.id == id } }
        let new = filter { !shown.contains($0.id) }
        return kept + new.filter(\.state.isFailure) + new.filter(\.state.isAlive)
            + new.filter { !$0.state.isFailure && !$0.state.isAlive }
    }
}

/// The project's open plan as the status bar and the iPhone's project page show it: its
/// steps finished (done or skipped) of all of them.
struct ProjectPlanSummary: Equatable, Sendable {
    let number: Int
    let title: String
    let status: PlanStatus
    let done: Int
    let total: Int
}

