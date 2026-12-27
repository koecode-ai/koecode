// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Strings of the project's MCP tab and the Mac's MCP servers editor.

import Foundation
import KoeWire

extension L10n {
    /// The line of a server some agents do not get: why, when it is its transport (Codex takes
    /// no SSE server), else only who.
    static func mcpAgentsSkipping(_ agents: [AgentProvider], transport: MCPTransport) -> String {
        let names = ListFormatter.localizedString(byJoining: agents.map(mcpAgentName))
        return transport == .sse ? L10n.mcpAgentsSkippingSse(agents: names) : L10n.mcpAgentsSkipping(agents: names)
    }

    /// An agent as the MCP tab names it: the native agents by their product name, never translated.
    static func mcpAgentName(_ agent: AgentProvider) -> String {
        agent.nativeName ?? (agent == .acp ? mcpAgentAcp : agent.rawValue)
    }

    /// Where the project's servers apply: the root folder by its name, with its subfolders, and
    /// the session folders outside it, if any.
    static func mcpProjectScope(_ scope: MCPProjectScope) -> String {
        guard !scope.outside.isEmpty else { return L10n.mcpProjectScope(project: scope.rootName) }
        return L10n.mcpProjectScopeOutside(
            project: scope.rootName, folders: ListFormatter.localizedString(byJoining: scope.outside))
    }

    static func mcpScope(_ scope: MCPScope) -> String {
        switch scope {
        case .engine: mcpSectionEngine
        case .user: mcpScopeUser
        case .project: mcpScopeProject
        case .local: mcpScopeLocal
        case .builtIn: mcpScopeBuiltIn
        }
    }

    static func mcpTransport(_ transport: MCPTransport) -> String {
        switch transport {
        case .stdio: mcpTypeStdio
        case .http: mcpTypeHttp
        case .sse: mcpTypeSse
        }
    }
}

extension Error {
    /// Message for the editor's error line. A CLI message is shown to the
    /// user on their own Mac but never logged.
    var mcpMessage: String {
        guard let error = self as? MCPConfigError else { return localizedDescription }
        switch error {
        case .nameTaken(let name): return L10n.mcpErrorNameTaken(name: name)
        }
    }
}
