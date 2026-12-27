// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Texts that choose between accessors of the generated L10n (Shared/Generated/L10n.swift, from ../assets/texts):
/// by a value, or by filling an argument with another text. Nothing here reads a table.
extension L10n {
    /// Claude Code's built-in subagent types get a readable name; custom
    /// agents (the project's or a plugin's) are already named by their author.
    nonisolated public static func subagentTypeLabel(_ type: String) -> String {
        switch type.lowercased() {
        case "", "unknown": return L10n.chatPeerSubagent
        case "general-purpose": return L10n.subagentTypeGeneralPurpose
        case "explore": return L10n.subagentTypeExplore
        case "plan": return L10n.subagentTypePlan
        case "statusline-setup": return L10n.subagentTypeStatuslineSetup
        case "claude-code-guide": return L10n.subagentTypeClaudeCodeGuide
        default: return type
        }
    }

    nonisolated public static func toolLineCount(_ count: Int) -> String {
        count == 1 ? L10n.toolOneLine : L10n.toolNLines(count: count)
    }

    nonisolated public static func toolFileCount(_ count: Int) -> String {
        count == 1 ? L10n.toolOneFile : L10n.toolNFiles(count: count)
    }

    nonisolated public static func toolResultCount(_ count: Int) -> String {
        count == 1 ? L10n.toolOneResult : L10n.toolNResults(count: count)
    }
}
