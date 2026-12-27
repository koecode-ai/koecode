// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The title's two parts, the project and the session, each pressed apart and opening its
// actions in a popover under it with its arrow, as Xcode's scheme and destination do.

import SwiftUI

/// Which part of the title: the project (its icon and name) or the session (its name, ▾).
enum MacTitlePart: String, CaseIterable {
    case project
    case session

    #if DEBUG
    /// Opens a title part's popover for the window captures (`object`: the part's raw value),
    /// which cannot press a SwiftUI button on the capture machine's screen.
    static let openForCaptures = Notification.Name("MacTitlePart.openForCaptures")
    #endif
}

extension View {
    /// The view as one part of the title, a button that opens `menu` in a popover under it,
    /// its arrow pointing at the part, marked while the popover is open.
    func macTitlePart<Menu: View>(_ part: MacTitlePart, help: String,
                                  @ViewBuilder menu: @escaping () -> Menu) -> some View {
        modifier(MacTitlePartModifier(part: part, help: help, menu: menu))
    }
}

extension EnvironmentValues {
    @Entry var macMenuOnline = true
}

private struct MacTitlePartModifier<Menu: View>: ViewModifier {
    let part: MacTitlePart
    let help: String
    @ViewBuilder let menu: () -> Menu

    @Environment(\.macMenuOnline) private var online
    @State private var isOpen = false

    func body(content: Content) -> some View {
        Button {
            isOpen.toggle()
        } label: {
            content
                .lineLimit(1)
                .truncationMode(.tail)
                .padding(.horizontal, 8)
                .frame(minWidth: 28, maxWidth: part == .project ? 140 : 230)
                .fixedSize(horizontal: true, vertical: false)
                .frame(height: MacTitlePartModifier.height)
                .background {
                    // The open part is marked inside the island, as Xcode marks the one it opened.
                    if isOpen {
                        Capsule().fill(.quaternary)
                    }
                }
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .help(help)
        .accessibilityLabel(help)
        .popover(isPresented: $isOpen, arrowEdge: .bottom) {
            MacPopoverMenu { menu().disabled(!online) }
        }
        #if DEBUG
        .onReceive(NotificationCenter.default.publisher(for: MacTitlePart.openForCaptures)) { note in
            isOpen = note.object as? String == part.rawValue
        }
        #endif
    }

    /// A part's height inside its island.
    static var height: CGFloat { 28 }
}

/// A menu's items in a popover: rows the width of the widest, as the system's menu draws them
/// (its highlight, the shortcut at the trailing edge; a submenu's row, `macPopoverSubmenu`,
/// opens it under itself). Choosing a row closes the popover before it acts, so its dialog
/// shows over the window.
struct MacPopoverMenu<Content: View>: View {
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            content()
        }
        .buttonStyle(MacPopoverMenuRowStyle())
        .labelStyle(MacPopoverMenuLabelStyle())
        .environment(\.inMacPopoverMenu, true)
        .padding(5)
        .frame(minWidth: 200)
        .fixedSize()
    }
}

extension View {
    /// The shortcut a popover's row writes at its trailing edge, as a menu item does.
    func macPopoverMenuShortcut(_ shortcut: String?) -> some View {
        environment(\.macPopoverMenuShortcut, shortcut)
    }

    /// A submenu (a `Menu`) of a menu that may show in a popover: there, a row that opens it
    /// under itself, ending with a chevron; in a system menu, the system's submenu.
    func macPopoverSubmenu() -> some View {
        modifier(MacPopoverSubmenu())
    }
}

extension EnvironmentValues {
    @Entry var macPopoverMenuShortcut: String?
    @Entry var inMacPopoverMenu = false
}

/// A submenu's row in a popover: the label in the row's place, without the button's bezel or
/// focus ring, the pointer's highlight and a chevron at its end.
private struct MacPopoverSubmenu: ViewModifier {
    @Environment(\.inMacPopoverMenu) private var inPopover
    @State private var isHovered = false

    func body(content: Content) -> some View {
        if inPopover {
            content
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                // The popover's first control would take the focus, ringed, as it opens.
                .focusable(false)
                .focusEffectDisabled()
                .tint(.primary)
                .padding(.horizontal, 8)
                .frame(height: 24)
                .frame(maxWidth: .infinity, alignment: .leading)
                .overlay(alignment: .trailing) {
                    Image(systemName: "chevron.right")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                        .padding(.trailing, 8)
                        .allowsHitTesting(false)
                }
                .background {
                    if isHovered {
                        RoundedRectangle(cornerRadius: 5).fill(.quaternary)
                    }
                }
                .contentShape(Rectangle())
                .onHover { isHovered = $0 }
        } else {
            content
        }
    }
}

/// An item's icon in its column and its title, as in a menu.
private struct MacPopoverMenuLabelStyle: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(spacing: 6) {
            configuration.icon
                .frame(width: 16)
            configuration.title
        }
    }
}

/// A menu row: the accent fill and white text under the pointer, red for a destructive one,
/// dimmed while disabled.
private struct MacPopoverMenuRowStyle: PrimitiveButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        MacPopoverMenuRow(configuration: configuration)
    }
}

private struct MacPopoverMenuRow: View {
    let configuration: PrimitiveButtonStyleConfiguration

    @Environment(\.isEnabled) private var isEnabled
    @Environment(\.dismiss) private var dismiss
    @Environment(\.macPopoverMenuShortcut) private var shortcut
    @State private var isHovered = false

    private var lit: Bool { isHovered && isEnabled }

    var body: some View {
        HStack(spacing: 16) {
            configuration.label
                .frame(maxWidth: .infinity, alignment: .leading)
            if let shortcut {
                Text(shortcut)
                    .foregroundStyle(lit ? AnyShapeStyle(.white.opacity(0.8)) : AnyShapeStyle(.secondary))
            }
        }
        .foregroundStyle(foreground)
        .padding(.horizontal, 8)
        .frame(height: 24)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background {
            if lit {
                RoundedRectangle(cornerRadius: 5).fill(Color.accentColor)
            }
        }
        .contentShape(Rectangle())
        .onHover { isHovered = $0 }
        .onTapGesture {
            guard isEnabled else { return }
            dismiss()
            // After the popover goes, so a dialog the action opens shows over the window.
            DispatchQueue.main.async { configuration.trigger() }
        }
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
        .accessibilityAction { if isEnabled { configuration.trigger() } }
    }

    private var foreground: AnyShapeStyle {
        if !isEnabled { return AnyShapeStyle(.tertiary) }
        if lit { return AnyShapeStyle(.white) }
        return configuration.role == .destructive ? AnyShapeStyle(.red) : AnyShapeStyle(.primary)
    }
}
