// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Mac's menu of a session, with its dialogs: its row's context menu, and the same actions
// in the popover of the session's part of the window's title.

import KoeWire
import SwiftUI

/// Where a session's menu shows.
enum MacSessionMenuPlacement {
    /// Its row's context menu.
    case contextMenu
    /// The popover of the session's part of the window's title: the part is its button, and
    /// «Cerrar sesión» shows the Window menu's shortcut.
    case title

    var isTitle: Bool {
        if case .title = self { true } else { false }
    }

    /// The Window menu's «Cerrar sesión», as its title's row writes it.
    static let closeShortcut = "⌃Q"
}

/// One entry of a session's menu on the Mac, in the menu's order: what decides which ones a
/// session offers, for its row's menu and its title's.
enum MacSessionMenuEntry: Equatable {
    case start
    case rename
    case koeFootprint(KoeFootprintAction)
    case makeMain
    case duplicate
    case moveToProject
    case close
    case clear
    case delete

    /// What no menu offers on Koe, the local one nor another engine's: it is always Koe, and its
    /// engine always has it. It can be closed, and its context cleared.
    private static func isOffered(_ entry: MacSessionMenuEntry, onOrchestrator isOrchestrator: Bool) -> Bool {
        !isOrchestrator || (entry != .rename && entry != .delete)
    }

    /// A local session's: rename, Koe's footprint, make main (at its project's root), duplicate
    /// and move (not Koe, which lives outside projects; a main session belongs to its project;
    /// `canMove` is whether its engine moves sessions), close while it runs, then clear and delete (not a project's main session). Koe's, without
    /// what `isOffered` takes out.
    static func local(isOrchestrator: Bool, isRunning: Bool, footprint: KoeFootprintAction?,
                      canBecomeMain: Bool, isMain: Bool, canMove: Bool) -> [MacSessionMenuEntry] {
        var entries: [MacSessionMenuEntry] = [.rename]
        if let footprint { entries.append(.koeFootprint(footprint)) }
        if canBecomeMain { entries.append(.makeMain) }
        if !isOrchestrator { entries.append(.duplicate) }
        if canMove, !isOrchestrator, !isMain { entries.append(.moveToProject) }
        if isRunning { entries.append(.close) }
        entries.append(.clear)
        if !isMain { entries.append(.delete) }
        return entries.filter { isOffered($0, onOrchestrator: isOrchestrator) }
    }

    /// A remote session's, sent to its engine: start while stopped, Koe's footprint, rename,
    /// move as a local one's, close while it runs, then clear and delete (not a project's main
    /// session). A remote Koe's,
    /// without what `isOffered` takes out; its own menu goes before them.
    static func remote(isOrchestrator: Bool, isRunning: Bool, footprint: KoeFootprintAction?,
                       isMain: Bool, canMove: Bool) -> [MacSessionMenuEntry] {
        var entries: [MacSessionMenuEntry] = []
        if !isRunning { entries.append(.start) }
        if let footprint { entries.append(.koeFootprint(footprint)) }
        entries.append(.rename)
        if canMove, !isOrchestrator, !isMain { entries.append(.moveToProject) }
        if isRunning { entries.append(.close) }
        entries.append(.clear)
        if !isMain { entries.append(.delete) }
        return entries.filter { isOffered($0, onOrchestrator: isOrchestrator) }
    }
}

extension Array where Element == MacSessionMenuEntry {
    /// The footprint's entry, «Llévala tú, Koe» or «La llevo yo», if the menu has it.
    var koeFootprint: KoeFootprintAction? {
        for case .koeFootprint(let action) in self { return action }
        return nil
    }
}

extension View {
    /// The Mac's menu of a session: rename, main session, duplicate, move, close, clear and
    /// delete, with their dialogs, as its sidebar row's context menu or behind the title.
    func macSessionContextMenu(
        config: SessionSnapshot,
        isRunning: Bool,
        observed: ObservedSession,
        openPanels: MacOpenPanels,
        placement: MacSessionMenuPlacement = .contextMenu
    ) -> some View {
        modifier(MacSessionContextMenu(config: config, isRunning: isRunning, observed: observed,
                                       openPanels: openPanels, placement: placement))
    }
}

/// Puts a session's menu where `placement` says: `content`'s context menu, or the popover of
/// the title's part that `content` is. Only actions: the sidebar is where to go to another
/// session.
private struct PlacedSessionMenu<Items: View>: ViewModifier {
    let placement: MacSessionMenuPlacement
    @ViewBuilder let items: () -> Items

    func body(content: Content) -> some View {
        switch placement {
        case .contextMenu:
            content.contextMenu { items() }
        case .title:
            content.macTitlePart(.session, help: L10n.sessionActions) { items() }
        }
    }
}

extension View {
    /// «Cerrar sesión» writing the Window menu's ⌃Q, where the menu is the title's.
    func closeSessionShortcut(in placement: MacSessionMenuPlacement) -> some View {
        macPopoverMenuShortcut(placement.isTitle ? MacSessionMenuPlacement.closeShortcut : nil)
    }
}

extension View {
    /// The context menu of a remote engine's session row: «Hecho», start, rename, move, close,
    /// clear and delete, each sent to that engine. None while the engine is offline. A remote Koe's
    /// starts with Koe's menu («Pausar a Koe» and «Lo que hizo Koe»), as its band's «⋯».
    func macRemoteSessionContextMenu(
        config: SessionSnapshot,
        mainOf projectId: UUID?,
        isRunning: Bool,
        isEnabled: Bool,
        observed: ObservedSession,
        engines: MacEngines,
        placement: MacSessionMenuPlacement = .contextMenu
    ) -> some View {
        modifier(MacRemoteSessionContextMenu(config: config, mainOf: projectId, isRunning: isRunning,
                                             isEnabled: isEnabled, observed: observed, engines: engines,
                                             placement: placement))
    }
}

extension MacEngines {
    /// A remote Koe's menu: its engine's pause and log.
    func koeMenu(ofSession sessionId: UUID, openLog: @escaping () -> Void) -> KoeMenuEntries {
        let decisions = decisionSource(engine: engine(ofSession: sessionId))
        return KoeMenuEntries(isPaused: decisions?.koePaused,
                              setPaused: decisions.map { source in { source.setKoePaused($0) } },
                              openLog: openLog)
    }
}

/// «Mover a proyecto»: none or one of the projects of the session's engine, its own ticked.
private struct MoveToProjectMenu: View {
    let projects: [ProjectSummary]
    let current: UUID?
    let move: (UUID?) -> Void

    var body: some View {
        Menu {
            Button { move(nil) } label: {
                HStack {
                    Text(L10n.none)
                    if current == nil {
                        Image(systemName: "checkmark")
                    }
                }
            }

            if !projects.isEmpty {
                Divider()
            }

            ForEach(projects) { project in
                Button { move(project.id) } label: {
                    HStack {
                        Image(systemName: "folder.fill")
                            .foregroundStyle(project.projectColor.color)
                        Text(project.name)
                        if current == project.id {
                            Image(systemName: "checkmark")
                        }
                    }
                }
            }
        } label: {
            Label(L10n.moveToProject, systemImage: "folder")
        }
        .macPopoverSubmenu()
    }
}

private struct MacRemoteSessionContextMenu: ViewModifier {
    let config: SessionSnapshot
    /// The project this row is the main session of: its name is the project's, and it goes
    /// with the project, so it is not deleted on its own.
    let mainOf: UUID?
    let isRunning: Bool
    let isEnabled: Bool
    let observed: ObservedSession
    let engines: MacEngines
    let placement: MacSessionMenuPlacement

    @State private var showingDeleteConfirm = false
    @State private var showingCloseConfirm = false
    @State private var showingRenameDialog = false
    @State private var newName = ""
    @State private var showingLog = false
    @State private var actionFailure: SessionActionFailure?

    /// «Koe, look after it» / «I'll look after it», while the session runs on a
    /// connected engine; never on Koe.
    private var koeFootprint: KoeFootprintAction? {
        guard engines.connectedRoute(ofSession: config.id) != nil else { return nil }
        return KoeFootprintAction(isOrchestrator: config.isOrchestrator, isRunning: isRunning,
                                  hasFootprint: observed.hasKoeFootprint)
    }

    private func setKoeFootprint(_ action: KoeFootprintAction) {
        guard let connection = engines.connectedRoute(ofSession: config.id) else { return }
        Task { @MainActor in
            do {
                try await connection.setKoeFootprint(config.id, koe: action.givesToKoe)
            } catch {
                actionFailure = SessionActionFailure(title: L10n.koeFootprintFailed, error: error)
            }
        }
    }

    private func move(to projectId: UUID?) {
        guard let connection = engines.connectedRoute(ofSession: config.id) else { return }
        Task { @MainActor in
            do {
                try await connection.moveSession(config.id, toProject: projectId)
            } catch {
                actionFailure = SessionActionFailure(title: L10n.moveToProject, error: error)
            }
        }
    }

    private var koeMenu: KoeMenuEntries? {
        guard config.isOrchestrator else { return nil }
        return engines.koeMenu(ofSession: config.id) { showingLog = true }
    }

    func body(content: Content) -> some View {
        content
            .modifier(PlacedSessionMenu(placement: placement) {
                if isEnabled || placement.isTitle {
                    menu.disabled(!isEnabled)
                }
            })
            .confirmationDialog(L10n.deleteSession, isPresented: $showingDeleteConfirm) {
                Button(L10n.delete, role: .destructive) {
                    engines.deleteSession(config.id)
                }
                Button(L10n.cancel, role: .cancel) {}
            } message: {
                Text(L10n.deleteSessionConfirmNamed(name: config.name))
            }
            .closeSessionConfirmation(isPresented: $showingCloseConfirm) {
                engines.closeSession(config.id)
            }
            .sheet(isPresented: $showingLog) {
                MacAutonomyLogSheet(remoteEngine: engines.engine(ofSession: config.id))
            }
            .alert(L10n.renameSession, isPresented: $showingRenameDialog) {
                TextField(L10n.newName, text: $newName)
                Button(L10n.rename) {
                    Task {
                        do { try await engines.renameSession(config.id, mainOf: mainOf, to: newName) }
                        catch { actionFailure = SessionActionFailure(title: L10n.renameSession, error: error) }
                    }
                }
                Button(L10n.cancel, role: .cancel) {}
            }
            .alert(actionFailure?.title ?? "",
                   isPresented: Binding(get: { actionFailure != nil }, set: { if !$0 { actionFailure = nil } }),
                   presenting: actionFailure) { _ in
            } message: { failure in
                Text(failure.message)
            }
    }

    private var entries: [MacSessionMenuEntry] {
        MacSessionMenuEntry.remote(isOrchestrator: config.isOrchestrator, isRunning: isRunning, footprint: koeFootprint,
                                   isMain: mainOf != nil,
                                   canMove: engines.connectedRoute(ofSession: config.id)?.offersSessionMove == true)
    }

    @ViewBuilder
    private var menu: some View {
        let entries = entries
        if entries.contains(.start) {
            Button {
                engines.startSession(config.id)
            } label: {
                Label(L10n.sessionStart, systemImage: "play")
            }
        }

        // Koe's menu: that engine's pause and log.
        if let koeMenu {
            KoeMenuContent(entries: koeMenu)
        }

        if let koeFootprint = entries.koeFootprint {
            KoeFootprintMenuButton(action: koeFootprint) { setKoeFootprint(koeFootprint) }
        }

        if entries.contains(.rename), mainOf != nil || engines.connectedRoute(ofSession: config.id) != nil {
            Button {
                newName = config.name
                showingRenameDialog = true
            } label: {
                Label(L10n.renameSession, systemImage: "pencil")
            }
        }

        if entries.contains(.moveToProject) {
            MoveToProjectMenu(projects: engines.remoteProjects(of: engines.engine(ofSession: config.id)), current: config.projectId, move: move)
        }

        if entries.contains(.close) {
            Button {
                if observed.isWorking {
                    showingCloseConfirm = true
                } else {
                    engines.closeSession(config.id)
                }
            } label: {
                Label(L10n.closeSession, systemImage: "xmark.circle")
            }
            .closeSessionShortcut(in: placement)
        }

        Divider()

        ClearContextMenuButton(observed: observed) {
            engines.clearSession(config.id)
        }

        if entries.contains(.delete) {
            Button(role: .destructive) {
                showingDeleteConfirm = true
            } label: {
                Label(L10n.deleteSession, systemImage: "trash")
            }
        }
    }
}

/// Only the menu's own views read `observed` (`ClearContextMenuButton`), so
/// an event of the session redraws them and not the row.
private struct MacSessionContextMenu: ViewModifier {
    private var engine = SessionViewEngine()
    let config: SessionSnapshot
    let isRunning: Bool
    let observed: ObservedSession
    var openPanels: MacOpenPanels
    let placement: MacSessionMenuPlacement

    @State private var showingDeleteConfirm = false
    @State private var showingCloseConfirm = false
    @State private var showingRenameDialog = false
    @State private var showingDuplicateSheet = false
    @State private var newName = ""

    /// The project this row is the main session of: it goes with the project,
    /// so it cannot be moved, deleted or repointed on its own.
    private var mainOf: ProjectSummary? {
        openPanels.sidebar.project(mainOf: config)
    }

    /// A session at its project's root can take over as the main one.
    private var canBecomeMain: Bool {
        guard mainOf == nil, let projectId = config.projectId,
              let root = openPanels.sidebar.projects.first(where: { $0.id == projectId })?.rootDirectory else { return false }
        return config.workingDirectory.standardizedFileURL.path == URL(fileURLWithPath: root).standardizedFileURL.path
    }

    func body(content: Content) -> some View {
        content
            .modifier(PlacedSessionMenu(placement: placement) { menu.disabled(!engine.isConnected) })
            .confirmationDialog(L10n.deleteSession, isPresented: $showingDeleteConfirm) {
                Button(L10n.delete, role: .destructive) {
                    openPanels.actions.deleteSession(config)
                }
                Button(L10n.cancel, role: .cancel) {}
            } message: {
                Text(L10n.deleteSessionConfirmNamed(name: config.name))
            }
            .closeSessionConfirmation(isPresented: $showingCloseConfirm) {
                if let running = openPanels.runningSession(for: config) {
                    openPanels.closeSession(running)
                }
            }
            .alert(L10n.renameSession, isPresented: $showingRenameDialog) {
                TextField(L10n.newName, text: $newName)
                Button(L10n.rename) {
                    if !newName.isEmpty {
                        openPanels.actions.renameSession(config, newName: newName)
                    }
                }
                Button(L10n.cancel, role: .cancel) {}
            }
            .sheet(isPresented: $showingDuplicateSheet) {
                NewSessionView(openPanels: openPanels, duplicateFrom: config) { newConfig, agent, model in
                    openPanels.actions.createSession(config: newConfig, agent: agent, model: model)
                }
            }
    }

    private var entries: [MacSessionMenuEntry] {
        MacSessionMenuEntry.local(isOrchestrator: config.isOrchestrator, isRunning: isRunning,
                                  footprint: KoeFootprintAction(isOrchestrator: config.isOrchestrator, isRunning: isRunning,
                                                                hasFootprint: observed.hasKoeFootprint),
                                  canBecomeMain: canBecomeMain, isMain: mainOf != nil,
                                  canMove: openPanels.engineHost?.offersSessionMove == true)
    }

    @ViewBuilder
    private var menu: some View {
        let entries = entries
        if entries.contains(.rename), mainOf != nil || openPanels.engineHost?.hasWelcomed == true {
            Button(action: {
                newName = config.name
                showingRenameDialog = true
            }) {
                Label(L10n.renameSession, systemImage: "pencil")
            }
        }

        if let footprint = entries.koeFootprint {
            KoeFootprintMenuButton(action: footprint) {
                openPanels.actions.setKoeFootprint(sessionId: config.id, koe: footprint.givesToKoe)
            }
        }

        if entries.contains(.makeMain) {
            Button {
                openPanels.actions.projectActions.makeMainSession(config)
            } label: {
                Label(L10n.makeMainSession, systemImage: "star")
            }
        }

        if entries.contains(.duplicate) {
            Button(action: {
                showingDuplicateSheet = true
            }) {
                Label(L10n.duplicateSession, systemImage: "doc.on.doc")
            }
        }

        if entries.contains(.moveToProject) {
            MoveToProjectMenu(projects: openPanels.sidebar.projects, current: config.projectId) {
                openPanels.actions.moveSession(config.id, toProject: $0)
            }
        }

        if entries.contains(.close) {
            Button(action: {
                if observed.isWorking {
                    showingCloseConfirm = true
                } else if let running = openPanels.runningSession(for: config) {
                    openPanels.closeSession(running)
                }
            }) {
                Label(L10n.closeSession, systemImage: "xmark.circle")
            }
            .closeSessionShortcut(in: placement)
        }

        Divider()

        ClearContextMenuButton(observed: observed) {
            openPanels.actions.clearSession(config.id)
        }

        if entries.contains(.delete) {
            Button(role: .destructive, action: { showingDeleteConfirm = true }) {
                Label(L10n.deleteSession, systemImage: "trash")
            }
        }
    }
}

/// Bell and status dot of a sidebar session row, observing the session.
struct SessionStatusDot: View {
    let engine: EnginePresentation
    let observed: ObservedSession
    let isRunning: Bool

    var body: some View {
        SessionStatusIndicators(
            isRunning: isRunning || engine.notice != nil,
            statusColor: engine.sessionStatusColor(observed.sessionStatusColor).color,
            bell: EngineWaitingBoard.shared.bell(of: [observed]),
            statusText: engine.notice?.title ?? (isRunning ? observed.phaseText : nil)
        )
    }
}

/// "Clear context" of a session's context menu, enabled while the session
/// can take a prompt.
struct ClearContextMenuButton: View {
    let observed: ObservedSession
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Label(L10n.clearContext, systemImage: "arrow.counterclockwise")
        }
        .disabled(!observed.canSpeak)
    }
}
