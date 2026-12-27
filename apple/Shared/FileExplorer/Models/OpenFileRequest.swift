// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Request to open a specific file in the active session's file explorer. The MCP tool `open_file`
// produces it and the `FileExplorerView` view consumes it via NotificationCenter. The target
// session travels in the userInfo so that only that session's explorer reacts.

import Foundation

public struct OpenFileRequest: Hashable {
    /// New on every call, so an `onChange` fires even when the path and line are the same.
    public let id: UUID
    public let sessionId: UUID
    public let fileURL: URL
    public let line: Int?
    public let column: Int?
    /// End of the selection. With it the editor selects the range instead of only placing the cursor.
    public let endLine: Int?
    public let endColumn: Int?

    public init(
        sessionId: UUID,
        fileURL: URL,
        line: Int? = nil,
        column: Int? = nil,
        endLine: Int? = nil,
        endColumn: Int? = nil
    ) {
        self.id = UUID()
        self.sessionId = sessionId
        self.fileURL = fileURL
        self.line = line
        self.column = column
        self.endLine = endLine
        self.endColumn = endColumn
    }
}

public extension Notification.Name {
    /// Posted to open a file. `userInfo["request"]` has an `OpenFileRequest`, and the explorer filters
    /// by its session.
    static let openFileRequested = Notification.Name("openFileRequested")
}
