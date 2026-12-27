// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The iPad's title island of the session shown, as the Mac's: its project and its session, each
// a button that opens its actions in a popover under it. The islands around it are Shared/Views/SessionIslands.swift.

import SwiftUI

/// The title of the session shown, with the avatar beside two independent menus: the project
/// name, whose popover holds «Nueva sesión» in it, «›», and the session (its name, ▾), whose popover
/// holds its sidebar row's menu. Koe, and a session outside any project, have the session's part alone.
struct IPadSessionTitleMenu: View {
    @Environment(iOSServices.self) private var services
    @Environment(\.workNoticeAction) private var action
    let title: SessionTitleData
    let session: ObservedSession
    /// The session's own engine, which its menu acts on.
    let host: HostConnection
    /// «Nueva sesión» in the project, as the sidebar's + inside it.
    let newSession: (UUID) -> Void

    var body: some View {
        HStack(spacing: 2) {
            if let id = host.engineId {
                let project = services.appState.projects.first { $0.id == title.projectId }
                SessionAvatar(size: .pad, project: project, isKoe: title.isKoe,
                              sessionColor: session.sessionStatusColor, engine: host.presentation,
                              actions: action.actions(id: id, name: services.engineName(id)))
                    .fixedSize()
            }
            if let name = title.projectName, let projectId = title.projectId {
                Text(name).foregroundStyle(.secondary)
                    .titlePartMenu(help: L10n.projectActions) {
                        Button { newSession(projectId) } label: {
                            Label(L10n.newSession, systemImage: "plus")
                        }
                        .disabled(!host.isConnected)
                    }
                SessionTitleSeparator()
            }
            SessionTitleNameLabel(session: title, showsChevron: true, showsKoeIcon: false)
                .sessionRowMenu(sessionId: title.id, name: title.name, actions: actions, host: host,
                                placement: .title)
                .accessibilityLabel(title.name)
                .accessibilityValue(host.presentation.liveState.isConnected ? session.phaseText : "")
        }
        // New menus for each session: their dialogs' state is the session's.
        .id(title.id)
    }

    private var actions: SessionRowActions {
        SessionRowActions(isRunning: session.isRunning, isOrchestrator: session.isOrchestrator,
                          hasKoeFootprint: session.hasKoeFootprint)
    }
}

extension View {
    /// The view as one part of the title: a button that opens `menu` in a popover under it, its
    /// arrow pointing at the part, as the Mac's title does. Not the system's menu: on iPadOS 26 a
    /// menu opens over the control it comes from, out of its glass, and here that is the island,
    /// which it would cover whole.
    func titlePartMenu<Items: View>(help: String, @ViewBuilder menu: @escaping () -> Items) -> some View {
        modifier(TitlePartMenu(help: help, menu: menu))
    }
}

struct TitlePartMenu<Items: View>: ViewModifier {
    let help: String
    @ViewBuilder let menu: () -> Items

    @State private var isOpen = false
    #if DEBUG
    @Environment(\.workPopover) private var workPopover
    #endif

    /// A part's height inside its island, as the Mac's part inside its own.
    static var height: CGFloat { SessionIslands<EmptyView>.height }

    func body(content: Content) -> some View {
        Button {
            isOpen = true
        } label: {
            content
                .lineLimit(1)
                .padding(.horizontal, 8)
                .frame(minWidth: 44, minHeight: Self.height)
                .background {
                    // The open part is marked inside the island, as the Mac marks it.
                    if isOpen {
                        Capsule().fill(.quaternary)
                    }
                }
                .contentShape(Rectangle())
        }
        // The title's own colours, not the tint of a button.
        .buttonStyle(.plain)
        #if DEBUG
        .task {
            if workPopover == .menu && help == L10n.sessionActions { isOpen = true }
        }
        #endif
        .help(help)
        .accessibilityLabel(help)
        .popover(isPresented: $isOpen, attachmentAnchor: .rect(.bounds), arrowEdge: .top) {
            TitlePartPopoverMenu { menu() }
                .presentationCompactAdaptation(.popover)
        }
    }
}

/// A menu's items in the part's popover, drawn as the system's menu draws them: rows of a
/// touch's height, the icon before the title, red for a destructive one. Choosing a row closes
/// the popover before it acts, so a dialog it opens shows over the window.
private struct TitlePartPopoverMenu<Content: View>: View {
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            content()
        }
        .buttonStyle(TitlePartMenuRowStyle())
        .labelStyle(TitlePartMenuLabelStyle())
        .padding(8)
        .frame(minWidth: 240)
        .fixedSize()
    }
}

/// An item's icon in its column, then its title, as in the system's menu.
private struct TitlePartMenuLabelStyle: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 12) {
            configuration.icon
                .frame(width: 24)
            configuration.title
        }
    }
}

/// A row: it closes the popover, then acts.
private struct TitlePartMenuRowStyle: PrimitiveButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        TitlePartMenuRow(configuration: configuration)
    }
}

private struct TitlePartMenuRow: View {
    let configuration: PrimitiveButtonStyleConfiguration

    @Environment(\.dismiss) private var dismiss

    var body: some View {
        Button(role: configuration.role) {
            dismiss()
            // After the popover goes, so a dialog the action opens shows over the window.
            DispatchQueue.main.async { configuration.trigger() }
        } label: {
            configuration.label
        }
        .buttonStyle(TitlePartMenuRowLook())
    }
}

/// A row's look: its fill while pressed or under the pointer, dimmed while disabled.
private struct TitlePartMenuRowLook: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        TitlePartMenuRowBody(configuration: configuration)
    }
}

private struct TitlePartMenuRowBody: View {
    let configuration: ButtonStyleConfiguration

    @Environment(\.isEnabled) private var isEnabled

    var body: some View {
        configuration.label
            .font(.body)
            .foregroundStyle(foreground)
            .padding(.horizontal, 12)
            .frame(height: 44)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background {
                if configuration.isPressed && isEnabled {
                    RoundedRectangle(cornerRadius: 12).fill(.quaternary)
                }
            }
            .contentShape(RoundedRectangle(cornerRadius: 12))
            .hoverEffect(.highlight)
    }

    private var foreground: AnyShapeStyle {
        if !isEnabled { return AnyShapeStyle(.tertiary) }
        return configuration.role == .destructive ? AnyShapeStyle(.red) : AnyShapeStyle(.primary)
    }
}
