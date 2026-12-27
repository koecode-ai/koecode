// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

extension iOSServices {
    /// A paired engine's name, or the generic «Engine».
    func engineName(_ engineId: UUID?) -> String {
        engineId.flatMap { id in macRegistry.visibleMacs.first { $0.id == id }.map { macRegistry.visibleMacs.displayName(of: $0) } }
            ?? L10n.engineFallbackName
    }

    /// The engine the lists show alone: the one chosen on the strip while it is shown and still
    /// paired; nil shows them all.
    var shownEngineFilter: UUID? {
        guard let id = engineListFilter, activeHost.listsSeveralEngines,
              macRegistry.visibleMacs.contains(where: { $0.id == id }) else { return nil }
        return id
    }

    /// Whether the lists show this session: every one, or the filtered engine's.
    func listShows(session sessionId: UUID) -> Bool {
        shownEngineFilter.map { appState.sessionEngines[sessionId] == $0 } ?? true
    }

    /// Whether the lists show this project: every one, or the filtered engine's.
    func listShows(project projectId: UUID) -> Bool {
        shownEngineFilter.map { appState.projectEngines[projectId] == $0 } ?? true
    }

    /// The engine a session's row names: only while the list mixes several engines.
    func rowEngineName(session sessionId: UUID) -> String? {
        guard activeHost.listsSeveralEngines, shownEngineFilter == nil else { return nil }
        return engineName(appState.sessionEngines[sessionId])
    }

    /// The engine a project's row names: only while the list mixes several engines.
    func rowEngineName(project projectId: UUID) -> String? {
        guard activeHost.listsSeveralEngines, shownEngineFilter == nil else { return nil }
        return engineName(appState.projectEngines[projectId])
    }

    func sessionDot(_ id: UUID, _ color: SessionStatusColor) -> Color {
        let engine = activeHost.connection(forSession: id) ?? hostConnection
        return (engine?.presentation.sessionStatusColor(color) ?? color).color
    }

    func projectDot(_ id: UUID, _ color: Color?) -> Color? {
        guard let engine = activeHost.connection(forProject: id) ?? hostConnection,
              engine.presentation.notice != nil else { return color }
        return engine.presentation.liveState.color
    }

    /// Every paired engine with its live state and its colour, in the registry's order. The colour
    /// is the one the engine says (its connection's), else the one the registry kept from its last
    /// connection; nil: none.
    var engineStates: [(id: UUID, name: String, state: EngineLiveState, color: EngineColor?)] {
        macRegistry.visibleMacs.map { mac in
            (mac.id, macRegistry.visibleMacs.displayName(of: mac), EngineLiveState(activeHost.connections[mac.id]),
             activeHost.connections[mac.id]?.engineName.color ?? mac.engineColor)
        }
    }

    /// Every paired engine for the screen shown until the first of them answers. One left without
    /// an address is never dialled: only pairing it again gives it one.
    var connectingEngines: [ConnectingEngine] {
        macRegistry.visibleMacs.map { mac in
            let connection = activeHost.connections[mac.id]
            return ConnectingEngine(
                id: mac.id, name: macRegistry.visibleMacs.displayName(of: mac),
                reason: hasHosts(mac) ? connection?.presentation.notice?.reason : .pairAgain,
                attemptFailed: connection.map { HostConnectionStatus($0.state).isFailure } ?? false)
        }
    }
}

/// A coloured dot and the state's text.
struct EngineStatusLine: View {
    let state: EngineLiveState

    var body: some View {
        HStack(spacing: 6) {
            Circle()
                .fill(state.color)
                .frame(width: 8, height: 8)
                .accessibilityHidden(true)
            Text(state.text)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(2)
        }
    }
}

/// Keep the filter separate from the header. A tap on an offline
/// engine explains it without filtering away another engine's work.
struct EngineStatusStrip: View {
    var projectId: UUID?
    @Environment(iOSServices.self) private var services
    @Environment(\.workNoticeAction) private var action

    static func showsEngine(visibleCount: Int, notice: EngineConnectionNotice?) -> Bool {
        visibleCount > 1 || notice != nil
    }

    var body: some View {
        let filters = projectId == nil && services.activeHost.listsSeveralEngines
        let visible = services.engineStates
        let engines = visible.filter { engine in
            // A project still needs its engine name when several engines are paired.
            guard Self.showsEngine(visibleCount: visible.count,
                                   notice: services.activeHost.connections[engine.id]?.presentation.notice) else { return false }
            guard let projectId else { return true }
            return services.appState.projectEngines[projectId] == engine.id
        }
        if projectId == nil && visible.allSatisfy({ services.activeHost.connections[$0.id]?.presentation.notice == nil }) {
            StoreUpdateRow(update: services.storeUpdate)
        }
        if !engines.isEmpty {
            let filter = services.shownEngineFilter
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    if filters {
                        chip(isSelected: filter == nil) { services.engineListFilter = nil } label: {
                            Text(L10n.engineFilterAll)
                        }
                    }
                    ForEach(engines, id: \.id) { engine in
                        HStack(spacing: 0) {
                            if let notice = services.activeHost.connections[engine.id]?.presentation.notice {
                                let actions = action.actions(id: engine.id, name: engine.name)
                                EngineNoticeButton(notice: notice, actions: actions, isHeader: true) {
                                    HStack(spacing: 6) {
                                        if engine.state.isAttempting {
                                            ProgressView().controlSize(.small)
                                        } else {
                                            Circle().fill(engine.state.color).frame(width: 8, height: 8)
                                        }
                                        if !filters { Text(engine.name) }
                                    }
                                    .frame(minWidth: 44, minHeight: 44)
                                    .contentShape(Rectangle())
                                }
                                .id(engine.id)
                            } else if !filters {
                                Label {
                                    Text(engine.name)
                                } icon: {
                                    Circle().fill(engine.state.color).frame(width: 8, height: 8)
                                }
                                .frame(minHeight: 44)
                                .accessibilityValue(engine.state.text)
                            }
                            if filters {
                                chip(isSelected: filter == engine.id, tint: engine.color?.tint) {
                                    services.engineListFilter = filter == engine.id ? nil : engine.id
                                } label: {
                                    HStack(spacing: 6) {
                                        if engine.state.isConnected {
                                            Circle().fill(engine.state.color).frame(width: 8, height: 8)
                                        }
                                        Text(engine.name)
                                    }
                                    .accessibilityValue(engine.state.text)
                                }
                            }
                        }
                    }
                }
                .font(.caption.weight(.semibold))
                .lineLimit(1)
                .padding(.horizontal, 16)
                .frame(minHeight: 44)
            }
            .scrollClipDisabled()
        }
    }

    @ViewBuilder
    private func chip(isSelected: Bool, tint: Color? = nil, action: @escaping () -> Void,
                      @ViewBuilder label: () -> some View) -> some View {
        let button = Button(action: action, label: label)
            .buttonBorderShape(.capsule)
            .accessibilityAddTraits(isSelected ? .isSelected : [])
        if isSelected {
            // Filled with the engine's colour, or the app's accent without one.
            button.buttonStyle(.glassProminent).tint(tint)
        } else {
            button.buttonStyle(.glass(.regular.tint(tint?.opacity(0.22))))
        }
    }
}

struct WorkNoticeExplanation: View {
    let id: UUID
    let notice: EngineConnectionNotice
    var showsDetails = true
    @Environment(iOSServices.self) private var services
    @Environment(\.workNoticeAction) private var action

    var body: some View {
        EngineOfflineExplanation(notice: notice, actions: action.actions(id: id, name: services.engineName(id)), showsDetails: showsDetails)
    }
}

/// No engine could be reached and none has said what it holds: its state and a retry, instead
/// of the welcome that would say there is nothing.
struct EngineUnreachablePlaceholder: View {
    let connection: HostConnection

    var body: some View {
        ContentUnavailableView {
            Label(EngineLiveState(connection).text, systemImage: "bolt.horizontal.circle")
        } actions: {
            if let id = connection.engineId, let notice = connection.presentation.notice {
                WorkNoticeExplanation(id: id, notice: notice)
            }
        }
    }
}
