// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Processes of a project on iPhone/iPad: the
// shared list fed by the `sessions` message, actions sent to the Mac, and the
// output through the remote terminal (slot "process", session id = process).

import SwiftUI

struct RemoteProjectProcessesView: View {
    let project: ProjectSummary
    @Binding var selection: UUID?
    /// Nil on the iPhone sheet: always open, filling it.
    var isExpanded: Binding<Bool>? = nil
    var height: Binding<Double>? = nil

    @Environment(AppState.self) private var appState
    @Environment(HostConnection.self) private var host

    var body: some View {
        ProjectProcessesPanel(
            processes: project.processes,
            selection: $selection,
            actionError: Binding(get: { appState.processActionError }, set: { appState.processActionError = $0 }),
            actions: RemoteProjectProcessActions.make(projectId: project.id, host: host, appState: appState),
            isExpanded: isExpanded,
            height: height
        ) { process in
            ProcessRemoteTerminal(processId: process.id)
        }
    }
}

enum RemoteProjectProcessActions {
    /// Every action is a `process.*` call to the engine; the new state comes back through
    /// the project's processes. A process's URL opens as the engine's links do
    /// (`EngineLinkOpener`): one of the engine's computer in the app's preview, with no session.
    @MainActor
    static func make(projectId: UUID, host: HostConnection, appState: AppState) -> ProjectProcessActions {
        host.projectData.processActions(projectId: projectId) { raw in
            if let url = URL(string: raw) { EngineLinkOpener.open(url, engine: host, sessionId: nil, appState: appState) }
        }
    }
}

// MARK: - iPhone

/// Processes of a project full screen (iPhone): one row per process with its
/// state and quick start/stop; the rest of the actions in the row's menu and
/// on the output screen, pushed. The docked panel of the Mac and the iPad is too
/// dense for a phone.
struct ProjectProcessesScreen: View {
    let projectId: UUID

    @Environment(AppState.self) private var appState
    @Environment(HostConnection.self) private var host

    @State private var editing: ProjectProcess?
    @State private var deleting: ProjectProcessSummary?

    private var project: ProjectSummary? { appState.projects.first { $0.id == projectId } }
    private var processes: [ProjectProcessSummary] { project?.processes ?? [] }

    private var actions: ProjectProcessActions {
        RemoteProjectProcessActions.make(projectId: projectId, host: host, appState: appState)
    }

    var body: some View {
        AdaptiveScreen(L10n.projectTabProcesses) {
            List {
                if processes.isEmpty {
                    Text(L10n.processesEmpty)
                        .foregroundStyle(.secondary)
                } else {
                    ForEach(processes) { process in
                        NavigationLink(value: ProcessOutputRef(processId: process.id)) {
                            row(process)
                        }
                        .contextMenu {
                            ProcessMenuItems(process: process, actions: actions, onEdit: { editing = $0.definition }, onDelete: { deleting = $0 })
                        }
                    }
                }
            }
            .navigationDestination(for: ProcessOutputRef.self) { ref in
                ProcessOutputScreen(
                    projectId: projectId,
                    processId: ref.processId,
                    actions: actions,
                    onEdit: { editing = $0.definition },
                    onDelete: { deleting = $0 }
                )
            }
            .toolbar {
                ToolbarItem(placement: .primaryAction) {
                    Button {
                        editing = ProjectProcess(name: "", command: "")
                    } label: {
                        Image(systemName: "plus")
                    }
                    .disabled(!actions.isEnabled)
                    .accessibilityLabel(L10n.processAdd)
                }
            }
            .sheet(item: $editing) { process in
                ProjectProcessEditorSheet(
                    process: process,
                    isNew: !processes.contains { $0.id == process.id },
                    save: { edited in
                        ProjectProcessesPanel<EmptyView>.validate(edited, among: processes) ?? actions.save(edited)
                    }
                )
            }
            .confirmationDialog(
                deleting.map { L10n.processDeleteConfirm(name: $0.name) } ?? "",
                isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                titleVisibility: .visible
            ) {
                Button(L10n.delete, role: .destructive) {
                    if let process = deleting { actions.remove(process.id) }
                }
                Button(L10n.cancel, role: .cancel) {}
            }
            .alert(L10n.planActionFailed, isPresented: Binding(
                get: { appState.processActionError != nil },
                set: { if !$0 { appState.processActionError = nil } }
            )) {
                Button(L10n.close) {}
            } message: {
                Text(appState.processActionError ?? "")
            }
        }
    }

    private func row(_ process: ProjectProcessSummary) -> some View {
        HStack(spacing: 12) {
            Circle()
                .fill(ProjectProcessStateStyle.color(process.state))
                .frame(width: 10, height: 10)
            VStack(alignment: .leading, spacing: 2) {
                Text(process.name)
                    .font(.body.weight(.medium))
                Text(L10n.processState(process.state))
                    .font(.caption)
                    .foregroundStyle(process.state.isFailure ? Color.red : Color.secondary)
                Text(process.command)
                    .font(.caption2.monospaced())
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
            }
            Spacer(minLength: 8)
            Button {
                process.state.isAlive ? actions.stop(process.id) : actions.start(process.id)
            } label: {
                Image(systemName: process.state.isAlive ? "stop.fill" : "play.fill")
                    .frame(width: 44, height: 44)
            }
            .buttonStyle(.borderless)
            .disabled(process.state == .stopping || !actions.isEnabled)
            .accessibilityLabel(process.state.isAlive ? L10n.processStop : L10n.processStart)
        }
    }
}

/// A process's output screen, by value, for the navigation stack: its own type, so no other
/// screen's UUID lands on it.
private struct ProcessOutputRef: Hashable {
    let processId: UUID
}

/// Actions of a process for its menus: the row's context menu and the output screen.
private struct ProcessMenuItems: View {
    let process: ProjectProcessSummary
    let actions: ProjectProcessActions
    let onEdit: (ProjectProcessSummary) -> Void
    let onDelete: (ProjectProcessSummary) -> Void

    var body: some View {
        Group {
            if process.state.isAlive {
                Button { actions.stop(process.id) } label: { Label(L10n.processStop, systemImage: "stop.fill") }
                    .disabled(process.state == .stopping)
                Button { actions.restart(process.id) } label: { Label(L10n.processRestart, systemImage: "arrow.clockwise") }
                    .disabled(process.state == .stopping)
            } else {
                Button { actions.start(process.id) } label: { Label(L10n.processStart, systemImage: "play.fill") }
            }
        }
        .disabled(!actions.isEnabled)
        if let url = process.url {
            Button { actions.openURL(url) } label: { Label(L10n.processOpenUrl, systemImage: "safari") }
        }
        Divider()
        Button { onEdit(process) } label: { Label(L10n.processEdit, systemImage: "pencil") }
            .disabled(!actions.isEnabled)
        Button(role: .destructive) { onDelete(process) } label: { Label(L10n.delete, systemImage: "trash") }
            .disabled(!actions.isEnabled)
    }
}

/// Live output of one process, with its actions in the navigation bar.
private struct ProcessOutputScreen: View {
    let projectId: UUID
    let processId: UUID
    let actions: ProjectProcessActions
    let onEdit: (ProjectProcessSummary) -> Void
    let onDelete: (ProjectProcessSummary) -> Void

    @Environment(AppState.self) private var appState

    private var process: ProjectProcessSummary? {
        appState.projects.first { $0.id == projectId }?.processes.first { $0.id == processId }
    }

    var body: some View {
        Group {
            if let process {
                if process.state == .idle {
                    Button {
                        actions.start(process.id)
                    } label: {
                        Label(L10n.processStart, systemImage: "play.fill")
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(!actions.isEnabled)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ProcessRemoteTerminal(processId: process.id)
                        .id(process.id)
                        .padding(.leading, 6)
                        .background(Color(red: 0.102, green: 0.102, blue: 0.118))
                }
            }
        }
        .navigationTitle(process?.name ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let process {
                ToolbarItem(placement: .primaryAction) {
                    Menu {
                        ProcessMenuItems(process: process, actions: actions, onEdit: onEdit, onDelete: onDelete)
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                }
            }
        }
    }
}
