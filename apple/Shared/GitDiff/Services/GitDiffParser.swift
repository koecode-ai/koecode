// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Parser from `git diff` output to the `DiffFile`/`DiffHunk`/`DiffLine` models.
// It is pure text processing: the engine sends git's raw diff
// (`git.changes`, `git.commit_diff`) and the Mac and the iPad parse it here.
//
// Adapted from swifty-diff (MIT License).

import Foundation

public enum GitDiffParser {

    public static func parseDiff(_ output: String) -> [DiffFile] {
        var files: [DiffFile] = []
        let lines = output.components(separatedBy: "\n")

        var i = 0
        while i < lines.count {
            let line = lines[i]

            if line.hasPrefix("diff --git") {
                let (file, newIndex) = parseFile(lines: lines, startIndex: i)
                if let file = file {
                    files.append(file)
                }
                i = newIndex
            } else {
                i += 1
            }
        }

        return files
    }

    private static func parseFile(lines: [String], startIndex: Int) -> (DiffFile?, Int) {
        var i = startIndex
        var path = ""
        var oldPath: String?
        var status: DiffFile.FileStatus = .modified
        var hunks: [DiffHunk] = []

        // First line: "diff --git a/path b/path"
        if i < lines.count && lines[i].hasPrefix("diff --git") {
            let line = lines[i]
            let components = line.components(separatedBy: " ")
            if components.count >= 4 {
                oldPath = String(components[2].dropFirst(2)) // Remove "a/"
                path = String(components[3].dropFirst(2)) // Remove "b/"
            }
            i += 1
        }

        while i < lines.count {
            let line = lines[i]

            if line.hasPrefix("diff --git") {
                break
            } else if line.hasPrefix("new file mode") {
                status = .added
                i += 1
            } else if line.hasPrefix("deleted file mode") {
                status = .deleted
                i += 1
            } else if line.hasPrefix("rename from") {
                status = .renamed
                oldPath = String(line.dropFirst("rename from ".count))
                i += 1
            } else if line.hasPrefix("rename to") {
                path = String(line.dropFirst("rename to ".count))
                i += 1
            } else if line.hasPrefix("---") || line.hasPrefix("+++") {
                i += 1
            } else if line.hasPrefix("@@") {
                let (hunk, newIndex) = parseHunk(lines: lines, startIndex: i)
                if let hunk = hunk {
                    hunks.append(hunk)
                }
                i = newIndex
            } else {
                i += 1
            }
        }

        guard !path.isEmpty else {
            return (nil, i)
        }

        let file = DiffFile(
            path: path,
            oldPath: oldPath != path ? oldPath : nil,
            status: status,
            hunks: hunks
        )

        return (file, i)
    }

    private static func parseHunk(lines: [String], startIndex: Int) -> (DiffHunk?, Int) {
        var i = startIndex
        let headerLine = lines[i]

        // Header: @@ -oldStart,oldCount +newStart,newCount @@
        let pattern = #"@@\s*-([0-9]+),?([0-9]*)\s*\+([0-9]+),?([0-9]*)\s*@@"#
        guard let regex = try? NSRegularExpression(pattern: pattern),
              let match = regex.firstMatch(in: headerLine, range: NSRange(headerLine.startIndex..., in: headerLine)) else {
            return (nil, i + 1)
        }

        let oldStart = Int((headerLine as NSString).substring(with: match.range(at: 1))) ?? 0
        let oldCountStr = (headerLine as NSString).substring(with: match.range(at: 2))
        let oldCount = oldCountStr.isEmpty ? 1 : (Int(oldCountStr) ?? 1)
        let newStart = Int((headerLine as NSString).substring(with: match.range(at: 3))) ?? 0
        let newCountStr = (headerLine as NSString).substring(with: match.range(at: 4))
        let newCount = newCountStr.isEmpty ? 1 : (Int(newCountStr) ?? 1)

        i += 1

        var diffLines: [DiffLine] = []
        var oldLineNum = oldStart
        var newLineNum = newStart

        while i < lines.count {
            let line = lines[i]

            if line.hasPrefix("@@") || line.hasPrefix("diff --git") {
                break
            }

            let type: DiffLine.LineType
            let content: String
            var oldNum: Int?
            var newNum: Int?

            if line.hasPrefix("+") {
                type = .addition
                content = String(line.dropFirst())
                newNum = newLineNum
                newLineNum += 1
            } else if line.hasPrefix("-") {
                type = .deletion
                content = String(line.dropFirst())
                oldNum = oldLineNum
                oldLineNum += 1
            } else if line.hasPrefix(" ") {
                type = .context
                content = String(line.dropFirst())
                oldNum = oldLineNum
                newNum = newLineNum
                oldLineNum += 1
                newLineNum += 1
            } else if line.isEmpty {
                type = .context
                content = ""
                oldNum = oldLineNum
                newNum = newLineNum
                oldLineNum += 1
                newLineNum += 1
            } else {
                type = .context
                content = line
                oldNum = oldLineNum
                newNum = newLineNum
                oldLineNum += 1
                newLineNum += 1
            }

            let diffLine = DiffLine(
                id: diffLines.count,
                type: type,
                content: content,
                oldLineNumber: oldNum,
                newLineNumber: newNum
            )

            diffLines.append(diffLine)
            i += 1
        }

        let hunk = DiffHunk(
            header: headerLine,
            oldStart: oldStart,
            oldCount: oldCount,
            newStart: newStart,
            newCount: newCount,
            lines: diffLines
        )

        return (hunk, i)
    }
}
