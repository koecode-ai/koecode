// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// «New session» and «New project» on the engine the user picks: the local one, or a connected
// remote engine; a remote engine without connection is listed with why and what to do. A remote engine's session or project is made with its connection
// (`HostConnection.createSession`, `createProject`), as on the iPhone and iPad; a remote folder
// is typed as a path of that engine's machine, never chosen with this Mac's open panel.

import Foundation

/// The engines «New session» and «New project» list: the local one first, then every remote
/// engine of the sidebar in the registry's order, connected or not. One that is not connected
/// stays listed, so the form can say why and what to do instead of dropping it (or switching
/// away from it) without a word; a forgotten engine leaves with its group.
struct MacCreateEngines: Equatable {
    struct Choice: Identifiable, Equatable {
        let id: UUID
        let name: String
        let isLocal: Bool
        /// Its projects and agents can be offered: the local engine, or a connected remote one.
        let isAvailable: Bool
    }

    let choices: [Choice]

    /// The picker shows by the rule the sidebar's headers follow: more than one engine group.
    let showsPicker: Bool

    init(groups: MacSidebarGroups) {
        choices = groups.groups.map {
            Choice(id: $0.id, name: $0.name, isLocal: $0.isLocal, isAvailable: $0.state.isConnected)
        }
        showsPicker = groups.showsHeaders
    }

    /// The engine the form starts on: the selected session's while it is listed, even
    /// offline, else the local one.
    func initial(selected engineKey: UUID?) -> UUID {
        if let engineKey, contains(engineKey) { return engineKey }
        return MacEngines.localKey
    }

    /// Whether the engine is still listed; only a forgotten one is not.
    func contains(_ engineKey: UUID) -> Bool {
        choices.contains { $0.id == engineKey }
    }

    /// Whether the form can offer this engine's projects and agents now.
    func isAvailable(_ engineKey: UUID) -> Bool {
        choices.first { $0.id == engineKey }?.isAvailable ?? false
    }
}

extension MacEngines {
    /// The engines «New session» and «New project» list now. `localName` names the local one.
    func createEngines(localName: String) -> MacCreateEngines {
        MacCreateEngines(groups: sidebarGroups(local: EngineSidebarSource(
            key: Self.localKey, isLocal: true, name: localName, state: localPresentation()?.liveState ?? .connected,
            projects: [], sessions: [])))
    }

    /// A remote engine's projects, as its group shows them; empty for the local engine.
    func remoteProjects(of engineKey: UUID) -> [ProjectSummary] {
        guard engineKey != Self.localKey,
              let group = remoteSidebarGroups().group(engineKey) else { return [] }
        return group.projects
    }
}
