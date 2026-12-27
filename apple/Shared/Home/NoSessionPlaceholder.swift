// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What a screen with no session open shows: a neutral state until the engines said what they
// hold, then the home (HomeView) when they hold nothing.

import SwiftUI

/// What a screen with no session open shows. The home tells the user there is
/// nothing yet, so it waits until that is known: while the Mac restores the
/// sessions left running or a device waits for the engine's list, a neutral state
/// shows instead.
enum NoSessionPlaceholder: Equatable {
    case loading
    /// No engine answered and none said what it holds: its connection state, not the home.
    case unreachable
    case pickSession
    case home

    /// What one engine has said about its sessions and projects.
    enum EngineLists: Equatable {
        /// Connecting, or connected with its first session or project list still on the way.
        case waiting
        /// Both its first session list and its first project list arrived.
        case loaded
        /// It could not be reached (or will not talk to this app) before saying.
        case unreachable
    }

    /// The home only once every engine has said it holds nothing: sessions or projects
    /// already known show «pick a session»; an engine still on its way keeps a neutral
    /// loading state; one that cannot be reached shows its state.
    static func resolve(engines: [EngineLists], hasSessions: Bool) -> Self {
        if hasSessions { return .pickSession }
        if engines.contains(.waiting) { return .loading }
        if engines.contains(.unreachable) { return .unreachable }
        return .home
    }

    /// Whether there is something to pick: a project, or a session other than Koe, which every
    /// engine has and is not the user's. Nothing but Koe is the home.
    static func hasSomethingToPick(_ sessions: some Sequence<SessionSnapshot>, projects: [ProjectSummary]) -> Bool {
        !projects.isEmpty || sessions.contains { !$0.isOrchestrator }
    }
}
