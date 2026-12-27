// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Project restarts after edits in the MCP tab.

import Foundation
import KoeWire
import os

private let logger = Logger.mcpServers

struct MCPRestartResult: Equatable {
    var restarted: [String] = []
    /// Busy sessions (a turn, a question, a permission…) left running.
    var skipped: [String] = []
    var failed: [String] = []
}

@MainActor
@Observable
final class MCPServersService {
    /// Projects saved since their sessions last started.
    private(set) var pendingRestartProjects: Set<UUID> = []
    @ObservationIgnored private let openPanels: MacOpenPanels
    @ObservationIgnored private let isSessionBusy: (UUID) -> Bool

    init(openPanels: MacOpenPanels,
         isSessionBusy: @escaping (UUID) -> Bool) {
        self.openPanels = openPanels
        self.isSessionBusy = isSessionBusy
    }

    func runningSessions(of projectId: UUID) -> [SessionSnapshot] {
        openPanels.sidebar.sessions.forProject(projectId).filter {
            $0.type == .agent && $0.agent.isClaudeCode && openPanels.sidebar.isRunning($0)
        }
    }

    /// Stop + reopen resuming the conversation, like `stop_session` +
    /// `open_session`; busy sessions are left alone and reported.
    func restartSessions(of projectId: UUID) async -> MCPRestartResult {
        var result = MCPRestartResult()
        for config in runningSessions(of: projectId) {
            if isSessionBusy(config.id) {
                result.skipped.append(config.name)
                continue
            }
            if let running = openPanels.runningSession(for: config), await openPanels.restartSession(running) {
                result.restarted.append(config.name)
            } else {
                result.failed.append(config.name)
            }
        }
        logger.info("Restarted \(result.restarted.count) sessions for MCP changes, skipped \(result.skipped.count)")
        if result.skipped.isEmpty && result.failed.isEmpty {
            pendingRestartProjects.remove(projectId)
        }
        return result
    }

    /// A project saved through `EngineMCPConfigSource`: its sessions need the restart banner.
    func markNeedsRestart(_ projectId: UUID) {
        pendingRestartProjects.insert(projectId)
    }

    func dismissRestart(for projectId: UUID) {
        pendingRestartProjects.remove(projectId)
    }
}
