// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import os
import WebKit

/// How the apps delete the persistent data stores of web previews they no longer want (those of
/// a forgotten engine): each removal is tried once, and a store WebKit still holds (its network
/// process lets go of it only a moment after its last web view) is noted in the defaults and
/// removed by `removeLeftovers()`, which the app calls at launch before any preview opens. No
/// waits nor retries in between: at launch nothing holds the store any more.
@MainActor
struct WebPreviewStoreRemoval {
    typealias RemoveStore = @MainActor (UUID) async throws -> Void

    /// The stores whose removal failed, as uuid strings. The name comes from the Mac, which
    /// noted its remote pages' stores under it before the iPhone and iPad shared it.
    nonisolated static let pendingKey = "remotePreviewStoresToRemove"

    private let defaults: UserDefaults
    private let removeStore: RemoveStore

    init(defaults: UserDefaults = .standard,
         removeStore: @escaping RemoveStore = { try await WKWebsiteDataStore.remove(forIdentifier: $0) }) {
        self.defaults = defaults
        self.removeStore = removeStore
    }

    /// Removes the stores; one that cannot go now goes at the next `removeLeftovers()`.
    func remove(_ ids: [UUID]) async {
        var failed: [UUID] = []
        for id in ids {
            do {
                try await removeStore(id)
            } catch {
                Logger.engine.info("A web preview's store goes at the next launch: \(String(describing: error), privacy: .public)")
                failed.append(id)
            }
        }
        guard !failed.isEmpty else { return }
        let pending = defaults.stringArray(forKey: Self.pendingKey) ?? []
        defaults.set(pending + failed.map(\.uuidString).filter { !pending.contains($0) }, forKey: Self.pendingKey)
    }

    /// Removes the stores whose removal failed before.
    func removeLeftovers() async {
        let ids = (defaults.stringArray(forKey: Self.pendingKey) ?? []).compactMap(UUID.init(uuidString:))
        defaults.removeObject(forKey: Self.pendingKey)
        await remove(ids)
    }
}
