// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The session's islands in the centre of the bar above it, on the Mac (its window's toolbar) and
// the iPad (the detail's navigation bar), as Xcode's: the session's title, then the capsule of the
// focused panel (`PanelIsland`, the common table `../assets/panel-layout/island.json`): its grey
// mark with two panels or more, the tab's own actions (the agent's view and clear context, the
// shell's «Cerrar terminal», the page's «Cerrar la página») and «Cerrar panel». Each island is a capsule of the system's glass (Liquid
// Glass, `glassEffect`). The title's content is each app's: its parts open their menus in the
// platform's way. The desktop app draws the same row
// (desktop/packages/sessions/src/chat/AgentActions.tsx).

import SwiftUI
#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// How the agent of a session is seen: its chat or its terminal.
enum SessionViewChoice: Equatable {
    case chat
    case terminal
}

/// The agent's view button: it points at the view the agent does not show (the terminal from the
/// chat, the chat from the terminal).
struct SessionViewToggle: Equatable {
    /// Where pressing goes, the icon drawn.
    let destination: SessionViewChoice
    let isEnabled: Bool

    /// `showsChat` is the view the agent shows (a chat-only agent always its chat).
    init(showsChat: Bool, hasTerminal: Bool) {
        destination = showsChat ? .terminal : .chat
        isEnabled = destination == .chat || hasTerminal
    }

    /// Its tooltip and accessibility label: where it goes, or why it cannot go there.
    func help(hasTerminal: Bool) -> String {
        switch destination {
        case .chat: L10n.viewChat
        case .terminal: hasTerminal ? L10n.viewTerminal : L10n.chatOnlyHelp
        }
    }
}

/// The islands together, in the bar's centre: the title, then the capsule of the focused panel
/// (`PanelIsland`), as Xcode's pairs of buttons, each island of the system's glass, apart, at the
/// bar's height. A focused panel with nothing of its own (Files alone) has no capsule.
struct SessionIslands<Title: View>: View {
    let actions: SessionIslandActions
    @ViewBuilder let title: () -> Title

    /// An item's height in the bar: a toolbar item's on macOS 26, a navigation bar's touch target
    /// on the iPad.
    static var height: CGFloat {
        #if os(macOS)
        36
        #else
        44
        #endif
    }

    var body: some View {
        // Shapes closer than the container's spacing would melt into one: the islands stay apart.
        GlassEffectContainer(spacing: 4) {
            HStack(spacing: 10) {
                // The title's parts are pressed apart and pad themselves.
                title()
                    .padding(.horizontal, 4)
                    .frame(height: Self.height)
                    .glassEffect(.regular, in: .capsule)
                if actions.island.hasCapsule {
                    SessionIslandCapsule(actions: actions)
                        .padding(.horizontal, 2)
                        .frame(height: Self.height)
                        .glassEffect(.regular, in: .capsule)
                }
            }
        }
    }
}

/// What the island after the title acts on: the focused panel of the session shown, local or on
/// another engine.
struct SessionIslandActions {
    let observed: ObservedSession
    /// The focused panel's island (`PanelIsland`): its tab, the grey mark, its own actions and
    /// «Cerrar panel». A remote session on the Mac has one panel: the agent's or the shell's.
    let island: PanelIsland
    let onClear: () -> Void
    /// Asks the engine for the user's Chat/Terminal choice: true takes the agent's terminal to this
    /// device, false lets it go.
    let sendAgentTerminalChoice: (Bool) -> Void
    /// «Cerrar terminal», once the user confirmed it: the shell closes in the engine and its panel
    /// with it (`PanelLayoutStore.closeTerminal`).
    var onCloseTerminal: () -> Void = {}
    /// «Cerrar la página»: the page closes and leaves the layout (`PanelLayoutStore.closeWebPage`).
    var onCloseWebPage: () -> Void = {}
    /// «Cerrar panel»: the focused panel closes (`SessionPanelAction.closeFocusedPanel`).
    var onClosePanel: () -> Void = {}
    /// The engine is reachable: otherwise nothing here can act.
    var isEnabled = true

    /// The focused panel's tab, the one the island acts on.
    var focusedTab: SessionTab { island.tab }

    /// Clear context can act: the engine reachable and the session able to take a prompt.
    @MainActor var canClear: Bool { isEnabled && observed.canSpeak }

    /// The user's Chat/Terminal button: the session shows the choice at once
    /// (`ObservedSession.chooseAgentTerminal`) and the engine hears it.
    @MainActor func chooseAgentTerminal(_ terminal: Bool) {
        withAnimation(.easeInOut(duration: 0.2)) { observed.chooseAgentTerminal(terminal) }
        sendAgentTerminalChoice(terminal)
    }
}

/// What the capsule draws, in order.
enum SessionIslandItem: Hashable {
    /// The focused panel's grey mark: not a button, and hidden from VoiceOver.
    case mark(SessionTab)
    /// One of the tab's own actions.
    case action(IslandTabAction)
    /// «Cerrar panel».
    case closePanel
}

extension PanelIsland {
    /// The capsule's items, in order: the mark, the tab's actions, «Cerrar panel».
    var items: [SessionIslandItem] {
        (icon.map { [.mark($0)] } ?? []) + actions.map { .action($0) } + (closePanel ? [.closePanel] : [])
    }
}

/// The focused panel's capsule: its grey mark with two panels or more (not a button, and not read
/// by VoiceOver: the tab bar names the panel), the tab's own actions with a thin line between
/// them, and «Cerrar panel» last.
struct SessionIslandCapsule: View {
    let actions: SessionIslandActions
    @State private var confirmingCloseTerminal = false

    /// A button's width inside the capsule.
    static var buttonWidth: CGFloat {
        #if os(macOS)
        38
        #else
        44
        #endif
    }

    var body: some View {
        let items = actions.island.items
        HStack(spacing: 0) {
            ForEach(Array(items.enumerated()), id: \.element) { index, item in
                // A thin line between two buttons; the mark stands apart without one.
                if index > 0, items[index - 1] != .mark(actions.island.tab) {
                    Divider()
                        .frame(height: 16)
                }
                switch item {
                case .mark(let tab):
                    Image(systemName: tab.icon)
                        .font(.system(size: SessionViewIcon.pointSize - 2))
                        .foregroundStyle(.secondary)
                        .frame(width: Self.buttonWidth - 8)
                        .accessibilityHidden(true)
                case .action(let action):
                    button(for: action)
                case .closePanel:
                    closeButton(help: L10n.tabContextClosePanel, identifier: "close-panel",
                                action: actions.onClosePanel)
                }
            }
        }
        .confirmationDialog(L10n.closeTerminal, isPresented: $confirmingCloseTerminal) {
            Button(L10n.close, role: .destructive) {
                // After the dialog has gone: the capsule that holds it changes with the focus.
                DispatchQueue.main.async {
                    withAnimation(.easeInOut(duration: 0.2)) { actions.onCloseTerminal() }
                }
            }
            Button(L10n.cancel, role: .cancel) {}
        } message: {
            Text(L10n.closeTerminalConfirm)
        }
    }

    @ViewBuilder
    private func button(for action: IslandTabAction) -> some View {
        switch action {
        case .view:
            let observed = actions.observed
            let hasTerminal = observed.hasAgentTerminal
            let toggle = SessionViewToggle(showsChat: observed.showsChat, hasTerminal: hasTerminal)
            let help = toggle.help(hasTerminal: hasTerminal)
            Button {
                actions.chooseAgentTerminal(toggle.destination == .terminal)
            } label: {
                SessionViewIcon(view: toggle.destination)
            }
            .buttonStyle(SessionPairButtonStyle())
            .help(help)
            .accessibilityLabel(help)
            .accessibilityIdentifier("session-view")
            .disabled(!actions.isEnabled || !toggle.isEnabled)
        case .clear:
            Button(action: actions.onClear) {
                Image(systemName: "arrow.counterclockwise")
                    .font(.system(size: SessionViewIcon.pointSize))
            }
            .buttonStyle(SessionPairButtonStyle())
            .help(L10n.clearContext)
            .accessibilityLabel(L10n.clearContext)
            .accessibilityIdentifier("clear-context")
            .disabled(!actions.canClear)
        case .closeTerminal:
            closeButton(help: L10n.closeTerminal, identifier: "close-terminal") { confirmingCloseTerminal = true }
                .disabled(!actions.isEnabled)
        case .closeWebPage:
            closeButton(help: L10n.webClose, identifier: "close-web-page", action: actions.onCloseWebPage)
        }
    }

    private func closeButton(help: String, identifier: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: "xmark")
                .font(.system(size: SessionViewIcon.pointSize - 2, weight: .medium))
        }
        .buttonStyle(SessionPairButtonStyle())
        .help(help)
        .accessibilityLabel(help)
        .accessibilityIdentifier(identifier)
    }
}

/// A button of the pair: its symbol alone, a rounded fill under the pointer and a deeper one
/// while pressed, inside the capsule's glass.
struct SessionPairButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        SessionPairButton(configuration: configuration)
    }

    private struct SessionPairButton: View {
        let configuration: ButtonStyleConfiguration
        @Environment(\.isEnabled) private var isEnabled
        @State private var hovering = false

        var body: some View {
            configuration.label
                .foregroundStyle(isEnabled ? .primary : .tertiary)
                .frame(width: SessionIslandCapsule.buttonWidth, height: SessionIslands<EmptyView>.height - 6)
                .background {
                    Capsule().fill(.primary.opacity(fill))
                }
                .contentShape(Capsule())
                .onHover { hovering = $0 }
        }

        private var fill: Double {
            guard isEnabled else { return 0 }
            return configuration.isPressed ? 0.16 : (hovering ? 0.08 : 0)
        }
    }
}

/// The icon of a view: the chat's bubble, or the bare prompt «›_» for the terminal at the
/// bubble's size.
struct SessionViewIcon: View {
    let view: SessionViewChoice

    /// The symbols' size in the pair: a toolbar's on the Mac, a navigation bar's on the iPad.
    static var pointSize: CGFloat {
        #if os(macOS)
        15
        #else
        17
        #endif
    }

    var body: some View {
        switch view {
        case .chat:
            Image(systemName: "bubble.left")
                .font(.system(size: Self.pointSize))
        case .terminal:
            #if os(macOS)
            Image(nsImage: Self.promptImage(size: Self.bubbleSize))
            #else
            Image(uiImage: Self.promptImage(size: Self.bubbleSize))
            #endif
        }
    }

    /// The bare prompt «›_» in a box of `size`, y down: SF has only the prompt inside a window
    /// (`apple.terminal`), which the session's tab rail keeps for the project's terminal.
    static func strokePrompt(in context: CGContext, size: CGSize) {
        let w = size.width, h = size.height
        context.setLineWidth(1.4)
        context.setLineCap(.round)
        context.setLineJoin(.round)
        context.setStrokeColor(CGColor(gray: 0, alpha: 1))
        context.move(to: CGPoint(x: w * 0.14, y: h * 0.22))
        context.addLine(to: CGPoint(x: w * 0.46, y: h * 0.5))
        context.addLine(to: CGPoint(x: w * 0.14, y: h * 0.78))
        context.move(to: CGPoint(x: w * 0.56, y: h * 0.8))
        context.addLine(to: CGPoint(x: w * 0.9, y: h * 0.8))
        context.strokePath()
    }

    /// The prompt's box: the chat bubble's size at the pair's point size, never smaller than the
    /// prompt needs.
    private static func promptSide(_ size: CGSize) -> CGSize {
        CGSize(width: max(size.width, 14), height: max(size.height, 13))
    }

    #if os(macOS)
    /// The chat bubble's size at the pair's point size, which the prompt takes.
    static var bubbleSize: NSSize {
        let configuration = NSImage.SymbolConfiguration(pointSize: pointSize, weight: .regular)
        return NSImage(systemSymbolName: "bubble.left", accessibilityDescription: nil)?
            .withSymbolConfiguration(configuration)?.size ?? NSSize(width: 18, height: 16)
    }

    /// The prompt at the chat bubble's size, a template image like a symbol's.
    static func promptImage(size: NSSize) -> NSImage {
        let image = NSImage(size: promptSide(size), flipped: true) { rect in
            guard let context = NSGraphicsContext.current?.cgContext else { return false }
            strokePrompt(in: context, size: rect.size)
            return true
        }
        image.isTemplate = true
        image.accessibilityDescription = L10n.sessionViewTerminal
        return image
    }
    #else
    /// The chat bubble's size at the pair's point size, which the prompt takes.
    static var bubbleSize: CGSize {
        let configuration = UIImage.SymbolConfiguration(pointSize: pointSize, weight: .regular)
        return UIImage(systemName: "bubble.left", withConfiguration: configuration)?.size
            ?? CGSize(width: 20, height: 18)
    }

    /// The prompt at the chat bubble's size, a template image like a symbol's.
    static func promptImage(size: CGSize) -> UIImage {
        let image = UIGraphicsImageRenderer(size: promptSide(size)).image { renderer in
            strokePrompt(in: renderer.cgContext, size: renderer.format.bounds.size)
        }.withRenderingMode(.alwaysTemplate)
        image.accessibilityLabel = L10n.sessionViewTerminal
        return image
    }
    #endif
}
