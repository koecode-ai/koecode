// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A project's MCP configuration as the project's MCP tab draws it, on the Mac and the iPad: each session folder's view of it, the tab's state and the errors of a
// change. The engine reads and writes it (`EngineMCPConfigSource`).

import Foundation

nonisolated enum MCPConfigError: Error, Equatable {
    case nameTaken(String)
}

/// One folder of the project as the tab needs it: where it is and the tools denied there. Which
/// servers it gets is the engine's to decide (`mcp_config.get`), never the app's.
nonisolated struct MCPFolderConfig: Sendable {
    let folder: URL
    /// The `projects` key of `~/.claude.json` for this folder: the git root
    /// when there is one, otherwise the folder, symlinks resolved.
    let configKey: String
    /// `permissions.deny` of `<folder>/.claude/settings.local.json`, the file KoeCode writes.
    var localDenyRules: Set<String> = []
    /// Deny rules from the other settings files, which KoeCode only reads.
    var otherDenyRules: Set<String> = []

    func isDenied(_ rule: String) -> Bool {
        localDenyRules.contains(rule) || otherDenyRules.contains(rule)
    }
}

/// Where the project's servers apply, as the tab says it: the root folder by its name, which
/// takes in its subfolders, and by name only the session folders outside it. From the paths as
/// the engine sends them, with either separator (an engine on Windows).
nonisolated struct MCPProjectScope: Equatable, Sendable {
    let rootName: String
    /// The names of the session folders that are not the root nor inside it.
    let outside: [String]

    /// `folders` is the engine's list, the root first.
    init(folders: [String]) {
        let paths = folders.map { $0.split(whereSeparator: { $0 == "/" || $0 == "\\" }).map(String.init) }
        let root = paths.first ?? []
        rootName = root.last ?? ""
        outside = paths.dropFirst().filter { !$0.starts(with: root) }.compactMap(\.last)
    }
}

/// What the project's MCP tab shows.
struct ProjectMCPState {
    let root: MCPFolderConfig
    /// Every session folder of the project, the root first.
    let folders: [MCPFolderConfig]
    /// The same folders, as the tab names them.
    let scope: MCPProjectScope
    let servers: [MCPEffectiveServer]
    /// Server name → names of the session folders where it resolves
    /// differently from the root (changed outside KoeCode).
    let differingFolders: [String: [String]]
}
