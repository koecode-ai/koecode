// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Vertical toolbar for navigating within a session, 44 pt wide, on the Mac and the iPad.

import SwiftUI

public struct SharedSessionTabBar: View {
    @Binding var selectedTab: SessionTab
    /// The tabs the session's other panels show, accented.
    var secondaryTabs: Set<SessionTab> = []
    var hiddenTabs: Set<SessionTab> = []
    var badgeCounts: [SessionTab: Int] = [:]
    /// Badge color per tab; a tab without one takes the default of `SharedTabButton`.
    var badgeColors: [SessionTab: Color] = [:]
    /// The session's panels, which each tab's menu is about (`SessionPanels.menu`). Without them
    /// the tabs have no menu.
    var panels: SessionPanels? = nil
    /// A ⌘-click on a tab (`toggleBeside`) or an entry of its menu.
    var onPanelAction: ((SessionPanelAction) -> Void)? = nil
    var onDebugTapped: (() -> Void)? = nil
    var isDebugActive: Bool = false
    var onTipsTapped: (() -> Void)? = nil
    var isTipsActive: Bool = false

    // Hidden gesture: 5 taps in 3 seconds unlock the debug panel.
    @State private var debugUnlocked = false
    @State private var tapTimestamps: [Date] = []

    init(
        selectedTab: Binding<SessionTab>,
        secondaryTabs: Set<SessionTab> = [],
        hiddenTabs: Set<SessionTab> = [],
        badgeCounts: [SessionTab: Int] = [:],
        badgeColors: [SessionTab: Color] = [:],
        panels: SessionPanels? = nil,
        onPanelAction: ((SessionPanelAction) -> Void)? = nil,
        onDebugTapped: (() -> Void)? = nil,
        isDebugActive: Bool = false,
        onTipsTapped: (() -> Void)? = nil,
        isTipsActive: Bool = false
    ) {
        self._selectedTab = selectedTab
        self.secondaryTabs = secondaryTabs
        self.hiddenTabs = hiddenTabs
        self.badgeCounts = badgeCounts
        self.badgeColors = badgeColors
        self.panels = panels
        self.onPanelAction = onPanelAction
        self.onDebugTapped = onDebugTapped
        self.isDebugActive = isDebugActive
        self.onTipsTapped = onTipsTapped
        self.isTipsActive = isTipsActive
    }

    private func handleSecretTap() {
        let now = Date()
        tapTimestamps.append(now)
        tapTimestamps = tapTimestamps.filter { now.timeIntervalSince($0) < 3.0 }
        if tapTimestamps.count >= 5 {
            debugUnlocked = true
            tapTimestamps.removeAll()
        }
    }

    /// The project's tabs go after a separator: they are
    /// about the project, not the session. Koe's knowledge tab too.
    private var firstProjectTab: SessionTab? {
        SessionTab.allCases.first { ($0.isProjectTab || $0 == .knowledge) && !hiddenTabs.contains($0) }
    }

    private var projectTabsSeparator: some View {
        Divider()
            .frame(width: 24)
            .padding(.vertical, 4)
    }

    private func tabButton(_ tab: SessionTab) -> SharedTabButton {
        SharedTabButton(
            tab: tab,
            isSelected: selectedTab == tab,
            isSecondary: secondaryTabs.contains(tab),
            badgeCount: badgeCounts[tab] ?? 0,
            badgeColorOverride: badgeColors[tab],
            menu: panels?.menu(for: tab) ?? [],
            action: { selectedTab = tab },
            onPanelAction: { action in onPanelAction?(action) }
        )
    }

    public var body: some View {
        VStack(spacing: 4) {
            ForEach(SessionTab.allCases, id: \.self) { tab in
                if hiddenTabs.contains(tab) {
                    EmptyView()
                } else {
                    if tab == firstProjectTab {
                        projectTabsSeparator
                    }
                    tabButton(tab)
                }
            }

            Spacer()

            // FSM debug button (ladybug), hidden until 5 quick taps unlock it.
            if let onDebug = onDebugTapped {
                if debugUnlocked || isDebugActive {
                    Button(action: onDebug) {
                        Image(systemName: isDebugActive ? "ladybug.fill" : "ladybug")
                            .font(.system(size: 16, weight: isDebugActive ? .semibold : .regular))
                            .foregroundStyle(isDebugActive ? Color.orange : Color.secondary)
                            .frame(width: 36, height: 36)
                            .background(
                                RoundedRectangle(cornerRadius: 8)
                                    .fill(isDebugActive ? Color.orange.opacity(0.15) : Color.clear)
                            )
                    }
                    .buttonStyle(.plain)
                    .help(L10n.debugPanel)
                } else {
                    // Invisible area: five taps within three seconds unlock the debug panel.
                    Color.clear
                        .frame(width: 36, height: 36)
                        .contentShape(Rectangle())
                        .onTapGesture { handleSecretTap() }
                }
            }

            if let onTips = onTipsTapped {
                Button(action: onTips) {
                    Image(systemName: "questionmark.circle")
                        .font(.system(size: 16))
                        .foregroundStyle(isTipsActive ? Color.accentColor : Color.secondary)
                        .frame(width: 36, height: 36)
                        .background(
                            RoundedRectangle(cornerRadius: 8)
                                .fill(isTipsActive ? Color.accentColor.opacity(0.15) : Color.clear)
                        )
                }
                .buttonStyle(.plain)
                .help(L10n.tipsTitle)
            }
        }
        .padding(.vertical, 8)
        .frame(width: 44)
        .background { barBackground }
    }

    @ViewBuilder
    private var barBackground: some View {
        #if os(macOS)
        Color(NSColor.windowBackgroundColor)
        #else
        Color(.secondarySystemBackground).ignoresSafeArea(edges: .bottom)
        #endif
    }
}

// MARK: - Tab Button

/// A button of the toolbar.
struct SharedTabButton: View {
    let tab: SessionTab
    let isSelected: Bool
    let isSecondary: Bool
    var badgeCount: Int = 0
    var badgeColorOverride: Color? = nil
    /// The tab's menu (`SessionPanels.menu`).
    var menu: [SessionTabMenuEntry] = []
    let action: () -> Void
    /// A ⌘-click or an entry of the menu, as a gesture on the session's panels.
    let onPanelAction: (SessionPanelAction) -> Void

    #if os(macOS)
    @State private var isHovered = false
    #endif

    init(
        tab: SessionTab,
        isSelected: Bool,
        isSecondary: Bool = false,
        badgeCount: Int = 0,
        badgeColorOverride: Color? = nil,
        menu: [SessionTabMenuEntry] = [],
        action: @escaping () -> Void,
        onPanelAction: @escaping (SessionPanelAction) -> Void = { _ in }
    ) {
        self.tab = tab
        self.isSelected = isSelected
        self.isSecondary = isSecondary
        self.badgeCount = badgeCount
        self.badgeColorOverride = badgeColorOverride
        self.menu = menu
        self.action = action
        self.onPanelAction = onPanelAction
    }

    /// A click or a tap on the tab, on the Mac and the iPad alike: with ⌘ held it opens the tab
    /// on the right of the focused panel, or closes the other panel that shows it
    /// (`toggleBeside`); otherwise the tab is shown (`show`, through the tab bar's selection).
    func click(commandHeld: Bool) {
        if commandHeld {
            onPanelAction(.toggleBeside(tab))
        } else {
            action()
        }
    }

    var body: some View {
        #if os(macOS)
        Button(action: { click(commandHeld: NSEvent.modifierFlags.contains(.command)) }) {
            tabLabel
        }
        .buttonStyle(.plain)
        // Draggable onto the panels (`PanelDropOverlay`): the outer edge of them
        // all, and any panel's four edges and its centre.
        // onDrag instead of draggable: its closure runs when the drag starts, which is what lets
        // the drop target cover the panels only during a tab drag, and tells it which tab.
        .onDrag({
            SessionTabDragMonitor.shared.dragDidBegin(tab)
            let provider = NSItemProvider()
            let payload = SessionTabDragPayload(tab: tab)
            provider.register(payload)
            return provider
        }, preview: {
            // What the drag shows, as on the iPad: the tab's symbol and name.
            SessionTabDragChip(tab: tab)
        })
        .help(L10n.tabTooltipSplit(label: tab.label))
        // The icon alone says nothing to VoiceOver: the tab's name, as its tooltip names it.
        .accessibilityLabel(tab.label)
        .onHover { hovering in
            isHovered = hovering
        }
        .contextMenu { menuItems }
        #else
        // A tap shows the tab, and ⌘-click with a hardware keyboard opens it on the right, as on
        // the Mac. A long press shows the tab's menu; lifted and moved, the tab is dragged onto
        // the panels, as on the Mac (`SessionTabDragSource`, one view for the drag and the menu).
        tabLabel
            .contentShape(Rectangle())
            .overlay { SessionTabDragSource(tab: tab, menu: menu, onSelect: { perform($0) }) }
            .gesture(TabClickGesture { commandHeld in click(commandHeld: commandHeld) })
            .accessibilityLabel(tab.label)
            .accessibilityAddTraits(.isButton)
            #if DEBUG
            // Where the tab is, for a capture that opens its menu (ScreenshotDemo).
            .onGeometryChange(for: CGRect.self, of: { $0.frame(in: .global) }) { frame in
                SessionTabFrames.frames[tab] = frame
            }
            #endif
        #endif
    }

    private var tabLabel: some View {
        ZStack(alignment: .bottom) {
                Image(systemName: tab.icon)
                    .font(.system(size: 16, weight: (isSelected || isSecondary) ? .semibold : .regular))
                    .foregroundStyle(iconColor)
                    .frame(width: 36, height: 36)
                    .background(
                        RoundedRectangle(cornerRadius: 8)
                            .fill(backgroundColor)
                    )

                // The Plan tab keeps its own while it is open: the plan shown may not be the one that waits.
                if badgeCount > 0 && (!isSelected || tab == .plan) {
                    Text("\(min(badgeCount, 99))")
                        .font(.caption2)
                        .fontWeight(.bold)
                        .foregroundColor(.white)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(Capsule().fill(badgeColor))
                        .offset(y: 2)
                }
        }
    }

    /// The discoverable way to split: the right-click (a long press on the iPad) offers «Split»
    /// toward each edge of the focused panel, the same toward each side of the whole window in a
    /// submenu, and «Close panel», those that do something enabled.
    @ViewBuilder
    private var menuItems: some View {
        ForEach(menu, id: \.self) { entry in
            if entry.kind == .closePanel { Divider() }
            if entry.submenu.isEmpty {
                menuButton(entry)
            } else {
                Menu(entry.kind.title, systemImage: entry.kind.systemImage) {
                    ForEach(entry.submenu, id: \.self) { menuButton($0) }
                }
                .disabled(!entry.isEnabled)
            }
        }
    }

    private func menuButton(_ entry: SessionTabMenuEntry) -> some View {
        Button(entry.kind.title, systemImage: entry.kind.systemImage) { perform(entry.kind) }
            .disabled(!entry.isEnabled)
    }

    func perform(_ entry: SessionTabMenuEntry.Kind) {
        if let action = entry.action(for: tab) { onPanelAction(action) }
    }

    private var iconColor: Color {
        if isSelected { return Color.accentColor }
        if isSecondary { return Color.accentColor.opacity(0.7) }
        return Color.secondary
    }

    /// The badge's color: orange for pending work, blue in the shell for running processes.
    /// `badgeColorOverride` wins over both.
    private var badgeColor: Color {
        if let override = badgeColorOverride { return override }
        switch tab {
        case .shell: return .blue
        // What waits for the person, as the inbox's count.
        case .plan: return .red
        default: return .orange
        }
    }

    private var backgroundColor: Color {
        if isSelected {
            return Color.accentColor.opacity(0.15)
        }
        if isSecondary {
            return Color.accentColor.opacity(0.08)
        }
        #if os(macOS)
        if isHovered {
            return Color.primary.opacity(0.08)
        }
        #endif
        return Color.clear
    }
}

#if os(iOS) && DEBUG
/// Where each tab of the bar on screen is, in the window, for the captures (Debug builds only).
@MainActor
enum SessionTabFrames {
    static var frames: [SessionTab: CGRect] = [:]
}
#endif

#if os(iOS)
/// A tap or a click on a tab that knows whether ⌘ was held: SwiftUI's tap gestures do not say,
/// and UIKit's recognizers read the hardware keyboard's modifiers (`modifierFlags`).
struct TabClickGesture: UIGestureRecognizerRepresentable {
    let onClick: (_ commandHeld: Bool) -> Void

    func makeUIGestureRecognizer(context: Context) -> UITapGestureRecognizer {
        UITapGestureRecognizer()
    }

    func handleUIGestureRecognizerAction(_ recognizer: UITapGestureRecognizer, context: Context) {
        guard recognizer.state == .ended else { return }
        onClick(Self.commandHeld(recognizer.modifierFlags))
    }

    static func commandHeld(_ flags: UIKeyModifierFlags) -> Bool {
        flags.contains(.command)
    }
}
#endif
