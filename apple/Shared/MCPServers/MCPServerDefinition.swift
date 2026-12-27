// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// An MCP server as Claude Code stores it: the keys the
// editor knows plus every other key kept untouched, and the scopes it can
// come from.

import Foundation
import KoeWire

/// A JSON value that keeps what the editor does not understand, so a write
/// never drops keys Claude Code added (oauth, timeout, headersHelper…).
nonisolated enum JSONValue: Hashable, Sendable {
    case null
    case bool(Bool)
    case int(Int)
    case double(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

}

nonisolated enum MCPTransport: String, CaseIterable, Sendable {
    case stdio, http, sse
}

/// A key/value row of `env` or `headers`, in an array so the editor keeps the
/// user's order while typing.
nonisolated struct MCPKeyValue: Hashable, Sendable, Identifiable {
    var id = UUID()
    var key: String
    var value: String

    static func == (lhs: MCPKeyValue, rhs: MCPKeyValue) -> Bool {
        lhs.key == rhs.key && lhs.value == rhs.value
    }

    func hash(into hasher: inout Hasher) {
        hasher.combine(key)
        hasher.combine(value)
    }
}

nonisolated struct MCPServerDefinition: Hashable, Sendable {
    var transport: MCPTransport = .stdio
    var command = ""
    var args: [String] = []
    var env: [MCPKeyValue] = []
    var url = ""
    var headers: [MCPKeyValue] = []
    /// Keys the editor does not edit, written back as they were.
    var extra: [String: JSONValue] = [:]

    init(transport: MCPTransport = .stdio, command: String = "", args: [String] = [], env: [MCPKeyValue] = [],
         url: String = "", headers: [MCPKeyValue] = [], extra: [String: JSONValue] = [:]) {
        self.transport = transport
        self.command = command
        self.args = args
        self.env = env
        self.url = url
        self.headers = headers
        self.extra = extra
    }

    /// What the row shows: the command line or the URL, never env or header values.
    var summary: String {
        switch transport {
        case .stdio: return ([command] + args).joined(separator: " ")
        case .http, .sse: return url
        }
    }

    /// Env values written literally, not as `${VAR}`: they would go into git
    /// with a project-scope (`.mcp.json`) server.
    var literalSecretKeys: [String] {
        (env + headers).filter { !$0.value.isEmpty && !$0.value.contains("${") }.map(\.key)
    }
}

nonisolated enum MCPScope: String, Sendable {
    /// The project's own, which the engine keeps for that project alone.
    case engine
    case user, local, project, builtIn
}

/// Whether a `.mcp.json` server may start in a folder: Claude Code asks once
/// and stores the answer in that folder's settings.
nonisolated enum MCPProjectApproval: Sendable {
    case approved, pending, rejected
}

/// A server as a folder gets it once scopes are resolved.
nonisolated struct MCPEffectiveServer: Identifiable, Hashable, Sendable {
    var id: String { name }
    let name: String
    /// The scope that wins: the project's own over local over approved project over user.
    let scope: MCPScope
    let definition: MCPServerDefinition
    /// In `disabledMcpServers` of the folder.
    let isDisabled: Bool
    /// For a server defined in a `.mcp.json`.
    let approval: MCPProjectApproval?
    let userDefinition: MCPServerDefinition?
    let projectDefinition: MCPServerDefinition?
    /// The `.mcp.json` that defines the project-scope server.
    let projectFile: URL?
    /// Keys of `env` and `headers` whose value is empty: the user has not given it yet.
    var missingValues: [String] = []
    /// The agents whose sessions do not get it although it is on (Codex takes no SSE server).
    var agentsSkipping: [AgentProvider] = []
    /// One of the project's own servers with a copy left in Claude Code's local configuration of a
    /// folder: «Guardar en el proyecto» saved it but could not remove the copy (`local_copy`).
    var hasLocalCopy = false
    var disabledByUser = false

    /// The name KoeCode's own server goes by (`koecode mcp`, from the engine).
    static let builtInName = "koecode"

    var isEnabled: Bool {
        !disabledByUser && !isDisabled && (scope != .project || approval == .approved)
    }

    /// In Claude Code's local configuration of a folder, with its values in `~/.claude.json`: a local
    /// server, or one of the project's own whose copy is still there. «Guardar en el proyecto» takes it
    /// out (`mcp_config.save_to_project`).
    var isInClaudeCodeConfig: Bool {
        scope == .local || (scope == .engine && hasLocalCopy)
    }

    /// A local server with a user or project server of the same name under it.
    var isOverride: Bool {
        scope == .local && (userDefinition != nil || projectDefinition != nil)
    }
}

/// Name Claude Code gives a server or tool in permission rules and tool
/// names (`mcp__<server>__<tool>`).
nonisolated enum MCPPermissionRule {
    static func normalized(_ name: String) -> String {
        String(name.unicodeScalars.map { scalar -> Character in
            let allowed = CharacterSet.alphanumerics.contains(scalar) && scalar.isASCII
            return allowed || scalar == "_" || scalar == "-" ? Character(scalar) : "_"
        })
    }

    static func server(_ server: String) -> String {
        "mcp__\(normalized(server))"
    }

    static func tool(_ tool: String, of server: String) -> String {
        "mcp__\(normalized(server))__\(normalized(tool))"
    }
}

/// A project's servers in the MCP tab's groups, from the narrowest scope to the widest. The first group holds the project's own servers and, after
/// them, Claude Code's local ones of the project's folders. A local server that replaces a global or a repository
/// one keeps the replaced one visible in its own group, dimmed, so each group says everything it
/// holds.
nonisolated struct MCPServerGroups: Equatable, Sendable {
    var own: [MCPEffectiveServer] = []
    var project: [MCPEffectiveServer] = []
    var user: [MCPEffectiveServer] = []
    /// Names of the repository's servers a local one replaces in this project.
    var customizedProject: [String] = []
    /// Names of the global servers a local one replaces in this project.
    var customizedUser: [String] = []

    init(_ servers: [MCPEffectiveServer]) {
        var local: [MCPEffectiveServer] = []
        for server in servers {
            switch server.scope {
            case .engine: own.append(server)
            case .local:
                local.append(server)
                if server.userDefinition != nil {
                    customizedUser.append(server.name)
                } else if server.projectDefinition != nil {
                    customizedProject.append(server.name)
                }
            case .project: project.append(server)
            case .user: user.append(server)
            // KoeCode's own server is a fixed row of its own group, not a configured one.
            case .builtIn: break
            }
        }
        own += local
    }
}
