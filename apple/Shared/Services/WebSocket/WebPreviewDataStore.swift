// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import WebKit

/// The website data (cookies, local storage, caches) of an engine's web preview: persistent and
/// one per engine, identified by the engine's id. Every engine's pages are `localhost` through
/// its mirror, so one shared store would hand the dev login of one engine's server to another's;
/// one per engine keeps them apart and keeps each across openings.
@MainActor
enum WebPreviewDataStore {
    /// The store of the engine's previews; the default one for a preview with no engine.
    static func store(forEngine engineId: UUID?) -> WKWebsiteDataStore {
        guard let engineId else { return .default() }
        if let open = stores[engineId] { return open }
        let store = WKWebsiteDataStore(forIdentifier: engineId)
        stores[engineId] = store
        return store
    }

    /// Deletes the engine's store, once it is forgotten (its sessions, and their previews, leave
    /// with it). Its data goes at once, also from a store still in use; the store itself now
    /// or, while WebKit still holds it, at the next launch (`removeLeftovers`).
    static func remove(engine engineId: UUID, removal: WebPreviewStoreRemoval? = nil) async {
        await empty(stores.removeValue(forKey: engineId) ?? WKWebsiteDataStore(forIdentifier: engineId))
        await (removal ?? WebPreviewStoreRemoval()).remove([engineId])
    }

    /// Removes the stores of forgotten engines that were still in use then. The app calls it
    /// at launch, before any preview opens.
    static func removeLeftovers(removal: WebPreviewStoreRemoval? = nil) async {
        await (removal ?? WebPreviewStoreRemoval()).removeLeftovers()
    }

    /// Apart, so the store is released before it is removed.
    private static func empty(_ store: WKWebsiteDataStore) async {
        await store.removeData(ofTypes: WKWebsiteDataStore.allWebsiteDataTypes(), modifiedSince: .distantPast)
    }

    /// The stores handed out, so every preview of an engine shares the same instance.
    private static var stores: [UUID: WKWebsiteDataStore] = [:]
}
