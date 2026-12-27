// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The project's MCP tab: the servers its sessions get, grouped by scope from
// the narrowest to the widest (the project's own, the repository's, the global ones, the built-in
// one), each with its on/off for the project. On the Mac it also edits: local overrides, tools with
// allow/deny, and the restart banner. The iPad shows the same groups and marks and only switches
// servers, the one write the engine lets a device do (`MCPTabMode.switches`), with the values
// masked as the engine sends them to a device. What each group and switch means is in the guide's page,
// behind the header's «?»; the first two groups also say it behind their «i», and on the iPad a tip
// (`MCPTips.swift`) says once at the top that servers are edited on the computer. It reads and
// writes through the engine's `EngineMCPConfigSource`.

import KoeWire
import SwiftUI
import TipKit

/// What the project's MCP tab lets the user do: the Mac edits everything; the iPad sees the
/// servers and turns them on or off, and nothing else.
nonisolated enum MCPTabMode: Sendable {
    /// Adding, editing and removing servers, their tools and the restart of the sessions.
    case editor
    /// The groups, their marks and each server's switch: no editor, no other action.
    case switches

    /// This app's: only the Mac edits.
    static var platform: MCPTabMode {
        #if os(macOS)
        .editor
        #else
        .switches
        #endif
    }

    var edits: Bool { self == .editor }

    /// Whether a server's row says «Falta un valor» as a button that opens the editor on it.
    func opensEditor(on server: MCPEffectiveServer) -> Bool {
        #if os(macOS)
        edits && MCPEditorRequest.editing(server) != nil
        #else
        false
        #endif
    }
}

struct ProjectMCPView: View {
    let project: ProjectSummary
    var mode: MCPTabMode = .platform
    #if os(macOS)
    /// Opens the global servers' editor, in Settings › Agents.
    var onEditUserServers: () -> Void = {}

    @Environment(MacOSServices.self) private var services
    @State private var editor: MCPEditorRequest?
    @State private var expandedTools: Set<String> = []
    @State private var confirmingRemoval: MCPEffectiveServer?
    @State private var restartSkipped: [String] = []
    @State private var isRestarting = false

    private var service: MCPServersService { services.mcpServers }
    private var engine: EngineMCPConfigSource { services.projectData.mcpConfig(for: project.id) }
    #else
    @Environment(EngineProjectData.self) private var projectData
    private var engine: EngineMCPConfigSource { projectData.mcpConfig(for: project.id) }
    #endif
    @State private var error: String?
    @State private var hasLoaded = false
    /// The iPad's tip: servers are edited on the computer. The Mac, which edits, has none.
    #if os(iOS)
    @State private var editOnComputerTip = MCPEditOnComputerTip()
    #endif
    private var state: ProjectMCPState? { engine.state }
    private var isWorking: Bool { engine.isWorking }
    /// The id of the error's line, which the tab scrolls to: a switch far down the list fails out
    /// of sight otherwise.
    private static let errorLine = "mcp-error"

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    header
                    EngineDataStatusBanner(status: engine.status)
                        .clipShape(RoundedRectangle(cornerRadius: 6))
                    #if os(iOS)
                    if state != nil {
                        TipView(editOnComputerTip)
                    }
                    #endif
                    if let state, state.folders.count > 1 {
                        Text(L10n.mcpProjectScope(state.scope))
                            .font(.callout)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    #if os(macOS)
                    if mode.edits {
                        restartBanner
                    }
                    #endif
                    if let error {
                        Label(error, systemImage: "exclamationmark.triangle.fill")
                            .foregroundStyle(.red)
                            .font(.callout)
                            .fixedSize(horizontal: false, vertical: true)
                            .id(Self.errorLine)
                    }
                    serverList
                }
                .padding(.horizontal, 24)
                .padding(.vertical, 20)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .onChange(of: error) { _, shown in
                guard shown != nil else { return }
                withAnimation { proxy.scrollTo(Self.errorLine, anchor: .top) }
            }
        }
        .task(id: project.id) { await load() }
        #if os(macOS)
        .sheet(item: $editor) { request in
            MCPServerEditorSheet(request: request, save: { name, definition in
                try await save(request, name: name, definition: definition)
            }, parse: engine.parse)
        }
        .confirmationDialog(confirmationTitle, isPresented: Binding(
            get: { confirmingRemoval != nil },
            set: { if !$0 { confirmingRemoval = nil } }
        )) {
            if let server = confirmingRemoval {
                Button(server.isOverride ? L10n.mcpRevertToGlobal : L10n.mcpRemove, role: .destructive) {
                    run { try await $0.remove(server) }
                }
            }
            Button(L10n.cancel, role: .cancel) {}
        }
        #endif
    }

    // MARK: - Header

    private var header: some View {
        ProjectScreenHeader(symbol: SessionTab.mcp.icon, title: L10n.mcpServersTitle,
                            subtitle: L10n.mcpProjectSubtitle, guidePage: .mcp) {
            if isWorking {
                ProgressView().controlSize(.small)
            }
            #if os(macOS)
            if mode.edits, state != nil {
                Button {
                    editor = MCPEditorRequest(destination: .engine)
                } label: {
                    Label(L10n.mcpAddServer, systemImage: "plus")
                }
                .buttonStyle(.borderedProminent)
                .help(L10n.mcpAddEngine)
                .disabled(isWorking)
            }
            #endif
        }
    }

    /// What the «i» of the project's own group says: how the sessions get the servers and, on the
    /// iPad, where they are edited. The iPad's tip says that once; this stays.
    private var ownGroupInfo: String {
        mode.edits ? L10n.mcpProjectFooter : L10n.mcpProjectFooter + "\n\n" + L10n.mcpEditElsewhere
    }

    #if os(macOS)
    @ViewBuilder
    private var restartBanner: some View {
        let running = service.runningSessions(of: project.id)
        if service.pendingRestartProjects.contains(project.id), !running.isEmpty || !restartSkipped.isEmpty {
            MCPRestartBanner(
                sessionNames: running.map(\.name),
                skipped: restartSkipped,
                isRestarting: isRestarting,
                restart: restart,
                dismiss: {
                    restartSkipped = []
                    service.dismissRestart(for: project.id)
                }
            )
        }
    }
    #endif

    // MARK: - Servers

    /// One group per scope, the narrowest first. Each «add» creates the server in its own
    /// group, so there is no scope to pick; the project's own are added with the header's
    /// button, and the global ones are edited in Settings.
    @ViewBuilder
    private var serverList: some View {
        if let state {
            let groups = MCPServerGroups(state.servers)
            section(L10n.mcpSectionEngine, info: ownGroupInfo) {
                EmptyView()
            } rows: {
                rows(groups.own, customized: [], state: state)
            }
            section(L10n.mcpSectionRepository, info: L10n.mcpSectionRepositoryInfo) {
                #if os(macOS)
                if mode.edits {
                    addButton(.project, help: L10n.mcpAddProject)
                }
                #endif
            } rows: {
                rows(groups.project, customized: groups.customizedProject, state: state)
            }
            section(L10n.mcpSectionUserAllProjects) {
                #if os(macOS)
                if mode.edits {
                    Button(L10n.mcpEditUserServers, action: onEditUserServers)
                        .buttonStyle(.borderless)
                        .controlSize(.small)
                }
                #endif
            } rows: {
                rows(groups.user, customized: groups.customizedUser, state: state)
            }
        } else if !hasLoaded {
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(L10n.mcpLoading).foregroundStyle(.secondary)
            }
        }
        section(L10n.mcpSectionBuiltIn) {
            EmptyView()
        } rows: {
            MCPBuiltInServerRow(showsBadge: false)
                .padding(12)
        }
    }

    private func section<Trailing: View, Rows: View>(
        _ title: String,
        info: String? = nil,
        @ViewBuilder trailing: () -> Trailing,
        @ViewBuilder rows: () -> Rows
    ) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                Text(title)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.secondary)
                if let info {
                    MCPInfoButton(text: info)
                        .font(.subheadline)
                }
                Spacer()
                trailing()
            }
            VStack(spacing: 0) {
                rows()
            }
            .background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(0.04)))
            .clipShape(RoundedRectangle(cornerRadius: 10))
        }
        .padding(.top, 4)
    }

    #if os(macOS)
    private func addButton(_ destination: MCPEditorRequest.Destination, help: String) -> some View {
        Button {
            editor = MCPEditorRequest(destination: destination)
        } label: {
            Label(L10n.mcpAddServer, systemImage: "plus")
        }
        .buttonStyle(.borderless)
        .controlSize(.small)
        .help(help)
        .disabled(isWorking)
    }
    #endif

    /// The group's servers, then the ones a local copy replaces here, dimmed.
    @ViewBuilder
    private func rows(_ servers: [MCPEffectiveServer], customized: [String], state: ProjectMCPState) -> some View {
        if servers.isEmpty && customized.isEmpty {
            Text(L10n.mcpSectionEmpty)
                .font(.callout)
                .foregroundStyle(.secondary)
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        ForEach(Array(servers.enumerated()), id: \.element.id) { index, server in
            if index > 0 {
                Divider().padding(.leading, 42)
            }
            serverRow(server, state: state)
                .padding(12)
        }
        ForEach(Array(customized.enumerated()), id: \.element) { index, name in
            if index > 0 || !servers.isEmpty {
                Divider().padding(.leading, 42)
            }
            customizedRow(name)
                .padding(12)
        }
    }

    /// A global or repository server a local copy replaces in this project: its settings
    /// are the copy's, in the first group.
    private func customizedRow(_ name: String) -> some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "arrow.uturn.up")
                .foregroundStyle(.secondary)
                .frame(width: 20)
            VStack(alignment: .leading, spacing: 2) {
                Text(name)
                    .fontWeight(.medium)
                Text(L10n.mcpCustomizedHere)
                    .font(.caption)
            }
            .foregroundStyle(.secondary)
            Spacer()
        }
        .opacity(0.7)
    }

    private func serverRow(_ server: MCPEffectiveServer, state: ProjectMCPState) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 10) {
                MCPTransportIcon(transport: server.definition.transport)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(server.name)
                            .fontWeight(.medium)
                            .foregroundStyle(server.isEnabled ? Color.primary : Color.secondary)
                        if let folders = state.differingFolders[server.name] {
                            Image(systemName: "exclamationmark.triangle")
                                .font(.caption)
                                .foregroundStyle(.orange)
                                .help(L10n.mcpDiffersIn(folders: folders.joined(separator: ", ")))
                        }
                    }
                    Text(server.definition.summary)
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    if server.isInClaudeCodeConfig {
                        Text(L10n.mcpLocalInClaudeConfig)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    if let note = note(for: server) {
                        Text(note)
                            .font(.caption)
                            .foregroundStyle(server.approval == .pending ? Color.orange : Color.secondary)
                    }
                    if !server.missingValues.isEmpty {
                        missingValue(server)
                    }
                    if server.disabledByUser {
                        Text(L10n.mcpGlobalOff).foregroundStyle(.secondary)
                    }
                    if !server.agentsSkipping.isEmpty {
                        Text(L10n.mcpAgentsSkipping(server.agentsSkipping, transport: server.definition.transport))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                Spacer(minLength: 8)
                Toggle("", isOn: Binding(
                    get: { server.isEnabled },
                    set: { enabled in
                        run { try await $0.setEnabled(server, enabled: enabled) }
                    }
                ))
                .disabled(server.disabledByUser)
                .toggleStyle(.switch)
                .controlSize(.small)
                .labelsHidden()
                .help(server.scope == .user ? L10n.mcpUserEnabledHelp : L10n.mcpEnabledHelp)
                .accessibilityLabel(server.name)
                #if os(macOS)
                if mode.edits {
                    actionsMenu(server)
                }
                #endif
            }
            #if os(macOS)
            if mode.edits, expandedTools.contains(server.name) {
                toolsList(server, state: state)
                    .padding(.leading, 30)
            }
            #endif
        }
        .disabled(isWorking)
    }

    /// «Falta un valor»: the editor opens on it where the server is edited here; the iPad only
    /// says it.
    @ViewBuilder
    private func missingValue(_ server: MCPEffectiveServer) -> some View {
        let label = Label(L10n.mcpMissingValue, systemImage: "exclamationmark.circle")
            .font(.caption)
            .foregroundStyle(.orange)
        #if os(macOS)
        if mode.opensEditor(on: server), let request = MCPEditorRequest.editing(server) {
            Button {
                editor = request
            } label: {
                label
            }
            .buttonStyle(.borderless)
        } else {
            label
        }
        #else
        label
        #endif
    }

    private func note(for server: MCPEffectiveServer) -> String? {
        if server.isOverride {
            return server.userDefinition != nil ? L10n.mcpOverrideNote : L10n.mcpOverrideProjectNote
        }
        if server.scope == .project {
            switch server.approval {
            case .pending: return L10n.mcpPendingApproval
            case .rejected: return L10n.mcpRejected
            default: return nil
            }
        }
        return nil
    }

    #if os(macOS)
    private func actionsMenu(_ server: MCPEffectiveServer) -> some View {
        Menu {
            if server.scope == .user || server.scope == .project {
                Button(L10n.mcpCustomize) {
                    let openEditor = {
                        editor = MCPEditorRequest(destination: .local, name: server.name,
                                                  definition: server.definition, original: server.name)
                    }
                    run {
                        try await $0.customize(server)
                        openEditor()
                    }
                }
            }
            if server.isInClaudeCodeConfig {
                Button(L10n.mcpSaveToProject) {
                    run { try await $0.saveToProject(server) }
                }
            }
            if let request = MCPEditorRequest.editing(server) {
                Button(L10n.edit) { editor = request }
            }
            if server.isOverride {
                Button(L10n.mcpRevertToGlobal) { confirmingRemoval = server }
            } else if server.scope == .engine || server.scope == .local || server.scope == .project {
                Button(L10n.mcpRemove, role: .destructive) { confirmingRemoval = server }
            }
            Divider()
            Button(expandedTools.contains(server.name) ? L10n.mcpHideTools : L10n.mcpShowTools) {
                toggleTools(server)
            }
        } label: {
            Image(systemName: "ellipsis.circle")
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .help(L10n.mcpActions)
    }

    private func toolsList(_ server: MCPEffectiveServer, state: ProjectMCPState) -> some View {
        let root = state.root
        let serverRule = MCPPermissionRule.server(server.name)
        let rule = { (tool: String) in MCPPermissionRule.tool(tool, of: server.name) }
        return MCPToolsList(
            listing: engine.toolListings[server.definition],
            isLoading: engine.loadingTools.contains(server.definition),
            isDenied: { root.isDenied(rule($0)) },
            isLocked: { root.otherDenyRules.contains(rule($0)) },
            serverDenied: root.isDenied(serverRule),
            setDenied: { tool, denied in
                run { try await $0.setTool(tool, of: server, denied: denied) }
            },
            refresh: {
                Task {
                    await engine.listTools(server, refresh: true)
                }
            }
        )
    }

    private func toggleTools(_ server: MCPEffectiveServer) {
        if expandedTools.remove(server.name) == nil {
            expandedTools.insert(server.name)
            Task { await engine.listTools(server) }
        }
    }

    private var confirmationTitle: String {
        guard let server = confirmingRemoval else { return "" }
        return server.isOverride ? L10n.mcpRevertConfirm(name: server.name) : L10n.mcpRemoveConfirm(name: server.name)
    }
    #endif

    // MARK: - Actions

    private func load() async {
        await engine.load()
        hasLoaded = true
    }

    #if os(macOS)
    private func save(_ request: MCPEditorRequest, name: String, definition: MCPServerDefinition) async throws {
        // The tab offers the project's own, local and project servers only; user ones live in Settings.
        let scope: MCPScope
        switch request.destination {
        case .engine: scope = .engine
        case .local: scope = .local
        case .project, .user: scope = .project
        }
        try await engine.save(scope: scope, name: name, definition: definition, original: request.original)
        service.markNeedsRestart(project.id)
        error = nil
    }
    #endif

    /// A change in the engine; on the Mac the project's sessions then need a restart, which its
    /// banner offers. On the iPad the «i» of the first group says the sessions get it when they start.
    private func run(_ action: @escaping (EngineMCPConfigSource) async throws -> Void) {
        let engine = engine
        Task {
            do {
                try await action(engine)
                #if os(macOS)
                service.markNeedsRestart(project.id)
                #endif
                error = nil
            } catch {
                self.error = error.mcpMessage
            }
        }
    }

    #if os(macOS)
    private func restart() {
        isRestarting = true
        Task {
            let result = await service.restartSessions(of: project.id)
            restartSkipped = result.skipped
            isRestarting = false
        }
    }
    #endif
}
