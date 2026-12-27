// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

extension String {
    /// The text without the spaces and line breaks around it (its inner
    /// line breaks stay), or nil when nothing else is left.
    public var trimmedNonBlank: String? {
        let trimmed = trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }
}
