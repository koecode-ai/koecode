// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Models representing Git diffs
// Adapted from swifty-diff (MIT License)

import Foundation
import SwiftUI

// MARK: - Diff File

/// A file with changes in the diff.
///
/// Identity is the path: every refresh rebuilds the models, and with a random id SwiftUI would
/// replace every row and lose the List selection. Hashing uses the path only; equality compares the
/// content too.
public struct DiffFile: Identifiable, Equatable, Hashable {
    public var id: String { path }
    public let path: String
    public let oldPath: String?
    public let status: FileStatus
    /// Empty when the file was built from its line counts alone.
    public let hunks: [DiffHunk]
    public let additions: Int
    public let deletions: Int

    public init(path: String, oldPath: String?, status: FileStatus, hunks: [DiffHunk]) {
        self.path = path
        self.oldPath = oldPath
        self.status = status
        self.hunks = hunks
        var additions = 0
        var deletions = 0
        for hunk in hunks {
            for line in hunk.lines {
                switch line.type {
                case .addition: additions += 1
                case .deletion: deletions += 1
                default: break
                }
            }
        }
        self.additions = additions
        self.deletions = deletions
    }

    public init(path: String, oldPath: String?, status: FileStatus, additions: Int, deletions: Int) {
        self.path = path
        self.oldPath = oldPath
        self.status = status
        self.hunks = []
        self.additions = additions
        self.deletions = deletions
    }

    public var fileName: String {
        (path as NSString).lastPathComponent
    }

    public var displayPath: String {
        if let oldPath = oldPath, oldPath != path {
            return "\(oldPath) → \(path)"
        }
        return path
    }

    public var stats: (additions: Int, deletions: Int) {
        (additions, deletions)
    }

    public func hash(into hasher: inout Hasher) {
        hasher.combine(path)
    }

    public enum FileStatus: String {
        case added = "A"
        case modified = "M"
        case deleted = "D"
        case renamed = "R"
        case copied = "C"
        case unmerged = "U"

        public var color: Color {
            switch self {
            case .added: return .green
            case .modified: return .blue
            case .deleted: return .red
            case .renamed: return .orange
            case .copied: return .purple
            case .unmerged: return .yellow
            }
        }

        public var icon: String {
            switch self {
            case .added: return "plus.circle.fill"
            case .modified: return "pencil.circle.fill"
            case .deleted: return "minus.circle.fill"
            case .renamed: return "arrow.right.circle.fill"
            case .copied: return "doc.on.doc.fill"
            case .unmerged: return "exclamationmark.triangle.fill"
            }
        }
    }
}

// MARK: - Diff Hunk

/// A section of the diff, which starts with `@@`.
public struct DiffHunk: Identifiable, Equatable, Hashable {
    /// Hunks of one file never share their start lines.
    public var id: String { "\(oldStart),\(newStart)" }
    public let header: String
    public let oldStart: Int
    public let oldCount: Int
    public let newStart: Int
    public let newCount: Int
    public let lines: [DiffLine]
}

// MARK: - Diff Line

public struct DiffLine: Identifiable, Equatable, Hashable {
    /// Position of the line inside its hunk.
    public let id: Int
    public let type: LineType
    public let content: String
    public let oldLineNumber: Int?
    public let newLineNumber: Int?

    public enum LineType {
        case context
        case addition
        case deletion
        case empty

        public var backgroundColor: Color {
            switch self {
            case .context: return .clear
            case .addition: return Color.green.opacity(0.15)
            case .deletion: return Color.red.opacity(0.15)
            case .empty: return Color.gray.opacity(0.05)
            }
        }

        public var prefix: String {
            switch self {
            case .context: return " "
            case .addition: return "+"
            case .deletion: return "-"
            case .empty: return " "
            }
        }
    }
}

// MARK: - Side by Side Line Pair

/// A pair of lines for a side-by-side view.
public struct LinePair: Identifiable {
    public let id = UUID()
    public let leftLine: DiffLine?
    public let rightLine: DiffLine?
}

// MARK: - Git Changes

/// The working tree's changes of the three kinds, as the engine's `git.changes` gives them.
public struct GitChanges: Equatable {
    public let staged: [DiffFile]
    public let unstaged: [DiffFile]
    public let untracked: [GitUntrackedFile]

    public init(staged: [DiffFile], unstaged: [DiffFile], untracked: [GitUntrackedFile]) {
        self.staged = staged
        self.unstaged = unstaged
        self.untracked = untracked
    }

    public var totalCount: Int {
        staged.count + unstaged.count + untracked.count
    }

    public func diffFile(for key: GitFileKey) -> DiffFile? {
        switch key.section {
        case .staged: return staged.first { $0.path == key.path }
        case .unstaged: return unstaged.first { $0.path == key.path }
        case .untracked, .commit: return nil
        }
    }

    public func untrackedFile(for key: GitFileKey) -> GitUntrackedFile? {
        guard key.section == .untracked else { return nil }
        return untracked.first { $0.path == key.path }
    }

    public func contains(_ key: GitFileKey) -> Bool {
        diffFile(for: key) != nil || untrackedFile(for: key) != nil
    }

    /// Selection to keep after a refresh: the same key while it exists; else
    /// the same path in another section (the file was just staged, unstaged
    /// or became untracked); else the first file.
    public func reselect(_ previous: GitFileKey?) -> GitFileKey? {
        if let previous {
            if contains(previous) { return previous }
            if let file = staged.first(where: { $0.path == previous.path }) {
                return GitFileKey(section: .staged, path: file.path)
            }
            if let file = unstaged.first(where: { $0.path == previous.path }) {
                return GitFileKey(section: .unstaged, path: file.path)
            }
            if let file = untracked.first(where: { $0.path == previous.path }) {
                return GitFileKey(section: .untracked, path: file.path)
            }
        }
        if let first = staged.first { return GitFileKey(section: .staged, path: first.path) }
        if let first = unstaged.first { return GitFileKey(section: .unstaged, path: first.path) }
        if let first = untracked.first { return GitFileKey(section: .untracked, path: first.path) }
        return nil
    }
}

/// Identity of a row in the Git view and its List tag: the same path can be
/// staged and unstaged at once, so the section is part of it. A renamed file
/// is keyed by its new path.
public struct GitFileKey: Hashable, Sendable {
    public enum Section: String, Sendable {
        case staged
        case unstaged
        case untracked
        /// A file of a historic commit (read-only view).
        case commit
    }

    public let section: Section
    public let path: String

    public init(section: Section, path: String) {
        self.section = section
        self.path = path
    }
}

/// An untracked file: its name only, with no diff.
public struct GitUntrackedFile: Identifiable, Hashable {
    public var id: String { path }
    public let path: String

    public init(path: String) {
        self.path = path
    }

    public var fileName: String {
        (path as NSString).lastPathComponent
    }

    public var directoryPath: String {
        let dir = (path as NSString).deletingLastPathComponent
        return dir.isEmpty ? "/" : dir
    }
}

// MARK: - Status Summary

/// A repository's line in the session's status bar and sidebar badge: its branch and how
/// much of its working tree differs from HEAD.
public struct GitStatusSummary: Sendable, Equatable {
    public let branch: String?
    public let filesChanged: Int
    public let additions: Int
    public let deletions: Int

    public static let empty = GitStatusSummary(branch: nil, filesChanged: 0, additions: 0, deletions: 0)

    public init(branch: String?, filesChanged: Int, additions: Int, deletions: Int) {
        self.branch = branch
        self.filesChanged = filesChanged
        self.additions = additions
        self.deletions = deletions
    }

    /// From `git.changes`: a file both staged and unstaged counts once, its lines as the two
    /// diffs add up (close to `git diff HEAD`, which the engine does not send).
    public init(branch: String?, changes: GitChanges) {
        let tracked = changes.staged + changes.unstaged
        self.init(branch: branch,
                  filesChanged: Set(tracked.map(\.path)).count + changes.untracked.count,
                  additions: tracked.reduce(0) { $0 + $1.additions },
                  deletions: tracked.reduce(0) { $0 + $1.deletions })
    }
}

// MARK: - Workspace Repo

/// A repository in a session's workspace, as the engine's `git.repos` gives it.
public struct WorkspaceRepo: Identifiable, Hashable, Sendable {
    public var id: URL { root }
    public let name: String
    public let root: URL

    public init(name: String, root: URL) {
        self.name = name
        self.root = root
    }

    /// Path of `cwd` relative to `root`, when it is strictly inside the repository (the session was
    /// opened in a subfolder). It keeps the trailing slash, to serve as a match prefix and as a Git
    /// pathspec (`git add -A backend/`). `nil` when `cwd` is the root or is outside the repository.
    public func relativeScope(for cwd: URL) -> String? {
        let rootStd = root.standardized
        let cwdStd = cwd.standardized
        guard cwdStd.path != rootStd.path else { return nil }
        let prefix = rootStd.path.hasSuffix("/") ? rootStd.path : rootStd.path + "/"
        guard cwdStd.path.hasPrefix(prefix) else { return nil }
        let relative = String(cwdStd.path.dropFirst(prefix.count))
        guard !relative.isEmpty else { return nil }
        return relative + "/"
    }
}
