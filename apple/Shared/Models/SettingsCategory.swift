// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Settings categories shared between iOS and macOS.

import SwiftUI

public enum SettingsCategory: String, CaseIterable, Identifiable {
    case general
    /// Settings › Account: the KoeCode account and its Pro (`ProAccountSettingsView`).
    case account
    /// Settings › Notifications: when and how this device notifies about the agents.
    case notifications
    case conversation
    #if os(iOS)
    case recording
    #endif
    case engines
    /// Settings › Agents: the selected engine's agents and their settings.
    case agent
    case mcp
    case help

    public var id: String { rawValue }

    public static var groups: [[SettingsCategory]] {
        #if os(macOS)
        [[.general, .account, .conversation, .notifications], [.engines, .agent, .mcp], [.help]]
        #else
        [[.general, .account, .conversation, .notifications, .recording], [.engines, .agent, .mcp], [.help]]
        #endif
    }

    /// The page that explains this section: its «?» opens it.
    var guidePage: GuidePage {
        switch self {
        case .general: GuidePage(rawValue: "general")
        case .account: GuidePage(rawValue: "account")
        case .conversation: GuidePage(rawValue: "conversation")
        case .notifications: GuidePage(rawValue: "notifications")
        #if os(iOS)
        case .recording: GuidePage(rawValue: "recording")
        #endif
        case .engines: GuidePage(rawValue: "engines")
        case .agent: GuidePage(rawValue: "agents")
        case .mcp: .mcp
        case .help: GuidePage(rawValue: "help")
        }
    }

    public var displayName: String {
        switch self {
        case .general: return L10n.settingsGeneral
        case .account:
            #if os(macOS)
            return L10n.accountProTitle
            #else
            return L10n.proMobileTitle
            #endif
        case .notifications: return L10n.settingsNotifications
        case .conversation: return L10n.settingsConversation
        #if os(iOS)
        case .recording: return L10n.settingsRecording
        #endif
        case .engines: return L10n.settingsEngines
        case .agent: return L10n.agentsSettingsTitle
        case .mcp: return L10n.mcpServersTitle
        case .help: return L10n.settingsHelpAbout
        }
    }

    public var title: String { displayName }

    public var icon: String {
        switch self {
        case .general: return "gearshape"
        case .account:
            #if os(macOS)
            return "star"
            #else
            return "person.crop.circle"
            #endif
        case .notifications: return "bell.badge"
        case .conversation: return "bubble.left.and.bubble.right"
        #if os(iOS)
        case .recording: return "record.circle"
        #endif
        case .engines: return "server.rack"
        case .agent: return "sparkles"
        case .mcp: return "powerplug"
        case .help: return "questionmark.circle"
        }
    }
}
