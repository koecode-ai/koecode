// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A line diff of two short texts (a project's context before and after a change), for
// showing what changed: the longest common subsequence of their lines, with the unchanged
// stretches folded to a few lines around each change.

import Foundation

nonisolated enum LineDiff {
    enum Kind: Equatable, Sendable {
        case same, removed, added
        /// Unchanged lines left out, shown as one fold.
        case folded(Int)
    }

    struct Line: Equatable, Sendable {
        let kind: Kind
        let text: String
    }

    /// Beyond this many lines on either side the diff is not worked out (it costs their
    /// product); nil then, and the caller shows the two texts.
    static let maxLines = 600

    /// The lines of `after` against `before`, unchanged ones kept only within `context` lines
    /// of a change; nil when either text is too long.
    static func lines(from before: String, to after: String, context: Int = 2) -> [Line]? {
        let old = split(before), new = split(after)
        guard old.count <= maxLines, new.count <= maxLines else { return nil }
        return fold(diff(old, new), context: context)
    }

    private static func split(_ text: String) -> [String] {
        text.isEmpty ? [] : text.components(separatedBy: "\n")
    }

    private static func diff(_ old: [String], _ new: [String]) -> [Line] {
        let n = old.count, m = new.count
        // lengths[i][j]: the common subsequence of old[i...] and new[j...].
        var lengths = Array(repeating: Array(repeating: 0, count: m + 1), count: n + 1)
        for i in stride(from: n - 1, through: 0, by: -1) {
            for j in stride(from: m - 1, through: 0, by: -1) {
                lengths[i][j] = old[i] == new[j] ? lengths[i + 1][j + 1] + 1 : max(lengths[i + 1][j], lengths[i][j + 1])
            }
        }
        var result: [Line] = []
        var i = 0, j = 0
        while i < n || j < m {
            if i < n, j < m, old[i] == new[j] {
                result.append(Line(kind: .same, text: old[i])); i += 1; j += 1
            } else if i < n, j == m || lengths[i + 1][j] >= lengths[i][j + 1] {
                // On a tie the removed line goes first, so a changed line reads «− old, + new».
                result.append(Line(kind: .removed, text: old[i])); i += 1
            } else {
                result.append(Line(kind: .added, text: new[j])); j += 1
            }
        }
        return result
    }

    private static func fold(_ lines: [Line], context: Int) -> [Line] {
        let changed = lines.indices.filter { lines[$0].kind != .same }
        var keep = Set<Int>()
        for index in changed {
            for near in max(0, index - context)...min(lines.count - 1, index + context) { keep.insert(near) }
        }
        var result: [Line] = []
        var skipped = 0
        for (index, line) in lines.enumerated() {
            if keep.contains(index) {
                if skipped > 0 { result.append(Line(kind: .folded(skipped), text: "")); skipped = 0 }
                result.append(line)
            } else {
                skipped += 1
            }
        }
        if skipped > 0 { result.append(Line(kind: .folded(skipped), text: "")) }
        return result
    }
}
