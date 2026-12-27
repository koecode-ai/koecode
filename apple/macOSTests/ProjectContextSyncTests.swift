// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tests of how the Mac sanitises a project's context before saving it.

import Testing
import Foundation
@testable import KoeCode

@Suite("Project context sync Tests")
struct ProjectContextSyncTests {

    // MARK: - Sanitising

    @Test func sanitizeKeepsInnerTabsAndNewlines() {
        #expect(ProjectSummary.sanitizedProjectContext("  Línea 1\u{0}\n\tLínea\t2  \n") == "Línea 1\n\tLínea\t2")
    }

    @Test func sanitizeEmptyIsNil() {
        #expect(ProjectSummary.sanitizedProjectContext(nil) == nil)
        #expect(ProjectSummary.sanitizedProjectContext("") == nil)
        #expect(ProjectSummary.sanitizedProjectContext("  \n\t ") == nil)
    }

    @Test func sanitizeTruncates() {
        let sanitized = ProjectSummary.sanitizedProjectContext("   " + String(repeating: "a", count: 9_000))
        #expect(sanitized == String(repeating: "a", count: 8_000))
        #expect(sanitized?.count == ProjectSummary.maxContextLength)
    }
}
