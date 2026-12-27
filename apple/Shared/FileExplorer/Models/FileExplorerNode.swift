// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Model of a node in the file explorer tree. Its children load on expanding, so the whole project
// is not read at once.

import Foundation
import SwiftUI

/// A node of the file tree. A folder's `children` load the first time it is expanded, through the
/// view's `FileExplorerDataSource`.
@Observable
public final class FileExplorerNode: Identifiable {
    public let id: URL
    public let url: URL
    public let name: String
    public let isDirectory: Bool
    public let depth: Int

    /// The folder's children: `nil` while not scanned, `[]` when it is empty.
    public var children: [FileExplorerNode]?

    public init(url: URL, isDirectory: Bool, depth: Int) {
        self.id = url
        self.url = url
        self.name = url.lastPathComponent
        self.isDirectory = isDirectory
        self.depth = depth
        self.children = nil
    }

    @MainActor
    public func loadChildrenIfNeeded(using source: FileExplorerDataSource) async {
        guard isDirectory, children == nil else { return }
        assignChildren(await source.children(of: url, depth: depth + 1))
    }

    /// Scans the children again, on a manual refresh or when the observer reports activity here.
    @MainActor
    public func reloadChildren(using source: FileExplorerDataSource) async {
        guard isDirectory else { return }
        assignChildren(await source.children(of: url, depth: depth + 1))
    }

    /// Assigns the children without animation: with the default one, List and DisclosureGroup look as
    /// if the branch closed and opened again.
    @MainActor
    private func assignChildren(_ newChildren: [FileExplorerNode]) {
        guard let merged = Self.reusing(current: children, scanned: newChildren) else { return }
        var transaction = Transaction()
        transaction.disablesAnimations = true
        withTransaction(transaction) {
            children = merged
        }
    }

    /// Keeps the current instance of every entry that is still there, so a
    /// rescan leaves the rows that did not change (and their loaded branches)
    /// alone. Returns `nil` when the scan matches `current` exactly, so the
    /// caller can skip an assignment that would only re-render the rows.
    @MainActor
    public static func reusing(
        current: [FileExplorerNode]?,
        scanned: [FileExplorerNode]
    ) -> [FileExplorerNode]? {
        guard let current else { return scanned }
        var existing: [URL: FileExplorerNode] = [:]
        for node in current { existing[node.url] = node }
        let merged = scanned.map { node in
            if let old = existing[node.url], old.isDirectory == node.isDirectory, old.depth == node.depth {
                return old
            }
            return node
        }
        return merged.elementsEqual(current, by: ===) ? nil : merged
    }
}
