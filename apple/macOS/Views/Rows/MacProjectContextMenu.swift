// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Mac's menu of a project, with its dialogs: its row's context menu, and the same actions in
// the popover of the project's part of the window's title; and the project appearance menu
// shared with the Contexto tab.

import SwiftUI
import AppKit
import UniformTypeIdentifiers

/// Where a project's menu shows.
enum MacProjectMenuPlacement {
    /// Its sidebar row's context menu.
    case contextMenu
    /// The popover of the project's part of the window's title, «Nueva sesión» in the project
    /// first (the sidebar's + inside a project).
    case title(newSession: () -> Void)
}

extension View {
    /// The Mac's menu of a project: appearance, root folder and delete, with their dialogs, as
    /// its sidebar row's context menu or behind the title's project.
    func macProjectContextMenu(project: ProjectSummary, openPanels: MacOpenPanels,
                               placement: MacProjectMenuPlacement = .contextMenu) -> some View {
        modifier(MacProjectContextMenu(project: project, openPanels: openPanels, placement: placement))
    }
}

/// «Nueva sesión» in a project, as the sidebar's + inside it: the project title's first action.
struct MacNewSessionInProjectButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Label(L10n.newSession, systemImage: "plus")
        }
    }
}

private struct MacProjectContextMenu: ViewModifier {
    let project: ProjectSummary
    var openPanels: MacOpenPanels
    let placement: MacProjectMenuPlacement

    @State private var showingDeleteConfirm = false
    @State private var showingRenameDialog = false
    @State private var showingImagePicker = false
    @State private var rootError: String?
    @State private var newName = ""
    @State private var iconPicker = ProjectIconPickerPresenter()
    @State private var iconAnchor = ProjectIconPickerAnchor()

    func body(content: Content) -> some View {
        content
            .background {
                // The row's whole cell, as its hover fills it: the picker's top is on its top.
                Color.clear
                    .projectIconPickerAnchor(iconAnchor)
                    .padding(.horizontal, -ProjectIconPickerRing.horizontalOutset)
                    .padding(.vertical, -ProjectIconPickerRing.verticalOutset)
            }
            .overlay {
                if iconPicker.isOpen {
                    ProjectIconPickerRing()
                }
            }
            .onDisappear { iconPicker.close() }
            #if DEBUG
            .onReceive(NotificationCenter.default.publisher(for: ProjectIconPickerPresenter.openForCaptures)) { note in
                if note.object as? UUID == project.id { openIconPicker() }
            }
            #endif
            .modifier(PlacedProjectMenu(placement: placement) {
                ProjectAppearanceMenuItems(
                    project: project,
                    openPanels: openPanels,
                    onRename: {
                        newName = project.name
                        showingRenameDialog = true
                    },
                    onChooseIcon: openIconPicker
                )

                Button {
                    chooseRootFolder()
                } label: {
                    Label(
                        project.rootDirectory.map { "\(L10n.projectRootFolder) \(URL(fileURLWithPath: $0).tildeAbbreviatedPath)" }
                            ?? L10n.projectRootFolder,
                        systemImage: "folder.badge.gearshape"
                    )
                }

                Divider()

                Button(role: .destructive, action: { showingDeleteConfirm = true }) {
                    Label(L10n.deleteProject, systemImage: "trash")
                }
            })
            .confirmationDialog(L10n.deleteProject, isPresented: $showingDeleteConfirm) {
                Button(L10n.deleteProjectAndSessions, role: .destructive) {
                    openPanels.actions.projectActions.deleteProject(project, deleteSessions: true)
                }
                Button(L10n.deleteProjectKeepSessions, role: .destructive) {
                    openPanels.actions.projectActions.deleteProject(project, deleteSessions: false)
                }
                Button(L10n.cancel, role: .cancel) {}
            } message: {
                Text(L10n.deleteProjectConfirm)
            }
            .alert(L10n.projectRootChangeFailed, isPresented: Binding(
                get: { rootError != nil },
                set: { if !$0 { rootError = nil } }
            )) {
                Button(L10n.close, role: .cancel) {}
            } message: {
                Text(rootError ?? "")
            }
            .projectRenameAlert(isPresented: $showingRenameDialog, name: $newName, project: project, openPanels: openPanels)
            .projectImageImporter(isPresented: $showingImagePicker, project: project, openPanels: openPanels)
    }

    private func openIconPicker() {
        // From its row, past the sidebar; from the title, beside it.
        let pastSidebar = if case .contextMenu = placement { true } else { false }
        iconPicker.open(beside: iconAnchor, pastSidebar: pastSidebar, state: ProjectIconPickerState(project: project)) {
            openPanels.actions.projectActions.applyIconChoice($0, to: project) { showingImagePicker = true }
        }
    }

    private func chooseRootFolder() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.allowsMultipleSelection = false
        panel.canCreateDirectories = true
        panel.prompt = L10n.choose
        panel.message = L10n.selectProjectRootFolder
        if let root = project.rootDirectory {
            panel.directoryURL = URL(fileURLWithPath: root)
        }
        guard panel.runModal() == .OK, let url = panel.url else { return }
        if let main = openPanels.sidebar.mainSession(of: project), openPanels.runningSession(for: main) != nil {
            rootError = L10n.projectRootMainSessionRunning
            return
        }
        Task {
            do {
                try await openPanels.actions.projectActions.setProjectRoot(project, directory: url)
            } catch {
                rootError = error.localizedDescription
            }
        }
    }
}

/// Aggregated status dot of a project: the most urgent colour of its running
/// sessions, green while none has state yet. Observes those sessions, so
/// their events redraw the dot and not the row.
/// Puts a project's menu where `placement` says: `content`'s context menu, or the popover of
/// the title's part that `content` is, «Nueva sesión» first. Only actions: the sidebar is where
/// to go to another project.
private struct PlacedProjectMenu<Items: View>: ViewModifier {
    private var engine = SessionViewEngine()
    let placement: MacProjectMenuPlacement
    @ViewBuilder let items: () -> Items

    func body(content: Content) -> some View {
        switch placement {
        case .contextMenu:
            content.contextMenu { items().disabled(!engine.isConnected) }
        case .title(let newSession):
            content.macTitlePart(.project, help: L10n.projectActions) {
                MacNewSessionInProjectButton(action: newSession)
                Divider()
                items()
            }
        }
    }
}

struct ProjectStatusDot: View {
    let engine: EnginePresentation
    /// Every session of the project, running or not: any of their rows may have the bell.
    let sessions: [ObservedSession]
    let running: [ObservedSession]

    var body: some View {
        ProjectStatusIndicators(color: running.isEmpty ? nil : color,
                                bell: EngineWaitingBoard.shared.bell(of: sessions))
    }

    /// The most urgent state of the running sessions.
    private var color: Color {
        guard engine.liveState.isConnected else { return engine.sessionStatusColor(.gray).color }
        let colorNames = running.filter(\.hasSnapshot).map(\.statusColorName)
        return SessionStatusAggregator.aggregate(colorNames: colorNames) ?? .green
    }
}

// MARK: - Project appearance editing

/// Rename, color, icon and agent entries for a project's menus: the sidebar row's
/// context menu and the Contexto tab header. «Icon…» opens the icon picker
/// (`ProjectIconPickerView`, with «Custom image…» and «Remove custom image»),
/// a popover, since a system menu holds only rows. The rename alert, the image
/// picker and the icon picker belong to the host view (`projectRenameAlert`,
/// `projectImageImporter`, `ProjectIconPickerPresenter`): menu content does not
/// stay alive to present them.
struct ProjectAppearanceMenuItems: View {
    let project: ProjectSummary
    var openPanels: MacOpenPanels
    var onRename: () -> Void
    var onChooseIcon: () -> Void

    var body: some View {
        Button(action: onRename) {
            Label(L10n.renameProject, systemImage: "pencil")
        }

        // Colors as a palette, like Finder's tags
        Menu {
            Picker(selection: Binding(
                get: { project.projectColor },
                set: { newColor in
                    if newColor != project.projectColor {
                        openPanels.actions.projectActions.changeProjectColor(project, newColor: newColor)
                    }
                }
            )) {
                ForEach(ProjectColor.allCases, id: \.self) { projectColor in
                    Image(systemName: "circle.fill")
                        .tint(projectColor.color)
                        .tag(projectColor)
                }
            } label: {
                EmptyView()
            }
            .pickerStyle(.palette)
        } label: {
            Label(L10n.projectColor, systemImage: "paintpalette")
        }
        .macPopoverSubmenu()

        Button(action: onChooseIcon) {
            Label(L10n.projectIconChoose, systemImage: "square.grid.2x2")
        }

        if openPanels.engineHost?.hasWelcomed == true {
            ProjectAgentMenu(project: project, openPanels: openPanels)
        }
    }
}

/// The accent ring the Mac draws around the row a context menu acts on, kept while the icon
/// picker that menu opened is open: around the row's whole cell, as its hover fills it.
struct ProjectIconPickerRing: View {
    static let horizontalOutset: CGFloat = 6
    static let verticalOutset: CGFloat = 3

    var body: some View {
        RoundedRectangle(cornerRadius: 8)
            .strokeBorder(Color.accentColor, lineWidth: 2)
            .padding(.horizontal, -Self.horizontalOutset)
            .padding(.vertical, -Self.verticalOutset)
            .allowsHitTesting(false)
    }
}

extension ProjectIconPickerState {
    /// The picker for `project` of the Mac's own engine, which takes `project.update` and
    /// `project.set_image`: every icon and the picture's entries. No icon is marked while a picture
    /// stands for it, nor for a symbol the list does not have.
    init(project: ProjectSummary) {
        let hasPicture = project.customIconData != nil
        self.init(current: hasPicture ? nil : ProjectIcon(rawValue: project.icon), offersIcons: true,
                  offersPicture: true, hasPicture: hasPicture)
    }
}

extension ProjectIconPickerChoice {
    /// Whether choosing this icon changes `project`: another icon, or the same one while a picture
    /// stands for it (choosing it drops the picture).
    func changesIcon(of project: ProjectSummary) -> Bool {
        guard case .icon(let icon) = self else { return false }
        return icon.rawValue != project.icon || project.customIconData != nil
    }
}

extension MacProjectActions {
    /// What a choice of the icon picker does to `project`; «Custom image…» asks the host to show
    /// its file picker (`choosePicture`).
    func applyIconChoice(_ choice: ProjectIconPickerChoice, to project: ProjectSummary, choosePicture: () -> Void) {
        switch choice {
        case .icon(let icon):
            if choice.changesIcon(of: project) { changeProjectIcon(project, newIcon: icon) }
        case .picture:
            choosePicture()
        case .removePicture:
            removeProjectPicture(project)
        }
    }
}

extension View {
    func projectRenameAlert(isPresented: Binding<Bool>, name: Binding<String>, project: ProjectSummary, openPanels: MacOpenPanels) -> some View {
        alert(L10n.renameProject, isPresented: isPresented) {
            TextField(L10n.newName, text: name)
            Button(L10n.rename) {
                let newName = name.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines)
                if !newName.isEmpty, newName != project.name {
                    openPanels.actions.projectActions.renameProject(project, newName: newName)
                }
            }
            Button(L10n.cancel, role: .cancel) {}
        }
    }

    func projectImageImporter(isPresented: Binding<Bool>, project: ProjectSummary, openPanels: MacOpenPanels) -> some View {
        fileImporter(
            isPresented: isPresented,
            allowedContentTypes: [.image],
            allowsMultipleSelection: false
        ) { result in
            if case .success(let urls) = result, let url = urls.first {
                // The app is not sandboxed: a false here does not mean the file is unreadable.
                let scoped = url.startAccessingSecurityScopedResource()
                defer { if scoped { url.stopAccessingSecurityScopedResource() } }
                openPanels.actions.projectActions.setProjectImage(project, from: url)
            }
        }
    }
}
