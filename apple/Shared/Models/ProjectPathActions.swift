// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What a project's views may offer depending on the engine the project lives in. A remote engine's paths name
// files on that machine, not on this one: revealing them in Finder, opening them with the
// default app or in a terminal would act on a path that does not exist here, or on an
// unrelated local file with the same name.

import SwiftUI

enum ProjectPathActions {
    /// The session tabs the Mac cannot offer for another engine's session
    /// (`SessionTabRules.unavailable`): the MCP servers editor works only on the local machine.
    /// The shell and the web preview are offered: both reach the engine's computer through the
    /// engine.
    static let remoteUnavailableTabs: Set<SessionTab> = [.mcp]
}

extension EnvironmentValues {
    /// False inside a remote engine's project: its views hide every action that opens or
    /// reveals one of its paths on this machine (`ProjectPathActions`).
    @Entry var projectPathsAreLocal: Bool = true
}
