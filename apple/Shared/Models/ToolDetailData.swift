// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared model for tool result data.
// Used to show information from Read, Grep, Glob, WebSearch, WebFetch.

import Foundation

/// What a query tool found, in short.
nonisolated public struct ToolDetailData: Equatable, Codable, Sendable {
    public let toolName: String
    public let primaryInfo: String      // File, pattern or command
    public let secondaryInfo: String?   // Path or folder
    public let resultInfo: String       // "15 of 140 lines", "6 files"…

    public init(toolName: String, primaryInfo: String, secondaryInfo: String?, resultInfo: String) {
        self.toolName = toolName
        self.primaryInfo = primaryInfo
        self.secondaryInfo = secondaryInfo
        self.resultInfo = resultInfo
    }

    public static func fromRead(filePath: String, numLines: Int, totalLines: Int, startLine: Int) -> ToolDetailData {
        let fileName = (filePath as NSString).lastPathComponent
        let resultText = startLine > 1
            ? L10n.toolLinesFromOf(count: numLines, start: startLine, total: totalLines)
            : L10n.toolLinesOf(count: numLines, total: totalLines)

        return ToolDetailData(
            toolName: "Read",
            primaryInfo: fileName,
            secondaryInfo: nil,
            resultInfo: resultText
        )
    }

    /// - numFiles: how many files matched (files_with_matches mode).
    /// - numLines: how many lines matched (content mode); 0 in the other mode.
    public static func fromGrep(pattern: String, path: String?, numFiles: Int, numLines: Int = 0) -> ToolDetailData {
        let shortPath = path.map { ($0 as NSString).lastPathComponent } ?? ""

        let resultText: String
        if numLines > 0 {
            resultText = L10n.toolLineCount(numLines)
        } else {
            resultText = L10n.toolFileCount(numFiles)
        }

        return ToolDetailData(
            toolName: "Search",
            primaryInfo: "\"\(pattern)\"",
            secondaryInfo: shortPath.isEmpty ? nil : L10n.toolInPath(path: shortPath),
            resultInfo: resultText
        )
    }

    public static func fromGlob(pattern: String, path: String?, numFiles: Int, truncated: Bool) -> ToolDetailData {
        let shortPath = path.map { ($0 as NSString).lastPathComponent } ?? ""
        let resultText = truncated
            ? L10n.toolNFilesTruncated(count: numFiles)
            : L10n.toolFileCount(numFiles)

        return ToolDetailData(
            toolName: "Glob",
            primaryInfo: pattern,
            secondaryInfo: shortPath.isEmpty ? nil : L10n.toolInPath(path: shortPath),
            resultInfo: resultText
        )
    }
}
