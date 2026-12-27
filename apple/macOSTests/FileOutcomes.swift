// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

@testable import KoeCode

// What a test asks of an answer of the Files source, whatever the version it carries.

extension FileReadOutcome {
    var text: String? {
        if case .text(let text, _) = self { return text }
        return nil
    }

    var version: String? {
        if case .text(_, let version) = self { return version }
        return nil
    }
}

extension FileWriteOutcome {
    var isSaved: Bool {
        if case .saved = self { return true }
        return false
    }
}
