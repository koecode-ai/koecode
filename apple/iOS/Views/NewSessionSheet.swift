// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// «New session» on the iPhone and iPad, a sheet as tall as what it holds:
// the engine, with several; the project, with its icon; the agent and its model, which start on
// what the engine would run and are sent only when chosen (`SessionAgentForm`); and an optional
// name. «New project…», always last in the project's menu, pushes `NewProjectPage` in the same
// sheet, and it the engine's folders; it comes back as the chosen project without being made
// yet (`ProjectDraft`): «Create» then makes it with this session as its main one, in one
// `project.create`. An engine without connection offers neither projects nor agents (what the
// app last heard of them may be old): it says why and offers to try again, or to choose another.

import SwiftUI

struct NewSessionSheet: View {
    @Environment(AppState.self) private var appState
    @Environment(iOSServices.self) private var services
    @Environment(\.dismiss) private var dismiss
    /// The focused engine's connection: the one used while there is a single engine.
    var host: HostConnection
    /// The project the list was showing, chosen at first.
    var initialProjectId: UUID?
    /// Told of the new session once the engine created it (the iPad opens it in its pane).
    var onCreated: (UUID) -> Void = { _ in }
    /// Opens on «New project…» (the home's «Create your first project»): the project's session is
    /// this sheet's, as from its button.
    var opensNewProject = false

    /// The engine chosen, while there is more than one.
    @State private var engineId: UUID?
    @State private var projectId: UUID?
    /// The agent and the model the person chose.
    @State private var agent = AgentSelection()
    @State private var name = ""
    @State private var isCreating = false
    @State private var failure: String?
    @State private var creation = CreationID()
    @State private var path: [Page] = []
    /// The height of each page's content, the root's under nil: the sheet takes the shown one's.
    @State private var heights: [Page?: CGFloat] = [:]
    /// What «New project» holds, also after going back from it.
    @State private var newProject = NewProjectForm()
    /// The engine's folders while their page is open.
    @State private var browser: FolderBrowser?
    /// The project «New project…» filled in, not on the engine yet: chosen while `projectId` is
    /// its id, and made with this session as its main one on «Create session».
    @State private var pendingProject: ProjectDraft?
    /// The session of a project made here whose picture the engine refused: the sheet stays to
    /// say so, and its button only closes it.
    @State private var createdWithoutPicture: UUID?

    /// What the sheet pushes over the form.
    private enum Page: Hashable { case newProject, folder }

    @Environment(\.colorScheme) private var colorScheme

    private var engines: HostConnections { services.activeHost }

    /// The chosen engine's connection: the session is created there.
    private var engine: HostConnection {
        engineId.flatMap { engines.connections[$0] } ?? host
    }

    /// The chosen engine's projects only.
    private var projects: [ProjectSummary] {
        guard engines.hasSeveralEngines, let id = engine.engineId else { return appState.projects }
        return appState.projects.filter { appState.projectEngines[$0.id] == id }
    }

    /// The chosen project, also while it is only filled in.
    private var project: ProjectSummary? {
        chosenPendingProject?.summary ?? projects.first { $0.id == projectId }
    }

    private var agentForm: SessionAgentForm {
        SessionAgentForm(agents: engine.sessionAgents, selection: agent, project: project)
    }

    private var canCreate: Bool {
        engine.isConnected && !isCreating && createdWithoutPicture == nil && projectId != nil && agentForm.blockReason == nil
    }

    /// The project «New project…» filled in, when it is the chosen one.
    private var chosenPendingProject: ProjectDraft? {
        pendingProject.flatMap { $0.id == projectId ? $0 : nil }
    }

    var body: some View {
        NavigationStack(path: $path) {
            form
                .modifier(MeasuredHeight { heights[nil] = $0 })
                .navigationTitle(L10n.newSession)
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(L10n.cancel) { dismiss() }
                    }
                    ToolbarItem(placement: .confirmationAction) { createButton }
                }
                .navigationDestination(for: Page.self, destination: page)
        }
        .modifier(FittedSheet(height: heights[path.last], isPage: !path.isEmpty))
        .onAppear(perform: start)
        // Another engine: its own projects, agents and folders.
        .onChange(of: engineId) { old, _ in
            guard old != nil else { return }
            pendingProject = nil
            newProject.changeEngine()
            agent = AgentSelection()
            projectId = projects.first?.id
            failure = nil
        }
        // The engine connecting while the sheet is open: its projects arrive, and the first one
        // is chosen unless the chosen one is still there.
        .onChange(of: projects.map(\.id)) { _, ids in
            if projectId.map({ !ids.contains($0) && $0 != pendingProject?.id }) ?? true {
                choose(project: ids.first ?? pendingProject?.id)
            }
        }
    }

    private func start() {
        if engineId == nil {
            // The engine of the project on screen, else the one the list shows alone, else
            // the focused one.
            engineId = initialProjectId.flatMap { appState.projectEngines[$0] }
                ?? services.shownEngineFilter ?? host.engineId
        }
        guard projectId == nil else { return }
        projectId = projects.first { $0.id == initialProjectId }?.id ?? projects.first?.id
        if opensNewProject, engine.isConnected, pendingProject == nil { path = [.newProject] }
        #if DEBUG
        showDemo()
        #endif
    }

    #if DEBUG
    /// The screenshots' steps of the sheet, as the user would reach them.
    private func showDemo() {
        let scene = ScreenshotDemo.scene
        guard let scene, [.newProject, .newProjectPicture, .newSessionDraft, .newProjectFolders].contains(scene) else { return }
        Task { @MainActor in
            // «New project» at once, as from the home; the rest once the sheet is up, as the user
            // gets there.
            if scene != .newProject { try? await Task.sleep(for: .seconds(1)) }
            DemoContent.fill(newProject, picture: scene == .newProjectPicture)
            guard scene != .newSessionDraft else { return takeNewProject() }
            path = [.newProject]
            guard scene == .newProjectFolders else { return }
            openFolders()
            browser?.showForScreenshots(DemoContent.folders, home: DemoContent.home)
        }
    }
    #endif

    @ViewBuilder
    private var createButton: some View {
        if isCreating {
            ProgressView()
                .accessibilityLabel(L10n.newSessionCreating)
        } else if createdWithoutPicture != nil {
            Button(L10n.done) { dismiss() }
                .buttonStyle(.borderedProminent)
        } else {
            Button(L10n.create, action: create)
                .buttonStyle(.borderedProminent)
                .disabled(!canCreate)
        }
    }

    // MARK: The pages it pushes

    @ViewBuilder
    private func page(_ page: Page) -> some View {
        switch page {
        case .newProject:
            NewProjectPage(form: newProject, engine: engine, chooseFolder: openFolders, onContinue: takeNewProject)
                .modifier(MeasuredHeight { heights[page] = $0 })
                .navigationBarTitleDisplayMode(.inline)
        case .folder:
            if let browser {
                FolderBrowserView(browser: browser) { use(folder: $0, of: browser) }
                    .modifier(MeasuredHeight { heights[page] = $0 })
                    .navigationTitle(L10n.newProjectFolder)
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar {
                        ToolbarItem(placement: .confirmationAction) {
                            Button(L10n.folderUse) {
                                if let folder = browser.listing?.path { use(folder: folder, of: browser) }
                            }
                            .buttonStyle(.borderedProminent)
                            .disabled(!browser.canUse)
                        }
                    }
            }
        }
    }

    private func openFolders() {
        let appState = appState
        browser = FolderBrowser(engine: engine.engineProvider) { id in
            appState.projects.first { $0.id == id }?.name
        }
        path.append(.folder)
    }

    private func use(folder: String, of browser: FolderBrowser) {
        newProject.choose(folder: folder, shown: browser.shown(folder))
        path = [.newProject]
    }

    /// «Continue»: the project as it was filled in, chosen and not made yet.
    private func takeNewProject() {
        guard let draft = newProject.draft(agents: engine.sessionAgents) else { return }
        failure = nil
        pendingProject = draft
        projectId = draft.id
        agent.take(draft)
        path = []
    }

    private func choose(project id: UUID?) {
        guard id != projectId else { return }
        projectId = id
        agent.changeProject()
    }

    // MARK: The form

    private var form: some View {
        Form {
            Section {
                if engines.hasSeveralEngines {
                    Picker(L10n.engineFallbackName, selection: $engineId) {
                        ForEach(services.engineStates, id: \.id) { choice in
                            Text(choice.name).tag(Optional(choice.id))
                        }
                    }
                }
                if engine.isConnected {
                    projectRow
                    SessionAgentRows(form: agentForm, selection: $agent)
                    nameRow
                }
            } footer: {
                if engine.isConnected { note }
            }
            if !engine.isConnected {
                offlineSection
            }

            if createdWithoutPicture != nil {
                Section {
                    // The project and its session are there: why its picture is not.
                    Label(L10n.projectImageRejected, systemImage: "exclamationmark.circle")
                }
            }

            if let failure {
                Section {
                    Label {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(L10n.createSessionFailedTitle).font(.subheadline.weight(.semibold))
                            Text(failure).font(.footnote)
                        }
                    } icon: {
                        Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
                    }
                }
            }
        }
        .disabled(isCreating || createdWithoutPicture != nil)
    }

    /// The chosen engine is not connected: why, and a retry (or pairing it again).
    private var offlineSection: some View {
        Section {
            if let id = engine.engineId, let notice = engine.presentation.notice {
                WorkNoticeExplanation(id: id, notice: notice, showsDetails: false)
                    .modifier(WorkNoticeDestinations())
            } else {
                EngineOfflineExplanation(name: services.engineName(engine.engineId), connection: engine)
            }
        } footer: {
            Text(engines.hasSeveralEngines ? L10n.newSessionEngineOfflineOther : L10n.newSessionEngineOffline)
        }
    }

    /// The project's menu: the engine's projects and «New project…», an action, always last.
    private var projectRow: some View {
        FormMenuRow(title: L10n.project) {
            ForEach(NewSessionProjectItem.menu(projects: projects, draft: pendingProject)) { item in
                switch item {
                case .project(let project): projectItem(project)
                case .draft(let draft): projectItem(draft.summary)
                case .separator: Divider()
                case .newProject:
                    Button(L10n.newProjectEllipsis, systemImage: "folder.badge.plus") { path = [.newProject] }
                }
            }
        } value: {
            if let project {
                ProjectIconView(project: project, size: 22)
                    .accessibilityHidden(true)
                Text(project.name)
            } else {
                Text(L10n.noProjects)
            }
        }
    }

    private func projectItem(_ project: ProjectSummary) -> some View {
        Toggle(isOn: Binding(get: { project.id == projectId }, set: { _ in choose(project: project.id) })) {
            Label {
                Text(project.name)
            } icon: {
                ProjectIconView.menuImage(for: project, in: colorScheme)
            }
        }
    }

    /// Optional: its placeholder is the name the session gets without one, as the engine gives
    /// it: a new project's, or its folder's.
    private var nameRow: some View {
        LabeledContent(L10n.newSessionName) {
            TextField(L10n.newSessionName, text: $name, prompt: Text(defaultName))
                .multilineTextAlignment(.trailing)
                .textInputAutocapitalization(.never)
                .submitLabel(.done)
                .onSubmit { if canCreate { create() } }
        }
    }

    private var defaultName: String {
        if let chosenPendingProject { return chosenPendingProject.name }
        let folder = project?.rootDirectory.map { EngineFolderPath($0).name }
        return folder.flatMap { $0.isEmpty ? nil : $0 } ?? L10n.newSessionNameOptional
    }

    private var note: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let reason = agentForm.blockReason {
                Label(reason, systemImage: "exclamationmark.circle")
            }
            if project == nil { Text(L10n.newSessionNoProjects) }
            if let chosenPendingProject {
                Text("\(L10n.newSessionInNewProject(project: chosenPendingProject.name)).")
            }
            Text(L10n.newSessionNote)
        }
    }

    /// `session.create`, or, in a project «New project…» filled in, one `project.create` with
    /// this session as its main one. A refusal keeps the sheet open, saying why, with nothing made.
    private func create() {
        guard let projectId, canCreate else { return }
        let agent = agentForm.sentAgent
        let model = agentForm.sentModel
        let draft = chosenPendingProject
        let creationId = creation.id(for: [engine.engineId?.uuidString, projectId.uuidString, name, agent?.id, model])
        isCreating = true
        failure = nil
        Task { @MainActor in
            do {
                if let draft {
                    let created = try await engine.createProject(draft.made(as: creationId), sessionName: name, agent: agent, model: model)
                    isCreating = false
                    onCreated(created.session)
                    if created.pictureRefused {
                        createdWithoutPicture = created.session
                        return
                    }
                    dismiss()
                    return
                }
                let id = try await engine.createSession(id: creationId, projectId: projectId, name: name, agent: agent, model: model)
                isCreating = false
                dismiss()
                onCreated(id)
            } catch {
                isCreating = false
                failure = SessionActionFailure.reason(for: error)
            }
        }
    }
}

/// Tells how tall a form or a list is with all it holds, its bar included: a list has no ideal
/// height of its own. The keyboard, under it, does not count.
struct MeasuredHeight: ViewModifier {
    let onChange: (CGFloat) -> Void

    func body(content: Content) -> some View {
        content
            // Nearer its bar than a list on its own.
            .contentMargins(.top, 8, for: .scrollContent)
            .onScrollGeometryChange(for: CGFloat.self) { geometry in
                (geometry.contentSize.height + geometry.contentInsets.top).rounded(.up)
            } action: { _, height in
                onChange(height)
            }
    }
}

/// A sheet as tall as its content: on the iPad a form sheet that takes its ideal height, on the
/// iPhone a detent, or the whole screen for the pages it pushes.
struct FittedSheet: ViewModifier {
    let height: CGFloat?
    let isPage: Bool
    /// A page's until it is measured: a sheet that opens on one would open with its bar alone.
    private static let unmeasuredPage: CGFloat = 760

    func body(content: Content) -> some View {
        content
            .frame(idealHeight: height ?? (isPage ? Self.unmeasuredPage : nil))
            .presentationSizing(.form.fitted(horizontal: false, vertical: true))
            .presentationDetents(height.flatMap { isPage ? nil : [.height($0)] } ?? [.large])
    }
}
