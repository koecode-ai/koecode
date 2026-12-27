// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Mac's sidebar by engine:
// one group per engine, the local one first and then the remote ones in the registry's
// order, each with its own projects and sessions. A pure model: the window reads it, the
// tests build it from plain lists.

import Foundation
import KoeWire

/// One engine's lists as the sidebar takes them.
struct EngineSidebarSource: Equatable {
    /// `MacEngines.localKey` for the local engine, the registry entry's id for a remote one.
    var key: UUID
    var isLocal: Bool
    /// The registry's name of a remote engine (the user may rename it), or the local engine's.
    /// Shown sanitised; never a name the engine's sessions or projects send.
    var name: String
    /// Told apart by it when another engine has the same name.
    var host: String = ""
    var state: EngineLiveState
    /// The engine's projects in its order.
    var projects: [ProjectSummary]
    /// The engine's sessions under their app ids (aliased for a remote engine), in saved order.
    /// A remote engine's Koe comes among them, marked `isOrchestrator`.
    var sessions: [SessionSnapshot]
    /// Running ids; nil takes each session's `isRunning`.
    var runningIds: Set<UUID>? = nil
}

/// The engines whose card in the sidebar hides its projects, as the Mac's preferences keep them.
struct FoldedEngines: RawRepresentable, Equatable {
    static let defaultsKey = "sidebarFoldedEngines"
    private(set) var ids: Set<UUID> = []

    init() {}

    init(rawValue: String) {
        ids = Set(rawValue.split(separator: ",").compactMap { UUID(uuidString: String($0)) })
    }

    var rawValue: String { ids.map(\.uuidString).sorted().joined(separator: ",") }

    /// Folds `engine` or unfolds it, and lets go of the engines no longer in `listed`.
    mutating func toggle(_ engine: UUID, listed: [UUID]) {
        ids.formSymmetricDifference([engine])
        ids.formIntersection(listed)
    }
}

/// The sidebar's groups and the rules for when they show who they are.
struct MacSidebarGroups: Equatable {
    /// One engine's section.
    struct Group: Identifiable, Equatable {
        let id: UUID
        let isLocal: Bool
        /// Sanitised, with its host when another engine has the same name. The local group is
        /// told apart by `isLocal` (its mark), never by the name alone.
        let name: String
        let state: EngineLiveState
        /// Availability of remote commands. Selection remains local to the window.
        let isEnabled: Bool
        /// Names sanitised like the engine's own.
        let projects: [ProjectSummary]
        /// Its sessions by project; one per group, so a project id two engines share never
        /// mixes their sessions.
        let index: SidebarIndex<SessionSnapshot>
        /// A remote engine's Koe, whose band is at the sidebar's foot and not in the group's list;
        /// nil while that engine has no Koe. Always nil for the local group, whose band reads the
        /// local Koe from `MacOpenPanels`.
        let koe: SessionSnapshot?
        /// Every session id of the group, Koe included.
        let sessionIds: Set<UUID>
    }

    /// The local group first, then one per remote engine in the registry's order.
    let groups: [Group]

    /// Group headers show only with more than one engine.
    var showsHeaders: Bool { groups.count > 1 }

    /// Rows of «Te necesitan» and notifications name their engine only with more than one;
    /// within the sidebar's groups the header names it.
    var labelsEngines: Bool { groups.count > 1 }

    /// The longest session or project name a remote engine gets shown with.
    static let maxRowNameLength = 200

    init(groups: [Group]) {
        self.groups = groups
    }

    /// `local` and the remote engines' sources; only engines in `registry` get a group, in its
    /// order, once each (a forgotten engine leaves with its entry, whatever its connection
    /// still holds).
    init(local: EngineSidebarSource?, remotes: [EngineSidebarSource], registry: [UUID]) {
        let byKey = Dictionary(remotes.filter { !$0.isLocal }.map { ($0.key, $0) },
                               uniquingKeysWith: { first, _ in first })
        var seen: Set<UUID> = []
        let ordered = registry.compactMap { key -> EngineSidebarSource? in
            guard seen.insert(key).inserted else { return nil }
            return byKey[key]
        }
        let localName = local.map { PairedMac.sanitizedName($0.name) }
        let remoteNames = ordered.map { PairedMac.sanitizedName($0.name) }
        var groups: [Group] = []
        if let local {
            groups.append(Self.group(local, name: localName ?? "", sanitizesRows: false))
        }
        for (offset, source) in ordered.enumerated() {
            let name = remoteNames[offset]
            let clashes = remoteNames.enumerated().contains { $0.offset != offset && $0.element == name }
            let shown = PairedMac.shownName(name, host: source.host, clashesWithAnother: clashes,
                                            reservedNames: localName.map { [$0] } ?? [])
            groups.append(Self.group(source, name: shown, sanitizesRows: true))
        }
        self.groups = groups
    }

    private static func group(_ source: EngineSidebarSource, name: String, sanitizesRows: Bool) -> Group {
        // A remote engine's names are its own: one line, bounded, so they never break the
        // sidebar nor pass for a header. The local engine's stay as `MacOpenPanels` has them.
        let projects = sanitizesRows ? source.projects.map(sanitized) : source.projects
        let sessions = sanitizesRows ? source.sessions.map(sanitized) : source.sessions
        let koe = source.isLocal ? nil : sessions.first { $0.isOrchestrator }
        let listed = sessions.filter { !$0.isOrchestrator || source.isLocal }
        let running = source.runningIds ?? Set(sessions.filter(\.isRunning).map(\.id))
        let index = SidebarIndex(projects: projects.map { (id: $0.id, mainSessionId: $0.mainSessionId) },
                                 sessions: listed, runningIds: running)
        return Group(id: source.key, isLocal: source.isLocal, name: name, state: source.state,
                     isEnabled: source.isLocal || source.state.isConnected,
                     projects: projects, index: index, koe: koe, sessionIds: Set(sessions.map(\.id)))
    }

    // MARK: Lookups

    func group(_ key: UUID) -> Group? {
        groups.first { $0.id == key }
    }

    /// The group a session id is in: a remote engine's by its alias; any other id is the
    /// local engine's, as an unmarked session is.
    func group(ofSession sessionId: UUID) -> Group? {
        groups.first { !$0.isLocal && $0.sessionIds.contains(sessionId) } ?? groups.first(where: \.isLocal)
    }

    /// The engine name a row outside the groups carries («Te necesitan», notifications);
    /// nil with a single engine.
    func engineLabel(ofSession sessionId: UUID) -> String? {
        guard labelsEngines else { return nil }
        return group(ofSession: sessionId)?.name
    }

    func engineLabel(of engineKey: UUID) -> String? {
        guard labelsEngines else { return nil }
        return group(engineKey)?.name
    }

    // MARK: Names

    /// A name a remote engine sent, as a row shows it: control characters and line breaks
    /// become spaces, runs of spaces one, at most `maxRowNameLength` characters.
    static func rowName(_ name: String) -> String {
        PairedMac.sanitizedName(name, maxLength: maxRowNameLength)
    }

    private static func sanitized(_ session: SessionSnapshot) -> SessionSnapshot {
        var session = session
        let name = rowName(session.name)
        if name != session.name { session.name = name }
        return session
    }

    private static func sanitized(_ project: ProjectSummary) -> ProjectSummary {
        let name = rowName(project.name)
        guard name != project.name else { return project }
        var copy = ProjectSummary(id: project.id, name: name, color: project.color, icon: project.icon,
                                  customIconData: project.customIconData, rootDirectory: project.rootDirectory,
                                  mainSessionId: project.mainSessionId, agent: project.agent,
                                  model: project.model, context: project.context,
                                  contextChange: project.contextChange)
        copy.processes = project.processes
        copy.openPlans = project.openPlans
        return copy
    }
}

/// A remote engine that is not connected, as its explanation (`EngineOfflineExplanation`) and
/// its ways out take it: in the sidebar's header and in «New session» and «New project».
struct MacOfflineEngine: Equatable {
    let key: UUID
    /// Its group's name: sanitised, with its host when another engine has the same name.
    let name: String
    /// `MacEngines.state(of:)`, which names an unreadable client identity too.
    let state: EngineLiveState
    let presentation: EnginePresentation
    var status: HostConnectionStatus { presentation.status }
    var notice: EngineConnectionNotice? { presentation.notice }
}

extension MacEngines {
    /// A remote engine of the sidebar that is not connected; nil for the local engine, a
    /// connected one and one with no group (forgotten).
    /// The kind of computer an engine runs on, for its header and Koe's band: this Mac as its
    /// engine says it, or what a remote engine's last handshake said.
    func machine(of engineKey: UUID) -> EngineMachine {
        engineKey == Self.localKey ? EngineMachine(local: localEngineMachine())
            : EngineMachine(kind: connection(for: engineKey)?.info?.engine.kind)
    }

    /// An engine's colour, as the engine says it: the local engine's, or a remote one's from its
    /// connection, else as the registry kept it from its last connection. nil: no colour (an
    /// engine never connected), and its header stays neutral.
    func color(of engineKey: UUID) -> EngineColor? {
        if engineKey == Self.localKey { return localEngineColor() }
        return connection(for: engineKey)?.engineName.color
            ?? registry.visibleMacs.first { $0.id == engineKey }?.engineColor
    }

    func offlineEngine(_ engineKey: UUID) -> MacOfflineEngine? {
        if engineKey == Self.localKey {
            guard let presentation = localPresentation(), !presentation.liveState.isConnected else { return nil }
            return MacOfflineEngine(key: engineKey, name: localEngineName() ?? L10n.enginesThisComputer,
                                    state: presentation.liveState, presentation: presentation)
        }
        guard let group = remoteSidebarGroups().group(engineKey),
              !group.state.isConnected else { return nil }
        return MacOfflineEngine(key: engineKey, name: group.name, state: group.state,
                                presentation: remotePresentation(for: engineKey))
    }

    /// The sidebar's groups: `local` (the window builds it from `MacOpenPanels`) and every
    /// engine of the registry from its connection's own lists.
    func sidebarGroups(local: EngineSidebarSource?) -> MacSidebarGroups {
        MacSidebarGroups(local: local, remotes: registry.visibleMacs.map(sidebarSource), registry: registry.visibleMacs.map(\.id))
    }

    /// The groups for the lookups that need no local rows (remote titles and projects, «Te
    /// necesitan»): the local engine comes by its name only, so no remote group's name reads
    /// as it.
    func remoteSidebarGroups() -> MacSidebarGroups {
        sidebarGroups(local: localNameSource)
    }

    /// The local engine's group source with its name only (`localEngineName`); nil until the
    /// app gives that name.
    var localNameSource: EngineSidebarSource? {
        localEngineName().map {
            EngineSidebarSource(key: Self.localKey, isLocal: true, name: $0, state: .connected,
                                projects: [], sessions: [])
        }
    }

    /// A remote engine's lists from its connection's mirrors, which keep what the engine last
    /// said while it is offline and take what it says when it comes
    /// back. A session or project `AppState` has from this engine comes as `AppState` has it.
    func sidebarSource(_ mac: PairedMac) -> EngineSidebarSource {
        var source = EngineSidebarSource(key: mac.id, isLocal: false, name: mac.name, host: mac.shownHost,
                                         state: state(of: mac.id), projects: [], sessions: [])
        guard let connection = connections.connections[mac.id], let list = sessionList(for: mac.id) else { return source }
        let shared = appState
        source.sessions = list.mirror.sessions.values.compactMap { wire -> SessionSnapshot? in
            // Every remote session takes an alias on the Mac (`aliasesEverySession`): the same
            // one its connection claims, so a row and `AppState` agree before its first sync.
            guard let id = EngineSessionAliases.shared.claim(wire.id, engine: mac.id, heldByOther: { _ in true })
            else { return nil }
            var snapshot: SessionSnapshot
            if shared.sessionEngines[id] == mac.id, let merged = shared.sessions[id] {
                snapshot = merged
            } else {
                snapshot = SessionSnapshot(id: id)
                snapshot.apply(engine: wire)
            }
            if let order = sessionOrder[id] { snapshot.sortOrder = order }
            return snapshot
        }
        .sorted { ($0.sortOrder, $0.id.uuidString) < ($1.sortOrder, $1.id.uuidString) }
        var seen: Set<UUID> = []
        source.projects = connection.hostProjects.list.sorted.compactMap { wire -> ProjectSummary? in
            // Its main session by the alias its row takes, as `AppState`'s copy has it.
            guard let project = ProjectSummary(engine: wire, sessionId: connection.appSessionId(wire:)),
                  seen.insert(project.id).inserted else { return nil }
            if shared.projectEngines[project.id] == mac.id,
               let merged = shared.projects.first(where: { $0.id == project.id }) { return merged }
            return project
        }
        return source
    }
}
