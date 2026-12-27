// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The rows of the session lists, shared by the Mac, the iPad and the
// iPhone: sessions and the orchestrator's band.

import SwiftUI

/// How a row of the session lists is drawn on each platform.
public enum SessionListRowStyle {
    /// A row of a sidebar list: the Mac and iPad sidebars, the iPhone's picker.
    case sidebar
    /// A glass card of the iPhone's session list.
    case card
}

extension View {
    /// The iPhone's glass card around a row, with its padding; sidebar rows
    /// are left as they are.
    @ViewBuilder
    func sessionListCard(_ style: SessionListRowStyle, horizontal: CGFloat = 0, vertical: CGFloat = 0) -> some View {
        switch style {
        case .sidebar:
            self
        case .card:
            padding(.horizontal, horizontal)
                .padding(.vertical, vertical)
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(Rectangle())
                .modifier(GlassEffectRectModifier(tint: nil, cornerRadius: 12))
        }
    }
}

/// The agent a session row names under the session: only for agents other than Claude Code,
/// whose rows stay as they always were.
public struct SessionRowAgent: Equatable, Sendable {
    /// The catalogue's name, else the native agent's, else the id as the engine gives it.
    public let name: String
    let icon: AgentIcon

    /// nil for Claude Code and for shell sessions.
    init?(_ agent: SessionAgent, in catalog: EngineAgentCatalogList) {
        guard !agent.isClaudeCode, let name = agent.displayName(in: catalog) else { return nil }
        self.name = name
        icon = agent.icon
    }
}

/// What a session row shows.
public struct SessionRowData: Identifiable, Equatable {
    public let id: UUID
    public let name: String
    public let path: String
    public let isRunning: Bool
    public let isSelected: Bool
    public let statusColor: Color
    public let bell: SessionBellReason?
    public let agent: SessionRowAgent?
    /// The engine the session is on, while the device works with several (iPhone and iPad).
    public var engineName: String?
    /// The last thing said in its chat, on one line; a card shows it in place of the folder
    /// (the iPhone's list, as Android's).
    public var lastMessage: String?
    /// Koe looks after the session (its footprint): the row wears Koe's fox after the name.
    public var hasKoeFootprint = false
    /// What the session is doing, in words (`phaseText`): the status dot's help on hover.
    public var statusText: String?

    public init(
        id: UUID,
        name: String,
        path: String,
        isRunning: Bool,
        isSelected: Bool,
        statusColor: Color = .gray,
        bell: SessionBellReason? = nil,
        agent: SessionRowAgent? = nil
    ) {
        self.id = id
        self.name = name
        self.path = path
        self.isRunning = isRunning
        self.isSelected = isSelected
        self.statusColor = statusColor
        self.bell = bell
        self.agent = agent
    }

    /// The same row, naming its engine (nil: one engine, nothing to name).
    public func withEngine(_ name: String?) -> SessionRowData {
        var row = self
        row.engineName = name
        return row
    }

    /// The same row, with Koe's fox when Koe looks after the session.
    public func withKoeFootprint(_ hasFootprint: Bool) -> SessionRowData {
        var row = self
        row.hasKoeFootprint = hasFootprint
        return row
    }

    /// The same row with its last message (nil: none known, the folder shows).
    public func withLastMessage(_ text: String?) -> SessionRowData {
        var row = self
        row.lastMessage = text
        return row
    }

    /// Status colour and bell from the session's snapshot.
    @MainActor
    public init(
        id: UUID,
        name: String,
        path: String,
        isRunning: Bool,
        isSelected: Bool,
        snapshot: SessionSnapshot?,
        agent: SessionRowAgent? = nil
    ) {
        self.init(
            id: id,
            name: name,
            path: path,
            isRunning: isRunning,
            isSelected: isSelected,
            statusColor: snapshot?.statusColor ?? .gray,
            bell: snapshot.flatMap { EngineWaitingBoard.shared.bell(of: [$0]) },
            agent: agent
        )
        hasKoeFootprint = snapshot?.hasKoeFootprint ?? false
        statusText = isRunning ? snapshot?.phaseText : nil
    }
}

/// The session row of every list: the Mac and iPad sidebars and the iPhone.
/// Each platform adds its context menu around it.
///
/// Generic over its accessory and status indicator rather than taking
/// `AnyView`s: an `AnyView` defeats SwiftUI's diffing, so every row carrying
/// one was redrawn on each sidebar update.
public struct SessionRowView<NameAccessory: View, StatusIndicator: View>: View {
    let data: SessionRowData
    let style: SessionListRowStyle
    /// A project's main session wears the project's icon and reads as the
    /// project itself, name stressed; its path is the project's root.
    let projectIcon: ProjectIconView?
    /// Shown right after the name (the project's inactive-sessions menu), so
    /// the status dot stays aligned with every other row.
    let nameAccessory: NameAccessory
    /// The bell and status dot. The Mac sidebar passes a view observing the
    /// session, so live state redraws that view and not the row.
    let statusIndicator: StatusIndicator

    #if os(macOS)
    @State private var isHovered = false
    #endif

    public init(
        data: SessionRowData,
        style: SessionListRowStyle = .sidebar,
        projectIcon: ProjectIconView? = nil,
        @ViewBuilder nameAccessory: () -> NameAccessory,
        @ViewBuilder statusIndicator: () -> StatusIndicator
    ) {
        self.data = data
        self.style = style
        self.projectIcon = projectIcon
        self.nameAccessory = nameAccessory()
        self.statusIndicator = statusIndicator()
    }

    public var body: some View {
        HStack(spacing: 8) {
            if let projectIcon {
                projectIcon
            }

            VStack(alignment: .leading, spacing: 2) {
                name
                switch style {
                case .sidebar: sidebarDetails
                case .card: cardDetails
                }
            }

            Spacer()

            trailingIndicators
        }
        // A card's padding is its own (`sessionListCard`), the same in every view of the list.
        .padding(.vertical, style == .card ? 0 : 8)
        #if os(macOS)
        .padding(.leading, style == .card ? 0 : 10)
        .padding(.trailing, style == .card ? 0 : SidebarRowEnd.dotInset)
        .background {
            if isHovered && !data.isSelected {
                RoundedRectangle(cornerRadius: 8)
                    .fill(Color.primary.opacity(0.06))
            }
        }
        .onHover { hovering in
            isHovered = hovering
        }
        #else
        .padding(.horizontal, style == .card ? 0 : 10)
        #endif
        .contentShape(Rectangle())
        .sessionListCard(style, horizontal: 16, vertical: 12)
    }

    /// The paw print's size: the iPhone's cards are larger than the sidebars' rows.
    private var footprintWidth: CGFloat {
        style == .card ? 20 : 16
    }

    /// The row's indicators on the right, on one line at the row's mid-height: Koe's paw print
    /// when Koe looks after the session, then the bell and the status dot. The dot keeps to the
    /// edge, so the dots line up down the list with or without the paw print.
    private var trailingIndicators: some View {
        HStack(spacing: 8) {
            if data.hasKoeFootprint {
                KoeFootprintMark(width: footprintWidth)
            }
            statusIndicator
        }
    }

    private var name: some View {
        HStack(spacing: 6) {
            if projectIcon != nil {
                Text(data.name)
                    .font(.headline)
                    .lineLimit(1)
            } else {
                Text(data.name)
                    .lineLimit(1)
                    .fontWeight(data.isRunning ? .semibold : .regular)
            }
            nameAccessory
        }
    }

    /// A sidebar's line under the name: the engine, the agent and the folder.
    private var sidebarDetails: some View {
        HStack(spacing: 6) {
            if let engineName = data.engineName {
                EngineNameTag(name: engineName)
                    .layoutPriority(2)
            }
            // The agent goes first and keeps its name: the path gives way.
            if let agent = data.agent {
                HStack(spacing: 3) {
                    AgentIconView(icon: agent.icon, size: 11)
                    Text(agent.name)
                        .lineLimit(1)
                }
                .layoutPriority(1)
            }
            Text(data.path)
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .font(.caption2)
        .foregroundColor(.secondary)
    }

    /// A card's lines under the name, as Android's row: the agent and the engine when there are,
    /// then the last message (two lines at most), or the folder until there is one.
    @ViewBuilder
    private var cardDetails: some View {
        if data.agent != nil || data.engineName != nil {
            HStack(spacing: 6) {
                if let agent = data.agent {
                    HStack(spacing: 3) {
                        AgentIconView(icon: agent.icon, size: 11)
                        Text(agent.name)
                            .lineLimit(1)
                    }
                }
                if let engineName = data.engineName {
                    EngineNameTag(name: engineName)
                }
            }
            .font(.caption2)
            .foregroundStyle(.secondary)
        }
        Group {
            if let lastMessage = data.lastMessage {
                Text(lastMessage)
                    .lineLimit(2)
            } else {
                Text(data.path)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
        }
        .font(.caption)
        .foregroundStyle(.secondary)
    }
}

extension SessionRowView where StatusIndicator == SessionStatusIndicators {
    /// Bell and status dot built from `data`.
    public init(
        data: SessionRowData,
        style: SessionListRowStyle = .sidebar,
        projectIcon: ProjectIconView? = nil,
        @ViewBuilder nameAccessory: () -> NameAccessory
    ) {
        self.init(
            data: data,
            style: style,
            projectIcon: projectIcon,
            nameAccessory: nameAccessory,
            statusIndicator: {
                SessionStatusIndicators(
                    isRunning: data.isRunning,
                    statusColor: data.statusColor,
                    bell: data.bell,
                    statusText: data.statusText
                )
            }
        )
    }
}

extension SessionRowView where NameAccessory == EmptyView, StatusIndicator == SessionStatusIndicators {
    public init(
        data: SessionRowData,
        style: SessionListRowStyle = .sidebar,
        projectIcon: ProjectIconView? = nil
    ) {
        self.init(data: data, style: style, projectIcon: projectIcon, nameAccessory: { EmptyView() })
    }
}

/// Trailing end of a session row: the bell when the session needs the user, then the status dot.
public struct SessionStatusIndicators: View {
    let isRunning: Bool
    let statusColor: Color
    let bell: SessionBellReason?
    /// The dot's help on hover: what the session is doing, in words.
    let statusText: String?

    public init(isRunning: Bool, statusColor: Color, bell: SessionBellReason?, statusText: String? = nil) {
        self.isRunning = isRunning
        self.statusColor = statusColor
        self.bell = bell
        self.statusText = statusText
    }

    public var body: some View {
        // Same spacing as the row's own HStack, so it lays out as before.
        HStack(spacing: 8) {
            if let bell {
                SessionBell(reason: bell)
            }

            Circle()
                #if os(iOS)
                .fill(statusColor)
                #else
                .fill(isRunning ? statusColor : .gray.opacity(0.5))
                #endif
                .frame(width: 8, height: 8)
                .help(statusText ?? "")
        }
    }
}

/// The bell of a row that needs the user. Soft-background badge + system pulse: the bare glyph got
/// lost next to the status dot in the dark sidebar.
struct SessionBell: View {
    let reason: SessionBellReason

    var body: some View {
        Image(systemName: "bell.badge.fill")
            .font(.caption)
            .foregroundStyle(.orange)
            .pulseOnAppear()
            // As big as its circle, whatever the text's size: like the dot, it leaves the room to the name.
            .dynamicTypeSize(...DynamicTypeSize.large)
            .frame(width: 20, height: 20)
            .background(Circle().fill(Color.orange.opacity(0.18)))
            .accessibilityLabel(Text(reason.label))
    }
}

/// Pulses a symbol three times when it appears, then leaves it still: a
/// `.repeating` effect never stops, so unread sessions would keep the sidebar
/// animating while the app sits idle.
private struct PulseOnAppear: ViewModifier {
    @State private var trigger = false

    func body(content: Content) -> some View {
        content
            .symbolEffect(.pulse, options: .repeat(3), value: trigger)
            .onAppear { trigger.toggle() }
    }
}

extension View {
    func pulseOnAppear() -> some View {
        modifier(PulseOnAppear())
    }
}

// MARK: - Orchestrator band

#if os(macOS)
extension EnvironmentValues {
    /// From the sidebar's trailing edge to that of its list's rows, which a scroller that takes
    /// its own room moves; the sidebar measures it for what is pinned under the list.
    @Entry var sidebarRowsInset: CGFloat = 16
}
#endif

/// What the sidebar band of the orchestrator (Koe) shows.
public struct OrchestratorBandData: Equatable {
    /// False until the user creates the orchestrator; the band then invites to.
    public let exists: Bool
    public let isRunning: Bool
    public let isSelected: Bool
    public let statusColor: Color
    public let bell: SessionBellReason?
    /// Why Koe could not be brought up (the engine's Koe on the Mac), shown in its place.
    public let errorMessage: String?
    /// The engine this Koe runs in, shown under its name: on the Mac always (each engine's Koe is
    /// at the sidebar's foot, with one engine as with several), on the iPhone and iPad while they
    /// show several engines; nil shows nothing.
    public let engineName: String?
    /// The SF Symbol of the computer `engineName` runs on: the Mac's own kind for its local
    /// engine, a server for any other.
    public let engineSymbol: String

    public init(
        exists: Bool,
        isRunning: Bool,
        isSelected: Bool,
        statusColor: Color = .gray,
        bell: SessionBellReason? = nil,
        errorMessage: String? = nil,
        engineName: String? = nil,
        engineSymbol: String = EngineNameTag.serverSymbol
    ) {
        self.exists = exists
        self.isRunning = isRunning
        self.isSelected = isSelected
        self.statusColor = statusColor
        self.bell = bell
        self.errorMessage = errorMessage
        self.engineName = engineName
        self.engineSymbol = engineSymbol
    }

    /// The line under «Koe»: why creating it failed while it does not exist, else its engine,
    /// else nothing. Never a motto: Koe's name says what it is.
    public enum Subtitle: Equatable {
        case error(String)
        case engine(name: String, symbol: String)
    }

    public var subtitle: Subtitle? {
        if let errorMessage, !exists { return .error(errorMessage) }
        return engineName.map { .engine(name: $0, symbol: engineSymbol) }
    }
}

/// Compact band pinned at the foot of the session lists. Koe governs every
/// project, so it lives outside the project list instead of competing with it
/// as a full session row. Each platform adds its context menu around it and, at
/// its end, the «⋯» of Koe's menu (`menu`).
public struct OrchestratorBandView<MenuButton: View>: View {
    let data: OrchestratorBandData
    let style: SessionListRowStyle
    let menu: MenuButton
    let action: () -> Void
    #if os(macOS)
    /// From the band's trailing edge to that of the list's rows above it.
    @Environment(\.sidebarRowsInset) private var rowsInset
    #endif

    public init(data: OrchestratorBandData, style: SessionListRowStyle = .sidebar,
                @ViewBuilder menu: () -> MenuButton, action: @escaping () -> Void) {
        self.data = data
        self.style = style
        self.menu = menu()
        self.action = action
    }

    public var body: some View {
        HStack(spacing: 2) {
            band
            #if os(macOS)
            // Its place stays without a menu too.
            ZStack { menu }.frame(minWidth: KoeMenuButton.side, minHeight: KoeMenuButton.side)
            #else
            menu
            #endif
        }
        #if os(macOS)
        .padding(.trailing, rowsInset + ProjectRowLayout.inset - menuOverhang - Self.outerInset)
        #else
        .padding(.trailing, 4)
        #endif
        .background(data.isSelected ? Color.accentColor.opacity(0.2) : Color.clear)
        .cornerRadius(6)
        .sessionListCard(style, horizontal: 4, vertical: 6)
        .padding(.horizontal, style == .card ? 16 : Self.outerInset)
        .padding(.vertical, style == .card ? 8 : 4)
    }

    private static var outerInset: CGFloat { 8 }

    #if os(macOS)
    /// How far the «⋯»'s target passes the rows' last column on each side.
    private var menuOverhang: CGFloat { (KoeMenuButton.side - SidebarRowEnd.width) / 2 }
    #endif

    private var band: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                // Koe with its paws, as on the website: 1 pt per art pixel keeps
                // every pixel square (2×2 on Retina) and it blinks now and then.
                KoePixelView(scale: 1, paws: true)
                    .frame(width: 20)
                    .accessibilityHidden(true)

                VStack(alignment: .leading, spacing: 1) {
                    Text(L10n.orchestratorSessionName)
                        .fontWeight(data.isRunning ? .semibold : .regular)
                        .lineLimit(1)
                    switch data.subtitle {
                    case .error(let error):
                        Text(error)
                            .font(.caption2)
                            .foregroundStyle(.red)
                            .lineLimit(2)
                    case .engine(let name, let symbol):
                        EngineNameTag(name: name, symbol: symbol)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                    case nil:
                        EmptyView()
                    }
                }

                Spacer(minLength: 0)

                if let bell = data.bell {
                    Image(systemName: "bell.badge.fill")
                        .font(.caption)
                        .foregroundStyle(.orange)
                        .pulseOnAppear()
                        .accessibilityLabel(Text(bell.label))
                }

                if data.exists {
                    Circle()
                        .fill(data.statusColor)
                        .frame(width: 8, height: 8)
                }
            }
            .padding(.leading, 12)
            #if os(macOS)
            .padding(.trailing, ProjectRowLayout.spacing - menuOverhang - 2)
            #else
            .padding(.trailing, 8)
            #endif
            .padding(.vertical, 6)
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

#if DEBUG
#Preview("Session Row - Active") {
    List {
        SessionRowView(data: SessionRowData(
            id: UUID(),
            name: "My Project",
            path: "/Users/dev/projects/my-project",
            isRunning: true,
            isSelected: true,
            statusColor: .green
        ))

        SessionRowView(data: SessionRowData(
            id: UUID(),
            name: "Another Project",
            path: "/Users/dev/projects/another",
            isRunning: true,
            isSelected: false,
            statusColor: .blue
        ))

        SessionRowView(data: SessionRowData(
            id: UUID(),
            name: "Inactive Session",
            path: "/Users/dev/old-project",
            isRunning: false,
            isSelected: false
        ))
    }
    .frame(width: 280)
}
#endif

/// The engine of a row, while the device works with several engines at once, and of Koe's band.
public struct EngineNameTag: View {
    /// A remote engine's computer, as far as a row can tell.
    public static let serverSymbol = "server.rack"

    let name: String
    var symbol: String = serverSymbol

    public var body: some View {
        HStack(spacing: 3) {
            Image(systemName: symbol)
                .imageScale(.small)
                .accessibilityHidden(true)
            Text(name)
                .lineLimit(1)
        }
        .accessibilityLabel(L10n.engineOfRow(name: name))
    }
}
