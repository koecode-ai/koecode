// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Observation

/// Resources kept alive across panel switches. The host owns the session and its chat.
@MainActor
@Observable
final class MacPanelResources: Identifiable {
    let agent: MacTerminal
    var id: UUID { agent.id }
    let workingDirectory: URL
    let isOrchestrator: Bool
    @ObservationIgnored private var shell: MacTerminal?

    init(info: SessionSnapshot, agent: MacTerminal) {
        self.agent = agent
        workingDirectory = info.workingDirectory
        isOrchestrator = info.isOrchestrator
    }

    func getOrCreateShell() -> MacTerminal {
        if let shell { return shell }
        let terminal = MacTerminal(terminals: agent.terminals, id: id, slot: .shell)
        terminal.attach()
        shell = terminal
        return terminal
    }

    func closeShell() {
        shell?.close()
        shell = nil
    }

    func detach() {
        shell?.stop()
        shell = nil
        agent.stop()
    }

    // MARK: Git badge and branch menu

    var repos: [WorkspaceRepo] = []

    var repoStatuses: [URL: GitStatusSummary] = [:]

    @ObservationIgnored
    var gitSource: GitDiffDataSource?

    var isGitRepository: Bool { !repos.isEmpty }

    var gitChangesCount: Int {
        repoStatuses.values.reduce(0) { $0 + $1.filesChanged }
    }

    func checkGitStatus() async {
        guard let gitSource else { return }
        let detected = await gitSource.repositories(workingDirectory: workingDirectory)

        if repos != detected { repos = detected }

        if detected.isEmpty {
            if !repoStatuses.isEmpty { repoStatuses = [:] }
        } else {
            await refreshRepoStatuses()
        }
    }

    @ObservationIgnored private lazy var gitRefreshDebouncer = TrailingDebouncer(delay: .milliseconds(500)) { [weak self] in
        await self?.refreshGitChangesCount()
    }

    @MainActor
    func scheduleGitChangesRefresh() {
        gitRefreshDebouncer.call()
    }

    @MainActor
    func refreshGitChangesCount() async {
        guard !repos.isEmpty else {
            await checkGitStatus()
            return
        }
        await refreshRepoStatuses()
    }

    @MainActor
    private func refreshRepoStatuses() async {
        guard let gitSource else { return }
        var statuses: [URL: GitStatusSummary] = [:]
        await withTaskGroup(of: (URL, GitStatusSummary?).self) { group in
            for repo in repos.map(\.root) {
                group.addTask { @MainActor in
                    async let branch = gitSource.currentBranch(repo: repo)
                    async let changes = gitSource.loadAllChanges(repo: repo)
                    let summary = try? await GitStatusSummary(branch: branch, changes: changes)
                    return (repo, summary)
                }
            }
            // One that could not be read keeps what it had.
            for await (root, summary) in group { statuses[root] = summary ?? repoStatuses[root] }
        }
        if statuses != repoStatuses { repoStatuses = statuses }
    }
}
