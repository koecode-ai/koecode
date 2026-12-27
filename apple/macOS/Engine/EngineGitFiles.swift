// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The Git tab, the file explorer and the sessions' Git summary of the Mac read the local
/// engine, as the iPad does: the same registries, fed here by the app's
/// `EngineService` instead of by a `HostConnection`. A remote session has no files on this
/// Mac, so nothing here reads the disk.
@MainActor
final class EngineGitFiles {
    let gitDiffs = EngineGitDiffRegistry()
    let fileExplorers = EngineFileExplorerRegistry()

    private let engine: EngineClientProvider
    private var feed: Task<Void, Never>?
    private var followedBefore = false

    init(engine: @escaping EngineClientProvider) {
        self.engine = engine
        // The feed starts with the first call: building the services must not bring the
        // engine up before the launch asks for it.
        let provider: EngineClientProvider = { [weak self] in
            guard let self else { throw EngineServiceError.shutDown }
            self.startFeedIfNeeded()
            return try await self.engine()
        }
        gitDiffs.engine = provider
        fileExplorers.engine = provider
        fileExplorers.gitDiffs = gitDiffs
    }

    /// The `git.changed` and `files.changed` of the watches go to their watchers, and after a reconnection (or a
    /// new engine run) the watches are sent again, until the app quits.
    private func startFeedIfNeeded() {
        guard feed == nil else { return }
        let engine = engine
        feed = Task { [weak self] in
            while !Task.isCancelled {
                let client: EngineClient
                do {
                    client = try await engine()
                } catch {
                    try? await Task.sleep(for: EngineMirrorLoop.retryDelay)
                    continue
                }
                guard let self else { return }
                await self.follow(client)
                try? await Task.sleep(for: EngineMirrorLoop.retryDelay)
            }
        }
    }

    /// Follows one client until its connection ends without reconnecting.
    private func follow(_ client: EngineClient) async {
        let events = await client.events([.gitChanged])
        let eventsTask = Task { [weak self] in
            for await event in events {
                guard case .gitChanged(let changed) = event.message else { continue }
                self?.gitDiffs.handleEngineGitChanged(changed)
            }
        }
        let changedFiles = await client.streams([.filesChanged])
        let filesTask = Task { [weak self] in
            for await message in changedFiles {
                guard case .filesChanged(let changed) = message else { continue }
                self?.fileExplorers.handleEngineFilesChanged(changed)
            }
        }
        defer {
            eventsTask.cancel()
            filesTask.cancel()
        }
        // The watches made before the feed started went through this same connection: the
        // `connected` the lifecycle repeats on subscribing is no reconnection.
        let connectedNow = await client.state.isConnected
        var skipConnected = !followedBefore && connectedNow
        followedBefore = true
        for await event in await client.lifecycle() {
            switch event {
            case .connected(let info) where info.authenticated:
                fileExplorers.engineReconnected(info)
                if skipConnected { skipConnected = false } else { gitDiffs.engineReconnected() }
            case .disconnected(let state):
                skipConnected = false
                if !state.reconnects { return }
            case .connected, .reloadNeeded:
                break
            }
        }
    }
}
