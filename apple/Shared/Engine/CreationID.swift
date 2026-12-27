// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The ids a form gives to what it creates (`id` of `session.create`, `project.create`,
/// `task.create` and `knowledge.save`). The form keeps one of these while it is open: asked again with the same
/// content, after an answer that did not arrive, it gives the same id and the engine returns what
/// it made the first time. Changed content is another creation.
nonisolated struct CreationID: Sendable {
    private var last: (content: [String?], id: UUID)?

    /// The id for `content`, all that the call sends.
    mutating func id(for content: [String?]) -> UUID {
        if let last, last.content == content { return last.id }
        let id = UUID()
        last = (content, id)
        return id
    }

    /// What was asked is made: asking for the same again is another one.
    mutating func done() { last = nil }
}
