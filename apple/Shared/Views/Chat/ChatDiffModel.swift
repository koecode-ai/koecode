// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Presentation model of a file diff shown in the chat (DiffView)

import Foundation

/// A line of a diff as the chat shows it.
struct ChatDiffLine: Identifiable, Equatable {
    /// Position of the line in the diff: stable across rebuilds, unlike a
    /// fresh `UUID`, so SwiftUI keeps the row identities.
    struct ID: Hashable {
        let hunk: Int
        let line: Int
    }

    typealias LineType = AgentDiffLine.LineType

    let id: ID
    let type: LineType
    let content: String
    /// New-file line number for additions and context, old-file number for deletions.
    let lineNumber: Int
}

/// Everything `DiffView` draws, derived from `AgentDiffData` once per build
/// instead of on every `body` pass.
struct ChatDiffModel: Equatable {
    static let collapsedLineThreshold = 10
    static let previewLineCount = 5

    let fileName: String
    let isNewFile: Bool
    /// All lines of all hunks, in order.
    let lines: [ChatDiffLine]
    let additions: Int
    let deletions: Int

    var totalLines: Int { lines.count }
    var isLong: Bool { totalLines > Self.collapsedLineThreshold }
    var previewLines: ArraySlice<ChatDiffLine> { lines.prefix(Self.previewLineCount) }
    var hiddenLineCount: Int { totalLines - Self.previewLineCount }

    init(_ diff: AgentDiffData) {
        fileName = diff.filePath.split(separator: "/").last.map(String.init) ?? diff.filePath
        isNewFile = diff.isNewFile

        var lines: [ChatDiffLine] = []
        var additions = 0
        var deletions = 0
        for (hunkIndex, hunk) in diff.hunks.enumerated() {
            var oldLine = hunk.oldStart
            var newLine = hunk.newStart
            for (lineIndex, line) in hunk.lines.enumerated() {
                let number: Int
                switch line.type {
                case .addition:
                    number = newLine
                    newLine += 1
                    additions += 1
                case .deletion:
                    number = oldLine
                    oldLine += 1
                    deletions += 1
                case .context:
                    number = newLine
                    oldLine += 1
                    newLine += 1
                }
                lines.append(ChatDiffLine(
                    id: .init(hunk: hunkIndex, line: lineIndex),
                    type: line.type,
                    content: line.content,
                    lineNumber: number
                ))
            }
        }
        self.lines = lines
        self.additions = additions
        self.deletions = deletions
    }
}
