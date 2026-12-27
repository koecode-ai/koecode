// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Agent type, permission mode and response to a permission request

import Foundation

/// An agent's CLI, as the old app's saved sessions name it.
enum AgentProviderType: String, Codable, CaseIterable, Sendable {
    case claudeCode = "claude_code"
    case openCode = "open_code"

    var displayName: String {
        switch self {
        case .claudeCode: return "Claude Code"
        case .openCode: return "OpenCode"
        }
    }

    var icon: String {
        switch self {
        case .claudeCode: return "sparkles"
        case .openCode: return "cpu"
        }
    }
}

/// Claude Code's permission modes.
enum AgentPermissionMode: String, CaseIterable, Identifiable {
    case `default` = "default"
    case acceptEdits = "acceptEdits"
    case autoMode = "autoMode"
    case bypassPermissions = "bypassPermissions"

    var id: String { rawValue }

    var displayName: String {
        switch self {
        case .default: return L10n.permissionModeDefault
        case .acceptEdits: return L10n.permissionModeAcceptEdits
        case .autoMode: return L10n.permissionModeAuto
        case .bypassPermissions: return L10n.permissionModeBypass
        }
    }

    var descriptionText: String {
        switch self {
        case .default: return L10n.permissionModeDefaultDesc
        case .acceptEdits: return L10n.permissionModeAcceptEditsDesc
        case .autoMode: return L10n.permissionModeAutoDesc
        case .bypassPermissions: return L10n.permissionModeBypassDesc
        }
    }
}

/// The user's answer to a permission request.
enum AgentPermissionResponse: String, Codable, Sendable, Equatable {
    case allow
    case allowAlways
    case deny
}
