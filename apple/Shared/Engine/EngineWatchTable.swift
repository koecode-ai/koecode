// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The watches a host's views have on the engine (`git.watch`, `files.watch`), by session: whom
/// to tell when it says that something changed, and what to watch again on a new connection.
@MainActor
final class EngineWatchTable {
    struct Watch {
        let sessionId: UUID
        /// A repository's root or a file, as the engine names it in its events.
        let url: URL
        fileprivate let onChange: @MainActor () -> Void
        /// The connection (`welcome.client_id`) the engine has this watch on.
        var connection: String?
        /// The engine has not answered yet: whoever asked releases it if the view stops meanwhile.
        var isAsking = false
    }

    private var watches: [UUID: Watch] = [:]

    /// One per watcher: the engine counts them, each with its own release.
    var all: [UUID: Watch] { watches }

    func add(sessionId: UUID, url: URL, onChange: @escaping @MainActor () -> Void) -> UUID {
        let id = UUID()
        watches[id] = Watch(sessionId: sessionId, url: url, onChange: onChange)
        return id
    }

    @discardableResult
    func remove(_ id: UUID) -> Watch? { watches.removeValue(forKey: id) }

    func removeAll() { watches.removeAll() }

    func set(connection: String?, isAsking: Bool, of id: UUID) {
        watches[id]?.connection = connection
        watches[id]?.isAsking = isAsking
    }

    func tell(_ id: UUID) { watches[id]?.onChange() }

    /// Tells the session's watchers of `url`, compared byte by byte: two names that differ only
    /// in their Unicode form are two files for the engine.
    func tell(sessionId: UUID, url: URL) {
        for watch in all(sessionId: sessionId, url: url).values { watch.onChange() }
    }

    func all(sessionId: UUID, url: URL) -> [UUID: Watch] {
        let path = url.standardized.path.utf8
        return watches.filter {
            $0.value.sessionId == sessionId && $0.value.url.standardized.path.utf8.elementsEqual(path)
        }
    }
}

/// What a view keeps while it watches: `stop` runs what ends the watch.
final class EngineWatchToken: GitDiffWatchToken, FileExplorerWatchToken {
    private let onStop: () -> Void

    init(onStop: @escaping () -> Void) { self.onStop = onStop }

    func stop() { onStop() }
}
