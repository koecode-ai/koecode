// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// Custom project icons, read from disk and decoded once per path. Sidebar rows, the
/// project bar, the project tab and the window title re-render on every session
/// event. Icon files get
/// a new name on every change (named by the engine's hash of the picture), so a cached
/// path never maps to stale pixels and no stat is needed per lookup.
enum ProjectIconCache {
    private final class Entry {
        let data: Data?
        lazy var image: PlatformImage? = data.flatMap { PlatformImage(data: $0) }
        init(data: Data?) { self.data = data }
    }

    private static let cache = NSCache<NSString, Entry>()

    static func image(at path: String) -> PlatformImage? { entry(at: path)?.image }

    static func data(at path: String) -> Data? { entry(at: path)?.data }

    private static func entry(at path: String) -> Entry? {
        let key = path as NSString
        if let entry = cache.object(forKey: key) { return entry }
        guard let data = FileManager.default.contents(atPath: path) else { return nil }
        let entry = Entry(data: data)
        cache.setObject(entry, forKey: key)
        return entry
    }
}
