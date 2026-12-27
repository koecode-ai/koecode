// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

// The file explorer of a host on the engine: each operation of
// `EngineFileExplorerDataSource` is one `files.*` (or `git.status`) call scoped to the
// session. In the answers, no connection, a refusal or a timeout read as
// «could not read» (an empty listing, `.unreadable`); a failed write says why. The app's
// `GitFileStatus` shadows KoeWire's here.

extension EngineFileExplorerRegistry: EngineCalling {
    /// Follows one file (`files.watch`) until the token stops: by the time this returns, the
    /// engine is watching it, so a read made afterwards misses no change. A file the engine does
    /// not watch now (no connection, a refusal, an engine without `files_watch`) is asked for
    /// again on the next connection, and when it is next read (`watchAgain`).
    func watchFile(_ url: URL, sessionId: UUID, onChange: @escaping @MainActor () -> Void) async -> FileExplorerWatchToken {
        let id = watches.add(sessionId: sessionId, url: url, onChange: onChange)
        await engineWatch(id)
        return EngineWatchToken { [weak self] in
            Task { @MainActor [weak self] in
                guard let self, let watch = self.watches.remove(id), !watch.isAsking else { return }
                await self.engineUnwatch(watch)
            }
        }
    }

    /// `files.changed`: the session's watchers of that file read it again. `engine` as in
    /// `EngineGitDiffRegistry.handleEngineGitChanged`. With `ended` the engine has dropped their
    /// watches: each is sent again first, as on a new connection.
    func handleEngineFilesChanged(_ changed: FilesChanged, engine: UUID? = nil) {
        guard let sessionId = changed.sessionID.flatMap({ EngineSessionAliases.shared.local($0, engine: engine) })
        else { return }
        let url = URL(enginePath: changed.path)
        guard changed.ended == true else { return watches.tell(sessionId: sessionId, url: url) }
        for id in watches.all(sessionId: sessionId, url: url).keys {
            watches.set(connection: nil, isAsking: false, of: id)
            Task {
                await engineWatch(id)
                watches.tell(id)
            }
        }
    }

    /// The engine has just given `url`: whoever follows it without a watch asks for one again, and
    /// reads what changed before it.
    fileprivate func watchAgain(_ url: URL, sessionId: UUID) {
        for (id, watch) in watches.all(sessionId: sessionId, url: url) where watch.connection == nil {
            Task {
                await engineWatch(id)
                if watches.all[id]?.connection != nil { watches.tell(id) }
            }
        }
    }

    /// A new connection has none of the old one's watches: each is sent again, and then its
    /// watcher reads what changed while the connection was down.
    func engineReconnected(_ info: EngineConnectionInfo) {
        for (id, watch) in watches.all where watch.connection != info.clientID {
            Task {
                await engineWatch(id)
                watches.tell(id)
            }
        }
    }

    private func engineWatch(_ id: UUID) async {
        guard let watch = watches.all[id] else { return }
        var connection: String?
        let answer = await engineRun(RPCMethods.FilesWatch.name) { client -> Bool in
            guard let info = await client.state.info, info.capabilities.contains(.filesWatch) else { return false }
            connection = info.clientID
            // Before the call: a `connected` that comes meanwhile must not watch twice.
            watches.set(connection: connection, isAsking: true, of: id)
            _ = try await client.call(RPCMethods.FilesWatch.self,
                                      .init(sessionID: EngineID.wire(watch.sessionId), path: watch.url.path),
                                      timeout: engineRequestTimeout)
            return true
        }
        let isWatching = answer.value == true
        guard let now = watches.all[id] else {
            // Stopped while the call was on its way.
            if isWatching, let connection {
                var stopped = watch
                stopped.connection = connection
                await engineUnwatch(stopped)
            }
            return
        }
        // Another connection may have come meanwhile, with a call of its own.
        guard now.connection == connection else { return }
        watches.set(connection: isWatching ? connection : nil, isAsking: false, of: id)
    }

    /// Each `files.watch` of the engine needs its own `files.unwatch`, on the same connection.
    private func engineUnwatch(_ watch: EngineWatchTable.Watch) async {
        guard let connection = watch.connection else { return }
        _ = await engineRun(RPCMethods.FilesUnwatch.name) { client in
            guard await client.state.info?.clientID == connection else { return }
            _ = try await client.call(RPCMethods.FilesUnwatch.self,
                                      .init(sessionID: EngineID.wire(watch.sessionId), path: watch.url.path),
                                      timeout: engineRequestTimeout)
        }
    }
}

extension FileWriteOutcome {
    /// The engine did not write a text the user edited (`files.write`, `git.save`).
    static func refused(_ error: EngineCallError) -> Self {
        error.detailCode == "file_changed" ? .changed
            : .failed(message: L10n.engineDataWriteFailed(reason: error.message))
    }
}

extension EngineFileExplorerDataSource {
    var engineSessionID: String { EngineID.wire(sessionId) }

    func engineChildren(of directory: URL, depth: Int) async -> [FileExplorerNode] {
        guard let result = await registry.engineCall(
            RPCMethods.FilesList.self, .init(sessionID: engineSessionID, path: directory.path)).value else { return [] }
        // The engine already filters and sorts them; its order is kept.
        return result.entries.map { entry in
            FileExplorerNode(url: directory.engineChild(entry.name, isDirectory: entry.isDir),
                             isDirectory: entry.isDir, depth: depth)
        }
    }

    func engineReadFile(at url: URL) async -> FileReadOutcome {
        guard let result = await registry.engineCall(
            RPCMethods.FilesRead.self, .init(sessionID: engineSessionID, path: url.path)).value else { return .unreadable }
        if result.kind != .unreadable { registry.watchAgain(url, sessionId: sessionId) }
        let bytes = Int(result.bytes ?? 0)
        switch result.kind {
        case .text: return result.content.map { .text($0, version: result.version) } ?? .unreadable
        case .image: return result.data.map(FileReadOutcome.image) ?? .unreadable
        case .binary: return .binary(bytes: bytes)
        case .tooLarge: return .tooLarge(bytes: bytes)
        case .directory: return .directory
        case .unreadable, .unknown: return .unreadable
        }
    }

    func engineReadRange(at url: URL, offset: Int64, length: Int64) async -> FileRangeOutcome {
        guard let result = await registry.engineCall(
            RPCMethods.FilesReadRange.self,
            .init(sessionID: engineSessionID, path: url.path, offset: offset, length: length)).value else { return .failed }
        switch result.kind {
        case .file:
            guard let size = result.size, let modifiedAt = result.modifiedAt else { return .failed }
            return .chunk(FileChunk(data: result.data ?? Data(), size: size, modifiedAt: modifiedAt,
                                    eof: result.eof ?? false))
        case .notRegular, .unreadable, .unknown:
            return .unreadable
        }
    }

    func engineWriteFile(at url: URL, content: String, replacing version: String?) async -> FileWriteOutcome {
        switch await registry.engineCall(
            RPCMethods.FilesWrite.self,
            .init(sessionID: engineSessionID, path: url.path, content: content, ifVersion: version)) {
        case .success(let result):
            return .saved(version: result.version)
        // The path is outside the session's folder: a file the agent opened that the engine no
        // longer serves (it started again).
        case .failure(let error) where error.code == .invalidParams:
            return .failed(message: L10n.filesErrorOutside)
        case .failure(let error):
            return .refused(error)
        }
    }

    func engineGitStatus() async -> [URL: GitFileStatus]? {
        guard let result = await registry.engineCall(
            RPCMethods.GitStatus.self, .init(sessionID: engineSessionID)).value else { return nil }
        var statuses: [URL: GitFileStatus] = [:]
        for (path, status) in result.statuses {
            guard let status = GitFileStatus(wireCode: status.rawValue) else { continue }
            statuses[URL(enginePath: path).standardized] = status
        }
        return statuses
    }
}
