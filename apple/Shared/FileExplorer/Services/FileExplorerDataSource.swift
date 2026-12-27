// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Abstraction of the file explorer's data source. The view (`FileExplorerView`) is identical on
// macOS and iOS, and on both the data comes from the engine: `EngineFileExplorerDataSource` makes
// one `files.*` call (or `git.status`) per operation, so all of them are async.

import Foundation

/// Git status of a file, which colors the tree, as `git.status` gives it.
public enum GitFileStatus: Hashable {
    case modified    // changes, staged or not, to an existing file
    case added       // new file, already staged
    case untracked   // new file, not added yet
    case deleted
    case renamed     // moved or renamed
    case conflicted  // in the middle of a merge with conflicts
    case ignored     // ignored by .gitignore; it keeps the default color

    /// The code of the state in the engine's protocol (`git.status`).
    public var wireCode: String {
        switch self {
        case .modified: return "modified"
        case .added: return "added"
        case .untracked: return "untracked"
        case .deleted: return "deleted"
        case .renamed: return "renamed"
        case .conflicted: return "conflicted"
        case .ignored: return "ignored"
        }
    }

    public init?(wireCode: String) {
        switch wireCode {
        case "modified": self = .modified
        case "added": self = .added
        case "untracked": self = .untracked
        case "deleted": self = .deleted
        case "renamed": self = .renamed
        case "conflicted": self = .conflicted
        case "ignored": self = .ignored
        default: return nil
        }
    }
}

/// What reading a file for the viewer gives. One call tells text, image, binary and folder apart, so
/// a remote source needs a single round trip.
public enum FileReadOutcome: Equatable {
    /// `version` is what the file was at this read, for `writeFile`; nil when the source gives none.
    case text(String, version: String? = nil)
    case image(Data)
    case binary(bytes: Int)
    case tooLarge(bytes: Int)
    case directory
    case unreadable
}

/// The answer to writing a file.
public enum FileWriteOutcome: Equatable, Sendable {
    /// `version` is what was written, for the next one.
    case saved(version: String? = nil)
    /// Not written: the file is no longer the version it was to replace, or is gone.
    case changed
    /// Not written; `message` says why, worded for the user.
    case failed(message: String)
}

/// A range of a file's bytes, with the version of the file at that read: a client that keeps
/// `size` and `modifiedAt` from the first range sees the file changed when either differs.
public struct FileChunk: Equatable, Sendable {
    public let data: Data
    /// The file's size in bytes at this read.
    public let size: Int64
    /// The file's modification date at this read, in milliseconds since 1970.
    public let modifiedAt: Int64
    /// Whether this range reaches the end of the file.
    public let eof: Bool

    public init(data: Data, size: Int64, modifiedAt: Int64, eof: Bool) {
        self.data = data
        self.size = size
        self.modifiedAt = modifiedAt
        self.eof = eof
    }
}

/// The answer to reading a range of a file.
public enum FileRangeOutcome: Equatable, Sendable {
    case chunk(FileChunk)
    /// The file is gone, is not a regular file or cannot be read: nothing to show.
    case unreadable
    /// The read did not happen (no connection, a refusal, a timeout): it may work again later.
    case failed
}

/// What starting to watch returns. The caller keeps it and calls `stop()` when its view goes away.
public protocol FileExplorerWatchToken: AnyObject {
    func stop()
}

/// The explorer's data source. Implementations decide how to list, read and write; the view does
/// not know whether it talks to the disk or to the network.
@MainActor
public protocol FileExplorerDataSource: AnyObject {
    /// The folder's immediate children, already filtered (no build folders) and sorted (folders first,
    /// then by name).
    func children(of directory: URL, depth: Int) async -> [FileExplorerNode]

    /// Reads a file and tells what it is (text, image, binary, too large, folder).
    func readFile(at url: URL) async -> FileReadOutcome

    /// Up to `length` bytes of the file from `offset`, whatever its type. A source may return
    /// fewer; the chunk's `data` says how many came.
    func readRange(at url: URL, offset: Int64, length: Int64) async -> FileRangeOutcome

    /// Writes a text. With `version`, only while the file is still the one of that read or write
    /// (`.changed` otherwise); nil writes over whatever it is.
    func writeFile(at url: URL, content: String, replacing version: String?) async -> FileWriteOutcome

    /// Follows one file, whoever changes it and in a repository or not, until the token stops. A
    /// read made after this returns misses no change. Nil when this source cannot.
    func watchFile(_ url: URL, onChange: @escaping @MainActor () -> Void) async -> FileExplorerWatchToken?

    /// Git status of the whole workspace, with all its repositories. `invalidate` makes a source that
    /// caches it drop its cache first. Nil when it could not be read.
    func gitStatus(workingDirectory: URL, invalidate: Bool) async -> [URL: GitFileStatus]?

    /// Status of the whole workspace after the observer reported `changed`.
    /// A source that knows which repo each URL belongs to re-runs git only
    /// for those; the default re-reads everything.
    func refreshGitStatus(workingDirectory: URL, changed: [URL]) async -> [URL: GitFileStatus]?

    /// Starts watching for changes under `workingDirectory`. The handler gets the affected URLs on the
    /// main thread, or none when the source only knows that something changed. Returns `nil` if this
    /// source cannot watch.
    func watchChanges(
        workingDirectory: URL,
        onChange: @escaping @MainActor ([URL]) -> Void
    ) -> FileExplorerWatchToken?
}

public extension FileExplorerDataSource {
    func watchFile(_ url: URL, onChange: @escaping @MainActor () -> Void) async -> FileExplorerWatchToken? { nil }

    func readRange(at url: URL, offset: Int64, length: Int64) async -> FileRangeOutcome { .failed }

    func refreshGitStatus(workingDirectory: URL, changed: [URL]) async -> [URL: GitFileStatus]? {
        await gitStatus(workingDirectory: workingDirectory, invalidate: true)
    }
}
