// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import KoeWire
import os
import SwiftUI
import UniformTypeIdentifiers

/// «New project» on the Mac: the name first, with the focus (the folder's until one is typed),
/// its root folder, chosen here and nowhere before, its agent and model, its colour, its icon and,
/// optionally, a picture: one chosen with «Picture…», or a logo found in the folder, offered as
/// one click and never taken on its own. What it holds and sends is the iPad's and the iPhone's
/// (`NewProjectForm`). From the sidebar the engine makes the project with its main session at
/// the root, started (`ProjectMainSession.newProject`, on the local engine through
/// `MacProjectActions.createProject`, on a remote one through `HostConnection.createProject`).
/// From «New session» (`onDraft`) nothing is made here: the project goes back to «New session»
/// as its chosen project (`ProjectDraft`), which makes it with its session as the main one.
///
/// Right before the local engine makes it (here from the sidebar, in «New session» from there),
/// it asks whether the user trusts the folder when the engine has no answer for it
/// (`FolderTrustQuestion`, `MacProjectActions.settleFolderTrust`); the engine keeps the answer and
/// tells each agent of the project's sessions, so none asks again in its terminal.
///
/// With more than one engine to create on it asks the engine first. A remote engine's folder is
/// chosen in that engine's folders (`FolderBrowserView`; this Mac's open panel only knows the
/// local one) and the project is made through its connection. On a remote engine without
/// connection it asks for nothing and explains why (`MacEngineOfflineSection`).
struct NewProjectView: View {
    @Environment(\.dismiss) private var dismiss
    var openPanels: MacOpenPanels
    /// The remote engines; nil keeps the form on the local engine alone.
    var engines: MacEngines?
    /// From «New session»: told of the project instead of making it, which «New session»
    /// does with its session.
    var onDraft: ((ProjectDraft) -> Void)?
    /// Told of the new project and its folder once the local engine created it.
    var onCreated: (UUID, URL) -> Void
    /// Told of a project a remote engine created, and of its main session.
    var onRemoteCreated: ((EngineProjectRef, UUID) -> Void)?
    /// «More agents…»: Settings › Agents; nil leaves it out.
    var onShowAgents: (() -> Void)?

    /// The engine the project is created on: `MacEngines.localKey` or a remote engine's key.
    @State private var engineKey: UUID
    /// Set by «New session» with a remote engine chosen: no picker here.
    private let fixedEngine: UUID?
    @State private var form: NewProjectForm
    /// The remote engine's folders, while they are open.
    @State private var browser: FolderBrowser?
    @FocusState private var nameFocused: Bool
    /// The file of the picture chosen: its logo is no longer offered.
    @State private var pictureSource: URL?
    @State private var suggestion: URL?
    @State private var isCreating = false
    @State private var failure: String?
    /// The project sent last: «Create» again without a change is the same one.
    @State private var sent: ProjectDraft?
    /// «Do you trust this folder?», right before the project is made.
    @State private var trust = FolderTrustQuestion()

    /// `engine` fixes the engine; `startEngine` is the one a picker starts on (the selected
    /// session's), else the local one.
    init(openPanels: MacOpenPanels, engines: MacEngines? = nil, engine: UUID? = nil,
         startEngine: UUID? = nil, form: NewProjectForm? = nil, onDraft: ((ProjectDraft) -> Void)? = nil,
         onShowAgents: (() -> Void)? = nil,
         onCreated: @escaping (UUID, URL) -> Void,
         onRemoteCreated: ((EngineProjectRef, UUID) -> Void)? = nil) {
        self.openPanels = openPanels
        self.engines = engines
        self.onDraft = onDraft
        self.onCreated = onCreated
        self.onRemoteCreated = onRemoteCreated
        self.onShowAgents = onShowAgents
        self.fixedEngine = engine
        // A fixed engine stays even offline, explaining why; a picker starts on the selected
        // session's engine while it is listed, connected or not.
        let listed = engines?.createEngines(localName: openPanels.actions.localEngineDisplayName)
        self._engineKey = State(initialValue: engine ?? listed?.initial(selected: startEngine) ?? MacEngines.localKey)
        self._form = State(initialValue: form ?? NewProjectForm())
    }

    private var canCreate: Bool {
        // «New session» says there whether its session can start.
        !isCreating && form.isComplete(connected: isConnected) && (onDraft != nil || agentForm.blockReason == nil)
    }

    /// The project's folder on this Mac.
    private var root: URL? {
        isRemote ? nil : form.folder.map { URL(fileURLWithPath: $0, isDirectory: true) }
    }

    private var isConnected: Bool {
        isEngineAvailable && (!isRemote || connection?.isConnected == true)
    }

    private var isRemote: Bool { engineKey != MacEngines.localKey }
    private var connection: HostConnection? { isRemote ? engines?.connection(for: engineKey) : nil }

    private var createEngines: MacCreateEngines {
        engines?.createEngines(localName: openPanels.actions.localEngineDisplayName) ?? MacCreateEngines(groups: MacSidebarGroups(
            local: nil, remotes: [], registry: []))
    }

    /// Whether a project can be made on the chosen engine: the local one, or a connected
    /// remote one. A remote one that is not asks for nothing and explains why.
    private var isEngineAvailable: Bool {
        engines == nil || createEngines.isAvailable(engineKey)
    }

    private var showsEnginePicker: Bool { fixedEngine == nil && createEngines.showsPicker }

    // MARK: Agent

    private var agents: SessionAgents {
        isRemote ? connection?.sessionAgents ?? SessionAgents() : openPanels.actions.sessionAgents
    }

    private var agentForm: SessionAgentForm {
        SessionAgentForm(agents: agents, selection: form.agent)
    }

    /// «More agents…»: Settings › Agents, the local engine's.
    private var offersMoreAgents: Bool {
        onShowAgents != nil && !isRemote && !agents.choices.isEmpty
    }

    /// «More agents…»: the form closes and Settings › Agents opens.
    private func showAgents() {
        dismiss()
        onShowAgents?()
    }

    var body: some View {
        VStack(spacing: 0) {
            Text(L10n.newProject)
                .font(.title3.weight(.semibold))
                .padding(.top, 24)
                .padding(.bottom, 20)

            VStack(alignment: .leading, spacing: 14) {
                let choices = createEngines
                if onDraft != nil {
                    // From «New session»: «Continue» goes back there, and «Create» makes both.
                    note(L10n.newProjectForSessionNote)
                }
                if showsEnginePicker {
                    field(L10n.engineFallbackName) {
                        Picker(L10n.engineFallbackName, selection: $engineKey) {
                            ForEach(choices.choices) { choice in
                                Text(choice.name).lineLimit(1).tag(choice.id)
                            }
                        }
                        .labelsHidden()
                        .pickerStyle(.menu)
                        .accessibilityLabel(L10n.engineFallbackName)
                    }
                }
                if isEngineAvailable {
                    field(L10n.projectName) {
                        TextField("", text: Binding(get: { form.name }, set: form.type(name:)), prompt: Text(L10n.projectName))
                            .textFieldStyle(.roundedBorder)
                            .focused($nameFocused)
                    }
                    field(L10n.newProjectFolder) { folderRow }
                    field(L10n.agent) {
                        AgentChoicePicker(form: agentForm, selection: $form.agent,
                                          onMoreAgents: offersMoreAgents ? { showAgents() } : nil)
                    }
                    if !agentForm.modelOptions.isEmpty {
                        field(L10n.usageModel) { ModelChoicePicker(form: agentForm, selection: $form.agent) }
                    }
                    note(L10n.projectAgentNote)
                    field(L10n.projectColor) {
                        ProjectColorSwatches(selected: form.color, size: 26, choose: form.choose(color:))
                    }
                    field(L10n.projectIcon) {
                        ProjectIconGrid(selected: form.icon, color: form.color, isDimmed: form.picture != nil,
                                        columns: 10, size: 30) { icon in
                            form.choose(icon: icon)
                            pictureSource = nil
                        }
                    }
                    field(L10n.newProjectPicture) { pictureRow }
                } else if let engines, let offline = engines.offlineEngine(engineKey) {
                    MacEngineOfflineSection(engine: offline, engines: engines, showsPicker: showsEnginePicker)
                }
                if let failure {
                    Label(failure, systemImage: "exclamationmark.triangle.fill")
                        .font(.caption)
                        .foregroundStyle(.orange)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .padding(.horizontal, 24)
            .padding(.bottom, 20)

            Divider()

            HStack {
                Button(L10n.cancel) { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Spacer()
                if isCreating {
                    ProgressView().controlSize(.small)
                }
                Button(onDraft == nil ? L10n.create : L10n.newProjectContinue, action: create)
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canCreate)
            }
            .padding(20)
        }
        .frame(width: 440)
        .fixedSize(horizontal: false, vertical: true)
        // Not busy while the question waits: the alert's buttons answer it.
        .disabled(isCreating && !trust.isAsking)
        .folderTrustAlert(trust)
        .sheet(isPresented: Binding(get: { browser != nil }, set: { if !$0 { browser = nil } })) {
            if let browser {
                FolderBrowserSheet(browser: browser, onUse: { use(folder: $0, of: browser) }, onCancel: { self.browser = nil })
            }
        }
        // The name has the focus, as it comes first.
        .defaultFocus($nameFocused, true)
        .onAppear { nameFocused = true }
        // The colour the engine would give, once there is an engine to ask.
        .task(id: "\(engineKey) \(isConnected)") {
            guard isConnected else { return }
            if !isRemote {
                await form.loadColor(from: openPanels.actions.projectActions.engineProvider)
            } else if let connection {
                await form.loadColor(from: connection.engineProvider)
            }
        }
        .onChange(of: engineKey) { _, _ in
            form.changeEngine()
            suggestion = nil
            failure = nil
        }
        // A forgotten engine sends the form back to the local one; one that loses its
        // connection stays, explaining why, until it is back.
        .onChange(of: createEngines) { _, choices in
            guard fixedEngine == nil, !choices.contains(engineKey) else { return }
            engineKey = choices.initial(selected: engineKey)
        }
    }

    private func use(folder: String, of browser: FolderBrowser) {
        form.choose(folder: folder, shown: browser.shown(folder))
        self.browser = nil
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.caption)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }

    private func field<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title)
                .font(.subheadline.weight(.medium))
                .foregroundStyle(.secondary)
            content()
        }
    }

    /// The folder chosen and «Choose…»: this Mac's open panel, or a remote engine's folders.
    private var folderRow: some View {
        HStack(spacing: 10) {
            HStack(spacing: 8) {
                if let folder = form.shownFolder {
                    Image(systemName: "folder.fill").foregroundStyle(.secondary)
                    Text(folder).lineLimit(1).truncationMode(.middle)
                } else {
                    Text(L10n.selectFolder).foregroundStyle(.tertiary)
                }
                Spacer()
            }
            .padding(.horizontal, 10)
            .frame(height: 28)
            .background(RoundedRectangle(cornerRadius: 6).fill(Color(nsColor: .controlBackgroundColor))
                .strokeBorder(Color(nsColor: .separatorColor), lineWidth: 0.5))
            .help(form.folder ?? "")

            Button(L10n.choose, action: chooseFolder)
        }
    }

    private var pictureRow: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                thumbnail
                Button(form.picture == nil ? L10n.projectPictureSelect : L10n.projectPictureChange, action: choosePicture)
                if !isRemote, let suggestion, suggestion != pictureSource {
                    Button(L10n.newProjectUseImage(file: suggestion.lastPathComponent)) { usePicture(suggestion) }
                        .help(suggestion.tildeAbbreviatedPath)
                }
                Spacer()
                if form.picture != nil {
                    Button(L10n.projectPictureRemove) {
                        form.removePicture()
                        pictureSource = nil
                    }
                }
            }
            if let problem = form.pictureProblem {
                AgentChoicePicker.reasonLabel(problem)
            }
            note(L10n.projectPictureNote)
        }
    }

    @ViewBuilder
    private var thumbnail: some View {
        if let picture = form.picture, let image = NSImage(data: picture) {
            Image(nsImage: image)
                .resizable()
                .scaledToFit()
                .frame(width: 28, height: 28)
                .clipShape(RoundedRectangle(cornerRadius: 6))
        } else {
            RoundedRectangle(cornerRadius: 6)
                .fill(Color.secondary.opacity(0.15))
                .frame(width: 28, height: 28)
                .overlay(Image(systemName: "photo").font(.caption).foregroundStyle(.secondary))
        }
    }

    // MARK: Actions

    private func chooseFolder() {
        if isRemote {
            guard let connection else { return }
            let projects = engines?.remoteProjects(of: engineKey) ?? []
            browser = FolderBrowser(engine: connection.engineProvider) { id in projects.first { $0.id == id }?.name }
            return
        }
        let panel = NSOpenPanel()
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = true
        panel.prompt = L10n.choose
        panel.message = L10n.selectNewProjectFolder
        guard panel.runModal() == .OK, let url = panel.url else { return }
        form.choose(folder: url.standardizedFileURL.path, shown: url.tildeAbbreviatedPath)
        suggestion = ProjectLogoFinder.logo(in: url)
    }

    private func choosePicture() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        panel.allowedContentTypes = [.image]
        panel.directoryURL = root
        guard panel.runModal() == .OK, let url = panel.url else { return }
        usePicture(url)
    }

    private func usePicture(_ url: URL) {
        form.choose(picture: try? Data(contentsOf: url))
        if form.pictureProblem == nil { pictureSource = url }
    }

    private func create() {
        if let onDraft { return handBack(to: onDraft) }
        if isRemote { return createRemote() }
        guard let root, let draft = form.draft(agents: agents)?.resuming(sent), canCreate else { return }
        sent = draft
        isCreating = true
        failure = nil
        Task { @MainActor in
            // The folder's trust is asked, when the engine has no answer for it, right before the
            // one `project.create`, so before the main session starts (`settleFolderTrust`).
            let id = await openPanels.actions.projectActions.createProject(draft, askTrust: { await trust.ask($0) })
            isCreating = false
            guard let id else {
                // Said here, with the form still open, rather than behind it.
                failure = openPanels.actions.actionFailure?.message
                openPanels.actions.actionFailure = nil
                return
            }
            onCreated(id, root)
            dismiss()
        }
    }

    /// From «New session»: the project as it was filled in, for «New session» to make with its
    /// session. Nothing goes to the engine yet, so nothing is asked about its folder: «New
    /// session»'s «Create» asks it.
    private func handBack(to onDraft: (ProjectDraft) -> Void) {
        guard canCreate, let draft = form.draft(agents: agents) else { return }
        onDraft(draft)
        dismiss()
    }

    /// `project.create` on the chosen remote engine, then its picture; the main session the
    /// engine made and started with it opens. A refused picture leaves the project made.
    private func createRemote() {
        guard let connection, canCreate, let draft = form.draft(agents: agents)?.resuming(sent) else { return }
        sent = draft
        let engine = engineKey
        isCreating = true
        failure = nil
        Task { @MainActor in
            let projectId: UUID
            let mainSession: UUID
            do {
                let created = try await connection.createProject(id: draft.id, name: draft.name, folder: draft.rootDirectory, color: draft.color,
                                                                 icon: draft.icon, agent: draft.agent, model: draft.model)
                projectId = created.project
                mainSession = created.mainSession
            } catch {
                isCreating = false
                failure = SessionActionFailure.reason(for: error)
                return
            }
            if let picture = draft.picture {
                do {
                    try await connection.setProjectImage(projectId, data: picture)
                } catch {
                    Logger.engine.error("project.set_image failed: \(String(describing: error), privacy: .public)")
                }
            }
            isCreating = false
            dismiss()
            onRemoteCreated?(EngineProjectRef(engine: engine, project: projectId), mainSession)
        }
    }
}

/// A remote engine's folders, as this Mac's open panel shows its own.
struct FolderBrowserSheet: View {
    let browser: FolderBrowser
    let onUse: (String) -> Void
    let onCancel: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            Text(L10n.newProjectFolder)
                .font(.title3.weight(.semibold))
                .padding(.top, 20)
                .padding(.bottom, 8)
            FolderBrowserView(browser: browser, onNewFolder: onUse)
                .listStyle(.inset)
            Divider()
            HStack {
                Button(L10n.cancel, action: onCancel)
                    .keyboardShortcut(.cancelAction)
                Spacer()
                Button(L10n.folderUse) {
                    if let folder = browser.listing?.path { onUse(folder) }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(!browser.canUse)
            }
            .padding(20)
        }
        .frame(width: 440, height: 480)
    }
}

/// A logo in a project's folder, to offer as its picture: `logo`, `icon` or `favicon` at the
/// root or in the usual asset folders, else the largest image of an app icon set.
nonisolated enum ProjectLogoFinder {
    static let names = ["logo", "icon", "favicon", "app-icon", "appicon"]
    static let extensions = ["png", "jpg", "jpeg", "gif", "ico", "icns"]
    static let folders = ["", "assets", "public", "static", "images", "img", "resources", "docs", ".github", "src/assets"]
    /// Folders never searched for an app icon set: dependencies and build output.
    static let skipped: Set<String> = ["node_modules", ".git", "build", "DerivedData", "Pods", "dist", ".build", "target"]

    static func logo(in root: URL) -> URL? {
        let files = FileManager.default
        for folder in folders {
            let base = folder.isEmpty ? root : root.appendingPathComponent(folder, isDirectory: true)
            for name in names {
                for ext in extensions {
                    let candidate = base.appendingPathComponent("\(name).\(ext)")
                    if files.fileExists(atPath: candidate.path) { return candidate }
                }
            }
        }
        return appIcon(in: root)
    }

    /// How many entries the search for an app icon set looks at, so a huge folder does not
    /// hold the form up.
    static let searchLimit = 20_000

    /// The largest PNG of an `AppIcon.appiconset`, searched a few levels deep.
    private static func appIcon(in root: URL) -> URL? {
        guard let walker = FileManager.default.enumerator(
            at: root, includingPropertiesForKeys: [.isDirectoryKey, .fileSizeKey],
            options: [.skipsHiddenFiles, .skipsPackageDescendants]) else { return nil }
        var best: (url: URL, size: Int)?
        var seen = 0
        for case let url as URL in walker {
            seen += 1
            if seen > searchLimit { break }
            if walker.level > 6 || skipped.contains(url.lastPathComponent) {
                walker.skipDescendants()
                continue
            }
            guard url.pathExtension.lowercased() == "png",
                  url.deletingLastPathComponent().lastPathComponent == "AppIcon.appiconset",
                  let size = try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize else { continue }
            if size > (best?.size ?? 0) { best = (url, size) }
        }
        return best?.url
    }
}
