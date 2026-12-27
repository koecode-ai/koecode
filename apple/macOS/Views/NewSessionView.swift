// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import os
import SwiftUI
import AppKit

/// «New session»: a session of one of the agents the engine announces.
/// Opened outside a project it picks one, and «New project…» at the end of that menu (or, with
/// none, below the explanation) fills one in (`NewProjectView`), which comes back as the chosen
/// project without being made yet (`ProjectDraft`): «Create» then makes it with this session as
/// its main one, in one `project.create`, right before which, on this Mac's engine, it asks
/// whether the user trusts the project's folder when the engine has no answer for it, as «New
/// project» does (`FolderTrustQuestion`). Only the agents installed on the engine are offered;
/// «More agents…», at the end of the agent menu, opens Settings › Agents, which lists them all
/// with how to install them. The agent and the model start on what the engine would run (the
/// project's own, else its default agent) and are sent only when chosen (`SessionAgentForm`).
///
/// With more than one engine to create on (`MacCreateEngines`) and no project around it, it
/// first asks the engine, and the projects and agents are that engine's. On a remote engine
/// the session is made through its connection and goes in the project's folder on that
/// engine's machine, so no folder is chosen with this Mac's open panel. A remote engine without
/// connection offers none of what it said last: the form explains why (`MacEngineOfflineSection`)
/// and offers its projects and agents again once it is back.
struct NewSessionView: View {
    @Environment(\.dismiss) private var dismiss
    var openPanels: MacOpenPanels
    /// The remote engines; nil keeps the form on the local engine alone.
    var engines: MacEngines?

    /// The engine the session is created on: `MacEngines.localKey` or a remote engine's key.
    @State private var engineKey: UUID = MacEngines.localKey
    /// Opened inside a remote project: its engine, without asking.
    private let fixedEngine: UUID?
    /// The project «New project…» filled in, not on the engine yet: chosen while `projectId` is
    /// its id, and made with this session as its main one on «Create».
    @State private var pendingProject: ProjectDraft?
    @State private var isCreating = false
    @State private var failure: String?
    @State private var creation = CreationID()
    /// «Do you trust this folder?», right before that project is made.
    @State private var trust = FolderTrustQuestion()

    @State private var sessionName: String
    @State private var selectedDirectory: URL?
    /// The agent and the model the person chose, starting on the duplicated session's agent.
    @State private var agent: AgentSelection
    @Environment(\.colorScheme) private var colorScheme

    /// The project the session goes in: the one it was opened in, else the one picked here.
    @State private var projectId: UUID?
    /// Opened inside a project: no project picker.
    private let opensInProject: Bool
    @State private var showingNewProject = false

    /// The session to create, and the agent and the model chosen for it, if any were.
    var onCreate: (SessionSnapshot, AgentChoice?, String?) -> Void
    /// «More agents…»: Settings › Agents; nil hides the link.
    var onShowAgents: (() -> Void)?

    /// A session made on a remote engine, once that engine created it: the window opens it.
    var onRemoteCreated: ((_ engine: UUID, _ session: UUID) -> Void)?

    /// A new session. `remoteProject` is the remote project it was opened in (its engine is
    /// then fixed); `selectedEngine` and `selectedProject` are the engine and project of the
    /// session on screen, which the form starts on.
    init(openPanels: MacOpenPanels, projectId: UUID? = nil, engines: MacEngines? = nil,
         remoteProject: EngineProjectRef? = nil, selectedEngine: UUID? = nil, selectedProject: UUID? = nil,
         onShowAgents: (() -> Void)? = nil, onRemoteCreated: ((UUID, UUID) -> Void)? = nil,
         onCreate: @escaping (SessionSnapshot, AgentChoice?, String?) -> Void) {
        self.openPanels = openPanels
        self.engines = engines
        self._agent = State(initialValue: AgentSelection())
        self.onShowAgents = onShowAgents
        self.onRemoteCreated = onRemoteCreated
        let remoteStart: (engine: UUID, project: UUID?)? = remoteProject.map { ($0.engine, $0.project) }
            ?? selectedEngine.flatMap { key in
                key == MacEngines.localKey || projectId != nil ? nil : (key, selectedProject)
            }
        // A remote project fixes its engine; the selected session's engine is where the form
        // starts while it is listed, even offline, and then it explains why nothing is offered.
        let listed = engines?.createEngines(localName: openPanels.actions.localEngineDisplayName)
        if let engines, let remoteStart, let listed,
           remoteProject != nil || listed.contains(remoteStart.engine) {
            self.fixedEngine = remoteProject?.engine
            self._engineKey = State(initialValue: remoteStart.engine)
            self.opensInProject = remoteProject != nil
            self._selectedDirectory = State(initialValue: nil)
            if listed.isAvailable(remoteStart.engine) {
                let projects = engines.remoteProjects(of: remoteStart.engine)
                let chosen = remoteStart.project.flatMap { id in projects.first { $0.id == id }?.id } ?? projects.first?.id
                self._projectId = State(initialValue: chosen)
            } else {
                // Nothing of what the engine said last: its project is chosen once it is back.
                // Inside its project, that project stays the one.
                self._projectId = State(initialValue: remoteProject?.project)
            }
            self._sessionName = State(initialValue: "")
            self.onCreate = onCreate
            return
        }
        self.fixedEngine = nil
        self._sessionName = State(initialValue: "")
        // Inside a project the usual folder is its root: start there.
        let chosen = projectId ?? openPanels.sidebar.projects.first?.id
        let root = openPanels.sidebar.projects.first(where: { $0.id == chosen })?.rootDirectory
        self._selectedDirectory = State(initialValue: root.map { URL(fileURLWithPath: $0, isDirectory: true) })
        self._projectId = State(initialValue: chosen)
        self.opensInProject = projectId != nil
        self.onCreate = onCreate
    }

    init(openPanels: MacOpenPanels, duplicateFrom config: SessionSnapshot, onCreate: @escaping (SessionSnapshot, AgentChoice?, String?) -> Void) {
        self.openPanels = openPanels
        self.fixedEngine = nil
        self._sessionName = State(initialValue: "\(config.name) (copia)")
        self._selectedDirectory = State(initialValue: config.workingDirectory)
        self._projectId = State(initialValue: config.projectId)
        self.opensInProject = config.projectId != nil
        self._agent = State(initialValue: AgentSelection(original: openPanels.actions.agentChoiceId(of: config.id)))
        self.onCreate = onCreate
    }

    var body: some View {
        VStack(spacing: 0) {
            Text(L10n.newSession)
                .font(.title3.weight(.semibold))
                .padding(.top, 20)
                .padding(.bottom, 12)

            formContent

            buttonsBar
        }
        .frame(width: Self.sheetWidth)
        .fixedSize(horizontal: false, vertical: true)
        .folderTrustAlert(trust)
        // Another project: its own agent shows, unless one was chosen by hand, and the folder
        // follows its root unless one was chosen elsewhere.
        .onChange(of: projectId) { old, new in
            agent.changeProject()
            guard !isRemote else { return }
            let rootOf = { (id: UUID?) in self.root(of: id) }
            if selectedDirectory == nil || selectedDirectory == rootOf(old) {
                selectedDirectory = rootOf(new)
            }
        }
        // Another engine: its own projects and agents.
        .onChange(of: engineKey) { _, _ in
            failure = nil
            pendingProject = nil
            projectId = projects.first?.id
            selectedDirectory = isRemote ? nil : root(of: projectId)
            agent = AgentSelection()
        }
        // A forgotten engine sends the form back to the local one. One that loses its
        // connection stays, explaining why, and one fixed by its project stays in any case.
        .onChange(of: createEngines) { _, choices in
            guard fixedEngine == nil, !choices.contains(engineKey) else { return }
            engineKey = choices.initial(selected: engineKey)
        }
        // The chosen engine dropped or came back: what it said last is not offered, and once
        // it is back the form starts on its first project.
        .onChange(of: isEngineAvailable) { _, available in
            guard isRemote else { return }
            if !opensInProject { projectId = available ? pendingProject?.id ?? projects.first?.id : nil }
        }
        // Its projects may arrive after the connection: the first one is chosen as they do.
        .onChange(of: projects.map(\.id)) { _, ids in
            guard isRemote, isEngineAvailable, !opensInProject, projectId == nil else { return }
            projectId = ids.first
        }
        .sheet(isPresented: $showingNewProject) {
            NewProjectView(openPanels: openPanels, engines: engines, engine: engineKey,
                           onDraft: choosePendingProject, onCreated: { _, _ in })
        }
    }

    /// The sheet and its margin. Every control fills its column up to the right margin, so
    /// the labels line up on the right of their column, the controls share both edges of
    /// theirs, and the buttons end where the controls do.
    private static let sheetWidth: CGFloat = 460
    private static let margin: CGFloat = 20

    private func root(of project: UUID?) -> URL? {
        let path = openPanels.sidebar.projects.first(where: { $0.id == project })?.rootDirectory
            ?? pendingProject.flatMap { $0.id == project ? $0.rootDirectory : nil }
        return path.map { URL(fileURLWithPath: $0, isDirectory: true) }
    }

    /// The project «New project…» filled in, when it is the chosen one.
    private var chosenPendingProject: ProjectDraft? {
        pendingProject.flatMap { $0.id == projectId ? $0 : nil }
    }

    /// «New project…» came back: its project is the chosen one, not made yet, and the folder
    /// its root.
    private func choosePendingProject(_ draft: ProjectDraft) {
        failure = nil
        pendingProject = draft
        projectId = draft.id
        agent.take(draft)
        if !isRemote { selectedDirectory = URL(fileURLWithPath: draft.rootDirectory, isDirectory: true) }
    }

    // MARK: - Engine

    private var isRemote: Bool { engineKey != MacEngines.localKey }

    /// The chosen remote engine's connection; nil on the local engine.
    private var connection: HostConnection? { isRemote ? engines?.connection(for: engineKey) : nil }

    private var createEngines: MacCreateEngines {
        engines?.createEngines(localName: openPanels.actions.localEngineDisplayName) ?? MacCreateEngines(groups: MacSidebarGroups(
            local: nil, remotes: [], registry: []))
    }

    /// Whether the chosen engine can offer its projects and agents: the local one, or a
    /// connected remote one. A remote one that is not gets its explanation instead.
    private var isEngineAvailable: Bool {
        engines == nil || createEngines.isAvailable(engineKey)
    }

    /// The chosen remote engine without connection, for its explanation; nil otherwise.
    private var offlineEngine: MacOfflineEngine? {
        isEngineAvailable ? nil : engines?.offlineEngine(engineKey)
    }

    /// «Engine»: only with more than one engine to create on, and never inside a project,
    /// whose engine it is.
    private var showsEnginePicker: Bool {
        fixedEngine == nil && !opensInProject && createEngines.showsPicker
    }

    /// The chosen engine's projects; none from an engine without connection, whose last
    /// lists may be stale.
    private var projects: [ProjectSummary] {
        guard isEngineAvailable else { return [] }
        return isRemote ? (engines?.remoteProjects(of: engineKey) ?? []) : openPanels.sidebar.projects
    }

    /// The chosen project, also while it is only filled in.
    private var project: ProjectSummary? {
        chosenPendingProject?.summary ?? projects.first { $0.id == projectId }
    }

    private var enginePicker: some View {
        LabeledContent(L10n.newSessionFieldEngine) {
            Picker(L10n.engineFallbackName, selection: $engineKey) {
                ForEach(createEngines.choices) { choice in
                    Text(choice.name).lineLimit(1).tag(choice.id)
                }
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .buttonSizing(.flexible)
            .frame(maxWidth: .infinity)
            .accessibilityLabel(L10n.engineFallbackName)
        }
    }

    // MARK: - Form Content

    /// One macOS form: labels on the right of their column, every control the same width on
    /// the left of the other. The order follows the choices: the engine decides the projects
    /// and agents offered, the project the folder; the name comes last, since it is optional
    /// and the folder's by default.
    private var formContent: some View {
        Form {
            if showsEnginePicker {
                enginePicker
            }

            if !isEngineAvailable {
                // Nothing the engine said last is offered: why, and what to do.
                if let offlineEngine, let engines {
                    controlColumn {
                        MacEngineOfflineSection(engine: offlineEngine, engines: engines, showsPicker: showsEnginePicker)
                    }
                }
            } else {
                if !opensInProject {
                    projectPicker
                }
                // The same rows on every engine: what the engine does not let choose is shown
                // in the same control, disabled, so the sheet keeps its shape.
                if isRemote {
                    if remoteRoot != nil { remoteFolder }
                } else if selectedDirectory != nil || projectId != nil {
                    folderPicker
                }
                if agentForm.agent != nil {
                    agentPicker
                    if !agentForm.modelOptions.isEmpty { modelPicker }
                } else if hasCatalog, agentForm.blockReason != nil || offersMoreAgents {
                    // No agent to pick: why «Create» is off, and where the others are.
                    LabeledContent(L10n.newSessionFieldAgent) {
                        VStack(alignment: .leading, spacing: 6) {
                            if let reason = agentForm.blockReason {
                                AgentChoicePicker.reasonLabel(reason)
                            }
                            if offersMoreAgents {
                                Button(L10n.newSessionMoreAgents, action: showAgents)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                nameField
            }

            // A creation that failed as the engine dropped still says why, below its explanation.
            if let failure {
                controlColumn {
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(L10n.createSessionFailedTitle).font(.caption.weight(.semibold))
                            Text(failure).font(.caption)
                        }
                    } icon: {
                        Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                    }
                }
            }
        }
        .formStyle(.columns)
        .padding(.horizontal, Self.margin)
        .padding(.bottom, 4)
    }

    /// A row without a label of its own, in the controls' column and width.
    private func controlColumn<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        LabeledContent {
            content()
                .frame(maxWidth: .infinity, alignment: .leading)
                .fixedSize(horizontal: false, vertical: true)
        } label: {
            EmptyView()
        }
    }

    // MARK: - Folder

    /// The folder on this Mac: a menu with the project's root and the folder chosen, and
    /// «Other folder…», which opens the open panel. A session usually works in its project's
    /// root, so that is what the menu starts on.
    private var folderPicker: some View {
        let folders = [root(of: projectId), selectedDirectory].compactMap { $0 }
            .reduce(into: [URL]()) { list, url in
                // The chosen folder replaces the same one written otherwise, so it stays selected.
                if let index = list.firstIndex(where: { $0.standardizedFileURL.path == url.standardizedFileURL.path }) {
                    list[index] = url
                } else {
                    list.append(url)
                }
            }
        return LabeledContent(L10n.folder) {
            Picker(L10n.folder, selection: formMenuSelection($selectedDirectory) { selectFolder() }) {
                ForEach(folders, id: \.self) { folder in
                    folderLabel(folder.tildeAbbreviatedPath)
                        .tag(FormMenuItem.value(Optional(folder)))
                }
                Divider()
                Text(L10n.newSessionOtherFolder).tag(FormMenuItem<URL?>.action)
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .buttonSizing(.flexible)
            .frame(maxWidth: .infinity)
            .help(selectedDirectory?.tildeAbbreviatedPath ?? "")
            .accessibilityLabel(L10n.folder)
            .accessibilityValue(selectedDirectory?.tildeAbbreviatedPath ?? "")
        }
    }

    /// On a remote engine the session works in its project's folder on that engine's
    /// machine: its path, a path of that machine, in the folder's menu, disabled, since
    /// nothing is chosen here. Why is its help and its accessibility hint.
    private var remoteFolder: some View {
        let path = remoteRoot ?? ""
        return LabeledContent(L10n.folder) {
            Picker(L10n.folder, selection: .constant(path)) {
                folderLabel(path).tag(path)
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .buttonSizing(.flexible)
            .disabled(true)
            .frame(maxWidth: .infinity)
            .accessibilityLabel(L10n.folder)
            .accessibilityValue(path)
            .accessibilityHint(L10n.newSessionRemoteFolderNote)
            // A disabled control shows no help of its own: its row does.
            .contentShape(Rectangle())
            .help("\(path)\n\(L10n.newSessionRemoteFolderNote)")
        }
    }

    /// A folder in its menu: the folder's icon and its path, cut in the middle.
    private func folderLabel(_ path: String) -> some View {
        Label {
            Text(path).lineLimit(1).truncationMode(.middle)
        } icon: {
            Image(systemName: "folder")
        }
    }

    /// The chosen remote project's root, a path on its engine's machine.
    private var remoteRoot: String? {
        projects.first { $0.id == projectId }?.rootDirectory ?? chosenPendingProject?.rootDirectory
    }

    // MARK: - Project

    /// The project picker, with «New project…» at the end of its menu, or, on an engine
    /// without projects, how to make the first one.
    @ViewBuilder
    private var projectPicker: some View {
        if projects.isEmpty && projectId == nil {
            LabeledContent(L10n.newSessionFieldProject) {
                VStack(alignment: .leading, spacing: 8) {
                    Text(L10n.newSessionNoProjects)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                    Button(L10n.newProjectEllipsis) { showingNewProject = true }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        } else {
            LabeledContent(L10n.newSessionFieldProject) {
                Picker(L10n.project, selection: formMenuSelection($projectId) { showingNewProject = true }) {
                    Self.projectItems(projects, pending: pendingProject, in: colorScheme)
                }
                .labelsHidden()
                .pickerStyle(.menu)
                .buttonSizing(.flexible)
                .frame(maxWidth: .infinity)
                .accessibilityLabel(L10n.project)
            }
        }
    }

    /// The project menu's rows: the engine's projects, the one filled in and not made yet, and
    /// «New project…», always last.
    @ViewBuilder
    static func projectItems(_ projects: [ProjectSummary], pending: ProjectDraft?, in scheme: ColorScheme) -> some View {
        ForEach(projects) { project in
            projectItem(project, in: scheme)
        }
        if let pending {
            projectItem(pending.summary, in: scheme)
        }
        Divider()
        Text(L10n.newProjectEllipsis).tag(FormMenuItem<UUID?>.action)
    }

    /// A project in the menu and, chosen, in its closed field: its icon or picture and its name.
    private static func projectItem(_ project: ProjectSummary, in scheme: ColorScheme) -> some View {
        Label {
            Text(project.name).lineLimit(1)
        } icon: {
            ProjectIconView.menuImage(for: project, in: scheme, size: 16)
        }
        .tag(FormMenuItem.value(Optional(project.id)))
    }

    // MARK: - Agent Picker

    /// The chosen engine's agents; none of what an engine without connection said last.
    private var agents: SessionAgents {
        guard isEngineAvailable else {
            return SessionAgents(catalog: EngineAgentCatalogList(agents: []), starting: .nothingRuns)
        }
        return isRemote ? connection?.sessionAgents ?? SessionAgents() : openPanels.actions.sessionAgents
    }

    private var agentForm: SessionAgentForm {
        SessionAgentForm(agents: agents, selection: agent, project: project)
    }

    /// The engine has given its catalogue, with some agent in it.
    private var hasCatalog: Bool {
        !agents.choices.isEmpty
    }

    /// «More agents…» is offered: Settings › Agents, the local engine's, lists the agents not
    /// installed, with how to install them.
    private var offersMoreAgents: Bool {
        onShowAgents != nil && !isRemote && hasCatalog
    }

    private var agentPicker: some View {
        LabeledContent(L10n.newSessionFieldAgent) {
            AgentChoicePicker(form: agentForm, selection: $agent, onMoreAgents: offersMoreAgents ? { showAgents() } : nil)
        }
    }

    private var modelPicker: some View {
        LabeledContent(L10n.newSessionFieldModel) {
            ModelChoicePicker(form: agentForm, selection: $agent)
        }
    }

    /// «More agents…»: Settings › Agents, where the agents not installed are, with how to
    /// install them.
    private func showAgents() {
        dismiss()
        onShowAgents?()
    }

    // MARK: - Name Field

    /// Optional: its placeholder is the name the session gets without one, its folder's, as
    /// the engine names it.
    private var nameField: some View {
        LabeledContent(L10n.name) {
            TextField(L10n.sessionName, text: $sessionName, prompt: Text(defaultName))
                .labelsHidden()
                .textFieldStyle(.roundedBorder)
                .frame(maxWidth: .infinity)
        }
    }

    private var defaultName: String {
        // The main session of a project made here is named after it.
        if let chosenPendingProject { return chosenPendingProject.name }
        let folder = isRemote ? remoteRoot.map { URL(fileURLWithPath: $0).lastPathComponent } : selectedDirectory?.lastPathComponent
        return folder.flatMap { $0.isEmpty ? nil : $0 } ?? L10n.sessionName
    }

    // MARK: - Buttons

    private var buttonsBar: some View {
        HStack(spacing: 12) {
            if isCreating {
                ProgressView().controlSize(.small)
            }
            Spacer()

            Button(L10n.cancel) {
                dismiss()
            }
            .keyboardShortcut(.cancelAction)

            Button(L10n.createSession) {
                createSession()
            }
            .keyboardShortcut(.defaultAction)
            .disabled(!canCreate)
        }
        .padding(.horizontal, Self.margin)
        .padding(.top, 12)
        .padding(.bottom, Self.margin)
    }

    private var canCreate: Bool {
        if isRemote {
            return isEngineAvailable && connection?.isConnected == true && projectId != nil && agentForm.blockReason == nil && !isCreating
        }
        return isEngineAvailable && selectedDirectory != nil && projectId != nil && agentForm.blockReason == nil && !isCreating
    }

    // MARK: - Actions

    private func selectFolder() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = true
        panel.prompt = L10n.choose
        panel.message = L10n.selectProjectFolder
        if let root = root(of: projectId) {
            panel.directoryURL = root
        }

        if panel.runModal() == .OK {
            selectedDirectory = panel.url
        }
    }

    private func createSession() {
        if isRemote { return createRemoteSession() }
        guard let directory = selectedDirectory else { return }
        if let chosenPendingProject { return createWithProject(chosenPendingProject, in: directory) }

        let name = sessionName.isEmpty ? directory.lastPathComponent : sessionName

        let config = SessionSnapshot(
            name: name,
            workingDirectory: directory,
            type: .agent,
            projectId: projectId  // nil for a session without a project
        )

        onCreate(config, agentForm.sentAgent, agentForm.sentModel)
        dismiss()
    }

    /// «Create» with a project «New project…» filled in: one `project.create` with this session
    /// as its main one (`MacProjectActions.createProject(_:sessionName:workingDirectory:agent:)`),
    /// which then opens; right before it, the folder's trust when the engine has no answer for
    /// it (`trust`). The form stays open, saying why, when the engine refuses; nothing is made
    /// then.
    private func createWithProject(_ draft: ProjectDraft, in directory: URL) {
        guard canCreate else { return }
        let agent = agentForm.sentAgent
        let model = agentForm.sentModel
        let name = sessionName
        let creationId = creation.id(for: [draft.id.uuidString, directory.path, name, agent?.id, model])
        isCreating = true
        failure = nil
        Task { @MainActor in
            do {
                try await openPanels.actions.projectActions.createProject(draft.made(as: creationId), sessionName: name, workingDirectory: directory,
                                                       agent: agent, model: model, askTrust: { await trust.ask($0) })
                isCreating = false
                dismiss()
            } catch {
                isCreating = false
                failure = SessionActionFailure.reason(for: error)
            }
        }
    }

    /// `session.create` on the chosen remote engine, or, in a project «New project…» filled in,
    /// one `project.create` with this session as its main one. The form stays open, saying why,
    /// when the engine refuses; once created, the window opens the session.
    private func createRemoteSession() {
        guard let connection, let projectId, canCreate else { return }
        let engine = engineKey
        let agent = agentForm.sentAgent
        let model = agentForm.sentModel
        let name = sessionName.trimmingCharacters(in: .whitespacesAndNewlines)
        let draft = chosenPendingProject
        let creationId = creation.id(for: [engine.uuidString, projectId.uuidString, name, agent?.id, model])
        isCreating = true
        failure = nil
        Task { @MainActor in
            do {
                let id: UUID
                if let draft {
                    id = try await connection.createProject(draft.made(as: creationId), sessionName: name, agent: agent, model: model).session
                } else {
                    id = try await connection.createSession(id: creationId, projectId: projectId, name: name.isEmpty ? nil : name,
                                                            agent: agent, model: model)
                }
                isCreating = false
                dismiss()
                onRemoteCreated?(engine, id)
            } catch {
                isCreating = false
                failure = SessionActionFailure.reason(for: error)
            }
        }
    }
}

/// An item of a form's menu: one of its values, or the action at its end.
enum FormMenuItem<Value: Hashable>: Hashable {
    case value(Value)
    case action
}

/// A menu's selection whose last item is an action («New project…», «Other folder…», «More
/// agents…»): picking it runs the action and leaves the selection as it was. The action waits
/// for the menu to close, since it may open a panel or another sheet.
func formMenuSelection<Value: Hashable>(_ value: Binding<Value?>,
                                        action: @escaping () -> Void) -> Binding<FormMenuItem<Value?>> {
    Binding {
        .value(value.wrappedValue)
    } set: { item in
        switch item {
        case .value(let chosen): value.wrappedValue = chosen
        case .action: DispatchQueue.main.async(execute: action)
        }
    }
}

#Preview {
    NewSessionView(openPanels: MacOpenPanels()) { _, _, _ in }
}
