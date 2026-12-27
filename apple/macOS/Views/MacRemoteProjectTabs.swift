// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The tabs of a remote engine's session in the Mac's window: Files, Git, Tasks, Plan and Context read and write the engine of
// the session's project, through its connection's registries and `EngineProjectData`, the
// iPad's way. The Web tab shows the page the session's agent opened, through its engine
// (`MacWebPage` with its tunnel), and the Shell tab a shell of its engine's computer. The MCP
// servers editor works only on this Mac and is not shown, and no view offers to open or reveal
// one of the project's paths here (`ProjectPathActions`).

import SwiftUI

extension EnvironmentValues {
    /// The project data of a remote engine's project: the Mac's project views read it instead
    /// of the local engine's (`MacOSServices.projectData`). Nil for the local engine.
    @Entry var engineProjectData: EngineProjectData? = nil
}

/// One tab of a remote session, over its engine's connection.
@MainActor
struct MacRemoteTabBody: View {
    let tab: SessionTab
    let session: SessionSnapshot
    let project: ProjectSummary?
    let connection: HostConnection
    let agent: AnyView
    let shell: AnyView
    /// The page the agent opened for the session, if any (the tab is hidden without one).
    let webPage: MacWebPage?
    /// Opens a link clicked in the tab, where `MacRemoteLink` sends it.
    let openLink: @MainActor (MacRemoteLink) -> Void
    @Binding var contextDraft: ProjectContextDraft
    @Binding var knowledgeState: KnowledgeBrowserState
    @Binding var globalKnowledgeState: KnowledgeBrowserState

    var body: some View {
        content
            .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
            .environment(\.engineProjectData, connection.projectData)
            .environment(\.projectPathsAreLocal, false)
            // A link in the chat, a file preview or a plan document is the engine's: the
            // terminal's rule (its computer's pages in the Web tab, through the tunnel), never
            // one of this Mac's files, apps or servers.
            .environment(\.openURL, MacRemoteTerminalLimits.openURLAction(open: openLink))
    }

    @ViewBuilder
    private var content: some View {
        switch tab {
        case .agent:
            agent
        case .files:
            if let directory = workingDirectory {
                FileExplorerView(
                    sessionId: session.id,
                    workingDirectory: directory,
                    dataSource: connection.fileExplorers.dataSource(for: session.id)
                )
                .id(session.id)
            } else {
                unavailable(L10n.filesUnavailable, systemImage: "folder.badge.questionmark")
            }
        case .git:
            if let directory = workingDirectory {
                GitDiffSplitView(
                    repositoryPath: directory,
                    dataSource: connection.gitDiffs.dataSource(for: session.id),
                    sessionCwd: directory,
                    sessionId: session.id
                )
                .id(session.id)
            } else {
                unavailable(L10n.filesUnavailable, systemImage: "arrow.triangle.branch")
            }
        case .tasks:
            if let project {
                tasksBoard(project.id)
            }
        case .plan:
            if let project {
                PlanSectionView(projectId: project.id)
                    .id(project.id)
            }
        case .context:
            if let project {
                contextTab(project)
            }
        case .knowledge:
            GlobalKnowledgeTabView(state: $globalKnowledgeState)
        case .web:
            if let webPage {
                MacWebPreviewView(page: webPage)
            }
        case .shell:
            shell
        case .mcp, .sessions:
            // Hidden for a remote session (`ProjectPathActions.remoteUnavailableTabs`).
            EmptyView()
        }
    }

    /// The session's folder on its engine: a path there, used only to name what to ask for.
    private var workingDirectory: URL? {
        session.fullPath.isEmpty ? nil : URL(enginePath: session.fullPath, isDirectory: true)
    }

    private func tasksBoard(_ projectId: UUID) -> some View {
        let data = connection.projectData
        let scope = TaskScope.project(projectId)
        let source = data.tasks(for: projectId)
        return VStack(spacing: 0) {
            EngineDataStatusBanner(status: source.status, writeError: source.lastWriteError)
            TaskBoardView(
                store: data.taskStore(for: scope),
                scope: .all,
                areas: data.taskAreas(in: scope, sessionAreas: []),
                defaultArea: nil
            )
            .padding(10)
        }
        .id(projectId)
    }

    /// The project's name and its folder on its engine, as text only, over its context and
    /// knowledge base, both on that engine.
    private func contextTab(_ project: ProjectSummary) -> some View {
        VStack(alignment: .leading, spacing: 16) {
            ProjectScreenHeader(tab: .context)
            HStack(spacing: 12) {
                ProjectIconView(project: project, size: 26)
                VStack(alignment: .leading, spacing: 2) {
                    Text(project.name)
                        .font(.headline)
                    ProjectRootFolderRow(path: project.rootDirectory, singleLine: true) { EmptyView() }
                }
                Spacer()
            }
            Divider()
            MacKnowledgeBrowser(
                scope: .project(project.id),
                state: $knowledgeState,
                pinned: KnowledgePinnedItem(
                    row: ProjectContextKnowledgeRow(context: project.context, isEditing: contextDraft.isEditing),
                    detail: ProjectContextPane(
                        draft: $contextDraft,
                        context: project.context,
                        change: project.contextChange,
                        canSave: connection.isConnected,
                        save: { connection.setProjectContext($0, for: project.id) }
                    )
                ),
                footnote: L10n.knowledgeGlobalFootnote
            )
        }
        .pageColumn()
        .padding(.vertical, 20)
        .id(project.id)
    }

    private func unavailable(_ text: String, systemImage: String) -> some View {
        ContentUnavailableView(text, systemImage: systemImage)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}
