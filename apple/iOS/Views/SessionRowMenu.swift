// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The menu of a session on the iPhone and iPad: its row's long-press menu, and on the iPad the
// menu of the session's part of the title. The actions that apply to the session's state, each one
// KoeWire rpc. Delete asks first, with the session's name, and a delete the engine refuses shows
// the Mac's alert.

import KoeWire
import SwiftUI

/// What a row's menu offers, from the session's state (the same rules as Android's list).
struct SessionRowActions: Equatable {
    var start = false
    var close = false
    var clear = false
    var delete = true
    /// «Koe, look after it» / «I'll look after it»: only on a running session, not Koe.
    var koeFootprint: KoeFootprintAction?

    init(isRunning: Bool, isOrchestrator: Bool, hasKoeFootprint: Bool = false) {
        koeFootprint = KoeFootprintAction(isOrchestrator: isOrchestrator, isRunning: isRunning,
                                          hasFootprint: hasKoeFootprint)
        start = !isRunning
        close = isRunning
        clear = isRunning
        // Koe's session is the engine's own; it is not deleted from a list.
        delete = !isOrchestrator
    }
}

/// Where a session's menu shows.
enum SessionMenuPlacement {
    /// Its row's long-press menu.
    case contextMenu
    /// The session's part of the iPad's title: the part is the menu's button.
    case title
}

private struct SessionRowMenu: ViewModifier {
    let sessionId: UUID
    let name: String
    let actions: SessionRowActions
    let host: HostConnection
    let placement: SessionMenuPlacement

    @Environment(iOSServices.self) private var services
    @Environment(AppState.self) private var appState
    @State private var renaming = false
    @State private var newName = ""
    @State private var confirmsDelete = false
    @State private var failure: SessionActionFailure?

    func body(content: Content) -> some View {
        placed(content)
            .alert(L10n.renameSession, isPresented: $renaming) {
                TextField(L10n.newName, text: $newName)
                Button(L10n.rename) {
                    let value = newName.trimmingCharacters(in: .whitespacesAndNewlines)
                    Task {
                        do { try await host.renameSession(sessionId, to: value) }
                        catch { failure = SessionActionFailure(title: L10n.renameSession, error: error) }
                    }
                }.disabled(newName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                Button(L10n.cancel, role: .cancel) {}
            }
            .confirmationDialog(L10n.deleteSession, isPresented: $confirmsDelete, titleVisibility: .visible) {
                Button(L10n.delete, role: .destructive) { delete() }
                Button(L10n.cancel, role: .cancel) {}
            } message: {
                Text(L10n.deleteSessionConfirmNamed(name: name))
            }
            .alert(failure?.title ?? "",
                   isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } }),
                   presenting: failure) { _ in
                Button(L10n.ok) { failure = nil }
            } message: { failure in
                Text(failure.message)
            }
    }

    @ViewBuilder
    private func placed(_ content: Content) -> some View {
        switch placement {
        case .contextMenu:
            content.contextMenu { items.disabled(!services.activeHost.isConnected(session: sessionId)) }
        case .title:
            content.titlePartMenu(help: L10n.sessionActions) { items.disabled(!services.activeHost.isConnected(session: sessionId)) }
        }
    }

    @ViewBuilder
    private var items: some View {
        if appState.sessions[sessionId]?.isOrchestrator == false,
           !appState.projects.contains(where: { $0.mainSessionId == sessionId }) {
            Button {
                newName = name
                renaming = true
            } label: {
                Label(L10n.renameSession, systemImage: "pencil")
            }
        }
        if actions.start {
            Button { host.startSession(sessionId) } label: {
                Label(L10n.sessionStart, systemImage: "play")
            }
        }
        if actions.close {
            Button { host.closeSession(sessionId) } label: {
                Label(L10n.closeSession, systemImage: "stop")
            }
        }
        if actions.clear {
            Button { host.clearSession(sessionId) } label: {
                Label(L10n.clearContext, systemImage: "eraser")
            }
        }
        if let footprint = actions.koeFootprint {
            KoeFootprintMenuButton(action: footprint) { setKoeFootprint(footprint) }
        }
        if actions.delete {
            Divider()
            Button(role: .destructive) { confirmsDelete = true } label: {
                Label(L10n.deleteSession, systemImage: "trash")
            }
        }
    }

    private func setKoeFootprint(_ action: KoeFootprintAction) {
        Task { @MainActor in
            do {
                try await host.setKoeFootprint(sessionId, koe: action.givesToKoe)
            } catch {
                failure = SessionActionFailure(title: L10n.koeFootprintFailed, error: error)
            }
        }
    }

    private func delete() {
        let title = L10n.sessionDeleteFailedTitle(name: name)
        Task { @MainActor in
            do {
                try await host.deleteSessionConfirmed(sessionId)
                // Its panels on this device go with it.
                services.panelLayouts.remove(sessionId)
            } catch {
                failure = SessionActionFailure(title: title, error: error)
            }
        }
    }
}

extension View {
    /// The session's menu: start, close, clear, Koe's footprint and delete, as they apply, as its
    /// row's long-press menu or behind the iPad's title.
    func sessionRowMenu(sessionId: UUID, name: String, actions: SessionRowActions,
                        host: HostConnection, placement: SessionMenuPlacement = .contextMenu) -> some View {
        modifier(SessionRowMenu(sessionId: sessionId, name: name, actions: actions, host: host,
                                placement: placement))
    }
}
