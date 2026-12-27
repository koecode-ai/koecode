// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// File diffs drawn by the chat

import Foundation

/// A file's diff in the chat.
nonisolated public struct AgentDiffData: Codable, Sendable, Equatable {
    public let filePath: String
    /// The tool wrote a new file (Write) instead of changing one (Edit).
    public let isNewFile: Bool
    public let hunks: [AgentDiffHunk]
    /// Stored optional so a diff encoded before it still decodes.
    private let cut: Bool?
    /// The engine cut the diff (`Diff.truncated`): `hunks` hold only its first part, and the
    /// chat says the diff is incomplete.
    public var truncated: Bool { cut == true }

    public init(filePath: String, isNewFile: Bool = false, hunks: [AgentDiffHunk], truncated: Bool = false) {
        self.filePath = filePath
        self.isNewFile = isNewFile
        self.hunks = hunks
        self.cut = truncated ? true : nil
    }

    /// The file's name without its folder.
    public var fileName: String {
        (filePath as NSString).lastPathComponent
    }

    public var additions: Int {
        hunks.flatMap { $0.lines }.filter { $0.type == .addition }.count
    }

    public var deletions: Int {
        hunks.flatMap { $0.lines }.filter { $0.type == .deletion }.count
    }
}

/// A block of contiguous changes.
nonisolated public struct AgentDiffHunk: Codable, Sendable, Equatable {
    public let oldStart: Int
    public let oldLines: Int
    public let newStart: Int
    public let newLines: Int
    public let lines: [AgentDiffLine]

    public init(oldStart: Int, oldLines: Int, newStart: Int, newLines: Int, lines: [AgentDiffLine]) {
        self.oldStart = oldStart
        self.oldLines = oldLines
        self.newStart = newStart
        self.newLines = newLines
        self.lines = lines
    }
}

nonisolated public struct AgentDiffLine: Codable, Sendable, Equatable {
    public let type: LineType
    public let content: String

    public enum LineType: String, Codable, Sendable {
        case addition
        case deletion
        case context
    }

    public init(type: LineType, content: String) {
        self.type = type
        self.content = content
    }
}
