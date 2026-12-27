// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A server's tools as the MCP tab shows them; the engine lists them
// (`mcp_config.list_tools`).

import Foundation

nonisolated struct MCPToolInfo: Hashable, Sendable, Identifiable {
    var id: String { name }
    let name: String
    let description: String
}

nonisolated enum MCPToolListing: Hashable, Sendable {
    case tools([MCPToolInfo])
    /// The server answered 401/403: it needs OAuth, which only Claude Code holds.
    case needsAuth
    /// Legacy SSE transport.
    case unsupported
    /// Not logged: a failing server's output may contain its own secrets.
    case failed(String)
}
