// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Where the Mac and the iPad keep each session's panels (`PanelLayout`): on this device only, never
// through KoeWire or the engine, so each device keeps the arrangement it was left in.

import Foundation
import Observation

/// A tab selection and an automatic navigation can both be `.show`.
enum PanelActionSource { case automatic, user, shortcut }

/// One delivery to the content the gesture selected, even if it was already mounted.
final class PanelKeyboardRequest {
    let session: UUID
    let tab: SessionTab
    let source: PanelActionSource
    private var pending = true

    init(session: UUID, tab: SessionTab, source: PanelActionSource) {
        self.session = session
        self.tab = tab
        self.source = source
    }

    func consume() -> Bool {
        defer { pending = false }
        return pending
    }
}

/// Each session's panel layout, as this device left it. One entry per session, written as the
/// common format's JSON (version 1, `../assets/panel-layout/schema.json`) in `UserDefaults` on
/// every change, so it survives a restart. What a session shows is its layout resolved without the
/// tabs it hides (`PanelLayout.resolve(hidden:)`): that is never written here, so a hidden tab is
/// back in its place when it shows again.
///
/// No other format is read: an entry of an older format, of another version or that cannot be
/// read gives the agent alone, as a session without an entry does.
@Observable
final class PanelLayoutStore {
    private(set) var keyboardRequest: PanelKeyboardRequest?

    /// The `UserDefaults` key of the entries: a dictionary from the session's id to its JSON.
    static let defaultsKey = "panelLayouts"
    /// The `UserDefaults` key of the engine that last listed each session (`forgetSessions`): a
    /// dictionary from the session's id to the engine's key.
    static let enginesKey = "panelLayoutEngines"

    @ObservationIgnored private let defaults: UserDefaults
    /// The layouts read or written, by session. Every entry is read once, when the store starts,
    /// so a view reading a layout never writes observed state while it draws.
    private var layouts: [UUID: PanelLayout] = [:]
    /// The engine that last listed each session, kept across restarts so that a session its
    /// engine removed while this device was away is forgotten when that engine lists again.
    @ObservationIgnored private var listedBy: [UUID: String] = [:]

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        for (key, value) in defaults.dictionary(forKey: Self.enginesKey) ?? [:] {
            guard let id = UUID(uuidString: key), let engine = value as? String else { continue }
            listedBy[id] = engine
        }
        let stored = defaults.dictionary(forKey: Self.defaultsKey) ?? [:]
        for (key, value) in stored {
            guard let id = UUID(uuidString: key), let data = value as? Data,
                  let layout = PanelLayout.decoded(from: data) else { continue }
            layouts[id] = layout
        }
    }

    /// The session's layout: the one saved, or the agent alone for a session without one.
    func savedLayout(of session: UUID) -> PanelLayout {
        layouts[session] ?? .agentAlone
    }

    /// The session's layout after `change`, saved at once when it changed.
    func update(_ session: UUID, _ change: (inout PanelLayout) -> Void) {
        var layout = savedLayout(of: session)
        change(&layout)
        set(layout, for: session)
    }

    /// Saves `layout` as the session's.
    func set(_ layout: PanelLayout, for session: UUID) {
        guard layouts[session] != layout else { return }
        layouts[session] = layout
        write { $0[session.uuidString] = Self.encoded(layout) }
    }

    /// The session's layout as it is drawn: without the tabs it hides (`SessionTabRules.hidden`).
    func drawn(_ session: UUID, hiding hidden: Set<SessionTab>) -> PanelLayout {
        savedLayout(of: session).resolve(hidden: hidden)
    }

    /// A gesture on the session's panels (`SessionPanelAction`), on what it draws, saved when it
    /// changes it: a tab hidden for a while keeps its place until the user rearranges what is on
    /// screen. Closing the page acts on the saved layout, which may keep the page after it is gone
    /// from the screen, so that the next page is placed as a new one.
    func apply(_ action: SessionPanelAction, to session: UUID, hiding hidden: Set<SessionTab>,
               source: PanelActionSource = .automatic) {
        let base = action == .closeWebPage ? savedLayout(of: session) : drawn(session, hiding: hidden)
        let result = base.applying(action)
        if result != base { set(result, for: session) }

        // A press inside the panel already goes to the exact control the user chose.
        // A tab press can return the keyboard from the composer even without a layout change.
        if keyboardRequest?.session == session { keyboardRequest = nil }
        guard source != .automatic else { return }
        switch action {
        case .focus, .placeWebPage: return
        case .show: break
        default: guard result != base else { return }
        }
        keyboardRequest = PanelKeyboardRequest(session: session, tab: result.focusedTab, source: source)
    }

    /// «Cerrar terminal» from the island, once the user confirmed it: the shell's panel closes (the
    /// agent in its place when it was the only one) and `stopShell` closes the shell in the engine.
    func closeTerminal(of session: UUID, hiding hidden: Set<SessionTab>, stopShell: () -> Void) {
        apply(.closeTerminal, to: session, hiding: hidden, source: .user)
        stopShell()
    }

    /// «Cerrar la página» from the island: `closePage` closes the page, as the engine hears it, and
    /// the page leaves the layout.
    func closeWebPage(of session: UUID, hiding hidden: Set<SessionTab>, closePage: () -> Void) {
        closePage()
        apply(.closeWebPage, to: session, hiding: hidden, source: .user)
    }

    /// The shares a released divider left in the split at `path` of what the session draws
    /// (`PanelLayout.resize`).
    func resize(_ session: UUID, split path: PanelSplitPath, to sizes: [Double], hiding hidden: Set<SessionTab>) {
        update(session) { $0.resize(split: path, to: sizes, hidden: hidden) }
    }

    /// Forgets a deleted session's layout.
    func remove(_ session: UUID) {
        layouts[session] = nil
        write { $0[session.uuidString] = nil }
    }

    /// What an engine's session list says to the saved layouts, on the Mac and the iPad alike: the
    /// sessions `engine` listed before (in this run or an earlier one) and no longer lists were
    /// removed by it, wherever that happened (another device, an agent), and lose their layout.
    /// `sessions` is the engine's whole list, whatever project each session is in, or nil while
    /// it is not loaded: then nothing is forgotten, as for an engine that is not connected or is
    /// out of view without Pro, which never lists. The sessions of other engines are never
    /// touched.
    func forgetSessions(removedBy engine: String, listing sessions: Set<UUID>?) {
        guard let sessions else { return }
        let removed = listedBy.filter { $0.value == engine && !sessions.contains($0.key) }.map(\.key)
        let listed = sessions.filter { listedBy[$0] != engine }
        guard !removed.isEmpty || !listed.isEmpty else { return }
        for id in removed {
            listedBy[id] = nil
            remove(id)
        }
        for id in listed { listedBy[id] = engine }
        defaults.set(Dictionary(uniqueKeysWithValues: listedBy.map { ($0.key.uuidString, $0.value) }),
                     forKey: Self.enginesKey)
    }

    /// Forgets the layouts of every session but `sessions`: the ones this device still lists.
    func retain(only sessions: Set<UUID>) {
        let stored = defaults.dictionary(forKey: Self.defaultsKey) ?? [:]
        let gone = Set(stored.keys.filter { UUID(uuidString: $0).map { !sessions.contains($0) } ?? true })
            .union(layouts.keys.filter { !sessions.contains($0) }.map(\.uuidString))
        guard !gone.isEmpty else { return }
        for key in gone {
            if let id = UUID(uuidString: key) { layouts[id] = nil }
        }
        write { entries in
            for key in gone { entries[key] = nil }
        }
    }

    /// The layout as the common format writes it.
    static func encoded(_ layout: PanelLayout) -> Data? {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        return try? encoder.encode(layout)
    }

    private func write(_ change: (inout [String: Any]) -> Void) {
        var entries = defaults.dictionary(forKey: Self.defaultsKey) ?? [:]
        change(&entries)
        defaults.set(entries, forKey: Self.defaultsKey)
    }
}
